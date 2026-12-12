// internal/catalog/productimage/dto.go
package productimage

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Image là một phần tử data của GET /api/v1/products/{productId}/images (spec
// SP1 §11.A): list() trả NGUYÊN dòng Prisma (product-image.service.ts:35-41),
// nên 8 field theo ĐÚNG thứ tự model Prisma (KS1b mảng images §2).
//
//   - Alt: KHÔNG omitempty — Prisma String? trả null, key vẫn có mặt.
//   - Position: số nguyên (Prisma Int); IsMain: boolean.
//   - CreatedAt, UpdatedAt: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Image struct {
	ID        uuid.UUID  `json:"id"`
	ProductID uuid.UUID  `json:"productId"`
	URL       string     `json:"url"`
	Alt       *string    `json:"alt"`
	Position  int32      `json:"position"`
	IsMain    bool       `json:"isMain"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
}

// ── SP3 lát 3d.1: ghi ảnh ───────────────────────────────────────────────────

// schemaTao là CreateProductImageDto (create-product-image.dto.ts). Thứ tự
// check = thứ tự BÁO LỖI (decorator viết dưới đứng trước). Không field nào có
// @Transform. Corpus testdata/dto.jsonl (scripts/probe/p-dto.mjs) khoá từng
// byte msg.
var schemaTao = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "url", Checks: []jsquery.CheckThan{
		jsquery.IsUrlThan(jsquery.TuyChonURL{RequireTLD: false}, "url must be a URL address"),
		jsquery.IsStringThan("url must be a string"),
	}},
	{Name: "alt", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(255, "alt must be shorter than or equal to 255 characters"),
		jsquery.IsStringThan("alt must be a string"),
	}},
	{Name: "position", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MaxThan(1000, "position must not be greater than 1000"),
		jsquery.MinThan(0, "position must not be less than 0"),
		jsquery.IsIntThan("position must be an integer number"),
	}},
	{Name: "isMain", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsBooleanThan("isMain must be a boolean value"),
	}},
}}

// AnhMoi là thân đã kiểm của POST /products/{productId}/images. Alt nil ⇔
// vắng/null (`dto.alt ?? null`); Position mặc định 0; IsMain mặc định false.
type AnhMoi struct {
	URL      string
	Alt      *string
	Position int32
	IsMain   bool
}

func anhMoiTuThan(t jsquery.Than) AnhMoi {
	a := AnhMoi{URL: t.Lay("url").ChuoiUTF8()}
	if v := t.Lay("alt"); v.Kieu() == jsbody.KieuChuoi {
		s := v.ChuoiUTF8()
		a.Alt = &s
	}
	if v := t.Lay("position"); v.Kieu() == jsbody.KieuSo {
		a.Position = int32(v.So()) // IsInt + 0..1000 ⇒ vừa int32; -0 ⇒ 0
	}
	if v := t.Lay("isMain"); v.Kieu() == jsbody.KieuBool {
		a.IsMain = v.Bool()
	}
	return a
}

// XoaAnh là data của DELETE: `{ id: imageId }` — chuỗi imageId THÔ của path
// (service.ts:116), không phải giá trị DB đã chuẩn hoá.
type XoaAnh struct {
	ID string `json:"id"`
}
