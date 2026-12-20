// Package pagination là nền phân trang cursor của các route danh sách (spec SP1
// §12.3, S29): cursor.go port shared/utils/cursor.ts của NestJS; store_dynamic.go
// dựng mệnh đề keyset đúng dạng Prisma phát ra.
//
// Package không biết route: bên gọi (store_dynamic.go của module) tự đặt bảng,
// thứ tự sort và filter.
package pagination

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Cursor là phần của payload mà server DÙNG: chỉ ID đi vào SQL. createdAt chỉ
// là cổng hợp lệ lúc giải rồi bị bỏ (KS1c mảng reviews, bản sửa C5 ý 3).
type Cursor struct{ ID string }

// Encode port encodeCursor (cursor.ts:11-18): base64url KHÔNG padding của
// JSON.stringify({id, createdAt}) — đúng thứ tự key, createdAt dạng httpx.Time
// (Date.toISOString). Bên gọi truyền id và created_at của item CUỐI trang.
func Encode(id string, createdAt time.Time) string {
	// MarshalJSON của httpx.Time không bao giờ trả lỗi.
	ts, _ := httpx.NewTime(createdAt).MarshalJSON()
	b := make([]byte, 0, 32+len(id)+len(ts))
	b = append(b, `{"id":`...)
	b = chenChuoiJSON(b, id)
	b = append(b, `,"createdAt":`...)
	b = append(b, ts...)
	b = append(b, '}')
	return base64.RawURLEncoding.EncodeToString(b)
}

// Decode port decodeCursor (cursor.ts:20-34). ok=false đúng khi Nest trả null:
// không có cursor ⇒ trang 1, status 200 (không bao giờ 400). Chuỗi rỗng cũng
// vậy. Các bước, mỗi bước chép đúng hành vi của Node v24:
//
//  1. Buffer.from(s, 'base64url') — lỏng: GiaiBase64URLNode;
//  2. .toString('utf8') — byte hỏng thành U+FFFD kiểu WHATWG: GiaiUTF8Node;
//  3. JSON.parse, rồi `typeof id === 'string' && typeof createdAt === 'string'`:
//     payload phải là object có hai key đó (so đúng hoa thường, key trùng lấy
//     giá trị sau) mang giá trị chuỗi;
//  4. `new Date(createdAt)` hợp lệ — Go chỉ nhận nhánh ISO của V8
//     (ngayV8HopLe); dạng legacy V8 còn nhận thì Go về trang 1 (ID-014).
//
// ID trả về nguyên văn (kể cả rỗng, viết HOA, `{uuid}`): Postgres tự từ chối
// qua `::text::uuid` (22P02 ⇒ 500 như Nest), không uuid.Parse (spec §12.3).
func Decode(s string) (Cursor, bool) { return DecodeByte(GiaiBase64URLNode(s)) }

// DecodeByte là Decode từ bước 2: b là Buffer mà Buffer.from(cursor,
// 'base64url') đã trả. Worker search-category-moved cần nó vì cursor của
// payload có thể không phải chuỗi (mảng số ⇒ Buffer.from(mảng) bỏ qua
// encoding).
func DecodeByte(b []byte) (Cursor, bool) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(GiaiUTF8Node(b)), &payload); err != nil {
		return Cursor{}, false
	}
	id, ok := chuoiJSON(payload["id"])
	if !ok {
		return Cursor{}, false
	}
	createdAt, ok := chuoiJSON(payload["createdAt"])
	if !ok || !ngayV8HopLe(createdAt) {
		return Cursor{}, false
	}
	return Cursor{ID: id}, true
}

// chuoiJSON: giá trị JSON là chuỗi thì trả chuỗi đã bỏ escape. Kiểm ký tự đầu
// vì json.Unmarshal nhận `null` vào string mà không báo lỗi. Escape của một
// surrogate lẻ (D800…DFFF) thành U+FFFD, đúng byte node-pg gửi xuống Postgres
// cho chuỗi JS chứa surrogate lẻ.
func chuoiJSON(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

// chenChuoiJSON nối s dạng chuỗi JSON đúng như JSON.stringify của V8
// (QuoteJSONString): chỉ escape `"`, `\` và ký tự điều khiển dưới 0x20 (\b \t
// \n \f \r dạng ngắn, còn lại \u00xx chữ thường). `<`, `>`, `&`, U+2028,
// U+2029, DEL giữ nguyên — khác json.Marshal (ID-009). Byte không phải UTF-8
// thành U+FFFD như Buffer.from(chuỗi, 'utf8').
func chenChuoiJSON(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b = append(b, '\\', byte(r))
		case '\b':
			b = append(b, '\\', 'b')
		case '\t':
			b = append(b, '\\', 't')
		case '\n':
			b = append(b, '\\', 'n')
		case '\f':
			b = append(b, '\\', 'f')
		case '\r':
			b = append(b, '\\', 'r')
		default:
			if r < 0x20 {
				b = append(b, '\\', 'u', '0', '0', hex[r>>4], hex[r&0xf])
			} else {
				b = utf8.AppendRune(b, r)
			}
		}
	}
	return append(b, '"')
}

// GiaiBase64URLNode port Buffer.from(s, 'base64url') của Node v24 (nbytes::
// Base64Decode — nhánh Node dùng khi simdutf từ chối chuỗi; với chuỗi simdutf
// nhận, hai nhánh ra cùng byte). Dùng chung cho cursor của listing (Decode) và
// cursor search_after của route search (internal/search, lát 1d.2):
//   - đọc từng đơn vị UTF-16 của chuỗi JS và CẮT còn byte thấp (U+0141 'Ł' đọc
//     thành 0x41 'A'; nửa đầu D83D của emoji thành 0x3D '=');
//   - nhận cả hai bảng chữ cái: '+' và '-' là 62, '/' và '_' là 63;
//   - dừng hẳn ở '=' đầu tiên; mọi byte khác ngoài bảng thì bỏ qua;
//   - mỗi 4 ký tự ra 3 byte; nhóm cuối 2 ký tự ra 1 byte, 3 ký tự ra 2 byte,
//     1 ký tự bị bỏ; bit thừa không cần bằng 0.
//
// Kết quả không bao giờ nil (chuỗi không có ký tự nào của bảng ra slice rỗng).
func GiaiBase64URLNode(s string) []byte {
	ra := make([]byte, 0, len(s)*3/4)
	var nhom [4]byte
	n := 0
	them := func(u uint16) bool {
		c := byte(u)
		var v byte
		switch {
		case c >= 'A' && c <= 'Z':
			v = c - 'A'
		case c >= 'a' && c <= 'z':
			v = c - 'a' + 26
		case c >= '0' && c <= '9':
			v = c - '0' + 52
		case c == '+' || c == '-':
			v = 62
		case c == '/' || c == '_':
			v = 63
		case c == '=':
			return false
		default:
			return true
		}
		nhom[n] = v
		n++
		switch n {
		case 2:
			ra = append(ra, nhom[0]<<2|nhom[1]>>4)
		case 3:
			ra = append(ra, nhom[1]<<4|nhom[2]>>2)
		case 4:
			ra = append(ra, nhom[2]<<6|nhom[3])
			n = 0
		}
		return true
	}
	for _, r := range s {
		if r >= 0x10000 {
			cao, thap := utf16.EncodeRune(r)
			if !them(uint16(cao)) || !them(uint16(thap)) {
				break
			}
			continue
		}
		if !them(uint16(r)) {
			break
		}
	}
	return ra
}

// GiaiUTF8Node port buf.toString('utf8') của Node: byte không hợp lệ thành
// U+FFFD theo luật "maximal subpart" của WHATWG — MỘT U+FFFD cho tiền tố hợp
// lệ dài nhất của một chuỗi byte dở dang (E2 82 41 ⇒ U+FFFD 'A'), khác
// strings.ToValidUTF8 (gộp cả dãy) và vòng range của Go (mỗi byte một U+FFFD).
// BOM giữ nguyên: Buffer không bỏ BOM, nên JSON.parse từ chối. Kết quả luôn là
// UTF-8 hợp lệ.
func GiaiUTF8Node(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 8)
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || n > 1 {
			sb.WriteRune(r)
			i += n
			continue
		}
		sb.WriteRune(utf8.RuneError)
		i += doanDo(b[i:])
	}
	return sb.String()
}

// doanDo trả độ dài (≥ 1) tiền tố hợp lệ dài nhất của chuỗi byte UTF-8 dở
// dang bắt đầu ở b[0] (WHATWG Encoding, "UTF-8 decoder": byte tiếp theo đầu
// tiên có cận riêng theo byte dẫn đầu E0, ED, F0, F4).
func doanDo(b []byte) int {
	can, duoi, tren := 0, byte(0x80), byte(0xBF)
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		can = 1
	case c >= 0xE0 && c <= 0xEF:
		can = 2
		if c == 0xE0 {
			duoi = 0xA0
		} else if c == 0xED {
			tren = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		can = 3
		if c == 0xF0 {
			duoi = 0x90
		} else if c == 0xF4 {
			tren = 0x8F
		}
	default:
		return 1
	}
	n := 1
	for n <= can && n < len(b) && b[n] >= duoi && b[n] <= tren {
		duoi, tren = 0x80, 0xBF
		n++
	}
	return n
}

const (
	// msToiDa là biên TimeClip của ECMAScript: |giá trị thời gian| ≤ 8.64e15 ms.
	msToiDa = 8_640_000_000_000_000
	// msMotNgay: lề cho dạng giờ địa phương, lớn hơn mọi offset có thật.
	msMotNgay = 86_400_000
)

// ngayV8HopLe trả true khi `new Date(s)` của V8 hợp lệ VÀ s đi đúng nhánh ISO
// mà V8 thử trước (DateParser::ParseES5DateTime, v8/src/date/dateparser-inl.h):
//
//	[+-]YYYYYY | YYYY          (năm mở rộng khác -000000)
//	[-MM [-DD]]                MM 01–12; DD 01–31, KHÔNG xét số ngày của tháng
//	                           (2026-02-30 là 2 tháng 3, như MakeDay)
//	[(T|t)HH:mm [:ss [.s…]]    HH 00–24 (24 chỉ khi mọi phần sau bằng 0),
//	                           phần lẻ 1+ chữ số
//	  [Z | z | ±HH:mm | ±HHmm]]
//
// rồi hết chuỗi. V8 coi NUL là hết chuỗi. Dạng chỉ có ngày là UTC; có múi thì
// trừ múi; kết quả phải trong TimeClip. Dạng có giờ mà không múi là giờ ĐỊA
// PHƯƠNG của tiến trình Nest: V8 trừ offset của TZ đó, kể cả offset LMT của
// tzdata ở quá khứ xa (năm −271821: Asia/Ho_Chi_Minh +07:06:30,
// Pacific/Kiritimati −10:29:20). Go không biết TZ của Nest nên chỉ nhận dạng
// này khi nó cách biên TimeClip hơn 1 ngày — lớn hơn mọi offset có thật: Go
// nhận ⇒ Nest nhận, ở mọi TZ.
//
// Dạng V8 chỉ nhận qua bộ parse legacy ("1", "Jan 1 2026", "2026/01/01",
// "2026-01-01 10:00", "2026-1-1", "2026-01-01Z"…) ⇒ false: ID-014.
func ngayV8HopLe(s string) bool {
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	p := boDoc{s: s}
	var nam int64
	if p.gap('+') || p.gap('-') {
		v, ok := p.soCoDinh(6)
		if !ok || (s[0] == '-' && v == 0) {
			return false
		}
		if s[0] == '-' {
			v = -v
		}
		nam = v
	} else {
		v, ok := p.soCoDinh(4)
		if !ok {
			return false
		}
		nam = v
	}
	thang, ngay := int64(1), int64(1)
	if p.gap('-') {
		v, ok := p.soCoDinh(2)
		if !ok || v < 1 || v > 12 {
			return false
		}
		thang = v
		if p.gap('-') {
			v, ok := p.soCoDinh(2)
			if !ok || v < 1 || v > 31 {
				return false
			}
			ngay = v
		}
	}
	ms := time.Date(int(nam), time.Month(thang), int(ngay), 0, 0, 0, 0, time.UTC).UnixMilli()
	if p.het() {
		return ms >= -msToiDa && ms <= msToiDa
	}

	// Chỉ 'T'/'t' đứng ngay trước chữ số mới là từ khoá T của V8 (từ khoá là
	// cả dãy ký tự từ 'A' trở lên). Thứ khác ⇒ nhánh legacy hoặc Invalid.
	if !p.gap('T') && !p.gap('t') {
		return false
	}
	gio, ok := p.soCoDinh(2)
	if !ok || gio > 24 || !p.gap(':') {
		return false
	}
	phut, ok := p.soCoDinh(2)
	if !ok || phut > 59 || (gio == 24 && phut > 0) {
		return false
	}
	var giay, mili int64
	if p.gap(':') {
		giay, ok = p.soCoDinh(2)
		if !ok || giay > 59 || (gio == 24 && giay > 0) {
			return false
		}
		if p.gap('.') {
			doDai, giaTri := p.so()
			if doDai == 0 || (gio == 24 && giaTri > 0) {
				return false
			}
			mili = miliGiayV8(doDai, giaTri)
		}
	}
	ms += gio*3_600_000 + phut*60_000 + giay*1000 + mili

	switch {
	case p.gap('Z') || p.gap('z'):
	case p.gap('+'):
		mui, ok := p.muiGio()
		if !ok {
			return false
		}
		ms -= mui
	case p.gap('-'):
		mui, ok := p.muiGio()
		if !ok {
			return false
		}
		ms += mui
	default:
		return p.het() && ms >= -msToiDa+msMotNgay && ms <= msToiDa-msMotNgay
	}
	return p.het() && ms >= -msToiDa && ms <= msToiDa
}

// miliGiayV8 port DateParser::ReadMilliseconds: lấy 3 chữ số có nghĩa đầu của
// token số — giá trị gom tối đa 9 chữ số có nghĩa, độ dài tính cả số 0 dẫn
// đầu, độ dài quá 9 bị chặn ở 9. Giữ cả chỗ lệch của V8: phần lẻ
// .0000000001234567891 ra 123 ms.
func miliGiayV8(doDai int, giaTri int64) int64 {
	switch {
	case doDai == 1:
		return giaTri * 100
	case doDai == 2:
		return giaTri * 10
	}
	if doDai > 9 {
		doDai = 9
	}
	for ; doDai > 3; doDai-- {
		giaTri /= 10
	}
	return giaTri
}

// boDoc đọc chuỗi ngày theo token của DateStringTokenizer của V8 (chỉ phần
// nhánh ES5 cần).
type boDoc struct {
	s string
	i int
}

func (p *boDoc) het() bool { return p.i == len(p.s) }

func (p *boDoc) gap(c byte) bool {
	if p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		return true
	}
	return false
}

// so đọc một dãy chữ số ASCII liền nhau (token số của V8): trả số chữ số (kể cả
// số 0 dẫn đầu) và giá trị của tối đa 9 chữ số có nghĩa đầu — đúng
// ReadUnsignedNumeral. Không có chữ số nào ⇒ (0, 0).
func (p *boDoc) so() (doDai int, giaTri int64) {
	batDau := p.i
	for p.i < len(p.s) && p.s[p.i] == '0' {
		p.i++
	}
	coNghia := 0
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		if coNghia < 9 {
			giaTri = giaTri*10 + int64(p.s[p.i]-'0')
		}
		coNghia++
		p.i++
	}
	return p.i - batDau, giaTri
}

// soCoDinh đọc token số có ĐÚNG n chữ số (IsFixedLengthNumber của V8).
func (p *boDoc) soCoDinh(n int) (int64, bool) {
	doDai, giaTri := p.so()
	return giaTri, doDai == n
}

// muiGio đọc phần sau dấu của múi giờ: HHmm (4 chữ số liền) hoặc HH:mm; HH
// 00–23, mm 00–59. Trả độ lệch bằng mili giây.
func (p *boDoc) muiGio() (int64, bool) {
	doDai, giaTri := p.so()
	var gio, phut int64
	switch doDai {
	case 4:
		gio, phut = giaTri/100, giaTri%100
	case 2:
		gio = giaTri
		if !p.gap(':') {
			return 0, false
		}
		var ok bool
		if phut, ok = p.soCoDinh(2); !ok {
			return 0, false
		}
	default:
		return 0, false
	}
	if gio > 23 || phut > 59 {
		return 0, false
	}
	return gio*3_600_000 + phut*60_000, true
}
