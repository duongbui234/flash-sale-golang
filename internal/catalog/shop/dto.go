// internal/catalog/shop/dto.go
package shop

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/sanitize"
)

// Shop là data của GET /api/v1/shops/{id} (spec SP1 §11.A): getPublicShop trả
// NGUYÊN dòng Prisma (shop.service.ts:125-129), nên 9 field theo ĐÚNG thứ tự
// model Prisma (prisma/models/catalog/shop.prisma).
//
//   - OwnerID lộ ra ngoài: hợp đồng đóng băng, không tự ẩn.
//   - Description, LogoURL: KHÔNG omitempty — Prisma trả null, key vẫn có mặt.
//   - Status, Deleted: số nguyên (Prisma Int), không phải boolean.
//   - CreatedAt, UpdatedAt: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Shop struct {
	ID          uuid.UUID  `json:"id"`
	OwnerID     uuid.UUID  `json:"ownerId"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	LogoURL     *string    `json:"logoUrl"`
	Status      int32      `json:"status"`
	Deleted     int32      `json:"deleted"`
	CreatedAt   httpx.Time `json:"createdAt"`
	UpdatedAt   httpx.Time `json:"updatedAt"`
}

// ── SP3 lát 3c: seller (me) và admin ────────────────────────────────────────
// Thứ tự check = thứ tự BÁO LỖI (decorator viết dưới đứng trước). Sanitize là
// @Transform: chạy TRƯỚC validate, chỉ đổi chuỗi (BienDoi). Corpus
// testdata/dto.jsonl (scripts/probe/p-dto.mjs) khoá từng byte msg và giá trị
// sau transform (TestSchema_KhopCorpusNode).

// Trang là `{ data, total }` của GET /shops/admin/list (shop.repository.ts:
// listForAdmin). Data luôn non-nil ⇒ [] chứ không null.
type Trang struct {
	Data  []Shop `json:"data"`
	Total int64  `json:"total"`
}

// schemaSua là UpdateShopDto (update-shop.dto.ts).
var schemaSua = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "name", Optional: true, BienDoi: sanitize.PlainThan, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(255, "name must be shorter than or equal to 255 characters"),
		jsquery.IsStringThan("name must be a string"),
	}},
	{Name: "description", Optional: true, BienDoi: sanitize.RichThan, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(1000, "description must be shorter than or equal to 1000 characters"),
		jsquery.IsStringThan("description must be a string"),
	}},
}}

// schemaTrangThai là UpdateShopStatusDto (update-shop-status.dto.ts).
var schemaTrangThai = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "status", Checks: []jsquery.CheckThan{
		jsquery.IsInSoThan("Seller chỉ được chuyển giữa Active (1) và Inactive (0)", 0, 1),
		jsquery.IsIntThan("status must be an integer number"),
	}},
}}

// schemaBan là BanShopDto (ban-shop.dto.ts).
var schemaBan = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "reason", Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(500, "reason must be shorter than or equal to 500 characters"),
		jsquery.IsNotEmptyThan("reason should not be empty"),
		jsquery.IsStringThan("reason must be a string"),
	}},
}}

// schemaListAdmin là ListShopsAdminDto (list-shops-admin.dto.ts): field của
// lớp con trước (status, ownerId), rồi PaginationDto (page, limit).
var schemaListAdmin = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "status", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.IsInSo("status must be one of the following values: 1, 0, -1", 1, 0, -1),
		jsquery.IsInt("status must be an integer number"),
	}},
	{Name: "ownerId", Checks: []jsquery.Check{jsquery.IsString("ownerId must be a string")}},
	{Name: "page", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Min(1, "Trang thấp nhất là 1"),
		jsquery.IsInt("Trang hiện tại phải là số nguyên"),
	}},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Min(1, "Số records trên 1 trang tối thiểu là 1"),
		jsquery.Max(100, "Số records trên 1 trang tối đa là 100"),
		jsquery.IsInt("Số records trên 1 trang phải là số nguyên"),
	}},
}}

// Truong là field thân sau ValidationPipe: vắng (Co false), null, hay V.
type Truong struct {
	Co, Null bool
	V        string
}

func truongTu(v jsbody.Value) Truong {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong{}
	case jsbody.KieuNull:
		return Truong{Co: true, Null: true}
	}
	return Truong{Co: true, V: v.ChuoiUTF8()}
}

// SuaShop là UpdateShopDto đã qua schemaSua.
type SuaShop struct{ Name, Description Truong }

func suaTuThan(t jsquery.Than) SuaShop {
	return SuaShop{Name: truongTu(t.Lay("name")), Description: truongTu(t.Lay("description"))}
}

// BoLocAdmin là ListShopsAdminDto sau transform, kể cả mặc định của lớp
// (page = 1, limit = 20 khi key vắng).
type BoLocAdmin struct {
	CoStatus    bool
	Status      int32
	OwnerID     string // "" ⇒ không lọc (ownerId falsy)
	Page, Limit float64
}

func boLocTu(v jsquery.Values) BoLocAdmin {
	b := BoLocAdmin{Page: 1, Limit: 20}
	if v.Has("status") {
		b.CoStatus, b.Status = true, int32(v.Number("status"))
	}
	if v.Has("ownerId") {
		b.OwnerID = v.String("ownerId")
	}
	if v.Has("page") {
		b.Page = v.Number("page")
	}
	if v.Has("limit") {
		b.Limit = v.Number("limit")
	}
	return b
}
