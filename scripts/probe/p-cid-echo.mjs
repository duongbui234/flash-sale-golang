#!/usr/bin/env node
// scripts/probe/p-cid-echo.mjs
//
// SP2 lát 2a, Task 14 (spec SP2 §18 mục 8): CorrelationIdMiddleware của NestJS
// đọc `req.headers['x-correlation-id']` (latin1, nhiều dòng nối ", ") rồi
// `res.setHeader('X-Correlation-ID', id)`. Byte nào Nest thật ghi lại trên dây?
// Phép đo cũ dùng node:http trần (`rs.end(chuỗi)`), không phải đường của Nest:
// Express 5.2.1 res.send sinh ETag nên thân thành Buffer, và Node ghi header
// theo latin1 (E9 ⇒ E9, không phải C3 A9).
//
// Dựng: NestFactory offline (không Redis, Postgres, Nest :8100) với
// CorrelationIdMiddleware THẬT từ backend/dist (forRoutes('*')), HttpExceptionFilter
// THẬT, Express của node_modules Nest, setGlobalPrefix('api/v1') như main.ts.
// Ba đường response: 200 (controller trả object ⇒ res.json), 401
// (UnauthorizedException qua exception filter), 404 (không có route).
// Request thô qua TCP (net), mỗi ca một kết nối.
//
// Chạy (từ gốc repo Go): node scripts/probe/p-cid-echo.mjs > internal/platform/middleware/testdata/cid-echo-nest.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
// Repo Nest chỉ đọc. Không in bí mật (không có).
'use strict';

import net from 'node:net';
import path from 'node:path';
import { createRequire } from 'node:module';

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) {
  console.error(`p-cid-echo: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(1);
}

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));

req('reflect-metadata');
const { NestFactory, APP_FILTER } = req('@nestjs/core');
const { Module, Controller, Get, UnauthorizedException } = req('@nestjs/common');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const { HttpExceptionFilter } = dist('common/filters/http-exception.filter.js');
const { CorrelationIdMiddleware } = dist('common/middleware/correlation-id.middleware.js');
const { RequestContext } = dist('common/middleware/request-context.js');

// Ghi lại giá trị middleware đặt (sau CorrelationIdMiddleware, cùng async context).
const ghi = [];
class GhiMiddleware {
  use(rq, _rs, next) {
    ghi.push({ header: rq.headers['x-correlation-id'] ?? null, ctx: RequestContext.getCorrelationId() });
    next();
  }
}

const winstonGia = { error() {}, warn() {}, info() {}, log() {} };

class ProbeController {
  ok() { return { ok: true }; }
  tu() { throw new UnauthorizedException('x'); }
}
Controller('probe')(ProbeController);
Get('ok')(ProbeController.prototype, 'ok', Object.getOwnPropertyDescriptor(ProbeController.prototype, 'ok'));
Get('401')(ProbeController.prototype, 'tu', Object.getOwnPropertyDescriptor(ProbeController.prototype, 'tu'));

class ProbeModule {
  configure(consumer) {
    consumer.apply(CorrelationIdMiddleware, GhiMiddleware).forRoutes('*');
  }
}
Module({ controllers: [ProbeController], providers: [{ provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia }, { provide: APP_FILTER, useClass: HttpExceptionFilter }] })(ProbeModule);

const app = await NestFactory.create(ProbeModule, { logger: false, abortOnError: false });
app.setGlobalPrefix('api/v1');
app.set('trust proxy', 1);
await app.listen(0, '127.0.0.1');
const cong = app.getHttpServer().address().port;

const L = (s) => Buffer.from(s, 'latin1');
const CA = [
  { id: 'mot-dong-ascii', dong: [L('cid-abc')] },
  { id: 'mot-dong-e9', dong: [Buffer.concat([L('req-'), Buffer.from([0xe9])])] },
  { id: 'hai-dong', dong: [L('a'), L('b')] },
  { id: 'mot-dong-rong', dong: [L('')] },
  { id: 'hai-dong-rong', dong: [L(''), L('')] },
  { id: 'vang', dong: [] },
];
const DUONG = [
  ['200', '/api/v1/probe/ok'],
  ['401', '/api/v1/probe/401'],
  ['404', '/api/v1/probe/khong-co'],
];

function goi(duong, dong) {
  return new Promise((ok, loi) => {
    const parts = [L(`GET ${duong} HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n`)];
    for (const d of dong) parts.push(L('X-Correlation-ID:'), L(' '), d, L('\r\n'));
    parts.push(L('\r\n'));
    const s = net.connect(cong, '127.0.0.1');
    const bufs = [];
    s.on('data', (b) => bufs.push(b));
    s.on('end', () => ok(Buffer.concat(bufs)));
    s.on('error', loi);
    s.write(Buffer.concat(parts));
  });
}

const UUID = /^req-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
// Giá trị header "X-Correlation-ID" của response thô, trả byte (hex).
function echoHex(buf) {
  const dau = buf.subarray(0, buf.indexOf('\r\n\r\n')).toString('latin1').split('\r\n');
  const out = [];
  for (const d of dau.slice(1)) {
    if (d.toLowerCase().startsWith('x-correlation-id:')) {
      const i = d.indexOf(':');
      out.push(Buffer.from(d.slice(i + 1).replace(/^ /, ''), 'latin1'));
    }
  }
  return out;
}

console.log(JSON.stringify({ _dau: { node: process.version, script: 'scripts/probe/p-cid-echo.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }));
for (const ca of CA) {
  for (const [duong, url] of DUONG) {
    ghi.length = 0;
    const raw = await goi(url, ca.dong);
    const status = Number(raw.subarray(0, 12).toString('latin1').split(' ')[1]);
    const echos = echoHex(raw);
    if (echos.length !== 1 || ghi.length !== 1) throw new Error(`${ca.id}/${duong}: echo=${echos.length} ghi=${ghi.length}`);
    const echo = echos[0];
    const ctx = ghi[0].ctx;
    const dang = UUID.test(ctx) ? 'req-uuid' : 'giu';
    const dong = {
      id: ca.id, duong, status,
      dongTho: ca.dong.map((b) => b.toString('hex')),
      dang,
    };
    if (dang === 'giu') {
      dong.ctx = ctx;
      dong.header = ghi[0].header;
      dong.echoHex = echo.toString('hex');
    } else {
      if (echo.toString('latin1') !== ctx) throw new Error(`${ca.id}/${duong}: echo != ctx`);
    }
    console.log(JSON.stringify(dong));
  }
}
await app.close();
