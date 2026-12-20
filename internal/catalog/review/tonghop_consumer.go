// internal/catalog/review/tonghop_consumer.go
//
// Consumer review.aggregation (SP4a Task 9, spec SP4 §4.3): port
// review/consumers/review-aggregation.consumer.ts của Nest 475ac71. Bốn
// handler chạy trong tx của platform/inbox (BaseConsumer.dispatch: khử trùng
// processed_events cùng tx; lỗi ⇒ rollback, Nack sang review.events.dlx).
// Mỗi handler khoá dòng sản phẩm (SELECT … FOR UPDATE) rồi gọi phép gộp của
// tonghop.go; onCreated ghi thêm sự kiện rating.aggregated vào outbox trong
// cùng tx (ReviewEventDispatcher.emitAggregated, review-event.dispatcher.ts:135).
package review

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
)

// Hằng của review/constants/review-events.ts và @RabbitSubscribe.
const (
	tenConsumerTongHop = "review.aggregation" // consumerName
	exchangeReview     = "review.events"      // REVIEW_EVENTS_EXCHANGE
	dlxReview          = "review.events.dlx"  // REVIEW_DLX_EXCHANGE
	suKienTongHop      = "rating.aggregated"  // REVIEW_ROUTING_KEYS.AGGREGATED
	loaiSanPham        = "Product"            // OUTBOX_AGGREGATE_TYPES.PRODUCT
)

// ConsumerTongHop trả 4 consumer của ReviewAggregationConsumer. queueOptions
// của Nest: { durable: true, deadLetterExchange: 'review.events.dlx' } —
// amqplib đổi deadLetterExchange thành argument x-dead-letter-exchange, không
// thêm argument nào khác.
func ConsumerTongHop(m *Module) []inbox.Consumer {
	th := m.th
	c := func(queue, rk string, h func(context.Context, pgx.Tx, jsbody.Value) error) inbox.Consumer {
		return inbox.Consumer{
			TenNest:    tenConsumerTongHop,
			Queue:      queue,
			Exchange:   exchangeReview,
			RoutingKey: rk,
			QueueArgs:  amqp.Table{"x-dead-letter-exchange": dlxReview},
			Durable:    true,
			Handler: func(ctx context.Context, tx pgx.Tx, body []byte) error {
				p, err := jsbody.Parse(body) // inbox đã kiểm thân là JSON
				if err != nil {
					return err
				}
				if p.Kieu() == jsbody.KieuNull { // p.productId trên null ⇒ TypeError
					return errPayloadNull
				}
				// FOR UPDATE: khoá dòng sản phẩm tới hết tx (mọi handler).
				if err := khoaSanPham(ctx, catalogdb.New(tx), truong(p, "productId")); err != nil {
					return err
				}
				return h(ctx, tx, p)
			},
		}
	}
	return []inbox.Consumer{
		c("review.aggregation.created.q", "review.created", th.onCreated),
		c("review.aggregation.edited.q", "review.edited", th.onEdited),
		c("review.aggregation.removed.q", "review.removed", th.onRemoved),
		c("review.aggregation.status.q", "review.status_changed", th.onStatusChanged),
	}
}

var (
	errPayloadNull      = errors.New("review.aggregation: payload null (Cannot read properties of null)")
	errIDKieuKhongHopLe = errors.New("review.aggregation: productId không phải chuỗi, null hay undefined ($queryRaw ép ::uuid lỗi)")
)

// truong = p[k] của payload: object ⇒ thuộc tính riêng; số, chuỗi, bool,
// mảng ⇒ undefined (không tên trường nào ở đây có trên prototype của chúng).
func truong(p jsbody.Value, k string) jsbody.Value {
	v, _ := p.Lay(k)
	return v
}

// khoaSanPham = $queryRaw`SELECT id … WHERE id = ${p.productId}::uuid FOR
// UPDATE`: undefined/null ⇒ tham số NULL ⇒ 0 dòng, không lỗi; chuỗi ⇒
// Postgres tự ép (hỏng ⇒ 22P02); số, bool, mảng, object ⇒ Postgres từ chối
// ép sang uuid ⇒ lỗi (Go trả lỗi luôn, cùng kết cục: rollback, Nack).
func khoaSanPham(ctx context.Context, q *catalogdb.Queries, id jsbody.Value) error {
	var tham *string
	switch id.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
	case jsbody.KieuChuoi:
		s := id.ChuoiUTF8()
		tham = &s
	default:
		return errIDKieuKhongHopLe
	}
	_, err := q.KhoaSanPhamTongHop(ctx, tham)
	return err
}

// onCreated: applyCreate rồi emitAggregated({ productId, avgRating: avg chưa
// làm tròn, reviewCount }) trong cùng tx.
func (s *tongHop) onCreated(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	id := truong(p, "productId")
	avg, n, err := s.applyCreate(ctx, catalogdb.New(tx), id, truong(p, "rating"))
	if err != nil {
		return err
	}
	ma := id.ChuoiWTF8() // applyCreate đã bảo đảm là chuỗi Postgres nhận làm uuid
	return outbox.Ghi(ctx, tx, outbox.SuKien{
		AggregateType: loaiSanPham, AggregateID: ma, EventType: suKienTongHop,
		Payload: payloadTongHop(ma, avg, n),
	}, s.luc())
}

// payloadTongHop = JSON.stringify(RatingAggregatedPayload) theo thứ tự khoá
// của object literal Nest; avgRating NaN ⇒ null như JSON.stringify.
func payloadTongHop(productID string, avg float64, n int32) []byte {
	b := append([]byte(`{"productId":`), jsjson.AppendChuoi(nil, productID)...)
	b = append(b, `,"avgRating":`...)
	b = jsjson.AppendSo(b, avg)
	b = append(b, `,"reviewCount":`...)
	b = jsjson.AppendSo(b, float64(n))
	return append(b, '}')
}

// onEdited: PUBLISHED/FLAGGED tính vào điểm. in→in: applyEdit khi rating
// đổi (so nghiêm); out→in: applyCreate rating mới; in→out: applyRemove rating
// cũ; out→out: không làm gì.
func (s *tongHop) onEdited(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	q := catalogdb.New(tx)
	id, cu, moi := truong(p, "productId"), truong(p, "oldRating"), truong(p, "newRating")
	co, se := tinhVaoDiem(truong(p, "prevStatus")), tinhVaoDiem(truong(p, "nextStatus"))
	switch {
	case co && se:
		if !bangNhauJS(cu, moi) {
			return s.applyEdit(ctx, q, id, cu, moi)
		}
	case !co && se:
		_, _, err := s.applyCreate(ctx, q, id, moi)
		return err
	case co && !se:
		return s.applyRemove(ctx, q, id, cu)
	}
	return nil
}

func (s *tongHop) onRemoved(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	return s.applyRemove(ctx, catalogdb.New(tx), truong(p, "productId"), truong(p, "rating"))
}

func (s *tongHop) onStatusChanged(ctx context.Context, tx pgx.Tx, p jsbody.Value) error {
	return s.applyStatusChange(ctx, catalogdb.New(tx), truong(p, "productId"), truong(p, "rating"),
		truong(p, "prevStatus"), truong(p, "nextStatus"))
}
