// internal/platform/obs/obs_test.go
package obs

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// /api/v1/metrics phải là text/plain THÔ — Prometheus không parse được envelope
// JSON. Bên NestJS chuyện này do @SkipResponseTransform lo.
func TestHandler_TraTextPlainKhongBocEnvelope(t *testing.T) {
	o := New()
	rec := httptest.NewRecorder()
	o.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/metrics", nil))

	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("Content-Type = %q, muốn text/plain", ct)
	}
	if strings.HasPrefix(strings.TrimSpace(rec.Body.String()), "{") {
		t.Error("body bị bọc JSON — Prometheus sẽ không parse được")
	}
}

func TestMiddleware_GhiNhanRequest(t *testing.T) {
	o := New()
	h := o.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/products", nil))

	rec := httptest.NewRecorder()
	o.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{"http_requests_total", "http_request_duration_seconds"} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics thiếu %q", want)
		}
	}
}

// TestMiddleware_DungRoutePatternKhongPhaiURLThat chứng minh THỰC NGHIỆM
// (không chỉ suy luận tĩnh) rằng cardinality protection thật sự engage khi
// Middleware() được lắp bằng r.Use() trực tiếp trên chi.Router — đúng vị trí
// mà kế hoạch cmd/api/main.go dùng (obs.Middleware() lắp TRƯỚC khi route
// được đăng ký, xem docs/superpowers/plans/2026-09-12-sp0-nen-tang.md
// ~dòng 3578-3589). Hai request tới /products/aaa và /products/bbb phải gộp
// vào MỘT label value "/products/{id}" — nếu route pattern không engage
// (vd: middleware đọc RouteContext trước khi chi kịp match, hoặc middleware
// nằm ngoài chi router), mỗi id sẽ tạo một label riêng và test này bắt được.
func TestMiddleware_DungRoutePatternKhongPhaiURLThat(t *testing.T) {
	o := New()
	r := chi.NewRouter()
	r.Use(o.Middleware())
	r.Get("/products/{id}", func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/products/aaa", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/products/bbb", nil))

	rec := httptest.NewRecorder()
	o.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()

	if strings.Contains(body, `route="/products/aaa"`) || strings.Contains(body, `route="/products/bbb"`) {
		t.Errorf("label route bị rò URL thật (id) — cardinality protection KHÔNG hoạt động:\n%s", body)
	}

	re := regexp.MustCompile(`http_requests_total\{[^}]*route="/products/\{id\}"[^}]*\}\s+(\d+)`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("không tìm thấy http_requests_total với route=\"/products/{id}\" trong:\n%s", body)
	}
	if m[1] != "2" {
		t.Errorf("http_requests_total{route=\"/products/{id}\"} = %s, muốn 2 (2 request khác id phải gộp vào cùng 1 label)", m[1])
	}
}

// flushHijackRecorder tái sử dụng httptest.ResponseRecorder (đã implement
// http.Flusher qua field Flushed) và thêm Hijack() để đóng vai một
// ResponseWriter thật hỗ trợ cả hai capability.
type flushHijackRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (f *flushHijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	f.hijacked = true
	return nil, nil, nil
}

// R-26: statusWriter phải trong suốt với http.Flusher/http.Hijacker qua
// Unwrap() — nếu không, bọc Middleware() quanh một handler cần hijack (vd:
// server Engine.IO/Socket.IO viết tay ở sub-project sau) sẽ âm thầm mất khả
// năng đó. Test này KHÔNG chỉ kiểm tra method Unwrap tồn tại — nó thực sự
// gọi http.NewResponseController(w).Flush()/.Hijack() TỪ BÊN TRONG handler
// bị bọc và xác nhận lệnh gọi chạm tới recorder thật bên dưới.
func TestMiddleware_FlushHijackXuyenQuaWrapper(t *testing.T) {
	o := New()
	fw := &flushHijackRecorder{ResponseRecorder: httptest.NewRecorder()}

	var flushErr, hijackErr error
	h := o.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		flushErr = rc.Flush()
		_, _, hijackErr = rc.Hijack()
		w.WriteHeader(http.StatusOK)
	}))
	h.ServeHTTP(fw, httptest.NewRequest("GET", "/x", nil))

	if flushErr != nil {
		t.Errorf("Flush() qua wrapper lỗi: %v", flushErr)
	}
	if !fw.Flushed {
		t.Error("Flush() không tới được recorder thật — Unwrap() không hoạt động")
	}
	if hijackErr != nil {
		t.Errorf("Hijack() qua wrapper lỗi: %v", hijackErr)
	}
	if !fw.hijacked {
		t.Error("Hijack() không tới được recorder thật — Unwrap() không hoạt động")
	}
}
