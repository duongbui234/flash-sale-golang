package jsquery

import (
	"errors"
	"math"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// ErrNgayToPrimitive: new Date(object) mà object tự khai "toString" trong JSON ⇒
// TypeError "Cannot convert object to primitive value" ⇒ Nest 500, đè mọi lỗi 400.
var ErrNgayToPrimitive = errors.New("jsquery: new Date ném TypeError (object không đổi được ra giá trị nguyên thuỷ)")

// NgayThan là BienDoi của @Type(() => Date): class-transformer gọi new Date(giá trị) trên
// mọi thứ khác null. Kết quả là số mili giây (KieuSo); Invalid Date là NaN; lời gọi ném là
// jsbody.Ham(), thứ JSON không bao giờ sinh ra. Mảng thành mảng Date, nên @IsDate trượt.
// loc là múi giờ của process Nest, cho chuỗi không ghi múi giờ.
func NgayThan(loc *time.Location) func(jsbody.Value) jsbody.Value {
	var doi func(v jsbody.Value) jsbody.Value
	doi = func(v jsbody.Value) jsbody.Value {
		switch v.Kieu() {
		case jsbody.KieuUndefined, jsbody.KieuNull:
			return v
		case jsbody.KieuMang:
			ds := v.Mang()
			for i, p := range ds {
				if ds[i] = doi(p); ds[i].Kieu() == jsbody.KieuHam {
					return jsbody.Ham()
				}
			}
			return jsbody.TaoMang(ds)
		case jsbody.KieuBool:
			if v.Bool() {
				return jsbody.So(1)
			}
			return jsbody.So(0)
		case jsbody.KieuSo:
			return jsbody.So(timeClip(v.So()))
		case jsbody.KieuChuoi:
			if ms, ok := NgayJS(v.ChuoiWTF8(), loc); ok {
				return jsbody.So(float64(ms))
			}
			return jsbody.So(math.NaN())
		}
		// Object: valueOf mặc định trả chính object, nên JS hỏi tiếp toString.
		if _, co := v.Lay("toString"); co {
			return jsbody.Ham()
		}
		return jsbody.So(math.NaN())
	}
	return doi
}

// timeClip là TimeClip của ECMAScript: ngoài ±8.64e15 là NaN, phần lẻ cắt về 0.
func timeClip(x float64) float64 {
	if math.IsNaN(x) || math.Abs(x) > v8MaxTimeMs {
		return math.NaN()
	}
	return math.Trunc(x) + 0 // -0 ⇒ 0
}

// IsDateThan: @IsDate() sau NgayThan: value instanceof Date && !isNaN(value.getTime()).
func IsDateThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() == jsbody.KieuHam {
			return false, ErrNgayToPrimitive
		}
		return v.Kieu() == jsbody.KieuSo && !math.IsNaN(v.So()), nil
	}, msg}
}

// IsNumberStringKhongDauThan: @IsNumberString({ no_symbols: true }), /^[0-9]+$/: không dấu,
// không phần lẻ.
func IsNumberStringKhongDauThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && toanSo(v.ChuoiWTF8(), false), nil
	}, msg}
}

// ArrayMinSizeThan: @ArrayMinSize(n), Array.isArray(v) && v.length >= n.
func ArrayMinSizeThan(n int, msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuMang && len(v.Mang()) >= n, nil
	}, msg}
}
