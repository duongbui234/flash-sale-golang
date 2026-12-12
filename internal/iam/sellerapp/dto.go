// internal/iam/sellerapp/dto.go
package sellerapp

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/sanitize"
)

// Don là một dòng SellerApplication mà Nest trả NGUYÊN (apply, reject, me,
// pending): 11 field theo ĐÚNG thứ tự model Prisma
// (prisma/models/iam/seller_application.prisma). Cột nullable không
// omitempty: Prisma trả null, key vẫn có mặt. Status là chuỗi enum.
type Don struct {
	ID           uuid.UUID   `json:"id"`
	UserID       uuid.UUID   `json:"userId"`
	ShopName     string      `json:"shopName"`
	Description  *string     `json:"description"`
	TaxCode      *string     `json:"taxCode"`
	Status       string      `json:"status"`
	RejectReason *string     `json:"rejectReason"`
	ReviewedBy   *uuid.UUID  `json:"reviewedBy"`
	ReviewedAt   *httpx.Time `json:"reviewedAt"`
	CreatedAt    httpx.Time  `json:"createdAt"`
	UpdatedAt    httpx.Time  `json:"updatedAt"`
}

// KetQuaDuyet là `{ applicationId, status: 'APPROVED', shopId }` của approve
// (seller-application.service.ts:101). applicationId là id THÔ của path.
type KetQuaDuyet struct {
	ApplicationID string    `json:"applicationId"`
	Status        string    `json:"status"`
	ShopID        uuid.UUID `json:"shopId"`
}

// ── DTO thân (seller-application.dto.ts) ────────────────────────────────────
// Thứ tự check = thứ tự BÁO LỖI (decorator viết dưới đứng trước). Sanitize là
// @Transform: chạy TRƯỚC validate, chỉ đổi chuỗi (BienDoi). Corpus
// testdata/dto.jsonl (scripts/probe/p-dto.mjs) khoá từng byte msg và giá trị
// sau transform (TestSchema_KhopCorpusNode).

// schemaApply là ApplySellerDto.
var schemaApply = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "shopName", BienDoi: sanitize.PlainThan, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(255, "shopName must be shorter than or equal to 255 characters"),
		jsquery.IsStringThan("shopName must be a string"),
		jsquery.IsNotEmptyThan("shopName should not be empty"),
	}},
	{Name: "description", Optional: true, BienDoi: sanitize.RichThan, Checks: []jsquery.CheckThan{
		jsquery.IsStringThan("description must be a string"),
	}},
	{Name: "taxCode", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsStringThan("taxCode must be a string"),
	}},
}}

// schemaReject là RejectSellerDto.
var schemaReject = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "reason", BienDoi: sanitize.PlainThan, Checks: []jsquery.CheckThan{
		jsquery.IsStringThan("reason must be a string"),
		jsquery.IsNotEmptyThan("reason should not be empty"),
	}},
}}

// Truong là field thân sau ValidationPipe: vắng (Co false), null, hay V.
type Truong struct {
	Co, Null bool
	V        string
}

func (t Truong) conTro() *string {
	if !t.Co || t.Null {
		return nil
	}
	v := t.V
	return &v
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

// NopDon là ApplySellerDto đã qua schemaApply.
type NopDon struct {
	ShopName             string
	Description, TaxCode Truong
}

func nopTuThan(t jsquery.Than) NopDon {
	return NopDon{ShopName: t.Lay("shopName").ChuoiUTF8(),
		Description: truongTu(t.Lay("description")), TaxCode: truongTu(t.Lay("taxCode"))}
}
