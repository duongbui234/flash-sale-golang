// internal/trading/payment/hoan.go
//
// Port PaymentService.refund (payment.service.ts:492-793, 1264-1385, Nest 3ed244e).
package payment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
)

const (
	daHoan = "REFUNDED" // payment_status và order_status cùng chữ

	gdCho  = "PENDING" // payment_transaction_status
	gdXong = "SUCCESS"
	gdHong = "FAILED"

	// hanTxHoan: $transaction(…, { timeout: 10000 }) của hoàn tiền và chốt tay.
	hanTxHoan = 10 * time.Second
)

// HoanTien hoàn tiền một payment ở cổng đã thu. Mỗi lượt gồm ba bước: một
// transaction ngắn giữ số tiền định hoàn, gọi cổng không giữ transaction nào, rồi
// một transaction chốt kết quả. Số đã giữ chỉ được nhả khi cổng từ chối rõ ràng;
// kết quả không rõ thì lượt hoàn ở lại PENDING, chặn mọi lượt mới tới khi admin
// chốt tay (Chot).
type HoanTien struct {
	pool    *pgxpool.Pool
	q       *tradingdb.Queries
	cong    map[string]provider.CongHoan
	tenCac  []string // thứ tự đăng ký, vào thông điệp lỗi
	chuyen  *order.Chuyen
	voucher *voucher.GiamGia
	au      *audit.Bo // nil ⇒ không ghi audit
	han     pg.HanTx
	now     func() time.Time
	log     *slog.Logger
	khongRo *prometheus.CounterVec
}

// metricKhongRo: cùng tên, help và nhãn với PaymentMetrics của Nest.
func metricKhongRo(reg prometheus.Registerer) *prometheus.CounterVec {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "refund_unknown_outcome_total",
		Help: "Provider refund calls whose outcome is unknown; the REFUND transaction stays PENDING for manual resolution",
	}, []string{"provider"})
	if reg != nil {
		reg.MustRegister(c)
	}
	return c
}

// LenhHoan là RefundPaymentInput.
type LenhHoan struct {
	PaymentID string // đúng chữ khách gửi
	NguoiGoi  string // id admin
	IP        string
	LyDo      jsbody.Value
	DonDich   *uuid.UUID // chỉ hoàn đơn này, kể cả khi đã giao; nil ⇒ phần còn lại của payment
	YeuCauID  string     // yêu cầu hoàn gây ra lượt này; "" ⇒ không có
}

func loiCoMa(loai error, ma, msg string, chiTiet ...httpx.CapKV) error {
	return loiMa{loiHTTP: loiHTTP{loai: loai, msg: msg}, ma: ma, chiTiet: chiTiet}
}

func loiKhongCoPayment(id string) error {
	return loiHTTP{loai: httpx.ErrNotFound, msg: "Payment " + id + " not found"}
}

func loiDangHoan(id uuid.UUID) error {
	return loiCoMa(httpx.ErrConflict, "REFUND_IN_PROGRESS",
		"Payment "+id.String()+" đang có lượt hoàn chờ kết quả hoặc vừa thay đổi — không gọi cổng lần nữa")
}

func loiKhongConCho(id uuid.UUID, status string) error {
	return loiCoMa(httpx.ErrConflict, "REFUND_TXN_NOT_PENDING", "Giao dịch hoàn "+id.String()+" không còn PENDING (status="+status+")")
}

func (h *HoanTien) luc() time.Time { return h.now().UTC().Truncate(time.Millisecond) }

// paymentTheoID nhận id đã qua ParseUUIDPipe.
func (h *HoanTien) paymentTheoID(ctx context.Context, tho string) (tradingdb.PaymentTheoIDRow, error) {
	id, err := uuid.Parse(tho)
	if err != nil {
		return tradingdb.PaymentTheoIDRow{}, fmt.Errorf("payment: id %q: %w", tho, err)
	}
	p, err := h.q.PaymentTheoID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, loiKhongCoPayment(tho)
	}
	return p, err
}

// HoanChoAdmin là POST /admin/payments/{id}/refund: hoàn phần còn lại, rồi audit.
func (h *HoanTien) HoanChoAdmin(ctx context.Context, l LenhHoan, ng audit.Nguon) (*KetQuaHoan, error) {
	kq, err := h.Hoan(ctx, l)
	if err != nil {
		return nil, err
	}
	maHoan := jsbody.Null()
	if kq.ProviderRefundID != nil {
		maHoan = jsbody.Chuoi(*kq.ProviderRefundID)
	}
	h.ghiAudit(ctx, audit.Muc{UserID: l.NguoiGoi, Action: "payment.refund", EntityType: "Payment", EntityID: l.PaymentID, Nguon: ng,
		NewValue: jsbody.TaoObject([]string{"amount", "reason", "providerRefundId"}, []jsbody.Value{jsbody.Chuoi(kq.Amount), l.LyDo, maHoan}).JSON()})
	return kq, nil
}

func (h *HoanTien) ghiAudit(ctx context.Context, m audit.Muc) {
	if h.au != nil {
		h.au.Ghi(ctx, m)
	}
}

// phanHoan là một lượt hoàn đã qua mọi kiểm tra, trước khi giữ tiền.
type phanHoan struct {
	soTien  decimal.Decimal
	hoanDu  bool        // cả payment trong một lượt
	canHoan bool        // chỉ hoàn phần thu thừa (metadata.needsRefund), không chuyển đơn nào
	donHuy  []uuid.UUID // các đơn CANCELLED mà lượt canHoan trả tiền
}

// Hoan gọi cổng nhiều nhất một lần cho mỗi khoản. Lỗi trả về khi cổng từ chối là
// 422 REFUND_FAILED, khi không rõ kết quả là 502 REFUND_OUTCOME_UNKNOWN.
func (h *HoanTien) Hoan(ctx context.Context, l LenhHoan) (*KetQuaHoan, error) {
	p, err := h.paymentTheoID(ctx, l.PaymentID)
	if err != nil {
		return nil, err
	}
	maGD, err := h.maGiaoDich(ctx, p)
	if err != nil {
		return nil, err
	}
	ph, err := h.tinhPhan(ctx, p, l)
	if err != nil {
		return nil, err
	}
	cong, co := h.cong[p.Provider]
	if !co {
		return nil, loiCongLa(p.Provider, h.tenCac)
	}
	txn, err := h.gianhQuyen(ctx, p, l, ph)
	if err != nil {
		return nil, err
	}

	kq := h.goiCong(ctx, cong, p, txn, provider.YeuCauHoan{PaymentID: p.ID.String(), MaGD: maGD, IP: l.IP, NguoiGoi: l.NguoiGoi,
		SoTien: ph.soTien, HoanDu: ph.hoanDu, LyDo: l.LyDo})
	switch kq.KetCuc {
	case provider.HoanXong:
	case provider.HoanTuChoi:
		return nil, h.biTuChoi(ctx, p, txn, ph, kq)
	default:
		return nil, h.khongRoKetQua(ctx, p, txn, ph, kq)
	}

	g, err := ghiTuKetQua(kq)
	if err == nil {
		err = h.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return h.chotXong(ctx, tx, luotXong{paymentID: p.ID, txn: txn, soTien: ph.soTien, donDich: chuoiID(l.DonDich), canHoan: ph.canHoan,
				nguoi: l.NguoiGoi, lyDo: l.LyDo.ChuoiUTF8(), ghi: g})
		})
	}
	if err != nil {
		// Cổng đã trả tiền mà không ghi được: lượt hoàn còn PENDING, cần người chốt tay.
		h.log.ErrorContext(ctx, "REFUND_SETTLE_FAILED — provider refunded but local settlement failed", slog.String("paymentId", p.ID.String()),
			slog.String("refundTxnId", txn.String()), slog.Any("providerRefundId", kq.MaHoan), slog.String("amount", ph.soTien.String()), slog.Any("err", err))
		return nil, err
	}
	return &KetQuaHoan{Success: true, RefundTransactionID: txn, ProviderRefundID: kq.MaHoan, Amount: ph.soTien.String(), RefundedAt: httpx.NewTime(h.now())}, nil
}

func chuoiID(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// daThuMuon: payment đã đóng mà cổng vẫn thu tiền (spec SP4b §5.2).
func daThuMuon(p tradingdb.PaymentTheoIDRow, meta jsbody.Value) bool {
	return laTrue(meta, "needsRefund") && daDong(p.Status)
}

// maGiaoDich kiểm payment hoàn được và không có lượt hoàn nào đang chờ, rồi trả mã
// giao dịch thu tiền ở cổng.
func (h *HoanTien) maGiaoDich(ctx context.Context, p tradingdb.PaymentTheoIDRow) (string, error) {
	meta, err := docJSON(p.Metadata)
	if err != nil {
		return "", err
	}
	thuMuon := daThuMuon(p, meta)
	if p.Status != daThu && !thuMuon {
		return "", loiCoMa(httpx.ErrBadRequest, "CANNOT_REFUND", "Cannot refund payment with status="+p.Status)
	}
	if cho, err := h.q.CoLuotHoanCho(ctx, p.ID); err != nil {
		return "", err
	} else if cho {
		return "", loiDangHoan(p.ID)
	}
	ma := p.ProviderTxnID
	if thuMuon {
		if ma, err = h.q.MaGiaoDichThuMuon(ctx, p.ID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}
	if ma == nil || *ma == "" {
		return "", loiHTTP{loai: httpx.ErrBadRequest, msg: "Missing providerTxnId — cannot trigger refund"}
	}
	return *ma, nil
}

// tinhPhan quyết định hoàn bao nhiêu, và từ chối trước khi giữ tiền mọi lượt mà
// bước chốt sẽ không làm được.
func (h *HoanTien) tinhPhan(ctx context.Context, p tradingdb.PaymentTheoIDRow, l LenhHoan) (phanHoan, error) {
	meta, err := docJSON(p.Metadata)
	if err != nil {
		return phanHoan{}, err
	}
	dons, err := h.q.DonDeHoan(ctx, p.GroupID)
	if err != nil {
		return phanHoan{}, err
	}
	truoc, err := luotHoanDaGiu(ctx, h.q, p.ID)
	if err != nil {
		return phanHoan{}, err
	}
	ph := phanHoan{canHoan: l.DonDich == nil && laTrue(meta, "needsRefund")}
	if l.DonDich == nil && !ph.canHoan {
		if daGui := locDon(dons, "SHIPPED", "DELIVERED", "COMPLETED"); len(daGui) > 0 {
			return phanHoan{}, loiCoMa(httpx.ErrBadRequest, "CANNOT_FULL_REFUND", fmt.Sprintf("%d orders đã ship — cần Return Flow (Phase 12)", len(daGui)),
				httpx.CapKV{Key: "shippedOrderIds", GiaTri: mangID(daGui)})
		}
	}
	conLai := p.Amount.Sub(p.RefundedAmount)
	switch {
	case l.DonDich != nil:
		if ph.soTien, err = tienDonDich(dons, truoc, *l.DonDich); err != nil {
			return phanHoan{}, err
		}
	case ph.canHoan && p.Status == daThu:
		no, err := donHuyChuaTra(ctx, h.q, dons, truoc)
		if err != nil {
			return phanHoan{}, err
		}
		for _, d := range no {
			ph.soTien = ph.soTien.Add(d.TotalPrice)
		}
		ph.donHuy = cacID(no)
	default:
		if ph.canHoan {
			ph.donHuy = cacID(locDon(dons, donDaHuy))
		}
		ph.soTien = conLai
	}

	if !ph.soTien.IsPositive() {
		return phanHoan{}, loiCoMa(httpx.ErrBadRequest, "ALREADY_REFUNDED", "Payment không còn tiền để hoàn")
	}
	if ph.soTien.GreaterThan(conLai) {
		return phanHoan{}, loiCoMa(httpx.ErrBadRequest, "REFUND_AMOUNT_EXCEEDED", fmt.Sprintf("Số hoàn %s vượt phần còn lại %s", ph.soTien, conLai))
	}
	var ket []tradingdb.DonDeHoanRow
	for _, d := range donSeChuyen(dons, chuoiID(l.DonDich), ph.canHoan) {
		if !order.DuocChuyen(d.Status, daHoan) {
			ket = append(ket, d)
		}
	}
	if len(ket) > 0 {
		st := make([]string, len(ket))
		for i, d := range ket {
			st[i] = d.Status
		}
		return phanHoan{}, loiCoMa(httpx.ErrBadRequest, "REFUND_ORDER_NOT_REFUNDABLE",
			fmt.Sprintf("%d đơn không chuyển sang REFUNDED được (%s) — không thể hoàn tiền", len(ket), strings.Join(st, ", ")),
			httpx.CapKV{Key: "orderIds", GiaTri: mangID(ket)})
	}
	ph.hoanDu = p.RefundedAmount.IsZero() && ph.soTien.Equal(p.Amount)
	return ph, nil
}

func tienDonDich(dons []tradingdb.DonDeHoanRow, truoc []jsbody.Value, id uuid.UUID) (decimal.Decimal, error) {
	i := slices.IndexFunc(dons, func(d tradingdb.DonDeHoanRow) bool { return d.ID == id })
	if i < 0 {
		return decimal.Zero, loiCoMa(httpx.ErrBadRequest, "REFUND_TARGET_ORDER_NOT_FOUND", "Target order không thuộc payment group")
	}
	d := dons[i]
	if d.Status != "DELIVERED" && d.Status != "COMPLETED" && d.Status != donDaHuy {
		return decimal.Zero, loiCoMa(httpx.ErrBadRequest, "REFUND_TARGET_ORDER_NOT_FULFILLED",
			"Target order status="+d.Status+" không đủ điều kiện refund workflow")
	}
	if daHoanDon(truoc, id.String()) {
		return decimal.Zero, loiCoMa(httpx.ErrBadRequest, "ALREADY_REFUNDED", "Đơn này đã được hoàn tiền")
	}
	return d.TotalPrice, nil
}

// gianhQuyen cộng trước số định hoàn và ghi lượt hoàn PENDING. Thua một lượt khác
// là 409, cổng chưa bị gọi.
func (h *HoanTien) gianhQuyen(ctx context.Context, p tradingdb.PaymentTheoIDRow, l LenhHoan, ph phanHoan) (id uuid.UUID, err error) {
	khoa := []string{"reason", "initiatedBy", "amount"}
	gt := []jsbody.Value{l.LyDo, jsbody.Chuoi(l.NguoiGoi), jsbody.Chuoi(ph.soTien.String())}
	if l.DonDich != nil {
		khoa, gt = append(khoa, "targetOrderId"), append(gt, jsbody.Chuoi(l.DonDich.String()))
	}
	if l.YeuCauID != "" {
		khoa, gt = append(khoa, "refundRequestId"), append(gt, jsbody.Chuoi(l.YeuCauID))
	}
	if ph.canHoan {
		ds := make([]jsbody.Value, len(ph.donHuy))
		for i, d := range ph.donHuy {
			ds[i] = jsbody.Chuoi(d.String())
		}
		khoa, gt = append(khoa, "needsRefund", "coveredOrderIds"), append(gt, jsbody.Bool(true), jsbody.TaoMang(ds))
	}
	err = h.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q, luc := tradingdb.New(tx), h.luc()
		if cho, err := q.CoLuotHoanCho(ctx, p.ID); err != nil {
			return err
		} else if cho {
			return loiDangHoan(p.ID)
		}
		n, err := q.GiuTienHoan(ctx, tradingdb.GiuTienHoanParams{ID: p.ID, Version: p.Version, Status: p.Status, SoTien: ph.soTien, Luc: luc})
		if err != nil {
			return err
		}
		if n == 0 {
			return loiDangHoan(p.ID)
		}
		id, err = q.ThemLuotHoan(ctx, tradingdb.ThemLuotHoanParams{PaymentID: p.ID, Amount: ph.soTien, RawRequest: jsbody.TaoObject(khoa, gt).JSON(), Luc: luc})
		return err
	})
	return id, err
}

// goiCong đọc ngày thanh toán gốc trước khi gửi: đọc hỏng thì chưa gửi gì, là từ
// chối chứ không phải không rõ.
func (h *HoanTien) goiCong(ctx context.Context, cong provider.CongHoan, p tradingdb.PaymentTheoIDRow, txn uuid.UUID, y provider.YeuCauHoan) provider.KetQuaHoan {
	goc, err := h.ngayGoc(ctx, p)
	if err != nil {
		h.log.WarnContext(ctx, "Refund not sent, original payment date unavailable", slog.String("paymentId", y.PaymentID),
			slog.String("refundTxnId", txn.String()), slog.Any("err", err))
		ma, msg := "REFUND_NOT_SENT", "Không đọc được ngày thanh toán gốc, chưa gửi yêu cầu hoàn: "+err.Error()
		return provider.KetQuaHoan{KetCuc: provider.HoanTuChoi, MaLoi: &ma, Loi: jsbody.Chuoi(msg),
			Tho: jsbody.TaoObject([]string{"error"}, []jsbody.Value{jsbody.Chuoi(err.Error())}).JSON()}
	}
	y.TaoGoc = goc
	return cong.Hoan(ctx, y)
}

// ngayGoc là ngày VNPay đã nhận ở lượt thanh toán (vnp_TransactionDate phải trùng):
// vnp_CreateDate trong URL của dòng CHARGE đầu, không có thì created_at.
func (h *HoanTien) ngayGoc(ctx context.Context, p tradingdb.PaymentTheoIDRow) (time.Time, error) {
	if p.Provider != "VNPAY" {
		return p.CreatedAt, nil
	}
	b, err := h.q.ChargeDau(ctx, p.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return p.CreatedAt, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	v, err := docJSON(b)
	if err != nil {
		return time.Time{}, err
	}
	u, _ := v.Lay("paymentUrl")
	if t, co := ngayTrongURL(u); co {
		return t, nil
	}
	return p.CreatedAt, nil
}

// ngayTrongURL đọc vnp_CreateDate (yyyyMMddHHmmss, GMT+7) của một URL thanh toán.
// Date.UTC của JS cho tháng, ngày, giờ tràn sang đơn vị sau, time.Date cũng vậy.
func ngayTrongURL(v jsbody.Value) (time.Time, bool) {
	if v.Kieu() != jsbody.KieuChuoi {
		return time.Time{}, false
	}
	u, err := url.Parse(v.ChuoiUTF8())
	if err != nil || u.Scheme == "" {
		return time.Time{}, false
	}
	s := u.Query().Get("vnp_CreateDate")
	if len(s) != 14 || strings.Trim(s, "0123456789") != "" {
		return time.Time{}, false
	}
	so := func(i, n int) (x int) {
		for _, c := range s[i : i+n] {
			x = x*10 + int(c-'0')
		}
		return x
	}
	return time.Date(so(0, 4), time.Month(so(4, 2)), so(6, 2), so(8, 2)-7, so(10, 2), so(12, 2), 0, time.UTC), true
}

// ── Kết cục ─────────────────────────────────────────────────────────────────

// ghiHoan là phần kết quả ghi vào dòng REFUND; nil ⇒ giữ cột.
type ghiHoan struct {
	maHoan, maLoi, loi *string
	tho                []byte
}

// ghiTuKetQua từ chối thông điệp cổng không phải chuỗi, như Prisma.
func ghiTuKetQua(k provider.KetQuaHoan) (ghiHoan, error) {
	g := ghiHoan{maHoan: k.MaHoan, maLoi: k.MaLoi, tho: k.Tho}
	switch k.Loi.Kieu() {
	case jsbody.KieuUndefined:
	case jsbody.KieuChuoi:
		s := k.Loi.ChuoiUTF8()
		g.loi = &s
	default:
		return ghiHoan{}, errors.New("payment: thông điệp cổng hoàn không phải chuỗi")
	}
	return g, nil
}

func (g ghiHoan) ghi(ctx context.Context, q *tradingdb.Queries, id uuid.UUID, sang string) (int64, error) {
	return q.GhiKetQuaHoan(ctx, tradingdb.GhiKetQuaHoanParams{ID: id, Sang: sang, ProviderRef: g.maHoan, ProviderCode: g.maLoi, ErrorMessage: g.loi, RawResponse: g.tho})
}

// khongRoKetQua giữ lượt hoàn PENDING và số đã giữ, chỉ lưu câu trả lời của cổng để
// admin đối chiếu.
func (h *HoanTien) khongRoKetQua(ctx context.Context, p tradingdb.PaymentTheoIDRow, txn uuid.UUID, ph phanHoan, kq provider.KetQuaHoan) error {
	g, err := ghiTuKetQua(kq)
	if err != nil {
		return err
	}
	if _, err := g.ghi(ctx, h.q, txn, gdCho); err != nil {
		return err
	}
	ma := ""
	if kq.MaLoi != nil {
		ma = *kq.MaLoi
	}
	h.log.ErrorContext(ctx, "REFUND_OUTCOME_UNKNOWN — refund kept PENDING, resolve manually after checking provider", slog.String("paymentId", p.ID.String()),
		slog.String("refundTxnId", txn.String()), slog.String("provider", p.Provider), slog.String("amount", ph.soTien.String()), slog.String("errorCode", ma))
	h.khongRo.WithLabelValues(p.Provider).Inc()
	return loiCoMa(httpx.ErrBadGateway, "REFUND_OUTCOME_UNKNOWN", "Cổng hoàn tiền không trả kết quả rõ ràng — giao dịch hoàn giữ PENDING, cần chốt tay",
		httpx.CapKV{Key: "refundTransactionId", GiaTri: jsjson.AppendChuoi(nil, txn.String())})
}

func (h *HoanTien) biTuChoi(ctx context.Context, p tradingdb.PaymentTheoIDRow, txn uuid.UUID, ph phanHoan, kq provider.KetQuaHoan) error {
	g, err := ghiTuKetQua(kq)
	if err != nil {
		return err
	}
	if err := h.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error { return h.chotHong(ctx, tx, p.ID, txn, ph.soTien, g) }); err != nil {
		return err
	}
	msg := "Provider refund failed"
	if g.loi != nil {
		msg = *g.loi
	}
	var ct []httpx.CapKV
	if g.maLoi != nil {
		ct = []httpx.CapKV{{Key: "providerErrorCode", GiaTri: jsjson.AppendChuoi(nil, *g.maLoi)}}
	}
	return loiBiTuChoi{loiMa{loiHTTP: loiHTTP{loai: httpx.ErrUnprocessable, msg: msg}, ma: "REFUND_FAILED", chiTiet: ct}}
}

// loiBiTuChoi mang nguyên văn câu của cổng, kể cả câu rỗng.
type loiBiTuChoi struct{ loiMa }

func (loiBiTuChoi) NguyenVan() {}

// chotHong port applyRefundDeclined: lượt hoàn FAILED, nhả số đã giữ.
func (h *HoanTien) chotHong(ctx context.Context, tx pgx.Tx, paymentID, txn uuid.UUID, soTien decimal.Decimal, g ghiHoan) error {
	q := tradingdb.New(tx)
	if n, err := g.ghi(ctx, q, txn, gdHong); err != nil {
		return err
	} else if n == 0 {
		return loiKhongConCho(txn, "not PENDING")
	}
	return q.NhaTienHoan(ctx, tradingdb.NhaTienHoanParams{ID: paymentID, SoTien: soTien, Luc: h.luc()})
}

// luotXong là một lượt hoàn mà cổng (hay admin) xác nhận đã trả tiền.
type luotXong struct {
	paymentID, txn uuid.UUID
	soTien         decimal.Decimal
	donDich        string // "" ⇒ không có
	canHoan        bool
	nguoi, lyDo    string
	ghi            ghiHoan
}

// chotXong port applyRefundSucceeded: chuyển đơn sang REFUNDED, đóng payment khi đã
// hoàn đủ, gỡ needsRefund khi không còn đơn nào phải trả, và trả lượt mã một lần khi
// cả payment đã hoàn.
func (h *HoanTien) chotXong(ctx context.Context, tx pgx.Tx, l luotXong) error {
	q := tradingdb.New(tx)
	if n, err := l.ghi.ghi(ctx, q, l.txn, gdXong); err != nil {
		return err
	} else if n == 0 {
		return loiKhongConCho(l.txn, "not PENDING")
	}
	p, err := q.PaymentTheoID(ctx, l.paymentID)
	if err != nil {
		return err
	}
	dons, err := q.DonDeHoan(ctx, p.GroupID)
	if err != nil {
		return err
	}
	metaDon := jsbody.TaoObject([]string{"paymentId", "refundTxnId", "refundAmount"},
		[]jsbody.Value{jsbody.Chuoi(p.ID.String()), jsbody.Chuoi(l.txn.String()), jsbody.Chuoi(l.soTien.String())}).JSON()
	for _, d := range donSeChuyen(dons, l.donDich, l.canHoan) {
		if err := h.chuyen.TrongTx(ctx, tx, order.YeuCauChuyen{DonID: d.ID, Sang: daHoan, NguoiDoi: l.nguoi, LyDo: "Refund: " + l.lyDo, Metadata: metaDon}); err != nil {
			return err
		}
	}

	daDu := p.RefundedAmount.GreaterThanOrEqual(p.Amount)
	meta, err := docJSON(p.Metadata)
	if err != nil {
		return err
	}
	goCo := false
	if laTrue(meta, "needsRefund") {
		if goCo = daDu; !daDu && p.Status == daThu {
			truoc, err := luotHoanDaGiu(ctx, q, p.ID)
			if err != nil {
				return err
			}
			no, err := donHuyChuaTra(ctx, q, dons, truoc)
			if err != nil {
				return err
			}
			goCo = len(no) == 0
		}
	}
	if !daDu && !goCo {
		return nil
	}
	luc := h.luc()
	u := tradingdb.ChotHoanPaymentParams{ID: p.ID, Version: p.Version, DaDu: daDu, Luc: luc}
	if goCo {
		u.Metadata = ghepMetadata(meta, []string{"needsRefund", "needsRefundClearedAt", "needsRefundClearedByTxnId"},
			[]jsbody.Value{jsbody.Bool(false), jsbody.Chuoi(httpx.ChuoiISO(luc)), jsbody.Chuoi(l.txn.String())})
	}
	if n, err := q.ChotHoanPayment(ctx, u); err != nil {
		return err
	} else if n == 0 {
		return loiCoMa(httpx.ErrConflict, "PAYMENT_CONCURRENT_MODIFICATION", "Payment "+p.ID.String()+" modified during refund")
	}
	if daDu && p.UserID != nil {
		return h.voucher.Nha(ctx, tx, p.GroupID, *p.UserID)
	}
	return nil
}

func (h *HoanTien) trongTx(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	return trongTx(ctx, h.pool, h.han, h.log, f)
}

// ── Đơn nào đã hoàn, đơn nào phải trả ───────────────────────────────────────

// DonDaHoan: đơn đã có lượt hoàn xong hay đang chờ. donID đúng chữ khách gửi: Nest so
// chuỗi, nên id viết hoa không khớp lượt nào (NB-155).
func (h *HoanTien) DonDaHoan(ctx context.Context, paymentID uuid.UUID, donID string) (bool, error) {
	ds, err := luotHoanDaGiu(ctx, h.q, paymentID)
	return daHoanDon(ds, donID), err
}

// luotHoanDaGiu là raw_request của các lượt hoàn đang giữ tiền của payment.
func luotHoanDaGiu(ctx context.Context, q *tradingdb.Queries, paymentID uuid.UUID) ([]jsbody.Value, error) {
	rows, err := q.LuotHoanDaGiu(ctx, paymentID)
	if err != nil {
		return nil, err
	}
	ds := make([]jsbody.Value, len(rows))
	for i, b := range rows {
		if ds[i], err = docJSON(b); err != nil {
			return nil, err
		}
	}
	return ds, nil
}

// daHoanDon port refundCoversOrder trên mọi lượt: đơn là đích của lượt hoàn, hay nằm
// trong coveredOrderIds của lượt hoàn needsRefund.
func daHoanDon(luot []jsbody.Value, donID string) bool {
	laDon := func(v jsbody.Value) bool { return v.Kieu() == jsbody.KieuChuoi && v.ChuoiWTF8() == donID }
	return slices.ContainsFunc(luot, func(raw jsbody.Value) bool {
		dich, _ := raw.Lay("targetOrderId")
		gom, _ := raw.Lay("coveredOrderIds")
		return laDon(dich) || slices.ContainsFunc(gom.Mang(), laDon)
	})
}

// donSeChuyen port ordersMovedByRefund.
func donSeChuyen(dons []tradingdb.DonDeHoanRow, donDich string, canHoan bool) []tradingdb.DonDeHoanRow {
	if donDich != "" {
		return slices.DeleteFunc(slices.Clone(dons), func(d tradingdb.DonDeHoanRow) bool { return d.ID.String() != donDich || d.Status == donDaHuy })
	}
	if canHoan {
		return nil
	}
	return locDon(dons, donDaTra, "PROCESSING")
}

// donHuyChuaTra port cancelledOrdersOwed: đơn CANCELLED mà tiền đã thu, chưa lượt hoàn
// nào trả, và không có yêu cầu hoàn PENDING (đơn đó hoàn qua duyệt yêu cầu).
func donHuyChuaTra(ctx context.Context, q *tradingdb.Queries, dons []tradingdb.DonDeHoanRow, truoc []jsbody.Value) ([]tradingdb.DonDeHoanRow, error) {
	huy := slices.DeleteFunc(locDon(dons, donDaHuy), func(d tradingdb.DonDeHoanRow) bool { return daHoanDon(truoc, d.ID.String()) })
	if len(huy) == 0 {
		return nil, nil
	}
	dangXin, err := q.DonDangXinHoan(ctx, cacID(huy))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(huy, func(d tradingdb.DonDeHoanRow) bool { return slices.Contains(dangXin, d.ID) }), nil
}

func locDon(dons []tradingdb.DonDeHoanRow, st ...string) (ra []tradingdb.DonDeHoanRow) {
	for _, d := range dons {
		if slices.Contains(st, d.Status) {
			ra = append(ra, d)
		}
	}
	return ra
}

func cacID(dons []tradingdb.DonDeHoanRow) []uuid.UUID {
	ra := make([]uuid.UUID, len(dons))
	for i, d := range dons {
		ra[i] = d.ID
	}
	return ra
}

func mangID(dons []tradingdb.DonDeHoanRow) []byte {
	ds := make([]string, len(dons))
	for i, d := range dons {
		ds[i] = d.ID.String()
	}
	return mangChuoi(ds)
}

// ── JSON ────────────────────────────────────────────────────────────────────

// docJSON đọc một cột jsonb; NULL là undefined.
func docJSON(b []byte) (jsbody.Value, error) {
	if b == nil {
		return jsbody.Undefined, nil
	}
	v, err := jsbody.Parse(b)
	if err != nil {
		return jsbody.Value{}, fmt.Errorf("payment: cột jsonb: %w", err)
	}
	return v, nil
}

func laTrue(v jsbody.Value, khoa string) bool {
	x, _ := v.Lay(khoa)
	return x.Kieu() == jsbody.KieuBool && x.Bool()
}
