package guard

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// redisDaDong trả client trỏ vào một cổng vừa đóng: mọi lệnh lỗi ngay. Limiter
// chạm Redis ⇒ log warn (fail-open); không log ⇒ Limiter không chạy. Nhờ vậy
// thứ tự guard được đo mà không cần hạ tầng.
func redisDaDong(t *testing.T) *goredis.Client {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: addr, MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// setVaLog dựng Set với Verifier thật (Redis nil: request thiếu/hỏng token bị
// từ chối trước khi Verifier chạm Redis) và Limiter trên Redis đã đóng.
func setVaLog(t *testing.T) (Set, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	return Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: "test-secret"}, nil),
		Limiter:  ratelimit.New(redisDaDong(t), 100, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil))),
	}, &buf
}

func goi(mw func(http.Handler) http.Handler, auth string) (*httptest.ResponseRecorder, bool) {
	vao := false
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		vao = true
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, vao
}

func msg(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("body không phải envelope: %v; body=%s", err, rec.Body.String())
	}
	return env.Msg
}

// ADR-001: JWT chạy TRƯỚC RateLimit. Request bị 401 không bao giờ tới
// Limiter, nên không ZADD (khảo sát KS-R1: "Request 401 thì không ghi").
func TestProtected_401TruocRateLimit(t *testing.T) {
	for name, tc := range map[string]struct{ auth, msg string }{
		"thiếu token": {"", "Token không tồn tại"},
		"token rác":   {"Bearer rac", "Token không hợp lệ"},
	} {
		t.Run(name, func(t *testing.T) {
			s, log := setVaLog(t)
			rec, vao := goi(s.Protected(), tc.auth)
			if rec.Code != http.StatusUnauthorized || vao {
				t.Fatalf("status=%d vao=%v, muốn 401 và không gọi handler", rec.Code, vao)
			}
			if got := msg(t, rec); got != tc.msg {
				t.Errorf("msg = %q, muốn %q", got, tc.msg)
			}
			if log.Len() != 0 {
				t.Errorf("Limiter đã chạy (chạm Redis) dù authn trả 401:\n%s", log.String())
			}
		})
	}
}

// Public() = đúng Limiter: không chạy authn (token rác không bị 401), và
// Limiter thật sự chạy (chạm Redis đã đóng ⇒ warn, fail-open ⇒ 200).
func TestPublic_ChiRateLimit(t *testing.T) {
	s, log := setVaLog(t)
	rec, vao := goi(s.Public(), "Bearer rac")
	if rec.Code != http.StatusOK || !vao {
		t.Fatalf("status=%d vao=%v, muốn 200 — route public không qua authn", rec.Code, vao)
	}
	if !strings.Contains(log.String(), `"level":"WARN"`) {
		t.Errorf("Public() không chạy Limiter (không có warn Redis lỗi):\n%s", log.String())
	}
}

// muxGuard: router tổng hợp như buildMux (RoutePath ở cấp mux, Mount
// "/api/v1"), một route public và một route protected có param giữa path.
// Handler trả param đã decode.
func muxGuard(s Set) *chi.Mux {
	mux := chi.NewRouter()
	mux.Use(middleware.RoutePath)
	tra := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(chi.URLParam(r, "id"))) }
	mux.Route("/api/v1", func(r chi.Router) {
		r.With(s.Public()).Get("/pub/{id}/x", tra)
		r.With(s.Protected()).Get("/bv/{id}/x", tra)
	})
	return mux
}

// Thứ tự Nest (spec SP1 §11.4): decode/khớp route (400/404) → JwtAuthGuard
// (401) → RateLimit. Param rỗng giữa path là "không khớp route" ở Express:
// 404, không 401, không ZADD (probe KS1b "/api/v1/categories//breadcrumb").
func TestSet_ParamRong404TruocAuthnVaRateLimit(t *testing.T) {
	for _, p := range []string{"/api/v1/pub//x", "/api/v1/bv//x"} {
		t.Run(p, func(t *testing.T) {
			s, log := setVaLog(t)
			rec := httptest.NewRecorder()
			muxGuard(s).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s = %d %s, muốn 404", p, rec.Code, rec.Body.String())
			}
			if got, want := msg(t, rec), "Cannot GET "+p; got != want {
				t.Errorf("msg = %q, muốn %q", got, want)
			}
			if log.Len() != 0 {
				t.Errorf("Limiter đã chạy (chạm Redis) dù param rỗng:\n%s", log.String())
			}
		})
	}
}

// Public()/Protected() decode param đúng một lần trước handler; route
// protected vẫn 401 khi thiếu token (param hợp lệ).
func TestSet_DecodeParamTruocHandler(t *testing.T) {
	s, log := setVaLog(t)
	mux := muxGuard(s)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pub/%2541/x", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "%41" {
		t.Errorf("public %%2541 = %d %q, muốn 200 %q", rec.Code, rec.Body.String(), "%41")
	}
	if !strings.Contains(log.String(), `"level":"WARN"`) {
		t.Errorf("Public() không chạy Limiter sau DecodePathParams:\n%s", log.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bv/%2541/x", nil))
	if rec.Code != http.StatusUnauthorized || msg(t, rec) != "Token không tồn tại" {
		t.Errorf("protected không token = %d %s, muốn 401", rec.Code, rec.Body.String())
	}
}
