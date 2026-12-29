#!/usr/bin/env node
// scripts/probe/p-offline.mjs
//
// App NestJS OFFLINE tổng quát cho route ghi SP3 (spec SP3 §4.1, QĐ3-4; plan
// sp3a Task 8). Mẫu dựng: .superpowers/sdd/ks3/bang-chung/hop-dong/p-cat.mjs
// (KS3) và scripts/probe/p-auth-offline.mjs (đồng hồ ảo, khoá DB 15, cổng điều
// khiển). p-auth-offline.mjs KHÔNG đổi: golden auth-off-* phụ thuộc nó.
//
// Dựng (mọi class nạp từ backend/dist và node_modules của repo NestJS — không
// sửa repo đó): controller + provider THẬT của module (bảng MODULE), 5
// APP_GUARD theo thứ tự ADR-001 (JwtAuthGuard, RateLimitGuard,
// TokenBucketGuard, FeatureFlagGuard, CsrfGuard), PoliciesGuard với
// AuthzService thật (KHÔNG onModuleInit), ValidationPipe như main.ts,
// HttpExceptionFilter, TransformInterceptor, LoggingInterceptor, middleware
// CorrelationId/DrainTracker/HttpMetrics, enableCors, setGlobalPrefix,
// trust proxy 1, apiHelmet, cookieParser. JwtModule với secret CI công khai
// (JWT_SECRET=ci-secret); không cron, consumer hay Swagger.
//
// Database: PROBE_DATABASE_URL (tên phải là schema_selftest_<12 hex>, Go dựng
// bằng testdb.TaoDatabaseIDTatDinh + rbac.sql, auth-seed.sql, seed của module),
// hoặc vắng thì tự dựng như thế trên DIRECT_URL rồi DROP khi xong. Không bao
// giờ chạm DB dev. Redis: DB 15 dưới khoá file chung (PROBE_KHOA_DB15=da-giu
// khi bên gọi đã giữ; không thì tự chạy lại dưới flock).
//
// Đồng hồ: Date toàn cục là đồng hồ ảo (msDongHo của mục; Prisma
// @default(now())/@updatedAt và JWT theo nó). NOW() của Postgres là giờ thật:
// dbSau thay giá trị thời gian không bằng đồng hồ ảo, không có trong dump
// trước request và nằm trong cửa sổ giờ thật của request bằng "<now-server>"
// (spec SP3 §4.3) — cùng luật với replaydiff.ThayNowServer phía Go.
//
// Mục (muc): {"module","method","path","auth": "ADMIN"|"USER"|"SELLER"|null,
// "csrf": "co"|"khong"|"lech", "contentType"?, "body"? (văn bản) | "bodyB64"?,
// "authorization"? (thay auth), "sub"?/"sid"? (thay sub/sid của token), "xff"?, "msDongHo"}. Phiên session:off-<role> của ba user seed được đặt sau
// mỗi lần xoá.
//
// Chế độ:
//   --module <tên> --chup <file>   file {"muc": …}: xoá, chạy mục, in MỘT dòng
//                                  {"status","headers":[[tên,giá trị]…] (bỏ
//                                  VOLATILE),"body" (văn bản thô),"dbSau"}.
//   --module <tên> --ghi-golden <file.jsonl>
//                                  mỗi dòng {"id","muc"}: chụp và ghi
//                                  $GOLDEN_DIR/offline/<id>.json = {"id",
//                                  "nguon":"probe:p-offline","muc","status",
//                                  "headers","body","dbSau","pub"?}. Kiểm --kiem-golden
//                                  của lượt trước khi ghi KHÔNG chạy: ghi xong
//                                  thì chạy --kiem-golden (độ tất định).
//   --module <tên> --kiem-golden   replay mọi golden <module>-off-* của
//                                  $GOLDEN_DIR/offline (mặc định
//                                  test/golden/offline): status, headers,
//                                  body, dbSau phải trùng; lệch ⇒ exit 1.
//   --module <tên> --dua <file>    {"ten","lan","song":[muc…]}: mỗi lượt xoá
//                                  rồi gửi song song, in {"lan","status":[…],
//                                  "dbSau"}.
//   --module <tên> --phuc-vu <cổng> --dieu-khien <cổng>
//                                  app nghe 127.0.0.1; in {"sanSang":true,
//                                  "cong","congDieuKhien"}. Điều khiển:
//                                  POST /__dieu-khien/dong-ho {"ms"},
//                                  POST /__dieu-khien/xoa (warm lại L1),
//                                  POST /__dieu-khien/cho-audit,
//                                  POST /__dieu-khien/pub (trả []string rồi xoá).
//                                  POST /__dieu-khien/worker (module worker-*:
//                                  một bước golden.BuocWorker, trả kết quả).
//                                  Dừng khi stdin đóng. Feature-flags chỉ dùng
//                                  kênh ks3b-…; capture/check tự sinh khi vắng.
//
// Module worker-<tên> (SP4a, spec SP4 §6.1; p-offline-worker.mjs): dựng
// consumer/service THẬT của worker với AmqpConnection giả và Elasticsearch giả
// (bộ ghi lệnh), không controller. Chỉ --phuc-vu và --chup: --chup <file> đọc
// {"buoc": BuocWorker}, xoá, chạy bước, in {"ketQua","amqp","es","s3","dbSau",
// "redis"} (redis: key ⇒ {kieu, giaTri (string), pttl}, bỏ session:*).
// Exit: 0 xong; 1 lệch/hỏng; 2 đối số hay môi trường sai.
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import http from 'node:http';
import crypto from 'node:crypto';
import { spawnSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { moduleWorker, taoBoGhi, chayBuocWorker } from './p-offline-worker.mjs';

const TEN = 'p-offline';
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GOLDEN_DIR = path.resolve(process.env.GOLDEN_DIR ?? path.join(REPO_GO, 'test', 'golden'));
const DIR_SEED = path.join(REPO_GO, 'test', 'testdb', 'seed');
const MAU_TEN_DB = /^schema_selftest_[0-9a-f]{12}$/;
const SECRET = 'ci-secret';

// Bản chép của testdb.SQLIDTatDinh (TestProbeOffline_SQLIDTatDinh_TrungGo).
const SQL_ID_TAT_DINH = `CREATE SEQUENCE public.thu_uuid_seq;
CREATE OR REPLACE FUNCTION public.uuid_generate_v7() RETURNS uuid LANGUAGE sql AS
  $$ SELECT ('01a00000-0000-7000-8000-' || lpad(to_hex(nextval('public.thu_uuid_seq')), 12, '0'))::uuid $$;`;

// User seed của auth-seed.sql cho ba role.
const UID = {
  ADMIN: '5b2c0000-0000-7000-8000-000000000a01',
  SELLER: '5b2c0000-0000-7000-8000-000000000a02',
  USER: '5b2c0000-0000-7000-8000-000000049941',
};
const CSRF = '9a8b7c6d5e4f30211203f4e5d6c7b8a99a8b7c6d5e4f30211203f4e5d6c7b8a9';
const CSRF_LECH = 'cd'.repeat(32);

// Đúng tập VOLATILE của scripts/capture-golden.sh.
const VOLATILE = new Set(['date', 'content-length', 'etag', 'x-correlation-id', 'set-cookie', 'connection',
  'keep-alive', 'x-ratelimit-remaining', 'x-ratelimit-reset', 'retry-after']);

// ---------------------------------------------------------------------------
// Đối số

const ts = process.argv.slice(2);
const lay = (ten) => {
  const i = ts.indexOf(ten);
  return i >= 0 ? ts[i + 1] : undefined;
};
const sai = (msg) => {
  console.error(`${TEN}: ${msg}`);
  process.exit(2);
};
const TEN_MODULE = lay('--module');
const CHE_DO = ['--chup', '--ghi-golden', '--kiem-golden', '--dua', '--phuc-vu'].filter((x) => ts.includes(x));
if (!TEN_MODULE) sai('thiếu --module');
if (CHE_DO.length !== 1) sai('cần đúng một chế độ: --chup | --ghi-golden | --kiem-golden | --dua | --phuc-vu');
if (TEN_MODULE === 'feature-flags') {
  const kenh = process.env.FEATURE_FLAGS_PUBSUB_CHANNEL;
  if (kenh != null && !/^ks3b-.+/.test(kenh)) sai('FEATURE_FLAGS_PUBSUB_CHANNEL phải là kênh thử ks3b-…');
  if (kenh == null) {
    if (!['--chup', '--ghi-golden', '--kiem-golden'].includes(CHE_DO[0])) sai('thiếu FEATURE_FLAGS_PUBSUB_CHANNEL (ks3b-…)');
    process.env.FEATURE_FLAGS_PUBSUB_CHANNEL = 'ks3b-' + crypto.randomBytes(12).toString('hex');
  }
}
if (process.env.REDIS_DB === '15') sai('REDIS_DB = 15 trùng DB thử');

// Khoá DB 15 (cùng đường với test/testredis.DuongDanKhoa).
const DUONG_KHOA = path.join(process.env.TMPDIR || '/tmp', 'flash-sale-golang-redis-db15.lock');
if (process.env.PROBE_KHOA_DB15 !== 'da-giu') {
  const r = spawnSync('flock', ['-w', process.env.CHO_KHOA_DB15_TOI_DA || '1800', DUONG_KHOA, process.execPath, ...process.argv.slice(1)], {
    stdio: 'inherit',
    env: { ...process.env, PROBE_KHOA_DB15: 'da-giu' },
  });
  if (r.error) sai(`không chạy được flock: ${r.error.message}`);
  process.exit(r.status ?? 1);
}

// ---------------------------------------------------------------------------
// Đồng hồ ảo — TRƯỚC khi nạp Nest.

const DateThat = Date;
let msAo = DateThat.now();
globalThis.Date = new Proxy(DateThat, {
  construct(dich, a, moi) {
    return Reflect.construct(dich, a.length === 0 ? [msAo] : a, moi);
  },
  apply() {
    return new DateThat(msAo).toString();
  },
  get(dich, k, nhan) {
    return k === 'now' ? () => msAo : Reflect.get(dich, k, nhan);
  },
});

// ---------------------------------------------------------------------------
// randomUUID tất định cho object key của MinioService (lát 3d.2): lời gọi từ
// minio.service.js lấy 0a000000-0000-4000-8000-<đếm 12 hex>, đếm về 0 mỗi
// xoa(); mọi lời gọi khác dùng bản thật. Phía Go: routerDeps.SinhUUID.
// Cổng MoMo, VNPay (requestId) và MOCK (8 ký tự đầu thành mã giao dịch, lát 4b3): đếm
// ở nhóm đầu, 0b<đếm 6 hex>-0000-4000-8000-000000000000, cũng về 0 mỗi xoa().
const uuidThat = crypto.randomUUID.bind(crypto);
let demUUID = 0;
let demUUIDCong = 0;
let demNhom = 0;
crypto.randomUUID = (...a) => {
  const st = new Error().stack ?? '';
  if (/minio\.service\.js/.test(st)) {
    demUUID += 1;
    return '0a000000-0000-4000-8000-' + demUUID.toString(16).padStart(12, '0');
  }
  // groupId của lượt đặt hàng; đơn flash sale lấy thêm idempotencyKey sau groupId.
  if (/(checkout|flash-sale-order)\.service\.js/.test(st)) {
    demNhom += 1;
    return '0c' + demNhom.toString(16).padStart(6, '0') + '-0000-4000-8000-000000000000';
  }
  if (/(momo|mock|vnpay)\.provider\.js/.test(st)) {
    demUUIDCong += 1;
    return '0b' + demUUIDCong.toString(16).padStart(6, '0') + '-0000-4000-8000-000000000000';
  }
  return uuidThat(...a);
};

// randomBytes(3) của số đơn (checkout.utils.js): bộ đếm big-endian, về 0 mỗi
// xoa(). Phía Go: routerDeps.Ngau3.
const rbThat = crypto.randomBytes.bind(crypto);
let demSoDon = 0;
crypto.randomBytes = (n, ...a) => {
  if (n === 3 && /(checkout\.utils|flash-sale-order\.service)\.js/.test(new Error().stack ?? '')) {
    demSoDon += 1;
    return Buffer.from([demSoDon >> 16, demSoDon >> 8, demSoDon].map((x) => x & 0xff));
  }
  return rbThat(n, ...a);
};

// Byte ngẫu nhiên tất định cho uuid.v7() của product.service (lát 3e) và
// checkout.service (id đơn, 4b3): lời gọi
// getRandomValues từ uuid/dist-node/rng.js nhận 16 byte 0 trừ byte 11..15 là
// bộ đếm (big-endian), đếm về 0 mỗi xoa(). Trạng thái v7 (msecs, seq) của gói
// uuid KHÔNG đặt lại được: phía Go giữ trạng thái cả lượt chạy như thế
// (uuidv7.May, routerDeps.SinhV7).
const grvThat = globalThis.crypto.getRandomValues.bind(globalThis.crypto);
let demRng = 0;
globalThis.crypto.getRandomValues = (mang) => {
  if (mang instanceof Uint8Array && mang.length === 16 && /uuid[\\/]dist-node[\\/]rng\.js/.test(new Error().stack ?? '')) {
    demRng += 1;
    mang.fill(0);
    let n = demRng;
    for (let i = 15; i >= 11; i--) { mang[i] = n & 0xff; n = Math.floor(n / 256); }
    return mang;
  }
  return grvThat(mang);
};

// ---------------------------------------------------------------------------
// Nest

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
req('reflect-metadata');
const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
const { Module, ValidationPipe } = req('@nestjs/common');
const { ConfigService } = req('@nestjs/config');
const { JwtModule } = req('@nestjs/jwt');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const cookieParser = req('cookie-parser');
const Redis = req('ioredis').default;
const pg = createRequire(req.resolve('@prisma/adapter-pg'))('pg');

const { AuthzService } = dist('modules/authz/authz.service.js');
const { CsrfService } = dist('common/csrf/csrf.service.js');
const { CsrfGuard } = dist('common/csrf/csrf.guard.js');
const { RedisService } = dist('core/cache/redis.service.js');
const { PrismaService } = dist('core/database/prisma.service.js');
const { HttpExceptionFilter } = dist('common/filters/http-exception.filter.js');
const { TransformInterceptor } = dist('common/interceptors/transform.interceptor.js');
const { LoggingInterceptor } = dist('common/interceptors/logging.interceptor.js');
const { JwtAuthGuard } = dist('common/guards/jwt-auth.guard.js');
const { RateLimitGuard } = dist('common/guards/rate-limit.guard.js');
const { TokenBucketGuard } = dist('throttler/token-bucket.guard.js');
const { TokenBucketRedisStore } = dist('throttler/token-bucket-redis.store.js');
const { ThrottlerMetrics } = dist('throttler/throttler.metrics.js');
const { throttlerConfig } = dist('throttler/throttler.config.js');
const { FeatureFlagGuard } = dist('core/feature-flags/feature-flag.guard.js');
const { FeatureFlagsService } = dist('core/feature-flags/feature-flags.service.js');
const { CorrelationIdMiddleware } = dist('common/middleware/correlation-id.middleware.js');
const { apiHelmet } = dist('common/middleware/security-headers.js');
const { DrainTrackerMiddleware } = dist('lifecycle/drain-tracker.middleware.js');
const { DrainTracker } = dist('lifecycle/drain-tracker.service.js');
const { LifecycleMetrics } = dist('lifecycle/lifecycle.metrics.js');
const { HttpMetricsMiddleware } = dist('observability/http-metrics.middleware.js');

// Bảng module: mỗi lát SP3 thêm một mục. bang: bảng dump vào dbSau, khoá sắp.
const khongLam = { inc() {}, observe() {}, set() {}, startTimer: () => () => {} };
const auditDangChay = new Set();
async function choAudit() {
  if (MOD.choNen && appDangChay) await MOD.choNen(appDangChay); // việc nền của module (job mock của 4b3)
  while (auditDangChay.size) await Promise.all([...auditDangChay]);
}
// auditProbe: AuditService thật, ghi qua prisma; mỗi lần ghi được theo dõi để
// xoa() và --dua chờ hết audit fire-and-forget.
function auditProbe() {
  const { AuditService } = dist('core/audit/audit.service.js');
  class ProbeAuditService extends AuditService {
    constructor() {
      super({ auditLog: { create: (...a) => {
        const p = Promise.resolve(prisma.auditLog.create(...a));
        auditDangChay.add(p);
        p.then(() => auditDangChay.delete(p), () => auditDangChay.delete(p));
        return p;
      } } });
    }
  }
  return [AuditService, ProbeAuditService];
}
// camCham: đồ giả ném khi bị gọi. Nest đọc then, constructor, symbol và hook
// vòng đời của mọi provider lúc dựng app, nên các key đó là undefined.
const KEY_NEST = new Set(['then', 'constructor', 'onModuleInit', 'onApplicationBootstrap', 'onModuleDestroy',
  'beforeApplicationShutdown', 'onApplicationShutdown']);
function camCham(ten) {
  return new Proxy({}, {
    get(_dich, k) {
      if (typeof k === 'symbol' || KEY_NEST.has(k)) return undefined;
      return () => { throw new Error(`probe: không được chạm ${ten}.${k}`); };
    },
  });
}
const MODULE = {
  'feature-flags': () => {
    const { FeatureFlagsRepository } = dist('core/feature-flags/feature-flags.repository.js');
    const { FeatureFlagsCache } = dist('core/feature-flags/feature-flags.cache.js');
    const { FeatureFlagsPubSub } = dist('core/feature-flags/feature-flags.pubsub.js');
    const { FeatureFlagsMetrics } = dist('core/feature-flags/feature-flags.metrics.js');
    const [AuditService, ProbeAuditService] = auditProbe();
    return {
      controllers: [dist('modules/admin/feature-flags-admin.controller.js').FeatureFlagsAdminController,
        dist('modules/feature-flags/feature-flags.controller.js').FeatureFlagsPublicController],
      providers: [FeatureFlagsService, FeatureFlagsRepository, FeatureFlagsCache, FeatureFlagsPubSub,
        { provide: AuditService, useClass: ProbeAuditService },
        { provide: FeatureFlagsMetrics, useValue: Object.fromEntries(['evaluations', 'cacheHits', 'evalErrors', 'invalidations', 'killSwitchToggles'].map((k) => [k, khongLam])) }],
      cache: FeatureFlagsCache,
      seed: 'feature-flags-ks3b.sql',
      bang: [{ ten: 'platform.feature_flags', sapTheo: ['name'] }, { ten: 'platform.audit_logs', sapTheo: ['created_at', 'id'] }],
    };
  },
  // Lát 3c: ShopController + SellerApplicationController chung một app (chung
  // seed). Route logo cần MinioService — lát 3d; ở đây là giả, gọi là lỗi.
  shop: () => {
    const [AuditService, ProbeAuditService] = auditProbe();
    const { MinioService } = dist('core/storage/minio.service.js');
    const { EventEmitter2 } = req('@nestjs/event-emitter');
    return {
      controllers: [dist('modules/shop/shop.controller.js').ShopController,
        dist('modules/seller-application/seller-application.controller.js').SellerApplicationController],
      providers: [dist('modules/shop/shop.service.js').ShopService, dist('modules/shop/shop.repository.js').ShopRepository,
        dist('modules/seller-application/seller-application.service.js').SellerApplicationService,
        { provide: MinioService, useValue: {} }, // route logo (lát 3d) gọi vào sẽ 500
        // Không listener nào trong app thử: emit chỉ trả false (cùng EventEmitter2 rỗng).
        { provide: EventEmitter2, useValue: new EventEmitter2() },
        { provide: AuditService, useClass: ProbeAuditService }],
      seed: 'shop-ks3c.sql',
      bang: [
        { ten: 'catalog.shops', sapTheo: ['id'] },
        { ten: 'iam.seller_applications', sapTheo: ['id'] },
        { ten: 'iam.users', sapTheo: ['id'] },
        { ten: 'platform.audit_logs', sapTheo: ['created_at', 'id'] },
      ],
    };
  },
  // Lát 3d.2: UploadController + ShopController (route logo) trên MinioService
  // THẬT, trỏ vào MinIO giả của replaydiff (PROBE_MINIO_ENDPOINT/PORT; seed
  // tạo bảng zz_s3.objects mà MinIO giả đọc).
  upload: () => {
    const [AuditService, ProbeAuditService] = auditProbe();
    return {
      controllers: [dist('modules/upload/upload.controller.js').UploadController,
        dist('modules/shop/shop.controller.js').ShopController],
      providers: [dist('core/storage/minio.service.js').MinioService,
        dist('modules/shop/shop.service.js').ShopService, dist('modules/shop/shop.repository.js').ShopRepository,
        { provide: AuditService, useClass: ProbeAuditService }],
      seed: 'upload-ks3d2.sql',
      bang: [
        { ten: 'platform.file_objects', sapTheo: ['id'] },
        { ten: 'platform.file_references', sapTheo: ['id'] },
        { ten: 'zz_s3.objects', sapTheo: ['key'] },
        { ten: 'catalog.shops', sapTheo: ['id'] },
        { ten: 'platform.audit_logs', sapTheo: ['created_at', 'id'] },
      ],
    };
  },
  // Lát 3e: ProductController (route ghi; GET không thuộc lát) với
  // RequireRecentAuthGuard, OwnershipGuard + ProductOwnershipStrategy thật,
  // OutboxWriterService thật (ghi platform.outbox_events trong tx).
  product: () => ({
    controllers: [dist('modules/product/product.controller.js').ProductController],
    providers: [dist('modules/product/product.service.js').ProductService,
      dist('modules/product/product.repository.js').ProductRepository,
      dist('modules/shop/shop.repository.js').ShopRepository,
      dist('modules/category/category.service.js').CategoryService,
      dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
      dist('modules/product-view/product-view.repository.js').ProductViewRepository,
      dist('modules/authz/strategies/ownership/product-ownership.strategy.js').ProductOwnershipStrategy],
    seed: 'product-ks3e.sql',
    bang: [
      { ten: 'catalog.products', sapTheo: ['id'] },
      { ten: 'catalog.product_attributes', sapTheo: ['id'] },
      { ten: 'catalog.attribute_values', sapTheo: ['id'] },
      { ten: 'catalog.product_skus', sapTheo: ['id'] },
      { ten: 'catalog.inventories', sapTheo: ['id'] },
      { ten: 'platform.outbox_events', sapTheo: ['id'] },
    ],
  }),
  // Lát 3f: bốn controller voucher (VoucherService thật, không tx, không
  // outbox). DiscountCalculator chỉ để DI (validate/consume thuộc SP4).
  voucher: () => ({
    controllers: [dist('modules/voucher/voucher.controller.js').VoucherController,
      dist('modules/voucher/shop-voucher.controller.js').ShopVoucherController,
      dist('modules/voucher/seller-voucher.controller.js').SellerVoucherController,
      dist('modules/voucher/admin-voucher.controller.js').AdminVoucherController],
    providers: [dist('modules/voucher/voucher.service.js').VoucherService,
      dist('modules/voucher/voucher.repository.js').VoucherRepository,
      dist('modules/voucher/discount-calculator.js').DiscountCalculator],
    seed: 'voucher-ks3f.sql',
    bang: [
      { ten: 'marketing.campaigns', sapTheo: ['id'] },
      { ten: 'marketing.coupons', sapTheo: ['id'] },
      { ten: 'marketing.voucher_wallets', sapTheo: ['id'] },
      { ten: 'marketing.payment_discounts', sapTheo: ['id'] },
    ],
  }),
  // SP4b lát 1: CartController với CartService, CartValidationService thật
  // (spec SP4b §6 lát 1). Seed có .redis.json cho năm user thử.
  cart: () => {
    const [AuditService, ProbeAuditService] = auditProbe();
    return {
      controllers: [dist('modules/cart/cart.controller.js').CartController],
      providers: [dist('modules/cart/cart.service.js').CartService,
        dist('modules/cart/cart-validation.service.js').CartValidationService,
        { provide: AuditService, useClass: ProbeAuditService }],
      seed: 'cart-ks4b1.sql',
      bang: [
        { ten: 'trading.carts', sapTheo: ['id'] },
        { ten: 'trading.cart_items', sapTheo: ['id'] },
        { ten: 'platform.audit_logs', sapTheo: ['created_at', 'id'] },
      ],
    };
  },
  // SP4b lát 2: 13 route chỉ đọc của đơn, thanh toán, hoàn tiền. Ba module Nest
  // chung một app vì RefundService gọi PaymentService, PaymentService gọi
  // OrderService. Thứ chỉ route ghi mới chạm tới là camCham: chạm là ném, để
  // lát 3–5 thay từng cái bằng đồ thật.
  trading: () => {
    const [AuditService, ProbeAuditService] = auditProbe();
    const { EventBus } = req('@nestjs/cqrs');
    const { PAYMENT_PROVIDER } = dist('modules/payment/providers/payment-provider.token.js');
    const cam = (lop) => ({ provide: lop, useValue: camCham(lop.name) });
    return {
      controllers: [dist('modules/order/order.controller.js').OrderController,
        dist('modules/payment/payment.controller.js').PaymentController,
        dist('modules/payment/webhooks/vnpay-webhook.controller.js').VNPayWebhookController,
        dist('modules/payment/admin/refund.controller.js').RefundController,
        dist('modules/refund/refund.controller.js').RefundController,
        dist('modules/refund/refund-admin.controller.js').RefundAdminController],
      providers: [dist('modules/order/order.service.js').OrderService,
        dist('modules/order/order-stats.service.js').OrderStatsService,
        dist('modules/order/order.repository.js').OrderRepository,
        dist('modules/payment/payment.service.js').PaymentService,
        dist('modules/payment/payment.repository.js').PaymentRepository,
        dist('modules/payment/providers/payment-provider.registry.js').PaymentProviderRegistry,
        dist('modules/refund/refund.service.js').RefundService,
        dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
        dist('modules/idempotency/idempotency.service.js').IdempotencyService,
        dist('modules/idempotency/idempotency.interceptor.js').IdempotencyInterceptor,
        // Thứ tự cổng của payment.module.ts:48-50 (ngoài production).
        { provide: PAYMENT_PROVIDER, useValue: ['VNPAY', 'MOMO', 'MOCK'].map((name) => ({ name })) },
        cam(dist('modules/stock/stock.service.js').StockService), cam(EventBus),
        cam(dist('modules/voucher/voucher.service.js').VoucherService),
        cam(dist('modules/payment/payment.config.js').PaymentConfig),
        cam(dist('modules/payment/payment.metrics.js').PaymentMetrics),
        { provide: AuditService, useClass: ProbeAuditService }],
      seed: 'trading-ks4b2.sql',
      bang: ['orders', 'order_items', 'order_status_histories', 'payments', 'payment_transactions', 'refund_requests']
        .map((t) => ({ ten: 'trading.' + t, sapTheo: ['id'] })),
    };
  },
  // SP4b lát 3: lõi tiền. Hai route checkout với CheckoutService, CartService,
  // StockService, VoucherService và saga thật; job reservation-expiry bị bỏ
  // (ID-043). POST /payments và ba route IPN với PaymentService, OrderService, idempotency, ba
  // cổng, breaker và axios thật trên cấu hình THỬ dưới đây (Go: datCongThu). MoMo
  // gọi cổng giả PROBE_MOMO_ENDPOINT. Hàng đợi BullMQ của MOCK là mảng: job chạy
  // bằng MockConfirmJobProcessor thật khi choAudit() (Go: ChoPha2
  // drain-mock-payment); choAudit cũng chờ saga chạy nền. bang gồm mọi bảng mà
  // cả lát đụng tới, để thấy route đọc không ghi gì.
  tien: () => {
    const [AuditService, ProbeAuditService] = auditProbe();
    const { EventBus } = req('@nestjs/cqrs');
    const { HttpService } = req('@nestjs/axios');
    const { PAYMENT_PROVIDER } = dist('modules/payment/providers/payment-provider.token.js');
    const { PaymentService } = dist('modules/payment/payment.service.js');
    const { PaymentConfig } = dist('modules/payment/payment.config.js');
    const { CircuitBreakerService } = dist('resilience/circuit-breaker.service.js');
    const { resilienceConfig } = dist('resilience/resilience.config.js');
    const cong = (f) => dist('modules/payment/providers/' + f);
    const ENV = {
      PAYMENT_TIMEOUT_MINUTES: 15,
      VNPAY_TMN_CODE: 'THU4B3', VNPAY_HASH_SECRET: 'bi-mat-thu-vnpay-4b3', VNPAY_BASE_URL: 'https://vnpay.thu/pay', VNPAY_LOCALE: 'vn', VNPAY_IPN_URL: 'https://api.thu/ipn?a=1',
      MOMO_PARTNER_CODE: 'MOMOTHU', MOMO_ACCESS_KEY: 'khoa-truy-cap-thu', MOMO_SECRET_KEY: 'bi-mat-thu-momo-4b3', MOMO_ENDPOINT: process.env.PROBE_MOMO_ENDPOINT ?? 'http://127.0.0.1:9/tao',
      VNPAY_API_URL: (process.env.PROBE_HOAN_ENDPOINT ?? 'http://127.0.0.1:9') + '/vnpay/hoan', VNPAY_API_TIMEOUT_MS: 30000,
      MOMO_REFUND_ENDPOINT: (process.env.PROBE_HOAN_ENDPOINT ?? 'http://127.0.0.1:9') + '/momo/hoan',
      MOMO_IPN_URL: 'https://api.thu/momo?a=1&b=2', MOMO_REDIRECT_URL: 'https://fe.thu/trả về',
      FRONTEND_URL: 'http://localhost:3000', MOCK_HASH_SECRET: 'bi-mat-thu-mock-4b3', MOCK_PAYMENT_DELAY_MS: 0, MOCK_PAYMENT_FAIL_RATE: 0,
    };
    const cs = { get: (k) => ENV[k], getOrThrow(k) { if (ENV[k] === undefined) throw new TypeError(`Configuration key "${k}" does not exist`); return ENV[k]; } };
    // Saga của @nestjs/cqrs: EventBus giả đẩy event vào orderPlaced$ thật; prisma
    // chỉ có sau khi bảng module dựng xong nên đọc lười.
    const { Subject } = req('rxjs');
    const { OrderPlacedEvent } = dist('modules/order/events/order-placed.event.js');
    const { getQueueToken } = req('@nestjs/bullmq');
    const { RESERVATION_EXPIRY_QUEUE } = dist('modules/jobs/jobs.constants.js');
    const sagaDangChay = [];
    const suKien = new Subject();
    const saga = new (dist('modules/saga/order-saga.orchestrator.js').OrderSagaOrchestrator)(
      new (dist('modules/saga/saga-state.repository.js').SagaStateRepository)({ get sagaState() { return prisma.sagaState; } }));
    const moSaga = saga.handleOrderPlaced.bind(saga);
    saga.handleOrderPlaced = (e) => { const p = moSaga(e); sagaDangChay.push(p); return p; };
    saga.orderPlaced$(suKien).subscribe();
    const hangDoi = new Map(); // jobId → data; trùng jobId thì bỏ như BullMQ
    const cb = new CircuitBreakerService(resilienceConfig(), { cbCalls: khongLam, cbStateTransitions: khongLam, cbState: khongLam });
    const cauHinhMock = new (cong('mock/mock.config.js').MockConfig)(cs);
    const http = new HttpService();
    const cacCong = [
      new (cong('vnpay/vnpay.provider.js').VNPayProvider)(new (cong('vnpay/vnpay.config.js').VNPayConfig)(cs), http, cb),
      new (cong('momo/momo.provider.js').MoMoProvider)(new (cong('momo/momo.config.js').MoMoConfig)(cs), new (cong('momo/momo.signer.js').MoMoSigner)(), http, cb),
      new (cong('mock/mock.provider.js').MockProvider)(cauHinhMock, { add: async (_ten, data, { jobId }) => { if (!hangDoi.has(jobId)) hangDoi.set(jobId, data); } }),
    ];
    return {
      controllers: [dist('modules/checkout/checkout.controller.js').CheckoutController,
        dist('modules/payment/payment.controller.js').PaymentController,
        dist('modules/payment/webhooks/vnpay-webhook.controller.js').VNPayWebhookController,
        dist('modules/payment/webhooks/momo-webhook.controller.js').MoMoWebhookController,
        dist('modules/payment/webhooks/mock-webhook.controller.js').MockWebhookController,
        dist('modules/order/order.controller.js').OrderController], // cho cmd/api/don_xuyen_test.go
      providers: [dist('modules/voucher/voucher.service.js').VoucherService,
        dist('modules/voucher/voucher.repository.js').VoucherRepository,
        dist('modules/voucher/discount-calculator.js').DiscountCalculator,
        PaymentService,
        dist('modules/payment/payment.repository.js').PaymentRepository,
        dist('modules/payment/providers/payment-provider.registry.js').PaymentProviderRegistry,
        { provide: PAYMENT_PROVIDER, useValue: cacCong },
        { provide: PaymentConfig, useValue: new PaymentConfig(cs) },
        dist('modules/idempotency/idempotency.service.js').IdempotencyService,
        dist('modules/idempotency/idempotency.interceptor.js').IdempotencyInterceptor,
        dist('modules/order/order.service.js').OrderService,
        dist('modules/order/order.repository.js').OrderRepository,
        dist('modules/order/order-stats.service.js').OrderStatsService,
        dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
        { provide: EventBus, useValue: { publish(e) { if (e instanceof OrderPlacedEvent) suKien.next(e); } } }, // không ai nghe event của payment
        { provide: dist('modules/payment/payment.metrics.js').PaymentMetrics, useValue: { lateSuccess: khongLam, refundUnknownOutcome: khongLam } },
        dist('modules/stock/stock.service.js').StockService,
        dist('modules/cart/cart.service.js').CartService,
        dist('modules/cart/cart-validation.service.js').CartValidationService,
        dist('modules/checkout/checkout.service.js').CheckoutService,
        { provide: getQueueToken(RESERVATION_EXPIRY_QUEUE), useValue: { add: async () => {} } },
        { provide: AuditService, useClass: ProbeAuditService }],
      choNen: async (app) => {
        while (sagaDangChay.length) await sagaDangChay.shift().catch(() => {}); // orchestrator chỉ log
        const { MockConfirmJobProcessor } = cong('mock/mock-confirm.processor.js');
        for (const data of hangDoi.values()) await new MockConfirmJobProcessor(app.get(PaymentService), cauHinhMock).process({ data });
        hangDoi.clear();
      },
      datLai: async () => {
        hangDoi.clear();
        for (const b of cb.breakers.values()) b.shutdown();
        cb.breakers.clear();
      },
      seed: 'trading-ks4b3.sql',
      bang: ['trading.carts', 'trading.cart_items', 'trading.orders', 'trading.order_items', 'trading.order_status_histories',
        'trading.payments', 'trading.payment_transactions', 'trading.refund_requests', 'trading.saga_states', 'catalog.inventories',
        'catalog.inventory_ledger', 'marketing.coupons', 'marketing.voucher_wallets', 'marketing.payment_discounts',
        'platform.outbox_events', 'platform.idempotency_keys', 'platform.audit_logs']
        .map((ten) => ({ ten, sapTheo: ten === 'platform.idempotency_keys' ? ['user_id', 'endpoint', 'key'] : ['id'] })),
    };
  },
  // SP4b lát 4: bốn thao tác đơn (và route đọc của OrderController cho chuỗi) với
  // OrderService, idempotency, outbox và audit thật. EventBus rỗng: không ai nghe
  // OrderTransitionedEvent. StockService chỉ cron tự hoàn tất chạm tới.
  don: () => {
    const [AuditService, ProbeAuditService] = auditProbe();
    const { EventBus } = req('@nestjs/cqrs');
    return {
      controllers: [dist('modules/order/order.controller.js').OrderController],
      providers: [dist('modules/order/order.service.js').OrderService,
        dist('modules/order/order-stats.service.js').OrderStatsService,
        dist('modules/order/order.repository.js').OrderRepository,
        dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
        dist('modules/idempotency/idempotency.service.js').IdempotencyService,
        dist('modules/idempotency/idempotency.interceptor.js').IdempotencyInterceptor,
        { provide: EventBus, useValue: { publish() {} } },
        { provide: dist('modules/stock/stock.service.js').StockService, useValue: camCham('StockService') },
        { provide: AuditService, useClass: ProbeAuditService }],
      seed: 'trading-ks4b4.sql',
      bang: ['trading.orders', 'trading.order_items', 'trading.order_status_histories', 'trading.payments', 'trading.payment_transactions',
        'trading.refund_requests', 'catalog.inventories', 'catalog.inventory_ledger', 'platform.outbox_events', 'platform.idempotency_keys', 'platform.audit_logs']
        .map((ten) => ({ ten, sapTheo: ten === 'platform.idempotency_keys' ? ['user_id', 'endpoint', 'key'] : ['id'] })),
    };
  },
  // SP4b lát 5: sáu route hoàn tiền (và route đọc của ba controller) trên đúng dàn
  // của mục tien; hai API hoàn là cổng giả PROBE_HOAN_ENDPOINT.
  hoan: () => {
    const m = MODULE.tien();
    return { ...m,
      controllers: [...m.controllers, dist('modules/payment/admin/refund.controller.js').RefundController,
        dist('modules/refund/refund.controller.js').RefundController,
        dist('modules/refund/refund-admin.controller.js').RefundAdminController],
      providers: [...m.providers, dist('modules/refund/refund.service.js').RefundService],
      seed: 'trading-ks4b5.sql' };
  },
  // SP5 lát 1: ba route đọc của flash sale. FlashSaleCampaignController và
  // ProductController thật; thứ chỉ route quản trị chạm tới là camCham, để lát 3–4
  // thay từng cái bằng đồ thật.
  'flash-doc': () => {
    const f = (x) => dist('modules/flash-sale/' + x);
    const { getQueueToken } = req('@nestjs/bullmq');
    const cam = (lop) => ({ provide: lop, useValue: camCham(lop.name) });
    return {
      controllers: [f('campaign/flash-sale-campaign.controller.js').FlashSaleCampaignController,
        dist('modules/product/product.controller.js').ProductController],
      providers: [f('campaign/flash-sale-campaign.service.js').FlashSaleCampaignService,
        f('campaign/flash-sale-campaign.repository.js').FlashSaleCampaignRepository,
        cam(f('order/flash-sale-inventory-sync.service.js').FlashSaleInventorySyncService),
        cam(dist('core/audit/audit.service.js').AuditService),
        { provide: getQueueToken(f('flash-sale.constants.js').FLASH_SALE_QUEUE), useValue: camCham('flashSaleQueue') },
        dist('modules/product/product.service.js').ProductService,
        dist('modules/product/product.repository.js').ProductRepository,
        dist('modules/shop/shop.repository.js').ShopRepository,
        dist('modules/category/category.service.js').CategoryService,
        dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
        dist('modules/product-view/product-view.repository.js').ProductViewRepository,
        dist('modules/authz/strategies/ownership/product-ownership.strategy.js').ProductOwnershipStrategy],
      seed: 'flash-doc.sql',
      bang: ['marketing.flash_sale_campaigns', 'marketing.flash_sale_items'].map((ten) => ({ ten, sapTheo: ['id'] })),
    };
  },
  // SP5 lát 3: sáu route quản trị chiến dịch với FlashSaleInventorySyncService, outbox và
  // audit thật. Hàng đợi BullMQ là đồ giả rỗng (Go không có job, ID-047): ba delay của
  // nó nằm nguyên trong new_value của dòng audit scheduled nên vẫn được so.
  'flash-quantri': () => {
    const f = (x) => dist('modules/flash-sale/' + x);
    const { getQueueToken } = req('@nestjs/bullmq');
    const [AuditService, ProbeAuditService] = auditProbe();
    return {
      controllers: [f('campaign/flash-sale-campaign.controller.js').FlashSaleCampaignController],
      providers: [f('campaign/flash-sale-campaign.service.js').FlashSaleCampaignService,
        f('campaign/flash-sale-campaign.repository.js').FlashSaleCampaignRepository,
        f('order/flash-sale-inventory-sync.service.js').FlashSaleInventorySyncService,
        { provide: f('helpers/flash-sale-lua-loader.js').FlashSaleLuaLoader, useValue: camCham('FlashSaleLuaLoader') },
        dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
        // BullMQ thật đưa delay vào script Lua: NaN (giờ từ năm 10000) thì Redis từ chối.
        { provide: getQueueToken(f('flash-sale.constants.js').FLASH_SALE_QUEUE), useValue: {
          add: async (_ten, _data, { delay }) => { if (!Number.isFinite(delay)) throw new Error('Cannot serialise number: must not be NaN or Inf'); },
          getJob: async () => undefined } },
        { provide: AuditService, useClass: ProbeAuditService }],
      seed: 'flash-quantri.sql',
      bang: ['marketing.flash_sale_campaigns', 'marketing.flash_sale_items', 'catalog.inventories', 'platform.outbox_events', 'platform.audit_logs']
        .map((ten) => ({ ten, sapTheo: ['id'] })),
    };
  },
  // SP5 lát 4: ba route người mua với service, hai script Lua, idempotency và outbox thật.
  // Công tắc đánh giá bằng evaluateFlag thật trên dòng đọc từ DB. Gateway là class thật, chỉ
  // server của nó là bộ ghi: mỗi emit thành một phần tử [phòng, sự kiện, thân] của danh sách
  // kich:pub trong Redis DB 15, được so cùng các khoá khác.
  'flash-mua': () => {
    const f = (x) => dist('modules/flash-sale/' + x);
    const { evaluateFlag } = dist('core/feature-flags/feature-flags.evaluator.js');
    const { FlashSaleGateway } = f('realtime/flash-sale.gateway.js');
    const gateway = Object.assign(Object.create(FlashSaleGateway.prototype), {
      logger: { debug() {}, log() {}, warn() {}, error() {} },
      server: { to: (phong) => ({ emit: (ten, than) => { redisApp.rpush('kich:pub', JSON.stringify([phong, ten, than])); } }) },
    });
    return {
      coCo: true,
      controllers: [f('queue/flash-sale-queue.controller.js').FlashSaleQueueController, f('order/flash-sale-order.controller.js').FlashSaleOrderController],
      providers: [f('queue/flash-sale-queue.service.js').FlashSaleQueueService,
        f('order/flash-sale-order.service.js').FlashSaleOrderService,
        f('order/flash-sale-inventory-sync.service.js').FlashSaleInventorySyncService,
        f('helpers/flash-sale-lua-loader.js').FlashSaleLuaLoader,
        dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
        dist('modules/idempotency/idempotency.service.js').IdempotencyService,
        dist('modules/idempotency/idempotency.interceptor.js').IdempotencyInterceptor,
        { provide: FlashSaleGateway, useValue: gateway },
        { provide: FeatureFlagsService, useValue: { isEnabled: async (name, ctx) => evaluateFlag(await prisma.featureFlag.findUnique({ where: { name } }), ctx) } }],
      seed: 'flash-mua.sql',
      bang: ['trading.orders', 'trading.order_items', 'trading.order_status_histories', 'marketing.flash_sale_items', 'catalog.inventories',
        'platform.outbox_events', 'platform.idempotency_keys', 'platform.audit_logs']
        .map((ten) => ({ ten, sapTheo: ten === 'platform.idempotency_keys' ? ['user_id', 'endpoint', 'key'] : ['id'] })),
    };
  },
  // SP6 lát 1: hai route dựng lại catalog.product_view. Seed product-view.sql có sẵn một sản
  // phẩm dựng lại là hỏng (slug trùng view mồ côi), một sản phẩm đã xoá mềm và một thiếu view.
  'pv-quantri': () => ({
    controllers: [dist('modules/product-view/controllers/product-view-admin.controller.js').ProductViewAdminController],
    providers: [dist('modules/product-view/product-view.service.js').ProductViewService],
    seed: 'product-view.sql',
    bang: [{ ten: 'catalog.product_view', sapTheo: ['id'] }, { ten: 'platform.outbox_events', sapTheo: ['id'] }],
  }),
  // SP6 lát 2: sáu route thông báo. Gateway là class thật, server là bộ ghi như flash-mua.
  'thong-bao': () => {
    const f = (x) => dist('modules/notification/' + x);
    const { NotificationGateway } = f('realtime/notification.gateway.js');
    const gateway = Object.assign(Object.create(NotificationGateway.prototype), {
      logger: { debug() {}, log() {}, warn() {}, error() {} },
      server: { to: (phong) => ({ emit: (ten, than) => { redisApp.rpush('kich:pub', JSON.stringify([phong, ten, than])); } }) },
    });
    return {
      controllers: [f('controllers/notification.controller.js').NotificationController,
        f('controllers/notification-preference.controller.js').NotificationPreferenceController],
      providers: [f('services/notification.service.js').NotificationService,
        f('services/notification-preference.service.js').NotificationPreferenceService,
        f('dispatchers/socket.dispatcher.js').SocketDispatcher,
        { provide: NotificationGateway, useValue: gateway }],
      seed: 'thong-bao.sql',
      bang: [{ ten: 'platform.notifications', sapTheo: ['id'] },
        { ten: 'platform.notification_preferences', sapTheo: ['user_id', 'type', 'channel'] }],
    };
  },
  // Lát 3g: năm controller review (route ghi + GET danh sách) với
  // IdempotencyInterceptor thật (@UseIdempotency), OutboxWriterService thật và
  // MinioService THẬT trỏ MinIO giả (confirmUpload). review.service.ts đọc
  // MINIO_* thô lúc import (NB-104) để kiểm host URL media: đặt trước require,
  // host "minio.test:9000" độc lập với MinIO giả (seed review-ks3g.sql).
  review: () => {
    process.env.MINIO_ENDPOINT = 'minio.test';
    process.env.MINIO_PORT = '9000';
    process.env.MINIO_BUCKET = 'flashsale';
    const c = (f) => dist('modules/review/controllers/' + f);
    const s = (f) => dist('modules/review/services/' + f);
    return {
      controllers: [c('review.controller.js').ReviewController, c('review.controller.js').ProductReviewListController,
        c('review-admin.controller.js').ReviewAdminController, c('review-vote.controller.js').ReviewVoteController,
        c('review-seller.controller.js').ReviewSellerController],
      providers: [s('review.service.js').ReviewService, s('review-report.service.js').ReviewReportService,
        s('review-admin.service.js').ReviewAdminService, s('review-vote.service.js').ReviewVoteService,
        s('profanity.service.js').ProfanityService,
        dist('modules/review/dispatchers/review-event.dispatcher.js').ReviewEventDispatcher,
        dist('modules/outbox/outbox-writer.service.js').OutboxWriterService,
        dist('core/storage/minio.service.js').MinioService,
        dist('modules/idempotency/idempotency.service.js').IdempotencyService,
        dist('modules/idempotency/idempotency.interceptor.js').IdempotencyInterceptor],
      seed: 'review-ks3g.sql',
      bang: [
        { ten: 'catalog.product_reviews', sapTheo: ['id'] },
        { ten: 'catalog.review_reports', sapTheo: ['id'] },
        { ten: 'catalog.review_votes', sapTheo: ['id'] },
        { ten: 'platform.outbox_events', sapTheo: ['id'] },
        { ten: 'platform.idempotency_keys', sapTheo: ['user_id', 'endpoint', 'key'] },
        { ten: 'platform.file_objects', sapTheo: ['id'] },
        { ten: 'platform.file_references', sapTheo: ['id'] },
        { ten: 'zz_s3.objects', sapTheo: ['key'] },
      ],
    };
  },
  // Lát 3d.1: ProductImageController (GET public + 3 route ghi). Không MinIO,
  // không audit, không outbox.
  'product-image': () => ({
    controllers: [dist('modules/product-image/product-image.controller.js').ProductImageController],
    providers: [dist('modules/product-image/product-image.service.js').ProductImageService],
    seed: 'product-image-ks3d.sql',
    bang: [
      { ten: 'catalog.product_images', sapTheo: ['id'] },
      { ten: 'catalog.products', sapTheo: ['id'] },
    ],
  }),
  // Nest 475ac71 (commit ab2a4b5): CategoryService cần OutboxWriterService;
  // move sửa product_view.category_path của cây con và ghi outbox.
  category: () => ({
    controllers: [dist('modules/category/category.controller.js').CategoryController],
    providers: [dist('modules/category/category.service.js').CategoryService,
      dist('modules/outbox/outbox-writer.service.js').OutboxWriterService],
    seed: 'category-ks3.sql',
    bang: [
      { ten: 'catalog.categories', sapTheo: ['id'] },
      { ten: 'catalog.category_closures', sapTheo: ['ancestor_id', 'descendant_id'] },
      { ten: 'catalog.product_view', sapTheo: ['id'] },
      { ten: 'platform.outbox_events', sapTheo: ['id'] },
    ],
  }),
};
Object.assign(MODULE, moduleWorker({ req, dist, khongLam }));
if (!MODULE[TEN_MODULE]) sai(`module lạ ${TEN_MODULE}; có: ${Object.keys(MODULE).join(', ')}`);
const MOD = MODULE[TEN_MODULE]();
// Module worker: không controller; AmqpConnection và client ES là bộ ghi lệnh.
const LA_WORKER = TEN_MODULE.startsWith('worker-');
const boGhi = LA_WORKER ? taoBoGhi({ req, dist }) : null;
if (LA_WORKER) {
  if (!['--chup', '--phuc-vu'].includes(CHE_DO[0])) sai(`module ${TEN_MODULE} chỉ chạy --chup hoặc --phuc-vu`);
  MOD.controllers = [];
  MOD.providers = [...MOD.providers, ...boGhi.providers];
}

// ---------------------------------------------------------------------------
// Database thử

async function voiClient(url, f) {
  const c = new pg.Client({ connectionString: url });
  await c.connect();
  try {
    return await f(c);
  } finally {
    await c.end();
  }
}

let dbUrl = process.env.PROBE_DATABASE_URL;
let dropDB = null;
async function chuanBiDB() {
  if (dbUrl) return;
  const goc = process.env.DIRECT_URL;
  if (!goc) sai('thiếu PROBE_DATABASE_URL hoặc DIRECT_URL');
  const ten = 'schema_selftest_' + crypto.randomBytes(6).toString('hex');
  await voiClient(goc, (c) => c.query(`CREATE DATABASE ${ten} TEMPLATE template0`));
  const u = new URL(goc);
  u.pathname = '/' + ten;
  dbUrl = u.toString();
  dropDB = () => voiClient(goc, (c) => c.query(`DROP DATABASE IF EXISTS ${ten} WITH (FORCE)`));
  await voiClient(dbUrl, async (c) => {
    await c.query('SET check_function_bodies = off');
    await c.query(fs.readFileSync(path.join(REPO_GO, 'db', 'schema.sql'), 'utf8'));
    await c.query(SQL_ID_TAT_DINH);
    for (const s of ['rbac.sql', 'auth-seed.sql', MOD.seed]) await c.query(fs.readFileSync(path.join(DIR_SEED, s), 'utf8'));
  });
}

let poolDB = null;
async function kiemDBThu() {
  const t = (await poolDB.query('SELECT current_database() AS t')).rows[0].t;
  if (!MAU_TEN_DB.test(t)) throw new Error(`database "${t}" không phải database thử`);
}

// Dump: mọi cột ::text, sắp theo khoá — cùng dạng với replaydiff.DumpBang.
const cotCache = new Map();
async function cotCua(bang) {
  if (cotCache.has(bang)) return cotCache.get(bang);
  const [sc, tb] = bang.split('.');
  const r = await poolDB.query(
    `SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 ORDER BY ordinal_position`,
    [sc, tb],
  );
  const v = r.rows.map((x) => ({ ten: x.column_name, thoiGian: x.data_type.startsWith('timestamp') }));
  cotCache.set(bang, v);
  return v;
}
const qi = (s) => '"' + s.replace(/"/g, '""') + '"';
async function dump() {
  const ra = {};
  for (const b of MOD.bang) {
    const cot = await cotCua(b.ten);
    const [sc, tb] = b.ten.split('.');
    const r = await poolDB.query(
      `SELECT ${cot.map((c) => `${qi(c.ten)}::text AS ${qi(c.ten)}`).join(', ')} FROM ${qi(sc)}.${qi(tb)} ORDER BY ${b.sapTheo.map(qi).join(', ')}`,
    );
    ra[b.ten] = r.rows;
  }
  return ra;
}

// vanBanTimestamp: ms ⇒ văn bản timestamp::text của PG (UTC; phần lẻ bỏ số 0
// cuối, bỏ hẳn khi bằng 0).
function vanBanTimestamp(ms) {
  const iso = new DateThat(ms).toISOString();
  const le = iso.slice(19, 23).replace(/0+$/, '').replace(/^\.$/, '');
  return iso.slice(0, 10) + ' ' + iso.slice(11, 19) + le;
}

// "<now-server>" cho giá trị thời gian mới, không phải đồng hồ ảo, nằm trong
// cửa sổ giờ thật [t0 − 1 s, t1 + 1 s]; ngoài cửa sổ giữ nguyên (sẽ lệch).
async function thayNowServer(truoc, sau, t0, t1) {
  const cu = new Set();
  for (const b of MOD.bang) for (const r of truoc[b.ten]) for (const v of Object.values(r)) cu.add(v);
  const aoText = vanBanTimestamp(msAo);
  for (const b of MOD.bang) {
    const cot = await cotCua(b.ten);
    for (const r of sau[b.ten]) {
      for (const c of cot) {
        const v = r[c.ten];
        if (!c.thoiGian || v === null || v === aoText || cu.has(v)) continue;
        const ms = DateThat.parse(v.replace(' ', 'T') + 'Z');
        if (ms >= t0 - 1000 && ms <= t1 + 1000) r[c.ten] = '<now-server>';
      }
    }
  }
  return sau;
}

// ---------------------------------------------------------------------------
// Redis DB 15 và phiên

const redisApp = new Redis({
  host: process.env.REDIS_HOST,
  port: Number(process.env.REDIS_PORT || 6379),
  password: process.env.REDIS_PASSWORD || undefined,
  db: 15,
  lazyConnect: true,
});
const redisNghe = TEN_MODULE === 'feature-flags' ? redisApp.duplicate() : null;
let pub = [];
let cacheFlag;
async function layPub() {
  // PONG trên cùng socket đến sau mọi message đã được Redis chuyển tới nó.
  if (redisNghe) await redisNghe.ping();
  const ra = pub;
  pub = [];
  return ra;
}

async function xoa() {
  await choAudit();
  await layPub();
  await kiemDBThu();
  const info = String(await redisApp.call('CLIENT', 'INFO'));
  if (!/(^| )db=15( |$)/.test(info.trim())) throw new Error('kết nối Redis không ở DB 15');
  await redisApp.flushdb();
  await poolDB.query(fs.readFileSync(path.join(DIR_SEED, MOD.seed), 'utf8'));
  await poolDB.query('ALTER SEQUENCE public.thu_uuid_seq RESTART');
  demUUID = 0;
  demUUIDCong = 0;
  demNhom = 0;
  demSoDon = 0;
  demRng = 0;
  for (const [role, uid] of Object.entries(UID)) {
    await redisApp.set(`session:off-${role.toLowerCase()}`, JSON.stringify({ userId: uid, role }), 'EX', 86400);
  }
  // Phiên thêm của module (<seed>.redis.json, ghi đè phiên mặc định): phía Go
  // đọc cùng file (replaydiff.DatPhienThem).
  const fileRedis = path.join(DIR_SEED, MOD.seed.replace(/\.sql$/, '.redis.json'));
  if (fs.existsSync(fileRedis)) {
    for (const [k, v] of Object.entries(JSON.parse(fs.readFileSync(fileRedis, 'utf8')))) {
      if (k.startsWith('_')) continue;
      // Mảng [member, score] là ZSET không hạn (phòng chờ của flash sale).
      if (Array.isArray(v)) await redisApp.zadd(k, ...v.flatMap(([m, d]) => [d, m]));
      else await redisApp.set(k, v, 'EX', 86400);
    }
  }
  if (cacheFlag) await cacheFlag.warmL1();
  // Trạng thái trong tiến trình của mục worker (p-offline-worker.mjs, datLai).
  if (MOD.datLai && appDangChay) await MOD.datLai(appDangChay);
}

function token(role, sub, sid) {
  const iat = Math.floor(msAo / 1000);
  const p = { sub: sub ?? UID[role], role, sid: sid ?? `off-${role.toLowerCase()}`, tokenType: 'access', iat, exp: iat + 900 };
  const h = Buffer.from(JSON.stringify({ alg: 'HS256', typ: 'JWT' })).toString('base64url') + '.' + Buffer.from(JSON.stringify(p)).toString('base64url');
  return h + '.' + crypto.createHmac('sha256', SECRET).update(h).digest('base64url');
}

// ---------------------------------------------------------------------------
// App

const winstonGia = Object.fromEntries(['error', 'warn', 'info', 'debug', 'verbose', 'log'].map((lv) => [lv, () => {}]));

let prisma;
let appDangChay = null; // app của dungApp, cho MOD.datLai trong xoa()
async function dungApp(cong) {
  class ProbeOfflineModule {
    configure(c) {
      c.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*');
    }
  }
  const authz = new AuthzService(prisma, { getClient: () => redisApp });
  Module({
    imports: [JwtModule.register({ secret: SECRET, signOptions: {} })],
    controllers: MOD.controllers,
    providers: [
      ...MOD.providers,
      CsrfService,
      { provide: AuthzService, useValue: { getPermissionsForRole: (r) => authz.getPermissionsForRole(r), enforcePermission: (r, p) => authz.enforcePermission(r, p) } },
      { provide: PrismaService, useValue: prisma },
      { provide: RedisService, useValue: { getClient: () => redisApp } },
      { provide: ConfigService, useValue: {
        get: (k) => ({ 'redis.host': process.env.REDIS_HOST ?? '127.0.0.1', 'redis.port': Number(process.env.REDIS_PORT || 6379), 'redis.password': process.env.REDIS_PASSWORD || undefined,
          // MINIO_* đã qua Joi (app.module): cổng là số, SSL là boolean.
          ...(process.env.PROBE_MINIO_ENDPOINT ? {
            MINIO_ENDPOINT: process.env.PROBE_MINIO_ENDPOINT, MINIO_PORT: Number(process.env.PROBE_MINIO_PORT),
            MINIO_USE_SSL: false, MINIO_ACCESS_KEY: process.env.PROBE_MINIO_ACCESS_KEY,
            MINIO_SECRET_KEY: process.env.PROBE_MINIO_SECRET_KEY, MINIO_BUCKET: process.env.PROBE_MINIO_BUCKET,
          } : {}) })[k],
        getOrThrow(k) { const v = this.get(k); if (v === undefined) throw new Error(`probe: ConfigService giả không có ${k}`); return v; },
      } },
      { provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia },
      TokenBucketRedisStore,
      { provide: ThrottlerMetrics, useValue: { decisions: khongLam, redisFailures: khongLam, redisLatency: khongLam } },
      { provide: throttlerConfig.KEY, useValue: throttlerConfig() },
      ...(TEN_MODULE === 'feature-flags' || MOD.coCo ? [] : [{ provide: FeatureFlagsService, useValue: { isEnabled: async () => { throw new Error('probe: route không có @FeatureFlag'); } } }]),
      DrainTracker,
      LifecycleMetrics,
      { provide: APP_FILTER, useClass: HttpExceptionFilter },
      { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
      { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
      { provide: APP_GUARD, useClass: JwtAuthGuard },
      { provide: APP_GUARD, useClass: RateLimitGuard },
      { provide: APP_GUARD, useClass: TokenBucketGuard },
      { provide: APP_GUARD, useClass: FeatureFlagGuard },
      { provide: APP_GUARD, useClass: CsrfGuard },
    ],
  })(ProbeOfflineModule);
  const app = await NestFactory.create(ProbeOfflineModule, { logger: process.env.PROBE_NEST_LOG ? undefined : false, abortOnError: false });
  app.enableCors({ origin: 'http://localhost:3000', credentials: true });
  app.setGlobalPrefix('api/v1');
  app.set('trust proxy', 1);
  app.use(apiHelmet);
  app.use(cookieParser());
  app.useGlobalPipes(new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true }));
  // PROBE_NGHE: máy không có IPv6 (sandbox) không nghe được '::ffff:127.0.0.1'.
  await app.listen(cong, process.env.PROBE_NGHE || '::ffff:127.0.0.1');
  if (MOD.cache) cacheFlag = app.get(MOD.cache);
  appDangChay = app;
  return app;
}

function goi(port, method, duong, headers, than) {
  return new Promise((resolve, reject) => {
    const r = http.request({ host: '127.0.0.1', port, method, path: duong, headers, agent: false }, (res) => {
      const m = [];
      res.on('data', (c) => m.push(c));
      res.on('end', () => {
        const hs = [];
        for (let i = 0; i < res.rawHeaders.length; i += 2) hs.push([res.rawHeaders[i], res.rawHeaders[i + 1]]);
        resolve({ status: res.statusCode, headers: hs, raw: Buffer.concat(m) });
      });
    });
    r.on('error', reject);
    if (than) r.write(than);
    r.end();
  });
}

function headersCua(muc, i) {
  const h = { 'x-forwarded-for': muc.xff ?? `10.140.0.${(i % 250) + 1}`, 'x-correlation-id': uuidThat() };
  if (TEN_MODULE === 'category') {
    // Nest 475ac71: thân lỗi mang correlationId ⇒ id cố định cho golden.
    h['x-correlation-id'] = 'ks3a-offline';
    h['user-agent'] = 'ks3a-probe';
  } else if (TEN_MODULE === 'feature-flags') {
    h['x-correlation-id'] = 'ks3b-offline';
    h['user-agent'] = 'ks3b-probe';
  } else if (TEN_MODULE === 'shop') {
    h['x-correlation-id'] = 'ks3c-offline';
    h['user-agent'] = 'ks3c-probe';
  } else if (TEN_MODULE === 'product-image') {
    h['x-correlation-id'] = 'ks3d1-offline';
    h['user-agent'] = 'ks3d1-probe';
  } else if (TEN_MODULE === 'upload') {
    h['x-correlation-id'] = 'ks3d2-offline';
    h['user-agent'] = 'ks3d2-probe';
  } else if (TEN_MODULE === 'product') {
    h['x-correlation-id'] = 'ks3e-offline';
    h['user-agent'] = 'ks3e-probe';
  } else if (TEN_MODULE === 'voucher') {
    h['x-correlation-id'] = 'ks3f-offline';
    h['user-agent'] = 'ks3f-probe';
  } else if (TEN_MODULE === 'review') {
    h['x-correlation-id'] = 'ks3g-offline';
    h['user-agent'] = 'ks3g-probe';
  } else if (TEN_MODULE === 'cart') {
    h['x-correlation-id'] = 'ks4b1-offline';
    h['user-agent'] = 'ks4b1-probe';
  } else if (TEN_MODULE === 'trading') {
    h['x-correlation-id'] = 'ks4b2-offline';
    h['user-agent'] = 'ks4b2-probe';
  } else if (TEN_MODULE === 'tien') {
    h['x-correlation-id'] = 'ks4b3-offline';
    h['user-agent'] = 'ks4b3-probe';
  } else if (TEN_MODULE === 'don') {
    h['x-correlation-id'] = 'ks4b4-offline';
    h['user-agent'] = 'ks4b4-probe';
  } else if (TEN_MODULE === 'hoan') {
    h['x-correlation-id'] = 'ks4b5-offline';
    h['user-agent'] = 'ks4b5-probe';
  } else if (TEN_MODULE === 'flash-doc') {
    h['x-correlation-id'] = 'ks5l1-offline';
    h['user-agent'] = 'ks5l1-probe';
  } else if (TEN_MODULE === 'flash-quantri') {
    h['x-correlation-id'] = 'ks5l3-offline';
    h['user-agent'] = 'ks5l3-probe';
  } else if (TEN_MODULE === 'flash-mua') {
    h['x-correlation-id'] = 'ks5l4-offline';
    h['user-agent'] = 'ks5l4-probe';
  } else if (TEN_MODULE === 'pv-quantri' || TEN_MODULE === 'search-quantri') {
    h['x-correlation-id'] = 'ks6l1-offline';
    h['user-agent'] = 'ks6l1-probe';
  } else if (TEN_MODULE === 'thong-bao') {
    h['x-correlation-id'] = 'ks6l2-offline';
    h['user-agent'] = 'ks6l2-probe';
  }
  if (muc.idemKey != null) h['idempotency-key'] = muc.idemKey;
  if (muc.auth) {
    h.authorization = 'Bearer ' + token(muc.auth, muc.sub, muc.sid);
    if (muc.csrf === 'co' || muc.csrf === 'lech') {
      h.cookie = `XSRF-TOKEN=${CSRF}`;
      h['x-xsrf-token'] = muc.csrf === 'lech' ? CSRF_LECH : CSRF;
    }
  }
  if (muc.authorization != null) h.authorization = muc.authorization;
  return h;
}
function thanCua(muc) {
  if (muc.bodyB64 != null) return Buffer.from(muc.bodyB64, 'base64');
  if (muc.body != null) return Buffer.from(muc.body, 'utf8');
  return null;
}

async function chayMuc(port, muc, i = 0) {
  if (typeof muc.msDongHo === 'number') msAo = muc.msDongHo;
  const h = headersCua(muc, i);
  const than = thanCua(muc);
  if (than) {
    if (muc.contentType) h['content-type'] = muc.contentType;
    h['content-length'] = than.length;
  }
  return goi(port, muc.method, muc.path, h, than);
}

async function chupMot(port, muc) {
  await xoa();
  const truoc = await dump();
  const t0 = DateThat.now();
  const r = await chayMuc(port, muc);
  await choAudit();
  const t1 = DateThat.now();
  const sau = await thayNowServer(truoc, await dump(), t0, t1);
  return {
    status: r.status,
    headers: r.headers.filter(([k]) => !VOLATILE.has(k.toLowerCase())),
    body: TEN_MODULE === 'feature-flags' ? r.raw.toString('utf8').replace(/("evaluatedAt":)"[^"]*"/g, '$1"<now>"') : r.raw.toString('utf8'),
    dbSau: sau,
    ...(redisNghe ? { pub: await layPub() } : {}),
  };
}

// ---------------------------------------------------------------------------
// Chế độ

async function cheDoKiemGolden(port) {
  const dir = path.join(GOLDEN_DIR, 'offline');
  const files = fs.readdirSync(dir).filter((f) => f.startsWith(`${TEN_MODULE}-off-`) && f.endsWith('.json')).sort();
  if (files.length === 0) throw new Error(`không có golden ${TEN_MODULE}-off-* trong ${dir}`);
  const lech = [];
  for (const f of files) {
    const g = JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'));
    const kq = await chupMot(port, g.muc);
    const muon = { status: g.status, headers: g.headers, body: g.body, dbSau: g.dbSau, ...(redisNghe ? { pub: g.pub ?? [] } : {}) };
    if (JSON.stringify(kq) !== JSON.stringify(muon)) lech.push(f);
  }
  if (lech.length) {
    for (const f of lech) console.error(`LỆCH ${f}`);
    return 1;
  }
  console.log(`KHỚP: app offline cho đúng ${files.length} golden ${TEN_MODULE}-off-*`);
  return 0;
}

async function cheDoGhiGolden(port, file) {
  const dir = path.join(GOLDEN_DIR, 'offline');
  const dong = fs.readFileSync(file, 'utf8').split('\n').filter((x) => x.trim() !== '');
  for (const d of dong) {
    const { id, muc } = JSON.parse(d);
    if (!new RegExp(`^${TEN_MODULE}-off-[a-z0-9-]+$`).test(id)) throw new Error(`id golden lạ: ${id}`);
    const kq = await chupMot(port, muc);
    fs.writeFileSync(path.join(dir, id + '.json'), JSON.stringify({ id, nguon: 'probe:p-offline', muc, ...kq }, null, 2) + '\n');
  }
  console.error(`${TEN}: ghi ${dong.length} golden vào ${dir}`);
  return 0;
}

async function cheDoDua(port, ca) {
  for (let lan = 0; lan < ca.lan; lan++) {
    await xoa();
    const rs = await Promise.all(ca.song.map((m, i) => chayMuc(port, m, i)));
    await choAudit();
    console.log(JSON.stringify({ ten: ca.ten, lan, status: rs.map((r) => r.status), dbSau: await dump(), ...(redisNghe ? { pub: await layPub() } : {}) }));
  }
  return 0;
}

// chupBuocWorker (--chup của module worker): xoá, chạy một bước, dump bảng
// (thayNowServer như chupMot) và Redis DB 15 trừ phiên.
async function chupBuocWorker(app, buoc) {
  await xoa();
  const truoc = await dump();
  const t0 = DateThat.now();
  if (typeof buoc.msDongHo === 'number') msAo = buoc.msDongHo;
  const kq = await chayBuocWorker({ app, MOD, buoc, poolDB, dirSeed: DIR_SEED, boGhi, req, RedisService });
  const t1 = DateThat.now();
  const redis = {};
  for (const k of (await redisApp.keys('*')).sort()) {
    if (k.startsWith('session:')) continue;
    const kieu = await redisApp.type(k);
    redis[k] = { kieu, giaTri: kieu === 'string' ? await redisApp.get(k) : null, pttl: await redisApp.pttl(k) };
  }
  return { ...kq, dbSau: await thayNowServer(truoc, await dump(), t0, t1), redis };
}

function cheDoPhucVu(app, congDK) {
  return new Promise((resolve) => {
    const sv = http.createServer(async (rq, rs) => {
      const m = [];
      for await (const c of rq) m.push(c);
      try {
        if (rq.method === 'POST' && rq.url === '/__dieu-khien/dong-ho') {
          msAo = JSON.parse(Buffer.concat(m).toString('utf8')).ms;
        } else if (rq.method === 'POST' && rq.url === '/__dieu-khien/xoa') {
          await xoa();
        } else if (rq.method === 'POST' && rq.url === '/__dieu-khien/cho-audit') {
          await choAudit();
        } else if (rq.method === 'POST' && rq.url === '/__dieu-khien/worker' && LA_WORKER) {
          const buoc = JSON.parse(Buffer.concat(m).toString('utf8'));
          if (typeof buoc.msDongHo === 'number') msAo = buoc.msDongHo;
          const kq = await chayBuocWorker({ app, MOD, buoc, poolDB, dirSeed: DIR_SEED, boGhi, req, RedisService });
          rs.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(kq));
          return;
        } else if (rq.method === 'POST' && rq.url === '/__dieu-khien/pub') {
          rs.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(await layPub()));
          return;
        } else {
          rs.writeHead(404).end();
          return;
        }
        rs.writeHead(200, { 'content-type': 'application/json' }).end('{}');
      } catch (e) {
        rs.writeHead(500).end(String(e?.message ?? e));
      }
    });
    sv.listen(congDK, '127.0.0.1', () => {
      console.log(JSON.stringify({ sanSang: true, cong: app.getHttpServer().address().port, congDieuKhien: sv.address().port }));
    });
    const dung = () => sv.close(() => resolve(0));
    process.stdin.on('end', dung);
    process.stdin.resume();
    process.on('SIGTERM', dung);
    process.on('SIGINT', dung);
  });
}

async function main() {
  await chuanBiDB();
  const ten = decodeURIComponent(new URL(dbUrl).pathname.slice(1));
  if (!MAU_TEN_DB.test(ten)) sai(`PROBE_DATABASE_URL trỏ database "${ten}" — chỉ nhận schema_selftest_<12 hex>`);
  poolDB = new pg.Pool({ connectionString: dbUrl, max: 3 });
  // NODE_ENV production như p-auth-offline.mjs: tắt log query của Prisma ra stdout
  // (output của probe là JSON). Hạn tx thành maxWait 2 s / timeout 5 s — ca lát 3a
  // không chạm tới.
  prisma = new PrismaService({ getOrThrow: (k) => ({ DATABASE_URL: dbUrl, NODE_ENV: 'production' })[k] });
  let app;
  let ma = 1;
  try {
    await redisApp.connect();
    if (redisNghe) {
      await redisNghe.connect();
      redisNghe.on('message', (_ch, raw) => pub.push(raw));
      await redisNghe.subscribe(process.env.FEATURE_FLAGS_PUBSUB_CHANNEL);
    }
    await kiemDBThu();
    const phucVu = ts.includes('--phuc-vu');
    if (boGhi) await boGhi.es.khoiDong();
    app = await dungApp(phucVu ? Number(lay('--phuc-vu')) : 0);
    const port = app.getHttpServer().address().port;
    if (ts.includes('--chup') && LA_WORKER) {
      const { buoc } = JSON.parse(fs.readFileSync(lay('--chup'), 'utf8'));
      console.log(JSON.stringify(await chupBuocWorker(app, buoc)));
      ma = 0;
    } else if (ts.includes('--chup')) {
      const { muc } = JSON.parse(fs.readFileSync(lay('--chup'), 'utf8'));
      console.log(JSON.stringify(await chupMot(port, muc)));
      ma = 0;
    } else if (ts.includes('--ghi-golden')) {
      ma = await cheDoGhiGolden(port, lay('--ghi-golden'));
    } else if (ts.includes('--kiem-golden')) {
      ma = await cheDoKiemGolden(port);
    } else if (ts.includes('--dua')) {
      ma = await cheDoDua(port, JSON.parse(fs.readFileSync(lay('--dua'), 'utf8')));
    } else {
      await xoa();
      ma = await cheDoPhucVu(app, Number(lay('--dieu-khien') ?? 0));
    }
  } finally {
    await choAudit();
    if (app) await app.close();
    await prisma?.$disconnect?.();
    await poolDB?.end();
    await redisApp.quit().catch(() => {});
    if (redisNghe) await redisNghe.quit().catch(() => {});
    if (boGhi) await boGhi.es.dong();
    if (dropDB) await dropDB();
  }
  process.exit(ma);
}

main().catch((e) => {
  console.error(e);
  process.exit(1);
});
