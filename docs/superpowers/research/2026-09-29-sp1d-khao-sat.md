# Khảo sát SP1 lát 1d

Ngày 2026-09-29. Phạm vi: ba route search công khai có TokenBucket — `GET /api/v1/search/suggest`, `GET /api/v1/search/popular`, `GET /api/v1/search` — cùng nền: client Elasticsearch, breaker opossum, TokenBucket (Lua), cache/lock Redis, `search.search_log`, P6 (`MaskDeep`), ES trong CI, chiến lược shadow/golden/trafficgen.

Cách làm: năm mảng khảo sát song song (đọc code NestJS; chạy code Nest offline với client giả — PROBE-PRISMA, ES client giả, opossum cục bộ; probe Nest thật ở `:8100` và ES dev ở `:9200` chỉ đọc; DB/Redis dev chỉ đọc). Sau đó tối đa 5 khẳng định trọng yếu của mỗi mảng được một người phản biện độc lập kiểm lại. **Khẳng định bị BÁC thì bản sửa trong bảng phản biện là đúng**, phần thân mảng giữ nguyên văn người khảo sát.

Chuẩn bị trước khảo sát (controller, được chủ dự án duyệt 2026-09-29): chủ dự án bật container `fs-elasticsearch`; controller reindex qua Nest (`POST /api/v1/admin/search/reindex {"fullBackfill": true}`, admin seed login một lần rồi logout — 2 dòng `platform.audit_logs`): alias `products` → `products_v1_202609290942`, 50 007 doc, 0 lỗi. KHÔNG rebuild `product_view` (view còn mới; tránh ghi đè các dòng view viết tay S25).

Không agent nào đăng nhập, ghi DB/Redis/ES, hay khởi động/dừng container. Bằng chứng thô (script, output) lúc khảo sát nằm ở scratchpad `…/scratchpad/ks1d/<mảng>/` như thân từng mảng ghi; bản sao bền: `.superpowers/sdd/ks1d/bang-chung/<mảng>/` (git bỏ qua). Kết quả máy nguyên văn: `.superpowers/sdd/ks1d/ket-qua-ks1d.json`.

---

# Mảng Suggest: GET /search/suggest

# Khảo sát lát 1d — mảng Suggest: `GET /api/v1/search/suggest`

Ngày 2026-09-29. Nguồn sự thật là NestJS đang chạy (`dist/main`, build 2026-09-29 01:37, cùng mã với `src`; Node v24.15.0, ICU 78.2, Unicode 17), ES dev 8.19.15 (alias `products` → `products_v1_202609290942`, `_count` = 50 007), Redis db0, DB dev chỉ đọc.

**Kết luận chính**

1. **Suggest không có breaker, không có fallback, không có `degraded`.** Mọi lỗi ES đều ra `500 {"success":false,"data":null,"msg":"Internal server error"}`, gồm 4xx/5xx, timeout sau retry, mất kết nối và hit thiếu `_source`. Response 500 vẫn mang header TokenBucket. Breaker `es-search` chỉ bọc `SearchService` (`search.service.ts:67`). `SearchSuggestService` gọi thẳng `es.search` (`search-suggest.service.ts:49`).
2. **DTO chỉ có một field là `q`.** Không có `limit`: gửi `limit` là 400 `property limit should not exist`. `size` cố định 5, `suggestions` tối đa 5.
3. **Ngưỡng độ dài tính theo code point.** Min 2, max 50, theo `validator.isLength` (cặp surrogate tính 1). Nest không trim, không NFC. `q` đi nguyên văn vào ES và vào key cache (key có `toLowerCase`).
4. **Danh sách popular chỉ được đọc, không được làm mới.** Suggest đọc `search:popular:v1:top20` theo kiểu cache-only. Dev không có dòng `search_log` nào và không có partition tháng 9, nên `suggestions` **luôn `[]` trên dev**. Nhánh lọc popular vì vậy không bao giờ chạy trong shadow dev.
5. **Unicode phải theo JS.** Không được dùng `\s` hay `\p{L}` của Go như có sẵn, cũng không được dùng `strings.ToLower`. Đã probe: NBSP, VT, U+2028, U+3000 và BOM ra 200 ở Nest; chữ Garay (Unicode 16) ra 200. `"ΑΣ"` hạ thành `"ας"` (sigma cuối), `"İ"` hạ thành `"i̇"`.
6. **Xung đột §13 có lời giải** (§8.6): Go-suggest **chỉ ĐỌC** key popular v1 (GET), ở cả shadow lẫn mode go. Tới lát popular, Go-popular ghi **chính key v1** theo đúng ngữ nghĩa, không bao giờ ghi `null`. Hai điểm này cần chủ dự án duyệt (Q1, Q2).

**Nhãn bằng chứng**

| Nhãn | Nghĩa |
|---|---|
| [HTTP] | probe thật tới Nest `:8100`, chỉ GET/HEAD, không login, header `X-Forwarded-For: 10.66.1.1` để tách bucket |
| [PROBE-ES] | chạy `SearchSuggestService`/`SearchCacheService`/`SearchPopularService` **thật** của `dist` với `@elastic/elasticsearch` 8.13.1 thật (transport 8.4.1) trỏ vào HTTP server giả trên 127.0.0.1, Redis giả là một Map. Không chạm ES/Redis dev |
| [PROBE-APP] | mini-app Nest offline: `SearchController` + `ValidationPipe` + `HttpExceptionFilter` + `TransformInterceptor` + `TokenBucketGuard` thật; store TB là bản JS của `token-bucket.lua` |
| [PROBE-GO] | go-elasticsearch v8.19.7 (đã có trong `go.mod`) chạy với `httptest` |
| [PROBE-UNI] | dump V8 cho mọi code point, so với Go 1.25 (`unicode.Version` 15.0.0) và `golang.org/x/text` v0.41.0 |
| [ES] | `_search`/`_analyze`/`_count`/`_mapping` chỉ đọc trên ES dev |
| [REDIS] | GET/TTL/HGETALL/SCAN/SCRIPT EXISTS |
| [PG] | SELECT chỉ đọc |
| [CODE] | suy từ code, chưa probe |

Script và output nằm ở `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/ks1d/suggest/`:
- `probe-nest.py`, `cases1.json`, `cases2.json`, `nest1.jsonl`, `nest2.jsonl` (74 request)
- `capture-es.js`, `capture-es.out`, `capture-delay.js`
- `mini-app.js`, `mini-app.out`
- `uni/` (`dump.js`, `main.go`)
- `goes/main.go`

---

## 1. Luồng chính xác (thứ tự thực thi)

1. Middleware: CorrelationId, Helmet, CORS.
2. **JwtAuthGuard**: `@Public()` nên return true, không đọc `Authorization`. [HTTP] `Bearer rac.rac.rac` vẫn ra 200.
3. **RateLimitGuard**: ZADD `rate_limit:<req.ip>:<req.path>`, 100 request/60 s. Chạy **trước** TokenBucket (ADR-001). Key theo path thô, nên `/suggest`, `/suggest/` và `/Search/Suggest` là 3 bucket khác nhau [REDIS].
4. **TokenBucketGuard** `@TokenBucket({name:'suggest'})`:
   - Key `tb:suggest:<req.ip>`, anon = auth = capacity 300, rate 5/s (`throttler.config.ts:31-34`).
   - Nó chạy **trước ValidationPipe**, nên response 400 cũng mang `X-RateLimit-*` và cũng tiêu 1 token [HTTP].
5. **ValidationPipe** `{whitelist, forbidNonWhitelisted, transform}` trên `SearchSuggestDto` (§2).
6. `SearchSuggestService.suggest(q)` (`search-suggest.service.ts:37-46`):
   1. `key = 'search:suggest:result:' + q.toLowerCase()`, rồi `getOrFetch(key, 300, fetcher)` (`search-cache.service.ts:60-109`):
      - `GET key`. Có giá trị: `JSON.parse` rồi trả luôn, không gọi ES. Parse lỗi: coi như miss.
      - `SET lock:<key> <randomUUID> EX 5 NX`.
      - Không lấy được lock: lặp 3 lần {chờ 250 ms, `GET key`}, sau đó tự fetch và **không nhả lock**. [PROBE-ES] đo được 754 ms.
      - Chạy `fetcher`. Thành công thì `SET key JSON.stringify(value) EX 300`, **luôn luôn**, kể cả khi `products` và `suggestions` đều rỗng; suggest không dùng `__noCache`.
      - `finally`: chỉ khi đã lấy lock thì `EVAL` compare-and-del (Lua ở `search-cache.service.ts:30-36`).
   2. `fetcher` chạy `Promise.all([suggestProducts(q), suggestQueries(q)])`:
      - `suggestProducts`: gọi ES (§3), map từng hit (§4).
      - `suggestQueries` (`:76-104`):
        - `GET search:suggest:queries:<lower q>`. Có giá trị thì `JSON.parse` và trả.
        - Không có: `getCachedPopular()` đọc `GET search:popular:v1:top20`. Thiếu key thì `[]`; `JSON.parse` lỗi thì `[]`.
        - Danh sách rỗng: `return []` và **không ghi** key queries.
        - Ngược lại: `.filter(p => p.query.toLowerCase().startsWith(lowerQ)).slice(0,5).map(p => p.query)`, rồi `SET search:suggest:queries:<lower q> <JSON> EX 300`. Có ghi cả khi kết quả là `[]`.
7. `TransformInterceptor`: `{success:true, data, msg:"Thao tác thành công"}`, vì suggest không có `@ResponseMessage`.

Những gì suggest **không** làm [CODE]:
- Không INSERT `search_log`. Chỉ `/search` ghi. [PG] số dòng `search.search_log` = 0 trước và sau phiên.
- Không dùng breaker, không fallback FTS.
- Không trim, không NFC.

HEAD chạy handler GET: ghi cache, tiêu token, trả thân rỗng [HTTP].

## 2. DTO và ma trận `msg[0]` [HTTP]

`dto/search-suggest.dto.ts:3-9`: `@IsString() @MinLength(2) @MaxLength(50) @Matches(/^[\p{L}\p{N}\s\-_.,]+$/u) q!: string`.

**Thứ tự báo lỗi:**
1. Lỗi whitelist đứng trước mọi thứ (`?limit=5` không có `q` vẫn báo `limit`).
2. Sau đó tới các check của `q` theo thứ tự **Matches → MaxLength → MinLength → IsString** (decorator viết dưới báo trước).
3. `IsString` không bao giờ thành `msg[0]`: mọi giá trị không phải chuỗi đều trượt `Matches` trước.

Thông điệp nguyên văn:
- `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression`. Trong JSON là `"q must match /^[\\p{L}\\p{N}\\s\\-_.,]+$/u regular expression"`.
- `q must be shorter than or equal to 50 characters`
- `q must be longer than or equal to 2 characters`
- `property <key> should not exist`

| Ca | Query gửi | Status | msg[0] / kết quả |
|---|---|---|---|
| thiếu q | (không có) | 400 | Matches |
| rỗng | `q=` | 400 | Matches |
| 1 ký tự | `q=a`, `q=%C4%91` (đ) | 400 | MinLength |
| 1 code point ngoài BMP | `q=𝐀` (U+1D400, 2 đơn vị UTF-16) | 400 | MinLength: đếm theo code point |
| 26 × 𝐀 (52 đơn vị UTF-16) | | **200** | qua MaxLength 50, vậy `isLength` đếm code point |
| 51 × 𝐀 | | 400 | MaxLength |
| 50 × `a` | | 200 | `products:[]` |
| 51 × `a` | | 400 | MaxLength |
| 50 × `a` + `!` (51) | | 400 | **Matches** (đứng trước MaxLength) |
| key lặp | `q=ab&q=cd`, `q=ab&q=`, `q=&q=ab` | 400 | Matches (giá trị là mảng) |
| key lạ | `q=ab&limit=5`, `limit=5` | 400 | `property limit should not exist` |
| `q[]` | `q%5B%5D=ab` | 400 | `property q[] should not exist` |
| hoa | `Q=ab` | 400 | `property Q should not exist` |
| `prototype` | `prototype=1&q=ab` | 200 | bị bỏ im lặng (`keyBoQua` của jsquery) |
| `+` thô | `q=a+b` | 200 | decode thành `"a b"`; key cache `a b` trùng với `q=a%20b` (lượt sau hit, 3 ms) |
| `+` mã hoá | `q=a%2Bb` | 400 | Matches |
| `!`, `%00`, `%FF` (thành U+FFFD), `%ZZab` (giữ `%`) | | 400 | Matches |
| FE0F | `q=ab%EF%B8%8F` | 400 | Matches (Mn không thuộc lớp) |
| NFD tiếng Việt | `q=die%CC%82%CC%A3n` | 400 | **Matches**: dấu tổ hợp là `\p{M}`, không thuộc lớp |
| khoảng trắng ASCII | `q=%20%20`, `q=%09%0A`, `q=%20%20handcrafted%20%20` | 200 | không trim; ES bỏ qua khoảng trắng |
| khoảng trắng Unicode của JS | NBSP×2, `\v`+ab, EM SPACE+x, U+3000+ab, BOM+ab, U+2028+ab | **200** | `\s` của JS gồm các ký tự này |
| không phải `\s` của JS | U+180E+ab, U+200B+ab | 400 | Matches |
| Unicode 16 | `q=𐵐𐵑` (Garay) | **200** | V8 Unicode 17 nhận; Go Unicode 15 sẽ từ chối |
| `&` thừa | `?&q=ab&` | 200 | |
| HEAD 400 | `HEAD ?q=a` | 400 | thân rỗng |

Phía FE (`frontend/src/modules/search/hooks/useSearchSuggest.ts:17`, `services/searchService.ts:51`):
- chỉ gọi khi `query.trim().length >= 2`, đếm theo độ dài UTF-16;
- gửi `encodeURIComponent(query)` **không trim**, nên traffic thật có khoảng trắng đầu và cuối.

## 3. Query ES nguyên văn Nest gửi [PROBE-ES] + [ES]

Request chụp được từ client thật: `POST /products/_search`.
- Header: `content-type: application/vnd.elasticsearch+json; compatible-with=8`, `accept` giống vậy, `content-encoding: gzip` (`compression: true`), `accept-encoding: gzip,deflate`.
- Không có query param.
- Thân (sau gunzip, đúng từng byte, thứ tự key query → size → _source):

```json
{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"Điện Thoại","operator":"and"}}},"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"]}
```

`query` là `q` sau decode, **không đổi gì**.

Nguồn: `search-suggest.service.ts:49-61`; alias `SEARCH_INDEX_ALIAS='products'` (`constants/search-events.ts:1`).

**Phân tích của ES** (`product-index.config.ts:16-29,40-47`; `_settings` và `_mapping` thật):
- `name.autocomplete` dùng analyzer `edge_ngram_analyzer`, tokenizer edge_ngram min 2, max 20, `token_chars [letter, digit]`, filter `lowercase` và `icu_folding`.
- **Không có `search_analyzer` riêng**, nên lúc tìm cũng tách edge-ngram. `operator: and` đòi mọi gram khớp.

`_analyze` [ES]:

| Đầu vào | Token |
|---|---|
| `Điện Thoại` | `di die dien th tho thoa thoai` |
| `se c` | `se` (`c` ngắn hơn 2 nên bị bỏ) |
| `a b` | `[]`, tức 0 hit |
| `ΑΣ` | `ασ` |
| 26 chữ cái | gram tới 20 ký tự |

Hệ quả:
- Có dấu, không dấu, hoa hay thường đều ra cùng sản phẩm: `sản phẩm`, `san pham` và `SẢN PHẨM` cùng 5 id.
- Chỉ dấu câu (`--`, `.,-_`) hoặc chỉ token một ký tự ra `products:[]`.

**Tính tất định** [ES]:
- Chạy thẳng đúng thân trên ES cho ra đúng thứ tự Nest trả.
- `handcrafted` có 1866 hit **cùng `_score` 31.887**. Top 5 do thứ tự doc của Lucene quyết định.
- Dev có 1 shard, 0 replica, nên thứ tự ổn định giữa hai lần gọi. Thứ tự đổi sau reindex hay merge segment. Ở prod có replica thì primary và replica có thể trả khác nhau (rủi ro R4).

**Client ES** (`elasticsearch-client.provider.ts:13-22`):
- `requestTimeout` = `ELASTICSEARCH_REQUEST_TIMEOUT_MS` (Joi mặc định 3000, min 500).
- `maxRetries` = `ELASTICSEARCH_MAX_RETRIES` (mặc định 2, min 0) (`config/env.validation.ts:66-68`).
- Dev: 3000 và 2.

Ma trận lượt thử [PROBE-ES], khớp `Transport.js:411-537`:

| ES trả | Số lượt | Lỗi ném ra | Suggest |
|---|---|---|---|
| 400, 404, 429, 500 | 1 | ResponseError | 500 |
| 502, 503, 504 | 3 (retry ngay, không backoff) | ResponseError | 500 |
| đứt kết nối | 3 | ConnectionError | 500 |
| thiếu `x-elastic-product` | 1 | ProductNotSupportedError | 500 |
| chậm 3200 ms và 3600 ms | 1 | **thành công** | 200 |
| chậm ≥4200 ms | 3 lượt × ~4006 ms ≈ 12 s | TimeoutError | 500 |

Timeout hiệu dụng khoảng **4 s**/lượt, không phải 3 s, vì timer của undici thô. Timeout **có** được retry.

## 4. Hợp đồng 200 và lỗi

Envelope `{success, data, msg}`. `data` là `{products, suggestions}` đúng thứ tự này.

Mỗi phần tử `products` (≤5, giữ thứ tự hit), key theo thứ tự `productId, name, slug, thumbnailUrl, minPrice` (`search-suggest.service.ts:63-73`):
- `productId: _source.productId`, `name: _source.name`. Vắng thì **mất key**; `null` thì giữ `null`.
- `slug: _source.slug ?? _source.productId`.
- `thumbnailUrl: _source.thumbnailUrl ?? ''`.
- `minPrice: _source.minPrice`, là **JSON number** như trong `_source`:
  - [HTTP] có `120000.5` (seed `…0205`) và `0` (view không có giá, `toNumber` fallback 0 ở `search-document.ts:110`);
  - [PROBE-ES] `1e+21`;
  - vắng thì mất key, `null` thì `null`.
- Index hiện tại luôn có đủ 5 field (`toSearchDocument` fallback `''`/id, `search-document.ts:118,121`). Nhánh `??` chỉ gặp với doc lạ.

`suggestions` là `string[]` ≤5, giữ nguyên chữ hoa/thường gốc của popular (PROBE-ES: `["iphone 15","IPHONE case","Iphone 14","iphone sạc","iphone 13"]` cho `q=IPh`).

Ví dụ nguyên văn [HTTP] (`q=sản phẩm`, 1075 byte):

```
{"success":true,"data":{"products":[{"productId":"5b1b0000-0000-7000-8000-000000000205","name":"Seed 1b sản phẩm đủ biến thể","slug":"seed-1b-san-pham-du-bien-the-000000000205","thumbnailUrl":"","minPrice":120000.5},{"productId":"5b1b0000-0000-7000-8000-000000000203",…,"minPrice":150000},{…"000000000207"…,"minPrice":0},{…"000000000206"…,"minPrice":60000},{…"000000000204","thumbnailUrl":"https://picsum.photos/seed/5b1b-2041/600/600","minPrice":0}],"suggestions":[]},"msg":"Thao tác thành công"}
```

**Header** [HTTP], [PROBE-APP] (`token-bucket.guard.ts:85-93`):
- `X-RateLimit-Limit: 300`.
- `X-RateLimit-Remaining: max(0, floor(tokens))`. Với nhịp 0,8 s luôn là 299.
- `X-RateLimit-Reset: ceil((Date.now()+resetMs)/1000)`, bằng epoch giây làm tròn lên khi được phép.
- `Retry-After` chỉ khi `resetMs>0 && remaining===0`.
- Header có ở 200, 400, 429 và 500.
- Ngoài ra có `ETag` weak (ID-001), `content-type: application/json; charset=utf-8`, `vary: Origin`, `x-correlation-id`, và các header Helmet như route cũ.
- `capture-golden.sh:153-210` đã coi `x-ratelimit-remaining`, `x-ratelimit-reset` và `retry-after` là volatile; `x-ratelimit-limit` vẫn được so.

**Lỗi:**
- 400: như §2.
- 429 TokenBucket [PROBE-APP], bucket cạn sau 302 request:
  - `{"success":false,"data":null,"msg":"Rate limit exceeded for 'suggest'. Retry after 1s."}` (`throttler.exceptions.ts:11`), `X-RateLimit-Remaining: 0`, `Retry-After: 1`.
  - Với rate 5/s thì `resetMs ≤ 200`, nên luôn là `1s`.
  - Request sai query lúc bucket cạn cũng ra **429**, vì guard chạy trước pipe.
  - Trên một IP, 429 này thực tế khó chạm: RateLimit 100/60 s/path chặn trước. Phải dùng ≥4 biến thể path mới vượt được 300 token.
- 429 RateLimit: `Quá nhiều request. Vui lòng thử lại sau 60 giây.`. Không có header TB, vì TB không chạy.
- 500 `Internal server error` [PROBE-APP] khi:
  - ES lỗi (mọi kiểu ở §3);
  - hit không có `_source` (TypeError);
  - `search:popular:v1:top20` là `"null"`, là object, hoặc có phần tử thiếu `query`/`query` không phải chuỗi (TypeError ở `.length`/`.filter`/`.toLowerCase`);
  - Redis lỗi ở GET hay SET của cache.
- HEAD: status như GET, thân rỗng, `content-length` và `etag` giống GET.

## 5. Danh sách POPULAR: key, người ghi, TTL [CODE] + [REDIS]

- **Key** `search:popular:v1:top20`. Giá trị là `JSON.stringify(rows)`, mỗi dòng `{"query":"…","searchCount":N}`.
- **SQL**: `SELECT query, COUNT(*)::int AS "searchCount" FROM search.search_log WHERE created_at > NOW() - INTERVAL '7 days' AND result_count > 0 GROUP BY query ORDER BY COUNT(*) DESC LIMIT 20`. Không có tie-break (`search-popular.service.ts:49-57`).
- **Người ghi (chỉ Nest):**
  - cron `0 2 * * *` Asia/Ho_Chi_Minh, `SET … EX 3600` (`:42,58`), nên key chỉ sống tới 03:00;
  - `GET /search/popular` khi key thiếu **hoặc là `[]`**, cũng `EX 3600` (`:94-100`). Không có lock chống stampede.
  - DB lỗi thì cron nuốt lỗi và không ghi.
- **Suggest chỉ đọc, không bao giờ làm mới** (`getCachedPopular`, `:78-88`). Vì vậy `suggestions` phụ thuộc việc trong 1 giờ qua có ai gọi `/popular` hay không.
- **Dev:**
  - `search.search_log` có 0 dòng, `n_tup_ins = 0`, chỉ có partition `2026_05` và `2026_06` [PG];
  - lúc 09:51Z key là `"[]"`, TTL 3530. Do agent khác gọi `/popular` ghi; lúc 09:4x key chưa có.
  - Thiếu key hay `"[]"` đều cho `suggestions: []`, không ghi key queries.

## 6. Cache và lock của suggest; ảnh hưởng tới shadow

| Key | Lệnh | TTL | Khi nào |
|---|---|---|---|
| `search:suggest:result:<q.toLowerCase()>` | GET, SET | EX 300 | mọi lần fetch thành công |
| `lock:search:suggest:result:<lower q>` | SET NX EX 5 (UUID), EVAL compare-and-del | 5 s | cache miss |
| `search:suggest:queries:<lower q>` | GET, SET | EX 300 | chỉ khi popular khác rỗng; ghi cả `[]` |
| `search:popular:v1:top20` | GET | (của popular) | miss key queries |

- [REDIS] Giá trị cache **đúng từng byte** bằng phần `data` của response (976/976 byte cho `sản phẩm`).
- Key chứa `q` thô đã hạ chữ, không trim:
  - khoảng trắng: `search:suggest:result:  handcrafted  `;
  - `ας` từ `ΑΣ`, `i̇stanbul` từ `İstanbul`, `ǆa` từ `ǅa`;
  - `𐵰𐵱` từ Garay U+10D50, vì V8 hạ chữ Unicode 16.
- **Bẫy `null`** [PROBE-ES]:
  - result = `"null"` thì response `data: null`;
  - queries = `"null"` thì `suggestions: null`, và bị **cache tiếp 300 s** trong result;
  - popular = `"null"` thì 500.
  - Nên Go **không bao giờ** được ghi `null` vào key mà Nest có thể đọc.
- Cache hit nhanh khoảng 3 ms, miss 8–16 ms [HTTP].

**Shadow (S4, mirror).** Go bỏ TokenBucket, RateLimit, cache result, cache queries và lock. Nest thì có thể trả từ cache cũ tới 300 s. Diff sẽ xuất hiện khi, trong 300 s trước đó:
- (a) index ES đổi: reindex, merge hay sync làm đổi tie-order hoặc `minPrice`;
- (b) danh sách popular đổi.

Differ coi lệch độ dài mảng là `diff` thật, không phải volatile (`internal/proxy/differ.go:218-219`). Dev đứng yên nên không gặp, nhưng runbook phải có: ES và popular đứng yên ≥300 s trước phiên.

## 7. Unicode: V8 so với Go [PROBE-UNI]

- **Lớp `\s`.** Regexp của Go có `\s` = `[\t\n\f\r ]`, thiếu **20** code point mà `\s` của JS có:
  - `\v`, U+00A0, U+1680, U+2000–U+200A, U+2028, U+2029, U+202F, U+205F, U+3000, U+FEFF.
  - Phải dùng lớp tường minh `[\t\n\x{0B}\f\r \x{A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}]`.
- **Lớp `\p{L}\p{N}`.** Dù đã dùng đúng lớp `\s` ở trên, V8 vẫn nhận thêm **9 661** code point, 51 dải, mà Go (Unicode 15.0.0) từ chối:
  - ví dụ U+088F, U+1C89–U+1C8A, U+A7CB–U+A7CF, U+105C0–U+105F3, U+10D40–U+10D65 (Garay), U+13460–U+143FA…
  - Không có code point nào Go nhận mà V8 từ chối.
- **Hạ chữ.**
  - `strings.ToLower` lệch 56 code point, ví dụ U+0130 `İ` thành `i` thay vì `i̇`. Nó cũng không có sigma cuối: `ΣΑΣ` ra `σασ`, V8 ra `σας`.
  - `cases.Lower(language.Und)` của `golang.org/x/text` (đang là phụ thuộc gián tiếp v0.41.0) **khớp mọi chuỗi đặc biệt đã thử**: `ΣΑΣ`, `ΟΔΟΣ ΑΒ`, `AΣ`, `AΣB`, `İstanbul`, `ẞ`, `ǅ`, `ΑΣ-Β`, `ΑΣ1`. Chỉ còn lệch **55** code point, đều là chữ Unicode 16/17.
- **Hạ chữ lộ ra hợp đồng**, không chỉ ở key cache. [PROBE-APP] popular `["ΑΣΑ","ασα x"]`:
  - `q=ΑΣ` cho `suggestions: []`, vì `"ας"` không phải tiền tố của `"ασα"`;
  - `q=ασ` cho `["ΑΣΑ","ασα x"]`.
- **Độ dài** theo `validator.isLength` 13.15.35: độ dài UTF-16 trừ cặp surrogate, trừ cặp `[^FE0E/FE0F][FE0E/FE0F]`. Khi `Matches` đã qua thì chuỗi không thể chứa FE0E/FE0F, nên độ dài bằng **số rune**.

## 8. Đề xuất thiết kế Go

### 8.1 Bố cục (ADR-004)

`internal/search/` là context một module (`test/arch/policy_test.go:26` đã khai `"search": false`), package `search`. Suggest **không** cần cạnh `search → catalog/productview`: nó không có SQL và không import module nào.

| File | Nội dung |
|---|---|
| `module.go` | `Deps{ES, Redis, Guards, Logger}`; `Mount(r)` bằng đường dẫn đầy đủ: `r.With(guards.PublicTB("suggest")).Get("/api/v1/search/suggest", h.suggest)`. Wiring ở `cmd/api/wire_search.go` |
| `handler_suggest.go` | `jsquery.Parse(r.URL.RawQuery)` → `schemaSuggest.Validate` → service → `httpx.WriteOK(data, "Thao tác thành công")`; lỗi thì `httpx.Fail` (500). Không import go-elasticsearch hay Redis |
| `dto.go` | `schemaSuggest` (Checks theo thứ tự `Matches`, `MaxLength(50)`, `MinLength(2)`, `IsString`); `suggestProduct` 5 field `json.RawMessage` có `omitempty` để mất key khi vắng; `suggestData{Products, Suggestions}` luôn là slice khác nil |
| `service_suggest.go` | `Suggest(ctx, q)`; `mirror.Is(ctx)` thì đi thẳng fetch, không cache/lock; ngược lại gọi `getOrFetch` v2 |
| `cache.go` | fenced lock theo UUID, poll 3×250 ms, `EX`, Lua release, **không bao giờ ghi `null`**; giá trị hỏng coi như miss |
| `es_suggest.go` | dựng thân §3 (struct theo đúng thứ tự key), gọi `platform/es`, giải mã `hits.hits[]._source` dạng `map[string]json.RawMessage`, chuẩn hoá từng giá trị bằng `jsjson.Normalize` (số theo `Number.prototype.toString`); thiếu hay `null` `_source` là lỗi (500) |
| `popular_doc.go` | đọc `search:popular:v1:top20` (GET), mô phỏng `getCachedPopular` (thiếu hoặc parse lỗi thì `[]`) và TypeError của Nest (không phải mảng, phần tử không phải object, `query` không phải chuỗi thì 500) |

Nền cần thêm:
- `platform/jsquery`:
  - `MinLength`, `MaxLength` (đếm theo `isLength`) và `Matches(pred, msg)`;
  - `unicode.go` gồm `LaKhoangTrangJS(r)`, `LaChuSoJS(r)` (bảng V8 nếu Q5 chọn a) và `ToLowerJS(s)` dùng `cases.Lower(language.Und)`;
  - dùng chung cho `/search`, vì `search-query.dto.ts:13` có **cùng** regex với thông điệp riêng `Query contains unsupported characters`.
- `platform/redis.Keys`: `SearchPopularV1()`, `SearchV2SuggestResult(q)`, `SearchV2SuggestQueries(q)`, `Lock(key)`. `Keys.TokenBucket` đã có sẵn.
- `test/arch` `mirrorDuocImport` thêm `"internal/search"`, đúng như comment ở `policy_test.go:172-179`.

### 8.2 Client ES tối thiểu

Hai phương án, đều **không thêm dependency**, vì `github.com/elastic/go-elasticsearch/v8 v8.19.7` đã có trong `go.mod` (`internal/platform/es/es.go` dùng cho health):

| Tiêu chí | A. Mở rộng `platform/es` bằng `esapi.SearchRequest{Index:["products"], Body}` | B. stdlib `net/http` tự viết vòng retry |
|---|---|---|
| Dependency mới | 0 | 0 |
| Khớp ma trận lượt thử §3 | **Đã probe** [PROBE-GO] với `MaxRetries:2` + `http.Transport{ResponseHeaderTimeout: 3s}`: 400/404/429/500 1 lượt; 502/503/504 3 lượt; đứt kết nối 3; chậm 3,5 s 3 lượt, tổng 9,0 s | khớp tuyệt đối nếu viết đúng |
| Bẫy | `MaxRetries: 0` bị hiểu là **3** (`elastictransport.go:257-263`), phải map env 0 thành `DisableRetry:true` (đã probe: 4 lượt / 1 lượt). `esapi` không coi 4xx là lỗi, phải kiểm `res.IsError()` | tự lo product check, gzip, pool |
| Khối lượng code | nhỏ | vừa |
| Kiểm thử | httptest | httptest |

**Khuyến nghị A**: thêm `(*es.Client).Search(ctx, index string, body []byte) ([]byte, error)`.
- Config mới cùng tên env với Nest: `ELASTICSEARCH_REQUEST_TIMEOUT_MS` (mặc định 3000), `ELASTICSEARCH_MAX_RETRIES` (mặc định 2).
- `CompressRequestBody: true` là tuỳ chọn, cho giống Nest.
- Test bảng lượt thử bằng httptest.
- `search` chỉ import `platform/es`, không import thẳng driver.
- Timeout: Go dùng 3 s danh nghĩa, Nest hiệu dụng khoảng 4 s. Đăng ký sai khác (xem rủi ro).

### 8.3 TokenBucket

`platform/ratelimit`, file `tokenbucket.go`. Package này đã được phép import `mirror`.
- `//go:embed token_bucket.lua`, chép **nguyên file**.
- Test khoá SHA1 `aaf85aa75566f0f94d53665f884e56bb96504181`, trùng SHA mà Nest đã `SCRIPT LOAD`: [REDIS] `SCRIPT EXISTS` = 1.
- `EVALSHA`; gặp `NOSCRIPT` thì load lại.
- `ARGV` = `String(capacity)`, `String(rate)`, `String(cost)`, `now` tính bằng ms.
- Header và thông điệp như §4.
- Subject là `httpx.ClientIP`. Không XFF thì Nest ghi `tb:suggest:::ffff:127.0.0.1` [REDIS] (ID-005).
- `mirror.Is` thì bỏ qua.
- Fail-open: Nest phân loại theo **chuỗi của ioredis** (`ECONNREFUSED`/`Connection is closed`/`READONLY`, `token-bucket-redis.store.ts:58-63`). Go phải map theo ngữ nghĩa: `errors.Is(err, syscall.ECONNREFUSED)`, `redis.ErrClosed`, tiền tố `READONLY`.
- Thứ tự guard: `guard.Set` thêm `PublicTB(name)` = DecodePathParams → RateLimit → TokenBucket; validation chạy sau đó, để 400 vẫn tiêu token và có header.

### 8.4 Cache sau khi cắt (S4)

- `search:v2:suggest:result:<ToLowerJS(q)>` EX 300.
- `lock:search:v2:suggest:result:<…>` NX EX 5.
- `search:v2:suggest:queries:<…>` EX 300, chỉ ghi khi popular khác rỗng.
- Rollback về Nest thì Nest đọc v1 (có thể cũ ≤300 s), chấp nhận được.

### 8.5 Thứ tự cắt và điều kiện phiên shadow

1. Thứ tự cắt: suggest → popular → search. Giữ như khảo sát; suggest không SQL, không breaker.
2. Điều kiện trước phiên:
   - ES và alias đứng yên ≥300 s;
   - không reindex;
   - `search:popular:v1:top20` không đổi giá trị trong phiên và 300 s trước đó (dev: thiếu hoặc `[]`);
   - không chạy traffic `/search` hay `/popular` song song.
3. trafficgen kịch bản `search-suggest`, 300 request, 20 IP:
   - tiền tố từ tên thật: faker `Handcrafted/Elegant/Ergonomic/Soft/Silk/Gold/Bronze/Hat/Salad…`, seed `sản phẩm/san pham/seed 1b/1b`;
   - hoa/thường, có dấu/không dấu, khoảng trắng đầu/cuối, `+`, ký tự Unicode của `\s`;
   - các ca 400 của §2;
   - HEAD, `/` cuối, Bearer rác.
   - Ngưỡng đề xuất theo S28: ≥100 response có `products` khác rỗng.
4. `routes.yaml`: `GET /api/v1/search/suggest` shadow rồi go, **không** khai `volatile` hay `unordered` (thứ tự tất định trên dev).

### 8.6 Lời giải xung đột §13 (Go-suggest đọc key popular do Nest ghi)

Đề xuất gồm hai điểm, chủ dự án duyệt ở Q1 và Q2:
- **(i)** Key popular là **dữ liệu đầu vào**, không phải cache kết quả của suggest. Go-suggest chỉ `GET search:popular:v1:top20` và không bao giờ ghi, ở cả shadow lẫn mode go. Không đọc thì Go không thể ra cùng `suggestions` với Nest.
- **(ii)** Lát popular (1d.2): Go-popular ghi **cùng key v1**, cùng ngữ nghĩa với Nest:
  - mảng `{query, searchCount}`, `[]` chứ không `null`, `EX 3600`, làm mới khi thiếu hoặc `[]`;
  - không cần trùng byte, vì mọi bên đọc đều `JSON.parse`;
  - hai bên cùng chạy cùng một SQL, và cron 02:00 của Nest vẫn ghi cho tới khi tắt Nest.
- Nhờ vậy thứ tự "suggest trước popular" giữ nguyên.
- Rollback bất kỳ route nào cũng không gây lệch nguồn giữa hai backend.
- Phương án v2 kèm fallback về v1 (Q2 b) làm Nest-suggest mất `suggestions` sau khi rollback suggest, vì lúc đó v1 chỉ còn cron ghi, sống 1 giờ mỗi ngày.

### 8.7 Golden

- Chụp từ Nest sống (đã có dữ liệu thật): `handcrafted`, `sản phẩm`, `1b`, `đã xoá`, rỗng, ma trận §2, HEAD, `/` cuối, Unicode.
- Nhánh popular khác rỗng và nhánh 500 do ES: chụp bằng probe offline chạy mã `dist` thật. Đã có tiền lệ `p-health-down` (§7.7). Xem Q3, Q4.

### 8.8 Sai khác cần đăng ký (đề xuất)

- **ID-017**: timeout ES danh nghĩa 3 s (Go) so với khoảng 4 s hiệu dụng (Node/undici). Tổng thời gian retry 9 s so với 12 s.
- **ID-018** (nếu Q5 chọn b): chữ Unicode 15.1–17 (9 661 code point), Go trả 400, Nest trả 200.
- **ID-019**: 55 code point hạ chữ lệch (Unicode 16/17). Chỉ ảnh hưởng key v2 và bộ lọc tiền tố popular.
- **ID-009** đã phủ việc escape `<>&` và U+2028/U+2029: tên sản phẩm là text tự do, và thân query ES của Go cũng escape U+2028 và `\f` khác JS; ES parse ra như nhau.

## Kết quả phản biện (Mảng Suggest: GET /search/suggest)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | Suggest không có breaker, fallback hay degraded. Mọi lỗi ES (4xx, 5xx, timeout sau retry, đứt kết nối, thiếu x-elastic-product, hit không có _source) đều thành 500 {"success":false,"data":null,"msg":"Internal server error"}, vẫn kèm header X-RateLimit-*. Go-suggest KHÔNG được bọc breaker es-search. | có | đứng vững |
| C2 | Nest gửi ES đúng thân này: POST /products/_search {"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":<q nguyên văn>,"operator":"and"}}},"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"]}, nén gzip. q không bị trim, hạ chữ hay chuẩn hoá. Chạy thẳng thân này trên ES dev cho đúng thứ tự Nest trả. | có | đứng vững |
| C3 | DTO chỉ có q, không có limit hay size. Thứ tự msg[0] là whitelist, rồi Matches, MaxLength(50), MinLength(2); IsString không bao giờ là msg[0]. Độ dài đếm theo code point: 26 ký tự 𝐀 (52 đơn vị UTF-16) vẫn ra 200. Mảng hay rỗng ra thông điệp Matches. | có | đứng vững |
| C4 | Regex của Go không dùng thẳng được. Lớp \s của Go thiếu 20 code point khoảng trắng của JS; Nest nhận NBSP, \v, EM SPACE, U+2028, U+3000 và BOM (200). \p{L}\p{N} của Go (Unicode 15.0.0) từ chối 9 661 code point mà V8 (Unicode 17) nhận; Garay U+10D50 ra 200 ở Nest. | có | đứng vững |
| C5 | toLowerCase phải theo full case mapping và sigma cuối. Nó quyết định cả bộ lọc tiền tố của suggestions, không chỉ key cache: với q=ΑΣ, popular 'ΑΣΑ' không khớp. cases.Lower(language.Und) (x/text v0.41.0, đang là phụ thuộc gián tiếp) khớp V8 trừ 55 code point Unicode 16/17. strings.ToLower lệch ở İ và sigma cuối. | có | **BỊ BÁC** — xem bản sửa |
| C6 | Popular: suggest chỉ GET search:popular:v1:top20 và không bao giờ làm mới. Người ghi là cron Nest 02:00 ICT EX3600 và GET /search/popular (khi key thiếu hoặc là []) EX3600. Danh sách rỗng thì suggestions [] và không ghi key queries. Giá trị hỏng (null, object, phần tử thiếu query) ra 500. Trên dev search_log có 0 dòng, không có partition 09, key là "[]", nên suggestions luôn [] trên dev. | có | chưa phản biện |
| C7 | Cache: search:suggest:result:<lower q> luôn được SET EX300 khi fetch thành công, và giá trị đúng từng byte bằng data. Lock là lock:search:suggest:result:<lower q>, NX EX5 với token UUID, nhả bằng Lua compare-and-del, poll 3×250 ms. Giá trị 'null' trong cache làm data hoặc suggestions thành null, nên Go không bao giờ được ghi null vào key Nest đọc. Shadow (S4): Nest có thể trả kết quả cũ tới 300 s. | có | chưa phản biện |
| C8 | TokenBucket suggest: key tb:suggest:<req.ip>, cap 300, rate 5/s, PEXPIRE 120 s. Chạy sau RateLimit và trước ValidationPipe, nên 400 cũng tiêu token và có header. Headers: Limit 300, Remaining floor(tokens), Reset ceil((now+resetMs)/1000), Retry-After chỉ khi bị chặn. Thông điệp 429: "Rate limit exceeded for 'suggest'. Retry after 1s." SHA của Lua là aaf85aa7…, đã có trong script cache của Redis. | có | chưa phản biện |
| C9 | Client ES của Nest retry 502/503/504, timeout và đứt kết nối, tổng 3 lượt; các status khác 1 lượt. Timeout hiệu dụng khoảng 4 s/lượt (không phải 3 s), nên ES treo thì khoảng 12 s mới ra 500. go-elasticsearch v8.19.7 (đã có trong go.mod) với MaxRetries 2 + ResponseHeaderTimeout 3 s cho cùng ma trận lượt thử (tổng 9 s). Env MaxRetries=0 phải map sang DisableRetry, vì 0 bị hiểu là 3. | có | chưa phản biện |
| C10 | Hợp đồng 200: {success:true,data:{products,suggestions},msg:'Thao tác thành công'}. Mỗi product có key theo thứ tự productId, name, slug (?? productId), thumbnailUrl (?? ''), minPrice (JSON number như _source, ví dụ 120000.5 hay 0). Field vắng thì mất key, null thì giữ null. HEAD trả thân rỗng, content-length và ETag giống GET. | có | chưa phản biện |
| C11 | Thứ tự kết quả tất định trên dev (1 shard, 0 replica), nhưng top-5 thường do tie-break theo doc của Lucene: 'handcrafted' có 1866 hit cùng _score 31.887. Reindex hay merge làm đổi thứ tự; prod có replica thì có thể lệch giữa primary và replica. | có | chưa phản biện |
| C12 | Go đã có sẵn nền để dùng lại: go-elasticsearch v8.19.7 trong go.mod (platform/es cho health), Keys.TokenBucket, test/arch khai search là context một module kèm cạnh DAG search→catalog/productview, jsquery (thiếu MinLength/MaxLength/Matches). CI chỉ có postgres và redis, không có ES. | không | chưa phản biện |
| C13 | Suggest không bao giờ INSERT search.search_log. Lượt khảo sát không thêm dòng nào: 0 trước và 0 sau. | có | chưa phản biện |

**Bản sửa C5:**

C5 is correct in its first half and wrong in its conclusion about cases.Lower.

Correct part: Nest lowercases with JS toLowerCase, which uses full case mapping and the final-sigma rule. That lowercasing feeds both cache keys (search-suggest.service.ts:41 result and :78 queries) and the prefix filter for suggestions (:96-98). There is also a comparison in search.service.ts:252 (best.text !== dto.q.toLowerCase()). With q=ΑΣ, Nest computes lowerQ='ας' and 'ασα'.startsWith('ας') is false, so the popular entry 'ΑΣΑ' does not match. strings.ToLower differs from V8 at 56 single code points (the 55 below plus U+0130 İ→'i', where V8 gives 'i̇') and has no final-sigma rule.

Wrong part: "cases.Lower(language.Und) matches V8 except 55 code points" only holds for code points taken one at a time. The 55 are all new in Unicode 16/17: U+1C89, U+A7CB/CC/CE/D2/D4/DA/DC, Garay U+10D50–10D65 and U+16EA0–16EB8. They exist because Go 1.25 builds x/text v0.41.0 with the Unicode 15.0.0 table (cases/tables15.0.0.go carries //go:build !go1.27). Node 24.15 runs ICU 78.2 with Unicode 17.0.

In context, the final-sigma rule of cases.Lower also diverges from V8/ICU. When a character is both Cased and Case_Ignorable, ICU skips it as ignorable when looking for the cased letter before Σ. x/text counts it as a cased letter. There are 463 such code points: 269 are already assigned in Unicode 15 and 194 are new in 16/17. The 269 are 266 Lm modifier letters (ʰ U+02B0–02B8, U+02C0–02C1, U+02E0–02E4, U+1D2C–1D6A, U+1D9B–1DBF, U+2071, U+207F, U+2090–209C, U+A69C–A69D, U+AB5C–AB5F, U+10780–107BA, U+1E030–1E06D …), U+0345, U+0295 (its properties changed in Unicode 16) and U+1171E.

Real example: q='ʰΣ' passes SAFE_QUERY_REGEX because Lm is in \p{L}. V8 gives 'ʰσ' and cases.Lower gives 'ʰς'. So the cache key differs, and with popular ['ʰΣΑ','ʰσβ'] Nest returns suggestions ["ʰΣΑ","ʰσβ"] while a Go port using cases.Lower returns []. Using cases.Lower alone does not give exact parity. Go needs full mapping plus a Final_Sigma rule written the ICU way (skip Case_Ignorable before testing Cased) plus Unicode 17 tables. The alternative is to accept these differences explicitly and lock them with golden tests.

About the evidence: PROBE-APP ('ΑΣ'→[] and 'ασ'→['ΑΣΑ','ασα x']) was run OFFLINE against a fake Redis, not against the live Nest. The live search:popular:v1:top20 is currently "[]", so the prefix filter cannot be observed live.

<details><summary>Bằng chứng phản biện C5</summary>

Verified in code: search-suggest.service.ts:41 (`search:suggest:result:${q.toLowerCase()}`), :78 (`search:suggest:queries:${q.toLowerCase()}`), :96-98 (lowerQ = q.toLowerCase(); p.query.toLowerCase().startsWith(lowerQ)). dist/.../search-suggest.service.js:37,71,84,86 are identical. search.service.ts:252 also uses dto.q.toLowerCase(). search-suggest.dto.ts:3 SAFE_QUERY_REGEX = /^[\p{L}\p{N}\s\-_.,]+$/u.

Versions (probed): running Nest pid 204375 → /home/ddevtk/.nvm/versions/node/v24.15.0/bin/node: `v24.15.0 78.2 17.0` (icu, unicode). go.mod:48 `golang.org/x/text v0.41.0 // indirect`. Go 1.25.0: `unicode.Version 15.0.0 x/text cases.UnicodeVersion 15.0.0`. ~/go/pkg/mod/golang.org/x/text@v0.41.0/cases/tables15.0.0.go has `//go:build !go1.27` and tables17.0.0.go has `//go:build go1.27`.

PROBE-UNI (my own, independent; scratch c5/uni): dump.cjs lowercases all 1,112,064 code points in V8 (1488 change). cmp/main.go output: `strings.ToLower lệch: 56`, `cases.Lower(Und) lệch: 55`, `chỉ strings.ToLower lệch: U+0130 go="i" v8="i̇"`, `cases lệch mà đã gán ở Unicode 15: 0`. The 55: U+1C89 A7CB A7CC A7CE A7D2 A7D4 A7DA A7DC 10D50–10D65 16EA0–16EB8.

Special strings (72): cases.Lower matches 69, strings.ToLower matches 35. cases.Lower misses: "ʰΣ" v8=[2B0 3C3] cases=[2B0 3C2]; "ͅΣ" v8=[345 3C3] cases=[345 3C2]; "Ᲊ" v8=[1C8A] cases=[1C89].

Sigma sweep (sigma.cjs + sig/main.go): for every X I tested the contexts XΣ | ΑXΣ | ΑΣX | ΑΣXΑ. Output: `lệch theo ngữ cảnh A,B,C,D: [374 196 107 196] số cp lệch: 463`, `theo general category (Go U15): map[Ll:1 Lm:266 Mn:2 chưa-gán-ở-U15:194]`. Sample rows: `U+02B0 Lm v8=0110 cases=1110`, `U+0345 Mn v8=0110 cases=1110`, `U+0295 Ll v8=0011 cases=1100`, `U+1171E Mn v8=0011 cases=0110`, `U+10D50 chưa-gán-ở-U15 v8=1100 cases=0011`.

PROBE-APP offline (offline-suggest.cjs: real SearchSuggestService/SearchCacheService/SearchPopularService from dist, fake Map Redis, fake ES; popular=['ΑΣΑ','ασα x','ʰΣΑ','ʰσβ','İstanbul','i̇zmir']):
"ΑΣ" suggestions=[] keys=[queries:ας, result:ας [3B1 3C2]]
"ασ" suggestions=["ΑΣΑ","ασα x"]
"ʰΣ" suggestions=["ʰΣΑ","ʰσβ"] keys=[... result:ʰσ [2B0 3C3]]
"ʰς" suggestions=[]
Go port (port/main.go, 1:1 port of :78,96-100):
"ΑΣ" cases.Lower key=ας sugg=[] | strings.ToLower key=ασ sugg=["ΑΣΑ" "ασα x"] (wrong)
"ʰΣ" cases.Lower key=ʰς sugg=[] (wrong) | strings.ToLower key=ʰσ sugg=["ʰΣΑ" "ʰσβ"]
"is" cases=[] | strings.ToLower=["İstanbul"] (wrong)

LIVE probe (python urllib, scratch c5/probe.py):
GET /api/v1/search/suggest?q=%CE%91%CE%A3 → 200, X-RateLimit-Limit 300, Remaining 299, Reset 1790676891, body {"success":true,"data":{"products":[],"suggestions":[]},"msg":"Thao tác thành công"}
GET ?q=%CA%B0%CE%A3 → 200, Remaining 298, same body.
Redis SCAN shows "search:suggest:result:\xce\xb1\xcf\x82" (ας) and "search:suggest:result:\xca\xb0\xcf\x83" (ʰσ, TTL 300). EXISTS result:ʰς = 0. EXISTS queries:ʰσ = 0, because popular is empty and :94 returns before SET.
GET search:popular:v1:top20 = "[]" (TTL 3594), so the live prefix filter cannot be tested; the [PROBE-APP] evidence is offline.

</details>

## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Q1 (cách hiểu S4). Có cho phép Go-suggest ĐỌC (chỉ GET, không ghi, không lock) key `search:popular:v1:top20` do Nest ghi không, cả lúc shadow lẫn sau khi cắt? (a) Cho phép, và coi key này là dữ liệu đầu vào chứ không phải cache của suggest. (b) Khi shadow thì không đọc: suggestions phía Go luôn là [], nên mọi lúc Nest có suggestions khác rỗng đều ra diff. (c) Go tự tính popular từ search_log: ngữ nghĩa khác Nest, vì Nest chỉ đọc cache và key sống 1 giờ sau mỗi lần ghi. Khuyến nghị: (a).
- Q2 (lát popular, xung đột §13). Khi cắt /search/popular sang Go thì Go-popular ghi vào đâu? (a) Ghi CÙNG key v1, cùng ngữ nghĩa với Nest: mảng {query, searchCount}, [] chứ không null, EX 3600, làm mới khi thiếu hoặc []. Đây là ngoại lệ của S4 cho riêng key này. Nest cron vẫn ghi cùng key; rollback route nào cũng an toàn. (b) Ghi v2, Go-suggest đọc v2 rồi fallback v1: nếu rollback suggest về Nest thì Nest-suggest gần như mất suggestions, vì v1 chỉ còn cron ghi và sống 1 giờ mỗi ngày. (c) Đảo thứ tự cắt thành popular trước: vẫn phải chọn a hoặc b. Khuyến nghị: (a), và giữ thứ tự suggest → popular → search.
- Q3 (CI cần ES). Golden replay của suggest trong CI chạy trên gì? (a) Fixture ES: lúc chụp golden thì ghi cặp (thân query, response ES) bằng _search chỉ đọc; CI dựng ES giả bằng httptest và kiểm thân Go gửi bằng thân Nest (so sau khi parse JSON). (b) Thêm service ES vào CI: image tự build có analysis-icu, khoảng 1 GB RAM, phải index dữ liệu mỗi lượt CI. (c) Golden suggest chỉ chạy ở dev, ngoài CI. Khuyến nghị: (a), cộng thêm một integration test chỉ chạy ở dev với ES thật.
- Q4 (golden cho suggestions khác rỗng). Dev có 0 dòng search_log, không có partition tháng 9 và key popular là "[]", nên Nest sống không bao giờ trả suggestions khác rỗng. Chọn cách nào? (a) Chụp bằng probe offline chạy mã dist thật của Nest với Redis giả (tiền lệ §7.7 p-health-down; mini-app.js của lượt này đã làm được). (b) Cho phép SET `search:popular:v1:top20` trên Redis dev trong phiên chụp: ảnh hưởng mọi người đang dùng Nest dev tới 1 giờ. (c) Tạo partition search_log_2026_09 và seed dòng: ghi DB dev. Khuyến nghị: (a); nhánh 500 do ES cũng chụp bằng (a).
- Q5 (Unicode 15.1–17). V8 nhận 9 661 code point chữ/số mà Go 1.25 từ chối (ví dụ chữ Garay: Nest 200, Go 400). (a) Sinh bảng từ V8 (script trong scripts/probe, file Go sinh ra, test corpus Node) để khớp tuyệt đối với Node 24.15 / ICU 78.2. (b) Đăng ký sai khác ID mới. Khuyến nghị: (a), chi phí nhỏ và bỏ được một sai khác. Hạ chữ của 55 code point Unicode 16/17 vẫn lệch trong cả hai phương án, nên đăng ký ID.
- Q6 (shadow ở môi trường có replica). Top-5 của suggest thường được quyết bằng tie-break theo doc (ví dụ 1866 hit cùng _score). Ở prod (replicas=1, không đặt preference) hai request Nest và Go có thể rơi vào primary và replica khác nhau, nên ra khác nhau. (a) Chỉ shadow suggest trên dev hoặc staging có 0 replica, rồi cắt dựa vào golden cộng số liệu dev. (b) Tạm đặt replicas=0 trong lúc shadow. (c) Chấp nhận và phân loại riêng: differ hiện không có cơ chế cho trường hợp này. Khuyến nghị: (a).

## Rủi ro

- R1. Nest trả kết quả từ cache cũ tới 300 s, trong khi Go ở shadow tính mới. Reindex, merge segment, sync giá, hay popular đổi (hết hạn, /popular làm mới) trong 300 s trước đó đều ra diff thật: differ không coi lệch độ dài mảng là volatile. Runbook: ES, alias và key popular phải đứng yên ≥300 s trước và trong phiên; không chạy traffic /search hay /popular song song.
- R2. Trên dev, nhánh lọc popular (toLowerCase, startsWith, slice 5, cache queries) KHÔNG BAO GIỜ chạy trong shadow, vì suggestions luôn []. Độ phủ chỉ đến từ unit test, golden offline (Q4) và test Redis thật trong CI.
- R3. Unicode: dùng `\\s`, `\\p{L}` hay strings.ToLower của Go sẽ lệch hợp đồng: NBSP, U+3000, BOM, \\v, U+2028 ra 400; chữ Unicode 16/17 ra 400; sigma cuối và İ làm lệch bộ lọc suggestions. Phải có lớp khoảng trắng JS tường minh, cases.Lower(und) và corpus test từ Node.
- R4. Tie-order: 1866 hit cùng _score cho 'handcrafted'. Trên dev (0 replica) thứ tự ổn định giữa hai lần gọi, nhưng đổi sau reindex. Ở prod có replica thì có thể lệch giữa primary và replica (Q6).
- R5. Timeout ES: Nest hiệu dụng khoảng 4 s/lượt × 3 lượt ≈ 12 s (timer undici thô); Go ResponseHeaderTimeout 3 s × 3 = 9 s. ES trả trong khoảng 3–4 s thì Nest ra 200, Go retry. Nếu mirrorTimeout của proxy nhỏ hơn 12 s thì lượt mirror dài sẽ ra go_error. Đăng ký ID; có thể cân nhắc đặt 4 s.
- R6. Bẫy go-elasticsearch: MaxRetries=0 bị hiểu là 3, nên env 0 phải map sang DisableRetry; esapi trả 4xx và 5xx mà không kèm error, nên phải kiểm res.IsError(). Test bảng lượt thử bằng httptest (goes/main.go là bản mẫu).
- R7. Bẫy null: Go ghi `null` vào key mà Nest đọc (v1 popular nếu chọn Q2 a) thì Nest trả 500, hoặc cache suggestions:null 300 s và FE sập ở data.suggestions.map. nil slice của Go phải thành [], và test phải khoá điều này.
- R8. Phân loại fail-open của TokenBucket ở Nest dựa vào chuỗi lỗi của ioredis (ECONNREFUSED, Connection is closed, READONLY). go-redis có chuỗi khác (connect: connection refused, redis: client is closed), nên phải map theo ngữ nghĩa. Khi Redis sập, ioredis chờ MaxRetriesPerRequest (20 lượt) rồi ra 500, còn Go lỗi nhanh: status giống nhau, thời gian khác.
- R9. Thân query ES của Go khác byte với Nest khi q có U+2028, U+2029 (Go escape) hay \\f (khác cách viết escape). ES parse ra như nhau, nhưng golden fixture ES (Q3 a) phải so sau khi parse JSON, không so byte.
- R10. Agent khác chạy song song trên dev đã ghi `search:popular:v1:top20`="[]", các key search:suggest:result:* (ví dụ '  ', 'ao', 'bronze') và tb:search/tb:popular. Phiên shadow hay chụp golden của suggest phải chạy lúc không agent nào khác bắn /search*, nếu không sẽ lẫn cache hit và diff.
- R11. FE gửi q không trim, chỉ trim để kiểm độ dài. Go không được trim hay NFC; key cache v2 phải giữ khoảng trắng như Nest để cùng mức cache. HEAD cũng ghi cache và tiêu token.
- R12. P6/MaskDeep: AccessLog của Go đã log r.URL.RequestURI(), tức có q. Suggest không cần log có cấu trúc chứa q; nếu thêm log (ví dụ cảnh báo cache hỏng, vốn chứa key có q) thì phải qua P6 trước.

## Tác dụng phụ của lượt khảo sát

- **Request tới NestJS `:8100`:** 74 request, gồm 72 GET và 2 HEAD, tất cả tới `/api/v1/search/suggest`. Trong đó 3 request tới biến thể `/suggest/` và `/Search/Suggest`. Không login, không POST. Hai đợt:
  - 09:52:32–09:53:19Z: 59 request;
  - 09:57:52–09:58:03Z: 15 request.
  - Mọi request, trừ một (`b-khong-xff`), mang `X-Forwarded-For: 10.66.1.1` để tách bucket khỏi agent khác. Nhịp 0,8 s, không chạm 429.
  - Kết quả: GET 200 × 48, GET 400 × 24, HEAD 200 × 1, HEAD 400 × 1.
- **Key Redis do Nest ghi vì các request đó:**
  - `tb:suggest:10.66.1.1` (hash, PEXPIRE 120 s);
  - `tb:suggest:::ffff:127.0.0.1` (một request không có XFF);
  - `rate_limit:10.66.1.1:/api/v1/search/suggest`, `…/suggest/`, `…/Search/Suggest` và `rate_limit:::ffff:127.0.0.1:/api/v1/search/suggest` (ZSET, EX 61 s);
  - 45 key `search:suggest:result:<q>` khác nhau (EX 300 s), vài key trùng với key agent khác đã tạo (ví dụ `'  '`);
  - `lock:search:suggest:result:*` tạm thời, đã được nhả;
  - không có `search:suggest:queries:*`, vì popular là `[]`.
- **Kiểm sau phiên:**
  - 10:01:48Z: `tb:*` và `rate_limit:*` của tôi đều đã hết hạn (0 key); `lock:search:suggest:*` = 0.
  - 10:02:44Z: 9 key suggest cuối của tôi còn TTL ≤ 19 s và sẽ tự hết. `search:suggest:result:bronze` (TTL 170) là của agent khác.
- **DB:** `search.search_log` 0 dòng trước (09:51Z) và 0 dòng sau (09:58Z, 10:01Z). Suggest không INSERT.
- **ES dev:** khoảng 17 lệnh chỉ đọc: `_cat/aliases`, `_cat/indices`, `/`, `_count`, `_settings`, `_mapping`, `_data_stream`, 6 lệnh `_search`, 6 lệnh `_analyze`. Không index, update hay đổi alias.
- **Redis:** chỉ lệnh đọc (GET, TTL, PTTL, HGETALL, SCAN, STRLEN, SCRIPT EXISTS) qua `rd.sh`, script chặn mọi lệnh khác.
- **Probe offline không chạm hạ tầng dev:** `capture-es.js`, `capture-delay.js`, `mini-app.js`, `goes/`, `uni/`. Chúng chạy server giả trên 127.0.0.1 với cổng ngẫu nhiên; mini-app không chạy cron hay consumer.
- **Thư mục tạm:** file tạo ra nằm trong `…/scratchpad/ks1d/suggest/`, gồm `go.mod`/`go.sum` riêng ở `uni/` và `goes/`, dùng module cache với `GOPROXY=off`. Không sửa repo Nest hay repo Go.
- **Hoạt động của agent khác quan sát được, không do tôi:** `tb:popular:10.77.44.{1,2}`, `tb:search:10.199.0.1`, `tb:suggest:10.199.0.1`, `search:popular:v1:top20="[]"` (TTL 3530 lúc 09:51Z), `search:result:*`, và các key suggest `ao`, `bronze`, `dien`, `elegant metal key`, `σας`, `'  '`.

---

# Mảng Popular: GET /search/popular

# KS1d — Mảng popular: `GET /api/v1/search/popular`

## 0. Kết luận chính

- **Route không có DTO query.** `getPopular()` không khai `@Query()` (`search.controller.ts:64-69`). Vì vậy ValidationPipe không bao giờ thấy query string, và mọi query (`limit`, `window`, `foo`, `__proto__`, `%FF`, `a[b]`) đều ra 200 với cùng một thân [HTTP]. **Không có 400 nào, nên cũng không có ma trận `msg[0]`.** Go không cần `jsquery` cho route này.
- **Nguồn dữ liệu là một câu `$queryRaw` tĩnh, không tham số** [PRISMA]. Cửa sổ 7 ngày tính bằng `NOW()` của Postgres, so với cột `timestamp` không múi giờ. Postgres đổi kiểu cột theo `TimeZone` của phiên [PG]. `ORDER BY COUNT(*) DESC` không có tie-break. Với cùng dữ liệu, tập 20 dòng giữ lại ở biên LIMIT phụ thuộc plan [PG].
- **Trên DB dev, popular luôn rỗng** [PG][LOG]:
  - `search.search_log` có 0 dòng, `n_tup_ins = 0`;
  - chỉ có partition `2026_05` và `2026_06`, không có partition DEFAULT; EXPLAIN của câu popular bị cắt cả hai (`Subplans Removed: 2`);
  - mọi INSERT của Nest hiện lỗi `no partition of relation "search_log" found for row` (138 dòng warn trong `combined.log`, 09:48–09:53Z, do agent khác gọi `/search`).
- **Mốc thời gian quan trọng: 2026-09-30T18:00:00Z** (01:00 ICT ngày 1/10). Tới lúc đó, cron của Nest (nếu tiến trình còn sống) sẽ **CREATE `search_log_2026_10`** và **DROP `2026_05`, `2026_06`**. Từ 2026-10-01T00:00Z, INSERT của `/search` thành công, và popular trên dev bắt đầu có dữ liệu không kiểm soát. Partition `2026_09` sẽ **không bao giờ** được tạo.
- **Cache Redis:**
  - key `search:popular:v1:top20`, `SET … EX 3600`, không lock, không bao giờ ghi `null`;
  - giá trị `[]` bị coi như cache miss, nên **mỗi** request (kể cả HEAD) chạy lại aggregate rồi SET. Đo được 39/39 [HTTP+LOG];
  - danh sách khác rỗng được phục vụ tới 3600 s mà không đọc DB;
  - lỗi DB ra 200 `{items:[]}`; lỗi Redis GET ra 500; cache `null` ra 500 [PROBE offline].
- **TokenBucket `popular`:** sức chứa 30, nạp 0,5 token/s. 429 có message `Rate limit exceeded for 'popular'. Retry after 2s.` và header `Retry-After: 2` [HTTP].
- **Xung đột §13:** danh sách popular vừa là **đầu ra** của `/popular`, vừa là **đầu vào** của suggest. Tôi khuyến nghị dùng chung key v1 cho danh sách này (xin ngoại lệ S4) và giữ thứ tự cắt suggest → popular → search (xem §8).

**Nhãn bằng chứng:**

| Nhãn | Nghĩa |
|---|---|
| [HTTP] | probe thật tới Nest `:8100`: 44 request GET/HEAD, không login, XFF `10.77.44.1`/`.2` |
| [PRISMA] | PROBE-PRISMA: Prisma 7.8.0 + adapter-pg 7.8.0 thật, chạy `SearchPopularService` và `SearchLogService` từ `dist` (build 2026-09-29 01:37, trùng tiến trình đang chạy), `pg.Pool` giả, Redis giả |
| [APP] | app Nest tối giản chạy offline: `SearchController` + `TransformInterceptor` + `HttpExceptionFilter` + `ValidationPipe` thật, Prisma thật trên pool giả |
| [PG] | SELECT/EXPLAIN chỉ đọc trên DB dev |
| [LOG] | đọc `backend/logs/combined.log` |
| [CODE] | suy từ code, chưa chạy |

Script và output nằm ở `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/ks1d/popular/`:
- `probe-popular.mjs` → `probe-popular.out` (ca A–N)
- `app-offline.mjs` → `app-offline.out` (8 ca HTTP offline)
- `http_probe.py` → `http_probe.out` (44 request thật)
- `pg.sh`, `rd.sh` (chỉ đọc)
- `sqlc-thu/` (thử `sqlc generate` v1.31.1)

## 1. Luồng Nest

1. `@Controller('search')` + `@Public()` ở mức class (`search.controller.ts:37-39`). `@Get('popular')` + `@TokenBucket({ name: 'popular' })` (`:64-69`). Handler trả `{ items: await this.popular.getPopular() }`.
2. Guard chạy theo thứ tự ADR-001: Jwt → RateLimit → TokenBucket.
   - **Jwt:** `@Public` thì return sớm (`jwt-auth.guard.ts:31-35`). [HTTP] `Authorization: Bearer abc` vẫn ra 200, và vẫn tính theo tier anon.
   - **RateLimit:** 100 request/60 s, key `rate_limit:<ip>:<req.path thô>`. [HTTP] `/popular`, `/popular/` và `/Popular` là ba key riêng.
   - **TokenBucket:** `tb:popular:<ip>` (`token-bucket.guard.ts:38-39`), dùng chung một bucket cho mọi biến thể path.
3. Response đi qua `TransformInterceptor` → `ResponseDto.success(data, 'Thao tác thành công')`. Route không có `@ResponseMessage`.
4. FE chỉ gọi route này ở một chỗ: `SearchEmptyState` (trang kết quả rỗng), không kèm tham số, `staleTime` 15 phút, render 10 phần tử (`frontend/src/modules/search/services/searchService.ts:54-57`, `hooks/usePopularSearches.ts`). Traffic thật của route rất thưa.

## 2. DTO query và ma trận `msg[0]`

Route không có DTO, nên không có ma trận. [HTTP]:
- `?limit=5&window=1d&foo=bar&__proto__=x&q=` → 200, thân y hệt ca không query;
- `?%FF=1&a[b]=c` → 200, thân y hệt.

`forbidNonWhitelisted` không áp dụng, vì không có tham số nào được decorate. Go chỉ việc **bỏ qua** `r.URL.RawQuery`.

## 3. Nguồn dữ liệu

### 3.1 SQL nguyên văn [PRISMA]

Chép từ `search-popular.service.ts:49-57`. Prisma gửi đúng template string, `params = []`, `rowMode: "array"`:

```sql
SELECT query, COUNT(*)::int AS "searchCount"
FROM search.search_log
WHERE created_at > NOW() - INTERVAL '7 days'
  AND result_count > 0
GROUP BY query
ORDER BY COUNT(*) DESC
LIMIT 20
```

Chuỗi byte thật có `\n` và thụt lề 16 dấu cách ở đầu mỗi dòng, cùng `\n` + 12 dấu cách ở cuối (xem `probe-popular.out`). Khác biệt này không ảnh hưởng plan.

- **Kiểu dữ liệu:** `int4` → JS number; `query varchar(200)` → string.
- **Ép kiểu thật trên pool giả** (qua `getTypeParser` của adapter): `[{"query":"iphone","searchCount":5},…]`.

### 3.2 Ngữ nghĩa

**Đồng hồ.** Cửa sổ dùng `NOW()` của Postgres, tức thời điểm bắt đầu transaction trên server DB. Code không dùng đồng hồ Node, cũng không dùng clock Go.
- [PG] `pg_typeof(NOW() - INTERVAL '7 days')` là `timestamp with time zone`.
- EXPLAIN VERBOSE cho filter `(created_at > (now() - '7 days'::interval))`, tức toán tử `timestamp > timestamptz`: cột bị đổi sang timestamptz theo `TimeZone` của phiên.
- [PG] Cùng giá trị `'2026-09-22 10:00'::timestamp` so với `'2026-09-29 09:48+00' - 7 ngày`: TZ=UTC cho `t`, TZ=`Asia/Ho_Chi_Minh` cho `f`. Nghĩa là cửa sổ lệch 7 giờ nếu phiên không ở UTC.
- Server dev: `timezone = UTC` trong `postgresql.conf`. PgBouncer `pool_mode = transaction`, `server_reset_query = DISCARD ALL`.
- Cả Nest (`DATABASE_URL …:6432`) lẫn Go (`.env` `…:6432`) đều **không** đặt TimeZone. `grep RuntimeParams|timezone internal/platform/pg` rỗng.
- `pg.SelfTest` không kiểm TimeZone.

**`created_at` do INSERT của `/search` ghi** [PRISMA, ca M]. Prisma **tự gửi** `created_at` lấy từ đồng hồ Node, dạng UTC `YYYY-MM-DD HH:MM:SS.mmm` (độ chính xác ms), không dùng DEFAULT `now()` của DB. Điều này đóng khoảng trống "Prisma có tự gửi created_at không" của khảo sát cũ §7:

```sql
INSERT INTO "search"."search_log" ("user_id","session_id","query","filters_hash","result_count","source","created_at") VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING "search"."search_log"."id", "search"."search_log"."created_at", "search"."search_log"."user_id", "search"."search_log"."session_id", "search"."search_log"."query", "search"."search_log"."filters_hash", "search"."search_log"."result_count", "search"."search_log"."clicked_product_id", "search"."search_log"."source"
-- params [null,null,"iphone","10825ba9b057c6bd95bbc5cec97e6aa1",3,"search-bar","2026-09-29 09:49:33.214"]
```

**Lọc và chuẩn hoá** [CODE]:
- `query` là `dto.q` nguyên văn (`search.service.ts:121-134`, `search-log.service.ts:42` `slice(0,200)`). `SearchQueryDto.q` qua `@IsString @MaxLength(100) @Matches(/^[\p{L}\p{N}\s\-_.,]+$/u)`, nên không bao giờ rỗng. Chuỗi toàn khoảng trắng thì qua được. Không trim, không lowercase.
- Hệ quả: `iphone`, `Iphone` và ` iphone` là ba nhóm riêng (GROUP BY trên varchar, collation deterministic).
- `\s` của JS gồm cả U+2028/U+2029/U+00A0/U+FEFF, nên query có thể chứa các ký tự này (liên quan ID-009).
- `result_count > 0` lấy `result.items.length` của trang (≤ limit), không phải `totalEstimate`. Cache hit, kết quả degraded và HEAD `/search` đều được log. `source` luôn là `search-bar`.

**Thứ tự và biên LIMIT** [PG]:
- Chỉ có `ORDER BY COUNT(*) DESC`.
- Demo trên `generate_series`: 25 query cùng count 2, LIMIT 20.
  - HashAggregate giữ `q09 q03 q25 q06 …` và bỏ `q05, q12, q16, q20, q23`.
  - `SET enable_hashagg=off` giữ `q01…q20`.
- Vậy cùng dữ liệu, **tập phần tử** ở biên phụ thuộc plan. Chế độ `unordered by [searchCount]` của differ chỉ gỡ được đảo thứ tự trong nhóm, không gỡ được lệch tập ở biên.
- Nest và Go chạy **cùng câu**, trên cùng dữ liệu, cùng plan, nên ra cùng thứ tự: HashAggregate của PG không có seed ngẫu nhiên [CODE, suy luận].

### 3.3 Dữ liệu dev [PG][LOG]

| Mục | Giá trị (2026-09-29 ~09:45–09:57Z) |
|---|---|
| `count(*) search.search_log` | 0 (trước và sau probe) |
| `pg_stat_all_tables.n_tup_ins` (cha, 05, 06) | 0 / 0 / 0 |
| Partition (`pg_inherits`) | `search_log_2026_05` [05-01, 06-01), `search_log_2026_06` [06-01, 07-01), không có DEFAULT |
| Index | `search_log_pkey (id, created_at)`, `search_log_query_created_at_idx (query, created_at)`, `idx_search_log_zero (created_at) WHERE result_count = 0` |
| EXPLAIN câu popular | `Limit → Sort (count(*) DESC) → HashAggregate → Append (Subplans Removed: 2)`: cắt tỉa lúc chạy, không quét partition nào |
| INSERT của Nest | 138/138 warn `Failed to write search_log: no partition of relation "search_log" found for row` (`SearchLogService`, 09:48:03–09:53:55Z, từ `/search` của agent khác). Lỗi bị nuốt (`search-log.service.ts:48-50`) |
| Cron refresh popular | chạy thật hằng ngày lúc 19:00Z: `Refreshed 0 popular searches` (2026-09-12, 20, 22, 25, 26, 27, 28) |

**Dòng thời gian cron partition** (`search-log-partition.service.ts:25,32-52,54-85`, tính bằng thư viện `cron` của `@nestjs/schedule`):
- Lần chạy tới là **2026-09-30T18:00:00Z**. Khi đó `getUTCMonth()` là tháng 9, nên cron tạo `search_log_2026_10` [2026-10-01, 2026-11-01).
- `cutoff = 2026-07-02T18:00Z`, nên cron DROP cả `2026_05` lẫn `2026_06`.
- Cron chỉ tạo tháng kế tiếp khoảng 6 giờ trước khi cần. Lỡ một lần là mất hẳn tháng đó: tháng 7, 8, 9 đều đã lỡ.
- Popular cron tới là 2026-09-29T19:00Z.

## 4. Cache Redis

| Mặt | Hành vi | Nguồn |
|---|---|---|
| Key | `search:popular:v1:top20` (DB 0, không prefix) | `search-popular.service.ts:33` |
| Ghi | `SET key JSON.stringify(rows) EX 3600`: không NX, ghi đè; `rows` luôn là mảng, nên tối thiểu là `[]`, **không bao giờ `null`** | `:58`; [PRISMA] A–B |
| Lock/stampede | không có. Miss đồng thời thì mỗi request chạy aggregate rồi SET, request ghi sau cùng thắng | `:94-100` |
| Đọc (`getPopular`) | GET → `JSON.parse`. Mảng dài > 0 thì trả **nguyên văn** (giữ shape và thứ tự key do người ghi quyết định; [PRISMA] ca I trả `[{"searchCount":9,"query":"x","extra":true}]`). Ngược lại gọi `refreshPopular()` (SQL, SET) rồi **GET lần hai** | `:78-100` |
| `[]` trong cache | bị coi như miss: **mỗi** request chạy SQL và SET lại, TTL về 3600. [HTTP+LOG] 39 request 200 (gồm HEAD) sinh đúng 39 dòng `Refreshed 0 popular searches`; TTL đọc ngay sau là 3600, về sau 3589 | |
| Cache hỏng (`xyz`) | warn `Corrupt popular cache at search:popular:v1:top20, treating as empty`, rồi refresh | [PRISMA] D |
| `null` | `cached.length` ném TypeError → 500 `Internal server error` | [PRISMA] E, [APP] 6 |
| `{}`, `0` | `.length` undefined → refresh | [PRISMA] J, K |
| `"ab"` | trả `{"items":"ab"}` | [PRISMA] L |
| DB lỗi | catch → metric `search_popular_refresh_errors_total{error_type}` + log error, không SET → GET lần hai → 200 `{items:[]}` (S15) | [PRISMA] F, [APP] 3 |
| Redis SET lỗi | bị catch như lỗi DB → GET lần hai trả null → **200 `{items:[]}` dù DB có dòng** | [PRISMA] H, [APP] 5 |
| Redis GET lỗi | nằm ngoài try → 500. Thực tế TokenBucket gọi Redis trước; lỗi không thuộc danh sách fail-open (`token-bucket-redis.store.ts:60`) cũng ra 500 | [APP] 4 |
| Cron 02:00 ICT | `refreshPopular()` ghi đè key mỗi ngày (log 19:00Z) | `:42` |
| Người đọc khác | `SearchSuggestService.suggestQueries` gọi `getCachedPopular()`: chỉ đọc cache, rỗng thì `[]`, **không** refresh | `search-suggest.service.ts:93-100` |

**Vì sao TTL làm golden và shadow không tất định:**
1. Khi danh sách **khác rỗng**, Nest phục vụ bản chụp cũ tới 1 giờ (không đọc DB). Go ở mirror bỏ qua cache (S4) và chạy SQL mới. Có INSERT mới trong giờ đó là lệch `searchCount`, lệch thứ tự và lệch tập.
2. Khi **rỗng**, Nest refresh mỗi request, nên không có độ trễ. Đây là trạng thái dev hiện nay: 0 diff nhưng không kiểm được gì ngoài envelope.
3. Golden chụp nội dung cache **tại thời điểm chụp**, mà nội dung đó có thể do cron hay agent khác ghi. Fixture dump `created_at` tuyệt đối, còn cửa sổ lại tương đối so với `NOW()`, nên golden có dữ liệu sẽ hết hạn sau 7 ngày. Chỉ golden rỗng là bền.
4. Key v1 đang được agent khác cùng ghi (TTL 3346 lúc 09:57:03Z là do request của `10.199.0.1`).

## 5. Hợp đồng HTTP

### 5.1 Bảng ca [HTTP trừ khi ghi khác]

| Ca | Status | Thân (nguyên văn) |
|---|---|---|
| GET `/api/v1/search/popular` (dev rỗng) | 200 | `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}` (67 B, ETag `W/"43-WwfzUPnfULvDm2D/Js5tGudjmJI"`) |
| có dữ liệu [APP 1] | 200 | `{"success":true,"data":{"items":[{"query":"iphone","searchCount":5},{"query":"áo \"thun\"","searchCount":2},{"query":"Iphone","searchCount":2}]},"msg":"Thao tác thành công"}` |
| 20 dòng [APP 8] | 200 | tối đa 20 phần tử, key `query` rồi `searchCount` (JSON number nguyên) |
| query bất kỳ | 200 | như ca không query |
| `/api/v1/search/popular/` | 200 | như trên; key RL riêng `…/popular/` |
| `/api/v1/search/Popular` | 200 | như trên (Express không phân biệt hoa thường; ID-003) |
| HEAD | 200 | thân rỗng; header như GET (`Content-Length: 67`, cùng ETag); **có tiêu token và có chạy SQL + SET** |
| `/api/v1/search/popular//` | 404 | `{"success":false,"data":null,"msg":"Cannot GET /api/v1/search/popular//"}` |
| `/api/v1/search//popular` | 404 | `{"success":false,"data":null,"msg":"Cannot GET /api/v1/search//popular"}` |
| Bearer rác | 200 | như ca thường (tier anon) |
| hết bucket TB (request thứ 31) | 429 | `{"success":false,"data":null,"msg":"Rate limit exceeded for 'popular'. Retry after 2s."}` (88 B) |
| HEAD khi hết bucket | 429 | thân rỗng, `Content-Length: 88`, header như GET 429 |
| RL ≥ 100 request/60 s cùng path [CODE] | 429 | `Quá nhiều request. Vui lòng thử lại sau 60 giây.` RL chạy trước TB nên không có `X-RateLimit-*` |
| DB lỗi [APP 3] | 200 | `{items:[]}` |
| Redis lỗi, cache `null` [APP 4, 6] | 500 | `{"success":false,"data":null,"msg":"Internal server error"}` |

### 5.2 Header 200, theo đúng thứ tự Nest phát (request có `Origin: http://localhost:3000`)

```
Access-Control-Allow-Origin: http://localhost:3000
Vary: Origin
Access-Control-Allow-Credentials: true
Content-Security-Policy: default-src 'none';frame-ancestors 'none';base-uri 'none';form-action 'none';font-src 'self' https: data:;img-src 'self' data:;object-src 'none';script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-site
Origin-Agent-Cluster: ?1
Referrer-Policy: strict-origin-when-cross-origin
Strict-Transport-Security: max-age=31536000; includeSubDomains
X-Content-Type-Options: nosniff
X-DNS-Prefetch-Control: off
X-Download-Options: noopen
X-Frame-Options: DENY
X-Permitted-Cross-Domain-Policies: none
X-XSS-Protection: 0
X-Correlation-ID: req-02cb3aac-21e3-4897-a197-94fe166f96df
X-RateLimit-Limit: 30
X-RateLimit-Remaining: 29
X-RateLimit-Reset: 1790675449
Content-Type: application/json; charset=utf-8
Content-Length: 67
ETag: W/"43-WwfzUPnfULvDm2D/Js5tGudjmJI"
Date: Tue, 29 Sep 2026 09:50:48 GMT
Connection: keep-alive
Keep-Alive: timeout=5
```

Header 429 giống hệt, khác ở ba dòng: `X-RateLimit-Remaining: 0`, `X-RateLimit-Reset: 1790675452`, và có thêm **`Retry-After: 2`** ngay sau Reset. ETag của 429 là `W/"58-vRWdQ17SMMwHjMYtIEmCDfqKueU"`.

### 5.3 TokenBucket `popular` [HTTP + CODE]

- **Cấu hình:** `capacity=30`, `rate=0.5`/s (`throttler.config.ts:35-38`); env `THROTTLER_POPULAR_RATE/CAP` không đặt trên dev. Hai tier trùng nhau; route public nên subject luôn là IP (`req.ip`, trust proxy 1: phần tử phải nhất của XFF).
- **Redis:** `HGETALL tb:popular:10.77.44.1` = `tokens 29 updated 1790675448658`; `PTTL ≈ 120000` (`ceil(30/0.5·1000·2)`). `tokens` là số thực (`22.172499999999996`).
- **30 request liên tiếp** (≈ 2 ms/request): `Remaining` giảm 29→0.
  - Request thứ 30 có `Remaining: 0` nhưng **không** có `Retry-After`, vì request đó được phép và `resetMs = 0`.
  - Request thứ 31 ra 429, `Retry-After: 2`. Log `throttler_deny … "reset_ms":1903`, nên `ceil(1.903) = 2`.
  - Sau 2,2 s: 200, `Remaining: 0` (token ≈ 1,15 trừ 1).
- **Dạng message:** `Retry after <ceil(resetMs/1000)>s.`, với `resetMs = ceil((1 − tokens)/0.5·1000)` thuộc (0, 2000], nên chỉ có thể là `1s.` hoặc `2s.`.
- **`X-RateLimit-Reset`:** khi được phép là `ceil(Date.now()/1000)` (giây hiện tại làm tròn lên); khi bị chặn là `ceil((now+resetMs)/1000)` (`token-bucket.guard.ts:85-93`).
- **Golden:** `x-ratelimit-remaining`, `x-ratelimit-reset` và `retry-after` đã nằm trong VOLATILE của `capture-golden.sh:199-208`. `x-ratelimit-limit: 30` **được so**, nên Go phải có TokenBucket trước golden popular.

## 6. Chạy trên Go: sqlc thử [đã chạy `sqlc generate` v1.31.1 trong scratchpad]

`db/query/search/search_popular.sql` (`-- name: ListPopularQueries :many` + câu nguyên văn) sinh ra:
- `type ListPopularQueriesRow struct { Query string; SearchCount int32 }`;
- `var items []ListPopularQueriesRow`: **0 dòng thì trả nil slice**. Qua `json.Marshal` sẽ thành `null`. Nếu giá trị này rơi vào key v1, Nest trả 500 (ca E).

## 7. Đề xuất thiết kế Go

**Vị trí** (ADR-004 §4, §5; `db/ownership.yaml`):
- `search.search_log` có `owner: search`, một context một module. Vậy module nằm ở `internal/search/` (**không** phải `search/popular`), với các file `handler_popular.go`, `service_popular.go`, `store.go`, `dto.go`, `module.go`.
- Query tĩnh ở `db/query/search/search_popular.sql`: `moduleCuaFileQuery` cho module `search`, chủ đề `popular`.
- Thêm mục `sqlc.yaml` → `internal/search/internal/searchdb`, **cùng commit** với query đầu tiên.
- Dùng **sqlc, không `store_dynamic`**: câu tĩnh, không gặp điều kiện nào của §7.1.
- Thêm `internal/search` vào `mirrorDuocImport` (`test/arch/policy_test.go`).
- Thêm builder `Keys.SearchPopular()` vào `internal/platform/redis/keys.go` (nơi duy nhất được ghép key).

**Đồng hồ:**
- Câu popular giữ nguyên `NOW()` (đồng hồ PG), không truyền tham số thời gian từ Go. Luật 7 chỉ cấm `time.Now()` trong code Go, không chạm vào đây.
- Đề xuất thêm vào `pg.SelfTest`: `current_setting('TimeZone')` phải bằng `UTC`, cùng giá trị mà Prisma thấy. Nếu không, cửa sổ lệch theo offset mà không có lỗi nào báo.
- Cho lát `/search` (ghi log): `created_at = clock.NowUTC().Truncate(time.Millisecond)`, khớp Prisma. `now` của TokenBucket lấy `clock.NowUTC().UnixMilli()`.

**Service** (port 1:1, Rổ 2):
```go
func (s *service) Popular(ctx context.Context) ([]PopularItem, error) {
    if mirror.Is(ctx) { // S4: không đọc, không ghi, không lock
        rows, err := s.store.ListPopular(ctx) // nil → []
        if err != nil { log + metric; return []PopularItem{}, nil } // S15
        return rows, nil
    }
    if v, ok, err := s.docCache(ctx); err != nil { return nil, err } else if ok && len(v) > 0 { return v, nil } // GET lỗi → 500
    s.refresh(ctx) // SQL → SET EX 3600 (không bao giờ ghi null); mọi lỗi: log + metric, nuốt
    v, _, err := s.docCache(ctx) // GET lần hai, như Nest; lỗi → 500
    if err != nil { return nil, err }
    return v, nil // hỏng/vắng → []
}
```

- `docCache` phân biệt `redis.Nil` (vắng) với lỗi thật (500).
- Giá trị JSON `null` → trả lỗi (500), port đúng ca E; hoặc đăng ký sai khác.
- Mảng lạ (`[1,2]`) Nest trả nguyên văn còn Go coi là hỏng: chỉ xảy ra khi có người ghi rác, nên đăng ký sai khác thay vì port.
- Handler: bỏ qua query, `httpx.WriteOK(w, popularResp{Items: items}, "")` với `items` khác nil.
- Guard: `Public()` + TokenBucket `popular` (nền của mảng hạ tầng). Không đặt timeout: câu tĩnh, không thuộc S30.
- Singleflight: không thêm, để giữ 1:1. Nếu thêm thì không đổi hợp đồng.

**Test:**
1. **Unit service:** các ca A–L của `probe-popular.out` với store/Redis giả. Kỳ vọng lấy nguyên từ probe: chuỗi lệnh GET/SET/GET, `[]` → refresh mỗi lần, SET lỗi → `[]`, DB lỗi → `[]` không SET, GET lỗi → lỗi.
2. **Unit handler:** byte rỗng = `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}`; byte có dữ liệu = `app-offline.out` ca 1 và 8 (ID-009 cho `<>&`/U+2028).
3. **Integration store** trên DB CI:
   - `schema.sql` chỉ có partition 05/06, nên test phải tự tạo partition `DEFAULT` (DDL trong `_test.go` được miễn L6-sql).
   - Dòng tương đối theo `now()`: `result_count = 0` (bị loại), `now() − 7 ngày ± 1 s`, biến thể hoa/thường và khoảng trắng, hơn 20 query có tie.
   - So kết quả Go với câu Nest nguyên văn (chép từ `search-popular.service.ts`) trên cùng DB, dưới 2 plan (mặc định và `enable_hashagg=off`).
   - Kiểm `TimeZone`.
4. **Golden** (chỉ trạng thái rỗng):
   - `search-popular`, `-head`, `-gach-cuoi`, `-query-la`, fixture `search.search_log`.
   - Script chụp phải chặn khi `search_log` có dòng trong cửa sổ hay key v1 khác `[]`/vắng.
   - Nên chụp **trước 2026-10-01T00:00Z**.
5. **routes.yaml:** `unordered: [{path: data.items, by: [searchCount]}]` (xem câu hỏi về S31). **trafficgen:** 20 XFF × bucket 30, nhịp ≤ 0,5 request/s mỗi IP; nếu không, Nest trả 429 và các cặp rơi vào `skip_429`.

## 8. Nguồn danh sách popular cho Go-suggest và thứ tự cắt (xung đột §13)

**Tiêu chí:**
- T1: sau khi cắt, suggest khớp Nest, kể cả cửa sổ cron 02:00–03:00 ICT.
- T2: an toàn khi rollback một route.
- T3: bán kính nổ khi Go ghi sai.
- T4: tín hiệu shadow của suggest.
- T5: khớp S4.
- T6: công.

| Phương án | T1 | T2 | T3 | T4 | T5 | T6 |
|---|---|---|---|---|---|---|
| **A. Danh sách popular dùng chung key v1.** Go-popular (sau cắt) đọc/ghi v1 đúng định dạng (`[{query, searchCount}]`, `[]` khi rỗng). Go-suggest đọc v1 chỉ-đọc, **kể cả khi mirror**, vì đây là dữ liệu vào, không phải cache của suggest | cao: cùng nguồn, cron Nest vẫn ghi v1 | cao | trung bình: Go ghi `null` thì Nest 500 (ca E), chặn bằng test nil→[] (§6) | cao: hai bên đọc cùng danh sách | trái chữ S4, cần ngoại lệ | thấp |
| B. v2 cho popular (`search:v2:popular:top20`), buộc cắt popular trước, Go-suggest đọc v2 | trung bình: Go không có cron nên v2 chỉ được ghi khi có GET `/popular`, mà FE chỉ gọi ở empty-state | thấp: rollback popular thì Nest ghi v1, Go-suggest đọc v2 cũ | không có | thấp: Nest-suggest đọc v1, Go đọc v2 | khớp | thấp–trung bình |
| C. v2, Go-suggest đọc v2 rồi rơi về v1 khi v2 vắng | trung bình–cao | trung bình | không có | trung bình | khớp phần ghi | trung bình, thêm nhánh Nest không có |

**Khuyến nghị A**, kèm thứ tự **suggest → popular → search** (giữ nguyên §13):
- suggest cắt trước chỉ **đọc** v1 do Nest ghi;
- khi cắt popular, người ghi đổi sang Go nhưng cùng định dạng, nên Nest chỉ đọc byte do Go ghi khi rollback;
- search cắt cuối.

Nếu chọn B thì thứ tự bắt buộc là popular → suggest, và shadow suggest phải chấp nhận lệch `suggestions`.

Với cả hai phương án: sau khi tắt Nest, cron 02:00 không còn, nên cần job Go (platform/jobs, SP4) hoặc đăng ký sai khác.

## 9. Việc mang theo ngoài lát 1d

- **Tạo và xoá partition hằng tháng** là việc của module `search`. Spec gốc §7.1 (điều kiện 3) định đặt DDL `CREATE/DROP … PARTITION OF` ở `store_dynamic.go`, nhưng luật `L6-sql` (ADR-004 §5, từ 1c.1) cấm hằng mở đầu bằng `CREATE`/`DROP` trong SQL động. Hai điều này đang mâu thuẫn. Phải có lời giải trước khi tắt Nest; nếu không, INSERT của Go-`/search` lỗi từ tháng kế tiếp.
- **CI integration:** `db/schema.sql` chỉ có partition 05/06, nên mọi test INSERT hay đọc `search_log` theo `now()` phải tự tạo partition.

## Kết quả phản biện (Mảng Popular: GET /search/popular)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| P1 | GET /search/popular không có DTO query: mọi query string (limit, window, foo, __proto__, %FF, a[b]) bị bỏ qua và ra 200 cùng thân. Route không có 400 nào, nên không có ma trận msg[0]. | có | **BỊ BÁC** — xem bản sửa |
| P2 | Nguồn dữ liệu là một câu tĩnh, params []: SELECT query, COUNT(*)::int AS "searchCount" FROM search.search_log WHERE created_at > NOW() - INTERVAL '7 days' AND result_count > 0 GROUP BY query ORDER BY COUNT(*) DESC LIMIT 20. Cửa sổ dùng NOW() của Postgres so với cột timestamp không múi giờ, nên Postgres đổi kiểu cột theo TimeZone của phiên. Câu không có tie-break, và tập phần tử ở biên LIMIT phụ thuộc plan. | có | đứng vững |
| P3 | Trên DB dev, popular luôn trả {items:[]}. search.search_log có 0 dòng, n_tup_ins = 0, chỉ có partition 2026_05 và 2026_06 (không DEFAULT), và cả hai bị cắt khỏi plan. Mọi INSERT của Nest hiện lỗi 'no partition of relation "search_log" found for row' rồi bị nuốt. | có | đứng vững |
| P4 | Nếu tiến trình Nest còn sống, cron partition sẽ chạy lần tới lúc 2026-09-30T18:00:00Z (01:00 ICT ngày 1/10): CREATE search_log_2026_10 và DROP cả 2026_05 lẫn 2026_06. Từ 2026-10-01T00:00Z, INSERT của /search thành công, nên popular và suggest trên dev bắt đầu có dữ liệu không kiểm soát, cache 1 giờ. Partition 2026_09 không bao giờ được tạo. | có | **BỊ BÁC** — xem bản sửa |
| P5 | Cache: key search:popular:v1:top20, SET JSON.stringify(rows) EX 3600, không lock, không bao giờ ghi null. Giá trị '[]' bị coi như miss, nên mỗi request 200 (kể cả HEAD) chạy lại aggregate rồi SET. Danh sách khác rỗng được phục vụ nguyên văn tới 3600 s mà không đọc DB. Nhánh lỗi: DB lỗi ra 200 [] (không SET); SET lỗi ra 200 [] dù DB có dòng; GET lỗi ra 500; cache 'null' ra 500. | có | đứng vững |
| P6 | Hợp đồng 200: {"success":true,"data":{"items":[...]},"msg":"Thao tác thành công"}. Mỗi item có key theo thứ tự query (string) rồi searchCount (JSON number nguyên), tối đa 20 item. Thân rỗng dài 67 B, ETag W/"43-WwfzUPnfULvDm2D/Js5tGudjmJI". HEAD ra 200 thân rỗng (vẫn tiêu token, vẫn chạy SQL). '/' cuối ra 200. /Popular ra 200. Path có '//' ra 404 'Cannot GET <url>'. | có | chưa phản biện |
| P7 | TokenBucket popular: sức chứa 30, nạp 0,5 token/s, key tb:popular:<ip> dùng chung cho mọi biến thể path, PEXPIRE 120000. Mọi response qua được TB có X-RateLimit-Limit/Remaining/Reset. 429 có thân 'Rate limit exceeded for 'popular'. Retry after 2s.' và header Retry-After: 2. Request thứ 30 có Remaining 0 nhưng không có Retry-After. HEAD 429 có thân rỗng. | có | chưa phản biện |
| P8 | Prisma tự gửi created_at của search_log, lấy từ đồng hồ Node, dạng UTC 'YYYY-MM-DD HH:MM:SS.mmm' (độ chính xác ms), không dùng DEFAULT now() của DB. user_id và session_id là null, filters_hash là 32 hex đầu của sha256, source là 'search-bar'. | có | chưa phản biện |
| P9 | sqlc v1.31.1 sinh ListPopularQueriesRow{Query string; SearchCount int32}, và trả nil slice khi 0 dòng. Go phải đổi nil thành [] trước khi marshal. Nếu không, response là {"items":null}, và nếu giá trị đó được ghi vào key v1 thì Nest trả 500 (ca 'null'). | có | chưa phản biện |
| P10 | Module Go là internal/search (context một module, chủ của search.search_log). Query nằm ở db/query/search/search_popular.sql, sqlc sinh vào internal/search/internal/searchdb. Phải thêm internal/search vào mirrorDuocImport. Dùng sqlc chứ không store_dynamic. | không | chưa phản biện |
| P11 | Spec có chỗ tự mâu thuẫn. S6 ghi 'differ so multiset cho … popular', và chữ 'popular' đó lấy từ KS-R13, trỏ tới search-popular.service.ts:54-56 (tức /search/popular). Nhưng S31 ghi '(thay phần "popular" của S6)' khi nói về listing. Vì vậy yêu cầu unordered cho /search/popular hiện không rõ. | không | chưa phản biện |
| P12 | Spec gốc §7.1 (điều kiện 3) định đặt DDL partition (CREATE/DROP … PARTITION OF) ở store_dynamic.go, nhưng luật L6-sql cấm hằng mở đầu bằng CREATE/DROP trong SQL động. Hiện Go chưa có đường hợp lệ nào để port việc tạo và xoá partition. | không | chưa phản biện |

**Bản sửa P1:**

Phần lõi của P1 đúng, nhưng hai vế tuyệt đối thì sai.

ĐÚNG (đã probe thật):
- GET /search/popular không có DTO query. `getPopular()` không nhận tham số nào (search.controller.ts:64-69), nên ValidationPipe toàn cục (main.ts:62-68) không có gì để kiểm và không có ma trận msg[0].
- Mọi query string mà HTTP parser của Node nhận được đều bị bỏ qua: 200, cùng thân 67 B `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}`, cùng ETag `W/"43-WwfzUPnfULvDm2D/Js5tGudjmJI"`. Đã thử: ASCII; escape sai cú pháp như `%zz` hay `%E0%A4%A`; `__proto__[x]`, `constructor[prototype][y]`, `a[b][c]…`; key rỗng; 2000 tham số (URL 14 912 byte).
- Query không đổi key giới hạn tốc độ. TokenBucket dùng `tb:popular:<req.ip>` (token-bucket.guard.ts:40-41), RateLimitGuard dùng `rate_limit:<ip>:<request.path>` (rate-limit.guard.ts:27,41).

SAI ở "mọi query string → 200" và "route không có 400 nào":
(1) Byte ≥0x80 thô (không percent-encode) trong query, ví dụ `?q=\xc3\xa9` hay `?z=\xff`: llhttp của Node trả `HTTP/1.1 400 Bad Request`, chỉ kèm `Connection: close`, thân 0 byte, không envelope. Đây là ID-010; với popular, Go bỏ qua query nên sẽ ra 200, lệch Nest ngay cả khi đi qua proxy.
(2) Request line cộng header dài hơn 16 KiB, ví dụ `?foo=` + 17000 ký tự: `HTTP/1.1 431 Request Header Fields Too Large`, thân rỗng (ID-016).
(3) GET kèm thân `Content-Type: application/json` hỏng: body-parser toàn cục của Nest trả 400 envelope `{"success":false,"data":null,"msg":"Expected property name or '}' in JSON at position 1 (line 1 column 2)"}`. Message là của SyntaxError V8, đưa nguyên văn chứ không lấy msg[0]. Response có CORS và helmet, KHÔNG có X-Correlation-ID, KHÔNG có X-RateLimit-*, và không tiêu token TokenBucket.
(4) Các lỗi body-parser không phải SyntaxError đều thành 500 envelope `{"success":false,"data":null,"msg":"Internal server error"}`: charset không hỗ trợ (koi8-r), `Content-Encoding: gzip` với dữ liệu rác, thân JSON trên 100 kB.
Thân JSON hợp lệ, thân urlencoded, hay charset=utf-7 với `{}` thì bị bỏ qua và ra 200 cùng thân.

Hệ quả cho Go: proxy chép thân GET sang cả Nest lẫn Go (internal/proxy/proxy.go:381-419). Go bỏ qua thân và query nên ở ca (1), (3), (4) sẽ ra 200. Ca (3) và (4) chưa được đăng ký trong docs/intentional-diffs.md, và cũng áp cho mọi route GET đã cắt.

<details><summary>Bằng chứng phản biện P1</summary>

SUY TỪ CODE:
- /home/ddevtk/code/flash-sale/backend/src/modules/search/controllers/search.controller.ts:64-69: `@Get('popular') @TokenBucket({ name: 'popular' }) async getPopular(): Promise<...> { return { items: await this.popular.getPopular() }; }`. Không có @Query hay @Req.
- search-popular.service.ts:94-100: đọc cache `search:popular:v1:top20` trước, trượt cache mới refresh. Không dùng tham số nào.
- main.ts:62-68: ValidationPipe toàn cục (whitelist, forbidNonWhitelisted), không áp vào handler không có tham số.
- token-bucket.guard.ts:40-41 và rate-limit.guard.ts:27,41: key không chứa query.
- body-parser được đăng ký toàn cục: @nestjs/platform-express 11.1.19 adapters/express-adapter.js:188-199 (express.json và express.urlencoded, extended). Express 5.2.1.
- @nestjs/core router/routes-resolver.js:84-99: `mapExternalException` đổi SyntaxError/URIError thành BadRequestException(err.message). Lỗi khác giữ nguyên, rơi vào HttpExceptionFilter @Catch() (common/filters/http-exception.filter.ts), không phải HttpException nên ra 500 'Internal server error'.

ĐÃ PROBE THẬT (Nest :8100, XFF 10.77.61.1). Script ở scratchpad/ks1d/popular/skeptic-p1/{probe.py,probe2.py,probe3.py}, output ở {probe.out,probe2.out,probe3.out}:
[1] GET /api/v1/search/popular → 200, X-RateLimit-Limit 30, Remaining 29, Content-Length 67, ETag W/"43-WwfzUPnfULvDm2D/Js5tGudjmJI", thân `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}`
[2] ?foo=1 → 200, same-as-nen: True
[3] ?__proto__[x]=1&constructor[prototype][y]=2&a[][]=1&a[b][c][d][e][f][g]=1&%=&%zz=1&x=%E0%A4%A&=v&limit=-1&window=abc → 200, same-as-nen: True
[4] 2000 tham số k0..k1999 (URL 14912 byte) → 200, same-as-nen: True
[5] HEAD ?foo=1 → 200, thân 0 B, Content-Length 67
[6] RAW `GET /api/v1/search/popular?q=\xc3\xa9 HTTP/1.1` → `HTTP/1.1 400 Bad Request`, [Connection: close], BODY 0 B
[7] RAW `?z=\xff` → `HTTP/1.1 400 Bad Request`, BODY 0 B
[8] RAW `?foo=`+'a'*17000 (17114 byte) → `HTTP/1.1 431 Request Header Fields Too Large`, BODY 0 B
[9] và [16] GET, Content-Type: application/json, thân `{` → 400. Thân 107 B `{"success":false,"data":null,"msg":"Expected property name or '}' in JSON at position 1 (line 1 column 2)"}`, ETag W/"6b-3jBo5/rYpghgUpcNqsB4j803K8M". Header đầy đủ: CORS, CSP/helmet, Content-Type, Content-Length, ETag, Date, Connection, Keep-Alive. KHÔNG có X-Correlation-ID, KHÔNG có X-RateLimit-*.
[10] thân JSON hợp lệ `{"limit":5,"window":"1d"}` → 200, same-as-nen: True
[11] charset=utf-7, thân `{}` → 200
[12] urlencoded `a[b]=1&__proto__=x` → 200, same-as-nen: True
[13] `Content-Type: application/json; charset=koi8-r`, thân `{}` → 500 `{"success":false,"data":null,"msg":"Internal server error"}`, ETag W/"3b-EzKeviubdDqT/L5SKWdL5pHrOdI"
[14] `Content-Encoding: gzip`, thân `notgzip` → 500, cùng thân
[15] thân JSON 110 kB → 500, cùng thân
- Các lỗi ở body-parser không tiêu token. `tb:popular:10.77.61.1` HGETALL sau [16] vẫn là `tokens 22.018… updated 1790676370632`, giữ nguyên từ [12].
- Ca (1) và (2) khớp đăng ký sẵn: ID-010 và ID-016 ở /home/ddevtk/code/flash-sale-golang/docs/intentional-diffs.md:21,27. grep 'Expected property name|entity.|Content-Encoding|thân lạ' trong docs/, internal/, test/ không ra kết quả, tức ca body-parser chưa được đăng ký.
- Proxy chép thân sang cả hai phía: /home/ddevtk/code/flash-sale-golang/internal/proxy/proxy.go:381-419 (io.ReadAll(r.Body), sau đó gán r.Body và mirror.Body).

</details>

**Bản sửa P4:**

Phần lõi của P4 ĐÚNG: CronTime cho ra 2026-09-30T18:00Z; nếu cron chạy trong khoảng [2026-09-30T18:00Z, 2026-10-01T00:00Z) thì nó tạo search_log_2026_10 [2026-10-01, 2026-11-01) và DROP cả 2026_05 lẫn 2026_06; INSERT thành công từ 2026-10-01T00:00Z; partition 2026_09 không bao giờ được tạo. Tôi vẫn đánh refuted=true vì ba chỗ sai hoặc thiếu có hệ quả thật.

(1) Giờ chạy thật KHÔNG phải 18:00:00Z. Timer của cron là setTimeout của libuv, chạy trên đồng hồ monotonic, không đếm thời gian máy suspend. Mỗi lần máy suspend sau lần (re)start gần nhất của Nest (2026-09-28T18:37:09Z) đẩy lượt chạy trễ đúng bằng thời gian suspend đó. Máy đã suspend 1433,4 s sáng nay, nên nếu không suspend thêm và Nest không restart, cron dự kiến chạy khoảng 2026-09-30T18:23:53Z (chưa quan sát được, xem mục kiểm tối nay). Cron trễ thì vẫn chạy, không bị bỏ. Nếu tổng thời gian suspend tới lúc chạy ≥ khoảng 6 giờ (lượt chạy rơi sau 2026-10-01T00:00Z, ví dụ máy suspend qua đêm mà Nest vẫn sống), code tính theo tháng UTC mới nên tạo search_log_2026_11 thay vì 2026_10 (vẫn drop 05 và 06). Khi đó tháng 10 không có partition, INSERT tiếp tục lỗi "no partition of relation \"search_log\" found for row" suốt tháng 10, và chỉ thành công từ 2026-11-01T00:00Z. Nest restart (nest start --watch build lại khi sửa src) thì timer đặt lại theo giờ tường và độ trễ về 0. Nếu máy tắt lúc đó thì cron không chạy. Trên thực tế cron partition CHƯA TỪNG chạy: combined.log từ 2026-05-16 không có dòng nào của SearchLogPartitionService, và không có log ở cả 4 mốc cuối tháng trước.

(2) Giữa lúc cron chạy và 2026-10-01T00:00Z, INSERT vẫn lỗi. Lý do: Prisma tự sinh created_at phía client theo UTC ('2026-09-30 23:59:59.999'), không phụ thuộc biến TZ. Từ '2026-10-01 00:00:00' thì vào partition 2026_10. Bảng không có FK hay trigger, root là superuser.

(3) Câu "popular và suggest có dữ liệu, cache 1 giờ" không chính xác.
- **Popular:** chỉ đếm dòng có result_count > 0 trong 7 ngày (NOW() - 7 days). Kết quả khác rỗng được SET EX 3600. Kết quả rỗng cũng được SET "[]" EX 3600, nhưng getPopular coi "[]" là miss nên query lại DB ở mỗi request. Cron 19:00Z hằng ngày ghi đè cache.
- **Suggest:** chỉ trường `suggestions` phụ thuộc search_log. Trường `products` lấy từ ES nên đã có dữ liệu sẵn. `suggestions` chỉ đọc cache của popular (getCachedPopular, không tự làm mới), nên chỉ có dữ liệu sau khi key search:popular:v1:top20 khác rỗng, tức là sau một lần GET /search/popular hoặc cron 19:00Z. Lọc theo startsWith, tối đa 5. Cache riêng của suggest là 300 s (search:suggest:result:<q>, search:suggest:queries:<q>), không phải 1 giờ.

Ngoài ra, bằng chứng "cron popular 19:00Z chạy hằng ngày" bị nói quá. Trong log tháng 9 cron chỉ chạy 7 lần (12, 20, 22, 25, 26, 27, 28), vì máy thường tắt hoặc suspend ban đêm.

<details><summary>Bằng chứng phản biện P4</summary>

Ký hiệu: [CODE] = đọc code, [PROBE-OFFLINE] = chạy offline, [PG] / [REDIS] = đọc chỉ-đọc, [LOG] / [OS] = đọc log và hệ thống.

**Code và cấu hình**
- [CODE] search-log-partition.service.ts:25 `@Cron('0 1 1 * *', { timeZone: 'Asia/Ho_Chi_Minh' })`.
- :27-28: chạy ensure trước, drop sau.
- :33-35: target = Date.UTC(tháng UTC hiện tại + 1).
- :55-56 và :76-77: cutoff = now − 90 ngày; drop khi endOfPartition < cutoff.
- Không có controller hay onModuleInit nào gọi ensureNextMonthPartition (grep chỉ ra search.module.ts:20,50).
- ScheduleModule.forRoot() ở app.module.ts:84.
- dist/.../search-log-partition.service.js (mtime 01:37 ICT 29/9) khớp src.

**Lịch cron**
- [PROBE-OFFLINE] @nestjs/schedule 6.1.3, cron 4.4.0. `new CronTime('0 1 1 * *','Asia/Ho_Chi_Minh').sendAt(3)` → 2026-09-30T18:00:00.000Z, 2026-10-31T18:00:00.000Z, 2026-11-30T18:00:00.000Z.

**Probe partition với đồng hồ giả** (scratchpad/ks1d/popular/skeptic-p4/probe-partition.mjs → .out; Prisma 7 + adapter-pg thật trên pg.Pool giả, service dist thật)
- Ca A, new Date()=2026-09-30T18:00Z, SQL nguyên văn:
  - `CREATE TABLE IF NOT EXISTS "search"."search_log_2026_10" PARTITION OF "search"."search_log" FOR VALUES FROM ('2026-10-01') TO ('2026-11-01');`
  - SELECT pg_inherits…
  - `DROP TABLE IF EXISTS "search"."search_log_2026_05"`
  - `DROP TABLE IF EXISTS "search"."search_log_2026_06"`
  - Log: "Ensured partition search_log_2026_10 [2026-10-01, 2026-11-01)", "Dropped old partition search_log_2026_05", "Dropped old partition search_log_2026_06".
- Ca B (23:59:59.999Z): kết quả giống A.
- Ca C/D (2026-10-01T00:00Z / 01:00Z): `CREATE … "search_log_2026_11" … FROM ('2026-11-01') TO ('2026-12-01')`, vẫn drop 05 và 06.
- Ca F, INSERT `INSERT INTO "search"."search_log" (…,"created_at") VALUES ($1..$7)`: created_at = "2026-09-30 23:59:59.999" và "2026-10-01 00:00:00", giống nhau khi TZ không đặt (Intl=Asia/Saigon) và khi TZ=UTC.

**Cron trễ vì suspend**
- [PROBE-OFFLINE] probe-cron-late.js dùng cron 4.4.0 thật, cho giờ tường nhảy +6h30 trong lúc timer chưa tới hạn. Output: `armed; sendAt = 2026-09-30T18:00:00.000Z` → `onTick lúc wall = 2026-10-01T00:30:00.005Z → partition = search_log_2026_11`, `lần kế = 2026-10-31T18:00:00.000Z`.
- cron/dist/job.js:174-198: callbackWrapper có diff<0 thì fireOnTick, không bỏ. threshold chỉ áp khi start() với timeout âm.
- [OS] So đồng hồ: MONOTONIC=69806.1 s, BOOTTIME=71239.6 s, lệch 1433.4 s. Node `process.hrtime` (đồng hồ của libuv) = 69806.2 s so với /proc/uptime 71239.6 s, tức libuv không đếm thời gian suspend.
- journalctl: `Sep 29 07:49:31 … Performing sleep operation 'suspend'` → `08:13:25 … returned`, tức 00:49–01:13Z, xảy ra SAU khi Nest start. ps: PID 204375 `node --enable-source-maps …/dist/main` start Tue Sep 29 01:37:04 ICT, dưới `nest start --watch`. Log cuối "Starting Nest application..." lúc 2026-09-28T18:37:09.623Z.
- [LOG] Tiền lệ 19–20/9: Nest start 2026-09-19T09:26Z, máy suspend 16:19Z → 08:58Z hôm sau, process vẫn sống tới lúc tắt 09:11Z (log Amqp/Redis disconnect). Không có log "Refreshed … popular" nào lúc resume, khớp mô hình trễ theo monotonic: lẽ ra chạy khoảng 11:39Z.
- Kiểm tối nay: cron popular nên log khoảng 2026-09-29T19:23:53Z thay vì 19:00:00Z, nếu Nest không restart.

**Trạng thái DB dev** [PG]
- TimeZone=UTC.
- Chỉ có 2 partition: search_log_2026_05 `FOR VALUES FROM ('2026-05-01 00:00:00') TO ('2026-06-01 00:00:00')` và search_log_2026_06 `('2026-06-01 00:00:00') TO ('2026-07-01 00:00:00')`. Không có default partition.
- Khoá partition created_at là `timestamp(6) without time zone`, default now().
- Constraint duy nhất là PK (id, created_at); không FK, không trigger. root là superuser (rolsuper=t) và sở hữu các bảng.
- count(*) search.search_log = 0.

**Log** [LOG]
- 149 dòng "Failed to write search_log: no partition of relation \"search_log\" found for row", tất cả ngày 2026-09-29.
- 0 dòng SearchLogPartitionService trong combined.log hay error.log. Log trống 2026-06-09…09-11 và ở cả 4 mốc cuối tháng.
- "Refreshed 0 popular searches" lúc 19:00Z chỉ có ngày 09-12, 20, 22, 25, 26, 27, 28. Ngoài ra nhiều dòng vào 09-29T09/10 do cache miss khi gọi /popular.
- journalctl --list-boots: máy thường tắt khoảng 17h ICT và bật khoảng 8h ICT.

**Popular / suggest** [CODE]
- search-popular.service.ts:33-34: key 'search:popular:v1:top20', TTL 3600. :49-57: SQL `WHERE created_at > NOW() - INTERVAL '7 days' AND result_count > 0 … LIMIT 20`. :58: SET EX 3600 (cả khi rỗng). :94-99: `cached.length > 0` mới trả cache, không thì refresh.
- search-suggest.service.ts:41-45: cache payload 300 s. :93-94: getCachedPopular, rỗng thì trả []. :97-103: startsWith, slice(0,5), SET 300 s.
- search.service.ts:121-134: log cả khi cache hit.
- [REDIS] GET search:popular:v1:top20 = `[]`, TTL = 3546.

</details>

## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Q1. Nguồn danh sách popular cho Go-suggest, và key cache của popular sau khi cắt. Phương án: (A) dùng chung key v1 'search:popular:v1:top20' cho danh sách này (xin ngoại lệ S4); Go-popular ghi đúng định dạng [{query,searchCount}], rỗng thì '[]', không bao giờ null; Go-suggest đọc v1 chỉ-đọc, kể cả khi mirror. (B) key v2, buộc cắt popular trước suggest; Go-suggest đọc v2. (C) v2, Go-suggest rơi về v1 khi v2 vắng. Chấm theo 6 tiêu chí ở contract §8: khớp Nest, rollback, bán kính nổ, tín hiệu shadow, S4, công. Khuyến nghị A: cùng nguồn với cron 02:00 của Nest, rollback an toàn, và shadow suggest so trên cùng danh sách. Cái giá: trái chữ S4, và Nest trả 500 nếu Go ghi 'null'; rủi ro này chặn được bằng test nil→[].
- Q2. Thứ tự cắt. Với A: giữ suggest → popular → search (suggest chỉ đọc v1 do Nest ghi; khi cắt popular thì người ghi đổi sang Go nhưng cùng định dạng). Với B: bắt buộc popular → suggest → search. Khuyến nghị: giữ thứ tự §13 cùng phương án A.
- Q3. Dữ liệu dev cho popular. (a) Giữ search_log rỗng: shadow và golden chỉ chứng minh envelope rỗng; ca có dữ liệu chứng minh bằng integration test (câu Go so với câu Nest nguyên văn trên DB CI, tự tạo partition DEFAULT) và byte từ app Nest offline; popular được miễn ngưỡng '≥100 response items khác rỗng' của S28. (b) Cho phép tạo partition 2026_09/2026_10 trên dev (đúng DDL của SearchLogPartitionService) và seed dòng có tiền tố 5b1d…, created_at tương đối, chạy lại trước mỗi phiên; phiên popular phải tách khỏi traffic /search trên Nest, vì INSERT mới cộng cache 1 giờ gây diff. (c) Để cron của Nest tự tạo 2026_10 lúc 2026-09-30T18:00Z và để traffic tự lấp (không kiểm soát). Khuyến nghị (a) cho lát 1d; nếu cần bằng chứng sống thì (b).
- Q4. Cron partition của Nest sẽ tự sửa DB dev lúc 2026-09-30T18:00Z: tạo 2026_10, xoá 2026_05 và 2026_06. Sau 2026-10-01T00:00Z, search_log bắt đầu có dòng từ mọi GET /search (probe của agent, trafficgen), nên popular, suggest và golden hết tất định. Anh/chị chọn: (a) chụp golden popular/suggest trước 2026-10-01T00:00Z, và script chụp tự chặn khi search_log có dòng trong cửa sổ; (b) chấp nhận và chụp sau, kèm điều kiện dọn dữ liệu. Khuyến nghị (a).
- Q5. Xác nhận /search/popular vẫn khai `unordered: [{path: data.items, by: [searchCount]}]` trong routes.yaml. S31 có vẻ đã vô tình bỏ 'popular' của S6, vốn trỏ tới search-popular.service.ts:54-56. Lưu ý: unordered chỉ gỡ đảo thứ tự trong nhóm cùng count; lệch TẬP ở biên LIMIT 20 (phụ thuộc plan, đã demo) vẫn ra diff. Khuyến nghị: có, cộng integration test chạy dưới 2 plan.
- Q6. Port nguyên các hành vi 'lỗi' của Nest (Rổ 2)? Gồm: (i) '[]' trong cache coi như miss, nên refresh mỗi request, không lock; (ii) SET lỗi thì trả [] dù DB có dòng (do GET lần hai); (iii) cache 'null' ra 500; (iv) cache là mảng lạ thì trả nguyên văn. Khuyến nghị: port (i)–(iii) vì rẻ và quan sát được; không port (iv), đăng ký sai khác vì chỉ xảy ra khi có người ghi rác vào key.
- Q7. Việc tạo và xoá partition hằng tháng khi không còn Nest. Luật L6-sql cấm DDL trong store_dynamic.go, trong khi spec gốc §7.1 (điều kiện 3) định đặt DDL ở đó. Ngoài lát 1d, nhưng cần ghi vào §14 và chọn nơi xử lý (SP4 platform/jobs? hàm PL/pgSQL qua migration Nest?) trước khi tắt Nest. Nếu không, INSERT của Go-/search lỗi từ tháng kế tiếp. Khuyến nghị: đăng ký ngay trong addendum 1d, quyết ở SP4.

## Rủi ro

- Popular trên dev rỗng vì thiếu partition, nên shadow và golden chỉ chứng minh envelope `{items:[]}`. Ngữ nghĩa cửa sổ, lọc, GROUP BY và thứ tự chỉ được kiểm bằng integration test và PROBE offline, chưa bao giờ qua HTTP thật với dữ liệu.
- Mốc 2026-09-30T18:00Z: cron của Nest tạo 2026_10 và xoá 05/06 trên dev. Từ 2026-10-01T00:00Z, search_log có dòng từ traffic /search của mọi agent và trafficgen. Cache v1 giữ danh sách khác rỗng 1 giờ, trong khi Go-mirror chạy SQL mới, nên diff `searchCount`, thứ tự và tập phần tử xuất hiện không theo quy luật. Golden chụp sau mốc này có thể ghi items không suy ra được từ fixture, và hết hạn sau 7 ngày.
- Tập phần tử ở biên LIMIT 20 khi có tie phụ thuộc plan (đã demo HashAggregate khác GroupAggregate). Nếu plan của lượt Nest (bản ghi cache) khác lượt Go, differ báo lệch phần tử, và `unordered by` không gỡ được.
- Cửa sổ 7 ngày phụ thuộc TimeZone của phiên (`timestamp > timestamptz`). Nếu pool pgx của Go hay PgBouncer môi trường thật đặt TimeZone khác UTC, cửa sổ lệch theo offset (7 giờ nếu là ICT) mà không có lỗi. Hiện pg.SelfTest không kiểm điều này.
- sqlc trả nil slice khi 0 dòng. Quên đổi sang [] thì response là `{"items":null}`. Nếu giá trị đó được ghi vào key v1 (phương án A), Nest-popular và Nest-suggest trả 500 cho người dùng thật (đã tái tạo offline).
- Key v1 hiện được nhiều agent khảo sát cùng ghi (qua Nest), và cron 02:00 ICT ghi đè. Trạng thái cache lúc chụp golden hay chạy phiên shadow không do một người kiểm soát.
- TokenBucket popular chỉ cho 30 request/IP rồi 0,5 request/s. trafficgen dồn popular vào ít XFF sẽ khiến Nest trả 429 (S3: Go bỏ TB khi mirror), cặp rơi vào skip_429, và khó đạt ngưỡng. Golden với `x-ratelimit-limit: 30` đòi Go có TB trước.
- Nest trả nguyên văn mảng trong cache (giữ shape và thứ tự key của người ghi). Nếu Go decode có kiểu rồi marshal lại, response lệch khi cache chứa shape khác. Hiện chỉ Nest ghi key này, nên rủi ro thấp; tăng lên nếu có người ghi thứ ba.
- Stampede: Nest không có lock. Khi danh sách rỗng, mọi request đều chạy aggregate. Với dữ liệu 7 ngày lớn ở môi trường thật, lúc key hết hạn nhiều request đồng thời cùng quét search_log. Go port 1:1 cũng thừa hưởng điều này (singleflight là tối ưu tuỳ chọn, không đổi hợp đồng).
- Chưa có đường hợp lệ để Go tạo và xoá partition (mâu thuẫn L6-sql với spec gốc §7.1 điều kiện 3). Sau khi tắt Nest, INSERT search_log của Go sẽ lỗi từ tháng kế tiếp, và popular dần về rỗng.
- Trong lúc khảo sát có agent khác (XFF 10.199.0.1) cũng gọi /search/popular, /search và /search/suggest trên Nest. Vì vậy số dòng log và trạng thái key v1 không hoàn toàn do tôi. Tôi đã tách bucket bằng XFF 10.77.44.x và đối chiếu số log theo cửa sổ thời gian của probe.

## Tác dụng phụ của lượt khảo sát

HTTP tới Nest: 44 request (42 GET, 2 HEAD) gửi từ localhost, không login, không Authorization thật (một request mang `Bearer abc` rác). XFF 10.77.44.1 (10 request) và 10.77.44.2 (34 request), trong 2026-09-29T09:50:48.622Z–09:50:51.495Z. Kết quả: 39 × 200, 2 × 404 (`//`), 3 × 429 (TokenBucket, gồm 1 HEAD).

Redis dev (Nest ghi thay tôi, tôi chỉ dùng lệnh đọc GET/TTL/PTTL/EXISTS/TYPE/HGETALL/SCAN):
- 6 key do request của tôi tạo: tb:popular:10.77.44.1, tb:popular:10.77.44.2, rate_limit:10.77.44.1:/api/v1/search/popular, …/popular/, …/Popular, rate_limit:10.77.44.2:/api/v1/search/popular. Quét lại lúc 09:57:03Z: không còn key nào khớp *10.77.44*, tất cả đã hết TTL.
- Key dùng chung search:popular:v1:top20 được Nest SET '[]' EX 3600 39 lần (lúc bắt đầu, key chưa tồn tại). Lúc 09:57:03Z key còn '[]' với TTL 3346, do request của agent khác (10.199.0.1) ghi lại sau tôi.

Postgres dev:
- Nest chạy 39 lần câu aggregate chỉ đọc.
- search.search_log vẫn 0 dòng trước và sau; n_tup_ins vẫn 0 trên cha, 2026_05 và 2026_06.
- Route popular không INSERT gì.
- Mọi câu psql của tôi chạy với default_transaction_read_only=on + BEGIN READ ONLY: SELECT, EXPLAIN không ANALYZE, SET LOCAL TimeZone/enable_hashagg trong transaction chỉ đọc, một SHOW timezone.

Log của Nest (combined.log): thêm 39 dòng info 'Refreshed 0 popular searches', 38+1 dòng 'HTTP Request' status 200, và 3 dòng warn throttler_deny có key tb:popular:10.77.44.2. Tôi không sửa file nào của Nest.

Offline:
- probe-popular.mjs và app-offline.mjs dùng pg.Pool giả (connect() luôn từ chối) và Redis giả trong bộ nhớ. App offline chỉ listen 127.0.0.1 cổng ngẫu nhiên rồi đóng. Không nối Postgres/Redis/ES thật.
- sqlc generate chạy trên bản sao schema.sql trong scratchpad.

Không login, không POST/PUT/PATCH/DELETE, không đụng ES, không khởi động hay dừng container/Nest, không sửa repo Nest hay Go, không commit, không push, không dispatch subagent. Mọi file chỉ nằm trong scratchpad ks1d/popular/.

Lưu ý: một lệnh `ps` in ra dòng lệnh của các tiến trình MCP không liên quan, có chứa chuỗi kết nối kèm mật khẩu. Tôi không chép chuỗi đó vào báo cáo hay file nào.

---

# Mảng Search: GET /search

# Khảo sát lát 1d: `GET /api/v1/search` (nhánh ES, nhánh FTS, cache, search_log)

**Nhãn bằng chứng.**
- **[HTTP]**: gọi Nest thật ở `:8100`, không token, XFF `10.213.0.1`–`.4`.
- **[OFFLINE-NEST]**: chạy chính `dist` của Nest (ValidationPipe, SearchService, SearchCacheService, SearchLogService) với ES client giả. Client giả chụp body rồi chuyển tiếp **chỉ đọc** `POST /products/_search` sang ES dev. Redis và Prisma cũng giả. File `$KS/harness.cjs`.
- **[PRISMA]**: Prisma 7.8.0 + adapter-pg 7.8.0 thật trên `pg.Pool` giả, `connect()` bị cấm (`$KS/prisma_probe.cjs`).
- **[ES]**: gọi ES dev chỉ đọc (`_search`, `_count`, `_analyze`, `_mapping`, `_settings`, `_cat`).
- **[PG]**: psql chỉ đọc (`BEGIN READ ONLY`, có PREPARE/EXECUTE SELECT).
- **[REDIS]**: `TTL`/`SCAN` chỉ đọc.
- **[CODE]**: suy từ mã, chưa chạy.
- **Đường dẫn:** `BE/` = `/home/ddevtk/code/flash-sale/backend/src/modules/search/`; `$KS` = `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/ks1d/search`.

**Độ tin của harness offline:** 48/48 response HTTP thật trùng **từng byte** với output của harness cho cùng query (gồm 1 ca 400). Nhờ đó, mọi body ES và response ghi dưới đây vừa là thứ Nest thật gửi/trả, vừa chạy lại được mà không đụng Nest.

## 0. Điểm MỚI so với spec §13 và khảo sát cũ

1. **"Relevance" trên dev suy biến thành thứ tự `productId ASC`.** Thân `function_score` gồm `score_mode: sum` và `boost_mode: multiply`. Hàm `soldCount` cho `log1p(0.1·0) = 0`. Hàm `avgRating` cho `0.5·0 = 0`: index ghi `avgRating: 0` cho view NULL (`search-document.ts` `toNumber` fallback 0), nên `missing: 3.5` không bao giờ áp. Không có flash sale. Tổng hàm bằng 0, nhân vào ⇒ `_score = 0` với mọi doc, trừ doc có rating. Ví dụ `q=soap`: mọi hit `_score=0`, `sort=[0,"<id>"]`; `…0205` có score 38.461403. [ES][HTTP]
2. **FTS chạy khi có BẤT KỲ lỗi nào từ ES**, không chỉ khi ES sập: cursor sai dạng (`[1]`, `[]`, `[null,…]`, `[1e400,…]`), `limit>10000`, `minPrice/maxPrice ≥ 2^63`. Client tự gây ra được, và mỗi lần như vậy tính 1 failure cho breaker `es-search`. [HTTP F1–F3][ES]
3. **FTS không unaccent phía truy vấn**, trong khi `search_vector` đã unaccent ⇒ truy vấn có dấu ra 0 dòng ở FTS. ES có `icu_folding` nên vẫn khớp. Ví dụ `sản phẩm`: ES 53 hit, FTS 0 item. [HTTP F3][PG]
4. **Khoá cache** đã tái tạo và kiểm trên Redis: hash của **cả 10 key** của instance DTO (field khai kiểu ES2023, kể cả `undefined`, cộng giá trị mặc định `sort`/`limit`). [REDIS]
5. **Prisma TỰ GỬI `created_at`** cho `search_log`, lấy từ đồng hồ app, UTC, độ chính xác ms. Đây là câu hỏi còn mở của khảo sát cũ §7. [PRISMA]
6. **Lớp ký tự của `q`:**
   - `\s` của JS gồm cả U+3000, NBSP, U+FEFF và `\v`; `\s` của RE2 thì không.
   - Node 24.15 dùng Unicode 17.0, Go 1.25 dùng Unicode 15.0: **9661 code point** Nest nhận mà `\p{L}\p{N}` của Go từ chối.
   - [OFFLINE][Go chạy tạm trong `$KS/gocls`]
7. **`MaxLength` đếm theo `validator.isLength`**: `len(UTF-16) − số cặp surrogate − số cặp (ký tự không phải VS + FE0E/FE0F)`. `jsquery` chưa có hàm này. [OFFLINE]

## 1. Luồng

Thứ tự xử lý một request (guard chạy trước validate):

1. **Guard:**
   - `JwtAuthGuard` bỏ qua vì `@Public`.
   - `RateLimitGuard`: ZADD `rate_limit:<ip>:/api/v1/search`, 100/60s.
   - `TokenBucketGuard`: `tb:search:<ip>`, anon 60 + 1/s.
2. **ValidationPipe:** `{whitelist, forbidNonWhitelisted, transform}`.
3. **`SearchService.search`** (`BE/services/search.service.ts:70-147`):
   - Khoá cache: `search:result:${hashKey(dto)}` (`:72`).
   - `cache.getOrFetch(key, 60, fetcher)` (`:79-87`). Fetcher gọi `executeWithFallback`; kết quả `degraded` được đánh dấu `__noCache` nên không cache.
   - Metric và log `search.zero_result` / `search.executed` (`:92-116`).
   - `searchLog.log(...)` fire-and-forget, chạy cả khi cache hit (`:121-134`).
   - Lỗi thì ném tiếp ⇒ 500 (`:137-146`).
4. **`executeWithFallback`** (`:149-162`): `fireWithBreaker(dto)` (opossum `es-search`). Mọi lỗi đều dẫn tới: log warn `search.fallback_triggered`, tăng `esErrors`, rồi `fallback.search(dto)`.
5. **`searchViaElasticsearch`** (`:164-269`): xem §3 và §4.

## 2. DTO query và ma trận `msg[0]`

**Không có** `page`, không bật/tắt facet, không có `shop` (tên đúng là `shopId`). Phân trang bằng cursor. Nguồn: `BE/dto/search-query.dto.ts:3-68`, bản dịch `dist` tương ứng.

| Field (thứ tự khai) | Decorator (trên → dưới) | Mặc định của lớp | Ghi chú |
|---|---|---|---|
| `q` | `IsString`, `MaxLength(100)`, `Matches(/^[\p{L}\p{N}\s\-_.,]+$/u, 'Query contains unsupported characters')` | — | **Không** `@IsOptional`: thiếu `q` thì chạy đủ ba check |
| `category` | `IsOptional`, `IsString`, `MaxLength(64)` | — | không kiểm UUID |
| `minPrice`, `maxPrice` | `IsOptional`, `Type(Number)`, `IsInt`, `Min(0)` | — | không `@Max`: nhận tới 1e20, 1e21… |
| `rating` | `IsOptional`, `Type(Number)`, `IsInt`, `Min(1)` | — | không `@Max`: `rating=6` hợp lệ |
| `shopId` | `IsOptional`, `IsString`, `MaxLength(64)` | — | không kiểm UUID |
| `isFlashSale` | `IsOptional`, `Type(Boolean)`, `IsBoolean` | — | `Boolean('false') = true`; `''` ⇒ false |
| `sort` | `IsOptional`, `IsEnum` | `'relevance'` | relevance, sold, price_asc, price_desc, newest, rating |
| `cursor` | `IsOptional`, `IsString`, `MaxLength(500)` | — | |
| `limit` | `IsOptional`, `Type(Number)`, `IsInt`, `Min(1)` | `24` | **không `@Max`** |

**Thứ tự báo lỗi:**
- Lỗi whitelist (`property X should not exist`) đứng trước.
- Sau đó theo thứ tự khai field.
- Trong một field, decorator viết dưới báo trước.

**Ma trận `msg[0]`.** Cả 15 dòng dưới đã probe bằng [HTTP], khớp [OFFLINE]. Ma trận đủ 70 ca nằm ở `$KS/vmatrix.tsv`.

| Query | Status | `msg` |
|---|---|---|
| (thiếu q) / `q=` / `q=a!b` / `q=a&q=b` / NFD `sa%CC%89n` | 400 | `Query contains unsupported characters` |
| `q=`+101 ký tự | 400 | `q must be shorter than or equal to 100 characters` |
| `limit=0` / `limit=abc` / `limit=` | 400 | `limit must not be less than 1` |
| `limit=1.5` | 400 | `limit must be an integer number` |
| `sort=popular` / `sort=` / `sort=RELEVANCE` | 400 | `sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating` |
| `minPrice=-1` | 400 | `minPrice must not be less than 0` |
| `rating=4.5` | 400 | `rating must be an integer number` |
| `rating=0` / `rating=` | 400 | `rating must not be less than 1` |
| `foo=1` | 400 | `property foo should not exist` |
| `isFlashSale=true&isFlashSale=false` | 400 | `isFlashSale must be a boolean value` |
| `cursor=`+501 ký tự | 400 | `cursor must be shorter than or equal to 500 characters` |
| `category=`+65 ký tự | 400 | `category must be shorter than or equal to 64 characters` |
| `q=%E3%80%80` (U+3000) | **200** | hợp lệ vì `\s` của JS |

**Ép kiểu [OFFLINE].**
- `minPrice=` ⇒ 0, và filter `gte:0` **có** được áp.
- `minPrice=1e3` ⇒ 1000; `0x10` ⇒ 16; `%205` ⇒ 5; `Infinity` ⇒ lỗi IsInt.
- `limit=1e2` ⇒ 100; `limit=10001` ⇒ hợp lệ (xem §5).
- `q=+` ⇒ `" "`, hợp lệ. `q=%` và `q=%zz` ⇒ 400.
- `__proto__`, `constructor`, `toString` ⇒ bị bỏ im lặng, trả 200.

**Hệ quả cho Go (`jsquery`):**
- Cần field **bắt buộc**: vắng thì vẫn chạy check trên `undefined`.
- Cần `MaxLength` theo `validator.isLength` (`validator/lib/isLength.js:23-25`), đã đo: `'𝐀'×100` qua, `'a'+FE0F×70` trượt ở mức 64.
- Cần `Matches` với lớp viết tường minh: `[\p{L}\p{N}\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}\-_.,]`.

## 3. Elasticsearch: index, analyzer, body nguyên văn

**Index [ES].**
- ES 8.19.15, plugin `analysis-icu`.
- Alias `products` trỏ `products_v1_202609290942`: 1 shard, **0 replica**, `_count` = 50 007 (docs.count 360 964 gồm cả doc nested).
- Mapping `dynamic: strict`:
  - `name`: text, analyzer `vi_analyzer` = `icu_tokenizer` + `lowercase` + `icu_folding`; `search_analyzer` giống hệt; sub-field `autocomplete` (edge_ngram 2–20) và `raw`.
  - `description`: text `vi_analyzer`.
  - `minPrice`/`maxPrice`: **long**. `avgRating`: float. `reviewCount`/`soldCount`: integer.
  - `categoryPath`, `productId`, `shopId`, `status`, `slug`: keyword. `thumbnailUrl`: keyword, `index: false`.
  - `isFlashSale`/`isDeleted`: boolean. `createdAt`/`updatedAt`: date.
- `_analyze` [ES]:
  - `Seed 1b sản phẩm đủ biến thể` ⇒ `[seed,1b,san,pham,du,bien,the]`.
  - `iPhone-15 Pro_max 2.5,x` ⇒ `[iphone,15,pro_max,2.5,x]`.
  - `ΣΑΣ Straße ﬁ` ⇒ `[σασ,strasse,fi]`.
  - Nghĩa là có folding dấu tiếng Việt (đ⇒d), không stemming.
- 2 doc view `deleted≠0` (`…0201`, `…0208`) không có trong index. `…0202` (INACTIVE) có trong index nhưng bị filter loại.

**Body gốc** (`q=soap`, không filter), `POST /products/_search`. Nguyên văn `JSON.stringify` mà Nest gửi [OFFLINE-NEST]:
```json
{"query":{"function_score":{"query":{"bool":{"must":[{"multi_match":{"query":"soap","fields":["name^3","description"],"fuzziness":"AUTO","operator":"and","minimum_should_match":"75%"}}],"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"functions":[{"field_value_factor":{"field":"soldCount","factor":0.1,"modifier":"log1p","missing":0}},{"field_value_factor":{"field":"avgRating","factor":0.5,"modifier":"none","missing":3.5}},{"filter":{"term":{"isFlashSale":true}},"weight":1.3}],"score_mode":"sum","boost_mode":"multiply"}},"size":24,"track_total_hits":1000,"sort":[{"_score":"desc"},{"productId":"asc"}],"aggs":{"categories":{"terms":{"field":"categoryPath","size":20}},"price_ranges":{"range":{"field":"minPrice","ranges":[{"to":1000000},{"from":1000000,"to":5000000},{"from":5000000,"to":20000000},{"from":20000000}]}},"ratings":{"range":{"field":"avgRating","ranges":[{"from":4},{"from":3,"to":4},{"from":1,"to":3}]}}},"highlight":{"fields":{"name":{}},"pre_tags":["<mark>"],"post_tags":["</mark>"]},"suggest":{"did_you_mean":{"text":"soap","term":{"field":"name","suggest_mode":"popular","max_edits":2}}}}
```
- Thứ tự key: `query`, `size`, `track_total_hits`, `sort`, `aggs`, `highlight`, `suggest`, rồi `search_after` (chỉ khi cursor decode ra mảng).
- `q` truyền **nguyên văn**, không trim, vào `multi_match.query` và `suggest.text`. Ví dụ `"  soap  "` ra khoá cache khác `soap`.

**Biến thể** [OFFLINE-NEST]. Filter được nối **sau** hai filter cứng, theo thứ tự `buildFilters` (`BE/domain/filter-builder.ts:9-34`):

| Tham số | Phần thêm vào `bool.filter` / thay đổi |
|---|---|
| `category=X` | `{"term":{"categoryPath":"X"}}` (gồm cả danh mục con: `category=…0403` ra `…0205`) |
| `shopId=X` | `{"term":{"shopId":"X"}}` |
| `isFlashSale=true` / `=false` / `=` | `{"term":{"isFlashSale":true}}` / **true** / `false` |
| `minPrice=a&maxPrice=b` | `{"range":{"minPrice":{"gte":a,"lte":b}}}`; chỉ một vế thì chỉ key đó |
| `rating=r` | `{"range":{"avgRating":{"gte":r}}}` |
| `sort=sold` | `"sort":[{"soldCount":"desc"},{"_score":"desc"},{"productId":"asc"}]` |
| `sort=price_asc` / `price_desc` | `[{"minPrice":"asc"},{"productId":"asc"}]` / `[{"minPrice":"desc"},{"productId":"asc"}]` |
| `sort=newest` | `[{"createdAt":"desc"},{"productId":"asc"}]` |
| `sort=rating` | `[{"avgRating":"desc"},{"reviewCount":"desc"},{"productId":"asc"}]` |
| `limit=n` | `"size":n` |
| cursor hợp lệ | `,"search_after":<mảng>` ở **cuối** body. Ví dụ `[3.68,62,"5b1b…0209"]`, `[1780933430460,"019e…"]` |

**Ngữ nghĩa ES phải biết** [ES]:
- **Cắt số thực:** `minPrice` là long nên `120000.5` được index thành 120000. `maxPrice=120000` vẫn ra `…0205` (minPrice 120000.5).
- **Số quá lớn:** `range minPrice gte 1e20` hay `1e+21` ⇒ 400 `out of range for a long` ⇒ FTS.
- **`search_after` sai dạng:**
  - `[]` ⇒ 400 `Values must contains at least one value.`
  - `[1]` ⇒ 400 `search_after has 1 value(s) but sort has 2.`
  - `["x","y"]` ⇒ 400
  - `[null,"a"]` ⇒ **500** (NullPointer)
  - `[0,"a",1]` ⇒ 400
- **`limit=10001`:** 400 `Result window is too large`. Log Nest có ca này từ một agent khác.

## 4. Hợp đồng 200, nhánh ES (`search.service.ts:215-268`)

Envelope là `{"success":true,"data":…,"msg":"Thao tác thành công"}`. Thứ tự key của `data` [HTTP]:

`items`, `totalEstimate`, `nextCursor`, `facets`, `didYouMean`, `degraded:false`, `backend:"elasticsearch"`. **Không có** `degradedReason`.

**Item** [HTTP]:
- Thứ tự key: `productId, shopId, name, nameHighlight?, slug, thumbnailUrl, minPrice, maxPrice, avgRating, reviewCount, soldCount, isFlashSale`.
- **`nameHighlight` khuyết key** khi hit không có highlight trên `name`, tức là chỉ khớp qua `description`. Đã thấy: `q=experience` 0/24; `q=soap` 12/24; `q=a` 0/24.
- Giá trị `nameHighlight` là `highlight.name[0]`, HTML **không escape** (encoder mặc định), bọc `<mark>…</mark>`. Fuzzy cũng được tô (`chese` ⇒ `<mark>Cheese</mark>`).
- Tên dài hơn 100 ký tự chỉ lấy mảnh đầu, do `fragment_size` mặc định [CODE].
- Chép từ `_source`: `productId`, `shopId`, `name`, `minPrice`, `maxPrice`, `avgRating`, `reviewCount`, `isFlashSale`. Thiếu trong `_source` thì **khuyết key**; `null` thì ra `null`. Riêng:
  - `slug` = `?? productId`
  - `thumbnailUrl` = `?? ''`
  - `soldCount` = `?? 0`
- Với index hiện tại, mọi doc đủ field vì `toSearchDocument` điền mặc định. `thumbnailUrl` của view NULL đã là `""` trong `_source`.
- **Tiền là JSON number**: `120000.5`, `99000`; `avgRating` như `3.68`, `4.5`, `0`.

**`totalEstimate`** = `hits.total.value`, bỏ qua `relation`. Chặn ở 1000 (`{"value":1000,"relation":"gte"}` ⇒ 1000). Trang 2 vẫn trả **tổng của toàn truy vấn**, không phải số còn lại.

**`nextCursor`:**
- Là `base64url` **không padding** của `JSON.stringify(lastHit.sort)`, và **chỉ có** khi `hits.length === limit`.
- Trang vừa đủ (`q=Seed 1b&limit=5`, total 5) ⇒ cursor khác null; trang sau ⇒ `items:[]`, `nextCursor:null`, facets và total giữ nguyên [HTTP P6 + OFFLINE].
- Giá trị sort mà ES trả: float32 score ở dạng ngắn nhất (`38.461403`), float field (`3.68`), date là epoch ms (`1780933430460`).

**`facets`** được tính trên **toàn bộ tập khớp**, không bị cắt ở 1000:
- `categories`: `[{categoryId, count}]`, terms size 20, thứ tự `doc_count` giảm dần rồi key tăng dần.
- `priceRanges`: `[{to:1000000,count},{from:1000000,to:5000000,count},{from:5000000,to:20000000,count},{from:20000000,count}]`. Bucket đầu **khuyết key `from`**, bucket cuối khuyết `to`.
- `ratings`: `[{from:1,count},{from:3,count},{from:4,count}]`. **ES tự sắp theo `from` tăng dần**, ngược thứ tự khai trong body; key `to` bị bỏ.
- Không có agg nào vẫn ra mảng rỗng. Ví dụ `q=U+3000`: `categories:[]`, các range count 0.

**Chuẩn hoá số:** ES trả `"to":1000000.0` và `"from":2.0E7`; Nest in lại thành `1000000` và `20000000`. Go phải chuẩn hoá kiểu JS (`jsjson.Normalize` hoặc float64 + định dạng JS), **không** được chép nguyên `RawMessage`.

**`didYouMean`:**
- Chỉ xét khi `items.length < 3`: lấy entry đầu có `options`; nếu `options[0].text !== q.toLowerCase()` thì trả text đó, ngược lại xét entry kế.
- So text của **một token** với **cả q** đã hạ chữ thường.
- Đo được: `đủ biến thể` ⇒ `"bike"`; `seed&rating=3` ⇒ `"steel"`; `seed&limit=1` ⇒ `"steel"`. Còn lại `null`.

**Tính tất định [ES][HTTP]:**
- Mọi `sort` kết thúc bằng `productId asc`, và `productId` là duy nhất ⇒ thứ tự toàn phần.
- Dev có 1 shard, 0 replica ⇒ score tất định.
- Lặp lại cùng truy vấn cho cùng byte (54/54 cặp).
- Prod có `replicas=1` và không đặt `preference`, nên score có thể lệch giữa primary và replica. Chưa kiểm.

## 5. Nhánh FALLBACK FTS (`BE/services/search-fallback.service.ts`)

**Khi nào chạy:** mọi lần `fireWithBreaker` ném lỗi [CODE + HTTP + opossum offline]:
- (a) ES trả 4xx/500 (`ResponseError`, không retry). Đã thấy: cursor `[1]`, `limit=10001`.
- (b) Breaker timeout **1500 ms**: `Timed out after 1500ms` / `ETIMEDOUT`. Request ES vẫn chạy nền vì không có abortController.
- (c) Lỗi kết nối hoặc timeout 3000 ms của client ES, sau `maxRetries=2`. Client cũng retry 502/503/504 (`@elastic/transport@8.4.1 Transport.js:475-541`).
- (d) Breaker đang mở: `Breaker is open` / `EOPENBREAKER`.

Kết quả FTS (`degraded:true`) không cache. Nếu chính FTS ném lỗi (ví dụ `shopId=abc` ⇒ 22P02) ⇒ **500** `{"success":false,"data":null,"msg":"Internal server error"}` [HTTP E500].

**SQL nguyên văn** [PRISMA], chuỗi `text` đúng như Prisma phát, kể cả khoảng trắng:
```
"\n            SELECT\n                \"id\",\n                \"shop_id\",\n                \"name\",\n                \"slug\",\n                \"thumbnail_url\",\n                \"sold_count\",\n                \"min_price\",\n                \"max_price\",\n                \"avg_rating\",\n                \"review_count\",\n                \"is_flash_sale\"\n            FROM \"catalog\".\"product_view\"\n            WHERE \"deleted\" = 0 AND \"status\" = 1 AND \"search_vector\" @@ to_tsquery('simple', $1) AND \"category_id\" = $2::uuid AND \"shop_id\" = $3::uuid AND \"is_flash_sale\" = $4 AND \"min_price\" >= $5 AND \"min_price\" <= $6 AND \"avg_rating\" >= $7\n            ORDER BY ts_rank(\"search_vector\", to_tsquery('simple', $8)) DESC, \"id\" ASC\n            LIMIT $9\n        "
```
- VALUES khi đủ filter: `["rustic:* & granite:*","019ea7e7-…","abc",false,100,500,3,"rustic:* & granite:*",24]`.
- Khi không filter: WHERE chỉ có ba vế đầu, `$2` là tsquery của ORDER BY, `$3` là LIMIT. Ví dụ `["soap:*","soap:*",24]`.
- **tsquery bind hai lần** (spec gốc §7.1 điều kiện 4).
- `LIMIT = min(limit ?? 24, 24)`.
- `maxPrice` so với **`min_price`**.
- Số lớn đi nguyên dạng JS number: `3000000000`, `100000000000000000000`.

**`toTsQuery`** (`:131-140`):
- Tách theo `/\s+/` sau `trim()`.
- Mỗi token xoá `[^\p{L}\p{N}]`, rồi gắn `:*`, nối bằng ` & `.
  - `rustic-granite, x.y` ⇒ `rusticgranite:* & xy:*`.
  - `sản phẩm` ⇒ `sản:* & phẩm:*`.
- Rỗng (`...`, `"  "`) ⇒ `emptyResult()`, **không chạy SQL**.

**Shape** [HTTP F1/F2/F3]:
- `data` = `items, totalEstimate(=items.length), nextCursor:null, facets:null, didYouMean:null, degraded:true, degradedReason:"search_engine_unavailable", backend:"postgres-fts"`.
- Item: `productId, shopId, name, slug(?? id), thumbnailUrl(?? ''), minPrice, maxPrice, avgRating, reviewCount, soldCount, isFlashSale`. **Không bao giờ** có `nameHighlight`.
- Số = `Number(Decimal.toString())`, NULL ⇒ 0. Ví dụ `120000.5000` ⇒ `120000.5`, `4.50` ⇒ `4.5`.

**Đã kiểm trên dev [PG]:**
- SQL `q=soap` cho 24 id **trùng thứ tự** với F1 của Nest.
- `seed` ⇒ 6 dòng `…0203,0204,0205,0206,0207,0209`: `ts_rank` bằng nhau nên xếp theo id. ES xếp `0205, 0209, 0203…`.
- `'sản:* & phẩm:*'` ⇒ 0 dòng; `'san:* & pham:*'` ⇒ 5 dòng.
- `'abc'::uuid` ⇒ `ERROR: invalid input syntax for type uuid: "abc"`.
- `seed` + `min_price >= 0` ⇒ 4 dòng, vì NULL bị loại. ES trả 6.

**ES và FTS lệch nhau (Nest tự có sẵn, port nguyên):**

| Khía cạnh | ES | FTS |
|---|---|---|
| Field tìm | name, description | name, shop_name |
| Dấu | `icu_folding` | không unaccent phía truy vấn |
| Category | `categoryPath`, gồm cả danh mục con | `category_id =` khớp chính xác |
| Lọc giá khi min_price NULL | doc có giá 0 | dòng NULL bị loại |
| Giá lẻ | cắt thành long | so numeric |
| `shopId`/`category` không phải UUID | 200, 0 hit | 500 |
| Fuzzy / facet / cursor / highlight | có | không; `limit` ≤ 24 |

## 6. `search_log` (`BE/services/search-log.service.ts:31-51`)

**INSERT nguyên văn** [PRISMA]:
```
INSERT INTO "search"."search_log" ("user_id","session_id","query","filters_hash","result_count","source","created_at") VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING "search"."search_log"."id", "search"."search_log"."created_at", "search"."search_log"."user_id", "search"."search_log"."session_id", "search"."search_log"."query", "search"."search_log"."filters_hash", "search"."search_log"."result_count", "search"."search_log"."clicked_product_id", "search"."search_log"."source"
```
VALUES: `[null,null,"soap","10825ba9b057c6bd95bbc5cec97e6aa1",24,"search-bar","2026-09-29 09:54:42.421"]`

**Giá trị từng cột:**
- `created_at` do **Prisma sinh** từ đồng hồ app, UTC, ms. Nó quyết định partition.
- `id` do DB sinh (`gen_random_uuid()`).
- `user_id` và `session_id` **luôn NULL**, vì route `@Public` không gán `req.user` hay `req.sessionId`.
- `query` = `q.slice(0,200)`, nguyên văn, không trim.
- `result_count` = `items.length`, không phải `totalEstimate`.
- `source` = `'search-bar'`.
- `filters_hash` = `sha256(JSON.stringify({category,minPrice,maxPrice,rating,sort}))[:32]`, key `undefined` bị bỏ. Không q, không filter ⇒ `sha256('{"sort":"relevance"}')[:32]` = `10825ba9…`, đã kiểm bằng python. `shopId`, `isFlashSale`, `limit`, `cursor` **không** vào hash.

**Khi nào ghi:**
- Có ghi với mọi response 200 đi qua service: cache hit, FTS, `emptyResult`, **HEAD**.
- Không ghi với 400, 429, hay khi service ném lỗi (500).
- Kiểu ghi: không await, lỗi thì `warn` `Failed to write search_log: <msg>`.

**Dev [PG][log]:**
- Chỉ có partition `2026_05` và `2026_06`, không có DEFAULT.
- 127 lần INSERT của lượt này đều lỗi `no partition of relation "search_log" found for row`.
- Số dòng giữ 0 ⇒ 0; `n_tup_ins` = 0 ở cả ba bảng.

## 7. Cache (`BE/services/search-cache.service.ts`)

**Khoá** [REDIS]: `search:result:` + `sha256(sorted(k=JSON.stringify(v ?? '')).join('&'))[:32]` (`:52-58`), duyệt **10 key** của instance DTO. Ví dụ `q=soap`:
```
category=""&cursor=""&isFlashSale=""&limit=24&maxPrice=""&minPrice=""&q="soap"&rating=""&shopId=""&sort="relevance"
```
- Hệ quả: vắng key ≡ `''` ≡ `null`.
- `isFlashSale=false` và `=true` **trùng khoá** (Q24 và Q25).
- Đã kiểm: 47/47 khoá do harness tính đều có mặt trên Redis với TTL đang giảm (22–38 giây, khoảng 25 giây sau lượt 1).

**`getOrFetch`:**
1. `GET` (`:64`). JSON hỏng thì coi như miss.
2. `SET lock:<key> <uuid> EX 5 NX` (`:73`).
3. Không lấy được lock ⇒ poll `GET` 3 lần × 250 ms, rồi tự fetch (`:76-87`).
4. `__noCache` (tức degraded) ⇒ bỏ marker, **không SET** (`:92-97`). Ngược lại `SET key JSON EX 60` (`:98`).
5. Nhả lock bằng Lua, chỉ khi chính mình giữ lock (`:100-107`):
   ```
   if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) else return 0 end
   ```

**Tính chất:**
- Giá trị cache là `data` (không có envelope), và luôn là object: **không bao giờ ghi null**.
- Hit trả **đúng byte** như lúc miss: 54/54 [HTTP]. `backend` vẫn là `"elasticsearch"`; chỉ metric ghi `cache`.
- Sau lượt: `lock:search:*` còn 0 khoá.
- Hết TTL: request sau 75 giây lại là miss (14–18 ms), request kế là hit (3.8–5.1 ms).

## 8. Breaker `es-search` (opossum 8.5.0, chạy cục bộ `$KS/cb_probe.cjs`)

**Cấu hình** (`BE/../../resilience/resilience.config.ts:19-52`): timeout 1500, `errorThresholdPercentage` 50, `volumeThreshold` 5, `rollingCountTimeout` 10000 (10 bucket), `resetTimeout` 30000. Không `errorFilter`, `capacity` không giới hạn.

**Đã đo:**
- **Điều kiện mở:** chỉ xét khi có failure, `fires ≥ 5` và `failures/fires·100 > 50` (lớn hơn **hẳn**).
  - 4 lỗi đầu không mở.
  - OK, rồi lỗi thứ 5 ⇒ mở. Lời gọi làm mở vẫn nhận lỗi gốc, nên vẫn đi FTS.
- **Khi mở:** từ chối ngay `Breaker is open`. `fires` tính cả lời gọi bị từ chối.
- **Half-open:** sau 30 giây, chỉ **một** lời gọi được thử; lời gọi đồng thời bị từ chối. Thành công ⇒ đóng; lỗi ⇒ mở lại.
- **Timeout:** 1500 ms là failure; kết quả tới muộn bị bỏ.

**Trên Nest thật [HTTP metrics]:** 4 failure của lượt này (F1–F3, E500) không làm breaker mở. Không có log `cb_state`; `cb_calls_total{outcome="fail"}` tăng đúng 3 trong cửa sổ M0→M1.

## 9. Probe thật, 30+ truy vấn [HTTP]

**Lượt chạy:**
- Lượt A: 48 truy vấn Q01–Q48 + 6 trang P1–P6 + 3 ca FTS, cách nhau 0,35 giây.
- Lượt B: lặp ngay lượt A (cache hit), thêm HEAD, `/search/`, `/SEARCH`.
- Ma trận 400.
- Lượt C/D sau TTL.

**Kết quả:** A trùng byte với [OFFLINE-NEST] 48/48; B trùng byte với A 54/54.

| # | Query | items / totalEstimate | nextCursor | nameHighlight | didYouMean | ms A (miss) / B (hit) |
|---|---|---|---|---|---|---|
| Q01 | `q=soap` | 24 / 1000 | có | 12/24 | null | 17.2 / 4.6 |
| Q02 | `q=SOAP` | 24 / 1000 | có | 12/24 | null | 16.8 / 4.1 |
| Q03 | `q=iphone` | 24 / 67 | có | 0/24 | null | 15.7 / 4.2 |
| Q04 | `q=chese` | 24 / 1000 | có | 14/24 | null | 20.6 / 4.2 |
| Q05 | `q=rustic granite` | 24 / 127 | có | 23/24 | null | 93.7 / 4.7 |
| Q06 | `q=rustic granite computer` | 10 / 10 | null | 9/10 | null | 65.9 / 3.6 |
| Q07 | `q=san pham` | 24 / 53 | có | 1/24 | null | 15.0 / 10.2 |
| Q08 | `q=sản phẩm` | 24 / 53 | có | 1/24 | null | 14.3 / 4.4 |
| Q09 | `q=Seed 1b` | 5 / 5 | null | 5/5 | null | 11.6 / 4.0 |
| Q10 | `q=đủ biến thể` | 1 / 1 | null | 1/1 | "bike" | 11.8 / 3.7 |
| Q11–Q15 | `q=soap&sort=sold / price_asc / price_desc / newest / rating` | 24 / 1000 | có | 11–14/24 | null | 14.8–19.0 / 4.4–4.9 |
| Q16 | `q=seed&sort=rating` | 6 / 6 | null | 6/6 | null | 15.9 / 4.4 |
| Q17 | `category=<root Điện tử>` | 24 / 1000 | có | 12/24 | null | 19.5 / 4.5 |
| Q18 | `category=<leaf Giày>` | 24 / 359 | có | 16/24 | null | 18.2 / 4.1 |
| Q19 | `q=seed&category=…0403` (tổ tiên) | 1 / 1 | null | 1/1 | "steel" | 11.9 / 4.4 |
| Q20 | `shopId=…` | 6 / 6 | null | 4/6 | null | 14.5 / 4.8 |
| Q21 | `minPrice=100000&maxPrice=500000` | 24 / 1000 | có | 10/24 | null | 21.8 / 4.3 |
| Q22 | `q=soap&rating=4` | 0 / 0 | null | – | null | 11.4 / 4.2 |
| Q23 | `q=seed&rating=3` | 2 / 2 | null | 2/2 | "steel" | 13.0 / 4.8 |
| Q24 / Q25 | `isFlashSale=true` / `=false` (cùng khoá cache) | 0 / 0 | null | – | null | 22.5 / 4.3 và 4.8 (hit) |
| Q26 | `isFlashSale=` | 24 / 1000 | có | 12/24 | null | 18.9 / 4.6 |
| Q27 / Q28 | `limit=5` / `q=seed&limit=1` | 5 / 1000 · 1 / 6 | có | – | null · "steel" | 18.1 · 11.9 |
| Q29 | `q=zzzzqqq` | 0 / 0 | null | – | null | 13.4 / 3.7 |
| Q30 / Q31 | `experience` / `perfect` (chỉ khớp description) | 24 / 1000 | có | **0/24** | null | 18.8 · 19.9 |
| Q32 / Q33 | `seed price_asc limit3` / `seed newest` | 3 / 6 · 6 / 6 | có · null | | null | 12.8 · 13.5 |
| Q34 / Q35 / Q36 | `a` / `1b` / `ergonomc chese` | 24 / 1000 · 5 / 5 · 24 / 272 | | 0/24 · 5/5 · 11/24 | null | 17.1 · 11.9 · 48.9 |
| Q37 | `q=␣␣soap␣␣` | 24 / 1000 | có | 12/24 | null | 16.4 (khoá riêng) |
| Q38 / Q39 | cursor rác / cursor object | 2 / 1000 | có | | null | trang 1 |
| Q40 / Q41 | `seed minPrice=0` / `seed maxPrice=120000` | 6 / 6 · 5 / 5 (có `…0205` 120000.5) | | | | |
| Q42 | `q=table&limit=100` | 100 / 1000 | có | 52/100 | null | 28.8 / 4.7 |
| Q43 / Q44 / Q45 | `soap, table.` / `rustic-granite` / `...` | 5 / 5 · 24 / 127 · 0 / 0 | | | null | |
| Q46 | NFD `sản phẩm` | 400 `Query contains unsupported characters` | | | | 3.1 |
| Q47 / Q48 | `seed 1c` / `Handmade Bamboo Mouse` | 1 / 1 · 9 / 9 | null | | "steel" · null | 12.9 · 53.7 |
| P1–P5 | trang 2 bằng cursor thật (relevance, price_asc, score float, rating float `3.68`, newest) | khớp offline | | | | 11.9–15.9 / 3.4–4.3 |
| F1 / F2 / F3 | `cursor=WzFd` (=`[1]`) với soap / seed / sản phẩm | FTS 24 / 6 / **0** | null | không có | null | 24.3 / 16.8 / 20.9 |
| E500 | `q=soap&shopId=abc&cursor=WzFd` | **500** `Internal server error` | | | | |

**Thời gian:**
- Miss (ES): trung vị **15.7 ms**, p90 28.8, tối đa 93.7 (n=53).
- Hit: trung vị **4.2 ms**, p90 4.9, tối đa 10.2 (n=54).
- `took` của ES: 2–56 ms.
- 400: khoảng 3 ms.

## 10. Header, HEAD, định tuyến [HTTP]

**200 và 400 đều có:** `X-RateLimit-Limit: 60`, `X-RateLimit-Remaining: 59`, `X-RateLimit-Reset: <ceil(now/1000)>`. TokenBucket chạy **trước** ValidationPipe nên 400 cũng tiêu token. `Retry-After` chỉ có khi hết token (`token-bucket.guard.ts:133-141`); 429 **chưa probe**. Message 429 theo code: `Rate limit exceeded for 'search'. Retry after <n>s.`

**Header khác:**
- Helmet (CSP `default-src 'none'…`), CORS `http://localhost:3000`, `X-Correlation-ID: req-<uuid>`.
- `ETag: W/"…"`: ID-001, Go không phát.
- `Content-Type: application/json; charset=utf-8`.

**HEAD, slash, hoa thường:**
- HEAD ⇒ 200, thân rỗng, `Content-Length` bằng GET. Service **vẫn chạy**: cache và search_log.
- `/api/v1/search/?…` và `/api/v1/SEARCH?…` ⇒ 200, cùng thân (ID-003).

**ID-009 chạm MỌI response search:** `<mark>` bị `json.Marshal` escape thành `<mark>`. So có cấu trúc thì khớp; so byte thì không.

## 11. Shadow: tính tất định và phân loại diff

**Cùng nhánh:**
- ES cả hai phía: tất định, thứ tự toàn phần nhờ `productId`. Chỉ lệch khi index đổi giữa hai lượt đọc, hoặc khi Nest trả cache ≤60 giây trong lúc Go đọc tươi (S4).
- FTS cả hai phía: tất định (`ts_rank DESC, id ASC`).

**Khác nhánh:** breaker theo từng process (Nest mở, Go đóng hay ngược lại) ⇒ Nest `backend:"postgres-fts"` còn Go `"elasticsearch"`. Differ hiện sẽ báo `diff`. Đề xuất:
- Thêm vào rule một khoá `nhanh: data.backend`. Khi cả hai 200 mà giá trị ở đường đó khác nhau ⇒ outcome mới `skip_nhanh`: không tính vào ngưỡng; report đếm riêng, báo động nếu vượt ví dụ 1%.
- Lệch **status** (200 và 500) luôn là `diff`.
- Không khai `volatile`, `unordered` cho dev (S31).
- Prod có replica: cân nhắc `unordered data.items by []` chỉ khi đo thấy lệch score.

**Traffic sinh (trafficgen):**
- Tránh cursor sai dạng, `limit>10000` và giá ≥2^63: chúng làm breaker của Nest (dùng chung với người dùng thật) tiến gần ngưỡng mở.
- Rải request qua nhiều XFF để nằm dưới TB (60 + 1/s mỗi IP) và RL (100/phút mỗi IP+path).

## 12. Đề xuất thiết kế Go

**Module `internal/search/`** (context một module, ADR-004 §4):

| File | Nội dung |
|---|---|
| `module.go` | Mount `GET /api/v1/search`: public + TokenBucket (`search`: anon 60 + 1/s, auth 120 + 2/s — route public nên luôn anon). Thứ tự guard giống Nest: TB **trước** decode query |
| `handler.go` | `jsquery.Parse` + `Schema` search (cần bổ sung ở §2), gọi service, `httpx.WriteOK` |
| `dto.go` | `Result` / `ResultFTS` là struct có thứ tự field; `facets` con trỏ (null ở FTS); `degradedReason` chỉ ở FTS. `Item` cần MarshalJSON riêng: mỗi field chép từ `_source` là `json.RawMessage`, `nil` ⇒ **khuyết key** (không dùng `omitempty` trên số: sẽ làm mất `0`). Số trong `_source`/agg/sort đi qua `jsjson.Normalize` hoặc float64 + định dạng JS |
| `esquery.go` | Dựng body bằng **struct** (encoding/json giữ thứ tự field, trùng thứ tự `JSON.stringify` của Nest); map một key cho `term`/`range`/`sort`. `search_after` là `json.RawMessage`. Encoder `SetEscapeHTML(false)`. Unit test so **byte** với 48 body trong `$KS/corpus.jsonl` |
| `service.go` | Luồng: cache (bỏ qua khi `mirror.Is`), breaker, ES, lỗi thì FTS; log, rồi search_log (bỏ khi mirror) |
| `store_dynamic.go` | FTS bằng squirrel (spec gốc §7.1 điều kiện 4). Header `// cross-read: catalog.product_view (chủ: catalog/productview)` — `db/ownership.yaml` đã khai `readers: [search]`. `From(pg.IdentQuote("catalog","product_view"))`, `Where("… to_tsquery('simple', ?)", tsq)`, filter nối theo thứ tự Prisma, `OrderBy("ts_rank(\"search_vector\", to_tsquery('simple', ?)) DESC", tsq)` rồi `"\"id\" ASC"`, `Suffix("LIMIT ?", limit)` (cấm `.Limit()`). Bind tsq **hai lần**; `category_id`/`shop_id` = `?::uuid` với text (22P02 ⇒ 500). Giá là float64 (1e20 hợp lệ), hạn `pg.TimeoutTruyVanDong` (ID-015). Numeric ⇒ `decimal.NullDecimal` ⇒ float64 làm tròn gần nhất (bằng `Number(Decimal.toString())`); NULL ⇒ 0. Integration test so với câu Prisma nguyên văn trên cùng DB, như 1c |
| `db/query/search/search_log.sql` (sqlc, chủ `search`) | `INSERT INTO search.search_log (user_id, session_id, query, filters_hash, result_count, source, created_at) VALUES (…)`, không cần RETURNING. `created_at` = `clock.Now().UTC().Truncate(time.Millisecond)`, 1:1 với Prisma |

**Hạ tầng dùng lại hoặc mới:**
- **ES client:** mở rộng `internal/platform/es` thêm `Search(ctx, index="products", body) (raw, status, err)`. Cấu hình `MaxRetries: 2`, `RetryOnStatus [502,503,504]`, timeout mỗi lượt 3000 ms (Transport `ResponseHeaderTimeout` hay RoundTripper có ctx), `CompressRequestBody: true`. Chỉ đọc alias `products`. `cmd/shadowproxy` vẫn cấm ES (luật 9).
- **Breaker:** `internal/platform/breaker` (SP4 sẽ dùng lại cho momo/vnpay) port đúng opossum như §8. Đề xuất Go **huỷ** request ES khi hết 1500 ms (không quan sát được qua HTTP); cần chủ dự án chốt.
- **Fire-and-forget:** `go func(){ ctx := context.WithTimeout(context.WithoutCancel(r.Context()), 5s); … }`. Lỗi ⇒ log warn `Failed to write search_log: …`. Theo dõi goroutine khi drain lúc shutdown.
- **`filters_hash`:** cần JSON kiểu JS (không escape `<>&`/U+2028), dùng lại bộ ghi chuỗi của `pagination` (`chenChuoiJSON`).
- **Cache sau khi cắt:** `search:v2:result:<h>`, `lock:search:v2:result:<h>`, TTL 60, NX EX5, token ngẫu nhiên + Lua so rồi xoá, poll 3×250 ms. Không cache degraded; không bao giờ ghi null. `<h>` giữ đúng ngữ nghĩa khoá của Nest (10 field, mặc định `sort`/`limit`, `''` ≡ vắng) để tỉ lệ hit tương đương.
- **Cursor:**
  - Encode: base64url không padding của sort đã chuẩn hoá JS.
  - Decode: base64 lỏng như Node + thay UTF-8 hỏng như Node (xuất `giaiBase64`/`giaiUTF8` của `pagination`), rồi `jsjson.Normalize` (tương đương `JSON.stringify(JSON.parse)`: `1e400` ⇒ `null`, `12345678901234567890` ⇒ `12345678901234567000`, `1.0` ⇒ `1`), rồi kiểm mảng ở gốc. Không phải mảng hoặc lỗi ⇒ không có `search_after`.
- **`didYouMean`:** so với `q.toLowerCase()` của JS. Ca `Σ` cuối từ khác `strings.ToLower`, cần hàm riêng hoặc đăng ký sai khác.
- **Mirror:** `test/arch` đã có sẵn `internal/search` trong danh sách được import `platform/mirror`. Mirror thì bỏ qua cache (đọc/ghi/lock), bỏ INSERT, bỏ TokenBucket.
- **P6:** log `search.executed`/`search.zero_result`/`search.fallback_triggered` chứa `q` và thông điệp lỗi ES. `MaskDeep` phải hỗ trợ struct trước khi thêm các log này.

**Golden đề xuất:**
- (1) **Replay ES giả** (chạy được trên CI không có ES): từ `$KS/corpus.jsonl` (rawQuery, esBody, esRaw, response của Nest), test Go khẳng định body gửi đi trùng Nest và output trùng response Nest.
- (2) **FTS trên CI:** CI không có ES ⇒ mọi request rơi vào FTS. Chụp golden trên Nest dev bằng cursor `WzFd`, fixture `catalog.product_view WHERE name LIKE 'Seed%'` (`search_vector` là cột GENERATED, tự dựng lại khi nạp).
- (3) Golden sống chỉ chạy ở dev để đối chiếu.

## 13. File bằng chứng (`$KS`, không commit)

- Harness và probe offline: `harness.cjs`, `one.cjs`, `raw.cjs`, `offline_all.cjs`, `offline1.json`, `corpus.jsonl` (1,4 MB).
- Ma trận validate: `vmatrix.cjs`, `vmatrix.tsv`.
- PROBE-PRISMA: `prisma_probe.cjs`. Breaker: `cb_probe.cjs`.
- Probe HTTP: `probe.py`, `run_probe*.py`, `probe1/2/3.jsonl` (mọi header và body).
- Tiện ích chỉ đọc: `esget.py` (ES chỉ đọc), `pq.sh` (psql chỉ đọc).
- Dữ liệu phụ: `fts_*.txt`, `mapping.json`, `settings.json`, `gocls/main.go` + `node_cls.txt` (so lớp Unicode), `log_window.txt`.

## Kết quả phản biện (Mảng Search: GET /search)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | FTS chạy khi fireWithBreaker ném BẤT KỲ lỗi nào: ES 4xx/500 (không retry), breaker timeout 1500 ms, lỗi kết nối/timeout 3000 ms sau 2 lần retry, breaker mở. Client tự gây được: cursor sai dạng ([1], [], [null,…], [1e400,…]), limit>10000, minPrice/maxPrice ≥ 2^63. Response FTS: data = items, totalEstimate(=items.length), nextCursor:null, facets:null, didYouMean:null, degraded:true, degradedReason:"search_engine_unavailable", backend:"postgres-fts"; item không có nameHighlight; LIMIT ≤ 24; không cache. ES hỏng và FTS cũng ném lỗi ⇒ 500 "Internal server error". | có | **BỊ BÁC** — xem bản sửa |
| C2 | Hợp đồng 200 nhánh ES. Thứ tự key của data: items, totalEstimate, nextCursor, facets, didYouMean, degraded:false, backend:"elasticsearch" (không có degradedReason). Thứ tự key của item: productId, shopId, name, nameHighlight?, slug, thumbnailUrl, minPrice, maxPrice, avgRating, reviewCount, soldCount, isFlashSale. nameHighlight KHUYẾT key khi hit không có highlight trên name (khớp qua description). Tiền và rating là JSON number (120000.5, 3.68, 0). Số của ES (1000000.0, 2.0E7) được in lại kiểu JS (1000000, 20000000). facets.ratings bị ES sắp from tăng dần [1,3,4]. Bucket priceRanges đầu khuyết key from. | có | đứng vững |
| C3 | Tính tất định: mọi sort kết thúc bằng productId asc nên thứ tự toàn phần. Trên dev, 'relevance' suy biến: function_score (sum, rồi multiply) bằng 0 với mọi doc có soldCount=0 và avgRating=0 (index ghi 0 thay cho NULL, nên missing:3.5 không bao giờ áp) ⇒ _score=0, thứ tự = productId ASC. Chỉ …0205 (score 38.461403) và …0209 lên đầu. | có | đứng vững |
| C4 | Khoá cache = 'search:result:' + sha256(các cặp 'k=JSON.stringify(v ?? "")' đã sort theo tên, nối '&', trên CẢ 10 key của instance DTO, gồm mặc định sort='relevance' và limit=24)[:32]. TTL 60, lock 'lock:<key>' NX EX 5 token uuid, nhả bằng Lua so rồi xoá, poll 3×250 ms. Kết quả degraded không cache. Không bao giờ ghi null. Cache hit trả đúng byte như lúc miss. isFlashSale=false và =true trùng khoá. | có | đứng vững |
| C5 | search_log: INSERT "search"."search_log" (user_id, session_id, query, filters_hash, result_count, source, created_at) … RETURNING mọi cột. created_at do Prisma sinh từ đồng hồ app, UTC, độ chính xác ms. user_id và session_id luôn NULL. query = q.slice(0,200). result_count = items.length. source 'search-bar'. filters_hash = sha256(JSON.stringify({category,minPrice,maxPrice,rating,sort}))[:32]. Ghi fire-and-forget, cả khi cache hit, FTS hay HEAD; không ghi khi 400 hay 500. Trên dev mọi INSERT lỗi 'no partition of relation "search_log" found for row' và bị nuốt: 0 dòng. | có | đứng vững |
| C6 | SQL FTS nguyên văn: SELECT 11 cột FROM "catalog"."product_view" WHERE "deleted" = 0 AND "status" = 1 AND "search_vector" @@ to_tsquery('simple', $1) [AND category_id=$n::uuid AND shop_id=$n::uuid AND is_flash_sale=$n AND min_price>=$n AND min_price<=$n AND avg_rating>=$n] ORDER BY ts_rank("search_vector", to_tsquery('simple', $k)) DESC, "id" ASC LIMIT $m. tsquery bind hai lần. Không unaccent phía truy vấn, trong khi search_vector đã unaccent (name + shop_name) ⇒ truy vấn có dấu ra 0 dòng. | có | chưa phản biện |
| C7 | DTO: q bắt buộc (không @IsOptional). Thiếu q, q rỗng, q là mảng hay có ký tự lạ đều ra msg[0] 'Query contains unsupported characters'. Có shopId (không phải shop); không có page; limit và giá không có @Max. `\s` của JS gồm U+3000, NBSP, FEFF, \v (U+3000 ⇒ 200); Go RE2 `\s` thì không. Node 24.15 dùng Unicode 17, Go 1.25 dùng Unicode 15: 9661 code point Nest nhận mà Go từ chối. MaxLength đếm theo validator.isLength (UTF-16 trừ cặp surrogate và cặp ký tự+FE0E/FE0F). | có | chưa phản biện |
| C8 | ES và FTS lệch ngữ nghĩa (Nest tự có sẵn, phải port nguyên): category (categoryPath gồm cả danh mục con, so với category_id khớp chính xác); minPrice long cắt 120000.5 thành 120000, nên maxPrice=120000 ra …0205 ở ES nhưng FTS loại; filter giá ở FTS loại dòng min_price NULL (seed+minPrice=0: ES 6, FTS 4); FTS tìm trên name+shop_name, ES tìm trên name+description; shopId hay category không phải UUID: ES 200 0 hit, FTS 500. | có | chưa phản biện |
| C9 | Breaker es-search (opossum 8.5.0): chỉ xét khi có failure, fires ≥ 5 và tỉ lệ lỗi > 50% (lớn hơn hẳn) thì mở. Lời gọi làm mở vẫn nhận lỗi gốc. Khi mở, từ chối 'Breaker is open' (EOPENBREAKER); fires tính cả lời gọi bị từ chối. Sau 30 giây sang half-open, chỉ một lời gọi được thử, lời gọi đồng thời bị từ chối; thành công thì đóng. Timeout 1500 ms là failure, request ES vẫn chạy nền. Lượt probe này không làm breaker của Nest mở. | có | chưa phản biện |
| C10 | nextCursor = base64url không padding của JSON.stringify(lastHit.sort), chỉ có khi hits.length === limit (trang vừa đủ vẫn có cursor; trang sau ra items [] và nextCursor null). totalEstimate luôn là tổng toàn truy vấn, chặn ở 1000. Cursor không decode được hay không phải mảng ⇒ trang 1. Mảng JSON bất kỳ ⇒ search_after đi qua JSON.parse rồi JSON.stringify (1e400 thành null, số nguyên lớn bị làm tròn). | có | chưa phản biện |
| C11 | Header của /search (200 và 400): X-RateLimit-Limit 60, X-RateLimit-Remaining, X-RateLimit-Reset = ceil(now/1000); TokenBucket chạy trước validate. ETag weak (ID-001). X-Correlation-ID. HEAD ra 200 thân rỗng nhưng service vẫn chạy (cache, search_log). Mọi response ES có '<mark>' nên ID-009 (Go escape <>&) chạm mọi response. | có | chưa phản biện |
| C12 | Thời gian trên dev: miss (ES) trung vị 15,7 ms, p90 28,8 ms, tối đa 93,7 ms; cache hit trung vị 4,2 ms; FTS 17–24 ms; 400 khoảng 3 ms; took của ES 2–56 ms. Còn xa ngưỡng breaker 1500 ms. | có | chưa phản biện |

**Bản sửa C1:**

Đúng về cốt lõi, nhưng có một vế sai và vài chỗ thiếu.

Phần đúng: trong search.service.ts:149-162, MỌI rejection của fireWithBreaker đều dẫn tới ba việc: logger.warn {event:'search.fallback_triggered', query, error: err.message}, esErrors.inc{error_type: err.name}, rồi fallback.search(dto).

Nguồn lỗi, theo đúng hành vi đo được:
(a) ES trả HTTP >= 400 thì client ném ResponseError. Với 4xx và 500, client chỉ gửi 1 lần, không retry. Với 502/503/504, transport retry nên gửi 3 lần rồi mới ném ResponseError.
(b) Lỗi kết nối (ECONNREFUSED, socket bị đóng): ném ConnectionError sau 3 lần gửi (1 lần đầu + 2 retry), gửi liền nhau, không backoff.
(c) ES chậm hoặc treo: opossum ném Error 'Timed out after 1500ms' (code ETIMEDOUT, cb outcome timeout) ở khoảng 1500 ms, sau đúng 1 lần gửi. Vế 'timeout 3000 ms sau 2 lần retry' là SAI: TimeoutError của ES client không bao giờ tới được catch, vì breaker 1500 ms luôn cắt trước. ES client vẫn chạy ngầm và gửi lại; đo được server nhận 3 request ở khoảng 0 / 4 / 8 s.
(d) Breaker OPEN: mở khi có >= 5 fire trong cửa sổ 10 s và tỉ lệ lỗi > 50%, giữ 30 s. Lúc đó, hoặc lúc HALF_OPEN đang có một lời gọi thử, mọi lời gọi khác nhận 'Breaker is open' (EOPENBREAKER, outcome short-circuit) và không gọi ES.
(e) Lỗi khác trong searchViaElasticsearch cũng dẫn tới FTS: response 200 không phải JSON gây TypeError; thiếu header x-elastic-product gây ProductNotSupportedError.

Client tự gây lỗi ES được bằng các cách sau:
- Cursor base64url là mảng JSON có số phần tử khác số field sort ('search_after has N value(s) but sort has M.'). Sort relevance/price_asc/price_desc/newest cần 2 phần tử, sold/rating cần 3. Gồm [1], [null], [1,"x","y"], và cursor 2 phần tử đem dùng với sort=sold.
- Cursor [] ('Values must contains at least one value.').
- Phần tử sort số/ngày là null, hoặc 1e400 (JSON.stringify biến thành null): ES báo null_pointer_exception.
- Sai kiểu: ["abc",…] hoặc [true,…] cho _score ('Failed to parse search_after value for field [null].'), [{},…] (parsing_exception), ngày sai cho sort=newest.
- limit > 10000 ('Result window is too large…'); limit=10000 vẫn chạy bình thường.
- minPrice/maxPrice có Number(x) >= 2^63: chuỗi >= 9223372036854775296, hoặc 1e308. ES báo 'Value [9223372036854776000] is out of range for a long'. FTS vẫn chạy được trong ca này (trả 200, degraded).

Các input sau KHÔNG gây lỗi ES: cursor không phải mảng hoặc không decode được (bị bỏ qua), [1,null], ["1","x"], [1,2], ["1.5","x"] với price_asc, rating=1e39 hoặc 1e300, 25 từ fuzzy.

Hệ quả: 5 request lỗi trong 10 s làm breaker của process Nest mở 30 s. Trong thời gian đó mọi /search, của mọi user, đều ra FTS.

Response FTS là HTTP 200 với body:
{"success":true,"data":{"items":[…],"totalEstimate":<items.length>,"nextCursor":null,"facets":null,"didYouMean":null,"degraded":true,"degradedReason":"search_engine_unavailable","backend":"postgres-fts"},"msg":"Thao tác thành công"}
- Mỗi item có 11 key theo thứ tự productId, shopId, name, slug, thumbnailUrl, minPrice, maxPrice, avgRating, reviewCount, soldCount, isFlashSale. Không có nameHighlight.
- numeric NULL ra 0; numeric có phần lẻ ra số JSON (120000.5).
- LIMIT = min(limit ?? 24, 24); ORDER BY ts_rank(search_vector, to_tsquery('simple',$)) DESC, id ASC.
- Không cache: không SET search:result:*, nhưng vẫn có GET, SET NX lock:… EX 5 và EVAL nhả lock.
- q chỉ gồm các ký tự '-_.,' làm tsquery rỗng: FTS trả emptyResult mà không chạy SQL, nên không thể ra 500.

Khi ES lỗi VÀ FTS cũng ném (vd shopId hoặc category không phải uuid, PG báo 22P02): HTTP 500, body {"success":false,"data":null,"msg":"Internal server error"}. Không có log search.executed, không INSERT search_log. esErrors tăng 2 lần: một lần ResponseError, một lần PrismaClientKnownRequestError.

<details><summary>Bằng chứng phản biện C1</summary>

Ký hiệu: SK = /tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/ks1d/search-c1-skeptic/

[CODE]
- search.service.ts:149-162: catch nhận mọi lỗi và gọi fallback.search. search.service.ts:79-87: kết quả degraded bị gắn __noCache.
- search-cache.service.ts:91-98: gặp __noCache thì strip marker và KHÔNG gọi SET.
- search-fallback.service.ts:31-35 (tsquery rỗng thì trả emptyResult), :63 (Math.min(limit,24)), :114-123 (shape response).
- resilience.config.ts:49-52 (es-search timeout 1500, dùng baseDefaults 50%/5/10s/30s). circuit-breaker.service.ts:88-93 (classifyOutcome). .env:55-56 (REQUEST_TIMEOUT 3000, MAX_RETRIES 2).
- @elastic/transport 8.4.1 lib/Transport.js:475-483: 502/503/504 được retry. :511-517: ResponseError không retry. :520-536: Timeout/ConnectionError được retry.
- WeightedConnectionPool.js:117: markDead không làm gì khi pool chỉ có 1 node.
- opossum 8.5.0 circuit.js:711-721 ('Breaker is open'), :733-737 ('Timed out after …ms').
- transform.interceptor.ts:21-22 và response.dto.ts: envelope {success,data,msg}. http-exception.filter.ts:21-44: lỗi không phải HttpException ra 500 'Internal server error'.
- dist được build lúc 2026-09-29 01:37, mới hơn src (tháng 5).

[OFFLINE + ES dev chỉ đọc] SK/es_cases.cjs, output ở SK/es_cases.out. Dùng SearchService, CircuitBreakerService, SearchCacheService (Redis giả) và SearchFallbackService (Prisma 7.8 thật trên pg.Pool giả) của dist; ES Client 8.13.1 thật, ép method GET /products/_search.
- Gọi FTS với các cursor: [1] 'search_after has 1 value(s) but sort has 2.'; [] 'Values must contains at least one value.'; [null,"x"] và [1e400,"x"] (gửi đi thành [null,"x"]) 'null_pointer_exception: Cannot invoke "java.lang.Float.floatValue()" because "value" is null'; ["abc","x"] và [true,"x"] 'Failed to parse search_after value for field [null].'; [1,"x","y"] 'has 3 value(s) but sort has 2'; [{},"x"] parsing_exception; sort=sold với [1,2] 'has 2 value(s) but sort has 3'; sort=newest với ["abc","x"] parse_exception date; sort=price_asc với [1e400,"x"] NPE Long.
- Gọi FTS với các tham số khác: limit=10001 'Result window is too large … [10001]'; minPrice=9223372036854775807, minPrice=…296, maxPrice=…808 và minPrice=1e308 'Value [9223372036854776000] is out of range for a long' (với 1e308 là [1.0E308]).
- Vẫn trả backend elasticsearch: [1,null], [1,"x"], ["1","x"], [1,2], {"a":1}, '!!!', limit=10000, minPrice=…774784 và …775295, rating=1e39/3e38/1e300, 25 từ fuzzy.
- Param FTS gửi xuống PG: ["seed:*",9223372036854776000,"seed:*",24]. SQL chụp nguyên văn (SK/sqltext.cjs): WHERE "deleted" = 0 AND "status" = 1 AND "search_vector" @@ to_tsquery('simple', $1) [AND "category_id" = $n::uuid AND "shop_id" = $n::uuid AND "is_flash_sale" = $n AND "min_price" >= $n AND "min_price" <= $n AND "avg_rating" >= $n] ORDER BY ts_rank("search_vector", to_tsquery('simple', $k)) DESC, "id" ASC LIMIT $m. Với limit=100 thì LIMIT vẫn là 24. Ngoài lề: isFlashSale=false bị ép thành true.

[OFFLINE, server ES giả 127.0.0.1] SK/fake_es.out và SK/hang.out:
- Số lần gửi: 400/404/429/500 gửi 1 lần; 502/503/504 gửi 3 lần; socket reset gửi 3 lần (ConnectionError); ECONNREFUSED gửi 3 lần (diagnostic attempts 0,1,2) ở ms 2.
- 200 kiểu text/html: TypeError, vẫn ra FTS. Thiếu header x-elastic-product: ProductNotSupportedError, vẫn ra FTS.
- Server treo hoặc trả chậm 1700 ms: breaker ném 'Timed out after 1500ms' ETIMEDOUT ở 1501 ms, lúc đó mới 1 lần gửi. Khi không close client, server nhận thêm request ở khoảng 0 / 4004 / 8004 ms, tức là retry chạy ngầm.

[OFFLINE] SK/open.cjs: breaker thật, ES giả trả 400. Lời gọi 1-5 có outcome fail, và sau lời gọi 5 state thành OPEN. Lời gọi 6-7 là short-circuit 'Breaker is open', không gọi ES (esHits+0), vẫn chạy fallback.

[OFFLINE] SK/empty_ts.cjs: q=- hoặc q=...,,_ kèm shopId=abc và cursor=WzFd, pool giả ném 22P02: kết quả là emptyResult, sqlCount 0, không ném lỗi. Thứ tự Redis là GET, SET EX 5 NX, EVAL; không có SET kết quả.

[PROBE-HTTP] Nest :8100, XFF 10.213.9.41, SK/live.py và SK/live_out.txt:
1. GET /api/v1/search?q=seed&cursor=WzFd trả 200: {"success":true,"data":{"items":[6 item, id …203, …204, …205, …206, …207, …209],"totalEstimate":6,"nextCursor":null,"facets":null,"didYouMean":null,"degraded":true,"degradedReason":"search_engine_unavailable","backend":"postgres-fts"},"msg":"Thao tác thành công"}. Item không có nameHighlight; …204 có minPrice 0 vì min_price là NULL; …205 có minPrice 120000.5. Header X-RateLimit-Limit: 60, X-RateLimit-Remaining: 59, X-RateLimit-Reset: 1790678714.
2. GET /api/v1/search?q=seed&minPrice=9223372036854775807 trả 200: {"success":true,"data":{"items":[],"totalEstimate":0,"nextCursor":null,"facets":null,"didYouMean":null,"degraded":true,"degradedReason":"search_engine_unavailable","backend":"postgres-fts"},"msg":"Thao tác thành công"}. Log Nest: 'query_shard_exception: failed to create query: Value [9223372036854776000] is out of range for a long'.
3. GET /api/v1/search?q=seed&shopId=abc&cursor=WzFd trả 500: {"success":false,"data":null,"msg":"Internal server error"}. Log: 'Raw query failed. Code: `22P02`. Message: `invalid input syntax for type uuid: "abc"`'. Không có search.executed, không có dòng SearchLogService.

[PROBE-DB chỉ đọc] Chạy chính SQL đó trên PG với 'seed:*' ra 6 id theo đúng thứ tự như HTTP ca 1. Cột min_price/max_price là numeric(19,4), avg_rating numeric(3,2).

[PROBE-METRICS] GET /api/v1/metrics trước và sau 3 request: cb_calls_total{name="es-search",outcome="fail"} 15 lên 18 (success giữ 98); search_requests_total degraded="true" 13 lên 15, status="error" 2 lên 3; search_es_errors_total ResponseError 15 lên 18, PrismaClientKnownRequestError 2 lên 3. Không có dòng cb_state, tức breaker của Nest không mở.

[PROBE-REDIS chỉ đọc] Sau 3 request, EXISTS của search:result:3b1db4a0…, 55bc2e80…, 3dfad8e4… và của lock:… tương ứng đều bằng 0, nghĩa là không cache.

</details>

## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Q1. Golden cho nhánh ES khi CI không có ES. (a) Thêm service ES vào CI: cần image có analysis-icu và bộ nạp index fixture; nặng và dễ lệch phiên bản. (b) Replay bằng ES giả: dùng corpus (rawQuery, esBody Nest gửi, esRaw ES trả, response Nest) chụp từ dev; test Go khẳng định body gửi đi trùng Nest và output trùng response Nest. (c) Golden HTTP sống chỉ chạy ở dev. Khuyến nghị: (b) làm cổng CI, cộng (c) để đối chiếu. Nhánh FTS thì chụp golden bằng cursor `WzFd` và replay được trên CI, vì không có ES thì mọi request rơi vào FTS.
- Q2. Phân loại diff khi Nest và Go khác nhánh (breaker theo từng process): data.backend là elasticsearch ở một bên và postgres-fts ở bên kia. (a) Thêm khoá `nhanh: data.backend` vào rule và outcome mới `skip_nhanh`: không tính vào ngưỡng ≥200, report đếm riêng, báo động khi vượt ngưỡng (ví dụ 1%); lệch status vẫn là diff. (b) Để là diff thường rồi xem tay. Khuyến nghị: (a).
- Q3. Lớp ký tự của q: Node 24.15 dùng Unicode 17, Go 1.25 dùng Unicode 15, nên 9661 code point Nest nhận mà `\p{L}\p{N}` của Go từ chối (ví dụ CJK Ext J, U+13E70). (a) Sinh `unicode.RangeTable` từ Node, kèm test corpus, cho khớp đúng. (b) Đăng ký sai khác ID mới. Khuyến nghị: (a), rẻ và đúng; ghi rõ rằng nâng Node thì phải sinh lại bảng.
- Q4. Hết timeout 1500 ms của breaker: (a) Go huỷ request ES qua context (giảm tải ES, không quan sát được qua HTTP). (b) Để request chạy nền như opossum (tới 3 lượt × 3000 ms). Khuyến nghị: (a), và ghi vào intentional-diffs dạng 'không quan sát được'.
- Q5. Các 'lỗi Nest' của search phải port nguyên (Rổ 2) và ghi sổ: relevance suy biến thành productId ASC khi soldCount và avgRating bằng 0 (missing:3.5 không bao giờ áp); FTS không unaccent truy vấn nên từ có dấu ra 0 kết quả ở chế độ degraded; category ở FTS khớp chính xác còn ES gồm danh mục con; didYouMean so một token với cả q; `Boolean('false') = true`. Khuyến nghị: port nguyên, ghi sổ lỗi, sửa sau cutover (sửa là đổi hợp đồng).
- Q6. Client tự làm breaker của Nest (dùng chung với người dùng thật) tiến gần ngưỡng mở bằng cursor sai dạng, limit>10000 hay giá ≥2^63; 5 request trong 10 giây là đủ để mọi người rơi vào FTS 30 giây. Hợp đồng đóng băng buộc Go port nguyên. Có chấp nhận rủi ro DoS này tới sau cutover không, hay chặn ở ingress? Khuyến nghị: port nguyên; trafficgen không sinh các ca này; ghi rủi ro để sửa sau.
- Q7. search_log trên dev: thiếu partition tháng 9, nên mọi INSERT (của Nest và của Go sau khi cắt) đều lỗi và bị nuốt; không kiểm được đường ghi thật trên dev. (a) Chủ dự án cho tạo partition 2026_09 và 2026_10 trên dev: đây là ghi DDL lên DB dev. (b) Chỉ kiểm INSERT bằng integration test trên DB CI có partition. Khuyến nghị: (b) cho lát 1d; (a) chỉ khi muốn đo `/search/popular` có dữ liệu. Ngoài ra cron SearchLogPartitionService vẫn ở Nest; khi tắt Nest cần kế hoạch port cron này.
- Q8. Đặt FTS ở đâu: (a) `internal/search/store_dynamic.go` kèm header `// cross-read: catalog.product_view`; ownership.yaml đã khai `readers: [search]`. (b) search import `catalog/productview` rồi gọi method FTS (DAG có cạnh search → catalog/productview; cần thêm allowlist). Khuyến nghị: (a), 1:1 với Nest (Fallback gọi Prisma trực tiếp) và không thêm cạnh import.
- Q9. `created_at` của search_log: (a) Go gửi `clock.Now().UTC()` cắt về ms, 1:1 với Prisma (partition theo đồng hồ app). (b) Để DB tự `now()` (µs, phụ thuộc TimeZone của DB). Khuyến nghị: (a).

## Rủi ro

- ID-009 chạm MỌI response ES vì nameHighlight chứa `<mark>`: Go `json.Marshal` ra `<mark>`. Differ và golden so có cấu trúc nên vẫn khớp; so byte hay consumer so byte thì lệch. `filters_hash` và body ES cũng phải dùng encoder không escape HTML.
- Chép nguyên `RawMessage` từ ES sẽ ra `1000000.0` và `2.0E7`, khác Nest (`1000000`, `20000000`). Mọi số từ `_source`, agg và sort phải chuẩn hoá kiểu JS. `omitempty` trên field số sẽ làm mất key có giá trị 0.
- Breaker theo từng process: Nest và Go lệch backend/degraded trong cửa sổ mở hay half-open, nên shadow ra diff giả nếu differ không phân loại được (Q2).
- Prod có replicas=1 và không đặt `preference`: score có thể khác giữa primary và replica, nên thứ tự relevance lệch giữa Nest và Go. Dev (0 replica) không lộ ra được.
- Unicode 17 so với 15 (9661 code point), `\s` của JS so với RE2, `toLowerCase` của JS so với `strings.ToLower` (sigma cuối từ) khi so didYouMean, và `MaxLength` theo `validator.isLength`: mỗi thứ lệch là một chỗ diff 400/200.
- Cursor: decode base64 lỏng và thay UTF-8 hỏng phải đúng như Node, và `JSON.parse`/`JSON.stringify` phải tương đương (1e400 thành null, số nguyên lớn bị làm tròn). Sai ở đây làm Go ra ES (200) trong khi Nest ra FTS, hoặc ngược lại.
- Ở mode shadow, Go bỏ qua cache (S4) nên ES nhận thêm toàn bộ traffic `/search` được mirror, gồm cả phần Nest trả từ cache. Nest trả cache ≤60 giây còn Go đọc tươi, nên index thay đổi trong cửa sổ đó sinh diff.
- INSERT fire-and-forget bằng goroutine: phải tách khỏi ctx của request (`WithoutCancel`) và có hạn; không thì lúc shutdown hay khi request bị huỷ sẽ mất log, hoặc goroutine treo khi PG chậm.
- Trafficgen hay golden dùng cursor sai dạng, limit>10000 hay giá rất lớn sẽ đẩy breaker của Nest (dùng chung với người dùng thật) về phía mở. Một agent khác đã probe limit=10001 cùng lúc với tôi.
- Nhánh degraded của Nest trả 0 kết quả cho mọi truy vấn có dấu tiếng Việt. Port nguyên thì người dùng thấy trang trống khi ES sự cố; đây là lỗi hợp đồng, không phải lỗi port.
- Chưa probe: 429 và `Retry-After` của TokenBucket trên `/search`, thứ tự RateLimitGuard với TokenBucketGuard khi cả hai từ chối, và tên dài hơn 100 ký tự làm highlight bị cắt mảnh.

## Tác dụng phụ của lượt khảo sát

- Request tới Nest `:8100`: **145**, toàn GET/HEAD, không token, không login.
  - 143 request tới `/search`: 124 status 200 trên `/api/v1/search`, 15 status 400, 1 status 500 (chủ ý: `shopId=abc` + cursor `[1]`), 1 HEAD, 1 `/api/v1/search/`, 1 `/api/v1/SEARCH`.
  - 2 request `GET /api/v1/metrics`.
  - XFF dùng: `10.213.0.1`–`.4`, metrics dùng `.9`.
- Lượt gọi tới được SearchService: 128.
  - Cache hit: 60. Gọi ES: 57 lần thành công.
  - 4 lần ES lỗi rồi chuyển FTS: F1–F3 và E500. F1–F3 ra FTS 200; E500 ra 500 vì chính FTS lỗi 22P02.
  - Breaker `es-search` không mở: không có log `cb_state`; `cb_calls_total{outcome="fail"}` tăng đúng số lỗi của tôi.
- `search.search_log`: kiểm trước **0** dòng, sau **0** dòng; `n_tup_ins` của `search_log`, `2026_05`, `2026_06` vẫn là 0. 127 lần INSERT đều lỗi `no partition … found for row` và bị nuốt (log warn).
- Redis, tất cả đều đã hết hạn khi kiểm lại (`SCAN *10.213.0.*` = 0 khoá; `lock:search:*` = 0 khoá):
  - Khoá do Nest ghi: `tb:search:10.213.0.{1..4}` (PEXPIRE 120 giây), `rate_limit:10.213.0.x:/api/v1/search` và biến thể `/search/`, `/SEARCH`, `/metrics` (EX 61).
  - Khoảng 57 khoá `search:result:<h>` (EX 60).
  - Khoá `lock:search:result:<h>` đã được Nest nhả bằng Lua.
  - Phía tôi chỉ đọc: `TTL`, `SCAN`, `DBSIZE`.
- Log và metric của Nest: thêm khoảng 128 dòng `search.executed`, 127 warn search_log, 4 `search.fallback_triggered`, 1 `Unhandled exception`; các counter Prometheus search, cb và throttler tăng tương ứng.
- ES dev: chỉ đọc. Khoảng 170 lần `_search` từ harness offline và probe trực tiếp, cộng vài lần `_count`, `_analyze`, `_mapping`, `_settings`, `_cat`, `GET /`. Không index, không đổi alias.
- DB dev: chỉ SELECT (và PREPARE/EXECUTE SELECT) trong `BEGIN READ ONLY` với `default_transaction_read_only=on`.
- PROBE-PRISMA dùng `pg.Pool` giả với `connect()` bị cấm: không mở kết nối DB nào.
- Không sửa repo Nest hay Go, không bật/tắt container, không push.
- File tạm nằm ở `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/ks1d/search/`.

---

# Mảng Nền hạ tầng: breaker, TokenBucket, client ES, P6, CI

# Khảo sát lát 1d: mảng HẠ TẦNG (breaker, TokenBucket, client ES, P6, CI)

**Quy ước bằng chứng**
- **[PROBE-NEST]**: đã gọi NestJS thật ở `:8100`, chỉ GET/HEAD, không login.
- **[PROBE-OFFLINE]**: chạy chính code `backend/dist` của Nest cùng opossum trong node_modules, phụ thuộc là đồ giả, đồng hồ giả `@sinonjs/fake-timers`. Không chạm hạ tầng.
- **[PROBE-ES] / [PROBE-REDIS] / [PROBE-DB]**: chỉ đọc hạ tầng dev.
- **[CODE]**: suy từ code, chưa probe.

**Nơi lưu bằng chứng:** `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/ks1d/hatang/`. Thư mục gồm:
- `breaker-probe.js` và `.out.txt`
- `fallback-probe.js` và `.out.txt`
- `zz_probe_p6_test.go`, `overlay.json`, `p6-probe.out.txt`
- `probe-A-E.txt`, `probe-F-429.txt`, `probe-G.txt`, `requests.log`
- `nestget.py`, `esget.py`, `espost.py`

Thư mục `/tmp` mất khi reboot. Plan 1d nên chép `breaker-probe.js` vào `scripts/probe/p-breaker.mjs`.

**Phiên bản**
- Phía Nest:
  - opossum **8.5.0** (package.json `^8.5.0`, pnpm store `opossum@8.5.0`).
  - @elastic/elasticsearch **8.13.1**, @elastic/transport **8.4.1**.
  - ioredis **5.10.1**.
  - Nest chạy `node dist/main` (`nest start --watch`); dist build lúc 2026-09-29 01:37.
- ES dev: **8.19.15**, image tự build `flash-sale-elasticsearch` có plugin `analysis-icu`.
- Phía Go (`go.mod`): `github.com/elastic/go-elasticsearch/v8 v8.19.7`, `elastic-transport-go v8.9.0`, `go-redis/v9 v9.22.0`. **go-elasticsearch đã là dependency trực tiếp**, được `internal/platform/es` dùng cho health.
- Nhánh Go đang checkout là `cut-products-list`. Nhánh này chỉ khác master ở `routes.yaml` và `docs/cutover-log.md`, nên mọi file được trích dưới đây giống master.

---

## 1. BREAKER `es-search`

### 1.1 Nguồn và tham số

- `search-circuit-breaker.ts:15-28` là lớp mỏng. `wrap()` gọi `CircuitBreakerService.fire('es-search', () => action(...args))`.
- `circuit-breaker.service.ts:57-86`: breaker "dính" theo tên. Nó được tạo **lười** ở lần `fire` đầu tiên, bằng `new CircuitBreaker((action) => action(), { ...cfg.targets['es-search'], name })`.
- `resilience.config.ts:19-25,49-52`:
  - `timeout: 1500` (hằng, không có env);
  - `errorThresholdPercentage: 50`;
  - `volumeThreshold: 5`;
  - `rollingCountTimeout: 10000`;
  - `resetTimeout: 30000`.
- **[PROBE-OFFLINE S0]** Tuỳ chọn thực tế đọc từ instance thật:
  ```
  {"timeout":1500,"errorThresholdPercentage":50,"volumeThreshold":5,"rollingCountTimeout":10000,"rollingCountBuckets":10,"resetTimeout":30000,"capacity":9007199254740991,"abortController":null,"allowWarmUp":false,"errorFilter":"_ => false","cache":false,"coalesce":false,"enabled":true,"name":"es-search"}
  ```
  Kết luận: **không có errorFilter** (mặc định `_ => false`, circuit.js:190), bucket mặc định là 10, không giới hạn đồng thời, không warm-up, không abortController.
- Chỉ `SearchService` dùng breaker này. Nó bind một lần ở `search.service.ts:67` và gọi ở `:151`.
- **Suggest không qua breaker.** `search-suggest.service.ts:49` gọi `es.search` trực tiếp, nên ES lỗi thì 500.
- `SearchCircuitBreaker.isOpen()` không có ai gọi. Trạng thái breaker chỉ lộ ra HTTP qua `degraded`/`backend`/shape nhánh FTS.
- **Vùng được bọc là toàn bộ `searchViaElasticsearch`:** dựng body, `es.search`, map hit (`hit._source!`), `dto.q.toLowerCase()`. Lỗi JS như TypeError cũng tính là failure (S11).

### 1.2 Máy trạng thái (opossum 8.5.0): đặc tả để port 1:1

**Kết quả probe:** `breaker-probe.js` dùng CircuitBreakerService thật (dist) với cấu hình thật, action giả, đồng hồ giả.

| # | Luật | Trích code | Probe |
|---|---|---|---|
| R1 | `fires++` **ngay khi gọi**, kể cả khi đang OPEN (sự kiện `fire` phát trước bước kiểm trạng thái) | circuit.js:656 | S3: `fires=6 … rejects=1` |
| R2 | Trạng thái ≠ CLOSED và không `pendingClose` thì reject ngay `Error("Breaker is open")`, `code=EOPENBREAKER`, `rejects++`. **Action không chạy.** **Không** tính failure | :711-721 | S3 R1; S3 CONCURRENT |
| R3 | Sau 1500 ms: reject `Error("Timed out after 1500ms")`, `code=ETIMEDOUT`; tăng `timeouts++` **và** `failures++`. Kết quả về muộn bị bỏ, kể cả khi thành công. **Không huỷ action:** chỉ gọi `abortController.abort()` khi có cấu hình, mà Nest không cấu hình, và `es.search({index, body})` không nhận `signal` | :726-755 | S5: caller bị reject lúc 1500 ms, action xong lúc 2500 ms, `successes=0 timeouts=1 failures=1`. fallback-probe: `es.search` nhận `nargs=1`, không có options |
| R4 | Lỗi **bất kỳ** thì `failures++` rồi mới xét mở, và **chỉ xét lúc có failure**:<br>• HALF_OPEN: mở ngay;<br>• `fires < 5` (tổng cửa sổ): không mở;<br>• `failures/fires*100 > 50` (**so sánh nghiêm**): mở | :941-999 (`fail`) | S1: 4 lỗi vẫn CLOSED, lỗi thứ 5 thì OPEN. S2: 3/6 CLOSED, 4/7 OPEN. S10: 5 request cùng bay mở ở lỗi **thứ 3** (3/5), vì `fires` đếm lúc bắt đầu. S11: TypeError cũng mở |
| R5 | `open()`: state OPEN, `pendingClose=false`, hẹn giờ 30000 ms từ sự kiện `open` rồi **tự** sang HALF_OPEN (`pendingClose=true`), không cần có request | :315-346, :348 | S3: OPEN lúc 90 ms, HALF_OPEN lúc 30090 ms; lúc 29,88 s vẫn OPEN |
| R6 | HALF_OPEN cho **đúng 1 lượt thử**: `pendingClose=false` ngay khi lượt thử bắt đầu (:724). Request đồng thời khác nhận "Breaker is open". Lượt thử ok thì CLOSED. Lỗi hoặc **timeout** thì OPEN lại với hẹn giờ 30 s **mới**, bỏ qua volume | :349-353, :992 | S3 (CONCURRENT bị reject, TRIAL ok thì CLOSED); S4 (OPEN lại lúc 30110, HALF_OPEN lúc 60110); S6 (timeout trong HALF_OPEN thì OPEN lúc 31600) |
| R7 | Cửa sổ lăn: **10 bucket × `Math.floor(10000/10)` = 1000 ms**, quay bằng `setInterval` tính từ **lúc tạo breaker**. `stats` là tổng 10 bucket. Một sự kiện sống 9–10 s tuỳ pha. `fire` và `failure` rơi vào bucket **tại thời điểm từng sự kiện** | status.js:76,83,218-221 | S7a: 1 ok @0, 3 lỗi @0,9 s, 1 lỗi @9,99 s thì OPEN. S7b: lỗi đó @10,001 s thì `fires=1`, CLOSED |
| R8 | Stats **không reset** khi open/close (`Status.open/close` chỉ gắn cờ). Reject và lượt thử trong 10 s gần nhất vẫn nằm ở mẫu số sau khi đóng | status.js open/close | S9: đóng lúc 30110; 3 lỗi liên tiếp sau đó cho `fires=14 failures=3 rejects=10`, vẫn CLOSED. Cần khoảng 12 lỗi liên tiếp mới vượt 50% cho tới khi reject rơi khỏi cửa sổ |
| R9 | `capacity` vô hạn, không warm-up, không cache/coalesce. Rolling percentiles bật nhưng không ảnh hưởng quyết định | :187-199 | S0 |

Trích output (`breaker-probe.out.txt`):
```
S1 … [t=90ms] EVENT open -> state=OPEN ; stats: fires=5 failures=5
S2 … [t=120ms] stats: fires=6 failures=3 … state=CLOSED ; [t=130ms] EVENT open ; fires=7 failures=4
S3 … [t=100ms] fire R1: REJECT message="Breaker is open" code=EOPENBREAKER
     [t=29880ms] stats @29.88s: … state=OPEN ; [t=30090ms] EVENT halfOpen
     [t=30201ms] fire CONCURRENT: REJECT message="Breaker is open" ; [t=30500ms] EVENT close
S5 … [t=1500ms] fire SLOW: REJECT message="Timed out after 1500ms" code=ETIMEDOUT
     [t=2500ms] action SLOW settled (ok) ; stats: fires=1 failures=1 successes=0 timeouts=1
S7b … [t=10006ms] stats sau F4: fires=1 failures=1 … state=CLOSED
S9 … [t=30180ms] stats: fires=14 failures=3 successes=1 rejects=10 state=CLOSED
S10 … [t=103ms] EVENT open (P3)
```

### 1.3 Fallback gọi gì

**[PROBE-OFFLINE `fallback-probe.js`]** dùng SearchService, SearchCircuitBreaker và CircuitBreakerService thật (dist). ES giả, fallback giả, cache giả luôn miss.

- `executeWithFallback` (`search.service.ts:149-162`) bắt **mọi** rejection của breaker: ES lỗi (kể cả 4xx do input), TypeError, `Timed out after 1500ms`, `Breaker is open`.
- Nó `logger.warn({event:'search.fallback_triggered', query: dto.q, error: msg})`, tăng metric, rồi gọi **`SearchFallbackService.search(dto)`**: Postgres FTS trên `catalog.product_view`, `LIMIT min(limit,24)` (`search-fallback.service.ts:63`).
- Không dùng `breaker.fallback()` của opossum.
- Fallback ném lỗi thì `search()` ném lại, và filter ra 500 `Internal server error`.
- Kết quả degraded **không cache** (`search.service.ts:82-85`).

Output probe:
```
[1..4,{"backend":"postgres-fts","degraded":true},… "CLOSED"]  [5,…,"esCalls=5","fbCalls=5","OPEN"]
[6,{"backend":"postgres-fts","degraded":true},"esCalls=5","fbCalls=6","OPEN","fbAt=100"]   ← OPEN: không gọi ES
[7,{"backend":"postgres-fts","degraded":true},"fallbackAfterMs=1500","esCalls=6","OPEN"]   ← HALF_OPEN + ES chậm 2s: fallback lúc +1500ms, ES vẫn chạy
{"lv":"warn","ctx":"SearchService","m":{"event":"search.fallback_triggered","query":"ao so mi 1","error":"connect ECONNREFUSED 127.0.0.1:9200"}}
{"lv":"warn","ctx":"CircuitBreakerService","m":{"event":"cb_state","name":"es-search","from":"CLOSED","to":"OPEN"}}   ← mở lại từ HALF_OPEN vẫn ghi from CLOSED (lệch log, không phải hợp đồng)
```

### 1.4 Input người dùng làm trip breaker

**[PROBE-ES]**, đọc trực tiếp ES dev bằng `_search`:
- `size:10001` trả 400 `illegal_argument_exception`: "Result window is too large, from + size must be less than or equal to: [10000] but was [10001]…". DTO `limit` không có `@Max` (`search-query.dto.ts:63-67`).
- `search_after:["x"]` với sort 2 khoá trả 400 "search_after has 1 value(s) but sort has 2.". Cursor là base64url của JSON tuỳ ý (`search.service.ts:293-300`).

Cả hai là `ResponseError`, transport không retry, nên tính failure. Chỉ cần 5 request như vậy trong 10 s là OPEN 30 s cho **mọi** người dùng của process. Kết quả degraded không cache, nên lặp cùng một request cũng trip được. Đây là lỗi "Rổ 2": port nguyên và đăng ký. **[CODE + PROBE-ES]**

### 1.5 Đề xuất Go

- Package **`internal/platform/breaker`**, generic: CircuitBreakerService của Nest còn phục vụ `momo-charge`, `vnpay-charge`, `rabbitmq-publish`, `es-bulk-index`, nên các SP sau sẽ dùng lại. Cần thêm `"platform/breaker"` vào danh sách đóng ở `test/arch/policy_test.go:92-106`.
- **Không** dùng `sony/gobreaker` hay `hystrix-go`. Chúng đếm theo generation hoặc reset số đếm khi đổi trạng thái, nên không tái tạo được R1, R7, R8.
- Phác thảo:
```go
type Config struct { Timeout, ResetTimeout, Window time.Duration; Buckets, Volume int; ThresholdPct float64 }
var ESSearch = Config{Timeout: 1500*time.Millisecond, ThresholdPct: 50, Volume: 5, Window: 10*time.Second, Buckets: 10, ResetTimeout: 30*time.Second}
var ErrOpen = errors.New("Breaker is open")            // chỉ đi vào log
type TimeoutError struct{ After time.Duration }        // "Timed out after 1500ms"
func (b *Breaker) Do(ctx context.Context, fn func(context.Context) error) error
// Trong một mutex:
//  1. rotate(now); fires++
//  2. state!=closed && !pendingClose ⇒ rejects++; return ErrOpen
//  3. pendingClose=false; chạy fn(ctx với deadline Timeout) trong goroutine; select kết quả hoặc hết giờ
//  4. hết giờ ⇒ timeouts++, failures++, checkOpen; kết quả muộn bị bỏ
//     lỗi    ⇒ failures++, checkOpen
//     ok     ⇒ successes++; nếu halfOpen ⇒ close()
// checkOpen: halfOpen ⇒ open(); tổng.fires<5 ⇒ return; failures/fires*100 > 50 ⇒ open()
// open(): nếu state!=open ⇒ state=open, pendingClose=false, openedAt=now
// Lười: khi đọc state, nếu state==open && now-openedAt >= Reset ⇒ halfOpen, pendingClose=true
//   (tương đương hẹn giờ của opossum khi nhìn từ phía request)
// Bucket: chỉ số = (now-createdAt)/1000; khi quay thì xoá các bucket bị vượt; cửa sổ = 10 bucket gần nhất
```
- Thời gian lấy từ `platform/clock` (luật 7). Test là bảng S0–S11 chạy với đồng hồ giả, **oracle** là `breaker-probe.out.txt`.
- **Timeout có huỷ request ES không?** Đề xuất Go huỷ bằng `context`. Client không quan sát được khác biệt: vẫn fallback lúc 1500 ms. Chỉ tải ES khác: Nest để request chạy tối đa khoảng 3×3 s. Đây là quyết định của chủ dự án (xem câu hỏi).

### 1.6 Breaker theo từng process: vì sao Nest và Go lệch nhau, và đề xuất cho differ (§13 hoãn sang addendum)

**Nguồn lệch:**
1. **Luồng request khác nhau.**
   - Nest chỉ `fire` khi cache miss (`search.service.ts:79`); cache 60 s.
   - Go khi shadow bỏ qua cache (S4), nên mọi bản mirror đều `fire`.
   - Proxy vẫn mirror cả request mà Nest đã chặn 429 bằng TokenBucket. Go không chạy TokenBucket khi mirror nên thực thi đủ, còn breaker của Nest không thấy request đó.
2. **Thời điểm.** Go chạy **sau** khi Nest trả, nên độ trễ ES quanh mốc 1,5 s có thể timeout ở một bên mà không ở bên kia.
3. **Pha.** Pha bucket, hẹn giờ 30 s và lần restart/deploy của mỗi process khác nhau.
4. **Cache Nest.** Nest trả `elasticsearch` từ cache ngay cả khi breaker của nó đang OPEN.

**Đề xuất:**
- **Luật `B` mới trong §6.2**, đặt sau luật 3 và trước luật 4, chỉ cho rule có khai `backendPath: data.backend` (tức `GET /api/v1/search`). Điều kiện: cả hai status 200 và giá trị tại `data.backend` khác nhau. Khi đó:
  - outcome **`skip_backend`**;
  - `diffs: ["backend: nest=<x> go=<y>"]`;
  - **không** tính vào ngưỡng;
  - report thêm cột `skip_backend`, tách theo hai chiều `nest_es/go_fts` và `nest_fts/go_es`;
  - cờ mới `-max-skip-backend-pct 2`, vượt thì exit 1.
- **Cả hai FTS thì so bình thường**: cùng DB, có thứ tự. Cả hai ES thì so bình thường, kèm volatile của mảng search.
- **Truy vết:** Go log `search.fallback_triggered` với `reason ∈ {error, timeout, open}` và `cb_state` (from/to đúng), nối với results.jsonl qua `correlationId` (P3). Không thêm header chẩn đoán, trừ khi chủ dự án muốn.
- **Proxy:** không bắn mirror khi Nest trả 429. Luật 2 đã coi các cặp này là `skip_429`, nên bỏ bản mirror chỉ đỡ tải và bớt lệch luồng vào breaker.
- **Trafficgen:**
  - kịch bản `/search` mặc định **không** chứa input làm ES trả 4xx (`limit>10000`, cursor bịa);
  - thêm một kịch bản riêng, nhịp ≤1 request/10 s, chạy tách phiên, để phủ nhánh "ES 4xx → FTS ở cả hai bên";
  - lưu ý các input đó cũng đẩy breaker của Nest dev.

---

## 2. TOKENBUCKET

### 2.1 Áp vào đâu, theo thứ tự nào

- **Decorator:**
  - controller `@Public()` cấp lớp (`search.controller.ts:39`);
  - `@TokenBucket({ name: 'search' })` ở `:48`, `{ name: 'suggest' }` ở `:58`, `{ name: 'popular' }` ở `:65`.
- **Guard:** `TokenBucketGuard` là `APP_GUARD` toàn cục (`throttler.module.ts:16`). Route không có metadata thì guard là no-op (`token-bucket.guard.ts:28-31`).
- **Thứ tự** (ADR-001 đã probe bằng log runtime): `JwtAuthGuard` (@Public nên `return true` **trước khi** gán `req.user`, `jwt-auth.guard.ts:30-35`) → `RateLimitGuard` (ZADD) → **TokenBucketGuard** → FeatureFlag (no-op) → Csrf (GET bỏ qua) → **ValidationPipe** → handler.
- **[PROBE-NEST]** xác nhận:
  - 400 validation vẫn tiêu token và **có** header (suggest `q=a`: Remaining 298);
  - **HEAD** cũng tiêu token (Remaining 297).
  - Burst 32 request popular: ZSET `rate_limit:10.250.0.9:/api/v1/search/popular` có **32** phần tử. RateLimitGuard chạy cho cả 2 request bị TokenBucket từ chối, khớp thứ tự RL trước TB.

### 2.2 Cấu hình và key

| name | tier dùng thật (public nên luôn `anon`) | Env (cùng tên ở Go) | PEXPIRE |
|---|---|---|---|
| `search` | rate 1.0/s, capacity 60 | `THROTTLER_SEARCH_ANON_RATE/CAP`; tier `auth` 2.0/120 không bao giờ tới | ceil(60/1·2000) = **120000 ms** |
| `suggest` | 5.0/s, 300 | `THROTTLER_SUGGEST_RATE/CAP` | 120000 |
| `popular` | 0.5/s, 30 | `THROTTLER_POPULAR_RATE/CAP` | 120000 |

Nguồn: `throttler.config.ts:25-38`; `pickTier` ở `token-bucket.guard.ts:66-83` rơi xuống `cfg.routes[name].anon`. `THROTTLER_FAIL_OPEN` mặc định `true` (`:25`, `env.validation.ts:94`). `.env` dev không override khoá nào.

**Key:** `tb:<name>:<req.user?.id ?? req.ip>` (`token-bucket.guard.ts:38-39`), với `req.ip` là phần tử **phải nhất** của XFF (trust proxy 1). **[PROBE-NEST/REDIS]**
- XFF `1.1.1.1, 10.250.0.4` cho key `tb:suggest:10.250.0.4`.
- Không có XFF cho `tb:popular:::ffff:127.0.0.1`. Go sẽ ra `tb:popular:127.0.0.1`, cùng loại với ID-005.
- Go đã có `redis.Keys.TokenBucket(name, subject)` = `"tb:%s:%s"` (`internal/platform/redis/keys.go`).

### 2.3 Lua nguyên văn

`throttler/token-bucket.lua`. SHA1 là `aaf85aa75566f0f94d53665f884e56bb96504181`, giống bản trong dist. **[PROBE-REDIS]** `SCRIPT EXISTS aaf85aa7…` trả `1`: script đã nằm trong Redis dev.
```lua
-- KEYS[1]  bucket key
-- ARGV[1]  capacity
-- ARGV[2]  refillPerSec
-- ARGV[3]  cost
-- ARGV[4]  now (ms, client-supplied to avoid TIME round-trip in cluster mode)
local key      = KEYS[1]
local capacity = tonumber(ARGV[1])
local rate     = tonumber(ARGV[2])
local cost     = tonumber(ARGV[3])
local now      = tonumber(ARGV[4])

local data    = redis.call('HMGET', key, 'tokens', 'updated')
local tokens  = tonumber(data[1]) or capacity
local updated = tonumber(data[2]) or now

local elapsedSec = math.max(0, (now - updated) / 1000)
tokens = math.min(capacity, tokens + elapsedSec * rate)

local allowed = 0
if tokens >= cost then
  tokens = tokens - cost
  allowed = 1
end

redis.call('HMSET',  key, 'tokens', tokens, 'updated', now)
redis.call('PEXPIRE', key, math.ceil((capacity / rate) * 1000 * 2))

local resetMs = 0
if allowed == 0 then
  resetMs = math.ceil(((cost - tokens) / rate) * 1000)
end

return { allowed, math.floor(tokens), resetMs }
```

**Cách gọi** (`token-bucket-redis.store.ts:36-64`):
- `EVALSHA sha 1 <key> String(capacity) String(rate) String(cost=1) String(Date.now())`.
- Gặp `NOSCRIPT` thì `SCRIPT LOAD` rồi `EVALSHA` lại. Load lúc boot hỏng thì dùng `EVAL`.
- Bị từ chối vẫn ghi HMSET và PEXPIRE.

**Trạng thái Redis [PROBE-REDIS]:**
- `tb:suggest:10.250.0.2` là HASH `tokens=297.16999999999996 updated=1790675283159`: số thực, 17 chữ số có nghĩa.
- `tb:popular:10.250.0.9` sau khi bị chặn: `tokens=0.06199999999999989`, PTTL 115383.

### 2.4 Header, trên **mọi** response đã qua TB (200, 400, 429, lỗi trong handler)

`token-bucket.guard.ts:85-93`:

| Header | Công thức | Ví dụ đã probe |
|---|---|---|
| `X-RateLimit-Limit` | `capacity` | `30` / `300` / `60` |
| `X-RateLimit-Remaining` | `max(0, floor(tokens))` sau khi trừ | `29`, `299`, `298` (400), `297` (HEAD) |
| `X-RateLimit-Reset` | `ceil((Date.now() + resetMs)/1000)`, epoch **giây**. `Date.now()` gọi **lần 2**, sau Lua. Khi cho qua thì resetMs=0, nên chỉ là "giây hiện tại làm tròn lên" | `1790675284` khi now≈1790675283,1 s. Lúc 429: `1790675305` |
| `Retry-After` | `ceil(resetMs/1000)`, **chỉ khi** `resetMs>0 && remaining===0`, tức chỉ khi bị từ chối | `2`. Request thứ 30 (Remaining 0, được cho qua) **không** có Retry-After |

Thứ tự byte ở Nest: header CORS/helmet, rồi `X-Correlation-ID`, rồi 3–4 header RL, rồi `Content-Type`, `Content-Length`, `ETag` (cả trên 429). `capture-golden.sh` đã coi `x-ratelimit-remaining`, `x-ratelimit-reset`, `retry-after` là volatile; `x-ratelimit-limit` thì không.

### 2.5 Khi bị từ chối: 429

**[PROBE-NEST]**, burst 32 request `GET /api/v1/search/popular` với XFF 10.250.0.9. Request 1–30 cho 200, Remaining 29 xuống 0. Request 31 và 32 cho:
```
HTTP 429
x-ratelimit-limit: 30 ; x-ratelimit-remaining: 0 ; x-ratelimit-reset: 1790675305 ; retry-after: 2
content-type: application/json; charset=utf-8 ; etag: W/"58-…"
{"success":false,"data":null,"msg":"Rate limit exceeded for 'popular'. Retry after 2s."}
```
- Message: `throttler.exceptions.ts:11`, `Rate limit exceeded for '<name>'. Retry after <ceil(resetMs/1000)>s.`.
- `HttpExceptionFilter` lấy `body.message` (`http-exception.filter.ts:30-32`) để ra envelope `{success,data,msg}`.
- Guard còn log warn `{event:'throttler_deny', name, key, remaining:0, reset_ms}`. `key` chứa IP.
- Giá trị `n` theo route: search luôn `1s.`; suggest luôn `1s.`; popular `1s.` hoặc `2s.`.

### 2.6 Lỗi Redis và fail-open

- `token-bucket-redis.store.ts:58-63`: chỉ khi `message` chứa `ECONNREFUSED`, `Connection is closed` hoặc `READONLY` thì ném `RedisUnavailableError`. Guard khi đó (`:58-61`) log `throttler_fail_open` và **cho qua, không gắn header**. Mọi lỗi khác được ném lại, ra 500 `{"success":false,"data":null,"msg":"Internal server error"}`.
- **[CODE] Hành vi thực tế khi Redis sập.** ioredis mặc định bật offline queue và `maxRetriesPerRequest=20` (`redis.service.ts:15-20` không đổi gì). Lệnh chờ reconnect rồi hỏng với `MaxRetriesPerRequestError`, chuỗi này không khớp 3 chuỗi con trên, nên ra **500** sau hàng chục giây (khớp KS-R16, ID-008).
- `READONLY` (replica) thì fail-open.
- **Go phải so chuỗi con theo đúng chữ.** go-redis trả `dial tcp …: connect: connection refused` (chữ thường), nên ra 500, khớp Nest. **Không** được map ngữ nghĩa (`errors.Is(err, syscall.ECONNREFUSED)`), vì làm vậy Go sẽ trả 200 đúng lúc Nest trả 500. Lỗi server `READONLY …` thì cho qua.

### 2.7 Mirror (Go bỏ TokenBucket khi mirror)

- Không ghi `tb:*`, nên bucket của người dùng thật ở Nest giữ nguyên.
- Bản mirror của Go không bao giờ 429, không có header `X-RateLimit-*`. Differ sống không so header (`differ.go:71`), nên không sinh diff.
- Nest 429 thì cặp đó là `skip_429` (luật 2).
- **Hệ quả phụ:** request Nest đã từ chối vẫn được Go xử lý đủ (ES, FTS, breaker). Đề xuất proxy bỏ mirror khi Nest trả 429 (§1.6).
- Sau cắt: Go ghi đúng key và state mà Nest đọc (cùng Lua), nên rollback liền mạch. Lệch đồng hồ giữa host Nest và host Go chỉ đáng kể đúng lúc chuyển mode.

### 2.8 Đề xuất Go

- Đặt trong **`internal/platform/ratelimit`** (file `tokenbucket.go`, `//go:embed token_bucket.lua`). Package này đã nằm trong allowlist mirror (`policy_test.go:174-179`), nên khỏi nới luật.
- File Lua chép **từng byte**. Có test khoá `sha1 == aaf85aa75566f0f94d53665f884e56bb96504181`.
- Dùng `goredis.NewScript(src).Run` (EVALSHA, NOSCRIPT thì EVAL; kết quả tương đương).
- Tham số:
  - `capacity` qua `strconv.Itoa`;
  - `rate` qua `strconv.FormatFloat(r,'f',-1,64)` (ra "1", "0.5", "5" như `String()` của JS);
  - `cost` là "1";
  - `now` là `clock.NowUTC().UnixMilli()`.
- Chuỗi guard: `guard.Set` thêm `TB` và một cách bọc `PublicTB(name)` = `DecodePathParams(RL(TB(next)))`, đúng thứ tự ADR-001.
- Subject: `authn.UserFrom` nếu có, nếu không thì `httpx.ClientIP`.
- `mirror.Is` thì chuyển thẳng qua `next`.
- Header gắn **trước** `next` (còn nguyên trên 400/500 của handler). Reset lấy `now` gọi lại sau Lua.
- Bị từ chối: `WriteErr(429, fmt.Sprintf("Rate limit exceeded for '%s'. Retry after %ds.", name, ceil(resetMs/1000)))` và log warn `throttler_deny`.
- Config thêm `THROTTLER_FAIL_OPEN`, `THROTTLER_{SEARCH_ANON,SEARCH_AUTH,SUGGEST,POPULAR}_{RATE,CAP}`. Parse bool như `bool()` của Nest: chỉ `'true'` hoặc `'1'`.

---

## 3. CLIENT ES

### 3.1 Nest (`elasticsearch-client.provider.ts:12-26`; `.env`: `ELASTICSEARCH_REQUEST_TIMEOUT_MS=3000`, `ELASTICSEARCH_MAX_RETRIES=2`)

`new Client({ node, requestTimeout, maxRetries, compression: true })`, một singleton dùng chung cho search, suggest, health và sync. Ngữ nghĩa của @elastic/transport 8.4.1 **[CODE]**:

| Mặt | Hành vi | Trích |
|---|---|---|
| Số lần thử | `maxRetries=2`, tức tối đa **3** lần, **không backoff** giữa các lần | Transport.js:411-541 |
| Có retry | `TimeoutError`, `ConnectionError`, HTTP **502/503/504** (đánh dấu node chết) | :475-484, :520-537 |
| Không retry | `ResponseError` (mọi 4xx/5xx khác, kể cả 400, 429, 500), `DeserializationError`, `NoLivingConnectionsError`, `ProductNotSupportedError`, `RequestAbortedError` | :512-519 |
| Timeout | `requestTimeout` 3000 cho **mỗi lần thử**: undici `headersTimeout` = `bodyTimeout` = 3000 | UndiciConnection.js:68-69 |
| Pool | Một node, `WeightedConnectionPool` "trả connection kể cả khi đã chết", nên retry vẫn đánh vào cùng node | WeightedConnectionPool.js:62 |
| Nén | Body gzip (`content-encoding: gzip`), `accept-encoding: gzip,deflate` | Transport.js:217, :384-403 |
| Sniff | Tắt (`sniffOnStart/Interval/OnConnectionFault` đều false mặc định) | client.js:122-125 |
| Product check | Header `x-elastic-product: Elasticsearch` trên 2xx; header tương thích `compatible-with=8` | client.js:232-238 |
| Theo từng request | `es.search({index:'products', body})`, **không** có options hay signal (fallback-probe: `nargs=1`) | search.service.ts:215, search-suggest.service.ts:49 |

**Hệ quả:**
- `/search`: timeout 1500 của breaker luôn đến trước 3000, nên retry-on-timeout không ảnh hưởng người gọi. ES từ chối kết nối thì retry ×2 ngay rồi lỗi trong vài ms, và rơi xuống FTS.
- `/suggest`: ES treo thì 3 × 3 s rồi mới 500.

### 3.2 Đề xuất Go: dùng **go-elasticsearch v8.19.7 đã có**

Không cần dependency mới: go.mod đã require, `internal/platform/es/es.go:18-19` đang dùng. Dùng một client duy nhất cho health và search, giống provider Nest; hiện Go dựng client chỉ với `Addresses`, nên đang mặc định 3 retry và không có timeout.
```go
tr := http.DefaultTransport.(*http.Transport).Clone()
tr.ResponseHeaderTimeout = time.Duration(c.ESRequestTimeoutMS) * time.Millisecond // ≈ undici headersTimeout
elastic.Config{
  Addresses: []string{c.ElasticsearchNode},
  MaxRetries:   c.ESMaxRetries,           // 2. CHÚ Ý: go-elasticsearch coi 0 là mặc định 3
  DisableRetry: c.ESMaxRetries == 0,      // ⇒ 0 phải map sang DisableRetry
  RetryOnStatus: []int{502, 503, 504},    // = Nest (cũng là mặc định Go; ghi rõ)
  RetryOnError: func(_ *http.Request, err error) bool { // mặc định nil = retry MỌI lỗi, kể cả context
    return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) },
  RetryBackoff: nil,                      // Nest không chờ
  CompressRequestBody: true,              // parity, không quan sát được
  DiscoverNodesOnStart: false,            // không sniff
  Transport: tr,
}
```
- `res.IsError()` map sang lỗi kiểu `ResponseError{Status, Body}`, tính failure của breaker.
- Env thêm `ELASTICSEARCH_REQUEST_TIMEOUT_MS` (mặc định 3000, ≥500) và `ELASTICSEARCH_MAX_RETRIES` (mặc định 2, ≥0), cùng tên với Nest.
- Chỉ đọc alias `products` (`constants/search-events.ts:1`). Nên có seam cấu hình tên alias chỉ cho test (§5).
- Go decode số của ES về `float64` (tiền là JSON number). `nextCursor` = base64url của `JSON.stringify(sort)` phải in số giống JS; `_score` là float. Việc này thuộc mảng search, ghi ở đây để nhớ.

**Stdlib (net/http + JSON)** cũng được, khoảng 150 dòng: tự làm retry, gzip, product check. Không có lợi gì khi dependency đã có sẵn và chi phí type-check đã phải trả (spec §8.1). Không khuyến nghị.

---

## 4. P6 (MaskDeep và log)

### 4.1 Hiện trạng Go

- `internal/platform/log/log.go:62-79` (`maskAttr`) chỉ che:
  - `KindString` theo tên khoá;
  - `KindGroup` đệ quy;
  - `KindAny` thì chuyển cho `MaskDeep`.
- `pii.go:60-80` (`MaskDeep`) chỉ đi vào `map[string]any` và `[]any`, và chỉ che giá trị **chuỗi** nằm dưới khoá PII.

**[PROBE-OFFLINE]** Chạy bằng `go test -overlay` trên package thật; repo không bị ghi, git status sạch.

| Attr | Go in ra | Nest (`maskPiiDeep`) |
|---|---|---|
| `slog.Any("user", userDTO{Email:"foo@bar.com",Phone:"0912345678"})` | `{"ID":"u1","email":"foo@bar.com","Phone":"0912345678"}` **LỘ** | che `email` nếu khoá là `email` |
| `*struct` | lộ như trên | che |
| `map[string]string{"email":…,"password":"p@ss"}` | **LỘ** cả hai | che |
| `map[string]any{"inner": map[string]string{"token":"abc"}}` | **LỘ** | che |
| `map[string]any{"address": map{…}}` | Go đệ quy vào, `street` giữ nguyên | Nest thay nguyên khối bằng `********` |
| `map{"phone": 912345678}`, `slog.Int("phone", 912345678)` | **LỘ** | Nest che số (`String(v)` rồi định dạng phone) |
| `slog.Any("token", []string{"abc"})` hay `[]any` | **LỘ** | `********` |
| `slog.Any("password", Stringer("hunter2"))` | **LỘ** | `********` |
| `slog.String("q", "nguyen van a 0912345678")`, `query` | giữ nguyên | giữ nguyên (không phải khoá PII) |

### 4.2 Log nào của Go sẽ chứa `q`

`q` không phải khoá PII ở cả hai bên, nên che theo khoá không đụng tới nó.

1. **Đã có từ lát 1a:**
   - `AccessLog` ghi `url = r.URL.RequestURI()`, gồm cả query (`middleware/accesslog.go:50`), mọi request kể cả mirror;
   - `recover.go:20` ghi tương tự;
   - differ ghi `uri` vào `test/shadow/results.jsonl` (`differ.go:159,178`).
   - Nest cũng ghi `url` kèm query (`logging.interceptor.ts:28,42,58`). Hai bên ngang nhau.
2. **Khi port search:**
   - `search.executed` `{query,resultCount,backend,degraded,cacheHit}`;
   - `search.zero_result` `{query}`;
   - `search.fallback_triggered` `{query,error}`: `error` có thể lặp lại chữ của ES;
   - log cache hỏng hay nhả lock của suggest: key `search:suggest:*:<q thường>` chứa q;
   - `throttler_deny` có `key` chứa IP.
3. Bảng `search.search_log` lưu `query.slice(0,200)` dạng thô, đúng như Nest.

### 4.3 Đề xuất

Việc này làm **trước khi mount route search đầu tiên**, không chỉ trước log `search.*`.
- **(A', khuyến nghị)** Trong `maskAttr`, `KindAny` không phải `map[string]any`/`[]any`/`error` thì chuẩn hoá bằng **JSON round-trip** (`json.Marshal` rồi `Unmarshal` vào `any`) trước khi `MaskDeep`. Cách này phủ struct, con trỏ, map/slice có kiểu và tag json.
- Sửa `MaskDeep` cho ngang Nest `maskValue`:
  - khoá PII với giá trị số hay bool thì format rồi che;
  - khoá PII với map hay slice thì `********`;
  - khoá PII với `KindInt64/Float64/Bool` ở cấp attr cũng che.
- Thêm ca đỏ và ca xanh như bảng trên.
- **(B, bổ sung, tuỳ chọn)** Luật `test/arch` cấm `slog.Any` với kiểu tĩnh là struct, map có kiểu hay slice trong `internal/search/**`. Log `query` luôn bằng `slog.String`.
- **Không** tự ý che `q`: Nest ghi thô. Việc có che hay băm `q` là quyết định của chủ dự án.

---

## 5. CI

### 5.1 Hiện trạng

`.github/workflows/ci.yml` có 3 job:
- `unit`;
- `integration`: service `postgres:16.15` và `redis:7`, **không có ES**; env `ELASTICSEARCH_NODE: http://localhost:9200` trỏ vào chỗ không có gì;
- `schema-drift`.

`make test-int` chạy `./internal/... ./cmd/... ./test/integration/...`, gồm `cmd/api/golden_fixture_test.go`.

**Hệ quả:** golden của `/search/suggest` hay nhánh ES của `/search` replay trên CI sẽ bị từ chối kết nối, ra 500 hoặc FTS, nên đỏ.

### 5.2 Muốn có ES thì cần gì

- **Image có ICU.** Index dùng `icu_tokenizer`/`icu_folding` (**[PROBE-ES]** `_settings`; `product-index.config.ts:1-31`). Image chính thức không có plugin này. Dev build theo `flash-sale/docker/elasticsearch/Dockerfile` (`FROM elasticsearch:8.19.15` + `elasticsearch-plugin install --batch analysis-icu`). `docker history`: lớp plugin 13,5 MB, image giải nén 2,18 GB.
- **Service container của GitHub không build Dockerfile và không đổi `command` được.** Còn ba cách:
  1. build trong một step: `docker build`, hoặc `docker run … bash -c "bin/elasticsearch-plugin install --batch analysis-icu && exec /usr/local/bin/docker-entrypoint.sh"`; phải tải plugin từ artifacts.elastic.co mỗi lần, trừ khi cache;
  2. image dựng sẵn trên GHCR: cần quyền packages và credentials cho service;
  3. cache `docker save` bằng `actions/cache`.
- **Chi phí** (ước lượng, **chưa đo** trên runner): kéo image khoảng 0,7–1 GB nén, 20–60 s; ES single-node khởi động khoảng 30–60 s với heap 512m–1g; tạo index và bulk vài doc thì dưới 1 s.
- **Mapping/settings:** chụp `GET products/_mapping` và `_settings` (chỉ đọc). Bỏ `uuid`, `creation_date`, `provided_name`, `version`, `routing`; giữ `number_of_shards 1`, `replicas 0`, `analysis`. Mapping `dynamic: strict`, nên doc phải lấy đúng từ index.

**Dữ liệu fixture (các phương án):**
- **(a) Tập con** [PROBE-ES]: có 7 doc seed thuộc shop `5b1b0000-0000-7000-8000-000000000104` (`_count` prefix `5b1b` = 7). Chụp `_source` của chúng bằng `_search` term `shopId`, cùng lượt với golden, vào `test/golden/fixtures/es-<hash>.json`. CI tạo index `products_golden` + alias `products`, bulk, rồi refresh.
  - **Giới hạn quyết định:** `_score` (BM25) phụ thuộc thống kê toàn index. Vì vậy chỉ những golden sau là tất định:
    - có filter `shopId` seed;
    - sort ∈ {`price_asc`, `price_desc`, `newest`, `rating`}. `relevance` và `sold` có `_score` trong sort, nên cả `nextCursor` cũng lệch;
    - `items ≥ 3`, vì `didYouMean` (term suggester, `suggest_mode: popular`) phụ thuộc tần suất từ trên toàn index.
- **(b) Snapshot đủ 50 007 doc** [PROBE-ES, ước từ 500 doc]: khoảng **54 MB NDJSON, khoảng 5,1 MB gzip** cho mỗi lần chụp đưa vào git. Bulk trên CI chắc khoảng 30–60 s (chưa đo). Phủ được cả relevance.
- **(c) Dựng doc từ fixture `product_view` bằng mapper của Nest:** phải port mapper của pipeline sync (SP4/SP6) sớm, dễ trôi. Không khuyến nghị.

### 5.3 Bảng phương án

| PA | Phủ trên CI | Chi phí thêm | Ghi chú |
|---|---|---|---|
| **A: không ES** | 400 validation, 429 TB, popular (PG+Redis), **FTS** (ES trỏ `http://127.0.0.1:9` cho tất định: từ chối nhanh, breaker, FTS), suggest 500 khi ES chết | 0 | Nhánh ES chỉ kiểm ở phiên shadow và `make test-int` local (skip phải **báo to** như job schema-drift). Golden FTS và suggest-500 phải chụp được từ Nest (xem câu hỏi Q2) |
| **B: job `search-es` riêng + tập con (a)** | A + nhánh ES với sort không có điểm, lọc shop seed | khoảng 2–4 phút mỗi run (ước), lọc theo path (`internal/search/**`, `test/golden/**`) | Khuyến nghị. Plumbing: loại fixture `es:` trong `requests.yaml`, `capture-golden.sh` chụp `_source` + mapping cùng lượt, seam alias |
| **C: B + snapshot (b)** | + relevance, sold, didYouMean | như B + bulk khoảng 1 phút + 5 MB git mỗi lần chụp | Chỉ khi thấy relevance quan trọng trước cutover |

### 5.4 Việc kèm cho golden và CI (thuộc plan 1d)

- `ipRieng` (`cmd/api/ratelimit_integration_test.go:56-71`) mới dọn `rate_limit:*`. Cần dọn thêm `tb:<name>:<ip>` (TTL 120 s, không hại nhưng bẩn).
- Chốt `TestGoldenFixture_MoiRuleShadowGoCoGolden` đòi mỗi rule shadow/go có golden kèm fixture. Suggest không đọc bảng PG nào, nên cần loại fixture ES, hoặc chấp nhận golden 400/500 kèm fixture rỗng.
- Đặt `ELASTICSEARCH_NODE` của job integration thành cổng chết cố định, để hành vi nhánh FTS tất định (không phụ thuộc thứ gì đang nghe ở `:9200`).

---

## 6. Lệnh tái lập (chỉ đọc, không login)

- **Header TB:** `python3 nestget.py '/api/v1/search/suggest?q=ao' GET 10.250.0.2`, rồi `docker exec flashsale_redis redis-cli HGETALL tb:suggest:10.250.0.2` và `PTTL`.
- **429:** 31 lần `GET /api/v1/search/popular` với cùng một XFF riêng trong khoảng 1 s (`probe-F-429.txt`).
- **SHA Lua:** `sha1sum backend/src/throttler/token-bucket.lua` và `redis-cli SCRIPT EXISTS aaf85aa75566f0f94d53665f884e56bb96504181`.
- **Breaker:** `/home/ddevtk/.nvm/versions/node/v24.15.0/bin/node breaker-probe.js` và `fallback-probe.js`.
- **P6:** `go test -overlay overlay.json -run TestProbeP6 -v ./internal/platform/log/`.
- **ES:** `python3 esget.py /products/_settings`; `python3 espost.py /products/_count '{"query":{"prefix":{"productId":"5b1b"}}}'`.

## Kết quả phản biện (Mảng Nền hạ tầng: breaker, TokenBucket, client ES, P6, CI)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| TB-1 | Header TokenBucket thật của Nest trên route search: X-RateLimit-Limit=capacity; X-RateLimit-Remaining=max(0,floor(tokens)); X-RateLimit-Reset=ceil((Date.now()+resetMs)/1000), tính bằng epoch giây (khi cho qua thì chỉ là giây hiện tại làm tròn lên); Retry-After=ceil(resetMs/1000) CHỈ khi bị từ chối. 429 trả envelope {"success":false,"data":null,"msg":"Rate limit exceeded for '<name>'. Retry after <n>s."}. | có | đứng vững |
| TB-2 | Key TokenBucket là tb:<name>:<req.ip>, với req.ip là phần tử phải nhất của XFF; không có XFF thì là ::ffff:127.0.0.1. Route public luôn dùng tier anon: search 60/1s, suggest 300/5s, popular 30/0.5s; PEXPIRE 120000 ms cho cả ba. Redis HASH {tokens: số thực 17 chữ số, updated: ms}. Request bị từ chối vẫn ghi HMSET và PEXPIRE. | có | **BỊ BÁC** — xem bản sửa |
| TB-3 | TokenBucket chạy trước ValidationPipe và sau RateLimitGuard. Request 400 validation và HEAD vẫn tiêu token và vẫn có header X-RateLimit-*. Request bị TokenBucket từ chối đã bị RateLimitGuard ZADD từ trước. | có | đứng vững |
| TB-4 | Go có thể dùng lại token-bucket.lua từng byte. SHA1 aaf85aa75566f0f94d53665f884e56bb96504181 đã được Nest nạp trong Redis dev; go-redis Script.Run (EVALSHA, NOSCRIPT thì EVAL) cho kết quả tương đương. | có | đứng vững |
| BR-1 | Breaker es-search thực tế: timeout 1500, errorThresholdPercentage 50 (so sánh nghiêm >), volumeThreshold 5, 10 bucket × 1000 ms (quay theo setInterval tính từ lúc tạo breaker, tức lần fire đầu), resetTimeout 30000, KHÔNG có errorFilter, capacity vô hạn, không warmUp, không abortController. | có | đứng vững |
| BR-2 | Máy trạng thái opossum cần port 1:1: fires được đếm lúc gọi (kể cả khi OPEN bị reject); chỉ xét mở tại thời điểm failure; fires<5 thì không mở; HALF_OPEN tự tới 30 s sau open, không cần request; HALF_OPEN cho đúng 1 lượt thử, request đồng thời khác bị 'Breaker is open'; lượt thử lỗi hoặc timeout thì OPEN lại với hẹn giờ 30 s mới; stats KHÔNG reset khi đóng (reject vẫn nằm ở mẫu số). | có | chưa phản biện |
| BR-3 | Timeout 1500 ms của breaker KHÔNG huỷ request ES: caller bị reject 'Timed out after 1500ms' (ETIMEDOUT) và fallback chạy lúc +1500 ms, còn action ES vẫn chạy tới cùng và kết quả bị bỏ. Timeout tính cả failure lẫn timeout. | có | chưa phản biện |
| BR-4 | Fallback: MỌI rejection của breaker (ES lỗi kể cả 4xx do input, TypeError khi map, timeout, 'Breaker is open') đều log warn search.fallback_triggered {query, error} rồi gọi SearchFallbackService.search(dto) (Postgres FTS). Khi OPEN, ES không được gọi. Kết quả degraded không cache; fallback ném lỗi thì ra 500. | có | chưa phản biện |
| BR-5 | Input của người dùng ẩn danh làm ES trả 400 (limit>10000; cursor base64url của mảng sai độ dài) là ResponseError, transport không retry, nên tính failure của breaker. 5 request như vậy trong 10 s mở breaker 30 s cho mọi người dùng của process. | có | chưa phản biện |
| ES-1 | Client ES của Nest: maxRetries 2 (tối đa 3 lần thử, không backoff), requestTimeout 3000 cho mỗi lần thử (headers/body timeout của undici), retry khi TimeoutError, ConnectionError, 502/503/504; không retry ResponseError và RequestAbortedError; compression gzip; không sniff; có product check. | không | chưa phản biện |
| ES-2 | go-elasticsearch v8.19.7 đã là dependency trực tiếp (go.mod; internal/platform/es/es.go:18-19), nên không cần chủ dự án duyệt dependency mới. Nhưng MaxRetries=0 bị hiểu là mặc định 3, và RetryOnError=nil retry mọi lỗi kể cả lỗi context; phải cấu hình tường minh (DisableRetry, RetryOnError, ResponseHeaderTimeout 3s). | không | chưa phản biện |
| TB-5 | TokenBucket chỉ fail-open khi message lỗi chứa ECONNREFUSED, 'Connection is closed' hoặc READONLY; lỗi khác ra 500. Với ioredis mặc định (offline queue, maxRetriesPerRequest 20), Redis sập cho MaxRetriesPerRequestError nên thực tế ra 500. Go phải so chuỗi con theo đúng chữ (go-redis trả 'connection refused' chữ thường, nên cũng 500); không được map ngữ nghĩa ECONNREFUSED sang fail-open. | không | chưa phản biện |
| P6-1 | MaskDeep/maskAttr của Go để lộ PII ở những chỗ Nest che: struct hay *struct có field email, map[string]string, map[string]any lồng map có kiểu, số (slog.Int hoặc int trong map) dưới khoá phone, []string/[]any hay Stringer dưới khoá token/password, khối map dưới khoá address. | có | chưa phản biện |
| P6-2 | q đã được ghi thô trong log từ trước khi có log search: AccessLog của Go ghi url=RequestURI (gồm query) cho mọi request, kể cả mirror; Nest LoggingInterceptor cũng ghi url kèm query, và các log search.executed/zero_result/fallback_triggered có query. q không phải khoá PII ở bên nào. | không | chưa phản biện |
| CI-1 | CI hiện không có ES (chỉ postgres:16.15 và redis:7, ELASTICSEARCH_NODE trỏ localhost:9200 trống). Index của Nest bắt buộc có plugin analysis-icu (icu_tokenizer/icu_folding), nên cần image tự build (lớp plugin 13,5 MB, image dev 2,18 GB giải nén). ES dev có 7 doc seed thuộc shop 5b1b…0104. Snapshot đủ 50 007 doc khoảng 54 MB NDJSON, 5,1 MB gzip. | có | chưa phản biện |
| DB-1 | search.search_log trên DB dev có 0 dòng và chỉ có partition 2026_05 và 2026_06 (không có DEFAULT). INSERT tháng 9 của Nest lỗi rồi bị nuốt, nên probe /search không tạo dòng nào. | có | chưa phản biện |
| BR-6 | /search/suggest không qua breaker: ES lỗi hay treo thì Nest trả 500 sau tối đa khoảng 3×3 s (retry). Chỉ /search có fallback FTS. | không | chưa phản biện |

**Bản sửa TB-2:**

Phần lõi đúng, nhưng có 3 chi tiết sai hoặc thiếu (đánh dấu [SỬA]).

1. Khoá (key). Guard tạo key `tb:<name>:<subject>`, với `subject = req.user?.id ?? req.ip` (token-bucket.guard.ts:38-39). Trên route @Public(), `req.user` không bao giờ được gán: JwtAuthGuard `return true` ở jwt-auth.guard.ts:35, trước khi tới dòng 68. Vì vậy subject luôn là `req.ip`, kể cả khi client gửi `Authorization: Bearer <rác>`.
   - [SỬA] Có XFF: `req.ip` được tính bởi Express 5.2.1, `trust proxy = 1` (main.ts:52), proxy-addr 2.0.7, forwarded 0.2.0. Giá trị là phần tử PHẢI NHẤT KHÔNG RỖNG của X-Forwarded-For. Cách tách: Node nối các dòng XFF lặp bằng ", ", rồi tách theo ",", chỉ cắt dấu cách 0x20 và bỏ phần tử rỗng. Giá trị KHÔNG được kiểm là IP. Ví dụ: `"1.1.1.1, "` cho `1.1.1.1`; `"garbage x"`, `"1.1.1.1:5555"` giữ nguyên văn; `XFF: ""` coi như không có XFF.
   - [SỬA] Không có XFF: `req.ip` là `socket.remoteAddress`. Nest nghe dual-stack `*:8100`, nên peer IPv4 127.0.0.1 cho key `…:::ffff:127.0.0.1`, còn peer IPv6 ::1 cho key `…:::1`. Như vậy `::ffff:127.0.0.1` KHÔNG phải giá trị cố định.

2. Tier. Route public luôn dùng tier anon, lấy từ config vì decorator chỉ có `{name}` (search.controller.ts:48,58,65; guard.ts:66-83). Giá trị lấy từ throttler.config.ts:27-38; .env và env của process 204375 không ghi đè:
   - search: capacity 60, rate 1 token/s;
   - suggest: capacity 300, rate 5 token/s;
   - popular: capacity 30, rate 0.5 token/s.
   Cách viết "300/5s" dễ hiểu nhầm thành "300 mỗi 5 giây"; thực chất là 5 token mỗi giây. Header X-RateLimit-Limit trả về lần lượt 60 / 300 / 30.

3. Hạn key. PEXPIRE = ceil(capacity/rate·1000·2) = 120000 ms cho cả ba route (lua:26).

4. Kiểu dữ liệu. Key là Redis HASH, HGETALL trả theo thứ tự `tokens`, `updated`.
   - `updated` là Date.now() (ms) của process Nest, gửi qua ARGV[4] (store.ts:38), không dùng TIME của Redis.
   - [SỬA] `tokens` KHÔNG phải "số thực 17 chữ số". Redis 7.4.9 đổi số Lua ra chuỗi theo dạng ngắn nhất mà vẫn khôi phục đúng giá trị (shortest round-trip), không theo %.17g:
     - số nguyên thì không có dấu chấm: `29`, `59`, `299`;
     - số lẻ có từ 1 đến 17 chữ số có nghĩa: `296.075`, `58.414`, `0.10400000000000253`.
   Go dùng lại nguyên file lua trên cùng Redis, nên định dạng này do Redis quyết định và tự khớp.

5. Request bị TokenBucket từ chối VẪN ghi HMSET (tokens đã cộng refill, không bị trừ; `updated` = now) và PEXPIRE lại 120000 (lua:25-26). Trả về:
   - status 429, body `{"success":false,"data":null,"msg":"Rate limit exceeded for 'popular'. Retry after 2s."}`;
   - header X-RateLimit-Limit, X-RateLimit-Remaining = 0, X-RateLimit-Reset (giây unix, làm tròn lên), Retry-After = ceil(resetMs/1000). Retry-After chỉ có khi resetMs > 0 và remaining === 0.

6. [BỔ SUNG] Thứ tự guard: RateLimitGuard (sliding window, key `rate_limit:<ip>:<path>`, mặc định 100 request / 60 s) chạy TRƯỚC TokenBucketGuard. Hệ quả:
   - request bị TokenBucket từ chối vẫn đã ZADD vào `rate_limit:*`;
   - request bị RateLimitGuard chặn thì không tới TokenBucket, nên không ghi `tb:*`. Với suggest (capacity 300), khi dồn dập thì RateLimitGuard (100/60 s) chặn trước.

<details><summary>Bằng chứng phản biện TB-2</summary>

SUY TỪ CODE (Nest, chỉ đọc; bản dist đang chạy khớp với src):

- **token-bucket.guard.ts**
  - :38-39 `const subject = req.user?.id ?? req.ip; const key = \`tb:${opts.name}:${subject}\``. dist/throttler/token-bucket.guard.js:49-50 giống hệt.
  - :66-83 pickTier: decorator chỉ có name, nên dùng `cfg.routes[name]`; `isAuth` false thì lấy `route.anon`.
  - :85-93 cách gắn header.
- **search.controller.ts:39** `@Public()` ở cấp class; :48/:58/:65 `@TokenBucket({ name: 'search'|'suggest'|'popular' })`.
- **jwt-auth.guard.ts:35** `if (isPublic) return true;` chạy trước :68 `request.user = …`. Chỉ có đúng một chỗ gán req.user trong src.
- **main.ts:52** `app.set('trust proxy', 1)`; dist/main.js:44 giống hệt.
- **throttler.config.ts:27-38**: search anon {rate 1.0, cap 60}; suggest {5.0, 300}; popular {0.5, 30}.
  - .env chỉ có NODE_ENV và PORT, không có THROTTLER_*.
  - `/proc/204375/environ` không có biến THROTTLER_*, REDIS_DB (grep exit=1).
- **token-bucket.lua**
  - :25 `HMSET key tokens … updated now` và :26 `PEXPIRE key ceil((capacity/rate)*1000*2)` chạy vô điều kiện, kể cả khi allowed = 0.
  - dist/throttler/token-bucket.lua trùng src (diff: LUA_SAME).
- **token-bucket-redis.store.ts:38** `String(Date.now())` là ARGV[4].
- **Thư viện**: forwarded@0.2.0 parse() chỉ bỏ 0x20 và bỏ phần tử rỗng. Express 5.2.1, proxy-addr 2.0.7.

CHẠY OFFLINE (scratchpad `…/ks1d/nen-ha-tang/tb2/xff.js`: Express 5.2.1 thật, trust proxy 1, nghe cổng ngẫu nhiên):

| Peer | XFF | req.ip |
|---|---|---|
| 127.0.0.1 | không có | `::ffff:127.0.0.1` |
| ::1 | không có | `::1` |
| 127.0.0.1 | `'1.1.1.1, 10.250.0.4'` | `10.250.0.4` |
| 127.0.0.1 | `''` | `::ffff:127.0.0.1` |
| 127.0.0.1 | `'garbage'` | `garbage` |
| 127.0.0.1 | `'1.1.1.1, garbage x'` | `garbage x` |
| 127.0.0.1 | `'1.1.1.1:5555'` | `1.1.1.1:5555` |
| 127.0.0.1 | `'1.1.1.1, '` | `1.1.1.1` |
| 127.0.0.1 | hai dòng `['1.1.1.1','2.2.2.2']` | `2.2.2.2` |

PROBE THẬT (python http.client tới :8100, sau đó `docker exec flashsale_redis redis-cli HGETALL/PTTL/TYPE`):

- **suggest?q=ao**, XFF `'1.1.1.1, 10.213.91.1'` → 200, header Limit 300 / Remaining 299 / Reset 1790676579. Key `tb:suggest:10.213.91.1`: type hash, `[tokens, 299, updated, 1790676578094]`, PTTL 119921. `updated` nằm trong cửa sổ client 578091..578095.
- **search?q=tb2probe**, XFF `10.213.91.2` → 200, Limit 60 / Remaining 59. Key `tb:search:10.213.91.2`: tokens 59, PTTL 119913.
- **search** kèm `Authorization: Bearer invalid`, XFF `10.213.91.5` → 200, Limit 60 (vẫn là tier anon). Key `tb:search:10.213.91.5`.
- **popular**, XFF `'1.1.1.1,10.213.91.3, '` → Limit 30. Key `tb:popular:10.213.91.3` (phần tử phải nhất KHÔNG RỖNG), PTTL 119915.
- **popular không XFF**:
  - qua 127.0.0.1 → `tb:popular:::ffff:127.0.0.1` (PTTL 119911);
  - qua `::1` → `tb:popular:::1` (tokens 29, PTTL 119795);
  - `tb:popular:127.0.0.1` không tồn tại (type none).
- **Thử bị từ chối** (popular, XFF 10.213.91.9):
  - request 1–30 trả 200; request 31 trả 429 với header Limit 30, Remaining 0, Reset 1790676590, Retry-After 2 và body `{"success":false,"data":null,"msg":"Rate limit exceeded for 'popular'. Retry after 2s."}`.
  - Ngay sau đó: tokens `0.10400000000000253`, updated 1790676587611, PTTL 119927.
  - Request thứ 32 (cách 0.5 s) cũng 429: tokens `0.36350000000000254` (= 0.104 + 0.519 s × 0.5), updated 1790676588130, PTTL 119923.
  - Kết luận: request bị từ chối vẫn ghi HMSET (có cộng refill, không trừ token) và PEXPIRE lại.
- **Thứ tự guard**: `ZRANGE rate_limit:10.213.91.9:/api/v1/search/popular 0 -1 | wc -l` = 32, tức cả 2 request bị TokenBucket từ chối cũng đã qua RateLimitGuard. Vậy RateLimit chạy trước TokenBucket.
- **Định dạng tokens**: `redis-server --version` = v=7.4.9. Đọc mọi key `tb:*` hiện có rồi so với %.17g:
  - `tb:suggest:10.250.77.13` = `296.075`, trong khi %.17g cho `296.07499999999999`;
  - `tb:search:10.229.2.1` = `58.414`, trong khi %.17g cho `58.414000000000001`;
  - các key khác là số nguyên `29`, `59`, `299`.
  - Giá trị `0.06199999999999989` người khảo sát đưa cũng là dạng ngắn nhất (%.17g sẽ ra `0.061999999999999889`).
  - Kết luận: Redis dùng dạng ngắn nhất mà vẫn khôi phục đúng giá trị, không phải "17 chữ số".

Bên Go (đọc, không sửa):
- `internal/platform/httpx/clientip.go:25-38` đã mô phỏng "phải nhất không rỗng". Comment :23-24 tự ghi nhận Go trả `1.2.3.4` còn Node trả `::ffff:1.2.3.4` khi không có XFF (chỉ gặp ở dev).
- `internal/proxy/proxy.go:290-300` (Rewrite) chép XFF nguyên văn, không nối thêm IP của proxy.

</details>

## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Q1 (CI cho nhánh ES). Chọn một trong ba: - A: không đưa ES vào CI. Golden trên CI chỉ gồm 400, 429, popular, FTS và suggest-500; nhánh ES chỉ kiểm ở phiên shadow và ở `make test-int` local, skip phải báo to. - B: thêm job `search-es` riêng, lọc theo path. ES 8.19.15 + analysis-icu dựng trong step (hoặc image trên GHCR, cần quyền packages). Index dựng từ fixture `_source` của 7 doc seed shop 5b1b…0104 cùng mapping/settings chụp từ dev. Chỉ có golden sort không dùng điểm và items ≥ 3. Tốn khoảng 2–4 phút mỗi run (ước, chưa đo). - C: như B, cộng snapshot đủ 50k doc (khoảng 5 MB gz vào git mỗi lần chụp) để phủ cả relevance. Khuyến nghị B (dựng image trong step, có cache), rơi về A nếu phút CI là vấn đề.
- Q2 (cách chụp golden nhánh FTS và suggest-500 từ Nest, vì em không được tắt ES dev). - (a) Chủ dự án cho phép chủ động trip breaker của Nest dev: 5 GET `/search?q=x&limit=10001` trong 10 s từ một XFF riêng. Breaker mở 30 s, chụp golden FTS trong cửa sổ đó. Trong 30 s này mọi người dùng dev bị degraded. - (b) Probe offline theo mẫu `scripts/probe/p-health-down.mjs`: app Nest tối giản với SearchController, SearchService, SearchFallbackService thật, Prisma thật chỉ đọc DB dev, ES trỏ cổng chết, cache và searchLog giả. Golden ghi rõ nguồn là probe. Khuyến nghị (b): tất định, không đụng trạng thái chung.
- Q3 (differ khi breaker hai bên lệch nhau, §13 hoãn). Đề xuất: - Thêm luật B và outcome `skip_backend` cho `GET /api/v1/search`: khi cả hai trả 200 mà `data.backend` khác nhau. Không tính vào ngưỡng; report tách theo chiều; gate `-max-skip-backend-pct 2`. - Truy vết qua log `search.fallback_triggered` (reason) và `cb_state` của Go, nối bằng correlationId. - Không thêm header chẩn đoán trên response mirror. Chủ dự án có muốn thêm header chỉ-khi-mirror (ví dụ `X-Shadow-Breaker`) không? Khuyến nghị: không.
- Q4 (timeout breaker có huỷ ES hay không). Nest KHÔNG huỷ: request ES chạy tiếp tới 3×3 s, kết quả bị bỏ. Đề xuất Go huỷ bằng context lúc 1500 ms. Client không quan sát được khác biệt, chỉ tải ES giảm. Có cần đăng ký sai khác trong `intentional-diffs.md` (mục "không quan sát được") không? Khuyến nghị: huỷ và đăng ký.
- Q5 (proxy khi Nest trả 429). Đề xuất proxy KHÔNG gửi bản mirror khi Nest trả 429 (luật 2 vẫn ghi `skip_429`, không có leg Go). Lý do: Go (bỏ TokenBucket khi mirror) sẽ không phải chạy ES/FTS cho request đã bị từ chối, và luồng vào breaker của Go gần với Nest hơn. Khuyến nghị: làm, trong lát 1d.
- Q6 (`q` trong log). Nest ghi `q` thô: LoggingInterceptor ghi url, cộng các log `search.*`. Go AccessLog đã ghi url thô từ 1a. Giữ parity ghi thô, hay che hoặc băm `q` trong log (sai khác chỉ ở log, không ở HTTP)? Khuyến nghị: giữ thô cho parity. Đồng thời vá P6 theo PA A' (JSON round-trip + MaskDeep che giá trị không phải chuỗi dưới khoá PII như Nest) trước khi mount route search đầu tiên.
- Q7 (vị trí package). Breaker đặt ở `internal/platform/breaker` (generic, SP4 dùng lại cho momo/vnpay/rabbit) — cần thêm vào danh sách platform đóng của `test/arch/policy_test.go`; TokenBucket đặt trong `internal/platform/ratelimit` để khỏi nới allowlist mirror. Chủ dự án có đồng ý nới danh sách module platform (ADR-004 §8.4) không? Khuyến nghị: đồng ý.

## Rủi ro

- Breaker chạy theo từng process: trong phiên shadow, Nest và Go gần như chắc chắn có lúc lệch `backend/degraded`. Nguồn lệch: Nest chỉ fire khi cache miss còn Go fire mọi bản mirror; request bị Nest chặn 429 vẫn được mirror; timeout quanh 1,5 s; pha bucket và hẹn giờ khác nhau. Không có luật `skip_backend` thì `/search` không thể đạt diff=0 mỗi khi ES chập chờn.
- Không thư viện breaker Go phổ biến nào (gobreaker, hystrix-go) tái tạo được: `fires` tính cả reject, stats không reset khi đóng, cửa sổ bucket 1000 ms neo lúc tạo, HALF_OPEN tự bật bằng hẹn giờ. Phải tự viết. Viết sai thì các ca biên (S2, S9, S10) lệch âm thầm, vì trạng thái breaker chỉ lộ qua `backend`.
- Người dùng ẩn danh trip được breaker bằng `limit>10000` hoặc cursor bịa: 5 request trong 10 s làm mọi người dùng bị degraded 30 s (DoS). Port nguyên thì phải đăng ký ở Rổ 2. Trafficgen không được vô tình sinh các input này trong phiên thường.
- Fail-open của TokenBucket: nếu Go map lỗi theo ngữ nghĩa (`errors.Is ECONNREFUSED`), Go trả 200 đúng lúc Nest trả 500 khi Redis sập. So chuỗi con theo đúng chữ thì khớp status, nhưng độ trễ khác xa: Nest vài chục giây do offline queue, Go khoảng 1 s. Cần đăng ký như ID-008.
- go-elasticsearch: `MaxRetries=0` bị hiểu là 3; `RetryOnError=nil` retry cả lỗi context đã huỷ; không có timeout cho từng lần thử nếu không đặt `ResponseHeaderTimeout`. Client health hiện tại (`es.New`) đang dùng mặc định (3 retry, không timeout), lệch cấu hình Nest.
- Golden nhánh ES không tất định trên index tập con: `_score` (BM25), `nextCursor` của sort relevance/sold (chứa `_score`), `didYouMean` (tần suất từ toàn index) và facets đều phụ thuộc toàn index. Chỉ golden lọc theo shop seed với sort không dùng điểm là tái lập được trên CI.
- CI hiện đặt `ELASTICSEARCH_NODE=http://localhost:9200` mà không có ES. Khi mount route search, golden suggest/ES sẽ đỏ, còn nhánh FTS phụ thuộc thứ gì đang nghe ở cổng đó. Cần đổi sang cổng chết cố định hoặc thêm job ES.
- P6: AccessLog và differ (`results.jsonl`) đã ghi `q` thô từ lát 1a, nên 'làm trước log đầu tiên có q' thực chất là trước khi mount route search. MaskDeep còn lộ struct, map có kiểu, số và slice dưới khoá PII: không phải lỗi của 1d, nhưng mọi log có cấu trúc thêm vào đều thừa hưởng lỗ hổng này.
- Golden replay: `ipRieng` chỉ dọn `rate_limit:*`, không dọn `tb:*` (TTL 120 s). Chốt 'mỗi rule shadow/go có golden kèm fixture' chưa có loại fixture cho ES, nên suggest bị kẹt nếu chưa bổ sung.
- Đang có tác tử khác probe `/search` cùng lúc: metrics Nest cho thấy `cb_calls_total{es-search,fail}=5` (ResponseError, không phải của em), `search_requests_total` khoảng 138. Breaker của Nest dev có thể mở giữa chừng và làm sai lệch quan sát của các mảng khác. Không có `cb_state_transitions` nên tới thời điểm đo breaker chưa mở.
- Log `cb_state` của Nest ghi `from: CLOSED` cả khi mở lại từ HALF_OPEN (`circuit-breaker.service.ts:68-72`). Nếu dashboard hay alert đối chiếu log hai bên thì Go ghi đúng sẽ lệch chữ. Không ảnh hưởng hợp đồng HTTP.

## Tác dụng phụ của lượt khảo sát

Tổng cộng 41 request tới Nest `http://localhost:8100` (đếm theo `requests.log` trong scratch), tất cả GET hoặc HEAD, không login:
- 2 × `GET /api/v1/metrics` (trước và sau);
- 34 × `GET /api/v1/search/popular`: 1 với XFF 10.250.0.1; 32 burst với XFF 10.250.0.9, trong đó 30 lần 200 và 2 lần 429; 1 không XFF;
- 3 × `GET /api/v1/search/suggest`: q=ao với XFF 10.250.0.2; q=a trả 400; q=ao với XFF '1.1.1.1, 10.250.0.4';
- 1 × `HEAD /api/v1/search/suggest?q=ao`;
- 1 × `GET /api/v1/search?q=ao&limit=2` với XFF 10.250.0.3.

Ghi Redis do Nest thực hiện:
- **6 key TokenBucket (HASH, PEXPIRE 120 s):** `tb:popular:10.250.0.1`, `tb:suggest:10.250.0.2`, `tb:suggest:10.250.0.4`, `tb:search:10.250.0.3`, `tb:popular:10.250.0.9`, `tb:popular:::ffff:127.0.0.1`.
- **ZSET `rate_limit` (EXPIRE 61 s):** cho các cặp IP/path trên, cộng 2 key `/api/v1/metrics`. Key `rate_limit:10.250.*` đã hết hạn khi kiểm lại.
- **Cache search:**
  - `search:popular:v1:top20` = `[]` EX 3600, bị SET lại mỗi lần popular được cho qua (32 lần); mỗi lần kèm 1 câu aggregate SELECT trên `search.search_log` rỗng, vì cache `[]` khiến Nest luôn refresh;
  - `search:suggest:result:ao` EX 300;
  - `search:result:32d4ddfb030fd3ab03fc426ff6ed2dbb` EX 60;
  - 2 lock `lock:…`: SET NX EX 5, rồi được Nest xoá bằng EVAL.

`search.search_log`: 0 dòng trước, 0 dòng sau (SELECT READ ONLY). INSERT của 1 lần `/search` lỗi do thiếu partition tháng 9 và bị Nest nuốt.

ES:
- Nest chạy 1 query search và 1 query suggest.
- Em đọc trực tiếp:
  - GET: `/`, `_cat/aliases`, `_cat/indices`, `products/_settings`, `products/_count`;
  - bằng method POST vì có body, nhưng là API đọc `_search`/`_count`, không có index/update/delete/alias:
    - 1 `_count` prefix;
    - 1 `_search` aggs;
    - 1 `_search` size 500 để ước kích thước;
    - 2 `_search` cố ý sai, ES trả 400 (size 10001; search_after sai độ dài), gọi thẳng ES nên không đi qua breaker của Nest.

Redis: chỉ lệnh đọc (SCAN, TYPE, HGETALL, PTTL, TTL, GET, ZCARD, DBSIZE, SCRIPT EXISTS).

DB: 2 phiên `BEGIN READ ONLY` với `default_transaction_read_only=on`.

Docker: chỉ `docker ps`, `docker images`, `docker history` (metadata), không start hay stop container nào.

Probe offline:
- 2 script Node (`breaker-probe.js`, `fallback-probe.js`) với đồng hồ giả và ES/Redis/DB giả, không mở kết nối mạng;
- 1 `go test -overlay` trên `internal/platform/log`: file test nằm trong scratch, repo Go vẫn sạch (git status rỗng); chỉ build cache của Go bị ghi.

Không sửa repo Nest hay Go, không push, không login. Có một sự cố: lệnh `ps` in ra dòng lệnh của vài process MCP không liên quan có chứa chuỗi kết nối DB. Em không ghi chúng vào đâu và không dùng tới.

---

# Mảng Hợp đồng chung, shadow, golden, trafficgen

# KS1d — Mảng: hợp đồng HTTP chung + chiến lược shadow / golden / trafficgen cho 3 route search

**Ngày:** 2026-09-29. **Nguồn sự thật:** NestJS đang chạy `:8100`, ES dev `:9200` (alias `products` → `products_v1_202609290942`, 50 007 doc, 1 shard, 0 replica), DB/Redis dev. **Thư mục probe:** `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/ks1d/http-shadow/` (`probe.py`, `batch.py`, `esq.py`, `offline/probe-es-body.js`, `unitest/main.go`; mọi request đã ghi ở `requests.jsonl`, response đầy đủ ở `out/<id>.json`).

**Nhãn bằng chứng:** **[PROBE]** = gọi thật NestJS/ES/DB/Redis (chỉ đọc hoặc GET); **[OFFLINE]** = chạy code `dist` của Nest bằng Node với client giả (không mạng); **[CODE]** = suy từ code (file:line); `BE/` = `/home/ddevtk/code/flash-sale/backend/src/`, `GO/` = `/home/ddevtk/code/flash-sale-golang/`.

Lưu ý: trong phiên có tác tử khác probe song song (thấy key `tb:*:10.250.0.x` trong Redis, `throttler_decisions_total{name="popular",outcome="deny"} 5` không phải của tôi). Tôi dùng XFF riêng `10.199.0.1` và `10.199.9.9` để tách bucket.

---

## 0. Kết luận chính

1. **Dữ liệu dev làm popular và `suggestions` của suggest luôn rỗng.** `search.search_log` có 0 dòng. Chỉ có partition 2026_05 và 2026_06, không có DEFAULT. Mọi INSERT của Nest lỗi `no partition of relation "search_log" found for row` và bị nuốt (log PG: 146 lỗi trong 30 phút). Vì vậy `/search/popular` luôn trả `{"items":[]}`, và `suggestions` luôn là `[]`. Nếu giữ nguyên dữ liệu này, phiên shadow của popular và nhánh `suggestions` sẽ ra "0 diff" mà không chứng minh được gì. **[PROBE]**
2. **ES dev hoàn toàn tất định.** Cùng một body gửi 5 lần cho ra response giống hệt (bỏ `took`). Response của Nest trùng từng byte sau khi cache hết hạn (ETag giống nhau cách nhau 11 phút). Do `function_score` nhân với 0 (avgRating=0, soldCount=0), `_score = 0` ở mọi doc trừ seed 205 và 209. Hệ quả: sort relevance trên dev thực chất là `productId asc`. **[PROBE]**
3. **Nguồn diff dù Go đúng**, xếp theo mức nguy hiểm:
   - (a) Breaker chạy riêng từng process, và Nest chỉ gọi breaker khi cache miss. Hai phía có thể lệch `backend`/`degraded`: phía ES, phía kia FTS.
   - (b) ES bị ghi trong lúc phiên chạy. Cache của Nest (search 60 s, suggest 300 s) cho ra dữ liệu cũ, còn Go thì mới. Ngay cả ghi vào doc không liên quan cũng đổi thống kê BM25, nên `_score` nằm trong `nextCursor` đổi theo.
   - (c) Top-5 của suggest không có tie-break (thứ tự doc của Lucene), nên thứ tự **và cả tập** 5 kết quả đổi theo index.
   - (d) Popular: Nest cache 1 giờ, còn Go (S4, bỏ cache) tính lại mỗi lần.
   - (e) TokenBucket 429 phía Nest rơi vào `skip_429`.
4. **Thứ tự cắt suggest → popular → search vẫn đúng, nhưng lý do đổi.** Với v2, lý do cũ ("Go-suggest đọc key Nest ghi") không còn. Ràng buộc thật là **cắt suggest không muộn hơn cắt popular**: nếu Go-popular ghi v2 trong khi Nest-suggest vẫn đọc v1, thì v1 chỉ còn được cron 02:00 ICT làm mới, và suggestions rỗng khoảng 23 giờ mỗi ngày. Đề xuất sửa S4: Go-suggest **đọc** danh sách popular từ `v2`, **thiếu key thì đọc v1**, chỉ đọc (xem §7).
5. **Golden của nhánh ES không nạp lại được trên index con**, vì BM25, fuzzy expansion và term suggester `popular` đều phụ thuộc thống kê của toàn index. Đề xuất **VCR**:
   - chụp body ES mà Nest gửi bằng probe offline (đã làm được);
   - ghi response ES dev (chỉ đọc) cùng lượt với lúc chụp HTTP từ Nest;
   - lúc replay dùng ES giả kiểm body.

   Nhánh FTS thì tất định trên fixture DB (`ts_rank` không phụ thuộc corpus), và gọi được một cách tất định bằng `limit=10001`.
6. **trafficgen phải mô phỏng TokenBucket.** Hiện nó chỉ mô phỏng RateLimit (`test/shadow/trafficgen/scheduler.go:83`). TB có key theo **tên** (`tb:<name>:<ip>`), dùng chung cho HEAD, `/` cuối và biến thể viết hoa. Biến thể làm ES lỗi (FTS) phải cách nhau ≥ 11 giây trên toàn phiên, để breaker không mở.

---

## 1. Hợp đồng HTTP chung (đã probe trên Nest thật)

### 1.1 Envelope và header

| Mục | Hành vi Nest | Bằng chứng |
|---|---|---|
| msg 200 | `"Thao tác thành công"` cho cả 3 route (không có `@ResponseMessage`) | [PROBE] P01, S01, Q01; [CODE] `BE/common/interceptors/transform.interceptor.ts:21` |
| Envelope lỗi | `{"success":false,"data":null,"msg":<msg[0]>}` | [PROBE]; [CODE] `BE/common/filters/http-exception.filter.ts:32,44` |
| Content-Type | `application/json; charset=utf-8` | [PROBE] |
| ETag | weak của Express, ví dụ `W/"43-WwfzUPnfULvDm2D/Js5tGudjmJI"` (popular rỗng) | [PROBE] P01 |
| X-Correlation-ID | có trên 200/400-validation/404/429/304; **không có** trên 400 `Failed to decode param` | [PROBE] P11, P12, S14, Q16 |
| Header helmet + CORS | 15 header như `GO/test/golden/headers/api-v1.json` | [PROBE] |

**Thứ tự header thật** của 429 popular (T31), [PROBE]:

```
Access-Control-Allow-Origin, Vary, Access-Control-Allow-Credentials, Content-Security-Policy,
Cross-Origin-Opener-Policy, Cross-Origin-Resource-Policy, Origin-Agent-Cluster, Referrer-Policy,
Strict-Transport-Security, X-Content-Type-Options, X-DNS-Prefetch-Control, X-Download-Options,
X-Frame-Options, X-Permitted-Cross-Domain-Policies, X-XSS-Protection, X-Correlation-ID,
X-RateLimit-Limit, X-RateLimit-Remaining, X-RateLimit-Reset, Retry-After, Content-Type,
Content-Length, ETag, Date, Connection, Keep-Alive
```

### 1.2 TokenBucket: header và 429

| Route | Tên TB | capacity / rate (anon) | `X-RateLimit-Limit` | PEXPIRE bucket |
|---|---|---|---|---|
| `/search` | `search` | 60 / 1.0 mỗi giây | `60` | 120 000 ms |
| `/search/suggest` | `suggest` | 300 / 5.0 mỗi giây | `300` | 120 000 ms |
| `/search/popular` | `popular` | 30 / 0.5 mỗi giây | `30` | 120 000 ms (PTTL đo được 119 601 và 119 917) |

Căn cứ: [CODE] `BE/throttler/throttler.config.ts:27-38`, `BE/throttler/token-bucket.lua:25-26`; [PROBE] `HGETALL`/`PTTL` trên `tb:popular:10.199.0.1` và `tb:popular:10.199.9.9`.

- **Key:** `tb:<name>:<req.ip>`. Route public nên luôn là tier anon, kể cả khi có `Bearer rác`. [CODE] `BE/throttler/token-bucket.guard.ts:38-39,66-83`
- **Header gắn TRƯỚC khi quyết định cho qua**, nên có mặt trên 200, **400 validation** và 304 (guard chạy trước pipe). Header **không** có trên 400 decode và 404. [PROBE] S06, Q06, P09, Q17; [CODE] `token-bucket.guard.ts:43,85-93`
- **Giá trị header:**
  - `X-RateLimit-Remaining` = `floor(tokens)`;
  - `X-RateLimit-Reset` = `ceil((Date.now()+resetMs)/1000)`. Khi được cho qua thì resetMs=0, nên Reset bằng giây epoch hiện tại làm tròn lên (P01: Date 09:49:05 GMT ⇒ `1790675346`);
  - `Retry-After` chỉ có khi `resetMs>0 && remaining===0`, tức khi bị từ chối.
- **429**, [PROBE] T31–T32, XFF 10.199.9.9, 32 GET liên tiếp:
  ```
  HTTP 429
  X-RateLimit-Limit: 30 / X-RateLimit-Remaining: 0 / X-RateLimit-Reset: 1790675572 / Retry-After: 2
  {"success":false,"data":null,"msg":"Rate limit exceeded for 'popular'. Retry after 2s."}
  ```
  Chuỗi sinh bởi `BE/throttler/throttler.exceptions.ts:11`, `Math.ceil(resetMs/1000)`.
- **Thứ tự guard** là JWT → RateLimit → TokenBucket ([CODE] `BE/app.module.ts:133-134`, rồi `ThrottlerModule` APP_GUARD; ADR-001). Có thêm [PROBE]: `ZCARD rate_limit:10.199.9.9:/api/v1/search/popular = 32`, tức cả 2 request bị TB từ chối vẫn đã ZADD ⇒ RL chạy trước TB.
- Hệ quả: với suggest, RL (100/phút/path) chặt hơn TB (300 burst), nên 429 đầu tiên client thấy trên suggest là của RL: `Quá nhiều request. Vui lòng thử lại sau 60 giây.`, **không** có X-RateLimit-*.
- **Redis lỗi:**
  - Chỉ fail-open khi message chứa `ECONNREFUSED`, `Connection is closed` hoặc `READONLY` (`BE/throttler/token-bucket-redis.store.ts:60`).
  - Khi Redis sập, ioredis xếp hàng lệnh rồi ném `MaxRetriesPerRequestError` ⇒ **500** (KS-R16).
  - Go-redis có message khác ⇒ phải map theo **loại lỗi**, không so chuỗi (§9).

### 1.3 Biến thể đường dẫn [PROBE]

| Request | popular | suggest (`?q=dien`) | search (`?q=bronze&limit=3`) |
|---|---|---|---|
| HEAD | 200, thân rỗng, CL=67, ETag như GET, **tốn token TB** (P03) | 200, CL=87 (S03) | 200, CL=2794 (Q03). Handler chạy đủ: ES + INSERT log |
| `/` cuối | 200 như GET (P04) | 200 (S04) | 200 (Q04) |
| Viết hoa (`/Popular`, `/SEARCH/POPULAR`, `/Suggest`, `/Search`) | 200 (P05, P06) | 200 (S05) | 200 (Q05) |
| `%FF` trong path (`/search/popular/%FF`, `/search/%FF/popular`, `/search/suggest/%FF`, `/search/%FF`) | 400 `Failed to decode param '%FF'`, không X-Correlation-ID, không TB (P11, P12) | 400 (S14) | 400 (Q16) |
| `popular%00` | 404 `Cannot GET /api/v1/search/popular%00` (P13) | — | — |
| `popular//` | 404 `Cannot GET /api/v1/search/popular//` (P14) | | |
| `search//popular` | 404 `Cannot GET /api/v1/search//popular` (P15) | | |
| `Authorization: Bearer rac` | 200 (public) (P10) | 200 (S15) | 200 (Q18) |
| `If-None-Match` bằng ETag vừa nhận | **304**: không Content-Type/Length, vẫn có ETag + X-RateLimit-*, vẫn tốn token (P09) | (như search) | **304** (Q17) |

Hệ quả cho proxy/Go:
- Rule shadow/go phân biệt hoa thường (ID-003), nên biến thể viết hoa đi về Nest.
- `//` thì Table không khớp ⇒ nest ⇒ 404.
- 304 đã được P4 xử lý: ở shadow proxy gỡ `If-None-Match`/`If-Modified-Since` (`GO/internal/proxy/proxy.go:40,402-412`); sau khi cắt, Go không phát ETag (ID-001, ID-007).
- Với `/search`, một request 304 **vẫn** INSERT `search_log`, vì Express tính ETag sau khi handler chạy.

### 1.4 Query parser (`simple` = node:querystring, `forbidNonWhitelisted`) [PROBE]

| Query | popular (không có DTO) | suggest | search |
|---|---|---|---|
| `?x=1` | **200** (P07) | 400 `property x should not exist` (S09) | 400 `property x should not exist` (Q08) |
| key lặp `q=a&q=b` | 200 (P08) | 400 `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression` (S08) | 400 `Query contains unsupported characters` (Q07) |
| `q[a]=b` | 200 | 400 `property q[a] should not exist` (S11) | 400 `property q[a] should not exist` (Q14) |
| `q=dien;x=1` (`;` thuộc giá trị) | 200 | 400, cùng message regex (S10) | 400 `Query contains unsupported characters` (Q09) |
| thiếu `q` / `q=` | — | 400, message regex (S06) | 400 `Query contains unsupported characters` (Q06, Q19) |
| `q=a` | — | 400 `q must be longer than or equal to 2 characters` (S07) | — |
| `q=%FF%FF` (escape hỏng trong query) | — | 400, message regex (S12) | 400 `Query contains unsupported characters` (Q15) |
| `q=di%00en` | — | 400, message regex (S13) | — |
| `limit=abc`, `limit=0` | — | — | 400 `limit must not be less than 1` (Q10, Q11) |
| `sort=x` | — | — | 400 `sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating` (Q12) |
| lỗi whitelist cùng lỗi khác (`isFlashSale=x&x=1`, `minPrice=-1&limit=abc&sort=x&x=1`) | — | — | 400 `property x should not exist` (Q13, Q20): whitelist thắng |

- Trong body, message regex có dấu `\` được escape đôi: `"q must match /^[\\p{L}\\p{N}\\s\\-_.,]+$/u regular expression"`.
- `q=a+b` là "a b". [OFFLINE] `limit=abc` cho ra mảng `["limit must not be less than 1","limit must be an integer number"]`, lấy `[0]`.
- **Unicode** ([PROBE] S21–S23 và [OFFLINE] Node 24: Unicode 17.0, ICU 78.2; Go 1.25: Unicode 15.0.0):

  | Chuỗi | JS (Nest) | Go `regexp` |
  |---|---|---|
  | `a b` (NBSP) | khớp, suggest 200 (S21) | không khớp |
  | `a﻿b`, `a b` | khớp | không khớp |
  | `a\u{10D50}b` (Garay, Unicode 16) | khớp, suggest 200 (S22) | không khớp |
  | `a️` | 400 regex (S23) | 400 regex |
  | `U+0085`, `U+180E`, `U+200B` | không khớp | không khớp |

  `\s` của Go regexp chỉ là ASCII. Go phải dựng lớp `\s` của JS tường minh: `\t \n \v \f \r U+0020 U+00A0 U+1680 U+2000–U+200A U+2028 U+2029 U+202F U+205F U+3000 U+FEFF`.
- **toLowerCase:** JS `"ΣΑΣ".toLowerCase()` = `σας`, và Nest tạo key `search:suggest:result:σας` ([PROBE] S19 + SCAN). Go `strings.ToLower` cho `σασ`; `golang.org/x/text/cases.Lower(language.Und)` cho `σας` ([OFFLINE] `unitest/main.go`). `x/text v0.41.0` đã có trong `go.mod` dạng indirect.

---

## 2. Hợp đồng body từng route

### 2.1 `GET /search/popular`

- `data = {"items":[{"query":string,"searchCount":int}]}`, ≤ 20 phần tử. Trên dev luôn là `{"items":[]}` ([PROBE] P01–P10, T01–T30).
- **SQL nguyên văn** ([OFFLINE], `BE/modules/search/services/search-popular.service.ts:49-57`):
  ```sql
  SELECT query, COUNT(*)::int AS "searchCount"
  FROM search.search_log
  WHERE created_at > NOW() - INTERVAL '7 days'
    AND result_count > 0
  GROUP BY query
  ORDER BY COUNT(*) DESC
  LIMIT 20
  ```
  Không có tie-break ⇒ thứ tự các dòng cùng `searchCount` và tập dòng ở biên LIMIT 20 phụ thuộc plan (S6).
- **Cache:**
  - Key `search:popular:v1:top20`, SET `EX 3600` ([CODE] `:33-34,58`).
  - `getPopular()`: key có và mảng khác rỗng thì trả luôn; **mảng rỗng hay thiếu key** thì chạy aggregate rồi SET ([CODE] `:94-100`).
  - [PROBE]: sau P02, `GET search:popular:v1:top20` = `[]`, `TTL` = 3600. Mỗi GET popular trên dev đều chạy SQL và ghi lại key.
  - Không có lock.
  - Redis `GET` nằm ngoài try ⇒ 500. Lỗi DB bị nuốt ⇒ `{"items":[]}` (S15).

### 2.2 `GET /search/suggest`

- `data = {"products":[{productId,name,slug,thumbnailUrl,minPrice}] (≤5), "suggestions":[string] (≤5)}`.
  - `slug ?? productId`, `thumbnailUrl ?? ''`.
  - `minPrice` là JSON number chép từ `_source`; thiếu trong `_source` thì khuyết key.
  - [CODE] `search-suggest.service.ts:63-72`.
  - `_source` của ES trả theo thứ tự `productId,name,minPrice,thumbnailUrl,slug`; Nest đổi lại theo thứ tự trên ([PROBE] ES trực tiếp).
- **Body ES nguyên văn** ([OFFLINE], q=`Bronze`; ES nhận `q` **nguyên hoa/thường**, còn key cache thì lowercase):
  ```json
  {"index":"products","body":{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"Bronze","operator":"and"}}},"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"]}}
  ```
- **Cache / Redis** ([OFFLINE] thứ tự lệnh, [PROBE] SCAN/TTL):
  1. `GET search:suggest:result:<q.toLowerCase()>`. Miss thì `SET lock:search:suggest:result:<lc> <uuid> EX 5 NX`.
  2. Song song: ES; và `GET search:suggest:queries:<lc>`, rồi `GET search:popular:v1:top20`.
  3. Nếu popular khác rỗng: lọc `p.query.toLowerCase().startsWith(lc)`, lấy 5, rồi `SET search:suggest:queries:<lc> <json> EX 300`. Popular rỗng thì trả `[]` và **không** SET key queries (dev: không có key `search:suggest:queries:*`).
  4. `SET search:suggest:result:<lc> <json> EX 300`, rồi EVAL nhả lock.
- **Không có fallback:** ES lỗi ⇒ 500. Không qua breaker ([CODE] `search-suggest.service.ts:49-61`).
- Các key khác hoa thường nhưng lowercase trùng nhau dùng chung cache (`Bronze` và `bronze`: S16 miss 35 ms, S17 hit 4 ms, cùng ETag). Analyzer đã lowercase nên kết quả ES vẫn như nhau ⇒ không sinh diff.

### 2.3 `GET /search`

**Nhánh ES** ([PROBE] Q01, Q22):
- Thứ tự key của `data`: `items, totalEstimate, nextCursor, facets, didYouMean, degraded:false, backend:"elasticsearch"`, **không** có `degradedReason`.
- Item: `productId, shopId, name, nameHighlight?, slug, thumbnailUrl, minPrice, maxPrice, avgRating, reviewCount, soldCount, isFlashSale`.
  - `nameHighlight` **khuyết key** khi khớp qua description. Q01: "Generic Concrete Bike" khớp "bronze" nhờ fuzzy trên description.
  - `thumbnailUrl:""` với seed 205.
  - `minPrice:120000.5` là số lẻ chép từ `_source`, dù mapping là `long`.
- `facets`:
  - `categories` ≤ 20 bucket, doc_count desc rồi key asc (thứ tự của ES);
  - `priceRanges`: `{"to":1000000,"count":n}` (khuyết `from`), `{"from":1000000,"to":5000000,...}`, …, `{"from":20000000,"count":n}` (khuyết `to`);
  - `ratings`: ES trả **theo from tăng dần**: `[{"from":1,...},{"from":3,...},{"from":4,...}]` (định nghĩa viết 4, 3, 1).
- `totalEstimate` bị chặn 1000 (`track_total_hits:1000`, relation `gte`).
- `nextCursor` = base64url (không padding) của `JSON.stringify(lastHit.sort)`, chỉ có khi `hits.length === limit`. Giá trị probe:

  | Request | Cursor giải mã |
  |---|---|
  | relevance | `[0,"019ea7e7-7370-722a-945f-e4488fbacb09"]` |
  | relevance, seed | `[38.19224,"5b1b…0209"]` |
  | rating | `[3.68,62,"5b1b…0209"]` |
  | newest | `[1789808400207,"5b1b…0207"]` |
  | price_asc | `[0,"5b1b…0207"]` |

- `didYouMean` chỉ xét khi `items.length < 3`, nên **phụ thuộc `limit`** (Q22 `limit=2` ⇒ `"steel"`). So với `dto.q.toLowerCase()` ⇒ cần toLowerCase kiểu JS.
- `isFlashSale=false` ⇒ `Boolean('false')=true` ⇒ lọc `isFlashSale:true` ⇒ 0 kết quả, didYouMean `"steel"` (Q28). FE gửi đúng dạng này (`FE/modules/search/services/searchService.ts:31`).
- `cursor=rac` ⇒ bỏ qua, trả trang 1 (Q27).

**Body ES nguyên văn** ([OFFLINE] `q=bronze&limit=3`):
```json
{"index":"products","body":{"query":{"function_score":{"query":{"bool":{"must":[{"multi_match":{"query":"bronze","fields":["name^3","description"],"fuzziness":"AUTO","operator":"and","minimum_should_match":"75%"}}],"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"functions":[{"field_value_factor":{"field":"soldCount","factor":0.1,"modifier":"log1p","missing":0}},{"field_value_factor":{"field":"avgRating","factor":0.5,"modifier":"none","missing":3.5}},{"filter":{"term":{"isFlashSale":true}},"weight":1.3}],"score_mode":"sum","boost_mode":"multiply"}},"size":3,"track_total_hits":1000,"sort":[{"_score":"desc"},{"productId":"asc"}],"aggs":{"categories":{"terms":{"field":"categoryPath","size":20}},"price_ranges":{"range":{"field":"minPrice","ranges":[{"to":1000000},{"from":1000000,"to":5000000},{"from":5000000,"to":20000000},{"from":20000000}]}},"ratings":{"range":{"field":"avgRating","ranges":[{"from":4},{"from":3,"to":4},{"from":1,"to":3}]}}},"highlight":{"fields":{"name":{}},"pre_tags":["<mark>"],"post_tags":["</mark>"]},"suggest":{"did_you_mean":{"text":"bronze","term":{"field":"name","suggest_mode":"popular","max_edits":2}}}}}
```

Với đủ filter, thứ tự `filter` là: `isDeleted, status, categoryPath, shopId, isFlashSale, range minPrice{gte,lte}, range avgRating{gte}`. `search_after` là **key cuối** của body. [OFFLINE] ca thứ 2.

**Nhánh FTS** ([PROBE] Q30, `q=seed&limit=10001`: ES trả 400 vì `size>max_result_window`, breaker ghi `fail`, rồi fallback):
```json
{"success":true,"data":{"items":[{"productId":"5b1b0000-0000-7000-8000-000000000203","shopId":"5b1b0000-0000-7000-8000-000000000104","name":"Seed 1b sản phẩm không ảnh","slug":"seed-1b-san-pham-khong-anh-000000000203","thumbnailUrl":"","minPrice":150000,"maxPrice":150000,"avgRating":0,"reviewCount":0,"soldCount":0,"isFlashSale":false}, …6 item…],"totalEstimate":6,"nextCursor":null,"facets":null,"didYouMean":null,"degraded":true,"degradedReason":"search_engine_unavailable","backend":"postgres-fts"},"msg":"Thao tác thành công"}
```
- Item không có `nameHighlight`. Số là `Number(Decimal)`, NULL thành 0 (`120000.5`, `3.68`).
- **Không cache:** Q31 và R04 gọi lại vẫn đi FTS. `cb_calls_total{name="es-search",outcome="fail"}` tăng 1 mỗi lần, `search_requests_total{degraded="true"}` = 2 sau Q31.

**SQL FTS nguyên văn** ([OFFLINE]; Prisma đánh `$1…` lúc chạy, còn bản offline in `?`):
```sql
SELECT "id","shop_id","name","slug","thumbnail_url","sold_count","min_price","max_price","avg_rating","review_count","is_flash_sale"
FROM "catalog"."product_view"
WHERE "deleted" = 0 AND "status" = 1 AND "search_vector" @@ to_tsquery('simple', ?) [AND "category_id" = ?::uuid] [AND "shop_id" = ?::uuid] [AND "is_flash_sale" = ?] [AND "min_price" >= ?] [AND "min_price" <= ?] [AND "avg_rating" >= ?]
ORDER BY ts_rank("search_vector", to_tsquery('simple', ?)) DESC, "id" ASC
LIMIT ?
```
- Values ví dụ: `["seed:*","5b1b…0403","abc",true,100,200,4,"seed:*",24]`. `LIMIT` = `min(limit,24)`.
- `shopId=abc` hay `category` không phải uuid ⇒ 22P02 **chỉ ở nhánh FTS** ⇒ 500. Ở nhánh ES, term chỉ không khớp ⇒ 200 rỗng.

**`search_log`:**
- Dữ liệu tạo ([OFFLINE]): `{"data":{"userId":null,"sessionId":null,"query":"bronze","filtersHash":"10825ba9b057c6bd95bbc5cec97e6aa1","resultCount":0,"source":"search-bar"}}`.
  - `filtersHash = sha256(JSON.stringify({category,minPrice,maxPrice,rating,sort}))[:32]`. `JSON.stringify` **bỏ key undefined** và không gồm `shopId`, `isFlashSale`, `cursor`, `limit` (`BE/modules/search/services/search-log.service.ts:33-35`).
- Câu thật ([PROBE] log PG):
  ```
  INSERT INTO "search"."search_log" ("user_id","session_id","query","filters_hash","result_count","source","created_at") VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING …
  ```
  Prisma **tự gửi `created_at`** (`@default(now())` tính phía client). Câu này trả lời câu hỏi còn treo ở khảo sát cũ §7.

**Cache search** ([PROBE] EXISTS + [OFFLINE]):
- `search:result:<sha256(chuỗi)[:32]>`, chuỗi gồm **đủ 10 field của DTO**, vì `dist` khai field class ES2023 nên field vắng vẫn là own property `undefined`, và `?? ''` biến chúng thành `""`:
  ```
  category=""&cursor=""&isFlashSale=""&limit=3&maxPrice=""&minPrice=""&q="bronze"&rating=""&shopId=""&sort="relevance"
  → search:result:9bea9796bbaf0939920ab201a8bb6402  (đã thấy key này trong Redis sau Q01)
  ```
  Hệ quả: `cursor=` (rỗng) và không có cursor dùng chung một key.
- TTL 60 s. Lock `lock:search:result:<h>` NX EX 5, poll 250 ms × 3, nhả bằng Lua compare-and-delete. Kết quả degraded không SET (`__noCache`). [CODE] `BE/modules/search/services/search-cache.service.ts:30-40,52-109`.

---

## 3. Tính tất định (đã đo) và cái gì làm shadow diff dù Go đúng

### 3.1 Đo được [PROBE]

- **ES trực tiếp**, 5 lượt, cùng body, băm response bỏ `took`: `seed`/relevance, `bronze`/relevance limit 3, `bronze`/rating, `sản phẩm`, `brnze` ⇒ **mỗi ca đúng 1 băm**. `timed_out:false`, `_shards.total:1`.
- **Nest**, cùng request sau khi cache hết hạn (EXISTS = 0 trước khi gọi): R01 và Q01 (cách 10'40"), R02 và S16, R03 và Q24, R04 và Q30 ⇒ **body trùng từng byte, ETag trùng**.
- **Không có trường thời gian** nào trong 3 response. `took` và `_score` không lộ ra, **trừ `_score` nằm trong `nextCursor`** của sort relevance và sold.
- **Tie của suggest:** `bronze` có 6 doc cùng `_score 16.169`. Top-5 lấy theo thứ tự doc của Lucene (`6e9a71, 148187, a37c9d, 1de4ed, acdc86`), **không** theo productId. `elegant metal key` có 16 doc cùng điểm 34.4442.
- **Trạng thái index:** `index_total 50007`, `merges 0`, `segments 7`, như nhau đầu và cuối phiên. `es-bulk-index success 101` là lượt reindex lúc 09:42.

### 3.2 Nguồn diff dù Go đúng, theo route

| # | Route | Nguồn | Có trên dev yên tĩnh? | Cách xử lý đề xuất |
|---|---|---|---|---|
| D1 | search | Breaker riêng từng process. Nest chỉ gọi breaker khi **cache miss** (`search.service.ts:79-87`), Go ở shadow bỏ cache nên gọi ES **mọi** lần ⇒ tỉ lệ lỗi của Nest cao hơn ⇒ Nest mở (FTS 30 s) còn Go chưa | Chỉ khi có biến thể làm ES lỗi | trafficgen giãn biến thể lỗi ES ≥ 11 s toàn cục (1 lỗi mỗi cửa sổ 10 s thì tỉ lệ ≤ 20 % khi volume ≥ 5, không bao giờ mở). Lệch `backend` vẫn tính là **diff**, xem theo correlationId (Nest log `search.fallback_triggered`) |
| D2 | search | ES chậm > 1500 ms ở một phía (opossum timeout) ⇒ một phía degraded | Hiếm (ES ~10–35 ms) | Như D1 |
| D3 | search, suggest | Có ghi vào index trong TTL cache của Nest (60 s / 300 s): Nest trả dữ liệu cũ, Go trả mới. **Mọi** ghi đổi thống kê BM25 ⇒ `_score` trong `nextCursor` đổi, kể cả khi item giống hệt | Không, nếu index_total và merges đứng yên | Ghi `_stats/indexing,merge` trước và sau phiên vào PR. Có đổi thì loại phiên. **Không** khai `volatile` cho `nextCursor` |
| D4 | suggest | Tie trong top-5 theo doc order: merge hay update làm đổi thứ tự **và tập** | Không | Như D3. **Không** `unordered` (không cứu được lệch tập) |
| D5 | suggest | `suggestions` lấy từ v1 (≤ 1 h) cộng cache kết quả (300 s) và cache per-prefix (300 s) | Không (luôn `[]`) | Go đọc popular v2 rồi v1 (§7). Phiên không có `/popular` chen vào lúc Nest đang giữ cache cũ |
| D6 | popular | Nest cache 1 h; Go ở shadow (S4) tính lại mỗi lần ⇒ lệch mỗi khi `search_log` đổi trong giờ đó hoặc dòng rơi khỏi cửa sổ 7 ngày | Không (0 dòng) | `unordered: [{path: data.items, by: [searchCount]}]`. Phiên popular chạy khi **không** có `/search` ghi log |
| D7 | cả 3 | TokenBucket/RateLimit 429 ở Nest (mirror bỏ TB/RL theo S3) | Không, nếu trafficgen mô phỏng TB | `skip_429` (đã có) |
| D8 | suggest | FE huỷ request (AbortSignal mỗi phím) | Chỉ traffic FE | `skip_nest_error` (đã có) |
| D9 | cả 3 | Header X-RateLimit-* không có ở bản mirror | Differ không so header (`GO/internal/proxy/differ.go:71-80`) | Không cần làm gì |

### 3.3 Cấu hình `routes.yaml` đề xuất

```yaml
- match: "GET /api/v1/search/suggest"   # 4 segment; không va /search (3)
  mode: shadow                          # không unordered, không volatile (D3/D4 xử lý bằng phiên yên tĩnh)
- match: "GET /api/v1/search/popular"
  mode: shadow
  unordered:
    - path: data.items
      by: [searchCount]                 # ORDER BY COUNT(*) DESC không tie-break (S6/S21); item không có "id" nên không ghép cặp theo id
- match: "GET /api/v1/search"
  mode: shadow                          # không volatile (không có trường thời gian); lệch backend là diff (D1)
```
Nest không có route `GET /search/:x` nào, nên `/api/v1/search/foo` rơi xuống `*` (nest) và trả 404. Rule `/api/v1/Search` rơi xuống `*` theo ID-003.

---

## 4. Golden: dữ liệu đóng băng và cách chụp

### 4.1 Vì sao không dùng được "fixture index con" cho nhánh ES
- Điểm BM25 (idf, avgdl), cách nở fuzzy `AUTO` (max_expansions 50 theo từ điển term) và term suggester `suggest_mode:popular` (doc freq) đều phụ thuộc **toàn index**. Index con cho ra `_score`, `didYouMean`, `totalEstimate`, facets khác golden chụp trên dev.
- Dump toàn bộ 50 007 doc (26 MB lưu trữ) thì quá cỡ để commit, cùng lý do đã loại fixture products 46 MB.
- CI cần ES 8.19.15 **có plugin `analysis-icu`** (`/home/ddevtk/code/flash-sale/docker/elasticsearch/Dockerfile`). CI hiện chỉ có postgres và redis.

### 4.2 Đề xuất: golden VCR cho ES (không cần ES trong CI)
1. `requests.yaml` thêm trường `es: vcr`. `capture-golden.sh`, với mỗi mục như vậy:
   1. chạy `scripts/probe/p-search-es-body.mjs`, bản chính thức của `offline/probe-es-body.js` đã chạy được: ValidationPipe thật cộng `SearchService`/`SearchSuggestService` của `dist` với ES giả ⇒ **body ES nguyên văn Nest sẽ gửi**;
   2. `GET products/_search` trên ES dev với body đó (chỉ đọc) ⇒ response (bỏ `took`);
   3. đọc `EXISTS` key cache Nest tương ứng (công thức §2.3 đã kiểm). Có key thì chờ hết TTL (≤ 60 s hay ≤ 300 s), để Nest tính lại;
   4. chụp HTTP từ Nest như hiện nay;
   5. gọi lại ES với cùng body. Response phải trùng bước 2 (index đứng yên), không thì dừng.

   Lưu `test/golden/es/<id>.json = {request: <body Nest>, response: <ES>}`.
2. **Replay** (`cmd/api/golden_fixture_test.go`): router thật, client ES trỏ về `httptest` giả.
   - Body Go gửi phải **bằng JSON** body đã ghi. Thứ tự mảng có nghĩa (`filter`, `sort`, `functions`); thứ tự key thì không.
   - Lệch thì test đỏ, in diff.
   - ES giả trả response đã ghi (kể cả lỗi 400 của ES cho golden FTS). Client của Nest bật `compression:true` ⇒ ES giả phải nhận gzip.
3. Chốt `-short`:
   - golden `es: vcr` phải có file `es/<id>.json`;
   - request trong file phải trùng body do probe offline sinh lại từ `request.path` (chống sửa tay);
   - không file mồ côi.
4. **FTS:** golden `limit=10001` (+ filter) kèm fixture `catalog.product_view WHERE shop_id = '5b1b0000-0000-7000-8000-000000000104'`. `ts_rank` chỉ phụ thuộc chính dòng đó, nên tất định trên DB con. Replay: ES giả trả lỗi 400 đã ghi ⇒ breaker Go ghi lỗi ⇒ FTS. Mỗi ca dựng breaker mới, để các ca không ảnh hưởng nhau.
5. **Popular:**
   - Golden 200 `{"items":[]}` chụp thật, fixture `search.search_log` (rỗng).
   - Nhánh có dữ liệu: integration test so **SQL Go** với **SQL nguyên văn của Nest** (§2.1) trên DB test có dòng với `created_at = now() - interval …`: 1 giờ, 6 ngày 23 giờ, 7 ngày 1 giờ, `result_count=0`, tie đếm bằng nhau, >20 query. Dựng partition cho tháng hiện tại **trong DB test**, vì `db/schema.sql` chỉ có 2026_05/06.
   - Không thể đóng băng "7 ngày gần nhất" trong golden HTTP.
6. **Suggestions khác rỗng:** không chụp được từ Nest dev khi `search_log` rỗng. Dùng golden **nguồn offline**, như tiền lệ `health-ready-db-down` (§7.7): chạy `SearchSuggestService` của `dist` với Redis giả trả v1 là `[{"query":"Soft Bronze","searchCount":5},{"query":"ΣΑΣ","searchCount":3}]`. [OFFLINE] đã cho `q=so` ⇒ `["Soft Bronze"]`, `q=ΣΑΣ` ⇒ `["ΣΑΣ"]`, `q=Bronze` ⇒ `[]`.
7. **TB 429:** chỉ chụp popular (31 GET; đã làm được, T31). Suggest cần 301 và search cần 61 request ⇒ dùng unit test, lấy thông điệp từ golden popular.
8. `VOLATILE` của `capture-golden.sh:199-210` đã có `x-ratelimit-remaining`, `x-ratelimit-reset`, `retry-after`. `x-ratelimit-limit` vẫn được so ⇒ Go phải phát header này trên 200, 400 và 304 như Nest.

### 4.3 Danh sách golden đề xuất
- **suggest** (VCR):
  - 200 `bronze`, `Bronze`, `elegant+metal+key`, `se` (2 ký tự, seed), `sản` (dấu tiếng Việt), `zzqx` (rỗng), `%20%20`, `a%C2%A0b`, `%CE%A3%CE%91%CE%A3`;
  - 400: thiếu q, `q=a`, 51 ký tự, `q=a&q=b`, `x=1`, `q[a]=b`, `q=so;x`, `%FF` (path);
  - HEAD, `/` cuối, Bearer rác, `//` ⇒ 404.
- **popular:** 200 rỗng, HEAD, `/` cuối, `?x=1` (200), `q=a&q=b&a[b]=1;c=2` (200), Bearer rác, `/%FF` 400, `popular%00` 404, `popular//` 404, 429 (special), If-None-Match ⇒ 304 (`etagFrom`).
- **search** (VCR, trừ FTS):
  - 6 sort × trang 1;
  - chuỗi cursor (`cursorFrom`) cho relevance, rating, newest;
  - `limit=2` (didYouMean xuất hiện), `isFlashSale=false` (bẫy Boolean), `isFlashSale=` (lọc false);
  - filter `category` (id tổ tiên, khớp `categoryPath`), `shopId`, min/max/rating;
  - `cursor=rac`; zero-hit;
  - FTS `limit=10001` (+ `shopId=abc` ⇒ 500 chỉ ở FTS);
  - ma trận 400 (§1.4);
  - HEAD, `/` cuối, `%FF`, 304, Bearer rác.

---

## 5. trafficgen (không login)

**Nền mới:**
- Mô phỏng TB theo `(tên, ip)` bằng đúng thuật toán Lua: tokens thực, refill theo thời gian, chừa ≥ 2 token dự phòng. Chạy **song song** với mô phỏng RL `(ip, path)` đang có.
- Mọi biến thể qua được guard đều tốn TB: HEAD, `/` cuối, viết hoa (đi Nest), 400 validation.
- 404 và 400-decode không tốn TB.
- Trường mới `ChanES` (hay tương đương): bộ lập lịch **giãn toàn cục ≥ 11 s** giữa hai request làm ES lỗi (D1).

**Nhịp an toàn:**
- Budget TB mỗi IP với `-ips 20` và rps tổng ≤ 3 là ≤ 0.15 req/s/IP, dưới mọi rate: search 1/s, suggest 5/s, popular 0.5/s.
- ES dev trả 10–35 ms mỗi query. Mirror bỏ cache nên ES nhận khoảng ≤ 2 × rps.
- Đề xuất: `-rps 3` cho suggest, `-rps 2` cho popular và search.
- Mỗi INSERT `search_log` lỗi ghi 2 dòng ERROR/STATEMENT vào log PG (300 request /search ⇒ khoảng 600 dòng log) cho tới khi có partition.

**Kịch bản `search-suggest`** (chu kỳ 20; khoảng 65 % 2xx, khoảng 45 % có `products` khác rỗng):

| Nhóm | Biến thể |
|---|---|
| Có kết quả | prefix 2 ký tự (`so`, `el`, `se`); từ trọn vẹn (`bronze`, `soft+bronze`: `+` như `URLSearchParams` của FE); biến thể hoa (`Bronze`); dấu Việt (`sản`, `đủ+biến`); prefix lấy từ file `-data` (từ đầu tên sản phẩm, psql chỉ đọc) × 2 |
| 200 rỗng | `zzqxv`, `%20%20`, `a%C2%A0b`, `%CE%A3%CE%91%CE%A3` |
| Khác | HEAD; `/suggest/?q=`; Bearer rác |
| 400 | thiếu q, `q=a`, 51 ký tự, `q=a&q=b`, `x=1`, `q=so;x` (lần lượt); `%FF` path |

**Kịch bản `search-popular`** (chu kỳ 10): thường ×5, HEAD, `/` cuối, `?x=1`, Bearer rác, `/%FF` (400).

**Kịch bản `search`** (chu kỳ 20; `docTrang` dùng lại nguyên, vì `data.items` và `data.nextCursor` trùng tên field, `GO/test/shadow/trafficgen/trang.go`):

| Nhóm | Biến thể |
|---|---|
| Trang đầu | trang 1 relevance (q lấy từ từ vựng) |
| Nối trang (5) | `limit=7` relevance; `sort=price_asc&limit=9`; `sort=newest&limit=11`; `sort=rating&limit=13`; `sort=sold&limit=5` |
| Sort | sold / price_desc / … lần lượt |
| Lọc | category tổ tiên, shopId, min/max, rating=4 |
| didYouMean | `brnze&limit=2`, `isFlashSale=false` |
| Seed (điểm ≠ 0) | `seed`, `sản+phẩm` |
| Còn lại | `cursor=rac`; zero-hit; `isFlashSale=`; `limit=100`; HEAD; `/` cuối; Bearer rác |
| 400 (lần lượt) | thiếu q, q lặp, `x=1`, `limit=abc`, `sort=x`, `q[a]` |
| Lỗi ES ⇒ FTS | `limit=10001` hay cursor sai số phần tử (`WyJ4Il0` = `["x"]`), chặn giãn ≥ 11 s |
| Decode | `%FF` path |

**DoD đề xuất** (thêm vào §12.5):

| Route | Ngưỡng |
|---|---|
| suggest | ≥200 match, 0 diff, 0 go_error, ≥150 match 2xx, **≥100 response có `data.products` khác rỗng** (cần bộ đọc thân mới cho `products`); `_stats` ES đứng yên; `SCAN search:v2:*` không có key nào do mirror ghi |
| popular | ≥200 match, ≥150 2xx. Trên dev thì **tầm thường** (`[]`), trừ khi chủ dự án duyệt seed (câu hỏi Q2) |
| search | như listing (≥100 `items` khác rỗng, ≥30 lượt nối trang bằng `nextCursor` thật), cộng **≥10 match có `backend: postgres-fts`**, cộng kiểm S2 (xem Q2) |

---

## 6. Thứ tự cắt và cache v2 (S4): đề xuất

| Phương án | Go-suggest lấy danh sách popular từ đâu | Hậu quả |
|---|---|---|
| **A (khuyến nghị)** | `GET search:v2:popular:top20`; **thiếu key** (không phải mảng rỗng) thì `GET search:popular:v1:top20`; chỉ đọc, ở cả shadow lẫn go. Go **không bao giờ** ghi v1 và không đọc cache kết quả của Nest (`search:result:*`, `search:suggest:*`) | Trước khi cắt popular: v2 không tồn tại ⇒ đọc v1, **khớp Nest**. Sau khi cắt popular: Go-popular ghi v2 (khi miss hay rỗng, EX 3600) ⇒ suggestions tươi. v2 thiếu ⇒ v1 từ cron 02:00 ICT ⇒ cùng ngữ nghĩa trước khi cắt. Rollback popular: v2 cũ ≤ 1 h rồi quay về v1. **Cần sửa S4** (đọc v1 chỉ là đọc dữ liệu đầu vào, không phải cache kết quả; lý do R3a "diff 0 giả" không áp dụng) |
| B (S4 nguyên văn) | Shadow: tự chạy aggregate. Sau khi cắt: chỉ đọc v2 | Lệch Nest mỗi khi v1 vắng. Aggregate mỗi phím gõ (Nest cố ý tránh, `search-popular.service.ts:78`). Suggestions rỗng cho tới khi cắt popular |
| C | Cắt suggest và popular trong cùng một PR | Trái với "một route một PR" |

**Thứ tự:** vẫn **suggest → popular → search**. Ràng buộc cứng: `cắt(suggest) ≤ cắt(popular)`. Nếu cắt popular trước, Nest-suggest đọc một v1 không còn ai làm mới ⇒ suggestions rỗng khoảng 23 giờ mỗi ngày (thoái lui thấy được). **Rollback ngược thứ tự:** popular về nest trước rồi mới tới suggest. Search không phụ thuộc hai route kia, nhưng rủi ro cao nhất nên để cuối.

---

## 7. Chia lát và phụ thuộc

Mốc so sánh: plan 1c.1 có 10 task (21 k dòng), 1c.2 có 9 task, 1b.1 có 17 task.

| Lát | Nội dung | Ước lượng |
|---|---|---|
| **1d.1** | Nền chung: (1) `platform/tokenbucket`; (2) client ES cho search; (3) helper cache v2 có fenced lock; (4) nhóm JS: lowercase, lớp `\s`, `isLength`, check `MinLength`/`MaxLength`/`Matches` trong jsquery; (5) module `search` + arch; (6) golden VCR + probe offline; (7) trafficgen mô phỏng TB + đọc `products`. Route: **suggest** (bộ đọc popular v2→v1), rồi **popular** (sqlc aggregate + ghi v2 + unordered). Cắt: suggest → popular | 11–13 task |
| **1d.2** | Search: breaker (opossum, half-open), body builder + map + cursor theo số JS (JSON.parse/stringify), FTS `store_dynamic.go` (đọc chéo `catalog.product_view`, L6-sql, `so-huu-dong`, timeout 8 s S30), INSERT `search_log` (sqlc, fire-and-forget, `created_at` từ clock làm tròn ms, `filtersHash`, bỏ khi mirror S2), P6 `MaskDeep` trước log `q`, golden FTS + VCR, trafficgen search (nối trang, giãn lỗi ES), phiên + DoD | 10–11 task |

- **Phương án 3 lát** (1d.1 nền + suggest; 1d.2 popular, 3–4 task; 1d.3 search) hợp lý nếu quyết định Q2 (partition, seed) chưa có: popular là lát duy nhất bị Q2 chặn. Cái giá: thêm một vòng plan, review và phiên cho một route rất nhỏ.
- **Phụ thuộc:**
  - TB và jsquery của 1d.1 ⇒ 1d.2;
  - helper cache và client ES ⇒ search;
  - hằng key v2 của popular dùng chung với bộ đọc của suggest ⇒ nên ở cùng một PR (lý do gộp suggest và popular);
  - breaker, FTS, `search_log` chỉ search dùng.

---

## 8. Đề xuất thiết kế Go (phần hợp đồng HTTP)

- **Guard:** thêm `guard.Set.PublicTB(name string)`: `DecodePathParams → RateLimit → TokenBucket`, đúng ADR-001 (`GO/internal/platform/guard/guard.go:36-52`).
  - TB đặt header **trước** handler và trước validate query, nên 400 cũng có header.
  - Khi mirror thì return sớm, không header, không Redis.
  - Nhớ thêm package TB vào allowlist `platform/mirror` (`GO/test/arch/policy_test.go:174`).
- **TokenBucket:**
  - `//go:embed` **bản sao nguyên byte** của `token-bucket.lua`, kèm test so sha1 với file của Nest.
  - `EVALSHA`; gặp `NOSCRIPT` thì `SCRIPT LOAD` rồi gọi lại.
  - `now` lấy từ `platform/clock` (ms).
  - Env cùng tên với Nest (`THROTTLER_*`, `THROTTLER_FAIL_OPEN`).
  - Key `redis.Keys.TokenBucket(name, httpx.ClientIP(r))` (đã có ở `GO/internal/platform/redis/keys.go:19`).
  - Fail-open phải theo **loại lỗi** của go-redis: `syscall.ECONNREFUSED` ⇒ ECONNREFUSED; `redis.ErrClosed` ⇒ `Connection is closed`; reply `READONLY`. Các lỗi còn lại (timeout, pool) ⇒ 500, tương đương `MaxRetriesPerRequestError` của ioredis.
  - Header theo §1.2. Go chuẩn hoá tên thành `X-Ratelimit-Limit`; HTTP không phân biệt hoa thường nên golden (key lowercase) không bị ảnh hưởng. Muốn giữ đúng chữ thì gán thẳng vào map `w.Header()["X-RateLimit-Limit"]`.
- **DTO:**
  - struct có thứ tự field như Nest;
  - field chép từ `_source` dùng con trỏ + `omitempty` (khuyết key khi `_source` thiếu);
  - `nameHighlight *string` omitempty;
  - `priceRanges[].from`/`.to` là `*float64` omitempty; `ratings` chỉ có `from` (mặc định 0) và `count`;
  - số lấy từ `_source` chuẩn hoá theo JS (dùng lại `platform/jsjson` của 1b.2);
  - FTS: `degradedReason` chỉ có ở nhánh FTS; `facets:null`, `didYouMean:null` giữ key.
- **Cache v2:**
  - `search:v2:result:<h>` (60 s), `search:v2:suggest:result:<lc>` (300 s), `search:v2:suggest:queries:<lc>` (300 s), `search:v2:popular:top20` (3600 s);
  - lock `lock:search:v2:…` (NX EX 5, poll 250 ms × 3, Lua compare-and-delete);
  - degraded không cache; không bao giờ ghi `null`;
  - khi mirror: không đọc, không ghi, không lock. **Ngoại lệ đề xuất:** bộ đọc popular v2→v1 của suggest (§6).
- **JS:** `cases.Lower(language.Und)` thay `strings.ToLower` cho key cache, lọc prefix, so didYouMean. Regex `q` dựng bằng lớp `\s` tường minh. Đăng ký sai khác cho chữ Unicode 15.1–17.0 (Go 1.25 là 15.0, Node 24 là 17.0).
- **Chunked:** body `/search` vài KB ⇒ Go gửi `Transfer-Encoding: chunked`, Nest gửi `Content-Length`. Không phải hợp đồng JSON, và differ, golden (httptest) đều không thấy. Giống detail và listing.

---

## 9. Ca biên tổng hợp
- `limit` không có `@Max` ⇒ `limit>10000` làm ES trả 400 ⇒ breaker lỗi ⇒ FTS `LIMIT 24` (KS-R17). Nếu dồn ≥ 5 request với ≥ 50 % lỗi trong 10 s ⇒ **mọi người dùng** bị FTS trong 30 s.
- `cursor` là base64url lỏng rồi `JSON.parse` ra mảng bất kỳ ⇒ `search_after`. Sai số phần tử ⇒ ES 400 ⇒ FTS. Số lớn hơn 2^53 mất chính xác như JS; `1e400` ⇒ `null`.
- `isFlashSale=false` ⇒ true; `isFlashSale=` ⇒ false (lọc).
- `category` khớp `categoryPath` ở ES (gồm cả con) nhưng khớp chính xác `category_id` ở FTS; `shopId` không phải uuid ⇒ 500 chỉ ở FTS.
- didYouMean phụ thuộc `limit` (<3 item).
- suggest và search dùng cache chung cho các biến thể hoa/thường (key lowercase ở suggest; key search chứa `q` nguyên văn nên phân biệt hoa thường).
- HEAD và 304 của `/search` vẫn INSERT `search_log` và vẫn tốn TB.
- `search_log.query` là `varchar(200)`, `q.slice(0,200)` theo UTF-16. Regex và MaxLength(100) theo code point đảm bảo không bao giờ cắt.
- Dev: `search_log` thiếu partition 2026_09 **và** 2026_10. Cron chỉ tạo partition tháng kế tiếp vào ngày 1, nên tháng 10 cũng sẽ thiếu.

## Kết quả phản biện (Mảng Hợp đồng chung, shadow, golden, trafficgen)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | DB dev: search.search_log có 0 dòng, chỉ có partition 2026_05 và 2026_06, không có DEFAULT. Mọi INSERT của Nest lỗi 'no partition of relation "search_log" found for row' và bị nuốt. Prisma tự gửi created_at ($7). Hệ quả: /search/popular luôn {"items":[]}, suggestions của suggest luôn [], và S2 không kiểm được trên dev. | có | **BỊ BÁC** — xem bản sửa |
| C2 | Thứ tự cắt suggest → popular → search vẫn đúng, nhưng lý do đổi: với namespace v2, ràng buộc thật là cắt(suggest) ≤ cắt(popular). Suggestions của Nest chỉ đọc key search:popular:v1:top20 (không bao giờ tự làm mới). Key này do /popular của Nest (miss hoặc rỗng, EX 3600) và cron 02:00 ICT ghi. Đề xuất Go-suggest đọc v2, thiếu key thì đọc v1 (chỉ đọc). | không | đứng vững |
| C3 | TokenBucket gắn X-RateLimit-Limit/Remaining/Reset lên mọi response đi qua guard, kể cả 400 validation và 304. Header vắng trên 400 decode và 404. Limit là 60 (search), 300 (suggest), 30 (popular). Reset = ceil((now+resetMs)/1000). Retry-After chỉ có khi bị từ chối. Body 429 nguyên văn: {"success":false,"data":null,"msg":"Rate limit exceeded for 'popular'. Retry after 2s."}. PEXPIRE bucket 120000 ms. RL chạy trước TB. | có | đứng vững |
| C4 | ES dev tất định: 5 lượt cùng body cho ra response giống hệt (bỏ took), với 1 shard và 0 replica. Response Nest trùng từng byte sau khi cache hết hạn (R01–R04 so với Q01, S16, Q24, Q30, cách nhau 9–11 phút). Không có trường thời gian nào trong 3 response. _score chỉ lộ ra trong nextCursor. | có | đứng vững |
| C5 | Trên dev, function_score (boost_mode multiply, score_mode sum) cho _score = 0 ở mọi doc có avgRating=0 và soldCount=0. Chỉ seed 205 và 209 có điểm khác 0. Hệ quả: sort relevance thực chất là productId asc, và nextCursor chứa [0,"<id>"]. | có | đứng vững |
| C6 | Key cache /search của Nest là sha256 (32 hex đầu) của chuỗi gồm đủ 10 field DTO, field vắng thành "" (dist khai field class ES2023). Ví dụ: q=bronze&limit=3 → search:result:9bea9796bbaf0939920ab201a8bb6402. | có | chưa phản biện |
| C7 | Nhánh FTS gọi được một cách tất định bằng limit>10000 (ES 400 → breaker ghi fail → fallback). Response degraded có degradedReason 'search_engine_unavailable', backend 'postgres-fts', facets/didYouMean/nextCursor null, không nameHighlight, và KHÔNG được cache (gọi lại vẫn FTS). | có | chưa phản biện |
| C8 | Top-5 của suggest không có tie-break: nhiều doc cùng _score (bronze: 6 doc cùng 16.169) được chọn theo thứ tự doc của Lucene, nên thứ tự và cả tập 5 kết quả có thể đổi khi index được ghi hoặc merge. Không nên khai unordered; phải chạy phiên khi index đứng yên. | có | chưa phản biện |
| C9 | Breaker 'es-search' chạy riêng từng process, và Nest chỉ gọi nó khi cache miss. Go ở shadow bỏ cache (S4) nên gọi ES mọi lần ⇒ tỉ lệ lỗi hai phía lệch ⇒ có thể một phía ES, phía kia FTS. Suggest không qua breaker (ES lỗi ⇒ 500). | không | chưa phản biện |
| C10 | Ma trận path và query của Nest: HEAD 200 (cùng Content-Length và ETag, tốn TB); '/' cuối 200; viết hoa 200; %FF ở path 400 'Failed to decode param '%FF'' không có X-Correlation-ID và X-RateLimit; popular%00, popular//, search//popular trả 404 'Cannot GET …'; popular bỏ qua mọi query (?x=1 → 200); suggest và search: key lặp → message regex / 'Query contains unsupported characters', a[b] → 'property a[b] should not exist', ';' thuộc giá trị, lỗi whitelist thắng các lỗi khác; If-None-Match → 304. | có | chưa phản biện |
| C11 | JS và Go lệch nhau ở Unicode: \s của Go regexp chỉ ASCII (NBSP, BOM, U+2028 thì JS khớp, Go không); Go 1.25 dùng Unicode 15.0 còn Node 24 dùng 17.0 (U+10D50 JS khớp); strings.ToLower('ΣΑΣ')='σασ' còn JS và x/text cases.Lower cho 'σας'. Nest: q=a%C2%A0b và q=a%F0%90%B5%90 trả 200. | có | chưa phản biện |
| C12 | Probe offline chụp được nguyên văn body ES (search, suggest), SQL (popular, FTS) và dữ liệu INSERT search_log mà Nest phát, bằng ValidationPipe thật và dist với client giả. Đây là nền cho golden VCR mà không cần ES trong CI. | có | chưa phản biện |
| C13 | Hạ tầng Go hiện có: differ không so header; capture-golden coi x-ratelimit-remaining/reset/retry-after là volatile nhưng vẫn so x-ratelimit-limit; bộ lập lịch trafficgen chỉ mô phỏng RateLimit, không mô phỏng TokenBucket; docTrang dùng lại được cho /search; ES của Go hiện chỉ dùng cho health; routes.yaml chưa có rule search nào; x/text đã có trong go.mod dạng indirect. | không | chưa phản biện |
| C14 | Thân /search: số tiền là JSON number, có thể lẻ (minPrice 120000.5 chép từ _source dù mapping là long); nameHighlight khuyết key khi khớp qua description; priceRanges khuyết from/to; ratings theo thứ tự from 1, 3, 4 (ES sắp); totalEstimate chặn 1000; didYouMean chỉ xuất hiện khi items<3, nên phụ thuộc limit; isFlashSale=false lọc true. | có | chưa phản biện |

**Bản sửa C1:**

Phần dữ kiện ĐÚNG (đã probe thật), nhưng phần "Hệ quả" phải sửa ba chỗ.

Đúng:
- search.search_log trên DB dev có 0 dòng. Bảng chia partition theo RANGE (created_at), partdefid=0 (không có DEFAULT). Chỉ có hai partition: search_log_2026_05 [2026-05-01, 2026-06-01) và search_log_2026_06 [2026-06-01, 2026-07-01).
- Prisma tự tính created_at phía Node (model `@default(now())`, `@db.Timestamp(6)`; giờ UTC, độ chính xác tới ms) và gửi làm tham số $7. Nên mọi INSERT hiện nay đều lỗi `no partition of relation "search_log" found for row`.
- SearchLogService.log nuốt lỗi: `.catch` → `logger.warn('Failed to write search_log: …')`. GET /search vẫn trả 200.
- Chỉ /search ghi log (search.service.ts:121-134). suggest và popular không INSERT.

Sửa 1 — body thật đi qua envelope của TransformInterceptor. Không phải `{"items":[]}` trần:
- /search/popular: `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}`.
- /search/suggest: `{"success":true,"data":{"products":[...],"suggestions":[]},"msg":"Thao tác thành công"}`.

Sửa 2 — "luôn" chỉ đúng tới hết 2026-09-30 UTC. Điều kiện kèm theo: không ai SET tay key Redis `search:popular:v1:top20` (key db0, hiện là "[]", TTL 3600).
- ScheduleModule.forRoot() đã đăng ký. SearchLogPartitionService có `@Cron('0 1 1 * *', Asia/Ho_Chi_Minh)`.
- Nếu process Nest còn chạy lúc 2026-10-01 01:00 ICT (= 2026-09-30 18:00 UTC), cron sẽ:
  - `CREATE TABLE IF NOT EXISTS "search"."search_log_2026_10" … FOR VALUES FROM ('2026-10-01') TO ('2026-11-01')`;
  - DROP search_log_2026_05 và search_log_2026_06 (quá 90 ngày).
- Từ 2026-10-01 00:00 UTC, INSERT của Nest thành công. Khi đó:
  - /search/popular có item ngay, vì cache "[]" có length 0 nên mỗi lần gọi đều query lại DB;
  - suggestions của suggest có item sau khi hết TTL 300s của cache `search:suggest:result:<q>`.

Sửa 3 — S2 vẫn kiểm được trên dev, chỉ là không kiểm bằng số dòng.
- Postgres dev có `log_min_error_statement=error`. Mỗi INSERT hỏng đều để lại ERROR+STATEMENT trong `docker logs flashsale_postgres`.
- Trong phiên shadow có kiểm soát: số lỗi tăng thêm phải bằng số /search tới Nest. Nếu Go-mirror cũng INSERT thì số lỗi gấp đôi. Câu SQL của Go cũng khác chuỗi Prisma `INSERT INTO "search"."search_log" ("user_id",…,"created_at") VALUES ($1,…,$7) RETURNING …`.
- Sau 2026-10-01 (nếu cron chạy) thì kiểm được cả bằng count.
- Lưu ý: db/schema.sql của Go cũng chỉ có hai partition 05/06, không có DEFAULT. Test tích hợp phải tự tạo partition.

<details><summary>Bằng chứng phản biện C1</summary>

ĐÃ PROBE THẬT:

1) DB chỉ đọc (lúc 10:09Z). Lệnh: psql READ ONLY.
- `count(*)`: `0`.
- Danh sách partition: `search_log_2026_05|FOR VALUES FROM ('2026-05-01 00:00:00') TO ('2026-06-01 00:00:00')` và `search_log_2026_06|FOR VALUES FROM ('2026-06-01 00:00:00') TO ('2026-07-01 00:00:00')`.
- pg_partitioned_table: `search|search_log|p|r|0|RANGE (created_at)` (partdefid=0 nên không có DEFAULT).
- Kiểu cột created_at: `timestamp(6) without time zone|now()`.
- Cài đặt log: `log_min_error_statement|error`, `log_statement|none`, `TimeZone|UTC`.

2) Log Postgres.
- `docker logs --since 30m flashsale_postgres | grep -c 'no partition of relation "search_log"'` ra 153 (lúc 10:09Z). Tính cả log: 155; lỗi đầu tiên 09:48:03Z. Container start lúc 2026-09-28T14:23Z, nên các lỗi này đều do lưu lượng khảo sát hôm nay.
- Nguyên văn một cặp dòng:
  - `ERROR:  no partition of relation "search_log" found for row`
  - `DETAIL:  Partition key of the failing row contains (created_at) = (2026-09-29 10:09:13.125).`
  - `STATEMENT:  INSERT INTO "search"."search_log" ("user_id","session_id","query","filters_hash","result_count","source","created_at") VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING "search"."search_log"."id", "search"."search_log"."created_at", …, "search"."search_log"."source"`
- Phần thập phân của created_at trong các dòng hỏng: 154 dòng có 3 chữ số, 14 dòng có 2, 2 dòng có 1; không dòng nào có 6 chữ số. Đây là ms của JS Date, không phải now() của DB.

3) HTTP tới Nest (python http.client, không login).
- `GET /api/v1/search/popular` → 200.
  - Header: X-RateLimit-Limit: 30, X-RateLimit-Remaining: 29, X-RateLimit-Reset: 1790676666, ETag W/"43-…".
  - Body: `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}`.
- `GET /api/v1/search/suggest?q=ao` và `?q=iphone` → 200.
  - Header: X-RateLimit-Limit: 300, X-RateLimit-Remaining: 299 rồi 298.
  - Body: `{"success":true,"data":{"products":[],"suggestions":[]},"msg":"Thao tác thành công"}`.
- `GET /api/v1/search?q=iphone&limit=2` → 200, có item (Limit 60, Remaining 59). Log PG có dòng hỏng tương ứng `created_at = 2026-09-29 10:11:05.977`, khớp giờ gửi request 10:11:05.978Z. Như vậy INSERT lỗi mà response vẫn 200, tức lỗi bị nuốt.
- Count search_log trước và sau đều là 0.

4) Redis db0, chỉ đọc.
- `GET search:popular:v1:top20` = `[]`, TTL 3569.
- `search:suggest:result:ao` = `{"products":[],"suggestions":[]}`.
- Không có key `search:suggest:queries:*`, vì suggestQueries return [] sớm khi popular rỗng.

5) Chạy OFFLINE dist/…/search-log-partition.service.js với Prisma giả và Date giả.
- Lúc 2026-09-30T18:00:00Z:
  - `CREATE TABLE IF NOT EXISTS "search"."search_log_2026_10" PARTITION OF "search"."search_log" FOR VALUES FROM ('2026-10-01') TO ('2026-11-01');`
  - `DROP TABLE IF EXISTS "search"."search_log_2026_05"`
  - `DROP TABLE IF EXISTS "search"."search_log_2026_06"`
- Lúc 2026-08-31T18:00:00Z thì tạo 2026_09, nghĩa là cron đã không chạy vào mốc đó trên DB này.

SUY TỪ CODE (Nest):
- backend/src/modules/search/services/search-log.service.ts:32-50: fire-and-forget, `.catch` → `logger.warn`.
- prisma/models/search/search-log.prisma:24: `createdAt DateTime @default(now()) @map("created_at") @db.Timestamp(6)`.
- search.service.ts:121-134: chỉ /search gọi searchLog.log.
- search-popular.service.ts:94-100: getPopular refresh mỗi khi cache rỗng; :49-57 là SQL theo cửa sổ 7 ngày với `result_count > 0`; key `search:popular:v1:top20`, TTL 3600.
- search-suggest.service.ts:93-94: getCachedPopular rỗng thì trả []; :41-42: cache payload 300s.
- search-log-partition.service.ts:125-153: cron 01:00 ICT ngày 1, tạo partition tháng kế theo UTC, drop partition quá 90 ngày.
- app.module.ts:84 `ScheduleModule.forRoot()`; app.module.ts:130 `APP_INTERCEPTOR TransformInterceptor` (common/interceptors/transform.interceptor.ts) tạo envelope success/data/msg.
- Go: db/schema.sql:1177-1188, 1433, 1440 chỉ có partition 05/06, không có DEFAULT.
- Spec: 2026-09-19-sp1-read-path-design.md:79 (S2) và §4.4:175 (tắt INSERT khi mirror).

</details>

## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Q1 — Sửa S4 cho nguồn danh sách popular của suggest. (A) Go-suggest GET search:v2:popular:top20, thiếu KEY thì GET search:popular:v1:top20; chỉ đọc, ở cả shadow lẫn go; Go không bao giờ ghi v1 và không đọc cache kết quả của Nest. (B) Giữ S4 nguyên văn: khi shadow tự chạy aggregate, sau khi cắt chỉ đọc v2 ⇒ lệch Nest mỗi khi v1 vắng, và suggestions rỗng cho tới khi cắt popular. (C) Cắt suggest và popular trong cùng một PR. KHUYẾN NGHỊ (A), kèm ràng buộc cắt(suggest) ≤ cắt(popular) và rollback theo thứ tự ngược (popular về nest trước).
- Q2 — Dữ liệu dev cho search_log. Hiện dev thiếu partition 2026_09 và 2026_10, nên popular luôn [], suggestions luôn [], và S2 không kiểm được. (a) Tạo 2 partition bằng đúng DDL ensureNextMonthPartition của Nest, và seed khoảng 30 dòng chỉ-thêm, dọn được (source='seed-sp1d', created_at = now() - interval, có tie đếm và dòng rơi ra ngoài cửa sổ 7 ngày), chạy ngay trước phiên popular/suggest. (b) Chỉ tạo partition; traffic /search của Nest sẽ tự sinh dòng, và S2 kiểm được bằng: số dòng tăng = số response 2xx/304 của Nest trên /search. (c) Không làm gì: phiên shadow của popular chỉ chứng minh nhánh rỗng; nhánh có dữ liệu dựa vào integration test so với SQL nguyên văn. KHUYẾN NGHỊ (a). Lưu ý: tạo partition làm Nest bắt đầu ghi log thật cho mọi agent và mọi người, và FE thấy popular.
- Q3 — ES trong CI. (A) Chỉ golden VCR (ghi body Nest bằng probe offline + response ES dev lúc chụp; replay bằng ES giả kiểm body), CI không cần ES. (B) Thêm service ES 8.19.15 có plugin analysis-icu (phải build image, heap khoảng 1 GB) và index fixture cho integration test với truy vấn không phụ thuộc thống kê (sort khác relevance). KHUYẾN NGHỊ (A), cộng một test ES thật chỉ chạy local, skip khi không có ES_URL.
- Q4 — Differ khi hai phía lệch backend (ES và FTS do breaker hay timeout riêng từng process). (A) Giữ là diff; trafficgen giãn các request làm ES lỗi ≥ 11 s toàn cục để breaker không mở; mọi diff kiểu này xem tay theo correlationId. (B) Thêm outcome mới skip_backend khi data.backend lệch, không tính vào ngưỡng. KHUYẾN NGHỊ (A): (B) có thể che một bug breaker thật của Go.
- Q5 — Chia lát. (A) 2 lát: 1d.1 = nền (TokenBucket, client ES, cache v2 có lock, nhóm JS, VCR, trafficgen có TB) + suggest + popular, cắt suggest rồi popular; 1d.2 = search (breaker, FTS, search_log, cursor, P6). (B) 3 lát: 1d.1 nền + suggest, 1d.2 popular (3–4 task, bị Q2 chặn), 1d.3 search. KHUYẾN NGHỊ (A) nếu Q2 đã chốt; (B) nếu Q2 còn treo.
- Q6 — Chữ Unicode 15.1–17.0 (Go 1.25 Unicode 15.0, Node 24 Unicode 17.0; ví dụ U+10D50, Nest 200, Go 400): đăng ký intentional-diff, hay vendor bảng \p{L}/\p{N} Unicode 17 vào Go? KHUYẾN NGHỊ đăng ký ID mới, làm đúng lớp \s của JS ngay, và xem lại khi nâng Go.

## Rủi ro

- Phiên shadow của popular, và nhánh suggestions của suggest, ra '0 diff' tầm thường trên dev (search_log rỗng, INSERT lỗi). Nếu không có Q2, DoD của popular không chứng minh được gì về aggregate.
- Breaker riêng từng process cộng cache Nest (miss mới gọi breaker) ⇒ lệch backend/degraded giữa Nest và Go. Một bug breaker thật của Go sẽ trông giống nhiễu nếu phân loại lỏng.
- Mọi ghi vào index ES (search-sync consumer sau product-view.updated, kể cả doc không liên quan) đổi thống kê BM25 ⇒ _score trong nextCursor, totalEstimate, facets và top-5 của suggest đổi trong khi Nest còn giữ cache 60–300 s ⇒ diff giả. Phiên phải chạy khi index đứng yên (ghi _stats trước và sau).
- Golden nhánh ES không nạp lại được trên index con (BM25, fuzzy expansion, term suggester phụ thuộc toàn index). Nếu làm VCR sai (body ghi không phải body Nest thật), golden khớp giả. Cần chốt: body trong file phải trùng body probe offline sinh lại.
- limit>10000 (DTO không có @Max) và cursor sai số phần tử làm ES trả 400 ⇒ breaker. trafficgen hay golden bắn dồn ≥5 request với ≥50 % lỗi trong 10 s sẽ mở breaker Nest cho MỌI người dùng trong 30 s, và làm các tác tử hay phiên khác thấy degraded.
- go-redis và ioredis khác thông điệp lỗi: map fail-open của TokenBucket theo chuỗi 'ECONNREFUSED' sẽ sai. Redis sập ở Nest ⇒ MaxRetriesPerRequestError ⇒ 500 sau khoảng thời gian retry (cùng lớp với ID-008).
- Lệch Unicode và toLowerCase giữa V8 và Go (\s ASCII, Unicode 15 và 17, final sigma) ⇒ 400/200 khác nhau, key cache hay lọc prefix khác nhau, và so didYouMean khác nhau nếu dùng strings.ToLower hay regexp \s mặc định.
- Popular ở shadow (S4 bỏ cache): Go chạy aggregate 7 ngày cho MỖI request mirror, trong khi Nest chỉ chạy 1 lần mỗi giờ. Trên prod, với search_log lớn, đây là tải mới lên PG (cân nhắc sample). Dev thì không đáng kể.
- Partition search_log tháng 10 cũng sẽ thiếu (cron chỉ tạo tháng kế tiếp vào ngày 1), nên mọi INSERT tiếp tục lỗi. Mỗi request /search sinh 2 dòng ERROR/STATEMENT trong log PG, làm nhiễu log khi chạy trafficgen.
- Suggest không có fallback, và client ES của Go (MaxRetries 2, RequestTimeout 3000) có thể mất khoảng 9 s khi ES treo ⇒ gần mirrorTimeout 10 s của proxy ⇒ go_error giả.
- HEAD và 304 của /search vẫn INSERT search_log và vẫn tốn TB ở Nest; Go phải giữ đúng như vậy sau khi cắt (S2 chỉ tắt khi mirror). Nếu quên thì popular sẽ lệch về lâu dài.
- Cache kết quả của Nest dùng chung giữa các biến thể hoa/thường của q (key suggest lowercase): trên dev không sinh diff vì analyzer lowercase, nhưng golden chụp khi key đã tồn tại sẽ là kết quả của một request khác. Capture phải kiểm EXISTS và chờ hết TTL.

## Tác dụng phụ của lượt khảo sát

NestJS: tổng cộng 107 request GET/HEAD, không POST, không login. Danh sách đầy đủ ở <scratch>/ks1d/http-shadow/requests.jsonl, khung 09:49:05–10:00:34 UTC 2026-09-29.
- Theo route: popular 47 (gồm 32 GET liên tiếp T01–T32 để chụp 429 TokenBucket, XFF 10.199.9.9), suggest 24, search 34, /api/v1/metrics 2.
- Theo status: 200 ×75, 304 ×2, 400 ×25, 404 ×3, 429 ×2.
- Mọi request mang X-Forwarded-For 10.199.0.1 (hoặc 10.199.9.9) để không đụng bucket của người hay tác tử khác.

search.search_log:
- Trước: 0 dòng. Sau: 0 dòng. n_tup_ins của cả 3 bảng vẫn là 0.
- Khoảng 21 lần Nest thử INSERT (20 response 2xx của /search, gồm 1 HEAD, cộng 1 response 304), tất cả lỗi 'no partition of relation "search_log" found for row' và bị nuốt. Chúng nằm trong 146 dòng lỗi PG mà mọi tác tử cùng sinh ra trong 30 phút.

Redis (do Nest ghi khi xử lý GET của tôi, không lệnh ghi nào từ tôi; tất cả có TTL):
- tb:{search,suggest,popular}:10.199.0.1 và tb:popular:10.199.9.9 (PEXPIRE 120 s);
- rate_limit:10.199.0.1:<path> và rate_limit:10.199.9.9:/api/v1/search/popular (61 s; ZCARD 32 lúc kiểm);
- search:suggest:result:{dien, bronze, elegant metal key, σας, '  ', 'a b', 'a\u{10D50}'} (300 s);
- khoảng 15 key search:result:<h> (60 s);
- lock:search:* đã được Nest nhả;
- search:popular:v1:top20 được Nest SET lại '[]' EX 3600 ở mỗi GET popular 200 của tôi (khoảng 39 lần; giá trị không đổi).
- Lần kiểm cuối: chỉ còn tb:search:10.199.0.1 và tb:suggest:10.199.0.1, sắp hết hạn; không còn lock:*.

Breaker es-search của Nest: tôi gây 3 lần 'fail' (Q30, Q31, R04: limit=10001), mỗi lần cách xa nhau. Breaker không đổi trạng thái (không có cb_state_transitions; tỉ lệ fail thấp, volume trong cửa sổ < 5).

Elasticsearch: chỉ đọc (_cat/aliases, _cat/indices, _count, _settings, _mapping, _stats, và khoảng 35 lệnh GET _search có body). Lúc kết thúc: index_total 50007, merges 0, segments 7, như lúc bắt đầu.

Postgres: chỉ SELECT trong BEGIN READ ONLY, và docker logs (đọc).

Offline: chạy Node (dist của Nest với client giả, không mạng) và một chương trình Go tạm trong thư mục scratch (GOPROXY=off, dùng module cache). Không sửa repo Nest hay Go, không commit, không push, không khởi động hay dừng container nào.

---
