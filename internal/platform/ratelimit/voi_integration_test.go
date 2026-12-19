package ratelimit

// Integration test của Voi trên Redis THẬT, logical DB 15 (testredis.DB15:
// khoá file chung, FLUSHDB đầu và cuối; hợp đồng 2a §0 "Redis DB 15"), nên
// key cố định được và không ghi gì vào DB của Nest. Skip khi -short.

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Spec SP2 §6.4 trên Redis thật: ngưỡng của route (Voi) và ngưỡng mặc định
// (Middleware) đếm trên CÙNG ZSET rate_limit:<ip>:<path>, request bị 429 vẫn
// ZADD, và EXPIRE theo cửa sổ của lượt vừa chạy — như rate-limit.guard.ts
// (key không mang ngưỡng, EXPIRE windowSec + 1 mỗi lượt).
func TestVoi_RedisThat_NguongRiengCungKey(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	now := time.UnixMilli(1790675283159).UTC()
	l := New(rdb, 100, time.Minute, loggerBo(), func() time.Time { return now })
	const path = "/api/v1/auth/refresh"
	key := appredis.Keys.RateLimit("192.0.2.20", path)

	refresh := l.Voi(2, 30*time.Second)
	for i, muon := range []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests, http.StatusTooManyRequests} {
		rec, _ := goiMw(refresh, yeuCau(path, "192.0.2.20:5555"))
		if rec.Code != muon {
			t.Fatalf("lượt %d qua Voi(2, 30 s) = %d %s, muốn %d", i+1, rec.Code, rec.Body.String(), muon)
		}
		if muon == http.StatusTooManyRequests && rec.Body.String() != httpxtest.Loi(429, "Quá nhiều request. Vui lòng thử lại sau 30 giây.") {
			t.Errorf("lượt %d: body 429 = %s, muốn message 30 giây", i+1, rec.Body.String())
		}
	}
	if n, err := rdb.ZCard(ctx, key).Result(); err != nil || n != 4 {
		t.Fatalf("ZCARD %s = (%d, %v), muốn 4 (request 429 vẫn ZADD)", key, n, err)
	}
	if pttl, err := rdb.PTTL(ctx, key).Result(); err != nil || pttl <= 30*time.Second || pttl > 31*time.Second {
		t.Errorf("PTTL = (%v, %v), muốn trong (30 s, 31 s] (EXPIRE ceil(30000/1000)+1 = 31)", pttl, err)
	}

	// Ngưỡng mặc định trên cùng key: ZCARD 4 < 100 ⇒ qua; EXPIRE về 61.
	if rec, goi := goiMw(l.Middleware(), yeuCau(path, "192.0.2.20:5555")); rec.Code != http.StatusOK || !goi {
		t.Fatalf("Middleware() = %d goi=%v, muốn 200", rec.Code, goi)
	}
	if n, err := rdb.ZCard(ctx, key).Result(); err != nil || n != 5 {
		t.Errorf("ZCARD sau Middleware() = (%d, %v), muốn 5 (cùng key)", n, err)
	}
	if pttl, err := rdb.PTTL(ctx, key).Result(); err != nil || pttl <= 60*time.Second || pttl > 61*time.Second {
		t.Errorf("PTTL sau Middleware() = (%v, %v), muốn trong (60 s, 61 s]", pttl, err)
	}
	if keys, err := rdb.Keys(ctx, "*").Result(); err != nil || len(keys) != 1 || keys[0] != key {
		t.Errorf("DB 15 có key %q (%v), muốn đúng [%s]", keys, err, key)
	}
}
