// cmd/api/csrf_router_test.go
//
// Luật CSRF cấp router của spec SP2 §3.4 ý 4 (A30), chạy trong
// `go test ./... -short` (không cần DB/Redis):
//
//	(c) mọi route chi.Walk thấy có method khác GET/HEAD và không thuộc
//	    csrfMienGo, gọi với JWT hợp lệ (phiên còn, không blocklist, RateLimit
//	    chưa chạm ngưỡng) mà KHÔNG có cặp CSRF, phải trả 403 "CSRF token
//	    invalid or missing". CsrfGuard của Nest là APP_GUARD toàn cục, opt-out
//	    bằng @CsrfExempt(); Go gắn CSRF theo route (guard.ProtectedCSRF), nên
//	    quên gắn ở Go là lộ route ghi — như luật (b) của router_test.go với
//	    JWT.
//	(d) csrfMienGo ⊆ csrfMienNest: Go chỉ được miễn CSRF ở route mà Nest
//	    cũng miễn. Từ lát 2c, csrfMienNest dựng từ nest-route-guards.json
//	    (luật (g) của test hợp đồng route↔guard, spec SP2 §13.1 M5).
//
// Hai chữ cái (c), (d) theo spec SP2; router_test.go có mục (c), (d) riêng
// của SP1 (golden, RoutePath + GetHead).
//
// Ở đây là hàm luật, test trên router THẬT (từ SP2 lát 2a Task 9: route ghi
// đầu tiên POST /api/v1/auth/logout; sàn số route đã xét ≥ 1 để luật không
// xanh rỗng), test "bắt được" trên router TỔNG HỢP (luật có răng) và luật (d)
// trên hai danh sách thật.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

// msgCSRFNest: thông điệp 403 của CsrfGuard (csrf.guard.ts:33; KS2 M4 §1.3,
// probe sống).
const msgCSRFNest = "CSRF token invalid or missing"

// csrfMienNest: route @CsrfExempt() của Nest, dựng từ nest-route-guards.json
// (p-route-guard.cjs trên dist dev; spec SP2 §13.1 M5 luật (g)) thay danh
// sách tay của lát 2a. Khoá theo "METHOD pattern" như chi.Walk in ra (":x" ⇒
// "{x}"), giá trị "<Controller>.<handler>" của Nest. Dev có đúng 5 route (KS2
// M4 §1.3; production còn 4 vì webhooks/mock chỉ mount khi NODE_ENV !==
// 'production').
func csrfMienNest(t *testing.T) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, x := range docBangNest(t) {
		if x.CsrfExempt {
			m[x.Method+" "+patternChiNest(x.Path)] = x.Controller + "." + x.Handler
		}
	}
	return m
}

// csrfMienGo: route Go có method khác GET/HEAD được phép KHÔNG qua CSRF (bọc
// guard.PublicRL hay guard.PublicRLTB thay vì ProtectedCSRF). Mỗi mục phải có
// trong csrfMienNest (luật (d)) và phải còn route trên router thật (không để
// mục thừa).
var csrfMienGo = map[string]string{
	"POST /api/v1/auth/refresh":      "internal/iam/auth/module.go Mount: guard.PublicRL(20, time.Minute) — Nest @CsrfExempt() (csrfMienNest)",
	"POST /api/v1/auth/login":        "internal/iam/auth/module.go Mount: guard.PublicRLTB(5, time.Minute, \"login\") — Nest @CsrfExempt() (csrfMienNest)",
	"POST /api/v1/webhooks/momo/ipn": "internal/trading/payment/module.go mountWebhook: guard.PublicRL(100, time.Second) — Nest @CsrfExempt() (csrfMienNest)",
	"POST /api/v1/webhooks/mock/ipn": "internal/trading/payment/module.go mountWebhook: guard.Public() — Nest @CsrfExempt() (csrfMienNest)",
	"POST /api/v1/auth/register":     "internal/iam/auth/module.go Mount: guard.PublicRL(10, time.Minute) — Nest @CsrfExempt() (csrfMienNest)",
}

// Danh tính và đồng hồ của luật (c): token ký bằng secretLuatCSRF ở mốc
// msLuatCSRF (đã qua so với đồng hồ thật, nên token chỉ còn hạn theo đồng hồ
// tiêm của depsLuatCSRF).
const (
	secretLuatCSRF = "csrf-router-test-secret"
	msLuatCSRF     = int64(1790675283159) // 2026-09-29T09:48:03.159Z
)

func dongHoLuatCSRF() time.Time { return time.UnixMilli(msLuatCSRF).UTC() }

// depsLuatCSRF: testDeps với JWT_SECRET và đồng hồ của luật (c), Redis là
// redisPhienGia. Router dựng từ deps này nhận token của tokenLuatCSRF.
func depsLuatCSRF(t *testing.T) routerDeps {
	t.Helper()
	d := testDeps()
	cfg := *d.Cfg
	cfg.JWTSecret = secretLuatCSRF
	d.Cfg, d.Now, d.Redis = &cfg, dongHoLuatCSRF, redisPhienGia(t)
	return d
}

// tokenLuatCSRF: access token hợp lệ (đúng dạng Nest ký, testauth) cho router
// dựng từ depsLuatCSRF.
func tokenLuatCSRF(t *testing.T) string {
	t.Helper()
	tok, err := testauth.MintAccess(secretLuatCSRF, "go-csrf-router-user", "USER", "go-csrf-router-sid", dongHoLuatCSRF(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// routeGhiThieuCSRF là luật (c) với csrfMienGo: gọi qua h mọi route của walked
// có method khác GET/HEAD và không thuộc csrfMienGo, với JWT hợp lệ của
// tokenLuatCSRF mà KHÔNG có cookie XSRF-TOKEN hay header X-XSRF-TOKEN; route
// nào không ra đúng 403 msgCSRFNest là vi phạm. h phải dựng từ depsLuatCSRF
// (secret, đồng hồ, Redis giả). Trả (vi phạm, số route đã xét).
func routeGhiThieuCSRF(t *testing.T, walked []walkedRoute, routes chi.Routes, h http.Handler) ([]string, int) {
	t.Helper()
	return routeGhiThieuCSRFVoi(t, walked, routes, h, csrfMienGo)
}

// routeGhiThieuCSRFVoi như routeGhiThieuCSRF với danh sách miễn cho trước (test
// tổng hợp).
func routeGhiThieuCSRFVoi(t *testing.T, walked []walkedRoute, routes chi.Routes, h http.Handler, mien map[string]string) ([]string, int) {
	t.Helper()
	tok := tokenLuatCSRF(t)
	var bad []string
	n := 0
	for _, w := range walked {
		if w.method == http.MethodGet || w.method == http.MethodHead {
			continue
		}
		if _, ok := mien[w.key()]; ok {
			continue
		}
		n++
		path, ok := samplePath(routes, w.method, w.pattern)
		if !ok {
			bad = append(bad, fmt.Sprintf(
				"%s: không dựng được path mẫu khớp đúng pattern này (đã thử %q) — thêm giá trị vào sampleParamValues",
				w.key(), sampleParamValues))
			continue
		}
		req := httptest.NewRequest(w.method, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := msgEnvelope(rec.Body.Bytes()); rec.Code != http.StatusForbidden || got != msgCSRFNest {
			bad = append(bad, fmt.Sprintf(
				"%s (gọi %s %s, JWT hợp lệ, không cặp CSRF): status %d msg %q, muốn 403 %q — route ghi phải bọc guard.ProtectedCSRF(…), hoặc vào csrfMienGo khi Nest có @CsrfExempt() (luật (d))",
				w.key(), w.method, path, rec.Code, got, msgCSRFNest))
		}
	}
	return bad, n
}

// msgEnvelope trả msg của envelope {success,data,msg}; thân không phải
// envelope ⇒ "".
func msgEnvelope(b []byte) string {
	var env struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(b, &env) != nil {
		return ""
	}
	return env.Msg
}

// mienKhongThuocNest là luật (d): mỗi mục của goMien không có trong nestMien
// là một vi phạm (sắp xếp).
func mienKhongThuocNest(goMien, nestMien map[string]string) []string {
	var bad []string
	for k := range goMien {
		if _, ok := nestMien[k]; !ok {
			bad = append(bad, fmt.Sprintf(
				"csrfMienGo có %q nhưng Nest không miễn CSRF route này (không có @CsrfExempt()) — Go chỉ được miễn ở route Nest cũng miễn",
				k))
		}
	}
	slices.Sort(bad)
	return bad
}

// redisPhienGia: client go-redis KHÔNG mạng cho luật (c) — hook trả lời sẵn
// và không bao giờ gọi tiếp xuống kết nối (mẫu internal/search/cache_test.go):
//   - GET session:<sid> ⇒ "1" (phiên còn); GET blocklist:sid:<sid> ⇒ nil;
//   - pipeline RateLimit: ZREMRANGEBYSCORE ⇒ 0, ZCARD ⇒ 0, ZADD ⇒ 1,
//     EXPIRE ⇒ true;
//   - EVALSHA của Lua token bucket (đúng SHA) ⇒ cho qua, còn 1 token;
//   - lệnh khác ⇒ lỗi, nên route chạm Redis ngoài các lệnh trên ra 500 và bị
//     luật báo.
//
// Addr là cổng chết 127.0.0.1:9: hook lỡ gọi tiếp thì lệnh lỗi ngay, không
// chạm Redis thật. truoc: hook chạy TRƯỚC hookPhienGia (go-redis gọi hook theo
// thứ tự thêm; hookPhienGia không gọi tiếp), vd bộ đếm lệnh của test hợp đồng
// route↔guard.
func redisPhienGia(t *testing.T, truoc ...goredis.Hook) *goredis.Client {
	t.Helper()
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	for _, h := range truoc {
		rdb.AddHook(h)
	}
	rdb.AddHook(hookPhienGia{})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

type hookPhienGia struct{}

func (hookPhienGia) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (hookPhienGia) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error { return traLoiPhienGia(cmd) }
}

func (hookPhienGia) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(_ context.Context, cmds []goredis.Cmder) error {
		var dau error
		for _, c := range cmds {
			if err := traLoiPhienGia(c); err != nil && dau == nil {
				dau = err
			}
		}
		return dau
	}
}

// phienGiaGanDay là giá trị session:<sid> của redisPhienGia.
var phienGiaGanDay = fmt.Sprintf(`{"lastAuthAt":%d}`, msLuatCSRF)

func traLoiPhienGia(cmd goredis.Cmder) error {
	ten := cmd.Name()
	var key string
	if a := cmd.Args(); len(a) > 1 {
		key, _ = a[1].(string)
	}
	var err error
	switch c := cmd.(type) {
	case *goredis.StringCmd:
		switch {
		case ten == "get" && strings.HasPrefix(key, "session:"):
			// Phiên có lastAuthAt = đồng hồ của luật (c): RequireRecentAuthGuard
			// (lát 3e) cho qua; Verifier chỉ cần giá trị khác rỗng.
			c.SetVal(phienGiaGanDay)
		case ten == "get" && strings.HasPrefix(key, "blocklist:sid:"):
			err = goredis.Nil
		default:
			err = fmt.Errorf("redisPhienGia: lệnh chưa hỗ trợ %v", cmd.Args())
		}
	case *goredis.IntCmd:
		switch ten {
		case "zremrangebyscore", "zcard":
			c.SetVal(0)
		case "zadd":
			c.SetVal(1)
		default:
			err = fmt.Errorf("redisPhienGia: lệnh chưa hỗ trợ %v", cmd.Args())
		}
	case *goredis.BoolCmd:
		if ten == "expire" {
			c.SetVal(true)
		} else {
			err = fmt.Errorf("redisPhienGia: lệnh chưa hỗ trợ %v", cmd.Args())
		}
	case *goredis.Cmd:
		if ten == "evalsha" && key == ratelimit.ShaLuaTokenBucket {
			c.SetVal([]any{int64(1), int64(1), int64(0)}) // cho qua, còn 1 token
		} else {
			err = fmt.Errorf("redisPhienGia: lệnh chưa hỗ trợ %v", cmd.Args())
		}
	default:
		err = fmt.Errorf("redisPhienGia: lệnh chưa hỗ trợ %v", cmd.Args())
	}
	if err != nil {
		cmd.SetErr(err)
	}
	return err
}

// redisPhienGia trả lời đúng phần mà Verifier và Limiter cần, không mở kết nối
// nào: phiên còn, blocklist vắng, pipeline RateLimit ZCARD 0, token bucket cho
// qua; lệnh hay script lạ thì lỗi.
func TestRedisPhienGia_TraLoiSanKhongMang(t *testing.T) {
	rdb := redisPhienGia(t)
	ctx := context.Background()
	if v, err := rdb.Get(ctx, "session:abc").Result(); err != nil || v != phienGiaGanDay {
		t.Errorf("GET session:abc = (%q, %v), muốn (%q, nil)", v, err, phienGiaGanDay)
	}
	if _, err := rdb.Get(ctx, "blocklist:sid:abc").Result(); err != goredis.Nil {
		t.Errorf("GET blocklist:sid:abc: err = %v, muốn redis.Nil", err)
	}
	pipe := rdb.Pipeline()
	pipe.ZRemRangeByScore(ctx, "rate_limit:u:/x", "0", "1")
	card := pipe.ZCard(ctx, "rate_limit:u:/x")
	pipe.ZAdd(ctx, "rate_limit:u:/x", goredis.Z{Score: 1, Member: "1-abcdef"})
	pipe.Expire(ctx, "rate_limit:u:/x", 61*time.Second)
	if _, err := pipe.Exec(ctx); err != nil || card.Val() != 0 {
		t.Errorf("pipeline RateLimit: err = %v, ZCARD = %d; muốn nil, 0", err, card.Val())
	}
	for ten, err := range map[string]error{
		"GET khác":    rdb.Get(ctx, "refresh_token:abc").Err(),
		"SET":         rdb.Set(ctx, "session:abc", "x", 0).Err(),
		"EVALSHA":     rdb.EvalSha(ctx, "0000", []string{"tb:x"}).Err(),
		"ZRANGE (lạ)": rdb.ZRange(ctx, "rate_limit:u:/x", 0, -1).Err(),
	} {
		if err == nil || !strings.Contains(err.Error(), "redisPhienGia: lệnh chưa hỗ trợ") {
			t.Errorf("%s: err = %v, muốn lỗi lệnh chưa hỗ trợ", ten, err)
		}
	}
}

// Luật (c) phải bắt được route ghi thiếu CSRF — router TỔNG HỢP với guard
// THẬT (guards(depsLuatCSRF)): ProtectedCSRF (có hay không bước cục bộ) ra
// 403 CSRF nên hợp lệ; Protected() (thiếu CSRF), route trần, route public
// không trong danh sách miễn, route 403 vì lý do khác đều bị bắt; GET và
// route trong danh sách miễn không xét; pattern không dựng được path mẫu thì
// báo, không im lặng bỏ qua.
func TestRouter_RouteGhiThieuCSRF_BatDuocRouteThieuCSRF(t *testing.T) {
	d := depsLuatCSRF(t)
	g := guards(d, d.Quyen)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	cam := func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteErr(w, nil, http.StatusForbidden, "Forbidden")
	}

	mux := chi.NewRouter()
	mux.Use(middleware.RoutePath)
	mux.Route("/api/v1", func(r chi.Router) {
		r.With(g.ProtectedCSRF()).Post("/a", ok)                      // đúng: 403 CSRF
		r.With(g.ProtectedCSRF(guard.JWTLai())).Put("/b/{id}", ok)    // đúng: 403 CSRF trước JWT lượt hai
		r.With(g.Protected()).Get("/c", ok)                           // GET: ngoài luật
		r.With(g.PublicRL(20, time.Minute)).Post("/auth/refresh", ok) // trong danh sách miễn: không xét
		r.With(g.Protected()).Post("/d", ok)                          // thiếu CSRF ⇒ 200 ⇒ bị bắt
		r.Delete("/e/{id}", ok)                                       // trần ⇒ 200 ⇒ bị bắt
		r.With(g.Protected()).Patch("/f", cam)                        // 403 nhưng không phải CSRF ⇒ bị bắt
		r.With(g.PublicRL(5, time.Minute)).Post("/auth/login", ok)    // public, không trong danh sách miễn ⇒ bị bắt
		r.With(g.ProtectedCSRF()).Post("/fx/{code:[A-Z]{3}}", ok)     // không giá trị mẫu nào khớp ⇒ báo
	})
	walked := walkRoutes(t, mux)

	bad, n := routeGhiThieuCSRFVoi(t, walked, mux, mux, map[string]string{"POST /api/v1/auth/refresh": "tổng hợp"})
	assertViolations(t, bad, []string{
		"DELETE /api/v1/e/{id} (gọi DELETE /api/v1/e/1, JWT hợp lệ, không cặp CSRF): status 200",
		`PATCH /api/v1/f (gọi PATCH /api/v1/f, JWT hợp lệ, không cặp CSRF): status 403 msg "Forbidden"`,
		"POST /api/v1/auth/login (gọi POST /api/v1/auth/login, JWT hợp lệ, không cặp CSRF): status 200",
		"POST /api/v1/d (gọi POST /api/v1/d, JWT hợp lệ, không cặp CSRF): status 200",
		"POST /api/v1/fx/{code:[A-Z]{3}}: không dựng được path mẫu",
	})
	if n != 7 {
		t.Errorf("số route đã xét = %d, muốn 7 (mọi route khác GET/HEAD, trừ một route miễn)", n)
	}

	// Hàm với csrfMienGo thật (miễn refresh, login và register — lát 2b) bỏ
	// thêm route login (router tổng hợp không có register): còn 4 vi phạm trên
	// 6 route.
	if bad, n := routeGhiThieuCSRF(t, walked, mux, mux); len(bad) != 4 || n != 6 {
		t.Errorf("routeGhiThieuCSRF (csrfMienGo thật) = %d vi phạm, %d route; muốn 4, 6:\n%s", len(bad), n, strings.Join(bad, "\n"))
	}
}

// Luật (c) trên router THẬT (spec SP2 §3.4 ý 4, A30): mọi route ghi của
// buildMux ngoài csrfMienGo — từ lát 2a là POST /api/v1/auth/logout
// (ProtectedCSRF(JWTLai())) — gọi với JWT hợp lệ mà thiếu cặp CSRF đều ra 403
// "CSRF token invalid or missing". Sàn: ít nhất 1 route đã xét (luật không
// xanh rỗng). Mỗi mục của csrfMienGo phải còn route trên router thật.
func TestRouter_RouteGhiThieuCSRF_RouterThat(t *testing.T) {
	d := depsLuatCSRF(t)
	mux := buildMux(d)
	walked := walkRoutes(t, mux)
	bad, n := routeGhiThieuCSRF(t, walked, mux, buildRouter(voiObsMoi(d)))
	for _, v := range bad {
		t.Error(v)
	}
	if n < 1 {
		t.Errorf("luật (c) xét %d route ghi trên router thật, muốn ≥ 1 (sàn chống xanh rỗng)", n)
	}
	co := map[string]bool{}
	for _, w := range walked {
		co[w.key()] = true
	}
	for k := range csrfMienGo {
		if !co[k] {
			t.Errorf("csrfMienGo có %q nhưng router thật không có route này — xoá mục thừa", k)
		}
	}
	t.Logf("luật (c): %d route ghi đã xét trên router thật, %d route miễn", n, len(csrfMienGo))
}

// Luật (d) phải bắt được route Go miễn CSRF mà Nest không miễn (kể cả route
// auth khác refresh/login/register).
func TestRouter_MienCSRF_BatDuocMienNgoaiNest(t *testing.T) {
	goMien := map[string]string{
		"POST /api/v1/auth/refresh": "tổng hợp",
		"POST /api/v1/orders":       "tổng hợp",
		"POST /api/v1/auth/logout":  "tổng hợp",
	}
	assertViolations(t, mienKhongThuocNest(goMien, csrfMienNest(t)), []string{
		`csrfMienGo có "POST /api/v1/auth/logout"`,
		`csrfMienGo có "POST /api/v1/orders"`,
	})
}

// Luật (d) trên hai danh sách thật; csrfMienNest (từ nest-route-guards.json)
// đúng 5 route của dev.
func TestRouter_MienCSRFGo_TapConNest(t *testing.T) {
	nest := csrfMienNest(t)
	for _, v := range mienKhongThuocNest(csrfMienGo, nest) {
		t.Error(v)
	}
	if len(nest) != 5 {
		t.Errorf("csrfMienNest có %d route, muốn đúng 5 route @CsrfExempt() của dev (KS2 M4 §1.3)", len(nest))
	}
}
