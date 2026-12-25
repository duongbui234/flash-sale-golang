package payment

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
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
	// Cấu hình ba cổng; vắng thì cổng đó lỗi lúc gọi, như Nest.
	VNPay provider.VNPay
	MoMo  provider.MoMo
	Mock  provider.Mock
	// MockTre, MockTyLeHong: IPN mock tự gửi sau bao lâu, hỏng với xác suất nào.
	MockTre      time.Duration
	MockTyLeHong float64
	// HanThanhToan là PAYMENT_TIMEOUT_MINUTES.
	HanThanhToan time.Duration
	// Idem là IdempotencyService dùng chung (POST /payments).
	Idem *idempotency.Service
	// Voucher trả lượt mã khi một payment đã hoàn đủ.
	Voucher *voucher.GiamGia
	// Audit nil ⇒ hoàn tiền không ghi audit.
	Audit *audit.Bo
	// Now nil ⇒ clock.NowUTC; Logger nil ⇒ slog.Default().
	Now    func() time.Time
	Logger *slog.Logger
	// Metric nhận payment_late_success_total, refund_unknown_outcome_total; nil ⇒ không phát.
	Metric prometheus.Registerer
}

type Module struct {
	h      *handler
	hoan   *HoanTien
	tuDong *mockTuDong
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
	hanMacDinh := pg.HanTxTheoEnv(d.Env)
	wh := &webhook{pool: d.DB, q: s.q, chuyen: d.Chuyen, now: now, log: log, muon: metricMuon(d.Metric),
		cong: map[string]provider.Cong{"VNPAY": d.VNPay, "MOMO": d.MoMo, congMock: d.Mock},
		han:  pg.HanTx{Cho: hanMacDinh.Cho, Tong: hanTxWebhook}}
	tuDong := &mockTuDong{wh: wh, cong: d.Mock, tre: d.MockTre, tyLeHong: d.MockTyLeHong, ngauNhien: rand.Float64, now: now, log: log,
		hen: map[uuid.UUID]*time.Timer{}}
	tao := &taoPayment{pool: d.DB, q: s.q, cong: map[string]provider.CongTao{"VNPAY": d.VNPay, "MOMO": d.MoMo}, tenCac: []string{"VNPAY", "MOMO"},
		tuDong: tuDong, env: d.Env, hanTra: d.HanThanhToan, han: hanMacDinh, now: now, log: log}
	hoan := &HoanTien{pool: d.DB, q: s.q, cong: map[string]provider.CongHoan{"VNPAY": d.VNPay, "MOMO": d.MoMo}, chuyen: d.Chuyen, voucher: d.Voucher,
		au: d.Audit, han: pg.HanTx{Cho: hanMacDinh.Cho, Tong: hanTxHoan}, now: now, log: log, khongRo: metricKhongRo(d.Metric)}
	if d.Env != envProduction {
		tao.cong[congMock], tao.tenCac = d.Mock, append(tao.tenCac, congMock)
		hoan.cong[congMock] = d.Mock
	}
	hoan.tenCac = tao.tenCac
	return &Module{h: &handler{svc: s, tao: tao, hoan: hoan, idem: d.Idem, wh: wh, cong: congTheoEnv(d.Env), log: log}, hoan: hoan, tuDong: tuDong,
		guards: d.Guards, env: d.Env}
}

// HoanTien là phần hoàn tiền mà module refund gọi khi duyệt yêu cầu.
func (m *Module) HoanTien() *HoanTien { return m.hoan }

// ChoMock huỷ IPN mock chưa tới hẹn và chờ lượt đang chạy; gọi khi tắt máy, sau
// khi mọi request đã xong.
func (m *Module) ChoMock(ctx context.Context) error { return m.tuDong.Cho(ctx) }

// Mount gắn route của payment.controller.ts, admin/refund.controller.ts
// (@Controller('admin/payments')) và ba webhook controller. Ngưỡng @RateLimit theo
// từng route.
func (m *Module) Mount(r chi.Router) {
	doc := r.With(m.guards.ProtectedCSRFRL(60, time.Minute, guard.JWTLai(), guard.Perm(authz.PaymentRead)))
	doc.Get("/payments/providers", m.h.cacCong)
	doc.Get("/payments/{id}", m.h.chiTiet)

	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFRL(10, time.Minute, guard.JWTLai(), guard.Perm(authz.PaymentCreate), guard.RecentAuth())).
		Post("/payments", m.h.taoPayment)

	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFRL(5, time.Minute, guard.JWTLai(), guard.Perm(authz.PaymentRefund), guard.RecentAuth())).
		Post("/admin/payments/{id}/refund", m.h.hoanTien)
	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFRL(5, time.Minute, guard.JWTLai(), guard.Perm(authz.RefundManage), guard.RecentAuth())).
		Patch("/admin/payments/{id}/refund-transactions/{txnId}/resolve", m.h.chotHoan)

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
