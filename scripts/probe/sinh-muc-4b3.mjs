#!/usr/bin/env node
// scripts/probe/sinh-muc-4b3.mjs — sinh test/golden/offline/tien.muc.jsonl:
// biến thể một bước cho các route lõi tiền của SP4b lát 3 trên seed
// test/testdb/seed/trading-ks4b3.sql (+ trading-ks4b3.redis.json).
//
//   node scripts/probe/sinh-muc-4b3.mjs test/golden/offline/tien.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan4b3.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const JSON_CT = 'application/json';
const U = (s) => '5b2c0000-0000-7000-8000-' + s;
const PHIEN = {
  user2: [U('000000049945'), 'off-user2'], // không giỏ
  user3: [U('000000049942'), 'off-user3'], // không chọn dòng nào
  user4: [U('000000049943'), 'off-user4'], // giá lẻ cũ
  user5: [U('000000049948'), 'off-user5'], // ví rỗng
  user6: [U('000000049949'), 'off-user6'], // giỏ CHECKOUT
};

const dong = [];
function muc(id, method, path, { auth = 'USER', csrf = 'co', body, ct = JSON_CT, phien } = {}) {
  const m = { module: 'tien', method, path: '/api/v1' + path, auth, csrf, msDongHo: MS };
  if (phien) [m.sub, m.sid] = PHIEN[phien];
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: 'tien-off-' + id, muc: m });
}
// Không token, token rác, CSRF lệch hay thiếu, ba role và mọi phiên thêm.
function caGuard(tien, method, path, body) {
  muc(`${tien}-khong-token`, method, path, { auth: null, body });
  muc(`${tien}-token-rac`, method, path, { auth: null, body });
  dong[dong.length - 1].muc.authorization = 'Bearer abc.def.ghi';
  muc(`${tien}-csrf-lech`, method, path, { csrf: 'lech', body });
  muc(`${tien}-csrf-thieu`, method, path, { csrf: 'khong', body });
  for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`${tien}-role-${r.toLowerCase()}`, method, path, { auth: r, body });
  for (const p of Object.keys(PHIEN)) muc(`${tien}-${p}`, method, path, { phien: p, body });
}

// ── POST /checkout/preview-discount ───────────────────────────────────────
const XEM = '/checkout/preview-discount';
const xem = (id, body, opt = {}) => muc(`xem-${id}`, 'POST', XEM, { ...opt, body });
const ma = (...couponCodes) => ({ couponCodes });
caGuard('xem', 'POST', XEM, ma('NT10'));
const MOI_MA = ['NT10', 'NT125', 'NT33', 'NTCD', 'NTTAT', 'NTHET', 'NTSAP', 'NTCP', 'NTXOA', 'NTLUOT', 'NTCON', 'NTMIN', 'NTMIN1', 'NTVI', 'NTDUNG',
  'NTVIHET', 'TẾT 50%', 'S1A', 'S1B', 'S2P', 'S2CAO', 'S9', 'VC30', 'VC999', 'VCIT', 'VCPT', 'VCMIN', 'KHONGCO'];
for (const c of MOI_MA) xem(`ma-${c.toLowerCase().normalize('NFD').replace(/[^a-z0-9]+/g, '')}`, ma(c));
for (const c of ['NT125', 'S1A', 'VCIT', 'S2P']) xem(`gia-le-${c.toLowerCase()}`, ma(c), { phien: 'user4' });
xem('vi-rong-nhieu', ma('NT10', 'S1A', 'VC30'), { phien: 'user5' });
xem('nt-shop', ma('NT125', 'S1A'));
xem('shop-nt', ma('S1A', 'NT125'));
xem('nt-ship', ma('NT10', 'VCIT'));
xem('hai-shop', ma('S1A', 'S2P'));
xem('hai-shop-dao', ma('S2P', 'S1A'));
xem('du-ba-loai', ma('NT33', 'S1B', 'S2P', 'VC30'));
xem('shop-lam-hut-muc', ma('S1A', 'NTMIN'));
xem('hai-nen-tang', ma('NT10', 'NTCD'));
xem('hai-ship', ma('VCIT', 'VC30'));
xem('hai-ma-mot-shop', ma('S1A', 'S1B'));
xem('chan-nhieu', ma('KHONGCO', 'NTTAT', 'NTMIN1', 'S9', 'S2CAO', 'VCMIN', 'NTVI'));
xem('sai-xen-dung', ma('NTHET', 'NT10', 'KHONGCO', 'VC30'));
xem('ma-lap', ma('NT10', 'NT10'));
xem('ma-thuong', ma('nt10'));
xem('ma-thua-cach', ma(' NT10 '));
xem('ma-html', ma('<b>&"\u2028'));
xem('ma-emoji', ma('😀'));
xem('khong-ma', ma());
xem('ma-rong', ma(''));
xem('ma-rong-xen', ma('', 'NT10', ''));
xem('ma-20', { couponCodes: Array.from({ length: 20 }, (_, i) => `K${i}`) });
xem('ma-21', { couponCodes: Array.from({ length: 21 }, (_, i) => `K${i}`) });
xem('khong-truong', {});
xem('null', { couponCodes: null });
xem('chuoi', { couponCodes: 'NT10' });
xem('so', { couponCodes: 5 });
xem('object', { couponCodes: { 0: 'NT10' } });
xem('phan-tu-so', { couponCodes: ['NT10', 5] });
xem('phan-tu-null', { couponCodes: [null] });
xem('phan-tu-mang', { couponCodes: [['NT10']] });
xem('khoa-la', { couponCodes: ['NT10'], hacker: 1 });
xem('khoa-lap', '{"couponCodes":["KHONGCO"],"couponCodes":["NT10"]}');
xem('mang', [{ couponCodes: ['NT10'] }]);
xem('than-rong', '');
xem('json-hong', '{"couponCodes":[');
xem('text-plain', ma('NT10'), { ct: 'text/plain' });
muc('xem-khong-than', 'POST', XEM);
muc('xem-query', 'POST', XEM + '?couponCodes=NT10', { body: {} });
muc('xem-gach-cuoi', 'POST', XEM + '/', { body: ma('NT10') });
xem('user2-ma-sai', ma('KHONGCO'), { phien: 'user2' });
xem('user3-khong-ma', {}, { phien: 'user3' });

const ra = process.argv[2];
if (!ra) {
  console.error('dùng: node scripts/probe/sinh-muc-4b3.mjs <file ra>');
  process.exit(2);
}
const trung = dong.map((d) => d.id).filter((id, i, a) => a.indexOf(id) !== i);
if (trung.length) {
  console.error('id trùng: ' + trung.join(', '));
  process.exit(1);
}
fs.writeFileSync(ra, dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.log(`sinh-muc-4b3: ${dong.length} biến thể → ${ra}`);
