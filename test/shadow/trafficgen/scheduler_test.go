package main

import (
	"reflect"
	"sort"
	"testing"
	"time"
)

// TestSchedule_TongSoRequestDungN khoá bất biến đơn giản nhất: kết quả có
// đúng n phần tử, bất kể rps/ips.
func TestSchedule_TongSoRequestDungN(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 137, 5, 10)
	if len(reqs) != 137 {
		t.Fatalf("len(reqs) = %d, muốn 137", len(reqs))
	}
}

// TestSchedule_PhuDuBienThe khoá yêu cầu "unit test kiểm kịch bản phủ đủ
// biến thể" (HOP-DONG task 18): với n đủ lớn so với số biến thể, mọi biến
// thể của kịch bản phải xuất hiện ít nhất một lần trong lịch bắn.
func TestSchedule_PhuDuBienThe(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 60, 10, 5)
	thay := map[string]bool{}
	for _, r := range reqs {
		thay[r.Variant.Name] = true
	}
	for _, v := range categoriesTreeScenario.Variants {
		if !thay[v.Name] {
			t.Errorf("biến thể %q không xuất hiện trong lịch bắn", v.Name)
		}
	}
}

// TestSchedule_KhongVuotNhipThamSoKhacNghiet dùng tham số CỐ Ý khắc nghiệt:
// chỉ 1 IP ảo, rps rất cao. Round-robin thuần (không có cơ chế lùi thời
// điểm) sẽ dồn toàn bộ 1000 request vào đúng một khoá (IP, path) trong vài
// giây — vượt xa 100 request/60s. Test này khoá rằng Schedule tự sửa việc
// đó bằng cách lùi thời điểm, KHÔNG cần người gọi chọn tham số "khéo".
func TestSchedule_KhongVuotNhipThamSoKhacNghiet(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 1000, 200, 1)
	kiemKhongVuotNhipTheoIPvaPath(t, reqs)
}

// TestSchedule_KhongVuotNhipThamSoRunbook dùng đúng bộ tham số ví dụ ở
// runbook thật (spec §10.3 bước 4): 300 request, 2 rps, 20 IP.
func TestSchedule_KhongVuotNhipThamSoRunbook(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 300, 2, 20)
	kiemKhongVuotNhipTheoIPvaPath(t, reqs)
}

// kiemKhongVuotNhipTheoIPvaPath quét cửa sổ trượt 60 giây bằng hai con trỏ,
// ĐỘC LẬP với thuật toán lùi thời điểm bên trong Schedule (không gọi lại bất
// kỳ hàm nội bộ nào của scheduler.go ngoài rateKey/rateLimitMax/
// rateLimitWindow, vốn cũng là khế ước công khai của gói) — để test không
// "tự chấm điểm cho chính nó".
func kiemKhongVuotNhipTheoIPvaPath(t *testing.T, reqs []ScheduledRequest) {
	t.Helper()
	theoKhoa := map[rateKey][]time.Duration{}
	for _, r := range reqs {
		k := rateKey{ip: r.IP, path: r.Variant.PathKey()}
		theoKhoa[k] = append(theoKhoa[k], r.At)
	}
	for k, times := range theoKhoa {
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		left := 0
		for right := 0; right < len(times); right++ {
			// >= chứ không phải >: khớp ZREMRANGEBYSCORE key 0 now-window
			// của rate limit thật (spec §7.3) — score CHÊNH LỆCH ĐÚNG BẰNG
			// window cũng bị loại (now-window là biên bị xoá), nên cửa sổ
			// còn lại là nửa-mở, không kèm mốc chênh lệch = window.
			for times[right]-times[left] >= rateLimitWindow {
				left++
			}
			if soLuong := right - left + 1; soLuong > rateLimitMax {
				t.Fatalf("khoá %+v: %d request trong cửa sổ 60s quanh t=%v (vượt ngưỡng %d)",
					k, soLuong, times[right], rateLimitMax)
			}
		}
	}
}

// TestSchedule_RpsDuocTonTrongKhiKhongTacNghen: khi ips đủ lớn để không bao
// giờ chạm ngưỡng rate limit, thời điểm bắn phải đúng CHÍNH XÁC i/rps —
// nghĩa là rps được tôn trọng, không bị trễ vô cớ.
func TestSchedule_RpsDuocTonTrongKhiKhongTacNghen(t *testing.T) {
	const rps = 4
	reqs := Schedule(categoriesTreeScenario, 200, rps, 100)
	for i, r := range reqs {
		want := time.Duration(float64(i) / float64(rps) * float64(time.Second))
		if r.At != want {
			t.Fatalf("request %d: At = %v, muốn đúng %v (không tắc nghẽn thì rps phải được tôn trọng)",
				i, r.At, want)
		}
	}
}

// TestSchedule_TatDinh khoá yêu cầu "hàm thuần" của HOP-DONG task 18: cùng
// tham số phải luôn ra cùng kết quả.
func TestSchedule_TatDinh(t *testing.T) {
	a := Schedule(categoriesTreeScenario, 50, 3, 7)
	b := Schedule(categoriesTreeScenario, 50, 3, 7)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("Schedule không tất định: hai lần gọi cùng tham số ra kết quả khác nhau")
	}
}

// TestIPForIndex_TatDinhVaKhacNhau khoá định dạng XFF (10.<a>.<b>.<c>, spec
// §10.2) và tính tất định/duy nhất theo chỉ số người dùng ảo.
func TestIPForIndex_TatDinhVaKhacNhau(t *testing.T) {
	if got := ipForIndex(0); got != "10.0.0.0" {
		t.Errorf("ipForIndex(0) = %q, muốn 10.0.0.0", got)
	}
	if got := ipForIndex(5); got != "10.0.0.5" {
		t.Errorf("ipForIndex(5) = %q, muốn 10.0.0.5", got)
	}
	if got := ipForIndex(300); got != "10.0.1.44" {
		t.Errorf("ipForIndex(300) = %q, muốn 10.0.1.44", got)
	}
	if ipForIndex(3) != ipForIndex(3) {
		t.Fatal("ipForIndex không tất định")
	}
	if ipForIndex(3) == ipForIndex(4) {
		t.Fatal("hai chỉ số khác nhau phải ra IP khác nhau")
	}
}

// Bộ lập lịch không đổi (HOP-DONG Task 12): kịch bản theo id cũng không vượt
// nhịp (IP, path), cả với tham số khắc nghiệt lẫn tham số runbook.
func TestSchedule_KichBanTheoID_KhongVuotNhip(t *testing.T) {
	d := docDuLieuMau(t)
	for _, ten := range []string{"categories-breadcrumb", "categories-descendants", "shops-id", "products-images"} {
		sc, err := timKichBan(ten, d)
		if err != nil {
			t.Fatal(err)
		}
		kiemKhongVuotNhipTheoIPvaPath(t, Schedule(sc, 1000, 200, 1))
		kiemKhongVuotNhipTheoIPvaPath(t, Schedule(sc, 300, 2, 20))
	}
}
