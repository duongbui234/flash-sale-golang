package authn

import (
	"crypto/subtle"
	"net/http"
)

const (
	CSRFCookieName = "XSRF-TOKEN"   // httpOnly=false — frontend JS phải đọc được (csrf.service.ts:15)
	CSRFHeaderName = "X-XSRF-TOKEN" // csrf.constants.ts:2 (lowercase 'x-xsrf-token' — Header.Get không phân biệt hoa/thường)
)

// csrfRequired khớp SAFE_METHODS của csrf.guard.ts:8 — GET/HEAD/OPTIONS
// (đọc, không đổi state) bỏ qua kiểm CSRF hoàn toàn.
func csrfRequired(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

// csrfMatch so sánh constant-time, khớp CsrfService.verify (csrf.service.ts:29-37):
// rỗng hoặc lệch độ dài thì false ngay (không đưa vào ConstantTimeCompare — độ dài
// khác nhau đã là một kênh timing, nhưng NestJS cũng bail sớm y hệt ở bước
// cùng dạng nên không tạo bất đối xứng mới), bằng độ dài thì so constant-time.
func csrfMatch(cookie, header string) bool {
	if cookie == "" || header == "" || len(cookie) != len(header) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookie), []byte(header)) == 1
}
