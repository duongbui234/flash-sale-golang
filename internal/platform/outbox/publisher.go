package outbox

// Outbox publisher: port OutboxPublisherService của Nest 475ac71
// (outbox/outbox-publisher.service.ts; spec SP4 §4.1, QĐ4-8). Mỗi giây một
// nhịp (worker "outbox-publisher"):
//
//  1. Mở MỘT tx (hạn maxWait 10 s, timeout 30 s — options truyền tay ở
//     service.ts:180), chọn tối đa 100 event PENDING tới hạn, FOR UPDATE
//     SKIP LOCKED (nhiều pod, và Nest chạy chồng với Go, khoá tập dòng rời
//     nhau, không cần leader).
//  2. Publish lần lượt cả lô, mỗi event chờ confirm của broker, qua breaker
//     rabbitmq-publish (timeout 2 s, ngưỡng lỗi 30 %, volume 10) bọc 3 lần thử
//     full jitter 200 ms → 2 s (ResilientCallService: CB(Retry(action))).
//     Mất kết nối ⇒ không publish, không chạm breaker (service.ts:208-211).
//  3. Rổ 1 (QĐ4-8): MỘT UPDATE đánh dấu PUBLISHED mọi event thành công; event
//     thất bại cập nhật từng dòng: retry_count + 1, FAILED khi >= max_retries,
//     next_retry_at = NOW() + retry_count² giây, last_error nguyên chuỗi Nest.
//     Commit.
//
// Broker chặn connection (connection.blocked: memory/disk alarm; ID-042,
// user chọn "Bỏ qua nhịp"): nhịp không làm gì — không mở tx, không chọn hay
// khoá event, không publish, không chạm breaker; event ở nguyên PENDING, không
// tăng retry_count, và tự đi tiếp khi broker bỏ chặn. Bị chặn GIỮA lô: lô dừng
// ở event gặp chặn; event đã confirm vẫn PUBLISHED, event hỏng vì lý do khác
// trước đó vẫn đi nhánh retry, còn event gặp chặn và mọi event sau nó ở
// nguyên (xem MotNhip). Nest không có nhánh này (lượt bị chặn hết giờ 2 s ở
// breaker rồi đi nhánh retry, hay tx 30 s rollback cả lô).
//
// Cửa sổ phát lại (ghi đúng, không phải "không phát trùng"): tiến trình chết
// sau khi publish và trước COMMIT ⇒ mọi UPDATE của lô rollback và CẢ LÔ (tối
// đa 100 event) được phát lại ở nhịp sau, kể cả event đã tới broker. Giữ
// nguyên so với Nest: các UPDATE của Nest cũng nằm chung một $transaction bao
// cả vòng lặp (service.ts:120-181). An toàn nhờ consumer khử trùng bằng
// platform.processed_events. Transaction giữ khoá dòng suốt lô; publish
// không đưa ra ngoài vì enum OutboxStatus không có trạng thái "đang gửi"
// (thêm cần migration Prisma, R2).
//
// Body là JSON.stringify(JSON.parse(payload jsonb)) như Prisma + golevelup
// (jsjson.Normalize): số nguyên vượt 2^53 làm tròn tới double như Nest.
// trace_context không đọc: Go không có OpenTelemetry (ID-040).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// TenPublisher là tên worker (worker.TatCa) và tên cron của Nest là
// 'outbox-publish' (chỉ dùng trong log của Nest).
const TenPublisher = "outbox-publisher"

// NoiPhat là đích publish: *mq.Publisher (production) hay bộ ghi của replay.
// Connected được kiểm trước mỗi event, như Nest kiểm amqp.connected trước
// khi vào breaker. BiChan là connection.blocked của broker (mq.Conn.BiChan;
// replay luôn false): đầu nhịp và trước mỗi event (ID-042, bỏ qua nhịp).
type NoiPhat interface {
	Publish(ctx context.Context, m mq.TinNhan) error
	Connected() bool
	BiChan() bool
}

// Tuỳ chọn retry của publishOne (service.ts:244). last_error 'AMQP publish
// returned false' nằm nguyên chữ trong câu GhiThatBai.
const (
	soLanThu = 3                      // maxAttempts
	treCoSo  = 200 * time.Millisecond // baseDelayMs
	treToiDa = 2 * time.Second        // maxDelayMs
)

// hanTx: { timeout: 30_000, maxWait: 10_000 } truyền tay cho $transaction
// (service.ts:180), không theo NODE_ENV.
var hanTx = pg.HanTx{Cho: 10 * time.Second, Tong: 30 * time.Second}

// CauHinhBreaker là cfg.targets['rabbitmq-publish'] của resilience.config.ts:38-44
// (baseDefaults rollingCountTimeout 10 s; volumeThreshold 10, resetTimeout
// 15 000), timeout = RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS
// (config.ResilienceRabbitMQPublishTimeoutMS, mặc định 2000) và
// errorThresholdPercentage = RESILIENCE_RABBITMQ_PUBLISH_ERROR_THR_PCT
// (config.ResilienceRabbitMQPublishErrorThrPct, mặc định 30), cộng số bucket
// mặc định của opossum (10).
//
// Tham số ≤ 0 (chỉ gặp khi test dựng config.Config bằng literal hay truyền 0;
// config.Load luôn cho timeout ≥ 100, ngưỡng 1..100) là mặc định 2000 / 30.
func CauHinhBreaker(timeoutMS, nguongLoiPhanTram float64) breaker.Config {
	if timeoutMS <= 0 {
		timeoutMS = 2000
	}
	if nguongLoiPhanTram <= 0 {
		nguongLoiPhanTram = 30
	}
	return breaker.Config{
		Ten:               "rabbitmq-publish",
		Timeout:           time.Duration(timeoutMS * float64(time.Millisecond)),
		NguongLoiPhanTram: nguongLoiPhanTram,
		NguongLuot:        10,
		CuaSo:             10 * time.Second,
		SoBucket:          10,
		ThoiGianMo:        15 * time.Second,
	}
}

// Publisher là outbox publisher. Một Publisher (và một breaker) cho cả
// process, như breaker dính theo tên của Nest.
type Publisher struct {
	pool *pgxpool.Pool
	noi  NoiPhat
	br   *breaker.Breaker
	log  *slog.Logger
	now  func() time.Time // timestamp của message (giây Unix)
	han  pg.HanTx
	// ngu chờ giữa hai lần thử, dừng theo ctx; ngauNhien là Math.random của
	// full jitter. Test thay.
	ngu       func(ctx context.Context, d time.Duration) error
	ngauNhien func() float64
	// dangChan: đang trong một đợt broker chặn connection — log warn một lần
	// khi vào đợt, info một lần khi ra (không log mỗi giây).
	dangChan atomic.Bool
}

// ketQuaPhat là kết cục publish một event trong lô.
type ketQuaPhat uint8

const (
	daGui     ketQuaPhat = iota // broker confirm ⇒ PUBLISHED
	hong                        // nhánh retry/FAILED như Nest
	gapBiChan                   // broker chặn connection ⇒ dừng lô, event ở nguyên
)

// NewPublisher dựng publisher trên pool, đích p và breaker br (dựng bằng
// CauHinhBreaker). log nil ⇒ slog.Default().
func NewPublisher(pool *pgxpool.Pool, p NoiPhat, br *breaker.Breaker, log *slog.Logger) *Publisher {
	if log == nil {
		log = slog.Default()
	}
	return &Publisher{pool: pool, noi: p, br: br, log: log, now: clock.NowUTC, han: hanTx,
		ngu: nguTheoCtx, ngauNhien: rand.Float64}
}

// Job là cron mỗi giây của publisher (@Cron(EVERY_SECOND) của Nest). Lỗi
// của nhịp chỉ log, nhịp sau chạy tiếp (catch của publishPending).
func (p *Publisher) Job() cron.Job {
	return cron.Job{Ten: TenPublisher, BieuThuc: "* * * * * *", Chay: func(ctx context.Context) {
		if _, _, err := p.MotNhip(ctx); err != nil {
			p.log.ErrorContext(ctx, "Outbox publish tick failed", slog.String("err", err.Error()))
		}
	}}
}

// MotNhip chạy một nhịp: số event đã publish, số event thất bại (về nhánh
// retry/FAILED), và lỗi khi tx hỏng (cả lô rollback, không UPDATE nào giữ).
//
// Broker đang chặn connection ⇒ trả (0, 0, nil) ngay, không câu SQL nào (bỏ
// qua nhịp, ID-042).
func (p *Publisher) MotNhip(ctx context.Context) (daPhat, thatBai int, err error) {
	if p.biChan() {
		p.vaoChan(ctx)
		return 0, 0, nil
	}
	p.raChan(ctx)
	batDau := clock.NowMono()
	tx, err := pg.BatDauTxHan(ctx, p.pool, p.han, p.log)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	err = tx.Chay(ctx, func(ctx context.Context, t pgx.Tx) error {
		q := platformdb.New(t)
		ds, err := q.ChonSuKienCho(ctx)
		if err != nil {
			return err
		}
		var ok []int64
		var loi []platformdb.ChonSuKienChoRow
	lo:
		for _, e := range ds {
			// tx quá hạn 30 s: Nest dừng ở câu UPDATE kế (P2028) và rollback,
			// không publish thêm.
			if err := ctx.Err(); err != nil {
				return err
			}
			switch p.phatMot(ctx, e) {
			case daGui:
				ok = append(ok, e.ID)
			case hong:
				loi = append(loi, e)
			case gapBiChan:
				// Broker chặn giữa lô: dừng, e và mọi event sau nó không
				// UPDATE (vẫn PENDING, retry_count giữ nguyên; COMMIT nhả khoá
				// dòng). Kết quả của các event trước e vẫn ghi như thường.
				p.vaoChan(ctx)
				break lo
			}
		}
		if len(ok) > 0 {
			if err := q.DanhDauDaPhat(ctx, ok); err != nil {
				return err
			}
		}
		for _, e := range loi {
			moi := e.RetryCount + 1
			tt := "PENDING"
			if moi >= e.MaxRetries {
				tt = "FAILED"
			}
			if err := q.GhiThatBai(ctx, platformdb.GhiThatBaiParams{RetryCount: moi, Status: tt, SoGiay: moi * moi, ID: e.ID}); err != nil {
				return err
			}
			if tt == "FAILED" {
				p.log.ErrorContext(ctx, fmt.Sprintf("Outbox event %d reached max retries (%d) — marked FAILED. Manual intervention needed.",
					e.ID, e.MaxRetries))
			}
		}
		daPhat, thatBai = len(ok), len(loi)
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, err
	}
	if daPhat > 0 || thatBai > 0 {
		p.log.InfoContext(ctx, fmt.Sprintf("Outbox tick: published=%d failed=%d duration=%dms",
			daPhat, thatBai, clock.NowMono().Sub(batDau).Milliseconds()))
	}
	return daPhat, thatBai, nil
}

// biChan: broker đang chặn connection đang sống. Mất kết nối thắng cờ chặn
// (mq.Conn giữ cờ của connection đã đứt tới khi nối lại): mất kết nối đi
// nhánh retry của Nest.
func (p *Publisher) biChan() bool { return p.noi.Connected() && p.noi.BiChan() }

// vaoChan ghi warn khi bắt đầu một đợt bị chặn (một lần mỗi đợt).
func (p *Publisher) vaoChan(ctx context.Context) {
	if !p.dangChan.Swap(true) {
		p.log.WarnContext(ctx, "Outbox publish paused: broker blocked the AMQP connection (connection.blocked) — "+
			"skipping ticks, events stay PENDING until unblocked")
	}
}

// raChan ghi info khi nhịp đầu tiên chạy lại sau một đợt bị chặn.
func (p *Publisher) raChan(ctx context.Context) {
	if p.dangChan.Swap(false) {
		p.log.InfoContext(ctx, "Outbox publish resumed: broker unblocked the AMQP connection")
	}
}

// phatMot là publishOne của Nest: daGui khi broker đã confirm, hong khi lỗi
// (nhánh retry), gapBiChan khi broker chặn connection (ID-042): trước khi vào
// breaker (cờ đã bật ⇒ không lời gọi breaker nào) hay ngay trong lượt publish
// (mq.ErrBiChan; lượt ấy đã ở trong breaker nên là một failure, như lượt hết
// giờ của Nest).
func (p *Publisher) phatMot(ctx context.Context, e platformdb.ChonSuKienChoRow) ketQuaPhat {
	if !p.noi.Connected() {
		p.log.DebugContext(ctx, fmt.Sprintf("AMQP disconnected — skip publish event %d, will retry next tick", e.ID))
		return hong
	}
	if p.noi.BiChan() {
		return gapBiChan
	}
	id := strconv.FormatInt(e.ID, 10)
	// Breaker tự cắt ở Timeout; ctx của tx (hạn 30 s) không đi vào breaker để
	// tx quá hạn không thành failure của rabbitmq-publish (Nest: action không
	// thấy hạn của Prisma).
	err := p.br.Do(context.WithoutCancel(ctx), func(ctx context.Context) error {
		than, err := thanNhuNest(e.Payload)
		if err != nil {
			return err
		}
		m := mq.TinNhan{
			Exchange:   ExchangeCua(e.AggregateType),
			RoutingKey: e.EventType,
			Body:       than,
			MessageID:  id,
			Type:       e.EventType,
			Timestamp:  p.now(),
			Headers: amqp.Table{
				"x-aggregate-type": e.AggregateType,
				"x-aggregate-id":   e.AggregateID,
				"x-event-id":       id,
			},
		}
		return p.thuLai(ctx, func(ctx context.Context) error { return p.noi.Publish(ctx, m) })
	})
	if errors.Is(err, mq.ErrBiChan) {
		return gapBiChan
	}
	if err != nil {
		p.log.WarnContext(ctx, fmt.Sprintf("AMQP publish failed for event %d (%s): %s", e.ID, e.EventType, err.Error()))
		return hong
	}
	return daGui
}

// thanNhuNest: body golevelup gửi cho payload jsonb — JSON.stringify của giá
// trị Prisma JSON.parse ra; giá trị null ⇒ Buffer rỗng (connection.js:617-622).
// Lỗi (lồng quá sâu) là lỗi của action, như RangeError của JSON.stringify.
func thanNhuNest(payload []byte) ([]byte, error) {
	b, err := jsjson.Normalize(payload)
	if err != nil {
		return nil, err
	}
	if string(b) == "null" {
		return []byte{}, nil
	}
	return b, nil
}

// thuLai là RetryService.execute với { maxAttempts 3, baseDelayMs 200,
// maxDelayMs 2000 }, full jitter, retryOn = isRetryable. Hết lượt ⇒ lỗi cuối.
func (p *Publisher) thuLai(ctx context.Context, f func(context.Context) error) error {
	var loi error
	for lan := 1; lan <= soLanThu; lan++ {
		loi = f(ctx)
		if loi == nil {
			if lan > 1 {
				p.log.InfoContext(ctx, "retry_succeeded", slog.String("name", "rabbitmq-publish"), slog.Int("attempt", lan))
			}
			return nil
		}
		if lan == soLanThu || !coTheThuLai(loi) {
			break
		}
		d := doTre(lan, p.ngauNhien())
		p.log.WarnContext(ctx, "retry_attempt", slog.String("name", "rabbitmq-publish"), slog.Int("attempt", lan),
			slog.Float64("delayMs", float64(d)/float64(time.Millisecond)))
		if p.ngu(ctx, d) != nil {
			break // breaker đã hết giờ và huỷ ctx
		}
	}
	return loi
}

// doTre là computeDelay full jitter: r × min(maxDelay, base × 2^(lan−1)).
func doTre(lan int, r float64) time.Duration {
	exp := math.Min(float64(treToiDa), float64(treCoSo)*math.Pow(2, float64(lan-1)))
	return time.Duration(r * exp)
}

func nguTheoCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// coTheThuLai là isRetryable của error-classifier.ts cho lỗi của đường AMQP
// (không có status HTTP): breaker mở ⇒ không; lỗi mạng ECONNRESET,
// ETIMEDOUT, ENOTFOUND, ECONNREFUSED ⇒ có; lỗi hết giờ (TimeoutError hay chữ
// "timeout") ⇒ có; còn lại (broker nack, channel đóng) ⇒ không. ctx bị huỷ
// (breaker hết giờ) ⇒ không: không còn ai chờ kết quả.
//
// mq.ErrBiChan (broker chặn connection, ID-042) ⇒ không, kể cả khi lý do của
// broker có chữ "timeout": lượt gặp chặn dừng cả lô (MotNhip), thử lại chỉ
// trả ErrBiChan lần nữa.
func coTheThuLai(err error) bool {
	if err == nil || errors.Is(err, breaker.ErrOpen) || errors.Is(err, context.Canceled) || errors.Is(err, mq.ErrBiChan) {
		return false
	}
	if errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ETIMEDOUT) || errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound {
		return true
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "timeout")
}
