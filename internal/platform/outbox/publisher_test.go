package outbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
)

// TestExchangeCua: mọi aggregateType của OUTBOX_AGGREGATE_TYPES (Nest
// 475ac71, outbox/constants/outbox-aggregate-types.ts) theo
// AGGREGATE_EXCHANGE_MAP; loại lạ ⇒ orders.events.
func TestExchangeCua(t *testing.T) {
	ca := map[string]string{
		"ProductReview": "review.events", "Product": "review.events",
		"Order": "orders.events", "Payment": "orders.events", "Shop": "orders.events", "RefundRequest": "orders.events",
		"ProductWrite": "product.events", "Inventory": "inventory.events",
		"FlashSaleItem": "flash_sale.events", "FlashSaleCampaign": "flash_sale.events", "FlashSaleOrder": "orders.events",
		"SearchSync": "search.events", "ProductView": "product-view.events",
		"LoaiLa": "orders.events", "": "orders.events", "product": "orders.events",
	}
	for vao, muon := range ca {
		if got := ExchangeCua(vao); got != muon {
			t.Errorf("ExchangeCua(%q) = %q, muốn %q", vao, got, muon)
		}
	}
	if len(bangExchange) != 13 {
		t.Errorf("bảng có %d loại, Nest có 13", len(bangExchange))
	}
}

// TestCauHinhBreaker: cfg.targets['rabbitmq-publish'] của resilience.config.ts
// (baseDefaults + timeout 2000, ngưỡng lỗi 30, volume 10, resetTimeout 15000)
// cộng số bucket mặc định của opossum; timeout và ngưỡng lỗi lấy từ env
// RESILIENCE_RABBITMQ_PUBLISH_* (số lẻ được), ≤ 0 là mặc định.
func TestCauHinhBreaker(t *testing.T) {
	muon := breaker.Config{Ten: "rabbitmq-publish", Timeout: 2 * time.Second, NguongLoiPhanTram: 30, NguongLuot: 10,
		CuaSo: 10 * time.Second, SoBucket: 10, ThoiGianMo: 15 * time.Second}
	if got := CauHinhBreaker(0, 0); got != muon {
		t.Fatalf("CauHinhBreaker(0, 0) = %+v, muốn %+v", got, muon)
	}
	if got := CauHinhBreaker(2000, 30); got != muon {
		t.Fatalf("CauHinhBreaker(2000, 30) = %+v, muốn %+v", got, muon)
	}
	ghiDe := muon
	ghiDe.Timeout, ghiDe.NguongLoiPhanTram = 2500500*time.Microsecond, 12.5
	if got := CauHinhBreaker(2500.5, 12.5); got != ghiDe {
		t.Fatalf("CauHinhBreaker(2500.5, 12.5) = %+v, muốn %+v", got, ghiDe)
	}
}

// TestCoTheThuLai: isRetryable của error-classifier.ts cho lỗi phía AMQP.
func TestCoTheThuLai(t *testing.T) {
	ca := []struct {
		err  error
		muon bool
	}{
		{nil, false},
		{breaker.ErrOpen, false},
		{errors.New("message nacked"), false},
		{errors.New("mq: broker nack e/k (message 1)"), false},
		{context.Canceled, false},
		{fmt.Errorf("mq: publish e/k: %w", context.Canceled), false},
		{fmt.Errorf("x: %w", syscall.ECONNRESET), true},
		{fmt.Errorf("x: %w", syscall.ECONNREFUSED), true},
		{fmt.Errorf("x: %w", syscall.ETIMEDOUT), true},
		{&net.DNSError{Err: "no such host", Name: "rabbit", IsNotFound: true}, true},
		{os.ErrDeadlineExceeded, true},
		{errors.New("Connection Timeout"), true},
		// ID-042: broker chặn connection ⇒ một lượt, không thử lại (Nest: lượt
		// đầu treo tới hết breaker timeout nên cũng không có lượt thứ hai),
		// kể cả khi lý do của broker có chữ "timeout".
		{fmt.Errorf("mq: publish e/k: %w (low on memory)", mq.ErrBiChan), false},
		{fmt.Errorf("mq: publish e/k: %w (timeout)", mq.ErrBiChan), false},
	}
	for _, c := range ca {
		if got := coTheThuLai(c.err); got != c.muon {
			t.Errorf("coTheThuLai(%v) = %v, muốn %v", c.err, got, c.muon)
		}
	}
}

// TestThuLai: 3 lần thử, chờ full jitter min(2000, 200·2^(n−1)) ms giữa các
// lần; lỗi không retryable ⇒ dừng ngay; thành công giữa chừng ⇒ nil.
func TestThuLai(t *testing.T) {
	var cho []time.Duration
	p := &Publisher{log: logIm(), ngauNhien: func() float64 { return 0.5 },
		ngu: func(_ context.Context, d time.Duration) error { cho = append(cho, d); return nil }}

	lan := 0
	loiMang := fmt.Errorf("x: %w", syscall.ECONNRESET)
	err := p.thuLai(context.Background(), func(context.Context) error { lan++; return loiMang })
	if !errors.Is(err, syscall.ECONNRESET) || lan != 3 {
		t.Fatalf("hết lượt: lỗi %v sau %d lần, muốn lỗi cuối sau 3 lần", err, lan)
	}
	if len(cho) != 2 || cho[0] != 100*time.Millisecond || cho[1] != 200*time.Millisecond {
		t.Fatalf("chờ %v, muốn [100ms 200ms] (0.5 × 200, 0.5 × 400)", cho)
	}

	lan, cho = 0, nil
	err = p.thuLai(context.Background(), func(context.Context) error { lan++; return errors.New("message nacked") })
	if err == nil || lan != 1 || len(cho) != 0 {
		t.Fatalf("không retryable: lỗi %v, %d lần, chờ %v; muốn 1 lần, không chờ", err, lan, cho)
	}

	lan = 0
	err = p.thuLai(context.Background(), func(context.Context) error {
		lan++
		if lan < 2 {
			return loiMang
		}
		return nil
	})
	if err != nil || lan != 2 {
		t.Fatalf("thành công lần 2: lỗi %v, %d lần", err, lan)
	}
}

func TestDoTre_TranMaxDelay(t *testing.T) {
	for lan, muon := range map[int]time.Duration{1: 200 * time.Millisecond, 2: 400 * time.Millisecond,
		4: 1600 * time.Millisecond, 5: 2 * time.Second, 10: 2 * time.Second} {
		if got := doTre(lan, 1); got != muon {
			t.Errorf("doTre(%d, 1) = %v, muốn %v", lan, got, muon)
		}
	}
}
