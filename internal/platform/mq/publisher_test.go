package mq

import (
	"context"
	"errors"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// connMatKetNoi dựng một *Conn đang ở trạng thái mất kết nối (connected=false)
// mà không cần broker: cờ connected mặc định false, không có connection nào.
func connMatKetNoi() *Conn {
	return &Conn{url: "test", stop: make(chan struct{})}
}

// TestPublish_MatKetNoi_TraLoiNgay (Review Focus 2): broker mất kết nối giữa
// nhịp publisher ⇒ Publish trả ErrMatKetNoi NGAY, không xếp hàng chờ nối lại
// (khớp outbox-publisher.service.ts:208 — Nest kiểm amqp.connected trước khi
// publish để transaction đang giữ khoá dòng không bị treo).
func TestPublish_MatKetNoi_TraLoiNgay(t *testing.T) {
	p := &Publisher{conn: connMatKetNoi()}

	batDau := time.Now()
	err := p.Publish(context.Background(), TinNhan{
		Exchange: "product.events", RoutingKey: "product.created",
		Body: []byte(`{}`), MessageID: "1", Type: "product.created",
		Timestamp: time.Unix(1_766_000_000, 0),
	})
	troi := time.Since(batDau)

	if !errors.Is(err, ErrMatKetNoi) {
		t.Fatalf("Publish lỗi = %v, muốn ErrMatKetNoi", err)
	}
	if troi >= 50*time.Millisecond {
		t.Errorf("Publish mất %v, muốn < 50ms (trả lỗi ngay)", troi)
	}
}

// TestPublish_MatKetNoiSauKhiMoKenh: publisher đã có channel nhưng connection
// đứt sau đó (connected=false) ⇒ vẫn trả ErrMatKetNoi ngay, không chạm channel.
func TestPublish_MatKetNoiSauKhiMoKenh(t *testing.T) {
	conn := newFakeAmqpConn()
	m := newTestConn(t, func(string) (amqpConn, error) { return conn, nil }, time.Hour)
	defer m.Close()
	m.connected.Store(false)

	p := &Publisher{conn: m, ch: &amqp.Channel{}} // channel rỗng: chạm vào là panic
	if err := p.Publish(context.Background(), TinNhan{}); !errors.Is(err, ErrMatKetNoi) {
		t.Fatalf("Publish lỗi = %v, muốn ErrMatKetNoi", err)
	}
}

// TestNewPublisher_MatKetNoi_KhongLoi: tạo publisher khi chưa nối được KHÔNG
// lỗi (Nest vẫn chạy và thử lại ở nhịp sau): channel chưa mở, Publish trả
// ErrMatKetNoi cho tới khi connection sống lại.
func TestNewPublisher_MatKetNoi_KhongLoi(t *testing.T) {
	p := connMatKetNoi().NewPublisher()
	if p == nil {
		t.Fatal("NewPublisher = nil")
	}
	if p.ch != nil {
		t.Errorf("NewPublisher đã mở channel, muốn mở lười ở Publish đầu")
	}
	if err := p.Publish(context.Background(), TinNhan{}); !errors.Is(err, ErrMatKetNoi) {
		t.Fatalf("Publish lỗi = %v, muốn ErrMatKetNoi", err)
	}
}

// TestNewPublisher_MoKenhOPublishDau: NewPublisher không chạm broker; Publish
// đầu tiên khi connection sống mới mở channel (connection giả từ chối mở
// channel ⇒ Publish trả nguyên lỗi đó).
func TestNewPublisher_MoKenhOPublishDau(t *testing.T) {
	conn := newFakeAmqpConn()
	conn.loiChannel = errors.New("channel_max")
	m := newTestConn(t, func(string) (amqpConn, error) { return conn, nil }, time.Hour)
	defer m.Close()

	p := m.NewPublisher()
	if p.ch != nil {
		t.Fatalf("NewPublisher đã mở channel, muốn mở lười")
	}
	err := p.Publish(context.Background(), TinNhan{})
	if err == nil || err.Error() != "channel_max" {
		t.Fatalf("Publish lỗi = %v, muốn nguyên lỗi mở channel channel_max", err)
	}
}

// TestChannel_MatKetNoi: Conn.Channel() khi connected=false ⇒ ErrMatKetNoi.
func TestChannel_MatKetNoi(t *testing.T) {
	if _, err := connMatKetNoi().Channel(); !errors.Is(err, ErrMatKetNoi) {
		t.Fatalf("Channel lỗi = %v, muốn ErrMatKetNoi", err)
	}
}

// TestChannel_LoiMoKenhTraNguyen: connection còn sống nhưng broker từ chối mở
// channel ⇒ trả nguyên lỗi đó (không đội lốt ErrMatKetNoi).
func TestChannel_LoiMoKenhTraNguyen(t *testing.T) {
	conn := newFakeAmqpConn()
	conn.loiChannel = errors.New("channel_max")
	m := newTestConn(t, func(string) (amqpConn, error) { return conn, nil }, time.Hour)
	defer m.Close()

	_, err := m.Channel()
	if err == nil || errors.Is(err, ErrMatKetNoi) || err.Error() != "channel_max" {
		t.Fatalf("Channel lỗi = %v, muốn nguyên lỗi channel_max", err)
	}
}

// TestTinNhan_ThuocTinh: thuộc tính AMQP khớp cái Nest gửi
// (outbox-publisher.service.ts:230-240 qua AmqpConnection.publish của
// @golevelup/nestjs-rabbitmq 9.1.2).
//
// ContentType: Golevelup 9.1.2 (lib/amqp/connection.js, publish) tuần tự hoá
// payload bằng serializer mặc định `Buffer.from(JSON.stringify(value))` rồi
// gọi channel.publish với options của caller trộn defaultPublishOptions
// (MessagingModule không đặt) — KHÔNG đặt contentType. amqplib 0.10.9
// (lib/api_args.js) chỉ ghi `contentType: options.contentType` ⇒ undefined ⇒
// message Nest không có content-type. Go giữ đúng thế: ContentType rỗng.
func TestTinNhan_ThuocTinh(t *testing.T) {
	headers := amqp.Table{
		"x-aggregate-type": "Product",
		"x-aggregate-id":   "42",
		"x-event-id":       "1001",
	}
	m := TinNhan{
		Exchange:   "product.events",
		RoutingKey: "product.created",
		Body:       []byte(`{"id":"42"}`),
		MessageID:  "1001",
		Type:       "product.created",
		Timestamp:  time.Date(2026, 12, 20, 1, 2, 3, 987_654_321, time.FixedZone("ICT", 7*3600)),
		Headers:    headers,
	}

	got := ThuocTinh(m)

	if got.DeliveryMode != 2 { // amqp.Persistent
		t.Errorf("DeliveryMode = %d, muốn 2 (persistent)", got.DeliveryMode)
	}
	if got.MessageId != "1001" {
		t.Errorf("MessageId = %q, muốn 1001", got.MessageId)
	}
	if got.Type != "product.created" {
		t.Errorf("Type = %q, muốn product.created", got.Type)
	}
	// Nest: Math.floor(Date.now()/1000) — giây Unix, bỏ phần lẻ.
	if want := time.Unix(m.Timestamp.Unix(), 0); !got.Timestamp.Equal(want) || got.Timestamp.Nanosecond() != 0 {
		t.Errorf("Timestamp = %v, muốn %v (cắt giây)", got.Timestamp, want)
	}
	if got.ContentType != "" {
		t.Errorf("ContentType = %q, muốn rỗng (Golevelup 9.1.2 không đặt content-type)", got.ContentType)
	}
	if got.ContentEncoding != "" || got.CorrelationId != "" || got.ReplyTo != "" || got.Expiration != "" || got.Priority != 0 || got.AppId != "" || got.UserId != "" {
		t.Errorf("thuộc tính thừa: %+v", got)
	}
	if string(got.Body) != `{"id":"42"}` {
		t.Errorf("Body = %s", got.Body)
	}
	if len(got.Headers) != 3 {
		t.Fatalf("Headers = %v, muốn đúng 3 header", got.Headers)
	}
	for k, v := range headers {
		if got.Headers[k] != v {
			t.Errorf("Headers[%q] = %v, muốn %v", k, got.Headers[k], v)
		}
	}
}
