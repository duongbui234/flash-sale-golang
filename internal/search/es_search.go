// internal/search/es_search.go
//
// Body Elasticsearch của GET /api/v1/search (spec SP1 §13.B "Body ES"; KS1d Sr
// §3). Chỉ dựng byte: lời gọi ES, breaker và FTS nằm ở service (Task 6).
package search

import (
	"bytes"
	"encoding/json"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// bodyTimKiem là body `es.search` của searchViaElasticsearch
// (search.service.ts:169-213). Field theo ĐÚNG thứ tự key của object literal
// Nest dựng (query → size → track_total_hits → sort → aggs → highlight →
// suggest), vì client ES của Nest gửi JSON.stringify của object đó;
// search_after được gán SAU (`body.search_after = decoded`, :210-213) nên
// đứng cuối, và chỉ có khi cursor giải ra mảng.
type bodyTimKiem struct {
	Query          queryTimKiem    `json:"query"`
	Size           float64         `json:"size"`
	TrackTotalHits int             `json:"track_total_hits"`
	Sort           json.RawMessage `json:"sort"`
	Aggs           json.RawMessage `json:"aggs"`
	Highlight      json.RawMessage `json:"highlight"`
	Suggest        goiYTimKiem     `json:"suggest"`
	SearchAfter    json.RawMessage `json:"search_after,omitempty"`
}

type queryTimKiem struct {
	FunctionScore diemHam `json:"function_score"`
}

type diemHam struct {
	Query     queryBoolTimKiem `json:"query"`
	Functions json.RawMessage  `json:"functions"`
	ScoreMode string           `json:"score_mode"`
	BoostMode string           `json:"boost_mode"`
}

type queryBoolTimKiem struct {
	Bool boolTimKiem `json:"bool"`
}

// boolTimKiem: `must` là MẢNG một phần tử (khác suggest: object); `filter` là
// hai filter cứng rồi filter theo tham số (buildFilters).
type boolTimKiem struct {
	Must   [1]mustTimKiem `json:"must"`
	Filter []any          `json:"filter"`
}

type mustTimKiem struct {
	MultiMatch khopNhieuTruong `json:"multi_match"`
}

type khopNhieuTruong struct {
	Query              string   `json:"query"`
	Fields             []string `json:"fields"`
	Fuzziness          string   `json:"fuzziness"`
	Operator           string   `json:"operator"`
	MinimumShouldMatch string   `json:"minimum_should_match"`
}

type goiYTimKiem struct {
	DidYouMean coPhaiY `json:"did_you_mean"`
}

type coPhaiY struct {
	Text string      `json:"text"`
	Term termCoPhaiY `json:"term"`
}

type termCoPhaiY struct {
	Field       string `json:"field"`
	SuggestMode string `json:"suggest_mode"`
	MaxEdits    int    `json:"max_edits"`
}

// Filter theo tham số (domain/filter-builder.ts:9-34). locTerm, termDaXoa,
// termTrangThai dùng chung với suggest (es_suggest.go).
type termDanhMuc struct {
	CategoryPath string `json:"categoryPath"`
}

type termShop struct {
	ShopID string `json:"shopId"`
}

type termFlashSale struct {
	IsFlashSale bool `json:"isFlashSale"`
}

// locRange là một phần tử `{"range": {…}}` của filter.
type locRange struct {
	Range any `json:"range"`
}

type rangeGia struct {
	MinPrice khoang `json:"minPrice"`
}

type rangeDiem struct {
	AvgRating khoang `json:"avgRating"`
}

// khoang: chỉ vế có mặt (`priceFilter.gte`, rồi `.lte`), đúng thứ tự gán.
// omitempty trên con trỏ chỉ bỏ nil: 0 vẫn in (`minPrice=` ⇒ gte 0).
type khoang struct {
	Gte *float64 `json:"gte,omitempty"`
	Lte *float64 `json:"lte,omitempty"`
}

// Hằng của domain/ranking-strategy.ts và search.service.ts:197-201, đúng byte
// JSON.stringify (TestDungBodyTimKiem_TrungByteNest khoá).
var (
	hamDiemES = json.RawMessage(`[{"field_value_factor":{"field":"soldCount","factor":0.1,"modifier":"log1p","missing":0}},` +
		`{"field_value_factor":{"field":"avgRating","factor":0.5,"modifier":"none","missing":3.5}},` +
		`{"filter":{"term":{"isFlashSale":true}},"weight":1.3}]`)
	aggsES = json.RawMessage(`{"categories":{"terms":{"field":"categoryPath","size":20}},` +
		`"price_ranges":{"range":{"field":"minPrice","ranges":[{"to":1000000},{"from":1000000,"to":5000000},` +
		`{"from":5000000,"to":20000000},{"from":20000000}]}},` +
		`"ratings":{"range":{"field":"avgRating","ranges":[{"from":4},{"from":3,"to":4},{"from":1,"to":3}]}}}`)
	highlightES = json.RawMessage(`{"fields":{"name":{}},"pre_tags":["<mark>"],"post_tags":["</mark>"]}`)
)

// sapXepES là buildSort (domain/ranking-strategy.ts): mọi sort kết thúc bằng
// productId asc. Giá trị lạ rơi về relevance như nhánh `default` (DTO đã chặn
// bằng IsEnum nên không xảy ra).
var sapXepES = map[string]json.RawMessage{
	"relevance":  json.RawMessage(`[{"_score":"desc"},{"productId":"asc"}]`),
	"sold":       json.RawMessage(`[{"soldCount":"desc"},{"_score":"desc"},{"productId":"asc"}]`),
	"price_asc":  json.RawMessage(`[{"minPrice":"asc"},{"productId":"asc"}]`),
	"price_desc": json.RawMessage(`[{"minPrice":"desc"},{"productId":"asc"}]`),
	"newest":     json.RawMessage(`[{"createdAt":"desc"},{"productId":"asc"}]`),
	"rating":     json.RawMessage(`[{"avgRating":"desc"},{"reviewCount":"desc"},{"productId":"asc"}]`),
}

// locTimKiem là buildFilters: hai filter cứng, rồi theo thứ tự category
// (khác rỗng), shopId (khác rỗng), isFlashSale (có mặt, kể cả false), khoảng
// giá (minPrice và/hoặc maxPrice — maxPrice so minPrice của doc, NB-006),
// rating.
func locTimKiem(d timKiemDTO) []any {
	loc := []any{locTerm{Term: termDaXoa{IsDeleted: false}}, locTerm{Term: termTrangThai{Status: "ACTIVE"}}}
	if d.Category != nil && *d.Category != "" {
		loc = append(loc, locTerm{Term: termDanhMuc{CategoryPath: *d.Category}})
	}
	if d.ShopID != nil && *d.ShopID != "" {
		loc = append(loc, locTerm{Term: termShop{ShopID: *d.ShopID}})
	}
	if d.IsFlashSale != nil {
		loc = append(loc, locTerm{Term: termFlashSale{IsFlashSale: *d.IsFlashSale}})
	}
	if d.MinPrice != nil || d.MaxPrice != nil {
		loc = append(loc, locRange{Range: rangeGia{MinPrice: khoang{Gte: d.MinPrice, Lte: d.MaxPrice}}})
	}
	if d.Rating != nil {
		loc = append(loc, locRange{Range: rangeDiem{AvgRating: khoang{Gte: d.Rating}}})
	}
	return loc
}

// dungBodyTimKiem trả ĐÚNG byte body mà Nest gửi cho d (so byte với body chụp
// bằng scripts/probe/p-search-es-body.mjs: TestDungBodyTimKiem_TrungByteNest):
//   - q đi nguyên văn (không trim) vào multi_match.query và suggest…text;
//   - size = limit, không trần (limit=10001 ⇒ ES 400 ⇒ FTS, NB-010);
//   - search_after khi cursor khác rỗng và giaiCursor ra mảng (NB-002,
//     NB-010).
//
// Encoder SetEscapeHTML(false) giữ <, >, & như JSON.stringify; jsjson.Normalize
// đưa số về dạng JS (-0 ⇒ 0; 1e21 đã là 1e+21) và U+2028/U+2029 (encoding/json
// luôn escape) về ký tự thô. Thứ tự key giữ nguyên vì không key nào là chỉ số
// mảng.
func dungBodyTimKiem(d timKiemDTO) ([]byte, error) {
	sapXep, co := sapXepES[d.Sort]
	if !co {
		sapXep = sapXepES[sapXepMacDinh]
	}
	body := bodyTimKiem{
		Query: queryTimKiem{FunctionScore: diemHam{
			Query: queryBoolTimKiem{Bool: boolTimKiem{
				Must: [1]mustTimKiem{{MultiMatch: khopNhieuTruong{
					Query:              d.Q,
					Fields:             []string{"name^3", "description"},
					Fuzziness:          "AUTO",
					Operator:           "and",
					MinimumShouldMatch: "75%",
				}}},
				Filter: locTimKiem(d),
			}},
			Functions: hamDiemES,
			ScoreMode: "sum",
			BoostMode: "multiply",
		}},
		Size:           d.Limit,
		TrackTotalHits: 1000,
		Sort:           sapXep,
		Aggs:           aggsES,
		Highlight:      highlightES,
		Suggest: goiYTimKiem{DidYouMean: coPhaiY{
			Text: d.Q,
			Term: termCoPhaiY{Field: "name", SuggestMode: "popular", MaxEdits: 2},
		}},
	}
	if d.Cursor != nil && *d.Cursor != "" {
		if sa, ok := giaiCursor(*d.Cursor); ok {
			body.SearchAfter = sa
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return nil, err
	}
	return jsjson.Normalize(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}
