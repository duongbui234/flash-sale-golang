package ratelimit

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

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
	l := New(nil, 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)))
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
	l := New(redisDaDong(t), 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)))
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
	l := New(redisDaDong(t), 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)))
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req = req.WithContext(mirror.With(req.Context()))
	if code, goi := goiQua(l, req); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}
	if buf.Len() != 0 {
		t.Errorf("request mirror không được chạm Redis, nhưng có log:\n%s", buf.String())
	}
}
