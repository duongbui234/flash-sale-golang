#!/usr/bin/env node
// scripts/probe/p-jwt-verify.mjs
//
// SP2 lát 2a, Task 4 (spec SP2 §4.1 "Verify refresh", "Ký trùng byte"; §4.2
// ID-028; §10.1 dòng `jsonwebtoken.verify` và "ký trùng byte"; A33, A39, A40;
// KS2 M2 §1, §3.3, PT-C5, DN-C5, KC-K4): code THẬT của NestJS làm gì với một
// refresh token, và ký ra byte nào?
//   - loai "verify": AuthService.refreshTokens THẬT của dist (auth.service.ts:
//     158-175) với JwtService THẬT của @nestjs/jwt 11.0.2 (jsonwebtoken 9.0.3,
//     jws 4.0.1, jwa 2.0.1) xếp token vào một trong ba lớp:
//       hong     — verifyAsync ném (mọi lỗi của jsonwebtoken, kể cả TypeError
//                  khi payload là null) ⇒ Nest trả 500 (NB-033);
//       sai-loai — verify qua nhưng tokenType !== 'refresh' ⇒ 401 "Refresh
//                  token không hợp lệ";
//       hop-le   — tới được lệnh Redis đầu tiên (GET session:<sid>).
//     Probe chạy CẢ jwtService.verifyAsync trực tiếp lẫn refreshTokens và đòi
//     hai đường cùng lớp. Ca hop-le ghi typeof và giá trị của payload.sub,
//     payload.sid cùng hai key Redis mà Nest ghép từ chúng (`session:${sid}`,
//     `user_sessions:${user_id}` của revokeSession) — ID-028.
//   - loai "ky": AuthService.generateTokens THẬT (auth.service.ts:199-208) với
//     Date.now cố định: header, payload và sha256 của access, refresh token.
//     internal/platform/authn (KyAccess, KyRefresh) phải ra trùng byte.
// Không nối Redis, Postgres hay Nest thật nào (Redis, Prisma, Authz, Audit
// giả).
//
// Không ghi token thô (spec SP2 §10.1, A42): mỗi dòng ghi phần dựng lại được
// — header và payload (văn bản; dạng hex khi không phải UTF-8 hợp lệ), nhãn
// khoá ký, alg của chữ ký, cách làm hỏng — và sha256 của token Node đã xử lý.
// Test Go dựng lại token bằng testauth.KyTho, kiểm sha256, rồi mới gọi
// DocRefresh. Khoá chỉ là secret CI công khai (.github/workflows/ci.yml) và
// một chuỗi thử; không bao giờ secret dev.
//
// Dòng 1: {"_dau":{"node","script","ghiChu"}} (hợp đồng 2a). Mỗi dòng sau:
//   {"loai":"verify","ten","dongHoMs","khoa","alg","header"|"headerHex",
//    "payload"|"payloadHex","lamHong","sha256","ketQua","loiNode"?,
//    "kieuSub"?,"sub"?,"kieuSid"?,"sid"?,"khoaNest"?}
//   hoặc {"loai":"verify","ten","dongHoMs","tho","sha256","ketQua","loiNode"}
//     cho chuỗi không dựng từ phần (cookie rác);
//   {"loai":"ky","ten","dongHoMs","sub","role","sid","ascii",
//    "access":{"header","payload","sha256"},"refresh":{…}}.
// sub, sid của dòng verify hop-le: giá trị JS của payload.sub, payload.sid
// (vắng khi undefined), kieuSub, kieuSid là typeof; khoaNest: hai key Redis Nest
// ghép từ chúng. ascii của dòng ky: sub, role, sid toàn ASCII in được, không
// <, >, & (testauth, vốn dùng json.Marshal, phải ra trùng byte).
// khoa: "ci-access" (JWT_SECRET của CI), "ci-refresh" (JWT_REFRESH_SECRET của
// CI; Nest verify bằng khoá này), "khac" (chuỗi thử). alg: thuật toán HMAC
// của chữ ký ("none": chữ ký rỗng), độc lập với "alg" ghi trong header.
// lamHong (làm trên chuỗi token đã ký; test Go làm y hệt):
//   bo-chu-ky               bỏ phần chữ ký, giữ dấu chấm cuối;
//   doi-chu-ky              ký tự đầu của chữ ký: 'A' thành 'B', khác thành 'A';
//   them-dau-cham           thêm "." cuối (4 phần);
//   them-dem                thêm "=" cuối;
//   them-xuong-dong         thêm "\n" cuối;
//   dau-cach-dau            thêm " " đầu;
//   them-A-header-ky-lai    đoạn header thêm "A" cuối rồi ký lại (cùng alg, khoá);
//   them-A-payload-ky-lai   như trên với đoạn payload;
//   bit-thua-payload-ky-lai bật mọi bit thừa của ký tự cuối đoạn payload (độ dài
//                           mod 4 là 2 hay 3) rồi ký lại.
//
// Tất định: không ngẫu nhiên, không ghi đường dẫn máy.
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules; Node
// v24.15.0):
//   node scripts/probe/p-jwt-verify.mjs          # in tóm tắt, kiểm kỳ vọng
//   node scripts/probe/p-jwt-verify.mjs --ghi    # + ghi internal/platform/authn/testdata/jwt-verify.jsonl
// Ca nào lệch kỳ vọng ghi trong probe, hay hai đường xếp lớp khác nhau ⇒ exit 1.
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) {
  console.error(`p-jwt-verify: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(1);
}

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const TESTDATA = path.join(REPO_GO, 'internal', 'platform', 'authn', 'testdata', 'jwt-verify.jsonl');
const GHI = process.argv.slice(2).includes('--ghi');

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { JwtService } = req('@nestjs/jwt');
const { HttpException, UnauthorizedException, Logger } = req('@nestjs/common');
const { AuthService } = req(path.join(NEST_BACKEND, 'dist', 'modules/auth/auth.service.js'));
Logger.overrideLogger(false);

// Phiên bản đã khảo sát (KS2 M2 §1.1); khác thì bảng phân loại phải đo lại.
const reqJwt = createRequire(req.resolve('@nestjs/jwt'));
const phienBan = {
  '@nestjs/jwt': req('@nestjs/jwt/package.json').version,
  jsonwebtoken: reqJwt('jsonwebtoken/package.json').version,
};
if (phienBan['@nestjs/jwt'] !== '11.0.2' || phienBan.jsonwebtoken !== '9.0.3') {
  console.error('p-jwt-verify: phiên bản thư viện khác bản đã khảo sát', JSON.stringify(phienBan));
  process.exit(1);
}

const KHOA = { 'ci-access': 'ci-secret', 'ci-refresh': 'ci-refresh-secret', khac: 'khoa-khac-chi-de-thu' };

// Đồng hồ: Date.now trả NOW (mili giây); mọi lần đọc đếm vào soLanDoc.
let NOW = 0;
let soLanDoc = 0;
Date.now = () => {
  soLanDoc++;
  return NOW;
};

// JwtService như JwtConfigModule (core/jwt/jwt-config.module.ts): secret =
// JWT_SECRET, signOptions.expiresIn = JWT_ACCESS_EXP (vắng ở CI). Lời ký nào
// của AuthService cũng truyền expiresIn riêng nên giá trị này không đổi byte.
const jwt = new JwtService({ secret: KHOA['ci-access'], signOptions: { expiresIn: undefined } });
const config = {
  get: () => undefined,
  getOrThrow: (k) => {
    if (k !== 'JWT_REFRESH_SECRET') throw new Error(`config giả: thiếu ${k}`);
    return KHOA['ci-refresh'];
  },
};

// Redis giả cho refreshTokens: GET session ⇒ null, nên Nest chạy revokeSession
// (DEL, ZREM…); ZREM ném DUNG. Hai key đầu tiên Nest ghép là bằng chứng ID-028.
const DUNG = new Error('dừng ở lệnh Redis đầu tiên');
let khoaNest = [];
const redisVerify = {
  getClient: () => ({
    get: async (k) => {
      khoaNest.push(k);
      return null;
    },
    del: async () => 0,
    zrem: async (k) => {
      khoaNest.push(k);
      throw DUNG;
    },
  }),
};
const auditGia = { log: () => {} };
const svcVerify = new AuthService({}, jwt, redisVerify, {}, auditGia, config, { disconnectSession() {} }); // 475ac71: RealtimeSessionRegistry

// Redis giả cho generateTokens (loai "ky"): GET ⇒ null, ghi ⇒ OK.
const redisKy = {
  getClient: () => ({
    get: async () => null,
    set: async () => 'OK',
    zadd: async () => 1,
    zcard: async () => 1,
  }),
};
const authzGia = { getPermissionsForRole: async () => [] };
const svcKy = new AuthService({}, jwt, redisKy, authzGia, auditGia, config, { disconnectSession() {} });

const sha256 = (s) => crypto.createHash('sha256').update(s).digest('hex');
const b64url = (buf) => Buffer.from(buf).toString('base64url');
const HMAC = { HS256: 'sha256', HS384: 'sha384', HS512: 'sha512' };
const chuKy = (alg, khoa, vao) => {
  if (alg === 'none') return '';
  return crypto.createHmac(HMAC[alg], KHOA[khoa]).update(vao).digest('base64url');
};
// kyTho: như testauth.KyTho của Go — byte header/payload cho sẵn, alg là thuật
// toán của chữ ký (không đọc từ header).
const kyTho = (alg, khoa, h, p) => {
  const vao = b64url(h) + '.' + b64url(p);
  return vao + '.' + chuKy(alg, khoa, vao);
};

const BANG_B64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_';
const lamHong = (tok, ten, alg, khoa) => {
  const [h, p, s] = tok.split('.');
  switch (ten) {
    case '':
      return tok;
    case 'bo-chu-ky':
      return `${h}.${p}.`;
    case 'doi-chu-ky':
      return `${h}.${p}.${s[0] === 'A' ? 'B' : 'A'}${s.slice(1)}`;
    case 'them-dau-cham':
      return tok + '.';
    case 'them-dem':
      return tok + '=';
    case 'them-xuong-dong':
      return tok + '\n';
    case 'dau-cach-dau':
      return ' ' + tok;
    case 'them-A-header-ky-lai':
      return `${h}A.${p}.${chuKy(alg, khoa, `${h}A.${p}`)}`;
    case 'them-A-payload-ky-lai':
      return `${h}.${p}A.${chuKy(alg, khoa, `${h}.${p}A`)}`;
    case 'bit-thua-payload-ky-lai': {
      const du = p.length % 4;
      if (du !== 2 && du !== 3) throw new Error(`bit-thua: độ dài đoạn payload mod 4 = ${du}`);
      const thua = du === 2 ? 4 : 2;
      const v = BANG_B64.indexOf(p[p.length - 1]) | ((1 << thua) - 1);
      const p2 = p.slice(0, -1) + BANG_B64[v];
      return `${h}.${p2}.${chuKy(alg, khoa, `${h}.${p2}`)}`;
    }
  }
  throw new Error(`lamHong lạ: ${ten}`);
};

// ---- Ca verify ----
// Đồng hồ gốc 2026-10-01T00:00:00.123Z: floor(Date.now()/1000) = G.
const GOC_MS = Date.UTC(2026, 9, 1, 0, 0, 0, 123);
const G = Math.floor(GOC_MS / 1000);
const SUB = '019ea7e7-0000-7000-8000-00000000c1c1';
const SID = '0199f000-0000-4000-8000-0000000000a1';
const HDR = '{"alg":"HS256","typ":"JWT"}';
const J = (o) => JSON.stringify(o);
// payload refresh chuẩn: đúng thứ tự key của Nest, iat = G, exp = G + 7 ngày.
const pr = (them = {}) => J({ sub: SUB, sid: SID, tokenType: 'refresh', iat: G, exp: G + 604800, ...them });
// BS: một dấu gạch chéo ngược — dựng escape JSON (BS + 'u0074'…) lúc chạy.
// C(...): chuỗi từ mã UTF-16 (ký tự điều khiển, U+2028, U+2029).
const BS = '\\';
const C = (...ma) => String.fromCharCode(...ma);
// byte(...): payload/header dạng byte (không phải UTF-8 hợp lệ).
const byte = (...phan) => Buffer.concat(phan.map((x) => (typeof x === 'string' ? Buffer.from(x, 'utf8') : Buffer.from(x))));
// duBa(k): payload refresh chuẩn thêm field "x" ngắn nhất để số byte chia 3 dư k
// (dư 0: đoạn base64url dài bội của 4; dư 1, 2: ký tự cuối có 4, 2 bit thừa).
const duBa = (k) => {
  for (let n = 1; ; n++) {
    const s = pr({ x: 'a'.repeat(n) });
    if (Buffer.byteLength(s) % 3 === k) return s;
  }
};

const CA = [
  // ── hợp lệ: ba thuật toán HMAC, không exp ──
  { ten: 'hop-le-hs256', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-hs384', alg: 'HS384', h: '{"alg":"HS384","typ":"JWT"}', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-hs512', alg: 'HS512', h: '{"alg":"HS512","typ":"JWT"}', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-khong-exp', p: J({ sub: SUB, sid: SID, tokenType: 'refresh', iat: G }), mong: 'hop-le' },
  { ten: 'hop-le-header-khong-typ', h: '{"alg":"HS256"}', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-header-dao-thu-tu', h: '{"typ":"JWT","alg":"HS256"}', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-header-co-kid', h: '{"alg":"HS256","typ":"JWT","kid":"k1"}', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-header-alg-trung-key', h: '{"alg":"none","alg":"HS256","typ":"JWT"}', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-header-typ-escape', h: '{"alg":"HS256","typ":"' + BS + 'u004aWT"}', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-header-khoang-trang', h: '\n {"alg":"HS256","typ":"JWT"} \t', p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-header-byte-latin1', h: byte('{"alg":"HS256","typ":"JWT","x":"', [0xe9, 0xff], '"}'), p: pr(), mong: 'hop-le' },
  { ten: 'hop-le-header-utf8-doc-latin1', h: '{"alg":"HS256","typ":"JWT","x":"Đỗ"}', p: pr(), mong: 'hop-le' },

  // ── tokenType khác 'refresh' ⇒ 401 ──
  { ten: 'sai-loai-access', p: pr({ tokenType: 'access' }), mong: 'sai-loai' },
  { ten: 'sai-loai-hs512-access', alg: 'HS512', h: '{"alg":"HS512","typ":"JWT"}', p: pr({ tokenType: 'access' }), mong: 'sai-loai' },
  { ten: 'sai-loai-REFRESH', p: pr({ tokenType: 'REFRESH' }), mong: 'sai-loai' },
  { ten: 'sai-loai-thieu-tokenType', p: J({ sub: SUB, sid: SID, iat: G, exp: G + 604800 }), mong: 'sai-loai' },
  { ten: 'sai-loai-tokenType-null', p: pr({ tokenType: null }), mong: 'sai-loai' },
  { ten: 'sai-loai-tokenType-mang', p: pr({ tokenType: ['refresh'] }), mong: 'sai-loai' },
  { ten: 'sai-loai-tokenType-nul-cuoi', p: pr({ tokenType: 'refresh' + C(0) }), mong: 'sai-loai' },
  { ten: 'sai-loai-khong-exp-access', p: J({ sub: SUB, sid: SID, tokenType: 'access', iat: G }), mong: 'sai-loai' },
  { ten: 'hop-le-tokenType-trung-key', p: `{"sub":"${SUB}","sid":"${SID}","tokenType":"access","tokenType":"refresh"}`, mong: 'hop-le' },
  { ten: 'hop-le-key-escape', p: `{"sub":"${SUB}","${BS}u0073id":"${SID}","${BS}u0074okenType":"refresh"}`, mong: 'hop-le' },
  { ten: 'sai-loai-proto', p: J({ sub: SUB, sid: SID }).replace(/}$/, ',"__proto__":{"tokenType":"refresh"}}'), mong: 'sai-loai' },

  // ── payload không phải object ──
  { ten: 'hong-payload-null', p: 'null', mong: 'hong' },
  { ten: 'sai-loai-payload-mang', p: '[1,2]', mong: 'sai-loai' },
  { ten: 'sai-loai-payload-mang-rong', p: '[]', mong: 'sai-loai' },
  { ten: 'sai-loai-payload-chuoi', p: '"abc"', mong: 'sai-loai' },
  { ten: 'sai-loai-payload-chuoi-rong', p: '""', mong: 'sai-loai' },
  { ten: 'sai-loai-payload-so', p: '5', mong: 'sai-loai' },
  { ten: 'sai-loai-payload-0', p: '0', mong: 'sai-loai' },
  { ten: 'sai-loai-payload-true', p: 'true', mong: 'sai-loai' },
  { ten: 'sai-loai-payload-false', p: 'false', mong: 'sai-loai' },
  { ten: 'hop-le-payload-chuoi-chua-object', p: J(pr()), mong: 'hop-le' },
  { ten: 'sai-loai-payload-chuoi-chua-null', p: J('null'), mong: 'sai-loai' },
  { ten: 'sai-loai-payload-chuoi-chua-mang', p: J('[1]'), mong: 'sai-loai' },
  { ten: 'sai-loai-payload-chuoi-chua-chuoi', p: J('"x"'), mong: 'sai-loai' },
  { ten: 'hong-payload-khong-phai-json', p: 'abc', mong: 'hong' },
  { ten: 'hong-payload-bom', p: byte([0xef, 0xbb, 0xbf], pr()), mong: 'hong' },
  { ten: 'hong-payload-rac-sau-json', p: pr() + 'x', mong: 'hong' },
  { ten: 'hop-le-payload-khoang-trang', p: ' \n' + pr() + '\r\t', mong: 'hop-le' },
  { ten: 'hop-le-khoang-trang-trong-object', p: `{ "sub" : "${SUB}" ,\n"sid":\t"${SID}", "tokenType" : "refresh" , "nbf" :\r\n${G} , "exp" : ${G + 1} }`, mong: 'hop-le' },
  { ten: 'hong-khoang-trang-trong-object-het-han', p: `{ "sub" : "${SUB}", "sid" : "${SID}", "tokenType" : "refresh", "exp" :\n ${G} }`, mong: 'hong' },
  // header không typ "JWT": payload là chuỗi thô, decode.js thử JSON.parse
  { ten: 'sai-loai-khong-typ-payload-rac', h: '{"alg":"HS256"}', p: 'abc', mong: 'sai-loai' },
  { ten: 'sai-loai-khong-typ-payload-null', h: '{"alg":"HS256"}', p: 'null', mong: 'sai-loai' },
  { ten: 'sai-loai-typ-thuong-payload-rac', h: '{"alg":"HS256","typ":"jwt"}', p: 'abc', mong: 'sai-loai' },
  { ten: 'sai-loai-khong-typ-payload-bom', h: '{"alg":"HS256"}', p: byte([0xef, 0xbb, 0xbf], pr()), mong: 'sai-loai' },
  { ten: 'sai-loai-khong-typ-payload-mang', h: '{"alg":"HS256"}', p: '[1]', mong: 'sai-loai' },
  { ten: 'sai-loai-khong-typ-payload-chuoi-json', h: '{"alg":"HS256"}', p: J(pr()), mong: 'sai-loai' },

  // ── exp, nbf, iat ──
  { ten: 'hong-het-han', p: pr({ exp: G - 1 }), mong: 'hong' },
  { ten: 'hong-exp-bang-now', p: pr({ exp: G }), mong: 'hong' },
  { ten: 'hop-le-exp-now-cong-1', p: pr({ exp: G + 1 }), mong: 'hop-le' },
  { ten: 'hop-le-exp-le-sau', p: pr({ exp: G + 0.5 }), mong: 'hop-le' },
  { ten: 'hong-exp-le-truoc', p: pr({ exp: G - 0.5 }), mong: 'hong' },
  { ten: 'hop-le-exp-bien-999', dongHo: (G + 1) * 1000 - 1, p: pr({ exp: G + 1 }), mong: 'hop-le' },
  { ten: 'hong-exp-bien-000', dongHo: (G + 1) * 1000, p: pr({ exp: G + 1 }), mong: 'hong' },
  { ten: 'hong-het-han-tokenType-access', alg: 'HS512', h: '{"alg":"HS512","typ":"JWT"}', p: pr({ tokenType: 'access', exp: G - 10 }), mong: 'hong' },
  { ten: 'hong-exp-chuoi', p: pr({ exp: '9999999999' }), mong: 'hong' },
  { ten: 'hong-exp-null', p: pr({ exp: null }), mong: 'hong' },
  { ten: 'hong-exp-true', p: pr({ exp: true }), mong: 'hong' },
  { ten: 'hong-exp-object', p: pr({ exp: {} }), mong: 'hong' },
  { ten: 'hop-le-exp-vo-cuc', p: pr().replace(/"exp":\d+/, '"exp":1e400'), mong: 'hop-le' },
  { ten: 'hong-exp-am-vo-cuc', p: pr().replace(/"exp":\d+/, '"exp":-1e400'), mong: 'hong' },
  { ten: 'hop-le-exp-1e21', p: pr().replace(/"exp":\d+/, '"exp":1e21'), mong: 'hop-le' },
  { ten: 'hong-exp-0', p: pr({ exp: 0 }), mong: 'hong' },
  { ten: 'hop-le-exp-trung-key', p: pr().replace('"iat"', '"exp":"x","iat"'), mong: 'hop-le' },
  { ten: 'hong-nbf-tuong-lai', p: pr({ nbf: G + 1 }), mong: 'hong' },
  { ten: 'hong-nbf-le-tuong-lai', p: pr({ nbf: G + 0.5 }), mong: 'hong' },
  { ten: 'hop-le-nbf-bang-now', p: pr({ nbf: G }), mong: 'hop-le' },
  { ten: 'hop-le-nbf-qua-khu', p: pr({ nbf: G - 100 }), mong: 'hop-le' },
  { ten: 'hong-nbf-chuoi', p: pr({ nbf: '0' }), mong: 'hong' },
  { ten: 'hong-nbf-null', p: pr({ nbf: null }), mong: 'hong' },
  { ten: 'hong-nbf-vo-cuc', p: pr({ nbf: 0 }).replace('"nbf":0', '"nbf":1e400'), mong: 'hong' },
  { ten: 'hop-le-nbf-am-vo-cuc', p: pr({ nbf: 0 }).replace('"nbf":0', '"nbf":-1e400'), mong: 'hop-le' },
  { ten: 'hong-nbf-truoc-exp-sau', p: pr({ nbf: 'x', exp: 'y' }), mong: 'hong' },
  { ten: 'hop-le-iat-chuoi', p: pr({ iat: 'abc' }), mong: 'hop-le' },
  { ten: 'hop-le-iat-null', p: pr({ iat: null }), mong: 'hop-le' },
  { ten: 'hop-le-iat-tuong-lai', p: pr({ iat: G + 100000 }), mong: 'hop-le' },

  // ── sub, sid lạ (ID-028: Nest ghép thẳng vào key Redis) ──
  { ten: 'hop-le-thieu-sid', p: J({ sub: SUB, tokenType: 'refresh', iat: G, exp: G + 604800 }), mong: 'hop-le' },
  { ten: 'hop-le-thieu-sub', p: J({ sid: SID, tokenType: 'refresh', iat: G, exp: G + 604800 }), mong: 'hop-le' },
  { ten: 'hop-le-sid-rong', p: pr({ sid: '' }), mong: 'hop-le' },
  { ten: 'hop-le-sub-rong', p: pr({ sub: '' }), mong: 'hop-le' },
  { ten: 'hop-le-sid-so', p: pr({ sid: 5 }), mong: 'hop-le' },
  { ten: 'hop-le-sid-null', p: pr({ sid: null }), mong: 'hop-le' },
  { ten: 'hop-le-sub-object', p: pr({ sub: { a: 1 } }), mong: 'hop-le' },
  { ten: 'hop-le-sub-mang', p: pr({ sub: [1, 2] }), mong: 'hop-le' },
  { ten: 'hop-le-sid-true', p: pr({ sid: true }), mong: 'hop-le' },
  { ten: 'hop-le-sid-chu-undefined', p: pr({ sid: 'undefined' }), mong: 'hop-le' },
  { ten: 'hop-le-sid-ky-tu-dac-biet', p: pr({ sid: 'a<b>&"\\' + C(0x2028, 0x2029) + '/é😀' }), mong: 'hop-le' },
  { ten: 'hop-le-sid-surrogate-le', p: pr({ sid: 'x' }).replace('"sid":"x"', '"sid":"a' + BS + 'ud800b"'), mong: 'hop-le' },
  { ten: 'hop-le-sub-utf8-hong', p: byte('{"sub":"a', [0xe2, 0x82], 'A', [0xff], 'b', [0xf0, 0x9f, 0x98], `","sid":"${SID}","tokenType":"refresh"}`), mong: 'hop-le' },

  // ── chữ ký, alg, khoá ──
  { ten: 'hong-access-lam-cookie', khoa: 'ci-access', p: J({ sub: SUB, role: 'USER', sid: SID, tokenType: 'access', iat: G, exp: G + 900 }), mong: 'hong' },
  { ten: 'hong-refresh-ky-khoa-access', khoa: 'ci-access', p: pr(), mong: 'hong' },
  { ten: 'hong-khoa-khac', khoa: 'khac', p: pr(), mong: 'hong' },
  { ten: 'hong-alg-none', alg: 'none', h: '{"alg":"none","typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-alg-none-co-chu-ky', h: '{"alg":"none","typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-alg-RS256', h: '{"alg":"RS256","typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-alg-ES256', h: '{"alg":"ES256","typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-alg-thuong', h: '{"alg":"hs256","typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-alg-co-cach', h: '{"alg":"HS256 ","typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-alg-mang', h: '{"alg":["HS256"],"typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-thieu-alg', h: '{"typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-header-hs512-chu-ky-hs256', h: '{"alg":"HS512","typ":"JWT"}', p: pr(), mong: 'hong' },
  { ten: 'hong-header-hs256-chu-ky-hs384', alg: 'HS384', p: pr(), mong: 'hong' },
  { ten: 'hong-header-0', h: '0', p: pr(), mong: 'hong' },
  { ten: 'hong-header-1', h: '1', p: pr(), mong: 'hong' },
  { ten: 'hong-header-null', h: 'null', p: pr(), mong: 'hong' },
  { ten: 'hong-header-chuoi', h: '"HS256"', p: pr(), mong: 'hong' },
  { ten: 'hong-header-mang', h: '[]', p: pr(), mong: 'hong' },
  { ten: 'hong-header-khong-phai-json', h: 'abc', p: pr(), mong: 'hong' },
  { ten: 'hong-header-bom', h: byte([0xef, 0xbb, 0xbf], HDR), p: pr(), mong: 'hong' },
  { ten: 'hong-header-rac-sau', h: HDR + 'x', p: pr(), mong: 'hong' },
  { ten: 'hong-header-ky-tu-dieu-khien', h: byte('{"alg":"HS256","typ":"JWT","x":"', [0x01], '"}'), p: pr(), mong: 'hong' },
  { ten: 'hong-header-byte-80-ngoai-chuoi', h: byte('{"alg":"HS256","typ":"JWT"}', [0x80]), p: pr(), mong: 'hong' },

  // ── làm hỏng chuỗi token đã ký ──
  { ten: 'hong-bo-chu-ky', p: pr(), lam: 'bo-chu-ky', mong: 'hong' },
  { ten: 'hong-doi-chu-ky', p: pr(), lam: 'doi-chu-ky', mong: 'hong' },
  { ten: 'hong-them-dau-cham', p: pr(), lam: 'them-dau-cham', mong: 'hong' },
  { ten: 'hong-them-dem', p: pr(), lam: 'them-dem', mong: 'hong' },
  { ten: 'hong-them-xuong-dong', p: pr(), lam: 'them-xuong-dong', mong: 'hong' },
  { ten: 'hong-dau-cach-dau', p: pr(), lam: 'dau-cach-dau', mong: 'hong' },
  { ten: 'hop-le-them-A-header-ky-lai', p: pr(), lam: 'them-A-header-ky-lai', mong: 'hop-le' },
  { ten: 'hop-le-them-A-payload-du-0-ky-lai', p: duBa(0), lam: 'them-A-payload-ky-lai', mong: 'hop-le' },
  { ten: 'hong-them-A-payload-du-1-ky-lai', p: duBa(1), lam: 'them-A-payload-ky-lai', mong: 'hong' },
  { ten: 'hop-le-bit-thua-payload-du-1-ky-lai', p: duBa(1), lam: 'bit-thua-payload-ky-lai', mong: 'hop-le' },
  { ten: 'hop-le-bit-thua-payload-du-2-ky-lai-hs512', alg: 'HS512', h: '{"alg":"HS512","typ":"JWT"}', p: duBa(2), lam: 'bit-thua-payload-ky-lai', mong: 'hop-le' },

  // ── chuỗi không dựng từ phần (cookie rác) ──
  { ten: 'hong-rac-abc', tho: 'abc', mong: 'hong' },
  { ten: 'hong-rac-a.b.c', tho: 'a.b.c', mong: 'hong' },
  { ten: 'hong-rac-a.b', tho: 'a.b', mong: 'hong' },
  { ten: 'hong-rac-a.b.c.d', tho: 'a.b.c.d', mong: 'hong' },
  { ten: 'hong-rac-hai-cham', tho: '..', mong: 'hong' },
  { ten: 'hong-rac-rong', tho: '', mong: 'hong' },
  { ten: 'hong-rac-j-object', tho: 'j:{}', mong: 'hong' },
  { ten: 'hong-rac-header-rong-object', tho: 'e30.e30.c2ln', mong: 'hong' },
  { ten: 'hong-rac-ky-tu-ngoai-bang', tho: 'e30.e30*.c2ln', mong: 'hong' },
  { ten: 'hong-rac-base64-chuan', tho: 'e30+.e30/.c2ln', mong: 'hong' },
];

// ---- Ca ký (generateTokens) ----
const CA_KY = [
  // đúng đầu vào của KS2 nest-offline.cjs mục 1 (login 2026-10-01T00:00:00.123Z):
  // sha256[:12] access 2b36626cd9e8, refresh d22846fbcfa4 trong nest-offline.out
  { ten: 'ks2-nest-offline-login', dongHo: GOC_MS, sub: SUB, role: 'USER', sid: SID },
  { ten: 'bien-giay-999', dongHo: (G + 1) * 1000 - 1, sub: SUB, role: 'USER', sid: SID },
  { ten: 'bien-giay-000', dongHo: (G + 1) * 1000, sub: SUB, role: 'USER', sid: SID },
  { ten: 'seller', dongHo: GOC_MS + 3600000, sub: '019ea7e7-1111-7000-8000-000000000002', role: 'SELLER', sid: '3f1c2b8e-9d4a-4c6b-8e2f-0a1b2c3d4e5f' },
  { ten: 'admin', dongHo: GOC_MS + 86400000, sub: '5b2c0000-0000-7000-8000-000000000a01', role: 'ADMIN', sid: 'b3a2c1d0-1e2f-4a5b-9c8d-7e6f5a4b3c2d' },
  { ten: 'nam-2001', dongHo: 999999999999, sub: SUB, role: 'USER', sid: SID },
  { ten: 'ky-tu-dac-biet', dongHo: GOC_MS, sub: 'a<b>&c"d\\e' + C(0x2028) + 'f' + C(0x2029) + 'g' + C(1) + 'h' + C(0x7f) + 'Đỗ😀/', role: 'R<&>', sid: 's/1' + C(8) },
];

const ascii = (...s) => s.every((x) => /^[\x20-\x7e]*$/.test(x) && !/[<>&]/.test(x));
const phan = (tok) => {
  const [h, p] = tok.split('.');
  return { header: Buffer.from(h, 'base64url').toString('utf8'), payload: Buffer.from(p, 'base64url').toString('utf8'), sha256: sha256(tok) };
};
const laUTF8 = (buf) => Buffer.from(buf.toString('utf8'), 'utf8').equals(buf);
const ghiPhan = (dong, ten, buf) => {
  if (laUTF8(buf)) dong[ten] = buf.toString('utf8');
  else dong[ten + 'Hex'] = buf.toString('hex');
};

async function xepLop(tok) {
  // Đường 1: jwtService.verifyAsync như auth.service.ts:161-163, rồi :164.
  let lop1;
  let payload;
  let loi;
  try {
    payload = await jwt.verifyAsync(tok, { secret: KHOA['ci-refresh'] });
    lop1 = payload.tokenType !== 'refresh' ? 'sai-loai' : 'hop-le';
  } catch (e) {
    lop1 = 'hong';
    loi = `${e.name}: ${e.message}`;
  }
  // Đường 2: refreshTokens THẬT.
  khoaNest = [];
  let lop2;
  try {
    await svcVerify.refreshTokens(tok);
    lop2 = 'khong-dung';
  } catch (e) {
    if (e === DUNG) lop2 = 'hop-le';
    else if (e instanceof UnauthorizedException && e.message === 'Refresh token không hợp lệ' && khoaNest.length === 0) lop2 = 'sai-loai';
    else if (!(e instanceof HttpException) && khoaNest.length === 0) lop2 = 'hong';
    else lop2 = `la: ${e.name}: ${e.message}`;
  }
  return { lop1, lop2, payload, loi, khoa: khoaNest.slice() };
}

const dongRa = [{ _dau: { node: NODE_CAN, script: 'scripts/probe/p-jwt-verify.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
const lech = [];
const dem = { 'hop-le': 0, 'sai-loai': 0, hong: 0 };
const daTen = new Set();

for (const ca of CA) {
  if (daTen.has(ca.ten)) throw new Error(`trùng tên ca ${ca.ten}`);
  daTen.add(ca.ten);
  NOW = ca.dongHo ?? GOC_MS;
  const dong = { loai: 'verify', ten: ca.ten, dongHoMs: NOW };
  let tok;
  if (ca.tho !== undefined) {
    tok = ca.tho;
    dong.tho = ca.tho;
  } else {
    const khoa = ca.khoa ?? 'ci-refresh';
    const alg = ca.alg ?? 'HS256';
    const h = Buffer.isBuffer(ca.h) ? ca.h : Buffer.from(ca.h ?? HDR, 'utf8');
    const p = Buffer.isBuffer(ca.p) ? ca.p : Buffer.from(ca.p, 'utf8');
    dong.khoa = khoa;
    dong.alg = alg;
    ghiPhan(dong, 'header', h);
    ghiPhan(dong, 'payload', p);
    dong.lamHong = ca.lam ?? '';
    tok = lamHong(kyTho(alg, khoa, h, p), dong.lamHong, alg, khoa);
  }
  dong.sha256 = sha256(tok);
  const kq = await xepLop(tok);
  if (kq.lop1 !== kq.lop2) lech.push(`${ca.ten}: verifyAsync ⇒ ${kq.lop1}, refreshTokens ⇒ ${kq.lop2}`);
  if (kq.lop1 !== ca.mong) lech.push(`${ca.ten}: mong ${ca.mong}, Node ra ${kq.lop1}${kq.loi ? ` (${kq.loi})` : ''}`);
  dong.ketQua = kq.lop1;
  dem[kq.lop1]++;
  if (kq.loi) dong.loiNode = kq.loi;
  if (kq.lop1 === 'hop-le') {
    dong.kieuSub = typeof kq.payload.sub;
    dong.sub = kq.payload.sub;
    dong.kieuSid = typeof kq.payload.sid;
    dong.sid = kq.payload.sid;
    dong.khoaNest = kq.khoa;
  }
  dongRa.push(dong);
}

let soKy = 0;
for (const ca of CA_KY) {
  if (daTen.has(ca.ten)) throw new Error(`trùng tên ca ${ca.ten}`);
  daTen.add(ca.ten);
  NOW = ca.dongHo;
  soLanDoc = 0;
  const kq = await svcKy.generateTokens(ca.sub, ca.role, ca.sid);
  // generateTokens đọc Date.now đúng ba lần: ký access, ký refresh, mốc phiên.
  if (soLanDoc !== 3) lech.push(`${ca.ten}: generateTokens đọc Date.now ${soLanDoc} lần, muốn 3`);
  dongRa.push({
    loai: 'ky',
    ten: ca.ten,
    dongHoMs: ca.dongHo,
    sub: ca.sub,
    role: ca.role,
    sid: ca.sid,
    ascii: ascii(ca.sub, ca.role, ca.sid),
    access: phan(kq.accessToken),
    refresh: phan(kq.refreshToken),
  });
  soKy++;
  if (ca.ten === 'ks2-nest-offline-login') {
    const a = sha256(kq.accessToken).slice(0, 12);
    const r = sha256(kq.refreshToken).slice(0, 12);
    console.log(`đối chiếu KS2 nest-offline.out mục 1: access sha256[:12]=${a} (muốn 2b36626cd9e8), refresh sha256[:12]=${r} (muốn d22846fbcfa4)`);
    if (a !== '2b36626cd9e8' || r !== 'd22846fbcfa4') lech.push('ks2-nest-offline-login: sha256 khác nest-offline.out');
  }
}

console.log(`verify: ${CA.length} ca — hop-le ${dem['hop-le']}, sai-loai ${dem['sai-loai']}, hong ${dem.hong}; ky: ${soKy} ca`);
console.log(`thư viện: @nestjs/jwt ${phienBan['@nestjs/jwt']}, jsonwebtoken ${phienBan.jsonwebtoken}; Node ${process.version}`);
if (lech.length) {
  for (const l of lech) console.log('LỆCH', l);
  process.exit(1);
}
if (GHI) {
  fs.writeFileSync(TESTDATA, dongRa.map((d) => JSON.stringify(d)).join('\n') + '\n');
  console.log('ghi', path.relative(REPO_GO, TESTDATA), `(${dongRa.length} dòng)`);
}
