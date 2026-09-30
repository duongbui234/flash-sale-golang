// internal/search/dto.go
package search

import (
	"encoding/json"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// schemaSuggest là SearchSuggestDto (dto/search-suggest.dto.ts:3-10) dưới
// ValidationPipe toàn cục của Nest (spec SP1 §13.A "DTO"; KS1d Sg §2): một
// field `q` KHÔNG @IsOptional (BatBuoc — vắng vẫn chạy check trên undefined,
// nên lỗi là check đầu); decorator viết dưới báo trước: Matches → MaxLength(50)
// → MinLength(2) → IsString. IsString không bao giờ là msg[0] (mọi giá trị
// không phải chuỗi đã trượt Matches) nhưng vẫn khai cho đủ DTO.
//
// Lớp ký tự của Matches là bảng sinh từ V8 (jsquery.QueryAnToan, S37), độ dài
// đếm như validator.isLength (jsquery.DoDaiIsLength). Bản sao để kiểm
// jsquery ở internal/platform/jsquery/schema_test.go; cả hai chạy trên cùng
// corpus Node (TestDocSuggest_KhopCorpusNest ở đây kiểm bản thật).
var schemaSuggest = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "q", BatBuoc: true, Checks: []jsquery.Check{
		jsquery.Matches(jsquery.QueryAnToan, `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression`),
		jsquery.MaxLength(50, "q must be shorter than or equal to 50 characters"),
		jsquery.MinLength(2, "q must be longer than or equal to 2 characters"),
		jsquery.IsString("q must be a string"),
	}},
}}

// docSuggest kiểm query (Parse từ r.URL.RawQuery NGUYÊN VĂN) như
// ValidationPipe và trả q nguyên văn: không trim, không NFC (KS1d Sg §2). Lỗi
// là 400 msg[0] của Nest (errors.Is httpx.ErrBadRequest, UserMessage).
func docSuggest(q jsquery.Query) (string, error) {
	v, err := schemaSuggest.Validate(q)
	if err != nil {
		return "", err
	}
	return v.String("q"), nil
}

// duLieuGoiY là data của GET /api/v1/search/suggest: `{products,
// suggestions}` (search-suggest.service.ts:44-45), đúng thứ tự key.
//   - Products luôn khác nil ⇒ [] khi ES trả 0 hit.
//   - Suggestions là tối đa 5 chuỗi, khác nil ⇒ []. nil ⇒ null CHỈ khi key
//     queries trong Redis là JSON `null` (NB-027, port nguyên).
type duLieuGoiY struct {
	Products    []sanPhamGoiY `json:"products"`
	Suggestions []string      `json:"suggestions"`
}

// sanPhamGoiY là một phần tử của products (search-suggest.service.ts:63-73;
// KS1d Sg §4): key theo thứ tự productId, name, slug, thumbnailUrl, minPrice.
// Mỗi giá trị là văn bản JSON đã qua jsjson.Normalize, như JSON.parse rồi
// JSON.stringify của Nest (số in theo Number.prototype.toString: 120000.5, 0,
// 1e+21).
//
// nil ⇒ MẤT key (giá trị undefined: JSON.stringify bỏ key); văn bản "null" ⇒
// null. omitempty trên json.RawMessage chỉ bỏ giá trị nil: số 0 là "0", không
// bị bỏ. ThumbnailURL không bao giờ nil (`??` chuỗi rỗng).
type sanPhamGoiY struct {
	ProductID    json.RawMessage `json:"productId,omitempty"`
	Name         json.RawMessage `json:"name,omitempty"`
	Slug         json.RawMessage `json:"slug,omitempty"`
	ThumbnailURL json.RawMessage `json:"thumbnailUrl"`
	MinPrice     json.RawMessage `json:"minPrice,omitempty"`
}

// duLieuPopular là data của GET /api/v1/search/popular: `{ items }`
// (search.controller.ts:68). Items là văn bản JSON mà service trả: mảng đọc
// từ key v1 (JSON.stringify(JSON.parse(v1)), như Nest trả nguyên mảng đã
// parse), mảng dòng aggregate khi mirror, `[]` khi rỗng, và `null` chỉ khi
// lần đọc thứ hai của v1 gặp JSON null (NB-027).
type duLieuPopular struct {
	Items json.RawMessage `json:"items"`
}

// mucPopular là một dòng aggregate của popular và một phần tử của giá trị key
// v1 mà Go ghi: `{query, searchCount}` đúng thứ tự key của PopularQuery
// (search-popular.service.ts:7-10); `COUNT(*)::int` ⇒ số nguyên JSON.
type mucPopular struct {
	Query       string `json:"query"`
	SearchCount int32  `json:"searchCount"`
}
