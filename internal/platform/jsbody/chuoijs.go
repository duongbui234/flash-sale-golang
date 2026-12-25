package jsbody

import (
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// ChuoiJS là String(v) của JS cho giá trị JSON (mảng ⇒ join(","), phần tử
// null ⇒ ""; object ⇒ "[object Object]").
func ChuoiJS(v Value) string {
	switch v.Kieu() {
	case KieuUndefined:
		return "undefined"
	case KieuNull:
		return "null"
	case KieuBool:
		if v.Bool() {
			return "true"
		}
		return "false"
	case KieuSo:
		return string(jsjson.AppendSo(nil, v.So()))
	case KieuChuoi:
		return v.ChuoiWTF8()
	case KieuMang:
		ps := v.Mang()
		phan := make([]string, len(ps))
		for i, p := range ps {
			if k := p.Kieu(); k != KieuNull && k != KieuUndefined {
				phan[i] = ChuoiJS(p)
			}
		}
		return strings.Join(phan, ",")
	}
	return "[object Object]"
}
