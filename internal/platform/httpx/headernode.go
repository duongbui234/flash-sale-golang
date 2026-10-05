// internal/platform/httpx/headernode.go
package httpx

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// ChuoiHeaderNode đọc byte thô của MỘT giá trị header như Node v24 (latin1):
// mỗi byte b thành ký tự U+00b, trả chuỗi UTF-8 của các ký tự đó (spec SP2
// A52, §7.3). Byte ≥ 0x80 vì vậy thành U+0080–U+00FF, không bao giờ U+FFFD;
// UTF-8 nhiều byte bị tách từng byte ("é" = C3 A9 ⇒ "Ã©"). Không gộp các dòng
// trùng tên (việc của HeaderNode).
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

// dongDauThang là 18 header mà Node v24 BỎ dòng trùng, giữ dòng đầu
// (matchKnownFields + _addHeaderLine của lib/_http_incoming.js), viết theo
// dạng chuẩn hoá của net/http. Header khác nối ", ", riêng Cookie nối "; ".
// Corpus testdata/cookie-node.jsonl (nhóm "gop", sinh từ _addHeaderLine thật)
// khoá bảng này.
var dongDauThang = map[string]struct{}{
	"Age": {}, "Authorization": {}, "Content-Length": {}, "Content-Type": {},
	"Etag": {}, "Expires": {}, "From": {}, "Host": {}, "If-Modified-Since": {},
	"If-Unmodified-Since": {}, "Last-Modified": {}, "Location": {},
	"Max-Forwards": {}, "Proxy-Authorization": {}, "Referer": {},
	"Retry-After": {}, "Server": {}, "User-Agent": {},
}

// MaHoaHeaderNode là hàm ngược của ChuoiHeaderNode: mã hoá latin1 một chuỗi
// UTF-8, mỗi rune ≤ U+00FF thành đúng một byte (U+00E9 ⇒ E9), như Node ghi giá
// trị header qua setHeader/Express res.send (spec SP2 §18 mục 8). Rune > U+00FF
// không thể có khi chuỗi đến từ ChuoiHeaderNode; nếu có thì thành '?'.
func MaHoaHeaderNode(s string) string {
	i := 0
	for i < len(s) && s[i] < utf8.RuneSelf {
		i++
	}
	if i == len(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:i])
	for _, r := range s[i:] {
		if r > 0xFF {
			r = '?'
		}
		b.WriteByte(byte(r))
	}
	return b.String()
}

// HeaderNode trả giá trị header như req.headers[tên] của Node v24 (spec SP2
// A24, A52, §5.2 bước 1–2, §7.3 bước 2): mọi dòng của header đọc theo latin1
// (ChuoiHeaderNode); nhiều dòng thì Cookie nối "; ", 18 header của
// dongDauThang (User-Agent, Authorization, Content-Type…) lấy dòng đầu, header
// khác (X-XSRF-TOKEN, X-Correlation-ID…) nối ", ". Dòng rỗng vẫn là một dòng
// (hai dòng "" và "a" của X-XSRF-TOKEN ⇒ ", a"). ok=false khi header vắng.
//
// Tên so không phân biệt hoa thường như Node (r.Header đã chuẩn hoá tên).
// Ngoài phạm vi: Set-Cookie (Node trả mảng) và Host (net/http dời sang
// r.Host, nên request do server Go nhận luôn "vắng" ở đây).
func HeaderNode(r *http.Request, ten string) (string, bool) {
	k := http.CanonicalHeaderKey(ten)
	dong := r.Header[k]
	if len(dong) == 0 {
		return "", false
	}
	if _, ok := dongDauThang[k]; ok {
		return ChuoiHeaderNode(dong[0]), true
	}
	noi := ", "
	if k == "Cookie" {
		noi = "; "
	}
	var b strings.Builder
	for i, d := range dong {
		if i > 0 {
			b.WriteString(noi)
		}
		b.WriteString(ChuoiHeaderNode(d))
	}
	return b.String(), true
}
