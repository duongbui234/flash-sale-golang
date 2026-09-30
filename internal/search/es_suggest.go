// internal/search/es_suggest.go
//
// Body Elasticsearch của suggest và phép map hit (spec SP1 §13.A "Body ES",
// "Response"; KS1d Sg §3, §4). Chỉ dựng byte và đọc byte: lời gọi ES nằm ở
// service_suggest.go.
package search

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// aliasSanPham là alias index mà Nest tìm (SEARCH_INDEX_ALIAS,
// constants/search-events.ts:1).
const aliasSanPham = "products"

// soGoiY: `size: 5` của body ES (search-suggest.service.ts:58) và cũng là
// trần của suggestions (`.slice(0, 5)`, :101).
const soGoiY = 5

// bodyGoiY là body `es.search` của suggestProducts
// (search-suggest.service.ts:49-61). Field theo ĐÚNG thứ tự key của object
// literal Nest dựng (query → size → _source; bool: must → filter), vì client
// ES của Nest gửi JSON.stringify của object đó. `must` là OBJECT, không phải
// mảng.
type bodyGoiY struct {
	Query  queryGoiY `json:"query"`
	Size   int       `json:"size"`
	Source []string  `json:"_source"`
}

type queryGoiY struct {
	Bool boolGoiY `json:"bool"`
}

type boolGoiY struct {
	Must   mustGoiY   `json:"must"`
	Filter [2]locTerm `json:"filter"`
}

type mustGoiY struct {
	Match matchGoiY `json:"match"`
}

type matchGoiY struct {
	NameAutocomplete khopGoiY `json:"name.autocomplete"`
}

type khopGoiY struct {
	Query    string `json:"query"`
	Operator string `json:"operator"`
}

// locTerm là một phần tử của filter: `{"term": {…}}`.
type locTerm struct {
	Term any `json:"term"`
}

type termDaXoa struct {
	IsDeleted bool `json:"isDeleted"`
}

type termTrangThai struct {
	Status string `json:"status"`
}

// dungBodyGoiY trả ĐÚNG byte body mà Nest gửi cho q (so byte với body chụp
// bằng scripts/probe/p-search-es-body.mjs: TestDungBodyGoiY_TrungByteNest).
// q đi nguyên văn, không trim, không hạ chữ.
//
// Encoder SetEscapeHTML(false) giữ <, >, & như JSON.stringify. Riêng U+2028 và
// U+2029 thì encoding/json LUÔN escape (thành chuỗi sáu ký tự), còn
// JSON.stringify để nguyên, và q hợp lệ có thể chứa chúng (khoảng trắng của
// JS). jsjson.Normalize đưa kết quả về đúng byte của
// JSON.stringify(JSON.parse(…)); thứ tự key giữ nguyên vì không key nào là chỉ
// số mảng.
func dungBodyGoiY(q string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err := enc.Encode(bodyGoiY{
		Query: queryGoiY{Bool: boolGoiY{
			Must: mustGoiY{Match: matchGoiY{NameAutocomplete: khopGoiY{Query: q, Operator: "and"}}},
			Filter: [2]locTerm{
				{Term: termDaXoa{IsDeleted: false}},
				{Term: termTrangThai{Status: "ACTIVE"}},
			},
		}},
		Size:   soGoiY,
		Source: []string{"productId", "name", "slug", "thumbnailUrl", "minPrice"},
	})
	if err != nil {
		return nil, err
	}
	return jsjson.Normalize(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

// ketQuaES là phần response `_search` mà suggest đọc: hits.hits[]._source.
type ketQuaES struct {
	Hits *struct {
		Hits []*hitES `json:"hits"`
	} `json:"hits"`
}

type hitES struct {
	Source json.RawMessage `json:"_source"`
}

// errHitThieuSource: hit không có `_source` (hay `_source: null`). Nest ném
// TypeError ở `source.productId` (`hit._source!`) ⇒ 500.
var errHitThieuSource = errors.New("search suggest: hit ES thiếu _source")

// sanPhamTuKetQuaES map response ES thành products, giữ thứ tự hit
// (search-suggest.service.ts:62-74):
//   - `result.hits` vắng hay null ⇒ lỗi (TypeError của Nest ⇒ 500);
//   - `hits.hits` vắng hay null ⇒ [] (`?? []`);
//   - hit null, `_source` vắng hay null ⇒ errHitThieuSource; `_source` không
//     phải object ⇒ lỗi (ES không bao giờ trả dạng đó).
//
// Kết quả luôn khác nil.
func sanPhamTuKetQuaES(raw []byte) ([]sanPhamGoiY, error) {
	var kq ketQuaES
	if err := json.Unmarshal(raw, &kq); err != nil {
		return nil, fmt.Errorf("search suggest: đọc response ES: %w", err)
	}
	if kq.Hits == nil {
		return nil, errors.New("search suggest: response ES không có hits")
	}
	ra := make([]sanPhamGoiY, 0, len(kq.Hits.Hits))
	for _, h := range kq.Hits.Hits {
		if h == nil || len(h.Source) == 0 || laNullJSON(h.Source) {
			return nil, errHitThieuSource
		}
		var src map[string]json.RawMessage
		if err := json.Unmarshal(h.Source, &src); err != nil {
			return nil, fmt.Errorf("search suggest: _source không phải object: %w", err)
		}
		sp, err := sanPhamTuSource(src)
		if err != nil {
			return nil, err
		}
		ra = append(ra, sp)
	}
	return ra, nil
}

// sanPhamTuSource dựng một phần tử products từ `_source`:
//   - productId, name, minPrice: chép; vắng ⇒ mất key, null ⇒ null;
//   - slug = `slug ?? productId`: slug vắng hay null thì lấy productId (vắng ⇒
//     mất key, null ⇒ null);
//   - thumbnailUrl = `thumbnailUrl ??` chuỗi rỗng.
func sanPhamTuSource(src map[string]json.RawMessage) (sanPhamGoiY, error) {
	var loi error
	lay := func(k string) json.RawMessage {
		v, co := src[k]
		if !co || loi != nil {
			return nil
		}
		n, err := jsjson.Normalize(v)
		if err != nil {
			loi = fmt.Errorf("search suggest: _source.%s: %w", k, err)
			return nil
		}
		return n
	}
	sp := sanPhamGoiY{
		ProductID:    lay("productId"),
		Name:         lay("name"),
		Slug:         lay("slug"),
		ThumbnailURL: lay("thumbnailUrl"),
		MinPrice:     lay("minPrice"),
	}
	if loi != nil {
		return sanPhamGoiY{}, loi
	}
	if sp.Slug == nil || laNullJSON(sp.Slug) {
		sp.Slug = sp.ProductID
	}
	if sp.ThumbnailURL == nil || laNullJSON(sp.ThumbnailURL) {
		sp.ThumbnailURL = json.RawMessage(`""`)
	}
	return sp, nil
}

// laNullJSON: v là giá trị JSON `null` (cho phép khoảng trắng JSON hai đầu).
func laNullJSON(v []byte) bool {
	return string(bytes.Trim(v, " \t\r\n")) == "null"
}
