// internal/search/dlq.go
//
// Phát lại và đếm product-view.events.dlq (SP6 lát 1): port SearchDlqService
// của Nest 7919b98.
package search

import (
	"context"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
)

const (
	hangDLQ       = "product-view.events.dlq" // PRODUCT_VIEW_DLQ
	exchangeView  = "product-view.events"     // PRODUCT_VIEW_EXCHANGE
	khoaViewDoi   = "product-view.updated"    // PRODUCT_VIEW_ROUTING_KEYS.UPDATED
	toiDaPhatLai  = 100
	hanXacNhanTin = 10 * time.Second // chờ broker xác nhận một tin phát lại
)

// kenhDLQ là phần của *amqp.Channel mà dlq dùng.
type kenhDLQ interface {
	Get(queue string, autoAck bool) (amqp.Delivery, bool, error)
	QueueDeclarePassive(name string, durable, autoDelete, exclusive, noWait bool, args amqp.Table) (amqp.Queue, error)
	Close() error
}

type phatTin interface {
	Publish(ctx context.Context, m mq.TinNhan) error
}

type dlq struct {
	moKenh func() (kenhDLQ, error)
	phat   phatTin
	now    func() time.Time
	log    *slog.Logger
}

func moiDLQ(c *mq.Conn, now func() time.Time, log *slog.Logger) *dlq {
	return &dlq{moKenh: func() (kenhDLQ, error) { return c.Channel() }, phat: c.NewPublisher(), now: now, log: log}
}

// PhatLai lấy tối đa 100 tin khỏi DLQ, phát lại từng tin vào product-view.events
// và chỉ Ack khi broker đã xác nhận bản phát lại; hỏng thì trả tin về DLQ.
//
// Tin trả về nằm lại đầu hàng nên được lấy lại ngay: một tin không phải JSON
// làm hết 100 lượt và chặn mọi tin sau (NB-188). Chết giữa xác nhận và Ack thì
// tin vừa được phát vừa còn ở DLQ; consumer khử trùng theo messageId.
func (d *dlq) PhatLai(ctx context.Context) (replayed, failed int, err error) {
	ch, err := d.moKenh()
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = ch.Close() }()
	for range toiDaPhatLai {
		tin, co, err := ch.Get(hangDLQ, false)
		if err != nil {
			return 0, 0, err
		}
		if !co {
			break
		}
		err = d.phatLaiMot(ctx, tin)
		if err == nil {
			err = tin.Ack(false)
		}
		if err != nil {
			d.log.ErrorContext(ctx, "search: phát lại tin DLQ lỗi",
				slog.String("messageId", tin.MessageId), slog.String("error", err.Error()))
			_ = tin.Nack(false, true) // channel đã hỏng thì broker tự trả tin về hàng
			failed++
			continue
		}
		replayed++
	}
	d.log.InfoContext(ctx, "search: phát lại DLQ xong", slog.Int("replayed", replayed), slog.Int("failed", failed))
	return replayed, failed, nil
}

func (d *dlq) phatLaiMot(ctx context.Context, tin amqp.Delivery) error {
	v, err := jsbody.Parse(tin.Body)
	if err != nil {
		return err
	}
	var than []byte // Golevelup gửi thân rỗng cho null
	if v.Kieu() != jsbody.KieuNull {
		than = v.JSON()
	}
	ctx, huy := context.WithTimeout(ctx, hanXacNhanTin)
	defer huy()
	return d.phat.Publish(ctx, mq.TinNhan{Exchange: exchangeView, RoutingKey: khoaViewDoi, Body: than,
		MessageID: tin.MessageId, Type: khoaViewDoi, Timestamp: d.now(), Headers: tin.Headers})
}

// SoTin = checkQueue(DLQ).messageCount.
func (d *dlq) SoTin(context.Context) (int, error) {
	ch, err := d.moKenh()
	if err != nil {
		return 0, err
	}
	defer func() { _ = ch.Close() }()
	q, err := ch.QueueDeclarePassive(hangDLQ, true, false, false, false, nil)
	return q.Messages, err
}
