package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Phân vị theo hạng gần nhất: phần tử thứ ceil(q·n) (1-based) của dãy đã sắp.
// Với 1…100 ms là đúng 50, 95, 99 ms; một phần tử thì mọi phân vị là nó.
func TestPhanVi(t *testing.T) {
	ds := make([]time.Duration, 100)
	for i := range ds {
		ds[i] = time.Duration(100-i) * time.Millisecond // cố ý chưa sắp
	}
	var d demTre
	for _, x := range ds {
		d.them(ketQua{status: 200, tre: x})
	}
	for _, tc := range []struct {
		q    float64
		muon time.Duration
	}{{0.5, 50 * time.Millisecond}, {0.95, 95 * time.Millisecond}, {0.99, 99 * time.Millisecond}, {1, 100 * time.Millisecond}} {
		if got := d.phanVi(tc.q); got != tc.muon {
			t.Errorf("phanVi(%v) = %v, muốn %v", tc.q, got, tc.muon)
		}
	}
	var mot demTre
	mot.them(ketQua{status: 204, tre: 7 * time.Millisecond})
	if mot.phanVi(0.5) != 7*time.Millisecond || mot.phanVi(0.99) != 7*time.Millisecond {
		t.Errorf("một phần tử: p50 %v, p99 %v; muốn 7ms", mot.phanVi(0.5), mot.phanVi(0.99))
	}
}

// Chỉ response 2xx được đo; dòng in theo ms, một chữ số lẻ; không có 2xx nào
// thì không in dòng nào.
func TestDemTre_Dong(t *testing.T) {
	var d demTre
	for _, kq := range []ketQua{
		{status: 200, tre: 1500 * time.Microsecond},
		{status: 200, tre: 2 * time.Millisecond},
		{status: 401, tre: time.Second},
		{status: 500, tre: time.Second},
		{status: 299, tre: 30 * time.Millisecond},
		{status: 199, tre: time.Second},
	} {
		d.them(kq)
	}
	muon := "trafficgen: độ trễ 2xx p50 2.0 ms, p95 30.0 ms, p99 30.0 ms (3 response)"
	if got := d.dong(); got != muon {
		t.Errorf("dong() = %q, muốn %q", got, muon)
	}
	if got := (demTre{}).dong(); got != "" {
		t.Errorf("không có 2xx: dong() = %q, muốn rỗng", got)
	}
}

// mauDongTre: dòng độ trễ mà Run in ra.
var mauDongTre = regexp.MustCompile(`trafficgen: độ trễ 2xx p50 ([0-9.]+) ms, p95 ([0-9.]+) ms, p99 ([0-9.]+) ms \((\d+) response\)`)

// Run đo độ trễ từng request bắn thật, từ lúc gửi tới lúc đọc hết thân, và in
// p50/p95/p99 của các response 2xx. Server trễ 10 ms trước header rồi 10 ms
// nữa trước thân (HEAD: 20 ms trước header), và trả 401 NGAY với request có
// Authorization rác: đo thiếu một nửa hay đo cả 401 đều ra dưới 20 ms.
func TestRun_InDoTre2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodHead {
			time.Sleep(20 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
			return
		}
		time.Sleep(10 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(10 * time.Millisecond)
		_, _ = w.Write([]byte(`{"success":true,"data":[],"msg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "categories-tree", N: 12, RPS: 1000, IPs: 3,
		Client: srv.Client(), Out: &out})
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	m := mauDongTre.FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("out thiếu dòng độ trễ:\n%s", out.String())
	}
	if m[4] != strconv.Itoa(counts[200]) || counts[401] == 0 {
		t.Errorf("dòng độ trễ đếm %s response, muốn đúng số 2xx %d (counts %v)", m[4], counts[200], counts)
	}
	for i, ten := range []string{"p50", "p95", "p99"} {
		if ms, _ := strconv.ParseFloat(m[i+1], 64); ms < 20 {
			t.Errorf("%s = %v ms < 20 ms: đo cả request 401 hoặc chưa đo tới lúc nhận response", ten, ms)
		}
	}
}

// kichBanTranThu: kịch bản thử có trần -rps và danh sách request nặng riêng
// cho -chi-nang: "nhe" là request thường, "nang" chỉ có trong ChiNang.
var kichBanTranThu = Scenario{
	Name: "thu-tran",
	Variants: []Variant{
		{Name: "nhe", Method: http.MethodGet, Path: "/api/v1/thu/nhe"},
	},
	RPSToiDa: 5,
	ChiNang: []Variant{
		{Name: "nang", Method: http.MethodGet, Path: "/api/v1/thu/nang", Query: "sort=popular"},
	},
}

// moServerDem: server trả 200 và ghi request-line, đếm dưới khoá.
func moServerDem(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var thay []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		thay = append(thay, r.Method+" "+r.RequestURI)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), thay...)
	}
}

// Kịch bản có trần -rps (products-list: 5, spec SP1 §12.B) từ chối -rps lớn
// hơn trước khi gửi request nào, exit 2; đúng bằng trần thì chạy.
func TestRun_TranRPS(t *testing.T) {
	dangKyKichBanThu(t, kichBanTranThu)
	srv, thay := moServerDem(t)
	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-tran", N: 4, RPS: 6, IPs: 2,
		Client: srv.Client(), Out: &out})
	if !errors.Is(err, errCauHinh) || maThoat(err) != 2 || !strings.Contains(err.Error(), "-rps 6") ||
		!strings.Contains(err.Error(), "-chi-nang") {
		t.Fatalf("-rps 6: err = %v, muốn errCauHinh nêu -rps 6 và gợi ý -chi-nang", err)
	}
	if n := len(thay()); n != 0 {
		t.Fatalf("đã gửi %d request dù -rps vượt trần", n)
	}
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-tran", N: 4, RPS: 5, IPs: 2,
		Client: srv.Client(), Out: &out}); err != nil {
		t.Fatalf("-rps 5 (đúng trần): %v", err)
	}
	for _, yc := range thay() {
		if yc != "GET /api/v1/thu/nhe" {
			t.Errorf("không có -chi-nang mà bắn %q", yc)
		}
	}
}

// -chi-nang: chỉ bắn danh sách ChiNang của kịch bản, thay trần -rps của kịch
// bản bằng trần 10 của -chi-nang (đúng trần thì chạy: bậc cao nhất của thang
// đo tải 2/5/10 rps, spec SP1 §12.B), và ghi rõ chế độ ở dòng tổng kết. Kịch
// bản không có request nặng thì -chi-nang là lỗi cấu hình.
func TestRun_ChiNang(t *testing.T) {
	dangKyKichBanThu(t, kichBanTranThu)
	srv, thay := moServerDem(t)
	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-tran", N: 6, RPS: 10, IPs: 2,
		ChiNang: true, Client: srv.Client(), Out: &out})
	if err != nil {
		t.Fatalf("Run -chi-nang -rps 10: %v", err)
	}
	if counts[200] != 6 {
		t.Errorf("counts = %v, muốn 200:6", counts)
	}
	for _, yc := range thay() {
		if yc != "GET /api/v1/thu/nang?sort=popular" {
			t.Errorf("-chi-nang mà bắn %q", yc)
		}
	}
	if !strings.Contains(out.String(), `kịch bản "thu-tran" (-chi-nang: chỉ request nặng), 6 request`) {
		t.Errorf("dòng tổng kết không ghi chế độ -chi-nang:\n%s", out.String())
	}

	truoc := len(thay())
	_, err = Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "categories-tree", N: 2, RPS: 1, IPs: 1,
		ChiNang: true, Client: srv.Client(), Out: &out})
	if !errors.Is(err, errCauHinh) || !strings.Contains(err.Error(), "-chi-nang") {
		t.Errorf("-chi-nang với categories-tree: err = %v, muốn errCauHinh nêu -chi-nang", err)
	}
	if n := len(thay()) - truoc; n != 0 {
		t.Errorf("đã gửi %d request dù -chi-nang sai kịch bản", n)
	}
}

// -chi-nang có trần -rps riêng là 10, bậc cao nhất của thang đo tải 2/5/10 rps
// (spec SP1 §12.B): 5 rps request nặng đã làm NestJS dev bão hoà (hết hạn lấy
// kết nối pool, cron nền lỗi, heap sát trần), nên gõ nhầm -rps 100 không được
// bắn. -rps lớn hơn 10 là lỗi cấu hình (exit 2) trước khi gửi request nào;
// đúng 10 thì chạy (TestRun_ChiNang).
func TestRun_ChiNang_TranRPS(t *testing.T) {
	dangKyKichBanThu(t, kichBanTranThu)
	srv, thay := moServerDem(t)
	var out strings.Builder
	for _, rps := range []int{11, 100} {
		_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-tran", N: 4, RPS: rps, IPs: 2,
			ChiNang: true, Client: srv.Client(), Out: &out})
		muon := fmt.Sprintf("-rps %d vượt trần 10 của -chi-nang", rps)
		if !errors.Is(err, errCauHinh) || maThoat(err) != 2 || !strings.Contains(err.Error(), muon) {
			t.Errorf("-chi-nang -rps %d: err = %v, muốn errCauHinh chứa %q", rps, err, muon)
		}
	}
	if n := len(thay()); n != 0 {
		t.Fatalf("đã gửi %d request dù -rps vượt trần của -chi-nang", n)
	}
}
