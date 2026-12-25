package order

import (
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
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
	// Chuyen (đủ DB và Audit) và Idem: bốn route thao tác.
	Chuyen *Chuyen
	Idem   *idempotency.Service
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
	s := &service{q: tradingdb.New(d.DB), dong: &storeDong{db: d.DB}, rdb: d.Redis, now: now, loc: loc, chuyen: d.Chuyen}
	return &Module{h: &handler{svc: s, tt: s, idem: d.Idem}, guards: d.Guards}
}

// Mount gắn 4 route đọc và 4 thao tác của order.controller.ts: JwtAuthGuard +
// PoliciesGuard, rate limit mặc định.
func (m *Module) Mount(r chi.Router) {
	doc := r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.OrderRead)))
	doc.Get("/orders", m.h.danhSach)
	doc.Get("/orders/seller/stats", m.h.thongKe)
	doc.Get("/orders/{id}", m.h.chiTiet)
	doc.Get("/orders/{id}/timeline", m.h.dongThoiGian)

	ghi := r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.OrderUpdate)))
	ghi.Post("/orders/{id}/cancel", m.h.huy)
	ghi.Patch("/orders/{id}/confirm", m.h.xacNhan)
	ghi.Patch("/orders/{id}/ship", m.h.giao)
	ghi.Post("/orders/{id}/confirm-delivered", m.h.daNhan)
}
