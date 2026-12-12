package jsquery

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Schema thân request (spec SP2 §12.1 M5, §5.3 "DTO thân request"; A30,
// A49): ValidationPipe {whitelist, forbidNonWhitelisted, transform} của Nest
// (@nestjs/common 11.1.19 pipes/validation.pipe.js:60-80, :161-196;
// class-validator 0.14.4 ValidationExecutor.js:67-92) trên jsbody.Value — giá
// trị JSON.parse của body-parser, chuỗi dạng WTF-8. Corpus
// testdata/auth-dto.jsonl (scripts/probe/p-auth-dto.mjs, LoginDto và
// RegisterDto THẬT của dist) khoá từng byte msg.

var (
	// ErrEmailURI: isEmail của validator gọi encodeURI trên chuỗi có surrogate
	// lẻ ⇒ URIError không phải HttpException ⇒ Nest 500 (NB-046). Đè mọi lỗi
	// 400 đã ghi nhận (whitelist, field khác).
	ErrEmailURI = errors.New("jsquery: isEmail ném URIError (surrogate lẻ)")
	// ErrThanQuaSau: thân lồng từ DoSauToiDa tầng trở lên ⇒ 500 (ID-034, spec
	// §12.8 mục 1). Xét trước mọi lỗi khác.
	ErrThanQuaSau = errors.New("jsquery: thân lồng quá sâu")
)

// DoSauToiDa là T của spec §12.8 mục 1: ngưỡng lạnh nhỏ nhất mà app Nest
// offline ra 500 (RangeError của stripProtoKeys/class-transformer đệ quy) khi
// thân lồng sâu tới login/register, đo bằng `p-auth-offline.mjs --do-sau`
// (Task 2(a) lát 2b; dòng tomTat của testdata/do-sau-node.jsonl). Nest lạnh ra
// 400 ở T−1 với mọi hình đã đo; từ T trở lên ngưỡng của Nest phụ thuộc hình
// dạng và trạng thái JIT (dải không tất định), Go luôn 500.
const DoSauToiDa = 1272

// CheckThan là một decorator của class-validator trên một field thân kèm
// thông điệp của nó. Dựng bằng IsNotEmptyThan, IsStringThan…; CheckThan{}
// rỗng không dùng được. kiem trả error chỉ khi validator NÉM (isEmail ⇒
// ErrEmailURI).
type CheckThan struct {
	kiem func(jsbody.Value) (bool, error)
	msg  string
}

// IsNotEmptyThan: @IsNotEmpty — v !== "" && v !== null && v !== undefined
// (số, mảng, object, false đều qua).
func IsNotEmptyThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		switch v.Kieu() {
		case jsbody.KieuUndefined, jsbody.KieuNull:
			return false, nil
		case jsbody.KieuChuoi:
			return v.ChuoiWTF8() != "", nil
		}
		return true, nil
	}, msg}
}

// IsStringThan: @IsString — typeof v === 'string'.
func IsStringThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) { return v.Kieu() == jsbody.KieuChuoi, nil }, msg}
}

// IsEmailThan: @IsEmail({}) — chuỗi và isEmail(v, {}) (email.go). Chuỗi có
// surrogate lẻ ở vị trí làm encodeURI chạy ⇒ (false, ErrEmailURI).
func IsEmailThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() != jsbody.KieuChuoi {
			return false, nil
		}
		return isEmail(donViUTF16(v.ChuoiWTF8()))
	}, msg}
}

// MatchesThan: @Matches(regex) — chuỗi và dat(đơn vị UTF-16 của chuỗi). dat là
// bản Go của regex JS viết bằng phép so trên đơn vị (regex của DTO không có cờ
// u). Không phải chuỗi ⇒ false.
func MatchesThan(dat func(u []uint16) bool, msg string) CheckThan {
	if dat == nil {
		panic("jsquery: MatchesThan cần hàm khớp khác nil")
	}
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && dat(donViUTF16(v.ChuoiWTF8())), nil
	}, msg}
}

// MinLengthThan: @MinLength(n) — chuỗi và độ dài validator.isLength ≥ n (đếm
// trên đơn vị UTF-16 như DoDaiIsLength, surrogate lẻ là một đơn vị).
func MinLengthThan(n int, msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && doDaiIsLengthUTF16(donViUTF16(v.ChuoiWTF8())) >= n, nil
	}, msg}
}

// MaxLengthThan: @MaxLength(n) — chuỗi và độ dài validator.isLength ≤ n (đơn
// vị UTF-16 như MinLengthThan). Không phải chuỗi ⇒ false.
func MaxLengthThan(n int, msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && doDaiIsLengthUTF16(donViUTF16(v.ChuoiWTF8())) <= n, nil
	}, msg}
}

// IsIntThan: @IsInt — typeof v === 'number' && Number.isInteger(v): hữu hạn
// và không phần lẻ (-0 qua; 2147483648 qua — tràn int4 là việc của PG).
func IsIntThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() != jsbody.KieuSo {
			return false, nil
		}
		x := v.So()
		return !math.IsInf(x, 0) && !math.IsNaN(x) && math.Trunc(x) == x, nil
	}, msg}
}

// IsBooleanThan: @IsBoolean — v === true || v === false.
func IsBooleanThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) { return v.Kieu() == jsbody.KieuBool, nil }, msg}
}

// IsArrayThan: @IsArray — Array.isArray(v).
func IsArrayThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) { return v.Kieu() == jsbody.KieuMang, nil }, msg}
}

// EachIsStringThan: @IsString({ each: true }) — mảng ⇒ mọi phần tử là chuỗi;
// KHÔNG phải mảng ⇒ kiểm chính giá trị (class-validator ValidationExecutor:
// each chỉ áp khi Array.isArray/Set/Map), nên "u1" qua (lỗi của nó thuộc
// @IsArray).
func EachIsStringThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() != jsbody.KieuMang {
			return v.Kieu() == jsbody.KieuChuoi, nil
		}
		for _, p := range v.Mang() {
			if p.Kieu() != jsbody.KieuChuoi {
				return false, nil
			}
		}
		return true, nil
	}, msg}
}

// IsInSoThan: @IsIn([số…]) — vals.some(x => x === v): chỉ số (chuỗi "1"
// trượt); -0 === 0.
func IsInSoThan(msg string, vals ...float64) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuSo && slices.Contains(vals, v.So()), nil
	}, msg}
}

// MinThan: @Min(n) — typeof v === 'number' && v >= n ("5" không qua).
func MinThan(n float64, msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) { return v.Kieu() == jsbody.KieuSo && v.So() >= n, nil }, msg}
}

// MaxThan: @Max(n) — typeof v === 'number' && v <= n.
func MaxThan(n float64, msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) { return v.Kieu() == jsbody.KieuSo && v.So() <= n, nil }, msg}
}

// FieldThan là một property của DTO thân.
type FieldThan struct {
	Name string
	// Optional: @IsOptional — giá trị undefined hay null ⇒ bỏ qua MỌI check
	// của field (class-validator ValidationExecutor: conditionalValidations
	// của IsOptional là value !== null && value !== undefined).
	Optional bool
	// Checks theo thứ tự BÁO LỖI: decorator viết DƯỚI đứng trước (TS áp
	// decorator từ dưới lên). Ít nhất một.
	Checks []CheckThan
	// BienDoi là @Transform của class-transformer (vd @SanitizePlain): chạy
	// TRƯỚC mọi check (plainToInstance rồi mới validate) và giá trị đã biến
	// đổi là giá trị Than trả ra. Chỉ áp khi key có mặt (class-transformer
	// không gọi Transform cho key vắng). nil ⇒ giữ nguyên.
	BienDoi func(jsbody.Value) jsbody.Value
}

// SchemaThan là một DTO thân: field theo thứ tự class-validator chạy (thứ tự
// khai báo của lớp).
type SchemaThan struct{ Fields []FieldThan }

// Than là các field của thân ĐÃ qua kiểm, giá trị nguyên như JSON.parse cho
// (transform: true không ép kiểu field không có @Type).
type Than struct{ m map[string]jsbody.Value }

// Lay trả giá trị field; field vắng (hay Than{}) ⇒ jsbody.Undefined.
func (t Than) Lay(name string) jsbody.Value { return t.m[name] }

// loiThan là lỗi 400 của ValidationPipe trên thân: msg là message[0] mà
// HttpExceptionFilter đưa vào envelope, có thể là WTF-8 (key có surrogate lẻ
// trong lỗi whitelist) ⇒ httpx.WriteErr ghi như JSON.stringify (M4). Cùng mẫu
// với loiQuery.
type loiThan struct{ msg string }

func (e loiThan) Error() string        { return e.msg }
func (e loiThan) Is(target error) bool { return target == httpx.ErrBadRequest }
func (e loiThan) UserMessage() string  { return e.msg }

// Validate chạy như ValidationPipe toàn cục của Nest trên thân v (spec §12.1
// M5 bước 1–7):
//  1. Undefined hay null ⇒ {} (toEmptyIfNil); vô hướng khác cũng không có key
//     nào và mọi field là undefined (entity = {constructor: metatype});
//  2. DoSau(v) ≥ DoSauToiDa ⇒ ErrThanQuaSau, trước mọi lỗi khác (ID-034);
//  3. key: object ⇒ v.Keys() (thứ tự Object.keys), mảng ⇒ "0"…"n−1" và mọi
//     field là undefined;
//  4. bỏ im lặng 13 key keyBoQua (stripProtoKeys xoá __proto__, prototype,
//     constructor truthy; class-transformer bỏ key mà instance có dạng hàm);
//  5. ghi nhận lỗi whitelist `property <key> should not exist` của key lạ ĐẦU
//     TIÊN, chưa trả;
//  6. chạy mọi field theo thứ tự, mọi check của field (không
//     stopAtFirstError), ghi nhận lỗi field đầu tiên; check NÉM (IsEmailThan ⇒
//     ErrEmailURI) ⇒ trả ngay lỗi đó, đè mọi lỗi đã ghi nhận;
//  7. có lỗi whitelist ⇒ lỗi đó; không thì lỗi field đầu; không lỗi ⇒ Than.
//
// Lỗi 400 thoả errors.Is(err, httpx.ErrBadRequest) và httpx.UserMessager
// (UserMessage() = msg[0]); ErrEmailURI, ErrThanQuaSau không phải sentinel nào
// nên httpx.StatusFor ra 500 `Internal server error`.
//
// Field không có CheckThan nào hay có CheckThan rỗng là schema sai ⇒ panic.
func (s SchemaThan) Validate(v jsbody.Value) (Than, error) {
	for _, f := range s.Fields {
		if len(f.Checks) == 0 || slices.ContainsFunc(f.Checks, func(c CheckThan) bool { return c.kiem == nil }) {
			panic(fmt.Sprintf("jsquery: schema thân sai: field %q không có CheckThan hoặc có CheckThan rỗng", f.Name))
		}
	}
	if DoSau(v) >= DoSauToiDa {
		return Than{}, ErrThanQuaSau
	}
	laField := func(k string) bool {
		return slices.ContainsFunc(s.Fields, func(f FieldThan) bool { return f.Name == k })
	}
	loiWhitelist, coLoiWhitelist := "", false
	switch v.Kieu() {
	case jsbody.KieuObject:
		for _, k := range v.Keys() {
			if !keyBoQua[k] && !laField(k) {
				loiWhitelist, coLoiWhitelist = "property "+k+" should not exist", true
				break
			}
		}
	case jsbody.KieuMang:
		for i := range len(v.Mang()) {
			if k := strconv.Itoa(i); !keyBoQua[k] && !laField(k) {
				loiWhitelist, coLoiWhitelist = "property "+k+" should not exist", true
				break
			}
		}
	}
	m := make(map[string]jsbody.Value, len(s.Fields))
	loiField, coLoiField := "", false
	for _, f := range s.Fields {
		var gt jsbody.Value // undefined: field vắng, thân là mảng hay vô hướng
		if v.Kieu() == jsbody.KieuObject {
			var co bool
			if gt, co = v.Lay(f.Name); co && f.BienDoi != nil {
				gt = f.BienDoi(gt)
			}
		}
		boQua := f.Optional && (gt.Kieu() == jsbody.KieuUndefined || gt.Kieu() == jsbody.KieuNull)
		for _, c := range f.Checks {
			if boQua {
				break
			}
			dat, err := c.kiem(gt)
			if err != nil {
				return Than{}, err
			}
			if !dat && !coLoiField {
				loiField, coLoiField = c.msg, true
			}
		}
		m[f.Name] = gt
	}
	if coLoiWhitelist {
		return Than{}, loiThan{loiWhitelist}
	}
	if coLoiField {
		return Than{}, loiThan{loiField}
	}
	return Than{m: m}, nil
}

// keyStripProto là ba key mà stripProtoKeys của ValidationPipe xoá khỏi MỌI
// object (kể cả object lồng, object trong mảng) TRƯỚC khi đệ quy vào giá trị
// (validation.pipe.js:186-196): `delete value.__proto__`, `delete
// value.prototype`, và `constructor` khi giá trị truthy. constructor falsy
// (0, -0, "", false, null) ở lại nhưng là vô hướng, không thêm tầng — nên bỏ
// cả ba key khi đo độ sâu là đúng như Nest.
var keyStripProto = map[string]bool{"__proto__": true, "prototype": true, "constructor": true}

// DoSau là số tầng mảng/object lớn nhất của v, tính cả gốc (vô hướng hay
// Undefined ⇒ 0; {} và [] ⇒ 1), theo đúng phần cây mà Nest đệ quy vào: cây
// con dưới keyStripProto ở mọi tầng object bị BỎ (Nest không bao giờ đi vào
// nên không RangeError — hợp đồng 2b §3 mục 9; corpus nhóm sau: ca proto,
// prototype, constructor-mang, constructor-object). Cây con dưới các key khác
// của keyBoQua (toString…) vẫn tính: stripProtoKeys vẫn đệ quy vào đó.
//
// LẶP với ngăn xếp tường minh, không đệ quy: thân ≤ 100 kB nên độ sâu ≤ 51 200.
// Chỉ object và mảng được đẩy vào ngăn xếp. Giá trị của object đọc bằng
// jsbody.Value.CacCap (O(n)), không Keys + Lay (O(n²): object ~11 900 key của
// thân 100 kB mất ~120 ms).
func DoSau(v jsbody.Value) int {
	type muc struct {
		v    jsbody.Value
		tang int
	}
	sau := 0
	nganXep := []muc{{v, 1}}
	for len(nganXep) > 0 {
		m := nganXep[len(nganXep)-1]
		nganXep = nganXep[:len(nganXep)-1]
		switch m.v.Kieu() {
		case jsbody.KieuMang:
			sau = max(sau, m.tang)
			for _, con := range m.v.Mang() {
				if k := con.Kieu(); k == jsbody.KieuMang || k == jsbody.KieuObject {
					nganXep = append(nganXep, muc{con, m.tang + 1})
				}
			}
		case jsbody.KieuObject:
			sau = max(sau, m.tang)
			for key, con := range m.v.CacCap() {
				if keyStripProto[key] {
					continue
				}
				if k := con.Kieu(); k == jsbody.KieuMang || k == jsbody.KieuObject {
					nganXep = append(nganXep, muc{con, m.tang + 1})
				}
			}
		}
	}
	return sau
}
