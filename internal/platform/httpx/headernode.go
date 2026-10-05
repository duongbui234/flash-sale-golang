// internal/platform/httpx/headernode.go
package httpx

import (
	"strings"
	"unicode/utf8"
)

// ChuoiHeaderNode đọc byte thô của MỘT giá trị header như Node v24 (latin1):
// mỗi byte b thành ký tự U+00b, trả chuỗi UTF-8 của các ký tự đó (spec SP2
// A52, §7.3). Byte ≥ 0x80 vì vậy thành U+0080–U+00FF, không bao giờ U+FFFD;
// UTF-8 nhiều byte bị tách từng byte ("é" = C3 A9 ⇒ "Ã©"). Không gộp các dòng
// trùng tên (việc của HeaderNode, Task 2).
func ChuoiHeaderNode(tho string) string {
	i := 0
	for i < len(tho) && tho[i] < utf8.RuneSelf {
		i++
	}
	if i == len(tho) {
		return tho // toàn ASCII: latin1 trùng UTF-8
	}
	var b strings.Builder
	b.Grow(len(tho) + (len(tho) - i))
	b.WriteString(tho[:i])
	for ; i < len(tho); i++ {
		b.WriteRune(rune(tho[i]))
	}
	return b.String()
}
