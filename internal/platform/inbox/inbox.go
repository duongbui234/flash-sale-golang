// Package inbox là consumer base của SP4a, port
// messaging/consumers/base-consumer.ts (Template Method) và
// processed-event.service.ts của Nest 475ac71 (spec SP4 §3.2): mỗi message
// chạy trong MỘT transaction gồm dòng khử trùng platform.processed_events và
// việc của handler; handler lỗi ⇒ rollback cả hai, Nack(requeue=false) sang
// DLX, không thử lại. Phần đăng ký với broker ở chay.go.
package inbox

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// TinNhanDen là phần của một delivery AMQP mà XuLy cần.
type TinNhanDen struct {
	Body      []byte
	MessageID string
	Headers   amqp.Table
}

// KetQua là cách trả lời broker sau khi xử lý.
type KetQua int

const (
	Ack  KetQua = iota // xong (kể cả bỏ qua vì đã xử lý)
	Nack               // lỗi: Nack(requeue=false) ⇒ DLX
)

func (k KetQua) String() string {
	if k == Ack {
		return "Ack"
	}
	return "Nack"
}

// Consumer mô tả một subscription kiểu @RabbitSubscribe của Nest.
type Consumer struct {
	TenNest    string     // processed_events.consumer = consumerName Nest, vd "review.aggregation"
	Queue      string     // tên queue
	Exchange   string     // exchange để bind
	RoutingKey string     // routing key để bind
	QueueArgs  amqp.Table // đúng queueOptions Nest (x-dead-letter-exchange, …)
	Durable    bool       // queueOptions.durable của Nest
	// Handler chạy trong tx của dòng khử trùng; trả lỗi ⇒ rollback, Nack.
	Handler func(ctx context.Context, tx pgx.Tx, body []byte) error
}

// EventID lấy khoá khử trùng như base-consumer.ts:75-80: header x-event-id
// nếu là chuỗi, không thì messageId. `??` của Nest chỉ rơi xuống messageId khi
// header không phải chuỗi, nên header chuỗi rỗng vẫn được chọn và rồi
// `if (!eventId)` coi là không có ⇒ ("", false).
func EventID(m TinNhanDen) (string, bool) {
	id := m.MessageID
	if h, ok := m.Headers["x-event-id"].(string); ok {
		id = h
	}
	return id, id != ""
}

// XuLy chạy một message theo dispatch() của base-consumer.ts:
//  1. Có eventId ⇒ DanhDauDaXuLy trong tx; không dòng nào ⇒ đã xử lý (bởi Go
//     hay Nest, cùng chuỗi consumer) ⇒ commit, Ack, handler không chạy.
//  2. Không eventId ⇒ warning, chạy handler không khử trùng.
//  3. Handler (hay bất kỳ bước nào) lỗi ⇒ rollback, log error, Nack.
//  4. Commit được ⇒ Ack.
func XuLy(ctx context.Context, pool *pgxpool.Pool, c Consumer, m TinNhanDen, log *slog.Logger) KetQua {
	eventID, coID := EventID(m)
	if !coID {
		log.WarnContext(ctx, msgThieuEventID, slog.String("consumer", c.TenNest))
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if coID {
			_, err := platformdb.New(tx).DanhDauDaXuLy(ctx, platformdb.DanhDauDaXuLyParams{EventID: eventID, Consumer: c.TenNest})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // đã xử lý ⇒ commit tx rỗng, Ack
			}
			if err != nil {
				return err
			}
		}
		return c.Handler(ctx, tx, m.Body)
	})
	if err != nil {
		log.ErrorContext(ctx, msgHandlerLoi, thuocTinhLoi(c.TenNest, eventID, coID, err)...)
		return Nack
	}
	return Ack
}

// Thông điệp log cố định (chi tiết ở thuộc tính), cùng ý câu log của
// base-consumer.ts:83-85 và :117-120.
const (
	msgThieuEventID = "inbox: message missing eventId — proceeding without dedup"
	msgHandlerLoi   = "inbox: consumer handler failed"
)

// thuocTinhLoi: lỗi Postgres chỉ ghi nhãn (pg.NhanLoi) vì chữ lỗi của pgx
// trích được giá trị cột (pg/loi.go); lỗi khác (nghiệp vụ của handler) ghi
// nguyên chữ như errMsg của Nest.
func thuocTinhLoi(consumer, eventID string, coID bool, err error) []any {
	if !coID {
		eventID = "unknown"
	}
	tt := []any{slog.String("consumer", consumer), slog.String("event_id", eventID)}
	sqlstate, loai := pg.NhanLoi(err)
	if sqlstate != "" {
		return append(tt, slog.String("sqlstate", sqlstate))
	}
	return append(tt, slog.String("loai", loai), slog.String("err", err.Error()))
}
