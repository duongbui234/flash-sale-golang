package guard

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// POST /checkout: thứ tự APP_GUARD của Nest (nest-app-guards.json) là JWT →
// RateLimit → TokenBucket → CSRF, rồi guard cục bộ. Hệ quả: thiếu CSRF vẫn tiêu
// một token; 429 của bucket đứng trước 403 CSRF.
func TestProtectedCSRFTB_ThuTu(t *testing.T) {
	rdb, ctx := testredis.DB15(t), context.Background()
	napLuaTokenBucket(t, rdb)
	if err := testauth.SeedSession(ctx, rdb, sidGhi, uidGhi, "USER", dongHoGhi(), time.Minute); err != nil {
		t.Fatal(err)
	}
	s := setDB15(rdb)
	s.TB = ratelimit.NewTokenBucket(rdb, ratelimit.CauHinhTokenBucket(&config.Config{ThrottlerCheckoutCap: 3, ThrottlerCheckoutRate: 0.166}),
		slog.New(slog.NewTextHandler(io.Discard, nil)), dongHoGhi)
	vet := testredis.GhiVet(rdb)
	mw := s.ProtectedCSRFTB("checkout", JWTLai())
	const path = "/api/v1/checkout"
	tok := "Bearer " + tokenGhi(t)
	keyRL, keyTB := appredis.Keys.RateLimit(uidGhi, path), appredis.Keys.TokenBucket("checkout", uidGhi)
	rl := []string{"ZREMRANGEBYSCORE " + keyRL + " 0 1790675223159", "ZCARD " + keyRL, "ZADD " + keyRL + " 1790675283159 1790675283159-*", "EXPIRE " + keyRL + " 61"}
	luot := []string{"GET session:" + sidGhi, "GET blocklist:sid:" + sidGhi}
	lua := []string{"EVALSHA " + ratelimit.ShaLuaTokenBucket + " 1 " + keyTB + " 3 0.166 1 1790675283159"}

	for _, c := range []struct {
		ten, tok, csrf string
		st             int
		msg, con       string
		vet            []string
	}{
		{"thiếu token", "", "abc", 401, "Token không tồn tại", "", nil},
		{"thiếu CSRF vẫn tiêu token", tok, "", 403, msgCSRF, "2", ghep(luot, rl, lua)},
		{"qua, guard cục bộ sau CSRF", tok, "abc", 200, "", "1", ghep(luot, rl, lua, luot)},
		{"token cuối", tok, "abc", 200, "", "0", ghep(luot, rl, lua, luot)},
		{"hết token đứng trước CSRF", tok, "", 429, "Rate limit exceeded for 'checkout'. Retry after 7s.", "0", ghep(luot, rl, lua)},
	} {
		vet.Xoa()
		rec, vao := goiGhi(mw, yeuCauGhi{http.MethodPost, path, c.tok, c.csrf, c.csrf})
		if rec.Code != c.st || vao != (c.st == 200) || c.msg != "" && msg(t, rec) != c.msg {
			t.Errorf("%s: %d %s, muốn %d %q", c.ten, rec.Code, rec.Body, c.st, c.msg)
		}
		if co := strings.Join(rec.Header()["X-RateLimit-Remaining"], ","); co != c.con { // khoá giữ đúng chữ, không canonical
			t.Errorf("%s: X-RateLimit-Remaining %q, muốn %q", c.ten, co, c.con)
		}
		if co := vetThat(vet); strings.Join(co, "\n") != strings.Join(c.vet, "\n") {
			t.Errorf("%s: vết\n%s\nmuốn\n%s", c.ten, strings.Join(co, "\n"), strings.Join(c.vet, "\n"))
		}
	}
}
