package guard

// Test -short của ba bộ guard cho route ghi (spec SP2 §5.4, §5.5, §6.4; A35):
// PublicRL, ProtectedCSRF và bước JWTLai. Redis là client go-redis KHÔNG mạng
// (moRedisHook): hook trả lời mọi lệnh, không bao giờ gọi tiếp xuống kết nối
// (mẫu internal/search/cache_test.go), và ghi vết theo thứ tự gửi — kể cả
// từng lệnh của pipeline RateLimit — nên thứ tự guard đo được bằng chính vết
// lệnh. Cặp CSRF chỉ dùng chuỗi ASCII bằng nhau, thiếu hay lệch (hợp đồng 2a
// §2 Task 6: CSRF() còn được viết lại theo cookie-parser ở task khác).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

const (
	secretGhi = "test-secret-guard-ghi"
	msGhi     = int64(1790675283159) // 2026-09-29T09:48:03.159Z: token chỉ còn hạn theo đồng hồ tiêm
	uidGhi    = "user-guard-ghi"
	sidGhi    = "sid-guard-ghi"
	msgCSRF   = "CSRF token invalid or missing" // csrf.guard.ts:33
)

func dongHoGhi() time.Time { return time.UnixMilli(msGhi).UTC() }

// redisHook: client go-redis không mạng. get trả lời lần GET thứ lan (đếm
// từ 1) của key: goredis.Nil là key vắng, lỗi khác là Redis lỗi. ZCARD trả
// zcard; ZREMRANGEBYSCORE, ZADD trả 1; EXPIRE trả true. Lệnh khác ⇒ lỗi.
type redisHook struct {
	mu    sync.Mutex
	vet   [][]string
	dem   map[string]int
	get   func(key string, lan int) (string, error)
	zcard int64
}

// phienCon: session:<sid> còn ("1"), blocklist vắng — phiên hợp lệ.
func phienCon(key string, _ int) (string, error) {
	if strings.HasPrefix(key, "session:") {
		return "1", nil
	}
	return "", goredis.Nil
}

func moRedisHook(t *testing.T, get func(key string, lan int) (string, error), zcard int64) (*goredis.Client, *redisHook) {
	t.Helper()
	g := &redisHook{dem: map[string]int{}, get: get, zcard: zcard}
	// Addr là cổng chết: hook lỡ gọi tiếp thì lệnh lỗi ngay, không chạm Redis thật.
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	rdb.AddHook(g)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, g
}

func (g *redisHook) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (g *redisHook) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error { return g.traLoi(cmd) }
}

func (g *redisHook) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(_ context.Context, cmds []goredis.Cmder) error {
		var dau error
		for _, c := range cmds {
			if err := g.traLoi(c); err != nil && dau == nil {
				dau = err
			}
		}
		return dau
	}
}

func chuoiArg(a any) string {
	switch v := a.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return fmt.Sprint(v)
	}
}

func (g *redisHook) traLoi(cmd goredis.Cmder) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	lenh := []string{strings.ToUpper(cmd.Name())}
	for _, a := range cmd.Args()[1:] {
		lenh = append(lenh, chuoiArg(a))
	}
	g.vet = append(g.vet, lenh)
	var err error
	switch c := cmd.(type) {
	case *goredis.StringCmd:
		if lenh[0] != "GET" {
			err = fmt.Errorf("redisHook: lệnh chưa hỗ trợ %q", lenh)
			break
		}
		g.dem[lenh[1]]++
		var v string
		if v, err = g.get(lenh[1], g.dem[lenh[1]]); err == nil {
			c.SetVal(v)
		}
	case *goredis.IntCmd:
		if lenh[0] == "ZCARD" {
			c.SetVal(g.zcard)
		} else {
			c.SetVal(1)
		}
	case *goredis.BoolCmd:
		c.SetVal(true)
	default:
		err = fmt.Errorf("redisHook: lệnh chưa hỗ trợ %q", lenh)
	}
	if err != nil {
		cmd.SetErr(err)
	}
	return err
}

var reMember = regexp.MustCompile(`^([0-9]+)-[0-9a-z]{6}$`)

// lay trả vết dạng "LỆNH tham số…", member ZADD "<ms>-<6 ký tự>" thành
// "<ms>-*" (6 ký tự ngẫu nhiên).
func (g *redisHook) lay() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, 0, len(g.vet))
	for _, l := range g.vet {
		p := append([]string(nil), l...)
		if p[0] == "ZADD" && len(p) == 4 {
			p[3] = reMember.ReplaceAllString(p[3], "$1-*")
		}
		out = append(out, strings.Join(p, " "))
	}
	return out
}

func setGhi(rdb *goredis.Client) Set {
	return Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretGhi}, rdb, dongHoGhi),
		Limiter:  ratelimit.New(rdb, 100, time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)), dongHoGhi),
	}
}

func tokenGhi(t *testing.T) string {
	t.Helper()
	tok, err := testauth.MintAccess(secretGhi, uidGhi, "USER", sidGhi, dongHoGhi(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// yeuCauGhi: request tới mw; auth là giá trị Authorization (rỗng ⇒ không có),
// cookie và xsrf là giá trị XSRF-TOKEN và X-XSRF-TOKEN (rỗng ⇒ không có).
type yeuCauGhi struct{ method, path, auth, cookie, xsrf string }

func goiGhi(mw func(http.Handler) http.Handler, y yeuCauGhi) (*httptest.ResponseRecorder, bool) {
	vao := false
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		vao = true
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(y.method, y.path, nil)
	req.RemoteAddr = "10.0.0.1:5555"
	if y.auth != "" {
		req.Header.Set("Authorization", y.auth)
	}
	if y.cookie != "" {
		req.Header.Set("Cookie", authn.CSRFCookieName+"="+y.cookie)
	}
	if y.xsrf != "" {
		req.Header.Set(authn.CSRFHeaderName, y.xsrf)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, vao
}

// soVet: vết phải đúng muon, từng dòng.
func soVet(t *testing.T, g *redisHook, muon ...string) {
	t.Helper()
	if got := g.lay(); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("vết lệnh Redis:\n%s\nmuốn:\n%s", strings.Join(got, "\n"), strings.Join(muon, "\n"))
	}
}

func pipelineRL(subject, path, moc, expire string) []string {
	key := "rate_limit:" + subject + ":" + path
	return []string{
		"ZREMRANGEBYSCORE " + key + " 0 " + moc,
		"ZCARD " + key,
		"ZADD " + key + " 1790675283159 1790675283159-*",
		"EXPIRE " + key + " " + expire,
	}
}

func ghep(cac ...[]string) []string {
	var out []string
	for _, c := range cac {
		out = append(out, c...)
	}
	return out
}

var (
	jwtLuot = []string{"GET session:" + sidGhi, "GET blocklist:sid:" + sidGhi}
	rlUID   = pipelineRL(uidGhi, "/api/v1/auth/logout", "1790675223159", "61")
)

// PublicRL(max, window) = DecodePathParams → Limiter.Voi(max, window) →
// handler (spec SP2 §5.4: refresh @Public() @CsrfExempt() @RateLimit(20/60 s)).
// Không JWT: kể cả Bearer hợp lệ, không GET session và subject là IP. Không
// CSRF: POST không cặp CSRF vẫn tới handler. 429 theo ngưỡng và cửa sổ của
// route.
func TestPublicRL_ChiRateLimitTheoNguongCuaRoute(t *testing.T) {
	tok := tokenGhi(t)
	rlIP := pipelineRL("10.0.0.1", "/api/v1/auth/refresh", "1790675223159", "61")
	for _, tc := range []struct {
		ten    string
		max    int
		window time.Duration
		zcard  int64
		auth   string
		code   int
		msg    string
		vet    []string
	}{
		{"Bearer hợp lệ, không CSRF, ZCARD 19 ⇒ handler, subject IP", 20, time.Minute, 19, "Bearer " + tok, 200, "", rlIP},
		{"Bearer rác ⇒ không 401", 20, time.Minute, 0, "Bearer rac", 200, "", rlIP},
		{"ZCARD 20 ⇒ 429 của ngưỡng 20", 20, time.Minute, 20, "", 429, "Quá nhiều request. Vui lòng thử lại sau 60 giây.", rlIP},
		{"cửa sổ 30 s ⇒ message 30 giây, EXPIRE 31", 20, 30 * time.Second, 20, "", 429, "Quá nhiều request. Vui lòng thử lại sau 30 giây.",
			pipelineRL("10.0.0.1", "/api/v1/auth/refresh", "1790675253159", "31")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, g := moRedisHook(t, phienCon, tc.zcard)
			rec, vao := goiGhi(setGhi(rdb).PublicRL(tc.max, tc.window), yeuCauGhi{method: http.MethodPost, path: "/api/v1/auth/refresh", auth: tc.auth})
			if rec.Code != tc.code || vao != (tc.code == http.StatusOK) {
				t.Fatalf("status=%d vao=%v body=%s, muốn %d", rec.Code, vao, rec.Body.String(), tc.code)
			}
			if tc.msg != "" {
				if got := msg(t, rec); got != tc.msg {
					t.Errorf("msg = %q, muốn %q", got, tc.msg)
				}
			}
			soVet(t, g, tc.vet...)
		})
	}
}

// ProtectedCSRF() = DecodePathParams → JWT → RateLimit (mặc định, subject
// uid) → CSRF → handler, đúng ADR-001 và bảng lỗi logout của spec SP2 §5.5:
// 401 trước mọi lệnh RateLimit (không ZADD) dù CSRF đúng; 429 trước 403
// CSRF; 403 CSRF sau ZADD, handler không chạy; GET không cần cặp CSRF.
func TestProtectedCSRF_ThuTuJWTRateLimitCSRF(t *testing.T) {
	tok := tokenGhi(t)
	vetDu := ghep(jwtLuot, rlUID)
	const logout = "/api/v1/auth/logout"
	for _, tc := range []struct {
		ten   string
		get   func(string, int) (string, error)
		zcard int64
		y     yeuCauGhi
		code  int
		msg   string
		vet   []string
	}{
		{"không token, CSRF đúng ⇒ 401, không lệnh Redis", phienCon, 0,
			yeuCauGhi{http.MethodPost, logout, "", "abc", "abc"}, 401, "Token không tồn tại", nil},
		{"token rác, CSRF đúng ⇒ 401, không lệnh Redis", phienCon, 0,
			yeuCauGhi{http.MethodPost, logout, "Bearer rac", "abc", "abc"}, 401, "Token không hợp lệ", nil},
		{"phiên mất, CSRF đúng ⇒ 401, không ZADD", func(string, int) (string, error) { return "", goredis.Nil }, 0,
			yeuCauGhi{http.MethodPost, logout, "Bearer " + tok, "abc", "abc"}, 401, "Phiên đăng nhập đã bị thu hồi", []string{"GET session:" + sidGhi}},
		{"ZCARD 100, thiếu CSRF ⇒ 429 trước 403", phienCon, 100,
			yeuCauGhi{http.MethodPost, logout, "Bearer " + tok, "", ""}, 429, "Quá nhiều request. Vui lòng thử lại sau 60 giây.", vetDu},
		{"thiếu cặp CSRF ⇒ 403 sau ZADD", phienCon, 0,
			yeuCauGhi{http.MethodPost, logout, "Bearer " + tok, "", ""}, 403, msgCSRF, vetDu},
		{"chỉ cookie ⇒ 403", phienCon, 0,
			yeuCauGhi{http.MethodPost, logout, "Bearer " + tok, "abc", ""}, 403, msgCSRF, vetDu},
		{"chỉ header ⇒ 403", phienCon, 0,
			yeuCauGhi{http.MethodPost, logout, "Bearer " + tok, "", "abc"}, 403, msgCSRF, vetDu},
		{"cookie khác header ⇒ 403", phienCon, 0,
			yeuCauGhi{http.MethodPost, logout, "Bearer " + tok, "abc", "abd"}, 403, msgCSRF, vetDu},
		{"cặp CSRF bằng nhau ⇒ handler", phienCon, 0,
			yeuCauGhi{http.MethodPost, logout, "Bearer " + tok, "abc", "abc"}, 200, "", vetDu},
		{"DELETE cũng cần CSRF", phienCon, 0,
			yeuCauGhi{http.MethodDelete, logout, "Bearer " + tok, "", ""}, 403, msgCSRF, vetDu},
		{"GET không cần cặp CSRF", phienCon, 0,
			yeuCauGhi{http.MethodGet, logout, "Bearer " + tok, "", ""}, 200, "", vetDu},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, g := moRedisHook(t, tc.get, tc.zcard)
			rec, vao := goiGhi(setGhi(rdb).ProtectedCSRF(), tc.y)
			if rec.Code != tc.code || vao != (tc.code == http.StatusOK) {
				t.Fatalf("status=%d vao=%v body=%s, muốn %d", rec.Code, vao, rec.Body.String(), tc.code)
			}
			if tc.msg != "" {
				if got := msg(t, rec); got != tc.msg {
					t.Errorf("msg = %q, muốn %q", got, tc.msg)
				}
			}
			soVet(t, g, tc.vet...)
		})
	}
}

// ProtectedCSRF(JWTLai()) là guard của logout (spec SP2 §5.5, A35): Verifier
// chạy lần hai SAU CSRF, nên vết có 2× GET session và 2× GET blocklist, và
// lượt hai có thể từ chối sau ZADD — phiên bị xoá hay bị blocklist giữa hai
// lượt (Review Focus 1), Redis lỗi ở lượt hai ⇒ 500 (ID-006). CSRF sai thì
// lượt hai không chạy.
func TestProtectedCSRF_JWTLai_HaiLuotVerifier(t *testing.T) {
	tok := tokenGhi(t)
	dung := yeuCauGhi{http.MethodPost, "/api/v1/auth/logout", "Bearer " + tok, "abc", "abc"}
	for _, tc := range []struct {
		ten  string
		get  func(string, int) (string, error)
		y    yeuCauGhi
		code int
		msg  string
		vet  []string
	}{
		{"hai lượt đều qua ⇒ handler", phienCon, dung, 200, "", ghep(jwtLuot, rlUID, jwtLuot)},
		{"phiên bị xoá giữa hai lượt ⇒ 401 sau ZADD", func(k string, lan int) (string, error) {
			if strings.HasPrefix(k, "session:") && lan == 1 {
				return "1", nil
			}
			return "", goredis.Nil
		}, dung, 401, "Phiên đăng nhập đã bị thu hồi", ghep(jwtLuot, rlUID, jwtLuot[:1])},
		{"blocklist xuất hiện giữa hai lượt ⇒ 401 phiên ma", func(k string, lan int) (string, error) {
			if strings.HasPrefix(k, "session:") || lan == 2 {
				return "1", nil
			}
			return "", goredis.Nil
		}, dung, 401, "Token / Phiên đăng nhập đã bị thu hồi", ghep(jwtLuot, rlUID, jwtLuot)},
		{"Redis lỗi ở lượt hai ⇒ 500", func(k string, lan int) (string, error) {
			if lan == 2 {
				return "", errors.New("redis sập giữa hai lượt")
			}
			return phienCon(k, lan)
		}, dung, 500, "Internal server error", ghep(jwtLuot, rlUID, jwtLuot[:1])},
		{"CSRF sai ⇒ 403, lượt hai không chạy", phienCon,
			yeuCauGhi{http.MethodPost, "/api/v1/auth/logout", "Bearer " + tok, "abc", "abd"}, 403, msgCSRF, ghep(jwtLuot, rlUID)},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, g := moRedisHook(t, tc.get, 0)
			rec, vao := goiGhi(setGhi(rdb).ProtectedCSRF(JWTLai()), tc.y)
			if rec.Code != tc.code || vao != (tc.code == http.StatusOK) {
				t.Fatalf("status=%d vao=%v body=%s, muốn %d", rec.Code, vao, rec.Body.String(), tc.code)
			}
			if tc.msg != "" {
				if got := msg(t, rec); got != tc.msg {
					t.Errorf("msg = %q, muốn %q", got, tc.msg)
				}
			}
			soVet(t, g, tc.vet...)
		})
	}
}

// Bước cục bộ chạy SAU CSRF, đúng thứ tự truyền vào, mỗi bước dựng MỘT lần
// lúc gọi ProtectedCSRF và nhận chính Set đó; bước từ chối thì handler không
// chạy; CSRF sai thì không bước nào chạy.
func TestProtectedCSRF_BuocCucBoSauCSRF(t *testing.T) {
	rdb, _ := moRedisHook(t, phienCon, 0)
	s := setGhi(rdb)
	var thuTu []string
	dung := 0
	buoc := func(ten string, tuChoi bool) Buoc {
		return func(nhan Set) func(http.Handler) http.Handler {
			dung++
			if nhan.Verifier != s.Verifier || nhan.Limiter != s.Limiter {
				t.Errorf("bước %s nhận Set khác Set của ProtectedCSRF", ten)
			}
			return func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					thuTu = append(thuTu, ten)
					if tuChoi {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					next.ServeHTTP(w, r)
				})
			}
		}
	}
	tok := tokenGhi(t)
	dungCSRF := yeuCauGhi{http.MethodPost, "/api/v1/x", "Bearer " + tok, "abc", "abc"}

	mw := s.ProtectedCSRF(buoc("b1", false), buoc("b2", false))
	for i := 0; i < 2; i++ {
		thuTu = nil
		if rec, vao := goiGhi(mw, dungCSRF); rec.Code != http.StatusOK || !vao || strings.Join(thuTu, ",") != "b1,b2" {
			t.Fatalf("lượt %d: status=%d vao=%v thứ tự=%v, muốn 200, b1 rồi b2 rồi handler", i+1, rec.Code, vao, thuTu)
		}
	}
	if dung != 2 {
		t.Errorf("hai bước dựng %d lần qua 2 request, muốn 2 (mỗi bước một lần lúc gọi ProtectedCSRF)", dung)
	}

	thuTu = nil
	if rec, vao := goiGhi(s.ProtectedCSRF(buoc("chan", true), buoc("sau", false)), dungCSRF); rec.Code != http.StatusForbidden || vao ||
		strings.Join(thuTu, ",") != "chan" {
		t.Errorf("bước chặn: status=%d vao=%v thứ tự=%v, muốn 403 từ bước, bước sau và handler không chạy", rec.Code, vao, thuTu)
	}

	thuTu = nil
	if rec, vao := goiGhi(mw, yeuCauGhi{http.MethodPost, "/api/v1/x", "Bearer " + tok, "", ""}); rec.Code != http.StatusForbidden || vao ||
		len(thuTu) != 0 || msg(t, rec) != msgCSRF {
		t.Errorf("CSRF thiếu: status=%d vao=%v thứ tự=%v, muốn 403 CSRF, không bước nào chạy", rec.Code, vao, thuTu)
	}
}

// Param rỗng ⇒ 404 trước mọi guard của PublicRL và ProtectedCSRF(JWTLai()):
// không 401, không 403, không lệnh Redis (DecodePathParams ngoài cùng).
func TestGhi_ParamRong404TruocMoiGuard(t *testing.T) {
	rdb, g := moRedisHook(t, phienCon, 0)
	s := setGhi(rdb)
	mux := chi.NewRouter()
	mux.Use(middleware.RoutePath)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	mux.Route("/api/v1", func(r chi.Router) {
		r.With(s.PublicRL(20, time.Minute)).Post("/pub/{id}/x", ok)
		r.With(s.ProtectedCSRF(JWTLai())).Post("/bv/{id}/x", ok)
	})
	for _, p := range []string{"/api/v1/pub//x", "/api/v1/bv//x"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, p, nil))
		if rec.Code != http.StatusNotFound || msg(t, rec) != "Cannot POST "+p {
			t.Errorf("POST %s = %d %s, muốn 404 Cannot POST %s", p, rec.Code, rec.Body.String(), p)
		}
	}
	soVet(t, g)
}
