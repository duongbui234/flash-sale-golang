// Package inbox là consumer base của SP4a, port
// messaging/consumers/base-consumer.ts (Template Method) và
// processed-event.service.ts của Nest 475ac71 (spec SP4 §3.2): mỗi message
// chạy trong MỘT transaction gồm dòng khử trùng platform.processed_events và
// việc của handler; handler lỗi ⇒ rollback cả hai, Nack(requeue=false) sang
// DLX, không thử lại. Thân không phải JSON thì như golevelup: Nack có requeue,
// handler không chạy. Phần đăng ký với broker ở chay.go.
package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// TinNhanDen là phần của một delivery AMQP mà XuLy cần.
type TinNhanDen struct {
	Body       []byte
	MessageID  string
	Headers    amqp.Table
	RoutingKey string // khoá của delivery; đọc qua RoutingKeyCua
}

// Tin là một message giao cho HandlerTin.
type Tin struct {
	EventID    string // rỗng ⇒ message không có event id, không khử trùng
	RoutingKey string // RoutingKeyCua
	Body       []byte
}

// KetQua là cách trả lời broker sau khi xử lý.
type KetQua int

const (
	Ack  KetQua = iota // xong (kể cả bỏ qua vì đã xử lý)
	Nack               // lỗi: Nack(requeue=false) ⇒ DLX
	// NackRequeue: thân không phải JSON ⇒ Nack(requeue=true), như
	// errorHandler mặc định REQUEUE của golevelup 9.1.2 (ruling R-9).
	NackRequeue
)

func (k KetQua) String() string {
	switch k {
	case Ack:
		return "Ack"
	case NackRequeue:
		return "NackRequeue"
	}
	return "Nack"
}

// Consumer mô tả một subscription kiểu @RabbitSubscribe của Nest.
type Consumer struct {
	TenNest    string // processed_events.consumer = consumerName Nest, vd "review.aggregation"
	Queue      string // tên queue
	Exchange   string // exchange để bind
	RoutingKey string // routing key để bind
	// RoutingKeys khác rỗng ⇒ bind từng khoá theo thứ tự, thay RoutingKey.
	RoutingKeys []string
	QueueArgs   amqp.Table // đúng queueOptions Nest (x-dead-letter-exchange, …)
	Durable     bool       // queueOptions.durable của Nest
	// Handler chạy trong tx của dòng khử trùng; trả lỗi ⇒ rollback, Nack.
	Handler func(ctx context.Context, tx pgx.Tx, body []byte) error
	// HandlerSau thay Handler khi còn việc phải làm SAU COMMIT (vd cộng lại Redis:
	// rollback mà Redis đã cộng thì bán quá). sau chạy một lần, trước Ack; nil ⇒
	// không có gì. Process chết ở giữa thì mất phần đó, như Nest.
	HandlerSau func(ctx context.Context, tx pgx.Tx, body []byte) (sau func(context.Context), err error)
	// HandlerTin thay cả hai khi handler cần event id hay routing key; sau như
	// HandlerSau.
	HandlerTin func(ctx context.Context, tx pgx.Tx, t Tin) (sau func(context.Context), err error)
}

// RoutingKeyCua: header x-routing-key nếu là chuỗi (kể cả rỗng), không thì khoá
// của delivery, như notification-dispatch.consumer.ts.
func RoutingKeyCua(m TinNhanDen) string {
	if h, ok := m.Headers["x-routing-key"].(string); ok {
		return h
	}
	return m.RoutingKey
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
//  0. Trước cả dispatch, như setupSubscriberChannel của golevelup 9.1.2
//     (connection.js deserializeMessage): content luôn là Buffer (kể cả rỗng)
//     nên JSON.parse luôn chạy; ném ⇒ log error, errorHandler mặc định
//     REQUEUE (defaultSubscribeErrorBehavior, Nest không đổi) ⇒ NackRequeue,
//     không mở tx, handler không chạy, không dòng khử trùng. Message độc như
//     vậy quay vòng mãi — port nguyên (ruling R-9).
//  1. Có eventId ⇒ DanhDauDaXuLy trong tx; không dòng nào ⇒ đã xử lý (bởi Go
//     hay Nest, cùng chuỗi consumer) ⇒ commit, Ack, handler không chạy.
//  2. Không eventId ⇒ warning, chạy handler không khử trùng.
//  3. Handler (hay bất kỳ bước nào) lỗi, panic, Handler nil, hay tx quá hạn ⇒
//     rollback, log error, Nack — dispatch của Nest bắt mọi exception
//     (base-consumer.ts:112-121), không để một message làm sập tiến trình.
//  4. Commit được ⇒ Ack. COMMIT mà server đổi thành ROLLBACK (handler đã nuốt
//     một lỗi SQL nên tx hỏng, như vòng campaign của product-view) ⇒ cũng
//     Ack, log warning: Prisma 7.10 không ném khi COMMIT trả về ROLLBACK, nên
//     dispatch của Nest trả undefined; tx (kể cả dòng khử trùng) mất trắng.
//
// Tx có hạn h như prisma.$transaction của dispatch (transactionOptions của
// PrismaService, pg.HanTxTheoEnv): chờ kết nối quá h.Cho hay chạy quá h.Tong
// ⇒ lỗi (Prisma P2028) ⇒ Nack.
func XuLy(ctx context.Context, pool *pgxpool.Pool, c Consumer, m TinNhanDen, h pg.HanTx, log *slog.Logger) KetQua {
	if !json.Valid(m.Body) {
		err := json.Unmarshal(m.Body, new(json.RawMessage)) // chỉ để có chữ lỗi
		log.ErrorContext(ctx, msgThanKhongPhaiJSON, slog.String("consumer", c.TenNest),
			slog.String("queue", c.Queue), slog.String("err", err.Error()))
		return NackRequeue
	}
	eventID, coID := EventID(m)
	if !coID {
		log.WarnContext(ctx, msgThieuEventID, slog.String("consumer", c.TenNest))
	}
	var sau func(context.Context)
	if err := chayTx(ctx, pool, h, log, func(ctx context.Context, tx pgx.Tx) error {
		if coID {
			_, err := platformdb.New(tx).DanhDauDaXuLy(ctx, platformdb.DanhDauDaXuLyParams{EventID: eventID, Consumer: c.TenNest})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // đã xử lý ⇒ commit tx rỗng, Ack
			}
			if err != nil {
				return err
			}
		}
		h := c.Handler
		switch {
		case c.HandlerTin != nil:
			h = func(ctx context.Context, tx pgx.Tx, body []byte) (err error) {
				sau, err = c.HandlerTin(ctx, tx, Tin{EventID: eventID, RoutingKey: RoutingKeyCua(m), Body: body})
				return err
			}
		case c.HandlerSau != nil:
			h = func(ctx context.Context, tx pgx.Tx, body []byte) (err error) {
				sau, err = c.HandlerSau(ctx, tx, body)
				return err
			}
		}
		return goiHandler(ctx, h, tx, m.Body)
	}); err != nil {
		if errors.Is(err, pgx.ErrTxCommitRollback) {
			// Handler nuốt lỗi SQL (tx hỏng) rồi trả nil: COMMIT thành ROLLBACK
			// phía server. Prisma 7.10 không ném ⇒ dispatch Ack, tx mất trắng
			// (kể cả dòng khử trùng) — port nguyên.
			log.WarnContext(ctx, msgCommitThanhRollback, slog.String("consumer", c.TenNest),
				slog.String("event_id", eventIDLog(eventID, coID)))
			return Ack
		}
		log.ErrorContext(ctx, msgHandlerLoi, thuocTinhLoi(c.TenNest, eventID, coID, err)...)
		return Nack
	}
	if sau != nil {
		goiSau(ctx, sau, c, log)
	}
	return Ack
}

// goiSau chạy phần sau COMMIT; panic chỉ log, vì DB đã ghi xong.
func goiSau(ctx context.Context, sau func(context.Context), c Consumer, log *slog.Logger) {
	defer func() {
		if r := recover(); r != nil {
			log.ErrorContext(ctx, msgSauCommitPanic, slog.String("consumer", c.TenNest), slog.String("panic", fmt.Sprint(r)))
		}
	}()
	sau(ctx)
}

// chayTx: BEGIN có hạn, f, COMMIT; lỗi ở bất kỳ bước nào ⇒ ROLLBACK (defer,
// idempotent sau Commit hay hạn).
func chayTx(ctx context.Context, pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger, f func(context.Context, pgx.Tx) error) error {
	t, err := pg.BatDauTxHan(ctx, pool, h, log)
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback(ctx) }()
	if err := t.Chay(ctx, f); err != nil {
		return err
	}
	return t.Commit(ctx)
}

var errThieuHandler = errors.New("inbox: consumer không có Handler")

// goiHandler gọi handler, đổi panic thành lỗi (chayTx rollback, XuLy Nack và
// log error) thay vì để panic thoát goroutine của delivery làm sập cmd/api.
func goiHandler(ctx context.Context, f func(context.Context, pgx.Tx, []byte) error, tx pgx.Tx, body []byte) (err error) {
	if f == nil {
		return errThieuHandler
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("inbox: handler panic: %v", r)
		}
	}()
	return f(ctx, tx, body)
}

// Thông điệp log cố định (chi tiết ở thuộc tính), cùng ý câu log của
// base-consumer.ts:83-85 và :117-120, và của golevelup connection.js
// ("Error processing message on handler [<method>]" kèm stack SyntaxError).
const (
	msgThanKhongPhaiJSON = "inbox: Error processing message on handler (body is not JSON)"
	msgThieuEventID      = "inbox: message missing eventId — proceeding without dedup"
	msgHandlerLoi        = "inbox: consumer handler failed"
	msgSauCommitPanic    = "inbox: after-commit step panicked (message already committed)"
	// msgCommitThanhRollback: Prisma không log gì ở ca này; Go ghi warning để
	// thấy được message bị Ack mà không ghi gì.
	msgCommitThanhRollback = "inbox: COMMIT resulted in ROLLBACK (handler swallowed a SQL error) — acked like Prisma"
)

// eventIDLog: `eventId ?? 'unknown'` của câu log Nest.
func eventIDLog(eventID string, coID bool) string {
	if !coID {
		return "unknown"
	}
	return eventID
}

// thuocTinhLoi: lỗi Postgres chỉ ghi nhãn (pg.NhanLoi) vì chữ lỗi của pgx
// trích được giá trị cột (pg/loi.go); lỗi khác (nghiệp vụ của handler) ghi
// nguyên chữ như errMsg của Nest.
func thuocTinhLoi(consumer, eventID string, coID bool, err error) []any {
	tt := []any{slog.String("consumer", consumer), slog.String("event_id", eventIDLog(eventID, coID))}
	sqlstate, loai := pg.NhanLoi(err)
	if sqlstate != "" {
		return append(tt, slog.String("sqlstate", sqlstate))
	}
	return append(tt, slog.String("loai", loai), slog.String("err", err.Error()))
}
