// cmd/api/router_test.go
//
// Hai luật cấp router của ADR-004 §3 ý 5, chạy trong `go test ./... -short`
// (không cần DB/Redis/RabbitMQ/ES):
//
//	(a) chi.Walk phải thấy MỌI rule mode shadow/go trong routes.yaml —
//	    shadowproxy đẩy traffic sang Go theo routes.yaml, route Go thiếu
//	    nghĩa là client (go) hoặc differ (shadow) nhận 404.
//	(b) mọi route chi.Walk thấy, trừ publicRoutes, phải trả 401 khi thiếu
//	    token — Go gắn authn theo kiểu OPT-IN (authn.Verifier.Middleware),
//	    ngược với NestJS (JwtAuthGuard là APP_GUARD toàn cục, opt-out bằng
//	    @Public()), nên quên gắn ở Go là lộ route. Test này là cơ chế tự động
//	    mà comment ở internal/platform/authn/middleware.go nói là còn thiếu.
//
// Mỗi luật có một test trên router THẬT và một test "bắt được" trên input
// TỔNG HỢP: hiện routes.yaml chỉ có "* → nest" và mọi route Go đều public,
// nên test trên router thật đang xanh một cách rỗng — test tổng hợp chứng
// minh luật có răng.
package main

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

// routesYAML là routes.yaml THẬT ở gốc repo — đúng file shadowproxy nạp.
const routesYAML = "../../routes.yaml"

// publicRoutes: route Go được phép KHÔNG gắn authn, khoá theo "METHOD
// pattern" đúng như chi.Walk in ra. Mỗi dòng PHẢI có bằng chứng @Public()
// bên NestJS (backend/src/...). Mục nào không còn route tương ứng làm test
// đỏ (stalePublic) — danh sách này không được thành giấy phép cho route
// tương lai trùng tên.
var publicRoutes = map[string]string{
	"GET /api/v1/health/live":  "health/health.controller.ts:34 @Public() live()",
	"GET /api/v1/health/ready": "health/health.controller.ts:48 @Public() ready()",
	// NestJS: GET /api/v1/health. chi.Walk in "/health/" vì health mount
	// bằng r.Route("/health") + Get("/") — giữ nguyên tới P5 (ADR-004 §6).
	"GET /api/v1/health/": "health/health.controller.ts:81 @Public() legacy()",
	"GET /api/v1/metrics": "observability/metrics.controller.ts:22 @Public() — Prometheus scraper không có JWT",
}

// sampleParamValues: giá trị thử lần lượt cho mỗi path param khi dựng path
// mẫu. Giá trị được chấp nhận khi chi route path mẫu về ĐÚNG pattern đang
// kiểm (Find), nên param có regex ({id:[0-9]+}) vẫn dựng được.
var sampleParamValues = []string{"1", "00000000-0000-4000-8000-000000000001", "x"}

// testDeps dựng routerDeps KHÔNG có hạ tầng thật: Pool/Redis/MQ/ES = nil.
// Hợp lệ vì Mount chỉ đăng ký route (không chạm dependency), và handler chỉ
// chạm dependency khi được gọi — test không gọi handler của route public.
func testDeps() routerDeps {
	return routerDeps{
		Cfg:       &config.Config{Env: "test", FrontendURL: "http://localhost:3000"},
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Drain:     lifecycle.NewDrainTracker(),
		Obs:       obs.New(),
		Readiness: lifecycle.NewReadiness(),
	}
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

// shapeOf chuẩn hoá một path về "hình dạng" để so rule routes.yaml với
// pattern chi: bỏ "/" hai đầu rồi tách segment — ĐÚNG như proxy.Table.Mode
// (strings.Trim(path, "/")), vì câu hỏi là "path proxy đẩy sang Go có route
// Go không" — và mọi segment trọn vẹn dạng {…} (proxy: {id}; chi: {id} hay
// {id:regex}) thành "{}", vì tên param hai bên không cần trùng.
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

// uncoveredRules trả mỗi rule mode shadow/go mà router KHÔNG có route cùng
// method và cùng hình dạng path (shapeOf). So khớp CHẶT: placeholder chỉ
// khớp placeholder — rule "GET /x/{id}" không được coi là phủ bởi route
// literal "GET /x/live", vì proxy sẽ đẩy mọi /x/<bất kỳ> sang Go.
func uncoveredRules(rules []proxy.Rule, walked []walkedRoute) []string {
	have := make(map[string]bool, len(walked))
	for _, w := range walked {
		have[w.method+" "+shapeOf(w.pattern)] = true
	}
	var bad []string
	for _, r := range rules {
		if r.Mode == proxy.ModeNest {
			continue // Go không cần có route này
		}
		if r.Match == "*" {
			// Judgement call: "*" → shadow/go đẩy MỌI path sang Go, Walk không
			// chứng minh được router phủ "mọi path". Báo đỏ thay vì bỏ qua im
			// lặng — ai tới trạng thái đó phải sửa luật này có chủ đích.
			bad = append(bad, fmt.Sprintf(
				"rule %q mode %s: wildcard đẩy MỌI path sang Go, chi.Walk không đối chiếu được — liệt kê rule cụ thể",
				r.Match, r.Mode))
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
// param điền giá trị mẫu) qua h và trả các route không ra 401. routes là cây
// chi mà walked lấy từ đó (dùng để dựng path mẫu); h là handler nhận request.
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
		if rec.Code != http.StatusUnauthorized {
			bad = append(bad, fmt.Sprintf(
				"%s (gọi %s %s không token): status %d, muốn 401 — route không public phải gắn authn.Verifier.Middleware(), hoặc thêm vào publicRoutes kèm bằng chứng @Public() bên NestJS",
				w.key(), w.method, path, rec.Code))
		}
	}
	return bad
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

	for _, v := range uncoveredRules(tbl.Rules(), walked) {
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
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "*"
  mode: nest
`,
			want: []string{`"GET /api/v1/products/{id}" mode go`},
		},
		{
			name: "sai method so với route đã mount",
			yaml: `
- match: "POST /api/v1/health/live"
  mode: shadow
`,
			want: []string{`"POST /api/v1/health/live" mode shadow`},
		},
		{
			name: "placeholder không được coi là phủ bởi route literal",
			yaml: `
- match: "GET /api/v1/health/{kind}"
  mode: go
`,
			want: []string{`"GET /api/v1/health/{kind}" mode go`},
		},
		{
			name: "wildcard go không đối chiếu được bằng Walk",
			yaml: `
- match: "*"
  mode: go
`,
			want: []string{`"*" mode go`},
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
			assertViolations(t, uncoveredRules(tbl.Rules(), walked), tc.want)
		})
	}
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
	for _, v := range routesWithoutAuthn(walked, mux, buildRouter(d), publicRoutes) {
		t.Error(v)
	}
	for _, v := range stalePublic(walked, publicRoutes) {
		t.Error(v)
	}
}

// Luật (b) phải bắt được route không public mà không gắn authn — chạy trên
// một router TỔNG HỢP, với authn.Verifier THẬT cho các route có bảo vệ.
func TestRouter_RouteKhongPublicTra401_BatDuocRouteThieuAuthn(t *testing.T) {
	// Redis nil: request thiếu token bị từ chối trước khi Verifier chạm Redis.
	guard := authn.NewVerifier(&config.Config{JWTSecret: "test-secret"}, nil).Middleware()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

	mux := chi.NewRouter()
	mux.Get("/api/v1/health/live", ok)                            // public
	mux.Get("/api/v1/secret/{id}", ok)                            // KHÔNG public, KHÔNG authn → phải bị bắt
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
		"GET /api/v1/secret/{id} (gọi GET /api/v1/secret/1 không token): status 200, muốn 401",
	})
	assertViolations(t, stalePublic(walked, public), []string{
		`"GET /api/v1/ghost"`,
	})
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
