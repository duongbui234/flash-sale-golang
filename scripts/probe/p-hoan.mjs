#!/usr/bin/env node
// scripts/probe/p-hoan.mjs — corpus hoàn tiền ở ba cổng (SP4b lát 5).
//
// Chạy refund() của provider THẬT (vnpay, momo, mock; dist) bằng cấu hình và bí mật
// THỬ dưới đây. HttpService giả giữ lại URL và thân request, trả `tra` (văn bản thân
// cổng trả, đọc như axios) hay ném `loi`. Provider ném (thiếu cấu hình) thì ghi như
// sendProviderRefund của PaymentService: UNKNOWN, PROVIDER_THREW. Mỗi dòng:
//   {"id","cong","cauHinh"?: khoá đổi (null ⇒ biến vắng), "vao", "tra"?|"loi"?: "mo"|câu lỗi,
//    "ra": {outcome, providerRefundId?, errorCode?, errorMessage?, rawResponse}, "gui"?: {url, than}}
//
// Chạy (gốc repo Go):
//   node scripts/probe/p-hoan.mjs > internal/trading/payment/provider/testdata/hoan.jsonl
'use strict';

import crypto from 'node:crypto';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const { Logger } = req('@nestjs/common');
Logger.overrideLogger(false);
const { ConfigService } = req('@nestjs/config');
const { of } = req('rxjs');
const { Prisma } = dist('generated/prisma/client.js');
const P = 'modules/payment/providers/';
const { VNPayProvider } = dist(P + 'vnpay/vnpay.provider.js');
const { VNPayConfig } = dist(P + 'vnpay/vnpay.config.js');
const { MoMoProvider } = dist(P + 'momo/momo.provider.js');
const { MoMoConfig } = dist(P + 'momo/momo.config.js');
const { MoMoSigner } = dist(P + 'momo/momo.signer.js');
const { MockProvider } = dist(P + 'mock/mock.provider.js');

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
crypto.randomUUID = () => '0b000001-0000-4000-8000-000000000000';
const DateThat = Date;
globalThis.Date = class extends DateThat { constructor(...a) { super(...(a.length ? a : [MS])); } static now() { return MS; } };

// Chép sang provider/hoan_test.go.
const GOC = {
  VNPAY_TMN_CODE: 'THU4B3', VNPAY_HASH_SECRET: 'bi-mat-thu-vnpay-4b3', VNPAY_API_URL: 'http://vnpay.thu/hoan', VNPAY_API_TIMEOUT_MS: 30000,
  MOMO_PARTNER_CODE: 'MOMOTHU', MOMO_ACCESS_KEY: 'khoa-truy-cap-thu', MOMO_SECRET_KEY: 'bi-mat-thu-momo-4b3', MOMO_REFUND_ENDPOINT: 'http://momo.thu/hoan',
  FRONTEND_URL: 'http://localhost:3000', MOCK_HASH_SECRET: 'bi-mat-thu-mock-4b3',
};
const VAO = { paymentId: '01900000-0000-7000-8000-000000d00001', maGD: '14422574', soTien: '250000', hoanDu: true, taoGoc: Date.UTC(2026, 10, 13, 17, 0, 1, 999),
  lyDo: 'Khách trả hàng vì sai cỡ', ip: '10.140.0.1', nguoiGoi: '5b2c0000-0000-7000-8000-000000000a01' };
const TRA = {
  VNPAY: { vnp_ResponseId: 'r1', vnp_Command: 'refund', vnp_ResponseCode: '00', vnp_Message: 'OK', vnp_TransactionNo: '14422599', vnp_Amount: '25000000' },
  MOMO: { partnerCode: 'MOMOTHU', orderId: VAO.paymentId, requestId: 'rq', amount: 250000, transId: 2820086739, resultCode: 0, message: 'Thành công.', responseTime: MS },
};

const dong = [{ _dau: { script: 'scripts/probe/p-hoan.mjs', node: process.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
const dem = {};
async function ca(cong, id, { vao = {}, cauHinh, tra, loi } = {}) {
  dem[cong] = (dem[cong] ?? 0) + 1;
  const env = { ...GOC, ...cauHinh };
  const cs = new ConfigService(Object.fromEntries(Object.entries(env).filter(([, v]) => v != null)));
  const v = { ...VAO, ...vao };
  const d = { id: `${cong.toLowerCase()}-${id}`, cong, ...(cauHinh ? { cauHinh } : {}), vao: v };
  if (cong !== 'MOCK') {
    if (loi !== undefined) d.loi = loi;
    else d.tra = tra === undefined ? JSON.stringify(TRA[cong]) : typeof tra === 'string' ? tra : JSON.stringify(tra);
  }
  const http = {
    post: (url, b) => {
      d.gui = { url, than: JSON.stringify(b) };
      if (loi !== undefined) throw new Error(loi);
      let data = d.tra;
      try { if (data !== '') data = JSON.parse(data); } catch { /* axios giữ chuỗi */ }
      return of({ data });
    },
  };
  const cb = { fire: async (_ten, f) => { if (loi === 'mo') throw Object.assign(new Error('Breaker is open'), { code: 'EOPENBREAKER' }); return f(); } };
  const p = cong === 'VNPAY' ? new VNPayProvider(new VNPayConfig(cs), http, cb)
    : cong === 'MOMO' ? new MoMoProvider(new MoMoConfig(cs), new MoMoSigner(), http, cb)
    : new MockProvider({ hashSecret: env.MOCK_HASH_SECRET, frontendUrl: env.FRONTEND_URL, delayMs: 0 }, { add: async () => {} });
  let k;
  try {
    k = await p.refund({ paymentId: v.paymentId, providerTxnId: v.maGD, amount: new Prisma.Decimal(v.soTien), fullRefund: v.hoanDu,
      originalCreatedAt: new DateThat(v.taoGoc), reason: v.lyDo, clientIpAddress: v.ip, initiatedBy: v.nguoiGoi });
  } catch (e) {
    k = { outcome: 'UNKNOWN', errorCode: 'PROVIDER_THREW', errorMessage: e.message, rawResponse: { error: e.message } };
  }
  const { success: _s, ...ra } = k;
  d.ra = ra;
  dong.push(d);
}

const LY_DO = { rong: '', html: '<b>"\\\u2028|&=</b>', emoji: '😀', nul: 'a\u0000b', 'surrogate-le': 'a\ud800b',
  191: 'a'.repeat(191), 192: 'a'.repeat(192), 193: 'a'.repeat(193), '192-emoji': 'a'.repeat(191) + '😀x', 241: 'b'.repeat(241), 242: 'b'.repeat(242), 243: 'b'.repeat(243),
  '242-emoji': 'b'.repeat(241) + '😀x', viet: 'đ'.repeat(260) };
const TIEN = ['0.0001', '0.005', '0.5', '1.4999', '250000.5', '250000.4999', '99999.995', '999999999999999.9999', '100000000000000'];
for (const cong of ['VNPAY', 'MOMO', 'MOCK']) {
  await ca(cong, 'goc');
  await ca(cong, 'mot-phan', { vao: { hoanDu: false, soTien: '100000' } });
  for (const [t, lyDo] of Object.entries(LY_DO)) await ca(cong, `ly-do-${t}`, { vao: { lyDo } });
  for (const [i, soTien] of TIEN.entries()) await ca(cong, `tien-${i}`, { vao: { soTien } });
}
for (const [t, ip] of Object.entries({ v6: '::1', rong: '' })) await ca('VNPAY', `ip-${t}`, { vao: { ip } });
for (const [t, taoGoc] of [['sang-nam', Date.UTC(2026, 11, 31, 17)], ['nhuan', Date.UTC(2028, 1, 28, 17)], ['truoc-epoch', -1]]) await ca('VNPAY', `ngay-${t}`, { vao: { taoGoc } });

// Mã trả lời: mọi mã trong danh sách từ chối, mã có tài liệu nhưng không rõ, mã lạ, sai kiểu.
for (const [i, ma] of ['00', '02', '03', '91', '95', '97', '94', '99', '04', '0', '000', '', ' 00', 0, 2, 91, 0.5, null, true, ['00'], { a: 1 }].entries())
  await ca('VNPAY', `ma-${i}`, { tra: { ...TRA.VNPAY, vnp_ResponseCode: ma } });
for (const [i, ma] of [0, 11, 12, 13, 20, 21, 22, 42, 1080, 1088, 1081, 1000, 7000, 7002, 8000, 9000, 40, 41, 99, 1001, 4001, -1, 0.5, 1e21, '0', '11', null, true, [0]].entries())
  await ca('MOMO', `ma-${i}`, { tra: { ...TRA.MOMO, resultCode: ma } });
for (const [t, thu] of Object.entries({ so: 14422599, le: 1.5, rong: '', null: null, bool: true, mang: ['1'] })) {
  await ca('VNPAY', `ma-gd-${t}`, { tra: { ...TRA.VNPAY, vnp_TransactionNo: thu } });
  await ca('MOMO', `ma-gd-${t}`, { tra: { ...TRA.MOMO, transId: thu } });
}
const { transId: _t, ...khongTransId } = TRA.MOMO;
await ca('MOMO', 'ma-gd-vang', { tra: khongTransId });
for (const [t, message] of Object.entries({ rong: '', null: null, so: 5, object: { a: 1 }, viet: 'Bị từ chối "x"' })) await ca('MOMO', `loi-${t}`, { tra: { ...TRA.MOMO, resultCode: 1088, message } });
const { message: _m, ...khongLoi } = TRA.MOMO;
for (const ma of [11, 1001, 9000, 12345]) await ca('MOMO', `loi-vang-${ma}`, { tra: { ...khongLoi, resultCode: ma } });
for (const cong of ['VNPAY', 'MOMO']) {
  for (const [t, tra] of Object.entries({ rong: '', null: 'null', mang: '[]', 'mang-ma': '[{"resultCode":0}]', chuoi: '"00"', so: '0', html: '<html>bảo trì</html>', object: '{}', 'json-hong': '{"a":', so1e3: '{"a":1e3,"b":1.0}' }))
    await ca(cong, `than-${t}`, { tra });
  await ca(cong, 'breaker-mo', { loi: 'mo' });
  await ca(cong, 'http-500', { loi: 'Request failed with status code 500' });
}
for (const [k, v] of [['TMN_CODE', null], ['TMN_CODE', ''], ['HASH_SECRET', null], ['HASH_SECRET', ''], ['HASH_SECRET', 'abc'], ['API_URL', null]]) await ca('VNPAY', `env-${k.toLowerCase().replaceAll('_', '-')}-${v === null ? 'vang' : v || 'rong'}`, { cauHinh: { ['VNPAY_' + k]: v } });
for (const [k, v] of [['PARTNER_CODE', null], ['PARTNER_CODE', ''], ['ACCESS_KEY', null], ['SECRET_KEY', null], ['REFUND_ENDPOINT', null]]) await ca('MOMO', `env-${k.toLowerCase().replaceAll('_', '-')}-${v === null ? 'vang' : 'rong'}`, { cauHinh: { ['MOMO_' + k]: v } });
await ca('MOMO', 'env-vang-het', { cauHinh: { MOMO_PARTNER_CODE: null, MOMO_ACCESS_KEY: null, MOMO_SECRET_KEY: null } });
for (const [i, maGD] of ['', ' 12 ', '0x10', '1e3', '12345678901234567890', '1e400', 'abc', 'MOCK-0B000001', '-5', '1.5', '1_000'].entries()) await ca('MOMO', `txn-${i}`, { vao: { maGD } });
await ca('VNPAY', 'txn-chu', { vao: { maGD: 'abc|def' } });

process.stdout.write(dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
process.stderr.write(`p-hoan: ${JSON.stringify(dem)}\n`);
process.exit(0);
