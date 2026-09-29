package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// kiemQueryListing: ValidationPipe giả của ListProductsDto (KS1c mảng listing
// §1) — key lạ hay lặp; categoryId/shopId khác rỗng mà không có dạng UUID
// (IsUUID('all') nhận HOA, nil, max); minPrice/maxPrice không dương (Number():
// "" là 0, "Infinity" và "1e400" là +Inf); sort ngoài enum; limit ngoài 1…100
// ⇒ msg lỗi. Hợp lệ ⇒ "". Chỉ phân biệt hợp lệ hay không, không tái hiện
// msg[0].
func kiemQueryListing(raw string) string {
	hopLe := map[string]bool{"categoryId": true, "shopId": true, "isFlashSale": true, "minPrice": true,
		"maxPrice": true, "sort": true, "cursor": true, "limit": true}
	dem := map[string]int{}
	for _, doan := range strings.Split(raw, "&") {
		if doan == "" {
			continue
		}
		k, v, _ := strings.Cut(doan, "=")
		dem[k]++
		gia, loiGia := strconv.ParseFloat(v, 64)
		so, loiSo := strconv.Atoi(v)
		switch {
		case !hopLe[k], dem[k] > 1,
			(k == "categoryId" || k == "shopId") && v != "" && !mauUUIDLong.MatchString(v),
			(k == "minPrice" || k == "maxPrice") && ((loiGia != nil && !errors.Is(loiGia, strconv.ErrRange)) || !(gia > 0)),
			k == "sort" && !slices.Contains(sortListing, v),
			k == "limit" && (loiSo != nil || so < 1 || so > 100):
			return "query sai: " + doan
		}
	}
	return ""
}

// nestListingGia: NestJS giả cho GET /api/v1/products (spec SP1 §12.B; KS1c
// mảng listing §1, §6): ba route auth của nestGia; mọi path khác qua
// JwtAuthGuard giả (ghiYeuCau: thiếu hoặc sai token ⇒ 401, TRƯỚC mọi validate
// query), rồi ValidationPipe giả (kiemQueryListing ⇒ 400), rồi trang và cursor
// của nestTrangGia.
func nestListingGia(auth *nestGia, trang *nestTrangGia) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
			auth.ServeHTTP(w, r)
			return
		}
		if auth.ghiYeuCau(r) == nil {
			vietLoi(w, http.StatusUnauthorized, "Token không tồn tại")
			return
		}
		if loi := kiemQueryListing(r.URL.RawQuery); loi != "" {
			vietLoi(w, http.StatusBadRequest, loi)
			return
		}
		trang.ServeHTTP(w, r)
	})
}

// moNestListing dựng NestJS giả của listing từ file -data: mỗi path (có và
// không "/" cuối) 60 item; id seed, id nặng và "{id seed}" là mốc có thật
// (nuốt một dòng); id viết HOA và id không tồn tại cho trang rỗng; id rác cho
// 500.
func moNestListing(t *testing.T, d *DuLieu, sc Scenario) (*nestGia, *nestTrangGia, *httptest.Server) {
	t.Helper()
	var queryNoi []string
	for _, v := range sc.Variants {
		if v.NoiTrang {
			queryNoi = append(queryNoi, v.Query)
		}
	}
	trang := taoNestTrangGia(map[string]int{pathListing: 60, pathListing + "/": 60}, queryNoi...)
	for _, id := range append(slices.Clone(d.Seed.Listing.Cursors), d.Detail.IDs...) {
		trang.moc[id] = true
		trang.moc["{"+id+"}"] = true
	}
	auth := taoNestGia(900 * time.Second)
	srv := httptest.NewServer(nestListingGia(auth, trang))
	t.Cleanup(srv.Close)
	return auth, trang, srv
}

// Kịch bản products-list bắn thật qua NestJS giả, -rps rất cao (bản sao của
// kịch bản bỏ trần -rps 5, đăng ký dưới tên khác; trần do
// TestRun_ProductsList_TuChoiTruocKhiLogin/-rps 6 và TestRun_TranRPS khoá, trần
// của -chi-nang do TestRun_ProductsList_TuChoiTruocKhiLogin/-chi-nang -rps 11
// và TestRun_ChiNang_TranRPS). 7 người dùng ảo trên chu kỳ 20 (nguyên tố cùng
// nhau): mỗi (người, slot) gặp nhau đúng 2 lần trong 280 request, nên mỗi
// người nối trang trên cả 5 khoá: trang 1 (không đếm) rồi trang 2 ⇒ 35 lượt
// nối trang. Kiểm: status theo chu kỳ (17 slot 2xx, một 400, một 401, một
// 500); mỗi người login một lần bằng XFF của mình và logout cuối lượt; biến
// thể nào mang token thì token đúng người, khong-token không mang, token hỏng
// là "sai"; mọi request-line đúng lịch; hai con số khớp số server tự đếm;
// không nối sai, không bỏ lỡ cursor; có dòng độ trễ.
func TestRun_ProductsList_QuaNestGia(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("products-list", d)
	if err != nil {
		t.Fatal(err)
	}
	sc.Name, sc.RPSToiDa = "thu-listing", 0
	dangKyKichBanThu(t, sc)
	auth, trang, srv := moNestListing(t, d, sc)

	const n, ips = 280, 7
	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-listing", N: n, RPS: 100000, IPs: ips,
		Data: d, TaiKhoan: taiKhoanThu(ips), MinCoItems: 100, MinNoiTrang: 35, Client: srv.Client(), Out: &out})
	auth.khoaDeKiem(t)
	trang.mu.Lock()
	defer trang.mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 238 || counts[400] != 14 || counts[401] != 14 || counts[500] != 14 || len(counts) != 4 {
		t.Errorf("counts = %v, muốn 200:238 400:14 401:14 500:14", counts)
	}
	if trang.noiTrang != 35 || trang.noiSai != 0 || trang.boLo != 0 {
		t.Errorf("server đếm nối trang %d, nối sai %d, bỏ lỡ %d; muốn 35, 0, 0", trang.noiTrang, trang.noiSai, trang.boLo)
	}
	muon := "trafficgen: có items " + strconv.Itoa(trang.coItems) + ", nối trang 35 (gửi nextCursor thật 35 lần)\n"
	if !strings.Contains(out.String(), muon) {
		t.Errorf("out thiếu dòng %q:\n%s", muon, out.String())
	}
	if m := mauDongTre.FindStringSubmatch(out.String()); m == nil || m[4] != "238" {
		t.Errorf("out thiếu dòng độ trễ của 238 response 2xx:\n%s", out.String())
	}

	if len(auth.loginTheoIP) != ips || auth.soLogout != ips || auth.soPhienSong() != 0 || auth.tokenSaiNguoi != 0 {
		t.Errorf("login từ %d IP, logout %d, còn %d phiên sống, %d token sai người; muốn %d, %d, 0, 0",
			len(auth.loginTheoIP), auth.soLogout, auth.soPhienSong(), auth.tokenSaiNguoi, ips, ips)
	}
	for ip, lan := range auth.loginTheoIP {
		if lan != 1 {
			t.Errorf("IP %s login %d lần, muốn đúng 1", ip, lan)
		}
	}
	theoAuth := map[string]int{}
	nhan := map[string]bool{}
	for _, yc := range auth.yeuCau {
		theoAuth[yc.authorization]++
		nhan[yc.method+" "+yc.uri] = true
	}
	muonAuth := map[string]int{}
	for i := range n {
		switch sc.Variants[i%len(sc.Variants)].Name {
		case "khong-token:khong-co":
			muonAuth[""]++
		case "khong-token:hong":
			muonAuth["sai"]++
		default:
			muonAuth["hop-le"]++
		}
	}
	if !maps.Equal(theoAuth, muonAuth) || muonAuth[""]+muonAuth["sai"] != 14 {
		t.Errorf("Authorization theo loại = %v, muốn %v (14 request không token hoặc token hỏng)", theoAuth, muonAuth)
	}
	// Mọi request-line đúng lịch: request i là biến thể i % len; biến thể nối
	// trang có thể mang thêm "&cursor=" server phát.
	for i := range n {
		v := sc.Variants[i%len(sc.Variants)]
		dong := v.Method + " " + v.Path
		if v.Query != "" {
			dong += "?" + v.Query
		}
		if nhan[dong] {
			continue
		}
		coNoi := false
		for k := range nhan {
			coNoi = coNoi || (v.NoiTrang && strings.HasPrefix(k, dong+"&cursor=trang-"))
		}
		if !coNoi {
			t.Errorf("server không nhận %q (%s)", dong, v.Name)
		}
	}
	auth.kiemKhongLoBiMat(t, out.String())
}

// -chi-nang với products-list: chỉ request nặng (popular/price_* có cursor,
// không lọc shop), -rps 10 được (vượt trần 5 của kịch bản, đúng trần 10 của
// -chi-nang), mọi request mang token hợp lệ.
func TestRun_ProductsList_ChiNang_QuaNestGia(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("products-list", d)
	if err != nil {
		t.Fatal(err)
	}
	auth, _, srv := moNestListing(t, d, sc)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-list", N: 30, RPS: 10, IPs: 3,
		ChiNang: true, Data: d, TaiKhoan: taiKhoanThu(3), Client: srv.Client(), Out: &out})
	auth.khoaDeKiem(t)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 30 || len(counts) != 1 {
		t.Errorf("counts = %v, muốn 200:30", counts)
	}
	for _, yc := range auth.yeuCau {
		_, q, _ := strings.Cut(yc.uri, "?")
		v := Variant{Method: yc.method, Query: q}
		if yc.authorization != "hop-le" || yc.method != http.MethodGet || !strings.HasPrefix(yc.uri, pathListing+"?") ||
			!laNang(t, v) {
			t.Errorf("-chi-nang mà bắn %s %s (Authorization %q)", yc.method, yc.uri, yc.authorization)
		}
	}
	if len(auth.yeuCau) != 30 || auth.soLogout != 3 || auth.soPhienSong() != 0 {
		t.Errorf("%d request, logout %d, còn %d phiên; muốn 30, 3, 0", len(auth.yeuCau), auth.soLogout, auth.soPhienSong())
	}
	if !strings.Contains(out.String(), `kịch bản "products-list" (-chi-nang: chỉ request nặng), 30 request`) {
		t.Errorf("dòng tổng kết không ghi -chi-nang:\n%s", out.String())
	}
}

// products-list từ chối -rps > 5 (spec §12.B), -chi-nang với -rps > 10 (bậc
// cao nhất của thang đo tải) và -data thiếu seed.listing trước khi login hay
// bắn request nào.
func TestRun_ProductsList_TuChoiTruocKhiLogin(t *testing.T) {
	d := docDuLieuMau(t)
	khongSeed := *d
	khongSeed.Seed.Listing = NhomSeedListing{}
	for _, tc := range []struct {
		ten     string
		d       *DuLieu
		rps     int
		chiNang bool
		loi     string
	}{
		{"-rps 6", d, 6, false, "-rps 6 vượt trần 5"},
		{"-chi-nang -rps 11", d, 11, true, "-rps 11 vượt trần 10 của -chi-nang"},
		{"thiếu seed.listing", &khongSeed, 5, false, "seed-sp1b.sql"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			nest, srv := moNestGia(t, 900*time.Second)
			var out strings.Builder
			_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-list", N: 20, RPS: tc.rps, IPs: 2,
				ChiNang: tc.chiNang, Data: tc.d, TaiKhoan: taiKhoanThu(2), Client: srv.Client(), Out: &out})
			nest.khoaDeKiem(t)
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Fatalf("err = %v, muốn chứa %q", err, tc.loi)
			}
			if len(nest.loginTheoIP) != 0 || len(nest.yeuCau) != 0 {
				t.Errorf("đã login (%v) hoặc bắn (%d)", nest.loginTheoIP, len(nest.yeuCau))
			}
		})
	}
}
