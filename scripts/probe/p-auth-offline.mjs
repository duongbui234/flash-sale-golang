#!/usr/bin/env node
// scripts/probe/p-auth-offline.mjs
//
// SP2 lát 2a, Task 11 (spec SP2 §10.2(b) "Golden offline", §11.5 bảng "Golden
// offline"; A2, A13, A27, A42, A43; hợp đồng 2a §2 "Task 11"): app NestJS
// OFFLINE cho golden của POST /api/v1/auth/refresh, /auth/logout mà Nest sống
// không cho chụp — refresh/logout thành công, dùng lại, sau logout, user bị xoá,
// đuổi phiên, perms vắng, phiên lạ, 429, production. scripts/capture-golden.sh
// gọi probe này cho mục `probe: auth-offline`; golden ghi
// "nguon": "probe:p-auth-offline". Mở rộng từ KS2 bang-chung/phien-token/
// nest-offline.cjs (AuthService thật, đồng hồ và uuid cố định) và
// dang-nhap/auth-app-offline.mjs (app tối giản quanh AuthController).
//
// Cách dựng (mẫu scripts/probe/p-search-offline.mjs; mọi class nạp từ
// backend/dist và node_modules của repo NestJS — KHÔNG sửa repo đó):
//   - THẬT: AuthController, AuthService, CsrfService, AuditService,
//     UserAnonymizationService; AuthzService (KHÔNG onModuleInit: mặt tiền chỉ
//     mượn getPermissionsForRole, enforcePermission); 5 APP_GUARD theo thứ tự
//     ADR-001 — JwtAuthGuard, RateLimitGuard, TokenBucketGuard (+
//     TokenBucketRedisStore, Lua thật), FeatureFlagGuard, CsrfGuard; PoliciesGuard
//     (route anonymize); ValidationPipe như main.ts; APP_FILTER
//     HttpExceptionFilter, APP_INTERCEPTOR TransformInterceptor +
//     LoggingInterceptor; middleware CorrelationId/DrainTracker/HttpMetrics
//     forRoutes('*'); enableCors, setGlobalPrefix('api/v1'), trust proxy 1,
//     apiHelmet, cookieParser; body-parser mặc định của Nest. JwtModule với
//     secret CI công khai. Không cron, không consumer, không Swagger.
//   - Prisma: PrismaService THẬT trên DATABASE TEST — PROBE_DATABASE_URL (Go dựng
//     bằng test/testdb + NapSeed: tên database phải là schema_selftest_<12 hex>),
//     hoặc, vắng biến đó, probe tự dựng một database cùng luật testdb
//     (CREATE DATABASE schema_selftest_<12 hex> TEMPLATE template0 trên
//     DIRECT_URL; db/schema.sql, test/testdb/seed/rbac.sql, auth-seed.sql) và
//     DROP khi xong. Không bao giờ chạm DB dev. Đầu mỗi mục nạp lại
//     auth-seed.sql (idempotent: dòng bị xoá hay sửa về đúng seed) rồi đặt
//     password của mọi tài khoản seed là bcrypt (cost 10) của một mật khẩu ngẫu
//     nhiên của lượt chạy (không in, không ghi).
//   - Redis: ioredis THẬT vào DB 15 (REDIS_HOST/PORT/PASSWORD; bỏ qua REDIS_DB).
//     Client của app được bọc sendCommand: ghi MỌI lệnh (kể cả lệnh trong
//     pipeline) của request đích, tên viết hoa, tham số String(x). FLUSHDB đầu
//     mỗi mục, sau khi CLIENT INFO của chính kết nối đó có db=15. Mọi người
//     dùng DB 15 đi dưới CÙNG khoá file os.tmpdir()/flash-sale-golang-redis-db15.lock
//     (test/testredis.DuongDanKhoa): bên gọi giữ khoá thì đặt
//     PROBE_KHOA_DB15=da-giu; không thì probe tự chạy lại chính nó dưới
//     `flock <khoá>`.
//   - Đồng hồ: Date toàn cục thay bằng đồng hồ ảo — Date.now() và new Date()
//     không tham số trả msAo (đứng yên trong một request; Prisma ghi created_at
//     theo nó). crypto.randomUUID (sid) và crypto.randomBytes(32) (XSRF) lấy từ
//     hàng đợi của bước đang chạy; request đích phải dùng ĐÚNG hết hangDoi của
//     mục, không thiếu không thừa. Mọi request gửi X-Correlation-ID, nên
//     randomUUID chỉ cấp sid.
//   - Secret: chỉ chạy với secret CI công khai của .github/workflows/ci.yml
//     (JWT_SECRET=ci-secret, JWT_REFRESH_SECRET=ci-refresh-secret), không bao
//     giờ secret dev. NODE_ENV=production chỉ cho mục auth-off-prod-* (cookie
//     Secure); mục khác cần NODE_ENV khác production.
//
// Các chế độ (Task 11: --chup, --kiem; Task 12: --dua, --phuc-vu):
//   --chup <file.json>   file: {"muc": <mục probe auth-offline của requests.yaml>}.
//                        Chạy các bước `truoc`, dump Redis (redisTruoc), rồi gửi
//                        request đích (token dựng từ `token`, ký HMAC bằng secret
//                        CI). In MỘT dòng JSON cuối: {"status", "headers": [[tên,
//                        giá trị]…] (Set-Cookie thay bằng chỗ giữ), "body": thân
//                        đã thay JWT bằng {"$jwt":{header,payload,sha256}},
//                        "thanSha256", "setCookie": [CookieChuan], "vetRedis",
//                        "redisTruoc", "dbTruoc", "redisSau", "audit",
//                        "tokenSha256", "tokenKhopBuoc", "buocTruoc"}. Hỏng (bước
//                        login không 201, hàng đợi lệch, token.sha256 lệch) ⇒
//                        exit 1.
//   --kiem [--route refresh,logout,chung]
//                        KIỂM ĐỘ TRUNG THỰC: replay mọi golden SỐNG auth-* (không
//                        probe) của $GOLDEN_DIR/responses qua app offline — thân
//                        theo luật ThanByte, Content-Type application/json chỉ
//                        khi headers chưa khai (mọi hoa/thường), X-Forwarded-For
//                        của golden; golden `auth: golden` thì login ở app
//                        offline rồi gửi Bearer — phải ra đúng status, mọi
//                        header không volatile và thân. Mỗi route refresh,
//                        logout cần ≥ 3 golden sống. Lệch hay thiếu ⇒ exit 1.
// capture-golden.sh chạy --kiem một lần trước khi ghi golden auth-off-* nào.
//   --dua <file.json>    ORACLE RACE NB-031 (spec SP2 §10.1 "vết race NB-031",
//                        §5.4; KS2 PT-C3, DN-C3): file {"ten", "nhanh",
//                        "xenKe": ["A:2","B:*","A:*"]}. Login (HTTP, đồng hồ
//                        ảo MS_LOGIN_DUA) phát R0, rồi HAI lời gọi
//                        AuthService.refreshTokens(R0) THẬT ở MS_DUA (khác giây
//                        login) — luồng A và B, mỗi luồng trong RequestContext
//                        riêng. Mọi lệnh Redis của hai luồng bị GIỮ ở
//                        sendCommand tới lượt: mỗi đoạn "L:n" cho luồng L chạy
//                        n lệnh ("*": tới khi xong), rồi chờ L dừng ở lệnh kế
//                        (hay xong) trước khi sang đoạn sau — nên SQL và audit
//                        giữa hai lệnh cũng rơi đúng chỗ. In MỘT dòng JSON:
//                        {"ten", "nhanh", "xenKe", "dongHoLogin", "dongHo",
//                        "cookie": {header, payload, sha256} (R0 dựng lại được
//                        bằng secret CI), "nguon", "redisTruoc", "ketQua":
//                        {A, B}, "vet": [{luong, lenh, traVe}], "audit":
//                        [{luong, …}], "redisSau", "sau": {accessThang}} —
//                        sau = JwtAuthGuard THẬT trên access của bên thắng.
//                        Đoạn hết mà còn luồng dở ⇒ exit 1.
//                        internal/iam/auth/testdata/dua-nb031.jsonl là output
//                        của chế độ này (một dòng mỗi ca).
//   --phuc-vu <cổng> --dieu-khien <cổng>
//                        APP CHO AUTHDIFF (spec SP2 §10.4, A44; hợp đồng 2a §2
//                        "Task 12"): app nghe 127.0.0.1:<cổng>, cổng điều khiển
//                        riêng nghe 127.0.0.1:<cổng điều khiển> (0 ⇒ hệ điều
//                        hành chọn). Sẵn sàng thì in MỘT dòng {"sanSang":true,
//                        "cong":…, "congDieuKhien":…}. Điều khiển (JSON):
//                          POST /__dieu-khien/dong-ho {"ms": n}  đặt đồng hồ ảo;
//                          POST /__dieu-khien/hang-doi {"uuid": […], "hex32": […]}
//                            thay hàng đợi;
//                          POST /__dieu-khien/xoa  chờ audit, kiểm db=15 rồi
//                            FLUSHDB, nạp lại seed + mật khẩu, xoá vết và hàng đợi;
//                          GET /__dieu-khien/vet  chờ audit, trả {"vet": [lệnh…],
//                            "hangDoi": {"uuid", "hex32" còn lại, "loi"}} rồi xoá
//                            vết và lỗi hàng đợi.
//                        Vết ghi MỌI lệnh của client app. Hàng đợi rỗng mặc định:
//                        lấy quá thì ghi lỗi (randomUUID, randomBytes(32) không
//                        được rơi về ngẫu nhiên thật mà không ai biết). Dừng khi
//                        stdin đóng hay nhận SIGTERM/SIGINT.
//
// Không in, không ghi token, cookie, mật khẩu hay hash: thân, Set-Cookie và
// token ra ngoài đều ở dạng {header, payload, sha256}; vết và dump Redis chỉ có
// sha256 của refresh token (Nest không lưu token thô).
//
// Chạy (từ gốc repo Go; Node v24.15.0, backend đã build, .env đã nạp cho
// DIRECT_URL/REDIS_*):
//   JWT_SECRET=ci-secret JWT_REFRESH_SECRET=ci-refresh-secret NODE_ENV=development \
//     node scripts/probe/p-auth-offline.mjs --kiem
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// GOLDEN_DIR (mặc định test/golden), PROBE_DATABASE_URL, PROBE_NEST_LOG=1,
// PROBE_MAT_KHAU (authdiff: cùng mật khẩu của lượt cho app N và app G).
'use strict';

import { AsyncLocalStorage } from 'node:async_hooks';
import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { isDeepStrictEqual } from 'node:util';

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) {
  console.error(`p-auth-offline: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(2);
}

// Khoá file chung của Redis DB 15 (test/testredis.DuongDanKhoa).
const DUONG_KHOA = path.join(os.tmpdir(), 'flash-sale-golang-redis-db15.lock');
if (process.env.PROBE_KHOA_DB15 !== 'da-giu') {
  const r = spawnSync('flock', [DUONG_KHOA, process.execPath, ...process.argv.slice(1)], {
    stdio: 'inherit',
    env: { ...process.env, PROBE_KHOA_DB15: 'da-giu' },
  });
  if (r.error) console.error(`p-auth-offline: không chạy được flock ${DUONG_KHOA}: ${r.error.message}`);
  process.exit(r.status ?? 1);
}

const KHOA_ACCESS = 'ci-secret';
const KHOA_REFRESH = 'ci-refresh-secret';
// Secret của token.ky = "khac": không phải secret của server. Cùng chuỗi với
// golden.KhoaKyKhac (test/golden/authoffline.go).
const KHOA_KY_KHAC = 'khoa-khac-golden-offline-sp2a';
if (process.env.JWT_SECRET !== KHOA_ACCESS || process.env.JWT_REFRESH_SECRET !== KHOA_REFRESH) {
  console.error(
    'p-auth-offline: chỉ chạy với secret CI công khai (JWT_SECRET=ci-secret, ' +
      'JWT_REFRESH_SECRET=ci-refresh-secret) — không dùng secret dev',
  );
  process.exit(2);
}

const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GOLDEN_DIR = path.resolve(process.env.GOLDEN_DIR ?? path.join(REPO_GO, 'test', 'golden'));
const FILE_SCHEMA = path.join(REPO_GO, 'db', 'schema.sql');
const DIR_SEED = path.join(REPO_GO, 'test', 'testdb', 'seed');
const MAU_TEN_DB = /^schema_selftest_[0-9a-f]{12}$/;

// ---------------------------------------------------------------------------
// Đồng hồ ảo và hàng đợi — đặt TRƯỚC khi nạp Nest.

const DateThat = Date;
let msAo = DateThat.now();
globalThis.Date = new Proxy(DateThat, {
  construct(dich, ts, moi) {
    return Reflect.construct(dich, ts.length === 0 ? [msAo] : ts, moi);
  },
  apply() {
    return new DateThat(msAo).toString();
  },
  get(dich, k, nhan) {
    return k === 'now' ? () => msAo : Reflect.get(dich, k, nhan);
  },
});

const randomUUIDThat = crypto.randomUUID;
const randomBytesThat = crypto.randomBytes;
// hang: null ⇒ không cấp (giá trị thật); {uuid: [], hex32: [], loi: []} ⇒ cấp
// từ hàng đợi; hết hàng ⇒ ghi lỗi và trả giá trị thật (bước dựng thì không
// sao, request đích thì --chup hỏng).
let hang = null;
crypto.randomUUID = function (...a) {
  if (hang) {
    if (hang.uuid.length > 0) return hang.uuid.shift();
    hang.loi.push('randomUUID gọi khi hàng đợi uuid đã hết');
  }
  return randomUUIDThat.apply(crypto, a);
};
crypto.randomBytes = function (n, cb) {
  if (n === 32 && typeof cb !== 'function' && hang) {
    if (hang.hex32.length > 0) return Buffer.from(hang.hex32.shift(), 'hex');
    hang.loi.push('randomBytes(32) gọi khi hàng đợi hex32 đã hết');
  }
  return randomBytesThat.call(crypto, n, cb);
};

// ---------------------------------------------------------------------------
// Nest

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));

req('reflect-metadata');
const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
const { Module, ValidationPipe } = req('@nestjs/common');
const { ConfigService } = req('@nestjs/config');
const { JwtModule, JwtService } = req('@nestjs/jwt');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const cookieParser = req('cookie-parser');
const Redis = req('ioredis').default;
const bcrypt = req('bcrypt');
const pg = createRequire(req.resolve('@prisma/adapter-pg'))('pg');

const { AuthController } = dist('modules/auth/auth.controller.js');
const { AuthService } = dist('modules/auth/auth.service.js');
const { UserAnonymizationService } = dist('modules/auth/services/user-anonymization.service.js');
const { AuthzService } = dist('modules/authz/authz.service.js');
const { CsrfService } = dist('common/csrf/csrf.service.js');
const { CsrfGuard } = dist('common/csrf/csrf.guard.js');
const { AuditService } = dist('core/audit/audit.service.js');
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
const { RequestContext } = dist('common/middleware/request-context.js');
const { apiHelmet } = dist('common/middleware/security-headers.js');
const { DrainTrackerMiddleware } = dist('lifecycle/drain-tracker.middleware.js');
const { DrainTracker } = dist('lifecycle/drain-tracker.service.js');
const { LifecycleMetrics } = dist('lifecycle/lifecycle.metrics.js');
const { HttpMetricsMiddleware } = dist('observability/http-metrics.middleware.js');

// FRONTEND_URL của môi trường chụp golden sống (access-control-allow-origin).
const FRONTEND_URL = 'http://localhost:3000';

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

// Tài khoản của test/testdb/seed/auth-seed.sql.
const EMAIL_SEED = [
  ...Array.from({ length: 30 }, (_, i) => `user_0499${41 + i}@flashsale.com`),
  'sp2-seller@flashsale.test',
  'sp2-admin@flashsale.test',
];
// Mật khẩu của lượt chạy: qua LoginDto (≥ 8 ký tự trong [A-Za-z0-9@$!%*?&], có
// chữ và số) — chữ "P", 32 hex, số "1"; hay PROBE_MAT_KHAU (authdiff sinh ngẫu
// nhiên mỗi lượt và đưa cùng giá trị cho app N và app G, để bước login của hai
// lượt gửi cùng byte). Không in, không ghi.
const MAU_MAT_KHAU = /^(?=.*[a-zA-Z])(?=.*\d)[A-Za-z\d@$!%*?&]{8,}$/;
const MAT_KHAU = process.env.PROBE_MAT_KHAU ?? 'P' + randomBytesThat.call(crypto, 16).toString('hex') + '1';
if (!MAU_MAT_KHAU.test(MAT_KHAU)) {
  console.error('p-auth-offline: PROBE_MAT_KHAU không qua LoginDto (≥ 8 ký tự [A-Za-z0-9@$!%*?&], có chữ và số)');
  process.exit(2);
}
const HASH_MAT_KHAU = bcrypt.hashSync(MAT_KHAU, 10);

// ---------------------------------------------------------------------------
// Database test

function urlCuaDB(goc, ten) {
  const u = new URL(goc);
  u.pathname = '/' + ten;
  return u.toString();
}

function tenDB(url) {
  return decodeURIComponent(new URL(url).pathname.replace(/^\//, ''));
}

async function voiClient(url, f) {
  const c = new pg.Client({ connectionString: url });
  await c.connect();
  try {
    return await f(c);
  } finally {
    await c.end();
  }
}

// Dựng database test như testdb.TaoDatabaseCoSchema + NapSeed(rbac.sql) +
// NapSeed(auth-seed.sql); trả {url, xoa}.
async function taoDBThu() {
  const goc = process.env.DIRECT_URL;
  if (!goc) throw new Error('thiếu DIRECT_URL (nạp .env) hoặc PROBE_DATABASE_URL');
  const ten = 'schema_selftest_' + randomBytesThat.call(crypto, 6).toString('hex');
  await voiClient(goc, (c) => c.query(`CREATE DATABASE ${ten} TEMPLATE template0`));
  const url = urlCuaDB(goc, ten);
  await voiClient(url, async (c) => {
    await c.query('SET check_function_bodies = off');
    await c.query(fs.readFileSync(FILE_SCHEMA, 'utf8'));
    await c.query(fs.readFileSync(path.join(DIR_SEED, 'rbac.sql'), 'utf8'));
    await c.query(fs.readFileSync(path.join(DIR_SEED, 'auth-seed.sql'), 'utf8'));
  });
  return { url, xoa: () => voiClient(goc, (c) => c.query(`DROP DATABASE IF EXISTS ${ten} WITH (FORCE)`)) };
}

let poolDB = null;

// Đầu mỗi mục: nạp lại auth-seed.sql (idempotent) và đặt mật khẩu của lượt.
async function datLaiDB() {
  await poolDB.query(fs.readFileSync(path.join(DIR_SEED, 'auth-seed.sql'), 'utf8'));
  await poolDB.query('UPDATE iam.users SET password = $1 WHERE email = ANY($2::text[])', [HASH_MAT_KHAU, EMAIL_SEED]);
}

// Dòng audit của một correlation_id — cùng cột và thứ tự với authdiff.DocAudit.
async function docAudit(corr) {
  const { rows } = await poolDB.query(
    `SELECT user_id::text AS "userId", action, entity_type AS "entityType", entity_id AS "entityId",
       new_value::text AS nv, ip_address AS "ipAddress", user_agent AS "userAgent", correlation_id AS "correlationId",
       to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS "createdAt"
     FROM platform.audit_logs WHERE correlation_id = $1 ORDER BY created_at, id`,
    [corr],
  );
  return rows.map(({ nv, ...d }) => ({
    userId: d.userId,
    action: d.action,
    entityType: d.entityType,
    entityId: d.entityId,
    newValue: nv === null ? null : JSON.parse(nv),
    ipAddress: d.ipAddress,
    userAgent: d.userAgent,
    correlationId: d.correlationId,
    createdAt: d.createdAt,
  }));
}

// ---------------------------------------------------------------------------
// Redis DB 15

function tuyChonRedis() {
  if (!process.env.REDIS_HOST) throw new Error('thiếu REDIS_HOST (nạp .env)');
  if (process.env.REDIS_DB === '15') {
    // exit 2 (đối số/môi trường sai) ngay lúc nạp module: trước mọi kết nối.
    console.error('p-auth-offline: REDIS_DB = 15 trùng DB thử — không FLUSHDB DB của Nest/Go dev');
    process.exit(2);
  }
  return {
    host: process.env.REDIS_HOST,
    port: Number(process.env.REDIS_PORT || 6379),
    password: process.env.REDIS_PASSWORD || undefined,
    db: 15,
  };
}

const redisQuanTri = new Redis({ ...tuyChonRedis(), lazyConnect: true });
const redisApp = new Redis({ ...tuyChonRedis(), lazyConnect: true });

// Vết lệnh của client app: mọi lệnh (lệnh rời và lệnh của pipeline đều qua
// sendCommand) khi ghiVet bật.
let ghiVet = false;
const vet = [];
const sendCommandThat = redisApp.sendCommand;

function dongLenh(lenh) {
  return [String(lenh.name).toUpperCase(), ...lenh.args.map((x) => (Buffer.isBuffer(x) ? x.toString('utf8') : String(x)))];
}

// --dua: luồng (A/B) của lời gọi đang chạy, và bộ lập lịch giữ lệnh của luồng.
const alsDua = new AsyncLocalStorage();
let lapLich = null;

redisApp.sendCommand = function (lenh, ...a) {
  if (ghiVet && lenh && lenh.name) vet.push(dongLenh(lenh));
  const luong = lapLich && lenh && lenh.name ? alsDua.getStore() : undefined;
  if (luong) {
    // Command của ioredis tạo promise ngay khi dựng: trả nó bây giờ, gửi lệnh
    // thật khi bộ lập lịch cho tới lượt.
    lapLich.giu(luong, lenh, () => sendCommandThat.call(this, lenh, ...a));
    return lenh.promise;
  }
  return sendCommandThat.call(this, lenh, ...a);
};

async function kiemDB15(client) {
  const info = await client.call('CLIENT', 'INFO');
  if (!/(^| )db=15( |$)/.test(String(info).trim())) throw new Error(`kết nối Redis không ở DB 15: ${info}`);
}

async function flushDB15() {
  await kiemDB15(redisQuanTri);
  await kiemDB15(redisApp);
  await redisQuanTri.flushdb();
}

// Dump DB 15 — cùng dạng với authdiff.DumpRedis (KhoaRedis).
async function dumpRedis() {
  const keys = new Set();
  let con = '0';
  do {
    const [tiep, ds] = await redisQuanTri.scan(con, 'MATCH', '*', 'COUNT', 1000);
    con = tiep;
    for (const k of ds) keys.add(k);
  } while (con !== '0');
  const ra = [];
  for (const k of [...keys].sort()) {
    const kieu = await redisQuanTri.type(k);
    let giaTri;
    if (kieu === 'none') continue;
    if (kieu === 'string') giaTri = await redisQuanTri.get(k);
    else if (kieu === 'set') giaTri = await redisQuanTri.smembers(k);
    else if (kieu === 'list') giaTri = await redisQuanTri.lrange(k, 0, -1);
    else if (kieu === 'zset') {
      const phang = await redisQuanTri.zrange(k, 0, -1, 'WITHSCORES');
      giaTri = [];
      for (let i = 0; i < phang.length; i += 2) giaTri.push([phang[i], Number(phang[i + 1])]);
    } else if (kieu === 'hash') {
      const truong = await redisQuanTri.hkeys(k);
      const gt = truong.length ? await redisQuanTri.hmget(k, ...truong) : [];
      giaTri = truong.map((f, i) => [f, gt[i]]);
    } else throw new Error(`key ${k} kiểu ${kieu}: dump không đọc kiểu này`);
    const pttl = await redisQuanTri.pttl(k);
    ra.push({ key: k, kieu, giaTri, ttlMs: pttl < 0 ? -1 : pttl });
  }
  return ra;
}

// ---------------------------------------------------------------------------
// JWT và Set-Cookie — cùng luật với test/shadow/authdiff (BieuDienJWT,
// ChuanSetCookie).

const bam = (s) => crypto.createHash('sha256').update(s).digest('hex');
const MAU_PHAN_JWT = /^[A-Za-z0-9_-]*$/;

function giaiB64url(s) {
  if (s.length % 4 === 1) return null;
  return Buffer.from(s, 'base64url');
}

function tachJWT(s) {
  const phan = s.split('.');
  if (phan.length !== 3 || !phan[0] || !phan[1] || !phan.every((p) => MAU_PHAN_JWT.test(p))) return null;
  const hb = giaiB64url(phan[0]);
  const pb = giaiB64url(phan[1]);
  if (!hb || !pb) return null;
  let header, payload;
  try {
    header = JSON.parse(hb.toString('utf8'));
    payload = JSON.parse(pb.toString('utf8'));
  } catch {
    return null;
  }
  if (header === null || typeof header !== 'object' || Array.isArray(header) || typeof header.alg !== 'string') return null;
  return { header, payload };
}

function bieuDienJWT(v) {
  if (Array.isArray(v)) return v.map(bieuDienJWT);
  if (v !== null && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, bieuDienJWT(x)]));
  if (typeof v === 'string') {
    const t = tachJWT(v);
    if (t) return { $jwt: { header: t.header, payload: t.payload, sha256: bam(v) } };
  }
  return v;
}

function dangGiaTri(v) {
  if (v === '') return '';
  if (/^[0-9a-f]{64}$/.test(v)) return 'hex64:' + bam(v);
  const t = tachJWT(v);
  if (t) {
    const p = t.payload;
    const loai = p && typeof p === 'object' && typeof p.tokenType === 'string' ? p.tokenType : '?';
    return `jwt:${loai}:${bam(v)}`;
  }
  return 'khac:' + bam(v);
}

function chuanSetCookie(dong) {
  return dong.map((d) => {
    const phan = d.split(';');
    const i = phan[0].indexOf('=');
    const ten = i < 0 ? phan[0] : phan[0].slice(0, i);
    const gt = i < 0 ? '' : phan[0].slice(i + 1);
    return { ten: ten.trim(), giaTri: dangGiaTri(gt.trim()), thuocTinh: phan.slice(1).map((x) => x.trim()) };
  });
}

// Token của mục: header {"alg","typ":"JWT"}, payload theo thứ tự sub, role, sid,
// tokenType, iat, exp (rỗng/vắng ⇒ không có claim), HMAC theo alg — cùng byte
// với golden.TokenGia.HeaderPayload + testauth.KyTho.
function dungToken(t) {
  const secret = { access: KHOA_ACCESS, refresh: KHOA_REFRESH, khac: KHOA_KY_KHAC }[t.ky];
  const thuat = { HS256: 'sha256', HS384: 'sha384', HS512: 'sha512' }[t.alg];
  if (!secret || !thuat) throw new Error(`token: ky ${t.ky} / alg ${t.alg} không hợp lệ`);
  const payload = {};
  for (const k of ['sub', 'role', 'sid', 'tokenType']) if (t[k]) payload[k] = t[k];
  for (const k of ['iat', 'exp']) if (t[k] !== undefined && t[k] !== null) payload[k] = t[k];
  const tren =
    Buffer.from(JSON.stringify({ alg: t.alg, typ: 'JWT' })).toString('base64url') +
    '.' +
    Buffer.from(JSON.stringify(payload)).toString('base64url');
  return tren + '.' + crypto.createHmac(thuat, secret).update(tren).digest('base64url');
}

// ---------------------------------------------------------------------------
// App

const configGia = {
  get: (k) => ({ BCRYPT_ROUNDS: 10 })[k], // RateLimitGuard/LoggingInterceptor rơi về mặc định (100/60 s)
  getOrThrow: (k) => {
    if (k === 'JWT_REFRESH_SECRET') return KHOA_REFRESH;
    throw new Error(`probe: ConfigService giả không có ${k}`);
  },
};
const nhatKy = [];
const winstonGia = Object.fromEntries(
  ['error', 'warn', 'info', 'debug', 'verbose'].map((lv) => [lv, (message, meta) => nhatKy.push({ level: lv, message, meta })]),
);
winstonGia.log = (level, message, meta) => nhatKy.push({ level, message, meta });
const khongLam = { inc() {}, observe() {}, set() {}, startTimer: () => () => {} };

// Audit là fire-and-forget (AuditService.log không trả promise): PrismaService
// được bọc để giữ promise của auditLog.create, rồi chờ hết trước khi đọc dòng
// audit.
const choAudit = new Set();
let prismaThat = null;
function prismaBoc() {
  return new Proxy(prismaThat, {
    get(dich, k) {
      const v = Reflect.get(dich, k, dich);
      if (k === 'auditLog') {
        return new Proxy(v, {
          get(dl, m) {
            const f = Reflect.get(dl, m, dl);
            if (m !== 'create' || typeof f !== 'function') return typeof f === 'function' ? f.bind(dl) : f;
            return (...a) => {
              const luong = lapLich ? alsDua.getStore() : undefined;
              if (luong) lapLich.audit.push({ luong, ...dongAuditGoi(a[0]?.data ?? {}) });
              const p = f.apply(dl, a);
              const cho = Promise.resolve(p).then(
                () => {},
                () => {},
              );
              choAudit.add(cho);
              cho.finally(() => choAudit.delete(cho));
              return p;
            };
          },
        });
      }
      return typeof v === 'function' ? v.bind(dich) : v;
    },
  });
}

// AuthzService THẬT nhưng KHÔNG onModuleInit (đồng bộ RBAC lúc boot ghi DB):
// Nest gọi hook trên mọi provider, nên chỉ đưa ra mặt tiền hai method.
function authzMatTien() {
  const a = new AuthzService(prismaBoc(), { getClient: () => redisApp });
  return {
    getPermissionsForRole: (r) => a.getPermissionsForRole(r),
    enforcePermission: (r, p) => a.enforcePermission(r, p),
  };
}

async function dungApp(cong = 0) {
  class ProbeAuthModule {
    configure(consumer) {
      // Như AppModule.configure.
      consumer.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*');
    }
  }
  Module({
    imports: [JwtModule.register({ secret: KHOA_ACCESS, signOptions: {} })],
    controllers: [AuthController],
    providers: [
      AuthService,
      CsrfService,
      AuditService,
      UserAnonymizationService,
      { provide: AuthzService, useValue: authzMatTien() },
      { provide: PrismaService, useValue: prismaBoc() },
      { provide: RedisService, useValue: { getClient: () => redisApp } },
      { provide: ConfigService, useValue: configGia },
      { provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia },
      TokenBucketRedisStore,
      { provide: ThrottlerMetrics, useValue: { decisions: khongLam, redisFailures: khongLam, redisLatency: khongLam } },
      { provide: throttlerConfig.KEY, useValue: throttlerConfig() },
      {
        provide: FeatureFlagsService,
        useValue: {
          isEnabled: async () => {
            throw new Error('probe: route auth không có @FeatureFlag');
          },
        },
      },
      DrainTracker,
      LifecycleMetrics,
      // Như AppModule.providers, rồi APP_GUARD của ThrottlerModule,
      // FeatureFlagsModule, CsrfModule — thứ tự ADR-001.
      { provide: APP_FILTER, useClass: HttpExceptionFilter },
      { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
      { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
      { provide: APP_GUARD, useClass: JwtAuthGuard },
      { provide: APP_GUARD, useClass: RateLimitGuard },
      { provide: APP_GUARD, useClass: TokenBucketGuard },
      { provide: APP_GUARD, useClass: FeatureFlagGuard },
      { provide: APP_GUARD, useClass: CsrfGuard },
    ],
  })(ProbeAuthModule);

  const app = await NestFactory.create(ProbeAuthModule, {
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
  await app.listen(cong, '127.0.0.1');
  return app;
}

// Gửi đúng path thô, không pool kết nối; thân là Buffer hay null.
function goi(port, method, duong, headers, than) {
  return new Promise((resolve, reject) => {
    const r = http.request({ host: '127.0.0.1', port, method, path: duong, headers, agent: false }, (res) => {
      const manh = [];
      res.on('data', (c) => manh.push(c));
      res.on('end', () => {
        const hs = [];
        for (let i = 0; i < res.rawHeaders.length; i += 2) hs.push([res.rawHeaders[i], res.rawHeaders[i + 1]]);
        resolve({ status: res.statusCode, headers: hs, raw: Buffer.concat(manh) });
      });
    });
    r.on('error', reject);
    if (than) r.write(than);
    r.end();
  });
}

// Thân của mục theo luật golden.Request.ThanByte.
function thanByte(r) {
  if (r.bodyB64) return Buffer.from(r.bodyB64, 'base64');
  if (r.bodyLap) return Buffer.from(r.bodyLap.mau.repeat(r.bodyLap.lan), 'utf8');
  if (r.body) return Buffer.from(r.body, 'utf8');
  return null;
}

function coHeader(h, ten) {
  return Object.keys(h).some((k) => k.toLowerCase() === ten.toLowerCase());
}

// Giá trị header (tên không phân biệt hoa thường) của mục; undefined khi vắng.
function headerCua(muc, ten) {
  return Object.entries(muc.headers ?? {}).find(([k]) => k.toLowerCase() === ten.toLowerCase())?.[1];
}

function headerGui(r, than) {
  const h = { ...(r.headers ?? {}) };
  if (than && !coHeader(h, 'Content-Type')) h['Content-Type'] = 'application/json';
  if (than) h['Content-Length'] = String(than.length);
  return h;
}

function setCookieCua(res) {
  return res.headers.filter(([k]) => k.toLowerCase() === 'set-cookie').map(([, v]) => v);
}

function giaTriCookie(res, ten) {
  for (const d of setCookieCua(res)) {
    const dau = d.split(';')[0];
    if (dau.startsWith(ten + '=')) return dau.slice(ten.length + 1);
  }
  return undefined;
}

// ---------------------------------------------------------------------------
// --chup

function datHang(h) {
  hang = { uuid: [...(h?.uuid ?? [])], hex32: [...(h?.hex32 ?? [])], loi: [] };
}

// hex32 tất định cho bước dựng không khai hangDoi.hex32 (CSRF không trạng thái:
// giá trị không vào Redis).
function hexDung(i, n) {
  return bam(`p-auth-offline:truoc:${i}:${n}`);
}

// Bước phát phiên gần nhất (login, refresh 201): access trong thân, refresh và
// XSRF trong Set-Cookie — chỉ giữ trong bộ nhớ, không in.
function ghiPhat(tt, res, i) {
  tt.phat = {
    access: JSON.parse(res.raw.toString('utf8')).data.accessToken,
    refresh: giaTriCookie(res, 'refreshToken'),
    xsrf: giaTriCookie(res, 'XSRF-TOKEN'),
    buoc: i,
  };
  tt.daPhat.push(tt.phat);
}

async function chayBuoc(port, muc, buoc, i, tt) {
  const corr = `${headerCua(muc, 'X-Correlation-ID')}-truoc-${i}`;
  const xff = headerCua(muc, 'X-Forwarded-For');
  const hCoBan = { 'X-Correlation-ID': corr, ...(xff ? { 'X-Forwarded-For': xff } : {}) };
  const datDongHo = (dh) => {
    if (dh) tt.dongHo = dh;
    msAo = tt.dongHo;
  };
  if (buoc.login) {
    datDongHo(buoc.login.dongHo);
    datHang(buoc.login.hangDoi);
    if (hang.hex32.length === 0) hang.hex32.push(hexDung(i, 0));
    const than = Buffer.from(JSON.stringify({ email: buoc.login.email, password: MAT_KHAU }));
    const h = { ...hCoBan, 'Content-Type': 'application/json', 'Content-Length': String(than.length) };
    const res = await goi(port, 'POST', '/api/v1/auth/login', h, than);
    const loi = [...hang.loi, ...(hang.uuid.length || hang.hex32.length ? ['hàng đợi của bước login còn thừa'] : [])];
    hang = null;
    if (res.status !== 201 || loi.length) {
      throw new Error(`truoc[${i}] login ${buoc.login.email}: status ${res.status} ${loi.join('; ')}`);
    }
    ghiPhat(tt, res, i);
    return `login ${buoc.login.email} ${res.status}`;
  }
  if (buoc.refresh || buoc.logout) {
    const b = buoc.refresh ?? buoc.logout;
    datDongHo(b.dongHo);
    const dem = {};
    for (let n = 0; n < (b.lap || 1); n++) {
      const h = { ...hCoBan };
      if (buoc.refresh) {
        if (tt.phat?.refresh) h.Cookie = `refreshToken=${tt.phat.refresh}`;
        datHang({ hex32: [hexDung(i, n)] });
      } else {
        if (tt.phat?.access) h.Authorization = `Bearer ${tt.phat.access}`;
        if (!b.khongCSRF && tt.phat?.xsrf) {
          h.Cookie = `XSRF-TOKEN=${tt.phat.xsrf}`;
          h['X-XSRF-TOKEN'] = tt.phat.xsrf;
        }
        datHang({});
      }
      const res = await goi(port, 'POST', buoc.refresh ? '/api/v1/auth/refresh' : '/api/v1/auth/logout', h, null);
      hang = null;
      if (buoc.refresh && res.status === 201) ghiPhat(tt, res, i);
      dem[res.status] = (dem[res.status] ?? 0) + 1;
    }
    const tom = Object.entries(dem).map(([s, n]) => `${s}×${n}`).join(' ');
    return `${buoc.refresh ? 'refresh' : 'logout'}${b.khongCSRF ? ' khongCSRF' : ''} ${tom}`;
  }
  if (buoc.redisSet) {
    const s = buoc.redisSet;
    if (s.ex > 0) await redisQuanTri.set(s.key, s.value, 'EX', s.ex);
    else await redisQuanTri.set(s.key, s.value);
    return `redisSet ${s.key}`;
  }
  if (buoc.redisDel) {
    await redisQuanTri.del(buoc.redisDel.key);
    return `redisDel ${buoc.redisDel.key}`;
  }
  if (buoc.xoaUser) {
    const { rowCount } = await poolDB.query('DELETE FROM iam.users WHERE id = $1::uuid', [buoc.xoaUser.id]);
    if (rowCount !== 1) throw new Error(`truoc[${i}] xoaUser ${buoc.xoaUser.id}: xoá ${rowCount} dòng`);
    tt.dbTruoc.push(`xoaUser ${buoc.xoaUser.id}`);
    return `xoaUser ${buoc.xoaUser.id}`;
  }
  if (buoc.tienDongHo) {
    tt.dongHo += buoc.tienDongHo;
    return `tienDongHo ${buoc.tienDongHo}`;
  }
  throw new Error(`truoc[${i}]: bước rỗng`);
}

// NODE_ENV phải khớp tiền tố id: auth-off-prod-* ⇔ production. Lệch ⇒ exit 2.
// main() gọi trước khi dựng database/Redis, nên lệch không chạm I/O.
function kiemNodeEnvMuc(id) {
  const prod = String(id).startsWith('auth-off-prod-');
  if ((process.env.NODE_ENV === 'production') !== prod) {
    const ne = process.env.NODE_ENV ?? '';
    console.error(`p-auth-offline: mục ${id}: NODE_ENV=${ne} — chỉ mục auth-off-prod-* chạy với NODE_ENV=production`);
    process.exit(2);
  }
}

async function chup(port, muc) {
  const prod = String(muc.id).startsWith('auth-off-prod-');
  kiemNodeEnvMuc(muc.id);
  if (muc.probe !== 'auth-offline' || !(muc.dongHo > 0)) {
    throw new Error(`mục ${muc.id}: không phải mục probe auth-offline`);
  }
  await flushDB15();
  await datLaiDB();
  const tt = { dongHo: 0, phat: null, daPhat: [], dbTruoc: [] };
  const buocTruoc = [];
  for (const [i, b] of (muc.truoc ?? []).entries()) buocTruoc.push(await chayBuoc(port, muc, b, i, tt));
  await Promise.all([...choAudit]); // audit của bước dựng ghi xong trước request đích
  const redisTruoc = await dumpRedis();

  const than = thanByte(muc);
  const h = headerGui(muc, than);
  let tokenSha256 = null;
  let tokenKhopBuoc = null;
  if (muc.token) {
    const tok = dungToken(muc.token);
    tokenSha256 = bam(tok);
    if (muc.token.sha256 && muc.token.sha256 !== tokenSha256) {
      throw new Error(`mục ${muc.id}: token.sha256 khác token dựng lại`);
    }
    const khop = tt.daPhat.find((p) => p.access === tok || p.refresh === tok);
    tokenKhopBuoc = khop ? khop.buoc : null;
    if (muc.token.noi === 'cookie') h.Cookie = `refreshToken=${tok}`;
    else h.Authorization = `Bearer ${tok}`;
  }
  msAo = muc.dongHo;
  datHang(muc.hangDoi);
  vet.length = 0;
  ghiVet = true;
  let res;
  try {
    res = await goi(port, muc.method, muc.path, h, than);
  } finally {
    ghiVet = false;
  }
  const loiHang = [
    ...hang.loi,
    ...(hang.uuid.length ? [`thừa ${hang.uuid.length} uuid`] : []),
    ...(hang.hex32.length ? [`thừa ${hang.hex32.length} hex32`] : []),
  ];
  hang = null;
  if (loiHang.length) throw new Error(`mục ${muc.id}: hàng đợi của request đích lệch: ${loiHang.join('; ')}`);
  await Promise.all([...choAudit]);
  const vetRedis = vet.map((l) => [...l]);
  const redisSau = await dumpRedis();
  const audit = await docAudit(headerCua(muc, 'X-Correlation-ID'));

  const thanTho = res.raw.toString('utf8');
  let body = thanTho;
  try {
    body = JSON.stringify(bieuDienJWT(JSON.parse(thanTho)));
  } catch {
    // thân không phải JSON: giữ nguyên văn (không có JWT nào)
  }
  return {
    status: res.status,
    headers: res.headers.map(([k, v]) => [k, k.toLowerCase() === 'set-cookie' ? '<setCookie>' : v]),
    body,
    thanSha256: crypto.createHash('sha256').update(res.raw).digest('hex'),
    setCookie: chuanSetCookie(setCookieCua(res)),
    vetRedis,
    redisTruoc,
    dbTruoc: tt.dbTruoc,
    redisSau,
    audit,
    tokenSha256,
    tokenKhopBuoc,
    buocTruoc,
  };
}

// ---------------------------------------------------------------------------
// --kiem

function routeCua(p) {
  const duong = p.split('?')[0];
  if (duong === '/api/v1/auth/refresh') return 'refresh';
  if (duong === '/api/v1/auth/logout') return 'logout';
  return 'chung';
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
  const thanTho = got.raw.toString('utf8');
  if (g.bodyRaw !== null && g.bodyRaw !== undefined) {
    if (thanTho !== g.bodyRaw) lech.push(`body ${JSON.stringify(thanTho)} ≠ bodyRaw ${JSON.stringify(g.bodyRaw)}`);
  } else {
    let than;
    try {
      than = JSON.parse(thanTho);
    } catch {
      than = undefined;
    }
    if (!isDeepStrictEqual(than, g.body)) lech.push(`body ${thanTho} ≠ ${JSON.stringify(g.body)}`);
  }
  if (setCookieCua(got).length > 0) lech.push('response có Set-Cookie — golden sống không bao giờ có');
  return lech;
}

async function kiem(port, cacRoute) {
  const thuMuc = path.join(GOLDEN_DIR, 'responses');
  const theoRoute = Object.fromEntries(cacRoute.map((r) => [r, []]));
  for (const ten of fs.readdirSync(thuMuc).sort()) {
    if (!ten.startsWith('auth-') || !ten.endsWith('.json')) continue;
    const g = JSON.parse(fs.readFileSync(path.join(thuMuc, ten), 'utf8'));
    if (g.request.probe) continue;
    const r = routeCua(g.request.path);
    if (theoRoute[r]) theoRoute[r].push(g);
  }
  let hong = 0;
  for (const r of cacRoute) {
    const ds = theoRoute[r];
    if ((r === 'refresh' || r === 'logout') && ds.length < 3) {
      console.log(`THIẾU  ${r}: ${ds.length} golden sống, cần ≥ 3 để kiểm độ trung thực`);
      hong++;
      continue;
    }
    for (const g of ds) {
      const muc = g.request;
      await flushDB15();
      msAo = DateThat.now();
      const than = thanByte(muc);
      const h = headerGui(muc, than);
      if (muc.auth) {
        if (muc.auth !== 'golden') throw new Error(`golden ${muc.id}: auth ${muc.auth} không dựng được ở app offline`);
        const xff = headerCua(muc, 'X-Forwarded-For');
        const tl = Buffer.from(JSON.stringify({ email: EMAIL_SEED[0], password: MAT_KHAU }));
        const res = await goi(
          port,
          'POST',
          '/api/v1/auth/login',
          { 'Content-Type': 'application/json', 'Content-Length': String(tl.length), ...(xff ? { 'X-Forwarded-For': xff } : {}) },
          tl,
        );
        if (res.status !== 201) throw new Error(`golden ${muc.id}: login ở app offline ra ${res.status}`);
        h.Authorization = `Bearer ${JSON.parse(res.raw.toString('utf8')).data.accessToken}`;
      }
      const got = await goi(port, muc.method, muc.path, h, than);
      const lech = soVoiGolden(got, g);
      console.log(`${lech.length === 0 ? 'KHỚP' : 'LỆCH'}  ${r}  ${muc.id}`);
      for (const l of lech) console.log(`      ${l}`);
      if (lech.length > 0) hong++;
    }
  }
  await Promise.all([...choAudit]);
  return { hong, dem: Object.fromEntries(cacRoute.map((r) => [r, theoRoute[r].length])) };
}

// ---------------------------------------------------------------------------
// --dua

// Ca race: tài khoản, sid, XSRF của login, hai mốc đồng hồ (refresh khác giây
// login nên token của bên thắng khác byte R0 — NB-032 không xen vào).
const EMAIL_DUA = 'user_049970@flashsale.com';
const SID_DUA = '5b2c51d0-0000-4000-8000-0000000d0310';
const HEX_DUA = bam('p-auth-offline:dua:xsrf');
const XFF_DUA = '10.121.0.201';
const UA_DUA = 'p-auth-offline-dua';
const MS_LOGIN_DUA = 1791170430250;
const MS_DUA = MS_LOGIN_DUA + 1500;
const MAU_DOAN = /^([AB]):(\*|[1-9][0-9]*)$/;

// Cột audit mà AuditService.log đưa vào prisma.auditLog.create, theo dạng
// audit.Muc của Go (spec SP2 §4.5).
function dongAuditGoi(d) {
  return {
    action: d.action,
    userId: d.userId ?? null,
    entityType: d.entityType,
    entityId: d.entityId,
    newValue: d.newValue ?? null,
    ipAddress: d.ipAddress ?? null,
    userAgent: d.userAgent ?? null,
    correlationId: d.correlationId ?? null,
  };
}

// Giá trị trả về của ioredis ở dạng JSON (Buffer ⇒ chuỗi UTF-8).
function traVeJSON(v) {
  if (Buffer.isBuffer(v)) return v.toString('utf8');
  if (Array.isArray(v)) return v.map(traVeJSON);
  return v === undefined ? null : v;
}

// Bộ lập lịch của --dua: lệnh của luồng A/B chờ ở giu() tới khi chay() cho
// lượt; chay() đi qua xenKe, mỗi đoạn "L:n" gửi n lệnh của L (chờ trả lời từng
// lệnh), rồi chờ L dừng ở lệnh kế hay xong.
function lapLichDua(xenKe) {
  const tt = { A: { cho: null, xong: false }, B: { cho: null, xong: false } };
  let danhThuc = null;
  const bao = () => {
    const f = danhThuc;
    danhThuc = null;
    if (f) f();
  };
  const ll = {
    vet: [],
    audit: [],
    giu(luong, lenh, gui) {
      if (tt[luong].cho) throw new Error(`luồng ${luong} gửi hai lệnh cùng lúc`);
      tt[luong].cho = { lenh, gui };
      bao();
    },
    xong(luong) {
      tt[luong].xong = true;
      bao();
    },
  };
  const doi = async (L) => {
    const han = DateThat.now() + 15000;
    while (!tt[L].cho && !tt[L].xong) {
      if (DateThat.now() > han) throw new Error(`luồng ${L} không gửi lệnh kế cũng không xong sau 15 s`);
      await new Promise((r) => {
        danhThuc = r;
        setTimeout(r, 200);
      });
    }
  };
  ll.chay = async () => {
    for (const doan of xenKe) {
      const m = MAU_DOAN.exec(doan);
      if (!m) throw new Error(`xenKe: đoạn "${doan}" không dạng A:n, B:n, A:*, B:*`);
      const L = m[1];
      const n = m[2] === '*' ? Infinity : Number(m[2]);
      for (let da = 0; da < n; da++) {
        await doi(L);
        if (tt[L].xong) break;
        const { lenh, gui } = tt[L].cho;
        tt[L].cho = null;
        gui();
        let traVe;
        try {
          traVe = traVeJSON(await lenh.promise);
        } catch (e) {
          traVe = { loi: String(e?.message ?? e) };
        }
        ll.vet.push({ luong: L, lenh: dongLenh(lenh), traVe });
      }
      await doi(L);
    }
    const dang = ['A', 'B'].filter((L) => !tt[L].xong);
    if (dang.length) throw new Error(`xenKe ${JSON.stringify(xenKe)} hết mà luồng ${dang.join(', ')} chưa xong`);
  };
  return ll;
}

// Phần header và payload (JSON thô) của một JWT.
function phanJWT(tok) {
  const [h, p] = tok.split('.');
  return { header: Buffer.from(h, 'base64url').toString('utf8'), payload: Buffer.from(p, 'base64url').toString('utf8') };
}

async function dua(app, port, ca) {
  if (typeof ca.ten !== 'string' || !/^[a-z0-9-]+$/.test(ca.ten)) throw new Error('--dua: "ten" phải là chuỗi [a-z0-9-]');
  if (!Array.isArray(ca.xenKe) || ca.xenKe.length === 0) throw new Error('--dua: "xenKe" phải là mảng khác rỗng');
  await flushDB15();
  await datLaiDB();
  const corr = `dua-nb031-${ca.ten}`;
  const tt = { dongHo: 0, phat: null, daPhat: [], dbTruoc: [] };
  const muc = { headers: { 'X-Correlation-ID': corr, 'X-Forwarded-For': XFF_DUA } };
  const login = { email: EMAIL_DUA, hangDoi: { uuid: [SID_DUA], hex32: [HEX_DUA] }, dongHo: MS_LOGIN_DUA };
  await chayBuoc(port, muc, { login }, 0, tt);
  await Promise.all([...choAudit]);
  const redisTruoc = await dumpRedis();
  const cookie = tt.phat.refresh;

  msAo = MS_DUA;
  hang = { uuid: [], hex32: [], loi: [] };
  const svc = app.get(AuthService);
  const ll = lapLichDua(ca.xenKe);
  const nguon = {};
  const ketQua = {};
  const tokenThang = {};
  const p = {};
  lapLich = ll;
  try {
    for (const L of ['A', 'B']) {
      nguon[L] = { ip: XFF_DUA, userAgent: UA_DUA, correlationId: `${corr}-${L}` };
      alsDua.run(L, () =>
        RequestContext.run({ correlationId: nguon[L].correlationId, ip: nguon[L].ip, userAgent: nguon[L].userAgent, startTime: msAo }, () => {
          p[L] = svc
            .refreshTokens(cookie)
            .then(
              (r) => {
                tokenThang[L] = r.accessToken;
                ketQua[L] = { status: 201, data: bieuDienJWT(r) };
              },
              (e) =>
                (ketQua[L] =
                  typeof e?.getStatus === 'function'
                    ? { status: e.getStatus(), msg: e.message }
                    : { status: 500, msg: 'Internal server error', loi: String(e?.message ?? e) }),
            )
            .finally(() => ll.xong(L));
        }),
      );
    }
    await ll.chay();
    await Promise.all([p.A, p.B]);
  } finally {
    lapLich = null;
  }
  const loiHang = hang.loi;
  hang = null;
  if (loiHang.length) throw new Error(`--dua ${ca.ten}: ${loiHang.join('; ')}`);
  await Promise.all([...choAudit]);
  const redisSau = await dumpRedis();

  // Bên thắng: access token của nó qua JwtAuthGuard THẬT (chỉ đọc Redis) —
  // phiên ma ⇒ "Token / Phiên…", thu hồi sạch ⇒ "Phiên đăng nhập…".
  let sau = null;
  const thang = ['A', 'B'].find((L) => ketQua[L].status === 201);
  if (thang) {
    const g = new JwtAuthGuard(app.get(JwtService), { getClient: () => redisApp }, { getAllAndOverride: () => false });
    const yc = { headers: { authorization: `Bearer ${tokenThang[thang]}` } };
    const ngCanh = {
      getType: () => 'http',
      getHandler: () => null,
      getClass: () => null,
      switchToHttp: () => ({ getRequest: () => yc }),
    };
    sau = {
      accessThang: await g.canActivate(ngCanh).then(
        () => 'qua',
        (e) => `${e?.getStatus?.() ?? 500} ${e?.message}`,
      ),
    };
  }
  return {
    ten: ca.ten,
    nhanh: ca.nhanh ?? null,
    xenKe: ca.xenKe,
    dongHoLogin: MS_LOGIN_DUA,
    dongHo: MS_DUA,
    cookie: { ...phanJWT(cookie), sha256: bam(cookie) },
    nguon,
    redisTruoc,
    ketQua: { A: ketQua.A, B: ketQua.B },
    vet: ll.vet,
    audit: ll.audit,
    redisSau,
    sau,
  };
}

// ---------------------------------------------------------------------------
// --phuc-vu

function docThan(req) {
  return new Promise((resolve, reject) => {
    const manh = [];
    req.on('data', (c) => manh.push(c));
    req.on('end', () => resolve(Buffer.concat(manh).toString('utf8')));
    req.on('error', reject);
  });
}

function mangChuoi(v, ten) {
  if (v === undefined) return [];
  if (!Array.isArray(v) || !v.every((x) => typeof x === 'string')) throw new Error(`${ten} phải là mảng chuỗi`);
  return [...v];
}

// Cổng điều khiển của authdiff (xem đầu file). Lỗi ⇒ 400/500 {"loi": …}.
async function dieuKhien(req, res) {
  const tra = (st, v) => {
    res.writeHead(st, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(v));
  };
  try {
    const duong = `${req.method} ${req.url}`;
    if (duong === 'POST /__dieu-khien/dong-ho') {
      const { ms } = JSON.parse(await docThan(req));
      if (!Number.isSafeInteger(ms) || ms <= 0) return tra(400, { loi: 'ms phải là số nguyên dương' });
      msAo = ms;
      return tra(200, { ok: true });
    }
    if (duong === 'POST /__dieu-khien/hang-doi') {
      const h = JSON.parse(await docThan(req));
      hang = { uuid: mangChuoi(h.uuid, 'uuid'), hex32: mangChuoi(h.hex32, 'hex32'), loi: [] };
      return tra(200, { ok: true });
    }
    if (duong === 'POST /__dieu-khien/xoa') {
      await docThan(req);
      await Promise.all([...choAudit]);
      await flushDB15();
      await datLaiDB();
      vet.length = 0;
      hang = { uuid: [], hex32: [], loi: [] };
      return tra(200, { ok: true });
    }
    if (duong === 'GET /__dieu-khien/vet') {
      await Promise.all([...choAudit]);
      const ra = { vet: vet.map((l) => [...l]), hangDoi: { uuid: [...hang.uuid], hex32: [...hang.hex32], loi: hang.loi } };
      vet.length = 0;
      hang.loi = [];
      return tra(200, ra);
    }
    return tra(404, { loi: `không có ${duong}` });
  } catch (e) {
    return tra(500, { loi: String(e?.message ?? e) });
  }
}

// Chạy tới khi stdin đóng hay SIGTERM/SIGINT; trả về để main dọn dẹp.
async function phucVu(app, congDieuKhien) {
  hang = { uuid: [], hex32: [], loi: [] };
  ghiVet = true;
  const sv = http.createServer((req, res) => {
    dieuKhien(req, res);
  });
  await new Promise((resolve, reject) => {
    sv.once('error', reject);
    sv.listen(congDieuKhien, '127.0.0.1', resolve);
  });
  process.stdout.write(
    JSON.stringify({ sanSang: true, cong: app.getHttpServer().address().port, congDieuKhien: sv.address().port }) + '\n',
  );
  await new Promise((resolve) => {
    process.stdin.on('end', resolve);
    process.stdin.on('error', resolve);
    process.stdin.resume();
    process.once('SIGTERM', resolve);
    process.once('SIGINT', resolve);
  });
  ghiVet = false;
  await new Promise((resolve) => sv.close(resolve));
}

// ---------------------------------------------------------------------------

async function main() {
  const ts = process.argv.slice(2);
  const iChup = ts.indexOf('--chup');
  const iDua = ts.indexOf('--dua');
  const iPhucVu = ts.indexOf('--phuc-vu');
  const iDieuKhien = ts.indexOf('--dieu-khien');
  const cheDoKiem = ts.includes('--kiem');
  const laCong = (s) => /^[0-9]+$/.test(s ?? '') && Number(s) <= 65535;
  if (
    [iChup >= 0, iDua >= 0, iPhucVu >= 0, cheDoKiem].filter(Boolean).length !== 1 ||
    (iChup >= 0 && !ts[iChup + 1]) ||
    (iDua >= 0 && !ts[iDua + 1]) ||
    (iPhucVu >= 0 && (!laCong(ts[iPhucVu + 1]) || iDieuKhien < 0 || !laCong(ts[iDieuKhien + 1])))
  ) {
    console.error(
      'dùng: p-auth-offline.mjs --chup <file.json> | --kiem [--route refresh,logout,chung] | --dua <file.json>' +
        ' | --phuc-vu <cổng> --dieu-khien <cổng>',
    );
    process.exit(2);
  }
  if (iChup >= 0) {
    // Đọc mục trước khi dựng database/Redis để chốt NODE_ENV chạy trước mọi I/O.
    kiemNodeEnvMuc(JSON.parse(fs.readFileSync(ts[iChup + 1], 'utf8')).muc?.id);
  }
  let db = null;
  let url = process.env.PROBE_DATABASE_URL;
  if (url) {
    if (!MAU_TEN_DB.test(tenDB(url))) {
      console.error(
        `p-auth-offline: PROBE_DATABASE_URL trỏ vào database "${tenDB(url)}" — chỉ nhận database test schema_selftest_<12 hex>`,
      );
      process.exit(2);
    }
  } else {
    db = await taoDBThu();
    url = db.url;
  }
  let app = null;
  let ma = 0;
  try {
    poolDB = new pg.Pool({ connectionString: url, max: 2 });
    prismaThat = new PrismaService({ getOrThrow: (k) => ({ DATABASE_URL: url, NODE_ENV: 'production' })[k] });
    await redisQuanTri.connect();
    await redisApp.connect();
    await flushDB15();
    await datLaiDB();
    app = await dungApp(iPhucVu >= 0 ? Number(ts[iPhucVu + 1]) : 0);
    const port = app.getHttpServer().address().port;
    if (iPhucVu >= 0) {
      if (process.env.NODE_ENV === 'production') throw new Error('--phuc-vu chạy với NODE_ENV khác production');
      await phucVu(app, Number(ts[iDieuKhien + 1]));
    } else if (iChup >= 0) {
      const { muc } = JSON.parse(fs.readFileSync(ts[iChup + 1], 'utf8'));
      process.stdout.write(JSON.stringify(await chup(port, muc)) + '\n');
    } else if (iDua >= 0) {
      if (process.env.NODE_ENV === 'production') throw new Error('--dua chạy với NODE_ENV khác production');
      const ca = JSON.parse(fs.readFileSync(ts[iDua + 1], 'utf8'));
      process.stdout.write(JSON.stringify(await dua(app, port, ca)) + '\n');
    } else {
      if (process.env.NODE_ENV === 'production') {
        throw new Error('--kiem chạy với NODE_ENV khác production (golden sống chụp ở dev)');
      }
      const i = ts.indexOf('--route');
      const cacRoute = i >= 0 ? ts[i + 1].split(',') : ['refresh', 'logout', 'chung'];
      for (const r of cacRoute) if (!['refresh', 'logout', 'chung'].includes(r)) throw new Error(`route lạ: ${r}`);
      const { hong, dem } = await kiem(port, cacRoute);
      const tom = Object.entries(dem).map(([r, n]) => `${r} ${n}`).join(', ');
      if (hong > 0) {
        console.log(`\n${hong} kiểm tra LỆCH hay THIẾU (${tom}): app offline chưa đủ trung thực, ` +
          'không được ghi golden auth-off-*.');
        ma = 1;
      } else {
        console.log(`\nKHỚP: app offline cho đúng response của mọi golden sống auth đã kiểm (${tom}).`);
      }
    }
  } finally {
    await app?.close().catch(() => {});
    await prismaThat?.$disconnect().catch(() => {});
    await poolDB?.end().catch(() => {});
    if (redisQuanTri.status === 'ready') {
      await flushDB15().catch(() => {});
    }
    redisQuanTri.disconnect();
    redisApp.disconnect();
    await db?.xoa();
  }
  process.exit(ma);
}

main().catch((e) => {
  console.error('LỖI', e && e.stack ? e.stack : e);
  process.exit(1);
});
