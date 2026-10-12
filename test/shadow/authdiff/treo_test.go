package authdiff

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Ca treo NB-058 (spec SP2 §13.7 điểm 5, §13.4.3; hợp đồng 2c §0 "LUẬT AN
// TOÀN" mục 6, §2 Task 8): Decimal giả (toStringTag) trong values làm
// decimal.js của Nest lặp vô hạn SAU UPDATE. LaCaTreoNB058 là chốt chung của
// lớp 1 golden sống (Task 8), loader golden offline và bộ dựng kịch bản
// authdiff (Task 9, 10). Định nghĩa rộng hơn chữ §13.4.3: object ở bất kỳ tầng
// nào (kể cả dưới "__proto__", kể cả key trùng) có "$type" đúng chữ "Decimal"
// và "value" là object hay mảng. Hàm thuần, không mạng.
func TestLaCaTreoNB058(t *testing.T) {
	const decimalGia = `{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}`
	// escape dạng văn bản ghép bằng chuỗi (plan và file không có dòng chứa nó).
	dauType := `"` + "\\" + "u0024type" + `"`
	sau := strings.Repeat("[", 100000) + `{"$type":"Decimal","value":[1]}` + strings.Repeat("]", 100000)
	for _, c := range []struct {
		ten  string
		than string
		muon bool
	}{
		{"z15: toStringTag ngoài cây Raw (bộ tuần tự ném, không treo)", `{"reason":{"toStringTag":"[object Decimal]"}}`, false},
		{"y12: Decimal value chuỗi (ID-036, không treo)",
			`{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":"1.50"}}}`, false},
		{"NB-058 d:[1,0]", `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` + decimalGia + `}}}`, true},
		{"NB-058 d:[null]", `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` +
			`{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[null]}}}}`, true},
		{"dạng __proto__", `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` +
			decimalGia + `}}}}`, true},
		{"value là mảng", `{"a":{"$type":"Decimal","value":[1,0]}}`, true},
		{"value đứng trước $type", `{"a":{"value":{"d":[1]},"$type":"Decimal"}}`, true},
		{"key trùng: $type Decimal bị ghi đè", `{"a":{"$type":"Decimal","$type":"x","value":{}}}`, true},
		{"key trùng: value object bị ghi đè", `{"a":{"value":{},"value":"1","$type":"Decimal"}}`, true},
		{"key viết bằng escape", `{"a":{` + dauType + `:"Decimal","value":{}}}`, true},
		{"trong mảng gốc, sâu 100000 tầng", sau, true},
		{"BOM đầu (body-parser bỏ một BOM)", "\xef\xbb\xbf" + `{"$type":"Decimal","value":{}}`, true},
		{"khoảng trắng hai đầu", " \n\t{\"$type\":\"Decimal\",\"value\":[]}\r\n ", true},
		{"số ngoài miền double không làm hỏng quét", `{"n":1e400,"a":{"$type":"Decimal","value":{"d":[1e400]}}}`, true},
		{"$type và value ở hai object khác nhau", `{"a":{"$type":"Decimal"},"b":{"value":{}}}`, false},
		{"$type ở cha, value ở con", `{"$type":"Decimal","a":{"value":{}}}`, false},
		{"Decimal khác chữ", `{"$type":"decimal","value":{}}`, false},
		{"$type không phải chuỗi", `{"$type":["Decimal"],"value":{}}`, false},
		{"value là chuỗi mở bằng {", `{"$type":"Decimal","value":"{\"d\":[1,0]}"}`, false},
		{"value là số", `{"$type":"Decimal","value":1.5}`, false},
		{"JSON hỏng (thiếu ngoặc)", `{"$type":"Decimal","value":{`, false},
		{"hai giá trị gốc", `{} {"$type":"Decimal","value":{}}`, false},
		{"rác sau giá trị gốc", `{"$type":"Decimal","value":{}}x`, false},
		{"urlencoded", "reason[$type]=Decimal&reason[value][d][]=1", false},
		{"rỗng", "", false},
	} {
		t.Run(c.ten, func(t *testing.T) {
			if got := LaCaTreoNB058([]byte(c.than)); got != c.muon {
				t.Errorf("LaCaTreoNB058 = %v, muốn %v", got, c.muon)
			}
		})
	}
}

// Corpus reason của Node (Task 2(b), internal/iam/auth/testdata/ly-do-node.jsonl):
// mọi ca treo (loi "treo", chạy trong tiến trình con có hạn giờ) đều bị chốt
// nhận ra; ca không treo thì không (thân văn bản thô, bỏ qua trường khác).
func TestLaCaTreoNB058_KhopCorpusNode(t *testing.T) {
	f, err := os.Open("../../../internal/iam/auth/testdata/ly-do-node.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<26)
	treo, khong := 0, 0
	for sc.Scan() {
		var d struct {
			Dau     json.RawMessage `json:"_dau"`
			ID      string          `json:"id"`
			ThanB64 string          `json:"thanB64"`
			Loi     string          `json:"loi"`
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if d.Dau != nil {
			continue
		}
		than, err := base64.StdEncoding.DecodeString(d.ThanB64)
		if err != nil {
			t.Fatalf("%s: %v", d.ID, err)
		}
		la := d.Loi == "treo"
		if la {
			treo++
		} else {
			khong++
		}
		if got := LaCaTreoNB058(than); got != la {
			t.Errorf("%s (loi %q): LaCaTreoNB058 = %v, muốn %v", d.ID, d.Loi, got, la)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if treo < 3 || khong < 100 {
		t.Fatalf("corpus có %d ca treo, %d ca khác — muốn ≥ 3 và ≥ 100 (đọc sai file?)", treo, khong)
	}
	t.Logf("corpus: %d ca treo nhận ra, %d ca khác không bị chốt", treo, khong)
}
