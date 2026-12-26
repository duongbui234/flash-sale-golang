package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/flashsale"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

func mountFlashSale(r chi.Router, d routerDeps, g guard.Set) {
	flashsale.New(flashsale.Deps{DB: d.Pool, Redis: d.Redis, Guards: g, Logger: d.Logger}).Mount(r)
}
