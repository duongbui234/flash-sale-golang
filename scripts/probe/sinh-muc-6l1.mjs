#!/usr/bin/env node
// scripts/probe/sinh-muc-6l1.mjs — sinh pv-quantri.muc.jsonl và search-quantri.muc.jsonl: biến
// thể cho năm route quản trị của SP6 lát 1.
//
//   node scripts/probe/sinh-muc-6l1.mjs test/golden/offline
//
// "@<tên>" trong id là trạng thái đầu của Elasticsearch hay DLQ (cmd/api/replaydiff_sp6l1_test.go
// dựng); chuỗi nhiều bước nằm ở replaydiff.KichBan6l1Search.
import fs from 'node:fs';
import path from 'node:path';

const MS = 1794625445678; // 2026-11-14 03:04:05.678 UTC ⇒ index products_v1_202611140304
let dong;
const LUOT = { auth: 'ADMIN', csrf: 'co', ct: 'application/json' };
function muc(module, id, method, duong, opt = {}) {
  const { auth, csrf, ct, body, authorization, sid } = { ...LUOT, ...opt };
  const m = { module, method, path: '/api/v1/admin/' + duong, auth, csrf, msDongHo: MS };
  if (authorization) m.authorization = authorization;
  if (sid) m.sid = sid;
  if (body !== undefined) {
    m.body = typeof body === 'string' ? body : JSON.stringify(body);
    if (ct) m.contentType = ct;
  }
  dong.push({ id: `${module}-off-${id}`, muc: m });
}

// Ca chung: đăng nhập, quyền, CSRF, thân lạ, gạch cuối. nen là trạng thái đầu.
function chung(module, ten, method, duong, body, nen = '') {
  const c = (id, opt) => muc(module, `${ten}-${id}${nen}`, method, duong, { body, ...opt });
  c('dung');
  c('khong-token', { auth: null });
  c('token-rac', { auth: null, authorization: 'Bearer abc.def.ghi' });
  c('phien-thu-hoi', { sid: 'off-khong-co' });
  for (const r of ['USER', 'SELLER']) c(`role-${r.toLowerCase()}`, { auth: r });
  muc(module, `${ten}-gach-cuoi${nen}`, method, duong + '/', { body });
  if (method === 'GET') return;
  c('csrf-lech', { csrf: 'lech' });
  c('csrf-thieu', { csrf: 'khong' });
  c('role-user-than-hong', { auth: 'USER', body: '{' });
  c('khong-than', { body: undefined });
  c('than-rong', { body: '' });
  c('than-object-rong', { body: {} });
  c('than-khoa-la', { body: { ...body, hacker: 1 } });
  c('than-mang', { body: [1] });
  c('than-null', { body: 'null' });
  c('json-hong', { body: '{"a":' });
  c('text-plain', { body: 'x', ct: 'text/plain' });
}

function ghi(ten) {
  if (new Set(dong.map((d) => d.id)).size !== dong.length) throw new Error('trùng id');
  fs.writeFileSync(path.join(process.argv[2], ten + '.muc.jsonl'), dong.map((d) => JSON.stringify(d)).join('\n') + '\n');
  console.error(ten, dong.length, 'biến thể');
}

// ── Dựng lại product view (seed product-view.sql) ───────────────────────────
dong = [];
const PV = 'pv-quantri';
const sp = (n) => `01900000-0000-7000-8000-0000005000${n}`;
const mot = (id, x) => muc(PV, `mot-${id}`, 'POST', `product-view/${x}/rebuild`);
chung(PV, 'mot', 'POST', `product-view/${sp('01')}/rebuild`, {});
for (const n of ['02', '03', '04', '05', '06', '07', '08', '09', '10', '99']) mot(`sp-${n}`, sp(n));
mot('khong-co', '01900000-0000-7000-8000-000000509999');
mot('hoa', sp('02').toUpperCase());
mot('uuid-la', '01900000-0000-9000-c000-000000500001');
mot('uuid-khong', '00000000-0000-0000-0000-000000000000');
mot('uuid-ff', 'FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF');
mot('id-rac', 'abc');
mot('id-ngoac', `%7B${sp('01')}%7D`);
mot('id-khong-gach', sp('01').replaceAll('-', ''));
mot('id-xuong-dong', sp('01') + '%0A');
mot('id-rebuild-all', '_rebuild-all');
chung(PV, 'tatca', 'POST', 'product-view/_rebuild-all', { batchSize: 4 });
['1', '3', '9', '10', '0', '-0', '-1', '2.5', '1e2', '1e400', '-1e400', '1e18', '1e21', '9223372036854775807', '"3"', '"0"', '"-1"', '" 5 "', '"+5"', '"0x10"', '"0b11"', '"1_0"',
  '"1e1"', '"3.0"', '"abc"', '""', '" "', '"3\\u0000"', '"\\ud800"', '"\\u00a03"', 'true', 'false', 'null', '[]', '[3]', '["3"]', '{}', '{"a":1}']
  .forEach((v, i) => muc(PV, `tatca-lo-${String(i).padStart(2, '0')}`, 'POST', 'product-view/_rebuild-all', { body: `{"batchSize":${v}}` }));
muc(PV, 'tatca-lo-trung-khoa', 'POST', 'product-view/_rebuild-all', { body: '{"batchSize":"abc","batchSize":2}' });
ghi(PV);

// ── Tìm kiếm (seed search-dongbo.sql) ───────────────────────────────────────
dong = [];
const SQ = 'search-quantri';
const re = (id, body, nen = '') => muc(SQ, `reindex-${id}${nen}`, 'POST', 'search/reindex', { body });
// Thân sai thì dừng ở DTO: trạng thái đầu để trống, chạm vào Elasticsearch là lộ index mồ côi.
chung(SQ, 'reindex', 'POST', 'search/reindex', { targetVersion: '7_7' });
['5', '"a"', '"A_1"', '""', '" 1"', '"1\\n"', '"１"', 'true', '[]', '["1"]', '{}'].forEach((v, i) => re(`phien-ban-${i}`, `{"targetVersion":${v}}`));
['"true"', '1', '0', '[]', '{}'].forEach((v, i) => re(`nap-lai-${i}`, `{"fullBackfill":${v}}`));
re('hai-sai', { targetVersion: 'x', fullBackfill: 'x' });
// Chạy thật.
re('mac-dinh', {}, '@alias-mot');
re('null', { targetVersion: null, fullBackfill: null }, '@alias-mot');
re('phien-ban', { targetVersion: '2_0', fullBackfill: false }, '@alias-hai');
re('nap-lai', { targetVersion: '9', fullBackfill: true }, '@alias-mot');
re('nap-lai-khong-alias', { fullBackfill: true });
re('trung-index', { targetVersion: '1' }, '@alias-mot');
re('trung-mo-coi', { targetVersion: '3' }, '@mo-coi');
re('tai-lieu-hong', { targetVersion: '4' }, '@tai-lieu-hong');
re('ten-qua-dai', { targetVersion: '1'.repeat(250) }, '@alias-mot');
// DLQ.
chung(SQ, 'phatlai', 'POST', 'search/dlq/replay', {}, '@dlq-hai');
for (const n of ['rong', 'du-loai', 'tin-hong', 'mot-tram-le-ba']) muc(SQ, `phatlai-${n}@dlq-${n}`, 'POST', 'search/dlq/replay');
chung(SQ, 'dem', 'GET', 'search/dlq/size', undefined, '@dlq-hai');
for (const n of ['rong', 'du-loai', 'tin-hong', 'mot-tram-le-ba']) muc(SQ, `dem-${n}@dlq-${n}`, 'GET', 'search/dlq/size');
ghi(SQ);
