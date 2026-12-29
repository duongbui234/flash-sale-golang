// cmd/api/wire_boot.go
//
// Ba việc boot của NestJS mà Go nhận ở SP6 lát 4 (spec SP6 §7.5): không có chúng
// thì trên hạ tầng mới không ai được quyền gì, không có cờ nào, và Elasticsearch
// tự tạo index products sai mapping. run() gọi viecBoot trước worker và trước khi
// nhận HTTP.
package main

import (
	"context"
	"fmt"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag"
	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/search"
)

// viecBoot chạy theo thứ tự của Nest: quyền (AuthzService.onModuleInit), cờ mặc
// định (FeatureFlagsService.onModuleInit), rồi index Elasticsearch
// (ProductIndexBootstrap.onApplicationBootstrap). Lỗi ở hai việc đầu ⇒ không
// boot; lỗi ở index ⇒ chỉ ghi log. Đã đủ dữ liệu thì chỉ ghi mô tả cờ và cache
// quyền; nhiều process boot cùng lúc vẫn đúng.
func viecBoot(ctx context.Context, d routerDeps) error {
	if err := rbac.New(rbac.Deps{Pool: d.Pool, Redis: d.Redis, Logger: d.Logger}).DongBo(ctx); err != nil {
		return fmt.Errorf("đồng bộ quyền: %w", err)
	}
	if err := featureflag.GieoMacDinh(ctx, d.Pool, nil); err != nil {
		return fmt.Errorf("gieo cờ mặc định: %w", err)
	}
	search.TaoIndexNeuThieu(ctx, search.DepsIndexBoot{Pool: d.Pool, ES: d.ES, Env: d.Cfg.Env, Log: d.Logger})
	return nil
}
