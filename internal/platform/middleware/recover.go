package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Recover thay HttpExceptionFilter với @Catch() để trống — bắt MỌI thứ,
// luôn trả envelope lỗi, không bao giờ lộ chi tiết ra ngoài.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.ErrorContext(r.Context(), "Unhandled panic",
						slog.Any("error", rec),
						slog.String("url", r.URL.RequestURI()),
						slog.String("method", r.Method),
						slog.String("stack", string(debug.Stack())),
					)
					httpx.WriteErr(w, r, http.StatusInternalServerError, "Internal server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
