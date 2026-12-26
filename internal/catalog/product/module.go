// internal/catalog/product/module.go
package product

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/uuidv7"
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

	// Lát 3e (route ghi). Now: đồng hồ của created_at/updated_at/deleted_at
	// và outbox (Prisma điền phía client); nil ⇒ clock.NowUTC. Env chọn hạn
	// transaction (pg.HanTxTheoEnv); Logger nhận cảnh báo hạn tx. SinhV7 là
	// uuidv7() của product.service (id sản phẩm); nil ⇒ uuidv7.Moi(Now, nil).
	Now    func() time.Time
	Env    string
	Logger *slog.Logger
	SinhV7 *uuidv7.Sinh
}

type Module struct {
	h      *handler
	hg     *handlerGhi
	ht     *handlerTimSku
	guards guard.Set
}

// New dựng handler với hạn truy vấn động pg.TimeoutTruyVanDong cho listing
// (spec SP1 §12.2, S30): handler không import được internal/platform/pg
// (L5-handler).
func New(d Deps) *Module {
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	v7 := d.SinhV7
	if v7 == nil {
		v7 = uuidv7.Moi(now, nil)
	}
	q := catalogdb.New(d.DB)
	return &Module{
		h:      newHandler(newService(d.Views, q), pg.TimeoutTruyVanDong),
		hg:     &handlerGhi{svc: &ghi{pool: d.DB, q: q, now: now, han: pg.HanTxTheoEnv(d.Env), log: log, v7: v7}},
		ht:     &handlerTimSku{svc: &timSku{q: q}, han: pg.TimeoutTruyVanDong},
		guards: d.Guards,
	}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): findAll và findOne của Nest KHÔNG
// có @Public() (product.controller.ts:57-74, 86-114) nên đi qua JwtAuthGuard
// rồi RateLimitGuard toàn cục ⇒ Protected(): DecodePathParams, authn, rồi
// RateLimit theo userId — guard chạy TRƯỚC pipe, nên listing thiếu token mà
// query sai vẫn là 401.
//
// /products (listing) không có segment sau products; {idOrSlug} nhận mọi
// segment đơn, nên skus/search (hai segment, SP5 lát 1) không đụng nó. "/" cuối và
// HEAD đi theo RoutePath và GetHead của buildMux.
//
// Lát 3e, bảy route ghi: guard toàn cục (JWT, RateLimit, CSRF) rồi guard cục
// bộ theo thứ tự @UseGuards: JwtAuthGuard (JWTLai), RequireRecentAuthGuard,
// PoliciesGuard, OwnershipGuard (trừ POST /products). Thân qua ValidationPipe
// trong handler, sau mọi guard.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Protected()).Get("/products", m.h.list)
	r.With(m.guards.Protected()).Get("/products/{idOrSlug}", m.h.detail)
	r.With(m.guards.ProtectedCSRF(guard.JWTLai())).Get("/products/skus/search", m.ht.tim)

	g := m.guards
	cuc := func(p authz.Permission, chu bool) func(http.Handler) http.Handler {
		buoc := []guard.Buoc{guard.JWTLai(), guard.RecentAuth(), guard.Perm(p)}
		if chu {
			buoc = append(buoc, guard.Ownership(authz.TaiNguyenSanPham))
		}
		return g.ProtectedCSRF(buoc...)
	}
	r.With(guard.KhongHuyCtx, cuc(authz.ProductCreate, false)).Post("/products", m.hg.tao)
	r.With(guard.KhongHuyCtx, cuc(authz.ProductUpdate, true)).Patch("/products/{id}", m.hg.sua)
	r.With(guard.KhongHuyCtx, cuc(authz.ProductDelete, true)).Delete("/products/{id}", m.hg.xoa)
	r.With(guard.KhongHuyCtx, cuc(authz.ProductUpdate, true)).Patch("/products/{id}/restore", m.hg.khoiPhuc)
	r.With(guard.KhongHuyCtx, cuc(authz.ProductUpdate, true)).Patch("/products/{id}/skus/{skuId}", m.hg.suaSku)
	r.With(guard.KhongHuyCtx, cuc(authz.ProductManageSub, true)).Post("/products/{id}/attributes", m.hg.themThuocTinh)
	r.With(guard.KhongHuyCtx, cuc(authz.ProductManageSub, true)).Post("/products/{id}/skus", m.hg.themSku)
}
