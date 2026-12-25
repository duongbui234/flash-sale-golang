package order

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
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// errChuaPort: DELIVERED và COMPLETED còn tác dụng phụ (deliveredAt, ghi nhận
// đã bán) thuộc lát 4.
var errChuaPort = errors.New("order: chuyển sang trạng thái này chưa port (SP4b lát 4)")

// YeuCauChuyen là TransitionParams.
type YeuCauChuyen struct {
	DonID    uuid.UUID
	Sang     string          // trading."OrderStatus"
	NguoiDoi string          // userId, hay hằng như "PAYMENT_WEBHOOK", "SYSTEM"
	LyDo     string          // không rỗng
	Metadata json.RawMessage // object JSON
}

// ChuyenDeps: Redis nil ⇒ không xoá cache; Now nil ⇒ clock.NowUTC.
type ChuyenDeps struct {
	Redis  *goredis.Client
	Now    func() time.Time
	Logger *slog.Logger
}

// Chuyen là đường duy nhất đổi trạng thái đơn (OrderService.transition,
// order.service.ts:59-222).
type Chuyen struct {
	rdb *goredis.Client
	now func() time.Time
	log *slog.Logger
}

func NewChuyen(d ChuyenDeps) *Chuyen {
	c := &Chuyen{rdb: d.Redis, now: d.Now, log: d.Logger}
	if c.now == nil {
		c.now = clock.NowUTC
	}
	if c.log == nil {
		c.log = slog.Default()
	}
	return c
}

// TrongTx đổi trạng thái đơn trong tx của bên gọi: đơn (khoá lạc quan theo
// version), một dòng lịch sử, một sự kiện outbox order.<trạng thái>; huỷ đơn đã
// trả tiền thêm một yêu cầu hoàn PENDING (spec SP4b §5.5). Đọc đơn không khoá
// như Nest: hai bên cùng đổi thì bên sau thua version (409).
func (c *Chuyen) TrongTx(ctx context.Context, tx pgx.Tx, y YeuCauChuyen) error {
	q := tradingdb.New(tx)
	d, err := q.DonDeChuyen(ctx, y.DonID)
	if errors.Is(err, pgx.ErrNoRows) {
		return loiKhongCoDon(y.DonID.String())
	}
	if err != nil {
		return err
	}
	if err := kiemChuyen(d.Status, y.Sang); err != nil {
		return err
	}
	if y.Sang == daGiao || y.Sang == hoanTat {
		return errChuaPort
	}
	hang, err := q.DongCuaDon(ctx, []uuid.UUID{d.ID})
	if err != nil {
		return err
	}

	luc := c.now().UTC().Truncate(time.Millisecond)
	n, err := q.DoiTrangThaiDon(ctx, tradingdb.DoiTrangThaiDonParams{ID: d.ID, Version: d.Version, Sang: y.Sang, Luc: luc})
	if err != nil {
		return err
	}
	if n == 0 {
		return loiPhienBanDon(y.DonID.String())
	}
	if err := q.ThemLichSuDon(ctx, tradingdb.ThemLichSuDonParams{OrderID: d.ID, Tu: d.Status, Sang: y.Sang,
		Reason: y.LyDo, ChangedBy: y.NguoiDoi, Metadata: y.Metadata, Luc: luc}); err != nil {
		return err
	}
	if y.Sang == daHuy && (d.Status == daTra || d.Status == dangXuLy) {
		if err := c.taoYeuCauHoan(ctx, q, d, y.LyDo, luc); err != nil {
			return err
		}
	}
	than, err := thanSuKien(d, hang, y)
	if err != nil {
		return err
	}
	if err := outbox.Ghi(ctx, tx, outbox.SuKien{AggregateType: "Order", AggregateID: d.ID.String(),
		EventType: "order." + strings.ToLower(y.Sang), Payload: than}, luc); err != nil {
		return err
	}
	c.xoaCacheThongKe(ctx, q, d.ShopID)
	c.log.InfoContext(ctx, "Order transition", slog.String("orderNumber", d.OrderNumber), slog.String("from", d.Status),
		slog.String("to", y.Sang), slog.String("by", y.NguoiDoi), slog.String("reason", y.LyDo))
	return nil
}

// taoYeuCauHoan port createRefundRequestForCancelledPaidOrder. Chủ yêu cầu là
// người mua; đã có yêu cầu PENDING hay đơn không người mua thì thôi.
func (c *Chuyen) taoYeuCauHoan(ctx context.Context, q *tradingdb.Queries, d tradingdb.DonDeChuyenRow, lyDo string, luc time.Time) error {
	if d.UserID == nil {
		c.log.WarnContext(ctx, "Cancelled paid order has no buyer — refund request not created", slog.String("orderId", d.ID.String()))
		return nil
	}
	if co, err := q.CoYeuCauHoanCho(ctx, d.ID); err != nil || co {
		return err
	}
	var pay *uuid.UUID
	if d.GroupID != nil {
		id, err := q.PaymentMoiNhatCuaNhom(ctx, tradingdb.PaymentMoiNhatCuaNhomParams{GroupID: *d.GroupID, UserID: *d.UserID})
		switch {
		case err == nil:
			pay = &id
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
	}
	return q.TaoYeuCauHoanTuDong(ctx, tradingdb.TaoYeuCauHoanTuDongParams{OrderID: d.ID, UserID: *d.UserID,
		ReasonText: lyDo, PaymentID: pay, Luc: luc})
}

func thanSuKien(d tradingdb.DonDeChuyenRow, hang []tradingdb.TradingOrderItem, y YeuCauChuyen) ([]byte, error) {
	type mon struct {
		SkuID uuid.UUID `json:"skuId"`
		Qty   int32     `json:"qty"`
	}
	items := make([]mon, len(hang))
	for i, h := range hang {
		items[i] = mon{SkuID: h.SkuID, Qty: h.Quantity}
	}
	b, err := json.Marshal(struct {
		OrderID     uuid.UUID       `json:"orderId"`
		OrderNumber string          `json:"orderNumber"`
		FromStatus  string          `json:"fromStatus"`
		ToStatus    string          `json:"toStatus"`
		ActorID     string          `json:"actorId"`
		Reason      string          `json:"reason"`
		Items       []mon           `json:"items"`
		Metadata    json.RawMessage `json:"metadata"`
	}{d.ID, d.OrderNumber, d.Status, y.Sang, y.NguoiDoi, y.LyDo, items, y.Metadata})
	if err != nil {
		return nil, fmt.Errorf("order: payload outbox: %w", err)
	}
	return b, nil
}

// xoaCacheThongKe DEL stats:seller:<chủ shop> ngay trong tx, trước COMMIT của
// bên gọi, như Nest (NB-135). Đọc chủ shop trên tx để không xin thêm kết nối
// của pool khi đang giữ một. Lỗi Redis chỉ cảnh báo: cache tự hết hạn sau 60 s.
func (c *Chuyen) xoaCacheThongKe(ctx context.Context, q *tradingdb.Queries, shopID uuid.UUID) {
	if c.rdb == nil {
		return
	}
	chu, err := q.ChuShop(ctx, shopID)
	if err == nil {
		err = c.rdb.Del(ctx, appredis.Keys.StatsSeller(chu.String())).Err()
	}
	if err != nil {
		c.log.WarnContext(ctx, "Stats cache invalidation failed", slog.String("shopId", shopID.String()), slog.Any("err", err))
	}
}

func loiPhienBanDon(id string) error {
	return loiDon{loai: httpx.ErrConflict, ma: "ORDER_VERSION_MISMATCH", msg: "Order đã bị thay đổi đồng thời — vui lòng retry",
		chiTiet: []httpx.CapKV{{Key: "orderId", GiaTri: json.RawMessage(`"` + id + `"`)}}}
}
