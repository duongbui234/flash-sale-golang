package httpx

import (
	"slices"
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
