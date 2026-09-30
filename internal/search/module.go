// internal/search/module.go
package search

import (
	"log/slog"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Deps nằm ở module.go (không ở handler*.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// Pool: route popular đọc search.search_log (lát 1d.1 Task 9). Suggest
	// không đọc DB.
	Pool *pgxpool.Pool
	// Redis: cache v2 của suggest, khoá, key popular v1 (cùng DB với Nest).
	Redis *goredis.Client
	// ES: client dùng chung với /health/ready, cấu hình như Nest (§13.2).
	ES     *es.Client
	Guards guard.Set
	Log    *slog.Logger
}

type Module struct {
	h      *handler
	guards guard.Set
}

// New dựng service trên Redis, client ES và store popular (sqlc searchdb trên
// Pool, chờ lấy kết nối tối đa pg.HanLayKetNoi như Nest).
func New(d Deps) *Module {
	kho := newStore(poolCoHan{pool: d.Pool, han: pg.HanLayKetNoi})
	return &Module{h: newHandler(newService(d.Redis, d.ES, kho, d.Log)), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// SearchController là @Public() CẤP LỚP (search.controller.ts:38-39) và mỗi
// route có @TokenBucket({ name }) riêng ⇒ PublicTB(tên): DecodePathParams →
// RateLimit theo IP → TokenBucket(tên) → handler (spec SP1 §13.2 "Guard").
// suggest: :57-62; popular: :64-69.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.PublicTB("suggest")).Get("/search/suggest", m.h.suggest)
	r.With(m.guards.PublicTB("popular")).Get("/search/popular", m.h.popular)
}
