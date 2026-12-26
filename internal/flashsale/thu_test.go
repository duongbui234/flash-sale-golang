package flashsale

// Bộ dựng dữ liệu cho test tích hợp của việc chạy ngầm: Postgres thật (database trắng),
// Redis DB 15, bộ ghi sự kiện thay cho BoPhat.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

type bo struct {
	t    *testing.T
	pool *pgxpool.Pool
	rdb  *goredis.Client
	phat *ghiSuKien
	nhat *nhatKy
	shop uuid.UUID
	sp   uuid.UUID
}

// nhatKy là buffer log dùng được từ nhiều goroutine.
type nhatKy struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (n *nhatKy) Write(p []byte) (int, error) { n.mu.Lock(); defer n.mu.Unlock(); return n.b.Write(p) }
func (n *nhatKy) String() string              { n.mu.Lock(); defer n.mu.Unlock(); return n.b.String() }

// ghiSuKien thay BoPhat: "phòng tên {json}" theo thứ tự gửi.
type ghiSuKien struct {
	mu  sync.Mutex
	ds  []string
	luc []time.Time
}

func (g *ghiSuKien) Phat(_ context.Context, nsp string, ds ...realtime.SuKien) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, s := range ds {
		if nsp != "/flash-sale" {
			panic("namespace lạ " + nsp)
		}
		g.ds, g.luc = append(g.ds, s.Phong+" "+s.Ten+" "+vanBan(s.DuLieu)), append(g.luc, time.Now())
	}
}

func vanBan(v any) string {
	if d, ok := v.(realtime.Doi); ok {
		ds := make([]string, len(d))
		for i, c := range d {
			ds[i] = c.Khoa + ":" + vanBan(c.GiaTri)
		}
		return "{" + strings.Join(ds, ",") + "}"
	}
	return fmt.Sprint(v)
}

func (g *ghiSuKien) lay() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.ds)
}

// lucCua là lúc gửi của các sự kiện có tiền tố.
func (g *ghiSuKien) lucCua(tienTo string) (ra []time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, s := range g.ds {
		if strings.HasPrefix(s, tienTo) {
			ra = append(ra, g.luc[i])
		}
	}
	return ra
}

// dem đếm sự kiện có tiền tố.
func (g *ghiSuKien) dem(tienTo string) (n int) {
	for _, s := range g.lay() {
		if strings.HasPrefix(s, tienTo) {
			n++
		}
	}
	return n
}

func moBo(t *testing.T) *bo {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	b := &bo{t: t, pool: pool, rdb: testredis.DB15(t), phat: &ghiSuKien{}, nhat: &nhatKy{}, shop: uuid.New(), sp: uuid.New()}
	chu := b.nguoi()
	b.chay(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'S', now())`, b.shop, chu)
	b.chay(`INSERT INTO catalog.products (id, shop_id, name, slug, updated_at) VALUES ($1, $2, 'P', 'p', now())`, b.sp, b.shop)
	return b
}

func (b *bo) deps(now func() time.Time) DepsNgam {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return DepsNgam{DB: b.pool, Redis: b.rdb, Phat: b.phat, Env: "test", Now: now,
		Logger: slog.New(slog.NewTextHandler(b.nhat, &slog.HandlerOptions{Level: slog.LevelWarn})), Registry: prometheus.NewRegistry()}
}

func (b *bo) chay(sql string, args ...any) {
	b.t.Helper()
	if _, err := b.pool.Exec(context.Background(), sql, args...); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
}

func (b *bo) nguoi() uuid.UUID {
	b.t.Helper()
	id := uuid.New()
	b.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!', now())`, id, id.String()+"@fs.test")
	return id
}

// sku tạo một SKU với kho thường 100 giữ 10 và ngân sách flash sale nganSach.
func (b *bo) sku(nganSach int) uuid.UUID {
	b.t.Helper()
	id := uuid.New()
	b.chay(`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes) VALUES ($1, $2, $3, 1000, 1000, '{}')`, id, b.sp, id.String())
	b.chay(`INSERT INTO catalog.inventories (sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, updated_at) VALUES ($1, 100, 10, true, $2, '2026-01-01')`, id, nganSach)
	return id
}

// chienDich tạo chiến dịch và chuyển suat suất của mỗi SKU từ ngân sách sang giữ chỗ,
// như addItems của Nest.
func (b *bo) chienDich(trangThai string, mo, ket time.Time, suat int, skus ...uuid.UUID) uuid.UUID {
	b.t.Helper()
	id := uuid.New()
	b.chay(`INSERT INTO marketing.flash_sale_campaigns (id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms, updated_at)
		VALUES ($1, 'CD', $2, $3, $4, $5::text::marketing."FlashSaleCampaignStatus", 2, 3, 1000, '2026-01-01')`, id, id.String(), mo.UTC(), ket.UTC(), trangThai)
	for _, s := range skus {
		b.chay(`INSERT INTO marketing.flash_sale_items (campaign_id, sku_id, flash_sale_price, allocated_stock, updated_at) VALUES ($1, $2, 900.5, $3, '2026-01-01')`, id, s, suat)
		b.chay(`UPDATE catalog.inventories SET flash_sale_stock = flash_sale_stock - $2, flash_sale_reserved = flash_sale_reserved + $2 WHERE sku_id = $1`, s, suat)
	}
	return id
}

// ban ghi một đơn flash sale như transaction mua của Nest: đơn, sold_count, kho.
func (b *bo) ban(cd, sku, nguoi uuid.UUID, soLuong int) uuid.UUID {
	b.t.Helper()
	don := b.don("PENDING", &nguoi, sku, soLuong, fmt.Sprintf(`{"source":"flash-sale","campaignId":"%s"}`, cd))
	b.chay(`UPDATE marketing.flash_sale_items SET sold_count = sold_count + $3 WHERE campaign_id = $1 AND sku_id = $2`, cd, sku, soLuong)
	b.chay(`UPDATE catalog.inventories SET flash_sale_reserved = flash_sale_reserved - $2, flash_sale_sold = flash_sale_sold + $2 WHERE sku_id = $1`, sku, soLuong)
	return don
}

func (b *bo) don(trangThai string, nguoi *uuid.UUID, sku uuid.UUID, soLuong int, skuInfo string) uuid.UUID {
	b.t.Helper()
	id := uuid.New()
	b.chay(`INSERT INTO trading.orders (id, order_number, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, updated_at)
		VALUES ($1, $2, $3, $4, 'S', 1, 1, '{}', $5::text::trading."OrderStatus", now())`, id, id.String(), nguoi, b.shop, trangThai)
	b.chay(`INSERT INTO trading.order_items (order_id, sku_id, sku_info, price, quantity) VALUES ($1, $2, $3::text::jsonb, 1, $4)`, id, sku, skuInfo, soLuong)
	return id
}

func (b *bo) huy(don uuid.UUID) {
	b.t.Helper()
	b.chay(`UPDATE trading.orders SET status = 'CANCELLED' WHERE id = $1`, don)
}

// kho trả "ngân sách/giữ chỗ/đã bán" của flash sale; khoThuong trả "tồn/đang giữ".
func (b *bo) kho(sku uuid.UUID) string {
	b.t.Helper()
	var x, y, z int
	b.quet(`SELECT flash_sale_stock, flash_sale_reserved, flash_sale_sold FROM catalog.inventories WHERE sku_id = $1`, []any{sku}, &x, &y, &z)
	return fmt.Sprintf("%d/%d/%d", x, y, z)
}

func (b *bo) khoThuong(sku uuid.UUID) string {
	b.t.Helper()
	var x, y int
	b.quet(`SELECT total_stock, reserved_stock FROM catalog.inventories WHERE sku_id = $1`, []any{sku}, &x, &y)
	return fmt.Sprintf("%d/%d", x, y)
}

func (b *bo) daBan(cd, sku uuid.UUID) (n int) {
	b.t.Helper()
	b.quet(`SELECT sold_count FROM marketing.flash_sale_items WHERE campaign_id = $1 AND sku_id = $2`, []any{cd, sku}, &n)
	return n
}

func (b *bo) trangThai(cd uuid.UUID) (s string) {
	b.t.Helper()
	b.quet(`SELECT status::text FROM marketing.flash_sale_campaigns WHERE id = $1`, []any{cd}, &s)
	return s
}

func (b *bo) quet(sql string, args []any, vao ...any) {
	b.t.Helper()
	if err := b.pool.QueryRow(context.Background(), sql, args...).Scan(vao...); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
}

// outbox trả "event_type aggregate_id payload" theo thứ tự ghi.
func (b *bo) outbox() []string {
	b.t.Helper()
	rows, err := b.pool.Query(context.Background(), `SELECT aggregate_type || ' ' || event_type || ' ' || aggregate_id || ' ' || payload::text FROM platform.outbox_events ORDER BY id`)
	if err != nil {
		b.t.Fatal(err)
	}
	ds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		b.t.Fatal(err)
	}
	return ds
}

// demOutbox đếm sự kiện của một loại cho một aggregate.
func (b *bo) demOutbox(loai string, id uuid.UUID) (n int) {
	b.t.Helper()
	b.quet(`SELECT count(*) FROM platform.outbox_events WHERE event_type = $1 AND aggregate_id = $2`, []any{loai, id.String()}, &n)
	return n
}

// khoaFlash là mọi khoá flash:* còn trong Redis, sắp theo tên.
func (b *bo) khoaFlash() []string {
	b.t.Helper()
	ds, err := b.rdb.Keys(context.Background(), "flash:*").Result()
	if err != nil {
		b.t.Fatal(err)
	}
	slices.Sort(ds)
	return ds
}

func (b *bo) redisLay(khoa string) string {
	b.t.Helper()
	v, err := b.rdb.Get(context.Background(), khoa).Result()
	if err == goredis.Nil {
		return "<không có>"
	}
	if err != nil {
		b.t.Fatal(err)
	}
	return v
}

func (b *bo) redisDat(khoa string, v any) {
	b.t.Helper()
	if err := b.rdb.Set(context.Background(), khoa, v, time.Hour).Err(); err != nil {
		b.t.Fatal(err)
	}
}

// tin chạy một message qua đúng đường của production.
func (b *bo) tin(c inbox.Consumer, id string, than any) inbox.KetQua {
	b.t.Helper()
	raw, ok := than.(string)
	if !ok {
		j, err := json.Marshal(than)
		if err != nil {
			b.t.Fatal(err)
		}
		raw = string(j)
	}
	return inbox.XuLy(context.Background(), b.pool, c, inbox.TinNhanDen{Body: []byte(raw), MessageID: id}, pg.HanTxTheoEnv("test"),
		slog.New(slog.NewTextHandler(b.nhat, nil)))
}

func goredisZ(m string) goredis.Z { return goredis.Z{Score: 1, Member: m} }
