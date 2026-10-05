package jsbody

import (
	"bufio"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"strings"
	"unicode/utf8"
)

// giaiUTF8 giải byte thành chuỗi UTF-16 như bộ giải UTF-8 của Node
// (Buffer.toString('utf8'), StringDecoder; WHATWG Encoding §4 "UTF-8 decoder"):
// mỗi "maximal subpart" hỏng thành MỘT U+FFFD, byte làm hỏng chuỗi được đọc
// lại như byte mở đầu. Không theo utf8.DecodeRune hay strings.ToValidUTF8 của
// Go: "E2 82 41" ra một U+FFFD (Go đếm hai), "ED A0 80" ra ba (surrogate mã
// hoá UTF-8 không hợp lệ, không bao giờ thành surrogate lẻ). Không bỏ BOM.
func giaiUTF8(b []byte) []uint16 {
	out := make([]uint16, 0, len(b))
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			out = append(out, uint16(c))
			i++
			continue
		}
		var can int
		var cp rune
		duoi, tren := byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			can, cp = 1, rune(c&0x1F)
		case c >= 0xE0 && c <= 0xEF:
			can, cp = 2, rune(c&0x0F)
			if c == 0xE0 {
				duoi = 0xA0
			} else if c == 0xED {
				tren = 0x9F
			}
		case c >= 0xF0 && c <= 0xF4:
			can, cp = 3, rune(c&0x07)
			if c == 0xF0 {
				duoi = 0x90
			} else if c == 0xF4 {
				tren = 0x8F
			}
		default:
			out = append(out, 0xFFFD)
			i++
			continue
		}
		j := i + 1
		hong := false
		for range can {
			if j >= len(b) || b[j] < duoi || b[j] > tren {
				hong = true
				break
			}
			cp = cp<<6 | rune(b[j]&0x3F)
			duoi, tren = 0x80, 0xBF
			j++
		}
		i = j
		if hong {
			out = append(out, 0xFFFD)
			continue
		}
		if cp >= 0x10000 {
			cp -= 0x10000
			out = append(out, uint16(0xD800+(cp>>10)), uint16(0xDC00+(cp&0x3FF)))
		} else {
			out = append(out, uint16(cp))
		}
	}
	return out
}

// wtf8 mã hoá chuỗi UTF-16 (có thể hỏng) thành WTF-8: cặp surrogate đúng thứ
// tự thành ký tự 4 byte, surrogate lẻ thành 3 byte ED A0..BF xx.
func wtf8(u []uint16) string {
	b := make([]byte, 0, len(u))
	for i := 0; i < len(u); i++ {
		c := rune(u[i])
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			b = utf8.AppendRune(b, 0x10000+(c-0xD800)<<10+(rune(u[i+1])-0xDC00))
			i++
			continue
		}
		if c >= 0xD800 && c <= 0xDFFF {
			b = append(b, 0xED, 0x80|(byte(c>>6)&0x3F), 0x80|(byte(c)&0x3F))
			continue
		}
		b = utf8.AppendRune(b, c)
	}
	return string(b)
}

// ---------------------------------------------------------------------------
// Content-Type: content-type@1.0.5 parse + type-is@2.0.1 (byte header đọc
// theo latin1 như Node: mỗi byte là một ký tự).

// laTokenByte: ký tự của token theo RFC 7230 (TYPE_REGEXP, PARAM_REGEXP).
func laTokenByte(c byte) bool {
	switch {
	case c >= '0' && c <= '9', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		return true
	}
	return strings.IndexByte("!#$%&'*+.^_`|~-", c) >= 0
}

// trimJS: String.prototype.trim trên chuỗi latin1 — bỏ TAB, LF, VT, FF, CR,
// SP và NBSP (0xA0) ở hai đầu.
func trimJS(s string) string {
	laTrang := func(c byte) bool {
		return c == 0x09 || c == 0x0A || c == 0x0B || c == 0x0C || c == 0x0D || c == 0x20 || c == 0xA0
	}
	for s != "" && laTrang(s[0]) {
		s = s[1:]
	}
	for s != "" && laTrang(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

// thuongASCII hạ chữ A–Z; byte khác giữ nguyên. Đủ cho mọi phép so ở đây:
// không ký tự latin1 nào hạ thành chữ ASCII.
func thuongASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// phanTichContentType: contentType.parse(header) (lib/index.js:106-160) rồi
// typer.test của type-is. ok = false khi header rỗng hay parse ném lỗi —
// type-is khi đó trả false: thân không được parse (kể cả
// "application/json;" có chấm phẩy cuối). Trả type đã hạ chữ và tham số
// (tên hạ chữ, giá trị đã bỏ nháy và escape; tham số lặp: cái sau thắng).
func phanTichContentType(h string) (string, map[string]string, bool) {
	if h == "" {
		return "", nil, false
	}
	i := strings.IndexByte(h, ';')
	t := h
	if i >= 0 {
		t = h[:i]
	}
	t = trimJS(t)
	gach := strings.IndexByte(t, '/')
	if gach <= 0 || gach == len(t)-1 || strings.IndexByte(t[gach+1:], '/') >= 0 {
		return "", nil, false
	}
	for k := range len(t) {
		if k != gach && !laTokenByte(t[k]) {
			return "", nil, false
		}
	}
	thamSo := map[string]string{}
	for i >= 0 && i < len(h) {
		j, ten, gt, ok := khopThamSo(h, i)
		if !ok {
			return "", nil, false
		}
		thamSo[thuongASCII(ten)] = gt
		i = j
	}
	return thuongASCII(t), thamSo, true
}

// khopThamSo khớp PARAM_REGEXP đúng tại i:
// `; *(token) *= *("(qdtext|\\char)*"|token) *`.
func khopThamSo(h string, i int) (int, string, string, bool) {
	cach := func() {
		for i < len(h) && h[i] == ' ' {
			i++
		}
	}
	if h[i] != ';' {
		return 0, "", "", false
	}
	i++
	cach()
	d := i
	for i < len(h) && laTokenByte(h[i]) {
		i++
	}
	if i == d {
		return 0, "", "", false
	}
	ten := h[d:i]
	cach()
	if i >= len(h) || h[i] != '=' {
		return 0, "", "", false
	}
	i++
	cach()
	var gt string
	switch {
	case i < len(h) && h[i] == '"':
		i++
		var b []byte
		for {
			if i >= len(h) {
				return 0, "", "", false
			}
			c := h[i]
			if c == '"' {
				i++
				break
			}
			if c == '\\' {
				if i+1 >= len(h) || !(h[i+1] == 0x0B || h[i+1] >= 0x20) {
					return 0, "", "", false
				}
				b = append(b, h[i+1])
				i += 2
				continue
			}
			if !(c == 0x0B || c == 0x20 || c == 0x21 || (c >= 0x23 && c <= 0x5B) || (c >= 0x5D && c <= 0x7E) || c >= 0x80) {
				return 0, "", "", false
			}
			b = append(b, c)
			i++
		}
		gt = string(b)
	default:
		d := i
		for i < len(h) && laTokenByte(h[i]) {
			i++
		}
		if i == d {
			return 0, "", "", false
		}
		gt = h[d:i]
	}
	cach()
	return i, ten, gt, true
}

// laCharsetUTF8: charset (đã hạ chữ) qua được cả hai cửa của body-parser và
// iconv-lite 0.7.2 VÀ giải bằng UTF-8: isValidCharset (bắt đầu bằng "utf-",
// lib/types/json.js:84) rồi tên chuẩn hoá của iconv (_canonicalizeEncoding:
// bỏ ":dddd" cuối, bỏ mọi ký tự ngoài [0-9a-z]) là "utf8". Mọi tên "utf-*"
// khác mà iconv biết là utf16/utf16le/utf16be/utf32/utf32le/utf32be/utf7/
// utf7imap — Nest giải, Go trả 500 (ID-026); tên lạ ⇒ 415 ⇒ 500 ở cả hai.
func laCharsetUTF8(cs string) bool {
	if !strings.HasPrefix(cs, "utf-") {
		return false
	}
	if n := len(cs); n >= 5 && cs[n-5] == ':' && laChuSo(cs[n-4:]) {
		cs = cs[:n-5]
	}
	var b strings.Builder
	for k := range len(cs) {
		if c := cs[k]; (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') {
			b.WriteByte(c)
		}
	}
	return b.String() == "utf8"
}

func laChuSo(s string) bool {
	for k := range len(s) {
		if s[k] < '0' || s[k] > '9' {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Giải nén như zlib của Node (createGunzip, createInflate với tuỳ chọn mặc định).

// docGzip giải thân gzip vào ghi. Luật của node_zlib (đã đo, Node v24.15.0):
// các member nối tiếp được giải nối nhau; sau một member, hết dữ liệu ⇒ xong,
// byte kế là 0x00 ⇒ bỏ phần còn lại, byte khác ⇒ phải là member mới (hỏng ⇒
// lỗi). Thân rỗng ⇒ lỗi ("unexpected end of file"). Header tự đọc như zlib
// inflate: cờ dự trữ ⇒ lỗi, FEXTRA/FNAME/FCOMMENT dài bao nhiêu cũng nhận
// (compress/gzip của Go từ chối FNAME > 512 byte), FHCRC phải khớp CRC32 của
// header. Thân nén không giới hạn cỡ — trần 102400 chỉ tính sau giải nén.
func docGzip(r io.Reader, ghi io.Writer) error {
	br := bufio.NewReader(r)
	for member := 0; ; member++ {
		if member > 0 {
			b, err := br.Peek(1)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if b[0] == 0 {
				return nil
			}
		}
		if err := docHeaderGzip(br); err != nil {
			return err
		}
		crc := crc32.NewIEEE()
		dem := &demGhi{w: io.MultiWriter(ghi, crc)}
		fr := flate.NewReader(br)
		if _, err := io.Copy(dem, fr); err != nil {
			return loiGiaiNen(err)
		}
		var duoi [8]byte
		if _, err := io.ReadFull(br, duoi[:]); err != nil {
			return loiGiaiNen(err)
		}
		if binary.LittleEndian.Uint32(duoi[:4]) != crc.Sum32() {
			return loiDinhDang("jsbody: gzip sai CRC32 (incorrect data check)")
		}
		if binary.LittleEndian.Uint32(duoi[4:]) != uint32(dem.n) {
			return loiDinhDang("jsbody: gzip sai ISIZE (incorrect length check)")
		}
	}
}

func docHeaderGzip(br *bufio.Reader) error {
	crc := crc32.NewIEEE()
	doc := func(n int) ([]byte, error) {
		b := make([]byte, n)
		if _, err := io.ReadFull(br, b); err != nil {
			return nil, loiGiaiNen(err)
		}
		crc.Write(b)
		return b, nil
	}
	docDenNUL := func() error {
		for {
			c, err := br.ReadByte()
			if err != nil {
				return loiGiaiNen(err)
			}
			crc.Write([]byte{c})
			if c == 0 {
				return nil
			}
		}
	}
	h, err := doc(10)
	if err != nil {
		return err
	}
	if h[0] != 0x1F || h[1] != 0x8B {
		return loiDinhDang("jsbody: gzip sai magic (incorrect header check)")
	}
	if h[2] != 8 {
		return loiDinhDang("jsbody: gzip sai method (unknown compression method)")
	}
	co := h[3]
	if co&0xE0 != 0 {
		return loiDinhDang("jsbody: gzip có cờ dự trữ (unknown header flags set)")
	}
	if co&0x04 != 0 { // FEXTRA
		l, err := doc(2)
		if err != nil {
			return err
		}
		if _, err := doc(int(binary.LittleEndian.Uint16(l))); err != nil {
			return err
		}
	}
	if co&0x08 != 0 { // FNAME
		if err := docDenNUL(); err != nil {
			return err
		}
	}
	if co&0x10 != 0 { // FCOMMENT
		if err := docDenNUL(); err != nil {
			return err
		}
	}
	if co&0x02 != 0 { // FHCRC
		muon := uint16(crc.Sum32())
		var b [2]byte
		if _, err := io.ReadFull(br, b[:]); err != nil {
			return loiGiaiNen(err)
		}
		if binary.LittleEndian.Uint16(b[:]) != muon {
			return loiDinhDang("jsbody: gzip sai CRC header (header crc mismatch)")
		}
	}
	return nil
}

// docDeflate giải thân "deflate" (định dạng zlib, RFC 1950) như createInflate:
// sau khi luồng kết thúc và adler32 khớp, byte thừa bị bỏ qua (Node đẩy null
// khi zlib không nhận thêm input). Thân rỗng ⇒ lỗi. Cờ FDICT ⇒ lỗi (Node
// không có từ điển: Z_NEED_DICT); compress/zlib của Go lại nhận khi DICTID
// trùng adler32 của từ điển rỗng (= 1).
func docDeflate(r io.Reader, ghi io.Writer) error {
	br := bufio.NewReader(r)
	if h, err := br.Peek(2); err == nil && h[1]&0x20 != 0 {
		return errors.Join(errGiaiNen, errors.New("deflate có FDICT (Missing dictionary)"))
	}
	zr, err := zlib.NewReader(br)
	if err != nil {
		return loiGiaiNen(err)
	}
	if _, err := io.Copy(ghi, zr); err != nil {
		return loiGiaiNen(err)
	}
	return nil
}

// loiDinhDang: lỗi định dạng gzip mà zlib của Node cũng báo (Error, không
// phải SyntaxError) — bọc errGiaiNen như mọi lỗi giải nén.
func loiDinhDang(msg string) error { return errors.Join(errGiaiNen, errors.New(msg)) }

func loiGiaiNen(err error) error {
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	if errors.Is(err, errQuaLon) {
		return err
	}
	return errors.Join(errGiaiNen, err)
}

type demGhi struct {
	w io.Writer
	n int64
}

func (d *demGhi) Write(b []byte) (int, error) {
	n, err := d.w.Write(b)
	d.n += int64(n)
	return n, err
}
