package guard

// Integration test của PublicRLTB trên Redis THẬT, logical DB 15
// (testredis.DB15; hợp đồng 2b §0 "Redis DB 15"): vết lệnh ghi bằng
// testredis.GhiVet, Lua TokenBucket nạp sẵn (SCRIPT LOAD) như onModuleInit
// của TokenBucketRedisStore để vết có đúng một EVALSHA, không thêm EVAL khi
// Redis CI chưa có script. Skip khi -short.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// napLuaTokenBucket: SCRIPT LOAD đúng file Lua mà ratelimit nhúng, kiểm SHA.
func napLuaTokenBucket(t *testing.T, rdb *goredis.Client) {
	t.Helper()
	b, err := os.ReadFile("../ratelimit/token_bucket.lua")
	if err != nil {
		t.Fatal(err)
	}
	sha, err := rdb.ScriptLoad(context.Background(), string(b)).Result()
	if err != nil || sha != ratelimit.ShaLuaTokenBucket {
		t.Fatalf("SCRIPT LOAD = (%s, %v), muốn %s", sha, err, ratelimit.ShaLuaTokenBucket)
	}
}

// Login trên Redis thật (spec SP2 §4.3 "LOGIN 400 / 500 của DTO", "LOGIN 429
// RateLimit", "LOGIN 429 TokenBucket"; §6.3; §12.1 M3; NB-043):
// PublicRLTB(5, 60 s, "login") với bucket login mặc định (5 token, 0.083
// token/s), handler trả 400 như lỗi DTO.
//   - Lượt 1–5 cùng IP: vết mỗi lượt = pipeline RateLimit (ZREMRANGEBYSCORE,
//     ZCARD, ZADD, EXPIRE 61) rồi đúng một EVALSHA (KEYS tb:login:<ip>, ARGV
//     5 0.083 1 <ms>); 400 của handler có X-RateLimit-Limit 5, Remaining 4…0,
//     Reset, không Retry-After. Bearer rác không làm 401; POST không cặp CSRF
//     vẫn tới handler. PEXPIRE của Lua = ceil(5/0.083·2000) = 120482 ms.
//   - Lượt 6 cùng IP: 429 `Quá nhiều request. Vui lòng thử lại sau 60 giây.`,
//     vết chỉ có pipeline (không EVALSHA, không EVAL), không X-RateLimit-*,
//     ZSET vẫn có 6 phần tử (ZADD vẫn ghi), hash tb không đổi.
//   - TokenBucket cạn (IP khác, hash tokens 0 ghi sẵn như bước redisLenh của
//     golden tb-can): RateLimit cho qua rồi Lua từ chối ⇒ 429 `Rate limit
//     exceeded for 'login'. Retry after 13s.` kèm Retry-After 13 (resetMs =
//     ceil(1/0.083·1000) = 12049), X-RateLimit-Limit 5, Remaining 0.
func TestPublicRLTB_ThuTu(t *testing.T) {
	rdb := testredis.DB15(t)
	ctx := context.Background()
	napLuaTokenBucket(t, rdb)
	lg := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := Set{
		Limiter: ratelimit.New(rdb, 100, time.Minute, lg, dongHoGhi),
		TB: ratelimit.NewTokenBucket(rdb, ratelimit.CauHinhTokenBucket(&config.Config{
			ThrottlerFailOpen: true, ThrottlerLoginCap: 5, ThrottlerLoginRate: 0.083,
		}), lg, dongHoGhi),
	}
	vet := testredis.GhiVet(rdb)
	const path = "/api/v1/auth/login"
	const msgDTO = "Email không được để trống"
	vao := 0
	h := s.PublicRLTB(5, time.Minute, "login")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		vao++
		httpx.WriteErr(w, nil, http.StatusBadRequest, msgDTO)
	}))
	goi := func(ip, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.RemoteAddr = "10.0.0.1:5555"
		req.Header.Set("X-Forwarded-For", ip)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	const ip = "198.51.100.7"
	keyRL, keyTB := appredis.Keys.RateLimit(ip, path), appredis.Keys.TokenBucket("login", ip)
	rl := []string{
		"ZREMRANGEBYSCORE " + keyRL + " 0 1790675223159",
		"ZCARD " + keyRL,
		"ZADD " + keyRL + " 1790675283159 1790675283159-*",
		"EXPIRE " + keyRL + " 61",
	}
	lua := "EVALSHA " + ratelimit.ShaLuaTokenBucket + " 1 " + keyTB + " 5 0.083 1 1790675283159"
	reset := strconv.FormatInt((msGhi+999)/1000, 10)

	for lan := 1; lan <= 5; lan++ {
		vet.Xoa()
		auth := ""
		if lan == 1 {
			auth = "Bearer rac"
		}
		rec := goi(ip, auth)
		if rec.Code != http.StatusBadRequest || msg(t, rec) != msgDTO || vao != lan {
			t.Fatalf("lượt %d: = %d %s (handler chạy %d lần), muốn 400 của handler", lan, rec.Code, rec.Body.String(), vao)
		}
		if got, muon := vetThat(vet), append(append([]string(nil), rl...), lua); strings.Join(got, "\n") != strings.Join(muon, "\n") {
			t.Errorf("lượt %d: vết:\n%s\nmuốn:\n%s", lan, strings.Join(got, "\n"), strings.Join(muon, "\n"))
		}
		for k, muon := range map[string]string{
			"X-RateLimit-Limit": "5", "X-RateLimit-Remaining": strconv.Itoa(5 - lan), "X-RateLimit-Reset": reset,
		} {
			if got := rec.Header()[k]; len(got) != 1 || got[0] != muon {
				t.Errorf("lượt %d: %s = %q, muốn [%q]", lan, k, got, muon)
			}
		}
		if got := rec.Header()["Retry-After"]; got != nil {
			t.Errorf("lượt %d: Retry-After = %q, muốn vắng (Lua cho qua ⇒ resetMs 0)", lan, got)
		}
	}
	if pttl, err := rdb.PTTL(ctx, keyTB).Result(); err != nil || pttl <= 120*time.Second || pttl > 120482*time.Millisecond {
		t.Errorf("PTTL %s = (%v, %v), muốn trong (120 s, 120,482 s] (PEXPIRE 120482)", keyTB, pttl, err)
	}
	truoc, err := rdb.HGetAll(ctx, keyTB).Result()
	if err != nil || truoc["tokens"] != "0" {
		t.Fatalf("HGETALL %s sau 5 lượt = (%v, %v), muốn tokens 0", keyTB, truoc, err)
	}

	vet.Xoa()
	rec := goi(ip, "")
	if rec.Code != http.StatusTooManyRequests || msg(t, rec) != "Quá nhiều request. Vui lòng thử lại sau 60 giây." || vao != 5 {
		t.Fatalf("lượt 6: = %d %s, muốn 429 của RateLimit, handler không chạy", rec.Code, rec.Body.String())
	}
	if got := vetThat(vet); strings.Join(got, "\n") != strings.Join(rl, "\n") {
		t.Errorf("lượt 6: vết:\n%s\nmuốn chỉ pipeline RateLimit (không EVALSHA/EVAL):\n%s", strings.Join(got, "\n"), strings.Join(rl, "\n"))
	}
	for k := range rec.Header() {
		if strings.HasPrefix(strings.ToLower(k), "x-ratelimit") || k == "Retry-After" {
			t.Errorf("lượt 6: 429 của RateLimit có header %s của TokenBucket", k)
		}
	}
	if n, err := rdb.ZCard(ctx, keyRL).Result(); err != nil || n != 6 {
		t.Errorf("ZCARD %s = (%d, %v), muốn 6 (request 429 vẫn ZADD)", keyRL, n, err)
	}
	if sau, err := rdb.HGetAll(ctx, keyTB).Result(); err != nil || sau["tokens"] != truoc["tokens"] || sau["updated"] != truoc["updated"] {
		t.Errorf("hash tb đổi sau 429 của RateLimit: trước %v, sau %v (%v)", truoc, sau, err)
	}

	const ipCan = "198.51.100.8"
	keyCan := appredis.Keys.TokenBucket("login", ipCan)
	if err := rdb.HSet(ctx, keyCan, "tokens", "0", "updated", strconv.FormatInt(msGhi, 10)).Err(); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	rec = goi(ipCan, "")
	if rec.Code != http.StatusTooManyRequests || msg(t, rec) != "Rate limit exceeded for 'login'. Retry after 13s." || vao != 5 {
		t.Fatalf("TokenBucket cạn: = %d %s, muốn 429 của TokenBucket, handler không chạy", rec.Code, rec.Body.String())
	}
	for k, muon := range map[string]string{
		"X-RateLimit-Limit": "5", "X-RateLimit-Remaining": "0",
		"X-RateLimit-Reset": strconv.FormatInt((msGhi+12049+999)/1000, 10), "Retry-After": "13",
	} {
		if got := rec.Header()[k]; len(got) != 1 || got[0] != muon {
			t.Errorf("TokenBucket cạn: %s = %q, muốn [%q]", k, got, muon)
		}
	}
	keyRLCan := appredis.Keys.RateLimit(ipCan, path)
	muon := []string{
		"ZREMRANGEBYSCORE " + keyRLCan + " 0 1790675223159",
		"ZCARD " + keyRLCan,
		"ZADD " + keyRLCan + " 1790675283159 1790675283159-*",
		"EXPIRE " + keyRLCan + " 61",
		"EVALSHA " + ratelimit.ShaLuaTokenBucket + " 1 " + keyCan + " 5 0.083 1 1790675283159",
	}
	if got := vetThat(vet); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("TokenBucket cạn: vết:\n%s\nmuốn:\n%s", strings.Join(got, "\n"), strings.Join(muon, "\n"))
	}
}
