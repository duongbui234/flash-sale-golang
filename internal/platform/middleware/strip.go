package middleware

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// StripSlashes cho chi so route với ĐÚNG MỘT dấu "/" cuối đã cắt, trên path
// THÔ — thay cho chimw.StripSlashes (chi v5.3.2).
//
// Vì sao không dùng bản của chi: khi rctx.RoutePath rỗng, chimw.StripSlashes
// lấy r.URL.Path (ĐÃ decode) rồi ghi bản đã cắt vào rctx.RoutePath, trong khi
// Mux.routeHTTP ưu tiên r.URL.RawPath khi RoutePath rỗng. Kết quả: chỉ riêng
// request có "/" cuối bị so route trên path đã decode — "/api/v1/health/%6Cive/"
// và "/api/v1/health%2Flive/" khớp /health/live và trả 200, còn NestJS
// (Express 5.2.1, router@2.2.0 so trên pathname thô, strict:false) trả 404.
//
// Bản này lấy path theo ĐÚNG thứ tự Mux.routeHTTP dùng: rctx.RoutePath, rồi
// r.URL.RawPath nếu khác rỗng, rồi r.URL.Path. Nếu path dài hơn 1 và kết thúc
// bằng "/", cắt đúng MỘT dấu và gán vào rctx.RoutePath. KHÔNG bao giờ đổi
// r.URL: 404 vẫn in originalUrl (RequestURI), key rate limit (EscapedPath)
// của "/x/" vẫn khác "/x" — đều giống Nest. Hai dấu "/" cuối vẫn còn một dấu
// sau khi cắt nên vẫn 404, cũng giống Nest.
//
// Chỉ có tác dụng bên trong chi (đăng ký bằng r.Use của một chi.Mux): không có
// route context thì đi thẳng, không sửa gì.
func StripSlashes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rctx := chi.RouteContext(r.Context())
		if rctx == nil {
			next.ServeHTTP(w, r)
			return
		}
		path := rctx.RoutePath
		if path == "" {
			if r.URL.RawPath != "" {
				path = r.URL.RawPath
			} else {
				path = r.URL.Path
			}
		}
		if len(path) > 1 && path[len(path)-1] == '/' {
			rctx.RoutePath = path[:len(path)-1]
		}
		next.ServeHTTP(w, r)
	})
}
