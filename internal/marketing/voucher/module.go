// internal/marketing/voucher/module.go
package voucher

import (
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/internal/marketingdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// Deps nằm ở module.go vì mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	// Now là đồng hồ của Prisma `new Date()` / @default(now()) / @updatedAt.
	Now func() time.Time
	// Loc là múi giờ của process Nest — `new Date("2026-12-01T00:00")` (không
	// offset) đọc theo giờ địa phương. nil ⇒ time.Local.
	Loc *time.Location
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	loc := d.Loc
	if loc == nil {
		loc = time.Local
	}
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	svc := &service{db: d.DB, q: marketingdb.New(d.DB), dong: &storeDong{db: d.DB}, now: now, loc: loc}
	return &Module{h: &handler{svc: svc}, guards: d.Guards}
}

// Mount gắn 15 route. Route không @UseGuards (GET /vouchers, /vouchers/:code,
// /shops/:shopId/vouchers) chỉ có JwtAuthGuard toàn cục ⇒ Protected(); route
// có @UseGuards(JwtAuthGuard, PoliciesGuard) ⇒ ProtectedCSRF(JWTLai, Perm).
// /shops/{id}/vouchers dùng {id} vì chi buộc cùng tên param với /shops/{id}.
func (m *Module) Mount(r chi.Router) {
	doc := func(p authz.Permission) chi.Router {
		return r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	ghi := func(p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	r.With(m.guards.Protected()).Get("/vouchers", m.h.list)
	doc(authz.VoucherRead).Get("/vouchers/my", m.h.my)
	r.With(m.guards.Protected()).Get("/vouchers/{code}", m.h.getOne)
	ghi(authz.VoucherClaim).Post("/vouchers/claim", m.h.claim)
	r.With(m.guards.Protected()).Get("/shops/{id}/vouchers", m.h.listForShop)

	ghi(authz.VoucherCreateShop).Post("/dashboard/vouchers", m.h.sellerCreate)
	doc(authz.VoucherRead).Get("/dashboard/vouchers", m.h.sellerList)
	ghi(authz.VoucherManageShop).Patch("/dashboard/vouchers/{id}", m.h.sellerUpdate)
	ghi(authz.VoucherManageShop).Delete("/dashboard/vouchers/{id}", m.h.sellerDelete)
	doc(authz.VoucherManageShop).Get("/dashboard/vouchers/{id}/stats", m.h.sellerStats)

	ghi(authz.VoucherCreatePlatform).Post("/admin/vouchers", m.h.adminCreate)
	doc(authz.VoucherManagePlatform).Get("/admin/vouchers", m.h.adminList)
	ghi(authz.VoucherManagePlatform).Patch("/admin/vouchers/{id}", m.h.adminUpdate)
	ghi(authz.VoucherManagePlatform).Delete("/admin/vouchers/{id}", m.h.adminDelete)
	doc(authz.VoucherAudit).Get("/admin/vouchers/{id}/audit", m.h.adminAudit)
}
