// cmd/api/wire_boot.go
//
// Việc boot của NestJS mà Go nhận ở SP6 lát 4 (spec SP6 §7.5): không có chúng
// thì DB mới không ai được quyền gì và không có cờ nào. run() gọi viecBoot trước
// worker và trước khi nhận HTTP.
package main

import (
	"context"
	"fmt"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag"
	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
)

// viecBoot chạy theo thứ tự của Nest: quyền (AuthzService.onModuleInit), cờ mặc
// định (FeatureFlagsService.onModuleInit). Lỗi ở hai việc này ⇒ không boot. Đã
// đủ dữ liệu thì chỉ ghi mô tả cờ và cache quyền; nhiều process boot cùng lúc
// vẫn đúng.
func viecBoot(ctx context.Context, d routerDeps) error {
	if err := rbac.New(rbac.Deps{Pool: d.Pool, Redis: d.Redis, Logger: d.Logger}).DongBo(ctx); err != nil {
		return fmt.Errorf("đồng bộ quyền: %w", err)
	}
	if err := featureflag.GieoMacDinh(ctx, d.Pool, nil); err != nil {
		return fmt.Errorf("gieo cờ mặc định: %w", err)
	}
	return nil
}
