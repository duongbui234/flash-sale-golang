// internal/search/dongbo_consumer.go
//
// Hai consumer của search (SP4a Task 11, spec SP4 §4.5–§4.6), chạy trong tx
// của platform/inbox (BaseConsumer.dispatch: khử trùng processed_events cùng
// tx; lỗi ⇒ rollback, Nack sang DLX):
//   - search-sync-product (search/consumers/search-sync.consumer.ts): queue
//     search.sync.product-view trên product-view.events, routing key
//     product-view.updated ⇒ UpsertProduct(productId);
//   - search-category-moved (search/consumers/search-category-moved.consumer.ts):
//     queue search.sync.category-moved trên search.events, routing key
//     category.moved ⇒ một lô ReindexCategoryBatch; còn lô sau thì ghi event
//     category.moved mới (aggregateType SearchSync) vào outbox trong CÙNG tx.
//
// Payload không qua DTO nào: kiểu sai đi tới Prisma như Nest gửi. Các phép ép
// ở đây chép đúng chỗ Nest quyết định (client Prisma từ chối, truthiness của
// JS, Buffer.from của decodeCursor) — đo bằng replay worker-search-sync và
// worker-search-category-moved.
package search

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

// consumerName, queue, exchange, routing key, DLX của hai consumer
// (search-events.ts, product-view-events.ts, hai file consumer).
const (
	TenNestDongBo      = "search-sync-product"
	TenNestCategoryDoi = "search-category-moved"

	queueDongBo    = "search.sync.product-view"
	exProductView  = "product-view.events"
	dlxProductView = "product-view.events.dlx"
	rkViewCapNhat  = "product-view.updated"

	queueCategoryDoi = "search.sync.category-moved"
	exSearch         = "search.events"
	dlxSearch        = "search.events.dlx"
	rkCategoryDoi    = "category.moved"

	// loaiSearchSync: OUTBOX_AGGREGATE_TYPES.SEARCH_SYNC (outbox-aggregate-types.ts:14).
	loaiSearchSync = "SearchSync"
)

var (
	errPayloadNull = errors.New("search: payload null (Cannot read properties of null)")
	// errPrismaTuChoi: client Prisma từ chối tham số trước khi gửi SQL
	// (PrismaClientValidationError): productId không phải chuỗi cho
	// findUnique, categoryId truthy không phải chuỗi cho where, aggregateId
	// vắng/null/không phải chuỗi cho outboxEvent.create.
	errPrismaTuChoi = errors.New("search: PrismaClientValidationError (tham số không đúng kiểu)")
)

// suKienDongBo là search_sync_events_total{event_type,status} của
// SearchMetrics.syncEvents (search-metrics.ts:49-54), tăng ở runWithMetrics
// của search-sync.consumer.ts:90-112. nil ⇒ không phát.
type suKienDongBo struct{ c *prometheus.CounterVec }

// dangKySuKienDongBo đăng ký search_sync_events_total vào reg (registry riêng
// của obs, cùng registry /api/v1/metrics phục vụ); reg nil ⇒ nil. Đã đăng ký
// (dựng worker search-sync lần hai trên cùng registry) ⇒ dùng lại collector cũ,
// như dangKyLoiPopular. Counter có nhãn: chưa có chuỗi trước lần tăng đầu,
// như prom-client của Nest.
func dangKySuKienDongBo(reg prometheus.Registerer) *suKienDongBo {
	if reg == nil {
		return nil
	}
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "search_sync_events_total",
		Help: "Search sync consumer events",
	}, []string{"event_type", "status"})
	if err := reg.Register(c); err != nil {
		var da prometheus.AlreadyRegisteredError
		cu, ok := c, false
		if errors.As(err, &da) {
			cu, ok = da.ExistingCollector.(*prometheus.CounterVec)
		}
		if !ok {
			panic(err)
		}
		c = cu
	}
	return &suKienDongBo{c: c}
}

// tang: một lần runWithMetrics xong; event_type luôn "upsert" (consumer chỉ
// gọi runWithMetrics('upsert', …)), status "ok" khi hàm bọc chạy xong, "error"
// khi nó ném.
func (m *suKienDongBo) tang(err error) {
	if m == nil {
		return
	}
	status := "ok"
	if err != nil {
		status = "error"
	}
	m.c.WithLabelValues("upsert", status).Inc()
}

// ConsumerDongBo: SearchSyncConsumer.onProductViewUpdated. queueOptions {
// durable: true, deadLetterExchange: product-view.events.dlx } — amqplib đổi
// thành argument x-dead-letter-exchange, không thêm argument nào khác.
//
// reg: registry của search_sync_events_total (nil ⇒ không phát). Nest tăng
// metric quanh lambda `() => this.sync.upsertProduct(p.productId)` bên trong
// dispatch (sau khử trùng, trong tx): message trùng không tăng; payload null
// (`p.productId` ném TypeError trong lambda), productId sai kiểu (Prisma từ
// chối trong upsertProduct) và lỗi ES đều là "error"; tx commit lỗi sau đó
// không rút lại "ok".
func ConsumerDongBo(s *DongBo, reg prometheus.Registerer) inbox.Consumer {
	m := dangKySuKienDongBo(reg)
	return inbox.Consumer{
		TenNest:    TenNestDongBo,
		Queue:      queueDongBo,
		Exchange:   exProductView,
		RoutingKey: rkViewCapNhat,
		QueueArgs:  amqp.Table{"x-dead-letter-exchange": dlxProductView},
		Durable:    true,
		Handler: func(ctx context.Context, _ pgx.Tx, body []byte) error {
			p, err := jsbody.Parse(body) // inbox đã kiểm thân là JSON
			if err != nil {
				return err
			}
			// Phần dưới là lambda Nest bọc trong runWithMetrics.
			err = func() error {
				if p.Kieu() == jsbody.KieuNull {
					return errPayloadNull
				}
				id := truong(p, "productId")
				if id.Kieu() != jsbody.KieuChuoi {
					// findUnique({where: {id}}): undefined ⇒ thiếu khoá unique;
					// null, số, bool, mảng, object ⇒ sai kiểu String.
					return errPrismaTuChoi
				}
				if err := s.UpsertProduct(ctx, id.ChuoiUTF8()); err != nil {
					s.log.ErrorContext(ctx, "search.sync.failed", slog.String("eventType", "upsert"),
						slog.String("productId", id.ChuoiUTF8()), slog.String("error", err.Error()))
					return err
				}
				return nil
			}()
			m.tang(err)
			return err
		},
	}
}

// ConsumerCategoryMoved: SearchCategoryMovedConsumer.onCategoryMoved. now là
// đồng hồ app cho created_at của dòng outbox (@default(now()) của Prisma tính
// phía client, cắt mili giây); nil ⇒ clock.NowUTC.
func ConsumerCategoryMoved(s *DongBo, now func() time.Time) inbox.Consumer {
	if now == nil {
		now = clock.NowUTC
	}
	return inbox.Consumer{
		TenNest:    TenNestCategoryDoi,
		Queue:      queueCategoryDoi,
		Exchange:   exSearch,
		RoutingKey: rkCategoryDoi,
		QueueArgs:  amqp.Table{"x-dead-letter-exchange": dlxSearch},
		Durable:    true,
		Handler: func(ctx context.Context, tx pgx.Tx, body []byte) error {
			p, err := jsbody.Parse(body)
			if err != nil {
				return err
			}
			if p.Kieu() == jsbody.KieuNull {
				return errPayloadNull
			}
			catV := truong(p, "categoryId")
			cat, err := locDanhMuc(catV)
			if err != nil {
				return err
			}
			kq, err := s.ReindexCategoryBatch(ctx, cat, idCursor(truong(p, "cursor")))
			if err != nil {
				return err
			}
			s.log.InfoContext(ctx, "search: category.moved xong một lô", slog.String("categoryId", chuoiJS(catV)),
				slog.Int("count", kq.SoLuong), slog.Int("indexed", kq.DaIndex), slog.Int("errors", kq.Loi),
				slog.Bool("conLoSau", kq.CursorSau != nil))
			if kq.CursorSau == nil {
				return nil
			}
			// writeEvent: aggregateId là categoryId nguyên giá trị; Prisma chỉ
			// nhận chuỗi (kể cả "", khi categoryId rỗng không lọc gì — NB-111).
			if catV.Kieu() != jsbody.KieuChuoi {
				return errPrismaTuChoi
			}
			c := catV.ChuoiUTF8()
			payload := jsjson.AppendChuoi([]byte(`{"categoryId":`), c)
			payload = jsjson.AppendChuoi(append(payload, `,"cursor":`...), *kq.CursorSau)
			payload = append(payload, '}')
			return outbox.Ghi(ctx, tx, outbox.SuKien{
				AggregateType: loaiSearchSync, AggregateID: c, EventType: rkCategoryDoi, Payload: payload,
			}, now().UTC().Truncate(time.Millisecond))
		},
	}
}

// locDanhMuc: `opts.categoryId ? {OR: [{categoryId}, {categoryPath: {has}}]}
// : {}` của findAllCursor. Falsy (vắng, null, "", 0, false) ⇒ nil, KHÔNG lọc
// (NB-111); chuỗi khác rỗng ⇒ lọc, nguyên văn tới Postgres (chuỗi hỏng ⇒
// 22P02); truthy khác chuỗi ⇒ Prisma từ chối trước khi gửi SQL.
func locDanhMuc(v jsbody.Value) (*string, error) {
	if !truthy(v) {
		return nil, nil
	}
	if v.Kieu() != jsbody.KieuChuoi {
		return nil, errPrismaTuChoi
	}
	s := v.ChuoiUTF8()
	return &s, nil
}

// idCursor: `cursor ?? undefined`, rồi `opts.cursor ? decodeCursor(opts.cursor)
// : null` và chỉ lấy id. decodeCursor bắt mọi lỗi (trả null ⇒ lô đầu):
// Buffer.from(x, 'base64url') của chuỗi giải lỏng như Node; mảng và
// array-like thành byte (bỏ qua encoding); kiểu khác ném TypeError.
func idCursor(v jsbody.Value) *string {
	if !truthy(v) {
		return nil
	}
	var c pagination.Cursor
	var ok bool
	if v.Kieu() == jsbody.KieuChuoi {
		c, ok = pagination.Decode(v.ChuoiWTF8())
	} else if b, co := byteCuaBuffer(v); co {
		c, ok = pagination.DecodeByte(b)
	}
	if !ok {
		return nil
	}
	return &c.ID
}

// tranArrayLike: số phần tử tối đa của array-like mà Go dựng lại; dài hơn thì
// Buffer của Node phần lớn là byte 0 (không có phần tử) nên JSON.parse luôn
// hỏng ⇒ coi như cursor hỏng.
const tranArrayLike = 1 << 20

// byteCuaBuffer: Buffer.from(v) với v không phải chuỗi (fromObject của
// node:buffer): mảng ⇒ từng phần tử ToUint8; object có `length` ⇒ số thì
// array-like (obj[0..length-1]), không phải số thì Buffer rỗng; object
// {type:'Buffer', data: mảng} ⇒ data; còn lại (số, bool, object khác) ném
// TypeError ⇒ co false.
func byteCuaBuffer(v jsbody.Value) ([]byte, bool) {
	switch v.Kieu() {
	case jsbody.KieuMang:
		m := v.Mang()
		b := make([]byte, len(m))
		for i, x := range m {
			b[i] = toUint8(x)
		}
		return b, true
	case jsbody.KieuObject:
	default:
		return nil, false
	}
	if n, co := v.Lay("length"); co && n.Kieu() != jsbody.KieuUndefined {
		if n.Kieu() != jsbody.KieuSo {
			return []byte{}, true
		}
		f := n.So()
		if math.IsNaN(f) || f <= 0 {
			return []byte{}, true
		}
		if f > tranArrayLike {
			return nil, false
		}
		b := make([]byte, int(f))
		for i := range b {
			b[i] = toUint8(truong(v, strconv.Itoa(i)))
		}
		return b, true
	}
	if t := truong(v, "type"); t.Kieu() == jsbody.KieuChuoi && t.ChuoiWTF8() == "Buffer" {
		if d := truong(v, "data"); d.Kieu() == jsbody.KieuMang {
			return byteCuaBuffer(d)
		}
	}
	return nil, false
}

// toUint8 = ToUint8(ToNumber(x)) khi TypedArray nhận một phần tử.
func toUint8(x jsbody.Value) byte {
	var f float64
	switch x.Kieu() {
	case jsbody.KieuSo:
		f = x.So()
	case jsbody.KieuBool:
		if x.Bool() {
			f = 1
		}
	case jsbody.KieuNull:
		f = 0
	case jsbody.KieuUndefined:
		f = math.NaN()
	default: // chuỗi; mảng, object qua ToPrimitive ⇒ chuỗi
		f = jsquery.ToNumber(chuoiJS(x))
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	f = math.Mod(math.Trunc(f), 256)
	if f < 0 {
		f += 256
	}
	return byte(f)
}
