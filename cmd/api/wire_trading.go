package main

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
	"github.com/ddevtk/flash-sale-golang/internal/trading/checkout"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
	"github.com/ddevtk/flash-sale-golang/internal/trading/refund"
)

func mountTrading(r chi.Router, d routerDeps, g guard.Set, au *audit.Bo) {
	cart.New(cart.Deps{DB: d.Pool, Guards: g, Audit: au, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger}).Mount(r)
	checkout.New(checkout.Deps{DB: d.Pool, Guards: g, Gio: cart.NewMuaHang(d.Pool, d.Now), Audit: au, Env: d.Cfg.Env, Now: d.Now, Logger: d.Logger,
		SinhV7: d.SinhV7, UUID: d.NhomDon, Ngau3: d.Ngau3}).Mount(r)
	order.New(order.Deps{DB: d.Pool, Redis: d.Redis, Guards: g, Now: d.Now, Loc: d.Loc}).Mount(r)
	chuyen := order.NewChuyen(order.ChuyenDeps{Redis: d.Redis, Now: d.Now, Logger: d.Logger})
	pay := payment.New(depsPayment(d, g, chuyen))
	pay.Mount(r)
	if d.ChoPha2 != nil {
		d.ChoPha2("drain-mock-payment", pay.ChoMock)
	}
	refund.New(refund.Deps{DB: d.Pool, Guards: g}).Mount(r)
}

// depsPayment: cấu hình ba cổng từ env. Breaker momo-charge là một cho cả
// process, metric cb_*{name="momo-charge"} qua bộ dùng chung d.MetricBreaker.
func depsPayment(d routerDeps, g guard.Set, chuyen *order.Chuyen) payment.Deps {
	c := d.Cfg
	return payment.Deps{DB: d.Pool, Guards: g, Env: c.Env, Loc: d.Loc, Chuyen: chuyen,
		VNPay: provider.VNPay{MaMay: c.VNPayTmnCode, BiMat: provider.BiMat(c.VNPayHashSecret), URL: c.VNPayBaseURL, Locale: c.VNPayLocale, IPNURL: c.VNPayIPNURL},
		MoMo: provider.MoMo{MaDoiTac: c.MoMoPartnerCode, KhoaTruyCap: c.MoMoAccessKey, BiMat: c.MoMoSecretKey, Endpoint: c.MoMoEndpoint,
			IPNURL: c.MoMoIPNURL, RedirectURL: c.MoMoRedirectURL, UUID: d.SinhUUID, HTTP: &http.Client{Timeout: provider.HanHTTPMoMo},
			CB: breaker.New(provider.CauHinhBreaker(c.ResilienceMoMoChargeTimeoutMS, c.ResilienceMoMoChargeErrorThrPct), d.Logger, d.MetricBreaker)},
		Mock:    provider.Mock{BiMat: provider.BiMat(c.MockHashSecret), FrontendURL: c.FrontendURL, UUID: d.SinhUUID},
		MockTre: time.Duration(c.MockPaymentDelayMS) * time.Millisecond, MockTyLeHong: c.MockPaymentFailRate,
		HanThanhToan: time.Duration(c.PaymentTimeoutMinutes) * time.Minute,
		Idem:         idempotency.New(idempotency.Deps{Pool: d.Pool, Han: pg.HanTxTheoEnv(c.Env), Logger: d.Logger, Now: d.Now}),
		Now:          d.Now, Logger: d.Logger, Metric: d.Obs.Registry()}
}
