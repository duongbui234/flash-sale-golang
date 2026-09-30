package search

import (
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Corpus body ES của /search, sinh bằng probe p-search-es-body.mjs (offline:
// ValidationPipe + SearchService THẬT của dist, client ES thật trỏ vào ES giả
// của probe; không sửa tay; spec SP1 §13.B "Body ES"):
//
//	tr '\n' '\0' < internal/search/testdata/body-es-search.path.txt \
//	  | xargs -0 node scripts/probe/p-search-es-body.mjs \
//	  > internal/search/testdata/body-es-search.jsonl
//
// 48 path đầu là đúng 48 query của corpus KS1d Sr (Q01–Q48, cùng thứ tự; 47
// path 200 và 1 path 400 — NFD); sau đó là các ca thêm của lát 1d.2: cursor
// (NB-002, NB-010), số không @Max, filter rỗng, Boolean(), q có U+2028,
// U+2029, \v, BOM, Garay; và 400.
const (
	fileDuongBodyTimKiem = "testdata/body-es-search.path.txt"
	fileBodyTimKiem      = "testdata/body-es-search.jsonl"
)

// Body Go gửi ES trùng TỪNG BYTE body Nest gửi cho cùng path (spec SP1 §13.B
// "Body ES"), gồm 48 body của corpus KS1d; path 400 thì Nest không gọi ES và
// Go trả cùng msg[0]. Review Focus (2), (3) của plan 1d.2 ở mức body: cursor
// rác/object ⇒ không search_after, mảng bất kỳ ⇒ search_after nguyên dạng
// JSON.stringify (1e400 ⇒ null); limit=10001, 1e21, minPrice ≥ 2^63 đi
// nguyên vào body (ES 400 ⇒ FTS ở service).
func TestDungBodyTimKiem_TrungByteNest(t *testing.T) {
	so200, so400, soSearchAfter := 0, 0, 0
	coU2028, coSize1e21 := false, false
	for i, d := range docCorpusBody(t, fileDuongBodyTimKiem, fileBodyTimKiem, "search") {
		dto, err := docTimKiem(jsquery.Parse(rawQuery(d.Path)))
		if d.Status != 200 {
			so400++
			if err == nil {
				t.Errorf("dòng %d %s: Go nhận, Nest 400 %q", i+1, d.Path, d.Msg)
			} else if status, msg := httpx.StatusFor(err); status != d.Status || len(d.Msg) == 0 || msg != d.Msg[0] {
				t.Errorf("dòng %d %s: Go %d %q, Nest %d %q", i+1, d.Path, status, msg, d.Status, d.Msg)
			}
			continue
		}
		so200++
		if err != nil {
			t.Errorf("dòng %d %s: Go 400 %v, Nest 200", i+1, d.Path, err)
			continue
		}
		body, err := dungBodyTimKiem(dto)
		if err != nil {
			t.Fatalf("dòng %d: %v", i+1, err)
		}
		if string(body) != d.BodyRaw {
			t.Errorf("dòng %d %s: body Go khác byte Nest:\n  Go   %s\n  Nest %s", i+1, d.Path, body, d.BodyRaw)
		}
		if strings.Contains(d.BodyRaw, `"search_after":`) {
			soSearchAfter++
		}
		coU2028 = coU2028 || strings.ContainsRune(d.BodyRaw, 0x2028)
		coSize1e21 = coSize1e21 || strings.Contains(d.BodyRaw, `"size":1e+21,`)
	}
	// Chốt không xanh rỗng (con số lúc sinh corpus: 96 path, 90 dòng 200, 6
	// dòng 400, 12 body có search_after).
	if so200 < 90 || so400 < 6 || soSearchAfter < 12 || !coU2028 || !coSize1e21 {
		t.Errorf("corpus có %d dòng 200, %d dòng 400, %d search_after, U+2028 thô: %v, size 1e+21: %v"+
			" — muốn ≥ 90, ≥ 6, ≥ 12, có, có", so200, so400, soSearchAfter, coU2028, coSize1e21)
	}
}

// Body gốc của spec §13.B viết tường minh (`q=soap`), độc lập với corpus; rồi
// đủ filter đúng thứ tự buildFilters và search_after ở cuối body.
func TestDungBodyTimKiem_BodyCuaSpec(t *testing.T) {
	const goc = `{"query":{"function_score":{"query":{"bool":{"must":[{"multi_match":{"query":"soap","fields":["name^3",` +
		`"description"],"fuzziness":"AUTO","operator":"and","minimum_should_match":"75%"}}],"filter":[{"term":` +
		`{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"functions":[{"field_value_factor":{"field":"soldCount",` +
		`"factor":0.1,"modifier":"log1p","missing":0}},{"field_value_factor":{"field":"avgRating","factor":0.5,` +
		`"modifier":"none","missing":3.5}},{"filter":{"term":{"isFlashSale":true}},"weight":1.3}],"score_mode":"sum",` +
		`"boost_mode":"multiply"}},"size":24,"track_total_hits":1000,"sort":[{"_score":"desc"},{"productId":"asc"}],` +
		`"aggs":{"categories":{"terms":{"field":"categoryPath","size":20}},"price_ranges":{"range":{"field":"minPrice",` +
		`"ranges":[{"to":1000000},{"from":1000000,"to":5000000},{"from":5000000,"to":20000000},{"from":20000000}]}},` +
		`"ratings":{"range":{"field":"avgRating","ranges":[{"from":4},{"from":3,"to":4},{"from":1,"to":3}]}}},` +
		`"highlight":{"fields":{"name":{}},"pre_tags":["<mark>"],"post_tags":["</mark>"]},"suggest":{"did_you_mean":` +
		`{"text":"soap","term":{"field":"name","suggest_mode":"popular","max_edits":2}}}}`
	for _, ca := range []struct {
		query string
		muon  func(string) string
	}{
		{"q=soap", func(s string) string { return s }},
		{"q=soap&sort=rating&limit=3", func(s string) string {
			s = strings.Replace(s, `"size":24`, `"size":3`, 1)
			return strings.Replace(s, `"sort":[{"_score":"desc"},{"productId":"asc"}]`,
				`"sort":[{"avgRating":"desc"},{"reviewCount":"desc"},{"productId":"asc"}]`, 1)
		}},
		// Thứ tự trong query ngược với thứ tự filter: filter theo buildFilters.
		{"q=soap&rating=4&maxPrice=0&isFlashSale=false&minPrice=-0&shopId=s&category=c&cursor=WzFd", func(s string) string {
			s = strings.Replace(s, `{"term":{"status":"ACTIVE"}}]`, `{"term":{"status":"ACTIVE"}},{"term":{"categoryPath":"c"}},`+
				`{"term":{"shopId":"s"}},{"term":{"isFlashSale":true}},{"range":{"minPrice":{"gte":0,"lte":0}}},`+
				`{"range":{"avgRating":{"gte":4}}}]`, 1)
			return strings.TrimSuffix(s, "}") + `,"search_after":[1]}`
		}},
		// Chuỗi rỗng như vắng; cursor object ⇒ không search_after.
		{"q=soap&category=&shopId=&cursor=eyJhIjoxfQ", func(s string) string { return s }},
	} {
		dto, err := docTimKiem(jsquery.Parse(ca.query))
		if err != nil {
			t.Fatalf("%s: %v", ca.query, err)
		}
		body, err := dungBodyTimKiem(dto)
		if muon := ca.muon(goc); err != nil || string(body) != muon {
			t.Errorf("%s: body = %s (%v)\nmuốn %s", ca.query, body, err, muon)
		}
	}
}
