// Package mq cung cấp một AMQP connection tự giám sát (cờ connected cho
// /health/ready), Publisher ở chế độ confirm (publisher.go) và bảng topology
// exchange/DLX/DLQ chép từ Nest (topology.go). Queue của consumer do từng
// consumer tự khai (platform/inbox).
package mq

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

// defaultReconnectInterval là khoảng chờ giữa các lần thử dial lại sau khi
// mất kết nối, dùng khi tạo Conn qua New(). Test set thẳng field
// Conn.reconnectInterval (qua struct literal cùng package) để rút ngắn thời
// gian chạy — KHÔNG dùng biến toàn cục dùng chung, vì một goroutine
// supervise() còn sót lại từ test trước có thể đang đọc nó đúng lúc test
// sau ghi đè, gây data race giữa các test hoàn toàn không liên quan.
const defaultReconnectInterval = 2 * time.Second

// ErrMatKetNoi: connection tới broker đang đứt (connected=false). Trả ngay,
// không chờ nối lại — xem Publisher.Publish.
var ErrMatKetNoi = errors.New("mq: mất kết nối")

// ErrBiChan: broker đang chặn connection (connection.blocked, do memory hay
// disk alarm). Publisher trả lỗi bọc nó ngay, không mở channel, không chờ —
// xem Publisher.Publish và ID-042 (docs/intentional-diffs.md).
var ErrBiChan = errors.New("mq: broker chặn connection (connection.blocked)")

// amqpConn là tập con hành vi của *amqp.Connection mà package này cần.
// Tách ra thành interface để test tiêm được một connection giả (không cần
// broker thật) cho goroutine supervise() — *amqp.Connection thoả interface
// này một cách tự nhiên, không cần thay đổi gì ở phía thư viện.
type amqpConn interface {
	NotifyClose(receiver chan *amqp.Error) chan *amqp.Error
	NotifyBlocked(receiver chan amqp.Blocking) chan amqp.Blocking
	Channel() (*amqp.Channel, error)
	Close() error
}

// Conn giữ một connection AMQP và tự nối lại ở nền. SP0 chỉ cần biết
// "đang nối được hay không" cho /health/ready — khớp RabbitMqHealthIndicator
// của NestJS (health/rabbitmq.health.ts) vốn đọc cờ AmqpConnection.connected,
// KHÔNG round-trip broker.
type Conn struct {
	url               string
	dialFunc          func(url string) (amqpConn, error) // ghi đè trong test bằng dialer giả
	reconnectInterval time.Duration                      // ghi đè trong test để chạy nhanh; New() luôn dùng defaultReconnectInterval

	mu   sync.Mutex // bảo vệ conn — chỉ tráo con trỏ, không phải network I/O
	conn amqpConn

	connected atomic.Bool
	stop      chan struct{}
	stopOnce  sync.Once // Close() gọi nhiều lần không được close(stop) hai lần

	log *slog.Logger // nil ⇒ slog.Default()

	// Trạng thái connection.blocked của connection HIỆN TẠI (theoDoiChan).
	// the tăng mỗi lần dial: báo muộn của connection cũ (khác the) bị bỏ.
	// khiChan đóng lúc chuyển sang bị chặn (Publish đang chờ thấy ngay), tạo
	// mới lúc bỏ chặn hay nối lại.
	bmu     sync.Mutex
	the     uint64
	biChan  bool
	lyDo    string
	khiChan chan struct{}
}

// New dial tới RabbitMQ một lần (fail-fast lúc boot — lỗi thì không khởi
// động), rồi khởi động goroutine giám sát để tự nối lại khi đứt. log nhận
// dòng báo connection bị chặn/bỏ chặn; nil ⇒ slog.Default().
func New(c *config.Config, log *slog.Logger) (*Conn, error) {
	return NoiURL(fmt.Sprintf("amqp://%s:%s@%s:%d",
		c.RabbitMQUser, c.RabbitMQPass, c.RabbitMQHost, c.RabbitMQPort), log)
}

// NoiURL là New trên một URL AMQP đủ (test dùng vhost riêng).
func NoiURL(url string, log *slog.Logger) (*Conn, error) {
	m := &Conn{
		url:               url,
		dialFunc:          dialAMQP,
		reconnectInterval: defaultReconnectInterval,
		stop:              make(chan struct{}),
		log:               log,
	}
	if err := m.dial(); err != nil {
		return nil, err
	}
	go m.supervise()
	return m, nil
}

// dialAMQP là dialFunc thật, dùng amqp091-go. *amqp.Connection thoả mãn
// amqpConn nên không cần ép kiểu hay wrapper nào khác.
func dialAMQP(url string) (amqpConn, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// dial thử mở một connection mới và cập nhật cờ connected tương ứng. Gọi lúc
// New() (đồng bộ) và từ supervise() (nền, lúc nối lại). Connection mới coi là
// chưa bị chặn cho tới khi chính nó báo connection.blocked (broker chỉ báo
// khi connection publish trong lúc alarm), nên trạng thái chặn của connection
// cũ được xoá và NotifyBlocked đăng ký lại trên connection mới — TRƯỚC khi
// connected=true để Publish đầu tiên đã có người nghe.
func (m *Conn) dial() error {
	conn, err := m.dialFunc(m.url)
	if err != nil {
		m.connected.Store(false)
		return err
	}
	m.mu.Lock()
	m.conn = conn
	m.mu.Unlock()
	m.bmu.Lock()
	m.the++
	the := m.the
	if m.biChan || m.khiChan == nil {
		m.khiChan = make(chan struct{})
	}
	m.biChan, m.lyDo = false, ""
	m.bmu.Unlock()
	go m.theoDoiChan(the, conn.NotifyBlocked(make(chan amqp.Blocking, 4)))
	m.connected.Store(true)
	return nil
}

// theoDoiChan đọc connection.blocked/unblocked của connection thế hệ the cho
// tới khi amqp091 đóng bao (connection đóng). amqp091 gửi tới người nghe có
// hạn rồi bỏ, nên goroutine này chỉ đọc và cập nhật cờ, không làm gì chậm.
func (m *Conn) theoDoiChan(the uint64, bao <-chan amqp.Blocking) {
	for b := range bao {
		m.bmu.Lock()
		if the != m.the {
			m.bmu.Unlock()
			continue // báo muộn của connection đã thay
		}
		doi := b.Active != m.biChan
		if doi && b.Active {
			m.biChan, m.lyDo = true, b.Reason
			close(m.khiChan)
		} else if doi {
			m.biChan, m.lyDo = false, ""
			m.khiChan = make(chan struct{})
		}
		m.bmu.Unlock()
		if !doi {
			continue
		}
		if b.Active {
			m.logger().Warn("mq: connection blocked by broker",
				slog.String("reason", b.Reason))
		} else {
			m.logger().Info("mq: connection unblocked by broker")
		}
	}
}

func (m *Conn) logger() *slog.Logger {
	if m.log == nil {
		return slog.Default()
	}
	return m.log
}

// trangThaiChan: kênh đóng khi connection hiện tại chuyển sang bị chặn, cờ
// bị chặn và lý do của broker ("low on memory", "low on disk space"...).
func (m *Conn) trangThaiChan() (khiChan <-chan struct{}, biChan bool, lyDo string) {
	m.bmu.Lock()
	defer m.bmu.Unlock()
	if m.khiChan == nil {
		m.khiChan = make(chan struct{})
	}
	return m.khiChan, m.biChan, m.lyDo
}

// BiChan báo broker có đang chặn connection hiện tại không (connection.blocked
// chưa có connection.unblocked theo sau). Connected() vẫn true khi bị chặn.
func (m *Conn) BiChan() bool {
	_, b, _ := m.trangThaiChan()
	return b
}

func (m *Conn) loadConn() amqpConn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conn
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
		conn := m.loadConn()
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

// redialUntilStoppedOrConnected thử dial lại mỗi m.reconnectInterval.
// Trả về true ngay khi dial thành công. Trả về false CHỈ khi stop đã đóng —
// dial thất bại không bao giờ khiến hàm này trả về false, nó cứ thử lại mãi.
func (m *Conn) redialUntilStoppedOrConnected() bool {
	for {
		select {
		case <-m.stop:
			return false
		case <-time.After(m.reconnectInterval):
			if err := m.dial(); err != nil {
				continue // dial thất bại; connected đã là false — thử tiếp
			}
			if m.stopped() {
				// Close() đã chạy đúng lúc dial() đang thực hiện (mid-dial):
				// connection vừa mở thành công nhưng không ai còn theo dõi
				// nó nữa. Đóng ngay để không rò rỉ connection tới broker.
				if conn := m.loadConn(); conn != nil {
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

// Channel mở một channel mới trên connection hiện tại. connected=false ⇒
// ErrMatKetNoi ngay; lỗi broker khi mở channel được trả nguyên. Channel đi
// theo connection: connection đứt thì channel cũng đóng, người gọi mở lại
// sau khi supervise() nối lại.
func (m *Conn) Channel() (*amqp.Channel, error) {
	if !m.connected.Load() {
		return nil, ErrMatKetNoi
	}
	conn := m.loadConn()
	if conn == nil {
		return nil, ErrMatKetNoi
	}
	return conn.Channel()
}

// Close dừng goroutine giám sát và đóng connection hiện tại. An toàn khi gọi
// nhiều lần: stopOnce đảm bảo close(m.stop) chỉ chạy một lần (channel đã
// đóng mà đóng lần nữa sẽ panic); *amqp.Connection.Close() tự thân cũng
// idempotent, nhưng đó là bảo đảm của thư viện cho connection của NÓ, không
// che được channel stop của chính wrapper này.
func (m *Conn) Close() error {
	m.stopOnce.Do(func() { close(m.stop) })
	m.connected.Store(false)
	if conn := m.loadConn(); conn != nil {
		return conn.Close()
	}
	return nil
}
