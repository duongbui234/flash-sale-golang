// cmd/api/jsbody_router_test.go
//
// body-parser trên router THẬT (spec SP2 §5.1 bước 4, §5.3; A9, A16): Nest
// đăng ký express.json() trước middleware forRoutes('*') và trước router, nên
// thân JSON hỏng ra 400 thông điệp V8 TRƯỚC khi khớp route (kể cả route không
// tồn tại hay segment không decode được), lỗi khác ra 500; cả hai không có
// X-Correlation-ID, không chạm RateLimit (không ZADD rate_limit:*), vẫn có
// CORS và helmet. GET không parse (ID-020).
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// duongThan là route TỔNG HỢP gắn vào sub-router /api/v1 của mux thật: lát
// này chưa có route Go nào đọc thân. Handler trả kiểu và key của
// jsbody.From(ctx) để thấy giá trị đi qua đúng chuỗi middleware.
const duongThan = "/__tong-hop-than"

func muxCoRouteThan(t *testing.T, d routerDeps) *chi.Mux {
	t.Helper()
	mux := buildMux(d)
	g := guards(d, d.Quyen)
	tra := func(w http.ResponseWriter, r *http.Request) {
		v := jsbody.From(r.Context())
		fmt.Fprintf(w, "kieu=%d keys=%q", v.Kieu(), v.Keys())
	}
	api := subrouterAPI(t, mux)
	api.With(g.Public()).Post(duongThan, tra)
	api.With(g.Public()).Get(duongThan, tra)
	return mux
}

// yeuCauThan dựng request có thân, Content-Length và IP riêng.
func yeuCauThan(method, path, ct string, than []byte, them ...string) *http.Request {
	r := httptest.NewRequest(method, path, bytes.NewReader(than))
	r.RemoteAddr = "192.0.2.10:4321"
	if ct != "" {
		r.Header.Set("Content-Type", ct)
	}
	r.Header.Set("Content-Length", fmt.Sprint(len(than)))
	for i := 0; i+1 < len(them); i += 2 {
		r.Header.Set(them[i], them[i+1])
	}
	return r
}

func goiThan(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func gzipThu(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write([]byte(s))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var (
	msg500     = httpxtest.Loi(500, "Internal server error")
	msgNgoacMo = httpxtest.Loi(400, "Expected property name or '}' in JSON at position 1 (line 1 column 2)")
)

// Thân hỏng ra 400/500 trước khi so route, trước DecodeSegments, trên router
// thật (buildRouter: Base + mux). X-Correlation-ID của client bị gỡ ở lỗi
// body-parser, còn ở 404 thì được echo như mọi response khác.
func TestRouter_JSBody_LoiTruocKhopRoute(t *testing.T) {
	h := buildRouter(testDeps())
	json := "application/json"
	for _, tc := range []struct {
		ten, method, path, ct string
		than                  []byte
		ce                    string
		code                  int
		body                  string
		coCorrelation         bool
	}{
		{"route-khong-ton-tai", "POST", "/api/v1/khong-ton-tai", json, []byte("{"), "", 400, msgNgoacMo, false},
		{"route-khong-ton-tai-than-dung", "POST", "/api/v1/khong-ton-tai", json, []byte("{}"), "", 404,
			httpxtest.LoiID(404, "Cannot POST /api/v1/khong-ton-tai", "corr-cua-client"), true},
		{"sai-method", "DELETE", "/api/v1/health/live", json, []byte("{"), "", 400, msgNgoacMo, false},
		{"truoc-decode-segment", "POST", "/api/v1/x/%FF", json, []byte("{"), "", 400, msgNgoacMo, false},
		{"segment-hong-than-dung", "POST", "/api/v1/x/%FF", json, []byte("{}"), "", 400,
			httpxtest.Loi(400, "Failed to decode param '%FF'"), false},
		{"strict-null", "POST", "/api/v1/khong-ton-tai", json, []byte("null"), "", 400,
			httpxtest.Loi(400, "Unexpected token 'n', \"null\" is not valid JSON"), false},
		{"110kB", "POST", "/api/v1/khong-ton-tai", json, bytes.Repeat([]byte(" "), 110*1024), "", 500, msg500, false},
		{"charset-latin1", "POST", "/api/v1/khong-ton-tai", "application/json; charset=latin1", []byte("{}"), "", 500, msg500, false},
		{"gzip-hong", "POST", "/api/v1/khong-ton-tai", json, []byte("rac"), "gzip", 500, msg500, false},
		{"gzip-hop-le-than-hong", "POST", "/api/v1/khong-ton-tai", json, gzipThu(t, "{"), "gzip", 400, msgNgoacMo, false},
		{"text-plain-khong-parse", "POST", "/api/v1/khong-ton-tai", "text/plain", []byte("{"), "", 404,
			httpxtest.LoiID(404, "Cannot POST /api/v1/khong-ton-tai", "corr-cua-client"), true},
		{"urlencoded-khong-parse", "POST", "/api/v1/khong-ton-tai", "application/x-www-form-urlencoded", []byte("a=%"), "", 404,
			httpxtest.LoiID(404, "Cannot POST /api/v1/khong-ton-tai", "corr-cua-client"), true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			r := yeuCauThan(tc.method, tc.path, tc.ct, tc.than, "X-Correlation-Id", "corr-cua-client", "Origin", "http://localhost:3000")
			if tc.ce != "" {
				r.Header.Set("Content-Encoding", tc.ce)
			}
			rec := goiThan(h, r)
			if rec.Code != tc.code || rec.Body.String() != tc.body {
				t.Errorf("%s %s = %d %s\nmuốn %d %s", tc.method, tc.path, rec.Code, rec.Body.String(), tc.code, tc.body)
			}
			muonCorr := ""
			if tc.coCorrelation {
				muonCorr = "corr-cua-client"
			}
			hd := rec.Header()
			if hd.Get("X-Correlation-ID") != muonCorr {
				t.Errorf("X-Correlation-ID = %q, muốn %q", hd.Get("X-Correlation-ID"), muonCorr)
			}
			if hd.Get("Access-Control-Allow-Origin") != "http://localhost:3000" || hd.Get("Cross-Origin-Opener-Policy") != "same-origin" {
				t.Errorf("thiếu CORS hay helmet: %v", hd)
			}
			if hd.Get("X-RateLimit-Limit") != "" || hd.Get("ETag") != "" {
				t.Errorf("không được có X-RateLimit-* hay ETag: %v", hd)
			}
		})
	}
}

// Lỗi body-parser không chạm Limiter: Redis là cổng chết 127.0.0.1:9 kèm
// testredis.GhiVet — lệnh nào được gửi (kể cả lỗi) đều vào vết. Thân hỏng ⇒
// vết rỗng; thân đúng ⇒ handler chạy (RateLimit fail-open) và vết có lệnh
// của RateLimit, nên phép đo có răng. GET có thân hỏng: không parse (ID-020).
func TestRouter_JSBody_KhongChamLimiter(t *testing.T) {
	d := testDeps()
	d.Redis = goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	t.Cleanup(func() { _ = d.Redis.Close() })
	vet := testredis.GhiVet(d.Redis)
	h := muxCoRouteThan(t, d)
	p := "/api/v1" + duongThan

	for _, than := range []string{"{", "null", " ", `{"a":1} x`} {
		vet.Xoa()
		rec := goiThan(h, yeuCauThan("POST", p, "application/json", []byte(than)))
		if rec.Code != 400 || len(vet.Lay()) != 0 {
			t.Errorf("thân %q: %d %s, vết %v — muốn 400 và không lệnh Redis nào", than, rec.Code, rec.Body.String(), vet.Lay())
		}
	}
	vet.Xoa()
	if rec := goiThan(h, yeuCauThan("POST", p, "application/json; charset=latin1", []byte("{}"))); rec.Code != 500 || len(vet.Lay()) != 0 {
		t.Errorf("latin1: %d, vết %v — muốn 500 và không lệnh Redis nào", rec.Code, vet.Lay())
	}

	vet.Xoa()
	rec := goiThan(h, yeuCauThan("POST", p, "application/json", []byte(`{"b":1,"a":2,"1":3}`)))
	if rec.Code != 200 || rec.Body.String() != `kieu=6 keys=["1" "b" "a"]` {
		t.Errorf("thân đúng: %d %s", rec.Code, rec.Body.String())
	}
	if len(vet.Lay()) == 0 {
		t.Errorf("thân đúng mà vết rỗng — phép đo không thấy RateLimit")
	}

	vet.Xoa()
	rec = goiThan(h, yeuCauThan("GET", p, "application/json", []byte("{")))
	if rec.Code != 200 || rec.Body.String() != `kieu=0 keys=[]` || len(vet.Lay()) == 0 {
		t.Errorf("GET thân hỏng: %d %s — muốn qua (ID-020), From undefined", rec.Code, rec.Body.String())
	}
}

// Redis THẬT (DB 15): lỗi body-parser không tạo key nào; thân đúng tạo đúng
// key rate_limit:<ip>:<path> của RateLimit.
func TestRouter_JSBody_KhongTaoKeyRateLimit_RedisThat(t *testing.T) {
	d := testDeps()
	d.Redis = testredis.DB15(t)
	h := muxCoRouteThan(t, d)
	p := "/api/v1" + duongThan
	ctx := context.Background()

	for _, tc := range []struct {
		ct, than string
		code     int
	}{
		{"application/json", "{", 400},
		{"application/json", `"abc"`, 400},
		{"application/json; charset=utf-16", "{}", 500},
		{"application/json", strings.Repeat(" ", jsbody.TranByte+1), 500},
	} {
		if rec := goiThan(h, yeuCauThan("POST", p, tc.ct, []byte(tc.than))); rec.Code != tc.code {
			t.Errorf("%s %.10q: %d, muốn %d", tc.ct, tc.than, rec.Code, tc.code)
		}
	}
	if n, err := d.Redis.DBSize(ctx).Result(); err != nil || n != 0 {
		t.Fatalf("sau lỗi body-parser: DBSIZE = %d (%v), muốn 0", n, err)
	}
	if rec := goiThan(h, yeuCauThan("POST", p, "application/json", []byte("{}"))); rec.Code != 200 {
		t.Fatalf("thân đúng: %d %s", rec.Code, rec.Body.String())
	}
	key := appredis.Keys.RateLimit("192.0.2.10", p)
	if n, err := d.Redis.Exists(ctx, key).Result(); err != nil || n != 1 {
		t.Errorf("sau thân đúng: EXISTS %s = %d (%v), muốn 1", key, n, err)
	}
}

// Đo spec §14 trên router thật (Base + mux, như buildRouter) chạy trong server
// net/http: "Content-Length: 0" ⇒ object rỗng (Nest {}), không Content-Length
// ⇒ undefined (Nest undefined).
func TestRouter_JSBody_ContentLength0VaKhongThan(t *testing.T) {
	d := testDeps()
	srv := httptest.NewServer(middleware.Apply(middleware.Base(d.Cfg, d.Logger, d.Drain), muxCoRouteThan(t, d)))
	t.Cleanup(srv.Close)
	gui := func(raw string) string {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.WriteString(c, raw); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return fmt.Sprintf("%d %s", resp.StatusCode, b)
	}
	dau := "POST /api/v1" + duongThan + " HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nConnection: close\r\n"
	if got := gui(dau + "Content-Length: 0\r\n\r\n"); got != `200 kieu=6 keys=[]` {
		t.Errorf("Content-Length: 0 ⇒ %s, muốn object rỗng", got)
	}
	if got := gui(dau + "\r\n"); got != `200 kieu=0 keys=[]` {
		t.Errorf("không thân ⇒ %s, muốn undefined", got)
	}
}
