#!/usr/bin/env node
// scripts/probe/p-search-es-body.mjs
//
// SP1 lát 1d.1, Task 6 (spec §13.2 "Golden VCR và app Nest offline", S34):
// với một path của route search, NestJS gửi Elasticsearch ĐÚNG body nào, và
// đọc những key cache nào? scripts/capture-golden.sh gọi probe này cho mỗi mục
// `es: vcr` (bước 1 của §13.2): POST body đó lên ES dev để lấy response, và
// kiểm EXISTS các key cache của Nest trước khi chụp.
//
// Oracle OFFLINE, đúng chuỗi xử lý của Nest (KS1d Sr, Hd §4.2: bản trước của
// probe này khớp 48/48 request HTTP thật):
//   - query: parseurl cắt tại '#', rồi node:querystring.parse (Express 5 đặt
//     'query parser' = 'simple'); route so không phân biệt hoa thường và nhận
//     một '/' cuối, như router Express;
//   - ValidationPipe({whitelist, forbidNonWhitelisted, transform}) như
//     backend/src/main.ts, với DTO của dist: SearchSuggestDto (suggest),
//     SearchQueryDto (search);
//   - SearchSuggestService / SearchService THẬT của dist, gọi
//     @elastic/elasticsearch Client THẬT cấu hình như
//     infrastructure/elasticsearch-client.provider.ts (requestTimeout 3000,
//     maxRetries 2, compression: true) nhưng trỏ vào một HTTP server GIẢ trên
//     127.0.0.1: probe chụp request THẬT trên dây (method, url, body sau
//     gunzip) và trả 0 hit;
//   - Redis giả (Map rỗng) ghi lại key mà Nest GET: key cache kết quả và key
//     queries của suggest, key cache của /search (hashKey của dist); key
//     popular v1 không phải cache nên không nằm trong cacheKeys;
//   - /search: breaker cho qua, fallback giả, SearchLogService giả (Prisma
//     giả, không INSERT).
// Không nối ES, Redis hay DB thật nào.
//
// Output: mỗi path một dòng JSON trên stdout, theo thứ tự tham số:
//   {"path", "route", "status": 200, "method", "url", "index", "body", "bodyRaw", "cacheKeys"}
//     bodyRaw là đúng chuỗi Nest gửi (sau gunzip); body là JSON.parse(bodyRaw).
//   {"path", "route", "status": 400, "msg": [...]}
//     ValidationPipe từ chối: Nest không gọi ES.
// Path không thuộc route search, hay Nest gọi ES khác đúng một lần ⇒ exit 2.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-search-es-body.mjs '/api/v1/search/suggest?q=bronze' [<path>…]
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import http from 'node:http';
import path from 'node:path';
import qs from 'node:querystring';
import zlib from 'node:zlib';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { ValidationPipe, Logger } = req('@nestjs/common');
const { Client } = req('@elastic/elasticsearch');
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const { SearchSuggestDto } = dist('modules/search/dto/search-suggest.dto.js');
const { SearchQueryDto } = dist('modules/search/dto/search-query.dto.js');
const { SearchSuggestService } = dist('modules/search/services/search-suggest.service.js');
const { SearchService } = dist('modules/search/services/search.service.js');
const { SearchPopularService } = dist('modules/search/services/search-popular.service.js');
const { SearchCacheService } = dist('modules/search/services/search-cache.service.js');
const { SearchLogService } = dist('modules/search/services/search-log.service.js');

Logger.overrideLogger(false);

// Đúng tuỳ chọn của app.useGlobalPipes trong backend/src/main.ts.
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });

// Key cache popular v1: dữ liệu vào dùng chung (S33), không phải cache của
// route — capture đọc nó riêng, trước và sau khi chụp.
const KHOA_V1 = 'search:popular:v1:top20';

// ---------------------------------------------------------------------------
// ES giả: chụp request thật trên dây, trả 0 hit.

const luotES = [];
const esGia = http.createServer((rq, rs) => {
  const manh = [];
  rq.on('data', (c) => manh.push(c));
  rq.on('end', () => {
    let buf = Buffer.concat(manh);
    if (rq.headers['content-encoding'] === 'gzip') buf = zlib.gunzipSync(buf);
    luotES.push({ method: rq.method, url: rq.url, body: buf.toString('utf8') });
    rs.writeHead(200, { 'content-type': 'application/json', 'x-elastic-product': 'Elasticsearch' });
    rs.end(
      JSON.stringify({
        took: 0,
        timed_out: false,
        hits: { total: { value: 0, relation: 'eq' }, max_score: null, hits: [] },
        aggregations: {},
        suggest: {},
      }),
    );
  });
});

// Redis giả: Map rỗng, ghi lại key được GET.
function redisGia(daGet) {
  const kho = new Map();
  const client = {
    async get(k) {
      daGet.push(k);
      return kho.has(k) ? kho.get(k) : null;
    },
    async set(k, v, ...a) {
      if (a.includes('NX') && kho.has(k)) return null;
      kho.set(k, String(v));
      return 'OK';
    },
    async eval(_script, _n, k, tok) {
      if (kho.get(k) === tok) {
        kho.delete(k);
        return 1;
      }
      return 0;
    },
  };
  return { getClient: () => client };
}

const khongLam = { inc() {}, set() {}, observe() {}, startTimer: () => () => {} };
const metrics = {
  latencySeconds: khongLam,
  cacheHit: khongLam,
  requestsTotal: khongLam,
  resultsZero: khongLam,
  esErrors: khongLam,
  popularRefreshErrors: khongLam,
};

// "/api/v1/search/suggest/" và "/API/v1/Search/Suggest" cùng một route (router
// Express không phân biệt hoa thường, nhận một '/' cuối).
function route(pathname) {
  const p = (pathname.length > 1 && pathname.endsWith('/') ? pathname.slice(0, -1) : pathname).toLowerCase();
  if (p === '/api/v1/search/suggest') return 'suggest';
  if (p === '/api/v1/search') return 'search';
  return null;
}

async function chay(duong, es) {
  const hoi = duong.indexOf('?');
  const pathname = hoi >= 0 ? duong.slice(0, hoi) : duong;
  const tuyen = route(pathname);
  if (!tuyen) throw new Error(`${duong}: không phải route search (suggest hay /search)`);
  const thang = duong.indexOf('#');
  const truyVan = hoi >= 0 ? duong.slice(hoi + 1, thang > hoi ? thang : undefined) : '';

  let dto;
  try {
    dto = await pipe.transform(qs.parse(truyVan), {
      type: 'query',
      metatype: tuyen === 'suggest' ? SearchSuggestDto : SearchQueryDto,
      data: undefined,
    });
  } catch (e) {
    const r = e.getResponse();
    return { path: duong, route: tuyen, status: 400, msg: Array.isArray(r.message) ? r.message : [r.message] };
  }

  luotES.length = 0;
  const daGet = [];
  const redis = redisGia(daGet);
  const cache = new SearchCacheService(redis);
  if (tuyen === 'suggest') {
    const popular = new SearchPopularService(redis, {}, metrics);
    await new SearchSuggestService(es, redis, cache, popular).suggest(dto.q);
  } else {
    const fallback = {
      search: async () => {
        throw new Error('probe: ES giả trả lỗi — fallback không được gọi');
      },
    };
    const breaker = { wrap: (fn) => fn };
    const log = new SearchLogService({ searchLog: { create: () => Promise.resolve({}) } });
    await new SearchService(es, fallback, breaker, cache, metrics, log).search(dto, {});
  }
  if (luotES.length !== 1) throw new Error(`${duong}: Nest gọi ES ${luotES.length} lần, muốn đúng 1`);
  const [l] = luotES;
  const m = /^\/([^/?]+)\/_search$/.exec(l.url);
  if (l.method !== 'POST' || !m) throw new Error(`${duong}: Nest gọi ${l.method} ${l.url}, muốn POST /<index>/_search không query`);
  return {
    path: duong,
    route: tuyen,
    status: 200,
    method: l.method,
    url: l.url,
    index: m[1],
    body: JSON.parse(l.body),
    bodyRaw: l.body,
    cacheKeys: daGet.filter((k) => k !== KHOA_V1),
  };
}

async function main() {
  const duong = process.argv.slice(2);
  if (duong.length === 0) {
    console.error('dùng: node scripts/probe/p-search-es-body.mjs <path> [<path>…]');
    process.exit(2);
  }
  await new Promise((r) => esGia.listen(0, '127.0.0.1', r));
  // Như elasticsearch-client.provider.ts (dev: ELASTICSEARCH_REQUEST_TIMEOUT_MS
  // 3000, ELASTICSEARCH_MAX_RETRIES 2).
  const es = new Client({
    node: `http://127.0.0.1:${esGia.address().port}`,
    requestTimeout: 3000,
    maxRetries: 2,
    compression: true,
  });
  try {
    for (const d of duong) process.stdout.write(JSON.stringify(await chay(d, es)) + '\n');
  } finally {
    await es.close();
    esGia.close();
  }
}

main().catch((e) => {
  console.error('LỖI:', e.message);
  process.exit(2);
});
