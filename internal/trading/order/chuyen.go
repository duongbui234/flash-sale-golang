package order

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
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/stock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// YeuCauChuyen là TransitionParams.
type YeuCauChuyen struct {
	DonID    uuid.UUID
	IDTho    string // id đúng chữ khách gửi (có thể viết hoa); rỗng ⇒ DonID.String()
	Sang     string // trading."OrderStatus"
	NguoiDoi string // userId, hay hằng như "PAYMENT_WEBHOOK", "SYSTEM"
	LyDo     string
	LyDoJSON json.RawMessage // LyDo đúng như khách gửi, cho payload outbox; nil ⇒ từ LyDo
	Metadata json.RawMessage // nil ⇒ null
	Nguon    audit.Nguon     // request gây ra việc này, cho audit; cron để rỗng
}

// KetQuaChuyen là phần transition() trả cho controller.
type KetQuaChuyen struct {
	OrderID    string `json:"orderId"`
	FromStatus string `json:"fromStatus"`
	ToStatus   string `json:"toStatus"`
	Version    int32  `json:"version"`
}

// ChuyenDeps: Redis nil ⇒ không xoá cache; Audit nil ⇒ không ghi audit; Now nil ⇒
// clock.NowUTC. DB và Env (NODE_ENV, quyết hạn transaction) chỉ Chay dùng.
type ChuyenDeps struct {
	DB     *pgxpool.Pool
	Redis  *goredis.Client
	Audit  *audit.Bo
	Env    string
	Now    func() time.Time
	Logger *slog.Logger
}

// Chuyen là đường duy nhất đổi trạng thái đơn (OrderService.transition,
// order.service.ts:59-222).
type Chuyen struct {
	db  *pgxpool.Pool
	han pg.HanTx
	rdb *goredis.Client
	au  *audit.Bo
	now func() time.Time
	log *slog.Logger
}

func NewChuyen(d ChuyenDeps) *Chuyen {
	c := &Chuyen{db: d.DB, han: pg.HanTxTheoEnv(d.Env), rdb: d.Redis, au: d.Audit, now: d.Now, log: d.Logger}
	if c.now == nil {
		c.now = clock.NowUTC
	}
	if c.log == nil {
		c.log = slog.Default()
	}
	return c
}

// Chay đổi trạng thái đơn trong transaction riêng, COMMIT rồi mới ghi audit và
// xoá cache thống kê.
func (c *Chuyen) Chay(ctx context.Context, y YeuCauChuyen) (KetQuaChuyen, error) {
	tx, err := pg.BatDauTxHan(ctx, c.db, c.han, c.log)
	if err != nil {
		return KetQuaChuyen{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var d daChuyen
	if err := tx.Chay(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		d, err = c.doi(ctx, tx, &y)
		return err
	}); err != nil {
		return KetQuaChuyen{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return KetQuaChuyen{}, err
	}
	c.sauKhiDoi(ctx, tradingdb.New(c.db), y, d)
	return d.KetQuaChuyen, nil
}

// TrongTx đổi trạng thái đơn trong tx của bên gọi. Audit và xoá cache xảy ra ngay,
// trước COMMIT của bên gọi, như Nest (NB-135).
func (c *Chuyen) TrongTx(ctx context.Context, tx pgx.Tx, y YeuCauChuyen) error {
	d, err := c.doi(ctx, tx, &y)
	if err != nil {
		return err
	}
	c.sauKhiDoi(ctx, tradingdb.New(tx), y, d)
	return nil
}

// daChuyen là kết quả của doi, kèm phần sauKhiDoi cần.
type daChuyen struct {
	KetQuaChuyen
	shop uuid.UUID
	hoan *uuid.UUID // yêu cầu hoàn vừa tạo
}

// doi ghi trong tx: đơn (khoá lạc quan theo version), một dòng lịch sử, một sự
// kiện outbox order.<trạng thái>. Thêm theo đích: huỷ đơn đã trả tiền tạo một yêu
// cầu hoàn PENDING (spec SP4b §5.5); DELIVERED ghi delivered_at; COMPLETED chốt kho
// đã bán. Đọc đơn không khoá như Nest: hai bên cùng đổi thì bên sau thua version
// (409). Các trường vắng của y được điền mặc định.
func (c *Chuyen) doi(ctx context.Context, tx pgx.Tx, y *YeuCauChuyen) (daChuyen, error) {
	if y.IDTho == "" {
		y.IDTho = y.DonID.String()
	}
	if y.LyDoJSON == nil {
		y.LyDoJSON = jsjson.AppendChuoi(nil, y.LyDo)
	}
	if y.Metadata == nil {
		y.Metadata = json.RawMessage("null") // Prisma ghi null thành jsonb null, không phải SQL NULL
	}
	q := tradingdb.New(tx)
	d, err := q.DonDeChuyen(ctx, y.DonID)
	if errors.Is(err, pgx.ErrNoRows) {
		return daChuyen{}, loiKhongCoDon(y.IDTho)
	}
	if err != nil {
		return daChuyen{}, err
	}
	if err := kiemChuyen(d.Status, y.Sang); err != nil {
		return daChuyen{}, err
	}
	hang, err := q.DongCuaDon(ctx, []uuid.UUID{d.ID})
	if err != nil {
		return daChuyen{}, err
	}

	luc := c.now().UTC().Truncate(time.Millisecond)
	n, err := q.DoiTrangThaiDon(ctx, tradingdb.DoiTrangThaiDonParams{ID: d.ID, Version: d.Version, Sang: y.Sang, Luc: luc})
	if err != nil {
		return daChuyen{}, err
	}
	if n == 0 {
		return daChuyen{}, loiPhienBanDon(y.IDTho)
	}
	if err := q.ThemLichSuDon(ctx, tradingdb.ThemLichSuDonParams{OrderID: d.ID, Tu: d.Status, Sang: y.Sang,
		Reason: y.LyDo, ChangedBy: y.NguoiDoi, Metadata: y.Metadata, Luc: luc}); err != nil {
		return daChuyen{}, err
	}
	ra := daChuyen{KetQuaChuyen: KetQuaChuyen{OrderID: y.IDTho, FromStatus: d.Status, ToStatus: y.Sang, Version: d.Version + 1}, shop: d.ShopID}
	if y.Sang == daHuy && (d.Status == daTra || d.Status == dangXuLy) {
		if ra.hoan, err = c.taoYeuCauHoan(ctx, q, d, y.LyDo, luc); err != nil {
			return daChuyen{}, err
		}
	}
	if y.Sang == hoanTat {
		if err := chotKho(ctx, tx, hang, y.NguoiDoi, luc); err != nil {
			return daChuyen{}, err
		}
	}
	than, err := thanSuKien(d, hang, *y)
	if err != nil {
		return daChuyen{}, err
	}
	if err := outbox.Ghi(ctx, tx, outbox.SuKien{AggregateType: "Order", AggregateID: y.IDTho,
		EventType: "order." + strings.ToLower(y.Sang), Payload: than}, luc); err != nil {
		return daChuyen{}, err
	}
	c.log.InfoContext(ctx, "Order transition", slog.String("orderNumber", d.OrderNumber), slog.String("from", d.Status),
		slog.String("to", y.Sang), slog.String("by", y.NguoiDoi)) // không log lý do: chữ khách gõ, đã có ở lịch sử đơn
	return ra, nil
}

// chotKho chốt đã bán từng dòng hàng theo SKU tăng dần. Hàng flash sale đã tính ở
// kho flash sale lúc mua nên bỏ qua.
func chotKho(ctx context.Context, tx pgx.Tx, hang []tradingdb.TradingOrderItem, nguoi string, luc time.Time) error {
	ds := slices.DeleteFunc(slices.Clone(hang), func(h tradingdb.TradingOrderItem) bool { return laFlashSale(h.SkuInfo) })
	slices.SortStableFunc(ds, func(a, b tradingdb.TradingOrderItem) int { return strings.Compare(a.SkuID.String(), b.SkuID.String()) })
	for _, h := range ds {
		if err := stock.BanXong(ctx, tx, h.SkuID, h.Quantity, h.OrderID, nguoi, "order.completed", luc); err != nil {
			return fmt.Errorf("order: chốt kho SKU %s: %w", h.SkuID, err)
		}
	}
	return nil
}

// laFlashSale port flashSaleCampaignIdOf(skuInfo) !== null: source đúng và
// campaignId là chuỗi (kể cả rỗng).
func laFlashSale(info []byte) bool {
	var m map[string]any
	if json.Unmarshal(info, &m) != nil {
		return false
	}
	_, chuoi := m["campaignId"].(string)
	return m["source"] == "flash-sale" && chuoi
}

// sauKhiDoi ghi audit refund.requested cho yêu cầu hoàn vừa tạo rồi xoá cache
// thống kê của shop. Không bước nào làm hỏng việc đã đổi.
func (c *Chuyen) sauKhiDoi(ctx context.Context, q *tradingdb.Queries, y YeuCauChuyen, d daChuyen) {
	if d.hoan != nil && c.au != nil {
		gt := jsbody.TaoObject([]string{"orderId", "reasonCode", "source", "cancelledBy"},
			[]jsbody.Value{jsbody.Chuoi(y.IDTho), jsbody.Chuoi("OTHER"), jsbody.Chuoi("order.cancelled"), jsbody.Chuoi(y.NguoiDoi)})
		c.au.Ghi(ctx, audit.Muc{UserID: y.NguoiDoi, Action: "refund.requested", EntityType: "RefundRequest", EntityID: d.hoan.String(),
			NewValue: gt.JSON(), Nguon: y.Nguon})
	}
	c.xoaCacheThongKe(ctx, q, d.shop)
}

// taoYeuCauHoan port createRefundRequestForCancelledPaidOrder. Chủ yêu cầu là
// người mua; đã có yêu cầu PENDING hay đơn không người mua thì thôi, trả nil.
func (c *Chuyen) taoYeuCauHoan(ctx context.Context, q *tradingdb.Queries, d tradingdb.DonDeChuyenRow, lyDo string, luc time.Time) (*uuid.UUID, error) {
	if d.UserID == nil {
		c.log.WarnContext(ctx, "Cancelled paid order has no buyer — refund request not created", slog.String("orderId", d.ID.String()))
		return nil, nil //nolint:nilnil // không tạo là một kết quả
	}
	if co, err := q.CoYeuCauHoanCho(ctx, d.ID); err != nil || co {
		return nil, err
	}
	var pay *uuid.UUID
	if d.GroupID != nil {
		id, err := q.PaymentMoiNhatCuaNhom(ctx, tradingdb.PaymentMoiNhatCuaNhomParams{GroupID: *d.GroupID, UserID: *d.UserID})
		switch {
		case err == nil:
			pay = &id
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		}
	}
	id, err := q.TaoYeuCauHoanTuDong(ctx, tradingdb.TaoYeuCauHoanTuDongParams{OrderID: d.ID, UserID: *d.UserID,
		ReasonText: lyDo, PaymentID: pay, Luc: luc})
	if err != nil {
		return nil, err
	}
	return &id, nil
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
		OrderID     string          `json:"orderId"`
		OrderNumber string          `json:"orderNumber"`
		FromStatus  string          `json:"fromStatus"`
		ToStatus    string          `json:"toStatus"`
		ActorID     string          `json:"actorId"`
		Reason      json.RawMessage `json:"reason"`
		Items       []mon           `json:"items"`
		Metadata    json.RawMessage `json:"metadata"`
	}{y.IDTho, d.OrderNumber, d.Status, y.Sang, y.NguoiDoi, y.LyDoJSON, items, y.Metadata})
	if err != nil {
		return nil, fmt.Errorf("order: payload outbox: %w", err)
	}
	return b, nil
}

// xoaCacheThongKe DEL stats:seller:<chủ shop>. q chạy trên tx khi đang ở trong tx
// của bên gọi, để không xin thêm kết nối của pool khi đang giữ một. Lỗi chỉ cảnh
// báo: cache tự hết hạn sau 60 s.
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
