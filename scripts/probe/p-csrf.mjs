#!/usr/bin/env node
// scripts/probe/p-csrf.mjs
//
// SP2 lát 2a, Task 2 (spec SP2 §7, §10.1; A24, A52, ID-027; KS2 M4 §1.1–§1.6,
// CS-C2, CS-C5): CsrfGuard của NestJS cho qua hay trả 403 với từng cặp
// (Cookie thô, X-XSRF-TOKEN thô)? authn.CSRF() phải ra y hệt, trừ cookie
// "j:<JSON>" mà Go giữ thô (ID-027); test Go đọc corpus probe này ghi.
//
// Oracle OFFLINE, mọi thư viện nạp từ node_modules và dist của repo NestJS
// (KHÔNG sửa repo đó, không nối Nest, Redis hay DB nào):
//   - ca: server node:http THẬT nhận request thô (byte) qua TCP (latin1, gộp
//     dòng, cắt OWS như Nest thấy), rồi cookieParser() THẬT (cookie-parser
//     1.4.7, không secret như main.ts:59), rồi CsrfGuard THẬT của dist
//     (csrf.guard.js + CsrfService.verify) với Reflector giả (route không
//     @CsrfExempt). Ghi hai kết quả:
//       nest   — req.cookies của cookie-parser (có JSONCookies);
//       khongJ — req.cookies = cookie.parse của cookie@0.7.2 (bản cookie-parser
//                dùng) trên req.headers.cookie, tức bỏ JSONCookies: hành vi Go
//                theo ID-027.
//   - phat, xoa: CsrfService.issueToken / clearToken THẬT trên ServerResponse
//     của Express 5.2.1 (bản @nestjs/platform-express dùng), NODE_ENV
//     development và production, randomBytes và Date.now cố định.
// Request thô của nhóm ca: "<METHOD> /p HTTP/1.1\r\nHost: 127.0.0.1\r\n", các
// dòng của ca (tên + ":" + giá trị, byte latin1 của chuỗi trong file này),
// "Content-Length: 0\r\nConnection: close\r\n\r\n".
// Nhãn lop: m4 (ma trận 16 ca CSRF của KS2 M4 §1.4 trên POST /auth/logout, X
// là 64 hex cố định thay cho token server phát), a/b/c/d/e/byte-cao (năm lớp
// lệch của CS-C5 và lớp byte thô ≥ 0x80 trộn %XX, spec §7.4), khac.
//
// Dòng đầu (hợp đồng 2a): {"_dau":{"node","script","ghiChu"}}. Mỗi dòng sau một
// object có trường "loai":
//   phien-ban  cookieParser, cookie, express;
//   ca         id, lop, tho (base64 request thô), nest, khongJ: {qua} hoặc
//              {qua:false, status, msg} (status, message của ForbiddenException);
//   phat       nodeEnv, nowMs, token (giá trị issueToken trả), setCookie;
//   xoa        nodeEnv, setCookie.
//
// Tự kiểm TRƯỚC khi ghi (sai thì exit 1, không ghi gì): phiên bản Node và thư
// viện; mọi request được server nhận đúng một lần; kết quả Nest của 16 ca m4
// trùng bằng chứng SỐNG KS2 M4 §1.4 (ca 1–15 403 "CSRF token invalid or
// missing", ca 16 qua); các ca của KS2 05-cookie-parser-offline cho đúng
// verify đã ghi; Set-Cookie của issueToken và clearToken ở dev trùng KS2 M4 §1.2.
//
// Tất định: không ngẫu nhiên, không ghi đường dẫn máy hay cổng.
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-csrf.mjs          # tự kiểm + in thống kê
//   node scripts/probe/p-csrf.mjs --ghi    # + ghi internal/platform/authn/testdata/csrf-node.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import fs from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { isDeepStrictEqual } from 'node:util';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const DICH = path.join(REPO_GO, 'internal', 'platform', 'authn', 'testdata', 'csrf-node.jsonl');
const GHI = process.argv.slice(2).includes('--ghi');
const PHIEN_BAN = { node: 'v24.15.0', cookieParser: '1.4.7', cookie: '0.7.2', express: '5.2.1' };
const MSG_SONG = 'CSRF token invalid or missing'; // thân 403 sống, KS2 M4 §1.3, 03-phien-csrf.out

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const reqCP = createRequire(req.resolve('cookie-parser'));
const reqPE = createRequire(req.resolve('@nestjs/platform-express'));
const reqEX = createRequire(reqPE.resolve('express'));
const cookieParser = req('cookie-parser');
const cookie = reqCP('cookie');
const express = reqPE('express');
const crypto = createRequire(import.meta.url)('crypto');
req('reflect-metadata');
const { CsrfGuard } = dist('common/csrf/csrf.guard.js');
const { CsrfService } = dist('common/csrf/csrf.service.js');

const loi = [];
const kiem = (dk, msg) => { if (!dk) loi.push(msg); };

const phienBan = {
  cookieParser: req('cookie-parser/package.json').version,
  cookie: reqCP('cookie/package.json').version,
  express: reqEX('./package.json').version,
};
kiem(process.version === PHIEN_BAN.node, `node ${process.version} ≠ ${PHIEN_BAN.node}`);
for (const k of ['cookieParser', 'cookie', 'express']) kiem(phienBan[k] === PHIEN_BAN[k], `${k} ${phienBan[k]} ≠ ${PHIEN_BAN[k]}`);

const ra = [{ _dau: { node: process.version, script: 'scripts/probe/p-csrf.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
ra.push({ loai: 'phien-ban', ...phienBan });

// ─── ca: CsrfGuard thật trên request thô ───
const X = '0123456789abcdef'.repeat(4);
const X1 = X.slice(0, -1) + '0';
const TU_SINH = 'fedcba9876543210'.repeat(4);
const ck = (v) => ['Cookie', ' ' + v];
const hd = (v) => ['X-XSRF-TOKEN', ' ' + v];
// [id, lop, method, ...dòng]
const CA = [
  ['m4-01-khong-cookie-khong-header', 'm4', 'POST'],
  ['m4-02-chi-cookie', 'm4', 'POST', ck(`XSRF-TOKEN=${X}`)],
  ['m4-03-chi-header', 'm4', 'POST', hd(X)],
  ['m4-04-lech-1-ky-tu', 'm4', 'POST', ck(`XSRF-TOKEN=${X}`), hd(X1)],
  ['m4-05-header-dai-hon', 'm4', 'POST', ck(`XSRF-TOKEN=${X}`), hd(X + '0')],
  ['m4-06-header-viet-hoa', 'm4', 'POST', ck(`XSRF-TOKEN=${X}`), hd(X.toUpperCase())],
  ['m4-07-j-hai-ben', 'm4', 'POST', ck('XSRF-TOKEN=j:"abc"'), hd('j:"abc"')],
  ['m4-08-pct-hai-ben', 'm4', 'POST', ck('XSRF-TOKEN=%61%62%63'), hd('%61%62%63')],
  ['m4-09-hai-cookie-header-sau', 'm4', 'POST', ck('XSRF-TOKEN=aaa; XSRF-TOKEN=bbb'), hd('bbb')],
  ['m4-10-hai-header', 'm4', 'POST', ck('XSRF-TOKEN=abc'), hd('abc'), hd('abc')],
  ['m4-11-nhay-kep-hai-ben', 'm4', 'POST', ck('XSRF-TOKEN="abc"'), hd('"abc"')],
  ['m4-12-ten-header-x-csrf-token', 'm4', 'POST', ck(`XSRF-TOKEN=${X}`), ['X-CSRF-TOKEN', ' ' + X]],
  ['m4-13-ten-cookie-thuong', 'm4', 'POST', ck(`xsrf-token=${X}`), hd(X)],
  ['m4-14-rong-hai-ben', 'm4', 'POST', ck('XSRF-TOKEN='), ['X-XSRF-TOKEN', '']],
  ['m4-15-trong-cookie-refresh', 'm4', 'POST', ck(`refreshToken=${X}`), hd(X)],
  ['m4-16-cap-tu-sinh', 'm4', 'POST', ck(`XSRF-TOKEN=${TU_SINH}`), hd(TU_SINH)],
  ['a-pct-cookie-header-thuong', 'a', 'POST', ck('XSRF-TOKEN=%61%62%63'), hd('abc')],
  ['a-pct-x', 'a', 'POST', ck('XSRF-TOKEN=%78'), hd('x')],
  ['a-pct-hong-hai-ben', 'a', 'POST', ck('XSRF-TOKEN=%E0%A4%A'), hd('%E0%A4%A')],
  ['a-pct-hong-header-giai', 'a', 'POST', ck('XSRF-TOKEN=%E0%A4%A'), hd('\xe0\xa4%A')],
  ['a-pct-utf8-header-thuong', 'a', 'POST', ck('XSRF-TOKEN=%C3%A9'), hd('\xe9')],
  ['b-khoang-trang-dau', 'b', 'POST', ck('XSRF-TOKEN= tok'), hd('tok')],
  ['b-tab-dau', 'b', 'POST', ck('XSRF-TOKEN=\ttok'), hd('tok')],
  ['b-khoang-trang-cuoi', 'b', 'POST', ck('XSRF-TOKEN=tok ; b=1'), hd('tok')],
  ['b-khoang-trang-giua', 'b', 'POST', ck('XSRF-TOKEN=to k'), hd('to k')],
  ['b-header-ows', 'b', 'POST', ck('XSRF-TOKEN=tok'), ['X-XSRF-TOKEN', ' \t tok \t ']],
  ['c-j-chuoi', 'c', 'POST', ck('XSRF-TOKEN=j:"tok"'), hd('tok')],
  ['c-j-mang', 'c', 'POST', ck('XSRF-TOKEN=j:[116,111,107]'), hd('tok')],
  ['c-j-mang-x', 'c', 'POST', ck('XSRF-TOKEN=j:[120]'), hd('x')],
  ['c-j-mang-tho-hai-ben', 'c', 'POST', ck('XSRF-TOKEN=j:[1]'), hd('j:[1]')],
  ['c-j-true-tho-hai-ben', 'c', 'POST', ck('XSRF-TOKEN=j:true'), hd('j:true')],
  ['c-j-so', 'c', 'POST', ck('XSRF-TOKEN=j:123'), hd('123')],
  ['c-j-so-tho-hai-ben', 'c', 'POST', ck('XSRF-TOKEN=j:123'), hd('j:123')],
  ['c-j-hong', 'c', 'POST', ck('XSRF-TOKEN=j:tok'), hd('j:tok')],
  ['c-j-0', 'c', 'POST', ck('XSRF-TOKEN=j:0'), hd('j:0')],
  ['c-j-chuoi-rong', 'c', 'POST', ck('XSRF-TOKEN=j:""'), hd('j:""')],
  ['c-j-pct', 'c', 'POST', ck('XSRF-TOKEN=j:%22x%22'), hd('x')],
  ['c-j-doi-tuong', 'c', 'POST', ck('XSRF-TOKEN=j:{"length":1}'), hd('x')],
  ['d-hai-header-cookie-don', 'd', 'POST', ck('XSRF-TOKEN=tok'), hd('tok'), hd('tok')],
  ['d-hai-header-cookie-noi', 'd', 'POST', ck('XSRF-TOKEN=tok, tok'), hd('tok'), hd('tok')],
  ['d-hai-header-dau-sai', 'd', 'POST', ck('XSRF-TOKEN=tok'), hd('bad'), hd('tok')],
  ['d-header-dong-rong-dau', 'd', 'POST', ck('XSRF-TOKEN=, tok'), ['X-XSRF-TOKEN', ''], hd('tok')],
  ['d-hai-header-ten-hoa-thuong', 'd', 'POST', ck('XSRF-TOKEN=a, b'), ['x-xsrf-token', ' a'], ['X-Xsrf-Token', ' b']],
  ['e-gach-cheo', 'e', 'POST', ck('XSRF-TOKEN=to\\k'), hd('to\\k')],
  ['e-nhay-kep-giua', 'e', 'POST', ck('XSRF-TOKEN=to"k'), hd('to"k')],
  ['e-byte-cao-hai-ben', 'e', 'POST', ck('XSRF-TOKEN=\xc3\xa9'), hd('\xc3\xa9')],
  ['e-gach-cheo-roi-hop-le', 'e', 'POST', ck('XSRF-TOKEN=to\\k; XSRF-TOKEN=tok'), hd('tok')],
  ['e-dau-phay', 'e', 'POST', ck('XSRF-TOKEN=a,b'), hd('a,b')],
  ['e-tab-giua', 'e', 'POST', ck('XSRF-TOKEN=a\tb'), hd('a\tb')],
  ['byte-cao-pct-cookie-tho-header', 'byte-cao', 'POST', ck('XSRF-TOKEN=%C3%A9'), hd('\xc3\xa9')],
  ['byte-cao-tho-cookie-pct-header', 'byte-cao', 'POST', ck('XSRF-TOKEN=\xc3\xa9'), hd('%C3%A9')],
  ['byte-cao-tron-hai-ben', 'byte-cao', 'POST', ck('XSRF-TOKEN=%C3%A9\xc3\xa9'), hd('\xc3\xa9\xc3\x83\xc2\xa9')],
  ['byte-cao-emoji-pct', 'byte-cao', 'POST', ck('XSRF-TOKEN=%F0%9F%98%80'), hd('\xf0\x9f\x98\x80')],
  ['byte-cao-emoji-hai-ben-pct', 'byte-cao', 'POST', ck('XSRF-TOKEN=%F0%9F%98%80'), hd('%F0%9F%98%80')],
  ['byte-cao-moi-byte', 'byte-cao', 'POST', ck('XSRF-TOKEN=' + String.fromCharCode(...Array.from({ length: 128 }, (_, i) => 0x80 + i))), hd(String.fromCharCode(...Array.from({ length: 128 }, (_, i) => 0x80 + i)))],
  ['khac-get-khong-gi', 'khac', 'GET'],
  ['khac-head-khong-gi', 'khac', 'HEAD'],
  ['khac-options-khong-gi', 'khac', 'OPTIONS'],
  ['khac-put-khong-gi', 'khac', 'PUT'],
  ['khac-patch-khop', 'khac', 'PATCH', ck(`XSRF-TOKEN=${X}`), hd(X)],
  ['khac-delete-lech', 'khac', 'DELETE', ck(`XSRF-TOKEN=${X}`), hd(X1)],
  ['khac-cap-x', 'khac', 'POST', ck('XSRF-TOKEN=x'), hd('x')],
  ['khac-cookie-hai-dong', 'khac', 'POST', ['Cookie', ' a=1'], ck(`XSRF-TOKEN=${X}`), hd(X)],
  ['khac-cookie-dong-rong-dau', 'khac', 'POST', ['Cookie', ''], ck('XSRF-TOKEN=tok'), hd('tok')],
  ['khac-cookie-dau-rong-sau-dung', 'khac', 'POST', ck('XSRF-TOKEN=; XSRF-TOKEN=tok'), hd('tok')],
  ['khac-header-rong-cookie-co', 'khac', 'POST', ck('XSRF-TOKEN=tok'), ['X-XSRF-TOKEN', '']],
  ['khac-cookie-ten-khoang-trang', 'khac', 'POST', ck(' XSRF-TOKEN = tok '), hd('tok')],
  ['khac-cookie-s-ky', 'khac', 'POST', ck('XSRF-TOKEN=s:tok.sig'), hd('s:tok.sig')],
];
const latin1 = (s) => {
  for (const ch of s) kiem(ch.charCodeAt(0) <= 0xff && ch.length === 1, `ký tự ngoài latin1: ${JSON.stringify(s)}`);
  return Buffer.from(s, 'latin1');
};
const thoRequest = (method, dong) => Buffer.concat([
  latin1(`${method} /p HTTP/1.1\r\nHost: 127.0.0.1\r\n`),
  ...dong.map(([ten, gt]) => latin1(`${ten}:${gt}\r\n`)),
  latin1('Content-Length: 0\r\nConnection: close\r\n\r\n'),
]);

const guard = new CsrfGuard({ getAllAndOverride: () => undefined }, new CsrfService());
const chayGuard = (rq) => {
  const ctx = {
    getType: () => 'http',
    switchToHttp: () => ({ getRequest: () => rq }),
    getHandler: () => function handler() {},
    getClass: () => class LopGia {},
  };
  try {
    return guard.canActivate(ctx) === true ? { qua: true } : { qua: false, status: 0, msg: 'canActivate trả false' };
  } catch (e) {
    return { qua: false, status: typeof e.getStatus === 'function' ? e.getStatus() : 0, msg: e.message };
  }
};

let hienTai = null;
const srv = http.createServer((rq, rs) => {
  if (hienTai) {
    hienTai.lan++;
    const tho = rq.headers.cookie ? cookie.parse(rq.headers.cookie) : {};
    const khongJ = chayGuard({ method: rq.method, headers: rq.headers, cookies: tho });
    cookieParser()(rq, rs, () => {});
    hienTai.kq = { nest: chayGuard(rq), khongJ };
  }
  rs.end();
});
srv.on('clientError', (e, s) => { if (hienTai) hienTai.loi = e.code; s.destroy(); });
await new Promise((r) => srv.listen(0, '127.0.0.1', r));
const cong = srv.address().port;
const gui = (buf) => new Promise((resolve) => {
  const s = net.connect(cong, '127.0.0.1', () => s.end(buf));
  s.on('data', () => {});
  s.on('close', resolve);
  s.on('error', resolve);
});
const kq = {};
for (const [id, lop, method, ...dong] of CA) {
  const tho = thoRequest(method, dong);
  hienTai = { lan: 0 };
  await gui(tho);
  kiem(!hienTai.loi && hienTai.lan === 1, `ca ${id}: server không nhận đúng một lần (${hienTai.loi ?? hienTai.lan})`);
  if (!hienTai.kq) continue;
  kq[id] = hienTai.kq;
  ra.push({ loai: 'ca', id, lop, tho: tho.toString('base64'), ...hienTai.kq });
}
hienTai = null;
srv.close();

// Bằng chứng SỐNG KS2 M4 §1.4: ca 1–15 đều 403, ca 16 qua (201).
for (const [id] of CA.filter(([, lop]) => lop === 'm4')) {
  const muon = id.startsWith('m4-16') ? { qua: true } : { qua: false, status: 403, msg: MSG_SONG };
  kiem(isDeepStrictEqual(kq[id]?.nest, muon), `KS2 M4 §1.4 ${id}: Nest ${JSON.stringify(kq[id]?.nest)}, sống ${JSON.stringify(muon)}`);
}
// KS2 05-cookie-parser-offline.out (verify của cùng cặp sau cookie-parser).
for (const [id, qua] of [['a-pct-cookie-header-thuong', true], ['m4-08-pct-hai-ben', false], ['a-pct-hong-hai-ben', true], ['c-j-chuoi', true], ['c-j-so', false], ['b-khoang-trang-dau', true], ['c-j-mang', true]]) {
  kiem(kq[id]?.nest.qua === qua, `KS2 05: ${id} phải ${qua ? 'qua' : '403'}`);
}

// ─── phat, xoa: CsrfService.issueToken / clearToken ───
const resExpress = () => {
  const res = new http.ServerResponse(new http.IncomingMessage(null));
  Object.setPrototypeOf(res, express.response);
  res.req = {};
  return res;
};
const nowGoc = Date.now;
const randomBytesGoc = crypto.randomBytes;
const svc = new CsrfService();
const dongSetCookie = (res) => [].concat(res.getHeader('Set-Cookie') ?? []);
const voiEnv = (nodeEnv, f) => {
  const goc = process.env.NODE_ENV;
  process.env.NODE_ENV = nodeEnv;
  try { return f(); } finally { if (goc === undefined) delete process.env.NODE_ENV; else process.env.NODE_ENV = goc; }
};
const PHAT = [['development', 1791129491015, 0x5a], ['production', 1791129491015, 0xc3], ['development', 1791129491999, 0x01]];
for (const [nodeEnv, nowMs, byteGia] of PHAT) {
  const res = resExpress();
  let soLanRandom = 0;
  const token = voiEnv(nodeEnv, () => {
    crypto.randomBytes = (n) => { soLanRandom++; return Buffer.alloc(n, byteGia); };
    Date.now = () => nowMs;
    try { return svc.issueToken(res); } finally { Date.now = nowGoc; crypto.randomBytes = randomBytesGoc; }
  });
  kiem(soLanRandom === 1 && token === Buffer.alloc(32, byteGia).toString('hex'), `phat ${nodeEnv}: randomBytes gọi ${soLanRandom} lần, token lệch`);
  ra.push({ loai: 'phat', nodeEnv, nowMs, token, setCookie: dongSetCookie(res) });
}
for (const nodeEnv of ['development', 'production']) {
  const res = resExpress();
  voiEnv(nodeEnv, () => svc.clearToken(res));
  ra.push({ loai: 'xoa', nodeEnv, setCookie: dongSetCookie(res) });
}
// KS2 M4 §1.2 (dev): XSRF-TOKEN=<64 hex>; Max-Age=604800; Path=/; Expires=<now+7d>; SameSite=Strict
// và XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT.
const phatDev = ra.find((d) => d.loai === 'phat' && d.nodeEnv === 'development');
kiem(isDeepStrictEqual(phatDev.setCookie.map((l) => l.replace(/^XSRF-TOKEN=[0-9a-f]{64};/, 'XSRF-TOKEN=<64 hex>;').replace(/Expires=[^;]+ GMT/, 'Expires=<e>')),
  ['XSRF-TOKEN=<64 hex>; Max-Age=604800; Path=/; Expires=<e>; SameSite=Strict']), `KS2 M4 §1.2: issueToken dev ${JSON.stringify(phatDev.setCookie)}`);
for (const d of ra.filter((x) => x.loai === 'xoa')) {
  kiem(isDeepStrictEqual(d.setCookie, ['XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT']), `KS2 M4 §1.2: clearToken ${d.nodeEnv} ${JSON.stringify(d.setCookie)}`);
}

if (loi.length) {
  for (const l of loi) console.error('LỖI:', l);
  process.exit(1);
}
const dem = {};
for (const d of ra.slice(1)) dem[d.loai] = (dem[d.loai] ?? 0) + 1;
const lechJ = ra.filter((d) => d.loai === 'ca' && !isDeepStrictEqual(d.nest, d.khongJ)).map((d) => d.id);
console.log(`p-csrf: ${ra.length} dòng (${Object.entries(dem).map(([k, v]) => `${k} ${v}`).join(', ')}); nest ≠ khongJ ở ${lechJ.length} ca: ${lechJ.join(', ')}; tự kiểm xanh`);
if (GHI) {
  fs.mkdirSync(path.dirname(DICH), { recursive: true });
  fs.writeFileSync(DICH, ra.map((d) => JSON.stringify(d)).join('\n') + '\n');
  console.log('ghi', path.relative(REPO_GO, DICH));
}
