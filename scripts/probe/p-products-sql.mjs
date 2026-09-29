#!/usr/bin/env node
// scripts/probe/p-products-sql.mjs
//
// SP1 lát 1c.2 (spec §12.B; KS1c mảng listing §2 và mảng "Nền Go cho SQL
// động" §1.2, PROBE-PRISMA): Prisma client THẬT của NestJS
// (backend/dist/generated/prisma, Prisma 7.8 + @prisma/adapter-pg) phát
// NGUYÊN VĂN câu SQL nào cho route listing GET /api/v1/products? Probe gọi
// chính ProductViewRepository.findAllCursor đã build trong dist
// (product-view.repository.ts:22-66), với cursor mã hoá bằng chính
// encodeCursor của Nest (shared/utils/cursor.ts), nên mọi bước giữa query và
// SQL — decodeCursor, where, orderBy, take = limit + 1, new Prisma.Decimal —
// là code thật, không chép lại.
//
// Vì sao cần: câu Go của catalog/productview (store_dynamic.go) phải trùng
// từng ký tự câu Prisma, trừ các chỗ ghi ở spec §12.B (is_flash_sale literal,
// ::text::uuid, CTE cho popular/price_* có cursor). Mốc chép từ output của
// probe này: internal/catalog/productview/prisma_test.go (sinh bằng script),
// dùng cho unit so chữ SQL và integration so dãy id. Khi Nest đổi
// findAllCursor hay nâng Prisma/adapter, chạy lại probe và so output với mốc.
//
// KHÔNG nối database nào: pool là lớp con của pg.Pool (adapter kiểm
// `instanceof pg.Pool`; truyền object thường thì adapter TỰ mở pool riêng tới
// localhost:5432 — sự cố đã ghi ở KS1b §9) với query() chỉ ghi lại câu lệnh
// cùng tham số và trả rỗng, connect() luôn từ chối. Pool trả 0 dòng nên nhánh
// cắt trong bộ nhớ của Prisma (popular/price_* có cursor) không chạy tới dòng
// nào; test Go tự làm phép cắt đó.
//
// Output (stdout), mỗi mục:
//   ==== <tên mục>
//   -- opts <JSON: sort, limit, categoryId, shopId, isFlashSale, minPrice,
//           maxPrice (chuỗi query trước Number()), cursorId (id mà
//           decodeCursor trả, null ⇒ trang 1)>
//   -- params <JSON các tham số node-pg nhận>
//   <câu SQL, một dòng>
//   <dòng trống>
// (có dòng "!! LOI: …" sau tiêu đề nếu Prisma ném lỗi). Tất định: không in
// phiên bản hay đường dẫn máy.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-products-sql.mjs > /tmp/p-products-sql.out
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const pg = req('pg');
const { PrismaPg } = req('@prisma/adapter-pg');
const { PrismaClient } = req(path.join(NEST_BACKEND, 'dist', 'generated', 'prisma', 'client.js'));
const { ProductViewRepository } = req(path.join(NEST_BACKEND, 'dist', 'modules', 'product-view', 'product-view.repository.js'));
const { encodeCursor, decodeCursor } = req(path.join(NEST_BACKEND, 'dist', 'shared', 'utils', 'cursor.js'));

// Giá trị của probe; prisma_test.go (probeCat, probeShop, probeCID, probeMin,
// probeMax) nhận lại đúng các giá trị này, test thay chúng bằng dữ liệu test.
const CAT = '5b1c0000-0000-7000-8000-0000000000ca';
const SHOP = '5b1c0000-0000-7000-8000-0000000005b0';
const CID = '5b1c0000-0000-7000-8000-000000000001';
const MIN = '1000.5';
const MAX = '5000.25';
const LUC = new Date(Date.UTC(2026, 8, 19, 9, 0, 0, 205));
const SORTS = ['recent', 'popular', 'price_asc', 'price_desc'];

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
const repo = new ProductViewRepository(prisma);

// q: query SAU ValidationPipe, như product.controller.ts:62-72 truyền vào repo;
// minPrice/maxPrice là chuỗi query, Number() như @Type(() => Number). cursorId
// (chuỗi) được mã hoá bằng encodeCursor; cursorThô đi nguyên văn.
async function chay(nhan, q) {
  const opts = {
    sort: q.sort,
    limit: q.limit,
    categoryId: q.categoryId,
    shopId: q.shopId,
    isFlashSale: q.isFlashSale,
    minPrice: q.minPrice === undefined ? undefined : Number(q.minPrice),
    maxPrice: q.maxPrice === undefined ? undefined : Number(q.maxPrice),
    cursor: q.cursorId !== undefined ? encodeCursor({ id: q.cursorId, createdAt: LUC }) : q.cursorTho,
  };
  const giai = opts.cursor ? decodeCursor(opts.cursor) : null;
  const truoc = nhatKy.length;
  let loi = null;
  try {
    await repo.findAllCursor(opts);
  } catch (e) {
    loi = `${e.constructor?.name}: ${String(e.message).split('\n').filter(Boolean).slice(-1)[0]}`;
  }
  console.log(`==== ${nhan}`);
  if (loi) console.log(`!! LOI: ${loi}`);
  console.log(`-- opts ${JSON.stringify({
    sort: q.sort ?? null,
    limit: q.limit ?? null,
    categoryId: q.categoryId ?? null,
    shopId: q.shopId ?? null,
    isFlashSale: q.isFlashSale ?? null,
    minPrice: q.minPrice ?? null,
    maxPrice: q.maxPrice ?? null,
    cursorId: giai ? giai.id : null,
  })}`);
  for (const { text, values } of nhatKy.slice(truoc)) {
    console.log(`-- params ${JSON.stringify(values)}`);
    console.log(text);
  }
  console.log();
}

const DU = { categoryId: CAT, shopId: SHOP, isFlashSale: true, minPrice: MIN, maxPrice: MAX };

// 4 sort × {trang 1, có cursor} × {không filter, đủ 5 filter}.
for (const sort of SORTS) {
  await chay(`sort=${sort}, trang 1`, { sort });
  await chay(`sort=${sort}, co cursor`, { sort, cursorId: CID });
  await chay(`sort=${sort}, du 5 filter, trang 1`, { sort, ...DU });
  await chay(`sort=${sort}, du 5 filter, co cursor`, { sort, ...DU, cursorId: CID });
}

// Từng filter một, mỗi filter cả trang 1 lẫn có cursor, sort xoay vòng.
const DON = [
  ['categoryId', { categoryId: CAT }],
  ['shopId', { shopId: SHOP }],
  ['isFlashSale=true', { isFlashSale: true }],
  ['isFlashSale=false', { isFlashSale: false }],
  ['minPrice', { minPrice: MIN }],
  ['maxPrice', { maxPrice: MAX }],
];
for (const [i, [ten, loc]] of DON.entries()) {
  await chay(`${ten}, sort=${SORTS[i % 4]}, trang 1`, { sort: SORTS[i % 4], ...loc });
  await chay(`${ten}, sort=${SORTS[(i + 1) % 4]}, co cursor`, { sort: SORTS[(i + 1) % 4], ...loc, cursorId: CID });
}

// Decimal biên: chuỗi query → Number() → new Prisma.Decimal → tham số text.
for (const so of ['1e21', '1e400', 'Infinity', '1e-7', '5e-324', '0.30000000000000004', '123456789.123456789',
  '1.7976931348623157e308', '0x10', ' 100000.50']) {
  await chay(`minPrice=${JSON.stringify(so)}`, { sort: 'recent', minPrice: so });
}
for (const so of ['Infinity', '1e21']) {
  await chay(`maxPrice=${JSON.stringify(so)}`, { sort: 'recent', maxPrice: so });
}

// Cursor biên: id viết HOA, {uuid}, không phải uuid, chuỗi rỗng — ở nhánh DB
// (recent) và nhánh cắt trong bộ nhớ (popular); cursor rác ⇒ trang 1.
for (const sort of ['recent', 'popular']) {
  await chay(`sort=${sort}, cursor id VIET HOA`, { sort, cursorId: CID.toUpperCase() });
  await chay(`sort=${sort}, cursor id {uuid}`, { sort, cursorId: `{${CID}}` });
  await chay(`sort=${sort}, cursor id KHONG phai uuid ("abc")`, { sort, cursorId: 'abc' });
  await chay(`sort=${sort}, cursor id chuoi rong`, { sort, cursorId: '' });
}
await chay('sort=popular, cursor rac (khong giai duoc)', { sort: 'popular', cursorTho: '!!!' });

// take = limit + 1 theo limit của query.
await chay('limit=1, sort=price_asc, co cursor', { sort: 'price_asc', limit: 1, cursorId: CID });
await chay('limit=100, sort=recent, trang 1', { sort: 'recent', limit: 100 });

await prisma.$disconnect().catch(() => {});
