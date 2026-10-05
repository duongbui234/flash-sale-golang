#!/usr/bin/env node
// scripts/probe/p-cookie.mjs
//
// SP2 lát 2a, Task 2 (spec SP2 §5.2, §10.1; A9, A24, A51, A52, ID-027; KS2 M4
// §1.4, §1.6, §2, CS-C5): Node đọc header và cookie của request ra sao, và
// Express ghi Set-Cookie ra sao? internal/platform/httpx (HeaderNode,
// DocCookie, DatCookie, XoaCookie, WriteCreatedKhongData) phải ra y hệt; test
// Go đọc corpus probe này ghi, không chép tay giá trị kỳ vọng.
//
// Oracle OFFLINE, mọi thư viện nạp từ node_modules và dist của repo NestJS
// (KHÔNG sửa repo đó, không nối Nest, Redis hay DB nào):
//   - gop: IncomingMessage.prototype._addHeaderLine THẬT của Node v24.15 (luật
//     gộp dòng header trùng tên của req.headers) trên từng tên header;
//   - http: server node:http THẬT nhận request thô (byte) qua TCP, rồi
//     cookieParser() THẬT (cookie-parser 1.4.7, không secret như main.ts:59).
//     Ghi req.headers của năm header Go đọc (cookie, x-xsrf-token, user-agent,
//     x-correlation-id, authorization), cookie.parse (cookie@0.7.2, đúng bản
//     cookie-parser dùng) trên req.headers.cookie, và req.cookies sau
//     cookie-parser (có JSONCookies: "j:<JSON>", ID-027);
//   - dat: res.cookie / res.clearCookie THẬT của Express 5.2.1 (bản
//     @nestjs/platform-express dùng) trên ServerResponse thật, Date.now cố
//     định;
//   - controller: AuthController THẬT của dist (refreshTokens, logout) với
//     AuthService giả và CsrfService THẬT (randomBytes cố định), NODE_ENV
//     development và production, Date.now trả mốc lần lượt cho từng lần đọc;
//   - than: TransformInterceptor + ResponseDto THẬT của dist trên handler trả
//     undefined (logout có @ResponseMessage, và handler không có).
// Request thô của nhóm http: "POST /p HTTP/1.1\r\nHost: 127.0.0.1\r\n", các
// dòng của ca (tên + ":" + giá trị, byte latin1 của chuỗi trong file này),
// "Content-Length: 0\r\nConnection: close\r\n\r\n". Byte NUL, CR, LF và ký tự
// điều khiển khác (trừ tab) không có trong ca nào: llhttp và net/http đều trả
// 400 cho chúng (đo khi soạn Task 2).
//
// Dòng đầu (hợp đồng 2a): {"_dau":{"node","script","ghiChu"}}. Mỗi dòng sau một
// object có trường "loai":
//   phien-ban   cookieParser, cookie, express: phiên bản đã nạp;
//   gop         ten, dong (giá trị từng dòng), ra (req.headers[tên thường]);
//   http        id, tho (base64 request thô), headers (chỉ header có mặt),
//               parse ([tên, giá trị] của cookie.parse), cookies ([tên,
//               {kieu, json}] của req.cookies);
//   dat         id, ten, giaTri, tuyChon (options đưa Express), xoa
//               (clearCookie), nowMs, setCookie;
//   controller  id, nodeEnv, giaTri (refresh token giả), xsrf, docDongHo (mốc
//               trả cho từng lần Date.now()), setCookie (mọi dòng, đúng thứ tự);
//   than        id, msg, than (JSON.stringify của giá trị interceptor trả).
// Không chuỗi nào là token thật: refresh token giả không có dạng JWT.
//
// Tự kiểm TRƯỚC khi ghi (sai thì exit 1, không ghi gì): phiên bản Node và thư
// viện; mọi request của nhóm http được server nhận đúng một lần (không
// clientError); các giá trị đã có trong bằng chứng KS2 (05-cookie-parser-offline:
// %61%62%63 ⇒ abc, j:123 ⇒ số 123, j:[97,98,99] ⇒ mảng, " abc " ⇒ abc, hai
// cookie trùng tên ⇒ cookie đầu; M4 §1.2: bốn dòng Set-Cookie của login/refresh
// và logout ở dev).
//
// Tất định: không ngẫu nhiên, không ghi đường dẫn máy hay cổng.
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-cookie.mjs          # tự kiểm + in thống kê
//   node scripts/probe/p-cookie.mjs --ghi    # + ghi internal/platform/httpx/testdata/cookie-node.jsonl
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
const DICH = path.join(REPO_GO, 'internal', 'platform', 'httpx', 'testdata', 'cookie-node.jsonl');
const GHI = process.argv.slice(2).includes('--ghi');
const PHIEN_BAN = { node: 'v24.15.0', cookieParser: '1.4.7', cookie: '0.7.2', express: '5.2.1' };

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
const { Reflector } = req('@nestjs/core');
const { of, lastValueFrom } = req('rxjs');
const { AuthController } = dist('modules/auth/auth.controller.js');
const { CsrfService } = dist('common/csrf/csrf.service.js');
const { TransformInterceptor } = dist('common/interceptors/transform.interceptor.js');

const loi = [];
const kiem = (dk, msg) => { if (!dk) loi.push(msg); };

const phienBan = {
  cookieParser: req('cookie-parser/package.json').version,
  cookie: reqCP('cookie/package.json').version,
  express: reqEX('./package.json').version,
};
kiem(process.version === PHIEN_BAN.node, `node ${process.version} ≠ ${PHIEN_BAN.node}`);
for (const k of ['cookieParser', 'cookie', 'express']) kiem(phienBan[k] === PHIEN_BAN[k], `${k} ${phienBan[k]} ≠ ${PHIEN_BAN[k]}`);

const ra = [{ _dau: { node: process.version, script: 'scripts/probe/p-cookie.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
ra.push({ loai: 'phien-ban', ...phienBan });

// ─── gop: luật gộp dòng trùng tên của req.headers ───
const TEN_GOP = [
  'Age', 'age', 'AGE', 'Authorization', 'authorization', 'AUTHORIZATION', 'Content-Length', 'Content-Type',
  'ETag', 'etag', 'Expires', 'From', 'Host', 'If-Modified-Since', 'If-Unmodified-Since', 'Last-Modified',
  'Location', 'Max-Forwards', 'Proxy-Authorization', 'Referer', 'Retry-After', 'Server', 'User-Agent',
  'user-agent', 'USER-AGENT', 'Cookie', 'cookie', 'COOKIE', 'X-XSRF-TOKEN', 'x-xsrf-token', 'X-Correlation-ID',
  'Accept', 'Accept-Encoding', 'Accept-Language', 'Cache-Control', 'Connection', 'Content-Disposition', 'Date',
  'Expect', 'If-Match', 'If-None-Match', 'Origin', 'Transfer-Encoding', 'Upgrade', 'Vary', 'X-Forwarded-For',
  'X-Forwarded-Proto', 'X-La',
];
const gop = (ten, dong) => {
  const dest = {};
  for (const v of dong) http.IncomingMessage.prototype._addHeaderLine.call({}, ten, v, dest);
  const v = dest[ten.toLowerCase()];
  kiem(typeof v === 'string', `gop ${ten}: không phải chuỗi`);
  ra.push({ loai: 'gop', ten, dong, ra: v });
};
for (const ten of TEN_GOP) gop(ten, ['a', 'b']);
gop('Cookie', ['a=1', '', 'b=2']);
gop('X-XSRF-TOKEN', ['', 'x']);
gop('User-Agent', ['', 'b']);
gop('X-Correlation-ID', ['a', 'b', 'c']);
gop('Authorization', ['Bearer a', 'Bearer b', '']);

// ─── http: request thô qua server node:http thật ───
const X = '0123456789abcdef'.repeat(4);
const CA_HTTP = [
  ['khong-cookie'],
  ['mot-dong', ['Cookie', ' XSRF-TOKEN=abc']],
  ['hai-cookie-mot-dong', ['Cookie', ' a=1; XSRF-TOKEN=abc']],
  ['hai-dong', ['Cookie', ' a=1'], ['Cookie', ' XSRF-TOKEN=abc']],
  ['ba-dong-ten-hoa-thuong', ['cookie', ' a=1'], ['COOKIE', ' XSRF-TOKEN=b'], ['Cookie', ' refreshToken=c']],
  ['xen-header-khac', ['Cookie', ' a=1'], ['X-La', ' z'], ['Cookie', ' XSRF-TOKEN=b']],
  ['dong-rong-dau', ['Cookie', ''], ['Cookie', ' XSRF-TOKEN=abc']],
  ['chi-dong-rong', ['Cookie', '']],
  ['ows-hai-dau', ['Cookie', ' \t  XSRF-TOKEN=abc \t ']],
  ['khong-khoang-trang-sau-hai-cham', ['Cookie', 'XSRF-TOKEN=abc']],
  ['trim-ten-gia-tri', ['Cookie', ' a=1;\t XSRF-TOKEN \t=\t abc \t; b=2']],
  ['khoang-trang-giua', ['Cookie', ' XSRF-TOKEN=abc def']],
  ['tab-giua', ['Cookie', ' XSRF-TOKEN=abc\tdef']],
  ['nhay-kep', ['Cookie', ' XSRF-TOKEN="abc"']],
  ['nhay-kep-ngoai-khoang-trang', ['Cookie', ' XSRF-TOKEN= "abc" ; b=1']],
  ['nhay-kep-chi-dau', ['Cookie', ' XSRF-TOKEN="abc']],
  ['nhay-kep-chi-cuoi', ['Cookie', ' XSRF-TOKEN=abc"']],
  ['nhay-kep-don', ['Cookie', ' XSRF-TOKEN="']],
  ['nhay-kep-don-giua', ['Cookie', ' XSRF-TOKEN="; b=1']],
  ['nhay-kep-rong', ['Cookie', ' XSRF-TOKEN=""']],
  ['nhay-kep-ba', ['Cookie', ' XSRF-TOKEN="""']],
  ['nhay-kep-khoang-trang-trong', ['Cookie', ' XSRF-TOKEN=" abc "']],
  ['nhay-kep-giua', ['Cookie', ' XSRF-TOKEN=a"b']],
  ['pct-abc', ['Cookie', ' XSRF-TOKEN=%61%62%63']],
  ['pct-hong-cuoi', ['Cookie', ' XSRF-TOKEN=%E0%A4%A']],
  ['pct-khong-hex', ['Cookie', ' XSRF-TOKEN=a%ZZb']],
  ['pct-don', ['Cookie', ' XSRF-TOKEN=%']],
  ['pct-utf8', ['Cookie', ' XSRF-TOKEN=%C3%A9']],
  ['pct-utf8-thuong', ['Cookie', ' XSRF-TOKEN=%c3%a9']],
  ['pct-surrogate', ['Cookie', ' XSRF-TOKEN=%ED%A0%80']],
  ['pct-overlong', ['Cookie', ' XSRF-TOKEN=%C0%80']],
  ['pct-vuot-10ffff', ['Cookie', ' XSRF-TOKEN=%F4%90%80%80']],
  ['pct-emoji', ['Cookie', ' XSRF-TOKEN=%F0%9F%98%80']],
  ['pct-thieu-byte-noi', ['Cookie', ' XSRF-TOKEN=%C3']],
  ['pct-byte-noi-le', ['Cookie', ' XSRF-TOKEN=%80']],
  ['pct-noi-khong-pct', ['Cookie', ' XSRF-TOKEN=%C3A9']],
  ['pct-ff', ['Cookie', ' XSRF-TOKEN=%FF']],
  ['pct-cong-va-cach', ['Cookie', ' XSRF-TOKEN=a+b%20c']],
  ['pct-2b', ['Cookie', ' XSRF-TOKEN=%2B']],
  ['pct-cham-phay', ['Cookie', ' XSRF-TOKEN=a%3Bb; c=d']],
  ['pct-25', ['Cookie', ' XSRF-TOKEN=%25']],
  ['pct-25-thua', ['Cookie', ' XSRF-TOKEN=%2541']],
  ['pct-u', ['Cookie', ' XSRF-TOKEN=%u0041']],
  ['pct-00', ['Cookie', ' XSRF-TOKEN=a%00b']],
  ['pct-7f', ['Cookie', ' XSRF-TOKEN=%7F']],
  ['pct-ten', ['Cookie', ' %58SRF-TOKEN=x; XSRF-TOKEN=y']],
  ['byte-cao', ['Cookie', ' XSRF-TOKEN=\xc3\xa9']],
  ['byte-cao-tron-pct', ['Cookie', ' XSRF-TOKEN=%C3%A9\xc3\xa9']],
  ['byte-cao-truoc-pct-noi', ['Cookie', ' XSRF-TOKEN=\xc3%A9']],
  ['byte-cao-sau-pct-dau', ['Cookie', ' XSRF-TOKEN=%C3\xa9']],
  ['byte-cao-ff-80', ['Cookie', ' XSRF-TOKEN=\xff\x80']],
  ['byte-cao-moi-byte', ['Cookie', ' XSRF-TOKEN=' + String.fromCharCode(...Array.from({ length: 128 }, (_, i) => 0x80 + i))]],
  ['byte-in-duoc', ['Cookie', ' XSRF-TOKEN=' + String.fromCharCode(...Array.from({ length: 94 }, (_, i) => 0x21 + i).filter((c) => c !== 0x3b))]],
  ['byte-7e-tab-trong', ['Cookie', ' XSRF-TOKEN=a~\t~b']],
  ['ten-byte-cao', ['Cookie', ' \xc3\xa9=1; XSRF-TOKEN=x']],
  ['khong-bang-truoc', ['Cookie', ' abc; XSRF-TOKEN=x']],
  ['khong-bang-ten-trung', ['Cookie', ' XSRF-TOKEN; XSRF-TOKEN=x']],
  ['nhieu-doan-khong-bang', ['Cookie', ' a;b;c;XSRF-TOKEN=x']],
  ['khong-bang-sau', ['Cookie', ' XSRF-TOKEN=x; abc']],
  ['khong-bang-roi-bang-xa', ['Cookie', ' a; b; XSRF-TOKEN=x=y; c']],
  ['bang-trong-gia-tri', ['Cookie', ' XSRF-TOKEN=a=b']],
  ['cham-phay-dau', ['Cookie', ' ;;XSRF-TOKEN=x']],
  ['cham-phay-cuoi', ['Cookie', ' XSRF-TOKEN=x;']],
  ['chi-cham-phay', ['Cookie', ' ;']],
  ['mot-ky-tu', ['Cookie', ' a']],
  ['chi-bang', ['Cookie', ' =']],
  ['mot-ky-tu-cao', ['Cookie', ' \xe9']],
  ['ten-rong', ['Cookie', ' =x; XSRF-TOKEN=y']],
  ['ten-rong-hai-ky-tu', ['Cookie', ' =x']],
  ['gia-tri-rong', ['Cookie', ' XSRF-TOKEN=']],
  ['gia-tri-rong-khoang-trang', ['Cookie', ' XSRF-TOKEN=   ;  b=1']],
  ['trung-ten', ['Cookie', ' XSRF-TOKEN=aaa; XSRF-TOKEN=bbb']],
  ['trung-ten-dau-rong', ['Cookie', ' XSRF-TOKEN=; XSRF-TOKEN=bbb']],
  ['refresh-trung-ten-dau-rong', ['Cookie', ' refreshToken=; refreshToken=abc']],
  ['refresh-trung-ten-dau-nhay-rong', ['Cookie', ' refreshToken=""; refreshToken=abc']],
  ['trung-ten-hai-dong', ['Cookie', ' XSRF-TOKEN=aaa'], ['Cookie', ' XSRF-TOKEN=bbb']],
  ['trung-ten-sau-khoang-trang', ['Cookie', ' XSRF-TOKEN =aaa; XSRF-TOKEN=bbb']],
  ['ten-khac-hoa', ['Cookie', ' xsrf-token=x; RefreshToken=y; REFRESHTOKEN=z']],
  ['ten-khoang-trang', ['Cookie', '  XSRF-TOKEN  =x']],
  ['ten-tab', ['Cookie', ' \tXSRF-TOKEN\t=x']],
  ['j-chuoi', ['Cookie', ' XSRF-TOKEN=j:"abc"']],
  ['j-mang', ['Cookie', ' XSRF-TOKEN=j:[97,98,99]']],
  ['j-so', ['Cookie', ' XSRF-TOKEN=j:123']],
  ['j-0', ['Cookie', ' XSRF-TOKEN=j:0']],
  ['j-false', ['Cookie', ' XSRF-TOKEN=j:false']],
  ['j-true', ['Cookie', ' XSRF-TOKEN=j:true']],
  ['j-null', ['Cookie', ' XSRF-TOKEN=j:null']],
  ['j-chuoi-rong', ['Cookie', ' XSRF-TOKEN=j:""']],
  ['j-doi-tuong-refresh', ['Cookie', ' refreshToken=j:{}']],
  ['j-hong', ['Cookie', ' XSRF-TOKEN=j:abc']],
  ['j-pct', ['Cookie', ' XSRF-TOKEN=j:%22abc%22']],
  ['j-nhay-ngoai', ['Cookie', ' XSRF-TOKEN="j:1"']],
  ['s-ky', ['Cookie', ' XSRF-TOKEN=s:abc.sig']],
  ['dau-phay', ['Cookie', ' XSRF-TOKEN=a,b']],
  ['proto', ['Cookie', ' __proto__=x; XSRF-TOKEN=y']],
  ['constructor', ['Cookie', ' constructor=x; XSRF-TOKEN=y']],
  ['token-64-hex', ['Cookie', ` XSRF-TOKEN=${X}; refreshToken=h.p.s`]],
  ['xsrf-mot-dong', ['X-XSRF-TOKEN', ' abc']],
  ['xsrf-hai-dong', ['X-XSRF-TOKEN', ' abc'], ['X-XSRF-TOKEN', ' abc']],
  ['xsrf-dong-rong-dau', ['X-XSRF-TOKEN', ''], ['X-XSRF-TOKEN', ' x']],
  ['xsrf-chi-dong-rong', ['X-XSRF-TOKEN', '']],
  ['xsrf-ten-hoa-thuong', ['x-xsrf-token', ' a'], ['X-Xsrf-Token', ' b']],
  ['xsrf-ows', ['X-XSRF-TOKEN', ' \t abc \t ']],
  ['xsrf-byte-cao', ['X-XSRF-TOKEN', ' \xc3\xa9%C3%A9']],
  ['xsrf-dau-phay', ['X-XSRF-TOKEN', ' a, b'], ['X-XSRF-TOKEN', ' c']],
  ['ua-hai-dong', ['User-Agent', ' a'], ['User-Agent', ' b']],
  ['ua-dong-rong-dau', ['User-Agent', ''], ['User-Agent', ' b']],
  ['ua-byte-cao', ['User-Agent', ' Mozilla/5.0 \xe9\xff']],
  ['cid-hai-dong', ['X-Correlation-ID', ' a'], ['X-Correlation-ID', ' b']],
  ['cid-dong-rong-dau', ['X-Correlation-ID', ''], ['X-Correlation-ID', ' b']],
  ['cid-ba-dong', ['X-Correlation-ID', ' a'], ['x-correlation-id', ' b'], ['X-CORRELATION-ID', ' c']],
  ['cid-byte-cao', ['X-Correlation-ID', ' req-\xe9']],
  ['auth-hai-dong', ['Authorization', ' Bearer a'], ['Authorization', ' Bearer b']],
  ['tong-hop', ['User-Agent', ' ua'], ['Cookie', ' refreshToken=r; XSRF-TOKEN=x'], ['X-XSRF-TOKEN', ' x'], ['X-Correlation-ID', ' c-1'], ['Authorization', ' Bearer t'], ['Cookie', ' XSRF-TOKEN=y']],
];
const HOI = ['cookie', 'x-xsrf-token', 'user-agent', 'x-correlation-id', 'authorization'];
const latin1 = (s) => {
  for (const ch of s) kiem(ch.charCodeAt(0) <= 0xff && ch.length === 1, `ký tự ngoài latin1: ${JSON.stringify(s)}`);
  return Buffer.from(s, 'latin1');
};
const thoRequest = (dong) => Buffer.concat([
  latin1('POST /p HTTP/1.1\r\nHost: 127.0.0.1\r\n'),
  ...dong.map(([ten, gt]) => latin1(`${ten}:${gt}\r\n`)),
  latin1('Content-Length: 0\r\nConnection: close\r\n\r\n'),
]);
const giaTriJS = (v) => ({ kieu: typeof v, json: JSON.stringify(v) });

let hienTai = null;
const srv = http.createServer((rq, rs) => {
  if (hienTai) {
    hienTai.lan++;
    const headers = {};
    for (const h of HOI) if (rq.headers[h] !== undefined) headers[h] = rq.headers[h];
    const parse = rq.headers.cookie ? Object.entries(cookie.parse(rq.headers.cookie)) : [];
    cookieParser()(rq, rs, () => {});
    hienTai.kq = { headers, parse, cookies: Object.entries(rq.cookies).map(([k, v]) => [k, giaTriJS(v)]) };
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
const kqHttp = {};
for (const [id, ...dong] of CA_HTTP) {
  const tho = thoRequest(dong);
  hienTai = { lan: 0 };
  await gui(tho);
  kiem(!hienTai.loi && hienTai.lan === 1, `http ${id}: server không nhận đúng một lần (${hienTai.loi ?? hienTai.lan})`);
  if (!hienTai.kq) continue;
  kqHttp[id] = hienTai.kq;
  ra.push({ loai: 'http', id, tho: tho.toString('base64'), ...hienTai.kq });
}
hienTai = null;
srv.close();

// Đối chiếu bằng chứng KS2 (05-cookie-parser-offline.out, M4 §1.4).
const cookieCuoi = (id, ten) => {
  const p = kqHttp[id]?.cookies.find(([k]) => k === ten);
  return p ? JSON.parse(p[1].json) : undefined;
};
kiem(cookieCuoi('pct-abc', 'XSRF-TOKEN') === 'abc', 'KS2: %61%62%63 phải thành abc');
kiem(cookieCuoi('pct-hong-cuoi', 'XSRF-TOKEN') === '%E0%A4%A', 'KS2: %E0%A4%A phải giữ thô');
kiem(cookieCuoi('j-chuoi', 'XSRF-TOKEN') === 'abc', 'KS2: j:"abc" phải thành abc');
kiem(isDeepStrictEqual(kqHttp['j-so']?.cookies.find(([k]) => k === 'XSRF-TOKEN')?.[1], { kieu: 'number', json: '123' }), 'KS2: j:123 phải thành số 123');
kiem(isDeepStrictEqual(cookieCuoi('j-mang', 'XSRF-TOKEN'), [97, 98, 99]), 'KS2: j:[97,98,99] phải thành mảng');
kiem(cookieCuoi('nhay-kep', 'XSRF-TOKEN') === 'abc', 'KS2: "abc" phải bỏ nháy');
kiem(cookieCuoi('trung-ten', 'XSRF-TOKEN') === 'aaa', 'KS2: hai cookie trùng tên phải lấy cookie đầu');
kiem(cookieCuoi('s-ky', 'XSRF-TOKEN') === 's:abc.sig', 'KS2: s:abc.sig phải giữ nguyên');
kiem(kqHttp['xsrf-hai-dong']?.headers['x-xsrf-token'] === 'abc, abc', 'KS2 M4 §1.4 ca 10: hai header phải nối "abc, abc"');

// ─── dat: res.cookie / res.clearCookie của Express 5.2.1 ───
const resExpress = () => {
  const res = new http.ServerResponse(new http.IncomingMessage(null));
  Object.setPrototypeOf(res, express.response);
  res.req = {};
  return res;
};
const dongSetCookie = (res) => {
  const v = res.getHeader('Set-Cookie');
  return v === undefined ? [] : [].concat(v);
};
const nowGoc = Date.now;
const DONG_HO = 1791129491015; // 2026-10-04T15:58:11.015Z, mốc của KS2 03-phien-csrf
const CA_DAT = [
  ['refresh-dev', 'refreshToken', 'h.p.s', { httpOnly: true, secure: false, sameSite: 'lax', path: '/api/v1/auth/refresh', maxAge: 604800000 }],
  ['refresh-prod', 'refreshToken', 'h.p.s', { httpOnly: true, secure: true, sameSite: 'lax', path: '/api/v1/auth/refresh', maxAge: 604800000 }],
  ['xsrf-dev', 'XSRF-TOKEN', X, { httpOnly: false, secure: false, sameSite: 'strict', maxAge: 604800000, path: '/' }],
  ['xsrf-prod', 'XSRF-TOKEN', X, { httpOnly: false, secure: true, sameSite: 'strict', maxAge: 604800000, path: '/' }],
  ['xoa-refresh-dev', 'refreshToken', null, { path: '/api/v1/auth/refresh', httpOnly: true, secure: false, sameSite: 'lax' }],
  ['xoa-refresh-prod', 'refreshToken', null, { path: '/api/v1/auth/refresh', httpOnly: true, secure: true, sameSite: 'lax' }],
  ['xoa-xsrf', 'XSRF-TOKEN', null, { path: '/' }],
  ['xoa-co-max-age', 'a', null, { path: '/x', maxAge: 1000, httpOnly: true }],
  ['xoa-khong-path', 'a', null, {}],
  ['mac-dinh-path', 'a', 'b', { maxAge: 1000 }],
  ['khong-max-age', 'a', 'b', { path: '/x', sameSite: 'strict' }],
  ['max-age-le', 'a', 'b', { maxAge: 1500 }],
  ['max-age-duoi-1s', 'a', 'b', { maxAge: 999 }],
  ['samesite-none', 'a', 'b', { maxAge: 1000, secure: true, sameSite: 'none' }],
  ['gia-tri-can-ma', 'a', 'a b;c,d"e%f+g=h/i?j\\k' + String.fromCodePoint(0xe9, 0x1f600), { maxAge: 1000 }],
  ['gia-tri-giu', 'a', "AZaz09-_.!~*'()", { maxAge: 1000 }],
  ['gia-tri-rong', 'a', '', { maxAge: 1000 }],
];
const MOC_DAT = [DONG_HO, 1791129491999, 1791129492000, 0, 1];
for (const [id, ten, giaTri, tuyChon] of CA_DAT) {
  const moc = id === 'max-age-le' || id === 'max-age-duoi-1s' ? MOC_DAT : [DONG_HO];
  for (const nowMs of moc) {
    const res = resExpress();
    Date.now = () => nowMs;
    try {
      if (giaTri === null) res.clearCookie(ten, { ...tuyChon });
      else res.cookie(ten, giaTri, { ...tuyChon });
    } finally {
      Date.now = nowGoc;
    }
    const sc = dongSetCookie(res);
    kiem(sc.length === 1, `dat ${id}: ${sc.length} dòng Set-Cookie`);
    ra.push({ loai: 'dat', id: moc.length > 1 ? `${id}@${nowMs}` : id, ten, giaTri: giaTri ?? '', tuyChon, xoa: giaTri === null, nowMs, setCookie: sc[0] });
  }
}

// ─── controller: AuthController thật, refresh và logout, dev và production ───
const randomBytesGoc = crypto.randomBytes;
const XSRF_GIA = 'ab'.repeat(32);
const chayController = async (id, nodeEnv, hanhDong) => {
  const nodeEnvGoc = process.env.NODE_ENV;
  const moc = [1791129491999, 1791129492000, 1791129492001];
  const docDongHo = [];
  const res = resExpress();
  const authServ = {
    refreshTokens: async () => ({ accessToken: 'a.c.c', refreshToken: 'h.p.s', permissions: [] }),
    logout: async () => {},
  };
  const ctl = new AuthController(authServ, new CsrfService(), {});
  process.env.NODE_ENV = nodeEnv;
  crypto.randomBytes = (n) => Buffer.alloc(n, 0xab);
  Date.now = () => { const v = moc[docDongHo.length]; docDongHo.push(v); return v; };
  try {
    if (hanhDong === 'refresh') await ctl.refreshTokens({ cookies: { refreshToken: 'cu' } }, res);
    else await ctl.logout({ user: { id: 'u', sid: 's', exp: 1 } }, res);
  } finally {
    Date.now = nowGoc;
    crypto.randomBytes = randomBytesGoc;
    if (nodeEnvGoc === undefined) delete process.env.NODE_ENV;
    else process.env.NODE_ENV = nodeEnvGoc;
  }
  const sc = dongSetCookie(res);
  ra.push({ loai: 'controller', id, nodeEnv, giaTri: hanhDong === 'refresh' ? 'h.p.s' : '', xsrf: hanhDong === 'refresh' ? XSRF_GIA : '', docDongHo, setCookie: sc });
  return sc;
};
const scRefresh = await chayController('refresh-dev', 'development', 'refresh');
await chayController('refresh-prod', 'production', 'refresh');
const scLogout = await chayController('logout-dev', 'development', 'logout');
await chayController('logout-prod', 'production', 'logout');
// KS2 M4 §1.2 (Set-Cookie sống ở dev, giá trị và Expires đã che).
const che = (l) => l.replace(/^(refreshToken|XSRF-TOKEN)=[^;]+/, '$1=<v>').replace(/Expires=[^;]+ GMT/, 'Expires=<e>');
kiem(isDeepStrictEqual(scRefresh.map(che), [
  'refreshToken=<v>; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=<e>; HttpOnly; SameSite=Lax',
  'XSRF-TOKEN=<v>; Max-Age=604800; Path=/; Expires=<e>; SameSite=Strict',
]), `KS2 M4 §1.2: Set-Cookie refresh ${JSON.stringify(scRefresh.map(che))}`);
kiem(isDeepStrictEqual(scLogout, [
  'refreshToken=; Path=/api/v1/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; HttpOnly; SameSite=Lax',
  'XSRF-TOKEN=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT',
]), `KS2 M4 §1.2: Set-Cookie logout ${JSON.stringify(scLogout)}`);

// ─── than: TransformInterceptor trên handler trả undefined ───
const interceptor = new TransformInterceptor(new Reflector());
const chayThan = async (id, handler) => {
  const ctx = { getHandler: () => handler, getClass: () => AuthController };
  const v = await lastValueFrom(interceptor.intercept(ctx, { handle: () => of(undefined) }));
  ra.push({ loai: 'than', id, msg: v.msg, than: JSON.stringify(v) });
};
await chayThan('logout', AuthController.prototype.logout);
await chayThan('khong-response-message', function khongNhan() {});

if (loi.length) {
  for (const l of loi) console.error('LỖI:', l);
  process.exit(1);
}
const dem = {};
for (const d of ra.slice(1)) dem[d.loai] = (dem[d.loai] ?? 0) + 1;
const noiDung = ra.map((d) => JSON.stringify(d)).join('\n') + '\n';
console.log(`p-cookie: ${ra.length} dòng (${Object.entries(dem).map(([k, v]) => `${k} ${v}`).join(', ')}); tự kiểm xanh`);
if (GHI) {
  fs.mkdirSync(path.dirname(DICH), { recursive: true });
  fs.writeFileSync(DICH, noiDung);
  console.log('ghi', path.relative(REPO_GO, DICH));
}
