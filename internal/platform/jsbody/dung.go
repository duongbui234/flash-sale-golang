package jsbody

import "github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"

// TaoMang dựng mảng JS từ các phần tử (bản sao lát).
func TaoMang(vs []Value) Value { return giaTriMang(append([]Value(nil), vs...)) }

// TaoObject dựng object JS: keys[i] ⇒ vals[i], key trùng giữ vị trí lần đầu và
// giá trị lần cuối, thứ tự theo Object.keys (chỉ số mảng trước) — như thứ tự
// gán thuộc tính lên một object JS mới. Panic nếu hai lát khác độ dài.
func TaoObject(keys []string, vals []Value) Value {
	if len(keys) != len(vals) {
		panic("jsbody: TaoObject cần keys và vals cùng độ dài")
	}
	if len(keys) == 0 {
		return objectRong()
	}
	var o dungObject
	for i, k := range keys {
		o.dat(k, vals[i])
	}
	return giaTriObject(&o)
}

// So dựng giá trị số.
func So(f float64) Value { return giaTriSo(f) }

// ChuoiTuByte là Buffer.toString('utf8') của Node: byte hỏng thành U+FFFD.
func ChuoiTuByte(b []byte) Value { return giaTriChuoi(wtf8(giaiUTF8(b))) }

// Null là giá trị null.
func Null() Value { return giaTriNull }

// Bool dựng giá trị boolean.
func Bool(b bool) Value {
	if b {
		return giaTriTrue
	}
	return giaTriFalse
}

// JSON trả JSON.stringify(v) của V8: undefined ⇒ nil (JSON.stringify trả
// undefined), thuộc tính có giá trị undefined bị bỏ, phần tử mảng undefined ⇒
// null, số theo Number::toString, chuỗi WTF-8 với surrogate lẻ ⇒ \udxxx.
func (v Value) JSON() []byte {
	if k := v.Kieu(); k == KieuUndefined || k == KieuHam {
		return nil
	}
	return ghiJSON(nil, v)
}

func ghiJSON(dst []byte, v Value) []byte {
	switch v.Kieu() {
	case KieuUndefined, KieuNull, KieuHam:
		return append(dst, "null"...)
	case KieuBool:
		if v.n.b {
			return append(dst, "true"...)
		}
		return append(dst, "false"...)
	case KieuSo:
		return jsjson.AppendSo(dst, v.n.so)
	case KieuChuoi:
		return jsjson.AppendChuoi(dst, v.n.chuoi)
	case KieuMang:
		dst = append(dst, '[')
		for i, p := range v.n.mang {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = ghiJSON(dst, p)
		}
		return append(dst, ']')
	}
	dst = append(dst, '{')
	dau := true
	for i, k := range v.n.keys {
		if k := v.n.vals[i].Kieu(); k == KieuUndefined || k == KieuHam {
			continue
		}
		if !dau {
			dst = append(dst, ',')
		}
		dau = false
		dst = jsjson.AppendChuoi(dst, k)
		dst = append(dst, ':')
		dst = ghiJSON(dst, v.n.vals[i])
	}
	return append(dst, '}')
}
