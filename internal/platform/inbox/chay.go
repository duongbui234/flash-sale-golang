package inbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// prefetch mỗi channel consumer, khớp messaging.module.ts:46 (spec SP4 §3.2).
const prefetch = 10

// khoangDangKyLai: chờ giữa các lần đăng ký lại sau khi channel đóng mà chưa
// Dung (mất kết nối, lỗi channel) — như Golevelup tự subscribe lại khi
// AmqpConnection nối lại. Bằng nhịp nối lại của mq.Conn.
const khoangDangKyLai = 2 * time.Second

var errDaDung = errors.New("inbox: worker đã dừng")

// NewWorker gói các consumer của một worker. Mỗi Consumer một channel riêng:
// Qos(10), khai queue đúng tham số Nest, bind, Consume với consumer tag riêng
// (autoAck tắt). Mỗi delivery chạy XuLy trong goroutine riêng (prefetch chặn
// trên 10 việc mỗi channel, như amqplib gọi handler không chờ nhau), được đếm
// ở drain nguồn "consumer:"+ten, rồi Ack, Nack(requeue=false), hay
// Nack(requeue=true) khi thân không phải JSON (XuLy).
//
// h là hạn tx của mỗi message (XuLy), lấy từ pg.HanTxTheoEnv như mọi tx
// Prisma của Nest.
//
// Chay đăng ký đồng bộ (lỗi ⇒ trả lỗi, không chạy nửa vời). Channel đóng
// ngoài Dung (mất kết nối, lỗi channel, broker huỷ consumer) ⇒ đăng ký lại,
// khai lại topology chung trước. Dung (pha 1) basic.cancel mọi tag; Cho (pha
// 2) Dung nếu chưa, chờ vòng nhận thoát rồi chờ drain. Channel đóng theo
// connection ở pha 3 (hook mq-close).
func NewWorker(ten string, conn *mq.Conn, pool *pgxpool.Pool, cs []Consumer, h pg.HanTx, drain *lifecycle.DrainTracker, log *slog.Logger) worker.Worker {
	w := &chayNgam{
		ten: ten, nguon: "consumer:" + ten, conn: conn, pool: pool, cs: cs, han: h, drain: drain, log: log,
		dung: make(chan struct{}), kenh: map[string]*amqp.Channel{},
	}
	return worker.Worker{Ten: ten, Chay: w.chay, Dung: w.dungNhan, Cho: w.cho}
}

type chayNgam struct {
	ten, nguon string
	conn       *mq.Conn
	pool       *pgxpool.Pool
	cs         []Consumer
	han        pg.HanTx // hạn tx mỗi message (XuLy)
	drain      *lifecycle.DrainTracker
	log        *slog.Logger

	mu   sync.Mutex
	dung chan struct{}            // đóng ở Dung, dưới mu
	kenh map[string]*amqp.Channel // tag → channel đang consume, dưới mu
	vong sync.WaitGroup           // các vòng nhận
}

func (w *chayNgam) tag(c Consumer) string { return "go-" + w.ten + "-" + c.Queue }

func (w *chayNgam) chay(ctx context.Context) error {
	// Việc đang xử lý không bị huỷ theo ctx khởi động: tắt máy đi qua Dung/Cho.
	ctxNen := context.WithoutCancel(ctx)
	for _, c := range w.cs {
		// Lần đầu: topology đã khai lúc boot (cmd/api), không khai lại.
		giao, err := w.dangKy(c, false)
		if err != nil {
			_ = w.dungNhan(ctx)
			return fmt.Errorf("inbox %s: đăng ký queue %s: %w", w.ten, c.Queue, err)
		}
		w.vong.Add(1)
		go w.nhan(ctxNen, c, giao)
	}
	return nil
}

// dangKy mở channel và đăng ký một consumer; channel được ghi vào kenh để
// Dung huỷ. Đã Dung ⇒ đóng channel vừa mở, trả errDaDung. khaiLai: khai lại
// topology chung (mq.KhaiTopology) trên channel mới trước queue của consumer —
// lúc đăng ký lại.
func (w *chayNgam) dangKy(c Consumer, khaiLai bool) (<-chan amqp.Delivery, error) {
	ch, err := w.conn.Channel()
	if err != nil {
		return nil, err
	}
	giao, err := khaiVaConsume(ch, c, w.tag(c), khaiLai)
	if err != nil {
		_ = ch.Close()
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.dung:
		_ = ch.Close()
		return nil, errDaDung
	default:
	}
	// Đăng ký lại: channel cũ đã đóng theo lỗi/mất kết nối nhưng vẫn đóng
	// tường minh trước khi thay, không bỏ rơi tài nguyên phía client.
	if cu, ok := w.kenh[w.tag(c)]; ok && cu != ch {
		_ = cu.Close()
	}
	w.kenh[w.tag(c)] = ch
	return giao, nil
}

// kenhConsume là phần của *amqp.Channel mà khaiVaConsume dùng (test tráo bản
// ghi lời gọi).
type kenhConsume interface {
	mq.KenhKhai
	Qos(prefetchCount, prefetchSize int, global bool) error
	Consume(queue, consumer string, autoAck, exclusive, noLocal, noWait bool, args amqp.Table) (<-chan amqp.Delivery, error)
}

// khaiVaConsume: Qos(10), [khaiLai: mq.KhaiTopology], khai queue đúng tham số
// Nest, bind, Consume. khaiLai theo setupInitChannel của Golevelup 9.1.2:
// amqp-connection-manager chạy lại nó (exchange, DLQ, binding DLQ) trên
// channel mới sau mỗi lần nối lại hay lỗi channel, TRƯỚC setup của subscriber
// (assertQueue, bindQueue, consume). Broker mất definitions thì QueueBind cần
// exchange nguồn đã có lại, và message Nack phải có DLQ để tới.
func khaiVaConsume(ch kenhConsume, c Consumer, tag string, khaiLai bool) (<-chan amqp.Delivery, error) {
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return nil, err
	}
	if khaiLai {
		if err := mq.KhaiTopology(ch); err != nil {
			return nil, err
		}
	}
	if _, err := ch.QueueDeclare(c.Queue, c.Durable, false, false, false, c.QueueArgs); err != nil {
		return nil, err
	}
	khoa := c.RoutingKeys
	if len(khoa) == 0 {
		khoa = []string{c.RoutingKey}
	}
	for _, k := range khoa {
		if err := ch.QueueBind(c.Queue, k, c.Exchange, false, nil); err != nil {
			return nil, err
		}
	}
	return ch.Consume(c.Queue, tag, false, false, false, false, nil)
}

// nhan nhận delivery tới khi giao đóng. Đóng do Dung ⇒ thoát; đóng vì lý do
// khác (mất kết nối, lỗi channel) ⇒ đăng ký lại mỗi khoangDangKyLai, khai lại
// topology chung trước (khaiVaConsume).
func (w *chayNgam) nhan(ctx context.Context, c Consumer, giao <-chan amqp.Delivery) {
	defer w.vong.Done()
	for {
		for d := range giao {
			w.drain.Add(w.nguon)
			go w.xuLyMot(ctx, c, d)
		}
		for {
			select {
			case <-w.dung:
				return
			case <-time.After(khoangDangKyLai):
			}
			var err error
			if giao, err = w.dangKy(c, true); err == nil {
				w.log.InfoContext(ctx, msgDangKyLai, slog.String("consumer", c.TenNest), slog.String("queue", c.Queue))
				break
			}
			if !errors.Is(err, mq.ErrMatKetNoi) && !errors.Is(err, errDaDung) {
				w.log.WarnContext(ctx, msgDangKyLaiLoi, slog.String("consumer", c.TenNest),
					slog.String("queue", c.Queue), slog.String("err", err.Error()))
			}
		}
	}
}

func (w *chayNgam) xuLyMot(ctx context.Context, c Consumer, d amqp.Delivery) {
	defer w.drain.Done(w.nguon)
	kq := XuLy(ctx, w.pool, c, TinNhanDen{Body: d.Body, MessageID: d.MessageId, Headers: d.Headers, RoutingKey: d.RoutingKey}, w.han, w.log)
	var err error
	switch kq {
	case Ack:
		err = d.Ack(false)
	case NackRequeue:
		err = d.Nack(false, true)
	default:
		err = d.Nack(false, false)
	}
	if err != nil {
		w.log.WarnContext(ctx, msgTraLoiLoi, slog.String("consumer", c.TenNest),
			slog.String("ket_qua", kq.String()), slog.String("err", err.Error()))
	}
}

// dungNhan (pha 1): basic.cancel mọi tag để broker ngừng giao. Gọi nhiều lần
// được; chỉ lần đầu cancel. Cancel chạy NGOÀI mu (trên bản chụp kenh): một
// basic.cancel treo (connection bị broker chặn) không giữ mu, nên lần gọi sau
// (cho) và dangKy (thấy dung đã đóng) không treo theo.
func (w *chayNgam) dungNhan(ctx context.Context) error {
	w.mu.Lock()
	select {
	case <-w.dung:
		w.mu.Unlock()
		return nil
	default:
	}
	close(w.dung)
	kenh := make(map[string]*amqp.Channel, len(w.kenh))
	for tag, ch := range w.kenh {
		kenh[tag] = ch
	}
	w.mu.Unlock()
	var loi []error
	for tag, ch := range kenh {
		if err := ch.Cancel(tag, false); err != nil && !errors.Is(err, amqp.ErrClosed) {
			loi = append(loi, fmt.Errorf("cancel %s: %w", tag, err))
		}
	}
	return errors.Join(loi...)
}

// cho (pha 2): chưa Dung thì Dung trước (như cron.cho): pha 1 gọi Dung lần
// lượt từng worker, một basic.cancel treo làm hết hạn pha 1 trước khi tới các
// worker sau, và không có bước này thì chúng vẫn consume suốt pha 2. Rồi chờ
// vòng nhận thoát (mọi delivery đã nhận đều đã Add vào drain), rồi chờ drain
// về 0 — việc nào cũng Ack/Nack xong trước pha 3.
func (w *chayNgam) cho(ctx context.Context) error {
	_ = w.dungNhan(ctx)
	xong := make(chan struct{})
	go func() { w.vong.Wait(); close(xong) }()
	select {
	case <-xong:
	case <-ctx.Done():
		return ctx.Err()
	}
	return w.drain.AwaitDrain(ctx, w.nguon, lifecycle.Phase2Budget)
}

const (
	msgDangKyLai    = "inbox: consumer re-subscribed"
	msgDangKyLaiLoi = "inbox: consumer re-subscribe failed"
	msgTraLoiLoi    = "inbox: ack/nack failed"
)
