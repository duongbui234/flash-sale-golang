#!/usr/bin/env node
// scripts/probe/p-taocong.mjs — corpus tạo payment ở ba cổng (SP4b lát 3).
//
// Chạy createPayment của provider THẬT (vnpay, momo, mock; dist) và process()
// của MockConfirmJobProcessor thật bằng cấu hình và bí mật THỬ dưới đây. MoMo:
// HttpService giả giữ lại thân request, trả `traLoi`. Mỗi dòng:
//   {"id","cong","cauHinh"?: khoá đổi so với cấu hình gốc (null ⇒ biến env vắng),
//    "vao": yêu cầu tạo, "traLoi"?: thân MoMo trả,
//    "ra": {url, maGD?} | "loi": {status, msg?}, "than"?: thân gửi MoMo}
//   {"id","cong":"TU-DONG","vao":{paymentId,maGD,soTien,tyLe,so:[Math.random…]},"ipn": thân IPN}
//
// Chạy (gốc repo Go):
//   node scripts/probe/p-taocong.mjs > internal/trading/payment/provider/testdata/taocong.jsonl
'use strict';

import crypto from 'node:crypto';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const { Logger, HttpException } = req('@nestjs/common');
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
const { MockConfirmJobProcessor } = dist(P + 'mock/mock-confirm.processor.js');

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const UUID = '0b000001-0000-4000-8000-000000000000';
crypto.randomUUID = () => UUID;
const DateThat = Date;
globalThis.Date = class extends DateThat { constructor(...a) { super(...(a.length ? a : [MS])); } static now() { return MS; } };

// Chép sang provider/taocong_test.go.
const GOC = {
  VNPAY_TMN_CODE: 'THU4B3', VNPAY_HASH_SECRET: 'bi-mat-thu-vnpay-4b3', VNPAY_BASE_URL: 'https://vnpay.thu/pay', VNPAY_LOCALE: 'vn', VNPAY_IPN_URL: undefined,
  MOMO_PARTNER_CODE: 'MOMOTHU', MOMO_ACCESS_KEY: 'khoa-truy-cap-thu', MOMO_SECRET_KEY: 'bi-mat-thu-momo-4b3', MOMO_ENDPOINT: 'http://momo.thu/tao',
  MOMO_IPN_URL: 'https://api.thu/ipn?a=1&b=2', MOMO_REDIRECT_URL: 'https://fe.thu/tra về',
  FRONTEND_URL: 'http://localhost:3000', MOCK_HASH_SECRET: 'bi-mat-thu-mock-4b3', MOCK_PAYMENT_DELAY_MS: 0,
};
const VAO = { paymentId: '01900000-0000-7000-8000-000000d00001', soTien: '250000', tienTe: 'VND', moTa: 'Thanh toan don hang ORD-20261114-A1B2C3',
  ip: '10.140.0.1', traVe: 'http://localhost:3000/tra', hetHan: MS + 900000, taoLuc: MS };
const TRA = { partnerCode: 'MOMOTHU', orderId: VAO.paymentId, requestId: 'rq-tra-ve', amount: 250000, responseTime: MS, message: 'Thành công.', resultCode: 0, payUrl: 'https://momo.thu/pay?t=1&s=2' };

const dong = [{ _dau: { script: 'scripts/probe/p-taocong.mjs', node: process.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
const dem = {};
async function ca(cong, id, { vao = {}, cauHinh, traLoi } = {}) {
  dem[cong] = (dem[cong] ?? 0) + 1;
  const env = { ...GOC, ...cauHinh };
  const cs = new ConfigService(Object.fromEntries(Object.entries(env).filter(([, v]) => v != null)));
  for (const k of Object.keys(GOC)) delete process.env[k];
  const v = { ...VAO, ...vao };
  const d = { id: `${cong.toLowerCase()}-${id}`, cong, ...(cauHinh ? { cauHinh } : {}), vao: v };
  if (cong === 'MOMO') d.traLoi = traLoi === undefined ? TRA : traLoi;
  let than;
  const http = { post: (_url, b) => { than = JSON.stringify(b); return of({ data: d.traLoi }); } };
  const cb = { fire: (_ten, f) => f() };
  try {
    const p = cong === 'VNPAY' ? new VNPayProvider(new VNPayConfig(cs), http, cb)
      : cong === 'MOMO' ? new MoMoProvider(new MoMoConfig(cs), new MoMoSigner(), http, cb)
      : new MockProvider({ hashSecret: env.MOCK_HASH_SECRET, frontendUrl: env.FRONTEND_URL, delayMs: 0 }, { add: async () => {} });
    const k = await p.createPayment({ paymentId: v.paymentId, amount: new Prisma.Decimal(v.soTien), currencyCode: v.tienTe, orderDescription: v.moTa,
      clientIpAddress: v.ip, returnUrl: v.traVe, locale: v.locale, expiresAt: new DateThat(v.hetHan), createdAt: new DateThat(v.taoLuc) });
    d.ra = { url: k.paymentUrl, ...(k.providerTxnId !== undefined ? { maGD: k.providerTxnId } : {}) };
  } catch (e) {
    d.loi = e instanceof HttpException ? { status: e.getStatus(), msg: e.message } : { status: 500 };
  }
  if (than !== undefined) d.than = than;
  dong.push(d);
}

const MO_TA = { cach: 'a b  c', viet: 'Thanh toan 4 don: A, B, C (+1 đơn)', giu: "!'()*~-_.", dacBiet: '&=%+/?#[]@:;,$', html: '<b>"\\\u2028</b>', emoji: '😀', rong: '', nul: 'a\u0000b' };
const TIEN = ['0.0001', '0.005', '0.5', '1.4999', '250000.5', '250000.4999', '99999.995', '999999999999999.9999', '100000000000000'];
const LOCALE = ['vn', 'en'];
for (const cong of ['VNPAY', 'MOMO', 'MOCK']) {
  await ca(cong, 'goc');
  for (const [t, moTa] of Object.entries(MO_TA)) await ca(cong, `mo-ta-${t}`, { vao: { moTa } });
  for (const [i, soTien] of TIEN.entries()) await ca(cong, `tien-${i}`, { vao: { soTien } });
  for (const locale of LOCALE) await ca(cong, `locale-${locale}`, { vao: { locale } });
}
for (const [t, traVe] of Object.entries({ query: 'http://localhost:3000/tra?x=1&y=2#z', viet: 'https://đà-nẵng.vn/trả về', rong: '', so: 5, mang: ['a', 'b'], bool: false }))
  await ca('VNPAY', `tra-ve-${t}`, { vao: { traVe } });
for (const [t, ip] of Object.entries({ v6: '::1', map: '::ffff:127.0.0.1', rong: '' })) await ca('VNPAY', `ip-${t}`, { vao: { ip } });
for (const [t, taoLuc, hetHan] of [['sang-nam', Date.UTC(2026, 11, 31, 16, 59, 59, 999), Date.UTC(2026, 11, 31, 17, 0, 0)], ['nhuan', Date.UTC(2028, 1, 28, 17), Date.UTC(2028, 1, 29, 17)]])
  await ca('VNPAY', `ngay-${t}`, { vao: { taoLuc, hetHan } });
await ca('VNPAY', 'usd', { vao: { tienTe: 'USD' } });
for (const [t, cauHinh] of Object.entries({ 'ipn-url': { VNPAY_IPN_URL: 'https://api.thu/ipn?a=b' }, 'ipn-rong': { VNPAY_IPN_URL: '' }, 'tmn-rong': { VNPAY_TMN_CODE: '' }, 'tmn-vang': { VNPAY_TMN_CODE: null },
  'bi-mat-vang': { VNPAY_HASH_SECRET: null }, 'bi-mat-rong': { VNPAY_HASH_SECRET: '' }, 'bi-mat-3': { VNPAY_HASH_SECRET: 'abc' }, 'locale-en': { VNPAY_LOCALE: 'en' } }))
  await ca('VNPAY', `env-${t}`, { cauHinh });
for (const k of ['PARTNER_CODE', 'ACCESS_KEY', 'SECRET_KEY', 'ENDPOINT', 'IPN_URL', 'REDIRECT_URL']) await ca('MOMO', `vang-${k.toLowerCase()}`, { cauHinh: { ['MOMO_' + k]: null } });
await ca('MOMO', 'doi-tac-rong', { cauHinh: { MOMO_PARTNER_CODE: '' } });
const { payUrl: _p, ...khongURL } = TRA;
const { requestId: _r, ...khongMa } = TRA;
for (const [t, traLoi] of Object.entries({ 'khong-url': khongURL, 'url-rong': { ...TRA, payUrl: '' }, 'url-null': { ...TRA, payUrl: null }, 'khong-ma': khongMa, 'ma-rong': { ...TRA, requestId: '' },
  'mang': [], 'chuoi': 'bao tri', 'rong': '', 'null': null, 'object-rong': {} })) await ca('MOMO', `tra-${t}`, { traLoi });
for (const [i, resultCode] of [41, 1001, 1006, 4001, 9000, '0', '1001', null, true, 1.5, ['1001'], 'toString'].entries()) await ca('MOMO', `ma-${i}`, { traLoi: { ...TRA, resultCode } });

// Xác nhận tự động của mock: Math.random lần lượt trả `so`.
const xacNhan = async (id, tyLe, so, them = {}) => {
  let batDuoc;
  const v = { paymentId: VAO.paymentId, maGD: 'MOCK-0B000001', soTien: '250000', tyLe, so, ...them };
  const p = new MockConfirmJobProcessor({ handleWebhook: async (_, t) => { batDuoc = t; } }, { hashSecret: GOC.MOCK_HASH_SECRET, failRate: tyLe });
  const hang = [...so];
  Math.random = () => hang.shift();
  await p.process({ data: { paymentId: v.paymentId, amount: v.soTien, providerTxnId: v.maGD } });
  dem['TU-DONG'] = (dem['TU-DONG'] ?? 0) + 1;
  dong.push({ id: `tu-dong-${id}`, cong: 'TU-DONG', vao: v, ipn: batDuoc });
};
await xacNhan('dung', 0, [0]);
await xacNhan('dung-bien', 0.5, [0.5]);
await xacNhan('tien-le', 0, [0.9], { soTien: '250000.5' });
for (const [i, r] of [0, 0.4, 0.40000000000000013, 0.7, 0.7000000000000002, 0.8999999999999999, 0.9, 0.9999999999999999, 0.99999999999999999, 1].entries()) await xacNhan(`hong-${i}`, 1, [0.999, r]);

process.stdout.write(dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
process.stderr.write(`p-taocong: ${JSON.stringify(dem)}\n`);
process.exit(0);
