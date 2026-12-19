package search

// filtersHash và khoaCacheTimKiem so với code THẬT của Nest (spec SP1 §13.B
// "search_log", "Cache v2"; KS1d Sr §6, §7, C4, C5, Hd §2.3): corpus
// testdata/khoa-search.jsonl do scripts/probe/p-search-khoa.mjs sinh —
// ValidationPipe + SearchService.search + SearchCacheService.hashKey +
// SearchLogService.log của dist, mỗi dòng một query của /search cùng instance
// DTO (ghi theo kiểu và theo bit), filters_hash và <h> mà Nest tính ra.

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

const (
	// Hai vector cố định của spec §13.B.
	filtersHashMacDinh  = "10825ba9b057c6bd95bbc5cec97e6aa1" // {"sort":"relevance"}
	khoaBronzeLimit3    = "9bea9796bbaf0939920ab201a8bb6402" // q=bronze&limit=3
	duongCorpusKhoa     = "testdata/khoa-search.jsonl"
	soDongCorpusKhoaMin = 50
)

func conTro[T any](v T) *T { return &v }

func TestFiltersHash_VectorSpec(t *testing.T) {
	d := timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24}
	if got := filtersHash(d); got != filtersHashMacDinh {
		t.Errorf("filtersHash(q=soap) = %s, muốn %s", got, filtersHashMacDinh)
	}
}

func TestKhoaCacheTimKiem_VectorSpec(t *testing.T) {
	d := timKiemDTO{Q: "bronze", Sort: "relevance", Limit: 3}
	if got := khoaCacheTimKiem(d); got != khoaBronzeLimit3 {
		t.Errorf("khoaCacheTimKiem(q=bronze&limit=3) = %s, muốn %s", got, khoaBronzeLimit3)
	}
}

// Chuỗi mà hashKey băm, nguyên văn KS1d (Sr §7 cho q=soap; Hd §2.3 cho
// q=bronze&limit=3): đủ 10 field, xếp theo tên, vắng là `""`.
func TestChuoiKhoaCacheTimKiem_ChuoiNest(t *testing.T) {
	for _, ca := range []struct {
		d    timKiemDTO
		muon string
	}{
		{timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24},
			`category=""&cursor=""&isFlashSale=""&limit=24&maxPrice=""&minPrice=""&q="soap"&rating=""&shopId=""&sort="relevance"`},
		{timKiemDTO{Q: "bronze", Sort: "relevance", Limit: 3},
			`category=""&cursor=""&isFlashSale=""&limit=3&maxPrice=""&minPrice=""&q="bronze"&rating=""&shopId=""&sort="relevance"`},
	} {
		if got := chuoiKhoaCacheTimKiem(ca.d); got != ca.muon {
			t.Errorf("chuoiKhoaCacheTimKiem(%+v) =\n%s\nmuốn\n%s", ca.d, got, ca.muon)
		}
	}
}

// Thứ tự field là Object.keys(dto).sort(): so đơn vị UTF-16, với tên ASCII là
// so byte — slices.Sort của Go. Đủ 10 own property của SearchQueryDto.
func TestChuoiKhoaCacheTimKiem_ThuTuSortJS(t *testing.T) {
	d := timKiemDTO{Q: "x", Category: conTro("c"), MinPrice: conTro(1.0), MaxPrice: conTro(2.0), Rating: conTro(3.0),
		ShopID: conTro("s"), IsFlashSale: conTro(true), Sort: "sold", Cursor: conTro("k"), Limit: 5}
	var ten []string
	for _, cap := range strings.Split(chuoiKhoaCacheTimKiem(d), "&") {
		k, _, _ := strings.Cut(cap, "=")
		ten = append(ten, k)
	}
	lop := []string{"q", "category", "minPrice", "maxPrice", "rating", "shopId", "isFlashSale", "sort", "cursor", "limit"}
	slices.Sort(lop)
	if !slices.Equal(ten, lop) {
		t.Errorf("thứ tự field = %v, muốn %v", ten, lop)
	}
}

// giaTriJS là JSON.stringify của V8, không phải json.Marshal: không escape <,
// >, &, U+2028, U+2029; số in như Number::toString.
func TestGiaTriJS_NhuJSONStringify(t *testing.T) {
	u2028, u2029 := string(rune(0x2028)), string(rune(0x2029))
	for _, ca := range []struct {
		v    any
		muon string
	}{
		{"", `""`},
		{`a"b\c`, `"a\"b\\c"`},
		{"<script>&", `"<script>&"`},
		{u2028 + u2029, `"` + u2028 + u2029 + `"`},
		{"\b\t\n\f\r", `"\b\t\n\f\r"`},
		{"sản phẩm 😀", `"sản phẩm 😀"`},
		{"a\xffb", `"a` + string(rune(0xFFFD)) + `b"`},
		{0.0, `0`},
		{math.Copysign(0, -1), `0`},
		{24.0, `24`},
		{1e21, `1e+21`},
		{1e39, `1e+39`},
		{9223372036854775807.0, `9223372036854776000`},
		{123456789012345680000.0, `123456789012345680000`},
		{math.Inf(1), `null`},
		{math.NaN(), `null`},
		{true, `true`},
		{false, `false`},
	} {
		if got := string(giaTriJS(ca.v)); got != ca.muon {
			t.Errorf("giaTriJS(%#v) = %s, muốn %s", ca.v, got, ca.muon)
		}
	}
}

// vectorKhoa là một dòng của testdata/khoa-search.jsonl.
type vectorKhoa struct {
	Ten         string            `json:"ten"`
	QS          string            `json:"qs"`
	DTO         map[string]string `json:"dto"`
	Query       string            `json:"query"`
	FiltersHash string            `json:"filtersHash"`
	Khoa        string            `json:"khoa"`
}

func docCorpusKhoa(t *testing.T) []vectorKhoa {
	t.Helper()
	f, err := os.Open(duongCorpusKhoa)
	if err != nil {
		t.Fatalf("mở corpus (sinh bằng node scripts/probe/p-search-khoa.mjs --ghi): %v", err)
	}
	defer f.Close()
	var ds []vectorKhoa
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var v vectorKhoa
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("dòng %d: %v", len(ds)+1, err)
		}
		ds = append(ds, v)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

// dtoTuCorpus dựng timKiemDTO từ field của instance DTO Nest: "s:<chuỗi>",
// "n:<16 hex bit>", "b:true|false". Field vắng là nil; sort và limit phải có.
func dtoTuCorpus(t *testing.T, v vectorKhoa) timKiemDTO {
	t.Helper()
	chuoi := func(k, s string) string {
		if !strings.HasPrefix(s, "s:") {
			t.Fatalf("%s: %s = %q, muốn chuỗi", v.Ten, k, s)
		}
		return s[2:]
	}
	so := func(k, s string) float64 {
		b, err := hex.DecodeString(strings.TrimPrefix(s, "n:"))
		if !strings.HasPrefix(s, "n:") || err != nil || len(b) != 8 {
			t.Fatalf("%s: %s = %q, muốn số theo bit", v.Ten, k, s)
		}
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	var d timKiemDTO
	coSort, coLimit := false, false
	for k, s := range v.DTO {
		switch k {
		case "q":
			d.Q = chuoi(k, s)
		case "category":
			d.Category = conTro(chuoi(k, s))
		case "shopId":
			d.ShopID = conTro(chuoi(k, s))
		case "cursor":
			d.Cursor = conTro(chuoi(k, s))
		case "sort":
			d.Sort, coSort = chuoi(k, s), true
		case "minPrice":
			d.MinPrice = conTro(so(k, s))
		case "maxPrice":
			d.MaxPrice = conTro(so(k, s))
		case "rating":
			d.Rating = conTro(so(k, s))
		case "limit":
			d.Limit, coLimit = so(k, s), true
		case "isFlashSale":
			if s != "b:true" && s != "b:false" {
				t.Fatalf("%s: isFlashSale = %q", v.Ten, s)
			}
			d.IsFlashSale = conTro(s == "b:true")
		default:
			t.Fatalf("%s: field lạ %q", v.Ten, k)
		}
	}
	if !coSort || !coLimit {
		t.Fatalf("%s: DTO Nest thiếu mặc định sort/limit: %v", v.Ten, v.DTO)
	}
	return d
}

func TestBamTimKiem_KhopCorpusNest(t *testing.T) {
	ds := docCorpusKhoa(t)
	if len(ds) < soDongCorpusKhoaMin {
		t.Fatalf("corpus có %d dòng, muốn ≥ %d", len(ds), soDongCorpusKhoaMin)
	}
	theoTen := map[string]vectorKhoa{}
	for _, v := range ds {
		theoTen[v.Ten] = v
		d := dtoTuCorpus(t, v)
		if got := filtersHash(d); got != v.FiltersHash {
			t.Errorf("%s (%s): filtersHash = %s, Nest %s", v.Ten, v.QS, got, v.FiltersHash)
		}
		if got := khoaCacheTimKiem(d); got != v.Khoa {
			t.Errorf("%s (%s): khoaCacheTimKiem = %s, Nest %s\nchuỗi Go: %s", v.Ten, v.QS, got, v.Khoa, chuoiKhoaCacheTimKiem(d))
		}
		// Cột query là q nguyên văn: q.slice(0, 200) không cắt (MaxLength(100)).
		if d.Q != v.Query {
			t.Errorf("%s: query Nest ghi %q, khác q %q", v.Ten, v.Query, d.Q)
		}
	}
	// Ca mà spec và Review Focus dựa vào phải có mặt, và ra đúng vector/cặp.
	for _, ca := range []struct {
		ten, filtersHash, khoa string
	}{
		{"q-bronze-limit-3", filtersHashMacDinh, khoaBronzeLimit3},
		{"mac-dinh", filtersHashMacDinh, theoTen["limit-24"].Khoa},
		{"category-rong", theoTen["category-rong"].FiltersHash, theoTen["mac-dinh"].Khoa},
		{"cursor-rong", filtersHashMacDinh, theoTen["mac-dinh"].Khoa},
		{"flash-false", filtersHashMacDinh, theoTen["flash-0"].Khoa},
		{"flash-hoa", filtersHashMacDinh, theoTen["flash-0"].Khoa},
		{"minprice-am-0", theoTen["minprice-rong"].FiltersHash, theoTen["minprice-rong"].Khoa},
	} {
		v, co := theoTen[ca.ten]
		if !co {
			t.Errorf("corpus thiếu ca %q", ca.ten)
			continue
		}
		if v.FiltersHash != ca.filtersHash || v.Khoa != ca.khoa {
			t.Errorf("%s: Nest ra (%s, %s), muốn (%s, %s)", ca.ten, v.FiltersHash, v.Khoa, ca.filtersHash, ca.khoa)
		}
	}
	if theoTen["category-rong"].FiltersHash == filtersHashMacDinh {
		t.Error("category= phải có mặt trong filters_hash (`\"category\":\"\"`), khác không có category")
	}
	if q := theoTen["q-100-chu-dam"].Query; len([]rune(q)) != 100 {
		t.Errorf("q-100-chu-dam: query có %d code point, muốn 100", len([]rune(q)))
	}
}

// Kiểm chéo với bộ đọc query của handler (Task 2): docTimKiem trên query thô
// của từng dòng corpus phải ra ĐÚNG instance DTO mà ValidationPipe của Nest
// dựng (nhanTimKiem: số theo bit, -0 khác 0), và filters_hash, <h> tính từ
// đó trùng Nest — đúng đường service đi (docTimKiem ⇒ khoaCacheTimKiem).
func TestBamTimKiem_DocTimKiemKhopDTONest(t *testing.T) {
	ds := docCorpusKhoa(t)
	if len(ds) < soDongCorpusKhoaMin {
		t.Fatalf("corpus có %d dòng, muốn ≥ %d", len(ds), soDongCorpusKhoaMin)
	}
	for _, v := range ds {
		d, err := docTimKiem(jsquery.Parse(v.QS))
		if err != nil {
			t.Errorf("%s (%s): docTimKiem: %v — Nest nhận query này", v.Ten, v.QS, err)
			continue
		}
		if got := nhanTimKiem(d); !maps.Equal(got, v.DTO) {
			t.Errorf("%s (%s): dto Go %s, Nest %s", v.Ten, v.QS, moTaNhan(got), moTaNhan(v.DTO))
		}
		if got := filtersHash(d); got != v.FiltersHash {
			t.Errorf("%s (%s): filtersHash = %s, Nest %s", v.Ten, v.QS, got, v.FiltersHash)
		}
		if got := khoaCacheTimKiem(d); got != v.Khoa {
			t.Errorf("%s (%s): khoaCacheTimKiem = %s, Nest %s", v.Ten, v.QS, got, v.Khoa)
		}
	}
}

// Key cache của mọi path 200 trong corpus body ES của Task 2
// (testdata/body-es-search.jsonl: cacheKeys là key mà Nest GET trước khi gọi
// ES, gồm cursor, số không @Max, filter rỗng, q có U+2028, BOM, Garay) trùng
// key Go sau khi thêm tiền tố v2 (S51): docTimKiem ⇒ khoaCacheTimKiem ⇒
// Keys.SearchV2Result.
func TestKhoaCacheTimKiem_KhopKeyCorpusBodyES(t *testing.T) {
	so200 := 0
	for i, d := range docCorpusBody(t, fileDuongBodyTimKiem, fileBodyTimKiem, "search") {
		if d.Status != 200 {
			continue
		}
		so200++
		dto, err := docTimKiem(jsquery.Parse(rawQuery(d.Path)))
		if err != nil {
			t.Errorf("dòng %d %s: Go 400 %v, Nest 200", i+1, d.Path, err)
			continue
		}
		muon := appredis.Keys.SearchV2Result(khoaCacheTimKiem(dto))
		var nest []string
		for _, k := range d.CacheKeys {
			nest = append(nest, "search:v2:"+strings.TrimPrefix(k, "search:"))
		}
		if len(nest) != 1 || nest[0] != muon {
			t.Errorf("dòng %d %s: key Go %q, key Nest (thêm v2) %q", i+1, d.Path, muon, nest)
		}
	}
	// Chốt không xanh rỗng: 88 dòng 200 lúc sinh corpus (Nest 475ac71).
	if so200 < 88 {
		t.Errorf("corpus body ES có %d dòng 200, muốn ≥ 88", so200)
	}
}
