package payment

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
)

// soLanThu, choThuLai: attempts 3, backoff mũ từ 1 s của job mock-confirm.
const (
	soLanThu  = 3
	choThuLai = time.Second
)

// mockTuDong tự xác nhận payment MOCK sau một khoảng trễ, thay hàng đợi BullMQ
// mock-payment-confirm. Hẹn chỉ nằm trong bộ nhớ: tiến trình khởi động lại thì
// mất, payment đó do cron payment-expiry đóng (ID-046).
type mockTuDong struct {
	wh        xuLyIPN
	cong      provider.Mock
	tre       time.Duration
	tyLeHong  float64
	ngauNhien func() float64
	now       func() time.Time
	log       *slog.Logger

	chay sync.WaitGroup
	mu   sync.Mutex
	hen  map[uuid.UUID]*time.Timer // nil: đang chạy
}

// Hen hẹn một IPN cho payment id; đang có hẹn thì bỏ qua (jobId của BullMQ).
func (m *mockTuDong) Hen(id uuid.UUID, soTien, maGD string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, co := m.hen[id]; co {
		return
	}
	m.hen[id] = nil
	m.chay.Add(1)
	gui := func() {
		defer m.chay.Done()
		m.mu.Lock()
		m.hen[id] = nil
		m.mu.Unlock()
		m.gui(id, soTien, maGD)
		m.mu.Lock()
		delete(m.hen, id)
		m.mu.Unlock()
	}
	if m.tre <= 0 {
		go gui()
		return
	}
	m.hen[id] = time.AfterFunc(m.tre, gui)
}

func (m *mockTuDong) gui(id uuid.UUID, soTien, maGD string) {
	ctx := context.Background()
	for lan := range soLanThu {
		if lan > 0 {
			time.Sleep(choThuLai << (lan - 1))
		}
		err := m.motLuot(ctx, id, soTien, maGD)
		if err == nil {
			return
		}
		m.log.ErrorContext(ctx, "Mock confirm failed", slog.String("paymentId", id.String()), slog.Int("lan", lan+1), slog.Any("err", err))
	}
}

// motLuot dựng một IPN rồi đưa cho webhook. Hẹn giờ chạy ngoài mọi request nên
// không có middleware nào bắt panic: panic ở đây là một lượt hỏng.
func (m *mockTuDong) motLuot(ctx context.Context, id uuid.UUID, soTien, maGD string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("payment: panic %T khi tự xác nhận: %s", r, debug.Stack())
		}
	}()
	than, err := m.cong.IPNTuDong(id.String(), maGD, soTien, m.tyLeHong, m.ngauNhien, m.now())
	if err != nil {
		return err
	}
	_, err = m.wh.XuLy(ctx, congMock, than)
	return err
}

// Cho huỷ các hẹn chưa tới và chờ lượt đang chạy. Gọi ở pha 2 của lifecycle,
// sau khi mọi request đã xong.
func (m *mockTuDong) Cho(ctx context.Context) error {
	m.mu.Lock()
	for id, h := range m.hen {
		if h != nil && h.Stop() {
			delete(m.hen, id)
			m.chay.Done()
		}
	}
	m.mu.Unlock()
	xong := make(chan struct{})
	go func() { m.chay.Wait(); close(xong) }()
	select {
	case <-xong:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
