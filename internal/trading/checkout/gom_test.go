package checkout

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func TestDonTheoShop(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	d := func(shop uuid.UUID, gia string, n int32) dongChon {
		return dongChon{ShopID: shop, Price: decimal.RequireFromString(gia), Quantity: n}
	}
	// Shop theo thứ tự gặp đầu tiên, không theo id; giá lẻ cũ vẫn cộng đúng.
	ds := donTheoShop([]dongChon{d(b, "100000", 2), d(a, "120000.5", 3), d(b, "1", 1)})
	if len(ds) != 2 || ds[0].ShopID != b || ds[1].ShopID != a {
		t.Fatalf("thứ tự shop = %+v", ds)
	}
	if ds[0].TienHang.String() != "200001" || ds[1].TienHang.String() != "360001.5" {
		t.Errorf("tiền hàng = %s, %s", ds[0].TienHang, ds[1].TienHang)
	}
	if ds[0].PhiShip.String() != "30000" {
		t.Errorf("phí ship = %s", ds[0].PhiShip)
	}
}
