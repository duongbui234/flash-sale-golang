package notification

import (
	"bufio"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// testdata/tien-vi.jsonl: formatVnd của Nest chạy trên Node v24.15.0
// (scripts/probe/p-tien-vi.mjs), không sửa tay.
func TestTienVi_KhopNode(t *testing.T) {
	f, err := os.Open("testdata/tien-vi.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	n := 0
	for sc := bufio.NewScanner(f); sc.Scan(); n++ {
		var d struct{ Vao, Ra string }
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if got := tienVi(d.Vao); got != d.Ra {
			t.Errorf("tienVi(%q) = %q, Node %q", d.Vao, got, d.Ra)
		}
	}
	if n < 250 {
		t.Fatalf("corpus chỉ có %d dòng", n)
	}
}

const (
	donThu  = "01900000-0000-7000-8000-00000000d001"
	muaThu  = "5b2c0000-0000-7000-8000-000000000041"
	shopThu = "5b2c0000-0000-7000-8000-0000000000a2"
)

func donMau() donHang {
	return donHang{ID: donThu, SoDon: "ORD-20261114-0000AB", TongTien: "1234567.5000", NguoiMua: muaThu, ChuShop: shopThu}
}

func giaTri(t *testing.T, s string) jsbody.Value {
	t.Helper()
	v, err := jsbody.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// phang in một nội dung thành các dòng để so nguyên chữ.
func phang(ds []noiDung) []string {
	var ra []string
	for _, d := range ds {
		thu := "không"
		if d.Thu != nil {
			thu = d.Thu.TieuDe
		}
		ra = append(ra, d.Loai+" → "+d.NguoiNhan, d.TieuDe, d.NoiDung, vanBan(d.Metadata), "email: "+thu)
	}
	return ra
}

// Khoá nguyên chữ, người nhận, metadata và tiêu đề email của bảy loại (spec SP6 §7.2).
func TestNoiDung_BayLoai(t *testing.T) {
	than := `{"orderId":"` + donThu + `","orderNumber":"SỐ SAI","actorId":"` + muaThu + `","reason":%s,"metadata":%s}`
	don := func(reason, meta string) string {
		return strings.Replace(strings.Replace(than, "%s", reason, 1), "%s", meta, 1)
	}
	datMua := []string{
		"ORDER_PLACED → " + muaThu, "Đơn hàng #ORD-20261114-0000AB đã đặt thành công", "Cảm ơn bạn! Tổng tiền: 1.234.567,5 ₫.",
		"{orderId:" + donThu + ",link:/orders/" + donThu + "}", "email: [FlashSale] Đơn #ORD-20261114-0000AB đã đặt",
		"SELLER_NEW_ORDER → " + shopThu, "Đơn hàng mới #ORD-20261114-0000AB", "Tổng giá trị: 1.234.567,5 ₫",
		"{orderId:" + donThu + ",link:/dashboard/orders/" + donThu + "}", "email: không",
	}
	metaMua := "{orderId:" + donThu + ",link:/orders/" + donThu + "}"
	for _, c := range []struct {
		khoa, than string
		muon       []string
	}{
		{"order.placed", don("null", "null"), datMua},
		{"flash-sale.order.placed", `{"orderId":"` + donThu + `","userId":"x","totalPrice":"5"}`, datMua},
		{"order.paid", don("null", "null"), []string{"ORDER_PAID → " + muaThu, "Đã thanh toán đơn #ORD-20261114-0000AB", "Tổng tiền: 1.234.567,5 ₫", metaMua,
			"email: [FlashSale] Đã thanh toán đơn #ORD-20261114-0000AB"}},
		{"order.shipped", don("null", `{"trackingNumber":"VN123"}`), []string{"ORDER_SHIPPED → " + muaThu, "Đơn #ORD-20261114-0000AB đang được giao", "Mã vận đơn: VN123.", metaMua,
			"email: [FlashSale] Đơn #ORD-20261114-0000AB đang được giao"}},
		{"order.shipped", don("null", "null"), []string{"ORDER_SHIPPED → " + muaThu, "Đơn #ORD-20261114-0000AB đang được giao", "", metaMua,
			"email: [FlashSale] Đơn #ORD-20261114-0000AB đang được giao"}},
		{"order.delivered", don("null", "null"), []string{"ORDER_DELIVERED → " + muaThu, "Đơn #ORD-20261114-0000AB đã giao",
			"Cảm ơn bạn đã mua sắm! Nếu hài lòng, để lại đánh giá.", metaMua, "email: không"}},
		{"order.cancelled", don(`"Đổi ý"`, "null"), []string{"ORDER_CANCELLED → " + muaThu, "Đơn #ORD-20261114-0000AB đã hủy", "Lý do: Đổi ý", metaMua,
			"email: [FlashSale] Đơn #ORD-20261114-0000AB đã hủy"}},
		{"order.cancelled", don(`"  "`, "null"), []string{"ORDER_CANCELLED → " + muaThu, "Đơn #ORD-20261114-0000AB đã hủy", "", metaMua,
			"email: [FlashSale] Đơn #ORD-20261114-0000AB đã hủy"}},
		{"refund.approved", `{"refundRequestId":"r-1","orderId":"` + donThu + `","buyerId":"x","amount":"50000.0000"}`, []string{"REFUND_APPROVED → " + muaThu,
			"Hoàn tiền đơn #ORD-20261114-0000AB", "Số tiền: 50.000 ₫ đã được hoàn.", "{refundId:r-1,link:/orders/" + donThu + "}",
			"email: [FlashSale] Hoàn tiền đơn #ORD-20261114-0000AB thành công"}},
		{"refund.approved", `{"orderId":"` + donThu + `"}`, []string{"REFUND_APPROVED → " + muaThu,
			"Hoàn tiền đơn #ORD-20261114-0000AB", "", "{link:/orders/" + donThu + "}",
			"email: [FlashSale] Hoàn tiền đơn #ORD-20261114-0000AB thành công"}},
	} {
		if co := phang(soanDon(c.khoa, giaTri(t, c.than), donMau())); !slices.Equal(co, c.muon) {
			t.Errorf("%s %s:\n%q\nmuốn\n%q", c.khoa, c.than, co, c.muon)
		}
	}
	for _, khoa := range []string{"payment.failed", "refund.requested", "review.replied", "", "order.placed.x"} {
		if co := soanDon(khoa, giaTri(t, `{}`), donMau()); len(co) != 0 || laKhoaDon(khoa) {
			t.Errorf("%q không thuộc nhóm đơn hàng mà ra %q", khoa, phang(co))
		}
	}
}

// Chủ shop mua của chính mình chỉ nhận bản người mua; đơn không có người mua hay shop đã
// mất thì chỉ còn phần có người nhận.
func TestNoiDung_NguoiNhan(t *testing.T) {
	loai := func(d donHang, khoa string) []string {
		var ra []string
		for _, x := range soanDon(khoa, giaTri(t, `{}`), d) {
			ra = append(ra, x.Loai+"→"+x.NguoiNhan)
		}
		return ra
	}
	tuMua, khongMua, khongShop := donMau(), donMau(), donMau()
	tuMua.ChuShop, khongMua.NguoiMua, khongShop.ChuShop = muaThu, "", ""
	if co := loai(tuMua, "order.placed"); !slices.Equal(co, []string{"ORDER_PLACED→" + muaThu}) {
		t.Errorf("chủ shop tự mua: %q", co)
	}
	if co := loai(khongMua, "order.placed"); !slices.Equal(co, []string{"SELLER_NEW_ORDER→" + shopThu}) {
		t.Errorf("không có người mua: %q", co)
	}
	if co := loai(khongShop, "order.placed"); !slices.Equal(co, []string{"ORDER_PLACED→" + muaThu}) {
		t.Errorf("không có chủ shop: %q", co)
	}
	if co := loai(khongMua, "order.paid"); len(co) != 0 {
		t.Errorf("không có người mua: %q", co)
	}
}

func TestLyDoHuy(t *testing.T) {
	for _, c := range []struct{ lyDo, nguoiDoi, want string }{
		{"auto-cancel-timeout", "SYSTEM", "Quá hạn thanh toán"},
		{"Payment timeout 15 phút", "SYSTEM", "Quá hạn thanh toán"},
		{"Payment failed: code=24", "SYSTEM", "Thanh toán không thành công"},
		{"user-cancel", muaThu, "Bạn đã huỷ đơn"},
		{"user-cancel", strings.ToUpper(muaThu), "Bạn đã huỷ đơn"},
		{"user-cancel", "khac", "Quản trị viên đã huỷ đơn"},
		{"user-cancel", "", "Quản trị viên đã huỷ đơn"},
		{"Đặt nhầm size", muaThu, "Đặt nhầm size"},
		{"payment failed vì thẻ", muaThu, "payment failed vì thẻ"},
		{"  ", muaThu, ""},
		{"", "", ""},
	} {
		if got := lyDoHuy(c.lyDo, c.nguoiDoi, muaThu); got != c.want {
			t.Errorf("lyDoHuy(%q, %q) = %q, muốn %q", c.lyDo, c.nguoiDoi, got, c.want)
		}
	}
}

// Chữ khách gõ hiện nguyên trong app, còn trong email thì escape.
func TestNoiDung_ChuKhachGo(t *testing.T) {
	lyDo := "<script>alert('x')</script>\nxuống dòng & \"nháy\" 😀" + strings.Repeat("dài ", 100)
	j, _ := json.Marshal(lyDo)
	ds := soanDon("order.cancelled", giaTri(t, `{"orderId":"`+donThu+`","reason":`+string(j)+`}`), donMau())
	if len(ds) != 1 || ds[0].NoiDung != "Lý do: "+strings.TrimSpace(lyDo) {
		t.Fatalf("trong app: %q", phang(ds))
	}
	html, err := ds[0].Thu.HTML("https://shop.test")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") || !strings.Contains(html, "&amp; ") {
		t.Errorf("email không escape:\n%s", html)
	}
}

// Năm email: chữ, tiền, nút trỏ đủ id đơn, link cài đặt, và chỗ trống khi thiếu dữ liệu.
func TestThu_NamMau(t *testing.T) {
	don := `<a href="https://shop.test/orders/` + donThu + `" style="color:#0066cc">`
	for _, c := range []struct {
		khoa, than string
		co, khong  []string
	}{
		{"order.placed", `{}`, []string{"<title>[FlashSale] Đơn #ORD-20261114-0000AB đã đặt</title>", "<p>Xin chào bạn,</p>", "<strong>#ORD-20261114-0000AB</strong> của bạn đã được đặt thành công",
			"Tổng giá trị: <strong>1.234.567,5 ₫</strong>", don + "Xem chi tiết đơn hàng →</a>"}, nil},
		{"order.paid", `{}`, []string{"đã được thanh toán thành công", "Tổng tiền: <strong>1.234.567,5 ₫</strong>", don + "Xem chi tiết đơn hàng →</a>"}, nil},
		{"order.shipped", `{"metadata":{"trackingNumber":"VN<1>"}}`, []string{"đã được giao cho đơn vị vận chuyển", "Mã vận đơn: <code>VN&lt;1&gt;</code>", don + "Theo dõi đơn hàng →</a>"}, []string{"Dự kiến"}},
		{"order.shipped", `{}`, []string{don}, []string{"Mã vận đơn", "Dự kiến"}},
		{"order.cancelled", `{"reason":"auto-cancel-timeout"}`, []string{"đã bị hủy", "<p>Lý do: Quá hạn thanh toán</p>", don + "Xem chi tiết đơn hàng →</a>"}, nil},
		{"order.cancelled", `{}`, []string{don}, []string{"Lý do"}},
		{"refund.approved", `{"amount":"50000"}`, []string{"Yêu cầu hoàn tiền cho đơn hàng <strong>#ORD-20261114-0000AB</strong> đã được duyệt", "Số tiền <strong>50.000 ₫</strong> đã được hoàn vào tài khoản của bạn",
			don + "Xem chi tiết →</a>"}, nil},
		{"refund.approved", `{}`, []string{don}, []string{"Số tiền"}},
	} {
		ds := soanDon(c.khoa, giaTri(t, c.than), donMau())
		if len(ds) == 0 || ds[0].Thu == nil {
			t.Fatalf("%s không có email", c.khoa)
		}
		html, err := ds[0].Thu.HTML("https://shop.test")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range append(c.co, `<a href="https://shop.test/settings/notifications">cài đặt thông báo</a>`, "<!doctype html>") {
			if !strings.Contains(html, s) {
				t.Errorf("%s %s thiếu %q:\n%s", c.khoa, c.than, s, html)
			}
		}
		for _, s := range append(c.khong, "undefined", "ZgotmplZ", "<no value>") {
			if strings.Contains(html, s) {
				t.Errorf("%s %s thừa %q:\n%s", c.khoa, c.than, s, html)
			}
		}
	}
}
