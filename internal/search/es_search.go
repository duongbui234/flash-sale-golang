// internal/search/es_search.go
//
// Body Elasticsearch của GET /api/v1/search và phép map response thành `data`
// (spec SP1 §13.B "Body ES", "Map response ES"; KS1d Sr §3, §4). Chỉ dựng và
// đọc byte: lời gọi ES, breaker và FTS nằm ở service (Task 6).
package search

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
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

// duLieuTimKiem là `data` của nhánh ES (search.service.ts:260-268), đúng thứ
// tự key: items, totalEstimate, nextCursor, facets, didYouMean, degraded,
// backend; KHÔNG có degradedReason (shape FTS là của Task 3).
//
// TotalEstimate và DidYouMean là văn bản JSON: nil ⇒ MẤT key (giá trị
// undefined của JS — chỉ xảy ra với response ES dị dạng, như `total` là object
// thiếu `value`); `null` ⇒ null.
type duLieuTimKiem struct {
	Items         []sanPhamTimKiem `json:"items"`
	TotalEstimate json.RawMessage  `json:"totalEstimate,omitempty"`
	NextCursor    *string          `json:"nextCursor"`
	Facets        facetTimKiem     `json:"facets"`
	DidYouMean    json.RawMessage  `json:"didYouMean,omitempty"`
	Degraded      bool             `json:"degraded"`
	Backend       string           `json:"backend"`
}

// sanPhamTimKiem là một item (search.service.ts:218-235), key theo thứ tự
// productId, shopId, name, nameHighlight?, slug, thumbnailUrl, minPrice,
// maxPrice, avgRating, reviewCount, soldCount, isFlashSale. Mỗi giá trị là
// văn bản JSON đã qua jsjson.Normalize (số in như Number.prototype.toString:
// 120000.5, 0, 1e+21). nil ⇒ mất key (vắng trong `_source`, hay không có
// highlight trên name); `null` ⇒ null. ThumbnailURL, SoldCount không bao giờ
// nil (`??`).
type sanPhamTimKiem struct {
	ProductID     json.RawMessage `json:"productId,omitempty"`
	ShopID        json.RawMessage `json:"shopId,omitempty"`
	Name          json.RawMessage `json:"name,omitempty"`
	NameHighlight json.RawMessage `json:"nameHighlight,omitempty"`
	Slug          json.RawMessage `json:"slug,omitempty"`
	ThumbnailURL  json.RawMessage `json:"thumbnailUrl"`
	MinPrice      json.RawMessage `json:"minPrice,omitempty"`
	MaxPrice      json.RawMessage `json:"maxPrice,omitempty"`
	AvgRating     json.RawMessage `json:"avgRating,omitempty"`
	ReviewCount   json.RawMessage `json:"reviewCount,omitempty"`
	SoldCount     json.RawMessage `json:"soldCount"`
	IsFlashSale   json.RawMessage `json:"isFlashSale,omitempty"`
}

// facetTimKiem là extractFacets (search.service.ts:271-287). Ba mảng luôn
// khác nil: không có agg ⇒ [].
type facetTimKiem struct {
	Categories  []facetDanhMuc `json:"categories"`
	PriceRanges []facetGia     `json:"priceRanges"`
	Ratings     []facetDiem    `json:"ratings"`
}

type facetDanhMuc struct {
	CategoryID json.RawMessage `json:"categoryId,omitempty"`
	Count      json.RawMessage `json:"count,omitempty"`
}

// facetGia: bucket đầu của ES không có `from`, bucket cuối không có `to` ⇒
// mất key.
type facetGia struct {
	From  json.RawMessage `json:"from,omitempty"`
	To    json.RawMessage `json:"to,omitempty"`
	Count json.RawMessage `json:"count,omitempty"`
}

// facetDiem: `from ?? 0`, không có `to`.
type facetDiem struct {
	From  json.RawMessage `json:"from"`
	Count json.RawMessage `json:"count,omitempty"`
}

// errMapES: response ES không map được. Nest ném TypeError (hay lỗi parse)
// BÊN TRONG searchViaElasticsearch, tức trong breaker: service tính một
// failure rồi chạy FTS (spec §13.B, KS1d Nn §1.1).
var errMapES = errors.New("search: không map được response ES")

func loiMap(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errMapES}, args...)...)
}

// errESKhongPhaiJSON: thân response ES không phải JSON. ES luôn trả
// Content-Type JSON, nên bên Nest đây là DeserializationError của
// Serializer.deserialize (@elastic/transport 8.4.1, Serializer.js:55-64), không
// phải TypeError như các lỗi map khác (search_es_errors_total, tenLoiMap).
var errESKhongPhaiJSON = loiMap("response ES không phải JSON")

// Bộ đọc giá trị JSON theo ngữ nghĩa của JS. Văn bản nil là undefined; mỗi
// tầng object được parse đúng một lần thành map, và đọc thuộc tính của một
// giá trị không phải object (số, chuỗi, bool, mảng — không key nào Nest đọc có
// trên prototype của chúng) ra undefined nhờ map nil.
func laVangHoacNull(v json.RawMessage) bool { return v == nil || laNullJSON(v) }

// kyTuDau: byte đầu khác khoảng trắng JSON của một giá trị đã hợp lệ.
func kyTuDau(v json.RawMessage) byte {
	t := bytes.TrimLeft(v, " \t\r\n")
	if len(t) == 0 {
		return 0
	}
	return t[0]
}

// doiTuong: v là object ⇒ các thành viên (key trùng: giá trị sau thắng, như
// JSON.parse); không phải object (kể cả undefined, null) ⇒ map nil.
func doiTuong(v json.RawMessage) (map[string]json.RawMessage, error) {
	if kyTuDau(v) != '{' {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(v, &m); err != nil {
		return nil, loiMap("đọc object: %v", err)
	}
	return m, nil
}

// mang: v là mảng ⇒ các phần tử; không phải mảng ⇒ nil, false.
func mang(v json.RawMessage) ([]json.RawMessage, bool, error) {
	if kyTuDau(v) != '[' {
		return nil, false, nil
	}
	var ds []json.RawMessage
	if err := json.Unmarshal(v, &ds); err != nil {
		return nil, false, loiMap("đọc mảng: %v", err)
	}
	return ds, true, nil
}

// mangHoacRong là `(v ?? []).map(…)`: undefined/null ⇒ []; mảng ⇒ phần tử;
// còn lại (object, số, chuỗi…) ⇒ TypeError (`.map is not a function`).
func mangHoacRong(v json.RawMessage, ten string) ([]json.RawMessage, error) {
	if laVangHoacNull(v) {
		return nil, nil
	}
	ds, la, err := mang(v)
	if err != nil {
		return nil, err
	}
	if !la {
		return nil, loiMap("%s không phải mảng", ten)
	}
	return ds, nil
}

// soJS: giá trị của một số JSON như Number của JS (tràn ⇒ ±Inf, quá nhỏ ⇒ 0).
func soJS(v json.RawMessage) float64 {
	f, _ := strconv.ParseFloat(string(bytes.Trim(v, " \t\r\n")), 64) // lỗi chỉ khi tràn, f đã là ±Inf
	return f
}

// laSo: v là một số JSON.
func laSo(v json.RawMessage) bool {
	c := kyTuDau(v)
	return c == '-' || c >= '0' && c <= '9'
}

// laTruthy: giá trị JSON là truthy của JS (undefined, null, false, 0, -0 và
// chuỗi rỗng là falsy; mảng và object, kể cả rỗng, là truthy).
func laTruthy(v json.RawMessage) bool {
	if laVangHoacNull(v) {
		return false
	}
	switch t := string(bytes.Trim(v, " \t\r\n")); {
	case t == "false", t == `""`:
		return false
	case laSo(v):
		return soJS(v) != 0
	}
	return true
}

// chuan là jsjson.Normalize của một giá trị có mặt; nil (undefined) giữ nil.
func chuan(v json.RawMessage) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	n, err := jsjson.Normalize(v)
	if err != nil {
		return nil, loiMap("chuẩn hoá giá trị: %v", err)
	}
	return n, nil
}

// mapKetQuaES port phần sau `es.search` của searchViaElasticsearch
// (search.service.ts:215-268) trên response ES thô (status 2xx), cho d
// (limit, q):
//   - items giữ thứ tự hit; `_source` vắng hay null ⇒ lỗi (`hit._source!`
//     rồi TypeError); nameHighlight = `highlight?.name?.[0]`;
//   - totalEstimate = `hits.total.value` khi total là object (null ⇒
//     TypeError), total khi là số, vắng ⇒ 0;
//   - nextCursor chỉ khi `hits.length === limit` và `lastHit.sort` truthy
//     (trang vừa đủ vẫn có cursor);
//   - facets luôn có ba mảng; số của ES (1000000.0, 2.0E7) in lại kiểu JS;
//   - didYouMean chỉ xét khi items < 3: entry đầu có options, text khác
//     ToLowerJS(q) (NB-011); mặc định null.
//
// data là `json.Marshal` của duLieuTimKiem (escape HTML như envelope của
// httpx, ID-009): byte cache trùng byte `data` trên dây, hit hay miss đều ra
// cùng response. soItem = len(items), cho log và search_log.
//
// Lỗi (errMapES) là failure của breaker như Nest: body không phải JSON,
// `hits` vắng, hit null, bucket null, did_you_mean không phải mảng… Byte
// không phải UTF-8 được thay U+FFFD trước, như `Buffer.toString()` của client
// ES Node.
func mapKetQuaES(raw []byte, d timKiemDTO) (json.RawMessage, int, error) {
	if !utf8.Valid(raw) {
		raw = []byte(pagination.GiaiUTF8Node(raw))
	}
	if !json.Valid(raw) {
		return nil, 0, errESKhongPhaiJSON
	}
	goc, err := doiTuong(raw)
	if err != nil {
		return nil, 0, err
	}
	// `result.hits.hits`: result null hay không phải object, hay `hits` vắng
	// hoặc null ⇒ TypeError. `hits` là số, chuỗi, mảng ⇒ mọi thuộc tính của nó
	// undefined.
	if laVangHoacNull(goc["hits"]) {
		return nil, 0, loiMap("response ES không có hits")
	}
	hitsNgoai, err := doiTuong(goc["hits"])
	if err != nil {
		return nil, 0, err
	}
	dsHit, err := mangHoacRong(hitsNgoai["hits"], "hits.hits")
	if err != nil {
		return nil, 0, err
	}
	kq := duLieuTimKiem{Items: make([]sanPhamTimKiem, 0, len(dsHit)), Backend: "elasticsearch"}
	var hitCuoi map[string]json.RawMessage
	for i, h := range dsHit {
		if laNullJSON(h) {
			return nil, 0, loiMap("hit %d là null", i)
		}
		if hitCuoi, err = doiTuong(h); err != nil {
			return nil, 0, err
		}
		sp, err := sanPhamTuHit(hitCuoi)
		if err != nil {
			return nil, 0, fmt.Errorf("hit %d: %w", i, err)
		}
		kq.Items = append(kq.Items, sp)
	}
	if len(dsHit) > 0 && float64(len(dsHit)) == d.Limit && laTruthy(hitCuoi["sort"]) {
		n, err := chuan(hitCuoi["sort"])
		if err != nil {
			return nil, 0, err
		}
		c := maCursor(n)
		kq.NextCursor = &c
	}
	if kq.Facets, err = facetTuAggs(goc["aggregations"]); err != nil {
		return nil, 0, err
	}
	if kq.TotalEstimate, err = tongUocLuong(hitsNgoai["total"]); err != nil {
		return nil, 0, err
	}
	if kq.DidYouMean, err = coPhaiYTu(goc["suggest"], len(kq.Items), d.Q); err != nil {
		return nil, 0, err
	}
	data, err := json.Marshal(kq)
	if err != nil {
		return nil, 0, err
	}
	return data, len(kq.Items), nil
}

// sanPhamTuHit dựng một item từ các thành viên của một hit (nil khi hit không
// phải object: `_source` undefined).
func sanPhamTuHit(hit map[string]json.RawMessage) (sanPhamTimKiem, error) {
	src := hit["_source"]
	if laVangHoacNull(src) {
		return sanPhamTimKiem{}, loiMap("hit thiếu _source")
	}
	props, err := doiTuong(src) // _source không phải object ⇒ mọi field undefined
	if err != nil {
		return sanPhamTimKiem{}, err
	}
	var loi error
	lay := func(k string) json.RawMessage {
		if loi != nil {
			return nil
		}
		v, err := chuan(props[k])
		loi = err
		return v
	}
	sp := sanPhamTimKiem{
		ProductID:    lay("productId"),
		ShopID:       lay("shopId"),
		Name:         lay("name"),
		Slug:         lay("slug"),
		ThumbnailURL: lay("thumbnailUrl"),
		MinPrice:     lay("minPrice"),
		MaxPrice:     lay("maxPrice"),
		AvgRating:    lay("avgRating"),
		ReviewCount:  lay("reviewCount"),
		SoldCount:    lay("soldCount"),
		IsFlashSale:  lay("isFlashSale"),
	}
	if loi != nil {
		return sanPhamTimKiem{}, loi
	}
	if laVangHoacNull(sp.Slug) {
		sp.Slug = sp.ProductID
	}
	if laVangHoacNull(sp.ThumbnailURL) {
		sp.ThumbnailURL = json.RawMessage(`""`)
	}
	if laVangHoacNull(sp.SoldCount) {
		sp.SoldCount = json.RawMessage(`0`)
	}
	if sp.NameHighlight, err = toSangTen(hit["highlight"]); err != nil {
		return sanPhamTimKiem{}, err
	}
	return sp, nil
}

// toSangTen là `highlight?.name?.[0]`: highlight hay name vắng/null ⇒
// undefined; name là mảng (dạng ES luôn trả) ⇒ phần tử đầu (mảng rỗng ⇒
// undefined); object ⇒ thành viên "0"; chuỗi ⇒ đơn vị UTF-16 đầu
// (donViUTF16Dau); số, bool ⇒ undefined.
func toSangTen(highlight json.RawMessage) (json.RawMessage, error) {
	hl, err := doiTuong(highlight)
	if err != nil {
		return nil, err
	}
	ten := hl["name"]
	if ds, la, err := mang(ten); err != nil || la {
		if err != nil || len(ds) == 0 {
			return nil, err
		}
		return chuan(ds[0])
	}
	if kyTuDau(ten) == '"' {
		n, err := chuan(ten)
		if err != nil {
			return nil, err
		}
		return donViUTF16Dau(n), nil
	}
	m, err := doiTuong(ten)
	if err != nil {
		return nil, err
	}
	return chuan(m["0"])
}

// donViUTF16Dau là `s[0]` của JS trên văn bản chuỗi n đã chuẩn hoá (dạng
// JSON.stringify): chuỗi rỗng ⇒ undefined (nil); escape đầu (`\n`, `\"`,
// hay escape sáu ký tự của ký tự điều khiển và surrogate lẻ) giữ nguyên; ký
// tự ngoài BMP ⇒ nửa đầu của cặp surrogate, in như JSON.stringify in
// surrogate lẻ.
func donViUTF16Dau(n json.RawMessage) json.RawMessage {
	s := n[1 : len(n)-1]
	switch {
	case len(s) == 0:
		return nil
	case s[0] == '\\' && len(s) > 1 && s[1] == 'u':
		return json.RawMessage(`"` + string(s[:6]) + `"`)
	case s[0] == '\\':
		return json.RawMessage(`"` + string(s[:2]) + `"`)
	}
	r, kc := utf8.DecodeRune(s)
	if r < 0x10000 {
		return json.RawMessage(`"` + string(s[:kc]) + `"`)
	}
	cao, _ := utf16.EncodeRune(r)
	return json.RawMessage(fmt.Sprintf(`"%cu%04x"`, '\\', cao))
}

// facetTuAggs là extractFacets(result.aggregations): `aggs?.<tên>?.buckets ??
// []` rồi `.map`.
func facetTuAggs(aggregations json.RawMessage) (facetTimKiem, error) {
	f := facetTimKiem{Categories: []facetDanhMuc{}, PriceRanges: []facetGia{}, Ratings: []facetDiem{}}
	aggs, err := doiTuong(aggregations)
	if err != nil {
		return facetTimKiem{}, err
	}
	bucket := func(ten string) ([]map[string]json.RawMessage, error) {
		agg, err := doiTuong(aggs[ten])
		if err != nil {
			return nil, err
		}
		ds, err := mangHoacRong(agg["buckets"], ten+".buckets")
		if err != nil {
			return nil, err
		}
		ra := make([]map[string]json.RawMessage, 0, len(ds))
		for _, e := range ds {
			if laNullJSON(e) {
				return nil, loiMap("%s.buckets có phần tử null", ten)
			}
			m, err := doiTuong(e) // bucket không phải object ⇒ mọi field undefined
			if err != nil {
				return nil, err
			}
			ra = append(ra, m)
		}
		return ra, nil
	}
	var loi error
	lay := func(m map[string]json.RawMessage, k string) json.RawMessage {
		if loi != nil {
			return nil
		}
		v, err := chuan(m[k])
		loi = err
		return v
	}
	ds, err := bucket("categories")
	if err != nil {
		return facetTimKiem{}, err
	}
	for _, b := range ds {
		f.Categories = append(f.Categories, facetDanhMuc{CategoryID: lay(b, "key"), Count: lay(b, "doc_count")})
	}
	if ds, err = bucket("price_ranges"); err != nil {
		return facetTimKiem{}, err
	}
	for _, b := range ds {
		f.PriceRanges = append(f.PriceRanges, facetGia{From: lay(b, "from"), To: lay(b, "to"), Count: lay(b, "doc_count")})
	}
	if ds, err = bucket("ratings"); err != nil {
		return facetTimKiem{}, err
	}
	for _, b := range ds {
		tu := lay(b, "from")
		if laVangHoacNull(tu) {
			tu = json.RawMessage(`0`)
		}
		f.Ratings = append(f.Ratings, facetDiem{From: tu, Count: lay(b, "doc_count")})
	}
	if loi != nil {
		return facetTimKiem{}, loi
	}
	return f, nil
}

// tongUocLuong: `typeof total === 'object' ? total.value : (total ?? 0)` —
// typeof null cũng là 'object' nên total null ⇒ TypeError; object hay mảng ⇒
// .value (vắng ⇒ undefined, mất key); vắng ⇒ 0; còn lại giữ nguyên.
func tongUocLuong(tong json.RawMessage) (json.RawMessage, error) {
	switch c := kyTuDau(tong); {
	case tong == nil:
		return json.RawMessage(`0`), nil
	case laNullJSON(tong):
		return nil, loiMap("hits.total là null")
	case c == '{' || c == '[':
		m, err := doiTuong(tong)
		if err != nil {
			return nil, err
		}
		return chuan(m["value"])
	}
	return chuan(tong)
}

// coPhaiYTu là nhánh didYouMean (search.service.ts:245-258, NB-011) trên
// result.suggest: chỉ khi soItem < 3 và `suggest?.did_you_mean` truthy. Duyệt
// entry: `options.length > 0` thì lấy options[0]; text khác ToLowerJS(q) ⇒
// lấy (text vắng ⇒ undefined, mất key), bằng ⇒ xét entry kế. Mặc định null.
func coPhaiYTu(suggest json.RawMessage, soItem int, q string) (json.RawMessage, error) {
	macDinh := json.RawMessage(`null`)
	if soItem >= 3 {
		return macDinh, nil
	}
	gy, err := doiTuong(suggest)
	if err != nil || !laTruthy(gy["did_you_mean"]) {
		return macDinh, err
	}
	ds, la, err := mang(gy["did_you_mean"])
	if err != nil {
		return nil, err
	}
	if !la {
		return nil, loiMap("suggest.did_you_mean không phải mảng") // for…of: TypeError
	}
	lc := jsquery.ToLowerJS(q)
	for _, e := range ds {
		if laNullJSON(e) {
			return nil, loiMap("did_you_mean có entry null")
		}
		muc, err := doiTuong(e)
		if err != nil {
			return nil, err
		}
		if laVangHoacNull(muc["options"]) {
			return nil, loiMap("did_you_mean thiếu options") // options.length: TypeError
		}
		best, co, err := tuyChonDau(muc["options"])
		if err != nil {
			return nil, err
		}
		if !co {
			continue
		}
		if laVangHoacNull(best) {
			return nil, loiMap("options[0] là undefined/null") // best.text: TypeError
		}
		bm, err := doiTuong(best)
		if err != nil {
			return nil, err
		}
		text := bm["text"]
		if kyTuDau(text) == '"' {
			var s string
			if err := json.Unmarshal(text, &s); err != nil {
				return nil, loiMap("options[0].text: %v", err)
			}
			if s == lc {
				continue
			}
		}
		return chuan(text)
	}
	return macDinh, nil
}

// tuyChonDau là `options.length > 0` rồi `options[0]` (options khác
// undefined/null):
//   - mảng (dạng ES luôn trả) ⇒ phần tử đầu, rỗng ⇒ không có;
//   - chuỗi khác rỗng ⇒ một ký tự: `.text` của nó là undefined;
//   - object có `length` là số dương ⇒ thành viên "0" (vắng ⇒ undefined ⇒
//     TypeError ở `.text`);
//   - còn lại (số, bool, object không có length số dương) ⇒ không có.
func tuyChonDau(opts json.RawMessage) (json.RawMessage, bool, error) {
	ds, la, err := mang(opts)
	switch {
	case err != nil:
		return nil, false, err
	case la:
		if len(ds) == 0 {
			return nil, false, nil
		}
		return ds[0], true, nil
	case kyTuDau(opts) == '"':
		return json.RawMessage(`"?"`), string(bytes.TrimSpace(opts)) != `""`, nil
	}
	m, err := doiTuong(opts)
	if err != nil || !laSo(m["length"]) || soJS(m["length"]) <= 0 {
		return nil, false, err
	}
	return m["0"], true, nil
}
