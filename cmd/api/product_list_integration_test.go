// cmd/api/product_list_integration_test.go
//
// Route GET /api/v1/products (listing, JWT) trên router THẬT (buildRouter) với
// Postgres THẬT (database trắng của test/testdb) và Redis THẬT — đi trọn chuỗi
// DecodeSegments → RoutePath → authn (JWT + session Redis) → RateLimit theo
// userId → handler (jsquery) → service → productview.FindAllCursor (SQL động).
// Skip khi -short, Fatal khi thiếu env.
//
// Dữ liệu tự chèn vào catalog.product_view của database trắng; token ký bằng
// test/testauth như test detail (phienTam, kyToken), không đăng nhập Nest.
// Phép so dãy id với câu Prisma nguyên văn nằm ở integration test của
// productview (Task 3); ở đây khoá phần của route: envelope và byte của item,
// cắt trang và nextCursor qua HTTP, query thành bộ lọc, 401 trước 400, rate
// limit.
package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// dongLS là một dòng product_view của dữ liệu listing. gia, giaMax, diem là
// chữ số như JSON phải in (Prisma.Decimal cắt số 0), "" ⇒ NULL; luc là
// created_at dạng toISOString (Postgres bỏ qua "Z" khi đọc vào TIMESTAMP).
type dongLS struct {
	n               int
	shop, cat       string // cat "" ⇒ NULL
	gia, giaMax     string
	diem            string
	soDanhGia       int
	flash           bool
	status, deleted int
	luc             string
}

const (
	lsShopA = "5b1e0000-0000-7000-8000-00000000a001"
	lsShopB = "5b1e0000-0000-7000-8000-00000000a002"
	lsCat   = "5b1e0000-0000-7000-8000-00000000c001"
)

func idLS(n int) string { return fmt.Sprintf("5b1e0000-0000-7000-8000-%012d", n) }

// dsLS: shop A có 5 dòng hiện (đủ 3 trang với limit=2 ở mọi sort) và dòng 5
// bị lọc (deleted = 2); shop B một dòng cùng category. Thứ tự trong shop A
// (ORDER BY của Prisma, không NULLS):
//
//	recent     1 2 3 4 7   (created_at DESC)
//	popular    3 1 7 2 4   (avg_rating DESC: NULL đầu, rồi review_count DESC, id DESC)
//	price_asc  1 7 4 2 3   (min_price ASC: NULL cuối)
//	price_desc 3 2 4 7 1   (min_price DESC: NULL đầu)
var dsLS = []dongLS{
	{1, lsShopA, lsCat, "100", "300", "", 0, false, 1, 0, "2026-09-20T10:00:05.500Z"},
	{2, lsShopA, lsCat, "250.5", "250.5", "4.5", 2, false, 1, 0, "2026-09-20T10:00:04.000Z"},
	{3, lsShopA, "", "", "", "", 0, false, 1, 0, "2026-09-20T10:00:03.250Z"},
	{4, lsShopA, lsCat, "180", "180", "3.68", 62, true, 1, 0, "2026-09-20T10:00:02.000Z"},
	{5, lsShopA, lsCat, "99.99", "99.99", "", 0, false, 1, 2, "2026-09-20T10:00:03.500Z"},
	{7, lsShopA, lsCat, "150", "150", "4.5", 5, false, 1, 0, "2026-09-20T10:00:01.000Z"},
	{6, lsShopB, lsCat, "120", "120", "", 0, false, 1, 0, "2026-09-20T10:00:00.000Z"},
}

func dongTheoMa(t *testing.T, n int) dongLS {
	t.Helper()
	for _, d := range dsLS {
		if d.n == n {
			return d
		}
	}
	t.Fatalf("không có dòng %d", n)
	return dongLS{}
}

// sqlHoacNull: literal SQL của chuỗi, "" ⇒ NULL.
func sqlHoacNull(s string) string {
	if s == "" {
		return "NULL"
	}
	return "'" + s + "'"
}

// jsonHoacNull: chuỗi JSON của s, "" ⇒ null.
func jsonHoacNull(s string) string {
	if s == "" {
		return "null"
	}
	return `"` + s + `"`
}

// itemLS là 25 key mà route phải in cho dòng d, đúng thứ tự ViewDTO. Cột
// không có trong dongLS là hằng của lệnh INSERT; sku_attributes vào ở thứ tự
// jsonb của Postgres ("Size" trước "10000") và ra theo thứ tự JS (key chỉ
// số mảng lên đầu).
func itemLS(d dongLS) string {
	return `{"id":"` + idLS(d.n) + `","name":"SP ` + fmt.Sprint(d.n) + `","status":` + fmt.Sprint(d.status) +
		`,"deleted":` + fmt.Sprint(d.deleted) + `,"shopId":"` + d.shop + `","shopName":"Shop LS",` +
		`"categoryId":` + jsonHoacNull(d.cat) + `,"minPrice":` + jsonHoacNull(d.gia) + `,"maxPrice":` + jsonHoacNull(d.giaMax) +
		`,"totalStock":10,"skuCount":1,"avgRating":` + jsonHoacNull(d.diem) + `,"reviewCount":` + fmt.Sprint(d.soDanhGia) +
		`,"isFlashSale":` + fmt.Sprint(d.flash) + `,"flashSalePrice":null,"flashSaleStock":null,` +
		`"slug":"sp-ls-` + fmt.Sprint(d.n) + `","description":null,"thumbnailUrl":null,"soldCount":0,` +
		`"skuAttributes":{"10000":["x"],"Size":["M"]},"categoryPath":[],` +
		`"createdAt":"` + d.luc + `","updatedAt":"` + d.luc + `","viewedAt":"` + d.luc + `"}`
}

// cursorLS: cursor Nest phát cho dòng d — base64url không padding của
// JSON.stringify({id, createdAt}) (shared/utils/cursor.ts), dựng độc lập với
// pagination.Encode.
func cursorLS(d dongLS) string {
	return base64.RawURLEncoding.EncodeToString([]byte(`{"id":"` + idLS(d.n) + `","createdAt":"` + d.luc + `"}`))
}

func TestRouter_ProductList_RouterThat(t *testing.T) {
	// depsRedisThat trước: Skip khi -short, Fatal khi thiếu env.
	d, rdb := depsRedisThat(t)
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	d.Pool = pool

	for _, r := range dsLS {
		q := `INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, min_price,
			max_price, total_stock, sku_count, avg_rating, review_count, is_flash_sale, slug, sku_attributes,
			created_at, updated_at, viewed_at)
			VALUES ('` + idLS(r.n) + `', 'SP ` + fmt.Sprint(r.n) + `', ` + fmt.Sprint(r.status) + `, ` + fmt.Sprint(r.deleted) +
			`, '` + r.shop + `', 'Shop LS', ` + sqlHoacNull(r.cat) + `, ` + sqlHoacNull(r.gia) + `, ` + sqlHoacNull(r.giaMax) +
			`, 10, 1, ` + sqlHoacNull(r.diem) + `, ` + fmt.Sprint(r.soDanhGia) + `, ` + fmt.Sprint(r.flash) +
			`, 'sp-ls-` + fmt.Sprint(r.n) + `', '{"Size": ["M"], "10000": ["x"]}', '` + r.luc + `', '` + r.luc + `', '` + r.luc + `')`
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", strings.Join(strings.Fields(q), " "), err)
		}
	}

	tok, sub := phienTam(t, rdb, d.Cfg.JWTSecret)
	bearer := "Bearer " + tok
	srv := httptest.NewServer(buildRouter(d))
	defer srv.Close()

	// Như test detail: goi nhận *testing.T của ca đang chạy; key rate limit
	// hẹn xoá trên t CHA vì phép kiểm ZCARD chạy sau mọi ca.
	tCha := t
	goi := func(t *testing.T, method, duong, auth string) (int, string) {
		t.Helper()
		u, err := url.Parse(duong)
		if err != nil {
			t.Fatal(err)
		}
		key := appredis.Keys.RateLimit(sub, u.EscapedPath())
		tCha.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })
		req, err := http.NewRequest(method, srv.URL+duong, nil)
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}
	// than200 là thân 200 cho dãy dòng ma; next "" ⇒ nextCursor null,
	// hasMore false.
	than200 := func(t *testing.T, ma []int, next string) string {
		t.Helper()
		items := make([]string, 0, len(ma))
		for _, n := range ma {
			items = append(items, itemLS(dongTheoMa(t, n)))
		}
		nc, con := "null", "false"
		if next != "" {
			nc, con = `"`+next+`"`, "true"
		}
		return `{"success":true,"data":{"items":[` + strings.Join(items, ",") + `],"nextCursor":` + nc +
			`,"hasMore":` + con + `},"msg":"Lấy danh sách sản phẩm thành công"}`
	}
	loi := func(msg string) string { return `{"success":false,"data":null,"msg":"` + msg + `"}` }
	dem := map[string]int64{} // số request qua authn theo path thô ⇒ ZCARD mong đợi

	// Bốn sort × trang 1, 2, cuối (limit=2, shop A): trang sau lấy nextCursor
	// THẬT của trang trước, như client; trang cuối 1 dòng ⇒ nextCursor null.
	for _, tc := range []struct {
		sort string
		thu  [3][]int
	}{
		{"recent", [3][]int{{1, 2}, {3, 4}, {7}}},
		{"popular", [3][]int{{3, 1}, {7, 2}, {4}}},
		{"price_asc", [3][]int{{1, 7}, {4, 2}, {3}}},
		{"price_desc", [3][]int{{3, 2}, {4, 7}, {1}}},
	} {
		t.Run("trang-"+tc.sort, func(t *testing.T) {
			cursor := ""
			for i, ma := range tc.thu {
				duong := "/api/v1/products?shopId=" + lsShopA + "&sort=" + tc.sort + "&limit=2"
				if cursor != "" {
					duong += "&cursor=" + cursor
				}
				next := ""
				if i < 2 {
					next = cursorLS(dongTheoMa(t, ma[len(ma)-1]))
				}
				code, than := goi(t, http.MethodGet, duong, bearer)
				dem["/api/v1/products"]++
				if want := than200(t, ma, next); code != 200 || than != want {
					t.Fatalf("trang %d: GET %s = %d %s\nmuốn 200 %s", i+1, duong, code, than, want)
				}
				cursor = next
			}
		})
	}

	c2, c5 := cursorLS(dongTheoMa(t, 2)), cursorLS(dongTheoMa(t, 5))
	cHoa := base64.RawURLEncoding.EncodeToString([]byte(`{"id":"` + strings.ToUpper(idLS(2)) + `","createdAt":"2026-09-20T10:00:04.000Z"}`))
	cRac := base64.RawURLEncoding.EncodeToString([]byte(`{"id":"abc","createdAt":"2026-09-20T10:00:04.000Z"}`))
	// msg của 401 "không tồn tại" lấy từ golden NestJS (cùng JwtAuthGuard toàn
	// cục với detail), không gõ tay.
	msg401, err := golden.Msg("products-detail-401-no-token")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ten, method, duong, auth string
		code                     int
		than                     string
	}{
		{"mac-dinh-recent-limit-20", http.MethodGet, "/api/v1/products", bearer, 200, than200(t, []int{1, 2, 3, 4, 7, 6}, "")},
		{"gach-cuoi", http.MethodGet, "/api/v1/products/?shopId=" + lsShopA + "&limit=1", bearer, 200, than200(t, []int{1}, cursorLS(dongTheoMa(t, 1)))},
		{"HEAD-than-rong", http.MethodHead, "/api/v1/products?limit=1", bearer, 200, ""},
		// Cursor là mỏ neo theo id: cursor của recent dùng cho price_asc.
		{"cursor-sort-khac", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&sort=price_asc&limit=2&cursor=" + c2, bearer, 200, than200(t, []int{3}, "")},
		// Dòng cursor bị lọc (deleted = 2): recent vẫn lấy nó làm mốc và
		// OFFSET 1 nuốt dòng 3; popular không thấy nó ⇒ [].
		{"cursor-bi-loc-recent", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&limit=2&cursor=" + c5, bearer, 200, than200(t, []int{4, 7}, "")},
		{"cursor-bi-loc-popular", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&sort=popular&limit=2&cursor=" + c5, bearer, 200, than200(t, nil, "")},
		{"cursor-HOA-recent", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&limit=2&cursor=" + cHoa, bearer, 200, than200(t, []int{3, 4}, cursorLS(dongTheoMa(t, 4)))},
		{"cursor-HOA-price_desc", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&sort=price_desc&limit=2&cursor=" + cHoa, bearer, 200, than200(t, nil, "")},
		{"cursor-rac-trang-1", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&limit=2&cursor=!!!", bearer, 200, than200(t, []int{1, 2}, cursorLS(dongTheoMa(t, 2)))},
		{"cursor-rong-trang-1", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&limit=2&cursor=", bearer, 200, than200(t, []int{1, 2}, cursorLS(dongTheoMa(t, 2)))},
		{"cursor-id-rac-500", http.MethodGet, "/api/v1/products?cursor=" + cRac, bearer, 500, loi("Internal server error")},
		// categoryId khớp category_id hoặc category_path (Nest 475ac71; dòng
		// test có category_path rỗng nên chỉ nhánh category_id), UUID chữ HOA
		// vẫn khớp; nil và max qua IsUUIDAll rồi không khớp dòng nào.
		{"category-HOA", http.MethodGet, "/api/v1/products?categoryId=" + strings.ToUpper(lsCat), bearer, 200, than200(t, []int{1, 2, 4, 7, 6}, "")},
		{"category-nil", http.MethodGet, "/api/v1/products?categoryId=00000000-0000-0000-0000-000000000000", bearer, 200, than200(t, nil, "")},
		{"shop-max", http.MethodGet, "/api/v1/products?shopId=ffffffff-ffff-ffff-ffff-ffffffffffff", bearer, 200, than200(t, nil, "")},
		{"shop-rong-bo-loc", http.MethodGet, "/api/v1/products?shopId=&categoryId=&limit=1", bearer, 200, than200(t, []int{1}, cursorLS(dongTheoMa(t, 1)))},
		// @ToBoolean() (Nest 475ac71): false ⇒ false và VẪN lọc; 1 ⇒ true;
		// isFlashSale= rỗng ⇒ 400.
		{"flash-rong-400", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&isFlashSale=", bearer, 400, loi("isFlashSale must be a boolean value")},
		{"flash-false", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&isFlashSale=false", bearer, 200, than200(t, []int{1, 2, 3, 7}, "")},
		{"flash-1", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&isFlashSale=1", bearer, 200, than200(t, []int{4}, "")},
		// minPrice/maxPrice so min_price, hai đầu bao gồm, loại NULL; dòng 1
		// có max_price 300 vẫn qua maxPrice=200.
		{"max-so-min-price", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&maxPrice=200", bearer, 200, than200(t, []int{1, 4, 7}, "")},
		{"khoang-gia-bao-gom", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&minPrice=150&maxPrice=250.5", bearer, 200, than200(t, []int{2, 4, 7}, "")},
		{"min-Infinity", http.MethodGet, "/api/v1/products?minPrice=Infinity", bearer, 200, than200(t, nil, "")},
		{"min-1e21", http.MethodGet, "/api/v1/products?minPrice=1e21", bearer, 200, than200(t, nil, "")},
		{"max-1e400", http.MethodGet, "/api/v1/products?shopId=" + lsShopA + "&maxPrice=1e400", bearer, 200, than200(t, []int{1, 2, 4, 7}, "")},
		{"400-limit", http.MethodGet, "/api/v1/products?limit=abc", bearer, 400, loi("Số records tối đa là 100")},
		{"400-thu-tu-field", http.MethodGet, "/api/v1/products?sort=x&categoryId=abc", bearer, 400, loi("categoryId phải là UUID hợp lệ")},
		{"400-whitelist", http.MethodGet, "/api/v1/products?q=ao&limit=abc", bearer, 400, loi("property q should not exist")},
		// 401 TRƯỚC 400: guard chạy trước ValidationPipe.
		{"401-khong-token-query-sai", http.MethodGet, "/api/v1/products?limit=abc", "", 401, loi(msg401)},
		{"401-token-rac-query-sai", http.MethodGet, "/api/v1/products?categoryId=abc", "Bearer rac", 401, loi("Token không hợp lệ")},
		{"401-phien-thu-hoi-query-sai", http.MethodGet, "/api/v1/products?sort=x",
			"Bearer " + kyToken(t, d.Cfg.JWTSecret, sub, "go-test-detail-khong-co-phien", time.Minute),
			401, loi("Phiên đăng nhập đã bị thu hồi")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			code, than := goi(t, tc.method, tc.duong, tc.auth)
			if tc.code != 401 {
				u, err := url.Parse(tc.duong)
				if err != nil {
					t.Fatal(err)
				}
				dem[u.EscapedPath()]++
			}
			if code != tc.code || !httpxtest.Khop(than, tc.than) {
				t.Errorf("%s %s = %d %s\nmuốn %d %s", tc.method, tc.duong, code, than, tc.code, tc.than)
			}
		})
	}

	// Rate limit của route JWT: subject là userId, key theo path THÔ; GET +
	// HEAD chung key, query không vào key, "/" cuối là key riêng; request 400
	// và 500 đã qua guard nên có ZADD, 401 thì không.
	if dem["/api/v1/products/"] != 1 {
		t.Fatalf("bảng ca phải có đúng 1 request qua authn ở /api/v1/products/, có %d", dem["/api/v1/products/"])
	}
	for duong, want := range dem {
		got, err := rdb.ZCard(ctx, appredis.Keys.RateLimit(sub, duong)).Result()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("ZCARD rate_limit:<userId>:%s = %d, muốn %d", duong, got, want)
		}
	}
}
