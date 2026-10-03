package search

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// fileCorpusCursor do `node scripts/probe/p-search-cursor.mjs --ghi` sinh:
// decodeCursor/encodeCursor THẬT của SearchService (dist). Không sửa tay.
const fileCorpusCursor = "testdata/cursor-search.jsonl"

type dongCursor struct {
	Loai                  string  `json:"loai"`
	SearchServiceJsSha256 string  `json:"searchServiceJsSha256"`
	Lop                   string  `json:"lop"`
	Vao                   string  `json:"vao"`
	Sort                  string  `json:"sort"`
	Ra                    *string `json:"ra"`
}

func docCorpusCursor(t *testing.T) (giai, maHoa []dongCursor) {
	t.Helper()
	f, err := os.Open(fileCorpusCursor)
	if err != nil {
		t.Fatalf("mở corpus (sinh bằng node scripts/probe/p-search-cursor.mjs --ghi): %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	coMeta := false
	for n := 1; sc.Scan(); n++ {
		var d dongCursor
		dec := json.NewDecoder(strings.NewReader(sc.Text()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&d); err != nil {
			t.Fatalf("%s dòng %d: %v", fileCorpusCursor, n, err)
		}
		switch d.Loai {
		case "meta":
			coMeta = d.SearchServiceJsSha256 != ""
		case "giai":
			giai = append(giai, d)
		case "ma-hoa":
			maHoa = append(maHoa, d)
		default:
			t.Fatalf("%s dòng %d: loai lạ %q", fileCorpusCursor, n, d.Loai)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if !coMeta {
		t.Fatal("corpus thiếu dòng meta")
	}
	return giai, maHoa
}

// giaiCursor đi đúng như decodeCursor của Nest trên mọi vector: null ⇔ không
// search_after (NB-002: base64 rác, JSON hỏng, gốc không phải mảng); mảng thì
// đúng byte JSON.stringify(JSON.parse(…)) mà client ES của Nest đặt vào body
// (NB-010: mảng bất kỳ, kể cả [], [1], [null,"x"], phần tử object).
func TestGiaiCursor_KhopNodeThat(t *testing.T) {
	giai, _ := docCorpusCursor(t)
	theoLop := map[string]int{}
	soMang, lech := 0, 0
	for _, d := range giai {
		theoLop[d.Lop]++
		got, ok := giaiCursor(d.Vao)
		switch {
		case d.Ra == nil && ok:
			lech++
			t.Errorf("lop=%s vao=%q: Go có search_after %s, Nest không", d.Lop, d.Vao, got)
		case d.Ra != nil && !ok:
			lech++
			t.Errorf("lop=%s vao=%q: Go không có search_after, Nest %s", d.Lop, d.Vao, *d.Ra)
		case d.Ra != nil && string(got) != *d.Ra:
			lech++
			t.Errorf("lop=%s vao=%q: search_after Go %s, Nest %s", d.Lop, d.Vao, got, *d.Ra)
		}
		if d.Ra != nil {
			soMang++
		}
		if lech >= 20 {
			t.Fatal("dừng sau 20 lệch")
		}
	}
	// Chốt không xanh rỗng — con số lúc sinh corpus: 1092 vector, 250 ra mảng.
	if len(giai) < 1092 || soMang < 250 {
		t.Errorf("corpus quá mỏng: %d vector, %d ra mảng", len(giai), soMang)
	}
	for _, lop := range []string{"mang", "utf8", "b64", "dot-bien"} {
		if theoLop[lop] < 10 {
			t.Errorf("lớp %q chỉ có %d vector", lop, theoLop[lop])
		}
	}
}

// maCursor sau jsjson.Normalize ra đúng encodeCursor(JSON.parse(sort)) của
// Nest: số ES (0.0, 2.0E7, long lớn) in kiểu JS, chuỗi không escape HTML.
func TestMaCursor_KhopNodeThat(t *testing.T) {
	_, maHoa := docCorpusCursor(t)
	for _, d := range maHoa {
		n, err := jsjson.Normalize([]byte(d.Sort))
		if err != nil {
			t.Errorf("sort %s: %v", d.Sort, err)
			continue
		}
		if got := maCursor(n); d.Ra == nil || got != *d.Ra {
			t.Errorf("sort %s: Go %q, Nest %v", d.Sort, got, d.Ra)
		}
	}
	if len(maHoa) < 24 {
		t.Errorf("corpus có %d vector ma-hoa, muốn ≥ 24", len(maHoa))
	}
}

// Các ca spec §13.B "Cursor" viết tường minh, độc lập với corpus: `WzFd` là
// [1], `W10` là [] (NB-010: đi thẳng vào search_after); object, rác, rỗng ⇒
// không search_after (NB-002); 1e400 ⇒ null, số nguyên lớn làm tròn, 1.0 ⇒ 1.
func TestGiaiCursor_CacCaCuaSpec(t *testing.T) {
	b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, ca := range []struct {
		vao  string
		muon string // "" = không search_after
	}{
		{"WzFd", `[1]`},
		{"W10", `[]`},
		{"eyJhIjoxfQ", ""},
		{"rac", ""},
		{"", ""},
		{"!!!!", ""},
		{b64(`[1e400,"x"]`), `[null,"x"]`},
		{b64(`[12345678901234567890,"x"]`), `[12345678901234567000,"x"]`},
		{b64(`[1.0,"x"]`), `[1,"x"]`},
		{b64(`[0.0,"019e"]`), `[0,"019e"]`},
		{b64(`[null,"x"]`), `[null,"x"]`},
		{b64(`[{"a":1}]`), `[{"a":1}]`},
		{b64(` [1] `), `[1]`},
		{b64(`"[1]"`), ""},
		{b64(`null`), ""},
		{b64(`[1,]`), ""},
		{base64.StdEncoding.EncodeToString([]byte(`[3.68,62,"x"]`)), `[3.68,62,"x"]`},
	} {
		got, ok := giaiCursor(ca.vao)
		if (ca.muon == "") == ok || (ok && string(got) != ca.muon) {
			t.Errorf("giaiCursor(%q) = %s, %v; muốn %q", ca.vao, got, ok, ca.muon)
		}
	}
}
