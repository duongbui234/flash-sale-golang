package mq

import (
	"context"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// TinNhan là một message publish lên exchange, mang đúng các thuộc tính
// outbox publisher của Nest đặt (outbox-publisher.service.ts:230-240).
type TinNhan struct {
	Exchange, RoutingKey string
	Body                 []byte // đã tuần tự hoá sẵn (JSON) — Publisher không đụng tới
	MessageID, Type      string
	Timestamp            time.Time  // ghi giây Unix (Nest: Math.floor(Date.now()/1000))
	Headers              amqp.Table // x-aggregate-type, x-aggregate-id, x-event-id
}

// Publisher publish trên một channel riêng ở chế độ confirm: Publish chỉ trả
// nil khi broker đã ack message. Mutex tuần tự hoá Publish (outbox publish lần
// lượt từng event và chờ confirm từng cái — spec QĐ4-8) và việc mở lại channel
// sau khi connection được nối lại.
type Publisher struct {
	conn *Conn

	mu sync.Mutex
	ch *amqp.Channel // nil hoặc đã đóng ⇒ mở lại ở lần Publish kế
}

// NewPublisher dựng publisher mà KHÔNG chạm broker: channel confirm mở lười
// ở Publish đầu tiên (kenh). Broker đang đứt lúc boot vì thế không làm app
// dừng khởi động: như Nest, outbox publisher vẫn chạy và mỗi nhịp Publish trả
// ErrMatKetNoi (event về nhánh retry) cho tới khi supervise() nối lại.
func (c *Conn) NewPublisher() *Publisher {
	return &Publisher{conn: c}
}

// Publish gửi m (persistent) và chờ broker confirm.
//
//   - connected=false ⇒ ErrMatKetNoi NGAY, không xếp hàng chờ nối lại. Khớp lý
//     do Nest kiểm amqp.connected trước khi publish (outbox-publisher.service.ts
//     :203-211): publish bị đệm khi mất kết nối sẽ treo transaction đang giữ
//     khoá dòng.
//   - Broker nack, hoặc channel đóng khi đang chờ confirm (amqp091 đánh dấu mọi
//     confirm đang chờ là nack) ⇒ lỗi.
//   - ctx hết hạn khi đang chờ confirm ⇒ ctx.Err(). Timeout do người gọi đặt
//     (breaker rabbitmq-publish phía outbox).
func (p *Publisher) Publish(ctx context.Context, m TinNhan) error {
	if !p.conn.Connected() {
		return ErrMatKetNoi
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	ch, err := p.kenh()
	if err != nil {
		return err
	}
	dc, err := ch.PublishWithDeferredConfirmWithContext(ctx, m.Exchange, m.RoutingKey, false, false, ThuocTinh(m))
	if err != nil {
		p.boKenh()
		return fmt.Errorf("mq: publish %s/%s: %w", m.Exchange, m.RoutingKey, err)
	}
	ack, err := dc.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("mq: chờ confirm %s/%s: %w", m.Exchange, m.RoutingKey, err)
	}
	if !ack {
		return fmt.Errorf("mq: broker nack %s/%s (message %s)", m.Exchange, m.RoutingKey, m.MessageID)
	}
	return nil
}

// Close đóng channel của publisher (connection do Conn giữ).
func (p *Publisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ch == nil {
		return nil
	}
	err := p.ch.Close()
	p.ch = nil
	return err
}

// kenh trả channel confirm hiện tại, mở lại nếu chưa có hoặc đã đóng (vd
// connection vừa được supervise() nối lại). Gọi khi đang giữ p.mu.
func (p *Publisher) kenh() (*amqp.Channel, error) {
	if p.ch != nil && !p.ch.IsClosed() {
		return p.ch, nil
	}
	ch, err := p.conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		return nil, fmt.Errorf("mq: bật confirm: %w", err)
	}
	p.ch = ch
	return ch, nil
}

// boKenh bỏ channel hiện tại sau lỗi publish để lần sau mở channel mới.
func (p *Publisher) boKenh() {
	if p.ch != nil {
		_ = p.ch.Close()
		p.ch = nil
	}
}

// ThuocTinh dựng amqp.Publishing đúng như message Nest gửi qua
// AmqpConnection.publish của @golevelup/nestjs-rabbitmq 9.1.2: persistent
// (deliveryMode 2), messageId, type, timestamp giây Unix, headers nguyên.
// KHÔNG đặt ContentType: Golevelup 9.1.2 không đặt content-type (xem
// TestTinNhan_ThuocTinh). Xuất ra để bộ ghi AMQP của replay
// (test/shadow/replaydiff.GhiAMQP) ghi đúng thuộc tính gửi đi.
func ThuocTinh(m TinNhan) amqp.Publishing {
	return amqp.Publishing{
		Headers:      m.Headers,
		DeliveryMode: amqp.Persistent,
		MessageId:    m.MessageID,
		Timestamp:    time.Unix(m.Timestamp.Unix(), 0),
		Type:         m.Type,
		Body:         m.Body,
	}
}
