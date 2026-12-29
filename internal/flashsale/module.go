package flashsale

import (
	"context"
	"crypto/rand"
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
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

	// Đường mua. RedisMua phải là client không gửi lại lệnh (appredis.NewNgam).
	RedisMua *goredis.Client
	Idem     *idempotency.Service
	// Co đọc công tắc flash_sale_kill_switch (featureflag.DanhGia).
	Co interface {
		Bat(ctx context.Context, ten, userID string) bool
	}
	// Phat gửi order_result (realtime.BoPhat).
	Phat interface {
		Phat(ctx context.Context, nsp string, ds ...realtime.SuKien)
	}
	NhomDon func() uuid.UUID // groupId, idempotencyKey của đơn; nil ⇒ uuid.New
	Ngau3   func() [3]byte   // ba byte cuối của số đơn; nil ⇒ crypto/rand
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
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	if d.NhomDon == nil {
		d.NhomDon = uuid.New
	}
	if d.Ngau3 == nil {
		d.Ngau3 = func() (b [3]byte) { _, _ = rand.Read(b[:]); return b } // crypto/rand.Read không bao giờ lỗi
	}
	mh := &muaHang{rdb: d.Redis, rdbMua: d.RedisMua, db: d.DB, han: pg.HanTxTheoEnv(d.Env), co: d.Co, phat: d.Phat,
		nhom: d.NhomDon, ngau3: d.Ngau3, now: now, log: log}
	h := &handler{qt: qt, svc: &service{q: flashsaledb.New(d.DB), rdb: d.Redis, log: log}, mua: mh, idem: d.Idem}
	return &Module{h: h, guards: d.Guards, loc: d.Loc}
}

const hanLuot = 10 * time.Second // cửa sổ rate limit của ba route người mua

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

	// Người mua: @RateLimit riêng trên mỗi route; position không đòi quyền.
	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFRL(5, hanLuot, guard.JWTLai(), guard.Perm(authz.FlashSaleJoin))).
		Post("/flash-sale/campaigns/{id}/queue/join", m.h.vaoHang)
	r.With(m.guards.ProtectedCSRFRL(30, hanLuot, guard.JWTLai())).Get("/flash-sale/campaigns/{id}/queue/position", m.h.viTri)
	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFRL(5, hanLuot, guard.JWTLai(), guard.Perm(authz.FlashSalePurchase))).
		Post("/flash-sale/campaigns/{id}/purchase", m.h.datMua)

	r.With(m.guards.Public()).Get("/flash-sale/campaigns", m.h.danhSach)
	r.With(m.guards.Public()).Get("/flash-sale/campaigns/{idOrSlug}", m.h.chiTiet)
}
