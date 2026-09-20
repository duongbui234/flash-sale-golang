package product

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

func chay(t *testing.T, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", strings.Join(strings.Fields(sql), " "), err)
	}
}

// chenSanPham chèn một sản phẩm kèm shop và user chủ (FK products.shop_id →
// catalog.shops, shops.owner_id → iam.users; slug và email UNIQUE).
func chenSanPham(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status, deleted int32) {
	t.Helper()
	chu, shop := uuid.New(), uuid.New()
	chay(t, pool, `INSERT INTO iam.users (id, email, password, updated_at)
		VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`, chu, chu.String()+"@detail.test")
	chay(t, pool, `INSERT INTO catalog.shops (id, owner_id, name, updated_at)
		VALUES ($1, $2, 'Shop detail', '2026-09-19 09:00:00')`, shop, chu)
	chay(t, pool, `INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, updated_at)
		VALUES ($1, $2, 'Sản phẩm detail', $3, $4, $5, '2026-09-19 09:00:00')`, id, shop, "sp-"+id.String(), status, deleted)
}

// chenView chèn dòng catalog.product_view tối thiểu (bảng không có khoá ngoại;
// search_vector là cột GENERATED nên không chèn).
//
// sku_attributes dùng key "10000" chứ không phải "10": jsonb của PG in key
// NGẮN trước, nên "10" tự nó đã đứng trước "Size" và phép đẩy key chỉ số mảng
// lên đầu của jsjson không bao giờ được thi hành. Với "10000" (5 byte) PG in
// `{"Size": …, "10000": …}` còn JS trả `{"10000":…,"Size":…}` — chênh lệch đó
// là răng của jsjson.Normalize ở tầng store.
func chenView(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, slug string, status, deleted int32) {
	t.Helper()
	chay(t, pool, `INSERT INTO catalog.product_view
		(id, name, status, deleted, shop_id, shop_name, min_price, slug, sku_attributes, created_at, updated_at, viewed_at)
		VALUES ($1, 'Sản phẩm detail', $2, $3, $4, 'Shop detail', 199000.0000, $5,
		 '{"Size": ["M"], "10000": ["x"]}', '2026-09-19 09:00:00', '2026-09-19 09:00:00', '2026-09-19 09:00:00.5')`,
		id, status, deleted, uuid.New(), slug)
}

// sqlPrismaQ3 là câu Q3 NGUYÊN VĂN Prisma 7.8 + adapter-pg phát cho
// `skus: { include: { inventory: true } }` của findAttributesAndSkus — chụp
// bằng scripts/probe/p-product-detail-sql.mjs (client thật, pool giả). Tham số
// là [productId, "0"], adapter gửi dạng text.
const sqlPrismaQ3 = `SELECT "catalog"."product_skus"."id", "catalog"."product_skus"."product_id", ` +
	`"catalog"."product_skus"."sku", "catalog"."product_skus"."price", "catalog"."product_skus"."original_price", ` +
	`"catalog"."product_skus"."currency_code", "catalog"."product_skus"."attributes", "catalog"."product_skus"."status", ` +
	`"catalog"."product_skus"."sold_count" FROM "catalog"."product_skus" ` +
	`WHERE "catalog"."product_skus"."product_id" IN ($1) OFFSET $2`

// Thứ tự `skus` (spec SP1 §11.B, S6): Nest không ORDER BY, nên thứ tự là thứ
// tự plan của PG trả — và FE thêm SKU active ĐẦU TIÊN vào giỏ. Go phải ra y
// hệt câu nguyên văn của Prisma trên CÙNG DB, CÙNG kết nối, dưới mọi plan:
//
//   - mac-dinh:    bảng chưa ANALYZE ⇒ PG 16 chọn Bitmap Heap Scan qua index:
//     thứ tự TID, dòng HOT tính theo TID gốc (đo được: 526143);
//   - sau-ANALYZE: bảng một trang ⇒ Seq Scan: thứ tự vật lý (261453);
//   - ep-index:    enable_seqscan/bitmapscan = off ⇒ Index Scan trên
//     product_skus_product_id_status_idx (product_id, status): status 0
//     trước, trong mỗi nhóm theo TID (243561).
//
// Test KHÔNG khoá ba dãy số trên (chúng là việc của planner), chỉ khoá Go ==
// Prisma dưới từng plan, và rằng dữ liệu đủ phân biệt các plan với ORDER BY id.
// Dữ liệu cố ý làm các thứ tự khác nhau: SKU chèn KHÔNG theo id, status lẫn
// lộn, rồi hai UPDATE đổi TID — sold_count (confirmSold; HOT, index vẫn trỏ
// TID gốc) và status (updateSku; cột có index ⇒ entry index mới). Go đi qua
// service.Detail để bắt cả việc sort lại trong bộ nhớ.
func TestStore_ThuTuSkus_KhopCauPrismaNguyenVan(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	sp := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7387")
	khac := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7388")
	chenSanPham(t, pool, sp, 1, 0)
	chenSanPham(t, pool, khac, 1, 0)

	s := func(n int) uuid.UUID {
		return uuid.MustParse("019ea7e7-8000-7000-8000-00000000000" + string(rune('0'+n)))
	}
	// Một câu INSERT ⇒ thứ tự heap = thứ tự VALUES: s5, s2, s6, s1, s4, s3, xen
	// một SKU của sản phẩm khác.
	chay(t, pool, `INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status) VALUES
		($1, $7, 'TT-5', 5, 5, '{}', 1), ($2, $7, 'TT-2', 2, 2, '{}', 0), ($3, $7, 'TT-6', 6, 6, '{}', 1),
		($9, $8, 'TT-KHAC', 9, 9, '{}', 1),
		($4, $7, 'TT-1', 1, 1, '{}', 1), ($5, $7, 'TT-4', 4, 4, '{}', 0), ($6, $7, 'TT-3', 3, 3, '{}', 1)`,
		s(5), s(2), s(6), s(1), s(4), s(3), sp, khac, uuid.New())
	chay(t, pool, `UPDATE catalog.product_skus SET sold_count = sold_count + 1 WHERE id = $1`, s(5))
	chay(t, pool, `UPDATE catalog.product_skus SET status = 0 WHERE id = $1`, s(3))

	// Một kết nối cho cả test: SET chỉ có hiệu lực trên kết nối đó, và hai câu
	// được so phải chạy dưới cùng cấu hình planner.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	svc := newService(viewGia{v: productview.View{ID: sp, Status: 1, CategoryPath: []uuid.UUID{}}, found: true}, catalogdb.New(conn))

	thuTuGo := func() []uuid.UUID {
		d, err := svc.Detail(ctx, sp.String())
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		ids := make([]uuid.UUID, 0, len(d.Skus))
		for _, k := range d.Skus {
			ids = append(ids, k.ID)
		}
		return ids
	}
	thuTuPrisma := func() []uuid.UUID {
		rows, err := conn.Query(ctx, sqlPrismaQ3, sp.String(), "0")
		if err != nil {
			t.Fatalf("câu Prisma: %v", err)
		}
		defer rows.Close()
		var ids []uuid.UUID
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				t.Fatal(err)
			}
			switch id := vals[0].(type) { // tuỳ codec uuid đăng ký trên kết nối
			case uuid.UUID:
				ids = append(ids, id)
			case [16]byte:
				ids = append(ids, uuid.UUID(id))
			default:
				t.Fatalf("cột id có kiểu %T", vals[0])
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	plan := func() string {
		rows, err := conn.Query(ctx, `EXPLAIN (COSTS OFF) SELECT id FROM catalog.product_skus WHERE product_id = '`+sp.String()+`'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var dong []string
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				t.Fatal(err)
			}
			dong = append(dong, strings.TrimSpace(d))
		}
		return strings.Join(dong, " | ")
	}
	duoi := func(ids []uuid.UUID) string {
		var b strings.Builder
		for _, id := range ids {
			b.WriteString(id.String()[35:])
		}
		return b.String()
	}

	thuTu := map[string]string{}
	for _, ca := range []struct {
		ten string
		sql []string
	}{
		{"mac-dinh", nil},
		{"sau-ANALYZE", []string{`ANALYZE catalog.product_skus`}},
		{"ep-index", []string{`SET enable_seqscan = off`, `SET enable_bitmapscan = off`}},
	} {
		for _, q := range ca.sql {
			chay(t, conn, q)
		}
		goIDs, prismaIDs := thuTuGo(), thuTuPrisma()
		p := plan()
		t.Logf("%-12s Go=%s Prisma=%s  plan: %s", ca.ten, duoi(goIDs), duoi(prismaIDs), p)
		if len(goIDs) != 6 || !reflect.DeepEqual(goIDs, prismaIDs) {
			t.Errorf("%s: thứ tự skus của Go %s khác câu Prisma %s (plan: %s)", ca.ten, duoi(goIDs), duoi(prismaIDs), p)
		}
		if ca.ten == "ep-index" && !strings.Contains(p, "product_skus_product_id_status_idx") {
			t.Errorf("ep-index: plan không đi qua product_skus_product_id_status_idx: %s", p)
		}
		thuTu[ca.ten] = duoi(goIDs)
	}
	chay(t, conn, `RESET enable_seqscan`)
	chay(t, conn, `RESET enable_bitmapscan`)

	// Test có răng: thứ tự heap ≠ thứ tự index ≠ thứ tự id. Nếu ba thứ tự trùng
	// nhau thì một ORDER BY id lén thêm vào cũng qua được phép so ở trên.
	if thuTu["sau-ANALYZE"] == thuTu["ep-index"] || thuTu["sau-ANALYZE"] == "123456" || thuTu["ep-index"] == "123456" {
		t.Errorf("dữ liệu không phân biệt được plan: heap=%s index=%s id=123456", thuTu["sau-ANALYZE"], thuTu["ep-index"])
	}
	// Index (product_id, status): mọi SKU status 0 (s2, s4, s3 sau UPDATE) đứng
	// trước mọi SKU status 1.
	if got := thuTu["ep-index"]; len(got) != 6 || strings.Trim(got[:3], "234") != "" {
		t.Errorf("ep-index: %s — ba SKU đầu phải là các SKU status 0 (2, 3, 4)", got)
	}
}

// sqlPrismaQ2 là câu Q2 NGUYÊN VĂN Prisma phát cho `attributes: { orderBy: {
// position: 'asc' } }` — chụp bằng scripts/probe/p-product-detail-sql.mjs,
// mục [2]. Tham số là [productId, "0"], adapter gửi dạng text.
const sqlPrismaQ2 = `SELECT "catalog"."product_attributes"."id", "catalog"."product_attributes"."product_id", ` +
	`"catalog"."product_attributes"."name", "catalog"."product_attributes"."position" ` +
	`FROM "catalog"."product_attributes" WHERE "catalog"."product_attributes"."product_id" IN ($1) ` +
	`ORDER BY "catalog"."product_attributes"."position" ASC OFFSET $2`

// sqlPrismaQ4 dựng câu Q4 NGUYÊN VĂN Prisma phát cho `values: { orderBy: {
// position: 'asc' } }` với n attribute. Bản chụp (cùng probe, pool giả trả 3
// attribute) là:
//
//	SELECT "catalog"."attribute_values"."id", … FROM "catalog"."attribute_values"
//	WHERE "catalog"."attribute_values"."attribute_id" IN ($1,$2,$3)
//	ORDER BY "catalog"."attribute_values"."position" ASC OFFSET $4
//
// Chỉ danh sách tham số trong IN đổi theo n (không khoảng trắng sau dấu phẩy),
// và OFFSET là $n+1 — nên dựng bằng hàm thay vì chép n bản.
func sqlPrismaQ4(n int) string {
	ds := make([]string, n)
	for i := range ds {
		ds[i] = fmt.Sprintf("$%d", i+1)
	}
	return `SELECT "catalog"."attribute_values"."id", "catalog"."attribute_values"."attribute_id", ` +
		`"catalog"."attribute_values"."value", "catalog"."attribute_values"."position" ` +
		`FROM "catalog"."attribute_values" WHERE "catalog"."attribute_values"."attribute_id" ` +
		`IN (` + strings.Join(ds, ",") + `) ` +
		`ORDER BY "catalog"."attribute_values"."position" ASC OFFSET $` + fmt.Sprint(n+1)
}

// idsCauPrisma chạy một câu của Prisma trên conn và trả cột đầu (uuid) theo
// đúng thứ tự hàng trả về.
func idsCauPrisma(t *testing.T, conn *pgxpool.Conn, sql string, args ...any) []uuid.UUID {
	t.Helper()
	rows, err := conn.Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("câu Prisma: %v", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			t.Fatal(err)
		}
		switch id := vals[0].(type) { // tuỳ codec uuid đăng ký trên kết nối
		case uuid.UUID:
			ids = append(ids, id)
		case [16]byte:
			ids = append(ids, uuid.UUID(id))
		default:
			t.Fatalf("cột id có kiểu %T", vals[0])
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

// Tie `position` (spec §14; M18). Nest `addAttribute` gán `position: data.position
// ?? 0` (product.repository.ts:335) và DB KHÔNG có unique (product_id, position)
// hay (attribute_id, position) — pg_indexes chỉ có pkey và index một cột — nên
// thêm attribute/value qua API mà không gửi position là ra trùng position 0.
// Dev hiện chưa có ca trùng nào, vì vậy golden và phiên shadow không đi qua đây.
//
// Q2 và Q4 chỉ `ORDER BY position ASC`: trùng position thì thứ tự do PLAN của
// PG quyết định, không tất định theo id. Go phải ra y hệt câu NGUYÊN VĂN của
// Prisma trên cùng DB, cùng kết nối, dưới mọi plan — thêm `, id` "cho tất
// định" là lệch Nest.
//
// Dữ liệu: 4 attribute cùng position 0 và 6 value của cùng một attribute cùng
// position 0, chèn KHÔNG theo id, rồi UPDATE một dòng mỗi bảng để đổi TID
// (cột không có index ⇒ HOT update: index giữ TID gốc, heap thì đổi chỗ).
func TestStore_TieViTri_KhopCauPrismaNguyenVan(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	sp := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7387")
	chenSanPham(t, pool, sp, 1, 0)

	a := func(n int) uuid.UUID {
		return uuid.MustParse("019ea7e7-a000-7000-8000-00000000000" + string(rune('0'+n)))
	}
	v := func(n int) uuid.UUID {
		return uuid.MustParse("019ea7e7-b000-7000-8000-00000000000" + string(rune('0'+n)))
	}
	// Một câu INSERT ⇒ thứ tự heap = thứ tự VALUES: a3, a1, a4, a2 — KHÁC thứ
	// tự id. Cả bốn cùng position 0.
	chay(t, pool, `INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES
		($3, $5, 'Màu sắc', 0), ($1, $5, 'Size', 0), ($4, $5, 'Chất liệu', 0), ($2, $5, 'Kiểu dáng', 0)`,
		a(1), a(2), a(3), a(4), sp)
	// Sáu value của CÙNG attribute a1, cùng position 0, chèn không theo id.
	chay(t, pool, `INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES
		($5, $7, 'E', 0), ($2, $7, 'B', 0), ($6, $7, 'F', 0), ($1, $7, 'A', 0), ($4, $7, 'D', 0), ($3, $7, 'C', 0)`,
		v(1), v(2), v(3), v(4), v(5), v(6), a(1))
	// UPDATE cột không có index ⇒ HOT update: entry index giữ TID gốc, dòng
	// nhảy xuống cuối heap. Đây là chỗ thứ tự index và thứ tự heap tách nhau.
	chay(t, pool, `UPDATE catalog.product_attributes SET name = name || ' ' WHERE id = $1`, a(3))
	chay(t, pool, `UPDATE catalog.attribute_values SET value = value || ' ' WHERE id = $1`, v(5))

	// Một kết nối cho cả test: SET chỉ có hiệu lực trên kết nối đó, và hai câu
	// được so phải chạy dưới cùng cấu hình planner.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	svc := newService(viewGia{v: productview.View{ID: sp, Status: 1, CategoryPath: []uuid.UUID{}}, found: true},
		catalogdb.New(conn))

	thuTuGo := func() (attrs []uuid.UUID, vals []uuid.UUID) {
		d, err := svc.Detail(ctx, sp.String())
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		for _, at := range d.Attributes {
			attrs = append(attrs, at.ID)
			for _, va := range at.Values {
				vals = append(vals, va.ID)
			}
		}
		return attrs, vals
	}
	duoi := func(ids []uuid.UUID) string {
		var b strings.Builder
		for _, id := range ids {
			b.WriteString(id.String()[35:])
		}
		return b.String()
	}

	thuTu := map[string]string{}
	for _, ca := range []struct {
		ten string
		sql []string
	}{
		{"mac-dinh", nil},
		{"sau-ANALYZE", []string{`ANALYZE catalog.product_attributes`, `ANALYZE catalog.attribute_values`}},
		{"ep-index", []string{`SET enable_seqscan = off`, `SET enable_bitmapscan = off`}},
	} {
		for _, q := range ca.sql {
			chay(t, conn, q)
		}
		goAttrs, goVals := thuTuGo()
		prismaAttrs := idsCauPrisma(t, conn, sqlPrismaQ2, sp.String(), "0")
		// Q4 nhận id attribute theo ĐÚNG thứ tự Q2 vừa trả, như service làm.
		args := make([]any, 0, len(prismaAttrs)+1)
		for _, id := range prismaAttrs {
			args = append(args, id.String())
		}
		args = append(args, "0")
		prismaVals := idsCauPrisma(t, conn, sqlPrismaQ4(len(prismaAttrs)), args...)
		// Service gom value theo attribute_id và giữ thứ tự hàng của Q4, nên
		// dãy value của Go là dãy Q4 đã lọc theo nhóm attribute — ở đây mọi
		// value thuộc cùng một attribute, nên hai dãy phải bằng nhau.
		t.Logf("%-12s attrs Go=%s Prisma=%s | values Go=%s Prisma=%s",
			ca.ten, duoi(goAttrs), duoi(prismaAttrs), duoi(goVals), duoi(prismaVals))
		if len(goAttrs) != 4 || !reflect.DeepEqual(goAttrs, prismaAttrs) {
			t.Errorf("%s: thứ tự attributes của Go %s khác câu Prisma %s", ca.ten, duoi(goAttrs), duoi(prismaAttrs))
		}
		if len(goVals) != 6 || !reflect.DeepEqual(goVals, prismaVals) {
			t.Errorf("%s: thứ tự values của Go %s khác câu Prisma %s", ca.ten, duoi(goVals), duoi(prismaVals))
		}
		thuTu[ca.ten] = duoi(goAttrs) + "/" + duoi(goVals)
	}
	chay(t, conn, `RESET enable_seqscan`)
	chay(t, conn, `RESET enable_bitmapscan`)

	// Test có răng: ít nhất một plan phải cho thứ tự KHÁC thứ tự id, nếu
	// không thì một `ORDER BY position, id` lén thêm vào cũng qua phép so.
	theoID := "1234/123456"
	khac := false
	for _, s := range thuTu {
		khac = khac || s != theoID
	}
	if !khac {
		t.Errorf("mọi plan đều cho thứ tự theo id (%s) — dữ liệu không phân biệt được ORDER BY position, id: %v", theoID, thuTu)
	}
}

// Route detail trên dữ liệu thật, service thật (productview.Reader + catalogdb)
// — spec SP1 §11.B; KS1b mảng detail §1, §3, §4.
func TestStore_Detail_DuLieuThat(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	svc := newService(productview.NewReader(pool), catalogdb.New(pool))

	sp := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7387")
	chenSanPham(t, pool, sp, 1, 0)
	chenView(t, pool, sp, "ao-thun-600cdf4d7387", 1, 0)
	a1, a2 := uuid.New(), uuid.New()
	// position cố ý ngược thứ tự chèn: Q2 và Q4 phải ORDER BY position.
	chay(t, pool, `INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES
		($1, $3, 'Size', 1), ($2, $3, 'Màu sắc', 0)`, a1, a2, sp)
	chay(t, pool, `INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES
		($3, $1, 'S', 1), ($4, $2, 'Xanh', 1), ($5, $1, 'M', 0), ($6, $2, 'Đỏ', 0)`,
		a1, a2, uuid.New(), uuid.New(), uuid.New(), uuid.New())
	k1, k2 := uuid.New(), uuid.New()
	chay(t, pool, `INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status, sold_count) VALUES
		($1, $3, 'DT-1', 199000.0000, 250000.5000, '{"Size": "M", "10000": "x", "he_so": 1.0}', 1, 3),
		($2, $3, 'DT-2', 0.0000, 10.1000, '{}', 0, 0)`, k1, k2, sp)
	chay(t, pool, `INSERT INTO catalog.inventories (sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, created_at, updated_at)
		VALUES ($1, 20, 1, true, 5, '2026-09-19 09:00:00', '2026-09-19 09:00:01.5')`, k1)

	t.Run("200-theo-id-HOA-va-slug", func(t *testing.T) {
		var truoc string
		for _, p := range []string{sp.String(), strings.ToUpper(sp.String()), "ao-thun-600cdf4d7387"} {
			d, err := svc.Detail(ctx, p)
			if err != nil {
				t.Fatalf("Detail(%q): %v", p, err)
			}
			got := jsonNest(t, d)
			if truoc != "" && got != truoc {
				t.Errorf("Detail(%q) khác lần trước:\n%s\n%s", p, got, truoc)
			}
			truoc = got
		}
		// PG in `{"Size": ["M"], "10000": ["x"]}` (key ngắn trước); jsjson đẩy key
		// chỉ số mảng "10000" lên đầu như JS ⇒ so byte thô ở đây khoá cả thứ tự
		// key, không chỉ khoảng trắng.
		d, _ := svc.Detail(ctx, sp.String())
		if d.MinPrice == nil || *d.MinPrice != "199000" || string(d.SkuAttributes) != `{"10000":["x"],"Size":["M"]}` {
			t.Errorf("view: minPrice=%v skuAttributes=%s", d.MinPrice, d.SkuAttributes)
		}
		var av []string
		for _, a := range d.Attributes {
			for _, v := range a.Values {
				av = append(av, a.Name+"="+v.Value)
			}
		}
		if want := []string{"Màu sắc=Đỏ", "Màu sắc=Xanh", "Size=M", "Size=S"}; !slices.Equal(av, want) {
			t.Errorf("attributes/values = %v, muốn %v", av, want)
		}
		if len(d.Skus) != 2 {
			t.Fatalf("%d skus, muốn 2 (SKU status 0 vẫn trả)", len(d.Skus))
		}
		for _, k := range d.Skus {
			switch k.ID {
			case k1:
				if k.Price != "199000" || k.OriginalPrice != "250000.5" || string(k.Attributes) != `{"10000":"x","Size":"M","he_so":1}` ||
					k.Inventory == nil || k.Inventory.TotalStock != 20 || !k.Inventory.IsFlashSale ||
					jsonNest(t, k.Inventory.UpdatedAt) != `"2026-09-19T09:00:01.500Z"` {
					t.Errorf("SKU 1: %s", jsonNest(t, k))
				}
			case k2:
				if k.Price != "0" || k.OriginalPrice != "10.1" || k.Status != 0 || k.Inventory != nil {
					t.Errorf("SKU 2 (tắt, không inventory): %s", jsonNest(t, k))
				}
			default:
				t.Errorf("SKU lạ %s", k.ID)
			}
		}
	})

	t.Run("404", func(t *testing.T) {
		xoa, tat := uuid.New(), uuid.New()
		chenView(t, pool, xoa, "view-deleted-1", 1, 1)
		chenView(t, pool, tat, "view-status-0", 0, 0)
		for _, p := range []string{
			uuid.NewString(), "khong-co-slug", "AO-THUN-600CDF4D7387", "{" + sp.String() + "}",
			strings.ReplaceAll(sp.String(), "-", ""), xoa.String(), "view-deleted-1", tat.String(), "view-status-0",
		} {
			_, err := svc.Detail(ctx, p)
			if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
				t.Errorf("Detail(%q): err=%v ⇒ %d %q, muốn 404", p, err, status, msg)
			}
		}
	})

	t.Run("200-view-song-product-da-xoa-va-deleted-2", func(t *testing.T) {
		daXoa, hai := uuid.New(), uuid.New()
		chenSanPham(t, pool, daXoa, 1, 1)
		chenView(t, pool, daXoa, "product-da-xoa", 1, 0)
		chay(t, pool, `INSERT INTO catalog.product_skus (product_id, sku, price, original_price, attributes)
			VALUES ($1, 'DT-XOA', 1, 1, '{}')`, daXoa)
		chenSanPham(t, pool, hai, 1, 0)
		chenView(t, pool, hai, "view-deleted-2", 1, 2)

		d, err := svc.Detail(ctx, daXoa.String())
		if err != nil || d.Skus == nil || len(d.Skus) != 0 || d.Attributes == nil || len(d.Attributes) != 0 {
			t.Errorf("product deleted=1, view sống: err=%v d=%+v; muốn 200 với [] và []", err, d)
		}
		if d, err := svc.Detail(ctx, "view-deleted-2"); err != nil || d.Deleted != 2 {
			t.Errorf("view deleted=2, status=1: err=%v; muốn 200 (so sánh === 1 nguyên văn)", err)
		}
	})

	// `%00` đã decode thành byte NUL: PG từ chối NUL trong text (22021) ⇒ 500
	// như Nest (KS1b §3.1).
	t.Run("500-NUL", func(t *testing.T) {
		_, err := svc.Detail(ctx, "\x00")
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22021" {
			t.Errorf("Detail(NUL): err=%v, muốn PgError 22021", err)
		}
		if status, _ := httpx.StatusFor(err); status != 500 {
			t.Errorf("Detail(NUL) ⇒ %d, muốn 500", status)
		}
	})
}
