package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/notification"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

func mountNotification(r chi.Router, d routerDeps, g guard.Set) {
	notification.New(notification.Deps{DB: d.Pool, Guards: g, Phat: phatCua(d), Env: d.Cfg.Env, Now: d.Now, Logger: d.Logger}).Mount(r)
}
