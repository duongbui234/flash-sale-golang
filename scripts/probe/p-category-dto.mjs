#!/usr/bin/env node
// scripts/probe/p-category-dto.mjs
//
// SP3 lát 3a, Task 2 (spec SP3 §5; plan 2026-11-14-sp3a Task 2): ValidationPipe
// của Nest cho CreateCategoryDto, UpdateCategoryDto, MoveCategoryDto ra gì với
// một thân đã JSON.parse? Schema thân của internal/catalog/category (dto.go)
// phải ra y hệt; test của nó đọc corpus này, không chép tay kỳ vọng.
//
// Oracle OFFLINE như scripts/probe/p-auth-dto.mjs (cùng phiên bản thư viện,
// cùng tuỳ chọn main.ts:62-68, cùng định dạng dòng nhóm "dto"): DTO nạp từ
// backend/dist/modules/category/dto/. Không mạng, không Redis, không DB.
//
// Dòng: {"id","nhom":"dto","dto":"create"|"update"|"move","thanB64","ketQua":
// "qua"|"400"|"500","msgJSON"?,"nem"?,"khongTatDinh":false}. Ca có kỳ vọng ghi
// tay (KS3 M1 §1.4) được đối chiếu: lệch ⇒ in LỆCH ra stderr, exit 1.
//
// Chạy (từ gốc repo Go; Node v24.15.0):
//   node scripts/probe/p-category-dto.mjs > internal/platform/jsquery/testdata/category-dto.jsonl
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NODE = 'v24.15.0';
const SCRIPT = 'scripts/probe/p-category-dto.mjs';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
if (process.version !== NODE) {
  console.error(`cần Node ${NODE}, đang chạy ${process.version}`);
  process.exit(1);
}
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
reqNest('reflect-metadata');
const { ValidationPipe } = reqNest('@nestjs/common');
const dto = (f) => reqNest(path.join(NEST_BACKEND, 'dist/modules/category/dto', f));
const DTO = {
  create: dto('create-category.dto.js').CreateCategoryDto,
  update: dto('update-category.dto.js').UpdateCategoryDto,
  move: dto('move-category.dto.js').MoveCategoryDto,
};
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });

const S = (...ma) => String.fromCharCode(...ma);
const J = (o) => JSON.stringify(o);
const SUR = S(0xd800);
const EMOJI = S(0xd83d, 0xde00);

async function chay(ten, than) {
  const v = than === '' ? undefined : JSON.parse(than);
  try {
    await pipe.transform(v, { type: 'body', metatype: DTO[ten], data: undefined });
    return { ketQua: 'qua' };
  } catch (e) {
    if (typeof e?.getStatus === 'function' && e.getStatus() === 400) {
      return { ketQua: '400', msgJSON: JSON.stringify(e.getResponse().message[0]), tatCaJSON: JSON.stringify(e.getResponse().message) };
    }
    if (e instanceof RangeError || e instanceof URIError) return { ketQua: '500', nem: e.name };
    throw e;
  }
}

const ca = []; // {id, dto, than, muon?}
const them = (id, d, than, muon) => ca.push({ id: `${d}-${id}`, dto: d, than, muon });

// (1) Thân của KS3 M1 §1.4, kèm kỳ vọng ghi tay (qua ⇒ "qua", 400 ⇒ "400 <msg>").
const OKC = { name: 'x', slug: 'x' };
them('ks3-root-ok', 'create', J({ name: 'Mới', slug: 'moi' }), 'qua');
them('ks3-con-ok', 'create', J({ name: 'Con', slug: 'con', parentId: 'p', iconUrl: 'x', position: 5, isActive: false }), 'qua');
them('ks3-parent-null', 'create', J({ ...OKC, parentId: null }), 'qua');
them('ks3-parent-rong', 'create', J({ ...OKC, parentId: '' }), 'qua');
them('ks3-rong', 'create', J({}), '400 name must be shorter than or equal to 255 characters');
them('ks3-slug-sai', 'create', J({ name: 'x', slug: 'A b' }), '400 Slug chỉ gồm a-z, 0-9, dấu -');
them('ks3-thua-truong', 'create', J({ ...OKC, level: 3 }), '400 property level should not exist');
them('ks3-than-mang', 'create', J([OKC]), '400 property 0 should not exist');
them('ks3-position-chuoi', 'create', J({ ...OKC, position: '1' }), '400 position must be an integer number');
them('ks3-position-le', 'create', J({ ...OKC, position: 1.5 }), '400 position must be an integer number');
them('ks3-position-tran', 'create', J({ ...OKC, position: 2147483648 }), 'qua');
them('ks3-position-am', 'create', J({ ...OKC, position: -1 }), 'qua');
them('ks3-active-chuoi', 'create', J({ ...OKC, isActive: 'true' }), '400 isActive must be a boolean value');
them('ks3-name-256', 'create', J({ name: 'n'.repeat(256), slug: 'x' }), '400 name must be shorter than or equal to 255 characters');
them('ks3-name-nul', 'create', J({ name: 'a\u0000b', slug: 'x' }), 'qua');
them('ks3-name-khoang-trang', 'create', J({ name: ' ', slug: 'x' }), 'qua');
them('ks3-icon-null', 'create', J({ ...OKC, iconUrl: null }), 'qua');
them('ks3-khong-than', 'create', '', '400 name must be shorter than or equal to 255 characters');
them('ks3-ok', 'update', J({ name: 'A2 mới', position: 9 }), 'qua');
them('ks3-rong', 'update', J({}), 'qua');
them('ks3-parent', 'update', J({ parentId: 'b' }), '400 property parentId should not exist');
them('ks3-icon-null', 'update', J({ iconUrl: null }), 'qua');
them('ks3-name-null', 'update', J({ name: null }), 'qua');
them('ks3-ok', 'move', J({ newParentId: 'b' }), 'qua');
them('ks3-null', 'move', J({ newParentId: null }), 'qua');
them('ks3-rong', 'move', J({}), 'qua');

// (2) Ma trận field × giá trị: mỗi field của mỗi DTO nhận từng giá trị, field
// bắt buộc khác giữ hợp lệ.
const GIA_TRI = {
  null: null, so0: 0, so5: 5, am: -3, le: 2.5, false: false, true: true, mang: [], mangSo: [1], obj: {}, rong: '',
  chuoi: 'abc', khoang: '   ', hoa: 'ABC', dai255: 'a'.repeat(255), dai256: 'a'.repeat(256), emoji255: EMOJI.repeat(255),
  emoji256: EMOJI.repeat(256), sur: 'a' + SUR, slugGach2: 'a--b', slugGachDau: '-a', slugGachCuoi: 'a-', slugOk: 'a-b-1',
  chuoiSo: '1', chuoiTrue: 'true', soLon: 1e21, soAmKhong: -0,
};
const FIELD = {
  create: ['name', 'slug', 'parentId', 'iconUrl', 'position', 'isActive'],
  update: ['name', 'slug', 'iconUrl', 'position', 'isActive'],
  move: ['newParentId'],
};
const NEN = { create: OKC, update: {}, move: {} };
for (const [d, fs] of Object.entries(FIELD)) {
  for (const f of fs) {
    for (const [k, v] of Object.entries(GIA_TRI)) them(`${f}-${k}`, d, J({ ...NEN[d], [f]: v }));
    them(`${f}-vang`, d, J(Object.fromEntries(Object.entries(NEN[d]).filter(([x]) => x !== f))));
  }
}

// (3) Hình thân và tổ hợp lỗi nhiều field.
for (const d of Object.keys(DTO)) {
  them('than-null', d, 'null');
  them('than-so', d, '5');
  them('than-chuoi', d, '"x"');
  them('than-mang-rong', d, '[]');
  them('key-la', d, J({ ...NEN[d], la: 1 }));
  them('key-la-truoc', d, J({ la: 1, ...NEN[d] }));
  them('proto', d, '{"__proto__":{"x":1}}');
  them('constructor', d, J({ ...NEN[d], constructor: 1 }));
  them('key-sur', d, '{"a\\ud800":1}');
}
them('loi-hai-field', 'create', J({ name: 5, slug: 5 }));
them('loi-slug-va-position', 'create', J({ name: 'x', slug: 'A', position: 'x' }));
them('loi-name-thieu-slug-sai', 'create', J({ slug: 'A' }));
them('loi-ba-field', 'update', J({ name: '', slug: 'A', position: 1.5 }));
them('loi-active-va-icon', 'update', J({ iconUrl: 5, isActive: 1 }));

const ra = [J({ _dau: { node: NODE, script: SCRIPT, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } })];
const lech = [];
const dem = {};
for (const c of ca) {
  const kq = await chay(c.dto, c.than);
  if (c.muon) {
    const duoc = kq.ketQua === 'qua' ? 'qua' : kq.ketQua === '500' ? `500 ${kq.nem}` : `400 ${JSON.parse(kq.msgJSON)}`;
    if (duoc !== c.muon) lech.push(`${c.id}: muốn ${c.muon}, được ${duoc}`);
  }
  dem[c.dto] = (dem[c.dto] ?? 0) + 1;
  ra.push(J({ id: c.id, nhom: 'dto', dto: c.dto, thanB64: Buffer.from(c.than, 'utf8').toString('base64'), ...kq, khongTatDinh: false }));
}
const ids = new Set(ca.map((c) => c.id));
if (ids.size !== ca.length) {
  console.error('p-category-dto: id trùng');
  process.exit(1);
}
console.log(ra.join('\n'));
console.error(`p-category-dto: ${ra.length} dòng (gồm _dau); ` + Object.entries(dem).map(([k, v]) => `${k}: ${v}`).join(', '));
if (lech.length) {
  for (const l of lech) console.error('LỆCH ' + l);
  process.exit(1);
}
