package jsquery

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// chuoiTuDonVi dựng chuỗi JS có đúng các đơn vị UTF-16 u (kể cả surrogate
// lẻ) như JSON.parse cho: văn bản JSON mọi đơn vị viết dạng escape, qua
// jsbody.Parse.
func chuoiTuDonVi(t testing.TB, u []uint16) jsbody.Value {
	t.Helper()
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range u {
		b.WriteString(thoatU16(c))
	}
	b.WriteByte('"')
	return phanTichThu(t, b.String())
}

func coSurrogateLe(u []uint16) bool {
	for i := 0; i < len(u); i++ {
		switch {
		case laSurrogateCao(u[i]) && i+1 < len(u) && laSurrogateThap(u[i+1]):
			i++
		case laSurrogateCao(u[i]) || laSurrogateThap(u[i]):
			return true
		}
	}
	return false
}

// TestIsEmail_KhopCorpusNode: isEmail(s, {}) của validator 13.15.35 trên mọi
// dòng nhóm email (63 ca KS2, ca Node offline của spec §12.1 M5, ký tự biên
// của bốn regex × bảy vị trí, độ dài, cấu trúc): true/false trùng, "nem" ⇔
// ErrEmailURI. Cùng kết quả qua IsEmailThan trên chuỗi JS dựng bằng
// jsbody.Parse (đường thật: WTF-8 ⇒ donViUTF16).
func TestIsEmail_KhopCorpusNode(t *testing.T) {
	check := IsEmailThan("x")
	so := 0
	for _, d := range docAuthDTO(t) {
		if d.Nhom != "email" {
			continue
		}
		so++
		var muon any
		if err := json.Unmarshal(d.KetQua, &muon); err != nil {
			t.Fatalf("dòng %d (%s): %v", d.dong, d.ID, err)
		}
		dat, err := isEmail(d.U16)
		var got any = dat
		if errors.Is(err, ErrEmailURI) {
			got = "nem"
		} else if err != nil {
			t.Fatalf("dòng %d (%s): lỗi lạ %v", d.dong, d.ID, err)
		}
		if got != muon {
			t.Errorf("dòng %d (%s): isEmail(%q) = %v, Node %v", d.dong, d.ID, string(utf16Sang(d.U16)), got, muon)
		}
		dat2, err2 := check.kiem(chuoiTuDonVi(t, d.U16))
		if dat2 != dat || !errors.Is(err2, err) {
			t.Errorf("dòng %d (%s): IsEmailThan = (%v, %v), isEmail = (%v, %v)", d.dong, d.ID, dat2, err2, dat, err)
		}
	}
	if so < 1000 {
		t.Fatalf("nhóm email có %d ca, cần ≥ 1 000", so)
	}
}

// utf16Sang chỉ để in báo lỗi: đơn vị ⇒ rune (surrogate lẻ ⇒ U+FFFD).
func utf16Sang(u []uint16) []rune {
	var r []rune
	for i := 0; i < len(u); i++ {
		if laSurrogateCao(u[i]) && i+1 < len(u) && laSurrogateThap(u[i+1]) {
			r = append(r, (rune(u[i])-0xD800)<<10+rune(u[i+1])-0xDC00+0x10000)
			i++
			continue
		}
		if laSurrogateCao(u[i]) || laSurrogateThap(u[i]) {
			r = append(r, utf8.RuneError)
			continue
		}
		r = append(r, rune(u[i]))
	}
	return r
}

// TestDonViUTF16_KhopJSONParse: chuỗi JS mà jsbody.Parse dựng (WTF-8) giải về
// đúng các đơn vị UTF-16 ban đầu — mọi chuỗi của nhóm email, dodai (surrogate
// lẻ cao, thấp, cặp, BMP, NUL) — và số đơn vị bằng Value.DoDaiUTF16.
func TestDonViUTF16_KhopJSONParse(t *testing.T) {
	so := 0
	for _, d := range docAuthDTO(t) {
		if d.Nhom != "email" && d.Nhom != "dodai" {
			continue
		}
		so++
		v := chuoiTuDonVi(t, d.U16)
		u := donViUTF16(v.ChuoiWTF8())
		if !slices.Equal(u, d.U16) || len(u) != v.DoDaiUTF16() {
			t.Errorf("dòng %d (%s): donViUTF16 = %v, muốn %v (DoDaiUTF16 %d)", d.dong, d.ID, u, d.U16, v.DoDaiUTF16())
		}
	}
	if so == 0 {
		t.Fatal("corpus không có dòng email/dodai")
	}
	// Byte hỏng (không tới được từ jsbody) ⇒ mỗi byte một U+FFFD.
	if u := donViUTF16("a\xffb"); !slices.Equal(u, []uint16{'a', 0xFFFD, 'b'}) {
		t.Errorf("byte hỏng: %v", u)
	}
}

// TestMinLengthThan_KhopCorpusNode: độ dài validator.isLength (nhóm dodai,
// minLength của class-validator) trên đơn vị UTF-16: surrogate lẻ là MỘT đơn
// vị, cặp surrogate là một, selector U+FE0E/FE0F sau ký tự khác không tính.
// MinLengthThan(k) qua đúng khi k ≤ doDai. Chuỗi không có surrogate lẻ thì
// bằng DoDaiIsLength của query.
func TestMinLengthThan_KhopCorpusNode(t *testing.T) {
	so := 0
	for _, d := range docAuthDTO(t) {
		if d.Nhom != "dodai" {
			continue
		}
		so++
		if got := doDaiIsLengthUTF16(d.U16); got != *d.DoDai {
			t.Errorf("dòng %d (%s): doDaiIsLengthUTF16 = %d, Node %d", d.dong, d.ID, got, *d.DoDai)
		}
		v := chuoiTuDonVi(t, d.U16)
		for _, k := range []int{*d.DoDai, *d.DoDai + 1} {
			dat, err := MinLengthThan(k, "x").kiem(v)
			if err != nil || dat != (k <= *d.DoDai) {
				t.Errorf("dòng %d (%s): MinLengthThan(%d) = (%v, %v)", d.dong, d.ID, k, dat, err)
			}
		}
		if !coSurrogateLe(d.U16) {
			if got := DoDaiIsLength(v.ChuoiWTF8()); got != *d.DoDai {
				t.Errorf("dòng %d (%s): DoDaiIsLength = %d, Node %d", d.dong, d.ID, got, *d.DoDai)
			}
		}
	}
	if so < 20 {
		t.Fatalf("nhóm dodai có %d ca", so)
	}
}

// TestCheckThan_KieuKhongPhaiChuoi: IsStringThan, MatchesThan, MinLengthThan,
// IsEmailThan trượt (không lỗi) với mọi kiểu khác chuỗi; IsNotEmptyThan chỉ
// trượt với undefined, null, chuỗi rỗng.
func TestCheckThan_KieuKhongPhaiChuoi(t *testing.T) {
	luonDung := func([]uint16) bool { return true }
	gt := map[string]jsbody.Value{
		"undefined": jsbody.Undefined, "null": phanTichThu(t, "null"), "false": phanTichThu(t, "false"),
		"0": phanTichThu(t, "0"), "mang": phanTichThu(t, "[]"), "object": phanTichThu(t, "{}"),
		"rong": phanTichThu(t, `""`), "chuoi": phanTichThu(t, `"a@x.co"`),
	}
	for ten, v := range gt {
		laChuoi := ten == "rong" || ten == "chuoi"
		for _, c := range []struct {
			ten   string
			check CheckThan
			muon  bool
		}{
			{"IsString", IsStringThan("x"), laChuoi},
			{"Matches", MatchesThan(luonDung, "x"), laChuoi},
			{"MinLength0", MinLengthThan(0, "x"), laChuoi},
			{"IsEmail", IsEmailThan("x"), ten == "chuoi"},
			{"IsNotEmpty", IsNotEmptyThan("x"), ten != "undefined" && ten != "null" && ten != "rong"},
		} {
			if dat, err := c.check.kiem(v); err != nil || dat != c.muon {
				t.Errorf("%s(%s) = (%v, %v), muốn %v", c.ten, ten, dat, err, c.muon)
			}
		}
	}
}
