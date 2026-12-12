// internal/iam/rbac/chusohuu.go
package rbac

import (
	"context"
	"fmt"

	"github.com/ddevtk/flash-sale-golang/internal/iam/internal/iamdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
)

var _ authz.KiemChu = (*Module)(nil)

// LaChu là strategy của OwnershipGuard (lát 3e). Chỉ 'product' có route ở Go
// (ProductOwnershipStrategy: chủ shop của sản phẩm, KHÔNG xét deleted hay trạng
// thái shop); loại khác là lỗi nối dây ⇒ lỗi (500). Lấy kết nối với hạn
// pg.HanLayKetNoi như khoCoHan.
func (m *Module) LaChu(ctx context.Context, loai authz.LoaiTaiNguyen, userID, id string) (bool, error) {
	if loai != authz.TaiNguyenSanPham {
		return false, fmt.Errorf("rbac: LaChu: loại tài nguyên %q chưa có strategy", loai)
	}
	k, ok := m.kho.(khoCoHan)
	if !ok {
		return false, fmt.Errorf("rbac: LaChu cần Module dựng bằng New")
	}
	ctxHan, huy := context.WithTimeout(ctx, k.han)
	c, err := k.pool.Acquire(ctxHan)
	huy()
	if err != nil {
		return false, err
	}
	defer c.Release()
	chu, err := iamdb.New(c).ChuCuaSanPham(ctx, id)
	if err != nil {
		return false, err
	}
	return len(chu) == 1 && chu[0].String() == userID, nil
}
