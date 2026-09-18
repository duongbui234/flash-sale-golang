package lifecycle

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

// TestShutdown_ChayDungThuTu3Pha chứng minh pha 1 chạy XONG HẾT trước khi
// pha 2 bắt đầu, và pha 2 xong hết trước khi pha 3 bắt đầu — không chỉ là
// "4 hook đều chạy".
//
// Để test này thực sự bắt được lỗi "các pha chạy song song thay vì tuần
// tự" (chứ không chỉ tình cờ đúng thứ tự nhờ lịch goroutine), ta cố ý gán
// độ trễ NGƯỢC theo pha: hook pha 1 (p1a) chậm hơn hook pha 2 (p2), và hook
// pha 2 (p2) chậm hơn hook pha 3 (p3). Với cài đặt ĐÚNG (tuần tự bằng
// WaitGroup), thứ tự luôn đúng bất kể độ trễ vì runPhase(pha sau) chỉ được
// GỌI sau khi runPhase(pha trước) trả về — quan hệ "happens-before" của
// chính luồng gọi hàm, không phụ thuộc thời gian ngủ. Với cài đặt SAI (các
// pha được phóng đi song song, không chờ nhau), hook nhanh của pha sau gần
// như chắc chắn ghi vào `order` trước hook chậm của pha trước, đảo thứ tự
// và bị assertion bên dưới bắt được.
func TestShutdown_ChayDungThuTu3Pha(t *testing.T) {
	var mu sync.Mutex
	var order []string
	rec := func(name string, delay time.Duration) func(context.Context) error {
		return func(context.Context) error {
			if delay > 0 {
				time.Sleep(delay)
			}
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
			return nil
		}
	}

	s := NewShutdown(slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.RegisterPhase3("p3", rec("p3", 0))
	s.RegisterPhase1("p1a", rec("p1a", 150*time.Millisecond))
	s.RegisterPhase2("p2", rec("p2", 75*time.Millisecond))
	s.RegisterPhase1("p1b", rec("p1b", 0))

	if err := s.Run(context.Background(), "TEST"); err != nil {
		t.Fatalf("Run lỗi: %v", err)
	}

	// Pha 1 chạy song song nên p1a/p1b có thể đổi chỗ nhau, nhưng CẢ HAI
	// phải xong trước p2, và p2 trước p3.
	if len(order) != 4 {
		t.Fatalf("chạy %d hook, muốn 4: %v", len(order), order)
	}
	idx := map[string]int{}
	for i, n := range order {
		idx[n] = i
	}
	if idx["p1a"] > idx["p2"] || idx["p1b"] > idx["p2"] || idx["p2"] > idx["p3"] {
		t.Errorf("sai thứ tự pha: %v", order)
	}
}

// TestShutdown_HookTreoKhongLamKetPhaVuotBudget chứng minh một hook THỰC SỰ
// bị bỏ rơi khi treo, chứ không chỉ là "Run() có trả về".
//
// Hook dưới đây phớt lờ ctx HOÀN TOÀN (dùng select{} chứ không select trên
// ctx.Done()) để mô phỏng đúng tình huống nguy hiểm nhất: một thư viện bên
// thứ ba không nhận context và có thể treo vô thời hạn. Nếu runPhase phải
// chờ hook này tự trả về (bug: chờ wg.Wait() vô điều kiện) thì Run sẽ không
// bao giờ trả về và test time out sau nhiều phút thay vì fail nhanh và rõ
// ràng — bản thân việc đó đã là bằng chứng hỏng.
//
// Cận dưới 1500ms (bên cạnh cận trên 3s) là phần thắt chặt so với bản gốc:
// nếu thiếu cận dưới, một cài đặt SAI khác — ví dụ quên gọi hook, hoặc bỏ
// qua budget mà trả về ngay lập tức — vẫn sẽ "pass" vì elapsed rất nhỏ vẫn
// < 3s. Cận dưới buộc Run phải thực sự đợi gần hết ngân sách 2s trước khi
// bỏ rơi hook, đúng như hành vi mong muốn.
func TestShutdown_HookTreoKhongLamKetPhaVuotBudget(t *testing.T) {
	s := NewShutdown(slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.RegisterPhase1("treo", func(ctx context.Context) error {
		select {} // cố ý không đọc ctx.Done() — mô phỏng hook treo thật sự
	})

	start := time.Now()
	_ = s.Run(context.Background(), "TEST")
	elapsed := time.Since(start)

	// Budget pha 1 là 2s; cho phép sai số 1s ở cận trên và 500ms ở cận dưới.
	if elapsed < 1500*time.Millisecond {
		t.Errorf("Run trả về sau %v — sớm hơn nhiều so với budget 2s, nghi ngờ budget không được áp dụng", elapsed)
	}
	if elapsed > 3*time.Second {
		t.Errorf("Run mất %v, budget pha 1 là 2s", elapsed)
	}
}

func TestReadiness_MacDinhSan_SauKhiFlipThiKhong(t *testing.T) {
	r := NewReadiness()
	if !r.IsReady() {
		t.Error("mặc định phải ready")
	}
	r.MarkNotReady()
	if r.IsReady() {
		t.Error("sau MarkNotReady phải không ready")
	}
}

func TestDrainTracker_ChoHetInflight(t *testing.T) {
	d := NewDrainTracker()
	d.Add("http")
	go func() {
		time.Sleep(50 * time.Millisecond)
		d.Done("http")
	}()
	if err := d.AwaitDrain(context.Background(), "http", time.Second); err != nil {
		t.Errorf("AwaitDrain lỗi: %v", err)
	}
}

// TestDrainTracker_TimeoutKhiKhongBaoGioXong chứng minh lỗi trả về ĐẾN TỪ
// việc hết hạn timeout, không phải từ một nguyên nhân khác. Nếu chỉ kiểm
// tra `err == nil`, một cài đặt luôn trả lỗi (bất kể trạng thái inflight)
// cũng sẽ làm test này pass mà không hề chứng minh cơ chế timeout hoạt
// động. Ràng buộc thời lượng dưới đây buộc lỗi phải xuất hiện SAU KHI đã
// chờ đủ (gần) 100ms đã đặt.
func TestDrainTracker_TimeoutKhiKhongBaoGioXong(t *testing.T) {
	d := NewDrainTracker()
	d.Add("mq-handler")

	start := time.Now()
	err := d.AwaitDrain(context.Background(), "mq-handler", 100*time.Millisecond)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("mong đợi lỗi timeout")
	}
	if elapsed < 100*time.Millisecond {
		t.Errorf("AwaitDrain trả lỗi sau %v — sớm hơn timeout 100ms đã đặt, nghi ngờ lỗi không đến từ timeout", elapsed)
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("AwaitDrain mất %v để phát hiện timeout 100ms — quá chậm", elapsed)
	}
}

// TestDrainTracker_CtxChaBiHuyThiTraLoiNgay chứng minh AwaitDrain tôn trọng
// việc hủy ctx CHA độc lập với timeout riêng của nó. timeout ở đây đặt rất
// dài (1 giờ) nên nếu hàm trả về nhanh, lý do CHỈ CÓ THỂ là ctx cha bị hủy
// — không phải trùng hợp với timeout hết hạn.
func TestDrainTracker_CtxChaBiHuyThiTraLoiNgay(t *testing.T) {
	d := NewDrainTracker()
	d.Add("outbox")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	err := d.AwaitDrain(ctx, "outbox", time.Hour)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("mong đợi lỗi khi ctx cha bị hủy")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("lỗi = %v, muốn context.Canceled (do ctx cha bị hủy)", err)
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("AwaitDrain mất %v để phản ứng với việc hủy ctx cha (hủy lúc ~30ms)", elapsed)
	}
}
