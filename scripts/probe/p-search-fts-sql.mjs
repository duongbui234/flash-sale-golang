#!/usr/bin/env node
// scripts/probe/p-search-fts-sql.mjs
//
// SP1 lát 1d.2, Task 3 (spec §13.B "FTS"; S45; KS1d Sr §5, C6; PROBE-PRISMA):
// nhánh FTS của GET /api/v1/search trong NestJS — SearchFallbackService THẬT
// (backend/dist, search-fallback.service.ts:31-159) trên Prisma client THẬT
// (Prisma 7.8 + @prisma/adapter-pg 7.8, node-pg 8.20) — phát NGUYÊN VĂN câu
// SQL nào, gửi tham số gì trên dây, và đổi dòng thành `data` degraded ra sao?
// DTO dựng từ query thô bằng node:querystring + ValidationPipe({whitelist,
// forbidNonWhitelisted, transform}) đúng như main.ts, nên mọi bước giữa query
// và SQL — Number(), Boolean(), limit mặc định 24, toTsQuery, Math.min — là
// code thật, không chép lại.
//
// KHÔNG nối database nào: pool là lớp con của pg.Pool (adapter kiểm
// `instanceof pg.Pool`; truyền object thường thì adapter TỰ mở pool riêng tới
// localhost:5432 — sự cố đã ghi ở KS1b §9) với query() chỉ ghi lại câu lệnh
// và trả dòng do probe cấp, connect() luôn từ chối. Dòng cấp cho adapter đi
// qua CHÍNH type parser mà adapter đưa cho node-pg (types.getTypeParser, dạng
// text), như khi node-pg nhận dòng dạng text từ Postgres.
//
// Output (stdout, JSONL, tất định: không in phiên bản hay đường dẫn máy):
//   {"loai":"sql","ten","query","sql","thamSo","duLieu"}
//       query thô ⇒ câu SQL (null: không phát câu nào — emptyResult); thamSo
//       là chuỗi node-pg gửi trên dây (prepareValue của node-pg); duLieu là
//       JSON.stringify của kết quả khi pool trả 0 dòng.
//   {"loai":"tsq","ten","q","tsq"}
//       toTsQuery THẬT của service; q và tsq là mảng code point (tsq null:
//       toTsQuery trả null ⇒ emptyResult).
//   {"loai":"anhXa","ten","dong","duLieu"}
//       dòng của FTS_DONG (giá trị ở dạng text của Postgres) qua adapter +
//       service ⇒ JSON.stringify của `data`: từng dòng một, rồi mọi dòng theo
//       thứ tự file.
//
// internal/search/testdata/fts-prisma.jsonl là output của probe này; test Go
// của FTS (internal/search/store_dynamic_test.go và
// store_dynamic_integration_test.go) đọc nó. Khi Nest đổi
// SearchFallbackService hay nâng Prisma/adapter/node-pg, chạy lại và so.
//
// Chạy (từ gốc repo Go; cần backend đã build, node_modules; Node v24.15.0):
//   node scripts/probe/p-search-fts-sql.mjs > internal/search/testdata/fts-prisma.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// FTS_DONG (mặc định internal/search/testdata/fts-dong.json).
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import qs from 'node:querystring';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const FTS_DONG = process.env.FTS_DONG ?? 'internal/search/testdata/fts-dong.json';

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const pg = req('pg');
const { prepareValue } = req('pg/lib/utils');
const { ValidationPipe } = req('@nestjs/common');
const { PrismaPg } = req('@prisma/adapter-pg');
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const { PrismaClient } = dist('generated/prisma/client.js');
const { SearchFallbackService } = dist('modules/search/services/search-fallback.service.js');
const { SearchQueryDto } = dist('modules/search/dto/search-query.dto.js');

const nhatKy = [];
let dongCap = null; // {fields, rows}: dòng dạng text cho lần query kế; null ⇒ 0 dòng

class PoolGia extends pg.Pool {
  query(q, v) {
    const text = typeof q === 'string' ? q : q.text;
    const values = (typeof q === 'string' ? v : q.values) ?? v ?? [];
    nhatKy.push({ text, values });
    const cap = dongCap ?? { fields: [], rows: [] };
    const layParser = typeof q === 'object' && q.types ? q.types.getTypeParser : pg.types.getTypeParser;
    const rows = cap.rows.map((r) =>
      r.map((x, i) => (x === null ? null : layParser(cap.fields[i].dataTypeID, 'text')(x))),
    );
    return Promise.resolve({ command: 'SELECT', rowCount: rows.length, rows, fields: cap.fields });
  }

  connect() {
    return Promise.reject(new Error('pool giả: probe không được nối database'));
  }
}

const prisma = new PrismaClient({ adapter: new PrismaPg(new PoolGia()) });
const svc = new SearchFallbackService(prisma);
// Đúng tuỳ chọn của app.useGlobalPipes trong backend/src/main.ts.
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });

const out = (o) => process.stdout.write(JSON.stringify(o) + '\n');
const cp = (s) => [...s].map((c) => c.codePointAt(0));

// Query thô ⇒ instance SearchQueryDto như route /search nhận. Ca nào 400 thì
// probe dừng: mọi ca của probe phải là query hợp lệ.
async function dto(raw) {
  return pipe.transform(qs.parse(raw), { type: 'query', metatype: SearchQueryDto, data: '' });
}

async function sql(ten, raw) {
  const d = await dto(raw);
  const truoc = nhatKy.length;
  const kq = await svc.search(d);
  const moi = nhatKy.slice(truoc);
  if (moi.length > 1) throw new Error(`${ten}: phát ${moi.length} câu, muốn tối đa 1`);
  const c = moi[0];
  out({
    loai: 'sql',
    ten,
    query: raw,
    sql: c ? c.text : null,
    thamSo: c ? c.values.map((x) => prepareValue(x)) : null,
    duLieu: JSON.stringify(kq),
  });
}

function tsq(ten, cps) {
  const kq = svc.toTsQuery(String.fromCodePoint(...cps));
  out({ loai: 'tsq', ten, q: cps, tsq: kq === null ? null : cp(kq) });
}

// 11 cột của câu FTS theo thứ tự SELECT, với OID Postgres trả.
const COT = [
  ['id', 2950], ['shop_id', 2950], ['name', 25], ['slug', 25], ['thumbnail_url', 25], ['sold_count', 23],
  ['min_price', 1700], ['max_price', 1700], ['avg_rating', 1700], ['review_count', 23], ['is_flash_sale', 16],
];
const FIELDS = COT.map(([name, oid]) => ({ name, dataTypeID: oid, format: 'text' }));

async function anhXa(ten, ds) {
  dongCap = { fields: FIELDS, rows: ds.map((d) => COT.map(([c]) => d[c])) };
  try {
    const kq = await svc.search(await dto('q=seed'));
    out({ loai: 'anhXa', ten, dong: ds.map((d) => d.id), duLieu: JSON.stringify(kq) });
  } finally {
    dongCap = null;
  }
}

// Giá trị khớp internal/search/testdata/fts-dong.json.
const P = '5b1f0000-0000-7000-8000-';
const CAT_A = P + '00000000c001';
const CAT_B = P + '00000000c002';
const SHOP_A = P + '00000000a001';
const SHOP_B = P + '00000000a002';

// Sáu filter theo đúng thứ tự service nối vào WHERE; ba bộ giá trị: thường;
// UUID HOA / {uuid}, isFlashSale=0 (false), minPrice= (0); UUID 32 hex liền,
// isFlashSale=false (false — @ToBoolean() của Nest 475ac71), số 0x10 và 1e21.
const LOC = ['category', 'shopId', 'isFlashSale', 'minPrice', 'maxPrice', 'rating'];
const BO = [
  { category: CAT_A, shopId: SHOP_A, isFlashSale: 'true', minPrice: '100000', maxPrice: '200000', rating: '1' },
  { category: CAT_B.toUpperCase(), shopId: `{${SHOP_B}}`, isFlashSale: '0', minPrice: '', maxPrice: '120000', rating: '4' },
  { category: CAT_A, shopId: SHOP_A.replaceAll('-', ''), isFlashSale: 'false', minPrice: '0x10', maxPrice: '1e21', rating: '3' },
];

const THEM = [
  ['q HOA', 'q=SEED'],
  ['q tien to', 'q=se'],
  ['q hai tu', 'q=seed%20alpha'],
  ['q dau phay', 'q=seed,alpha'],
  ['q gach noi', 'q=rustic-granite,%20x.y'],
  ['q co dau', 'q=s%E1%BA%A3n%20ph%E1%BA%A9m'],
  ['q khong dau', 'q=san%20pham'],
  ['q so', 'q=1b'],
  ['q nbsp', 'q=seed%C2%A0alpha'],
  ['q u3000', 'q=seed%E3%80%80alpha'],
  ['q khoang trang hai dau', 'q=%20%20seed%20%20'],
  ['q dau cong', 'q=+seed+'],
  ['q bronze', 'q=bronze'],
  ['q bronze seed', 'q=bronze%20seed'],
  ['q ba cham', 'q=...'],
  ['q gach', 'q=-'],
  ['q gach duoi', 'q=_'],
  ['q dau cau', 'q=,.-_'],
  ['q mot cach', 'q=+'],
  ['q ba cham shopId abc', 'q=...&shopId=abc'],
  ['limit 1', 'q=seed&limit=1'],
  ['limit 5', 'q=seed&limit=5'],
  ['limit 24', 'q=seed&limit=24'],
  ['limit 25', 'q=seed&limit=25'],
  ['limit 100', 'q=seed&limit=100'],
  ['limit 10001', 'q=seed&limit=10001'],
  ['limit 1e2', 'q=seed&limit=1e2'],
  ['shopId abc', 'q=seed&shopId=abc'],
  ['category abc', 'q=seed&category=abc'],
  ['shopId rong', 'q=seed&shopId='],
  ['category rong', 'q=seed&category='],
  ['minPrice 0', 'q=seed&minPrice=0'],
  ['minPrice rong', 'q=seed&minPrice='],
  ['minPrice am 0', 'q=seed&minPrice=-0'],
  ['maxPrice 120000', 'q=seed&maxPrice=120000'],
  ['minPrice 2^63', 'q=seed&minPrice=9223372036854775807'],
  ['maxPrice 1e21', 'q=seed&maxPrice=1e21'],
  ['minPrice cach 5', 'q=seed&minPrice=%205'],
  ['rating 6', 'q=seed&rating=6'],
  ['rating 1e39', 'q=seed&rating=1e39'],
  ['isFlashSale true', 'q=seed&isFlashSale=true'],
  ['isFlashSale false', 'q=seed&isFlashSale=false'],
  ['isFlashSale FALSE', 'q=seed&isFlashSale=FALSE'],
  ['isFlashSale 0', 'q=seed&isFlashSale=0'],
  ['sort cursor', 'q=seed&sort=price_asc&cursor=WzFd'],
];

const TSQ = [
  ['vi du spec 1', cp('rustic-granite, x.y')],
  ['vi du spec 2', cp('sản phẩm')],
  ['ba cham', cp('...')],
  ['hai cach', cp('  ')],
  ['rong', []],
  ['garay 10d50', [0x10d50, 0x10d51]],
  ['garay 10d40', [0x10d40, 0x10d41]],
  ['garay 10d65 sau a', [0x61, 0x10d65]],
  ['cjk ext j', [0x323b0, 0x323b1]],
  ['nbsp giua', [0x61, 0xa0, 0x62]],
  ['vt dau', [0x0b, 0x61, 0x62]],
  ['u2028 giua', [0x61, 0x2028, 0x62]],
  ['u3000 giua', [0x61, 0x3000, 0x62]],
  ['bom dau', [0xfeff, 0x61, 0x62]],
  ['u180e giua', [0x61, 0x180e, 0x62]],
  ['u200b giua', [0x61, 0x200b, 0x62]],
  ['u0085 giua', [0x61, 0x85, 0x62]],
  ['dau ket hop', [0x65, 0x301, 0x6e]],
  ['so a rap', [0x663, 0x664]],
  ['so la ma', [0x216b]],
  ['mu hai', [0x78, 0xb2]],
  ['emoji', [0x61, 0x1f600, 0x62]],
  ['gach duoi cham phay', cp('a-b_c.d,e f')],
  ['nhieu tu', cp('a b  c\td\ne')],
];

for (let mask = 0; mask < 1 << LOC.length; mask++) {
  for (let k = 0; k < BO.length; k++) {
    if (mask === 0 && k > 0) break; // không filter: một ca
    const loc = LOC.filter((_, i) => mask & (1 << i));
    const raw = ['q=seed', ...loc.map((f) => `${f}=${encodeURIComponent(BO[k][f])}`)].join('&');
    await sql(`bo ${k + 1}: ${loc.length ? loc.join(' ') : 'khong loc'}`, raw);
  }
}
for (const [ten, raw] of THEM) await sql(ten, raw);

for (const [ten, cps] of TSQ) tsq(ten, cps);
// Mọi khoảng trắng của V8 (/\s/) trong BMP, xen giữa chữ.
const trang = [];
for (let c = 0; c < 0x10000; c++) if (c < 0xd800 || c > 0xdfff) if (/\s/.test(String.fromCodePoint(c))) trang.push(c);
tsq('moi khoang trang V8', trang.flatMap((c) => [0x61, c]).concat([0x62]));
// Mẫu đều trên toàn dải (bước 509, bỏ surrogate), 60 code point mỗi mục.
const mau = [];
for (let c = 0; c <= 0x10ffff; c += 509) if (c < 0xd800 || c > 0xdfff) mau.push(c);
for (let i = 0; i < mau.length; i += 60) tsq(`mau ${i / 60 + 1}`, mau.slice(i, i + 60));

const dongTho = JSON.parse(fs.readFileSync(FTS_DONG, 'utf8'));
for (const d of dongTho) await anhXa(d.id, [d]);
await anhXa('moi dong', dongTho);

await prisma.$disconnect().catch(() => {});
