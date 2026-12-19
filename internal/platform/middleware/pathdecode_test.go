package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

// DecodeSegments phải trả 400 cho ĐÚNG những path mà NestJS trả 400. Mọi ca
// dưới đây đã probe trên Nest thật ở :8100 (KS1b mảng nền Go, bản sửa C1, và
// probe lúc soạn plan 1b.1): lỗi đến từ middleware toàn cục forRoutes('*')
// (đăng ký thành '/api/v1/{*path}'), path-to-regexp decode TỪNG segment của
// phần sau /api/v1 bằng decodeURIComponent — kể cả khi không route nào khớp.
func TestDecodeSegments_400KhiSegmentKhongDecodeDuoc(t *testing.T) {
	vao := false
	h := DecodeSegments("/api/v1")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		vao = true
		w.WriteHeader(http.StatusOK)
	}))

	for _, tc := range []struct {
		path string
		seg  string // "" ⇒ phải đi tiếp (next)
	}{
		{"/api/v1/health/%FF", "%FF"},
		{"/api/v1/nope/%C0%80", "%C0%80"},          // overlong
		{"/api/v1/categories/tree%FF", "tree%FF"},  // cả segment thô, không riêng phần hỏng
		{"/api/v1/x/%ff", "%ff"},                   // giữ hoa/thường của segment thô
		{"/api/v1/x/%E0%A4", "%E0%A4"},             // chuỗi UTF-8 cụt
		{"/api/v1/x/%ED%A0%80", "%ED%A0%80"},       // surrogate
		{"/api/v1/x/%F4%90%80%80", "%F4%90%80%80"}, // > U+10FFFF
		{"/api/v1/x/%E1%BB%87%FF", "%E1%BB%87%FF"}, // phần đầu hợp lệ, phần sau hỏng
		{"/api/v1/x%2F%FF", "x%2F%FF"},             // %2F không tách segment
		{"/api/v1//%FF", "%FF"},                    // segment rỗng đi qua, segment sau vẫn bị kiểm
		{"/api/v1/%FF/", "%FF"},                    // "/" cuối
		{"/api/v1/x/%F0%9F%98%80/%FF", "%FF"},      // segment hợp lệ trước, hỏng sau
		{"/api/v1/x/{a}%FF", "{a}%FF"},             // RawPath giữ "{": msg in đúng chuỗi thô như Nest
		{"/API/V1/zzz/%FF", "%FF"},                 // Express so tiền tố không phân biệt hoa thường
		{"/Api/v1/%FF", "%FF"},
		{"/api/v1/%2e%2e/%FF", "%FF"},
		{"/api/v1/%E1%BB%87", ""}, // UTF-8 hợp lệ ⇒ đi tiếp (Nest: 404 của router)
		{"/api/v1/x/a%2Fb", ""},
		{"/api/v1/x/%2541", ""}, // "%41" hợp lệ
		{"/api/v1", ""},
		{"/api/v1/", ""},
		{"/zzz/%FF", ""},   // ngoài tiền tố: Nest 404 "Cannot GET /zzz/%FF"
		{"/api/v1%FF", ""}, // không phải "/api/v1/…": Nest 404
		{"/api/v12/%FF", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			vao = false
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if tc.seg == "" {
				if !vao || rec.Code != http.StatusOK {
					t.Fatalf("GET %s = %d %s, muốn đi tiếp tới next", tc.path, rec.Code, rec.Body.String())
				}
				return
			}
			want := httpxtest.Loi(400, "Failed to decode param '"+tc.seg+"'")
			if vao || rec.Code != http.StatusBadRequest || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s (next chạy: %v)\nmuốn 400 %s", tc.path, rec.Code, rec.Body.String(), vao, want)
			}
		})
	}
}

// Lỗi decode của Nest nằm ở CHÍNH lớp forRoutes('*') chứa
// CorrelationIdMiddleware, nên response 400 không có X-Correlation-ID (golden
// categories-breadcrumb-pct-ff: header không có, cũng không nằm trong
// volatileHeaders). Ở Go, CorrelationID (Base) chạy trước và đã đặt header:
// DecodeSegments phải gỡ nó khi trả 400, còn request đi tiếp thì giữ.
func TestDecodeSegments_400KhongCoCorrelationID(t *testing.T) {
	h := CorrelationID(DecodeSegments("/api/v1")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	for path, muon := range map[string]bool{
		"/api/v1/categories/%FF/breadcrumb": false,
		"/api/v1/categories/x/breadcrumb":   true,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if co := rec.Header().Get("X-Correlation-ID") != ""; co != muon {
			t.Errorf("GET %s = %d, có X-Correlation-ID = %v, muốn %v", path, rec.Code, co, muon)
		}
	}
}

// muxThamSo dựng router tổng hợp như buildMux: RoutePath ở cấp mux, route
// mount dưới r.Route("/api/v1") (chi Mount để lại key "*" rỗng trong
// URLParams), mỗi route bọc DecodePathParams. Handler trả các param đã decode
// nối bằng "|".
func muxThamSo() *chi.Mux {
	mux := chi.NewRouter()
	mux.Use(RoutePath)
	mux.NotFound(httpx.WriteRouteNotFound)
	tra := func(ten ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var gt []string
			for _, k := range ten {
				gt = append(gt, chi.URLParam(r, k))
			}
			_, _ = w.Write([]byte(strings.Join(gt, "|")))
		}
	}
	mux.Route("/api/v1", func(r chi.Router) {
		r.With(DecodePathParams).Get("/p/{id}", tra("id"))
		r.With(DecodePathParams).Get("/p/{id}/x", tra("id"))
		r.With(DecodePathParams).Get("/q/{a}/{b}", tra("a", "b"))
		r.With(DecodePathParams).Get("/tinh", tra())
	})
	return mux
}

// Express decode mỗi param ĐÚNG MỘT LẦN bằng decodeURIComponent
// (router@2.2.0 layer.js:72); RoutePath giữ param chi ở dạng thô nên
// DecodePathParams decode một lần là khớp (KS1b bản sửa C7; probe Nest:
// "%30<uuid>" → 200 như id thường).
func TestDecodePathParams_DecodeDungMotLan(t *testing.T) {
	mux := muxThamSo()
	for _, tc := range []struct{ path, want string }{
		{"/api/v1/p/%2541", "%41"}, // decode hai lần sẽ ra "A"
		{"/api/v1/p/%2541/x", "%41"},
		{"/api/v1/p/%3019ea7e7-0000-7000-8000-000000000001", "019ea7e7-0000-7000-8000-000000000001"},
		{"/api/v1/p/{a}", "{a}"},
		{"/api/v1/p/%7Ba%7D", "{a}"},
		{"/api/v1/p/a%2Fb", "a/b"},
		{"/api/v1/p/a%2Fb/", "a/b"},
		{"/api/v1/p/%C3%A9", "é"},
		{"/api/v1/p/a+b", "a+b"}, // decodeURIComponent không đổi "+"
		{"/api/v1/q/%41/%42", "A|B"},
		{"/api/v1/tinh", ""}, // không param: key "*" của Mount không bị coi là param rỗng
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != http.StatusOK || rec.Body.String() != tc.want {
				t.Errorf("GET %s = %d %q, muốn 200 %q", tc.path, rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

// chi khớp param RỖNG khi param nằm giữa path ("/p//x" → id=""), Express thì
// không khớp route nào: 404 "Cannot GET <originalUrl>" (probe KS1b:
// "/api/v1/categories//breadcrumb"). Handler không được chạy.
func TestDecodePathParams_ParamRong404(t *testing.T) {
	mux := muxThamSo()
	for _, p := range []string{"/api/v1/p//x", "/api/v1/q//b", "/api/v1/q/a//"} {
		t.Run(p, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			want := httpxtest.Loi(404, "Cannot GET "+p)
			if rec.Code != http.StatusNotFound || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn 404 %s", p, rec.Code, rec.Body.String(), want)
			}
		})
	}
}

// Lưới an toàn: route nằm ngoài DecodeSegments (hoặc router quên nó) vẫn
// không đưa byte UTF-8 hỏng tới handler — cùng 400 như Nest.
func TestDecodePathParams_UTF8Hong400(t *testing.T) {
	rec := httptest.NewRecorder()
	muxThamSo().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/p/%C0%80/x", nil))
	want := httpxtest.Loi(400, "Failed to decode param '%C0%80'")
	if rec.Code != http.StatusBadRequest || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 400 %s", rec.Code, rec.Body.String(), want)
	}
}
