package realtime

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type dongGiaiMa struct{ Ten, Hex, Json string }

func docCorpusGiaiMa(t testing.TB) []dongGiaiMa {
	t.Helper()
	raw, err := os.ReadFile("testdata/giaima.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var ds []dongGiaiMa
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var d dongGiaiMa
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, d)
	}
	if len(ds) < 70 {
		t.Fatalf("corpus chỉ có %d dòng", len(ds))
	}
	return ds
}

// Kỳ vọng của notepack.io và JSON.stringify (scripts/probe/p-msgpack-giai.mjs), không sửa tay.
func TestGiaiMa_KhopNotepack(t *testing.T) {
	for _, d := range docCorpusGiaiMa(t) {
		b, err := hex.DecodeString(d.Hex)
		if err != nil {
			t.Fatal(err)
		}
		v, err := giaiMa(b)
		if err != nil {
			t.Errorf("%s: %v", d.Ten, err)
			continue
		}
		if got := string(ghiJSON(nil, []any{v})); got != d.Json {
			t.Errorf("%s:\n  %.300s\nmuốn\n  %.300s", d.Ten, got, d.Json)
		}
	}
}

// Gói hỏng là lỗi, không bao giờ panic, không cấp phát theo số khai trong gói.
func TestGiaiMa_HongLaLoi(t *testing.T) {
	for _, d := range docCorpusGiaiMa(t) {
		b, _ := hex.DecodeString(d.Hex)
		if len(b) > 2000 {
			continue
		}
		for i := range b {
			if _, err := giaiMa(b[:i]); err == nil {
				t.Fatalf("%s cắt còn %d byte vẫn giải được", d.Ten, i)
			}
		}
		if _, err := giaiMa(append(bytes.Clone(b), 0)); err == nil {
			t.Errorf("%s thừa một byte vẫn giải được", d.Ten)
		}
	}
	for ten, s := range map[string]string{
		"mảng khai 4 tỉ": "ddffffffff01", "object khai 4 tỉ": "dfffffffffa16101", "chuỗi khai 4 tỉ": "dbffffffff61",
		"nhị phân": "c40101", "ArrayBuffer": "c7010001", "ext lạ": "d50101ff", "byte 0xc1": "c1", "khoá không phải chuỗi": "810101",
		"lồng 100000 tầng": strings.Repeat("91", 100000) + "01",
	} {
		b, err := hex.DecodeString(s)
		if err != nil {
			t.Fatal(ten, err)
		}
		if v, err := giaiMa(b); err == nil {
			t.Errorf("%s: giải ra %v, muốn lỗi", ten, v)
		}
	}
}

// mã hoá rồi giải mã rồi ghi JSON: kiểu mà BoPhat gửi đi qua được cả hai chiều.
func TestGiaiMa_DocDuocMaHoa(t *testing.T) {
	v := []any{"u", Doi{{"type", int64(2)}, {"data", []any{"stock_update", Doi{{"stocks", Doi{{"a", float64(-2)}, {"b", 1.5}}}}}}}}
	got, err := giaiMa(maHoa(nil, v))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(ghiJSON(nil, got)); s != `["u",{"type":2,"data":["stock_update",{"stocks":{"a":-2,"b":1.5}}]}]` {
		t.Errorf("= %s", s)
	}
}

func FuzzGiaiMa(f *testing.F) {
	for _, d := range docCorpusGiaiMa(f) {
		if b, _ := hex.DecodeString(d.Hex); len(b) < 500 {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if v, err := giaiMa(b); err == nil && !json.Valid(ghiJSON(nil, []any{v})) {
			t.Fatalf("% x: JSON hỏng", b)
		}
	})
}
