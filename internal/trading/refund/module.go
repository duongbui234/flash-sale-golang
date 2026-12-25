package refund

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Deps nằm ở module.go vì mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	s := &service{q: tradingdb.New(d.DB), dong: &storeDong{db: d.DB}}
	return &Module{h: &handler{svc: s}, guards: d.Guards}
}

// Mount gắn 4 route đọc của refund.controller.ts và refund-admin.controller.ts:
// JwtAuthGuard + PoliciesGuard, rate limit mặc định.
func (m *Module) Mount(r chi.Router) {
	voi := func(p authz.Permission) chi.Router {
		return r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	voi(authz.OrderRead).Get("/refund-requests/me", m.h.cuaToi)
	voi(authz.OrderRead).Get("/refund-requests/{id}", m.h.mot)
	voi(authz.RefundManage).Get("/admin/refund-requests", m.h.admin)
	voi(authz.RefundManage).Get("/admin/refund-requests/{id}", m.h.adminMot)
}
