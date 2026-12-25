// internal/trading/refund/ghi.go
//
// Port create, cancel, approve, reject của RefundService (refund.service.ts, Nest
// 3ed244e).
package refund

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment"
)

const (
	ycCho = "PENDING" // trading."RefundRequestStatus"

	donDaHuy = "CANCELLED"
	payXong  = "COMPLETED"
	payHoan  = "REFUNDED"

	soNgayHoan = 7 // REFUND_WINDOW_DAYS
)

func xungDot(msg string) error { return loiHTTP{loai: httpx.ErrConflict, msg: msg} }

func loiDaXuLy() error { return xungDot("Yêu cầu không tồn tại hoặc đã được xử lý") }

// loiBiKhoa: 409 có code riêng.
type loiBiKhoa struct{ loiHTTP }

func (loiBiKhoa) MaLoi() string { return "REFUND_REQUEST_LOCKED" }

// hoanTien là phần payment.HoanTien mà yêu cầu hoàn cần.
type hoanTien interface {
	Hoan(ctx context.Context, l payment.LenhHoan) (*payment.KetQuaHoan, error)
	DonDaHoan(ctx context.Context, paymentID uuid.UUID, donID string) (bool, error)
}

// ghi là vòng đời yêu cầu hoàn: người mua tạo và huỷ, admin duyệt và từ chối. Mọi id
// nhận vào đúng chữ khách gửi (đã qua ParseUUIDPipe) và đi nguyên vào audit, outbox.
type ghi struct {
	pool *pgxpool.Pool
	q    *tradingdb.Queries
	hoan hoanTien
	au   *audit.Bo // nil ⇒ không ghi audit
	han  pg.HanTx
	now  func() time.Time
	log  *slog.Logger
}

func (g *ghi) luc() time.Time { return g.now().UTC().Truncate(time.Millisecond) }

func (g *ghi) ghiAudit(ctx context.Context, m audit.Muc) {
	if g.au != nil {
		m.EntityType = "RefundRequest"
		g.au.Ghi(ctx, m)
	}
}

func doiTrangThai(uid uuid.UUID, viec, id, sang string, ng audit.Nguon) audit.Muc {
	return audit.Muc{UserID: uid.String(), Action: viec, EntityID: id, Nguon: ng,
		OldValue: json.RawMessage(`{"status":"PENDING"}`), NewValue: json.RawMessage(`{"status":"` + sang + `"}`)}
}

func idTu(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return id, fmt.Errorf("refund: id %q: %w", s, err)
	}
	return id, nil
}

// Tao mở yêu cầu hoàn cho đơn đã giao trong 7 ngày. Hai lượt tạo cùng lúc thì lượt
// sau vấp index (order_id, status) và ra 500, như Nest.
func (g *ghi) Tao(ctx context.Context, uid uuid.UUID, donID string, y yeuCauMoi, ng audit.Nguon) (*YeuCau, error) {
	id, err := idTu(donID)
	if err != nil {
		return nil, err
	}
	don, err := g.q.DonDeXinHoan(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, loiHTTP{loai: httpx.ErrNotFound, msg: "Order not found"}
	}
	if err != nil {
		return nil, err
	}
	if don.UserID == nil || *don.UserID != uid {
		return nil, loiHTTP{loai: httpx.ErrForbidden, msg: "Not your order"}
	}
	if err := g.donHoanDuoc(don); err != nil {
		return nil, err
	}
	p, err := g.paymentDeHoan(ctx, don.GroupID, uid)
	switch {
	case err != nil:
		return nil, err
	case p == nil:
		return nil, xungDot("Đơn hàng chưa thanh toán hoặc không tìm thấy payment")
	case p.Status != payXong:
		return nil, xungDot("Payment chưa hoàn tất")
	}
	if da, err := g.hoan.DonDaHoan(ctx, p.ID, donID); err != nil {
		return nil, err
	} else if da {
		return nil, xungDot("Payment group đã được hoàn tiền")
	}
	if da, err := g.q.DaCoYeuCau(ctx, id); err != nil {
		return nil, err
	} else if da {
		return nil, xungDot("Đơn này đã có yêu cầu hoàn tiền hoặc đã xử lý hoàn tiền")
	}
	moi, err := g.q.ThemYeuCau(ctx, tradingdb.ThemYeuCauParams{OrderID: id, UserID: uid, ReasonCode: y.ReasonCode, ReasonText: y.ReasonText,
		EvidenceUrls: y.EvidenceURLs, PaymentID: p.ID, Luc: g.luc()})
	if err != nil {
		return nil, err
	}
	g.ghiAudit(ctx, audit.Muc{UserID: uid.String(), Action: "refund.requested", EntityID: moi.ID.String(), Nguon: ng,
		NewValue: jsbody.TaoObject([]string{"orderId", "reasonCode"}, []jsbody.Value{jsbody.Chuoi(donID), jsbody.Chuoi(y.ReasonCode)}).JSON()})
	return traYeuCau(dongYeuCau(moi)), nil
}

func traYeuCau(d dongYeuCau) *YeuCau {
	y := yeuCauTu(d)
	return &y
}

// donHoanDuoc port assertOrderEligible.
func (g *ghi) donHoanDuoc(d tradingdb.DonDeXinHoanRow) error {
	switch {
	case d.Status != "DELIVERED" && d.Status != "COMPLETED":
		return xungDot("Order chưa giao hoặc không đủ điều kiện hoàn tiền")
	case d.DeliveredAt == nil:
		return xungDot("Order thiếu thông tin deliveredAt")
	case g.luc().Sub(*d.DeliveredAt) > soNgayHoan*24*time.Hour:
		return xungDot(fmt.Sprintf("Quá %d ngày kể từ khi nhận hàng, không thể hoàn tiền", soNgayHoan))
	}
	return nil
}

// paymentDeHoan port findRefundablePayment: payment mới nhất của người mua trong nhóm;
// nil là không có.
func (g *ghi) paymentDeHoan(ctx context.Context, nhom *uuid.UUID, uid uuid.UUID) (*tradingdb.PaymentDeHoanRow, error) {
	if nhom == nil {
		return nil, nil //nolint:nilnil // không có payment là một kết quả
	}
	p, err := g.q.PaymentDeHoan(ctx, tradingdb.PaymentDeHoanParams{GroupID: *nhom, UserID: uid})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // như trên
	}
	return &p, err
}

// Huy: người mua rút yêu cầu còn PENDING. Yêu cầu của đơn đã huỷ thì không rút được:
// tiền của đơn đó chỉ còn đường này để trả.
func (g *ghi) Huy(ctx context.Context, uid uuid.UUID, ycID string, ng audit.Nguon) (*YeuCau, error) {
	id, err := idTu(ycID)
	if err != nil {
		return nil, err
	}
	st, err := g.q.TrangThaiDeHuy(ctx, tradingdb.TrangThaiDeHuyParams{ID: id, UserID: uid})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if st.Status == ycCho && st.Don == donDaHuy {
		return nil, loiBiKhoa{loiHTTP{loai: httpx.ErrConflict, msg: "Yêu cầu hoàn của đơn đã huỷ đang chờ admin xử lý, không thể huỷ"}}
	}
	d, err := g.q.HuyYeuCau(ctx, tradingdb.HuyYeuCauParams{ID: id, UserID: uid, Luc: g.luc()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, loiDaXuLy()
	}
	if err != nil {
		return nil, err
	}
	g.ghiAudit(ctx, doiTrangThai(uid, "refund.cancelled", ycID, "CANCELLED", ng))
	return traYeuCau(dongYeuCau(d)), nil
}

// Duyet hoàn tiền đơn của yêu cầu rồi ghi APPROVED. Cổng từ chối hay không rõ kết quả
// thì yêu cầu giữ PENDING. ghiChu nil là khách không gửi.
func (g *ghi) Duyet(ctx context.Context, admin uuid.UUID, ycID string, ghiChu *string, ip string, ng audit.Nguon) (*YeuCau, error) {
	id, err := idTu(ycID)
	if err != nil {
		return nil, err
	}
	yc, err := g.q.YeuCauTheoID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && yc.Status != ycCho {
		return nil, loiDaXuLy()
	}
	if err != nil {
		return nil, err
	}
	don, err := g.q.DonDeXinHoan(ctx, yc.OrderID)
	if err != nil {
		return nil, err
	}
	daHuy := don.Status == donDaHuy // huỷ đơn đã trả tiền: không có hạn 7 ngày
	if !daHuy {
		if err := g.donHoanDuoc(don); err != nil {
			return nil, err
		}
	}
	p, err := g.paymentDeHoan(ctx, don.GroupID, yc.UserID)
	switch {
	case err != nil:
		return nil, err
	case p == nil || yc.PaymentID == nil || p.ID != *yc.PaymentID:
		return nil, xungDot("Payment không còn hợp lệ để hoàn tiền")
	case p.Status == payHoan:
		return nil, xungDot("Payment group đã được hoàn tiền")
	case daHuy && p.Status != payXong:
		return nil, xungDot("Payment chưa hoàn tất")
	}

	kq, err := g.hoan.Hoan(ctx, payment.LenhHoan{PaymentID: p.ID.String(), NguoiGoi: admin.String(), IP: ip, DonDich: &yc.OrderID, YeuCauID: ycID,
		LyDo: jsbody.Chuoi("Refund request approved (" + ycID + "): " + yc.ReasonText)})
	if err != nil {
		return nil, err
	}
	soTien, err := decimal.NewFromString(kq.Amount)
	if err != nil {
		return nil, err
	}
	var d dongYeuCau
	err = g.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		luc := g.luc()
		r, err := tradingdb.New(tx).DuyetYeuCau(ctx, tradingdb.DuyetYeuCauParams{ID: id, AdminUserID: admin, AdminNote: ghiChu, PaymentID: p.ID,
			RefundedAmount: soTien, ProviderRefundID: kq.ProviderRefundID, Luc: luc})
		if err != nil {
			return err
		}
		d = dongYeuCau(r)
		return payment.GhiSuKienDuyet(ctx, tx, payment.SuKienDuyet{RefundRequestID: ycID, OrderID: yc.OrderID, BuyerID: yc.UserID, PaymentID: p.ID, Amount: kq.Amount}, luc)
	})
	if err != nil {
		g.log.ErrorContext(ctx, "Refund paid but request not marked APPROVED", slog.String("refundRequestId", ycID),
			slog.String("refundTxnId", kq.RefundTransactionID.String()), slog.Any("err", err))
		return nil, err
	}
	g.ghiAudit(ctx, payment.AuditDuyet(admin.String(), ycID, kq.Amount, ng))
	return traYeuCau(d), nil
}

// TuChoi đóng yêu cầu còn PENDING, báo người mua qua outbox.
func (g *ghi) TuChoi(ctx context.Context, admin uuid.UUID, ycID string, ghiChu jsbody.Value, ng audit.Nguon) (*YeuCau, error) {
	id, err := idTu(ycID)
	if err != nil {
		return nil, err
	}
	var d dongYeuCau
	err = g.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		luc := g.luc()
		r, err := tradingdb.New(tx).TuChoiYeuCau(ctx, tradingdb.TuChoiYeuCauParams{ID: id, AdminUserID: admin, AdminNote: ghiChu.ChuoiUTF8(), Luc: luc})
		if errors.Is(err, pgx.ErrNoRows) {
			return loiDaXuLy()
		}
		if err != nil {
			return err
		}
		d = dongYeuCau(r)
		chu := jsbody.Chuoi
		return outbox.Ghi(ctx, tx, outbox.SuKien{AggregateType: "RefundRequest", AggregateID: ycID, EventType: "refund.rejected",
			Payload: jsbody.TaoObject([]string{"refundRequestId", "orderId", "buyerId", "reason"},
				[]jsbody.Value{chu(ycID), chu(r.OrderID.String()), chu(r.UserID.String()), ghiChu}).JSON()}, luc)
	})
	if err != nil {
		return nil, err
	}
	g.ghiAudit(ctx, doiTrangThai(admin, "refund.rejected", ycID, "REJECTED", ng))
	return traYeuCau(d), nil
}

func (g *ghi) trongTx(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	tx, err := pg.BatDauTxHan(ctx, g.pool, g.han, g.log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, f); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
