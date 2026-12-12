package jsquery

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// Corpus Node thật (scripts/probe/p-ngay-v8.mjs, TZ=UTC): mỗi dòng
// [chuỗi, isISO8601, new Date(chuỗi).getTime() | null].
func TestISO8601VaNgayJS_KhopNode(t *testing.T) {
	f, err := os.Open("testdata/iso8601-v8.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n, saiISO, saiNgay := 0, 0, 0
	for sc.Scan() {
		var dong []json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &dong); err != nil || len(dong) != 3 {
			t.Fatalf("dòng hỏng: %s", sc.Text())
		}
		var s string
		var iso bool
		var ms *int64
		_ = json.Unmarshal(dong[0], &s)
		_ = json.Unmarshal(dong[1], &iso)
		_ = json.Unmarshal(dong[2], &ms)
		n++
		if got := LaISO8601(donViUTF16(s)); got != iso {
			saiISO++
			if saiISO <= 20 {
				t.Errorf("isISO8601(%q) = %v, Node %v", s, got, iso)
			}
		}
		got, ok := NgayJS(s, time.UTC)
		if (ms == nil) == ok || (ms != nil && got != *ms) {
			saiNgay++
			if saiNgay <= 20 {
				w := "NaN"
				if ms != nil {
					w = time.UnixMilli(*ms).UTC().Format(time.RFC3339Nano)
				}
				g := "NaN"
				if ok {
					g = time.UnixMilli(got).UTC().Format(time.RFC3339Nano)
				}
				t.Errorf("new Date(%q) = %s, Node %s", s, g, w)
			}
		}
	}
	if n < 20000 {
		t.Fatalf("corpus quá ít: %d", n)
	}
	if saiISO+saiNgay > 0 {
		t.Fatalf("%d dòng: sai isISO8601 %d, sai new Date %d", n, saiISO, saiNgay)
	}
}

func TestNgayJS_GioDiaPhuong(t *testing.T) {
	loc := time.FixedZone("ICT", 7*3600)
	// ES5 chỉ ngày là UTC; ngày-giờ không múi và legacy là giờ địa phương.
	for s, want := range map[string]string{
		"2026-12-12":        "2026-12-12T00:00:00Z",
		"2026-12-12T10:00":  "2026-12-12T03:00:00Z",
		"2026-12-12 10:00":  "2026-12-12T03:00:00Z",
		"2026-12-12T10:00Z": "2026-12-12T10:00:00Z",
	} {
		got, ok := NgayJS(s, loc)
		if !ok || time.UnixMilli(got).UTC().Format(time.RFC3339) != want {
			t.Errorf("NgayJS(%q) = %v %v, muốn %s", s, time.UnixMilli(got).UTC(), ok, want)
		}
	}
}
