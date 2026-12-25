package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
)

func mountTrading(r chi.Router, d routerDeps, g guard.Set, au *audit.Bo) {
	cart.New(cart.Deps{DB: d.Pool, Guards: g, Audit: au, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger}).Mount(r)
}
