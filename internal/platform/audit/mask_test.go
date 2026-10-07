package audit

// Unit test của MaskPiiDeep (spec SP2 §12.1 M6, §4.5, A36; hợp đồng 2b §2
// Task 4). Mốc so sánh là corpus testdata/mask-node.jsonl do
// scripts/probe/p-pii.mjs sinh từ maskPiiDeep THẬT của Nest (dist), không sửa
// tay; test không cần Postgres.

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// caMask là một dòng của testdata/mask-node.jsonl: văn bản JSON vào và
// JSON.stringify(maskPiiDeep(JSON.parse(vaoJSON))) của Node.
type caMask struct {
	ID      string `json:"id"`
	VaoJSON string `json:"vaoJSON"`
	RaJSON  string `json:"raJSON"`
}

// docCorpusMask đọc corpus, kiểm dòng đầu `_dau` (hợp đồng 2b "Cách viết phần
// plan": Node v24.15.0, đúng script, "KHÔNG sửa tay") và đúng ba trường mỗi ca.
func docCorpusMask(t *testing.T) []caMask {
	t.Helper()
	b, err := os.ReadFile("testdata/mask-node.jsonl")
	if err != nil {
		t.Fatalf("đọc corpus (sinh bằng node scripts/probe/p-pii.mjs): %v", err)
	}
	dong := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	var dau struct {
		Dau *struct{ Node, Script, GhiChu string } `json:"_dau"`
	}
	if err := json.Unmarshal([]byte(dong[0]), &dau); err != nil || dau.Dau == nil || dau.Dau.Node != "v24.15.0" ||
		dau.Dau.Script != "scripts/probe/p-pii.mjs" || dau.Dau.GhiChu != "Sinh từ Node — KHÔNG sửa tay" {
		t.Fatalf("dòng đầu corpus sai: %s", dong[0])
	}
	var ds []caMask
	for _, d := range dong[1:] {
		var c caMask
		dec := json.NewDecoder(strings.NewReader(d))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil || c.ID == "" || c.VaoJSON == "" || c.RaJSON == "" {
			t.Fatalf("dòng corpus hỏng (%v): %s", err, d)
		}
		ds = append(ds, c)
	}
	return ds
}

// Cùng văn bản JSON vào ⇒ cùng byte ra với maskPiiDeep + JSON.stringify của
// Node, trên mọi ca của corpus: email qua isEmail (nháy kép có '@', unicode,
// cặp surrogate ở domain, user 64 byte…), 23 tên PII × kiểu giá trị (null, số
// kể cả -0 và tràn ±1e400, bool, object, mảng, chuỗi có cặp hay nửa cặp
// surrogate), key thường và key gần giống, lồng, thứ tự key (chỉ số mảng, key
// trùng, escape trong key), __proto__ bị bỏ, số và chuỗi ở chỗ không mask,
// new_value của 2a/2b.
func TestMaskPiiDeep_KhopCorpusNode(t *testing.T) {
	ds := docCorpusMask(t)
	soLech := 0
	for _, c := range ds {
		ra, err := MaskPiiDeep(json.RawMessage(c.VaoJSON))
		if err != nil {
			t.Errorf("%s: MaskPiiDeep lỗi %v", c.ID, err)
			soLech++
		} else if string(ra) != c.RaJSON {
			t.Errorf("%s: vào %s\n  Go   %s\n  Node %s", c.ID, c.VaoJSON, ra, c.RaJSON)
			soLech++
		}
		if soLech >= 20 {
			t.Fatalf("dừng sau %d ca lệch", soLech)
		}
	}
	t.Logf("%d ca khớp Node", len(ds)-soLech)
}

// soEmailToiThieu và caMaskBatBuoc: corpus do Node sinh và CI không chạy lại
// Node, nên một lần sinh lại rớt ca phải làm test đỏ chứ không âm thầm yếu đi
// (tiền lệ jsjson.caBatBuoc). Lượt sinh khi soạn plan 2b: 1 394 email qua
// isEmail, 2 304 ca.
const soEmailToiThieu = 1300

var caMaskBatBuoc = []string{
	// sáu ca Node offline của spec §12.1 M6
	"m6-thuong", "m6-ngan", "m6-nhay-kep", "m6-nhieu-a-con", "m6-unicode", "m6-ngoai-bmp",
	"pii-phone-so-tran",                           // String(Infinity) ⇒ "In****nity", không phải null
	"pii-phone-so-am-0",                           // String(-0) = "0" ⇒ ngắn hơn 4
	"pii-phone-chuoi-cap-surrogate",               // 4 đơn vị cuối bắt đầu bằng nửa sau của cặp
	"pii-phone-chuoi-3-unicode",                   // 3 đơn vị UTF-16 (9 byte) ⇒ ngắn hơn 4
	"pii-email-chuoi-hai-a-con",                   // split('@') chỉ lấy hai phần đầu
	"pii-email-null",                              // null ⇒ ""
	"pii-email-object",                            // object dưới key PII ⇒ "********", không đi vào trong
	"proto-object", "proto-escape", "proto-trung", // __proto__ biến mất, kể cả viết bằng escape
	"thu-tu-chi-so", "thu-tu-chi-so-bien", "thu-tu-trung-email", "thu-tu-key-escape",
	"khoa-Email", "khoa-ip", "khoa-ipAddress", // key gần giống, ip chỉ mask ở log
	"so-tran", "so-am-0", "so-1e21", "so-1e-7", // JSON.stringify của số
	"chuoi-surrogate-le", "chuoi-html-dong", // escape theo QuoteJSONString, không như json.Marshal
	"gt-null", "gt-chuoi", "long-pii-la-object",
	"hai-a-sid", "hai-a-sid-reason", "hai-b-ip", "hai-b-ip-reason", "hai-b-registered",
}

// Dòng đầu, đủ ca bắt buộc, đủ 23 tên PII, đủ email qua isEmail; văn bản vào
// và ra là UTF-8 hợp lệ (surrogate lẻ chỉ ở dạng escape, như Prisma gửi).
func TestCorpusMask_DauVaPhuLop(t *testing.T) {
	ds := docCorpusMask(t)
	co := map[string]bool{}
	soEmail := 0
	for _, c := range ds {
		if co[c.ID] {
			t.Errorf("id trùng: %s", c.ID)
		}
		co[c.ID] = true
		if strings.HasPrefix(c.ID, "email-") {
			soEmail++
		}
		if !utf8.ValidString(c.VaoJSON) || !utf8.ValidString(c.RaJSON) {
			t.Errorf("%s: văn bản không phải UTF-8 hợp lệ", c.ID)
		}
	}
	if soEmail < soEmailToiThieu {
		t.Errorf("corpus có %d email qua isEmail, muốn ≥ %d", soEmail, soEmailToiThieu)
	}
	for _, id := range caMaskBatBuoc {
		if !co[id] {
			t.Errorf("thiếu ca bắt buộc %s", id)
		}
	}
	for ten := range tenPII {
		if !co["pii-"+ten+"-chuoi-dai"] {
			t.Errorf("thiếu ca của tên PII %q", ten)
		}
	}
	if len(tenPII) != 23 {
		t.Errorf("tenPII có %d tên, PII_FIELD_NAMES có 23", len(tenPII))
	}
}

// Văn bản không phải JSON (cụt, rỗng, nil, BOM, rác sau giá trị) hay lồng sâu
// hơn jsjson.DoSauToiDa ⇒ lỗi; chữ lỗi không trích đoạn nào của văn bản (bên
// gọi log được). Đúng DoSauToiDa tầng thì qua.
func TestMaskPiiDeep_LoiKhongTrichGiaTri(t *testing.T) {
	for _, c := range []struct {
		ten string
		vao json.RawMessage
	}{
		{"cụt", json.RawMessage(`{"email":"bi.mat@x.com"`)},
		{"rác sau giá trị", json.RawMessage(`{"email":"bi.mat@x.com"}x`)},
		{"rỗng", json.RawMessage{}},
		{"nil", nil},
		{"BOM", json.RawMessage("\xef\xbb\xbf{\"email\":\"bi.mat@x.com\"}")},
	} {
		ra, err := MaskPiiDeep(c.vao)
		if !errors.Is(err, errMaskKhongPhaiJSON) || ra != nil {
			t.Errorf("%s: MaskPiiDeep = (%s, %v), muốn (nil, errMaskKhongPhaiJSON)", c.ten, ra, err)
		}
		if err != nil && strings.Contains(err.Error(), "bi.mat") {
			t.Errorf("%s: chữ lỗi trích giá trị: %v", c.ten, err)
		}
	}
	sau := func(n int) json.RawMessage {
		return json.RawMessage(strings.Repeat(`{"a":[`, n/2) + strings.Repeat(`]}`, n/2))
	}
	if _, err := MaskPiiDeep(sau(jsjson.DoSauToiDa)); err != nil {
		t.Errorf("%d tầng: %v, muốn qua", jsjson.DoSauToiDa, err)
	}
	if _, err := MaskPiiDeep(sau(jsjson.DoSauToiDa + 2)); !errors.Is(err, errMaskQuaSau) {
		t.Errorf("%d tầng: %v, muốn errMaskQuaSau", jsjson.DoSauToiDa+2, err)
	}
	if _, err := MaskPiiDeep(json.RawMessage(strings.Repeat("[", jsjson.DoSauToiDa+1) +
		strings.Repeat("]", jsjson.DoSauToiDa+1))); !errors.Is(err, errMaskQuaSau) {
		t.Errorf("mảng %d tầng: %v, muốn errMaskQuaSau", jsjson.DoSauToiDa+1, err)
	}
}

// Kết quả là vùng nhớ mới: bên gọi sửa văn bản vào sau khi MaskPiiDeep trả về
// không đổi kết quả (Bo.Ghi chạy mask lúc gọi, INSERT chạy sau).
func TestMaskPiiDeep_KetQuaKhongDungChungVao(t *testing.T) {
	vao := []byte(`{"sid":"a"}`)
	ra, err := MaskPiiDeep(vao)
	if err != nil {
		t.Fatal(err)
	}
	copy(vao, `{"sid":"b"}`)
	if string(ra) != `{"sid":"a"}` {
		t.Errorf("kết quả = %s sau khi sửa văn bản vào, muốn {\"sid\":\"a\"}", ra)
	}
}

// donViUTF16 và chuoiWTF8 là nghịch đảo của nhau trên mọi dãy đơn vị UTF-16:
// cặp hợp lệ thành 4 byte, surrogate lẻ 3 byte ED A0..BF xx (kể cả nửa cao
// đứng cuối, nửa thấp đứng đầu, hai nửa ngược thứ tự).
func TestDonViUTF16_ChuoiWTF8_NghichDao(t *testing.T) {
	for _, u := range [][]uint16{
		{}, {'a'}, {0xe9, 0x1ec5}, {0xd83d, 0xde00}, {0xd83d}, {0xde00}, {0xde00, 0xd83d}, {'a', 0xd800, 'b', 0xdfff},
		{0xd800, 0xd800, 0xdc00}, {0xffff, 0xfeff, 0}, {0xdbff, 0xdfff},
	} {
		s := chuoiWTF8(u)
		if got := donViUTF16(s); !slices.Equal(got, u) {
			t.Errorf("donViUTF16(chuoiWTF8(%x)) = %x", u, got)
		}
	}
	if s := chuoiWTF8([]uint16{0xd83d, 0xde00}); s != "\xf0\x9f\x98\x80" {
		t.Errorf("cặp hợp lệ: % x, muốn 4 byte UTF-8", s)
	}
	if s := chuoiWTF8([]uint16{'a', 0xd83d}); s != "a\xed\xa0\xbd" {
		t.Errorf("nửa cao lẻ: % x, muốn ED A0 BD", s)
	}
	if s := chuoiWTF8([]uint16{0xdc00}); s != "\xed\xb0\x80" {
		t.Errorf("nửa thấp lẻ: % x, muốn ED B0 80", s)
	}
}
