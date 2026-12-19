#!/usr/bin/env node
// scripts/probe/p-authn-blocklist.mjs
//
// SP2 lát 2a.0 (spec SP2 §11.1, A19): JwtAuthGuard của NestJS trả gì cho hai
// trạng thái phiên mà Nest sống không cho dựng theo ý muốn?
//   - golden-blocklist: session:<sid> còn VÀ blocklist:sid:<sid> có — "phiên ma"
//     của hai refresh đồng thời (KS2 Mảng 2 §0 ý 3–4, L5, PT-C4: bằng chứng
//     sống 9/9 lần, Nest trả 401 "Token / Phiên đăng nhập đã bị thu hồi" ở
//     GET /api/v1/products/:idOrSlug). Trên Nest sống nó chỉ ra khi request
//     thua tới trễ ≤ 5,5 ms, nên không chụp golden bằng cách đua.
//   - golden-phien-rong: session:<sid> = "" — `if (!session)` của
//     jwt-auth.guard.ts:57 coi chuỗi rỗng là vắng (KS2 R20). Nest không bao
//     giờ tự ghi "", nên chỉ dựng được bằng cách ghi thẳng Redis.
// scripts/capture-golden.sh gọi probe này cho mục `probe: authn-blocklist`;
// golden ghi "nguon": "probe:p-authn-blocklist".
//
// Cách dựng: theo mẫu scripts/probe/p-health-down.mjs — một app Nest TỐI GIẢN,
// mọi class nạp từ backend/dist và node_modules của repo NestJS (KHÔNG sửa repo
// đó):
//   - THẬT: JwtAuthGuard (dist/common/guards/jwt-auth.guard.js) với JwtService
//     THẬT của @nestjs/jwt (secret ngẫu nhiên của lượt chạy, probe tự ký token);
//     theo AppModule, NHƯNG BỎ TokenBucketGuard, FeatureFlagGuard, CsrfGuard.
//     An toàn vì: JwtAuthGuard chạy đầu tiên (ADR-001) nên 401 của nó đến
//     trước mọi guard bị bỏ; request là GET (CsrfGuard không áp); và --kiem so
//     với golden sống cùng route products-detail-401-no-token. Phần còn lại:
//     APP_FILTER HttpExceptionFilter, APP_INTERCEPTOR
//     TransformInterceptor + LoggingInterceptor, APP_GUARD JwtAuthGuard +
//     RateLimitGuard, middleware CorrelationId/DrainTracker/HttpMetrics
//     forRoutes('*'); như main.ts: enableCors, setGlobalPrefix('api/v1'),
//     trust proxy, apiHelmet, cookieParser, ValidationPipe.
//   - GIẢ: RedisService (Map; đủ hai lệnh GET của guard và pipeline của
//     RateLimitGuard, ghi lại vết lệnh), một controller giả ở
//     GET /api/v1/products/:idOrSlug (guard toàn cục chạy TRƯỚC handler, nên
//     controller thật không đổi được 401), ConfigService, logger winston.
// Probe KHÔNG nối Redis, Postgres hay Nest thật nào; không in, không ghi token.
//
// Ba chế độ:
//   (không tham số)      In bằng chứng: mọi ca (đối chứng và hai trạng thái
//                        golden) với status, thân, vết lệnh Redis; chạy cả
//                        --kiem. Exit 1 nếu có ca lệch kỳ vọng.
//   --chup <file.json>   file: {"muc": <mục requests.yaml>}. Dựng trạng thái
//                        `auth` của mục trong Redis giả, gửi GET path của mục
//                        với "Bearer <tok>". In MỘT dòng JSON cuối:
//                        {"status", "headers": [[tên, giá trị]…], "body": <thân
//                        thô>, "vetRedis": [lệnh, sid thay bằng <sid>]}. Status
//                        khác 401 hay vết lệnh khác kỳ vọng ⇒ exit 1.
//   --kiem               KIỂM ĐỘ TRUNG THỰC: ba ca mà Nest sống đã chụp
//                        (products-detail-401-no-token, authn-401-bad-token,
//                        authn-401-session-revoked trong $GOLDEN_DIR/responses)
//                        phải ra đúng status, mọi header không volatile và
//                        thân; phiên hợp lệ phải qua guard (200). Lệch ⇒ exit 1.
// capture-golden.sh chạy --kiem một lần trước khi ghi golden probe authn nào.
//
// Chạy (từ gốc repo Go): node scripts/probe/p-authn-blocklist.mjs
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// GOLDEN_DIR (mặc định test/golden), PROBE_NEST_LOG=1 để bật log của Nest.
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { createRequire } from 'node:module';
import { isDeepStrictEqual } from 'node:util';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GOLDEN_DIR = path.resolve(process.env.GOLDEN_DIR ?? 'test/golden');

// require dùng CHUNG node_modules với dist (cùng instance @nestjs/common, nên
// token DI và instanceof UnauthorizedException khớp nhau).
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));

req('reflect-metadata');
const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
const { Module, Controller, Get, Param, ValidationPipe } = req('@nestjs/common');
const { ConfigService } = req('@nestjs/config');
const { JwtService } = req('@nestjs/jwt');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const cookieParser = req('cookie-parser');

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

// FRONTEND_URL của môi trường đã chụp golden sống (access-control-allow-origin).
const FRONTEND_URL = 'http://localhost:3000';
// Path của golden sống products-detail-401-no-token: UUID hợp lệ, không tồn tại.
const PATH_SP = '/api/v1/products/00000000-0000-0000-0000-000000000000';

// Đúng tập VOLATILE của scripts/capture-golden.sh.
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
// Redis giả: Map + vết lệnh. ioredis trả null cho key vắng, chuỗi (kể cả "")
// cho key có.

const kho = new Map();
const vet = [];

function pipelineGia() {
  // RateLimitGuard (chỉ chạy khi JwtAuthGuard cho qua): như Redis rỗng.
  const p = {
    zremrangebyscore: () => p,
    zcard: () => p,
    zadd: () => p,
    expire: () => p,
    exec: async () => {
      vet.push('PIPELINE zremrangebyscore,zcard,zadd,expire');
      return [
        [null, 0],
        [null, 0],
        [null, 1],
        [null, 1],
      ];
    },
  };
  return p;
}

const redisGia = {
  getClient: () => ({
    get: async (k) => {
      vet.push(`GET ${k}`);
      return kho.has(k) ? kho.get(k) : null;
    },
    pipeline: pipelineGia,
  }),
};

const configGia = {
  get: () => undefined, // RateLimitGuard/LoggingInterceptor rơi về mặc định
  getOrThrow: (k) => {
    throw new Error(`probe: ConfigService giả không có ${k}`);
  },
};

const nhatKy = [];
const winstonGia = {
  error: (message, meta) => nhatKy.push({ level: 'error', message, meta }),
  warn: (message, meta) => nhatKy.push({ level: 'warn', message, meta }),
  info: (message, meta) => nhatKy.push({ level: 'info', message, meta }),
  log: (level, message, meta) => nhatKy.push({ level, message, meta }),
};

// Secret ngẫu nhiên của lượt chạy: guard verify bằng chính JwtService này.
const jwt = new JwtService({ secret: crypto.randomBytes(32).toString('hex') });

// ---------------------------------------------------------------------------
// App tối giản

class ProductGiaController {
  chiTiet(idOrSlug) {
    return { idOrSlug };
  }
}
Controller('products')(ProductGiaController);
Get(':idOrSlug')(
  ProductGiaController.prototype,
  'chiTiet',
  Object.getOwnPropertyDescriptor(ProductGiaController.prototype, 'chiTiet'),
);
Param('idOrSlug')(ProductGiaController.prototype, 'chiTiet', 0);

class ProbeAuthnModule {
  configure(consumer) {
    // Như AppModule.configure (app.module.ts:138-140).
    consumer.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*');
  }
}
Module({
  controllers: [ProductGiaController],
  providers: [
    { provide: RedisService, useValue: redisGia },
    { provide: ConfigService, useValue: configGia },
    { provide: JwtService, useValue: jwt },
    { provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia },
    LifecycleMetrics,
    DrainTracker,
    // Như AppModule.providers (app.module.ts:128-135), cùng thứ tự.
    { provide: APP_FILTER, useClass: HttpExceptionFilter },
    { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
    { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
    { provide: APP_GUARD, useClass: JwtAuthGuard },
    { provide: APP_GUARD, useClass: RateLimitGuard },
  ],
})(ProbeAuthnModule);

async function dungApp() {
  const app = await NestFactory.create(ProbeAuthnModule, {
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
// Trạng thái phiên

// Phiên đúng dạng Nest ghi (auth.service.ts generateTokens): 5 key, mốc ms.
function phienNest(sub) {
  const bay = Date.now();
  return JSON.stringify({ userId: sub, role: 'USER', createdAt: bay, lastAuthAt: bay, lastSeenAt: bay });
}

// Mỗi trạng thái: dựng Redis giả cho (sub, sid) và vết lệnh guard phải gửi.
const TRANG_THAI = {
  'phien-ok': {
    dung: (sub, sid) => kho.set(`session:${sid}`, phienNest(sub)),
    vet: ['GET session:<sid>', 'GET blocklist:sid:<sid>', 'PIPELINE zremrangebyscore,zcard,zadd,expire'],
  },
  'phien-vang': { dung: () => {}, vet: ['GET session:<sid>'] },
  'golden-blocklist': {
    dung: (sub, sid) => {
      kho.set(`session:${sid}`, phienNest(sub));
      kho.set(`blocklist:sid:${sid}`, '1'); // giá trị revokeSession ghi (auth.service.ts:275)
    },
    vet: ['GET session:<sid>', 'GET blocklist:sid:<sid>'],
  },
  'golden-phien-rong': { dung: (_sub, sid) => kho.set(`session:${sid}`, ''), vet: ['GET session:<sid>'] },
  // Đối chứng (không thành golden): blocklist có mà giá trị "" — `if
  // (isBlocked)` cũng là kiểm truthy, nên guard cho qua.
  'blocklist-rong': {
    dung: (sub, sid) => {
      kho.set(`session:${sid}`, phienNest(sub));
      kho.set(`blocklist:sid:${sid}`, '');
    },
    vet: ['GET session:<sid>', 'GET blocklist:sid:<sid>', 'PIPELINE zremrangebyscore,zcard,zadd,expire'],
  },
};

// Gửi đúng path thô (node:http không chuẩn hoá), không pool kết nối.
function goi(port, duong, headers) {
  return new Promise((resolve, reject) => {
    const r = http.request({ host: '127.0.0.1', port, method: 'GET', path: duong, headers, agent: false }, (res) => {
      const manh = [];
      res.on('data', (c) => manh.push(c));
      res.on('end', () => {
        const hs = [];
        for (let i = 0; i < res.rawHeaders.length; i += 2) hs.push([res.rawHeaders[i], res.rawHeaders[i + 1]]);
        resolve({ status: res.statusCode, headers: hs, body: Buffer.concat(manh).toString('utf8') });
      });
    });
    r.on('error', reject);
    r.end();
  });
}

// Chạy MỘT ca: Redis giả trắng, dựng trạng thái, gửi request. authz:
// 'khong' (không header), 'rac' (token hỏng như golden authn-401-bad-token)
// hay 'ky' (token access hợp lệ do probe ký cho sid mới).
async function chayCa(port, duong, authz, trangThai) {
  kho.clear();
  vet.length = 0;
  nhatKy.length = 0;
  const sub = crypto.randomUUID();
  const sid = crypto.randomUUID();
  const headers = {};
  if (authz === 'rac') headers.Authorization = 'Bearer this-is-not-a-valid-jwt';
  if (authz === 'ky') {
    // Đúng claim access token của Nest (auth.service.ts generateTokens).
    const tok = await jwt.signAsync({ sub, role: 'USER', sid, tokenType: 'access' }, { expiresIn: '15m' });
    headers.Authorization = `Bearer ${tok}`;
  }
  if (trangThai) TRANG_THAI[trangThai].dung(sub, sid);
  const r = await goi(port, duong, headers);
  return { ...r, vetRedis: vet.map((l) => l.split(sid).join('<sid>')) };
}

function headerOnDinh(ds) {
  const m = {};
  for (const [k, v] of ds) {
    const lk = k.toLowerCase();
    if (!VOLATILE.has(lk)) m[lk] = v;
  }
  return m;
}

function soVoiGolden(got, id) {
  const g = JSON.parse(fs.readFileSync(path.join(GOLDEN_DIR, 'responses', `${id}.json`), 'utf8'));
  const lech = [];
  if (got.status !== g.status) lech.push(`status ${got.status} ≠ ${g.status}`);
  const h = headerOnDinh(got.headers);
  for (const k of [...new Set([...Object.keys(h), ...Object.keys(g.headers)])].sort()) {
    if (h[k] !== g.headers[k]) lech.push(`header ${k}: ${JSON.stringify(h[k])} ≠ ${JSON.stringify(g.headers[k])}`);
  }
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
  return lech;
}

// Các ca --kiem: ca Nest sống đã chụp (so golden), cộng phiên hợp lệ phải qua.
const CA_KIEM = [
  { id: 'khong-token', authz: 'khong', golden: 'products-detail-401-no-token' },
  { id: 'token-rac', authz: 'rac', golden: 'authn-401-bad-token' },
  { id: 'phien-vang', authz: 'ky', trangThai: 'phien-vang', golden: 'authn-401-session-revoked' },
  { id: 'phien-ok', authz: 'ky', trangThai: 'phien-ok', status: 200 },
];

async function kiem(port) {
  let hong = 0;
  for (const ca of CA_KIEM) {
    const got = await chayCa(port, PATH_SP, ca.authz, ca.trangThai);
    const lech = ca.golden ? soVoiGolden(got, ca.golden) : got.status === ca.status ? [] : [`status ${got.status} ≠ ${ca.status}`];
    if (ca.trangThai && !isDeepStrictEqual(got.vetRedis, TRANG_THAI[ca.trangThai].vet)) {
      lech.push(`vết Redis ${JSON.stringify(got.vetRedis)} ≠ ${JSON.stringify(TRANG_THAI[ca.trangThai].vet)}`);
    }
    console.log(`${lech.length === 0 ? 'KHỚP' : 'LỆCH'}  ${ca.id}${ca.golden ? ` so với golden ${ca.golden}` : ` (muốn ${ca.status})`}`);
    for (const l of lech) console.log(`      ${l}`);
    if (lech.length > 0) hong++;
  }
  return hong;
}

// --chup: một mục probe authn-blocklist.
async function chup(port, muc) {
  const tt = TRANG_THAI[muc.auth];
  if (!['golden-blocklist', 'golden-phien-rong'].includes(muc.auth) || !tt) {
    throw new Error(`mục ${muc.id}: auth ${JSON.stringify(muc.auth)} không phải trạng thái phiên của probe này`);
  }
  if ((muc.method ?? 'GET') !== 'GET') throw new Error(`mục ${muc.id}: chỉ chụp GET`);
  const kq = await chayCa(port, muc.path, 'ky', muc.auth);
  const loi = [];
  if (kq.status !== 401) loi.push(`status ${kq.status}, muốn 401 (guard phải chặn trước handler)`);
  if (!isDeepStrictEqual(kq.vetRedis, tt.vet)) loi.push(`vết Redis ${JSON.stringify(kq.vetRedis)} ≠ ${JSON.stringify(tt.vet)}`);
  return { kq, loi };
}

// Chế độ không tham số: bằng chứng cho báo cáo.
const CA_BANG_CHUNG = [
  { id: 'golden-blocklist', moTa: 'session:<sid> 5 key + blocklist:sid:<sid> = "1"' },
  { id: 'golden-phien-rong', moTa: 'session:<sid> = "" (không blocklist)' },
  { id: 'blocklist-rong', moTa: 'đối chứng: session:<sid> 5 key + blocklist:sid:<sid> = ""', status: 200 },
];

async function bangChung(port) {
  let hong = 0;
  for (const ca of CA_BANG_CHUNG) {
    const kq = await chayCa(port, PATH_SP, 'ky', ca.id);
    const tt = TRANG_THAI[ca.id];
    const ok = kq.status === (ca.status ?? 401) && isDeepStrictEqual(kq.vetRedis, tt.vet);
    console.log(`=== ${ca.id}: ${ca.moTa}`);
    console.log(`GET ${PATH_SP} (Bearer <access ký cho sid>) -> ${kq.status}`);
    console.log(`  body: ${kq.body}`);
    console.log(`  Redis: ${kq.vetRedis.join(' ; ')}`);
    console.log(`  ${ok ? 'đúng kỳ vọng' : 'LỆCH kỳ vọng'}\n`);
    if (!ok) hong++;
  }
  return hong;
}

// ---------------------------------------------------------------------------

async function main() {
  const ts = process.argv.slice(2);
  const iChup = ts.indexOf('--chup');
  const cheDoKiem = ts.includes('--kiem');
  if ((iChup >= 0 && (cheDoKiem || !ts[iChup + 1])) || ts.some((t, i) => !['--chup', '--kiem'].includes(t) && (iChup < 0 || i !== iChup + 1))) {
    console.error('dùng: p-authn-blocklist.mjs [--chup <file.json> | --kiem]');
    process.exit(2);
  }
  const app = await dungApp();
  const port = app.getHttpServer().address().port;
  let ma = 0;
  try {
    if (iChup >= 0) {
      const { muc } = JSON.parse(fs.readFileSync(ts[iChup + 1], 'utf8'));
      const { kq, loi } = await chup(port, muc);
      if (loi.length > 0) {
        for (const l of loi) console.error(`LỖI mục ${muc.id}: ${l}`);
        ma = 1;
      } else {
        process.stdout.write(JSON.stringify(kq) + '\n');
      }
    } else {
      console.log(`backend: ${NEST_BACKEND}\n`);
      let hong = 0;
      if (!cheDoKiem) hong += await bangChung(port);
      hong += await kiem(port);
      if (hong > 0) {
        console.log(`\n${hong} ca LỆCH: app tối giản chưa trung thực hay dist đổi hành vi — không được ghi golden.`);
        ma = 1;
      } else {
        console.log('\nKHỚP: app tối giản cho đúng response của mọi ca Nest sống đã chụp.');
      }
    }
  } finally {
    await app.close();
  }
  process.exit(ma);
}

main().catch((e) => {
  console.error('FATAL', e);
  process.exit(1);
});
