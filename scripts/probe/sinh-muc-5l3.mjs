#!/usr/bin/env node
// scripts/probe/sinh-muc-5l3.mjs — sinh test/golden/offline/flash-quantri.muc.jsonl: biến
// thể một bước cho sáu route quản trị chiến dịch của SP5 lát 3 trên seed
// test/testdb/seed/flash-quantri.sql.
//
//   node scripts/probe/sinh-muc-5l3.mjs test/golden/offline/flash-quantri.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan5l3.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const G = '01900000-0000-7000-8000-';
const cd = (c) => `${G}0000000ca00${c}`;
const sku = (s) => `${G}0000000f000${s}`;
const nhieu = (n) => `${G}0000000f1${String(n).padStart(3, '0')}`;
const item = (c, s) => `${G}0000000b${c}00${s}`;
const LA = G + '00000fffffff';
const MOI = '01a00000-0000-7000-8000-00000000000'; // id thứ n DB sinh trong một lượt
const kk = (n) => String(n).padStart(2, '0');

const dong = [];
function muc(id, method, path, { auth = 'ADMIN', csrf = 'co', body, ct = 'application/json', authorization, sid } = {}) {
  const m = { module: 'flash-quantri', method, path: '/api/v1/flash-sale/campaigns' + path, auth, csrf, msDongHo: MS };
  if (authorization) m.authorization = authorization;
  if (sid) m.sid = sid;
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: 'flash-quantri-off-' + id, muc: m });
}

const TAO = { name: 'Sale <b>"12.12"</b> & vui', slug: 'sale-12-12', startTime: '2026-12-12T00:00:00+07:00', endTime: '2026-12-12T01:00:00.5+07:00' };
const THEM = { items: [{ skuId: sku(3), flashSalePrice: '50000', allocatedStock: 3 }] };
const TAC = {
  tao: { method: 'POST', p: () => '', body: TAO },
  sua: { method: 'PATCH', p: (d) => `/${d}`, id: cd(1), body: { name: 'Tên <i>mới</i> & "đẹp"', maxUserPerSku: 7 } },
  them: { method: 'POST', p: (d) => `/${d}/items`, id: cd(1), body: THEM },
  xoa: { method: 'DELETE', p: (d, i = item(1, 2)) => `/${d}/items/${i}`, id: cd(1) },
  hen: { method: 'POST', p: (d) => `/${d}/schedule`, id: cd(1) },
  huy: { method: 'POST', p: (d) => `/${d}/cancel`, id: cd(1) },
};
const goi = (ten, id, d, opt = {}) => {
  const t = TAC[ten];
  muc(`${ten}-${id}`, t.method, t.p(d ?? t.id, opt.i), { body: t.body, ...opt });
};

// ── Chung cho cả sáu ────────────────────────────────────────────────────────
for (const [ten, t] of Object.entries(TAC)) {
  goi(ten, 'dung');
  goi(ten, 'khong-token', null, { auth: null });
  goi(ten, 'token-rac', null, { auth: null, authorization: 'Bearer abc.def.ghi' });
  goi(ten, 'phien-thu-hoi', null, { sid: 'off-khong-co' });
  goi(ten, 'csrf-lech', null, { csrf: 'lech' });
  goi(ten, 'csrf-thieu', null, { csrf: 'khong' });
  for (const r of ['USER', 'SELLER']) goi(ten, `role-${r.toLowerCase()}`, null, { auth: r });
  goi(ten, 'role-user-than-sai', 'khong-phai-uuid', { auth: 'USER', body: { la: 1 } });
  goi(ten, 'khong-than', null, { body: undefined });
  goi(ten, 'than-rong', null, { body: '' });
  goi(ten, 'than-object-rong', null, { body: {} });
  goi(ten, 'than-khoa-la', null, { body: { ...t.body, hacker: 1 } });
  goi(ten, 'than-mang', null, { body: [1] });
  goi(ten, 'than-null', null, { body: 'null' });
  goi(ten, 'json-hong', null, { body: '{"a":' });
  goi(ten, 'text-plain', null, { body: 'x', ct: 'text/plain' });
  goi(ten, 'gach-cuoi');
  dong[dong.length - 1].muc.path += '/';
  if (ten === 'tao') continue;
  goi(ten, 'id-rac', 'khong-phai-uuid');
  goi(ten, 'id-hoa', t.id.toUpperCase());
  goi(ten, 'id-khong-co', LA);
  goi(ten, 'id-khong-co-hoa', LA.toUpperCase());
  goi(ten, 'id-ngoac', `%7B${t.id}%7D`);
  goi(ten, 'id-variant-la', '01900000-0000-9000-c000-0000000ca001');
  goi(ten, 'than-sai-id-rac', 'khong-phai-uuid', { body: { name: 5, items: 5 } });
  goi(ten, 'than-sai-id-la', LA, { body: { name: 5, items: 5 } });
  for (const c of '23456789abcd') goi(ten, `cd-${c}`, cd(c), ten === 'xoa' ? { i: item(c, 1) } : {});
}

// ── Tạo ─────────────────────────────────────────────────────────────────────
const tao = (id, o) => goi('tao', id, null, { body: typeof o === 'string' ? o : { ...TAO, ...o } });
const NGAY = ['2026-12-12', '2026-12-12T00:00:00Z', '2026-12-12T00:00:00', '2026-12-12 10:00', 'Dec 12 2026', 'Sat, 12 Dec 2026 10:00:00 GMT', '2026-W51', '2026-02-31', '12/12/2026',
  '', ' ', 'x', 0, 1797008400000, 1797008400000.9, -1, 8.64e15, 8.64e15 + 1, 1e300, true, false, null, [], ['2026-12-12'], [1], {}, { a: 1 },
  '0000-01-01T00:00:00Z', '-000001-01-01T00:00:00Z', '-271821-04-20T00:00:00Z', '+275760-09-13T00:00:00Z', '9999-12-31T23:59:59.999Z', '+010000-01-01T00:00:00Z', '1970-01-01T00:00:00Z', '2026-12-12T10:00:00.123456Z'];
NGAY.forEach((v, i) => {
  tao(`bat-dau-${kk(i)}`, { startTime: v });
  tao(`ket-thuc-${kk(i)}`, { endTime: v });
});
tao('ngay-tostring', JSON.stringify(TAO).replace(/"startTime":"[^"]*"/, '"startTime":{"toString":1,"valueOf":1}'));
tao('ngay-ca-hai-xa', { startTime: '+010000-01-01T00:00:00Z', endTime: '+275760-09-13T00:00:00Z' });
tao('ngay-am', { startTime: '-000100-01-01T00:00:00Z', endTime: '-000001-01-01T00:00:00Z' });
tao('gio-bang', { endTime: TAO.startTime });
tao('gio-hon-1ms', { endTime: '2026-12-12T00:00:00.001+07:00' });
tao('gio-hon-duoi-ms', { startTime: '2026-12-12T00:00:00.0001Z', endTime: '2026-12-12T00:00:00.0009Z' });
tao('gio-nguoc', { endTime: '2026-12-11T00:00:00Z' });
tao('gio-da-qua', { startTime: '2020-01-01T00:00:00Z', endTime: '2020-01-02T00:00:00Z' });
tao('ca-hai-gio-nguoc-slug-trung', { slug: 'sale-1', endTime: '2026-12-11T00:00:00Z' });
for (const [i, s] of ['sale-1', 'sale-7', ' sale-1 ', '<b>sale-1</b>', 'SALE-1', 'a--b', '-ab', 'ab-', 'a_b', 'abc\n', 'áo-dep', 'abc', 'ab', 'a'.repeat(255), 'a'.repeat(256), '123', 5, null].entries()) tao(`slug-${kk(i)}`, { slug: s });
for (const [i, n] of ['ab', 'abc', '  ab  ', '  abc  ', '<b></b>', '<script>x</script>abc', 'a\u0000bc', 'a\ud800bc', '😀😀', '😀', 'x'.repeat(255), 'x'.repeat(256), '&amp;&lt;b&gt;', '\u2028\u2029"\\\t|', 5, null, ['abc']].entries()) tao(`ten-${kk(i)}`, { name: n });
const SO = { null: null, 'vang-0': 0, 1: 1, 100: 100, 101: 101, 999: 999, 1000: 1000, 1001: 1001, 60000: 60000, 60001: 60001, le: 1.5, chuoi: '5', am: -1, lon: 3e9, 'le-khong': 5.0, bool: true };
for (const k of ['maxUserPerSku', 'queueBatchSize', 'queueIntervalMs']) for (const [t, v] of Object.entries(SO)) tao(`${k.toLowerCase()}-${t}`, { [k]: v });
tao('du-ba-so', { maxUserPerSku: 3, queueBatchSize: 77, queueIntervalMs: 1234 });

// ── Sửa ─────────────────────────────────────────────────────────────────────
const sua = (id, body) => goi('sua', id, null, { body });
for (const [k, vs] of Object.entries({
  name: ['Tên', 'ab', null, '', 5, '<b></b>', 'x'.repeat(256), 'a\u0000bc', '  abc  '],
  startTime: ['2026-11-20T04:59:59.999Z', '2026-11-20T05:00:00Z', '2026-11-21', '2020-01-01', null, 'x', 0, 5, true, [], {}, '-000001-01-01T00:00:00Z', '-004713-01-01T00:00:00Z', '-271821-04-20T00:00:00Z'],
  endTime: ['2026-11-20T03:00:00.001Z', '2026-11-20T03:00:00Z', '2026-11-19', null, 'x', '+275760-09-13T00:00:00Z', 1797008400000],
  maxUserPerSku: [1, 100, 0, 101, null, '5'], queueBatchSize: [1, 1000, 0, 1001, null], queueIntervalMs: [1000, 60000, 999, 60001, null],
})) vs.forEach((v, i) => sua(`${k.toLowerCase()}-${kk(i)}`, { [k]: v }));
sua('ca-hai-gio', { startTime: '2027-01-01', endTime: '2027-01-02' });
sua('ca-hai-gio-nguoc', { startTime: '2027-01-02', endTime: '2027-01-01' });
sua('slug', { slug: 'moi' });
sua('status', { status: 'ACTIVE' });
sua('du', { name: 'Tên mới', startTime: '2027-01-01T01:02:03.004Z', endTime: '2027-01-02', maxUserPerSku: 3, queueBatchSize: 77, queueIntervalMs: 1234 });
sua('trung-gia-tri-cu', { maxUserPerSku: 2 });
goi('sua', 'gio-nguoc-khong-nhap', cd(3), { body: { startTime: '2027-01-02', endTime: '2027-01-01' } });
goi('sua', 'null-khong-nhap', cd(3), { body: { name: null } });

// ── Thêm item ───────────────────────────────────────────────────────────────
const m = (s, gia = '50000', n = 1) => ({ skuId: s, flashSalePrice: gia, allocatedStock: n });
const them = (id, ds, c = 1) => goi('them', id, cd(c), { body: { items: ds } });
them('ngan-sach-bang', [m(sku(6), '1', 10)]);
them('ngan-sach-hon-1', [m(sku(6), '1', 11)]);
them('ngan-sach-0', [m(sku(5))]);
them('khong-co-kho', [m(sku(4))]);
them('sku-khong-co', [m(LA)]);
them('sku-khong-co-hoa', [m(LA.toUpperCase())]);
them('sku-hoa', [m(sku(3).toUpperCase())]);
them('sku-ngung-ban', [m(sku(7))]);
them('san-pham-xoa', [m(sku(9))]);
them('sku-da-co', [m(sku(1))]);
them('sku-da-co-hoa', [m(sku(2).toUpperCase())], 3);
them('sku-chien-dich-khac', [m(sku(8))]);
them('lap', [m(sku(3)), m(sku(3))]);
them('lap-hoa', [m(sku(3)), m(sku(3).toUpperCase())]);
for (const [i, g] of ['0', '1', '00', '0099999', '99999', '100000', '100001', '9'.repeat(40), '1'.repeat(400), '-1', '+5', '99000.00', '.5', '1e3', ' 5', '', '٣', 5, null].entries()) them(`gia-${kk(i)}`, [m(sku(3), g)]);
them('gia-le-duoi', [m(sku(2), '100000')], 2);
them('gia-le-tren', [m(sku(2), '100001')], 2);
them('gia-sku-ti-hon', [m(sku('a'), '1')]);
for (const [i, n] of [0, -1, 1.5, '3', null, 2147483647, 2147483648, 3e9, 9007199254740993, 1e21, 5.0].entries()) them(`so-${kk(i)}`, [m(sku(3), '5', n)]);
them('hai', [m(sku(8), '7', 2), m(sku(3), '5', 1)]);
them('hai-nguoc', [m(sku(3), '5', 1), m(sku(8), '7', 2)]);
for (const [t, x] of Object.entries({ 'sku-khong-co': m(LA), gia: m(sku(8), '100000'), 'ngan-sach': m(sku(5)), 'da-co': m(sku(1)), 'so-lon': m(sku(8), '5', 3e9) })) them(`hai-loi-${t}`, [m(sku(3)), x]);
them('hai-loi-truoc', [m(sku(5)), m(LA)]);
them('20-nguoc', Array.from({ length: 20 }, (_, i) => m(nhieu(20 - i), String(i + 1), i + 1)), 2);
them('500', Array.from({ length: 500 }, (_, i) => m(nhieu(((i * 7) % 500) + 1), '99', 2)), 2);
goi('them', '501', null, { body: { items: Array(501).fill(m(sku(3))) } });
for (const [t, v] of Object.entries({ rong: [], null: null, chuoi: 'x', object: { 0: m(sku(3)) }, 'phan-tu-null': [null], 'phan-tu-so': [5], long: [[m(sku(3))]], 'khoa-la': [{ ...m(sku(3)), x: 1 }], thieu: [{}], 'sku-rac': [m('x')], 'hai-sai': [m(sku(3)), m('x', 'y', 0)] })) goi('them', `items-${t}`, null, { body: { items: v } });

// ── Xoá item ────────────────────────────────────────────────────────────────
for (const [t, i] of Object.entries({ 1: item(1, 1), hoa: item(1, 2).toUpperCase(), 'cua-khac': item(8, 1), 'khong-co': LA, 'khong-co-hoa': LA.toUpperCase(), rac: 'x' })) goi('xoa', `item-${t}`, null, { i });
goi('xoa', 'ca-hai-rac', 'x', { i: 'y' });
goi('xoa', 'id-la-item-rac', LA, { i: 'y' });
goi('xoa', 'id-hoa-item-khong-co', cd(1).toUpperCase(), { i: LA });
goi('xoa', '20-item-mot', cd('c'), { i: `${G}0000000bc007` });
goi('xoa', 'dang-hen-item-khong-co', cd(3), { i: LA });

// ── Biến thể chỉ dùng trong chuỗi: chiến dịch và item do chính chuỗi tạo ra ──
for (const t of ['sua', 'them', 'hen', 'huy']) goi(t, 'moi-1', MOI + 1);
goi('xoa', 'moi-1-item-3', MOI + 1, { i: MOI + 3 });
goi('xoa', 'cd1-item-moi-2', null, { i: MOI + 2 });
sua('mo-sau-4-phut', { startTime: '2026-11-14T03:08:00Z' });

fs.writeFileSync(process.argv[2], dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
const dem = {};
for (const d of dong) { const t = d.id.split('-')[3]; dem[t] = (dem[t] ?? 0) + 1; }
if (new Set(dong.map((d) => d.id)).size !== dong.length) throw new Error('trùng id');
console.error(`${dong.length} biến thể`, dem);
