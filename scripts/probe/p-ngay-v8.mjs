#!/usr/bin/env node
// scripts/probe/p-ngay-v8.mjs — corpus cho jsquery.LaISO8601 (isISO8601 của
// validator, @IsDateString) và jsquery.NgayJS (new Date(s) của V8), lát 3f.
// Mỗi dòng: [chuỗi, isISO8601(chuỗi), new Date(chuỗi).getTime() | null].
// Phải chạy với TZ=UTC (dạng không múi là giờ địa phương; test Go dùng UTC).
// Chạy (gốc repo Go):
//   TZ=UTC NEST_BACKEND=/đường/dẫn/backend node scripts/probe/p-ngay-v8.mjs \
//     > internal/platform/jsquery/testdata/iso8601-v8.jsonl
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

if (new Date(2026, 0, 1).getTimezoneOffset() !== 0) throw new Error('cần TZ=UTC');
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
const reqCV = createRequire(reqNest.resolve('class-validator'));
const isISO = reqCV('validator/lib/isISO8601').default;

const ra = new Map();
const them = (s) => { if (!ra.has(s)) ra.set(s, [s, isISO(s), (() => { const t = new Date(s).getTime(); return Number.isNaN(t) ? null : t; })()]); };

// 1. Mẫu ngẫu nhiên (hạt cố định) từ tích năm × ngày × tách × giờ × múi.
let hat = 20261212;
const rnd = (n) => { hat = (Math.imul(hat, 1103515245) + 12345) & 0x7fffffff; return (hat >>> 8) % n; };
const Y = ['2026', '0000', '+2026', '-2026', '-0000', '2024', '1970', '+202612', '-000001'];
const D = ['', '-12', '12', '-02-29', '-02-31', '-12-12', '1212', '-1212', '12-12', '-13', '-00', '-12-32', '-W51', 'W51', '-W51-3', 'W513', '-346', '346', '-366', '-367', '-000'];
const S = ['', 'T', ' ', 't', '\t', '\u00a0', '\u2028', '\ufeff', '\n'];
const T = ['', '10', '1000', '10:00', '24:00', '2400', '24:00:00.000', '24:00:01', '23:59', '10:0', '10:00:00', '10:0000', '1000:00', '10:00:60', '10:00:59.5', '10:00:59,5', '10:00.5', '10.5', '10,5', '10:00:00.123456789', '10:00:00.', '10:00:00.1:', '9:00'];
const Z = ['', 'Z', 'z', '+07', '+0700', '+07:00', '-07:00', '+24:00', '+23:59', '-0000', '+07:0', ' GMT', ' PM', 'utc'];
const chon = (a) => a[rnd(a.length)];
for (const y of Y) for (const d of D) them(y + d);
for (let k = 0; k < 14000; k++) {
  const s = chon(S);
  them(chon(Y) + chon(D) + s + (s ? chon(T) + chon(Z) : ''));
}
// Thêm mẫu chỉ lấy chuỗi qua isISO8601 (đường @IsDateString thật đi tới new Date).
for (let k = 0, co = 0; k < 60000 && co < 6000; k++) {
  const s = chon(S);
  const x = chon(Y) + chon(D) + s + (s ? chon(T) + chon(Z) : '');
  if (!ra.has(x) && isISO(x)) { them(x); co++; }
}

// 2. Dạng legacy hay gặp.
for (const s of [
  'Dec 12 2026', 'Dec 12, 2026 10:00 PM', 'Sat, 12 Dec 2026 10:00:00 GMT', '12/12/2026', '12/12/26', '2026/12/12 10:00',
  '12 December 2026 10:00:00 +0700', 'December 12, 2026 22:00:00 GMT+0700 (Indochina Time)', '2026-12-12 10:00:00 Z',
  'Thu Jan 01 1970 00:00:00 GMT+0000', '1 2 3', '31 12', 'Feb 30 2026', '10:00 2026 Dec 1 (abc) z', 'x 2026', 'x2026',
  '2026-12-12 10:00 +07:', '2026-12-12 10:00 +7', '2026-12-12 10:00 -123', 'Sep 24 275760 00:00:00 +264:',
  'x 2026 10:00 +99999999999:', '12:00 am Dec 1 2026', '13:00 pm Dec 1 2026', '2026-12-12 10:00:00.5', '2026-12-12 10::',
  '2026-12-12 10:00:00.1234567891234', 'Dec 12 2026 ut', 'Dec 12 2026 EST', 'Dec 12 2026 pdt', '2026-12-12T10:00:00\u0000x',
  '+275760-09-13T00:00:00.000Z', '+275760-09-13T00:00:00.001Z', '-271821-04-20T00:00:00Z', '-271821-04-19T23:59:59Z',
  '+002026-12-12', '-000000-01-01', '+999999-01-01', '2026-12-12T10:00:00+01:00x', '(2026) Dec 1', 'Dec 1 2026)',
]) them(s);

// 3. Ngẫu nhiên (hạt cố định).
const BCC = ['0', '1', '2', '3', '5', '9', '0', '1', '2', '-', '-', ':', ':', '+', '.', ',', 'T', 'Z', 'W', ' ', 't', 'z', '(', ')', 'Dec', 'pm', 'GMT', ' ', ' ', 'x'];
for (let k = 0; k < 9000; k++) {
  let s = rnd(3) ? ['2026', '1999', '0000', '+2026', '-2026', '12', ''][rnd(7)] : '';
  const dai = 1 + rnd(14);
  for (let i = 0; i < dai; i++) s += BCC[rnd(BCC.length)];
  them(s);
}

for (const v of ra.values()) process.stdout.write(JSON.stringify(v) + '\n');
