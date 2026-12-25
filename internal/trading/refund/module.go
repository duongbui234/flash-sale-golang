package refund

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment"
)

// Deps nằm ở module.go vì mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	// Env là NODE_ENV, quyết hạn transaction.
	Env string
	// Hoan hoàn tiền ở cổng khi duyệt yêu cầu.
	Hoan *payment.HoanTien
	// Idem là IdempotencyService dùng chung (PATCH …/approve).
	Idem *idempotency.Service
	// Audit nil ⇒ không ghi audit.
	Audit *audit.Bo
	// Now nil ⇒ clock.NowUTC; Logger nil ⇒ slog.Default().
	Now    func() time.Time
	Logger *slog.Logger
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	q := tradingdb.New(d.DB)
	g := &ghi{pool: d.DB, q: q, hoan: d.Hoan, au: d.Audit, han: pg.HanTxTheoEnv(d.Env), now: d.Now, log: d.Logger}
	if g.now == nil {
		g.now = clock.NowUTC
	}
	if g.log == nil {
		g.log = slog.Default()
	}
	return &Module{h: &handler{svc: &service{q: q, dong: &storeDong{db: d.DB}}, ghi: g, idem: d.Idem}, guards: d.Guards}
}

// Mount gắn route của refund.controller.ts và refund-admin.controller.ts. Rate limit
// mặc định trừ route duyệt.
func (m *Module) Mount(r chi.Router) {
	voi := func(p authz.Permission) chi.Router {
		return r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	voi(authz.OrderRead).Get("/refund-requests/me", m.h.cuaToi)
	voi(authz.OrderRead).Get("/refund-requests/{id}", m.h.mot)
	voi(authz.RefundManage).Get("/admin/refund-requests", m.h.admin)
	voi(authz.RefundManage).Get("/admin/refund-requests/{id}", m.h.adminMot)

	// Client ngắt giữa chừng thì việc ghi (và lượt gọi cổng) vẫn chạy trọn.
	sua := func(p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p), guard.RecentAuth()))
	}
	sua(authz.OrderUpdate).Post("/orders/{id}/refund-request", m.h.tao)
	sua(authz.OrderUpdate).Patch("/refund-requests/{id}/cancel", m.h.huy)
	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFRL(5, time.Minute, guard.JWTLai(), guard.Perm(authz.RefundManage), guard.RecentAuth())).
		Patch("/admin/refund-requests/{id}/approve", m.h.duyet)
	sua(authz.RefundManage).Patch("/admin/refund-requests/{id}/reject", m.h.tuChoi)
}
