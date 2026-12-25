#!/usr/bin/env node
// scripts/probe/sinh-muc-4b4.mjs — sinh test/golden/offline/don.muc.jsonl: biến thể
// một bước cho bốn thao tác đơn của SP4b lát 4 trên seed
// test/testdb/seed/trading-ks4b4.sql (+ trading-ks4b4.redis.json).
//
//   node scripts/probe/sinh-muc-4b4.mjs test/golden/offline/don.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan4b4.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const JSON_CT = 'application/json';
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  user3: [U('000000049942'), 'off-user3', 'USER'], // người lạ
  chushop: [U('000000049944'), 'off-chushop', 'USER'], // chủ c0002
  seller2: [U('000000049946'), 'off-seller2', 'SELLER'], // không shop
};
const don = (duoi) => '01900000-0000-7000-8000-000000a0' + duoi;

const dong = [];
function muc(id, method, path, { auth = 'ADMIN', csrf = 'co', body, ct = JSON_CT, phien, khoa = 'khoa-4b4' } = {}) {
  const m = { module: 'don', method, path: '/api/v1/orders/' + path, auth, csrf, msDongHo: MS };
  if (phien) [m.sub, m.sid, m.auth] = PHIEN[phien];
  if (khoa !== null) m.idemKey = khoa;
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: 'don-off-' + id, muc: m });
}

const GIAO = { trackingNumber: 'GHN-VN12345678', provider: 'GHN', note: 'Giao <b>nhanh</b>' };
// tt: chữ số trạng thái nguồn đi được (seed); body: thân hợp lệ.
const TAC = {
  huy: { method: 'POST', duoi: 'cancel', tt: 1, body: { reason: 'Đổi ý' } },
  xacnhan: { method: 'PATCH', duoi: 'confirm', tt: 1 },
  giao: { method: 'PATCH', duoi: 'ship', tt: 2, body: GIAO },
  nhan: { method: 'POST', duoi: 'confirm-delivered', tt: 3 },
};
for (const [ten, t] of Object.entries(TAC)) {
  const goi = (id, d, opt = {}) => muc(`${ten}-${id}`, t.method, `${d}/${t.duoi}`, { body: t.body, ...opt });
  const dung = don(`01${t.tt}1`);
  goi('khong-token', dung, { auth: null });
  goi('token-rac', dung, { auth: null });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  goi('csrf-lech', dung, { csrf: 'lech' });
  goi('csrf-thieu', dung, { csrf: 'khong' });
  for (const s of ['01', '02']) {
    const d = don(`${s}${t.tt}1`);
    for (const r of ['USER', 'SELLER', 'ADMIN']) goi(`shop${s}-${r.toLowerCase()}`, d, { auth: r });
    for (const p of Object.keys(PHIEN)) goi(`shop${s}-${p}`, d, { phien: p });
  }
  for (let tt = 0; tt < 8; tt++) goi(`tt-${tt}`, don(`02${tt}1`));
  goi('id-rac', 'khong-phai-uuid');
  goi('id-hoa', dung.toUpperCase());
  goi('id-khong-co', don('ffff'));
  goi('id-khong-co-hoa', don('ffff').toUpperCase());
  goi('id-ngoac', `{${dung}}`);
  goi('gach-cuoi', dung);
  dong[dong.length - 1].muc.path += '/';
  goi('khoa-vang', dung, { khoa: null });
  goi('khoa-rong', dung, { khoa: '' });
  goi('khoa-vang-id-rac', 'khong-phai-uuid', { khoa: null });
  goi('khoa-300', dung, { khoa: 'k'.repeat(300) });
  goi('khoa-viet', dung, { khoa: 'kh\u00f3a' });
  for (const k of ['dang-chay-moi', 'dang-chay-cu', 'da-xong']) {
    goi(`${k}-dung-hash`, dung, { khoa: k, body: { reason: 'cu' } });
    goi(`${k}-khac-hash`, dung, { khoa: k });
  }
  goi('khong-than', dung, { body: undefined });
  goi('than-rong', dung, { body: '' });
  goi('than-khoa-la', dung, { body: { ...t.body, hacker: 1 } });
  goi('than-mang', dung, { body: [1] });
  goi('than-null', dung, { body: 'null' });
  goi('json-hong', dung, { body: '{"a":' });
  goi('text-plain', dung, { body: 'x', ct: 'text/plain' });
  goi('than-sai-id-rac', 'khong-phai-uuid', { body: { reason: 5, provider: 5 } });
  goi('than-sai-don-la', don('ffff'), { body: { reason: 5, provider: 5 } });
}

// ── Huỷ: lý do và các ca của đơn đã trả ───────────────────────────────────
const huy = (id, d, opt = {}) => muc(`huy-${id}`, 'POST', `${don(d)}/cancel`, { body: TAC.huy.body, ...opt });
for (let i = 1; i <= 11; i++) huy(`ca-${String(i).padStart(2, '0')}`, '90' + String(i).padStart(2, '0'), i === 6 || i === 11 ? {} : { auth: 'USER' });
huy('ca-06-nguoi-mua', '9006', { auth: 'USER' });
huy('ca-12-vua-mua-vua-ban', '9012', { phien: 'chushop' });
huy('ca-13-vua-mua-vua-ban', '9013', { phien: 'chushop' });
huy('ca-14-version-7', '9014', { auth: 'USER' });
for (const [t, v] of [['null', null], ['rong', ''], ['cach', '  '], ['500', 'a'.repeat(500)], ['501', 'a'.repeat(501)], ['emoji-500', '😀'.repeat(250)], ['emoji-501', '😀'.repeat(250) + 'a'],
  ['so', 5], ['mang', ['x']], ['object', { a: 1 }], ['html', '<script>"&\'\u2028\\'], ['nul', 'a\u0000b'], ['surrogate', 'a\ud800b'], ['xuong-dong', 'a\r\nb\tc']]) huy(`lydo-${t}`, '0111', { body: { reason: v } });
huy('lydo-lap', '0111', { body: '{"reason":"a","reason":"b"}' });

// ── Xác nhận, nhận: ca riêng ──────────────────────────────────────────────
for (const [t, o] of [['ca-12-vua-mua-vua-ban', { phien: 'chushop' }], ['ca-12-admin', {}]]) muc(`xacnhan-${t}`, 'PATCH', `${don('9012')}/confirm`, o);
for (const c of ['9001', '9006', '9007', '9008']) muc(`xacnhan-ca-${c.slice(2)}`, 'PATCH', `${don(c)}/confirm`, { auth: 'SELLER' });
muc('nhan-ca-11-mo-coi', 'POST', `${don('9011')}/confirm-delivered`, { auth: 'USER' });
muc('nhan-ca-11-admin', 'POST', `${don('9011')}/confirm-delivered`);
muc('nhan-ca-13-vua-mua-vua-ban', 'POST', `${don('9013')}/confirm-delivered`, { phien: 'chushop' });
muc('nhan-ca-15-version-7', 'POST', `${don('9015')}/confirm-delivered`, { auth: 'USER' });

// ── Giao: vận đơn ─────────────────────────────────────────────────────────
const giao = (id, body, opt = {}) => muc(`giao-${id}`, 'PATCH', `${don('0121')}/ship`, { auth: 'SELLER', body, ...opt });
const { note: _n, ...KHONG_NOTE } = GIAO;
giao('note-vang', KHONG_NOTE);
for (const [t, v] of [['null', null], ['rong', ''], ['500', 'a'.repeat(500)], ['501', 'a'.repeat(501)], ['so', 1], ['nul', 'a\u0000'], ['surrogate', '\udc00'], ['viet', 'Giao trước 5h "chiều"\n']]) giao(`note-${t}`, { ...GIAO, note: v });
for (const [t, v] of [['rong', ''], ['cach', ' '], ['100', 'a'.repeat(100)], ['101', 'a'.repeat(101)], ['so', 1], ['null', null], ['emoji', '📦'.repeat(50)]]) giao(`ma-${t}`, { ...GIAO, trackingNumber: v });
for (const [t, v] of [['rong', ''], ['50', 'a'.repeat(50)], ['51', 'a'.repeat(51)], ['so', 1], ['null', null], ['mang', ['GHN']]]) giao(`hang-${t}`, { ...GIAO, provider: v });
giao('rong', {});
giao('dao-khoa', { note: 'n', provider: 'GHTK', trackingNumber: 'T1' });
muc('giao-ca-14-version-7', 'PATCH', `${don('9014')}/ship`, { auth: 'SELLER', body: GIAO });

// ── Bước đọc cho chuỗi ────────────────────────────────────────────────────
fs.writeFileSync(process.argv[2], dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
const id = new Set(dong.map((d) => d.id));
if (id.size !== dong.length) throw new Error('trùng id biến thể');
console.log(`${dong.length} biến thể`);
