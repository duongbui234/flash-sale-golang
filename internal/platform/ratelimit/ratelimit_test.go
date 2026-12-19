package ratelimit

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// Message khớp nguyên văn rate-limit.guard.ts:57, số giây là
// Math.ceil(windowMs / 1000).
func TestMessage_KhopNest(t *testing.T) {
	for _, tc := range []struct {
		window time.Duration
		want   string
	}{
		{60 * time.Second, "Quá nhiều request. Vui lòng thử lại sau 60 giây."},
		{1500 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 2 giây."},
		{1000 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 1 giây."},
		{999 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 1 giây."},
		{1001 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 2 giây."},
	} {
		if got := Message(tc.window); got != tc.want {
			t.Errorf("Message(%v) = %q, muốn %q", tc.window, got, tc.want)
		}
	}
}

// redisDaDong trả client trỏ vào một cổng không ai nghe: mọi lệnh lỗi
// "connection refused" ngay. Đây là Redis lỗi THẬT (không mock) mà không cần
// hạ tầng, nên chạy được trong -short.
//
// Cổng 9 (discard) CỐ ĐỊNH, không phải "listen 127.0.0.1:0 rồi Close": cổng
// vừa đóng nằm trong dải cổng tạm, OS cấp lại được cho server giả của một
// package test chạy song song ⇒ nối nhầm (I-1 review cuối 1d.1). Cổng 9 nằm
// ngoài dải cổng tạm (Linux mặc định 32768–60999) nên không bao giờ được cấp
// như vậy; không tiến trình nào nghe cổng 9 trên máy dev lẫn runner CI —
// TestDiaChiESChet_TuChoiNgay (cmd/api, chạy cả ở -short) đỏ ngay nếu có.
func redisDaDong(t *testing.T) *goredis.Client {
	t.Helper()
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// goiQua gửi req qua l.Middleware() và trả status + handler phía trong có
// được gọi hay không.
func goiQua(l *Limiter, req *http.Request) (int, bool) {
	goi := false
	h := l.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		goi = true
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, goi
}

// rdb nil chỉ xảy ra khi test dựng router không có hạ tầng: cho qua, không log.
func TestMiddleware_RdbNil_ChoQuaKhongLog(t *testing.T) {
	var buf bytes.Buffer
	l := New(nil, 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)), nil)
	for i := 0; i < 3; i++ {
		if code, goi := goiQua(l, httptest.NewRequest(http.MethodGet, "/x", nil)); code != http.StatusOK || !goi {
			t.Fatalf("lần %d: status=%d goi=%v, muốn 200 và gọi handler", i+1, code, goi)
		}
	}
	if buf.Len() != 0 {
		t.Errorf("rdb nil không được log gì, nhận:\n%s", buf.String())
	}
}

// Redis lỗi ⇒ fail-open, log warn (spec §7.3). Khớp ioredis: pipeline vẫn
// resolve, `results[1][1] ?? 0` ra 0 nên không bao giờ 429 vì Redis chết.
func TestMiddleware_RedisLoi_FailOpenVaLogWarn(t *testing.T) {
	var buf bytes.Buffer
	l := New(redisDaDong(t), 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)), nil)
	for i := 0; i < 2; i++ {
		if code, goi := goiQua(l, httptest.NewRequest(http.MethodGet, "/x", nil)); code != http.StatusOK || !goi {
			t.Fatalf("lần %d: status=%d goi=%v, muốn 200 và gọi handler (fail-open)", i+1, code, goi)
		}
	}
	if !strings.Contains(buf.String(), `"level":"WARN"`) {
		t.Errorf("Redis lỗi phải log warn, nhận:\n%s", buf.String())
	}
}

// Request mirror return NGAY, không chạm Redis: với Redis đã đóng, không có
// log warn nào nghĩa là không lệnh nào được gửi.
func TestMiddleware_Mirror_KhongChamRedis(t *testing.T) {
	var buf bytes.Buffer
	l := New(redisDaDong(t), 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)), nil)
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req = req.WithContext(mirror.With(req.Context()))
	if code, goi := goiQua(l, req); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}
	if buf.Len() != 0 {
		t.Errorf("request mirror không được chạm Redis, nhưng có log:\n%s", buf.String())
	}
}

// traTheoTen trả lời pipeline RateLimit trên Redis giả: số nguyên cho cả bốn
// lệnh (ZCARD = 0 ⇒ cho qua).
func traTheoTen(lenh []string) string {
	if strings.EqualFold(lenh[0], "zadd") || strings.EqualFold(lenh[0], "expire") {
		return ":1\r\n"
	}
	return ":0\r\n"
}

// Spec SP2 A34 (§11.2 N2): đồng hồ tiêm qua New là đồng hồ của Limiter — đọc
// MỘT lần mỗi request, ra mốc ZREMRANGEBYSCORE (now − window), score và phần
// đầu member của ZADD.
func TestNew_DongHoTiem(t *testing.T) {
	g, rdb := moRedisGia(t, traTheoTen)
	l := New(rdb, 100, time.Minute, nil, dongHoDay(1790675283159, 1790675299999))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req.RemoteAddr = "10.0.0.1:5555"
	if code, goi := goiQua(l, req); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}
	const key = "rate_limit:10.0.0.1:/api/v1/x"
	lenh := g.cacLenh()
	if len(lenh) != 4 {
		t.Fatalf("lệnh Redis = %q, muốn 4 lệnh của pipeline", lenh)
	}
	for i, muon := range [][]string{
		{"zremrangebyscore", key, "0", "1790675223159"},
		{"zcard", key},
		{"zadd", key, "1790675283159"},
		{"expire", key, "61"},
	} {
		if got := lenh[i][:len(muon)]; strings.Join(got, " ") != strings.Join(muon, " ") {
			t.Errorf("lệnh %d = %q, muốn bắt đầu bằng %q", i+1, lenh[i], muon)
		}
	}
	if m := lenh[2][3]; !regexp.MustCompile(`^1790675283159-[0-9a-z]{6}$`).MatchString(m) {
		t.Errorf("member ZADD = %q, muốn 1790675283159-<6 ký tự base36>", m)
	}
}

// Spec SP2 A34: đồng hồ tiêm qua NewTokenBucket là đồng hồ của TokenBucket —
// lần đọc thứ nhất vào ARGV của Lua, lần thứ hai vào X-RateLimit-Reset.
func TestNewTokenBucket_DongHoTiem(t *testing.T) {
	g, rdb := moRedisGia(t, traVe(traMang(0, 0, 1903)))
	tb := NewTokenBucket(rdb, TokenBucketConfig{FailOpen: true, Buckets: bucketTest()}, nil,
		dongHoDay(1790675283159, 1790675284401))
	rec, goi := goiTB(tb, "popular", yeuCauTB(), nil)
	if rec.Code != http.StatusTooManyRequests || goi {
		t.Fatalf("status=%d goi=%v, muốn 429", rec.Code, goi)
	}
	lenh := g.cacLenh()
	if len(lenh) != 1 || lenh[0][len(lenh[0])-1] != "1790675283159" {
		t.Errorf("lệnh Redis = %q, muốn một EVALSHA có ARGV cuối 1790675283159", lenh)
	}
	if got := rec.Header()["X-RateLimit-Reset"]; len(got) != 1 || got[0] != "1790675287" {
		t.Errorf("X-RateLimit-Reset = %q, muốn [1790675287] = ceil((1790675284401 + 1903) / 1000)", got)
	}
}

// now nil ⇒ clock.NowUTC: đồng hồ thật, ở UTC.
func TestNew_NowNil_ClockNowUTC(t *testing.T) {
	for ten, now := range map[string]func() time.Time{
		"Limiter":     New(nil, 1, time.Minute, nil, nil).now,
		"TokenBucket": NewTokenBucket(nil, TokenBucketConfig{}, nil, nil).now,
	} {
		if now == nil {
			t.Fatalf("%s: now nil", ten)
		}
		got, that := now(), time.Now()
		if got.Location() != time.UTC || that.Sub(got).Abs() > 5*time.Second {
			t.Errorf("%s: now() = %v, muốn giờ thật ở UTC (≈ %v)", ten, got, that.UTC())
		}
	}
}

// traZCard trả lời pipeline RateLimit trên Redis giả như traTheoTen, với
// ZCARD = n.
func traZCard(n int64) func([]string) string {
	return func(lenh []string) string {
		if strings.EqualFold(lenh[0], "zcard") {
			return fmt.Sprintf(":%d\r\n", n)
		}
		return traTheoTen(lenh)
	}
}

// goiMw gửi req qua mw và trả response + handler phía trong có được gọi hay
// không.
func goiMw(mw func(http.Handler) http.Handler, req *http.Request) (*httptest.ResponseRecorder, bool) {
	goi := false
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		goi = true
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, goi
}

// Spec SP2 §6.4: Voi(max, window) chạy ĐÚNG pipeline của Middleware() với
// ngưỡng của route (@RateLimit({max, windowMs}), rate-limit.guard.ts:31-37):
// mốc ZREMRANGEBYSCORE = now − window, EXPIRE = ceil(window/1000) + 1, so
// ZCARD (đọc TRƯỚC ZADD) với max, message 429 theo window — trên CÙNG key
// rate_limit:<ip>:<path> với ngưỡng mặc định. Middleware() là
// Voi(RATE_LIMIT_MAX, RATE_LIMIT_WINDOW_MS); gọi Voi không đổi Limiter.
func TestVoi_NguongVaCuaSoCuaRoute(t *testing.T) {
	const ms = int64(1790675283159)
	const key = "rate_limit:10.0.0.1:/api/v1/auth/refresh"
	voi := func(max int, window time.Duration) func(*Limiter) func(http.Handler) http.Handler {
		return func(l *Limiter) func(http.Handler) http.Handler { return l.Voi(max, window) }
	}
	macDinh := func(l *Limiter) func(http.Handler) http.Handler { return l.Middleware() }
	for _, tc := range []struct {
		ten    string
		mw     func(*Limiter) func(http.Handler) http.Handler
		zcard  int64
		code   int
		moc    string // tham số cuối của ZREMRANGEBYSCORE: now − window
		expire string
		msg    string // message 429; rỗng khi cho qua
	}{
		{"refresh 20/60 s, ZCARD 19 ⇒ qua", voi(20, time.Minute), 19, 200, "1790675223159", "61", ""},
		{"refresh 20/60 s, ZCARD 20 ⇒ 429", voi(20, time.Minute), 20, 429, "1790675223159", "61",
			"Quá nhiều request. Vui lòng thử lại sau 60 giây."},
		{"login 5/60 s, ZCARD 5 ⇒ 429", voi(5, time.Minute), 5, 429, "1790675223159", "61",
			"Quá nhiều request. Vui lòng thử lại sau 60 giây."},
		{"cửa sổ 30 s ⇒ mốc now − 30000, EXPIRE 31, 30 giây", voi(20, 30*time.Second), 20, 429, "1790675253159", "31",
			"Quá nhiều request. Vui lòng thử lại sau 30 giây."},
		{"cửa sổ 1500 ms ⇒ EXPIRE ceil(1,5)+1 = 3, 2 giây", voi(2, 1500*time.Millisecond), 2, 429, "1790675281659", "3",
			"Quá nhiều request. Vui lòng thử lại sau 2 giây."},
		{"max 0 ⇒ 0 >= 0 ⇒ 429 như Nest (`perEndpoint?.max ?? …` giữ 0)", voi(0, time.Minute), 0, 429, "1790675223159", "61",
			"Quá nhiều request. Vui lòng thử lại sau 60 giây."},
		{"Middleware() = Voi(100, 60 s): ZCARD 99 ⇒ qua", macDinh, 99, 200, "1790675223159", "61", ""},
		{"Middleware() = Voi(100, 60 s): ZCARD 100 ⇒ 429", macDinh, 100, 429, "1790675223159", "61",
			"Quá nhiều request. Vui lòng thử lại sau 60 giây."},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			g, rdb := moRedisGia(t, traZCard(tc.zcard))
			l := New(rdb, 100, time.Minute, nil, dongHoDay(ms))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
			req.RemoteAddr = "10.0.0.1:5555"
			rec, goi := goiMw(tc.mw(l), req)
			if rec.Code != tc.code || goi != (tc.code == http.StatusOK) {
				t.Fatalf("status=%d goi=%v, muốn %d (handler chỉ được gọi khi 200)", rec.Code, goi, tc.code)
			}
			if want := httpxtest.Loi(429, tc.msg); tc.msg != "" && rec.Body.String() != want {
				t.Errorf("body = %s\nmuốn %s", rec.Body.String(), want)
			}
			lenh := g.cacLenh()
			if len(lenh) != 4 {
				t.Fatalf("lệnh Redis = %q, muốn 4 lệnh của pipeline", lenh)
			}
			for i, muon := range [][]string{
				{"zremrangebyscore", key, "0", tc.moc},
				{"zcard", key},
				{"zadd", key, "1790675283159"},
				{"expire", key, tc.expire},
			} {
				if got := lenh[i]; len(got) < len(muon) || strings.Join(got[:len(muon)], " ") != strings.Join(muon, " ") {
					t.Errorf("lệnh %d = %q, muốn bắt đầu bằng %q", i+1, got, muon)
				}
			}
			if m := lenh[2][len(lenh[2])-1]; !regexp.MustCompile(`^1790675283159-[0-9a-z]{6}$`).MatchString(m) {
				t.Errorf("member ZADD = %q, muốn 1790675283159-<6 ký tự base36>", m)
			}
		})
	}

	t.Run("Voi không đổi ngưỡng mặc định của Limiter", func(t *testing.T) {
		g, rdb := moRedisGia(t, traZCard(20))
		l := New(rdb, 100, time.Minute, nil, dongHoDay(ms))
		refresh := l.Voi(20, 30*time.Second)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		req.RemoteAddr = "10.0.0.1:5555"
		if rec, _ := goiMw(refresh, req); rec.Code != http.StatusTooManyRequests {
			t.Fatalf("Voi(20, 30 s) với ZCARD 20 = %d, muốn 429", rec.Code)
		}
		if rec, goi := goiMw(l.Middleware(), req); rec.Code != http.StatusOK || !goi {
			t.Fatalf("Middleware() sau Voi với ZCARD 20 = %d goi=%v, muốn 200 (ngưỡng 100 giữ nguyên)", rec.Code, goi)
		}
		lenh := g.cacLenh()
		if len(lenh) != 8 || strings.Join(lenh[7], " ") != "expire "+key+" 61" {
			t.Errorf("lệnh Redis = %q, muốn hai pipeline, lượt sau EXPIRE 61", lenh)
		}
	})
}

// Voi giữ đủ các nhánh cho qua của Middleware(): mirror return ngay (không
// chạm Redis, kể cả max 0), rdb nil cho qua không log, Redis lỗi thì log warn
// rồi fail-open với ZCARD = 0.
func TestVoi_NhanhChoQua(t *testing.T) {
	t.Run("mirror", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(redisDaDong(t), 100, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)), nil)
		req := httptest.NewRequest(http.MethodPost, "/x", nil)
		req = req.WithContext(mirror.With(req.Context()))
		if rec, goi := goiMw(l.Voi(0, time.Minute), req); rec.Code != http.StatusOK || !goi {
			t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", rec.Code, goi)
		}
		if buf.Len() != 0 {
			t.Errorf("request mirror không được chạm Redis, nhưng có log:\n%s", buf.String())
		}
	})
	t.Run("rdb nil", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(nil, 100, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)), nil)
		if rec, goi := goiMw(l.Voi(0, time.Minute), httptest.NewRequest(http.MethodPost, "/x", nil)); rec.Code != http.StatusOK || !goi {
			t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", rec.Code, goi)
		}
		if buf.Len() != 0 {
			t.Errorf("rdb nil không được log gì, nhận:\n%s", buf.String())
		}
	})
	t.Run("Redis lỗi", func(t *testing.T) {
		var buf bytes.Buffer
		l := New(redisDaDong(t), 100, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)), nil)
		if rec, goi := goiMw(l.Voi(1, time.Minute), httptest.NewRequest(http.MethodPost, "/x", nil)); rec.Code != http.StatusOK || !goi {
			t.Fatalf("status=%d goi=%v, muốn 200 (fail-open, ZCARD coi là 0 < 1)", rec.Code, goi)
		}
		if !strings.Contains(buf.String(), `"level":"WARN"`) {
			t.Errorf("Redis lỗi phải log warn, nhận:\n%s", buf.String())
		}
	})
}
