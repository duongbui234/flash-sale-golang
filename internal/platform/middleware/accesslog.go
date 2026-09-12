package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// AccessLog thay LoggingInterceptor: 4xx → warn, 5xx → error, còn lại → info.
func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := clock.NowUTC()
			sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sr, r)

			attrs := []any{
				slog.String("method", r.Method),
				slog.String("url", r.URL.RequestURI()),
				slog.Int("status", sr.status),
				slog.Int64("durationMs", time.Since(start).Milliseconds()),
			}
			switch {
			case sr.status >= 500:
				logger.ErrorContext(r.Context(), "request", attrs...)
			case sr.status >= 400:
				logger.WarnContext(r.Context(), "request", attrs...)
			default:
				logger.InfoContext(r.Context(), "request", attrs...)
			}
		})
	}
}
