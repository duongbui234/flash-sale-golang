package cart

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx.
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	Audit  *audit.Bo
	// Now: đồng hồ của Prisma @default(now())/@updatedAt. nil ⇒ clock.NowUTC.
	Now func() time.Time
	// Env: NODE_ENV — hạn transaction kiểu Prisma.
	Env    string
	Logger *slog.Logger
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	if d.Audit == nil {
		panic("cart: Deps.Audit nil")
	}
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	s := &service{pool: d.DB, q: tradingdb.New(d.DB), au: d.Audit, now: now, han: pg.HanTxTheoEnv(d.Env), log: log}
	return &Module{h: &handler{svc: s}, guards: d.Guards}
}

// Mount gắn 7 route dưới /api/v1 (cart.controller.ts): mỗi route JwtAuthGuard
// + PoliciesGuard, rate limit mặc định. Mọi route bọc KhongHuyCtx — cả hai GET
// vì getOrCreateCart có thể INSERT.
func (m *Module) Mount(r chi.Router) {
	voi := func(p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	voi(authz.CartRead).Get("/cart", m.h.xem)
	voi(authz.CartRead).Get("/cart/validation", m.h.kiem)
	voi(authz.CartCreate).Post("/cart/items", m.h.them)
	voi(authz.CartUpdate).Patch("/cart/items/{id}", m.h.sua)
	voi(authz.CartUpdate).Patch("/cart/items/{id}/select", m.h.chon)
	voi(authz.CartDelete).Delete("/cart/items/{id}", m.h.xoaDong)
	voi(authz.CartDelete).Delete("/cart", m.h.xoaHet)
}
