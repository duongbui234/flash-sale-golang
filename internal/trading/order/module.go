package order

import (
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Deps nằm ở module.go vì mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	DB *pgxpool.Pool
	// Redis: cache stats:seller:<userId>, CHUNG với Nest.
	Redis  *goredis.Client
	Guards guard.Set
	// Now: `Date.now()` của mốc 7 ngày. nil ⇒ clock.NowUTC.
	Now func() time.Time
	// Loc là múi giờ của process Nest: `new Date(cursor.createdAt)` không
	// offset đọc theo giờ địa phương. nil ⇒ time.Local.
	Loc *time.Location
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	loc := d.Loc
	if loc == nil {
		loc = time.Local
	}
	s := &service{q: tradingdb.New(d.DB), dong: &storeDong{db: d.DB}, rdb: d.Redis, now: now, loc: loc}
	return &Module{h: &handler{svc: s}, guards: d.Guards}
}

// Mount gắn 4 route đọc của order.controller.ts: JwtAuthGuard + PoliciesGuard,
// rate limit mặc định. 6 route ghi còn ở Nest (lát 4).
func (m *Module) Mount(r chi.Router) {
	doc := r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.OrderRead)))
	doc.Get("/orders", m.h.danhSach)
	doc.Get("/orders/seller/stats", m.h.thongKe)
	doc.Get("/orders/{id}", m.h.chiTiet)
	doc.Get("/orders/{id}/timeline", m.h.dongThoiGian)
}
