// internal/catalog/review/module.go
package review

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres; storeDong (store_dynamic.go) chạy SQL động của các
	// route danh sách, câu tĩnh của route ghi qua catalogdb.
	DB     *pgxpool.Pool
	Guards guard.Set

	// Lát 3g (route ghi). Now: đồng hồ của Prisma (created_at, updated_at,
	// outbox, cửa sổ 30 ngày / 24 giờ); nil ⇒ clock.NowUTC. Env chọn hạn
	// transaction; Logger nhận cảnh báo (hạn tx, gắn media thất bại).
	Now    func() time.Time
	Env    string
	Logger *slog.Logger
	// Kho là MinioService dùng chung (confirmUpload của attachMediaReferences);
	// nil ⇒ bỏ bước confirm (chỉ test).
	Kho *storage.Service
	// MinioHost, MinioBucket: MINIO_HOST = `${MINIO_ENDPOINT ?? 'localhost'}:
	// ${MINIO_PORT ?? '9000'}` và MINIO_BUCKET ?? 'flashsale' của
	// review.service.ts (config.MinioHostReview, NB-104).
	MinioHost   string
	MinioBucket string
	// Idem là IdempotencyService dùng chung (POST /reviews, PATCH /reviews/:id).
	Idem *idempotency.Service
}

type Module struct {
	h      *handler
	hg     *handlerGhi
	guards guard.Set
	th     *tongHop // consumer review.aggregation (ConsumerTongHop)
}

// New dựng handler với hạn truy vấn động pg.TimeoutTruyVanDong (spec SP1
// §12.2, S30): handler không import được internal/platform/pg (L5-handler).
func New(d Deps) *Module {
	now := d.Now
	if now == nil {
		now = clock.NowUTC
	}
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	bucket := d.MinioBucket
	if bucket == "" {
		bucket = "flashsale"
	}
	host := d.MinioHost
	if host == "" {
		host = "localhost:9000"
	}
	svc := newService(newStoreDong(d.DB))
	g := &ghi{
		pool: d.DB, q: catalogdb.New(d.DB), now: now, han: pg.HanTxTheoEnv(d.Env), log: log,
		host: host, tienTo: "/" + bucket + "/",
	}
	if d.Kho != nil {
		g.kho = d.Kho
	}
	var idem idemService
	if d.Idem != nil {
		idem = d.Idem
	}
	return &Module{
		h:      newHandler(svc, pg.TimeoutTruyVanDong),
		hg:     &handlerGhi{svc: g, doc: svc, idem: idem, han: pg.TimeoutTruyVanDong},
		guards: d.Guards,
		th:     &tongHop{now: now},
	}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// listByProduct là @Public() ⇒ Public(). Các controller còn lại có
// @UseGuards(PoliciesGuard) ở lớp (không JwtAuthGuard riêng) ⇒
// ProtectedCSRF(Perm); route có @RateLimit ⇒ ProtectedCSRFRL; PATCH
// /reviews/:id thêm @UseGuards(PoliciesGuard) ở method ⇒ Perm hai lần. Route
// ghi bọc KhongHuyCtx. "me" và "queue" là đường tĩnh: chi ưu tiên hơn {id}.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/products/{productId}/reviews", m.h.list)

	doc := func(p authz.Permission) chi.Router {
		return r.With(m.guards.ProtectedCSRF(guard.Perm(p)))
	}
	ghi := func(p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.Perm(p)))
	}
	ghiRL := func(max int, w time.Duration, p authz.Permission) chi.Router {
		return r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRFRL(max, w, guard.Perm(p)))
	}
	ghiRL(3, time.Hour, authz.ReviewCreate).Post("/reviews", m.hg.create)
	doc(authz.ReviewReadOwn).Get("/reviews/me", m.hg.listMine)
	ghi(authz.ReviewDeleteOwn).Delete("/reviews/{id}", m.hg.remove)
	r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.Perm(authz.ReviewUpdateOwn), guard.Perm(authz.ReviewUpdateOwn))).
		Patch("/reviews/{id}", m.hg.update)
	ghiRL(5, 24*time.Hour, authz.ReviewReport).Post("/reviews/{id}/reports", m.hg.report)
	ghiRL(30, time.Minute, authz.ReviewVote).Post("/reviews/{id}/votes", m.hg.vote)
	ghi(authz.ReviewVote).Delete("/reviews/{id}/votes", m.hg.unvote)

	doc(authz.ReviewReadOwn).Get("/seller/reviews", m.hg.listShop)
	ghi(authz.ReviewReply).Patch("/seller/reviews/{id}/reply", m.hg.reply)

	doc(authz.ReviewModerate).Get("/admin/reviews/queue", m.hg.queue)
	ghi(authz.ReviewModerate).Patch("/admin/reviews/{id}/status", m.hg.moderate)
}
