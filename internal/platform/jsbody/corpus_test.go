package jsbody

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

// vector là một dòng của testdata/v8-json.jsonl — ghi bằng
// `node scripts/probe/p-jsbody.mjs --ghi` từ body-parser và JSON.parse THẬT
// của Node v24.15.0, không sửa tay. Theo Loai:
//   - http: Vao là request thô; Nest là kết quả của express.json() +
//     express.urlencoded() — {lop: ok, giaTri} | {lop: 400, msg} | {lop: 500};
//     Lech là mã sai khác có chủ đích của Go (ID-020, ID-023, ID-026);
//   - parse: Vao là byte UTF-8; Nest là JSON.parse(Buffer.toString('utf8'));
//   - giaima: Vao là byte; Nest.Chuoi là Buffer.toString('utf8').
type vector struct {
	Loai string              `json:"loai"`
	Ten  string              `json:"ten"`
	Vao  [][]json.RawMessage `json:"vao"`
	Nest struct {
		Lop    string          `json:"lop"`
		GiaTri json.RawMessage `json:"giaTri"`
		Msg    json.RawMessage `json:"msg"`
		Loi    string          `json:"loi"`
		Chuoi  json.RawMessage `json:"chuoi"`
	} `json:"nest"`
	Lech string `json:"lech"`

	dong int
}

// dauCorpus là dòng đầu bắt buộc của corpus (hợp đồng 2a §0).
const dauCorpus = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-jsbody.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

func docCorpus(t testing.TB) []vector {
	t.Helper()
	const duong = "testdata/v8-json.jsonl"
	raw, err := os.ReadFile(duong)
	if err != nil {
		t.Fatalf("đọc corpus (chạy node scripts/probe/p-jsbody.mjs --ghi): %v", err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	var ds []vector
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			if sc.Text() != dauCorpus {
				t.Fatalf("%s:1 = %s\nmuốn %s", duong, sc.Text(), dauCorpus)
			}
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		var v vector
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("%s:%d: %v", duong, n, err)
		}
		v.dong = n
		ds = append(ds, v)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("%s: %v", duong, err)
	}
	return ds
}

// byteVao nối các đoạn [base64, số lần lặp].
func byteVao(t testing.TB, v vector) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, d := range v.Vao {
		var s string
		var lan int
		if len(d) != 2 || json.Unmarshal(d[0], &s) != nil || json.Unmarshal(d[1], &lan) != nil {
			t.Fatalf("dòng %d (%s): đoạn vao sai dạng %s", v.dong, v.Ten, d)
		}
		x, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatalf("dòng %d (%s): %v", v.dong, v.Ten, err)
		}
		b.Write(bytes.Repeat(x, lan))
	}
	return b.Bytes()
}

// docThe giải JSON có thẻ của probe (giữ số dạng chuỗi, không UseNumber vì số
// đã nằm trong {"so": …}).
func docThe(t testing.TB, raw json.RawMessage) any {
	t.Helper()
	var x any
	if err := json.Unmarshal(raw, &x); err != nil {
		t.Fatalf("thẻ hỏng %s: %v", raw, err)
	}
	return x
}

// soChuoi so chuỗi có thẻ (chuỗi JSON, {"wtf8"}, {"dai","sha256"}) với byte
// WTF-8 của Go.
func soChuoi(the any, got string) error {
	switch x := the.(type) {
	case string:
		if x != got {
			return fmt.Errorf("chuỗi %q, muốn %q", got, x)
		}
		return nil
	case map[string]any:
		if b64, ok := x["wtf8"].(string); ok {
			want, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				return err
			}
			if string(want) != got {
				return fmt.Errorf("chuỗi WTF-8 %x, muốn %x", got, want)
			}
			return nil
		}
		if h, ok := x["sha256"].(string); ok {
			sum := sha256.Sum256([]byte(got))
			dai := giaTriChuoi(got).DoDaiUTF16()
			if hex.EncodeToString(sum[:]) != h || float64(dai) != x["dai"] {
				return fmt.Errorf("chuỗi dài %d sha256 %x, muốn %v %s", dai, sum, x["dai"], h)
			}
			return nil
		}
	}
	return fmt.Errorf("thẻ chuỗi lạ %v", the)
}

// soGiaTri so giá trị có thẻ với Value của Go, từng kiểu, từng bit của số.
func soGiaTri(the any, v Value) error {
	switch x := the.(type) {
	case nil:
		if v.Kieu() != KieuNull {
			return fmt.Errorf("kiểu %d, muốn null", v.Kieu())
		}
		return nil
	case bool:
		if v.Kieu() != KieuBool || v.Bool() != x {
			return fmt.Errorf("kiểu %d bool %v, muốn %v", v.Kieu(), v.Bool(), x)
		}
		return nil
	case string:
		if v.Kieu() != KieuChuoi {
			return fmt.Errorf("kiểu %d, muốn chuỗi", v.Kieu())
		}
		return soChuoi(x, v.ChuoiWTF8())
	case []any:
		if v.Kieu() != KieuMang || len(v.Mang()) != len(x) {
			return fmt.Errorf("kiểu %d dài %d, muốn mảng dài %d", v.Kieu(), len(v.Mang()), len(x))
		}
		for i, pt := range v.Mang() {
			if err := soGiaTri(x[i], pt); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		return nil
	}
	m := the.(map[string]any)
	switch {
	case m["undefined"] == true:
		if v.Kieu() != KieuUndefined {
			return fmt.Errorf("kiểu %d, muốn undefined", v.Kieu())
		}
		return nil
	case m["so"] != nil:
		want, err := strconv.ParseFloat(m["so"].(string), 64)
		if err != nil {
			return err
		}
		if v.Kieu() != KieuSo || math.Float64bits(v.So()) != math.Float64bits(want) {
			return fmt.Errorf("kiểu %d số %v (bit %x), muốn %s", v.Kieu(), v.So(), math.Float64bits(v.So()), m["so"])
		}
		return nil
	case m["wtf8"] != nil || m["sha256"] != nil:
		if v.Kieu() != KieuChuoi {
			return fmt.Errorf("kiểu %d, muốn chuỗi", v.Kieu())
		}
		return soChuoi(m, v.ChuoiWTF8())
	case m["object"] != nil:
		tv := m["object"].([]any)
		keys := v.Keys()
		if v.Kieu() != KieuObject || len(keys) != len(tv) {
			return fmt.Errorf("kiểu %d %d key %q, muốn object %d key", v.Kieu(), len(keys), keys, len(tv))
		}
		for i, cap := range tv {
			kv := cap.([]any)
			if err := soChuoi(kv[0], keys[i]); err != nil {
				return fmt.Errorf("key thứ %d: %w", i, err)
			}
			gt, _ := v.Lay(keys[i])
			if err := soGiaTri(kv[1], gt); err != nil {
				return fmt.Errorf("[%q]: %w", keys[i], err)
			}
		}
		return nil
	case m["lapMang"] != nil:
		for k := 0; k < int(m["lapMang"].(float64)); k++ {
			mang := v.Mang()
			if v.Kieu() != KieuMang || len(mang) != 1 {
				return fmt.Errorf("tầng %d: kiểu %d, muốn mảng một phần tử", k, v.Kieu())
			}
			v = mang[0]
		}
		return soGiaTri(m["trong"], v)
	case m["lapObject"] != nil:
		for k := 0; k < int(m["lapObject"].(float64)); k++ {
			keys := v.Keys()
			if v.Kieu() != KieuObject || len(keys) != 1 {
				return fmt.Errorf("tầng %d: kiểu %d, muốn object một key", k, v.Kieu())
			}
			if err := soChuoi(m["key"], keys[0]); err != nil {
				return fmt.Errorf("tầng %d: %w", k, err)
			}
			v, _ = v.Lay(keys[0])
		}
		return soGiaTri(m["trong"], v)
	}
	return fmt.Errorf("thẻ lạ %v", the)
}

func docYeuCau(t testing.TB, v vector) *http.Request {
	t.Helper()
	r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(byteVao(t, v))))
	if err != nil {
		t.Fatalf("dòng %d (%s): ReadRequest: %v", v.dong, v.Ten, err)
	}
	return r
}

// TestCorpus_Doc_KhopBodyParser: Doc trên từng request thô ra đúng req.body
// hay đúng lớp lỗi (400 kèm SyntaxError.message, 500) của body-parser thật;
// riêng ID-023 (urlencoded) Go không parse, ID-026 (utf-16/32/7, br) Go 500.
func TestCorpus_Doc_KhopBodyParser(t *testing.T) {
	dem := 0
	for _, v := range docCorpus(t) {
		if v.Loai != "http" {
			continue
		}
		dem++
		got, err := Doc(docYeuCau(t, v))
		var cp *LoiCuPhap
		laCP := errors.As(err, &cp)
		var loi error
		switch {
		case v.Lech == "ID-023":
			if err != nil || got.Kieu() != KieuUndefined {
				loi = fmt.Errorf("ID-023: Doc = (%d, %v), muốn (undefined, nil)", got.Kieu(), err)
			}
		case v.Lech == "ID-026" || v.Nest.Lop == "500":
			if err == nil || laCP {
				loi = fmt.Errorf("Doc = (%d, %v), muốn lỗi 500 (Nest %s %s)", got.Kieu(), err, v.Nest.Lop, v.Nest.Loi)
			}
		case v.Nest.Lop == "400":
			if !laCP {
				loi = fmt.Errorf("Doc = (%d, %v), muốn *LoiCuPhap", got.Kieu(), err)
			} else {
				loi = soChuoi(docThe(t, v.Nest.Msg), cp.Msg)
			}
		case v.Nest.Lop == "ok":
			if err != nil {
				loi = fmt.Errorf("Doc lỗi %v, muốn ok", err)
			} else {
				loi = soGiaTri(docThe(t, v.Nest.GiaTri), got)
			}
		default:
			loi = fmt.Errorf("lop lạ %q", v.Nest.Lop)
		}
		if loi != nil {
			t.Errorf("dòng %d (%s): %v", v.dong, v.Ten, loi)
		}
	}
	if dem < 600 {
		t.Errorf("chỉ %d vector http, corpus thiếu", dem)
	}
}

// TestCorpus_Middleware_KhopNest: cùng request qua Middleware — lỗi thì gỡ
// X-Correlation-ID, không gọi next, 400 với msg mà JSON.parse của client đọc
// ra đúng chuỗi Nest (kể cả surrogate lẻ), hay 500 "Internal server error";
// ok thì next thấy From(ctx) đúng giá trị; GET không parse (ID-020).
func TestCorpus_Middleware_KhopNest(t *testing.T) {
	for _, v := range docCorpus(t) {
		if v.Loai != "http" {
			continue
		}
		r := docYeuCau(t, v)
		rec := httptest.NewRecorder()
		rec.Header().Set("X-Correlation-ID", "req-thu")
		goi := false
		var thay Value
		Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			goi = true
			thay = From(r.Context())
		})).ServeHTTP(rec, r)

		var loi error
		switch {
		case v.Lech == "ID-020" || v.Lech == "ID-023":
			if !goi || thay.Kieu() != KieuUndefined {
				loi = fmt.Errorf("%s: next gọi=%v From=%d, muốn gọi với undefined", v.Lech, goi, thay.Kieu())
			}
		case v.Lech == "ID-026" || v.Nest.Lop == "500":
			muon := httpxtest.Loi(500, "Internal server error")
			if goi || rec.Code != 500 || rec.Body.String() != muon {
				loi = fmt.Errorf("next gọi=%v %d %s, muốn 500 %s", goi, rec.Code, rec.Body.String(), muon)
			}
		case v.Nest.Lop == "400":
			if goi || rec.Code != 400 || !json.Valid(rec.Body.Bytes()) {
				loi = fmt.Errorf("next gọi=%v %d %s, muốn 400 JSON", goi, rec.Code, rec.Body.String())
				break
			}
			than, err := Parse(rec.Body.Bytes())
			msg, _ := than.Lay("msg")
			ok, _ := than.Lay("success")
			if err != nil || ok.Kieu() != KieuBool || ok.Bool() || msg.Kieu() != KieuChuoi {
				loi = fmt.Errorf("thân %s không phải envelope lỗi", rec.Body.String())
				break
			}
			loi = soChuoi(docThe(t, v.Nest.Msg), msg.ChuoiWTF8())
		default:
			if !goi {
				loi = fmt.Errorf("next không được gọi: %d %s", rec.Code, rec.Body.String())
			} else {
				loi = soGiaTri(docThe(t, v.Nest.GiaTri), thay)
			}
		}
		if goi == (rec.Header().Get("X-Correlation-ID") == "") {
			loi = errors.Join(loi, fmt.Errorf("X-Correlation-ID = %q khi next gọi=%v", rec.Header().Get("X-Correlation-ID"), goi))
		}
		if loi != nil {
			t.Errorf("dòng %d (%s): %v", v.dong, v.Ten, loi)
		}
	}
}

// TestCorpus_Parse_KhopJSONParse: Parse trên byte ra đúng giá trị hay đúng
// SyntaxError.message của JSON.parse (không bỏ BOM, không strict).
func TestCorpus_Parse_KhopJSONParse(t *testing.T) {
	dem := 0
	for _, v := range docCorpus(t) {
		if v.Loai != "parse" {
			continue
		}
		dem++
		got, err := Parse(byteVao(t, v))
		var cp *LoiCuPhap
		var loi error
		switch v.Nest.Lop {
		case "ok":
			if err != nil {
				loi = fmt.Errorf("Parse lỗi %v, muốn ok", err)
			} else {
				loi = soGiaTri(docThe(t, v.Nest.GiaTri), got)
			}
		case "loi":
			if !errors.As(err, &cp) {
				loi = fmt.Errorf("Parse = (%d, %v), muốn *LoiCuPhap", got.Kieu(), err)
			} else {
				loi = soChuoi(docThe(t, v.Nest.Msg), cp.Msg)
			}
		default:
			loi = fmt.Errorf("lop lạ %q", v.Nest.Lop)
		}
		if loi != nil {
			t.Errorf("dòng %d (%s): %v", v.dong, v.Ten, loi)
		}
	}
	if dem < 1500 {
		t.Errorf("chỉ %d vector parse, corpus thiếu", dem)
	}
}

// TestCorpus_GiaiUTF8_KhopNode: giaiUTF8 ra đúng chuỗi của Buffer.toString —
// mỗi maximal subpart hỏng là một U+FFFD.
func TestCorpus_GiaiUTF8_KhopNode(t *testing.T) {
	dem := 0
	for _, v := range docCorpus(t) {
		if v.Loai != "giaima" {
			continue
		}
		dem++
		if err := soChuoi(docThe(t, v.Nest.Chuoi), wtf8(giaiUTF8(byteVao(t, v)))); err != nil {
			t.Errorf("dòng %d (%s): %v", v.dong, v.Ten, err)
		}
	}
	if dem < 400 {
		t.Errorf("chỉ %d vector giaima, corpus thiếu", dem)
	}
}

// TestCorpus_DuCa: corpus sinh lại không được rơi mất nhóm ca nào mà spec
// §5.3 và Review Focus (2) của plan 2a đòi.
func TestCorpus_DuCa(t *testing.T) {
	co := map[string]vector{}
	tienTo := map[string]int{}
	for _, v := range docCorpus(t) {
		co[v.Ten] = v
		tienTo[v.Loai+":"+strings.SplitN(v.Ten, "-", 2)[0]]++
	}
	for _, ten := range []string{
		"ks12-00", "ks12-30", "ks12-charset-utf16", "ks12-charset-koi8r", "ks12-urlencoded-mang", "ks12-gzip-rac",
		"ks12-than-102400", "ks12-than-102401", "ks12-gzip-giai-ra-qua-100kB", "ks17-00", "ks17-14", "ks17-http-14",
		"strict-n", "strict-nhay", "strict-emoji", "strict-dai-40-giua", "bom-mot", "bom-hai", "bom-chi-bom",
		"rong-cl-0", "rong-khong-than", "rong-chunked", "trang-n", "ks12-16", "ct-cham-phay-cuoi", "cs-latin1",
		"cs-utf-xyz", "cs-utf-16le", "cs-utf-8-nam", "ce-gzip-hai-member", "ce-gzip-duoi-0-rac", "ce-gzip-duoi-rac",
		"ce-gzip-crc-sai", "ce-gzip-co-du-tru", "ce-gzip-fname-600", "ce-gzip-fname-120k", "ce-deflate-duoi-rac",
		"ce-br-hong", "tran-gzip-102400", "tran-gzip-102401", "tran-deflate-102401", "tran-chunked-102401",
		"sau-mang-50000", "sau-obj-50000", "gt-key-trung", "gt-key-so-thu-tu", "gt-so-bien", "gt-chuoi-surrogate",
		"u16-http-emoji-truoc", "u16-http-cat-doi-cap-phai", "u16-http-emoji-la-token", "le-top-object-object",
		"le-escape-cuoi", "u8-http-chuoi-e2-82-41", "u8-ed-a0-80", "method-GET-hong", "method-DELETE-hong",
		"ngu-canh-L21-p10", "ngu-canh-L21-p11", "dong-http-rn",
	} {
		if _, ok := co[ten]; !ok {
			t.Errorf("corpus thiếu ca %q", ten)
		}
	}
	for k, toiThieu := range map[string]int{"parse:mau": 54, "http:mau": 54, "parse:nn": 1500, "http:nn": 300,
		"giaima:nn": 400, "parse:ngu": 47, "parse:le": 72, "http:strict": 28, "http:ce": 62, "http:cs": 24,
		"http:ct": 35, "http:u8": 65, "http:u16": 15, "http:tran": 13} {
		if tienTo[k] < toiThieu {
			t.Errorf("nhóm %s có %d ca, muốn ≥ %d", k, tienTo[k], toiThieu)
		}
	}
}
