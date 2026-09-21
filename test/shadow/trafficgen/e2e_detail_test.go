package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Kịch bản products-detail bắn thật qua NestJS giả (auth_test.go), bọc thêm
// luật của middleware decode toàn cục: segment "%FF" ⇒ 400 TRƯỚC mọi guard
// (spec SP1 §11.4). Kiểm: request-line đúng dạng từng biến thể (slug, UUID
// HOA, "/" cuối, %FF, id seed); biến thể nào mang token thì mang, "khong-token"
// và "ff" thì không; "bearer-thua" đi dạng ba phần; "%00" MANG token (guard
// chạy trước, 500 là của Postgres) và ra 500; mỗi người dùng ảo login
// một lần và logout cuối lượt.
func TestRun_ProductsDetail_QuaNestGia(t *testing.T) {
	d := docDuLieuMau(t)
	nest := taoNestGia(900 * time.Second)
	var mu sync.Mutex
	ffCoAuthorization, soFF := 0, 0
	pct00CoToken, soPct00 := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.RequestURI, "%FF") {
			mu.Lock()
			soFF++
			if r.Header.Get("Authorization") != "" {
				ffCoAuthorization++
			}
			mu.Unlock()
			vietLoi(w, http.StatusBadRequest, "Failed to decode param '%FF'")
			return
		}
		// "%00": NestJS qua guard rồi mới hỏng ở Postgres (22021) ⇒ 500 khi có
		// token hợp lệ; không token thì vẫn 401 như mọi request khác.
		if strings.Contains(r.RequestURI, "%00") {
			nest.mu.Lock()
			p, _ := nest.phienTheoBearer(r)
			nest.mu.Unlock()
			mu.Lock()
			soPct00++
			if p != nil {
				pct00CoToken++
			}
			mu.Unlock()
			if p != nil {
				vietLoi(w, http.StatusInternalServerError, "Internal server error")
				return
			}
		}
		nest.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	var out strings.Builder
	// 160 biến thể = 8 chu kỳ: đủ mọi id, slug và 8 id seed của testdata. 7
	// người dùng ảo (nguyên tố cùng nhau với chu kỳ 20) nên ai cũng gặp đủ kiểu.
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-detail", N: 160, RPS: 2000, IPs: 7,
		Data: d, TaiKhoan: taiKhoanThu(7), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	mu.Lock()
	defer mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	// Mỗi chu kỳ: 17 request có token (NestJS giả trả 200), 1 "%00" có token
	// (500), 1 không token (401), 1 %FF (400).
	if counts[200] != 136 || counts[500] != 8 || counts[401] != 8 || counts[400] != 8 {
		t.Errorf("counts = %v, muốn 200:136 500:8 401:8 400:8", counts)
	}
	if soPct00 != 8 || pct00CoToken != 8 {
		t.Errorf("%%00: %d request, %d mang token hợp lệ; muốn 8 và 8 (guard chạy trước, 500 đến từ Postgres)",
			soPct00, pct00CoToken)
	}
	if soFF != 8 || ffCoAuthorization != 0 {
		t.Errorf("%%FF: %d request, %d mang Authorization; muốn 8 và 0 (400 xảy ra trước auth, không gửi token)",
			soFF, ffCoAuthorization)
	}

	thay := map[string]string{}
	for _, yc := range nest.yeuCau {
		thay[yc.method+" "+yc.uri] = yc.authorization
	}
	// coMotTrong: server đã nhận ít nhất một request "<method> /api/v1/products/<seg>"
	// với seg dựng từ một trong các giá trị, và request đó mang token hợp lệ.
	coMotTrong := func(ten, method string, giaTri []string, dung func(string) string) {
		t.Helper()
		for _, v := range giaTri {
			if thay[method+" /api/v1/products/"+dung(v)] == "hop-le" {
				return
			}
		}
		t.Errorf("server không nhận request %s nào mang token hợp lệ", ten)
	}
	nguyen := func(s string) string { return s }
	coMotTrong("GET theo id", http.MethodGet, d.Detail.IDs, nguyen)
	coMotTrong("HEAD theo id", http.MethodHead, d.Detail.IDs, nguyen)
	coMotTrong("GET id có / cuối", http.MethodGet, d.Detail.IDs, func(s string) string { return s + "/" })
	coMotTrong("GET UUID HOA", http.MethodGet, d.Detail.IDs, strings.ToUpper)
	coMotTrong("GET theo slug", http.MethodGet, d.Detail.Slugs, nguyen)
	coMotTrong("GET slug HOA", http.MethodGet, d.Detail.Slugs, strings.ToUpper)
	coMotTrong("GET id rác", http.MethodGet, []string{"khong-phai-uuid"}, nguyen)
	for _, id := range d.Seed.Detail {
		coMotTrong("GET id seed "+id, http.MethodGet, []string{id}, nguyen)
	}
	demThua, demKhongToken := 0, 0
	for _, yc := range nest.yeuCau {
		switch yc.authorization {
		case "hop-le-thua":
			demThua++
		case "":
			demKhongToken++
		case "sai":
			t.Errorf("%s %s: token không hợp lệ", yc.method, yc.uri)
		}
	}
	if demThua != 8 || demKhongToken != 8 {
		t.Errorf("bearer-thua %d, khong-token %d; muốn 8 và 8", demThua, demKhongToken)
	}
	if nest.tokenSaiNguoi != 0 {
		t.Errorf("%d request mang token của người dùng ảo khác", nest.tokenSaiNguoi)
	}
	if len(nest.loginTheoIP) != 7 || nest.soLogout != 7 || nest.soPhienSong() != 0 {
		t.Errorf("login từ %d IP, logout %d, còn %d phiên sống; muốn 7, 7, 0",
			len(nest.loginTheoIP), nest.soLogout, nest.soPhienSong())
	}
	for ip, lan := range nest.loginTheoIP {
		if lan != 1 {
			t.Errorf("IP %s login %d lần, muốn đúng 1", ip, lan)
		}
	}
	nest.kiemKhongLoBiMat(t, out.String())
}

// View chưa rebuild (detail.ids rỗng) thì Run từ chối trước khi login hay bắn.
func TestRun_ProductsDetail_ViewRong_TuChoi(t *testing.T) {
	d := docDuLieuMau(t)
	ban := *d
	ban.Detail = NhomDetail{}
	nest, srv := moNestGia(t, 900*time.Second)

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-detail", N: 20, RPS: 1000, IPs: 2,
		Data: &ban, TaiKhoan: taiKhoanThu(2), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil || !strings.Contains(err.Error(), "rebuild-product-view.sh") {
		t.Fatalf("err = %v, muốn lỗi chỉ tới scripts/rebuild-product-view.sh", err)
	}
	if len(nest.loginTheoIP) != 0 || len(nest.yeuCau) != 0 {
		t.Errorf("đã login (%v) hoặc bắn (%d) dù view rỗng", nest.loginTheoIP, len(nest.yeuCau))
	}
}

// Tham số runbook (-n 300 -ips 20) gặp chu kỳ 20 biến thể: người dùng ảo k
// luôn nhận slot k của chu kỳ, nên người 13 (khong-token) và 19 (ff) không bao
// giờ cần token. Chỉ 18 người login — 18 phiên, 18 dòng audit_logs thay vì 20.
func TestNguoiCanToken_ThamSoRunbook(t *testing.T) {
	sc, err := timKichBan("products-detail", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	nguoi := nguoiCanToken(sc, 300, 20)
	if len(nguoi) != 18 {
		t.Fatalf("%d người cần token, muốn 18: %v", len(nguoi), nguoi)
	}
	for _, k := range nguoi {
		if k == 13 || k == 19 {
			t.Errorf("người %d chỉ nhận biến thể không token mà vẫn login", k)
		}
	}
}
