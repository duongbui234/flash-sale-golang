package realtime

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// Kỳ vọng của Decoder thật trong socket.io-parser 4.2.7 (scripts/probe/p-socket-goi.mjs),
// không sửa tay.
func TestDocGoi_KhopParser(t *testing.T) {
	raw, err := os.ReadFile("testdata/goi.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	tot, hong := 0, 0
	for sc := bufio.NewScanner(bytes.NewReader(raw)); sc.Scan(); {
		var d struct {
			Vao, Nsp string
			Loi      bool
			Loai     byte
			Data     *string
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		g, err := docGoi([]byte(d.Vao))
		if d.Loi {
			if hong++; err == nil {
				t.Errorf("%q: đọc ra %+v, muốn lỗi", d.Vao, g)
			}
			continue
		}
		tot++
		if err != nil {
			t.Errorf("%q: %v", d.Vao, err)
			continue
		}
		if g.loai != d.Loai || g.nsp != d.Nsp || (g.duLieu == nil) != (d.Data == nil) {
			t.Errorf("%q: = %d %q %s, muốn %d %q %v", d.Vao, g.loai, g.nsp, g.duLieu, d.Loai, d.Nsp, d.Data)
			continue
		}
		if d.Data != nil {
			if got, err := jsjson.Normalize(g.duLieu); err != nil || string(got) != *d.Data {
				t.Errorf("%q: dữ liệu %s (%v), muốn %s", d.Vao, got, err, *d.Data)
			}
		}
	}
	if tot < 300 || hong < 1000 {
		t.Fatalf("corpus có %d gói đúng, %d gói hỏng: thiếu", tot, hong)
	}
}

// Khác cố ý (ID-068): Go không nhận gói nhị phân.
func TestDocGoi_NhiPhanLaLoi(t *testing.T) {
	for _, s := range []string{`51-/flash-sale,["e",{"_placeholder":true,"num":0}]`, `61-/flash-sale,1["e"]`, `51-["e"]`} {
		if g, err := docGoi([]byte(s)); err == nil {
			t.Errorf("%q: đọc ra %+v, muốn lỗi", s, g)
		}
	}
}

func TestKhungGoi_DungChuNest(t *testing.T) {
	for _, tc := range []struct {
		loai           byte
		nsp, json, mon string
	}{
		{goiVaoNsp, "/flash-sale", `{"sid":"abc"}`, `40/flash-sale,{"sid":"abc"}`},
		{goiVaoNsp, "/", `{"sid":"abc"}`, `40{"sid":"abc"}`},
		{goiRoi, "/notifications", "", `41/notifications,`},
		{goiRoi, "/", "", `41`},
		{goiSuKien, "/flash-sale", `["e",1]`, `42/flash-sale,["e",1]`},
		{goiVaoHong, "/x", `{"message":"Invalid namespace"}`, `44/x,{"message":"Invalid namespace"}`},
	} {
		if got := string(khungGoi(tc.loai, tc.nsp, []byte(tc.json))); got != tc.mon {
			t.Errorf("= %s, muốn %s", got, tc.mon)
		}
	}
}

func FuzzDocGoi(f *testing.F) {
	for _, s := range []string{"", "0", `2/flash-sale,5["e",{}]`, `1/a`, " ", "2/,\u00a0[1]"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if g, err := docGoi(b); err == nil && g.duLieu != nil && !json.Valid(g.duLieu) {
			t.Fatalf("%q: nhận JSON hỏng %q", b, g.duLieu)
		}
	})
}
