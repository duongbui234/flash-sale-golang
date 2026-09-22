// internal/catalog/review/module.go
package review

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres; storeDong (store_dynamic.go) chạy SQL động trên nó.
	// Module không dùng sqlc: câu của route có hình dạng đổi theo query.
	DB     *pgxpool.Pool
	Guards guard.Set
}

type Module struct {
	h      *handler
	guards guard.Set
}

// New dựng handler với hạn truy vấn động pg.TimeoutTruyVanDong (spec SP1
// §12.2, S30): handler không import được internal/platform/pg (L5-handler).
func New(d Deps) *Module {
	return &Module{h: newHandler(newService(newStoreDong(d.DB)), pg.TimeoutTruyVanDong), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): listByProduct là @Public()
// (review.controller.ts:114-127, ProductReviewListController) ⇒ Public():
// DecodePathParams rồi RateLimit theo IP — guard chạy TRƯỚC pipe của Nest, nên
// request 400 vẫn ghi key rate limit. Các route ghi của review (POST, PATCH,
// DELETE dưới /reviews, /seller/reviews, /admin/reviews) thuộc SP3.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/products/{productId}/reviews", m.h.list)
}
