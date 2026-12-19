package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// tenPII là PII_FIELD_NAMES của Nest (common/pii/pii.constants.ts:12-39): 23
// tên, so ĐÚNG chữ như Set.has (không gập hoa thường, không cắt khoảng trắng).
// sid, reason, ip không có mặt (ip chỉ nằm trong PII_LOG_ONLY_MASK, dành cho
// log), nên new_value của 2a và của user.login.* đi nguyên.
var tenPII = map[string]bool{
	"email": true, "phone": true, "phoneNumber": true, "phone_number": true,
	"idNumber": true, "id_number": true, "cmnd": true, "cccd": true,
	"password": true, "passwordHash": true, "password_hash": true, "refreshToken": true,
	"refresh_token": true, "accessToken": true, "access_token": true, "token": true,
	"jwt": true, "apiKey": true, "api_key": true, "secret": true,
	"address": true, "streetAddress": true, "street_address": true,
}

// Hai regex của maskValue (pii.masker.ts:24, :29), cờ i không u. RE2 gập hoa
// thường theo Unicode còn JS (không cờ u) chỉ gập ASCII, nhưng key tới đây luôn
// là một trong 23 tên ASCII của tenPII, nên hai bên cùng kết quả.
var (
	reKhoaEmail = regexp.MustCompile(`(?i)email`)
	reKhoaSo    = regexp.MustCompile(`(?i)phone|cmnd|cccd|idnumber`)
)

// Lỗi của MaskPiiDeep. Chữ cố định, không mang đoạn nào của văn bản vào
// (thông điệp SyntaxError của V8 có trích nguồn, tức có thể trích PII), nên
// bên gọi log được.
var (
	errMaskKhongPhaiJSON = errors.New("audit: new_value không phải JSON")
	errMaskQuaSau        = errors.New("audit: new_value lồng quá sâu")
)

// MaskPiiDeep trả đúng byte JSON.stringify(maskPiiDeep(JSON.parse(gt))) của
// Nest (common/pii/pii.masker.ts:12-50; spec SP2 §12.1 M6, §4.5, A36):
//   - gt đọc như JSON.parse (jsbody.Parse): thứ tự key theo Object.keys (chỉ
//     số mảng tăng dần trước — jsjson.ChiSoMang — rồi thứ tự chèn), key trùng
//     lấy giá trị sau ở vị trí đầu, "__proto__" là key thường, 1e400 là
//     Infinity, chuỗi giữ surrogate lẻ (WTF-8);
//   - chuỗi không nằm dưới key PII (kể cả gốc, phần tử mảng) ⇒
//     maskEmailTrongChuoi (Nest 475ac71);
//   - object: key thuộc tenPII ⇒ maskValue(key, giá trị), giá trị là object
//     hay mảng cũng không đi vào trong; key khác ⇒ đệ quy. Key "__proto__" bị
//     bỏ: `out[k] = …` của Nest gọi setter __proto__ (đổi prototype của out)
//     chứ không tạo key riêng, nên JSON.stringify không in nó; mảng ⇒ đệ quy
//     từng phần tử; giá trị khác giữ nguyên;
//   - ghi lại như JSON.stringify: chuỗi qua httpx.ChuoiJSONNode (surrogate lẻ,
//     kể cả nửa cặp do maskValue cắt, thành escape 4 chữ hex thường), số qua
//     httpx.SoJSNode (Number::toString), ±Infinity ⇒ null, không khoảng trắng.
//
// Văn bản đã ở dạng JSON.stringify mà không có key PII hay "__proto__" (mọi
// new_value của 2a và của user.login.*) đi ra trùng từng byte. Lỗi khi gt
// không phải JSON hay lồng sâu hơn jsjson.DoSauToiDa tầng (Nest: maskPiiDeep
// đệ quy và JSON.stringify ném RangeError ở vài nghìn tầng; không caller nào
// của Go tới được); lỗi không chứa đoạn nào của gt. Value.Lay tìm tuyến tính,
// nên object k key tốn O(k²) phép so key: new_value của audit chỉ có vài key.
func MaskPiiDeep(gt json.RawMessage) (json.RawMessage, error) {
	v, err := jsbody.Parse(gt)
	if err != nil {
		return nil, errMaskKhongPhaiJSON
	}
	var b bytes.Buffer
	b.Grow(len(gt))
	if err := ghiMask(&b, v, 0); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// ghiMask ghi JSON.stringify(maskPiiDeep(v)) vào b; sau là số tầng mảng/object
// bao quanh v.
func ghiMask(b *bytes.Buffer, v jsbody.Value, sau int) error {
	switch v.Kieu() {
	case jsbody.KieuObject:
		if sau >= jsjson.DoSauToiDa {
			return errMaskQuaSau
		}
		b.WriteByte('{')
		phay := false
		for _, k := range v.Keys() {
			if k == "__proto__" {
				continue
			}
			con, _ := v.Lay(k)
			if phay {
				b.WriteByte(',')
			}
			phay = true
			httpx.ChuoiJSONNode(b, k)
			b.WriteByte(':')
			if tenPII[k] {
				httpx.ChuoiJSONNode(b, maskValue(k, con))
				continue
			}
			if err := ghiMask(b, con, sau+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case jsbody.KieuMang:
		if sau >= jsjson.DoSauToiDa {
			return errMaskQuaSau
		}
		b.WriteByte('[')
		for i, con := range v.Mang() {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := ghiMask(b, con, sau+1); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case jsbody.KieuChuoi:
		httpx.ChuoiJSONNode(b, maskEmailTrongChuoi(v.ChuoiWTF8()))
	case jsbody.KieuSo:
		if f := v.So(); math.IsInf(f, 0) {
			b.WriteString("null") // JSON.stringify(Infinity)
		} else {
			b.WriteString(httpx.SoJSNode(f))
		}
	case jsbody.KieuBool:
		b.WriteString(strconv.FormatBool(v.Bool()))
	default: // null (Parse không trả undefined)
		b.WriteString("null")
	}
	return nil
}

// reEmailTrongChuoi là EMAIL_IN_TEXT của Nest 475ac71 (pii.masker.ts, commit
// 7445e40). Lớp ký tự toàn ASCII nên chạy trên byte WTF-8 cũng như trên đơn
// vị UTF-16 của JS (byte ≥ 0x80 không bao giờ khớp); regexp của Go chọn đúng
// match mà engine quay lui (V8) chọn.
var reEmailTrongChuoi = regexp.MustCompile(`([A-Za-z0-9._%+-]{1,2})[A-Za-z0-9._%+-]*@([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,})`)

// maskEmailTrongChuoi là maskEmailsInText: thay mọi email lẫn trong chuỗi tự
// do bằng 2 ký tự đầu của phần local + "***@" + domain. maskPiiDeep gọi nó cho
// MỌI chuỗi không nằm dưới key PII (key của object giữ nguyên).
func maskEmailTrongChuoi(s string) string {
	if !strings.Contains(s, "@") {
		return s
	}
	return reEmailTrongChuoi.ReplaceAllString(s, "${1}***@${2}")
}

// maskValue port maskValue(key, value) của Nest (pii.masker.ts:12-33), trả
// chuỗi WTF-8:
//   - null ⇒ ""; số, bool ⇒ String(v) rồi xét tiếp như chuỗi; object, mảng ⇒
//     "********" (không in [object Object]);
//   - key khớp /email/i và chuỗi có '@' ⇒ split('@') lấy hai phần đầu: giữ 2
//     đơn vị UTF-16 đầu của phần trước (ít hơn thì giữ cả) + "***@" + phần
//     sau, phần sau dừng ở '@' thứ hai ("abc@x@y.com" ⇒ "ab***@x");
//   - key khớp /phone|cmnd|cccd|idnumber/i và chuỗi ≥ 4 đơn vị UTF-16 ⇒ 2 đơn
//     vị đầu + "****" + 4 đơn vị cuối;
//   - còn lại "********".
//
// Cắt theo đơn vị UTF-16 như substring của JS: cắt giữa một cặp surrogate thì
// ra surrogate lẻ ("a😀@x.com" ⇒ nửa đầu của 😀 rồi "***@x.com"). '@' là một
// byte ASCII, không bao giờ nằm trong chuỗi byte của ký tự khác, nên tách theo
// byte cũng là tách theo đơn vị UTF-16.
func maskValue(key string, v jsbody.Value) string {
	var s string
	switch v.Kieu() {
	case jsbody.KieuNull, jsbody.KieuUndefined:
		return ""
	case jsbody.KieuChuoi:
		s = v.ChuoiWTF8()
	case jsbody.KieuSo:
		s = httpx.SoJSNode(v.So())
	case jsbody.KieuBool:
		s = strconv.FormatBool(v.Bool())
	default:
		return "********"
	}
	if reKhoaEmail.MatchString(key) && strings.Contains(s, "@") {
		phan := strings.SplitN(s, "@", 3)
		dau := donViUTF16(phan[0])
		return chuoiWTF8(dau[:min(2, len(dau))]) + "***@" + phan[1]
	}
	if reKhoaSo.MatchString(key) {
		if u := donViUTF16(s); len(u) >= 4 {
			return chuoiWTF8(u[:2]) + "****" + chuoiWTF8(u[len(u)-4:])
		}
	}
	return "********"
}

// donViUTF16 giải chuỗi WTF-8 thành đơn vị UTF-16 (s.length của JS là
// len(kết quả)); surrogate lẻ dạng 3 byte ED A0..BF xx thành đúng đơn vị đó.
func donViUTF16(s string) []uint16 {
	u := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		if i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF {
			u = append(u, 0xD000|uint16(s[i+1]&0x3F)<<6|uint16(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		u = utf16.AppendRune(u, r)
		i += n
	}
	return u
}

// chuoiWTF8 ghép đơn vị UTF-16 lại thành WTF-8: cặp surrogate hợp lệ thành
// ký tự 4 byte, surrogate lẻ thành 3 byte ED A0..BF xx (dạng mà
// httpx.ChuoiJSONNode in thành escape).
func chuoiWTF8(u []uint16) string {
	b := make([]byte, 0, len(u)*3)
	for i := 0; i < len(u); i++ {
		c := u[i]
		switch {
		case c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF:
			b = utf8.AppendRune(b, utf16.DecodeRune(rune(c), rune(u[i+1])))
			i++
		case c >= 0xD800 && c <= 0xDFFF:
			b = append(b, 0xED, 0xA0|byte(c>>6)&0x1F, 0x80|byte(c)&0x3F)
		default:
			b = utf8.AppendRune(b, rune(c))
		}
	}
	return string(b)
}
