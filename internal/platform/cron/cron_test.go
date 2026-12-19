package cron

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
)

func logIm() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// bufKhoa: bytes.Buffer an toàn khi job ghi log từ goroutine khác.
type bufKhoa struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *bufKhoa) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *bufKhoa) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func gioVN(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	return loc
}

func moc(s string) time.Time {
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return v
}

// cho đợi f đúng trong hạn, không ngủ cố định.
func doiDen(t *testing.T, han time.Duration, f func() bool, mo string) {
	t.Helper()
	het := time.Now().Add(han)
	for !f() {
		if time.Now().After(het) {
			t.Fatalf("quá %v chưa thấy: %s", han, mo)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestJob_LichGioVN: '0 2 * * *' của Nest (= "0 0 2 * * *") theo
// Asia/Ho_Chi_Minh chạy 02:00 giờ VN = 19:00Z ngày hôm trước. Đồng hồ giả: tính
// Next từ mốc cố định, không ngủ. Mốc vào ở múi nào cũng ra cùng thời điểm.
func TestJob_LichGioVN(t *testing.T) {
	vn := gioVN(t)
	s, loc, err := lich(Job{Ten: "search-popular", BieuThuc: "0 0 2 * * *", Loc: vn})
	if err != nil {
		t.Fatal(err)
	}
	if loc != vn {
		t.Fatalf("loc = %v, muốn Asia/Ho_Chi_Minh", loc)
	}
	for _, vao := range []time.Time{moc("2026-12-19T18:30:00Z"), moc("2026-12-19T18:30:00Z").In(vn),
		moc("2026-12-19T18:30:00Z").In(time.FixedZone("x", -7*3600))} {
		if got, muon := s.Next(vao), moc("2026-12-19T19:00:00Z"); !got.Equal(muon) {
			t.Errorf("Next(%v) = %v, muốn %v", vao, got.UTC(), muon)
		}
	}
	// Đúng 19:00Z ⇒ nhịp kế là 19:00Z ngày sau; 19:00:01Z cũng vậy.
	for _, vao := range []string{"2026-12-19T19:00:00Z", "2026-12-19T19:00:01Z"} {
		if got, muon := s.Next(moc(vao)), moc("2026-12-20T19:00:00Z"); !got.Equal(muon) {
			t.Errorf("Next(%s) = %v, muốn %v", vao, got.UTC(), muon)
		}
	}
}

// TestJob_BieuThucNest: bốn biểu thức Nest đổi sang 6 trường cho đúng nhịp kế.
func TestJob_BieuThucNest(t *testing.T) {
	vn := gioVN(t)
	for _, tc := range []struct {
		ten, bieuThuc string
		loc           *time.Location
		tu, muon      string
	}{
		{"EVERY_SECOND", "* * * * * *", nil, "2026-12-19T10:20:30.400Z", "2026-12-19T10:20:31Z"},
		{"EVERY_HOUR", "0 0 * * * *", nil, "2026-12-19T10:20:30Z", "2026-12-19T11:00:00Z"},
		{"EVERY_HOUR dung moc", "0 0 * * * *", nil, "2026-12-19T11:00:00Z", "2026-12-19T12:00:00Z"},
		// '0 1 1 * *' giờ VN: 01:00 ngày 1 = 18:00Z ngày cuối tháng trước
		// (biên đổi tháng, Review Focus 3 của plan).
		{"0 1 1 * * VN", "0 0 1 1 * *", vn, "2026-12-15T00:00:00Z", "2026-12-31T18:00:00Z"},
		{"0 1 1 * * VN qua moc", "0 0 1 1 * *", vn, "2026-12-31T18:00:00Z", "2027-01-31T18:00:00Z"},
		{"0 2 * * * VN", "0 0 2 * * *", vn, "2026-12-19T19:00:00Z", "2026-12-20T19:00:00Z"},
	} {
		s, _, err := lich(Job{Ten: tc.ten, BieuThuc: tc.bieuThuc, Loc: tc.loc})
		if err != nil {
			t.Fatalf("%s: %v", tc.ten, err)
		}
		if got := s.Next(moc(tc.tu)); !got.Equal(moc(tc.muon)) {
			t.Errorf("%s: Next(%s) = %v, muốn %s", tc.ten, tc.tu, got.UTC(), tc.muon)
		}
	}
}

// TestJob_LocNil_UTC: Loc nil ⇒ UTC, không theo time.Local của máy.
func TestJob_LocNil_UTC(t *testing.T) {
	s, loc, err := lich(Job{Ten: "x", BieuThuc: "0 0 2 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	if loc != time.UTC {
		t.Fatalf("loc = %v, muốn UTC", loc)
	}
	if got, muon := s.Next(moc("2026-12-19T18:30:00Z").In(gioVN(t))), moc("2026-12-20T02:00:00Z"); !got.Equal(muon) {
		t.Errorf("Next = %v, muốn %v", got.UTC(), muon)
	}
}

// TestJob_BieuThucHong_ChayLoi: biểu thức 5 trường (thiếu giây) hay rác ⇒
// Chay trả lỗi nêu tên job, app không khởi động.
func TestJob_BieuThucHong_ChayLoi(t *testing.T) {
	for _, bt := range []string{"0 2 * * *", "rac"} {
		w := NewWorker(Job{Ten: "search-popular", BieuThuc: bt, Chay: func(context.Context) {}},
			lifecycle.NewDrainTracker(), logIm())
		err := w.Chay(context.Background())
		if err == nil || !strings.Contains(err.Error(), "search-popular") {
			t.Errorf("%q: Chay = %v, muốn lỗi nêu tên job", bt, err)
		}
	}
}

// TestJob_DungThiKhongNhipMoi: sau Dung (và Cho) không còn nhịp nào chạy.
func TestJob_DungThiKhongNhipMoi(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	w := NewWorker(Job{Ten: "t-dung", BieuThuc: "* * * * * *", Chay: func(context.Context) { n.Add(1) }},
		lifecycle.NewDrainTracker(), logIm())
	if w.Ten != "t-dung" {
		t.Fatalf("Ten = %q", w.Ten)
	}
	if err := w.Chay(context.Background()); err != nil {
		t.Fatal(err)
	}
	doiDen(t, 3*time.Second, func() bool { return n.Load() >= 1 }, "nhịp đầu")
	if err := w.Dung(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := w.Cho(context.Background()); err != nil {
		t.Fatal(err)
	}
	truoc := n.Load()
	time.Sleep(1300 * time.Millisecond) // > một nhịp giây
	if sau := n.Load(); sau != truoc {
		t.Fatalf("sau Dung còn %d nhịp mới", sau-truoc)
	}
	if err := w.Dung(context.Background()); err != nil { // gọi lại được
		t.Fatal(err)
	}
}

// TestJob_ChoDoiNhipDangChay: Cho chỉ về khi nhịp đang chạy xong; drain nguồn
// "cron:"+Ten về 0.
func TestJob_ChoDoiNhipDangChay(t *testing.T) {
	t.Parallel()
	drain := lifecycle.NewDrainTracker()
	batDau, nha := make(chan struct{}), make(chan struct{})
	var mot sync.Once
	w := NewWorker(Job{Ten: "t-cho", BieuThuc: "* * * * * *", Chay: func(context.Context) {
		mot.Do(func() { close(batDau) })
		<-nha
	}}, drain, logIm())
	if err := w.Chay(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-batDau:
	case <-time.After(3 * time.Second):
		t.Fatal("quá 3s chưa có nhịp")
	}
	if err := w.Dung(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Nhịp còn giữ ⇒ drain "cron:t-cho" chưa về 0.
	ctxNgan, huy := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer huy()
	if err := drain.AwaitDrain(ctxNgan, "cron:t-cho", time.Second); err == nil {
		t.Fatal("drain cron:t-cho về 0 khi nhịp còn chạy")
	}
	xong := make(chan error, 1)
	go func() { xong <- w.Cho(context.Background()) }()
	select {
	case err := <-xong:
		t.Fatalf("Cho về sớm (%v) khi nhịp còn chạy", err)
	case <-time.After(200 * time.Millisecond):
	}
	close(nha)
	select {
	case err := <-xong:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Cho không về sau khi nhịp xong")
	}
}

// TestJob_ChongNhip_BoQua: nhịp trước chưa xong ⇒ nhịp tới bị bỏ
// (SkipIfStillRunning), không chạy chồng.
func TestJob_ChongNhip_BoQua(t *testing.T) {
	t.Parallel()
	var n, dangChay, chongToiDa atomic.Int32
	nha := make(chan struct{})
	w := NewWorker(Job{Ten: "t-chong", BieuThuc: "* * * * * *", Chay: func(context.Context) {
		n.Add(1)
		if c := dangChay.Add(1); c > chongToiDa.Load() {
			chongToiDa.Store(c)
		}
		defer dangChay.Add(-1)
		<-nha
	}}, lifecycle.NewDrainTracker(), logIm())
	if err := w.Chay(context.Background()); err != nil {
		t.Fatal(err)
	}
	doiDen(t, 3*time.Second, func() bool { return n.Load() >= 1 }, "nhịp đầu")
	time.Sleep(2200 * time.Millisecond) // ≥ 2 nhịp giây bị bỏ
	if got := n.Load(); got != 1 {
		t.Fatalf("số nhịp đã chạy = %d khi nhịp đầu chưa xong, muốn 1", got)
	}
	close(nha)
	doiDen(t, 3*time.Second, func() bool { return n.Load() >= 2 }, "nhịp chạy lại sau khi nhịp đầu xong")
	_ = w.Dung(context.Background())
	if err := w.Cho(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := chongToiDa.Load(); c != 1 {
		t.Fatalf("chạy chồng %d nhịp", c)
	}
}

// TestJob_Panic_KhongSapNhipSauVanChay: nhịp panic ⇒ log Error, tiến trình
// sống, nhịp sau vẫn chạy (recover nằm trong SkipIfStillRunning nên token
// không mất), drain không kẹt.
func TestJob_Panic_KhongSapNhipSauVanChay(t *testing.T) {
	t.Parallel()
	var buf bufKhoa
	var n atomic.Int32
	w := NewWorker(Job{Ten: "t-panic", BieuThuc: "* * * * * *", Chay: func(context.Context) {
		if n.Add(1) == 1 {
			panic("bùm")
		}
	}}, lifecycle.NewDrainTracker(), slog.New(slog.NewTextHandler(&buf, nil)))
	if err := w.Chay(context.Background()); err != nil {
		t.Fatal(err)
	}
	doiDen(t, 4*time.Second, func() bool { return n.Load() >= 2 }, "nhịp sau nhịp panic")
	_ = w.Dung(context.Background())
	ctx, huy := context.WithTimeout(context.Background(), 2*time.Second)
	defer huy()
	if err := w.Cho(ctx); err != nil {
		t.Fatalf("Cho sau panic: %v", err)
	}
	log := buf.String()
	for _, can := range []string{"level=ERROR", "cron: nhịp panic", "cron=t-panic", "panic=string", "stack="} {
		if !strings.Contains(log, can) {
			t.Errorf("log thiếu %q:\n%s", can, log)
		}
	}
	if strings.Contains(log, "bùm") {
		t.Errorf("log trích giá trị panic:\n%s", log)
	}
}

// TestJob_ChoKhongChay: Cho khi chưa Chay (worker tắt trước khi khởi động) về
// ngay.
func TestJob_ChoKhongChay(t *testing.T) {
	w := NewWorker(Job{Ten: "t-chua", BieuThuc: "* * * * * *", Chay: func(context.Context) {}},
		lifecycle.NewDrainTracker(), logIm())
	ctx, huy := context.WithTimeout(context.Background(), time.Second)
	defer huy()
	if err := w.Cho(ctx); err != nil {
		t.Fatal(err)
	}
	// Đã Dung ⇒ Chay không khởi động lịch.
	if err := w.Chay(context.Background()); err != nil {
		t.Fatal(err)
	}
}
