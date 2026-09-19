package main

import (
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
	counts, err := Run(srv.URL, "categories-tree", n, 1000, ips, srv.Client(), &out)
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

// TestRun_KhongCoKichBan khoá thông điệp lỗi khi -route trỏ tới kịch bản
// không tồn tại trong catalog — người vận hành gõ sai tên phải biết ngay,
// không im lặng bắn 0 request.
func TestRun_KhongCoKichBan(t *testing.T) {
	var out strings.Builder
	_, err := Run("http://localhost:0", "khong-ton-tai", 1, 1, 1, http.DefaultClient, &out)
	if err == nil {
		t.Fatal("muốn lỗi khi -route không có trong catalog, được nil")
	}
}

// TestRun_LoiTransport_TraLoi: proxy không nghe thì mọi request lỗi
// transport. Run phải trả lỗi (main exit ≠ 0) và nêu số lỗi, để bước 4 của
// runbook phiên shadow (spec §10.3) không "xanh" khi proxy chết — trước đây
// người vận hành chỉ biết ở bước 5 (report: match < min) mà không rõ lý do.
// Tổng kết vẫn được in ra out.
func TestRun_LoiTransport_TraLoi(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	const n = 6
	var out strings.Builder
	counts, err := Run(url, "categories-tree", n, 1000, 2, http.DefaultClient, &out)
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
