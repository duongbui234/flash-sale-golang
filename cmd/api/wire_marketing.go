package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

func mountMarketing(r chi.Router, d routerDeps, g guard.Set) {
	voucher.New(voucher.Deps{DB: d.Pool, Guards: g, Now: d.Now, Loc: d.Loc}).Mount(r)
}
