package integration

// Seed dữ liệu biên của lát 1b và 1c (spec SP1 §11.1, §12.1; S17, S26):
// scripts/seed-sp1b.sql và scripts/seed-sp1b-clean.sql chạy trên database
// TRẮNG dựng từ db/schema.sql (test/testdb). Script là SQL thuần (không
// meta-command của psql), nên pgx Exec không tham số chạy được nguyên file
// bằng simple protocol, dừng ở lỗi đầu tiên như `psql -v ON_ERROR_STOP=1`.
//
// Bảng id là HỢP ĐỒNG của các task route (breadcrumb, shops/:id, images,
// descendants, detail của lát 1b.2 và reviews của lát 1c.1): golden, fixture
// WHERE và trafficgen trỏ thẳng vào các id này, nên test so từng dòng thay vì
// chỉ đếm.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"os"
	"slices"
	"strconv"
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
// review_votes và review_reports KHÔNG có khoá ngoại nào: dòng của chúng thuộc
// seed khi review_id trỏ vào review seed (clean xoá theo cột này, như CASCADE).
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
	{"catalog.product_reviews", "id"},
	{"catalog.review_votes", "review_id"},
	{"catalog.review_reports", "review_id"},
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
	"iam.users=12/12",
	"catalog.shops=4/4",
	"catalog.categories=6/6",
	"catalog.category_closures=13/13",
	"catalog.products=9/9",
	"catalog.product_images=5/5",
	"catalog.product_attributes=3/3",
	"catalog.attribute_values=5/5",
	"catalog.product_skus=8/8",
	"catalog.inventories=7/7",
	"catalog.product_view=3/3",
	"catalog.product_reviews=70/70",
	"catalog.review_votes=33/33",
	"catalog.review_reports=0/0",
}

// Chạy seed HAI lần trên DB trắng: lần 2 không lỗi, không thêm dòng, và không
// sửa dòng đã có (ON CONFLICT DO NOTHING, spec §11.1 "chỉ thêm dòng"). Rồi
// kiểm từng ca biên trong bảng id của hợp đồng 1b.1, 1b.2 và phần không phải
// review của 1c.1 (review: TestSeedSP1B_Review_DuCaBien).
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

	// Mỗi shop một owner riêng (unique shops_owner_id_key). 0005–0012 là
	// người mua của lát 1c (tác giả review, người vote). Không user nào đăng
	// nhập được: password không phải hash bcrypt, nên bcrypt.compare của Nest
	// luôn trả false.
	soDong(t, "users", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || email || '|' || role || '|' || status || '|' || deleted
		       || '|' || (password LIKE '$2%')
		FROM iam.users WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000001|seed-sp1b-seller@flashsale.test|SELLER|1|0|false",
			"000000000002|seed-sp1b-seller-101@flashsale.test|SELLER|1|0|false",
			"000000000003|seed-sp1b-seller-102@flashsale.test|SELLER|1|0|false",
			"000000000004|seed-sp1b-seller-103@flashsale.test|SELLER|1|0|false",
			"000000000005|seed-sp1c-nguoi-mua-05@flashsale.test|USER|1|0|false",
			"000000000006|seed-sp1c-nguoi-mua-06@flashsale.test|USER|1|0|false",
			"000000000007|seed-sp1c-nguoi-mua-07@flashsale.test|USER|1|0|false",
			"000000000008|seed-sp1c-nguoi-mua-08@flashsale.test|USER|1|0|false",
			"000000000009|seed-sp1c-nguoi-mua-09@flashsale.test|USER|1|0|false",
			"000000000010|seed-sp1c-nguoi-mua-10@flashsale.test|USER|1|0|false",
			"000000000011|seed-sp1c-nguoi-mua-11@flashsale.test|USER|1|0|false",
			"000000000012|seed-sp1c-nguoi-mua-12@flashsale.test|USER|1|0|false",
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
	// sống; 208 deleted=2 (không bảng nào có CHECK trên cột deleted). 209 là
	// sản phẩm nhiều đánh giá của lát 1c (điểm: TestSeedSP1B_DiemTongHop_KhopNest).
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
			"000000000209|000000000104|000000000401|1|0|true|true|false|3.68|62",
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
			"000000002091|000000000209|0|true|false",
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
			"000000000308|000000000209|1|99000.0000|129000.0000|000000003081/100/0/false/0/0/0",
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
		"000000000209|308:1",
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

// reviewHien209: đúng WHERE của route reviews khi không filter (spec §12.A):
// review PUBLISHED, chưa xoá mềm, của sản phẩm 209.
const reviewHien209 = `FROM catalog.product_reviews
		WHERE product_id = '5b1b0000-0000-7000-8000-000000000209' AND status = 'PUBLISHED' AND deleted_at IS NULL`

// Ca biên của route reviews (spec §12.1, §12.A; hợp đồng 1c.1 §2 "Seed").
// Mã = 4 chữ số cuối của id. Golden, trafficgen và test của module reviews
// trỏ thẳng vào các mã này, nên test khoá cả thứ tự của 4 sort.
func TestSeedSP1B_Review_DuCaBien(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	chayScriptSeed(t, conn, seedSP1BPath)

	// sản phẩm|status|chưa xoá mềm?|rating|các mã. 209: 60 PUBLISHED sống
	// (5★×24, 4★×15, 3★×9, 2★×6, 1★×6), 2 FLAGGED, 2 HIDDEN, 1 REMOVED đã
	// xoá, 1 PUBLISHED đã xoá. 205: 2 PUBLISHED, 1 HIDDEN, 1 REMOVED đã xoá.
	soDong(t, "phân bố review", cacDong(t, conn, `
		SELECT right(product_id::text, 3) || '|' || status || '|' || (deleted_at IS NULL) || '|' || rating
		       || '|' || string_agg(right(id::text, 4), ',' ORDER BY id)
		FROM catalog.product_reviews WHERE id::text LIKE $1 || '%'
		GROUP BY product_id, status, deleted_at IS NULL, rating ORDER BY 1`, tienToSeedSP1B),
		[]string{
			"205|HIDDEN|true|2|7103",
			"205|PUBLISHED|true|4|7101",
			"205|PUBLISHED|true|5|7102",
			"205|REMOVED|false|1|7104",
			"209|FLAGGED|true|1|7061",
			"209|FLAGGED|true|2|7062",
			"209|HIDDEN|true|3|7063",
			"209|HIDDEN|true|5|7064",
			"209|PUBLISHED|false|4|7066",
			"209|PUBLISHED|true|1|7006,7016,7026,7036,7046,7056",
			"209|PUBLISHED|true|2|7009,7019,7029,7039,7049,7059",
			"209|PUBLISHED|true|3|7004,7012,7018,7024,7032,7038,7044,7052,7058",
			"209|PUBLISHED|true|4|7002,7007,7011,7015,7020,7022,7027,7031,7035,7040,7042,7047,7051,7055,7060",
			"209|PUBLISHED|true|5|7001,7003,7005,7008,7010,7013,7014,7017,7021,7023,7025,7028,7030,7033,7034," +
				"7037,7041,7043,7045,7048,7050,7053,7054,7057",
			"209|REMOVED|false|1|7065",
		})

	// Thứ tự của 4 sort (sortAllowlist của spec §12.A), mỗi dòng 10 vị trí.
	// recent: nhóm trùng created_at 7039…7007 ở vị trí 18–22 (biên trang 1/2
	// của limit 20 rơi giữa nhóm), nhóm 7054, 7046, 7038 ở 39–41 (biên trang
	// 2/3); 60 dòng nên trang 3 đầy mà nextCursor null.
	for _, s := range []struct{ ten, orderBy, muon string }{
		{"recent", "created_at DESC, id DESC", "" +
			"7053,7045,7037,7029,7021,7013,7005,7058,7050,7042," +
			"7034,7026,7018,7010,7002,7055,7047,7039,7031,7023," +
			"7015,7007,7060,7052,7044,7036,7028,7020,7012,7004," +
			"7057,7049,7041,7033,7025,7017,7009,7001,7054,7046," +
			"7038,7030,7022,7014,7006,7059,7051,7043,7035,7027," +
			"7019,7011,7003,7056,7048,7040,7032,7024,7016,7008"},
		{"helpful", "helpful_count DESC, created_at DESC, id DESC", "" +
			"7001,7050,7010,7054,7046,7038,7053,7045,7037,7029," +
			"7021,7013,7005,7058,7042,7034,7026,7018,7002,7055," +
			"7047,7039,7031,7023,7015,7007,7060,7052,7044,7036," +
			"7028,7020,7012,7004,7057,7049,7041,7033,7025,7017," +
			"7009,7030,7022,7014,7006,7059,7051,7043,7035,7027," +
			"7019,7011,7003,7056,7048,7040,7032,7024,7016,7008"},
		{"highest", "rating DESC, created_at DESC, id DESC", "" +
			"7053,7045,7037,7021,7013,7005,7050,7034,7010,7023," +
			"7028,7057,7041,7033,7025,7017,7001,7054,7030,7014," +
			"7043,7003,7048,7008,7042,7002,7055,7047,7031,7015," +
			"7007,7060,7020,7022,7051,7035,7027,7011,7040,7058," +
			"7018,7052,7044,7012,7004,7038,7032,7024,7029,7039," +
			"7049,7009,7059,7019,7026,7036,7046,7006,7056,7016"},
		{"lowest", "rating ASC, created_at DESC, id DESC", "" +
			"7026,7036,7046,7006,7056,7016,7029,7039,7049,7009," +
			"7059,7019,7058,7018,7052,7044,7012,7004,7038,7032," +
			"7024,7042,7002,7055,7047,7031,7015,7007,7060,7020," +
			"7022,7051,7035,7027,7011,7040,7053,7045,7037,7021," +
			"7013,7005,7050,7034,7010,7023,7028,7057,7041,7033," +
			"7025,7017,7001,7054,7030,7014,7043,7003,7048,7008"},
	} {
		soDong(t, "thứ tự "+s.ten, cacDong(t, conn,
			`SELECT coalesce(string_agg(right(id::text, 4), ',' ORDER BY `+s.orderBy+`), '') `+reviewHien209), []string{s.muon})
	}

	// Hai nhóm trùng thời điểm tới mili giây. Nhóm 14:30:00.007 có ba review
	// 4★ trùng cả (rating, created_at); nhóm 11:20:00.038 trùng cả
	// (helpful_count = 3, created_at). HIDDEN 7064 cũng mang 14:30:00.007 (id
	// lớn hơn cả nhóm): cursor trỏ vào nó rơi đúng vào nhóm trùng.
	soDong(t, "nhóm trùng created_at", cacDong(t, conn, `
		SELECT created_at || '|' || string_agg(right(id::text, 4), ',' ORDER BY id DESC) `+reviewHien209+`
		GROUP BY created_at HAVING count(*) > 1 ORDER BY created_at DESC`),
		[]string{"2026-09-20 14:30:00.007|7039,7031,7023,7015,7007", "2026-09-20 11:20:00.038|7054,7046,7038"})
	soDong(t, "nhóm trùng (rating, created_at)", cacDong(t, conn, `
		SELECT rating || '|' || created_at || '|' || string_agg(right(id::text, 4), ',' ORDER BY id DESC) `+reviewHien209+`
		GROUP BY rating, created_at HAVING count(*) > 1 ORDER BY rating DESC, created_at DESC`),
		[]string{"4|2026-09-20 14:30:00.007|7031,7015,7007"})
	soDong(t, "nhóm trùng (helpful_count, created_at)", cacDong(t, conn, `
		SELECT helpful_count || '|' || created_at || '|' || string_agg(right(id::text, 4), ',' ORDER BY id DESC) `+reviewHien209+`
		AND helpful_count > 0 GROUP BY helpful_count, created_at HAVING count(*) > 1`),
		[]string{"3|2026-09-20 11:20:00.038|7054,7046,7038"})
	soDong(t, "mọi review mang 14:30:00.007", cacDong(t, conn, `
		SELECT coalesce(string_agg(right(id::text, 4), ',' ORDER BY id DESC), '') FROM catalog.product_reviews
		WHERE id::text LIKE $1 || '%' AND created_at = '2026-09-20 14:30:00.007'`, tienToSeedSP1B),
		[]string{"7064,7039,7031,7023,7015,7007"})

	// helpful_count khác 0 (còn lại 0): 12, 7, 3, và 2 của 7101 bên 205.
	soDong(t, "helpful_count", cacDong(t, conn, `
		SELECT helpful_count || '|' || string_agg(right(id::text, 4), ',' ORDER BY id)
		FROM catalog.product_reviews WHERE id::text LIKE $1 || '%' AND helpful_count > 0
		GROUP BY helpful_count ORDER BY helpful_count DESC`, tienToSeedSP1B),
		[]string{"12|7001", "7|7050", "3|7010,7038,7046,7054", "2|7101"})

	// Media: mã|kiểu jsonb|số ảnh|có video. Còn lại images [] và không video.
	soDong(t, "media", cacDong(t, conn, `
		SELECT right(id::text, 4) || '|' || jsonb_typeof(images) || '|'
		       || CASE WHEN jsonb_typeof(images) = 'array' THEN jsonb_array_length(images)::text ELSE '-' END
		       || '|' || (video_url IS NOT NULL)
		FROM catalog.product_reviews
		WHERE id::text LIKE $1 || '%' AND (images <> '[]'::jsonb OR video_url IS NOT NULL) ORDER BY id`, tienToSeedSP1B),
		[]string{
			"7002|array|0|true",
			"7012|array|1|false",
			"7020|array|9|false",
			"7023|array|1|false",
			"7027|null|-|false",
			"7033|array|2|true",
			"7044|array|3|false",
			"7057|array|1|false",
			"7101|array|2|false",
			"7102|array|0|true",
		})
	soDong(t, "images và video_url của 7033", cacDong(t, conn, `
		SELECT images::text || '|' || video_url FROM catalog.product_reviews WHERE id = $1::uuid`, tienToSeedSP1B+"000000007033"),
		[]string{`["https://picsum.photos/seed/5b1b-7033-1/600/600", "https://picsum.photos/seed/5b1b-7033-2/600/600"]` +
			`|https://seed-1c.flashsale.test/video/5b1b-7033.mp4`})
	// Quirk hasMedia (spec §12.A): predicate của Prisma tính jsonb null (7027)
	// là CÓ media, dù item trả images [].
	soDong(t, "hasMedia theo predicate Prisma", cacDong(t, conn, `
		SELECT coalesce(string_agg(right(id::text, 4), ',' ORDER BY created_at DESC, id DESC), '') `+reviewHien209+`
		AND (video_url IS NOT NULL OR NOT images::jsonb = '[]'::jsonb)`),
		[]string{"7002,7023,7044,7020,7012,7057,7033,7027"})

	// Phản hồi của shop: seller_reply và seller_reply_at luôn đi cùng nhau.
	// to_char giữ đủ 3 chữ số mili giây (text mặc định của PG bỏ số 0 cuối:
	// .020 → .02).
	soDong(t, "seller_reply", cacDong(t, conn, `
		SELECT right(id::text, 4) || '|' || seller_reply || '|' || to_char(seller_reply_at, 'YYYY-MM-DD HH24:MI:SS.MS')
		FROM catalog.product_reviews WHERE id::text LIKE $1 || '%' AND seller_reply IS NOT NULL ORDER BY id`, tienToSeedSP1B),
		[]string{
			"7001|Shop cảm ơn bạn (7001).|2026-09-21 08:05:00.001",
			"7005|Shop cảm ơn bạn (7005).|2026-09-21 08:10:00.005",
			"7015|Shop cảm ơn bạn (7015).|2026-09-21 08:15:00.015",
			"7020|Shop cảm ơn bạn (7020).|2026-09-21 08:20:00.020",
			"7029|Shop cảm ơn bạn (7029).|2026-09-21 08:25:00.029",
			"7036|Shop cảm ơn bạn (7036).|2026-09-21 08:30:00.036",
			"7048|Shop cảm ơn bạn (7048).|2026-09-21 08:35:00.048",
			"7058|Shop cảm ơn bạn (7058).|2026-09-21 08:40:00.058",
			"7101|Shop cảm ơn bạn (7101).|2026-09-21 08:45:00.101",
		})

	// Sửa (edited_at có ⇔ edit_count > 0), is_verified = false, comment NULL /
	// rỗng / có emoji ngoài BMP, CJK, <b> và &, profanity_hits của FLAGGED.
	for _, c := range []struct{ ten, dieuKien string }{
		{"lệch edited_at/edit_count", "(edited_at IS NULL) <> (edit_count = 0)"},
		{"lệch seller_reply/seller_reply_at", "(seller_reply IS NULL) <> (seller_reply_at IS NULL)"},
	} {
		soDong(t, c.ten, cacDong(t, conn, `SELECT count(*)::text FROM catalog.product_reviews
			WHERE id::text LIKE $1 || '%' AND `+c.dieuKien, tienToSeedSP1B), []string{"0"})
	}
	soDong(t, "đã sửa", cacDong(t, conn, `
		SELECT right(id::text, 4) || '|' || edit_count || '|' || edited_at
		FROM catalog.product_reviews WHERE id::text LIKE $1 || '%' AND edited_at IS NOT NULL ORDER BY id`, tienToSeedSP1B),
		[]string{"7011|1|2026-09-20 11:30:00.011", "7042|3|2026-09-20 19:30:00.042"})
	for _, c := range []struct{ ten, dieuKien, muon string }{
		{"is_verified = false", "NOT is_verified", "7016,7053"},
		{"comment NULL", "comment IS NULL", "7004,7018,7025,7037,7049"},
		{"comment rỗng", "comment = ''", "7032"},
		{"profanity_hits", "profanity_hits IS NOT NULL", "7061,7062"},
	} {
		soDong(t, c.ten, cacDong(t, conn, `SELECT coalesce(string_agg(right(id::text, 4), ',' ORDER BY id), '')
			FROM catalog.product_reviews WHERE id::text LIKE $1 || '%' AND `+c.dieuKien, tienToSeedSP1B), []string{c.muon})
	}
	soDong(t, "comment của 7013",
		cacDong(t, conn, `SELECT comment FROM catalog.product_reviews WHERE id = $1::uuid`, tienToSeedSP1B+"000000007013"),
		[]string{"Hàng tốt 👍 — giao nhanh, 好评! <b>5 sao</b> & sẽ mua lại (7013)."})
	soDong(t, "profanity_hits của 7061",
		cacDong(t, conn, `SELECT profanity_hits::text FROM catalog.product_reviews WHERE id = $1::uuid`, tienToSeedSP1B+"000000007061"),
		[]string{`{"hits": [{"word": "seed-tu-cam", "severity": "heavy"}], "score": 3}`})

	// Luật mili giây: mọi mốc thời gian của review mang 3 chữ số cuối của mã,
	// trừ thành viên của hai nhóm trùng (lấy thời điểm của mã nhỏ nhất nhóm)
	// và HIDDEN 7064 (mang thời điểm của nhóm 14:30:00.007).
	soDong(t, "lệch luật mili giây", cacDong(t, conn, `
		SELECT coalesce(string_agg(right(id::text, 4), ',' ORDER BY id), '') FROM catalog.product_reviews
		WHERE id::text LIKE $1 || '%' AND (to_char(created_at, 'MS') <> right(id::text, 3)
		      OR to_char(seller_reply_at, 'MS') <> right(id::text, 3) OR to_char(edited_at, 'MS') <> right(id::text, 3)
		      OR to_char(deleted_at, 'MS') <> right(id::text, 3))`, tienToSeedSP1B),
		[]string{"7015,7023,7031,7039,7046,7054,7064"})

	// Cột suy từ mã: order_item_id = mã + 1000, order_id = mã + 2000 (id giả,
	// FK mềm), user = 0005 + (mã − 1) mod 8, shop 104. Mẫu ở đầu, giữa vòng
	// user và bên 205; rồi soát cả bảng.
	soDong(t, "cột suy từ mã", cacDong(t, conn, `
		SELECT right(id::text, 4) || '|' || right(order_item_id::text, 12) || '|' || right(order_id::text, 12)
		       || '|' || right(user_id::text, 12) || '|' || right(shop_id::text, 12)
		FROM catalog.product_reviews WHERE right(id::text, 4) IN ('7001', '7008', '7009', '7101') AND id::text LIKE $1 || '%'
		ORDER BY id`, tienToSeedSP1B),
		[]string{
			"7001|000000008001|000000009001|000000000005|000000000104",
			"7008|000000008008|000000009008|000000000012|000000000104",
			"7009|000000008009|000000009009|000000000005|000000000104",
			"7101|000000008101|000000009101|000000000009|000000000104",
		})
	soDong(t, "tác giả không phải user seed", cacDong(t, conn, `
		SELECT count(*)::text FROM catalog.product_reviews r
		WHERE r.id::text LIKE $1 || '%' AND NOT EXISTS (SELECT 1 FROM iam.users u WHERE u.id = r.user_id)`, tienToSeedSP1B),
		[]string{"0"})

	// review_votes: số dòng của mỗi review đúng bằng helpful_count (Nest đếm
	// lại từ bảng này mỗi lần vote); người vote là user seed; tự vote chỉ ở
	// 7001 (12 vote, cần đủ 12 user seed); mili giây = 3 chữ số cuối mã vote;
	// vote sau khi review được tạo.
	soDong(t, "số vote mỗi review", cacDong(t, conn, `
		SELECT right(review_id::text, 4) || ':' || count(*) FROM catalog.review_votes
		WHERE id::text LIKE $1 || '%' GROUP BY review_id ORDER BY review_id`, tienToSeedSP1B),
		[]string{"7001:12", "7010:3", "7038:3", "7046:3", "7050:7", "7054:3", "7101:2"})
	soDong(t, "helpful_count lệch số vote", cacDong(t, conn, `
		SELECT right(r.id::text, 4) || '|' || r.helpful_count || '|' || count(v.id)
		FROM catalog.product_reviews r LEFT JOIN catalog.review_votes v ON v.review_id = r.id
		WHERE r.id::text LIKE $1 || '%' GROUP BY r.id, r.helpful_count HAVING r.helpful_count <> count(v.id)`, tienToSeedSP1B),
		nil)
	soDong(t, "vote sai luật", cacDong(t, conn, `
		SELECT count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM iam.users u WHERE u.id = v.user_id)) || '|'
		       || count(*) FILTER (WHERE to_char(v.created_at, 'MS') <> right(v.id::text, 3)) || '|'
		       || count(*) FILTER (WHERE v.created_at <= r.created_at) || '|'
		       || coalesce(string_agg(right(r.id::text, 4), ',') FILTER (WHERE v.user_id = r.user_id), '-')
		FROM catalog.review_votes v JOIN catalog.product_reviews r ON r.id = v.review_id
		WHERE v.id::text LIKE $1 || '%'`, tienToSeedSP1B),
		[]string{"0|0|0|7001"})

	// updated_at = lần ghi cuối của dòng: max(created_at, edited_at,
	// seller_reply_at, deleted_at, vote cuối — @updatedAt của Prisma). Chỉ
	// review HIDDEN lệch: lúc kiểm duyệt không lưu ở cột nào khác.
	soDong(t, "updated_at không phải lần ghi cuối", cacDong(t, conn, `
		SELECT coalesce(string_agg(right(r.id::text, 4) || ':' || r.status, ',' ORDER BY r.id), '')
		FROM catalog.product_reviews r
		WHERE r.id::text LIKE $1 || '%' AND r.updated_at <> greatest(r.created_at, r.edited_at, r.seller_reply_at, r.deleted_at,
		      (SELECT max(v.created_at) FROM catalog.review_votes v WHERE v.review_id = r.id))`, tienToSeedSP1B),
		[]string{"7063:HIDDEN,7064:HIDDEN,7103:HIDDEN"})
}

// toFixed2JS: Number.prototype.toFixed(2) của JS cho số hữu hạn 0 ≤ x < 1e21
// (ECMA-262 §21.1.3.3): làm tròn GIÁ TRỊ NHỊ PHÂN CHÍNH XÁC của x tới 2 chữ
// số, hoà thì lấy số lớn hơn. strconv.FormatFloat hoà thì về số chẵn, lệch ở
// số biểu diễn đúng như 1.125 (JS "1.13", FormatFloat "1.12").
func toFixed2JS(x float64) string {
	v := new(big.Float).SetPrec(256).SetFloat64(x)
	v.Mul(v, big.NewFloat(100)) // 256 bit: nhân, cộng đều chính xác
	v.Add(v, big.NewFloat(0.5))
	n, _ := v.Int(nil) // x ≥ 0: cắt phần lẻ = làm tròn xuống
	s := fmt.Sprintf("%03d", n)
	return s[:len(s)-2] + "." + s[len(s)-2:]
}

// Giá trị kỳ vọng lấy từ Node thật (v24.15.0): `x.toFixed(2)`. Chạy cả ở -short.
func TestToFixed2JS_KhopNode(t *testing.T) {
	for _, c := range []struct {
		x    float64
		muon string
	}{
		{228.0 / 62, "3.68"}, {9.0 / 2, "4.50"}, {1.125, "1.13"}, {0.125, "0.13"}, {2.675, "2.67"},
		{1.005, "1.00"}, {5, "5.00"}, {0.005, "0.01"}, {1.115, "1.11"}, {4.345, "4.34"},
	} {
		if got := toFixed2JS(c.x); got != c.muon {
			t.Errorf("toFixed2JS(%v) = %q, muốn %q", c.x, got, c.muon)
		}
	}
	// Vì sao không dùng strconv: hoà về số chẵn.
	if got := strconv.FormatFloat(1.125, 'f', 2, 64); got != "1.12" {
		t.Errorf("FormatFloat(1.125) = %q: giả định của toFixed2JS đã đổi", got)
	}
}

// diemNest tính lại điểm tổng hợp của một sản phẩm đúng như
// ReviewAggregationService.rebuild() của Nest (review-aggregation.service.ts):
// review PUBLISHED + FLAGGED còn deleted_at NULL; star_distribution đủ 5 key
// "1".."5" (ZERO_DIST); avg = tổng sao / số dòng (double) rồi toFixed(2).
// Không dòng nào thì avg NULL (in "-"), count 0.
func diemNest(t *testing.T, conn *pgx.Conn, sanPham string) (string, int, map[string]int) {
	t.Helper()
	sao := cacDong(t, conn, `SELECT rating::text FROM catalog.product_reviews
		WHERE product_id = $1::uuid AND deleted_at IS NULL AND status IN ('PUBLISHED', 'FLAGGED')`, sanPham)
	dist := map[string]int{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0}
	tong := 0
	for _, s := range sao {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatalf("rating %q: %v", s, err)
		}
		dist[s]++
		tong += n
	}
	if len(sao) == 0 {
		return "-", 0, dist
	}
	return toFixed2JS(float64(tong) / float64(len(sao))), len(sao), dist
}

// Điểm tổng hợp GHI SẴN của 209 và 205 (seed không chạy consumer nào của
// Nest) phải đúng bằng thứ aggregator của Nest tính lại từ review seed, và
// đúng giá trị của hợp đồng. rating_updated_at của 209 = updated_at = lúc của
// sự kiện cuối cùng làm đổi điểm (tạo, sửa, kiểm duyệt hay xoá một review).
func TestSeedSP1B_DiemTongHop_KhopNest(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	chayScriptSeed(t, conn, seedSP1BPath)

	for _, c := range []struct{ ma, muon string }{
		{"000000000209", `3.68|62|{"1": 7, "2": 7, "3": 9, "4": 15, "5": 24}`},
		{"000000000205", `4.50|2|{"1": 0, "2": 0, "3": 0, "4": 1, "5": 1}`},
	} {
		dong := cacDong(t, conn, `SELECT coalesce(avg_rating::text, '-') || '|' || review_count || '|' || star_distribution::text
			FROM catalog.products WHERE id = $1::uuid`, tienToSeedSP1B+c.ma)
		soDong(t, "điểm của "+c.ma, dong, []string{c.muon})
		if len(dong) != 1 {
			continue
		}
		phan := strings.SplitN(dong[0], "|", 3)
		var distDB map[string]int
		if err := json.Unmarshal([]byte(phan[2]), &distDB); err != nil {
			t.Fatalf("star_distribution của %s: %v", c.ma, err)
		}
		avg, n, dist := diemNest(t, conn, tienToSeedSP1B+c.ma)
		if avg != phan[0] || strconv.Itoa(n) != phan[1] || !maps.Equal(dist, distDB) {
			t.Errorf("%s: products ghi %s, aggregator của Nest tính %s|%d|%v", c.ma, dong[0], avg, n, dist)
		}
	}

	soDong(t, "rating_updated_at của 209", cacDong(t, conn, `
		SELECT (p.rating_updated_at = p.updated_at AND p.rating_updated_at = (
		          SELECT max(greatest(r.created_at, r.edited_at, r.deleted_at,
		                              CASE WHEN r.status IN ('HIDDEN', 'REMOVED') THEN r.updated_at END))
		          FROM catalog.product_reviews r WHERE r.product_id = p.id)) || '|' || p.rating_updated_at
		FROM catalog.products p WHERE p.id = $1::uuid`, tienToSeedSP1B+"000000000209"),
		[]string{"true|2026-09-21 11:30:00.065"})
}

// Clean xoá hết dòng seed (kể cả product_view: ba dòng seed viết tay và dòng
// mà rebuild của Nest dựng cho sản phẩm seed), KHÔNG đụng dòng ngoài tiền tố,
// chạy lại được, và seed lại được sau khi clean. Riêng review_votes và
// review_reports (không có khoá ngoại nào): clean xoá theo review_id như một
// CASCADE, nên vote/report của người ngoài seed trên review seed cũng đi theo,
// còn vote/report trên review khác thì giữ.
func TestSeedSP1B_Clean_XoaDungTienTo(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()

	chayScriptSeed(t, conn, seedSP1BPath)
	// Dữ liệu "thật" ngoài tiền tố: một category gốc kèm closure, một dòng
	// product_view cho sản phẩm seed như rebuild sẽ tạo, và mỗi bảng vote /
	// report hai dòng id thật: một trên review seed 7001 (như người dùng bấm
	// trên FE), một trên review khác.
	if _, err := conn.Exec(ctx, `
		INSERT INTO catalog.categories (id, name, slug, level, "position", updated_at)
		VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', 'Điện tử', 'dien-tu', 0, 0, '2026-06-08 15:43:43.445');
		INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
		VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-70d7-77b2-9815-aee09d13ccde', 0);
		INSERT INTO catalog.product_view (id, name, status, shop_id, shop_name, created_at, updated_at)
		VALUES ('5b1b0000-0000-7000-8000-000000000204', 'x', 1, '5b1b0000-0000-7000-8000-000000000104', 'x',
		        '2026-09-19 09:00:00', '2026-09-19 09:00:00');
		INSERT INTO catalog.review_votes (id, review_id, user_id) VALUES
		  ('019ea7e7-0000-7000-8000-0000000000a1', '5b1b0000-0000-7000-8000-000000007001', '019ea7e7-0000-7000-8000-0000000000f1'),
		  ('019ea7e7-0000-7000-8000-0000000000a2', '019ea7e7-0000-7000-8000-0000000000e1', '019ea7e7-0000-7000-8000-0000000000f1');
		INSERT INTO catalog.review_reports (id, review_id, reporter_id, reason) VALUES
		  ('019ea7e7-0000-7000-8000-0000000000b1', '5b1b0000-0000-7000-8000-000000007001', '019ea7e7-0000-7000-8000-0000000000f1', 'SPAM'),
		  ('019ea7e7-0000-7000-8000-0000000000b2', '019ea7e7-0000-7000-8000-0000000000e1', '019ea7e7-0000-7000-8000-0000000000f1', 'SPAM')`); err != nil {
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
		"catalog.product_reviews=0/0",
		"catalog.review_votes=0/1",
		"catalog.review_reports=0/1",
	}
	soDong(t, "đếm sau clean", demSeed(t, conn), sach)

	// Clean lần 2 trên DB đã sạch: không lỗi, không đổi gì.
	chayScriptSeed(t, conn, seedSP1BCleanPath)
	soDong(t, "đếm sau clean lần 2", demSeed(t, conn), sach)

	// Seed lại sau clean: đủ dòng như lần đầu (cộng category, vote và report
	// ngoài seed còn giữ).
	chayScriptSeed(t, conn, seedSP1BPath)
	soDong(t, "đếm khi seed lại", demSeed(t, conn), []string{
		"iam.users=12/12",
		"catalog.shops=4/4",
		"catalog.categories=6/7",
		"catalog.category_closures=13/14",
		"catalog.products=9/9",
		"catalog.product_images=5/5",
		"catalog.product_attributes=3/3",
		"catalog.attribute_values=5/5",
		"catalog.product_skus=8/8",
		"catalog.inventories=7/7",
		"catalog.product_view=3/3",
		"catalog.product_reviews=70/70",
		"catalog.review_votes=33/34",
		"catalog.review_reports=0/1",
	})
}
