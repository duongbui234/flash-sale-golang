package auth

// lydo.go — new_value của POST /api/v1/auth/:userId/anonymize (spec SP2 §13.1 M7; §13.7 điểm 2, 5; ID-024,
// ID-034, ID-036; NB-054, NB-058).
//
// Nest ghi new_value = K(Z(Ro({reason, anonymizedAt}))) của @prisma/client 7.8.0 (runtime/client.js dòng 10:
// Ro, ko, Rc, kc; dòng 2: Fe; dòng 11: Z, fp, gp, yp, K), rồi PG parse text đó thành jsonb. reason là giá trị
// JSON.parse của thân (user-anonymization.service.ts:49-60). Go mô phỏng đúng ba lượt trên jsbody.Value, trừ
// phần giải tagged mà chủ dự án chốt không port (ID-036), và đếm độ sâu ngay trong ba lượt (ID-034, T_a).
//
// Mọi lần tra thuộc tính của Prisma là tra theo chuỗi prototype của JS. Object của JSON.parse chỉ có thuộc
// tính riêng (key "__proto__" là thuộc tính riêng bình thường); object do ko/gp dựng thì `r[k] = …` đi qua
// setter __proto__ của Object.prototype, nên prototype của chúng đổi được. Code Prisma chạy strict mode
// ("use strict" đầu runtime/client.js): phép gán thất bại thì ném TypeError.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// nguongSauLyDo là T_a của ID-034 mở rộng sang anonymize (§13.7 điểm 2): ngưỡng lạnh nhỏ nhất của chín hình
// gốc mà Task 2(c) đo trên Nest (do-sau-ly-do-node.jsonl, dòng tomTat). Độ sâu đếm theo định nghĩa M7: reason ở
// tầng 1, mỗi mảng hay object mà một lượt THẬT SỰ đi vào là một tầng; riêng lượt K, mỗi giá trị nó thăm (lá
// nguyên thuỷ, BigInt, cả thuộc tính undefined mà K rồi bỏ) cũng chiếm tầng của nó — replacer của K được gọi cho
// cả lá, tốn thêm một tầng stack (đợt sửa cuối 2c, T6-I1: Nest lạnh 500 ở T_a − 1 mảng có lá số); lá Uint8Array
// chiếm tangLaByteLyDo tầng. Chạm tầng nguongSauLyDo ⇒ errLyDoQuaSau.
const nguongSauLyDo = 2272

// tangLaByteLyDo là số tầng một lá Uint8Array (kết quả tag Bytes) chiếm ở lượt K: replacer của K gọi
// Buffer.from(r.buffer, r.byteOffset, r.byteLength).toString("base64") cho lá đó, chồng nhiều khung stack hơn
// một lá thường. Re-review F1 đo Ro/Z/K thật của @prisma/client 7.8.0 trên Node v24.15.0 thuần, 6 mức đệm stack
// (bang-chung-review-cuoi/rr-f1-t6): tiến trình lạnh mảng rỗng qua tới 2314 tầng, mảng có lá Bytes chỉ tới 2217
// container ⇒ Δ 96–97 tầng (ấm Δ 3–5), lỗi RangeError trong K — Nest 500 sau UPDATE. Lấy 128 (> 97, bảo thủ,
// không đo thêm trên app): lá Bytes ở tầng t ⇒ errLyDoQuaSau khi t + 127 ≥ nguongSauLyDo. Chỉ làm Go 500 sớm hơn
// Nest (đúng chiều §13.7 điểm 2), không bao giờ Nest 500/Go 201.
const tangLaByteLyDo = 128

// Ba lỗi của jsonLyDo. Cả ba ⇒ 500 TRƯỚC UPDATE (kiểm ngay sau SELECT, không scrub). Chữ cố định, không mang
// nội dung reason (log không ghi reason, §13.7 phần tự quyết).
var (
	errLyDoQuaSau = errors.New("auth: reason lồng quá sâu (ID-034)")
	errLyDoNem    = errors.New("auth: bộ tuần tự Prisma ném với reason (ID-024)")
	errLyDoID036  = errors.New("auth: reason cần giải tagged DateTime/Decimal hay value không phải chuỗi (ID-036)")
)

// loaiJS là dạng của một giaTriJS.
type loaiJS uint8

const (
	loaiJSUndefined loaiJS = iota
	loaiJSNull
	loaiJSBool
	loaiJSSo
	loaiJSChuoi
	loaiJSMang   // mảng dựng mới: Rc của Ro, e.map(Z) của Z (phần tử có thể undefined)
	loaiJSObject // object dựng mới: ko của Ro, gp của Z (key theo thứ tự chèn, prototype riêng)
	loaiJSBocRaw // {$type: "Raw", value: <object gốc>} mà ko dựng khi $type truthy: object thường, hai key riêng
	loaiJSGoc    // mảng/object gốc của JSON.parse: cây values thô, object gốc đã mở bọc, kết quả tag Json
	loaiJSBigInt // BigInt của tag BigInt: K in chuỗi thập phân (replacer r.toString())
	loaiJSByte   // Uint8Array của tag Bytes: K in base64 (replacer Buffer…toString("base64"))
	loaiJSHamTao // hàm dựng Object/Array/Uint8Array: chỉ là kết quả tra "constructor" để đọc .name
)

// giaTriJS là mô hình giá trị JS tối thiểu cho ba lượt: null | bool | số | chuỗi (WTF-8) | mảng | object (key
// thứ tự chèn, prototype: mặc định | null | *giaTriJS) | bọc Raw (jsbody.Value gốc CHƯA mở: K in
// {"$type":"Raw","value":<gốc>}) | gốc (jsbody.Value đã mở hay values thô: K in nguyên) | undefined | tagged
// đã giải (BigInt, byte). Không có dạng Date, Decimal: gặp ⇒ errLyDoID036. Chuỗi, số, bool, null của cây gốc
// luôn được đổi sang dạng nguyên thuỷ tương ứng (giaTriTuGocJS), nên loaiJSGoc chỉ là mảng hay object.
type giaTriJS struct {
	loai     loaiJS
	b        bool
	so       float64
	chuoi    string       // loaiJSChuoi (WTF-8); loaiJSBigInt (thập phân); loaiJSHamTao (tên hàm)
	mangByte []byte       // loaiJSByte
	goc      jsbody.Value // loaiJSGoc, loaiJSBocRaw
	mang     []giaTriJS   // loaiJSMang
	obj      *objectJS    // loaiJSObject
}

// objectJS là object do ko (Ro) hay gp (Z) dựng: thuộc tính riêng (đều là dữ liệu, ghi được, liệt kê được)
// theo thứ tự tạo — trùng thứ tự Object.keys vì nguồn đã theo thứ tự đó (chỉ số mảng tăng dần trước) — giá
// trị có thể undefined (key vẫn có mặt và che key cùng tên của prototype).
type objectJS struct {
	keys   []string
	vals   []giaTriJS
	proto  *giaTriJS // nil: Object.prototype; loaiJSNull: null; khác: object, mảng, bọc Raw, gốc hay Uint8Array
	coByte bool      // chuỗi prototype có một Uint8Array (chỉ gp của Z dựng được)
}

var undefinedJS = giaTriJS{}

func chuoiJS(s string) giaTriJS { return giaTriJS{loai: loaiJSChuoi, chuoi: s} }

// giaTriTuGocJS đổi một giá trị của JSON.parse sang giaTriJS: nguyên thuỷ thành dạng nguyên thuỷ, mảng và
// object giữ nguyên gốc (loaiJSGoc). Undefined ⇒ undefined.
func giaTriTuGocJS(v jsbody.Value) giaTriJS {
	switch v.Kieu() {
	case jsbody.KieuNull:
		return giaTriJS{loai: loaiJSNull}
	case jsbody.KieuBool:
		return giaTriJS{loai: loaiJSBool, b: v.Bool()}
	case jsbody.KieuSo:
		return giaTriJS{loai: loaiJSSo, so: v.So()}
	case jsbody.KieuChuoi:
		return chuoiJS(v.ChuoiWTF8())
	case jsbody.KieuMang, jsbody.KieuObject:
		return giaTriJS{loai: loaiJSGoc, goc: v}
	}
	return undefinedJS
}

// laObjectJS: typeof x là "object" và x khác null — giá trị mà setter __proto__ nhận làm prototype.
func (x giaTriJS) laObjectJS() bool {
	switch x.loai {
	case loaiJSMang, loaiJSObject, loaiJSBocRaw, loaiJSGoc, loaiJSByte:
		return true
	}
	return false
}

// laMangJS: Array.isArray(x).
func (x giaTriJS) laMangJS() bool {
	return x.loai == loaiJSMang || x.loai == loaiJSGoc && x.goc.Kieu() == jsbody.KieuMang
}

// truthyJS: giá trị của JSON.parse là truthy theo JS (chuỗi khác rỗng, số khác 0 và NaN, true, mảng, object).
func truthyJS(v jsbody.Value) bool {
	switch v.Kieu() {
	case jsbody.KieuBool:
		return v.Bool()
	case jsbody.KieuSo:
		return v.So() != 0 && !math.IsNaN(v.So())
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8() != ""
	case jsbody.KieuMang, jsbody.KieuObject:
		return true
	}
	return false
}

// layJS là [[Get]](x, key) theo chuỗi prototype, cho key ∈ {"$type", "value", "constructor", "name"} (không
// phải chỉ số mảng). Object.prototype chỉ có "constructor" (Object) trong bốn key đó; Array.prototype chỉ có
// "constructor" (Array); %TypedArray%.prototype, Uint8Array.prototype chỉ có "constructor"; String, Number,
// Boolean.prototype không có key nào trong bốn key đó trừ "constructor", mà Z không bao giờ tra "constructor"
// trên nguyên thuỷ (chỉ tra "name" của giá trị constructor).
func layJS(x giaTriJS, key string) giaTriJS {
	for {
		switch x.loai {
		case loaiJSObject:
			if i := slices.Index(x.obj.keys, key); i >= 0 {
				return x.obj.vals[i]
			}
			if x.obj.proto == nil {
				return layObjectPrototypeJS(key)
			}
			x = *x.obj.proto
			if x.loai == loaiJSNull {
				return undefinedJS
			}
			continue
		case loaiJSBocRaw:
			switch key {
			case "$type":
				return chuoiJS("Raw")
			case "value":
				return giaTriTuGocJS(x.goc)
			}
			return layObjectPrototypeJS(key)
		case loaiJSGoc:
			if x.goc.Kieu() == jsbody.KieuObject {
				if v, ok := x.goc.Lay(key); ok {
					return giaTriTuGocJS(v)
				}
				return layObjectPrototypeJS(key)
			}
			return layHamTaoJS(key, "Array")
		case loaiJSMang:
			return layHamTaoJS(key, "Array")
		case loaiJSByte:
			return layHamTaoJS(key, "Uint8Array")
		case loaiJSHamTao:
			if key == "name" {
				return chuoiJS(x.chuoi)
			}
		}
		return undefinedJS
	}
}

func layObjectPrototypeJS(key string) giaTriJS { return layHamTaoJS(key, "Object") }

// layHamTaoJS: tra key trên prototype mặc định của một loại, mà "constructor" của nó là hàm dựng ten.
func layHamTaoJS(key, ten string) giaTriJS {
	if key == "constructor" {
		return giaTriJS{loai: loaiJSHamTao, chuoi: ten}
	}
	return undefinedJS
}

// datProtoJS đặt prototype của o (setter __proto__ đã nhận p: object hay null).
func (o *objectJS) datProtoJS(p giaTriJS) {
	o.proto = &p
	o.coByte = p.loai == loaiJSByte || p.loai == loaiJSObject && p.obj.coByte
}

// ganJS là `o[k] = x` (strict mode) trên object o đang dựng (ko, gp), mỗi k một lần:
//   - k "__proto__": setter của Object.prototype — object, mảng hay null ⇒ prototype mới; còn lại bỏ qua; key
//     không được tạo (lúc gán key này chuỗi prototype của o còn là mặc định: mỗi object chỉ có một key như vậy);
//   - chuỗi prototype có Uint8Array (chỉ gp dựng được, khi tag Bytes làm __proto__): [[Set]] của TypedArray —
//     key là chỉ số số chuẩn (CanonicalNumericIndexString) mà ngoài [0, length) hay không nguyên hay -0 ⇒ bỏ
//     qua; "length", "byteLength", "byteOffset", "buffer" (getter không setter), "BYTES_PER_ELEMENT" (không ghi
//     được) ⇒ TypeError ⇒ errLyDoNem; key riêng của một object trong chuỗi đứng trước Uint8Array ⇒ tạo;
//   - còn lại: mọi thuộc tính tìm thấy trên chuỗi là dữ liệu ghi được ⇒ tạo thuộc tính riêng trên o.
func (o *objectJS) ganJS(k string, x giaTriJS) error {
	if k == "__proto__" {
		if x.loai == loaiJSNull || x.laObjectJS() {
			o.datProtoJS(x)
		}
		return nil
	}
	if o.coByte {
		for p := o.proto; ; {
			if p.loai == loaiJSObject {
				if slices.Contains(p.obj.keys, k) {
					break
				}
				p = p.obj.proto // coByte ⇒ chuỗi còn tới Uint8Array, không gặp nil hay null trước đó
				continue
			}
			// p là Uint8Array.
			if la, hopLe := chiSoTypedArrayJS(k, len(p.mangByte)); la {
				if !hopLe {
					return nil
				}
				break
			}
			switch k {
			case "length", "byteLength", "byteOffset", "buffer", "BYTES_PER_ELEMENT":
				return errLyDoNem
			}
			break
		}
	}
	o.keys = append(o.keys, k)
	o.vals = append(o.vals, x)
	return nil
}

// chiSoTypedArrayJS: k có phải chỉ số số chuẩn (CanonicalNumericIndexString: "-0", hay ToString(ToNumber(k))
// === k) không, và nếu có thì có phải chỉ số hợp lệ của Uint8Array dài n (IsValidIntegerIndex: nguyên, không
// -0, 0 ≤ i < n) không.
func chiSoTypedArrayJS(k string, n int) (la, hopLe bool) {
	if k == "-0" {
		return true, false
	}
	f, err := strconv.ParseFloat(k, 64)
	var ne *strconv.NumError
	if err != nil && !(errors.As(err, &ne) && ne.Err == strconv.ErrRange) {
		return false, false
	}
	if httpx.SoJSNode(f) != k {
		return false, false
	}
	return true, f == math.Trunc(f) && f >= 0 && f < float64(n)
}

func kiemSauLyDo(tang int) error {
	if tang >= nguongSauLyDo {
		return errLyDoQuaSau
	}
	return nil
}

// roPrisma là lượt một Ro(v) (runtime/client.js dòng 10), reason ở tầng 1. Kiểm theo đúng thứ tự của Ro:
//  1. null, bool, số, chuỗi ⇒ giữ; mảng ⇒ từng phần tử qua Ro (Rc);
//  2. object có __prismaRawParameters__ === true ⇒ values THÔ (không qua Ro; vắng ⇒ undefined) — kc;
//  3. object có toStringTag === "[object Decimal]" ⇒ Decimal.isDecimal ⇒ e.toFixed() ném TypeError — Fe;
//  4. object có $type truthy ⇒ bọc Raw, giữ object gốc, không duyệt con — ko (shouldWrapRawValues mặc định true);
//  5. object khác ⇒ object mới, duyệt for…in (thứ tự Object.keys), r[k] = Ro(con) — ko.
//
// Các phép kiểm Date, Param, FieldRef, ArrayBuffer.isView, khoá Symbol của ObjectEnumValue, toJSON là hàm
// không đạt được từ JSON. Độ sâu: Ro đi vào mảng (bước 1) và object thường (bước 5), kể cả giá trị của
// __proto__; không đi vào kc, bọc Raw, object ném ở bước 3.
func roPrisma(v jsbody.Value) (giaTriJS, error) { return roPrismaTang(v, 1) }

func roPrismaTang(v jsbody.Value, tang int) (giaTriJS, error) {
	switch v.Kieu() {
	case jsbody.KieuMang:
		if err := kiemSauLyDo(tang); err != nil {
			return undefinedJS, err
		}
		con := v.Mang()
		ra := make([]giaTriJS, len(con))
		for i, c := range con {
			x, err := roPrismaTang(c, tang+1)
			if err != nil {
				return undefinedJS, err
			}
			ra[i] = x
		}
		return giaTriJS{loai: loaiJSMang, mang: ra}, nil
	case jsbody.KieuObject:
		if p, ok := v.Lay("__prismaRawParameters__"); ok && p.Kieu() == jsbody.KieuBool && p.Bool() {
			gt, _ := v.Lay("values")
			return giaTriTuGocJS(gt), nil
		}
		if t, ok := v.Lay("toStringTag"); ok && t.Kieu() == jsbody.KieuChuoi && t.ChuoiWTF8() == "[object Decimal]" {
			return undefinedJS, errLyDoNem
		}
		if t, ok := v.Lay("$type"); ok && truthyJS(t) {
			return giaTriJS{loai: loaiJSBocRaw, goc: v}, nil
		}
		if err := kiemSauLyDo(tang); err != nil {
			return undefinedJS, err
		}
		o := &objectJS{}
		for k, c := range v.CacCap() {
			x, err := roPrismaTang(c, tang+1)
			if err != nil {
				return undefinedJS, err
			}
			if err := o.ganJS(k, x); err != nil {
				return undefinedJS, err
			}
		}
		return giaTriJS{loai: loaiJSObject, obj: o}, nil
	}
	return giaTriTuGocJS(v), nil
}

// zPrisma là lượt hai Z(x) (runtime/client.js dòng 11) trên kết quả lượt một, x ở tầng 1:
//  1. null, nguyên thuỷ, undefined ⇒ giữ; mảng ⇒ e.map(Z);
//  2. object có $type là chuỗi (riêng hay thừa kế qua prototype) ⇒ yp: giải tagged (bọc Raw ⇒ object gốc);
//  3. x.constructor (theo chuỗi prototype) khác null mà .name !== "Object" ⇒ giữ nguyên x như kết quả lượt
//     một, không duyệt con; constructor undefined (prototype null) ⇒ đọc .name của undefined ⇒ TypeError;
//  4. còn lại ⇒ gp: Object.keys + gán (`r[k] = Z(con)`, cùng luật gán của ko).
//
// Độ sâu: Z đi vào mảng và object dựng lại (gp), kể cả cây values thô; dừng ở bọc Raw, object giữ nguyên và
// object tagged (kết quả yp thay chỗ object đó ở cùng tầng).
func zPrisma(x giaTriJS) (giaTriJS, error) { return zPrismaTang(x, 1) }

func zPrismaTang(x giaTriJS, tang int) (giaTriJS, error) {
	if x.laMangJS() {
		if err := kiemSauLyDo(tang); err != nil {
			return undefinedJS, err
		}
		var con []giaTriJS
		if x.loai == loaiJSMang {
			con = x.mang
		} else {
			for _, c := range x.goc.Mang() {
				con = append(con, giaTriTuGocJS(c))
			}
		}
		ra := make([]giaTriJS, len(con))
		for i, c := range con {
			y, err := zPrismaTang(c, tang+1)
			if err != nil {
				return undefinedJS, err
			}
			ra[i] = y
		}
		return giaTriJS{loai: loaiJSMang, mang: ra}, nil
	}
	switch x.loai {
	case loaiJSObject, loaiJSBocRaw, loaiJSGoc:
	default:
		return x, nil
	}
	if t := layJS(x, "$type"); t.loai == loaiJSChuoi {
		return ypPrisma(t.chuoi, layJS(x, "value"))
	}
	switch c := layJS(x, "constructor"); c.loai {
	case loaiJSUndefined:
		return undefinedJS, errLyDoNem
	case loaiJSNull:
	default:
		if n := layJS(c, "name"); n.loai != loaiJSChuoi || n.chuoi != "Object" {
			return x, nil
		}
	}
	if err := kiemSauLyDo(tang); err != nil {
		return undefinedJS, err
	}
	r := &objectJS{}
	gan := func(k string, con giaTriJS) error {
		y, err := zPrismaTang(con, tang+1)
		if err != nil {
			return err
		}
		return r.ganJS(k, y)
	}
	if x.loai == loaiJSObject {
		for i, k := range x.obj.keys {
			if err := gan(k, x.obj.vals[i]); err != nil {
				return undefinedJS, err
			}
		}
	} else {
		for k, c := range x.goc.CacCap() {
			if err := gan(k, giaTriTuGocJS(c)); err != nil {
				return undefinedJS, err
			}
		}
	}
	return giaTriJS{loai: loaiJSObject, obj: r}, nil
}

// ypPrisma là yp({$type, value}) (runtime/client.js dòng 11), với giải tagged chủ dự án chốt 2026-10-12 (§13.7
// điểm 5, phương án b′):
//   - port như Nest: Raw, Enum ⇒ value thô; FieldRef, chuỗi lạ hay "" ⇒ ném; BigInt, Bytes, Json khi value là
//     chuỗi ⇒ BigInt(value) (StringToBigInt, sai ⇒ ném), Buffer.from(value, "base64"), JSON.parse(value) (sai
//     ⇒ ném; kết quả không qua Z nữa);
//   - không port, 500 trước UPDATE (ID-036): DateTime, Decimal ở mọi dạng value (Nest: new Date phụ thuộc TZ;
//     Decimal giả treo event loop, NB-058); BigInt, Bytes, Json có value không phải chuỗi.
func ypPrisma(t string, v giaTriJS) (giaTriJS, error) {
	switch t {
	case "Raw", "Enum":
		return v, nil
	case "DateTime", "Decimal":
		return undefinedJS, errLyDoID036
	case "BigInt", "Bytes", "Json":
		if v.loai != loaiJSChuoi {
			return undefinedJS, errLyDoID036
		}
		switch t {
		case "BigInt":
			s, ok := bigIntJS(v.chuoi)
			if !ok {
				return undefinedJS, errLyDoNem
			}
			return giaTriJS{loai: loaiJSBigInt, chuoi: s}, nil
		case "Bytes":
			return giaTriJS{loai: loaiJSByte, mangByte: base64BufferJS(v.chuoi)}, nil
		default:
			g, err := jsonParseJS(v.chuoi)
			if err != nil {
				return undefinedJS, errLyDoNem
			}
			return giaTriTuGocJS(g), nil
		}
	}
	return undefinedJS, errLyDoNem
}

// ghiK ghi JSON.stringify(x, replacer K) vào b (runtime/client.js dòng 11), x ở tầng 1: chuỗi qua
// httpx.ChuoiJSONNode, số hữu hạn qua httpx.SoJSNode (±Infinity ⇒ null), BigInt ⇒ chuỗi thập phân, Uint8Array
// ⇒ chuỗi base64; object in thuộc tính riêng theo thứ tự (undefined ⇒ bỏ key, không in prototype), mảng in
// undefined thành null. K thăm mọi giá trị của kết quả cuối (cây Raw, bọc Raw chưa mở, object giữ nguyên, kết
// quả Enum/Raw/Json) và gọi replacer cho từng giá trị, kể cả lá và thuộc tính undefined sẽ bị bỏ: mỗi giá trị
// nằm ở một tầng (mảng, object: tầng của nó; con: tầng + 1); lá Uint8Array chiếm tangLaByteLyDo tầng (tang …
// tang + tangLaByteLyDo − 1). toJSON không bao giờ là hàm (dữ liệu JSON), nên không gọi. x undefined (JSON.stringify trả undefined) do bên gọi xử lý; ở đây in null như phần tử mảng.
func ghiK(b *bytes.Buffer, x giaTriJS) error { return ghiKPrismaTang(b, x, 1) }

func ghiKPrismaTang(b *bytes.Buffer, x giaTriJS, tang int) error {
	if err := kiemSauLyDo(tang); err != nil {
		return err
	}
	switch x.loai {
	case loaiJSBool:
		b.WriteString(strconv.FormatBool(x.b))
	case loaiJSSo:
		ghiSoKPrisma(b, x.so)
	case loaiJSChuoi, loaiJSBigInt:
		httpx.ChuoiJSONNode(b, x.chuoi)
	case loaiJSByte:
		// Replacer của K đổi Uint8Array sang base64 ngay ở tầng này: tốn tangLaByteLyDo tầng stack.
		if err := kiemSauLyDo(tang + tangLaByteLyDo - 1); err != nil {
			return err
		}
		httpx.ChuoiJSONNode(b, base64.StdEncoding.EncodeToString(x.mangByte))
	case loaiJSMang:
		b.WriteByte('[')
		for i, c := range x.mang {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := ghiKPrismaTang(b, c, tang+1); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case loaiJSObject:
		b.WriteByte('{')
		phay := false
		for i, k := range x.obj.keys {
			c := x.obj.vals[i]
			if c.loai == loaiJSUndefined || c.loai == loaiJSHamTao {
				// K vẫn gọi replacer cho thuộc tính này (tầng + 1) rồi mới bỏ key.
				if err := kiemSauLyDo(tang + 1); err != nil {
					return err
				}
				continue
			}
			if phay {
				b.WriteByte(',')
			}
			phay = true
			httpx.ChuoiJSONNode(b, k)
			b.WriteByte(':')
			if err := ghiKPrismaTang(b, c, tang+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case loaiJSBocRaw:
		b.WriteString(`{"$type":"Raw","value":`)
		if err := ghiGocKPrisma(b, x.goc, tang+1); err != nil {
			return err
		}
		b.WriteByte('}')
	case loaiJSGoc:
		return ghiGocKPrisma(b, x.goc, tang)
	default: // null; undefined, hàm dựng trong mảng
		b.WriteString("null")
	}
	return nil
}

// ghiGocKPrisma ghi một giá trị của JSON.parse như JSON.stringify (key "__proto__" riêng được in); mọi giá trị,
// kể cả lá, ở tầng tang như ghiKPrismaTang.
func ghiGocKPrisma(b *bytes.Buffer, v jsbody.Value, tang int) error {
	if err := kiemSauLyDo(tang); err != nil {
		return err
	}
	switch v.Kieu() {
	case jsbody.KieuMang:
		b.WriteByte('[')
		for i, c := range v.Mang() {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := ghiGocKPrisma(b, c, tang+1); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case jsbody.KieuObject:
		b.WriteByte('{')
		phay := false
		for k, c := range v.CacCap() {
			if phay {
				b.WriteByte(',')
			}
			phay = true
			httpx.ChuoiJSONNode(b, k)
			b.WriteByte(':')
			if err := ghiGocKPrisma(b, c, tang+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return ghiKPrismaTang(b, giaTriTuGocJS(v), tang)
	}
	return nil
}

func ghiSoKPrisma(b *bytes.Buffer, f float64) {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		b.WriteString("null")
		return
	}
	b.WriteString(httpx.SoJSNode(f))
}

// jsonLyDo trả byte K(Z(Ro(v))) của reason v (giá trị của key "reason" trong new_value). Hàm thuần: không đọc
// đồng hồ, không I/O — service.AnDanh gọi đúng một lần, trước khi mở transaction (đợt sửa cuối 2c, A-1). Lỗi:
//   - errLyDoQuaSau: một trong ba lượt đi vào tầng nguongSauLyDo, hay K thăm một giá trị (kể cả lá) ở tầng đó
//     (ID-034 mở rộng, §13.7 điểm 2);
//   - errLyDoNem: Nest ném ở lượt một hay hai (Fe, constructor của prototype null, tag lạ/FieldRef/"",
//     BigInt hay JSON.parse hỏng, gán vào thuộc tính chỉ đọc của Uint8Array) — Nest 500 SAU UPDATE (ID-024);
//   - errLyDoID036: Z giải DateTime/Decimal, hay BigInt/Bytes/Json có value không phải chuỗi (§13.7 điểm 5).
//
// Lỗi nào gặp trước theo thứ tự duyệt của Nest thì trả lỗi đó. Kết quả undefined (v Undefined, kc không có
// values, Raw/Enum không có value) ⇒ (nil, nil): key reason bị bỏ. Không dùng jsquery.DoSau: anonymize không
// qua stripProtoKeys, và độ sâu M7 chỉ đếm phần cây Prisma thật sự duyệt.
func jsonLyDo(v jsbody.Value) ([]byte, error) {
	x, err := roPrisma(v)
	if err != nil {
		return nil, err
	}
	y, err := zPrisma(x)
	if err != nil {
		return nil, err
	}
	if y.loai == loaiJSUndefined {
		return nil, nil
	}
	var b bytes.Buffer
	if err := ghiK(&b, y); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// newValueAnDanh trả đúng text new_value Nest gửi PG: {"reason":<lyDo>,"anonymizedAt":"<toISOString>"}
// (user-anonymization.service.ts:53-56; key theo thứ tự đó). lyDo là byte jsonLyDo(reason) đã tính (không tuần tự
// lại — A-1): nil (reason Undefined: thân không có key reason, thân là mảng; hay K(Z(Ro)) ra undefined) ⇒ bỏ key
// reason; JSON null ⇒ "reason":null. luc in như Date.prototype.toISOString (UTC, ba chữ số ms, cắt phần dưới ms).
func newValueAnDanh(lyDo []byte, luc time.Time) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	if lyDo != nil {
		b.WriteString(`"reason":`)
		b.Write(lyDo)
		b.WriteByte(',')
	}
	iso, _ := httpx.NewTime(luc).MarshalJSON()
	b.WriteString(`"anonymizedAt":`)
	b.Write(iso)
	b.WriteByte('}')
	return b.Bytes()
}

// chuoiJSNem báo `${reason}` ở dòng log user-anonymization.service.ts:76 có ném TypeError không, xét trên
// object GỐC của JSON.parse (Prisma không đổi biến reason). Object có key riêng "toString" (dữ liệu, không bao
// giờ gọi được) ⇒ OrdinaryToPrimitive bỏ toString, valueOf (của Object.prototype hay riêng) không trả nguyên
// thuỷ ⇒ ném; object khác in "[object Object]", không duyệt con. Mảng ⇒ join: ném khi một phần tử (đệ quy qua
// mảng) ném. Còn lại (undefined, null, nguyên thuỷ) không ném.
func chuoiJSNem(reason jsbody.Value) bool {
	switch reason.Kieu() {
	case jsbody.KieuObject:
		_, co := reason.Lay("toString")
		return co
	case jsbody.KieuMang:
		for _, c := range reason.Mang() {
			if chuoiJSNem(c) {
				return true
			}
		}
	}
	return false
}

// emailAnDanh là email ẩn danh của user (user-anonymization.service.ts:33-38): "deleted-" + 16 ký tự hex đầu
// của sha256(email đọc từ DB, UTF-8) + "@anonymized.local". Tất định theo email gốc (NB-057: trùng ⇒ 23505).
func emailAnDanh(email string) string {
	h := sha256.Sum256([]byte(email))
	return "deleted-" + hex.EncodeToString(h[:])[:16] + "@anonymized.local"
}

// bigIntJS là BigInt(s) với s là chuỗi (StringToBigInt, ECMA-262 §7.1.14): cắt khoảng trắng JS hai đầu
// (WhiteSpace và LineTerminator), rỗng ⇒ 0; tiền tố 0x/0X, 0o/0O, 0b/0B (không dấu); hay dấu +/- tuỳ chọn rồi
// chữ số thập phân ASCII. Không dấu phân cách, không phần thập phân, không mũ. Trả chuỗi thập phân của giá trị
// (BigInt.prototype.toString, "-0" ⇒ "0"); sai cú pháp ⇒ false (SyntaxError).
func bigIntJS(s string) (string, bool) {
	s = strings.TrimFunc(s, laKhoangTrangJS)
	if s == "" {
		return "0", true
	}
	co, so, am := 10, s, false
	if len(s) > 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			co, so = 16, s[2:]
		case 'o', 'O':
			co, so = 8, s[2:]
		case 'b', 'B':
			co, so = 2, s[2:]
		}
	}
	if co == 10 && (so[0] == '+' || so[0] == '-') {
		am, so = so[0] == '-', so[1:]
	}
	if so == "" {
		return "", false
	}
	for i := 0; i < len(so); i++ {
		if d := giaTriChuSoJS(so[i]); d < 0 || d >= co {
			return "", false
		}
	}
	n, ok := new(big.Int).SetString(so, co)
	if !ok {
		return "", false
	}
	if am {
		n.Neg(n)
	}
	return n.String(), true
}

func giaTriChuSoJS(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return -1
}

// laKhoangTrangJS: StrWhiteSpaceChar của JS — TAB, VT, FF, ZWNBSP (U+FEFF), mọi ký tự Zs (U+0020, U+00A0,
// U+1680, U+2000…U+200A, U+202F, U+205F, U+3000) và LineTerminator (LF, CR, U+2028, U+2029).
func laKhoangTrangJS(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// donViUTF16JS giải chuỗi WTF-8 thành đơn vị UTF-16 (surrogate lẻ 3 byte ED A0..BF xx thành đúng đơn vị đó).
func donViUTF16JS(s string) []uint16 {
	u := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		if laSurrogateJS(s, i) {
			u = append(u, 0xD000|uint16(s[i+1]&0x3F)<<6|uint16(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		u = utf16.AppendRune(u, r)
		i += n
	}
	return u
}

// laSurrogateJS: s[i:i+3] là một surrogate lẻ dạng WTF-8 (chuỗi của jsbody.Value). Bản sao thứ ba của
// laSurrogateWTF8 ở internal/platform/jsbody/value.go và internal/platform/httpx/jsonnode.go (cùng tiền điều kiện
// WTF-8, chỉ xét hai byte đầu; không gọi chéo vì cả hai không export) — sửa một bản thì sửa cả ba.
func laSurrogateJS(s string, i int) bool {
	return i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF
}

// bangBase64JS là unbase64 của Node (nbytes): bảng base64 chuẩn và base64url cùng lúc, byte khác ⇒ 255.
var bangBase64JS = func() (t [256]byte) {
	for i := range t {
		t[i] = 255
	}
	const chuan = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	for i := 0; i < len(chuan); i++ {
		t[chuan[i]] = byte(i)
	}
	t['-'], t['_'] = 62, 63
	return t
}()

// base64BufferJS là Buffer.from(s, "base64") của Node v24.15.0 với s là chuỗi JS (WTF-8). Kích thước đệm như
// fromStringFast (lib/buffer.js): s.length*4 khi < 4096, không thì base64ByteLength. Giải mã như
// nbytes::Base64Decode (bộ giải lỏng mà Node dùng khi simdutf từ chối chuỗi; với chuỗi simdutf nhận, hai bộ ra
// cùng byte): mỗi đơn vị UTF-16 bị cắt còn byte thấp (static_cast<uint8_t>), ký tự ngoài bảng bị bỏ qua, gặp
// '=' thì dừng. Kết quả cắt theo số byte thật sự ghi.
func base64BufferJS(s string) []byte {
	u := donViUTF16JS(s)
	n := len(u)
	if n == 0 {
		return []byte{}
	}
	dstlen := n * 4
	if dstlen >= 4096 {
		b := n
		if u[b-1] == '=' {
			b--
		}
		if b > 1 && u[b-1] == '=' {
			b--
		}
		dstlen = (b * 3) >> 2
	}
	return giaiBase64NodeJS(u, dstlen)
}

// giaiBase64NodeJS là nbytes::Base64Decode(dst, dstlen, src, srclen) (Base64DecodedSize, Base64DecodeFast,
// Base64DecodeGroupSlow), trả dst[:k].
func giaiBase64NodeJS(src []uint16, dstlen int) []byte {
	size := len(src)
	coThe := 0
	if size >= 2 {
		if src[size-1] == '=' {
			size--
			if src[size-1] == '=' {
				size--
			}
		}
		if size > 1 {
			coThe = size/4*3 + (size%4+1)/2
		}
	}
	dst := make([]byte, dstlen)
	maxK := min(dstlen, coThe) / 3 * 3
	maxI := len(src) / 4 * 4
	i, k := 0, 0
	for i < maxI && k < maxK {
		a, b, c, d := bangBase64JS[byte(src[i])], bangBase64JS[byte(src[i+1])], bangBase64JS[byte(src[i+2])], bangBase64JS[byte(src[i+3])]
		if (a|b|c|d)&0x80 != 0 {
			if !nhomBase64ChamJS(dst, src, &i, &k) {
				return dst[:k]
			}
			maxI = i + (len(src)-i)/4*4
			continue
		}
		dst[k] = a<<2 | b>>4
		dst[k+1] = b<<4 | c>>2
		dst[k+2] = c<<6 | d
		i += 4
		k += 3
	}
	if i < len(src) && k < dstlen {
		nhomBase64ChamJS(dst, src, &i, &k)
	}
	return dst[:k]
}

// nhomBase64ChamJS là Base64DecodeGroupSlow: đọc tối đa bốn ký tự hợp lệ (bỏ ký tự lạ, '=' hay hết chuỗi ⇒
// dừng hẳn), ghi tối đa ba byte; dstlen = len(dst). Trả false khi phải dừng giải mã.
func nhomBase64ChamJS(dst []byte, src []uint16, i, k *int) bool {
	var hi, lo byte
	doc := func() bool {
		for {
			c := byte(src[*i])
			lo = bangBase64JS[c]
			*i++
			if lo < 64 {
				return true
			}
			if c == '=' || *i >= len(src) {
				return false
			}
		}
	}
	tiep := func() bool { return *i < len(src) && *k < len(dst) }
	if !doc() || !tiep() {
		return false
	}
	hi = lo
	if !doc() {
		return false
	}
	dst[*k] = (hi&0x3F)<<2 | (lo&0x30)>>4
	*k++
	if !tiep() {
		return false
	}
	hi = lo
	if !doc() {
		return false
	}
	dst[*k] = (hi&0x0F)<<4 | (lo&0x3C)>>2
	*k++
	if !tiep() {
		return false
	}
	hi = lo
	if !doc() {
		return false
	}
	dst[*k] = (hi&0x03)<<6 | lo&0x3F
	*k++
	return tiep()
}

// jsonParseJS là JSON.parse(s) của V8 với s là chuỗi JS (WTF-8). jsbody.Parse nhận byte UTF-8, nên surrogate
// lẻ được viết lại: trong literal chuỗi JSON ⇒ escape gạch chéo ngược + u + 4 hex (JSON.parse ra đúng đơn vị
// đó); ngoài literal chuỗi, hay ngay sau gạch chéo ngược ⇒ SyntaxError như V8. Phần còn lại giữ nguyên byte.
func jsonParseJS(s string) (jsbody.Value, error) {
	if !strings.Contains(s, "\xed") {
		return jsbody.Parse([]byte(s))
	}
	const hex = "0123456789abcdef"
	b := make([]byte, 0, len(s)+8)
	trongChuoi, sauGach := false, false
	for i := 0; i < len(s); {
		if laSurrogateJS(s, i) {
			if !trongChuoi || sauGach {
				return jsbody.Undefined, errLyDoNem
			}
			u := 0xD000 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F)
			b = append(b, '\\', 'u', hex[u>>12], hex[u>>8&0xF], hex[u>>4&0xF], hex[u&0xF])
			i += 3
			continue
		}
		c := s[i]
		switch {
		case sauGach:
			sauGach = false
		case trongChuoi && c == '\\':
			sauGach = true
		case c == '"':
			trongChuoi = !trongChuoi
		}
		b = append(b, c)
		i++
	}
	return jsbody.Parse(b)
}
