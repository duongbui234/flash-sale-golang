package jsjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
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
	// SỐ ca của probe khi chốt hợp đồng 1b.2: 73 + 31 + 40 = 144 (M17). testdata do
	// Node sinh và CI không chạy lại Node, nên một lần `--ghi` rớt ca (sửa probe,
	// hay tool ghi file giải mã escape) phải làm test đỏ chứ không âm thầm yếu đi.
	if len(doc.Ca) < soCaToiThieu {
		t.Fatalf("testdata có %d ca, hợp đồng 1b.2 đòi ít nhất %d (chạy node scripts/probe/p-jsjson.mjs --ghi)",
			len(doc.Ca), soCaToiThieu)
	}
	return doc.Ca
}

// soCaToiThieu và caBatBuoc là ràng buộc tối thiểu của testdata.
const soCaToiThieu = 144

// caBatBuoc: các ca mà hợp đồng 1b.2 dựa vào — không được biến mất khỏi
// testdata dù số ca tổng vẫn đủ. Thiếu một ca ở đây là mất một luật cụ thể
// của JSON.stringify(JSON.parse(…)).
var caBatBuoc = []string{
	"key-so-nguyen-len-truoc",          // key "10" lên trước key chữ
	"key-so-nguyen-tang-dan",           // key "2" xếp theo SỐ, không theo byte
	"key-01-khong-phai-chi-so",         // "01" giữ thứ tự xuất hiện
	"key-am-khong-phai-chi-so",         // "-1" giữ thứ tự xuất hiện
	"key-4294967294-la-chi-so",         // 2^32−2 là chỉ số mảng cuối cùng
	"key-4294967295-khong-phai-chi-so", // 2^32−1 thì không
	"key-trung-gia-tri-sau-thang",      // key trùng: giá trị sau thắng, vị trí đầu
	"seed-sp1b-305",                    // đúng jsonb của seed 1b.2 (key "10000")
	"so-1.0",                           // 1.0 ⇒ 1
	"so-1e21",                          // ngưỡng sang dạng mũ
	"so-1e-7",                          // ngưỡng dưới
	"so-am-0",                          // -0 ⇒ 0
	"so-tran-duong",                    // tràn double ⇒ null
	"chuoi-u2028-u2029-escape",         // U+2028/2029 KHÔNG bị escape lại
	"chuoi-u2028-u2029-tho",
}

// M17: docCaNode chỉ đếm ca; ca bắt buộc của hợp đồng phải có MẶT theo tên.
func TestTestdata_DuCaBatBuoc(t *testing.T) {
	co := map[string]bool{}
	for _, ca := range docCaNode(t) {
		co[ca.Ten] = true
	}
	for _, ten := range caBatBuoc {
		if !co[ten] {
			t.Errorf("testdata thiếu ca bắt buộc %q (chạy node scripts/probe/p-jsjson.mjs --ghi)", ten)
		}
	}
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
// tiến trình). Đúng ngưỡng thì vẫn chạy.
//
// Số đo thật (T2(a) của review cuối, Node v24.15.0): JSON.parse qua được mọi
// độ sâu đã thử; JSON.stringify mới ném RangeError, từ khoảng 4500 tầng. PG
// dev nhận jsonb lồng ≥ 6000 tầng. Nên ở dải khoảng 4500…10000 tầng Nest trả
// 500 còn Go trả 200 — ID-013. Dải đó chỉ tới được bằng SQL tay (ghi qua API
// thì Prisma cũng phải JSON.stringify), nên không đổi DoSauToiDa ở lát này.
func TestNormalize_LongQuaSau_Loi(t *testing.T) {
	vua := strings.Repeat("[", DoSauToiDa) + strings.Repeat("]", DoSauToiDa)
	if got, err := Normalize([]byte(vua)); err != nil || string(got) != vua {
		t.Errorf("lồng đúng %d tầng: err=%v, ra %d byte; muốn nguyên văn", DoSauToiDa, err, len(got))
	}
	qua := "[" + vua + "]"
	if _, err := Normalize([]byte(qua)); !errors.Is(err, ErrLongQuaSau) {
		t.Errorf("lồng %d tầng: err=%v, muốn lỗi ErrLongQuaSau", DoSauToiDa+1, err)
	}
	quaObj := strings.Repeat(`{"a":`, DoSauToiDa+1) + "1" + strings.Repeat("}", DoSauToiDa+1)
	_, err := Normalize([]byte(quaObj))
	if !errors.Is(err, ErrLongQuaSau) {
		t.Errorf("object lồng %d tầng: err=%v, muốn lỗi ErrLongQuaSau", DoSauToiDa+1, err)
	}
	// Chữ lỗi giữ nguyên dạng cũ (log của route dựa vào nó): sentinel + vị trí byte.
	if want := fmt.Sprintf("jsjson: lồng quá sâu tại byte %d", 5*DoSauToiDa); err == nil || err.Error() != want {
		t.Errorf("object lồng %d tầng: err=%v, muốn %q", DoSauToiDa+1, err, want)
	}
}

// Trần chi phí (M7). Chi phí của Normalize phải TUYẾN TÍNH theo kích thước
// đầu vào, kể cả khi MỌI tầng object đều cần xếp lại key (key chỉ số
// mảng hoặc key trùng). Bản đầu tiên dựng LẠI toàn bộ đoạn output của object
// mỗi lần xếp, nên object lồng nhau tốn O(độ sâu × kích thước): hai mẫu dưới
// đây (60 KB) cấp phát 162 MB và 324 MB — 2710× và 5410× đầu vào, hàng trăm ms
// CPU cho MỘT giá trị. service.Detail gọi Normalize cho sku_attributes của view
// và cho TỪNG sku, nên một sản phẩm 50 SKU như vậy đủ làm một GET detail tốn
// hàng giây CPU.
//
// Trần 16× là mức rộng rãi cho cách ghi MỖI BYTE ĐÚNG MỘT LẦN: bộ đệm out, bộ
// đệm ghép cuối và ba mảng ghi chú thành viên đều tuyến tính theo đầu vào.
// Đo bằng runtime.MemStats.TotalAlloc: cộng dồn, không phụ thuộc GC.
func TestNormalize_TranCapPhatTheoDoSau(t *testing.T) {
	for _, ca := range []struct{ ten, vao, ra string }{
		// Mỗi tầng có key chỉ số đứng SAU key chữ ⇒ tầng nào cũng phải xếp lại.
		{"hai-key-moi-tang-deu-xep-lai",
			strings.Repeat(`{"b":0,"1":`, 5000) + "0" + strings.Repeat("}", 5000),
			strings.Repeat(`{"1":`, 5000) + "0" + strings.Repeat(`,"b":0}`, 5000)},
		// Mỗi tầng chỉ một key chỉ số ⇒ thứ tự đã đúng, không phải dựng lại gì.
		{"mot-key-chi-so-moi-tang",
			strings.Repeat(`{"1":`, 9999) + "0" + strings.Repeat("}", 9999),
			strings.Repeat(`{"1":`, 9999) + "0" + strings.Repeat("}", 9999)},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			raw := []byte(ca.vao)
			if got, err := Normalize(raw); err != nil || string(got) != ca.ra {
				t.Fatalf("Normalize: err=%v, ra %d byte; muốn %d byte đúng văn", err, len(got), len(ca.ra))
			}
			var truoc, sau runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&truoc)
			got, err := Normalize(raw)
			runtime.ReadMemStats(&sau)
			runtime.KeepAlive(got)
			if err != nil {
				t.Fatal(err)
			}
			capPhat, tran := sau.TotalAlloc-truoc.TotalAlloc, uint64(16*len(raw))
			if capPhat > tran {
				t.Errorf("vào %d byte, cấp phát %d byte (%.1f×); trần %d byte (16×)",
					len(raw), capPhat, float64(capPhat)/float64(len(raw)), tran)
			}
		})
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
			if hopLe && !errors.Is(err, ErrLongQuaSau) {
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
