// internal/search/dto_search.go
//
// DTO của GET /api/v1/search (spec SP1 §13.B "DTO"; KS1d Sr §2): schema theo
// SearchQueryDto dưới ValidationPipe toàn cục của Nest, và giá trị đã ép kiểu
// mà service, body ES, FTS, search_log và khoá cache dùng chung.
package search

import "github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"

// Giá trị khởi tạo của lớp SearchQueryDto (dto/search-query.dto.ts:56, 67):
// ValidationPipe (transform) giữ chúng khi field vắng.
const (
	sapXepMacDinh = "relevance"
	soMucMacDinh  = 24
)

// schemaTimKiem là SearchQueryDto (dto/search-query.dto.ts:15-68). Field theo
// thứ tự khai báo; trong một field, decorator viết DƯỚI báo trước (bỏ @Type,
// @IsOptional):
//   - q KHÔNG @IsOptional (BatBuoc): vắng vẫn chạy mọi check trên undefined ⇒
//     `Query contains unsupported characters`;
//   - không có @Max ở limit, minPrice, maxPrice, rating (NB-010); category và
//     shopId không kiểm UUID;
//   - IsString của q, category, shopId, cursor không bao giờ là msg[0] (mảng
//     đã trượt Matches hay MaxLength đứng trước) nhưng vẫn khai cho đủ DTO.
//
// Lớp ký tự của Matches là bảng sinh từ V8 (jsquery.QueryAnToan, S37), độ dài
// đếm như validator.isLength (jsquery.DoDaiIsLength). Bản sao để kiểm jsquery
// ở internal/platform/jsquery/schema_test.go; cả hai chạy trên cùng corpus
// Node (TestDocTimKiem_KhopCorpusNest ở đây kiểm bản thật).
var schemaTimKiem = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "q", BatBuoc: true, Checks: []jsquery.Check{
		jsquery.Matches(jsquery.QueryAnToan, "Query contains unsupported characters"),
		jsquery.MaxLength(100, "q must be shorter than or equal to 100 characters"),
		jsquery.IsString("q must be a string"),
	}},
	{Name: "category", Checks: []jsquery.Check{
		jsquery.MaxLength(64, "category must be shorter than or equal to 64 characters"),
		jsquery.IsString("category must be a string"),
	}},
	{Name: "minPrice", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Min(0, "minPrice must not be less than 0"),
		jsquery.IsInt("minPrice must be an integer number"),
	}},
	{Name: "maxPrice", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Min(0, "maxPrice must not be less than 0"),
		jsquery.IsInt("maxPrice must be an integer number"),
	}},
	{Name: "rating", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Min(1, "rating must not be less than 1"),
		jsquery.IsInt("rating must be an integer number"),
	}},
	{Name: "shopId", Checks: []jsquery.Check{
		jsquery.MaxLength(64, "shopId must be shorter than or equal to 64 characters"),
		jsquery.IsString("shopId must be a string"),
	}},
	{Name: "isFlashSale", Conv: jsquery.ConvToBoolean, Checks: []jsquery.Check{
		jsquery.IsBoolean("isFlashSale must be a boolean value"),
	}},
	{Name: "sort", Checks: []jsquery.Check{jsquery.IsEnum(
		"sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating",
		"relevance", "sold", "price_asc", "price_desc", "newest", "rating")}},
	{Name: "cursor", Checks: []jsquery.Check{
		jsquery.MaxLength(500, "cursor must be shorter than or equal to 500 characters"),
		jsquery.IsString("cursor must be a string"),
	}},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}},
}}

// timKiemDTO là instance SearchQueryDto sau ValidationPipe (transform: true),
// kể cả giá trị khởi tạo của lớp. Tên field là tên field của Nest viết hoa chữ
// đầu (shopId thành ShopID theo quy ước Go).
//
// Con trỏ nil = undefined (field vắng); con trỏ tới "" = chuỗi rỗng có mặt.
// Nest phân biệt hai thứ đó ở chỗ khác nhau:
//   - body ES (`if (dto.category)`), FTS: "" như vắng — không lọc, không
//     search_after;
//   - filters_hash (JSON.stringify bỏ undefined): `category: ""` vẫn có mặt;
//   - khoá cache (`v ??` chuỗi rỗng): vắng, "" và null như nhau.
//
// Số là float64 như number của JS: đã qua IsInt nên là số nguyên hữu hạn,
// kể cả -0 (minPrice=-0 qua Min(0)), 1e21 hay 2^63 (không @Max). isFlashSale
// là @ToBoolean() (Nest 475ac71): true/1, false/0 sau trim + hạ chữ; khác ⇒ 400.
type timKiemDTO struct {
	Q           string
	Category    *string
	MinPrice    *float64
	MaxPrice    *float64
	Rating      *float64
	ShopID      *string
	IsFlashSale *bool
	Sort        string  // luôn có: mặc định sapXepMacDinh
	Cursor      *string // "" có mặt khi `cursor=`
	Limit       float64 // luôn có: mặc định soMucMacDinh
}

// docTimKiem kiểm query (jsquery.Parse của r.URL.RawQuery NGUYÊN VĂN) như
// ValidationPipe rồi dựng timKiemDTO với giá trị khởi tạo của lớp. q nguyên
// văn: không trim, không NFC. Lỗi là 400 msg[0] của Nest (errors.Is
// httpx.ErrBadRequest, UserMessage) — cùng kiểu lỗi mà docSuggest trả.
func docTimKiem(q jsquery.Query) (timKiemDTO, error) {
	v, err := schemaTimKiem.Validate(q)
	if err != nil {
		return timKiemDTO{}, err
	}
	chuoi := func(ten string) *string {
		if !v.Has(ten) {
			return nil
		}
		s := v.String(ten)
		return &s
	}
	so := func(ten string) *float64 {
		if !v.Has(ten) {
			return nil
		}
		f := v.Number(ten)
		return &f
	}
	d := timKiemDTO{
		Q:        v.String("q"),
		Category: chuoi("category"),
		MinPrice: so("minPrice"),
		MaxPrice: so("maxPrice"),
		Rating:   so("rating"),
		ShopID:   chuoi("shopId"),
		Sort:     sapXepMacDinh,
		Cursor:   chuoi("cursor"),
		Limit:    soMucMacDinh,
	}
	if v.Has("isFlashSale") {
		b := v.Bool("isFlashSale")
		d.IsFlashSale = &b
	}
	if v.Has("sort") {
		d.Sort = v.String("sort")
	}
	if v.Has("limit") {
		d.Limit = v.Number("limit")
	}
	return d, nil
}
