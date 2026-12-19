#!/usr/bin/env node
// scripts/probe/p-dto-product.mjs — corpus DTO lồng của lát 3e (ghi product).
//
// p-dto.mjs chỉ sinh biến thể phẳng; DTO của product có @ValidateNested (mảng
// attributes, skus), @IsObject (sku.attributes) và @IsString/@IsNotEmpty
// ({each: true}). Script này chạy ValidationPipe như main.ts (whitelist,
// forbidNonWhitelisted, transform) trên DTO THẬT của dist với biến thể theo
// đường dẫn lồng, và ghi như p-dto.mjs:
//   {"id","dto","dauVao","ketQua":"qua"|"400"|"500","msgJSON"?,"giaTri"?}
//
// Chạy (gốc repo Go):
//   NEST_BACKEND=/đường/dẫn/backend node scripts/probe/p-dto-product.mjs > internal/catalog/product/testdata/dto-ghi.jsonl
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const reqNest = createRequire(path.join(NEST_BACKEND, 'package.json'));
reqNest('reflect-metadata');
const { ValidationPipe } = reqNest('@nestjs/common');
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });
const dto = (f) => reqNest(path.join(NEST_BACKEND, 'dist', 'modules/product/dto', f));
const { CreateProductDto, CreateAttributeDto, CreateSkuDto } = dto('create-product.dto.js');
const { UpdateProductDto } = dto('update-product.dto.js');
const { UpdateSkuDto } = dto('update-sku.dto.js');
const LOP = { tao: CreateProductDto, sua: UpdateProductDto, sku: UpdateSkuDto, thuocTinh: CreateAttributeDto, themSku: CreateSkuDto };

const J = (o) => JSON.stringify(o);
async function chay(lop, dauVao) {
  const v = dauVao === '' ? undefined : JSON.parse(dauVao);
  try {
    const kq = await pipe.transform(v, { type: 'body', metatype: lop, data: undefined });
    return { ketQua: 'qua', giaTri: J(kq) };
  } catch (e) {
    if (typeof e?.getStatus === 'function' && e.getStatus() === 400) return { ketQua: '400', msgJSON: J(e.getResponse().message[0]), tatCaJSON: JSON.stringify(e.getResponse().message) };
    return { ketQua: '500', nem: String(e?.name) };
  }
}

const CAT = '01900000-0000-7000-8000-000000001001';
const attr = () => ({ name: 'Màu', values: ['Đỏ', 'Xanh'] });
const attr2 = () => ({ name: 'Size', position: 1, values: ['M'] });
const sku = () => ({ sku: 'A-1', price: 100, originalPrice: 120, attributes: { 'Màu': 'Đỏ', Size: 'M' }, stock: 5 });
const tao = () => ({ name: 'Áo', description: 'mô tả', categoryId: CAT, attributes: [attr(), attr2()], skus: [sku()] });

// Đặt giá trị tại đường dẫn (mảng khoá); undefined ⇒ xoá khoá.
function dat(o, duong, gt) {
  const goc = structuredClone(o);
  let x = goc;
  for (const k of duong.slice(0, -1)) x = x[k];
  const cuoi = duong[duong.length - 1];
  if (gt === undefined) delete x[cuoi]; else x[cuoi] = gt;
  return goc;
}

const SAI = {
  vang: undefined, null: null, so: 123, le: 1.5, am: -1, khong: 0, amKhong: -0, bool: true, sai: false, mangRong: [], mang: ['x'],
  mangSo: [1], obj: {}, objCo: { a: 'b' }, chuoiRong: '', chuoi: 'abc', khoangTrang: '   ', chuoiSo: '1', lon: 1e20, intMax: 2147483648,
  vocCuc: 1e400, nho: 1e-7, uuid: CAT, uuidHoa: CAT.toUpperCase(), uuidNgoac: '{' + CAT + '}', html: '<b>x</b> y', script: '<script>a</script>',
  mangNull: [null], mangRongChuoi: [''], mangLong: [['x']], mangObj: [{}], mangMix: ['a', 1],
};

const ca = [];
const them = (lop, id, o) => ca.push({ id: `${lop}-${id}`, dto: lop, dauVao: typeof o === 'string' ? o : J(o) });

// --- tao: mọi field gốc ---
const goc = tao();
them('tao', 'hop-le', goc);
them('tao', 'toi-thieu', { name: 'a', categoryId: CAT, attributes: [], skus: [] });
them('tao', 'rong', {});
them('tao', 'khong-than', '');
them('tao', 'null', 'null');
them('tao', 'mang', [goc]);
them('tao', 'chuoi', '"x"');
them('tao', 'thua-key', { ...goc, hacker: 1 });
them('tao', 'thua-key-truoc', { hacker: 1, ...goc });
them('tao', 'proto', '{"__proto__":{"x":1},' + J(goc).slice(1));
them('tao', 'shopId', { ...goc, shopId: 'abc' });
them('tao', 'shopId-so', { ...goc, shopId: 5 });
for (const k of ['shopId', 'name', 'description', 'categoryId', 'attributes', 'skus']) {
  for (const [t, gt] of Object.entries(SAI)) them('tao', `${k}-${t}`, dat(goc, [k], gt));
}
// --- tao: attributes[i] ---
for (const k of ['name', 'position', 'values']) {
  for (const [t, gt] of Object.entries(SAI)) them('tao', `a0-${k}-${t}`, dat(goc, ['attributes', 0, k], gt));
  for (const [t, gt] of Object.entries(SAI)) them('tao', `a1-${k}-${t}`, dat(goc, ['attributes', 1, k], gt));
}
for (const [t, gt] of Object.entries(SAI)) them('tao', `a0-${t}`, dat(goc, ['attributes', 0], gt));
for (const [t, gt] of Object.entries(SAI)) them('tao', `a1-${t}`, dat(goc, ['attributes', 1], gt));
them('tao', 'a0-thua', dat(goc, ['attributes', 0, 'x'], 1));
them('tao', 'a0-thua-hai', dat(dat(goc, ['attributes', 0, 'x'], 1), ['attributes', 0, 'y'], 2));
them('tao', 'a0-thua-va-sai', dat(dat(goc, ['attributes', 0, 'x'], 1), ['attributes', 0, 'name'], 5));
them('tao', 'a0-sai-a1-thua', dat(dat(goc, ['attributes', 1, 'x'], 1), ['attributes', 0, 'name'], 5));
them('tao', 'a0-toString', dat(goc, ['attributes', 0, 'toString'], 1));
them('tao', 'a0-constructor', dat(goc, ['attributes', 0, 'constructor'], 1));
them('tao', 'a0-values-each', dat(goc, ['attributes', 0, 'values'], ['a', '', 3]));
them('tao', 'a0-values-mot-rong', dat(goc, ['attributes', 0, 'values'], ['a', '']));
them('tao', 'a0-values-so-rong', dat(goc, ['attributes', 0, 'values'], [3, '']));
them('tao', 'a-long-hop-le', dat(goc, ['attributes'], [[attr()]]));
them('tao', 'a-long-sai', dat(goc, ['attributes'], [[{}]]));
them('tao', 'a-long-hai', dat(goc, ['attributes'], [[attr(), 5], {}]));
them('tao', 'a-ba', dat(goc, ['attributes'], [attr(), attr2(), { name: 'X', values: ['1'] }]));
them('tao', 'a-trung-ten', dat(goc, ['attributes'], [attr(), attr()]));
them('tao', 'a-obj-sai', dat(goc, ['attributes'], { name: 5 }));
them('tao', 'a-obj-dung', dat(goc, ['attributes'], attr()));
them('tao', 'a-obj-thua', dat(goc, ['attributes'], { ...attr(), z: 1 }));
// --- tao: skus[i] ---
for (const k of ['sku', 'price', 'originalPrice', 'attributes', 'stock']) {
  for (const [t, gt] of Object.entries(SAI)) them('tao', `s0-${k}-${t}`, dat(goc, ['skus', 0, k], gt));
}
for (const [t, gt] of Object.entries(SAI)) them('tao', `s0-${t}`, dat(goc, ['skus', 0], gt));
them('tao', 's0-thua', dat(goc, ['skus', 0, 'x'], 1));
them('tao', 's0-attr-toString', dat(goc, ['skus', 0, 'attributes'], { toString: 'x', 'Màu': 'Đỏ', Size: 'M' }));
them('tao', 's0-attr-proto', '{"name":"Áo","categoryId":"' + CAT + '","attributes":[],"skus":[{"sku":"A","price":1,"originalPrice":1,"stock":1,"attributes":{"__proto__":{"a":1},"constructor":"x","prototype":1,"b":{"toString":1,"c":[{"valueOf":2,"d":3}]}}}]}');
them('tao', 's0-attr-long', dat(goc, ['skus', 0, 'attributes'], { 'Màu': { a: [1, { b: null }] }, Size: 1e400, '1': 'x', '0': 'y' }));
them('tao', 's0-attr-trung', '{"name":"a","categoryId":"' + CAT + '","attributes":[],"skus":[{"sku":"A","price":1,"originalPrice":1,"stock":1,"attributes":{"a":1,"a":2}}]}');
them('tao', 's-hai-sai', dat(dat(goc, ['skus', 0, 'price'], -1), ['skus'], [{ ...sku(), price: -1 }, { ...sku(), stock: 'x' }]));
them('tao', 's-long', dat(goc, ['skus'], [[sku()]]));
them('tao', 'nhieu-sai', { name: '', categoryId: 'x', attributes: [{ name: '', values: [''] }], skus: [{ sku: '', price: -1, originalPrice: 'x', attributes: [], stock: 1.5 }] });
them('tao', 'nhieu-sai-thua', { zz: 1, name: '', categoryId: 'x', attributes: [{ name: '', values: [''], q: 1 }], skus: 5 });
them('tao', 'sau-loi', { name: 5, attributes: [{ name: 5 }], skus: [{ sku: 5 }] });
them('tao', 'name-viet', dat(goc, ['name'], '  Điện thoại <i>mới</i> &amp; tốt  '));
them('tao', 'desc-rich', dat(goc, ['description'], '<p>a<b>b</b><script>x</script><a href="javascript:1">l</a><img src=x onerror=y></p>'));
them('tao', 'surrogate', '{"name":"a\\ud800b","categoryId":"' + CAT + '","attributes":[{"name":"\\udc00","values":["\\ud800"]}],"skus":[]}');

// --- sua ---
const sua = { name: 'Áo mới', description: 'x', categoryId: CAT };
them('sua', 'hop-le', sua);
them('sua', 'rong', {});
them('sua', 'khong-than', '');
them('sua', 'mang', [sua]);
for (const k of ['name', 'description', 'categoryId', 'shopId', 'attributes', 'skus', 'hacker']) {
  for (const [t, gt] of Object.entries(SAI)) them('sua', `${k}-${t}`, dat(sua, [k], gt));
}
them('sua', 'name-html', { name: '<b></b>' });
them('sua', 'name-khoang', { name: '   ' });

// --- sku (UpdateSkuDto) ---
const usku = { price: 1, originalPrice: 2, status: 1 };
them('sku', 'hop-le', usku);
them('sku', 'rong', {});
them('sku', 'khong-than', '');
for (const k of ['price', 'originalPrice', 'status', 'stock', 'sku']) {
  for (const [t, gt] of Object.entries(SAI)) them('sku', `${k}-${t}`, dat(usku, [k], gt));
}

// --- thuocTinh (CreateAttributeDto) ---
them('thuocTinh', 'hop-le', attr2());
them('thuocTinh', 'rong', {});
them('thuocTinh', 'khong-than', '');
for (const k of ['name', 'position', 'values', 'x']) {
  for (const [t, gt] of Object.entries(SAI)) them('thuocTinh', `${k}-${t}`, dat(attr2(), [k], gt));
}

// --- themSku (CreateSkuDto) ---
them('themSku', 'hop-le', sku());
them('themSku', 'rong', {});
them('themSku', 'khong-than', '');
for (const k of ['sku', 'price', 'originalPrice', 'attributes', 'stock', 'x']) {
  for (const [t, gt] of Object.entries(SAI)) them('themSku', `${k}-${t}`, dat(sku(), [k], gt));
}

const daCo = new Set();
process.stdout.write(J({ _dau: { script: 'scripts/probe/p-dto-product.mjs', node: process.version, ghiChu: 'Sinh từ Node — KHÔNG sửa tay' } }) + '\n');
for (const k of ca) {
  if (daCo.has(k.id)) continue;
  daCo.add(k.id);
  process.stdout.write(J({ id: k.id, dto: k.dto, dauVao: k.dauVao, ...(await chay(LOP[k.dto], k.dauVao)) }) + '\n');
}
