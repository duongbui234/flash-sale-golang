// cmd/api/replayworker_test.go
//
// Replay mức handler của 10 worker SP4a và cron của SP4b (spec SP4 §6.1, §6.4;
// plan SP4a Task 5): app Nest offline (p-offline.mjs --module worker-<tên>: consumer/service
// THẬT, AmqpConnection và ES giả) và worker Go (replaydiff.BenGoWorker:
// inbox.XuLy / hàm job của platform/cron) chạy cùng biến thể của
// test/golden/offline/worker-<tên>.muc.jsonl (scripts/probe/sinh-muc-sp4a.mjs),
// mỗi bên một database id tất định + seed worker. Bật bằng RUN_REPLAYDIFF=1;
// một worker: -run 'TestReplayWorker/<tên>'.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/review"
	"github.com/ddevtk/flash-sale-golang/internal/flashsale"
	"github.com/ddevtk/flash-sale-golang/internal/notification"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/platform/storage"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/internal/search"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// moiTruongWorker là thứ builder của một worker nhận để dựng bên Go.
type moiTruongWorker struct {
	t     *testing.T
	G     *replaydiff.BenGo   // Pool, Redis, Seed, DatNow đã đặt
	Ms    *atomic.Int64       // đồng hồ ảo (ms Unix) của bên Go
	Redis *goredis.Client     // DB 15 dùng chung
	AMQP  *replaydiff.GhiAMQP // publisher thay thế
	ES    *replaydiff.GhiES   // URL làm ELASTICSEARCH_NODE
	S3    *replaydiff.S3Gia   // MinIO giả (dòng s3), nil ở dòng khác
	// TienTo: tiền tố kênh Socket.IO của lượt (dòng suKien).
	TienTo string
}

// dongWorker là một dòng của bảng đăng ký replay worker.
type dongWorker struct {
	ten  string            // tên worker (worker.TatCa), cũng là tên subtest
	muc  string            // file trong test/golden/offline/
	seed string            // seed nền (test/testdb/seed), cùng seed của mục p-offline
	bang []replaydiff.Bang // bảng dump
	// tenCon: tên subtest khi khác ten (dòng phụ của cùng worker, chạy với
	// cấu hình khác — vd search-sync-han-es).
	tenCon string
	// dung dựng bên Go (Consumer/Job) trên môi trường m.
	dung func(m moiTruongWorker) replaydiff.BenWorker
	// Cổng (spec SP4 §6.4): consumer/publisher toiThieu 100, mỗi biến thể 5;
	// cron toiThieu 0, mỗi biến thể 5.
	toiThieu, toiThieuBienThe int
	// envNest: biến môi trường thêm cho app Nest của dòng (t.Setenv trước
	// MoAppNest); bên Go tự đặt giá trị tương ứng trong dung.
	envNest map[string]string
	// s3: dòng dùng MinIO giả (file-gc) — mở S3Gia, đặt PROBE_MINIO_* cho app
	// Nest, bọc hai bên bằng BenS3Worker (nhật ký thao tác object so mỗi bước)
	// và đòi mọi request tới MinIO giả đúng chữ ký.
	s3 bool
	// suKien: bắt và so gói Socket.IO hai bên phát, trên tiền tố kênh riêng của lượt.
	suKien bool
}

// dangKyWorker: mỗi task SP4a 7–12 thêm một dòng.
var dangKyWorker = []dongWorker{
	{ // Task 7: publisher là "consumer/publisher" của cổng §6.4.
		ten: worker.OutboxPublisher, muc: "worker-outbox-publisher.muc.jsonl", seed: "worker-rong.sql",
		bang: []replaydiff.Bang{{Ten: "platform.outbox_events", SapTheo: []string{"id"}}},
		dung: dungOutboxPublisher, toiThieu: 100, toiThieuBienThe: 5,
	},
	{ // Task 7: cron, đủ biến thể mốc §6.2.
		ten: worker.OutboxCleanup, muc: "worker-outbox-cleanup.muc.jsonl", seed: "worker-rong.sql",
		bang: []replaydiff.Bang{{Ten: "platform.outbox_events", SapTheo: []string{"id"}}},
		dung: dungOutboxCleanup, toiThieu: 0, toiThieuBienThe: 5,
	},
	{ // Task 8: cron, đủ biến thể mốc §6.2.
		ten: worker.IdempotencyCleanup, muc: "worker-idempotency-cleanup.muc.jsonl", seed: "worker-rong.sql",
		bang: []replaydiff.Bang{{Ten: "platform.idempotency_keys", SapTheo: []string{"user_id", "endpoint", "key"}}},
		dung: dungIdempotencyCleanup, toiThieu: 0, toiThieuBienThe: 5,
	},
	{ // Task 9: consumer (cổng §6.4: ≥ 100 cặp, mỗi biến thể ≥ 5).
		ten: worker.ReviewAggregation, muc: "worker-review-aggregation.muc.jsonl", seed: "review-tonghop.sql",
		bang: []replaydiff.Bang{
			{Ten: "catalog.products", SapTheo: []string{"id"}},
			{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
			{Ten: "platform.processed_events", SapTheo: []string{"event_id", "consumer"}},
		},
		dung: dungReviewAggregation, toiThieu: 100, toiThieuBienThe: 5,
	},
	{ // Task 10: consumer (cổng §6.4: ≥ 100 cặp, mỗi biến thể ≥ 5).
		ten: worker.ProductView, muc: "worker-product-view.muc.jsonl", seed: "product-view.sql",
		bang: []replaydiff.Bang{
			{Ten: "catalog.product_view", SapTheo: []string{"id"}},
			{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
			{Ten: "platform.processed_events", SapTheo: []string{"event_id", "consumer"}},
		},
		dung: dungProductView, toiThieu: 100, toiThieuBienThe: 5,
	},
	{ // Task 11: consumer (cổng §6.4: ≥ 100 cặp, mỗi biến thể ≥ 5); so cả nhật ký ES.
		ten: worker.SearchSync, muc: "worker-search-sync.muc.jsonl", seed: "search-dongbo.sql",
		bang: []replaydiff.Bang{{Ten: "platform.processed_events", SapTheo: []string{"event_id", "consumer"}}},
		dung: dungSearchSync, toiThieu: 100, toiThieuBienThe: 5, envNest: envBreakerESReplay,
	},
	{ // Task 11: consumer (cổng §6.4: ≥ 100 cặp, mỗi biến thể ≥ 5); so cả nhật ký ES.
		ten: worker.SearchCategoryMoved, muc: "worker-search-category-moved.muc.jsonl", seed: "search-dongbo.sql",
		bang: []replaydiff.Bang{
			{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
			{Ten: "platform.processed_events", SapTheo: []string{"event_id", "consumer"}},
		},
		dung: dungSearchCategoryMoved, toiThieu: 100, toiThieuBienThe: 5, envNest: envBreakerESReplay,
	},
	{ // Task 11 vòng sửa 1: dòng phụ của search-sync — client ES hết hạn chờ
		// header (TimeoutError, @elastic/transport 8.11.0 không tự thử lại).
		// Cổng ≥ 100 cặp thuộc dòng chính; dòng phụ chỉ cần đủ mọi biến thể
		// (6 × 5).
		ten: worker.SearchSync, tenCon: "search-sync-han-es", muc: "worker-search-sync-han-es.muc.jsonl", seed: "search-dongbo.sql",
		bang: []replaydiff.Bang{{Ten: "platform.processed_events", SapTheo: []string{"event_id", "consumer"}}},
		dung: dungSearchSyncHanES, toiThieu: 30, toiThieuBienThe: 5, envNest: envHanESReplay,
	},
	{ // Task 12: cron, đủ biến thể mốc §6.2; partition so qua view zz_part.partitions.
		ten: worker.SearchLogPartition, muc: "worker-search-log-partition.muc.jsonl", seed: "search-partition.sql",
		bang: []replaydiff.Bang{
			{Ten: "zz_part.partitions", SapTheo: []string{"ten"}},
			{Ten: "search.search_log", SapTheo: []string{"id"}},
		},
		dung: dungSearchLogPartition, toiThieu: 0, toiThieuBienThe: 5,
	},
	{ // Task 12: cron, đủ biến thể mốc §6.2; so key v1 (byte, TTL) trong Redis.
		ten: worker.SearchPopular, muc: "worker-search-popular.muc.jsonl", seed: "search-popular.sql",
		bang: []replaydiff.Bang{{Ten: "search.search_log", SapTheo: []string{"id"}}},
		dung: dungSearchPopular, toiThieu: 0, toiThieuBienThe: 5,
	},
	{ // Task 12: cron, đủ biến thể mốc §6.2; MinIO giả, so thao tác object.
		ten: worker.FileGC, muc: "worker-file-gc.muc.jsonl", seed: "file-gc.sql",
		bang: []replaydiff.Bang{
			{Ten: "platform.file_objects", SapTheo: []string{"id"}},
			{Ten: "platform.file_references", SapTheo: []string{"id"}},
			{Ten: "zz_s3.objects", SapTheo: []string{"key"}},
		},
		dung: dungFileGC, toiThieu: 0, toiThieuBienThe: 5, s3: true,
	},
	{ // SP4b lát 3 Task 7: cron, đủ biến thể mốc.
		ten: worker.PaymentExpiry, muc: "worker-payment-expiry.muc.jsonl", seed: "trading-ks4b3.sql",
		bang: append([]replaydiff.Bang{{Ten: "platform.outbox_events", SapTheo: []string{"id"}}}, bangTrading...),
		dung: dungPaymentExpiry, toiThieu: 0, toiThieuBienThe: 5,
	},
	{ // SP4b lát 3 Task 10: cron, đủ biến thể mốc.
		ten: worker.OrderExpiry, muc: "worker-order-expiry.muc.jsonl", seed: "trading-ks4b3.sql",
		bang: append([]replaydiff.Bang{{Ten: "platform.outbox_events", SapTheo: []string{"id"}}}, bangTrading...),
		dung: dungOrderExpiry, toiThieu: 0, toiThieuBienThe: 5,
	},
	{ // SP4b lát 4 Task 5: cron, đủ biến thể mốc; so cả kho và sold_count.
		ten: worker.OrderAutoComplete, muc: "worker-order-auto-complete.muc.jsonl", seed: "trading-ks4b4.sql",
		bang: append([]replaydiff.Bang{
			{Ten: "platform.outbox_events", SapTheo: []string{"id"}}, {Ten: "catalog.inventories", SapTheo: []string{"id"}},
			{Ten: "catalog.inventory_ledger", SapTheo: []string{"id"}}, {Ten: "catalog.product_skus", SapTheo: []string{"id"}},
			{Ten: "catalog.products", SapTheo: []string{"id"}},
		}, bangTrading...),
		dung: dungOrderAutoComplete, toiThieu: 0, toiThieuBienThe: 5,
	},
	{ // SP5 lát 2: consumer trả kho; so cả Redis (suất, hạn mức).
		ten: worker.StockReservation, muc: "worker-stock-reservation.muc.jsonl", seed: "flash-ngam.sql",
		bang: bangFlashNgam, dung: dungTraKho, toiThieu: 100, toiThieuBienThe: 5,
	},
	{ // SP5 lát 2: bốn job của bộ chạy lịch; so cả Redis và từng byte gói Socket.IO.
		ten: worker.FlashSale, muc: "worker-flash-sale.muc.jsonl", seed: "flash-ngam.sql",
		bang: bangFlashNgam, dung: dungLichFlash, toiThieu: 100, toiThieuBienThe: 5, suKien: true,
	},
	{ // SP6 lát 2: loại port nguyên, tuỳ chọn, khử trùng; so cả từng byte gói Socket.IO.
		ten: worker.NotificationDispatch, muc: "worker-notification-dispatch.muc.jsonl", seed: "thong-bao-phat.sql",
		bang: []replaydiff.Bang{
			{Ten: "platform.notifications", SapTheo: []string{"id"}}, {Ten: "platform.notification_preferences", SapTheo: []string{"user_id", "type", "channel"}},
			{Ten: "platform.email_delivery_logs", SapTheo: []string{"id"}}, {Ten: "platform.processed_events", SapTheo: []string{"event_id", "consumer"}},
		},
		dung: dungPhanPhatThongBao, toiThieu: 100, toiThieuBienThe: 5, suKien: true,
	},
}

// bangFlashNgam: mọi bảng mà việc chạy ngầm của flash sale đụng tới.
var bangFlashNgam = []replaydiff.Bang{
	{Ten: "catalog.inventories", SapTheo: []string{"id"}},
	// Bỏ id: giao dịch rollback của hai bên tiêu số thứ tự khác nhau.
	{Ten: "catalog.inventory_ledger", SapTheo: []string{"order_id", "sku_id", "change_type"}, Bo: []string{"id"}},
	{Ten: "marketing.flash_sale_campaigns", SapTheo: []string{"id"}},
	{Ten: "marketing.flash_sale_items", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
	{Ten: "platform.processed_events", SapTheo: []string{"event_id", "consumer"}},
}

// benWorkerDatLai: Xoa (đầu mỗi cặp) gọi datLai trước Xoa của bên bọc —
// trạng thái trong tiến trình của worker Go (breaker) không lan sang cặp sau,
// như datLai của mục p-offline. Bản BenWorker của benDatLai (replaydiff_test).
type benWorkerDatLai struct {
	replaydiff.BenWorker
	datLai func()
}

func (b benWorkerDatLai) Xoa(ctx context.Context) error {
	b.datLai()
	return b.BenWorker.Xoa(ctx)
}

// dungOutboxPublisher: MotNhip của outbox.Publisher publish vào GhiAMQP; mỗi
// cặp một Publisher với breaker rabbitmq-publish mới (Nest: breakers.clear()
// ở xoa()), cấu hình mặc định 2000 ms / 30 % như Nest khi không đặt
// RESILIENCE_RABBITMQ_PUBLISH_*.
func dungOutboxPublisher(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	var p *outbox.Publisher
	moi := func() {
		p = outbox.NewPublisher(m.G.Pool, m.AMQP, breaker.New(outbox.CauHinhBreaker(0, 0), log, nil), log)
	}
	moi()
	g := &replaydiff.BenGoWorker{BenGo: m.G, AMQP: m.AMQP, Log: log, Job: map[string]func(context.Context) error{
		worker.OutboxPublisher: func(ctx context.Context) error { _, _, err := p.MotNhip(ctx); return err },
	}}
	return benWorkerDatLai{BenWorker: g, datLai: moi}
}

// dungOutboxCleanup: DonDep trên database của bên Go (R-10: lỗi ⇒ nack), hạn
// tx pg.HanTxTheoEnv("production"): PrismaService của Nest trong p-offline
// dựng với NODE_ENV 'production' (scripts/probe/p-offline.mjs), nên hai bên
// cùng maxWait 2 s / timeout 5 s.
func dungOutboxCleanup(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, Job: map[string]func(context.Context) error{
		worker.OutboxCleanup: func(ctx context.Context) error {
			_, err := outbox.DonDep(ctx, m.G.Pool, pg.HanTxTheoEnv("production"), log)
			return err
		},
	}}
}

// dungIdempotencyCleanup: DonDep trên database của bên Go (R-10: lỗi ⇒
// nack), hạn tx pg.HanTxTheoEnv("production") như dungOutboxCleanup (phán
// quyết R-13).
func dungIdempotencyCleanup(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, Job: map[string]func(context.Context) error{
		worker.IdempotencyCleanup: func(ctx context.Context) error {
			_, err := idempotency.DonDep(ctx, m.G.Pool, pg.HanTxTheoEnv("production"), log)
			return err
		},
	}}
}

// dungReviewAggregation: 4 consumer review.ConsumerTongHop qua inbox.XuLy
// (BenGoWorker.Consumer theo queue), đồng hồ của module = đồng hồ ảo của bên
// Go (Nest: Date ảo cho ratingUpdatedAt, @updatedAt, outbox created_at), hạn
// tx pg.HanTxTheoEnv("production") (phán quyết R-13).
func dungReviewAggregation(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	mod := review.New(review.Deps{
		DB: m.G.Pool, Env: "production", Logger: log,
		Now: func() time.Time { return time.UnixMilli(m.Ms.Load()).UTC() },
	})
	cs := map[string]inbox.Consumer{}
	for _, c := range review.ConsumerTongHop(mod) {
		cs[c.Queue] = c
	}
	return &replaydiff.BenGoWorker{BenGo: m.G, Consumer: cs, Han: pg.HanTxTheoEnv("production"), Log: log}
}

// dungProductView: 9 consumer productview.Consumers qua inbox.XuLy
// (BenGoWorker.Consumer theo queue), đồng hồ của Ghi = đồng hồ ảo của bên Go
// (Nest: Date ảo cho viewedAt, @updatedAt, outbox created_at), hạn tx
// pg.HanTxTheoEnv("production") cho cả tx dispatch lẫn tx riêng của
// ApDiem/ApTonKho (phán quyết R-13).
func dungProductView(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	han := pg.HanTxTheoEnv("production")
	g := productview.NewGhi(m.G.Pool, han, func() time.Time { return time.UnixMilli(m.Ms.Load()).UTC() }, log)
	cs := map[string]inbox.Consumer{}
	for _, c := range productview.Consumers(g) {
		cs[c.Queue] = c
	}
	return &replaydiff.BenGoWorker{BenGo: m.G, Consumer: cs, Han: han, Log: log}
}

// hanBreakerESReplay: timeout breaker es-bulk-index của replay hai worker
// search (RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS ở cả hai bên). 2000 ms thay cho
// mặc định 3000 để biến thể "ES chậm" (treMs 2500 < requestTimeout 3000 của
// client ES) hết giờ ở breaker mà lời gọi nền vẫn xong sau MỘT lượt, không
// thử lại muộn lẫn vào nhật ký ES của bước sau; vòng thử lại dài nhất của
// biến thể khác (trễ ≤ 300 + 600 ms) vẫn dưới 2000 ms.
const hanBreakerESReplay = 2000

var envBreakerESReplay = map[string]string{"RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS": "2000"}

// Dòng phụ search-sync-han-es: requestTimeout của client ES 500 ms (ES giả
// trả sau 1000 ms ⇒ TimeoutError), breaker es-bulk-index 10000 ms để cả ba
// lượt RetryService (≤ 3 × 500 + 300 + 600 ms) xong trước breaker, không
// request muộn nào lẫn sang bước sau.
const (
	hanESReplayHanES      = 500
	hanBreakerReplayHanES = 10000
)

var envHanESReplay = map[string]string{
	"RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS": "10000",
	"ELASTICSEARCH_REQUEST_TIMEOUT_MS":    "500",
}

// dungSearch dựng bên Go của hai worker search: client ES thật trỏ vào GhiES
// (maxRetries 2, requestTimeout 3000 như cauHinhES của p-offline-worker.mjs),
// productview.Reader trên database của bên Go, mỗi cặp một breaker
// es-bulk-index mới (Nest: breakers.clear() ở xoa()) với timeout
// hanBreakerESReplay, hạn tx
// pg.HanTxTheoEnv("production") (phán quyết R-13).
func dungSearch(m moiTruongWorker, tao func(s *search.DongBo) inbox.Consumer) replaydiff.BenWorker {
	return dungSearchVoi(m, tao, 3000, hanBreakerESReplay)
}

// dungSearchVoi là dungSearch với requestTimeout của client ES hanESMS và
// timeout breaker hanBreakerMS.
func dungSearchVoi(m moiTruongWorker, tao func(s *search.DongBo) inbox.Consumer, hanESMS int, hanBreakerMS float64) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	c, err := es.New(&config.Config{ElasticsearchNode: m.ES.URL, ElasticsearchMaxRetries: 2, ElasticsearchRequestTimeoutMS: hanESMS})
	if err != nil {
		m.t.Fatal(err)
	}
	g := &replaydiff.BenGoWorker{BenGo: m.G, Han: pg.HanTxTheoEnv("production"), Log: log, ES: m.ES}
	moi := func() {
		s := search.NewDongBo(c, productview.NewReader(m.G.Pool),
			breaker.New(search.CauHinhBreakerESBulkIndex(hanBreakerMS), log, nil), log)
		cs := tao(s)
		g.Consumer = map[string]inbox.Consumer{cs.Queue: cs}
	}
	moi()
	return benWorkerDatLai{BenWorker: g, datLai: moi}
}

// dungSearchSync: consumer search.sync.product-view qua inbox.XuLy.
func dungSearchSync(m moiTruongWorker) replaydiff.BenWorker {
	return dungSearch(m, consumerDongBoKhongMetric)
}

// dungSearchSyncHanES: dungSearchSync của dòng phụ search-sync-han-es.
func dungSearchSyncHanES(m moiTruongWorker) replaydiff.BenWorker {
	return dungSearchVoi(m, consumerDongBoKhongMetric, hanESReplayHanES, hanBreakerReplayHanES)
}

// consumerDongBoKhongMetric: consumer search-sync không phát metric (replay
// không so metric).
func consumerDongBoKhongMetric(s *search.DongBo) inbox.Consumer { return search.ConsumerDongBo(s, nil) }

// dungSearchCategoryMoved: consumer search.sync.category-moved qua inbox.XuLy;
// created_at của dòng outbox theo đồng hồ ảo của bên Go (Nest: Date ảo cho
// @default(now()) của Prisma).
func dungSearchCategoryMoved(m moiTruongWorker) replaydiff.BenWorker {
	return dungSearch(m, func(s *search.DongBo) inbox.Consumer {
		return search.ConsumerCategoryMoved(s, func() time.Time { return time.UnixMilli(m.Ms.Load()).UTC() })
	})
}

// dongHoAo: đồng hồ app của bên Go = đồng hồ ảo của cặp (Nest: Date ảo).
func dongHoAo(m moiTruongWorker) func() time.Time {
	return func() time.Time { return time.UnixMilli(m.Ms.Load()).UTC() }
}

// redisWorker: client Redis RIÊNG của worker Go trên cùng DB 15, có
// HookRedisLoi để bước redisLoi làm mọi lệnh của worker lỗi (Nest: tráo
// RedisService.getClient) mà dump Redis của bộ so vẫn đọc thật.
func redisWorker(m moiTruongWorker) (*goredis.Client, *replaydiff.HookRedisLoi) {
	opt := *m.Redis.Options()
	rdb := goredis.NewClient(&opt)
	h := &replaydiff.HookRedisLoi{}
	rdb.AddHook(h)
	m.t.Cleanup(func() { _ = rdb.Close() })
	return rdb, h
}

// dungSearchLogPartition: XoayPartition (R-10: lỗi ⇒ nack) trên database của
// bên Go, đồng hồ app = đồng hồ ảo (Nest: `new Date()` ảo cho tháng đích và
// mốc 90 ngày).
func dungSearchLogPartition(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	c := search.NewCron(search.DepsCron{Pool: m.G.Pool, Redis: m.Redis, Now: dongHoAo(m), Log: log})
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, Job: map[string]func(context.Context) error{
		worker.SearchLogPartition: c.XoayPartition,
	}}
}

// dungSearchPopular: LamMoiPopular (không bao giờ lỗi — refreshPopular nuốt
// mọi lỗi ⇒ luôn ack) trên database của bên Go, Redis qua redisWorker.
func dungSearchPopular(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	rdb, h := redisWorker(m)
	c := search.NewCron(search.DepsCron{Pool: m.G.Pool, Redis: rdb, Now: dongHoAo(m), Log: log})
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, DatRedisLoi: h.Bat.Store,
		Job: map[string]func(context.Context) error{
			worker.SearchPopular: func(ctx context.Context) error { c.LamMoiPopular(ctx); return nil },
		}}
}

// dungFileGC: DonFile (R-10: lỗi ⇒ nack) của storage.Service trỏ MinIO giả,
// đồng hồ app = đồng hồ ảo (Nest: Date.now() ảo cho ba mốc), Redis qua
// redisWorker (khoá cron:file-garbage-collector).
func dungFileGC(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	rdb, h := redisWorker(m)
	svc := storage.New(storage.Deps{
		Pool: m.G.Pool, Redis: rdb, Now: dongHoAo(m), Logger: log, Han: pg.HanTxTheoEnv("production"),
		CauHinh: storage.CauHinh{Endpoint: "127.0.0.1", Port: m.S3.Cong(), AccessKey: replaydiff.S3GiaAccessKey,
			SecretKey: replaydiff.S3GiaSecretKey, Bucket: replaydiff.S3GiaBucket},
	})
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, DatRedisLoi: h.Bat.Store,
		Job: map[string]func(context.Context) error{
			worker.FileGC: func(ctx context.Context) error { _, err := svc.DonFile(ctx); return err },
		}}
}

// dungPaymentExpiry: MotNhip của payment.HetHan trên database của bên Go, đồng
// hồ ảo, Redis qua redisWorker (khoá cron:payment-expire, cache thống kê shop).
func dungPaymentExpiry(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	rdb, h := redisWorker(m)
	hh := payment.NewHetHan(payment.DepsHetHan{DB: m.G.Pool, Redis: rdb, Env: "production", Now: dongHoAo(m), Logger: log,
		Chuyen: order.NewChuyen(order.ChuyenDeps{Redis: rdb, Now: dongHoAo(m), Logger: log}), PhutHan: 15, LoToiDa: 100, GiuKhoa: 50 * time.Second})
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, DatRedisLoi: h.Bat.Store,
		Job: map[string]func(context.Context) error{
			worker.PaymentExpiry: func(ctx context.Context) error { _, err := hh.MotNhip(ctx); return err },
		}}
}

// dungOrderExpiry: MotNhip của order.HetHan. Nest nuốt mọi lỗi của nhịp (chỉ log)
// nên bước luôn "ack"; lỗi thấy được qua dump: cả lô lùi lại.
func dungOrderExpiry(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	rdb, h := redisWorker(m)
	hh := order.NewHetHan(order.DepsHetHan{DB: m.G.Pool, Now: dongHoAo(m), Logger: log,
		Chuyen: order.NewChuyen(order.ChuyenDeps{Redis: rdb, Now: dongHoAo(m), Logger: log})})
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, DatRedisLoi: h.Bat.Store,
		Job: map[string]func(context.Context) error{
			worker.OrderExpiry: func(ctx context.Context) error { _, _ = hh.MotNhip(ctx); return nil },
		}}
}

// dungOrderAutoComplete: MotNhip của order.HoanTat; lỗi chỉ khi không hỏi được khoá
// hay không đọc được lô.
func dungOrderAutoComplete(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	rdb, h := redisWorker(m)
	ht := order.NewHoanTat(order.DepsHoanTat{DB: m.G.Pool, Redis: rdb, Now: dongHoAo(m), Logger: log,
		Chuyen: order.NewChuyen(order.ChuyenDeps{DB: m.G.Pool, Redis: rdb, Env: "production", Now: dongHoAo(m), Logger: log})})
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, DatRedisLoi: h.Bat.Store,
		Job: map[string]func(context.Context) error{
			worker.OrderAutoComplete: func(ctx context.Context) error { _, err := ht.MotNhip(ctx); return err },
		}}
}

// dungTraKho: consumer stock-reservation trên client Redis riêng, để bước redisLoi tráo
// được.
func dungTraKho(m moiTruongWorker) replaydiff.BenWorker {
	rdb, hook := redisWorker(m)
	log := slog.New(slog.DiscardHandler)
	c := flashsale.ConsumerTraKho(flashsale.DepsNgam{DB: m.G.Pool, Redis: rdb, Env: "production", Now: dongHoAo(m), Logger: log})
	return &replaydiff.BenGoWorker{BenGo: m.G, Consumer: map[string]inbox.Consumer{c.Queue: c}, Han: pg.HanTxTheoEnv("production"), Log: log,
		DatRedisLoi: hook.Bat.Store}
}

// dungLichFlash: năm việc của flashsale.Lich theo tên job BullMQ; sự kiện đi qua BoPhat
// thật trên tiền tố của lượt. Khoá flash:nhip chỉ Go dùng nên xoá trước khi so Redis.
func dungLichFlash(m moiTruongWorker) replaydiff.BenWorker {
	rdb, hook := redisWorker(m)
	log := slog.New(slog.DiscardHandler)
	l := flashsale.NewLich(flashsale.DepsNgam{DB: m.G.Pool, Redis: rdb, Env: "production", Now: dongHoAo(m), Logger: log,
		Phat: realtime.NewBoPhat(m.Redis, m.TienTo, nil, log)})
	bo := func(f func(context.Context, uuid.UUID) (bool, error)) func(context.Context, uuid.UUID) error {
		return func(ctx context.Context, id uuid.UUID) error { _, err := f(ctx, id); return err }
	}
	luot := int64(0)
	viec := map[string]func(context.Context, uuid.UUID) error{
		"prewarm-campaign": bo(l.NapSan), "activate-campaign": bo(l.MoBan), "end-campaign": bo(l.KetThuc),
		"process-queue-batch": func(ctx context.Context, id uuid.UUID) error {
			luot++
			_, err := l.PhatVe(ctx, id, luot)
			m.Redis.Del(ctx, appredis.Keys.FlashNhip(id.String(), luot))
			return err
		},
		"job-la": func(context.Context, uuid.UUID) error { return nil },
	}
	return &replaydiff.BenGoWorker{BenGo: m.G, Log: log, DatRedisLoi: hook.Bat.Store,
		Viec: func(ctx context.Context, ten, cd string) error { return viec[ten](ctx, uuid.MustParse(cd)) }}
}

// dungPhanPhatThongBao: hai consumer notification-dispatch, phát qua BoPhat thật.
func dungPhanPhatThongBao(m moiTruongWorker) replaydiff.BenWorker {
	log := slog.New(slog.DiscardHandler)
	cs := map[string]inbox.Consumer{}
	for _, c := range notification.Consumers(notification.DepsPhanPhat{DB: m.G.Pool, Phat: realtime.NewBoPhat(m.Redis, m.TienTo, nil, log), Now: dongHoAo(m), Logger: log}) {
		cs[c.Queue] = c
	}
	return &replaydiff.BenGoWorker{BenGo: m.G, Consumer: cs, Han: pg.HanTxTheoEnv("production"), Log: log}
}

func TestReplayWorker(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("KHÔNG CHẠY — replay worker SP4a (spec SP4 §6.1) chỉ chạy khi RUN_REPLAYDIFF=1: cần Node + dist NestJS, " +
			"Redis DB 15, Postgres. Cổng §6.4 của mỗi worker cần bảng của lượt chạy này.")
	}
	if len(dangKyWorker) == 0 {
		t.Log("bảng đăng ký replay worker còn rỗng")
	}
	for _, d := range dangKyWorker {
		ten := d.ten
		if d.tenCon != "" {
			ten = d.tenCon
		}
		t.Run(ten, func(t *testing.T) { chayReplayWorker(t, d) })
	}
}

func chayReplayWorker(t *testing.T, d dongWorker) {
	ctx := context.Background()
	rdb := testredis.DB15(t) // giữ khoá DB 15 cả lượt; app Node chạy với PROBE_KHOA_DB15=da-giu
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, d.seed)
	testdb.NapSeed(t, dbG, d.seed)
	for k, v := range d.envNest {
		t.Setenv(k, v)
	}
	var s3 *replaydiff.S3Gia
	if d.s3 {
		s3 = replaydiff.MoS3Gia()
		t.Cleanup(s3.Srv.Close)
		t.Setenv("PROBE_MINIO_ENDPOINT", "127.0.0.1")
		t.Setenv("PROBE_MINIO_PORT", fmt.Sprint(s3.Cong()))
		t.Setenv("PROBE_MINIO_ACCESS_KEY", replaydiff.S3GiaAccessKey)
		t.Setenv("PROBE_MINIO_SECRET_KEY", replaydiff.S3GiaSecretKey)
		t.Setenv("PROBE_MINIO_BUCKET", replaydiff.S3GiaBucket)
	}
	tienTo := "ks5l2-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	t.Setenv("PROBE_TIEN_TO_SOCKET", tienTo)
	var n replaydiff.BenWorker = replaydiff.MoAppNest(t, "../..", "worker-"+d.ten, dbN.URL)
	var ms atomic.Int64
	es := replaydiff.MoGhiES()
	t.Cleanup(es.Close)
	g := d.dung(moiTruongWorker{
		t:     t,
		G:     &replaydiff.BenGo{Pool: poolG, Redis: rdb, Seed: d.seed, DatNow: ms.Store},
		Ms:    &ms,
		Redis: rdb,
		AMQP:  &replaydiff.GhiAMQP{},
		ES:    es,
		S3:    s3, TienTo: tienTo,
	})
	if d.suKien {
		sub, err := replaydiff.MoSuKien(ctx, rdb, tienTo)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sub.Close() })
		n = replaydiff.BenSuKien{BenWorker: n, Redis: rdb, TienTo: tienTo, Sub: sub}
		g = replaydiff.BenSuKien{BenWorker: g, Redis: rdb, TienTo: tienTo, Sub: sub}
	}
	if s3 != nil {
		n = replaydiff.BenS3Worker{BenWorker: n, S3: s3, Pool: poolN}
		g = replaydiff.BenS3Worker{BenWorker: g, S3: s3, Pool: poolG}
	}
	ds, err := replaydiff.DocMucWorker(filepath.Join(golden.OfflineDir(), d.muc))
	if err != nil {
		t.Fatal(err)
	}
	if s := os.Getenv("REPLAYDIFF_LOC"); s != "" { // chạy thử: chỉ biến thể có tên chứa s
		var con []replaydiff.BienTheWorker
		for _, b := range ds {
			if strings.Contains(b.Ten, s) {
				con = append(con, b)
			}
		}
		ds = con
	}
	toiThieu, moiBienThe := d.toiThieu, d.toiThieuBienThe
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_BIEN_THE"); s != "" {
		fmt.Sscan(s, &moiBienThe)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: d.bang}
	b, err := replaydiff.ChayWorker(ctx, n, g, st, ds, toiThieu, moiBienThe)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	inTheoBienThe(&bang, b)
	t.Logf("\n%s", bang.String())
	if s3 != nil {
		if s3.Goi.Load() == 0 {
			t.Fatal("MinIO giả không nhận request nào")
		}
		if k := s3.SaiKy.Load(); k != 0 {
			t.Fatalf("%d request tới MinIO giả sai chữ ký: %v", k, s3.Loi())
		}
	}
	if err := b.Dat(d.toiThieu, d.toiThieuBienThe); err != nil {
		t.Fatal(err)
	}
}

// inTheoBienThe ghi bảng cặp/khớp theo từng biến thể (cổng "mỗi biến thể ≥ 5
// cặp" của spec SP4 §6.4), theo thứ tự biến thể chạy.
func inTheoBienThe(w *strings.Builder, b replaydiff.BangKetQua) {
	type dem struct{ cap, khop int }
	var thuTu []string
	m := map[string]*dem{}
	for _, c := range b.Cap {
		d, ok := m[c.BienThe]
		if !ok {
			d = &dem{}
			m[c.BienThe] = d
			thuTu = append(thuTu, c.BienThe)
		}
		d.cap++
		if c.Khop {
			d.khop++
		}
	}
	w.WriteString("\n| Biến thể | Cặp | Khớp | Diff |\n|---|---|---|---|\n")
	for _, bt := range thuTu {
		d := m[bt]
		fmt.Fprintf(w, "| `%s` | %d | %d | %d |\n", bt, d.cap, d.khop, d.cap-d.khop)
	}
}
