// internal/health/module.go
package health

import "github.com/go-chi/chi/v5"

type Module struct{ h *Handler }

func New(d Deps) *Module { return &Module{h: NewHandler(d)} }

// Mount gắn 3 route health vào r: /health/live, /health/ready, và alias
// /health (tương thích ngược, khớp legacy() của NestJS — trỏ cùng handler
// với /health/ready).
func (m *Module) Mount(r chi.Router) {
	r.Route("/health", func(r chi.Router) {
		r.Get("/live", m.h.Live)
		r.Get("/ready", m.h.Ready)
		r.Get("/", m.h.Ready) // alias tương thích ngược, khớp legacy() của NestJS
	})
}
