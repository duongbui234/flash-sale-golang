// cmd/api/wire_search.go
//
// Wiring của context search (ADR-004 §5: "cmd/api/wire_<ctx>.go"; spec SP1
// §13.2 bảng bố cục). search là context một module (contextADR004["search"]
// = false): internal/search nhận pool, Redis và client ES dùng chung của
// routerDeps — cùng client ES với /health/ready, như provider duy nhất của
// Nest.
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/search"
)

// mountSearch gắn module search vào r (đã ở dưới /api/v1). g là bộ guard dùng
// chung do buildMux dựng một lần (guards(d)); route search bọc
// g.PublicTB(tên) trong Mount.
func mountSearch(r chi.Router, d routerDeps, g guard.Set) {
	search.New(search.Deps{Pool: d.Pool, Redis: d.Redis, ES: d.ES, Guards: g, Log: d.Logger}).Mount(r)
}
