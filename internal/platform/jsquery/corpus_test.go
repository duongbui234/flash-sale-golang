package jsquery

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// vector là một dòng của testdata/corpus.jsonl — ghi bằng
// `node scripts/probe/p-jsquery.mjs --ghi` từ code THẬT của NestJS, không sửa
// tay. Theo Loai:
//   - parse: Vao là query thô, Ra là qs.parse theo thứ tự Object.keys;
//   - reviews, products, suggest: Vao là query thô; Status + Msg0 khi 400,
//     Dto khi 200 (kể cả giá trị mặc định của lớp);
//   - so: Vao là chuỗi đã decode, So là bit của Number(Vao);
//   - path: Vao là productId đã decode; Status + Msg0 của ParseUUIDPipe;
//   - check: Ten là hàm kiểm của class-validator, Vao là giá trị đã ép kiểu
//     (nhãn như dto, "a:" là mảng), Dat là kết quả của hàm;
//   - dodai: Vao là chuỗi, DoDai là độ dài mà validator.isLength đo.
type vector struct {
	Loai   string            `json:"loai"`
	Ten    string            `json:"ten"`
	Vao    string            `json:"vao"`
	Ra     []Entry           `json:"ra"`
	Status int               `json:"status"`
	Msg0   string            `json:"msg0"`
	TatCa  []string          `json:"tatCa"`
	Dto    map[string]string `json:"dto"`
	So     string            `json:"so"`
	Dat    bool              `json:"dat"`
	DoDai  int               `json:"dodai"`

	dong int // số dòng trong file, để báo lệch
}

// duongCorpus: mặc định là testdata của repo; JSQUERY_CORPUS trỏ tới corpus
// lớn hơn sinh bằng `--ngau-nhien N --ra <file>` để thử tay.
func duongCorpus() string {
	if p := os.Getenv("JSQUERY_CORPUS"); p != "" {
		return p
	}
	return "testdata/corpus.jsonl"
}

func docCorpus(t testing.TB) []vector {
	t.Helper()
	duong := duongCorpus()
	raw, err := os.ReadFile(duong)
	if err != nil {
		t.Fatalf("đọc corpus (chạy node scripts/probe/p-jsquery.mjs --ghi): %v", err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ds []vector
	for n := 1; sc.Scan(); n++ {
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

func locLoai(t testing.TB, loai string) []vector {
	t.Helper()
	var ra []vector
	for _, v := range docCorpus(t) {
		if v.Loai == loai {
			ra = append(ra, v)
		}
	}
	if len(ra) == 0 {
		t.Fatalf("corpus không có vector loại %q", loai)
	}
	return ra
}

// soVectorToiThieu: số vector từng loại của lần sinh khi chốt lát 1c.1; lát
// 1d.1 thêm suggest, dodai và 832 vector check của bốn hàm kiểm chuỗi; lát
// 1d.2 thêm 1706 vector search. Corpus do Node sinh và CI không chạy lại
// Node, nên một lần `--ghi` rớt vector (sửa probe, đổi bộ sinh) phải làm test
// đỏ chứ không âm thầm yếu đi.
var soVectorToiThieu = map[string]int{
	"parse": 393, "reviews": 942, "products": 1109, "suggest": 831, "so": 138, "path": 34, "check": 1098, "dodai": 33,
	"search": 1706,
}

// checkTheoTen: Check của jsquery ứng với từng hàm kiểm mà probe gọi, cùng
// tham số (min(v, 1), max(v, 5), isEnum với hai giá trị, isUUID 'all',
// minLength(v, 2), maxLength(v, 50), maxLength(v, 64), matches với
// SAFE_QUERY_REGEX của SearchSuggestDto).
var checkTheoTen = map[string]Check{
	"isInt": IsInt(""), "min1": Min(1, ""), "max5": Max(5, ""), "isPositive": IsPositive(""),
	"isBoolean": IsBoolean(""), "isString": IsString(""), "isEnum": IsEnum("", "recent", "helpful"),
	"isUUIDAll": IsUUIDAll(""), "minLength2": MinLength(2, ""), "maxLength50": MaxLength(50, ""),
	"maxLength64": MaxLength(64, ""), "matchesSafe": Matches(QueryAnToan, ""),
}

// caBatBuoc: ca có tên mà spec §12.4 dựa vào; thiếu một ca là mất một luật
// cụ thể của querystring hay ValidationPipe.
var caBatBuoc = []string{
	"key-lap-thanh-mang",    // key lặp ⇒ mảng ⇒ 400
	"key-lap-sau-decode",    // gộp key SAU khi decode
	"cham-phay-khong-tach",  // ';' là ký tự thường
	"phan-tram-hong-a-zz",   // '%' hỏng giữ nguyên
	"hop-le-roi-hong",       // có %XX hợp lệ nhưng decodeURIComponent ném lỗi
	"utf8-hai-subpart",      // mỗi maximal subpart hỏng một U+FFFD
	"cong-la-dau-cach",      // '+' ⇒ dấu cách
	"key-rong",              // key rỗng hợp lệ
	"sort-thieu-bang",       // thiếu '=' ⇒ ''
	"thang-cat-query",       // '#' cắt query
	"999-doan-rong",         // maxKeys 1000 đếm cả đoạn rỗng
	"1000-doan-rong",        //
	"chi-so-mang-len-truoc", // Object.keys: chỉ số mảng lên trước
	"chi-so-mang-bien",      // 2^32−1 không phải chỉ số mảng
	"constructor-rong",      // bị class-transformer bỏ dù stripProtoKeys giữ
	"tostring-limit-sai",    // tên hàm của Object.prototype bị bỏ im lặng
	"limit-rating-sai",      // thứ tự field
	"nam-loi",               // lỗi mảng của hasMedia đứng đầu
	"rating-sai-key-la",     // lỗi whitelist đứng trước lỗi field
	"hasmedia-false",        // @ToBoolean(): 'false' = false (Nest 475ac71)
	"hasmedia-rong-400",     // @ToBoolean(): '' giữ chuỗi ⇒ IsBoolean lỗi
	"category-rong-bo-qua",  // @Transform('' → undefined)
	"category-ver0",         // IsUUID('all') nghiêm hơn ParseUUIDPipe
	"tam-loi",               // thứ tự field lớp con trước kế thừa
	"min-infinity",          // Infinity qua IsPositive
	// suggest (lát 1d.1, spec §13.A; Review Focus (1), (2) của plan 1d.1): q
	// bắt buộc (vắng ⇒ Matches); mảng; dấu tổ hợp \p{M} của tiếng Việt NFD;
	// U+FE0F; U+0085 (unicode.IsSpace của Go nhận, \s của JS không); Matches
	// đứng trước MaxLength; MinLength/MaxLength đếm code point (26 × U+1D400
	// là 52 đơn vị UTF-16 vẫn qua); whitelist đứng trước lỗi của q; khoảng
	// trắng JS và chữ Unicode 16/17 ⇒ 200.
	"vang-q", "q-lap", "nfd-viet", "fe0f", "u0085", "50-a-cham-than", "mot-ngoai-bmp", "51-ngoai-bmp",
	"26-ngoai-bmp", "a-49-ngoai-bmp", "zzz-truoc-q-sai", "nbsp-2", "vt", "u2028", "u3000", "bom", "garay",
	"garay-10d40", "cjk-ext-j",
}

// boDem gom lệch của một test: in 20 dòng đầu rồi tổng số.
type boDem struct {
	t *testing.T
	n int
}

func (b *boDem) lech(v vector, format string, args ...any) {
	b.t.Helper()
	b.n++
	if b.n <= 20 {
		vao := v.Vao
		if len(vao) > 120 {
			vao = vao[:120] + "…"
		}
		b.t.Errorf("corpus dòng %d (%s %q): "+format, append([]any{v.dong, v.Loai, vao}, args...)...)
	}
}

func (b *boDem) ket(tong int) {
	b.t.Helper()
	if b.n > 0 {
		b.t.Errorf("%d/%d vector lệch", b.n, tong)
	}
}

// nhanSo ghi số như probe: bit big-endian, NaN ghi "n:NaN" (V8 và Go dùng bit
// NaN khác nhau, còn JS không phân biệt các NaN).
func nhanSo(f float64) string {
	if math.IsNaN(f) {
		return "n:NaN"
	}
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], math.Float64bits(f))
	return "n:" + hex.EncodeToString(b[:])
}

// nhanDTO dựng lại dto như probe ghi: field có giá trị, cộng giá trị mặc định
// của lớp (macDinh: macDinhLop hay macDinhSearch) khi field vắng.
func nhanDTO(s Schema, v Values, macDinh map[string]string) map[string]string {
	ra := map[string]string{}
	for _, f := range s.Fields {
		if !v.Has(f.Name) {
			if m, co := macDinh[f.Name]; co {
				ra[f.Name] = m
			}
			continue
		}
		switch f.Conv {
		case ConvNumber:
			ra[f.Name] = nhanSo(v.Number(f.Name))
		case ConvToBoolean:
			ra[f.Name] = "b:" + strconv.FormatBool(v.Bool(f.Name))
		default:
			ra[f.Name] = "s:" + v.String(f.Name)
		}
	}
	return ra
}

func TestCorpus_Parse_KhopNode(t *testing.T) {
	ds := locLoai(t, "parse")
	b := boDem{t: t}
	for _, v := range ds {
		got := Parse(v.Vao).Entries()
		if !slices.EqualFunc(got, v.Ra, func(a, c Entry) bool { return a.Key == c.Key && slices.Equal(a.Vals, c.Vals) }) {
			b.lech(v, "Parse = %q, Node = %q", got, v.Ra)
		}
	}
	b.ket(len(ds))
}

func TestCorpus_DTO_KhopNest(t *testing.T) {
	for _, ca := range []struct {
		loai    string
		schema  Schema
		macDinh map[string]string
	}{
		{"reviews", schemaReviews, macDinhLop}, {"products", schemaProducts, macDinhLop},
		{"suggest", schemaSuggest, macDinhLop}, {"search", schemaSearch, macDinhSearch},
	} {
		t.Run(ca.loai, func(t *testing.T) {
			ds := locLoai(t, ca.loai)
			b := boDem{t: t}
			for _, v := range ds {
				vals, err := ca.schema.Validate(Parse(v.Vao))
				if err != nil {
					status, msg := httpx.StatusFor(err)
					if status != v.Status || msg != v.Msg0 {
						b.lech(v, "Go %d %q, Nest %d %q", status, msg, v.Status, v.Msg0)
					}
					// Thân lỗi Nest 475ac71 ghi đủ mảng message của
					// ValidationPipe vào errors.
					var ds httpx.DanhSachLoier
					if v.TatCa == nil || !errors.As(err, &ds) || !slices.Equal(ds.DanhSachLoi(), v.TatCa) {
						var co []string
						if ds != nil {
							co = ds.DanhSachLoi()
						}
						b.lech(v, "errors Go %q, Nest %q", co, v.TatCa)
					}
					continue
				}
				if v.Status != 200 {
					b.lech(v, "Go 200, Nest %d %q", v.Status, v.Msg0)
					continue
				}
				if got := nhanDTO(ca.schema, vals, ca.macDinh); !maps.Equal(got, v.Dto) {
					b.lech(v, "dto Go %v, Nest %v", got, v.Dto)
				}
			}
			b.ket(len(ds))
		})
	}
}

// suggestTheoSpec: kỳ vọng của spec §13.A (ma trận DTO, KS1d Sg §2 probe HTTP
// trên Nest thật) cho các ca có tên của corpus suggest. Corpus do Node sinh
// lại được; bảng này chốt để một lần sinh lại làm ĐỔI hợp đồng thì đỏ, chứ
// không âm thầm kéo Go theo. "" = 200.
var suggestTheoSpec = map[string]string{
	"vang-q": msgMatchesQ, "q-rong": msgMatchesQ, "q-lap": msgMatchesQ, "q-lap-rong": msgMatchesQ,
	"q-rong-lap": msgMatchesQ, "cong-ma-hoa": msgMatchesQ, "cham-than": msgMatchesQ, "nul": msgMatchesQ,
	"ff-trong-query": msgMatchesQ, "phan-tram-hong": msgMatchesQ, "fe0f": msgMatchesQ, "nfd-viet": msgMatchesQ,
	"u180e": msgMatchesQ, "u200b": msgMatchesQ, "u0085": msgMatchesQ, "50-a-cham-than": msgMatchesQ,
	"mot-ky-tu": msgMinQ, "d-gach": msgMinQ, "mot-ngoai-bmp": msgMinQ, "mot-cach": msgMinQ,
	"51-a": msgMaxQ, "51-ngoai-bmp": msgMaxQ, "a-50-ngoai-bmp": msgMaxQ,
	"limit-thua": "property limit should not exist", "limit-khong-q": "property limit should not exist",
	"q-ngoac": "property q[] should not exist", "q-hoa": "property Q should not exist",
	"zzz-truoc-q-sai": "property zzz should not exist", "26-ngoai-bmp": "", "25-ngoai-bmp": "", "50-a": "",
	"a-49-ngoai-bmp": "", "prototype": "", "constructor": "", "cong-la-cach": "", "and-thua": "", "thang": "",
	"hai-cach": "", "tab-lf": "", "cach-bao-quanh": "", "nbsp-2": "", "vt": "", "em-space": "", "u3000": "",
	"bom": "", "u2028": "", "u2029": "", "garay": "", "garay-10d40": "", "garay-10d65": "", "cjk-ext-j": "",
	"sigma": "", "lm-sigma": "", "viet-nfc": "", "i-cham-tren": "",
}

const (
	msgMatchesQ = `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression`
	msgMaxQ     = "q must be shorter than or equal to 50 characters"
	msgMinQ     = "q must be longer than or equal to 2 characters"
)

// Review Focus (1), (2) của plan 1d.1 ở mức DTO: mỗi ca có tên của corpus
// suggest ra đúng kỳ vọng của spec, ở cả phía Nest (corpus) lẫn phía Go.
func TestCorpus_Suggest_TheoSpec(t *testing.T) {
	daThay := map[string]bool{}
	for _, v := range locLoai(t, "suggest") {
		if v.Ten == "" {
			continue
		}
		muon, co := suggestTheoSpec[v.Ten]
		if !co {
			t.Errorf("corpus dòng %d: ca suggest %q chưa có trong suggestTheoSpec", v.dong, v.Ten)
			continue
		}
		daThay[v.Ten] = true
		nest := v.Msg0
		if v.Status == 200 {
			nest = ""
		}
		if nest != muon {
			t.Errorf("%s: Nest (corpus) %d %q, spec muốn %q", v.Ten, v.Status, v.Msg0, muon)
		}
		_, err := schemaSuggest.Validate(Parse(v.Vao))
		goMsg := ""
		if err != nil {
			_, goMsg = httpx.StatusFor(err)
		}
		if goMsg != muon {
			t.Errorf("%s: Go %q, spec muốn %q", v.Ten, goMsg, muon)
		}
	}
	for _, ten := range slices.Sorted(maps.Keys(suggestTheoSpec)) {
		if !daThay[ten] {
			t.Errorf("corpus thiếu ca suggest %q", ten)
		}
	}
}

func TestCorpus_DoDai_KhopIsLength(t *testing.T) {
	ds := locLoai(t, "dodai")
	b := boDem{t: t}
	for _, v := range ds {
		if got := DoDaiIsLength(v.Vao); got != v.DoDai {
			b.lech(v, "DoDaiIsLength = %d, isLength = %d", got, v.DoDai)
		}
	}
	b.ket(len(ds))
}

func TestCorpus_ToNumber_KhopNode(t *testing.T) {
	ds := locLoai(t, "so")
	b := boDem{t: t}
	for _, v := range ds {
		if got := nhanSo(ToNumber(v.Vao)); got != v.So {
			b.lech(v, "ToNumber = %s, Number() = %s", got, v.So)
		}
	}
	b.ket(len(ds))
}

func TestCorpus_PathUUID_KhopNest(t *testing.T) {
	ds := locLoai(t, "path")
	b := boDem{t: t}
	for _, v := range ds {
		switch got := PathUUID(v.Vao); {
		case got && v.Status != 200, !got && v.Status != 400:
			b.lech(v, "PathUUID = %v, Nest %d %q", got, v.Status, v.Msg0)
		case v.Status == 400 && v.Msg0 != MsgPathUUID:
			b.lech(v, "Nest %q, MsgPathUUID = %q", v.Msg0, MsgPathUUID)
		}
	}
	b.ket(len(ds))
}

// giaTriTuNhan dựng lại giá trị đã ép kiểu từ nhãn của probe.
func giaTriTuNhan(t *testing.T, s string) giaTri {
	t.Helper()
	switch {
	case s == "n:NaN":
		return giaTri{kieu: kieuSo, so: math.NaN()}
	case strings.HasPrefix(s, "n:"):
		b, err := hex.DecodeString(s[2:])
		if err != nil || len(b) != 8 {
			t.Fatalf("nhãn số hỏng %q", s)
		}
		return giaTri{kieu: kieuSo, so: math.Float64frombits(binary.BigEndian.Uint64(b))}
	case s == "b:true", s == "b:false":
		return giaTri{kieu: kieuBool, bool: s == "b:true"}
	case strings.HasPrefix(s, "s:"):
		return giaTri{kieu: kieuChuoi, chuoi: s[2:]}
	case s == "a:":
		return giaTri{kieu: kieuMang}
	}
	t.Fatalf("nhãn lạ %q", s)
	return giaTri{}
}

func TestCorpus_Check_KhopClassValidator(t *testing.T) {
	ds := locLoai(t, "check")
	b := boDem{t: t}
	for _, v := range ds {
		c, co := checkTheoTen[v.Ten]
		if !co {
			t.Fatalf("corpus dòng %d: hàm kiểm lạ %q", v.dong, v.Ten)
		}
		if got := c.dat(giaTriTuNhan(t, v.Vao)); got != v.Dat {
			b.lech(v, "%s = %v, class-validator = %v", v.Ten, got, v.Dat)
		}
	}
	b.ket(len(ds))
}

// msgKhongBaoGioDau: check có trong schema nhưng không bao giờ là msg[0] —
// IsString của suggest: mọi giá trị không phải chuỗi (vắng, mảng) đã trượt
// Matches đứng trước (KS1d Sg §2); IsString của q, category, shopId, cursor
// của search: mảng đã trượt Matches hay MaxLength đứng trước (KS1d Sr §2
// vmatrix). Corpus phải KHÔNG có vector nào ra chúng.
var msgKhongBaoGioDau = map[string]map[string]bool{
	"suggest": {"q must be a string": true},
	"search": {
		"q must be a string": true, "category must be a string": true, "shopId must be a string": true,
		"cursor must be a string": true,
	},
}

// TestCorpus_DuVector chốt "không xanh rỗng": đủ số vector, đủ ca có tên, và
// mọi nhánh của bốn schema đều có vector chạm tới.
func TestCorpus_DuVector(t *testing.T) {
	ds := docCorpus(t)
	dem := map[string]int{}
	coTen := map[string]bool{}
	coMsg := map[string]map[string]bool{"reviews": {}, "products": {}, "suggest": {}, "search": {}, "path": {}}
	coSo := map[string]bool{}
	boQua200 := map[string]bool{}
	for _, v := range ds {
		dem[v.Loai]++
		if v.Ten != "" {
			coTen[v.Ten] = true
		}
		if v.Status == 400 && coMsg[v.Loai] != nil {
			coMsg[v.Loai][v.Msg0] = true
		}
		if v.Loai == "so" {
			coSo[v.So] = true
		}
		if v.Status == 200 && (v.Loai == "reviews" || v.Loai == "products" || v.Loai == "suggest") {
			for _, e := range Parse(v.Vao).Entries() {
				if keyBoQua[e.Key] {
					boQua200[e.Key] = true
				}
			}
		}
	}
	for _, loai := range slices.Sorted(maps.Keys(soVectorToiThieu)) {
		if dem[loai] < soVectorToiThieu[loai] {
			t.Errorf("corpus có %d vector %s, đã chốt ít nhất %d (chạy node scripts/probe/p-jsquery.mjs --ghi)",
				dem[loai], loai, soVectorToiThieu[loai])
		}
	}
	for _, ten := range append(slices.Sorted(maps.Keys(checkTheoTen)), caBatBuoc...) {
		if !coTen[ten] {
			t.Errorf("corpus thiếu ca bắt buộc %q", ten)
		}
	}
	for loai, s := range map[string]Schema{
		"reviews": schemaReviews, "products": schemaProducts, "suggest": schemaSuggest, "search": schemaSearch,
	} {
		for _, f := range s.Fields {
			for _, c := range f.Checks {
				switch {
				case msgKhongBaoGioDau[loai][c.msg]:
					if coMsg[loai][c.msg] {
						t.Errorf("%s: có vector ra %q, KS1d nói không bao giờ", loai, c.msg)
					}
				case !coMsg[loai][c.msg]:
					t.Errorf("%s: không vector nào ra %q", loai, c.msg)
				}
			}
		}
		if !coMsg[loai]["property zzz should not exist"] {
			t.Errorf("%s: không vector nào chạm luật whitelist", loai)
		}
	}
	if !coMsg["path"][MsgPathUUID] || dem["path"] == 0 {
		t.Errorf("path: thiếu vector 400 %q", MsgPathUUID)
	}
	for _, k := range slices.Sorted(maps.Keys(keyBoQua)) {
		if !boQua200[k] {
			t.Errorf("key %q bị bỏ im lặng nhưng không vector 200 nào chứa nó", k)
		}
	}
	for _, so := range []string{"n:NaN", "n:8000000000000000", "n:7ff0000000000000", "n:fff0000000000000"} {
		if !coSo[so] {
			t.Errorf("so: thiếu vector ra %s (NaN, -0, +Infinity, -Infinity)", so)
		}
	}
}
