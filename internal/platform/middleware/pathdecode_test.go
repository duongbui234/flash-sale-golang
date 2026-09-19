package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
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
			want := `{"success":false,"data":null,"msg":"Failed to decode param '` + tc.seg + `'"}`
			if vao || rec.Code != http.StatusBadRequest || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s (next chạy: %v)\nmuốn 400 %s", tc.path, rec.Code, rec.Body.String(), vao, want)
			}
		})
	}
}
