// internal/health/module.go
package health

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu của pgx/redis:
// ADR-004 §5 luật 5 cấm file handler*.go import pgx hay package *db.
type Deps struct {
	Pool      *pgxpool.Pool
	Redis     *goredis.Client
	MQ        *mq.Conn
	ES        *es.Client
	Readiness *lifecycle.Readiness
}

type Module struct{ h *Handler }

func New(d Deps) *Module { return &Module{h: NewHandler(d)} }

// Mount gắn 3 route health vào r bằng ĐƯỜNG DẪN ĐẦY ĐỦ (ADR-004 §3 ý 4):
// /health/live, /health/ready, và alias /health (tương thích ngược, khớp
// legacy() của NestJS — trỏ cùng handler với /health/ready). Dấu "/" cuối
// (/health/, /health/live/) do middleware.RoutePath ở cmd/api/wire.go lo.
func (m *Module) Mount(r chi.Router) {
	r.Get("/health/live", m.h.Live)
	r.Get("/health/ready", m.h.Ready)
	r.Get("/health", m.h.Ready) // alias tương thích ngược, khớp legacy() của NestJS
}
