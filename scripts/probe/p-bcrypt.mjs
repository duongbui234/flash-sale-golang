#!/usr/bin/env node
// scripts/probe/p-bcrypt.mjs
//
// SP2 lát 2b, Task 5 (spec SP2 §6.1, §12.1 M7, §12.5.1 dòng "bcrypt chéo";
// A11; NB-040; KS2 M4 §4, bằng chứng csrf-cookie-dto/07-bcrypt-offline,
// 09-node-kiem-hash-go, kiem-chung/p10_bcrypt_anonymized): bcrypt 6.0.0
// (native) của NestJS băm và so mật khẩu ra sao? internal/iam/auth
// (bamMatKhau, khopMatKhau) phải khớp; test Go đọc corpus này, không chép tay
// giá trị kỳ vọng.
//
// Oracle OFFLINE: nạp bcrypt từ node_modules và đọc hằng DUMMY_HASH từ dist
// của repo NestJS (KHÔNG sửa repo đó, không nối Nest, Redis hay DB nào).
//
// Hai chế độ:
//   node scripts/probe/p-bcrypt.mjs
//       tự kiểm rồi in corpus ra stdout (dòng đầu _dau, mỗi dòng sau một ca).
//       Tất định: muối của ca là 16 byte đầu sha256(id) mã hoá base64 kiểu
//       bcrypt (22 ký tự), mật khẩu thử sinh theo công thức; không ngẫu nhiên,
//       không đường dẫn máy. Hai lượt sinh ra cùng byte.
//   node scripts/probe/p-bcrypt.mjs --kiem <file>
//       chiều Go → Node: đọc file ca gốc (hash do Go băm, test
//       TestBamMatKhau_GhiChoNodeKiem ghi) rồi in mỗi ca một dòng
//       {"id","khop","khop72","khop71"} (không in hash). Ca nào không đúng
//       khop = khop72 = true, khop71 = false ⇒ exit 1.
//
// Định dạng (hợp đồng 2b §2 Task 5). Hash KHÔNG BAO GIỜ ghi liền (quy ước an
// toàn spec §12): tách thành phienBan, cost, muoi22 (22 ký tự muối), bam31
// (31 ký tự băm); test Go ghép lại: "$" + phienBan + "$" + cost hai chữ số +
// "$" + muoi22 + bam31. Script này cũng không chứa chuỗi hash liền: tiền tố
// dựng bằng ghép chuỗi.
//   ca gốc      {"id","matKhau","phienBan":"2b","cost","muoi22","bam31"}: hash
//               Node của matKhau ở cost đó. Mật khẩu thử công khai dài 8, 71,
//               72, 73, 100; cost 4 và 10.
//   ca biến thể như ca gốc (hash Node của matKhau với muối của id), thêm
//               "bienThe" (tên phép đổi chuỗi hash; Go làm y hệt ở
//               apBienTheBcrypt) và "khopNode" = bcrypt.compare(matKhau, hash
//               đã đổi). Phép đổi:
//     phien-ban-2a      "$2a$" thay "$2b$" (đầu vào < 255 byte: cùng thuật toán)
//     phien-ban-2y      "$2y$" thay "$2b$" (bcrypt 6.0.0 chỉ nhận chữ phụ a, b)
//     them-duoi         thêm "x" cuối (Node so cả chuỗi bằng strcmp)
//     cat-cuoi          bỏ ký tự cuối (59 ký tự)
//     muoi-khong-chuan  ký tự thứ 22 của muối đổi sang ký tự kế trong bảng mã:
//                       cùng 16 byte muối, nhưng Node ghi lại muối chuẩn nên
//                       chuỗi ra khác chuỗi lưu
//     cost-dau-cong     cost "04" ghi "+4" (atoi đọc được 4, chuỗi ra vẫn "04")
//     thay-rong, thay-anonymized ("__anonymized__" của anonymize),
//     thay-seed-giu-cho ("!seed-s" + 19 "x": 26 ký tự như hash giữ chỗ của
//     user seed dev), thay-khong-phai-bcrypt ("khong-phai-bcrypt" của DB thử),
//     thay-dummy-nest   (DUMMY_HASH 55 ký tự của auth.service.ts:15, dựng bằng
//                       công thức mà probe kiểm trùng hằng trong dist)
//                       — năm phép "thay-" thay cả chuỗi, bỏ hash gốc.
//   ca biên    (đợt sửa cuối lát 2b, T5-1) như ca gốc, thêm "soKhac": mảng
//               {"matKhau","khop"} — mật khẩu khác và bcrypt.compare của nó
//               với hash của ca. Mật khẩu NGOÀI lớp của DTO (không tới bcrypt
//               qua API), chỉ khoá luật cắt của hai phía:
//     cost4-bien72-giua-rune  71 ASCII rồi é (C3 A9): byte thứ 72 là C3 ⇒ cắt
//                             72 byte giữa rune (è = C3 A8 khớp, ā = C4 81 không)
//     cost4-nul-giua          NUL giữa chuỗi: băm cả NUL và phần sau (tiền tố
//                             trước NUL không khớp)
// khop71: so với 71 ký tự đầu; mật khẩu ngắn hơn 72 ký tự thì bỏ ký tự cuối
// (để "khop71 = false" có nghĩa ở mọi độ dài).
//
// Tự kiểm TRƯỚC khi in (sai thì exit 1, không in gì ra stdout): Node v24.15.0,
// bcrypt 6.0.0; mỗi ca gốc: tiền tố 2b và cost đúng, dài 60, muối ra trùng
// muối vào, bcrypt.getRounds = cost, compare(matKhau) = true, 72 ký tự đầu
// khớp, 71 ký tự đầu (hay bỏ ký tự cuối) không khớp; khopNode của mọi biến thể
// đúng bảng KY_VONG_BIEN_THE; DUMMY_HASH của dist trùng công thức dựng của
// probe (dài 55); không dòng ra nào chứa chuỗi dạng hash bcrypt liền.
//
// Chạy (từ gốc repo Go; cần node_modules và dist của backend; Node v24.15.0):
//   node scripts/probe/p-bcrypt.mjs > internal/iam/auth/testdata/bcrypt-node.jsonl
//   node scripts/probe/p-bcrypt.mjs --kiem <file hash Go>
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';

const NODE_CAN = 'v24.15.0';
const BCRYPT_CAN = '6.0.0';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const SCRIPT = 'scripts/probe/p-bcrypt.mjs';

const doiSo = process.argv.slice(2);
let fileKiem = null;
if (doiSo.length === 2 && doiSo[0] === '--kiem') fileKiem = doiSo[1];
else if (doiSo.length !== 0) {
  console.error('p-bcrypt: dùng `node scripts/probe/p-bcrypt.mjs` hay `node scripts/probe/p-bcrypt.mjs --kiem <file>`');
  process.exit(2);
}
if (process.version !== NODE_CAN) {
  console.error(`p-bcrypt: cần Node ${NODE_CAN}, đang chạy ${process.version}`);
  process.exit(1);
}
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const bcrypt = req('bcrypt');
const bcryptPhienBan = req('bcrypt/package.json').version;
if (bcryptPhienBan !== BCRYPT_CAN) {
  console.error(`p-bcrypt: cần bcrypt ${BCRYPT_CAN}, repo Nest có ${bcryptPhienBan}`);
  process.exit(1);
}

// Bảng mã base64 của bcrypt (OpenBSD encode_base64; bcrypt.cc Base64Code).
const BANG_MA = './ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
// Mẫu hash bcrypt liền: "$" "2" chữ phụ "$" hai số "$". Dựng bằng ghép chuỗi
// để chính file này không chứa mẫu đó.
const MAU_HASH = new RegExp('\\$2[aby]\\$' + '[0-9]{2}\\$');

function maBase64Bcrypt(buf) {
  let s = '';
  let i = 0;
  while (i < buf.length) {
    let c1 = buf[i++];
    s += BANG_MA[c1 >> 2];
    c1 = (c1 & 0x03) << 4;
    if (i >= buf.length) {
      s += BANG_MA[c1];
      break;
    }
    let c2 = buf[i++];
    s += BANG_MA[c1 | (c2 >> 4)];
    c1 = (c2 & 0x0f) << 2;
    if (i >= buf.length) {
      s += BANG_MA[c1];
      break;
    }
    c2 = buf[i++];
    s += BANG_MA[c1 | (c2 >> 6)];
    s += BANG_MA[c2 & 0x3f];
  }
  return s;
}

// muoiTuID: 16 byte đầu sha256(id) ⇒ 22 ký tự (muối chuẩn: Node ghi lại đúng nó).
const muoiTuID = (id) => maBase64Bcrypt(crypto.createHash('sha256').update(id, 'utf8').digest().subarray(0, 16));
const tienTo = (phienBan, cost) => '$' + phienBan + '$' + String(cost).padStart(2, '0') + '$';
const ghep = (c) => tienTo(c.phienBan, c.cost) + c.muoi22 + c.bam31;

// Mật khẩu thử công khai: ký tự ASCII trong lớp [A-Za-z0-9@$!%*?&] của
// RegisterDto, có chữ và số. NEN dài 31 (nguyên tố) nên bước 5 đi hết NEN;
// độ lệch theo n làm mật khẩu khác độ dài không là tiền tố của nhau.
const NEN = 'Ab1@Cd2$Ef3!Gh4%Ij5*Kl6?Mn7&Op8';
const matKhauThu = (n) => Array.from({ length: n }, (_, i) => NEN[(i * 5 + n) % NEN.length]).join('');
const DO_DAI = [8, 71, 72, 73, 100];
const COST = [4, 10];

// DUMMY_HASH của auth.service.ts:15 (55 ký tự, không phải hash hợp lệ), đọc từ
// dist; dựng lại theo công thức để test Go dựng giống hệt mà không chép chuỗi.
const dummyNestDung = () => tienTo('2b', 12) + 'invalidhashfortimingprotection' + 'X'.repeat(18);
function dummyNestDist() {
  const nguon = fs.readFileSync(path.join(NEST_BACKEND, 'dist', 'modules', 'auth', 'auth.service.js'), 'utf8');
  const m = nguon.match(/const DUMMY_HASH = '([^']*)';/);
  return m ? m[1] : null;
}

// Phép đổi chuỗi hash của ca biến thể (Go: apBienTheBcrypt, cùng tên, cùng kết quả).
function bienThe(ten, h) {
  switch (ten) {
    case 'phien-ban-2a':
      return '$2a$' + h.slice(4);
    case 'phien-ban-2y':
      return '$2y$' + h.slice(4);
    case 'them-duoi':
      return h + 'x';
    case 'cat-cuoi':
      return h.slice(0, -1);
    case 'muoi-khong-chuan':
      return h.slice(0, 28) + BANG_MA[BANG_MA.indexOf(h[28]) + 1] + h.slice(29);
    case 'cost-dau-cong':
      return h.slice(0, 4) + '+' + h.slice(5);
    case 'thay-rong':
      return '';
    case 'thay-anonymized':
      return '__anonymized__';
    case 'thay-seed-giu-cho':
      return '!seed-s' + 'x'.repeat(19);
    case 'thay-khong-phai-bcrypt':
      return 'khong-phai-bcrypt';
    case 'thay-dummy-nest':
      return dummyNestDung();
    default:
      throw new Error(`bienThe lạ: ${ten}`);
  }
}

// Kỳ vọng (đã đo: bcrypt.cc ValidateSalt + strcmp; KS2 07-bcrypt-offline,
// p10_bcrypt_anonymized): chỉ phien-ban-2a còn khớp.
const KY_VONG_BIEN_THE = {
  'phien-ban-2a': true,
  'phien-ban-2y': false,
  'them-duoi': false,
  'cat-cuoi': false,
  'muoi-khong-chuan': false,
  'cost-dau-cong': false,
  'thay-rong': false,
  'thay-anonymized': false,
  'thay-seed-giu-cho': false,
  'thay-khong-phai-bcrypt': false,
  'thay-dummy-nest': false,
};
// Biến thể đổi hash áp cho mật khẩu dài 8 và 100 (cost 4); biến thể thay cả
// chuỗi chỉ cần một ca (mật khẩu dài 8, cost 4).
const BIEN_THE_HASH = ['phien-ban-2a', 'phien-ban-2y', 'them-duoi', 'cat-cuoi', 'muoi-khong-chuan', 'cost-dau-cong'];
const BIEN_THE_THAY = ['thay-rong', 'thay-anonymized', 'thay-seed-giu-cho', 'thay-khong-phai-bcrypt', 'thay-dummy-nest'];

// 71 ký tự đầu; mật khẩu ngắn hơn 72 ký tự thì bỏ ký tự cuối.
const cat71 = (pw) => pw.slice(0, Math.min(71, pw.length - 1));

const loi = [];
const kiem = (dk, msg) => {
  if (!dk) loi.push(msg);
};

if (fileKiem !== null) {
  // ─── --kiem: chiều Go → Node ───
  let noiDung;
  try {
    noiDung = fs.readFileSync(fileKiem, 'utf8');
  } catch (e) {
    console.error(`p-bcrypt --kiem: không đọc được ${fileKiem}: ${e.message}`);
    process.exit(2);
  }
  const ca = [];
  for (const [i, dong] of noiDung.split('\n').entries()) {
    if (dong === '') continue;
    let c;
    try {
      c = JSON.parse(dong);
    } catch (e) {
      console.error(`p-bcrypt --kiem: dòng ${i + 1} không phải JSON`);
      process.exit(2);
    }
    if (c._dau !== undefined) continue;
    const truong = Object.keys(c).sort().join(',');
    const dungDang =
      truong === 'bam31,cost,id,matKhau,muoi22,phienBan' &&
      typeof c.id === 'string' &&
      typeof c.matKhau === 'string' &&
      c.phienBan === '2b' &&
      Number.isInteger(c.cost) &&
      c.cost >= 4 &&
      c.cost <= 31 &&
      /^[./A-Za-z0-9]{22}$/.test(c.muoi22) &&
      /^[./A-Za-z0-9]{31}$/.test(c.bam31);
    if (!dungDang) {
      console.error(`p-bcrypt --kiem: dòng ${i + 1} sai định dạng ca gốc (trường: ${truong})`);
      process.exit(2);
    }
    ca.push(c);
  }
  if (ca.length === 0) {
    console.error(`p-bcrypt --kiem: ${fileKiem} không có ca nào`);
    process.exit(2);
  }
  let dat = 0;
  for (const c of ca) {
    const h = ghep(c);
    const kq = {
      id: c.id,
      khop: await bcrypt.compare(c.matKhau, h),
      khop72: await bcrypt.compare(c.matKhau.slice(0, 72), h),
      khop71: await bcrypt.compare(cat71(c.matKhau), h),
    };
    console.log(JSON.stringify(kq));
    if (kq.khop && kq.khop72 && !kq.khop71) dat++;
  }
  console.error(`p-bcrypt --kiem: ${ca.length} ca, đạt ${dat} (khop = khop72 = true, khop71 = false); bcrypt ${bcryptPhienBan}, Node ${process.version}`);
  process.exit(dat === ca.length ? 0 : 1);
}

// ─── corpus ───
const dummyDist = dummyNestDist();
kiem(dummyDist !== null, 'không tìm thấy DUMMY_HASH trong dist/modules/auth/auth.service.js');
kiem(dummyDist === dummyNestDung(), 'DUMMY_HASH của dist khác công thức dummyNestDung');
kiem(dummyNestDung().length === 55, 'dummyNestDung không dài 55');

async function caGoc(id, matKhau, cost) {
  const muoi = muoiTuID(id);
  const h = await bcrypt.hash(matKhau, tienTo('2b', cost) + muoi);
  kiem(h.startsWith(tienTo('2b', cost)), `${id}: tiền tố khác 2b/cost ${cost}`);
  kiem(h.length === 60, `${id}: hash dài ${h.length}, muốn 60`);
  kiem(h.slice(7, 29) === muoi, `${id}: muối ra khác muối vào`);
  kiem(bcrypt.getRounds(h) === cost, `${id}: getRounds khác ${cost}`);
  kiem(await bcrypt.compare(matKhau, h), `${id}: compare(matKhau) = false`);
  kiem(await bcrypt.compare(matKhau.slice(0, 72), h), `${id}: 72 ký tự đầu không khớp`);
  kiem(!(await bcrypt.compare(cat71(matKhau), h)), `${id}: 71 ký tự đầu (hay bỏ ký tự cuối) vẫn khớp`);
  return { id, matKhau, phienBan: '2b', cost, muoi22: h.slice(7, 29), bam31: h.slice(29) };
}

const ra = [{ _dau: { node: process.version, script: SCRIPT, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }];
for (const cost of COST) {
  for (const n of DO_DAI) ra.push(await caGoc(`cost${cost}-dai${n}`, matKhauThu(n), cost));
}
async function caBienThe(n, ten) {
  const c = await caGoc(`cost4-dai${n}-${ten}`, matKhauThu(n), 4);
  const khopNode = await bcrypt.compare(c.matKhau, bienThe(ten, ghep(c)));
  kiem(khopNode === KY_VONG_BIEN_THE[ten], `${c.id}: khopNode ${khopNode}, muốn ${KY_VONG_BIEN_THE[ten]}`);
  return { ...c, bienThe: ten, khopNode };
}
for (const n of [8, 100]) for (const ten of BIEN_THE_HASH) ra.push(await caBienThe(n, ten));
for (const ten of BIEN_THE_THAY) ra.push(await caBienThe(8, ten));

// Ca biên: ký tự dựng bằng mã số (file nguồn không chứa escape unicode dạng
// văn bản). Mỗi soKhac là [mật khẩu khác, kết quả compare kỳ vọng]; tự kiểm.
const kyTu = (n) => String.fromCharCode(n);
const CA_BIEN = [
  {
    id: 'cost4-bien72-giua-rune',
    matKhau: matKhauThu(71) + kyTu(0xe9) + 'Zz9',
    soKhac: [
      [matKhauThu(71) + kyTu(0xe8) + 'Qq8', true],
      [matKhauThu(71) + kyTu(0x101) + 'Zz9', false],
      [matKhauThu(71), false],
    ],
  },
  {
    id: 'cost4-nul-giua',
    matKhau: 'Ab1@Cd2$' + kyTu(0) + 'Ef3!Gh4%',
    soKhac: [
      ['Ab1@Cd2$', false],
      ['Ab1@Cd2$' + kyTu(0), false],
      ['Ab1@Cd2$' + kyTu(0) + 'Ef3!Gh4%X', false],
    ],
  },
];
const b72 = Buffer.from(CA_BIEN[0].matKhau, 'utf8');
kiem(b72.length === 76 && b72[71] === 0xc3 && b72[72] === 0xa9, 'cost4-bien72-giua-rune: byte 72 không phải nửa đầu của é');
async function caBien(b) {
  const c = await caGoc(b.id, b.matKhau, 4);
  const soKhac = [];
  for (const [matKhau, kyVong] of b.soKhac) {
    const khop = await bcrypt.compare(matKhau, ghep(c));
    kiem(khop === kyVong, `${b.id}: compare(soKhac) = ${khop}, muốn ${kyVong}`);
    soKhac.push({ matKhau, khop });
  }
  return { ...c, soKhac };
}
for (const b of CA_BIEN) ra.push(await caBien(b));

const dong = ra.map((d) => JSON.stringify(d));
kiem(new Set(ra.slice(1).map((d) => d.id)).size === ra.length - 1, 'trùng id');
kiem(!dong.some((d) => MAU_HASH.test(d)), 'dòng ra chứa chuỗi dạng hash bcrypt liền');
if (loi.length) {
  for (const l of loi) console.error('LỆCH', l);
  process.exit(1);
}
process.stdout.write(dong.join('\n') + '\n');
console.error(`p-bcrypt: ${ra.length - 1} ca (gốc ${COST.length * DO_DAI.length}, biến thể ${ra.length - 1 - COST.length * DO_DAI.length - CA_BIEN.length}, biên ${CA_BIEN.length}); bcrypt ${bcryptPhienBan}, Node ${process.version}; tự kiểm xanh`);
