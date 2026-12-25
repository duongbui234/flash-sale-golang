package payment

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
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
	// Chuyen đổi trạng thái đơn khi IPN chốt payment.
	Chuyen *order.Chuyen
	// Cấu hình ba cổng; vắng thì IPN của cổng đó lỗi lúc gọi, như Nest.
	VNPay provider.VNPay
	MoMo  provider.MoMo
	Mock  provider.Mock
	// Now nil ⇒ clock.NowUTC; Logger nil ⇒ slog.Default().
	Now    func() time.Time
	Logger *slog.Logger
	// Metric nhận payment_late_success_total; nil ⇒ không phát.
	Metric prometheus.Registerer
}

type Module struct {
	h      *handler
	guards guard.Set
	env    string
}

func New(d Deps) *Module {
	loc := d.Loc
	if loc == nil {
		loc = time.Local
	}
	s := &service{q: tradingdb.New(d.DB), dong: &storeDong{db: d.DB}, loc: loc}
	now, log := d.Now, d.Logger
	if now == nil {
		now = clock.NowUTC
	}
	if log == nil {
		log = slog.Default()
	}
	wh := &webhook{pool: d.DB, q: s.q, chuyen: d.Chuyen, now: now, log: log, muon: metricMuon(d.Metric),
		cong: map[string]provider.Cong{"VNPAY": d.VNPay, "MOMO": d.MoMo, "MOCK": d.Mock},
		han:  pg.HanTx{Cho: pg.HanTxTheoEnv(d.Env).Cho, Tong: hanTxWebhook}}
	return &Module{h: &handler{svc: s, wh: wh, cong: congTheoEnv(d.Env), log: log}, guards: d.Guards, env: d.Env}
}

// Mount gắn ba route IPN và 5 route đọc của payment.controller.ts, admin/refund.controller.ts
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
	m.mountWebhook(r)
}

// mountWebhook gắn ba route IPN (@Public, @CsrfExempt; payment.module.ts:50:
// route mock chỉ có ngoài production). Cổng ngắt kết nối giữa chừng thì việc
// ghi vẫn chạy trọn.
func (m *Module) mountWebhook(r chi.Router) {
	r = r.With(guard.KhongHuyCtx)
	r.With(m.guards.PublicRL(100, time.Second)).Get("/webhooks/vnpay/ipn", m.h.vnpayIPN)
	r.With(m.guards.PublicRL(100, time.Second)).Post("/webhooks/momo/ipn", m.h.momoIPN)
	if m.env != envProduction {
		r.With(m.guards.Public()).Post("/webhooks/mock/ipn", m.h.mockIPN)
	}
}
