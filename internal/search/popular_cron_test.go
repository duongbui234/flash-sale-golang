package search

// Test của cron search-popular (spec SP4 §4.8): LamMoiPopular ghi đúng key
// v1, TTL và byte JSON mà GET /search/popular (docV1Popular) và suggest
// (docV1) đọc; lỗi ⇒ metric search_popular_refresh_errors_total{error_type}
// với err.name của Nest, không ném (refreshPopular nuốt mọi lỗi).

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	goredis "github.com/redis/go-redis/v9"
)

func cronPopularThu(t *testing.T, k khoPopular, reg prometheus.Registerer) (*Cron, *redisGia) {
	t.Helper()
	rdb, g := moiRedisGia(t)
	c := moiCron(nil, k, rdb, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), reg)
	return c, g
}

// TestLamMoiPopular_KhopKeyVaJSON: byte ghi vào search:popular:v1:top20 là
// JSON.stringify(rows) của Nest (`[{"query","searchCount"}]`, ký tự <, >, &,
// U+2028 không escape), EX 3600, ghi đè không NX; docV1Popular — đường của
// GET /search/popular — đọc lại đúng các byte đó, và suggest (docV1) thấy
// cùng danh sách.
func TestLamMoiPopular_KhopKeyVaJSON(t *testing.T) {
	ds := []mucPopular{{"iphone", 5}, {`<b>&"thun"` + "\u2028", 2}, {"Iphone", 2}}
	c, g := cronPopularThu(t, &khoGia{ds: ds}, nil)
	g.kho[khoaV1] = "cũ"
	c.LamMoiPopular(context.Background())
	muon := `[{"query":"iphone","searchCount":5},{"query":"<b>&\"thun\"` + "\u2028" + `","searchCount":2},{"query":"Iphone","searchCount":2}]`
	if len(g.lenh) != 1 || strings.Join(g.lenh[0], " ") != "set "+khoaV1+" "+muon+" ex 3600" {
		t.Fatalf("lệnh Redis = %q, muốn một SET … ex 3600 với %s", g.lenh, muon)
	}
	v, err := c.svc.docV1Popular(context.Background())
	if err != nil || string(v) != muon {
		t.Fatalf("docV1Popular = (%s, %v), muốn đúng byte đã SET", v, err)
	}
	dsDoc, _, err := c.svc.docV1(context.Background())
	if err != nil || len(dsDoc) != 3 || dsDoc[1].Query != ds[1].Query {
		t.Fatalf("docV1 = (%v, %v), muốn 3 mục như đã ghi", dsDoc, err)
	}
}

// TestLamMoiPopular_Rong: 0 dòng ⇒ "[]" (không bao giờ null — NB-027).
func TestLamMoiPopular_Rong(t *testing.T) {
	c, g := cronPopularThu(t, &khoGia{}, nil)
	c.LamMoiPopular(context.Background())
	if g.kho[khoaV1] != "[]" {
		t.Fatalf("v1 = %q, muốn []", g.kho[khoaV1])
	}
}

// loiRedisTraLoi là lỗi trả lời của Redis (goredis.Error).
type loiRedisTraLoi string

func (e loiRedisTraLoi) Error() string { return string(e) }
func (loiRedisTraLoi) RedisError()     {}

var _ goredis.Error = loiRedisTraLoi("")

// TestLamMoiPopular_Loi_TangMetric: refreshPopular không ném; catch tăng
// popularRefreshErrors{error_type: err.name}: lỗi Postgres của $queryRaw ⇒
// PrismaClientKnownRequestError, hết hạn lấy kết nối ⇒ Error (pg-pool), lỗi
// trả lời Redis ⇒ ReplyError, Redis không tới được ⇒
// MaxRetriesPerRequestError (ioredis mặc định). Không SET khi DB lỗi.
func TestLamMoiPopular_Loi_TangMetric(t *testing.T) {
	cases := []struct {
		ten      string
		kho      khoGia
		loiRedis error
		nhan     string
	}{
		{"pg", khoGia{err: &pgconn.PgError{Code: "57P01", Message: "boom"}}, nil, "PrismaClientKnownRequestError"},
		{"het-han", khoGia{err: context.DeadlineExceeded}, nil, "Error"},
		{"redis-tra-loi", khoGia{ds: []mucPopular{{"a", 1}}}, loiRedisTraLoi("READONLY x"), "ReplyError"},
		{"redis-dut", khoGia{ds: []mucPopular{{"a", 1}}}, errors.New("dial tcp: connection refused"), "MaxRetriesPerRequestError"},
	}
	for _, ca := range cases {
		t.Run(ca.ten, func(t *testing.T) {
			reg := prometheus.NewRegistry()
			k := ca.kho
			c, g := cronPopularThu(t, &k, reg)
			if ca.loiRedis != nil {
				g.loi = func(int, []string) error { return ca.loiRedis }
			}
			c.LamMoiPopular(context.Background())
			if ca.loiRedis == nil && len(g.lenh) != 0 {
				t.Fatalf("DB lỗi mà vẫn gửi lệnh Redis %q", g.lenh)
			}
			soMetricTK(t, reg, "search_popular_refresh_errors_total",
				`search_popular_refresh_errors_total{error_type="`+ca.nhan+`"} 1`)
		})
	}
}

// TestDangKyLoiPopular_HaiLan: module search (route popular) và worker
// search-popular cùng process đăng ký metric vào cùng registry: lần hai dùng
// lại collector đã có, không panic, cùng một chuỗi số.
func TestDangKyLoiPopular_HaiLan(t *testing.T) {
	reg := prometheus.NewRegistry()
	a, b := dangKyLoiPopular(reg), dangKyLoiPopular(reg)
	a.WithLabelValues("Error").Inc()
	b.WithLabelValues("Error").Inc()
	soMetricTK(t, reg, "search_popular_refresh_errors_total", `search_popular_refresh_errors_total{error_type="Error"} 2`)
	rec := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, dong := range []string{
		"# HELP search_popular_refresh_errors_total Popular searches daily cron refresh errors",
		"# TYPE search_popular_refresh_errors_total counter",
	} {
		if !strings.Contains(rec.Body.String(), dong+"\n") {
			t.Errorf("/metrics thiếu %q", dong)
		}
	}
}
