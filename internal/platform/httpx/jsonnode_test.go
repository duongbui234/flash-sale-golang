package httpx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// esc là escape JSON dạng gạch chéo ngược + u + 4 chữ hex THƯỜNG của đơn vị
// UTF-16 c, như UnicodeEscape của JSON.stringify. Dựng bằng mã số để file test
// không chứa escape unicode dạng văn bản.
func esc(c uint16) string { return fmt.Sprintf("\\%c%04x", 'u', c) }

// donViThu giải chuỗi WTF-8 (UTF-8 cộng surrogate lẻ mã hoá 3 byte ED A0..BF
// xx) ra đơn vị UTF-16, độc lập với ChuoiJSONNode: đọc độ dài theo byte đầu,
// ghép bit, code point ngoài BMP tách thành cặp surrogate.
func donViThu(t *testing.T, s string) []uint16 {
	t.Helper()
	var u []uint16
	for i := 0; i < len(s); {
		c, n, cp := s[i], 0, rune(0)
		switch {
		case c < 0x80:
			n, cp = 1, rune(c)
		case c>>5 == 0x6:
			n, cp = 2, rune(c&0x1F)
		case c>>4 == 0xE:
			n, cp = 3, rune(c&0x0F)
		case c>>3 == 0x1E:
			n, cp = 4, rune(c&0x07)
		default:
			t.Fatalf("byte đầu hỏng %#x ở %d của %q", c, i, s)
		}
		for k := 1; k < n; k++ {
			cp = cp<<6 | rune(s[i+k]&0x3F)
		}
		if cp >= 0x10000 {
			cp -= 0x10000
			u = append(u, uint16(0xD800+cp>>10), uint16(0xDC00+cp&0x3FF))
		} else {
			u = append(u, uint16(cp))
		}
		i += n
	}
	return u
}

// quoteJSONString là QuoteJSONString của ECMA-262 (JSON.stringify) trên đơn
// vị UTF-16, viết lại độc lập làm oracle: cặp surrogate hợp lệ ⇒ ký tự đó
// (UTF-8); \b \t \n \f \r " \ ⇒ escape ngắn; đơn vị < 0x20 và surrogate lẻ ⇒
// esc; còn lại nguyên ký tự. Kết quả là byte UTF-8 kèm nháy kép.
func quoteJSONString(u []uint16) string {
	ngan := map[uint16]string{0x08: `\b`, 0x09: `\t`, 0x0A: `\n`, 0x0C: `\f`, 0x0D: `\r`, 0x22: `\"`, 0x5C: `\\`}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(u); i++ {
		c := u[i]
		switch {
		case c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF:
			b.WriteRune(0x10000 + (rune(c)-0xD800)<<10 + rune(u[i+1]) - 0xDC00)
			i++
		case ngan[c] != "":
			b.WriteString(ngan[c])
		case c < 0x20 || (c >= 0xD800 && c <= 0xDFFF):
			b.WriteString(esc(c))
		default:
			b.WriteRune(rune(c))
		}
	}
	b.WriteByte('"')
	return b.String()
}

// wtf8 ghi các đơn vị UTF-16 thành WTF-8: cặp hợp lệ ⇒ 4 byte UTF-8, surrogate
// lẻ ⇒ 3 byte ED A0..BF xx (dạng jsbody.Value giữ chuỗi JS).
func wtf8(u ...uint16) string {
	var b []byte
	for i := 0; i < len(u); i++ {
		c := rune(u[i])
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			b = utf8.AppendRune(b, 0x10000+(c-0xD800)<<10+rune(u[i+1])-0xDC00)
			i++
			continue
		}
		if c >= 0xD800 && c <= 0xDFFF {
			b = append(b, 0xED, byte(0x80|(c>>6)&0x3F), byte(0x80|c&0x3F))
			continue
		}
		b = utf8.AppendRune(b, c)
	}
	return string(b)
}

// chuoiNgauNhien sinh đơn vị UTF-16 trộn ASCII, ký tự điều khiển, " và \,
// BMP (kể cả U+2028, U+FEFF, U+FFFF), cặp surrogate và surrogate lẻ. Surrogate
// thấp lẻ không bao giờ đứng ngay sau surrogate cao lẻ (hai đơn vị đó là một
// cặp trong JS, WTF-8 ghi 4 byte).
func chuoiNgauNhien(r *rand.Rand) []uint16 {
	bmp := []uint16{0xE9, 0x1A1, 0x2028, 0x2029, 0xFEFF, 0xFFFD, 0xFFFF, 0x7F, 0x80, 0xA0}
	var u []uint16
	for range r.IntN(24) {
		switch r.IntN(7) {
		case 0:
			u = append(u, uint16(0x20+r.IntN(0x5F)))
		case 1:
			u = append(u, uint16(r.IntN(0x20)))
		case 2:
			u = append(u, []uint16{'"', '\\'}[r.IntN(2)])
		case 3:
			u = append(u, bmp[r.IntN(len(bmp))])
		case 4:
			u = append(u, 0xD83D, 0xDE00)
		case 5:
			u = append(u, uint16(0xD800+r.IntN(0x400)))
		case 6:
			if n := len(u); n > 0 && u[n-1] >= 0xD800 && u[n-1] <= 0xDBFF {
				u = append(u, 'x')
			}
			u = append(u, uint16(0xDC00+r.IntN(0x400)))
		}
	}
	return u
}

// ChuoiJSONNode trùng byte QuoteJSONString của JSON.stringify trên mọi chuỗi
// WTF-8 (spec SP2 §12.1 M4): mọi đơn vị 0x00–0x7F và mọi surrogate lẻ
// D800–DFFF đứng giữa hai chữ, rồi 5 000 chuỗi ngẫu nhiên (seed cố định).
func TestChuoiJSONNode_NhuQuoteJSONString(t *testing.T) {
	var vao [][]uint16
	for c := range uint16(0x80) {
		vao = append(vao, []uint16{'a', c, 'b'})
	}
	for c := uint16(0xD800); c <= 0xDFFF; c++ {
		vao = append(vao, []uint16{'a', c, 'b'}, []uint16{c})
	}
	r := rand.New(rand.NewPCG(2026, 1006))
	for range 5000 {
		vao = append(vao, chuoiNgauNhien(r))
	}
	sai := 0
	for _, u := range vao {
		s := wtf8(u...)
		var b bytes.Buffer
		ChuoiJSONNode(&b, s)
		if muon := quoteJSONString(donViThu(t, s)); b.String() != muon {
			if sai++; sai <= 5 {
				t.Errorf("ChuoiJSONNode(% x) = % x\nmuốn % x", s, b.String(), muon)
			}
		}
	}
	if sai > 0 {
		t.Errorf("%d/%d chuỗi lệch", sai, len(vao))
	}
}

// laSurrogateWTF8 chỉ xét hai byte đầu (ED A0..BF): tiền điều kiện là s
// WTF-8, nơi byte thứ ba luôn là byte nối 80..BF. Khoá tiền điều kiện ở bên
// gọi duy nhất nhận chuỗi lạ (WriteErr; mask.go nhận chuỗi của jsbody.Value,
// luôn WTF-8): (1) mọi ED b1 b2 (kể cả có byte theo sau) mà laWTF8 nhận và
// laSurrogateWTF8 đúng thì b2 là byte nối; (2) mọi surrogate D800…DFFF dạng 3
// byte là surrogate, U+D7FF, U+E000 và ED cụt thì không; (3) WriteErr với
// surrogate cụt (ED A0 rồi byte ASCII) đi đường json.Marshal và GIỮ byte ASCII
// đó — ChuoiJSONNode gọi thẳng trên chuỗi này sẽ nuốt nó.
func TestLaSurrogateWTF8_TienDieuKienWTF8(t *testing.T) {
	for b1 := range 256 {
		for b2 := range 256 {
			for _, duoi := range []string{"", "a", "\x80"} {
				s := string([]byte{0xED, byte(b1), byte(b2)}) + duoi
				if laWTF8(s) && laSurrogateWTF8(s, 0) && (b2 < 0x80 || b2 > 0xBF) {
					t.Fatalf("laWTF8(% x) đúng mà byte thứ ba không phải byte nối", s)
				}
			}
		}
	}
	for u := 0xD800; u <= 0xDFFF; u++ {
		s := string([]byte{0xED, byte(0x80 | (u>>6)&0x3F), byte(0x80 | u&0x3F)})
		if !laSurrogateWTF8(s, 0) || !laWTF8(s) {
			t.Fatalf("U+%04X (% x): laSurrogateWTF8 %v, laWTF8 %v; muốn cả hai đúng", u, s, laSurrogateWTF8(s, 0), laWTF8(s))
		}
	}
	for _, s := range []string{"\xed\x9f\xbf", "\xee\x80\x80", "\xed\xa0", "\xed", "x\xed\xa0"} {
		for i := range len(s) {
			if laSurrogateWTF8(s, i) {
				t.Errorf("laSurrogateWTF8(% x, %d) đúng, muốn sai", s, i)
			}
		}
	}
	w := httptest.NewRecorder()
	WriteErr(w, nil, http.StatusBadRequest, "x\xed\xa0Ay")
	if muon := bocThanCu(400, `{"success":false,"data":null,"msg":"x`+esc(0xFFFD)+esc(0xFFFD)+`Ay"}`); w.Body.String() != muon {
		t.Errorf("WriteErr(surrogate cụt) = %s, muốn %s (json.Marshal, giữ byte A)", w.Body.String(), muon)
	}
}

// WriteErr (spec SP2 §12.1 M4): msg UTF-8 hợp lệ ⇒ json.Marshal như mọi
// envelope (ID-009: <, >, &, U+2028 thành escape); msg WTF-8 có surrogate lẻ
// (lỗi whitelist mang key có surrogate lẻ, thông điệp V8 cắt đôi cặp) ⇒
// envelope ghi tay, msg như JSON.stringify của Express — Node offline của
// spec: key lẻ D800 ⇒ `property <esc D800> should not exist`; json.Marshal
// sẽ đổi mỗi byte của surrogate thành U+FFFD. Byte hỏng khác (không phải
// WTF-8, như byte thô FF của request-line, ID-010) ⇒ json.Marshal như cũ.
// Status và Content-Type như nhau ở mọi nhánh.
func TestWriteErr_MsgWTF8NhuJSONStringify(t *testing.T) {
	cu := func(msg string) string {
		b, err := json.Marshal(envelope{Success: false, Data: nil, Msg: msg})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const dau = `{"success":false,"data":null,"msg":`
	for _, tc := range []struct {
		ten, msg, muon string
	}{
		{"key whitelist có surrogate lẻ", "property \xed\xa0\x80 should not exist",
			dau + `"property ` + esc(0xD800) + ` should not exist"}`},
		{"surrogate cộng ký tự cần escape; <, &, U+2028 giữ nguyên như JSON.stringify",
			"\xed\xb0\x80\"\\\n\x01<&\xe2\x80\xa8é😀\xed\xaf\xbf",
			dau + `"` + esc(0xDC00) + `\"\\\n` + esc(0x01) + "<&\xe2\x80\xa8é😀" + esc(0xDBFF) + `"}`},
		{"UTF-8 hợp lệ ⇒ json.Marshal (ID-009)", "a<b>&\xe2\x80\xa8é",
			dau + `"a` + esc('<') + `b` + esc('>') + esc('&') + esc(0x2028) + `é"}`},
		{"byte hỏng không phải WTF-8 ⇒ json.Marshal (ID-010)", "Failed to decode param '\xff'",
			dau + `"Failed to decode param '` + esc(0xFFFD) + `'"}`},
		{"surrogate lẫn byte hỏng khác ⇒ json.Marshal", "\xed\xa0\x80\xff",
			dau + `"` + strings.Repeat(esc(0xFFFD), 4) + `"}`},
		{"ED không phải surrogate (U+D7FF) là UTF-8 hợp lệ", "\xed\x9f\xbf",
			dau + "\"\xed\x9f\xbf\"}"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			if utf8.ValidString(tc.msg) || strings.Contains(tc.ten, "json.Marshal") {
				if got := cu(tc.msg); got != tc.muon {
					t.Fatalf("kỳ vọng của ca sai: json.Marshal ra %s, ca ghi %s", got, tc.muon)
				}
			}
			for _, status := range []int{http.StatusBadRequest, http.StatusInternalServerError} {
				w := httptest.NewRecorder()
				WriteErr(w, nil, status, tc.msg)
				if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
					t.Errorf("%d: status %d, Content-Type %q", status, w.Code, w.Header().Get("Content-Type"))
				}
				if got, muon := w.Body.String(), bocThanCu(status, tc.muon); got != muon {
					t.Errorf("%d: thân\n% x\nmuốn\n% x", status, got, muon)
				}
				if !json.Valid(w.Body.Bytes()) {
					t.Errorf("%d: thân không phải JSON hợp lệ: %s", status, w.Body.String())
				}
			}
		})
	}

	t.Run("5 000 chuỗi ngẫu nhiên có surrogate lẻ ⇒ JSON.stringify", func(t *testing.T) {
		r := rand.New(rand.NewPCG(1006, 2026))
		dem := 0
		for dem < 5000 {
			s := wtf8(chuoiNgauNhien(r)...)
			if utf8.ValidString(s) {
				continue
			}
			dem++
			w := httptest.NewRecorder()
			WriteErr(w, nil, http.StatusBadRequest, s)
			if muon := bocThanCu(400, dau+quoteJSONString(donViThu(t, s))+"}"); w.Body.String() != muon || !json.Valid(w.Body.Bytes()) {
				t.Fatalf("WriteErr(% x):\n% x\nmuốn\n% x", s, w.Body.String(), muon)
			}
		}
	})
}

// SoJSNode = String(number) của JS (Number::toString, ECMA-262 §6.1.6.1.20;
// spec SP2 §13.1 M7: new_value của anonymize và audit.MaskPiiDeep dùng chung
// một bản). Cột muon là String(x) của Node v24.15.0 chạy lúc soạn plan 2c:
// dạng thập phân ngắn nhất đọc lại ra cùng double; mũ khi |x| < 1e-6 hay
// |x| ≥ 1e21 (không có số 0 đệm ở mũ, có dấu "+"); -0 ⇒ "0".
func TestSoJSNode_NhuNumberToString(t *testing.T) {
	for _, tc := range []struct {
		x    float64
		muon string
	}{
		{math.Copysign(0, -1), "0"},
		{0, "0"},
		{0.1000000000000000055511151231257827, "0.1"},
		{12345678901234567890, "12345678901234567000"},
		{999999999999999900000, "999999999999999900000"},
		{1e21, "1e+21"},
		{-1.5e300, "-1.5e+300"},
		{1.7976931348623157e308, "1.7976931348623157e+308"},
		{1e-6, "0.000001"},
		{0.000001234, "0.000001234"},
		{1e-7, "1e-7"},
		{-1e-7, "-1e-7"},
		{5e-324, "5e-324"},
		{123.456, "123.456"},
		{9007199254740992, "9007199254740992"},
		{100, "100"},
		{math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
	} {
		if got := SoJSNode(tc.x); got != tc.muon {
			t.Errorf("SoJSNode(%v) = %q, muốn %q", tc.x, got, tc.muon)
		}
	}
}

// bocThanCu đổi thân lỗi cũ {"success":false,"data":null,"msg":M} thành thân
// buildErrorBody cùng chuỗi JSON M (message = msg, ngoài ngữ cảnh).
func bocThanCu(status int, cu string) string {
	mj := strings.TrimSuffix(strings.TrimPrefix(cu, `{"success":false,"data":null,"msg":`), "}")
	return `{"success":false,"data":null,"msg":` + mj + `,"message":` + mj + `,"code":"` +
		TenTrangThai(status) + `","statusCode":` + strconv.Itoa(status) + `,"correlationId":"unknown"}`
}
