package flashsale

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

type Deps struct {
	DB     *pgxpool.Pool
	Redis  *goredis.Client
	Guards guard.Set
	Logger *slog.Logger
	Audit  *audit.Bo
	Env    string           // chọn hạn transaction (pg.HanTxTheoEnv)
	Now    func() time.Time // nil ⇒ clock.NowUTC
	Loc    *time.Location   // múi giờ của process Nest, cho ngày không ghi múi giờ; nil ⇒ time.Local
}

type Module struct {
	h      *handler
	guards guard.Set
	loc    *time.Location
}

func New(d Deps) *Module {
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	if d.Loc == nil {
		d.Loc = time.Local
	}
	qt := &quanTri{db: d.DB, kho: newKhoFlash(DepsNgam{Now: d.Now, Logger: log}), audit: d.Audit, han: pg.HanTxTheoEnv(d.Env), log: log}
	return &Module{h: &handler{qt: qt, svc: &service{q: flashsaledb.New(d.DB), rdb: d.Redis, log: log}}, guards: d.Guards, loc: d.Loc}
}

// Mount: hai route đọc đều @Public(), token rác cũng không ra 401. Sáu route quản trị là
// @UseGuards(JwtAuthGuard, PoliciesGuard), rate limit mặc định.
func (m *Module) Mount(r chi.Router) {
	ghi := func(p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))
	}
	ghi(authz.FlashSaleCreate).Post("/flash-sale/campaigns", m.h.tao(m.loc))
	ghi(authz.FlashSaleUpdate).Patch("/flash-sale/campaigns/{id}", m.h.sua(m.loc))
	ghi(authz.FlashSaleUpdate).Post("/flash-sale/campaigns/{id}/items", m.h.themItem)
	ghi(authz.FlashSaleUpdate).Delete("/flash-sale/campaigns/{id}/items/{itemId}", m.h.xoaItem)
	ghi(authz.FlashSaleSchedule).Post("/flash-sale/campaigns/{id}/schedule", m.h.lenLich)
	ghi(authz.FlashSaleSchedule).Post("/flash-sale/campaigns/{id}/cancel", m.h.huy)

	r.With(m.guards.Public()).Get("/flash-sale/campaigns", m.h.danhSach)
	r.With(m.guards.Public()).Get("/flash-sale/campaigns/{idOrSlug}", m.h.chiTiet)
}
