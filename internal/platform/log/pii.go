package log

import (
	"regexp"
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
