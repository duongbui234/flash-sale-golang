package checkout

import (
	"crypto/rand"
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/uuidv7"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Deps nằm ở module.go vì mang kiểu pgx (ADR-004 §5 luật 5).
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	Gio    *cart.MuaHang
	Audit  *audit.Bo
	// Env: NODE_ENV — hạn transaction kiểu Prisma.
	Env string
	// Now, Logger nil ⇒ clock.NowUTC, slog.Default().
	Now    func() time.Time
	Logger *slog.Logger
	// Bộ sinh tiêm được cho replay; nil ⇒ ngẫu nhiên. SinhV7: id đơn; UUID: id
	// nhóm đơn; Ngau3: ba byte cuối của số đơn.
	SinhV7 *uuidv7.Sinh
	UUID   func() uuid.UUID
	Ngau3  func() [3]byte
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module { return &Module{h: &handler{svc: newService(d)}, guards: d.Guards} }

func newService(d Deps) *service {
	s := &service{pool: d.DB, q: tradingdb.New(d.DB), gg: voucher.NewGiamGia(d.Now), gio: d.Gio, au: d.Audit, now: d.Now, log: d.Logger,
		han: pg.HanTxTheoEnv(d.Env), v7: d.SinhV7, uuid: d.UUID, ngau3: d.Ngau3}
	if s.now == nil {
		s.now = clock.NowUTC
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.v7 == nil {
		s.v7 = uuidv7.Moi(s.now, nil)
	}
	if s.uuid == nil {
		s.uuid = uuid.New
	}
	if s.ngau3 == nil {
		s.ngau3 = func() (b [3]byte) { _, _ = rand.Read(b[:]); return b } // crypto/rand.Read không bao giờ lỗi
	}
	return s
}

// Mount gắn hai route của checkout.controller.ts, cả hai JwtAuthGuard +
// PoliciesGuard, rate limit mặc định; đặt hàng thêm @TokenBucket('checkout').
// preview-discount không ghi gì.
func (m *Module) Mount(r chi.Router) {
	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFTB("checkout", guard.JWTLai(), guard.Perm(authz.OrderCreate))).
		Post("/checkout", m.h.datHang)
	r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.CartRead))).
		Post("/checkout/preview-discount", m.h.xemTruoc)
}
