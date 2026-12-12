// internal/catalog/product/slug.go
package product

import (
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// errSlugSurrogate: slug() ném "slug() received a malformed string with lone
// surrogates" (isWellFormed) ⇒ Nest 500.
var errSlugSurrogate = errors.New("product: slug(): chuỗi có surrogate lẻ")

// slugSanPham = generateProductSlug(name, id) (helpers/slug.helper.ts): base =
// slug(name, {mode: 'rfc3986'}); tail = 12 hex cuối của id; base rỗng ⇒ tail.
// name là chuỗi WTF-8 (surrogate lẻ ⇒ errSlugSurrogate).
func slugSanPham(name string, id uuid.UUID) (string, error) {
	base, err := slugRFC3986(name)
	if err != nil {
		return "", err
	}
	s := id.String()
	tail := s[len(s)-12:]
	if base == "" {
		return tail, nil
	}
	return base + "-" + tail, nil
}

// slugRFC3986 = slug(s, {mode: 'rfc3986'}) của slug@11.0.1: slugify, rỗng ⇒
// slugify(base64 UTF-8 của s) (fallback mặc định true).
func slugRFC3986(s string) (string, error) {
	if !utf8.ValidString(s) { // WTF-8 không phải UTF-8 ⇔ có surrogate lẻ
		return "", errSlugSurrogate
	}
	kq := slugify(s)
	if kq == "" {
		kq = slugify(base64.StdEncoding.EncodeToString([]byte(s)))
	}
	return kq, nil
}

// slugify duyệt TỪNG đơn vị UTF-16 như string[i] của JS: khớp multicharmap dài
// nhất trước (substr), rồi charmap (giá trị thay '-' đầu bằng ' ' — không giá
// trị nào có '-'), '-' ⇒ ' ', ký tự ngoài /[\w\s\-.~]/ bị bỏ (nửa surrogate
// của ký tự ngoài BMP cũng vậy). Rồi trim, /\s+/g ⇒ '-', toLowerCase (lúc đó
// chỉ còn ASCII).
func slugify(s string) string {
	u := utf16.Encode([]rune(s))
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		khop := false
		for _, n := range slugDoDaiMulti {
			if i+n > len(u) {
				continue
			}
			if v, co := slugMulticharmap[chuoiBMP(u[i:i+n])]; co {
				i += n - 1
				b.WriteString(v)
				khop = true
				break
			}
		}
		if khop {
			continue
		}
		c := u[i]
		switch v, co := slugCharmap[c]; {
		case co:
			b.WriteString(v)
		case c == '-':
			b.WriteByte(' ')
		case c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '~'):
			b.WriteByte(byte(c))
		case (c < 0xD800 || c > 0xDFFF) && jsquery.KhoangTrangJS(rune(c)):
			b.WriteRune(rune(c))
		}
	}
	kq := jsquery.TrimJS(b.String())
	kq = strings.Join(strings.FieldsFunc(kq, jsquery.KhoangTrangJS), "-")
	return strings.ToLower(kq)
}

// chuoiBMP: dãy đơn vị thành chuỗi Go; có nửa surrogate ⇒ "" (mọi khoá
// multicharmap đều BMP nên không khớp).
func chuoiBMP(u []uint16) string {
	for _, c := range u {
		if c >= 0xD800 && c <= 0xDFFF {
			return ""
		}
	}
	return string(utf16.Decode(u))
}
