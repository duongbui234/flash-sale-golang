#!/usr/bin/env node
// scripts/probe/p-category-tree.mjs
//
// SP1 lát 1a, Task 16 (spec §9.1, §9.4): CategoryService.getTree() THẬT của
// NestJS (nạp từ backend/dist) trả gì với từng ca biên? Probe cho service một
// PrismaService giả mà findMany trả đúng các dòng của ca, rồi ghi
// JSON.stringify(roots) — đúng thứ express res.json phát trong trường `data`.
//
// Vì sao cần: spec §9.4 đoán ca chu trình (A↔B, A tự làm cha) làm
// JSON.stringify ném lỗi ⇒ 500. Chạy code thật thì KHÔNG: node trong chu
// trình luôn có cha, nên không bao giờ thành root, và từ root không đi tới
// được chu trình (lần theo parentId từ một node của chu trình không bao giờ
// ra khỏi chu trình). Kết quả: 200, chu trình và mọi nhánh treo dưới nó biến
// mất khỏi cây. Go port nguyên thuật toán nên khớp y hệt.
//
// Dòng giả giữ đúng thứ tự key của model Prisma (prisma/models/catalog/
// category.prisma): findMany trả object theo thứ tự field của model, và
// `{ ...row, children: [] }` giữ thứ tự đó — nên nestJSON là byte thật.
//
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-category-tree.mjs         # chỉ in
//   node scripts/probe/p-category-tree.mjs --ghi   # in + ghi testdata
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const RA = path.join(REPO_GO, 'internal', 'catalog', 'category', 'testdata', 'nest-gettree.json');

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const { CategoryService } = req(path.join(NEST_BACKEND, 'dist', 'modules/category/category.service.js'));

const U = (n) => `019ea7e7-0000-7000-8000-${String(n).padStart(12, '0')}`;
const T0 = '2026-06-08T15:43:43.445Z';

// Thứ tự key = thứ tự field của model Prisma Category.
function dong(id, ten, level, position, parentId, them = {}) {
  return {
    id: U(id),
    name: ten,
    slug: `slug-${id}`,
    iconUrl: them.iconUrl ?? null,
    level,
    position,
    parentId: parentId === null ? null : U(parentId),
    isActive: them.isActive ?? true,
    createdAt: them.createdAt ?? T0,
    updatedAt: them.updatedAt ?? T0,
  };
}

// Mỗi ca: các dòng theo ĐÚNG thứ tự query trả (level, position, name) —
// service không tự sort.
const CAC_CA = [
  {
    ten: 'thu-tu-hang',
    ghiChu: 'con gắn vào cha theo đúng thứ tự hàng; cháu gắn vào con',
    rows: [
      dong(1, 'Điện tử', 0, 0, null),
      dong(2, 'Thời trang', 0, 1, null),
      dong(3, 'Áo', 1, 0, 2),
      dong(4, 'Điện thoại', 1, 0, 1),
      dong(5, 'Laptop', 1, 1, 1),
      dong(6, 'iPhone', 2, 0, 4),
    ],
  },
  {
    ten: 'con-dung-truoc-cha',
    ghiChu: 'lượt 1 dựng đủ map trước khi gắn: con đứng trước cha trong thứ tự hàng vẫn gắn được',
    rows: [dong(1, 'Con', 0, 0, 2), dong(2, 'Cha', 1, 0, null)],
  },
  {
    ten: 'cha-khong-ton-tai',
    ghiChu: 'parentId trỏ tới id không có trong bảng: node thành root, giữ vị trí theo thứ tự hàng',
    rows: [dong(1, 'Gốc 1', 0, 0, null), dong(2, 'Mồ côi', 0, 1, 99), dong(3, 'Gốc 2', 0, 2, null)],
  },
  { ten: 'rong', ghiChu: 'bảng rỗng: data là [] (không phải null)', rows: [] },
  {
    ten: 'chu-trinh-hai-nut',
    ghiChu: 'A↔B: không node nào của chu trình thành root ⇒ biến mất, KHÔNG ném lỗi',
    rows: [dong(1, 'Gốc', 0, 0, null), dong(2, 'A', 1, 0, 3), dong(3, 'B', 1, 1, 2)],
  },
  {
    ten: 'tu-lam-cha',
    ghiChu: 'A.parentId = A: A tự gắn vào children của chính nó, không thành root ⇒ biến mất',
    rows: [dong(1, 'Gốc', 0, 0, null), dong(2, 'A', 1, 0, 2)],
  },
  {
    ten: 'chu-trinh-co-nhanh',
    ghiChu: 'nhánh treo dưới chu trình (C con của A, A↔B) cũng biến mất',
    rows: [dong(1, 'Gốc', 0, 0, null), dong(2, 'A', 1, 0, 3), dong(3, 'B', 1, 1, 2), dong(4, 'C', 2, 0, 2)],
  },
  {
    ten: 'chi-co-chu-trinh',
    ghiChu: 'mọi node nằm trong chu trình: data là []',
    rows: [dong(1, 'A', 0, 0, 2), dong(2, 'B', 0, 1, 1)],
  },
  {
    ten: 'du-cot',
    ghiChu: 'iconUrl có giá trị, isActive false, mili giây có số 0 cuối, createdAt khác updatedAt',
    rows: [
      dong(1, 'Gia dụng & "bếp"', 0, 0, null, {
        iconUrl: 'https://cdn.example/icons/gia-dung.png',
        isActive: false,
        createdAt: '2026-06-08T15:43:43.510Z',
        updatedAt: '2026-06-09T01:02:03.004Z',
      }),
    ],
  },
];

const ketQua = [];
for (const ca of CAC_CA) {
  // Prisma trả DateTime là Date; JSON.stringify gọi toISOString().
  const rowsPrisma = ca.rows.map((r) => ({ ...r, createdAt: new Date(r.createdAt), updatedAt: new Date(r.updatedAt) }));
  const svc = new CategoryService({ category: { findMany: async () => rowsPrisma } });
  const roots = await svc.getTree();
  const nestJSON = JSON.stringify(roots); // ném ở đây thì probe dừng và báo — đúng điều spec §9.4 đoán
  console.log(`${ca.ten.padEnd(20)} ${nestJSON.length} byte  ${ca.ghiChu}`);
  ketQua.push({ ten: ca.ten, ghiChu: ca.ghiChu, rows: ca.rows, nestJSON });
}

if (GHI) {
  const doc = {
    nguon: 'scripts/probe/p-category-tree.mjs — CategoryService.getTree() THẬT từ backend/dist; KHÔNG sửa tay',
    ca: ketQua,
  };
  fs.mkdirSync(path.dirname(RA), { recursive: true });
  fs.writeFileSync(RA, JSON.stringify(doc, null, 2) + '\n');
  console.log(`\nđã ghi ${path.relative(REPO_GO, RA)}`);
}
