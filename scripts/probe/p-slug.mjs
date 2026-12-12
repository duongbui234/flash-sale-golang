#!/usr/bin/env node
// scripts/probe/p-slug.mjs — corpus generateProductSlug (helpers/slug.helper.js
// của dist, slug@11 thật) cho lát 3e. Dòng: {"ten", "id", "slug"} hoặc
// {"ten", "id", "nem": true} khi hàm ném.
//
//   NEST_BACKEND=/đường/dẫn/backend node scripts/probe/p-slug.mjs > internal/catalog/product/testdata/slug.jsonl
'use strict';
import path from 'node:path';
import { createRequire } from 'node:module';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const { generateProductSlug } = req(path.join(NEST_BACKEND, 'dist/modules/product/helpers/slug.helper.js'));
const m = req('slug');
const s = m.default ?? m;

const ID = '01a1d803-1f2e-7000-8000-0000000000ab';
const ten = [
  'Áo Thun Nam Đẹp', 'Áo Thun Nam Đẹp x', 'iPhone 15 Pro Max', 'Điện thoại Samsung Galaxy S24 Ultra 256GB',
  'Nồi cơm điện Sharp 1.8L', 'Bàn phím cơ — RGB', 'A-B--C', '  a  b  ', '---', '!!!', '@#$%', '日本語', '😀', '😀a😀',
  'a b', 'a　b', 'a b', 'a\tb\nc', 'a.b~c_d', 'ĂÂÊÔƠƯăâêôơư', 'ẠẢẤẦẨẪẬ', 'ß', 'Ǆ', 'İstanbul', 'ﬁ',
  'x'.repeat(300), 'ॐ', 'फ़', 'बिय', 'שָׁלוֹם', 'Ελληνικά', 'Русский язык', 'Ünïcödé Çàfé', 'Æsir Œuvre', 'ØÅ', 'ŁódźŻ',
  '₫ 100.000', '100% cotton', 'Size: M/L', 'a+b=c', '​', '﻿a', 'Ⅻ', '①②', 'ａｂｃ', 'ǅ', '́a',
  'a\ud800b', '\udc00', 'x\ud83d', 'mix 😀 é', '<b>x</b>', '&amp;', 'tab\there', 'Ⓐ', 'ꝏ',
];
// Mọi khoá charmap (đơn lẻ và kèm chữ), mọi khoá multicharmap.
for (const k of Object.keys(s.charmap)) ten.push(k, 'a' + k + 'b');
for (const k of Object.keys(s.multicharmap)) ten.push(k, 'x ' + k + ' y', k + k);
// Mọi đơn vị BMP theo khối (kiểm luật bỏ/giữ và khoảng trắng).
for (let c = 0; c < 0x10000; c += 1) {
  if (c >= 0xd800 && c <= 0xdfff) continue;
  if (c % 17 === 0 || c < 0x0800 || /\s/.test(String.fromCharCode(c))) ten.push('a' + String.fromCharCode(c) + 'b');
}
for (const t of ten) {
  try { console.log(JSON.stringify({ ten: t, id: ID, slug: generateProductSlug(t, ID) })); }
  catch { console.log(JSON.stringify({ ten: t, id: ID, nem: true })); }
}
