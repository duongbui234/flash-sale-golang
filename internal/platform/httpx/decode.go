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

// GIỚI HẠN ĐÃ BIẾT: các chuỗi dưới đây là phỏng đoán tốt nhất về output của
// class-validator. Chúng CHƯA được verify với NestJS thật. Task 20 (golden
// capture) sẽ chụp thông báo thật cho từng DTO; khi đó sửa lại hàm này theo
// golden, đừng sửa golden theo hàm này.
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
