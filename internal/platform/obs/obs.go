// internal/platform/obs/obs.go
package obs

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// noRouteLabel gắn nhãn "route" khi chi KHÔNG match được route nào cho
// request — 404 (path không khớp bất kỳ route nào) LẪN 405 (path khớp
// nhưng sai method, vd GET-only route nhận POST). Đã verify bằng đọc chi
// v5.3.2 tree.go (node.FindRoute chỉ append vào rctx.RoutePatterns khi tìm
// được leaf CÓ handler cho đúng method — không tìm thấy leaf, hoặc thấy
// leaf nhưng sai method, cả hai đều không append gì) VÀ bằng test thực
// nghiệm (TestMiddleware_KhongMatchDungSentinelKhongPhaiURL): rctx.RoutePattern()
// rỗng chính xác ở 404/405, KHÔNG BAO GIỜ rỗng cho một route đã match thật.
//
// Đây là traffic nguy hiểm nhất cho cardinality: bot/scanner dò URL ngẫu
// nhiên trên API công khai, mỗi lần dò một path khác nhau — fallback về
// r.URL.Path (như bản đầu) đẻ ra một label value mới cho MỖI LẦN DÒ, đúng
// vấn đề mà route pattern label vốn được viết ra để chặn.
const noRouteLabel = "-unmatched-"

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
	// Label mirror ("true"|"false", spec SP1 §7.1): metric của bản mirror
	// shadowproxy gửi sang KHÔNG bị tắt, chỉ tách khỏi traffic thật.
	labels := []string{"method", "route", "status", "mirror"}
	o := &Obs{
		reg: reg,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Tổng số HTTP request theo method/route/status/mirror",
		}, labels),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Thời gian xử lý HTTP request",
			Buckets: prometheus.DefBuckets,
		}, labels),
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
			// Prometheus nổ theo số bản ghi trong DB. Rỗng nghĩa là KHÔNG
			// match được route nào (404/405, xem noRouteLabel) — KHÔNG
			// fallback về r.URL.Path, vì đó chính là traffic nguy hiểm nhất
			// cho cardinality (bot dò URL ngẫu nhiên).
			route := noRouteLabel
			if rp := routePattern(r); rp != "" {
				route = rp
			}
			status := strconv.Itoa(sw.status)
			isMirror := strconv.FormatBool(mirror.Is(r.Context()))
			o.requests.WithLabelValues(r.Method, route, status, isMirror).Inc()
			o.duration.WithLabelValues(r.Method, route, status, isMirror).
				Observe(time.Since(start).Seconds())
		})
	}
}

// Handler phục vụ /api/v1/metrics: promhttp.HandlerFor ghi text/plain THÔ
// thẳng vào w, không bọc envelope JSON — Prometheus không parse được
// envelope. Bên NestJS việc này do @SkipResponseTransform() lo.
//
// R-27: KHÔNG tự tay Gather()+expfmt.Encode() rồi ghi qua httpx.WriteRaw dù
// brief liệt httpx.WriteRaw là interface tiêu thụ — bản tự viết tay bỏ mất
// những gì promhttp.HandlerFor cho không: thương lượng gzip/zstd theo
// Accept-Encoding (Prometheus thật luôn gửi header này khi scrape),
// thương lượng OpenMetrics/protobuf, metric tự đo lỗi
// promhttp_metric_handler_errors_total, lọc theo name[], và tham số
// "; escaping=<scheme>" trong Content-Type mà expfmt.Negotiate luôn thêm.
// "Chưa ai gọi httpx.WriteRaw" là lý do YAGNI, không phải lý do viết lại hạ
// tầng scrape-critical — WriteRaw vẫn còn nguyên cho webhook (đúng nơi doc
// comment của nó chỉ tới), chỉ là /metrics không phải là first caller.
func (o *Obs) Handler() http.Handler {
	return promhttp.HandlerFor(o.reg, promhttp.HandlerOpts{Registry: o.reg})
}

// Registry trả về registry riêng của Obs — dùng khi cần đăng ký thêm metric
// domain-specific ở các module khác (SP1+).
func (o *Obs) Registry() *prometheus.Registry { return o.reg }

// DangKy đăng ký c vào reg rồi trả c. reg đã có collector cùng mô tả thì trả
// collector ĐÃ CÓ để mọi bên ghi vào cùng một chuỗi: cmd/api/router_test.go
// dựng buildMux rồi buildRouter trên cùng một Obs, nên module đăng ký metric
// của nó hai lần vào một registry. Lỗi khác (trùng tên mà khác nhãn hay help)
// là lỗi lập trình ⇒ panic, như MustRegister.
func DangKy[T prometheus.Collector](reg prometheus.Registerer, c T) T {
	err := reg.Register(c)
	if err == nil {
		return c
	}
	var da prometheus.AlreadyRegisteredError
	if errors.As(err, &da) {
		if cu, ok := da.ExistingCollector.(T); ok {
			return cu
		}
	}
	panic(err)
}
