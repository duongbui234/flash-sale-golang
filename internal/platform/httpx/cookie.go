// internal/platform/httpx/cookie.go
package httpx

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Bộ đọc và bộ ghi cookie riêng, KHÔNG dùng http.Cookie (spec SP2 A51, §5.2):
//   - r.Cookie của net/http bỏ cookie có byte ngoài validCookieValueByte rồi lấy
//     cookie trùng tên kế tiếp, không trim tab, không giải "%XX" (KS2 CS-C5);
//   - http.Cookie.String xếp "Path; Domain; Expires; Max-Age" và in
//     "Max-Age=0" khi xoá, còn Express 5 + cookie@0.7.2 xếp "Max-Age; Domain;
//     Path; Expires; HttpOnly; Secure; Partitioned; Priority; SameSite".
// Corpus testdata/cookie-node.jsonl (scripts/probe/p-cookie.mjs: Node v24.15,
// cookie-parser 1.4.7, cookie 0.7.2, Express 5.2.1, AuthController của dist)
// khoá cả hai chiều.

// DocCookie trả req.cookies[ten] của cookie-parser 1.4.7 (không secret,
// main.ts:59), tức cookie.parse của cookie@0.7.2 trên HeaderNode(r, "Cookie")
// (spec SP2 §5.2 bước 1–7):
//  1. mọi dòng Cookie nối "; ", đọc theo latin1 (HeaderNode);
//  2. tách theo ";"; đoạn không có "=" bị bỏ (lùi về sau dấu ";" cuối cùng
//     đứng trước "=");
//  3. tên cắt khoảng trắng và tab hai đầu; TÊN ĐẦU THẮNG, kể cả khi giá trị
//     của nó rỗng; so tên phân biệt hoa thường;
//  4. giá trị cắt khoảng trắng và tab; đầu VÀ cuối đều là nháy kép thì bỏ cả
//     hai;
//  5. có "%" thì decodeURIComponent; lỗi (escape hỏng, UTF-8 hỏng, surrogate)
//     thì giữ thô; "+" giữ nguyên;
//  6. không bỏ cookie nào vì byte lạ;
//  7. "j:<JSON>" giữ nguyên chuỗi: Go không port JSONCookies (ID-027).
//
// ok=true khi tên có mặt, kể cả giá trị "". Tên "__proto__" không mô phỏng
// (object JS bỏ phép gán đó); Nest chỉ đọc "XSRF-TOKEN" và "refreshToken".
func DocCookie(r *http.Request, ten string) (string, bool) {
	s, ok := HeaderNode(r, "Cookie")
	if !ok || s == "" {
		return "", false // cookie-parser: `if (!cookies)` ⇒ req.cookies = {}
	}
	return tachCookie(s, ten)
}

// tachCookie là vòng lặp của parse() trong cookie@0.7.2 (index.js:100-151),
// dừng ở lần xuất hiện ĐẦU của ten ("only assign once"). Chỉ số là byte: mọi
// ký tự phân cách là ASCII, còn ký tự ≥ U+0080 của chuỗi latin1 chiếm hai byte
// không chứa byte ASCII nào.
func tachCookie(s, ten string) (string, bool) {
	if utf8.RuneCountInString(s) < 2 {
		return "", false // `if (len < 2) return obj` (len tính theo đơn vị UTF-16)
	}
	i := 0
	for i < len(s) {
		eq := strings.IndexByte(s[i:], '=')
		if eq < 0 {
			break
		}
		eq += i
		het := strings.IndexByte(s[i:], ';')
		if het < 0 {
			het = len(s)
		} else {
			het += i
			if eq > het {
				i = strings.LastIndexByte(s[:eq], ';') + 1 // lùi về sau ";" cuối trước "="
				continue
			}
		}
		dauTen := batDauCookie(s, i, eq)
		if s[dauTen:cuoiCookie(s, eq, dauTen)] == ten {
			dau := batDauCookie(s, eq+1, het)
			cuoi := cuoiCookie(s, het, dau)
			if dau < len(s) && s[dau] == '"' && cuoi > 0 && s[cuoi-1] == '"' {
				dau++
				cuoi--
			}
			if dau >= cuoi {
				return "", true // str.slice(dau, cuoi) với dau ≥ cuoi là ""
			}
			return giaiMaCookie(s[dau:cuoi]), true
		}
		i = het + 1
	}
	return "", false
}

// batDauCookie = startIndex của cookie@0.7.2 (index.js:153-159): bỏ khoảng
// trắng và tab đầu, không vượt toiDa.
func batDauCookie(s string, i, toiDa int) int {
	for i < toiDa && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// cuoiCookie = endIndex của cookie@0.7.2 (index.js:161-167): bỏ khoảng trắng
// và tab cuối, không lùi quá toiThieu.
func cuoiCookie(s string, i, toiThieu int) int {
	for i > toiThieu && (s[i-1] == ' ' || s[i-1] == '\t') {
		i--
	}
	return i
}

// giaiMaCookie = tryDecode(str, decode) của cookie@0.7.2 (index.js:304-335):
// không có "%" thì giữ nguyên; có thì decodeURIComponent, lỗi thì giữ thô.
// url.PathUnescape cộng utf8.ValidString cho đúng tập lỗi của
// decodeURIComponent (như DecodePathParams): escape thiếu hay không phải hex;
// byte giải ra không phải UTF-8 hợp lệ (thiếu byte nối, overlong, surrogate,
// > U+10FFFF). Ký tự ≥ U+0080 của chuỗi latin1 là UTF-8 trọn vẹn, không ghép
// được với byte giải ra thành một chuỗi hợp lệ, nên phép kiểm trên toàn chuỗi
// trùng phép kiểm của JS trên từng dãy "%XX".
func giaiMaCookie(v string) string {
	if !strings.Contains(v, "%") {
		return v
	}
	d, err := url.PathUnescape(v)
	if err != nil || !utf8.ValidString(d) {
		return v
	}
	return d
}

// TuyChonCookie là phần options của res.cookie mà Nest dùng
// (auth.controller.ts:36-42, 108-113; csrf.service.ts:14-20, 25).
type TuyChonCookie struct {
	// MaxAgeMs > 0 ⇒ "Max-Age=<floor(ms/1000)>" và "Expires=<(now+ms) theo
	// toUTCString>"; 0 ⇒ không có cả hai. XoaCookie bỏ qua trường này.
	MaxAgeMs int64
	// Path: "" ⇒ "/" — Express chỉ mặc định "/" khi path == null
	// (lib/response.js:775-776); Path '' của Express (không ghi thuộc tính)
	// không biểu diễn được ở đây và Nest không dùng.
	Path     string
	HttpOnly bool
	Secure   bool   // cfg.Env == "production" (A51), không theo X-Forwarded-Proto
	SameSite string // "Lax" | "Strict" | "None" | "" (không ghi)
}

// ngayXoaCookie = new Date(1).toUTCString() của res.clearCookie (Express 5.2.1
// lib/response.js:716-723).
const ngayXoaCookie = "Thu, 01 Jan 1970 00:00:00 GMT"

// DatCookie = res.cookie của Express 5.2.1 (lib/response.js:749-782) +
// cookie.serialize của cookie@0.7.2 (index.js:185-295):
// "<tên>=<encodeURIComponent(giá trị)>", rồi thuộc tính đúng thứ tự Max-Age;
// Path; Expires; HttpOnly; Secure; SameSite (Domain, Partitioned, Priority
// không dùng). Expires = now + MaxAgeMs theo http.TimeFormat (trùng
// toUTCString, bỏ phần dưới giây). Ghi bằng w.Header().Add("Set-Cookie", …):
// gọi trước WriteHeader, theo đúng thứ tự Nest gọi res.cookie (refreshToken
// rồi XSRF-TOKEN). now do bên gọi đọc ngay trước, mỗi cookie một lần đọc đồng
// hồ như Date.now() của res.cookie.
//
// Tên phải là token hợp lệ (tên Nest dùng đều là hằng); SameSite ngoài "Lax",
// "Strict", "None", "" ⇒ panic (lỗi lập trình, không phải lỗi request). Go
// chặt hơn do chọn API — giá trị là hằng đúng chữ: cookie@0.7.2 gọi
// toLowerCase (index.js:272-290) nên nhận cả 'lax'; chỉ giá trị ngoài
// lax/strict/none (không phân biệt hoa thường) mới là TypeError "option
// sameSite is invalid".
func DatCookie(w http.ResponseWriter, ten, giaTri string, tc TuyChonCookie, now time.Time) {
	maxAge, expires := "", ""
	if tc.MaxAgeMs > 0 {
		maxAge = strconv.FormatInt(tc.MaxAgeMs/1000, 10)
		expires = now.Add(time.Duration(tc.MaxAgeMs) * time.Millisecond).UTC().Format(http.TimeFormat)
	}
	w.Header().Add("Set-Cookie", chuoiCookie(ten, giaTri, maxAge, expires, tc))
}

// XoaCookie = res.clearCookie của Express 5.2.1: giá trị rỗng, bỏ Max-Age (kể
// cả khi tc.MaxAgeMs > 0), "Expires=Thu, 01 Jan 1970 00:00:00 GMT", giữ Path,
// HttpOnly, Secure, SameSite của tc.
func XoaCookie(w http.ResponseWriter, ten string, tc TuyChonCookie) {
	w.Header().Add("Set-Cookie", chuoiCookie(ten, "", "", ngayXoaCookie, tc))
}

func chuoiCookie(ten, giaTri, maxAge, expires string, tc TuyChonCookie) string {
	var b strings.Builder
	b.WriteString(ten)
	b.WriteByte('=')
	b.WriteString(maURIComponent(giaTri))
	if maxAge != "" {
		b.WriteString("; Max-Age=")
		b.WriteString(maxAge)
	}
	b.WriteString("; Path=")
	if tc.Path == "" {
		b.WriteString("/")
	} else {
		b.WriteString(tc.Path)
	}
	if expires != "" {
		b.WriteString("; Expires=")
		b.WriteString(expires)
	}
	if tc.HttpOnly {
		b.WriteString("; HttpOnly")
	}
	if tc.Secure {
		b.WriteString("; Secure")
	}
	switch tc.SameSite {
	case "":
	case "Lax", "Strict", "None":
		b.WriteString("; SameSite=")
		b.WriteString(tc.SameSite)
	default:
		panic("httpx: SameSite không hợp lệ: " + tc.SameSite)
	}
	return b.String()
}

// maURIComponent = encodeURIComponent của JS trên chuỗi UTF-8: giữ
// A–Z a–z 0–9 - _ . ! ~ * ' ( ), còn lại thành %XX (hex HOA) theo từng byte.
// JWT và hex đi nguyên.
func maURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' ||
			strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}
