package jsquery

import "unicode/utf8"

// isEmail là isEmail(s, {}) của validator 13.15.35 (lib/isEmail.js:66-170,
// lib/isFQDN.js, lib/isByteLength.js) mà @IsEmail({}) của class-validator
// 0.14.4 gọi, với option mặc định: allow_display_name, allow_ip_domain,
// domain_specific_validation tắt; allow_utf8_local_part, require_tld bật;
// không blacklist/whitelist host. Chạy trên đơn vị UTF-16 như chuỗi JS (spec
// SP2 §12.1 M5 "isEmail" bước 1–6):
//  1. dài hơn 254 đơn vị ⇒ false;
//  2. tách theo '@': domain là phần sau '@' CUỐI, user là phần trước (không
//     có '@' ⇒ user rỗng, domain là cả chuỗi);
//  3. isByteLength(user, max 64) rồi isByteLength(domain, max 254), ngắn mạch:
//     độ dài là số byte UTF-8 của encodeURI(s), và encodeURI NÉM URIError khi
//     s có surrogate lẻ ⇒ trả (false, ErrEmailURI). User quá 64 byte thì
//     domain không được đo: surrogate lẻ ở domain khi đó không ném;
//  4. laFQDN(domain);
//  5. user mở và đóng bằng '"' (một ký tự '"' vừa mở vừa đóng) ⇒ bỏ hai đầu
//     rồi khớp khopNhayKepUTF8;
//  6. còn lại tách user theo '.', mọi phần khớp khopPhanUserUTF8.
//
// Các regex của validator không có cờ u: mỗi đơn vị UTF-16 là một ký tự, cờ i
// chỉ gập hoa thường ASCII (Canonicalize không cho ký tự ngoài ASCII gập về
// ASCII; các lớp ngoài ASCII của bốn regex đã chứa trọn mọi ký tự có hoa
// thường), nên mỗi lớp viết lại thành phép so khoảng trên đơn vị.
func isEmail(u []uint16) (bool, error) {
	if len(u) > doDaiEmailToiDa {
		return false, nil
	}
	at := -1
	for i := len(u) - 1; i >= 0; i-- {
		if u[i] == '@' {
			at = i
			break
		}
	}
	user, domain := u[:max(at, 0)], u[at+1:]
	if n, err := soByteURI(user); err != nil {
		return false, err
	} else if n > 64 {
		return false, nil
	}
	if n, err := soByteURI(domain); err != nil {
		return false, err
	} else if n > 254 {
		return false, nil
	}
	if !laFQDN(domain) {
		return false, nil
	}
	if len(user) > 0 && user[0] == '"' && user[len(user)-1] == '"' {
		trong := user[1:] // user.slice(1, user.length - 1): user là '"' ⇒ rỗng
		if len(trong) > 0 {
			trong = trong[:len(trong)-1]
		}
		return khopNhayKepUTF8(trong), nil
	}
	for _, phan := range tachDonVi(user, '.') {
		if !khopPhanUserUTF8(phan) {
			return false, nil
		}
	}
	return true, nil
}

// doDaiEmailToiDa là defaultMaxEmailLength của validator (ignore_max_length
// tắt), tính theo đơn vị UTF-16 (str.length).
const doDaiEmailToiDa = 254

// soByteURI là encodeURI(s).split(/%..|./).length - 1 của isByteLength: mỗi
// %XX là một byte, ký tự encodeURI để nguyên là một byte, nên kết quả là số
// byte UTF-8 (cặp surrogate 4 byte). Surrogate lẻ ⇒ encodeURI ném ⇒
// ErrEmailURI, kể cả khi phần trước đã quá trần (encodeURI chạy trên cả chuỗi
// trước khi đếm).
func soByteURI(u []uint16) (int, error) {
	n := 0
	for i := 0; i < len(u); i++ {
		c := u[i]
		switch {
		case c < 0x80:
			n++
		case c < 0x800:
			n += 2
		case laSurrogateCao(c) && i+1 < len(u) && laSurrogateThap(u[i+1]):
			n += 4
			i++
		case laSurrogateCao(c) || laSurrogateThap(c):
			return 0, ErrEmailURI
		default:
			n += 3
		}
	}
	return n, nil
}

// laFQDN là isFQDN(domain, {require_tld: true, allow_underscores: false,
// ignore_max_length: false}) với các option còn lại mặc định
// (allow_trailing_dot, allow_numeric_tld, allow_wildcard tắt):
//   - ít nhất hai nhãn (tách theo '.');
//   - TLD khớp khopTLD, không chứa khoảng trắng JS (/\s/), không toàn chữ số;
//   - mọi nhãn: dài ≤ 63 đơn vị, khác rỗng, mọi đơn vị thuộc
//     [a-zA-Z0-9_-] hay ≥ U+00A1 (cặp surrogate qua được: a@😀.com), không
//     đơn vị fullwidth U+FF01–U+FF5E, không '-' ở đầu hay cuối, không '_'.
func laFQDN(d []uint16) bool {
	nhan := tachDonVi(d, '.')
	if len(nhan) < 2 {
		return false
	}
	tld := nhan[len(nhan)-1]
	if !khopTLD(tld) {
		return false
	}
	for _, c := range tld {
		if KhoangTrangJS(rune(c)) {
			return false
		}
	}
	if laToanChuSo(tld) {
		return false
	}
	return nhanFQDNHopLe(nhan)
}

// nhanFQDNHopLe là vòng parts.every của isFQDN (allow_underscores tắt,
// ignore_max_length tắt).
func nhanFQDNHopLe(nhan [][]uint16) bool {
	for _, p := range nhan {
		if len(p) > 63 || len(p) == 0 {
			return false
		}
		for _, c := range p {
			if !(laChuASCII(c) || laChuSoASCII(c) || c == '_' || c == '-' || c >= 0xA1) {
				return false
			}
			if c >= 0xFF01 && c <= 0xFF5E {
				return false
			}
			if c == '_' {
				return false
			}
		}
		if p[0] == '-' || p[len(p)-1] == '-' {
			return false
		}
	}
	return true
}

// khopTLD là regex TLD của isFQDN (cờ i, không u):
// ^([a-z U+00A1–U+00A8 U+00AA–U+D7FF U+F900–U+FDCF U+FDF0–U+FFEF]{2,}|xn[a-z0-9-]{2,})$.
// U+00A9 (©), surrogate (kể cả cặp: TLD emoji trượt), vùng riêng
// U+E000–U+F8FF, U+FDD0–U+FDEF, U+FFF0–U+FFFF và mọi ký tự ASCII không phải
// chữ đều nằm ngoài nhánh một; nhánh hai chỉ ASCII (U+212A KELVIN không gập về
// k vì cờ i không có u).
func khopTLD(t []uint16) bool {
	nhanhMot := len(t) >= 2
	for _, c := range t {
		if !(laChuASCII(c) || (c >= 0xA1 && c <= 0xA8) || (c >= 0xAA && c <= 0xD7FF) ||
			(c >= 0xF900 && c <= 0xFDCF) || (c >= 0xFDF0 && c <= 0xFFEF)) {
			nhanhMot = false
			break
		}
	}
	if nhanhMot {
		return true
	}
	if len(t) < 4 || (t[0] != 'x' && t[0] != 'X') || (t[1] != 'n' && t[1] != 'N') {
		return false
	}
	for _, c := range t[2:] {
		if !(laChuASCII(c) || laChuSoASCII(c) || c == '-') {
			return false
		}
	}
	return true
}

// khopPhanUserUTF8 là emailUserUtf8Part (cờ i, không u):
// ^[a-z0-9 ! # $ % & ' * + - / = ? ^ _ ` { | } ~ U+00A1–U+D7FF U+F900–U+FDCF U+FDF0–U+FFEF]+$.
// Surrogate (cả cặp: 😀@x.com trượt), U+00A0, U+007F–U+00A0, vùng riêng và
// ký tự đặc biệt khác của ASCII đều trượt.
func khopPhanUserUTF8(p []uint16) bool {
	if len(p) == 0 {
		return false
	}
	for _, c := range p {
		switch {
		case laChuASCII(c), laChuSoASCII(c):
		case c < 0x80 && kyTuUserASCII[c]:
		case c >= 0xA1 && c <= 0xD7FF, c >= 0xF900 && c <= 0xFDCF, c >= 0xFDF0 && c <= 0xFFEF:
		default:
			return false
		}
	}
	return true
}

// kyTuUserASCII: ký tự ASCII không phải chữ, số mà emailUserUtf8Part nhận.
var kyTuUserASCII = func() (b [0x80]bool) {
	for _, c := range "!#$%&'*+-/=?^_`{|}~" {
		b[c] = true
	}
	return b
}()

// khopNhayKepUTF8 là quotedEmailUserUtf8 (cờ i, không u) trên phần giữa hai
// dấu nháy: ^(A|B)*$ với A là một đơn vị thuộc laDonViNhayKep, B là '\' rồi một
// đơn vị thuộc laDonViThoat. '\' không thuộc A, nên mọi '\' mở một B: đọc từ
// trái sang là đủ (không cần quay lui).
func khopNhayKepUTF8(t []uint16) bool {
	for i := 0; i < len(t); i++ {
		if t[i] == '\\' {
			if i+1 >= len(t) || !laDonViThoat(t[i+1]) {
				return false
			}
			i++
			continue
		}
		if !laDonViNhayKep(t[i]) {
			return false
		}
	}
	return true
}

// laDonViNhayKep: [\s \x01-\x08 \x0b \x0c \x0e-\x1f \x7f \x21 \x23-\x5b
// \x5d-\x7e U+00A0–U+D7FF U+F900–U+FDCF U+FDF0–U+FFEF] — mọi thứ trừ NUL, '"',
// '\', U+0080–U+009F, surrogate, vùng riêng, U+FDD0–U+FDEF, U+FFF0–U+FFFF
// (khoảng trắng JS như \n, U+2028 thì qua nhờ \s).
func laDonViNhayKep(c uint16) bool {
	switch {
	case KhoangTrangJS(rune(c)):
		return true
	case c >= 0x01 && c <= 0x08, c == 0x0B, c == 0x0C, c >= 0x0E && c <= 0x1F, c == 0x7F, c == 0x21:
		return true
	case c >= 0x23 && c <= 0x5B, c >= 0x5D && c <= 0x7E:
		return true
	}
	return c >= 0xA0 && c <= 0xD7FF || c >= 0xF900 && c <= 0xFDCF || c >= 0xFDF0 && c <= 0xFFEF
}

// laDonViThoat: [\x01-\x09 \x0b \x0c \x0d-\x7f U+00A0–U+D7FF U+F900–U+FDCF
// U+FDF0–U+FFEF] — ký tự đứng sau '\' trong chuỗi nháy kép: không NUL, không
// '\n', không U+0080–U+009F, không surrogate.
func laDonViThoat(c uint16) bool {
	return c >= 0x01 && c <= 0x09 || c == 0x0B || c == 0x0C || c >= 0x0D && c <= 0x7F ||
		c >= 0xA0 && c <= 0xD7FF || c >= 0xF900 && c <= 0xFDCF || c >= 0xFDF0 && c <= 0xFFEF
}

func laChuASCII(c uint16) bool   { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func laChuSoASCII(c uint16) bool { return c >= '0' && c <= '9' }

// laToanChuSo là /^\d+$/ (\d không cờ u: chỉ 0–9).
func laToanChuSo(t []uint16) bool {
	if len(t) == 0 {
		return false
	}
	for _, c := range t {
		if !laChuSoASCII(c) {
			return false
		}
	}
	return true
}

func laSurrogateCao(c uint16) bool  { return c >= 0xD800 && c <= 0xDBFF }
func laSurrogateThap(c uint16) bool { return c >= 0xDC00 && c <= 0xDFFF }

// tachDonVi là String.prototype.split(sep) với sep một ký tự: luôn ít nhất một
// phần (chuỗi rỗng ⇒ [""]), các phần là lát con của u.
func tachDonVi(u []uint16, sep uint16) [][]uint16 {
	var ra [][]uint16
	dau := 0
	for i, c := range u {
		if c == sep {
			ra = append(ra, u[dau:i])
			dau = i + 1
		}
	}
	return append(ra, u[dau:])
}

// donViUTF16 giải chuỗi JS dạng WTF-8 (jsbody.Value.ChuoiWTF8: UTF-8 cộng
// surrogate lẻ mã hoá 3 byte ED A0..BF 80..BF) ra đơn vị UTF-16 như
// s.charCodeAt: ký tự ngoài BMP thành cặp surrogate, surrogate lẻ giữ nguyên.
// Byte hỏng khác (không tới được từ jsbody) thành MỘT U+FFFD mỗi byte, như
// quy ước của chuoijs.go.
func donViUTF16(s string) []uint16 {
	u := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
			u = append(u, 0xD000|uint16(s[i+1]&0x3F)<<6|uint16(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r >= 0x10000 {
			r -= 0x10000
			u = append(u, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		} else {
			u = append(u, uint16(r))
		}
		i += n
	}
	return u
}

// doDaiIsLengthUTF16 là độ dài của validator.isLength (lib/isLength.js:23-25)
// trên đơn vị UTF-16: str.length trừ số lần khớp (quét không chồng lấn, từ
// trái) của /[^U+FE0F U+FE0E][U+FE0F U+FE0E]/g và của /[U+D800–U+DBFF][U+DC00–U+DFFF]/g.
// Bằng DoDaiIsLength trên chuỗi UTF-8 hợp lệ; khác ở surrogate lẻ, mà
// DoDaiIsLength (duyệt rune của Go) đếm thành ba U+FFFD, còn isLength đếm là
// một đơn vị.
func doDaiIsLengthUTF16(u []uint16) int {
	n := len(u)
	laSelector := func(c uint16) bool { return c == 0xFE0E || c == 0xFE0F }
	for i := 0; i+1 < len(u); {
		if !laSelector(u[i]) && laSelector(u[i+1]) {
			n--
			i += 2
			continue
		}
		i++
	}
	for i := 0; i+1 < len(u); {
		if laSurrogateCao(u[i]) && laSurrogateThap(u[i+1]) {
			n--
			i += 2
			continue
		}
		i++
	}
	return n
}
