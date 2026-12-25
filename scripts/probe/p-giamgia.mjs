#!/usr/bin/env node
// scripts/probe/p-giamgia.mjs — corpus bộ tính giảm giá (SP4b lát 3).
//
// Nạp DiscountCalculator THẬT từ dist của Nest (voucher/discount-calculator.js)
// và chạy trên các ca tay rồi các ca sinh bằng PRNG có seed cố định. Tiền ra
// vào là chuỗi: decimal.js của Prisma làm tròn 20 chữ số có nghĩa, bên Go phải
// ra đúng từng chuỗi. Chạy lại cho cùng đầu ra.
//
// Mỗi dòng: {id, don: [[shop, tiền, ship]…], nt?, sh?, vc?, ra}; shop là 4 số
// cuối của id. Mã (nt nền tảng, sh shop, vc ship): [code, 1 nếu phần trăm, giá
// trị, tối thiểu, tối đa, shop?]. ra: [[[shop, giảm, ship]…], nền tảng,
// [[shop, tiền]…], vận chuyển, tổng giảm, phải trả, cảnh báo, chặn].
//
// Chạy (gốc repo Go):
//   node scripts/probe/p-giamgia.mjs > internal/marketing/voucher/testdata/giamgia.jsonl
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { DiscountCalculator } = req(path.join(NEST_BACKEND, 'dist/modules/voucher/discount-calculator.js'));
const { Prisma } = req(path.join(NEST_BACKEND, 'dist/generated/prisma/client.js'));
const D = (s) => new Prisma.Decimal(s);
const tinh = new DiscountCalculator();
const so = (id) => Number(id.slice(-4));
const shop = (i) => `01900000-0000-7000-8000-0000000c${String(i).padStart(4, '0')}`;

let dem = 0;
const ra = [JSON.stringify({ _dau: { script: 'scripts/probe/p-giamgia.mjs', node: process.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } })];
function ca(ten, don, ma = {}) {
  const cp = (c) => c && { id: 'x', code: c.code, kind: c.kind ?? 'DISCOUNT', type: c.type, discountValue: D(c.giaTri), shopId: c.shopId ?? null,
    minOrderValue: c.toiThieu == null ? null : D(c.toiThieu), maxDiscount: c.toiDa == null ? null : D(c.toiDa) };
  const kq = tinh.apply({
    orders: don.map(([s, tien, ship]) => ({ shopId: s, subTotal: D(tien), shippingFee: D(ship) })),
    platformCoupon: cp(ma.nenTang), shippingCoupon: cp(ma.ship),
    shopCoupons: ma.shop && new Map(ma.shop.map((c) => [c.shopId, cp(c)])),
  });
  dem += 1;
  const m = (c) => c && [c.code, c.type === 'PERCENTAGE' ? 1 : 0, c.giaTri, c.toiThieu ?? null, c.toiDa ?? null, ...(c.shopId ? [so(c.shopId)] : [])];
  ra.push(JSON.stringify({ id: ten ?? String(dem), don: don.map(([s, tien, ship]) => [so(s), tien, ship]),
    ...(ma.nenTang && { nt: m(ma.nenTang) }), ...(ma.shop && { sh: ma.shop.map(m) }), ...(ma.ship && { vc: m(ma.ship) }),
    ra: [kq.perOrder.map((o) => [so(o.shopId), o.discount.toString(), o.shippingFee.toString()]),
      kq.breakdown.platform.toString(), [...kq.breakdown.shop].map(([s, v]) => [so(s), v.toString()]),
      kq.breakdown.shipping.toString(), kq.totalDiscount.toString(), kq.finalAmount.toString(), kq.warnings, kq.blocking] }));
}

// Ca tay.
const PT = (giaTri, them = {}) => ({ code: 'PT', type: 'PERCENTAGE', giaTri, ...them });
const CD = (giaTri, them = {}) => ({ code: 'CD', type: 'FIXED_AMOUNT', giaTri, ...them });
const SH = (giaTri, them = {}) => ({ code: 'SHIP', kind: 'SHIPPING', type: 'FIXED_AMOUNT', giaTri, ...them });
const mot = (t) => [[shop(1), t, '30000']];
const ba = [[shop(1), '100000', '30000'], [shop(2), '100000', '30000'], [shop(3), '100000', '30000']];
ca('khong-ma', ba);
ca('khong-don', []);
ca('khong-don-co-ma', [], { nenTang: PT('10'), ship: SH('1000') });
ca('spec-5.6', mot('99999'), { nenTang: PT('12.5') });
ca('phan-tram-cham-tran', mot('1000000'), { nenTang: PT('50', { toiDa: '100000' }) });
ca('phan-tram-dung-tran', mot('200000'), { nenTang: PT('50', { toiDa: '100000' }) });
ca('phan-tram-tren-100', mot('100000'), { nenTang: PT('150') });
ca('co-dinh-hon-don', mot('50000'), { nenTang: CD('80000') });
ca('toi-thieu-vua-dung', mot('100000'), { nenTang: CD('1000', { toiThieu: '100000' }) });
ca('toi-thieu-thieu-1', mot('99999'), { nenTang: CD('1000', { toiThieu: '100000' }) });
ca('hamilton-100-3', ba, { nenTang: CD('100') });
ca('hamilton-1-3', ba, { nenTang: CD('1') });
ca('hamilton-le', ba, { nenTang: CD('0.5') });
ca('hamilton-le-hon', ba, { nenTang: CD('100.5') });
ca('shop-roi-nen-tang', ba, { shop: [CD('50000', { code: 'S1', shopId: shop(1) })], nenTang: PT('10', { toiThieu: '250000' }) });
ca('shop-lam-hut-toi-thieu', ba, { shop: [CD('50001', { code: 'S1', shopId: shop(1) })], nenTang: PT('10', { toiThieu: '250000' }) });
ca('shop-an-het', mot('1000'), { shop: [CD('5000', { code: 'S1', shopId: shop(1) })], nenTang: CD('10') });
ca('shop-khong-co-trong-don', ba, { shop: [CD('5000', { code: 'S9', shopId: shop(9) })] });
ca('shop-thieu-toi-thieu', ba, { shop: [CD('5000', { code: 'S1', shopId: shop(1), toiThieu: '100001' })] });
ca('ship-du', ba, { ship: SH('90000') });
ca('ship-thua', ba, { ship: SH('500000') });
ca('ship-it', ba, { ship: SH('10000') });
ca('ship-phan-tram', ba, { ship: SH('50', { type: 'PERCENTAGE' }) });
ca('ship-toi-thieu', ba, { ship: SH('10000', { toiThieu: '300001' }) });
ca('ship-phi-0', [[shop(1), '100000', '0']], { ship: SH('10000') });
ca('ca-ba', ba, { shop: [PT('33.3333', { code: 'S2', shopId: shop(2) }), CD('777', { code: 'S1', shopId: shop(1) })], nenTang: PT('7.77', { toiDa: '9999' }), ship: SH('45000') });
ca('tat-ca-chan', mot('1'), { shop: [CD('1', { code: 'S1', shopId: shop(1), toiThieu: '2' })], nenTang: CD('1', { toiThieu: '2.5' }), ship: SH('1', { toiThieu: '3' }) });
ca('lon-nhat', Array.from({ length: 8 }, (_, i) => [shop(i + 1), '999999999999999', '30000']), { nenTang: PT('33.3333') });
ca('lon-nhat-le', Array.from({ length: 7 }, (_, i) => [shop(i + 1), '999999999999999.9999', '30000']), { nenTang: PT('99.9999') });

// Ca sinh.
let s0 = 0x4b3;
const rnd = () => { s0 = (s0 + 0x6d2b79f5) | 0; let t = Math.imul(s0 ^ (s0 >>> 15), 1 | s0); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
const nguyen = (a, b) => a + Math.floor(rnd() * (b - a + 1));
const chon = (...m) => m[nguyen(0, m.length - 1)];
const tien = () => {
  const n = String(chon(nguyen(0, 9), nguyen(1, 999) * 1000, nguyen(1, 99999999), nguyen(1, 999999999) * 1000 + nguyen(0, 999)));
  return rnd() < 0.12 ? n + chon('.5', '.0001', '.3333', '.9999') : n;
};
const giam = (code, them = {}) => {
  const pt = rnd() < 0.5;
  return { code, type: pt ? 'PERCENTAGE' : 'FIXED_AMOUNT', giaTri: pt ? chon('5', '10', '12.5', '33.3333', '99.99', '100', '150', '0.0001', String(nguyen(1, 99))) : tien(),
    ...(rnd() < 0.35 ? { toiThieu: tien() } : {}), ...(rnd() < 0.4 ? { toiDa: tien() } : {}), ...them };
};
for (let i = 0; i < 3200; i++) {
  const n = nguyen(1, 8);
  const bang = rnd() < 0.15 ? tien() : null;
  const don = Array.from({ length: n }, (_, k) => [shop(k + 1), bang ?? tien(), chon('30000', '30000', '30000', '0', '12345')]);
  const ma = {};
  if (rnd() < 0.7) ma.nenTang = giam('NT');
  if (rnd() < 0.5) { const k = nguyen(1, n); ma.shop = Array.from({ length: Math.min(k, 3) }, (_, j) => giam(`S${j}`, { shopId: shop(((j * 3) % n) + 1) })).filter((c, j, m) => m.findIndex((x) => x.shopId === c.shopId) === j); }
  if (rnd() < 0.4) ma.ship = giam('VC', { kind: 'SHIPPING' });
  ca(null, don, ma);
}
process.stdout.write(ra.join('\n') + '\n');
process.stderr.write(`p-giamgia: ${dem} ca\n`);
