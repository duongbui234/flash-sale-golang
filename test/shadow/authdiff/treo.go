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
	"encoding/json"
	"io"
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

// LaCaTreoNB058: thân (văn bản JSON) có, ở bất kỳ tầng nào (kể cả dưới
// "__proto__", kể cả key trùng), một object mà trong đó có key "$type" mang
// chuỗi đúng chữ "Decimal" VÀ key "value" mở bằng "{" hay "[". Quét bằng
// encoding/json Decoder.Token (không giới hạn độ sâu; test/ không import
// internal/). Văn bản không phải JSON hợp lệ ⇒ false. Rộng hơn chữ §13.4.3 (an
// toàn hơn). Bản JS laCaTreoNB058 (Task 9, p-auth-offline.mjs) cùng định nghĩa.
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
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return co && xongGoc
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
		if tren != nil && tren.object && tren.choKhoa {
			tren.khoa, _ = tok.(string)
			tren.choKhoa = false
			continue
		}
		dl, laDelim := tok.(json.Delim)
		if tren != nil && tren.object {
			if s, ok := tok.(string); ok && tren.khoa == "$type" && s == "Decimal" {
				tren.decimal = true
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
