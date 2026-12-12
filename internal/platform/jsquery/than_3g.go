package jsquery

import (
	"math"
	"strconv"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Các check và biến đổi thân thêm cho lát 3g (review: create-review.dto.ts,
// report-review.dto.ts, seller-reply.dto.ts). Corpus
// internal/catalog/review/testdata/dto.jsonl (scripts/probe/p-dto.mjs) khoá
// kết quả.

// LengthThan: @Length(min, max) — typeof v === 'string' && isLength(v,
// {min, max}) (độ dài isLength như MinLengthThan). Thông điệp chọn theo
// args.value.length của JS (decorator/string/Length.js), KHÔNG theo isLength:
//   - !v || v.length < min ⇒ "$p must be longer than or equal to $min characters";
//   - v.length > max ⇒ "$p must be shorter than or equal to $max characters";
//   - còn lại ⇒ "$p must be longer than or equal to $min and shorter than or
//     equal to $max characters" (vd chuỗi qua .length nhưng hỏng isLength vì
//     selector U+FE0F, hay giá trị không phải chuỗi không có .length).
func LengthThan(ten string, min, max int) CheckThan {
	sMin, sMax := strconv.Itoa(min), strconv.Itoa(max)
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() == jsbody.KieuChuoi {
			n := doDaiIsLengthUTF16(donViUTF16(v.ChuoiWTF8()))
			if n >= min && n <= max {
				return true, nil
			}
		}
		dai := doDaiJS(v)
		switch {
		case !truthy(v) || dai < float64(min):
			return false, msgTheoGiaTri(ten + " must be longer than or equal to " + sMin + " characters")
		case dai > float64(max):
			return false, msgTheoGiaTri(ten + " must be shorter than or equal to " + sMax + " characters")
		}
		return false, msgTheoGiaTri(ten + " must be longer than or equal to " + sMin + " and shorter than or equal to " + sMax + " characters")
	}, ""}
}

// doDaiJS là v.length của JS: chuỗi ⇒ số đơn vị UTF-16, mảng ⇒ số phần tử,
// object có key "length" ⇒ giá trị đó ép số như phép so `<`/`>` (số giữ
// nguyên, chuỗi Number(), bool 0/1, null 0); còn lại ⇒ NaN (undefined).
func doDaiJS(v jsbody.Value) float64 {
	switch v.Kieu() {
	case jsbody.KieuChuoi:
		return float64(len(donViUTF16(v.ChuoiWTF8())))
	case jsbody.KieuMang:
		return float64(len(v.Mang()))
	case jsbody.KieuObject:
		if l, ok := v.Lay("length"); ok {
			return soJS(l)
		}
	}
	return math.NaN()
}

// soJS là Number(v) cho giá trị JSON: object/mảng ⇒ NaN (đủ cho các ca
// corpus: ToPrimitive của mảng một phần tử không được mô phỏng).
func soJS(v jsbody.Value) float64 {
	switch v.Kieu() {
	case jsbody.KieuSo:
		return v.So()
	case jsbody.KieuChuoi:
		return ToNumber(v.ChuoiWTF8())
	case jsbody.KieuBool:
		if v.Bool() {
			return 1
		}
		return 0
	case jsbody.KieuNull:
		return 0
	}
	return math.NaN()
}

// truthy là ToBoolean của JS trên giá trị JSON.
func truthy(v jsbody.Value) bool {
	switch v.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		return false
	case jsbody.KieuBool:
		return v.Bool()
	case jsbody.KieuSo:
		x := v.So()
		return x != 0 && !math.IsNaN(x)
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8() != ""
	}
	return true
}

// ArrayMaxSizeThan: @ArrayMaxSize(n) — Array.isArray(v) && v.length <= n.
func ArrayMaxSizeThan(n int, msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuMang && len(v.Mang()) <= n, nil
	}, msg}
}

// EachIsUrlThan: @IsUrl(opts, { each: true }) — mảng ⇒ mọi phần tử là chuỗi
// URL; không phải mảng ⇒ kiểm chính giá trị (như EachIsStringThan). msg đã
// mang tiền tố "each value in ".
func EachIsUrlThan(opts TuyChonURL, msg string) CheckThan {
	mot := func(p jsbody.Value) bool {
		return p.Kieu() == jsbody.KieuChuoi && isURL(donViUTF16(p.ChuoiWTF8()), opts)
	}
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() != jsbody.KieuMang {
			return mot(v), nil
		}
		for _, p := range v.Mang() {
			if !mot(p) {
				return false, nil
			}
		}
		return true, nil
	}, msg}
}

// TypeNumberThan là @Type(() => Number) của class-transformer 0.5.1
// (TransformOperationExecutor.transform, PLAIN_TO_CLASS): mảng ⇒ biến đổi từng
// phần tử (đệ quy); null ⇒ null; còn lại ⇒ Number(v) (chuỗi theo ToNumber,
// bool 0/1, object ⇒ NaN). Dùng làm FieldThan.BienDoi.
func TypeNumberThan(v jsbody.Value) jsbody.Value {
	switch v.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull, jsbody.KieuSo:
		return v
	case jsbody.KieuMang:
		m := v.Mang()
		ra := make([]jsbody.Value, len(m))
		for i, p := range m {
			ra[i] = TypeNumberThan(p)
		}
		return jsbody.TaoMang(ra)
	}
	return jsbody.So(soJS(v))
}
