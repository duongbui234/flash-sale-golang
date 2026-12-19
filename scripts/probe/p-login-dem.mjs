#!/usr/bin/env node
// scripts/probe/p-login-dem.mjs
//
// SP2 lát 2b, Task 6 (spec SP2 §12.1 M8, §6.2, §12.5.1 dòng `parseInt`; A12;
// hợp đồng 2b §2 Task 6): giá trị `login_attempts:*` lạ (chỉ có khi ghi Redis
// tay) có làm login bị khoá không? AuthService.login khoá email khi
// `!!emailAttempts && parseInt(emailAttempts) >= 5`, khoá IP khi
// `!!ipAttempts && parseInt(ipAttempts) >= 20` (auth.service.ts:80-82).
// iam/auth (parseIntJS, khoaDem của dem.go) phải ra y hệt; test Go đọc corpus
// probe này in, không chép tay giá trị kỳ vọng.
//
// Oracle OFFLINE, không nối Nest, Redis hay DB nào:
//   - parseInt: hàm parseInt THẬT của V8 (Node v24.15.0), gọi không radix
//     như Nest;
//   - khoa5, khoa20: AuthService.login THẬT của dist với Redis giả trả giá trị
//     của ca cho GET login_attempts:email:* (khoa5) hay GET
//     login_attempts:ip:* (khoa20), key kia vắng (null). Prisma giả trả một
//     user có cột password rỗng: bcrypt.compare THẬT ra false ngay, không băm
//     (spec §12 "Node offline" mục 4), nên login luôn đi tới chỗ xét khoá.
//     Bị khoá ⇒ UnauthorizedException với đúng msg khoá; không khoá ⇒ login
//     gọi INCR (incrementLoginAttempts), Redis giả ném dấu để dừng ở đó.
//
// Giá trị chuỗi đưa vào là chuỗi ioredis trả cho GET: Redis giữ byte, ioredis
// giải UTF-8, nên chuỗi luôn hợp lệ UTF-16 (không surrogate lẻ). Go đọc byte
// UTF-8 của chính chuỗi đó.
//
// Dòng 1: {"_dau":{"node","script","ghiChu"}} (hợp đồng 2b §0). Mỗi dòng sau
// (hợp đồng 2b §2 Task 6):
//   {"id","u16":[đơn vị UTF-16…],"parseInt":<số>|"NaN","khoa5":bool,"khoa20":bool}
// parseInt là JSON.stringify của số khi hữu hạn (−0 ghi 0); NaN ghi "NaN";
// ±Infinity (JSON không có) ghi "Infinity"/"-Infinity".
//
// Tự kiểm TRƯỚC khi in (sai thì exit 1, không in gì ra stdout): phiên bản
// Node; tập khoảng trắng mà parseInt bỏ qua ở đầu (quét mọi code point) trùng
// hằng KHOANG_TRANG (25 code point của StrWhiteSpaceChar); khoa5/khoa20 của
// AuthService trùng biểu thức `!!v && parseInt(v) >= 5 / 20` ở mọi ca, và
// AuthService gửi GET email rồi GET ip (rồi INCR email khi không khoá); bảy
// ví dụ của spec §12.1 M8 cho đúng giá trị đã ghi; id không trùng.
//
// Tất định. Chạy (từ gốc repo Go; Node v24.15.0, backend đã build):
//   node scripts/probe/p-login-dem.mjs > internal/iam/auth/testdata/parseint-node.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NODE_CAN = 'v24.15.0';
if (process.version !== NODE_CAN) {
  console.error(`p-login-dem: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(1);
}

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { Logger } = req('@nestjs/common');
const { AuthService } = req(path.join(NEST_BACKEND, 'dist', 'modules/auth/auth.service.js'));
Logger.overrideLogger(false);

const MSG_KHOA_EMAIL = 'Tài khoản bị tạm khóa do sai quá 5 lần. Vui lòng thử lại sau 15 phút.';
const MSG_KHOA_IP = 'IP bị tạm khóa do sai quá nhiều lần. Vui lòng thử lại sau 1 giờ.';
const EMAIL = 'dem@dem.test';
const IP = '10.123.0.1';
const KEY_EMAIL = `login_attempts:email:${EMAIL}`;
const KEY_IP = `login_attempts:ip:${IP}`;

const loi = [];
const kiem = (dk, msg) => {
  if (!dk) loi.push(msg);
};
const cp = (...xs) => String.fromCodePoint(...xs);
const hex4 = (c) => c.toString(16).padStart(4, '0');

// ── Khoảng trắng JS (StrWhiteSpaceChar = WhiteSpace + LineTerminator) ──
const KHOANG_TRANG = [
  0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006,
  0x2007, 0x2008, 0x2009, 0x200a, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff,
];
// Code point gần khoảng trắng mà parseInt KHÔNG bỏ qua (điều khiển, NEL, ZWSP, BOM ngược…).
const KHONG_KHOANG_TRANG = [
  0x00, 0x01, 0x08, 0x0e, 0x1c, 0x1d, 0x1e, 0x1f, 0x7f, 0x85, 0xad, 0x180e, 0x200b, 0x200c, 0x200d, 0x2060,
  0x3164, 0xfffd, 0xfffe, 0xff10,
];
const quet = [];
for (let c = 0; c <= 0x10ffff; c++) {
  if (c >= 0xd800 && c <= 0xdfff) continue;
  // "-7": '+', '0' hay chữ số đứng trước không ra −7, chỉ khoảng trắng mới bị bỏ qua.
  if (parseInt(cp(c) + '-7') === -7) quet.push(c);
}
kiem(
  JSON.stringify(quet) === JSON.stringify(KHOANG_TRANG),
  `tập khoảng trắng của parseInt (${quet.map(hex4).join(' ')}) khác hằng KHOANG_TRANG`,
);
for (const c of KHONG_KHOANG_TRANG) kiem(!quet.includes(c), `U+${hex4(c)} nằm trong tập khoảng trắng`);

// ── Ca ──
const CA = [];
const them = (id, s) => CA.push([id, s]);
// Bảy ví dụ của spec §12.1 M8 (giá trị ghi ở SPEC; probe kiểm).
const SPEC = [
  ['spec-5abc', '5abc', 5],
  ['spec-0x14', '0x14', 20],
  ['spec-5.9', '5.9', 5],
  ['spec-nbsp-5', cp(0xa0) + '5', 5],
  ['spec-1e3', '1e3', 1],
  ['spec-am-5', '-5', -5],
  ['spec-abc', 'abc', NaN],
];
for (const [id, s] of SPEC) them(id, s);
// Thập phân, mũ, ký tự hỏng ở giữa.
for (const s of [
  '0', '1', '4', '5', '6', '19', '20', '21', '100', '05', '0020', '007', '010', '08', '4.999', '19.99', '20.0',
  '.5', '5.', '0.5e2', '4e1', '2e1', '5e-1', '1e', 'e5', '1.2.3', '1_000', '1,000', '123abc', '20abc', '5 ',
  '2 0', '20' + cp(0) + '1',
]) {
  them('thap-phan-' + s.replace(/[^0-9A-Za-z.]/g, (x) => '_' + hex4(x.codePointAt(0))), s);
}
// Dấu.
for (const [id, s] of [
  ['cong-5', '+5'], ['cong-20', '+20'], ['tru-20', '-20'], ['cong-19', '+19'], ['tru-tru-5', '--5'],
  ['cong-tru-5', '+-5'], ['tru-cong-5', '-+5'], ['tru-cach-5', '- 5'], ['cong-cach-5', '+ 5'],
  ['chi-cong', '+'], ['chi-tru', '-'], ['tru-0', '-0'], ['cong-0', '+0'], ['tru-abc', '-abc'],
  ['cach-tru-20', ' -20'], ['cach-cong-20', ' +20'],
]) {
  them('dau-' + id, s);
}
// Cơ số 16 ("0x"/"0X" sau dấu).
for (const [id, s] of [
  ['0X14', '0X14'], ['0x13', '0x13'], ['0x5', '0x5'], ['0x4', '0x4'], ['0x05', '0x05'], ['0x0014', '0x0014'],
  ['chi-0x', '0x'], ['chi-0X', '0X'], ['0xg', '0xg'], ['0x14g', '0x14g'], ['0x-14', '0x-14'],
  ['0-cach-x14', '0 x14'], ['00x14', '00x14'], ['0xx14', '0xx14'], ['0x.5', '0x.5'], ['0x1p4', '0x1p4'],
  ['cong-0x14', '+0x14'], ['tru-0x14', '-0x14'], ['tru-0x4', '-0x4'], ['cach-0x14', '  0x14'],
  ['0xFFFFFFFF', '0xFFFFFFFF'], ['2mu53-tru-1', '0x1fffffffffffff'], ['2mu53-cong-1', '0x20000000000001'],
  ['2mu53-cong-3', '0x20000000000003'], ['f-256', '0x' + 'f'.repeat(256)], ['0-300-14', '0x' + '0'.repeat(300) + '14'],
  ['2mu1020', '0x1' + '0'.repeat(255)], ['max-float', '0xfffffffffffff8' + '0'.repeat(242)],
  ['duoi-trung-diem-max', '0xfffffffffffffb' + 'f'.repeat(242)], ['trung-diem-max', '0xfffffffffffffc' + '0'.repeat(242)],
]) {
  them('hex-' + id, s);
}
// Thập phân lớn: làm tròn và tràn.
for (const [id, s] of [
  ['int64-max', '9223372036854775807'], ['int64-min', '-9223372036854775808'], ['2mu53-cong-1', '9007199254740993'],
  ['2mu53-cong-3', '9007199254740995'], ['30-chu-so', '123456789012345678901234567890'],
  ['1e308', '1' + '0'.repeat(308)], ['1e309', '1' + '0'.repeat(309)], ['max-float', '17976931348623157' + '0'.repeat(292)],
  ['qua-max-float', '17976931348623159' + '0'.repeat(292)], ['0-400-5', '0'.repeat(400) + '5'],
  ['0-400-20', '0'.repeat(400) + '20'], ['1-400', '1'.repeat(400)], ['tru-1e309', '-1' + '0'.repeat(309)],
]) {
  them('lon-' + id, s);
}
// Rỗng, chữ, chữ số không phải ASCII.
for (const [id, s] of [
  ['rong', ''], ['Infinity', 'Infinity'], ['tru-Infinity', '-Infinity'], ['NaN', 'NaN'], ['null', 'null'],
  ['true', 'true'], ['0b101', '0b101'], ['0o17', '0o17'], ['1n', '1n'], ['fullwidth-5', cp(0xff15)],
  ['arab-5', cp(0x665)], ['ba-tu-5', cp(0x6f5)], ['mu-5', cp(0x2075)], ['toan-hoc-5', cp(0x1d7d3)],
  ['5-toan-hoc-5', '5' + cp(0x1d7d3)], ['emoji-5', cp(0x1f600) + '5'], ['5-emoji', '5' + cp(0x1f600)],
  ['thay-the-5', cp(0xfffd) + '5'],
]) {
  them('khac-' + id, s);
}
// Mỗi khoảng trắng JS đứng trước "20"; một ca có đủ 25; khoảng trắng ở cuối.
for (const c of KHOANG_TRANG) them(`ws-u${hex4(c)}-20`, cp(c) + '20');
them('ws-tat-ca-5', KHOANG_TRANG.map((c) => cp(c)).join('') + '5');
them('ws-tat-ca-0x14', KHOANG_TRANG.map((c) => cp(c)).join('') + '0x14');
them('ws-sau-dau', '-' + cp(0xa0) + '5');
for (const c of [0x20, 0xa0, 0xfeff]) them(`ws-cuoi-u${hex4(c)}`, '20' + cp(c));
// Code point gần khoảng trắng mà parseInt không bỏ qua.
for (const c of KHONG_KHOANG_TRANG) them(`khong-ws-u${hex4(c)}-20`, cp(c) + '20');

// ── AuthService.login THẬT trên Redis giả ──
const DAU_DUNG = new Error('p-login-dem: login đã tới INCR (không khoá)');
let vet = [];
let giaTri = new Map();
const redisGia = {
  async get(k) {
    vet.push(['get', k]);
    return giaTri.has(k) ? giaTri.get(k) : null;
  },
  async incr(k) {
    vet.push(['incr', k]);
    throw DAU_DUNG;
  },
  async expire() {
    throw new Error('p-login-dem: EXPIRE không được tới');
  },
  async del() {
    throw new Error('p-login-dem: DEL không được tới (mật khẩu luôn sai)');
  },
};
const prismaGia = { user: { findUnique: async () => ({ id: 'p-login-dem-uid', role: 'USER', password: '' }) } };
const khongDung = new Proxy({}, { get: (_, k) => { throw new Error(`p-login-dem: không được dùng .${String(k)}`); } });
const auditGia = { log: () => {} };
const auth = new AuthService(prismaGia, khongDung, { getClient: () => redisGia }, khongDung, auditGia, khongDung, { disconnectSession() {} }); // 475ac71: RealtimeSessionRegistry

// khoa: login với key `key` mang giá trị s (key kia vắng). true ⇔ ném msg khoá của key đó.
async function khoa(key, s, msg) {
  vet = [];
  giaTri = new Map([[key, s]]);
  let e;
  try {
    await auth.login({ email: EMAIL, password: 'SaiMatKhau1' }, IP);
    e = new Error('login không ném');
  } catch (x) {
    e = x;
  }
  const haiGet = JSON.stringify(vet.slice(0, 2)) === JSON.stringify([['get', KEY_EMAIL], ['get', KEY_IP]]);
  if (e === DAU_DUNG) {
    kiem(haiGet && vet.length === 3 && vet[2][0] === 'incr' && vet[2][1] === KEY_EMAIL, `vết lạ (không khoá): ${JSON.stringify(vet)}`);
    return false;
  }
  kiem(haiGet && vet.length === 2, `vết lạ (khoá): ${JSON.stringify(vet)}`);
  if (e?.message !== msg) {
    loi.push(`login ném lỗi lạ: ${e?.message}`);
    return false;
  }
  return true;
}

const soJSON = (v) => (Number.isNaN(v) ? 'NaN' : v === Infinity ? 'Infinity' : v === -Infinity ? '-Infinity' : v);
const ra = [{ _dau: { node: NODE_CAN, script: 'scripts/probe/p-login-dem.mjs', ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
const daCo = new Set();
for (const [id, s] of CA) {
  kiem(!daCo.has(id), `id trùng: ${id}`);
  daCo.add(id);
  kiem(s.isWellFormed(), `${id}: chuỗi có surrogate lẻ (ioredis không bao giờ trả)`);
  const v = parseInt(s);
  const khoa5 = await khoa(KEY_EMAIL, s, MSG_KHOA_EMAIL);
  const khoa20 = await khoa(KEY_IP, s, MSG_KHOA_IP);
  kiem(khoa5 === (!!s && v >= 5), `${id}: khoa5 ${khoa5} khác !!v && parseInt(v) >= 5`);
  kiem(khoa20 === (!!s && v >= 20), `${id}: khoa20 ${khoa20} khác !!v && parseInt(v) >= 20`);
  const u16 = Array.from({ length: s.length }, (_, i) => s.charCodeAt(i));
  ra.push({ id, u16, parseInt: soJSON(v), khoa5, khoa20 });
}
for (const [id, s, muon] of SPEC) kiem(Object.is(parseInt(s), muon), `${id}: parseInt ra ${parseInt(s)}, spec ghi ${muon}`);

if (loi.length > 0) {
  console.error('p-login-dem: tự kiểm hỏng:\n  ' + loi.join('\n  '));
  process.exit(1);
}
process.stdout.write(ra.map((x) => JSON.stringify(x)).join('\n') + '\n');
console.error(`p-login-dem: ${CA.length} ca; khoa5 ${ra.filter((x) => x.khoa5).length}, khoa20 ${ra.filter((x) => x.khoa20).length}, NaN ${ra.filter((x) => x.parseInt === 'NaN').length}`);
