package jsquery

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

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

// msgTheoGiaTri: kiem trả lỗi này khi check trượt với thông điệp phụ thuộc giá
// trị (vd @Length) — không phải lỗi ném, chỉ thay msg tĩnh.
type msgTheoGiaTri string

func (m msgTheoGiaTri) Error() string { return string(m) }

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

// IsNumberThan: @IsNumber() — typeof v === 'number', không NaN, không ±Inf
// (allowNaN/allowInfinity mặc định false; 1e400 của JSON.parse là Infinity).
func IsNumberThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() != jsbody.KieuSo {
			return false, nil
		}
		x := v.So()
		return !math.IsInf(x, 0) && !math.IsNaN(x), nil
	}, msg}
}

// IsObjectThan: @IsObject() — v != null, typeof 'object' hay 'function' và
// không phải mảng (class-validator isObject).
func IsObjectThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuObject || v.Kieu() == jsbody.KieuHam, nil
	}, msg}
}

// EachIsNotEmptyThan: @IsNotEmpty({ each: true }) — mảng ⇒ mọi phần tử khác
// "", null; không phải mảng ⇒ kiểm chính giá trị (như EachIsStringThan).
func EachIsNotEmptyThan(msg string) CheckThan {
	khongRong := IsNotEmptyThan(msg).kiem
	return CheckThan{func(v jsbody.Value) (bool, error) {
		if v.Kieu() != jsbody.KieuMang {
			return khongRong(v)
		}
		for _, p := range v.Mang() {
			if ok, _ := khongRong(p); !ok {
				return false, nil
			}
		}
		return true, nil
	}, msg}
}

// IsUUIDAllThan: @IsUUID('all') — chuỗi khớp reUUIDAll (như IsUUIDAll của
// query).
func IsUUIDAllThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && reUUIDAll.MatchString(v.ChuoiWTF8()), nil
	}, msg}
}

// IsNumberStringThan: @IsNumberString() — chuỗi và validator.isNumeric(v)
// không tuỳ chọn: /^[+-]?([0-9]*[.])?[0-9]+$/ ("+1", ".5", "-0", "001" qua;
// "1.", "1e3", " 1" trượt).
func IsNumberStringThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && laChuoiSo(v.ChuoiWTF8()), nil
	}, msg}
}

func laChuoiSo(s string) bool {
	if s != "" && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	cham := strings.IndexByte(s, '.')
	nguyen, le := "", s
	if cham >= 0 {
		nguyen, le = s[:cham], s[cham+1:]
	}
	return toanSo(nguyen, true) && toanSo(le, false)
}

func toanSo(s string, choRong bool) bool {
	if s == "" {
		return choRong
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// IsDateStringThan: @IsDateString() — chuỗi và validator.isISO8601(v) không
// strict (LaISO8601, iso8601.go).
func IsDateStringThan(msg string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && LaISO8601(donViUTF16(v.ChuoiWTF8())), nil
	}, msg}
}

// IsEnumThan: @IsEnum(enumChuoi) — giá trị === một trong vals (enum Prisma
// chỉ có giá trị chuỗi).
func IsEnumThan(msg string, vals ...string) CheckThan {
	return CheckThan{func(v jsbody.Value) (bool, error) {
		return v.Kieu() == jsbody.KieuChuoi && slices.Contains(vals, v.ChuoiWTF8()), nil
	}, msg}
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
	// Nested là @ValidateNested({ each: true }) + @Type(() => Lop): sau các
	// check, mảng ⇒ mỗi phần tử (đệ quy với mảng lồng) là một Lop; object ⇒
	// chính nó là một Lop; vô hướng khác undefined ⇒ lỗi `each value in
	// nested property <Name> must be either object or array`
	// (class-validator ValidationExecutor.nestedValidations). nil ⇒ không lồng.
	Nested *SchemaThan
	// NestedDon: @ValidateNested() không each. class-validator vẫn nhận mảng,
	// chỉ thông điệp bỏ tiền tố "each value in".
	NestedDon bool
}

// SchemaThan là một DTO thân: field theo thứ tự class-validator chạy (thứ tự
// khai báo của lớp).
type SchemaThan struct{ Fields []FieldThan }

// Than là các field của thân ĐÃ qua kiểm, giá trị như instance mà
// plainToInstance dựng (transform: true không ép kiểu field không có @Type):
// key keyBoQua bị bỏ ở MỌI tầng object, field Nested là instance của lớp lồng.
type Than struct {
	m      map[string]jsbody.Value
	laMang bool
}

// Lay trả giá trị field; field vắng (hay Than{}) ⇒ jsbody.Undefined.
func (t Than) Lay(name string) jsbody.Value { return t.m[name] }

// LaMang: thân gốc là mảng (chỉ `[]` qua được whitelist). ValidationPipe khi
// đó trả MẢNG instance (plainToInstance của mảng) cho controller — service
// đưa mảng ấy vào Prisma `data` ⇒ PrismaClientValidationError (500, lát 3e).
func (t Than) LaMang() bool { return t.laMang }

// loiThan là lỗi 400 của ValidationPipe trên thân: msg là message[0] mà
// HttpExceptionFilter đưa vào envelope, có thể là WTF-8 (key có surrogate lẻ
// trong lỗi whitelist) ⇒ httpx.WriteErr ghi như JSON.stringify (M4). Cùng mẫu
// với loiQuery.
type loiThan struct {
	msg   string
	tatCa []string // mọi thông điệp đã làm phẳng (thân lỗi: errors); msg = tatCa[0]
}

func (e loiThan) Error() string         { return e.msg }
func (e loiThan) Is(target error) bool  { return target == httpx.ErrBadRequest }
func (e loiThan) UserMessage() string   { return e.msg }
func (e loiThan) DanhSachLoi() []string { return e.tatCa }

// Validate chạy như ValidationPipe toàn cục của Nest trên thân v (spec §12.1
// M5 bước 1–7; lồng: lát 3e):
//  1. Undefined hay null ⇒ {} (toEmptyIfNil); vô hướng khác cũng không có key
//     nào và mọi field là undefined (entity = {constructor: metatype});
//  2. DoSau(v) ≥ DoSauToiDa ⇒ ErrThanQuaSau, trước mọi lỗi khác (ID-034);
//  3. dựng cây ValidationError như class-validator execute: trước hết một nút
//     whitelist `property <key> should not exist` cho MỖI key lạ (object ⇒
//     v.Keys(), mảng ⇒ "0"…"n−1"; bỏ im lặng 13 key keyBoQua), rồi một nút
//     cho mỗi field theo thứ tự: constraint là mọi check trượt (không
//     stopAtFirstError), con là lỗi lồng (Nested); check NÉM (IsEmailThan ⇒
//     ErrEmailURI) ⇒ trả ngay lỗi đó;
//  4. bỏ nút rỗng, làm phẳng như ValidationPipe.flattenValidationErrors (nút
//     có con chỉ đóng góp thông điệp của con, tiền tố là đường dẫn cha) và lấy
//     thông điệp đầu.
//
// Lỗi 400 thoả errors.Is(err, httpx.ErrBadRequest) và httpx.UserMessager
// (UserMessage() = msg[0]); ErrEmailURI, ErrThanQuaSau không phải sentinel nào
// nên httpx.StatusFor ra 500 `Internal server error`.
//
// Field không có CheckThan nào (mà cũng không Nested) hay có CheckThan rỗng là
// schema sai ⇒ panic.
func (s SchemaThan) Validate(v jsbody.Value) (Than, error) {
	s.kiemSchema()
	if DoSau(v) >= DoSauToiDa {
		return Than{}, ErrThanQuaSau
	}
	m := make(map[string]jsbody.Value, len(s.Fields))
	loi, err := s.chay(v, m, false)
	if err != nil {
		return Than{}, err
	}
	if tatCa := phangTatCa(loi); len(tatCa) > 0 {
		return Than{}, loiThan{msg: tatCa[0], tatCa: tatCa}
	}
	switch v.Kieu() {
	case jsbody.KieuChuoi, jsbody.KieuSo, jsbody.KieuBool, jsbody.KieuMang:
		// @nestjs/common 11.2 (validation.pipe.js:121-134): vô hướng hay mảng
		// không bao giờ là instance của lớp — validate trên vật thế chỗ không
		// có field nào đã qua (không field bắt buộc) ⇒ vẫn 400 khi lớp có
		// luật (hasValidationRules).
		if len(s.Fields) > 0 {
			return Than{}, loiThan{msg: MsgCanObject, tatCa: []string{MsgCanObject}}
		}
	}
	return Than{m: m, laMang: v.Kieu() == jsbody.KieuMang}, nil
}

func (s SchemaThan) kiemSchema() {
	for _, f := range s.Fields {
		if len(f.Checks) == 0 && f.Nested == nil || slices.ContainsFunc(f.Checks, func(c CheckThan) bool { return c.kiem == nil }) {
			panic(fmt.Sprintf("jsquery: schema thân sai: field %q không có CheckThan hoặc có CheckThan rỗng", f.Name))
		}
		if f.Nested != nil {
			f.Nested.kiemSchema()
		}
	}
}

// nutLoi là một ValidationError của class-validator: prop là property (chỉ số
// mảng dạng chuỗi), msgs là constraints theo thứ tự, con là children.
type nutLoi struct {
	prop string
	msgs []string
	con  []*nutLoi
}

// chay là ValidationExecutor.execute trên một object (hay thân gốc) theo
// schema s: trả các nút lỗi theo thứ tự và ghi giá trị instance vào m (nếu m
// khác nil). daInstance: v đã là instance (phần tử lồng đã qua
// SchemaThan.instance) ⇒ không biến đổi lại.
func (s SchemaThan) chay(v jsbody.Value, m map[string]jsbody.Value, daInstance bool) ([]*nutLoi, error) {
	laField := func(k string) bool {
		return slices.ContainsFunc(s.Fields, func(f FieldThan) bool { return f.Name == k })
	}
	var loi []*nutLoi
	switch v.Kieu() {
	case jsbody.KieuObject:
		for _, k := range v.Keys() {
			if !keyBoQua[k] && !laField(k) {
				loi = append(loi, &nutLoi{prop: k, msgs: []string{"property " + k + " should not exist"}})
			}
		}
	case jsbody.KieuMang:
		for i := range len(v.Mang()) {
			if k := strconv.Itoa(i); !keyBoQua[k] && !laField(k) {
				loi = append(loi, &nutLoi{prop: k, msgs: []string{"property " + k + " should not exist"}})
			}
		}
	}
	for _, f := range s.Fields {
		var gt jsbody.Value // undefined: field vắng, thân vô hướng
		if v.Kieu() == jsbody.KieuMang {
			gt = thuocTinhMang(v, f.Name)
		}
		if v.Kieu() == jsbody.KieuObject {
			var co bool
			if gt, co = v.Lay(f.Name); co && !daInstance {
				if f.BienDoi != nil {
					gt = f.BienDoi(gt)
				}
				gt = f.instance(gt)
			}
		}
		if m != nil {
			m[f.Name] = gt
		}
		if f.Optional && (gt.Kieu() == jsbody.KieuUndefined || gt.Kieu() == jsbody.KieuNull) {
			continue
		}
		nut := &nutLoi{prop: f.Name}
		for _, c := range f.Checks {
			dat, err := c.kiem(gt)
			msg := c.msg
			if m, ok := err.(msgTheoGiaTri); ok {
				dat, err, msg = false, nil, string(m)
			}
			if err != nil {
				return nil, err
			}
			if !dat {
				nut.msgs = append(nut.msgs, msg)
			}
		}
		if f.Nested != nil {
			if err := f.longNhau(gt, nut); err != nil {
				return nil, err
			}
		}
		loi = append(loi, nut)
	}
	return loi, nil
}

// longNhau là nestedValidations: undefined ⇒ không gì; mảng ⇒ một nút con mỗi
// chỉ số (đệ quy, cùng metadata); object ⇒ con là execute(Nested); khác ⇒
// thêm constraint nestedValidation vào chính nút.
func (f FieldThan) longNhau(gt jsbody.Value, nut *nutLoi) error {
	switch gt.Kieu() {
	case jsbody.KieuUndefined:
		return nil
	case jsbody.KieuMang:
		for i, p := range gt.Mang() {
			con := &nutLoi{prop: strconv.Itoa(i)}
			if err := f.longNhau(p, con); err != nil {
				return err
			}
			nut.con = append(nut.con, con)
		}
		return nil
	case jsbody.KieuObject:
		con, err := f.Nested.chay(gt, nil, true)
		if err != nil {
			return err
		}
		nut.con = append(nut.con, con...)
		return nil
	}
	msg := "nested property " + f.Name + " must be either object or array"
	if !f.NestedDon {
		msg = "each value in " + msg
	}
	nut.msgs = append(nut.msgs, msg)
	return nil
}

// instance là giá trị field sau plainToInstance: Nested ⇒ object thành
// instance của lớp lồng (mảng đệ quy), còn lại ⇒ lamSach.
func (f FieldThan) instance(gt jsbody.Value) jsbody.Value {
	if f.Nested == nil {
		return lamSach(gt)
	}
	return f.Nested.instance(gt)
}

// instance dựng instance của lớp s từ gt: object ⇒ các field khai báo theo
// thứ tự khai báo (class field của TS định nghĩa sẵn mọi property, nên
// JSON.stringify ra đúng thứ tự đó; field vắng là undefined) rồi key lạ theo
// thứ tự gốc; mảng ⇒ từng phần tử; vô hướng ⇒ giữ nguyên.
func (s SchemaThan) instance(gt jsbody.Value) jsbody.Value {
	switch gt.Kieu() {
	case jsbody.KieuMang:
		ps := gt.Mang()
		for i, p := range ps {
			ps[i] = s.instance(p)
		}
		return jsbody.TaoMang(ps)
	case jsbody.KieuObject:
		var keys []string
		var vals []jsbody.Value
		for _, f := range s.Fields {
			con, co := gt.Lay(f.Name)
			if co {
				if f.BienDoi != nil {
					con = f.BienDoi(con)
				}
				con = f.instance(con)
			}
			keys, vals = append(keys, f.Name), append(vals, con)
		}
		for k, con := range gt.CacCap() {
			if keyBoQua[k] || slices.ContainsFunc(s.Fields, func(f FieldThan) bool { return f.Name == k }) {
				continue
			}
			keys, vals = append(keys, k), append(vals, lamSach(con))
		}
		return jsbody.TaoObject(keys, vals)
	}
	return gt
}

// lamSach bỏ key keyBoQua ở mọi tầng object (stripProtoKeys xoá __proto__,
// prototype, constructor truthy; class-transformer bỏ key trùng tên hàm của
// Object.prototype khi dựng object mới).
func lamSach(gt jsbody.Value) jsbody.Value {
	switch gt.Kieu() {
	case jsbody.KieuMang:
		ps := gt.Mang()
		for i, p := range ps {
			ps[i] = lamSach(p)
		}
		return jsbody.TaoMang(ps)
	case jsbody.KieuObject:
		var keys []string
		var vals []jsbody.Value
		for k, con := range gt.CacCap() {
			if !keyBoQua[k] {
				keys, vals = append(keys, k), append(vals, lamSach(con))
			}
		}
		return jsbody.TaoObject(keys, vals)
	}
	return gt
}

// thongDiepDau làm phẳng cây như ValidationPipe.flattenValidationErrors của
// Nest (sau stripEmptyErrors của class-validator) và trả thông điệp đầu.
func thongDiepDau(loi []*nutLoi) (string, bool) {
	for _, n := range loi {
		n.boRong()
	}
	for _, n := range loi {
		if len(n.con) == 0 {
			if len(n.msgs) > 0 {
				return n.msgs[0], true
			}
			continue
		}
		if msg, co := phangCon(n, ""); co {
			return msg, true
		}
	}
	return "", false
}

// phangTatCa là ValidationPipe.flattenValidationErrors (@nestjs/common
// 11.2.10 pipes/validation.pipe.js): bỏ nút rỗng; nút không con đóng góp mọi
// constraint của nó; nút có con chỉ đóng góp phần làm phẳng của con
// (mapChildrenToValidationErrors — constraint của chính nút bị bỏ), mỗi con:
// cháu (đệ quy) trước, rồi constraint của con với tiền tố đường dẫn. Thứ tự
// là message mảng của BadRequestException (thân lỗi: errors).
func phangTatCa(loi []*nutLoi) []string {
	for _, n := range loi {
		n.boRong()
	}
	ngan := nganSachLoi{conLai: DoDaiLoiToiDa}
	loi = ngan.cat(loi, 0)
	var ra []string
	for _, n := range loi {
		if len(n.con) == 0 {
			ra = append(ra, n.msgs...)
			continue
		}
		ra = phangConTatCa(n, "", ra)
	}
	if ngan.vuot {
		ra = append(ra, MsgLoiBiBot)
	}
	return ra
}

// MsgCanObject là constraint isObject mà ValidationPipe ném cho thân vô
// hướng hay mảng (@nestjs/common 11.2.10).
const MsgCanObject = "Validation failed (object is expected)"

// DoDaiLoiToiDa là DEFAULT_MAX_ERROR_MESSAGES_LENGTH của ValidationPipe
// (@nestjs/common 11.2.10, pipes/validation-errors.constants.js); main.ts
// không đặt maxErrorMessagesLength.
const DoDaiLoiToiDa = 1_000_000

// MsgLoiBiBot là OMITTED_ERRORS_MESSAGE, thông điệp cuối khi vượt ngân sách.
const MsgLoiBiBot = "Further validation errors were omitted"

// nganSachLoi là budget của limitValidationErrors.
type nganSachLoi struct {
	conLai int
	vuot   bool
}

// cat là limitValidationErrors: duyệt theo thứ tự, mỗi constraint trừ (độ dài
// đường dẫn + 1 cho mỗi tầng + độ dài thông điệp, đơn vị UTF-16); gặp nút khi
// ngân sách ≤ 0 ⇒ dừng mọi nút còn lại (kể cả ở tầng cha) và đánh dấu vượt.
func (b *nganSachLoi) cat(loi []*nutLoi, dauCha int) []*nutLoi {
	for i, n := range loi {
		if b.conLai <= 0 {
			b.vuot = true
			return loi[:i]
		}
		dau := dauCha + len(donViUTF16(n.prop)) + 1
		for _, m := range n.msgs {
			b.conLai -= dau + len(donViUTF16(m))
		}
		if len(n.con) > 0 {
			n.con = b.cat(n.con, dau)
		}
	}
	return loi
}

func phangConTatCa(n *nutLoi, cha string, ra []string) []string {
	duong := n.prop
	if cha != "" {
		duong = cha + "." + n.prop
	}
	for _, c := range n.con {
		if len(c.con) > 0 {
			ra = phangConTatCa(c, duong, ra)
		}
		for _, m := range c.msgs {
			ra = append(ra, duong+"."+m)
		}
	}
	return ra
}

// boRong là stripEmptyErrors: bỏ con không có constraint lẫn con (đệ quy).
func (n *nutLoi) boRong() {
	con := n.con[:0]
	for _, c := range n.con {
		c.boRong()
		if len(c.msgs) > 0 || len(c.con) > 0 {
			con = append(con, c)
		}
	}
	n.con = con
}

// phangCon là mapChildrenToValidationErrors với n có con: với mỗi con, con
// của nó (đệ quy) trước, rồi constraint của chính nó với tiền tố đường dẫn
// của n. Trả thông điệp đầu.
func phangCon(n *nutLoi, cha string) (string, bool) {
	duong := n.prop
	if cha != "" {
		duong = cha + "." + n.prop
	}
	for _, c := range n.con {
		if len(c.con) > 0 {
			if msg, co := phangCon(c, duong); co {
				return msg, true
			}
		}
		if len(c.msgs) > 0 {
			return duong + "." + c.msgs[0], true
		}
	}
	return "", false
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

// thuocTinhMang là arr[name] khi class-validator đọc field trên thân là mảng
// (plainToInstance của mảng là mảng, không phải instance của lớp): `length`
// là số phần tử, tên của Array.prototype/Object.prototype (Node 24) là hàm,
// tên khác (kể cả chỉ số: phần tử đã bị whitelist báo) là undefined. Đo trên
// ValidationPipe thật: `[]` với CreateAttributeDto (field values) của Nest.
func thuocTinhMang(v jsbody.Value, name string) jsbody.Value {
	if name == "length" {
		return jsbody.So(float64(len(v.Mang())))
	}
	if hamPrototypeMang[name] {
		return jsbody.Ham()
	}
	return jsbody.Undefined
}

// hamPrototypeMang: tên hàm trên chuỗi prototype của một mảng ở Node 24
// (Object.getOwnPropertyNames của Array.prototype rồi Object.prototype), trừ
// length và __proto__ (accessor trả Array.prototype — không DTO nào dùng).
var hamPrototypeMang = map[string]bool{
	"__defineGetter__": true, "__defineSetter__": true, "__lookupGetter__": true, "__lookupSetter__": true,
	"at": true, "concat": true, "constructor": true, "copyWithin": true, "entries": true, "every": true,
	"fill": true, "filter": true, "find": true, "findIndex": true, "findLast": true, "findLastIndex": true,
	"flat": true, "flatMap": true, "forEach": true, "hasOwnProperty": true, "includes": true, "indexOf": true,
	"isPrototypeOf": true, "join": true, "keys": true, "lastIndexOf": true, "map": true, "pop": true,
	"propertyIsEnumerable": true, "push": true, "reduce": true, "reduceRight": true, "reverse": true,
	"shift": true, "slice": true, "some": true, "sort": true, "splice": true, "toLocaleString": true,
	"toReversed": true, "toSorted": true, "toSpliced": true, "toString": true, "unshift": true,
	"valueOf": true, "values": true, "with": true,
}
