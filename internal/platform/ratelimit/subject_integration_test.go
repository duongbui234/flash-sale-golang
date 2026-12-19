package ratelimit

// Integration test của subject IP latin1 trên Redis THẬT, logical DB 15
// (testredis.DB15: khoá file chung, FLUSHDB đầu và cuối; hợp đồng 2b §0
// "Redis DB 15"). Skip khi -short.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Spec SP2 §12.1 M2 trên Redis thật: XFF có byte E9 ⇒ key rate_limit: và
// tb:login: chứa C3 A9 (U+00E9 ghi UTF-8, như req.ip của Node qua ioredis),
// ở cả Limiter lẫn TokenBucket; DB 15 chỉ có đúng hai key đó. Bucket login
// dựng từ CauHinhTokenBucket với mặc định của Nest (5 token, 0.083 token/s):
// hash {tokens 4, updated <ms>}, PEXPIRE ceil(5/0.083·2000) = 120482 ms. Handler
// trả 400 như lỗi DTO: request vẫn tiêu token và vẫn ZADD.
func TestRateLimit_SubjectLatin1(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	now := time.UnixMilli(1790675283159).UTC()
	dongHo := func() time.Time { return now }
	l := New(rdb, 100, time.Minute, loggerBo(), dongHo)
	tb := NewTokenBucket(rdb, CauHinhTokenBucket(&config.Config{
		ThrottlerFailOpen: true, ThrottlerLoginCap: 5, ThrottlerLoginRate: 0.083,
	}), loggerBo(), dongHo)
	const path = "/api/v1/auth/login"
	h := l.Voi(5, time.Minute)(tb.Middleware("login")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteErr(w, nil, http.StatusBadRequest, "Email không được để trống")
	})))

	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.RemoteAddr = "10.0.0.1:5555"
	req.Header["X-Forwarded-For"] = []string{"10.0.0.2, 198.51.100.\xe9"}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s, muốn 400 của handler", rec.Code, rec.Body.String())
	}
	if got := rec.Header()["X-RateLimit-Remaining"]; len(got) != 1 || got[0] != "4" {
		t.Errorf("X-RateLimit-Remaining = %q, muốn [4]", got)
	}

	const ip = "198.51.100.\xc3\xa9"
	keyRL, keyTB := "rate_limit:"+ip+":"+path, "tb:login:"+ip
	keys, err := rdb.Keys(ctx, "*").Result()
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{keyRL, keyTB}) {
		t.Fatalf("DB 15 có key [%s], muốn đúng [%s]", byteCao(keys), byteCao([]string{keyRL, keyTB}))
	}
	for _, k := range keys {
		if !strings.Contains(k, "\xc3\xa9") || strings.Contains(k, "\xe9") {
			t.Errorf("key [%s] phải chứa C3 A9 và không chứa byte E9 đứng riêng", byteCao([]string{k}))
		}
	}
	if n, err := rdb.ZCard(ctx, keyRL).Result(); err != nil || n != 1 {
		t.Errorf("ZCARD [%s] = (%d, %v), muốn 1", byteCao([]string{keyRL}), n, err)
	}
	if hm, err := rdb.HGetAll(ctx, keyTB).Result(); err != nil || len(hm) != 2 || hm["tokens"] != "4" || hm["updated"] != "1790675283159" {
		t.Errorf("HGETALL [%s] = (%v, %v), muốn tokens 4, updated 1790675283159", byteCao([]string{keyTB}), hm, err)
	}
	if pttl, err := rdb.PTTL(ctx, keyTB).Result(); err != nil || pttl <= 120*time.Second || pttl > 120482*time.Millisecond {
		t.Errorf("PTTL [%s] = (%v, %v), muốn trong (120 s, 120,482 s] (PEXPIRE 120482)", byteCao([]string{keyTB}), pttl, err)
	}
}
