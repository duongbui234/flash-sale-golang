// internal/catalog/review/dto.go
package review

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// schemaBoLoc là ReviewFilterDto (review/dto/review-filter.dto.ts) dưới
// ValidationPipe toàn cục của Nest (spec SP1 §12.A, bảng query): field theo
// thứ tự khai báo; trong một field, decorator viết DƯỚI báo lỗi trước (bỏ
// @Type, @IsOptional). Corpus Node thật của jsquery khoá schema này
// (TestDocBoLoc_KhopCorpusNest).
var schemaBoLoc = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "rating", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(5, "rating must not be greater than 5"),
		jsquery.Min(1, "rating must not be less than 1"),
		jsquery.IsInt("rating must be an integer number"),
	}},
	{Name: "hasMedia", Conv: jsquery.ConvToBoolean, Checks: []jsquery.Check{jsquery.IsBoolean("hasMedia must be a boolean value")}},
	{Name: "hasReply", Conv: jsquery.ConvToBoolean, Checks: []jsquery.Check{jsquery.IsBoolean("hasReply must be a boolean value")}},
	{Name: "sort", Checks: []jsquery.Check{jsquery.IsEnum(
		"sort must be one of the following values: recent, helpful, highest, lowest",
		"recent", "helpful", "highest", "lowest")}},
	{Name: "cursor", Checks: []jsquery.Check{jsquery.IsString("cursor must be a string")}},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(50, "limit must not be greater than 50"),
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}},
}}

// BoLoc là ReviewFilterDto sau ValidationPipe, kèm giá trị mặc định của lớp.
// listByProduct chỉ áp filter khi giá trị TRUTHY (review.service.ts:182-192).
type BoLoc struct {
	Rating   int    // 1…5; 0 ⇒ vắng ⇒ không lọc
	HasMedia bool   // @ToBoolean(): true/1, false/0; khác (kể cả "") ⇒ 400; false ⇒ không lọc
	HasReply bool   // như HasMedia
	Sort     string // recent | helpful | highest | lowest; mặc định recent
	Cursor   string // chuỗi thô; "" (vắng hoặc `cursor=`) ⇒ trang 1
	Limit    int    // 1…50; mặc định 20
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
	if v.Has("rating") {
		b.Rating = int(v.Number("rating"))
	}
	if v.Has("hasMedia") {
		b.HasMedia = v.Bool("hasMedia")
	}
	if v.Has("hasReply") {
		b.HasReply = v.Bool("hasReply")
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

// Trang là data của GET /api/v1/products/{productId}/reviews:
// `{items, nextCursor}` của ProductReviewListController (thứ tự key như Nest).
// Items luôn non-nil ⇒ [] chứ không null; NextCursor nil ⇒ null.
type Trang struct {
	Items      []Review `json:"items"`
	NextCursor *string  `json:"nextCursor"`
}

// Review là một item: ĐÚNG 17 key theo thứ tự toReviewResponse
// (review/mappers/review.mapper.ts; KS1c mảng reviews §3).
//
//   - KHÔNG field nào omitempty: cột NULL ⇒ null, key vẫn có mặt.
//   - Rating, HelpfulCount, EditCount: JSON number.
//   - Images: jsonb đã qua jsjson.Normalize (như JSON.parse rồi
//     JSON.stringify); jsonb `null` ⇒ [] (`?? []` của mapper).
//   - Status: tên enum (cột đọc bằng `status::text`).
//   - Thời gian: httpx.Time (.SSSZ như Date.toISOString); cột NULL ⇒ null.
type Review struct {
	ID            uuid.UUID       `json:"id"`
	ProductID     uuid.UUID       `json:"productId"`
	OrderItemID   uuid.UUID       `json:"orderItemId"`
	UserID        uuid.UUID       `json:"userId"`
	ShopID        uuid.UUID       `json:"shopId"`
	Rating        int32           `json:"rating"`
	Comment       *string         `json:"comment"`
	Images        json.RawMessage `json:"images"`
	VideoURL      *string         `json:"videoUrl"`
	Status        string          `json:"status"`
	IsVerified    bool            `json:"isVerified"`
	SellerReply   *string         `json:"sellerReply"`
	SellerReplyAt *httpx.Time     `json:"sellerReplyAt"`
	HelpfulCount  int32           `json:"helpfulCount"`
	EditedAt      *httpx.Time     `json:"editedAt"`
	EditCount     int32           `json:"editCount"`
	CreatedAt     httpx.Time      `json:"createdAt"`
}
