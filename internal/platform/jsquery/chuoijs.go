package jsquery

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chuỗi theo JS (spec SP1 §13.2 "Chuỗi theo JS", S37): lớp ký tự, trim, tách
// từ, độ dài và hạ chữ mà NestJS áp lên `q` của /search/suggest và /search,
// đúng như V8 của Node v24.15.0 (ICU 78.2, Unicode 17.0). Bảng lấy từ
// unicode_v8.go, do scripts/probe/p-js-unicode.mjs sinh từ chính V8; test so
// với testdata/unicode-v8.jsonl của cùng lần sinh.
//
// KHÔNG dùng cho `q`: \s hay \p{L} của regexp (Go 1.25 là Unicode 15.0: \s
// thiếu 20 khoảng trắng của JS, \p{L}\p{N} từ chối 9 661 code point V8 nhận),
// unicode.IsSpace (nhận U+0085, từ chối U+FEFF), strings.ToLower (U+0130,
// không có sigma cuối) hay cases.Lower (chữ Unicode 16/17, Final_Sigma sau ký
// tự vừa Cased vừa Case_Ignorable).
//
// Chuỗi JS không bao giờ chứa byte UTF-8 hỏng (querystring đã thay bằng
// U+FFFD); chuỗi Go thì có thể, khi client gửi byte ≥ 0x80 thô (Node trả 400
// ở tầng HTTP parser, ID-010). Các hàm dưới coi mỗi byte hỏng như MỘT U+FFFD:
// không thuộc lớp nào, đếm là một ký tự. ToLowerJS giữ nguyên byte đó.
//
// Tên file là chuoijs.go, không phải chuoi_js.go như spec §13.2 viết: hậu tố
// "_js.go" là ràng buộc build GOOS=js, file đó bị bỏ khi build cho linux.

// KhoangTrangJS là /^\s$/u của V8: WhiteSpace + LineTerminator của
// ECMAScript, 25 code point — \t \n \v \f \r, U+0020, U+00A0, U+1680,
// U+2000–U+200A, U+2028, U+2029, U+202F, U+205F, U+3000, U+FEFF. Cũng là tập
// mà String.prototype.trim cắt và Number() bỏ qua ở hai đầu (probe tự kiểm).
func KhoangTrangJS(r rune) bool { return unicode.Is(bangKhoangTrang, r) }

// ChuHoacSoJS là /^[\p{L}\p{N}]$/u của V8.
func ChuHoacSoJS(r rune) bool { return unicode.Is(bangChuHoacSo, r) }

// QueryAnToan là SAFE_QUERY_REGEX /^[\p{L}\p{N}\s\-_.,]+$/u của DTO search
// (dto/search-suggest.dto.ts, dto/search-query.dto.ts): chuỗi KHÁC RỖNG, mọi
// code point là chữ, số, khoảng trắng JS hay một trong - _ . , — dấu tổ hợp
// (\p{M}: tiếng Việt NFD, U+FE0F) và U+200B, U+180E, U+0085 đều trượt.
func QueryAnToan(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r == '-', r == '_', r == '.', r == ',':
		case ChuHoacSoJS(r), KhoangTrangJS(r):
		default:
			return false
		}
	}
	return true
}

// TrimJS là String.prototype.trim: cắt KhoangTrangJS ở hai đầu.
func TrimJS(s string) string { return strings.TrimFunc(s, KhoangTrangJS) }

// TachTuJS là s.trim().split(/\s+/).filter(Boolean): các đoạn khác rỗng giữa
// những dãy KhoangTrangJS. Không có từ nào ⇒ slice rỗng non-nil ([] của JS).
func TachTuJS(s string) []string {
	ra := strings.FieldsFunc(s, KhoangTrangJS)
	if ra == nil {
		return []string{}
	}
	return ra
}

// DoDaiIsLength là độ dài mà validator.isLength (validator 13.15.35,
// lib/isLength.js:23-25) dùng cho @MinLength/@MaxLength của class-validator:
// số đơn vị UTF-16, trừ số cặp surrogate, trừ số lần khớp của regex (không cờ
// u) "một đơn vị không phải U+FE0E/U+FE0F rồi tới U+FE0E hoặc U+FE0F".
//
// Mỗi cặp surrogate là một code point ngoài BMP, nên số đơn vị UTF-16 trừ số
// cặp surrogate đúng bằng số code point: 26 × U+1D400 dài 26 (52 đơn vị
// UTF-16) nên qua MaxLength(50). Regex selector quét không chồng lấn, nhưng
// đơn vị đầu của một lần khớp không bao giờ là đơn vị cuối của lần trước (một
// bên là selector, một bên không), nên số lần khớp = số chỗ một selector đứng
// NGAY SAU một đơn vị không phải selector: 'a' + 70 × U+FE0F dài 70, trượt
// MaxLength(64). Đơn vị đứng trước có thể là nửa thấp của cặp surrogate
// (U+1D400 U+FE0F dài 1).
func DoDaiIsLength(s string) int {
	n := 0
	truocLaSelector := true // chưa có đơn vị nào đứng trước: không ghép được
	for _, r := range s {
		laSelector := r == 0xFE0E || r == 0xFE0F
		if !laSelector || truocLaSelector {
			n++
		}
		truocLaSelector = laSelector
	}
	return n
}

const (
	sigmaHoa    = 0x03A3 // Σ
	sigmaThuong = 0x03C3 // σ
	sigmaCuoi   = 0x03C2 // ς
)

// ToLowerJS là String.prototype.toLowerCase của V8 (ICU u_strToLower, locale
// gốc): mỗi code point hạ theo haChuMotMa/haChuNhieuMa (kể cả U+0130 → i +
// U+0307), riêng Σ theo luật Final_Sigma như ICU — hạ thành ς khi có chữ
// Cased đứng trước và KHÔNG có chữ Cased đứng sau, trong đó khi tìm chữ
// đứng trước/sau thì bỏ qua ký tự Case_Ignorable, xét Case_Ignorable TRƯỚC
// Cased (ký tự vừa Cased vừa Case_Ignorable như ʰ bị bỏ qua: 'ʰΣ' → 'ʰσ').
// Ngữ cảnh là chuỗi GỐC, không phải chuỗi đã hạ.
//
// Chuỗi ASCII không có chữ hoa được trả nguyên, không cấp phát.
func ToLowerJS(s string) string {
	i := 0
	for i < len(s) && s[i] < utf8.RuneSelf && (s[i] < 'A' || s[i] > 'Z') {
		i++
	}
	if i == len(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:i])
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			b.WriteByte(s[i])
		} else if r == sigmaHoa {
			if coCasedTruoc(s[:i]) && !coCasedSau(s[i+n:]) {
				b.WriteRune(sigmaCuoi)
			} else {
				b.WriteRune(sigmaThuong)
			}
		} else if ds, co := haChuNhieuMa[r]; co {
			for _, x := range ds {
				b.WriteRune(x)
			}
		} else {
			b.WriteRune(haChuMotMaCua(r))
		}
		i += n
	}
	return b.String()
}

// haChuMotMaCua tra haChuMotMa (sắp theo lo); không có dải nào ⇒ chính r.
func haChuMotMaCua(r rune) rune {
	if r < 'A' {
		return r
	}
	if r <= 'Z' {
		return r + ('a' - 'A')
	}
	if r < utf8.RuneSelf {
		return r
	}
	i := sort.Search(len(haChuMotMa), func(i int) bool { return haChuMotMa[i].hi >= r })
	if i == len(haChuMotMa) {
		return r
	}
	d := haChuMotMa[i]
	if r < d.lo || (r-d.lo)%d.buoc != 0 {
		return r
	}
	return r + d.lech
}

// coCasedTruoc: đi lùi từ cuối s, bỏ qua Case_Ignorable; ký tự đầu tiên còn
// lại là Cased thì true. Hết chuỗi ⇒ false.
func coCasedTruoc(s string) bool {
	for s != "" {
		r, n := utf8.DecodeLastRuneInString(s)
		if !unicode.Is(bangCaseIgnorable, r) {
			return unicode.Is(bangCased, r)
		}
		s = s[:len(s)-n]
	}
	return false
}

// coCasedSau: như coCasedTruoc nhưng đi tới từ đầu s.
func coCasedSau(s string) bool {
	for s != "" {
		r, n := utf8.DecodeRuneInString(s)
		if !unicode.Is(bangCaseIgnorable, r) {
			return unicode.Is(bangCased, r)
		}
		s = s[n:]
	}
	return false
}
