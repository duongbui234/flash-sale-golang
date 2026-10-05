#!/usr/bin/env node
// scripts/probe/p-jsbody.mjs
//
// SP2 lát 2a, Task 3 (spec SP2 §5.3, §10.1; A4, A5, A16, A17; KS2 M4 §3.2 và
// phản biện CS-C4): với một request thô, body-parser của NestJS cho req.body
// gì, hay ném lỗi gì? internal/platform/jsbody phải ra y hệt; test của nó đọc
// corpus probe này ghi, không chép tay giá trị kỳ vọng.
//
// Oracle chạy OFFLINE đúng lớp body-parser của Nest, không gọi Nest :8100:
//   - express 5.2.1 nạp từ node_modules của repo NestJS (qua
//     @nestjs/platform-express, như KS2 12-bodyparser-offline.cjs);
//   - express.json() rồi express.urlencoded({ extended: true }): đúng hai
//     parser mà NestExpressApplication đăng ký (express-adapter.js:188-200)
//     khi main.ts không bật rawBody (backend/src/main.ts:25 không truyền
//     rawBody, không useBodyParser) ⇒ body-parser 2.2.2, raw-body 3.0.2,
//     iconv-lite 0.7.2, type-is 2.0.1, content-type 1.0.5, JSON.parse của V8;
//   - lỗi phân lớp như routes-resolver.mapExternalException của @nestjs/core
//     11.1.19: SyntaxError hay URIError ⇒ 400 với msg = err.message; lỗi khác
//     ⇒ 500 "Internal server error" (KS2 CS-C4).
// Request đi qua socket TCP thật tới app trên 127.0.0.1 (cổng ngẫu nhiên):
// probe tự viết từng byte (dòng đầu, header, thân), nên khoá được cả "không
// Content-Length" lẫn "Content-Length: 0", chunked, header lặp, byte ≥ 0x80.
//
// Ba loại vector (trường `loai`):
//   http   — `vao` là request thô; `nest` = {lop: "ok", giaTri} (req.body sau
//            hai parser), {lop: "400", msg} hoặc {lop: "500", loi: err.type}.
//            `lech` (nếu có) là mã sai khác có chủ đích của Go: ID-023 (thân
//            urlencoded: Go không parse), ID-026 (charset utf-16/32/7, br: Go
//            500), ID-020 (GET: middleware của Go không chạy). Doc của Go vẫn
//            phải khớp `nest` ở ID-020.
//   parse  — `vao` là byte UTF-8; `nest` = JSON.parse(Buffer.toString('utf8'))
//            ⇒ {lop: "ok", giaTri} hoặc {lop: "loi", msg}. Không bỏ BOM,
//            không kiểm strict: đây là Parse của Go.
//   giaima — `vao` là byte; `nest` = {chuoi: Buffer.toString('utf8')}: bộ giải
//            UTF-8 của Node (thay U+FFFD theo "maximal subpart" của WHATWG).
// `vao` là danh sách [base64, số lần lặp]: byte thật là phép nối các đoạn đã
// lặp (thân 100 kB, lồng 50 000 tầng mà file vẫn nhỏ).
//
// Giá trị JS ghi có thẻ (`giaTri`): undefined ⇒ {"undefined":true}; null,
// true, false giữ nguyên; số ⇒ {"so": String(v)} ("-0", "Infinity",
// "-Infinity" như Number.prototype.toString, riêng -0 ghi "-0"); chuỗi ⇒ chuỗi
// JSON khi well-formed, {"wtf8": base64} khi có surrogate lẻ, {"dai": số đơn
// vị UTF-16, "sha256": hex của WTF-8} khi dài hơn 256 đơn vị; mảng ⇒ mảng;
// object ⇒ {"object": [[key, giá trị]…]} theo Object.keys; chuỗi ≥ 8 mảng một
// phần tử lồng nhau ⇒ {"lapMang": k, "trong": …}, chuỗi ≥ 8 object một key
// lồng nhau cùng key ⇒ {"lapObject": k, "key": …, "trong": …}. msg của lỗi
// cũng ghi theo luật chuỗi trên (thông điệp V8 có thể chứa surrogate lẻ).
//
// Dòng đầu của file là {"_dau": {...}} (hợp đồng 2a §0). Tất định: danh sách
// ca cố định cộng bộ sinh ngẫu nhiên LCG hạt cố định; file không ghi đường dẫn
// máy hay thời gian.
//
// Chạy (từ gốc repo Go; Node v24.15.0 và node_modules của repo NestJS):
//   node scripts/probe/p-jsbody.mjs          # chỉ in thống kê + sha256
//   node scripts/probe/p-jsbody.mjs --ghi    # in + ghi testdata/v8-json.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import zlib from 'node:zlib';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const SCRIPT = 'scripts/probe/p-jsbody.mjs';
const RA = path.join(REPO_GO, 'internal', 'platform', 'jsbody', 'testdata', 'v8-json.jsonl');
const GHI = process.argv.includes('--ghi');

// ── Nạp express của Nest và kiểm phiên bản ──
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
const reqPE = createRequire(fs.realpathSync(reqNest.resolve('@nestjs/platform-express/package.json')));
const reqEx = createRequire(fs.realpathSync(reqPE.resolve('express/package.json')));
const reqBP = createRequire(fs.realpathSync(reqEx.resolve('body-parser/package.json')));
const express = reqPE('express');
const phienBan = {
  node: process.version,
  express: reqEx('./package.json').version,
  'body-parser': reqBP('./package.json').version,
  'raw-body': reqBP('raw-body/package.json').version,
  'iconv-lite': reqBP('iconv-lite/package.json').version,
  'type-is': reqBP('type-is/package.json').version,
  'content-type': reqBP('content-type/package.json').version,
};
const MUON = {
  node: 'v24.15.0', express: '5.2.1', 'body-parser': '2.2.2', 'raw-body': '3.0.2',
  'iconv-lite': '0.7.2', 'type-is': '2.0.1', 'content-type': '1.0.5',
};
for (const [k, v] of Object.entries(MUON)) {
  if (phienBan[k] !== v) {
    console.error(`sai phiên bản ${k}: ${phienBan[k]} (muốn ${v})`);
    process.exit(1);
  }
}

// ── Ghi giá trị JS có thẻ ──
function wtf8(s) {
  const out = [];
  for (let i = 0; i < s.length; i++) {
    let c = s.charCodeAt(i);
    if (c >= 0xd800 && c <= 0xdbff && i + 1 < s.length) {
      const d = s.charCodeAt(i + 1);
      if (d >= 0xdc00 && d <= 0xdfff) {
        c = 0x10000 + ((c - 0xd800) << 10) + (d - 0xdc00);
        i++;
      }
    }
    if (c < 0x80) out.push(c);
    else if (c < 0x800) out.push(0xc0 | (c >> 6), 0x80 | (c & 0x3f));
    else if (c < 0x10000) out.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 0x3f), 0x80 | (c & 0x3f));
    else out.push(0xf0 | (c >> 18), 0x80 | ((c >> 12) & 0x3f), 0x80 | ((c >> 6) & 0x3f), 0x80 | (c & 0x3f));
  }
  return Buffer.from(out);
}

function theChuoi(s) {
  if (s.length > 256) return { dai: s.length, sha256: crypto.createHash('sha256').update(wtf8(s)).digest('hex') };
  if (s.isWellFormed()) return s;
  return { wtf8: wtf8(s).toString('base64') };
}

function the(v) {
  if (v === undefined) return { undefined: true };
  if (v === null || typeof v === 'boolean') return v;
  if (typeof v === 'number') return { so: Object.is(v, -0) ? '-0' : String(v) };
  if (typeof v === 'string') return theChuoi(v);
  if (Array.isArray(v)) {
    let k = 0;
    let x = v;
    while (Array.isArray(x) && x.length === 1 && Array.isArray(x[0])) {
      x = x[0];
      k++;
    }
    if (k >= 8) return { lapMang: k, trong: the(x) };
    return v.map(the);
  }
  if (typeof v === 'object') {
    const keys = Object.keys(v);
    if (keys.length === 1) {
      const key = keys[0];
      let k = 0;
      let x = v;
      while (x !== null && typeof x === 'object' && !Array.isArray(x) &&
        Object.keys(x).length === 1 && Object.keys(x)[0] === key &&
        x[key] !== null && typeof x[key] === 'object' && !Array.isArray(x[key])) {
        x = x[key];
        k++;
      }
      if (k >= 8) return { lapObject: k, key: theChuoi(key), trong: the(x) };
    }
    return { object: keys.map((key) => [theChuoi(key), the(v[key])]) };
  }
  throw new Error('kiểu lạ: ' + typeof v);
}

// ── App Express như Nest ──
const app = express();
app.use(express.json());
app.use(express.urlencoded({ extended: true }));
app.use((req, res) => {
  res.json({ lop: 'ok', giaTri: the(req.body) });
});
app.use((err, req, res, _next) => {
  if (err instanceof SyntaxError || err instanceof URIError) {
    res.json({ lop: '400', msg: theChuoi(err.message) });
    return;
  }
  res.json({ lop: '500', loi: String(err.type ?? err.code ?? err.name) });
});

// ── Gửi request thô ──
function gui(port, raw) {
  return new Promise((ok) => {
    const s = net.connect(port, '127.0.0.1');
    const phan = [];
    s.on('data', (c) => phan.push(c));
    s.on('error', () => {}); // EPIPE/ECONNRESET khi server đóng trước khi đọc hết thân
    s.on('close', () => ok(Buffer.concat(phan)));
    s.write(raw);
  });
}

function docResponse(buf) {
  const s = buf.toString('latin1');
  const i = s.indexOf('\r\n\r\n');
  const dong = s.slice(0, s.indexOf('\r\n'));
  if (!dong.startsWith('HTTP/1.1 200 ')) throw new Error('response lạ: ' + dong);
  return JSON.parse(buf.subarray(i + 4).toString('utf8'));
}

// ── Dựng đầu vào ──
const B = (x) => (Buffer.isBuffer(x) ? x : Buffer.from(x, 'latin1'));
const U = (s) => Buffer.from(s, 'utf8');
const vaoTu = (doan) => doan.map(([b, lan]) => [B(b).toString('base64'), lan]);
const noi = (doan) => Buffer.concat(doan.flatMap(([b, lan]) => Array(lan).fill(B(b))));
const doDai = (doan) => doan.reduce((n, [b, lan]) => n + B(b).length * lan, 0);

// yeuCau: request thô dạng đoạn. than: Buffer | [[Buffer, lan]…] | null.
// cl: 'tu' (Content-Length đúng độ dài), 'khong' (không gửi), 'chunked'.
function yeuCau({ method = 'POST', duong = '/api/v1/x', headers = [['Content-Type', 'application/json']], than = null, cl = 'tu' }) {
  const doan = than === null ? [] : Buffer.isBuffer(than) ? [[than, 1]] : than;
  let dau = `${method} ${duong} HTTP/1.1\r\nHost: 127.0.0.1\r\n`;
  for (const [k, v] of headers) dau += `${k}: ${v}\r\n`;
  if (cl === 'tu') dau += `Content-Length: ${doDai(doan)}\r\n`;
  if (cl === 'chunked') dau += 'Transfer-Encoding: chunked\r\n';
  dau += 'Connection: close\r\n\r\n';
  if (cl === 'chunked') {
    const n = doDai(doan);
    const ra = [[dau, 1]];
    if (n > 0) ra.push([`${n.toString(16)}\r\n`, 1], ...doan, ['\r\n', 1]);
    ra.push(['0\r\n\r\n', 1]);
    return ra;
  }
  return [[dau, 1], ...doan];
}

const CT = (v) => [['Content-Type', v]];
const JSONCT = CT('application/json');
const CA = []; // {loai, ten, doan, lech?}
const ten = new Set();
function them(loai, t, doan, lech) {
  if (ten.has(t)) throw new Error('trùng tên ' + t);
  ten.add(t);
  CA.push({ loai, ten: t, doan, lech });
}
const http = (t, opt, lech) => them('http', t, yeuCau(opt), lech);
const json = (t, s, opt = {}) => http(t, { than: U(s), ...opt });
const parse = (t, b) => them('parse', t, Buffer.isBuffer(b) || typeof b === 'string' ? [[Buffer.isBuffer(b) ? b : U(b), 1]] : b);
const giaima = (t, b) => them('giaima', t, [[b, 1]]);

// Escape \uXXXX của JSON dựng bằng ghép chuỗi: file nguồn không chứa chuỗi
// "gạch chéo ngược + u + 4 hex" (hợp đồng 2a §0).
const uEsc = (hex) => '\\' + 'u' + hex;
const NBSP = '\xa0';
const BOM = String.fromCharCode(0xfeff);
const EMOJI = String.fromCodePoint(0x1f600);
const NHAC = String.fromCodePoint(0x1d11e);
const LS = String.fromCharCode(0x2028);
const HAN = String.fromCharCode(0x4e2d);

// ── A. 38 ca của KS2 12-bodyparser-offline.cjs (thân JSON qua HTTP) ──
const ks12 = [
  '{', '{bad}', '{"a":', '{"a":1,}', '[1,]', '{"a" 1}', '{"a":"x', '{"a":"\x01"}', '{"a":"\\x"}', '{"a":"\\u12"}',
  '{"a":-}', '{"a":1e}', '{"a":1.}', '{"a":01}', "{'a':1}", '{"a":tru}', '{"a":1} x', '{"a":1}\n\n x', 'null',
  '"abc"', '123', 'true', '  nul', 'undefined', '{"email":"a@b.co","password":"Matkhau9x",}', '{"tiếng":1,}', '',
  '   ', '[]', '{"__proto__":{"x":1}}', '{"a":1,"a":2}',
];
ks12.forEach((s, i) => json(`ks12-${String(i).padStart(2, '0')}`, s));
http('ks12-charset-utf16', { headers: CT('application/json; charset=utf-16'), than: U('{}') }, 'ID-026');
http('ks12-charset-koi8r', { headers: CT('application/json; charset=koi8-r'), than: U('{}') });
http('ks12-charset-UTF8-hoa', { headers: CT('application/json; charset=UTF-8'), than: U('{}') });
http('ks12-charset-utf7', { headers: CT('application/json; charset=utf-7'), than: U('+AHsAfQ-') }, 'ID-026');
http('ks12-urlencoded-mang', { headers: CT('application/x-www-form-urlencoded'), than: U('a=1&a=2&b[c]=3&d[]=4') }, 'ID-023');
http('ks12-urlencoded-proto', { headers: CT('application/x-www-form-urlencoded'), than: U('__proto__[x]=1&email=a') }, 'ID-023');
http('ks12-urlencoded-pct-hong', { headers: CT('application/x-www-form-urlencoded'), than: U('a=%ZZ&b=%E0%A4%A') }, 'ID-023');
const GZ = (s) => zlib.gzipSync(Buffer.isBuffer(s) ? s : U(s));
const DF = (s) => zlib.deflateSync(Buffer.isBuffer(s) ? s : U(s));
const CE = (v, ct = 'application/json') => [['Content-Type', ct], ['Content-Encoding', v]];
http('ks12-gzip-hop-le', { headers: CE('gzip'), than: GZ('{"a":1}') });
http('ks12-gzip-rac', { headers: CE('gzip'), than: U('rac') });
http('ks12-ce-compress', { headers: CE('compress'), than: U('{}') });
http('ks12-br-hop-le', { headers: CE('br'), than: zlib.brotliCompressSync(U('{"a":1}')) }, 'ID-026');
const thanDai = (n) => [[U('{"a":"'), 1], [U('x'), n - 8], [U('"}'), 1]];
http('ks12-than-102400', { than: thanDai(102400) });
http('ks12-than-102401', { than: thanDai(102401) });
http('ks12-gzip-giai-ra-qua-100kB', { headers: CE('gzip'), than: GZ('{"a":"' + 'x'.repeat(200000) + '"}') });

// ── B. 15 ca của KS2 17-v8-json-thong-diep.cjs (JSON.parse thẳng và qua HTTP) ──
const ks17 = [
  '{"email":"user@x.com","password":"abc" x}',
  '{"email":"user@x.com","password":"abcdefghijk"],"zzzzzzzzzzzzzzz":1}',
  '[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,]',
  '{"a":"' + EMOJI + '",}', '{"a":1}}', '{"a":1]', '[1}', '{"a":nul}', '{"a":NaN}', '{"a":Infinity}', '{"a":1e400}',
  '{"a":-0}', '{"a":"' + uEsc('d800') + '"}', NBSP + '{}', '{"a":' + NBSP + ' 1}',
];
ks17.forEach((s, i) => {
  parse(`ks17-${String(i).padStart(2, '0')}`, s);
  json(`ks17-http-${String(i).padStart(2, '0')}`, s);
});

// ── C. Thông điệp V8: mỗi template ở đầu, giữa, cuối nguồn dài ──
// Mỗi mẫu đặt chỗ hỏng sau tiền tố p và trước hậu tố s (p, s là phần tử
// mảng hợp lệ): đầu nguồn, giữa nguồn dài, cuối nguồn dài.
const DEM = '"' + 'k'.repeat(30) + '"';
const mau = {
  'prop-hoac-ngoac': (p, s) => `[${p}{x}${s}]`,
  'nhay-kep': (p, s) => `[${p}{"a":1,x}${s}]`,
  'dau-hai-cham': (p, s) => `[${p}{"a" 1}${s}]`,
  'phay-hoac-ngoac-nhon': (p, s) => `[${p}{"a":1 x}${s}]`,
  'phay-hoac-ngoac-vuong': (p, s) => `[${p}[1 x]${s}]`,
  'sau-json': (p, s) => `[${p}1${s}]x`,
  'chuoi-chua-dong': (p) => `[${p}"abc`,
  'ky-tu-dieu-khien': (p, s) => `[${p}"a\x02"${s}]`,
  'escape-sai': (p, s) => `[${p}"\\q"${s}]`,
  'escape-unicode-sai': (p, s) => `[${p}"\\u00G0"${s}]`,
  'thieu-so-sau-tru': (p, s) => `[${p}-x${s}]`,
  'mu-thieu-so': (p, s) => `[${p}1e+${s}]`,
  'phan-le-chua-xong': (p, s) => `[${p}1.${s}]`,
  'so-0-dau': (p, s) => `[${p}00${s}]`,
  'token-la': (p, s) => `[${p}@${s}]`,
  'chuoi-sau-literal': (p, s) => `[${p}tr"${s}]`,
  'so-sau-literal': (p, s) => `[${p}nu1${s}]`,
  'het-input': (p) => `[${p}`,
};
for (const [k, f] of Object.entries(mau)) {
  for (const [vt, p, s] of [['dau', '', ''], ['giua', DEM + ',', ',' + DEM], ['cuoi', DEM + ',' + DEM + ',', '']]) {
    const src = f(p, s);
    parse(`mau-${k}-${vt}`, src);
    json(`mau-http-${k}-${vt}`, src);
  }
}
// Đuôi hay giữa có khoảng trắng và literal khi hết input.
for (const [t, s] of [
  ['lit-tru-cut', '[tru'], ['lit-fals-cut', '[fals'], ['lit-n-cut', '[n'], ['lit-t-cut-top', 't'], ['lit-truex', '[truex]'],
  ['lit-nulL', '[nulL]'], ['lit-trUe', '[trUe]'], ['lit-true-nbsp', '[t' + NBSP + 'ue]'], ['lit-true-emoji', '[t' + EMOJI + ']'],
  ['lit-falsee', 'falsee'], ['lit-null-space', '[nul l]'], ['escape-cuoi', '["\\'], ['escape-u-cut', '["\\u12'],
  ['escape-u-cut0', '["\\u'], ['escape-latin1', '["\\' + '\xe9' + '"]'], ['escape-emoji', '["\\' + EMOJI + '"]'],
  ['escape-han', '["\\' + HAN + '"]'], ['escape-nhay-don', '["\\\'"]'], ['escape-hop-le', '["\\"\\\\\\/\\b\\f\\n\\r\\t"]'],
  ['escape-dieu-khien', '["\\' + '\x01' + '"]'], ['chuoi-tab-tho', '["a\tb"]'], ['chuoi-xuong-dong-tho', '["a\nb"]'],
  ['chuoi-nul-tho', '["a\x00b"]'], ['chuoi-1f-tho', '["\x1f"]'], ['chuoi-del-tho', '["\x7f"]'],
  ['chuoi-ls-tho', '["' + LS + '"]'], ['key-khong-nhay', '{a:1}'], ['key-so', '{1:1}'], ['ngoac-thua', '[1]]'],
  ['phay-dau', '[,1]'], ['hai-cham-dau', '[:]'], ['phay-doi', '[1,,2]'], ['obj-phay-dau', '{,}'],
  ['obj-thieu-gia-tri', '{"a":}'], ['obj-thieu-gia-tri-het', '{"a" :'], ['obj-het-sau-key', '{"a"'],
  ['obj-het-sau-phay', '{"a":1,'], ['mang-het-sau-phay', '[1,'], ['mang-het', '[1'], ['obj-het', '{"a":1'],
  ['top-rong', ''], ['top-trang', ' \t\r\n'], ['top-nbsp', NBSP], ['top-bom', BOM + '{}'], ['top-ls', LS + '[]'],
  ['top-so-roi-rac', '1 2'], ['top-chuoi-roi-rac', '"a" "b"'], ['top-NaN', 'NaN'], ['top-Infinity', 'Infinity'],
  ['top-undefined', 'undefined'], ['top-object-object', '[object Object]'], ['top-object-object-x', '[object Objecx]'],
  ['top-tru-Infinity', '-Infinity'], ['top-tru', '-'], ['top-tru-cach', '- 1'], ['top-cong', '+1'], ['top-cham', '.5'],
  ['top-0x', '0x10'], ['top-00', '00'], ['top-tru-00', '-00'], ['top-tru-0x', '-0x'], ['top-1e', '1e'], ['top-1E5', '1E5'],
  ['top-1e-tru', '1e-'], ['top-1-cham-e', '1.e5'], ['top-null', 'null'], ['top-true', 'true'], ['top-chuoi', '"abc"'],
  ['top-0-cong', '[0+1]'], ['top-tru-0-cong', '[-0+1]'], ['top-so-lien-chu', '[12a]'], ['top-so-dai-lien-chu', '[1234567890a]'],
]) {
  parse(`le-${t}`, s);
}
// Nhiều dòng: \n, \r\n, \r, dòng trống.
for (const [t, s] of [
  ['n', '{\n"a":1,\n}'], ['rn', '{\r\n"a":1,\r\n}'], ['r', '{\r"a":1,\r}'], ['nn', '[\n\n\n1 x]'], ['rnrn', '[\r\n\r\n1 x]'],
  ['nr', '[\n\r1 x]'], ['rrn', '[\r\r\n1 x]'], ['tab', '[\t\t1 x]'], ['cuoi-dong', '[1,\n]'], ['dau-dong', '[1,\r\n x]'],
  ['ngu-canh-nhieu-dong', '[1,\n2,\n3,\n4,\n5,\n6,\n7,\n8,\n9,\n10,\n@]'],
]) {
  parse(`dong-${t}`, s);
  json(`dong-http-${t}`, s);
}
// Vị trí theo UTF-16: emoji, ký tự BMP, ký tự 2 byte trước chỗ lỗi; ngữ cảnh cắt đôi cặp surrogate.
for (const [t, s] of [
  ['emoji-truoc', '{"' + EMOJI + '":1,}'], ['emoji-3-truoc', '["' + EMOJI.repeat(3) + '" x]'], ['nhac-truoc', '["' + NHAC + '",]'],
  ['han-truoc', '["' + HAN.repeat(5) + '" x]'], ['latin-truoc', '["ééé" x]'], ['emoji-la-token', '{"a":' + EMOJI + '}'],
  ['han-la-token', '[' + HAN + ']'], ['nbsp-la-token', '[' + NBSP + ']'], ['bom-giua', '[1,' + BOM + '2]'],
  ['emoji-ngu-canh-dau', '[' + EMOJI.repeat(12) + ']'], ['emoji-ngu-canh-giua', '["' + 'a'.repeat(8) + '",' + EMOJI.repeat(6) + '@' + EMOJI.repeat(8) + ']'],
  ['emoji-ngu-canh-cuoi', '["' + 'a'.repeat(20) + '",' + EMOJI.repeat(6) + '@]'],
  ['cat-doi-cap-trai', '["' + 'a'.repeat(15) + '"' + EMOJI + 'x' + 'b'.repeat(20) + ']'],
  ['cat-doi-cap-phai', '["' + 'a'.repeat(20) + '",@' + 'b'.repeat(8) + EMOJI + 'c'.repeat(15) + ']'],
  ['emoji-dong-cot', '[\n"' + EMOJI + '" x]'],
]) {
  parse(`u16-${t}`, s);
  json(`u16-http-${t}`, s);
}
// Ngưỡng cắt ngữ cảnh: độ dài nguồn 19…23, vị trí lỗi quanh 9/10/11 và quanh L-11/L-10/L-9.
// Nguồn dài đúng L: "[" + số + "," + "@" + đệm + "]", '@' ở vị trí p là chỗ
// chờ giá trị ⇒ thông điệp "Unexpected token" có ngữ cảnh.
for (let L = 19; L <= 23; L++) {
  const cacP = [...new Set([1, 2, 8, 9, 10, 11, 12, L - 12, L - 11, L - 10, L - 9, L - 8, L - 2])].sort((a, b) => a - b);
  for (const p of cacP) {
    if (p < 1 || p > L - 2) continue;
    let truoc = '';
    if (p === 2) truoc = ' ';
    else if (p > 2) truoc = '1'.repeat(p - 2) + ',';
    const src = '[' + truoc + '@' + '2'.repeat(L - p - 2) + ']';
    if (src.length !== L) throw new Error('độ dài sai ' + src);
    parse(`ngu-canh-L${L}-p${p}`, src);
  }
}
// Strict của body-parser: ký tự đầu không phải { hay [.
for (const [t, s] of [
  ['n', 'null'], ['t', 'true'], ['f', 'false'], ['nhay', '"abc"'], ['so', '123'], ['tru', '-1'], ['dong-ngoac', ']'],
  ['dong-nhon', '}'], ['phay', ','], ['hai-cham', ':'], ['thang', '#'], ['thang-nhieu', '#a#b#'], ['x', 'x'],
  ['nbsp', NBSP + '{}'], ['emoji', EMOJI + '{}'], ['emoji-mot', EMOJI], ['ls', LS + '{}'], ['bom-hai', BOM + BOM + '{}'],
  ['trang-truoc-null', ' \t\r\nnull'], ['dai-21', 'n' + 'x'.repeat(20)], ['dai-40', '  ' + 'n'.repeat(38)],
  ['dai-40-giua', ' '.repeat(15) + 'nul' + 'l'.repeat(22)], ['dai-emoji', EMOJI.repeat(15)], ['dai-trang-emoji', ' '.repeat(12) + EMOJI.repeat(10)],
  ['trang-roi-thang', '   ###'], ['undefined-trong', ' undefined'], ['chu-undefined', 'xundefined'], ['NaN', 'NaN'],
]) {
  json(`strict-${t}`, s);
}
// BOM, thân rỗng, chỉ khoảng trắng; Content-Length 0, không thân, chunked rỗng.
const BOMB = Buffer.from([0xef, 0xbb, 0xbf]);
http('bom-mot', { than: Buffer.concat([BOMB, U('{"a":1}')]) });
http('bom-hai', { than: Buffer.concat([BOMB, BOMB, U('{"a":1}')]) });
http('bom-chi-bom', { than: BOMB });
http('bom-trang', { than: Buffer.concat([BOMB, U('  ')]) });
http('bom-cat-doi', { than: Buffer.from([0xef, 0xbb, 0x7b, 0x7d]) });
http('rong-cl-0', { than: Buffer.alloc(0) });
http('rong-khong-than', { cl: 'khong' });
http('rong-khong-than-khong-ct', { headers: [], cl: 'khong' });
http('rong-chunked', { than: Buffer.alloc(0), cl: 'chunked' });
http('chunked-json', { than: U('{"a":[1,2]}'), cl: 'chunked' });
http('chunked-hong', { than: U('{"a":'), cl: 'chunked' });
http('trang-n', { than: U('\n') });
http('trang-tab', { than: U('\t \r\n') });
http('cl-0-urlencoded', { headers: CT('application/x-www-form-urlencoded'), than: Buffer.alloc(0) }, 'ID-023');

// ── D. Content-Type ──
for (const [t, ct, lech] of [
  ['hoa', 'APPLICATION/JSON'], ['tron', 'Application/Json'], ['charset-utf8', 'application/json; charset=utf-8'],
  ['charset-nhay', 'application/json; charset="utf-8"'], ['charset-nhay-escape', 'application/json; charset="utf\\-8"'],
  ['charset-rong-nhay', 'application/json; charset=""'], ['khong-cach', 'application/json;charset=utf-8'],
  ['nhieu-cach', 'application/json ;  charset = utf-8  '], ['tham-so-khac', 'application/json; foo=bar'],
  ['tham-so-lap', 'application/json; charset=latin1; charset=utf-8'], ['tham-so-lap-nguoc', 'application/json; charset=utf-8; charset=latin1'],
  ['cham-phay-cuoi', 'application/json;'], ['cham-phay-cach-cuoi', 'application/json; charset=utf-8;'],
  ['tham-so-thieu-bang', 'application/json; charset'], ['tham-so-rong', 'application/json; charset='],
  ['tham-so-nhay-hong', 'application/json; charset="utf-8'], ['nbsp-truoc', NBSP + 'application/json'],
  ['nbsp-sau', 'application/json' + NBSP], ['tab-giua', 'application/json\t; charset=utf-8'],
  ['latin1-tham-so', 'application/json; x="é"'], ['type-sai', 'application/json/x'], ['type-cach-giua', 'application /json'],
  ['jsonx', 'application/jsonx'], ['vnd-json', 'application/vnd.api+json'], ['text-json', 'text/json'],
  ['text-plain', 'text/plain'], ['multipart', 'multipart/form-data; boundary=x'], ['rong', ''], ['sao', '*/*'],
  ['urlencoded-hoa', 'Application/X-WWW-Form-Urlencoded', 'ID-023'],
]) {
  http(`ct-${t}`, { headers: CT(ct), than: U('{"a":1}') }, lech);
}
http('ct-vang', { headers: [], than: U('{"a":1}') });
http('ct-hai-dong', { headers: [['Content-Type', 'text/plain'], ['Content-Type', 'application/json']], than: U('{"a":1}') });
http('ct-hai-dong-json-truoc', { headers: [['Content-Type', 'application/json'], ['Content-Type', 'text/plain']], than: U('{"a":1}') });
http('ct-vang-than-hong', { headers: [], than: U('{') });
http('ct-text-than-hong', { headers: CT('text/plain'), than: U('{') });

// ── E. charset ──
for (const [t, cs, lech] of [
  ['utf8-khong-gach', 'utf8'], ['utf-8-nam', 'utf-8:2000'], ['utf-8-nam-5', 'utf-8:20000'], ['utf--8', 'utf--8'],
  ['utf-8-gach-cuoi', 'utf-8-'], ['utf-gach-duoi-8', 'utf-_8'], ['utf-8-latin1', 'utf-8' + '\xe0'], ['utf-xyz', 'utf-xyz'],
  ['latin1', 'latin1'], ['iso-8859-1', 'iso-8859-1'], ['ascii', 'us-ascii'], ['utf-16le', 'utf-16le', 'ID-026'],
  ['utf-16be', 'utf-16be', 'ID-026'], ['utf-32', 'utf-32', 'ID-026'], ['utf-32le', 'utf-32le', 'ID-026'],
  ['utf-7-imap', 'utf-7-imap', 'ID-026'], ['UTF-16-hoa', 'UTF-16', 'ID-026'], ['utf-cesu8', 'utf-cesu8'], ['utf-', 'utf-'],
  ['utf-8-hoa-tron', 'Utf-8'],
]) {
  http(`cs-${t}`, { headers: CT(`application/json; charset=${cs.includes(':') || /[^\x21-\x7e]/.test(cs) ? '"' + cs + '"' : cs}`), than: U('{"a":1}') }, lech);
}
http('cs-utf16-than-utf16', { headers: CT('application/json; charset=utf-16le'), than: Buffer.from('{"a":1}', 'utf16le') }, 'ID-026');
http('cs-latin1-than-hong', { headers: CT('application/json; charset=latin1'), than: U('{') });
http('cs-utf-xyz-than-rong', { headers: CT('application/json; charset=utf-xyz'), than: Buffer.alloc(0) });
http('cs-latin1-khong-than', { headers: CT('application/json; charset=latin1'), cl: 'khong' });

// ── F. Content-Encoding ──
const gz = GZ('{"a":1}');
const df = DF('{"a":1}');
const sua = (b, i, f) => { const x = Buffer.from(b); x[i < 0 ? x.length + i : i] = f(x[i < 0 ? x.length + i : i]); return x; };
for (const [t, ce, than, lech] of [
  ['identity', 'identity', U('{"a":1}')], ['IDENTITY', 'IDENTITY', U('{"a":1}')], ['rong', '', U('{"a":1}')],
  ['GZIP', 'GZIP', gz], ['x-gzip', 'x-gzip', gz], ['gzip-identity', 'gzip, identity', gz], ['deflate', 'deflate', df],
  ['Deflate', 'Deflate', df], ['br-hong', 'br', U('rac'), 'ID-026'], ['br-rong', 'br', Buffer.alloc(0), 'ID-026'],
  ['gzip-hai-member', 'gzip', Buffer.concat([GZ('{"a":'), GZ('[1,2]}')])], ['gzip-duoi-0', 'gzip', Buffer.concat([gz, Buffer.from([0, 0, 0])])],
  ['gzip-duoi-0-rac', 'gzip', Buffer.concat([gz, Buffer.from([0, 0x41, 0x42])])], ['gzip-duoi-rac', 'gzip', Buffer.concat([gz, U('rac')])],
  ['gzip-duoi-1f', 'gzip', Buffer.concat([gz, Buffer.from([0x1f])])], ['gzip-duoi-1f8b', 'gzip', Buffer.concat([gz, Buffer.from([0x1f, 0x8b])])],
  ['gzip-cut-trailer', 'gzip', gz.subarray(0, gz.length - 4)], ['gzip-cut-8', 'gzip', gz.subarray(0, gz.length - 8)],
  ['gzip-cut-header', 'gzip', gz.subarray(0, 5)], ['gzip-rong', 'gzip', Buffer.alloc(0)], ['gzip-crc-sai', 'gzip', sua(gz, -8, (x) => x ^ 1)],
  ['gzip-isize-sai', 'gzip', sua(gz, -1, (x) => x ^ 1)], ['gzip-co-du-tru', 'gzip', sua(gz, 3, (x) => x | 0x20)],
  ['gzip-co-du-tru-80', 'gzip', sua(gz, 3, (x) => x | 0x80)], ['gzip-method-sai', 'gzip', sua(gz, 2, () => 7)],
  ['gzip-magic-sai', 'gzip', sua(gz, 1, () => 0x8c)], ['gzip-du-lieu-hong', 'gzip', sua(gz, 12, (x) => x ^ 0xff)],
  ['gzip-thua-header-0', 'gzip', Buffer.concat([gz, Buffer.from([0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 3])])],
  ['deflate-raw', 'deflate', zlib.deflateRawSync(U('{"a":1}'))], ['deflate-duoi-rac', 'deflate', Buffer.concat([df, U('rac')])],
  ['deflate-hai', 'deflate', Buffer.concat([df, DF('[1]')])], ['deflate-adler-sai', 'deflate', sua(df, -1, (x) => x ^ 1)],
  ['deflate-cut', 'deflate', df.subarray(0, df.length - 2)], ['deflate-rong', 'deflate', Buffer.alloc(0)],
  ['deflate-la-gzip', 'deflate', gz], ['gzip-la-deflate', 'gzip', df], ['deflate-header-31', 'deflate', sua(df, 1, (x) => x ^ 1)],
  ['deflate-cinfo-8', 'deflate', Buffer.from([0x88, 0x1d, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01])],
  ['deflate-fdict', 'deflate', Buffer.from([0x78, 0xbb, 0x00, 0x00, 0x00, 0x01, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01])],
  ['gzip-than-hong', 'gzip', GZ('{"a":')], ['gzip-bom', 'gzip', GZ(Buffer.concat([BOMB, U('[1]')]))],
  ['gzip-utf8-hong', 'gzip', GZ(Buffer.from([0x5b, 0x22, 0xff, 0x22, 0x5d]))], ['gzip-than-rong', 'gzip', GZ('')],
  ['deflate-than-rong', 'deflate', DF('')], ['compress', 'compress', U('{}')], ['lan-dau-cach', ' gzip', gz],
]) {
  http(`ce-${t}`, { headers: CE(ce), than }, lech);
}
http('ce-hai-dong', { headers: [['Content-Type', 'application/json'], ['Content-Encoding', 'gzip'], ['Content-Encoding', 'identity']], than: gz });
http('ce-hai-dong-rong', { headers: [['Content-Type', 'application/json'], ['Content-Encoding', ''], ['Content-Encoding', '']], than: U('{}') });
http('ce-gzip-khong-than', { headers: CE('gzip'), cl: 'khong' });
http('ce-gzip-cl-0', { headers: CE('gzip'), than: Buffer.alloc(0) });
http('ce-gzip-chunked', { headers: CE('gzip'), than: gz, cl: 'chunked' });
http('ce-gzip-text-plain', { headers: CE('gzip', 'text/plain'), than: U('rac') });
http('ce-la-text-plain', { headers: CE('compress', 'text/plain'), than: U('{}') });
http('ce-gzip-charset-latin1', { headers: CE('gzip', 'application/json; charset=latin1'), than: gz });
http('ce-gzip-urlencoded', { headers: CE('gzip', 'application/x-www-form-urlencoded'), than: GZ('a=1') }, 'ID-023');
// Header gzip đủ cờ: FEXTRA, FNAME dài, FCOMMENT, FHCRC đúng và sai.
function gzipCoCo({ extra = null, ten: tenFile = null, ghiChu = null, hcrc = null, du = U('{"a":1}') }) {
  const raw = zlib.deflateRawSync(du);
  let flg = 0;
  const phan = [];
  if (extra) { flg |= 4; const l = Buffer.alloc(2); l.writeUInt16LE(extra.length); phan.push(l, extra); }
  if (tenFile) { flg |= 8; phan.push(tenFile, Buffer.from([0])); }
  if (ghiChu) { flg |= 16; phan.push(ghiChu, Buffer.from([0])); }
  const dau = Buffer.concat([Buffer.from([0x1f, 0x8b, 8, flg | (hcrc ? 2 : 0), 0, 0, 0, 0, 0, 3]), ...phan]);
  const h = [dau];
  if (hcrc) {
    const c = Buffer.alloc(2);
    c.writeUInt16LE(hcrc === 'dung' ? zlib.crc32(dau) & 0xffff : (zlib.crc32(dau) ^ 1) & 0xffff);
    h.push(c);
  }
  const duoi = Buffer.alloc(8);
  duoi.writeUInt32LE(zlib.crc32(du), 0);
  duoi.writeUInt32LE(du.length, 4);
  return Buffer.concat([...h, raw, duoi]);
}
http('ce-gzip-fextra', { headers: CE('gzip'), than: gzipCoCo({ extra: U('ab\x00cd') }) });
http('ce-gzip-fname', { headers: CE('gzip'), than: gzipCoCo({ ten: U('a.json') }) });
http('ce-gzip-fname-600', { headers: CE('gzip'), than: gzipCoCo({ ten: U('n'.repeat(600)) }) });
http('ce-gzip-fcomment', { headers: CE('gzip'), than: gzipCoCo({ ghiChu: U('ghi chu') }) });
http('ce-gzip-hcrc-dung', { headers: CE('gzip'), than: gzipCoCo({ ten: U('a'), hcrc: 'dung' }) });
http('ce-gzip-hcrc-sai', { headers: CE('gzip'), than: gzipCoCo({ ten: U('a'), hcrc: 'sai' }) });
{
  // FNAME 120 000 byte: thân nén > 102400 byte mà giải ra 7 byte — trần chỉ tính sau giải nén.
  const du = U('{"a":1}');
  const raw = zlib.deflateRawSync(du);
  const duoi = Buffer.alloc(8);
  duoi.writeUInt32LE(zlib.crc32(du), 0);
  duoi.writeUInt32LE(du.length, 4);
  http('ce-gzip-fname-120k', {
    headers: CE('gzip'),
    than: [[Buffer.from([0x1f, 0x8b, 8, 8, 0, 0, 0, 0, 0, 3]), 1], [U('n'), 120000], [Buffer.from([0]), 1], [raw, 1], [duoi, 1]],
  });
}

// ── G. Trần 102400 byte ──
http('tran-102399', { than: thanDai(102399) });
http('tran-chunked-102400', { than: thanDai(102400), cl: 'chunked' });
http('tran-chunked-102401', { than: thanDai(102401), cl: 'chunked' });
http('tran-102401-text-plain', { headers: CT('text/plain'), than: thanDai(102401) });
http('tran-102401-charset-latin1', { headers: CT('application/json; charset=latin1'), than: thanDai(102401) });
http('tran-102401-hong', { than: [[U('{'), 1], [U(' '), 102400]] });
http('tran-gzip-102400', { headers: CE('gzip'), than: GZ(noi(thanDai(102400))) });
http('tran-gzip-102401', { headers: CE('gzip'), than: GZ(noi(thanDai(102401))) });
http('tran-deflate-102400', { headers: CE('deflate'), than: DF(noi(thanDai(102400))) });
http('tran-deflate-102401', { headers: CE('deflate'), than: DF(noi(thanDai(102401))) });
http('tran-gzip-102401-roi-crc-sai', { headers: CE('gzip'), than: sua(GZ(noi(thanDai(102401))), -8, (x) => x ^ 1) });
http('tran-utf8-102400', { than: [[U('["'), 1], [U('é'), 51198], [U('"]'), 1]] });
http('tran-bom-102400', { than: [[BOMB, 1], [U('["'), 1], [U('x'), 102393], [U('"]'), 1]] });

// ── H. Lồng sâu, key, số ──
const sauMang = (n) => [[U('['), n], [U('1'), 1], [U(']'), n]];
const sauObj = (n) => [[U('{"a":'), n], [U('1'), 1], [U('}'), n]];
http('sau-mang-1000', { than: sauMang(1000) });
http('sau-mang-50000', { than: sauMang(50000) });
http('sau-obj-1000', { than: sauObj(1000) });
http('sau-obj-16000', { than: sauObj(16000) });
http('sau-mang-50000-hong', { than: [[U('['), 50000], [U('1'), 1], [U(']'), 49999], [U('}'), 1]] });
them('parse', 'sau-obj-50000', sauObj(50000));
them('parse', 'sau-mang-100000', sauMang(100000));
them('parse', 'sau-mang-50000-het', [[U('['), 50000]]);
for (const [t, s] of [
  ['key-trung', '{"a":1,"b":2,"a":3}'], ['key-trung-chi-so', '{"a":1,"2":2,"a":3,"2":4,"1":5}'],
  ['key-so-thu-tu', '{"b":1,"10":2,"2":3,"0":4,"01":5,"-1":6,"1.5":7,"4294967294":8,"4294967295":9,"x":10}'],
  ['key-proto', '{"__proto__":{"x":1},"constructor":2,"toString":3,"prototype":4}'],
  ['key-rong', '{"":1,"":2}'], ['key-escape', '{"' + uEsc('0061') + '":1,"a":2}'],
  ['key-surrogate-le', '{"' + uEsc('d800') + '":1}'],
  ['key-chi-so-lon', '{"9007199254740993":1,"4294967296":2,"3":3}'], ['obj-rong-trong-mang', '[{},[],{"a":[]}]'],
  ['so-bien', '[1e400,-1e400,-0,0,-0.0,1e-400,-1e-400,9007199254740993,1.7976931348623157e308,5e-324,2.5e-324,0.1,1E5,1e+5,1e-5,123456789012345678901234567890,0.30000000000000004,1e21,1e-7,100,-100]'],
  ['so-smi-bien', '[999999999,1000000000,-999999999,-1000000000,2147483647,2147483648,4294967295,1073741824]'],
  ['so-dai', '[' + '9'.repeat(400) + ']'], ['so-le-dai', '[0.' + '1'.repeat(400) + ']'], ['so-mu-dai', '[1e' + '9'.repeat(30) + ']'],
  ['so-mu-am-dai', '[1e-' + '9'.repeat(30) + ']'],
  ['chuoi-surrogate', '["' + [uEsc('d800'), uEsc('dc00'), uEsc('d83d') + uEsc('de00'), uEsc('de00') + uEsc('d83d'),
    uEsc('d83d') + 'x', 'x' + uEsc('dc00'), uEsc('D83D') + uEsc('DE00')].join('","') + '"]'],
  ['chuoi-unicode', '["é","' + HAN + '","' + EMOJI + '","' + NHAC + '","' + LS + '","' + BOM + '"]'],
  ['chuoi-escape-0000', '["' + uEsc('0000') + uEsc('001f') + uEsc('007f') + uEsc('0080') + '"]'],
  ['chuoi-escape-hoa-thuong', '["' + uEsc('00e9') + uEsc('00E9') + uEsc('ABCD') + uEsc('abcd') + '"]'],
  ['gia-tri-tron', '{"a":[true,false,null,{"b":"c"}],"d":-1.5e3}'],
]) {
  parse(`gt-${t}`, s);
  json(`gt-http-${t}`, s);
}

// ── I. UTF-8 hỏng (trong chuỗi, ngoài chuỗi, ở cuối thân) ──
const HONG = {
  'c0-80': [0xc0, 0x80], 'c1-bf': [0xc1, 0xbf], 'e0-80-80': [0xe0, 0x80, 0x80], 'e0-a0': [0xe0, 0xa0],
  'ed-a0-80': [0xed, 0xa0, 0x80], 'ed-bf-bf': [0xed, 0xbf, 0xbf], 'f0-80-80-80': [0xf0, 0x80, 0x80, 0x80],
  'f0-90': [0xf0, 0x90], 'f0-9f-98': [0xf0, 0x9f, 0x98], 'f4-90-80-80': [0xf4, 0x90, 0x80, 0x80], 'f5': [0xf5],
  'ff': [0xff], 'fe': [0xfe], '80': [0x80], 'bf-bf': [0xbf, 0xbf], 'e2-82': [0xe2, 0x82], 'e2-82-41': [0xe2, 0x82, 0x41],
  'c3': [0xc3], 'c3-c3-a9': [0xc3, 0xc3, 0xa9], 'f4-8f-bf-bf': [0xf4, 0x8f, 0xbf, 0xbf], 'ef-bb-bf': [0xef, 0xbb, 0xbf],
};
for (const [t, b] of Object.entries(HONG)) {
  const bb = Buffer.from(b);
  giaima(`u8-${t}`, bb);
  giaima(`u8-ke-${t}`, Buffer.concat([U('a'), bb, U('b')]));
  parse(`u8-chuoi-${t}`, Buffer.concat([U('["'), bb, U('"]')]));
  json(`u8-http-chuoi-${t}`, Buffer.concat([U('["'), bb, U('"]')]));
  json(`u8-http-token-${t}`, Buffer.concat([U('['), bb, U(']')]));
  json(`u8-http-cuoi-${t}`, Buffer.concat([U('["x"'), bb]));
}
json('u8-http-dau', Buffer.from([0xff, 0x7b, 0x7d]));
json('u8-http-dau-c3', Buffer.from([0xc3, 0x7b, 0x7d]));

// ── J. Method ──
for (const m of ['PUT', 'PATCH', 'DELETE']) {
  http(`method-${m}`, { method: m, than: U('{"a":1}') });
  http(`method-${m}-hong`, { method: m, than: U('{') });
}
http('method-GET', { method: 'GET', than: U('{"a":1}') }, 'ID-020');
http('method-GET-hong', { method: 'GET', than: U('{') }, 'ID-020');
http('method-GET-khong-than', { method: 'GET', cl: 'khong' }, 'ID-020');

// ── K. Ngẫu nhiên (LCG hạt cố định) ──
let hat = 20261005;
const ngauNhien = (n) => {
  hat = (hat * 1103515245 + 12345) % 2147483648;
  return hat % n;
};
const CHU = ['{', '}', '[', ']', ',', ':', '"', '\\', 'u', '0', '1', '9', '-', '+', '.', 'e', 'E', 't', 'r', 'n', 'l', 'f',
  'a', 's', ' ', '\n', '\r', '\t', 'x', '#', NBSP, EMOJI, HAN, 'é', '\x01', '\x7f', BOM, LS, 'd', '8', 'D', 'c'];
const MAU = ['{"a":1,"b":[true,false,null],"c":"x\\ny"}', '[1,-2.5e3,"' + EMOJI + '",{"k":{"l":[]}}]', '{"1":0,"a":"' + uEsc('00e9') + '"}',
  '[[["' + uEsc('d83d') + uEsc('de00') + '"]],0.5,{}]', '{"email":"a@b.co","password":"x"}', '"chuoi dai ' + 'z'.repeat(20) + '"',
  '[' + '1,'.repeat(12) + '1]'];
function bienDoi(s) {
  const a = Array.from(s);
  const lan = 1 + ngauNhien(3);
  for (let i = 0; i < lan; i++) {
    const vt = ngauNhien(a.length + 1);
    const c = CHU[ngauNhien(CHU.length)];
    switch (ngauNhien(3)) {
      case 0: a.splice(vt, 0, c); break;
      case 1: if (a.length > 0) a.splice(Math.min(vt, a.length - 1), 1); break;
      default: if (a.length > 0) a[Math.min(vt, a.length - 1)] = c;
    }
  }
  return a.join('');
}
for (let i = 0; i < 1500; i++) parse(`nn-${String(i).padStart(4, '0')}`, bienDoi(MAU[ngauNhien(MAU.length)]));
for (let i = 0; i < 300; i++) json(`nn-http-${String(i).padStart(4, '0')}`, bienDoi(MAU[ngauNhien(MAU.length)]));
const BYTE = [0x00, 0x22, 0x41, 0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc0, 0xc2, 0xdf, 0xe0, 0xe1, 0xed, 0xee, 0xef, 0xf0, 0xf1, 0xf4, 0xf5, 0xff];
for (let i = 0; i < 400; i++) {
  const n = 1 + ngauNhien(8);
  const b = [];
  for (let j = 0; j < n; j++) b.push(BYTE[ngauNhien(BYTE.length)]);
  giaima(`nn-u8-${String(i).padStart(4, '0')}`, Buffer.from(b));
}

// ── Chạy ──
const srv = app.listen(0, '127.0.0.1', async () => {
  const port = srv.address().port;
  const dong = [JSON.stringify({ _dau: { node: 'v24.15.0', script: SCRIPT, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } })];
  const dem = {};
  for (const ca of CA) {
    const vao = noi(ca.doan);
    let nest;
    if (ca.loai === 'http') {
      nest = docResponse(await gui(port, vao));
    } else if (ca.loai === 'parse') {
      try {
        nest = { lop: 'ok', giaTri: the(JSON.parse(vao.toString('utf8'))) };
      } catch (e) {
        if (!(e instanceof SyntaxError)) throw e;
        nest = { lop: 'loi', msg: theChuoi(e.message) };
      }
    } else {
      nest = { chuoi: theChuoi(vao.toString('utf8')) };
    }
    const kq = { loai: ca.loai, ten: ca.ten, vao: vaoTu(ca.doan), nest };
    if (ca.lech) kq.lech = ca.lech;
    dong.push(JSON.stringify(kq));
    const k = `${ca.loai}/${nest.lop ?? 'giaima'}${ca.lech ? '/' + ca.lech : ''}`;
    dem[k] = (dem[k] ?? 0) + 1;
  }
  srv.close();
  const noiDung = dong.join('\n') + '\n';
  for (const [k, v] of Object.entries(dem).sort()) console.log(`${k}: ${v}`);
  console.log(`tổng: ${CA.length} vector, ${noiDung.length} ký tự`);
  console.log(`sha256: ${crypto.createHash('sha256').update(noiDung).digest('hex')}`);
  if (GHI) {
    fs.mkdirSync(path.dirname(RA), { recursive: true });
    fs.writeFileSync(RA, noiDung);
    console.log(`ghi ${path.relative(REPO_GO, RA)}`);
  }
});
