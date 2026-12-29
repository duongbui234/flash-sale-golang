package notification

import (
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
)

// donHang là phần của đơn mà thông báo cần, đọc từ DB: sự kiện không mang đủ số đơn, người
// mua, tổng tiền hay chủ shop (NB-170).
type donHang struct {
	ID, SoDon, TongTien string
	NguoiMua, ChuShop   string // "" ⇒ không có
}

// noiDung là một thông báo gửi cho một người.
type noiDung struct {
	Loai, NguoiNhan, TieuDe, NoiDung string
	Metadata                         realtime.Doi
	Thu                              *thuMau // nil ⇒ loại không có email
}

// khoaDon: các sự kiện của nhóm đơn hàng (spec SP6 §7.2).
var khoaDon = map[string]bool{
	"order.placed": true, "flash-sale.order.placed": true, "order.paid": true, "order.shipped": true,
	"order.delivered": true, "order.cancelled": true, "refund.approved": true,
}

func laKhoaDon(khoa string) bool { return khoaDon[khoa] }

// soanDon soạn các thông báo của một sự kiện nhóm đơn hàng, bỏ người nhận không có. Chữ
// theo template của Nest; câu nào thiếu dữ liệu thì bỏ cả câu.
func soanDon(khoa string, than jsbody.Value, d donHang) []noiDung {
	so := "#" + d.SoDon
	tong := tienVi(d.TongTien)
	mua := noiDung{NguoiNhan: d.NguoiMua, Metadata: realtime.Doi{{Khoa: "orderId", GiaTri: d.ID}, {Khoa: "link", GiaTri: "/orders/" + d.ID}}}
	thu := thuMau{du: duLieuThu{ID: d.ID, SoDon: d.SoDon, Tien: tong}}
	var ra []noiDung
	switch khoa {
	case "order.placed", "flash-sale.order.placed":
		mua.Loai, mua.TieuDe, mua.NoiDung = "ORDER_PLACED", "Đơn hàng "+so+" đã đặt thành công", "Cảm ơn bạn! Tổng tiền: "+tong+"."
		thu.mau, thu.TieuDe = "dat", "[FlashSale] Đơn "+so+" đã đặt"
		mua.Thu = &thu
		ra = append(ra, mua)
		// Bảng notifications giữ mỗi người một dòng cho mỗi sự kiện, nên chủ shop tự mua chỉ
		// nhận bản của người mua.
		if d.ChuShop != d.NguoiMua {
			ra = append(ra, noiDung{Loai: "SELLER_NEW_ORDER", NguoiNhan: d.ChuShop, TieuDe: "Đơn hàng mới " + so, NoiDung: "Tổng giá trị: " + tong,
				Metadata: realtime.Doi{{Khoa: "orderId", GiaTri: d.ID}, {Khoa: "link", GiaTri: "/dashboard/orders/" + d.ID}}})
		}
	case "order.paid":
		mua.Loai, mua.TieuDe, mua.NoiDung = "ORDER_PAID", "Đã thanh toán đơn "+so, "Tổng tiền: "+tong
		thu.mau, thu.TieuDe = "tra-tien", "[FlashSale] Đã thanh toán đơn "+so
		mua.Thu = &thu
		ra = append(ra, mua)
	case "order.shipped":
		meta, _ := than.Lay("metadata")
		thu.du.MaVanDon = strings.TrimSpace(chuoiTu(meta, "trackingNumber"))
		mua.Loai, mua.TieuDe = "ORDER_SHIPPED", "Đơn "+so+" đang được giao"
		if thu.du.MaVanDon != "" {
			mua.NoiDung = "Mã vận đơn: " + thu.du.MaVanDon + "."
		}
		thu.mau, thu.TieuDe = "giao", "[FlashSale] Đơn "+so+" đang được giao"
		mua.Thu = &thu
		ra = append(ra, mua)
	case "order.delivered":
		mua.Loai, mua.TieuDe, mua.NoiDung = "ORDER_DELIVERED", "Đơn "+so+" đã giao", "Cảm ơn bạn đã mua sắm! Nếu hài lòng, để lại đánh giá."
		ra = append(ra, mua)
	case "order.cancelled":
		thu.du.LyDo = lyDoHuy(chuoiTu(than, "reason"), chuoiTu(than, "actorId"), d.NguoiMua)
		mua.Loai, mua.TieuDe = "ORDER_CANCELLED", "Đơn "+so+" đã hủy"
		if thu.du.LyDo != "" {
			mua.NoiDung = "Lý do: " + thu.du.LyDo
		}
		thu.mau, thu.TieuDe = "huy", "[FlashSale] Đơn "+so+" đã hủy"
		mua.Thu = &thu
		ra = append(ra, mua)
	case "refund.approved":
		tien, _ := than.Lay("amount")
		thu.du.Tien = tienTu(tien)
		mua.Loai, mua.TieuDe = "REFUND_APPROVED", "Hoàn tiền đơn "+so
		if thu.du.Tien != "" {
			mua.NoiDung = "Số tiền: " + thu.du.Tien + " đã được hoàn."
		}
		mua.Metadata = realtime.Doi{{Khoa: "link", GiaTri: "/orders/" + d.ID}}
		if id := chuoiTu(than, "refundRequestId"); id != "" {
			mua.Metadata = append(realtime.Doi{{Khoa: "refundId", GiaTri: id}}, mua.Metadata...)
		}
		thu.mau, thu.TieuDe = "hoan-tien", "[FlashSale] Hoàn tiền đơn "+so+" thành công"
		mua.Thu = &thu
		ra = append(ra, mua)
	}
	co := ra[:0]
	for _, x := range ra {
		if x.NguoiNhan != "" {
			co = append(co, x)
		}
	}
	return co
}

// boThoat là escapeExpression của Handlebars. Tên sản phẩm trong thông báo bị thoát HTML dù
// giao diện hiện chữ thô: port nguyên Nest.
var boThoat = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;", "`", "&#x60;", "=", "&#x3D;")

// soanTraLoi: review.replied → REVIEW_REPLIED_BUYER, port nguyên Nest kể cả link tới trang
// không có (NB-195).
func soanTraLoi(than jsbody.Value) []noiDung {
	d := noiDung{Loai: "REVIEW_REPLIED_BUYER", NguoiNhan: chuoiTu(than, "userId"), TieuDe: "Shop đã phản hồi đánh giá của bạn", NoiDung: "Shop đã trả lời đánh giá của bạn."}
	if d.NguoiNhan == "" {
		return nil
	}
	if ten := chuoiTu(than, "productName"); ten != "" {
		d.NoiDung = `Shop đã trả lời đánh giá của bạn về sản phẩm "` + boThoat.Replace(ten) + `".`
	}
	for _, k := range []string{"reviewId", "productId"} {
		if x, _ := than.Lay(k); x.Kieu() == jsbody.KieuChuoi {
			d.Metadata = append(d.Metadata, realtime.Cap{Khoa: k, GiaTri: x.ChuoiUTF8()})
		}
	}
	d.Metadata = append(d.Metadata, realtime.Cap{Khoa: "link", GiaTri: "/reviews/" + chuoiTu(than, "reviewId")})
	return []noiDung{d}
}

// chuoiTu: giá trị chuỗi của khoá k; v không phải object hay k không phải chuỗi ⇒ "".
func chuoiTu(v jsbody.Value, k string) string {
	if x, _ := v.Lay(k); x.Kieu() == jsbody.KieuChuoi {
		return x.ChuoiUTF8()
	}
	return ""
}

// lyDoHuy đổi mã máy thành câu; chữ người huỷ gõ giữ nguyên. "user-cancel" là mã khi người
// huỷ không ghi lý do, kể cả khi admin huỷ hộ.
func lyDoHuy(lyDo, nguoiDoi, nguoiMua string) string {
	lyDo = strings.TrimSpace(lyDo)
	switch {
	case lyDo == "auto-cancel-timeout", strings.HasPrefix(lyDo, "Payment timeout"):
		return "Quá hạn thanh toán"
	case strings.HasPrefix(lyDo, "Payment failed:"):
		return "Thanh toán không thành công"
	case lyDo == "user-cancel" && strings.EqualFold(nguoiDoi, nguoiMua):
		return "Bạn đã huỷ đơn"
	case lyDo == "user-cancel":
		return "Quản trị viên đã huỷ đơn"
	}
	return lyDo
}
