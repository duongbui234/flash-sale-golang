// cmd/api/wire_iam.go
//
// Wiring của context iam (ADR-004 §5: "cmd/api/wire_<ctx>.go"; spec SP2
// §11.3, §12.4). iam là context nhiều module: iam/rbac (đọc quyền, không
// route) và iam/auth (route refresh, logout, login, register) dùng chung pool
// và Redis của routerDeps; cmd/api không import được
// internal/iam/internal/iamdb, nên chỉ truyền pool.
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/iam/auth"
	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// mountIAM gắn module iam/auth vào r (đã ở dưới /api/v1). g là bộ guard dùng
// chung do buildMux dựng một lần (guards(d)). Bộ ghi audit (platform/audit,
// spec SP2 A36) dựng ở đây — một bộ cho cả app, đồng hồ d.Now — và được chờ
// ở pha 2 của lifecycle qua d.ChoPha2 ("drain-audit"), trước khi pool
// Postgres đóng ở pha 3, như bộ ghi search_log. iam/rbac nhận cùng pool,
// Redis và logger; iam/auth nhận cả hai cùng đồng hồ, bộ sinh (nil ⇒ mặc định
// của constructor) và hash dummy của routerDeps (rỗng ⇒ auth.New panic).
func mountIAM(r chi.Router, d routerDeps, g guard.Set) {
	bo := audit.New(d.Pool, d.Now, d.Logger)
	if d.ChoPha2 != nil {
		d.ChoPha2("drain-audit", bo.Cho)
	}
	q := rbac.New(rbac.Deps{Pool: d.Pool, Redis: d.Redis, Logger: d.Logger})
	auth.New(auth.Deps{
		Pool:        d.Pool,
		Redis:       d.Redis,
		Guards:      g,
		Audit:       bo,
		Quyen:       q,
		Cfg:         d.Cfg,
		Now:         d.Now,
		SinhSID:     d.SinhSID,
		SinhHex32:   d.SinhHex32,
		Logger:      d.Logger,
		DummyBcrypt: d.DummyBcrypt,
	}).Mount(r)
}
