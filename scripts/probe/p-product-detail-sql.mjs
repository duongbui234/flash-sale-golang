#!/usr/bin/env node
// scripts/probe/p-product-detail-sql.mjs
//
// SP1 lát 1b.2, Task 7 (spec §11.B; KS1b mảng detail §2): Prisma client THẬT
// của NestJS (backend/dist/generated/prisma, Prisma 7.8 + @prisma/adapter-pg)
// phát NGUYÊN VĂN câu SQL nào cho route detail?
//   - findAttributesAndSkus (product.repository.ts:188-200): 5 SELECT;
//   - findById / findBySlug của ProductViewRepository: 1 SELECT, 25 cột.
//
// Vì sao cần: thứ tự `skus` do plan của PG quyết định (Q3 không ORDER BY, S6).
// store_integration_test của catalog/product so thứ tự Go với ĐÚNG câu Q3 in ra
// ở đây (hằng sqlPrismaQ3), chạy trên cùng DB — nên câu đó phải là bản chụp,
// không phải bản viết lại theo trí nhớ.
//
// KHÔNG nối database nào: pool là lớp con của pg.Pool (adapter kiểm
// `instanceof pg.Pool`; truyền object thường thì adapter TỰ mở pool riêng tới
// localhost:5432 — sự cố đã ghi ở KS1b §9) với query() chỉ ghi lại câu lệnh và
// trả dữ liệu dựng tay, connect() luôn từ chối. Q1 được trả một dòng để Prisma
// phát Q2, Q3 với `IN ($1)`; Q2, Q3 trả rỗng nên Q4, Q5 ra dạng `IN (NULL)`.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-product-detail-sql.mjs
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const pg = req('pg');
const { PrismaPg } = req('@prisma/adapter-pg');
const { PrismaClient } = req(path.join(NEST_BACKEND, 'dist', 'generated', 'prisma', 'client.js'));

const ID = '019ea7e7-736c-753f-a134-600cdf4d7387';
const nhatKy = [];

class PoolGia extends pg.Pool {
  query(q, v) {
    const text = typeof q === 'string' ? q : q.text;
    const values = (typeof q === 'string' ? v : q.values) ?? v ?? [];
    nhatKy.push({ text, values });
    let fields = [];
    let rows = [];
    if (text.includes('FROM "catalog"."products"')) {
      fields = [{ name: 'id', dataTypeID: 2950 }]; // uuid
      rows = [[ID]];
    }
    return Promise.resolve({ command: 'SELECT', rowCount: rows.length, rows, fields });
  }

  connect() {
    return Promise.reject(new Error('pool giả: probe không được nối database'));
  }
}

const prisma = new PrismaClient({ adapter: new PrismaPg(new PoolGia()) });

// Nguyên văn product.repository.ts:188-200.
await prisma.product.findFirst({
  where: { id: ID, deleted: 0 },
  select: {
    id: true,
    attributes: { orderBy: { position: 'asc' }, include: { values: { orderBy: { position: 'asc' } } } },
    skus: { include: { inventory: true } },
  },
});
// Nguyên văn product-view.repository.ts:68-76; id viết HOA để thấy Prisma
// truyền nguyên chuỗi xuống PG.
await prisma.productView.findUnique({ where: { id: ID.toUpperCase() } });
await prisma.productView.findUnique({ where: { slug: 'ao-thun' } });

for (const [i, { text, values }] of nhatKy.entries()) {
  console.log(`-- [${i + 1}] params ${JSON.stringify(values)}`);
  console.log(text);
  console.log();
}
await prisma.$disconnect().catch(() => {});
