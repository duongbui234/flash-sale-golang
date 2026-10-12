package authdiff

// Chốt ca treo NB-058 (spec SP2 §13.7 điểm 5, §13.4.3; hợp đồng 2c §0 "LUẬT AN
// TOÀN" mục 6, §2 Task 8, §3 mục 6): Decimal giả (toStringTag) trong values
// của __prismaRawParameters__ làm decimal.js của Nest lặp vô hạn SAU UPDATE —
// event loop treo, user đã scrub. Ca đó chỉ được chạy trong tiến trình con có
// hạn giờ của p-anonymize-ly-do.mjs, không bao giờ tới Nest sống. Ba nơi chặn:
// lớp chốt 1 của golden sống (TestYeuCauGoldenSong_Anonymize, Task 8), loader
// golden offline và --chup (Task 9), bộ dựng kịch bản authdiff (Task 10).

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// bomUTF8: body-parser của Nest bỏ MỘT BOM đầu trước JSON.parse.
var bomUTF8 = []byte("\xef\xbb\xbf")

// khungNB058: một tầng object hay mảng đang quét. Object: choKhoa (token kế là
// key), khoa (key của giá trị kế), decimal ("$type" mang đúng "Decimal" ở bất
// kỳ lần khai nào), valueMo ("value" mở bằng "{" hay "[" ở bất kỳ lần khai nào).
type khungNB058 struct {
	object, choKhoa, decimal, valueMo bool
	khoa                              string
}

// tokenDecimalGia: giá trị toStringTag mà Decimal.isDecimal của decimal.js
// (isDecimalInstance của Prisma) nhận — so đúng chữ (===).
const tokenDecimalGia = "[object Decimal]"

// LaCaTreoNB058: thân (văn bản JSON) khớp MỘT trong hai luật (OR):
//   - luật object: ở bất kỳ tầng nào (kể cả dưới "__proto__", kể cả key
//     trùng), một object mà trong đó có key "$type" mang chuỗi đúng chữ
//     "Decimal" VÀ key "value" mở bằng "{" hay "[";
//   - luật ghép (B1-I1, review cuối 2c): sau giải escape, có token chuỗi (key
//     hay giá trị) đúng chữ "[object Decimal]" ở bất kỳ đâu VÀ key "$type"
//     mang chuỗi đúng chữ "Decimal" ở bất kỳ đâu. Ro của Prisma 7.8.0 ghép
//     object qua prototype (key "__proto__" đặt prototype; fp/yp đọc $type,
//     value qua prototype) nên hai key không cần chung một object; hai token
//     là điều kiện cần của isDecimalInstance và nhánh Decimal của yp.
//
// Quét bằng encoding/json Decoder.Token (không giới hạn độ sâu; test/ không
// import internal/). Văn bản không phải JSON hợp lệ ⇒ false. Rộng hơn chữ
// §13.4.3 (an toàn hơn). Bản JS laCaTreoNB058 (Task 9, p-auth-offline.mjs)
// cùng định nghĩa. Thân nén hay mã hoá khác UTF-8: ChotThanNB058.
//
// Hai chi tiết theo body-parser của Nest: bỏ một BOM UTF-8 đầu (thân có BOM
// vẫn là JSON với Nest); đúng MỘT giá trị gốc (JSON.parse từ chối giá trị thứ
// hai hay rác phía sau ⇒ 400, không tới handler). Số đọc bằng UseNumber để số
// ngoài miền double (1e400) không làm hỏng quét.
func LaCaTreoNB058(than []byte) bool {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(than, bomUTF8)))
	d.UseNumber()
	var ngan []*khungNB058
	co, xongGoc := false, false
	// Luật ghép: coTag ("[object Decimal]" ở bất kỳ đâu), coType ("$type":
	// "Decimal" ở bất kỳ đâu).
	coTag, coType := false, false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return xongGoc && (co || (coTag && coType))
		}
		if err != nil || xongGoc {
			return false // JSON hỏng, hay có thêm giá trị sau giá trị gốc
		}
		if dl, ok := tok.(json.Delim); ok && (dl == '}' || dl == ']') {
			ngan = ngan[:len(ngan)-1]
			xongGoc = len(ngan) == 0
			continue
		}
		var tren *khungNB058
		if len(ngan) > 0 {
			tren = ngan[len(ngan)-1]
		}
		if s, ok := tok.(string); ok && s == tokenDecimalGia {
			coTag = true // key hay giá trị
		}
		if tren != nil && tren.object && tren.choKhoa {
			tren.khoa, _ = tok.(string)
			tren.choKhoa = false
			continue
		}
		dl, laDelim := tok.(json.Delim)
		if tren != nil && tren.object {
			if s, ok := tok.(string); ok && tren.khoa == "$type" && s == "Decimal" {
				tren.decimal = true
				coType = true
			}
			if laDelim && tren.khoa == "value" {
				tren.valueMo = true
			}
			co = co || (tren.decimal && tren.valueMo)
			tren.choKhoa = true
		}
		switch {
		case laDelim && dl == '{':
			ngan = append(ngan, &khungNB058{object: true, choKhoa: true})
		case laDelim && dl == '[':
			ngan = append(ngan, &khungNB058{})
		case len(ngan) == 0:
			xongGoc = true // giá trị gốc là số, chuỗi, true, false hay null
		}
	}
}

// tranGiaiNen: trần byte sau giải nén mà chốt quét — lớn hơn nhiều trần 100 KB
// của body-parser (thân giải ra lớn hơn thì Nest 413 trước JSON.parse).
const tranGiaiNen = 8 << 20

// ChotThanNB058: lỗi (luôn nhắc "NB-058") khi thân than, gửi với header h (tên
// không phân biệt hoa thường), là — hay có thể là — ca treo NB-058 theo văn
// bản mà body-parser của Nest đưa tới JSON.parse (T8-1, T9-3, T10-1 của review
// lát 2c: chốt quét byte thô thì mù với thân nén hay mã hoá khác UTF-8). Chốt
// chung của lớp 1 golden sống, loader golden (requests.yaml và golden offline
// đã ghi) và bộ dựng kịch bản authdiff. Bản JS loiChotNB058
// (p-auth-offline.mjs) cùng luật, trừ br (JS giải bằng zlib).
//   - Content-Encoding (mọi dòng, tách dấu phẩy, bỏ khoảng trắng, không phân
//     biệt hoa thường; "identity" và rỗng bỏ qua): gzip, x-gzip ⇒ giải gzip;
//     deflate ⇒ giải zlib (createInflate của body-parser); lỗi giữa chừng
//     (vd rác sau member) ⇒ quét phần đã giải; br ⇒ từ chối (body-parser giải
//     được, Go không có bộ giải trong stdlib); mã khác, hay hơn một mã ⇒ từ
//     chối (body-parser 415, nhưng chốt không đoán).
//   - Charset (mọi header Content-Type; tên chuẩn hoá như iconv-lite: chữ
//     thường, bỏ mọi ký tự ngoài [0-9a-z] — nên quoted-pair "u\tf-16le" vẫn
//     là utf16le): có utf16 hay ucs2 ⇒ quét thêm bản giải UTF-16 LE và BE; có
//     utf32 hay ucs4 ⇒ thêm UTF-32 LE và BE; có utf7 ⇒ từ chối (iconv-lite
//     giải được, Go không); charset khác ⇒ chỉ byte thô.
//   - Luôn quét byte thô và byte sau giải nén (LaCaTreoNB058).
//
// Thân rỗng ⇒ nil.
func ChotThanNB058(than []byte, h map[string][]string) error {
	if len(than) == 0 {
		return nil
	}
	var ma []string
	for k, vs := range h {
		if !strings.EqualFold(k, "Content-Encoding") {
			continue
		}
		for _, v := range vs {
			for _, m := range strings.Split(v, ",") {
				if m = strings.ToLower(strings.TrimSpace(m)); m != "" && m != "identity" {
					ma = append(ma, m)
				}
			}
		}
	}
	ungVien := [][]byte{than}
	switch {
	case len(ma) > 1:
		return fmt.Errorf("chốt NB-058: Content-Encoding hơn một mã %q — không suy được văn bản Nest thấy, từ chối", ma)
	case len(ma) == 1 && ma[0] == "br":
		return errors.New("chốt NB-058: Content-Encoding br — body-parser của Nest giải được, Go không có bộ giải " +
			"(stdlib) để quét ca treo, từ chối")
	case len(ma) == 1:
		var r io.Reader
		var err error
		switch ma[0] {
		case "gzip", "x-gzip":
			r, err = gzip.NewReader(bytes.NewReader(than))
		case "deflate":
			r, err = zlib.NewReader(bytes.NewReader(than))
		default:
			return fmt.Errorf("chốt NB-058: Content-Encoding lạ %q — không giải được để quét ca treo, từ chối", ma[0])
		}
		if err == nil {
			b, _ := io.ReadAll(io.LimitReader(r, tranGiaiNen)) // lỗi giữa chừng: quét phần đã giải
			ungVien = append(ungVien, b)
		}
	}
	u16, u32 := false, false
	for k, vs := range h {
		if !strings.EqualFold(k, "Content-Type") {
			continue
		}
		for _, v := range vs {
			ten := strings.Map(func(r rune) rune {
				r = unicode.ToLower(r)
				if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
					return r
				}
				return -1
			}, v)
			if strings.Contains(ten, "utf7") {
				return fmt.Errorf("chốt NB-058: charset utf-7 (Content-Type %q) — iconv-lite của Nest giải được, Go "+
					"không có bộ giải để quét ca treo, từ chối", v)
			}
			u16 = u16 || strings.Contains(ten, "utf16") || strings.Contains(ten, "ucs2")
			u32 = u32 || strings.Contains(ten, "utf32") || strings.Contains(ten, "ucs4")
		}
	}
	for _, b := range ungVien {
		vb := [][]byte{b}
		if u16 {
			vb = append(vb, giaiUTF16(b, false), giaiUTF16(b, true))
		}
		if u32 {
			vb = append(vb, giaiUTF32(b, false), giaiUTF32(b, true))
		}
		for _, x := range vb {
			if LaCaTreoNB058(x) {
				return errors.New("chốt NB-058: thân là ca treo NB-058 (Decimal giả trong values: decimal.js của Nest " +
					"lặp vô hạn sau UPDATE) — không bao giờ gửi")
			}
		}
	}
	return nil
}

// giaiUTF16: b đọc như UTF-16 (be: big-endian) ra UTF-8; byte lẻ cuối bỏ,
// surrogate lẻ ⇒ U+FFFD. BOM (U+FEFF) giữ — LaCaTreoNB058 bỏ một BOM.
func giaiUTF16(b []byte, be bool) []byte {
	u := make([]uint16, len(b)/2)
	for i := range u {
		if be {
			u[i] = binary.BigEndian.Uint16(b[2*i:])
		} else {
			u[i] = binary.LittleEndian.Uint16(b[2*i:])
		}
	}
	return []byte(string(utf16.Decode(u)))
}

// giaiUTF32: b đọc như UTF-32 ra UTF-8; byte thừa cuối bỏ, giá trị ngoài
// Unicode hay surrogate ⇒ U+FFFD.
func giaiUTF32(b []byte, be bool) []byte {
	r := make([]rune, len(b)/4)
	for i := range r {
		var v uint32
		if be {
			v = binary.BigEndian.Uint32(b[4*i:])
		} else {
			v = binary.LittleEndian.Uint32(b[4*i:])
		}
		if v > unicode.MaxRune || (v >= 0xd800 && v <= 0xdfff) {
			v = utf8.RuneError
		}
		r[i] = rune(v)
	}
	return []byte(string(r))
}
