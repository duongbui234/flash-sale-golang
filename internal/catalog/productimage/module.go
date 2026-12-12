// internal/catalog/productimage/module.go
package productimage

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
	// Now: đồng hồ của created_at/updated_at (Prisma điền phía client). nil ⇒
	// clock.NowUTC.
	Now func() time.Time
	// Env chọn hạn transaction (pg.HanTxTheoEnv); Logger nhận cảnh báo hạn tx.
	Env    string
	Logger *slog.Logger
}

type Module struct {
	h      *handler
	hg     *handlerGhi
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
	q := catalogdb.New(d.DB)
	return &Module{
		h:      newHandler(newService(q)),
		hg:     &handlerGhi{svc: &ghi{pool: d.DB, q: q, now: now, han: pg.HanTxTheoEnv(d.Env), log: log}},
		guards: d.Guards,
	}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// GET images là @Public() bên Nest (product-image.controller.ts:29-30) ⇒
// Public(). POST/PATCH/DELETE (SP3 lát 3d.1): JWT toàn cục + PoliciesGuard
// product:image:manage (controller.ts:39-75); chủ sở hữu do service tự kiểm.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/products/{productId}/images", m.h.list)
	ghi := r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.Perm(authz.ProductImageManage)))
	ghi.Post("/products/{productId}/images", m.hg.tao)
	ghi.Patch("/products/{productId}/images/{imageId}/main", m.hg.datMain)
	ghi.Delete("/products/{productId}/images/{imageId}", m.hg.xoa)
}
