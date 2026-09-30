#!/usr/bin/env node
// scripts/probe/p-search-cursor.mjs
//
// SP1 lát 1d.2, Task 2 (spec §13.B "Cursor"; KS1d Sr §4, C10, bản sửa C1):
// decodeCursor/encodeCursor THẬT của SearchService (dist/modules/search/
// services/search.service.js:241-252) cho ra gì với từng chuỗi cursor và từng
// mảng sort? internal/search (giaiCursor, maCursor) đọc corpus mà script này
// ghi, không chép tay giá trị kỳ vọng.
//
// Hai method không dùng `this`, nên probe gọi thẳng trên prototype: không dựng
// service, không nối ES, Redis hay DB.
//
// Mỗi dòng của corpus:
//   {"loai":"meta","searchServiceJsSha256"}                          (dòng đầu)
//   {"loai":"giai","lop","vao","ra"}
//     vao : chuỗi cursor đúng như decodeCursor nhận (query đã decode, nên
//           không bao giờ chứa surrogate lẻ);
//     ra  : JSON.stringify(decodeCursor(vao)) — đúng byte search_after mà
//           client ES của Nest gửi trong body — hoặc null khi decodeCursor
//           trả null (không có search_after, NB-002).
//   {"loai":"ma-hoa","sort","ra"}
//     sort: văn bản JSON của `hit.sort` như ES trả (0.0, 2.0E7, số long lớn…);
//     ra  : encodeCursor(JSON.parse(sort)).
//
// Chạy (từ gốc repo Go; cần backend đã build):
//   node scripts/probe/p-search-cursor.mjs          # chỉ in thống kê
//   node scripts/probe/p-search-cursor.mjs --ghi    # in + ghi testdata
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const TU_FILE = fileURLToPath(import.meta.url);
const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(TU_FILE), '..', '..');
const RA = path.join(REPO_GO, 'internal', 'search', 'testdata', 'cursor-search.jsonl');
const NEST = process.env.NEST_BACKEND || '/home/ddevtk/code/flash-sale/backend';
const SERVICE_JS = path.join(NEST, 'dist', 'modules', 'search', 'services', 'search.service.js');

const req = createRequire(path.join(NEST, 'package.json'));
req('reflect-metadata');
const { SearchService } = req(SERVICE_JS);
const giai = (s) => SearchService.prototype.decodeCursor.call(null, s);
const ma = (v) => SearchService.prototype.encodeCursor.call(null, v);

// Mọi ký tự "lạ" dựng bằng mã số, không viết escape trong mã nguồn.
const C = (...ma_) => String.fromCodePoint(...ma_);
const NUL = C(0);
const LS = C(0x2028);
const BOM = C(0xfeff);
// Escape \u của JSON dựng bằng mã số (gạch chéo ngược = 92).
const E = (hex) => C(92) + 'u' + hex;

const b64 = (s) => Buffer.from(s, 'utf8').toString('base64url');
const b64Chuan = (s) => Buffer.from(s, 'utf8').toString('base64');
const b64Byte = (...phan) =>
  Buffer.concat(phan.map((p) => (typeof p === 'string' ? Buffer.from(p, 'utf8') : Buffer.from(p)))).toString('base64url');

const V = [];
const DA_CO = new Set();
const them = (lop, vao) => {
  if (DA_CO.has(vao)) return;
  DA_CO.add(vao);
  V.push({ lop, vao });
};

const ID = '019ea7e7-736e-7448-b19d-e860098653e0';
const IDJ = JSON.stringify(ID);

// ── lop "mang": payload là văn bản JSON, gốc mảng hay không ──
const VAN_BAN = [
  // mảng mà ES dev trả thật (KS1d Sr §4): relevance, rating (float), newest (epoch ms), sold
  `[0.0,${IDJ}]`, `[0,${IDJ}]`, `[38.461403,"5b1b0000-0000-7000-8000-000000000205"]`,
  `[3.68,62,"5b1b0000-0000-7000-8000-000000000209"]`, `[1780933430460,${IDJ}]`, `[0,0.0,${IDJ}]`,
  `[1054390,${IDJ}]`, `[9223372036854775807,${IDJ}]`, `[-9223372036854775808,${IDJ}]`,
  // NB-010: mảng tuỳ ý vẫn thành search_after
  `[]`, `[1]`, `[null]`, `[null,"x"]`, `[1,null]`, `[1e400,"x"]`, `[-1e400,"x"]`, `[1e-400,"x"]`,
  `[12345678901234567890,"x"]`, `[1.0,"x"]`, `[-0,"x"]`, `[-0.0e-0,"x"]`, `[1E2,"x"]`, `[1e21,"x"]`, `[1e+21,"x"]`,
  `[0.1,"x"]`, `[5e-324,"x"]`, `[1.7976931348623157e308,"x"]`, `[1.7976931348623159e308,"x"]`,
  `[9007199254740993,"x"]`, `[0.30000000000000004,"x"]`, `[123456789.123456789,"x"]`, `[1e-7,"x"]`,
  `[true,"x"]`, `[false]`, `["abc","x"]`, `["1.5","x"]`, `[1,"x","y"]`, `[{},"x"]`, `[[1],"x"]`, `[[[]]]`,
  `[{"b":1,"a":2}]`, `[{"b":1,"2":1,"1":1,"a":1}]`, `[{"a":1,"a":2}]`, `[{"__proto__":1}]`,
  `[{"constructor":{"x":1}}]`, `[{"4294967295":1,"4294967294":1,"0":1}]`,
  `["a<b>&c/d"]`, `["` + LS + C(0x2029) + `"]`, `["` + E('2028') + `"]`, `["` + E('0041') + `"]`,
  `["` + E('d800') + `"]`, `["` + E('dc00') + `x"]`, `["` + E('d83d') + E('de00') + `"]`, `["` + E('0000') + `"]`,
  `["` + E('001f') + E('007f') + `"]`, String.raw`["a\"b\\c\/d\b\f\n\r\t"]`, `["Đỗ é ` + C(0x1f600) + `"]`,
  `["` + C(0x7f) + `"]`, `[${'['.repeat(100)}${']'.repeat(100)}]`,
  // khoảng trắng JSON và rác
  ` [1,"x"] `, `\n\t[1,"x"]\r\n`, BOM + `[1,"x"]`, `[1,"x"]` + NUL, `[1,"x"]` + LS, `[1,"x"]x`, `[1,"x"]]`,
  `[1,]`, `[,1]`, `[01]`, `[1.]`, `[.5]`, `[+1]`, `[NaN]`, `[Infinity]`, `[1e]`, `['a']`, `[1 2]`,
  `["a` + C(9) + `b"]`, `["a` + C(0x1f) + `b"]`, `["` + E('12') + `"]`, String.raw`["\x41"]`, `[1,"x"`, `[`,
  // gốc không phải mảng ⇒ null (NB-002)
  `{"a":1}`, `{}`, `{"0":1,"length":1}`, `1`, `"[1]"`, `null`, `true`, `""`, ``, ` `, `[1]`.repeat(2),
];
for (const s of VAN_BAN) them('mang', b64(s));
// Cursor mà golden và trafficgen nhắc tới: [1], [], {"a":1}, chuỗi rác.
for (const s of ['WzFd', 'W10', 'eyJhIjoxfQ', 'rac', 'garbage!!', 'x', '', '=']) them('mang', s);

// ── lop "utf8": byte không phải UTF-8 (thay U+FFFD kiểu WHATWG) ──
const U = (...phan) => them('utf8', b64Byte(...phan));
U('["', [0xe2, 0x82], '"]');
U('["', [0xe2, 0x82, 0x41], '"]');
U('["', [0xf0, 0x9f, 0x98], [0xed, 0xa0, 0x80], [0xc0, 0xaf], [0xef, 0xbb, 0xbf], '"]');
U('["', [0xff, 0xfe, 0x80, 0xbf], '"]');
U('["', [0xf4, 0x90, 0x80, 0x80], [0xf5], [0xe0, 0x80, 0x80], '"]');
U('["', [0xf0, 0x9f, 0x98, 0x80], [0xc3, 0xa9], '"]');
U('[1,', [0xff], '"x"]');
U([0xef, 0xbb, 0xbf], '[1]');
U('[1]', [0xe2]);
U('["', [0xc3], '"]');

// ── lop "b64": độ lỏng của Buffer.from(s, 'base64url') ──
const GOC = b64(`[0,${IDJ}]`);
const B = (s) => them('b64', s);
B(GOC);
B(b64Chuan(`[0,${IDJ}]`));
B(b64(`["??>>",${IDJ}]`));
B(b64Chuan(`["??>>",${IDJ}]`));
for (const duoi of ['=', '==', '===', 'A', 'AA', 'AAA', '=A', 'A=', '!']) B(GOC + duoi);
for (const dau of ['=', '!', ' ', 'A']) B(dau + GOC);
const CHEN = [' ', '\n', '\t', '!', '*', '~', '.', ',', '%', '#', '&', C(0xe9), C(0x141), C(0x142), C(0x13d),
  C(0x12b), C(0x100), C(0x130), C(0x1f600), LS, BOM, NUL, '=', '+', '/', '-', '_'];
for (const ch of CHEN) {
  for (const vt of [1, 7, 30, GOC.length - 2]) B(GOC.slice(0, vt) + ch + GOC.slice(vt));
}
for (const cat of [1, 2, 3, 4, 5, 10]) B(GOC.slice(0, GOC.length - cat));
for (const s of ['==', '!!!!', 'A', 'AA', 'AAAA', ' ', C(0x1f600), '-_-_', '++//']) B(s);
// Cursor dài 500 ký tự (trần MaxLength của DTO).
B(b64(`[${'1,'.repeat(185)}1]`).slice(0, 500));

// ── lop "dot-bien": đột biến ngẫu nhiên có hạt giống cố định ──
let hat = 0x1d2;
const ngauNhien = () => {
  hat = (hat + 0x6d2b79f5) | 0;
  let t = Math.imul(hat ^ (hat >>> 15), 1 | hat);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};
const chon = (ds) => ds[Math.floor(ngauNhien() * ds.length)];
const BANG = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_';
const KY_TU = [...BANG, ...BANG, '+', '/', '=', ' ', '\n', '!', '.', '%', C(0xe9), C(0x141), C(0x13d), C(0x12b),
  C(0x100), C(0x1f600), LS];
const NEN = [
  GOC, b64(`[3.68,62,${IDJ}]`), b64(`[1780933430460,${IDJ}]`), b64('[1]'), b64('[]'), b64('{"a":1}'),
  b64(`[1e400,${IDJ}]`), b64(`[12345678901234567890,${IDJ}]`), b64Chuan(`[0,${IDJ}]`), GOC + '==',
  b64(`[{"b":1,"1":2},${IDJ}]`), b64(`["` + E('d800') + `",1]`),
];
for (let i = 0; i < 900; i++) {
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

// ── encodeCursor: mảng sort dạng văn bản ES ──
const SORT = [
  `[0.0,${IDJ}]`, `[38.461403,${IDJ}]`, `[3.68,62,${IDJ}]`, `[1780933430460,${IDJ}]`, `[0,0.0,${IDJ}]`,
  `[1054390,${IDJ}]`, `[120000.5,${IDJ}]`, `[9223372036854775807,${IDJ}]`, `[-9223372036854775808,${IDJ}]`,
  `[1.0E7,${IDJ}]`, `[2.0E-7,${IDJ}]`, `[1e21,${IDJ}]`, `[0.1]`, `[5e-324]`, `[1.7976931348623157e308]`, `[-0.0]`,
  `[]`, `[null]`, `["a<b>&c","` + E('2028') + `"]`, `["Đỗ é ` + C(0x1f600) + `"]`, `["` + E('d800') + `"]`,
  `[{"b":1,"1":2}]`, `[true,false]`, ` [ 1 , "x" ] `,
];

const dong = [];
const nestSha = crypto.createHash('sha256').update(fs.readFileSync(SERVICE_JS)).digest('hex');
dong.push({ loai: 'meta', searchServiceJsSha256: nestSha });
const thongKe = {};
for (const v of V) {
  // Duyệt theo code point: cặp surrogate hợp lệ ra một code point ≥ 0x10000,
  // surrogate lẻ ra chính nó (0xD800–0xDFFF).
  for (const ch of v.vao) {
    const cp = ch.codePointAt(0);
    if (cp >= 0xd800 && cp <= 0xdfff) throw new Error('vao có surrogate lẻ: ' + JSON.stringify(v.vao));
  }
  const kq = giai(v.vao);
  dong.push({ loai: 'giai', lop: v.lop, vao: v.vao, ra: kq === null ? null : JSON.stringify(kq) });
  const tk = (thongKe[v.lop] ??= { tong: 0, mang: 0 });
  tk.tong++;
  if (kq !== null) tk.mang++;
}
for (const s of SORT) dong.push({ loai: 'ma-hoa', sort: s, ra: ma(JSON.parse(s)) });

const noiDung = dong.map((d) => JSON.stringify(d)).join('\n') + '\n';
console.log(`node ${process.version}, search.service.js sha256 ${nestSha}`);
for (const [lop, tk] of Object.entries(thongKe)) console.log(lop.padEnd(9), JSON.stringify(tk));
console.log(`giai=${V.length} ma-hoa=${SORT.length} sha256=${crypto.createHash('sha256').update(noiDung).digest('hex')}`);
if (GHI) {
  fs.mkdirSync(path.dirname(RA), { recursive: true });
  fs.writeFileSync(RA, noiDung);
  console.log(`đã ghi ${path.relative(REPO_GO, RA)} (${Buffer.byteLength(noiDung)} byte)`);
}
