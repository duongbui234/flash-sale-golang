#!/usr/bin/env node
// scripts/probe/p-reviews-sql.mjs
//
// SP1 lát 1c.1 (spec §12.2; KS1c mảng reviews, PROBE-PRISMA): Prisma client
// THẬT của NestJS (backend/dist/generated/prisma, Prisma 7.8 +
// @prisma/adapter-pg) phát NGUYÊN VĂN câu SQL nào cho findMany của
// ReviewService.runCursorQuery (review.service.ts:432-461) — route
// GET /api/v1/products/:productId/reviews?
//
// Vì sao cần: câu Go của catalog/review (store_dynamic.go) và khối keyset của
// pagination.KeysetPrisma phải trùng từng ký tự câu Prisma (trừ ba chỗ ghi ở
// spec §12.2). Hai mốc chép từ output của probe này:
//   - internal/catalog/review/prisma_test.go: cả 13 mục (tên mục, SQL, tham
//     số), dùng cho unit và integration so chữ SQL / dãy id;
//   - internal/platform/pagination/store_dynamic_integration_test.go
//     (prismaCoCursor): 4 mục "sort=<x> CO cursor".
// Khi Nest đổi runCursorQuery hay nâng Prisma/adapter, chạy lại probe này và
// so output với hai mốc đó.
//
// KHÔNG nối database nào: pool là lớp con của pg.Pool (adapter kiểm
// `instanceof pg.Pool`; truyền object thường thì adapter TỰ mở pool riêng tới
// localhost:5432 — sự cố đã ghi ở KS1b §9) với query() chỉ ghi lại câu lệnh
// cùng tham số và trả rỗng, connect() luôn từ chối.
//
// Output (stdout), mỗi mục:
//   ==== <tên mục>
//   -- params <JSON các tham số node-pg nhận>
//   <câu SQL, một dòng>
//   <dòng trống>
// (có dòng "!! LOI: …" sau tiêu đề nếu Prisma ném lỗi). Tất định: không in
// phiên bản hay đường dẫn máy.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-reviews-sql.mjs > /tmp/p-reviews-sql.out
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const pg = req('pg');
const { PrismaPg } = req('@prisma/adapter-pg');
const { PrismaClient } = req(path.join(NEST_BACKEND, 'dist', 'generated', 'prisma', 'client.js'));

// productId và id cursor của probe; prisma_test.go (probePID, probeCID) thay
// hai giá trị này bằng dữ liệu seed.
const PID = '019ea7e7-736c-753f-a134-600cdf4d7387';
const CID = '5b1c0000-0000-7000-8000-000000000001';
const nhatKy = [];

class PoolGia extends pg.Pool {
  query(q, v) {
    const text = typeof q === 'string' ? q : q.text;
    const values = (typeof q === 'string' ? v : q.values) ?? v ?? [];
    nhatKy.push({ text, values });
    return Promise.resolve({ command: 'SELECT', rowCount: 0, rows: [], fields: [] });
  }

  connect() {
    return Promise.reject(new Error('pool giả: probe không được nối database'));
  }
}

const prisma = new PrismaClient({ adapter: new PrismaPg(new PoolGia()) });

// Nguyên văn review.service.ts:436-447.
function orderByCua(sort) {
  switch (sort) {
    case 'helpful':
      return [{ helpfulCount: 'desc' }, { createdAt: 'desc' }, { id: 'desc' }];
    case 'highest':
      return [{ rating: 'desc' }, { createdAt: 'desc' }, { id: 'desc' }];
    case 'lowest':
      return [{ rating: 'asc' }, { createdAt: 'desc' }, { id: 'desc' }];
    default:
      return [{ createdAt: 'desc' }, { id: 'desc' }];
  }
}

// Nguyên văn review.service.ts:183-190.
function whereCua(filter) {
  return {
    productId: PID,
    status: 'PUBLISHED',
    deletedAt: null,
    ...(filter.rating ? { rating: filter.rating } : {}),
    ...(filter.hasMedia ? { OR: [{ videoUrl: { not: null } }, { NOT: { images: { equals: [] } } }] } : {}),
    ...(filter.hasReply ? { sellerReply: { not: null } } : {}),
  };
}

// chay: một lời gọi findMany như runCursorQuery (review.service.ts:450-455);
// cursorId undefined ⇒ trang 1, còn chuỗi rỗng vẫn đi nhánh có cursor.
async function chay(nhan, filter, cursorId) {
  const cursor = cursorId === undefined ? null : { id: cursorId };
  const limit = filter.limit ?? 20;
  const truoc = nhatKy.length;
  let loi = null;
  try {
    await prisma.productReview.findMany({
      where: whereCua(filter),
      orderBy: orderByCua(filter.sort),
      take: limit + 1,
      ...(cursor ? { cursor: { id: cursor.id }, skip: 1 } : {}),
    });
  } catch (e) {
    loi = `${e.constructor?.name}: ${String(e.message).split('\n').filter(Boolean).slice(-1)[0]}`;
  }
  console.log(`==== ${nhan}`);
  if (loi) console.log(`!! LOI: ${loi}`);
  for (const { text, values } of nhatKy.slice(truoc)) {
    console.log(`-- params ${JSON.stringify(values)}`);
    console.log(text);
  }
  console.log();
}

for (const sort of ['recent', 'helpful', 'highest', 'lowest']) {
  await chay(`sort=${sort} KHONG cursor`, { sort });
  await chay(`sort=${sort} CO cursor`, { sort }, CID);
}
await chay('recent + rating=5 + hasMedia + hasReply + limit=3, KHONG cursor', { sort: 'recent', rating: 5, hasMedia: true, hasReply: true, limit: 3 });
await chay('helpful + rating=5 + hasMedia + hasReply + limit=3, CO cursor', { sort: 'helpful', rating: 5, hasMedia: true, hasReply: true, limit: 3 }, CID);
await chay('cursor id VIET HOA', { sort: 'recent' }, CID.toUpperCase());
await chay('cursor id KHONG phai uuid ("abc")', { sort: 'recent' }, 'abc');
await chay('cursor id chuoi rong', { sort: 'recent' }, '');

await prisma.$disconnect().catch(() => {});
