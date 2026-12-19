#!/usr/bin/env node
// scripts/probe/p-auth-dto.mjs
//
// SP2 lát 2b, Task 3 (spec SP2 §12.1 M5, §12.5.1, §12.8 mục 1; A30, A49;
// hợp đồng 2b §2 Task 3, §3 mục 9): với một thân request đã JSON.parse,
// ValidationPipe của Nest cho LoginDto, RegisterDto ra gì? Schema thân của
// internal/platform/jsquery (than.go, email.go) phải ra y hệt; test của nó đọc
// corpus probe này in, không chép tay giá trị kỳ vọng.
//
// Oracle chạy OFFLINE, không gọi mạng, không Redis, không DB:
//   - ValidationPipe của @nestjs/common 11.2.10 với đúng tuỳ chọn của
//     backend/src/main.ts:62-68 ({whitelist, forbidNonWhitelisted,
//     transform}), class-validator 0.14.4, class-transformer 0.5.1,
//     validator 13.15.35 — nạp từ node_modules của repo NestJS;
//   - LoginDto, RegisterDto đã build trong backend/dist (cùng bản Nest :8100);
//   - thân là văn bản JSON: chuỗi rỗng = không thân (undefined), còn lại
//     JSON.parse như body-parser (escape trong văn bản sinh surrogate lẻ);
//   - metadata như @Body() của controller: {type: 'body', metatype, data:
//     undefined}; lỗi BadRequestException ⇒ 400 với message[0] (envelope của
//     HttpExceptionFilter), RangeError hay URIError ⇒ 500.
//
// Bốn nhóm (trường `nhom`), dòng theo thứ tự _dau, dto, sau, email, dodai:
//   dto   — {"id","nhom","dto","thanB64","ketQua","msgJSON"?,"nem"?,
//           "khongTatDinh"}: dto "login" | "register"; thanB64 là base64 của
//           byte UTF-8 của văn bản JSON ("" = không thân); ketQua "qua" | "400"
//           | "500"; msgJSON = JSON.stringify(message[0]) khi 400; nem = tên lỗi
//           (RangeError, URIError) khi 500. Chạy trong tiến trình này.
//   sau   — như dto, thêm "hinh", "doSau": thân lồng sâu (hình của Task 2, ca
//           cây con bị stripProtoKeys xoá, ca cây con dưới key mà
//           class-transformer bỏ qua). MỖI ca chạy trong MỘT tiến trình con mới
//           (lạnh, `--sau-mot <id>`), tuần tự: ngưỡng RangeError phụ thuộc trạng
//           thái JIT nên tiến trình nóng không tất định. doSau là độ sâu theo
//           định nghĩa DoSau của Go (tính cả gốc, bỏ cây con mà stripProtoKeys
//           xoá). doSau ≥ T (T đọc từ do-sau-node.jsonl) thì Go 500 (ID-034):
//           ca Nest 500 tất định (4000, 50000 của hình Task 2) so như thường;
//           ca Nest có thể chưa 500 (dải T ≤ doSau mà ngưỡng Nest phụ thuộc
//           hình và JIT) ghi kết quả thật kèm khongTatDinh: true, không so.
//   email — {"id","nhom","u16","ketQua"}: isEmail(s, {}) của class-validator
//           (validator 13.15.35) trên chuỗi có các đơn vị UTF-16 u16; ketQua
//           true | false | "nem" (encodeURI ném URIError).
//   dodai — {"id","nhom","u16","doDai"}: độ dài mà validator.isLength đo (doDai
//           = k lớn nhất để minLength(s, k) của class-validator trả true).
// Ca có kỳ vọng ghi tay (bằng chứng KS2 M1 §3, spec §12.1 M5 "Node offline",
// hợp đồng 2b §3 mục 9) được đối chiếu: lệch ⇒ in LỆCH ra stderr, exit 1.
//
// Tất định: danh sách ca cố định, không ngẫu nhiên, không ghi đường dẫn máy
// hay thời gian; ký tự lạ dựng bằng mã số (String.fromCharCode), không có
// escape unicode trong mã nguồn.
//
// Chạy (từ gốc repo Go; Node v24.15.0):
//   node scripts/probe/p-auth-dto.mjs > internal/platform/jsquery/testdata/auth-dto.jsonl
//   (thống kê in ra stderr)
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NODE = 'v24.15.0';
const SCRIPT = 'scripts/probe/p-auth-dto.mjs';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const FILE = fileURLToPath(import.meta.url);
const REPO_GO = path.resolve(path.dirname(FILE), '..', '..');

if (process.version !== NODE) {
  console.error(`cần Node ${NODE}, đang chạy ${process.version}`);
  process.exit(1);
}

// T của Task 2(a) (spec §12.8 mục 1, ID-034): đọc từ dòng tomTat của
// internal/platform/jsquery/testdata/do-sau-node.jsonl (p-auth-offline.mjs --do-sau).
const T = (() => {
  const f = path.join(REPO_GO, 'internal', 'platform', 'jsquery', 'testdata', 'do-sau-node.jsonl');
  const tomTat = fs.readFileSync(f, 'utf8').split('\n').filter(Boolean).map((d) => JSON.parse(d))
    .filter((o) => o.loai === 'tomTat');
  if (tomTat.length !== 1 || !Number.isInteger(tomTat[0].T)) {
    console.error(`${f}: cần đúng một dòng tomTat có T`);
    process.exit(1);
  }
  return tomTat[0].T;
})();

// ── Nạp Nest và kiểm phiên bản ──
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
const reqCV = createRequire(fs.realpathSync(reqNest.resolve('class-validator/package.json')));
const phienBan = {
  '@nestjs/common': reqNest('@nestjs/common/package.json').version,
  'class-validator': reqNest('class-validator/package.json').version,
  'class-transformer': reqNest('class-transformer/package.json').version,
  validator: reqCV('validator/package.json').version,
};
const muonPhienBan = {
  '@nestjs/common': '11.2.10',
  'class-validator': '0.14.4',
  'class-transformer': '0.5.1',
  validator: '13.15.35',
};
for (const [ten, v] of Object.entries(muonPhienBan)) {
  if (phienBan[ten] !== v) {
    console.error(`cần ${ten} ${v}, có ${phienBan[ten]}`);
    process.exit(1);
  }
}
reqNest('reflect-metadata');
const { ValidationPipe } = reqNest('@nestjs/common');
const cv = reqNest('class-validator');
const { LoginDto } = reqNest(path.join(NEST_BACKEND, 'dist/modules/auth/dto/login.dto.js'));
const { RegisterDto } = reqNest(path.join(NEST_BACKEND, 'dist/modules/auth/dto/register.dto.js'));
// main.ts:62-68
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });
const DTO = { login: LoginDto, register: RegisterDto };

// ── Dựng chuỗi ──
const S = (...ma) => String.fromCharCode(...ma);
const J = (o) => JSON.stringify(o);
const LAP = (n, s = 'a') => s.repeat(n);
const SUR = S(0xd800); // surrogate cao lẻ
const SUR_THAP = S(0xdc00); // surrogate thấp lẻ
const EMOJI = S(0xd83d, 0xde00); // U+1F600, một cặp surrogate
const EM = 'user_049921@flashsale.com'; // email của ma trận KS2 M1 §3 (dto-offline.cjs)
const PW = 'Abcdefg1'; // mật khẩu GIẢ hợp lệ theo regex (không phải mật khẩu seed)
const MSG_PW = 'Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số';
const MSG_EMAIL_TRONG = 'Email không được để trống';
const MSG_EMAIL = 'Email không hợp lệ';
const MSG_TEN_TRONG = 'Tên không được để trống';
const MSG_TEN_CHUOI = 'name must be a string';
const P = (k) => `property ${k} should not exist`;

// Chạy ValidationPipe trên văn bản JSON than ("" = không thân).
async function chay(dto, than) {
  if (!than.isWellFormed()) throw new Error('văn bản thân có surrogate lẻ thô');
  const v = than === '' ? undefined : JSON.parse(than);
  try {
    await pipe.transform(v, { type: 'body', metatype: DTO[dto], data: undefined });
    return { ketQua: 'qua' };
  } catch (e) {
    if (typeof e?.getStatus === 'function' && e.getStatus() === 400) {
      return { ketQua: '400', msgJSON: JSON.stringify(e.getResponse().message[0]), tatCaJSON: JSON.stringify(e.getResponse().message) };
    }
    if (e instanceof RangeError || e instanceof URIError) return { ketQua: '500', nem: e.name };
    throw e;
  }
}

// Kỳ vọng ghi tay: "qua" | "500 <tên lỗi>" | "400 <msg>".
function muonCua(kq) {
  if (kq.ketQua === 'qua') return 'qua';
  if (kq.ketQua === '500') return `500 ${kq.nem}`;
  return `400 ${JSON.parse(kq.msgJSON)}`;
}

// ── Nhóm dto ──
// Mỗi ca: [slug, văn bản JSON, dto ('login' | 'register' | 'ca-hai'), kỳ vọng?].
// Kỳ vọng là chuỗi (áp cho mọi dto của ca) hay {login, register}.
const OK = `"email":"a@x.com","password":"${PW}"`; // email và mật khẩu hợp lệ
const OKR = `${OK},"name":"X"`; // thêm name cho register
const caDto = [];
const them = (slug, than, dto, muon) => caDto.push({ slug, than, dto, muon });

// (1) Ma trận KS2 M1 §3 (dang-nhap/dto-offline.cjs, dto-offline.out), đúng đầu vào.
const ks2 = [
  ['rong', J({}), MSG_EMAIL_TRONG],
  ['thieu-email', J({ password: PW }), MSG_EMAIL_TRONG],
  ['thieu-password', J({ email: EM }), MSG_PW],
  ['email-rong', J({ email: '', password: PW }), MSG_EMAIL_TRONG],
  ['email-null', J({ email: null, password: PW }), MSG_EMAIL_TRONG],
  ['email-so-123', J({ email: 123, password: PW }), MSG_EMAIL],
  ['email-mang', J({ email: [EM], password: PW }), MSG_EMAIL],
  ['email-abc', J({ email: 'abc', password: PW }), MSG_EMAIL],
  ['email-cach-dau', J({ email: ' ' + EM, password: PW }), MSG_EMAIL],
  ['email-cach-cuoi', J({ email: EM + ' ', password: PW }), MSG_EMAIL],
  ['email-hoa', J({ email: EM.toUpperCase(), password: PW }), { login: 'qua', register: MSG_TEN_TRONG }],
  ['email-unicode-local', J({ email: 'nguyễn@flashsale.com', password: PW }), { login: 'qua', register: MSG_TEN_TRONG }],
  ['email-khong-tld', J({ email: 'a@localhost', password: PW }), MSG_EMAIL],
  ['email-hai-a-cong', J({ email: 'a@@b.com', password: PW }), MSG_EMAIL],
  ['email-local-65', J({ email: LAP(65) + '@flashsale.com', password: PW }), MSG_EMAIL],
  ['password-rong', J({ email: EM, password: '' }), MSG_PW],
  ['password-null', J({ email: EM, password: null }), MSG_PW],
  ['password-so-12345678', J({ email: EM, password: 12345678 }), MSG_PW],
  ['password-ngan-ab1', J({ email: EM, password: 'Ab1' }), MSG_PW],
  ['password-7-ky-tu', J({ email: EM, password: 'Abcdef1' }), MSG_PW],
  ['password-khong-so', J({ email: EM, password: 'Abcdefgh' }), MSG_PW],
  ['password-khong-chu', J({ email: EM, password: '12345678' }), MSG_PW],
  ['password-ky-tu-thang', J({ email: EM, password: 'Abcdefg1#' }), MSG_PW],
  ['password-unicode', J({ email: EM, password: 'Mậtkhẩu123' }), MSG_PW],
  ['password-dau-cach', J({ email: EM, password: 'Abcd efg1' }), MSG_PW],
  ['password-80-ky-tu', J({ email: EM, password: 'A1' + LAP(78, 'b') }), { login: 'qua', register: MSG_TEN_TRONG }],
  ['password-dac-biet', J({ email: EM, password: 'Ab1@$!%*?&' }), { login: 'qua', register: MSG_TEN_TRONG }],
  ['key-la-foo', J({ email: EM, password: PW, foo: 1 }), P('foo')],
  ['key-name', J({ email: EM, password: PW, name: 'X' }), { login: P('name'), register: 'qua' }],
  ['hai-loi', J({ email: 'abc', password: 'Ab1' }), MSG_EMAIL],
  ['key-la-email-sai', J({ email: 'abc', password: PW, foo: 1 }), P('foo')],
  ['proto-key', `{"email":"${EM}","password":"${PW}","__proto__":{"x":1}}`, { login: 'qua', register: MSG_TEN_TRONG }],
  ['mang-rong', '[]', MSG_EMAIL_TRONG],
  ['chuoi-x', '"x"', MSG_EMAIL_TRONG],
  ['khong-than', '', MSG_EMAIL_TRONG],
];
for (const [slug, than, muon] of ks2) them('ks2-' + slug, than, 'ca-hai', muon);
const ks2Dk = [
  ['thieu-name', J({ email: EM, password: PW }), MSG_TEN_TRONG],
  ['name-rong', J({ email: EM, password: PW, name: '' }), MSG_TEN_TRONG],
  ['name-so', J({ email: EM, password: PW, name: 5 }), MSG_TEN_CHUOI],
  ['name-khoang-trang', J({ email: EM, password: PW, name: '   ' }), 'qua'],
  ['email-sai-thieu-name', J({ email: 'abc', password: PW }), MSG_EMAIL],
  ['hop-le', J({ email: EM, password: PW, name: 'X' }), 'qua'],
];
for (const [slug, than, muon] of ks2Dk) them('ks2-' + slug, than, 'register', muon);

// (2) Key đặc biệt (KS2 keys-offline.cjs, keys2-offline.cjs): 13 key miễn bị bỏ im
// lặng, key khác báo whitelist theo thứ tự Object.keys.
const khoaKs2 = [
  ['proto', '__proto__', MSG_PW],
  ['constructor', 'constructor', MSG_PW],
  ['prototype', 'prototype', MSG_PW],
  ['tostring', 'toString', MSG_PW],
  ['hasownproperty', 'hasOwnProperty', MSG_PW],
  ['definegetter', '__defineGetter__', MSG_PW],
  ['valueof', 'valueOf', MSG_PW],
  ['rong', '', P('')],
  ['cach', ' ', P(' ')],
  ['email-hoa-dau', 'Email', P('Email')],
  ['email-hoa', 'EMAIL', P('EMAIL')],
  ['so-2', '2', P('2')],
  ['so-01', '01', P('01')],
  ['so-am-1', '-1', P('-1')],
  ['so-1-5', '1.5', P('1.5')],
  ['so-4294967295', '4294967295', P('4294967295')],
  ['so-4294967294', '4294967294', P('4294967294')],
];
for (const [slug, k, muon] of khoaKs2) {
  them('khoa-ks2-' + slug, `{${J(k)}:1,"email":"${EM}","password":"Ab1"}`, 'login', muon);
}
them('khoa-ks2-thu-tu', '{"b":1,"a":2,"10":3,"2":4,"email":"x","password":"Ab1"}', 'login', P('2'));
them('khoa-ks2-trung', `{"email":"abc","email":"${EM}","password":"Ab1"}`, 'login', MSG_PW);
const MIEN = [
  '__proto__', 'prototype', 'constructor', 'toString', 'valueOf', 'hasOwnProperty', 'isPrototypeOf',
  'propertyIsEnumerable', 'toLocaleString', '__defineGetter__', '__defineSetter__', '__lookupGetter__',
  '__lookupSetter__',
];
MIEN.forEach((k, i) => {
  const s = String(i + 1).padStart(2, '0');
  them(`khoa-mien-${s}-so`, `{${J(k)}:1,${OK}}`, 'login', 'qua');
  them(`khoa-mien-${s}-so`, `{${J(k)}:1,${OKR}}`, 'register', 'qua');
  them(`khoa-mien-${s}-object`, `{${J(k)}:{"a":[1,{"b":2}]},${OK}}`, 'login', 'qua');
  them(`khoa-mien-${s}-dau`, `{${OK},${J(k)}:"x"}`, 'login', 'qua');
});
for (const [slug, k] of [['length', 'length'], ['name', 'name'], ['call', 'call'], ['apply', 'apply'],
  ['then', 'then'], ['proto-cach', '__proto__ '], ['constructor-hoa', 'Constructor']]) {
  them('khoa-khong-mien-' + slug, `{${J(k)}:1,${OK}}`, 'login', P(k));
}
// constructor: stripProtoKeys chỉ xoá khi giá trị truthy; giá trị falsy ở lại
// nhưng class-transformer bỏ qua (instance.constructor là hàm) ⇒ vẫn im lặng.
for (const [slug, gt] of [['0', '0'], ['am-0', '-0'], ['rong', '""'], ['false', 'false'], ['null', 'null'],
  ['1', '1'], ['x', '"x"'], ['true', 'true'], ['object', '{}'], ['mang', '[]']]) {
  them('khoa-constructor-' + slug, `{"constructor":${gt},${OK}}`, 'login', 'qua');
}

// (3) Ca "Node offline" của spec §12.1 M5 và các biên của hợp đồng §4 dòng 1.
them('m5-mang-1-2', '[1,2]', 'ca-hai', P('0'));
them('m5-mang-object', `[{${OKR}}]`, 'ca-hai', P('0'));
them('m5-null', 'null', 'ca-hai', MSG_EMAIL_TRONG);
them('m5-so', '5', 'ca-hai', MSG_EMAIL_TRONG);
them('m5-true', 'true', 'ca-hai', MSG_EMAIL_TRONG);
them('m5-mien-hop-le', `{"constructor":0,"prototype":1,"toString":1,"__proto__":{"a":1},${OK}}`, 'login', 'qua');
them('m5-mien-hop-le', `{"constructor":0,"prototype":1,"toString":1,"__proto__":{"a":1},${OKR}}`, 'register', 'qua');
them('m5-constructor-null', `{"constructor":null,${OK}}`, 'login', 'qua');
them('m5-key-so-thu-tu', '{"b":1,"10":2,"2":3}', 'ca-hai', P('2'));
them('m5-key-so-bien', '{"b":1,"4294967295":2,"4294967294":3}', 'ca-hai', P('4294967294'));
them('m5-key-so-bien-dao', '{"4294967295":2,"b":1}', 'ca-hai', P('4294967295'));
them('m5-key-so-am-0', '{"-0":1,"0":2}', 'ca-hai', P('0'));
them('m5-email-sur-key-la', J({ x: 1, email: 'a' + SUR + '@x.co', password: PW }), 'ca-hai', '500 URIError');
them('m5-email-sur-password-sai', J({ email: 'a' + SUR + '@x.co', password: 'Ab1' }), 'ca-hai', '500 URIError');
them('m5-email-sur-thieu-name', J({ email: 'a' + SUR + '@x.co', password: PW }), 'register', '500 URIError');
them('m5-email-sur-hop-le', J({ email: 'a' + SUR + '@x.co', password: PW, name: 'X' }), 'register', '500 URIError');
them('m5-key-sur', `{${J(SUR)}:1,${OK}}`, 'ca-hai', { login: P(SUR), register: P(SUR) });
them('m5-key-sur-thap', `{${J('a' + SUR_THAP)}:1,${OK}}`, 'login', P('a' + SUR_THAP));
them('m5-key-emoji', `{${J(EMOJI)}:1,${OK}}`, 'login', P(EMOJI));
them('m5-key-sur-email-sur', J({ [SUR]: 1, email: 'a' + SUR + '@x.co', password: PW }), 'ca-hai', '500 URIError');
them('m5-key-ky-tu-html', `{${J('<a&b>' + S(0x2028))}:1,${OK}}`, 'login', P('<a&b>' + S(0x2028)));
them('m5-key-dieu-khien', `{${J('a' + S(0x01) + '"' + S(0x0a) + '\\')}:1,${OK}}`, 'login',
  P('a' + S(0x01) + '"' + S(0x0a) + '\\'));
for (const [slug, gt] of [['0', '0'], ['false', 'false'], ['mang', '[]'], ['object', '{}'], ['true', 'true'],
  ['so-am', '-1.5']]) {
  them('m5-name-' + slug, `{${OK},"name":${gt}}`, 'register', MSG_TEN_CHUOI);
}
them('m5-name-null', `{${OK},"name":null}`, 'register', MSG_TEN_TRONG);
them('m5-name-sur', J({ email: 'a@x.com', password: PW, name: 'Tên' + SUR }), 'register', 'qua');
them('m5-name-nul', J({ email: 'a@x.com', password: PW, name: 'a' + S(0) + 'b' }), 'register', 'qua');
for (const [slug, gt] of [['true', 'true'], ['object', '{}'], ['hai-cach', '"  "'], ['mang-rong', '[]'],
  ['so-0', '0'], ['false', 'false']]) {
  them('m5-email-' + slug, `{"email":${gt},"password":"${PW}"}`, 'login', MSG_EMAIL);
}
them('m5-key-role', J({ email: 'a@x.com', password: PW, name: 'X', role: 'ADMIN' }), 'register', P('role'));
them('m5-key-la-truoc-loi-field', '{"foo":1}', 'ca-hai', P('foo'));
them('m5-hai-key-la', '{"z":1,"y":2,"email":"a@x.com"}', 'ca-hai', P('z'));
them('m5-trung-key-gia-tri-sau', `{"email":"a@x.com","password":"x","email":"abc","password":"${PW}"}`, 'login',
  MSG_EMAIL);
// isEmail ở biên trong DTO (§12.1 M5 "isEmail" bước 1, 3; hợp đồng §4 dòng 1).
const DOM = '@x.co'; // 5 đơn vị
them('bien-email-254-sur', J({ email: 'a' + SUR + LAP(247) + DOM, password: PW }), 'login', '500 URIError');
them('bien-email-255-sur', J({ email: 'a' + SUR + LAP(248) + DOM, password: PW }), 'login', MSG_EMAIL);
them('bien-email-254', J({ email: LAP(64) + '@' + LAP(63) + '.' + LAP(63) + '.' + LAP(61), password: PW }),
  'login', 'qua');
them('bien-email-255', J({ email: LAP(64) + '@' + LAP(63) + '.' + LAP(63) + '.' + LAP(62), password: PW }),
  'login', MSG_EMAIL);
them('bien-domain-sur-user-64', J({ email: LAP(64) + '@x' + SUR + '.co', password: PW }), 'login', '500 URIError');
them('bien-domain-sur-user-65', J({ email: LAP(65) + '@x' + SUR + '.co', password: PW }), 'login', MSG_EMAIL);
them('bien-user-sur-dai', J({ email: LAP(70) + SUR + '@x.co', password: PW }), 'login', '500 URIError');
them('bien-khong-a-cong-sur', J({ email: 'abc' + SUR, password: PW }), 'login', '500 URIError');
them('bien-khong-a-cong', J({ email: 'abc', password: PW }), 'login', MSG_EMAIL);
them('bien-user-64-byte', J({ email: LAP(32, 'é') + '@x.co', password: PW }), 'login', 'qua');
them('bien-user-65-byte', J({ email: LAP(32, 'é') + 'a@x.co', password: PW }), 'login', MSG_EMAIL);
them('bien-domain-emoji', J({ email: 'a@' + EMOJI + '.com', password: PW }), 'login', 'qua');
them('bien-user-emoji', J({ email: EMOJI + '@x.com', password: PW }), 'login', MSG_EMAIL);
them('bien-long-s-tld', J({ email: 'a@x.' + S(0x17f) + 's', password: PW }), 'login', 'qua');
them('bien-long-s-user', J({ email: S(0x17f) + '@x.com', password: PW }), 'login', 'qua');
them('bien-fullwidth', J({ email: 'a@' + S(0xff58) + '.com', password: PW }), 'login', MSG_EMAIL);
them('bien-xn-gach', J({ email: 'a@x.xn--', password: PW }), 'login', MSG_EMAIL);
them('bien-xn-1', J({ email: 'a@x.xn-1', password: PW }), 'login', 'qua');
them('bien-nhay-mot', J({ email: '"@x.com', password: PW }), 'login', 'qua');
them('bien-nhay-hai', J({ email: '""@x.com', password: PW }), 'login', 'qua');
them('bien-nhay-cach', J({ email: '"a b"@x.com', password: PW }), 'login', 'qua');
them('bien-tld-copyright', J({ email: 'a@x.c' + S(0xa9) + 'm', password: PW }), 'login', MSG_EMAIL);
// Matches với unicode, xuống dòng (hợp đồng §4 dòng 1).
for (const [slug, pw, muon] of [
  ['xuong-dong-cuoi', PW + '\n', MSG_PW],
  ['xuong-dong-giua', 'Abcd\nefg1', MSG_PW],
  ['ls-cuoi', PW + S(0x2028), MSG_PW],
  ['chu-co-dau', 'Abcdéfg1', MSG_PW],
  ['so-fullwidth', 'Abcdefg' + S(0xff11), MSG_PW],
  ['emoji', PW + EMOJI, MSG_PW],
  ['sur-le', 'Abcdefg' + SUR, MSG_PW],
  ['dung-8', 'Abcdef12', 'qua'],
  ['chi-hoa-so', 'ABCDEFG1', 'qua'],
  ['so-truoc', '12345678a', 'qua'],
  ['ky-tu-dac-biet-dau', '@$!%*?&a1', 'qua'],
  ['tab', 'Abcdefg1\t', MSG_PW],
  ['nul', 'Abcdefg1' + S(0), MSG_PW],
]) {
  them('matches-' + slug, J({ email: 'a@x.com', password: pw }), 'login', muon);
}
for (const [slug, gt] of [['true', 'true'], ['object', '{}'], ['mang', '["Abcdefg1"]'], ['so', '12345678']]) {
  them('password-kieu-' + slug, `{"email":"a@x.com","password":${gt}}`, 'login', MSG_PW);
}
// ID-023: urlencoded `email[]=a`. Go không parse ⇒ undefined; Nest parse qs ⇒ {email: ['a']}.
them('id-023-go-khong-than', '', 'ca-hai', MSG_EMAIL_TRONG);
them('id-023-nest-qs', '{"email":["a"]}', 'ca-hai', MSG_EMAIL);
// Thân của golden sống Task 9 (hợp đồng §2 Task 9): khoá DTO trước khi chụp.
them('golden-email-khoang-trang', J({ email: ' a@b.co', password: PW }), 'login', MSG_EMAIL);
them('golden-proto-ab1', `{"email":"a@x.com","password":"Ab1","__proto__":{"isAdmin":true}}`, 'login', MSG_PW);
them('golden-409', J({ email: 'user_049900@flashsale.com', password: 'Fakepass456!', name: 'Golden 409' }),
  'register', 'qua');

// ── Nhóm sau ──
// Hình của Task 2 (p-auth-offline.mjs thanSau; doSau tính cả gốc).
const mang = (n) => '['.repeat(n) + ']'.repeat(n);
const doiTuong = (n) => '{"a":'.repeat(n - 1) + '{}' + '}'.repeat(n - 1);
const xenKe = (d) => {
  let s = d % 2 === 1 ? '[]' : '{}';
  for (let i = d - 1; i >= 1; i--) s = i % 2 === 1 ? '[' + s + ']' : '{"a":' + s + '}';
  return s;
};
const hinhTask2 = {
  mang: (d) => mang(d),
  object: (d) => doiTuong(d),
  'mang-trong-email': (d) => '{"email":' + mang(d - 1) + ',"password":"x"}',
  'object-trong-key-la': (d) => '{"x":' + doiTuong(d - 1) + '}',
  'xen-ke': (d) => xenKe(d),
};
const caSau = [];
// Kỳ vọng: "khong-500" (400 hay qua), "500 RangeError", "qua", "400 <msg>"; khongTatDinh ⇒ không kỳ vọng.
const themSau = (dto, hinh, d, than, doSau, muon, khongTatDinh = false) =>
  caSau.push({ id: `${dto}-sau-${hinh}-${d}`, dto, hinh, than, doSau, muon, khongTatDinh });
for (const dto of ['login', 'register']) {
  for (const [hinh, f] of Object.entries(hinhTask2)) {
    themSau(dto, hinh, T - 1, f(T - 1), T - 1, 'khong-500');
    themSau(dto, hinh, T, f(T), T, null, true);
    if (hinh === 'mang' || hinh === 'object') themSau(dto, hinh, 3000, f(3000), 3000, null, true);
    themSau(dto, hinh, 4000, f(4000), 4000, '500 RangeError');
  }
  themSau(dto, 'mang', 50000, mang(50000), 50000, '500 RangeError');
  // Cây con mà stripProtoKeys xoá TRƯỚC khi đệ quy (validation.pipe.js:186-196;
  // hợp đồng §3 mục 9): Nest không bao giờ đi vào ⇒ tất định, không RangeError.
  const ok = dto === 'login' ? OK : OKR;
  themSau(dto, 'proto', 4000, `{"__proto__":${mang(3999)},${ok}}`, 1, 'qua');
  themSau(dto, 'prototype', 4000, `{"prototype":${mang(3999)},${ok}}`, 1, 'qua');
  themSau(dto, 'constructor-mang', 4000, `{"constructor":${mang(3999)},${ok}}`, 1, 'qua');
  themSau(dto, 'constructor-object', 4000, `{${ok},"constructor":${doiTuong(3999)}}`, 1, 'qua');
  if (dto === 'login') themSau(dto, 'proto', 50000, `{"__proto__":${mang(49999)},${ok}}`, 1, 'qua');
  themSau(dto, 'proto-trong-mang', 4000, `[{"__proto__":${mang(3998)}}]`, 2, `400 ${P('0')}`);
  themSau(dto, 'prototype-trong-object', 4000, `{"x":{"prototype":${mang(3998)}},${ok}}`, 2, `400 ${P('x')}`);
  themSau(dto, 'constructor-trong-email', 4000, `{"email":{"constructor":${mang(3998)}},"password":"${PW}"}`, 2,
    `400 ${MSG_EMAIL}`);
  // constructor falsy KHÔNG bị xoá: cây con ở key bên cạnh vẫn được đệ quy.
  themSau(dto, 'constructor-0-x', T - 1, `{"constructor":0,"x":${mang(T - 2)},${ok}}`, T - 1, `400 ${P('x')}`);
  themSau(dto, 'constructor-0-x', 4000, `{"constructor":0,"x":${mang(3999)},${ok}}`, 4000, '500 RangeError');
}
// Cây con dưới key mà class-transformer bỏ qua (toString…): stripProtoKeys vẫn
// đệ quy vào ⇒ RangeError ở độ sâu lớn hơn hình của Task 2 (Go vẫn đếm: ID-034).
themSau('login', 'tostring-mang', T - 1, `{"toString":${mang(T - 2)},${OK}}`, T - 1, 'qua');
themSau('login', 'tostring-mang', T, `{"toString":${mang(T - 1)},${OK}}`, T, null, true);
themSau('login', 'tostring-mang', 4000, `{"toString":${mang(3999)},${OK}}`, 4000, null, true);
themSau('login', 'tostring-mang', 50000, `{"toString":${mang(49999)},${OK}}`, 50000, '500 RangeError');
themSau('login', 'valueof-object', 4000, `{"valueOf":${doiTuong(3999)},${OK}}`, 4000, null, true);

// Tiến trình con: chạy đúng một ca sau, in kết quả.
if (process.argv[2] === '--sau-mot') {
  const ca = caSau.find((c) => c.id === process.argv[3]);
  if (!ca) {
    console.error(`không có ca sau ${process.argv[3]}`);
    process.exit(2);
  }
  console.log(JSON.stringify(await chay(ca.dto, ca.than)));
  process.exit(0);
}

// ── Nhóm email ──
const caEmail = [];
const daCo = new Set();
const donVi = (s) => Array.from({ length: s.length }, (_, i) => s.charCodeAt(i)); // đơn vị UTF-16
const themEmail = (id, s, muon) => {
  const u16 = donVi(s);
  const khoa = u16.join(',');
  if (daCo.has(khoa)) return;
  daCo.add(khoa);
  caEmail.push({ id, u16, s, muon });
};
// (1) 63 ca KS2 isemail-offline.cjs, đúng thứ tự; kỳ vọng từ isemail-offline.out.
const L = (n, c = 'a') => c.repeat(n);
const ks2Email = [
  'a@x.com', 'A@X.COM', 'a+b@x.com', "a!#$%&'*+/=?^_`{|}~-@x.com", 'a.b@x.com', 'a..b@x.com', '.a@x.com', 'a.@x.com',
  '"a b"@x.com', '"a@b"@x.com', 'a b@x.com', 'a\t@x.com', 'a@x.com\n', ' a@x.com', 'a@x.com ',
  'a@x.c', 'a@x.co', 'a@x.123', 'a@x.c0m', 'a@localhost', 'a@x', 'a@x.com.', 'a@-x.com', 'a@x-.com', 'a@x_y.com',
  'a@xn--bcher-kva.de', 'a@bücher.de', 'nguyễn@x.com', EMOJI + '@x.com', 'a@' + EMOJI + '.com', 'a@x.cöm',
  'a' + S(0xff20) + 'x.com', 'a@[1.2.3.4]', 'a@1.2.3.4', 'a@[IPv6:::1]',
  'A <a@x.com>', 'a@b@x.com', '@x.com', 'a@', '',
  L(64) + '@x.com', L(65) + '@x.com', 'a@' + L(63) + '.com', 'a@' + L(64) + '.com',
  'a@' + (L(63) + '.').repeat(3) + L(57) + '.com', 'a@' + (L(63) + '.').repeat(3) + L(58) + '.com',
  L(64) + '@' + (L(63) + '.').repeat(2) + L(56) + '.com',
  'a@x.comm' + L(60), 'a@x.' + L(64), 'a@x.c-m', 'a@x.-com', 'user_049921@flashsale.com', 'USER_049921@FLASHSALE.COM',
  'a@x..com', 'a@.x.com', 'a"b@x.com', 'a\\b@x.com', 'a(b)@x.com', 'a,b@x.com', 'a;b@x.com', 'a:b@x.com',
  'a[b]@x.com', 'a<b>@x.com',
];
const ks2EmailMuon = '111110001100000010000000011101100000000010100010000110000000000';
if (ks2Email.length !== ks2EmailMuon.length) throw new Error('ks2Email lệch số ca');
ks2Email.forEach((s, i) => themEmail(`email-ks2-${String(i).padStart(2, '0')}`, s, ks2EmailMuon[i] === '1'));
// (2) Ca "Node offline" của spec §12.1 M5 bước 3–6.
const m5Email = [
  ['nhay-mot', '"@x.com', true], ['nhay-hai', '""@x.com', true], ['tld-copyright', 'a@x.c' + S(0xa9) + 'm', false],
  ['tld-long-s', 'a@x.' + S(0x17f) + 's', true], ['user-long-s', S(0x17f) + '@x.com', true],
  ['tld-e-sac', 'a@x.' + S(0xe9, 0xe9), true], ['xn-gach', 'a@x.xn--', false], ['xn-1', 'a@x.xn-1', true],
  ['domain-emoji', 'a@' + EMOJI + '.com', true], ['fullwidth', 'a@' + S(0xff58) + '.com', false],
  ['abc', 'abc', false], ['user-emoji', EMOJI + '@x.com', false],
  ['sur-user', 'a' + SUR + '@x.com', 'nem'], ['sur-user-dai', L(70) + SUR + '@x.com', 'nem'],
  ['sur-domain-user-64', L(64) + '@x' + SUR + '.co', 'nem'], ['sur-domain-user-65', L(65) + '@x' + SUR + '.co', false],
  ['sur-254', 'a' + SUR + L(247) + '@x.co', 'nem'], ['sur-255', 'a' + SUR + L(248) + '@x.co', false],
  ['sur-khong-a-cong', 'abc' + SUR, 'nem'], ['khong-a-cong', 'abc', false], ['sur-don', SUR, 'nem'],
  ['sur-thap-don', SUR_THAP, 'nem'],
];
for (const [slug, s, muon] of m5Email) themEmail('email-m5-' + slug, s, muon);
// (3) Ký tự biên của bốn regex (emailUserUtf8Part, quotedEmailUserUtf8, isFQDN
// phần nhãn, TLD) × bảy vị trí. Mọi mã ASCII cộng các biên ngoài ASCII.
const bien = [];
for (let c = 0; c < 0x80; c++) bien.push(c);
bien.push(
  0x80, 0x85, 0x9f, 0xa0, 0xa1, 0xa8, 0xa9, 0xaa, 0xb5, 0xff, 0x130, 0x131, 0x17f, 0x212a, 0x212b,
  0x1680, 0x2000, 0x200a, 0x200b, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000,
  0xd7ff, 0xd800, 0xdbff, 0xdc00, 0xdfff, 0xe000, 0xf8ff, 0xf900, 0xfdcf, 0xfdd0, 0xfdef, 0xfdf0, 0xfeff,
  0xff00, 0xff01, 0xff21, 0xff41, 0xff5e, 0xff5f, 0xffef, 0xfff0, 0xfffd, 0xfffe, 0xffff,
);
const viTri = [
  ['user', (c) => 'a' + c + 'b@x.com'],
  ['user-dau', (c) => c + '@x.com'],
  ['nhay', (c) => '"a' + c + 'b"@x.com'],
  ['nhay-thoat', (c) => '"a\\' + c + 'b"@x.com'],
  ['nhan', (c) => 'a@x' + c + 'y.com'],
  ['tld', (c) => 'a@x.c' + c + 'm'],
  ['tld-xn', (c) => 'a@x.xn-' + c],
];
for (const [vt, f] of viTri) {
  for (const c of bien) themEmail(`email-${vt}-${c.toString(16).padStart(4, '0')}`, f(S(c)));
}
// (4) Độ dài: user 64/65 byte (ASCII, 2, 3, 4 byte), nhãn 63/64, TLD, tổng 254/255.
const doDai = [
  ['user-64-ascii', L(64) + '@x.co'], ['user-65-ascii', L(65) + '@x.co'],
  ['user-64-2byte', L(32, 'é') + '@x.co'], ['user-65-2byte', L(32, 'é') + 'a@x.co'],
  ['user-63-3byte', L(21, '€') + '@x.co'], ['user-64-3byte', L(21, '€') + 'a@x.co'],
  ['user-66-3byte', L(22, '€') + '@x.co'],
  ['user-64-sur-cap', L(16, EMOJI) + '@x.co'], ['user-65-sur-cap', L(16, EMOJI) + 'a@x.co'],
  ['nhan-63', 'a@' + L(63) + '.co'], ['nhan-64', 'a@' + L(64) + '.co'],
  ['tld-63', 'a@x.' + L(63)], ['tld-64', 'a@x.' + L(64)], ['tld-2', 'a@x.ab'], ['tld-1', 'a@x.a'],
  ['tong-254', L(64) + '@' + L(63) + '.' + L(63) + '.' + L(61)],
  ['tong-255', L(64) + '@' + L(63) + '.' + L(63) + '.' + L(62)],
  ['tong-254-2byte', L(32, 'é') + '@' + L(63) + '.' + L(63) + '.' + L(93, 'é')],
  ['domain-254-byte', 'a@' + L(63, 'é') + '.' + L(61, 'é')],
  ['domain-255-byte', 'a@' + L(63, 'é') + '.' + L(61, 'é') + 'a'],
  ['sur-domain-user-64-2byte', L(32, 'é') + '@x' + SUR + '.co'],
  ['sur-domain-user-65-2byte', L(32, 'é') + 'a@x' + SUR + '.co'],
  ['sur-thap-domain', 'a@' + SUR_THAP + 'x.co'], ['sur-dao-cap', 'a@' + SUR_THAP + SUR + '.co'],
  ['sur-cao-cuoi', 'a@x.co' + SUR], ['sur-hai-cao', 'a@' + SUR + SUR + EMOJI + '.co'],
];
for (const [slug, s] of doDai) themEmail('email-dodai-' + slug, s);
// (5) Cấu trúc: '@', '.', nháy kép, thoát, hoa thường.
const cauTruc = [
  ['rong', ''], ['a-cong', '@'], ['a-cong-cuoi', 'a@'], ['a-cong-dau', '@x.com'], ['hai-a-cong', 'a@b@x.com'],
  ['nhay-a-cong', '"a@b"@x.com'], ['hai-cham-user', 'a..b@x.com'], ['cham-dau-user', '.a@x.com'],
  ['cham-cuoi-user', 'a.@x.com'], ['hai-cham-domain', 'a@x..com'], ['cham-dau-domain', 'a@.x.com'],
  ['cham-cuoi-domain', 'a@x.com.'], ['gach-dau-nhan', 'a@-x.com'], ['gach-cuoi-nhan', 'a@x-.com'],
  ['gach-duoi-nhan', 'a@x_y.com'], ['ip', 'a@1.2.3.4'], ['tld-so', 'a@x.123'], ['tld-chu-so', 'a@x.c0m'],
  ['tld-1-ky-tu', 'a@x.c'], ['khong-cham', 'a@localhost'], ['nhay-don', '"'], ['nhay-ba', '"""@x.com'],
  ['nhay-thoat-nhay', '"\\""@x.com'], ['nhay-thoat-thoat', '"\\\\"@x.com'], ['nhay-giua-thoat', '"a\\"b"@x.com'],
  ['nhay-thoat-cuoi', '"\\"@x.com'], ['nhay-thoat-xuong-dong', '"a\\\nb"@x.com'],
  ['nhay-xuong-dong', '"a\nb"@x.com'], ['nhay-nul', '"a' + S(0) + 'b"@x.com'], ['nhay-thoat-nul', '"a\\' + S(0) + '"@x.com'],
  ['nhay-mo', '"a@x.com'], ['nhay-dong', 'a"@x.com'], ['nhay-cham', '"a".b@x.com'],
  ['hoa-domain', 'a@X.CoM'], ['xn-hoa', 'a@x.XN--ab'], ['xn-hoa-2', 'a@x.Xn-1'], ['xn-kelvin', 'a@x.xn-' + S(0x212a)],
  ['xn-ngan', 'a@x.xn-'], ['xn-chi', 'a@x.xn'], ['tld-gach-giua', 'a@x.c-om'], ['nhan-so', 'a@123.com'],
  ['nhan-gach-giua', 'a@a-b.com'], ['nhieu-nhan', 'a@a.b.c.d.e.com'], ['khoang-trang-tld', 'a@x.c' + S(0x3000) + 'm'],
  ['khoang-trang-nhan', 'a@x' + S(0x3000) + 'y.com'], ['tld-nbsp', 'a@x.c' + S(0xa0) + 'm'],
  ['chi-sur-cap', EMOJI], ['sur-cap-tld', 'a@x.' + EMOJI + EMOJI],
];
for (const [slug, s] of cauTruc) themEmail('email-cau-truc-' + slug, s);

// ── Nhóm dodai ──
const caDoDai = [
  '', 'a', 'abc', SUR, 'a' + SUR, SUR + S(0xfe0f), 'a' + S(0xfe0f), S(0xfe0f), S(0xfe0f, 0xfe0f), S(0xfe0e, 0xfe0f),
  EMOJI, EMOJI + S(0xfe0f), SUR + SUR_THAP + SUR_THAP, SUR_THAP + SUR, 'Abcdefg' + SUR, 'Abcdef' + EMOJI,
  'a' + S(0xfe0f).repeat(70), L(8) + S(0xfe0e), SUR + S(0xfe0e) + SUR, EMOJI + EMOJI + SUR, SUR_THAP + S(0xfe0f),
  'nguyễn', 'Mậtkhẩu123', 'Abcdefg1', S(0xd83d) + 'a' + S(0xde00),
];

// ── Chạy và in ──
const ra = [];
const lech = [];
ra.push(JSON.stringify({ _dau: { node: NODE, script: SCRIPT, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }));
const ids = new Set();
const ghi = (o) => {
  if (ids.has(o.id)) throw new Error(`id trùng: ${o.id}`);
  ids.add(o.id);
  ra.push(JSON.stringify(o));
};
const dong = (id, nhom, dto, than, kq, them) => {
  const o = { id, nhom, dto, thanB64: Buffer.from(than, 'utf8').toString('base64'), ketQua: kq.ketQua };
  if (kq.msgJSON !== undefined) o.msgJSON = kq.msgJSON;
  if (kq.tatCaJSON !== undefined) o.tatCaJSON = kq.tatCaJSON;
  if (kq.nem !== undefined) o.nem = kq.nem;
  return { ...o, ...them };
};
const dem = {};
const tang = (k) => (dem[k] = (dem[k] ?? 0) + 1);
for (const ca of caDto) {
  for (const dto of ca.dto === 'ca-hai' ? ['login', 'register'] : [ca.dto]) {
    const kq = await chay(dto, ca.than);
    const muon = typeof ca.muon === 'object' && ca.muon !== null ? ca.muon[dto] : ca.muon;
    const that = muonCua(kq);
    if (muon !== undefined && muon !== null) {
      const ghiMuon = muon === 'qua' || muon.startsWith('500 ') || muon.startsWith('400 ') ? muon : `400 ${muon}`;
      if (that !== ghiMuon) lech.push(`${dto}-${ca.slug}: muốn ${ghiMuon}, được ${that}`);
    }
    ghi(dong(`${dto}-${ca.slug}`, 'dto', dto, ca.than, kq, { khongTatDinh: false }));
    tang(`dto ${kq.ketQua}`);
  }
}
for (const ca of caSau) {
  const r = spawnSync(process.execPath, [FILE, '--sau-mot', ca.id], { encoding: 'utf8', maxBuffer: 1 << 20 });
  if (r.status !== 0) throw new Error(`tiến trình con ${ca.id} exit ${r.status}: ${r.stderr}`);
  const kq = JSON.parse(r.stdout.trim());
  const that = muonCua(kq);
  if (ca.muon === 'khong-500' ? kq.ketQua === '500' : ca.muon !== null && that !== ca.muon) {
    lech.push(`${ca.id}: muốn ${ca.muon}, được ${that}`);
  }
  // doSau ≥ T thì Go 500 (ID-034): ca đó hoặc không tất định ở Nest, hoặc Nest cũng 500.
  if (ca.khongTatDinh && ca.doSau < T) lech.push(`${ca.id}: khongTatDinh mà doSau < T`);
  if (ca.doSau >= T && !ca.khongTatDinh && kq.ketQua !== '500') lech.push(`${ca.id}: doSau ≥ T mà Nest không 500`);
  ghi(dong(ca.id, 'sau', ca.dto, ca.than, kq, { khongTatDinh: ca.khongTatDinh, hinh: ca.hinh, doSau: ca.doSau }));
  tang(`sau ${kq.ketQua}${ca.khongTatDinh ? ' khongTatDinh' : ''}`);
}
for (const ca of caEmail) {
  let kq;
  try {
    kq = cv.isEmail(ca.s, {});
  } catch (e) {
    if (!(e instanceof URIError)) throw e;
    kq = 'nem';
  }
  if (ca.muon !== undefined && kq !== ca.muon) lech.push(`${ca.id}: muốn ${ca.muon}, được ${kq}`);
  ghi({ id: ca.id, nhom: 'email', u16: ca.u16, ketQua: kq });
  tang(`email ${kq}`);
}
caDoDai.forEach((s, i) => {
  let k = 0;
  while (cv.minLength(s, k + 1)) k++;
  if (!cv.minLength(s, k) || cv.minLength(s, k + 1)) throw new Error(`dodai ${i}: minLength không đơn điệu`);
  ghi({ id: `dodai-${String(i).padStart(2, '0')}`, nhom: 'dodai', u16: donVi(s), doDai: k });
  tang('dodai');
});

process.stdout.write(ra.join('\n') + '\n');
console.error(`p-auth-dto: ${ra.length} dòng (gồm _dau); ` + Object.entries(dem).map(([k, v]) => `${k}: ${v}`).join(', '));
console.error(`thư viện: ${Object.entries(phienBan).map(([k, v]) => `${k} ${v}`).join(', ')}; Node ${process.version}`);
if (lech.length > 0) {
  for (const l of lech) console.error('LỆCH ' + l);
  process.exit(1);
}
