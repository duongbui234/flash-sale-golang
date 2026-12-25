package voucher

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/internal/marketingdb"
)

// Nha trả lượt mã của cả nhóm đơn khi payment đã hoàn đủ: port
// VoucherService.release (voucher.service.ts:379, Nest 3ed244e). Mỗi dòng
// payment_discounts trả một lượt; ví của uid dùng lại được. Không đổi version của
// mã. Bên gọi giữ tx và chỉ được gọi một lần mỗi nhóm.
func (g *GiamGia) Nha(ctx context.Context, tx DB, nhomID, uid uuid.UUID) error {
	q := marketingdb.New(tx)
	ds, err := q.MaCuaNhom(ctx, nhomID)
	if err != nil {
		return err
	}
	luc := g.now().UTC().Truncate(time.Millisecond)
	for _, id := range ds {
		n, err := q.TraLuotCoupon(ctx, marketingdb.TraLuotCouponParams{ID: id, Luc: luc})
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("voucher: mã %s của nhóm %s không còn", id, nhomID)
		}
		if err := q.TraVi(ctx, marketingdb.TraViParams{UserID: uid, CouponID: id}); err != nil {
			return err
		}
	}
	return nil
}
