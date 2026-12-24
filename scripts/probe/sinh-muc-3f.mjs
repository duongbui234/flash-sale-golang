#!/usr/bin/env node
// scripts/probe/sinh-muc-3f.mjs — sinh test/golden/offline/voucher.muc.jsonl:
// biến thể một bước cho 15 route voucher của lát 3f trên seed
// test/testdb/seed/voucher-ks3f.sql (+ voucher-ks3f.redis.json).
//
//   node scripts/probe/sinh-muc-3f.mjs test/golden/offline/voucher.muc.jsonl
//
// Quy trình lát nhanh (docs/superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md);
// chuỗi nhiều bước nằm ở replaydiff.KichBan3f.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const JSON_CT = 'application/json';
const P = (s) => '01900000-0000-7000-8000-' + s;
const E = (s) => P('0000000e' + s);
const K = (s) => P('0000000b' + s);
const SHOP = P('0000000c0001');
const SHOP4 = P('0000000c0004');
const KHONG_CO = P('0000000effff');
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  seller2: [U('000000049944'), 'off-seller2'],
  seller4: [U('000000049946'), 'off-seller4'],
  user2: [U('000000049945'), 'off-user2'],
};

const dong = [];
function muc(id, method, path, { auth = 'SELLER', csrf = 'co', body, ct = JSON_CT, phien, ms } = {}) {
  const m = { module: 'voucher', method, path: '/api/v1' + path, auth, csrf, msDongHo: ms ?? MS };
  if (phien) [m.sub, m.sid] = PHIEN[phien];
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    m.contentType = ct;
  }
  dong.push({ id: 'vc-off-' + id, muc: m });
}
function caAuth(tien, method, path, { auth = 'SELLER', body, ghi = true } = {}) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  muc(`${tien}-token-rac`, method, path, { auth: null, body });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  if (ghi) {
    muc(`${tien}-csrf-lech`, method, path, { auth, csrf: 'lech', body });
    muc(`${tien}-csrf-thieu`, method, path, { auth, csrf: 'khong', body });
  }
}
function caRole(tien, method, path, opt = {}) {
  for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`${tien}-role-${r.toLowerCase()}`, method, path, { ...opt, auth: r });
}
const q = (path, o) => path + (o ? '?' + o : '');

// ── GET /vouchers ─────────────────────────────────────────────────────────
caAuth('list', 'GET', '/vouchers', { ghi: false });
caRole('list', 'GET', '/vouchers');
const qList = ['kind=DISCOUNT', 'kind=SHIPPING', `shopId=${SHOP}`, `shopId=${SHOP4}`, `shopId=${SHOP.toUpperCase()}`,
  `shopId=${KHONG_CO}`, 'limit=1', 'limit=2', 'limit=50', 'limit=3&kind=DISCOUNT', `cursor=${E('000c')}`,
  `cursor=${E('0004')}`, `cursor=${E('0003')}&limit=1`, `cursor=${E('0009')}`, `cursor=${KHONG_CO}`, 'cursor=abc',
  `cursor=${E('0001').toUpperCase()}`, 'cursor=', 'limit=0', 'limit=51', 'limit=abc', 'limit=1.5', 'limit=', 'kind=',
  'kind=discount', 'shopId=abc', 'shopId=', 'hacker=1', 'cursor=a&cursor=b', 'limit=1&limit=2', 'kind=DISCOUNT&shopId=' + SHOP,
  'limit=%31', 'kind=%44ISCOUNT'];
qList.forEach((o, i) => muc(`list-q${i}`, 'GET', q('/vouchers', o)));

// ── GET /vouchers/my ──────────────────────────────────────────────────────
caAuth('my', 'GET', '/vouchers/my', { ghi: false });
caRole('my', 'GET', '/vouchers/my');
muc('my-seller2', 'GET', '/vouchers/my', { phien: 'seller2' });
muc('my-user2', 'GET', '/vouchers/my', { phien: 'user2' });
['status=usable', 'status=used', 'status=expired', 'status=', 'status=USABLE', 'status=abc', 'limit=1', 'limit=2',
  `cursor=${P('0000000a0004')}`, `cursor=${P('0000000a0002')}&limit=1`, `cursor=${P('0000000a0005')}`, 'cursor=rac',
  'limit=0', 'limit=99', 'status=usable&limit=1', 'hacker=x', 'status=used&status=usable'].forEach((o, i) =>
  muc(`my-q${i}`, 'GET', q('/vouchers/my', o), { auth: 'USER' }));
muc('my-het-han-dong-ho', 'GET', '/vouchers/my?status=usable', { auth: 'USER', ms: Date.UTC(2026, 11, 10) });
muc('my-het-han-bien', 'GET', '/vouchers/my?status=expired', { auth: 'USER', ms: Date.UTC(2026, 11, 10) });

// ── GET /vouchers/:code ───────────────────────────────────────────────────
caAuth('code', 'GET', '/vouchers/PLAT10', { ghi: false });
const codes = ['PLAT10', 'plat10', 'SHIP15', 'SHOP20', 'SHOP4', 'HETHAN', 'SAPTOI', 'CAMPTAT', 'TATROI', 'DAXOA', 'HETLUOT',
  'SHOPMOI', 'M%C3%A3%20Vi%E1%BB%87t%2050%25', 'KHONGCO', 'claim', 'PLAT10%2F', 'a%00b', 'PLAT10%20'];
codes.forEach((c, i) => muc(`code-${i}`, 'GET', '/vouchers/' + c, { auth: 'USER' }));
muc('code-admin', 'GET', '/vouchers/DAXOA', { auth: 'ADMIN' });

// ── POST /vouchers/claim ──────────────────────────────────────────────────
caAuth('claim', 'POST', '/vouchers/claim', { auth: 'USER', body: { code: 'Mã Việt 50%' } });
muc('claim-seller', 'POST', '/vouchers/claim', { body: { code: 'Mã Việt 50%' } });
muc('claim-admin', 'POST', '/vouchers/claim', { auth: 'ADMIN', body: { code: 'Mã Việt 50%' } });
for (const c of ['Mã Việt 50%', 'PLAT10', 'SHIP15', 'SHOP20', 'SHOP4', 'HETHAN', 'SAPTOI', 'CAMPTAT', 'TATROI', 'DAXOA', 'HETLUOT',
  'SHOPMOI', 'KHONGCO', 'plat10']) {
  muc(`claim-user-${c.replace(/[^A-Za-z0-9]/g, '')}`, 'POST', '/vouchers/claim', { auth: 'USER', body: { code: c } });
  muc(`claim-user2-${c.replace(/[^A-Za-z0-9]/g, '')}`, 'POST', '/vouchers/claim', { phien: 'user2', auth: 'USER', body: { code: c } });
}
muc('claim-user2-gan-het', 'POST', '/vouchers/claim', { phien: 'user2', auth: 'USER', body: { code: 'SHOP20' }, ms: Date.UTC(2026, 10, 20, 12) });
muc('claim-user2-dung-het', 'POST', '/vouchers/claim', { phien: 'user2', auth: 'USER', body: { code: 'SHOP20' }, ms: Date.UTC(2026, 10, 20, 12, 0, 0, 500) });
muc('claim-user2-truoc-bat-dau', 'POST', '/vouchers/claim', { phien: 'user2', auth: 'USER', body: { code: 'SAPTOI' }, ms: Date.UTC(2027, 0, 1) });
muc('claim-user2-dong-ho-dau', 'POST', '/vouchers/claim', { phien: 'user2', auth: 'USER', body: { code: 'PLAT10' }, ms: Date.UTC(2026, 10, 1) });
const dtoClaim = { rong: {}, ngan: { code: 'ab' }, dai: { code: 'x'.repeat(65) }, so: { code: 123 }, null: { code: null },
  thua: { code: 'PLAT10', hacker: 1 }, html: { code: '<b>PLAT10</b>' }, nul: '{"code":"PL\\u0000T10"}', surrogate: '{"code":"\\ud83dabc"}',
  mang: '[]', sai: '{"code":', chuoi: '"PLAT10"' };
for (const [k, b] of Object.entries(dtoClaim)) muc(`claim-dto-${k}`, 'POST', '/vouchers/claim', { auth: 'USER', body: b });
muc('claim-khong-than', 'POST', '/vouchers/claim', { auth: 'USER' });
muc('claim-text-plain', 'POST', '/vouchers/claim', { auth: 'USER', body: '{"code":"SHIP15"}', ct: 'text/plain' });

// ── GET /shops/:shopId/vouchers ───────────────────────────────────────────
caAuth('shop', 'GET', `/shops/${SHOP}/vouchers`, { ghi: false });
caRole('shop', 'GET', `/shops/${SHOP}/vouchers`);
[[SHOP, ''], [SHOP4, ''], [SHOP.toUpperCase(), ''], [P('0000000cffff'), ''], ['abc', ''], ['abc', 'limit=0'], [SHOP, 'limit=0'],
  [SHOP, 'limit=1'], [SHOP, `cursor=${E('000b')}`], [SHOP, `cursor=${E('0003')}&limit=1`], [SHOP, 'cursor=rac'], [SHOP, 'kind=SHIPPING'],
  [SHOP, 'hacker=1'], ['me', ''], [SHOP.replace(/-/g, ''), ''], [`{${SHOP}}`, '']]
  .forEach(([s, o], i) => muc(`shop-q${i}`, 'GET', q(`/shops/${s}/vouchers`, o), { auth: 'USER' }));

// ── POST /dashboard/vouchers ──────────────────────────────────────────────
// Tiền voucher là số nguyên đồng từ Nest 3533369 (QĐ4b-16): minOrderValue và
// maxDiscount @Matches(/^\d+$/), FIXED_AMOUNT lẻ ⇒ 400 VOUCHER_AMOUNT_NOT_INTEGER
// ở service; PERCENTAGE vẫn nhận số lẻ. Thân mẫu tiền nguyên để biến thể đi tới
// service; tiền lẻ là biến thể riêng (*-le*, phan-tram-*).
const TAO = { campaignName: 'Sale <b>đêm</b>', code: 'SELLER-NEW', type: 'FIXED_AMOUNT', discountValue: '15000',
  minOrderValue: '100000', maxDiscount: '20000', usageLimit: 50, perUserLimit: 2,
  startDate: '2026-11-15T00:00:00.000Z', endDate: '2026-12-15T00:00:00.000Z' };
const tao = (x = {}) => ({ ...TAO, ...x });
caAuth('stao', 'POST', '/dashboard/vouchers', { body: TAO });
muc('stao-user', 'POST', '/dashboard/vouchers', { auth: 'USER', body: TAO });
muc('stao-admin-khong-shop', 'POST', '/dashboard/vouchers', { auth: 'ADMIN', body: TAO });
muc('stao-seller4-khong-shop', 'POST', '/dashboard/vouchers', { phien: 'seller4', body: TAO });
muc('stao-seller4-dto-sai', 'POST', '/dashboard/vouchers', { phien: 'seller4', body: {} });
muc('stao-seller2', 'POST', '/dashboard/vouchers', { phien: 'seller2', body: tao({ code: 'S2-NEW' }) });
muc('stao-seller4-co-dinh-le', 'POST', '/dashboard/vouchers', { phien: 'seller4', body: tao({ discountValue: '15000.5' }) });
muc('stao-seller2-co-dinh-le', 'POST', '/dashboard/vouchers', { phien: 'seller2', body: tao({ code: 'S2-LE', discountValue: '0.01' }) });
const sTao = {
  ok: TAO,
  'khong-ten': tao({ campaignName: undefined }),
  'ten-null': tao({ campaignName: null }),
  'ten-rong': tao({ campaignName: '' }),
  'ten-chi-the': tao({ campaignName: '<i></i>' }),
  'code-html': tao({ code: '<b>abc</b>' }),
  'code-trung': tao({ code: 'PLAT10' }),
  'code-trung-xoa': tao({ code: 'DAXOA' }),
  'code-hoa-thuong': tao({ code: 'plat10' }),
  'min-null': tao({ minOrderValue: null, maxDiscount: null }),
  'min-0': tao({ minOrderValue: '0', maxDiscount: '0' }),
  'min-am': tao({ minOrderValue: '-1' }),
  'gia-tri-cham': tao({ discountValue: '.5' }),
  'gia-tri-cong': tao({ discountValue: '+12.34567' }),
  'gia-tri-00': tao({ discountValue: '007' }),
  'gia-tri-tran': tao({ discountValue: '123456789012345.9999' }),
  'gia-tri-qua-tran': tao({ discountValue: '1234567890123456' }),
  'gia-tri-dai': tao({ discountValue: '0.' + '0'.repeat(30) + '1' }),
  'gia-tri-am': tao({ discountValue: '-5' }),
  'phan-tram': tao({ type: 'PERCENTAGE', discountValue: '100' }),
  'limit-0': tao({ usageLimit: 0, perUserLimit: 0 }),
  'limit-max': tao({ usageLimit: 1000000, perUserLimit: 100 }),
  'ngay-chi-ngay': tao({ startDate: '2026-11-15', endDate: '2026-12-15' }),
  'ngay-dia-phuong': tao({ startDate: '2026-11-15T07:00', endDate: '2026-12-15T07:00:00' }),
  'ngay-offset': tao({ startDate: '2026-11-15T07:00:00+07:00', endDate: '2026-12-15T23:59:59.9999-05:30' }),
  'ngay-30-2': tao({ startDate: '2026-02-30T00:00:00Z' }),
  'ngay-24h': tao({ endDate: '2026-12-31T24:00:00Z' }),
  'ngay-9999-24h': tao({ endDate: '9999-12-31T24:00:00Z' }),
  'ngay-nam-0': tao({ startDate: '0000-01-01T00:00:00Z' }),
  'ngay-nam-am': tao({ startDate: '-000001-01-01T00:00:00Z' }),
  'ngay-nam-mo-rong': tao({ endDate: '+010000-01-01T00:00:00Z' }),
  'ngay-tuan': tao({ startDate: '2026-W47', endDate: '2026-W52-7' }),
  'ngay-thu-tu': tao({ startDate: '2026-319' }),
  'ngay-sai': tao({ startDate: '2026-13-01' }),
  'ngay-nguoc': tao({ startDate: '2026-12-31T00:00:00Z', endDate: '2026-01-01T00:00:00Z' }),
  'ngay-phut-60': tao({ endDate: '2026-12-01T10:60:00Z' }),
  'ngay-giay-thap-phan': tao({ endDate: '2026-12-01T10:00:00,5Z' }),
  rong: {},
  'thua-key': tao({ kind: 'SHIPPING', shopId: SHOP4, isActive: false }),
  'type-sai': tao({ type: 'BOGO' }),
  'usage-am': tao({ usageLimit: -1 }),
  'usage-le': tao({ usageLimit: 1.5 }),
  'usage-chuoi': tao({ usageLimit: '5' }),
  'per-qua': tao({ perUserLimit: 101 }),
  'gia-tri-so': tao({ discountValue: 15000 }),
  'gia-tri-mu': tao({ discountValue: '1e3' }),
  mang: '[]',
  'co-dinh-le': tao({ discountValue: '15000.5' }),
  'co-dinh-le-00': tao({ discountValue: '15000.00' }),
  'co-dinh-cong': tao({ discountValue: '+15000' }),
  'co-dinh-am-0': tao({ discountValue: '-0' }),
  'co-dinh-le-code-trung': tao({ discountValue: '0.5', code: 'PLAT10' }),
  'co-dinh-le-max-le': tao({ discountValue: '1.5', maxDiscount: '2.5' }),
  'phan-tram-12-5': tao({ type: 'PERCENTAGE', discountValue: '12.5' }),
  'phan-tram-cham': tao({ type: 'PERCENTAGE', discountValue: '.5' }),
  'phan-tram-cong': tao({ type: 'PERCENTAGE', discountValue: '+12.34567' }),
  'phan-tram-tran': tao({ type: 'PERCENTAGE', discountValue: '123456789012345.9999' }),
  'phan-tram-dai': tao({ type: 'PERCENTAGE', discountValue: '0.' + '0'.repeat(30) + '1' }),
  'phan-tram-am': tao({ type: 'PERCENTAGE', discountValue: '-5' }),
  'max-le': tao({ maxDiscount: '20000.25' }),
  'max-so': tao({ maxDiscount: 20000 }),
  'max-am': tao({ maxDiscount: '-5' }),
  'max-le-phan-tram': tao({ type: 'PERCENTAGE', discountValue: '12.5', maxDiscount: '50000.5' }),
  'min-le': tao({ minOrderValue: '100000.5' }),
  'min-mu': tao({ minOrderValue: '1e3' }),
  'min-cong': tao({ minOrderValue: '+5' }),
  'min-khoang': tao({ minOrderValue: ' 5' }),
  'min-00': tao({ minOrderValue: '007', maxDiscount: '000' }),
  'min-so-le': tao({ minOrderValue: 0.5 }),
};
for (const [k, b] of Object.entries(sTao)) muc(`stao-${k}`, 'POST', '/dashboard/vouchers', { body: b });
muc('stao-text-plain', 'POST', '/dashboard/vouchers', { body: JSON.stringify(TAO), ct: 'text/plain' });

// ── GET /dashboard/vouchers ───────────────────────────────────────────────
caAuth('slist', 'GET', '/dashboard/vouchers', { ghi: false });
caRole('slist', 'GET', '/dashboard/vouchers');
muc('slist-seller2', 'GET', '/dashboard/vouchers', { phien: 'seller2' });
muc('slist-seller4', 'GET', '/dashboard/vouchers', { phien: 'seller4' });
muc('slist-seller4-q-sai', 'GET', '/dashboard/vouchers?limit=0', { phien: 'seller4' });
['limit=1', 'limit=2', `cursor=${E('000b')}`, `cursor=${E('0004')}`, `cursor=${E('0001')}&limit=2`, 'cursor=rac', 'kind=SHIPPING',
  `shopId=${SHOP4}`, 'limit=0', 'kind=sai', 'hacker=1', 'cursor='].forEach((o, i) =>
  muc(`slist-q${i}`, 'GET', q('/dashboard/vouchers', o)));

// ── PATCH /dashboard/vouchers/:id ─────────────────────────────────────────
const dv = (id) => `/dashboard/vouchers/${id}`;
caAuth('ssua', 'PATCH', dv(E('000b')), { body: { usageLimit: 5 } });
muc('ssua-user', 'PATCH', dv(E('000b')), { auth: 'USER', body: { usageLimit: 5 } });
muc('ssua-admin', 'PATCH', dv(E('000b')), { auth: 'ADMIN', body: { usageLimit: 5 } });
muc('ssua-seller2', 'PATCH', dv(E('000b')), { phien: 'seller2', body: { usageLimit: 5 } });
muc('ssua-seller2-cua-minh', 'PATCH', dv(E('0004')), { phien: 'seller2', body: { isActive: false } });
muc('ssua-seller4', 'PATCH', dv(E('000b')), { phien: 'seller4', body: {} });
const sSua = [
  ['000b', { usageLimit: 5 }], ['000b', { usageLimit: 0 }], ['000b', { usageLimit: 1000000 }], ['000b', { isActive: false }],
  ['000b', { isActive: true }], ['000b', {}], ['000b', { endDate: '2026-11-25T00:00:00Z' }], ['000b', { endDate: '2026-11-20T12:00:00.500Z' }],
  ['000b', { endDate: '2026-11-20T12:00:00.499Z' }], ['000b', { endDate: '2026-11-20T19:00:00.5+07:00' }], ['000b', { endDate: '2026-11-21' }],
  ['000b', { endDate: '2026-02-30T00:00:00Z' }], ['000b', { endDate: '9999-12-31T24:00:00Z' }], ['000b', { endDate: '0000-06-01T00:00:00Z' }],
  ['000b', { endDate: '+010000-01-01T00:00:00Z' }], ['000b', { endDate: '2026-11-25T00:00:00Z', usageLimit: 3, isActive: false }],
  ['000b', { usageLimit: null }], ['000b', { isActive: null }], ['000b', { endDate: null }], ['000b', { endDate: '2026-12-01T00:00:00Z', isActive: null }],
  ['000b', { endDate: '2026-02-30T00:00:00Z', usageLimit: null }], ['000b', { endDate: '' }],
  ['0003', { usageLimit: 1 }], ['0003', { usageLimit: 2 }], ['0003', { usageLimit: 20 }], ['0003', { usageLimit: 0 }], ['0003', { usageLimit: null }],
  ['0003', { endDate: '2026-11-19T00:00:00Z', usageLimit: 1 }], ['0003', { usageLimit: 1, endDate: '2026-11-19T00:00:00Z' }],
  ['0008', { isActive: true }], ['0009', { isActive: true }], ['0004', { isActive: false }], ['0001', { usageLimit: 200 }],
  ['ffff', { usageLimit: 1 }],
  ['000b', { usageLimit: -1 }], ['000b', { usageLimit: 1.5 }], ['000b', { isActive: 'true' }], ['000b', { endDate: 'mai' }],
  ['000b', { hacker: 1 }], ['000b', '[]'], ['000b', '{"usageLimit":'],
];
sSua.forEach(([e, b], i) => muc(`ssua-${i}`, 'PATCH', dv(E(e)), { body: b }));
muc('ssua-id-sai', 'PATCH', dv('abc'), { body: { usageLimit: 1 } });
muc('ssua-id-sai-than-sai', 'PATCH', dv('abc'), { body: { usageLimit: -1 } });
muc('ssua-id-hoa', 'PATCH', dv(E('000b').toUpperCase()), { body: { isActive: false } });
muc('ssua-khong-than', 'PATCH', dv(E('000b')));

// ── DELETE /dashboard/vouchers/:id ────────────────────────────────────────
caAuth('sxoa', 'DELETE', dv(E('000b')));
muc('sxoa-user', 'DELETE', dv(E('000b')), { auth: 'USER' });
for (const e of ['000b', '0003', '0008', '0009', '0004', '0001', 'ffff']) muc(`sxoa-${e}`, 'DELETE', dv(E(e)));
muc('sxoa-seller2-cua-minh', 'DELETE', dv(E('0004')), { phien: 'seller2' });
muc('sxoa-id-sai', 'DELETE', dv('abc'));
muc('sxoa-co-than', 'DELETE', dv(E('000b')), { body: { hacker: 1 } });

// ── GET /dashboard/vouchers/:id/stats ─────────────────────────────────────
caAuth('stats', 'GET', dv(E('0003')) + '/stats', { ghi: false });
muc('stats-user', 'GET', dv(E('0003')) + '/stats', { auth: 'USER' });
for (const e of ['0003', '000b', '0008', '0009', '0004', '0001', 'ffff']) muc(`stats-${e}`, 'GET', dv(E(e)) + '/stats');
muc('stats-seller2', 'GET', dv(E('0004')) + '/stats', { phien: 'seller2' });
muc('stats-id-sai', 'GET', dv('abc') + '/stats');
muc('stats-co-query', 'GET', dv(E('0003')) + '/stats?hacker=1');

// ── POST /admin/vouchers ──────────────────────────────────────────────────
const ATAO = { code: 'ADMIN-NEW', kind: 'DISCOUNT', type: 'PERCENTAGE', discountValue: '7.5', usageLimit: 1000, perUserLimit: 1,
  startDate: '2026-11-15T00:00:00.000Z', endDate: '2027-01-15T00:00:00.000Z' };
const atao = (x = {}) => ({ ...ATAO, ...x });
caAuth('atao', 'POST', '/admin/vouchers', { auth: 'ADMIN', body: ATAO });
muc('atao-seller', 'POST', '/admin/vouchers', { body: ATAO });
muc('atao-user', 'POST', '/admin/vouchers', { auth: 'USER', body: ATAO });
const aTao = {
  ok: ATAO,
  'ship': atao({ kind: 'SHIPPING', type: 'FIXED_AMOUNT', discountValue: '30000', code: 'SHIP-NEW' }),
  'ten': atao({ campaignName: 'Black Friday' }),
  'ten-null': atao({ campaignName: null }),
  'campaign-co': atao({ campaignId: K('0001') }),
  'campaign-hoa': atao({ campaignId: K('0001').toUpperCase() }),
  'campaign-khong-co': atao({ campaignId: P('0000000bffff') }),
  'campaign-co-ngay-v8-sai': atao({ campaignId: K('0001'), startDate: '2026-02-30T00:00:00Z', endDate: '0000-01-01' }),
  'campaign-null': atao({ campaignId: null }),
  'campaign-rong': atao({ campaignId: '' }),
  'campaign-het': atao({ campaignId: K('0002') }),
  'code-trung': atao({ code: 'SHOP20' }),
  'code-trung-campaign-co': atao({ code: 'SHOP20', campaignId: K('0001') }),
  'gia-tri-qua-tran': atao({ discountValue: '99999999999999999' }),
  'min-qua-tran': atao({ minOrderValue: '1234567890123456' }),
  'usage-max': atao({ usageLimit: 10000000 }),
  'usage-qua': atao({ usageLimit: 10000001 }),
  'ngay-nam-0': atao({ endDate: '0000-12-31T00:00:00Z' }),
  'ngay-30-2': atao({ endDate: '2026-02-30' }),
  'ngay-9999': atao({ endDate: '9999-12-31T24:00:00Z' }),
  'kind-sai': atao({ kind: 'FREESHIP' }),
  'kind-thieu': atao({ kind: undefined }),
  rong: {},
  'thua-key': atao({ shopId: SHOP }),
  'co-dinh-le': atao({ type: 'FIXED_AMOUNT', discountValue: '30000.5' }),
  'co-dinh-le-ship': atao({ kind: 'SHIPPING', type: 'FIXED_AMOUNT', discountValue: '15000.75', code: 'SHIP-LE' }),
  'co-dinh-le-campaign-co': atao({ type: 'FIXED_AMOUNT', discountValue: '1.5', campaignId: K('0001') }),
  'co-dinh-le-campaign-khong-co': atao({ type: 'FIXED_AMOUNT', discountValue: '1.5', campaignId: P('0000000bffff') }),
  'co-dinh-le-code-trung': atao({ type: 'FIXED_AMOUNT', discountValue: '9.99', code: 'SHOP20' }),
  'co-dinh-cham': atao({ type: 'FIXED_AMOUNT', discountValue: '.5' }),
  'co-dinh-nguyen': atao({ type: 'FIXED_AMOUNT', discountValue: '30000', minOrderValue: '100000', maxDiscount: '30000' }),
  'phan-tram-12-5': atao({ discountValue: '12.5' }),
  'phan-tram-dai': atao({ discountValue: '33.3333333333' }),
  'max-le': atao({ maxDiscount: '50000.5' }),
  'max-so': atao({ maxDiscount: 1000 }),
  'max-mu': atao({ maxDiscount: '1e3' }),
  'min-le': atao({ minOrderValue: '0.5' }),
  'min-am': atao({ minOrderValue: '-5' }),
  'min-le-max-le': atao({ minOrderValue: '1.5', maxDiscount: '2.5' }),
};
for (const [k, b] of Object.entries(aTao)) muc(`atao-${k}`, 'POST', '/admin/vouchers', { auth: 'ADMIN', body: b });

// ── GET /admin/vouchers ───────────────────────────────────────────────────
caAuth('alist', 'GET', '/admin/vouchers', { auth: 'ADMIN', ghi: false });
caRole('alist', 'GET', '/admin/vouchers');
['kind=SHIPPING', 'kind=DISCOUNT', `shopId=${SHOP}`, `shopId=${SHOP4}`, 'limit=1', 'limit=3', `cursor=${E('000c')}`, `cursor=${E('0004')}&limit=2`,
  `cursor=${E('0009')}`, 'cursor=rac', 'isActive=false', `campaignId=${K('0002')}`, 'limit=0', 'kind=x', 'shopId=x', 'hacker=1',
  'limit=50', `kind=DISCOUNT&shopId=${SHOP}&limit=2`].forEach((o, i) => muc(`alist-q${i}`, 'GET', q('/admin/vouchers', o), { auth: 'ADMIN' }));

// ── PATCH /admin/vouchers/:id ─────────────────────────────────────────────
const av = (id) => `/admin/vouchers/${id}`;
caAuth('asua', 'PATCH', av(E('0001')), { auth: 'ADMIN', body: { isActive: false } });
muc('asua-seller', 'PATCH', av(E('0001')), { body: { isActive: false } });
const aSua = [
  ['0001', { isActive: false }], ['0001', { usageLimit: 2 }], ['0001', { usageLimit: 5 }], ['0001', { usageLimit: 0 }],
  ['0001', { endDate: '2026-11-10T00:00:00Z' }], ['0001', { endDate: '2026-11-20T00:00:00Z', usageLimit: 2 }],
  ['0001', { endDate: '2026-02-30T00:00:00Z' }], ['0001', { endDate: '0000-01-01T00:00:00Z' }], ['0001', { endDate: '9999-12-31T24:00:00Z' }],
  ['0001', {}], ['0001', { usageLimit: null }], ['0001', { isActive: null, endDate: '2027-01-01T00:00:00Z' }],
  ['0009', { isActive: true }], ['0003', { usageLimit: 1 }], ['000a', { usageLimit: 4 }], ['ffff', { isActive: false }],
  ['ffff', { endDate: '2026-02-30T00:00:00Z' }], ['0001', { usageLimit: 1000001 }], ['0001', { hacker: 1 }],
];
aSua.forEach(([e, b], i) => muc(`asua-${i}`, 'PATCH', av(E(e)), { auth: 'ADMIN', body: b }));
muc('asua-id-sai', 'PATCH', av('abc'), { auth: 'ADMIN', body: {} });
muc('asua-id-sai-than-sai', 'PATCH', av('abc'), { auth: 'ADMIN', body: { usageLimit: 'x' } });

// ── DELETE /admin/vouchers/:id ────────────────────────────────────────────
caAuth('axoa', 'DELETE', av(E('0001')), { auth: 'ADMIN' });
muc('axoa-seller', 'DELETE', av(E('0001')), {});
for (const e of ['0001', '0003', '0009', 'ffff']) muc(`axoa-${e}`, 'DELETE', av(E(e)), { auth: 'ADMIN' });
muc('axoa-id-sai', 'DELETE', av('abc'), { auth: 'ADMIN' });

// ── GET /admin/vouchers/:id/audit ─────────────────────────────────────────
caAuth('audit', 'GET', av(E('0003')) + '/audit', { auth: 'ADMIN', ghi: false });
muc('audit-seller', 'GET', av(E('0003')) + '/audit', {});
muc('audit-user', 'GET', av(E('0003')) + '/audit', { auth: 'USER' });
for (const e of ['0003', '0001', '0002', 'ffff']) muc(`audit-${e}`, 'GET', av(E(e)) + '/audit', { auth: 'ADMIN' });
muc('audit-id-sai', 'GET', av('abc') + '/audit', { auth: 'ADMIN' });
muc('audit-id-hoa', 'GET', av(E('0003').toUpperCase()) + '/audit', { auth: 'ADMIN' });

const ra = process.argv[2];
if (!ra) throw new Error('thiếu file ra');
const ids = new Set();
for (const d of dong) {
  if (ids.has(d.id)) throw new Error('id trùng ' + d.id);
  ids.add(d.id);
}
fs.writeFileSync(ra, dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.log(`${dong.length} biến thể → ${ra}`);
