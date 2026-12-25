package cart

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

func chiTietChuoi(t httpx.ThanLoi) string {
	var b []string
	for _, kv := range t.Details {
		b = append(b, fmt.Sprintf("%s=%s", kv.Key, kv.GiaTri))
	}
	return strings.Join(b, " ")
}

func TestLoi_Than(t *testing.T) {
	id := uuid.MustParse("01a00000-0000-7000-8000-000000000001")
	for _, c := range []struct {
		err     error
		status  int
		code    string
		msg     string
		chiTiet string
	}{
		{loiKhongCoDong("AbC"), 404, "CART_ITEM_NOT_FOUND", "CartItem AbC not found", ""},
		{loiGioNguoiKhac(), 403, "CART_FORBIDDEN", "Access denied to this cart", ""},
		{loiGioKhoa(id, "CHECKOUT"), 409, "CART_LOCKED",
			"Cart 01a00000-0000-7000-8000-000000000001 is in status CHECKOUT and cannot be modified",
			`cartId="01a00000-0000-7000-8000-000000000001" currentStatus="CHECKOUT"`},
		{loiKhongSKU("Raw-Id"), 404, "SKU_NOT_FOUND", "SKU Raw-Id not found", ""},
		{loiSKU(maSKUTat, msgSKUTat), 400, "SKU_INACTIVE", "SKU is currently inactive", ""},
		{loiSKU(maSPDaXoa, msgSPDaXoa), 400, "PRODUCT_DELETED", "Product is no longer available", ""},
		{loiSKU(maShopTat, msgShopTat), 400, "SHOP_INACTIVE", "Shop is currently inactive", ""},
		{loiSoLuong(100), 400, "QUANTITY_INVALID", "Quantity must be an integer in [1, 99]", "received=100"},
		{loiQuaSoDong(100), 400, "ITEM_LIMIT_EXCEEDED", "Cart cannot exceed 100 distinct items", "limit=100 current=100"},
		{loiHetHang(6), 409, "OUT_OF_STOCK", "Product is currently out of stock", "available=6"},
		{loiPhienBan(), 409, "CART_ITEM_VERSION_CONFLICT", "Cart item has been modified by another process", ""},
	} {
		t.Run(c.code, func(t *testing.T) {
			than := httpx.ThanLoiTu(c.err)
			if than.Status != c.status || than.Code != c.code || than.Msg != c.msg {
				t.Errorf("= %d %s %q, muốn %d %s %q", than.Status, than.Code, than.Msg, c.status, c.code, c.msg)
			}
			if got := chiTietChuoi(than); got != c.chiTiet {
				t.Errorf("details = %q, muốn %q", got, c.chiTiet)
			}
		})
	}
}
