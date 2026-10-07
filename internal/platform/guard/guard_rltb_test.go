package guard

// Test -short của PublicRLTB (spec SP2 §12.1 M3): RateLimit với ngưỡng của
// route rồi TokenBucket, không JWT, không CSRF. Redis là cổng chết 127.0.0.1:9
// như setTB: Limiter fail-open kèm log warn, TokenBucket 500 — nên thứ tự đo
// được mà không cần hạ tầng. Bản trên Redis thật: TestPublicRLTB_ThuTu.

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// setRLTB dựng Set có Limiter (ngưỡng mặc định 100) và TokenBucket bucket
// "login" dựng từ CauHinhTokenBucket, cả hai trên Redis đã đóng; log chung.
func setRLTB(t *testing.T) (Set, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	lg := slog.New(slog.NewJSONHandler(&buf, nil))
	return Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: "test-secret"}, nil, nil),
		Limiter:  ratelimit.New(redisDaDong(t), 100, time.Minute, lg, nil),
		TB: ratelimit.NewTokenBucket(redisDaDong(t), ratelimit.CauHinhTokenBucket(&config.Config{
			ThrottlerFailOpen: true, ThrottlerLoginCap: 5, ThrottlerLoginRate: 0.083,
		}), lg, nil),
	}, &buf
}

// PublicRLTB(max, window, tên) = DecodePathParams → Limiter.Voi(max, window)
// → TB.Middleware(tên) → handler (login: auth.controller.ts:60-64):
//   - Bearer rác, POST không cặp CSRF: không 401, không 403; Limiter chạy
//     trước (log fail-open) rồi TokenBucket (Redis đóng ⇒ 500), handler không
//     chạy;
//   - ngưỡng của route, không phải ngưỡng mặc định: Voi(0, 30 s) ⇒ 429 với số
//     giây của window route; TokenBucket không chạy (không 500, không
//     X-RateLimit-*, không Retry-After);
//   - param rỗng ⇒ 404 trước RateLimit và TokenBucket (không log).
func TestPublicRLTB_RateLimitCuaRouteRoiTokenBucket(t *testing.T) {
	t.Run("RateLimit rồi TokenBucket, không JWT, không CSRF", func(t *testing.T) {
		s, log := setRLTB(t)
		rec, vao := goiGhi(s.PublicRLTB(5, time.Minute, "login"), yeuCauGhi{method: http.MethodPost, path: "/api/v1/auth/login", auth: "Bearer rac"})
		if rec.Code != http.StatusInternalServerError || vao || msg(t, rec) != "Internal server error" {
			t.Fatalf("= %d %s vao=%v, muốn 500 của TokenBucket, handler không chạy", rec.Code, rec.Body.String(), vao)
		}
		if !strings.Contains(log.String(), "rate limit: Redis lỗi, cho qua (fail-open)") {
			t.Errorf("Limiter không chạy trước TokenBucket:\n%s", log.String())
		}
	})
	t.Run("429 theo ngưỡng và cửa sổ của route, không tới TokenBucket", func(t *testing.T) {
		s, _ := setRLTB(t)
		rec, vao := goiGhi(s.PublicRLTB(0, 30*time.Second, "login"), yeuCauGhi{method: http.MethodPost, path: "/api/v1/auth/login"})
		if rec.Code != http.StatusTooManyRequests || vao || msg(t, rec) != "Quá nhiều request. Vui lòng thử lại sau 30 giây." {
			t.Fatalf("= %d %s vao=%v, muốn 429 của RateLimit (30 giây)", rec.Code, rec.Body.String(), vao)
		}
		for k := range rec.Header() {
			if strings.HasPrefix(strings.ToLower(k), "x-ratelimit") || k == "Retry-After" {
				t.Errorf("429 của RateLimit có header %s của TokenBucket", k)
			}
		}
	})
	t.Run("param rỗng ⇒ 404 trước mọi guard", func(t *testing.T) {
		s, log := setRLTB(t)
		mux := chi.NewRouter()
		mux.Use(middleware.RoutePath)
		mux.Route("/api/v1", func(r chi.Router) {
			r.With(s.PublicRLTB(5, time.Minute, "login")).Post("/pub/{id}/x", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			})
		})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/pub//x", nil))
		if rec.Code != http.StatusNotFound || msg(t, rec) != "Cannot POST /api/v1/pub//x" {
			t.Fatalf("= %d %s, muốn 404 Cannot POST /api/v1/pub//x", rec.Code, rec.Body.String())
		}
		if log.Len() != 0 {
			t.Errorf("RateLimit đã chạy dù param rỗng:\n%s", log.String())
		}
	})
	t.Run("bucket chưa khai ⇒ panic lúc dựng", func(t *testing.T) {
		s, _ := setRLTB(t)
		defer func() {
			if recover() == nil {
				t.Error("PublicRLTB với bucket lạ không panic")
			}
		}()
		s.PublicRLTB(5, time.Minute, "khong-co")
	})
}
