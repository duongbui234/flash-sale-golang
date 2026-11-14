// internal/catalog/category/module.go
package category

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres. Module tự dựng catalogdb.Queries từ nó, vì cmd/api
	// KHÔNG import được internal/catalog/internal/catalogdb (luật internal/
	// của compiler, spec SP1 §9.2).
	DB     *pgxpool.Pool
	Guards guard.Set
	// Now: đồng hồ của Prisma @default(now())/@updatedAt (spec SP2 A34). nil ⇒
	// clock.NowUTC.
	Now func() time.Time
	// Env: NODE_ENV — hạn transaction kiểu Prisma (pg.HanTxTheoEnv, ID-035).
	Env string
	// Logger nhận warn ROLLBACK lỗi; nil ⇒ slog.Default().
	Logger *slog.Logger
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
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	s := newService(catalogdb.New(d.DB))
	s.ghi = &cauHinhGhi{pool: d.DB, now: now, han: pg.HanTxTheoEnv(d.Env), log: log}
	return &Module{h: newHandler(s), guards: d.Guards}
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

	// Ghi (SP3 lát 3a, spec SP3 §3.2): @UseGuards(JwtAuthGuard, PoliciesGuard)
	// + @RequirePermissions, không @Public, không @CsrfExempt, không
	// @RateLimit (category.controller.ts:43-81): JWT → RateLimit mặc định theo
	// uid → CSRF → JWT lượt hai → Perm, như anonymize. KhongHuyCtx ngoài chuỗi
	// guard: client ngắt không huỷ transaction đã mở (A37).
	ghi := func(p authz.Permission) func(chi.Router) chi.Router {
		return func(r chi.Router) chi.Router {
			return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
		}
	}
	ghi(authz.CategoryCreate)(r).Post("/categories", m.h.create)
	ghi(authz.CategoryUpdate)(r).Patch("/categories/{id}", m.h.update)
	ghi(authz.CategoryUpdate)(r).Patch("/categories/{id}/move", m.h.move)
	ghi(authz.CategoryDelete)(r).Delete("/categories/{id}", m.h.remove)
}
