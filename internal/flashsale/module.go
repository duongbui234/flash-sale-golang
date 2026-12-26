package flashsale

import (
	"log/slog"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale/internal/flashsaledb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

type Deps struct {
	DB     *pgxpool.Pool
	Redis  *goredis.Client
	Guards guard.Set
	Logger *slog.Logger
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Module{h: &handler{svc: &service{q: flashsaledb.New(d.DB), rdb: d.Redis, log: log}}, guards: d.Guards}
}

// Mount: hai route đọc đều @Public(), token rác cũng không ra 401.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/flash-sale/campaigns", m.h.danhSach)
	r.With(m.guards.Public()).Get("/flash-sale/campaigns/{idOrSlug}", m.h.chiTiet)
}
