package sanitize

import (
	"strings"
	"unicode/utf8"
)

// Port Parser của htmlparser2@10.1.0 (dist/esm/Parser.js), chế độ HTML, các
// callback gọi thẳng vào sanitizer.

var formTags = set("input", "option", "optgroup", "select", "button", "datalist", "textarea")
var pTag = set("p")
var tableSectionTags = set("thead", "tbody")
var ddtTags = set("dd", "dt")
var rtpTags = set("rt", "rp")

var openImpliesClose = map[string]map[string]bool{
	"tr": set("tr", "th", "td"), "th": set("th"), "td": set("thead", "th", "td"),
	"body": set("head", "link", "script"), "li": set("li"),
	"p": pTag, "h1": pTag, "h2": pTag, "h3": pTag, "h4": pTag, "h5": pTag, "h6": pTag,
	"select": formTags, "input": formTags, "output": formTags, "button": formTags,
	"datalist": formTags, "textarea": formTags,
	"option": set("option"), "optgroup": set("optgroup", "option"),
	"dd": ddtTags, "dt": ddtTags,
	"address": pTag, "article": pTag, "aside": pTag, "blockquote": pTag, "details": pTag,
	"div": pTag, "dl": pTag, "fieldset": pTag, "figcaption": pTag, "figure": pTag,
	"footer": pTag, "form": pTag, "header": pTag, "hr": pTag, "main": pTag, "nav": pTag,
	"ol": pTag, "pre": pTag, "section": pTag, "table": pTag, "ul": pTag,
	"rt": rtpTags, "rp": rtpTags, "tbody": tableSectionTags, "tfoot": tableSectionTags,
}

var voidElements = set("area", "base", "basefont", "br", "col", "command", "embed", "frame",
	"hr", "img", "input", "isindex", "keygen", "link", "meta", "param", "source", "track", "wbr")
var foreignContextElements = set("math", "svg")
var htmlIntegrationElements = set("mi", "mo", "mn", "ms", "mtext", "annotation-xml",
	"foreignobject", "desc", "title")

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// attrList giữ thứ tự chèn như object JS (khoá dạng số nguyên không quan
// trọng ở đây vì không bao giờ được phép xuất ra).
type attrList struct {
	keys []string
	vals map[string]string
}

func newAttrList() *attrList { return &attrList{vals: map[string]string{}} }

func (a *attrList) has(k string) bool { _, ok := a.vals[k]; return ok }
func (a *attrList) set(k, v string) {
	if !a.has(k) {
		a.keys = append(a.keys, k)
	}
	a.vals[k] = v
}

type parser struct {
	t              *tokenizer
	cbs            *sanitizer
	tagname        string
	attribname     string
	attribvalue    strings.Builder
	attribs        *attrList
	stack          []string // stack[0] là thẻ trong cùng (JS unshift)
	foreignContext []bool
}

func newParser(cbs *sanitizer) *parser {
	p := &parser{cbs: cbs, foreignContext: []bool{false}}
	p.t = newTokenizer(p)
	return p
}

// slice theo đúng String.prototype.slice: htmlparser2 có lúc gọi với
// sectionStart = -1 (vd "a</b xyz" cho ra "az"), nghĩa là lấy một đơn vị
// UTF-16 cuối. Ký tự ngoài BMP khi đó chỉ còn nửa cặp surrogate, mà khi ghi
// ra UTF-8 sẽ thành U+FFFD.
func (p *parser) slice(start, end int) string {
	buf := p.t.buffer
	n := len(buf)
	if end > n {
		end = n
	}
	if start == -1 && n > 0 {
		r, size := utf8.DecodeLastRuneInString(buf)
		if end != n {
			return ""
		}
		if r > 0xFFFF {
			return "\uFFFD"
		}
		start = n - size
	}
	if start < 0 {
		start = 0
	}
	if start >= end {
		return ""
	}
	return buf[start:end]
}

func (p *parser) ontext(start, end int) { p.cbs.ontext(p.slice(start, end)) }

func (p *parser) ontextentity(s string, _ int) { p.cbs.ontext(s) }

func isVoid(name string) bool { return voidElements[name] }

func (p *parser) onopentagname(start, end int) {
	p.emitOpenTag(jsLower(p.slice(start, end)))
}

func (p *parser) unshiftStack(name string) { p.stack = append([]string{name}, p.stack...) }
func (p *parser) shiftStack() string {
	n := p.stack[0]
	p.stack = p.stack[1:]
	return n
}
func (p *parser) unshiftFC(v bool) { p.foreignContext = append([]bool{v}, p.foreignContext...) }
func (p *parser) shiftFC() {
	if len(p.foreignContext) > 0 {
		p.foreignContext = p.foreignContext[1:]
	}
}
func (p *parser) fc0() bool { return len(p.foreignContext) > 0 && p.foreignContext[0] }

func (p *parser) emitOpenTag(name string) {
	p.tagname = name
	if implies, ok := openImpliesClose[name]; ok {
		for len(p.stack) > 0 && implies[p.stack[0]] {
			el := p.shiftStack()
			p.cbs.onclosetag(el, true)
		}
	}
	if !isVoid(name) {
		p.unshiftStack(name)
		if foreignContextElements[name] {
			p.unshiftFC(true)
		} else if htmlIntegrationElements[name] {
			p.unshiftFC(false)
		}
	}
	p.attribs = newAttrList()
}

func (p *parser) endOpenTag(isImplied bool) {
	if p.attribs != nil {
		p.cbs.onopentag(p.tagname, p.attribs, isImplied)
		p.attribs = nil
	}
	if isVoid(p.tagname) {
		p.cbs.onclosetag(p.tagname, true)
	}
	p.tagname = ""
}

func (p *parser) onopentagend(_ int) { p.endOpenTag(false) }

func (p *parser) onclosetag(start, end int) {
	name := jsLower(p.slice(start, end))
	if foreignContextElements[name] || htmlIntegrationElements[name] {
		p.shiftFC()
	}
	if !isVoid(name) {
		pos := -1
		for i, s := range p.stack {
			if s == name {
				pos = i
				break
			}
		}
		if pos != -1 {
			for i := 0; i <= pos; i++ {
				el := p.shiftStack()
				p.cbs.onclosetag(el, i != pos)
			}
		} else if name == "p" {
			p.emitOpenTag("p")
			p.closeCurrentTag(true)
		}
	} else if name == "br" {
		p.cbs.onopentag("br", newAttrList(), true)
		p.cbs.onclosetag("br", false)
	}
}

func (p *parser) onselfclosingtag(end int) {
	if p.fc0() {
		p.closeCurrentTag(false)
	} else {
		p.onopentagend(end)
	}
}

func (p *parser) closeCurrentTag(isOpenImplied bool) {
	name := p.tagname
	p.endOpenTag(isOpenImplied)
	if len(p.stack) > 0 && p.stack[0] == name {
		p.cbs.onclosetag(name, !isOpenImplied)
		p.shiftStack()
	}
}

func (p *parser) onattribname(start, end int) {
	p.attribname = jsLower(p.slice(start, end))
}

func (p *parser) onattribdata(start, end int) { p.attribvalue.WriteString(p.slice(start, end)) }

func (p *parser) onattribentity(s string) { p.attribvalue.WriteString(s) }

func (p *parser) onattribend(_ quoteType, _ int) {
	if p.attribs != nil && !p.attribs.has(p.attribname) {
		p.attribs.set(p.attribname, p.attribvalue.String())
	}
	p.attribvalue.Reset()
}

// Khai báo, processing instruction, comment, CDATA: sanitize-html không đăng
// ký callback tương ứng nên chỉ cần nuốt đi.
func (p *parser) ondeclaration(_, _ int)           {}
func (p *parser) onprocessinginstruction(_, _ int) {}
func (p *parser) oncomment(_, _, _ int)            {}
func (p *parser) oncdata(_, _, _ int)              {}

func (p *parser) onend() {
	for _, el := range p.stack {
		p.cbs.onclosetag(el, true)
	}
}
