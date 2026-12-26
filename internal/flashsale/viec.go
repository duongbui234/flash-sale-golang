package flashsale

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

const (
	nspFlashSale = "/flash-sale"

	ttHen, ttNap, ttBan, ttHet = "SCHEDULED", "PRE_WARMING", trangThaiDangBan, "ENDED"

	napTruoc  = 5 * time.Minute   // PRE_WARM_OFFSET_MS
	hanDuGiay = 3 * 60 * 60       // REDIS_KEY_BUFFER_SECONDS: khoá sống thêm sau giờ kết thúc
	hanVe     = 300 * time.Second // CHECKOUT_TOKEN_TTL_SECONDS
	loXoa     = 100               // REDIS_CLEANUP_BATCH_SIZE
	loQuet    = 1000              // số khoá mỗi lượt SCAN xem qua

	hanKhoa   = 15 * time.Second // khoá dọn: Redis hỏng giữa lúc dọn thì chờ chừng này
	hanKet    = 30 * time.Second // transaction kết thúc
	hanMo     = 10 * time.Second // transaction nạp sẵn, mở bán
	hanPhatVe = 5 * time.Second  // phần Redis của một lượt phát vé
	hanDoc    = 5 * time.Second  // câu đọc ngoài transaction
	hanHoi    = 2 * time.Second  // hỏi Redis lúc kết thúc
)

// trongTx chạy f trong một transaction; f trả false hay lỗi thì ROLLBACK.
func (l *Lich) trongTx(ctx context.Context, tong time.Duration, f func(context.Context, pgx.Tx) (bool, error)) (bool, error) {
	han := pg.HanTxTheoEnv(l.d.Env)
	if tong > 0 {
		han.Tong = tong
	}
	tx, err := pg.BatDauTxHan(ctx, l.d.DB, han, l.d.Logger)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	ok := false
	if err := tx.Chay(ctx, func(ctx context.Context, t pgx.Tx) (err error) { ok, err = f(ctx, t); return err }); err != nil || !ok {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// khoa lấy dòng chiến dịch với khoá ghi nếu status đang là một trong cho; nil ⇒ không
// phải lúc, hay bên khác đang giữ.
func khoa(ctx context.Context, q *flashsaledb.Queries, id uuid.UUID, cho ...string) (*flashsaledb.MarketingFlashSaleCampaign, error) {
	ds, err := q.KhoaChienDichGhi(ctx, id)
	if err != nil || len(ds) == 0 {
		return nil, err
	}
	for _, s := range cho {
		if string(ds[0].Status) == s {
			return &ds[0], nil
		}
	}
	return nil, nil
}

// sanPham là affectedProductIds: các sản phẩm khác nhau của item, theo thứ tự PG trả.
func sanPham(ctx context.Context, q *flashsaledb.Queries, items []flashsaledb.MarketingFlashSaleItem) ([]uuid.UUID, error) {
	ra := []uuid.UUID{}
	if len(items) == 0 {
		return ra, nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.SkuID
	}
	ds, err := q.SanPhamCuaCacSku(ctx, ids)
	if err != nil {
		return nil, err
	}
	co := map[uuid.UUID]bool{}
	for _, p := range ds {
		if !co[p] {
			co[p] = true
			ra = append(ra, p)
		}
	}
	return ra, nil
}

type suKienChienDich struct {
	CampaignID         uuid.UUID   `json:"campaignId"`
	AffectedProductIDs []uuid.UUID `json:"affectedProductIds"`
}

// ── Cấu hình trong Redis ────────────────────────────────────────────────────

// cauHinh là giá trị của flash:campaign:{id}, đúng thứ tự khoá của Nest: route mua của
// Nest và hai script Lua đọc nó.
type cauHinh struct {
	ID              uuid.UUID     `json:"id"`
	Name            chuoiJS       `json:"name"`
	Slug            chuoiJS       `json:"slug"`
	StartTime       httpx.Time    `json:"startTime"`
	EndTime         httpx.Time    `json:"endTime"`
	Status          string        `json:"status"`
	MaxUserPerSku   int32         `json:"maxUserPerSku"`
	QueueBatchSize  int32         `json:"queueBatchSize"`
	QueueIntervalMs int32         `json:"queueIntervalMs"`
	Items           []cauHinhItem `json:"items"`
}

type cauHinhItem struct {
	SkuID          uuid.UUID `json:"skuId"`
	FlashSalePrice string    `json:"flashSalePrice"`
	AllocatedStock int32     `json:"allocatedStock"`
}

// chuoiJS in như JSON.stringify: encoding/json thoát thêm <, >, & và U+2028.
type chuoiJS string

func (s chuoiJS) MarshalJSON() ([]byte, error) { return jsjson.AppendChuoi(nil, string(s)), nil }

func dungCauHinh(c *flashsaledb.MarketingFlashSaleCampaign, items []flashsaledb.MarketingFlashSaleItem, trangThai string) (string, error) {
	ch := cauHinh{ID: c.ID, Name: chuoiJS(c.Name), Slug: chuoiJS(c.Slug), StartTime: httpx.NewTime(c.StartTime), EndTime: httpx.NewTime(c.EndTime),
		Status: trangThai, MaxUserPerSku: c.MaxUserPerSku, QueueBatchSize: c.QueueBatchSize, QueueIntervalMs: c.QueueIntervalMs, Items: make([]cauHinhItem, len(items))}
	for i, it := range items {
		ch.Items[i] = cauHinhItem{SkuID: it.SkuID, FlashSalePrice: it.FlashSalePrice.String(), AllocatedStock: it.AllocatedStock}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(ch); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}

// giayToi là Math.ceil((t − bây giờ) / 1000).
func (l *Lich) giayToi(t time.Time) int64 {
	return int64(math.Ceil(float64(t.UnixMilli()-l.d.Now().UnixMilli()) / 1000))
}

// ghiRedis nạp suất của từng item và cấu hình. Lệnh nào hỏng cũng là hỏng cả: thiếu một
// khoá thì chiến dịch mở mà không bán được.
func (l *Lich) ghiRedis(ctx context.Context, c *flashsaledb.MarketingFlashSaleCampaign, items []flashsaledb.MarketingFlashSaleItem, trangThai string) error {
	ch, err := dungCauHinh(c, items, trangThai)
	if err != nil {
		return err
	}
	han := time.Duration(l.giayToi(c.EndTime)+hanDuGiay) * time.Second
	pipe := l.d.Redis.Pipeline()
	for _, it := range items {
		pipe.Set(ctx, appredis.Keys.FlashStock(c.ID.String(), it.SkuID.String()), it.AllocatedStock, han)
	}
	pipe.Set(ctx, appredis.Keys.FlashCampaign(c.ID.String()), ch, han)
	_, err = pipe.Exec(ctx) // lỗi của lệnh đầu tiên hỏng
	return err
}

// ── Nạp sẵn, mở bán ─────────────────────────────────────────────────────────

// NapSan (SCHEDULED → PRE_WARMING, 5 phút trước giờ mở) nạp suất và cấu hình vào Redis.
// Redis hỏng thì trạng thái lùi lại, nhịp sau làm lại.
func (l *Lich) NapSan(ctx context.Context, id uuid.UUID) (bool, error) {
	return l.trongTx(ctx, hanMo, func(ctx context.Context, tx pgx.Tx) (bool, error) {
		q := flashsaledb.New(tx)
		c, err := khoa(ctx, q, id, ttHen)
		if c == nil || err != nil {
			return false, err
		}
		items, err := q.ItemCuaChienDich(ctx, id)
		if err != nil {
			return false, err
		}
		if err := q.DatTrangThai(ctx, flashsaledb.DatTrangThaiParams{ID: id, Status: ttNap, Luc: l.kho.luc()}); err != nil {
			return false, err
		}
		return true, l.ghiRedis(ctx, c, items, ttNap)
	})
}

// MoBan (PRE_WARMING → ACTIVE, đúng giờ mở). Redis đổi TRƯỚC khi COMMIT: chiều ngược lại
// không cứu được, vì DB đã ACTIVE thì không nhịp nào quay lại sửa Redis và không ai vào
// được phòng chờ. Redis đổi mà COMMIT hỏng thì chưa ai có vé, và route mua kiểm trạng
// thái trong DB; nhịp sau làm lại.
//
// Redis không còn cấu hình (mất dữ liệu sau khi nạp sẵn) thì nạp lại từ đầu: an toàn vì
// chưa ai mua được trước ACTIVE.
func (l *Lich) MoBan(ctx context.Context, id uuid.UUID) (bool, error) {
	return l.trongTx(ctx, hanMo, func(ctx context.Context, tx pgx.Tx) (bool, error) {
		q := flashsaledb.New(tx)
		c, err := khoa(ctx, q, id, ttNap)
		if c == nil || err != nil {
			return false, err
		}
		items, err := q.ItemCuaChienDich(ctx, id)
		if err != nil {
			return false, err
		}
		if err := q.DatTrangThai(ctx, flashsaledb.DatTrangThaiParams{ID: id, Status: ttBan, Luc: l.kho.luc()}); err != nil {
			return false, err
		}
		sp, err := sanPham(ctx, q, items)
		if err != nil {
			return false, err
		}
		if err := l.kho.outbox(ctx, tx, "FlashSaleCampaign", id.String(), "flash_sale.campaign.activated", suKienChienDich{id, sp}); err != nil {
			return false, err
		}

		k := appredis.Keys.FlashCampaign(id.String())
		con, err := l.d.Redis.TTL(ctx, k).Result() // −2 không có khoá, −1 mất hạn
		if err != nil {
			return false, err
		}
		if con == -2 {
			l.d.Logger.WarnContext(ctx, "flash sale: Redis không còn cấu hình lúc mở bán, nạp lại", "campaignId", id)
			return true, l.ghiRedis(ctx, c, items, ttBan)
		}
		if con <= 0 {
			con = time.Duration(max(60, l.giayToi(c.EndTime)+hanDuGiay)) * time.Second
			l.d.Logger.WarnContext(ctx, "flash sale: cấu hình trong Redis mất hạn, đặt lại", "campaignId", id, "ttl", con.String())
		}
		ch, err := dungCauHinh(c, items, ttBan)
		if err != nil {
			return false, err
		}
		return true, l.d.Redis.Set(ctx, k, ch, con).Err()
	})
}

// daCo báo khoá có giá trị; Nil không phải lỗi.
func daCo(raw string, err error) (string, bool, error) {
	if err == goredis.Nil {
		return "", false, nil
	}
	return raw, err == nil, err
}
