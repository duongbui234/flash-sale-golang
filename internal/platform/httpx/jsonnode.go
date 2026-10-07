package httpx

import (
	"bytes"
	"unicode/utf8"
)

// ChuoiJSONNode ghi s kèm nháy kép, đúng byte JSON.stringify của Node
// (QuoteJSONString của V8; spec SP2 §12.1 M4). s PHẢI là chuỗi JS dạng WTF-8
// (tiền điều kiện của laSurrogateWTF8):
// UTF-8 cộng surrogate lẻ mã hoá 3 byte ED A0..BF xx (cặp surrogate hợp lệ
// đã là 4 byte UTF-8, như jsbody.Value giữ chuỗi). Escape `"` và `\`; \b \f
// \n \r \t dạng ngắn; byte điều khiển khác (< 0x20) và surrogate lẻ dạng gạch
// chéo ngược + u + 4 chữ hex THƯỜNG; mọi byte khác giữ nguyên — không escape
// <, >, & hay U+2028/2029 như json.Marshal (ID-009 chỉ áp cho msg UTF-8 hợp
// lệ, xem WriteErr).
//
// Chuyển nguyên từ jsbody (chuoiJSON, cùng byte ra) để envelope lỗi
// (WriteErr), msg lỗi DTO của jsquery và new_value của audit dùng chung một
// bản.
func ChuoiJSONNode(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\b':
			b.WriteString(`\b`)
		case c == '\f':
			b.WriteString(`\f`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xF])
		case laSurrogateWTF8(s, i):
			u := 0xD000 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F)
			b.WriteString(`\u`)
			b.WriteByte(hex[u>>12])
			b.WriteByte(hex[u>>8&0xF])
			b.WriteByte(hex[u>>4&0xF])
			b.WriteByte(hex[u&0xF])
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
}

// laSurrogateWTF8: s[i:i+3] là một surrogate (U+D800…U+DFFF) mã hoá 3 byte —
// cùng phép kiểm với jsbody (httpx không import jsbody: jsbody import httpx).
//
// Tiền điều kiện: s là WTF-8. Chỉ xét hai byte đầu (ED A0..BF) vì trong WTF-8
// byte thứ ba luôn là byte nối 80..BF; với chuỗi khác (ED A0 41) nó vẫn trả
// true và ChuoiJSONNode sẽ nuốt byte 41. Mọi bên gọi giữ tiền điều kiện:
// WriteErr chỉ gọi ChuoiJSONNode khi laWTF8(msg) (laWTF8 tự kiểm byte thứ ba),
// mask.go chỉ đưa chuỗi của jsbody.Value. Test khoá:
// TestLaSurrogateWTF8_TienDieuKienWTF8.
func laSurrogateWTF8(s string, i int) bool {
	return i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF
}

// laWTF8 báo s là WTF-8: UTF-8 hợp lệ trừ việc cho phép surrogate lẻ mã hoá
// 3 byte (ED A0..BF 80..BF). Chuỗi JS mà jsbody, jsquery dựng luôn thoả;
// byte hỏng khác (byte thô ≥ 0x80 của request-line, ID-010) thì không.
func laWTF8(s string) bool {
	for i := 0; i < len(s); {
		if laSurrogateWTF8(s, i) && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
			i += 3
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			return false
		}
		i += n
	}
	return true
}
