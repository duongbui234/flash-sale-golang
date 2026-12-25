package order

// Lỗi của Nest: mã, thông điệp và khoá thêm mà filter đưa vào details.

import (
	"errors"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

type loiDon struct {
	loai    error // sentinel httpx quyết status
	ma, msg string
	chiTiet []httpx.CapKV
}

func (e loiDon) Error() string             { return e.msg }
func (e loiDon) Is(t error) bool           { return t == e.loai }
func (e loiDon) UserMessage() string       { return e.msg }
func (e loiDon) MaLoi() string             { return e.ma }
func (e loiDon) ChiTietLoi() []httpx.CapKV { return e.chiTiet }

// errThieuUser: route có guard JWT mà không có user trong ctx — lỗi nối dây.
var errThieuUser = errors.New("order: thiếu user sau guard JWT")

func loiConTro() error {
	return loiDon{loai: httpx.ErrBadRequest, ma: "INVALID_CURSOR",
		msg: "Cursor không hợp lệ — vui lòng dùng nextCursor từ response trước"}
}

// loiPathUUID là BadRequestException của ParseUUIDPipe (không code riêng).
func loiPathUUID() error { return loiDon{loai: httpx.ErrBadRequest, msg: jsquery.MsgPathUUID} }

func loiKhongCoDon(id string) error {
	return loiDon{loai: httpx.ErrNotFound, ma: "ORDER_NOT_FOUND", msg: "Order " + id + " không tồn tại",
		chiTiet: []httpx.CapKV{{Key: "orderId", GiaTri: jsjson.AppendChuoi(nil, id)}}}
}

func loiKhongQuyenXem() error {
	return loiDon{loai: httpx.ErrForbidden, ma: "ORDER_ACCESS_DENIED", msg: "Bạn không có quyền xem order này"}
}

func loiChiNguoiMua() error {
	return loiDon{loai: httpx.ErrForbidden, ma: "ORDER_BUYER_ONLY", msg: "Chỉ buyer hoặc admin được thực hiện hành động này"}
}

func loiChiNguoiBan() error {
	return loiDon{loai: httpx.ErrForbidden, ma: "ORDER_SELLER_ONLY", msg: "Chỉ seller của shop hoặc admin được thực hiện hành động này"}
}

func loiChiSeller() error {
	return loiDon{loai: httpx.ErrForbidden, ma: "SELLER_ONLY", msg: "Chỉ seller được truy cập stats"}
}
