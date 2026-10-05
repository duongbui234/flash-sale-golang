package jsbody

import (
	"math"
	"slices"
	"testing"
)

// phanTichOK parse một văn bản JSON hợp lệ (test).
func phanTichOK(t *testing.T, s string) Value {
	t.Helper()
	v, err := Parse([]byte(s))
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return v
}

// Value{} là undefined; mọi method của kiểu khác trả giá trị zero.
func TestValue_UndefinedVaGiaTriZero(t *testing.T) {
	if Undefined != (Value{}) || Undefined.Kieu() != KieuUndefined || KieuUndefined != 0 {
		t.Fatalf("Undefined phải là Value{} với Kieu 0")
	}
	for _, v := range []Value{Undefined, phanTichOK(t, "null"), phanTichOK(t, "true"), phanTichOK(t, "1.5"),
		phanTichOK(t, `"x"`), phanTichOK(t, "[1]"), phanTichOK(t, `{"a":1}`)} {
		k := v.Kieu()
		if k != KieuBool && v.Bool() {
			t.Errorf("kiểu %d: Bool() = true", k)
		}
		if k != KieuSo && v.So() != 0 {
			t.Errorf("kiểu %d: So() = %v", k, v.So())
		}
		if k != KieuChuoi && (v.ChuoiWTF8() != "" || v.ChuoiUTF8() != "" || v.DoDaiUTF16() != 0) {
			t.Errorf("kiểu %d: chuỗi khác rỗng", k)
		}
		if k != KieuMang && v.Mang() != nil {
			t.Errorf("kiểu %d: Mang() = %v", k, v.Mang())
		}
		if k != KieuObject && v.Keys() != nil {
			t.Errorf("kiểu %d: Keys() = %v", k, v.Keys())
		}
		if gt, co := v.Lay("a"); k != KieuObject && (co || gt.Kieu() != KieuUndefined) {
			t.Errorf("kiểu %d: Lay có giá trị", k)
		}
	}
	if v := phanTichOK(t, "[true,false,null]"); v.Mang()[0].Bool() != true || v.Mang()[1].Bool() || v.Mang()[2].Kieu() != KieuNull {
		t.Errorf("[true,false,null] sai")
	}
}

// Số theo double của JS: -0 giữ dấu, 1e400 là +Inf, -1e-400 là -0.
func TestValue_SoJS(t *testing.T) {
	m := phanTichOK(t, "[-0,1e400,-1e400,-1e-400,0.1,9007199254740993]").Mang()
	if !math.Signbit(m[0].So()) || m[0].So() != 0 {
		t.Errorf("-0 = %v", m[0].So())
	}
	if !math.IsInf(m[1].So(), 1) || !math.IsInf(m[2].So(), -1) {
		t.Errorf("±1e400 = %v %v", m[1].So(), m[2].So())
	}
	if !math.Signbit(m[3].So()) || m[3].So() != 0 {
		t.Errorf("-1e-400 = %v", m[3].So())
	}
	if m[4].So() != 0.1 || m[5].So() != 9007199254740992 {
		t.Errorf("0.1, 2^53+1 = %v %v", m[4].So(), m[5].So())
	}
}

// Chuỗi: escape surrogate lẻ giữ ở WTF-8; ChuoiUTF8 thay bằng U+FFFD như
// Buffer.from(s, 'utf8'); DoDaiUTF16 là s.length.
func TestValue_ChuoiWTF8VaUTF8(t *testing.T) {
	bs := "\\"
	for _, tc := range []struct {
		json, wtf8, utf8 string
		dai              int
	}{
		{`"abc"`, "abc", "abc", 3},
		{`"é中"`, "é中", "é中", 2},
		{"\"\xf0\x9f\x98\x80\"", "\xf0\x9f\x98\x80", "\xf0\x9f\x98\x80", 2},
		{`"` + bs + "ud83d" + bs + `ude00"`, "\xf0\x9f\x98\x80", "\xf0\x9f\x98\x80", 2},
		{`"` + bs + `ud800"`, "\xed\xa0\x80", "\xef\xbf\xbd", 1},
		{`"x` + bs + `udc00y"`, "x\xed\xb0\x80y", "x\xef\xbf\xbdy", 3},
		{`"` + bs + "ude00" + bs + `ud83d"`, "\xed\xb8\x80\xed\xa0\xbd", "\xef\xbf\xbd\xef\xbf\xbd", 2},
	} {
		v := phanTichOK(t, tc.json)
		if v.Kieu() != KieuChuoi || v.ChuoiWTF8() != tc.wtf8 || v.ChuoiUTF8() != tc.utf8 || v.DoDaiUTF16() != tc.dai {
			t.Errorf("%s: WTF-8 %x UTF-8 %x dài %d, muốn %x %x %d", tc.json, v.ChuoiWTF8(), v.ChuoiUTF8(), v.DoDaiUTF16(),
				tc.wtf8, tc.utf8, tc.dai)
		}
	}
}

// Object.keys: chỉ số mảng tăng dần trước, rồi thứ tự chèn; key trùng giữ vị
// trí đầu, giá trị cuối; __proto__ là key thường.
func TestValue_ThuTuKeyVaKeyTrung(t *testing.T) {
	v := phanTichOK(t, `{"b":1,"10":2,"__proto__":3,"2":4,"01":5,"b":6,"4294967295":7,"0":8}`)
	want := []string{"0", "2", "10", "b", "__proto__", "01", "4294967295"}
	if !slices.Equal(v.Keys(), want) {
		t.Fatalf("Keys = %q, muốn %q", v.Keys(), want)
	}
	if b, _ := v.Lay("b"); b.So() != 6 {
		t.Errorf(`Lay("b") = %v, muốn 6`, b.So())
	}
	if p, co := v.Lay("__proto__"); !co || p.So() != 3 {
		t.Errorf(`Lay("__proto__") = %v %v`, p.So(), co)
	}
	if _, co := v.Lay("c"); co {
		t.Errorf(`Lay("c") có giá trị`)
	}
}

// Mang và Keys trả bản sao: sửa kết quả không đổi giá trị đã parse.
func TestValue_BatBien(t *testing.T) {
	v := phanTichOK(t, `{"a":[1,2],"b":3}`)
	k := v.Keys()
	k[0] = "z"
	a, _ := v.Lay("a")
	m := a.Mang()
	m[0] = Undefined
	if v.Keys()[0] != "a" || a.Mang()[0].So() != 1 {
		t.Errorf("giá trị đã parse bị sửa qua bản sao: %q %v", v.Keys(), a.Mang()[0].Kieu())
	}
}
