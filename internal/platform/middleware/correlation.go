package middleware

import (
	"context"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/google/uuid"
)

type ctxKey int

const correlationKey ctxKey = iota

// CorrelationID thay CorrelationIdMiddleware + AsyncLocalStorage của NestJS.
// Go dùng context.Context thay cho AsyncLocalStorage — giá trị đi theo request
// qua mọi biên goroutine miễn là ctx được truyền xuống.
func CorrelationID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// correlation-id.middleware.ts:10-13 (spec SP2 §14, §18 mục 8):
		// `req.headers['x-correlation-id'] || req-<uuid>`. Node đọc latin1 và
		// nối nhiều dòng bằng ", ", nên id là chuỗi UTF-8 đã giải latin1 một
		// lần (hai dòng rỗng ⇒ ", ", truthy ⇒ dùng làm id). Echo ghi UTF-8.
		// Người dùng context (audit.NguonTu) lấy thẳng, không giải lần hai.
		id, co := httpx.HeaderNode(r, "X-Correlation-ID")
		if !co || id == "" {
			id = "req-" + uuid.NewString()
		}
		w.Header().Set("X-Correlation-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), correlationKey, id)))
	})
}

func CorrelationIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(correlationKey).(string)
	return id
}
