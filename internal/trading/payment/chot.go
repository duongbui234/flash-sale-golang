// internal/trading/payment/chot.go
//
// Port PaymentService.resolveRefundTransaction (payment.service.ts:795-927, Nest
// 3ed244e).
package payment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// choThemChot là REFUND_RESOLVE_GRACE_MS.
const choThemChot = 30 * time.Second

// LenhChot: admin đã xem trên trang của cổng và chốt một lượt hoàn PENDING. Không
// gọi cổng. PaymentID, TxnID đúng chữ khách gửi.
type LenhChot struct {
	PaymentID, TxnID, KetQua string // KetQua: gdXong hay gdHong
	GhiChu                   jsbody.Value
	NguoiGoi                 string
	Nguon                    audit.Nguon
}

// Chot: SUCCESS như lượt hoàn thành công, và duyệt luôn yêu cầu hoàn liên kết nếu còn
// PENDING; FAILED nhả số đã giữ, yêu cầu liên kết giữ PENDING để duyệt lại. Lượt hoàn
// còn trẻ hơn thời gian một lượt gọi cổng có thể đang chạy thì chưa cho chốt.
func (h *HoanTien) Chot(ctx context.Context, l LenhChot) (*KetQuaChot, error) {
	p, err := h.paymentTheoID(ctx, l.PaymentID)
	if err != nil {
		return nil, err
	}
	txnID, err := uuid.Parse(l.TxnID)
	if err != nil {
		return nil, fmt.Errorf("payment: id giao dịch %q: %w", l.TxnID, err)
	}
	t, err := h.q.LuotHoanTheoID(ctx, tradingdb.LuotHoanTheoIDParams{ID: txnID, PaymentID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, loiCoMa(httpx.ErrNotFound, "REFUND_TXN_NOT_FOUND", "Refund transaction "+l.TxnID+" not found")
	}
	if err != nil {
		return nil, err
	}
	if t.Status != gdCho {
		return nil, loiKhongConCho(t.ID, t.Status)
	}
	if moc := t.CreatedAt.Add(h.lauNhat() + choThemChot); h.luc().Before(moc) {
		iso := httpx.ChuoiISO(moc)
		return nil, loiCoMa(httpx.ErrConflict, "REFUND_TXN_IN_FLIGHT", "Giao dịch hoàn "+t.ID.String()+" có thể còn đang gọi cổng — chỉ chốt tay được từ "+iso,
			httpx.CapKV{Key: "resolvableAt", GiaTri: jsjson.AppendChuoi(nil, iso)})
	}

	raw, err := docJSON(t.RawRequest)
	if err != nil {
		return nil, err
	}
	traLoi, err := docJSON(t.RawResponse)
	if err != nil {
		return nil, err
	}
	chu := jsbody.Chuoi
	g := ghiHoan{tho: ghepMetadata(traLoi, []string{"resolution"}, []jsbody.Value{jsbody.TaoObject([]string{"result", "note", "resolvedBy", "resolvedAt"},
		[]jsbody.Value{chu(l.KetQua), l.GhiChu, chu(l.NguoiGoi), chu(httpx.ChuoiISO(h.luc()))})})}
	kq := &KetQuaChot{RefundTransactionID: t.ID, Result: l.KetQua, Amount: t.Amount.String(), RefundRequestID: truongChuoi(raw, "refundRequestId")}

	daDuyet := false
	if l.KetQua == gdHong {
		loi := "Admin chốt FAILED: " + l.GhiChu.ChuoiUTF8()
		g.loi = &loi
		err = h.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error { return h.chotHong(ctx, tx, p.ID, t.ID, t.Amount, g) })
	} else {
		x := luotXong{paymentID: p.ID, txn: t.ID, soTien: t.Amount, canHoan: laTrue(raw, "needsRefund"), nguoi: l.NguoiGoi, lyDo: l.GhiChu.ChuoiUTF8(), ghi: g}
		if s := truongChuoi(raw, "targetOrderId"); s != nil {
			x.donDich = *s
		}
		if s := truongChuoi(raw, "reason"); s != nil {
			x.lyDo = *s
		}
		err = h.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := h.chotXong(ctx, tx, x); err != nil || kq.RefundRequestID == nil {
				return err
			}
			daDuyet, err = h.duyetTheoChot(ctx, tx, *kq.RefundRequestID, l, x)
			return err
		})
	}
	if err != nil {
		return nil, err
	}

	if daDuyet {
		h.ghiAudit(ctx, AuditDuyet(l.NguoiGoi, *kq.RefundRequestID, kq.Amount, l.Nguon))
	}
	moi, err := h.q.PaymentTheoID(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	kq.PaymentStatus = moi.Status
	ycID := jsbody.Null()
	if kq.RefundRequestID != nil {
		ycID = chu(*kq.RefundRequestID)
	}
	h.ghiAudit(ctx, audit.Muc{UserID: l.NguoiGoi, Action: "payment.refund.resolve", EntityType: "Payment", EntityID: l.PaymentID, Nguon: l.Nguon,
		NewValue: jsbody.TaoObject([]string{"refundTransactionId", "result", "note", "amount", "refundRequestId"},
			[]jsbody.Value{chu(l.TxnID), chu(l.KetQua), l.GhiChu, chu(kq.Amount), ycID}).JSON()})
	return kq, nil
}

// lauNhat là thời gian lâu nhất một lượt gọi cổng còn có thể đang chạy.
func (h *HoanTien) lauNhat() (d time.Duration) {
	for _, c := range h.cong {
		d = max(d, c.HanHoan())
	}
	return d
}

// duyetTheoChot duyệt yêu cầu hoàn còn PENDING; false là yêu cầu đã xử lý xong từ trước.
func (h *HoanTien) duyetTheoChot(ctx context.Context, tx pgx.Tx, yeuCauID string, l LenhChot, x luotXong) (bool, error) {
	id, err := uuid.Parse(yeuCauID)
	if err != nil {
		return false, fmt.Errorf("payment: refundRequestId %q: %w", yeuCauID, err)
	}
	admin, err := uuid.Parse(l.NguoiGoi)
	if err != nil {
		return false, err
	}
	luc := h.luc()
	yc, err := tradingdb.New(tx).DuyetYeuCauKhiChot(ctx, tradingdb.DuyetYeuCauKhiChotParams{ID: id, AdminUserID: admin, AdminNote: l.GhiChu.ChuoiUTF8(),
		PaymentID: x.paymentID, RefundedAmount: x.soTien, Luc: luc})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, GhiSuKienDuyet(ctx, tx, SuKienDuyet{RefundRequestID: yeuCauID, OrderID: yc.OrderID, BuyerID: yc.UserID, PaymentID: x.paymentID, Amount: x.soTien.String()}, luc)
}

// SuKienDuyet là payload của refund.approved. RefundRequestID đúng chữ khách gửi.
type SuKienDuyet struct {
	RefundRequestID string    `json:"refundRequestId"`
	OrderID         uuid.UUID `json:"orderId"`
	BuyerID         uuid.UUID `json:"buyerId"`
	PaymentID       uuid.UUID `json:"paymentId"`
	Amount          string    `json:"amount"`
}

// GhiSuKienDuyet và AuditDuyet: yêu cầu hoàn được duyệt để lại cùng một sự kiện và
// cùng một dòng audit, dù duyệt trực tiếp hay qua chốt tay.
func GhiSuKienDuyet(ctx context.Context, tx pgx.Tx, s SuKienDuyet, luc time.Time) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return outbox.Ghi(ctx, tx, outbox.SuKien{AggregateType: "RefundRequest", AggregateID: s.RefundRequestID, EventType: "refund.approved", Payload: b}, luc)
}

func AuditDuyet(admin, yeuCauID, soTien string, ng audit.Nguon) audit.Muc {
	return audit.Muc{UserID: admin, Action: "refund.approved", EntityType: "RefundRequest", EntityID: yeuCauID, Nguon: ng,
		OldValue: json.RawMessage(`{"status":"PENDING"}`),
		NewValue: jsbody.TaoObject([]string{"status", "amount"}, []jsbody.Value{jsbody.Chuoi("APPROVED"), jsbody.Chuoi(soTien)}).JSON()}
}

// truongChuoi là v[khoa] khi nó là chuỗi, không thì nil.
func truongChuoi(v jsbody.Value, khoa string) *string {
	x, _ := v.Lay(khoa)
	if x.Kieu() != jsbody.KieuChuoi {
		return nil
	}
	s := x.ChuoiUTF8()
	return &s
}
