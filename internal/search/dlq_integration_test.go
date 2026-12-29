package search

// Phát lại DLQ trên RabbitMQ thật, vhost tạm (test/testmq).

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/test/testmq"
)

type boDLQ struct {
	t    *testing.T
	url  string
	ch   *amqp.Channel
	nhan string // hàng nhận bản phát lại
}

// moBoDLQ khai topology của app và một hàng nhận mọi tin của product-view.events.
func moBoDLQ(t *testing.T) *boDLQ {
	t.Helper()
	b := &boDLQ{t: t, url: testmq.VHost(t), nhan: "nhan"}
	c, err := amqp.Dial(b.url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if b.ch, err = c.Channel(); err != nil {
		t.Fatal(err)
	}
	if err := mq.KhaiTopology(b.ch); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ch.QueueDeclare(b.nhan, true, false, false, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.ch.QueueBind(b.nhan, "#", "product-view.events", false, nil); err != nil {
		t.Fatal(err)
	}
	return b
}

// napDLQ đưa n tin vào DLQ bằng đường thật: vào một hàng có DLX rồi bị từ chối,
// nên tin mang x-death do broker ghi.
func (b *boDLQ) napDLQ(n int) {
	b.t.Helper()
	const nguon = "nguon"
	if _, err := b.ch.QueueDeclare(nguon, true, false, false, false, amqp.Table{"x-dead-letter-exchange": "product-view.events.dlx"}); err != nil {
		b.t.Fatal(err)
	}
	if err := b.ch.Confirm(false); err != nil {
		b.t.Fatal(err)
	}
	for i := range n {
		dc, err := b.ch.PublishWithDeferredConfirm("", nguon, false, false, amqp.Publishing{
			Body: []byte(`{"productId":"p"}`), MessageId: fmt.Sprintf("m-%03d", i), DeliveryMode: amqp.Persistent,
			Headers: amqp.Table{"x-event-id": fmt.Sprintf("e-%03d", i)},
		})
		if err != nil || !dc.Wait() {
			b.t.Fatalf("nạp DLQ: %v", err)
		}
		m, co, err := b.ch.Get(nguon, false)
		if err != nil || !co || m.Nack(false, false) != nil {
			b.t.Fatalf("nạp DLQ: từ chối tin %d: %v", i, err)
		}
	}
	for han := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		q, err := b.ch.QueueDeclarePassive(hangDLQ, true, false, false, false, nil)
		if err != nil || time.Now().After(han) {
			b.t.Fatalf("nạp DLQ: có %d tin, %v", q.Messages, err)
		}
		if q.Messages == n {
			return
		}
	}
}

// layHet rút sạch hàng q.
func (b *boDLQ) layHet(q string) []amqp.Delivery {
	b.t.Helper()
	var ds []amqp.Delivery
	for {
		d, co, err := b.ch.Get(q, true)
		if err != nil {
			b.t.Fatal(err)
		}
		if !co {
			return ds
		}
		ds = append(ds, d)
	}
}

func dlqTren(t *testing.T, url string) *dlq {
	t.Helper()
	c, err := mq.NoiURL(url, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return moiDLQ(c, time.Now, slog.New(slog.DiscardHandler))
}

func TestDLQ_BrokerThat_PhatLaiTungDot100(t *testing.T) {
	b := moBoDLQ(t)
	b.napDLQ(103)
	d := dlqTren(t, b.url)
	ctx := context.Background()
	kiem := func(muonReplayed, muonCon int) {
		t.Helper()
		replayed, failed, err := d.PhatLai(ctx)
		if err != nil || replayed != muonReplayed || failed != 0 {
			t.Fatalf("PhatLai = %d, %d, %v; muốn %d, 0", replayed, failed, err, muonReplayed)
		}
		if n, err := d.SoTin(ctx); err != nil || n != muonCon {
			t.Fatalf("SoTin = %d, %v; muốn %d", n, err, muonCon)
		}
	}
	kiem(100, 3)
	kiem(3, 0)
	kiem(0, 0)
	ds := b.layHet(b.nhan)
	if len(ds) != 103 {
		t.Fatalf("nhận %d tin phát lại, muốn 103", len(ds))
	}
	m := ds[102]
	chet, _ := m.Headers["x-death"].([]any)
	if m.MessageId != "m-102" || m.Headers["x-event-id"] != "e-102" || len(chet) != 1 || m.Type != "product-view.updated" ||
		m.RoutingKey != "product-view.updated" || m.DeliveryMode != amqp.Persistent || time.Since(m.Timestamp) > time.Minute {
		t.Errorf("tin phát lại = %+v", m)
	}
}

// cauTCP chuyển tiếp tới broker và cắt được mọi kết nối đang mở.
type cauTCP struct {
	mu   sync.Mutex
	noi  []net.Conn
	dich string
}

func (c *cauTCP) cat() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range c.noi {
		_ = n.Close()
	}
	c.noi = nil
}

func moCau(t *testing.T, raw string) (*cauTCP, string) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &cauTCP{dich: u.Host}
	t.Cleanup(func() { _ = l.Close(); c.cat() })
	go func() {
		for {
			a, err := l.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", c.dich)
			if err != nil {
				_ = a.Close()
				continue
			}
			c.mu.Lock()
			c.noi = append(c.noi, a, b)
			c.mu.Unlock()
			go func() { _, _ = io.Copy(a, b); _ = a.Close() }()
			go func() { _, _ = io.Copy(b, a); _ = b.Close() }()
		}
	}()
	u.Host = l.Addr().String()
	return c, u.String()
}

// phatRoiCat cắt kết nối ngay sau lần phát thứ n: broker đã nhận bản phát lại,
// DLQ chưa nhận Ack.
type phatRoiCat struct {
	phatTin
	n   int
	cat func()
}

func (p *phatRoiCat) Publish(ctx context.Context, m mq.TinNhan) error {
	err := p.phatTin.Publish(ctx, m)
	if p.n--; p.n == 0 {
		p.cat()
	}
	return err
}

func TestDLQ_BrokerThat_DutGiuaChung_KhongMatTin(t *testing.T) {
	b := moBoDLQ(t)
	b.napDLQ(20)
	cau, url := moCau(t, b.url)
	d := dlqTren(t, url)
	d.phat = &phatRoiCat{phatTin: d.phat, n: 5, cat: cau.cat}

	batDau := time.Now()
	if _, _, err := d.PhatLai(context.Background()); err == nil || maLoi(err) != 500 {
		t.Errorf("lỗi = %v, muốn 500", err)
	}
	if troi := time.Since(batDau); troi > 5*time.Second {
		t.Errorf("trả lỗi sau %v, muốn ngay", troi)
	}
	// Broker trả tin chưa Ack về DLQ khi thấy kết nối đứt.
	co := map[string]bool{}
	for _, m := range b.layHet(b.nhan) {
		co[m.MessageId] = true
	}
	if len(co) != 5 {
		t.Errorf("đã phát lại %d tin, muốn 5", len(co))
	}
	for han := time.Now().Add(10 * time.Second); len(co) < 20 && time.Now().Before(han); time.Sleep(50 * time.Millisecond) {
		for _, m := range b.layHet(hangDLQ) {
			co[m.MessageId] = true
		}
	}
	if len(co) != 20 {
		t.Errorf("còn %d tin khác nhau ở DLQ và bản phát lại, muốn đủ 20", len(co))
	}
}
