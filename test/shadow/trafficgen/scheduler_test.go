package main

import (
	"net/http"
	"reflect"
	"sort"
	"testing"
	"time"
)

// TestSchedule_TongSoRequestDungN khoá bất biến đơn giản nhất: kết quả có
// đúng n phần tử, bất kể rps/ips.
func TestSchedule_TongSoRequestDungN(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 137, 5, 10, nil)
	if len(reqs) != 137 {
		t.Fatalf("len(reqs) = %d, muốn 137", len(reqs))
	}
}

// TestSchedule_PhuDuBienThe khoá yêu cầu "unit test kiểm kịch bản phủ đủ
// biến thể" (HOP-DONG task 18): với n đủ lớn so với số biến thể, mọi biến
// thể của kịch bản phải xuất hiện ít nhất một lần trong lịch bắn.
func TestSchedule_PhuDuBienThe(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 60, 10, 5, nil)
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
	reqs := Schedule(categoriesTreeScenario, 1000, 200, 1, nil)
	kiemKhongVuotNhip(t, reqs, nil)
}

// TestSchedule_KhongVuotNhipThamSoRunbook dùng đúng bộ tham số ví dụ ở
// runbook thật (spec §10.3 bước 4): 300 request, 2 rps, 20 IP.
func TestSchedule_KhongVuotNhipThamSoRunbook(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 300, 2, 20, nil)
	kiemKhongVuotNhip(t, reqs, nil)
}

// kiemKhongVuotNhip quét cửa sổ trượt 60 giây bằng hai con trỏ, ĐỘC LẬP với
// thuật toán lùi thời điểm bên trong Schedule (không gọi lại bất kỳ hàm nội
// bộ nào của scheduler.go ngoài rateKey/rateLimitMax/rateLimitWindow, vốn
// cũng là khế ước công khai của gói) — để test không "tự chấm điểm cho chính
// nó". Subject cũng tính lại ở đây theo đúng luật phía server (KS1b mảng
// golden JWT §1.6 ý 6): biến thể Auth ⇒ sub của người dùng ảo (subs), biến
// thể public ⇒ IP.
func kiemKhongVuotNhip(t *testing.T, reqs []ScheduledRequest, subs []string) {
	t.Helper()
	theoKhoa := map[rateKey][]time.Duration{}
	for _, r := range reqs {
		subject := r.IP
		if r.Variant.Auth {
			subject = subs[r.Nguoi]
		}
		k := rateKey{subject: subject, path: r.Variant.PathKey()}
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
	reqs := Schedule(categoriesTreeScenario, 200, rps, 100, nil)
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
	a := Schedule(categoriesTreeScenario, 50, 3, 7, nil)
	b := Schedule(categoriesTreeScenario, 50, 3, 7, nil)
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
		kiemKhongVuotNhip(t, Schedule(sc, 1000, 200, 1, nil), nil)
		kiemKhongVuotNhip(t, Schedule(sc, 300, 2, 20, nil), nil)
	}
}

// products-reviews: route public, bucket (IP, path) — mọi biến thể query trên
// cùng một product chung một bucket (KS1c mảng reviews C9). 5 biến thể nối
// trang cùng dồn vào path của …0209, nên thử cả tham số khắc nghiệt (1 IP)
// lẫn tham số runbook.
func TestSchedule_KichBanReviews_KhongVuotNhip(t *testing.T) {
	sc, err := timKichBan("products-reviews", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	kiemKhongVuotNhip(t, Schedule(sc, 1000, 200, 1, nil), nil)
	kiemKhongVuotNhip(t, Schedule(sc, 300, 2, 20, nil), nil)
}

// kichBanAuthThu: kịch bản tối thiểu có biến thể Auth, dùng chung một path —
// đủ để khoá luật "biến thể Auth đếm nhịp theo sub, không theo IP".
var kichBanAuthThu = Scenario{
	Name: "thu-auth",
	Variants: []Variant{
		{Name: "co-token", Method: http.MethodGet, Path: "/api/v1/thu/a", Auth: true},
	},
}

// Hai người dùng ảo (hai IP) dùng CHUNG một tài khoản thì chung một bucket
// phía server: route JWT giới hạn theo (userId, path) (KS1b mảng golden JWT
// §1.6 ý 6). Lập lịch theo IP sẽ cho mỗi IP 100 request/60s, tức 200 trên
// cùng (sub, path) — test này đỏ nếu rateKey còn theo IP.
func TestSchedule_BienTheAuth_DemNhipTheoSub(t *testing.T) {
	subs := []string{"sub-chung", "sub-chung"}
	reqs := Schedule(kichBanAuthThu, 300, 1000, 2, subs)
	kiemKhongVuotNhip(t, reqs, subs)

	// Cùng tham số nhưng mỗi người một sub: 150 request mỗi (sub, path), chỉ
	// 50 request cuối của mỗi sub phải lùi sang cửa sổ sau.
	rieng := []string{"sub-0", "sub-1"}
	reqs = Schedule(kichBanAuthThu, 300, 1000, 2, rieng)
	kiemKhongVuotNhip(t, reqs, rieng)
	lui := 0
	for _, r := range reqs {
		if r.At >= rateLimitWindow {
			lui++
		}
	}
	if lui != 100 {
		t.Errorf("sub riêng: %d request bị lùi quá 60s, muốn 100 (50 mỗi sub)", lui)
	}
}

// ScheduledRequest mang chỉ số người dùng ảo (Nguoi) khớp với IP: main.go
// dùng Nguoi để lấy đúng phiên đăng nhập của người đó.
func TestSchedule_NguoiKhopIP(t *testing.T) {
	for i, r := range Schedule(kichBanAuthThu, 50, 10, 7, []string{"a", "b", "c", "d", "e", "f", "g"}) {
		if r.Nguoi != i%7 || r.IP != ipForIndex(r.Nguoi) {
			t.Fatalf("request %d: Nguoi=%d IP=%s, muốn Nguoi=%d IP=%s", i, r.Nguoi, r.IP, i%7, ipForIndex(i%7))
		}
	}
}

// Biến thể Auth mà người dùng ảo chưa có sub (subs thiếu hoặc rỗng) thì đếm
// theo IP: request đó đi không token, server trả 401 và không ZADD, nên đếm
// theo IP là chặt hơn mức cần, không bao giờ lỏng hơn.
func TestSchedule_BienTheAuth_ThieuSubThiTheoIP(t *testing.T) {
	a := Schedule(kichBanAuthThu, 250, 1000, 1, nil)
	b := Schedule(kichBanAuthThu, 250, 1000, 1, []string{""})
	if !reflect.DeepEqual(a, b) {
		t.Fatal("subs nil và subs rỗng phải cho cùng lịch")
	}
	lui := 0
	for _, r := range a {
		if r.At >= rateLimitWindow {
			lui++
		}
	}
	if lui != 150 {
		t.Errorf("%d request bị lùi quá 60s, muốn 150 (một IP, một path, ngưỡng 100)", lui)
	}
}

// products-list: route JWT, bucket (userId, path) — mọi biến thể query dồn
// vào hai path (có và không "/" cuối); slot khong-token đếm theo IP. Tham số
// khắc nghiệt (2 người chung MỘT tài khoản), tham số runbook (-rps 5, 20 tài
// khoản) và bậc cao nhất của đo tải (-chi-nang -rps 10) đều không vượt nhịp.
func TestSchedule_KichBanListing_KhongVuotNhip(t *testing.T) {
	sc, err := timKichBan("products-list", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	chung := []string{"sub-chung", "sub-chung"}
	kiemKhongVuotNhip(t, Schedule(sc, 5000, 500, 2, chung), chung)

	rieng := make([]string, 20)
	for i := range rieng {
		rieng[i] = "sub-" + ipForIndex(i)
	}
	kiemKhongVuotNhip(t, Schedule(sc, 300, 5, 20, rieng), rieng)
	kiemKhongVuotNhip(t, Schedule(Scenario{Variants: sc.ChiNang}, 600, 10, 20, rieng), rieng)
}

// products-detail: route JWT giới hạn theo (userId, path). Tham số khắc nghiệt
// (2 người dùng ảo chung MỘT tài khoản, rps cao, file -data chỉ 3 id nên path
// lặp dày) và tham số runbook (20 người, 20 tài khoản) đều không vượt nhịp
// theo (sub, path) lẫn (IP, path) của biến thể không token.
func TestSchedule_KichBanDetail_KhongVuotNhipTheoSub(t *testing.T) {
	sc, err := timKichBan("products-detail", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	chung := []string{"sub-chung", "sub-chung"}
	kiemKhongVuotNhip(t, Schedule(sc, 5000, 500, 2, chung), chung)

	rieng := make([]string, 20)
	for i := range rieng {
		rieng[i] = "sub-" + ipForIndex(i)
	}
	kiemKhongVuotNhip(t, Schedule(sc, 300, 2, 20, rieng), rieng)
}
