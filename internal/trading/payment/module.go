package payment

import (
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Deps nằm ở module.go vì mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	// Env: NODE_ENV — cổng MOCK chỉ hiện ngoài production.
	Env string
	// Loc là múi giờ của process Nest: `new Date(fromDate)` không offset đọc
	// theo giờ địa phương. nil ⇒ time.Local.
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
	s := &service{q: tradingdb.New(d.DB), dong: &storeDong{db: d.DB}, loc: loc}
	return &Module{h: &handler{svc: s, cong: congTheoEnv(d.Env)}, guards: d.Guards}
}

// Mount gắn 5 route đọc của payment.controller.ts, admin/refund.controller.ts
// (@Controller('admin/payments')) và vnpay-webhook.controller.ts. Ngưỡng
// @RateLimit theo từng route.
func (m *Module) Mount(r chi.Router) {
	doc := r.With(m.guards.ProtectedCSRFRL(60, time.Minute, guard.JWTLai(), guard.Perm(authz.PaymentRead)))
	doc.Get("/payments/providers", m.h.cacCong)
	doc.Get("/payments/{id}", m.h.chiTiet)

	r.With(m.guards.ProtectedCSRFRL(30, time.Minute, guard.JWTLai(), guard.Perm(authz.PaymentReadAll))).
		Get("/admin/payments", m.h.danhSachAdmin)
	r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.PaymentReadAll))).
		Get("/admin/payments/{id}/transactions", m.h.giaoDich)

	r.With(m.guards.PublicRL(30, time.Second)).Get("/webhooks/vnpay/return", m.h.vnpayReturn)
}
