#!/usr/bin/env node
// scripts/probe/p-dto.mjs — corpus DTO tự sinh cho quy trình lát nhanh (SP3
// 3c trở đi, docs/superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md).
//
// Nạp DTO THẬT từ dist của Nest, đọc metadata class-validator của từng lớp rồi
// tự sinh biến thể theo từng field (vắng, null, sai kiểu, rỗng, dài quá, HTML
// cho field có @Sanitize*, ngoài @IsIn…) cộng các ca chung (thân rỗng, mảng,
// key thừa). Mỗi ca chạy qua ValidationPipe như main.ts (whitelist,
// forbidNonWhitelisted, transform) và ghi:
//   {"id","dto","loai":"body"|"query","dauVao","ketQua":"qua"|"400"|"500",
//    "msgJSON"?, "giaTri"?}
// giaTri = JSON.stringify(instance đã transform) — khoá cả giá trị sau
// @Transform (sanitize) lẫn mặc định của lớp (page = 1…).
//
// Chạy (gốc repo Go):
//   NEST_BACKEND=/đường/dẫn/backend node scripts/probe/p-dto.mjs <cấu-hình.json> > <ra.jsonl>
// Mục có thể thêm "them": [["id", chuỗi query hay thân JSON], …], nối sau các ca
// tự sinh; "mau": giá trị hợp lệ thay mẫu tự đoán; "long": {field: "Lớp lồng"}
// (@ValidateNested) để sinh cả biến thể theo field của lớp lồng.
// cấu hình: [{"dto":"apply","file":"modules/x/dto/a.dto.js","lop":"ApplyDto","loai":"body"}, …]
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import qs from 'node:querystring';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
reqNest('reflect-metadata');
const { ValidationPipe } = reqNest('@nestjs/common');
const { getMetadataStorage } = reqNest('class-validator');
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });

const cauHinh = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const J = (o) => JSON.stringify(o);

async function chay(lop, loai, dauVao) {
  let v;
  if (loai === 'body') v = dauVao === '' ? undefined : JSON.parse(dauVao);
  else v = { ...qs.parse(dauVao) };
  try {
    const kq = await pipe.transform(v, { type: loai, metatype: lop, data: undefined });
    return { ketQua: 'qua', giaTri: J(kq) };
  } catch (e) {
    if (typeof e?.getStatus === 'function' && e.getStatus() === 400) {
      return { ketQua: '400', msgJSON: J(e.getResponse().message[0]), tatCaJSON: JSON.stringify(e.getResponse().message) };
    }
    return { ketQua: '500', nem: String(e?.name) };
  }
}

// Metadata theo field: {ten: {rang: Set(tên ràng buộc), max, min, isIn, sanitize}}
function docMeta(lop) {
  const ms = getMetadataStorage().getTargetValidationMetadatas(lop, '', true, false);
  const f = {};
  for (const m of ms) {
    const x = (f[m.propertyName] ??= { rang: new Set() });
    const ten = m.name ?? m.type;
    x.rang.add(ten);
    if (ten === 'maxLength') x.maxLen = m.constraints[0];
    if (ten === 'minLength') x.minLen = m.constraints[0];
    if (ten === 'max') x.max = m.constraints[0];
    if (ten === 'min') x.min = m.constraints[0];
    if (ten === 'isIn') x.isIn = m.constraints[0];
    // @Length(min, max) (lát 3g): biến thể độ dài như min/maxLength.
    if (ten === 'isLength') { x.minLen = m.constraints[0]; x.maxLen = m.constraints[1]; x.length = true; }
    if (ten === 'arrayMaxSize') x.arrMax = m.constraints[0];
    if (m.each) x.each = true;
    // @IsEnum(E): giá trị hợp lệ là Object.keys(E).map(k => E[k]) (isEnum của
    // class-validator) — dùng như isIn để mẫu hợp lệ và biến thể đi qua được.
    if (ten === 'isEnum') x.isIn = Object.keys(m.constraints[0]).map((k) => m.constraints[0][k]);
  }
  return f;
}

function mau(x) {
  if (x.isIn) return x.isIn[0];
  if (x.rang.has('isUrl')) return x.each ? [URL_HOP_LE] : URL_HOP_LE;
  if (x.rang.has('isInt') || x.rang.has('isNumber')) return x.min ?? 1;
  if (x.rang.has('isBoolean')) return true;
  if (x.rang.has('isUuid')) return '5b2c0000-0000-7000-8000-000000000001';
  if (x.rang.has('isNumberString')) return '100';
  if (x.rang.has('isDateString') || x.rang.has('isDate')) return '2026-12-01T00:00:00.000Z';
  return 'abc';
}

const URL_HOP_LE = 'http://localhost:9000/flashsale/a.png';

const SAI = { so: 123, le: 1.5, am: -1, khong: 0, amKhong: -0, bool: true, mangRong: [], obj: {}, chuoiRong: '', chuoiSo: '1', khoangTrang: '   ' };
const HTML = {
  the: '<b>đậm</b> x', script: '<script>alert(1)</script>y', chiThe: '<b></b>', trimDau: '  x  ', ky: 'Tom & "J" <x>',
  link: '<a href="javascript:x" onclick="y">l</a><a href="https://a.vn">m</a>', entity: '&amp;&lt;&notin;&#0;',
  viet: 'Cửa hàng Điện Máy', p: '<p>a<p>b<ul><li>c</ul>', nbsp: ' x ',
};

// bienTheField: biến thể của từng field; G dựng thân gốc từ object mang field
// (thân gốc, hay lớp lồng bọc trong thân gốc), tien là tiền tố id.
function bienTheField(meta, hopLe, them, tien, G) {
  for (const k of Object.keys(meta)) {
    const x = meta[k];
    const bo = { ...hopLe }; delete bo[k];
    them(`${tien}${k}-vang`, G(bo));
    them(`${tien}${k}-null`, G({ ...hopLe, [k]: null }));
    for (const [tenSai, gt] of Object.entries(SAI)) them(`${tien}${k}-${tenSai}`, G({ ...hopLe, [k]: gt }));
    for (const [tenH, gt] of Object.entries(HTML)) them(`${tien}${k}-${tenH}`, G({ ...hopLe, [k]: gt }));
    for (const n of [x.maxLen, x.minLen].filter((n) => n !== undefined)) {
      for (const d of [n - 1, n, n + 1]) if (d >= 0) them(`${tien}${k}-dai${d}`, G({ ...hopLe, [k]: 'a'.repeat(d) }));
      them(`${tien}${k}-dai${n}-emoji`, G({ ...hopLe, [k]: '😀'.repeat(Math.ceil(n / 2)) }));
      them(`${tien}${k}-dai${n + 1}-the`, G({ ...hopLe, [k]: '<b>' + 'a'.repeat(n) + '</b>' }));
    }
    if (x.isIn) for (const v of [...x.isIn, 2, -2, 99, String(x.isIn[0])]) them(`${tien}${k}-in-${J(v)}`, G({ ...hopLe, [k]: v }));
    if (x.rang.has('isUrl')) {
      const URL = ['http://localhost:9000/b/a.png', 'https://cdn.vn/a.jpg', 'javascript:alert(1)', 'ftp://a.vn/x',
        'ws://a.vn', '//a.vn/x', 'a.vn', 'http://a_b.vn', 'http://[::1]:80/x', 'http://a.vn:99999', 'mailto:a@b.vn',
        'http://a.vn/<x>', 'http://a.vn/ x', 'u:p@a.vn', 'data:image/png;base64,AA', 'http://' + 'a'.repeat(64) + '.vn',
        'https://a.vn/' + 'x'.repeat(2071), 'https://a.vn/' + 'x'.repeat(2072), 'HTTPS://A.VN/X?Y#Z', 'http://1.2.3.4'];
      URL.forEach((v, i) => them(`${tien}${k}-url${i}`, G({ ...hopLe, [k]: v })));
    }
    if (x.rang.has('isNumberString')) {
      const SO = ['+1', '-1', '.5', '1.', '1e3', ' 1', '1 ', '001', '-0', '1.2.3', '\u0663', '1,5', '0.0001',
        '99999999999999999999.9999', '-.5', '+', '.', '١'];
      SO.forEach((v, i) => them(`${tien}${k}-numstr${i}`, G({ ...hopLe, [k]: v })));
    }
    if (x.rang.has('isDateString')) {
      const NGAY = ['2026-12-01', '2026-12-01T00:00:00Z', '2026-12-12 10:00', '2026-W51', '2026-346', '2026-12-12T10:00+07',
        '2026-12-12T10:00:00+0700', '0000-01-01', '2026-02-31', '2026-13-01', '2026-12-12T24:00', '12/12/2026', 'x',
        '2026', '+2026-12-12', '2026-12-12T10:00:00.123456Z', '2026-12-12t10:00z', '2026-12-12T10:00:00,5Z'];
      NGAY.forEach((v, i) => them(`${tien}${k}-date${i}`, G({ ...hopLe, [k]: v })));
    }
    // SP5 lát 3: @Type(() => Date) + @IsDate. Chuỗi không ghi múi giờ theo TZ của tiến
    // trình này, nên corpus có field như thế phải sinh với TZ cố định.
    if (x.rang.has('isDate')) {
      const NG = ['2026-12-01', '2026-12-01T00:00:00', '2026-12-01T10:00:00.123456Z', '2026-12-12T10:00:00+0700', '2026-W51', '2026-02-31', '2026-13-01', '12/12/2026',
        'Dec 12 2026 10:00', 'Sat, 12 Dec 2026 10:00:00 GMT', '0000-01-01T00:00:00Z', '-000001-01-01T00:00:00Z', '+275760-09-13T00:00:00Z', '+275760-09-13T00:00:00.001Z',
        0, -0, 1797008400000.9, -1.5, 8.64e15, 8.64e15 + 1, -8.64e15, 1e300, ['2026-12-01'], [1], [[null]], [{ toString: 1 }], { a: 1 }, { valueOf: 1 }, { toString: null }, { toString: 1, valueOf: 5 }, '2026-12-01\ud800'];
      NG.forEach((v, i) => them(`${tien}${k}-ngay${i}`, G({ ...hopLe, [k]: v })));
    }
    // Lát 3g: @Type(() => Number) + @IsInt, @Length, @ArrayMaxSize, @IsUrl each.
    if (x.rang.has('isInt')) {
      const EP = ['5', ' 3 ', '0x3', '3e0', '', 'abc', [3], ['3'], [[3]], [null], [true], { a: 1 }, false, '1.5'];
      EP.forEach((v, i) => them(`${tien}${k}-ep${i}`, G({ ...hopLe, [k]: v })));
    }
    if (x.length) {
      const LE = ['\uFE0F', 'a\uFE0F', '😀', { length: x.maxLen + 1 }, { length: String(x.maxLen + 1) }, { length: -1 },
        { length: null }, Array(x.maxLen + 1).fill(1), [], 0, false];
      LE.forEach((v, i) => them(`${tien}${k}-len${i}`, G({ ...hopLe, [k]: v })));
      if (x.maxLen > 2) them(`${tien}${k}-len-selector`, G({ ...hopLe, [k]: 'a'.repeat(x.maxLen) + '\uFE0F' }));
    }
    if (x.arrMax !== undefined) for (const d of [x.arrMax, x.arrMax + 1]) them(`${tien}${k}-arr${d}`, G({ ...hopLe, [k]: Array(d).fill(URL_HOP_LE) }));
    if (x.each && x.rang.has('isUrl')) {
      const EA = [[], ['abc'], [URL_HOP_LE, 'abc'], [1], [[URL_HOP_LE]], [null], URL_HOP_LE, 'abc', ['javascript:x'], ['a.vn']];
      EA.forEach((v, i) => them(`${tien}${k}-each${i}`, G({ ...hopLe, [k]: v })));
    }
    if (x.max !== undefined) for (const d of [x.max, x.max + 1]) them(`${tien}${k}-max${d}`, G({ ...hopLe, [k]: d }));
    if (x.min !== undefined) for (const d of [x.min, x.min - 1]) them(`${tien}${k}-min${d}`, G({ ...hopLe, [k]: d }));
  }
}

const ra = [];
for (const c of cauHinh) {
  // c.thamSo = "Controller.phuongThuc#i": lớp không export, lấy từ
  // design:paramtypes của tham số thứ i (vd ShopVoucherQueryDto).
  let lop = reqNest(path.join(NEST_BACKEND, 'dist', c.file))[c.lop];
  if (!lop && c.thamSo) {
    const [ctl, pt, i] = c.thamSo.split(/[.#]/);
    const C = reqNest(path.join(NEST_BACKEND, 'dist', c.file))[ctl];
    lop = Reflect.getMetadata('design:paramtypes', C.prototype, pt)?.[Number(i)];
    if (lop?.name !== c.lop) lop = undefined;
  }
  if (!lop) throw new Error(`không thấy lớp ${c.lop} trong ${c.file}`);
  const meta = docMeta(lop);
  const ten = Object.keys(meta);
  const hopLe = Object.fromEntries(ten.map((k) => [k, mau(meta[k])]));
  Object.assign(hopLe, c.mau);
  // c.long: field @ValidateNested ⇒ lớp lồng (cùng file), mẫu của nó ở c.mau.
  const long = Object.fromEntries(Object.entries(c.long ?? {}).map(([k, l]) => {
    const m = docMeta(reqNest(path.join(NEST_BACKEND, 'dist', c.file))[l]);
    return [k, { meta: m, hopLe: hopLe[k] }];
  }));
  const ca = [];
  const them = (id, dauVao) => ca.push({ id: `${c.dto}-${id}`, dauVao });

  if (c.loai === 'body') {
    them('hop-le', J(hopLe));
    them('rong', J({}));
    them('khong-than', '');
    them('null', 'null');
    them('mang', J([hopLe]));
    them('chuoi', J('x'));
    them('thua-key', J({ ...hopLe, hacker: 1 }));
    them('thua-key-truoc', J({ hacker: 1, ...hopLe }));
    them('proto', '{"__proto__":{"x":1},' + J(hopLe).slice(1));
    bienTheField(meta, hopLe, them, '', J);
    for (const [k, l] of Object.entries(long)) bienTheField(l.meta, l.hopLe, them, `${k}.`, (o) => J({ ...hopLe, [k]: o }));
    // Hai field cùng sai: thứ tự báo lỗi giữa các field.
    if (ten.length >= 2) them('hai-sai', J(Object.fromEntries(ten.map((k) => [k, 12345]))));
    for (const [id, dauVao] of c.them ?? []) them(id, J(dauVao));
  } else {
    const q = (o) => qs.stringify(o);
    them('rong', '');
    them('hop-le', q(hopLe));
    them('thua-key', q({ ...hopLe, hacker: '1' }));
    for (const k of ten) {
      const x = meta[k];
      for (const v of ['', 'abc', '1', '0', '-1', '2', '-0', '1.5', '1e2', ' 1', '0x10', '101', '100', 'true', 'NaN', 'Infinity']) {
        them(`${k}-${J(v)}`, q({ [k]: v }));
      }
      them(`${k}-mang`, `${k}=1&${k}=2`);
      them(`${k}-uuid`, q({ [k]: '5b2c0000-0000-7000-8000-000000000a02' }));
      if (x.isIn) for (const v of x.isIn) them(`${k}-in-${v}`, q({ [k]: String(v) }));
    }
    if (ten.length >= 2) them('hai-sai', ten.map((k) => `${k}=xyz`).join('&'));
    for (const [id, dauVao] of c.them ?? []) them(id, dauVao);
  }

  const daCo = new Set();
  for (const k of ca) {
    if (daCo.has(k.id)) continue;
    daCo.add(k.id);
    ra.push({ id: k.id, dto: c.dto, loai: c.loai, dauVao: k.dauVao, ...(await chay(lop, c.loai, k.dauVao)) });
  }
}
process.stdout.write(J({ _dau: { script: 'scripts/probe/p-dto.mjs', node: process.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }) + '\n');
for (const d of ra) process.stdout.write(J(d) + '\n');
