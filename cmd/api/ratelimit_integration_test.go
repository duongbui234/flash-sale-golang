// cmd/api/ratelimit_integration_test.go
//
// Rate limit trên router THẬT (buildRouter) với Redis THẬT — cùng instance,
// cùng DB index với NestJS (không mock). Skip khi -short, Fatal khi thiếu env.
//
// Mỗi test dùng một IP ngẫu nhiên 10.x.y.z làm subject (qua RemoteAddr, không
// có XFF ⇒ httpx.ClientIP lấy host của RemoteAddr), nên key rate_limit:* của
// test không đụng key của NestJS thật hay của test chạy song song; t.Cleanup
// xoá key.
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// depsRedisThat: testDeps() với config thật (RATE_LIMIT_*, SHADOW_MIRROR_SECRET
// từ env) và Redis DB15 có khoá testredis. Pool/MQ/ES vẫn nil: các test ở đây không gọi tới
// handler cần chúng.
func depsRedisThat(t *testing.T) (routerDeps, *goredis.Client) {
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
	cfg.FeatureFlagsPubSubChannel = "ks3b-router-test"
	rdb := testredis.DB15(t)
	d := testDeps()
	d.Cfg, d.Redis = cfg, rdb
	return d, rdb
}

// ipRieng trả một IP 10.x.y.z ngẫu nhiên và, khi test xong, xoá mọi key rate
// limit của nó cho các path cho trước cùng mọi key TokenBucket tb:<tên>:<ip>
// (spec §13.2; KS1d Nn §5.4). Key tb không chứa path nên dọn theo mẫu; IP
// ngẫu nhiên nên mẫu chỉ khớp key của chính test.
func ipRieng(t *testing.T, rdb *goredis.Client, paths ...string) string {
	t.Helper()
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	ip := fmt.Sprintf("10.%d.%d.%d", b[0], b[1], b[2])
	t.Cleanup(func() {
		ctx := context.Background()
		for _, p := range paths {
			_ = rdb.Del(ctx, appredis.Keys.RateLimit(ip, p)).Err()
		}
		iter := rdb.Scan(ctx, 0, appredis.Keys.TokenBucket("*", ip), 1000).Iterator()
		for iter.Next(ctx) {
			_ = rdb.Del(ctx, iter.Val()).Err()
		}
	})
	return ip
}

// ipRieng dọn cả key TokenBucket tb:<tên>:<ip> của IP nó cấp, với mọi tên
// bucket, và không đụng key tb của IP khác — kể cả IP có đuôi trùng
// (1<ip> = 110.x.y.z: mẫu phải neo ở dấu ":" trước IP).
func TestIpRieng_DonKeyTokenBucket(t *testing.T) {
	_, rdb := depsRedisThat(t)
	ctx := context.Background()
	var keys []string
	var khac string
	dien := func(t *testing.T, k string) {
		t.Helper()
		if err := rdb.HSet(ctx, k, "tokens", "29", "updated", "1").Err(); err != nil {
			t.Fatalf("HSET %s: %v", k, err)
		}
		_ = rdb.PExpire(ctx, k, time.Minute).Err()
	}
	t.Run("cap-ip", func(t *testing.T) {
		ip := ipRieng(t, rdb)
		for _, name := range []string{"search", "suggest", "popular"} {
			keys = append(keys, appredis.Keys.TokenBucket(name, ip))
		}
		khac = appredis.Keys.TokenBucket("search", "1"+ip)
		for _, k := range append(keys, khac) {
			dien(t, k)
		}
	})
	// Cleanup của ipRieng đã chạy khi subtest xong.
	t.Cleanup(func() { _ = rdb.Del(context.Background(), khac).Err() })

	if n, err := rdb.Exists(ctx, keys...).Result(); err != nil || n != 0 {
		t.Errorf("sau cleanup của ipRieng: EXISTS %v = (%d, %v), muốn 0", keys, n, err)
	}
	if n, err := rdb.Exists(ctx, khac).Result(); err != nil || n != 1 {
		t.Errorf("ipRieng xoá nhầm %s: EXISTS = (%d, %v), muốn 1", khac, n, err)
	}
}

func goiTuIP(h http.Handler, path, ip string, hdr http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = ip + ":40000"
	for k, vs := range hdr {
		req.Header[k] = vs
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// RULING (báo cáo Track B ý 2): NestJS gắn RateLimitGuard làm APP_GUARD
// (app.module.ts:133-134); @Public() chỉ khiến JwtAuthGuard bỏ qua, KHÔNG miễn
// RateLimit — nên /health/* và /metrics cũng ZADD theo IP. buildMux bọc chúng
// bằng guard.Public(). Readiness đã lật để /health/ready và /health trả 503
// ngay, không chạm Pool/Redis/MQ/ES (Limiter vẫn chạy TRƯỚC handler).
func TestRouter_HealthVaMetrics_CoRateLimit(t *testing.T) {
	d, rdb := depsRedisThat(t)
	d.Readiness.MarkNotReady()
	h := buildRouter(d)
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/v1/health/live", http.StatusOK},
		{"/api/v1/health/ready", http.StatusServiceUnavailable},
		{"/api/v1/health", http.StatusServiceUnavailable},
		{"/api/v1/metrics", http.StatusOK},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ip := ipRieng(t, rdb, tc.path)
			rec := goiTuIP(h, tc.path, ip, nil)
			if rec.Code != tc.status {
				t.Fatalf("GET %s = %d, muốn %d: %s", tc.path, rec.Code, tc.status, rec.Body.String())
			}
			key := appredis.Keys.RateLimit(ip, tc.path)
			n, err := rdb.ZCard(context.Background(), key).Result()
			if err != nil || n != 1 {
				t.Errorf("ZCARD %s = (%d, %v), muốn 1 — route chưa bọc guard.Public()?", key, n, err)
			}
		})
	}
}

// Cây category bọc Public() (spec §9.4 "quá ngưỡng"): điền sẵn ZSET đủ
// RATE_LIMIT_MAX dòng trong cửa sổ ⇒ 429 đúng message, trước khi tới handler
// (Pool nil không bị chạm).
func TestRouter_CayCategory_QuaNguong429(t *testing.T) {
	d, rdb := depsRedisThat(t)
	const p = "/api/v1/categories/tree"
	ip := ipRieng(t, rdb, p)
	key := appredis.Keys.RateLimit(ip, p)

	now := clock.NowUTC().UnixMilli()
	zs := make([]goredis.Z, d.Cfg.RateLimitMax)
	for i := range zs {
		zs[i] = goredis.Z{Score: float64(now), Member: fmt.Sprintf("%d-dien-san-%d", now, i)}
	}
	if err := rdb.ZAdd(context.Background(), key, zs...).Err(); err != nil {
		t.Fatalf("điền sẵn ZSET: %v", err)
	}

	rec := goiTuIP(buildRouter(d), p, ip, nil)
	window := time.Duration(d.Cfg.RateLimitWindowMS) * time.Millisecond
	want := `{"success":false,"data":null,"msg":"` + ratelimit.Message(window) + `"}`
	if rec.Code != http.StatusTooManyRequests || !httpxtest.Khop(rec.Body.String(), want) {
		t.Errorf("GET %s = %d %s\nmuốn 429 %s", p, rec.Code, rec.Body.String(), want)
	}
}

// Request mang đúng dấu mirror (spec §4.4): router thật — mirror.Middleware
// trong middleware.Base với cfg.ShadowMirrorSecret, rồi Limiter — không tạo
// key nào. Đối chứng: cùng request không dấu thì có key.
func TestRouter_BanMirror_KhongTaoKeyRateLimit(t *testing.T) {
	d, rdb := depsRedisThat(t)
	h := buildRouter(d)
	const p = "/api/v1/health/live"
	ip := ipRieng(t, rdb, p)
	key := appredis.Keys.RateLimit(ip, p)
	ctx := context.Background()

	rec := goiTuIP(h, p, ip, http.Header{mirror.Header: {d.Cfg.ShadowMirrorSecret}})
	if rec.Code != http.StatusOK {
		t.Fatalf("mirror: GET %s = %d", p, rec.Code)
	}
	if n, err := rdb.Exists(ctx, key).Result(); err != nil || n != 0 {
		t.Fatalf("mirror: EXISTS %s = (%d, %v), muốn 0", key, n, err)
	}

	if rec := goiTuIP(h, p, ip, nil); rec.Code != http.StatusOK {
		t.Fatalf("thường: GET %s = %d", p, rec.Code)
	}
	if n, err := rdb.Exists(ctx, key).Result(); err != nil || n != 1 {
		t.Errorf("thường: EXISTS %s = (%d, %v), muốn 1", key, n, err)
	}
}
