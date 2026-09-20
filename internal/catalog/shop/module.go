// internal/catalog/shop/module.go
package shop

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres. Module tự dựng catalogdb.Queries từ nó, vì cmd/api
	// KHÔNG import được internal/catalog/internal/catalogdb (luật internal/
	// của compiler, spec SP1 §9.2).
	DB     *pgxpool.Pool
	Guards guard.Set
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	return &Module{h: newHandler(newService(catalogdb.New(d.DB))), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): shops/{id} là @Public() bên Nest
// ⇒ Public() (DecodePathParams rồi chỉ RateLimit theo IP).
//
// Nest khai @Get('me') trước @Get(':id') (shop.controller.ts:24,107); Go chưa
// có route "me" (SP3), nên ở đây {id} nhận cả "me" — proxy giữ GET
// /api/v1/shops/me (mọi hoa/thường) ở Nest bằng rule nest (spec §11.3).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/shops/{id}", m.h.getPublic)
}
