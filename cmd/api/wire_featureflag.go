package main

import (
	"github.com/ddevtk/flash-sale-golang/internal/featureflag"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/go-chi/chi/v5"
)

func mountFeatureFlag(r chi.Router, d routerDeps, g guard.Set, au *audit.Bo) {
	kenh := d.Cfg.FeatureFlagsPubSubChannel
	if kenh == "" {
		kenh = "feature-flags:invalidate"
	}
	featureflag.New(featureflag.Deps{DB: d.Pool, Redis: d.Redis, Guards: g, Now: d.Now,
		Logger: d.Logger, Audit: au, Kenh: kenh, JWTSecret: d.Cfg.JWTSecret, Metric: d.Obs.Registry()}).Mount(r)
}
