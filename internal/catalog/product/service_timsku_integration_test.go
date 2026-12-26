package product

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// sqlPrismaTimSku là câu nguyên văn Prisma 7.8 phát cho searchSkus khi có q (chụp
// trên b3212fc). Bản không q bỏ cụm AND (… ILIKE …).
const sqlPrismaTimSku = `SELECT "catalog"."product_skus"."sku" FROM "catalog"."product_skus" LEFT JOIN "catalog"."products" AS "orderby_1" ON ("orderby_1"."id") = ("catalog"."product_skus"."product_id") LEFT JOIN "catalog"."products" AS "j0" ON ("j0"."id") = ("catalog"."product_skus"."product_id") LEFT JOIN "catalog"."shops" AS "j1" ON ("j1"."id") = ("j0"."shop_id") LEFT JOIN "catalog"."products" AS "j2" ON ("j2"."id") = ("catalog"."product_skus"."product_id") WHERE ("catalog"."product_skus"."status" = $1 AND ("j0"."deleted" = $2 AND ("j1"."status" = $3 AND ("j1"."id" IS NOT NULL)) AND ("j0"."id" IS NOT NULL)) AND ("catalog"."product_skus"."sku" ILIKE ('%' || $4 || '%') OR ("j2"."name" ILIKE ('%' || $5 || '%') AND ("j2"."id" IS NOT NULL)))) ORDER BY "orderby_1"."name" ASC, "catalog"."product_skus"."sku" ASC LIMIT $6 OFFSET $7`

func seedTimSku(t *testing.T) (*timSku, *pgxpool.Pool) {
	t.Helper()
	pool := poolTrang(t)
	chay(t, pool, `INSERT INTO iam.users (id, email, password, updated_at)
		SELECT ('5b2c0000-0000-7000-8000-00000000000' || n)::uuid, 'u' || n || '@tim.test', '!x', now() FROM generate_series(1, 3) n`)
	chay(t, pool, `INSERT INTO catalog.shops (id, owner_id, name, status, deleted, updated_at) VALUES
		('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000001', 'Bật', 1, 0, now()),
		('01900000-0000-7000-8000-0000000c0002', '5b2c0000-0000-7000-8000-000000000002', 'Tắt', 0, 0, now()),
		('01900000-0000-7000-8000-0000000c0003', '5b2c0000-0000-7000-8000-000000000003', 'Xoá mềm', 1, 1, now())`)
	chay(t, pool, `INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, updated_at) VALUES
		('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', 'Áo 100% cotton', 'ao', 1, 0, now()),
		('01900000-0000-7000-8000-0000000d0002', '01900000-0000-7000-8000-0000000c0001', 'quần_dài', 'quan', 0, 0, now()),
		('01900000-0000-7000-8000-0000000d0003', '01900000-0000-7000-8000-0000000c0001', 'Mũ xoá', 'mu', 1, 1, now()),
		('01900000-0000-7000-8000-0000000d0004', '01900000-0000-7000-8000-0000000c0002', 'Tất', 'tat', 1, 0, now()),
		('01900000-0000-7000-8000-0000000d0005', '01900000-0000-7000-8000-0000000c0003', 'Nón\lá', 'non', 1, 0, now())`)
	chay(t, pool, `INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status) VALUES
		('01900000-0000-7000-8000-0000000f0001', '01900000-0000-7000-8000-0000000d0001', 'S1', 100000, 120000, '{"Màu": "Đỏ", "2": 1.0, "10000": "x"}', 1),
		('01900000-0000-7000-8000-0000000f0002', '01900000-0000-7000-8000-0000000d0001', 's_2', 250000.5, 300000, '{}', 1),
		('01900000-0000-7000-8000-0000000f0003', '01900000-0000-7000-8000-0000000d0002', 'S3', 99000, 99000, '[]', 1),
		('01900000-0000-7000-8000-0000000f0004', '01900000-0000-7000-8000-0000000d0001', 'S4', 50000, 50000, '{}', 0),
		('01900000-0000-7000-8000-0000000f0005', '01900000-0000-7000-8000-0000000d0003', 'S5', 10000, 10000, '{}', 1),
		('01900000-0000-7000-8000-0000000f0006', '01900000-0000-7000-8000-0000000d0004', 'S6', 10000, 10000, '{}', 1),
		('01900000-0000-7000-8000-0000000f0007', '01900000-0000-7000-8000-0000000d0005', 'S\7', 10000, 10000, '{}', 1),
		('01900000-0000-7000-8000-0000000f0008', '01900000-0000-7000-8000-0000000d0001', 'a,b', 10000, 10000, '{}', 1)`)
	return &timSku{q: catalogdb.New(pool)}, pool
}

func skuCua(ds []SkuTim) []string {
	ra := []string{}
	for _, d := range ds {
		ra = append(ra, d.Sku)
	}
	return ra
}

// SKU tắt (S4), sản phẩm đã xoá (S5), shop tắt (S6) không ra. Sản phẩm đang tắt
// (S3) và shop đã xoá mềm (S\7) VẪN ra, như Nest (NB-164). Thứ tự chữ tuỳ collation
// của Postgres (musl ở dev, glibc ở CI) nên lấy từ câu Prisma, không ghim tay.
func TestTimSku_Loc(t *testing.T) {
	s, pool := seedTimSku(t)
	ds, err := s.Tim(context.Background(), nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	got, prisma := skuCua(ds), skuPrisma(t, pool, "", 50) // ILIKE '%%' khớp mọi dòng
	if !slices.Equal(got, prisma) || !cungTap(got, `S\7`, "S3", "S1", "a,b", "s_2") {
		t.Fatalf("SKU = %q, Prisma %q", got, prisma)
	}
	// Dạng JSON của dòng S1: tiền cắt số 0, khoá số của attributes lên đầu, 1.0 ⇒ 1.
	b, err := json.Marshal(ds[slices.Index(got, "S1")])
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"id":"01900000-0000-7000-8000-0000000f0001","sku":"S1","price":"100000","originalPrice":"120000",` +
		`"attributes":{"2":1,"10000":"x","Màu":"Đỏ"},"product":{"id":"01900000-0000-7000-8000-0000000d0001","name":"Áo 100% cotton"}}`
	if string(b) != want {
		t.Errorf("JSON:\n%s\nmuốn:\n%s", b, want)
	}
	if ds, err := s.Tim(context.Background(), nil, 2); err != nil || !slices.Equal(skuCua(ds), prisma[:2]) {
		t.Errorf("limit 2 ⇒ %q, %v; muốn %q", skuCua(ds), err, prisma[:2])
	}
}

// skuPrisma chạy câu nguyên văn của Prisma trên cùng database.
func skuPrisma(t *testing.T, pool *pgxpool.Pool, q string, limit int) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), sqlPrismaTimSku, 1, 0, 1, q, q, limit, 0)
	if err != nil {
		t.Fatal(err)
	}
	ra, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ra
}

func cungTap(got []string, want ...string) bool {
	return slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want)))
}

// q đi thẳng vào ILIKE như Prisma: %, _ và \ là ký tự đại diện (NB-163). So với câu
// nguyên văn của Prisma trên cùng database.
func TestTimSku_KyTuDaiDien(t *testing.T) {
	s, pool := seedTimSku(t)
	ctx := context.Background()
	for q, want := range map[string][]string{
		"%": {`S\7`, "S3", "S1", "a,b", "s_2"}, "_": {`S\7`, "S3", "S1", "a,b", "s_2"}, `\`: {}, `S\`: {},
		"áO": {"S1", "a,b", "s_2"}, "100% c": {"S1", "a,b", "s_2"}, "s1": {"S1"}, "a,b": {"a,b"}, "không có": {}, `n\\l`: {`S\7`},
	} {
		ds, err := s.Tim(ctx, &q, 50)
		if err != nil {
			t.Errorf("q=%q: %v", q, err)
			continue
		}
		if got, prisma := skuCua(ds), skuPrisma(t, pool, q, 50); !slices.Equal(got, prisma) || !cungTap(got, want...) {
			t.Errorf("q=%q ⇒ Go %q, Prisma %q, muốn %q", q, got, prisma, want)
		}
	}
	nul := "a\x00"
	if _, err := s.Tim(ctx, &nul, 20); err == nil {
		t.Error("q có byte NUL phải lỗi (Nest 500)")
	}
}
