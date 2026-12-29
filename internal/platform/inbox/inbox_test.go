package inbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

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

// kenhGhi là kenhConsume ghi tên lời gọi theo thứ tự (không cần broker);
// loiExchange: ExchangeDeclare trả lỗi.
type kenhGhi struct {
	goi         []string
	loiExchange bool
}

func (k *kenhGhi) ExchangeDeclare(name, _ string, _, _, _, _ bool, _ amqp.Table) error {
	k.goi = append(k.goi, "exchange "+name)
	if k.loiExchange {
		return errors.New("lỗi giả")
	}
	return nil
}

func (k *kenhGhi) QueueDeclare(name string, _, _, _, _ bool, _ amqp.Table) (amqp.Queue, error) {
	k.goi = append(k.goi, "queue "+name)
	return amqp.Queue{Name: name}, nil
}

func (k *kenhGhi) QueueBind(name, key, exchange string, _ bool, _ amqp.Table) error {
	k.goi = append(k.goi, "bind "+name+" "+key+" "+exchange)
	return nil
}

func (k *kenhGhi) Qos(n, _ int, _ bool) error {
	k.goi = append(k.goi, fmt.Sprintf("qos %d", n))
	return nil
}

func (k *kenhGhi) Consume(queue, tag string, _, _, _, _ bool, _ amqp.Table) (<-chan amqp.Delivery, error) {
	k.goi = append(k.goi, "consume "+queue+" "+tag)
	return make(chan amqp.Delivery), nil
}

// khaiVaConsume: lần đăng ký đầu (topology đã khai lúc boot) chỉ Qos, khai
// queue, bind, Consume; đăng ký lại thì khai lại đủ topology chung
// (mq.KhaiTopology: exchange, DLQ, binding DLQ) TRƯỚC queue và bind của
// consumer, như setupInitChannel của Golevelup chạy trước setup subscriber
// trên channel mới sau khi nối lại. Khai lỗi ⇒ dừng, không Consume.
func TestKhaiVaConsume_DangKyLaiKhaiTopologyTruoc(t *testing.T) {
	c := Consumer{Queue: "review.aggregation.created.q", Exchange: "review.events", RoutingKey: "review.created"}
	consumer := []string{
		"queue review.aggregation.created.q",
		"bind review.aggregation.created.q review.created review.events",
		"consume review.aggregation.created.q tag",
	}

	k := &kenhGhi{}
	if _, err := khaiVaConsume(k, c, "tag", false); err != nil {
		t.Fatal(err)
	}
	if muon := append([]string{"qos 10"}, consumer...); !slices.Equal(k.goi, muon) {
		t.Errorf("lần đầu: %q, muốn %q", k.goi, muon)
	}

	muon := []string{"qos 10"}
	for _, e := range mq.Exchanges {
		muon = append(muon, "exchange "+e.Ten)
	}
	for _, q := range mq.DLQs {
		muon = append(muon, "queue "+q.Ten)
	}
	for _, b := range mq.DLQBindings {
		muon = append(muon, "bind "+b.Queue+" "+b.RoutingKey+" "+b.Exchange)
	}
	muon = append(muon, consumer...)
	k = &kenhGhi{}
	if _, err := khaiVaConsume(k, c, "tag", true); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(k.goi, muon) {
		t.Errorf("đăng ký lại: %q\nmuốn %q", k.goi, muon)
	}

	k = &kenhGhi{loiExchange: true}
	if _, err := khaiVaConsume(k, c, "tag", true); err == nil {
		t.Fatal("khai topology lỗi mà khaiVaConsume không lỗi")
	}
	if slices.ContainsFunc(k.goi, func(s string) bool { return strings.HasPrefix(s, "consume") }) {
		t.Errorf("khai lỗi mà vẫn Consume: %q", k.goi)
	}
}

// Cho mà chưa Dung (pha 1 hết hạn vì basic.cancel của worker trước treo, nên
// Dung của worker này chưa được gọi) ⇒ Cho Dung trước, như cron: vòng nhận
// thoát và Cho về, thay vì consume tiếp suốt pha 2 rồi hết hạn.
func TestCho_ChuaDung_DungTruoc(t *testing.T) {
	w := &chayNgam{ten: "x", nguon: "consumer:x", drain: lifecycle.NewDrainTracker(),
		dung: make(chan struct{}), kenh: map[string]*amqp.Channel{}}
	w.vong.Add(1)
	go func() { <-w.dung; w.vong.Done() }() // vòng nhận chỉ thoát khi Dung
	ctx, huy := context.WithTimeout(context.Background(), 2*time.Second)
	defer huy()
	if err := w.cho(ctx); err != nil {
		t.Fatalf("Cho chưa Dung = %v, muốn nil (Dung trước rồi chờ)", err)
	}
	select {
	case <-w.dung:
	default:
		t.Fatal("Cho xong mà dung chưa đóng")
	}
	if err := w.dungNhan(ctx); err != nil {
		t.Fatalf("Dung sau Cho = %v, muốn nil (gọi lại được)", err)
	}
}

// RoutingKeyCua: header x-routing-key là chuỗi thì thắng (kể cả chuỗi rỗng, vì
// `??` của Nest chỉ rơi xuống khi vắng), không thì lấy khoá của delivery.
func TestRoutingKeyCua(t *testing.T) {
	for _, c := range []struct {
		ten  string
		m    TinNhanDen
		want string
	}{
		{"không header", TinNhanDen{RoutingKey: "order.paid"}, "order.paid"},
		{"header chuỗi thắng", TinNhanDen{RoutingKey: "order.paid", Headers: amqp.Table{"x-routing-key": "order.shipped"}}, "order.shipped"},
		{"header chuỗi rỗng vẫn thắng", TinNhanDen{RoutingKey: "order.paid", Headers: amqp.Table{"x-routing-key": ""}}, ""},
		{"header số thì bỏ", TinNhanDen{RoutingKey: "order.paid", Headers: amqp.Table{"x-routing-key": int64(1)}}, "order.paid"},
		{"không gì cả", TinNhanDen{}, ""},
	} {
		t.Run(c.ten, func(t *testing.T) {
			if got := RoutingKeyCua(c.m); got != c.want {
				t.Errorf("RoutingKeyCua = %q, muốn %q", got, c.want)
			}
		})
	}
}

// RoutingKeys khác rỗng ⇒ bind từng khoá theo thứ tự, trước Consume, thay
// RoutingKey.
func TestKhaiVaConsume_NhieuKhoa(t *testing.T) {
	k := &kenhGhi{}
	c := Consumer{Queue: "q", Exchange: "orders.events", RoutingKeys: []string{"order.placed", "order.paid"}}
	if _, err := khaiVaConsume(k, c, "tag", false); err != nil {
		t.Fatal(err)
	}
	muon := []string{"qos 10", "queue q", "bind q order.placed orders.events", "bind q order.paid orders.events", "consume q tag"}
	if !slices.Equal(k.goi, muon) {
		t.Errorf("%q, muốn %q", k.goi, muon)
	}
}
