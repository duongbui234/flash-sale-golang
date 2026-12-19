package ratelimit

// Integration test trên Redis THẬT — cùng instance, cùng DB index với NestJS
// (không mock). Đặt cạnh package (không ở test/integration) vì hai lẽ:
//   - test cần field chưa export (l.now) để cố định thời điểm và kiểm score
//     chính xác từng mili giây;
//   - test import internal/platform/mirror, mà test/arch (spec §4.3) chỉ cho
//     platform/middleware, platform/obs, platform/ratelimit và cmd/api import.
// `make test-int` phủ ./internal/... nên test này chạy cùng test/integration.
//
// Mọi key đều nằm dưới một path có hậu tố ngẫu nhiên: nhiều agent/test chạy
// song song trên cùng Redis, và key rate_limit:* của NestJS thật không bao giờ
// bị đụng tới.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// redisThat nối Redis THẬT theo config thật. Skip khi -short, Fatal khi thiếu
// env (cùng quy ước test/integration/helper_test.go).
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

// pathRieng trả một path không route nào của NestJS dùng, có hậu tố ngẫu nhiên.
func pathRieng(t *testing.T) string {
	return "/api/v1/__go-ratelimit-test-" + hauTo(t) + "/tree"
}

// donKey xoá keys khi test xong.
func donKey(t *testing.T, rdb *goredis.Client, keys ...string) {
	t.Helper()
	t.Cleanup(func() { _ = rdb.Del(context.Background(), keys...).Err() })
}

func loggerBo() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func yeuCau(path, remoteAddr string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = remoteAddr
	return r
}

// Pipeline khớp rate-limit.guard.ts:41-54: ZREMRANGEBYSCORE key 0 now-window
// (bao gồm cả mép) → ZCARD → ZADD key now "<now>-<6 ký tự base36>" → EXPIRE
// key ceil(window/1000)+1.
func TestLimiter_PipelineZSETVaTTL(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	path := pathRieng(t)
	key := appredis.Keys.RateLimit("192.0.2.10", path)
	donKey(t, rdb, key)

	now := clock.NowUTC().Truncate(time.Millisecond)
	ms := now.UnixMilli()
	l := New(rdb, 100, 60*time.Second, loggerBo(), func() time.Time { return now })

	if err := rdb.ZAdd(ctx, key,
		goredis.Z{Score: float64(ms - 60000 - 1), Member: "ngoai-cua-so"},
		goredis.Z{Score: float64(ms - 60000), Member: "dung-mep-cua-so"},
		goredis.Z{Score: float64(ms - 59999), Member: "trong-cua-so"},
	).Err(); err != nil {
		t.Fatalf("điền sẵn ZSET: %v", err)
	}

	if code, goi := goiQua(l, yeuCau(path, "192.0.2.10:5555")); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}

	zs, err := rdb.ZRangeWithScores(ctx, key, 0, -1).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(zs) != 2 {
		t.Fatalf("ZSET = %v, muốn đúng 2 phần tử (trong-cua-so + request vừa rồi)", zs)
	}
	if zs[0].Member != "trong-cua-so" || int64(zs[0].Score) != ms-59999 {
		t.Errorf("phần tử cũ còn lại = %v, muốn trong-cua-so @ %d", zs[0], ms-59999)
	}
	memberMoi := regexp.MustCompile(fmt.Sprintf(`^%d-[0-9a-z]{6}$`, ms))
	if m, _ := zs[1].Member.(string); !memberMoi.MatchString(m) || int64(zs[1].Score) != ms {
		t.Errorf("phần tử mới = %v, muốn member khớp %s và score %d", zs[1], memberMoi, ms)
	}

	pttl, err := rdb.PTTL(ctx, key).Result()
	if err != nil {
		t.Fatal(err)
	}
	if pttl <= 60*time.Second || pttl > 61*time.Second {
		t.Errorf("PTTL = %v, muốn trong (60s, 61s] (EXPIRE ceil(60000/1000)+1 = 61)", pttl)
	}
}

// Quyết định theo ZCARD đọc TRƯỚC ZADD: count >= max ⇒ 429 đúng message, và
// request bị 429 VẪN được ZADD (giống Nest, khảo sát KS-R1).
func TestLimiter_DuNguong_Tra429VanZADD(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	path := pathRieng(t)
	key := appredis.Keys.RateLimit("192.0.2.11", path)
	donKey(t, rdb, key)

	ms := clock.NowUTC().UnixMilli()
	if err := rdb.ZAdd(ctx, key,
		goredis.Z{Score: float64(ms - 2000), Member: "a"},
		goredis.Z{Score: float64(ms - 1000), Member: "b"},
	).Err(); err != nil {
		t.Fatalf("điền sẵn ZSET: %v", err)
	}
	l := New(rdb, 3, 60*time.Second, loggerBo(), nil)

	// ZCARD = 2 < 3 ⇒ qua; ZSET lên 3.
	if code, goi := goiQua(l, yeuCau(path, "192.0.2.11:1")); code != http.StatusOK || !goi {
		t.Fatalf("request thứ 3: status=%d goi=%v, muốn 200", code, goi)
	}

	// ZCARD = 3 >= 3 ⇒ 429, handler không chạy.
	goi := false
	h := l.Middleware()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { goi = true }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, yeuCau(path, "192.0.2.11:1"))
	if rec.Code != http.StatusTooManyRequests || goi {
		t.Fatalf("request thứ 4: status=%d goi=%v, muốn 429 và không gọi handler", rec.Code, goi)
	}
	want := httpxtest.Loi(429, "Quá nhiều request. Vui lòng thử lại sau 60 giây.")
	if got := rec.Body.String(); got != want {
		t.Errorf("body 429:\n got %s\nwant %s", got, want)
	}
	var env map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Errorf("body 429 không phải JSON: %v", err)
	}

	if n, err := rdb.ZCard(ctx, key).Result(); err != nil || n != 4 {
		t.Errorf("ZCARD sau 429 = %d (err %v), muốn 4 — request bị 429 vẫn phải ZADD", n, err)
	}
}

// Spec §4.4, §9.4: request mirror không tạo key rate_limit:* nào.
func TestLimiter_Mirror_KhongTaoKey(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	hau := hauTo(t)
	path := "/api/v1/__go-ratelimit-test-" + hau + "/tree"
	l := New(rdb, 100, 60*time.Second, loggerBo(), nil)

	req := yeuCau(path, "192.0.2.12:1")
	req.Header.Set("X-Forwarded-For", "203.0.113.12")
	req = req.WithContext(mirror.With(req.Context()))
	if code, goi := goiQua(l, req); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}

	var thay []string
	iter := rdb.Scan(ctx, 0, "rate_limit:*"+hau+"*", 1000).Iterator()
	for iter.Next(ctx) {
		thay = append(thay, iter.Val())
	}
	if err := iter.Err(); err != nil {
		t.Fatal(err)
	}
	if len(thay) > 0 {
		donKey(t, rdb, thay...)
		t.Errorf("request mirror tạo key: %v", thay)
	}
}

// testClaims khớp JwtPayload của jwt-auth.guard.ts:8-14.
type testClaims struct {
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	jwt.RegisteredClaims
}

// dangNhapGia tạo session:{sid} thật trong Redis và ký access token bằng
// JWT_SECRET thật, để authn.Verifier THẬT gắn user vào context.
func dangNhapGia(t *testing.T, rdb *goredis.Client, cfg *config.Config, sub string) string {
	t.Helper()
	sid := "go-ratelimit-test-sid-" + hauTo(t)
	key := appredis.Keys.Session(sid)
	if err := rdb.Set(context.Background(), key, "1", time.Minute).Err(); err != nil {
		t.Fatalf("tạo session: %v", err)
	}
	donKey(t, rdb, key)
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

// Subject: có user (đã qua authn) thì user.ID, không thì httpx.ClientIP — phần
// tử PHẢI NHẤT của XFF (rate-limit.guard.ts:25-27,41).
func TestLimiter_Subject_UserIDHoacIP(t *testing.T) {
	rdb, cfg := redisThat(t)
	ctx := context.Background()
	l := New(rdb, 100, 60*time.Second, loggerBo(), nil)

	t.Run("không user: IP phải nhất của XFF", func(t *testing.T) {
		path := pathRieng(t)
		keyIP := appredis.Keys.RateLimit("203.0.113.77", path)
		keyTrai := appredis.Keys.RateLimit("198.51.100.1", path)
		keySocket := appredis.Keys.RateLimit("10.0.0.1", path)
		donKey(t, rdb, keyIP, keyTrai, keySocket)

		req := yeuCau(path, "10.0.0.1:1")
		req.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.77")
		if code, _ := goiQua(l, req); code != http.StatusOK {
			t.Fatalf("status=%d, muốn 200", code)
		}
		if n, _ := rdb.Exists(ctx, keyIP).Result(); n != 1 {
			t.Errorf("thiếu key %s", keyIP)
		}
		if n, _ := rdb.Exists(ctx, keyTrai, keySocket).Result(); n != 0 {
			t.Errorf("có key theo IP trái nhất/socket — subject sai")
		}
	})

	t.Run("có user: user.ID", func(t *testing.T) {
		path := pathRieng(t)
		userID := "go-ratelimit-test-user-" + hauTo(t)
		keyUser := appredis.Keys.RateLimit(userID, path)
		keyIP := appredis.Keys.RateLimit("203.0.113.78", path)
		donKey(t, rdb, keyUser, keyIP)

		token := dangNhapGia(t, rdb, cfg, userID)
		h := authn.NewVerifier(cfg, rdb, nil).Middleware()(l.Middleware()(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })))
		req := yeuCau(path, "10.0.0.1:1")
		req.Header.Set("X-Forwarded-For", "203.0.113.78")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s, muốn 200", rec.Code, rec.Body.String())
		}
		if n, _ := rdb.Exists(ctx, keyUser).Result(); n != 1 {
			t.Errorf("thiếu key %s", keyUser)
		}
		if n, _ := rdb.Exists(ctx, keyIP).Result(); n != 0 {
			t.Errorf("có key theo IP %s dù request đã có user", keyIP)
		}
	})
}

// Key dùng r.URL.EscapedPath() (req.path thô của Express). RoutePath
// (internal/platform/middleware, đúng bản cmd/api dùng) chỉ đổi RoutePath của
// chi, không đổi r.URL, nên /tree/ có key RIÊNG dù cùng route với /tree —
// giống Nest.
func TestLimiter_PathCoGachCheoCuoi_KeyRieng(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	path := pathRieng(t)
	keyKhong := appredis.Keys.RateLimit("192.0.2.13", path)
	keyCo := appredis.Keys.RateLimit("192.0.2.13", path+"/")
	donKey(t, rdb, keyKhong, keyCo)

	l := New(rdb, 100, 60*time.Second, loggerBo(), nil)
	r := chi.NewRouter()
	r.Use(middleware.RoutePath)
	r.With(l.Middleware()).Get(path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	for _, p := range []string{path, path + "/"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, yeuCau(p, "192.0.2.13:1"))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status=%d, muốn 200 (RoutePath phải route được)", p, rec.Code)
		}
	}
	for _, k := range []string{keyKhong, keyCo} {
		if n, err := rdb.ZCard(ctx, k).Result(); err != nil || n != 1 {
			t.Errorf("ZCARD %s = %d (err %v), muốn 1", k, n, err)
		}
	}
}

func TestRedisHelper_DB15(t *testing.T) {
	rdb, _ := redisThat(t)
	if rdb.Options().DB != 15 {
		t.Fatalf("helper uses DB%d, want DB15", rdb.Options().DB)
	}
}
