package log

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// piiFields khớp PII_FIELD_NAMES của NestJS (src/common/pii/pii.constants.ts).
// Cả camelCase lẫn snake_case. ipAddress CỐ Ý không có mặt — giữ raw cho forensic.
// shippingAddress/shipping_address added as deliberate over-masking beyond NestJS.
var piiFields = map[string]bool{
	"email": true, "phone": true, "phoneNumber": true, "phone_number": true,
	"idNumber": true, "id_number": true, "cmnd": true, "cccd": true,
	"password": true, "passwordHash": true, "password_hash": true,
	"refreshToken": true, "refresh_token": true, "accessToken": true, "access_token": true,
	"apiKey": true, "api_key": true, "secret": true, "token": true, "jwt": true,
	"address": true, "streetAddress": true, "street_address": true,
	"shippingAddress": true, "shipping_address": true,
}

// Format selection regexes matching NestJS pii.masker.ts logic (case-insensitive).
var (
	emailFieldRx = regexp.MustCompile(`(?i)email`)
	phoneFieldRx = regexp.MustCompile(`(?i)phone|cmnd|cccd|idnumber`)
)

// MaskValue che theo định dạng dựa trên TÊN TRƯỜNG, không nội dung giá trị:
// - Field name matching "email" (case-insensitive) AND value contains '@' → email format
// - Field name matching "phone|cmnd|cccd|idnumber" AND value length ≥ 4 → phone format
// - PII field không khớp trên → "********"
// - Không phải PII field → giữ nguyên.
//
// Critical: format is selected by field name, preventing information leakage
// from secrets containing @ or only digits (e.g., password "p@ssW0rd123" → "********", not exposed).
func MaskValue(field, value string) string {
	if !piiFields[field] || value == "" {
		return value
	}

	// Email format: preserve local part if ≤2 chars, else first 2 + "***" + domain
	if emailFieldRx.MatchString(field) && strings.Contains(value, "@") {
		parts := strings.SplitN(value, "@", 2)
		local, domain := parts[0], parts[1]
		if len(local) > 2 {
			local = local[:2]
		}
		return local + "***@" + domain
	}

	// Phone format: first 2 + "****" + last 4 (threshold: length ≥ 4)
	if phoneFieldRx.MatchString(field) && len(value) >= 4 {
		return value[:2] + "****" + value[len(value)-4:]
	}

	// Default: generic mask
	return "********"
}

// MaskDeep duyệt đệ quy và trả về GIÁ TRỊ MỚI — không sửa input. Ngang
// maskPiiDeep của NestJS (src/common/pii/pii.masker.ts): giá trị dưới khoá
// PII đi qua maskGiaTriPII (ngang maskValue), khoá khác thì đi tiếp vào trong.
//
// Giá trị không phải kiểu mà JSON.parse của JS sinh ra (struct, *struct, map
// hay slice có kiểu…) được chuẩn hoá bằng JSON round-trip trước
// (chuanHoaJSON, P6 — S43): không có bước này thì map[string]string hay struct
// có tag json đi thẳng xuống JSONHandler và lộ nguyên văn. Không marshal được
// thì thay bằng "[không serialize được <kiểu>]". Sâu quá tangToiDa thì thay
// bằng danhDauQuaSau.
func MaskDeep(v any) any { return maskDeepTang(v, 0) }

// tangToiDa: số tầng MaskDeep đi xuống; gốc là tầng 0, giá trị ở tầng
// tangToiDa (và sâu hơn) thay bằng danhDauQuaSau (M-1 review cuối lát 1d.1).
// map[string]any và []any thô đi thẳng, không qua json.Marshal (nơi có chặn
// vòng lặp), nên thiếu giới hạn này thì map tự tham chiếu hay lồng rất sâu làm
// đệ quy tràn stack: fatal error, recover không bắt được, sập cả tiến trình
// chỉ vì một dòng log. 1000 tầng xa hơn mọi body hợp lệ.
const (
	tangToiDa     = 1000
	danhDauQuaSau = "[quá sâu]"
)

func maskDeepTang(v any, tang int) any {
	if tang >= tangToiDa {
		return danhDauQuaSau
	}
	n, ok := chuanHoaJSON(v)
	if !ok {
		return fmt.Sprintf("[không serialize được %T]", v)
	}
	switch t := n.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if piiFields[k] {
				out[k] = maskGiaTriPII(k, val)
			} else {
				out[k] = maskDeepTang(val, tang+1)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = maskDeepTang(val, tang+1)
		}
		return out
	default:
		return t
	}
}

// maskGiaTriPII ngang maskValue(key, value) của NestJS cho giá trị nằm dưới
// khoá PII k, sau khi chuẩn hoá JSON:
//   - null → "" (maskValue trả chuỗi rỗng cho null/undefined);
//   - chuỗi → MaskValue;
//   - số, bool → String(value) của JS rồi MaskValue: phone 912345678 →
//     "91****5678". Số của Go được coi là double như JS;
//   - object, mảng, và giá trị không marshal được → "********" cả khối
//     (Nest: "don't leak [object Object]").
func maskGiaTriPII(k string, v any) any {
	n, ok := chuanHoaJSON(v)
	if !ok {
		return "********"
	}
	switch t := n.(type) {
	case nil:
		return ""
	case string:
		return MaskValue(k, t)
	case bool:
		return MaskValue(k, strconv.FormatBool(t))
	case float64:
		return MaskValue(k, soJS(t))
	case json.Number:
		// Văn phạm số JSON luôn parse được; tràn thì ParseFloat trả ±Inf,
		// đúng giá trị JSON.parse của JS cho ra.
		f, _ := strconv.ParseFloat(string(t), 64)
		return MaskValue(k, soJS(f))
	default:
		return "********"
	}
}

// chuanHoaJSON đưa v về đúng các kiểu mà JSON.parse của JS sinh ra, bằng JSON
// round-trip (json.Marshal rồi Decode vào any): struct, *struct, map hay slice
// có kiểu, Stringer có kiểu nền string… thành map[string]any, []any, string,
// json.Number, bool hay nil. Khoá của struct là tên JSON (theo tag), phân biệt
// hoa thường như PII_FIELD_NAMES.has của Nest.
//
// UseNumber: số giữ nguyên chữ số khi JSONHandler in lại (int64 vượt 2^53
// không bị làm tròn). Giá trị đã ở dạng đó, và float64, đi thẳng — không tốn
// một lần Marshal, và NaN/±Inf không làm Marshal lỗi. ok = false khi không
// round-trip được (chan, func, NaN nằm trong struct…).
func chuanHoaJSON(v any) (any, bool) {
	switch v.(type) {
	case nil, string, bool, float64, json.Number, map[string]any, []any:
		return v, true
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, false // chỉ khi lồng sâu quá giới hạn 10 000 tầng của Decoder
	}
	return out, true
}

// soJS in f như String(number) của JS (ECMA-262 Number::toString): dạng thập
// phân ngắn nhất đọc lại ra cùng double; dạng số mũ khi |f| < 1e-6 hoặc
// |f| ≥ 1e21 ("1e+21", "1.5e-7"); -0 in "0"; NaN, ±Infinity in như JS.
func soJS(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	if a := math.Abs(f); a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	// Go in số mũ ít nhất 2 chữ số ("1.5e-07"), JS thì không ("1.5e-7").
	mu, soMu, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	return mu + "e" + soMu[:1] + strings.TrimLeft(soMu[1:], "0")
}
