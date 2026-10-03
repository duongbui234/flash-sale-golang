package search

// Metric search_* của GET /search so với SearchService.search và
// executeWithFallback của Nest (search.service.ts:70-162; search-metrics.ts):
// cache hit, kết quả rỗng, và search_es_errors_total ở HAI catch — catch của
// executeWithFallback (mọi lỗi của breaker, rồi chạy FTS) và catch ngoài của
// search (lỗi FTS, Redis, cache null). error_type là `err.name` mà Nest ra cho
// cùng loại lỗi. Bản mirror không đếm (metric.go).

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// moiServiceMetric: moiServiceTimKiem với metric search_* và cb_* trên một
// registry riêng.
func moiServiceMetric(t *testing.T, e timKiemES, f khoFTS) (*service, *redisGia, *prometheus.Registry) {
	t.Helper()
	s, g, _, _ := moiServiceTimKiem(t, e, f)
	reg := prometheus.NewRegistry()
	s.metric = dangKyMetricTimKiem(reg)
	s.ngat = breaker.New(breaker.CauHinhESSearch(), s.log, breaker.DangKyMetric(reg))
	return s, g, reg
}

// dongMetricTK: các dòng mẫu của metric ten trong /metrics của reg, theo thứ tự.
func dongMetricTK(t *testing.T, reg *prometheus.Registry, ten string) []string {
	t.Helper()
	rec := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	var kq []string
	for _, d := range strings.Split(rec.Body.String(), "\n") {
		if strings.HasPrefix(d, ten+"{") || strings.HasPrefix(d, ten+" ") {
			kq = append(kq, d)
		}
	}
	return kq
}

func soMetricTK(t *testing.T, reg *prometheus.Registry, ten string, muon ...string) {
	t.Helper()
	if got := dongMetricTK(t, reg, ten); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("%s:\n  %s\nmuốn:\n  %s", ten, strings.Join(got, "\n  "), strings.Join(muon, "\n  "))
	}
}

// Trượt (tính bằng ES) rồi trúng cache với cùng DTO: search_cache_hit_total
// {cache_type="search"} chỉ tăng ở lần trúng (search.service.ts:92-94);
// search_results_zero_total tăng ở mỗi response 0 item, cả lần trúng cache
// (:100-101, cùng chỗ log search.zero_result). Bản mirror không đếm. Có item
// thì không tăng. Help và kiểu trùng search-metrics.ts.
func TestTimKiem_Metric_TrungCacheVaKhongKetQua(t *testing.T) {
	rong := dongMapTheoTen(t, "es-dev-16") // q=zzzzqqq: 0 item
	s, _, reg := moiServiceMetric(t, &esGiaThu{tra: rong.EsRaw}, &ftsGia{})
	soMetricTK(t, reg, "search_results_zero_total", "search_results_zero_total 0")
	soMetricTK(t, reg, "search_cache_hit_total")

	ctx := context.Background()
	d := dtoThu(t, "q=zzzzqqq")
	for i, c := range []context.Context{ctx, ctx, mirror.With(ctx)} {
		if _, err := s.TimKiem(c, d); err != nil {
			t.Fatalf("lần %d: %v", i+1, err)
		}
	}
	soMetricTK(t, reg, "search_cache_hit_total", `search_cache_hit_total{cache_type="search"} 1`)
	soMetricTK(t, reg, "search_results_zero_total", "search_results_zero_total 2")

	ba := dongMapTheoTen(t, "es-dev-11") // 3 item
	s2, _, reg2 := moiServiceMetric(t, &esGiaThu{tra: ba.EsRaw}, &ftsGia{})
	if _, err := s2.TimKiem(ctx, dtoThu(t, "q=seed&sort=price_asc&limit=3")); err != nil {
		t.Fatal(err)
	}
	soMetricTK(t, reg2, "search_results_zero_total", "search_results_zero_total 0")
	soMetricTK(t, reg2, "search_es_errors_total")

	rec := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, dong := range []string{
		"# HELP search_cache_hit_total Search cache hits",
		"# TYPE search_cache_hit_total counter",
		"# HELP search_results_zero_total Search queries returning 0 results",
		"# TYPE search_results_zero_total counter",
	} {
		if !strings.Contains(rec.Body.String(), dong+"\n") {
			t.Errorf("/metrics thiếu %q", dong)
		}
	}
}

// loiHetHanThu giả lỗi hết ResponseHeaderTimeout của net/http.
type loiHetHanThu struct{}

func (loiHetHanThu) Error() string   { return "net/http: timeout awaiting response headers" }
func (loiHetHanThu) Timeout() bool   { return true }
func (loiHetHanThu) Temporary() bool { return true }

// Catch của executeWithFallback (search.service.ts:152-160): mỗi lỗi của
// breaker.Do tăng search_es_errors_total{error_type=<err.name của Nest>} đúng
// 1 rồi chạy FTS (ở đây FTS thành công nên catch ngoài không tăng):
//
//	lỗi Go                                   err.name của Nest
//	*es.ResponseError                        ResponseError
//	product check (thiếu X-Elastic-Product)  ProductNotSupportedError
//	từ chối/đứt kết nối                      ConnectionError
//	client ES hết hạn chờ header             TimeoutError
//	thân 2xx không phải JSON                 DeserializationError (Serializer.deserialize)
//	thân JSON sai shape, panic trong fn      TypeError
//
// Bản mirror không đếm.
func TestTimKiem_Metric_LoiESTheoTenNest(t *testing.T) {
	items, _ := haiDongFTS(t)
	for _, ca := range []struct {
		ten  string
		es   *esGiaThu
		muon string
	}{
		{"HTTP 400", &esGiaThu{err: &es.ResponseError{Status: 400, Body: []byte(`{"status":400}`)}}, "ResponseError"},
		{"product check", &esGiaThu{err: errors.New("the client noticed that the server is not Elasticsearch and we do not support this unknown product")}, "ProductNotSupportedError"},
		{"từ chối kết nối", &esGiaThu{err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}, "ConnectionError"},
		{"hết hạn chờ header", &esGiaThu{err: loiHetHanThu{}}, "TimeoutError"},
		{"thân không phải JSON", &esGiaThu{tra: "<html>bad gateway</html>"}, "DeserializationError"},
		{"thiếu hits", &esGiaThu{tra: `{"took":1}`}, "TypeError"},
		{"hit null", &esGiaThu{tra: `{"hits":{"hits":[null]}}`}, "TypeError"},
		{"panic trong fn", &esGiaThu{truoc: func() error { panic("hit._source là undefined") }}, "TypeError"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			s, _, reg := moiServiceMetric(t, ca.es, &ftsGia{items: items})
			if _, err := s.TimKiem(mirror.With(context.Background()), dtoThu(t, "q=seed")); err != nil {
				t.Fatalf("mirror: %v", err)
			}
			soMetricTK(t, reg, "search_es_errors_total")
			if _, err := s.TimKiem(context.Background(), dtoThu(t, "q=seed")); err != nil {
				t.Fatalf("lỗi: %v", err)
			}
			soMetricTK(t, reg, "search_es_errors_total", `search_es_errors_total{error_type="`+ca.muon+`"} 1`)
		})
	}
}

// Breaker hết giờ (opossum: Error 'Timed out after 1500ms', ETIMEDOUT) và
// breaker đang mở (Error 'Breaker is open', EOPENBREAKER): buildError của
// opossum tạo `new Error`, nên err.name là "Error" (circuit.js:1014-1019).
func TestTimKiem_Metric_LoiCuaBreaker(t *testing.T) {
	items, _ := haiDongFTS(t)
	synctest.Test(t, func(t *testing.T) {
		treo := &esGiaThu{truoc: func() error { time.Sleep(2 * time.Second); return nil }, tra: "{}"}
		s, _, reg := moiServiceMetric(t, treo, &ftsGia{items: items})
		if _, err := s.TimKiem(context.Background(), dtoThu(t, "q=seed")); err != nil {
			t.Fatal(err)
		}
		soMetricTK(t, reg, "search_es_errors_total", `search_es_errors_total{error_type="Error"} 1`)
		soMetricTK(t, reg, "cb_calls_total", `cb_calls_total{name="es-search",outcome="timeout"} 1`)
		time.Sleep(time.Second) // fn treo chạy nốt trong bong bóng
	})
	synctest.Test(t, func(t *testing.T) {
		s, _, reg := moiServiceMetric(t, &esGiaThu{err: &es.ResponseError{Status: 400}}, &ftsGia{items: items})
		for i := range 6 {
			if _, err := s.TimKiem(context.Background(), dtoThu(t, fmt.Sprintf("q=seed%d", i))); err != nil {
				t.Fatal(err)
			}
		}
		soMetricTK(t, reg, "search_es_errors_total",
			`search_es_errors_total{error_type="Error"} 1`,
			`search_es_errors_total{error_type="ResponseError"} 5`)
		soMetricTK(t, reg, "cb_state", `cb_state{name="es-search"} 2`)
		soMetricTK(t, reg, "cb_calls_total",
			`cb_calls_total{name="es-search",outcome="fail"} 5`,
			`cb_calls_total{name="es-search",outcome="short-circuit"} 1`)
	})
}

// loiTraLoiRedis giả lỗi trả lời của Redis (go-redis: proto.RedisError, thoả
// goredis.Error).
type loiTraLoiRedis string

func (e loiTraLoiRedis) Error() string { return string(e) }
func (loiTraLoiRedis) RedisError()     {}

// Catch ngoài của search (search.service.ts:137-146): lỗi làm /search ra 500
// tăng search_es_errors_total{error_type=<err.name của Nest>}; FTS lỗi sau khi
// ES lỗi thì tăng HAI lần như Nest (probe KS1d: ResponseError rồi
// PrismaClientKnownRequestError):
//
//	lỗi Go                                    err.name của Nest
//	FTS: lỗi Postgres (SQLSTATE), kết nối     PrismaClientKnownRequestError (DriverAdapterError ⇒ P2010)
//	FTS: hết hạn lấy/mở kết nối (ctx)         Error (pg-pool 'timeout exceeded when trying to connect')
//	cache search:v2:result là JSON null       TypeError (`result.degraded` của null, NB-027)
//	Redis trả lời lỗi                         ReplyError (ioredis)
//	Redis không tới được                      MaxRetriesPerRequestError (ioredis, maxRetriesPerRequest 20)
//
// Cache null là lượt TRÚNG cache với Nest: `cacheHit ? 'cache' :
// result.backend` (:90) không đọc result khi trúng, nên cacheHit tăng (:92-94)
// trước khi `result.degraded` (:98) ném TypeError. Lỗi khác không chạm cache
// hit. Bản mirror không đếm.
func TestTimKiem_Metric_CatchNgoai(t *testing.T) {
	loiES := &esGiaThu{err: &es.ResponseError{Status: 400}}
	dong := dongMapTheoTen(t, "es-dev-16")
	d := dtoThu(t, "q=zzzzqqq")
	khoa := appredis.Keys.SearchV2Result(khoaCacheTimKiem(d))
	for _, ca := range []struct {
		ten      string
		es       *esGiaThu
		fts      *ftsGia
		datRedis func(g *redisGia)
		muon     []string
		trung    []string // search_cache_hit_total
	}{
		{"FTS 22P02", loiES, &ftsGia{err: &pgconn.PgError{Code: "22P02", Message: `invalid input syntax for type uuid: "abc"`}}, nil,
			[]string{`search_es_errors_total{error_type="PrismaClientKnownRequestError"} 1`, `search_es_errors_total{error_type="ResponseError"} 1`}, nil},
		{"FTS mất kết nối", loiES, &ftsGia{err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}, nil,
			[]string{`search_es_errors_total{error_type="PrismaClientKnownRequestError"} 1`, `search_es_errors_total{error_type="ResponseError"} 1`}, nil},
		{"FTS hết hạn lấy kết nối", loiES, &ftsGia{err: fmt.Errorf("lấy kết nối: %w", context.DeadlineExceeded)}, nil,
			[]string{`search_es_errors_total{error_type="Error"} 1`, `search_es_errors_total{error_type="ResponseError"} 1`}, nil},
		{"cache null (NB-027)", &esGiaThu{tra: dong.EsRaw}, &ftsGia{}, func(g *redisGia) { g.kho[khoa] = "null" },
			[]string{`search_es_errors_total{error_type="TypeError"} 1`},
			[]string{`search_cache_hit_total{cache_type="search"} 1`}},
		{"Redis trả lỗi", &esGiaThu{tra: dong.EsRaw}, &ftsGia{}, func(g *redisGia) {
			g.loi = func(int, []string) error {
				return loiTraLoiRedis("READONLY You can't write against a read only replica.")
			}
		}, []string{`search_es_errors_total{error_type="ReplyError"} 1`}, nil},
		{"Redis không tới được", &esGiaThu{tra: dong.EsRaw}, &ftsGia{}, func(g *redisGia) {
			g.loi = func(int, []string) error {
				return &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
			}
		}, []string{`search_es_errors_total{error_type="MaxRetriesPerRequestError"} 1`}, nil},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			s, g, reg := moiServiceMetric(t, ca.es, ca.fts)
			if ca.datRedis != nil {
				ca.datRedis(g)
			}
			if _, err := s.TimKiem(context.Background(), d); err == nil {
				t.Fatal("TimKiem không lỗi")
			}
			soMetricTK(t, reg, "search_es_errors_total", ca.muon...)
			soMetricTK(t, reg, "search_cache_hit_total", ca.trung...)
		})
	}
	t.Run("mirror", func(t *testing.T) {
		s, _, reg := moiServiceMetric(t, loiES, &ftsGia{err: &pgconn.PgError{Code: "22P02"}})
		if _, err := s.TimKiem(mirror.With(context.Background()), d); err == nil {
			t.Fatal("TimKiem không lỗi")
		}
		soMetricTK(t, reg, "search_es_errors_total")
	})
}
