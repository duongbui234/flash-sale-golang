package jsbody

import (
	"slices"
	"unicode/utf8"
)

// Kieu là typeof (mở rộng: null, mảng tách khỏi object) của một giá trị JS mà
// JSON.parse có thể sinh, cộng undefined cho "không parse".
type Kieu uint8

const (
	KieuUndefined Kieu = iota // không parse (không JSON, không thân, GET/HEAD) — giá trị zero
	KieuNull
	KieuBool
	KieuSo
	KieuChuoi
	KieuMang
	KieuObject
	// KieuHam: hàm JS (typeof 'function'). JSON.parse không sinh ra; chỉ có
	// khi class-validator đọc field vắng trên thân là mảng và gặp thuộc tính
	// của Array.prototype (jsquery). JSON.stringify bỏ qua như undefined.
	KieuHam
)

// Value là giá trị JS bất biến mà JSON.parse sinh (spec SP2 §5.3, A49):
//   - chuỗi lưu WTF-8: surrogate lẻ (chỉ tới được qua escape unicode của JSON)
//     ở dạng 3 byte ED A0..BF xx, cặp surrogate thành ký tự 4 byte;
//   - object giữ thứ tự Object.keys: key là chỉ số mảng (jsjson.ChiSoMang) tăng
//     dần theo số trước, rồi key khác theo thứ tự chèn; key trùng giữ vị trí lần
//     đầu, giá trị lần cuối; "__proto__" là key thường (JSON.parse dùng
//     CreateDataProperty);
//   - số là float64 của JS (1e400 ⇒ +Inf, giữ -0).
//
// Value{} là undefined. Method của kiểu khác trả giá trị zero (false, 0, "",
// nil). Mang và Keys trả bản sao: không ai sửa được giá trị đã parse.
type Value struct{ n *nut }

type nut struct {
	kieu  Kieu
	b     bool
	so    float64
	chuoi string  // WTF-8
	mang  []Value // KieuMang
	keys  []string
	vals  []Value // song song với keys (KieuObject)
}

// Undefined là giá trị "không parse" (== Value{}).
var Undefined Value

func (v Value) Kieu() Kieu {
	if v.n == nil {
		return KieuUndefined
	}
	return v.n.kieu
}

func (v Value) Bool() bool {
	return v.Kieu() == KieuBool && v.n.b
}

func (v Value) So() float64 {
	if v.Kieu() != KieuSo {
		return 0
	}
	return v.n.so
}

// ChuoiWTF8 trả đúng byte WTF-8 của chuỗi (surrogate lẻ giữ ở dạng 3 byte).
func (v Value) ChuoiWTF8() string {
	if v.Kieu() != KieuChuoi {
		return ""
	}
	return v.n.chuoi
}

// ChuoiUTF8 thay mỗi surrogate lẻ bằng U+FFFD như Buffer.from(s, 'utf8') của
// Node — dạng để ghi DB hay so với chuỗi Go thường.
func (v Value) ChuoiUTF8() string {
	s := v.ChuoiWTF8()
	if utf8.ValidString(s) {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if laSurrogateWTF8(s, i) {
			b = append(b, "\xef\xbf\xbd"...)
			i += 3
			continue
		}
		b = append(b, s[i])
		i++
	}
	return string(b)
}

// DoDaiUTF16 là s.length của JS: số đơn vị UTF-16 của chuỗi. Kiểu khác ⇒ 0.
func (v Value) DoDaiUTF16() int {
	s := v.ChuoiWTF8()
	n := 0
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c < 0x80:
			i++
		case c < 0xE0:
			i += 2
		case c < 0xF0:
			i += 3
		default:
			i += 4
			n++ // ký tự ngoài BMP = cặp surrogate
		}
		n++
	}
	return n
}

// Mang trả bản sao các phần tử của mảng; kiểu khác ⇒ nil.
func (v Value) Mang() []Value {
	if v.Kieu() != KieuMang {
		return nil
	}
	return slices.Clone(v.n.mang)
}

// Keys trả bản sao danh sách key theo thứ tự Object.keys, dạng WTF-8; kiểu
// khác ⇒ nil.
func (v Value) Keys() []string {
	if v.Kieu() != KieuObject {
		return nil
	}
	return slices.Clone(v.n.keys)
}

// Lay trả giá trị của key (so theo byte WTF-8). Không phải object hay không có
// key ⇒ (Undefined, false).
func (v Value) Lay(key string) (Value, bool) {
	if v.Kieu() != KieuObject {
		return Undefined, false
	}
	if i := slices.Index(v.n.keys, key); i >= 0 {
		return v.n.vals[i], true
	}
	return Undefined, false
}

// laSurrogateWTF8: s[i:i+3] là một surrogate (U+D800…U+DFFF) mã hoá 3 byte.
// Tiền điều kiện: s là WTF-8 (chuỗi của Value luôn thoả: bộ phân tích chỉ
// sinh UTF-8 cộng surrogate lẻ 3 byte), nên không kiểm byte thứ ba — như bản
// của httpx (jsonnode.go).
func laSurrogateWTF8(s string, i int) bool {
	return i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF
}

var (
	giaTriNull  = Value{&nut{kieu: KieuNull}}
	giaTriTrue  = Value{&nut{kieu: KieuBool, b: true}}
	giaTriFalse = Value{&nut{kieu: KieuBool}}
)

func giaTriSo(f float64) Value   { return Value{&nut{kieu: KieuSo, so: f}} }
func giaTriChuoi(s string) Value { return Value{&nut{kieu: KieuChuoi, chuoi: s}} }
func giaTriMang(m []Value) Value { return Value{&nut{kieu: KieuMang, mang: m}} }
func objectRong() Value          { return Value{&nut{kieu: KieuObject}} }

// Ham là một giá trị hàm JS (KieuHam).
func Ham() Value { return Value{&nut{kieu: KieuHam}} }
func giaTriObject(o *dungObject) Value {
	keys, vals := o.xep()
	return Value{&nut{kieu: KieuObject, keys: keys, vals: vals}}
}

// Chuoi dựng giá trị chuỗi từ byte WTF-8 — cho bước @Transform của DTO (vd
// SanitizePlain) thay giá trị đã parse bằng giá trị đã biến đổi.
func Chuoi(wtf8 string) Value { return giaTriChuoi(wtf8) }
