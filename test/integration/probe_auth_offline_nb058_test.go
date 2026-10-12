package integration

// Chốt NB-058 bản JS của scripts/probe/p-auth-offline.mjs (laCaTreoNB058,
// loiChotNB058 — lát 2c Task 9; B1-I1, T9-3 của review lát 2c) chạy như HÀM
// THUẦN: test trích đúng đoạn giữa hai dòng dấu "chốt NB-058: đầu/cuối" của
// probe, chạy bằng node trong một tiến trình không mạng (không Nest, không
// database, không Redis — thân treo không bao giờ tới app nào), rồi so:
//   - từng ca của bảng dưới với kỳ vọng, và với chốt Go authdiff.ChotThanNB058
//     (cùng luật; khác có chủ đích: br — JS giải bằng zlib, Go từ chối; rác sau
//     member gzip — Go quét phần đã giải, JS như body-parser coi lỗi ⇒ byte thô);
//   - corpus reason của Node (ly-do-node.jsonl): mọi ca treo bị nhận, 0 ca
//     khác bị nhận (đếm).

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
)

const (
	dauChotNB058  = "// ---- chốt NB-058: đầu"
	cuoiChotNB058 = "// ---- chốt NB-058: cuối"
)

// caChotJS: một ca gửi cho đoạn JS — thân (base64) và header.
type caChotJS struct {
	ThanB64 string            `json:"thanB64"`
	Header  map[string]string `json:"header"`
}

// chayChotJS: chạy loiChotNB058 của probe trên từng ca; trả lỗi (chuỗi, ""
// khi qua) theo thứ tự.
func chayChotJS(t *testing.T, cas []caChotJS) []string {
	t.Helper()
	if testing.Short() {
		t.Skip("cần node (make test-int)")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatalf("thiếu node: %v", err)
	}
	src, err := os.ReadFile(filepath.Join("..", "..", probeAuthOff))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i, j := strings.Index(s, dauChotNB058), strings.Index(s, cuoiChotNB058)
	if i < 0 || j < i || strings.Count(s, dauChotNB058) != 1 || strings.Count(s, cuoiChotNB058) != 1 {
		t.Fatalf("%s: không có đúng một đoạn %q … %q", probeAuthOff, dauChotNB058, cuoiChotNB058)
	}
	f := filepath.Join(t.TempDir(), "chot.cjs")
	harness := "'use strict';\nconst zlib = require('node:zlib');\n" +
		"require('node:net').Socket.prototype.connect = () => { throw new Error('không mạng'); };\n" +
		s[i:j] + "\nlet vao = '';\nprocess.stdin.on('data', (d) => (vao += d));\n" +
		"process.stdin.on('end', () => {\n  for (const c of JSON.parse(vao)) {\n" +
		"    const r = loiChotNB058(Buffer.from(c.thanB64, 'base64'), c.header);\n" +
		"    process.stdout.write(JSON.stringify(r ?? '') + '\\n');\n  }\n});\n"
	if err := os.WriteFile(f, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	vao, _ := json.Marshal(cas)
	cmd := exec.Command("node", f)
	cmd.Stdin = bytes.NewReader(vao)
	var ra, loi bytes.Buffer
	cmd.Stdout, cmd.Stderr = &ra, &loi
	if err := cmd.Run(); err != nil {
		t.Fatalf("node: %v\n%s", err, loi.String())
	}
	var kq []string
	sc := bufio.NewScanner(&ra)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var x string
		if err := json.Unmarshal(sc.Bytes(), &x); err != nil {
			t.Fatal(err)
		}
		kq = append(kq, x)
	}
	if len(kq) != len(cas) {
		t.Fatalf("node trả %d dòng, muốn %d", len(kq), len(cas))
	}
	return kq
}

func TestProbeAuthOffline_ChotNB058_HamThuan(t *testing.T) {
	const decimalGia = `{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[1,0]}`
	const treo = `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":` + decimalGia + `}}}`
	const sach = `{"reason":"binh thuong"}`
	gz := func(s string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		return b.Bytes()
	}
	zl := func(s string) []byte {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		return b.Bytes()
	}
	u16 := func(s string, be, bom bool) []byte {
		var u []uint16
		if bom {
			u = append(u, 0xfeff)
		}
		var b []byte
		for _, x := range append(u, utf16.Encode([]rune(s))...) {
			if be {
				b = binary.BigEndian.AppendUint16(b, x)
			} else {
				b = binary.LittleEndian.AppendUint16(b, x)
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
	// br: hai thân nén sẵn bằng zlib.brotliCompressSync của Node 24.15.0
	// (Go không có bộ nén br trong stdlib).
	brNen := func(t *testing.T, s string) []byte {
		t.Helper()
		out, err := exec.Command("node", "-e", "process.stdout.write(require('node:zlib').brotliCompressSync("+
			"Buffer.from(process.argv[1])).toString('base64'))", s).Output()
		if err != nil {
			t.Fatal(err)
		}
		b, err := base64.StdEncoding.DecodeString(string(out))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ce := func(v string) map[string]string { return map[string]string{"Content-Encoding": v} }
	ct := func(cs string) map[string]string {
		return map[string]string{"Content-Type": "application/json; charset=" + cs}
	}
	type ca struct {
		ten  string
		than []byte
		h    map[string]string
		loi  string // "" ⇒ qua
		khac bool   // Go khác JS có chủ đích (br, rác sau member)
	}
	var ds []ca
	// Ba thân ghép prototype của reviewer (B1-I1, bang-chung-review-cuoi/b1/)
	// và các ca luật cũ, luật ghép.
	for _, c := range []struct {
		ten, than string
		treo      bool
	}{
		{"B1-I1 ghép __proto__", `{"reason":{"__proto__":{"__prismaRawParameters__":true,"values":{"$type":"Decimal"}},` +
			`"value":{"__prismaRawParameters__":true,"values":` + decimalGia + `}}}`, true},
		{"B1-I1 __proto__ hai tầng", `{"reason":{"__proto__":{"__proto__":{"__prismaRawParameters__":true,` +
			`"values":{"$type":"Decimal"}},"value":{"__prismaRawParameters__":true,"values":` + decimalGia + `}}}}`, true},
		{"B1-I1 object ghép trong mảng", `{"reason":[{"x":{"__proto__":{"__prismaRawParameters__":true,` +
			`"values":{"$type":"Decimal"}},"value":{"__prismaRawParameters__":true,"values":` +
			`{"toStringTag":"[object Decimal]","s":1,"e":7,"d":[null]}}}}]}`, true},
		{"NB-058 d:[1,0]", treo, true},
		{"value đứng trước $type", `{"a":{"value":{"d":[1]},"$type":"Decimal"}}`, true},
		{"ghép: hai nhánh xa", `{"a":[{"$type":"Decimal"}],"b":{"c":"[object Decimal]"}}`, true},
		{"ghép: [object Decimal] là key", `{"[object Decimal]":1,"x":{"$type":"Decimal"}}`, true},
		{"ghép: escape", `{"t":"` + "\\" + `u005bobject Decimal]","x":{"` + "\\" + `u0024type":"Decimal"}}`, true},
		{"z15", `{"reason":{"toStringTag":"[object Decimal]"}}`, false},
		{"y12", `{"reason":{"__prismaRawParameters__":true,"values":{"$type":"Decimal","value":"1.50"}}}`, false},
		{"ghép: chuỗi con", `{"t":"x[object Decimal]","x":{"$type":"Decimal"}}`, false},
		{"ghép: Decimal là key", `{"t":"[object Decimal]","$type":{"Decimal":1}}`, false},
		{"ghép: JSON hỏng", `{"t":"[object Decimal]","x":{"$type":"Decimal"}`, false},
		{"ghép: rác sau gốc", `{"t":"[object Decimal]","x":{"$type":"Decimal"}} 1`, false},
	} {
		loi := ""
		if c.treo {
			loi = "ca treo NB-058"
		}
		ds = append(ds, ca{ten: c.ten, than: []byte(c.than), loi: loi})
	}
	ds = append(ds,
		ca{"gzip treo", gz(treo), ce("gzip"), "ca treo NB-058", false},
		ca{"x-gzip treo", gz(treo), ce("x-gzip"), "ca treo NB-058", false},
		ca{"GZIP hoa", gz(treo), map[string]string{"content-encoding": " GZIP "}, "ca treo NB-058", false},
		ca{"deflate treo", zl(treo), ce("deflate"), "ca treo NB-058", false},
		ca{"gzip sạch", gz(sach), ce("gzip"), "", false},
		ca{"gzip hỏng sạch", []byte(sach), ce("gzip"), "", false},
		ca{"gzip hỏng treo: byte thô", []byte(treo), ce("gzip"), "ca treo NB-058", false},
		ca{"gzip treo + rác sau member", append(gz(treo), "rac"...), ce("gzip"), "", true},
		ca{"mã lạ", []byte(sach), ce("compress"), "Content-Encoding lạ", false},
		ca{"hai mã", gz(sach), ce("gzip, deflate"), "hơn một mã", false},
		ca{"identity", []byte(sach), ce("identity"), "", false},
		ca{"utf-16le treo", u16(treo, false, false), ct("utf-16le"), "ca treo NB-058", false},
		ca{"utf-16 BOM LE treo", u16(treo, false, true), ct("utf-16"), "ca treo NB-058", false},
		ca{"utf-16 BE treo", u16(treo, true, false), ct("utf-16"), "ca treo NB-058", false},
		ca{"utf-16 quoted-pair", u16(treo, false, false), ct(`"u\tf-16le"`), "ca treo NB-058", false},
		ca{"utf-32le treo", u32(treo, false), ct("utf-32le"), "ca treo NB-058", false},
		ca{"utf-32 BE treo", u32(treo, true), ct("utf-32"), "ca treo NB-058", false},
		ca{"utf-16 sạch", u16(sach, false, true), ct("utf-16"), "", false},
		ca{"utf-7", []byte(sach), ct("utf-7"), "utf-7", false},
		ca{"latin1 với byte UTF-16 treo", u16(treo, false, true), ct("latin1"), "", false},
		ca{"br treo (JS giải)", brNen(t, treo), ce("br"), "ca treo NB-058", true},
		ca{"br sạch (JS giải)", brNen(t, sach), ce("br"), "", true},
		ca{"br hỏng sạch: byte thô", []byte(sach), ce("br"), "", true},
	)
	cas := make([]caChotJS, len(ds))
	for i, c := range ds {
		cas[i] = caChotJS{ThanB64: base64.StdEncoding.EncodeToString(c.than), Header: c.h}
	}
	kq := chayChotJS(t, cas)
	for i, c := range ds {
		t.Run(c.ten, func(t *testing.T) {
			js := kq[i]
			switch {
			case c.loi == "" && js != "":
				t.Errorf("JS loiChotNB058 = %q, muốn qua", js)
			case c.loi != "" && (!strings.Contains(js, c.loi) || !strings.Contains(js, "NB-058")):
				t.Errorf("JS loiChotNB058 = %q, muốn lỗi chứa %q và NB-058", js, c.loi)
			}
			h := map[string][]string{}
			for k, v := range c.h {
				h[k] = []string{v}
			}
			goLoi := authdiff.ChotThanNB058(c.than, h)
			if !c.khac && (goLoi != nil) != (js != "") {
				t.Errorf("Go ChotThanNB058 = %v, JS = %q — hai bản chốt phải cùng kết luận", goLoi, js)
			}
			if c.khac && goLoi == nil {
				t.Errorf("Go ChotThanNB058 qua ca %s — Go phải chặt hơn JS (từ chối br, quét phần gzip đã giải)", c.ten)
			}
		})
	}
}

// Corpus reason của Node (Task 2(b), sinh lại ở F1): bản JS nhận đúng mọi ca
// treo, 0 ca khác — như TestLaCaTreoNB058_KhopCorpusNode của bản Go.
func TestProbeAuthOffline_ChotNB058_KhopCorpusNode(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "internal", "iam", "auth", "testdata", "ly-do-node.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<26)
	var cas []caChotJS
	var ids []string
	var treo []bool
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
		cas = append(cas, caChotJS{ThanB64: d.ThanB64})
		ids = append(ids, d.ID)
		treo = append(treo, d.Loi == "treo")
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	kq := chayChotJS(t, cas)
	soTreo, soKhac := 0, 0
	for i, js := range kq {
		if treo[i] {
			soTreo++
		} else {
			soKhac++
		}
		if (js != "") != treo[i] {
			t.Errorf("%s (treo %v): JS loiChotNB058 = %q", ids[i], treo[i], js)
		}
	}
	if soTreo < 3 || soKhac < 100 {
		t.Fatalf("corpus có %d ca treo, %d ca khác — muốn ≥ 3 và ≥ 100", soTreo, soKhac)
	}
	t.Logf("corpus: %d ca treo JS nhận ra, %d ca khác không bị chốt", soTreo, soKhac)
}
