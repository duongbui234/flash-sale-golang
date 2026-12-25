package jsquery

import "strings"

// MaHoaURIComponent = encodeURIComponent của JS trên chuỗi UTF-8: giữ
// A–Z a–z 0–9 - _ . ! ~ * ' ( ), mọi byte khác thành %XX (chữ hoa).
func MaHoaURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9',
			strings.IndexByte("-_.!~*'()", c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}
