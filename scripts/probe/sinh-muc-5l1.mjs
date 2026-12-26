#!/usr/bin/env node
// scripts/probe/sinh-muc-5l1.mjs — sinh test/golden/offline/flash-doc.muc.jsonl: biến
// thể một bước cho ba route đọc của SP5 lát 1 trên seed test/testdb/seed/flash-doc.sql
// (+ flash-doc.redis.json).
//
//   node scripts/probe/sinh-muc-5l1.mjs test/golden/offline/flash-doc.muc.jsonl
//
// Chuỗi vượt giới hạn tần suất nằm ở replaydiff.KichBan5l1.
import fs from 'node:fs';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC
const SKU = '/products/skus/search';
const DS = '/flash-sale/campaigns';
const CD = (n) => '01900000-0000-7000-8000-00000006000' + n;

const dong = [];
function muc(id, path, { auth = 'USER', authorization, sid } = {}) {
  const m = { module: 'flash-doc', method: 'GET', path: '/api/v1' + path, auth, csrf: 'khong', msDongHo: MS };
  if (authorization) m.authorization = authorization;
  if (sid) m.sid = sid;
  dong.push({ id: 'fd-off-' + id, muc: m });
}
const e = encodeURIComponent;
const khach = { auth: null };

// ── GET /products/skus/search ─────────────────────────────────────────────
muc('sku-khong-token', SKU, khach);
muc('sku-token-rac', SKU, { ...khach, authorization: 'Bearer abc.def.ghi' });
muc('sku-phien-thu-hoi', SKU, { sid: 'off-khong-co' });
for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`sku-role-${r.toLowerCase()}`, SKU, { auth: r });
['', '0', '1', '3', '20', '49', '50', '51', '-5', '2abc', '1.9', '1e9', '0x1f', '010', ' 2', ' ', '+3', 'abc', 'NaN', 'null', 'Infinity',
  '9'.repeat(24), '9'.repeat(400), '１２'].forEach((v, i) => muc(`sku-limit-${i}`, `${SKU}?limit=${e(v)}`));
for (const [ten, qs] of Object.entries({
  'limit-lap': 'limit=1&limit=2', 'limit-lap-rac': 'limit=a&limit=2', 'limit-ngoac': 'limit[]=1', 'limit-obj': 'limit[a]=1', 'limit-cong': 'limit=+3',
  'q-lap': 'q=a&q=b', 'q-lap-cach': 'q=%20a&q=b%20', 'q-ngoac': 'q[]=S1', 'q-obj': 'q[a]=b', 'q-nul': 'q=%00', 'q-hong': 'q=%zz', 'q-byte-hong': 'q=%FF',
  'q-khoang-trang-js': 'q=%EF%BB%BFs1%C2%A0', 'q-va-limit': 'q=nhieu&limit=50', 'la': 'hacker=1&q=S1', 'thang': 'q=S1%23x',
})) muc('sku-' + ten, `${SKU}?${qs}`);
['', '  ', 's1', 'S1', 'nhieu', 'NHIEU-1', 'nhiều sku', 'áO', 'ao', '%', '_', '\\', 'S\\', '\\_', '100% c', 'n_n', '<b>', '"đẹp"', '& bền', 'không có',
  '😀', "'", 'a,b', 'quần_dài', 'x'.repeat(300)].forEach((v, i) => muc(`sku-q-${i}`, `${SKU}?q=${e(v)}`));
muc('sku-gach-cuoi', SKU + '/?q=S1');

// ── GET /flash-sale/campaigns ─────────────────────────────────────────────
muc('ds-khach', DS, khach);
muc('ds-token-rac', DS, { ...khach, authorization: 'Bearer rac' });
muc('ds-phien-thu-hoi', DS, { sid: 'off-khong-co' });
for (const r of ['USER', 'SELLER', 'ADMIN']) muc(`ds-role-${r.toLowerCase()}`, DS, { auth: r });
muc('ds-gach-cuoi', DS + '/', khach);
['1', '2', '3', '100', '101', '0', '-1', '1.5', '1e1', '0x10', ' 5', '', 'abc', 'Infinity'].forEach((v, i) => muc(`ds-limit-${i}`, `${DS}?limit=${e(v)}`, khach));
for (const t of ['DRAFT', 'SCHEDULED', 'PRE_WARMING', 'ACTIVE', 'ENDED', 'CANCELLED']) muc(`ds-status-${t.toLowerCase().replace('_', '-')}`, `${DS}?status=${t}`, khach);
for (const [ten, qs] of Object.entries({
  'status-rong': 'status=', 'status-phay': 'status=,', 'status-cach': 'status=%20', 'status-sai': 'status=xyz', 'status-nua': 'status=ENDED,xyz',
  'status-thuong': 'status=%20ended%20,Cancelled', 'status-tat-ca': 'status=DRAFT,SCHEDULED,PRE_WARMING,ACTIVE,ENDED,CANCELLED', 'status-trung': 'status=ENDED,ENDED',
  'status-s-dai': 'status=%C5%BFcheduled', 'status-i-khong-cham': 'status=act%C4%B1ve', 'status-nbsp': 'status=%C2%A0draft', 'status-nul': 'status=ENDED%00',
  'status-lap': 'status=ENDED&status=DRAFT', 'status-ngoac': 'status[]=ENDED', 'status-obj': 'status[a]=ENDED', 'limit-lap': 'limit=1&limit=2',
  'la': 'hacker=1', 'la-va-limit': 'limit=0&hacker=1', 'ca-hai-sai': 'limit=0&status=xyz', 'ca-hai-dung': 'status=ACTIVE,SCHEDULED&limit=2', 'proto': '__proto__=1&status=ENDED',
})) muc('ds-' + ten, `${DS}?${qs}`, khach);

// ── GET /flash-sale/campaigns/{idOrSlug} ──────────────────────────────────
for (let n = 1; n <= 8; n++) muc(`ct-id-${n}`, `${DS}/${CD(n)}`, khach);
for (const s of ['dang-ban', 'nhap', 'hen', 'xong', 'ban-rong', 'dang-nap', 'redis-la', '01900000-0000-9000-8000-000000060006']) muc(`ct-slug-${s}`, `${DS}/${s}`, khach);
for (const [ten, p] of Object.entries({
  'id-hoa-khong-co': '01900000-0000-7000-8000-00000006000A', 'id-khong-co': '01900000-0000-7000-8000-0000000fffff', 'id-khong-gach': CD(1).replaceAll('-', ''),
  'id-ngoac-nhon': '%7B' + CD(1) + '%7D', 'id-variant-sai': '01900000-0000-7000-7000-000000060001', 'slug-khong-co': 'khong-co', 'slug-hoa': 'DANG-BAN',
  'slug-la': e('<b>"đ\\'), 'slug-cach': '%20dang-ban', 'slug-gach-cheo': 'hen%2Fx', 'slug-dai': 'x'.repeat(500), 'slug-emoji': e('😀'),
  'nul': 'a%00b', 'byte-hong': '%FF', 'query-la': 'hen?x=1', 'gach-cuoi': 'hen/',
})) muc('ct-' + ten, `${DS}/${p}`, khach);
muc('ct-token-rac', `${DS}/hen`, { ...khach, authorization: 'Bearer rac' });
for (const r of ['USER', 'ADMIN']) muc(`ct-role-${r.toLowerCase()}`, `${DS}/dang-ban`, { auth: r });

fs.writeFileSync(process.argv[2], dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
console.error(`${dong.length} biến thể`);
