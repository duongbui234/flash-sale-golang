// internal/iam/sellerapp/module.go
package sellerapp

import (
	"errors"
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("sellerapp: thiếu user sau guard JWT")

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx.
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	Audit  *audit.Bo
	// Now: đồng hồ của Prisma @default(now())/@updatedAt và new Date(). nil ⇒
	// clock.NowUTC.
	Now func() time.Time
	// Env: NODE_ENV — hạn transaction kiểu Prisma của approve.
	Env    string
	Logger *slog.Logger
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	if d.Audit == nil {
		panic("sellerapp: Deps.Audit nil")
	}
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	s := &service{pool: d.DB, q: iamdb.New(d.DB), au: d.Audit, now: now, han: pg.HanTxTheoEnv(d.Env), log: log}
	return &Module{h: &handler{svc: s}, guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1
// (seller-application.controller.ts). apply, me: chỉ @UseGuards(JwtAuthGuard)
// ⇒ JWT lượt hai, không Perm. pending, approve, reject: + PoliciesGuard và
// @RequirePermissions. Route ghi bọc KhongHuyCtx (client ngắt không huỷ
// transaction đã mở). CSRF bỏ qua GET nên GET dùng cùng chuỗi.
func (m *Module) Mount(r chi.Router) {
	jwt := m.guards.ProtectedCSRF(guard.JWTLai())
	r.With(guard.KhongHuyCtx, jwt).Post("/seller-application/apply", m.h.apply)
	r.With(jwt).Get("/seller-application/me", m.h.mine)
	r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.SellerApplicationRead))).
		Get("/seller-application/pending", m.h.pending)
	sua := r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.SellerApplicationUpdate)))
	sua.Patch("/seller-application/{id}/approve", m.h.approve)
	sua.Patch("/seller-application/{id}/reject", m.h.reject)
}
