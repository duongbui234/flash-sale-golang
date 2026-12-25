// Package checkout port module checkout của Nest (backend/src/modules/checkout,
// oracle 3ed244e). Lát 3 chặng A: POST /checkout/preview-discount.
package checkout

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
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
