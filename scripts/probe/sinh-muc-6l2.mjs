#!/usr/bin/env node
// scripts/probe/sinh-muc-6l2.mjs: sinh test/golden/offline/thong-bao.muc.jsonl, biến thể một
// bước cho sáu route thông báo của SP6 lát 2 trên seed test/testdb/seed/thong-bao.sql.
//
//   node scripts/probe/sinh-muc-6l2.mjs test/golden/offline/thong-bao.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan6l2.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const tb = (nn, i) => `01900000-0000-7000-8000-${nn}${String(i).padStart(8, '0')}`;
const u = (n) => `5b2c0000-0000-7000-8000-0000000499${n}`;
const LA = '01900000-0000-7000-8000-00ffffffffff';
const kk = (n) => String(n).padStart(2, '0');

const PATH = {
  ds: ['GET', '/notifications'],
  dem: ['GET', '/notifications/unread-count'],
  doc: ['PATCH', '/notifications/{id}/read'],
  het: ['PATCH', '/notifications/read-all'],
  tcxem: ['GET', '/me/notification-preferences'],
  tcsua: ['PATCH', '/me/notification-preferences'],
};
const dong = [];
function muc(route, id, { nid = tb('0041', 1), q = '', duoi = '', auth = 'USER', n, csrf = 'co', body, ct = 'application/json', authorization, sid } = {}) {
  const [method, path] = PATH[route];
  const m = { module: 'thong-bao', method, path: '/api/v1' + path.replace('{id}', nid) + duoi + (q && '?' + q), auth, csrf, msDongHo: MS };
  if (authorization) m.authorization = authorization;
  if (n) Object.assign(m, { sub: u(n), sid: `off-u${n}` });
  if (sid) m.sid = sid;
  if (route === 'tcsua' && body === undefined) body = { items: [{ type: 'ORDER_PAID', channel: 'EMAIL', enabled: false }] };
  if (body !== undefined && body !== null) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: `thong-bao-off-${route}-${id}`.replaceAll('_', '-'), muc: m });
}

// ── Chung cho cả sáu ────────────────────────────────────────────────────────
for (const route of Object.keys(PATH)) {
  const ghi = PATH[route][0] === 'PATCH';
  muc(route, 'dung');
  muc(route, 'khong-token', { auth: null });
  muc(route, 'token-rac', { auth: null, authorization: 'Bearer abc.def.ghi' });
  muc(route, 'phien-thu-hoi', { sid: 'off-khong-co' });
  muc(route, 'csrf-lech', { csrf: 'lech' });
  muc(route, 'csrf-thieu', { csrf: 'khong' });
  muc(route, 'role-admin', { auth: 'ADMIN' });
  muc(route, 'role-seller', { auth: 'SELLER' });
  muc(route, 'gach-cuoi', { duoi: '/' });
  muc(route, 'query-la', { q: 'la=1' });
  for (const n of ['42', '43', '44', '45']) muc(route, `nguoi-${n}`, { n });
  // GET có thân JSON hỏng là ID-020: Go không đọc thân của GET.
  if (ghi) muc(route, 'json-hong', { body: '{"a":' });
  if (ghi) muc(route, 'text-plain', { body: 'x', ct: 'text/plain' });
  if (route !== 'tcsua') muc(route, 'than-la', { body: { la: 1 } });
}

// ── Danh sách ───────────────────────────────────────────────────────────────
const ds = (id, q, o) => muc('ds', id, { ...o, q });
for (const [i, l] of ['0', '1', '2', '3', '19', '20', '21', '49', '50', '51', '-1', '1.5', '', 'abc', '1e1', '%205', '0x10', 'null', 'Infinity', '9007199254740993'].entries()) ds(`limit-${kk(i)}`, `limit=${l}`);
ds('limit-lap', 'limit=1&limit=2');
ds('limit-ngoac', 'limit[]=2');
ds('limit-obj', 'limit[a]=2');
for (const [i, f] of ['all', 'unread', 'ALL', '', 'read', 'unread%20'].entries()) ds(`filter-${kk(i)}`, `filter=${f}`);
ds('filter-lap', 'filter=all&filter=unread');
ds('filter-ngoac', 'filter[]=unread');
for (const [i, c] of ['', 'x', LA, tb('0041', 1), tb('0042', 1), `${tb('0041', 5)}x`, '00000000-0000-0000-0000-000000000000', '01900000-0000-9000-c000-004100000005', `%20${tb('0041', 5)}`].entries()) ds(`cursor-${kk(i)}`, `cursor=${c}`);
ds('cursor-lap', `cursor=${tb('0041', 5)}&cursor=${tb('0041', 6)}`);
ds('cursor-hoa', `cursor=${'0190000A-0000-7000-8000-00410000000A'}`);
ds('ba-cai-sai', 'cursor=x&limit=0&filter=z');
ds('hai-cai-sai-khoa-la', 'limit=99&filter=z&hacker=1');
// Dòng 48 đã đọc, 50 chưa; 47/46/45 trùng giờ.
for (const c of [57, 51, 50, 48, 47, 46, 45, 44, 4, 3, 2]) for (const f of ['all', 'unread']) for (const l of [1, 3]) ds(`trang-${kk(c)}-${f}-${l}`, `limit=${l}&cursor=${tb('0041', c)}&filter=${f}`);
for (const n of ['42', '44']) for (const l of [19, 20, 21, 22]) for (const f of ['all', 'unread']) ds(`nguoi-${n}-${f}-${l}`, `limit=${l}&filter=${f}`, { n });
ds('nguoi-43-cursor-cua-41', `cursor=${tb('0041', 30)}`, { n: '43' });
ds('nguoi-42-cursor-cua-41', `cursor=${tb('0041', 30)}&limit=5`, { n: '42' });
ds('nguoi-41-cursor-cua-42', `cursor=${tb('0042', 7)}&limit=5`);

// ── Đọc một dòng ────────────────────────────────────────────────────────────
for (let i = 1; i <= 57; i++) muc('doc', `dong-${kk(i)}`, { nid: tb('0041', i) });
muc('doc', 'cua-nguoi-khac', { nid: tb('0042', 1) });
muc('doc', 'nguoi-khac-doc-cua-41', { nid: tb('0041', 1), n: '42' });
for (const n of ['42', '44']) for (const i of [1, 2, 20]) muc('doc', `nguoi-${n}-dong-${kk(i)}`, { nid: tb(`00${n}`, i), n });
muc('doc', 'nguoi-45-dong-cuoi', { nid: tb('0045', 1), n: '45' });
muc('doc', 'admin-dong-cuoi', { nid: tb('0a01', 1), auth: 'ADMIN' });
muc('doc', 'admin-dong-cuoi-hoa', { nid: tb('0a01', 1).toUpperCase(), auth: 'ADMIN' });
muc('doc', 'seller-dong-cuoi-hoa', { nid: tb('0a02', 1).toUpperCase(), auth: 'SELLER' });
muc('doc', 'khong-co', { nid: LA });
muc('doc', 'khong-co-hoa', { nid: LA.toUpperCase() });
for (const [i, x] of ['x', '1', 'null', `${LA}x`, `%7B${LA}%7D`, LA.replaceAll('-', ''), '01900000-0000-9000-c000-004100000001', '00000000-0000-0000-0000-000000000000', '%20', 'a%2Fb', 'ffffffff-ffff-ffff-ffff-ffffffffffff', '01900000-0000-7000-8000-0041000000g1'].entries()) muc('doc', `id-rac-${kk(i)}`, { nid: x });
muc('doc', 'than-rong', { body: '' });
muc('doc', 'id-rac-csrf-thieu', { nid: 'x', csrf: 'khong' });
muc('doc', 'id-rac-khong-token', { nid: 'x', auth: null });

// ── Sửa tuỳ chọn ────────────────────────────────────────────────────────────
const sua = (id, body, o) => muc('tcsua', id, { ...o, body });
const LOAI = ['ORDER_PLACED', 'ORDER_PAID', 'ORDER_SHIPPED', 'ORDER_DELIVERED', 'ORDER_CANCELLED', 'PAYMENT_FAILED', 'REFUND_REQUESTED', 'REFUND_APPROVED',
  'SELLER_APPLICATION_APPROVED', 'SELLER_APPLICATION_REJECTED', 'SELLER_NEW_ORDER', 'FLASH_SALE_REMINDER', 'FLASH_SALE_CHECKOUT_READY', 'REVIEW_REMINDER',
  'REVIEW_CREATED_SELLER', 'REVIEW_REPLIED_BUYER', 'REVIEW_FLAGGED_ADMIN'];
const KENH = ['IN_APP', 'EMAIL', 'SOCKET'];
const it = (type, channel, enabled) => ({ type, channel, enabled });
const dungCa = { items: [it('ORDER_PAID', 'EMAIL', false)] };
for (const [i, l] of LOAI.entries()) for (const [j, k] of KENH.entries()) sua(`mot-${kk(i)}-${k.toLowerCase()}`, { items: [it(l, k, (i + j) % 2 === 0)] });
for (const b of [true, false]) {
  sua(`tat-ca-${b}`, { items: LOAI.slice(0, 16).flatMap((l) => KENH.map((k) => it(l, k, b))) });
  for (const l of ['FLASH_SALE_REMINDER', 'REVIEW_REMINDER', 'ORDER_PLACED']) sua(`ba-kenh-${l.toLowerCase()}-${b}`, { items: KENH.map((k) => it(l, k, b)) });
}
sua('trung-nguoc-tat-bat', { items: [it('ORDER_PAID', 'EMAIL', false), it('ORDER_PAID', 'EMAIL', true)] });
sua('trung-nguoc-bat-tat', { items: [it('ORDER_PAID', 'EMAIL', true), it('ORDER_PAID', 'EMAIL', false)] });
sua('trung-tat-tat', { items: [it('ORDER_PAID', 'EMAIL', false), it('ORDER_PAID', 'EMAIL', false)] });
sua('mang-rong', { items: [] });
sua('khong-than', null);
sua('than-rong', '');
sua('than-object-rong', {});
sua('than-mang', []);
sua('than-mang-mot', [dungCa]);
sua('than-null', 'null');
sua('than-chuoi', '"x"');
sua('than-so', '5');
sua('khoa-la', { ...dungCa, la: 1 });
for (const [i, x] of [null, 'x', 5, {}, { 0: it('ORDER_PAID', 'EMAIL', false) }, true].entries()) sua(`items-${kk(i)}`, { items: x });
for (const [i, x] of [null, 'x', 5, {}, [], [it('ORDER_PAID', 'EMAIL', false)], [[]], { type: 'ORDER_PAID' }, { ...it('ORDER_PAID', 'EMAIL', false), la: 1 }].entries()) sua(`phan-tu-${kk(i)}`, { items: [x] });
sua('phan-tu-hai-sai', { items: [it('ORDER_PAID', 'EMAIL', false), it('X', 'Y', 1)] });
for (const [i, x] of ['order_paid', '', null, 5, ['ORDER_PAID'], 'ORDER_PAID '].entries()) sua(`loai-${kk(i)}`, { items: [it(x, 'EMAIL', false)] });
for (const [i, x] of ['email', '', null, 5, ['EMAIL'], 'PUSH'].entries()) sua(`kenh-${kk(i)}`, { items: [it('ORDER_PAID', x, false)] });
for (const [i, x] of ['true', 1, 0, null, [], [true], {}].entries()) sua(`bat-${kk(i)}`, { items: [it('ORDER_PAID', 'EMAIL', x)] });
for (const n of [50, 51]) sua(`so-luong-${n}`, { items: Array.from({ length: n }, (_, i) => it(LOAI[i % 17], KENH[i % 3], i % 2 === 0)) });
sua('so-luong-51-sai', { items: Array.from({ length: 51 }, () => it('X', 'Y', 1)) });
for (const n of ['42', '43']) for (const k of KENH) for (const b of [true, false]) sua(`nguoi-${n}-${k.toLowerCase()}-${b}`, { items: [it('ORDER_PAID', k, b)] }, { n });
sua('sai-csrf-thieu', {}, { csrf: 'khong' });

// ── Đếm, đọc hết, xem tuỳ chọn: ít nhánh, phủ thêm theo người và chuỗi query ─
for (const route of ['dem', 'het', 'tcxem']) for (const [i, q] of ['limit=0', 'cursor=x', 'filter=unread', 'a[b]=1', 'items[]=1'].entries()) muc(route, `q-${kk(i)}`, { q });

fs.writeFileSync(process.argv[2], dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
if (new Set(dong.map((d) => d.id)).size !== dong.length) throw new Error('trùng id');
const dem = {};
for (const d of dong) { const r = d.id.split('-')[3]; dem[r] = (dem[r] ?? 0) + 1; }
console.error(`${dong.length} biến thể`, dem);
