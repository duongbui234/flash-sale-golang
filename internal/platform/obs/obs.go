// internal/platform/obs/obs.go
package obs

import (
	"bytes"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/common/expfmt"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

type Obs struct {
	reg      *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// New dựng registry riêng (KHÔNG dùng prometheus.DefaultRegisterer/registry
// global) — nếu một dependency nào đó lỡ MustRegister vào default registry
// (thường gặp ở các thư viện third-party gọi từ init()), metric của nó
// không được lẫn vào /metrics của service này mà không ai hay biết.
func New() *Obs {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{Namespace: "flash_sale"}),
	)
	o := &Obs{
		reg: reg,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Tổng số HTTP request theo method/route/status",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Thời gian xử lý HTTP request",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route", "status"}),
	}
	reg.MustRegister(o.requests, o.duration)
	return o
}

// statusWriter bọc http.ResponseWriter để bắt status code thật — handler có
// thể không gọi WriteHeader tường minh khi trả 200, nên mặc định là 200.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap (R-26) không có lời gọi trực tiếp nào trong package này — nó tồn
// tại để http.ResponseController (net/http, đi theo chuỗi Unwrap()) chạm
// được tới http.Flusher/http.Hijacker THẬT của w bên dưới statusWriter.
// Thiếu method này, bọc Middleware() quanh một handler cần hijack (vd:
// server Engine.IO/Socket.IO viết tay ở một sub-project sau) sẽ âm thầm mất
// khả năng đó — lỗi kinh điển của Go middleware, chỉ lộ ra khi có handler
// cần hijack. ĐỪNG xoá vì "không ai gọi" — stdlib gọi nó phản chiếu qua
// interface, không qua lời gọi trực tiếp trong code này.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// Middleware ghi nhận http_requests_total + http_request_duration_seconds
// cho mọi request đi qua nó, gắn nhãn method/route/status.
func (o *Obs) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := clock.NowUTC()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)

			// Đọc route pattern SAU KHI next.ServeHTTP trả về: nếu middleware
			// này được lắp bằng r.Use() trực tiếp trên chi.Router (đúng cách
			// cmd/api/main.go dùng), chi đã match xong route bên trong lời
			// gọi next.ServeHTTP và ghi RoutePattern vào *chi.Context — cùng
			// một con trỏ mà r.Context() thấy ở đây. Dùng route pattern
			// ("/products/{id}") thay vì URL thật ("/products/7c9e...") —
			// nếu không mỗi id sẽ là một label value và cardinality
			// Prometheus nổ theo số bản ghi trong DB.
			route := r.URL.Path
			if rp := routePattern(r); rp != "" {
				route = rp
			}
			status := strconv.Itoa(sw.status)
			o.requests.WithLabelValues(r.Method, route, status).Inc()
			o.duration.WithLabelValues(r.Method, route, status).
				Observe(time.Since(start).Seconds())
		})
	}
}

// Handler phục vụ /api/v1/metrics: trả text/plain THÔ qua httpx.WriteRaw,
// không bọc envelope JSON — Prometheus không parse được envelope. Bên
// NestJS việc này do @SkipResponseTransform() lo; ở Go, handler tự viết
// thân response bằng tay thay vì gọi httpx.WriteOK/WriteErr.
func (o *Obs) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mfs, err := o.reg.Gather()
		if err != nil {
			httpx.WriteRaw(w, http.StatusInternalServerError, []byte(err.Error()), "text/plain; charset=utf-8")
			return
		}
		format := expfmt.NewFormat(expfmt.TypeTextPlain)
		var buf bytes.Buffer
		enc := expfmt.NewEncoder(&buf, format)
		for _, mf := range mfs {
			if err := enc.Encode(mf); err != nil {
				httpx.WriteRaw(w, http.StatusInternalServerError, []byte(err.Error()), "text/plain; charset=utf-8")
				return
			}
		}
		httpx.WriteRaw(w, http.StatusOK, buf.Bytes(), string(format))
	})
}

// Registry trả về registry riêng của Obs — dùng khi cần đăng ký thêm metric
// domain-specific ở các module khác (SP1+).
func (o *Obs) Registry() *prometheus.Registry { return o.reg }
