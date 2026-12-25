// internal/trading/payment/tao.go
//
// Port PaymentService.createPayment (payment.service.ts:104-300, Nest 3ed244e).
package payment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
)

const congMock = "MOCK"

// khach là phần request ghi vào metadata. UserAgent nil: header vắng.
type khach struct {
	IP        string
	UserAgent *string
}

type taoPayment struct {
	pool   *pgxpool.Pool
	q      *tradingdb.Queries
	cong   map[string]provider.CongTao
	tenCac []string // tên cổng theo thứ tự đăng ký, vào thông điệp lỗi
	tuDong *mockTuDong
	env    string
	hanTra time.Duration // PAYMENT_TIMEOUT_MINUTES
	han    pg.HanTx
	now    func() time.Time
	log    *slog.Logger
}

// Tao mở thanh toán cho mọi đơn của nhóm. Còn payment PENDING thì trả lại nó
// với URL dựng lại bằng cổng cũ, bỏ qua cổng khách vừa chọn (NB-130). Gọi cổng
// ở ngoài transaction: cổng lỗi thì payment vừa ghi thành FAILED và khách chọn
// lại được ngay.
func (s *taoPayment) Tao(ctx context.Context, uid uuid.UUID, y yeuCauTao, khoa string, kh khach) (*PaymentMoi, error) {
	nhom, err := uuid.Parse(y.GroupID)
	if err != nil {
		return nil, fmt.Errorf("payment: groupId %q: %w", y.GroupID, err)
	}
	dons, err := s.q.DonDeThanhToan(ctx, tradingdb.DonDeThanhToanParams{GroupID: nhom, UserID: uid})
	if err != nil {
		return nil, err
	}
	hanDon, err := s.kiemDon(dons, y)
	if err != nil {
		return nil, err
	}
	yc := provider.YeuCauTao{MoTa: moTaDon(dons), IP: kh.IP, TraVe: y.ReturnURL, Locale: y.Locale.ChuoiWTF8(), HetHan: hanDon}

	cu, err := s.q.PaymentChoCuaNhom(ctx, nhom)
	if err == nil {
		return s.traLai(ctx, cu, yc)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	luc := s.luc()
	if han := luc.Add(s.hanTra); han.Before(yc.HetHan) {
		yc.HetHan = han
	}
	yc.TaoLuc, yc.TienTe = luc, dons[0].CurrencyCode
	for _, d := range dons {
		yc.SoTien = yc.SoTien.Add(d.TotalPrice)
	}
	ua := jsbody.Undefined
	if kh.UserAgent != nil {
		ua = jsbody.Chuoi(*kh.UserAgent)
	}
	id, err := s.q.ThemPayment(ctx, tradingdb.ThemPaymentParams{GroupID: nhom, UserID: uid, Amount: yc.SoTien, CurrencyCode: yc.TienTe,
		Provider: y.Provider, ExpiredAt: yc.HetHan, Luc: luc,
		Metadata: jsbody.TaoObject([]string{"returnUrl", "locale", "clientIp", "userAgent", "idempotencyKey"},
			[]jsbody.Value{y.ReturnURL, y.Locale, jsbody.Chuoi(kh.IP), ua, jsbody.Chuoi(khoa)}).JSON()})
	if err != nil {
		return nil, err
	}
	yc.PaymentID = id.String()

	kq, err := s.goiCong(ctx, y.Provider, yc)
	if err != nil {
		s.log.ErrorContext(ctx, "Provider createPayment failed", slog.String("paymentId", yc.PaymentID),
			slog.String("provider", y.Provider), slog.Any("err", err))
		if err := s.q.HongPaymentDoCong(ctx, tradingdb.HongPaymentDoCongParams{ID: id, Luc: s.luc()}); err != nil {
			return nil, err
		}
		return nil, loiMa{loiHTTP: loiHTTP{loai: httpx.ErrUnavailable, msg: "Provider tạm thời không khả dụng, vui lòng thử lại"}, ma: "PROVIDER_UNAVAILABLE"}
	}
	if err := s.ghiCharge(ctx, id, y, yc.SoTien, kq); err != nil {
		return nil, err
	}
	s.henMock(y.Provider, id, yc.SoTien, kq)
	return &PaymentMoi{PaymentID: id, PaymentURL: kq.URL, Amount: yc.SoTien.String(), CurrencyCode: yc.TienTe, Provider: y.Provider,
		ExpiredAt: httpx.NewTime(yc.HetHan)}, nil
}

// kiemDon kiểm nhóm đơn theo đúng thứ tự của Nest và trả hạn thanh toán của
// đơn cũ nhất.
func (s *taoPayment) kiemDon(dons []tradingdb.DonDeThanhToanRow, y yeuCauTao) (time.Time, error) {
	if len(dons) == 0 {
		return time.Time{}, loiMa{loiHTTP: loiHTTP{loai: httpx.ErrNotFound, msg: `Không tìm thấy orders cho groupId="` + y.GroupID + `"`}, ma: "GROUP_NOT_FOUND"}
	}
	var (
		daDoi  int
		te     []string
		coTe   = map[string]bool{}
		hanDon = dons[0].CreatedAt
	)
	for _, d := range dons {
		if d.Status != dangCho {
			daDoi++
		}
		if !coTe[d.CurrencyCode] {
			coTe[d.CurrencyCode], te = true, append(te, d.CurrencyCode)
		}
		if d.CreatedAt.Before(hanDon) {
			hanDon = d.CreatedAt
		}
	}
	hanDon = hanDon.Add(order.HanGiuDon)
	switch {
	case daDoi > 0:
		return time.Time{}, loiMa{loiHTTP: loiHTTP{loai: httpx.ErrConflict, msg: fmt.Sprintf("%d/%d orders đã thay đổi trạng thái", daDoi, len(dons))},
			ma: "ORDERS_NOT_PENDING"}
	case len(te) > 1:
		return time.Time{}, loiMa{loiHTTP: loiHTTP{loai: httpx.ErrBadRequest, msg: "Orders trong cùng group phải cùng currency"}, ma: "MIXED_CURRENCY",
			chiTiet: []httpx.CapKV{{Key: "currencies", GiaTri: mangChuoi(te)}}}
	case y.Provider == congMock && s.env == envProduction:
		return time.Time{}, loiMa{loiHTTP: loiHTTP{loai: httpx.ErrForbidden, msg: "Mock provider không khả dụng ở production"}, ma: "MOCK_NOT_ALLOWED"}
	case !hanDon.After(s.luc()):
		return time.Time{}, loiMa{loiHTTP: loiHTTP{loai: httpx.ErrConflict, msg: "Đơn trong nhóm đã quá hạn thanh toán"}, ma: "PAYMENT_ORDER_EXPIRED"}
	}
	return hanDon, nil
}

// traLai dựng lại URL của payment PENDING. Lỗi cổng ở đây ra thẳng client và
// không đổi payment. vnp_CreateDate giữ ngày tạo payment để lúc hoàn tiền gửi
// lại đúng ngày gốc (spec SP4b §5.3).
func (s *taoPayment) traLai(ctx context.Context, cu tradingdb.PaymentChoCuaNhomRow, yc provider.YeuCauTao) (*PaymentMoi, error) {
	yc.PaymentID, yc.SoTien, yc.TienTe, yc.TaoLuc = cu.ID.String(), cu.Amount, cu.CurrencyCode, cu.CreatedAt
	if cu.ExpiredAt.Before(yc.HetHan) {
		yc.HetHan = cu.ExpiredAt
	}
	if cu.Metadata != nil {
		m, err := jsbody.Parse(cu.Metadata)
		if err != nil {
			return nil, fmt.Errorf("payment: metadata của %s: %w", cu.ID, err)
		}
		if v, _ := m.Lay("returnUrl"); v.Kieu() != jsbody.KieuUndefined && v.Kieu() != jsbody.KieuNull {
			yc.TraVe = v
		}
	}
	kq, err := s.goiCong(ctx, cu.Provider, yc)
	if err != nil {
		return nil, err
	}
	s.henMock(cu.Provider, cu.ID, cu.Amount, kq)
	return &PaymentMoi{PaymentID: cu.ID, PaymentURL: kq.URL, Amount: cu.Amount.String(), CurrencyCode: cu.CurrencyCode, Provider: cu.Provider,
		ExpiredAt: httpx.NewTime(cu.ExpiredAt)}, nil
}

func (s *taoPayment) goiCong(ctx context.Context, ten string, yc provider.YeuCauTao) (provider.KetQuaTao, error) {
	c, co := s.cong[ten]
	if !co {
		return provider.KetQuaTao{}, loiCongLa(ten, s.tenCac)
	}
	return c.Tao(ctx, yc)
}

// loiCongLa là UnsupportedPaymentProviderException.
func loiCongLa(ten string, tenCac []string) error {
	return loiMa{loiHTTP: loiHTTP{loai: httpx.ErrBadRequest,
		msg: `Provider "` + ten + `" không được hỗ trợ. Available: ` + strings.Join(tenCac, ", ")}, ma: "UNSUPPORTED_PROVIDER",
		chiTiet: []httpx.CapKV{{Key: "requestedProvider", GiaTri: jsjson.AppendChuoi(nil, ten)}, {Key: "availableProviders", GiaTri: mangChuoi(tenCac)}}}
}

// ghiCharge ghi mã giao dịch cổng cấp (nếu có) và dòng CHARGE trong một tx.
func (s *taoPayment) ghiCharge(ctx context.Context, id uuid.UUID, y yeuCauTao, soTien decimal.Decimal, kq provider.KetQuaTao) error {
	maGD := jsbody.Undefined
	if kq.MaGD != nil {
		maGD = jsbody.Chuoi(*kq.MaGD)
	}
	c := tradingdb.ThemGiaoDichChargeParams{PaymentID: id, Amount: soTien, ProviderRef: kq.MaGD,
		RawRequest: jsbody.TaoObject([]string{"groupId", "provider", "returnUrl"},
			[]jsbody.Value{jsbody.Chuoi(y.GroupID), jsbody.Chuoi(y.Provider), y.ReturnURL}).JSON(),
		RawResponse: jsbody.TaoObject([]string{"paymentUrl", "providerTxnId"}, []jsbody.Value{jsbody.Chuoi(kq.URL), maGD}).JSON()}
	return trongTx(ctx, s.pool, s.han, s.log, func(ctx context.Context, tx pgx.Tx) error {
		q := tradingdb.New(tx)
		c.Luc = s.luc()
		if kq.MaGD != nil && *kq.MaGD != "" {
			if err := q.GhiMaGiaoDich(ctx, tradingdb.GhiMaGiaoDichParams{ID: id, ProviderTxnID: *kq.MaGD, Luc: c.Luc}); err != nil {
				return err
			}
		}
		return q.ThemGiaoDichCharge(ctx, c)
	})
}

// henMock hẹn IPN tự xác nhận sau khi dòng CHARGE đã COMMIT. Nest hẹn ngay lúc
// gọi cổng rồi mới ghi CHARGE, chạy đúng nhờ trễ 3 s.
func (s *taoPayment) henMock(cong string, id uuid.UUID, soTien decimal.Decimal, kq provider.KetQuaTao) {
	if cong == congMock {
		s.tuDong.Hen(id, soTien.String(), *kq.MaGD)
	}
}

func (s *taoPayment) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// moTaDon port buildOrderDescription.
func moTaDon(dons []tradingdb.DonDeThanhToanRow) string {
	if len(dons) == 1 {
		return "Thanh toan don hang " + dons[0].OrderNumber
	}
	dau := make([]string, min(3, len(dons)))
	for i := range dau {
		dau[i] = dons[i].OrderNumber
	}
	s := fmt.Sprintf("Thanh toan %d don: %s", len(dons), strings.Join(dau, ", "))
	if n := len(dons) - len(dau); n > 0 {
		s += fmt.Sprintf(" (+%d đơn)", n)
	}
	return s
}

func mangChuoi(ds []string) json.RawMessage {
	vs := make([]jsbody.Value, len(ds))
	for i, s := range ds {
		vs[i] = jsbody.Chuoi(s)
	}
	return jsbody.TaoMang(vs).JSON()
}

// loiMa là HttpException của Nest có code và khoá thêm (details).
type loiMa struct {
	loiHTTP
	ma      string
	chiTiet []httpx.CapKV
}

func (e loiMa) MaLoi() string             { return e.ma }
func (e loiMa) ChiTietLoi() []httpx.CapKV { return e.chiTiet }
