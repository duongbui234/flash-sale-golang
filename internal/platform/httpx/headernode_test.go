package httpx

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Node v24 đọc giá trị header theo latin1: mỗi byte b thành ký tự U+00b
// (spec SP2 A52). ChuoiHeaderNode trả chuỗi UTF-8 của các ký tự đó.
func TestChuoiHeaderNode_Latin1MoiByte(t *testing.T) {
	for b := range 256 {
		if got, muon := ChuoiHeaderNode(string([]byte{byte(b)})), string(rune(b)); got != muon {
			t.Errorf("byte 0x%02X ⇒ %q, muốn %q (U+%04X)", b, got, muon, b)
		}
	}
	tho := make([]byte, 256)
	for i := range tho {
		tho[i] = byte(i)
	}
	got := ChuoiHeaderNode(string(tho))
	if !utf8.ValidString(got) {
		t.Fatal("kết quả không phải UTF-8 hợp lệ")
	}
	r := []rune(got)
	if len(r) != 256 || !slices.Equal(r, func() []rune {
		out := make([]rune, 256)
		for i := range out {
			out[i] = rune(i)
		}
		return out
	}()) {
		t.Errorf("256 byte 0x00–0xFF ⇒ %d ký tự, muốn đúng U+0000…U+00FF theo thứ tự", len(r))
	}
}

// ASCII đi nguyên; UTF-8 nhiều byte bị tách từng byte như Node (é = C3 A9 ⇒
// "Ã©"); byte lẻ ≥ 0x80 không bị thay bằng U+FFFD.
func TestChuoiHeaderNode_ViDu(t *testing.T) {
	for _, tc := range []struct{ tho, muon string }{
		{"", ""},
		{"abc-XYZ_0123 !~", "abc-XYZ_0123 !~"},
		{"é", "Ã©"},
		{"a\xffb", "aÿb"},
		{"\x80", string(rune(0x80))},
		{"%61%62", "%61%62"},
	} {
		if got := ChuoiHeaderNode(tc.tho); got != tc.muon {
			t.Errorf("ChuoiHeaderNode(%q) = %q, muốn %q", tc.tho, got, tc.muon)
		}
	}
}

// Luật gộp dòng trùng tên của req.headers (Node v24 _addHeaderLine thật):
// Cookie nối "; ", 18 header lấy dòng đầu, header khác nối ", ".
func TestHeaderNode_LuatGopKhopNode(t *testing.T) {
	type caGop struct {
		Loai string   `json:"loai"`
		Ten  string   `json:"ten"`
		Dong []string `json:"dong"`
		Ra   string   `json:"ra"`
	}
	for _, raw := range docCorpusCookie(t)["gop"] {
		ca := giaiChat[caGop](t, raw)
		r := &http.Request{Header: http.Header{}}
		for _, v := range ca.Dong {
			r.Header.Add(ca.Ten, v)
		}
		for _, ten := range []string{ca.Ten, strings.ToLower(ca.Ten), strings.ToUpper(ca.Ten)} {
			if got, ok := HeaderNode(r, ten); !ok || got != ca.Ra {
				t.Errorf("HeaderNode(%q) với dòng %q = %q, %v; Node %q", ten, ca.Dong, got, ok, ca.Ra)
			}
		}
	}
}

func TestHeaderNode_VangVaDongRong(t *testing.T) {
	r := &http.Request{Header: http.Header{}}
	if got, ok := HeaderNode(r, "X-XSRF-TOKEN"); ok || got != "" {
		t.Errorf("header vắng = %q, %v; muốn \"\", false", got, ok)
	}
	r.Header["X-Xsrf-Token"] = []string{""}
	if got, ok := HeaderNode(r, "x-xsrf-token"); !ok || got != "" {
		t.Errorf("một dòng rỗng = %q, %v; muốn \"\", true (Node: req.headers có key, giá trị '')", got, ok)
	}
}

// MaHoaHeaderNode là hàm ngược của ChuoiHeaderNode (byte ↔ rune ≤ U+00FF).
func TestMaHoaHeaderNode_NguocChuoiHeaderNode(t *testing.T) {
	for _, tho := range []string{"", "abc", "req-\xe9", "\x80\xff\x7f", "\xc3\xa9"} {
		if got := MaHoaHeaderNode(ChuoiHeaderNode(tho)); got != tho {
			t.Errorf("MaHoa(Chuoi(%x)) = %x", tho, got)
		}
	}
	if got := MaHoaHeaderNode("aĀ"); got != "a?" {
		t.Errorf("rune > U+00FF = %q, muốn a?", got)
	}
}
