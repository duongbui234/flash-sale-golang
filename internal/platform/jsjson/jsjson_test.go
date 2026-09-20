package jsjson

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// caNode là một ca trong testdata/node-json.json: văn bản JSON vào và
// JSON.stringify(JSON.parse(vao)) mà Node THẬT cho ra — ghi bằng
// `node scripts/probe/p-jsjson.mjs --ghi`, không sửa tay. Loi = JSON.parse ném
// SyntaxError (khi đó Ra là null).
type caNode struct {
	Ten string  `json:"ten"`
	Vao string  `json:"vao"`
	Ra  *string `json:"ra"`
	Loi bool    `json:"loi"`
}

func docCaNode(t testing.TB) []caNode {
	t.Helper()
	raw, err := os.ReadFile("testdata/node-json.json")
	if err != nil {
		t.Fatalf("đọc testdata (chạy node scripts/probe/p-jsjson.mjs --ghi): %v", err)
	}
	var doc struct {
		Ca []caNode `json:"ca"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("testdata hỏng: %v", err)
	}
	if len(doc.Ca) == 0 {
		t.Fatal("testdata không có ca nào")
	}
	return doc.Ca
}

// Bảng chính: mọi ca của probe phải ra ĐÚNG BYTE như Node (spec SP1 §11.B
// "Serialization"; KS1b mảng detail §3.2). Ca bắt buộc của hợp đồng 1b.2 nằm
// trong bảng: key "10", "2", "01", "4294967295", "-1"; số 1.0, 1e21, 1e-7,
// 123456789012345680000, -0; chuỗi có <b>&, tiếng Việt, U+2028; lồng nhau; mảng.
func TestNormalize_KhopNodeThat(t *testing.T) {
	coLoi, coRa := 0, 0
	for _, ca := range docCaNode(t) {
		t.Run(ca.Ten, func(t *testing.T) {
			got, err := Normalize([]byte(ca.Vao))
			if ca.Loi {
				if err == nil {
					t.Fatalf("Normalize(%q) = %s, muốn lỗi như JSON.parse (SyntaxError)", ca.Vao, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Normalize(%q): %v\nNode ra %s", ca.Vao, err, *ca.Ra)
			}
			if string(got) != *ca.Ra {
				t.Errorf("Normalize(%q)\n  Go   = %s\n  Node = %s", ca.Vao, got, *ca.Ra)
			}
		})
		if ca.Loi {
			coLoi++
		} else {
			coRa++
		}
	}
	if coLoi == 0 || coRa == 0 {
		t.Errorf("testdata có %d ca lỗi, %d ca ra giá trị — phải có cả hai loại", coLoi, coRa)
	}
}

// Cột jsonb NULL: pgx quét ra []byte nil. Prisma trả null, JSON.stringify in
// "null". Slice rỗng KHÁC nil thì lỗi như JSON.parse("") (ca loi-rong của
// probe): PG không bao giờ trả jsonb rỗng. Kết quả "null" là vùng nhớ riêng
// mỗi lần gọi — bên gọi sửa nó không ảnh hưởng lần sau.
func TestNormalize_Nil_Null(t *testing.T) {
	got, err := Normalize(nil)
	if err != nil || string(got) != "null" {
		t.Fatalf("Normalize(nil) = %q, %v; muốn \"null\", nil", got, err)
	}
	got[0] = 'X'
	if lan2, _ := Normalize(nil); string(lan2) != "null" {
		t.Errorf("Normalize(nil) lần hai = %q: dùng chung vùng nhớ với lần trước", lan2)
	}
	if got, err := Normalize([]byte{}); err == nil {
		t.Errorf("Normalize([]byte{}) = %q, muốn lỗi như JSON.parse(\"\")", got)
	}
}

// JSON.parse nhận chuỗi UTF-16 hợp lệ; PG chỉ trả UTF-8 hợp lệ. Byte hỏng là
// dữ liệu hỏng: trả lỗi, không lặng lẽ đổi thành U+FFFD như encoding/json.
// Surrogate mã hoá THẲNG bằng UTF-8 (ED A0 80) cũng là UTF-8 hỏng — surrogate
// lẻ chỉ vào được qua escape \udXXX.
func TestNormalize_UTF8Hong_Loi(t *testing.T) {
	for _, raw := range []string{"\"a\xffb\"", "{\"\xc3\x28\":1}", "\"\xed\xa0\x80\"", "[1,\xff]"} {
		if got, err := Normalize([]byte(raw)); err == nil {
			t.Errorf("Normalize(%q) = %s, muốn lỗi UTF-8", raw, got)
		}
	}
}

// Lồng quá sâu trả lỗi thay vì tràn stack (Go tăng stack tới 1 GB rồi chết cả
// tiến trình). V8 ném RangeError ở cùng cỡ độ sâu ⇒ cả hai bên đều 500. Đúng
// ngưỡng thì vẫn chạy.
func TestNormalize_LongQuaSau_Loi(t *testing.T) {
	vua := strings.Repeat("[", DoSauToiDa) + strings.Repeat("]", DoSauToiDa)
	if got, err := Normalize([]byte(vua)); err != nil || string(got) != vua {
		t.Errorf("lồng đúng %d tầng: err=%v, ra %d byte; muốn nguyên văn", DoSauToiDa, err, len(got))
	}
	qua := "[" + vua + "]"
	if _, err := Normalize([]byte(qua)); err == nil {
		t.Errorf("lồng %d tầng: muốn lỗi", DoSauToiDa+1)
	}
	quaObj := strings.Repeat(`{"a":`, DoSauToiDa+1) + "1" + strings.Repeat("}", DoSauToiDa+1)
	if _, err := Normalize([]byte(quaObj)); err == nil {
		t.Errorf("object lồng %d tầng: muốn lỗi", DoSauToiDa+1)
	}
}

// Chuẩn hoá lần hai không đổi gì: đầu ra đã ở dạng JSON.stringify.
func TestNormalize_LuyDang(t *testing.T) {
	for _, ca := range docCaNode(t) {
		if ca.Loi {
			continue
		}
		got, err := Normalize([]byte(*ca.Ra))
		if err != nil || string(got) != *ca.Ra {
			t.Errorf("%s: Normalize(%s) = %s, %v; muốn giữ nguyên", ca.Ten, *ca.Ra, got, err)
		}
	}
}

// Normalize không sửa raw và không trả slice chung vùng nhớ với raw: raw là
// buffer của pgx, có thể bị dùng lại sau khi dòng được quét.
func TestNormalize_KhongDungChungVungNhoVoiRaw(t *testing.T) {
	raw := []byte(`{"b":"x","1":"y"}`)
	goc := bytes.Clone(raw)
	got, err := Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, goc) {
		t.Errorf("raw bị sửa: %s", raw)
	}
	for i := range raw {
		raw[i] = 'Z'
	}
	if want := `{"1":"y","b":"x"}`; string(got) != want {
		t.Errorf("kết quả đổi theo raw: %s, muốn %s", got, want)
	}
}

// Hành vi CUỐI trên dây (hợp đồng 1b.2 Task 2, ID-009): Normalize KHÔNG escape
// <, >, &, U+2028, U+2029 — đúng byte của JSON.stringify. Nhưng DTO mang
// json.RawMessage đi qua json.Marshal của httpx.writeJSON, và encoding/json
// compact RawMessage với escapeHTML bật: năm ký tự đó thành \u003c, \u003e,
// \u0026, \u2028, \u2029. Parse ra thì hai bên bằng nhau nên differ và golden
// (so có cấu trúc) khớp; chỉ byte khác — đúng sai khác đã đăng ký ID-009.
// Thứ tự key, số và surrogate lẻ mà Normalize dựng thì json.Marshal giữ nguyên.
func TestNormalize_QuaJSONMarshalCuaHttpx_ID009(t *testing.T) {
	raw := []byte("{\"b\": \"<b>&\u2028\u2029\", \"10\": 1.0, \"s\": \"\\ud800\"}")
	chuan, err := Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"10\":1,\"b\":\"<b>&\u2028\u2029\",\"s\":\"\\ud800\"}"; string(chuan) != want {
		t.Fatalf("Normalize = %s\nmuốn %s", chuan, want)
	}
	trenDay, err := json.Marshal(struct {
		A json.RawMessage `json:"attributes"`
	}{chuan})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"attributes":{"10":1,"b":"\u003cb\u003e\u0026\u2028\u2029","s":"\ud800"}}`
	if string(trenDay) != want {
		t.Errorf("json.Marshal = %s\nmuốn     %s", trenDay, want)
	}
}

// FuzzNormalize so văn phạm với encoding/json (cùng RFC 8259 như JSON.parse):
//   - raw là UTF-8 hợp lệ, json.Valid, không quá sâu ⇔ Normalize không lỗi;
//   - đầu ra là JSON hợp lệ, luỹ đẳng;
//   - khi encoding/json đọc được cả hai (không tràn float64) thì cùng giá trị:
//     key trùng thì giá trị sau thắng ở cả hai, thứ tự key không ảnh hưởng map.
//
// `go test` chỉ chạy kho hạt giống (mọi ca của probe); chạy fuzz thật bằng
// `go test ./internal/platform/jsjson/ -run '^$' -fuzz FuzzNormalize -fuzztime 30s`.
func FuzzNormalize(f *testing.F) {
	for _, ca := range docCaNode(f) {
		f.Add([]byte(ca.Vao))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if raw == nil {
			raw = []byte{} // nil ⇒ "null" có chủ đích; fuzz chỉ xét văn bản JSON
		}
		got, err := Normalize(raw)
		hopLe := utf8.Valid(raw) && json.Valid(raw)
		if err != nil {
			if hopLe && !strings.Contains(err.Error(), "lồng quá") {
				t.Fatalf("Normalize(%q) lỗi %v, nhưng encoding/json coi là hợp lệ", raw, err)
			}
			return
		}
		if !hopLe {
			t.Fatalf("Normalize(%q) = %s, nhưng encoding/json coi là KHÔNG hợp lệ", raw, got)
		}
		if !json.Valid(got) {
			t.Fatalf("Normalize(%q) = %s: không phải JSON hợp lệ", raw, got)
		}
		lan2, err := Normalize(got)
		if err != nil || !bytes.Equal(lan2, got) {
			t.Fatalf("không luỹ đẳng: %s → %s (%v)", got, lan2, err)
		}
		var a, b any
		if json.Unmarshal(raw, &a) == nil && json.Unmarshal(got, &b) == nil && !reflect.DeepEqual(a, b) {
			t.Fatalf("Normalize(%q) = %s: khác giá trị theo encoding/json", raw, got)
		}
	})
}
