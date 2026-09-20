// internal/catalog/category/module.go
package category

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres. Module tự dựng catalogdb.Queries từ nó, vì cmd/api
	// KHÔNG import được internal/catalog/internal/catalogdb (luật internal/
	// của compiler, spec SP1 §9.2).
	DB     *pgxpool.Pool
	Guards guard.Set
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	return &Module{h: newHandler(newService(catalogdb.New(d.DB))), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): tree, descendants và breadcrumb
// là @Public() bên Nest ⇒ Public() (DecodePathParams rồi chỉ RateLimit theo
// IP).
//
// "tree" khai trước "{id}/descendants" và "{id}/breadcrumb" như Nest
// (category.controller.ts:19, 27, 35); chi vẫn backtrack /categories/tree/
// breadcrumb (và …/descendants) sang {id}="tree" — khớp Nest, cả hai trả 500
// (spec §11.A).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/categories/tree", m.h.tree)
	r.With(m.guards.Public()).Get("/categories/{id}/descendants", m.h.descendants)
	r.With(m.guards.Public()).Get("/categories/{id}/breadcrumb", m.h.breadcrumb)
}
