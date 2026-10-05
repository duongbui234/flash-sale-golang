package guard

// Integration test của bộ guard cho route ghi trên Redis THẬT, logical DB 15
// (testredis.DB15: khoá file chung, FLUSHDB đầu và cuối; hợp đồng 2a §0
// "Redis DB 15"): vết lệnh ghi bằng testredis.GhiVet, phiên dựng bằng
// testauth.SeedSession. Skip khi -short.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// vetThat: vết của testredis.GhiVet, bỏ lệnh mức kết nối (bắt tay của kết
// nối mới, spec SP2 §10.3), member ZADD "<ms>-<6 ký tự>" thành "<ms>-*".
func vetThat(v *testredis.Vet) []string {
	var out []string
	for _, l := range v.Lay() {
		switch l[0] {
		case "HELLO", "AUTH", "CLIENT", "SELECT", "PING":
			continue
		}
		if l[0] == "ZADD" && len(l) == 4 {
			l[3] = reMember.ReplaceAllString(l[3], "$1-*")
		}
		out = append(out, strings.Join(l, " "))
	}
	return out
}

func setDB15(rdb *goredis.Client) Set {
	return Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretGhi}, rdb, dongHoGhi),
		Limiter:  ratelimit.New(rdb, 100, time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)), dongHoGhi),
	}
}

// Logout trên Redis thật (spec SP2 §4.3 "LOGOUT", §5.5; A35): vết của
// ProtectedCSRF(JWTLai()) đúng thứ tự JwtAuthGuard toàn cục → RateLimit 100/60 s
// (key theo uid) → CSRF → JwtAuthGuard cục bộ; thiếu CSRF ⇒ 403 sau ZADD
// (ZSET có 2 phần tử); phiên ma (phiên còn + blocklist) ⇒ 401 ngay lượt một,
// không ZADD thêm.
func TestProtectedCSRF_JWTLai_RedisThat_VetLenh(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	if err := testauth.SeedSession(ctx, rdb, sidGhi, uidGhi, "USER", dongHoGhi(), time.Minute); err != nil {
		t.Fatal(err)
	}
	vet := testredis.GhiVet(rdb)
	mw := setDB15(rdb).ProtectedCSRF(JWTLai())
	tok := tokenGhi(t)
	const path = "/api/v1/auth/logout"
	key := appredis.Keys.RateLimit(uidGhi, path)
	rl := []string{
		"ZREMRANGEBYSCORE " + key + " 0 1790675223159",
		"ZCARD " + key,
		"ZADD " + key + " 1790675283159 1790675283159-*",
		"EXPIRE " + key + " 61",
	}
	luot := []string{"GET session:" + sidGhi, "GET blocklist:sid:" + sidGhi}

	rec, vao := goiGhi(mw, yeuCauGhi{http.MethodPost, path, "Bearer " + tok, "abc", "abc"})
	if rec.Code != http.StatusOK || !vao {
		t.Fatalf("CSRF đúng: status=%d body=%s, muốn 200", rec.Code, rec.Body.String())
	}
	if got, muon := vetThat(vet), ghep(luot, rl, luot); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("vết:\n%s\nmuốn:\n%s", strings.Join(got, "\n"), strings.Join(muon, "\n"))
	}

	vet.Xoa()
	rec, vao = goiGhi(mw, yeuCauGhi{http.MethodPost, path, "Bearer " + tok, "", ""})
	if rec.Code != http.StatusForbidden || vao || msg(t, rec) != msgCSRF {
		t.Fatalf("thiếu CSRF: = %d %s, muốn 403 %q", rec.Code, rec.Body.String(), msgCSRF)
	}
	if got, muon := vetThat(vet), ghep(luot, rl); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("vết thiếu CSRF:\n%s\nmuốn:\n%s", strings.Join(got, "\n"), strings.Join(muon, "\n"))
	}
	if n, err := rdb.ZCard(ctx, key).Result(); err != nil || n != 2 {
		t.Errorf("ZCARD %s = (%d, %v), muốn 2 (request 403 CSRF đã ZADD)", key, n, err)
	}

	if err := rdb.Set(ctx, appredis.Keys.BlocklistSID(sidGhi), "1", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	rec, vao = goiGhi(mw, yeuCauGhi{http.MethodPost, path, "Bearer " + tok, "abc", "abc"})
	if rec.Code != http.StatusUnauthorized || vao || msg(t, rec) != "Token / Phiên đăng nhập đã bị thu hồi" {
		t.Fatalf("phiên ma: = %d %s, muốn 401 Token / Phiên đăng nhập đã bị thu hồi", rec.Code, rec.Body.String())
	}
	if got := vetThat(vet); strings.Join(got, "\n") != strings.Join(luot, "\n") {
		t.Errorf("vết phiên ma = %q, muốn %q (không ZADD)", got, luot)
	}
	if n, err := rdb.ZCard(ctx, key).Result(); err != nil || n != 2 {
		t.Errorf("ZCARD sau phiên ma = (%d, %v), muốn vẫn 2", n, err)
	}
}

// Refresh trên Redis thật (spec SP2 §5.4): PublicRL(20, 60 s) với Bearer hợp
// lệ vẫn không đọc phiên, key theo IP phải nhất của XFF; DB 15 chỉ có đúng
// một key rate_limit, TTL 61.
func TestPublicRL_RedisThat_KeyTheoIP(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	if err := testauth.SeedSession(ctx, rdb, sidGhi, uidGhi, "USER", dongHoGhi(), time.Minute); err != nil {
		t.Fatal(err)
	}
	vet := testredis.GhiVet(rdb)
	const path = "/api/v1/auth/refresh"
	h := setDB15(rdb).PublicRL(20, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.RemoteAddr = "10.0.0.1:1"
	req.Header.Set("X-Forwarded-For", "203.0.113.91")
	req.Header.Set("Authorization", "Bearer "+tokenGhi(t))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d, muốn 201 của handler", rec.Code)
	}
	key := appredis.Keys.RateLimit("203.0.113.91", path)
	muon := []string{
		"ZREMRANGEBYSCORE " + key + " 0 1790675223159",
		"ZCARD " + key,
		"ZADD " + key + " 1790675283159 1790675283159-*",
		"EXPIRE " + key + " 61",
	}
	if got := vetThat(vet); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("vết:\n%s\nmuốn:\n%s", strings.Join(got, "\n"), strings.Join(muon, "\n"))
	}
	keys, err := rdb.Keys(ctx, "rate_limit:*").Result()
	if err != nil || len(keys) != 1 || keys[0] != key {
		t.Errorf("key rate_limit = %q (%v), muốn đúng [%s]", keys, err, key)
	}
	if pttl, err := rdb.PTTL(ctx, key).Result(); err != nil || pttl <= 60*time.Second || pttl > 61*time.Second {
		t.Errorf("PTTL = (%v, %v), muốn trong (60 s, 61 s]", pttl, err)
	}
}
