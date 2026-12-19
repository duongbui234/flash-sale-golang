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
// Chay đăng ký đồng bộ (lỗi ⇒ trả lỗi, không chạy nửa vời). Dung (pha 1)
// basic.cancel mọi tag; Cho (pha 2) chờ vòng nhận thoát rồi chờ drain. Channel
// đóng theo connection ở pha 3 (hook mq-close).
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
		giao, err := w.dangKy(c)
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
// Dung huỷ. Đã Dung ⇒ đóng channel vừa mở, trả errDaDung.
func (w *chayNgam) dangKy(c Consumer) (<-chan amqp.Delivery, error) {
	ch, err := w.conn.Channel()
	if err != nil {
		return nil, err
	}
	giao, err := khaiVaConsume(ch, c, w.tag(c))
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

func khaiVaConsume(ch *amqp.Channel, c Consumer, tag string) (<-chan amqp.Delivery, error) {
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return nil, err
	}
	if _, err := ch.QueueDeclare(c.Queue, c.Durable, false, false, false, c.QueueArgs); err != nil {
		return nil, err
	}
	if err := ch.QueueBind(c.Queue, c.RoutingKey, c.Exchange, false, nil); err != nil {
		return nil, err
	}
	return ch.Consume(c.Queue, tag, false, false, false, false, nil)
}

// nhan nhận delivery tới khi giao đóng. Đóng do Dung ⇒ thoát; đóng vì lý do
// khác (mất kết nối, lỗi channel) ⇒ đăng ký lại mỗi khoangDangKyLai.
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
			if giao, err = w.dangKy(c); err == nil {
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
	kq := XuLy(ctx, w.pool, c, TinNhanDen{Body: d.Body, MessageID: d.MessageId, Headers: d.Headers}, w.han, w.log)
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
// được.
func (w *chayNgam) dungNhan(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.dung:
		return nil
	default:
	}
	close(w.dung)
	var loi []error
	for tag, ch := range w.kenh {
		if err := ch.Cancel(tag, false); err != nil && !errors.Is(err, amqp.ErrClosed) {
			loi = append(loi, fmt.Errorf("cancel %s: %w", tag, err))
		}
	}
	return errors.Join(loi...)
}

// cho (pha 2): chờ vòng nhận thoát (mọi delivery đã nhận đều đã Add vào
// drain), rồi chờ drain về 0 — việc nào cũng Ack/Nack xong trước pha 3.
func (w *chayNgam) cho(ctx context.Context) error {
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
