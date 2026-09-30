package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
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

// nestSearchGia: NestJS giả cho ba route search (spec SP1 §13.A, §13.A2,
// §13.B), theo đúng thứ tự của Nest: decode segment ("%FF" ⇒ 400, trước mọi
// guard, không tiêu token) → khớp route (không phân biệt hoa thường, một "/"
// cuối; không khớp ⇒ 404) → TokenBucket (bản chép Lua, đồng hồ thật, bucket
// theo (tên, XFF)) → handler: popular luôn {"items":[]}, suggest tra
// ketQuaSuggestNest, search tra bang hoặc chuyển chuỗi nối trang cho trang.
type nestSearchGia struct {
	mu        sync.Mutex
	tb        map[[2]string]*hashTB
	tieu      map[string]int // tên bucket ⇒ số request đã tiêu token
	so429     int
	queryLa   []string       // query suggest/search không có trong bảng kết quả
	yeuCau    map[string]int // "<method> <RequestURI>" ⇒ số lần
	xff       map[string]bool
	bearer    int // request mang Authorization: Bearer rac
	coSanPham int // GET 200 có data.products khác rỗng
	// Route search (moNestTimKiem): bang tra kết quả theo query thô; query gốc
	// (bỏ cursor) nằm trong queryNoi là một chuỗi nối trang, do trang trả lời
	// NGOÀI khoá mu để các request cùng khoá chồng lên nhau như server thật.
	bang     map[string]kqSearch
	queryNoi map[string]bool
	trang    *nestTrangGia
	coItems  int // GET 200 không nối trang có data.items khác rỗng
}

func moNestSearch(t *testing.T) (*nestSearchGia, *httptest.Server) {
	t.Helper()
	n := &nestSearchGia{tb: map[[2]string]*hashTB{}, tieu: map[string]int{}, yeuCau: map[string]int{}, xff: map[string]bool{}}
	srv := httptest.NewServer(n)
	t.Cleanup(srv.Close)
	return n, srv
}

func (n *nestSearchGia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h := n.xuLy(w, r); h != nil {
		h.ServeHTTP(w, r)
	}
}

// xuLy trả lời request dưới khoá mu, trừ trang nối của route search: khi đó
// nó trả n.trang để ServeHTTP gọi ngoài khoá.
func (n *nestSearchGia) xuLy(w http.ResponseWriter, r *http.Request) http.Handler {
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
		return nil
	}
	ten := bucketTheoSpec(path)
	if ten == "" {
		vietLoi(w, http.StatusNotFound, "Cannot GET "+path)
		return nil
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
		return nil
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
	case "search":
		return n.search(w, r)
	default:
		vietLoi(w, http.StatusNotFound, "Cannot GET "+path)
	}
	return nil
}

// search: GET /api/v1/search. Query gốc (bỏ cursor) của một chuỗi nối trang ⇒
// trả n.trang để trả lời ngoài khoá; còn lại tra bang theo query thô: query
// không có trong bảng là lỗi của test (queryLa, 500). HEAD 200 thân rỗng.
func (n *nestSearchGia) search(w http.ResponseWriter, r *http.Request) http.Handler {
	if goc, _, _ := tachCursor(r.URL.RawQuery); n.queryNoi[goc] {
		return n.trang
	}
	kq, co := n.bang[r.URL.RawQuery]
	switch {
	case !co:
		n.queryLa = append(n.queryLa, r.URL.RawQuery)
		vietLoi(w, http.StatusInternalServerError, "query lạ")
	case kq.status != http.StatusOK:
		vietLoi(w, kq.status, kq.msg)
	case r.Method == http.MethodHead:
		w.WriteHeader(http.StatusOK)
	default:
		items := make([]string, kq.soItem)
		for i := range items {
			items[i] = fmt.Sprintf(`{"productId":"p-%d"}`, i)
		}
		if kq.soItem > 0 {
			n.coItems++
		}
		vietEnvelope(w, http.StatusOK, `{"success":true,"data":{"items":[`+strings.Join(items, ",")+
			`],"nextCursor":null},"msg":"Thao tác thành công"}`)
	}
	return nil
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

// kqSearch: kết quả NestJS cho một query KHÔNG nối trang của GET
// /api/v1/search: status, số phần tử của data.items (trafficgen chỉ cần rỗng
// hay không) và msg[0] của 400.
type kqSearch struct {
	status int
	soItem int
	msg    string
}

// msgQuerySearch: msg[0] của Matches trên q của DTO search (spec SP1 §13.B).
const msgQuerySearch = "Query contains unsupported characters"

// ketQuaSearchCoDinh: kết quả NestJS trên dev (ES chỉ đọc, index reindex
// 2026-09-29) của các query KHÔNG phụ thuộc -data mà kịch bản search gửi.
// Nguồn: KS1d mảng Sr §9 (48 query HTTP thật, trùng byte app offline) và bằng
// chứng out/Q*.json của mảng Hd; ép kiểu và msg[0] theo ma trận DTO 70 ca
// (vmatrix, ValidationPipe thật); dòng ghi "suy" là cùng tập khớp với một
// query đã đo, chỉ khác bộ lọc, tính theo dữ liệu seed (spec §13.1: sáu dòng
// seed hiện ở shop …0104, ES ghi 0 cho giá NULL của …0204, …0207).
var ketQuaSearchCoDinh = map[string]kqSearch{
	// loc (không phụ thuộc -data)
	"q=soap&minPrice=100000&maxPrice=500000": {200, 24, ""}, // Sr §9 Q21
	"q=seed&minPrice=":                       {200, 6, ""},  // "" ⇒ 0: như q=seed&minPrice=0 (Sr §9 Q40)
	"q=seed&maxPrice=120000":                 {200, 5, ""},  // Sr §9 Q41
	"q=seed&minPrice=1e3":                    {200, 4, ""},  // suy: …0203, …0205, …0206, …0209
	"q=seed&maxPrice=0x10":                   {200, 2, ""},  // suy: …0204, …0207 (giá NULL ⇒ 0)
	"q=seed&minPrice=%205":                   {200, 4, ""},  // suy: như minPrice=1e3
	"q=seed&isFlashSale=0":                   {200, 0, ""},  // Boolean("0") = true: như isFlashSale=false (Hd Q28)
	// bien-the
	"q=brnze&limit=2":                  {200, 2, ""},   // suy: fuzzy AUTO (5 ký tự ⇒ 1 lỗi) khớp bronze
	"q=soap&isFlashSale=false":         {200, 0, ""},   // Sr §9 Q25
	"q=soap&isFlashSale=":              {200, 24, ""},  // Sr §9 Q26
	"q=seed":                           {200, 6, ""},   // Hd Q27 (cursor rác ⇒ trang 1)
	"q=s%E1%BA%A3n+ph%E1%BA%A9m":       {200, 24, ""},  // Sr §9 Q08
	"q=seed&cursor=rac":                {200, 6, ""},   // Hd Q27
	"q=zzzzqqq":                        {200, 0, ""},   // Sr §9 Q29
	"q=table&limit=100":                {200, 100, ""}, // Sr §9 Q42
	"q=1b":                             {200, 5, ""},   // Sr §9 Q35
	"q=Seed+1b&limit=5":                {200, 5, ""},   // Sr §4: trang vừa đủ, total 5
	"q=%E3%80%80":                      {200, 0, ""},   // Sr §2, §4: 200, facet rỗng
	"q=%20%20soap%20%20":               {200, 24, ""},  // Sr §9 Q37
	"q=soap&limit=2&cursor=eyJhIjoxfQ": {200, 2, ""},   // Sr §9 Q39
	"__proto__=x&q=soap":               {200, 24, ""},  // vmatrix: __proto__ bị bỏ ⇒ như q=soap (Q01)
	"q=soap&limit=1e2":                 {200, 100, ""}, // vmatrix: limit 100
	"q=%C4%91%E1%BB%A7+bi%E1%BA%BFn+th%E1%BB%83": {200, 1, ""}, // Sr §9 Q10
	// loi-400
	"":                         {400, 0, msgQuerySearch},
	"q=soap&q=table":           {400, 0, msgQuerySearch},
	"q=soap&x=1":               {400, 0, "property x should not exist"},
	"q=soap&limit=abc":         {400, 0, "limit must not be less than 1"},
	"q=soap&sort=x":            {400, 0, "sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating"},
	"q[a]=soap":                {400, 0, "property q[a] should not exist"},
	"q=soap&minPrice=Infinity": {400, 0, "minPrice must be an integer number"},
	"q=soap&rating=":           {400, 0, "rating must not be less than 1"},
	"q=sa%CC%89n":              {400, 0, msgQuerySearch},
	"q=soap&limit=0":           {400, 0, "limit must not be less than 1"},
}

// bangKetQuaSearch: bảng kết quả NestJS đủ cho kịch bản search dựng từ d:
// ketQuaSearchCoDinh, cộng query theo -data — q là một từ của search.words,
// relevance hay kèm một sort khác (24 item: mỗi từ là đầu tên của hàng nghìn
// sản phẩm hiện), và ba lọc seed của seed.search.
func bangKetQuaSearch(d *DuLieu) map[string]kqSearch {
	m := maps.Clone(ketQuaSearchCoDinh)
	for _, w := range d.Search.Words {
		m["q="+w] = kqSearch{200, 24, ""}
		for _, s := range []string{"sold", "price_asc", "price_desc", "newest", "rating"} {
			m["q="+w+"&sort="+s] = kqSearch{200, 24, ""}
		}
	}
	cat, shop := d.Seed.Search.Categories[0], d.Seed.Search.Shops[0]
	m["q=seed&category="+cat] = kqSearch{200, 1, ""}            // Sr §9 Q19: tổ tiên …0403 ⇒ …0205
	m["q=seed&shopId="+shop] = kqSearch{200, 6, ""}             // suy: sáu dòng seed đều ở …0104
	m["q=seed&shopId="+shop+"&rating=4"] = kqSearch{200, 1, ""} // Hd Q26
	return m
}

// moNestTimKiem dựng NestJS giả cho route search: bảng kết quả của d, và trang
// giả 1 000 item cho các chuỗi nối trang của kịch bản (mọi trang đầy, như từ
// của -data trên dev).
func moNestTimKiem(t *testing.T, d *DuLieu, sc Scenario) (*nestSearchGia, *httptest.Server) {
	t.Helper()
	var queryNoi []string
	for _, v := range sc.Variants {
		if v.NoiTrang {
			queryNoi = append(queryNoi, v.Query)
		}
	}
	n := &nestSearchGia{tb: map[[2]string]*hashTB{}, tieu: map[string]int{}, yeuCau: map[string]int{},
		xff: map[string]bool{}, bang: bangKetQuaSearch(d), queryNoi: map[string]bool{},
		trang: taoNestTrangGia(map[string]int{pathSearch: 1000}, queryNoi...)}
	for _, q := range queryNoi {
		n.queryNoi[q] = true
	}
	srv := httptest.NewServer(n)
	t.Cleanup(srv.Close)
	return n, srv
}

// search bắn thật qua NestJS giả, -rps rất cao, 7 người dùng ảo trên chu kỳ 20
// (nguyên tố cùng nhau): mỗi (người, slot) gặp nhau đúng 2 lần trong 280
// request, nên mỗi người nối trang trên cả 5 chuỗi: trang 1 (không đếm) rồi
// trang 2 ⇒ 35 lượt nối trang. Mỗi chu kỳ 17 slot 2xx và 3 slot 400 ⇒ 238 và
// 42. Kiểm: status; dòng hai con số khớp số server tự đếm và số tính lại từ
// bảng kết quả; không nối sai, không bỏ lỡ cursor; mọi request-line đúng lịch
// (chuỗi nối trang mang thêm "&cursor=" server phát, ở cuối query); không
// query lạ; mọi request trừ "%FF" tiêu bucket search và không bucket nào bị
// từ chối; đúng 7 XFF; Bearer rác đúng 14 lần; có dòng độ trễ.
func TestRun_Search_QuaNestGia(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("search", d)
	if err != nil {
		t.Fatal(err)
	}
	nest, srv := moNestTimKiem(t, d, sc)
	const n, ips = 280, 7
	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "search", N: n, RPS: 100000, IPs: ips,
		Data: d, MinCoItems: 213, MinNoiTrang: 35, Client: srv.Client(), Out: &out})
	nest.mu.Lock()
	defer nest.mu.Unlock()
	nest.trang.mu.Lock()
	defer nest.trang.mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 238 || counts[400] != 42 || len(counts) != 2 {
		t.Errorf("counts = %v, muốn 200:238 400:42", counts)
	}
	// Số response có items tính lại từ lịch và bảng kết quả, độc lập với bộ đếm
	// của trafficgen và của server giả.
	muonCoItems := 0
	for i := range n {
		v := sc.Variants[i%len(sc.Variants)]
		if v.Method == http.MethodGet && (v.NoiTrang || (nest.bang[v.Query].status == 200 && nest.bang[v.Query].soItem > 0)) {
			muonCoItems++
		}
	}
	coItems := nest.coItems + nest.trang.coItems
	if coItems != 213 || muonCoItems != 213 {
		t.Errorf("server đếm có items %d, tính từ bảng %d; muốn 213", coItems, muonCoItems)
	}
	if nest.trang.noiTrang != 35 || nest.trang.noiSai != 0 || nest.trang.boLo != 0 {
		t.Errorf("server đếm nối trang %d, nối sai %d, bỏ lỡ %d; muốn 35, 0, 0", nest.trang.noiTrang, nest.trang.noiSai,
			nest.trang.boLo)
	}
	muon := "trafficgen: có items " + strconv.Itoa(coItems) + ", nối trang 35 (gửi nextCursor thật 35 lần)\n"
	if !strings.Contains(out.String(), muon) {
		t.Errorf("out thiếu dòng %q:\n%s", muon, out.String())
	}
	if m := mauDongTre.FindStringSubmatch(out.String()); m == nil || m[4] != "238" {
		t.Errorf("out thiếu dòng độ trễ của 238 response 2xx:\n%s", out.String())
	}
	if len(nest.queryLa) != 0 {
		t.Errorf("kịch bản gửi query không có trong bảng kết quả NestJS: %q", nest.queryLa)
	}
	if nest.tieu["search"] != 266 || len(nest.tieu) != 1 || nest.so429 != 0 {
		t.Errorf("tiêu token %v, 429 %d; muốn search:266 (trừ 14 %%FF), 0", nest.tieu, nest.so429)
	}
	if len(nest.xff) != ips || nest.bearer != 14 {
		t.Errorf("%d XFF, %d Bearer rác; muốn %d, 14", len(nest.xff), nest.bearer, ips)
	}
	// Mọi request-line đúng lịch: request i là biến thể i % len; chuỗi nối trang
	// có thể mang thêm "&cursor=trang-<n>" server phát, nối vào cuối.
	for i := range n {
		v := sc.Variants[i%len(sc.Variants)]
		dong := v.Method + " " + v.Path
		if v.Query != "" {
			dong += "?" + v.Query
		}
		if nest.yeuCau[dong] > 0 {
			continue
		}
		coNoi := false
		for k := range nest.yeuCau {
			coNoi = coNoi || (v.NoiTrang && strings.HasPrefix(k, dong+"&cursor=trang-"))
		}
		if !coNoi {
			t.Errorf("server không nhận %q (%s)", dong, v.Name)
		}
	}
	for k := range nest.yeuCau {
		if _, sau, co := strings.Cut(k, "&cursor=trang-"); co {
			if _, err := strconv.Atoi(sau); err != nil {
				t.Errorf("cursor server phát không nằm cuối query: %q", k)
			}
		}
	}
}

// Thiếu ngưỡng nào thì Run in đủ tổng kết rồi trả lỗi nêu ngưỡng đó; main exit
// 1, như route danh sách (spec §12.5).
func TestRun_Search_DuoiNguong_Exit1(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("search", d)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ten                     string
		minCoItems, minNoiTrang int
		loi                     string
	}{
		{"thiếu có items", 214, 35, "có items 213 < -min-co-items 214"},
		{"thiếu nối trang", 213, 36, "nối trang 35 < -min-noi-trang 36"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			_, srv := moNestTimKiem(t, d, sc)
			var out strings.Builder
			_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "search", N: 280, RPS: 100000, IPs: 7,
				Data: d, MinCoItems: tc.minCoItems, MinNoiTrang: tc.minNoiTrang, Client: srv.Client(), Out: &out})
			if err == nil || !strings.Contains(err.Error(), tc.loi) || maThoat(err) != 1 {
				t.Fatalf("err = %v (exit %d), muốn chứa %q, exit 1", err, maThoat(err), tc.loi)
			}
			if !strings.Contains(out.String(), "trafficgen: có items 213, nối trang 35") {
				t.Errorf("out thiếu dòng hai con số:\n%s", out.String())
			}
		})
	}
}

// Lỗi cấu hình (exit 2) và -data thiếu nhóm (exit 1) với search, không gửi
// request nào: -min-co-products (search đếm items, không đếm products);
// search.words rỗng; seed.search rỗng.
func TestRun_Search_CauHinhSai(t *testing.T) {
	d := docDuLieuMau(t)
	khongTu, khongSeed := *d, *d
	khongTu.Search.Words = nil
	khongSeed.Seed.Search = NhomSeedSearch{}
	nest, srv := moNestSearch(t)
	for _, tc := range []struct {
		ten   string
		p     ThamSo
		loi   string
		exit2 bool
	}{
		{"-min-co-products với search", ThamSo{Route: "search", Data: d, MinCoProducts: 100}, "không đếm data.products", true},
		{"thiếu search.words", ThamSo{Route: "search", Data: &khongTu, MinCoItems: 100}, "search.words", false},
		{"thiếu seed.search", ThamSo{Route: "search", Data: &khongSeed}, "seed.search", false},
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

// Bảng kết quả NestJS và kịch bản search không lệch nhau âm thầm: mọi query
// không nối trang mà kịch bản gửi (với testdata) đều có trong bảng, mọi query
// của bảng mà không đọc từ search.words đều được kịch bản dùng, và mỗi chu kỳ
// đúng 17 slot 2xx.
func TestKetQuaSearchNest_KhopKichBan(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("search", d)
	if err != nil {
		t.Fatal(err)
	}
	bang := bangKetQuaSearch(d)
	gui := map[string]bool{}
	for _, v := range sc.Variants {
		if v.NoiTrang || v.Name == "ff" {
			continue
		}
		if _, co := bang[v.Query]; !co {
			t.Errorf("bảng thiếu query %q (%s)", v.Query, v.Name)
		}
		gui[v.Query] = true
	}
	theoTu := map[string]bool{}
	for _, w := range d.Search.Words {
		theoTu["q="+w] = true
		for _, s := range []string{"sold", "price_asc", "price_desc", "newest", "rating"} {
			theoTu["q="+w+"&sort="+s] = true
		}
	}
	for q := range bang {
		if !theoTu[q] && !gui[q] {
			t.Errorf("bảng thừa query %q", q)
		}
	}
	for c := 0; c < len(sc.Variants)/20; c++ {
		n2xx := 0
		for _, v := range sc.Variants[20*c : 20*c+20] {
			if v.NoiTrang || (v.Name != "ff" && bang[v.Query].status == 200) {
				n2xx++
			}
		}
		if n2xx != 17 {
			t.Errorf("chu kỳ %d: %d slot 2xx, muốn 17", c, n2xx)
		}
	}
}
