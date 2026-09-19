package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

// RoutePath phải cho chi so route trên path THÔ như router@2.2.0 của NestJS,
// chỉ cắt MỘT dấu "/" cuối, và để param của chi LUÔN ở dạng thô — kể cả khi
// net/url bỏ RawPath (RawPath rỗng khi escape(Path) trùng path gốc, như
// "%2541", "%FF"). Router tổng hợp: /a/b là route literal duy nhất, /p/{id}
// trả param thô chi thấy; mọi request khác ra 404 của chi.
func TestRoutePath_SoTrenPathThoCatMotGachCheo(t *testing.T) {
	mux := chi.NewRouter()
	mux.Use(RoutePath)
	mux.Get("/a/b", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.Get("/p/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chi.URLParam(r, "id")))
	})

	for _, tc := range []struct {
		path string
		code int
		body string // chỉ kiểm khi khác rỗng
	}{
		{"/a/b", http.StatusOK, ""},
		{"/a/b/", http.StatusOK, ""},
		{"/a/b//", http.StatusNotFound, ""},
		{"//", http.StatusNotFound, ""},
		{"/", http.StatusNotFound, ""},
		// %62 = "b", %2F = "/": Express so thô ⇒ không khớp /a/b.
		{"/a/%62", http.StatusNotFound, ""},
		{"/a/%62/", http.StatusNotFound, ""},
		{"/a%2Fb", http.StatusNotFound, ""},
		{"/a%2Fb/", http.StatusNotFound, ""},
		// Param giữ dạng THÔ như khi không có "/" cuối — không lúc raw lúc decode.
		{"/p/x%2Fy", http.StatusOK, "x%2Fy"},
		{"/p/x%2Fy/", http.StatusOK, "x%2Fy"},
		// RawPath rỗng (escape(Path) trùng path gốc): chi mặc định so trên
		// Path ĐÃ decode, nên "%2541" từng ra "%41" và DecodePathParams sẽ
		// decode lần hai thành "A" (KS1b, bản sửa C7). RoutePath giữ thô.
		{"/p/%2541", http.StatusOK, "%2541"},
		{"/p/%2541/", http.StatusOK, "%2541"},
		{"/p/%FF", http.StatusOK, "%FF"},
		// RawPath khác rỗng: dùng NGUYÊN RawPath, không EscapedPath() (bản
		// này escape lại "{a}" thành "%7Ba%7D"); giữ hoa/thường "%ff".
		{"/p/{a}", http.StatusOK, "{a}"},
		{"/p/%ff", http.StatusOK, "%ff"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rawTruoc, pathTruoc := req.URL.RawPath, req.URL.Path
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.code {
				t.Errorf("GET %s = %d, muốn %d", tc.path, rec.Code, tc.code)
			}
			if tc.body != "" && rec.Body.String() != tc.body {
				t.Errorf("GET %s: URLParam = %q, muốn %q", tc.path, rec.Body.String(), tc.body)
			}
			if req.URL.RawPath != rawTruoc || req.URL.Path != pathTruoc {
				t.Errorf("r.URL bị đổi: RawPath %q→%q, Path %q→%q", rawTruoc, req.URL.RawPath, pathTruoc, req.URL.Path)
			}
		})
	}
}

// Ngoài chi (không có route context) thì không làm gì — không đổi r.URL như
// nhánh rctx == nil của chimw.StripSlashes.
func TestRoutePath_KhongCoRouteContext_DiThang(t *testing.T) {
	var got string
	h := RoutePath(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.Path }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/a/b/", nil))
	if got != "/a/b/" {
		t.Errorf("r.URL.Path = %q, muốn giữ nguyên %q", got, "/a/b/")
	}
}
