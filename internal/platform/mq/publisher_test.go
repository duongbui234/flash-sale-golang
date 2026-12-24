package mq

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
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

	p := &Publisher{conn: m, ch: kenhAMQP{&amqp.Channel{}}} // channel rỗng: chạm vào là panic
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

// kenhGia là kenhPhat giả: phat chạy hamPhat (nil ⇒ thành công), đếm Close.
type kenhGia struct {
	hamPhat func(ctx context.Context) (bool, error)
	mu      sync.Mutex
	dong    int
}

func (k *kenhGia) phat(ctx context.Context, _ TinNhan) (bool, error) {
	if k.hamPhat == nil {
		return false, nil
	}
	return k.hamPhat(ctx)
}
func (k *kenhGia) IsClosed() bool { return false }
func (k *kenhGia) Close() error {
	k.mu.Lock()
	k.dong++
	k.mu.Unlock()
	return nil
}
func (k *kenhGia) soLanDong() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.dong
}

// publisherSong dựng Publisher trên Conn giả đang connected, mở kênh bằng moKenh.
func publisherSong(t *testing.T, moKenh func() (kenhPhat, error)) *Publisher {
	t.Helper()
	conn := newFakeAmqpConn()
	m := newTestConn(t, func(string) (amqpConn, error) { return conn, nil }, time.Hour)
	t.Cleanup(func() { _ = m.Close() })
	p := m.NewPublisher()
	p.moKenh = moKenh
	return p
}

// TestPublish_KenhTreo_TraLoiTheoCtx (T2 hoãn (b)(c)): broker ngừng đọc
// socket (connection.blocked) ⇒ lệnh ghi publish treo, không nhìn ctx.
// Publish vẫn trả lỗi đúng lúc ctx hết hạn (timeout 2 s của breaker
// rabbitmq-publish có hiệu lực), bỏ kênh, và đóng kênh cũ khi lệnh ghi treo
// cuối cùng cũng về.
func TestPublish_KenhTreo_TraLoiTheoCtx(t *testing.T) {
	nha := make(chan struct{})
	k := &kenhGia{hamPhat: func(context.Context) (bool, error) { <-nha; return false, nil }}
	p := publisherSong(t, func() (kenhPhat, error) { return k, nil })

	ctx, huy := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer huy()
	batDau := time.Now()
	err := p.Publish(ctx, TinNhan{Exchange: "e", RoutingKey: "k"})
	troi := time.Since(batDau)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Publish lỗi = %v, muốn bọc context.DeadlineExceeded", err)
	}
	if troi > 500*time.Millisecond {
		t.Errorf("Publish mất %v, muốn trả ngay khi ctx hết hạn (50ms)", troi)
	}
	if p.ch != nil {
		t.Errorf("hết hạn ctx phải bỏ kênh (p.ch = nil)")
	}
	if n := k.soLanDong(); n != 0 {
		t.Errorf("kênh đóng %d lần khi lệnh ghi còn treo, muốn 0", n)
	}
	close(nha)
	han := time.Now().Add(time.Second)
	for k.soLanDong() == 0 && time.Now().Before(han) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := k.soLanDong(); n != 1 {
		t.Fatalf("kênh cũ đóng %d lần sau khi lệnh ghi về, muốn 1", n)
	}
}

// TestPublish_MoKenhTreo_TraLoiTheoCtx: mở kênh (channel.open, confirm.select)
// cũng là lệnh tới broker, cũng phải theo ctx.
func TestPublish_MoKenhTreo_TraLoiTheoCtx(t *testing.T) {
	nha := make(chan struct{})
	defer close(nha)
	p := publisherSong(t, func() (kenhPhat, error) { <-nha; return nil, errors.New("muộn") })
	ctx, huy := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer huy()
	if err := p.Publish(ctx, TinNhan{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Publish lỗi = %v, muốn bọc context.DeadlineExceeded", err)
	}
}

// TestPublish_ChoLuot_TheoCtx: Publish khác đang giữ lượt (mutex của bản cũ
// không nhìn ctx) ⇒ lần chờ lượt cũng dừng theo ctx.
func TestPublish_ChoLuot_TheoCtx(t *testing.T) {
	nha := make(chan struct{})
	vao := make(chan struct{})
	k := &kenhGia{hamPhat: func(context.Context) (bool, error) { close(vao); <-nha; return false, nil }}
	p := publisherSong(t, func() (kenhPhat, error) { return k, nil })
	go func() { _ = p.Publish(context.Background(), TinNhan{}) }() // giữ lượt tới khi nha đóng
	<-vao
	ctx, huy := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer huy()
	err := p.Publish(ctx, TinNhan{})
	close(nha)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Publish lỗi = %v, muốn bọc context.DeadlineExceeded", err)
	}
}

// TestPublish_KetQuaKenh: nack ⇒ lỗi, giữ kênh; lỗi gửi ⇒ lỗi, bỏ và đóng
// kênh; thành công ⇒ nil, dùng lại kênh (không mở lại).
func TestPublish_KetQuaKenh(t *testing.T) {
	var lanMo int
	var hanh func(context.Context) (bool, error)
	k := &kenhGia{hamPhat: func(ctx context.Context) (bool, error) { return hanh(ctx) }}
	p := publisherSong(t, func() (kenhPhat, error) { lanMo++; return k, nil })

	hanh = func(context.Context) (bool, error) { return false, nil }
	if err := p.Publish(context.Background(), TinNhan{}); err != nil {
		t.Fatalf("thành công: %v", err)
	}
	hanh = func(context.Context) (bool, error) { return false, errors.New("nack") }
	if err := p.Publish(context.Background(), TinNhan{}); err == nil || p.ch == nil {
		t.Fatalf("nack: lỗi %v, kênh %v; muốn lỗi và giữ kênh", err, p.ch)
	}
	if lanMo != 1 {
		t.Fatalf("mở kênh %d lần, muốn 1 (dùng lại)", lanMo)
	}
	hanh = func(context.Context) (bool, error) { return true, errors.New("gửi hỏng") }
	if err := p.Publish(context.Background(), TinNhan{}); err == nil || p.ch != nil || k.soLanDong() != 1 {
		t.Fatalf("lỗi gửi: lỗi %v, kênh %v, đóng %d; muốn lỗi, bỏ kênh, đóng 1", err, p.ch, k.soLanDong())
	}
}

// ctxCungSan là context mà lần gọi Done() thứ hai trở đi (select chờ kết quả
// của Publish; lần đầu là giuLuot) chỉ trả sau khi kết quả của lượt gửi đã
// vào kq (seam daCoKetQua đóng coKetQua), và trả channel đã đóng: kết quả và
// ctx.Done() cùng sẵn khi select chạy.
type ctxCungSan struct {
	context.Context
	lanGoi   atomic.Int32
	coKetQua chan struct{}
	mo, dong chan struct{}
}

func (c *ctxCungSan) Done() <-chan struct{} {
	if c.lanGoi.Add(1) == 1 {
		return c.mo
	}
	<-c.coKetQua
	return c.dong
}

func (c *ctxCungSan) Err() error {
	if c.lanGoi.Load() >= 2 {
		return context.Canceled
	}
	return nil
}

// TestPublish_KetQuaVaCtxCungSan: broker đã confirm đúng lúc ctx hết hạn ⇒
// Publish trả nil và giữ kênh (select không được chọn nhánh ctx khi kết quả
// đã sẵn). Lặp nhiều lần vì select chọn ngẫu nhiên giữa các nhánh sẵn sàng.
func TestPublish_KetQuaVaCtxCungSan(t *testing.T) {
	var coKetQua chan struct{}
	k := &kenhGia{hamPhat: func(context.Context) (bool, error) { return false, nil }}
	p := publisherSong(t, func() (kenhPhat, error) { return k, nil })
	p.daCoKetQua = func() { close(coKetQua) }
	dong := make(chan struct{})
	close(dong)
	for i := 0; i < 100; i++ {
		coKetQua = make(chan struct{})
		ctx := &ctxCungSan{Context: context.Background(), coKetQua: coKetQua, mo: make(chan struct{}), dong: dong}
		if err := p.Publish(ctx, TinNhan{}); err != nil {
			t.Fatalf("lần %d: Publish = %v, muốn nil (broker đã confirm)", i, err)
		}
		if p.ch == nil {
			t.Fatalf("lần %d: kênh bị bỏ dù publish thành công", i)
		}
	}
	if n := k.soLanDong(); n != 0 {
		t.Fatalf("kênh đóng %d lần, muốn 0", n)
	}
}

// publisherConnGia như publisherSong nhưng trả cả connection giả để test kích
// connection.blocked.
func publisherConnGia(t *testing.T, moKenh func() (kenhPhat, error)) (*Publisher, *fakeAmqpConn, *Conn) {
	t.Helper()
	conn := newFakeAmqpConn()
	m := newTestConn(t, func(string) (amqpConn, error) { return conn, nil }, time.Hour)
	t.Cleanup(func() { _ = m.Close() })
	p := m.NewPublisher()
	p.moKenh = moKenh
	return p, conn, m
}

// TestPublish_BiChan_TraLoiNgay: broker đang chặn connection (memory/disk
// alarm) ⇒ Publish trả ErrBiChan ngay: không chờ lượt, không mở channel,
// không chạy goroutine gửi (runbook 5.9: trước đây mỗi lần treo tới breaker
// timeout và giữ 2 goroutine, 1 channel id tới khi bỏ alarm). Bỏ chặn ⇒
// publish đi lại bình thường.
func TestPublish_BiChan_TraLoiNgay(t *testing.T) {
	var lanMo atomic.Int32
	k := &kenhGia{}
	p, conn, m := publisherConnGia(t, func() (kenhPhat, error) { lanMo.Add(1); return k, nil })

	if p.BiChan() {
		t.Fatal("Publisher.BiChan true trước connection.blocked")
	}
	conn.simulateBlocked(true, "low on memory")
	choDieuKien(t, "BiChan", m.BiChan)
	if !p.BiChan() {
		t.Fatal("Publisher.BiChan false khi Conn bị chặn (outbox publisher đọc cờ này để bỏ qua nhịp)")
	}

	g0 := runtime.NumGoroutine()
	batDau := time.Now()
	for i := 0; i < 200; i++ {
		err := p.Publish(context.Background(), TinNhan{Exchange: "product.events", RoutingKey: "product.updated"})
		if !errors.Is(err, ErrBiChan) {
			t.Fatalf("lần %d: Publish lỗi = %v, muốn ErrBiChan", i, err)
		}
		if i == 0 && !strings.Contains(err.Error(), "low on memory") {
			t.Errorf("lỗi %q không mang lý do của broker", err)
		}
	}
	if troi := time.Since(batDau); troi > 200*time.Millisecond {
		t.Errorf("200 publish bị chặn mất %v, muốn trả ngay", troi)
	}
	if n := lanMo.Load(); n != 0 {
		t.Errorf("mở channel %d lần khi bị chặn, muốn 0", n)
	}
	if tang := runtime.NumGoroutine() - g0; tang > 2 {
		t.Errorf("goroutine tăng %d sau 200 publish bị chặn, muốn ≈ 0", tang)
	}

	conn.simulateBlocked(false, "")
	choDieuKien(t, "bỏ chặn", func() bool { return !m.BiChan() })
	if p.BiChan() {
		t.Fatal("Publisher.BiChan true sau connection.unblocked")
	}
	if err := p.Publish(context.Background(), TinNhan{}); err != nil {
		t.Fatalf("publish sau khi bỏ chặn: %v", err)
	}
	if n := lanMo.Load(); n != 1 {
		t.Errorf("mở channel %d lần sau khi bỏ chặn, muốn 1", n)
	}
}

// TestPublish_DangChoThiBiChan_TraLoiNgay: publish đang chờ (broker đã ngừng
// đọc socket) thì connection.blocked tới ⇒ Publish trả ErrBiChan ngay, không
// đợi ctx (breaker timeout), bỏ channel và đóng nó khi lệnh ghi treo về.
func TestPublish_DangChoThiBiChan_TraLoiNgay(t *testing.T) {
	nha := make(chan struct{})
	vao := make(chan struct{})
	k := &kenhGia{hamPhat: func(context.Context) (bool, error) { close(vao); <-nha; return false, nil }}
	p, conn, _ := publisherConnGia(t, func() (kenhPhat, error) { return k, nil })

	loi := make(chan error, 1)
	go func() { loi <- p.Publish(context.Background(), TinNhan{Exchange: "e", RoutingKey: "k"}) }()
	<-vao
	conn.simulateBlocked(true, "low on memory")
	select {
	case err := <-loi:
		if !errors.Is(err, ErrBiChan) {
			t.Fatalf("Publish lỗi = %v, muốn ErrBiChan", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Publish không trả sau connection.blocked")
	}
	if p.ch != nil {
		t.Errorf("bị chặn giữa chừng phải bỏ kênh (p.ch = nil)")
	}
	if n := k.soLanDong(); n != 0 {
		t.Errorf("kênh đóng %d lần khi lệnh ghi còn treo, muốn 0", n)
	}
	close(nha)
	choDieuKien(t, "kênh cũ đóng sau khi lệnh ghi về", func() bool { return k.soLanDong() == 1 })
}
