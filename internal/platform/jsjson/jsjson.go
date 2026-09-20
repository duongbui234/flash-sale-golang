// Package jsjson chuẩn hoá văn bản JSON về đúng byte mà
// JSON.stringify(JSON.parse(raw)) của V8 cho ra (spec SP1 §11.B
// "Serialization"; KS1b mảng detail §3.2).
//
// Vì sao cần: Prisma trả cột jsonb qua JSON.parse, express res.json phát lại
// bằng JSON.stringify. Hai bước đó ĐỔI văn bản PG in ra:
//   - object: key là "chỉ số mảng" bị đẩy lên đầu, tăng dần theo số
//     ({"a":…,"10":…} ra {"10":…,"a":…}) — khác thứ tự jsonb của PG (ngắn
//     trước, rồi theo byte);
//   - số đi qua double: 1.0 ra 1, 1000000000000000000000 ra 1e+21.
//
// Chuyển thẳng []byte của PG (json.RawMessage) thì khớp dữ liệu dev hôm nay
// nhưng lệch ngay khi seller lưu một key dạng số nguyên hay một giá trị 1.0
// (DTO của Nest chỉ @IsObject). Route detail là route đầu tiên trả jsonb
// (skuAttributes, skus[].attributes); lát 1c (listing) dùng lại.
//
// Giá trị kỳ vọng của test lấy từ Node THẬT: scripts/probe/p-jsjson.mjs.
//
// Trên dây, DTO mang kết quả ở dạng json.RawMessage và đi qua json.Marshal
// của httpx: encoding/json escape thêm <, >, &, U+2028, U+2029 (ID-009). Thứ
// tự key và số thì giữ nguyên.
package jsjson

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"
)

// DoSauToiDa là số tầng mảng/object lồng nhau tối đa. Quá ngưỡng thì trả lỗi
// thay vì để đệ quy tràn stack. Cùng con số với encoding/json.
const DoSauToiDa = 10000

// chiSoMangToiDa là chỉ số mảng lớn nhất của ECMAScript: 2^32 − 2. Key
// "4294967295" KHÔNG phải chỉ số mảng, giữ thứ tự xuất hiện (đã probe).
const chiSoMangToiDa = 1<<32 - 2

// Normalize trả JSON tương đương JSON.stringify(JSON.parse(raw)) của V8:
//   - object: key là "chỉ số mảng" (số nguyên 0…2^32−2, không số 0 đứng đầu)
//     lên trước, tăng dần theo số; key còn lại giữ thứ tự xuất hiện; key trùng
//     thì giá trị sau thắng, vị trí theo lần xuất hiện đầu;
//   - number: qua float64 rồi in theo Number.prototype.toString (1.0→1,
//     1e21→1e+21, -0→0, giữ biểu diễn ngắn nhất); tràn double (1e400) là
//     Infinity, JSON.stringify in null;
//   - string: escape theo JSON.stringify (", \, \b\f\n\r\t, control còn lại →
//     \u00xx chữ thường; KHÔNG escape <, >, &, /, U+2028/2029; surrogate lẻ →
//     \udxxx; cặp surrogate escape → ký tự thật);
//   - không khoảng trắng.
//
// raw nil (cột jsonb NULL: pgx quét ra []byte nil) ⇒ "null", như Prisma trả
// null. raw KHÁC nil mà rỗng thì lỗi như JSON.parse(""): PG không bao giờ trả
// jsonb rỗng, nên đó là lỗi của bên gọi, không được lặng lẽ thành null. raw
// không phải JSON theo JSON.parse (RFC 8259, không BOM), không phải UTF-8 hợp
// lệ, hoặc lồng sâu hơn DoSauToiDa ⇒ lỗi. Kết quả là vùng nhớ mới, không dùng
// chung với raw.
func Normalize(raw []byte) (json.RawMessage, error) {
	if raw == nil {
		return json.RawMessage("null"), nil
	}
	if !utf8.Valid(raw) {
		return nil, errors.New("jsjson: không phải UTF-8 hợp lệ")
	}
	p := &boDoc{src: raw, out: make([]byte, 0, len(raw))}
	p.boTrang()
	if err := p.giaTri(0); err != nil {
		return nil, err
	}
	p.boTrang()
	if p.pos != len(p.src) {
		return nil, p.loi("thừa dữ liệu sau giá trị")
	}
	return p.out, nil
}

// boDoc đọc src một lượt và ghi thẳng dạng chuẩn vào out. tmp là vùng đệm
// giải mã chuỗi, dùng lại giữa các lần gọi.
type boDoc struct {
	src []byte
	pos int
	out []byte
	tmp []byte
}

func (p *boDoc) loi(msg string) error {
	return fmt.Errorf("jsjson: %s tại byte %d", msg, p.pos)
}

// boTrang bỏ khoảng trắng của JSON: đúng bốn ký tự, không có BOM hay NBSP.
func (p *boDoc) boTrang() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *boDoc) giaTri(sau int) error {
	if p.pos >= len(p.src) {
		return p.loi("hết dữ liệu khi chờ giá trị")
	}
	switch c := p.src[p.pos]; {
	case c == '{':
		return p.object(sau)
	case c == '[':
		return p.mang(sau)
	case c == '"':
		if err := p.chuoi(); err != nil {
			return err
		}
		p.out = themChuoi(p.out, p.tmp)
		return nil
	case c == '-' || (c >= '0' && c <= '9'):
		return p.so()
	case c == 't':
		return p.literal("true")
	case c == 'f':
		return p.literal("false")
	case c == 'n':
		return p.literal("null")
	}
	return p.loi("ký tự không mong đợi")
}

func (p *boDoc) literal(s string) error {
	if len(p.src)-p.pos < len(s) || string(p.src[p.pos:p.pos+len(s)]) != s {
		return p.loi("literal không hợp lệ")
	}
	p.pos += len(s)
	p.out = append(p.out, s...)
	return nil
}

func (p *boDoc) mang(sau int) error {
	if sau >= DoSauToiDa {
		return p.loi("lồng quá sâu")
	}
	p.pos++ // '['
	p.out = append(p.out, '[')
	p.boTrang()
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		p.out = append(p.out, ']')
		return nil
	}
	for {
		p.boTrang()
		if err := p.giaTri(sau + 1); err != nil {
			return err
		}
		p.boTrang()
		if p.pos >= len(p.src) {
			return p.loi("mảng chưa đóng")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
			p.out = append(p.out, ',')
		case ']':
			p.pos++
			p.out = append(p.out, ']')
			return nil
		default:
			return p.loi("chờ ',' hoặc ']'")
		}
	}
}

// thanhVien là một cặp "key":value đã ghi vào out[tu:den] (không kèm dấu
// phẩy). chiSo >= 0 khi key là chỉ số mảng.
type thanhVien struct {
	tu, den int
	chiSo   int64
}

// object ghi từng thành viên vào out theo thứ tự đọc — đúng luôn cho ca
// thường gặp (không key số nguyên, không key trùng). Gặp một trong hai thì xếp
// lại các đoạn đã ghi theo luật OrdinaryOwnPropertyKeys.
func (p *boDoc) object(sau int) error {
	if sau >= DoSauToiDa {
		return p.loi("lồng quá sâu")
	}
	p.pos++ // '{'
	p.out = append(p.out, '{')
	dau := len(p.out)
	p.boTrang()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		p.out = append(p.out, '}')
		return nil
	}

	var (
		tv      []thanhVien
		viTri   = map[string]int{} // key đã giải mã → vị trí trong tv
		xepLai  bool
		coChiSo bool
	)
	for {
		p.boTrang()
		if p.pos >= len(p.src) || p.src[p.pos] != '"' {
			return p.loi("chờ key là chuỗi")
		}
		if err := p.chuoi(); err != nil {
			return err
		}
		key := string(p.tmp)
		tu := len(p.out)
		p.out = themChuoi(p.out, p.tmp)
		p.out = append(p.out, ':')
		p.boTrang()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return p.loi("chờ ':'")
		}
		p.pos++
		p.boTrang()
		if err := p.giaTri(sau + 1); err != nil {
			return err
		}
		moi := thanhVien{tu: tu, den: len(p.out), chiSo: chiSoMang(key)}
		if i, trung := viTri[key]; trung {
			tv[i].tu, tv[i].den = moi.tu, moi.den // giá trị sau thắng, vị trí giữ nguyên
			xepLai = true
		} else {
			viTri[key] = len(tv)
			tv = append(tv, moi)
			if moi.chiSo >= 0 {
				coChiSo = true
			}
		}

		p.boTrang()
		if p.pos >= len(p.src) {
			return p.loi("object chưa đóng")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
			p.out = append(p.out, ',')
			continue
		case '}':
			p.pos++
		default:
			return p.loi("chờ ',' hoặc '}'")
		}
		break
	}

	if coChiSo || xepLai {
		// Chỉ số mảng lên trước, tăng dần; phần còn lại giữ thứ tự xuất hiện
		// (SortStableFunc giữ thứ tự tương đối của các key không phải chỉ số).
		slices.SortStableFunc(tv, func(a, b thanhVien) int {
			switch {
			case a.chiSo >= 0 && b.chiSo >= 0:
				return cmp.Compare(a.chiSo, b.chiSo)
			case a.chiSo >= 0:
				return -1
			case b.chiSo >= 0:
				return 1
			}
			return 0
		})
		moi := make([]byte, 0, len(p.out)-dau)
		for i, m := range tv {
			if i > 0 {
				moi = append(moi, ',')
			}
			moi = append(moi, p.out[m.tu:m.den]...)
		}
		p.out = append(p.out[:dau], moi...)
	}
	p.out = append(p.out, '}')
	return nil
}

// chiSoMang trả giá trị của key nếu key là "chỉ số mảng" theo ECMAScript:
// dạng chính tắc của một số nguyên 0…2^32−2 ("0", "7", "10"; không phải "01",
// "-1", "1.0", "4294967295"). Không phải thì trả -1.
func chiSoMang(key string) int64 {
	if len(key) == 0 || len(key) > 10 || (key[0] == '0' && len(key) > 1) {
		return -1
	}
	var n int64
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int64(c-'0')
	}
	if n > chiSoMangToiDa {
		return -1
	}
	return n
}

// so đọc một số theo văn phạm JSON, đổi sang float64 (làm tròn đúng như V8)
// rồi in theo Number.prototype.toString.
func (p *boDoc) so() error {
	tu := p.pos
	chuSo := func() int {
		n := 0
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
			n++
		}
		return n
	}
	if p.src[p.pos] == '-' {
		p.pos++
	}
	switch {
	case p.pos < len(p.src) && p.src[p.pos] == '0':
		p.pos++ // số 0 đứng đầu chỉ được đứng một mình: "01" hỏng ở bước "thừa dữ liệu"
	case chuSo() == 0:
		return p.loi("số thiếu phần nguyên")
	}
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		p.pos++
		if chuSo() == 0 {
			return p.loi("số thiếu phần lẻ")
		}
	}
	if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
			p.pos++
		}
		if chuSo() == 0 {
			return p.loi("số thiếu phần mũ")
		}
	}
	f, err := strconv.ParseFloat(string(p.src[tu:p.pos]), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return p.loi("số không hợp lệ") // không tới được: văn phạm đã kiểm ở trên
	}
	// ErrRange: f là ±Inf (tràn) hoặc 0 (quá nhỏ) — đúng giá trị V8 nhận.
	p.out = themSo(p.out, f)
	return nil
}

// themSo in f theo Number::toString (ECMA-262 §6.1.6.1.20) và luật của
// JSON.stringify cho số không hữu hạn. Gọi k chữ số có nghĩa ngắn nhất là
// "digits", n là vị trí dấu thập phân (giá trị = 0.digits × 10^n):
//
//	k ≤ n ≤ 21    digits + (n−k) số 0              123456789012345680000
//	0 < n ≤ 21    digits chèn "." sau n chữ số     1500.5
//	−6 < n ≤ 0    "0." + (−n) số 0 + digits        0.000001
//	còn lại       d[.ddd]e±(n−1)                   1e+21, 1.5e-7
//
// strconv 'e' với precision -1 cho đúng bộ chữ số ngắn nhất đọc lại ra cùng
// double, như V8.
func themSo(dst []byte, f float64) []byte {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return append(dst, "null"...)
	}
	if f == 0 {
		return append(dst, '0') // cả -0
	}
	if f < 0 {
		dst = append(dst, '-')
		f = -f
	}
	var buf [32]byte
	e := strconv.AppendFloat(buf[:0], f, 'e', -1, 64) // "d.ddde±XX" hoặc "de±XX"
	iE := len(e) - 1
	for e[iE] != 'e' {
		iE--
	}
	mu, _ := strconv.Atoi(string(e[iE+1:]))
	digits := make([]byte, 0, 17)
	for _, c := range e[:iE] {
		if c != '.' {
			digits = append(digits, c)
		}
	}
	k, n := len(digits), mu+1

	switch {
	case k <= n && n <= 21:
		dst = append(dst, digits...)
		for i := k; i < n; i++ {
			dst = append(dst, '0')
		}
	case 0 < n && n <= 21:
		dst = append(dst, digits[:n]...)
		dst = append(dst, '.')
		dst = append(dst, digits[n:]...)
	case -6 < n && n <= 0:
		dst = append(dst, '0', '.')
		for i := n; i < 0; i++ {
			dst = append(dst, '0')
		}
		dst = append(dst, digits...)
	default:
		dst = append(dst, digits[0])
		if k > 1 {
			dst = append(dst, '.')
			dst = append(dst, digits[1:]...)
		}
		dst = append(dst, 'e')
		if n-1 < 0 {
			dst = append(dst, '-')
			dst = strconv.AppendInt(dst, int64(1-n), 10)
		} else {
			dst = append(dst, '+')
			dst = strconv.AppendInt(dst, int64(n-1), 10)
		}
	}
	return dst
}

// chuoi giải mã chuỗi JSON bắt đầu ở p.pos (dấu ") vào p.tmp. Chuỗi JS là dãy
// UTF-16; ở đây giữ bằng UTF-8, riêng surrogate LẺ (chỉ tới được qua escape
// \udXXX) giữ ở dạng 3 byte ED A0..BF xx (WTF-8). Hai key bằng nhau theo JS
// khi và chỉ khi hai dãy byte này bằng nhau: src đã qua utf8.Valid nên dạng
// 3 byte đó không thể đến từ byte thô, và cặp surrogate escape liền nhau luôn
// được gộp thành một ký tự 4 byte.
func (p *boDoc) chuoi() error {
	p.pos++ // '"'
	p.tmp = p.tmp[:0]
	for {
		if p.pos >= len(p.src) {
			return p.loi("chuỗi chưa đóng")
		}
		c := p.src[p.pos]
		switch {
		case c == '"':
			p.pos++
			return nil
		case c < 0x20:
			return p.loi("ký tự điều khiển thô trong chuỗi")
		case c != '\\':
			p.tmp = append(p.tmp, c)
			p.pos++
			continue
		}
		p.pos++ // '\'
		if p.pos >= len(p.src) {
			return p.loi("escape cụt")
		}
		c = p.src[p.pos]
		p.pos++
		switch c {
		case '"', '\\', '/':
			p.tmp = append(p.tmp, c)
		case 'b':
			p.tmp = append(p.tmp, '\b')
		case 'f':
			p.tmp = append(p.tmp, '\f')
		case 'n':
			p.tmp = append(p.tmp, '\n')
		case 'r':
			p.tmp = append(p.tmp, '\r')
		case 't':
			p.tmp = append(p.tmp, '\t')
		case 'u':
			u, ok := p.hex4()
			if !ok {
				return p.loi("escape \\u không hợp lệ")
			}
			if u >= 0xD800 && u <= 0xDBFF && p.pos+6 <= len(p.src) && p.src[p.pos] == '\\' && p.src[p.pos+1] == 'u' {
				giu := p.pos
				p.pos += 2
				if thap, ok := p.hex4(); ok && thap >= 0xDC00 && thap <= 0xDFFF {
					p.tmp = utf8.AppendRune(p.tmp, 0x10000+(rune(u)-0xD800)<<10+(rune(thap)-0xDC00))
					continue
				}
				p.pos = giu // không phải nửa thấp: để vòng sau đọc lại escape đó
			}
			if u >= 0xD800 && u <= 0xDFFF {
				p.tmp = append(p.tmp, 0xED, 0xA0|byte(u>>6)&0x1F, 0x80|byte(u)&0x3F)
			} else {
				p.tmp = utf8.AppendRune(p.tmp, rune(u))
			}
		default:
			return p.loi("escape không hợp lệ")
		}
	}
}

// hex4 đọc đúng 4 chữ số hex (hoa hay thường) tại p.pos.
func (p *boDoc) hex4() (uint16, bool) {
	if p.pos+4 > len(p.src) {
		return 0, false
	}
	var u uint16
	for _, c := range p.src[p.pos : p.pos+4] {
		switch {
		case c >= '0' && c <= '9':
			u = u<<4 | uint16(c-'0')
		case c >= 'a' && c <= 'f':
			u = u<<4 | uint16(c-'a'+10)
		case c >= 'A' && c <= 'F':
			u = u<<4 | uint16(c-'A'+10)
		default:
			return 0, false
		}
	}
	p.pos += 4
	return u, true
}

const hexThuong = "0123456789abcdef"

// themChuoi ghi s (dạng của chuoi) theo QuoteJSONString của JSON.stringify:
// chỉ escape ", \, ký tự điều khiển và surrogate lẻ. <, >, &, /, DEL,
// U+2028, U+2029 và mọi ký tự ngoài ASCII đi nguyên byte.
func themChuoi(dst, s []byte) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			dst = append(dst, '\\', '"')
		case c == '\\':
			dst = append(dst, '\\', '\\')
		case c == '\b':
			dst = append(dst, '\\', 'b')
		case c == '\f':
			dst = append(dst, '\\', 'f')
		case c == '\n':
			dst = append(dst, '\\', 'n')
		case c == '\r':
			dst = append(dst, '\\', 'r')
		case c == '\t':
			dst = append(dst, '\\', 't')
		case c < 0x20:
			dst = append(dst, '\\', 'u', '0', '0', hexThuong[c>>4], hexThuong[c&0xF])
		case c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0:
			// Surrogate lẻ ở dạng 3 byte của chuoi(): in \udxxx chữ thường.
			u := 0xD000 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F)
			dst = append(dst, '\\', 'u', hexThuong[u>>12], hexThuong[u>>8&0xF], hexThuong[u>>4&0xF], hexThuong[u&0xF])
			i += 2
		default:
			dst = append(dst, c)
		}
	}
	return append(dst, '"')
}
