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
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// Corpus body ES của suggest, sinh bằng CHÍNH probe của Task 6 (không sửa
// tay; spec SP1 §13.A "Body ES"):
//
//	tr '\n' '\0' < internal/search/testdata/body-es-suggest.path.txt \
//	  | xargs -0 node scripts/probe/p-search-es-body.mjs \
//	  > internal/search/testdata/body-es-suggest.jsonl
//
// Mỗi dòng là một path của file .path.txt, cùng thứ tự: 200 kèm bodyRaw (đúng
// chuỗi client ES của Nest gửi, sau gunzip) và cacheKeys (key cache kết quả
// và key queries mà Nest GET), hoặc 400 kèm msg của ValidationPipe.
const (
	fileDuongBodyES = "testdata/body-es-suggest.path.txt"
	fileBodyES      = "testdata/body-es-suggest.jsonl"
)

type dongBodyES struct {
	Path      string   `json:"path"`
	Route     string   `json:"route"`
	Status    int      `json:"status"`
	BodyRaw   string   `json:"bodyRaw"`
	CacheKeys []string `json:"cacheKeys"`
	Msg       []string `json:"msg"`
}

// docCorpusBodyES đọc corpus của suggest (docCorpusBody).
func docCorpusBodyES(t testing.TB) []dongBodyES {
	t.Helper()
	return docCorpusBody(t, fileDuongBodyES, fileBodyES, "suggest")
}

// docCorpusBody đọc một corpus body ES và kiểm nó đúng là output của probe
// cho ĐÚNG các path của file .path.txt, cùng thứ tự, cùng route.
func docCorpusBody(t testing.TB, fileDuong, fileBody, route string) []dongBodyES {
	t.Helper()
	raw, err := os.ReadFile(fileDuong)
	if err != nil {
		t.Fatal(err)
	}
	duong := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	f, err := os.Open(fileBody)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ds []dongBodyES
	for sc.Scan() {
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		var d dongBodyES
		if err := dec.Decode(&d); err != nil {
			t.Fatalf("%s:%d: %v", fileBody, len(ds)+1, err)
		}
		ds = append(ds, d)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ds) != len(duong) {
		t.Fatalf("%s có %d dòng, %s có %d path — sinh lại corpus", fileBody, len(ds), fileDuong, len(duong))
	}
	for i, d := range ds {
		if d.Path != duong[i] || d.Route != route {
			t.Fatalf("%s dòng %d: path %q route %q, muốn path %q route %s — sinh lại corpus", fileBody, i+1, d.Path,
				d.Route, duong[i], route)
		}
	}
	return ds
}

// rawQuery của một path trong corpus: phần sau '?' đầu tiên (không có '#').
func rawQuery(path string) string {
	_, q, _ := strings.Cut(path, "?")
	return q
}

// Body Go gửi ES trùng TỪNG BYTE body Nest gửi cho cùng path (spec SP1 §13.A
// "Body ES"), và key cache Go dùng là key Nest dùng với tiền tố v2 — tức
// ToLowerJS ra đúng lc của V8. Corpus phủ khoảng trắng JS (\t \n \v \f \r,
// NBSP, U+1680, U+2028, U+2029, U+3000, BOM), Garay, CJK Ext J, sigma, İ, ǅ,
// 26 × 𝐀, 50 × a; path 400 thì Nest không gọi ES và Go trả cùng msg[0].
func TestDungBodyGoiY_TrungByteNest(t *testing.T) {
	so200, so400, coU2028 := 0, 0, false
	for i, d := range docCorpusBodyES(t) {
		q, err := docSuggest(jsquery.Parse(rawQuery(d.Path)))
		if d.Status != 200 {
			so400++
			if err == nil {
				t.Errorf("dòng %d %s: Go nhận q %q, Nest 400 %q", i+1, d.Path, q, d.Msg)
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
		body, err := dungBodyGoiY(q)
		if err != nil {
			t.Fatalf("dòng %d: %v", i+1, err)
		}
		if string(body) != d.BodyRaw {
			t.Errorf("dòng %d %s: body Go khác byte Nest:\n  Go   %q\n  Nest %q", i+1, d.Path, body, d.BodyRaw)
		}
		coU2028 = coU2028 || strings.ContainsRune(d.BodyRaw, 0x2028)
		lc := jsquery.ToLowerJS(q)
		muon := []string{appredis.Keys.SearchV2SuggestResult(lc), appredis.Keys.SearchV2SuggestQueries(lc)}
		var nest []string
		for _, k := range d.CacheKeys {
			nest = append(nest, "search:v2:"+strings.TrimPrefix(k, "search:"))
		}
		if strings.Join(nest, "\n") != strings.Join(muon, "\n") {
			t.Errorf("dòng %d %s: key Go %q, key Nest (thêm v2) %q", i+1, d.Path, muon, nest)
		}
	}
	// Chốt không xanh rỗng: corpus phải còn đủ ca, kể cả U+2028 mà
	// encoding/json luôn escape (dungBodyGoiY phải đưa về byte thô).
	if so200 < 44 || so400 < 14 || !coU2028 {
		t.Errorf("corpus có %d dòng 200, %d dòng 400, có U+2028 thô: %v — muốn ≥ 44, ≥ 14, có", so200, so400, coU2028)
	}
}

// Body của `bronze` viết tường minh (spec §13.A): must là object, filter đúng
// thứ tự, không khoảng trắng; <, >, & và U+2028 không bị escape.
func TestDungBodyGoiY_BronzeVaKyTuDacBiet(t *testing.T) {
	const muon = `{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"bronze","operator":"and"}}},` +
		`"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,` +
		`"_source":["productId","name","slug","thumbnailUrl","minPrice"]}`
	b, err := dungBodyGoiY("bronze")
	if err != nil || string(b) != muon {
		t.Errorf("body = %s (%v)\nmuốn %s", b, err, muon)
	}
	// ~ là gạch chéo ngược trong chuỗi muốn (tránh escape unicode dạng văn
	// bản trong mã nguồn). \v thành ~u000b, dấu nháy thành ~", U+2028 để thô.
	ls := string(rune(0x2028))
	b, err = dungBodyGoiY("a<b>&c" + ls + "\x0b\"")
	muon2 := strings.ReplaceAll(`"query":"a<b>&c`+ls+`~u000b~"","operator"`, "~", `\`)
	if err != nil || !strings.Contains(string(b), muon2) {
		t.Errorf("body = %q (%v), muốn chứa %q", b, err, muon2)
	}
}

func TestSanPhamTuKetQuaES(t *testing.T) {
	for _, ca := range []struct {
		ten, es, muon string
	}{
		{"đủ 5 field, giữ thứ tự hit, số theo JS",
			`{"took":3,"hits":{"total":{"value":2},"hits":[` +
				`{"_id":"b","_source":{"minPrice":120000.5,"name":"Seed","productId":"p2","slug":"seed","thumbnailUrl":"https://x/1.jpg"}},` +
				`{"_id":"a","_source":{"productId":"p1","name":"A","slug":"a","thumbnailUrl":"","minPrice":0}}]}}`,
			`[{"productId":"p2","name":"Seed","slug":"seed","thumbnailUrl":"https://x/1.jpg","minPrice":120000.5},` +
				`{"productId":"p1","name":"A","slug":"a","thumbnailUrl":"","minPrice":0}]`},
		{"số in như Number.prototype.toString", `{"hits":{"hits":[{"_source":{"productId":"p","minPrice":1e21}},{"_source":{"productId":"q","minPrice":1.50}}]}}`,
			`[{"productId":"p","slug":"p","thumbnailUrl":"","minPrice":1e+21},{"productId":"q","slug":"q","thumbnailUrl":"","minPrice":1.5}]`},
		{"slug vắng hay null ⇒ productId; thumbnailUrl vắng hay null ⇒ ''",
			`{"hits":{"hits":[{"_source":{"productId":"p1","slug":null,"thumbnailUrl":null}},{"_source":{"productId":"p2"}}]}}`,
			`[{"productId":"p1","slug":"p1","thumbnailUrl":""},{"productId":"p2","slug":"p2","thumbnailUrl":""}]`},
		{"productId vắng ⇒ mất key, slug cũng mất; null ⇒ null",
			`{"hits":{"hits":[{"_source":{"name":"x"}},{"_source":{"productId":null,"name":null,"minPrice":null}}]}}`,
			`[{"name":"x","thumbnailUrl":""},{"productId":null,"name":null,"slug":null,"thumbnailUrl":"","minPrice":null}]`},
		{"slug rỗng vẫn là slug (?? chỉ bắt null/undefined)", `{"hits":{"hits":[{"_source":{"productId":"p","slug":"","thumbnailUrl":0}}]}}`,
			`[{"productId":"p","slug":"","thumbnailUrl":0}]`},
		{"hits.hits vắng ⇒ []", `{"hits":{"total":{"value":0}}}`, `[]`},
		{"hits.hits null ⇒ []", `{"hits":{"hits":null}}`, `[]`},
		{"hits.hits rỗng ⇒ []", `{"hits":{"hits":[]}}`, `[]`},
	} {
		got, err := sanPhamTuKetQuaES([]byte(ca.es))
		if err != nil {
			t.Errorf("%s: lỗi %v", ca.ten, err)
			continue
		}
		b, _ := json.Marshal(got)
		if string(b) != ca.muon {
			t.Errorf("%s:\n  = %s\nmuốn %s", ca.ten, b, ca.muon)
		}
	}
}

// Chuỗi trong _source đi qua jsjson.Normalize: escape giải về ký tự thật như
// JSON.parse, rồi in như JSON.stringify — <, > và U+2028 để thô (envelope của
// httpx escape chúng trên dây, ID-009). ~ là gạch chéo ngược.
func TestSanPhamTuKetQuaES_ChuoiTheoJSONStringify(t *testing.T) {
	es := strings.ReplaceAll(`{"hits":{"hits":[{"_source":{"productId":"p","name":"~u0041<b>~u2028~t"}}]}}`, "~", `\`)
	got, err := sanPhamTuKetQuaES([]byte(es))
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, lỗi %v", got, err)
	}
	if muon := `"A<b>` + string(rune(0x2028)) + `\t"`; string(got[0].Name) != muon {
		t.Errorf("name = %q, muốn %q", got[0].Name, muon)
	}
}

// Hit thiếu _source (Nest: TypeError ⇒ 500), response không có hits, và mọi
// dạng ES không trả được: lỗi, không phải [].
func TestSanPhamTuKetQuaES_Loi(t *testing.T) {
	for _, ca := range []struct {
		ten, es     string
		thieuSource bool
	}{
		{"hit thiếu _source", `{"hits":{"hits":[{"_id":"a"}]}}`, true},
		{"_source null", `{"hits":{"hits":[{"_source":{"productId":"p"}},{"_source":null}]}}`, true},
		{"hit null", `{"hits":{"hits":[null]}}`, true},
		{"không có hits", `{"took":1}`, false},
		{"hits null", `{"hits":null}`, false},
		{"_source không phải object", `{"hits":{"hits":[{"_source":[1]}]}}`, false},
		{"không phải JSON", `{`, false},
	} {
		got, err := sanPhamTuKetQuaES([]byte(ca.es))
		if err == nil || got != nil {
			t.Errorf("%s: got %v, lỗi %v; muốn lỗi", ca.ten, got, err)
			continue
		}
		if errors.Is(err, errHitThieuSource) != ca.thieuSource {
			t.Errorf("%s: lỗi %v, errHitThieuSource = %v", ca.ten, err, !ca.thieuSource)
		}
	}
}
