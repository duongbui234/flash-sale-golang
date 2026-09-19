package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

// StripSlashes phải so route trên path THÔ như router@2.2.0 của NestJS: chỉ
// cắt MỘT dấu "/" cuối, không bao giờ để chi so trên bản đã decode. Router tổng
// hợp: /a/b là route duy nhất; mọi request khác ra 404 của chi.
func TestStripSlashes_CatMotGachCheoTrenPathTho(t *testing.T) {
	mux := chi.NewRouter()
	mux.Use(StripSlashes)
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
func TestStripSlashes_KhongCoRouteContext_DiThang(t *testing.T) {
	var got string
	h := StripSlashes(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.Path }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/a/b/", nil))
	if got != "/a/b/" {
		t.Errorf("r.URL.Path = %q, muốn giữ nguyên %q", got, "/a/b/")
	}
}
