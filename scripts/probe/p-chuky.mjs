#!/usr/bin/env node
// scripts/probe/p-chuky.mjs — corpus đọc IPN của ba cổng thanh toán (SP4b lát 3).
//
// Chạy provider THẬT của Nest (vnpay, momo, mock; dist) và, với MoMo, controller
// thật (đổi mọi giá trị sang chuỗi) trên thân IPN ký bằng bí mật THỬ dưới đây —
// không đọc bí mật nào từ .env. Mỗi dòng:
//   {"id","cong","than": <thân IPN; VNPay: query đã parse>,
//    "ra": {hopLe, paymentId, maGD, soTien, thanhCong, ma, tho} | "loi": true}
// loi: provider ném (số tiền không đọc được…). tho = rawData.
//
// Chạy (gốc repo Go):
//   node scripts/probe/p-chuky.mjs > internal/trading/payment/provider/testdata/ipn.jsonl
'use strict';

import crypto from 'node:crypto';
import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const P = 'dist/modules/payment/';
const dist = (p) => req(path.join(NEST_BACKEND, P + p));
const { Logger } = req('@nestjs/common');
Logger.overrideLogger(false);
const { VNPayProvider } = dist('providers/vnpay/vnpay.provider.js');
const { MoMoProvider } = dist('providers/momo/momo.provider.js');
const { MoMoSigner } = dist('providers/momo/momo.signer.js');
const { MockProvider } = dist('providers/mock/mock.provider.js');
const { MoMoWebhookController } = dist('webhooks/momo-webhook.controller.js');

// Bí mật thử, chép sang provider/ipn_test.go và sinh-muc-4b3.mjs.
const BI_MAT = { vnpay: 'bi-mat-thu-vnpay-4b3', momo: 'bi-mat-thu-momo-4b3', momoKhoa: 'khoa-truy-cap-thu', mock: 'bi-mat-thu-mock-4b3' };
const vnpay = new VNPayProvider({ hashSecret: BI_MAT.vnpay }, null, null);
const momo = new MoMoProvider({ accessKey: BI_MAT.momoKhoa, secretKey: BI_MAT.momo }, new MoMoSigner(), null, null);
const mock = new MockProvider({ hashSecret: BI_MAT.mock }, null);
let batDuoc;
const dkMoMo = new MoMoWebhookController({ handleWebhook: (_, p) => { batDuoc = p; } });

const PAY = '01900000-0000-7000-8000-000000d00001';
const sapKhoa = (o) => Object.entries(o).filter(([, v]) => v !== '' && v != null).sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));
const chuoiQuery = (o) => sapKhoa(o).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join('&');
const ky = {
  VNPAY: (o) => ({ ...o, vnp_SecureHash: crypto.createHmac('sha512', BI_MAT.vnpay).update(chuoiQuery(o)).digest('hex') }),
  MOCK: (o) => ({ ...o, mock_SecureHash: crypto.createHmac('sha256', BI_MAT.mock).update(chuoiQuery(o)).digest('hex') }),
  MOMO: (o) => {
    const c = (k) => (k in o ? (o[k] == null ? '' : String(o[k])) : '');
    const s = `accessKey=${BI_MAT.momoKhoa}` + ['amount', 'extraData', 'message', 'orderId', 'orderInfo', 'orderType', 'partnerCode', 'payType',
      'requestId', 'responseTime', 'resultCode', 'transId'].map((k) => `&${k}=${c(k)}`).join('');
    return { ...o, signature: crypto.createHmac('sha256', BI_MAT.momo).update(s).digest('hex') };
  },
};
const goc = {
  VNPAY: { vnp_Amount: '25000000', vnp_BankCode: 'NCB', vnp_OrderInfo: 'Thanh toan don hang ORD-20261114-A1B2C3', vnp_PayDate: '20261114100405',
    vnp_ResponseCode: '00', vnp_TmnCode: 'THU4B3', vnp_TransactionNo: '14400001', vnp_TransactionStatus: '00', vnp_TxnRef: PAY },
  MOMO: { partnerCode: 'MOMO', orderId: PAY, requestId: 'rq-1', amount: 250000, orderInfo: 'Thanh toan don hang ORD-20261114-A1B2C3', orderType: 'momo_wallet',
    transId: 4088878653, resultCode: 0, message: 'Thành công.', payType: 'qr', responseTime: 1794625445678, extraData: '' },
  MOCK: { mock_TxnRef: PAY, mock_TransactionNo: 'MOCK-0A000000', mock_Amount: '250000', mock_ResponseCode: '00', mock_TransactionStatus: '00', mock_PayDate: '20261114030405' },
};
const KHOA_KY = { VNPAY: 'vnp_SecureHash', MOMO: 'signature', MOCK: 'mock_SecureHash' };

const ra = [JSON.stringify({ _dau: { script: 'scripts/probe/p-chuky.mjs', node: process.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } })];
const dem = {};
async function ca(cong, id, than) {
  dem[cong] = (dem[cong] ?? 0) + 1;
  const d = { id: `${cong.toLowerCase()}-${id}`, cong, than };
  try {
    let v;
    if (cong === 'VNPAY') v = vnpay.verifyWebhook(than);
    else if (cong === 'MOCK') v = mock.verifyWebhook(than);
    else { await dkMoMo.handleIpn(than); v = momo.verifyWebhook(batDuoc); }
    d.ra = { hopLe: v.isValid, paymentId: v.paymentId, maGD: v.providerTxnId, soTien: v.amount.toFixed(), thanhCong: v.isSuccess, ma: v.responseCode, tho: v.rawData };
  } catch {
    d.loi = true;
  }
  ra.push(JSON.stringify(d));
}

const KY_TU = { cach: 'a b  c', viet: 'Đặt hàng Tết: 50% ưu đãi', giu: "!'()*~-_.", dacBiet: '&=%+/?#[]@:;,$', html: '<b>"\\\u2028</b>', emoji: '😀🎉', dai: 'x'.repeat(2000), xuongDong: 'a\nb\tc' };
const TRUONG = { VNPAY: ['vnp_OrderInfo', 'vnp_BankCode', 'vnp_La'], MOMO: ['orderInfo', 'message', 'extraData'], MOCK: ['mock_TransactionNo', 'mock_PayDate', 'la'] };
const TIEN = { VNPAY: 'vnp_Amount', MOMO: 'amount', MOCK: 'mock_Amount' };
const SO_TIEN = ['0', '1', '99999999999999900', '25000000.5', '1e7', '-100', ' 5', '5 ', '', 'abc', '0x10', 'Infinity', 'NaN', '1_000', '+5', '.5', '5.', '00012',
  '123456789012345678901234567890123'];
for (const cong of ['VNPAY', 'MOMO', 'MOCK']) {
  const g = goc[cong], K = KHOA_KY[cong];
  await ca(cong, 'goc', ky[cong](g));
  for (const f of TRUONG[cong]) for (const [t, v] of Object.entries(KY_TU)) await ca(cong, `${f}-${t}`, ky[cong]({ ...g, [f]: v }));
  for (const [i, v] of SO_TIEN.entries()) {
    await ca(cong, `tien-${i}`, ky[cong]({ ...g, [TIEN[cong]]: v }));
    await ca(cong, `tien-${i}-ky-sai`, { ...ky[cong](g), [TIEN[cong]]: v }); // đọc tiền trước khi xét chữ ký
  }
  for (const k of Object.keys(g)) {
    const { [k]: _, ...bo } = g;
    await ca(cong, `vang-${k}`, ky[cong](bo));
    await ca(cong, `rong-${k}`, ky[cong]({ ...g, [k]: '' }));
    await ca(cong, `sua-${k}`, { ...ky[cong](g), [k]: 'khac' });
  }
  const dung = ky[cong](g), h = dung[K];
  await ca(cong, 'ky-hoa', { ...dung, [K]: h.toUpperCase() });
  await ca(cong, 'ky-sai-1', { ...dung, [K]: (h[0] === 'a' ? 'b' : 'a') + h.slice(1) });
  await ca(cong, 'ky-ngan', { ...dung, [K]: h.slice(1) });
  await ca(cong, 'ky-dai', { ...dung, [K]: h + 'a' });
  await ca(cong, 'ky-cach', { ...dung, [K]: h + ' ' });
  await ca(cong, 'ky-khong-hex', { ...dung, [K]: 'z' + h.slice(1) });
  await ca(cong, 'ky-rong', { ...dung, [K]: '' });
  await ca(cong, 'ky-vang', g);
  await ca(cong, 'rong', {});
  await ca(cong, 'thu-tu-khoa', Object.fromEntries(Object.entries(dung).reverse()));
}
// VNPay: khoá lặp thành mảng; vnp_SecureHashType không vào chữ ký; khoá hoa xếp trước thường.
{
  const g = goc.VNPAY;
  await ca('VNPAY', 'loai-ky', { ...ky.VNPAY(g), vnp_SecureHashType: 'HmacSHA512' });
  await ca('VNPAY', 'mang-info', ky.VNPAY({ ...g, vnp_OrderInfo: ['a', 'b c'] }));
  await ca('VNPAY', 'mang-ma', ky.VNPAY({ ...g, vnp_ResponseCode: ['00', '00'] }));
  await ca('VNPAY', 'mang-tien', ky.VNPAY({ ...g, vnp_Amount: ['1', '2'] }));
  await ca('VNPAY', 'mang-pay', ky.VNPAY({ ...g, vnp_TxnRef: [PAY, 'x'] }));
  await ca('VNPAY', 'mang-ky', { ...ky.VNPAY(g), vnp_SecureHash: [ky.VNPAY(g).vnp_SecureHash, 'x'] });
  await ca('VNPAY', 'khoa-hoa', ky.VNPAY({ ...g, VNP_A: '1', Vnp_b: '2', vnp_a: '3', _x: '4', '1': '5' }));
  for (const [r, s] of [['00', '02'], ['24', '02'], ['07', '00'], ['00', ''], ['0', '0'], ['000', '00']]) await ca('VNPAY', `ma-${r}-${s}`, ky.VNPAY({ ...g, vnp_ResponseCode: r, vnp_TransactionStatus: s }));
}
// MoMo: resultCode đủ kiểu, giá trị không phải chuỗi.
{
  const g = goc.MOMO;
  for (const [i, v] of [0, '0', '', null, ' 0 ', '0x0', '-0', '0.0', 'abc', 9000, 1000, 7000, 8000, 1003, 1006, 99, true, false, [0], [], {}, 1e21, 0.1].entries()) await ca('MOMO', `rc-${i}`, ky.MOMO({ ...g, resultCode: v }));
  for (const [i, v] of [null, true, [1, null, 'a'], { x: 1 }, 1e21, 1e-7, 123456789012345680000].entries()) {
    await ca('MOMO', `kieu-trans-${i}`, ky.MOMO({ ...g, transId: v }));
    await ca('MOMO', `kieu-tien-${i}`, ky.MOMO({ ...g, amount: v }));
  }
}
// Mock: thân JSON tuỳ ý, giá trị không phải chuỗi giữ kiểu trong rawData.
{
  const g = goc.MOCK;
  for (const [i, v] of [0, 5, 250000, 250000.5, 1e21, true, false, null, ['250000'], {}].entries()) await ca('MOCK', `kieu-tien-${i}`, ky.MOCK({ ...g, mock_Amount: v }));
  for (const [i, v] of [0, 5, null, ['00'], true, {}].entries()) await ca('MOCK', `kieu-ma-${i}`, ky.MOCK({ ...g, mock_ResponseCode: v }));
  for (const [i, v] of [7, ['x'], null, { a: 1 }].entries()) await ca('MOCK', `kieu-ky-${i}`, { ...ky.MOCK(g), mock_SecureHash: v });
  await ca('MOCK', 'kieu-ky-mang', { ...ky.MOCK(g), mock_SecureHash: [ky.MOCK(g).mock_SecureHash] });
  await ca('MOCK', 'long-nhau', ky.MOCK({ ...g, la: { a: [1, 2] }, lb: [1, [2, null]] }));
}
process.stdout.write(ra.join('\n') + '\n');
process.stderr.write(`p-chuky: ${JSON.stringify(dem)}\n`);
