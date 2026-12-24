package mq

import (
	"context"
	"errors"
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
// nil khi broker đã ack message. Mỗi lúc chỉ một Publish dùng channel (outbox
// publish lần lượt từng event và chờ confirm từng cái — spec QĐ4-8); lượt
// được giữ bằng khoa (chờ lượt theo ctx, khác sync.Mutex).
type Publisher struct {
	conn *Conn
	// moKenh mở channel confirm mới; nil ⇒ moKenhAMQP. Test tráo bản giả.
	moKenh func() (kenhPhat, error)
	// daCoKetQua (nil ở production) chạy trên goroutine gửi ngay sau khi kết
	// quả đã vào kq: test biết chắc kết quả đã sẵn mà không phải ngủ.
	daCoKetQua func()

	moKhoa sync.Once
	khoa   chan struct{} // dung lượng 1: giữ lượt dùng ch
	ch     kenhPhat      // nil hoặc đã đóng ⇒ mở lại ở lần Publish kế
}

// kenhPhat là channel confirm mà Publisher gửi qua. phat gửi m rồi chờ
// confirm; boKenh = true khi channel không dùng tiếp được (lỗi gửi frame, hay
// ctx hết hạn lúc chờ confirm).
type kenhPhat interface {
	phat(ctx context.Context, m TinNhan) (boKenh bool, err error)
	IsClosed() bool
	Close() error
}

// NewPublisher dựng publisher mà KHÔNG chạm broker: channel confirm mở lười
// ở Publish đầu tiên. Broker đang đứt lúc boot vì thế không làm app dừng khởi
// động: như Nest, outbox publisher vẫn chạy và mỗi nhịp Publish trả
// ErrMatKetNoi (event về nhánh retry) cho tới khi supervise() nối lại.
func (c *Conn) NewPublisher() *Publisher {
	return &Publisher{conn: c}
}

// Connected như Conn.Connected: outbox kiểm trước khi publish, như Nest kiểm
// amqp.connected trước khi gọi breaker (outbox-publisher.service.ts:203-211).
func (p *Publisher) Connected() bool { return p.conn.Connected() }

// BiChan là Conn.BiChan của connection chung: broker đang chặn
// (connection.blocked). Outbox publisher đọc nó để bỏ qua nhịp (ID-042).
func (p *Publisher) BiChan() bool { return p.conn.BiChan() }

// ketQuaPhat là kết quả lượt gửi chạy trên goroutine riêng: ch là channel
// còn dùng được (nil ⇒ đã bỏ và đóng).
type ketQuaPhat struct {
	ch  kenhPhat
	err error
}

// Publish gửi m (persistent) và chờ broker confirm.
//
//   - connected=false ⇒ ErrMatKetNoi NGAY, không xếp hàng chờ nối lại. Khớp lý
//     do Nest kiểm amqp.connected trước khi publish (outbox-publisher.service.ts
//     :203-211): publish bị đệm khi mất kết nối sẽ treo transaction đang giữ
//     khoá dòng.
//   - Broker đang chặn connection (connection.blocked: memory/disk alarm) ⇒ lỗi
//     bọc ErrBiChan NGAY: không chờ lượt, không mở channel, không goroutine.
//     Publish đang chờ mà connection.blocked tới ⇒ trả lỗi đó ngay, như ctx
//     hết hạn (bỏ channel, goroutine gửi đóng nó khi lệnh treo về). Khác Nest
//     (lượt treo tới hết breaker timeout): ID-042.
//   - Broker nack, hoặc channel đóng khi đang chờ confirm (amqp091 đánh dấu mọi
//     confirm đang chờ là nack) ⇒ lỗi.
//   - ctx hết hạn ở BẤT KỲ đâu (chờ lượt, mở channel, ghi frame, chờ confirm)
//     ⇒ lỗi bọc ctx.Err() ngay. Lệnh ghi của amqp091 không nhìn ctx: khi
//     broker ngừng đọc socket (bị chặn, hay đường mạng treo) lệnh ghi treo tới
//     khi socket thông lại. Vì vậy mở channel và gửi chạy trên goroutine
//     riêng, Publish chọn giữa kết quả, ctx và tin bị chặn; bỏ cuộc ⇒ bỏ
//     channel (lần sau mở channel mới) và goroutine đóng channel cũ khi lệnh
//     treo về. Timeout do người gọi đặt (breaker rabbitmq-publish 2 s phía
//     outbox). Mỗi lần bỏ cuộc để lại một goroutine chờ socket, tới khi socket
//     thông hay connection đóng; với connection.blocked chỉ lượt đang chờ lúc
//     bị chặn để lại goroutine, các lượt sau trả ErrBiChan trước khi gửi.
func (p *Publisher) Publish(ctx context.Context, m TinNhan) error {
	if !p.conn.Connected() {
		return ErrMatKetNoi
	}
	khiChan, biChan, lyDo := p.conn.trangThaiChan()
	if biChan {
		return loiBiChan(m, lyDo)
	}
	if err := p.giuLuot(ctx, khiChan); err != nil {
		if errors.Is(err, ErrBiChan) {
			return loiBiChan(m, p.lyDoChan())
		}
		return fmt.Errorf("mq: chờ lượt publish %s/%s: %w", m.Exchange, m.RoutingKey, err)
	}
	defer p.traLuot()

	ch := p.ch
	if ch != nil && ch.IsClosed() {
		ch = nil
	}
	kq := make(chan ketQuaPhat, 1)
	daCo := p.daCoKetQua
	go func() {
		kq <- p.gui(ctx, ch, m)
		if daCo != nil {
			daCo()
		}
	}()
	select {
	case r := <-kq:
		p.ch = r.ch
		return r.err
	case <-ctx.Done():
		if r, ok := p.boCuoc(kq); ok {
			return r.err
		}
		return fmt.Errorf("mq: publish %s/%s: %w", m.Exchange, m.RoutingKey, ctx.Err())
	case <-khiChan:
		if r, ok := p.boCuoc(kq); ok {
			return r.err
		}
		return loiBiChan(m, p.lyDoChan())
	}
}

// boCuoc chạy khi ctx hết hạn hay connection bị chặn lúc lượt gửi còn chạy.
// Kết quả đã sẵn thì dùng nó (ok = true; select chọn ngẫu nhiên giữa các
// nhánh sẵn, publish broker đã confirm không bị báo là hỏng). Không thì bỏ
// channel và để goroutine đóng nó khi lệnh treo về.
func (p *Publisher) boCuoc(kq chan ketQuaPhat) (ketQuaPhat, bool) {
	select {
	case r := <-kq:
		p.ch = r.ch
		return r, true
	default:
	}
	p.ch = nil
	go func() {
		if r := <-kq; r.ch != nil {
			_ = r.ch.Close()
		}
	}()
	return ketQuaPhat{}, false
}

func (p *Publisher) lyDoChan() string {
	_, _, lyDo := p.conn.trangThaiChan()
	return lyDo
}

// loiBiChan: lỗi bọc ErrBiChan kèm lý do của broker ("low on memory"...),
// thành chuỗi trong log "AMQP publish failed for event …" của outbox.
func loiBiChan(m TinNhan, lyDo string) error {
	if lyDo == "" {
		return fmt.Errorf("mq: publish %s/%s: %w", m.Exchange, m.RoutingKey, ErrBiChan)
	}
	return fmt.Errorf("mq: publish %s/%s: %w: %s", m.Exchange, m.RoutingKey, ErrBiChan, lyDo)
}

// gui (goroutine riêng, không chạm field của p ngoài moKenh): mở channel nếu
// ch nil, gửi m và chờ confirm.
func (p *Publisher) gui(ctx context.Context, ch kenhPhat, m TinNhan) ketQuaPhat {
	if ch == nil {
		mo := p.moKenh
		if mo == nil {
			mo = p.moKenhAMQP
		}
		c, err := mo()
		if err != nil {
			return ketQuaPhat{err: err}
		}
		ch = c
	}
	bo, err := ch.phat(ctx, m)
	if bo {
		_ = ch.Close()
		return ketQuaPhat{err: err}
	}
	return ketQuaPhat{ch: ch, err: err}
}

func (p *Publisher) khoiTaoKhoa() {
	p.moKhoa.Do(func() { p.khoa = make(chan struct{}, 1) })
}

// giuLuot chờ lượt dùng channel, dừng theo ctx hay khi connection bị chặn
// (khiChan đóng ⇒ ErrBiChan).
func (p *Publisher) giuLuot(ctx context.Context, khiChan <-chan struct{}) error {
	p.khoiTaoKhoa()
	select {
	case p.khoa <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-khiChan:
		return ErrBiChan
	}
}

func (p *Publisher) traLuot() { <-p.khoa }

// Close đóng channel của publisher (connection do Conn giữ).
func (p *Publisher) Close() error {
	p.khoiTaoKhoa()
	p.khoa <- struct{}{}
	defer p.traLuot()
	if p.ch == nil {
		return nil
	}
	err := p.ch.Close()
	p.ch = nil
	return err
}

// moKenhAMQP mở channel mới trên connection hiện tại (vd connection vừa được
// supervise() nối lại), khai lại topology (KhaiTopology) rồi bật confirm.
// Khai lại ở MỌI lần mở channel như Golevelup chạy lại setupInitChannel trên
// channel mới của amqp-connection-manager: broker mất definitions thì publish
// đầu tiên sau khi nối lại đã có exchange, không 404. Lỗi khai ⇒ đóng channel,
// Publish trả lỗi (event về nhánh retry), lần sau mở channel mới thử lại.
func (p *Publisher) moKenhAMQP() (kenhPhat, error) {
	ch, err := p.conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := KhaiTopology(ch); err != nil {
		_ = ch.Close()
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		return nil, fmt.Errorf("mq: bật confirm: %w", err)
	}
	return kenhAMQP{ch}, nil
}

// kenhAMQP là kenhPhat trên *amqp.Channel thật.
type kenhAMQP struct{ *amqp.Channel }

func (k kenhAMQP) phat(ctx context.Context, m TinNhan) (bool, error) {
	dc, err := k.PublishWithDeferredConfirmWithContext(ctx, m.Exchange, m.RoutingKey, false, false, ThuocTinh(m))
	if err != nil {
		return true, fmt.Errorf("mq: publish %s/%s: %w", m.Exchange, m.RoutingKey, err)
	}
	ack, err := dc.WaitContext(ctx)
	if err != nil {
		// ctx hết hạn khi chờ confirm: confirm muộn của channel này không còn
		// ai chờ ⇒ bỏ channel.
		return true, fmt.Errorf("mq: chờ confirm %s/%s: %w", m.Exchange, m.RoutingKey, err)
	}
	if !ack {
		return false, fmt.Errorf("mq: broker nack %s/%s (message %s)", m.Exchange, m.RoutingKey, m.MessageID)
	}
	return false, nil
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
