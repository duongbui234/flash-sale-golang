package ratelimit

// Integration test của TokenBucket trên Redis THẬT — cùng instance, cùng DB
// index với NestJS (không mock), chạy đúng file Lua đã nhúng. Dùng lại
// redisThat, hauTo, donKey, loggerBo, yeuCau, dangNhapGia của
// ratelimit_integration_test.go.
//
// Mọi key nằm dưới một tên bucket có hậu tố ngẫu nhiên (tb:__go-tb-test-<hex>:…):
// nhiều agent/test chạy song song trên cùng Redis, và key tb:* của NestJS
// thật không bao giờ bị đụng tới.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// tbThat dựng TokenBucket trên Redis thật với MỘT bucket tên ngẫu nhiên
// (tham số của popular: 30 token, 0.5 token/s; tier auth 120/2 để thử
// pickTier) và đồng hồ cố định ở now.
func tbThat(t *testing.T, rdb *goredis.Client, now time.Time) (*TokenBucket, string) {
	t.Helper()
	name := "__go-tb-test-" + hauTo(t)
	tb := NewTokenBucket(rdb, TokenBucketConfig{FailOpen: true, Buckets: map[string]Bucket{
		name: {Anon: HanMuc{Capacity: 30, Rate: 0.5}, Auth: &HanMuc{Capacity: 120, Rate: 2}},
	}}, loggerBo(), func() time.Time { return now })
	return tb, name
}

func goiTBThat(tb *TokenBucket, name string, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	tb.Middleware(name)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, req)
	return rec
}

func kiemHashTB(t *testing.T, rdb *goredis.Client, key, tokens string, updated int64) {
	t.Helper()
	ctx := context.Background()
	h, err := rdb.HGetAll(ctx, key).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || h["tokens"] != tokens || h["updated"] != strconv.FormatInt(updated, 10) {
		t.Errorf("HGETALL %s = %v, muốn tokens=%s updated=%d", key, h, tokens, updated)
	}
	pttl, err := rdb.PTTL(ctx, key).Result()
	if err != nil {
		t.Fatal(err)
	}
	if pttl <= 115*time.Second || pttl > 120*time.Second {
		t.Errorf("PTTL %s = %v, muốn trong (115s, 120s] (PEXPIRE ceil(30/0.5·1000·2) = 120000)", key, pttl)
	}
}

func headerTB(t *testing.T, rec *httptest.ResponseRecorder, k, want string) {
	t.Helper()
	if got := rec.Header()[k]; len(got) != 1 || got[0] != want {
		t.Errorf("%s = %q, muốn [%q]", k, got, want)
	}
}

// Lua thật ghi HASH {tokens, updated} và PEXPIRE 120000 (lua:25-26); số lẻ
// do Redis in dạng ngắn nhất ("28.5"). Header theo attachHeaders.
func TestTokenBucket_RedisThat_LuaGhiHashVaPEXPIRE(t *testing.T) {
	rdb, _ := redisThat(t)
	now := clock.NowUTC().Truncate(time.Millisecond)
	ms := now.UnixMilli()
	tb, name := tbThat(t, rdb, now)
	key := appredis.Keys.TokenBucket(name, "192.0.2.20")
	donKey(t, rdb, key)

	rec := goiTBThat(tb, name, yeuCau("/api/v1/search/popular", "192.0.2.20:1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("lần 1: status=%d, muốn 200", rec.Code)
	}
	headerTB(t, rec, "X-RateLimit-Limit", "30")
	headerTB(t, rec, "X-RateLimit-Remaining", "29")
	headerTB(t, rec, "X-RateLimit-Reset", strconv.FormatInt((ms+999)/1000, 10))
	kiemHashTB(t, rdb, key, "29", ms)

	// 1 giây sau: 29 + 1·0.5 − 1 = 28.5 ⇒ Remaining floor = 28.
	tb.now = func() time.Time { return now.Add(time.Second) }
	rec = goiTBThat(tb, name, yeuCau("/api/v1/search/popular/", "192.0.2.20:2"))
	if rec.Code != http.StatusOK {
		t.Fatalf("lần 2: status=%d, muốn 200", rec.Code)
	}
	headerTB(t, rec, "X-RateLimit-Remaining", "28")
	kiemHashTB(t, rdb, key, "28.5", ms+1000)
}

// Điền sẵn hash hết token (spec §13.2 "Test"): 429 đúng message và header;
// request bị từ chối VẪN ghi HMSET (có cộng refill, không trừ) và PEXPIRE lại
// (KS1d Nn TB-2 sửa, ý 5). Rate 0.5 ⇒ resetMs thuộc (0, 2000]: "2s." hoặc "1s.".
func TestTokenBucket_RedisThat_HetToken429(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	now := clock.NowUTC().Truncate(time.Millisecond)
	ms := now.UnixMilli()
	for _, tc := range []struct {
		ten            string
		updated        int64
		giay, tokenSau string
	}{
		{"2s", ms, "2", "0"},
		{"1s", ms - 1000, "1", "0.5"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			tb, name := tbThat(t, rdb, now)
			key := appredis.Keys.TokenBucket(name, "192.0.2.21")
			donKey(t, rdb, key)
			if err := rdb.HSet(ctx, key, "tokens", "0", "updated", strconv.FormatInt(tc.updated, 10)).Err(); err != nil {
				t.Fatalf("điền sẵn hash: %v", err)
			}

			rec := goiTBThat(tb, name, yeuCau("/api/v1/search/popular", "192.0.2.21:1"))
			want := httpxtest.Loi(429, "Rate limit exceeded for '"+name+"'. Retry after "+tc.giay+"s.")
			if rec.Code != http.StatusTooManyRequests || rec.Body.String() != want {
				t.Fatalf("= %d %s\nmuốn 429 %s", rec.Code, rec.Body.String(), want)
			}
			reset, _ := strconv.ParseInt(tc.giay, 10, 64)
			headerTB(t, rec, "X-RateLimit-Limit", "30")
			headerTB(t, rec, "X-RateLimit-Remaining", "0")
			headerTB(t, rec, "Retry-After", tc.giay)
			headerTB(t, rec, "X-RateLimit-Reset", strconv.FormatInt((ms+reset*1000+999)/1000, 10))
			kiemHashTB(t, rdb, key, tc.tokenSau, ms)
		})
	}
}

// Mirror (S3): không tạo key tb:* nào. Đối chứng: cùng request không dấu thì có key.
func TestTokenBucket_RedisThat_Mirror_KhongTaoKey(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	tb, name := tbThat(t, rdb, clock.NowUTC())
	key := appredis.Keys.TokenBucket(name, "192.0.2.22")
	donKey(t, rdb, key)

	req := yeuCau("/api/v1/search/popular", "192.0.2.22:1")
	req = req.WithContext(mirror.With(req.Context()))
	if rec := goiTBThat(tb, name, req); rec.Code != http.StatusOK {
		t.Fatalf("mirror: status=%d", rec.Code)
	}
	if n, err := rdb.Exists(ctx, key).Result(); err != nil || n != 0 {
		t.Fatalf("mirror: EXISTS %s = (%d, %v), muốn 0", key, n, err)
	}
	if rec := goiTBThat(tb, name, yeuCau("/api/v1/search/popular", "192.0.2.22:1")); rec.Code != http.StatusOK {
		t.Fatalf("thường: status=%d", rec.Code)
	}
	if n, err := rdb.Exists(ctx, key).Result(); err != nil || n != 1 {
		t.Errorf("thường: EXISTS %s = (%d, %v), muốn 1", key, n, err)
	}
}

// Subject và tier như token-bucket.guard.ts:38-39, 66-83: có user (đã qua
// authn) thì key theo user.ID và tier auth; không user thì IP phải nhất của
// XFF và tier anon. Route public không bao giờ có user (guard.PublicTB không
// chạy authn).
func TestTokenBucket_RedisThat_SubjectVaTier(t *testing.T) {
	rdb, cfg := redisThat(t)
	ctx := context.Background()

	t.Run("khong-user-IP-anon", func(t *testing.T) {
		tb, name := tbThat(t, rdb, clock.NowUTC())
		keyIP := appredis.Keys.TokenBucket(name, "203.0.113.77")
		keySocket := appredis.Keys.TokenBucket(name, "10.0.0.1")
		donKey(t, rdb, keyIP, keySocket)
		req := yeuCau("/api/v1/search/popular", "10.0.0.1:1")
		req.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.77")
		rec := goiTBThat(tb, name, req)
		headerTB(t, rec, "X-RateLimit-Limit", "30")
		if n, _ := rdb.Exists(ctx, keyIP).Result(); n != 1 {
			t.Errorf("thiếu key %s", keyIP)
		}
		if n, _ := rdb.Exists(ctx, keySocket).Result(); n != 0 {
			t.Errorf("có key theo socket %s", keySocket)
		}
	})

	t.Run("co-user-userID-auth", func(t *testing.T) {
		tb, name := tbThat(t, rdb, clock.NowUTC())
		userID := "go-tb-test-user-" + hauTo(t)
		keyUser := appredis.Keys.TokenBucket(name, userID)
		keyIP := appredis.Keys.TokenBucket(name, "203.0.113.78")
		donKey(t, rdb, keyUser, keyIP)
		token := dangNhapGia(t, rdb, cfg, userID)
		h := authn.NewVerifier(cfg, rdb, nil).Middleware()(tb.Middleware(name)(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })))
		req := yeuCau("/api/v1/search/popular", "10.0.0.1:1")
		req.Header.Set("X-Forwarded-For", "203.0.113.78")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s, muốn 200", rec.Code, rec.Body.String())
		}
		headerTB(t, rec, "X-RateLimit-Limit", "120")
		headerTB(t, rec, "X-RateLimit-Remaining", "119")
		if n, _ := rdb.Exists(ctx, keyUser).Result(); n != 1 {
			t.Errorf("thiếu key %s", keyUser)
		}
		if n, _ := rdb.Exists(ctx, keyIP).Result(); n != 0 {
			t.Errorf("có key theo IP %s dù request đã có user", keyIP)
		}
	})
}
