package sanitize

import "github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"

// PlainThan là @SanitizePlain() trên giá trị thân đã JSON.parse: chỉ chuỗi bị
// đổi (typeof value === 'string'), kiểu khác giữ nguyên để check sau báo lỗi.
// Dùng làm jsquery.FieldThan.BienDoi.
func PlainThan(v jsbody.Value) jsbody.Value {
	if v.Kieu() != jsbody.KieuChuoi {
		return v
	}
	return jsbody.Chuoi(Plain(v.ChuoiWTF8()))
}

// RichThan là @SanitizeRich(), cùng quy ước với PlainThan.
func RichThan(v jsbody.Value) jsbody.Value {
	if v.Kieu() != jsbody.KieuChuoi {
		return v
	}
	return jsbody.Chuoi(Rich(v.ChuoiWTF8()))
}
