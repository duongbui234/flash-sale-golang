package featureflag

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/featureflag/internal/featureflagdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// nguoiHeThong = SYSTEM_USER_ID (feature-flags.defaults.ts): người tạo của cờ
// gieo lúc boot. Không có dòng iam.users nào mang id này, và bảng cờ không có
// khoá ngoại tới đó.
const nguoiHeThong = "00000000-0000-0000-0000-000000000000"

// coGieo là một cờ mặc định; trường vắng ở Nest là giá trị zero ở đây.
type coGieo struct {
	ten, moTa string
	bat       bool
	tiLe      int64
	vaiTro    []string
	choClient bool
	khanCap   bool
}

// coMacDinh = DEFAULT_FLAGS (feature-flags.defaults.ts). Khoá bằng snapshot
// p-co-mac-dinh.mjs: TestCoMacDinh_KhopNest.
var coMacDinh = []coGieo{
	{ten: "flash_sale_kill_switch", moTa: "Kill switch — set enabled=false khi phát hiện oversell", bat: true, tiLe: 100, vaiTro: []string{}, khanCap: true},
	{ten: "new_search_algorithm", moTa: "Elasticsearch v2 ranking (canary)", vaiTro: []string{}},
	{ten: "loyalty_program", moTa: "Loyalty cho seller (role-gated)", bat: true, vaiTro: []string{"SELLER"}, choClient: true},
	{ten: "enable_review_images", moTa: "Upload ảnh review (gradual rollout)", bat: true, tiLe: 50, vaiTro: []string{}, choClient: true},
	{ten: "new_checkout_flow", moTa: "A/B test checkout flow mới", bat: true, tiLe: 50, vaiTro: []string{}, choClient: true},
}

// GieoMacDinh = FeatureFlagsService.onModuleInit, chạy lúc boot trước khi nhận
// request: cờ chưa có thì tạo với giá trị mặc định; có rồi thì chỉ cập nhật mô
// tả, giữ mọi thứ admin đã chỉnh. Không báo xoá cache và không ghi audit, như
// Nest: mô tả không tham gia đánh giá cờ. Lỗi trả ra: process không boot.
// now nil ⇒ clock.NowUTC.
func GieoMacDinh(ctx context.Context, db *pgxpool.Pool, now func() time.Time) error {
	if now == nil {
		now = clock.NowUTC
	}
	q := featureflagdb.New(db)
	for _, c := range coMacDinh {
		if err := q.SeedFlag(ctx, featureflagdb.SeedFlagParams{
			Name: c.ten, Description: c.moTa, Enabled: c.bat, RolloutPercentage: c.tiLe,
			AllowedUserIds: []string{}, AllowedRoles: c.vaiTro, ClientVisible: c.choClient, KillSwitch: c.khanCap,
			Luc: now().UTC().Truncate(time.Millisecond), UserID: nguoiHeThong,
		}); err != nil {
			return fmt.Errorf("cờ %s: %w", c.ten, err)
		}
	}
	return nil
}
