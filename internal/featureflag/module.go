package featureflag

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

type Deps struct {
	DB              *pgxpool.Pool
	Redis           *goredis.Client
	Guards          guard.Set
	Now             func() time.Time
	Logger          *slog.Logger
	Audit           *audit.Bo
	Kenh, JWTSecret string
	Metric          prometheus.Registerer // nil: không phát metric
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	s := NewService(d.DB, NewInvalidator(d.Redis, d.Kenh, d.Logger), d.Audit, d.Now, d.Logger)
	s.dem = dangKyMetric(d.Metric)
	return &Module{h: &handler{s: s, secret: d.JWTSecret}, guards: d.Guards}
}

func (m *Module) Mount(r chi.Router) {
	read := r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.FeatureFlagManage)))
	read.Get("/admin/feature-flags", m.h.list)
	read.Get("/admin/feature-flags/{name}", m.h.get)
	write := r.With(guard.KhongHuyCtx, m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.FeatureFlagManage)))
	write.Post("/admin/feature-flags", m.h.create)
	write.Patch("/admin/feature-flags/{name}", m.h.update)
	write.Delete("/admin/feature-flags/{name}", m.h.remove)
	r.With(m.guards.Public()).Get("/feature-flags/bootstrap", m.h.bootstrap)
}
