// internal/iam/rbac/dongbo.go
package rbac

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// quyenVaiTro = ROLE_PERMISSIONS của @flash-sale/shared-types, quyền trực tiếp
// của SELLER và USER theo thứ tự khai. ADMIN là '__ALL__' (ThemMoiQuyenChoAdmin).
// Khoá bằng snapshot p-permissions.mjs: TestQuyenVaiTro_KhopSharedTypes.
var quyenVaiTro = []struct {
	role  string
	quyen []authz.Permission
}{
	{"SELLER", []authz.Permission{
		authz.ProductRead, authz.ProductCreate, authz.ProductUpdate, authz.ProductDelete, authz.ProductManageSub,
		authz.ProductImageManage, authz.ShopRead, authz.ShopUpdate, authz.UploadCreate, authz.OrderUpdate,
		authz.NotificationRead, authz.NotificationUpdate, authz.NotificationPreferenceManage, authz.ReviewReply,
		authz.VoucherRead, authz.VoucherCreateShop, authz.VoucherManageShop,
	}},
	{"USER", []authz.Permission{
		authz.ProductRead, authz.CartRead, authz.CartCreate, authz.CartUpdate, authz.CartDelete, authz.OrderRead,
		authz.OrderCreate, authz.OrderUpdate, authz.PaymentRead, authz.PaymentCreate, authz.FlashSaleJoin,
		authz.FlashSalePurchase, authz.NotificationRead, authz.NotificationUpdate, authz.NotificationPreferenceManage,
		authz.ReviewCreate, authz.ReviewReadOwn, authz.ReviewUpdateOwn, authz.ReviewDeleteOwn, authz.ReviewVote,
		authz.ReviewReport, authz.VoucherRead, authz.VoucherClaim,
	}},
}

// khoaDongBo là khoá advisory của DongBo (hashtext phía server).
const khoaDongBo = "boot-dong-bo-quyen"

// DongBo = AuthzService.onModuleInit (authz.service.ts), chạy lúc boot trước khi
// nhận request:
//  1. thêm quyền còn thiếu vào iam.permissions;
//  2. thêm quyền-của-vai-trò còn thiếu: ADMIN mọi quyền trong DB, rồi SELLER,
//     USER. Không xoá: gỡ quyền khỏi code thì dòng cũ ở lại, như Nest;
//  3. dựng lại perms:ADMIN, perms:SELLER, perms:USER (dungLai).
//
// Khác Nest (ID-070): bước 1 và 2 nằm trong một transaction giữ khoá advisory,
// nên nhiều process boot cùng lúc không đua nhau và hỏng giữa chừng thì không để
// lại nửa bộ quyền. Đã đủ thì không ghi dòng nào, không tiêu sequence. Lỗi ở
// bước nào cũng trả ra: process không boot.
func (m *Module) DongBo(ctx context.Context) error {
	luc := m.now().UTC().Truncate(time.Millisecond)
	var themQuyen, themVaiTro int64
	err := pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		if err := pg.AdvisoryXactLock(ctx, tx, khoaDongBo); err != nil {
			return err
		}
		q := iamdb.New(tx)
		var err error
		if themQuyen, err = q.ThemQuyenConThieu(ctx, iamdb.ThemQuyenConThieuParams{Luc: luc, Khoa: chuoiQuyen(authz.TatCa)}); err != nil {
			return fmt.Errorf("iam.permissions: %w", err)
		}
		if themVaiTro, err = q.ThemMoiQuyenChoAdmin(ctx, luc); err != nil {
			return fmt.Errorf("quyền của ADMIN: %w", err)
		}
		for _, v := range quyenVaiTro {
			n, err := q.ThemQuyenChoVaiTro(ctx, iamdb.ThemQuyenChoVaiTroParams{Role: v.role, Luc: luc, Khoa: chuoiQuyen(v.quyen)})
			if err != nil {
				return fmt.Errorf("quyền của %s: %w", v.role, err)
			}
			themVaiTro += n
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, role := range []string{"ADMIN", "SELLER", "USER"} {
		if err := m.dungLai(ctx, role, appredis.Keys.Perms(role)); err != nil {
			return fmt.Errorf("cache quyền của %s: %w", role, err)
		}
	}
	m.log.LogAttrs(ctx, slog.LevelInfo, "rbac.dong_bo_quyen",
		slog.Int64("quyenMoi", themQuyen), slog.Int64("quyenVaiTroMoi", themVaiTro))
	return nil
}

func chuoiQuyen(ds []authz.Permission) []string {
	out := make([]string, len(ds))
	for i, k := range ds {
		out[i] = string(k)
	}
	return out
}
