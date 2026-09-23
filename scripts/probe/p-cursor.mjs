#!/usr/bin/env node
// scripts/probe/p-cursor.mjs
//
// SP1 lát 1c.1, Task 4 (spec §12.3, S29; KS1c mảng reviews "Cursor" + bản sửa
// C4/C5, mảng listing §4): encodeCursor/decodeCursor THẬT của NestJS cho ra gì
// với từng chuỗi cursor? internal/platform/pagination đọc corpus mà script này
// ghi (testdata/node-cursor.jsonl), không chép tay giá trị kỳ vọng.
//
// Nguồn sự thật là bản build Nest đang chạy: <NEST_BACKEND>/dist/shared/utils/
// cursor.js (port của src/shared/utils/cursor.ts). Cần repo Nest đã build khi
// SINH corpus; test Go chỉ đọc file đã ghi.
//
// decodeCursor gọi `new Date(createdAt)`. Dạng có giờ mà không múi giờ được V8
// hiểu là giờ ĐỊA PHƯƠNG, nên ở sát biên ±8.64e15 ms kết quả phụ thuộc TZ của
// tiến trình Nest — kể cả offset LMT của tzdata ở quá khứ xa (năm −271821:
// Asia/Ho_Chi_Minh +07:06:30, Pacific/Kiritimati −10:29:20). Vì vậy mỗi chuỗi
// được giải ở 4 TZ bằng tiến trình con: UTC, +07 (dev), Etc/GMT+12 (−12) và
// Pacific/Kiritimati (+14 hiện nay).
//
// Mỗi dòng của corpus:
//   {"loai":"meta","cursorJsSha256","tz"}                          (dòng đầu)
//   {"loai":"giai","lop","vao","es5","satBien","hopLe":[4 TZ],"id"}
//     vao   : chuỗi cursor (đúng thứ decodeCursor nhận, sau khi query đã decode)
//     hopLe : decodeCursor khác null ở từng TZ, theo thứ tự meta.tz
//     id    : payload.id khi hợp lệ ở ít nhất một TZ, ngược lại null
//     es5   : JSON.parse ra createdAt là chuỗi VÀ chuỗi đó (cắt ở NUL đầu tiên,
//             vì bộ parse ngày của V8 coi NUL là hết chuỗi) khớp cú pháp nhánh
//             ISO mà V8 thử trước (ParseES5DateTime, kể cả ba mở rộng của V8:
//             phần lẻ giây 1+ chữ số, múi ±hhmm, t/z thường). Cờ này do regex
//             của script tính, ĐỘC LẬP với code Go.
//     satBien: es5, dạng giờ địa phương, Nest nhận ở ít nhất một TZ, và cách
//             biên ±8.64e15 ms không quá 1 ngày (tính theo cách hiểu UTC của
//             chính chuỗi đó; ngoài TimeClip cũng tính): vùng mà kết quả của
//             Nest tuỳ TZ.
//   {"loai":"ma-hoa","id","ms","ra"}   ra = encodeCursor({id, createdAt: new Date(ms)})
//
// Chuỗi đầu vào không bao giờ chứa surrogate lẻ: query string đã decode của
// Express (querystring.unescape) luôn là UTF-16 hợp lệ.
//
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-cursor.mjs          # chỉ in thống kê
//   node scripts/probe/p-cursor.mjs --ghi    # in + ghi testdata
// Repo Nest khác chỗ mặc định: NEST_BACKEND=/đường/dẫn/backend node ...
'use strict';

import { spawnSync, execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const TU_FILE = fileURLToPath(import.meta.url);

// ── Tiến trình con: giải một loạt cursor ở TZ của chính nó ──
if (process.argv[2] === '--con') {
  const { decodeCursor } = createRequire(TU_FILE)(process.argv[3]);
  const vao = JSON.parse(fs.readFileSync(0, 'utf8'));
  const ra = vao.map((s) => {
    const c = decodeCursor(s);
    return c === null ? null : c.id;
  });
  process.stdout.write(JSON.stringify(ra));
  process.exit(0);
}

const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(TU_FILE), '..', '..');
const RA = path.join(REPO_GO, 'internal', 'platform', 'pagination', 'testdata', 'node-cursor.jsonl');
const NEST = process.env.NEST_BACKEND || '/home/ddevtk/code/flash-sale/backend';
const CURSOR_JS = path.join(NEST, 'dist', 'shared', 'utils', 'cursor.js');
const TZ = ['UTC', 'Asia/Ho_Chi_Minh', 'Etc/GMT+12', 'Pacific/Kiritimati'];

const { encodeCursor } = createRequire(TU_FILE)(CURSOR_JS);

// Mọi ký tự "lạ" dựng bằng mã số, không viết escape trong mã nguồn.
const C = (...ma) => String.fromCodePoint(...ma);
const NUL = C(0);
const LS = C(0x2028);
const BOM = C(0xfeff);

const ID = '5b1c0000-0000-7000-8000-000000000003';
const ISO = '2026-01-01T10:00:04.000Z';
const b64 = (s) => Buffer.from(s, 'utf8').toString('base64url');
const cur = (id, ca) => b64(JSON.stringify({ id, createdAt: ca }));

const V = [];
const DA_CO = new Set();
const them = (lop, vao) => {
  if (DA_CO.has(vao)) return;
  DA_CO.add(vao);
  V.push({ lop, vao });
};

// ── lop "iso": createdAt dựng từ cú pháp ES5 của V8, đủ loại giá trị trong và
// ngoài khoảng (tháng 00/13, ngày 00/32, 24:00, 23:60, múi +24:00…) ──
const NAM = ['2026', '0000', '1970', '9999', '+002026', '-000001', '+010000', '-010000', '+000000', '-000000'];
const NGAY = ['', '-01', '-12', '-00', '-13', '-01-01', '-02-28', '-02-29', '-02-30', '-02-31', '-04-31', '-12-31',
  '-01-00', '-01-32', '-00-01', '-13-01'];
const GIO = ['', 'T10:00', 'T00:00', 'T23:59', 't10:00', 'T10:00:05', 'T23:59:59', 'T10:00:05.1', 'T10:00:05.12',
  'T10:00:05.123', 'T10:00:05.1234', 'T10:00:05.000000000123', 'T10:00:05.0000000001234567891', 'T24:00',
  'T24:00:00', 'T24:00:00.000', 'T24:00:00.0001', 'T24:01', 'T24:00:01', 'T25:00', 'T23:60', 'T23:59:60',
  'T10:00:05.', 'T1:00', 'T10:0', 'T10:00:5', 'T100:00', 'T', 'T10', 'T10:', 'T10:00.5'];
const MUI = ['', 'Z', 'z', '+07:00', '-07:00', '+00:00', '-00:00', '+0700', '-1230', '+23:59', '+2359', '+24:00',
  '+23:60', '+2400', '+07', '+7:00', '+07:0', '+070', 'Zz', 'UTC', ' Z', 'Z ', '+07:00Z', '+14:00', '-12:00'];
for (const n of NAM) {
  for (const d of NGAY) {
    for (const [g, m] of [['', ''], ['', 'Z'], ['T10:00', ''], ['T10:00:05.123', 'Z'], ['T10:00', '+07:00']]) {
      them('iso', cur(ID, n + d + g + m));
    }
  }
}
for (const g of GIO) {
  for (const m of ['', 'Z', '+07:00', '+0700']) them('iso', cur(ID, '2026-01-01' + g + m));
}
for (const m of MUI) {
  for (const g of ['T10:00', 'T10:00:05.123', '']) them('iso', cur(ID, '2026-01-01' + g + m));
}
// Biên ±8.64e15 ms (TimeClip): dạng ngày (UTC), có múi, và giờ địa phương.
for (const ca of [
  '+275760-09-13', '+275760-09-14', '+275760-09-12T24:00Z', '+275760-09-13T24:00Z', '+275760-09-13T00:00:00Z',
  '+275760-09-13T00:00:00.001Z', '+275760-09-13T00:00:00.0001Z', '+275760-09-13T00:00:00.0009Z',
  '+275760-09-13T00:00:00.0000000001234567891Z', '+275760-09-13T00:00:00.00000000000000000000001Z',
  '+275760-09-13T00:00:00-00:01', '+275760-09-13T00:00:00+00:01', '+275760-09-13T14:00+14:00',
  '+275760-09-13T14:01+14:00', '+275760-09-12T12:00-12:00', '+275760-09-12T12:01-12:00',
  '+275760-09-13T00:00', '+275760-09-12T12:00', '+275760-09-12T12:00:00.001', '+275760-09-12T11:59:59.999',
  '+275760-09-12T00:00', '+275760-09-10T00:00', '+275760-09-13T00:00:00.000',
  '-271821-04-20', '-271821-04-19', '-271821-04-20T00:00:00Z', '-271821-04-19T23:59:59.999Z',
  '-271821-04-20T00:00:00+00:01', '-271821-04-20T00:00:00-00:01', '-271821-04-19T10:00-14:00',
  '-271821-04-20T14:00', '-271821-04-20T13:59:59.999', '-271821-04-20T14:00:00.001', '-271821-04-21T00:00',
  '-271821-04-20T00:00', '-271821-04-23T00:00',
]) {
  them('iso', cur(ID, ca));
}
// V8 coi NUL là hết chuỗi.
for (const ca of [ISO + NUL, ISO + NUL + 'rac', '2026' + NUL + '-13', NUL + '2026', '2026-01-01T10:00' + NUL + 'Z',
  '2026-01-01T' + NUL, NUL]) {
  them('iso', cur(ID, ca));
}

// ── lop "legacy": V8 nhận qua bộ parse legacy (ngoài nhánh ES5) ⇒ ID-014 ──
for (const ca of ['1', '2026/01/01', 'Jan 1 2026', 'Sat, 01 Jan 2026', 'abc 1', '2026-01-01 10:00', ' 2026-01-01',
  '2026-01-01 ', '2026-1-1', '2026-01-1', '+2026-01-01', '20260-01-01', '002026', '2026-01-01Z', '2026-01-01z',
  'Thu, 01 Jan 1970 00:00:00 GMT', '2026-01-01T10:00:00 GMT', '1/2/3', '12:00 2026-01-01', '2026-01-01 (ghi chu)',
  C(0x0662, 0x0660, 0x0662, 0x0666) + '-01-01', 'x', '', ' ', 'NaN', 'Infinity', '2026-01-01T10:00:00.000Z ',
  '2026-01-01T10:00:00,5Z', '2026-01-01T10:00:00.000UTC', 'T10:00', '-2026-01-01', '2026-01-01T10:00:00+07:00:00']) {
  them('legacy', cur(ID, ca));
}

// ── lop "kieu": kiểu và key của payload ──
const J = (s) => them('kieu', b64(s));
const IDJ = JSON.stringify(ID);
const ISOJ = JSON.stringify(ISO);
for (const s of [
  `{"id":${IDJ},"createdAt":1767261604000}`, `{"id":${IDJ},"createdAt":null}`, `{"id":${IDJ},"createdAt":true}`,
  `{"id":${IDJ},"createdAt":{}}`, `{"id":${IDJ},"createdAt":[${ISOJ}]}`, `{"id":${IDJ}}`,
  `{"id":1,"createdAt":${ISOJ}}`, `{"id":null,"createdAt":${ISOJ}}`, `{"createdAt":${ISOJ}}`,
  `{"id":{},"createdAt":${ISOJ}}`, `{"id":[${IDJ}],"createdAt":${ISOJ}}`, `{"id":true,"createdAt":${ISOJ}}`,
  `{"ID":${IDJ},"createdAt":${ISOJ}}`, `{"id":${IDJ},"CreatedAt":${ISOJ}}`, `{"Id":${IDJ},"createdat":${ISOJ}}`,
  `{"id":1,"id":${IDJ},"createdAt":${ISOJ}}`, `{"id":${IDJ},"id":1,"createdAt":${ISOJ}}`,
  `{"id":${IDJ},"createdAt":"x","createdAt":${ISOJ}}`, `{"id":${IDJ},"createdAt":${ISOJ},"createdAt":"x"}`,
  `{"a":1,"id":${IDJ},"b":[1,2,{"c":null}],"createdAt":${ISOJ},"z":"y"}`,
  `{"__proto__":{"id":${IDJ},"createdAt":${ISOJ}}}`, `{"__proto__":1,"id":${IDJ},"createdAt":${ISOJ}}`,
  `{"constructor":1,"id":${IDJ},"createdAt":${ISOJ}}`,
  `[${IDJ},${ISOJ}]`, `[]`, `${IDJ}`, `123`, `null`, `true`, `{}`, ``, ` `,
  `{"id":"","createdAt":${ISOJ}}`, `{"id":"abc","createdAt":${ISOJ}}`, `{"id":" ${ID}","createdAt":${ISOJ}}`,
  `{"id":"${ID.toUpperCase()}","createdAt":${ISOJ}}`, `{"id":"{${ID}}","createdAt":${ISOJ}}`,
]) {
  J(s);
}

// ── lop "json": cú pháp văn bản JSON và escape ──
const R = String.raw;
// Escape \u của JSON dựng bằng mã số (gạch chéo ngược = 92): mã nguồn không
// chứa escape unicode dạng văn bản, nên tool ghi file không giải mã được.
const E = (hex) => C(92) + 'u' + hex;
const JS = (s) => them('json', b64(s));
for (const s of [
  ` {"id":${IDJ},"createdAt":${ISOJ}} `, `\n\t{"id":${IDJ},"createdAt":${ISOJ}}\r\n`,
  BOM + `{"id":${IDJ},"createdAt":${ISOJ}}`, `{"id":${IDJ},"createdAt":${ISOJ}}x`,
  `{"id":${IDJ},"createdAt":${ISOJ}}` + NUL, `{"id":${IDJ},"createdAt":${ISOJ}}` + LS,
  `{"id":${IDJ},"createdAt":${ISOJ},}`, `{"id":${IDJ} "createdAt":${ISOJ}}`, `{id:${IDJ},"createdAt":${ISOJ}}`,
  `{'id':${IDJ},"createdAt":${ISOJ}}`, `{"id":${IDJ},"createdAt":${ISOJ}}/*c*/`, `{"id":${IDJ},"createdAt":${ISOJ}`,
  `{"x":NaN,"id":${IDJ},"createdAt":${ISOJ}}`, `{"x":1e999,"id":${IDJ},"createdAt":${ISOJ}}`,
  `{"x":01,"id":${IDJ},"createdAt":${ISOJ}}`, `{"x":-0.0e-0,"id":${IDJ},"createdAt":${ISOJ}}`,
  `{"x":${'['.repeat(3000)}${']'.repeat(3000)},"id":${IDJ},"createdAt":${ISOJ}}`,
  `{"id":"${E('0000')}","createdAt":"2026"}`, `{"id":"${E('d800')}","createdAt":"2026"}`,
  `{"id":"${E('dc00')}x","createdAt":"2026"}`, `{"id":"${E('d83d')}${E('de00')}","createdAt":"2026"}`,
  R`{"id":"a\"b\\c\/d\b\f\n\r\t","createdAt":"2026"}`, `{"id":"${E('0035')}b1c0000-0000-7000-8000-000000000003","createdAt":"2026"}`,
  `{"id":"x","createdAt":"${E('0032')}026"}`, `{"id":"x","createdAt":"2026${E('0000')}-13"}`,
  `{"id":"x","createdAt":"2026-01-01T10:00${E('0000')}Z"}`, `{"${E('0069')}d":"x","createdAt":"2026"}`,
  R`{"id":"\x41","createdAt":"2026"}`, `{"id":"${E('12')}","createdAt":"2026"}`,
  `{"id":"a` + C(9) + `b","createdAt":"2026"}`, `{"id":"a` + C(0x1f) + `b","createdAt":"2026"}`,
  `{"id":"a` + C(0x7f) + `b","createdAt":"2026"}`, `{"id":"` + LS + C(0x2029, 0xe9, 0x1f600) + `","createdAt":"2026"}`,
  `{"id":"x","createdAt":"2026"}`.repeat(2),
]) {
  JS(s);
}

// ── lop "utf8": byte không phải UTF-8 (Buffer.toString('utf8') thay bằng
// U+FFFD theo luật "maximal subpart" của WHATWG) ──
const U = (...phan) => them('utf8', Buffer.concat(phan.map((p) => (typeof p === 'string' ? Buffer.from(p, 'utf8') : Buffer.from(p)))).toString('base64url'));
U('{"id":"', [0xe2, 0x82], '","createdAt":"2026"}');
U('{"id":"', [0xe2, 0x82, 0x41], '","createdAt":"2026"}');
U('{"id":"', [0xf0, 0x9f, 0x98], [0xed, 0xa0, 0x80], [0xc0, 0xaf], [0xef, 0xbb, 0xbf], '","createdAt":"2026"}');
U('{"id":"', [0xff, 0xfe, 0x80, 0xbf], '","createdAt":"2026"}');
U('{"id":"', [0xf4, 0x90, 0x80, 0x80], [0xf5], [0xe0, 0x80, 0x80], '","createdAt":"2026"}');
U('{"id":"', [0xf0, 0x9f, 0x98, 0x80], [0xc3, 0xa9], '","createdAt":"2026"}');
U('{"id":"x","createdAt":"2026', [0xc3], '"}');
U('{"id":"x",', [0xff], '"createdAt":"2026"}');
U([0xef, 0xbb, 0xbf], '{"id":"x","createdAt":"2026"}');
U('{"id":"x","createdAt":"2026"}', [0xe2]);
U('{"id":"', [0xe2, 0x82], '"', [0xe2], ',"createdAt":"2026"}');

// ── lop "b64": độ lỏng của Buffer.from(s, 'base64url') ──
const GOC = cur(ID, ISO);
const B = (s) => them('b64', s);
B(GOC);
B(Buffer.from(JSON.stringify({ id: ID, createdAt: ISO }), 'utf8').toString('base64'));
B(b64(JSON.stringify({ id: ID + '?>', createdAt: ISO })));
B(Buffer.from(JSON.stringify({ id: ID + '?>', createdAt: ISO }), 'utf8').toString('base64'));
for (const duoi of ['=', '==', '===', 'A', 'AA', 'AAA', '=A', 'A=', '!']) B(GOC + duoi);
for (const dau of ['=', '!', ' ', 'A']) B(dau + GOC);
const CHEN = [' ', '\n', '\t', '\r', '!', '*', '~', '.', ',', '%', '#', '&', C(0xe9), C(0x141), C(0x142), C(0x13d),
  C(0x12b), C(0x12f), C(0x100), C(0x130), C(0x1f600), LS, BOM, NUL, '=', '+', '/', '-', '_'];
for (const ch of CHEN) {
  for (const vt of [1, 7, 30, GOC.length - 2]) B(GOC.slice(0, vt) + ch + GOC.slice(vt));
}
for (const cat of [1, 2, 3, 4, 5, 10]) B(GOC.slice(0, GOC.length - cat));
for (const s of ['', '=', '==', '!!!!', 'A', 'AA', 'AAAA', ' ', C(0x1f600), '-_-_', '++//']) B(s);
// Chuỗi dài: đi qua nhánh cấp phát khác của Buffer.from (>= 1024 và >= 4096 ký tự).
B(b64(JSON.stringify({ pad: 'x'.repeat(900), id: ID, createdAt: ISO })));
B(b64(JSON.stringify({ pad: 'x'.repeat(3500), id: ID, createdAt: ISO })));
B(b64(JSON.stringify({ pad: 'x'.repeat(3500), id: ID, createdAt: ISO })).replace(/(.{76})/g, '$1\n'));
B(b64(JSON.stringify({ pad: 'x'.repeat(3500), id: ID, createdAt: ISO })) + '!'.repeat(2000));

// ── lop "dot-bien": đột biến ngẫu nhiên có hạt giống cố định ──
let hat = 0x1c1;
const ngauNhien = () => {
  hat = (hat + 0x6d2b79f5) | 0;
  let t = Math.imul(hat ^ (hat >>> 15), 1 | hat);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};
const chon = (ds) => ds[Math.floor(ngauNhien() * ds.length)];
const BANG = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_';
const KY_TU = [...BANG, ...BANG, '+', '/', '=', ' ', '\n', '!', '.', '%', C(0xe9), C(0x141), C(0x13d), C(0x12b),
  C(0x12f), C(0x100), C(0x1f600), LS];
const NEN = [
  GOC, cur(ID.toUpperCase(), ISO), cur(ID, '2026-01-01'), cur(ID, '1'), cur('abc', ISO), cur(ID, '2026-01-01T10:00'),
  b64('{"id":"x","createdAt":"2026"}'), Buffer.from(JSON.stringify({ id: ID, createdAt: ISO })).toString('base64'),
  GOC + '==', cur('', ISO), cur(ID + C(0xe9), ISO), cur(ID, '+275760-09-13T00:00:00Z'), cur(ID, '2026-02-30'),
  cur(ID, '2026-01-01T24:00'),
];
for (let i = 0; i < 1100; i++) {
  const ky = Array.from(chon(NEN));
  const soLan = 1 + Math.floor(ngauNhien() * 3);
  for (let k = 0; k < soLan; k++) {
    const vt = Math.floor(ngauNhien() * (ky.length + 1));
    const phep = Math.floor(ngauNhien() * 4);
    if (phep === 0 || ky.length === 0) ky.splice(vt, 0, chon(KY_TU));
    else if (phep === 1) ky.splice(Math.min(vt, ky.length - 1), 1);
    else if (phep === 2) ky[Math.min(vt, ky.length - 1)] = chon(KY_TU);
    else if (vt + 1 < ky.length) [ky[vt], ky[vt + 1]] = [ky[vt + 1], ky[vt]];
  }
  them('dot-bien', ky.join(''));
}

// ── Chạy decodeCursor thật ở từng TZ ──
const vaoDs = V.map((v) => v.vao);
const theoTZ = TZ.map((tz) => {
  const r = spawnSync(process.execPath, [TU_FILE, '--con', CURSOR_JS], {
    input: JSON.stringify(vaoDs),
    env: { PATH: process.env.PATH, TZ: tz },
    maxBuffer: 1 << 28,
  });
  if (r.status !== 0) throw new Error(`tiến trình con TZ=${tz} lỗi: ${r.stderr}`);
  const ra = JSON.parse(r.stdout.toString('utf8'));
  if (ra.length !== vaoDs.length) throw new Error(`TZ=${tz}: ${ra.length} kết quả, muốn ${vaoDs.length}`);
  return ra;
});

// Cú pháp nhánh ES5 của V8 (dateparser-inl.h ParseES5DateTime), chỉ cú pháp;
// năm -000000 bị nhánh ES5 trả về cho legacy nên không tính. Nhóm 1: có phần
// giờ; nhóm 2: có múi giờ.
const ES5 = /^(?:\+\d{6}|-(?!000000)\d{6}|\d{4})(?:-\d{2}(?:-\d{2})?)?(?:([Tt])\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?([Zz]|[+-]\d{2}:\d{2}|[+-]\d{4})?)?$/;
const MOT_NGAY = 86400000;
const MS_TOI_DA = 8.64e15;
const createdAtCua = (vao) => {
  try {
    const p = JSON.parse(Buffer.from(vao, 'base64url').toString('utf8'));
    return typeof p?.createdAt === 'string' ? p.createdAt : null;
  } catch {
    return null;
  }
};
const catNUL = (ca) => {
  const i = ca.indexOf(NUL);
  return i >= 0 ? ca.slice(0, i) : ca;
};
const laES5 = (ca) => ca !== null && ES5.test(catNUL(ca));
const laSatBien = (ca) => {
  if (!laES5(ca)) return false;
  const s = catNUL(ca);
  const m = ES5.exec(s);
  if (!m[1] || m[2]) return false;
  return !(Math.abs(Date.parse(s + 'Z')) <= MS_TOI_DA - MOT_NGAY);
};

const dong = [];
const nestSha = crypto.createHash('sha256').update(fs.readFileSync(CURSOR_JS)).digest('hex');
let nestCommit = '';
try {
  nestCommit = execFileSync('git', ['-C', NEST, 'rev-parse', '--short', 'HEAD']).toString().trim();
} catch {
  nestCommit = 'khong-ro';
}
// Không ghi phiên bản Node hay commit Nest vào file (chỉ in ra), để sha256 của
// corpus chỉ đổi khi chính cursor.js hoặc kết quả đổi.
dong.push({ loai: 'meta', cursorJsSha256: nestSha, tz: TZ });

const thongKe = {};
V.forEach((v, i) => {
  const ids = theoTZ.map((ra) => ra[i]);
  const idHopLe = ids.filter((x) => x !== null);
  if (new Set(idHopLe).size > 1) throw new Error(`id khác nhau giữa các TZ: ${JSON.stringify(v.vao)}`);
  const ca = createdAtCua(v.vao);
  const es5 = laES5(ca);
  const hopLe = ids.map((x) => x !== null);
  const satBien = hopLe.some(Boolean) && laSatBien(ca);
  dong.push({ loai: 'giai', lop: v.lop, vao: v.vao, es5, satBien, hopLe, id: idHopLe.length ? idHopLe[0] : null });
  const tk = (thongKe[v.lop] ??= { tong: 0, hopLeMoiTZ: 0, hopLeMotSoTZ: 0, es5: 0, legacyHopLe: 0, satBien: 0 });
  tk.tong++;
  if (hopLe.every(Boolean)) tk.hopLeMoiTZ++;
  else if (hopLe.some(Boolean)) tk.hopLeMotSoTZ++;
  if (es5) tk.es5++;
  if (!es5 && hopLe.some(Boolean)) tk.legacyHopLe++;
  if (satBien) tk.satBien++;
});

// ── encodeCursor ──
const ID_MA_HOA = [ID, ID.toUpperCase(), '', 'a"b\\c/d', C(0, 1, 8, 9, 10, 12, 13, 31, 127), '<b>&amp;</b>',
  C(0x2028, 0x2029), 'Đỗ é', C(0x1f600), BOM + 'x'];
const MS = [0, 1767261604000, 1767261604123, 253402300799999, -62167219200000];
for (const id of ID_MA_HOA) {
  for (const ms of MS) dong.push({ loai: 'ma-hoa', id, ms, ra: encodeCursor({ id, createdAt: new Date(ms) }) });
}

const noiDung = dong.map((d) => JSON.stringify(d)).join('\n') + '\n';
console.log(`node ${process.version}, Nest ${nestCommit}, cursor.js sha256 ${nestSha}`);
for (const [lop, tk] of Object.entries(thongKe)) console.log(lop.padEnd(9), JSON.stringify(tk));
console.log(`giai=${V.length} ma-hoa=${ID_MA_HOA.length * MS.length} sha256=${crypto.createHash('sha256').update(noiDung).digest('hex')}`);
if (GHI) {
  fs.mkdirSync(path.dirname(RA), { recursive: true });
  fs.writeFileSync(RA, noiDung);
  console.log(`đã ghi ${path.relative(REPO_GO, RA)} (${Buffer.byteLength(noiDung)} byte)`);
}
