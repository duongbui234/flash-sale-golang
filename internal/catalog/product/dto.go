// internal/catalog/product/dto.go
package product

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Detail là data của GET /api/v1/products/{idOrSlug} (spec SP1 §11.B): handler
// của Nest trả `{...view, attributes, skus}` (product.controller.ts:109-113),
// nên có ĐÚNG 27 key: 25 key của view theo thứ tự model Prisma
// (product-view.prisma; KS1b mảng detail §3.2, đã probe Object.keys), rồi
// attributes, skus. Không thêm key nào khác (không có starDistribution).
//
//   - KHÔNG field nào omitempty: Prisma trả null cho cột NULL, key vẫn có mặt.
//   - Decimal (minPrice, maxPrice, avgRating, flashSalePrice): Prisma.Decimal
//     qua JSON.stringify là CHUỖI đã cắt số 0 cuối ("199000", "1500.5", "4.5")
//     — service đổi bằng String() của shopspring; NULL ⇒ nil ⇒ null. Để kiểu
//     *string thay vì decimal.NullDecimal: MarshalJSON của shopspring phụ thuộc
//     biến toàn cục decimal.MarshalJSONWithoutQuotes.
//   - SkuAttributes: jsonb đã qua jsjson.Normalize (thứ tự key và số như
//     JSON.parse/JSON.stringify); cột NULL ⇒ null.
//   - CategoryPath, Attributes, Skus: luôn non-nil ⇒ [] chứ không null.
//   - Thời gian: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Detail struct {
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
	Attributes     []Attribute     `json:"attributes"`
	Skus           []Sku           `json:"skus"`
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
