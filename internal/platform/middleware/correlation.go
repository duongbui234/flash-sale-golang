package middleware

import (
	"context"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/google/uuid"
)

// CorrelationID thay CorrelationIdMiddleware + AsyncLocalStorage của NestJS.
// Go dùng context.Context thay cho AsyncLocalStorage — giá trị đi theo request
// qua mọi biên goroutine miễn là ctx được truyền xuống.
func CorrelationID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// correlation-id.middleware.ts:10-13 (spec SP2 §14, §18 mục 8):
		// `req.headers['x-correlation-id'] || req-<uuid>`. Node đọc latin1 và
		// nối nhiều dòng bằng ", ", nên id là chuỗi UTF-8 đã giải latin1 một
		// lần (hai dòng rỗng ⇒ ", ", truthy ⇒ dùng làm id). Context giữ UTF-8
		// (audit.NguonTu lấy thẳng, không giải lần hai). Echo mã hoá latin1
		// ngược lại (E9 ⇒ E9): Express 5.2.1 res.send ghi header theo latin1,
		// đo trên NestFactory offline bằng scripts/probe/p-cid-echo.mjs.
		id, co := httpx.HeaderNode(r, "X-Correlation-ID")
		if !co || id == "" {
			id = "req-" + uuid.NewString()
		}
		w.Header().Set("X-Correlation-ID", httpx.MaHoaHeaderNode(id))
		next.ServeHTTP(w, r.WithContext(httpx.VoiCorrelationID(r.Context(), id)))
	})
}

// CorrelationIDFrom là httpx.CorrelationID (khoá ctx nằm ở httpx để thân lỗi
// đọc được correlationId mà không import middleware).
func CorrelationIDFrom(ctx context.Context) string { return httpx.CorrelationID(ctx) }
