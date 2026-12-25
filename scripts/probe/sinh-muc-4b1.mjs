#!/usr/bin/env node
// scripts/probe/sinh-muc-4b1.mjs — sinh test/golden/offline/cart.muc.jsonl:
// biến thể một bước cho 7 route giỏ hàng của SP4b lát 1 trên seed
// test/testdb/seed/cart-ks4b1.sql (+ cart-ks4b1.redis.json).
//
//   node scripts/probe/sinh-muc-4b1.mjs test/golden/offline/cart.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan4b1.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const JSON_CT = 'application/json';
const P = (s) => '01900000-0000-7000-8000-' + s;
const SKU = (n) => P('0000000f00' + String(n).padStart(2, '0'));
const DONG = (s) => P('00000000' + s);
const KHONG_CO = P('0000000fffff');
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  user2: [U('000000049945'), 'off-user2'], // không giỏ
  user3: [U('000000049942'), 'off-user3'], // chỉ giỏ khoá
  user4: [U('000000049943'), 'off-user4'], // đủ 100 dòng
  user5: [U('000000049948'), 'off-user5'], // hai giỏ ACTIVE
  user6: [U('000000049949'), 'off-user6'], // dòng có vấn đề
};

const dong = [];
function muc(id, method, path, { auth = 'USER', csrf = 'co', body, ct = JSON_CT, phien } = {}) {
  const m = { module: 'cart', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (phien) [m.sub, m.sid] = PHIEN[phien];
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    m.contentType = ct;
  }
  dong.push({ id: 'gio-off-' + id, muc: m });
}
function caAuth(tien, method, path, { body, ghi = true } = {}) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  muc(`${tien}-token-rac`, method, path, { auth: null, body });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  if (ghi) {
    muc(`${tien}-csrf-lech`, method, path, { csrf: 'lech', body });
    muc(`${tien}-csrf-thieu`, method, path, { csrf: 'khong', body });
  }
}
function caRole(tien, method, path, opt = {}) {
  for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`${tien}-role-${r.toLowerCase()}`, method, path, { ...opt, auth: r });
}
function caPhien(tien, method, path, opt = {}) {
  for (const p of Object.keys(PHIEN)) muc(`${tien}-${p}`, method, path, { ...opt, phien: p });
}

// ── GET /cart, GET /cart/validation ───────────────────────────────────────
for (const [tien, path] of [['xem', '/cart'], ['kiem', '/cart/validation']]) {
  caAuth(tien, 'GET', path, { ghi: false });
  caRole(tien, 'GET', path);
  caPhien(tien, 'GET', path);
  muc(`${tien}-query-la`, 'GET', path + '?hacker=1&status=CHECKOUT');
  muc(`${tien}-khong-csrf`, 'GET', path, { csrf: 'khong' });
}
muc('xem-gach-cuoi', 'GET', '/cart/');

// ── POST /cart/items ──────────────────────────────────────────────────────
const them = (skuId, quantity) => ({ skuId, quantity });
const POST = (id, body, opt = {}) => muc(`them-${id}`, 'POST', '/cart/items', { ...opt, body });
caAuth('them', 'POST', '/cart/items', { body: them(SKU(1), 1) });
caRole('them', 'POST', '/cart/items', { body: them(SKU(1), 1) });
for (let n = 1; n <= 12; n++) {
  POST(`s${n}`, them(SKU(n), 1));
  POST(`user2-s${n}`, them(SKU(n), 1), { phien: 'user2' });
}
POST('sku-khong-co', them(KHONG_CO, 1));
POST('user2-sku-khong-co', them(KHONG_CO, 1), { phien: 'user2' });
POST('sku-hoa', them(SKU(1).toUpperCase(), 1));
POST('sku-moi-hoa', them(SKU(12).toUpperCase(), 2));
POST('cham-99', them(SKU(3), 2));
POST('vuot-99', them(SKU(3), 3));
POST('dong-moi-bang-kho', them(SKU(2), 6), { phien: 'user2' });
POST('dong-moi-vuot-kho', them(SKU(2), 7), { phien: 'user2' });
POST('dong-cu-bang-kho', them(SKU(2), 5));
POST('dong-cu-vuot-kho', them(SKU(2), 6));
POST('dong-cu-s1-bang-kho', them(SKU(1), 48));
POST('dong-cu-s1-vuot-kho', them(SKU(1), 49));
POST('s12-99', them(SKU(12), 99));
POST('s11-nhieu', them(SKU(11), 29));
POST('day-gio-sku-moi', them(SKU(1), 1), { phien: 'user4' });
POST('day-gio-sku-da-co', them(SKU(3), 1), { phien: 'user4' });
POST('day-gio-sku-loi', them(SKU(4), 1), { phien: 'user4' });
POST('day-gio-het-hang', them(SKU(10), 1), { phien: 'user4' });
POST('sku-trung-dong', them(SKU(1), 1), { phien: 'user5' });
POST('hai-gio-sku-moi', them(SKU(11), 1), { phien: 'user5' });
POST('user3-gio-moi', them(SKU(1), 1), { phien: 'user3' });
POST('user6-dong-loi', them(SKU(4), 1), { phien: 'user6' });
POST('user6-cong-s2', them(SKU(2), 1), { phien: 'user6' });
const dtoThem = {
  rong: {}, 'thieu-sku': { quantity: 1 }, 'thieu-so': { skuId: SKU(1) }, 'sku-null': them(null, 1), 'so-null': them(SKU(1), null),
  'sku-rac': them('abc', 1), 'sku-so': them(123, 1), 'sku-ngoac': them(`{${SKU(1)}}`, 1), 'sku-khong-gach': them(SKU(1).replace(/-/g, ''), 1),
  'so-chuoi': them(SKU(1), '2'), 'so-0': them(SKU(1), 0), 'so-am': them(SKU(1), -1), 'so-100': them(SKU(1), 100),
  'so-le': them(SKU(1), 1.5), 'so-lon': '{"skuId":"' + SKU(1) + '","quantity":1e400}', 'so-1e0': '{"skuId":"' + SKU(1) + '","quantity":1e0}',
  'so-mot-phay-khong': '{"skuId":"' + SKU(1) + '","quantity":2.0}', 'so-bool': them(SKU(1), true),
  thua: { ...them(SKU(1), 1), hacker: 1 }, 'thua-proto': '{"skuId":"' + SKU(1) + '","quantity":1,"__proto__":{"a":1}}',
  mang: '[]', 'mang-co-phan-tu': '[{"skuId":"' + SKU(1) + '","quantity":1}]', sai: '{"skuId":', chuoi: '"abc"', so: '5', null: 'null',
  'trung-khoa': '{"skuId":"' + SKU(4) + '","skuId":"' + SKU(1) + '","quantity":1}',
};
for (const [k, b] of Object.entries(dtoThem)) POST(`dto-${k}`, b);
muc('them-khong-than', 'POST', '/cart/items');
muc('them-text-plain', 'POST', '/cart/items', { body: JSON.stringify(them(SKU(1), 1)), ct: 'text/plain' });

// ── PATCH /cart/items/{id}, PATCH …/select ────────────────────────────────
const sua = (quantity, expectedVersion) => ({ quantity, expectedVersion });
const chon = (isSelected, expectedVersion) => ({ isSelected, expectedVersion });
for (const [tien, duoi, than] of [['sua', '', (v) => sua(3, v)], ['chon', '/select', (v) => chon(false, v)]]) {
  const path = (id) => `/cart/items/${id}${duoi}`;
  const PATCH = (id, idDong, body, opt = {}) => muc(`${tien}-${id}`, 'PATCH', path(idDong), { ...opt, body });
  const b1 = DONG('b001');
  caAuth(tien, 'PATCH', path(b1), { body: than(0) });
  caRole(tien, 'PATCH', path(b1), { body: than(0) });
  PATCH('dung-version', b1, than(0));
  PATCH('dung-version-3', DONG('b002'), than(3));
  PATCH('version-cu', DONG('b002'), than(0));
  PATCH('version-tuong-lai', b1, than(7));
  PATCH('version-3e9', b1, than(3000000000));
  PATCH('version-int4-tran', b1, than(2147483648));
  PATCH('version-int4-max', b1, than(2147483647));
  PATCH('id-hoa', b1.toUpperCase(), than(0));
  PATCH('id-rac', 'abc', than(0));
  PATCH('id-khong-gach', b1.replace(/-/g, ''), than(0));
  PATCH('id-khong-co', KHONG_CO, than(0));
  PATCH('id-rac-dto-sai', 'abc', {});
  PATCH('id-khong-co-dto-sai', KHONG_CO, {});
  PATCH('nguoi-khac', b1, than(0), { phien: 'user2' });
  PATCH('nguoi-khac-version-sai', b1, than(9), { phien: 'user5' });
  PATCH('gio-khach', DONG('b900'), than(0));
  PATCH('gio-checkout', DONG('b301'), than(0), { phien: 'user3' });
  PATCH('gio-converted', DONG('b302'), than(0), { phien: 'user3' });
  PATCH('gio-abandoned', DONG('b303'), than(0), { phien: 'user3' });
  PATCH('gio-khoa-nguoi-khac', DONG('b301'), than(0));
  PATCH('hai-gio-giosau', DONG('b503'), than(0), { phien: 'user5' });
  for (const n of [1, 4, 5, 6, 7, 8, 9]) PATCH(`user6-b60${n}`, DONG('b60' + n), than(0), { phien: 'user6' });
  muc(`${tien}-khong-than`, 'PATCH', path(b1));
  muc(`${tien}-text-plain`, 'PATCH', path(b1), { body: JSON.stringify(than(0)), ct: 'text/plain' });
  const dto = {
    rong: {}, 'thieu-version': duoi ? { isSelected: true } : { quantity: 1 }, 'version-am': than(-1), 'version-chuoi': than('0'),
    'version-le': than(0.5), 'version-null': than(null), thua: { ...than(0), hacker: 1 }, mang: '[]', sai: '{"q":', null: 'null',
  };
  for (const [k, b] of Object.entries(dto)) PATCH(`dto-${k}`, b1, b);
}
const b1 = DONG('b001');
const S = (id, idDong, body, opt = {}) => muc(`sua-${id}`, 'PATCH', `/cart/items/${idDong}`, { ...opt, body });
S('bang-kho-s2', DONG('b003'), sua(6, 0));
S('vuot-kho-s2', DONG('b003'), sua(7, 0));
S('bang-kho-s1', b1, sua(50, 0));
S('vuot-kho-s1', b1, sua(51, 0));
S('99', DONG('b002'), sua(99, 3));
S('so-1', b1, sua(1, 0));
S('giu-nguyen', b1, sua(2, 0));
S('vuot-kho-version-sai', b1, sua(51, 9));
S('dto-thieu-so', b1, { expectedVersion: 0 });
S('dto-so-0', b1, sua(0, 0));
S('dto-so-100', b1, sua(100, 0));
S('dto-so-chuoi', b1, sua('2', 0));
S('dto-so-le', b1, sua(1.5, 0));
S('dto-so-null', b1, sua(null, 0));
const C = (id, idDong, body, opt = {}) => muc(`chon-${id}`, 'PATCH', `/cart/items/${idDong}/select`, { ...opt, body });
C('true', DONG('b002'), chon(true, 3));
C('giu-nguyen', b1, chon(true, 0));
C('false-s2', DONG('b003'), chon(false, 0));
C('dto-chuoi-true', b1, chon('true', 0));
C('dto-so-1', b1, chon(1, 0));
C('dto-gia-tri-null', b1, chon(null, 0));
C('dto-thieu-chon', b1, { expectedVersion: 0 });
C('dto-ca-hai-sai', b1, chon('x', 'y'));

// ── DELETE /cart/items/{id} ───────────────────────────────────────────────
const D = (id, idDong, opt = {}) => muc(`xoa-${id}`, 'DELETE', `/cart/items/${idDong}`, opt);
caAuth('xoa', 'DELETE', `/cart/items/${b1}`);
caRole('xoa', 'DELETE', `/cart/items/${b1}`);
for (const n of [1, 2, 3, 4]) D(`dong-b00${n}`, DONG('b00' + n));
D('khong-co', KHONG_CO);
D('id-hoa', b1.toUpperCase());
D('id-rac', 'abc');
D('id-khong-gach', b1.replace(/-/g, ''));
D('nguoi-khac', b1, { phien: 'user2' });
D('gio-khach', DONG('b900'));
D('gio-checkout', DONG('b301'), { phien: 'user3' });
D('gio-converted', DONG('b302'), { phien: 'user3' });
D('gio-abandoned', DONG('b303'), { phien: 'user3' });
D('gio-khoa-nguoi-khac', DONG('b302'));
D('kem-than', b1, { body: { expectedVersion: 99 } });
D('kem-than-hong', b1, { body: '{"x":' });
D('hai-gio-gio-sau', DONG('b503'), { phien: 'user5' });
D('hai-gio-dong-trung', DONG('b502'), { phien: 'user5' });
for (const n of [1, 9]) D(`user6-b60${n}`, DONG('b60' + n), { phien: 'user6' });
D('user4-dong-dau', P('000004000001'), { phien: 'user4' });

// ── DELETE /cart ──────────────────────────────────────────────────────────
caAuth('don', 'DELETE', '/cart');
caRole('don', 'DELETE', '/cart');
caPhien('don', 'DELETE', '/cart');
muc('don-kem-than', 'DELETE', '/cart', { body: { cartId: P('0000000ca090') } });
muc('don-kem-than-hong', 'DELETE', '/cart', { body: '{"x":' });
muc('don-query-la', 'DELETE', '/cart?cartId=' + P('0000000ca090'));
muc('don-gach-cuoi', 'DELETE', '/cart/');

const ra = process.argv[2];
if (!ra) {
  console.error('dùng: node scripts/probe/sinh-muc-4b1.mjs <file ra>');
  process.exit(2);
}
const trung = dong.map((d) => d.id).filter((id, i, a) => a.indexOf(id) !== i);
if (trung.length) {
  console.error('id trùng: ' + trung.join(', '));
  process.exit(1);
}
fs.writeFileSync(ra, dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.log(`sinh-muc-4b1: ${dong.length} biến thể → ${ra}`);
