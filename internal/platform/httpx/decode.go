// internal/platform/httpx/decode.go
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

var validate = newValidator()

func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())

	// class-validator (NestJS) báo tên property phía client gửi lên (JSON), không
	// phải tên field Go. Không đăng ký hàm này, fe.Field() trả về tên field Go
	// (vd. "SkuID" thay vì "skuId") — sai hợp đồng, vì frontend hiển thị `msg`
	// nguyên văn cho người dùng, những người chỉ biết payload JSON của họ.
	//
	// Trả "" khi field không có json tag hoặc bị đánh dấu json:"-": validator sẽ
	// tự rơi về tên field Go (xem cache.go: customName chỉ bị ghi đè khi
	// len(name) > 0, vì omitBlankFieldNames không được bật) — không có chuyện
	// thông báo bị mất tên hay có tiền tố rỗng.
	v.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
		if name == "-" {
			return ""
		}
		return name
	})
	return v
}

// validationErr mang thông báo đã định dạng sẵn; StatusFor dịch nó thành 400.
//
// Nó triển khai cả Is (để errors.Is khớp ErrBadRequest, quyết định status) và
// UserMessage (để StatusFor thay thông báo chung "Yêu cầu không hợp lệ" bằng
// đúng nguyên văn msg — vd. "property hacker should not exist" — mà frontend
// hiển thị cho người dùng). Thiếu UserMessage, test sẽ thấy thông báo chung
// chung thay vì chuỗi khớp class-validator.
type validationErr struct{ msg string }

func (e validationErr) Error() string { return e.msg }
func (e validationErr) Is(target error) bool {
	return target == ErrBadRequest
}
func (e validationErr) UserMessage() string { return e.msg }

// DecodeStrict thay ValidationPipe{whitelist, forbidNonWhitelisted, transform}.
//
// DisallowUnknownFields tái hiện forbidNonWhitelisted: key lạ là lỗi, không phải
// bị lược bỏ im lặng. Thông báo được định dạng lại cho khớp chuỗi class-validator
// sinh ra, vì frontend hiển thị trực tiếp `msg` cho người dùng.
func DecodeStrict[T any](r *http.Request) (T, error) {
	var dst T

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&dst); err != nil {
		// encoding/json báo: `json: unknown field "hacker"` → đổi sang dạng NestJS
		if name, ok := unknownFieldName(err); ok {
			return dst, validationErr{msg: fmt.Sprintf("property %s should not exist", name)}
		}
		return dst, validationErr{msg: "Dữ liệu gửi lên không hợp lệ"}
	}

	if err := validate.Struct(dst); err != nil {
		var ves validator.ValidationErrors
		if ok := asValidationErrors(err, &ves); ok && len(ves) > 0 {
			// NestJS lấy PHẦN TỬ ĐẦU của mảng message (http-exception.filter.ts:32)
			return dst, validationErr{msg: describe(ves[0])}
		}
		return dst, validationErr{msg: "Dữ liệu gửi lên không hợp lệ"}
	}
	return dst, nil
}

// unknownFieldName trích tên field từ chuỗi lỗi của encoding/json bằng cách tìm
// dấu " đóng đầu tiên sau tiền tố. Nếu tên key JSON gốc chứa dấu " đã escape,
// việc quét dừng sớm và tên lấy được sẽ bị cắt cụt — kết quả vẫn là 400 an
// toàn, chỉ là tên trong thông báo bị garbled. Đã cân nhắc, chấp nhận đánh đổi
// này thay vì viết một parser phức tạp hơn cho một trường hợp biên hiếm gặp.
func unknownFieldName(err error) (string, bool) {
	const p = `json: unknown field "`
	s := err.Error()
	i := strings.Index(s, p)
	if i < 0 {
		return "", false
	}
	rest := s[i+len(p):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return "", false
	}
	return rest[:j], true
}

// asValidationErrors dùng errors.As thay vì ép kiểu trực tiếp: validate.Struct
// trả lỗi trần trong mọi phiên bản validator hiện tại, nhưng errors.As cũng
// khớp khi lỗi bị bọc (wrap) — an toàn hơn về lâu dài và không tốn thêm gì.
func asValidationErrors(err error, out *validator.ValidationErrors) bool {
	return errors.As(err, out)
}

// Task 20 (golden capture) đã verify 2 nguồn cho 5 chuỗi dưới đây — KHÔNG
// còn là phỏng đoán chưa kiểm chứng:
//
//  1. Đối chiếu trực tiếp với source class-validator (node_modules/
//     class-validator/cjs/decorator/.../*.js tại backend NestJS đang chạy):
//     mỗi nhánh dưới đây khớp NGUYÊN VĂN defaultMessage của decorator tương
//     ứng khi KHÔNG có { message: ... } tuỳ biến — required↔IsNotEmpty
//     ("$property should not be empty"), uuid4↔IsUUID ("$property must be a
//     UUID"), min↔Min ("$property must not be less than $constraint1"),
//     max↔Max ("$property must not be greater than $constraint1"),
//     email↔IsEmail ("$property must be an email"). Đây LÀ format đúng cho
//     trường hợp KHÔNG override message.
//  2. Golden capture thật (test/golden/responses/validation-*.json) cho
//     thấy RegisterDto/LoginDto (auth/login — DTO duy nhất capture được vì
//     đây là endpoint @Public() duy nhất có cả required-field và bad-format
//     path) override message bằng chuỗi tiếng Việt tuỳ biến qua
//     { message: '...' } — vd. RegisterDto.email dùng
//     @IsNotEmpty({message:'Email không được để trống'}) và
//     @IsEmail({},{message:'Email không hợp lệ'}). Golden
//     validation-missing-required.json / validation-bad-format.json chụp
//     đúng 2 chuỗi này, KHÁC với format ở (1) — xem task-20-report.md.
//
// SỬA LẠI (R-37, review sau khi báo cáo Task 20 nộp lần đầu): kết luận ban
// đầu — "MỌI DTO NestJS hiện có đều override message, nên nhánh dưới đây
// gần như không bao giờ là chuỗi user thấy" — là SAI khi khái quát hoá từ
// 2 DTO đã xem (RegisterDto/LoginDto, AddCartItemDto) ra toàn bộ hệ thống.
// Đếm lại trên toàn bộ backend NestJS (không phải chỉ 2 DTO nói trên):
//
//	$ find src -iname '*.dto.ts' | wc -l                              → 65 file
//	$ find src -iname '*.dto.ts' | xargs grep -L 'message:' | wc -l   → 41 file KHÔNG có bất kỳ
//	                                                                     override nào
//	  Trong 41 file đó, 31 file có ít nhất 1 decorator ràng buộc thật
//	  (IsString/IsInt/IsUUID/Min/Max/... — không tính riêng IsOptional,
//	  vốn không tự sinh message) — nghĩa là 31/65 DTO (~48%) hoàn toàn
//	  KHÔNG override, và default message của class-validator CHÍNH LÀ
//	  chuỗi client nhận được cho các DTO đó.
//
// Ví dụ cụ thể, cao-stakes nhất: src/modules/flash-sale/dto/
// place-flash-sale-order.dto.ts — body của POST
// /flash-sale/campaigns/:id/purchase (mua hàng flash-sale, endpoint traffic
// cao nhất hệ thống) — dùng @IsUUID('all'), @IsInt(), @Min(1), @Max(100)
// và KHÔNG có { message: ... } nào. Với DTO này, "$property must be a
// UUID"/"$property must not be less than $constraint1" v.v. (nhánh
// uuid4/min/max dưới đây) CHÍNH LÀ msg thật NestJS trả, không phải trường
// hợp hiếm.
//
// Kết luận ĐÚNG: override message tuỳ theo TỪNG DTO, không phải hành vi
// toàn cục. describe() không sai ở CÔNG THỨC cho 5 tag nó đã model (khớp
// default template của class-validator) — và nhánh fallback (không override)
// này LÀ LOAD-BEARING cho gần một nửa số DTO thật, không phải một trường hợp
// biên có thể bỏ qua. Khi port DTO thật sang Go, phải kiểm TỪNG field xem
// NestJS có override message hay không (đọc DTO gốc) trước khi giả định
// dùng được default template dưới đây.
//
// Nhánh "unknown field" (unknownFieldName() ở trên, không phải hàm này)
// không có vấn đề "override theo DTO" này — message "property X should not
// exist" do ValidationPipe cấp toàn cục (forbidNonWhitelisted), giống nhau
// trên mọi DTO, và đã được golden validation-key-la.json xác nhận khớp
// nguyên văn.
//
// R-38 — KHOẢNG TRỐNG CÒN LẠI, CỐ Ý CHƯA LẤP: describe() chỉ model 5 tag
// (required/uuid4/min/max/email). 31 DTO không-override liệt kê ở trên còn
// dùng nhiều tag khác nữa, ít nhất: MinLength, MaxLength, IsInt, IsIn,
// IsUrl, Length, ArrayMaxSize (ngoài ra còn IsString/IsBoolean/IsEnum/
// IsArray/IsDateString/IsNumberString/Matches/ValidateNested — chưa model
// tag nào trong số này). Các tag đó có default template KHÁC HẲN 5 tag đã
// model — vd. MinLength không dùng lại template số của "min" ở dưới, mà là
// một câu riêng cho độ dài chuỗi. KHÔNG thêm switch-case cho các tag này ở
// đây chỉ bằng cách đọc source class-validator hoặc tài liệu: đó CHÍNH LÀ
// kiểu suy luận-không-golden mà Task 20 tồn tại để sửa, chỉ là làm lại ở một
// tầng khác (tag khác thay vì DTO khác). Đóng từng tag một, CHỈ khi một task
// sau port một DTO thật dùng tag đó VÀ chụp được golden xác nhận đúng chuỗi
// cho field cụ thể đó — không lấy sẵn từ tài liệu/source rồi "giúp" điền vào
// đây trước.
func describe(fe validator.FieldError) string {
	field := fe.Field()
	switch fe.Tag() {
	case "required":
		return field + " should not be empty"
	case "uuid4":
		return field + " must be a UUID"
	case "min":
		return fmt.Sprintf("%s must not be less than %s", field, fe.Param())
	case "max":
		return fmt.Sprintf("%s must not be greater than %s", field, fe.Param())
	case "email":
		return field + " must be an email"
	default:
		return field + " is invalid"
	}
}
