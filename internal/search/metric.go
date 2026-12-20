// internal/search/metric.go
//
// Metric của GET /api/v1/search cùng tên, help và nhãn với SearchMetrics của
// Nest (modules/search/metrics/search-metrics.ts), ở đúng các chỗ
// search.service.ts:70-162 tăng chúng. Metric của breaker es-search (cb_*) do
// platform/breaker phát.
package search

import (
	"context"
	"errors"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
)

// metricTimKiem là ba metric của SearchMetrics mà /search tăng. Các metric
// còn lại của SearchMetrics (search_requests_total, search_latency_seconds) đã
// có tương đương trong http_requests_total và http_request_duration_seconds
// theo nhãn route của internal/platform/obs; search_popular_refresh_errors_total
// ở popular_cron.go (dangKyLoiPopular); search_sync_events_total ở
// dongbo_consumer.go (dangKySuKienDongBo); search_sync_dlq_size không port
// (Nest khai báo nhưng không chỗ nào tăng, nên Nest cũng không có chuỗi nào).
//
// Không tăng khi request là bản mirror của shadowproxy: lúc route ở mode
// shadow, Nest đã đếm chính request đó (Nest không biết mirror), và hai bên
// cùng tên metric nên đếm cả bản mirror là nhân đôi mọi tổng trên các job.
// Sau khi cắt sang mode go không còn mirror, Go đếm như Nest. Nhánh mirror
// không đọc cache nên cũng không có cache hit.
//
// nil (module dựng không có registry): không phát metric.
type metricTimKiem struct {
	trungCache  *prometheus.CounterVec // search_cache_hit_total{cache_type}
	khongKetQua prometheus.Counter     // search_results_zero_total
	loiES       *prometheus.CounterVec // search_es_errors_total{error_type}
}

// loaiCacheTimKiem: nhãn cache_type của /search (search.service.ts:93).
const loaiCacheTimKiem = "search"

// dangKyMetricTimKiem dựng ba metric và đăng ký vào reg (registry riêng của
// obs); đăng ký hai lần vào một registry ⇒ panic, như MustRegister.
// search_results_zero_total không có nhãn nên có mặt với giá trị 0 ngay khi
// đăng ký, như prom-client của Nest; hai counter có nhãn chỉ có chuỗi từ lần
// tăng đầu, cũng như Nest.
func dangKyMetricTimKiem(reg prometheus.Registerer) *metricTimKiem {
	m := &metricTimKiem{
		trungCache: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "search_cache_hit_total",
			Help: "Search cache hits",
		}, []string{"cache_type"}),
		khongKetQua: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "search_results_zero_total",
			Help: "Search queries returning 0 results",
		}),
		loiES: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "search_es_errors_total",
			Help: "Elasticsearch errors",
		}, []string{"error_type"}),
	}
	reg.MustRegister(m.trungCache, m.khongKetQua, m.loiES)
	return m
}

// trungCacheTK: search_cache_hit_total{cache_type="search"} tăng 1.
func (m *metricTimKiem) trungCacheTK() {
	if m != nil {
		m.trungCache.WithLabelValues(loaiCacheTimKiem).Inc()
	}
}

// khong: search_results_zero_total tăng 1.
func (m *metricTimKiem) khong() {
	if m != nil {
		m.khongKetQua.Inc()
	}
}

// loi: search_es_errors_total{error_type=ten} tăng 1.
func (m *metricTimKiem) loi(ten string) {
	if m != nil {
		m.loiES.WithLabelValues(ten).Inc()
	}
}

// Tên lỗi (`err.name`) của Nest dùng làm nhãn error_type
// (search.service.ts:144, :159: `(err as Error).name || 'unknown'`).
const (
	tenError              = "Error"     // new Error(...): opossum buildError, pg-pool
	tenTypeError          = "TypeError" // đọc thuộc tính của undefined/null trong JS
	tenSerializationError = "SerializationError"
)

// loiCoTen gắn tên lỗi của Nest vào một lỗi mà không đổi chữ (log
// search.fallback_triggered và log của httpx.Fail vẫn in đúng lỗi gốc) và vẫn
// bọc lỗi gốc cho errors.Is/As (lyDoFallback, httpx.StatusFor).
type loiCoTen struct {
	ten string
	err error
}

func (e *loiCoTen) Error() string { return e.err.Error() }
func (e *loiCoTen) Unwrap() error { return e.err }

// ganTen bọc err với tên lỗi Nest ten.
func ganTen(ten string, err error) error { return &loiCoTen{ten: ten, err: err} }

// tenLoiFallback là error_type ở catch của executeWithFallback
// (search.service.ts:152-160) cho lỗi err của breaker.Do:
//   - breaker từ chối (ErrOpen) hay hết 1500 ms (ErrTimeout) ⇒ "Error":
//     opossum tạo cả hai bằng buildError ⇒ `new Error(msg)` (circuit.js:717,
//     :736-737, :1014-1019);
//   - lỗi mà fn đã gắn tên (tinhTimKiem): dựng body ⇒ "SerializationError";
//     lỗi của client ES ⇒ es.TenLoiNest (ResponseError, ConnectionError,
//     TimeoutError, ProductNotSupportedError, RequestAbortedError); lỗi map
//     ⇒ tenLoiMap (DeserializationError, TypeError);
//   - còn lại chỉ là panic trong fn (lỗi mà breaker bọc) ⇒ "TypeError", như
//     TypeError ném trong action của opossum (ca S11 của oracle breaker).
func tenLoiFallback(err error) string {
	if errors.Is(err, breaker.ErrOpen) || errors.Is(err, breaker.ErrTimeout) {
		return tenError
	}
	var c *loiCoTen
	if errors.As(err, &c) {
		return c.ten
	}
	return tenTypeError
}

// tenLoiMap: thân 2xx không phải JSON ⇒ "DeserializationError"
// (errESKhongPhaiJSON); lỗi map khác (field vắng, null hay sai kiểu, mà JS
// đọc thuộc tính của nó) ⇒ "TypeError". Còn khác Nest (ID-021): thân có BOM
// đầu Go coi là không phải JSON, Nest map bình thường; Content-Type không
// phải JSON thì Nest ra TypeError, Go map bình thường.
func tenLoiMap(err error) string {
	if errors.Is(err, errESKhongPhaiJSON) {
		return "DeserializationError"
	}
	return tenTypeError
}

// tenLoiFTS là err.name của lỗi `$queryRaw` FTS bên Nest (Prisma 7.8 với
// @prisma/adapter-pg 7.8, search-fallback.service.ts) cho cùng loại lỗi:
//   - hết hạn (ctx DeadlineExceeded): chờ hay mở kết nối quá pg.HanLayKetNoi
//     = 10 s, như connectionTimeoutMillis của pg-pool. pg-pool ném `new
//     Error('timeout exceeded when trying to connect')` không có code;
//     convertDriverError của adapter-pg ném lại nguyên văn và Prisma để nguyên
//     ⇒ "Error". Hạn câu 8 s (pg.TimeoutTruyVanDong) chỉ Go có (ID-015), cũng
//     rơi vào nhánh này;
//   - còn lại: lỗi Postgres có SQLSTATE (22P02 khi shopId/category không phải
//     UUID — NB-009) và lỗi socket (từ chối, đứt kết nối). adapter-pg đổi
//     thành DriverAdapterError, Prisma đổi thành P2010 'Raw query failed' ⇒
//     "PrismaClientKnownRequestError" (probe Nest KS1d với shopId=abc).
func tenLoiFTS(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return tenError
	}
	return "PrismaClientKnownRequestError"
}

// tenLoiTimKiem là error_type ở catch ngoài của search
// (search.service.ts:137-146) cho lỗi err mà TimKiem trả:
//   - lỗi đã gắn tên: FTS (tenLoiFTS), dựng data FTS lỗi ("TypeError"), giá
//     trị cache là JSON null ("TypeError": Nest đọc `result.degraded` của
//     null, search.service.ts:98, NB-027 — sau khi đã tăng cache hit);
//   - lỗi trả lời của Redis (goredis.Error: READONLY, OOM, WRONGTYPE…) ⇒
//     "ReplyError" của ioredis;
//   - còn lại là lỗi Redis không tới được (từ chối kết nối, hết hạn đọc, cạn
//     pool) ⇒ "MaxRetriesPerRequestError": ioredis của Nest để mặc định
//     maxRetriesPerRequest 20 và hàng đợi offline, nên lệnh chỉ bị từ chối
//     sau 20 lần nối lại (ID-008). Lỗi phòng thủ của layHoacTinh (giá trị
//     tính ra không phải object hay mảng JSON) không xảy ra với /search.
func tenLoiTimKiem(err error) string {
	var c *loiCoTen
	if errors.As(err, &c) {
		return c.ten
	}
	var re goredis.Error
	if errors.As(err, &re) {
		return "ReplyError"
	}
	return "MaxRetriesPerRequestError"
}
