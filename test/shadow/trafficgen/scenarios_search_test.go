package main

import (
	"bytes"
	"encoding/base64"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// kieuSuggest: 8 kiểu slot của search-suggest và số slot mỗi chu kỳ 20 (spec
// SP1 §13.A "trafficgen"; KS1d Hd §5).
var kieuSuggest = map[string]int{
	"co-kq": 5, "tien-to": 2, "rong": 3, "loi-400": 6, "head": 1, "gach-cuoi": 1, "bearer-rac": 1, "ff": 1,
}

// queryASCII: query chỉ gồm byte ASCII in được, không dấu cách: request-line
// có byte ≥ 0x80 thô làm Nest trả 400 thân rỗng còn Go thì không (ID-010).
func queryASCII(q string) bool {
	for i := 0; i < len(q); i++ {
		if q[i] <= ' ' || q[i] >= 0x7f {
			return false
		}
	}
	return true
}

// search-suggest: chu kỳ đầu phủ đủ 8 kiểu; mỗi chu kỳ đúng số slot của từng
// kiểu; mọi giá trị của spec (§13.A "trafficgen" và ma trận DTO) và mọi tiền
// tố của -data đều được dùng; method, path, header, DocSanPham đúng từng kiểu;
// không biến thể nào login, đọc items hay nối trang; query toàn ASCII.
func TestKichBanSuggest_PhuDuBienThe(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("search-suggest", d)
	if err != nil {
		t.Fatal(err)
	}
	// 10 qCoKetQua / 5 slot, 12 qRong / 3, 25 qLoi400 / 6, 6 tiền tố / 2 ⇒ 5 chu kỳ.
	if sc.Name != "search-suggest" || len(sc.Variants) != 100 || sc.RPSToiDa != 0 || sc.ChiNang != nil {
		t.Fatalf("Name=%q, %d biến thể, RPSToiDa %d; muốn search-suggest, 100, 0", sc.Name, len(sc.Variants), sc.RPSToiDa)
	}
	for c := 0; c < len(sc.Variants)/20; c++ {
		dem := map[string]int{}
		for _, v := range sc.Variants[20*c : 20*c+20] {
			dem[v.Name]++
		}
		for k, so := range kieuSuggest {
			if dem[k] != so {
				t.Errorf("chu kỳ %d: kiểu %q %d slot, muốn %d", c, k, dem[k], so)
			}
		}
		if len(dem) != len(kieuSuggest) {
			t.Errorf("chu kỳ %d có kiểu lạ: %v", c, dem)
		}
	}

	dung := map[string]map[string]bool{}
	for i, v := range sc.Variants {
		if dung[v.Name] == nil {
			dung[v.Name] = map[string]bool{}
		}
		dung[v.Name][v.Query] = true
		muonMethod, muonPath, muonDoc := http.MethodGet, pathSuggest, true
		switch v.Name {
		case "head":
			muonMethod, muonDoc = http.MethodHead, false
		case "gach-cuoi":
			muonPath = pathSuggest + "/"
		case "ff":
			muonPath, muonDoc = pathSuggest+"/%FF", false
		}
		if v.Method != muonMethod || v.Path != muonPath || v.DocSanPham != muonDoc {
			t.Errorf("%d %s: %s %s DocSanPham=%v, muốn %s %s %v", i, v.Name, v.Method, v.Path, v.DocSanPham,
				muonMethod, muonPath, muonDoc)
		}
		if muon := map[bool]string{true: "Bearer rac"}[v.Name == "bearer-rac"]; v.Header.Get("Authorization") != muon ||
			len(v.Header) > 1 {
			t.Errorf("%d %s: Header %v", i, v.Name, v.Header)
		}
		if v.Auth || v.AuthDuoi != "" || v.DocThan || v.NoiTrang {
			t.Errorf("%d %s: Auth=%v DocThan=%v NoiTrang=%v, route công khai chỉ đếm products", i, v.Name, v.Auth,
				v.DocThan, v.NoiTrang)
		}
		if !queryASCII(v.Query) {
			t.Errorf("%d %s: query %q có byte ngoài ASCII in được", i, v.Name, v.Query)
		}
		if muon := map[bool]string{true: "suggest"}[v.Name != "ff"]; tenBucket(v) != muon {
			t.Errorf("%d %s: tenBucket = %q, muốn %q", i, v.Name, tenBucket(v), muon)
		}
	}

	coKq := append([]string{"q=so", "q=el", "q=se", "q=bronze", "q=soft+bronze", "q=Bronze", "q=s%E1%BA%A3n",
		"q=%C4%91%E1%BB%A7+bi%E1%BA%BFn"}, "prototype=1&q=so", "&q=el&")
	rong := []string{"q=zzqxv", "q=%20%20", "q=a%C2%A0b", "q=%CE%A3%CE%91%CE%A3", "q=a%F0%90%B5%90",
		"q=%F0%B2%8E%B0%F0%B2%8E%B1", "q=%E2%80%A8ab", "q=%E3%80%80ab", "q=%EF%BB%BFab", "q=%0Bab", "q=%09%0A",
		"q=" + strings.Repeat("%F0%9D%90%80", 26)}
	loi400 := []string{"", "q=a", "q=" + strings.Repeat("a", 51), "q=a&q=b", "x=1", "q=so;x", "q=", "q=ab&q=",
		"q=a%2Bb", "q=!", "q=a%00b", "q=%FFab", "q=%ZZab", "q=ab%EF%B8%8F", "q=die%CC%82%CC%A3n", "q=%E1%A0%8Eab",
		"q=%E2%80%8Bab", "q=%C4%91", "q=%F0%9D%90%80", "q=" + strings.Repeat("%F0%9D%90%80", 51),
		"q=" + strings.Repeat("a", 50) + "!", "q=ab&limit=5", "limit=5", "q%5B%5D=ab", "Q=ab"}
	tienTo := []string{}
	for _, p := range d.Search.Prefixes {
		tienTo = append(tienTo, "q="+p)
	}
	for _, tc := range []struct {
		kieu string
		muon []string
	}{
		{"co-kq", coKq}, {"rong", rong}, {"loi-400", loi400}, {"tien-to", tienTo},
		{"head", coKq[:5]}, {"gach-cuoi", coKq[:5]}, {"bearer-rac", coKq[:5]}, {"ff", []string{"q=so"}},
	} {
		for _, q := range tc.muon {
			if !dung[tc.kieu][q] {
				t.Errorf("kiểu %s không dùng query %q", tc.kieu, q)
			}
		}
		if len(dung[tc.kieu]) != len(tc.muon) {
			t.Errorf("kiểu %s dùng %d query khác nhau, muốn %d: %v", tc.kieu, len(dung[tc.kieu]), len(tc.muon), dung[tc.kieu])
		}
	}
}

// search-popular: 4 chu kỳ 10 slot (thường × 5, HEAD, "/" cuối, query lạ,
// Bearer rác, "%FF"); query lạ là bốn query đã probe; không đọc thân, không
// login; kịch bản tĩnh, không cần -data.
func TestKichBanPopular_PhuDuBienThe(t *testing.T) {
	sc, err := timKichBan("search-popular", nil)
	if err != nil {
		t.Fatal(err)
	}
	if sc.Name != "search-popular" || len(sc.Variants) != 40 || sc.docThan() || sc.docSanPham() {
		t.Fatalf("Name=%q, %d biến thể, docThan %v, docSanPham %v; muốn search-popular, 40, false, false", sc.Name,
			len(sc.Variants), sc.docThan(), sc.docSanPham())
	}
	queryLa := []string{}
	for i, v := range sc.Variants {
		k := chuKyPopular[i%10]
		if v.Name != k {
			t.Fatalf("%d: kiểu %q, muốn %q", i, v.Name, k)
		}
		muonMethod, muonPath, muonQuery := http.MethodGet, pathPopular, ""
		switch k {
		case "head":
			muonMethod = http.MethodHead
		case "gach-cuoi":
			muonPath = pathPopular + "/"
		case "ff":
			muonPath = pathPopular + "/%FF"
		case "query-la":
			muonQuery = v.Query
			queryLa = append(queryLa, v.Query)
		}
		if v.Method != muonMethod || v.Path != muonPath || v.Query != muonQuery || !queryASCII(v.Query) {
			t.Errorf("%d %s: %s %s?%s", i, k, v.Method, v.Path, v.Query)
		}
		if muon := map[bool]string{true: "Bearer rac"}[k == "bearer-rac"]; v.Header.Get("Authorization") != muon ||
			len(v.Header) > 1 || v.Auth {
			t.Errorf("%d %s: Header %v Auth %v", i, k, v.Header, v.Auth)
		}
		if muon := map[bool]string{true: "popular"}[k != "ff"]; tenBucket(v) != muon {
			t.Errorf("%d %s: tenBucket = %q, muốn %q", i, k, tenBucket(v), muon)
		}
	}
	muon := []string{"x=1", "q=ao&q=bo&a[b]=1;c=2", "limit=5&window=1d&foo=bar&__proto__=x&q=", "%FF=1&a[b]=c"}
	if !slices.Equal(queryLa, muon) {
		t.Errorf("query lạ = %q, muốn %q", queryLa, muon)
	}
	if n := strings.Count(strings.Join(chuKyPopular, " "), "thuong"); n != 5 {
		t.Errorf("chu kỳ có %d slot thuong, muốn 5", n)
	}
}

// search-suggest cần -data có search.prefixes; các kịch bản khác không đọc
// nhóm search.
func TestKichBanSuggest_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("search-suggest", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	ban := *d
	ban.Search = NhomSearch{}
	if _, err := timKichBan("search-suggest", &ban); err == nil || !strings.Contains(err.Error(), "rebuild-product-view.sh") ||
		!strings.Contains(err.Error(), "search.prefixes") {
		t.Errorf("search.prefixes rỗng: err = %v, muốn chỉ tới search.prefixes và rebuild-product-view.sh", err)
	}
	for _, ten := range []string{"shops-id", "products-detail", "products-reviews", "products-list", "search-popular"} {
		if _, err := timKichBan(ten, &ban); err != nil {
			t.Errorf("%s không cần nhóm search: %v", ten, err)
		}
	}
}

// Ba kịch bản search không vượt RateLimit lẫn TokenBucket, cả với tham số
// khắc nghiệt (1 IP, rps rất cao) lẫn tham số runbook; với tham số runbook
// (-ips 20; -rps 3 suggest, 2 popular và search) thì không request nào bị lùi.
func TestSchedule_KichBanSearch_KhongVuotNhip(t *testing.T) {
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		ten      string
		rpsSoTay int
	}{{"search-suggest", 3}, {"search-popular", 2}, {"search", 2}} {
		sc, err := timKichBan(tc.ten, d)
		if err != nil {
			t.Fatal(err)
		}
		for _, reqs := range [][]ScheduledRequest{Schedule(sc, 1000, 200, 1, nil), Schedule(sc, 300, tc.rpsSoTay, 20, nil)} {
			kiemKhongVuotNhip(t, reqs, nil)
			kiemKhongVuotTokenBucket(t, reqs)
		}
		for i, r := range Schedule(sc, 300, tc.rpsSoTay, 20, nil) {
			if want := time.Duration(float64(i) / float64(tc.rpsSoTay) * float64(time.Second)); r.At != want {
				t.Fatalf("%s request %d: At = %v, muốn đúng %v", tc.ten, i, r.At, want)
			}
		}
	}
}

// kieuSearch: 14 kiểu slot của search và số slot mỗi chu kỳ 20 (spec SP1 §13.B
// "trafficgen"; KS1d Hd §5).
var kieuSearch = map[string]int{
	"trang1": 2, "noi-relevance": 1, "noi-price-asc": 1, "noi-newest": 1, "noi-rating": 1, "noi-sold": 1,
	"sort": 2, "loc": 2, "bien-the": 3, "head": 1, "gach-cuoi": 1, "bearer-rac": 1, "loi-400": 2, "ff": 1,
}

// search: chu kỳ đầu phủ đủ 14 kiểu và mỗi chu kỳ đúng số slot của từng
// kiểu; mọi giá trị của spec (§13.B "trafficgen"), mọi từ của -data, mọi sort
// khác relevance và mọi lọc seed đều được dùng; năm chuỗi nối trang có query
// cố định (từ thứ i của -data), khác mọi biến thể khác và không tự mang
// cursor; method, path, header, DocThan đúng từng kiểu; không login; query
// toàn ASCII; mọi slot trừ "%FF" tiêu bucket search.
func TestKichBanSearch_PhuDuBienThe(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("search", d)
	if err != nil {
		t.Fatal(err)
	}
	// 6 từ / 2 slot trang1, 5 sort / 2, 10 lọc / 2, 16 biến thể / 3, 10 ca 400 / 2 ⇒ 6 chu kỳ.
	if sc.Name != "search" || len(sc.Variants) != 120 || sc.RPSToiDa != 0 || sc.ChiNang != nil {
		t.Fatalf("Name=%q, %d biến thể, RPSToiDa %d; muốn search, 120, 0", sc.Name, len(sc.Variants), sc.RPSToiDa)
	}
	kieu := func(v Variant) string { k, _, _ := strings.Cut(v.Name, ":"); return k }
	for c := 0; c < len(sc.Variants)/20; c++ {
		dem := map[string]int{}
		for _, v := range sc.Variants[20*c : 20*c+20] {
			dem[kieu(v)]++
		}
		for k, so := range kieuSearch {
			if dem[k] != so {
				t.Errorf("chu kỳ %d: kiểu %q %d slot, muốn %d", c, k, dem[k], so)
			}
		}
		if len(dem) != len(kieuSearch) {
			t.Errorf("chu kỳ %d có kiểu lạ: %v", c, dem)
		}
	}

	tu := d.Search.Words
	cat, shop := d.Seed.Search.Categories[0], d.Seed.Search.Shops[0]
	moiTu := []string{}
	for _, w := range tu {
		moiTu = append(moiTu, "q="+w)
	}
	muon := map[string][]string{
		"trang1": moiTu, "head": moiTu, "gach-cuoi": moiTu, "bearer-rac": moiTu, "ff": {"q=soap"},
		"noi-relevance": {"q=" + tu[0] + "&limit=7"},
		"noi-price-asc": {"q=" + tu[1] + "&sort=price_asc&limit=9"},
		"noi-newest":    {"q=" + tu[2] + "&sort=newest&limit=11"},
		"noi-rating":    {"q=" + tu[3] + "&sort=rating&limit=13"},
		"noi-sold":      {"q=" + tu[4] + "&sort=sold&limit=5"},
		"loc": {"q=seed&category=" + cat, "q=seed&shopId=" + shop, "q=soap&minPrice=100000&maxPrice=500000",
			"q=seed&shopId=" + shop + "&rating=4", "q=seed&minPrice=", "q=seed&maxPrice=120000", "q=seed&minPrice=1e3",
			"q=seed&maxPrice=0x10", "q=seed&minPrice=%205", "q=seed&isFlashSale=0"},
		"bien-the": {"q=brnze&limit=2", "q=soap&isFlashSale=false", "q=soap&isFlashSale=", "q=seed",
			"q=s%E1%BA%A3n+ph%E1%BA%A9m", "q=seed&cursor=rac", "q=zzzzqqq", "q=table&limit=100", "q=1b",
			"q=Seed+1b&limit=5", "q=%E3%80%80", "q=%20%20soap%20%20", "q=soap&limit=2&cursor=eyJhIjoxfQ",
			"__proto__=x&q=soap", "q=soap&limit=1e2", "q=%C4%91%E1%BB%A7+bi%E1%BA%BFn+th%E1%BB%83"},
		"loi-400": {"", "q=soap&q=table", "q=soap&x=1", "q=soap&limit=abc", "q=soap&sort=x", "q[a]=soap",
			"q=soap&minPrice=Infinity", "q=soap&rating=", "q=sa%CC%89n", "q=soap&limit=0"},
	}
	dung := map[string]map[string]bool{}
	tuSort, sortDung := map[string]bool{}, map[string]bool{}
	khoaNoi := map[string]string{}
	for i, v := range sc.Variants {
		k := kieu(v)
		if k == "sort" {
			q := tachQuery(t, v.Query)
			tuSort["q="+q["q"]] = true
			sortDung[q["sort"]] = true
			if len(q) != 2 || v.Name != "sort:"+q["sort"] {
				t.Errorf("%d %s: query %q", i, v.Name, v.Query)
			}
		} else {
			if dung[k] == nil {
				dung[k] = map[string]bool{}
			}
			dung[k][v.Query] = true
		}
		muonMethod, muonPath, muonDoc := http.MethodGet, pathSearch, true
		switch k {
		case "head":
			muonMethod, muonDoc = http.MethodHead, false
		case "gach-cuoi":
			muonPath = pathSearch + "/"
		case "ff":
			muonPath, muonDoc = pathSearch+"/%FF", false
		}
		laNoi := strings.HasPrefix(k, "noi-")
		if v.Method != muonMethod || v.Path != muonPath || v.docThan() != muonDoc || v.NoiTrang != laNoi {
			t.Errorf("%d %s: %s %s docThan=%v NoiTrang=%v", i, v.Name, v.Method, v.Path, v.docThan(), v.NoiTrang)
		}
		if laNoi {
			if c, co := khoaNoi[k]; co && c != v.Query {
				t.Errorf("%s đổi query giữa các chu kỳ: %q và %q", k, c, v.Query)
			}
			khoaNoi[k] = v.Query
			if strings.Contains(v.Query, "cursor=") {
				t.Errorf("%d %s: biến thể nối trang tự mang cursor: %q", i, v.Name, v.Query)
			}
		}
		if muon := map[bool]string{true: "Bearer rac"}[k == "bearer-rac"]; v.Header.Get("Authorization") != muon ||
			len(v.Header) > 1 {
			t.Errorf("%d %s: Header %v", i, v.Name, v.Header)
		}
		if v.Auth || v.AuthDuoi != "" || v.DocSanPham {
			t.Errorf("%d %s: Auth=%v DocSanPham=%v, route công khai chỉ đọc items", i, v.Name, v.Auth, v.DocSanPham)
		}
		if !queryASCII(v.Query) {
			t.Errorf("%d %s: query %q có byte ngoài ASCII in được", i, v.Name, v.Query)
		}
		if muon := map[bool]string{true: "search"}[k != "ff"]; tenBucket(v) != muon {
			t.Errorf("%d %s: tenBucket = %q, muốn %q", i, v.Name, tenBucket(v), muon)
		}
	}
	for k, ds := range muon {
		for _, q := range ds {
			if !dung[k][q] {
				t.Errorf("kiểu %s không dùng query %q", k, q)
			}
		}
		if len(dung[k]) != len(ds) {
			t.Errorf("kiểu %s dùng %d query khác nhau, muốn %d: %v", k, len(dung[k]), len(ds), dung[k])
		}
	}
	if len(tuSort) != len(tu) || len(sortDung) != 5 || sortDung["relevance"] {
		t.Errorf("slot sort dùng %d từ (muốn %d) và sort %v (muốn năm sort khác relevance)", len(tuSort), len(tu), sortDung)
	}
	// Khoá nối trang (path + query gốc) không trùng biến thể nào khác.
	for k, q := range khoaNoi {
		for _, v := range sc.Variants {
			if v.Query == q && kieu(v) != k {
				t.Errorf("khoá nối trang %s trùng query của %s: %q", k, v.Name, q)
			}
		}
	}
}

// soJS: Number(v) của JS cho các dạng mà kịch bản gửi (sau percent-decode):
// chuỗi trắng là 0, "0x…" là hex, "Infinity" là +Inf, còn lại như
// strconv.ParseFloat (1e3, 1e2); không đọc được là NaN.
func soJS(v string) float64 {
	s := strings.TrimSpace(v)
	switch {
	case s == "":
		return 0
	case s == "Infinity" || s == "+Infinity":
		return math.Inf(1)
	case strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X"):
		n, err := strconv.ParseUint(s[2:], 16, 64)
		if err != nil {
			return math.NaN()
		}
		return float64(n)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

// giaiCursorNode: Buffer.from(c, "base64url") của Node cho cursor chỉ gồm ký
// tự base64url, không "=": nhóm 4 ký tự thành 3 byte, đuôi dư một ký tự (6
// bit) bị bỏ. Cursor có ký tự khác thì không tự giải chắc chắn như Node: lỗi
// của test.
func giaiCursorNode(t *testing.T, c string) []byte {
	t.Helper()
	for _, r := range c {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", r) {
			t.Fatalf("cursor %q có ký tự ngoài bảng base64url", c)
		}
	}
	if len(c)%4 == 1 {
		c = c[:len(c)-1]
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		t.Fatalf("giải cursor %q: %v", c, err)
	}
	return b
}

// search không bao giờ sinh input làm ES lỗi (S36, S48; NB-010). Kiểm độc lập
// với kịch bản, trên mọi biến thể: limit (nếu là số hữu hạn) ≤ 10000;
// minPrice, maxPrice (nếu hữu hạn) < 2^63; mọi cursor tự dựng giải (base64url
// như Node) ra byte không mở đầu bằng "[" sau khoảng trắng JSON — JSON.parse
// không thể ra mảng, nên NestJS không gửi search_after —, và dài ≤ 500; biến
// thể nối trang không tự mang cursor. Hai cursor của kịch bản giải ra đúng
// byte Node cho (rac ⇒ AD A7, không phải JSON; eyJhIjoxfQ ⇒ {"a":1}).
func TestKichBanSearch_KhongSinhInputLamESLoi(t *testing.T) {
	sc, err := timKichBan("search", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	cursors := map[string]string{}
	for i, v := range sc.Variants {
		if v.Query == "" {
			continue
		}
		for _, doan := range strings.Split(v.Query, "&") {
			k, raw, _ := strings.Cut(doan, "=")
			val, err := url.QueryUnescape(raw)
			if err != nil {
				t.Fatalf("%d %s: giải %q: %v", i, v.Name, doan, err)
			}
			x := soJS(val)
			huuHan := !math.IsNaN(x) && !math.IsInf(x, 0)
			switch k {
			case "limit":
				if huuHan && x > 10000 {
					t.Errorf("%d %s: limit %v > 10000 làm ES trả 400", i, v.Name, x)
				}
			case "minPrice", "maxPrice":
				if huuHan && x >= math.Pow(2, 63) {
					t.Errorf("%d %s: %s %v ≥ 2^63 làm ES trả 400", i, v.Name, k, x)
				}
			case "cursor":
				if v.NoiTrang {
					t.Errorf("%d %s: biến thể nối trang tự mang cursor %q", i, v.Name, val)
				}
				b := giaiCursorNode(t, val)
				if len(val) > 500 || bytes.HasPrefix(bytes.TrimLeft(b, " \t\n\r"), []byte("[")) {
					t.Errorf("%d %s: cursor %q giải ra %q: có thể thành search_after", i, v.Name, val, b)
				}
				cursors[val] = string(b)
			}
		}
	}
	muon := map[string]string{"rac": "\xad\xa7", "eyJhIjoxfQ": `{"a":1}`}
	if len(cursors) != len(muon) {
		t.Errorf("kịch bản dùng cursor %q, muốn đúng %d cursor", cursors, len(muon))
	}
	for c, b := range muon {
		if cursors[c] != b {
			t.Errorf("cursor %q giải ra %q, muốn %q", c, cursors[c], b)
		}
	}
}

// search cần -data có search.words và seed.search; các kịch bản khác không đọc
// hai nhóm đó.
func TestKichBanSearch_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("search", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	khongTu, khongCat, khongShop := *d, *d, *d
	khongTu.Search.Words = nil
	khongCat.Seed.Search.Categories = nil
	khongShop.Seed.Search.Shops = nil
	for _, tc := range []struct {
		ten string
		d   *DuLieu
		loi []string
	}{
		{"search.words rỗng", &khongTu, []string{"search.words", "rebuild-product-view.sh"}},
		{"seed.search.categories rỗng", &khongCat, []string{"seed.search", "seed-sp1b.sql"}},
		{"seed.search.shops rỗng", &khongShop, []string{"seed.search", "seed-sp1b.sql"}},
	} {
		_, err := timKichBan("search", tc.d)
		for _, loi := range tc.loi {
			if err == nil || !strings.Contains(err.Error(), loi) {
				t.Errorf("%s: err = %v, muốn chứa %q", tc.ten, err, loi)
			}
		}
		for _, ten := range []string{"shops-id", "products-detail", "products-reviews", "products-list", "search-suggest",
			"search-popular"} {
			if _, err := timKichBan(ten, tc.d); err != nil {
				t.Errorf("%s: %s không cần nhóm của search: %v", tc.ten, ten, err)
			}
		}
	}
}
