package log

import "strings"

// piiFields khớp PII_FIELD_NAMES của NestJS (src/common/pii/pii.constants.ts).
// Cả camelCase lẫn snake_case. ipAddress CỐ Ý không có mặt — giữ raw cho forensic.
var piiFields = map[string]bool{
	"email": true, "phone": true, "phoneNumber": true, "phone_number": true,
	"cmnd": true, "password": true, "passwordHash": true, "password_hash": true,
	"refreshToken": true, "refresh_token": true, "accessToken": true, "access_token": true,
	"apiKey": true, "api_key": true, "secret": true, "token": true,
	"address": true, "shippingAddress": true, "shipping_address": true,
}

// MaskValue che theo định dạng: email giữ 2 ký tự đầu + domain, phone giữ
// 2 đầu + 4 cuối, còn lại che hết.
func MaskValue(field, value string) string {
	if !piiFields[field] || value == "" {
		return value
	}
	if i := strings.IndexByte(value, '@'); i > 0 {
		if i <= 2 {
			return "***" + value[i:]
		}
		return value[:2] + "***" + value[i:]
	}
	if isDigits(value) && len(value) >= 6 {
		return value[:2] + "****" + value[len(value)-4:]
	}
	return "********"
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// MaskDeep duyệt đệ quy và trả về GIÁ TRỊ MỚI — không sửa input.
func MaskDeep(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if s, ok := val.(string); ok {
				out[k] = MaskValue(k, s)
			} else {
				out[k] = MaskDeep(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = MaskDeep(val)
		}
		return out
	default:
		return v
	}
}
