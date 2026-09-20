package integration

// Seed dữ liệu biên của lát 1b (spec SP1 §11.1, S17): scripts/seed-sp1b.sql
// và scripts/seed-sp1b-clean.sql chạy trên database TRẮNG dựng từ
// db/schema.sql (test/testdb). Script là SQL thuần (không meta-command của
// psql), nên pgx Exec không tham số chạy được nguyên file bằng simple
// protocol, dừng ở lỗi đầu tiên như `psql -v ON_ERROR_STOP=1`.
//
// Bảng id là HỢP ĐỒNG của các task route (breadcrumb, shops/:id, images,
// descendants): golden, fixture WHERE và trafficgen trỏ thẳng vào các id
// này, nên test so từng dòng thay vì chỉ đếm.

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	seedSP1BPath      = "../../scripts/seed-sp1b.sql"
	seedSP1BCleanPath = "../../scripts/seed-sp1b-clean.sql"
	// Mọi id seed có dạng 5b1b0000-0000-7000-8000-<12 hex>: version 7 và
	// variant 8 nên qua cả IsUUID('all') của lát 1c.
	tienToSeedSP1B = "5b1b0000-0000-7000-8000-"
)

func docScriptSeed(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("đọc %s: %v", path, err)
	}
	return string(raw)
}

func chayScriptSeed(t *testing.T, conn *pgx.Conn, path string) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), docScriptSeed(t, path)); err != nil {
		t.Fatalf("chạy %s: %v", path, err)
	}
}

// cacDong chạy một SELECT trả MỘT cột text và gom các dòng theo thứ tự PG trả.
func cacDong(t *testing.T, conn *pgx.Conn, q string, args ...any) []string {
	t.Helper()
	rows, err := conn.Query(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("đọc %q: %v", q, err)
	}
	return out
}

func soDong(t *testing.T, ten string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", ten, got, want)
	}
}

// bangSeed: bảng mà seed ghi, kèm cột mang tiền tố id. category_closures
// không có cột id: mọi dòng của nó thuộc một category seed qua descendant_id.
var bangSeed = []struct{ bang, cot string }{
	{"iam.users", "id"},
	{"catalog.shops", "id"},
	{"catalog.categories", "id"},
	{"catalog.category_closures", "descendant_id"},
	{"catalog.products", "id"},
	{"catalog.product_images", "id"},
	{"catalog.product_skus", "id"},
	{"catalog.inventories", "id"},
}

// demSeed trả "<bảng>=<số dòng seed>/<tổng số dòng>" cho mọi bảng seed.
func demSeed(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	var out []string
	for _, b := range bangSeed {
		out = append(out, cacDong(t, conn,
			`SELECT $1 || '=' || count(*) FILTER (WHERE `+b.cot+`::text LIKE $2 || '%') || '/' || count(*) FROM `+b.bang,
			b.bang, tienToSeedSP1B)...)
	}
	return out
}

var demSauSeed = []string{
	"iam.users=4/4",
	"catalog.shops=4/4",
	"catalog.categories=6/6",
	"catalog.category_closures=13/13",
	"catalog.products=4/4",
	"catalog.product_images=4/4",
	"catalog.product_skus=2/2",
	"catalog.inventories=1/1",
}

// Chạy seed HAI lần trên DB trắng: lần 2 không lỗi, không thêm dòng, và không
// sửa dòng đã có (ON CONFLICT DO NOTHING, spec §11.1 "chỉ thêm dòng"). Rồi
// kiểm từng ca biên trong bảng id của hợp đồng 1b.1.
func TestSeedSP1B_ChayHaiLan_DuCaBien(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()

	chayScriptSeed(t, conn, seedSP1BPath)
	// Tổng = số dòng seed: DB trắng, nên seed không ghi dòng nào ngoài tiền tố.
	soDong(t, "đếm sau lần 1", demSeed(t, conn), demSauSeed)

	// Dòng seed bị ai đó sửa (vd qua API Nest) thì lần chạy sau KHÔNG ghi đè.
	if _, err := conn.Exec(ctx, `UPDATE catalog.shops SET name = 'sửa tay' WHERE id = $1::uuid`,
		tienToSeedSP1B+"000000000104"); err != nil {
		t.Fatalf("sửa tay shop 104: %v", err)
	}
	chayScriptSeed(t, conn, seedSP1BPath)
	soDong(t, "đếm sau lần 2", demSeed(t, conn), demSauSeed)
	soDong(t, "tên shop 104 sau lần 2",
		cacDong(t, conn, `SELECT name FROM catalog.shops WHERE id = $1::uuid`, tienToSeedSP1B+"000000000104"),
		[]string{"sửa tay"})

	// Mỗi shop một owner riêng (unique shops_owner_id_key). Không user nào
	// đăng nhập được: password không phải hash bcrypt, nên bcrypt.compare của
	// Nest luôn trả false.
	soDong(t, "users", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || email || '|' || role || '|' || status || '|' || deleted
		       || '|' || (password LIKE '$2%')
		FROM iam.users WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000001|seed-sp1b-seller@flashsale.test|SELLER|1|0|false",
			"000000000002|seed-sp1b-seller-101@flashsale.test|SELLER|1|0|false",
			"000000000003|seed-sp1b-seller-102@flashsale.test|SELLER|1|0|false",
			"000000000004|seed-sp1b-seller-103@flashsale.test|SELLER|1|0|false",
		})

	// id|owner|status|deleted|description NULL?|logo_url NULL?
	soDong(t, "shops", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(owner_id::text, 12) || '|' || status || '|' || deleted
		       || '|' || (description IS NULL) || '|' || (logo_url IS NULL)
		FROM catalog.shops WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000101|000000000002|0|0|false|true",
			"000000000102|000000000003|-1|0|false|true",
			"000000000103|000000000004|1|1|false|true",
			"000000000104|000000000001|1|0|true|false",
		})

	// id|parent|level|position|is_active|icon_url NULL?
	soDong(t, "categories", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || coalesce(right(parent_id::text, 12), '-') || '|' || level
		       || '|' || "position" || '|' || is_active || '|' || (icon_url IS NULL)
		FROM catalog.categories WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000401|-|0|3|true|false",
			"000000000402|000000000401|1|0|false|true",
			"000000000403|-|0|4|true|true",
			"000000000404|000000000403|1|0|true|true",
			"000000000405|000000000404|2|0|true|true",
			"000000000406|000000000405|3|0|true|true",
		})

	// Đủ closure: self depth 0 và mọi tổ tiên (nhánh 403→406 sâu 4 tầng).
	soDong(t, "category_closures", cacDong(t, conn, `
		SELECT right(ancestor_id::text, 12) || '>' || right(descendant_id::text, 12) || '=' || depth
		FROM catalog.category_closures WHERE descendant_id::text LIKE $1 || '%'
		ORDER BY descendant_id, depth`, tienToSeedSP1B),
		[]string{
			"000000000401>000000000401=0",
			"000000000402>000000000402=0",
			"000000000401>000000000402=1",
			"000000000403>000000000403=0",
			"000000000404>000000000404=0",
			"000000000403>000000000404=1",
			"000000000405>000000000405=0",
			"000000000404>000000000405=1",
			"000000000403>000000000405=2",
			"000000000406>000000000406=0",
			"000000000405>000000000406=1",
			"000000000404>000000000406=2",
			"000000000403>000000000406=3",
		})

	// id|shop|category|status|deleted|deleted_at NULL?|slug theo generateProductSlug
	// (đuôi = 12 hex cuối của id).
	soDong(t, "products", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(shop_id::text, 12) || '|' || right(category_id::text, 12)
		       || '|' || status || '|' || deleted || '|' || (deleted_at IS NULL)
		       || '|' || (slug LIKE '%-' || right(id::text, 12))
		FROM catalog.products WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000201|000000000104|000000000401|1|1|false|true",
			"000000000202|000000000104|000000000401|0|0|true|true",
			"000000000203|000000000104|000000000401|1|0|true|true",
			"000000000204|000000000104|000000000401|1|0|true|true",
		})

	// id|product|position|is_main|alt NULL?. 203 không ảnh. 201 (đã xoá) và
	// 202 (status=0) CÓ ảnh: images của 201 ra 404 vì deleted chứ không vì
	// rỗng, của 202 ra 200 có phần tử.
	soDong(t, "product_images", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(product_id::text, 12) || '|' || "position"
		       || '|' || is_main || '|' || (alt IS NULL)
		FROM catalog.product_images WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000002011|000000000201|0|true|false",
			"000000002021|000000000202|0|true|false",
			"000000002041|000000000204|0|true|false",
			"000000002042|000000000204|0|false|true",
		})
	// Hai ảnh của 204 trùng đúng (position, created_at): số ảnh|số cặp khác nhau.
	soDong(t, "ảnh 204 trùng (position, created_at)", cacDong(t, conn, `
		SELECT count(*) || '|' || count(DISTINCT ("position", created_at))
		FROM catalog.product_images WHERE product_id = $1::uuid`, tienToSeedSP1B+"000000000204"),
		[]string{"2|1"})

	// id|product|status|có inventory?
	soDong(t, "product_skus", cacDong(t, conn, `
		SELECT right(s.id::text, 12) || '|' || right(s.product_id::text, 12) || '|' || s.status
		       || '|' || EXISTS (SELECT 1 FROM catalog.inventories i WHERE i.sku_id = s.id)
		FROM catalog.product_skus s WHERE s.id::text LIKE $1 || '%' ORDER BY s.id`, tienToSeedSP1B),
		[]string{
			"000000000301|000000000203|0|true",
			"000000000302|000000000203|1|false",
		})
}

// Clean xoá hết dòng seed (kể cả product_view mà rebuild-all của Nest ở lát
// 1b.2 sẽ dựng cho sản phẩm seed), KHÔNG đụng dòng ngoài tiền tố, chạy lại
// được, và seed lại được sau khi clean.
func TestSeedSP1B_Clean_XoaDungTienTo(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()

	chayScriptSeed(t, conn, seedSP1BPath)
	// Dữ liệu "thật" ngoài tiền tố: một category gốc kèm closure, và một dòng
	// product_view cho sản phẩm seed như rebuild-all sẽ tạo.
	if _, err := conn.Exec(ctx, `
		INSERT INTO catalog.categories (id, name, slug, level, "position", updated_at)
		VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', 'Điện tử', 'dien-tu', 0, 0, '2026-06-08 15:43:43.445');
		INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
		VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-70d7-77b2-9815-aee09d13ccde', 0);
		INSERT INTO catalog.product_view (id, name, status, shop_id, shop_name, created_at, updated_at)
		VALUES ('5b1b0000-0000-7000-8000-000000000204', 'x', 1, '5b1b0000-0000-7000-8000-000000000104', 'x',
		        '2026-09-19 09:00:00', '2026-09-19 09:00:00')`); err != nil {
		t.Fatalf("thêm dữ liệu ngoài seed: %v", err)
	}

	chayScriptSeed(t, conn, seedSP1BCleanPath)
	sach := []string{
		"iam.users=0/0",
		"catalog.shops=0/0",
		"catalog.categories=0/1",
		"catalog.category_closures=0/1",
		"catalog.products=0/0",
		"catalog.product_images=0/0",
		"catalog.product_skus=0/0",
		"catalog.inventories=0/0",
	}
	soDong(t, "đếm sau clean", demSeed(t, conn), sach)
	soDong(t, "product_view sau clean",
		cacDong(t, conn, `SELECT count(*)::text FROM catalog.product_view`), []string{"0"})

	// Clean lần 2 trên DB đã sạch: không lỗi, không đổi gì.
	chayScriptSeed(t, conn, seedSP1BCleanPath)
	soDong(t, "đếm sau clean lần 2", demSeed(t, conn), sach)

	// Seed lại sau clean: đủ dòng như lần đầu (cộng category ngoài seed).
	chayScriptSeed(t, conn, seedSP1BPath)
	soDong(t, "đếm khi seed lại", demSeed(t, conn), []string{
		"iam.users=4/4",
		"catalog.shops=4/4",
		"catalog.categories=6/7",
		"catalog.category_closures=13/14",
		"catalog.products=4/4",
		"catalog.product_images=4/4",
		"catalog.product_skus=2/2",
		"catalog.inventories=1/1",
	})
}
