// cmd/api/wire_catalog.go
//
// Wiring của context catalog (ADR-004 §5: "cmd/api/wire_<ctx>.go"). cmd/api
// không import được internal/catalog/internal/catalogdb (luật internal/ của
// compiler), nên chỉ truyền pool; module tự dựng Queries (spec SP1 §9.2).
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/category"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/product"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productimage"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/review"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/shop"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
)

// mountCatalog gắn các module của catalog vào r (đã ở dưới /api/v1). g là bộ
// guard dùng chung do buildMux dựng một lần (guards(d, ck)); au là bộ ghi
// audit dùng chung do mountIAM dựng; kho là MinioService dùng chung (logo
// shop, lát 3d.2).
func mountCatalog(r chi.Router, d routerDeps, g guard.Set, au *audit.Bo, kho *storage.Service) {
	category.New(category.Deps{DB: d.Pool, Guards: g, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger}).Mount(r)
	shop.New(shop.Deps{DB: d.Pool, Guards: g, Audit: au, Now: d.Now, Kho: kho}).Mount(r)
	productimage.New(productimage.Deps{DB: d.Pool, Guards: g, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger}).Mount(r)
	idem := idempotency.New(idempotency.Deps{Pool: d.Pool, Han: pg.HanTxTheoEnv(d.Cfg.Env), Logger: d.Logger, Now: d.Now})
	review.New(review.Deps{
		DB: d.Pool, Guards: g, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger, Kho: kho,
		MinioHost: d.Cfg.MinioHostReview, MinioBucket: d.Cfg.MinioBucket, Idem: idem,
	}).Mount(r)

	productview.New(productview.Deps{DB: d.Pool, Guards: g, Logger: d.Logger}).Mount(r)
	// Reader dựng MỘT lần, truyền cho module cần đọc catalog.product_view (S23).
	views := productview.NewReader(d.Pool)
	product.New(product.Deps{DB: d.Pool, Guards: g, Views: views, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger, SinhV7: d.SinhV7}).Mount(r)
}
