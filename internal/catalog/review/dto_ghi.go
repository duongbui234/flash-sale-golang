package review

import (
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/sanitize"
)

// DTO thân của các route ghi (SP3 lát 3g). Field theo thứ tự khai báo; trong
// một field, decorator viết DƯỚI báo lỗi trước. Corpus testdata/dto.jsonl
// (scripts/probe/p-dto.mjs trên DTO THẬT của dist) khoá từng msg
// (TestSchemaGhi_KhopCorpusNode).

var urlReview = jsquery.TuyChonURL{RequireTLD: false, RequireProtocol: true}

// fieldsReview là phần chung của CreateReviewDto và UpdateReviewDto
// (PartialType(OmitType(Create, ['orderItemId'])) ⇒ mọi field @IsOptional).
func fieldsReview(ratingOptional bool) []jsquery.FieldThan {
	return []jsquery.FieldThan{
		{Name: "rating", Optional: ratingOptional, BienDoi: jsquery.TypeNumberThan, Checks: []jsquery.CheckThan{
			jsquery.MaxThan(5, "rating must not be greater than 5"),
			jsquery.MinThan(1, "rating must not be less than 1"),
			jsquery.IsIntThan("rating must be an integer number"),
		}},
		{Name: "comment", Optional: true, BienDoi: sanitize.RichThan, Checks: []jsquery.CheckThan{
			jsquery.LengthThan("comment", 0, 2000),
			jsquery.IsStringThan("comment must be a string"),
		}},
		{Name: "images", Optional: true, Checks: []jsquery.CheckThan{
			jsquery.EachIsUrlThan(urlReview, "each value in images must be a URL address"),
			jsquery.ArrayMaxSizeThan(9, "images must contain no more than 9 elements"),
			jsquery.IsArrayThan("images must be an array"),
		}},
		{Name: "videoUrl", Optional: true, Checks: []jsquery.CheckThan{
			jsquery.IsUrlThan(urlReview, "videoUrl must be a URL address"),
		}},
	}
}

// schemaTao là CreateReviewDto (create-review.dto.ts).
var schemaTao = jsquery.SchemaThan{Fields: append([]jsquery.FieldThan{
	{Name: "orderItemId", Checks: []jsquery.CheckThan{jsquery.IsUUIDAllThan("orderItemId must be a UUID")}},
}, fieldsReview(false)...)}

// schemaSua là UpdateReviewDto (update-review.dto.ts).
var schemaSua = jsquery.SchemaThan{Fields: fieldsReview(true)}

// schemaBaoCao là ReportReviewDto (report-review.dto.ts).
var schemaBaoCao = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "reason", Checks: []jsquery.CheckThan{jsquery.IsEnumThan(
		"reason must be one of the following values: SPAM, OFFENSIVE, OFFTOPIC, FAKE, OTHER",
		"SPAM", "OFFENSIVE", "OFFTOPIC", "FAKE", "OTHER")}},
	{Name: "detail", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.LengthThan("detail", 0, 500),
		jsquery.IsStringThan("detail must be a string"),
	}},
}}

// schemaTraLoi là SellerReplyDto (seller-reply.dto.ts): không sanitize.
var schemaTraLoi = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "reply", Checks: []jsquery.CheckThan{
		jsquery.LengthThan("reply", 1, 1000),
		jsquery.IsStringThan("reply must be a string"),
	}},
}}

// schemaKiemDuyet là ModerateReviewDto (moderate-review.dto.ts). @IsEnum trên
// MẢNG ADMIN_TARGETS: isEnum nhận PUBLISHED/HIDDEN, nhưng validEntries lọc
// key số ("0", "1") nên thông điệp liệt kê rỗng (NB-101).
var schemaKiemDuyet = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "status", Checks: []jsquery.CheckThan{jsquery.IsEnumThan(
		"status must be one of the following values: ", "PUBLISHED", "HIDDEN")}},
}}
