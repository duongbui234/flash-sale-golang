package main

import (
	"context"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag"
	"github.com/ddevtk/flash-sale-golang/internal/flashsale"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
)

// phatCua: d.PhatSuKien, hay BoPhat nil (không gửi) khi không đặt.
func phatCua(d routerDeps) interface {
	Phat(ctx context.Context, nsp string, ds ...realtime.SuKien)
} {
	if d.PhatSuKien == nil {
		return (*realtime.BoPhat)(nil)
	}
	return d.PhatSuKien
}

func mountFlashSale(r chi.Router, d routerDeps, g guard.Set, au *audit.Bo) {
	flashsale.New(flashsale.Deps{DB: d.Pool, Redis: d.Redis, Guards: g, Logger: d.Logger, Audit: au, Env: d.Cfg.Env, Now: d.Now, Loc: d.Loc,
		RedisMua: d.RedisNgam, Phat: phatCua(d), Co: featureflag.NewDanhGia(d.Pool, d.Logger, d.Obs.Registry()),
		Idem:    idempotency.New(idempotency.Deps{Pool: d.Pool, Han: pg.HanTxTheoEnv(d.Cfg.Env), Logger: d.Logger, Now: d.Now}),
		NhomDon: d.NhomDon, Ngau3: d.Ngau3}).Mount(r)
}
