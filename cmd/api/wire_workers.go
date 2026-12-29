// cmd/api/wire_workers.go
//
// Wiring worker chạy ngầm của SP4a, SP4b, SP5 (spec SP4 §3.4; ADR-004 §5): dựng các
// worker có tên trong GO_WORKERS_ON (config.WorkersOn) từ bangWorker, khai
// topology RabbitMQ lúc boot nếu có worker cần MQ (publisher và inbox khai lại
// trên channel mới sau khi nối lại, như Golevelup), khởi động chúng, và đăng ký
// tắt máy hai bước vào lifecycle (pha 1 Dung, pha 2 Cho; pha 3 mq-close của
// main.go đóng channel theo connection).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/review"
	"github.com/ddevtk/flash-sale-golang/internal/flashsale"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/internal/search"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment"
)

// dongBangWorker là một dòng của bangWorker.
//
// Tao dựng worker từ các handle hạ tầng của routerDeps, không dial hay chạy
// gì (việc đó ở Worker.Chay). Worker có transaction (consumer inbox, cron ghi
// Postgres) PHẢI lấy hạn tx bằng pg.HanTxTheoEnv(d.Cfg.Env), như mọi
// prisma.$transaction của Nest; pg.HanTx{} (zero) nghĩa là hết hạn ngay, mọi
// message sẽ Nack. Worker publish dùng d.MQ.NewPublisher() (mở channel lười,
// broker đứt lúc boot không làm hỏng việc dựng).
type dongBangWorker struct {
	// CanMQ: worker publish hay consume RabbitMQ ⇒ topology (exchange, DLX,
	// DLQ) phải có trên broker trước Chay (QueueBind cần exchange).
	CanMQ bool
	Tao   func(d routerDeps) (worker.Worker, error)
}

// bangWorker: tên worker (worker.TatCa) → cách dựng. Task 7–12 của SP4a thêm
// dần mỗi worker một dòng; tên bật trong GO_WORKERS_ON mà chưa có dòng ⇒
// không boot. Test tráo biến này.
var bangWorker = map[string]dongBangWorker{
	worker.OutboxPublisher:     {CanMQ: true, Tao: taoOutboxPublisher},
	worker.OutboxCleanup:       {Tao: taoOutboxCleanup},
	worker.IdempotencyCleanup:  {Tao: taoIdempotencyCleanup},
	worker.ReviewAggregation:   {CanMQ: true, Tao: taoReviewAggregation},
	worker.ProductView:         {CanMQ: true, Tao: taoProductView},
	worker.SearchSync:          {CanMQ: true, Tao: taoSearchSync},
	worker.SearchCategoryMoved: {CanMQ: true, Tao: taoSearchCategoryMoved},
	worker.SearchLogPartition:  {Tao: taoSearchLogPartition},
	worker.SearchPopular:       {Tao: taoSearchPopular},
	worker.FileGC:              {Tao: taoFileGC},
	worker.PaymentExpiry:       {Tao: taoPaymentExpiry},
	worker.OrderExpiry:         {Tao: taoOrderExpiry},
	worker.OrderAutoComplete:   {Tao: taoOrderAutoComplete},
	worker.StockReservation:    {CanMQ: true, Tao: taoStockReservation},
	worker.FlashSale:           {Tao: taoFlashSale},
	worker.FlashSaleMetrics:    {Tao: taoFlashSaleMetrics},

	worker.NotificationEmail:    {Tao: taoNotificationEmail},
	worker.NotificationDispatch: {CanMQ: true, Tao: taoNotificationDispatch},
}

// taoOutboxPublisher: cron mỗi giây publish outbox PENDING qua publisher
// confirm riêng của worker (kênh mở lười) và breaker rabbitmq-publish của
// process, timeout và ngưỡng lỗi theo RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS /
// _ERROR_THR_PCT. Metric cb_*{name="rabbitmq-publish"} qua bộ dùng chung
// d.MetricBreaker (cảnh báo CircuitBreakerOpen của Nest).
func taoOutboxPublisher(d routerDeps) (worker.Worker, error) {
	br := breaker.New(cauHinhBreakerPublish(d), d.Logger, d.MetricBreaker)
	p := outbox.NewPublisher(d.Pool, d.MQ.NewPublisher(), br, d.Logger)
	return cron.NewWorker(p.Job(), d.Drain, d.Logger), nil
}

// cauHinhBreakerPublish: cấu hình breaker rabbitmq-publish từ env đã nạp.
func cauHinhBreakerPublish(d routerDeps) breaker.Config {
	return outbox.CauHinhBreaker(d.Cfg.ResilienceRabbitMQPublishTimeoutMS, d.Cfg.ResilienceRabbitMQPublishErrorThrPct)
}

// taoOutboxCleanup: cron mỗi giờ xoá outbox PUBLISHED quá 7 ngày dưới khoá
// advisory hashtext('outbox-cleanup-cron'), tx có hạn như PrismaService
// (pg.HanTxTheoEnv). Không cần MQ.
func taoOutboxCleanup(d routerDeps) (worker.Worker, error) {
	return cron.NewWorker(outbox.JobDonDep(d.Pool, pg.HanTxTheoEnv(d.Cfg.Env), d.Logger), d.Drain, d.Logger), nil
}

// taoIdempotencyCleanup: cron mỗi giờ xoá idempotency key hết hạn
// (expires_at < NOW()) dưới khoá advisory hashtext('idempotency-cleanup-cron'),
// tx có hạn như PrismaService (pg.HanTxTheoEnv). Không cần MQ.
func taoIdempotencyCleanup(d routerDeps) (worker.Worker, error) {
	return cron.NewWorker(idempotency.JobDonDep(d.Pool, pg.HanTxTheoEnv(d.Cfg.Env), d.Logger), d.Drain, d.Logger), nil
}

// taoReviewAggregation: 4 consumer review.aggregation.*.q (prefetch 10, lỗi
// ⇒ Nack sang review.events.dlx) gộp điểm đánh giá vào catalog.products và
// ghi rating.aggregated vào outbox, mỗi message một tx có hạn như
// PrismaService (pg.HanTxTheoEnv). Module review dựng riêng cho worker: chỉ
// cần pool, đồng hồ và logger (không mount route).
func taoReviewAggregation(d routerDeps) (worker.Worker, error) {
	m := review.New(review.Deps{DB: d.Pool, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger})
	return inbox.NewWorker(worker.ReviewAggregation, d.MQ, d.Pool, review.ConsumerTongHop(m),
		pg.HanTxTheoEnv(d.Cfg.Env), d.Drain, d.Logger), nil
}

// taoProductView: 9 consumer product-view.*.q (prefetch 10, lỗi ⇒ Nack sang
// DLX của exchange nguồn) dựng lại catalog.product_view và ghi
// product-view.updated vào outbox, mỗi message một tx có hạn như
// PrismaService (pg.HanTxTheoEnv); applyRatingUpdate/applyStockUpdate chạy tx
// riêng cùng hạn (Nest: PrismaService toàn cục, ngoài tx dispatch).
func taoProductView(d routerDeps) (worker.Worker, error) {
	han := pg.HanTxTheoEnv(d.Cfg.Env)
	g := productview.NewGhi(d.Pool, han, d.Now, d.Logger)
	return inbox.NewWorker(worker.ProductView, d.MQ, d.Pool, productview.Consumers(g), han, d.Drain, d.Logger), nil
}

// breakerESBulkIndex: MỘT breaker es-bulk-index cho cả process, chung cho hai
// worker search (Nest: breaker dính theo tên trong CircuitBreakerService,
// singleton của process), timeout theo RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS.
// Metric cb_*{name="es-bulk-index"} qua bộ dùng chung d.MetricBreaker. Dựng ở
// lần gọi đầu (test đặt lại motBulkES/brBulkES để dựng lại với deps khác).
func breakerESBulkIndex(d routerDeps) *breaker.Breaker {
	motBulkES.Do(func() {
		brBulkES = breaker.New(search.CauHinhBreakerESBulkIndex(d.Cfg.ResilienceESBulkIndexTimeoutMS), d.Logger, d.MetricBreaker)
	})
	return brBulkES
}

var (
	motBulkES sync.Once
	brBulkES  *breaker.Breaker
)

// taoSearchSync: consumer search.sync.product-view (prefetch 10, lỗi ⇒ Nack
// sang product-view.events.dlx) đưa view vào ES (PUT hay DELETE alias
// products) qua breaker es-bulk-index; tx dispatch chỉ giữ dòng khử trùng,
// có hạn như PrismaService (pg.HanTxTheoEnv). Client ES dùng chung của
// routerDeps (như provider duy nhất của Nest). Metric
// search_sync_events_total{event_type,status} vào registry của d.Obs.
func taoSearchSync(d routerDeps) (worker.Worker, error) {
	s := search.NewDongBo(d.ES, productview.NewReader(d.Pool), breakerESBulkIndex(d), d.Logger)
	return inbox.NewWorker(worker.SearchSync, d.MQ, d.Pool, []inbox.Consumer{search.ConsumerDongBo(s, d.Obs.Registry())},
		pg.HanTxTheoEnv(d.Cfg.Env), d.Drain, d.Logger), nil
}

// taoSearchCategoryMoved: consumer search.sync.category-moved (prefetch 10,
// lỗi ⇒ Nack sang search.events.dlx) reindex một lô (200) của cây danh mục
// rồi, nếu còn lô, ghi category.moved kế tiếp vào outbox trong tx dispatch
// (created_at theo đồng hồ app d.Now).
func taoSearchCategoryMoved(d routerDeps) (worker.Worker, error) {
	s := search.NewDongBo(d.ES, productview.NewReader(d.Pool), breakerESBulkIndex(d), d.Logger)
	return inbox.NewWorker(worker.SearchCategoryMoved, d.MQ, d.Pool, []inbox.Consumer{search.ConsumerCategoryMoved(s, d.Now)},
		pg.HanTxTheoEnv(d.Cfg.Env), d.Drain, d.Logger), nil
}

// cronSearch dựng phần chạy ngầm của module search trên pool, Redis và đồng
// hồ của routerDeps; metric search_popular_refresh_errors_total vào registry
// riêng của d.Obs (dùng chung collector với route popular của search.New).
func cronSearch(d routerDeps) *search.Cron {
	return search.NewCron(search.DepsCron{Pool: d.Pool, Redis: d.Redis, Now: d.Now, Log: d.Logger,
		Metric: d.Obs.Registry()})
}

// taoSearchLogPartition: cron 01:00 ICT ngày 1 mỗi tháng tạo partition
// search.search_log tháng UTC kế tiếp rồi DROP partition quá 90 ngày (NB-015
// port nguyên). Không khoá, không MQ.
func taoSearchLogPartition(d routerDeps) (worker.Worker, error) {
	return cron.NewWorker(cronSearch(d).JobPartition(), d.Drain, d.Logger), nil
}

// taoSearchPopular: cron 02:00 ICT mỗi ngày ghi top 20 truy vấn 7 ngày vào
// search:popular:v1:top20 (EX 3600). Không khoá, không MQ.
func taoSearchPopular(d routerDeps) (worker.Worker, error) {
	return cron.NewWorker(cronSearch(d).JobPopular(), d.Drain, d.Logger), nil
}

// taoFileGC: cron mỗi giờ dọn file mồ côi trên MinIO và platform.file_objects
// dưới khoá Redis cron:file-garbage-collector (EX 600 NX). Thiếu
// MINIO_ENDPOINT/MINIO_BUCKET ⇒ không boot (Nest getOrThrow MINIO_*). Không
// MQ.
func taoFileGC(d routerDeps) (worker.Worker, error) {
	kho := khoFile(d)
	if err := kho.SanSang(); err != nil {
		return worker.Worker{}, err
	}
	return cron.NewWorker(kho.JobDonFile(), d.Drain, d.Logger), nil
}

// taoPaymentExpiry: cron mỗi phút đóng payment PENDING quá hạn và huỷ đơn của
// nhóm dưới khoá Redis cron:payment-expire (chung với Nest). Không MQ: sự kiện
// order.cancelled đi qua outbox.
func taoPaymentExpiry(d routerDeps) (worker.Worker, error) {
	h := payment.NewHetHan(payment.DepsHetHan{DB: d.Pool, Redis: d.Redis, Env: d.Cfg.Env, Now: d.Now, Logger: d.Logger,
		Chuyen:  order.NewChuyen(order.ChuyenDeps{Redis: d.Redis, Now: d.Now, Logger: d.Logger}),
		PhutHan: d.Cfg.PaymentTimeoutMinutes, LoToiDa: d.Cfg.PaymentExpiryBatchSize,
		GiuKhoa: time.Duration(d.Cfg.PaymentExpiryLockTTLSeconds) * time.Second})
	return cron.NewWorker(h.Job(), d.Drain, d.Logger), nil
}

// taoOrderExpiry: cron mỗi phút huỷ đơn PENDING quá 15'30". Không khoá Redis:
// SKIP LOCKED chia đơn giữa Go, Nest và các pod. Không MQ: consumer của Nest trả
// kho khi nhận order.cancelled từ outbox.
func taoOrderExpiry(d routerDeps) (worker.Worker, error) {
	h := order.NewHetHan(order.DepsHetHan{DB: d.Pool, Now: d.Now, Logger: d.Logger,
		Chuyen: order.NewChuyen(order.ChuyenDeps{Redis: d.Redis, Now: d.Now, Logger: d.Logger})})
	return cron.NewWorker(h.Job(), d.Drain, d.Logger), nil
}

// taoOrderAutoComplete: cron mỗi giờ hoàn tất đơn DELIVERED quá 7 ngày, dưới khoá
// Redis cron:order-auto-complete chung với Nest. Mỗi đơn một transaction.
func taoOrderAutoComplete(d routerDeps) (worker.Worker, error) {
	h := order.NewHoanTat(order.DepsHoanTat{DB: d.Pool, Redis: d.Redis, Now: d.Now, Logger: d.Logger,
		Chuyen: order.NewChuyen(order.ChuyenDeps{DB: d.Pool, Redis: d.Redis, Env: d.Cfg.Env, Now: d.Now, Logger: d.Logger})})
	return cron.NewWorker(h.Job(), d.Drain, d.Logger), nil
}

// depsFlashNgam là hạ tầng của ba worker flash sale (SP5 lát 2).
func depsFlashNgam(d routerDeps) flashsale.DepsNgam {
	return flashsale.DepsNgam{DB: d.Pool, Redis: d.RedisNgam, Phat: phatCua(d), Env: d.Cfg.Env, Now: d.Now, Logger: d.Logger, Registry: d.Obs.Registry()}
}

// taoStockReservation: consumer orders.stock-reservation.q (prefetch 10, lỗi ⇒ Nack sang
// orders.dlx) trả kho cho MỌI đơn bị huỷ, kể cả đơn thường.
func taoStockReservation(d routerDeps) (worker.Worker, error) {
	return inbox.NewWorker(worker.StockReservation, d.MQ, d.Pool, []inbox.Consumer{flashsale.ConsumerTraKho(depsFlashNgam(d))},
		pg.HanTxTheoEnv(d.Cfg.Env), d.Drain, d.Logger), nil
}

// taoFlashSale: vòng lặp đưa chiến dịch qua vòng đời, lịch đọc từ DB (ID-047). Chỉ bật khi
// Nest đã tắt worker cùng tên: hai bên cùng chạy là phát vé gấp đôi.
func taoFlashSale(d routerDeps) (worker.Worker, error) {
	return flashsale.NewLich(depsFlashNgam(d)).Worker(d.Drain), nil
}

// taoFlashSaleMetrics: cron mỗi 30 giây đặt flash_sale_stock_remaining và
// flash_sale_queue_depth vào registry của d.Obs.
func taoFlashSaleMetrics(d routerDeps) (worker.Worker, error) {
	return cron.NewWorker(flashsale.JobSoDo(depsFlashNgam(d)), d.Drain, d.Logger), nil
}

// khaiTopologyMQ khai topology Nest (mq.KhaiTopology) trên một channel tạm
// rồi đóng nó, lúc boot. Sau khi nối lại, publisher (mỗi channel confirm mới)
// và inbox (trước khi đăng ký lại) tự khai lại. Biến gói để test tráo bản giả
// (không có broker cục bộ).
var khaiTopologyMQ = func(c *mq.Conn) error {
	ch, err := c.Channel()
	if err != nil {
		return fmt.Errorf("mở channel khai topology: %w", err)
	}
	defer func() { _ = ch.Close() }()
	return mq.KhaiTopology(ch)
}

// dungWorkers dựng các worker có tên trong bat (đã qua worker.PhanTich), giữ
// thứ tự của bat. Mọi tên chưa có dòng trong bangWorker được nêu trong MỘT
// lỗi, trước khi dựng hay chạm broker. Có ≥ 1 worker CanMQ ⇒ khai topology
// đúng một lần (đồng bộ, lỗi ⇒ không boot: mq.New đã fail-fast khi broker
// không với tới, nên lỗi ở đây là broker từ chối khai báo). bat rỗng ⇒ slice
// rỗng, không chạm gì.
func dungWorkers(d routerDeps, bat []string) ([]worker.Worker, error) {
	var thieu []string
	for _, ten := range bat {
		if _, ok := bangWorker[ten]; !ok {
			thieu = append(thieu, ten)
		}
	}
	if len(thieu) > 0 {
		return nil, fmt.Errorf("worker chưa được port sang Go: %s", strings.Join(thieu, ", "))
	}

	ws := make([]worker.Worker, 0, len(bat))
	canMQ := false
	for _, ten := range bat {
		dong := bangWorker[ten]
		w, err := dong.Tao(d)
		if err != nil {
			return nil, fmt.Errorf("dựng worker %s: %w", ten, err)
		}
		if w.Ten != ten {
			return nil, fmt.Errorf("dòng %s của bangWorker dựng worker tên %q", ten, w.Ten)
		}
		ws = append(ws, w)
		canMQ = canMQ || dong.CanMQ
	}
	if canMQ {
		if err := khaiTopologyMQ(d.MQ); err != nil {
			return nil, fmt.Errorf("khai topology rabbitmq: %w", err)
		}
	}
	return ws, nil
}

// chayWorkers gọi Chay của từng worker theo thứ tự. Worker đầu tiên lỗi ⇒
// dừng và trả lỗi nêu tên (không boot); các worker đã chạy không được dừng
// lại ở đây vì tiến trình sắp thoát: message chưa ack quay lại queue.
func chayWorkers(ctx context.Context, log *slog.Logger, ws []worker.Worker) error {
	for _, w := range ws {
		if err := w.Chay(ctx); err != nil {
			return fmt.Errorf("khởi động worker %s: %w", w.Ten, err)
		}
		log.Info("worker chạy ngầm đã bật", slog.String("worker", w.Ten))
	}
	return nil
}

// dangKyTatWorkers đăng ký tắt worker vào sd: pha 1 "workers-stop" gọi Dung
// của mọi worker (ngừng nhận message, ngừng nhịp cron mới), song song với
// readiness-flip và http-stop-accepting; pha 2 "workers-drain" gọi Cho (chờ
// việc đang chạy), song song với drain-http. Gọi TRƯỚC khi đăng ký
// drain-http. Lỗi của từng worker được gộp, nêu tên.
func dangKyTatWorkers(sd *lifecycle.Shutdown, ws []worker.Worker) {
	sd.RegisterPhase1("workers-stop", func(c context.Context) error {
		var loi []error
		for _, w := range ws {
			if err := w.Dung(c); err != nil {
				loi = append(loi, fmt.Errorf("%s: %w", w.Ten, err))
			}
		}
		return errors.Join(loi...)
	})
	sd.RegisterPhase2("workers-drain", func(c context.Context) error {
		var loi []error
		for _, w := range ws {
			if err := w.Cho(c); err != nil {
				loi = append(loi, fmt.Errorf("%s: %w", w.Ten, err))
			}
		}
		return errors.Join(loi...)
	})
}
