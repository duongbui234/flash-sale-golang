package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestRun_BanThatQuaHttptestServer là test end-to-end nhỏ (HOP-DONG task 18):
// dựng một httptest.Server đóng vai shadowproxy, gọi Run với -rps CAO để
// toàn bộ lịch bắn gần như đồng thời (test chạy nhanh), rồi kiểm: đúng tổng
// số request server nhận được, XFF đúng theo từng người dùng ảo (mỗi -ips
// địa chỉ khác nhau), và có request HEAD thật (không bị proxy Go âm thầm
// đổi thành GET).
func TestRun_BanThatQuaHttptestServer(t *testing.T) {
	var mu sync.Mutex
	soLuong := 0
	xff := map[string]int{}
	soHead := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		soLuong++
		xff[r.Header.Get("X-Forwarded-For")]++
		if r.Method == http.MethodHead {
			soHead++
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	const n = 60
	const ips = 5
	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "categories-tree", N: n, RPS: 1000, IPs: ips,
		Client: srv.Client(), Out: &out})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if soLuong != n {
		t.Fatalf("server nhận %d request, muốn %d", soLuong, n)
	}
	if len(xff) != ips {
		t.Fatalf("thấy %d giá trị X-Forwarded-For khác nhau, muốn đúng %d (bằng -ips)", len(xff), ips)
	}
	for ip, soLan := range xff {
		if !strings.HasPrefix(ip, "10.") {
			t.Errorf("XFF %q không đúng định dạng 10.<a>.<b>.<c>", ip)
		}
		if soLan == 0 {
			t.Errorf("IP %q không nhận request nào", ip)
		}
	}
	if soHead == 0 {
		t.Fatal("không thấy request HEAD nào — biến thể head chưa được bắn")
	}
	if counts[http.StatusOK] != n {
		t.Fatalf("tổng kết status 200 = %d, muốn %d", counts[http.StatusOK], n)
	}
	if out.Len() == 0 {
		t.Fatal("Run không in gì ra out — thiếu tổng kết theo status")
	}
}

// Kịch bản theo id bắn thật: request-line mà server nhận (RequestURI) đúng
// dạng từng biến thể — UUID hoa giữ nguyên, {uuid} đi dạng %7B…%7D, %FF giữ
// nguyên, "/" cuối giữ nguyên — và có HEAD thật. Đây là dạng proxy chuyển
// tiếp nguyên văn (EscapedPath) cho cả Nest lẫn Go.
func TestRun_KichBanTheoID_RequestLineDungDang(t *testing.T) {
	d := docDuLieuMau(t)
	var mu sync.Mutex
	thay := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		thay[r.Method+" "+r.RequestURI] = true
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var out strings.Builder
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "shops-id", N: 40, RPS: 1000, IPs: 5,
		Data: d, Client: srv.Client(), Out: &out}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	id := d.Shops[0]
	for _, muon := range []string{
		"GET /api/v1/shops/" + id,
		"HEAD /api/v1/shops/" + d.Shops[1],
		"GET /api/v1/shops/" + strings.ToUpper(d.Shops[0]),
		"GET /api/v1/shops/%7B" + d.Shops[1] + "%7D",
		"GET /api/v1/shops/%FF",
		"GET /api/v1/shops/khong-phai-uuid",
		"GET /api/v1/shops/" + d.Seed.Shops[0],
		"GET /api/v1/shops/" + d.Seed.Shops[3],
	} {
		if !thay[muon] {
			t.Errorf("server không nhận %q", muon)
		}
	}
	gachCuoi := false
	for k := range thay {
		if strings.HasPrefix(k, "GET /api/v1/shops/") && strings.HasSuffix(k, "/") {
			gachCuoi = true
		}
	}
	if !gachCuoi {
		t.Errorf("không có request nào giữ dấu / cuối; nhận: %v", thay)
	}
}

// Kịch bản theo id mà thiếu -data thì Run báo lỗi trước khi bắn.
func TestRun_KichBanTheoID_ThieuData(t *testing.T) {
	var out strings.Builder
	if _, err := Run(context.Background(), ThamSo{Proxy: "http://localhost:0", Route: "products-images", N: 1, RPS: 1,
		IPs: 1, Client: http.DefaultClient, Out: &out}); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Fatalf("err = %v, muốn lỗi nêu -data", err)
	}
}

// TestRun_KhongCoKichBan khoá thông điệp lỗi khi -route trỏ tới kịch bản
// không tồn tại trong catalog — người vận hành gõ sai tên phải biết ngay,
// không im lặng bắn 0 request.
func TestRun_KhongCoKichBan(t *testing.T) {
	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: "http://localhost:0", Route: "khong-ton-tai", N: 1, RPS: 1, IPs: 1,
		Client: http.DefaultClient, Out: &out})
	if err == nil {
		t.Fatal("muốn lỗi khi -route không có trong catalog, được nil")
	}
}

// TestRun_LoiTransport_TraLoi: proxy không nghe thì mọi request lỗi
// transport. Run phải trả lỗi (main exit ≠ 0) và nêu số lỗi, để bước 4 của
// runbook phiên shadow (spec §10.3) không "xanh" khi proxy chết — trước đây
// người vận hành chỉ biết ở bước 5 (report: match < min) mà không rõ lý do.
// Tổng kết vẫn được in ra out.
//
// Proxy "chết" là cổng 9 CỐ ĐỊNH, không phải httptest vừa Close: cổng vừa
// đóng nằm trong dải cổng tạm, OS cấp lại được cho server giả của package test
// chạy song song ⇒ nối nhầm (I-1 review cuối 1d.1). Cổng 9 nằm ngoài dải cổng
// tạm (Linux mặc định 32768–60999), và không ai nghe nó
// (TestDiaChiESChet_TuChoiNgay của cmd/api).
func TestRun_LoiTransport_TraLoi(t *testing.T) {
	const url = "http://127.0.0.1:9"

	const n = 6
	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: url, Route: "categories-tree", N: n, RPS: 1000, IPs: 2,
		Client: http.DefaultClient, Out: &out})
	if err == nil {
		t.Fatalf("Run trả nil dù %d/%d request lỗi transport; out:\n%s", n, n, out.String())
	}
	if !strings.Contains(err.Error(), "6/6 request lỗi transport") {
		t.Errorf("err = %v, muốn nêu số lỗi \"6/6 request lỗi transport\"", err)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("err = %v, muốn kèm một lỗi mẫu để biết nguyên nhân", err)
	}
	if len(counts) != 0 {
		t.Errorf("counts = %v, muốn rỗng", counts)
	}
	if !strings.Contains(out.String(), "6 lỗi transport") {
		t.Errorf("out thiếu tổng kết lỗi transport:\n%s", out.String())
	}
}

// T5(a) mở rộng: -ips < 1 là lỗi cấu hình với MỌI kịch bản, không chỉ kịch
// bản cần login (kiem đã chặn ca đó). Trước đây kịch bản public âm thầm dùng
// một IP.
func TestRun_IPsNhoHon1_KichBanPublic_TuChoi(t *testing.T) {
	var mu sync.Mutex
	soYeuCau := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		soYeuCau++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	for _, ips := range []int{0, -1} {
		t.Run(fmt.Sprint(ips), func(t *testing.T) {
			var out strings.Builder
			_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "categories-tree", N: 3, RPS: 1000, IPs: ips,
				Client: srv.Client(), Out: &out})
			if !errors.Is(err, errCauHinh) || maThoat(err) != 2 || !strings.Contains(err.Error(), "-ips") {
				t.Errorf("err = %v, muốn errCauHinh nêu -ips (exit 2)", err)
			}
		})
	}
	mu.Lock()
	defer mu.Unlock()
	if soYeuCau != 0 {
		t.Errorf("đã gửi %d request dù -ips < 1", soYeuCau)
	}
}

// T5(c): request ĐÃ gửi mà lỗi transport phải đếm là lỗi transport, kể cả khi
// lượt bắn vừa bị huỷ (Ctrl-C) trước lúc goroutine của nó ghi sổ. Server huỷ
// context của Run rồi cắt kết nối của chính request đó: trước đây request này
// bị đếm là "chưa bắn".
func TestRun_LoiTransportSauKhiHuy_KhongDemLaChuaBan(t *testing.T) {
	ctx, huy := context.WithCancel(context.Background())
	defer huy()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		huy()
		panic(http.ErrAbortHandler) // cắt kết nối, không ghi response
	}))
	t.Cleanup(srv.Close)

	var out strings.Builder
	_, err := Run(ctx, ThamSo{Proxy: srv.URL, Route: "categories-tree", N: 1, RPS: 1000, IPs: 1,
		Client: srv.Client(), Out: &out})
	if err == nil || !strings.Contains(err.Error(), "dừng giữa chừng (0/1 request chưa bắn)") {
		t.Errorf("err = %v, muốn \"dừng giữa chừng (0/1 request chưa bắn)\"", err)
	}
	for _, muon := range []string{"1 request, 1 lỗi transport", "0 request chưa bắn"} {
		if !strings.Contains(out.String(), muon) {
			t.Errorf("out thiếu %q:\n%s", muon, out.String())
		}
	}
}
