package jsquery

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

// TestIsURL_KhopCorpusNode: isURL của validator 13.15.35 trên mọi dòng
// testdata/isurl.jsonl (scripts/probe/p-isurl.mjs: ca viết tay theo nhánh +
// ca ghép tất định, ba bộ tuỳ chọn) — kết quả trùng từng dòng, cả qua
// IsUrlThan trên chuỗi JS dựng bằng jsbody.Parse.
func TestIsURL_KhopCorpusNode(t *testing.T) {
	f, err := os.Open("testdata/isurl.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tuyChon := map[string]TuyChonURL{
		"tld0":      {RequireTLD: false},
		"tld0proto": {RequireTLD: false, RequireProtocol: true},
		"macDinh":   {RequireTLD: true},
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	dong, so, sai := 0, 0, 0
	for sc.Scan() {
		dong++
		if dong == 1 {
			continue
		}
		var d struct {
			U16     []uint16 `json:"u16"`
			TuyChon string   `json:"tuyChon"`
			KQ      bool     `json:"kq"`
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("dòng %d: %v", dong, err)
		}
		o, ok := tuyChon[d.TuyChon]
		if !ok {
			t.Fatalf("dòng %d: tuỳ chọn lạ %q", dong, d.TuyChon)
		}
		so++
		if got := isURL(d.U16, o); got != d.KQ {
			sai++
			if sai <= 30 {
				t.Errorf("dòng %d %s %q: Go %v, Node %v", dong, d.TuyChon, string(utf16Chuoi(d.U16)), got, d.KQ)
			}
			continue
		}
		if coSurrogateLe(d.U16) {
			continue
		}
		dat, err := IsUrlThan(o, "x").kiem(chuoiTuDonVi(t, d.U16))
		if err != nil || dat != d.KQ {
			t.Errorf("dòng %d: IsUrlThan %v %v, muốn %v", dong, dat, err, d.KQ)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if so < 5000 || sai > 0 {
		t.Fatalf("%d ca, %d sai", so, sai)
	}
}

func utf16Chuoi(u []uint16) []rune {
	r := make([]rune, len(u))
	for i, c := range u {
		r[i] = rune(c)
	}
	return r
}
