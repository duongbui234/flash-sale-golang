#!/usr/bin/env node
// scripts/probe/p-health-down.mjs
//
// SP1 lát 1a, Task 14 (spec §7.7): GET /api/v1/health/ready của NestJS trả
// gì khi DB hoặc Redis sập? Khảo sát (2026-09-18 §7) kết luận "500 Internal
// server error" bằng ĐỌC CODE: indicator database/redis ném lỗi thô, không
// phải HealthCheckError, nên HealthCheckExecutor ném tiếp và
// HttpExceptionFilter biến nó thành 500. Probe này CHẠY code thật để kiểm
// kết luận đó, rồi (với --ghi) ghi kết quả thành golden.
//
// Cách dựng: một app Nest TỐI GIẢN, mọi class nạp từ backend/dist (bản build)
// và node_modules của repo NestJS. KHÔNG sửa repo đó.
//   - HealthController THẬT (dist/health/health.controller.js).
//   - Như AppModule: APP_FILTER HttpExceptionFilter, APP_INTERCEPTOR
//     TransformInterceptor + LoggingInterceptor, APP_GUARD JwtAuthGuard +
//     RateLimitGuard, middleware CorrelationId/DrainTracker/HttpMetrics
//     forRoutes('*').
//   - Như main.ts: enableCors, setGlobalPrefix('api/v1'), trust proxy,
//     apiHelmet, cookieParser, ValidationPipe toàn cục.
//   - TerminusModule thật; RabbitMqHealthIndicator và
//     ElasticsearchHealthIndicator thật; ReadinessState thật.
//   - Giả (provider thay thế): PrismaService, RedisService, AmqpConnection,
//     ELASTICSEARCH_CLIENT, ConfigService, JwtService, logger winston.
//
// Không app Nest đầy đủ nào được khởi động: bản đầy đủ chạy cron, consumer
// RabbitMQ và outbox trên hạ tầng dùng chung (spec §7.7). Probe KHÔNG nối vào
// Postgres/Redis/RabbitMQ/ES thật. "Sập" được mô phỏng theo hai cách:
//   (a) client THẬT của thư viện (Prisma + adapter pg, ioredis,
//       @elastic/elasticsearch) trỏ vào một cổng 127.0.0.1 KHÔNG AI NGHE;
//       lỗi và thời gian chờ là của thư viện thật;
//   (b) provider giả ném Error thường (ca *-fake), để chứng minh kết quả
//       không phụ thuộc loại lỗi.
//
// Bỏ qua so với main.ts, và vì sao không ảnh hưởng response của route này:
//   - observability/tracing, dotenv: không đặt header response.
//   - Swagger (/api/docs), swaggerHelmet: chỉ gắn vào /api/docs.
//   - RedisIoAdapter (Socket.IO): nối Redis thật; không đụng route HTTP.
//   - ShutdownService và handler SIGTERM: ca shutting-down gọi thẳng
//     ReadinessState.markNotReady(), đúng việc pha 1 làm
//     (main.ts: registerPhase1('readiness-flip', ...)).
//   - Logger Winston của Nest: tắt (logger: false). Log của
//     HttpExceptionFilter được bắt lại và in ra để thấy lỗi thô.
//
// Kiểm độ trung thực trước khi tin kết quả:
//   - Ca all-up phải KHỚP golden health-ready.json (chụp từ app thật đang
//     chạy): status, mọi header không volatile, body.
//   - Mỗi ca có giongCa (*-fake, db-down+rabbitmq-down, all-down) phải cho
//     đúng response (cả byte body) như ca nó trỏ tới.
//   - Bộ ghi golden phải tái tạo ĐÚNG BYTE health-ready.json (cùng định
//     dạng json.dumps(indent=2, sort_keys=True, ensure_ascii=False) của
//     scripts/capture-golden.sh).
// Một kiểm tra hỏng thì exit 1 và KHÔNG ghi golden.
//
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-health-down.mjs          # chỉ in kết quả
//   node scripts/probe/p-health-down.mjs --ghi    # in + ghi 5 golden
// Mất khoảng 45 giây: ca redis-down chờ ioredis thật hết lượt thử lại
// (maxRetriesPerRequest=20), ở cả RateLimitGuard lẫn indicator redis.
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// PROBE_NEST_LOG=1 để bật log của Nest khi cần gỡ lỗi.
'use strict';

import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { isDeepStrictEqual } from 'node:util';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const GOLDEN_DIR = path.join(REPO_GO, 'test', 'golden', 'responses');

// require dùng CHUNG node_modules với dist: '@nestjs/common' mà probe nạp phải
// là cùng một instance mà dist/*.js nạp, nếu không token DI và instanceof
// HttpException sẽ lệch nhau.
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));

req('reflect-metadata');
const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
const { Module, ValidationPipe } = req('@nestjs/common');
const { TerminusModule } = req('@nestjs/terminus');
const { ConfigService } = req('@nestjs/config');
const { JwtService } = req('@nestjs/jwt');
const { AmqpConnection } = req('@golevelup/nestjs-rabbitmq');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const cookieParser = req('cookie-parser');
const Redis = req('ioredis').default;
const { Client: EsClient } = req('@elastic/elasticsearch');

const { HealthController } = dist('health/health.controller.js');
const { RabbitMqHealthIndicator } = dist('health/rabbitmq.health.js');
const { ElasticsearchHealthIndicator } = dist('modules/search/infrastructure/elasticsearch.health.js');
const { ELASTICSEARCH_CLIENT } = dist('modules/search/infrastructure/elasticsearch-client.provider.js');
const { ReadinessState } = dist('lifecycle/readiness-state.service.js');
const { PrismaService } = dist('core/database/prisma.service.js');
const { RedisService } = dist('core/cache/redis.service.js');
const { HttpExceptionFilter } = dist('common/filters/http-exception.filter.js');
const { TransformInterceptor } = dist('common/interceptors/transform.interceptor.js');
const { LoggingInterceptor } = dist('common/interceptors/logging.interceptor.js');
const { JwtAuthGuard } = dist('common/guards/jwt-auth.guard.js');
const { RateLimitGuard } = dist('common/guards/rate-limit.guard.js');
const { CorrelationIdMiddleware } = dist('common/middleware/correlation-id.middleware.js');
const { apiHelmet } = dist('common/middleware/security-headers.js');
const { DrainTrackerMiddleware } = dist('lifecycle/drain-tracker.middleware.js');
const { DrainTracker } = dist('lifecycle/drain-tracker.service.js');
const { LifecycleMetrics } = dist('lifecycle/lifecycle.metrics.js');
const { HttpMetricsMiddleware } = dist('observability/http-metrics.middleware.js');

// FRONTEND_URL của môi trường đã chụp golden: health-ready.json ghi
// access-control-allow-origin = http://localhost:3000.
const FRONTEND_URL = 'http://localhost:3000';
const PATH_READY = '/api/v1/health/ready';

// Đúng tập VOLATILE của scripts/capture-golden.sh (xem lý do từng header ở đó).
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
// Trạng thái từng phụ thuộc — provider giả đọc biến này ở MỖI lần gọi, nên
// một app phục vụ được mọi ca.

const tinhTrang = { db: 'up', redis: 'up', rabbitmq: 'up', es: 'up' };

async function congKhongAiNghe() {
  const srv = net.createServer();
  await new Promise((resolve) => srv.listen(0, '127.0.0.1', resolve));
  const { port } = srv.address();
  await new Promise((resolve) => srv.close(resolve));
  return port;
}

// Client thật trỏ vào cổng chết, dựng lười (chỉ khi ca cần) và đóng ở cuối.
const clientChet = {};

function prismaChet() {
  clientChet.prisma ??= new PrismaService({
    // PrismaService đọc đúng hai khoá này (prisma.service.ts). production
    // để Prisma chỉ log 'error', không log từng query.
    getOrThrow: (k) =>
      ({
        DATABASE_URL: `postgresql://probe:probe@127.0.0.1:${clientChet.cong}/probe`,
        NODE_ENV: 'production',
      })[k],
  });
  return clientChet.prisma;
}

function ioredisChet() {
  if (!clientChet.redis) {
    // Cùng option như RedisService.onModuleInit: chỉ host/port/password/db,
    // còn lại là mặc định của ioredis (maxRetriesPerRequest=20,
    // enableOfflineQueue=true).
    clientChet.redis = new Redis({ host: '127.0.0.1', port: clientChet.cong, password: undefined, db: 0 });
    clientChet.redisLoi = 0;
    clientChet.redis.on('error', () => {
      clientChet.redisLoi++;
    });
  }
  return clientChet.redis;
}

function esChet() {
  clientChet.es ??= new EsClient({ node: `http://127.0.0.1:${clientChet.cong}` });
  return clientChet.es;
}

const prismaGia = {
  $queryRaw: (...args) => {
    switch (tinhTrang.db) {
      case 'up':
        return Promise.resolve([{ '?column?': 1 }]);
      case 'client-that':
        return prismaChet().$queryRaw(...args);
      case 'nem-loi':
        return Promise.reject(new Error('probe: PrismaService giả ném lỗi'));
    }
    throw new Error(`tinhTrang.db lạ: ${tinhTrang.db}`);
  },
};

// Redis "up" giả: đủ cho HealthController (ping) và RateLimitGuard (pipeline
// zremrangebyscore/zcard/zadd/expire rồi exec) — trả như Redis rỗng.
function pipelineUp() {
  const p = {
    zremrangebyscore: () => p,
    zcard: () => p,
    zadd: () => p,
    expire: () => p,
    exec: async () => [
      [null, 0],
      [null, 0],
      [null, 1],
      [null, 1],
    ],
  };
  return p;
}
const redisUp = { ping: async () => 'PONG', pipeline: pipelineUp };

// Redis giả ném lỗi: ping reject; pipeline.exec resolve với lỗi TỪNG lệnh,
// đúng hình dạng ioredis thật trả khi mất kết nối (ca redis-down in ra).
function pipelineLoi() {
  const loi = new Error('probe: RedisService giả ném lỗi');
  const p = {
    zremrangebyscore: () => p,
    zcard: () => p,
    zadd: () => p,
    expire: () => p,
    exec: async () => [[loi], [loi], [loi], [loi]],
  };
  return p;
}
const redisNemLoi = {
  ping: async () => {
    throw new Error('probe: RedisService giả ném lỗi');
  },
  pipeline: pipelineLoi,
};

function redisTheoTinhTrang() {
  switch (tinhTrang.redis) {
    case 'up':
      return redisUp;
    case 'client-that':
      return ioredisChet();
    case 'nem-loi':
      return redisNemLoi;
  }
  throw new Error(`tinhTrang.redis lạ: ${tinhTrang.redis}`);
}

// Đếm lời gọi để thấy AI đã chạy: pipeline() chỉ RateLimitGuard gọi, ping()
// chỉ HealthController gọi. Có ping() nghĩa là guard đã cho qua.
const demRedis = { pipeline: 0, ping: 0 };
const redisGia = {
  getClient: () => {
    const c = redisTheoTinhTrang();
    return {
      pipeline: (...a) => {
        demRedis.pipeline++;
        return c.pipeline(...a);
      },
      ping: (...a) => {
        demRedis.ping++;
        return c.ping(...a);
      },
    };
  },
};

// RabbitMqHealthIndicator chỉ đọc amqp.connected (rabbitmq.health.ts:18).
const amqpGia = {
  get connected() {
    return tinhTrang.rabbitmq === 'up';
  },
};

const esGia = {
  cluster: {
    health: (...args) => {
      switch (tinhTrang.es) {
        case 'up':
          // green: khớp golden health-ready.json (elasticsearch.cluster).
          return Promise.resolve({ status: 'green' });
        case 'client-that':
          return esChet().cluster.health(...args);
      }
      throw new Error(`tinhTrang.es lạ: ${tinhTrang.es}`);
    },
  },
};

const configGia = {
  get: () => undefined, // RateLimitGuard/LoggingInterceptor rơi về mặc định
  getOrThrow: (k) => {
    throw new Error(`probe: ConfigService giả không có ${k}`);
  },
};

// Logger winston giả: giữ lại log của HttpExceptionFilter/LoggingInterceptor
// để in lỗi thô mà filter đã nuốt.
const nhatKy = [];
const winstonGia = {
  error: (message, meta) => nhatKy.push({ level: 'error', message, meta }),
  warn: (message, meta) => nhatKy.push({ level: 'warn', message, meta }),
  info: (message, meta) => nhatKy.push({ level: 'info', message, meta }),
  log: (level, message, meta) => nhatKy.push({ level, message, meta }),
};

// ---------------------------------------------------------------------------
// App tối giản

class ProbeHealthModule {
  configure(consumer) {
    // Như AppModule.configure (app.module.ts:138-140).
    consumer.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*');
  }
}
Module({
  imports: [TerminusModule],
  controllers: [HealthController],
  providers: [
    { provide: PrismaService, useValue: prismaGia },
    { provide: RedisService, useValue: redisGia },
    { provide: AmqpConnection, useValue: amqpGia },
    { provide: ELASTICSEARCH_CLIENT, useValue: esGia },
    { provide: ConfigService, useValue: configGia },
    { provide: JwtService, useValue: {} }, // route @Public(): JwtAuthGuard trả true trước khi dùng
    { provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia },
    RabbitMqHealthIndicator,
    ElasticsearchHealthIndicator,
    ReadinessState,
    LifecycleMetrics,
    DrainTracker,
    // Như AppModule.providers (app.module.ts:128-135), cùng thứ tự.
    { provide: APP_FILTER, useClass: HttpExceptionFilter },
    { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
    { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
    { provide: APP_GUARD, useClass: JwtAuthGuard },
    { provide: APP_GUARD, useClass: RateLimitGuard },
  ],
})(ProbeHealthModule);

async function dungApp() {
  const app = await NestFactory.create(ProbeHealthModule, {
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

// ---------------------------------------------------------------------------
// Các ca

const NGUON =
  'NGUỒN: scripts/probe/p-health-down.mjs (Task 14, spec §7.7), KHÔNG phải ' +
  'scripts/capture-golden.sh và KHÔNG phải app NestJS đầy đủ. App Nest tối giản ' +
  'dựng từ backend/dist: HealthController thật, APP_FILTER/APP_INTERCEPTOR/' +
  'APP_GUARD và middleware như AppModule, helmet/CORS/prefix như main.ts. Ca ' +
  'all-up của cùng app khớp golden health-ready (chụp từ app thật) ở status, ' +
  'header và body. special=probe-health-down: capture-golden.sh không chụp lại ' +
  'được (cần làm sập phụ thuộc), chạy lại probe với --ghi.';

const CASES = [
  {
    id: 'all-up',
    moTa: 'mọi phụ thuộc giả ở trạng thái up (kiểm độ trung thực của app tối giản)',
    tinhTrang: {},
    soVoiGolden: 'health-ready',
  },
  {
    id: 'db-down',
    moTa: 'PrismaService thật (dist, adapter pg) trỏ vào cổng không ai nghe; Redis/RabbitMQ/ES giả up',
    tinhTrang: { db: 'client-that' },
    golden: 'health-ready-db-down',
    note:
      'DB sập: PrismaService thật trỏ DATABASE_URL vào một cổng 127.0.0.1 không ai ' +
      'nghe, $queryRaw ném PrismaClientKnownRequestError (lỗi thô, không phải ' +
      'HealthCheckError) nên HealthCheckExecutor ném tiếp và HttpExceptionFilter trả ' +
      '500. Redis/RabbitMQ/ES giả ở trạng thái up. ',
  },
  {
    id: 'db-down-fake',
    moTa: 'PrismaService giả: $queryRaw reject new Error(...)',
    tinhTrang: { db: 'nem-loi' },
    giongCa: 'db-down',
  },
  {
    id: 'redis-down',
    moTa: 'ioredis thật (option như RedisService) trỏ vào cổng không ai nghe; DB/RabbitMQ/ES giả up',
    tinhTrang: { redis: 'client-that' },
    golden: 'health-ready-redis-down',
    note:
      'Redis sập: ioredis thật (option như RedisService) trỏ vào một cổng 127.0.0.1 ' +
      'không ai nghe. RateLimitGuard cho qua (pipeline.exec resolve với lỗi từng ' +
      'lệnh), rồi ping của indicator redis reject MaxRetriesPerRequestError (lỗi ' +
      'thô, không phải HealthCheckError) nên trả 500. Cả request mất khoảng 43 ' +
      'giây vì ioredis thử lại 20 lần cho từng lệnh. DB/RabbitMQ/ES giả ở trạng ' +
      'thái up. ',
  },
  {
    id: 'redis-down-fake',
    moTa: 'RedisService giả: ping reject new Error(...), pipeline.exec trả lỗi từng lệnh',
    tinhTrang: { redis: 'nem-loi' },
    giongCa: 'redis-down',
  },
  {
    id: 'rabbitmq-down',
    moTa: 'AmqpConnection giả connected=false (indicator ném HealthCheckError)',
    tinhTrang: { rabbitmq: 'down' },
    golden: 'health-ready-rabbitmq-down',
    note:
      'RabbitMQ mất kết nối: AmqpConnection.connected=false, RabbitMqHealthIndicator ' +
      'thật ném HealthCheckError nên HealthCheckService ném ServiceUnavailableException ' +
      '(503). Đối chứng cho nhánh 500 của DB/Redis. ',
  },
  {
    id: 'elasticsearch-down',
    moTa: '@elastic/elasticsearch Client thật trỏ vào cổng không ai nghe (indicator ném HealthCheckError)',
    tinhTrang: { es: 'client-that' },
    golden: 'health-ready-elasticsearch-down',
    note:
      'Elasticsearch không tới được: Client thật trỏ vào một cổng 127.0.0.1 không ai ' +
      'nghe, ElasticsearchHealthIndicator thật bọc mọi lỗi thành HealthCheckError nên ' +
      'trả 503. Đối chứng cho nhánh 500 của DB/Redis. ',
  },
  {
    id: 'shutting-down',
    moTa: 'ReadinessState.markNotReady() (pha 1 của shutdown); mọi phụ thuộc up',
    tinhTrang: {},
    notReady: true,
    golden: 'health-ready-shutting-down',
    note:
      'Đang shutdown pha 1: ReadinessState thật sau markNotReady(), controller ném ' +
      'ServiceUnavailableException trước mọi indicator (health.controller.ts:52-60), ' +
      'nên trả 503. Mọi phụ thuộc giả ở trạng thái up. ',
  },
  {
    id: 'db-down+rabbitmq-down',
    moTa: 'DB như ca db-down VÀ RabbitMQ connected=false: lỗi thô có thắng HealthCheckError không?',
    tinhTrang: { db: 'client-that', rabbitmq: 'down' },
    giongCa: 'db-down',
  },
  {
    // cmd/api/health_golden_test.go dựng router Go với MỌI driver trỏ vào
    // cổng chết (không cần hạ tầng) và so với golden db-down; ca này là
    // bằng chứng NestJS trả đúng response đó cho kịch bản ấy. Redis dùng
    // bản giả ném lỗi cho nhanh (redis-down-fake đã chứng minh cùng kết quả
    // với ioredis thật).
    id: 'all-down',
    moTa: 'DB (Prisma thật) + Redis (giả ném lỗi) + ES (Client thật) cùng sập, RabbitMQ connected=false',
    tinhTrang: { db: 'client-that', redis: 'nem-loi', rabbitmq: 'down', es: 'client-that' },
    giongCa: 'db-down',
  },
];

async function goi(port) {
  const t0 = performance.now();
  // correlationId cố định: thân lỗi Nest 475ac71 mang nó (golden tất định).
  const res = await fetch(`http://127.0.0.1:${port}${PATH_READY}`, { headers: { 'x-correlation-id': 'p-health-down' } });
  const raw = await res.text();
  const ms = Math.round(performance.now() - t0);
  const headers = {};
  for (const [k, v] of res.headers) headers[k] = v; // tên đã lower-case
  let body = null;
  try {
    body = JSON.parse(raw);
  } catch {
    body = null;
  }
  return { status: res.status, headers, raw, body, ms };
}

function headerOnDinh(headers) {
  return Object.fromEntries(
    Object.keys(headers)
      .filter((k) => !VOLATILE.has(k))
      .sort()
      .map((k) => [k, headers[k]]),
  );
}

// So response với một bản chụp {status, headers (đã loại volatile), body}.
function khac(got, want) {
  const diffs = [];
  if (got.status !== want.status) diffs.push(`status ${got.status} ≠ ${want.status}`);
  const h = headerOnDinh(got.headers);
  for (const k of new Set([...Object.keys(h), ...Object.keys(want.headers)])) {
    if (h[k] !== want.headers[k]) diffs.push(`header ${k}: ${JSON.stringify(h[k])} ≠ ${JSON.stringify(want.headers[k])}`);
  }
  if (!isDeepStrictEqual(got.body, want.body)) {
    diffs.push(`body ${JSON.stringify(got.body)} ≠ ${JSON.stringify(want.body)}`);
  }
  return diffs;
}

// Tương đương json.dumps(rec, indent=2, ensure_ascii=False, sort_keys=True)
// + '\n' của capture-golden.sh.
function sapKhoa(v) {
  if (Array.isArray(v)) return v.map(sapKhoa);
  if (v !== null && typeof v === 'object') {
    return Object.fromEntries(
      Object.keys(v)
        .sort()
        .map((k) => [k, sapKhoa(v[k])]),
    );
  }
  return v;
}
const tuanTuHoa = (rec) => JSON.stringify(sapKhoa(rec), null, 2) + '\n';

function banGhiGolden(ca, r) {
  return {
    request: {
      id: ca.golden,
      method: 'GET',
      path: PATH_READY,
      special: 'probe-health-down',
      note: ca.note + NGUON,
    },
    status: r.status,
    headers: headerOnDinh(r.headers),
    volatileHeaders: Object.keys(r.headers)
      .filter((k) => VOLATILE.has(k))
      .sort(),
    body: r.body,
    bodyRaw: r.body !== null ? null : r.raw,
  };
}

// "<TênLớp>: <message trên một dòng>" — message của Prisma có nhiều dòng và
// dòng đầu rỗng.
function motDongLoi(meta) {
  const ten = String(meta?.stack ?? '').split(':')[0];
  const msg = String(meta?.error ?? '')
    .split('\n')
    .map((s) => s.trim())
    .filter(Boolean)
    .join(' ');
  return `${ten}: ${msg}`;
}

async function main() {
  clientChet.cong = await congKhongAiNghe();
  console.log(`backend: ${NEST_BACKEND}`);
  console.log(`cổng không ai nghe (DB/Redis/ES "sập"): 127.0.0.1:${clientChet.cong}\n`);

  const app = await dungApp();
  const port = app.getHttpServer().address().port;
  const readiness = app.get(ReadinessState);

  const ketQua = {};
  for (const ca of CASES) {
    Object.assign(tinhTrang, { db: 'up', redis: 'up', rabbitmq: 'up', es: 'up' }, ca.tinhTrang);
    if (ca.notReady) readiness.markNotReady();
    nhatKy.length = 0;
    demRedis.pipeline = 0;
    demRedis.ping = 0;

    const r = await goi(port);
    readiness.markReady();
    ketQua[ca.id] = r;

    console.log(`=== ${ca.id}: ${ca.moTa}`);
    console.log(`GET ${PATH_READY} -> ${r.status} (${r.ms} ms)`);
    for (const k of ['cache-control', 'content-type', 'x-correlation-id']) {
      console.log(`  ${k}: ${r.headers[k] ?? '(không có)'}`);
    }
    console.log(`  body: ${r.raw}`);
    console.log(
      `  Redis: pipeline() x${demRedis.pipeline} (RateLimitGuard), ping() x${demRedis.ping} (HealthController)`,
    );
    for (const l of nhatKy.filter((x) => x.level === 'error')) {
      console.log(`  log ${l.level} "${l.message}": ${motDongLoi(l.meta)}`);
    }
    if (ca.id === 'redis-down') {
      console.log(`  ioredis phát ${clientChet.redisLoi} sự kiện 'error' trong lúc chờ`);
    }
    console.log('');
  }

  await app.close();
  await clientChet.prisma?.$disconnect().catch(() => {});
  clientChet.redis?.disconnect();
  await clientChet.es?.close().catch(() => {});

  // ---- kiểm độ trung thực
  let hong = 0;
  const kiem = (ten, diffs) => {
    console.log(`${diffs.length === 0 ? 'KHỚP' : 'LỆCH'}  ${ten}`);
    for (const d of diffs) console.log(`      ${d}`);
    if (diffs.length > 0) hong++;
  };

  for (const ca of CASES.filter((c) => c.soVoiGolden)) {
    const g = JSON.parse(fs.readFileSync(path.join(GOLDEN_DIR, `${ca.soVoiGolden}.json`), 'utf8'));
    kiem(`${ca.id} so với golden ${ca.soVoiGolden}.json (chụp từ app thật)`, khac(ketQua[ca.id], g));
  }
  for (const ca of CASES.filter((c) => c.giongCa)) {
    const a = ketQua[ca.id];
    const b = ketQua[ca.giongCa];
    const diffs = khac(a, { status: b.status, headers: headerOnDinh(b.headers), body: b.body });
    if (a.raw !== b.raw) diffs.push(`body khác byte: ${a.raw} ≠ ${b.raw}`);
    kiem(`${ca.id} cho đúng response như ${ca.giongCa}`, diffs);
  }
  const mau = fs.readFileSync(path.join(GOLDEN_DIR, 'health-ready.json'), 'utf8');
  kiem(
    'bộ ghi golden tái tạo đúng byte health-ready.json',
    tuanTuHoa(JSON.parse(mau)) === mau ? [] : ['tuần tự hoá lại health-ready.json ra byte khác'],
  );

  if (hong > 0) {
    console.log(`\n${hong} kiểm tra LỆCH: không tin kết quả, không ghi golden.`);
    process.exit(1);
  }

  if (!GHI) {
    console.log('\nChạy lại với --ghi để ghi golden.');
    return;
  }
  console.log('');
  for (const ca of CASES.filter((c) => c.golden)) {
    const out = path.join(GOLDEN_DIR, `${ca.golden}.json`);
    fs.writeFileSync(out, tuanTuHoa(banGhiGolden(ca, ketQua[ca.id])));
    console.log(`đã ghi ${path.relative(REPO_GO, out)} (${ketQua[ca.id].status})`);
  }
}

main().catch((e) => {
  console.error('FATAL', e);
  process.exit(1);
});
