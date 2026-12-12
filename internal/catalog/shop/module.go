// internal/catalog/shop/module.go
package shop

import (
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres. Module tự dựng catalogdb.Queries từ nó, vì cmd/api
	// KHÔNG import được internal/catalog/internal/catalogdb (luật internal/
	// của compiler, spec SP1 §9.2).
	DB     *pgxpool.Pool
	Guards guard.Set
	// Audit: bộ ghi audit dùng chung của app (route seller/admin, lát 3c).
	Audit *audit.Bo
	// Now: đồng hồ của Prisma @updatedAt. nil ⇒ clock.NowUTC.
	Now func() time.Time
	// Kho: MinioService dùng chung (route logo, lát 3d.2). nil ⇒ panic.
	Kho *storage.Service
}

type Module struct {
	h      *handler
	hg     *handlerGhi
	guards guard.Set
}

func New(d Deps) *Module {
	if d.Audit == nil {
		panic("shop: Deps.Audit nil")
	}
	if d.Kho == nil {
		panic("shop: Deps.Kho nil")
	}
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	q := catalogdb.New(d.DB)
	g := &ghi{q: q, au: d.Audit, now: now, kho: d.Kho}
	return &Module{
		h:      newHandler(newService(q)),
		hg:     &handlerGhi{svc: g, logo: g},
		guards: d.Guards,
	}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): shops/{id} là @Public() bên Nest
// ⇒ Public() (DecodePathParams rồi chỉ RateLimit theo IP).
//
// Route seller/admin (SP3 lát 3c): @UseGuards(JwtAuthGuard, PoliciesGuard) +
// @RequirePermissions ⇒ ProtectedCSRF(JWTLai, Perm); route ghi bọc
// KhongHuyCtx. "me" và "admin/…" là đường tĩnh: chi ưu tiên chúng hơn {id}
// như Nest khai @Get('me') trước @Get(':id'). Hai route logo (lát 3d.2)
// cũng cần shop:update.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/shops/{id}", m.h.getPublic)

	doc := func(p authz.Permission) chi.Router {
		return r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	ghi := func(p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	doc(authz.ShopRead).Get("/shops/me", m.hg.me)
	ghi(authz.ShopUpdate).Patch("/shops/me", m.hg.suaMe)
	ghi(authz.ShopUpdate).Patch("/shops/me/status", m.hg.trangThaiMe)
	ghi(authz.ShopUpdate).Post("/shops/me/logo/upload-url", m.hg.logoURL)
	ghi(authz.ShopUpdate).Patch("/shops/me/logo/confirm", m.hg.logoXacNhan)
	doc(authz.ShopDelete).Get("/shops/admin/list", m.hg.listAdmin)
	ghi(authz.ShopDelete).Patch("/shops/admin/{id}/ban", m.hg.ban)
	ghi(authz.ShopDelete).Patch("/shops/admin/{id}/unban", m.hg.unban)
}
