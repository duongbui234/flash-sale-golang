#!/usr/bin/env node
// scripts/probe/p-audit-sql.mjs
//
// SP2 lát 2a, Task 7 (spec SP2 §4.4, §4.5, A36, A52; hợp đồng 2a §2 Task 7):
// với cùng một request HTTP thô, AuditService.log THẬT của NestJS
// (backend/dist/core/audit/audit.service.js) ghi dòng platform.audit_logs nào
// — Prisma client THẬT (Prisma 7.8 + @prisma/adapter-pg) phát NGUYÊN VĂN câu
// SQL nào, với tham số gì trên dây?
//   - ba cột chung lấy từ RequestContext do CorrelationIdMiddleware THẬT dựng
//     (correlation-id.middleware.ts:10-21) trên Express của Nest với
//     `trust proxy 1` như main.ts: ip = req.ip, user_agent =
//     req.headers['user-agent'] ?? 'unknown' (parser HTTP của Node: dòng trùng
//     bị bỏ), correlation_id = X-Correlation-ID; mọi byte header đọc theo
//     latin1;
//   - created_at do Prisma tính bằng new Date() lúc create: đồng hồ của probe
//     đứng yên ở DONG_HO_MS;
//   - user_id gửi nguyên chuỗi (không kiểm uuid phía client); vắng thì Prisma
//     bỏ hẳn cột (câu 8 cột);
//   - created_at đọc Date LÚC NÀO so với lời gọi log(): một request đo riêng
//     (không vào corpus) đổi đồng hồ ngay sau log(), trong cùng lượt đồng bộ,
//     rồi xem Prisma ghi giá trị trước hay sau (in ở chế độ --ghi).
// Mỗi ca là một request thô gửi qua socket tới app Nest tối giản (một
// controller giả gọi audit.log như AuthService gọi), mẫu p-authn-blocklist.mjs.
// Test Go của internal/platform/audit gửi CÙNG byte request tới server HTTP
// thật của Go: TestNguonTu_KhopNestTheoCorpus đòi đúng ba cột chung (không cần
// DB); TestBoGhi_KhopNestTheoCorpus chạy thêm CÙNG câu Prisma với cùng tham số
// trên database test và đòi hai dòng trùng mọi cột trừ id.
//
// KHÔNG nối database nào: pool là lớp con của pg.Pool (adapter kiểm
// `instanceof pg.Pool`) với query() chỉ ghi lại câu lệnh, connect() luôn từ
// chối. Probe tự kiểm các khẳng định của spec §4.5 (user_agent vắng ⇒
// 'unknown', rỗng giữ rỗng, dòng đầu thắng; user_id gửi thô; created_at ms
// UTC) và exit 1 nếu lệch.
//
// Output: JSONL, tất định. Dòng đầu {"_dau":{...}}; mỗi ca một dòng
//   {"ca","yeuCau":<base64 byte request>,"muc":{userId|null,action,entityType,
//    entityId,newValueJSON:<JSON.stringify(newValue)>},"nguon":{ip,userAgent,
//    correlationId} (ba cột chung Nest ghi),"dongHoMs","sql","thamSo"}
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-audit-sql.mjs          in ra stdout
//   node scripts/probe/p-audit-sql.mjs --ghi    ghi internal/platform/audit/testdata/audit-nest.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const FILE_GHI = 'internal/platform/audit/testdata/audit-nest.jsonl';

// Đồng hồ đứng yên TRƯỚC khi nạp Prisma: new Date() không tham số và
// Date.now() trả DONG_HO_MS (2026-10-05T03:20:30.999Z).
let DONG_HO_MS = Date.UTC(2026, 9, 5, 3, 20, 30, 999);
const DateThat = Date;
class DateDungYen extends DateThat {
  constructor(...a) {
    if (a.length === 0) super(DONG_HO_MS);
    else super(...a);
  }
  static now() {
    return DONG_HO_MS;
  }
}
globalThis.Date = DateDungYen;

// require dùng CHUNG node_modules với dist (cùng instance @nestjs/common).
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
req('reflect-metadata');
const { NestFactory } = req('@nestjs/core');
const { Module, Controller, Post, Param, Inject } = req('@nestjs/common');
const pg = req('pg');
const { PrismaPg } = req('@prisma/adapter-pg');
const { PrismaClient } = req(path.join(NEST_BACKEND, 'dist', 'generated', 'prisma', 'client.js'));
const { AuditService } = dist('core/audit/audit.service.js');
const { CorrelationIdMiddleware } = dist('common/middleware/correlation-id.middleware.js');

const nhatKy = [];
class PoolGia extends pg.Pool {
  query(q, v) {
    const text = typeof q === 'string' ? q : q.text;
    const values = (typeof q === 'string' ? v : q.values) ?? v ?? [];
    nhatKy.push({ text, values });
    return Promise.resolve({ command: 'INSERT', rowCount: 0, rows: [], fields: [] });
  }

  connect() {
    return Promise.reject(new Error('pool giả: probe không được nối database'));
  }
}
const prisma = new PrismaClient({ adapter: new PrismaPg(new PoolGia()) });
const audit = new AuditService(prisma);

const UID = '5b2c0000-0000-7000-8000-000004994100';
const SID = '0f8b4c2e-3d1a-4b6f-9e2d-7a5c1b3e9f00';
const muc = (userId, action, newValue) => ({ userId, action, entityType: 'User', entityId: userId ?? 'ai@flashsale.com', newValue });
const UA = 'User-Agent: Mozilla/5.0 (X11; Linux x86_64) thu\r\n';

// header: các dòng header riêng của ca (sau Host, X-Correlation-ID,
// X-Forwarded-For); uaMuon: user_agent mà spec §4.5 khẳng định (undefined: không
// kiểm); corr, xff: byte thô của X-Correlation-ID, X-Forwarded-For (mặc định
// audit-thu-<ca>, 10.121.0.<i+1>).
const CA = [
  { ca: 'refreshed', header: UA, muc: muc(UID, 'user.token.refreshed', { sid: SID }) },
  { ca: 'reuse-missing-session', header: UA, muc: muc(UID, 'user.refresh_token.reuse_detected', { sid: SID, reason: 'missing_session' }) },
  { ca: 'reuse-token', header: UA, muc: muc(UID, 'user.refresh_token.reuse_detected', { sid: SID, reason: 'refresh_token_reuse_detected' }) },
  { ca: 'logout', header: UA, muc: muc(UID, 'user.logout', { sid: SID }) },
  { ca: 'ua-vang', header: '', muc: muc(UID, 'user.logout', { sid: SID }), uaMuon: 'unknown' },
  { ca: 'ua-rong', header: 'User-Agent:\r\n', muc: muc(UID, 'user.logout', { sid: SID }), uaMuon: '' },
  { ca: 'ua-hai-dong', header: 'User-Agent: a\r\nUser-Agent: b\r\n', muc: muc(UID, 'user.logout', { sid: SID }), uaMuon: 'a' },
  { ca: 'ua-hai-dong-dau-rong', header: 'User-Agent:\r\nUser-Agent: b\r\n', muc: muc(UID, 'user.logout', { sid: SID }), uaMuon: '' },
  { ca: 'ua-khoang-trang', header: 'User-Agent: \t a b \t\r\n', muc: muc(UID, 'user.logout', { sid: SID }), uaMuon: 'a b' },
  { ca: 'ua-byte-cao', header: 'User-Agent: x\x80y\xff \xc3\xa9\r\n', muc: muc(UID, 'user.logout', { sid: SID }) },
  { ca: 'xff-hai-dong', header: UA + 'X-Forwarded-For: 10.121.0.200 \r\n', muc: muc(UID, 'user.logout', { sid: SID }) },
  { ca: 'xff-byte-cao', header: UA, xff: '10.121.0.12, 10.121.\xe9.\xff', muc: muc(UID, 'user.logout', { sid: SID }) },
  { ca: 'corr-byte-cao', header: UA, corr: 'audit-thu-corr-byte-cao-\xe9\xff', muc: muc(UID, 'user.logout', { sid: SID }) },
  { ca: 'uid-hoa', header: UA, muc: muc(UID.toUpperCase(), 'user.refresh_token.reuse_detected', { sid: SID, reason: 'missing_session' }) },
  { ca: 'uid-ngoac', header: UA, muc: muc(`{${UID}}`, 'user.refresh_token.reuse_detected', { sid: SID, reason: 'missing_session' }) },
  { ca: 'uid-khong-gach', header: UA, muc: muc(UID.replaceAll('-', ''), 'user.refresh_token.reuse_detected', { sid: SID, reason: 'missing_session' }) },
  { ca: 'uid-khong-phai-uuid', header: UA, muc: muc('khong-phai-uuid', 'user.refresh_token.reuse_detected', { sid: SID, reason: 'missing_session' }) },
  { ca: 'uid-vang', header: UA, xff: '10.121.0.99', muc: muc(undefined, 'user.login.failed', { ip: '10.121.0.99', reason: 'user_not_found' }) },
];

// Request đo đồng hồ (chỉ số CA.length, không vào corpus).
const DO = { ca: 'do-dong-ho', header: UA, muc: muc(UID, 'user.token.refreshed', { sid: SID }) };

// Controller giả: gọi audit.log như AuthService (auth.service.ts) gọi. Với
// request đo, đổi đồng hồ ngay sau log() trong cùng lượt đồng bộ.
class ThuController {
  constructor(a) {
    this.a = a;
  }

  thu(i) {
    if (Number(i) === CA.length) {
      this.a.log(DO.muc);
      DONG_HO_MS += 60_000;
      return {};
    }
    this.a.log(CA[Number(i)].muc);
    return {};
  }
}
Controller('thu')(ThuController);
Inject(AuditService)(ThuController, undefined, 0);
Post(':i')(ThuController.prototype, 'thu', Object.getOwnPropertyDescriptor(ThuController.prototype, 'thu'));
Param('i')(ThuController.prototype, 'thu', 0);

class ProbeAuditModule {
  configure(consumer) {
    consumer.apply(CorrelationIdMiddleware).forRoutes('*'); // như AppModule.configure
  }
}
Module({ controllers: [ThuController], providers: [{ provide: AuditService, useValue: audit }] })(ProbeAuditModule);

function yeuCauTho(i, c) {
  const dau =
    `POST /api/v1/thu/${i} HTTP/1.1\r\nHost: 127.0.0.1\r\nX-Correlation-ID: ${c.corr ?? `audit-thu-${c.ca}`}\r\n` +
    `X-Forwarded-For: ${c.xff ?? `10.121.0.${i + 1}`}\r\n${c.header}Content-Length: 0\r\nConnection: close\r\n\r\n`;
  return Buffer.from(dau, 'latin1');
}

function gui(cong, byte) {
  return new Promise((ok, loi) => {
    const s = net.connect(cong, '127.0.0.1');
    const phan = [];
    s.on('data', (d) => phan.push(d));
    s.on('end', () => ok(Buffer.concat(phan).toString('latin1')));
    s.on('error', loi);
    s.write(byte);
  });
}

async function choCau(n) {
  for (let i = 0; i < 1000 && nhatKy.length < n; i++) await new Promise((ok) => setImmediate(ok));
  if (nhatKy.length < n) throw new Error(`Prisma chưa phát câu thứ ${n}`);
}

const app = await NestFactory.create(ProbeAuditModule, { logger: false, abortOnError: false });
app.setGlobalPrefix('api/v1');
app.set('trust proxy', 1);
await app.listen(0, '127.0.0.1');
const cong = app.getHttpServer().address().port;

const ra = [JSON.stringify({ _dau: { node: process.version, script: 'scripts/probe/p-audit-sql.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } })];
const loi = [];
for (const [i, c] of CA.entries()) {
  const byte = yeuCauTho(i, c);
  const res = await gui(cong, byte);
  if (!res.startsWith('HTTP/1.1 201 ')) loi.push(`${c.ca}: status ${res.split('\r\n')[0]}`);
  await choCau(i + 1);
  const { text, values } = nhatKy[i];
  const coUser = text.includes('("user_id",');
  const tham = coUser ? values : [null, ...values];
  if (tham.some((v, k) => k > 0 && typeof v !== 'string')) loi.push(`${c.ca}: tham số không phải chuỗi`);
  if (tham[0] !== (c.muc.userId ?? null)) loi.push(`${c.ca}: user_id ${tham[0]} không phải chuỗi thô`);
  if (c.uaMuon !== undefined && tham[6] !== c.uaMuon) loi.push(`${c.ca}: user_agent ${JSON.stringify(tham[6])}, spec ${JSON.stringify(c.uaMuon)}`);
  if (tham[7] !== (c.corr ?? `audit-thu-${c.ca}`)) loi.push(`${c.ca}: correlation_id ${tham[7]}`);
  if (tham[8] !== '2026-10-05 03:20:30.999') loi.push(`${c.ca}: created_at ${tham[8]}`);
  ra.push(
    JSON.stringify({
      ca: c.ca,
      yeuCau: byte.toString('base64'),
      muc: {
        userId: c.muc.userId ?? null,
        action: c.muc.action,
        entityType: c.muc.entityType,
        entityId: c.muc.entityId,
        newValueJSON: JSON.stringify(c.muc.newValue),
      },
      nguon: { ip: tham[5], userAgent: tham[6], correlationId: tham[7] },
      dongHoMs: DONG_HO_MS,
      sql: text,
      thamSo: values,
    }),
  );
}
// Đo: Prisma đọc Date cho created_at lúc nào so với lời gọi log()?
const goc = DONG_HO_MS;
const resDo = await gui(cong, yeuCauTho(CA.length, DO));
if (!resDo.startsWith('HTTP/1.1 201 ')) loi.push(`${DO.ca}: status ${resDo.split('\r\n')[0]}`);
await choCau(CA.length + 1);
const daGhi = nhatKy[CA.length].values[8];
DONG_HO_MS = goc;
const chuGio = (ms) => new DateThat(ms).toISOString().replace('T', ' ').replace('Z', '');
const kieuDoc =
  daGhi === chuGio(goc + 60_000) ? 'đọc Date SAU phần đồng bộ của log()' : daGhi === chuGio(goc) ? 'đọc Date TRONG log()' : 'giá trị lạ';
if (kieuDoc === 'giá trị lạ') loi.push(`${DO.ca}: created_at ${daGhi}`);
const dongHo = `đồng hồ: log() gọi lúc ${chuGio(goc)}, đổi sang ${chuGio(goc + 60_000)} ngay sau log() cùng lượt đồng bộ ⇒ Prisma ghi created_at = ${daGhi} (${kieuDoc})`;
await app.close();
await prisma.$disconnect().catch(() => {});

if (loi.length) {
  for (const x of loi) console.error('LỆCH:', x);
  process.exit(1);
}
const noiDung = ra.join('\n') + '\n';
if (process.argv.includes('--ghi')) {
  fs.mkdirSync(path.dirname(FILE_GHI), { recursive: true });
  fs.writeFileSync(FILE_GHI, noiDung);
  console.log(`ghi ${FILE_GHI}: ${ra.length - 1} ca`);
  console.log(dongHo);
} else {
  process.stdout.write(noiDung);
}
