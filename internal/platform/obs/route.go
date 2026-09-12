// internal/platform/obs/route.go
package obs

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// routePattern lấy pattern đã khớp của chi ("/products/{id}") thay vì URL
// thật ("/products/7c9e...") để metric label không nổ cardinality. Trả về
// "" khi chưa có route context hoặc route chưa được match (vd: middleware
// chạy ngoài phạm vi chi.Router, hoặc request 404) — nơi gọi tự fallback về
// r.URL.Path trong trường hợp đó.
func routePattern(r *http.Request) string {
	if rctx := chi.RouteContext(r.Context()); rctx != nil {
		return rctx.RoutePattern()
	}
	return ""
}
