package flashsale

import (
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// schemaMua là PlaceFlashSaleOrderDto. Corpus testdata/dto.jsonl ("mua") khoá
// từng byte thông điệp và thứ tự của chúng.
var schemaMua = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "skuId", Checks: []jsquery.CheckThan{jsquery.IsUUIDAllThan("skuId must be a UUID")}},
	{Name: "quantity", Checks: []jsquery.CheckThan{
		jsquery.MaxThan(100, "quantity must not be greater than 100"),
		jsquery.MinThan(1, "quantity must not be less than 1"),
		jsquery.IsIntThan("quantity must be an integer number"),
	}},
}}

// Mua là PlaceFlashSaleOrderDto đã qua kiểm. SkuID đúng chữ khách gửi: nó ghép
// vào khoá Redis, outbox và skuInfo của đơn.
type Mua struct {
	SkuID   string
	SoLuong int32
}

func docMua(t jsquery.Than) Mua {
	return Mua{SkuID: t.Lay("skuId").ChuoiUTF8(), SoLuong: int32(t.Lay("quantity").So())}
}
