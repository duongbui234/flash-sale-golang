#!/usr/bin/env node
// scripts/probe/sinh-muc-5l4.mjs — sinh test/golden/offline/flash-mua.muc.jsonl: biến thể một
// bước cho ba route người mua của SP5 lát 4 trên seed test/testdb/seed/flash-mua.sql
// (+ flash-mua.redis.json).
//
//   node scripts/probe/sinh-muc-5l4.mjs test/golden/offline/flash-mua.muc.jsonl
//
// Chuỗi nhiều bước nằm ở replaydiff.KichBan5l4.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const G = '01900000-0000-7000-8000-';
const cd = (c) => `${G}0000000cb00${c}`;
const sku = (s) => `${G}0000000f000${s}`;
const u = (n) => `5b2c0000-0000-7000-8000-0000000499${n}`;
const LA = G + '00000fffffff';
const kk = (n) => String(n).padStart(2, '0');

const PATH = { join: ['POST', 'queue/join'], pos: ['GET', 'queue/position'], mua: ['POST', 'purchase'] };
const dong = [];
function muc(route, id, { c = cd(1), path, auth = 'USER', n, csrf = 'co', body, ct = 'application/json', authorization, sid, khoa } = {}) {
  const [method, duoi] = PATH[route];
  const m = { module: 'flash-mua', method, path: path ?? `/api/v1/flash-sale/campaigns/${c}/${duoi}`, auth, csrf, msDongHo: MS };
  if (authorization) m.authorization = authorization;
  if (n) Object.assign(m, { sub: u(n), sid: `off-u${n}` });
  if (sid) m.sid = sid;
  if (route === 'mua') {
    const k = khoa === undefined ? `k-${id}` : khoa;
    if (k !== null) m.idemKey = k;
    if (body === undefined) body = { skuId: sku(1), quantity: 1 };
  }
  if (body !== undefined && body !== null) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: `flash-mua-off-${route}-${id}`, muc: m });
}

// ── Chung cho cả ba ─────────────────────────────────────────────────────────
for (const route of Object.keys(PATH)) {
  const [, duoi] = PATH[route];
  muc(route, 'dung');
  muc(route, 'khong-token', { auth: null });
  muc(route, 'token-rac', { auth: null, authorization: 'Bearer abc.def.ghi' });
  muc(route, 'phien-thu-hoi', { sid: 'off-khong-co' });
  muc(route, 'csrf-lech', { csrf: 'lech' });
  muc(route, 'csrf-thieu', { csrf: 'khong' });
  muc(route, 'role-admin', { auth: 'ADMIN' });
  muc(route, 'role-seller', { auth: 'SELLER' });
  muc(route, 'id-rac', { c: 'khong-phai-uuid' });
  muc(route, 'id-hoa', { c: cd('a').toUpperCase() });
  muc(route, 'id-1-hoa', { c: cd(1).toUpperCase() });
  muc(route, 'id-khong-co', { c: LA });
  muc(route, 'id-khong-co-hoa', { c: LA.toUpperCase() });
  muc(route, 'id-ngoac', { c: `%7B${cd(1)}%7D` });
  muc(route, 'id-variant-la', { c: '01900000-0000-9000-c000-0000000cb001' });
  muc(route, 'gach-cuoi', { path: `/api/v1/flash-sale/campaigns/${cd(1)}/${duoi}/` });
  // GET có thân JSON hỏng là ID-020: Go không đọc thân của GET.
  if (route !== 'pos') muc(route, 'json-hong', { body: '{"a":' });
  muc(route, 'than-la', { body: { la: 1 } });
  for (const c of '23456789ab') muc(route, `cd-${c}`, { c: cd(c) });
  for (const n of ['42', '43', '44', '45']) muc(route, `nguoi-${n}`, { n });
  muc(route, 'nguoi-42-cd-8', { n: '42', c: cd(8) });
  muc(route, 'nguoi-42-cd-a', { n: '42', c: cd('a') });
}

// ── Mua: khoá idempotency ───────────────────────────────────────────────────
muc('mua', 'thieu-khoa', { khoa: null });
muc('mua', 'khoa-rong', { khoa: '' });
muc('mua', 'khoa-cach', { khoa: '   ' });
for (const [i, k] of ['a', 'x'.repeat(255), 'x'.repeat(256), 'khoa co cach', 'khoa/:{}?', '01JABCDEFGHJKMNPQRSTVWXYZ0'].entries()) muc('mua', `khoa-${kk(i)}`, { khoa: k });
muc('mua', 'thieu-khoa-seller-than-sai', { khoa: null, auth: 'SELLER', body: {} });
muc('mua', 'thieu-khoa-than-sai', { khoa: null, body: {} });
muc('mua', 'thieu-khoa-id-rac', { khoa: null, c: 'xx' });
muc('mua', 'csrf-thieu-khoa-thieu', { khoa: null, csrf: 'khong' });

// ── Mua: thân ───────────────────────────────────────────────────────────────
const than = (id, o) => muc('mua', id, o);
const t = (quantity, skuId = sku(1)) => ({ skuId, quantity });
than('khong-than', { body: null });
than('than-rong', { body: '' });
than('than-object-rong', { body: {} });
than('than-mang', { body: [] });
than('than-mang-mot', { body: [t(1)] });
than('than-null', { body: 'null' });
than('than-chuoi', { body: '"x"' });
than('text-plain', { body: 'x', ct: 'text/plain' });
than('khoa-la', { body: { ...t(1), la: 1 } });
than('chi-sku', { body: { skuId: sku(1) } });
than('chi-so', { body: { quantity: 1 } });
than('than-sai-id-rac', { c: 'xx', body: { skuId: 'a', quantity: 0 } });
than('than-sai-id-la', { c: LA, body: { skuId: 'a', quantity: 0 } });
for (const [i, q] of [0, -1, 1, 2, 3, 100, 101, 1.5, '1', true, false, null, [], [1], {}].entries()) than(`q-${kk(i)}`, { body: t(q) });
for (const [i, q] of ['1.0', '1e0', '1e400', '-0', '2.0000000000000001'].entries()) than(`q-chu-${kk(i)}`, { body: `{"skuId":"${sku(1)}","quantity":${q}}` });
for (const [i, s] of [sku(1).toUpperCase(), '00000000-0000-0000-0000-000000000000', '0190000000007000800000000000f001', ` ${sku(1)}`, `${sku(1)}x`, `{${sku(1)}}`, 'x', '', 5, null, [sku(1)]].entries()) than(`sku-chu-${kk(i)}`, { body: t(1, s) });

// ── Mua: từng nhánh Lua và transaction ──────────────────────────────────────
for (const s of '12345678') for (const q of [1, 2, 3]) than(`sku-${s}-so-${q}`, { body: t(q, sku(s)) });
than('sku-ngoai-chien-dich', { body: t(1, LA) });
for (const n of ['43', '45']) for (const s of '123') than(`nguoi-${n}-sku-${s}`, { n, body: t(1, sku(s)) });
for (const c of '2345678') than(`cd-${c}-sku-2`, { c: cd(c), body: t(1, sku(2)) });

// Cùng một Idempotency-Key, dùng trong chuỗi.
than('cung-khoa-a', { khoa: 'chung', body: t(1, sku(2)) });
than('cung-khoa-a-nguoc', { khoa: 'chung', body: { quantity: 1, skuId: sku(2) } });
than('cung-khoa-b', { khoa: 'chung', body: t(2, sku(2)) });
than('cung-khoa-cd5', { khoa: 'chung', c: cd(5), body: t(1, sku(1)) });
than('cung-khoa-nguoi-43', { khoa: 'chung', n: '43', body: t(1, sku(2)) });

fs.writeFileSync(process.argv[2], dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
if (new Set(dong.map((d) => d.id)).size !== dong.length) throw new Error('trùng id');
const dem = {};
for (const d of dong) { const r = d.id.split('-')[3]; dem[r] = (dem[r] ?? 0) + 1; }
console.error(`${dong.length} biến thể`, dem);
