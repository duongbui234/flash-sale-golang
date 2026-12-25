package cart

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// gio là phần của dòng trading.carts mà service cần.
type gio struct {
	ID        uuid.UUID
	UserID    *uuid.UUID // nil: giỏ khách
	Status    string
	UpdatedAt time.Time
}

// dongGio là một dòng trading.cart_items.
type dongGio struct {
	ID, CartID, ShopID, SkuID uuid.UUID
	ShopName, ProductImg      *string
	SkuInfo                   []byte // jsonb thô, nil khi NULL
	Price                     decimal.Decimal
	Quantity, Version         int32
	IsSelected                bool
}

// dungTomTat port buildCartSummary (cart.mapper.ts): gom theo shop theo thứ tự
// gặp đầu (tên shop của dòng đầu), giữ nguyên thứ tự dòng đầu vào.
func dungTomTat(g gio, ds []dongGio) (*Gio, error) {
	out := &Gio{CartID: g.ID, Status: g.Status, Shops: []NhomShop{}, UpdatedAt: httpx.NewTime(g.UpdatedAt)}
	type cong struct{ tat, chon decimal.Decimal }
	var tongNhom []cong
	var tongChon decimal.Decimal
	viTri := map[uuid.UUID]int{}
	for _, d := range ds {
		skuInfo, err := jsjson.Normalize(d.SkuInfo)
		if err != nil {
			return nil, fmt.Errorf("cart: sku_info của dòng %s: %w", d.ID, err)
		}
		i, co := viTri[d.ShopID]
		if !co {
			i = len(out.Shops)
			viTri[d.ShopID] = i
			out.Shops = append(out.Shops, NhomShop{ShopID: d.ShopID, ShopName: d.ShopName, Items: []DongGio{}})
			tongNhom = append(tongNhom, cong{})
		}
		thanhTien := d.Price.Mul(decimal.NewFromInt32(d.Quantity))
		n := &out.Shops[i]
		n.Items = append(n.Items, DongGio{
			ID: d.ID, SkuID: d.SkuID, Quantity: d.Quantity, Price: d.Price.StringFixed(4),
			LineTotal: thanhTien.StringFixed(4), IsSelected: d.IsSelected, Version: d.Version,
			ProductImg: d.ProductImg, SkuInfo: skuInfo,
		})
		tongNhom[i].tat = tongNhom[i].tat.Add(thanhTien)
		out.TotalItemCount++
		if d.IsSelected {
			out.SelectedItemCount++
			n.SelectedItemCount++
			tongChon = tongChon.Add(thanhTien)
			tongNhom[i].chon = tongNhom[i].chon.Add(thanhTien)
		}
	}
	for i := range out.Shops {
		out.Shops[i].Subtotal = tongNhom[i].tat.StringFixed(4)
		out.Shops[i].SelectedSubtotal = tongNhom[i].chon.StringFixed(4)
	}
	out.SelectedSubtotal = tongChon.StringFixed(4)
	return out, nil
}
