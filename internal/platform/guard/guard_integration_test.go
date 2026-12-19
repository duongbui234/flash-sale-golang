package guard

// Integration test trên Redis THẬT (không mock): thứ tự guard đo bằng chính
// key Limiter ghi. Đặt cạnh package, cùng lẽ với
// internal/platform/ratelimit/ratelimit_integration_test.go. Mọi key nằm dưới
// path có hậu tố ngẫu nhiên vì nhiều agent chạy song song trên cùng Redis.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

func redisThat(t *testing.T) (*goredis.Client, *config.Config) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("REDIS_HOST") == "" {
		t.Fatal("REDIS_HOST chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	rdb := testredis.DB15(t)
	return rdb, cfg
}

func hauTo(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return hex.EncodeToString(b)
}

// keysCuaPath trả mọi key rate_limit:* có chứa hậu tố hau, và dọn chúng khi
// test xong.
func keysCuaPath(t *testing.T, rdb *goredis.Client, hau string) []string {
	t.Helper()
	ctx := context.Background()
	var keys []string
	iter := rdb.Scan(ctx, 0, "rate_limit:*"+hau+"*", 1000).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		t.Fatal(err)
	}
	if len(keys) > 0 {
		t.Cleanup(func() { _ = rdb.Del(context.Background(), keys...).Err() })
	}
	return keys
}

type testClaims struct {
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	jwt.RegisteredClaims
}

// dangNhapGia tạo session:{sid} thật và ký access token bằng JWT_SECRET thật.
func dangNhapGia(t *testing.T, rdb *goredis.Client, cfg *config.Config, sub string) string {
	t.Helper()
	sid := "go-guard-test-sid-" + hauTo(t)
	key := appredis.Keys.Session(sid)
	if err := rdb.Set(context.Background(), key, "1", time.Minute).Err(); err != nil {
		t.Fatalf("tạo session: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, testClaims{
		Role: "USER", SID: sid, TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sub,
			ExpiresAt: jwt.NewNumericDate(clock.NowUTC().Add(time.Hour)),
		},
	}).SignedString([]byte(cfg.JWTSecret))
	if err != nil {
		t.Fatalf("ký token: %v", err)
	}
	return raw
}

func setThat(rdb *goredis.Client, cfg *config.Config) Set {
	return Set{
		Verifier: authn.NewVerifier(cfg, rdb, nil),
		Limiter:  ratelimit.New(rdb, 100, 60*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)), nil),
	}
}

func goiThat(mw func(http.Handler) http.Handler, path, auth string) *httptest.ResponseRecorder {
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = "10.0.0.1:1"
	req.Header.Set("X-Forwarded-For", "203.0.113.90")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// 401 xảy ra trước rate limit: không có key rate_limit:* nào được tạo.
func TestProtected_401KhongZADD(t *testing.T) {
	rdb, cfg := redisThat(t)
	s := setThat(rdb, cfg)
	for name, auth := range map[string]string{"thiếu token": "", "token rác": "Bearer rac"} {
		t.Run(name, func(t *testing.T) {
			hau := hauTo(t)
			rec := goiThat(s.Protected(), "/api/v1/__go-guard-test-"+hau, auth)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d, muốn 401", rec.Code)
			}
			if keys := keysCuaPath(t, rdb, hau); len(keys) > 0 {
				t.Errorf("request 401 vẫn ZADD: %v", keys)
			}
		})
	}
}

// Protected() chạy authn NGOÀI RateLimit: Limiter thấy user nên key theo
// user.ID, không theo IP. Đảo thứ tự thì Limiter chạy trước khi có user và
// key sẽ theo IP.
func TestProtected_AuthnTruocRateLimit(t *testing.T) {
	rdb, cfg := redisThat(t)
	s := setThat(rdb, cfg)
	hau := hauTo(t)
	path := "/api/v1/__go-guard-test-" + hau
	userID := "go-guard-test-user-" + hau

	rec := goiThat(s.Protected(), path, "Bearer "+dangNhapGia(t, rdb, cfg, userID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s, muốn 200", rec.Code, rec.Body.String())
	}
	keys := keysCuaPath(t, rdb, hau)
	if want := appredis.Keys.RateLimit(userID, path); len(keys) != 1 || keys[0] != want {
		t.Errorf("key = %v, muốn đúng [%s]", keys, want)
	}
}

// Public() không chạy authn: kể cả gửi token hợp lệ, subject vẫn là IP — giống
// jwt-auth.guard.ts:35 return trước khi gán req.user cho route @Public.
func TestPublic_LuonDungIP(t *testing.T) {
	rdb, cfg := redisThat(t)
	s := setThat(rdb, cfg)
	hau := hauTo(t)
	path := "/api/v1/__go-guard-test-" + hau

	rec := goiThat(s.Public(), path, "Bearer "+dangNhapGia(t, rdb, cfg, "go-guard-test-user-"+hau))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, muốn 200", rec.Code)
	}
	keys := keysCuaPath(t, rdb, hau)
	if want := appredis.Keys.RateLimit("203.0.113.90", path); len(keys) != 1 || keys[0] != want {
		t.Errorf("key = %v, muốn đúng [%s]", keys, want)
	}
}

// PublicTB trên Redis thật (spec §13.2): request thường ghi CẢ key rate_limit
// (ZADD) lẫn key tb (Lua), header theo IP phải nhất của XFF, token rác không
// 401. RateLimit chạm ngưỡng thì 429 của RateLimit đứng trước: hash tb không
// đổi và không có header X-RateLimit-* (KS1d Nn TB-2 sửa, ý 6).
func TestPublicTB_RedisThat_RateLimitRoiTokenBucket(t *testing.T) {
	rdb, cfg := redisThat(t)
	ctx := context.Background()
	hau := hauTo(t)
	name := "__go-guard-tb-" + hau
	lg := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := Set{
		Verifier: authn.NewVerifier(cfg, rdb, nil),
		Limiter:  ratelimit.New(rdb, 2, 60*time.Second, lg, nil),
		TB: ratelimit.NewTokenBucket(rdb, ratelimit.TokenBucketConfig{
			FailOpen: true,
			Buckets:  map[string]ratelimit.Bucket{name: {Anon: ratelimit.HanMuc{Capacity: 30, Rate: 0.5}}},
		}, lg, nil),
	}
	path := "/api/v1/__go-guard-test-" + hau
	keyTB := appredis.Keys.TokenBucket(name, "203.0.113.90")
	t.Cleanup(func() { _ = rdb.Del(context.Background(), keyTB).Err() })

	for i := 1; i <= 2; i++ {
		rec := goiThat(s.PublicTB(name), path, "Bearer rac")
		if rec.Code != http.StatusOK {
			t.Fatalf("lần %d: status=%d body=%s, muốn 200", i, rec.Code, rec.Body.String())
		}
		if got := rec.Header()["X-RateLimit-Remaining"]; len(got) != 1 || got[0] != strconv.Itoa(30-i) {
			t.Errorf("lần %d: X-RateLimit-Remaining = %q, muốn [%q]", i, got, strconv.Itoa(30-i))
		}
	}
	if keys := keysCuaPath(t, rdb, hau); len(keys) != 1 || keys[0] != appredis.Keys.RateLimit("203.0.113.90", path) {
		t.Fatalf("key rate_limit = %v, muốn đúng một key theo IP 203.0.113.90", keys)
	}
	truoc, err := rdb.HGetAll(ctx, keyTB).Result()
	if err != nil || len(truoc) != 2 {
		t.Fatalf("HGETALL %s = (%v, %v), muốn hash tokens/updated", keyTB, truoc, err)
	}

	rec := goiThat(s.PublicTB(name), path, "")
	if rec.Code != http.StatusTooManyRequests || rec.Body.String() != httpxtest.Loi(429, ratelimit.Message(60*time.Second)) {
		t.Fatalf("lần 3: = %d %s, muốn 429 của RateLimit", rec.Code, rec.Body.String())
	}
	if got := rec.Header()["X-RateLimit-Limit"]; got != nil {
		t.Errorf("429 của RateLimit có X-RateLimit-Limit = %q", got)
	}
	sau, err := rdb.HGetAll(ctx, keyTB).Result()
	if err != nil || sau["tokens"] != truoc["tokens"] || sau["updated"] != truoc["updated"] {
		t.Errorf("hash tb đổi sau 429 của RateLimit: trước %v, sau %v (%v)", truoc, sau, err)
	}
}

func TestRedisHelper_DB15(t *testing.T) {
	rdb, _ := redisThat(t)
	if rdb.Options().DB != 15 {
		t.Fatalf("helper uses DB%d, want DB15", rdb.Options().DB)
	}
}
