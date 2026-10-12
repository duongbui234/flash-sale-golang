package authdiff

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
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
		// B1-I1 (review cuối góc B1; bằng chứng bang-chung-review-cuoi/b1/): Ro
		// của Prisma 7.8.0 ghép object qua prototype (key "__proto__" đặt
		// prototype, fp/yp đọc $type/value qua prototype) — "$type" và "value"
		// không cần chung một object. Ba thân treo Ro/Z/K thật mà luật cũ cho
		// qua; luật ghép: chuỗi "[object Decimal]" ở bất kỳ đâu VÀ key "$type"
		// mang "Decimal" ở bất kỳ đâu.
		{"ghép __proto__ (B1-I1)", `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal"}},` +
			`"value":{"__prismaRawParameters__":true,"values":` + decimalGia + `}}}`, true},
		{"ghép __proto__ hai tầng (B1-I1)", `{"reason":{"__proto__":{"__proto__":{"__prismaRawParameters__":true,` +
			`"values":{"$type":"Decimal"}},"value":{"__prismaRawParameters__":true,"values":` + decimalGia + `}}}}`, true},
		{"object ghép trong mảng (B1-I1)", `{"reason":[{"x":{"__proto__":{"__prismaRawParameters__":true,` +
			`"values":{"$type":"Decimal"}},"value":{"__prismaRawParameters__":true,"values":` +
			`{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[null]}}}}]}`, true},
		{"luật ghép: hai token ở hai nhánh xa nhau", `{"a":[{"$type":"Decimal"}],"b":{"c":"[object Decimal]"}}`, true},
		{"luật ghép: [object Decimal] là key", `{"[object Decimal]":1,"x":{"$type":"Decimal"}}`, true},
		{"luật ghép: [object Decimal] viết bằng escape", `{"t":"` + "\\" + `u005bobject Decimal]","x":{"$type":"Decimal"}}`, true},
		{"luật ghép: $type viết bằng escape", `{"t":"[object Decimal]","x":{` + dauType + `:"Decimal"}}`, true},
		{"luật ghép: chỉ [object Decimal] (z15)", `{"t":"[object Decimal]","x":{"type":"Decimal"}}`, false},
		{"luật ghép: chỉ $type Decimal (y12)", `{"t":"[object decimal]","x":{"$type":"Decimal"}}`, false},
		{"luật ghép: [object Decimal] là chuỗi con", `{"t":"x[object Decimal]","x":{"$type":"Decimal"}}`, false},
		{"luật ghép: Decimal là key không phải giá trị của $type", `{"t":"[object Decimal]","$type":{"Decimal":1}}`, false},
		{"luật ghép: Decimal là giá trị của key khác", `{"t":"[object Decimal]","type":"Decimal","$typ":"Decimal"}`, false},
		{"luật ghép: JSON hỏng", `{"t":"[object Decimal]","x":{"$type":"Decimal"}`, false},
		{"luật ghép: rác sau giá trị gốc", `{"t":"[object Decimal]","x":{"$type":"Decimal"}} 1`, false},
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

// ChotThanNB058 (T8-1, T9-3, T10-1 của review lát 2c): chốt NB-058 xét văn bản
// mà body-parser của Nest đưa tới JSON.parse — giải Content-Encoding gzip,
// x-gzip, deflate; br, mã lạ hay hơn một mã ⇒ từ chối; charset utf-16*,
// utf-32* (kể cả viết bằng quoted-pair) ⇒ quét thêm bản giải LE và BE; utf-7
// ⇒ từ chối; charset khác ⇒ chỉ byte thô. Hàm thuần, không mạng.
func TestChotThanNB058(t *testing.T) {
	const treo = `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` +
		`{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}}}}`
	const thanGhep = `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal"}},` +
		`"value":{"__prismaRawParameters__":true,"values":{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}}}}`
	const sach = `{"reason":"binh thuong"}`
	gz := func(s string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		return b.Bytes()
	}
	zl := func(s string) []byte {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		return b.Bytes()
	}
	u16 := func(s string, be, bom bool) []byte {
		var u []uint16
		if bom {
			u = append(u, 0xfeff)
		}
		u = append(u, utf16.Encode([]rune(s))...)
		b := make([]byte, 0, 2*len(u))
		for _, x := range u {
			if be {
				b = append(b, byte(x>>8), byte(x))
			} else {
				b = append(b, byte(x), byte(x>>8))
			}
		}
		return b
	}
	u32 := func(s string, be bool) []byte {
		var b []byte
		for _, r := range s {
			if be {
				b = binary.BigEndian.AppendUint32(b, uint32(r))
			} else {
				b = binary.LittleEndian.AppendUint32(b, uint32(r))
			}
		}
		return b
	}
	h := func(kv ...string) map[string][]string {
		m := map[string][]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = append(m[kv[i]], kv[i+1])
		}
		return m
	}
	ct := func(cs string) map[string][]string { return h("Content-Type", "application/json; charset="+cs) }
	for _, c := range []struct {
		ten  string
		than []byte
		h    map[string][]string
		loi  string // "" ⇒ qua
	}{
		{"thô treo", []byte(treo), nil, "ca treo NB-058"},
		{"thô ghép prototype", []byte(thanGhep), nil, "ca treo NB-058"},
		{"thô sạch", []byte(sach), nil, ""},
		{"rỗng, br", nil, h("Content-Encoding", "br"), ""},
		{"gzip treo", gz(treo), h("Content-Encoding", "gzip"), "ca treo NB-058"},
		{"gzip ghép prototype", gz(thanGhep), h("Content-Encoding", "gzip"), "ca treo NB-058"},
		{"x-gzip treo", gz(treo), h("Content-Encoding", "x-gzip"), "ca treo NB-058"},
		{"GZIP hoa, khoảng trắng, tên header thường", gz(treo), h("content-encoding", " GZIP "), "ca treo NB-058"},
		{"deflate (zlib) treo", zl(treo), h("Content-Encoding", "deflate"), "ca treo NB-058"},
		{"gzip treo + rác sau member (quét phần đã giải)", append(gz(treo), "rac"...), h("Content-Encoding", "gzip"), "ca treo NB-058"},
		{"gzip sạch", gz(sach), h("Content-Encoding", "gzip"), ""},
		{"gzip hỏng (thân không nén) sạch", []byte(sach), h("Content-Encoding", "gzip"), ""},
		{"gzip hỏng (thân không nén) treo: byte thô", []byte(treo), h("Content-Encoding", "gzip"), "ca treo NB-058"},
		{"identity", []byte(sach), h("Content-Encoding", "identity"), ""},
		{"Content-Encoding rỗng", []byte(sach), h("Content-Encoding", ""), ""},
		{"br: Go không giải được ⇒ từ chối", []byte(sach), h("Content-Encoding", "br"), "Content-Encoding br"},
		{"Br hoa ⇒ từ chối", []byte(sach), h("content-encoding", "Br"), "Content-Encoding br"},
		{"mã lạ ⇒ từ chối", []byte(sach), h("Content-Encoding", "compress"), "Content-Encoding lạ"},
		{"hai mã một dòng ⇒ từ chối", gz(sach), h("Content-Encoding", "gzip, deflate"), "hơn một mã"},
		{"hai dòng ⇒ từ chối", gz(sach), h("Content-Encoding", "gzip", "content-encoding", "gzip"), "hơn một mã"},
		{"identity, gzip ⇒ giải gzip", gz(treo), h("Content-Encoding", "identity, gzip"), "ca treo NB-058"},
		{"utf-16le treo", u16(treo, false, false), ct("utf-16le"), "ca treo NB-058"},
		{"utf-16 BOM LE treo", u16(treo, false, true), ct("utf-16"), "ca treo NB-058"},
		{"utf-16 BE không BOM treo", u16(treo, true, false), ct("utf-16"), "ca treo NB-058"},
		{"utf-16be ghép prototype", u16(thanGhep, true, true), ct("UTF-16BE"), "ca treo NB-058"},
		{"utf-16 quoted-pair", u16(treo, false, false), ct(`"u\tf-16le"`), "ca treo NB-058"},
		{"utf-16 trong nháy chữ hoa", u16(treo, true, false), ct(`"UT\F-16"`), "ca treo NB-058"},
		{"utf-32le treo", u32(treo, false), ct("utf-32le"), "ca treo NB-058"},
		{"utf-32 BE treo", u32(treo, true), ct("utf-32"), "ca treo NB-058"},
		{"utf-32 quoted-pair", u32(treo, false), ct(`"utf-3\2"`), "ca treo NB-058"},
		{"gzip + utf-16 treo", gz(string(u16(treo, false, true))), ghep(h("Content-Encoding", "gzip"), ct("utf-16")), "ca treo NB-058"},
		{"utf-16 sạch", u16(sach, false, true), ct("utf-16"), ""},
		{"utf-32 sạch", u32(sach, true), ct("utf-32"), ""},
		{"utf-7 ⇒ từ chối", []byte(sach), ct("utf-7"), "utf-7"},
		{"utf-7 quoted-pair ⇒ từ chối", []byte(sach), ct(`"utf-\7"`), "utf-7"},
		{"latin1 thô treo", []byte(treo), ct("latin1"), "ca treo NB-058"},
		{"latin1 với byte UTF-16 treo: chỉ byte thô (Nest 415)", u16(treo, false, true), ct("latin1"), ""},
		{"utf-8 với byte UTF-16 treo: chỉ byte thô", u16(treo, false, false), ct("utf-8"), ""},
	} {
		t.Run(c.ten, func(t *testing.T) {
			err := ChotThanNB058(c.than, c.h)
			switch {
			case c.loi == "" && err != nil:
				t.Fatalf("ChotThanNB058 = %v, muốn qua", err)
			case c.loi != "" && err == nil:
				t.Fatalf("ChotThanNB058 qua, muốn lỗi chứa %q", c.loi)
			case c.loi != "" && (!strings.Contains(err.Error(), c.loi) || !strings.Contains(err.Error(), "NB-058")):
				t.Fatalf("ChotThanNB058 = %v, muốn lỗi chứa %q và NB-058", err, c.loi)
			}
		})
	}
}
