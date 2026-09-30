package search

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// corpusJsquery là corpus mà scripts/probe/p-jsquery.mjs ghi từ code THẬT của
// Nest (ValidationPipe + SearchSuggestDto của dist). Test của jsquery kiểm nó
// trên bản sao schemaSuggest; test ở đây kiểm SCHEMA THẬT của route.
const corpusJsquery = "../platform/jsquery/testdata/corpus.jsonl"

// soVectorSuggest: số vector loại "suggest" lúc chốt lát 1d.1 (bằng
// soVectorToiThieu["suggest"] của jsquery). Ít hơn = corpus bị cắt.
const soVectorSuggest = 831

type vectorSuggest struct {
	Loai   string            `json:"loai"`
	Ten    string            `json:"ten"`
	Vao    string            `json:"vao"`
	Status int               `json:"status"`
	Msg0   string            `json:"msg0"`
	Dto    map[string]string `json:"dto"`
}

// Schema thật của route khớp Nest trên mọi vector "suggest" của corpus: 400
// cùng msg[0]; 200 thì q đúng giá trị Nest đưa cho service (nguyên văn, không
// trim, không NFC) — gồm Unicode ngoài Unicode 15 (Garay), khoảng trắng JS
// (NBSP, U+2028, U+3000, BOM, \v) và ngưỡng độ dài theo code point (26 × 𝐀
// qua MaxLength(50)); NFD tiếng Việt và U+FE0F trượt Matches.
func TestDocSuggest_KhopCorpusNest(t *testing.T) {
	f, err := os.Open(corpusJsquery)
	if err != nil {
		t.Fatalf("mở corpus của jsquery: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	so, so200, lech := 0, 0, 0
	for dong := 1; sc.Scan(); dong++ {
		var v vectorSuggest
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("%s:%d: %v", corpusJsquery, dong, err)
		}
		if v.Loai != "suggest" {
			continue
		}
		so++
		q, err := docSuggest(jsquery.Parse(v.Vao))
		var bao string
		switch {
		case err != nil:
			if status, msg := httpx.StatusFor(err); status != v.Status || msg != v.Msg0 {
				bao = "Go " + msg + ", Nest " + v.Msg0
			}
		case v.Status != 200:
			bao = "Go 200, Nest " + v.Msg0
		default:
			so200++
			muon, co := v.Dto["q"]
			if !co || !strings.HasPrefix(muon, "s:") {
				t.Fatalf("corpus dòng %d: dto 200 không có q chuỗi: %v", dong, v.Dto)
			}
			if muon = strings.TrimPrefix(muon, "s:"); q != muon {
				bao = "q Go " + jsonChuoi(q) + ", Nest " + jsonChuoi(muon)
			}
		}
		if bao != "" {
			if lech++; lech <= 20 {
				t.Errorf("corpus dòng %d (%s %q): %s", dong, v.Ten, v.Vao, bao)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if lech > 0 {
		t.Errorf("%d/%d vector lệch", lech, so)
	}
	if so < soVectorSuggest || so200 == 0 {
		t.Errorf("corpus có %d vector suggest (%d vector 200), muốn ≥ %d và có 200", so, so200, soVectorSuggest)
	}
}

func jsonChuoi(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// data của suggest có ĐÚNG 2 key products, suggestions; products rỗng là []
// chứ không null; suggestions nil (chỉ khi key queries là JSON null, NB-027)
// là null. Phần tử products: key theo thứ tự productId, name, slug,
// thumbnailUrl, minPrice; nil ⇒ mất key, "null" ⇒ null, số 0 vẫn giữ.
func TestDuLieuGoiY_ThuTuKeyVaNull(t *testing.T) {
	for _, ca := range []struct {
		ten  string
		v    any
		muon string
	}{
		{"rỗng", duLieuGoiY{Products: []sanPhamGoiY{}, Suggestions: []string{}}, `{"products":[],"suggestions":[]}`},
		{"suggestions null (NB-027)", duLieuGoiY{Products: []sanPhamGoiY{}}, `{"products":[],"suggestions":null}`},
		{"đủ 5 key", sanPhamGoiY{
			ProductID: json.RawMessage(`"p1"`), Name: json.RawMessage(`"Bronze"`), Slug: json.RawMessage(`"bronze"`),
			ThumbnailURL: json.RawMessage(`""`), MinPrice: json.RawMessage(`0`),
		}, `{"productId":"p1","name":"Bronze","slug":"bronze","thumbnailUrl":"","minPrice":0}`},
		{"vắng thì mất key, null thì giữ", sanPhamGoiY{
			Name: json.RawMessage(`null`), ThumbnailURL: json.RawMessage(`""`), MinPrice: json.RawMessage(`null`),
		}, `{"name":null,"thumbnailUrl":"","minPrice":null}`},
	} {
		b, err := json.Marshal(ca.v)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != ca.muon {
			t.Errorf("%s: %s\nmuốn %s", ca.ten, b, ca.muon)
		}
	}
}
