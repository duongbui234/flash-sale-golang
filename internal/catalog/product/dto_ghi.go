// internal/catalog/product/dto_ghi.go
package product

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/sanitize"
)

// ── SP3 lát 3e: DTO ghi sản phẩm ────────────────────────────────────────────
//
// Bản Go của create-product.dto.ts, update-product.dto.ts, update-sku.dto.ts.
// Thứ tự check = thứ tự BÁO LỖI (decorator viết dưới đứng trước). Corpus
// testdata/dto-ghi.jsonl (scripts/probe/p-dto-product.mjs, ValidationPipe
// THẬT trên DTO của dist) khoá từng byte msg và giá trị instance.

// schemaThuocTinh là CreateAttributeDto (POST /products/:id/attributes và
// phần tử attributes của CreateProductDto).
var schemaThuocTinh = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "name", Checks: []jsquery.CheckThan{
		jsquery.IsNotEmptyThan("name should not be empty"),
		jsquery.IsStringThan("name must be a string"),
	}},
	{Name: "position", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsIntThan("position must be an integer number"),
	}},
	{Name: "values", Checks: []jsquery.CheckThan{
		jsquery.EachIsNotEmptyThan("each value in values should not be empty"),
		jsquery.EachIsStringThan("each value in values must be a string"),
		jsquery.IsArrayThan("values must be an array"),
	}},
}}

// schemaSkuMoi là CreateSkuDto (POST /products/:id/skus và phần tử skus của
// CreateProductDto).
var schemaSkuMoi = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "sku", Checks: []jsquery.CheckThan{
		jsquery.IsNotEmptyThan("sku should not be empty"),
		jsquery.IsStringThan("sku must be a string"),
	}},
	{Name: "price", Checks: []jsquery.CheckThan{
		jsquery.MinThan(0, "price must not be less than 0"),
		jsquery.IsNumberThan("price must be a number conforming to the specified constraints"),
	}},
	{Name: "originalPrice", Checks: []jsquery.CheckThan{
		jsquery.MinThan(0, "originalPrice must not be less than 0"),
		jsquery.IsNumberThan("originalPrice must be a number conforming to the specified constraints"),
	}},
	{Name: "attributes", Checks: []jsquery.CheckThan{
		jsquery.IsNotEmptyThan("attributes should not be empty"),
		jsquery.IsObjectThan("attributes must be an object"),
	}},
	{Name: "stock", Checks: []jsquery.CheckThan{
		jsquery.MinThan(0, "stock must not be less than 0"),
		jsquery.IsIntThan("stock must be an integer number"),
	}},
}}

// Ba field chung của CreateProductDto và UpdateProductDto (PartialType thêm
// @IsOptional cho mọi field).
func fieldTenMoTaDanhMuc(optional bool) []jsquery.FieldThan {
	return []jsquery.FieldThan{
		{Name: "name", Optional: optional, BienDoi: sanitize.PlainThan, Checks: []jsquery.CheckThan{
			jsquery.IsNotEmptyThan("Tên sản phẩm không được để trống"),
			jsquery.IsStringThan("name must be a string"),
		}},
		{Name: "description", Optional: true, BienDoi: sanitize.RichThan, Checks: []jsquery.CheckThan{
			jsquery.IsStringThan("description must be a string"),
		}},
		{Name: "categoryId", Optional: optional, Checks: []jsquery.CheckThan{
			jsquery.IsNotEmptyThan("Vui lòng chọn danh mục cho sản phẩm"),
			jsquery.IsUUIDAllThan("categoryId phải là UUID hợp lệ"),
		}},
	}
}

// schemaTaoSP là CreateProductDto (POST /products).
var schemaTaoSP = jsquery.SchemaThan{Fields: append(append([]jsquery.FieldThan{
	{Name: "shopId", Optional: true, Checks: []jsquery.CheckThan{jsquery.IsStringThan("shopId must be a string")}},
}, fieldTenMoTaDanhMuc(false)...),
	jsquery.FieldThan{Name: "attributes", Nested: &schemaThuocTinh, Checks: []jsquery.CheckThan{
		jsquery.IsArrayThan("attributes must be an array"),
	}},
	jsquery.FieldThan{Name: "skus", Nested: &schemaSkuMoi, Checks: []jsquery.CheckThan{
		jsquery.IsArrayThan("skus must be an array"),
	}},
)}

// schemaSuaSP là UpdateProductDto (PATCH /products/:id).
var schemaSuaSP = jsquery.SchemaThan{Fields: fieldTenMoTaDanhMuc(true)}

// schemaSuaSku là UpdateSkuDto (PATCH /products/:id/skus/:skuId).
var schemaSuaSku = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "price", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MinThan(0, "price must not be less than 0"),
		jsquery.IsNumberThan("price must be a number conforming to the specified constraints"),
	}},
	{Name: "originalPrice", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MinThan(0, "originalPrice must not be less than 0"),
		jsquery.IsNumberThan("originalPrice must be a number conforming to the specified constraints"),
	}},
	{Name: "status", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsIntThan("status must be an integer number"),
	}},
}}

// SanPhamGoc là dòng Product của Prisma (16 cột theo thứ tự model, không quan
// hệ): data của update, softDelete và phần tử thứ hai của restore.
type SanPhamGoc struct {
	ID               uuid.UUID       `json:"id"`
	ShopID           uuid.UUID       `json:"shopId"`
	CategoryID       *uuid.UUID      `json:"categoryId"`
	Name             string          `json:"name"`
	Slug             string          `json:"slug"`
	Description      *string         `json:"description"`
	Status           int32           `json:"status"`
	Deleted          int32           `json:"deleted"`
	AvgRating        *string         `json:"avgRating"`
	ReviewCount      int32           `json:"reviewCount"`
	StarDistribution json.RawMessage `json:"starDistribution"`
	RatingUpdatedAt  *httpx.Time     `json:"ratingUpdatedAt"`
	SoldCount        int32           `json:"soldCount"`
	CreatedAt        httpx.Time      `json:"createdAt"`
	UpdatedAt        httpx.Time      `json:"updatedAt"`
	DeletedAt        *httpx.Time     `json:"deletedAt"`
}

// SanPhamTao là data của POST /products: dòng Product rồi include attributes
// (kèm values) và skus (kèm inventory).
type SanPhamTao struct {
	SanPhamGoc
	Attributes []Attribute `json:"attributes"`
	Skus       []Sku       `json:"skus"`
}

// DemCapNhat là BatchPayload {count} của updateMany (phần tử đầu của restore).
type DemCapNhat struct {
	Count int64 `json:"count"`
}
