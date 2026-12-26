package flashsale

// Postgres thật (database trắng dựng từ db/schema.sql) và Redis DB 15; skip khi
// -short.

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

func sku(n string) uuid.UUID  { return uuid.MustParse("01900000-0000-7000-8000-0000000f000" + n) }
func item(n string) uuid.UUID { return uuid.MustParse("01900000-0000-7000-8000-00000007000" + n) }

func moKho(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	// Item của 60001 chèn với id và sku NGƯỢC thứ tự: câu đọc không ORDER BY nên ra
	// đúng thứ tự chèn, không phải thứ tự id hay sku.
	for _, sql := range []string{
		`INSERT INTO iam.users (id, email, password, updated_at) VALUES ('5b2c0000-0000-7000-8000-000000000001', 'a@fs.test', '!x', now())`,
		`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000001', 'S', now())`,
		`INSERT INTO catalog.products (id, shop_id, name, slug, updated_at) VALUES ('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', 'P', 'p', now())`,
		`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes)
		 SELECT ('01900000-0000-7000-8000-0000000f000' || n)::uuid, '01900000-0000-7000-8000-0000000d0001', 'S' || n, 1000, 1000, '{}' FROM generate_series(1, 6) n`,
		`INSERT INTO marketing.flash_sale_campaigns (id, name, slug, start_time, end_time, status, updated_at) VALUES
		 ('01900000-0000-7000-8000-000000060001', 'Bán', 'ban', '2026-11-14 03:00', '2026-11-14 05:00', 'ACTIVE', now()),
		 ('01900000-0000-7000-8000-000000060002', 'Hẹn', 'hen', '2026-11-13 03:00', '2026-11-14 05:00', 'SCHEDULED', now()),
		 ('01900000-0000-7000-8000-000000060003', 'Nháp', 'nhap', '2026-11-12 03:00', '2026-11-14 05:00', 'DRAFT', now()),
		 ('01900000-0000-7000-8000-000000060004', 'Nạp', 'nap', '2026-11-15 03:00', '2026-11-15 05:00', 'PRE_WARMING', now())`,
		`INSERT INTO marketing.flash_sale_items (id, campaign_id, sku_id, flash_sale_price, allocated_stock, updated_at)
		 SELECT ('01900000-0000-7000-8000-00000007000' || n)::uuid, '01900000-0000-7000-8000-000000060001',
		        ('01900000-0000-7000-8000-0000000f000' || n)::uuid, 900.50, 50, now() FROM generate_series(6, 1, -1) n`,
		`INSERT INTO marketing.flash_sale_items (id, campaign_id, sku_id, flash_sale_price, allocated_stock, updated_at) VALUES
		 ('01900000-0000-7000-8000-000000070009', '01900000-0000-7000-8000-000000060002', '01900000-0000-7000-8000-0000000f0001', 1, 5, now())`,
	} {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	return pool
}

func TestDanhSach_ThuTu(t *testing.T) {
	pool := moKho(t)
	s := &service{q: flashsaledb.New(pool), log: slog.New(slog.DiscardHandler)}
	doc := func(b boLoc) (ra []string) {
		t.Helper()
		ds, err := s.DanhSach(context.Background(), b)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range ds {
			ra = append(ra, c.Slug)
		}
		return ra
	}
	if got := doc(boLoc{trangThai: []string{"SCHEDULED", "PRE_WARMING", "ACTIVE"}, gioiHan: 20}); !slices.Equal(got, []string{"hen", "ban", "nap"}) {
		t.Errorf("mặc định ⇒ %q", got)
	}
	if got := doc(boLoc{trangThai: []string{"DRAFT", "ACTIVE", "DRAFT"}, gioiHan: 1}); !slices.Equal(got, []string{"nhap"}) {
		t.Errorf("limit 1 ⇒ %q", got)
	}

	// Item theo đúng thứ tự câu nguyên văn của Prisma trên cùng database.
	ds, err := s.DanhSach(context.Background(), boLoc{trangThai: []string{"SCHEDULED", "ACTIVE"}, gioiHan: 20})
	if err != nil || len(ds) != 2 || len(ds[0].Items) != 1 || ds[0].Items[0].ID != item("9") {
		t.Fatalf("%+v, %v", ds, err)
	}
	rows, err := pool.Query(context.Background(), `SELECT "marketing"."flash_sale_items"."id" FROM "marketing"."flash_sale_items"
		WHERE "marketing"."flash_sale_items"."campaign_id" IN ($1,$2) OFFSET $3`, ds[0].ID, ds[1].ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	prisma, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	prisma = slices.DeleteFunc(prisma, func(id uuid.UUID) bool { return id == item("9") })
	var got []uuid.UUID
	for _, i := range ds[1].Items {
		got = append(got, i.ID)
	}
	want := []uuid.UUID{item("6"), item("5"), item("4"), item("3"), item("2"), item("1")}
	if !slices.Equal(got, prisma) || !slices.Equal(got, want) {
		t.Errorf("item: Go %v\nPrisma %v\nmuốn %v", got, prisma, want)
	}
	if ds[1].Items[0].FlashSalePrice != "900.5" {
		t.Errorf("giá = %q", ds[1].Items[0].FlashSalePrice)
	}
}

// remainingStock = Number(GET …): khoá không có, rỗng hay lệnh lỗi ⇒ 0 (NB-161),
// không phải số ⇒ null.
func TestChiTiet_ConLai(t *testing.T) {
	pool := moKho(t)
	rdb := testredis.DB15(t)
	ctx := context.Background()
	khoa := func(n string) string { return appredis.Keys.FlashStock(chienDich1, sku(n).String()) }
	for n, v := range map[string]string{"6": "47", "5": "-2", "3": "", "2": "abc"} {
		if err := rdb.Set(ctx, khoa(n), v, 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
	if err := rdb.RPush(ctx, khoa("1"), "x").Err(); err != nil { // GET ⇒ WRONGTYPE
		t.Fatal(err)
	}
	conLai := func(s *service) string {
		t.Helper()
		v, err := s.ChiTiet(ctx, "ban")
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			StockSource string
			Items       []struct{ RemainingStock json.RawMessage }
		}
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		ra := []string{d.StockSource}
		for _, i := range d.Items {
			ra = append(ra, string(i.RemainingStock))
		}
		return strings.Join(ra, " ")
	}
	var nhat bytes.Buffer
	log := slog.New(slog.NewTextHandler(&nhat, nil))
	// Thứ tự item: 6 5 4 3 2 1.
	if got, want := conLai(&service{q: flashsaledb.New(pool), rdb: rdb, log: log}), "redis 47 -2 0 0 null 0"; got != want {
		t.Errorf("còn lại = %q, muốn %q", got, want)
	}
	nhat.Reset()
	if got, want := conLai(&service{q: flashsaledb.New(pool), rdb: redisChet(t), log: log}), "redis 0 0 0 0 0 0"; got != want {
		t.Errorf("Redis chết: còn lại = %q, muốn %q", got, want)
	}
	if n := strings.Count(nhat.String(), "level=WARN"); n != 1 {
		t.Errorf("Redis chết phải cảnh báo đúng một dòng, có %d:\n%s", n, nhat.String())
	}
}
