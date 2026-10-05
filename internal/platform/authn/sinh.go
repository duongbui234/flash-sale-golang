// internal/platform/authn/sinh.go
package authn

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/google/uuid"
)

// SIDNgauNhien sinh sid của một phiên mới như randomUUID() của Nest
// (auth.service.ts:200): UUID v4 từ crypto/rand, chữ thường (spec SP2 A41;
// không v7). Mặc định của routerDeps.SinhSID.
func SIDNgauNhien() string { return uuid.NewString() }

// Hex32NgauNhien sinh giá trị cookie XSRF-TOKEN như
// randomBytes(32).toString('hex') của Nest (csrf.service.ts:13): 32 byte
// crypto/rand, hex chữ thường, 64 ký tự (spec SP2 A41). Mặc định của
// routerDeps.SinhHex32.
func Hex32NgauNhien() string {
	b := make([]byte, 32)
	// Go ≥ 1.24: crypto/rand.Read không trả lỗi (nguồn ngẫu nhiên của hệ điều
	// hành hỏng thì chương trình dừng).
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
