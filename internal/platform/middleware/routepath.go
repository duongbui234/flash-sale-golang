package middleware

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// RoutePath cho chi so route trên path THÔ, với ĐÚNG MỘT dấu "/" cuối đã cắt
// (spec SP1 §7.5, §11.4) — thay StripSlashes của lát 1a và chimw.StripSlashes.
//
// Path thô là duongTho(r): r.URL.RawPath nếu khác rỗng, không thì
// r.URL.EscapedPath() (khi RawPath rỗng, EscapedPath() chính là path gốc).
// Gán LUÔN vào rctx.RoutePath, kể cả khi không có "/" cuối. Hai lý do:
//   - Express (router@2.2.0, strict:false) so route trên pathname thô và nhận
//     một "/" cuối: "/api/v1/health/%6Cive/" và "/api/v1/health%2Flive/" phải
//     404 như Nest, không khớp /health/live.
//   - Khi RawPath rỗng (vd "%2541", "%FF": escape(Path) trùng path gốc), chi
//     mặc định so trên r.URL.Path ĐÃ decode, nên param đã bị decode một lần;
//     DecodePathParams decode thêm lần nữa thì "%2541" thành "A", trong khi
//     Nest ra "%41" (KS1b, bản sửa C7). Gán path thô thì param chi LUÔN thô
//     và chỉ được decode đúng một lần ở DecodePathParams.
//
// KHÔNG dùng thẳng EscapedPath() khi RawPath khác rỗng: nó bỏ RawPath có ký tự
// như "{", "|" và escape lại, nên param thô "{a}%FF" thành "%7Ba%7D%FF".
//
// KHÔNG bao giờ đổi r.URL: 404 vẫn in originalUrl (RequestURI), key rate limit
// (EscapedPath) của "/x/" vẫn khác "/x" — đều giống Nest. Hai dấu "/" cuối
// vẫn còn một dấu sau khi cắt nên vẫn 404, cũng giống Nest.
//
// Chỉ có tác dụng bên trong chi (đăng ký bằng r.Use của một chi.Mux): không có
// route context thì đi thẳng, không sửa gì.
func RoutePath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rctx := chi.RouteContext(r.Context())
		if rctx == nil {
			next.ServeHTTP(w, r)
			return
		}
		path := duongTho(r)
		if len(path) > 1 && path[len(path)-1] == '/' {
			path = path[:len(path)-1]
		}
		rctx.RoutePath = path
		next.ServeHTTP(w, r)
	})
}
