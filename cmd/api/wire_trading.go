package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
	"github.com/ddevtk/flash-sale-golang/internal/trading/checkout"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
	"github.com/ddevtk/flash-sale-golang/internal/trading/refund"
)

func mountTrading(r chi.Router, d routerDeps, g guard.Set, au *audit.Bo) {
	cart.New(cart.Deps{DB: d.Pool, Guards: g, Audit: au, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger}).Mount(r)
	checkout.New(checkout.Deps{DB: d.Pool, Guards: g, Now: d.Now}).Mount(r)
	order.New(order.Deps{DB: d.Pool, Redis: d.Redis, Guards: g, Now: d.Now, Loc: d.Loc}).Mount(r)
	chuyen := order.NewChuyen(order.ChuyenDeps{Redis: d.Redis, Now: d.Now, Logger: d.Logger})
	payment.New(payment.Deps{DB: d.Pool, Guards: g, Env: d.Cfg.Env, Loc: d.Loc, Chuyen: chuyen,
		VNPay: provider.VNPay{BiMat: provider.BiMat(d.Cfg.VNPayHashSecret)},
		MoMo:  provider.MoMo{KhoaTruyCap: d.Cfg.MoMoAccessKey, BiMat: d.Cfg.MoMoSecretKey},
		Mock:  provider.Mock{BiMat: provider.BiMat(d.Cfg.MockHashSecret)},
		Now:   d.Now, Logger: d.Logger, Metric: d.Obs.Registry()}).Mount(r)
	refund.New(refund.Deps{DB: d.Pool, Guards: g}).Mount(r)
}
