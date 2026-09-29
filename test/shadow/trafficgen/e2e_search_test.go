package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Thông điệp 400 của DTO suggest (spec SP1 §13.A), nguyên văn msg[0].
const (
	msgMatches = `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression`
	msgMin     = "q must be longer than or equal to 2 characters"
	msgMax     = "q must be shorter than or equal to 50 characters"
)

// kqNest: kết quả NestJS cho một query của GET /api/v1/search/suggest.
// coSanPham: 200 với data.products khác rỗng.
type kqNest struct {
	status    int
	coSanPham bool
	msg       string
}

// ketQuaSuggestNest: kết quả của NestJS cho từng query mà search-suggest gửi
// với testdata/du-lieu.json, chép từ app NestJS offline ngày 2026-09-29
// (SearchController, ValidationPipe, SearchSuggestService, TokenBucketGuard
// thật của dist; ES dev chỉ đọc; search_log rỗng nên suggestions luôn []).
// Query nào kịch bản gửi mà không có ở đây là lỗi của test.
var ketQuaSuggestNest = map[string]kqNest{
	// có sản phẩm
	"q=so":                           {200, true, ""},
	"q=el":                           {200, true, ""},
	"q=se":                           {200, true, ""},
	"q=bronze":                       {200, true, ""},
	"q=soft+bronze":                  {200, true, ""},
	"q=Bronze":                       {200, true, ""},
	"q=s%E1%BA%A3n":                  {200, true, ""},
	"q=%C4%91%E1%BB%A7+bi%E1%BA%BFn": {200, true, ""},
	"prototype=1&q=so":               {200, true, ""},
	"&q=el&":                         {200, true, ""},
	// tiền tố của testdata/du-lieu.json
	"q=awe":  {200, true, ""},
	"q=un":   {200, true, ""},
	"q=orie": {200, true, ""},
	"q=rec":  {200, true, ""},
	"q=ge":   {200, true, ""},
	"q=elec": {200, true, ""},
	// 200, products rỗng
	"q=zzqxv":                    {200, false, ""},
	"q=%20%20":                   {200, false, ""},
	"q=a%C2%A0b":                 {200, false, ""},
	"q=%CE%A3%CE%91%CE%A3":       {200, false, ""},
	"q=a%F0%90%B5%90":            {200, false, ""},
	"q=%F0%B2%8E%B0%F0%B2%8E%B1": {200, false, ""},
	"q=%E2%80%A8ab":              {200, false, ""},
	"q=%E3%80%80ab":              {200, false, ""},
	"q=%EF%BB%BFab":              {200, false, ""},
	"q=%0Bab":                    {200, false, ""},
	"q=%09%0A":                   {200, false, ""},
	"q=" + strings.Repeat("%F0%9D%90%80", 26): {200, false, ""},
	// 400
	"":                             {400, false, msgMatches},
	"q=a":                          {400, false, msgMin},
	"q=" + strings.Repeat("a", 51): {400, false, msgMax},
	"q=a&q=b":                      {400, false, msgMatches},
	"x=1":                          {400, false, "property x should not exist"},
	"q=so;x":                       {400, false, msgMatches},
	"q=":                           {400, false, msgMatches},
	"q=ab&q=":                      {400, false, msgMatches},
	"q=a%2Bb":                      {400, false, msgMatches},
	"q=!":                          {400, false, msgMatches},
	"q=a%00b":                      {400, false, msgMatches},
	"q=%FFab":                      {400, false, msgMatches},
	"q=%ZZab":                      {400, false, msgMatches},
	"q=ab%EF%B8%8F":                {400, false, msgMatches},
	"q=die%CC%82%CC%A3n":           {400, false, msgMatches},
	"q=%E1%A0%8Eab":                {400, false, msgMatches},
	"q=%E2%80%8Bab":                {400, false, msgMatches},
	"q=%C4%91":                     {400, false, msgMin},
	"q=%F0%9D%90%80":               {400, false, msgMin},
	"q=" + strings.Repeat("%F0%9D%90%80", 51): {400, false, msgMax},
	"q=" + strings.Repeat("a", 50) + "!":      {400, false, msgMatches},
	"q=ab&limit=5":                            {400, false, "property limit should not exist"},
	"limit=5":                                 {400, false, "property limit should not exist"},
	"q%5B%5D=ab":                              {400, false, "property q[] should not exist"},
	"Q=ab":                                    {400, false, "property Q should not exist"},
}

// nestSearchGia: NestJS giả cho hai route search 1d.1 (spec SP1 §13.A,
// §13.A2), theo đúng thứ tự của Nest: decode segment ("%FF" ⇒ 400, trước mọi
// guard, không tiêu token) → khớp route (không phân biệt hoa thường, một "/"
// cuối; không khớp ⇒ 404) → TokenBucket (bản chép Lua, đồng hồ thật, bucket
// theo (tên, XFF)) → handler: popular luôn {"items":[]}, suggest tra
// ketQuaSuggestNest.
type nestSearchGia struct {
	mu        sync.Mutex
	tb        map[[2]string]*hashTB
	tieu      map[string]int // tên bucket ⇒ số request đã tiêu token
	so429     int
	queryLa   []string       // query suggest không có trong ketQuaSuggestNest
	yeuCau    map[string]int // "<method> <RequestURI>" ⇒ số lần
	xff       map[string]bool
	bearer    int // request mang Authorization: Bearer rac
	coSanPham int // GET 200 có data.products khác rỗng
}

func moNestSearch(t *testing.T) (*nestSearchGia, *httptest.Server) {
	t.Helper()
	n := &nestSearchGia{tb: map[[2]string]*hashTB{}, tieu: map[string]int{}, yeuCau: map[string]int{}, xff: map[string]bool{}}
	srv := httptest.NewServer(n)
	t.Cleanup(srv.Close)
	return n, srv
}

func (n *nestSearchGia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.yeuCau[r.Method+" "+r.RequestURI]++
	n.xff[r.Header.Get("X-Forwarded-For")] = true
	if r.Header.Get("Authorization") == "Bearer rac" {
		n.bearer++
	}
	path := r.URL.EscapedPath()
	if strings.Contains(path, "%FF") {
		vietLoi(w, http.StatusBadRequest, "Failed to decode param '%FF'")
		return
	}
	ten := bucketTheoSpec(path)
	if ten == "" {
		vietLoi(w, http.StatusNotFound, "Cannot GET "+path)
		return
	}
	k := [2]string{ten, r.Header.Get("X-Forwarded-For")}
	if n.tb[k] == nil {
		n.tb[k] = &hashTB{}
	}
	n.tieu[ten]++
	ts := thamSoSpec[ten]
	if allowed, _, resetMs, _ := luaTokenBucket(n.tb[k], ts[0], ts[1], 1, float64(time.Now().UnixMilli())); allowed != 1 {
		n.so429++
		vietLoi(w, http.StatusTooManyRequests, thongDiep429(ten, resetMs))
		return
	}
	switch ten {
	case "popular":
		vietEnvelope(w, http.StatusOK, `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}`)
	case "suggest":
		kq, co := ketQuaSuggestNest[r.URL.RawQuery]
		switch {
		case !co:
			n.queryLa = append(n.queryLa, r.URL.RawQuery)
			vietLoi(w, http.StatusInternalServerError, "query lạ")
		case kq.status != http.StatusOK:
			vietLoi(w, kq.status, kq.msg)
		default:
			products := "[]"
			if kq.coSanPham {
				products = `[{"productId":"p","name":"n","slug":"s","thumbnailUrl":"","minPrice":1}]`
				if r.Method == http.MethodGet {
					n.coSanPham++
				}
			}
			vietEnvelope(w, http.StatusOK, `{"success":true,"data":{"products":`+products+
				`,"suggestions":[]},"msg":"Thao tác thành công"}`)
		}
	default:
		vietLoi(w, http.StatusNotFound, "Cannot GET "+path)
	}
}

// dongLich: multiset request-line của n request đầu của kịch bản (request i là
// biến thể i % len).
func dongLich(sc Scenario, n int) map[string]int {
	out := map[string]int{}
	for i := range n {
		v := sc.Variants[i%len(sc.Variants)]
		dong := v.Method + " " + v.Path
		if v.Query != "" {
			dong += "?" + v.Query
		}
		out[dong]++
	}
	return out
}

// search-suggest bắn thật qua NestJS giả, -rps rất cao, 7 người dùng ảo trên
// 100 biến thể (5 chu kỳ). Mỗi chu kỳ 13 slot 200 (65 %), 9 slot có products
// khác rỗng (45 %), 7 slot 400 — theo kết quả NestJS thật của từng query.
// Kiểm: status; dòng "có products" khớp số server tự đếm và không có dòng
// items; mọi request-line đúng lịch (query giữ nguyên byte percent-encode);
// không query lạ; mọi request trừ "%FF" tiêu bucket suggest và không bucket
// nào bị từ chối; đúng 7 XFF; Bearer rác đúng 5 lần.
func TestRun_SearchSuggest_QuaNestGia(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("search-suggest", d)
	if err != nil {
		t.Fatal(err)
	}
	nest, srv := moNestSearch(t)
	const n, ips = 100, 7
	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "search-suggest", N: n, RPS: 100000, IPs: ips,
		Data: d, MinCoProducts: 45, Client: srv.Client(), Out: &out})
	nest.mu.Lock()
	defer nest.mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 65 || counts[400] != 35 || len(counts) != 2 {
		t.Errorf("counts = %v, muốn 200:65 400:35", counts)
	}
	if nest.coSanPham != 45 || !strings.Contains(out.String(), "trafficgen: có products 45\n") ||
		strings.Contains(out.String(), "có items") {
		t.Errorf("server đếm %d response có products; out:\n%s", nest.coSanPham, out.String())
	}
	if m := mauDongTre.FindStringSubmatch(out.String()); m == nil || m[4] != "65" {
		t.Errorf("out thiếu dòng độ trễ của 65 response 2xx:\n%s", out.String())
	}
	if !maps.Equal(nest.yeuCau, dongLich(sc, n)) {
		t.Errorf("request-line server nhận khác lịch:\nnhận %v\nmuốn %v", nest.yeuCau, dongLich(sc, n))
	}
	if len(nest.queryLa) != 0 {
		t.Errorf("kịch bản gửi query không có trong kết quả NestJS: %q", nest.queryLa)
	}
	if nest.tieu["suggest"] != 95 || len(nest.tieu) != 1 || nest.so429 != 0 {
		t.Errorf("tiêu token %v, 429 %d; muốn suggest:95 (trừ 5 %%FF), 0", nest.tieu, nest.so429)
	}
	if len(nest.xff) != ips || nest.bearer != 5 {
		t.Errorf("%d XFF, %d Bearer rác; muốn %d, 5", len(nest.xff), nest.bearer, ips)
	}
}

// search-popular bắn thật qua NestJS giả: 40 request (4 chu kỳ) ⇒ 36 × 200, 4
// × 400 (%FF). Không đọc thân nên không có dòng items hay products; mọi
// request-line đúng lịch, kể cả query lạ có "[", "]", ";", "%FF"; 36 request
// tiêu bucket popular, không bị từ chối.
func TestRun_SearchPopular_QuaNestGia(t *testing.T) {
	sc, err := timKichBan("search-popular", nil)
	if err != nil {
		t.Fatal(err)
	}
	nest, srv := moNestSearch(t)
	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "search-popular", N: 40, RPS: 100000, IPs: 7,
		Client: srv.Client(), Out: &out})
	nest.mu.Lock()
	defer nest.mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 36 || counts[400] != 4 || len(counts) != 2 {
		t.Errorf("counts = %v, muốn 200:36 400:4", counts)
	}
	if strings.Contains(out.String(), "có items") || strings.Contains(out.String(), "có products") {
		t.Errorf("kịch bản không đọc thân mà in dòng đếm:\n%s", out.String())
	}
	if !maps.Equal(nest.yeuCau, dongLich(sc, 40)) {
		t.Errorf("request-line server nhận khác lịch:\nnhận %v\nmuốn %v", nest.yeuCau, dongLich(sc, 40))
	}
	if nest.tieu["popular"] != 36 || len(nest.tieu) != 1 || nest.so429 != 0 || nest.bearer != 4 {
		t.Errorf("tiêu token %v, 429 %d, Bearer rác %d; muốn popular:36, 0, 4", nest.tieu, nest.so429, nest.bearer)
	}
}

// Thiếu -min-co-products thì Run in đủ tổng kết rồi trả lỗi nêu ngưỡng (exit
// 1), như ngưỡng của route danh sách.
func TestRun_SearchSuggest_DuoiNguong_Exit1(t *testing.T) {
	d := docDuLieuMau(t)
	_, srv := moNestSearch(t)
	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "search-suggest", N: 100, RPS: 100000, IPs: 7,
		Data: d, MinCoProducts: 46, Client: srv.Client(), Out: &out})
	if err == nil || !strings.Contains(err.Error(), "có products 45 < -min-co-products 46") || maThoat(err) != 1 {
		t.Fatalf("err = %v (exit %d), muốn \"có products 45 < -min-co-products 46\", exit 1", err, maThoat(err))
	}
	if !strings.Contains(out.String(), "trafficgen: có products 45\n") {
		t.Errorf("out thiếu dòng có products:\n%s", out.String())
	}
}

// Lỗi cấu hình (exit 2, không gửi request nào): -min-co-products âm, hay
// dùng với kịch bản không đếm products; -min-co-items với search-suggest
// (không đọc items); search-suggest với -data thiếu search.prefixes.
func TestRun_SearchSuggest_CauHinhSai(t *testing.T) {
	d := docDuLieuMau(t)
	khongPrefix := *d
	khongPrefix.Search = NhomSearch{}
	nest, srv := moNestSearch(t)
	for _, tc := range []struct {
		ten   string
		p     ThamSo
		loi   string
		exit2 bool
	}{
		{"-min-co-products âm", ThamSo{Route: "search-suggest", Data: d, MinCoProducts: -1}, "-min-co-products -1", true},
		{"-min-co-products với popular", ThamSo{Route: "search-popular", MinCoProducts: 100}, "không đếm data.products", true},
		{"-min-co-products với categories-tree", ThamSo{Route: "categories-tree", MinCoProducts: 1}, "không đếm data.products", true},
		{"-min-co-items với suggest", ThamSo{Route: "search-suggest", Data: d, MinCoItems: 100}, "không đọc thân response", true},
		{"thiếu search.prefixes", ThamSo{Route: "search-suggest", Data: &khongPrefix}, "search.prefixes", false},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			p := tc.p
			p.Proxy, p.N, p.RPS, p.IPs, p.Client = srv.URL, 20, 1000, 2, srv.Client()
			var out strings.Builder
			p.Out = &out
			_, err := Run(context.Background(), p)
			if err == nil || !strings.Contains(err.Error(), tc.loi) || errors.Is(err, errCauHinh) != tc.exit2 {
				t.Errorf("err = %v, muốn chứa %q (errCauHinh %v)", err, tc.loi, tc.exit2)
			}
		})
	}
	nest.mu.Lock()
	defer nest.mu.Unlock()
	if len(nest.yeuCau) != 0 {
		t.Errorf("đã gửi %d request dù cấu hình sai", len(nest.yeuCau))
	}
}

// ketQuaSuggestNest phủ đúng mọi query của kịch bản với testdata, không thừa:
// bảng kết quả NestJS và kịch bản không lệch nhau âm thầm.
func TestKetQuaSuggestNest_KhopKichBan(t *testing.T) {
	sc, err := timKichBan("search-suggest", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	gui := map[string]bool{}
	for _, v := range sc.Variants {
		if v.Name != "ff" {
			gui[v.Query] = true
		}
	}
	for q := range ketQuaSuggestNest {
		if !gui[q] {
			t.Errorf("ketQuaSuggestNest thừa query %q", q)
		}
	}
	if len(gui) != len(ketQuaSuggestNest) {
		t.Errorf("kịch bản gửi %d query khác nhau, bảng có %d", len(gui), len(ketQuaSuggestNest))
	}
	// Tỉ lệ mỗi chu kỳ theo kết quả NestJS: 13 slot 2xx, 9 slot có products.
	for c := 0; c < len(sc.Variants)/20; c++ {
		n2xx, nSP := 0, 0
		for _, v := range sc.Variants[20*c : 20*c+20] {
			kq := ketQuaSuggestNest[v.Query]
			if v.Name == "ff" {
				kq = kqNest{status: 400}
			}
			if kq.status == 200 {
				n2xx++
				if kq.coSanPham && v.DocSanPham {
					nSP++
				}
			}
		}
		if n2xx != 13 || nSP != 9 {
			t.Errorf("chu kỳ %d: %d slot 2xx, %d slot có products; muốn 13 và 9", c, n2xx, nSP)
		}
	}
}
