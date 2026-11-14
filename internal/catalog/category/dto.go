// internal/catalog/category/dto.go
package category

import (
	"math"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Node là một category trong cây của GET /api/v1/categories/tree (spec SP1
// §9.1): 10 field theo ĐÚNG thứ tự model Prisma (prisma/models/catalog/
// category.prisma) — `{ ...row, children: [] }` của category.service.ts giữ
// thứ tự đó — rồi children.
//
//   - IconURL, ParentID: KHÔNG omitempty — Prisma trả null, key vẫn có mặt.
//   - CreatedAt, UpdatedAt: httpx.Time (spec gốc §5.2 ①) — TIMESTAMP(3) hiểu
//     là UTC, in "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
//   - Children: luôn khởi tạo []*Node{} nên lá ra [] chứ không phải null.
//     Con trỏ giữ ngữ nghĩa tham chiếu của JS: node đã gắn vào cha vẫn nhận
//     thêm con ở các vòng sau.
type Node struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
	IconURL   *string    `json:"iconUrl"`
	Level     int32      `json:"level"`
	Position  int32      `json:"position"`
	ParentID  *uuid.UUID `json:"parentId"`
	IsActive  bool       `json:"isActive"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
	Children  []*Node    `json:"children"`
}

// Category là một phần tử của GET /api/v1/categories/{id}/breadcrumb (spec
// SP1 §11.A): getBreadcrumb trả NGUYÊN dòng Prisma `c.ancestor`
// (category.service.ts:119), nên đúng 10 field của Node — cùng thứ tự, cùng
// tag, cùng quy ước null/httpx.Time — và KHÔNG có children. Breadcrumb là
// []*Category: phần tử nil ra null như ancestor undefined của Nest.
type Category struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
	IconURL   *string    `json:"iconUrl"`
	Level     int32      `json:"level"`
	Position  int32      `json:"position"`
	ParentID  *uuid.UUID `json:"parentId"`
	IsActive  bool       `json:"isActive"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
}

// Descendant là một phần tử của GET /api/v1/categories/{id}/descendants (spec
// SP1 §11.A): `{ ...c.descendant, depth: c.depth }` của category.service.ts:99
// — 10 field của Category rồi depth ở CUỐI. Embed CON TRỎ: descendant mất ở
// Q2 (bị xoá giữa hai query) thì Category nil và encoding/json bỏ qua mọi
// field nhúng, ra đúng {"depth":n} như spread undefined của Nest (KS1b §6.3,
// đã probe).
type Descendant struct {
	*Category
	Depth int32 `json:"depth"`
}

// ── DTO thân của bốn route ghi (SP3 lát 3a, spec SP3 §5) ──────────────────────
//
// Thứ tự field = thứ tự khai báo của lớp DTO; thứ tự check = thứ tự BÁO LỖI
// (decorator viết dưới đứng trước). Corpus
// ../../platform/jsquery/testdata/category-dto.jsonl (scripts/probe/
// p-category-dto.mjs, DTO THẬT của dist) khoá từng byte msg
// (TestSchema{Tao,Sua,Chuyen}_KhopCorpusNode).

const msgSlugSai = "Slug chỉ gồm a-z, 0-9, dấu -"

// slugHopLe thay regex /^[a-z0-9]+(?:-[a-z0-9]+)*$/ (không cờ u) trên đơn vị
// UTF-16: không rỗng, chỉ a-z 0-9 và '-', không '-' ở đầu, cuối hay liền nhau.
func slugHopLe(u []uint16) bool {
	if len(u) == 0 || u[0] == '-' || u[len(u)-1] == '-' {
		return false
	}
	for i, c := range u {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-':
			if u[i-1] == '-' {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func truongChuoiDai(ten string, optional bool, them ...jsquery.CheckThan) jsquery.FieldThan {
	checks := append(them,
		jsquery.MaxLengthThan(255, ten+" must be shorter than or equal to 255 characters"),
		jsquery.MinLengthThan(1, ten+" must be longer than or equal to 1 characters"),
		jsquery.IsStringThan(ten+" must be a string"))
	return jsquery.FieldThan{Name: ten, Optional: optional, Checks: checks}
}

func truongChuoi(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: true, Checks: []jsquery.CheckThan{jsquery.IsStringThan(ten + " must be a string")}}
}

var (
	truongPosition = jsquery.FieldThan{Name: "position", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsIntThan("position must be an integer number")}}
	truongIsActive = jsquery.FieldThan{Name: "isActive", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsBooleanThan("isActive must be a boolean value")}}
)

// schemaTao là CreateCategoryDto (create-category.dto.ts): name, slug bắt
// buộc; parentId, iconUrl, position, isActive @IsOptional.
var schemaTao = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	truongChuoiDai("name", false),
	truongChuoiDai("slug", false, jsquery.MatchesThan(slugHopLe, msgSlugSai)),
	truongChuoi("parentId"),
	truongChuoi("iconUrl"),
	truongPosition,
	truongIsActive,
}}

// schemaSua là UpdateCategoryDto (update-category.dto.ts): như create bỏ
// parentId, mọi field @IsOptional.
var schemaSua = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	truongChuoiDai("name", true),
	truongChuoiDai("slug", true, jsquery.MatchesThan(slugHopLe, msgSlugSai)),
	truongChuoi("iconUrl"),
	truongPosition,
	truongIsActive,
}}

// schemaChuyen là MoveCategoryDto (move-category.dto.ts): newParentId
// @IsOptional @IsString — vắng hay null đều qua (thành root, spec SP3 §5).
var schemaChuyen = jsquery.SchemaThan{Fields: []jsquery.FieldThan{truongChuoi("newParentId")}}

// ── Thân đã qua schema ⇒ input của service ───────────────────────────────────

func truongChuoiTu(v jsbody.Value) Truong[string] {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong[string]{}
	case jsbody.KieuNull:
		return Truong[string]{Co: true, Null: true}
	}
	// Surrogate lẻ ⇒ U+FFFD như Buffer.from(s, 'utf8') của driver pg.
	return Truong[string]{Co: true, V: v.ChuoiUTF8()}
}

// truongSoTu: số đã qua IsInt. Ngoài int64 (|x| ≥ 2^63, IsInt vẫn cho qua,
// ví dụ 1e21) ⇒ kẹp về biên: PG báo tràn int4 (22003) ⇒ 500, cùng kết cục với
// lỗi kiểm Int của Prisma.
func truongSoTu(v jsbody.Value) Truong[int64] {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong[int64]{}
	case jsbody.KieuNull:
		return Truong[int64]{Co: true, Null: true}
	}
	x := v.So()
	switch {
	case x >= math.MaxInt64:
		return Truong[int64]{Co: true, V: math.MaxInt64}
	case x <= math.MinInt64:
		return Truong[int64]{Co: true, V: math.MinInt64}
	}
	return Truong[int64]{Co: true, V: int64(x)}
}

func truongBoolTu(v jsbody.Value) Truong[bool] {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return Truong[bool]{}
	case jsbody.KieuNull:
		return Truong[bool]{Co: true, Null: true}
	}
	return Truong[bool]{Co: true, V: v.Bool()}
}

// taoTuThan: thân đã qua schemaTao ⇒ TaoCategory (name, slug bắt buộc là chuỗi).
func taoTuThan(t jsquery.Than) TaoCategory {
	return TaoCategory{
		Name: t.Lay("name").ChuoiUTF8(), Slug: t.Lay("slug").ChuoiUTF8(),
		ParentID: truongChuoiTu(t.Lay("parentId")), IconURL: truongChuoiTu(t.Lay("iconUrl")),
		Position: truongSoTu(t.Lay("position")), IsActive: truongBoolTu(t.Lay("isActive")),
	}
}

// suaTuThan: thân đã qua schemaSua ⇒ SuaCategory.
func suaTuThan(t jsquery.Than) SuaCategory {
	return SuaCategory{
		Name: truongChuoiTu(t.Lay("name")), Slug: truongChuoiTu(t.Lay("slug")),
		IconURL: truongChuoiTu(t.Lay("iconUrl")), Position: truongSoTu(t.Lay("position")),
		IsActive: truongBoolTu(t.Lay("isActive")),
	}
}

// chuyenTuThan: thân đã qua schemaChuyen ⇒ newParentId.
func chuyenTuThan(t jsquery.Than) Truong[string] { return truongChuoiTu(t.Lay("newParentId")) }
