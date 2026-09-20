// internal/catalog/product/module.go
package product

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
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
	// Views đọc catalog.product_view (bảng của catalog/productview, S23).
	// cmd/api/wire_catalog.go dựng MỘT Reader rồi truyền vào đây.
	Views *productview.Reader
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	return &Module{h: newHandler(newService(d.Views, catalogdb.New(d.DB))), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): findOne của Nest KHÔNG có
// @Public() (product.controller.ts:86-114) nên đi qua JwtAuthGuard rồi
// RateLimitGuard toàn cục ⇒ Protected(): DecodePathParams, authn, rồi
// RateLimit theo userId. Đây là route Protected() đầu tiên của Go.
//
// {idOrSlug} nhận mọi segment đơn. Nest khai @Get('skus/search') trước
// @Get(':idOrSlug'), nhưng đó là route HAI segment nên không đụng; router Go
// chưa có nó (404). GET /products (listing, lát 1c), POST/PATCH/DELETE (SP3)
// chưa có ở Go.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Protected()).Get("/products/{idOrSlug}", m.h.detail)
}
