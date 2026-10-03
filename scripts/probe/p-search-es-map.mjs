#!/usr/bin/env node
// scripts/probe/p-search-es-map.mjs
//
// SP1 lát 1d.2, Task 2 (spec §13.B "Map response ES"; KS1d Sr §4, C2, C10,
// C14): với một response ES, SearchService THẬT của Nest (dist) trả `data`
// nào? internal/search (mapKetQuaES) đọc corpus mà script này ghi, không chép
// tay giá trị kỳ vọng.
//
// Chuỗi xử lý, như harness.cjs của KS1d (48/48 khớp HTTP thật):
//   - query: node:querystring.parse rồi ValidationPipe({whitelist,
//     forbidNonWhitelisted, transform}) với SearchQueryDto của dist;
//   - SearchService THẬT, gọi @elastic/elasticsearch Client THẬT cấu hình như
//     infrastructure/elasticsearch-client.provider.ts, trỏ vào một HTTP server
//     của probe trên 127.0.0.1;
//   - Redis giả (Map rỗng) cho SearchCacheService thật; SearchLogService thật
//     trên Prisma giả (không INSERT); breaker cho qua nhưng ghi lại lỗi mà
//     searchViaElasticsearch ném (lỗi đó là failure ⇒ FTS ở Nest); fallback
//     giả không bao giờ được dùng làm kỳ vọng.
// Không gọi NestJS sống, không nối Redis hay DB thật.
//
// Hai chế độ:
//   --chup <file path>   (CẦN ES :9200, chỉ đọc) server của probe CHUYỂN
//       TIẾP `POST /<index>/_search` (không gì khác) sang ES dev, hai lần: hai
//       response (took đặt 0) phải trùng nhau, không thì exit 1 (index đang
//       đổi). Mỗi dòng của file path là một path /api/v1/search?…; chuỗi
//       `@cursor-truoc` trong path được thay bằng nextCursor của dòng ngay
//       trước (nối trang bằng cursor thật). Sau các path, probe thêm các ca
//       "tong-hop": response ES dựng tay (field vắng/null, highlight, total,
//       facet, didYouMean, nextCursor, các dạng làm Nest ném lỗi).
//   --chup <file path> --es-tu-ks <corpus.jsonl của KS1d>   (offline) như
//       trên, nhưng response ES lấy từ corpus KS1d
//       (.superpowers/sdd/ks1d/bang-chung/search/corpus.jsonl: esRaw mà
//       harness.cjs chụp ngày 2026-09-29 bằng cách chuyển tiếp thẳng body
//       sang ES dev, chỉ đọc, index products_v1_202609290942) theo body: body
//       Nest dựng lúc này phải trùng TỪNG BYTE esBody của một dòng KS1d,
//       không thì exit 1. Dùng khi ES dev tắt; khi ES dev bật với cùng index,
//       hai cách ra cùng byte.
//   --phat-lai <file jsonl>   (offline) server của probe trả lại đúng esRaw
//       đã ghi của từng dòng; in lại corpus. Output phải trùng từng byte file
//       vào: kỳ vọng tái lập được mà không cần ES.
//
// Output (stdout), mỗi ca một dòng JSON:
//   {"ten","nguon":"es-dev"|"tong-hop","path","esRaw","data","soItem"}
//     data = JSON.stringify(kết quả của search()) — đúng `data` của envelope;
//     soItem = items.length;
//   {"ten","nguon","path","esRaw","loi"}
//     searchViaElasticsearch ném (TypeError, DeserializationError…): Nest
//     tính failure cho breaker rồi chạy FTS; Go phải trả lỗi.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-search-es-map.mjs --chup internal/search/testdata/map-es-search.path.txt \
//     > internal/search/testdata/map-es-search.jsonl
//   node scripts/probe/p-search-es-map.mjs --phat-lai internal/search/testdata/map-es-search.jsonl | cmp - \
//     internal/search/testdata/map-es-search.jsonl
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// ES_DEV (mặc định http://localhost:9200).
'use strict';

import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import qs from 'node:querystring';
import zlib from 'node:zlib';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const ES_DEV = new URL(process.env.ES_DEV ?? 'http://localhost:9200');

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { ValidationPipe, Logger } = req('@nestjs/common');
const { Client } = req('@elastic/elasticsearch');
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const { SearchQueryDto } = dist('modules/search/dto/search-query.dto.js');
const { SearchService } = dist('modules/search/services/search.service.js');
const { SearchCacheService } = dist('modules/search/services/search-cache.service.js');
const { SearchLogService } = dist('modules/search/services/search-log.service.js');

Logger.overrideLogger(false);
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });

// ---------------------------------------------------------------------------
// Server ES của probe: chế độ chụp thì chuyển tiếp sang ES dev (chỉ _search),
// chế độ phát lại thì trả esRaw đặt sẵn.

let traLoi = null; // (method, url, body) => Promise<{status, body}>
const esGia = http.createServer((rq, rs) => {
  const manh = [];
  rq.on('data', (c) => manh.push(c));
  rq.on('end', async () => {
    let buf = Buffer.concat(manh);
    if (rq.headers['content-encoding'] === 'gzip') buf = zlib.gunzipSync(buf);
    try {
      const r = await traLoi(rq.method, rq.url, buf.toString('utf8'));
      rs.writeHead(r.status, { 'content-type': 'application/json', 'x-elastic-product': 'Elasticsearch' });
      rs.end(r.body);
    } catch (e) {
      rs.writeHead(599, { 'content-type': 'text/plain' });
      rs.end(String(e));
    }
  });
});

// took đặt 0: response tất định giữa hai lần chụp và giữa các lần chạy.
const boTook = (s) => s.replace(/^\{"took":\d+,/, '{"took":0,');

function postESDev(url, body) {
  if (!/^\/[^/?]+\/_search$/.test(url)) throw new Error(`probe chỉ chuyển tiếp POST /<index>/_search, gặp ${url}`);
  return new Promise((resolve, reject) => {
    const r = http.request(
      {
        host: ES_DEV.hostname,
        port: ES_DEV.port,
        path: url,
        method: 'POST',
        headers: { 'content-type': 'application/json', 'content-length': Buffer.byteLength(body) },
      },
      (res) => {
        let d = '';
        res.setEncoding('utf8');
        res.on('data', (c) => (d += c));
        res.on('end', () => resolve({ status: res.statusCode, body: boTook(d) }));
      },
    );
    r.on('error', reject);
    r.end(body);
  });
}

// ---------------------------------------------------------------------------
// Một lượt SearchService thật.

function redisGia() {
  const kho = new Map();
  const client = {
    async get(k) {
      return kho.has(k) ? kho.get(k) : null;
    },
    async set(k, v, ...a) {
      if (a.includes('NX') && kho.has(k)) return null;
      kho.set(k, String(v));
      return 'OK';
    },
    async eval(_s, _n, k, tok) {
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
const metrics = { latencySeconds: khongLam, cacheHit: khongLam, requestsTotal: khongLam, resultsZero: khongLam, esErrors: khongLam };

async function chay(es, duong) {
  const hoi = duong.indexOf('?');
  const dto = await pipe.transform(qs.parse(hoi >= 0 ? duong.slice(hoi + 1) : ''), {
    type: 'query',
    metatype: SearchQueryDto,
    data: undefined,
  });
  const cap = {};
  const breaker = {
    wrap: (fn) => async (...a) => {
      try {
        return await fn(...a);
      } catch (e) {
        cap.loi = `${e.name}: ${e.message}`;
        throw e;
      }
    },
  };
  const fallback = {
    search: async () => ({ items: [], totalEstimate: 0, nextCursor: null, facets: null, didYouMean: null, degraded: true }),
  };
  const log = new SearchLogService({ searchLog: { create: () => Promise.resolve({}) } });
  const svc = new SearchService(es, fallback, breaker, new SearchCacheService(redisGia()), metrics, log);
  const kq = await svc.search(dto, {});
  if (cap.loi) return { loi: cap.loi };
  return { data: JSON.stringify(kq), soItem: kq.items.length };
}

// ---------------------------------------------------------------------------
// Ca "tong-hop": response ES dựng tay. Mỗi ca: [tên, path, response (object
// hay văn bản JSON)]. Response viết theo đúng dạng ES 8 trả cho body của Nest.

const ID = (n) => `5b1b0000-0000-7000-8000-${String(n).padStart(12, '0')}`;
const nguon = (n, them = {}) => ({
  productId: ID(n), shopId: ID(104), categoryId: ID(403), categoryPath: [ID(401), ID(403)], name: `Seed ${n}`,
  description: 'mo ta', minPrice: 100000, maxPrice: 200000, avgRating: 0, reviewCount: 0, soldCount: 0,
  status: 'ACTIVE', isFlashSale: false, isDeleted: false, thumbnailUrl: '', slug: `seed-${n}`,
  createdAt: '2026-06-08T15:43:44.541Z', updatedAt: '2026-06-08T15:43:44.541Z', ...them,
});
const hit = (n, them = {}) => ({
  _index: 'products_v1_202609290942', _id: ID(n), _score: 0.0, _source: nguon(n), sort: [0.0, ID(n)], ...them,
});
const aggsDu = {
  categories: { doc_count_error_upper_bound: 0, sum_other_doc_count: 0, buckets: [{ key: ID(403), doc_count: 2 }] },
  price_ranges: {
    buckets: [
      { key: '*-1000000.0', to: 1000000.0, doc_count: 2 },
      { key: '1000000.0-5000000.0', from: 1000000.0, to: 5000000.0, doc_count: 0 },
      { key: '5000000.0-2.0E7', from: 5000000.0, to: 20000000.0, doc_count: 0 },
      { key: '2.0E7-*', from: 20000000.0, doc_count: 0 },
    ],
  },
  ratings: {
    buckets: [
      { key: '1.0-3.0', from: 1.0, to: 3.0, doc_count: 0 },
      { key: '3.0-4.0', from: 3.0, to: 4.0, doc_count: 0 },
      { key: '4.0-*', from: 4.0, doc_count: 0 },
    ],
  },
};
const res = (hits, them = {}) => ({
  took: 0, timed_out: false, _shards: { total: 1, successful: 1, skipped: 0, failed: 0 },
  hits: { total: { value: hits.length, relation: 'eq' }, max_score: null, hits },
  aggregations: aggsDu,
  suggest: { did_you_mean: [{ text: 'seed', offset: 0, length: 4, options: [] }] },
  ...them,
});
const voiHits = (r, sua) => ({ ...r, hits: { ...r.hits, ...sua } });
const goiY = (...entry) => ({ did_you_mean: entry });
const muc = (text, options) => ({ text, offset: 0, length: text.length, options });
const tuyChon = (text) => ({ text, score: 0.75, freq: 3 });
const C = (...ma) => String.fromCodePoint(...ma);
const E = (hex) => C(92) + 'u' + hex;

const TONG_HOP = [
  // item: field vắng / null, ?? của slug, thumbnailUrl, soldCount
  ['source-vang-field', '/api/v1/search?q=seed', res([
    hit(1, { _source: { productId: ID(1), name: 'Seed 1' } }),
    hit(2, { _source: { name: 'Khong id' } }),
    hit(3, { _source: nguon(3, { slug: null, thumbnailUrl: null, soldCount: null, minPrice: null, name: null, shopId: null }) }),
  ])],
  ['source-slug-rong-giu', '/api/v1/search?q=seed', res([hit(1, { _source: nguon(1, { slug: '', thumbnailUrl: 0, soldCount: 0 }) })])],
  ['source-khong-phai-object', '/api/v1/search?q=seed', res([hit(1, { _source: 5 }), hit(2, { _source: 'x' }), hit(3, { _source: [1] })])],
  ['source-so-theo-js', '/api/v1/search?q=seed', `{"took":0,"hits":{"total":{"value":2},"hits":[` +
    `{"_source":{"productId":"p1","minPrice":1e21,"maxPrice":120000.50,"avgRating":0.0,"reviewCount":-0.0,` +
    `"soldCount":1.0E7,"isFlashSale":true,"name":"a${E('003c')}b${E('003e')}&c${C(0x2028)}","shopId":"s","shopId":"s2"}}]}}`],
  ['source-object-long', '/api/v1/search?q=seed', res([hit(1, { _source: nguon(1, { name: { b: 1, 2: 'x', 1: 'y' }, skuAttributes: [{ key: 'k' }] }) })])],
  // highlight
  ['highlight-cac-dang', '/api/v1/search?q=seed', res([
    hit(1, { highlight: { name: ['<mark>Seed</mark> 1', 'thua'] } }),
    hit(2, { highlight: { name: [] } }),
    hit(3, { highlight: { name: null } }),
    hit(4, { highlight: null }),
    hit(5, { highlight: { description: ['<mark>x</mark>'] } }),
    hit(6, { highlight: { name: [null] } }),
    hit(7, { highlight: { name: { 0: 'obj0' } } }),
    hit(8, { highlight: { name: 5 } }),
  ])],
  // name là chuỗi (ES không trả dạng này): `name[0]` là đơn vị UTF-16 đầu
  ['highlight-chuoi', '/api/v1/search?q=seed', res([
    hit(1, { highlight: { name: 'abc' } }),
    hit(2, { highlight: { name: '' } }),
    hit(3, { highlight: { name: C(0x1f600) + 'x' } }),
    hit(4, { highlight: { name: '\nx' } }),
    hit(5, { highlight: { name: C(0x1f) + 'x' } }),
    hit(6, { highlight: { name: '"q' } }),
    hit(7, { highlight: { name: C(0xe9) + 'x' } }),
    hit(8, { highlight: { name: C(0x2028) + 'x' } }),
  ])],
  // totalEstimate
  ['total-so', '/api/v1/search?q=seed', voiHits(res([hit(1)]), { total: 7 })],
  ['total-vang', '/api/v1/search?q=seed', voiHits(res([hit(1)]), { total: undefined })],
  ['total-khong-value', '/api/v1/search?q=seed', voiHits(res([hit(1)]), { total: { relation: 'eq' } })],
  ['total-gte-1000', '/api/v1/search?q=seed', voiHits(res([hit(1)]), { total: { value: 1000, relation: 'gte' } })],
  ['total-mang', '/api/v1/search?q=seed', voiHits(res([hit(1)]), { total: [] })],
  ['total-chuoi', '/api/v1/search?q=seed', voiHits(res([hit(1)]), { total: '5' })],
  ['total-null', '/api/v1/search?q=seed', voiHits(res([hit(1)]), { total: null })],
  // hits.hits
  ['hits-hits-vang', '/api/v1/search?q=seed', voiHits(res([]), { hits: undefined })],
  ['hits-hits-null', '/api/v1/search?q=seed', voiHits(res([]), { hits: null })],
  ['hits-la-so', '/api/v1/search?q=seed', { took: 0, hits: 5 }],
  // facets
  ['aggs-vang', '/api/v1/search?q=seed', res([hit(1)], { aggregations: undefined })],
  ['aggs-null', '/api/v1/search?q=seed', res([hit(1)], { aggregations: null })],
  ['aggs-buckets-vang-null', '/api/v1/search?q=seed', res([hit(1)], {
    aggregations: { categories: {}, price_ranges: { buckets: null }, ratings: null },
  })],
  ['aggs-bucket-thieu-key', '/api/v1/search?q=seed', res([hit(1)], {
    aggregations: {
      categories: { buckets: [{ doc_count: 3 }, { key: ID(9) }, 5] },
      price_ranges: { buckets: [{ doc_count: 1 }, { from: null, to: null, doc_count: 0 }] },
      ratings: { buckets: [{ to: 3.0, doc_count: 1 }, { from: null, doc_count: 2 }, { from: 4.5 }] },
    },
  })],
  ['aggs-so-es', '/api/v1/search?q=seed', `{"took":0,"hits":{"total":{"value":0,"relation":"eq"},"hits":[]},` +
    `"aggregations":{"categories":{"buckets":[]},"price_ranges":{"buckets":[{"key":"*-1000000.0","to":1000000.0,` +
    `"doc_count":0},{"key":"2.0E7-*","from":2.0E7,"doc_count":0},{"from":1.5E-7,"to":1E21,"doc_count":1.0}]},` +
    `"ratings":{"buckets":[{"from":1.0,"to":3.0,"doc_count":0}]}}}`],
  // didYouMean (NB-011): chỉ khi items < 3; so với q.toLowerCase()
  ['dym-bo-qua-options-rong', '/api/v1/search?q=seed%201c', res([hit(1)], {
    suggest: goiY(muc('seed', []), muc('1c', [tuyChon('1b'), tuyChon('1d')])),
  })],
  ['dym-bang-lc-xet-tiep', '/api/v1/search?q=Seed', res([hit(1)], {
    suggest: goiY(muc('seed', [tuyChon('seed')]), muc('x', [tuyChon('steel')])),
  })],
  ['dym-chi-bang-lc', '/api/v1/search?q=SEED', res([], { suggest: goiY(muc('seed', [tuyChon('seed')])) })],
  ['dym-sigma-lc', '/api/v1/search?q=%CE%A3%CE%91%CE%A3', res([], {
    suggest: goiY(muc('σας', [tuyChon('σας')]), muc('σας', [tuyChon('σασ')])),
  })],
  ['dym-3-item-bo-qua', '/api/v1/search?q=seed', res([hit(1), hit(2), hit(3)], {
    suggest: goiY(muc('seed', [tuyChon('steel')])),
  })],
  ['dym-2-item', '/api/v1/search?q=seed', res([hit(1), hit(2)], { suggest: goiY(muc('seed', [tuyChon('steel')])) })],
  ['dym-text-vang', '/api/v1/search?q=seed', res([], { suggest: goiY(muc('seed', [{ score: 1 }])) })],
  ['dym-text-so', '/api/v1/search?q=seed', res([], { suggest: goiY(muc('seed', [{ text: 5 }])) })],
  ['dym-text-null', '/api/v1/search?q=seed', res([], { suggest: goiY(muc('seed', [{ text: null }])) })],
  ['dym-false', '/api/v1/search?q=seed', res([], { suggest: { did_you_mean: false } })],
  ['dym-chuoi-rong', '/api/v1/search?q=seed', res([], { suggest: { did_you_mean: '' } })],
  ['dym-suggest-vang', '/api/v1/search?q=seed', res([], { suggest: undefined })],
  ['dym-options-object', '/api/v1/search?q=seed', res([], {
    suggest: goiY({ text: 'a', options: { length: 3 } }, muc('b', [tuyChon('bee')])),
  })],
  ['dym-options-chuoi', '/api/v1/search?q=seed', res([], { suggest: goiY({ text: 'a', options: 'abc' }) })],
  ['dym-options-length-am', '/api/v1/search?q=seed', `{"took":0,"hits":{"total":{"value":0},"hits":[]},` +
    `"suggest":{"did_you_mean":[{"text":"a","options":{"length":-1e400,"0":{"text":"x"}}},` +
    `{"text":"b","options":[{"text":"bee"}]}]}}`],
  // nextCursor: hits.length === limit và lastHit.sort truthy
  ['cursor-trang-du', '/api/v1/search?q=seed&limit=2', res([hit(1), hit(2, { sort: [3.68, 62, ID(2)] })])],
  ['cursor-thieu-sort', '/api/v1/search?q=seed&limit=2', res([hit(1), hit(2, { sort: undefined })])],
  ['cursor-sort-rong', '/api/v1/search?q=seed&limit=2', res([hit(1), hit(2, { sort: [] })])],
  ['cursor-sort-0', '/api/v1/search?q=seed&limit=2', res([hit(1), hit(2, { sort: 0 })])],
  ['cursor-sort-chuoi', '/api/v1/search?q=seed&limit=2', res([hit(1), hit(2, { sort: 'x' })])],
  ['cursor-sort-long', '/api/v1/search?q=seed&limit=1', `{"took":0,"hits":{"total":{"value":1},"hits":[{"_source":` +
    `{"productId":"p"},"sort":[1.0E7,9223372036854775807,-0.0,"${E('d800')}<>"]}]}}`],
  ['cursor-sort-qua-nho', '/api/v1/search?q=seed&limit=1',
    '{"took":0,"hits":{"total":{"value":1},"hits":[{"_source":{"productId":"p"},"sort":1e-400}]}}'],
  ['cursor-sort-qua-lon', '/api/v1/search?q=seed&limit=1',
    '{"took":0,"hits":{"total":{"value":1},"hits":[{"_source":{"productId":"p"},"sort":-1e400}]}}'],
  ['cursor-nhieu-hon-limit', '/api/v1/search?q=seed&limit=2', res([hit(1), hit(2), hit(3)])],
  ['cursor-it-hon-limit', '/api/v1/search?q=seed&limit=3', res([hit(1), hit(2)])],
  // Nest ném trong searchViaElasticsearch ⇒ failure ⇒ FTS
  ['loi-hit-null', '/api/v1/search?q=seed', res([hit(1), null])],
  ['loi-source-null', '/api/v1/search?q=seed', res([hit(1, { _source: null })])],
  ['loi-source-vang', '/api/v1/search?q=seed', res([hit(1, { _source: undefined })])],
  ['loi-hit-la-so', '/api/v1/search?q=seed', res([5])],
  ['loi-khong-phai-json', '/api/v1/search?q=seed', '{"took":0,'],
  ['loi-goc-mang', '/api/v1/search?q=seed', '[]'],
  ['loi-goc-null', '/api/v1/search?q=seed', 'null'],
  ['loi-hits-null', '/api/v1/search?q=seed', { took: 0, hits: null }],
  ['loi-hits-vang', '/api/v1/search?q=seed', { took: 0 }],
  ['loi-hits-hits-object', '/api/v1/search?q=seed', voiHits(res([]), { hits: { a: 1 } })],
  ['loi-buckets-object', '/api/v1/search?q=seed', res([hit(1)], { aggregations: { categories: { buckets: { a: 1 } } } })],
  ['loi-bucket-null', '/api/v1/search?q=seed', res([hit(1)], { aggregations: { ratings: { buckets: [null] } } })],
  ['loi-dym-object', '/api/v1/search?q=seed', res([], { suggest: { did_you_mean: { a: 1 } } })],
  ['loi-dym-options-null', '/api/v1/search?q=seed', res([], { suggest: goiY({ text: 'a', options: null }) })],
  ['loi-dym-entry-null', '/api/v1/search?q=seed', res([], { suggest: goiY(null) })],
  ['loi-dym-option-null', '/api/v1/search?q=seed', res([], { suggest: goiY(muc('a', [null])) })],
];

// ---------------------------------------------------------------------------

async function main() {
  const [cheDo, file, coKS, fileKS] = process.argv.slice(2);
  if (!['--chup', '--phat-lai'].includes(cheDo) || !file || (coKS && (coKS !== '--es-tu-ks' || !fileKS))) {
    console.error('dùng: p-search-es-map.mjs --chup <file path> [--es-tu-ks <corpus KS1d>] | --phat-lai <file jsonl>');
    process.exit(2);
  }
  // Response ES theo body, từ corpus KS1d (chỉ khi --es-tu-ks).
  const theoBodyKS = new Map();
  if (fileKS) {
    for (const dong of fs.readFileSync(fileKS, 'utf8').split('\n').filter(Boolean)) {
      const d = JSON.parse(dong);
      if (d.esBody && d.esRaw) theoBodyKS.set(d.esBody, d.esRaw);
    }
  }
  await new Promise((r) => esGia.listen(0, '127.0.0.1', r));
  const es = new Client({
    node: `http://127.0.0.1:${esGia.address().port}`,
    requestTimeout: 3000,
    maxRetries: 2,
    compression: true,
  });
  const ghi = (o) => process.stdout.write(JSON.stringify(o) + '\n');
  let esRaw = '';
  const phatLai = async (_m, url) => {
    if (!/^\/[^/?]+\/_search$/.test(url)) throw new Error(`Nest gọi ${url}`);
    return { status: 200, body: esRaw };
  };
  try {
    if (cheDo === '--chup') {
      const dsDuong = fs.readFileSync(file, 'utf8').split('\n').filter(Boolean);
      let truoc = null;
      for (let i = 0; i < dsDuong.length; i++) {
        let duong = dsDuong[i];
        if (duong.includes('@cursor-truoc')) {
          if (!truoc) throw new Error(`dòng ${i + 1}: dòng trước không có nextCursor`);
          duong = duong.replace('@cursor-truoc', encodeURIComponent(truoc));
        }
        traLoi = async (m, url, body) => {
          if (m !== 'POST') throw new Error(`Nest gọi ${m} ${url}`);
          if (fileKS) {
            if (!/^\/[^/?]+\/_search$/.test(url) || !theoBodyKS.has(body)) {
              throw new Error(`${duong}: body Nest dựng không trùng esBody nào của corpus KS1d`);
            }
            esRaw = boTook(theoBodyKS.get(body));
            return { status: 200, body: esRaw };
          }
          const a = await postESDev(url, body);
          const b = await postESDev(url, body);
          if (a.status !== 200 || a.body !== b.body) {
            throw new Error(`${duong}: ES dev trả ${a.status}, hay hai lần chụp khác nhau (index đang đổi?)`);
          }
          esRaw = a.body;
          return a;
        };
        const kq = await chay(es, duong);
        if (kq.loi) throw new Error(`${duong}: Nest ném khi map response ES dev: ${kq.loi}`);
        ghi({ ten: `es-dev-${String(i + 1).padStart(2, '0')}`, nguon: 'es-dev', path: duong, esRaw, ...kq });
        truoc = JSON.parse(kq.data).nextCursor;
      }
      traLoi = phatLai;
      for (const [ten, duong, r] of TONG_HOP) {
        esRaw = typeof r === 'string' ? r : JSON.stringify(r);
        ghi({ ten, nguon: 'tong-hop', path: duong, esRaw, ...(await chay(es, duong)) });
      }
    } else {
      traLoi = phatLai;
      for (const dong of fs.readFileSync(file, 'utf8').split('\n').filter(Boolean)) {
        const d = JSON.parse(dong);
        esRaw = d.esRaw;
        ghi({ ten: d.ten, nguon: d.nguon, path: d.path, esRaw, ...(await chay(es, d.path)) });
      }
    }
  } finally {
    await es.close();
    esGia.close();
  }
}

main().catch((e) => {
  console.error('LỖI:', e.message);
  process.exit(1);
});
