package checkout

import (
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Deps nằm ở module.go vì mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	Now    func() time.Time // `new Date()` của Nest; nil ⇒ clock.NowUTC
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	s := &service{pool: d.DB, q: tradingdb.New(d.DB), gg: voucher.NewGiamGia(d.Now)}
	return &Module{h: &handler{svc: s}, guards: d.Guards}
}

// Mount gắn route của checkout.controller.ts. preview-discount: JwtAuthGuard +
// PoliciesGuard(cart:read), rate limit mặc định; không ghi gì.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.CartRead))).
		Post("/checkout/preview-discount", m.h.xemTruoc)
}
