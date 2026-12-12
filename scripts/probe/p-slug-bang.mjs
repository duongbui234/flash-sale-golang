#!/usr/bin/env node
// scripts/probe/p-slug-bang.mjs — sinh bảng charmap/multicharmap của slug@11
// (package mà generateProductSlug dùng) thành Go (lát 3e). Không sửa tay file
// sinh ra.
//
//   NEST_BACKEND=/đường/dẫn/backend node scripts/probe/p-slug-bang.mjs | gofmt > internal/catalog/product/slug_bang.go
'use strict';
import path from 'node:path';
import { createRequire } from 'node:module';
const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const m = req('slug');
const s = m.default ?? m;
const pkg = req('slug/package.json');
const q = (x) => JSON.stringify(x);
const out = [];
out.push('// Code sinh bởi scripts/probe/p-slug-bang.mjs từ slug@' + pkg.version + ' — KHÔNG sửa tay.');
out.push('');
out.push('package product');
out.push('');
out.push('// slugCharmap: khoá MỘT đơn vị UTF-16 (BMP) ⇒ giá trị truthy của slug.charmap.');
out.push('// Khoá dài hơn một đơn vị không bao giờ khớp ở nhánh charmap nên bỏ.');
out.push('var slugCharmap = map[uint16]string{');
for (const k of Object.keys(s.charmap)) {
  const v = s.charmap[k];
  if (k.length !== 1 || !v) continue;
  out.push(`\t0x${k.charCodeAt(0).toString(16).padStart(4, '0')}: ${q(v)},`);
}
out.push('}');
out.push('');
out.push('// slugMulticharmap: khoá nhiều đơn vị (đều BMP) ⇒ giá trị của slug.multicharmap.');
out.push('var slugMulticharmap = map[string]string{');
for (const k of Object.keys(s.multicharmap)) {
  if (!s.multicharmap[k]) continue;
  for (let i = 0; i < k.length; i++) { const c = k.charCodeAt(i); if (c >= 0xd800 && c <= 0xdfff) throw new Error('khoá có surrogate'); }
  out.push(`\t${q(k)}: ${q(s.multicharmap[k])},`);
}
out.push('}');
out.push('');
const lens = [...new Set(Object.keys(s.multicharmap).map((k) => k.length))].sort((a, b) => b - a);
out.push(`// slugDoDaiMulti: độ dài (đơn vị UTF-16) các khoá multicharmap, giảm dần.`);
out.push(`var slugDoDaiMulti = []int{${lens.join(', ')}}`);
console.log(out.join('\n'));
