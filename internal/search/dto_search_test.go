package search

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// soVectorTimKiem: số vector loại "search" lúc chốt lát 1d.2 (bằng
// soVectorToiThieu["search"] của jsquery). Ít hơn = corpus bị cắt.
const soVectorTimKiem = 1706

type vectorTimKiem struct {
	Loai   string            `json:"loai"`
	Ten    string            `json:"ten"`
	Vao    string            `json:"vao"`
	Status int               `json:"status"`
	Msg0   string            `json:"msg0"`
	Dto    map[string]string `json:"dto"`
}

// docVectorTimKiem đọc mọi vector "search" của corpus jsquery (ghi bằng
// `node scripts/probe/p-jsquery.mjs --ghi` từ ValidationPipe + SearchQueryDto
// THẬT của dist), kèm số dòng.
func docVectorTimKiem(t *testing.T) (ds []vectorTimKiem, dong []int) {
	t.Helper()
	f, err := os.Open(corpusJsquery)
	if err != nil {
		t.Fatalf("mở corpus của jsquery: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for n := 1; sc.Scan(); n++ {
		var v vectorTimKiem
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			t.Fatalf("%s:%d: %v", corpusJsquery, n, err)
		}
		if v.Loai == "search" {
			ds = append(ds, v)
			dong = append(dong, n)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ds, dong
}

// nhanSoJS ghi số như probe: "n:" + 16 hex big-endian của bit float64.
func nhanSoJS(f float64) string {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], math.Float64bits(f))
	return "n:" + hex.EncodeToString(b[:])
}

// nhanTimKiem dựng lại dto như probe ghi: field khác undefined, kể cả mặc
// định của lớp (sort, limit).
func nhanTimKiem(d timKiemDTO) map[string]string {
	ra := map[string]string{"q": "s:" + d.Q, "sort": "s:" + d.Sort, "limit": nhanSoJS(d.Limit)}
	for ten, p := range map[string]*string{"category": d.Category, "shopId": d.ShopID, "cursor": d.Cursor} {
		if p != nil {
			ra[ten] = "s:" + *p
		}
	}
	for ten, p := range map[string]*float64{"minPrice": d.MinPrice, "maxPrice": d.MaxPrice, "rating": d.Rating} {
		if p != nil {
			ra[ten] = nhanSoJS(*p)
		}
	}
	if d.IsFlashSale != nil {
		ra["isFlashSale"] = "b:" + strconv.FormatBool(*d.IsFlashSale)
	}
	return ra
}

// Schema thật của route khớp Nest trên mọi vector "search" của corpus: 400
// cùng msg[0]; 200 thì timKiemDTO đúng từng field (theo bit với số) mà
// ValidationPipe đưa cho service, kể cả mặc định sort/limit và cách phân
// biệt vắng với chuỗi rỗng.
func TestDocTimKiem_KhopCorpusNest(t *testing.T) {
	ds, dong := docVectorTimKiem(t)
	so200, lech := 0, 0
	for i, v := range ds {
		d, err := docTimKiem(jsquery.Parse(v.Vao))
		var bao string
		switch {
		case err != nil:
			if status, msg := httpx.StatusFor(err); status != v.Status || msg != v.Msg0 {
				bao = "Go " + strconv.Itoa(status) + " " + msg + ", Nest " + strconv.Itoa(v.Status) + " " + v.Msg0
			}
		case v.Status != 200:
			bao = "Go 200, Nest " + v.Msg0
		default:
			so200++
			if got := nhanTimKiem(d); !maps.Equal(got, v.Dto) {
				bao = "dto Go " + moTaNhan(got) + ", Nest " + moTaNhan(v.Dto)
			}
		}
		if bao != "" {
			if lech++; lech <= 20 {
				vao := v.Vao
				if len(vao) > 120 {
					vao = vao[:120] + "…"
				}
				t.Errorf("corpus dòng %d (%s %q): %s", dong[i], v.Ten, vao, bao)
			}
		}
	}
	if lech > 0 {
		t.Errorf("%d/%d vector lệch", lech, len(ds))
	}
	if len(ds) < soVectorTimKiem || so200 == 0 {
		t.Errorf("corpus có %d vector search (%d vector 200), muốn ≥ %d và có 200", len(ds), so200, soVectorTimKiem)
	}
}

func moTaNhan(m map[string]string) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(m)) {
		b.WriteString(k + "=" + strconv.Quote(m[k]) + " ")
	}
	return b.String()
}

// moTaDTO in timKiemDTO theo thứ tự field của Nest, bỏ field vắng: chuỗi
// NGUYÊN VĂN trong nháy kép (không escape, để bảng kỳ vọng viết được ký tự
// thật mà mã nguồn không cần escape unicode), số dạng 'g' ngắn nhất (-0 in
// "-0"), bool true/false.
func moTaDTO(d timKiemDTO) string {
	nhay := func(s string) string { return `"` + s + `"` }
	phan := []string{"q:" + nhay(d.Q)}
	chuoi := func(ten string, p *string) {
		if p != nil {
			phan = append(phan, ten+":"+nhay(*p))
		}
	}
	so := func(ten string, p *float64) {
		if p != nil {
			phan = append(phan, ten+":"+strconv.FormatFloat(*p, 'g', -1, 64))
		}
	}
	chuoi("category", d.Category)
	so("minPrice", d.MinPrice)
	so("maxPrice", d.MaxPrice)
	so("rating", d.Rating)
	chuoi("shopId", d.ShopID)
	if d.IsFlashSale != nil {
		phan = append(phan, "isFlashSale:"+strconv.FormatBool(*d.IsFlashSale))
	}
	phan = append(phan, "sort:"+nhay(d.Sort))
	chuoi("cursor", d.Cursor)
	phan = append(phan, "limit:"+strconv.FormatFloat(d.Limit, 'g', -1, 64))
	return strings.Join(phan, " ")
}

const (
	msgQ            = "Query contains unsupported characters"
	msgQDai         = "q must be shorter than or equal to 100 characters"
	msgCategory     = "category must be shorter than or equal to 64 characters"
	msgShop         = "shopId must be shorter than or equal to 64 characters"
	msgMinAm        = "minPrice must not be less than 0"
	msgMinNguyen    = "minPrice must be an integer number"
	msgMaxAm        = "maxPrice must not be less than 0"
	msgMaxNguyen    = "maxPrice must be an integer number"
	msgRating1      = "rating must not be less than 1"
	msgRatingNguyen = "rating must be an integer number"
	msgFlash        = "isFlashSale must be a boolean value"
	msgSort         = "sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating"
	msgCursor       = "cursor must be shorter than or equal to 500 characters"
	msgLimit1       = "limit must not be less than 1"
	msgLimitNguyen  = "limit must be an integer number"
	macDinhTK       = `sort:"relevance" limit:24`
)

// timKiemTheoSpec: kỳ vọng của spec §13.B (bảng DTO, "Ca đáng chú ý"; KS1d
// Sr §2 vmatrix trên Nest thật) cho từng ca có tên của corpus search. Chuỗi
// bắt đầu bằng "400 " là msg[0]; còn lại là moTaDTO của 200. Corpus do Node
// sinh lại được; bảng này chốt để một lần sinh lại làm ĐỔI hợp đồng thì đỏ.
var timKiemTheoSpec = map[string]string{
	"tk-vang-q": "400 " + msgQ, "tk-q-rong": "400 " + msgQ, "tk-q-lap": "400 " + msgQ,
	"tk-q-cham-than": "400 " + msgQ, "tk-q-nhay-don": "400 " + msgQ, "tk-q-gach-cheo": "400 " + msgQ,
	"tk-q-emoji": "400 " + msgQ, "tk-q-nfd": "400 " + msgQ, "tk-q-cong-ma-hoa": "400 " + msgQ,
	"tk-q-u200b": "400 " + msgQ, "tk-q-phan-tram": "400 " + msgQ, "tk-q-phan-tram-hong": "400 " + msgQ,
	"tk-q-101-a": "400 " + msgQDai, "tk-q-101-chu-dam": "400 " + msgQDai,
	"tk-q-ngoac": "400 property q[] should not exist", "tk-q-ngoac-key": "400 property q[a] should not exist",
	"tk-q-hoa":  "400 property Q should not exist",
	"tk-q-cach": `q:" " ` + macDinhTK, "tk-q-tab": "q:\"\t\" " + macDinhTK, "tk-q-cong": `q:" " ` + macDinhTK,
	"tk-q-100-a":       `q:"` + strings.Repeat("a", 100) + `" ` + macDinhTK,
	"tk-q-100-chu-dam": `q:"` + strings.Repeat(string(rune(0x1d400)), 100) + `" ` + macDinhTK,
	"tk-q-viet-nfc":    `q:"sản" ` + macDinhTK, "tk-q-a-cong-b": `q:"a b" ` + macDinhTK,
	"tk-q-em-space":       `q:"` + string(rune(0x2003)) + `" ` + macDinhTK,
	"tk-q-nbsp":           `q:"` + string(rune(0xa0)) + `" ` + macDinhTK,
	"tk-q-u3000":          `q:"` + string(rune(0x3000)) + `" ` + macDinhTK,
	"tk-q-u2028":          `q:"a` + string(rune(0x2028)) + `b" ` + macDinhTK,
	"tk-q-bom":            `q:"` + string(rune(0xfeff)) + `soap" ` + macDinhTK,
	"tk-q-garay":          `q:"` + string([]rune{0x10d50, 0x10d51}) + `" ` + macDinhTK,
	"tk-q-cach-bao-quanh": `q:"  soap  " ` + macDinhTK, "tk-q-chi-dau-cham": `q:"..." ` + macDinhTK,
	"tk-category-rong": `q:"a" category:"" ` + macDinhTK, "tk-category-thieu-bang": `q:"a" category:"" ` + macDinhTK,
	"tk-category-64":         `q:"a" category:"` + strings.Repeat("x", 64) + `" ` + macDinhTK,
	"tk-category-khong-uuid": `q:"a" category:"abc" ` + macDinhTK,
	"tk-category-65":         "400 " + msgCategory, "tk-category-lap": "400 " + msgCategory,
	"tk-min-rong": `q:"a" minPrice:0 ` + macDinhTK, "tk-min-am-0": `q:"a" minPrice:-0 ` + macDinhTK,
	"tk-min-1e3": `q:"a" minPrice:1000 ` + macDinhTK, "tk-min-0x10": `q:"a" minPrice:16 ` + macDinhTK,
	"tk-min-cach-5": `q:"a" minPrice:5 ` + macDinhTK, "tk-min-1e21": `q:"a" minPrice:1e+21 ` + macDinhTK,
	"tk-min-2-mu-63": `q:"a" minPrice:9.223372036854776e+18 ` + macDinhTK,
	"tk-min-1e308":   `q:"a" minPrice:1e+308 ` + macDinhTK,
	"tk-min-am":      "400 " + msgMinAm, "tk-min-abc": "400 " + msgMinAm, "tk-min-lap": "400 " + msgMinAm,
	"tk-min-le": "400 " + msgMinNguyen, "tk-min-infinity": "400 " + msgMinNguyen,
	"tk-max-am": "400 " + msgMaxAm, "tk-max-le": "400 " + msgMaxNguyen,
	"tk-max-120000": `q:"a" maxPrice:120000 ` + macDinhTK,
	"tk-min-max":    `q:"a" minPrice:100000 maxPrice:500000 ` + macDinhTK,
	"tk-rating-0":   "400 " + msgRating1, "tk-rating-rong": "400 " + msgRating1, "tk-rating-le": "400 " + msgRatingNguyen,
	"tk-rating-6": `q:"a" rating:6 ` + macDinhTK, "tk-rating-1e39": `q:"a" rating:1e+39 ` + macDinhTK,
	"tk-shop-64":         `q:"a" shopId:"` + strings.Repeat("x", 64) + `" ` + macDinhTK,
	"tk-shop-65":         "400 " + msgShop,
	"tk-shop-khong-uuid": `q:"a" shopId:"not-a-uuid" ` + macDinhTK, "tk-shop-rong": `q:"a" shopId:"" ` + macDinhTK,
	"tk-flash-false": `q:"a" isFlashSale:false ` + macDinhTK, "tk-flash-0": `q:"a" isFlashSale:false ` + macDinhTK,
	"tk-flash-true": `q:"a" isFlashSale:true ` + macDinhTK, "tk-flash-rong": "400 " + msgFlash,
	"tk-flash-thieu-bang": "400 " + msgFlash, "tk-flash-lap": "400 " + msgFlash,
	"tk-flash-tab-1": `q:"a" isFlashSale:true ` + macDinhTK,
	"tk-sort-rong":   "400 " + msgSort, "tk-sort-popular": "400 " + msgSort, "tk-sort-hoa": "400 " + msgSort,
	"tk-sort-lap":  "400 " + msgSort,
	"tk-sort-sold": `q:"a" sort:"sold" limit:24`, "tk-sort-price-asc": `q:"a" sort:"price_asc" limit:24`,
	"tk-sort-price-desc": `q:"a" sort:"price_desc" limit:24`, "tk-sort-newest": `q:"a" sort:"newest" limit:24`,
	"tk-sort-rating": `q:"a" sort:"rating" limit:24`, "tk-sort-relevance": `q:"a" ` + macDinhTK,
	"tk-cursor-rong": `q:"a" sort:"relevance" cursor:"" limit:24`,
	"tk-cursor-500":  `q:"a" sort:"relevance" cursor:"` + strings.Repeat("c", 500) + `" limit:24`,
	"tk-cursor-rac":  `q:"a" sort:"relevance" cursor:"rac" limit:24`,
	"tk-cursor-501":  "400 " + msgCursor, "tk-cursor-lap": "400 " + msgCursor,
	"tk-limit-0": "400 " + msgLimit1, "tk-limit-rong": "400 " + msgLimit1, "tk-limit-abc": "400 " + msgLimit1,
	"tk-limit-am": "400 " + msgLimit1, "tk-limit-le": "400 " + msgLimitNguyen,
	"tk-limit-10001": `q:"a" sort:"relevance" limit:10001`, "tk-limit-1e2": `q:"a" sort:"relevance" limit:100`,
	"tk-limit-1e21": `q:"a" sort:"relevance" limit:1e+21`,
	"tk-page":       "400 property page should not exist", "tk-shop-sai-ten": "400 property shop should not exist",
	"tk-foo": "400 property foo should not exist", "tk-foo-khong-q": "400 property foo should not exist",
	"tk-proto": `q:"a" ` + macDinhTK, "tk-constructor": `q:"a" ` + macDinhTK, "tk-tostring": `q:"a" ` + macDinhTK,
	"tk-limit-khong-q": "400 " + msgQ, "tk-min-truoc-q-sai": "400 " + msgQ, "tk-q-sai-min-sai": "400 " + msgQ,
	"tk-sort-truoc-q-rong": "400 " + msgQ, "tk-zzz-truoc-q-sai": "400 property zzz should not exist",
	"tk-thu-tu-field": "400 " + msgCategory, "tk-thu-tu-sau-category": "400 " + msgMinAm,
	"tk-du-field": `q:"soap" category:"c1" minPrice:1 maxPrice:2 rating:3 shopId:"s1" isFlashSale:true ` +
		`sort:"newest" cursor:"WzFd" limit:5`,
}

// Review Focus (3) của plan 1d.2 ở mức DTO: mỗi ca có tên của corpus search
// ra đúng kỳ vọng của spec §13.B, ở cả phía Nest (corpus) lẫn phía Go —
// minPrice rỗng ⇒ 0 có mặt, 1e3/0x10/%205 ép như Number(), Infinity ⇒ IsInt,
// isFlashSale=false ⇒ false (@ToBoolean() của Nest 475ac71), limit=10001 hợp lệ (không @Max, NB-010),
// __proto__/constructor/toString bị bỏ im lặng.
func TestDocTimKiem_TheoSpec(t *testing.T) {
	ds, dong := docVectorTimKiem(t)
	daThay := map[string]bool{}
	for i, v := range ds {
		if v.Ten == "" {
			continue
		}
		muon, co := timKiemTheoSpec[v.Ten]
		if !co {
			t.Errorf("corpus dòng %d: ca search %q chưa có trong timKiemTheoSpec", dong[i], v.Ten)
			continue
		}
		daThay[v.Ten] = true
		if laLoi := strings.HasPrefix(muon, "400 "); laLoi != (v.Status == 400) ||
			(laLoi && v.Msg0 != strings.TrimPrefix(muon, "400 ")) {
			t.Errorf("%s: Nest (corpus) %d %q, spec muốn %q", v.Ten, v.Status, v.Msg0, muon)
		}
		d, err := docTimKiem(jsquery.Parse(v.Vao))
		got := ""
		if err != nil {
			_, msg := httpx.StatusFor(err)
			got = "400 " + msg
		} else {
			got = moTaDTO(d)
		}
		if got != muon {
			t.Errorf("%s: Go %q\n  spec muốn %q", v.Ten, got, muon)
		}
	}
	for _, ten := range slices.Sorted(maps.Keys(timKiemTheoSpec)) {
		if !daThay[ten] {
			t.Errorf("corpus thiếu ca search %q", ten)
		}
	}
}
