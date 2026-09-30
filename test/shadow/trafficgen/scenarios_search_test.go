package main

import (
	"net/http"
	"slices"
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

// Hai kịch bản search không vượt RateLimit lẫn TokenBucket, cả với tham số
// khắc nghiệt (1 IP, rps rất cao) lẫn tham số runbook; với tham số runbook
// (-ips 20; -rps 3 suggest, 2 popular) thì không request nào bị lùi.
func TestSchedule_KichBanSearch_KhongVuotNhip(t *testing.T) {
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		ten      string
		rpsSoTay int
	}{{"search-suggest", 3}, {"search-popular", 2}} {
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
