// internal/catalog/product/dto.go
package product

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// ViewDTO là 25 key của một dòng catalog.product_view, theo ĐÚNG thứ tự model
// Prisma (product-view.prisma; KS1b mảng detail §3.2, đã probe Object.keys):
// item của GET /api/v1/products (listing, spec SP1 §12.B; KS1c mảng listing
// §3, probe HTTP) và 25 key đầu của Detail. Một struct cho cả hai route, để
// item listing và detail không lệch nhau được.
//
//   - KHÔNG field nào omitempty: Prisma trả null cho cột NULL, key vẫn có mặt.
//   - Decimal (minPrice, maxPrice, avgRating, flashSalePrice): Prisma.Decimal
//     qua JSON.stringify là CHUỖI đã cắt số 0 cuối ("199000", "1500.5", "4.5")
//     — service đổi bằng String() của shopspring; NULL ⇒ nil ⇒ null. Để kiểu
//     *string thay vì decimal.NullDecimal: MarshalJSON của shopspring phụ thuộc
//     biến toàn cục decimal.MarshalJSONWithoutQuotes.
//   - SkuAttributes: jsonb đã qua jsjson.Normalize (thứ tự key và số như
//     JSON.parse/JSON.stringify); cột NULL ⇒ null.
//   - CategoryPath: luôn non-nil ⇒ [] chứ không null.
//   - Thời gian: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type ViewDTO struct {
	ID             uuid.UUID       `json:"id"`
	Name           string          `json:"name"`
	Status         int32           `json:"status"`
	Deleted        int32           `json:"deleted"`
	ShopID         uuid.UUID       `json:"shopId"`
	ShopName       string          `json:"shopName"`
	CategoryID     *uuid.UUID      `json:"categoryId"`
	MinPrice       *string         `json:"minPrice"`
	MaxPrice       *string         `json:"maxPrice"`
	TotalStock     int32           `json:"totalStock"`
	SkuCount       int32           `json:"skuCount"`
	AvgRating      *string         `json:"avgRating"`
	ReviewCount    int32           `json:"reviewCount"`
	IsFlashSale    bool            `json:"isFlashSale"`
	FlashSalePrice *string         `json:"flashSalePrice"`
	FlashSaleStock *int32          `json:"flashSaleStock"`
	Slug           *string         `json:"slug"`
	Description    *string         `json:"description"`
	ThumbnailURL   *string         `json:"thumbnailUrl"`
	SoldCount      int32           `json:"soldCount"`
	SkuAttributes  json.RawMessage `json:"skuAttributes"`
	CategoryPath   []uuid.UUID     `json:"categoryPath"`
	CreatedAt      httpx.Time      `json:"createdAt"`
	UpdatedAt      httpx.Time      `json:"updatedAt"`
	ViewedAt       httpx.Time      `json:"viewedAt"`
}

// Detail là data của GET /api/v1/products/{idOrSlug} (spec SP1 §11.B): handler
// của Nest trả `{...view, attributes, skus}` (product.controller.ts:109-113),
// nên có ĐÚNG 27 key: 25 key của ViewDTO, rồi attributes, skus. Không thêm key
// nào khác (không có starDistribution).
//
// ViewDTO nhúng KHÔNG tag: encoding/json trải field của struct nhúng tại chỗ,
// theo thứ tự khai báo, nên byte của detail như trước khi tách ViewDTO.
// Attributes, Skus luôn non-nil ⇒ [] chứ không null.
type Detail struct {
	ViewDTO
	Attributes []Attribute `json:"attributes"`
	Skus       []Sku       `json:"skus"`
}

// Attribute là một phần tử của attributes: 4 cột của model ProductAttribute
// rồi quan hệ values (luôn non-nil).
type Attribute struct {
	ID        uuid.UUID        `json:"id"`
	ProductID uuid.UUID        `json:"productId"`
	Name      string           `json:"name"`
	Position  int32            `json:"position"`
	Values    []AttributeValue `json:"values"`
}

// AttributeValue là một phần tử của attributes[].values.
type AttributeValue struct {
	ID          uuid.UUID `json:"id"`
	AttributeID uuid.UUID `json:"attributeId"`
	Value       string    `json:"value"`
	Position    int32     `json:"position"`
}

// Sku là một phần tử của skus: 9 cột của model ProductSku rồi quan hệ
// inventory. Price, OriginalPrice là chuỗi Decimal như ở Detail. Attributes là
// jsonb NOT NULL đã qua jsjson.Normalize. Inventory nil ⇒ null (SKU chưa có
// dòng tồn kho).
type Sku struct {
	ID            uuid.UUID       `json:"id"`
	ProductID     uuid.UUID       `json:"productId"`
	Sku           string          `json:"sku"`
	Price         string          `json:"price"`
	OriginalPrice string          `json:"originalPrice"`
	CurrencyCode  string          `json:"currencyCode"`
	Attributes    json.RawMessage `json:"attributes"`
	Status        int32           `json:"status"`
	SoldCount     int32           `json:"soldCount"`
	Inventory     *Inventory      `json:"inventory"`
}

// Inventory là skus[].inventory: 10 cột của model Inventory.
type Inventory struct {
	ID                uuid.UUID  `json:"id"`
	SkuID             uuid.UUID  `json:"skuId"`
	TotalStock        int32      `json:"totalStock"`
	ReservedStock     int32      `json:"reservedStock"`
	IsFlashSale       bool       `json:"isFlashSale"`
	FlashSaleStock    int32      `json:"flashSaleStock"`
	FlashSaleReserved int32      `json:"flashSaleReserved"`
	FlashSaleSold     int32      `json:"flashSaleSold"`
	CreatedAt         httpx.Time `json:"createdAt"`
	UpdatedAt         httpx.Time `json:"updatedAt"`
}

// schemaBoLoc là ListProductsDto extends CursorPaginationDto
// (product/dto/list-products.dto.ts, shared/dto/cursor-pagination.dto.ts)
// dưới ValidationPipe toàn cục của Nest (spec SP1 §12.B mục Query; KS1c mảng
// listing §1 và mảng "Decode query…" §4.2): field của lớp con trước
// (categoryId → shopId → isFlashSale → minPrice → maxPrice → sort), field kế
// thừa sau (cursor → limit); trong một field, decorator viết DƯỚI báo lỗi
// trước (bỏ @Type, @IsOptional, @Transform). @Transform (chuỗi rỗng ⇒
// undefined) của categoryId, shopId là EmptyToUndefined. Test của jsquery giữ bản sao
// (schemaProducts) để kiểm chính jsquery; corpus Node thật khoá cả hai bản
// (TestDocBoLoc_KhopCorpusNest ở đây).
var schemaBoLoc = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "categoryId", EmptyToUndefined: true, Checks: []jsquery.Check{jsquery.IsUUIDAll("categoryId phải là UUID hợp lệ")}},
	{Name: "shopId", EmptyToUndefined: true, Checks: []jsquery.Check{jsquery.IsUUIDAll("shopId phải là UUID hợp lệ")}},
	{Name: "isFlashSale", Conv: jsquery.ConvToBoolean, Checks: []jsquery.Check{jsquery.IsBoolean("isFlashSale must be a boolean value")}},
	{Name: "minPrice", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{jsquery.IsPositive("minPrice must be a positive number")}},
	{Name: "maxPrice", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{jsquery.IsPositive("maxPrice must be a positive number")}},
	{Name: "sort", Checks: []jsquery.Check{jsquery.IsEnum(
		"sort must be one of the following values: recent, popular, price_asc, price_desc",
		"recent", "popular", "price_asc", "price_desc")}},
	{Name: "cursor", Checks: []jsquery.Check{jsquery.IsString("Cursor phải là chuỗi")}},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(100, "Số records tối đa là 100"),
		jsquery.Min(1, "Số records tối thiểu là 1"),
		jsquery.IsInt("Số records phải là số nguyên"),
	}},
}}

// BoLoc là ListProductsDto sau ValidationPipe, kèm giá trị mặc định của lớp
// (sort = 'recent', limit = 20). Con trỏ nil = field vắng, hay categoryId=,
// shopId= rỗng: findAllCursor khi đó không đặt predicate tương ứng
// (product-view.repository.ts:26-40).
type BoLoc struct {
	CategoryID  *string  // đã qua IsUUIDAll, NGUYÊN VĂN: chữ HOA, UUID nil, UUID max giữ nguyên
	ShopID      *string  // như CategoryID
	IsFlashSale *bool    // @ToBoolean(): true/1, false/0 (trim, hạ chữ); khác ⇒ 400; false vẫn LỌC
	MinPrice    *float64 // Number(chuỗi) > 0; Infinity, 1e400 ⇒ +Inf
	MaxPrice    *float64 // như MinPrice; store so với min_price
	Sort        string   // recent | popular | price_asc | price_desc
	Cursor      string   // chuỗi thô; "" (vắng hoặc `cursor=`) ⇒ trang 1
	Limit       int      // 1…100
}

// docBoLoc kiểm query (đã Parse từ r.URL.RawQuery nguyên văn) như
// ValidationPipe rồi đặt mặc định của lớp. Lỗi là 400 msg[0] của Nest
// (errors.Is httpx.ErrBadRequest, UserMessage).
func docBoLoc(q jsquery.Query) (BoLoc, error) {
	v, err := schemaBoLoc.Validate(q)
	if err != nil {
		return BoLoc{}, err
	}
	b := BoLoc{Sort: "recent", Limit: 20}
	if v.Has("categoryId") {
		s := v.String("categoryId")
		b.CategoryID = &s
	}
	if v.Has("shopId") {
		s := v.String("shopId")
		b.ShopID = &s
	}
	if v.Has("isFlashSale") {
		f := v.Bool("isFlashSale")
		b.IsFlashSale = &f
	}
	if v.Has("minPrice") {
		n := v.Number("minPrice")
		b.MinPrice = &n
	}
	if v.Has("maxPrice") {
		n := v.Number("maxPrice")
		b.MaxPrice = &n
	}
	if v.Has("sort") {
		b.Sort = v.String("sort")
	}
	if v.Has("cursor") {
		b.Cursor = v.String("cursor")
	}
	if v.Has("limit") {
		b.Limit = int(v.Number("limit"))
	}
	return b, nil
}

// TrangSanPham là data của GET /api/v1/products: `{...result, hasMore}` của
// ProductController.findAll (product.controller.ts:57-74) — ĐÚNG 3 key theo
// thứ tự items, nextCursor, hasMore (KS1c mảng listing §3, C5); không có
// total. Items luôn non-nil ⇒ [] chứ không null; NextCursor nil ⇒ null, key
// vẫn có mặt; HasMore = NextCursor != nil.
type TrangSanPham struct {
	Items      []ViewDTO `json:"items"`
	NextCursor *string   `json:"nextCursor"`
	HasMore    bool      `json:"hasMore"`
}
