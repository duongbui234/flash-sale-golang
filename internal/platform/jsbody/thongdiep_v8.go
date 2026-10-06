package jsbody

import "strconv"

// Thông điệp SyntaxError của JSON.parse trong V8 13.6 (Node v24.15.0):
// message-template.h (kJsonParse*) và JsonParser::ReportUnexpectedToken,
// LookUpErrorMessageForJsonToken, CalculateFileLocation, IsSpecialString
// (json-parser.cc). Mọi chuỗi và ngưỡng ở đây khoá bằng corpus
// testdata/v8-json.jsonl (scripts/probe/p-jsbody.mjs), không đoán.

// thongDiep là template có vị trí: "<đầu> at position N (line L column C)";
// <đầu> có " in JSON" trừ tdKyTuSauJSON ("…after JSON at position").
type thongDiep uint8

const (
	tdSoBatNgo              thongDiep = iota // kJsonParseUnexpectedTokenNumber
	tdChuoiBatNgo                            // kJsonParseUnexpectedTokenString
	tdChuoiChuaDong                          // kJsonParseUnterminatedString
	tdTenThuocTinhHoacNgoac                  // kJsonParseExpectedPropNameOrRBrace
	tdPhayHoacNgoacVuong                     // kJsonParseExpectedCommaOrRBrack
	tdPhayHoacNgoacNhon                      // kJsonParseExpectedCommaOrRBrace
	tdKyTuSauJSON                            // kJsonParseUnexpectedNonWhiteSpaceCharacter
	tdEscapeSai                              // kJsonParseBadEscapedCharacter
	tdKyTuDieuKhien                          // kJsonParseBadControlCharacter
	tdEscapeUnicodeSai                       // kJsonParseBadUnicodeEscape
	tdThieuSoSauTru                          // kJsonParseNoNumberAfterMinusSign
	tdHaiChamSauTen                          // kJsonParseExpectedColonAfterPropertyName
	tdTenThuocTinhNhayKep                    // kJsonParseExpectedDoubleQuotedPropertyName
	tdMuThieuSo                              // kJsonParseExponentPartMissingNumber
	tdPhanLeChuaXong                         // kJsonParseUnterminatedFractionalNumber
)

var dauThongDiep = [...]string{
	tdSoBatNgo:              "Unexpected number in JSON",
	tdChuoiBatNgo:           "Unexpected string in JSON",
	tdChuoiChuaDong:         "Unterminated string in JSON",
	tdTenThuocTinhHoacNgoac: "Expected property name or '}' in JSON",
	tdPhayHoacNgoacVuong:    "Expected ',' or ']' after array element in JSON",
	tdPhayHoacNgoacNhon:     "Expected ',' or '}' after property value in JSON",
	tdKyTuSauJSON:           "Unexpected non-whitespace character after JSON",
	tdEscapeSai:             "Bad escaped character in JSON",
	tdKyTuDieuKhien:         "Bad control character in string literal in JSON",
	tdEscapeUnicodeSai:      "Bad Unicode escape in JSON",
	tdThieuSoSauTru:         "No number after minus sign in JSON",
	tdHaiChamSauTen:         "Expected ':' after property name in JSON",
	tdTenThuocTinhNhayKep:   "Expected double-quoted property name in JSON",
	tdMuThieuSo:             "Exponent part is missing a number in JSON",
	tdPhanLeChuaXong:        "Unterminated fractional number in JSON",
}

const (
	msgHetInput = "Unexpected end of JSON input" // kJsonParseUnexpectedEOS
	// soNgoaiNguCanh = kMaxContextCharacters; nguồn ngắn hơn nguongNguCanh
	// (kMinOriginalSourceLengthForContext = 2*10+1) thì in nguyên nguồn.
	soNgoaiNguCanh = 10
	nguongNguCanh  = 2*soNgoaiNguCanh + 1
)

// loiViTri: ReportUnexpectedToken(token, errorMessage) với template có vị trí
// tại p.pos. Luôn trả false.
func (p *boPhanTich) loiViTri(td thongDiep) bool {
	if p.msg == nil {
		dong, cot := dongCot(p.s, p.pos)
		m := dauThongDiep[td] + " at position " + strconv.Itoa(p.pos) +
			" (line " + strconv.Itoa(dong) + " column " + strconv.Itoa(cot) + ")"
		p.msg = utf16Tu(m)
	}
	return false
}

// loiHetInput: ReportUnexpectedToken(JsonToken::EOS).
func (p *boPhanTich) loiHetInput() bool {
	if p.msg == nil {
		p.msg = utf16Tu(msgHetInput)
	}
	return false
}

// loiKyTu: ReportUnexpectedCharacter(CurrentCharacter()). Token của ký tự
// quyết định template: hết input ⇒ EOS, '"' ⇒ "Unexpected string", '-' và chữ
// số ⇒ "Unexpected number" (cả hai có vị trí), ký tự khác (kể cả khoảng
// trắng, ký tự > 0xFF) ⇒ "Unexpected token" kèm ngữ cảnh.
func (p *boPhanTich) loiKyTu() bool {
	if p.msg != nil {
		return false
	}
	if p.pos >= len(p.s) {
		return p.loiHetInput()
	}
	switch c := p.s[p.pos]; {
	case c == '"':
		return p.loiViTri(tdChuoiBatNgo)
	case c == '-' || (c >= '0' && c <= '9'):
		return p.loiViTri(tdSoBatNgo)
	}
	p.msg = thongDiepTokenLa(p.s, p.pos)
	return false
}

// thongDiepTokenLa: nhánh default của LookUpErrorMessageForJsonToken. Token là
// MỘT đơn vị UTF-16 tại pos (có thể là nửa cặp surrogate); ngữ cảnh là chuỗi
// con theo đơn vị UTF-16 (có thể cắt đôi cặp).
func thongDiepTokenLa(s []uint16, pos int) []uint16 {
	if laChuoiDacBiet(s) {
		return noi(utf16Tu(`"`), s, utf16Tu(`" is not valid JSON`))
	}
	dau := noi(utf16Tu("Unexpected token '"), s[pos:pos+1], utf16Tu("', "))
	switch L := len(s); {
	case L < nguongNguCanh:
		return noi(dau, utf16Tu(`"`), s, utf16Tu(`" is not valid JSON`))
	case pos < soNgoaiNguCanh:
		return noi(dau, utf16Tu(`"`), s[:pos+soNgoaiNguCanh], utf16Tu(`"... is not valid JSON`))
	case pos < L-soNgoaiNguCanh:
		return noi(dau, utf16Tu(`..."`), s[pos-soNgoaiNguCanh:pos+soNgoaiNguCanh], utf16Tu(`"... is not valid JSON`))
	default:
		return noi(dau, utf16Tu(`..."`), s[pos-soNgoaiNguCanh:], utf16Tu(`" is not valid JSON`))
	}
}

// laChuoiDacBiet: IsSpecialString — nguồn đúng bằng một trong bốn chuỗi mà
// String(x) của undefined, NaN, Infinity, {} cho ra.
func laChuoiDacBiet(s []uint16) bool {
	for _, d := range [...]string{"[object Object]", "undefined", "Infinity", "NaN"} {
		if len(s) == len(d) {
			bang := true
			for i := range len(d) {
				if s[i] != uint16(d[i]) {
					bang = false
					break
				}
			}
			if bang {
				return true
			}
		}
	}
	return false
}

// dongCot: CalculateFileLocation — dòng và cột (đếm từ 1) của pos; "\r\n" là
// một dấu xuống dòng, "\r" và "\n" lẻ mỗi cái một dòng.
func dongCot(s []uint16, pos int) (int, int) {
	dong, dauDong := 1, 0
	i := 0
	for ; i < pos; i++ {
		if s[i] == '\r' && i < pos-1 && s[i+1] == '\n' {
			i++
		}
		if s[i] == '\r' || s[i] == '\n' {
			dong++
			dauDong = i + 1
		}
	}
	return dong, 1 + i - dauDong
}

// loiStrict port createStrictSyntaxError của body-parser 2.2.2
// (lib/types/json.js:100-120): ký tự đầu không phải '{' hay '[' ⇒ thay nó và
// mọi đơn vị sau nó bằng '#', lấy message V8 của chuỗi đó, rồi thay mỗi dãy '#'
// trong message bằng str.substring(i, i + độ dài dãy) — luôn tính từ i, kể cả
// dãy '#' của ngữ cảnh đã cắt. Thân chỉ khoảng trắng: firstchar là undefined,
// indexOf(undefined) = -1 ⇒ JSON.parse("") ⇒ "Unexpected end of JSON input".
// Chỉ cần thông điệp nên parse partial bằng bộ kiểm (lỗi ở ngay '#' đầu).
func loiStrict(s []uint16, i int) []uint16 {
	if i < 0 {
		return utf16Tu(msgHetInput)
	}
	partial := make([]uint16, len(s))
	copy(partial, s[:i])
	for k := i; k < len(s); k++ {
		partial[k] = '#'
	}
	msg := kiemCuPhap(partial)
	ra := make([]uint16, 0, len(msg))
	for k := 0; k < len(msg); {
		if msg[k] != '#' {
			ra = append(ra, msg[k])
			k++
			continue
		}
		n := 0
		for k+n < len(msg) && msg[k+n] == '#' {
			n++
		}
		ra = append(ra, s[i:min(i+n, len(s))]...)
		k += n
	}
	return ra
}

func utf16Tu(ascii string) []uint16 {
	u := make([]uint16, len(ascii))
	for i := range len(ascii) {
		u[i] = uint16(ascii[i])
	}
	return u
}

func noi(phan ...[]uint16) []uint16 {
	n := 0
	for _, x := range phan {
		n += len(x)
	}
	ra := make([]uint16, 0, n)
	for _, x := range phan {
		ra = append(ra, x...)
	}
	return ra
}
