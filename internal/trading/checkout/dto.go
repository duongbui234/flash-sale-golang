// Package checkout port module checkout của Nest (backend/src/modules/checkout,
// oracle 3ed244e): POST /checkout và POST /checkout/preview-discount.
package checkout

import (
	"slices"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
)

// schemaXemTruoc là PreviewDiscountDto. Check đứng theo thứ tự class-validator
// báo lỗi, khoá bằng testdata/dto.jsonl.
var schemaXemTruoc = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "couponCodes", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.EachIsStringThan("each value in couponCodes must be a string"),
		jsquery.ArrayMaxSizeThan(20, "couponCodes must contain no more than 20 elements"),
		jsquery.IsArrayThan("couponCodes must be an array"),
	}},
}}

// schemaDiaChi là ShippingAddressDto.
var schemaDiaChi = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "recipientName", Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(100, "recipientName tối đa 100 ký tự"),
		jsquery.IsNotEmptyThan("recipientName không được rỗng"),
		jsquery.IsStringThan("recipientName phải là chuỗi"),
	}},
	{Name: "recipientPhone", Checks: []jsquery.CheckThan{
		jsquery.MatchesThan(laSoDienThoai, "recipientPhone phải là số điện thoại VN hợp lệ (10 số, bắt đầu bằng 0)"),
		jsquery.IsStringThan("recipientPhone must be a string"),
	}},
	chuoiKhongRong("provinceCode"),
	{Name: "districtCode", Optional: true, Checks: []jsquery.CheckThan{jsquery.IsStringThan("districtCode must be a string")}},
	chuoiKhongRong("wardCode"),
	{Name: "addressLine", Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(255, "addressLine must be shorter than or equal to 255 characters"),
		jsquery.IsNotEmptyThan("addressLine should not be empty"),
		jsquery.IsStringThan("addressLine must be a string"),
	}},
	{Name: "note", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(500, "note must be shorter than or equal to 500 characters"),
		jsquery.IsStringThan("note must be a string"),
	}},
}}

func chuoiKhongRong(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Checks: []jsquery.CheckThan{
		jsquery.IsNotEmptyThan(ten + " should not be empty"), jsquery.IsStringThan(ten + " must be a string"),
	}}
}

// laSoDienThoai là /^0\d{9}$/ trên đơn vị UTF-16.
func laSoDienThoai(u []uint16) bool {
	return len(u) == 10 && u[0] == '0' && !slices.ContainsFunc(u, func(c uint16) bool { return c < '0' || c > '9' })
}

// schemaDatHang là CheckoutDto. shippingAddress không @IsDefined: vắng hẳn vẫn
// qua (rồi 500 khi ghi đơn), và mảng địa chỉ cũng qua, như Nest.
var schemaDatHang = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "shippingAddress", Nested: &schemaDiaChi, NestedDon: true},
	{Name: "couponCode", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(50, "couponCode must be shorter than or equal to 50 characters"),
		jsquery.IsStringThan("couponCode must be a string"),
	}},
	schemaXemTruoc.Fields[0], // couponCodes: cùng bộ kiểm với PreviewDiscountDto
}}

// yeuCauDatHang là CheckoutDto. DiaChi giữ giá trị JS, Undefined khi vắng.
type yeuCauDatHang struct {
	DiaChi jsbody.Value
	Ma     *string // couponCode (cũ); nil khi vắng hay null
	CacMa  []string
}

func yeuCauDatHangTu(t jsquery.Than) yeuCauDatHang {
	y := yeuCauDatHang{DiaChi: t.Lay("shippingAddress"), CacMa: chuoiCua(t.Lay("couponCodes"))}
	if v := t.Lay("couponCode"); v.Kieu() == jsbody.KieuChuoi {
		s := v.ChuoiUTF8()
		y.Ma = &s
	}
	return y
}

func chuoiCua(v jsbody.Value) []string {
	var ra []string
	for _, x := range v.Mang() {
		ra = append(ra, x.ChuoiUTF8())
	}
	return ra
}

// moiMa: couponCodes rồi couponCode khi khác rỗng.
func (y yeuCauDatHang) moiMa() []string {
	if y.Ma == nil || *y.Ma == "" {
		return y.CacMa
	}
	return append(slices.Clone(y.CacMa), *y.Ma)
}

// Don là một đơn vừa đặt: đơn thô của Prisma kèm dòng hàng.
type Don = order.Don[order.Dong]

// KetQuaDatHang là CheckoutResult.
type KetQuaDatHang struct {
	GroupID     uuid.UUID `json:"groupId"`
	Orders      []Don     `json:"orders"`
	TotalAmount string    `json:"totalAmount"` // bốn chữ số thập phân
}

// XemTruoc là thân trả lời của preview-discount, đúng thứ tự key. Tiền là
// Decimal.toString() của Nest.
type XemTruoc struct {
	PerOrder      []DonXemTruoc `json:"perOrder"` // luôn non-nil
	Breakdown     ChiaTheoLoai  `json:"breakdown"`
	TotalDiscount string        `json:"totalDiscount"`
	FinalAmount   string        `json:"finalAmount"`
	Warnings      []string      `json:"warnings"` // luôn non-nil
	Blocking      []string      `json:"blocking"` // luôn non-nil
}

type DonXemTruoc struct {
	ShopID      uuid.UUID `json:"shopId"`
	Discount    string    `json:"discount"`
	ShippingFee string    `json:"shippingFee"`
}

type ChiaTheoLoai struct {
	Platform string       `json:"platform"`
	Shop     TienTheoShop `json:"shop"`
	Shipping string       `json:"shipping"`
}

// TienTheoShop là object {shopId: tiền} giữ thứ tự chèn như object JS.
type TienTheoShop []TienShop

type TienShop struct{ ShopID, Tien string }

// MarshalJSON: rỗng ⇒ {}.
func (ds TienTheoShop) MarshalJSON() ([]byte, error) {
	out := []byte{'{'}
	for i, d := range ds {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(jsjson.AppendChuoi(out, d.ShopID), ':')
		out = jsjson.AppendChuoi(out, d.Tien)
	}
	return append(out, '}'), nil
}
