package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap (R-26) không có lời gọi trực tiếp nào trong package này — nó tồn
// tại để http.ResponseController (net/http, đi theo chuỗi Unwrap()) chạm
// được tới http.Flusher/http.Hijacker THẬT của w bên dưới statusRecorder.
// Thiếu method này, AccessLog bọc quanh một handler cần hijack (vd: server
// Engine.IO/Socket.IO viết tay ở một sub-project sau) sẽ âm thầm mất khả
// năng đó — lỗi kinh điển của Go middleware, chỉ lộ ra khi có handler cần
// hijack. ĐỪNG xoá vì "không ai gọi" — stdlib gọi nó phản chiếu qua
// interface, không qua lời gọi trực tiếp trong code này.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// AccessLog thay LoggingInterceptor: 4xx → warn, 5xx → error, còn lại → info.
// Attr mirror (spec SP1 §7.1) tách log của bản mirror khỏi traffic thật; log
// KHÔNG bị tắt cho request mirror (spec §4.4).
//
// Cài httpx.WithErrSlot vào ctx trước next: handler trả 5xx qua httpx.Fail
// thì lỗi gốc nằm trong slot, và log có thêm attr error (spec SP1 §11.4) —
// response vẫn chỉ có "Internal server error".
func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := clock.NowUTC()
			sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			r = r.WithContext(httpx.WithErrSlot(r.Context()))
			next.ServeHTTP(sr, r)

			attrs := []any{
				slog.String("method", r.Method),
				slog.String("url", r.URL.RequestURI()),
				slog.Int("status", sr.status),
				slog.Int64("durationMs", time.Since(start).Milliseconds()),
				slog.Bool("mirror", mirror.Is(r.Context())),
			}
			if err := httpx.ErrFrom(r.Context()); sr.status >= 500 && err != nil {
				attrs = append(attrs, slog.String("error", err.Error()))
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
