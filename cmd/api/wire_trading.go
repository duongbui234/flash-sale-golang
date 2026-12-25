package main

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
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
	idem := idempotency.New(idempotency.Deps{Pool: d.Pool, Han: pg.HanTxTheoEnv(d.Cfg.Env), Logger: d.Logger, Now: d.Now})
	chuyen := order.NewChuyen(order.ChuyenDeps{DB: d.Pool, Redis: d.Redis, Audit: au, Env: d.Cfg.Env, Now: d.Now, Logger: d.Logger})
	order.New(order.Deps{DB: d.Pool, Redis: d.Redis, Guards: g, Now: d.Now, Loc: d.Loc, Chuyen: chuyen, Idem: idem}).Mount(r)
	pay := payment.New(depsPayment(d, g, chuyen, idem, au))
	pay.Mount(r)
	if d.ChoPha2 != nil {
		d.ChoPha2("drain-mock-payment", pay.ChoMock)
	}
	refund.New(refund.Deps{DB: d.Pool, Guards: g, Env: d.Cfg.Env, Hoan: pay.HoanTien(), Idem: idem, Audit: au, Now: d.Now, Logger: d.Logger}).Mount(r)
}

// depsPayment: cấu hình ba cổng từ env. Hai breaker momo-charge, vnpay-charge là
// một cho cả process, metric cb_* qua bộ dùng chung d.MetricBreaker.
func depsPayment(d routerDeps, g guard.Set, chuyen *order.Chuyen, idem *idempotency.Service, au *audit.Bo) payment.Deps {
	c := d.Cfg
	var biMatVNPay string
	if c.VNPayHashSecret != nil {
		biMatVNPay = *c.VNPayHashSecret
	}
	return payment.Deps{DB: d.Pool, Guards: g, Env: c.Env, Loc: d.Loc, Chuyen: chuyen,
		VNPay: provider.VNPay{MaMay: c.VNPayTmnCode, BiMat: provider.BiMat(biMatVNPay), VangBiMat: c.VNPayHashSecret == nil, URL: c.VNPayBaseURL, Locale: c.VNPayLocale, IPNURL: c.VNPayIPNURL,
			APIURL: &c.VNPayAPIURL, HanAPI: time.Duration(c.VNPayAPITimeoutMS) * time.Millisecond, UUID: d.SinhUUID, Now: d.Now,
			CB: breaker.New(provider.CauHinhBreaker("vnpay-charge", c.ResilienceVNPayChargeTimeoutMS, c.ResilienceVNPayChargeErrorThrPct), d.Logger, d.MetricBreaker)},
		MoMo: provider.MoMo{MaDoiTac: c.MoMoPartnerCode, KhoaTruyCap: c.MoMoAccessKey, BiMat: c.MoMoSecretKey, Endpoint: c.MoMoEndpoint,
			IPNURL: c.MoMoIPNURL, RedirectURL: c.MoMoRedirectURL, RefundEndpoint: c.MoMoRefundEndpoint, UUID: d.SinhUUID,
			CB: breaker.New(provider.CauHinhBreaker("momo-charge", c.ResilienceMoMoChargeTimeoutMS, c.ResilienceMoMoChargeErrorThrPct), d.Logger, d.MetricBreaker)},
		Mock:    provider.Mock{BiMat: provider.BiMat(c.MockHashSecret), FrontendURL: c.FrontendURL, UUID: d.SinhUUID, Now: d.Now},
		MockTre: time.Duration(c.MockPaymentDelayMS) * time.Millisecond, MockTyLeHong: c.MockPaymentFailRate,
		HanThanhToan: time.Duration(c.PaymentTimeoutMinutes) * time.Minute,
		Idem:         idem, Voucher: voucher.NewGiamGia(d.Now), Audit: au, Now: d.Now, Logger: d.Logger, Metric: d.Obs.Registry()}
}
