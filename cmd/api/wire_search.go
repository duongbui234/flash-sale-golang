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

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/search"
)

// mountSearch gắn module search vào r (đã ở dưới /api/v1). g là bộ guard dùng
// chung do buildMux dựng một lần (guards(d, ck)); route search bọc
// g.PublicTB(tên) trong Mount. Bộ ghi search_log của module (spec SP1 §13.B)
// được chờ ở pha 2 của lifecycle qua d.ChoPha2, trước khi pool Postgres đóng
// ở pha 3. Metric cb_* của breaker es-search (bộ d.MetricBreaker dùng chung
// với breaker của worker) và search_* của /search vào registry riêng của
// d.Obs, nên /api/v1/metrics của Go có chúng.
func mountSearch(r chi.Router, d routerDeps, g guard.Set) {
	m := search.New(search.Deps{Pool: d.Pool, Redis: d.Redis, ES: d.ES, Guards: g, Log: d.Logger,
		Metric: d.Obs.Registry(), MetricBreaker: d.MetricBreaker,
		MQ: d.MQ, NgatBulk: func() *breaker.Breaker { return breakerESBulkIndex(d) }, Env: d.Cfg.Env, Now: d.Now})
	m.Mount(r)
	if d.ChoPha2 != nil {
		d.ChoPha2("drain-search-log", m.ChoGhiLog)
	}
}
