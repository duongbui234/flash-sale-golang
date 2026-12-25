#!/usr/bin/env node
// scripts/probe/sinh-muc-4b5.mjs — sinh test/golden/offline/hoan.muc.jsonl: biến thể
// một bước cho sáu route hoàn tiền của SP4b lát 5 trên seed
// test/testdb/seed/trading-ks4b5.sql (+ trading-ks4b5.redis.json).
//
//   node scripts/probe/sinh-muc-4b5.mjs test/golden/offline/hoan.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan4b5.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const JSON_CT = 'application/json';
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  user3: [U('000000049942'), 'off-user3', 'USER'], // người lạ
  admin2: [U('000000000a03'), 'off-admin2', 'ADMIN'],
};
for (const [r, sub] of [['user', U('000000049941')], ['admin', U('000000000a01')]]) for (const p of ['cu', 'bien', 'khong-gio']) PHIEN[`${r}-${p}`] = [sub, `off-${r}-${p}`, r.toUpperCase()];
const ID = (loai) => (n, so = '01') => `01900000-0000-7000-8000-${loai}${n}${so}`;
const pay = (n) => ID('00000d')(n, '00');
const don = ID('00000a');
const yc = ID('00000e');
const gd = ID('00000f');
const LA = '01900000-0000-7000-8000-00000fffffff';
const MOI = '01a00000-0000-7000-8000-000000000001'; // id đầu tiên DB sinh trong một lượt

const dong = [];
function muc(id, method, path, { auth = 'ADMIN', csrf = 'co', body, ct = JSON_CT, phien, khoa, ms = MS } = {}) {
  const m = { module: 'hoan', method, path: '/api/v1/' + path, auth, csrf, msDongHo: ms };
  if (phien) [m.sub, m.sid, m.auth] = PHIEN[phien];
  if (khoa != null) m.idemKey = khoa;
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: 'hoan-off-' + id, muc: m });
}

const LY_DO = 'Khách <b>trả</b> hàng & "đổi ý"';
const TAC = {
  tao: { method: 'POST', p: (d) => `orders/${d}/refund-request`, id: don('0301'), role: 'USER', body: { reasonCode: 'WRONG_ITEM', reasonText: LY_DO, evidenceUrls: ['https://a.vn/1.png'] } },
  huy: { method: 'PATCH', p: (d) => `refund-requests/${d}/cancel`, id: yc('0312'), role: 'USER' },
  duyet: { method: 'PATCH', p: (d) => `admin/refund-requests/${d}/approve`, id: yc('0401'), role: 'ADMIN', body: { adminNote: 'Đồng ý' }, khoa: 'khoa-4b5' },
  tuchoi: { method: 'PATCH', p: (d) => `admin/refund-requests/${d}/reject`, id: yc('0401'), role: 'ADMIN', body: { adminNote: 'Không đủ <b>bằng chứng</b>' } },
  hoan: { method: 'POST', p: (d) => `admin/payments/${d}/refund`, id: pay('0001'), role: 'ADMIN', body: { reason: LY_DO } },
  chot: { method: 'PATCH', p: (d, t = gd('0501')) => `admin/payments/${d}/refund-transactions/${t}/resolve`, id: pay('0501'), role: 'ADMIN', body: { result: 'SUCCESS', note: 'Đã đối chiếu' } },
};
// goi: một biến thể của thao tác ten trên id d (mặc định id chạy được).
const goi = (ten, id, d, opt = {}) => {
  const t = TAC[ten];
  muc(`${ten}-${id}`, t.method, t.p(d ?? t.id, opt.t), { auth: t.role, body: t.body, khoa: t.khoa, ...opt });
};
for (const [ten, t] of Object.entries(TAC)) {
  goi(ten, 'dung');
  goi(ten, 'khong-token', null, { auth: null });
  goi(ten, 'token-rac', null, { auth: null });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  goi(ten, 'csrf-lech', null, { csrf: 'lech' });
  goi(ten, 'csrf-thieu', null, { csrf: 'khong' });
  for (const r of ['USER', 'SELLER', 'ADMIN']) goi(ten, `role-${r.toLowerCase()}`, null, { auth: r });
  for (const p of ['user3', 'admin2']) goi(ten, `phien-${p}`, null, { phien: p });
  for (const p of ['cu', 'bien', 'khong-gio']) goi(ten, `phien-${p}`, null, { phien: `${t.role.toLowerCase()}-${p}` });
  goi(ten, 'phien-cu-id-rac-than-sai', 'khong-phai-uuid', { phien: `${t.role.toLowerCase()}-cu`, body: { la: 1 } });
  goi(ten, 'id-rac', 'khong-phai-uuid');
  goi(ten, 'id-hoa', t.id.toUpperCase());
  goi(ten, 'id-khong-co', LA);
  goi(ten, 'id-khong-co-hoa', LA.toUpperCase());
  goi(ten, 'id-ngoac', `{${t.id}}`);
  goi(ten, 'gach-cuoi');
  dong[dong.length - 1].muc.path += '/';
  goi(ten, 'khong-than', null, { body: undefined });
  goi(ten, 'than-rong', null, { body: '' });
  goi(ten, 'than-khoa-la', null, { body: { ...t.body, hacker: 1 } });
  goi(ten, 'than-mang', null, { body: [1] });
  goi(ten, 'than-null', null, { body: 'null' });
  goi(ten, 'json-hong', null, { body: '{"a":' });
  goi(ten, 'text-plain', null, { body: 'x', ct: 'text/plain' });
  const sai = { reason: 5, adminNote: 5, reasonCode: 5, result: 5 };
  goi(ten, 'than-sai-id-rac', 'khong-phai-uuid', { body: sai });
  goi(ten, 'than-sai-id-la', LA, { body: sai });
}
const chuDai = { rong: '', cach: '          ', 9: 'a'.repeat(9), 10: 'a'.repeat(10), 500: 'a'.repeat(500), 501: 'a'.repeat(501), emoji: '😀'.repeat(250), 'emoji-501': '😀'.repeat(250) + 'a', 'emoji-ranh': 'a'.repeat(191) + '😀'.repeat(60),
  so: 5, null: null, mang: ['x'], nul: 'a\u0000bcdefghijk', surrogate: 'a\ud800bcdefghijk', la: '<script>"&\'|=\u2028\\\r\n\t' };

// ── Admin hoàn cả payment ─────────────────────────────────────────────────
for (let i = 2; i <= 23; i++) goi('hoan', `nhom-${String(i).padStart(2, '0')}`, pay('00' + String(i).padStart(2, '0')));
for (let k = 0; k < 7; k++) goi('hoan', `ngay-goc-${k}`, pay('015' + k));
for (let k = 0; k < 5; k++) goi('hoan', `ma-gd-${k}`, pay('026' + k));
const KB_VNPAY = [...Array(19).keys(), ...Array.from({ length: 12 }, (_, i) => 20 + i)];
const KB_MOMO = [...Array(19).keys(), ...Array.from({ length: 16 }, (_, i) => 20 + i)];
const kk = (n) => String(n).padStart(2, '0');
for (const k of KB_VNPAY) goi('hoan', `vnpay-${kk(k)}`, pay('10' + kk(k)));
for (const k of KB_MOMO) goi('hoan', `momo-${kk(k)}`, pay('20' + kk(k)));
for (const [t, v] of Object.entries(chuDai)) {
  goi('hoan', `lydo-${t}`, null, { body: { reason: v } });
  goi('hoan', `lydo-momo-${t}`, pay('2000'), { body: { reason: v } });
  goi('hoan', `lydo-vnpay-${t}`, pay('1000'), { body: { reason: v } });
}

// ── Người mua tạo, huỷ yêu cầu ────────────────────────────────────────────
for (let i = 2; i <= 19; i++) goi('tao', `ca-${kk(i)}`, don('03' + kk(i)));
goi('tao', 'ca-16-hoa', don('0316').toUpperCase()); // id hoa không khớp lượt hoàn nào
goi('tao', 'ca-16-don-khac', don('0316', '02'));
goi('tao', 'ca-19-don-khac', don('0319', '02'));
goi('tao', 'don-huy', don('0403'));
const tao = (id, body) => goi('tao', id, null, { body });
const { evidenceUrls: _e, ...KHONG_ANH } = TAC.tao.body;
tao('anh-vang', KHONG_ANH);
for (const [t, v] of Object.entries({ rong: [], null: null, chuoi: 'https://a.vn/1', 5: Array.from({ length: 5 }, (_, i) => `https://a.vn/${i}?q="{}\\,`), '5-sach': Array.from({ length: 5 }, (_, i) => `https://a.vn/${i}?a=1,2`), 6: Array(6).fill('https://a.vn/1'),
  hong: ['https://a.vn/1', 'x'], 'khong-tld': ['http://localhost/a'], lap: ['https://a.vn/1', 'https://a.vn/1'], so: [1] })) tao(`anh-${t}`, { ...KHONG_ANH, evidenceUrls: v });
for (const m of ['WRONG_ITEM', 'DAMAGED', 'NOT_AS_DESCRIBED', 'QUALITY_ISSUE', 'OTHER', 'other', '', null]) tao(`ma-${m === null ? 'null' : m === 'other' ? 'thuong' : (m || 'rong').toLowerCase().replaceAll('_', '-')}`, { ...TAC.tao.body, reasonCode: m });
for (const [t, v] of Object.entries(chuDai)) tao(`chu-${t}`, { ...TAC.tao.body, reasonText: v });
for (const [t, d] of [['khoa', yc('0002', '03')], ['da-duyet', yc('0313')], ['da-tu-choi', yc('0314')], ['da-huy', yc('0315')], ['nguoi-khac', yc('0317')], ['don-dang-giao', yc('0501')]]) goi('huy', t, d);
goi('huy', 'khoa-nguoi-khac', yc('0002', '03'), { phien: 'user3' });
goi('huy', 'cua-minh-user3', yc('0317'), { phien: 'user3' });
goi('huy', 'khoa-admin', yc('0002', '03'), { auth: 'ADMIN' });

// ── Duyệt, từ chối ────────────────────────────────────────────────────────
for (const i of [2, 3, 4, 5, 6, 7, 12, 13, 14, 15, 16, 17, 18, 19]) goi('duyet', `ca-${kk(i)}`, yc('04' + kk(i)));
for (const s of ['01', '02', '03']) goi('duyet', `nhom-02-${s}`, yc('0002', s));
for (const [t, d] of [['needs-refund-13', yc('0013', '05')], ['needs-refund-22', yc('0022', '02')], ['da-duyet', yc('0313')], ['da-tu-choi', yc('0314')], ['da-huy', yc('0315')], ['payment-null', yc('0501', '02')]]) goi('duyet', t, d);
for (const k of KB_VNPAY.filter((k) => k !== 3)) goi('duyet', `vnpay-${kk(k)}`, yc('14' + kk(k)));
for (const k of KB_MOMO.filter((k) => k !== 3)) goi('duyet', `momo-${kk(k)}`, yc('24' + kk(k)));
for (const [t, v] of Object.entries(chuDai)) goi('duyet', `ghichu-${t}`, null, { body: { adminNote: v } });
goi('duyet', 'khoa-vang', null, { khoa: null });
goi('duyet', 'khoa-rong', null, { khoa: '' });
goi('duyet', 'khoa-vang-id-rac', 'khong-phai-uuid', { khoa: null });
goi('duyet', 'khoa-300', null, { khoa: 'k'.repeat(300) });
for (const k of ['dang-chay-moi', 'dang-chay-cu', 'da-xong']) {
  goi('duyet', `${k}-dung-hash`, null, { khoa: k, body: { adminNote: 'cu' } });
  goi('duyet', `${k}-khac-hash`, null, { khoa: k });
}
for (const [t, d] of [['da-duyet', yc('0313')], ['da-tu-choi', yc('0314')], ['da-huy', yc('0315')], ['don-huy', yc('0002', '03')], ['da-co-tu-choi', yc('0416')], ['payment-null', yc('0404')]]) goi('tuchoi', t, d);
for (const [t, v] of Object.entries(chuDai)) goi('tuchoi', `ghichu-${t}`, null, { body: { adminNote: v } });

// ── Chốt tay ──────────────────────────────────────────────────────────────
const HONG = { result: 'FAILED', note: 'Cổng báo không có' };
for (const [n, so] of [['0501', ['01']], ['0502', ['01']], ['0503', ['01']], ['0504', ['01']], ['0505', ['01', '02', '03']], ['0506', ['01', '02', '03', '04', '05', '06', '07']], ['0507', ['01']], ['0508', ['01']], ['0509', ['01']], ['0510', ['01']], ['0511', ['01']]])
  for (const s of so) {
    goi('chot', `xong-${n}-${s}`, pay(n), { t: gd(n, s) });
    goi('chot', `hong-${n}-${s}`, pay(n), { t: gd(n, s), body: HONG });
  }
goi('chot', 'con-1ms-roi-toi', pay('0503'), { t: gd('0503'), ms: MS + 1 });
goi('chot', 'gd-hoa', null, { t: gd('0501').toUpperCase() });
goi('chot', 'gd-rac', null, { t: 'khong-phai-uuid' });
goi('chot', 'gd-la', null, { t: LA });
goi('chot', 'gd-la-hoa', null, { t: LA.toUpperCase() });
goi('chot', 'gd-payment-khac', pay('0502'));
goi('chot', 'gd-rac-payment-la', LA, { t: 'khong-phai-uuid' });
for (const [t, v] of Object.entries(chuDai)) for (const r of ['SUCCESS', 'FAILED']) goi('chot', `ghichu-${r.toLowerCase()}-${t}`, null, { body: { result: r, note: v } });
for (const r of ['success', '', null, 5, ['SUCCESS']]) goi('chot', `ketqua-${JSON.stringify(r).replace(/[^a-z0-9]/gi, '').toLowerCase() || 'rong'}-${typeof r}`, null, { body: { result: r, note: 'x' } });

// ── Bước dành cho chuỗi: yêu cầu vừa tạo; chốt lượt hoàn vừa tạo, sau 61 giây ──────────────
for (const [t, n] of [['vnpay', '1025'], ['momo', '2029'], ['vnpay-yc', '1425'], ['momo-yc', '2429'], ['needs', '0013']]) for (const [r, body] of [['xong', TAC.chot.body], ['hong', HONG]]) goi('chot', `moi-${t}-${r}`, pay(n), { t: MOI, body, ms: MS + 61000 });
goi('chot', 'moi-som', pay('1025'), { t: MOI, ms: MS + 59999 });
const moi = (n) => MOI.slice(0, -1) + n;
goi('huy', 'moi-1', moi(1));
goi('huy', 'moi-2', moi(2));
goi('duyet', 'moi-1', moi(1));
goi('duyet', 'moi-2', moi(2));
goi('tuchoi', 'moi-1', moi(1));

fs.writeFileSync(process.argv[2], dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
const id = new Set(dong.map((d) => d.id));
if (id.size !== dong.length) throw new Error('trùng id biến thể: ' + dong.map((d) => d.id).filter((x, i, a) => a.indexOf(x) !== i).join(' '));
console.log(`${dong.length} biến thể: ${Object.keys(TAC).map((t) => `${t} ${dong.filter((d) => d.id.startsWith(`hoan-off-${t}-`)).length}`).join(', ')}`);
