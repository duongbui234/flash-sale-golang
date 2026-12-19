#!/usr/bin/env node
// scripts/probe/p-search-offline.mjs
//
// SP1 lát 1d.1, Task 6 (spec §13.2 "Golden VCR và app Nest offline", S40,
// QĐ8): app NestJS OFFLINE cho các golden search mà Nest sống không cho chụp —
// ES sập (`es: chet`), `suggestions` khác rỗng, popular có dữ liệu, v1 là
// `null`… scripts/capture-golden.sh gọi probe này cho mục `probe:
// search-offline`; golden ghi "nguon": "probe:p-search-offline".
// Lát 1d.2 (Task 7, spec §13.B "Golden"): thêm GET /api/v1/search — nhánh FTS
// (`es: chet`, hay VCR mà ES trả 400) chạy SearchFallbackService THẬT trên DB
// dev chỉ đọc; --kiem nhận route `search`.
//
// Cách dựng: theo mẫu scripts/probe/p-health-down.mjs — một app Nest TỐI GIẢN,
// mọi class nạp từ backend/dist và node_modules của repo NestJS (KHÔNG sửa repo
// đó; mini-app của KS1d Sg là bản nháp đầu).
//   - THẬT: SearchController; SearchService, SearchSuggestService,
//     SearchPopularService, SearchFallbackService, SearchCacheService;
//     SearchCircuitBreaker + CircuitBreakerService (opossum, config
//     resilience); SearchMetrics; ValidationPipe như main.ts; APP_FILTER
//     HttpExceptionFilter, APP_INTERCEPTOR TransformInterceptor +
//     LoggingInterceptor, APP_GUARD JwtAuthGuard + RateLimitGuard +
//     TokenBucketGuard (thứ tự RateLimit trước TokenBucket như Nest, KS1d Hd
//     C3); middleware CorrelationId/DrainTracker/HttpMetrics forRoutes('*');
//     enableCors, setGlobalPrefix, trust proxy, apiHelmet, cookieParser như
//     main.ts.
//   - ES: @elastic/elasticsearch Client THẬT cấu hình như
//     elasticsearch-client.provider.ts, trỏ vào (a) ES GIẢ phát lại cặp VCR của
//     mục (so body Nest gửi với body đã ghi bằng JSON, trả response đã ghi),
//     hoặc (b) cổng đóng cố định DIA_CHI_ES_CHET (`es: chet`, và mục không khai
//     es). Cùng địa chỉ với diaChiESChet của cmd/api/golden_search_test.go.
//   - Prisma: PrismaService THẬT trên DB dev qua DIRECT_URL, phiên đặt
//     default_transaction_read_only=on và statement_timeout; lần truy vấn đầu
//     kiểm SHOW default_transaction_read_only = on, không thì dừng.
//   - Redis: giả (Map), nạp sẵn trường `redis` của mục; đủ lệnh cho
//     RateLimitGuard (pipeline ZSET), SearchCacheService (GET, SET NX EX, EVAL
//     nhả khoá), suggest/popular (GET, SET EX).
//   - TokenBucketRedisStore: bản JS của throttler/token-bucket.lua (cùng công
//     thức), cấu hình throttlerConfig() của dist (env THROTTLER_*).
//   - SearchLogService giả (không INSERT). Không cron (không ScheduleModule),
//     không consumer, không Swagger.
//
// Hai chế độ:
//   --chup <file.json>   file: {"muc": <mục requests.yaml>, "vcr": <VCR> | null}.
//                        In MỘT dòng JSON: {"status", "headers": [[tên, giá trị]…],
//                        "body": <thân thô>, "esLuot", "loiES"}. Lỗi ES giả
//                        (body lệch, số lượt sai) ⇒ exit 1.
//   --kiem [--route search,suggest,popular]
//                        KIỂM ĐỘ TRUNG THỰC (spec §13.2): replay mọi golden
//                        SỐNG (không probe, không special) của từng route trong
//                        $GOLDEN_DIR/responses qua app offline, với cùng VCR
//                        ($GOLDEN_DIR/es) và `redis`; phải ra đúng status, mọi
//                        header không volatile và body của golden. Mỗi route
//                        cần ≥ 3 golden sống. Hỏng hay thiếu ⇒ exit 1.
// capture-golden.sh chạy --kiem một lần trước khi ghi golden probe nào.
//
// Chạy (từ gốc repo Go; cần backend đã build, node_modules, và .env đã nạp
// cho DIRECT_URL): node scripts/probe/p-search-offline.mjs --kiem
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// GOLDEN_DIR (mặc định test/golden), PROBE_DATABASE_URL (thay DIRECT_URL),
// PROBE_NEST_LOG=1 để bật log của Nest.
'use strict';

import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import zlib from 'node:zlib';
import { createRequire } from 'node:module';
import { isDeepStrictEqual } from 'node:util';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GOLDEN_DIR = path.resolve(process.env.GOLDEN_DIR ?? 'test/golden');

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));

req('reflect-metadata');
const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
const { Module, ValidationPipe } = req('@nestjs/common');
const { ConfigService } = req('@nestjs/config');
const { JwtService } = req('@nestjs/jwt');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const cookieParser = req('cookie-parser');
const { Client: EsClient } = req('@elastic/elasticsearch');

const { SearchController } = dist('modules/search/controllers/search.controller.js');
const { SearchService } = dist('modules/search/services/search.service.js');
const { SearchSuggestService } = dist('modules/search/services/search-suggest.service.js');
const { SearchPopularService } = dist('modules/search/services/search-popular.service.js');
const { SearchFallbackService } = dist('modules/search/services/search-fallback.service.js');
const { SearchCacheService } = dist('modules/search/services/search-cache.service.js');
const { SearchLogService } = dist('modules/search/services/search-log.service.js');
const { SearchCircuitBreaker } = dist('modules/search/infrastructure/search-circuit-breaker.js');
const { ELASTICSEARCH_CLIENT } = dist('modules/search/infrastructure/elasticsearch-client.provider.js');
const { SearchMetrics } = dist('modules/search/metrics/search-metrics.js');
const { CircuitBreakerService } = dist('resilience/circuit-breaker.service.js');
const { resilienceConfig } = dist('resilience/resilience.config.js');
const { ResilienceMetrics } = dist('resilience/resilience.metrics.js');
const { PrismaService } = dist('core/database/prisma.service.js');
const { RedisService } = dist('core/cache/redis.service.js');
const { HttpExceptionFilter } = dist('common/filters/http-exception.filter.js');
const { TransformInterceptor } = dist('common/interceptors/transform.interceptor.js');
const { LoggingInterceptor } = dist('common/interceptors/logging.interceptor.js');
const { JwtAuthGuard } = dist('common/guards/jwt-auth.guard.js');
const { RateLimitGuard } = dist('common/guards/rate-limit.guard.js');
const { TokenBucketGuard } = dist('throttler/token-bucket.guard.js');
const { TokenBucketRedisStore } = dist('throttler/token-bucket-redis.store.js');
const { ThrottlerMetrics } = dist('throttler/throttler.metrics.js');
const { throttlerConfig } = dist('throttler/throttler.config.js');
const { CorrelationIdMiddleware } = dist('common/middleware/correlation-id.middleware.js');
const { apiHelmet } = dist('common/middleware/security-headers.js');
const { DrainTrackerMiddleware } = dist('lifecycle/drain-tracker.middleware.js');
const { DrainTracker } = dist('lifecycle/drain-tracker.service.js');
const { LifecycleMetrics } = dist('lifecycle/lifecycle.metrics.js');
const { HttpMetricsMiddleware } = dist('observability/http-metrics.middleware.js');

// FRONTEND_URL của môi trường chụp golden (golden ghi
// access-control-allow-origin = http://localhost:3000), như p-health-down.mjs.
const FRONTEND_URL = 'http://localhost:3000';

// Cổng đóng CỐ ĐỊNH của `es: chet` — cùng diaChiESChet của
// cmd/api/golden_search_test.go.
const DIA_CHI_ES_CHET = 'http://127.0.0.1:9';

// Đúng tập VOLATILE của scripts/capture-golden.sh (lý do từng header ở đó).
const VOLATILE = new Set([
  'date',
  'content-length',
  'etag',
  'x-correlation-id',
  'set-cookie',
  'connection',
  'keep-alive',
  'x-ratelimit-remaining',
  'x-ratelimit-reset',
  'retry-after',
]);

// ---------------------------------------------------------------------------
// Redis giả

const kho = new Map(); // key → chuỗi
const tapSapXep = new Map(); // key → điểm (ZSET của RateLimitGuard)

const redisGia = {
  async get(k) {
    return kho.has(k) ? kho.get(k) : null;
  },
  async set(k, v, ...a) {
    if (a.includes('NX') && kho.has(k)) return null;
    kho.set(k, String(v));
    return 'OK';
  },
  // Chỉ một script EVAL chạy tới đây: nhả khoá compare-and-delete của
  // SearchCacheService (LOCK_RELEASE_LUA).
  async eval(script, _n, k, tok) {
    if (!script.includes("redis.call('DEL', KEYS[1])")) throw new Error('probe: Redis giả chỉ biết script nhả khoá');
    if (kho.get(k) === tok) {
      kho.delete(k);
      return 1;
    }
    return 0;
  },
  // RateLimitGuard: ZREMRANGEBYSCORE, ZCARD, ZADD, EXPIRE rồi exec.
  pipeline() {
    const lenh = [];
    const p = {
      zremrangebyscore: (k, min, max) => (lenh.push(() => xoaDiem(k, min, max)), p),
      zcard: (k) => (lenh.push(() => (tapSapXep.get(k) ?? []).length), p),
      zadd: (k, diem) => (lenh.push(() => (tapSapXep.set(k, [...(tapSapXep.get(k) ?? []), Number(diem)]), 1)), p),
      expire: () => (lenh.push(() => 1), p),
      exec: async () => lenh.map((f) => [null, f()]),
    };
    return p;
  },
};

function xoaDiem(k, min, max) {
  const ds = tapSapXep.get(k) ?? [];
  const con = ds.filter((d) => d < Number(min) || d > Number(max));
  tapSapXep.set(k, con);
  return ds.length - con.length;
}

// Bản JS của throttler/token-bucket.lua (cùng công thức), key → {tokens, updated}.
const buckets = new Map();
const tokenBucketStoreGia = {
  async consume(_name, key, capacity, rate, cost = 1) {
    const now = Date.now();
    const d = buckets.get(key) ?? {};
    let tokens = d.tokens ?? capacity;
    const updated = d.updated ?? now;
    tokens = Math.min(capacity, tokens + Math.max(0, (now - updated) / 1000) * rate);
    let allowed = 0;
    if (tokens >= cost) {
      tokens -= cost;
      allowed = 1;
    }
    buckets.set(key, { tokens, updated: now });
    const resetMs = allowed === 0 ? Math.ceil(((cost - tokens) / rate) * 1000) : 0;
    return { allowed: allowed === 1, remaining: Math.floor(tokens), resetMs };
  },
};

function datLaiTrangThai(redis) {
  kho.clear();
  tapSapXep.clear();
  buckets.clear();
  for (const [k, v] of Object.entries(redis ?? {})) kho.set(k, v);
}

// ---------------------------------------------------------------------------
// ES: giả phát lại VCR, hoặc cổng chết

const trangThaiES = { cheDo: 'chet', vcr: null, luot: 0, loi: [] };

// Bằng nhau theo JSON: thứ tự key không có nghĩa, thứ tự mảng có nghĩa (cùng
// luật với soJSON của cmd/api/golden_search_test.go).
function bangJSON(a, b) {
  if (Array.isArray(a) || Array.isArray(b)) {
    return Array.isArray(a) && Array.isArray(b) && a.length === b.length && a.every((x, i) => bangJSON(x, b[i]));
  }
  if (a !== null && b !== null && typeof a === 'object' && typeof b === 'object') {
    const ka = Object.keys(a);
    return ka.length === Object.keys(b).length && ka.every((k) => Object.hasOwn(b, k) && bangJSON(a[k], b[k]));
  }
  return a === b;
}

const esGia = http.createServer((rq, rs) => {
  const manh = [];
  rq.on('data', (c) => manh.push(c));
  rq.on('end', () => {
    trangThaiES.luot++;
    const v = trangThaiES.vcr;
    let buf = Buffer.concat(manh);
    if (rq.headers['content-encoding'] === 'gzip') buf = zlib.gunzipSync(buf);
    const muonUrl = `/${v.request.index}/_search`;
    if (rq.method !== 'POST' || rq.url !== muonUrl) {
      trangThaiES.loi.push(`ES giả nhận ${rq.method} ${rq.url}, muốn POST ${muonUrl}`);
    }
    let than = null;
    try {
      than = JSON.parse(buf.toString('utf8'));
    } catch {
      trangThaiES.loi.push(`body Nest gửi không phải JSON: ${buf}`);
    }
    if (than !== null && !bangJSON(than, v.request.body)) {
      trangThaiES.loi.push(`body Nest gửi lệch body của VCR: ${JSON.stringify(than)}`);
    }
    rs.writeHead(v.response.status, { 'content-type': 'application/json', 'x-elastic-product': 'Elasticsearch' });
    rs.end(JSON.stringify(v.response.body));
  });
});

// Như elasticsearch-client.provider.ts; mặc định = .env dev của Nest.
function clientES(node) {
  return new EsClient({
    node,
    requestTimeout: Number(process.env.ELASTICSEARCH_REQUEST_TIMEOUT_MS ?? 3000),
    maxRetries: Number(process.env.ELASTICSEARCH_MAX_RETRIES ?? 2),
    compression: true,
  });
}
const clientESDung = {}; // dựng khi app lên: {vcr, chet}

// SearchService/SearchSuggestService chỉ gọi es.search.
const esUyQuyen = {
  search: (...a) => (trangThaiES.cheDo === 'vcr' ? clientESDung.vcr : clientESDung.chet).search(...a),
};

function soLuotESMuon(status) {
  return [502, 503, 504].includes(status) ? 1 + Number(process.env.ELASTICSEARCH_MAX_RETRIES ?? 2) : 1;
}

// ---------------------------------------------------------------------------
// Prisma thật, chỉ đọc

function urlChiDoc() {
  const goc = process.env.PROBE_DATABASE_URL ?? process.env.DIRECT_URL;
  if (!goc) throw new Error('thiếu DIRECT_URL (nạp .env) hoặc PROBE_DATABASE_URL');
  const u = new URL(goc);
  u.searchParams.set('options', '-c default_transaction_read_only=on -c statement_timeout=5000');
  return u.toString();
}

let prismaThat = null;
let daKiemChiDoc = null;
async function kiemChiDoc(p) {
  const r = await p.$queryRawUnsafe('SHOW default_transaction_read_only');
  if (r?.[0]?.default_transaction_read_only !== 'on') {
    throw new Error(`probe: phiên Prisma không ở chế độ chỉ đọc (${JSON.stringify(r)}) — dừng`);
  }
}
// PrismaService dựng lười, ở lần đầu một service chạm tới thuộc tính `$…` (mục
// suggest không chạm DB; injector của Nest dò hook như onModuleInit trên giá
// trị provider — các thuộc tính đó trả undefined, không dựng); mọi $queryRaw*,
// $executeRaw* đi qua phép kiểm chỉ đọc một lần.
const prismaChiDoc = new Proxy(
  {},
  {
    get(_t, prop) {
      if (typeof prop !== 'string' || !prop.startsWith('$')) return undefined;
      prismaThat ??= new PrismaService({
        getOrThrow: (k) => ({ DATABASE_URL: urlChiDoc(), NODE_ENV: 'production' })[k],
      });
      const v = Reflect.get(prismaThat, prop, prismaThat);
      if (typeof v !== 'function') return v;
      if (prop === '$queryRaw' || prop === '$queryRawUnsafe' || prop === '$executeRaw' || prop === '$executeRawUnsafe') {
        return async (...a) => {
          daKiemChiDoc ??= kiemChiDoc(prismaThat);
          await daKiemChiDoc;
          return v.apply(prismaThat, a);
        };
      }
      return v.bind(prismaThat);
    },
  },
);

// ---------------------------------------------------------------------------
// App tối giản

const configGia = {
  get: () => undefined, // RateLimitGuard/LoggingInterceptor rơi về mặc định
  getOrThrow: (k) => {
    throw new Error(`probe: ConfigService giả không có ${k}`);
  },
};
const nhatKy = [];
const winstonGia = Object.fromEntries(
  ['error', 'warn', 'info', 'debug', 'verbose'].map((lv) => [lv, (message, meta) => nhatKy.push({ level: lv, message, meta })]),
);
winstonGia.log = (level, message, meta) => nhatKy.push({ level, message, meta });
const khongLam = { inc() {}, observe() {}, set() {}, startTimer: () => () => {} };

class ProbeSearchModule {
  configure(consumer) {
    // Như AppModule.configure.
    consumer.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*');
  }
}
Module({
  controllers: [SearchController],
  providers: [
    { provide: ELASTICSEARCH_CLIENT, useValue: esUyQuyen },
    { provide: RedisService, useValue: { getClient: () => redisGia } },
    { provide: PrismaService, useValue: prismaChiDoc },
    { provide: SearchLogService, useValue: { log() {} } },
    SearchService,
    SearchSuggestService,
    SearchPopularService,
    SearchFallbackService,
    SearchCacheService,
    SearchCircuitBreaker,
    SearchMetrics,
    CircuitBreakerService,
    ResilienceMetrics,
    { provide: resilienceConfig.KEY, useValue: resilienceConfig() },
    { provide: TokenBucketRedisStore, useValue: tokenBucketStoreGia },
    { provide: ThrottlerMetrics, useValue: { decisions: khongLam, redisFailures: khongLam, redisLatency: khongLam } },
    { provide: throttlerConfig.KEY, useValue: throttlerConfig() },
    { provide: ConfigService, useValue: configGia },
    { provide: JwtService, useValue: {} }, // route @Public(): JwtAuthGuard trả true trước khi dùng
    { provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia },
    DrainTracker,
    LifecycleMetrics,
    // Như AppModule.providers, rồi TokenBucketGuard của ThrottlerModule.
    { provide: APP_FILTER, useClass: HttpExceptionFilter },
    { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
    { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
    { provide: APP_GUARD, useClass: JwtAuthGuard },
    { provide: APP_GUARD, useClass: RateLimitGuard },
    { provide: APP_GUARD, useClass: TokenBucketGuard },
  ],
})(ProbeSearchModule);

async function dungApp() {
  await new Promise((r) => esGia.listen(0, '127.0.0.1', r));
  clientESDung.vcr = clientES(`http://127.0.0.1:${esGia.address().port}`);
  clientESDung.chet = clientES(DIA_CHI_ES_CHET);
  const app = await NestFactory.create(ProbeSearchModule, {
    logger: process.env.PROBE_NEST_LOG ? undefined : false,
    abortOnError: false,
  });
  // Như main.ts, cùng thứ tự.
  app.enableCors({ origin: FRONTEND_URL, credentials: true });
  app.setGlobalPrefix('api/v1');
  app.set('trust proxy', 1);
  app.use(apiHelmet);
  app.use(cookieParser());
  app.useGlobalPipes(new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true }));
  await app.listen(0, '127.0.0.1');
  return app;
}

async function dongApp(app) {
  await app.close();
  await clientESDung.vcr?.close();
  await clientESDung.chet?.close();
  esGia.close();
  await prismaThat?.$disconnect().catch(() => {});
}

// Gửi đúng path thô (node:http không chuẩn hoá path), không pool kết nối.
function goi(port, muc) {
  return new Promise((resolve, reject) => {
    const r = http.request(
      { host: '127.0.0.1', port, method: muc.method ?? 'GET', path: muc.path, headers: muc.headers ?? {}, agent: false },
      (res) => {
        const manh = [];
        res.on('data', (c) => manh.push(c));
        res.on('end', () => {
          const headers = [];
          for (let i = 0; i < res.rawHeaders.length; i += 2) headers.push([res.rawHeaders[i], res.rawHeaders[i + 1]]);
          resolve({ status: res.statusCode, headers, body: Buffer.concat(manh).toString('utf8') });
        });
      },
    );
    r.on('error', reject);
    r.end();
  });
}

// Chạy MỘT mục qua app: trạng thái Redis/bucket mới, ES theo `es` của mục.
async function chayMuc(port, muc, vcr) {
  datLaiTrangThai(muc.redis);
  if (muc.es === 'vcr' && !vcr) throw new Error(`mục ${muc.id}: es: vcr mà không có VCR`);
  Object.assign(trangThaiES, { cheDo: muc.es === 'vcr' ? 'vcr' : 'chet', vcr: muc.es === 'vcr' ? vcr : null, luot: 0, loi: [] });
  nhatKy.length = 0;
  const r = await goi(port, muc);
  // 5xx trong khi lượt ES có thể còn trên đường (nhánh song song lỗi trước,
  // như v1 là `null`: Promise.all vẫn đã gửi ES): chờ nó tới ES giả, để nó được
  // đếm cho mục này chứ không cho mục sau (--kiem chạy nhiều mục trên một app).
  if (muc.es === 'vcr' && r.status >= 500) await new Promise((ok) => setTimeout(ok, 200));
  const loiES = [...trangThaiES.loi];
  if (muc.es === 'vcr' && trangThaiES.luot !== soLuotESMuon(vcr.response.status)) {
    loiES.push(`ES giả nhận ${trangThaiES.luot} lượt, muốn ${soLuotESMuon(vcr.response.status)}`);
  }
  return { ...r, esLuot: trangThaiES.luot, loiES };
}

// ---------------------------------------------------------------------------
// --kiem: độ trung thực so với golden sống

const ROUTE_KIEM = { search: '/api/v1/search', suggest: '/api/v1/search/suggest', popular: '/api/v1/search/popular' };

// Route của golden theo path (bỏ query, hạ chữ như router Express):
//   - search (GET /api/v1/search, lát 1d.2): đúng 3 segment, một "/" cuối —
//     "/api/v1/search/…" là path của suggest, popular hay route khác;
//   - suggest, popular: route, path dưới nó, và "%…" dính liền segment cuối.
function routeCua(p) {
  const duong = p.split('?')[0].toLowerCase();
  if (duong === ROUTE_KIEM.search || duong === ROUTE_KIEM.search + '/') return 'search';
  return (
    ['suggest', 'popular'].find(
      (r) => duong === ROUTE_KIEM[r] || duong.startsWith(ROUTE_KIEM[r] + '/') || duong.startsWith(ROUTE_KIEM[r] + '%'),
    ) ?? null
  );
}

function headerOnDinh(ds) {
  const m = {};
  for (const [k, v] of ds) {
    const lk = k.toLowerCase();
    if (!VOLATILE.has(lk)) m[lk] = v;
  }
  return m;
}

function soVoiGolden(got, g) {
  const lech = [];
  if (got.status !== g.status) lech.push(`status ${got.status} ≠ ${g.status}`);
  const h = headerOnDinh(got.headers);
  for (const k of [...new Set([...Object.keys(h), ...Object.keys(g.headers)])].sort()) {
    if (h[k] !== g.headers[k]) lech.push(`header ${k}: ${JSON.stringify(h[k])} ≠ ${JSON.stringify(g.headers[k])}`);
  }
  if (g.bodyRaw !== null) {
    if (got.body !== g.bodyRaw) lech.push(`body ${JSON.stringify(got.body)} ≠ bodyRaw ${JSON.stringify(g.bodyRaw)}`);
  } else {
    let than;
    try {
      than = JSON.parse(got.body);
    } catch {
      than = undefined;
    }
    // Golden sống nâng lên thân lỗi Nest 475ac71 ghi "<correlation-id>" thay id
    // thật của lượt chụp (test/golden/thanloi.go): thay id của app offline bằng
    // chỗ giữ đó — trừ "unknown" (lỗi ngoài ngữ cảnh phải khớp đúng).
    if (g.body?.correlationId === '<correlation-id>' && than && typeof than.correlationId === 'string' && than.correlationId !== 'unknown') {
      than.correlationId = '<correlation-id>';
    }
    if (!isDeepStrictEqual(than, g.body)) lech.push(`body ${got.body} ≠ ${JSON.stringify(g.body)}`);
  }
  for (const l of got.loiES) lech.push(l);
  return lech;
}

async function kiem(port, cacRoute) {
  const thuMuc = path.join(GOLDEN_DIR, 'responses');
  const theoRoute = Object.fromEntries(cacRoute.map((r) => [r, []]));
  for (const ten of fs.readdirSync(thuMuc).sort()) {
    if (!ten.endsWith('.json')) continue;
    const g = JSON.parse(fs.readFileSync(path.join(thuMuc, ten), 'utf8'));
    const r = routeCua(g.request.path);
    if (!r || !theoRoute[r] || g.request.probe || g.request.special || g.request.auth) continue;
    theoRoute[r].push(g);
  }
  let hong = 0;
  for (const r of cacRoute) {
    const ds = theoRoute[r];
    if (ds.length < 3) {
      console.log(`THIẾU  ${r}: ${ds.length} golden sống, cần ≥ 3 để kiểm độ trung thực`);
      hong++;
      continue;
    }
    for (const g of ds) {
      const vcr = g.request.es === 'vcr' ? JSON.parse(fs.readFileSync(path.join(GOLDEN_DIR, 'es', `${g.request.id}.json`), 'utf8')) : null;
      const got = await chayMuc(port, g.request, vcr);
      const lech = soVoiGolden(got, g);
      console.log(`${lech.length === 0 ? 'KHỚP' : 'LỆCH'}  ${r}  ${g.request.id}`);
      for (const l of lech) console.log(`      ${l}`);
      if (lech.length > 0) hong++;
    }
  }
  return hong;
}

// ---------------------------------------------------------------------------

async function main() {
  const ts = process.argv.slice(2);
  const iChup = ts.indexOf('--chup');
  const cheDoKiem = ts.includes('--kiem');
  if ((iChup < 0) === !cheDoKiem || (iChup >= 0 && !ts[iChup + 1])) {
    console.error('dùng: p-search-offline.mjs --chup <file.json> | --kiem [--route search,suggest,popular]');
    process.exit(2);
  }
  const app = await dungApp();
  const port = app.getHttpServer().address().port;
  let ma = 0;
  try {
    if (iChup >= 0) {
      const { muc, vcr } = JSON.parse(fs.readFileSync(ts[iChup + 1], 'utf8'));
      const kq = await chayMuc(port, muc, vcr);
      process.stdout.write(JSON.stringify(kq) + '\n');
      if (kq.loiES.length > 0) {
        for (const l of kq.loiES) console.error(`LỖI ES giả: ${l}`);
        ma = 1;
      }
    } else {
      const i = ts.indexOf('--route');
      const cacRoute = i >= 0 ? ts[i + 1].split(',') : Object.keys(ROUTE_KIEM);
      for (const r of cacRoute) if (!ROUTE_KIEM[r]) throw new Error(`route lạ: ${r}`);
      const hong = await kiem(port, cacRoute);
      if (hong > 0) {
        console.log(`\n${hong} kiểm tra LỆCH hay THIẾU: app offline chưa đủ trung thực, không được ghi golden probe.`);
        ma = 1;
      } else {
        console.log('\nKHỚP: app offline cho đúng response của mọi golden sống đã kiểm.');
      }
    }
  } finally {
    await dongApp(app);
  }
  process.exit(ma);
}

main().catch((e) => {
  console.error('FATAL', e);
  process.exit(1);
});
