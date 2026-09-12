package log

import (
	"context"
	"log/slog"
	"os"

	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
)

// correlationHandler gắn correlationId vào MỌI log record, thay cho
// AsyncLocalStorage + Winston format của NestJS.
type correlationHandler struct{ slog.Handler }

func (h correlationHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := middleware.CorrelationIDFrom(ctx); id != "" {
		r.AddAttrs(slog.String("correlationId", id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h correlationHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return correlationHandler{h.Handler.WithAttrs(a)}
}
func (h correlationHandler) WithGroup(name string) slog.Handler {
	return correlationHandler{h.Handler.WithGroup(name)}
}

// New trả logger JSON có cấu trúc, khớp định dạng Winston đang ship lên ELK.
func New(env string) *slog.Logger {
	level := slog.LevelInfo
	if env == "development" {
		level = slog.LevelDebug
	}
	base := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(correlationHandler{base})
}
