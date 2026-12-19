package inbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// TestEventID chép luật base-consumer.ts:75-80: header x-event-id là chuỗi
// thì thắng; không phải chuỗi thì bỏ, dùng messageId; cả hai rỗng ⇒ không có.
func TestEventID(t *testing.T) {
	cases := []struct {
		ten    string
		m      TinNhanDen
		want   string
		wantOK bool
	}{
		{"header chuỗi thắng MessageID", TinNhanDen{MessageID: "m1", Headers: amqp.Table{"x-event-id": "h1"}}, "h1", true},
		{"header không phải chuỗi ⇒ MessageID", TinNhanDen{MessageID: "m1", Headers: amqp.Table{"x-event-id": int64(42)}}, "m1", true},
		{"header []byte không phải chuỗi ⇒ MessageID", TinNhanDen{MessageID: "m1", Headers: amqp.Table{"x-event-id": []byte("h1")}}, "m1", true},
		{"không header ⇒ MessageID", TinNhanDen{MessageID: "m1"}, "m1", true},
		{"cả hai rỗng", TinNhanDen{}, "", false},
		{"header không phải chuỗi, không MessageID", TinNhanDen{Headers: amqp.Table{"x-event-id": int32(1)}}, "", false},
		// `??` của Nest chỉ rơi xuống khi undefined: header chuỗi rỗng vẫn là
		// eventId, rồi `if (!eventId)` coi rỗng là không có ⇒ không khử trùng.
		{"header chuỗi rỗng ⇒ không có", TinNhanDen{MessageID: "m1", Headers: amqp.Table{"x-event-id": ""}}, "", false},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			got, ok := EventID(c.m)
			if got != c.want || ok != c.wantOK {
				t.Fatalf("EventID = (%q, %v), muốn (%q, %v)", got, ok, c.want, c.wantOK)
			}
		})
	}
}

// Đường không cần broker của NewWorker: connection đứt ⇒ Chay trả lỗi ngay
// (fail-fast), rồi Dung/Cho vẫn gọi được và trả về ngay. Đường subscribe/
// cancel thật kiểm ở bộ RabbitMQ thật (Task 13).
func TestNewWorker_MatKetNoi_ChayTraLoi(t *testing.T) {
	ctx := context.Background()
	w := NewWorker("review-aggregation", &mq.Conn{}, nil,
		[]Consumer{{TenNest: "review.aggregation", Queue: "q"}}, pg.HanTx{}, lifecycle.NewDrainTracker(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if w.Ten != "review-aggregation" {
		t.Fatalf("Ten = %q", w.Ten)
	}
	if err := w.Chay(ctx); !errors.Is(err, mq.ErrMatKetNoi) {
		t.Fatalf("Chay = %v, muốn bọc mq.ErrMatKetNoi", err)
	}
	if err := w.Dung(ctx); err != nil {
		t.Fatalf("Dung = %v", err)
	}
	if err := w.Cho(ctx); err != nil {
		t.Fatalf("Cho = %v", err)
	}
}
