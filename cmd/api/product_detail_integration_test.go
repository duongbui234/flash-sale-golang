// cmd/api/product_detail_integration_test.go
//
// Route GET /api/v1/products/{idOrSlug} trên router THẬT (buildRouter) với
// Postgres THẬT (database trắng của test/testdb) và Redis THẬT — đi trọn chuỗi
// DecodeSegments → RoutePath → DecodePathParams → authn (JWT + session Redis)
// → RateLimit theo userId → handler → productview + 5 query. Skip khi -short,
// Fatal khi thiếu env.
//
// Token: KHÔNG đăng nhập vào NestJS. test/testauth (Task 3) ký HS256 bằng
// JWT_SECRET của môi trường test, đúng thứ tự key payload của Nest, và SET
// session:<sid> đúng dạng Nest ghi. sid mang tiền tố "go-test-detail-" (không
// phải UUID ⇒ không trùng sid thật), sub là UUID ngẫu nhiên; mọi key được xoá
// khi test xong.
package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// kyToken ký access token như AuthService của Nest phát (testauth.MintAccess:
// HS256 {sub, role, sid, tokenType: "access", iat, exp}), role USER.
func kyToken(t *testing.T, secret, sub, sid string, ttl time.Duration) string {
	t.Helper()
	tok, err := testauth.MintAccess(secret, sub, "USER", sid, clock.NowUTC(), ttl)
	if err != nil {
		t.Fatalf("ký access token thử: %v", err)
	}
	return tok
}

// phienTam tạo một người dùng ảo đã đăng nhập, cùng cách với taoPhienGolden của
// replay golden: testauth.SeedSession SET session:<sid> (TTL 5 phút) đúng dạng
// Nest ghi, rồi ký token 5 phút. Trả token TRẦN — ca kiểm tự dựng header
// Authorization (Bearer <tok>, Bearer <tok> thua, Bearer␠␠<tok>) — cùng userId.
// Key phiên được xoá khi test xong; key rate limit do goi() hẹn xoá theo path.
func phienTam(t *testing.T, rdb *goredis.Client, secret string) (tok, sub string) {
	t.Helper()
	sub = uuid.NewString()
	sid := "go-test-detail-" + uuid.NewString()
	if err := testauth.SeedSession(context.Background(), rdb, sid, sub, "USER", clock.NowUTC(), 5*time.Minute); err != nil {
		t.Fatalf("SET phiên tạm %s: %v", sid, err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), appredis.Keys.Session(sid)).Err() })
	return kyToken(t, secret, sub, sid, 5*time.Minute), sub
}

func TestRouter_ProductDetail_RouterThat(t *testing.T) {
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

	const (
		sp   = "019ea7e7-736c-753f-a134-600cdf4d7387"
		slug = "ao-thun-nam-600cdf4d7387"
		shop = "019ea7e7-6e96-719b-8d0f-c4849ec277db"
		chu  = "019ea7e7-59e9-75c4-bf78-42b546c055f6"
		attr = "019ea7e7-9000-7000-8000-000000000001"
		val  = "019ea7e7-9000-7000-8000-000000000002"
		sku  = "019ea7e7-9000-7000-8000-000000000003"
		inv  = "019ea7e7-9000-7000-8000-000000000004"
	)
	for _, q := range []string{
		`INSERT INTO iam.users (id, email, password, updated_at) VALUES ('` + chu + `', 'chu@detail.test', '!khong-dang-nhap', '2026-09-19 09:00:00')`,
		`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ('` + shop + `', '` + chu + `', 'Shop detail', '2026-09-19 09:00:00')`,
		`INSERT INTO catalog.products (id, shop_id, name, slug, updated_at) VALUES ('` + sp + `', '` + shop + `', 'Áo <b>&</b> thun', '` + slug + `', '2026-09-19 09:00:00')`,
		`INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES ('` + attr + `', '` + sp + `', 'Size', 0)`,
		`INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES ('` + val + `', '` + attr + `', 'M', 0)`,
		`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status, sold_count)
			VALUES ('` + sku + `', '` + sp + `', 'RT-1', 199000.0000, 250000.5000, '{"Size": "M", "10000": "x", "he_so": 1.0}', 1, 3)`,
		`INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, created_at, updated_at)
			VALUES ('` + inv + `', '` + sku + `', 20, 1, '2026-09-19 09:00:00', '2026-09-19 09:00:01.5')`,
		`INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, min_price, max_price, total_stock,
			sku_count, slug, sku_attributes, created_at, updated_at, viewed_at)
			VALUES ('` + sp + `', 'Áo <b>&</b> thun', 1, 0, '` + shop + `', 'Shop detail', 199000.0000, 199000.0000, 19, 1,
			'` + slug + `', '{"Size": ["M"], "10000": ["x"]}', '2026-09-19 09:00:00', '2026-09-19 09:00:00', '2026-09-19 09:00:02.6')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", strings.Join(strings.Fields(q), " "), err)
		}
	}

	tok, sub := phienTam(t, rdb, d.Cfg.JWTSecret)
	bearer := "Bearer " + tok
	srv := httptest.NewServer(buildRouter(d))
	defer srv.Close()

	// goi và zcard nhận *testing.T của CHÍNH ca đang chạy: gọi t.Fatal của
	// test cha bên trong subtest là FailNow ở sai goroutine — testing chỉ ghi
	// nhận lỗi rồi để subtest chạy tiếp, báo cáo lộn xộn (T7(a)).
	//
	// Riêng t.Cleanup xoá key rate limit vẫn hẹn trên t CHA (tCha): key phải
	// sống tới phép kiểm ZCARD ở cuối test, sau khi mọi subtest đã xong.
	tCha := t

	// goi gửi request thật (HEAD chỉ bị net/http bỏ thân khi qua server thật)
	// và hẹn xoá key rate limit của (sub, path thô).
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
	zcard := func(t *testing.T, duong string) int64 {
		t.Helper()
		n, err := rdb.ZCard(ctx, appredis.Keys.RateLimit(sub, duong)).Result()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Thân trên dây: json.Marshal của httpx escape <, >, & (ID-009); parse ra
	// thì bằng Nest. jsonb đã qua jsjson: PG in key NGẮN trước nên
	// sku_attributes vào ở dạng `{"Size": …, "10000": …}`; JS đẩy key chỉ số
	// mảng lên đầu ⇒ "10000" đầu tiên, và 1.0 thành 1. Key "10" thì PG
	// tự in trước "Size" nên không khoá được việc đi qua jsjson.Normalize.
	const than200 = `{"success":true,"data":{"id":"` + sp + `","name":"Áo \u003cb\u003e\u0026\u003c/b\u003e thun","status":1,"deleted":0,` +
		`"shopId":"` + shop + `","shopName":"Shop detail","categoryId":null,"minPrice":"199000","maxPrice":"199000",` +
		`"totalStock":19,"skuCount":1,"avgRating":null,"reviewCount":0,"isFlashSale":false,"flashSalePrice":null,` +
		`"flashSaleStock":null,"slug":"` + slug + `","description":null,"thumbnailUrl":null,"soldCount":0,` +
		`"skuAttributes":{"10000":["x"],"Size":["M"]},"categoryPath":[],"createdAt":"2026-09-19T09:00:00.000Z",` +
		`"updatedAt":"2026-09-19T09:00:00.000Z","viewedAt":"2026-09-19T09:00:02.600Z",` +
		`"attributes":[{"id":"` + attr + `","productId":"` + sp + `","name":"Size","position":0,` +
		`"values":[{"id":"` + val + `","attributeId":"` + attr + `","value":"M","position":0}]}],` +
		`"skus":[{"id":"` + sku + `","productId":"` + sp + `","sku":"RT-1","price":"199000","originalPrice":"250000.5",` +
		`"currencyCode":"VND","attributes":{"10000":"x","Size":"M","he_so":1},"status":1,"soldCount":3,` +
		`"inventory":{"id":"` + inv + `","skuId":"` + sku + `","totalStock":20,"reservedStock":1,"isFlashSale":false,` +
		`"flashSaleStock":0,"flashSaleReserved":0,"flashSaleSold":0,"createdAt":"2026-09-19T09:00:00.000Z",` +
		`"updatedAt":"2026-09-19T09:00:01.500Z"}}]},"msg":"Lấy thông tin sản phẩm thành công"}`
	const than404 = `{"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"}`

	// msg của 401 "không tồn tại" lấy từ golden NestJS, không gõ tay.
	msgKhongTonTai, err := golden.Msg("products-detail-401-no-token")
	if err != nil {
		t.Fatal(err)
	}
	msgJSON, err := json.Marshal(msgKhongTonTai)
	if err != nil {
		t.Fatal(err)
	}
	than401KhongTonTai := `{"success":false,"data":null,"msg":` + string(msgJSON) + `}`

	for _, tc := range []struct {
		ten, method, duong, auth string
		code                     int
		than                     string
	}{
		{"200-id", http.MethodGet, "/api/v1/products/" + sp, bearer, 200, than200},
		{"200-id-HOA", http.MethodGet, "/api/v1/products/" + strings.ToUpper(sp), bearer, 200, than200},
		{"200-slug", http.MethodGet, "/api/v1/products/" + slug, bearer, 200, than200},
		{"200-gach-cuoi", http.MethodGet, "/api/v1/products/" + sp + "/", bearer, 200, than200},
		{"200-query-la", http.MethodGet, "/api/v1/products/" + sp + "?x=1", bearer, 200, than200},
		{"200-HEAD-than-rong", http.MethodHead, "/api/v1/products/" + sp, bearer, 200, ""},
		// bearerToken theo split(' ') của Nest (Task 1) trên router thật: phần thừa
		// sau token bị bỏ qua ⇒ như có token.
		{"200-bearer-thua", http.MethodGet, "/api/v1/products/" + sp, bearer + " thua", 200, than200},
		{"404-uuid-la", http.MethodGet, "/api/v1/products/00000000-0000-0000-0000-000000000000", bearer, 404, than404},
		{"404-slug-HOA", http.MethodGet, "/api/v1/products/" + strings.ToUpper(slug), bearer, 404, than404},
		{"404-ngoac-nhon-di-nhanh-slug", http.MethodGet, "/api/v1/products/%7B" + sp + "%7D", bearer, 404, than404},
		{"404-hex32-di-nhanh-slug", http.MethodGet, "/api/v1/products/" + strings.ReplaceAll(sp, "-", ""), bearer, 404, than404},
		{"500-NUL", http.MethodGet, "/api/v1/products/%00", bearer, 500, `{"success":false,"data":null,"msg":"Internal server error"}`},
		{"400-FF-co-token", http.MethodGet, "/api/v1/products/%FF", bearer, 400, `{"success":false,"data":null,"msg":"Failed to decode param '%FF'"}`},
		{"401-khong-token", http.MethodGet, "/api/v1/products/" + slug + "-khong-token", "", 401, than401KhongTonTai},
		{"401-token-rac", http.MethodGet, "/api/v1/products/" + slug + "-khong-token", "Bearer rac", 401, `{"success":false,"data":null,"msg":"Token không hợp lệ"}`},
		// Chỉ có scheme: split(' ') cho mảng một phần tử ⇒ token là undefined
		// bên Nest ⇒ "Token không tồn tại", không phải "không hợp lệ" (T7(c)).
		{"401-chi-co-scheme", http.MethodGet, "/api/v1/products/" + slug + "-khong-token", "Bearer", 401, than401KhongTonTai},
		// Hai dấu cách ⇒ split(' ') cho token rỗng ⇒ "không tồn tại", dù token hợp lệ
		// (bản SP0 trả "không hợp lệ").
		{"401-hai-dau-cach", http.MethodGet, "/api/v1/products/" + slug + "-khong-token", "Bearer  " + tok, 401, than401KhongTonTai},
		{"401-phien-da-thu-hoi", http.MethodGet, "/api/v1/products/" + slug + "-khong-token",
			"Bearer " + kyToken(t, d.Cfg.JWTSecret, sub, "go-test-detail-khong-co-phien", time.Minute),
			401, `{"success":false,"data":null,"msg":"Phiên đăng nhập đã bị thu hồi"}`},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			code, than := goi(t, tc.method, tc.duong, tc.auth)
			if code != tc.code || than != tc.than {
				t.Errorf("%s %s = %d %s\nmuốn %d %s", tc.method, tc.duong, code, than, tc.code, tc.than)
			}
		})
	}

	// Rate limit của route JWT: subject là userId, key theo path THÔ (KS1b mảng
	// detail §4 ý 9, §5). GET + HEAD chung key; query không vào key; "/" cuối
	// là key riêng; request 400 và 401 không ZADD.
	for duong, want := range map[string]int64{
		"/api/v1/products/" + sp:                    4, // 200-id, 200-query-la, HEAD, bearer-thua
		"/api/v1/products/" + sp + "/":              1,
		"/api/v1/products/" + slug:                  1,
		"/api/v1/products/%00":                      1, // guard đã chạy rồi handler mới 500
		"/api/v1/products/%FF":                      0,
		"/api/v1/products/" + slug + "-khong-token": 0,
	} {
		if got := zcard(t, duong); got != want {
			t.Errorf("ZCARD rate_limit:<userId>:%s = %d, muốn %d", duong, got, want)
		}
	}
}
