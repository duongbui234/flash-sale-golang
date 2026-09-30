package jsquery

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// vectorUnicode là một dòng của testdata/unicode-v8.jsonl — ghi bằng
// `node scripts/probe/p-js-unicode.mjs --ghi` từ chính V8 (Node v24.15.0),
// cùng lần sinh với unicode_v8.go, không sửa tay. Nghĩa từng loại ghi ở đầu
// probe: phien-ban, dai, ha-chu, bam, ha-chu-chuoi, trim, tach, an-toan.
type vectorUnicode struct {
	Loai    string   `json:"loai"`
	Ten     string   `json:"ten"`
	Node    string   `json:"node"`
	ICU     string   `json:"icu"`
	Unicode string   `json:"unicode"`
	Lo      rune     `json:"lo"`
	Hi      rune     `json:"hi"`
	Cp      rune     `json:"cp"`
	RaCp    []rune   `json:"ra_cp"`
	So      int      `json:"so"`
	Sha256  string   `json:"sha256"`
	Vao     string   `json:"vao"`
	Ra      string   `json:"ra"`
	Tu      []string `json:"tu"`
	Dat     bool     `json:"dat"`

	dong int
}

const corpusUnicode = "testdata/unicode-v8.jsonl"

func docCorpusUnicode(t testing.TB) []vectorUnicode {
	t.Helper()
	raw, err := os.ReadFile(corpusUnicode)
	if err != nil {
		t.Fatalf("đọc corpus (chạy node scripts/probe/p-js-unicode.mjs --ghi): %v", err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ds []vectorUnicode
	for n := 1; sc.Scan(); n++ {
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		var v vectorUnicode
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("%s:%d: %v", corpusUnicode, n, err)
		}
		v.dong = n
		ds = append(ds, v)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("%s: %v", corpusUnicode, err)
	}
	return ds
}

func locUnicode(t testing.TB, ds []vectorUnicode, loai string) []vectorUnicode {
	t.Helper()
	var ra []vectorUnicode
	for _, v := range ds {
		if v.Loai == loai {
			ra = append(ra, v)
		}
	}
	if len(ra) == 0 {
		t.Fatalf("corpus unicode không có dòng loại %q", loai)
	}
	return ra
}

// moiCodePoint gọi f với mọi code point trừ surrogate, tăng dần.
func moiCodePoint(f func(r rune)) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if 0xD800 <= r && r <= 0xDFFF {
			continue
		}
		f(r)
	}
}

// soThanhVienToiThieu: số code point của từng tập ở lần sinh lát 1d.1 (Node
// v24.15.0, Unicode 17.0). Lần sinh sau (nâng Node) ra ít hơn thì dừng lại
// xem tay: thường là probe hỏng hay corpus bị cắt, nhưng Unicode KHÔNG chỉ
// thêm ký tự — Cased, Case_Ignorable hay General_Category của một code point
// có thể đổi giữa hai phiên bản (tiền lệ: U+180E MONGOLIAN VOWEL SEPARATOR
// chuyển từ Zs sang Cf ở Unicode 6.3, tức rời tập khoảng trắng). Ít hơn mà
// đúng theo UCD của phiên bản mới thì hạ sàn trong cùng commit sinh lại.
var soThanhVienToiThieu = map[string]int{
	"khoang-trang": 25, "trim": 25, "so-trim": 25, "chu-so": 147596, "an-toan": 147625, "cased": 4632,
	"case-ignorable": 2794,
}

// thuocTapGo: mỗi tập của corpus ứng với hàm Go phải cho cùng kết quả trên
// MỌI code point.
var thuocTapGo = map[string]func(r rune) bool{
	"khoang-trang":   KhoangTrangJS,
	"trim":           func(r rune) bool { return TrimJS(string(r)) == "" },
	"so-trim":        func(r rune) bool { return ToNumber(string(r)+"5"+string(r)) == 5 },
	"chu-so":         ChuHoacSoJS,
	"an-toan":        func(r rune) bool { return QueryAnToan(string(r)) },
	"cased":          func(r rune) bool { return unicode.Is(bangCased, r) },
	"case-ignorable": func(r rune) bool { return unicode.Is(bangCaseIgnorable, r) },
}

func TestUnicodeV8_PhienBanTrungCorpus(t *testing.T) {
	ds := locUnicode(t, docCorpusUnicode(t), "phien-ban")
	if len(ds) != 1 {
		t.Fatalf("%d dòng phien-ban, muốn 1", len(ds))
	}
	v := ds[0]
	if v.Node != phienBanNode || v.ICU != phienBanICU || v.Unicode != phienBanUnicode {
		t.Errorf("corpus sinh bằng Node %s/ICU %s/Unicode %s, unicode_v8.go bằng %s/%s/%s — sinh lại CẢ HAI bằng một lần --ghi",
			v.Node, v.ICU, v.Unicode, phienBanNode, phienBanICU, phienBanUnicode)
	}
}

// Mọi code point: lớp \s, trim(), Number(), \p{L}\p{N}, SAFE_QUERY_REGEX một
// ký tự, Cased, Case_Ignorable của Go trùng V8.
func TestUnicodeV8_LopKyTu_KhopV8MoiCodePoint(t *testing.T) {
	dai := map[string][][2]rune{}
	for _, v := range locUnicode(t, docCorpusUnicode(t), "dai") {
		if v.Lo > v.Hi {
			t.Fatalf("corpus dòng %d: dải %s ngược [%#x, %#x]", v.dong, v.Ten, v.Lo, v.Hi)
		}
		dai[v.Ten] = append(dai[v.Ten], [2]rune{v.Lo, v.Hi})
	}
	if got, want := slices.Sorted(maps.Keys(dai)), slices.Sorted(maps.Keys(thuocTapGo)); !slices.Equal(got, want) {
		t.Fatalf("corpus có các tập %q, test biết %q", got, want)
	}
	for _, ten := range slices.Sorted(maps.Keys(dai)) {
		t.Run(ten, func(t *testing.T) {
			ds := dai[ten]
			slices.SortFunc(ds, func(a, b [2]rune) int { return int(a[0] - b[0]) })
			thanhVien := 0
			for _, d := range ds {
				thanhVien += int(d[1]-d[0]) + 1
			}
			if thanhVien < soThanhVienToiThieu[ten] {
				t.Errorf("corpus có %d code point thuộc %s, lần sinh lát 1d.1 có %d", thanhVien, ten, soThanhVienToiThieu[ten])
			}
			goCua := thuocTapGo[ten]
			i, lech, soGo := 0, 0, 0
			moiCodePoint(func(r rune) {
				for i < len(ds) && ds[i][1] < r {
					i++
				}
				v8 := i < len(ds) && ds[i][0] <= r
				g := goCua(r)
				if g {
					soGo++
				}
				if g != v8 {
					if lech++; lech <= 20 {
						t.Errorf("U+%04X: V8 %v, Go %v", r, v8, g)
					}
				}
			})
			if lech > 0 {
				t.Errorf("%s: %d code point lệch V8 (Go %d, V8 %d thành viên)", ten, lech, soGo, thanhVien)
			}
		})
	}
}

// Mọi code point: ToLowerJS của chuỗi một code point trùng toLowerCase của V8
// (kể cả U+0130 → i + U+0307, chữ Unicode 16/17 như Garay, U+1C89).
func TestUnicodeV8_HaChuMotCodePoint_KhopV8(t *testing.T) {
	ds := locUnicode(t, docCorpusUnicode(t), "ha-chu")
	ma := make(map[rune]string, len(ds))
	for _, v := range ds {
		ma[v.Cp] = string(v.RaCp)
	}
	if len(ma) < 1488 {
		t.Errorf("corpus có %d code point đổi khi hạ chữ, lần sinh lát 1d.1 có 1488", len(ma))
	}
	lech := 0
	moiCodePoint(func(r rune) {
		want, co := ma[r]
		if !co {
			want = string(r)
		}
		if got := ToLowerJS(string(r)); got != want {
			if lech++; lech <= 20 {
				t.Errorf("U+%04X: ToLowerJS = %U, V8 = %U", r, []rune(got), []rune(want))
			}
		}
	})
	if lech > 0 {
		t.Errorf("%d code point lệch V8", lech)
	}
}

// Final_Sigma trên mọi code point X, bốn ngữ cảnh XΣ, ΑXΣ, ΑΣX, ΑΣXΑ: băm
// kết quả ToLowerJS theo đúng cách probe băm kết quả của V8.
func TestUnicodeV8_Sigma_BamKhopV8(t *testing.T) {
	ds := locUnicode(t, docCorpusUnicode(t), "bam")
	if len(ds) != 1 || ds[0].Ten != "sigma" {
		t.Fatalf("muốn đúng 1 dòng bam sigma, có %v", ds)
	}
	sigma, alpha := string(rune(0x03A3)), string(rune(0x0391))
	h := sha256.New()
	so := 0
	moiCodePoint(func(r rune) {
		x := string(r)
		for _, nc := range [...]string{x + sigma, alpha + x + sigma, alpha + sigma + x, alpha + sigma + x + alpha} {
			h.Write([]byte(ToLowerJS(nc)))
			h.Write([]byte{'\n'})
			so++
		}
	})
	if got := hex.EncodeToString(h.Sum(nil)); so != ds[0].So || got != ds[0].Sha256 {
		t.Errorf("băm %d ngữ cảnh sigma = %s, V8 băm %d ngữ cảnh = %s (xem các dòng ha-chu-chuoi lệch để khoanh vùng)",
			so, got, ds[0].So, ds[0].Sha256)
	}
}

// caHaChuBatBuoc: chuỗi có tên của corpus mà spec §13.2 dựa vào.
var caHaChuBatBuoc = []string{
	"sigma-cuoi-tu", "sigma-sau-mot-chu", "i-cham-tren", "dz-tieu-de", "lm-truoc-sigma", "hai-sigma",
	"sigma-lm-roi-chu", "hai-lm-truoc-sigma", "garay-hoa", "unicode17-hoa", "viet-hoa", "nfd-viet-hoa",
}

// Chuỗi đặc biệt của probe: toLowerCase (kể cả 800 chuỗi ngẫu nhiên quanh
// Final_Sigma), trim(), trim().split(/\s+/).filter(Boolean), SAFE_QUERY_REGEX.
func TestUnicodeV8_ChuoiDacBiet_KhopV8(t *testing.T) {
	ds := docCorpusUnicode(t)
	dem := map[string]int{}
	coTen := map[string]bool{}
	b := 0
	bao := func(v vectorUnicode, format string, args ...any) {
		t.Helper()
		if b++; b <= 20 {
			t.Errorf("corpus dòng %d (%s %U): "+format, append([]any{v.dong, v.Loai, []rune(v.Vao)}, args...)...)
		}
	}
	for _, v := range ds {
		dem[v.Loai]++
		coTen[v.Ten] = true
		switch v.Loai {
		case "ha-chu-chuoi":
			if got := ToLowerJS(v.Vao); got != v.Ra {
				bao(v, "ToLowerJS = %U, V8 = %U", []rune(got), []rune(v.Ra))
			}
		case "trim":
			if got := TrimJS(v.Vao); got != v.Ra {
				bao(v, "TrimJS = %U, V8 = %U", []rune(got), []rune(v.Ra))
			}
		case "tach":
			if got := TachTuJS(v.Vao); got == nil || !slices.Equal(got, v.Tu) {
				bao(v, "TachTuJS = %q, V8 = %q", got, v.Tu)
			}
		case "an-toan":
			if got := QueryAnToan(v.Vao); got != v.Dat {
				bao(v, "QueryAnToan = %v, V8 = %v", got, v.Dat)
			}
		}
	}
	if b > 0 {
		t.Errorf("%d chuỗi lệch V8", b)
	}
	for loai, toiThieu := range map[string]int{"ha-chu-chuoi": 832, "trim": 38, "tach": 19, "an-toan": 76, "ha-chu": 1488, "dai": 2218} {
		if dem[loai] < toiThieu {
			t.Errorf("corpus có %d dòng %s, lần sinh lát 1d.1 có %d", dem[loai], loai, toiThieu)
		}
	}
	for _, ten := range caHaChuBatBuoc {
		if !coTen[ten] {
			t.Errorf("corpus thiếu chuỗi bắt buộc %q", ten)
		}
	}
}

// chuoi dựng chuỗi từ code point (tránh viết ký tự vô hình hay escape trong
// mã nguồn).
func chuoi(cps ...rune) string { return string(cps) }

// KhoangTrangJS có đúng 25 code point của spec §13.2; U+0085 (unicode.IsSpace
// của Go nhận), U+180E (rời Zs từ Unicode 6.3), U+200B không thuộc.
func TestKhoangTrangJS_25CodePointCuaSpec(t *testing.T) {
	muon := []rune{0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x20, 0xA0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005,
		0x2006, 0x2007, 0x2008, 0x2009, 0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF}
	var got []rune
	moiCodePoint(func(r rune) {
		if KhoangTrangJS(r) {
			got = append(got, r)
		}
	})
	if !slices.Equal(got, muon) {
		t.Errorf("KhoangTrangJS nhận %U, muốn %U", got, muon)
	}
	for _, r := range []rune{0x85, 0x180E, 0x200B, 0x200C, 0x2060, 0x1C, 0xFFFD} {
		if KhoangTrangJS(r) {
			t.Errorf("KhoangTrangJS(%U) = true, muốn false", r)
		}
	}
}

// Vì sao không dùng thư viện Go (S37): \s của regexp chỉ có 5 khoảng trắng
// ASCII; strings.ToLower không có sigma cuối và hạ U+0130 thành một ký tự.
func TestChuoiJS_ThuVienGoKhongDung(t *testing.T) {
	reS := regexp.MustCompile(`^\s$`)
	soNhan := 0
	moiCodePoint(func(r rune) {
		if KhoangTrangJS(r) && reS.MatchString(string(r)) {
			soNhan++
		}
	})
	if soNhan != 5 {
		t.Errorf("\\s của regexp nhận %d trong 25 khoảng trắng JS, muốn 5", soNhan)
	}
	sas := chuoi(0x03A3, 0x0391, 0x03A3)
	if strings.ToLower(sas) == ToLowerJS(sas) {
		t.Errorf("strings.ToLower(ΣΑΣ) trùng ToLowerJS: %U", []rune(ToLowerJS(sas)))
	}
	if strings.ToLower(chuoi(0x130)) == ToLowerJS(chuoi(0x130)) {
		t.Errorf("strings.ToLower(U+0130) trùng ToLowerJS")
	}
}

// Review Focus (1) của plan 1d.1, mức hàm: chữ ngoài Unicode 15 và khoảng
// trắng JS qua SAFE_QUERY_REGEX; NFD tiếng Việt, U+FE0F, U+200B, U+180E,
// U+0085 trượt. Kỳ vọng như Nest (spec §13.A; KS1d Sg §2, probe HTTP).
func TestQueryAnToan_UnicodeVaKhoangTrangJS(t *testing.T) {
	for _, ca := range []struct {
		ten  string
		s    string
		muon bool
	}{
		{"garay-10d50", chuoi(0x10D50, 0x10D51), true},
		{"garay-10d40", chuoi(0x10D40, 0x10D41), true},
		{"garay-10d65", "a" + chuoi(0x10D65), true},
		{"cjk-ext-j", chuoi(0x323B0, 0x323B1), true},
		{"nbsp-2", chuoi(0xA0, 0xA0), true},
		{"vt", chuoi(0x0B) + "ab", true},
		{"u2028", chuoi(0x2028) + "ab", true},
		{"u3000", chuoi(0x3000) + "ab", true},
		{"bom", chuoi(0xFEFF) + "ab", true},
		{"hai-cach", "  ", true},
		{"gach-duoi-cham-phay", "a-b_c.d,e", true},
		{"nfd-viet", "die" + chuoi(0x0302, 0x0323) + "n", false},
		{"fe0f", "ab" + chuoi(0xFE0F), false},
		{"u200b", chuoi(0x200B) + "ab", false},
		{"u180e", chuoi(0x180E) + "ab", false},
		{"u0085", chuoi(0x85) + "ab", false},
		{"rong", "", false},
		{"cham-than", "ab!", false},
		{"byte-hong", "ab\xff", false},
	} {
		if got := QueryAnToan(ca.s); got != ca.muon {
			t.Errorf("%s: QueryAnToan(%U) = %v, muốn %v", ca.ten, []rune(ca.s), got, ca.muon)
		}
	}
}

// Spec §13.2: ΣΑΣ→σας, ΑΣ→ας, İstanbul→i + U+0307 + stanbul, ǅa→ǆa, ʰΣ→ʰσ.
func TestToLowerJS_CaSpec(t *testing.T) {
	for _, ca := range []struct {
		ten       string
		vao, muon string
	}{
		{"sigma-cuoi-tu", chuoi(0x03A3, 0x0391, 0x03A3), chuoi(0x03C3, 0x03B1, 0x03C2)},
		{"sigma-sau-mot-chu", chuoi(0x0391, 0x03A3), chuoi(0x03B1, 0x03C2)},
		{"i-cham-tren", chuoi(0x0130) + "stanbul", "i" + chuoi(0x0307) + "stanbul"},
		{"dz-tieu-de", chuoi(0x01C5) + "a", chuoi(0x01C6) + "a"},
		{"lm-truoc-sigma", chuoi(0x02B0, 0x03A3), chuoi(0x02B0, 0x03C3)},
		{"sigma-mot-minh", chuoi(0x03A3), chuoi(0x03C3)},
		{"sigma-roi-lm-roi-chu", chuoi(0x0391, 0x03A3, 0x02B0, 0x0391), chuoi(0x03B1, 0x03C3, 0x02B0, 0x03B1)},
		{"ascii", "IPhone 15", "iphone 15"},
		{"byte-hong-giu-nguyen", "A\xffB", "a\xffb"},
	} {
		if got := ToLowerJS(ca.vao); got != ca.muon {
			t.Errorf("%s: ToLowerJS(%U) = %U, muốn %U", ca.ten, []rune(ca.vao), []rune(got), []rune(ca.muon))
		}
	}
}

func TestToLowerJS_ASCIIThuongKhongCapPhat(t *testing.T) {
	s := "iphone 15 pro-max"
	if n := testing.AllocsPerRun(100, func() { _ = ToLowerJS(s) }); n != 0 {
		t.Errorf("ToLowerJS(%q) cấp phát %v lần, muốn 0", s, n)
	}
}

// Review Focus (2) của plan 1d.1, mức hàm: độ dài theo validator.isLength —
// code point (U+1D400 dài 1), trừ selector U+FE0E/U+FE0F đứng ngay sau một
// đơn vị không phải selector. Số kỳ vọng lấy từ Node thật (vector dodai của
// corpus.jsonl, class-validator 0.14.4 + validator 13.15.35).
func TestDoDaiIsLength_TheoCodePoint(t *testing.T) {
	a := chuoi(0x1D400)
	vs := chuoi(0xFE0F)
	for _, ca := range []struct {
		ten  string
		s    string
		muon int
	}{
		{"rong", "", 0},
		{"ab", "ab", 2},
		{"26-ngoai-bmp", strings.Repeat(a, 26), 26},
		{"51-ngoai-bmp", strings.Repeat(a, 51), 51},
		{"a-fe0f", "a" + vs, 1},
		{"a-63-fe0f", "a" + strings.Repeat(vs, 63), 63},
		{"a-70-fe0f", "a" + strings.Repeat(vs, 70), 70},
		{"fe0f-dau", vs + "a", 2},
		{"hai-fe0f", vs + vs, 2},
		{"ngoai-bmp-fe0f", a + vs, 1},
		{"hai-selector-sau-a", "a" + chuoi(0xFE0E, 0xFE0F), 2},
		{"tron", "ab" + vs + "c" + chuoi(0xFE0E), 3},
		{"zwj", chuoi(0x1F468, 0x200D, 0x1F469, 0x200D, 0x1F467), 5},
		{"nfd", "die" + chuoi(0x0302, 0x0323) + "n", 6},
	} {
		if got := DoDaiIsLength(ca.s); got != ca.muon {
			t.Errorf("%s: DoDaiIsLength = %d, muốn %d", ca.ten, got, ca.muon)
		}
	}
}

func TestTrimTachTuJS_KhoangTrangJS(t *testing.T) {
	ws := chuoi(0xFEFF, 0xA0, 0x3000, 0x2028, 0x0B)
	if got := TrimJS(ws + "a b" + ws); got != "a b" {
		t.Errorf("TrimJS = %q", got)
	}
	if got := TrimJS(chuoi(0x85) + "a"); got != chuoi(0x85)+"a" {
		t.Errorf("TrimJS cắt U+0085: %q", got)
	}
	if got := TachTuJS(ws + "a" + ws + "b" + chuoi(0x200B) + "c" + ws); !slices.Equal(got, []string{"a", "b" + chuoi(0x200B) + "c"}) {
		t.Errorf("TachTuJS = %q", got)
	}
	for _, s := range []string{"", ws} {
		if got := TachTuJS(s); got == nil || len(got) != 0 {
			t.Errorf("TachTuJS(%q) = %#v, muốn []string{} non-nil", s, got)
		}
	}
}

// FuzzChuoiJS: ToLowerJS, TachTuJS không panic trên chuỗi bất kỳ (kể cả byte
// UTF-8 hỏng); DoDaiIsLength nằm giữa số rune trừ số selector và số rune;
// QueryAnToan và TachTuJS không đổi sau TrimJS (khi còn ký tự).
func FuzzChuoiJS(f *testing.F) {
	for _, s := range []string{"", "ab", "ΣΑΣ", "a\xffb", chuoi(0x02B0, 0x03A3), chuoi(0xFEFF, 0x61, 0xFE0F)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_ = ToLowerJS(s)
		_ = TachTuJS(s)
		n, soRune, soSelector := DoDaiIsLength(s), 0, 0
		for _, r := range s {
			soRune++
			if r == 0xFE0E || r == 0xFE0F {
				soSelector++
			}
		}
		if n < soRune-soSelector || n > soRune {
			t.Fatalf("DoDaiIsLength(%q) = %d ngoài [%d, %d]", s, n, soRune-soSelector, soRune)
		}
		if tr := TrimJS(s); tr != "" && QueryAnToan(s) != QueryAnToan(tr) {
			t.Fatalf("QueryAnToan đổi sau TrimJS: %q", s)
		}
		if fmt.Sprint(TachTuJS(TrimJS(s))) != fmt.Sprint(TachTuJS(s)) {
			t.Fatalf("TachTuJS đổi sau TrimJS: %q", s)
		}
	})
}
