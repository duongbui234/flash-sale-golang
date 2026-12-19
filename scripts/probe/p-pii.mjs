#!/usr/bin/env node
// scripts/probe/p-pii.mjs
//
// SP2 lát 2b, Task 4 (spec SP2 §12.1 M6, §4.5, §12.5.1, A36; hợp đồng 2b §2
// Task 4): maskPiiDeep THẬT của NestJS (backend/dist/common/pii/pii.masker.js,
// danh sách PII_FIELD_NAMES của pii.constants.js) cho ra byte nào?
// AuditService.log gọi maskPiiDeep(newValue) rồi Prisma ghi cột jsonb bằng
// JSON.stringify (core/audit/audit.service.ts:37-38). Mỗi ca ở đây: một văn bản
// JSON vào (UTF-8 hợp lệ; surrogate lẻ chỉ tới được qua escape của văn bản), và
// JSON.stringify(maskPiiDeep(JSON.parse(vao))) của Node.
//
// Test Go: internal/platform/audit TestMaskPiiDeep_KhopCorpusNode đòi
// MaskPiiDeep(vaoJSON) trùng từng byte raJSON; TestCorpusMask_DauVaPhuLop khoá
// dòng đầu và độ phủ; TestBoGhi_MaskTruocKhiGhi ghi từng ca qua Bo.Ghi vào
// database test và so cột new_value với raJSON::jsonb.
//
// Phủ (spec §12.5.1, hợp đồng 2b §2 Task 4):
//   - m6-*: sáu ca Node offline của spec §12.1 M6, probe tự kiểm kết quả;
//   - email-*: email qua isEmail(s, {}) của validator 13.15.35 (class-validator
//     0.14.4, đúng hàm @IsEmail() gọi), dạng {"email": s} như new_value của
//     user.registered. Tập do script tự sinh theo công thức của nhóm email ở
//     §12.5.1 (64 ca KS2 isemail-offline, lớp ký tự biên ở user, user trong
//     nháy kép, nhãn và TLD của domain, độ dài user 64/65 byte, tổng 254/255
//     đơn vị UTF-16, chữ hoa, cặp surrogate ở domain, phần user ngắn 0–3 đơn vị
//     ghép với nhiều domain), rồi giữ ca isEmail trả true — KHÔNG đọc
//     auth-dto.jsonl của Task 3;
//   - pii-<key>-<loai>: mọi tên của PII_FIELD_NAMES với giá trị chuỗi (ngắn,
//     4 đơn vị, có @, unicode, cặp và nửa cặp surrogate, surrogate lẻ), số
//     (0, -0, âm, 1e21, tràn ±1e400), bool, null, object, mảng;
//   - khoa-*: key thường và key gần giống (Email, EMAIL, userEmail, ip,
//     ipAddress chỉ mask ở log…) đi nguyên;
//   - long-*, gt-*, thu-tu-*, proto-*, so-*, chuoi-*, hai-a-*: lồng, giá trị
//     gốc không phải object, thứ tự key (chỉ số mảng, key trùng, escape trong
//     key), __proto__ (out[k] = … gọi setter: key biến mất), số và chuỗi ở chỗ
//     không mask, payload new_value của 2a/2b.
//
// Output: JSONL, tất định. Dòng đầu {"_dau":{...}}; mỗi ca một dòng
//   {"id","vaoJSON":<văn bản JSON>,"raJSON":<JSON.stringify(maskPiiDeep(...))>}
// Probe exit 1 (không in gì) nếu một khẳng định của spec M6 lệch, danh sách
// PII_FIELD_NAMES của dist khác 23 tên dưới đây, id trùng, vaoJSON không phải
// chuỗi well-formed, hay một ca email-* không qua isEmail.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-pii.mjs > internal/platform/audit/testdata/mask-node.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
// Không mạng, không Redis, không database.
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const { maskPiiDeep } = req(path.join(NEST_BACKEND, 'dist', 'common', 'pii', 'pii.masker.js'));
const { PII_FIELD_NAMES } = req(path.join(NEST_BACKEND, 'dist', 'common', 'pii', 'pii.constants.js'));
const { isEmail } = req('class-validator');

// 23 tên của pii.constants.ts:12-39, đúng thứ tự khai báo.
const TEN_PII = [
  'email', 'phone', 'phoneNumber', 'phone_number', 'idNumber', 'id_number', 'cmnd', 'cccd',
  'password', 'passwordHash', 'password_hash', 'refreshToken', 'refresh_token', 'accessToken',
  'access_token', 'token', 'jwt', 'apiKey', 'api_key', 'secret',
  'address', 'streetAddress', 'street_address',
];

const loi = [];
if (JSON.stringify([...PII_FIELD_NAMES]) !== JSON.stringify(TEN_PII)) {
  loi.push(`PII_FIELD_NAMES của dist khác 23 tên của probe: ${JSON.stringify([...PII_FIELD_NAMES])}`);
}

// Ký tự dựng bằng mã số: file nguồn không chứa escape unicode dạng văn bản.
const cp = (...n) => String.fromCodePoint(...n);
const cu = (...n) => String.fromCharCode(...n); // đơn vị UTF-16 (kể cả surrogate lẻ)
const BS = String.fromCharCode(92); // gạch chéo ngược
// esc(n): escape unicode dạng văn bản JSON của đơn vị n (4 chữ hex thường).
const esc = (n) => BS + 'u' + n.toString(16).padStart(4, '0');
const MAT_CUOI = cp(0x1f600);
const NGUYEN = 'nguy' + cp(0x1ec5) + 'n'; // nguyễn
const E_SAC = cp(0xe9); // é
const E_MU_NGA = cp(0x1ec5); // ễ

const ca = [];
const daCo = new Set();
function them(id, vaoJSON) {
  if (daCo.has(id)) {
    loi.push(`id trùng: ${id}`);
    return;
  }
  daCo.add(id);
  if (!vaoJSON.isWellFormed()) {
    loi.push(`${id}: vaoJSON không well-formed (surrogate lẻ thô)`);
    return;
  }
  const raJSON = JSON.stringify(maskPiiDeep(JSON.parse(vaoJSON)));
  ca.push({ id, vaoJSON, raJSON });
}
// themGT: vao là giá trị JS, văn bản = JSON.stringify (surrogate lẻ ⇒ escape).
const themGT = (id, v) => them(id, JSON.stringify(v));

// ── m6: sáu ca Node offline của spec §12.1 M6 ───────────────────────────────
const M6 = [
  ['m6-thuong', 'foo@bar.com', 'fo***@bar.com'],
  ['m6-ngan', 'a@x.co', 'a***@x.co'],
  ['m6-nhay-kep', '"a@b"@x.com', '"a***@b"'],
  ['m6-nhieu-a-con', 'abc@x@y.com', 'ab***@x'],
  ['m6-unicode', NGUYEN + '@x.com', 'ng***@x.com'],
  ['m6-ngoai-bmp', 'a' + MAT_CUOI + '@x.com', 'a' + cu(0xd83d) + '***@x.com'],
];
for (const [id, email, muon] of M6) {
  themGT(id, { email });
  const ra = JSON.parse(ca[ca.length - 1].raJSON).email;
  if (ra !== muon) {
    loi.push(`${id}: maskPiiDeep ra ${JSON.stringify(ra)}, spec M6 ghi ${JSON.stringify(muon)}`);
  }
}

// ── email: tập email hợp lệ theo isEmail(s, {}) ─────────────────────────────
const L = (n, c = 'a') => c.repeat(n);
const ungVien = [];
// 64 ca KS2 isemail-offline.cjs (cùng thứ tự).
ungVien.push(
  'a@x.com', 'A@X.COM', 'a+b@x.com', "a!#$%&'*+/=?^_`{|}~-@x.com", 'a.b@x.com', 'a..b@x.com', '.a@x.com', 'a.@x.com',
  '"a b"@x.com', '"a@b"@x.com', 'a b@x.com', 'a\t@x.com', 'a@x.com\n', ' a@x.com', 'a@x.com ',
  'a@x.c', 'a@x.co', 'a@x.123', 'a@x.c0m', 'a@localhost', 'a@x', 'a@x.com.', 'a@-x.com', 'a@x-.com', 'a@x_y.com',
  'a@xn--bcher-kva.de', 'a@b' + cp(0xfc) + 'cher.de', NGUYEN + '@x.com', MAT_CUOI + '@x.com', 'a@' + MAT_CUOI + '.com',
  'a@x.c' + cp(0xf6) + 'm', 'a' + cp(0xff20) + 'x.com', 'a@[1.2.3.4]', 'a@1.2.3.4', 'a@[IPv6:::1]',
  'A <a@x.com>', 'a@b@x.com', '@x.com', 'a@', '',
  L(64) + '@x.com', L(65) + '@x.com', 'a@' + L(63) + '.com', 'a@' + L(64) + '.com',
  'a@' + (L(63) + '.').repeat(3) + L(57) + '.com', 'a@' + (L(63) + '.').repeat(3) + L(58) + '.com',
  L(64) + '@' + (L(63) + '.').repeat(2) + L(56) + '.com',
  'a@x.comm' + L(60), 'a@x.' + L(64), 'a@x.c-m', 'a@x.-com', 'user_049921@flashsale.com', 'USER_049921@FLASHSALE.COM',
  'a@x..com', 'a@.x.com', 'a"b@x.com', 'a' + BS + 'b@x.com', 'a(b)@x.com', 'a,b@x.com', 'a;b@x.com', 'a:b@x.com',
  'a[b]@x.com', 'a<b>@x.com',
);
// Lớp ký tự biên của bốn regex của isEmail/isFQDN (spec §12.5.1), cộng ASCII
// in được và khoảng trắng JS, ở mười vị trí.
const kyTuBien = [
  0xa0, 0xa1, 0xa8, 0xa9, 0xaa, 0xe9, 0x17f, 0x130, 0x212a, 0x1ec5, 0xd7ff, 0xe000, 0xf8ff, 0xf900, 0xfdcf,
  0xfdd0, 0xfdef, 0xfdf0, 0xffef, 0xfff0, 0xff01, 0xff20, 0xff5e, 0xff5f, 0xfb00, 0x1f600, 0x10000, 0x10ffff,
  0xd800, 0xdbff, 0xdc00, 0xdfff,
  0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x1680, 0x2000, 0x200a, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff,
];
for (let c = 0x20; c <= 0x7e; c++) {
  kyTuBien.push(c);
}
const viTri = [
  (c) => 'a' + c + 'b@x.com', (c) => c + '@x.com', (c) => c + c + c + '@x.com', (c) => 'ab' + c + '@x.com',
  (c) => c + 'a@x.com', (c) => '"a' + c + 'b"@x.com', (c) => 'a@x' + c + 'y.com', (c) => 'a@' + c + '.com',
  (c) => 'a@x.c' + c + 'm', (c) => 'a@x.co' + c,
];
for (const n of kyTuBien) {
  // Surrogate lẻ dựng bằng đơn vị; mã khác dựng bằng code point.
  const c = n >= 0xd800 && n <= 0xdfff ? cu(n) : cp(n);
  for (const f of viTri) {
    ungVien.push(f(c));
  }
}
// Nháy kép.
ungVien.push(
  '"a"@x.com', '""@x.com', '"@x.com', '"a' + BS + '"b"@x.com', '"a' + BS + BS + 'b"@x.com', '"a@b@c"@x.com',
  '"@"@x.com', '"@@"@x.com', '"ab"c@x.com', 'a"b"@x.com', '"' + NGUYEN + '"@x.com', '"' + MAT_CUOI + '"@x.com',
  '" "@x.com', '"a@"@x.com', '"@a"@x.com', '"' + E_SAC + '@' + E_SAC + '"@x.com', '"a.b"@x.com', '"a..b"@x.com',
);
// Nhãn, TLD.
ungVien.push(
  'a@' + L(63, 'b') + '.com', 'a@' + L(64, 'b') + '.com', 'a@x.xn--', 'a@x.xn-1', 'a@x.xn--p1ai', 'a@x.co1',
  'a@x.c_m', 'a@x-y.com', 'a@x--y.com', 'a@x.' + E_SAC + E_SAC, 'a@x.' + cp(0x17f) + 's', 'a@x.' + MAT_CUOI + 'm',
  'a@' + MAT_CUOI + MAT_CUOI + '.com', 'ab@' + MAT_CUOI + '.' + MAT_CUOI + 'x.com', 'a@d' + cp(0x111) + '.vn',
  'a@X.COM', 'a@x.COM', 'a@sub.x.co.uk', 'a@1x.com', 'a@x1.com', 'a@x.c', 'a@x.cc',
);
// Chữ hoa ASCII và ngoài ASCII.
ungVien.push(
  NGUYEN.toUpperCase() + '@X.COM', cp(0xc4) + '@x.de', cp(0xc4, 0xd6, 0xdc) + '@x.de', 'Ab@x.com', 'ABC@x.com',
  cp(0x130) + 'a@x.com', cp(0x212a) + 'b@x.com',
);
// Độ dài user 64/65 byte, tổng 254/255 đơn vị UTF-16.
ungVien.push(
  L(32, E_SAC) + '@x.com', L(33, E_SAC) + '@x.com', L(21, E_MU_NGA) + '@x.com', L(22, E_MU_NGA) + '@x.com',
  L(63) + E_SAC + '@x.com', L(62) + E_SAC + '@x.com', L(16, MAT_CUOI) + '@x.com',
);
// domainDai(n): domain dài đúng n đơn vị, nhãn 'b' tối đa 63, TLD "com".
function domainDai(n) {
  const nhan = [];
  let con = n - 4; // độ dài phần trước ".com"
  while (con > 63) {
    const k = con - 64 >= 1 ? 63 : 62; // chừa ít nhất một ký tự cho nhãn sau
    nhan.push(L(k, 'b'));
    con -= k + 1;
  }
  nhan.push(L(con, 'b'));
  const d = nhan.join('.') + '.com';
  if (d.length !== n) {
    loi.push(`domainDai(${n}) dài ${d.length}`);
  }
  return d;
}
for (const tong of [253, 254, 255]) {
  ungVien.push(L(64) + '@' + domainDai(tong - 65)); // user 64 byte
  ungVien.push('a@' + domainDai(tong - 2));
  ungVien.push(L(31, E_SAC) + '@' + domainDai(tong - 32)); // user 62 byte, 31 đơn vị
}
// Phần user ngắn (0–4 đơn vị, có ngoài ASCII và ngoài BMP) ghép với domain.
const userNgan = [
  '', 'a', 'ab', 'abc', 'abcd', E_SAC, E_SAC + E_SAC, E_SAC + E_SAC + E_SAC, 'a' + E_SAC, E_SAC + 'a', E_MU_NGA,
  E_MU_NGA + E_MU_NGA + E_MU_NGA, NGUYEN, 'ng', cp(0xfb00), cp(0x130), 'A', 'AB', 'ABC', 'user_049900',
  '"a"', '"ab"', '"abc"', '"a@b"', '"@"', '""', '"' + E_SAC + E_SAC + '"', 'a.b', 'a+b', 'a-b', '_', '__a',
  MAT_CUOI, 'a' + MAT_CUOI,
];
const domainNgan = [
  'x.com', 'x.co', 'b' + cp(0xfc) + 'cher.de', MAT_CUOI + '.com', 'x.' + cp(0x17f) + 's', 'x.' + E_SAC + E_SAC, 'X.COM',
  'xn--bcher-kva.de', 'a.b.c.d.e.fg', 'x.xn-1', 'd' + cp(0x111) + '.vn', 'flashsale.com', 'x.y',
];
for (const u of userNgan) {
  for (const d of domainNgan) {
    ungVien.push(u + '@' + d);
  }
}
// Không có '@'.
ungVien.push('abc', E_SAC + 'x.com', 'a' + cp(0xff20) + 'b');

const daThu = new Set();
let soEmail = 0;
for (const s of ungVien) {
  if (daThu.has(s)) {
    continue;
  }
  daThu.add(s);
  let qua;
  try {
    qua = isEmail(s);
  } catch {
    qua = false; // URIError của encodeURI (surrogate lẻ): Nest trả 500, không tới audit
  }
  if (qua !== true) {
    continue;
  }
  soEmail++;
  themGT(`email-${String(soEmail).padStart(4, '0')}`, { email: s });
}

// ── pii: mọi tên của PII_FIELD_NAMES × kiểu giá trị ─────────────────────────
// Văn bản giá trị (JSON): số và escape giữ đúng chữ của văn bản.
const GIA_TRI = [
  ['chuoi-dai', '"0912345678"'],
  ['chuoi-3', '"abc"'],
  ['chuoi-4', '"abcd"'],
  ['chuoi-rong', '""'],
  ['chuoi-a-con', '"p@ssW0rd123"'],
  ['chuoi-a-con-dau', '"@x.com"'],
  ['chuoi-a-con-cuoi', '"abc@"'],
  ['chuoi-hai-a-con', '"abc@x@y"'],
  ['chuoi-unicode', JSON.stringify(NGUYEN + '@x.com')],
  ['chuoi-3-unicode', JSON.stringify(L(3, E_MU_NGA))], // 3 đơn vị UTF-16, 9 byte
  ['chuoi-4-unicode', JSON.stringify(L(4, E_MU_NGA))],
  ['chuoi-cap-don', JSON.stringify(MAT_CUOI)], // 2 đơn vị, 4 byte
  ['chuoi-cap-surrogate', JSON.stringify('12' + MAT_CUOI + '345')],
  ['chuoi-cap-dau', JSON.stringify(MAT_CUOI + '12345')],
  ['chuoi-cap-cuoi', JSON.stringify('12345' + MAT_CUOI)],
  ['chuoi-surrogate-le', '"ab' + esc(0xd800) + 'cd@x' + esc(0xdc00) + '"'],
  ['chuoi-dieu-khien', '"a' + esc(0x0) + 'b' + BS + 'n@' + BS + 't' + esc(0x1f) + '"'],
  ['so', '912345678'],
  ['so-ngan', '123'],
  ['so-0', '0'],
  ['so-am-0', '-0'],
  ['so-am', '-12.5'],
  ['so-1e21', '1e21'],
  ['so-thap-phan', '0.000001'],
  ['so-1e-7', '1e-7'],
  ['so-1.0', '1.0'],
  ['so-tran', '1e400'],
  ['so-tran-am', '-1e400'],
  ['true', 'true'],
  ['false', 'false'],
  ['null', 'null'],
  ['object', '{"a":1,"email":"abc@x.com"}'],
  ['object-rong', '{}'],
  ['mang', '[1,"abc@x.com"]'],
  ['mang-rong', '[]'],
];
for (const ten of TEN_PII) {
  for (const [loai, vb] of GIA_TRI) {
    them(`pii-${ten}-${loai}`, `{${JSON.stringify(ten)}:${vb}}`);
  }
}
// Hai key PII cùng object, có key thường xen giữa.
them('pii-nhieu-khoa', '{"name":"Nguyen","email":"abc@x.com","phone":"0912345678","password":"Abcd1234","note":"giu"}');

// ── khoa: key thường, key gần giống tên PII ─────────────────────────────────
for (const [id, k] of [
  ['sid', 'sid'], ['reason', 'reason'], ['ip', 'ip'], ['ipAddress', 'ipAddress'], ['name', 'name'],
  ['Email', 'Email'], ['EMAIL', 'EMAIL'], ['e-mail', 'e-mail'], ['userEmail', 'userEmail'],
  ['email_address', 'email_address'], ['email-trang-sau', 'email '], ['email-trang-truoc', ' email'],
  ['emai', 'emai'], ['emails', 'emails'], ['Phone', 'Phone'], ['PHONE', 'PHONE'], ['phoneNumbers', 'phoneNumbers'],
  ['passwords', 'passwords'], ['Password', 'Password'], ['tokens', 'tokens'], ['idnumber', 'idnumber'],
  ['IdNumber', 'IdNumber'], ['cmnd-trang-sau', 'cmnd '], ['CCCD', 'CCCD'], ['addr', 'addr'], ['secretKey', 'secretKey'],
  ['apikey', 'apikey'], ['API_KEY', 'API_KEY'], ['rong', ''],
]) {
  them(`khoa-${id}`, `{${JSON.stringify(k)}:"abc@x.com"}`);
}
them('khoa-object-con', '{"Email":{"email":"abc@x.com","phone":"0912345678"}}');

// ── long: lồng ──────────────────────────────────────────────────────────────
them('long-object', '{"user":{"email":"abc@x.com","profile":{"phone":"0912345678","name":"A"}},"x":1}');
them('long-mang-object', '[{"email":"abc@x.com"},{"phone":"0912345678"},{"a":[{"token":"t"}]}]');
them('long-mang-mang', '[[["abc@x.com"]],[[{"email":"abc@x.com"}]]]');
them('long-pii-la-object', '{"email":{"email":"abc@x.com"},"phone":[{"phone":"0912345678"}]}');
them('long-sau-50', '{"a":'.repeat(49) + '{"email":"abc@x.com"}' + '}'.repeat(49));
them('long-mang-sau-50', '['.repeat(50) + '{"phone":"0912345678"}' + ']'.repeat(50));
them('long-object-trong-mang-trong-object', '{"ds":[1,{"email":"ab@c"},[{"secret":null}]],"n":null}');

// ── gt: giá trị gốc không phải object ───────────────────────────────────────
for (const [id, vb] of [
  ['gt-null', 'null'], ['gt-true', 'true'], ['gt-false', 'false'], ['gt-so', '1.50'], ['gt-so-tran', '1e400'],
  ['gt-chuoi', '"abc@x.com"'], ['gt-mang-rong', '[]'], ['gt-object-rong', '{}'], ['gt-mang', '[null,1,"a",{}]'],
  ['gt-khoang-trang', ' \t\n\r{"email" : "abc@x.com" , "a" : [ 1 , 2 ] }\n '],
]) {
  them(id, vb);
}

// ── thu-tu: thứ tự Object.keys, key trùng, escape trong key ────────────────
them('thu-tu-chi-so', '{"b":1,"10":2,"2":3,"email":"abc@x.com","0":4}');
them('thu-tu-chi-so-bien', '{"b":1,"4294967295":2,"4294967294":3,"01":4,"-1":5}');
them('thu-tu-chi-so-pii', '{"phone":"0912345678","1":{"email":"abc@x.com"},"0":"x"}');
them('thu-tu-trung-email', '{"email":"x","email":"yyyy@z"}');
them('thu-tu-trung-vi-tri-dau', '{"a":1,"email":"abc@x.com","b":2,"a":3}');
them('thu-tu-trung-pii-roi-thuong', '{"email":"abc@x.com","x":1,"email":{"a":1}}');
them('thu-tu-key-escape', '{"em' + esc(0x61) + 'il":"abc@x.com","ph' + BS + 'u006Fne":"0912345678"}');
them('thu-tu-key-surrogate-le', '{"' + esc(0xd800) + '":"abc@x.com","email' + esc(0xdfff) + '":1}');
them('thu-tu-key-ngoai-bmp', JSON.stringify({ [MAT_CUOI]: 'abc@x.com', ['email' + MAT_CUOI]: 'a@b' }));
them('thu-tu-key-dieu-khien', '{"a' + BS + 'nb":1,"' + BS + '"":2,"' + BS + BS + '":3,"' + BS + '/":4}');

// ── proto: __proto__ là key thường của JSON.parse, maskPiiDeep gán qua setter ─
them('proto-object', '{"__proto__":{"email":"abc@x.com"},"a":1}');
them('proto-so', '{"a":1,"__proto__":1,"b":2}');
them('proto-null', '{"__proto__":null,"email":"q@q"}');
them('proto-mang', '[{"__proto__":[1]},{"x":{"__proto__":{},"y":2}}]');
them('proto-long', '{"__proto__":{"__proto__":{"phone":"0912345678"}},"z":0}');
them('proto-escape', '{"' + BS + 'u005f_proto__":{"a":1},"b":2}');
them('proto-constructor', '{"constructor":{"email":"q@q"},"prototype":{"phone":"0912345678"},"toString":1}');
them('proto-trung', '{"__proto__":1,"a":2,"__proto__":{"b":3}}');

// ── so: số ở chỗ không mask (JSON.stringify của số) ─────────────────────────
for (const [id, vb] of [
  ['so-1.0', '1.0'], ['so-1e21', '1e21'], ['so-1e20', '1e20'], ['so-1e-7', '1e-7'], ['so-1e-6', '1e-6'],
  ['so-lon', '123456789012345678901'], ['so-0.1', '0.1'], ['so-am-0', '-0'], ['so-tran', '1e400'],
  ['so-tran-am', '-1e400'], ['so-min', '5e-324'], ['so-max', '1.7976931348623157e308'], ['so-E-hoa', '1E+2'],
  ['so-mu-am', '25e-1'], ['so-0.30000000000000004', '0.30000000000000004'], ['so-am-nho', '-1.5e-300'],
]) {
  them(id, `{"n":${vb},"phone":${vb}}`);
}

// ── chuoi: chuỗi ở chỗ không mask (QuoteJSONString của JSON.stringify) ─────
const dieuKhien = [];
for (let n = 0; n < 0x20; n++) {
  dieuKhien.push(esc(n));
}
them('chuoi-dieu-khien', `{"s":"${dieuKhien.join('')}"}`);
them('chuoi-escape-ngan', '{"s":"' + BS + '"' + BS + BS + BS + '/' + BS + 'b' + BS + 'f' + BS + 'n' + BS + 'r' + BS + 't"}');
them('chuoi-html-dong', JSON.stringify({ s: '<a>&' + cp(0x2028) + cp(0x2029) + cp(0x7f) + cp(0x85) }));
them('chuoi-surrogate-le', '{"s":"' + esc(0xd800) + 'x' + esc(0xdbff) + BS + 'uDC00' + 'y' + esc(0xdfff) + '"}');
them('chuoi-cap-escape', '{"s":"' + esc(0xd83d) + esc(0xde00) + '","email":"a' + esc(0xd83d) + esc(0xde00) + '@x.com"}');
them('chuoi-nguoc-cap', '{"s":"' + esc(0xde00) + esc(0xd83d) + '","email":"' + esc(0xde00) + esc(0xd83d) + '@x.com"}');
them('chuoi-email-surrogate-le', '{"email":"a' + esc(0xd800) + '@x.com","phone":"' + esc(0xdc00) + '1234"}');
them('chuoi-unicode-tho', JSON.stringify({ s: NGUYEN + MAT_CUOI + cp(0x10ffff) + cp(0xfeff) }));

// ── hai-a: new_value của 2a/2b (byte JSON.stringify do iam/auth dựng) ──────
const SID = '0f8b4c2e-3d1a-4b6f-9e2d-7a5c1b3e9f00';
themGT('hai-a-sid', { sid: SID });
themGT('hai-a-sid-reason', { sid: SID, reason: 'missing_session' });
themGT('hai-a-sid-reason-reuse', { sid: SID, reason: 'refresh_token_reuse_detected' });
themGT('hai-b-ip', { ip: '10.120.5.9' });
themGT('hai-b-ip-reason', { ip: '10.120.5.9', reason: 'wrong_password' });
themGT('hai-b-ip-reason-user-not-found', { ip: '::ffff:127.0.0.1', reason: 'user_not_found' });
themGT('hai-b-ip-latin1', { ip: '10.1.' + cp(0xe9) + '.' + cp(0xff), reason: 'wrong_password' });
themGT('hai-b-ip-ky-tu-la', { ip: '<a>&"' + BS + cp(0x2028), reason: 'wrong_password' });
themGT('hai-b-registered', { email: 'user_049900@flashsale.com' });

// ── van-ban: email lẫn trong chuỗi tự do (Nest 475ac71, commit 7445e40:
// maskPiiDeep gọi maskEmailsInText cho MỌI chuỗi không thuộc key PII) ──────
const vanBan = [...daThu];
vanBan.push(
  'gửi mail tới an.nguyen@example.com thất bại', 'a@b.co c@d.org,e@f.io;g.h@i.j.kl', 'x@y.c', 'abc@x.co.uk',
  'ab@x-y.com', 'A@B.CO', 'Ab@Cd.Ef', '@@x.com', 'a@@x.com', 'a@x.com@y.com', '1@2.34', 'a@2.com', 'a@b-.com',
  'a@-b.com', 'a@b..com', 'a@.b.com', 'a@b.c-d', 'a@b.cd1', 'a@b.cde.', 'a.b.c.d@e.fg', '%+@a.bc', '+@a.bc',
  'a_b@c_d.ef', 'mailto:abc@x.com', '<abc@x.com>', '"abc"@x.com', E_SAC + 'abc@x.com', 'abc' + E_SAC + '@x.com',
  'abc@x' + E_SAC + '.com', 'abc@x.co' + E_SAC, 'abc@x.com' + MAT_CUOI, MAT_CUOI + 'abc@x.com', 'ab' + cu(0xd800) + 'cd@x.com',
  'SKU-A hết hàng @ 20:00', 'a@b', '', 'a'.repeat(200) + '@' + 'b'.repeat(200) + '.com',
);
let soVanBan = 0;
for (const s of vanBan) {
  soVanBan++;
  themGT(`van-ban-${String(soVanBan).padStart(4, '0')}`, { note: s });
}
themGT('van-ban-goc', 'liên hệ ab.cd@x.com');
themGT('van-ban-mang', ['m@x.com', 1, null, true, 'không có email', ['n.o@p.qr']]);
themGT('van-ban-long', { a: { b: ['m@x.com', { email: 'p.q@r.st', s: 'r.s@t.uv', phone: 'x@y.zz' }] }, 'k@x.com': 'v@x.com' });

// ── kiểm ────────────────────────────────────────────────────────────────────
for (const ten of TEN_PII) {
  if (!ca.some((c) => c.id === `pii-${ten}-chuoi-dai`)) {
    loi.push(`thiếu ca pii-${ten}-chuoi-dai`);
  }
}
for (const c of ca) {
  if (c.id.startsWith('email-')) {
    const e = JSON.parse(c.vaoJSON).email;
    if (isEmail(e) !== true) {
      loi.push(`${c.id}: không qua isEmail`);
    }
  }
}
if (soEmail < 300) {
  loi.push(`chỉ ${soEmail} email qua isEmail, muốn ≥ 300`);
}
if (loi.length) {
  console.error(loi.join('\n'));
  process.exit(1);
}

const ra = [JSON.stringify({ _dau: { node: process.version, script: 'scripts/probe/p-pii.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } })];
for (const c of ca) {
  ra.push(JSON.stringify({ id: c.id, vaoJSON: c.vaoJSON, raJSON: c.raJSON }));
}
process.stdout.write(ra.join('\n') + '\n');
