package mq

import (
	"errors"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// fakeAmqpConn giả lập amqpConn: không cần broker thật, cho phép test kích
// hoạt "đứt kết nối" bằng cách gọi simulateDrop().
type fakeAmqpConn struct {
	mu        sync.Mutex
	receivers []chan *amqp.Error
	closed    bool

	loiChannel error // lỗi Channel() trả về; nil ⇒ errFakeKhongCoKenh
}

// errFakeKhongCoKenh: connection giả không mở được *amqp.Channel thật (cần
// broker) — test publisher chỉ đi các nhánh không cần channel.
var errFakeKhongCoKenh = errors.New("fakeAmqpConn: không có channel thật")

func (f *fakeAmqpConn) Channel() (*amqp.Channel, error) {
	if f.loiChannel != nil {
		return nil, f.loiChannel
	}
	return nil, errFakeKhongCoKenh
}

func newFakeAmqpConn() *fakeAmqpConn { return &fakeAmqpConn{} }

func (f *fakeAmqpConn) NotifyClose(receiver chan *amqp.Error) chan *amqp.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		close(receiver)
		return receiver
	}
	f.receivers = append(f.receivers, receiver)
	return receiver
}

func (f *fakeAmqpConn) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil
	}
	f.closed = true
	for _, r := range f.receivers {
		close(r)
	}
	return nil
}

// simulateDrop giả lập broker/network làm đứt connection. Từ góc nhìn của
// supervise() (chỉ quan sát qua NotifyClose), một connection bị broker đóng
// và một connection bị Close() gọi trực tiếp là không phân biệt được — cả
// hai đều đóng receiver channel.
func (f *fakeAmqpConn) simulateDrop() { _ = f.Close() }

// newTestConn dựng một *Conn dùng dialFunc giả (KHÔNG dial() thật, không cần
// RabbitMQ chạy), rồi tự dial() lần đầu và khởi động supervise() — mô phỏng
// đúng những gì New() làm, chỉ khác nguồn dial. reconnectInterval là field
// riêng của từng Conn (không phải biến toàn cục) nên set thẳng ở đây không
// thể đụng tới goroutine của Conn khác, kể cả goroutine sót lại từ test
// trước chưa kịp thoát.
func newTestConn(t *testing.T, dialFunc func(string) (amqpConn, error), reconnectInterval time.Duration) *Conn {
	t.Helper()
	m := &Conn{
		url:               "test",
		dialFunc:          dialFunc,
		reconnectInterval: reconnectInterval,
		stop:              make(chan struct{}),
	}
	if err := m.dial(); err != nil {
		t.Fatalf("dial ban đầu lỗi: %v", err)
	}
	go m.supervise()
	return m
}

// TestClose_GoiHaiLanKhongPanic chứng minh Close() gọi hai lần không panic.
// close() trên một channel đã đóng luôn panic — đây là cách duy nhất để bắt
// lỗi double-close ngoài việc thực sự gọi Close() hai lần.
func TestClose_GoiHaiLanKhongPanic(t *testing.T) {
	conn := newFakeAmqpConn()
	m := newTestConn(t, func(string) (amqpConn, error) { return conn, nil }, defaultReconnectInterval)

	if err := m.Close(); err != nil {
		t.Fatalf("Close() lần 1 lỗi: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("Close() lần 2 lỗi: %v", err)
	}
	// Nếu Close() không idempotent, dòng test này không bao giờ chạy tới —
	// test process đã panic ở lần gọi Close() thứ hai.
}

// TestClose_DatConnectedFalse chứng minh Connected() không còn nói dối sau
// khi Close() — /health/ready không được thấy "true" cho một connection đã
// đóng.
func TestClose_DatConnectedFalse(t *testing.T) {
	conn := newFakeAmqpConn()
	m := newTestConn(t, func(string) (amqpConn, error) { return conn, nil }, defaultReconnectInterval)

	if !m.Connected() {
		t.Fatal("Connected() = false ngay sau dial, muốn true")
	}
	if err := m.Close(); err != nil {
		t.Fatalf("Close() lỗi: %v", err)
	}
	if m.Connected() {
		t.Error("Connected() = true sau Close(), muốn false")
	}
}

// TestConn_TuNoiLaiSauKhiDut chứng minh supervise() phát hiện đứt kết nối
// (Connected() -> false) và tự nối lại thành công (Connected() -> true) mà
// không cần RabbitMQ thật, bằng cách tiêm dialFunc giả trả về hai fakeAmqpConn
// lần lượt. reconnectInterval của riêng Conn này được rút ngắn để test chạy
// nhanh — không đụng tới Conn nào khác.
func TestConn_TuNoiLaiSauKhiDut(t *testing.T) {
	first := newFakeAmqpConn()
	second := newFakeAmqpConn()
	var mu sync.Mutex
	dialCount := 0
	dialFunc := func(string) (amqpConn, error) {
		mu.Lock()
		defer mu.Unlock()
		dialCount++
		if dialCount == 1 {
			return first, nil
		}
		return second, nil
	}

	m := newTestConn(t, dialFunc, 20*time.Millisecond)
	defer m.Close()

	if !m.Connected() {
		t.Fatal("Connected() = false ngay sau dial, muốn true")
	}

	first.simulateDrop()

	// supervise() phản ứng ngay khi nhận từ kênh NotifyClose (không có timer
	// ở bước này) — 100ms là dư dả cho việc lập lịch goroutine.
	deadline := time.After(time.Second)
	for m.Connected() {
		select {
		case <-deadline:
			t.Fatal("Connected() vẫn true sau 1s kể từ khi đứt, muốn false")
		case <-time.After(time.Millisecond):
		}
	}

	// redial mỗi 20ms — 1s là dư dả nhiều lần cho lần dial thứ hai thành công.
	deadline = time.After(time.Second)
	for !m.Connected() {
		select {
		case <-deadline:
			t.Fatal("Connected() vẫn false sau 1s, redial lẽ ra đã thành công")
		case <-time.After(time.Millisecond):
		}
	}

	mu.Lock()
	got := dialCount
	mu.Unlock()
	if got < 2 {
		t.Errorf("dialCount = %d, muốn >= 2 (đã dial lại sau khi đứt)", got)
	}
}
