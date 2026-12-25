package cart

// Lỗi của Nest: mã (CART_ERROR_CODE, cart.constant.ts), thông điệp và các khoá
// thêm trong thân exception, mà filter đưa vào details.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

type loiGio struct {
	loai    error // sentinel httpx quyết status
	ma, msg string
	chiTiet []httpx.CapKV
}

func (e loiGio) Error() string             { return e.msg }
func (e loiGio) Is(t error) bool           { return t == e.loai }
func (e loiGio) UserMessage() string       { return e.msg }
func (e loiGio) MaLoi() string             { return e.ma }
func (e loiGio) ChiTietLoi() []httpx.CapKV { return e.chiTiet }

// errQuaInt4 và errDaXoa là lỗi Prisma không phải HttpException ⇒ 500:
// expectedVersion ngoài int4 (NB-117), delete không thấy dòng (P2025, NB-116).
var (
	errQuaInt4 = errors.New("cart: expectedVersion ngoài int4")
	errDaXoa   = errors.New("cart: dòng giỏ đã bị xoá (P2025)")
)

func soKV(key string, v int64) httpx.CapKV {
	return httpx.CapKV{Key: key, GiaTri: json.RawMessage(strconv.FormatInt(v, 10))}
}

func chuoiKV(key, v string) httpx.CapKV {
	return httpx.CapKV{Key: key, GiaTri: jsjson.AppendChuoi(nil, v)}
}

func loiKhongCoDong(itemID string) loiGio {
	return loiGio{loai: httpx.ErrNotFound, ma: "CART_ITEM_NOT_FOUND", msg: "CartItem " + itemID + " not found"}
}

func loiGioNguoiKhac() loiGio {
	return loiGio{loai: httpx.ErrForbidden, ma: "CART_FORBIDDEN", msg: "Access denied to this cart"}
}

func loiGioKhoa(id uuid.UUID, status string) loiGio {
	return loiGio{loai: httpx.ErrConflict, ma: "CART_LOCKED",
		msg:     fmt.Sprintf("Cart %s is in status %s and cannot be modified", id, status),
		chiTiet: []httpx.CapKV{chuoiKV("cartId", id.String()), chuoiKV("currentStatus", status)}}
}

func loiKhongSKU(id string) loiGio {
	return loiGio{loai: httpx.ErrNotFound, ma: "SKU_NOT_FOUND", msg: "SKU " + id + " not found"}
}

// loiSKU: SKU, sản phẩm hay shop không còn bán (mã và thông điệp của
// skuBan.loiBan).
func loiSKU(ma, msg string) loiGio { return loiGio{loai: httpx.ErrBadRequest, ma: ma, msg: msg} }

func loiSoLuong(nhan int64) loiGio {
	return loiGio{loai: httpx.ErrBadRequest, ma: "QUANTITY_INVALID", msg: "Quantity must be an integer in [1, 99]",
		chiTiet: []httpx.CapKV{soKV("received", nhan)}}
}

func loiQuaSoDong(dangCo int64) loiGio {
	return loiGio{loai: httpx.ErrBadRequest, ma: "ITEM_LIMIT_EXCEEDED", msg: "Cart cannot exceed 100 distinct items",
		chiTiet: []httpx.CapKV{soKV("limit", soDongToiDa), soKV("current", dangCo)}}
}

func loiHetHang(con int32) loiGio {
	return loiGio{loai: httpx.ErrConflict, ma: maHetHang, msg: msgHetHang,
		chiTiet: []httpx.CapKV{soKV("available", int64(con))}}
}

func loiPhienBan() loiGio {
	return loiGio{loai: httpx.ErrConflict, ma: "CART_ITEM_VERSION_CONFLICT",
		msg: "Cart item has been modified by another process"}
}
