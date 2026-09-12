// Package mq cung cấp một AMQP connection tự giám sát, dùng DUY NHẤT để
// /health/ready báo cáo được "RabbitMQ có sống không". KHÔNG publisher,
// KHÔNG consumer, KHÔNG khai báo topology — những thứ đó thuộc SP4.
package mq

import (
	"fmt"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

// reconnectInterval là khoảng chờ giữa các lần thử dial lại sau khi mất kết nối.
const reconnectInterval = 2 * time.Second

// Conn giữ một connection AMQP và tự nối lại ở nền. SP0 chỉ cần biết
// "đang nối được hay không" cho /health/ready — khớp RabbitMqHealthIndicator
// của NestJS (health/rabbitmq.health.ts) vốn đọc cờ AmqpConnection.connected,
// KHÔNG round-trip broker.
type Conn struct {
	url       string
	conn      atomic.Pointer[amqp.Connection]
	connected atomic.Bool
	stop      chan struct{}
}

// New dial tới RabbitMQ một lần (fail-fast lúc boot — lỗi thì không khởi
// động), rồi khởi động goroutine giám sát để tự nối lại khi đứt.
func New(c *config.Config) (*Conn, error) {
	url := fmt.Sprintf("amqp://%s:%s@%s:%d",
		c.RabbitMQUser, c.RabbitMQPass, c.RabbitMQHost, c.RabbitMQPort)
	m := &Conn{url: url, stop: make(chan struct{})}
	if err := m.dial(); err != nil {
		return nil, err
	}
	go m.supervise()
	return m, nil
}

// dial thử mở một connection mới và cập nhật cờ connected tương ứng. Gọi lúc
// New() (đồng bộ) và từ supervise() (nền, lúc nối lại).
func (m *Conn) dial() error {
	conn, err := amqp.Dial(m.url)
	if err != nil {
		m.connected.Store(false)
		return err
	}
	m.conn.Store(conn)
	m.connected.Store(true)
	return nil
}

// supervise theo dõi connection hiện tại và tự nối lại khi đứt, cho tới khi
// Close() được gọi. Toàn bộ vòng đời của goroutine này là:
//
//  1. Chờ: connection hiện tại báo đứt (NotifyClose), hoặc bị yêu cầu dừng.
//  2. Khi đứt: đặt connected=false, rồi gọi redialUntilStoppedOrConnected —
//     nó tự lặp lại việc dial mỗi reconnectInterval cho tới khi thành công
//     hoặc bị dừng.
//  3. Nối lại thành công → quay lại bước 1, lần này theo dõi connection mới.
//     Bị dừng ở bất kỳ đâu → goroutine kết thúc.
//
// /health/ready chỉ đọc Connected() (atomic.Bool, O(1)) — vòng lặp này chạy
// nền, không nằm trên đường đi của health check.
func (m *Conn) supervise() {
	for {
		conn := m.conn.Load()
		if conn == nil {
			return
		}
		closed := conn.NotifyClose(make(chan *amqp.Error, 1))

		select {
		case <-m.stop:
			return
		case <-closed:
			m.connected.Store(false)
			if !m.redialUntilStoppedOrConnected() {
				return // bị yêu cầu dừng trong lúc chờ nối lại
			}
			// Nối lại xong: quay lại đầu vòng lặp, theo dõi connection mới
			// (đã được dial() bên trong redialUntilStoppedOrConnected lưu
			// vào m.conn).
		}
	}
}

// redialUntilStoppedOrConnected thử dial lại mỗi reconnectInterval.
// Trả về true ngay khi dial thành công. Trả về false CHỈ khi stop đã đóng —
// dial thất bại không bao giờ khiến hàm này trả về false, nó cứ thử lại mãi.
func (m *Conn) redialUntilStoppedOrConnected() bool {
	for {
		select {
		case <-m.stop:
			return false
		case <-time.After(reconnectInterval):
			if err := m.dial(); err != nil {
				continue // dial thất bại; connected đã là false — thử tiếp
			}
			if m.stopped() {
				// Close() đã chạy đúng lúc dial() đang thực hiện (mid-dial):
				// connection vừa mở thành công nhưng không ai còn theo dõi
				// nó nữa. Đóng ngay để không rò rỉ connection tới broker.
				if conn := m.conn.Load(); conn != nil {
					_ = conn.Close()
				}
				m.connected.Store(false)
				return false
			}
			return true
		}
	}
}

func (m *Conn) stopped() bool {
	select {
	case <-m.stop:
		return true
	default:
		return false
	}
}

// Connected báo cáo cờ kết nối hiện tại — đọc atomic.Bool, KHÔNG round-trip
// broker. Dùng cho /health/ready, được Kubernetes poll thường xuyên.
func (m *Conn) Connected() bool { return m.connected.Load() }

// Close dừng goroutine giám sát và đóng connection hiện tại.
func (m *Conn) Close() error {
	close(m.stop)
	if conn := m.conn.Load(); conn != nil {
		return conn.Close()
	}
	return nil
}
