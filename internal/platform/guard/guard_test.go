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

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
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
