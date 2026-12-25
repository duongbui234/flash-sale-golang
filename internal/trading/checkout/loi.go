package checkout

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
)

// loiDatHang là HttpException của CheckoutService: CHECKOUT_ERROR_CODE, thông
// điệp và khoá thêm mà filter đưa vào details.
type loiDatHang struct {
	loai    error // sentinel httpx quyết status
	ma, msg string
	chiTiet []httpx.CapKV
}

func (e loiDatHang) Error() string             { return e.msg }
func (e loiDatHang) Is(t error) bool           { return t == e.loai }
func (e loiDatHang) UserMessage() string       { return e.msg }
func (e loiDatHang) MaLoi() string             { return e.ma }
func (e loiDatHang) ChiTietLoi() []httpx.CapKV { return e.chiTiet }

const maKiemGioHong = "CART_VALIDATION_FAILED"

// errThieuDiaChi: DTO của Nest cho qua thân không có shippingAddress, tới lúc
// ghi đơn Prisma mới từ chối ⇒ 500.
var errThieuDiaChi = errors.New("checkout: thiếu shippingAddress")

func loiKhoa(msg string) error {
	return loiDatHang{loai: httpx.ErrBadRequest, ma: "IDEMPOTENCY_KEY_MISSING", msg: msg}
}

func loiKhongChon() error {
	return loiDatHang{loai: httpx.ErrBadRequest, ma: "NO_SELECTED_ITEMS", msg: "Không có sản phẩm nào được chọn"}
}

func loiKiemGio(k *cart.KetQuaKiem) error {
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return loiDatHang{loai: httpx.ErrUnprocessable, ma: maKiemGioHong, msg: "Cart validation failed — see issues",
		chiTiet: []httpx.CapKV{{Key: "validation", GiaTri: b}}}
}

func loiVoucher(chan_ []string) error {
	vs := make([]jsbody.Value, len(chan_))
	for i, s := range chan_ {
		vs[i] = jsbody.Chuoi(s)
	}
	return loiDatHang{loai: httpx.ErrUnprocessable, ma: maKiemGioHong, msg: "Voucher không áp dụng được",
		chiTiet: []httpx.CapKV{{Key: "voucherErrors", GiaTri: jsbody.TaoMang(vs).JSON()}}}
}

func loiHetHang(sku uuid.UUID) error {
	return loiDatHang{loai: httpx.ErrConflict, ma: "OUT_OF_STOCK_AT_RESERVE", msg: "Có sản phẩm hết hàng tại bước reserve",
		chiTiet: []httpx.CapKV{{Key: "skuId", GiaTri: json.RawMessage(`"` + sku.String() + `"`)}}}
}
