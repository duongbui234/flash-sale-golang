// internal/trading/payment/webhook.go
//
// Port PaymentService.handleWebhook (payment.service.ts:306-486, 1166-1262,
// Nest 3ed244e).
package payment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
)

// TraLoi là WEBHOOK_RESPONSE (payment.constants.ts).
type TraLoi struct{ Ma, ThongDiep string }

var (
	traXong     = TraLoi{"00", "Success"}
	traDaXuLy   = TraLoi{"00", "Already processed"}
	traKhongCo  = TraLoi{"01", "Payment not found"}
	traHetHan   = TraLoi{"02", "Payment already expired"}
	traLechTien = TraLoi{"04", "Amount mismatch"}
	traSaiChuKy = TraLoi{"97", "Invalid signature"}
	traLoiTrong = TraLoi{"99", "Internal error"}
)

// hanTxWebhook: $transaction(…, { timeout: 10000 }).
const hanTxWebhook = 10 * time.Second

// payment_status dùng ở đường ghi.
const (
	dangCho   = "PENDING"
	daThu     = "COMPLETED"
	daHong    = "FAILED"
	daHetHan  = "EXPIRED"
	donDaTra  = "PAID"
	donDaHuy  = "CANCELLED"
	nguoiCong = "PAYMENT_WEBHOOK"
)

// Nhãn reason của payment_late_success_total.
const (
	muonDonDong = "order_not_pending"
	muonHetHan  = "payment_expired"
	muonHong    = "payment_failed"
)

var (
	// errThuaCapNhat là ConcurrentModificationException: payment đã đổi giữa
	// lúc đọc và lúc ghi.
	errThuaCapNhat = errors.New("payment: đã bị thay đổi đồng thời")
	// errTruongIPN: trường của IPN không phải chuỗi, Prisma từ chối.
	errTruongIPN = errors.New("payment: trường IPN không phải chuỗi")
)

type webhook struct {
	pool   *pgxpool.Pool
	q      *tradingdb.Queries
	cong   map[string]provider.Cong
	chuyen *order.Chuyen
	now    func() time.Time
	han    pg.HanTx
	muon   *prometheus.CounterVec
	log    *slog.Logger
}

// metricMuon: cùng tên, help và nhãn với PaymentMetrics của Nest. reg nil ⇒
// đếm mà không phát ra.
func metricMuon(reg prometheus.Registerer) *prometheus.CounterVec {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "payment_late_success_total",
		Help: "Successful provider confirmations that arrived too late and need a manual refund",
	}, []string{"provider", "reason"})
	if reg != nil {
		reg.MustRegister(c)
	}
	return c
}

// thongBao là một IPN đã qua kiểm chữ ký.
type thongBao struct {
	cong string
	provider.KetQua
	maGD, ma string
}

// XuLy xử lý một IPN của cong. Mọi kết cục nghiệp vụ là TraLoi; lỗi là chỗ Nest
// ném, dữ liệu khi đó chưa đổi gì.
func (w *webhook) XuLy(ctx context.Context, cong string, than jsbody.Value) (TraLoi, error) {
	c, co := w.cong[cong]
	if !co {
		return TraLoi{}, fmt.Errorf("payment: cổng %q chưa đăng ký", cong)
	}
	kq, err := c.DocIPN(than)
	if err != nil {
		return TraLoi{}, err
	}
	if !kq.HopLe {
		w.log.ErrorContext(ctx, "Invalid webhook signature", slog.String("provider", cong))
		return traSaiChuKy, nil
	}
	pid, err := paymentCuaIPN(kq.PaymentID)
	if err != nil {
		return TraLoi{}, err
	}
	p, err := w.q.PaymentTheoID(ctx, pid)
	if errors.Is(err, pgx.ErrNoRows) {
		w.log.WarnContext(ctx, "Webhook for non-existent payment", slog.String("paymentId", pid.String()))
		return traKhongCo, nil
	}
	if err != nil {
		return TraLoi{}, err
	}
	tb := thongBao{cong: cong, KetQua: kq}
	if p.Status != dangCho {
		if kq.ThanhCong && daDong(p.Status) {
			return w.thuMuon(ctx, tb, p)
		}
		return traDaXuLy, nil
	}
	// Hai bên đều ở dạng Decimal.toString nên so chuỗi là so giá trị.
	if kq.SoTien != p.Amount.String() {
		w.log.ErrorContext(ctx, "Amount mismatch", slog.String("paymentId", pid.String()),
			slog.String("expected", p.Amount.String()), slog.String("got", kq.SoTien))
		return traLechTien, nil
	}
	dons, err := w.q.DonCuaNhom(ctx, p.GroupID)
	if err != nil {
		return TraLoi{}, err
	}
	if len(dons) == 0 {
		w.log.ErrorContext(ctx, "PAYMENT_FOR_EMPTY_GROUP", slog.String("paymentId", pid.String()), slog.String("groupId", p.GroupID.String()))
		if err := w.q.HongPaymentNhomRong(ctx, tradingdb.HongPaymentNhomRongParams{ID: p.ID, Luc: w.luc()}); err != nil {
			return TraLoi{}, err
		}
		return traLoiTrong, nil
	}
	return w.chot(ctx, tb, p, dons)
}

// chot ghi kết quả của payment còn PENDING và chuyển các đơn còn PENDING trong
// một tx. Thua cron hết hạn giữa chừng mà cổng đã thu tiền thì đi nhánh muộn,
// nếu không tiền đã thu không còn dấu để hoàn (spec SP4b §5.2, §5.10 (a)).
func (w *webhook) chot(ctx context.Context, tb thongBao, p tradingdb.PaymentTheoIDRow, dons []tradingdb.DonCuaNhomRow) (TraLoi, error) {
	var canChuyen []uuid.UUID
	for _, d := range dons {
		if d.Status == dangCho {
			canChuyen = append(canChuyen, d.ID)
		}
	}
	canHoan := tb.ThanhCong && len(canChuyen) < len(dons)
	if err := tb.docMa(); err != nil {
		return TraLoi{}, err
	}

	err := w.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return w.ghiChot(ctx, tx, tb, p, canChuyen, canHoan)
	})
	switch {
	case errors.Is(err, errThuaCapNhat):
		if tb.ThanhCong {
			moi, err := w.q.PaymentTheoID(ctx, p.ID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return TraLoi{}, err
			}
			if err == nil && daDong(moi.Status) {
				return w.thuMuon(ctx, tb, moi)
			}
		}
		w.log.WarnContext(ctx, "Concurrent modification — payment likely expired", slog.String("paymentId", p.ID.String()))
		return traHetHan, nil
	case err != nil:
		return TraLoi{}, err
	}
	if canHoan {
		w.baoMuon(ctx, tb, p.ID, muonDonDong)
	}
	return traXong, nil
}

func (w *webhook) ghiChot(ctx context.Context, tx pgx.Tx, tb thongBao, p tradingdb.PaymentTheoIDRow, dons []uuid.UUID, canHoan bool) error {
	q, luc := tradingdb.New(tx), w.luc()
	u := tradingdb.ChotPaymentParams{ID: p.ID, Version: p.Version, Sang: daThu, ProviderTxnID: tb.maGD, PaidAt: &luc, Luc: luc}
	sang, lyDo := donDaTra, "Payment confirmed via "+tb.cong+" webhook"
	if !tb.ThanhCong {
		u.Sang, u.PaidAt, u.FailedAt, u.FailureCode = daHong, nil, &luc, &tb.ma
		sang, lyDo = donDaHuy, "Payment failed: code="+tb.ma
	}
	var err error
	if canHoan {
		if u.Metadata, err = ganCanHoan(p.Metadata); err != nil {
			return err
		}
	}
	// Payment trước giao dịch, ngược thứ tự của Nest: ghi giao dịch trước giữ
	// KEY SHARE trên payment, nên hai IPN chồng nhau deadlock khi cùng UPDATE cột
	// unique provider_txn_id (ID-045). Dữ liệu sau COMMIT như nhau.
	n, err := q.ChotPayment(ctx, u)
	if err != nil {
		return err
	}
	if n == 0 {
		return errThuaCapNhat
	}
	if err := themGiaoDich(ctx, q, tb, p.ID, luc); err != nil {
		return err
	}
	meta := jsbody.TaoObject([]string{"paymentId", "providerName", "providerTxnId", "responseCode"},
		[]jsbody.Value{jsbody.Chuoi(p.ID.String()), jsbody.Chuoi(tb.cong), tb.MaGD, tb.Ma}).JSON()
	for _, id := range dons {
		if err := w.chuyen.TrongTx(ctx, tx, order.YeuCauChuyen{DonID: id, Sang: sang, NguoiDoi: nguoiCong, LyDo: lyDo, Metadata: meta}); err != nil {
			return err
		}
	}
	return nil
}

// thuMuon port recordLateSuccessOnClosedPayment: cổng đã thu tiền của payment
// EXPIRED hay FAILED. Giữ trạng thái, ghi giao dịch và cờ needsRefund. Thua cập
// nhật thì trả "99" để cổng gửi lại.
func (w *webhook) thuMuon(ctx context.Context, tb thongBao, p tradingdb.PaymentTheoIDRow) (TraLoi, error) {
	if err := tb.docMa(); err != nil {
		return TraLoi{}, err
	}
	meta, err := ganCanHoan(p.Metadata)
	if err != nil {
		return TraLoi{}, err
	}
	err = w.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q, luc := tradingdb.New(tx), w.luc()
		n, err := q.GanCanHoan(ctx, tradingdb.GanCanHoanParams{ID: p.ID, Status: p.Status, Version: p.Version, Metadata: meta, Luc: luc})
		if err != nil {
			return err
		}
		if n == 0 {
			return errThuaCapNhat
		}
		return themGiaoDich(ctx, q, tb, p.ID, luc)
	})
	if errors.Is(err, errThuaCapNhat) {
		w.log.WarnContext(ctx, "Concurrent modification on late success", slog.String("paymentId", p.ID.String()))
		return traLoiTrong, nil
	}
	if err != nil {
		return TraLoi{}, err
	}
	lyDo := muonHong
	if p.Status == daHetHan {
		lyDo = muonHetHan
	}
	w.baoMuon(ctx, tb, p.ID, lyDo)
	return traDaXuLy, nil
}

func (w *webhook) baoMuon(ctx context.Context, tb thongBao, id uuid.UUID, lyDo string) {
	w.log.ErrorContext(ctx, "PAYMENT_LATE_SUCCESS — provider charged after order/payment closed, needsRefund set",
		slog.String("paymentId", id.String()), slog.String("provider", tb.cong), slog.String("providerTxnId", tb.maGD),
		slog.String("amount", tb.SoTien), slog.String("reason", lyDo))
	w.muon.WithLabelValues(tb.cong, lyDo).Inc()
}

// docMa đặt maGD, ma: Prisma đòi chúng là chuỗi khi ghi.
func (tb *thongBao) docMa() error {
	if tb.MaGD.Kieu() != jsbody.KieuChuoi || tb.Ma.Kieu() != jsbody.KieuChuoi {
		return errTruongIPN
	}
	tb.maGD, tb.ma = tb.MaGD.ChuoiUTF8(), tb.Ma.ChuoiUTF8()
	return nil
}

// themGiaoDich ghi dòng WEBHOOK. provider_ref không unique (index thường), nên
// nhánh IdempotentReplay của Nest không bao giờ chạy.
func themGiaoDich(ctx context.Context, q *tradingdb.Queries, tb thongBao, id uuid.UUID, luc time.Time) error {
	st := "FAILED"
	if tb.ThanhCong {
		st = "SUCCESS"
	}
	return q.ThemGiaoDichWebhook(ctx, tradingdb.ThemGiaoDichWebhookParams{PaymentID: id, Status: st, Amount: tb.SoTien,
		ProviderRef: tb.maGD, ProviderCode: tb.ma, RawRequest: tb.Tho,
		RawResponse: json.RawMessage(`{"processedAt":"` + httpx.ChuoiISO(luc) + `"}`), Luc: luc})
}

// ganCanHoan port withNeedsRefund: giữ khoá cũ của metadata; metadata không
// phải object thì thay bằng object mới.
func ganCanHoan(metadata []byte) ([]byte, error) {
	v, err := docJSON(metadata)
	if err != nil {
		return nil, err
	}
	return ghepMetadata(v, []string{"needsRefund"}, []jsbody.Value{jsbody.Bool(true)}), nil
}

// ghepMetadata là { ...cu, khoa: gt }; cu không phải object thì bỏ.
func ghepMetadata(cu jsbody.Value, khoa []string, gt []jsbody.Value) []byte {
	var ks []string
	var vs []jsbody.Value
	for k, x := range cu.CacCap() {
		if !slices.Contains(khoa, k) {
			ks, vs = append(ks, k), append(vs, x)
		}
	}
	return jsbody.TaoObject(append(ks, khoa...), append(vs, gt...)).JSON()
}

func daDong(status string) bool { return status == daHetHan || status == daHong }

func paymentCuaIPN(v jsbody.Value) (uuid.UUID, error) {
	if v.Kieu() != jsbody.KieuChuoi {
		return uuid.UUID{}, errTruongIPN
	}
	s := v.ChuoiUTF8()
	id, err := uuid.Parse(s)
	if err == nil && strings.HasPrefix(strings.ToLower(s), "urn:") {
		err = errors.New("Postgres không nhận dạng urn")
	}
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("payment: mã trong IPN: %w", err)
	}
	return id, nil
}

func (w *webhook) luc() time.Time { return w.now().UTC().Truncate(time.Millisecond) }

func (w *webhook) trongTx(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	return trongTx(ctx, w.pool, w.han, w.log, f)
}

// trongTx chạy f trong một transaction có hạn han.
func trongTx(ctx context.Context, pool *pgxpool.Pool, han pg.HanTx, log *slog.Logger, f func(context.Context, pgx.Tx) error) error {
	tx, err := pg.BatDauTxHan(ctx, pool, han, log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, f); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
