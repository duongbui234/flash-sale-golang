// cmd/api/router_test.go
//
// Hai luật cấp router của ADR-004 §3 ý 5, chạy trong `go test ./... -short`
// (không cần DB/Redis/RabbitMQ/ES):
//
//	(a) chi.Walk phải thấy MỌI rule mode shadow/go trong routes.yaml —
//	    shadowproxy đẩy traffic sang Go theo routes.yaml, route Go thiếu
//	    nghĩa là client (go) hoặc differ (shadow) nhận 404.
//	(b) mọi route chi.Walk thấy, trừ publicRoutes, phải trả 401 "Token không
//	    tồn tại" (msg của JwtAuthGuard khi thiếu token) khi thiếu token — Go
//	    gắn authn theo kiểu OPT-IN (authn.Verifier.Middleware), ngược với
//	    NestJS (JwtAuthGuard là APP_GUARD toàn cục, opt-out bằng @Public()),
//	    nên quên gắn ở Go là lộ route. Test này là cơ chế tự động mà comment ở
//	    internal/platform/authn/middleware.go nói là còn thiếu. Chiều ngược lại
//	    (spec §7.4): route TRONG publicRoutes gọi không token thì KHÔNG được ra
//	    401 đó — bọc nhầm authn quanh route @Public() là đổi hợp đồng HTTP. So
//	    cả msg, không chỉ status: route public có 401 của riêng nó (refresh
//	    không cookie: "Không có refresh token", spec SP2 §5.4), và route không
//	    public tự trả 401 mà không qua authn vẫn phải bị bắt.
//
// Mỗi luật có một test trên router THẬT và một test "bắt được" trên input
// TỔNG HỢP: hiện routes.yaml chỉ có "* → nest" và mọi route Go đều public,
// nên test trên router thật đang xanh một cách rỗng — test tổng hợp chứng
// minh luật có răng.
//
// Thêm (c): router THẬT trả đúng response mà golden NestJS ghi lại, cho các
// route phục vụ được không cần hạ tầng — khoá "PR bố cục không đổi HTTP"
// ngay trong CI job unit (test/contract cũng so golden nhưng cần một server
// Go đang chạy, CI không dựng).
//
// Luật CSRF (c), (d) của spec SP2 §3.4 (route ghi phải qua CSRF; danh sách
// miễn của Go ⊆ của Nest) ở csrf_router_test.go — hai chữ cái theo spec SP2,
// khác mục (c), (d) của file này.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// routesYAML là routes.yaml THẬT ở gốc repo — đúng file shadowproxy nạp.
// Biến, vì TestCatRealtime_BaCongVanXanh chạy lại ba cổng trên bản đã cắt.
var routesYAML = "../../routes.yaml"

// publicRoutes: route Go được phép KHÔNG gắn authn, khoá theo "METHOD
// pattern" đúng như chi.Walk in ra. Mỗi dòng PHẢI có bằng chứng @Public()
// bên NestJS (backend/src/...). Mục nào không còn route tương ứng làm test
// đỏ (stalePublic) — danh sách này không được thành giấy phép cho route
// tương lai trùng tên.
var publicRoutes = map[string]string{
	"GET /api/v1/feature-flags/bootstrap": "modules/feature-flags/feature-flags.controller.ts @Public() bootstrap",
	"GET /api/v1/health/live":             "health/health.controller.ts:34 @Public() live()",
	"GET /api/v1/health/ready":            "health/health.controller.ts:48 @Public() ready()",
	"GET /api/v1/health":                  "health/health.controller.ts:81 @Public() legacy()",
	"GET /api/v1/metrics":                 "observability/metrics.controller.ts:22 @Public() — Prometheus scraper không có JWT",

	"GET /api/v1/categories/tree":                 "modules/category/category.controller.ts:19-25 @Get('tree') @Public() getTree()",
	"GET /api/v1/categories/{id}/breadcrumb":      "modules/category/category.controller.ts:35-41 @Get(':id/breadcrumb') @Public() getBreadcrumb()",
	"GET /api/v1/shops/{id}":                      "modules/shop/shop.controller.ts:107-113 @Get(':id') @Public() getPublicShop()",
	"GET /api/v1/products/{productId}/images":     "modules/product-image/product-image.controller.ts:25-37 @Controller('products/:productId/images') @Get() @Public() list()",
	"GET /api/v1/categories/{id}/descendants":     "modules/category/category.controller.ts:27-33 @Get(':id/descendants') @Public() getDescendants()",
	"GET /api/v1/flash-sale/campaigns":            "modules/flash-sale/campaign/flash-sale-campaign.controller.ts @Get() @Public() list()",
	"GET /api/v1/flash-sale/campaigns/{idOrSlug}": "modules/flash-sale/campaign/flash-sale-campaign.controller.ts @Get(':idOrSlug') @Public() detail()",
	"GET /api/v1/products/{productId}/reviews":    "modules/review/controllers/review.controller.ts:114-127 @Controller({ path: 'products' }) @Get(':productId/reviews') @Public() listByProduct()",

	"GET /api/v1/search":         "modules/search/controllers/search.controller.ts:38-39 @Controller('search') @Public() CẤP LỚP; :47-55 @Get() @TokenBucket({ name: 'search' }) doSearch()",
	"GET /api/v1/search/suggest": "modules/search/controllers/search.controller.ts:38-39 @Controller('search') @Public() CẤP LỚP; :57-62 @Get('suggest') @TokenBucket({ name: 'suggest' }) doSuggest()",
	"GET /api/v1/search/popular": "modules/search/controllers/search.controller.ts:38-39 @Controller('search') @Public() CẤP LỚP; :64-69 @Get('popular') @TokenBucket({ name: 'popular' }) getPopular()",

	"GET /api/v1/webhooks/vnpay/ipn":    "modules/payment/webhooks/vnpay-webhook.controller.ts:19-24 @Public() @Get('ipn') @RateLimit({ max: 100, windowMs: 1_000 }) handleIPN()",
	"POST /api/v1/webhooks/momo/ipn":    "modules/payment/webhooks/momo-webhook.controller.ts:23-28 @Public() @CsrfExempt() @Post('ipn') @RateLimit({ max: 100, windowMs: 1_000 }) handleIpn()",
	"POST /api/v1/webhooks/mock/ipn":    "modules/payment/webhooks/mock-webhook.controller.ts:18-23 @Public() @CsrfExempt() @Post('ipn') handleIPN(); chỉ ngoài production",
	"GET /api/v1/webhooks/vnpay/return": "modules/payment/webhooks/vnpay-webhook.controller.ts:46-51 @Public() @SkipResponseTransform() @Get('return') @RateLimit({ max: 30, windowMs: 1_000 }) handleReturn()",

	"POST /api/v1/auth/refresh":  "modules/auth/auth.controller.ts:76-93 @Post('refresh') @Public() @CsrfExempt() @RateLimit({ max: 20, windowMs: 60_000 }) refreshTokens()",
	"POST /api/v1/auth/login":    "modules/auth/auth.controller.ts:60-74 @Post('login') @Public() @CsrfExempt() @RateLimit({ max: 5, windowMs: 60_000 }) @TokenBucket({ name: 'login' }) login()",
	"POST /api/v1/auth/register": "modules/auth/auth.controller.ts:45-58 @Post('register') @Public() @CsrfExempt() @RateLimit({ max: 10, windowMs: 60_000 }) register()",
}

// msgThieuTokenNest: 401 của JwtAuthGuard khi request không có Bearer
// (jwt-auth.guard.ts:42; authn.Verifier.Middleware). Luật (b) nhận diện authn
// bằng đúng chuỗi này.
const msgThieuTokenNest = "Token không tồn tại"

// sampleParamValues: giá trị thử lần lượt cho mỗi path param khi dựng path
// mẫu. Giá trị được chấp nhận khi chi route path mẫu về ĐÚNG pattern đang
// kiểm (Find), nên param có regex ({id:[0-9]+}) vẫn dựng được.
var sampleParamValues = []string{"1", "00000000-0000-4000-8000-000000000001", "x"}

// testDeps dựng routerDeps KHÔNG có hạ tầng thật: Pool/Redis/MQ/ES = nil.
// Hợp lệ vì Mount chỉ đăng ký route (không chạm dependency), và handler chỉ
// chạm dependency khi được gọi. Test nào gọi handler cần hạ tầng (vd
// TestRouter_RoutePublicKhongTra401 gọi tree) thì nhận 500 do Recover bắt
// panic trên Pool nil, và phải chấp nhận điều đó có chủ ý.
//
// RateLimitMax/RateLimitWindowMS = mặc định của config.Load (100, 60000):
// health và /metrics đi qua Limiter, nên test nào gắn Redis THẬT hay Redis
// chết (fail-open, ZCARD = 0) vào deps này phải thấy ngưỡng thật — với 0,
// "0 >= 0" là 429 cho mọi request.
//
// Lát 2b (spec SP2 §12.1 M1, M7, M11): ThrottlerLoginRate/Cap = mặc định của
// Joi (0.083, 5) — bucket login rate 0 làm Lua chia cho 0 và PEXPIRE lỗi ⇒
// TokenBucket 500; BcryptRounds 4 (chỉ test, dưới min 10 của Joi có chủ đích:
// băm nhanh); DummyBcrypt = dummyBcryptThu() (auth.New panic khi rỗng).
//
// Lát 2c (spec SP2 §13.1 M4): Quyen = moiCheckerGia() (checker_gia_test.go):
// bước guard.Perm tra bảng quyền của snapshot shared-types, không cần Redis
// hay Postgres. Test integration cần rbac.Module thật thì đặt Quyen = nil
// (buildMux dùng rbac.Module khi nil).
func testDeps() routerDeps {
	return routerDeps{
		Cfg: &config.Config{FeatureFlagsPubSubChannel: "ks3b-router-test", Env: "test", FrontendURL: "http://localhost:3000",
			RateLimitMax: 100, RateLimitWindowMS: 60000,
			ThrottlerLoginRate: 0.083, ThrottlerLoginCap: 5, ThrottlerCheckoutRate: 0.166, ThrottlerCheckoutCap: 10, BcryptRounds: 4},
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Drain:       lifecycle.NewDrainTracker(),
		Obs:         obs.New(),
		Readiness:   lifecycle.NewReadiness(),
		DummyBcrypt: dummyBcryptThu(),
		Quyen:       moiCheckerGia(),
	}
}

// bcrypt2bThu: bcrypt cost 4 của pw bằng golang.org/x/crypto/bcrypt trực tiếp
// (cmd/api không gọi được bamMatKhau của iam/auth), chữ phụ "2a" đổi thành
// "2b" như bcrypt của Node. Chỉ cho test; lỗi ⇒ panic.
func bcrypt2bThu(pw string) string {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), 4)
	if err != nil {
		panic(err)
	}
	b[2] = 'b'
	return string(b)
}

var (
	onceDummyBcryptThu   sync.Once
	giaTriDummyBcryptThu string
)

// dummyBcryptThu: hash dummy của routerDeps.DummyBcrypt cho test — hợp lệ như
// auth.SinhDummy (60 ký tự, chữ phụ 2b) nhưng cost 4, của 32 byte ngẫu nhiên
// dạng hex; sinh một lần mỗi tiến trình test. Không ghi vào repo, không in.
func dummyBcryptThu() string {
	onceDummyBcryptThu.Do(func() { giaTriDummyBcryptThu = bcrypt2bThu(authn.Hex32NgauNhien()) })
	return giaTriDummyBcryptThu
}

// voiObsMoi: bản sao của d với Obs mới. Dựng router lần hai (buildMux rồi
// buildRouter) trên cùng Obs thì module đăng ký metric trùng và panic
// (TestRouter_Metrics_BreakerVaSearchLucDung).
func voiObsMoi(d routerDeps) routerDeps {
	d.Obs = obs.New()
	return d
}

type walkedRoute struct{ method, pattern string }

func (w walkedRoute) key() string { return w.method + " " + w.pattern }

// walkRoutes gom mọi (method, pattern) chi.Walk thấy, sắp xếp ổn định
// (Walk duyệt map method nên thứ tự tự nhiên không cố định).
func walkRoutes(t *testing.T, routes chi.Routes) []walkedRoute {
	t.Helper()
	var out []walkedRoute
	err := chi.Walk(routes, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		out = append(out, walkedRoute{method, pattern})
		return nil
	})
	if err != nil {
		t.Fatalf("chi.Walk: %v", err)
	}
	slices.SortFunc(out, func(a, b walkedRoute) int { return strings.Compare(a.key(), b.key()) })
	return out
}

// shapeOf chuẩn hoá một PATTERN về "hình dạng" để so rule routes.yaml với
// pattern chi: bỏ "/" hai đầu rồi tách segment — pattern của rule được Trim
// như parseRules (strings.Trim(path, "/")); path REQUEST thì proxy tách khác
// (proxy.Table.Match), nhưng ở đây chỉ so pattern với pattern — và mọi
// segment trọn vẹn dạng {…} (proxy: {id}; chi: {id} hay {id:regex}) thành
// "{}", vì tên param hai bên không cần trùng.
//
// Hệ quả CÓ CHỦ Ý: "/x" và "/x/" cùng hình dạng (proxy coi là một). Việc chi
// có thật sự phục vụ cả hai dạng là điều kiện P5 (spec, trailing slash) —
// ngoài phạm vi luật này.
func shapeOf(path string) string {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	for i, s := range segs {
		if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
			segs[i] = "{}"
		}
	}
	return strings.Join(segs, "/")
}

// ngoaiChi là các rule mà Go phục vụ ngoài router chi (handlerAPI): chi.Walk không thấy, không
// có golden kèm fixture và không có trong nest-route-guards.json. Ba cổng đọc routes.yaml bỏ
// qua đúng các rule này; bằng chứng thay thế là TestHandlerAPI_* và TestKichBanSocket.
var ngoaiChi = []string{"GET /socket.io/"}

// uncoveredRules trả mỗi rule mode shadow/go mà router KHÔNG có route cùng
// method và cùng hình dạng path (shapeOf). So khớp CHẶT: placeholder chỉ
// khớp placeholder — rule "GET /x/{id}" không được coi là phủ bởi route
// literal "GET /x/live", vì proxy sẽ đẩy mọi /x/<bất kỳ> sang Go.
//
// "*" ở mode go là tắt Nest (SP6 lát 4): router phải có đủ mọi route của Nest
// (nest, test/contract/testdata/nest-route-guards.json), thiếu route nào là một
// vi phạm. Nhờ vậy lần đổi "*" chỉ xanh khi không còn route nào chỉ Nest có.
func uncoveredRules(rules []proxy.Rule, walked []walkedRoute, nest []mucNest) []string {
	have := make(map[string]bool, len(walked))
	for _, w := range walked {
		have[w.method+" "+shapeOf(w.pattern)] = true
	}
	var bad []string
	for _, r := range rules {
		if r.Mode == proxy.ModeNest || slices.Contains(ngoaiChi, r.Match) {
			continue // Go không cần có route này
		}
		if r.Match == "*" {
			for _, m := range nest {
				if !have[khoaHinh(m.Method, patternChiNest(m.Path))] {
					bad = append(bad, fmt.Sprintf("rule \"*\" mode %s: Nest có %s %s mà router Go chưa có", r.Mode, m.Method, m.Path))
				}
			}
			continue
		}
		if !have[r.Method+" "+shapeOf(r.Path)] {
			bad = append(bad, fmt.Sprintf(
				"rule %q mode %s: router Go KHÔNG có route %s %s — shadowproxy sẽ đẩy traffic sang Go và nhận 404",
				r.Match, r.Mode, r.Method, r.Path))
		}
	}
	return bad
}

// fillParams thay mỗi path param chi — {tên} hoặc {tên:regex}, regex có thể
// chứa {n} lồng nhau — bằng v, và "*" catch-all cuối pattern bằng v.
func fillParams(pattern, v string) string {
	var b strings.Builder
	depth := 0
	for _, c := range pattern {
		switch {
		case c == '{':
			if depth == 0 {
				b.WriteString(v)
			}
			depth++
		case c == '}' && depth > 0:
			depth--
		case depth > 0:
			// bỏ tên/regex của param
		default:
			b.WriteRune(c)
		}
	}
	s := b.String()
	if strings.HasSuffix(s, "*") {
		s = strings.TrimSuffix(s, "*") + v
	}
	return s
}

// samplePath dựng path cụ thể cho pattern: thử lần lượt sampleParamValues,
// nhận giá trị đầu tiên mà chi route về ĐÚNG pattern này. Không giá trị nào
// khớp → false, và caller báo đỏ (không im lặng bỏ qua route).
func samplePath(routes chi.Routes, method, pattern string) (string, bool) {
	for _, v := range sampleParamValues {
		p := fillParams(pattern, v)
		if routes.Find(chi.NewRouteContext(), method, p) == pattern {
			return p, true
		}
	}
	return "", false
}

// routesWithoutAuthn gọi từng route KHÔNG thuộc public (không token, path
// param điền giá trị mẫu) qua h và trả các route không ra 401
// msgThieuTokenNest. routes là cây chi mà walked lấy từ đó (dùng để dựng path
// mẫu); h là handler nhận request.
func routesWithoutAuthn(walked []walkedRoute, routes chi.Routes, h http.Handler, public map[string]string) []string {
	var bad []string
	for _, w := range walked {
		if _, ok := public[w.key()]; ok {
			continue
		}
		path, ok := samplePath(routes, w.method, w.pattern)
		if !ok {
			bad = append(bad, fmt.Sprintf(
				"%s: không dựng được path mẫu khớp đúng pattern này (đã thử %q) — thêm giá trị vào sampleParamValues",
				w.key(), sampleParamValues))
			continue
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(w.method, path, nil))
		if got := msgEnvelope(rec.Body.Bytes()); rec.Code != http.StatusUnauthorized || got != msgThieuTokenNest {
			bad = append(bad, fmt.Sprintf(
				"%s (gọi %s %s không token): status %d msg %q, muốn 401 %q — route không public phải gắn authn.Verifier.Middleware(), hoặc thêm vào publicRoutes kèm bằng chứng @Public() bên NestJS",
				w.key(), w.method, path, rec.Code, got, msgThieuTokenNest))
		}
	}
	return bad
}

// publicRoutesBi401 là nửa còn lại của luật (b) (spec §7.4): gọi từng route
// THUỘC public (không token, path param điền giá trị mẫu) qua h và trả các
// route ra 401 msgThieuTokenNest — route @Public() bên Nest mà Go bọc nhầm
// authn. status ghi status nhận được của mỗi route public (để test log).
//
// Không đòi 2xx: test chạy -short không có hạ tầng, nên route cần Postgres
// (tree) chạm Pool nil, panic, Recover trả 500. Điều luật này khoá là "không
// phải 401 của authn" — mọi status khác (kể cả 5xx do thiếu hạ tầng, 503 khi
// chưa sẵn sàng, 429) và 401 của chính route (refresh không cookie: "Không có
// refresh token") đều chứng minh authn không chặn trước.
func publicRoutesBi401(walked []walkedRoute, routes chi.Routes, h http.Handler, public map[string]string) (bad []string, status map[string]int) {
	status = map[string]int{}
	for _, w := range walked {
		if _, ok := public[w.key()]; !ok {
			continue
		}
		path, ok := samplePath(routes, w.method, w.pattern)
		if !ok {
			bad = append(bad, fmt.Sprintf(
				"%s: không dựng được path mẫu khớp đúng pattern này (đã thử %q) — thêm giá trị vào sampleParamValues",
				w.key(), sampleParamValues))
			continue
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(w.method, path, nil))
		status[w.key()] = rec.Code
		if rec.Code == http.StatusUnauthorized && msgEnvelope(rec.Body.Bytes()) == msgThieuTokenNest {
			bad = append(bad, fmt.Sprintf(
				"%s (gọi %s %s không token): status 401 %q — route public (@Public() bên NestJS: %s) không được gắn authn",
				w.key(), w.method, path, msgThieuTokenNest, public[w.key()]))
		}
	}
	return bad, status
}

// stalePublic trả các mục của public mà router không còn route tương ứng.
func stalePublic(walked []walkedRoute, public map[string]string) []string {
	have := make(map[string]bool, len(walked))
	for _, w := range walked {
		have[w.key()] = true
	}
	var bad []string
	for k := range public {
		if !have[k] {
			bad = append(bad, fmt.Sprintf("publicRoutes có %q nhưng router không có route này — xoá mục thừa", k))
		}
	}
	slices.Sort(bad)
	return bad
}

// ---------------------------------------------------------------------------
// (a) routes.yaml ⊆ router

func TestRouter_WalkThayMoiRuleShadowGo(t *testing.T) {
	tbl, err := proxy.LoadRoutes(routesYAML)
	if err != nil {
		t.Fatalf("nạp %s: %v", routesYAML, err)
	}
	walked := walkRoutes(t, buildMux(testDeps()))

	n := 0
	for _, r := range tbl.Rules() {
		if r.Mode != proxy.ModeNest {
			n++
		}
	}
	t.Logf("%s: %d rule shadow/go được đối chiếu với %d route chi", routesYAML, n, len(walked))

	for _, v := range uncoveredRules(tbl.Rules(), walked, docBangNest(t)) {
		t.Error(v)
	}
}

// Luật (a) phải bắt được rule shadow/go trỏ vào path Go chưa mount — chạy
// trên router THẬT với một routes.yaml tổng hợp.
func TestRouter_WalkThayMoiRuleShadowGo_BatDuocRuleChuaMount(t *testing.T) {
	walked := walkRoutes(t, buildMux(testDeps()))

	tests := []struct {
		name string
		yaml string
		want []string // chuỗi con phải có, mỗi vi phạm một chuỗi, đúng thứ tự
	}{
		{
			name: "rule đã mount (kể cả khác gạch chéo cuối) và rule nest thì không vi phạm",
			yaml: `
- match: "GET /api/v1/health/live"
  mode: go
- match: "GET /api/v1/health"
  mode: shadow
- match: "GET /api/v1/cart"
  mode: nest
- match: "*"
  mode: nest
`,
			want: nil,
		},
		{
			name: "rule go cho path chưa mount",
			yaml: `
- match: "GET /api/v1/health/live"
  mode: go
- match: "GET /api/v1/khong-bao-gio-mount/{id}"
  mode: go
- match: "*"
  mode: nest
`,
			want: []string{`"GET /api/v1/khong-bao-gio-mount/{id}" mode go`},
		},
		{
			name: "sai method so với route đã mount",
			yaml: `
- match: "POST /api/v1/health/live"
  mode: go
`,
			want: []string{`"POST /api/v1/health/live" mode go`},
		},
		{
			name: "placeholder không được coi là phủ bởi route literal",
			yaml: `
- match: "GET /api/v1/health/{kind}"
  mode: go
`,
			want: []string{`"GET /api/v1/health/{kind}" mode go`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "routes.yaml")
			if err := os.WriteFile(p, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			tbl, err := proxy.LoadRoutes(p)
			if err != nil {
				t.Fatalf("LoadRoutes: %v", err)
			}
			assertViolations(t, uncoveredRules(tbl.Rules(), walked, nil), tc.want)
		})
	}
}

// "*" ở mode go: luật (a) đòi router có đủ route của Nest, so cả method lẫn
// hình dạng path.
func TestRouter_WalkThayMoiRuleShadowGo_WildcardGo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "routes.yaml")
	if err := os.WriteFile(p, []byte("- match: \"*\"\n  mode: go\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tbl, err := proxy.LoadRoutes(p)
	if err != nil {
		t.Fatal(err)
	}
	walked := walkRoutes(t, buildMux(testDeps()))
	assertViolations(t, uncoveredRules(tbl.Rules(), walked, []mucNest{
		{Method: "GET", Path: "/api/v1/health/live"},
		{Method: "GET", Path: "/api/v1/shops/:shopId"},
		{Method: "PUT", Path: "/api/v1/health/live"},
		{Method: "GET", Path: "/api/v1/khong-bao-gio-mount/:id"},
	}), []string{"PUT /api/v1/health/live", "GET /api/v1/khong-bao-gio-mount/:id"})
}

// ---------------------------------------------------------------------------
// (b) route không public ⇒ 401 khi thiếu token

func TestRouter_RouteKhongPublicTra401(t *testing.T) {
	d := testDeps()
	mux := buildMux(d)
	walked := walkRoutes(t, mux)

	checked := 0
	for _, w := range walked {
		if _, ok := publicRoutes[w.key()]; !ok {
			checked++
		}
	}
	t.Logf("%d route chi, %d public, %d route không public được gọi không token", len(walked), len(walked)-checked, checked)

	// Gọi qua buildRouter (có middleware.Base bọc ngoài) — đúng chuỗi mà
	// http.Server phục vụ, không phải mux trần.
	for _, v := range routesWithoutAuthn(walked, mux, buildRouter(voiObsMoi(d)), publicRoutes) {
		t.Error(v)
	}
	for _, v := range stalePublic(walked, publicRoutes) {
		t.Error(v)
	}
}

// Nửa kia của luật (b), spec §7.4: route trong publicRoutes gọi không token
// thì KHÔNG được 401 — bọc nhầm Protected() quanh một route @Public() là
// đổi hợp đồng HTTP (Nest trả 200, Go trả 401). Deps không hạ tầng: route
// cần Postgres (tree) ra 500 do Pool nil, vẫn chứng minh được authn không
// chặn trước (xem publicRoutesBi401). Mỗi mục publicRoutes đều phải được gọi.
func TestRouter_RoutePublicKhongTra401(t *testing.T) {
	d := testDeps()
	mux := buildMux(d)
	walked := walkRoutes(t, mux)

	bad, status := publicRoutesBi401(walked, mux, buildRouter(voiObsMoi(d)), publicRoutes)
	for _, v := range bad {
		t.Error(v)
	}
	for k := range publicRoutes {
		code, goi := status[k]
		if !goi {
			t.Errorf("publicRoutes có %q nhưng test không gọi được route này", k)
			continue
		}
		t.Logf("%s không token → %d", k, code)
	}
}

// Luật (b) phải bắt được route không public mà không gắn authn — chạy trên
// một router TỔNG HỢP, với authn.Verifier THẬT cho các route có bảo vệ. Route
// không authn mà tự trả 401 (msg khác "Token không tồn tại") cũng bị bắt.
func TestRouter_RouteKhongPublicTra401_BatDuocRouteThieuAuthn(t *testing.T) {
	// Redis nil: request thiếu token bị từ chối trước khi Verifier chạm Redis.
	guard := authn.NewVerifier(&config.Config{JWTSecret: "test-secret"}, nil, nil).Middleware()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	tu401 := func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteErr(w, nil, http.StatusUnauthorized, "Không có refresh token")
	}

	mux := chi.NewRouter()
	mux.Get("/api/v1/health/live", ok)                            // public
	mux.Get("/api/v1/secret/{id}", ok)                            // KHÔNG public, KHÔNG authn → phải bị bắt
	mux.Post("/api/v1/tu-401", tu401)                             // KHÔNG public, tự 401 không qua authn → phải bị bắt
	mux.With(guard).Get("/api/v1/cart", ok)                       // có authn → 401 → hợp lệ
	mux.With(guard).Post("/api/v1/orders/{id:[0-9]+}/cancel", ok) // param có regex → path mẫu "1"
	mux.With(guard).Get("/api/v1/fx/{code:[A-Z]{3}}", ok)         // không giá trị mẫu nào khớp → phải báo, không im lặng bỏ qua

	public := map[string]string{
		"GET /api/v1/health/live": "tổng hợp",
		"GET /api/v1/ghost":       "tổng hợp — route không tồn tại",
	}
	walked := walkRoutes(t, mux)

	assertViolations(t, routesWithoutAuthn(walked, mux, mux, public), []string{
		"GET /api/v1/fx/{code:[A-Z]{3}}: không dựng được path mẫu",
		`GET /api/v1/secret/{id} (gọi GET /api/v1/secret/1 không token): status 200 msg "", muốn 401 "Token không tồn tại"`,
		`POST /api/v1/tu-401 (gọi POST /api/v1/tu-401 không token): status 401 msg "Không có refresh token", muốn 401 "Token không tồn tại"`,
	})
	assertViolations(t, stalePublic(walked, public), []string{
		`"GET /api/v1/ghost"`,
	})
}

// Nửa "public không được 401" phải bắt được route @Public() bị bọc nhầm authn
// — router TỔNG HỢP, Verifier THẬT. Route public tự trả 401 của riêng nó (như
// refresh không cookie) không bị bắt.
func TestRouter_RoutePublicKhongTra401_BatDuocRoutePublicGanAuthn(t *testing.T) {
	guard := authn.NewVerifier(&config.Config{JWTSecret: "test-secret"}, nil, nil).Middleware()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	loi := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }
	tu401 := func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteErr(w, nil, http.StatusUnauthorized, "Không có refresh token")
	}

	mux := chi.NewRouter()
	mux.Get("/api/v1/health/live", ok)                 // public, đúng
	mux.Get("/api/v1/categories/tree", loi)            // public, thiếu hạ tầng → 500: vẫn hợp lệ
	mux.Post("/api/v1/auth/refresh", tu401)            // public, 401 của chính route → hợp lệ
	mux.With(guard).Get("/api/v1/categories/{id}", ok) // public nhưng gắn authn → phải bị bắt
	mux.With(guard).Get("/api/v1/cart", ok)            // không public → ngoài phạm vi nửa này

	public := map[string]string{
		"GET /api/v1/health/live":     "tổng hợp",
		"GET /api/v1/categories/tree": "tổng hợp",
		"POST /api/v1/auth/refresh":   "tổng hợp",
		"GET /api/v1/categories/{id}": "tổng hợp",
	}
	walked := walkRoutes(t, mux)

	bad, status := publicRoutesBi401(walked, mux, mux, public)
	assertViolations(t, bad, []string{
		`GET /api/v1/categories/{id} (gọi GET /api/v1/categories/1 không token): status 401 "Token không tồn tại"`,
	})
	if len(status) != 4 || status["GET /api/v1/categories/tree"] != http.StatusInternalServerError ||
		status["POST /api/v1/auth/refresh"] != http.StatusUnauthorized {
		t.Errorf("status = %v, muốn đủ 4 route public, tree = 500, refresh = 401", status)
	}
}

// ---------------------------------------------------------------------------
// (c) router thật khớp golden NestJS — không cần hạ tầng

// nestEnvelope: envelope ĐÚNG THỨ TỰ KEY mà NestJS phát trên dây — ResponseDto
// gán success → data → msg trong constructor (backend/src/shared/dto/
// response.dto.ts), JSON.stringify giữ thứ tự gán. Golden lưu body ĐÃ PARSE
// (key bị sắp xếp lại), nên byte mong đợi được dựng lại từ GIÁ TRỊ của golden
// theo thứ tự này.
type nestEnvelope struct {
	Success bool   `json:"success"`
	Data    any    `json:"data"`
	Msg     string `json:"msg"`
}

// byteNestJS dựng lại byte body NestJS từ golden: envelope {success,data,msg}
// đúng thứ tự, không escape <, >, & (JSON.stringify không escape), không có
// xuống dòng cuối (res.json). Chỉ dùng cho envelope có data là null hoặc giá
// trị vô hướng — map lồng thì encoding/json sắp xếp key, không còn là byte
// của NestJS.
func byteNestJS(t *testing.T, rec golden.Record) []byte {
	t.Helper()
	if b, ok := golden.ByteThanLoi(rec.Body); ok {
		return b
	}
	obj, ok := rec.Body.(map[string]any)
	if !ok || len(obj) != 3 {
		t.Fatalf("golden %q: body không phải envelope 3 trường {success,data,msg}: %#v", rec.Request.ID, rec.Body)
	}
	success, okS := obj["success"].(bool)
	msg, okM := obj["msg"].(string)
	data, okD := obj["data"]
	if !okS || !okM || !okD {
		t.Fatalf("golden %q: envelope sai kiểu trường: %#v", rec.Request.ID, obj)
	}
	if _, long := data.(map[string]any); long {
		t.Fatalf("golden %q: data là object lồng — thứ tự key của NestJS không còn trong golden, không so byte được", rec.Request.ID)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(nestEnvelope{Success: success, Data: data, Msg: msg}); err != nil {
		t.Fatalf("dựng byte NestJS: %v", err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// soSanhHeaderGolden: hai chiều, trừ volatileHeaders mà golden ghi kèm — mọi
// header golden có thì Go phải có đúng giá trị, và Go không phát header nào
// golden không có (cùng quy ước với test/contract/golden_replay_test.go).
func soSanhHeaderGolden(t *testing.T, rec golden.Record, got http.Header) {
	t.Helper()
	volatile := rec.VolatileSet()
	var ten []string
	for k := range rec.Headers {
		ten = append(ten, k)
	}
	sort.Strings(ten)
	for _, k := range ten {
		if volatile[k] {
			continue
		}
		vals, co := got[http.CanonicalHeaderKey(k)]
		if !co {
			t.Errorf("header %q: THIẾU ở Go (golden NestJS = %q)", k, rec.Headers[k])
			continue
		}
		if g := strings.Join(vals, ", "); g != rec.Headers[k] {
			t.Errorf("header %q:\n  Go     = %q\n  golden = %q", k, g, rec.Headers[k])
		}
	}
	var thua []string
	for k := range got {
		lk := strings.ToLower(k)
		if _, co := rec.Headers[lk]; !co && !volatile[lk] {
			thua = append(thua, fmt.Sprintf("%s: %q", lk, got.Get(k)))
		}
	}
	sort.Strings(thua)
	if len(thua) > 0 {
		t.Errorf("Go phát %d header mà NestJS không có: %s", len(thua), strings.Join(thua, "; "))
	}
}

// Khoá "không đổi HTTP" chạy trong -short: gọi buildRouter (đúng chuỗi
// middleware http.Server phục vụ) KHÔNG hạ tầng, rồi so với golden NestJS:
// route không khớp và sai method so BYTE body; health/live (data là object
// lồng) so body có cấu trúc. Cả ba so status và header hai chiều — health/live
// phải có Cache-Control của @HealthCheck(), 404 thì không (golden ghi rõ).
// health-ready cần Postgres/Redis/RabbitMQ/ES nên chỉ có ở test/contract.
func TestRouter_KhopGoldenNestJS_KhongCanHaTang(t *testing.T) {
	h := buildRouter(testDeps())
	for _, tc := range []struct {
		id           string
		method, path string
		soByte       bool
	}{
		{"route-404-unmatched", http.MethodGet, "/api/v1/nope", true},
		{"route-404-wrong-method", http.MethodPost, "/api/v1/health/live", true},
		{"health-live", http.MethodGet, "/api/v1/health/live", false},
	} {
		t.Run(tc.id, func(t *testing.T) {
			rec, err := golden.Load(tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Request.Method != tc.method || rec.Request.Path != tc.path {
				t.Fatalf("golden %q ghi request %s %s, test gửi %s %s — golden đã được chụp lại?",
					tc.id, rec.Request.Method, rec.Request.Path, tc.method, tc.path)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			body := w.Body.Bytes()

			if w.Code != rec.Status {
				t.Errorf("status = %d, golden NestJS = %d; body Go: %s", w.Code, rec.Status, body)
			}
			if tc.soByte {
				if want := byteNestJS(t, rec); !bytes.Equal(golden.ChuanHoaCorrelationID(want, body), want) {
					t.Errorf("body khác byte NestJS:\n  Go     = %q\n  NestJS = %q", body, want)
				}
			} else {
				var got any
				if err := json.Unmarshal(body, &got); err != nil {
					t.Fatalf("body Go không phải JSON (%v): %q", err, body)
				}
				if !reflect.DeepEqual(got, rec.Body) {
					t.Errorf("body khác golden:\n  Go     = %#v\n  golden = %#v", got, rec.Body)
				}
			}
			soSanhHeaderGolden(t, rec, w.Header())
		})
	}
}

// ---------------------------------------------------------------------------
// (d) RoutePath + GetHead (spec SP1 §7.5, §11.4). Golden NestJS cho HEAD và
// path có "/" cuối CHƯA có (NestJS không chạy lúc viết test này) — các test
// dưới đây khoá HÀNH VI GO; Task 17 chụp golden từng route và so thật.

// depsKhongSanSang: Readiness đã lật ⇒ Ready() trả 503 ngay ở nhánh
// short-circuit, không chạm Pool/Redis/MQ/ES (nil). Nhờ vậy /health và
// /health/ready gọi được mà không cần hạ tầng.
func depsKhongSanSang() routerDeps {
	d := testDeps()
	d.Readiness.MarkNotReady()
	return d
}

func goiRouter(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

// Express strict:false nhận MỘT dấu "/" cuối (router@2.2.0 layer.js:86-90,
// path-to-regexp trailing: true). RoutePath ở buildMux phải cho mọi route
// health trả y hệt khi có "/" cuối: cùng status, cùng body, cùng Cache-Control.
func TestRouter_GachCheoCuoi_GiongKhongGachCheo(t *testing.T) {
	h := buildRouter(depsKhongSanSang())
	for _, p := range []string{"/api/v1/health/live", "/api/v1/health/ready", "/api/v1/health"} {
		t.Run(p, func(t *testing.T) {
			goc := goiRouter(h, http.MethodGet, p)
			if goc.Code == http.StatusNotFound {
				t.Fatalf("GET %s = 404 — route phải tồn tại: %s", p, goc.Body.String())
			}
			coGach := goiRouter(h, http.MethodGet, p+"/")
			if coGach.Code != goc.Code || httpxtest.BoCorrelation(coGach.Body.String()) != httpxtest.BoCorrelation(goc.Body.String()) {
				t.Errorf("GET %s/ = %d %s\nGET %s  = %d %s", p, coGach.Code, coGach.Body.String(), p, goc.Code, goc.Body.String())
			}
			if a, b := coGach.Header().Get("Cache-Control"), goc.Header().Get("Cache-Control"); a != b {
				t.Errorf("Cache-Control khác nhau: có / = %q, không / = %q", a, b)
			}
		})
	}
}

// Express 5.2.1/router@2.2.0 so route trên pathname THÔ (không decode), có
// hay không có "/" cuối cũng vậy: "/api/v1/health/%6Cive/" và
// "/api/v1/health%2Flive/" ra 404 "Cannot GET <originalUrl>" (đã chạy
// router@2.2.0 với strict:false). chi route trên RawPath khi có, nhưng
// chimw.StripSlashes lại lấy r.URL.Path (ĐÃ decode) khi có "/" cuối — nên
// chỉ riêng dạng có "/" cuối từng khớp /health/live và trả 200. Bản tự viết
// ở middleware.RoutePath giữ path thô. "/api/v1/health/live/" vẫn 200,
// "//" vẫn 404.
func TestRouter_GachCheoCuoi_SoTrenPathTho(t *testing.T) {
	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/api/v1/health/%6Cive/", http.StatusNotFound},
		{"/api/v1/health%2Flive/", http.StatusNotFound},
		{"/api/v1/health/%6Cive", http.StatusNotFound},
		{"/api/v1/health%2Flive", http.StatusNotFound},
		{"//", http.StatusNotFound},
		{"/api/v1/health/live/", http.StatusOK},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			if rec.Code != tc.code {
				t.Fatalf("GET %s = %d %s, muốn %d", tc.path, rec.Code, rec.Body.String(), tc.code)
			}
			if tc.code != http.StatusNotFound {
				return
			}
			want := `{"success":false,"data":null,"msg":"Cannot GET ` + tc.path + `"}`
			if httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("GET %s body = %s\nmuốn %s", tc.path, rec.Body.String(), want)
			}
		})
	}
}

// Hai dấu "/" cuối, hoặc "//" giữa path, KHÔNG khớp route ở Express
// (đã chạy path-to-regexp của router@2.2.0 với sensitive:false, end:true,
// trailing:true: "/api/v1/health/live//", "/api/v1//health/live",
// "//api/v1/health/live" đều không khớp) ⇒ 404 "Cannot GET <originalUrl>".
// Hành vi chi đo được: RoutePath chỉ cắt đúng MỘT dấu, nên cả ba đều 404
// với đúng envelope đó. Test này xanh cả TRƯỚC khi thêm StripSlashes — nó
// chặn việc "chuẩn hoá quá tay" (RedirectSlashes, CleanPath) sau này.
func TestRouter_HaiGachCheo_404(t *testing.T) {
	h := buildRouter(testDeps())
	for _, p := range []string{"/api/v1/health/live//", "/api/v1//health/live", "//api/v1/health/live"} {
		t.Run(p, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, p)
			want := `{"success":false,"data":null,"msg":"Cannot GET ` + p + `"}`
			if rec.Code != http.StatusNotFound || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("GET %s = %d %s\nmuốn 404 %s", p, rec.Code, rec.Body.String(), want)
			}
		})
	}
}

// Express chạy handler GET cho HEAD (router@2.2.0 route.js:64-66,111-113);
// chi thì không, và 405 bị ép thành 404 — lỗi SP0 "HEAD /health/* trả 404"
// (khảo sát KS-R6). GetHead ở buildMux sửa điều đó. Đo qua server THẬT
// (httptest.NewServer) vì chính net/http mới là thứ bỏ thân response của HEAD;
// ResponseRecorder vẫn ghi thân.
func TestRouter_HeadHealthLive_200ThanRong(t *testing.T) {
	srv := httptest.NewServer(buildRouter(testDeps()))
	defer srv.Close()
	for _, p := range []string{"/api/v1/health/live", "/api/v1/health/live/"} {
		t.Run(p, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodHead, srv.URL+p, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Errorf("HEAD %s = %d, muốn 200", p, resp.StatusCode)
			}
			if len(body) != 0 {
				t.Errorf("HEAD %s có thân %q, muốn rỗng", p, body)
			}
			// Chạy ĐÚNG handler GET: có Cache-Control của @HealthCheck() và
			// Content-Type JSON của envelope.
			if got := resp.Header.Get("Cache-Control"); got != "no-cache, no-store, must-revalidate" {
				t.Errorf("Cache-Control = %q — HEAD không chạy handler GET", got)
			}
			if got := resp.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			t.Logf("HEAD %s: Content-Length=%q", p, resp.Header.Get("Content-Length"))
		})
	}
}

// ---------------------------------------------------------------------------
// (e) Decode segment toàn cục (spec SP1 §11.4; KS1b mảng nền Go, bản sửa C1).
// Middleware toàn cục forRoutes('*') của Nest được đăng ký thành
// '/api/v1/{*path}', nên MỌI segment sau /api/v1 bị decodeURIComponent: hỏng
// thì 400 "Failed to decode param '<segment thô>'" TRƯỚC khi so route — kể cả
// khi không route nào khớp (400, không phải 404). Ngoài /api/v1 thì không có
// bước này: 404 của router. Mọi status + msg dưới đây đã probe trên Nest :8100.
func TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute(t *testing.T) {
	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/health/%FF", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/nope/%C0%80", http.StatusBadRequest, "Failed to decode param '%C0%80'"},
		{"/api/v1/categories/tree%FF", http.StatusBadRequest, "Failed to decode param 'tree%FF'"},
		{"/API/V1/zzz/%FF", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/zzz/%FF", http.StatusNotFound, "Cannot GET /zzz/%FF"},
		{"/api/v1%FF", http.StatusNotFound, "Cannot GET /api/v1%FF"},
		{"/api/v1/%E1%BB%87", http.StatusNotFound, "Cannot GET /api/v1/%E1%BB%87"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// TestRouter_404NgoaiApiV1_KhongCorrelation (ID-011, SP6 lát 4): middleware
// correlation của Nest chỉ phủ '/api/v1/{*path}' (không phân biệt hoa thường, kể
// cả "/api/v1" trần). 404 ngoài đó không có X-Correlation-ID và thân mang
// correlationId "unknown", dù client gửi id. Đo trên Nest 7919b98 bằng socket thô.
func TestRouter_404NgoaiApiV1_KhongCorrelation(t *testing.T) {
	h := buildRouter(testDeps())
	for _, c := range []struct {
		path string
		co   bool
	}{
		{"/", false}, {"/zzz", false}, {"/zzz/%FF", false}, {"/api", false}, {"//", false}, {"/api//v1/products", false},
		{"//api/v1/health/live", false}, {"/favicon.ico", false}, {"/api/v1%FF", false}, {"/api/v12/x", false}, {"/api/docs", false},
		{"/api/v1", true}, {"/api/v1/", true}, {"/api/v1//products", true}, {"/api/v1/nope", true}, {"/API/V1/nope", true},
		{"/api/v1/nope?x=/zzz", true},
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost, "PROPFIND"} {
			req := httptest.NewRequest(method, c.path, nil)
			req.Header.Set("X-Correlation-ID", "khach-gui")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var than struct {
				CorrelationID string `json:"correlationId"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &than); err != nil {
				t.Fatalf("%s %s: %v: %s", method, c.path, err, rec.Body.String())
			}
			muonHeader, muonThan := []string(nil), "unknown"
			if c.co {
				muonHeader, muonThan = []string{"khach-gui"}, "khach-gui"
			}
			if got := rec.Header().Values("X-Correlation-ID"); rec.Code != http.StatusNotFound || !slices.Equal(got, muonHeader) || than.CorrelationID != muonThan {
				t.Errorf("%s %s = %d, X-Correlation-ID %q, correlationId %q; muốn 404, %q, %q", method, c.path, rec.Code, got, than.CorrelationID, muonHeader, muonThan)
			}
		}
	}
}

// TestRouter_Preflight_MoiPath (ID-004, SP6 lát 4): "*" sang go thì preflight của
// mọi path tới Go. OPTIONS tới route có, route không có, path ngoài /api/v1, path
// có segment rỗng hay %FF, có hay không có Origin đều ra 204 với đúng bộ header
// CORS mà Nest 7919b98 trả (đo bằng socket thô).
func TestRouter_Preflight_MoiPath(t *testing.T) {
	d := testDeps()
	h := buildRouter(d)
	for _, path := range []string{"/", "/zzz", "//x", "*", "/api/v1/products", "/api/v1/nope", "/API/V1/x", "/api/v1/%FF", "/api/docs", "/api/v1/admin/feature-flags"} {
		for _, origin := range []string{"", d.Cfg.FrontendURL, "http://evil.example"} {
			req := httptest.NewRequest(http.MethodOptions, path, nil)
			if origin != "" {
				req.Header.Set("Origin", origin)
				req.Header.Set("Access-Control-Request-Method", "POST")
				req.Header.Set("Access-Control-Request-Headers", "x-csrf-token,content-type")
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			muon := map[string]string{
				"Access-Control-Allow-Origin": d.Cfg.FrontendURL, "Access-Control-Allow-Credentials": "true",
				"Access-Control-Allow-Methods": "GET,HEAD,PUT,PATCH,POST,DELETE", "Vary": "Origin, Access-Control-Request-Headers",
			}
			if origin != "" {
				muon["Access-Control-Allow-Headers"] = "x-csrf-token,content-type"
			}
			if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
				t.Errorf("OPTIONS %s (origin %q) = %d %q, muốn 204 rỗng", path, origin, rec.Code, rec.Body.String())
			}
			for k, v := range muon {
				if got := rec.Header().Get(k); got != v {
					t.Errorf("OPTIONS %s (origin %q): %s = %q, muốn %q", path, origin, k, got, v)
				}
			}
		}
	}
}

// subrouterAPI trả sub-router "/api/v1" của mux THẬT (buildMux). Lát này chưa
// có route Go nào có param, nên test gắn route TỔNG HỢP vào đúng sub-router
// đó: request đi qua đúng chuỗi middleware cấp mux (DecodeSegments,
// RoutePath, GetHead) và đúng Mount "/api/v1" như route thật.
func subrouterAPI(t *testing.T, mux *chi.Mux) chi.Router {
	t.Helper()
	for _, rt := range mux.Routes() {
		if rt.Pattern == "/api/v1/*" && rt.SubRoutes != nil {
			if r, ok := rt.SubRoutes.(chi.Router); ok {
				return r
			}
		}
	}
	t.Fatal("buildMux không có sub-router /api/v1/*")
	return nil
}

// Spec SP1 §11.4, thứ tự Nest: decode segment (400) → khớp route (404) →
// JWT (401) → RateLimit → handler. Route tổng hợp dùng guards(d) THẬT với
// Redis đã đóng: Limiter chạm Redis thì log warn, không log nghĩa là không
// ZADD. Param tới handler đã decode ĐÚNG MỘT LẦN (KS1b bản sửa C7).
func TestRouter_ParamTongHop_DecodeMotLanTruocGuard(t *testing.T) {
	var log bytes.Buffer
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Redis = redisDaDong(t)
	d.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	mux := buildMux(d)
	g := guards(d, d.Quyen)
	tra := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(chi.URLParam(r, "id"))) }
	api := subrouterAPI(t, mux)
	api.With(g.Public()).Get("/__tong-hop/{id}/x", tra)
	api.With(g.Protected()).Get("/__tong-hop-bv/{id}", tra)

	for _, tc := range []struct {
		path    string
		code    int
		body    string
		coZADD  bool
		thanErr bool // body là msg của envelope lỗi
	}{
		{"/api/v1/__tong-hop/%2541/x", http.StatusOK, "%41", true, false},
		{"/api/v1/__tong-hop/%3019ea7e7-0000-7000-8000-000000000001/x", http.StatusOK, "019ea7e7-0000-7000-8000-000000000001", true, false},
		{"/api/v1/__tong-hop/{a}/x", http.StatusOK, "{a}", true, false},
		{"/api/v1/__tong-hop/a%2Fb/x/", http.StatusOK, "a/b", true, false},
		{"/api/v1/__tong-hop//x", http.StatusNotFound, "Cannot GET /api/v1/__tong-hop//x", false, true},
		{"/api/v1/__tong-hop-bv/%FF", http.StatusBadRequest, "Failed to decode param '%FF'", false, true},
		{"/api/v1/__tong-hop-bv/1", http.StatusUnauthorized, "Token không tồn tại", false, true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			log.Reset()
			rec := goiRouter(mux, http.MethodGet, tc.path)
			body := rec.Body.String()
			if tc.thanErr {
				body = ""
				var env nestEnvelope
				if err := json.Unmarshal(rec.Body.Bytes(), &env); err == nil && !env.Success && env.Data == nil {
					body = env.Msg
				}
			}
			if rec.Code != tc.code || body != tc.body {
				t.Errorf("GET %s = %d %s\nmuốn %d %q", tc.path, rec.Code, rec.Body.String(), tc.code, tc.body)
			}
			if zadd := strings.Contains(log.String(), "rate limit"); zadd != tc.coZADD {
				t.Errorf("GET %s: Limiter chạy = %v, muốn %v\n%s", tc.path, zadd, tc.coZADD, log.String())
			}
		})
	}
}

// Route breadcrumb trên router THẬT, không hạ tầng (spec SP1 §11.A; KS1b mảng
// Category §5, bản sửa C6, C7). Mọi status + msg đã probe trên Nest :8100.
//   - chi backtrack từ static "tree" sang {id}, như Nest coi "tree" là :id:
//     /categories/tree/breadcrumb vào route breadcrumb (golden: 500 do 22P02),
//     còn /categories/tree vẫn là route tree.
//   - param rỗng ⇒ 404 "Cannot GET <originalUrl>" của DecodePathParams, TRƯỚC
//     handler: testDeps có pool nil, chạm handler là panic ⇒ Recover
//     trả 500. Test này KHÔNG khoá thứ tự với Limiter: Limiter có Redis nil
//     cho request đi thẳng (ratelimit.go, l.rdb == nil), không panic — thứ tự
//     404 trước Limiter do TestRouter_ParamTongHop_DecodeMotLanTruocGuard khoá
//     (coZADD).
//   - "%FF" ⇒ 400 của DecodeSegments, trước khi so route.
func TestRouter_Breadcrumb_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/categories/tree/breadcrumb": "/api/v1/categories/{id}/breadcrumb",
		"/api/v1/categories/tree":            "/api/v1/categories/tree",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/categories//breadcrumb", http.StatusNotFound, "Cannot GET /api/v1/categories//breadcrumb"},
		{"/api/v1/categories//breadcrumb/", http.StatusNotFound, "Cannot GET /api/v1/categories//breadcrumb/"},
		{"/api/v1/categories/%FF/breadcrumb", http.StatusBadRequest, "Failed to decode param '%FF'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// Route shops/{id} trên router THẬT, không hạ tầng (spec SP1 §11.A; KS1b mảng
// shops §3.2). Mọi status + msg đã probe trên Nest :8100.
//   - {id} nhận mọi segment đơn, kể cả "me" và "admin": /shops/me là route JWT
//     của Nest mà Go chưa có — rule nest của routes.yaml (so không phân biệt
//     hoa thường, P8) giữ nó ở Nest, không phải router Go.
//   - param rỗng ("/shops//") và "/" thừa ⇒ 404 "Cannot GET <originalUrl>",
//     TRƯỚC handler: testDeps có pool nil, chạm handler là panic ⇒ Recover
//     trả 500. Test này KHÔNG khoá thứ tự với Limiter: Limiter có Redis nil
//     cho request đi thẳng (ratelimit.go, l.rdb == nil), không panic — thứ tự
//     404 trước Limiter do TestRouter_ParamTongHop_DecodeMotLanTruocGuard khoá
//     (coZADD).
//   - escape đúng cú pháp mà UTF-8 hỏng ⇒ 400 giữ NGUYÊN hoa/thường của hex.
func TestRouter_Shop_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for _, path := range []string{"/api/v1/shops/abc", "/api/v1/shops/admin", "/api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db"} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != "/api/v1/shops/{id}" {
			t.Errorf("GET %s khớp pattern %q, muốn \"/api/v1/shops/{id}\"", path, got)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/shops/", http.StatusNotFound, "Cannot GET /api/v1/shops/"},
		{"/api/v1/shops//", http.StatusNotFound, "Cannot GET /api/v1/shops//"},
		{"/api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db//", http.StatusNotFound, "Cannot GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db//"},
		{"/api/v1/shops/%FF", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/shops/%ff", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{"/api/v1/shops/%E0%A4", http.StatusBadRequest, "Failed to decode param '%E0%A4'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// Route products/{productId}/images trên router THẬT, không hạ tầng (spec
// SP1 §11.A; KS1b mảng images §2, §5). Mọi status + msg đã probe trên Nest
// :8100.
//   - {productId} nhận mọi segment đơn, kể cả "skus" và "abc" (Nest cũng coi
//     là :productId rồi 500 do 22P02); segment cuối phải đúng "images".
//   - param rỗng ("/products//images") và "/" thừa ⇒ 404 "Cannot GET
//     <originalUrl>", TRƯỚC handler: testDeps có pool nil, chạm handler là panic ⇒ Recover
//     trả 500. Test này KHÔNG khoá thứ tự với Limiter: Limiter có Redis nil
//     cho request đi thẳng (ratelimit.go, l.rdb == nil), không panic — thứ tự
//     404 trước Limiter do TestRouter_ParamTongHop_DecodeMotLanTruocGuard khoá
//     (coZADD).
//   - escape đúng cú pháp mà UTF-8 hỏng ⇒ 400 giữ NGUYÊN hoa/thường của hex,
//     kể cả khi segment hỏng đứng sau segment "images".
func TestRouter_ProductImages_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for _, path := range []string{
		"/api/v1/products/abc/images", "/api/v1/products/skus/images",
		"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != "/api/v1/products/{productId}/images" {
			t.Errorf("GET %s khớp pattern %q, muốn \"/api/v1/products/{productId}/images\"", path, got)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/products//images", http.StatusNotFound, "Cannot GET /api/v1/products//images"},
		{"/api/v1/products//images/", http.StatusNotFound, "Cannot GET /api/v1/products//images/"},
		{"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images//", http.StatusNotFound, "Cannot GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images//"},
		{"/api/v1/products/%FF/images", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/products/%ff/images", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{"/api/v1/products/%C0%AF/images", http.StatusBadRequest, "Failed to decode param '%C0%AF'"},
		{"/api/v1/products/abc/images/%ED%A0%80", http.StatusBadRequest, "Failed to decode param '%ED%A0%80'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// Route descendants trên router THẬT, không hạ tầng (spec SP1 §11.A; KS1b
// mảng Category §3, §5). Mọi status + msg đã probe trên Nest :8100.
//   - chi backtrack từ static "tree" sang {id}, như Nest coi "tree" là :id:
//     /categories/tree/descendants vào route descendants (golden: 500 do
//     22P02), còn /categories/tree vẫn là route tree.
//   - param rỗng và "/" thừa ⇒ 404 "Cannot GET <originalUrl>" của
//     DecodePathParams/RoutePath, TRƯỚC handler: testDeps có pool nil, chạm handler là panic ⇒ Recover
//     trả 500. Test này KHÔNG khoá thứ tự với Limiter: Limiter có Redis nil
//     cho request đi thẳng (ratelimit.go, l.rdb == nil), không panic — thứ tự
//     404 trước Limiter do TestRouter_ParamTongHop_DecodeMotLanTruocGuard khoá
//     (coZADD).
//   - escape đúng cú pháp mà UTF-8 hỏng ⇒ 400 của DecodeSegments, giữ NGUYÊN
//     hoa/thường của hex.
func TestRouter_Descendants_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/categories/tree/descendants": "/api/v1/categories/{id}/descendants",
		"/api/v1/categories/abc/descendants":  "/api/v1/categories/{id}/descendants",
		"/api/v1/categories/tree":             "/api/v1/categories/tree",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/categories//descendants", http.StatusNotFound, "Cannot GET /api/v1/categories//descendants"},
		{"/api/v1/categories//descendants/", http.StatusNotFound, "Cannot GET /api/v1/categories//descendants/"},
		{"/api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants//", http.StatusNotFound, "Cannot GET /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants//"},
		{"/api/v1/categories/%FF/descendants", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/categories/%ff/descendants", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{"/api/v1/categories/%C3%28/descendants", http.StatusBadRequest, "Failed to decode param '%C3%28'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// Route products/{idOrSlug} trên router THẬT, không hạ tầng (spec SP1 §11.B;
// KS1b mảng detail §3.1, §5) — route Protected() ĐẦU TIÊN của Go. Thứ tự Nest
// đã probe trên :8100: decode segment (400) → khớp route (404) → JWT (401) →
// RateLimit → handler; msg 400/401/404 là chuỗi KS1b §3.1 ghi lại. Các ca
// không token của "/" cuối, "?x=1", "%00" và HEAD là hệ quả của thứ tự đó
// (guard chạy trước handler), golden Task 8 chụp lại từng ca có token.
//   - {idOrSlug} nhận mọi segment đơn, kể cả "skus"; cùng vị trí với
//     {productId} của route images mà không đụng nhau (chi giữ tên param theo
//     từng endpoint). /products/skus/search là route riêng (SP5 lát 1);
//     /products/a/b không phải route của Go.
//   - "%FF" ⇒ 400 của DecodeSegments và param rỗng ⇒ 404 của DecodePathParams,
//     cả hai TRƯỚC authn: request không token mà không ra 401.
//   - không token / token rác ⇒ 401 TRƯỚC Limiter: Redis ở đây đã đóng, Limiter
//     chạm Redis là log "rate limit: Redis lỗi" — không có dòng log đó nghĩa là
//     không ZADD. HEAD và "/" cuối đi cùng route. "%00" decode được nên cũng
//     tới authn (có token thì Nest 500 do PG 22021 — golden Task 8).
//
// Route KHÔNG nằm trong publicRoutes: TestRouter_RouteKhongPublicTra401 tự đòi
// 401 khi thiếu token.
func TestRouter_ProductDetail_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/products/abc":                                         "/api/v1/products/{idOrSlug}",
		"/api/v1/products/skus":                                        "/api/v1/products/{idOrSlug}",
		"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387":        "/api/v1/products/{idOrSlug}",
		"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images": "/api/v1/products/{productId}/images",
		"/api/v1/products/skus/search":                                 "/api/v1/products/skus/search",
		"/api/v1/products/a/b":                                         "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	var log bytes.Buffer
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Redis = redisDaDong(t)
	d.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	h := buildRouter(d)
	for _, tc := range []struct {
		method, path, auth string
		code               int
		msg                string
	}{
		{http.MethodGet, "/api/v1/products/%FF", "", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{http.MethodGet, "/api/v1/products/%ff", "Bearer rac", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{http.MethodGet, "/api/v1/products/%C3%28", "", http.StatusBadRequest, "Failed to decode param '%C3%28'"},
		{http.MethodGet, "/api/v1/products//", "", http.StatusNotFound, "Cannot GET /api/v1/products//"},
		{http.MethodGet, "/api/v1/products/abc//", "", http.StatusNotFound, "Cannot GET /api/v1/products/abc//"},
		{http.MethodGet, "/api/v1/products/a/b", "", http.StatusNotFound, "Cannot GET /api/v1/products/a/b"},
		{http.MethodGet, "/api/v1/products/abc", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/abc/", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/abc?x=1", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/%00", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387", "bearer x", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/abc", "Bearer rac", http.StatusUnauthorized, "Token không hợp lệ"},
		{http.MethodHead, "/api/v1/products/abc", "", http.StatusUnauthorized, "Token không tồn tại"},
	} {
		t.Run(tc.method+" "+tc.path+" "+tc.auth, func(t *testing.T) {
			log.Reset()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.code, want)
			}
			if strings.Contains(log.String(), "rate limit") {
				t.Errorf("Limiter đã chạy trước khi request bị từ chối:\n%s", log.String())
			}
		})
	}
}

// Route products/{productId}/reviews trên router THẬT, không hạ tầng (spec
// SP1 §12.A; KS1c mảng reviews §1, §4 — status và msg đã probe trên Nest
// :8100). Thứ tự của Nest: decode segment (400) → khớp route (404) →
// RateLimit của @Public() (theo IP) → ValidationPipe của query (400) →
// ParseUUIDPipe của path (400) → handler.
//   - {productId} cùng vị trí với {productId} của images và {idOrSlug} của
//     detail mà không đụng nhau. Segment cuối phải đúng "reviews": "/Reviews"
//     không khớp route Go (qua proxy về Nest theo rule `*`, ID-003);
//     "/reviews/x" ⇒ 404 như Nest.
//   - "%FF" ⇒ 400 của DecodeSegments và param rỗng ⇒ 404 của
//     DecodePathParams, cả hai TRƯỚC Limiter.
//   - 400 của query và của path đi SAU Limiter (guard trước pipe: request 400
//     vẫn ghi key rate limit như Nest). Redis ở đây đã đóng: Limiter chạm
//     Redis là log "rate limit: Redis lỗi". Lỗi query thắng lỗi path; "/" cuối
//     và HEAD đi cùng route. Không ca nào chạm DB (testDeps có pool nil).
func TestRouter_ProductReviews_KhopRouteVaParam(t *testing.T) {
	const sp = "/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387"
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/products/abc/reviews":  "/api/v1/products/{productId}/reviews",
		"/api/v1/products/skus/reviews": "/api/v1/products/{productId}/reviews",
		sp + "/reviews":                 "/api/v1/products/{productId}/reviews",
		sp + "/images":                  "/api/v1/products/{productId}/images",
		sp:                              "/api/v1/products/{idOrSlug}",
		sp + "/Reviews":                 "",
		sp + "/reviews/x":               "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	const msgUUID = "Validation failed (uuid is expected)"
	var log bytes.Buffer
	d := testDeps()
	d.Redis = redisDaDong(t)
	d.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	h := buildRouter(d)
	for _, tc := range []struct {
		method, path string
		code         int
		msg          string
		coZADD       bool
	}{
		{http.MethodGet, "/api/v1/products/%FF/reviews", http.StatusBadRequest, "Failed to decode param '%FF'", false},
		{http.MethodGet, "/api/v1/products//reviews", http.StatusNotFound, "Cannot GET /api/v1/products//reviews", false},
		{http.MethodGet, sp + "/reviews/x", http.StatusNotFound, "Cannot GET " + sp + "/reviews/x", false},
		{http.MethodGet, "/api/v1/products/abc/reviews", http.StatusBadRequest, msgUUID, true},
		{http.MethodGet, "/api/v1/products/019ea7e7736c753fa134600cdf4d7387/reviews", http.StatusBadRequest, msgUUID, true},
		{http.MethodGet, "/api/v1/products/abc/reviews/", http.StatusBadRequest, msgUUID, true},
		{http.MethodHead, "/api/v1/products/abc/reviews", http.StatusBadRequest, msgUUID, true},
		{http.MethodGet, "/api/v1/products/abc/reviews?limit=abc", http.StatusBadRequest, "limit must not be greater than 50", true},
		{http.MethodGet, "/api/v1/products/abc/reviews?foo=1", http.StatusBadRequest, "property foo should not exist", true},
		{http.MethodGet, "/api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387/reviews?sort=RECENT", http.StatusBadRequest,
			"sort must be one of the following values: recent, helpful, highest, lowest", true},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			log.Reset()
			rec := goiRouter(h, tc.method, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.code, want)
			}
			if zadd := strings.Contains(log.String(), "rate limit"); zadd != tc.coZADD {
				t.Errorf("Limiter chạy = %v, muốn %v\n%s", zadd, tc.coZADD, log.String())
			}
		})
	}
}

// Trang flash sale công khai: không token hay token hỏng đều phải tới handler. Query
// sai để handler trả 400 trước khi chạm DB.
func TestRouter_FlashSaleCongKhai(t *testing.T) {
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Redis = redisDaDong(t)
	mux := buildMux(d)
	for _, path := range []string{"/api/v1/flash-sale/campaigns?limit=0", "/api/v1/flash-sale/campaigns?status=xyz"} {
		for _, au := range []string{"", "Bearer rac", "Bearer a.b.c"} {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			if au != "" {
				r.Header.Set("Authorization", au)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest {
				t.Errorf("GET %s (Authorization %q) ⇒ %d, muốn 400 của handler", path, au, w.Code)
			}
		}
	}
	for path, want := range map[string]string{
		"/api/v1/flash-sale/campaigns":              "/api/v1/flash-sale/campaigns",
		"/api/v1/flash-sale/campaigns/abc":          "/api/v1/flash-sale/campaigns/{idOrSlug}",
		"/api/v1/flash-sale/campaigns/abc/items":    "",
		"/api/v1/flash-sale/campaigns/abc/queue/me": "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}
}

// Route tĩnh skus/search không cướp "skus" của ba route cùng tiền tố đã cắt: ở đó
// "skus" vẫn là {idOrSlug} hay {productId}.
func TestRouter_ProductsCungTienTo(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/products/skus/search":  "/api/v1/products/skus/search",
		"/api/v1/products/skus":         "/api/v1/products/{idOrSlug}",
		"/api/v1/products/skus/images":  "/api/v1/products/{productId}/images",
		"/api/v1/products/skus/reviews": "/api/v1/products/{productId}/reviews",
		"/api/v1/products/abc/search":   "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}
}

// Route GET /api/v1/products (listing, JWT) trên router THẬT, không hạ tầng
// (spec SP1 §12.B; KS1c mảng listing §6, đã probe trên Nest :8100). Guard toàn
// cục JwtAuthGuard → RateLimitGuard chạy TRƯỚC ValidationPipe, nên thiếu
// token hay token hỏng thì query sai vẫn là 401 (không phải 400), và Limiter
// chưa chạy (Redis ở đây đã đóng: Limiter chạm Redis là log "rate limit:
// Redis lỗi").
//   - "/api/v1/products" là route một segment dưới products: không đụng
//     {idOrSlug} (một segment sau /products), images/reviews hay skus/search (hai
//     segment). "/PRODUCTS" không khớp route Go (qua proxy về Nest theo rule
//     `*`, ID-003).
//   - "/" cuối và HEAD đi cùng route; "//" ⇒ 404 như Nest (`Cannot GET
//     /api/v1/products//`).
func TestRouter_ProductList_KhopRouteVaParam(t *testing.T) {
	const sp = "/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387"
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/products":             "/api/v1/products",
		"/api/v1/products/abc":         "/api/v1/products/{idOrSlug}",
		"/api/v1/products/skus":        "/api/v1/products/{idOrSlug}",
		sp:                             "/api/v1/products/{idOrSlug}",
		sp + "/images":                 "/api/v1/products/{productId}/images",
		sp + "/reviews":                "/api/v1/products/{productId}/reviews",
		"/api/v1/products/skus/search": "/api/v1/products/skus/search",
		"/api/v1/PRODUCTS":             "",
		"/api/v1/product":              "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	var log bytes.Buffer
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Redis = redisDaDong(t)
	d.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	h := buildRouter(d)
	for _, tc := range []struct {
		method, path, auth string
		code               int
		msg                string
	}{
		{http.MethodGet, "/api/v1/products", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodHead, "/api/v1/products", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodHead, "/api/v1/products/?limit=abc", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products?limit=abc", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products?categoryId=abc&zzz=1", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/?sort=x", "Bearer", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products?limit=0", "bearer x.y.z", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products?minPrice=0", "Basic abc", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products?limit=abc&zzz=1", "Bearer rac", http.StatusUnauthorized, "Token không hợp lệ"},
		{http.MethodGet, "/api/v1/products?categoryId=abc", "Bearer abc.def.ghi", http.StatusUnauthorized, "Token không hợp lệ"},
		{http.MethodGet, "/api/v1/products//", "", http.StatusNotFound, "Cannot GET /api/v1/products//"},
		{http.MethodGet, "/api/v1/products//?limit=1", "", http.StatusNotFound, "Cannot GET /api/v1/products//?limit=1"},
	} {
		t.Run(tc.method+" "+tc.path+" "+tc.auth, func(t *testing.T) {
			log.Reset()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.code, want)
			}
			if strings.Contains(log.String(), "rate limit") {
				t.Errorf("Limiter đã chạy trước khi request bị từ chối:\n%s", log.String())
			}
		})
	}
}

// Route search/suggest trên router THẬT, không hạ tầng (spec SP1 §13.A
// "Luồng", "HEAD, / cuối, biến thể"; KS1d Sg §1, §2 — status và msg đã probe
// trên Nest :8100). Thứ tự của Nest: decode segment (400) → khớp route (404) →
// RateLimit và TokenBucket của @Public() (theo IP) → ValidationPipe (400) →
// service.
//   - "/search/suggest" (4 segment) không va "/search" (3 segment); "/"
//     cuối cùng route; "/Search/Suggest" không khớp route Go (qua proxy về
//     Nest theo rule `*`, ID-003); "//" ⇒ 404 như Nest.
//   - Route @Public() cấp lớp: không token hay Bearer rác đều không 401.
//   - testDeps không có Redis: Limiter và TokenBucket cho qua, không header
//     X-RateLimit-*; ES nil, nên chỉ ca 400 (không tới service) được gọi.
func TestRouter_SearchSuggest_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/search/suggest":   "/api/v1/search/suggest",
		"/api/v1/search":           "/api/v1/search",
		"/api/v1/search/popular":   "/api/v1/search/popular",
		"/api/v1/Search/Suggest":   "",
		"/api/v1/search/suggest/x": "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	const matches = `q must match /^[\\p{L}\\p{N}\\s\\-_.,]+$/u regular expression`
	h := buildRouter(testDeps())
	for _, tc := range []struct {
		method, path, auth string
		code               int
		msg                string
	}{
		{http.MethodGet, "/api/v1/search/suggest", "", http.StatusBadRequest, matches},
		{http.MethodGet, "/api/v1/search/suggest/", "", http.StatusBadRequest, matches},
		{http.MethodGet, "/api/v1/search/suggest?q=a", "", http.StatusBadRequest, "q must be longer than or equal to 2 characters"},
		{http.MethodGet, "/api/v1/search/suggest/?q=a", "Bearer rac", http.StatusBadRequest, "q must be longer than or equal to 2 characters"},
		{http.MethodGet, "/api/v1/search/suggest?q=ab&limit=5", "Bearer rac.rac.rac", http.StatusBadRequest, "property limit should not exist"},
		{http.MethodGet, "/api/v1/search/suggest?q=die%CC%82%CC%A3n", "", http.StatusBadRequest, matches},
		{http.MethodGet, "/api/v1/search/suggest?q=" + strings.Repeat("%F0%9D%90%80", 51), "", http.StatusBadRequest, "q must be shorter than or equal to 50 characters"},
		{http.MethodGet, "/api/v1/search/%FF?q=ab", "", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{http.MethodGet, "/api/v1/search/suggest//", "", http.StatusNotFound, "Cannot GET /api/v1/search/suggest//"},
		{http.MethodGet, "/api/v1/search//suggest?q=ab", "", http.StatusNotFound, "Cannot GET /api/v1/search//suggest?q=ab"},
		{http.MethodGet, "/api/v1/Search/Suggest?q=ab", "", http.StatusNotFound, "Cannot GET /api/v1/Search/Suggest?q=ab"},
		{http.MethodPost, "/api/v1/search/suggest?q=ab", "", http.StatusNotFound, "Cannot POST /api/v1/search/suggest?q=ab"},
	} {
		t.Run(tc.method+" "+tc.path+" "+tc.auth, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.code, want)
			}
			if v := rec.Header().Get("X-RateLimit-Limit"); v != "" {
				t.Errorf("X-RateLimit-Limit = %q khi không có Redis", v)
			}
		})
	}

	// HEAD chạy handler GET: 400 thân rỗng qua server thật (net/http bỏ thân
	// của HEAD như Node).
	srv := httptest.NewServer(h)
	defer srv.Close()
	req, err := http.NewRequest(http.MethodHead, srv.URL+"/api/v1/search/suggest?q=a", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || len(body) != 0 || resp.Header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("HEAD ?q=a = %d, thân %q, Content-Type %q; muốn 400 thân rỗng, JSON", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}
}

// Route search/popular trên router THẬT, không hạ tầng (spec SP1 §13.A2
// "HEAD, / cuối, biến thể"; KS1d Pp §5.1, Hd §1.3 — status và msg đã probe
// trên Nest :8100). Thứ tự của Nest: decode segment (400) → khớp route (404)
// → RateLimit và TokenBucket của @Public() (theo IP) → service; route không
// có DTO nên không có 400 validation.
//   - "/search/popular" (4 segment) không va "/search/suggest" hay "/search";
//     "/Search/Popular" không khớp route Go (qua proxy về Nest theo rule
//     `*`, ID-003); "//", "%00" ⇒ 404 như Nest; "%FF" ⇒ 400 decode.
//   - testDeps không có Redis nên request tới được service không trả 200 ở
//     đây: nhánh 200 (GET, HEAD, "/" cuối, query lạ, Bearer rác) ở
//     search_popular_integration_test.go.
func TestRouter_SearchPopular_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/search/popular":   "/api/v1/search/popular",
		"/api/v1/search/suggest":   "/api/v1/search/suggest",
		"/api/v1/search":           "/api/v1/search",
		"/api/v1/Search/Popular":   "",
		"/api/v1/search/popular/x": "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		method, path string
		code         int
		msg          string
	}{
		{http.MethodGet, "/api/v1/search/popular//", http.StatusNotFound, "Cannot GET /api/v1/search/popular//"},
		{http.MethodGet, "/api/v1/search//popular", http.StatusNotFound, "Cannot GET /api/v1/search//popular"},
		{http.MethodGet, "/api/v1/search/popular%00", http.StatusNotFound, "Cannot GET /api/v1/search/popular%00"},
		{http.MethodGet, "/api/v1/search/popular/%FF", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{http.MethodGet, "/api/v1/Search/Popular?x=1", http.StatusNotFound, "Cannot GET /api/v1/Search/Popular?x=1"},
		{http.MethodPost, "/api/v1/search/popular", http.StatusNotFound, "Cannot POST /api/v1/search/popular"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.code, want)
			}
			if v := rec.Header().Get("X-RateLimit-Limit"); v != "" {
				t.Errorf("X-RateLimit-Limit = %q trên %d", v, rec.Code)
			}
		})
	}
}

// Route /search trên router THẬT, không hạ tầng (spec SP1 §13.B "Luồng",
// "Differ và proxy"). Thứ tự của Nest: decode segment (400) → khớp route
// (404) → RateLimit và TokenBucket của @Public() (theo IP) → ValidationPipe
// (400) → service.
//   - "/search" là 3 segment: "/search/foo" không khớp (rule `*` của proxy,
//     Nest 404); "/" cuối cùng route; "/Search" không khớp route Go (ID-003).
//   - Route @Public() cấp lớp: không token hay Bearer rác đều không 401.
//   - testDeps không có Redis: Limiter và TokenBucket cho qua, không header
//     X-RateLimit-*; ES và Pool nil, nên chỉ ca 400 (không tới service) được
//     gọi. Nhánh 200/500 ở search_integration_test.go.
func TestRouter_Search_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/search":         "/api/v1/search",
		"/api/v1/Search":         "",
		"/api/v1/search/foo":     "",
		"/api/v1/search/suggest": "/api/v1/search/suggest",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		method, path, auth string
		code               int
		msg                string
	}{
		{http.MethodGet, "/api/v1/search", "", http.StatusBadRequest, "Query contains unsupported characters"},
		{http.MethodGet, "/api/v1/search/", "", http.StatusBadRequest, "Query contains unsupported characters"},
		{http.MethodGet, "/api/v1/search?q=soap&x=1", "Bearer rac", http.StatusBadRequest, "property x should not exist"},
		{http.MethodGet, "/api/v1/search/?q=soap&limit=0", "Bearer rac.rac.rac", http.StatusBadRequest, "limit must not be less than 1"},
		{http.MethodGet, "/api/v1/search?q[a]=soap", "", http.StatusBadRequest, "property q[a] should not exist"},
		{http.MethodGet, "/api/v1/search?q=soap&sort=x", "", http.StatusBadRequest,
			"sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating"},
		{http.MethodGet, "/api/v1/search/%FF?q=soap", "", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{http.MethodGet, "/api/v1/search/foo?q=soap", "", http.StatusNotFound, "Cannot GET /api/v1/search/foo?q=soap"},
		{http.MethodGet, "/api/v1/search//", "", http.StatusNotFound, "Cannot GET /api/v1/search//"},
		{http.MethodGet, "/api/v1/Search?q=soap", "", http.StatusNotFound, "Cannot GET /api/v1/Search?q=soap"},
		{http.MethodPost, "/api/v1/search?q=soap", "", http.StatusNotFound, "Cannot POST /api/v1/search?q=soap"},
	} {
		t.Run(tc.method+" "+tc.path+" "+tc.auth, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || httpxtest.Cu(rec.Body.String()) != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.code, want)
			}
			if v := rec.Header().Get("X-RateLimit-Limit"); v != "" {
				t.Errorf("X-RateLimit-Limit = %q khi không có Redis", v)
			}
		})
	}

	// HEAD chạy handler GET: 400 thân rỗng qua server thật.
	srv := httptest.NewServer(h)
	defer srv.Close()
	req, err := http.NewRequest(http.MethodHead, srv.URL+"/api/v1/search?q=soap&limit=0", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || len(body) != 0 || resp.Header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("HEAD limit=0 = %d, thân %q, Content-Type %q; muốn 400 thân rỗng, JSON", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}
}

// mountSearch đăng ký ĐÚNG MỘT việc ở pha 2 qua routerDeps.ChoPha2 — chờ bộ
// ghi search_log (spec SP1 §13.B) — và không đăng ký gì khi ChoPha2 nil
// (router_test). Chưa có lần ghi nào thì việc chờ trả nil ngay.
func TestMountSearch_DangKyChoPha2(t *testing.T) {
	d := testDeps()
	var ten []string
	var cho []func(context.Context) error
	d.ChoPha2 = func(tn string, f func(context.Context) error) {
		ten = append(ten, tn)
		cho = append(cho, f)
	}
	mountSearch(chi.NewRouter(), d, guards(d, d.Quyen))
	if !slices.Equal(ten, []string{"drain-search-log"}) {
		t.Fatalf("ChoPha2 nhận %q, muốn [drain-search-log]", ten)
	}
	ctx, huy := context.WithTimeout(context.Background(), time.Second)
	defer huy()
	if err := cho[0](ctx); err != nil {
		t.Errorf("chờ bộ ghi rỗng = %v", err)
	}
}

// mountIAM đăng ký ĐÚNG MỘT việc ở pha 2 — chờ bộ ghi audit (spec SP2 A36,
// hợp đồng 2a §2 Task 9: tên "drain-audit"); chưa có lần ghi nào thì việc chờ
// trả nil ngay. buildRouter đăng ký theo thứ tự mount: iam (trước catalog từ lát
// 3c, vì catalog/shop dùng bộ ghi audit của nó), search, rồi IPN mock của
// trading/payment. Các việc chờ độc lập nhau: thứ tự không đổi ngữ nghĩa drain.
func TestMountIAM_DangKyChoPha2(t *testing.T) {
	d := testDeps()
	var ten []string
	var cho []func(context.Context) error
	d.ChoPha2 = func(tn string, f func(context.Context) error) {
		ten = append(ten, tn)
		cho = append(cho, f)
	}
	mountIAM(chi.NewRouter(), d, guards(d, d.Quyen), rbac.New(rbac.Deps{Pool: d.Pool, Redis: d.Redis, Logger: d.Logger}))
	if !slices.Equal(ten, []string{"drain-audit"}) {
		t.Fatalf("ChoPha2 nhận %q, muốn [drain-audit]", ten)
	}
	ctx, huy := context.WithTimeout(context.Background(), time.Second)
	defer huy()
	if err := cho[0](ctx); err != nil {
		t.Errorf("chờ bộ ghi audit rỗng = %v", err)
	}

	ten = nil
	buildRouter(voiObsMoi(d))
	if muon := []string{"drain-audit", "drain-search-log", "drain-mock-payment"}; !slices.Equal(ten, muon) {
		t.Errorf("buildRouter: ChoPha2 nhận %q, muốn %q", ten, muon)
	}
}

// choSauHTTP (spec SP1 §13.B "search_log"; lifecycle): việc chờ đăng ký qua
// nó chạy ở pha 2 nhưng CHỈ SAU khi request HTTP đang bay đã xong (request
// còn bay vẫn gọi ghi), và pha 3 (đóng pool) chỉ chạy sau khi nó trả. Đồng
// hồ giả của synctest: pha 2 có budget 20 s nhưng không ngủ thật.
func TestChoSauHTTP_ChoHTTPRoiMoiChoBoGhi(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sd := lifecycle.NewShutdown(slog.New(slog.NewTextHandler(io.Discard, nil)))
		drain := lifecycle.NewDrainTracker()
		var mu sync.Mutex
		var su []string
		ghi := func(s string) {
			mu.Lock()
			defer mu.Unlock()
			su = append(su, s)
		}
		choSauHTTP(sd, drain)("drain-search-log", func(context.Context) error {
			ghi("chờ bộ ghi")
			return nil
		})
		sd.RegisterPhase3("pg-close", func(context.Context) error {
			ghi("pha 3")
			return nil
		})
		drain.Add(middleware.DrainSourceHTTP)
		xong := make(chan struct{})
		go func() {
			defer close(xong)
			_ = sd.Run(context.Background(), "SIGTERM")
		}()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		mu.Lock()
		truoc := slices.Clone(su)
		mu.Unlock()
		if len(truoc) != 0 {
			t.Errorf("request HTTP còn bay mà đã chạy %q", truoc)
		}
		drain.Done(middleware.DrainSourceHTTP)
		<-xong
		if muon := []string{"chờ bộ ghi", "pha 3"}; !slices.Equal(su, muon) {
			t.Errorf("thứ tự = %q, muốn %q", su, muon)
		}
	})
}

// redisDaDong: client trỏ vào cổng không ai nghe — Redis lỗi thật, không cần
// hạ tầng. Limiter fail-open với ZCARD = 0.
//
// Cổng 9 (discard) CỐ ĐỊNH, không phải "listen 127.0.0.1:0 rồi Close": cổng
// vừa đóng nằm trong dải cổng tạm, OS cấp lại được cho server giả của một
// package test chạy song song ⇒ nối nhầm (I-1 review cuối 1d.1). Cổng 9 nằm
// ngoài dải cổng tạm (Linux mặc định 32768–60999) nên không bao giờ được cấp
// như vậy; không tiến trình nào nghe cổng 9 trên máy dev lẫn runner CI —
// TestDiaChiESChet_TuChoiNgay (chạy cả ở -short) đỏ ngay nếu có.
func redisDaDong(t *testing.T) *goredis.Client {
	t.Helper()
	rdb := goredis.NewClient(&goredis.Options{Addr: strings.TrimPrefix(diaChiESChet, "http://"), MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// guards() dựng Verifier và Limiter từ config + Redis của routerDeps. Nối dây
// max/window kiểm KHÔNG cần hạ tầng: Redis đã đóng ⇒ fail-open với ZCARD = 0,
// và RATE_LIMIT_MAX = 0 ⇒ 0 >= 0 ⇒ 429 (Nest cũng vậy với limit 0). Message
// mang số giây từ RATE_LIMIT_WINDOW_MS = 1500 ⇒ "2 giây"; quên
// *time.Millisecond thì ra "0 giây".
func TestGuards_DungTuConfigVaRedisCuaDeps(t *testing.T) {
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Cfg.RateLimitMax = 0
	d.Cfg.RateLimitWindowMS = 1500
	d.Redis = redisDaDong(t)
	g := guards(d, d.Quyen)

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	rec := goiRouter(g.Protected()(ok), http.MethodGet, "/x")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Protected() không token = %d, muốn 401", rec.Code)
	}
	rec = goiRouter(g.Public()(ok), http.MethodGet, "/x")
	want := httpxtest.Loi(429, "Quá nhiều request. Vui lòng thử lại sau 2 giây.")
	if rec.Code != http.StatusTooManyRequests || httpxtest.BoCorrelation(rec.Body.String()) != want {
		t.Errorf("Public() = %d %s\nmuốn 429 %s", rec.Code, rec.Body.String(), want)
	}
}

// guards() dựng TokenBucket từ config + Redis của routerDeps (spec SP1 §13.2,
// SP2 §12.1 M2): đủ bốn bucket search/suggest/popular/login (tên lạ thì
// PublicTB panic lúc dựng route), và dùng d.Redis. Tên test giữ chữ "BaBucket"
// của lát 1d (sổ NB-025, ID-008 dẫn tên này); lát 2b thêm login vào vòng.
//
// Redis sập (redisDaDong: client trỏ địa chỉ chết, không thử lại) ⇒ go-redis
// "connection refused", không thuộc ba chuỗi fail-open của TokenBucket ⇒ 500
// (S52); Limiter (ngưỡng 100) fail-open cho qua trước đó. Phải là client trỏ
// địa chỉ chết, không phải nil: TokenBucket dựng với Redis nil thì cho qua
// (200), nên Redis nil không chứng minh guards() truyền đúng d.Redis.
func TestGuards_TokenBucketBaBucketVaRedisCuaDeps(t *testing.T) {
	d := testDeps()
	d.Cfg.ThrottlerFailOpen = true
	d.Redis = redisDaDong(t)
	g := guards(d, d.Quyen)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	want := httpxtest.Loi(500, "Internal server error")
	for _, name := range []string{"search", "suggest", "popular", "login"} {
		rec := goiRouter(g.PublicTB(name)(ok), http.MethodGet, "/x")
		if rec.Code != http.StatusInternalServerError || httpxtest.BoCorrelation(rec.Body.String()) != want {
			t.Errorf("PublicTB(%q) = %d %s\nmuốn 500 %s", name, rec.Code, rec.Body.String(), want)
		}
	}
}

// Proxy không import internal/platform/mirror (luật 9: proxy không kéo gì của
// api vào), nên tên header và độ dài tối thiểu của bí mật được khai HAI nơi.
// cmd/api là nơi duy nhất import được cả hai (mirrorDuocImport ở
// test/arch/policy_test.go) — khoá chúng bằng nhau ở đây. Lệch tên header là
// Go không bao giờ nhận ra bản mirror: mọi request mirror ZADD như thật.
func TestMirror_HangSoProxyTrungApi(t *testing.T) {
	if proxy.MirrorHeader != mirror.Header {
		t.Errorf("proxy.MirrorHeader = %q, mirror.Header = %q", proxy.MirrorHeader, mirror.Header)
	}
	if proxy.MinMirrorSecretLen != config.MinShadowMirrorSecretLen {
		t.Errorf("proxy.MinMirrorSecretLen = %d, config.MinShadowMirrorSecretLen = %d",
			proxy.MinMirrorSecretLen, config.MinShadowMirrorSecretLen)
	}
}

// assertViolations: got phải có đúng len(want) phần tử, phần tử i chứa
// want[i]. So chuỗi con để thông điệp giải thích có thể đổi mà không gãy test.
func assertViolations(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("số vi phạm = %d, muốn %d\n got: %q\nwant: %q", len(got), len(want), got, want)
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			t.Errorf("vi phạm [%d] = %q\nmuốn chứa %q", i, got[i], want[i])
		}
	}
}

// Echo X-Correlation-ID trên dây ở route auth (spec SP2 §18 mục 8): byte E9
// trong header request được echo nguyên byte E9 (latin1, như Express
// res.send), không phải C3 A9 — ở 401 của logout không token (Verifier, trước
// mọi lệnh Redis) và ở 404 route không khớp. Golden auth offline chỉ gửi id
// ASCII nên replay không phủ byte ≥ 0x80.
func TestRouter_CorrelationIDE9_EchoNguyenByte(t *testing.T) {
	srv := httptest.NewServer(buildRouter(testDeps()))
	t.Cleanup(srv.Close)
	for _, ca := range []struct {
		ten, dong string
		status    int
	}{
		{"logout-khong-token-401", "POST /api/v1/auth/logout HTTP/1.1\r\nContent-Length: 0\r\n", 401},
		{"route-404", "GET /api/v1/khong-co-route HTTP/1.1\r\n", 404},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			c, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(c, ca.dong+"Host: x\r\nX-Correlation-ID: req-\xe9\r\nConnection: close\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(c)
			if err != nil {
				t.Fatal(err)
			}
			dau, _, ok := bytes.Cut(b, []byte("\r\n\r\n"))
			if !ok {
				t.Fatalf("response thiếu dòng trống sau header: %q", b)
			}
			dau = append(dau, "\r\n"...)
			if muon := fmt.Sprintf("HTTP/1.1 %d ", ca.status); !bytes.HasPrefix(dau, []byte(muon)) {
				t.Errorf("dòng trạng thái %q, muốn %q…", dau[:min(len(dau), 20)], muon)
			}
			if !bytes.Contains(dau, []byte("\r\nX-Correlation-Id: req-\xe9\r\n")) {
				t.Errorf("header response không có X-Correlation-Id: 72 65 71 2d e9 (latin1):\n%q", dau)
			}
		})
	}
}
