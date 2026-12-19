#!/usr/bin/env node
// scripts/probe/p-search-khoa.mjs
//
// SP1 lát 1d.2, Task 4 (spec §13.B "search_log", "Cache v2"; S46, S51; KS1d
// Sr §6, §7, C4, C5, Hd §2.3): với một query của GET /api/v1/search, code
// THẬT của NestJS tính ra filters_hash nào cho dòng search_log, và băm key
// cache nào? internal/search (filtersHash, khoaCacheTimKiem) phải ra y hệt;
// test Go đọc corpus probe này ghi, không chép tay giá trị kỳ vọng.
//
// Oracle OFFLINE, đúng chuỗi xử lý của Nest:
//   - node:querystring.parse (Express 5 đặt 'query parser' = 'simple');
//   - ValidationPipe({whitelist, forbidNonWhitelisted, transform}) như
//     backend/src/main.ts, với SearchQueryDto của dist;
//   - SearchService.search THẬT của dist: hashKey(dto) của SearchCacheService
//     THẬT (search.service.ts:72), getOrFetch trên Redis giả đã có sẵn giá trị
//     cho mọi key (nhánh cache hit: không gọi ES, breaker hay fallback), rồi
//     SearchLogService.log THẬT với filters {category, minPrice, maxPrice,
//     rating, sort} (search.service.ts:121-133) trên Prisma giả chụp `data`
//     của searchLog.create.
// Không nối ES, Redis hay DB thật nào.
//
// Mỗi ca một dòng JSON, theo thứ tự của danh sách ca:
//   {"ten", "qs", "dto", "query", "filtersHash", "khoa"}
//     dto: mọi field khác undefined của instance DTO, kể cả mặc định của lớp
//       (sort, limit). Chuỗi ghi "s:<chuỗi>", số ghi theo bit
//       "n:<16 hex big-endian>" (giữ -0 và số lớn), boolean "b:true"/"b:false".
//     query: data.query của searchLog.create (q.slice(0,200)).
//     filtersHash: data.filtersHash. khoa: 32 hex sau "search:result:" của key
//       mà getOrFetch GET.
// Probe tự kiểm các cột hằng của dòng search_log (userId, sessionId null,
// source 'search-bar', resultCount = số item của giá trị cache) và hai vector
// của spec; ca bị ValidationPipe từ chối hay kiểm hỏng ⇒ exit 1.
//
// Tất định: không ngẫu nhiên, không ghi phiên bản Node hay đường dẫn máy.
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-search-khoa.mjs          # in ra stdout
//   node scripts/probe/p-search-khoa.mjs --ghi    # ghi internal/search/testdata/khoa-search.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import qs from 'node:querystring';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const TESTDATA = path.join(REPO_GO, 'internal', 'search', 'testdata', 'khoa-search.jsonl');
const GHI = process.argv.slice(2).includes('--ghi');

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { ValidationPipe, Logger } = req('@nestjs/common');
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const { SearchQueryDto } = dist('modules/search/dto/search-query.dto.js');
const { SearchService } = dist('modules/search/services/search.service.js');
const { SearchCacheService } = dist('modules/search/services/search-cache.service.js');
const { SearchLogService } = dist('modules/search/services/search-log.service.js');

Logger.overrideLogger(false);

// Đúng tuỳ chọn của app.useGlobalPipes trong backend/src/main.ts.
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });

const TIEN_TO = 'search:result:';
// Giá trị cache của mọi key: 2 item ⇒ resultCount của dòng search_log là 2.
const GIA_TRI_CACHE = JSON.stringify({ items: [{}, {}], degraded: false, backend: 'elasticsearch' });

const khongLam = { inc() {}, set() {}, observe() {}, startTimer: () => () => {} };
const metrics = {
  latencySeconds: khongLam,
  cacheHit: khongLam,
  requestsTotal: khongLam,
  resultsZero: khongLam,
  esErrors: khongLam,
};

const bitSo = (n) => {
  const b = Buffer.alloc(8);
  b.writeDoubleBE(n);
  return 'n:' + b.toString('hex');
};
const nhan = (v) => {
  switch (typeof v) {
    case 'number':
      return bitSo(v);
    case 'boolean':
      return 'b:' + v;
    case 'string':
      return 's:' + v;
  }
  throw new Error('giá trị ngoài dự kiến: ' + JSON.stringify(v));
};

// ── Ca (dạng percent-encode như trên dây) ──
const lap = (s, n) => s.repeat(n);
const CA = [
  // Hai vector của spec §13.B.
  ['q-bronze-limit-3', 'q=bronze&limit=3'],
  ['mac-dinh', 'q=soap'],
  // Thứ tự tham số và key bị bỏ im lặng không đổi DTO.
  ['doi-thu-tu', 'limit=3&q=bronze'],
  ['key-bo-qua', 'q=soap&__proto__=x&constructor=y&toString=z'],
  // sort: mặc định relevance; mọi giá trị enum.
  ['sort-relevance', 'q=soap&sort=relevance'],
  ['sort-sold', 'q=soap&sort=sold'],
  ['sort-price-asc', 'q=soap&sort=price_asc'],
  ['sort-price-desc', 'q=soap&sort=price_desc'],
  ['sort-newest', 'q=soap&sort=newest'],
  ['sort-rating', 'q=soap&sort=rating'],
  // Chuỗi rỗng: category có mặt trong filters_hash; key cache coi '' như vắng.
  ['category-rong', 'q=soap&category='],
  ['cursor-rong', 'q=soap&cursor='],
  ['shopid-rong', 'q=soap&shopId='],
  ['category', 'q=soap&category=5b1b0000-0000-7000-8000-000000000403'],
  ['category-khong-uuid', 'q=soap&category=abc'],
  ['shopid', 'q=soap&shopId=5b1b0000-0000-7000-8000-000000000104'],
  ['cursor', 'q=soap&cursor=WzFd'],
  // Số: ép Number(chuỗi), in lại kiểu JS.
  ['minprice-rong', 'q=soap&minPrice='],
  ['minprice-1e3', 'q=soap&minPrice=1e3'],
  ['minprice-0x10', 'q=soap&minPrice=0x10'],
  ['minprice-cach-5', 'q=soap&minPrice=%205'],
  ['minprice-am-0', 'q=soap&minPrice=-0'],
  ['minprice-2-mu-63', 'q=soap&minPrice=9223372036854775807'],
  ['minprice-1e21', 'q=soap&minPrice=1e21'],
  ['maxprice', 'q=soap&maxPrice=120000'],
  ['min-max', 'q=soap&minPrice=100&maxPrice=200'],
  ['rating-4', 'q=soap&rating=4'],
  ['rating-6', 'q=soap&rating=6'],
  ['rating-1e39', 'q=soap&rating=1e39'],
  ['limit-1e2', 'q=soap&limit=1e2'],
  ['limit-10001', 'q=soap&limit=10001'],
  ['limit-1e21', 'q=soap&limit=1e21'],
  ['limit-24', 'q=soap&limit=24'],
  // isFlashSale: @ToBoolean() (Nest 475ac71, d6e4a86): true/1 ⇒ true,
  // false/0 ⇒ false sau trim + hạ chữ; rỗng hay chữ khác ⇒ 400 (không có key).
  ['flash-true', 'q=soap&isFlashSale=true'],
  ['flash-false', 'q=soap&isFlashSale=false'],
  ['flash-0', 'q=soap&isFlashSale=0'],
  ['flash-hoa', 'q=soap&isFlashSale=FALSE'],
  // q nguyên văn: không trim, khoảng trắng JS, chữ ngoài BMP.
  ['q-cach-hai-dau', 'q=%20%20soap%20%20'],
  ['q-cong', 'q=+'],
  ['q-u3000', 'q=%E3%80%80'],
  ['q-u2028', 'q=a%E2%80%A8b'],
  ['q-nbsp', 'q=a%C2%A0b'],
  ['q-tieng-viet', 'q=s%E1%BA%A3n+ph%E1%BA%A9m'],
  ['q-100-chu-dam', 'q=' + lap('%F0%9D%90%80', 100)],
  ['q-dau-cau', 'q=-_.,'],
  // Chuỗi escape kiểu JSON.stringify: ", \, ký tự điều khiển (dạng ngắn hoặc
  // sáu ký tự chữ thường), không escape <, >, &, /, DEL, U+2028, U+2029; byte
  // hỏng ⇒ U+FFFD.
  ['category-dac-biet', 'q=soap&category=%22a%5Cb%3C%3E%26%2F%7F'],
  ['category-dieu-khien', 'q=soap&category=%00%01%08%09%0A%0B%0C%0D%1F'],
  ['category-u2028', 'q=soap&category=%E2%80%A8%E2%80%A9'],
  ['category-ngoai-bmp', 'q=soap&category=%F0%9F%98%80%E1%BA%A3'],
  ['category-byte-hong', 'q=soap&category=%FF%E0%A4'],
  ['shopid-dac-biet', 'q=soap&shopId=%22%3Cscript%3E%E2%80%A8'],
  ['cursor-dac-biet', 'q=soap&cursor=%5C%22%0A%E2%80%A9'],
  // Đủ 10 field.
  [
    'du-10-field',
    'q=bike&category=%C3%A1o&minPrice=1&maxPrice=2000000&rating=3&shopId=s%22h&isFlashSale=1&sort=price_desc&cursor=WzAsIngiXQ&limit=7',
  ],
];

async function chay(ten, raw) {
  let dto;
  try {
    dto = await pipe.transform(qs.parse(raw), { type: 'query', metatype: SearchQueryDto, data: undefined });
  } catch (e) {
    const r = typeof e.getResponse === 'function' ? e.getResponse() : e;
    throw new Error(`${ten}: ValidationPipe từ chối ${JSON.stringify(raw)}: ${JSON.stringify(r.message ?? r)}`);
  }

  const daGet = [];
  const client = {
    async get(k) {
      daGet.push(k);
      return GIA_TRI_CACHE;
    },
    async set() {
      throw new Error(`${ten}: SET ngoài dự kiến (nhánh cache hit)`);
    },
    async eval() {
      throw new Error(`${ten}: EVAL ngoài dự kiến (nhánh cache hit)`);
    },
  };
  const cache = new SearchCacheService({ getClient: () => client });
  const daTao = [];
  const log = new SearchLogService({
    searchLog: {
      create: (a) => {
        daTao.push(a.data);
        return Promise.resolve({});
      },
    },
  });
  const khongGoi = () => {
    throw new Error(`${ten}: ES/breaker/fallback bị gọi ở nhánh cache hit`);
  };
  await new SearchService(null, { search: khongGoi }, { wrap: () => khongGoi }, cache, metrics, log).search(dto, {});

  if (daGet.length !== 1 || !daGet[0].startsWith(TIEN_TO)) throw new Error(`${ten}: GET ${JSON.stringify(daGet)}`);
  if (daTao.length !== 1) throw new Error(`${ten}: searchLog.create gọi ${daTao.length} lần`);
  const d = daTao[0];
  if (d.userId !== null || d.sessionId !== null || d.source !== 'search-bar' || d.resultCount !== 2) {
    throw new Error(`${ten}: cột hằng của search_log lệch: ${JSON.stringify(d)}`);
  }
  const khoa = daGet[0].slice(TIEN_TO.length);
  if (!/^[0-9a-f]{32}$/.test(khoa) || !/^[0-9a-f]{32}$/.test(d.filtersHash)) {
    throw new Error(`${ten}: hash không phải 32 hex: ${khoa} ${d.filtersHash}`);
  }
  const ds = {};
  for (const k of Object.keys(dto)) {
    if (dto[k] !== undefined) ds[k] = nhan(dto[k]);
  }
  return { ten, qs: raw, dto: ds, query: d.query, filtersHash: d.filtersHash, khoa };
}

async function main() {
  const dong = [];
  for (const [ten, raw] of CA) dong.push(await chay(ten, raw));
  const theoTen = Object.fromEntries(dong.map((d) => [d.ten, d]));
  if (theoTen['q-bronze-limit-3'].khoa !== '9bea9796bbaf0939920ab201a8bb6402') {
    throw new Error('vector khoá q=bronze&limit=3 lệch spec: ' + theoTen['q-bronze-limit-3'].khoa);
  }
  if (theoTen['mac-dinh'].filtersHash !== '10825ba9b057c6bd95bbc5cec97e6aa1') {
    throw new Error('vector filters_hash {"sort":"relevance"} lệch spec: ' + theoTen['mac-dinh'].filtersHash);
  }
  const out = dong.map((d) => JSON.stringify(d)).join('\n') + '\n';
  if (GHI) {
    fs.writeFileSync(TESTDATA, out);
    console.error(`đã ghi ${dong.length} ca vào ${path.relative(REPO_GO, TESTDATA)}`);
  } else {
    process.stdout.write(out);
  }
}

main().catch((e) => {
  console.error(e.message);
  process.exit(1);
});
