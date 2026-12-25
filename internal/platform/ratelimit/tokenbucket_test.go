package ratelimit

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// redisGia là server RESP tối giản cho test -short: đọc từng lệnh (mảng bulk
// string), ghi lại, và trả chuỗi RESP do traLoi quyết định. Lỗi đi qua ĐÚNG
// đường của go-redis thật (đọc reply lỗi RESP ⇒ goredis.Error), nên chữ lỗi
// mà TokenBucket so là chữ go-redis đưa ra.
//
// Chỉ phục vụ client của chính test: client dựng với Password = token ngẫu
// nhiên, và kết nối mà lệnh đầu không mang đúng token (mangToken) bị đóng
// ngay, không trả lời, không ghi gì — một test của package khác nối nhầm cổng
// tạm này không làm sai nhật ký lệnh mà test ở đây đếm.
//
// Bắt tay của go-redis v9.22.0 (redis.go initConn): HELLO 3 AUTH default
// <token> nhận lỗi Redis thì lùi về RESP2 rồi gửi AUTH <token>; CLIENT SETINFO
// lỗi hay OK đều được. Ba lệnh đó không ghi lại. traLoi trả chuỗi rỗng thì
// server đóng kết nối mà không trả lời (Redis đứt giữa chừng: go-redis nhận
// EOF).
type redisGia struct {
	mu     sync.Mutex
	token  string
	lenh   [][]string
	traLoi func(lenh []string) string
}

func (g *redisGia) cacLenh() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([][]string(nil), g.lenh...)
}

func moRedisGia(t *testing.T, traLoi func(lenh []string) string) (*redisGia, *goredis.Client) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	so := make([]byte, 8)
	if _, err := rand.Read(so); err != nil {
		t.Fatal(err)
	}
	g := &redisGia{token: "redis-gia-" + hex.EncodeToString(so), traLoi: traLoi}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go g.phucVu(c)
		}
	}()
	rdb := goredis.NewClient(&goredis.Options{Addr: ln.Addr().String(), Password: g.token, MaxRetries: -1, DialTimeout: time.Second})
	t.Cleanup(func() {
		_ = rdb.Close()
		_ = ln.Close()
	})
	return g, rdb
}

// mangToken: lệnh mang đúng token của test — AUTH <token>, AUTH <user>
// <token>, hay HELLO <ver> AUTH <user> <token>.
func (g *redisGia) mangToken(lenh []string) bool {
	switch {
	case strings.EqualFold(lenh[0], "auth"):
		return (len(lenh) == 2 || len(lenh) == 3) && lenh[len(lenh)-1] == g.token
	case strings.EqualFold(lenh[0], "hello"):
		for i := 1; i+2 < len(lenh); i++ {
			if strings.EqualFold(lenh[i], "auth") {
				return lenh[i+2] == g.token
			}
		}
	}
	return false
}

func (g *redisGia) phucVu(c net.Conn) {
	defer func() { _ = c.Close() }()
	br := bufio.NewReader(c)
	daAuth := false
	for {
		lenh, err := docLenhRESP(br)
		if err != nil {
			return
		}
		if !daAuth && !g.mangToken(lenh) {
			return // kết nối không phải của client trong test: không ghi gì
		}
		daAuth = true
		var tra string
		switch {
		case strings.EqualFold(lenh[0], "hello"):
			tra = "-ERR unknown command 'HELLO'\r\n"
		case strings.EqualFold(lenh[0], "auth"):
			if !g.mangToken(lenh) {
				return
			}
			tra = "+OK\r\n"
		case strings.EqualFold(lenh[0], "client"):
			tra = "+OK\r\n"
		default:
			g.mu.Lock()
			g.lenh = append(g.lenh, lenh)
			g.mu.Unlock()
			tra = g.traLoi(lenh)
		}
		if tra == "" {
			return
		}
		if _, err := io.WriteString(c, tra); err != nil {
			return
		}
	}
}

// docLenhRESP đọc một lệnh dạng *N\r\n rồi N lần $len\r\n<byte>\r\n.
func docLenhRESP(br *bufio.Reader) ([]string, error) {
	dong, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(dong, "*") {
		return nil, fmt.Errorf("không phải mảng RESP: %q", dong)
	}
	n, err := strconv.Atoi(strings.TrimSpace(dong[1:]))
	if err != nil || n < 1 {
		return nil, fmt.Errorf("độ dài mảng hỏng: %q", dong)
	}
	out := make([]string, n)
	for i := range out {
		if dong, err = br.ReadString('\n'); err != nil {
			return nil, err
		}
		l, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(dong, "$")))
		if err != nil || l < 0 {
			return nil, fmt.Errorf("bulk string hỏng: %q", dong)
		}
		buf := make([]byte, l+2)
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, err
		}
		out[i] = string(buf[:l])
	}
	return out, nil
}

// Redis giả chỉ phục vụ client của chính test (I-1 của review cuối 1d.1): một
// client lạ nối nhầm cổng tạm (test song song của package khác) không được
// làm sai nhật ký lệnh mà các test ở đây đếm. Kết nối không mở bằng lệnh mang
// đúng token bị đóng, không trả lời, không ghi gì; RESP hỏng chỉ đóng kết nối.
func TestRedisGia_ChiNhanKetNoiCuaTest(t *testing.T) {
	for _, tc := range []struct{ ten, gui string }{
		{"không AUTH", "*1\r\n$7\r\nEVALSHA\r\n"},
		{"AUTH sai token", "*2\r\n$4\r\nAUTH\r\n$3\r\nsai\r\n*1\r\n$7\r\nEVALSHA\r\n"},
		{"HELLO sai token", "*5\r\n$5\r\nHELLO\r\n$1\r\n3\r\n$4\r\nAUTH\r\n$7\r\ndefault\r\n$3\r\nsai\r\n"},
		{"HELLO không AUTH", "*2\r\n$5\r\nHELLO\r\n$1\r\n3\r\n*1\r\n$7\r\nEVALSHA\r\n"},
		{"không phải RESP", "GET / HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"độ dài bulk âm", "*1\r\n$-5\r\n"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			g, rdb := moRedisGia(t, traVe("+OK\r\n"))
			if tra := guiThoRedisGia(t, rdb.Options().Addr, tc.gui); tra != "" {
				t.Errorf("server trả %q, muốn đóng kết nối không trả lời", tra)
			}
			if lenh := g.cacLenh(); len(lenh) != 0 {
				t.Errorf("nhật ký có %q từ kết nối không phải của test", lenh)
			}
		})
	}

	t.Run("client của test (go-redis, Password = token): lệnh vào nhật ký, AUTH thì không", func(t *testing.T) {
		g, rdb := moRedisGia(t, traVe("+PONG\r\n"))
		if err := rdb.Ping(context.Background()).Err(); err != nil {
			t.Fatal(err)
		}
		if lenh := g.cacLenh(); len(lenh) != 1 || !strings.EqualFold(lenh[0][0], "ping") {
			t.Errorf("nhật ký %q, muốn đúng [ping]", lenh)
		}
	})
}

// guiThoRedisGia nối thẳng vào addr, gửi nguyên văn gui, đóng chiều ghi rồi
// đọc tới khi server đóng kết nối; trả mọi byte server gửi về.
func guiThoRedisGia(t *testing.T, addr, gui string) string {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(c, gui); err != nil {
		t.Fatal(err)
	}
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	tra, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("đọc trả lời: %v (server phải đóng kết nối)", err)
	}
	return string(tra)
}

// traVe trả hàm traLoi luôn đáp một chuỗi RESP.
func traVe(resp string) func([]string) string { return func([]string) string { return resp } }

// traMang: reply của Lua {allowed, math.floor(tokens), resetMs} sau khi Redis
// đổi số Lua thành integer reply.
func traMang(choQua, conLai, resetMs int64) string {
	return fmt.Sprintf("*3\r\n:%d\r\n:%d\r\n:%d\r\n", choQua, conLai, resetMs)
}

// dongHoDay trả đồng hồ trả lần lượt các mốc ms (lặp mốc cuối): lần đọc
// thứ nhất đi vào ARGV, lần thứ hai vào X-RateLimit-Reset.
func dongHoDay(ms ...int64) func() time.Time {
	i := 0
	return func() time.Time {
		v := ms[min(i, len(ms)-1)]
		i++
		return time.UnixMilli(v).UTC()
	}
}

// bucketTest: ba bucket thật của search với tham số anon mặc định (§13.2),
// cộng một bucket số lẻ (env hợp lệ theo Joi) để khoá cách in số.
func bucketTest() map[string]Bucket {
	return map[string]Bucket{
		"search":  {Anon: HanMuc{Capacity: 60, Rate: 1}, Auth: &HanMuc{Capacity: 120, Rate: 2}},
		"suggest": {Anon: HanMuc{Capacity: 300, Rate: 5}},
		"popular": {Anon: HanMuc{Capacity: 30, Rate: 0.5}},
		"le":      {Anon: HanMuc{Capacity: 1.5, Rate: 0.083}},
	}
}

func tbTest(rdb *goredis.Client, failOpen bool, log *bytes.Buffer) *TokenBucket {
	var w io.Writer = io.Discard
	if log != nil {
		w = log
	}
	return NewTokenBucket(rdb, TokenBucketConfig{FailOpen: failOpen, Buckets: bucketTest()},
		slog.New(slog.NewJSONHandler(w, nil)), nil)
}

// goiTB gửi req qua tb.Middleware(name) với handler phía trong ghi status
// trong (0 = 200 trần). Trả recorder và handler có được gọi hay không.
func goiTB(tb *TokenBucket, name string, req *http.Request, trong func(http.ResponseWriter, *http.Request)) (*httptest.ResponseRecorder, bool) {
	goi := false
	h := tb.Middleware(name)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goi = true
		if trong != nil {
			trong(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, goi
}

func yeuCauTB() *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/search/popular", nil)
	r.RemoteAddr = "10.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.9")
	return r
}

// coHeaderTB báo response có header nào của TokenBucket không, xét cả dạng
// đúng chữ lẫn dạng canonical của Go.
func coHeaderTB(h http.Header) bool {
	for _, k := range []string{"X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset", "Retry-After",
		"X-Ratelimit-Limit", "X-Ratelimit-Remaining", "X-Ratelimit-Reset"} {
		if _, co := h[k]; co {
			return true
		}
	}
	return false
}

// Lua chép từng byte của throttler/token-bucket.lua: SHA1 trùng SHA mà Nest
// đã SCRIPT LOAD (KS1d Nn TB-4), và EVALSHA của go-redis dùng đúng SHA đó.
func TestLua_Sha1KhopNest(t *testing.T) {
	sum := sha1.Sum([]byte(luaTokenBucket))
	if got := hex.EncodeToString(sum[:]); got != "aaf85aa75566f0f94d53665f884e56bb96504181" {
		t.Errorf("sha1(token_bucket.lua) = %s, muốn aaf85aa75566f0f94d53665f884e56bb96504181", got)
	}
	if ShaLuaTokenBucket != "aaf85aa75566f0f94d53665f884e56bb96504181" {
		t.Errorf("ShaLuaTokenBucket = %s", ShaLuaTokenBucket)
	}
	if got := scriptTokenBucket.Hash(); got != ShaLuaTokenBucket {
		t.Errorf("scriptTokenBucket.Hash() = %s, muốn %s", got, ShaLuaTokenBucket)
	}
}

// Năm bucket lấy từ config (throttler.config.ts:27-45): search có tier auth
// riêng, bucket khác chỉ Anon (login: TestCauHinhTokenBucket_Login).
func TestCauHinhTokenBucket_TuConfig(t *testing.T) {
	c := &config.Config{
		ThrottlerFailOpen:       true,
		ThrottlerSearchAnonRate: 1, ThrottlerSearchAnonCap: 60,
		ThrottlerSearchAuthRate: 2, ThrottlerSearchAuthCap: 120,
		ThrottlerSuggestRate: 5, ThrottlerSuggestCap: 300,
		ThrottlerPopularRate: 0.5, ThrottlerPopularCap: 30,
		ThrottlerCheckoutRate: 0.166, ThrottlerCheckoutCap: 10,
	}
	got := CauHinhTokenBucket(c)
	if !got.FailOpen || len(got.Buckets) != 5 {
		t.Fatalf("FailOpen=%v, %d bucket; muốn true và 5", got.FailOpen, len(got.Buckets))
	}
	for name, want := range map[string]HanMuc{"search": {60, 1}, "suggest": {300, 5}, "popular": {30, 0.5}, "checkout": {10, 0.166}} {
		if b := got.Buckets[name]; b.Anon != want {
			t.Errorf("%s.Anon = %+v, muốn %+v", name, b.Anon, want)
		}
	}
	if a := got.Buckets["search"].Auth; a == nil || *a != (HanMuc{120, 2}) {
		t.Errorf("search.Auth = %+v, muốn {120 2}", a)
	}
	if got.Buckets["suggest"].Auth != nil || got.Buckets["popular"].Auth != nil || got.Buckets["checkout"].Auth != nil {
		t.Error("suggest/popular/checkout không có tier auth riêng")
	}
}

// Bucket login (spec SP2 §6.3, §12.1 M2; throttler.config.ts:39-41): chỉ tier
// anon {THROTTLER_LOGIN_CAP, THROTTLER_LOGIN_RATE}, không Auth — route login
// là @Public nên không có req.user, key luôn tb:login:<ip>. ARGV của EVALSHA
// in số như String(number): mặc định "5", "0.083"; min Joi của LOGIN_RATE là
// 0.001 (nhỏ hơn min 0.01 của search) và soJS vẫn in dạng thập phân như JS.
// PEXPIRE ceil(5/0.083·2000) = 120482 do Lua chung tính (đo trên Redis thật ở
// TestRateLimit_SubjectLatin1).
func TestCauHinhTokenBucket_Login(t *testing.T) {
	for _, tc := range []struct {
		cap, rate       float64
		argCap, argRate string
	}{
		{5, 0.083, "5", "0.083"},
		{1, 0.001, "1", "0.001"},
		{2.5, 0.0015, "2.5", "0.0015"},
	} {
		cfg := CauHinhTokenBucket(&config.Config{ThrottlerLoginCap: tc.cap, ThrottlerLoginRate: tc.rate})
		b, ok := cfg.Buckets["login"]
		if !ok || b.Anon != (HanMuc{Capacity: tc.cap, Rate: tc.rate}) || b.Auth != nil {
			t.Errorf("cap %v rate %v: bucket login = %+v (có: %v), muốn Anon {%v %v}, Auth nil", tc.cap, tc.rate, b, ok, tc.cap, tc.rate)
			continue
		}
		g, rdb := moRedisGia(t, traVe(traMang(1, 4, 0)))
		tb := NewTokenBucket(rdb, cfg, nil, dongHoDay(1790675283159, 1790675283999))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "10.0.0.1:5555"
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		req.Header.Set("Authorization", "Bearer rac")
		rec, goi := goiTB(tb, "login", req, nil)
		if rec.Code != http.StatusOK || !goi {
			t.Fatalf("cap %v: status=%d goi=%v, muốn 200 và gọi handler", tc.cap, rec.Code, goi)
		}
		want := []string{"evalsha", ShaLuaTokenBucket, "1", "tb:login:203.0.113.9", tc.argCap, tc.argRate, "1", "1790675283159"}
		if lenh := g.cacLenh(); len(lenh) != 1 || strings.Join(lenh[0], " ") != strings.Join(want, " ") {
			t.Errorf("cap %v: lệnh Redis = %q, muốn đúng một %q", tc.cap, lenh, want)
		}
		if got := rec.Header()["X-RateLimit-Limit"]; len(got) != 1 || got[0] != tc.argCap {
			t.Errorf("cap %v: X-RateLimit-Limit = %q, muốn [%q]", tc.cap, got, tc.argCap)
		}
	}
}

// ARGV như store.ts:38: String(capacity), String(rate), "1", String(Date.now())
// — đồng hồ đọc LẦN ĐẦU. Key tb:<tên>:<IP phải nhất của XFF>.
func TestTokenBucket_ARGVVaKey(t *testing.T) {
	for _, tc := range []struct{ name, cap, rate string }{
		{"search", "60", "1"},
		{"suggest", "300", "5"},
		{"popular", "30", "0.5"},
		{"le", "1.5", "0.083"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, rdb := moRedisGia(t, traVe(traMang(1, 29, 0)))
			tb := tbTest(rdb, true, nil)
			tb.now = dongHoDay(1790675283159, 1790675283999)
			if rec, goi := goiTB(tb, tc.name, yeuCauTB(), nil); rec.Code != http.StatusOK || !goi {
				t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", rec.Code, goi)
			}
			want := []string{"evalsha", ShaLuaTokenBucket, "1", "tb:" + tc.name + ":203.0.113.9", tc.cap, tc.rate, "1", "1790675283159"}
			lenh := g.cacLenh()
			if len(lenh) != 1 || strings.Join(lenh[0], " ") != strings.Join(want, " ") {
				t.Errorf("lệnh Redis = %q, muốn đúng một %q", lenh, want)
			}
		})
	}
}

// Header như token-bucket.guard.ts:85-93 và 429 như throttler.exceptions.ts:11
// (KS1d Nn §2.4, §2.5; mốc probe popular: request 30 Remaining 0 không
// Retry-After, request 31 reset_ms 1903 ⇒ "2s.").
func TestTokenBucket_HeaderVa429(t *testing.T) {
	// Hai lần đọc đồng hồ cách nhau hơn một giây: Reset tính từ lần đọc
	// thứ nhất thì lệch đúng một giây ở mọi ca.
	const t1, t2 = 1790675283159, 1790675284401 // lần đọc 1 (ARGV), lần 2 (Reset)
	for _, tc := range []struct {
		ten                       string
		choQua, conLai, resetMs   int64
		status                    int
		remaining, reset, retryAf string // retryAf "" = không có Retry-After
		body                      string
	}{
		{"cho qua", 1, 29, 0, 200, "29", "1790675285", "", ""},
		{"cho qua het token", 1, 0, 0, 200, "0", "1790675285", "", ""},
		{"tu choi 2s", 0, 0, 1903, 429, "0", "1790675287", "2",
			httpxtest.Loi(429, "Rate limit exceeded for 'popular'. Retry after 2s.")},
		{"tu choi 1s", 0, 0, 1000, 429, "0", "1790675286", "1",
			httpxtest.Loi(429, "Rate limit exceeded for 'popular'. Retry after 1s.")},
		{"con lai am cho qua", 1, -2, 0, 200, "0", "1790675285", "", ""},
		{"con lai am tu choi", 0, -1, 500, 429, "0", "1790675285", "",
			httpxtest.Loi(429, "Rate limit exceeded for 'popular'. Retry after 1s.")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			_, rdb := moRedisGia(t, traVe(traMang(tc.choQua, tc.conLai, tc.resetMs)))
			tb := tbTest(rdb, true, nil)
			tb.now = dongHoDay(t1, t2)
			rec, goi := goiTB(tb, "popular", yeuCauTB(), nil)
			if rec.Code != tc.status || goi != (tc.status == 200) {
				t.Fatalf("status=%d goi=%v, muốn %d", rec.Code, goi, tc.status)
			}
			h := rec.Header()
			for k, want := range map[string]string{
				"X-RateLimit-Limit": "30", "X-RateLimit-Remaining": tc.remaining, "X-RateLimit-Reset": tc.reset,
			} {
				if got := h[k]; len(got) != 1 || got[0] != want {
					t.Errorf("%s = %q, muốn [%q] (đúng chữ, không canonical)", k, got, want)
				}
			}
			if _, co := h["X-Ratelimit-Limit"]; co {
				t.Error("có header dạng canonical X-Ratelimit-Limit")
			}
			if got := h["Retry-After"]; (tc.retryAf == "" && got != nil) || (tc.retryAf != "" && (len(got) != 1 || got[0] != tc.retryAf)) {
				t.Errorf("Retry-After = %q, muốn %q", got, tc.retryAf)
			}
			if tc.body != "" && rec.Body.String() != tc.body {
				t.Errorf("body:\n got %s\nwant %s", rec.Body.String(), tc.body)
			}
		})
	}
}

// Header gắn TRƯỚC handler nên còn trên 400 validation và 500 của handler
// (KS1d Nn §2.4: guard chạy trước ValidationPipe).
func TestTokenBucket_HeaderConTren400Va500CuaHandler(t *testing.T) {
	for _, tc := range []struct {
		ten    string
		trong  func(http.ResponseWriter, *http.Request)
		status int
	}{
		{"400", func(w http.ResponseWriter, _ *http.Request) {
			httpx.WriteErr(w, nil, http.StatusBadRequest, "q must be longer than or equal to 2 characters")
		}, 400},
		{"500", func(w http.ResponseWriter, r *http.Request) { httpx.Fail(w, r, errors.New("es sập")) }, 500},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			_, rdb := moRedisGia(t, traVe(traMang(1, 298, 0)))
			tb := tbTest(rdb, true, nil)
			rec, goi := goiTB(tb, "suggest", yeuCauTB(), tc.trong)
			if rec.Code != tc.status || !goi {
				t.Fatalf("status=%d goi=%v, muốn %d", rec.Code, goi, tc.status)
			}
			if got := rec.Header()["X-RateLimit-Limit"]; len(got) != 1 || got[0] != "300" {
				t.Errorf("X-RateLimit-Limit = %q, muốn [\"300\"]", got)
			}
			if got := rec.Header()["X-RateLimit-Remaining"]; len(got) != 1 || got[0] != "298" {
				t.Errorf("X-RateLimit-Remaining = %q, muốn [\"298\"]", got)
			}
		})
	}
}

// Bị từ chối thì log warn throttler_deny {name, key, remaining: 0, reset_ms}
// như token-bucket.guard.ts:46-52.
func TestTokenBucket_TuChoi_LogThrottlerDeny(t *testing.T) {
	var log bytes.Buffer
	_, rdb := moRedisGia(t, traVe(traMang(0, 0, 1903)))
	if rec, _ := goiTB(tbTest(rdb, true, &log), "popular", yeuCauTB(), nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status=%d, muốn 429", rec.Code)
	}
	for _, want := range []string{`"level":"WARN"`, `"msg":"throttler_deny"`, `"name":"popular"`,
		`"key":"tb:popular:203.0.113.9"`, `"remaining":0`, `"reset_ms":1903`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log thiếu %s:\n%s", want, log.String())
		}
	}
}

// S52: fail-open CHỈ khi bật và chữ lỗi chứa đúng một trong ba chuỗi của
// store.ts:60 — cho qua, không header, log warn throttler_fail_open. Tắt
// fail-open thì cùng lỗi đó ra 500.
func TestTokenBucket_FailOpen_BaChuoi(t *testing.T) {
	for _, tc := range []struct{ ten, loi string }{
		{"READONLY", "-READONLY You can't write against a read only replica.\r\n"},
		{"ECONNREFUSED", "-ERR connect ECONNREFUSED 10.0.0.9:6379\r\n"},
		{"Connection-is-closed", "-ERR Connection is closed.\r\n"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			loi := tc.loi
			var log bytes.Buffer
			_, rdb := moRedisGia(t, traVe(loi))
			rec, goi := goiTB(tbTest(rdb, true, &log), "search", yeuCauTB(), nil)
			if rec.Code != http.StatusOK || !goi {
				t.Fatalf("bật fail-open: status=%d goi=%v, muốn 200 và gọi handler", rec.Code, goi)
			}
			if coHeaderTB(rec.Header()) {
				t.Errorf("fail-open không được gắn header, nhận %v", rec.Header())
			}
			if !strings.Contains(log.String(), `"msg":"throttler_fail_open"`) || !strings.Contains(log.String(), `"name":"search"`) {
				t.Errorf("thiếu log throttler_fail_open:\n%s", log.String())
			}

			_, rdb = moRedisGia(t, traVe(loi))
			rec, goi = goiTB(tbTest(rdb, false, nil), "search", yeuCauTB(), nil)
			if rec.Code != http.StatusInternalServerError || goi {
				t.Fatalf("tắt fail-open: status=%d goi=%v, muốn 500 và không gọi handler", rec.Code, goi)
			}
		})
	}
}

// Mọi lỗi Redis khác ra 500 "Internal server error", kể cả khi bật
// fail-open: so chuỗi PHÂN BIỆT hoa thường, không map ngữ nghĩa (S52). Redis
// sập thật (cổng đóng) cho "connect: connection refused" chữ thường ⇒ 500,
// khớp Nest (NB-025); Redis đứt giữa lệnh (EOF) cũng 500. Lỗi được cất cho
// AccessLog.
func TestTokenBucket_LoiRedisKhac_500(t *testing.T) {
	want500 := httpxtest.Loi(500, "Internal server error")
	kiem := func(t *testing.T, rdb *goredis.Client, chuaLoi string) {
		t.Helper()
		var log bytes.Buffer
		req := yeuCauTB()
		req = req.WithContext(httpx.WithErrSlot(req.Context()))
		rec, goi := goiTB(tbTest(rdb, true, &log), "search", req, nil)
		if rec.Code != http.StatusInternalServerError || goi || rec.Body.String() != want500 {
			t.Fatalf("status=%d goi=%v body=%s, muốn 500 %s", rec.Code, goi, rec.Body.String(), want500)
		}
		if coHeaderTB(rec.Header()) {
			t.Errorf("500 do Redis không được có header TokenBucket, nhận %v", rec.Header())
		}
		if strings.Contains(log.String(), "throttler_fail_open") {
			t.Errorf("không được fail-open:\n%s", log.String())
		}
		if err := httpx.ErrFrom(req.Context()); err == nil || !strings.Contains(err.Error(), chuaLoi) {
			t.Errorf("slot lỗi = %v, muốn chứa %q", err, chuaLoi)
		}
	}
	for _, tc := range []struct{ ten, loi string }{
		{"econnrefused-chu-thuong", "-ERR connect econnrefused\r\n"},
		{"connection-is-closed-chu-thuong", "-ERR connection is closed\r\n"},
		{"readonly-chu-thuong", "-ERR readonly\r\n"},
		{"loi-lua", "-ERR user_script:14: attempt to compare nil with number\r\n"},
		{"MaxRetriesPerRequestError", "-MaxRetriesPerRequestError Reached the max retries per request limit\r\n"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			_, rdb := moRedisGia(t, traVe(tc.loi))
			kiem(t, rdb, strings.TrimSpace(strings.TrimPrefix(tc.loi, "-")))
		})
	}
	t.Run("cong-dong", func(t *testing.T) { kiem(t, redisDaDong(t), "connection refused") })
	t.Run("dut-giua-chung", func(t *testing.T) {
		_, rdb := moRedisGia(t, traVe(""))
		kiem(t, rdb, "EOF")
	})
	t.Run("reply-sai-dang", func(t *testing.T) {
		_, rdb := moRedisGia(t, traVe("*2\r\n:1\r\n:0\r\n"))
		kiem(t, rdb, "lua token bucket trả 2 phần tử, muốn 3")
	})
}

// Mirror (S3): gọi thẳng next — không lệnh Redis nào, không header.
func TestTokenBucket_Mirror_KhongChamRedis(t *testing.T) {
	g, rdb := moRedisGia(t, traVe(traMang(0, 0, 1903)))
	req := yeuCauTB()
	req = req.WithContext(mirror.With(req.Context()))
	rec, goi := goiTB(tbTest(rdb, true, nil), "popular", req, nil)
	if rec.Code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", rec.Code, goi)
	}
	if n := len(g.cacLenh()); n != 0 {
		t.Errorf("request mirror gửi %d lệnh Redis, muốn 0", n)
	}
	if coHeaderTB(rec.Header()) {
		t.Errorf("request mirror không được có header TokenBucket, nhận %v", rec.Header())
	}
}

// rdb nil chỉ xảy ra khi test dựng router không hạ tầng: cho qua, không
// header, không log.
func TestTokenBucket_RdbNil_ChoQua(t *testing.T) {
	var log bytes.Buffer
	rec, goi := goiTB(tbTest(nil, true, &log), "search", yeuCauTB(), nil)
	if rec.Code != http.StatusOK || !goi || coHeaderTB(rec.Header()) || log.Len() != 0 {
		t.Errorf("status=%d goi=%v header=%v log=%q; muốn 200, gọi handler, không header, không log",
			rec.Code, goi, rec.Header(), log.String())
	}
}

// Redis chưa có script (NOSCRIPT) ⇒ EVAL nguyên văn Lua rồi chạy như thường.
func TestTokenBucket_NOSCRIPT_ChuyenSangEVAL(t *testing.T) {
	g, rdb := moRedisGia(t, func(lenh []string) string {
		if strings.EqualFold(lenh[0], "evalsha") {
			return "-NOSCRIPT No matching script. Please use EVAL.\r\n"
		}
		return traMang(1, 59, 0)
	})
	rec, goi := goiTB(tbTest(rdb, true, nil), "search", yeuCauTB(), nil)
	if rec.Code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200", rec.Code, goi)
	}
	lenh := g.cacLenh()
	if len(lenh) != 2 || !strings.EqualFold(lenh[0][0], "evalsha") || !strings.EqualFold(lenh[1][0], "eval") {
		t.Fatalf("lệnh = %d lệnh, muốn evalsha rồi eval", len(lenh))
	}
	if lenh[1][1] != luaTokenBucket {
		t.Error("EVAL không gửi đúng nguyên văn token_bucket.lua")
	}
	if got := rec.Header()["X-RateLimit-Remaining"]; len(got) != 1 || got[0] != "59" {
		t.Errorf("X-RateLimit-Remaining = %q, muốn [\"59\"]", got)
	}
}

// Client ngắt (ctx huỷ) vẫn tiêu token như Nest: Lua chạy dưới
// context.WithoutCancel (S53).
func TestTokenBucket_ClientNgat_VanChayLua(t *testing.T) {
	g, rdb := moRedisGia(t, traVe(traMang(1, 29, 0)))
	ctx, huy := context.WithCancel(context.Background())
	huy()
	req := yeuCauTB().WithContext(ctx)
	goiTB(tbTest(rdb, true, nil), "popular", req, nil)
	if lenh := g.cacLenh(); len(lenh) != 1 || !strings.EqualFold(lenh[0][0], "evalsha") {
		t.Errorf("lệnh Redis = %q, muốn đúng một evalsha dù ctx đã huỷ", lenh)
	}
}

// Tên bucket lạ là lỗi lập trình: panic lúc dựng route, không đợi request.
func TestTokenBucket_TenLa_Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Middleware(\"khong-co\") phải panic")
		}
	}()
	tbTest(nil, true, nil).Middleware("khong-co")
}

// Math.ceil(resetMs / 1000) của throttler.exceptions.ts:11.
func TestMessageTokenBucket_KhopNest(t *testing.T) {
	for _, tc := range []struct {
		resetMs int64
		want    string
	}{
		{1903, "Rate limit exceeded for 'popular'. Retry after 2s."},
		{2000, "Rate limit exceeded for 'popular'. Retry after 2s."},
		{1000, "Rate limit exceeded for 'popular'. Retry after 1s."},
		{1001, "Rate limit exceeded for 'popular'. Retry after 2s."},
		{1, "Rate limit exceeded for 'popular'. Retry after 1s."},
	} {
		if got := MessageTokenBucket("popular", tc.resetMs); got != tc.want {
			t.Errorf("MessageTokenBucket(%d) = %q, muốn %q", tc.resetMs, got, tc.want)
		}
	}
}
