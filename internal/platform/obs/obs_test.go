// internal/platform/obs/obs_test.go
package obs

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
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

// R-28: request KHÔNG match route nào (404) hoặc match sai method (405)
// phải nhận nhãn sentinel noRouteLabel, KHÔNG PHẢI URL thật — đây chính xác
// là traffic nguy hiểm nhất cho cardinality (bot/scanner dò path ngẫu nhiên
// trên API công khai, mỗi lần dò một path khác nhau). Route đã match thật
// vẫn phải giữ nguyên pattern của nó, không bị sentinel nuốt mất.
func TestMiddleware_KhongMatchDungSentinelKhongPhaiURL(t *testing.T) {
	o := New()
	r := chi.NewRouter()
	r.Use(o.Middleware())
	r.Get("/products/{id}", func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/products/123", nil))      // match thật
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/scanner/probe/xyz", nil)) // 404
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/products/123", nil))     // 405

	rec := httptest.NewRecorder()
	o.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()

	if strings.Contains(body, `route="/scanner/probe/xyz"`) {
		t.Errorf("URL thật của request không match rò vào label route — cardinality vẫn nổ:\n%s", body)
	}
	if !strings.Contains(body, `route="/products/{id}"`) {
		t.Errorf("route đã match thật phải vẫn giữ pattern của nó:\n%s", body)
	}

	// 404 và 405 KHÔNG gộp vào cùng một dòng counter — status khác nhau
	// (404 vs 405) vẫn là nhãn khác nhau, đúng như mong đợi (status vẫn cần
	// phân biệt để quan sát được). Điều test này bảo vệ là: route KHÔNG BAO
	// GIỜ chứa URL thật ở cả hai dòng, cả hai đều dùng đúng sentinel.
	wantLines := []string{
		`http_requests_total{method="GET",mirror="false",route="` + noRouteLabel + `",status="404"} 1`,
		`http_requests_total{method="POST",mirror="false",route="` + noRouteLabel + `",status="405"} 1`,
	}
	for _, want := range wantLines {
		if !strings.Contains(body, want) {
			t.Errorf("thiếu dòng %q trong:\n%s", want, body)
		}
	}
}

// Spec SP1 §7.1, §4.4: metric HTTP KHÔNG bị tắt cho request mirror, mà có
// thêm label mirror="true"|"false" ở CẢ counter lẫn histogram — để tách được
// traffic shadow khỏi traffic thật trên dashboard.
func TestMiddleware_NhanMirror(t *testing.T) {
	o := New()
	r := chi.NewRouter()
	r.Use(o.Middleware())
	r.Get("/api/v1/categories/tree", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	thuong := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	r.ServeHTTP(httptest.NewRecorder(), thuong)
	ban := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	r.ServeHTTP(httptest.NewRecorder(), ban.WithContext(mirror.With(ban.Context())))
	r.ServeHTTP(httptest.NewRecorder(), ban.WithContext(mirror.With(ban.Context())))

	rec := httptest.NewRecorder()
	o.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()

	for _, want := range []string{
		`http_requests_total{method="GET",mirror="false",route="/api/v1/categories/tree",status="200"} 1`,
		`http_requests_total{method="GET",mirror="true",route="/api/v1/categories/tree",status="200"} 2`,
		`http_request_duration_seconds_count{method="GET",mirror="false",route="/api/v1/categories/tree",status="200"} 1`,
		`http_request_duration_seconds_count{method="GET",mirror="true",route="/api/v1/categories/tree",status="200"} 2`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("thiếu dòng %q trong:\n%s", want, body)
		}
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

// R-26 (lồng nhau): production thật lồng CẢ HAI wrapper — theo ADR-001
// (middleware/chain.go Base()), middleware.AccessLog đứng NGOÀI, obs.Middleware
// đứng phía trong hơn (sát handler hơn), nên statusRecorder (AccessLog) bọc
// statusWriter (obs) bọc handler thật. http.ResponseController đi theo chuỗi
// Unwrap() nên VỀ LÝ THUYẾT phải xuyên qua được cả hai lớp lồng nhau — test
// này ép bằng thực nghiệm thay vì suy luận: hijack từ handler trong cùng
// phải xuyên qua CẢ HAI wrapper và chạm tới recorder thật.
func TestMiddleware_HijackXuyenQuaHaiWrapperLongNhau(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	o := New()
	fw := &flushHijackRecorder{ResponseRecorder: httptest.NewRecorder()}

	var hijackErr error
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, hijackErr = http.NewResponseController(w).Hijack()
		w.WriteHeader(http.StatusOK)
	})
	// Thứ tự lồng khớp ADR-001: AccessLog (Base()) NGOÀI CÙNG, obs.Middleware
	// SÁT HANDLER hơn.
	h := middleware.AccessLog(logger)(o.Middleware()(inner))
	h.ServeHTTP(fw, httptest.NewRequest("GET", "/x", nil))

	if hijackErr != nil {
		t.Errorf("Hijack() xuyên qua 2 lớp wrapper lồng nhau lỗi: %v", hijackErr)
	}
	if !fw.hijacked {
		t.Error("Hijack() không tới được recorder thật qua 2 lớp wrapper lồng nhau")
	}
}

// DangKy: lần đầu đăng ký và trả chính collector; lần sau với collector cùng
// mô tả (router dựng hai lần trên một Obs) trả collector ĐÃ CÓ, nên số đếm
// không tách làm hai; trùng tên mà khác nhãn là lỗi lập trình ⇒ panic.
func TestDangKy_DungLaiCollectorDaCo(t *testing.T) {
	o := New()
	moi := func() *prometheus.CounterVec {
		return prometheus.NewCounterVec(prometheus.CounterOpts{Name: "thu_dem_total", Help: "đếm thử"}, []string{"k"})
	}
	a := DangKy(o.Registry(), moi())
	b := DangKy(o.Registry(), moi())
	if a != b {
		t.Fatal("lần đăng ký thứ hai không trả collector đã có")
	}
	a.WithLabelValues("x").Inc()
	b.WithLabelValues("x").Inc()

	rec := httptest.NewRecorder()
	o.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(rec.Body.String(), "\nthu_dem_total{k=\"x\"} 2\n") {
		t.Errorf("/metrics thiếu thu_dem_total{k=\"x\"} 2:\n%s", rec.Body.String())
	}

	defer func() {
		if recover() == nil {
			t.Error("trùng tên khác nhãn: muốn panic")
		}
	}()
	DangKy(o.Registry(), prometheus.NewCounterVec(prometheus.CounterOpts{Name: "thu_dem_total", Help: "đếm thử"}, []string{"khac"}))
}
