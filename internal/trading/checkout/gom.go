package checkout

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
)

// phiShip là SHIPPING_FEE_FLAT (checkout.constants.ts): mỗi shop một phí.
var phiShip = decimal.NewFromInt(30000)

// dongChon là một dòng giỏ đã chọn.
type dongChon struct {
	ShopID   uuid.UUID
	Price    decimal.Decimal // giá chụp lúc thêm vào giỏ
	Quantity int32
}

// donTheoShop gom dòng theo shop (groupItemsByShop, checkout.utils.ts): shop
// theo thứ tự gặp đầu tiên, tiền hàng = tổng giá × số lượng.
func donTheoShop(ds []dongChon) []voucher.DonTinh {
	var ra []voucher.DonTinh
	viTri := map[uuid.UUID]int{}
	for _, d := range ds {
		i, co := viTri[d.ShopID]
		if !co {
			i = len(ra)
			viTri[d.ShopID] = i
			ra = append(ra, voucher.DonTinh{ShopID: d.ShopID, PhiShip: phiShip})
		}
		ra[i].TienHang = ra[i].TienHang.Add(d.Price.Mul(decimal.NewFromInt32(d.Quantity)))
	}
	return ra
}
