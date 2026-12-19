package jsquery

import (
	"fmt"
	"math"
	"regexp"
	"slices"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Conv là @Type(() => …) của field: class-transformer ép chuỗi trước khi kiểm.
// Không có enableImplicitConversion, nên field không @Type giữ nguyên chuỗi.
type Conv int

const (
	ConvNone   Conv = iota // không @Type: giữ chuỗi
	ConvNumber             // @Type(() => Number): Number(chuỗi), xem ToNumber
	// ConvToBoolean là @ToBoolean() của Nest (common/decorators/
	// to-boolean.decorator.ts, commit d6e4a86, thay @Type(() => Boolean) từ
	// Nest 475ac71): chuỗi qua trim + hạ chữ, "true"/"1" ⇒ true,
	// "false"/"0" ⇒ false; chuỗi khác (kể cả "") giữ nguyên là chuỗi để
	// @IsBoolean báo lỗi. Mảng (key lặp) giữ nguyên là mảng. Xem ToBooleanDTO.
	ConvToBoolean
)

// kieu là typeof của giá trị sau ép kiểu.
type kieu uint8

const (
	kieuVang kieu = iota // undefined của JS: field vắng, hay chuỗi rỗng qua EmptyToUndefined
	kieuChuoi
	kieuSo
	kieuBool
	kieuMang // key lặp: class-transformer ép TỪNG phần tử, kết quả vẫn là mảng
)

type giaTri struct {
	kieu  kieu
	chuoi string
	so    float64
	bool  bool
}

// Check là một decorator ràng buộc của class-validator kèm thông điệp của nó.
// Dựng bằng IsInt, Min, Max…; Check{} rỗng không dùng được.
type Check struct {
	dat func(giaTri) bool
	msg string
}

// Field là một property của DTO query.
type Field struct {
	Name string
	Conv Conv
	// BatBuoc: field KHÔNG có @IsOptional (spec §13.2 "jsquery"; `q` của hai
	// DTO search). Vắng thì class-validator vẫn chạy mọi check trên
	// undefined; mọi Check đều trượt với undefined, nên lỗi là check ĐẦU.
	// Mặc định false: field có @IsOptional, vắng thì bỏ qua mọi check.
	BatBuoc bool
	// EmptyToUndefined là @Transform(({value}) => value === '' ? undefined :
	// value): áp SAU @Type, nên chỉ chuỗi rỗng (ConvNone) thành vắng.
	EmptyToUndefined bool
	// Checks theo thứ tự BÁO LỖI: decorator viết DƯỚI báo trước (TS áp
	// decorator từ dưới lên); bỏ @Type, @IsOptional, @Transform. Ít nhất một.
	Checks []Check
}

// Schema là một DTO query: field của lớp con TRƯỚC, field kế thừa SAU
// (MetadataStorage của class-validator), mỗi nhóm theo thứ tự khai báo.
type Schema struct{ Fields []Field }

// keyBoQua: 13 key bị bỏ IM LẶNG thay vì lỗi whitelist (KS1c §2, §3):
// stripProtoKeys của ValidationPipe xoá __proto__, prototype, constructor;
// class-transformer bỏ key mà instance DTO đã có dạng hàm, tức mọi tên hàm
// của Object.prototype (kể cả constructor=, giá trị rỗng mà stripProtoKeys giữ).
var keyBoQua = map[string]bool{
	"__proto__": true, "prototype": true, "constructor": true,
	"toString": true, "valueOf": true, "hasOwnProperty": true, "isPrototypeOf": true,
	"propertyIsEnumerable": true, "toLocaleString": true,
	"__defineGetter__": true, "__defineSetter__": true, "__lookupGetter__": true, "__lookupSetter__": true,
}

// loiQuery là lỗi 400 của ValidationPipe; msg là message[0] mà
// HttpExceptionFilter đưa vào envelope. Cùng mẫu với validationErr của httpx:
// Is quyết định status, UserMessage quyết định msg.
type loiQuery struct {
	msg   string
	tatCa []string // mọi thông điệp (thân lỗi: errors); msg = tatCa[0]
}

func (e loiQuery) Error() string         { return e.msg }
func (e loiQuery) Is(target error) bool  { return target == httpx.ErrBadRequest }
func (e loiQuery) UserMessage() string   { return e.msg }
func (e loiQuery) DanhSachLoi() []string { return e.tatCa }

// Validate chạy như ValidationPipe toàn cục của Nest {whitelist,
// forbidNonWhitelisted, transform} (không stopAtFirstError), gom MỌI lỗi theo
// thứ tự (thân lỗi: errors; msg là lỗi đầu):
//  1. key không thuộc schema và không thuộc keyBoQua ⇒ `property <key> should
//     not exist`, theo thứ tự Object.keys (q.Entries());
//  2. từng field theo thứ tự của Schema: ép theo Conv; EmptyToUndefined gặp
//     chuỗi rỗng ⇒ undefined; undefined (kể cả field vắng) ⇒ bỏ qua nếu field
//     không BatBuoc (handler đặt mặc định của lớp), còn BatBuoc thì vẫn chạy
//     Checks (mọi check trượt với undefined); mảng trượt MỌI check; còn lại
//     chạy Checks theo thứ tự, mỗi check trượt góp một thông điệp.
//
// Lỗi thoả errors.Is(err, httpx.ErrBadRequest), httpx.UserMessager
// (UserMessage() = msg[0]) và httpx.DanhSachLoier (mọi thông điệp), nên
// httpx.Fail ghi đúng thân lỗi 400.
//
// Field không có Check nào là schema sai ⇒ panic (DTO của Nest luôn có ít
// nhất một validator ngoài @IsOptional; không có thì mảng lọt qua như chuỗi).
func (s Schema) Validate(q Query) (Values, error) {
	var tatCa []string
	for _, e := range q.entries {
		if !keyBoQua[e.Key] && !slices.ContainsFunc(s.Fields, func(f Field) bool { return f.Name == e.Key }) {
			tatCa = append(tatCa, "property "+e.Key+" should not exist")
		}
	}
	m := make(map[string]giaTri, len(s.Fields))
	for _, f := range s.Fields {
		if len(f.Checks) == 0 || slices.ContainsFunc(f.Checks, func(c Check) bool { return c.dat == nil }) {
			panic(fmt.Sprintf("jsquery: schema sai: field %q không có Check hoặc có Check rỗng", f.Name))
		}
		var g giaTri // giá trị 0: kieuVang (undefined)
		if e, co := q.Get(f.Name); co {
			g = epKieu(f.Conv, e)
		}
		if f.EmptyToUndefined && g.kieu == kieuChuoi && g.chuoi == "" {
			g = giaTri{}
		}
		if g.kieu == kieuVang && !f.BatBuoc {
			continue
		}
		truot := false
		for _, c := range f.Checks {
			if !c.dat(g) {
				tatCa = append(tatCa, c.msg)
				truot = true
			}
		}
		if !truot && g.kieu != kieuVang {
			m[f.Name] = g
		}
	}
	if len(tatCa) > 0 {
		return Values{}, loiQuery{msg: tatCa[0], tatCa: tatCa}
	}
	return Values{m: m}, nil
}

func epKieu(c Conv, e Entry) giaTri {
	if e.IsArray() {
		return giaTri{kieu: kieuMang}
	}
	s := e.Vals[0]
	switch c {
	case ConvNumber:
		return giaTri{kieu: kieuSo, so: ToNumber(s)}
	case ConvToBoolean:
		if b, ok := ToBooleanDTO(s); ok {
			return giaTri{kieu: kieuBool, bool: b}
		}
	}
	return giaTri{kieu: kieuChuoi, chuoi: s}
}

// Values là giá trị các field ĐÃ qua kiểm, sau ép kiểu — như instance DTO mà
// ValidationPipe trả (transform: true), TRỪ giá trị mặc định của lớp: field
// vắng thì Has trả false và handler tự đặt mặc định (sort = 'recent',
// limit = 20…).
type Values struct{ m map[string]giaTri }

// Has: field có mặt trong query và đã qua kiểm.
func (v Values) Has(name string) bool {
	_, co := v.m[name]
	return co
}

// Number, Bool, String đọc field có mặt với đúng Conv của nó. Gọi khi field
// vắng (thiếu Has) hay sai kiểu là lỗi lập trình ⇒ panic, không lặng lẽ trả 0.
func (v Values) Number(name string) float64 { return v.lay(name, kieuSo).so }
func (v Values) Bool(name string) bool      { return v.lay(name, kieuBool).bool }
func (v Values) String(name string) string  { return v.lay(name, kieuChuoi).chuoi }

func (v Values) lay(name string, k kieu) giaTri {
	g, co := v.m[name]
	if !co {
		panic(fmt.Sprintf("jsquery: field %q vắng — kiểm bằng Has trước", name))
	}
	if g.kieu != k {
		panic(fmt.Sprintf("jsquery: field %q không phải kiểu được đọc (xem Conv của field)", name))
	}
	return g
}

// IsInt: Number.isInteger (số hữu hạn, không phần lẻ).
func IsInt(msg string) Check {
	return Check{func(g giaTri) bool {
		return g.kieu == kieuSo && !math.IsInf(g.so, 0) && g.so == math.Trunc(g.so)
	}, msg}
}

// Min: typeof number và >= n (NaN trượt).
func Min(n float64, msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuSo && g.so >= n }, msg}
}

// Max: typeof number và <= n (NaN trượt).
func Max(n float64, msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuSo && g.so <= n }, msg}
}

// IsPositive: typeof number và > 0 (+Infinity qua, -0 và NaN trượt).
func IsPositive(msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuSo && g.so > 0 }, msg}
}

// IsInSo: @IsIn([số…]) sau @Type(() => Number) — so === (NaN trượt, -0 = 0).
func IsInSo(msg string, vals ...float64) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuSo && slices.Contains(vals, g.so) }, msg}
}

// IsBoolean: typeof boolean.
func IsBoolean(msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuBool }, msg}
}

// IsString: typeof string.
func IsString(msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuChuoi }, msg}
}

// IsEnum: chuỗi nằm trong vals (giá trị của enum TS, so đúng từng byte).
func IsEnum(msg string, vals ...string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuChuoi && slices.Contains(vals, g.chuoi) }, msg}
}

// MinLength: @MinLength(n) — typeof string và DoDaiIsLength >= n. Mảng, số
// và undefined trượt.
func MinLength(n int, msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuChuoi && DoDaiIsLength(g.chuoi) >= n }, msg}
}

// MaxLength: @MaxLength(n) — typeof string và DoDaiIsLength <= n. Mảng, số
// và undefined trượt.
func MaxLength(n int, msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuChuoi && DoDaiIsLength(g.chuoi) <= n }, msg}
}

// Matches: @Matches(regex) — typeof string và dat(chuỗi). dat là bản Go của
// regex JS, viết bằng lớp ký tự theo V8 (QueryAnToan cho SAFE_QUERY_REGEX),
// KHÔNG dùng \s hay \p{L} của regexp. Mảng, số và undefined trượt.
func Matches(dat func(string) bool, msg string) Check {
	if dat == nil {
		panic("jsquery: Matches cần hàm khớp khác nil")
	}
	return Check{func(g giaTri) bool { return g.kieu == kieuChuoi && dat(g.chuoi) }, msg}
}

// reUUIDAll chép regex 'all' của validator.js 13.15.35 (lib/isUUID.js), bản
// @IsUUID('all') của class-validator 0.14.4 dùng: version [1-8] + variant
// [89ab], hoặc nil, hoặc max. NGHIÊM hơn ParseUUIDPipe: phiên bản 0 hay 9,
// variant c đều trượt. '$' của RE2 không có (?m) chỉ khớp cuối chuỗi, như JS
// không có cờ m (không nhận "\n" cuối).
var reUUIDAll = regexp.MustCompile(`^(?i:[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}|00000000-0000-0000-0000-000000000000|ffffffff-ffff-ffff-ffff-ffffffffffff)$`)

// IsUUIDAll: @IsUUID('all') — chuỗi khớp reUUIDAll.
func IsUUIDAll(msg string) Check {
	return Check{func(g giaTri) bool { return g.kieu == kieuChuoi && reUUIDAll.MatchString(g.chuoi) }, msg}
}

// reUUIDLong chép regex 'all' của ParseUUIDPipe (@nestjs/common 11.1.19,
// pipes/parse-uuid.pipe.js): 8-4-4-4-12 hex bất kỳ, không phân biệt hoa
// thường. Không kiểm version hay variant.
var reUUIDLong = regexp.MustCompile(`^(?i:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

// MsgPathUUID là thông điệp 400 của ParseUUIDPipe({version: undefined}).
const MsgPathUUID = "Validation failed (uuid is expected)"

// PathUUID là ParseUUIDPipe của param path (ĐÃ decode): true ⇔ Nest cho qua.
// UUID viết HOA, phiên bản 0 hay nil đều qua; ngoặc nhọn, thiếu gạch, khoảng
// trắng hay "\n" cuối thì không. Handler trả 400 MsgPathUUID khi false.
func PathUUID(s string) bool { return reUUIDLong.MatchString(s) }
