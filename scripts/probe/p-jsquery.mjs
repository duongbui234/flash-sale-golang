#!/usr/bin/env node
// scripts/probe/p-jsquery.mjs
//
// SP1 lát 1c.1, Task 3 (spec §12.4; KS1c mảng "Decode query, ép kiểu và
// thông điệp validation"): với một query string thô, code THẬT của NestJS
// cho ra gì? internal/platform/jsquery phải ra y hệt; test của nó đọc corpus
// probe này ghi, không chép tay giá trị kỳ vọng.
//
// Oracle chạy OFFLINE đúng chuỗi xử lý của Nest, không gọi mạng, không nối DB:
//   - parseurl của Express cắt query tại '#' đầu tiên (KS1c §1 điểm 4);
//   - node:querystring.parse: Express 5.2.1 đặt 'query parser' = 'simple'
//     (express/lib/application.js:97, lib/utils.js:172), main.ts không đổi;
//   - ValidationPipe({whitelist, forbidNonWhitelisted, transform}) của
//     @nestjs/common, đúng tuỳ chọn ở backend/src/main.ts;
//   - DTO đã build trong backend/dist: ReviewFilterDto (route reviews),
//     ListProductsDto (route /products), SearchSuggestDto (route
//     /search/suggest, lát 1d.1: `q` bắt buộc, Matches/MaxLength/MinLength) và
//     SearchQueryDto (route /search, lát 1d.2: mười field, mặc định sort và
//     limit của lớp);
//   - ParseUUIDPipe({version: undefined}) của productId
//     (review.controller.ts, listByProduct);
//   - envelope lấy message[0] (common/filters/http-exception.filter.ts).
// KS1c đã đối chiếu oracle này với Nest thật: 150/150 mẫu khớp.
//
// Chín loại vector (trường `loai`):
//   parse    — qs.parse: [{key, vals}] theo Object.keys (vals dài hơn 1 khi key lặp);
//   reviews  — ReviewFilterDto: status + msg0 (400) hoặc dto (200);
//   products — ListProductsDto: như trên;
//   suggest  — SearchSuggestDto: như trên (lát 1d.1; spec §13.A ma trận DTO,
//              khoảng trắng JS, chữ Unicode 16/17, độ dài theo code point);
//   search   — SearchQueryDto: như trên (lát 1d.2; spec §13.B bảng DTO và "Ca
//              đáng chú ý", 70 ca vmatrix của KS1d Sr §2); dto có cả mặc định
//              của lớp sort = relevance, limit = 24;
//   so       — Number(chuỗi), tức @Type(() => Number), so theo bit;
//   path     — ParseUUIDPipe trên productId ĐÃ decode;
//   check    — từng hàm kiểm của class-validator (ten) trên một giá trị (vao)
//              đã ép kiểu: dat = hàm trả true. Khoá từng Check riêng lẻ, kể
//              cả nhánh mà các DTO không chạm tới (IsInt gặp Infinity,
//              MaxLength(64) gặp 'a' + 70 × U+FE0F);
//   dodai    — độ dài mà validator.isLength đo trên chuỗi vao (dodai = k duy
//              nhất mà length(vao, k, k) của class-validator trả true).
// Số ghi theo bit: "n:<16 hex big-endian>", NaN ghi "n:NaN". Chuỗi ghi
// "s:<chuỗi>", boolean ghi "b:true" / "b:false", mảng ghi "a:". dto chỉ có
// field khác undefined, kể cả giá trị mặc định của lớp (sort, limit).
//
// Tất định: bộ sinh ngẫu nhiên LCG có hạt cố định; file không ghi phiên bản
// Node hay đường dẫn máy, nên sha256 chỉ đổi khi code Nest (DTO,
// class-validator, class-transformer) hoặc chính probe đổi. Vector của lát
// 1d.1 (suggest, dodai, bốn hàm kiểm mới) đứng SAU mọi vector cũ và dùng LCG
// riêng, nên phần đầu của file giữ nguyên từng byte. Vector search của lát
// 1d.2 cũng vậy: đứng sau mọi vector của 1d.1, LCG riêng.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-jsquery.mjs          # chỉ in thống kê
//   node scripts/probe/p-jsquery.mjs --ghi    # in + ghi testdata/corpus.jsonl
//   node scripts/probe/p-jsquery.mjs --ngau-nhien 6000 --ra <file.jsonl>
//     # corpus lớn để thử tay:
//     # JSQUERY_CORPUS=<file.jsonl> go test ./internal/platform/jsquery/ -run Corpus
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import qs from 'node:querystring';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const TESTDATA = path.join(REPO_GO, 'internal', 'platform', 'jsquery', 'testdata', 'corpus.jsonl');

const thamSo = process.argv.slice(2);
const GHI = thamSo.includes('--ghi');
const giaTriCo = (ten, macDinh) => {
  const i = thamSo.indexOf(ten);
  return i >= 0 && i + 1 < thamSo.length ? thamSo[i + 1] : macDinh;
};
const SO_NGAU_NHIEN = Number(giaTriCo('--ngau-nhien', '300'));
const RA = giaTriCo('--ra', GHI ? TESTDATA : null);

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
req('reflect-metadata');
const { ValidationPipe, ParseUUIDPipe } = req('@nestjs/common');
const cv = req('class-validator');
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));
const { ReviewFilterDto } = dist('modules/review/dto/review-filter.dto.js');
const { ListProductsDto } = dist('modules/product/dto/list-products.dto.js');
const { SearchSuggestDto } = dist('modules/search/dto/search-suggest.dto.js');
const { SearchQueryDto } = dist('modules/search/dto/search-query.dto.js');

// Đúng tuỳ chọn của app.useGlobalPipes trong backend/src/main.ts.
const pipe = new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true });
const pipeUUID = new ParseUUIDPipe({ version: undefined });

const DTO = {
  reviews: { lop: ReviewFilterDto, field: ['rating', 'hasMedia', 'hasReply', 'sort', 'cursor', 'limit'] },
  products: {
    lop: ListProductsDto,
    field: ['categoryId', 'shopId', 'isFlashSale', 'minPrice', 'maxPrice', 'sort', 'cursor', 'limit'],
  },
  suggest: { lop: SearchSuggestDto, field: ['q'] },
  search: {
    lop: SearchQueryDto,
    field: ['q', 'category', 'minPrice', 'maxPrice', 'rating', 'shopId', 'isFlashSale', 'sort', 'cursor', 'limit'],
  },
};

// parseurl: gặp '#' thì rơi về url.parse cũ, phần sau '#' là hash.
const catThang = (raw) => (raw.includes('#') ? raw.slice(0, raw.indexOf('#')) : raw);

const bitSo = (n) => {
  if (Number.isNaN(n)) return 'n:NaN';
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
  if (Array.isArray(v)) return 'a:';
  throw new Error('giá trị ngoài dự kiến: ' + JSON.stringify(v));
};

async function chayDTO(loai, raw) {
  const { lop, field } = DTO[loai];
  const q = qs.parse(catThang(raw));
  try {
    const out = await pipe.transform(q, { type: 'query', metatype: lop, data: undefined });
    const dto = {};
    for (const k of field) {
      if (Array.isArray(out[k])) throw new Error(`DTO ${loai} trả mảng ở ${k} (raw ${JSON.stringify(raw)})`);
      if (out[k] !== undefined) dto[k] = nhan(out[k]);
    }
    const thua = Object.keys(out).filter((k) => !field.includes(k));
    if (thua.length > 0) throw new Error(`DTO ${loai} còn key ngoài field: ${thua} (raw ${JSON.stringify(raw)})`);
    return { status: 200, dto };
  } catch (e) {
    if (typeof e.getResponse !== 'function') throw e;
    const r = e.getResponse();
    return Array.isArray(r.message)
      ? { status: e.getStatus(), msg0: r.message[0], tatCa: r.message }
      : { status: e.getStatus(), msg0: r.message };
  }
}

function chayParse(raw) {
  const o = qs.parse(catThang(raw));
  return Object.keys(o).map((k) => ({ key: k, vals: [].concat(o[k]) }));
}

async function chayPath(s) {
  try {
    await pipeUUID.transform(s, { type: 'param', metatype: String, data: 'productId' });
    return { status: 200 };
  } catch (e) {
    const r = e.getResponse();
    return { status: e.getStatus(), msg0: Array.isArray(r.message) ? r.message[0] : r.message };
  }
}

// ── Giá trị dùng chung (dạng percent-encode như trên dây) ──
const numVals = ['', '0', '1', '5', '6', '20', '50', '51', '100', '101', '-1', '-0', '1.5', '2.0', '5.', '.5', '.5e1',
  '5.e1', '0x10', '0X1f', '0x', '0xg', '0b11', '0B2', '0o17', '0O8', '010', '1e1', '1E1', '1e', 'e1', '1e+1', '1e-1',
  '1e400', '-1e400', '1e-400', 'Infinity', '-Infinity', '%2BInfinity', 'infinity', 'INFINITY', 'Inf', 'inf', 'NaN',
  'nan', '1_0', '0x1_0', '%2B5', '+5', '5+', '%2B0x10', '-0x10', '--5', '%2B-5', '5n', '1,5', '1%202', '%205', '5%20',
  '%09%0A5%0D', '%0B5%0C', '%C2%A05', '%EF%BB%BF5', '%E2%80%A85', '%E2%80%A95', '%E1%9A%805', '%E2%80%805',
  '%E2%80%8A5', '%E2%80%AF5', '%E2%81%9F5', '%E3%80%805', '%E1%A0%8E5', '%C2%855', '%E2%80%8B5', '%20', '%C2%A0',
  '0x1p2', '0x.8', '1.2.3', '.', '%2B', '-', '%2B.5', '-.5', '00012', '0.0000001', '4.9999999999999999',
  '50.00000000000000001', '9007199254740993', '0x20000000000001', '0x20000000000003', '0xfffffffffffffbff',
  '0xfffffffffffffc00', '0b' + '1'.repeat(60), '1' + '0'.repeat(400), '0.' + '0'.repeat(400) + '1', '%D9%A3',
  '%EF%BC%95', 'null', 'true', 'abc', '%00', '5%00', '1e1000', '2.5e-324', '3e-324', '1.7976931348623159e308',
  '1.7976931348623157e308', '0e0', '-0.0', '0.1e1', '12345678901234567890', '1e21', '0x0', '0b0', '0o0', '0b', '0o',
  '0B1', '0O7', '0x1F', '0XaB', '0.30000000000000004', '123456789.123456789', '1e-7', '5e-324'];
const strVals = ['', 'recent', 'helpful', 'highest', 'lowest', 'popular', 'price_asc', 'price_desc', 'RECENT',
  'recent%20', '%72ecent', 'abc', 'true', 'false', '0', '1', '%20', 'null', '019ea7e7-7176-728b-b5a1-b1c3f825bf7a',
  '019EA7E7-7176-728B-B5A1-B1C3F825BF7A', '00000000-0000-0000-0000-000000000000',
  'FFFFFFFF-ffff-ffff-ffff-ffffffffffff', '00000000-0000-0000-0000-000000000001',
  '019ea7e7-7176-928b-b5a1-b1c3f825bf7a', '019ea7e7-7176-828b-b5a1-b1c3f825bf7a',
  '019ea7e7-7176-128b-85a1-b1c3f825bf7a', '019ea7e7-7176-028b-b5a1-b1c3f825bf7a',
  '019ea7e7-7176-728b-c5a1-b1c3f825bf7a', '019ea7e7-7176-728b-75a1-b1c3f825bf7a',
  '%7B019ea7e7-7176-728b-b5a1-b1c3f825bf7a%7D', '019ea7e77176728bb5a1b1c3f825bf7a',
  '019ea7e7-7176-728b-b5a1-b1c3f825bf7a%0A', '%20019ea7e7-7176-728b-b5a1-b1c3f825bf7a',
  'urn:uuid:019ea7e7-7176-728b-b5a1-b1c3f825bf7a', '5b1b0000-0000-7000-8000-000000000209', '%zz', '%', '%4',
  'a%41%zz', '%FF', '%E0%A4', '%F0%9F%98%80', 'a+b', 'a%2Bb', 'x=y', 'x;y', 'eyJpZCI6IngifQ', 'abc%23def'];
const boolVals = ['', 'true', 'false', '0', '1', 'abc', '%20', 'null', 'FALSE', '%00'];
const kieuField = {
  rating: numVals, limit: numVals, minPrice: numVals, maxPrice: numVals,
  hasMedia: boolVals, hasReply: boolVals, isFlashSale: boolVals,
  sort: strVals, cursor: strVals, categoryId: strVals, shopId: strVals,
};
const oddKeys = ['zzz', 'aaa', 'page', '3', '7', '10', '07', '-1', '4294967294', '4294967295', '1.5', '', 'a[b]',
  'limit[]', 'x;y', 'a%zz', '%41', 'a+b', '%E0%A4', '%FF%FF', '__proto__', 'constructor', 'prototype', 'toString',
  'valueOf', 'hasOwnProperty', 'isPrototypeOf', 'propertyIsEnumerable', 'toLocaleString', '__defineGetter__',
  '__defineSetter__', '__lookupGetter__', '__lookupSetter__', 'tostring', 'Limit', 'LIMIT', '%6Cimit', 'so%72t',
  'rating%20', '%20limit', 'a%00b', '?x', 'length', 'name', 'then', 'hasmedia'];

// ── Ca có tên (KS1c §1, §4): các test Go đòi chúng có mặt ──
const lap = (s, n) => s.repeat(n);
const caCoTen = [
  // parser (KS1c §1), chạy trên DTO reviews như lúc probe Nest thật
  ['reviews', 'key-lap-thanh-mang', 'sort=recent&sort=recent'],
  ['reviews', 'key-lap-sau-decode', 'sort=recent&%73ort=recent'],
  ['reviews', 'ngoac-khong-phai-cu-phap', 'a[b]=1'],
  ['reviews', 'ngoac-escape', 'a%5Bb%5D=1'],
  ['reviews', 'ngoac-rong-lap', 'a[]=1&a[]=2'],
  ['reviews', 'cham-phay-khong-tach', 'sort=recent;limit=abc'],
  ['reviews', 'cham-phay-trong-key', 'x;y=1'],
  ['reviews', 'phan-tram-hong-a-zz', 'a%zz=1'],
  ['reviews', 'phan-tram-hong-cuoi', 'a%=1'],
  ['reviews', 'phan-tram-hong-mot-hex', 'a%2=1'],
  ['reviews', 'phan-tram-hong-dau', '%4=1'],
  ['reviews', 'hop-le-roi-hong', '%41%zz=1'],
  ['reviews', 'hong-roi-hop-le', '%zz%41=1'],
  ['reviews', 'hop-le-roi-thieu', '%41%4=1'],
  ['reviews', 'utf8-cat-cuoi', 'a%E0%A4%A=1'],
  ['reviews', 'utf8-emoji', '%F0%9F%98%80=1'],
  ['reviews', 'nul-trong-key', 'a%00b=1'],
  ['reviews', 'cong-la-dau-cach', 'a+b=1'],
  ['reviews', 'cong-escape', 'a%2Bb=1'],
  ['reviews', 'dau-cach-escape', 'a%20b=1'],
  ['reviews', 'rating-cong-cuoi', 'rating=1+'],
  ['reviews', 'rating-cong-escape', 'rating=1%2B'],
  ['reviews', 'key-rong', '=1'],
  ['reviews', 'chi-dau-bang', '='],
  ['reviews', 'key-rong-giua', '&=&'],
  ['reviews', 'toan-and', '&&&'],
  ['reviews', 'query-rong', ''],
  ['reviews', 'sort-thieu-bang', 'sort'],
  ['reviews', 'cursor-thieu-bang', 'cursor'],
  ['reviews', 'rating-thieu-bang', 'rating'],
  ['reviews', 'limit-thieu-bang', 'limit'],
  ['reviews', 'hasmedia-thieu-bang', 'hasMedia'],
  ['reviews', 'hai-dau-bang', 'x=1=2'],
  ['reviews', 'sort-hai-dau-bang', 'sort=recent=x'],
  ['reviews', 'sort-bang-bang', 'sort==recent'],
  ['reviews', 'hoi-hoi', '??limit=abc'],
  ['reviews', 'hoi-trong-value', 'limit=5?x=1'],
  ['reviews', 'thang-cat-query', 'limit=5#&x=1'],
  ['reviews', 'thang-escape', 'limit=5%23&x=1'],
  ['reviews', '999-doan-rong', lap('&', 999) + 'limit=abc'],
  ['reviews', '1000-doan-rong', lap('&', 1000) + 'limit=abc'],
  ['reviews', '999-proto', lap('__proto__=1&', 999) + 'limit=abc'],
  ['reviews', '1000-proto', lap('__proto__=1&', 1000) + 'limit=abc'],
  ['reviews', '1000-tostring', lap('toString=1&', 1000) + 'zzz=1'],
  ['reviews', '999-tostring', lap('toString=1&', 999) + 'zzz=1'],
  ['reviews', 'chi-so-mang-len-truoc', 'b=1&7=1&3=1'],
  ['reviews', 'chi-so-mang-theo-so', 'zzz=1&10=1&9=1'],
  ['reviews', 'chi-so-mang-bien', 'b=1&4294967295=1&4294967294=1'],
  ['reviews', 'utf8-hai-subpart', '%E0%A4%E0%A4=1'],
  ['reviews', 'utf8-thieu-byte', '%F0%9F%98=1'],
  ['reviews', 'utf8-surrogate', '%ED%A0%80=1'],
  ['reviews', 'utf8-overlong', '%C0%80=1'],
  ['reviews', 'utf8-ff-ff', '%FF%FF=1'],
  ['reviews', 'proto-ngoac', '__proto__[x]=1'],
  ['reviews', 'proto', '__proto__=1'],
  ['reviews', 'prototype', 'prototype=1'],
  ['reviews', 'constructor', 'constructor=1'],
  ['reviews', 'constructor-rong', 'constructor='],
  ['reviews', 'constructor-rong-lap', 'constructor=&constructor='],
  ['reviews', 'tostring-lap', 'toString=1&toString=2'],
  ['reviews', 'proto-lap', '__proto__=1&__proto__=2'],
  // tổ hợp lỗi (KS1c §4.1)
  ['reviews', 'limit-rating-sai', 'limit=abc&rating=abc'],
  ['reviews', 'rating-limit-sai', 'rating=abc&limit=abc'],
  ['reviews', 'limit-sort-sai', 'limit=abc&sort=x'],
  ['reviews', 'cursor-hasreply-mang', 'cursor=a&cursor=b&hasReply=1&hasReply=1'],
  ['reviews', 'nam-loi', 'limit=abc&cursor=a&cursor=b&sort=x&hasReply=1&hasReply=1&hasMedia=1&hasMedia=1'],
  ['reviews', 'rating-sai-key-la', 'rating=abc&zzz=1'],
  ['reviews', 'hai-key-la', 'zzz=1&aaa=1&rating=abc'],
  ['reviews', 'tostring-limit-sai', 'toString=1&limit=abc'],
  ['reviews', 'hasmedia-false', 'hasMedia=false'],
  ['reviews', 'hasmedia-hoa-khoang-trang', 'hasMedia=%20TRUE%20'],
  ['reviews', 'hasmedia-rong-400', 'hasMedia='],
  ['reviews', 'hop-le-du-field', 'rating=5&hasMedia=1&hasReply=1&sort=helpful&cursor=abc&limit=50'],
  // /products (KS1c §4.2)
  ['products', 'category-sai-key-la', 'categoryId=abc&zzz=1'],
  ['products', 'limit-category-sai', 'limit=abc&categoryId=abc'],
  ['products', 'cursor-mang-sort-sai', 'cursor=a&cursor=b&sort=x'],
  ['products', 'limit-sai-cursor-mang', 'limit=abc&cursor=a&cursor=b'],
  ['products', 'max-min-sai', 'maxPrice=abc&minPrice=abc'],
  ['products', 'chi-so-mang-products', 'b=1&2=1&1=1'],
  ['products', 'category-rong-lap', 'categoryId=&categoryId='],
  ['products', 'category-dau-cach', 'categoryId=%20'],
  ['products', 'category-rong-bo-qua', 'categoryId='],
  ['products', 'category-thieu-bang', 'categoryId'],
  ['products', 'category-ver0', 'categoryId=00000000-0000-0000-0000-000000000001'],
  ['products', 'category-v7-hoa', 'categoryId=019EA7E7-7176-728B-B5A1-B1C3F825BF7A'],
  ['products', 'flash-rong-400', 'isFlashSale='],
  ['products', 'flash-thieu-bang', 'isFlashSale'],
  ['products', 'flash-false', 'isFlashSale=false'],
  ['products', 'flash-hoa-thuong', 'isFlashSale=FaLsE'],
  ['products', 'flash-yes-400', 'isFlashSale=yes'],
  ['products', 'min-infinity', 'minPrice=Infinity'],
  ['products', 'max-1e400', 'maxPrice=1e400'],
  ['products', 'min-lon-max-nho', 'minPrice=500000&maxPrice=100'],
  ['products', 'tam-loi', 'limit=abc&cursor=a&cursor=b&sort=x&maxPrice=abc&minPrice=abc&isFlashSale=1&isFlashSale=1&shopId=x&categoryId=x'],
  ['products', 'bay-loi', 'limit=abc&cursor=a&cursor=b&sort=x&maxPrice=abc&minPrice=abc&isFlashSale=1&isFlashSale=1&shopId=x'],
  ['products', 'tostring-products', 'toString=1&valueOf=2&limit=5'],
];

// ── Path productId (đã decode) ──
const pathVals = ['019ea7e7-7176-728b-b5a1-b1c3f825bf7a', '019EA7E7-7176-728B-B5A1-B1C3F825BF7A',
  '00000000-0000-0000-0000-000000000000', 'ffffffff-ffff-ffff-ffff-ffffffffffff',
  '00000000-0000-0000-0000-000000000001', '019ea7e7-7176-928b-c5a1-b1c3f825bf7a',
  '019ea7e7-7176-028b-05a1-b1c3f825bf7a', '5b1b0000-0000-7000-8000-000000000209', 'not-a-uuid', '', ' ',
  '%7B019ea7e7-7176-728b-b5a1-b1c3f825bf7a%7D', '019ea7e77176728bb5a1b1c3f825bf7a',
  '019ea7e7-7176-728b-b5a1-b1c3f825bf7a%0A', '%0A019ea7e7-7176-728b-b5a1-b1c3f825bf7a',
  '%20019ea7e7-7176-728b-b5a1-b1c3f825bf7a', '019ea7e7-7176-728b-b5a1-b1c3f825bf7a%20',
  'g19ea7e7-7176-728b-b5a1-b1c3f825bf7a', '019ea7e7-7176-728b-b5a1-b1c3f825bf7', '019ea7e7-7176-728b-b5a1-b1c3f825bf7aa',
  '019ea7e7_7176_728b_b5a1_b1c3f825bf7a', '019ea7e7-7176-728b-b5a1b1c3-f825bf7a',
  'urn:uuid:019ea7e7-7176-728b-b5a1-b1c3f825bf7a', '019ea7e7-7176-728b-b5a1-b1c3f825bf7%C3%A9',
  '019ea7e7-7176-728b-b5a1-b1c3f825bf7%EF%BC%A1', '019ea7e7-7176-728b-b5a1-b1c3f825bf7%00', 'abc', '1', '-1',
  'toString', '__proto__', 'reviews', '0'.repeat(36), 'F'.repeat(8) + '-' + 'F'.repeat(4) + '-' + 'F'.repeat(4) + '-'
  + 'F'.repeat(4) + '-' + 'F'.repeat(12)];

// ── Bộ sinh ngẫu nhiên (cùng luật với corpus 14 724 vector của KS1c) ──
let hat = 20260921;
const rnd = () => {
  hat = (hat * 1103515245 + 12345) & 0x7fffffff;
  return hat / 0x7fffffff;
};
const chon = (a) => a[Math.floor(rnd() * a.length)];
function sinhQuery(loai) {
  const n = 1 + Math.floor(rnd() * 5);
  const doan = [];
  for (let i = 0; i < n; i++) {
    const k = rnd() < 0.72 ? chon(DTO[loai].field) : chon(oddKeys);
    const v = rnd() < 0.5 ? chon(numVals) : chon(strVals);
    const dang = rnd();
    if (dang < 0.06) doan.push(k);
    else if (dang < 0.09) doan.push('');
    else if (dang < 0.11) doan.push(k + '=' + v + '=' + v);
    else doan.push(k + '=' + v);
  }
  let q = doan.join('&');
  if (rnd() < 0.03) q += '#frag&limit=abc';
  return q;
}

const dong = [];
const dem = {};
const them = (rec) => {
  dong.push(JSON.stringify(rec));
  dem[rec.loai] = (dem[rec.loai] ?? 0) + 1;
};

// 1. parse: mọi ca có tên + query ngẫu nhiên của cả hai DTO.
const rawParse = caCoTen.map(([, ten, raw]) => [ten, raw]);
for (let i = 0; i < SO_NGAU_NHIEN; i++) rawParse.push([undefined, sinhQuery(i % 2 === 0 ? 'reviews' : 'products')]);
for (const [ten, raw] of rawParse) them({ loai: 'parse', ...(ten ? { ten } : {}), vao: raw, ra: chayParse(raw) });

// 2. DTO: ca có tên; mỗi field × giá trị theo kiểu của nó; key lạ; ngẫu nhiên.
const caDTO = caCoTen.map(([loai, ten, raw]) => [loai, ten, raw]);
for (const loai of ['reviews', 'products']) {
  for (const k of DTO[loai].field) {
    for (const v of kieuField[k]) caDTO.push([loai, undefined, k + '=' + v]);
    caDTO.push([loai, undefined, k]);
    caDTO.push([loai, undefined, k + '=1&' + k + '=1']);
    caDTO.push([loai, undefined, k + '=&' + k + '=']);
  }
  for (const k of oddKeys) {
    caDTO.push([loai, undefined, k + '=1']);
    caDTO.push([loai, undefined, k + '=']);
    caDTO.push([loai, undefined, k + '=1&limit=abc']);
    caDTO.push([loai, undefined, 'b=1&' + k + '=1']);
  }
  for (let i = 0; i < SO_NGAU_NHIEN; i++) caDTO.push([loai, undefined, sinhQuery(loai)]);
}
for (const [loai, ten, raw] of caDTO) {
  them({ loai, ...(ten ? { ten } : {}), vao: raw, ...(await chayDTO(loai, raw)) });
}

// 3. so: Number() trên chuỗi ĐÃ decode (đúng thứ @Type nhận được).
for (const v of numVals.concat(boolVals, ['abc', 'recent'])) {
  const s = qs.parse('x=' + v).x;
  them({ loai: 'so', vao: s, so: bitSo(Number(s)) });
}

// 4. path: Express decode segment bằng decodeURIComponent trước khi tới pipe.
for (const v of pathVals) them({ loai: 'path', vao: decodeURIComponent(v), ...(await chayPath(decodeURIComponent(v))) });

// 5. check: đúng hàm mà decorator gọi (class-validator/cjs/decorator/…), với
// tham số của hai DTO: Min(1), Max(5), IsEnum(ReviewSort một phần), IsUUID('all').
const hamKiem = {
  isInt: (v) => cv.isInt(v),
  min1: (v) => cv.min(v, 1),
  max5: (v) => cv.max(v, 5),
  isPositive: (v) => cv.isPositive(v),
  isBoolean: (v) => cv.isBoolean(v),
  isString: (v) => cv.isString(v),
  isEnum: (v) => cv.isEnum(v, { RECENT: 'recent', HELPFUL: 'helpful' }),
  isUUIDAll: (v) => cv.isUUID(v, 'all'),
};
const giaTriKiem = [0, -0, 1, 0.5, 1.5, 5, 5.5, 6, -1, 1e21, 2 ** 53 + 2, Number.MAX_VALUE, Number.MIN_VALUE,
  Infinity, -Infinity, NaN, true, false, [], ['1'], '', ' ', 'abc', '5', 'true', 'recent', 'helpful', 'RECENT',
  'recent '];
for (const [ten, ham] of Object.entries(hamKiem)) {
  const ds = ten === 'isUUIDAll' ? giaTriKiem.concat(pathVals.map((v) => decodeURIComponent(v))) : giaTriKiem;
  for (const v of ds) them({ loai: 'check', ten, vao: nhan(v), dat: ham(v) });
}

// ── Lát 1d.1 (spec §13.2 "jsquery", §13.A DTO): mọi vector dưới đây đứng SAU
// vector cũ và dùng LCG riêng, để phần đầu file giữ nguyên từng byte. ──
const cp = (...xs) => String.fromCodePoint(...xs);
const e = (...xs) => encodeURIComponent(cp(...xs));
const CHU_A_DAM = e(0x1d400); // U+1D400: một code point, hai đơn vị UTF-16
const KHOANG_TRANG_JS = [0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004,
  0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff];
const GIA_KHOANG_TRANG = [0x85, 0x180e, 0x200b, 0x200c, 0x200d, 0x2060, 0xad, 0x1c];
// Chữ/số mà V8 (Unicode 17) nhận còn Go 1.25 (Unicode 15.0) từ chối, cùng mốc
// Unicode 15.0/15.1 (CJK Ext H, Ext I): KS1d Sg §7.
const CHU_MOI = [0x88f, 0x1c89, 0x1c8a, 0xa7cb, 0xa7cf, 0x105c0, 0x105f3, 0x10d40, 0x10d65, 0x10d70, 0x13460, 0x143fa,
  0x323b0, 0x2ebf0, 0x31350];
const NHOM_KHAC = [0x300, 0x301, 0x903, 0x20dd, 0x660, 0x2160, 0xbd, 0xb2, 0x2b0, 0x4e00, 0x1c5, 0x1f600, 0xfffd, 0xe000,
  0x378, 0xfe0f, 0xfe0e, 0x10d66];

// 6. suggest: ca có tên (ma trận spec §13.A, KS1d Sg §2), giá trị q có hệ
// thống, key lạ, rồi ngẫu nhiên.
const caSuggest = [
  ['vang-q', ''],
  ['q-rong', 'q='],
  ['q-lap', 'q=ab&q=cd'],
  ['q-lap-rong', 'q=ab&q='],
  ['q-rong-lap', 'q=&q=ab'],
  ['cong-ma-hoa', 'q=a%2Bb'],
  ['cham-than', 'q=ab!'],
  ['nul', 'q=ab%00'],
  ['ff-trong-query', 'q=ab%FF'],
  ['phan-tram-hong', 'q=%ZZab'],
  ['fe0f', 'q=ab%EF%B8%8F'],
  ['nfd-viet', 'q=die%CC%82%CC%A3n'],
  ['u180e', 'q=' + e(0x180e) + 'ab'],
  ['u200b', 'q=' + e(0x200b) + 'ab'],
  ['u0085', 'q=' + e(0x85) + 'ab'],
  ['mot-ky-tu', 'q=a'],
  ['d-gach', 'q=%C4%91'],
  ['mot-ngoai-bmp', 'q=' + CHU_A_DAM],
  ['mot-cach', 'q=%20'],
  ['51-a', 'q=' + 'a'.repeat(51)],
  ['51-ngoai-bmp', 'q=' + CHU_A_DAM.repeat(51)],
  ['50-a-cham-than', 'q=' + 'a'.repeat(50) + '!'],
  ['limit-thua', 'q=ab&limit=5'],
  ['limit-khong-q', 'limit=5'],
  ['q-ngoac', 'q%5B%5D=ab'],
  ['q-hoa', 'Q=ab'],
  ['zzz-truoc-q-sai', 'zzz=1&q=a'],
  ['26-ngoai-bmp', 'q=' + CHU_A_DAM.repeat(26)],
  ['25-ngoai-bmp', 'q=' + CHU_A_DAM.repeat(25)],
  ['50-a', 'q=' + 'a'.repeat(50)],
  ['a-49-ngoai-bmp', 'q=a' + CHU_A_DAM.repeat(49)],
  ['a-50-ngoai-bmp', 'q=a' + CHU_A_DAM.repeat(50)],
  ['prototype', 'prototype=1&q=ab'],
  ['constructor', 'constructor=1&q=ab'],
  ['cong-la-cach', 'q=a+b'],
  ['and-thua', '&q=ab&'],
  ['thang', 'q=ab#&zzz=1'],
  ['hai-cach', 'q=%20%20'],
  ['tab-lf', 'q=%09%0A'],
  ['cach-bao-quanh', 'q=%20%20handcrafted%20%20'],
  ['nbsp-2', 'q=%C2%A0%C2%A0'],
  ['vt', 'q=%0Bab'],
  ['em-space', 'q=' + e(0x2003) + 'x'],
  ['u3000', 'q=' + e(0x3000) + 'ab'],
  ['bom', 'q=' + e(0xfeff) + 'ab'],
  ['u2028', 'q=' + e(0x2028) + 'ab'],
  ['u2029', 'q=' + e(0x2029) + 'ab'],
  ['garay', 'q=' + e(0x10d50, 0x10d51)],
  ['garay-10d40', 'q=' + e(0x10d40, 0x10d41)],
  ['garay-10d65', 'q=a' + e(0x10d65)],
  ['cjk-ext-j', 'q=' + e(0x323b0, 0x323b1)],
  ['sigma', 'q=%CE%A3%CE%91%CE%A3'],
  ['lm-sigma', 'q=' + e(0x2b0, 0x3a3)],
  ['viet-nfc', 'q=s%E1%BA%A3n%20ph%E1%BA%A9m'],
  ['i-cham-tren', 'q=' + e(0x130) + 'stanbul'],
];
const qVals = ['', 'a', 'ab', 'AB', 'abc', 'a-b', 'a_b', 'a.b', 'a,b', '-', '--', '_.', ',,', 'a!b', 'a%40b', 'a%2Fb',
  "a'b", 'a%22b', 'a%3Cb%3E', '12', '1', '1.5', 'a%25b', '%25', '%', '%zz', 'a%ZZ', '+', '++', 'a+b', 'a%2Bb', '%00',
  'ab%00', '%FF%FF', 'ab%E0%A4', 'a%23b',
  ...KHOANG_TRANG_JS.flatMap((c) => [e(c) + 'ab', e(c, c)]),
  ...GIA_KHOANG_TRANG.flatMap((c) => [e(c) + 'ab', 'ab' + e(c)]),
  ...CHU_MOI.map((c) => e(c, c)),
  ...NHOM_KHAC.map((c) => 'a' + e(c)),
  'a'.repeat(49), 'a'.repeat(50), 'a'.repeat(51), CHU_A_DAM.repeat(2), CHU_A_DAM.repeat(50), CHU_A_DAM.repeat(51),
  'a%20'.repeat(25), 'a%20'.repeat(26), '%20'.repeat(50), '%20'.repeat(51), 'a' + '%EF%B8%8F'.repeat(70)];
const caSuggestHeThong = [];
for (const v of qVals) {
  caSuggestHeThong.push('q=' + v, 'q=' + v + '&q=' + v);
}
for (const k of oddKeys) {
  caSuggestHeThong.push(k + '=1', k + '=1&q=ab', 'q=ab&' + k + '=1', k + '=1&q=a');
}
let hatSuggest = 20260929;
const rndSuggest = () => {
  hatSuggest = (hatSuggest * 1103515245 + 12345) & 0x7fffffff;
  return hatSuggest / 0x7fffffff;
};
const keySuggest = ['q', 'q', 'q', 'q', 'Q', 'limit', 'zzz', 'prototype', 'toString', 'q[]', ''];
for (let i = 0; i < SO_NGAU_NHIEN; i++) {
  const n = 1 + Math.floor(rndSuggest() * 3);
  const doan = [];
  for (let j = 0; j < n; j++) {
    const k = keySuggest[Math.floor(rndSuggest() * keySuggest.length)];
    const v = qVals[Math.floor(rndSuggest() * qVals.length)];
    doan.push(rndSuggest() < 0.08 ? k : k + '=' + v);
  }
  caSuggestHeThong.push(doan.join('&'));
}
for (const [ten, raw] of caSuggest) them({ loai: 'suggest', ten, vao: raw, ...(await chayDTO('suggest', raw)) });
for (const raw of caSuggestHeThong) them({ loai: 'suggest', vao: raw, ...(await chayDTO('suggest', raw)) });

// 7. dodai: độ dài của validator.isLength, lấy qua length(v, k, k) của
// class-validator (typeof string && isLength(v, {min: k, max: k})).
const VS16 = cp(0xfe0f);
const VS15 = cp(0xfe0e);
const chuoiDoDai = ['', 'a', 'ab', cp(0x1d400), cp(0x1d400).repeat(26), cp(0x1d400).repeat(51), 'a' + VS16,
  'a' + VS16 + VS16, 'a' + VS16.repeat(63), 'a' + VS16.repeat(64), 'a' + VS16.repeat(70), VS16, VS16 + VS16, VS15,
  'a' + VS15, VS15 + VS16, 'a' + VS15 + VS16, cp(0x1d400) + VS16, VS16 + 'a', 'ab' + VS16 + 'c' + VS15,
  cp(0x2764) + VS16, cp(0x1f44d, 0x1f3fd), cp(0x1f1fb, 0x1f1f3), cp(0x1f468, 0x200d, 0x1f469, 0x200d, 0x1f467),
  'die' + cp(0x302, 0x323) + 'n', 's' + cp(0x1ea3) + 'n ph' + cp(0x1ea9) + 'm', cp(0x10d50, 0x10d51),
  cp(0x323b0) + VS16, 'a'.repeat(50), 'a'.repeat(51), cp(0x130), cp(0xfeff) + 'ab', ' '.repeat(3)];
for (const s of chuoiDoDai) {
  let k = 0;
  while (k <= s.length && !cv.length(s, k, k)) k++;
  if (k > s.length) throw new Error('không tìm được độ dài isLength của ' + JSON.stringify(s));
  them({ loai: 'dodai', vao: s, dodai: k });
}

// 8. check: bốn hàm kiểm của DTO suggest (và search, lát 1d.2) — MinLength(2),
// MaxLength(50), MaxLength(64) (category/shopId của SearchQueryDto), Matches
// với đúng regex SAFE_QUERY_REGEX lấy từ metadata của SearchSuggestDto.
const mdSuggest = cv.getMetadataStorage().getTargetValidationMetadatas(SearchSuggestDto, '', true, false);
const reAnToan = mdSuggest.map((m) => m.constraints?.[0]).find((c) => c instanceof RegExp);
if (!reAnToan) throw new Error('không thấy regex của @Matches trong SearchSuggestDto');
const hamKiemChuoi = {
  minLength2: (v) => cv.minLength(v, 2),
  maxLength50: (v) => cv.maxLength(v, 50),
  maxLength64: (v) => cv.maxLength(v, 64),
  matchesSafe: (v) => cv.matches(v, reAnToan),
};
const giaTriKiemChuoi = giaTriKiem.concat(chuoiDoDai, qVals.map((v) => qs.parse('x=' + v).x));
for (const [ten, ham] of Object.entries(hamKiemChuoi)) {
  for (const v of giaTriKiemChuoi) them({ loai: 'check', ten, vao: nhan(v), dat: ham(v) });
}

// ── Lát 1d.2 (spec §13.B "DTO"): mọi vector search đứng SAU vector của 1d.1
// và dùng LCG riêng, để phần đầu file giữ nguyên từng byte. ──
// 9. search: ca có tên (bảng DTO và "Ca đáng chú ý" của spec §13.B, 70 ca
// vmatrix của KS1d Sr §2), mỗi field × giá trị theo kiểu của nó, key lạ, rồi
// ngẫu nhiên.
const CHU_A_100 = CHU_A_DAM.repeat(100);
const caSearch = [
  ['tk-vang-q', ''],
  ['tk-q-rong', 'q='],
  ['tk-q-cach', 'q=%20'],
  ['tk-q-tab', 'q=%09'],
  ['tk-q-cong', 'q=+'],
  ['tk-q-cham-than', 'q=a!b'],
  ['tk-q-nhay-don', "q=a'b"],
  ['tk-q-gach-cheo', 'q=a/b'],
  ['tk-q-emoji', 'q=%F0%9F%98%80'],
  ['tk-q-101-a', 'q=' + 'a'.repeat(101)],
  ['tk-q-100-a', 'q=' + 'a'.repeat(100)],
  ['tk-q-100-chu-dam', 'q=' + CHU_A_100],
  ['tk-q-101-chu-dam', 'q=' + CHU_A_100 + CHU_A_DAM],
  ['tk-q-lap', 'q=a&q=b'],
  ['tk-q-ngoac', 'q[]=a'],
  ['tk-q-ngoac-key', 'q[a]=b'],
  ['tk-q-viet-nfc', 'q=s%E1%BA%A3n'],
  ['tk-q-nfd', 'q=sa%CC%89n'],
  ['tk-q-cong-ma-hoa', 'q=a%2Bb'],
  ['tk-q-a-cong-b', 'q=a+b'],
  ['tk-q-em-space', 'q=%E2%80%83'],
  ['tk-q-nbsp', 'q=%C2%A0'],
  ['tk-q-u3000', 'q=%E3%80%80'],
  ['tk-q-u2028', 'q=a' + e(0x2028) + 'b'],
  ['tk-q-bom', 'q=' + e(0xfeff) + 'soap'],
  ['tk-q-u200b', 'q=%E2%80%8B'],
  ['tk-q-phan-tram', 'q=%'],
  ['tk-q-phan-tram-hong', 'q=%zz'],
  ['tk-q-garay', 'q=' + e(0x10d50, 0x10d51)],
  ['tk-q-cach-bao-quanh', 'q=%20%20soap%20%20'],
  ['tk-q-chi-dau-cham', 'q=...'],
  ['tk-q-hoa', 'Q=a'],
  ['tk-category-rong', 'q=a&category='],
  ['tk-category-64', 'q=a&category=' + 'x'.repeat(64)],
  ['tk-category-65', 'q=a&category=' + 'x'.repeat(65)],
  ['tk-category-lap', 'q=a&category=x&category=y'],
  ['tk-category-thieu-bang', 'q=a&category'],
  ['tk-category-khong-uuid', 'q=a&category=abc'],
  ['tk-min-rong', 'q=a&minPrice='],
  ['tk-min-am', 'q=a&minPrice=-1'],
  ['tk-min-am-0', 'q=a&minPrice=-0'],
  ['tk-min-le', 'q=a&minPrice=1.5'],
  ['tk-min-abc', 'q=a&minPrice=abc'],
  ['tk-min-1e3', 'q=a&minPrice=1e3'],
  ['tk-min-0x10', 'q=a&minPrice=0x10'],
  ['tk-min-cach-5', 'q=a&minPrice=%205'],
  ['tk-min-infinity', 'q=a&minPrice=Infinity'],
  ['tk-min-lap', 'q=a&minPrice=1&minPrice=2'],
  ['tk-min-1e21', 'q=a&minPrice=1e21'],
  ['tk-min-2-mu-63', 'q=a&minPrice=9223372036854775807'],
  ['tk-min-1e308', 'q=a&minPrice=1e308'],
  ['tk-max-am', 'q=a&maxPrice=-5'],
  ['tk-max-120000', 'q=a&maxPrice=120000'],
  ['tk-max-le', 'q=a&maxPrice=120000.5'],
  ['tk-min-max', 'q=a&minPrice=100000&maxPrice=500000'],
  ['tk-rating-0', 'q=a&rating=0'],
  ['tk-rating-rong', 'q=a&rating='],
  ['tk-rating-6', 'q=a&rating=6'],
  ['tk-rating-le', 'q=a&rating=4.5'],
  ['tk-rating-1e39', 'q=a&rating=1e39'],
  ['tk-shop-64', 'q=a&shopId=' + 'x'.repeat(64)],
  ['tk-shop-65', 'q=a&shopId=' + 'x'.repeat(65)],
  ['tk-shop-khong-uuid', 'q=a&shopId=not-a-uuid'],
  ['tk-shop-rong', 'q=a&shopId='],
  ['tk-flash-false', 'q=a&isFlashSale=false'],
  ['tk-flash-0', 'q=a&isFlashSale=0'],
  ['tk-flash-rong', 'q=a&isFlashSale='],
  ['tk-flash-thieu-bang', 'q=a&isFlashSale'],
  ['tk-flash-true', 'q=a&isFlashSale=true'],
  ['tk-flash-tab-1', 'q=a&isFlashSale=%091%0A'],
  ['tk-flash-lap', 'q=a&isFlashSale=true&isFlashSale=false'],
  ['tk-sort-rong', 'q=a&sort='],
  ['tk-sort-popular', 'q=a&sort=popular'],
  ['tk-sort-hoa', 'q=a&sort=RELEVANCE'],
  ['tk-sort-lap', 'q=a&sort=a&sort=b'],
  ['tk-sort-sold', 'q=a&sort=sold'],
  ['tk-sort-price-asc', 'q=a&sort=price_asc'],
  ['tk-sort-price-desc', 'q=a&sort=price_desc'],
  ['tk-sort-newest', 'q=a&sort=newest'],
  ['tk-sort-rating', 'q=a&sort=rating'],
  ['tk-sort-relevance', 'q=a&sort=relevance'],
  ['tk-cursor-rong', 'q=a&cursor='],
  ['tk-cursor-500', 'q=a&cursor=' + 'c'.repeat(500)],
  ['tk-cursor-501', 'q=a&cursor=' + 'c'.repeat(501)],
  ['tk-cursor-lap', 'q=a&cursor=x&cursor=y'],
  ['tk-cursor-rac', 'q=a&cursor=rac'],
  ['tk-limit-0', 'q=a&limit=0'],
  ['tk-limit-rong', 'q=a&limit='],
  ['tk-limit-abc', 'q=a&limit=abc'],
  ['tk-limit-le', 'q=a&limit=1.5'],
  ['tk-limit-am', 'q=a&limit=-1'],
  ['tk-limit-10001', 'q=a&limit=10001'],
  ['tk-limit-1e2', 'q=a&limit=1e2'],
  ['tk-limit-1e21', 'q=a&limit=1e21'],
  ['tk-page', 'q=a&page=2'],
  ['tk-shop-sai-ten', 'q=a&shop=x'],
  ['tk-foo', 'q=a&foo=1'],
  ['tk-foo-khong-q', 'foo=1'],
  ['tk-proto', 'q=a&__proto__=1'],
  ['tk-constructor', 'q=a&constructor=1'],
  ['tk-tostring', 'q=a&toString=1'],
  ['tk-limit-khong-q', 'limit=0'],
  ['tk-min-truoc-q-sai', 'minPrice=-1&q=a!'],
  ['tk-q-sai-min-sai', 'q=a!&minPrice=-1'],
  ['tk-sort-truoc-q-rong', 'sort=x&q='],
  ['tk-zzz-truoc-q-sai', 'zzz=1&q=a!'],
  ['tk-thu-tu-field', 'limit=0&cursor=x&cursor=y&sort=x&isFlashSale=1&isFlashSale=1&shopId=x&shopId=y&rating=0'
    + '&maxPrice=-1&minPrice=-1&category=a&category=b&q=a'],
  ['tk-thu-tu-sau-category', 'limit=0&sort=x&rating=0&maxPrice=-1&minPrice=-1&q=a'],
  ['tk-du-field', 'q=soap&category=c1&minPrice=1&maxPrice=2&rating=3&shopId=s1&isFlashSale=true&sort=newest'
    + '&cursor=WzFd&limit=5'],
];
const numValsSearch = numVals.concat(['9223372036854775807', '9223372036854775808', '1e308', '1e21', '-0', '10001']);
const strValsSearch = strVals.concat(['relevance', 'sold', 'newest', 'rating', 'Relevance', 'x'.repeat(64),
  'x'.repeat(65), 'c'.repeat(500), 'c'.repeat(501), 'WzFd', 'W10', 'eyJhIjoxfQ', CHU_A_DAM.repeat(64),
  CHU_A_DAM.repeat(65)]);
const kieuSearch = {
  category: strValsSearch, minPrice: numValsSearch, maxPrice: numValsSearch, rating: numValsSearch,
  shopId: strValsSearch, isFlashSale: boolVals, sort: strValsSearch, cursor: strValsSearch, limit: numValsSearch,
};
const caSearchHeThong = [];
for (const v of qVals) caSearchHeThong.push('q=' + v, 'q=' + v + '&q=' + v);
for (const [k, vals] of Object.entries(kieuSearch)) {
  for (const v of vals) caSearchHeThong.push('q=a&' + k + '=' + v);
  caSearchHeThong.push('q=a&' + k, 'q=a&' + k + '=1&' + k + '=1', 'q=a&' + k + '=&' + k + '=', k + '=1');
}
for (const k of oddKeys) caSearchHeThong.push(k + '=1', k + '=1&q=a', 'q=a&' + k + '=1', k + '=1&q=a!');
let hatSearch = 20260930;
const rndSearch = () => {
  hatSearch = (hatSearch * 1103515245 + 12345) & 0x7fffffff;
  return hatSearch / 0x7fffffff;
};
const keySearch = [...DTO.search.field, 'q', 'q', 'zzz', 'page', 'toString', 'q[]', ''];
for (let i = 0; i < SO_NGAU_NHIEN; i++) {
  const n = 1 + Math.floor(rndSearch() * 5);
  const doan = [];
  for (let j = 0; j < n; j++) {
    const k = keySearch[Math.floor(rndSearch() * keySearch.length)];
    const ds = k === 'q' ? qVals : (kieuSearch[k] ?? strValsSearch);
    const v = ds[Math.floor(rndSearch() * ds.length)];
    doan.push(rndSearch() < 0.06 ? k : k + '=' + v);
  }
  if (rndSearch() < 0.7) doan.unshift('q=' + qVals[Math.floor(rndSearch() * qVals.length)]);
  caSearchHeThong.push(doan.join('&'));
}
for (const [ten, raw] of caSearch) them({ loai: 'search', ten, vao: raw, ...(await chayDTO('search', raw)) });
for (const raw of caSearchHeThong) them({ loai: 'search', vao: raw, ...(await chayDTO('search', raw)) });

console.log(`vector: ${dong.length} (${Object.entries(dem).map(([k, n]) => `${k}=${n}`).join(', ')})`);
for (const loai of ['reviews', 'products', 'suggest', 'search']) {
  const ds = dong.map((d) => JSON.parse(d)).filter((d) => d.loai === loai);
  const s200 = ds.filter((d) => d.status === 200).length;
  console.log(`${loai}: 200=${s200} 400=${ds.length - s200} msg0 khác nhau=${new Set(ds.map((d) => d.msg0).filter(Boolean)).size}`);
}
if (RA) {
  fs.mkdirSync(path.dirname(RA), { recursive: true });
  fs.writeFileSync(RA, dong.join('\n') + '\n');
  console.log(`đã ghi ${RA.startsWith(REPO_GO + path.sep) ? path.relative(REPO_GO, RA) : RA}`);
}
