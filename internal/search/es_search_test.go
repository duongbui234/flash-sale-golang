package search

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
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
	// Chốt không xanh rỗng (con số lúc sinh corpus với Nest 475ac71: 96 path,
	// 88 dòng 200, 8 dòng 400 — isFlashSale= và isFlashSale không bằng nay là
	// 400 —, 12 body có search_after).
	if so200 < 88 || so400 < 8 || soSearchAfter < 12 || !coU2028 || !coSize1e21 {
		t.Errorf("corpus có %d dòng 200, %d dòng 400, %d search_after, U+2028 thô: %v, size 1e+21: %v"+
			" — muốn ≥ 88, ≥ 8, ≥ 12, có, có", so200, so400, soSearchAfter, coU2028, coSize1e21)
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
				`{"term":{"shopId":"s"}},{"term":{"isFlashSale":false}},{"range":{"minPrice":{"gte":0,"lte":0}}},`+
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

// Corpus map response ES, ghi bằng p-search-es-map.mjs (spec SP1 §13.B "Map
// response ES"; không sửa tay):
//
//	node scripts/probe/p-search-es-map.mjs --chup internal/search/testdata/map-es-search.path.txt \
//	  > internal/search/testdata/map-es-search.jsonl
//
// Nguồn kỳ vọng: `data` là JSON.stringify của kết quả SearchService THẬT (dist,
// chạy offline như harness.cjs của KS1d) trên đúng esRaw của dòng đó.
//   - nguon "es-dev": esRaw là response mà ES dev trả cho body Nest dựng từ
//     path (probe gọi thẳng ES, chỉ đọc, hai lần phải trùng; took đặt 0); dòng
//     có `@cursor-truoc` trong .path.txt dùng nextCursor thật của dòng trước;
//   - nguon "tong-hop": esRaw dựng tay trong probe — field vắng/null,
//     highlight, total, facet, didYouMean, nextCursor, và các dạng làm Nest
//     ném (loi: tên + thông điệp lỗi JS).
const (
	fileDuongMapES = "testdata/map-es-search.path.txt"
	fileMapES      = "testdata/map-es-search.jsonl"
)

type dongMapES struct {
	Ten    string `json:"ten"`
	Nguon  string `json:"nguon"`
	Path   string `json:"path"`
	EsRaw  string `json:"esRaw"`
	Data   string `json:"data"`
	SoItem int    `json:"soItem"`
	Loi    string `json:"loi"`
}

func docCorpusMapES(t *testing.T) []dongMapES {
	t.Helper()
	f, err := os.Open(fileMapES)
	if err != nil {
		t.Fatalf("mở corpus map (sinh bằng p-search-es-map.mjs --chup): %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	var ds []dongMapES
	for n := 1; sc.Scan(); n++ {
		var d dongMapES
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&d); err != nil {
			t.Fatalf("%s dòng %d: %v", fileMapES, n, err)
		}
		ds = append(ds, d)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

// mapKetQuaES ra đúng `data` của Nest trên mọi response của corpus: data THÔ
// của Go phải trùng TỪNG BYTE json.HTMLEscape(JSON.stringify của Nest) — khác
// Nest chỉ ở escape HTML của json.Marshal (ID-009) — thứ tự key, key mất
// (nameHighlight, from/to của bucket), số kiểu JS ở item, facet và cursor
// (1000000.0 ⇒ 1000000, 2.0E7 ⇒ 20000000, sort 0.0 trong cursor),
// totalEstimate, nextCursor, didYouMean. Không chuẩn hoá data Go trước khi so:
// số in kiểu JS phải do mapKetQuaES (chuan) làm. Dòng Nest ném thì Go trả lỗi
// errMapES (failure của breaker ⇒ FTS).
func TestMapKetQuaES_KhopNestOffline(t *testing.T) {
	raw, err := os.ReadFile(fileDuongMapES)
	if err != nil {
		t.Fatal(err)
	}
	dsDuong := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	soESDev, soTongHop, soLoi, soCursor, soHighlight := 0, 0, 0, 0, 0
	for i, d := range docCorpusMapES(t) {
		switch d.Nguon {
		case "es-dev":
			if i >= len(dsDuong) || (d.Path != dsDuong[i] && !strings.Contains(dsDuong[i], "@cursor-truoc")) {
				t.Fatalf("dòng %d (%s): path %q không phải dòng %d của %s — sinh lại corpus", i+1, d.Ten, d.Path, i+1,
					fileDuongMapES)
			}
			soESDev++
		case "tong-hop":
			soTongHop++
		default:
			t.Fatalf("dòng %d: nguon lạ %q", i+1, d.Nguon)
		}
		dto, err := docTimKiem(jsquery.Parse(rawQuery(d.Path)))
		if err != nil {
			t.Fatalf("dòng %d (%s): %v", i+1, d.Ten, err)
		}
		data, soItem, err := mapKetQuaES([]byte(d.EsRaw), dto)
		if d.Loi != "" {
			soLoi++
			if err == nil || !errors.Is(err, errMapES) {
				t.Errorf("%s: Nest ném %q, Go trả %s (lỗi %v)", d.Ten, d.Loi, data, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: Go lỗi %v, Nest %s", d.Ten, err, d.Data)
			continue
		}
		if bytes.ContainsAny(data, "<>&") {
			t.Errorf("%s: data phải escape HTML như json.Marshal của envelope: %s", d.Ten, data)
		}
		var muon bytes.Buffer
		json.HTMLEscape(&muon, []byte(d.Data))
		if string(data) != muon.String() || soItem != d.SoItem {
			t.Errorf("%s: soItem Go %d, Nest %d\n  Go   %s\n  Nest %s", d.Ten, soItem, d.SoItem, data, muon.Bytes())
		}
		if strings.Contains(d.Data, `"nextCursor":"`) {
			soCursor++
		}
		if strings.Contains(d.Data, `"nameHighlight":"`) {
			soHighlight++
		}
	}
	// Chốt không xanh rỗng (con số lúc sinh corpus).
	if soESDev < len(dsDuong) || soTongHop < 50 || soLoi < 15 || soCursor < 8 || soHighlight < 2 {
		t.Errorf("corpus: %d dòng es-dev (muốn %d), %d tong-hop (≥ 50), %d lỗi (≥ 15), %d có nextCursor (≥ 8),"+
			" %d có nameHighlight (≥ 2)", soESDev, len(dsDuong), soTongHop, soLoi, soCursor, soHighlight)
	}
}

// Luật map của spec §13.B viết tường minh, độc lập với corpus: thứ tự key của
// data và item; nameHighlight mất key khi không có highlight trên name; slug
// ?? productId, thumbnailUrl ?? chuỗi rỗng; totalEstimate bỏ relation; trang vừa đủ
// (2 hit, limit 2) có nextCursor = base64url không padding của [0,"p2"] (0.0
// của ES in kiểu JS); bucket giá đầu mất from, cuối mất to, số ES in kiểu JS;
// ratings không có to; didYouMean khi items < 3 và text khác ToLowerJS(q).
// data THÔ so với json.HTMLEscape của data Nest mong đợi (name có `<b>`).
func TestMapKetQuaES_CuaSpec(t *testing.T) {
	const es = `{"took":3,"timed_out":false,"hits":{"total":{"value":1000,"relation":"gte"},"max_score":null,"hits":[` +
		`{"_id":"a","_score":38.461403,"_source":{"productId":"p1","shopId":"s1","name":"Seed <b>","slug":"seed",` +
		`"thumbnailUrl":"","minPrice":120000.5,"maxPrice":99000,"avgRating":3.68,"reviewCount":62,"soldCount":0,` +
		`"isFlashSale":false},"highlight":{"name":["<mark>Seed</mark> <b>"]},"sort":[38.461403,"p1"]},` +
		`{"_id":"b","_score":0.0,"_source":{"productId":"p2","name":"Khac","thumbnailUrl":null},"sort":[0.0,"p2"]}]},` +
		`"aggregations":{"categories":{"buckets":[{"key":"c1","doc_count":2}]},"price_ranges":{"buckets":[` +
		`{"key":"*-1000000.0","to":1000000.0,"doc_count":2},{"key":"2.0E7-*","from":2.0E7,"doc_count":0}]},` +
		`"ratings":{"buckets":[{"key":"1.0-3.0","from":1.0,"to":3.0,"doc_count":0},{"key":"4.0-*","from":4.0,` +
		`"doc_count":1}]}},"suggest":{"did_you_mean":[{"text":"seed","offset":0,"length":4,"options":[` +
		`{"text":"steel","score":0.75,"freq":3}]}]}}`
	const muon = `{"items":[{"productId":"p1","shopId":"s1","name":"Seed <b>","nameHighlight":"<mark>Seed</mark> <b>",` +
		`"slug":"seed","thumbnailUrl":"","minPrice":120000.5,"maxPrice":99000,"avgRating":3.68,"reviewCount":62,` +
		`"soldCount":0,"isFlashSale":false},{"productId":"p2","name":"Khac","slug":"p2","thumbnailUrl":"",` +
		`"soldCount":0}],"totalEstimate":1000,"nextCursor":"WzAsInAyIl0","facets":{"categories":[{"categoryId":"c1",` +
		`"count":2}],"priceRanges":[{"to":1000000,"count":2},{"from":20000000,"count":0}],"ratings":[{"from":1,` +
		`"count":0},{"from":4,"count":1}]},"didYouMean":"steel","degraded":false,"backend":"elasticsearch"}`
	dto, err := docTimKiem(jsquery.Parse("q=Seed&limit=2"))
	if err != nil {
		t.Fatal(err)
	}
	data, soItem, err := mapKetQuaES([]byte(es), dto)
	if err != nil {
		t.Fatal(err)
	}
	var muonThoat bytes.Buffer
	json.HTMLEscape(&muonThoat, []byte(muon))
	if string(data) != muonThoat.String() || soItem != 2 {
		t.Errorf("data = %s (soItem %d)\nmuốn %s", data, soItem, muonThoat.Bytes())
	}
	// Không trang vừa đủ (limit 24) ⇒ nextCursor null; q khác ⇒ text trùng
	// ToLowerJS(q) thì didYouMean null.
	dto, _ = docTimKiem(jsquery.Parse("q=STEEL"))
	data, _, err = mapKetQuaES([]byte(es), dto)
	if err != nil || !bytes.Contains(data, []byte(`"nextCursor":null,`)) || !bytes.Contains(data, []byte(`"didYouMean":null,`)) {
		t.Errorf("q=STEEL: data = %s (%v), muốn nextCursor null và didYouMean null", data, err)
	}
	// Lỗi khi map là failure của breaker (FTS): thiếu _source, JSON hỏng,
	// không có hits.
	for _, hong := range []string{`{"hits":{"hits":[{"_id":"a"}]}}`, `{`, `{"took":1}`, `{"hits":{"total":null}}`} {
		if _, _, err := mapKetQuaES([]byte(hong), dto); !errors.Is(err, errMapES) {
			t.Errorf("%s: lỗi %v, muốn errMapES", hong, err)
		}
	}
}
