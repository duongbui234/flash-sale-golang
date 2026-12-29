// internal/catalog/productview/module.go
package productview

import (
	"log/slog"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	Logger *slog.Logger // nil ⇒ slog.Default()
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Module{h: &handler{svc: &dungLai{pool: d.DB, log: log}}, guards: d.Guards}
}

// Mount gắn hai route của ProductViewAdminController (chỉ PoliciesGuard cục bộ,
// product-view:rebuild). KhongHuyCtx: Nest chạy tới cùng dù khách bỏ đi.
func (m *Module) Mount(r chi.Router) {
	ghi := r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.Perm(authz.ProductViewRebuild)))
	ghi.Post("/admin/product-view/{id}/rebuild", m.h.dungLaiMot)
	ghi.Post("/admin/product-view/_rebuild-all", m.h.dungLaiTatCa)
}
