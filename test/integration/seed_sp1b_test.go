package integration

// Seed dữ liệu biên của lát 1b (spec SP1 §11.1, S17): scripts/seed-sp1b.sql
// và scripts/seed-sp1b-clean.sql chạy trên database TRẮNG dựng từ
// db/schema.sql (test/testdb). Script là SQL thuần (không meta-command của
// psql), nên pgx Exec không tham số chạy được nguyên file bằng simple
// protocol, dừng ở lỗi đầu tiên như `psql -v ON_ERROR_STOP=1`.
//
// Bảng id là HỢP ĐỒNG của các task route (breadcrumb, shops/:id, images,
// descendants, và detail của lát 1b.2): golden, fixture WHERE và trafficgen
// trỏ thẳng vào các id này, nên test so từng dòng thay vì chỉ đếm.

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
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
	{"catalog.product_attributes", "id"},
	{"catalog.attribute_values", "id"},
	{"catalog.product_skus", "id"},
	{"catalog.inventories", "id"},
	{"catalog.product_view", "id"},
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
	"catalog.products=8/8",
	"catalog.product_images=4/4",
	"catalog.product_attributes=3/3",
	"catalog.attribute_values=5/5",
	"catalog.product_skus=7/7",
	"catalog.inventories=6/6",
	"catalog.product_view=3/3",
}

// Chạy seed HAI lần trên DB trắng: lần 2 không lỗi, không thêm dòng, và không
// sửa dòng đã có (ON CONFLICT DO NOTHING, spec §11.1 "chỉ thêm dòng"). Rồi
// kiểm từng ca biên trong bảng id của hợp đồng 1b.1 và 1b.2.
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
	// (đuôi = 12 hex cuối của id)|description NULL?|avg_rating|review_count.
	// 205–208 là ca của detail (lát 1b.2): 205 đủ biến thể (category sâu 4 tầng,
	// description NULL, có rating); 206 không category; 207 đã xoá mà view còn
	// sống; 208 deleted=2 (không bảng nào có CHECK trên cột deleted).
	soDong(t, "products", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(shop_id::text, 12) || '|' || coalesce(right(category_id::text, 12), '-')
		       || '|' || status || '|' || deleted || '|' || (deleted_at IS NULL)
		       || '|' || (slug LIKE '%-' || right(id::text, 12))
		       || '|' || (description IS NULL) || '|' || coalesce(avg_rating::text, '-') || '|' || review_count
		FROM catalog.products WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000201|000000000104|000000000401|1|1|false|true|false|-|0",
			"000000000202|000000000104|000000000401|0|0|true|true|false|-|0",
			"000000000203|000000000104|000000000401|1|0|true|true|false|-|0",
			"000000000204|000000000104|000000000401|1|0|true|true|false|-|0",
			"000000000205|000000000104|000000000406|1|0|true|true|true|4.50|2",
			"000000000206|000000000104|-|1|0|true|true|false|-|0",
			"000000000207|000000000104|000000000401|1|1|false|true|false|-|0",
			"000000000208|000000000104|000000000401|1|2|false|true|false|-|0",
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

	// id|product|name|position: hai attribute của 205, một của 207.
	soDong(t, "product_attributes", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(product_id::text, 12) || '|' || name || '|' || "position"
		FROM catalog.product_attributes WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000501|000000000205|Size|0",
			"000000000502|000000000205|Màu sắc|1",
			"000000000503|000000000207|Size|0",
		})

	// id|attribute|value|position: hai value mỗi attribute của 205.
	soDong(t, "attribute_values", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(attribute_id::text, 12) || '|' || value || '|' || "position"
		FROM catalog.attribute_values WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000601|000000000501|M|0",
			"000000000602|000000000501|L|1",
			"000000000603|000000000502|Đỏ|0",
			"000000000604|000000000502|Xanh|1",
			"000000000605|000000000503|M|0",
		})

	// id|product|status|price|original_price|inventory: id/total/reserved/flash
	// (is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold).
	// 302 cố ý không có inventory; 304 giá có phần lẻ và inventory flash sale.
	soDong(t, "product_skus", cacDong(t, conn, `
		SELECT right(s.id::text, 12) || '|' || right(s.product_id::text, 12) || '|' || s.status
		       || '|' || s.price || '|' || s.original_price || '|'
		       || coalesce(right(i.id::text, 12) || '/' || i.total_stock || '/' || i.reserved_stock || '/' || i.is_flash_sale
		                   || '/' || i.flash_sale_stock || '/' || i.flash_sale_reserved || '/' || i.flash_sale_sold,
		                   'không inventory')
		FROM catalog.product_skus s LEFT JOIN catalog.inventories i ON i.sku_id = s.id
		WHERE s.id::text LIKE $1 || '%' ORDER BY s.id`, tienToSeedSP1B),
		[]string{
			"000000000301|000000000203|0|90000.0000|120000.0000|000000003011/100/0/false/0/0/0",
			"000000000302|000000000203|1|150000.0000|150000.0000|không inventory",
			"000000000303|000000000205|0|80000.0000|100000.0000|000000003031/50/0/false/0/0/0",
			"000000000304|000000000205|1|120000.5000|150000.0000|000000003041/40/5/true/10/2/3",
			"000000000305|000000000205|1|250000.0000|250000.0000|000000003051/7/0/false/0/0/0",
			"000000000306|000000000206|1|60000.0000|60000.0000|000000003061/20/0/false/0/0/0",
			"000000000307|000000000207|0|70000.0000|70000.0000|000000003071/5/0/false/0/0/0",
		})

	// jsonb của SKU 305, đúng chuỗi PG trả: key số nguyên "10000" DÀI hơn "Size"
	// nên jsonb (sắp theo độ dài rồi byte) để nó đứng SAU "Size", còn
	// JSON.parse của JS đẩy nó lên đầu — ca mà jsjson.Normalize phải làm đúng.
	// Số 1.0 giữ nguyên scale trong jsonb, JS in ra 1.
	soDong(t, "attributes của SKU 305",
		cacDong(t, conn, `SELECT attributes::text FROM catalog.product_skus WHERE id = $1::uuid`, tienToSeedSP1B+"000000000305"),
		[]string{`{"Size": "M", "10000": "x", "he_so": 1.0}`})

	// Luật thứ tự skus (KS1b mảng detail §4): Nest đọc product_skus KHÔNG
	// ORDER BY, thứ tự là của index (product_id, status, TID) hoặc của heap
	// (seq scan trên DB fixture nhỏ). Trong một sản phẩm seed, SKU status=0
	// mang id nhỏ hơn mọi SKU status=1 và chèn theo id tăng dần, nên ba thứ tự
	// trùng nhau: theo id, theo (status, ctid) và theo ctid.
	const skuTheoSanPham = `
		SELECT right(product_id::text, 12) || '|' || string_agg(right(id::text, 3) || ':' || status, ',' ORDER BY %s)
		FROM catalog.product_skus WHERE id::text LIKE $1 || '%%' GROUP BY product_id ORDER BY product_id`
	thuTuSKU := []string{
		"000000000203|301:0,302:1",
		"000000000205|303:0,304:1,305:1",
		"000000000206|306:1",
		"000000000207|307:0",
	}
	for _, thuTu := range []string{"id", "status, ctid", "ctid"} {
		soDong(t, "thứ tự SKU theo "+thuTu,
			cacDong(t, conn, fmt.Sprintf(skuTheoSanPham, thuTu), tienToSeedSP1B), thuTuSKU)
	}
	// Và chính câu của detail (WHERE product_id, không ORDER BY) ra thứ tự đó,
	// dù PG đi seq scan hay bị ép đi index (product_id, status).
	const skuCua205 = `SELECT right(id::text, 3) FROM catalog.product_skus WHERE product_id = $1::uuid`
	soDong(t, "SKU của 205, plan mặc định",
		cacDong(t, conn, skuCua205, tienToSeedSP1B+"000000000205"), []string{"303", "304", "305"})
	if _, err := conn.Exec(ctx, `SET enable_seqscan = off; SET enable_bitmapscan = off`); err != nil {
		t.Fatalf("tắt seqscan: %v", err)
	}
	plan := strings.Join(cacDong(t, conn,
		`EXPLAIN SELECT id FROM catalog.product_skus WHERE product_id = '`+tienToSeedSP1B+`000000000205'`), "\n")
	if !strings.Contains(plan, "Index Scan using product_skus_product_id_status_idx") {
		t.Errorf("tắt seqscan mà plan không đi index (product_id, status):\n%s", plan)
	}
	soDong(t, "SKU của 205, ép index scan",
		cacDong(t, conn, skuCua205, tienToSeedSP1B+"000000000205"), []string{"303", "304", "305"})
	if _, err := conn.Exec(ctx, `RESET enable_seqscan; RESET enable_bitmapscan`); err != nil {
		t.Fatalf("bật lại seqscan: %v", err)
	}

	// product_view VIẾT TAY, chỉ cho product deleted≠0 (rebuild của Nest lọc
	// p.deleted = 0 nên không bao giờ dựng; markDeleted chỉ UPDATE dòng đã có).
	// Mỗi cột = giá trị SQL rebuild của Nest tính trên chính dữ liệu seed của
	// product đó khi bỏ điều kiện deleted, trừ viewed_at (Nest dùng NOW()) và
	// cột deleted của 207 (view còn sống dù product đã xoá). 202–206 KHÔNG có
	// dòng view ở đây: `_rebuild-all` dựng.
	// id|name|status|deleted|shop|shop_name|category|min|max|total_stock|sku_count|
	// avg_rating|review_count|is_flash_sale|flash_price|flash_stock|slug|
	// description|thumbnail_url|sold_count|sku_attributes|category_path|
	// created_at|updated_at|viewed_at
	soDong(t, "product_view", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || name || '|' || status || '|' || deleted
		       || '|' || right(shop_id::text, 12) || '|' || shop_name || '|' || coalesce(right(category_id::text, 12), '-')
		       || '|' || coalesce(min_price::text, '-') || '|' || coalesce(max_price::text, '-')
		       || '|' || total_stock || '|' || sku_count || '|' || coalesce(avg_rating::text, '-') || '|' || review_count
		       || '|' || is_flash_sale || '|' || coalesce(flash_sale_price::text, '-') || '|' || coalesce(flash_sale_stock::text, '-')
		       || '|' || coalesce(slug, '-') || '|' || coalesce(description, '-') || '|' || coalesce(thumbnail_url, '-')
		       || '|' || sold_count || '|' || coalesce(sku_attributes::text, '-') || '|' || category_path::text
		       || '|' || created_at || '|' || updated_at || '|' || viewed_at
		FROM catalog.product_view WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000201|Seed 1b sản phẩm đã xoá|1|1|000000000104|Seed 1b Có Logo Store|000000000401|-|-|0|0|-|0|false|-|-" +
				"|seed-1b-san-pham-da-xoa-000000000201|Sản phẩm seed lát 1b: deleted=1.|https://picsum.photos/seed/5b1b-2011/600/600" +
				"|0|-|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:00:00.201|2026-09-19 09:30:00.201|2026-09-19 09:30:00.201",
			"000000000207|Seed 1b sản phẩm đã xoá còn view|1|0|000000000104|Seed 1b Có Logo Store|000000000401|-|-|0|0|-|0|false|-|-" +
				"|seed-1b-san-pham-da-xoa-con-view-000000000207|Sản phẩm seed lát 1b: product deleted=1, view còn sống.|-" +
				"|0|-|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:00:00.207|2026-09-19 09:30:00.207|2026-09-19 09:00:00.207",
			"000000000208|Seed 1b sản phẩm cờ xoá bằng 2|1|2|000000000104|Seed 1b Có Logo Store|000000000401|-|-|0|0|-|0|false|-|-" +
				"|seed-1b-san-pham-co-xoa-bang-2-000000000208|Sản phẩm seed lát 1b: deleted=2.|-" +
				"|0|-|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:00:00.208|2026-09-19 09:30:00.208|2026-09-19 09:30:00.208",
		})
	// search_vector là cột GENERATED: seed không chèn, PG tự tính.
	soDong(t, "search_vector của view viết tay",
		cacDong(t, conn, `SELECT count(*)::text FROM catalog.product_view WHERE search_vector IS NOT NULL`),
		[]string{"3"})
}

// Clean xoá hết dòng seed (kể cả product_view: ba dòng seed viết tay và dòng
// mà rebuild-all của Nest ở lát 1b.2 dựng cho sản phẩm seed), KHÔNG đụng dòng
// ngoài tiền tố, chạy lại được, và seed lại được sau khi clean.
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
		"catalog.product_attributes=0/0",
		"catalog.attribute_values=0/0",
		"catalog.product_skus=0/0",
		"catalog.inventories=0/0",
		"catalog.product_view=0/0",
	}
	soDong(t, "đếm sau clean", demSeed(t, conn), sach)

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
		"catalog.products=8/8",
		"catalog.product_images=4/4",
		"catalog.product_attributes=3/3",
		"catalog.attribute_values=5/5",
		"catalog.product_skus=7/7",
		"catalog.inventories=6/6",
		"catalog.product_view=3/3",
	})
}
