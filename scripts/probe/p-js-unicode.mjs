#!/usr/bin/env node
// scripts/probe/p-js-unicode.mjs
//
// SP1 lát 1d.1, Task 1 (spec §13.2 "Chuỗi theo JS", S37; KS1d Sg §7, C4 và
// bản sửa C5, Sr §0.6–0.7): lớp ký tự và phép hạ chữ mà NestJS áp lên `q` của
// /search/suggest và /search là của V8 trong Node v24.15.0 (ICU 78.2,
// Unicode 17.0), không phải của Go 1.25 (Unicode 15.0):
//   - \s của regexp Go chỉ có 5 trong 25 khoảng trắng của JS (thiếu NBSP,
//     \v, U+2028, U+3000, BOM…);
//   - \p{L}\p{N} của Go từ chối 9 661 code point mà V8 nhận (Garay
//     U+10D40–U+10D65, CJK Ext J…);
//   - strings.ToLower lệch ở U+0130 và không có sigma cuối; cases.Lower lệch
//     ở chữ Unicode 16/17 và ở Final_Sigma sau ký tự vừa Cased vừa
//     Case_Ignorable ('ʰΣ').
// Probe quét MỌI code point (trừ surrogate) bằng chính regex và
// String.prototype.toLowerCase của V8, rồi sinh:
//   - internal/platform/jsquery/unicode_v8.go: bảng mà chuoijs.go dùng
//     (KhoangTrangJS, ChuHoacSoJS, ToLowerJS);
//   - internal/platform/jsquery/testdata/unicode-v8.jsonl: corpus để test Go
//     so với V8 mà không cần Node (CI không có Node).
//
// Tự kiểm TRƯỚC khi ghi (sai thì exit 1, không ghi gì):
//   - phiên bản Node/ICU/Unicode đúng hằng PHIEN_BAN. Nâng Node thì sửa hằng,
//     chạy lại, xem diff của hai file sinh, chạy go test (spec §14 "Nâng
//     Node/ICU");
//   - tập mà trim() cắt và tập mà Number() bỏ qua ở hai đầu TRÙNG tập \s,
//     nên TrimJS, TachTuJS và ToNumber dùng chung KhoangTrangJS;
//   - /^[\p{L}\p{N}\s\-_.,]$/u = \p{L}\p{N} ∪ \s ∪ {- _ . ,}, nên QueryAnToan
//     ghép từ ChuHoacSoJS và KhoangTrangJS;
//   - toLowerCase của mọi chuỗi ngữ cảnh sigma và của chuỗi ngẫu nhiên trùng
//     MÔ HÌNH mà ToLowerJS cài: map từng code point (toLowerCase của chuỗi
//     một code point) + luật Final_Sigma kiểu ICU (khi tìm chữ đứng trước và
//     sau Σ, bỏ qua ký tự Case_Ignorable TRƯỚC khi xét Cased). Mô hình lệch
//     V8 ở đâu thì probe dừng ở đó.
//
// Corpus (mỗi dòng một object JSON, trường `loai`):
//   phien-ban     — node, icu, unicode của lần sinh;
//   dai           — ten, lo, hi: một dải TỐI ĐẠI của tập `ten` (lo-1, hi+1
//                   không thuộc tập). ten: khoang-trang (/^\s$/u), trim
//                   (trim() ra ''), so-trim (Number(x+'5'+x) === 5), chu-so
//                   (/^[\p{L}\p{N}]$/u), an-toan (/^[\p{L}\p{N}\s\-_.,]$/u),
//                   cased (/^\p{Cased}$/u), case-ignorable
//                   (/^\p{Case_Ignorable}$/u). Code point không nằm trong dải
//                   nào của tập thì không thuộc tập;
//   ha-chu        — cp, ra_cp: toLowerCase của chuỗi một code point cp, khi
//                   khác cp. Code point không có dòng thì hạ thành chính nó;
//   bam           — ten "sigma", so, sha256: băm toLowerCase của 4 ngữ cảnh
//                   XΣ, ΑXΣ, ΑΣX, ΑΣXΑ với MỌI X, theo thứ tự X tăng dần,
//                   mỗi kết quả (UTF-8) theo sau một '\n';
//   ha-chu-chuoi  — [ten], vao, ra: toLowerCase của chuỗi;
//   trim          — vao, ra: trim();
//   tach          — vao, tu: trim().split(/\s+/).filter(Boolean);
//   an-toan       — vao, dat: /^[\p{L}\p{N}\s\-_.,]+$/u.test(vao).
//
// Tất định: không ghi đường dẫn máy; chuỗi ngẫu nhiên dùng LCG hạt cố định.
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-js-unicode.mjs          # chỉ tự kiểm + in thống kê
//   node scripts/probe/p-js-unicode.mjs --ghi    # + ghi hai file sinh
'use strict';

import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const PHIEN_BAN = { node: '24.15.0', icu: '78.2', unicode: '17.0' };

const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const GOI = path.join(REPO_GO, 'internal', 'platform', 'jsquery');
const FILE_GO = path.join(GOI, 'unicode_v8.go');
const FILE_CORPUS = path.join(GOI, 'testdata', 'unicode-v8.jsonl');
const GHI = process.argv.slice(2).includes('--ghi');

const dung = (msg) => {
  console.error('p-js-unicode: ' + msg);
  process.exit(1);
};

const pb = { node: process.versions.node, icu: process.versions.icu, unicode: process.versions.unicode };
for (const k of Object.keys(PHIEN_BAN)) {
  if (pb[k] !== PHIEN_BAN[k]) {
    dung(`${k} = ${pb[k]}, hằng PHIEN_BAN muốn ${PHIEN_BAN[k]} (chạy bằng Node v${PHIEN_BAN.node}; nâng Node thì sửa hằng)`);
  }
}

const MAX_CP = 0x10ffff;
const laSurrogate = (c) => c >= 0xd800 && c <= 0xdfff;
const cp = (...xs) => String.fromCodePoint(...xs);
const SIGMA = 0x3a3;

// ── 1. Quét mọi code point ──
const reKhoangTrang = /^\s$/u;
const reChuSo = /^[\p{L}\p{N}]$/u;
const reAnToan = /^[\p{L}\p{N}\s\-_.,]$/u;
const reCased = /^\p{Cased}$/u;
const reCaseIgnorable = /^\p{Case_Ignorable}$/u;
const LOP = [
  ['khoang-trang', (s) => reKhoangTrang.test(s)],
  ['trim', (s) => s.trim() === ''],
  ['so-trim', (s) => Number(s + '5' + s) === 5],
  ['chu-so', (s) => reChuSo.test(s)],
  ['an-toan', (s) => reAnToan.test(s)],
  ['cased', (s) => reCased.test(s)],
  ['case-ignorable', (s) => reCaseIgnorable.test(s)],
];
const thanhVien = Object.fromEntries(LOP.map(([ten]) => [ten, []]));
const haChu = new Map(); // cp → mảng code point của toLowerCase, khi khác [cp]
for (let c = 0; c <= MAX_CP; c++) {
  if (laSurrogate(c)) continue;
  const s = cp(c);
  for (const [ten, thu] of LOP) if (thu(s)) thanhVien[ten].push(c);
  const l = s.toLowerCase();
  if (l !== s) haChu.set(c, [...l].map((x) => x.codePointAt(0)));
}

const gomDai = (ds) => {
  const ra = [];
  for (const c of ds) {
    if (ra.length > 0 && ra[ra.length - 1][1] === c - 1) ra[ra.length - 1][1] = c;
    else ra.push([c, c]);
  }
  return ra;
};
const trung = (a, b) => a.length === b.length && a.every((x, i) => x === b[i]);

// ── 2. Tự kiểm ──
if (!trung(thanhVien.trim, thanhVien['khoang-trang'])) dung('tập trim() cắt KHÁC tập \\s');
if (!trung(thanhVien['so-trim'], thanhVien['khoang-trang'])) dung('tập Number() bỏ qua KHÁC tập \\s');
{
  const hop = new Set([...thanhVien['chu-so'], ...thanhVien['khoang-trang'], 0x2d, 0x5f, 0x2e, 0x2c]);
  if (!trung(thanhVien['an-toan'], [...hop].sort((a, b) => a - b))) dung('lớp an-toan KHÁC \\p{L}\\p{N} ∪ \\s ∪ {- _ . ,}');
}

const tapCased = new Set(thanhVien.cased);
const tapIgnorable = new Set(thanhVien['case-ignorable']);
// moHinhHaChu: đúng thuật toán của ToLowerJS (chuoijs.go).
const coCasedTheoHuong = (ds, i, buoc) => {
  for (let j = i + buoc; j >= 0 && j < ds.length; j += buoc) {
    if (tapIgnorable.has(ds[j])) continue;
    return tapCased.has(ds[j]);
  }
  return false;
};
const moHinhHaChu = (s) => {
  const ds = [...s].map((x) => x.codePointAt(0));
  let ra = '';
  for (let i = 0; i < ds.length; i++) {
    const c = ds[i];
    if (c === SIGMA) {
      ra += coCasedTheoHuong(ds, i, -1) && !coCasedTheoHuong(ds, i, 1) ? cp(0x3c2) : cp(0x3c3);
      continue;
    }
    ra += haChu.has(c) ? cp(...haChu.get(c)) : cp(c);
  }
  return ra;
};

const S = cp(SIGMA);
const A = cp(0x391);
const bam = crypto.createHash('sha256');
let soNguCanh = 0;
for (let c = 0; c <= MAX_CP; c++) {
  if (laSurrogate(c)) continue;
  const x = cp(c);
  for (const nc of [x + S, A + x + S, A + S + x, A + S + x + A]) {
    const l = nc.toLowerCase();
    if (l !== moHinhHaChu(nc)) dung(`mô hình hạ chữ lệch V8 ở ngữ cảnh ${JSON.stringify(nc)} (X = U+${c.toString(16)})`);
    bam.update(l, 'utf8');
    bam.update('\n');
    soNguCanh++;
  }
}
const sha256Sigma = bam.digest('hex');

// ── 3. Chuỗi đặc biệt ──
const NBSP = cp(0xa0);
const LAP = (s, n) => s.repeat(n);
const chuoiHaChu = [
  ['sigma-cuoi-tu', cp(0x3a3, 0x391, 0x3a3)], // ΣΑΣ → σας
  ['sigma-sau-mot-chu', cp(0x391, 0x3a3)], // ΑΣ → ας
  ['i-cham-tren', cp(0x130) + 'stanbul'], // İstanbul → i + U+0307 + stanbul
  ['dz-tieu-de', cp(0x1c5) + 'a'], // ǅa → ǆa
  ['lm-truoc-sigma', cp(0x2b0, 0x3a3)], // ʰΣ → ʰσ
  ['ypogegrammeni-truoc-sigma', cp(0x345, 0x3a3)],
  ['sigma-mot-minh', cp(0x3a3)],
  ['hai-sigma', cp(0x3a3, 0x3a3)],
  ['ba-sigma', cp(0x3a3, 0x3a3, 0x3a3)],
  ['sigma-giua-tu', 'A' + cp(0x3a3) + 'B'],
  ['sigma-truoc-cham', cp(0x3a3, 0x391, 0x3a3) + '.'],
  ['sigma-truoc-gach', cp(0x391, 0x3a3) + '-' + cp(0x392)],
  ['sigma-truoc-so', cp(0x391, 0x3a3) + '1'],
  ['sigma-truoc-cach', cp(0x39f, 0x394, 0x39f, 0x3a3) + ' ' + cp(0x391, 0x392)],
  ['sigma-lm-roi-chu', cp(0x391, 0x3a3, 0x2b0, 0x391)],
  ['sigma-lm-het', cp(0x391, 0x3a3, 0x2b0)],
  ['hai-lm-truoc-sigma', cp(0x391, 0x2b0, 0x2b0, 0x3a3)],
  ['cham-truoc-sigma', cp(0x391) + '.' + cp(0x3a3)],
  ['nhay-truoc-sigma', cp(0x391) + "'" + cp(0x3a3)],
  ['dau-sac-sau-sigma', cp(0x391, 0x3a3, 0x301)],
  ['dau-sac-sau-sigma-roi-chu', cp(0x391, 0x3a3, 0x301, 0x391)],
  ['ngoai-bmp-truoc-sigma', cp(0x1d400, 0x3a3)],
  ['garay-truoc-sigma', cp(0x10d50, 0x3a3)],
  ['garay-hoa', cp(0x10d50, 0x10d51, 0x10d65)],
  ['unicode17-hoa', cp(0x1c89, 0xa7cb, 0xa7cc, 0xa7da, 0xa7dc)],
  ['viet-hoa', 'S' + cp(0x1ea2) + 'N PH' + cp(0x1ea8) + 'M ' + cp(0x110, 0x1ee6) + ' BI' + cp(0x1ebe) + 'N'],
  ['nfd-viet-hoa', 'DIE' + cp(0x302, 0x323) + 'N'],
  ['kelvin-ohm', cp(0x212a, 0x2126)],
  ['eszett-hoa', cp(0x1e9e)],
  ['tieu-de-ypogegrammeni', cp(0x1f88)],
  ['ascii', 'IPhone 15 Pro-Max_X.Y,Z'],
  ['rong', ''],
];
// Chuỗi ngẫu nhiên trên bảng chữ cái xoay quanh Final_Sigma: Σ, chữ Hy Lạp,
// ký tự Case_Ignorable (có và không Cased), chữ ngoài BMP, chữ Unicode 16/17.
const bangChuNgauNhien = [0x3a3, 0x391, 0x3b1, 0x3c2, 0x3c3, 0x2b0, 0x345, 0x2e, 0x27, 0x20, 0x130, 0x31, 0x301,
  0x1d400, 0x1c5, 0x10d50, 0x10d70, 0x1c89, 0xad, 0x200d, 0x41, 0x61, 0x1171e, 0x295, 0x2071, 0x1e9e, 0x2126,
  0x212a, 0x49, 0x3f4, 0x1f88, 0xdf, 0xa0, 0x3000];
let hat = 20260929;
const ngauNhien = () => {
  hat = (hat * 1103515245 + 12345) & 0x7fffffff;
  return hat / 0x7fffffff;
};
for (let k = 0; k < 800; k++) {
  const n = 1 + Math.floor(ngauNhien() * 8);
  let s = '';
  for (let i = 0; i < n; i++) s += cp(bangChuNgauNhien[Math.floor(ngauNhien() * bangChuNgauNhien.length)]);
  chuoiHaChu.push([undefined, s]);
}
for (const [, s] of chuoiHaChu) {
  if (s.toLowerCase() !== moHinhHaChu(s)) dung(`mô hình hạ chữ lệch V8 ở ${JSON.stringify(s)}`);
}

const khoangTrang = thanhVien['khoang-trang'].map((c) => cp(c));
const giaKhoangTrang = [0x85, 0x180e, 0x200b, 0x200c, 0x200d, 0x2060, 0xad, 0x1c].map((c) => cp(c));
const chuoiTrim = [
  '', 'a', ' a ', LAP(' ', 3),
  ...khoangTrang.map((w) => w + 'a' + w),
  ...giaKhoangTrang.map((w) => w + 'a' + w),
  khoangTrang.join('') + 'a b' + khoangTrang.join(''),
];
const chuoiTach = [
  '', ' ', 'a', 'a b', '  a  b  ', 'a' + NBSP + 'b', 'a' + cp(0x2028) + 'b' + cp(0x3000) + 'c',
  cp(0xfeff) + 'a' + cp(0xfeff), 'a' + khoangTrang.join('') + 'b',
  ...giaKhoangTrang.map((w) => 'a' + w + 'b'),
  'sản phẩm  tốt', cp(0x10d50, 0x10d51) + ' ' + cp(0x323b0),
];
const chuoiAnToan = [
  '', 'a', 'ab', 'a b', 'a-b_c.d,e', '-', '_', '.', ',', 'a!', 'a/b', "a'b", 'a+b', 'a%b', '12', cp(0x660, 0x661),
  cp(0x2160), cp(0xbd), cp(0xb2), cp(0x2b0), cp(0x4e00), cp(0x1c5), cp(0x1f600), cp(0xfffd), cp(0xe000), cp(0x378),
  cp(0x300) + 'a', 'a' + cp(0x300), 'ab' + cp(0xfe0f), 'die' + cp(0x302, 0x323) + 'n', 'di' + cp(0x1ec7) + 'n',
  cp(0x10d40, 0x10d41), cp(0x10d50, 0x10d51), cp(0x10d65), cp(0x10d66), cp(0x323b0, 0x323b1), cp(0x2ebf0),
  cp(0x31350), cp(0x88f), cp(0x1c89, 0x1c8a), cp(0xa7cb, 0xa7cf), cp(0x105c0), cp(0x13460),
  ...khoangTrang.map((w) => w + 'ab'),
  ...giaKhoangTrang.map((w) => w + 'ab'),
];
const reAnToanDay = /^[\p{L}\p{N}\s\-_.,]+$/u;

// ── 4. Corpus ──
const dong = [];
const them = (o) => dong.push(JSON.stringify(o));
them({ loai: 'phien-ban', ...PHIEN_BAN });
for (const [ten] of LOP) for (const [lo, hi] of gomDai(thanhVien[ten])) them({ loai: 'dai', ten, lo, hi });
for (const [c, ra] of haChu) them({ loai: 'ha-chu', cp: c, ra_cp: ra });
them({ loai: 'bam', ten: 'sigma', so: soNguCanh, sha256: sha256Sigma });
for (const [ten, s] of chuoiHaChu) them({ loai: 'ha-chu-chuoi', ...(ten ? { ten } : {}), vao: s, ra: s.toLowerCase() });
for (const s of chuoiTrim) them({ loai: 'trim', vao: s, ra: s.trim() });
for (const s of chuoiTach) them({ loai: 'tach', vao: s, tu: s.trim().split(/\s+/).filter(Boolean) });
for (const s of chuoiAnToan) them({ loai: 'an-toan', vao: s, dat: reAnToanDay.test(s) });

// ── 5. File Go ──
const hex = (c, n) => '0x' + c.toString(16).padStart(n, '0');
function bangGo(ten, moTa, ds) {
  const r16 = [];
  const r32 = [];
  for (const [lo, hi] of gomDai(ds)) {
    if (hi <= 0xffff) r16.push([lo, hi]);
    else if (lo > 0xffff) r32.push([lo, hi]);
    else {
      r16.push([lo, 0xffff]);
      r32.push([0x10000, hi]);
    }
  }
  const latin = r16.filter(([, hi]) => hi <= 0xff).length;
  const ra = [`// ${ten}: ${moTa} — ${ds.length} code point, ${r16.length + r32.length} dải.`, `var ${ten} = &unicode.RangeTable{`];
  if (r16.length > 0) {
    ra.push('\tR16: []unicode.Range16{');
    for (const [lo, hi] of r16) ra.push(`\t\t{${hex(lo, 4)}, ${hex(hi, 4)}, 1},`);
    ra.push('\t},');
  }
  if (r32.length > 0) {
    ra.push('\tR32: []unicode.Range32{');
    for (const [lo, hi] of r32) ra.push(`\t\t{${hex(lo, 5)}, ${hex(hi, 5)}, 1},`);
    ra.push('\t},');
  }
  ra.push(`\tLatinOffset: ${latin},`, '}');
  return ra.join('\n');
}

// Nén map hạ chữ một-code-point thành dải {lo, hi, bước, lệch}: mọi cp trong
// [lo, hi] cách lo một bội của bước hạ thành cp + lệch; cp khác trong dải
// (bước 2) hạ thành chính nó. Dải chỉ nối khi cp kế trong danh sách đã sắp
// cách đúng một bước và cùng lệch, nên không cp nào có map bị bỏ sót giữa dải.
const motMa = [...haChu].filter(([, ra]) => ra.length === 1).map(([c, ra]) => [c, ra[0] - c]);
const nhieuMa = [...haChu].filter(([, ra]) => ra.length !== 1);
const daiHaChu = [];
for (const [c, lech] of motMa) {
  const cuoi = daiHaChu[daiHaChu.length - 1];
  if (cuoi && cuoi.lech === lech) {
    const buoc = c - cuoi.hi;
    if ((cuoi.lo === cuoi.hi && (buoc === 1 || buoc === 2)) || (cuoi.lo !== cuoi.hi && buoc === cuoi.buoc)) {
      cuoi.buoc = buoc;
      cuoi.hi = c;
      continue;
    }
  }
  daiHaChu.push({ lo: c, hi: c, buoc: 1, lech });
}

const goSrc = [
  '// Code generated by scripts/probe/p-js-unicode.mjs. DO NOT EDIT.',
  '',
  '// Code sinh — KHÔNG sửa tay. Sinh lại từ gốc repo:',
  '//',
  '//\tnode scripts/probe/p-js-unicode.mjs --ghi',
  '//',
  `// Nguồn: V8 của Node v${PHIEN_BAN.node} (ICU ${PHIEN_BAN.icu}, Unicode ${PHIEN_BAN.unicode}), quét mọi code point trừ`,
  '// surrogate. Test so với testdata/unicode-v8.jsonl (cùng lần sinh).',
  '',
  'package jsquery',
  '',
  'import "unicode"',
  '',
  '// Phiên bản của lần sinh; test đòi trùng dòng phien-ban của corpus.',
  'const (',
  `\tphienBanNode    = "${PHIEN_BAN.node}"`,
  `\tphienBanICU     = "${PHIEN_BAN.icu}"`,
  `\tphienBanUnicode = "${PHIEN_BAN.unicode}"`,
  ')',
  '',
  bangGo('bangKhoangTrang', '/^\\s$/u', thanhVien['khoang-trang']),
  '',
  bangGo('bangChuHoacSo', '/^[\\p{L}\\p{N}]$/u', thanhVien['chu-so']),
  '',
  bangGo('bangCased', '/^\\p{Cased}$/u', thanhVien.cased),
  '',
  bangGo('bangCaseIgnorable', '/^\\p{Case_Ignorable}$/u', thanhVien['case-ignorable']),
  '',
  '// dongHaChu là một dải của haChuMotMa: mọi cp trong [lo, hi] cách lo một bội',
  '// của buoc hạ thành cp + lech; cp khác trong dải hạ thành chính nó.',
  'type dongHaChu struct{ lo, hi, buoc, lech int32 }',
  '',
  `// haChuMotMa: toLowerCase của chuỗi một code point, khi ra MỘT code point khác —`,
  `// ${motMa.length} code point, ${daiHaChu.length} dải {lo, hi, bước, lệch}, sắp theo lo.`,
  'var haChuMotMa = []dongHaChu{',
  ...daiHaChu.map((d) => `\t{${hex(d.lo, 4)}, ${hex(d.hi, 4)}, ${d.buoc}, ${d.lech}},`),
  '}',
  '',
  `// haChuNhieuMa: toLowerCase của chuỗi một code point, khi ra NHIỀU code point —`,
  `// ${nhieuMa.length} code point.`,
  'var haChuNhieuMa = map[rune][]rune{',
  ...nhieuMa.map(([c, ra]) => `\t${hex(c, 4)}: {${ra.map((x) => hex(x, 4)).join(', ')}},`),
  '}',
  '',
].join('\n');

// ── 6. In thống kê, ghi ──
console.log(`V8: Node ${pb.node}, ICU ${pb.icu}, Unicode ${pb.unicode}`);
for (const [ten] of LOP) console.log(`${ten}: ${thanhVien[ten].length} code point, ${gomDai(thanhVien[ten]).length} dải`);
console.log(`ha-chu: ${haChu.size} code point đổi (${motMa.length} một code point → ${daiHaChu.length} dải; ${nhieuMa.length} nhiều code point)`);
console.log(`sigma: ${soNguCanh} ngữ cảnh khớp mô hình, sha256 ${sha256Sigma}`);
console.log(`ha-chu-chuoi: ${chuoiHaChu.length} chuỗi khớp mô hình; trim ${chuoiTrim.length}, tach ${chuoiTach.length}, an-toan ${chuoiAnToan.length}`);
console.log(`corpus: ${dong.length} dòng`);
if (GHI) {
  fs.writeFileSync(FILE_GO, goSrc);
  fs.mkdirSync(path.dirname(FILE_CORPUS), { recursive: true });
  fs.writeFileSync(FILE_CORPUS, dong.join('\n') + '\n');
  console.log(`đã ghi ${path.relative(REPO_GO, FILE_GO)}, ${path.relative(REPO_GO, FILE_CORPUS)}`);
}
