// scripts/probe/p-offline-worker.mjs
//
// Phần worker SP4a, SP4b của p-offline.mjs (spec SP4 §6.1; plan SP4a Task 5): bảng
// mục `worker-<tên>` (consumer/service THẬT của Nest 475ac71), bộ ghi lệnh gửi
// ra (AmqpConnection giả, Elasticsearch giả) và chạy một bước worker.
//
// Bước (golden.BuocWorker của Go):
//   {"loai":"message","worker","queue","routingKey"?,"payload","payloadText"?,
//    "messageId"?,"headers"?,"msDongHo","brokerTuChoi"?,"matKetNoi"?,
//    "esTraVe"?,"seed"?} — payloadText (văn bản thô của payload) do
//    BenNest.GuiWorker thêm để content đúng byte của file mục.
//   {"loai":"nhip","worker","msDongHo",…}
//   Mọi bước nhận thêm "giuKhoaAdvisory": chuỗi khoá — giữ
//   pg_advisory_xact_lock(hashtext(chuỗi)) trong một tx mở trên một client
//   riêng của poolDB (khác phiên với Prisma) suốt bước rồi ROLLBACK (Go:
//   replaydiff.GiuKhoaAdvisory); "redisDat": {key: giá trị} — SET key giá trị
//   EX 600 (theo thứ tự key) ngay trước bước (Go: replaydiff.DatRedisBuoc);
//   "redisLoi": true — suốt bước RedisService.getClient() của app trả client
//   giả mà mọi lệnh reject ReplyError (Go: replaydiff.HookRedisLoi trên client
//   riêng của worker).
// - message: gọi method @RabbitSubscribe có queue trùng, như golevelup 9.1.2
//   giao (connection.js setupSubscriberChannel + deserializeMessage): content
//   luôn là Buffer (kể cả rỗng) nên payload = JSON.parse(content) luôn chạy;
//   ném ⇒ "nack-requeue" (errorHandler mặc định REQUEUE), handler không chạy.
//   Gọi (payload, msg, headers); trả Nack ⇒ "nack" (hay "nack-requeue" nếu
//   Nack(true)), lỗi thoát handler ⇒ "nack-requeue", còn lại "ack".
// - nhip: gọi method @Cron (một method duy nhất trong các lớp của mục, hoặc
//   mục.nhip nêu tên); ném ⇒ "nack", không ⇒ "ack".
// - seed: file trong test/testdb/seed nạp ngay trước bước (Go làm y hệt ở
//   BenGoWorker.GuiWorker).
// Kết quả: {"ketQua","amqp":[{exchange,routingKey,messageId,type,persistent,
// headers,bodyText}],"es":[{method,path,bodyText}],"s3":[]} — ketQua là
// "ack" | "nack" | "nack-requeue" (replaydiff.KetQua*); thân là văn bản thô,
// Go đổi bằng replaydiff.ThanTuVanBan. Thao tác MinIO do S3Gia phía Go ghi.
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import http from 'node:http';
import zlib from 'node:zlib';

// Bản tương ứng phía Go: replaydiff.docKichBanES.
function docKichBanES(raw) {
  if (raw == null) return [{ status: 200, body: {} }];
  const ds = Array.isArray(raw) ? raw : [raw];
  if (ds.length === 0) throw new Error('esTraVe là mảng rỗng');
  return ds.map((p, i) => {
    if (!Number.isInteger(p?.status) || p.status < 100 || p.status > 599) throw new Error(`esTraVe[${i}]: status ${p?.status}`);
    if (p.treMs != null && !(Number.isInteger(p.treMs) && p.treMs >= 0)) throw new Error(`esTraVe[${i}]: treMs ${p.treMs}`);
    return { status: p.status, body: p.body ?? {}, treMs: p.treMs ?? 0 };
  });
}

// taoBoGhi: AmqpConnection giả + Elasticsearch giả (HTTP 127.0.0.1) mà client
// @elastic/elasticsearch THẬT trỏ vào (elasticsearchClientProvider của Nest).
export function taoBoGhi({ req, dist }) {
  const { AmqpConnection } = req('@golevelup/nestjs-rabbitmq');
  const { ELASTICSEARCH_CLIENT, elasticsearchClientProvider } = dist('modules/search/infrastructure/elasticsearch-client.provider.js');

  // AmqpConnection giả: publish tuần tự hoá như golevelup (connection.js
  // publish + serializer mặc định), ghi mọi lượt gọi; brokerTuChoi ⇒ Promise
  // reject như ChannelWrapper khi broker nack; connected=false khi matKetNoi
  // (outbox-publisher kiểm trước khi publish). persistent ghi như amqplib
  // (api_args.js: persistent truthy ⇒ deliveryMode 2). Option ngoài
  // OPTION_PUBLISH (bộ ghi không so) ⇒ ghi vào loi, chayBuocWorker ném sau
  // bước — không để service nuốt mất lỗi qua retry của nó.
  const OPTION_PUBLISH = new Set(['messageId', 'type', 'persistent', 'timestamp', 'headers']);
  const amqp = {
    connected: true,
    tuChoi: false,
    ghi: [],
    loi: [],
    publish(exchange, routingKey, message, options = {}) {
      const la = Object.keys(options).filter((k) => !OPTION_PUBLISH.has(k));
      if (la.length) this.loi.push(`publish ${exchange}/${routingKey}: option bộ ghi không so: ${la.join(', ')}`);
      let buf;
      if (message instanceof Buffer) buf = message;
      else if (message instanceof Uint8Array) buf = Buffer.from(message);
      else if (message != null) buf = Buffer.from(JSON.stringify(message));
      else buf = Buffer.alloc(0);
      const h = { ...(options.headers ?? {}) };
      delete h.traceparent;
      delete h.tracestate;
      this.ghi.push({
        exchange,
        routingKey,
        messageId: options.messageId ?? '',
        type: options.type ?? '',
        persistent: !!options.persistent,
        headers: h,
        bodyText: buf.toString('utf8'),
      });
      return this.tuChoi ? Promise.reject(new Error('broker giả từ chối (nack)')) : Promise.resolve(true);
    },
  };

  const es = {
    url: null,
    kb: docKichBanES(null),
    ghi: [],
    srv: null,
    khoiDong() {
      return new Promise((resolve, reject) => {
        this.srv = http.createServer((rq, rs) => {
          const m = [];
          rq.on('data', (c) => m.push(c));
          rq.on('end', () => {
            let than = Buffer.concat(m);
            if (/gzip/i.test(rq.headers['content-encoding'] ?? '')) than = zlib.gunzipSync(than);
            this.ghi.push({ method: rq.method, path: rq.url, bodyText: than.toString('utf8') });
            const p = this.kb[0];
            if (this.kb.length > 1) this.kb = this.kb.slice(1);
            // treMs: ghi request ngay, trả sau (biến thể ES chậm hơn timeout
            // của breaker — Go: phanHoiES.TreMs).
            setTimeout(() => {
              if (rs.destroyed) return;
              rs.writeHead(p.status, { 'content-type': 'application/json', 'x-elastic-product': 'Elasticsearch' });
              rs.end(rq.method === 'HEAD' ? undefined : JSON.stringify(p.body));
            }, p.treMs);
          });
        });
        this.srv.on('error', reject);
        this.srv.listen(0, '127.0.0.1', () => {
          this.url = `http://127.0.0.1:${this.srv.address().port}`;
          resolve();
        });
      });
    },
    dong() {
      return new Promise((resolve) => (this.srv ? this.srv.close(() => resolve()) : resolve()));
    },
  };

  // Mặc định của env.validation.ts (ELASTICSEARCH_REQUEST_TIMEOUT_MS 3000,
  // ELASTICSEARCH_MAX_RETRIES 2) — Go đọc cùng mặc định ở config.Load.
  // ELASTICSEARCH_REQUEST_TIMEOUT_MS của môi trường (nếu có) thắng: dòng
  // replay phụ search-sync-han-es đặt 500 ở cả hai bên.
  const hanES = process.env.ELASTICSEARCH_REQUEST_TIMEOUT_MS ? Number(process.env.ELASTICSEARCH_REQUEST_TIMEOUT_MS) : 3000;
  const cauHinhES = {
    getOrThrow: (k) => {
      const v = { ELASTICSEARCH_NODE: es.url, ELASTICSEARCH_REQUEST_TIMEOUT_MS: hanES, ELASTICSEARCH_MAX_RETRIES: 2 }[k];
      if (v == null) throw new Error(`probe: cấu hình ES giả không có ${k}`);
      return v;
    },
  };
  const providers = [
    { provide: AmqpConnection, useValue: amqp },
    { provide: ELASTICSEARCH_CLIENT, useFactory: () => elasticsearchClientProvider.useFactory(cauHinhES) },
  ];
  return { amqp, es, providers };
}

// moduleWorker: các mục worker-<tên> của bảng MODULE. lop: lớp chứa method
// handler (@RabbitSubscribe / @Cron); bang: bảng dump cho --chup; datLai(app)
// (tuỳ chọn): p-offline.mjs gọi ở mỗi xoa() để trạng thái trong tiến trình
// của mục (vd breaker) không lan sang cặp sau. Mỗi task SP4a (7–12) thêm một
// mục.
export function moduleWorker({ req, dist, khongLam }) {
  // Metric giả: mọi thuộc tính là counter/histogram không làm gì.
  const metricGia = () => new Proxy({}, { get: () => khongLam });
  // Mọi bảng mà việc chạy ngầm của flash sale đụng tới (SP5 lát 2).
  const bangFlash = [
    { ten: 'catalog.inventories', sapTheo: ['id'] },
    { ten: 'catalog.inventory_ledger', sapTheo: ['id'] },
    { ten: 'marketing.flash_sale_campaigns', sapTheo: ['id'] },
    { ten: 'marketing.flash_sale_items', sapTheo: ['id'] },
    { ten: 'platform.outbox_events', sapTheo: ['id'] },
    { ten: 'platform.processed_events', sapTheo: ['event_id', 'consumer'] },
  ];
  // moSocket: namespace Socket.IO qua redis-adapter thật; tiền tố kênh PROBE_TIEN_TO_SOCKET không
  // bao giờ là "socket.io" (Pub/Sub không theo DB). xong() trả khi mọi PUBLISH đã tới Redis.
  const moSocket = (nsp) => {
    let pub, server;
    return {
      mo: async () => {
        if (server) return server;
        const tienTo = process.env.PROBE_TIEN_TO_SOCKET;
        if (!tienTo || tienTo === 'socket.io') throw new Error('thiếu PROBE_TIEN_TO_SOCKET (tiền tố kênh riêng của lượt thử)');
        const { createClient } = req('redis');
        const { createAdapter } = req('@socket.io/redis-adapter');
        const { Server } = req('socket.io');
        pub = createClient({ socket: { host: process.env.REDIS_HOST, port: Number(process.env.REDIS_PORT || 6379) }, password: process.env.REDIS_PASSWORD || undefined });
        const sub = pub.duplicate();
        await Promise.all([pub.connect(), sub.connect()]);
        const io = new Server();
        io.adapter(createAdapter(pub, sub, { key: tienTo }));
        return (server = io.of(nsp));
      },
      xong: () => pub.ping(),
    };
  };
  // ResilientCallService THẬT (CircuitBreakerService opossum + RetryService +
  // resilience.config.ts) cho mục gọi qua breaker; metric giả.
  const resilience = () => {
    const { ResilientCallService } = dist('resilience/resilient-call.service.js');
    const { CircuitBreakerService } = dist('resilience/circuit-breaker.service.js');
    const { RetryService } = dist('resilience/retry.service.js');
    const { ResilienceMetrics } = dist('resilience/resilience.metrics.js');
    const { resilienceConfig } = dist('resilience/resilience.config.js');
    return {
      providers: [ResilientCallService, CircuitBreakerService, RetryService,
        { provide: ResilienceMetrics, useValue: metricGia() },
        { provide: resilienceConfig.KEY, useValue: resilienceConfig() }],
      // Breaker dính theo tên (Map breakers của CircuitBreakerService): mỗi
      // cặp bắt đầu với breaker mới, như Go dựng breaker mới mỗi cặp.
      datLai: (app) => {
        const cb = app.get(CircuitBreakerService);
        for (const b of cb.breakers.values()) b.shutdown();
        cb.breakers.clear();
      },
    };
  };
  return {
    // Task 7: OutboxPublisherService.publishPending @Cron(EVERY_SECOND).
    'worker-outbox-publisher': () => {
      const { OutboxPublisherService } = dist('modules/outbox/outbox-publisher.service.js');
      const r = resilience();
      return {
        worker: 'outbox-publisher',
        lop: [OutboxPublisherService],
        providers: [OutboxPublisherService, ...r.providers],
        seed: 'worker-rong.sql',
        bang: [{ ten: 'platform.outbox_events', sapTheo: ['id'] }],
        datLai: r.datLai,
      };
    },
    // Task 7: OutboxCleanupService.cleanup @Cron(EVERY_HOUR).
    'worker-outbox-cleanup': () => {
      const { OutboxCleanupService } = dist('modules/outbox/outbox-cleanup.service.js');
      return {
        worker: 'outbox-cleanup',
        lop: [OutboxCleanupService],
        providers: [OutboxCleanupService],
        seed: 'worker-rong.sql',
        bang: [{ ten: 'platform.outbox_events', sapTheo: ['id'] }],
      };
    },
    // Task 8: IdempotencyCleanupService.cleanup @Cron(EVERY_HOUR).
    'worker-idempotency-cleanup': () => {
      const { IdempotencyCleanupService } = dist('modules/idempotency/idempotency-cleanup.service.js');
      return {
        worker: 'idempotency-cleanup',
        lop: [IdempotencyCleanupService],
        providers: [IdempotencyCleanupService],
        seed: 'worker-rong.sql',
        bang: [{ ten: 'platform.idempotency_keys', sapTheo: ['user_id', 'endpoint', 'key'] }],
      };
    },
    // Task 9: ReviewAggregationConsumer (4 @RabbitSubscribe, consumerName
    // 'review.aggregation') + ReviewAggregationService + ReviewEventDispatcher
    // + OutboxWriterService THẬT; dedup qua ProcessedEventService THẬT.
    'worker-review-aggregation': () => {
      const { ReviewAggregationConsumer } = dist('modules/review/consumers/review-aggregation.consumer.js');
      const { ReviewAggregationService } = dist('modules/review/services/review-aggregation.service.js');
      const { ReviewEventDispatcher } = dist('modules/review/dispatchers/review-event.dispatcher.js');
      const { OutboxWriterService } = dist('modules/outbox/outbox-writer.service.js');
      const { ProcessedEventService } = dist('modules/messaging/consumers/processed-event.service.js');
      return {
        worker: 'review-aggregation',
        lop: [ReviewAggregationConsumer],
        providers: [ReviewAggregationConsumer, ReviewAggregationService, ReviewEventDispatcher,
          OutboxWriterService, ProcessedEventService],
        seed: 'review-tonghop.sql',
        bang: [
          { ten: 'catalog.products', sapTheo: ['id'] },
          { ten: 'platform.outbox_events', sapTheo: ['id'] },
          { ten: 'platform.processed_events', sapTheo: ['event_id', 'consumer'] },
        ],
      };
    },
    // Task 10: ProductViewConsumer (9 @RabbitSubscribe, consumerName
    // 'product-view') + ProductViewService + OutboxWriterService THẬT; dedup
    // qua ProcessedEventService THẬT. applyRatingUpdate/applyStockUpdate chạy
    // trên PrismaService toàn cục (ngoài tx dispatch) như Nest.
    'worker-product-view': () => {
      const { ProductViewConsumer } = dist('modules/product-view/consumers/product-view.consumer.js');
      const { ProductViewService } = dist('modules/product-view/product-view.service.js');
      const { OutboxWriterService } = dist('modules/outbox/outbox-writer.service.js');
      const { ProcessedEventService } = dist('modules/messaging/consumers/processed-event.service.js');
      return {
        worker: 'product-view',
        lop: [ProductViewConsumer],
        providers: [ProductViewConsumer, ProductViewService, OutboxWriterService, ProcessedEventService],
        seed: 'product-view.sql',
        bang: [
          { ten: 'catalog.product_view', sapTheo: ['id'] },
          { ten: 'platform.outbox_events', sapTheo: ['id'] },
          { ten: 'platform.processed_events', sapTheo: ['event_id', 'consumer'] },
        ],
      };
    },
    // Task 11: SearchSyncConsumer (consumerName 'search-sync-product', queue
    // search.sync.product-view) + SearchSyncService + ProductViewRepository +
    // ResilientCallService THẬT (breaker es-bulk-index); client ES thật trỏ
    // vào ES giả của bộ ghi; dedup qua ProcessedEventService THẬT.
    'worker-search-sync': () => {
      const { SearchSyncConsumer } = dist('modules/search/consumers/search-sync.consumer.js');
      const { SearchSyncService } = dist('modules/search/services/search-sync.service.js');
      const { SearchMetrics } = dist('modules/search/metrics/search-metrics.js');
      const { ProductViewRepository } = dist('modules/product-view/product-view.repository.js');
      const { ProcessedEventService } = dist('modules/messaging/consumers/processed-event.service.js');
      const r = resilience();
      return {
        worker: 'search-sync',
        lop: [SearchSyncConsumer],
        providers: [SearchSyncConsumer, SearchSyncService, ProductViewRepository, ProcessedEventService,
          { provide: SearchMetrics, useValue: metricGia() }, ...r.providers],
        seed: 'search-dongbo.sql',
        bang: [{ ten: 'platform.processed_events', sapTheo: ['event_id', 'consumer'] }],
        datLai: r.datLai,
      };
    },
    // SP6 lát 1, không phải worker (có controller, chạy như module route); nằm ở đây để dùng
    // chung resilience(). Ba route quản trị tìm kiếm trên Elasticsearch và RabbitMQ THẬT của
    // PROBE_ES_NODE, PROBE_RABBITMQ_URL: bên gọi đặt trạng thái đầu và chụp lại sau mỗi bước.
    'search-quantri': () => {
      const { ProductIndexMigrator } = dist('modules/search/infrastructure/product-index.migrator.js');
      const { SearchAdminController } = dist('modules/search/controllers/search-admin.controller.js');
      const { SearchBackfillService } = dist('modules/search/services/search-backfill.service.js');
      const { SearchDlqService } = dist('modules/search/services/search-dlq.service.js');
      const { SearchSyncService } = dist('modules/search/services/search-sync.service.js');
      const { ProductViewRepository } = dist('modules/product-view/product-view.repository.js');
      const { ELASTICSEARCH_CLIENT, elasticsearchClientProvider } = dist('modules/search/infrastructure/elasticsearch-client.provider.js');
      const { RABBITMQ_EXCHANGES, RABBITMQ_QUEUES } = dist('modules/messaging/topology.js');
      const { AmqpConnection } = req('@golevelup/nestjs-rabbitmq');
      const diaChi = (ten, cam) => {
        const u = new URL(process.env[ten] ?? '');
        if (u.hostname !== '127.0.0.1' || !u.port || u.port === cam) throw new Error(`probe: ${ten} phải là 127.0.0.1 với cổng khác ${cam}`);
        return u.href;
      };
      const [es, mq] = [diaChi('PROBE_ES_NODE', '9200'), diaChi('PROBE_RABBITMQ_URL', '5672')];
      const cauHinhES = { getOrThrow: (k) => ({ ELASTICSEARCH_NODE: es, ELASTICSEARCH_REQUEST_TIMEOUT_MS: 3000, ELASTICSEARCH_MAX_RETRIES: 2 })[k] };
      const r = resilience();
      return {
        controllers: [SearchAdminController],
        providers: [ProductIndexMigrator, SearchBackfillService, SearchDlqService, SearchSyncService, ProductViewRepository,
          { provide: ELASTICSEARCH_CLIENT, useFactory: () => elasticsearchClientProvider.useFactory(cauHinhES) },
          { provide: AmqpConnection, useFactory: async () => {
            const c = new AmqpConnection({ name: 'default', uri: mq, exchanges: RABBITMQ_EXCHANGES, queues: RABBITMQ_QUEUES,
              connectionInitOptions: { wait: true, timeout: 20000 }, channels: { default: { prefetchCount: 10, default: true } } });
            await c.init();
            return c;
          } },
          ...r.providers],
        seed: 'search-dongbo.sql',
        bang: [{ ten: 'catalog.product_view', sapTheo: ['id'] }, { ten: 'platform.outbox_events', sapTheo: ['id'] }],
        datLai: r.datLai,
      };
    },
    // Task 11: SearchCategoryMovedConsumer (consumerName
    // 'search-category-moved', queue search.sync.category-moved) +
    // SearchBackfillService + SearchSyncService + OutboxWriterService THẬT.
    'worker-search-category-moved': () => {
      const { SearchCategoryMovedConsumer } = dist('modules/search/consumers/search-category-moved.consumer.js');
      const { SearchBackfillService } = dist('modules/search/services/search-backfill.service.js');
      const { SearchSyncService } = dist('modules/search/services/search-sync.service.js');
      const { ProductViewRepository } = dist('modules/product-view/product-view.repository.js');
      const { OutboxWriterService } = dist('modules/outbox/outbox-writer.service.js');
      const { ProcessedEventService } = dist('modules/messaging/consumers/processed-event.service.js');
      const r = resilience();
      return {
        worker: 'search-category-moved',
        lop: [SearchCategoryMovedConsumer],
        providers: [SearchCategoryMovedConsumer, SearchBackfillService, SearchSyncService, ProductViewRepository,
          OutboxWriterService, ProcessedEventService, ...r.providers],
        seed: 'search-dongbo.sql',
        bang: [
          { ten: 'platform.outbox_events', sapTheo: ['id'] },
          { ten: 'platform.processed_events', sapTheo: ['event_id', 'consumer'] },
        ],
        datLai: r.datLai,
      };
    },
    // Task 12: SearchPopularService.refreshPopular @Cron('0 2 * * *', ICT).
    // Seed nền có partition DEFAULT để seed bước chèn dòng theo NOW() thật.
    'worker-search-popular': () => {
      const { SearchPopularService } = dist('modules/search/services/search-popular.service.js');
      const { SearchMetrics } = dist('modules/search/metrics/search-metrics.js');
      return {
        worker: 'search-popular',
        lop: [SearchPopularService],
        providers: [SearchPopularService, { provide: SearchMetrics, useValue: metricGia() }],
        seed: 'search-popular.sql',
        bang: [{ ten: 'search.search_log', sapTheo: ['id'] }],
      };
    },
    // Task 12: SearchLogPartitionService.rotatePartitions @Cron('0 1 1 * *',
    // ICT). zz_part.partitions (view của seed) là danh sách partition của
    // search.search_log kèm biên — dump như một bảng.
    'worker-search-log-partition': () => {
      const { SearchLogPartitionService } = dist('modules/search/services/search-log-partition.service.js');
      return {
        worker: 'search-log-partition',
        lop: [SearchLogPartitionService],
        providers: [SearchLogPartitionService],
        seed: 'search-partition.sql',
        bang: [
          { ten: 'zz_part.partitions', sapTheo: ['ten'] },
          { ten: 'search.search_log', sapTheo: ['id'] },
        ],
      };
    },
    // Task 12: FileGarbageCollectorService.sweep @Cron(EVERY_HOUR) trên
    // MinioService THẬT trỏ MinIO giả của replaydiff (PROBE_MINIO_*; thao tác
    // object do S3Gia phía Go ghi) và RedisService của app (khoá
    // cron:file-garbage-collector).
    'worker-file-gc': () => {
      const { FileGarbageCollectorService } = dist('core/storage/file-garbage-collector.service.js');
      const { MinioService } = dist('core/storage/minio.service.js');
      return {
        worker: 'file-gc',
        lop: [FileGarbageCollectorService],
        providers: [FileGarbageCollectorService, MinioService],
        seed: 'file-gc.sql',
        bang: [
          { ten: 'platform.file_objects', sapTheo: ['id'] },
          { ten: 'platform.file_references', sapTheo: ['id'] },
          { ten: 'zz_s3.objects', sapTheo: ['key'] },
        ],
      };
    },
    // SP4b lát 3: PaymentExpiryService.tick @Cron(EVERY_MINUTE) với
    // PaymentService, OrderService và outbox thật. Cổng thanh toán, voucher,
    // audit không dùng tới ở đường này.
    'worker-payment-expiry': () => {
      const { PaymentExpiryService } = dist('modules/payment/payment-expiry.service.js');
      const { PaymentConfig } = dist('modules/payment/payment.config.js');
      const { EventBus } = req('@nestjs/cqrs');
      const ENV = { PAYMENT_TIMEOUT_MINUTES: 15, PAYMENT_EXPIRY_BATCH_SIZE: 100, PAYMENT_EXPIRY_LOCK_TTL_SECONDS: 50 };
      const rong = (lop) => ({ provide: lop, useValue: {} });
      return {
        worker: 'payment-expiry',
        lop: [PaymentExpiryService],
        providers: [PaymentExpiryService, dist('modules/payment/payment.service.js').PaymentService,
          dist('modules/payment/payment.repository.js').PaymentRepository,
          { provide: PaymentConfig, useValue: new PaymentConfig({ getOrThrow: (k) => ENV[k] }) },
          dist('modules/order/order.service.js').OrderService, dist('modules/order/order.repository.js').OrderRepository,
          dist('modules/order/order-stats.service.js').OrderStatsService,
          dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
          { provide: EventBus, useValue: { publish() {} } }, // không ai nghe PaymentExpiredEvent
          rong(dist('modules/payment/providers/payment-provider.registry.js').PaymentProviderRegistry),
          rong(dist('modules/payment/payment.metrics.js').PaymentMetrics), rong(dist('modules/voucher/voucher.service.js').VoucherService),
          rong(dist('modules/stock/stock.service.js').StockService), rong(dist('core/audit/audit.service.js').AuditService)],
        seed: 'trading-ks4b3.sql',
        bang: ['trading.payments', 'trading.payment_transactions', 'trading.orders', 'trading.order_status_histories',
          'trading.refund_requests', 'platform.outbox_events'].map((ten) => ({ ten, sapTheo: ['id'] })),
      };
    },
    // SP4b lát 3: OrderExpiryService.expirePendingOrders @Cron(EVERY_MINUTE) với
    // OrderService và outbox thật.
    'worker-order-expiry': () => {
      const { OrderExpiryService } = dist('modules/order/order-expiry.service.js');
      const rong = (lop) => ({ provide: lop, useValue: {} });
      return {
        worker: 'order-expiry',
        lop: [OrderExpiryService],
        providers: [OrderExpiryService, dist('modules/order/order.service.js').OrderService, dist('modules/order/order.repository.js').OrderRepository,
          dist('modules/order/order-stats.service.js').OrderStatsService, dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
          { provide: req('@nestjs/cqrs').EventBus, useValue: { publish() {} } },
          rong(dist('modules/stock/stock.service.js').StockService), rong(dist('core/audit/audit.service.js').AuditService)],
        seed: 'trading-ks4b3.sql',
        bang: ['trading.payments', 'trading.payment_transactions', 'trading.orders', 'trading.order_status_histories',
          'trading.refund_requests', 'platform.outbox_events'].map((ten) => ({ ten, sapTheo: ['id'] })),
      };
    },
    // SP4b lát 4: OrderAutoCompleteService.processBatch @Cron(EVERY_HOUR) với
    // OrderService, StockService và outbox thật.
    'worker-order-auto-complete': () => {
      const { OrderAutoCompleteService } = dist('modules/order/order-auto-complete.service.js');
      return {
        worker: 'order-auto-complete',
        lop: [OrderAutoCompleteService],
        providers: [OrderAutoCompleteService, dist('modules/order/order.service.js').OrderService, dist('modules/order/order.repository.js').OrderRepository,
          dist('modules/order/order-stats.service.js').OrderStatsService, dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
          dist('modules/stock/stock.service.js').StockService,
          { provide: req('@nestjs/cqrs').EventBus, useValue: { publish() {} } },
          { provide: dist('core/audit/audit.service.js').AuditService, useValue: {} }],
        seed: 'trading-ks4b4.sql',
        bang: ['trading.orders', 'trading.order_status_histories', 'trading.refund_requests', 'catalog.inventories', 'catalog.inventory_ledger',
          'catalog.product_skus', 'catalog.products', 'platform.outbox_events'].map((ten) => ({ ten, sapTheo: ['id'] })),
      };
    },
    // SP5 lát 2: StockReservationConsumer với StockService, FlashSaleInventorySyncService
    // và hai script Lua thật; dedup qua ProcessedEventService thật.
    'worker-stock-reservation': () => {
      const { StockReservationConsumer } = dist('modules/messaging/consumers/stock-reservation.consumer.js');
      return {
        worker: 'stock-reservation',
        lop: [StockReservationConsumer],
        providers: [StockReservationConsumer, dist('modules/stock/stock.service.js').StockService,
          dist('modules/flash-sale/order/flash-sale-inventory-sync.service.js').FlashSaleInventorySyncService,
          dist('modules/flash-sale/helpers/flash-sale-lua-loader.js').FlashSaleLuaLoader,
          dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
          dist('modules/messaging/consumers/processed-event.service.js').ProcessedEventService],
        seed: 'flash-ngam.sql',
        bang: bangFlash,
      };
    },
    // SP5 lát 2: FlashSaleProcessor với FlashSaleQueueService, FlashSaleReconcileService và
    // FlashSaleGateway thật. Bước nhip có viec (tên job BullMQ) và chienDich. Gateway phát
    // qua moSocket. Hàng đợi BullMQ là đồ giả im lặng.
    'worker-flash-sale': () => {
      const f = (x) => dist('modules/flash-sale/' + x);
      const { getQueueToken } = req('@nestjs/bullmq');
      const { FlashSaleGateway } = f('realtime/flash-sale.gateway.js');
      const { FlashSaleProcessor } = f('workers/flash-sale.processor.js');
      const gateway = new FlashSaleGateway({}, {});
      const phat = moSocket('/flash-sale');
      return {
        worker: 'flash-sale',
        lop: [FlashSaleProcessor],
        providers: [FlashSaleProcessor, f('queue/flash-sale-queue.service.js').FlashSaleQueueService,
          f('workers/flash-sale-reconcile.service.js').FlashSaleReconcileService,
          f('campaign/flash-sale-campaign.repository.js').FlashSaleCampaignRepository,
          f('order/flash-sale-inventory-sync.service.js').FlashSaleInventorySyncService,
          f('helpers/flash-sale-lua-loader.js').FlashSaleLuaLoader,
          dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
          { provide: FlashSaleGateway, useValue: gateway },
          { provide: getQueueToken(f('flash-sale.constants.js').FLASH_SALE_QUEUE), useValue: { upsertJobScheduler: async () => {}, removeJobScheduler: async () => true } }],
        chayViec: async (app, buoc) => {
          gateway.server = await phat.mo();
          try {
            await app.get(FlashSaleProcessor).process({ name: buoc.viec, data: { campaignId: buoc.chienDich } });
          } finally {
            await phat.xong();
          }
        },
        seed: 'flash-ngam.sql',
        bang: bangFlash,
      };
    },
    // SP6 lát 2: NotificationDispatchConsumer với template, tuỳ chọn, dispatcher trong app và
    // gateway thật, phát qua redis-adapter thật. Loại port nguyên không có email nên
    // EmailDispatcher là đồ giả ném lỗi.
    'worker-notification-dispatch': () => {
      const f = (x) => dist('modules/notification/' + x);
      const { NotificationDispatchConsumer } = f('consumers/notification-dispatch.consumer.js');
      const { NotificationGateway } = f('realtime/notification.gateway.js');
      const gateway = new NotificationGateway({}, {});
      const phat = moSocket('/notifications');
      return {
        worker: 'notification-dispatch',
        lop: [NotificationDispatchConsumer],
        providers: [NotificationDispatchConsumer, f('dispatchers/in-app.dispatcher.js').InAppDispatcher, f('dispatchers/socket.dispatcher.js').SocketDispatcher,
          f('services/notification-template.service.js').NotificationTemplateService, f('services/notification-preference.service.js').NotificationPreferenceService,
          dist('modules/messaging/consumers/processed-event.service.js').ProcessedEventService,
          { provide: NotificationGateway, useValue: gateway },
          { provide: f('dispatchers/email.dispatcher.js').EmailDispatcher, useValue: { send() { throw new Error('probe: không loại nào ở đây có email'); } } }],
        truocMessage: async () => { gateway.server = await phat.mo(); },
        sauMessage: () => phat.xong(),
        seed: 'thong-bao-phat.sql',
        bang: [{ ten: 'platform.notifications', sapTheo: ['id'] }, { ten: 'platform.notification_preferences', sapTheo: ['user_id', 'type', 'channel'] },
          { ten: 'platform.email_delivery_logs', sapTheo: ['id'] }, { ten: 'platform.processed_events', sapTheo: ['event_id', 'consumer'] }],
      };
    },
  };
}

// timMethod: method của các lớp mục có metadata khoa thoả loc.
function timMethod(lop, khoa, loc) {
  const ra = [];
  for (const L of lop) {
    for (const ten of Object.getOwnPropertyNames(L.prototype)) {
      if (ten === 'constructor') continue;
      const f = L.prototype[ten];
      if (typeof f !== 'function') continue;
      const meta = Reflect.getMetadata(khoa, f);
      if (meta !== undefined && loc(meta, ten)) ra.push({ L, ten });
    }
  }
  return ra;
}

// clientRedisLoi: client giả mà mọi method reject lỗi trả lời READONLY (tên
// ReplyError như redis-errors của ioredis).
function clientRedisLoi() {
  const loi = () => {
    const e = new Error("READONLY You can't write against a read only replica. (p-offline)");
    e.name = 'ReplyError';
    return Promise.reject(e);
  };
  return new Proxy({}, { get: () => loi });
}

// chayBuocWorker chạy một bước trên app (đồng hồ ảo do bên gọi đặt).
// RedisService: lớp provider Redis của app (useValue { getClient }).
export async function chayBuocWorker({ app, MOD, buoc, poolDB, dirSeed, boGhi, req, RedisService }) {
  if (buoc.worker !== MOD.worker) throw new Error(`bước của worker ${buoc.worker}, app là ${MOD.worker}`);
  if (buoc.seed) await poolDB.query(fs.readFileSync(path.join(dirSeed, buoc.seed), 'utf8'));
  const redisSv = app.get(RedisService);
  for (const k of Object.keys(buoc.redisDat ?? {}).sort()) {
    await redisSv.getClient().set(k, buoc.redisDat[k], 'EX', 600);
  }
  for (const [k, ds] of Object.entries(buoc.redisHang ?? {})) {
    for (let i = 0; i < ds.length; i++) await redisSv.getClient().zadd(k, i + 1, ds[i]);
  }
  boGhi.amqp.ghi = [];
  boGhi.amqp.loi = [];
  boGhi.amqp.connected = !buoc.matKetNoi;
  boGhi.amqp.tuChoi = !!buoc.brokerTuChoi;
  boGhi.es.ghi = [];
  boGhi.es.kb = docKichBanES(buoc.esTraVe);
  let khoa = null;
  if (buoc.giuKhoaAdvisory) {
    khoa = await poolDB.connect();
    try {
      await khoa.query('BEGIN');
      await khoa.query('SELECT pg_advisory_xact_lock(hashtext($1))', [buoc.giuKhoaAdvisory]);
    } catch (e) {
      await khoa.query('ROLLBACK').catch(() => {});
      khoa.release();
      throw e;
    }
  }
  const getClientThat = redisSv.getClient;
  if (buoc.redisLoi) {
    const gia = clientRedisLoi();
    redisSv.getClient = () => gia;
  }
  try {
    return await chayBuocTrongKhoa({ app, MOD, buoc, boGhi, req });
  } finally {
    redisSv.getClient = getClientThat;
    if (khoa) {
      await khoa.query('ROLLBACK').catch(() => {});
      khoa.release();
    }
  }
}

async function chayBuocTrongKhoa({ app, MOD, buoc, boGhi, req }) {
  let ketQua;
  if (buoc.loai === 'message') {
    const { RABBIT_HANDLER, Nack } = req('@golevelup/nestjs-rabbitmq');
    const ms = timMethod(MOD.lop, RABBIT_HANDLER, (m) => m.queue === buoc.queue);
    if (ms.length !== 1) throw new Error(`queue ${buoc.queue}: ${ms.length} handler`);
    const inst = app.get(ms[0].L);
    // payloadText: đúng byte của payload trong file mục (Go gửi kèm — JSON.parse
    // làm tròn số lớn); vắng thì tuần tự hoá lại payload.
    const content = Buffer.from(buoc.payloadText ?? (buoc.payload === undefined ? '' : JSON.stringify(buoc.payload)));
    const headers = buoc.headers ?? {};
    const msg = {
      content,
      fields: { deliveryTag: 1, redelivered: false, exchange: '', routingKey: buoc.routingKey ?? '', consumerTag: 'p-offline' },
      properties: { headers, ...(buoc.messageId != null ? { messageId: buoc.messageId } : {}) },
    };
    // deserializeMessage: `if (msg.content)` — Buffer rỗng vẫn truthy ⇒
    // JSON.parse(content.toString()) luôn chạy (deserializer mặc định).
    // Ném (thân rỗng hay không phải JSON) hay lỗi thoát handler ⇒ khối catch
    // của setupSubscriberChannel ⇒ errorHandler theo
    // defaultSubscribeErrorBehavior = REQUEUE (Nest không đổi) ⇒ nack requeue.
    await MOD.truocMessage?.();
    try {
      const payload = JSON.parse(content.toString());
      const r = await inst[ms[0].ten](payload, msg, headers);
      ketQua = r instanceof Nack ? (r.requeue ? 'nack-requeue' : 'nack') : 'ack';
    } catch {
      ketQua = 'nack-requeue';
    }
    await MOD.sauMessage?.();
  } else if (buoc.loai === 'nhip' && buoc.viec) {
    try {
      await MOD.chayViec(app, buoc);
      ketQua = 'ack';
    } catch {
      ketQua = 'nack';
    }
  } else if (buoc.loai === 'nhip') {
    const ms = timMethod(MOD.lop, 'SCHEDULE_CRON_OPTIONS', (_m, ten) => MOD.nhip == null || ten === MOD.nhip);
    if (ms.length !== 1) throw new Error(`worker ${MOD.worker}: ${ms.length} method @Cron`);
    try {
      await app.get(ms[0].L)[ms[0].ten]();
      ketQua = 'ack';
    } catch {
      ketQua = 'nack';
    }
  } else {
    throw new Error(`loai bước ${buoc.loai}`);
  }
  if (boGhi.amqp.loi.length) throw new Error(boGhi.amqp.loi.join('; '));
  return { ketQua, amqp: boGhi.amqp.ghi, es: boGhi.es.ghi, s3: [] };
}
