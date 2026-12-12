// Package sanitize port sanitize-html@2.17.4 (htmlparser2@10.1.0,
// entities@7.0.1) đúng với hai cấu hình Nest dùng trong
// src/common/sanitize/sanitize.ts: Plain (bỏ mọi thẻ) và Rich (giữ vài thẻ
// định dạng). Đầu ra phải khớp từng byte vì nó được lưu vào DB; corpus đối
// chiếu với Node nằm ở testdata/corpus.jsonl (sinh bằng
// scripts/sanitize/sinh-corpus.mjs).
package sanitize

import (
	"strings"
	"unicode"
)

// Plain = sanitizePlainText: bỏ toàn bộ HTML rồi trim kiểu JS.
func Plain(s string) string { return jsTrim(run(s, false)) }

// Rich = sanitizeRichText: giữ b,i,em,strong,a,p,br,ul,ol,li,h2,h3,
// blockquote,code; <a> chỉ giữ href/title/rel/target, href chỉ http/https/
// mailto, luôn ép rel="noopener noreferrer" target="_blank".
func Rich(s string) string { return jsTrim(run(s, true)) }

var richTags = set("b", "i", "em", "strong", "a", "p", "br", "ul", "ol", "li", "h2", "h3", "blockquote", "code")
var richAAttrs = set("href", "title", "rel", "target")
var nonTextTags = set("script", "style", "textarea", "option", "xmp")
var selfClosing = set("img", "br", "hr", "area", "base", "basefont", "input", "link", "meta")
var richSchemes = set("http", "https", "mailto")

type sanitizer struct {
	rich          bool
	result        strings.Builder
	depth         int
	stack         []string
	skipMap       map[int]bool
	skipText      bool
	skipTextDepth int
}

func run(html string, rich bool) string {
	s := &sanitizer{rich: rich, skipMap: map[int]bool{}}
	p := newParser(s)
	p.t.write(html)
	p.t.end()
	return s.result.String()
}

func (s *sanitizer) tagAllowed(name string) bool { return s.rich && richTags[name] }

func (s *sanitizer) onopentag(name string, attribs *attrList, _ bool) {
	if s.skipText {
		s.skipTextDepth++
		return
	}
	s.stack = append(s.stack, name)

	if s.rich && name == "a" {
		// transformTags.a: {...attribs, rel, target}
		attribs.set("rel", "noopener noreferrer")
		attribs.set("target", "_blank")
	}

	skip := false
	if !s.tagAllowed(name) {
		skip = true
		s.skipMap[s.depth] = true
		if nonTextTags[name] {
			s.skipText = true
			s.skipTextDepth = 1
		}
	}
	s.depth++
	if skip {
		return
	}
	s.result.WriteString("<" + name)
	if name == "a" {
		for _, a := range attribs.keys {
			v := attribs.vals[a]
			if !validAttrName(a) {
				continue
			}
			// href/title/rel/target đều thuộc nonBooleanAttributes: rỗng là bỏ.
			if v == "" {
				continue
			}
			if !richAAttrs[a] {
				continue
			}
			if a == "href" && naughtyHref(v) {
				continue
			}
			s.result.WriteString(" " + a + `="` + escapeHTML(v, true) + `"`)
		}
	}
	if selfClosing[name] {
		s.result.WriteString(" />")
	} else {
		s.result.WriteString(">")
	}
}

func (s *sanitizer) ontext(text string) {
	if s.skipText {
		return
	}
	tag := ""
	if len(s.stack) > 0 {
		tag = s.stack[len(s.stack)-1]
	}
	switch tag {
	case "script", "style", "textarea", "xmp":
		s.result.WriteString(text)
	default:
		s.result.WriteString(escapeHTML(text, false))
	}
}

func (s *sanitizer) onclosetag(name string, _ bool) {
	if s.skipText {
		s.skipTextDepth--
		if s.skipTextDepth == 0 {
			s.skipText = false
		} else {
			return
		}
	}
	if len(s.stack) == 0 {
		return
	}
	top := s.stack[len(s.stack)-1]
	if top != name {
		return
	}
	s.stack = s.stack[:len(s.stack)-1]
	s.skipText = false
	s.depth--
	if s.skipMap[s.depth] {
		delete(s.skipMap, s.depth)
		return
	}
	if selfClosing[name] {
		return
	}
	s.result.WriteString("</" + name + ">")
}

// VALID_HTML_ATTRIBUTE_NAME = /^[^\0\t\n\f\r /<=>]+$/
func validAttrName(a string) bool {
	if a == "" {
		return false
	}
	return !strings.ContainsAny(a, "\x00\t\n\f\r /<=>")
}

// escapeHtml với parser.decodeEntities = true: bước regex thứ hai không còn
// tác dụng vì mọi & đã thành &amp;.
func escapeHTML(s string, quote bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			if quote {
				b.WriteString("&quot;")
			} else {
				b.WriteByte(c)
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// launder@1.7.1 naughtyHref với allowedSchemes http/https/mailto,
// allowProtocolRelative = true.
func naughtyHref(href string) bool {
	href = cleanHref(href)
	// /^([a-zA-Z][a-zA-Z0-9.\-+]*):/
	if len(href) > 0 && isASCIIAlpha(int(href[0])) {
		i := 1
		for i < len(href) {
			c := int(href[i])
			if isASCIIAlnum(c) || c == '.' || c == '-' || c == '+' {
				i++
				continue
			}
			break
		}
		if i < len(href) && href[i] == ':' {
			return !richSchemes[strings.ToLower(href[:i])]
		}
	}
	return false // không scheme hoặc protocol-relative (được phép)
}

func cleanHref(href string) string {
	var b strings.Builder
	for i := 0; i < len(href); i++ {
		if href[i] > 0x20 {
			b.WriteByte(href[i])
		}
	}
	href = b.String()
	for {
		first := strings.Index(href, "<!--")
		if first == -1 {
			break
		}
		rel := strings.Index(href[first+4:], "-->")
		if rel == -1 {
			break
		}
		last := first + 4 + rel
		href = href[:first] + href[last+3:]
	}
	return href
}

// jsTrim = String.prototype.trim: WhiteSpace (TAB, VT, FF, SP, NBSP, FEFF,
// Zs) và LineTerminator (LF, CR, LS, PS). Khác unicode.IsSpace ở U+0085 và
// U+FEFF.
func jsTrim(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0xFEFF, 0x2028, 0x2029:
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

// jsLower xấp xỉ String.prototype.toLowerCase cho tên thẻ/thuộc tính
// (khác strings.ToLower ở U+0130). Sigma cuối từ còn khác nhưng các tên đó
// không bao giờ được phép nên không ảnh hưởng đầu ra.
func jsLower(s string) string {
	if strings.ContainsRune(s, 0x130) {
		s = strings.ReplaceAll(s, "\u0130", "i\u0307")
	}
	return strings.ToLower(s)
}
