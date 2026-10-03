# SP1: Read path công khai — thiết kế

- **Ngày:** 2026-09-19. **Nhánh:** `sp1-spec`.
- **Spec gốc:** [`2026-09-12-flash-sale-go-migration-design.md`](2026-09-12-flash-sale-go-migration-design.md), §9 dòng SP1.
- **Bố cục:** [ADR-004](../../adr/004-bo-cuc-thu-muc.md) (L2+). **Thứ tự guard:** [ADR-001](../../adr/001-thu-tu-middleware-chain.md).
- **Bằng chứng:** [báo cáo khảo sát SP1](../research/2026-09-18-sp1-khao-sat.md), gọi tắt là "khảo sát". Mã `KS-R<n>` trong spec này trỏ tới mục nguy cơ R<n> của báo cáo đó, để khỏi lẫn với mã ruling `R-<nn>` của SP0.

## 0. Tóm tắt

SP1 port 11 route GET sang Go, và cắt **từng route một** qua shadow.

Ở hệ này GET **không vô hại**:
- Mọi GET đều ghi Redis, vì RateLimitGuard ZADD cả trên route `@Public` (KS-R1).
- `/search` INSERT vào `search.search_log` (KS-R2) và dùng chung cache Redis với Nest (KS-R3).

Mirror mù quáng sẽ nhân đôi các tác dụng phụ đó lên người dùng thật. Vì vậy, trước route đầu tiên phải có một **đường ống shadow**: proxy đánh dấu được bản mirror, và Go dựa vào dấu đó để tắt mọi tác dụng phụ.

SP1 chia **4 lát dọc**. Mỗi lát có một plan và một PR:

| Lát | Nội dung |
|---|---|
| 1a | đường ống shadow + `GET /categories/tree` |
| 1b | các route dùng sqlc |
| 1c | các route dùng `store_dynamic` |
| 1d | search |

Spec này thiết kế **chi tiết lát 1a**. Với 1b–1d, spec chỉ ghi phạm vi, quyết định đã chốt và rủi ro. Trước khi viết plan cho một lát sau, mục của lát đó được bổ sung chi tiết ngay trong file này và phải được duyệt. Lý do: 1a sẽ dạy ta nhiều điều về differ và traffic, những điều đó làm thay đổi thiết kế các lát sau.

## 1. Phạm vi

### 1.1 Trong SP1

Mọi route có prefix `/api/v1`.

| # | Route | Auth | Lát | Tầng dữ liệu |
|---|---|---|---|---|
| 1 | `GET /categories/tree` | public | 1a | sqlc |
| 2 | `GET /categories/:id/breadcrumb` | public | 1b | sqlc |
| 3 | `GET /shops/:id` | public | 1b | sqlc |
| 4 | `GET /products/:productId/images` | public | 1b | sqlc |
| 5 | `GET /categories/:id/descendants` | public | 1b | sqlc, 2 query |
| 6 | `GET /products/:idOrSlug` | JWT, không kiểm permission | 1b | sqlc, tra view + 5 query ghép map |
| 7 | `GET /products/:productId/reviews` | public | 1c.1 | `store_dynamic` (§7.1 điều kiện 1) |
| 8 | `GET /products` | JWT | 1c.2 | `store_dynamic` (§7.1 điều kiện 1, 2, 4) |
| 9 | `GET /search/suggest` | public + TokenBucket | 1d | ES |
| 10 | `GET /search/popular` | public + TokenBucket | 1d | sqlc aggregate + cache Redis |
| 11 | `GET /search` | public + TokenBucket | 1d | ES + FTS (`store_dynamic`) + INSERT log |

Mỗi route kéo theo HEAD của nó, vì HEAD dùng rule của GET (§5, P5).

### 1.2 Ngoài SP1

| Route | Đi đâu | Lý do |
|---|---|---|
| `GET /products/skus/search` | SP5 | autocomplete của admin flash-sale |
| `/shops/me`, `/shops/admin/list`, `/reviews/me`, `/seller/reviews`, `/admin/reviews/queue` | SP3 | cần PoliciesGuard (RBAC của SP2) |
| `/admin/search/dlq/size` | SP4/SP6 | cần AMQP và RBAC |
| `/shops/:shopId/vouchers`, `/feature-flags/bootstrap`, `/webhooks/*`, `/metrics`, `/api/docs*`, `/socket.io/` | cụm của chúng | ngoài read path |

`routes.yaml` là **allowlist từng route**. Cấm dùng wildcard `shadow`, vì `GET /webhooks/vnpay/ipn` có tác dụng phụ nghiệp vụ.

### 1.3 Nguyên tắc

- **Hợp đồng đóng băng.** Mọi hành vi quan sát được phải khớp Nest, kể cả lỗi.
- **Port nguyên lỗi (Rổ 2 của spec gốc §7.8), và ghi sổ.** Ví dụ:
  - `Boolean('false') === true`
  - cursor hỏng thì về trang 1
  - `OFFSET 1` nuốt dòng
  - `shops/:id` lộ `ownerId`
- **Sai khác mà Go không thể hoặc không nên khớp phải đăng ký** trong `docs/intentional-diffs.md` (§10.5).

## 2. Sổ quyết định

"Chủ dự án" = quyết định do chủ dự án chốt trong buổi brainstorm 2026-09-19. "Mặc định" = rút từ spec gốc hoặc khảo sát, đã trình và không bị bác.

| Mã | Quyết định | Ai chốt | Căn cứ |
|---|---|---|---|
| S1 | Phạm vi = public + `/products` + `/products/:idOrSlug`; `skus/search` sang SP5; route RBAC sang SP3/SP4 | chủ dự án | khảo sát §6 Q1 |
| S2 | `/search` **không INSERT** `search_log` khi request là mirror; bật lại khi cắt | chủ dự án | KS-R2 |
| S3 | **Bỏ hẳn** RateLimit và TokenBucket cho request mirror; differ loại cặp 429 | chủ dự án | KS-R1 |
| S4 | Cache search: khi shadow, Go bỏ qua cache (không đọc, không ghi, không lock); sau khi cắt, dùng namespace key **v2** (ngoại lệ cho key popular v1: S33) | chủ dự án | KS-R3 |
| S5 | Khi shadow, proxy gỡ `If-None-Match`/`If-Modified-Since`; Go không phát ETag (sai khác đăng ký); differ loại cặp 304 làm lưới an toàn | chủ dự án | KS-R5 |
| S6 | Thứ tự không xác định: phát SQL **cùng dạng Prisma**; differ so **multiset** cho descendants, popular, images; `skus` của detail so **đúng thứ tự** | chủ dự án | KS-R13 |
| S7 | Traffic tổng hợp từ script trong repo Go **được tính** vào ngưỡng ≥200 | chủ dự án | KS-R11 |
| S8 | Proxy đứng sau ingress, **trong suốt với XFF**; Go lấy IP = phần tử **phải nhất** của XFF | chủ dự án | KS-R4 |
| S9 | Chia 4 lát dọc 1a→1d | chủ dự án | §3 |
| S10 | Dấu mirror mang **bí mật bắt buộc** `SHADOW_MIRROR_SECRET` ở cả proxy lẫn Go | chủ dự án | §4 |
| S11 | Override sqlc `timestamp` → `time.Time` / `*time.Time`; luật 10 nâng lên 6 override | chủ dự án | §9.3 |
| S12 | Field hay đổi → outcome `diff_volatile`, **không** đọc lại Nest | chủ dự án | §11 |
| S13 | HEAD dùng rule GET ở proxy, và `middleware.GetHead` ở Go | mặc định | KS-R6 |
| S14 | Cursor popular/price quét toàn bảng: port nguyên; tối ưu keyset sau cutover, kèm property test. **Đã sửa bởi S27** | mặc định | KS-R8 |
| S15 | Phụ thuộc hỏng: mô phỏng Nest (RateLimit fail-open, TokenBucket 500, `/popular` lỗi DB thì `[]`); ngoại lệ JWT khi Redis lỗi (R-35 của SP0) | mặc định | KS-R16 |
| S16 | Lát 1b tách thành 1b.1 (4 route public + nền chung + seed) và 1b.2 (detail) | chủ dự án | §11.0 |
| S17 | Dữ liệu dev: seed SQL idempotent, chỉ thêm dòng, id có tiền tố `5b1b…`, dọn được; rebuild `product_view` bằng chính Nest; agent chạy cả hai | chủ dự án | §11.1 |
| S18 | Tài khoản riêng, login thật: `user_049900` cho golden, `user_049901…049920` cho trafficgen; mật khẩu lấy từ env | chủ dự án | §11.2 |
| S19 | Proxy: Table so trên `EscapedPath`, một `/` cuối, placeholder không khớp rỗng; rule nest so `EqualFold`; chặn `*` shadow/go lúc Reload; key rate limit giữ `EscapedPath` (đóng ruling 1a) | chủ dự án | §11.3 |
| S20 | Go: decode segment toàn cục (400) trước route; `RoutePath`; `DecodePathParams` trong guard; `httpx.Fail` log nguyên nhân 500 | chủ dự án | §11.4 |
| S21 | `unordered` có `by` và ghép cặp theo `id` (chặt hơn S6); `volatile` chỉ cho lệch lá cùng kiểu; report đếm theo status và có `-min-2xx` | chủ dự án | §11.5 |
| S22 | Fixture lọc `WHERE`; golden route JWT dùng `auth: golden`, replay tự ký token | chủ dự án | §11.6 |
| S23 | Detail: `catalog/product` import `catalog/productview` (allowlist); sửa parse Bearer của SP0 cho khớp Nest; jsonb chuẩn hoá theo JS | chủ dự án | §11.B |
| S24 | Fixture nhận thêm đuôi `ORDER BY <định danh>…` để giữ thứ tự dòng mà Nest đã trả (`skus` của detail); `auth` có thêm giá trị `golden-thua`; chốt golden route cần token miễn cả status 400 | mặc định (thực nghiệm plan 1b.2, 2026-09-20) | §11.6 |
| S25 | Seed 1b.2: thêm product 205–208 và **ba dòng `product_view` viết tay** cho product `deleted≠0` (ca mà rebuild của Nest không bao giờ tạo ra) | mặc định (thực nghiệm plan 1b.2, 2026-09-20) | §11.1 |
| S26 | Seed 1c: product `…0209` với điểm tổng hợp khớp đúng 62 review được tính, 4 review cho `…0205` giữ 4.50/2, `review_votes` bằng `helpful_count`; view của 209 dựng bằng rebuild một sản phẩm của Nest; không seed flash sale | chủ dự án (2026-09-21) | §12.1 |
| S27 | **Sửa S14:** trang ≥2 của popular/price_* dùng một câu `CTE MATERIALIZED` + `row_number()` với WHERE/ORDER BY của Prisma; bắt buộc integration test so với câu Prisma nguyên văn, test EXPLAIN và timeout | chủ dự án (2026-09-21) | §12.B |
| S28 | Lát 1c tách 1c.1 (nền + seed + reviews) và 1c.2 (listing); DoD của route danh sách thêm ngưỡng do trafficgen đếm: ≥100 response có `items` khác rỗng, ≥30 lượt nối trang bằng `nextCursor` thật | chủ dự án (2026-09-21) | §12.0, §12.5 |
| S29 | Cursor: decode base64 lỏng như Node; `createdAt` hợp lệ khi đúng Date Time String Format của ECMA-262; dạng legacy của V8 là sai khác ID-014 | chủ dự án (2026-09-21) | §12.3 |
| S30 | Truy vấn động chạy dưới context 8 giây; hết hạn trả 500 (ID-015) | chủ dự án (2026-09-21) | §12.2 |
| S31 | Reviews và listing so **đúng thứ tự**, không `unordered`: mọi ORDER BY kết thúc bằng `id` nên thứ tự toàn phần (thay phần "popular" của S6). Reviews không khai `volatile`; listing khai đúng 3 đường như detail | chủ dự án (2026-09-21) | §12.A, §12.B |
| S32 | Trước `store_dynamic.go` thứ ba (listing): vá khoảng trống (e) của ADR-004 §5 (map squirrel bị ghi khoá qua vật chứa), `so-huu-dong` đòi schema cho câu ĐỌC (trừ tên CTE khai trong cùng file), sửa lệch lexer (f), nâng hai chốt "không xanh rỗng" | chủ dự án (2026-09-24, sau review cuối 1c.1) | §12.B |
| S33 | **Sửa S4, ngoại lệ một key:** `search:popular:v1:top20` là dữ liệu vào dùng chung. Go-suggest chỉ GET key này ở mọi mode. Go-popular khi mirror đọc v1 chỉ-đọc; vắng, `[]` hay hỏng thì tự tính aggregate và **không** ghi. Sau cắt, Go-popular đọc/ghi v1 đúng như Nest (`EX 3600`, `[{query,searchCount}]`, rỗng là `[]`, không bao giờ `null`). Giữ thứ tự cắt suggest → popular → search | chủ dự án (QĐ1, 2026-09-29); nhánh mirror của popular: mặc định (controller) | KS1d Sg §8.6, Pp §8, Hd §6; §13.A, §13.A2 |
| S34 | ES trong CI là golden VCR: lúc chụp ghi cặp (body Nest gửi, response ES dev); replay dùng ES giả `httptest`, so body Go với body Nest bằng JSON và trả response đã ghi. `es: chet` cho nhánh ES sập. Test ES thật chỉ chạy local, skip báo to | chủ dự án (QĐ2) | KS1d Hd §4.2, Nn §5; §13.2 |
| S35 | Không can thiệp DB dev cho `search_log` (không partition, không seed). Nhánh có dữ liệu của popular và suggest chứng minh bằng integration test (câu Go so câu Nest nguyên văn) và golden từ app Nest offline. Popular miễn ngưỡng items và nối trang của S28; suggest đo ngưỡng trên `data.products` | chủ dự án (QĐ3) | KS1d Pp Q3, Hd C1 sửa; §13.1 |
| S36 | Lệch nhánh ES/FTS giữa Nest và Go vẫn là `diff`, không thêm outcome; xem tay theo `correlationId`; trafficgen không sinh ca làm ES lỗi | chủ dự án (QĐ4) | KS1d Hd Q4, Nn §1.6; §13.B |
| S37 | Lớp `\s` và `\p{L}\p{N}` của `q` là bảng sinh từ V8 (Node 24.15, ICU 78.2, Unicode 17) bằng script trong `scripts/probe`, kèm corpus Node. Hạ chữ cũng bằng bảng sinh từ V8 (map hạ chữ + tập `Cased`/`Case_Ignorable` + luật Final_Sigma) ⇒ khớp V8 tuyệt đối, không cần mã sai khác | chủ dự án (QĐ5); mở rộng sang hạ chữ: controller theo uỷ quyền của chủ dự án (2026-09-29) | KS1d Sg §7, C5 sửa; §13.2 |
| S38 | Lỗi Nest được port nguyên và ghi vào sổ mới `docs/nest-bugs.md` (mã `NB-nnn`), sửa sau cutover. Ngoại lệ: hành vi chỉ xảy ra khi có người ghi rác vào key Redis (JSON sai shape) thì không port, đăng ký ID-019 | chủ dự án (QĐ6); nơi đặt sổ: mặc định (controller) | spec gốc §7.8 Rổ 2; §13.2 |
| S39 | Chia 2 lát: 1d.1 = nền + suggest + popular; 1d.2 = search. **P6 dời sang 1d.1** (S43) | chủ dự án (QĐ7); chỗ đặt P6: controller | KS1d Hd §7, Nn §4.3; §13.0 |
| S40 | Golden nhánh FTS, suggest-500, `suggestions` và popular khác rỗng chụp bằng app Nest offline (mẫu `p-health-down.mjs`): ES cổng chết hoặc ES giả phát lại VCR, Prisma thật chỉ đọc, Redis giả, `SearchLogService` giả. Golden ghi nguồn probe; probe tự kiểm độ trung thực với golden sống | chủ dự án (QĐ8) | KS1d Sr Q1, Nn Q2, Sg Q4; §13.2 |
| S41 | Breaker `es-search` port máy trạng thái opossum 8.5.0 (R1–R9), tự viết ở `platform/breaker`. Hết 1500 ms thì Go huỷ request ES qua context (ID-017) | mặc định (controller) | KS1d Nn §1, Q4 |
| S42 | **Sửa S3, phần proxy:** proxy không gửi bản mirror khi Nest trả 429, vẫn ghi `skip_429` với `goStatus: 0`. Làm ở 1d.1, áp mọi rule | mặc định (controller) | KS1d Nn §1.6, Q5 |
| S43 | `q` ghi thô trong log như Nest. P6: `maskAttr` chuẩn hoá `KindAny` bằng JSON round-trip rồi `MaskDeep`; `MaskDeep` che giá trị không phải chuỗi dưới khoá PII như `maskPiiDeep`. Xong ở 1d.1, trước khi mount route search đầu tiên | mặc định (controller) | KS1d Nn §4, Q6; spec gốc §8 P6 |
| S44 | TokenBucket ở `platform/ratelimit` (1d.1). Breaker ở `platform/breaker` (1d.2), thêm vào danh sách platform đóng. Client ES là go-elasticsearch v8.19.7 đã có, cấu hình như Nest (MaxRetries 2, 0 ⇒ `DisableRetry`, 3000 ms mỗi lượt, retry 502/503/504, không backoff, gzip); một client dùng chung cho search, suggest và health | mặc định (controller) | KS1d Nn §3, Q7 |
| S45 | FTS ở `internal/search/store_dynamic.go`, đọc chéo `catalog.product_view` (`readers: [search]` đã có), qua `L6-sql` và `so-huu-dong`, hạn 8 s (S30) | mặc định (controller) | KS1d Sr Q8 |
| S46 | `search_log`: `created_at = clock.Now().UTC()` cắt về mili giây; INSERT bằng sqlc, fire-and-forget (goroutine, `WithoutCancel`, hạn 5 s), lỗi nuốt và log warn; bỏ khi mirror (S2) | mặc định (controller) | KS1d Sr §6, Q9, Pp P8 |
| S47 | Shadow suggest (và search) chỉ chạy ở dev, 0 replica. Môi trường có replica cần kế hoạch riêng (§14) | mặc định (controller) | KS1d Sg Q6 |
| S48 | Rủi ro DoS (input ẩn danh làm mở breaker dùng chung) được port nguyên, ghi NB-010 và §14. trafficgen và golden sống không bao giờ sinh các input đó | mặc định (controller) | KS1d Nn §1.4, Sr C1 sửa, Q6 |
| S49 | Cron partition của `search_log` ở lại Nest; port ở SP4 trước khi tắt Nest (§14) | mặc định (controller) | KS1d Pp §9, Q7 |
| S50 | **Sửa S31, khôi phục phần popular của S6:** `GET /search/popular` khai `unordered: [{path: data.items, by: [searchCount]}]`, kèm integration test so câu Go với câu Nest dưới 2 plan | mặc định (controller) | KS1d Pp Q5, P11 |
| S51 | Cache `/search`: mirror bỏ qua (S4). Sau cắt dùng `search:v2:result:<h>` (60 s) và `lock:search:v2:result:<h>`, `<h>` cùng thuật toán `hashKey` của Nest; không bao giờ ghi `null`; kết quả degraded không cache. Suggest dùng `search:v2:suggest:result:<lc>` và `search:v2:suggest:queries:<lc>` (300 s) | mặc định (controller) | S4; KS1d Hd §8 |
| S52 | Fail-open của TokenBucket so **chuỗi con đúng chữ** như Nest, không map ngữ nghĩa lỗi go-redis | mặc định (addendum; KS1d mâu thuẫn giữa các mảng) | KS1d Nn §2.6, TB-5; bác Sg §8.3, Hd §8 |
| S53 | Service của ba route chạy dưới `context.WithoutCancel(r.Context())`: client ngắt không làm đổi tác dụng phụ (failure của breaker, cache, `search_log`), như Node không theo dõi client ngắt | mặc định (addendum) | §13.B |

## 3. Chia lát và thứ tự cắt

**Luật chia:** mỗi món nền vào cùng lát với route **đầu tiên** cần nó. Kiểm lại bằng khảo sát:
- tree, breadcrumb, `shops/:id`, images, descendants và detail không có DTO query, nên bộ decode query theo JS chỉ cần từ 1c;
- squirrel chỉ cần từ reviews;
- ES, breaker, TokenBucket và cache chỉ cần ở `/search*`.

| Lát | Route, theo thứ tự cắt | Nền mới đi kèm |
|---|---|---|
| **1a** | tree | Proxy P1–P6, differ ghi mọi cặp + báo cáo, dấu mirror, `ClientIP`, `ratelimit`, `guard`, `StripSlashes`, `GetHead`, probe health, máy ép ADR-004 §8.1/§8.2/§8.4 + R-12, golden kèm fixture, trafficgen ẩn danh, `intentional-diffs.md`, `cutover-log.md` |
| **1b.1** | breadcrumb → `shops/:id` → images → descendants | Table trên `EscapedPath` + `EqualFold` cho rule nest, rule `/shops/me`, decode segment + `RoutePath` + `DecodePathParams`, `httpx.Fail`, differ `unordered`/`volatile`, fixture `WHERE`, seed dữ liệu biên (§11) |
| **1b.2** | detail | rebuild `product_view`, `auth: golden`, trafficgen có login, cấu hình `volatile` của detail (máy đã có từ 1b.1), sửa parse Bearer, jsonb theo JS (§11.B) |
| **1c.1** | reviews | squirrel + `IdentQuote`, luật `L6-sql` và `so-huu-dong` (ADR-004 §8.3), timeout truy vấn động, `platform/pagination`, `platform/jsquery` + ma trận `msg[0]`, gộp fixture trùng + `cursorFrom`, trafficgen đọc thân response, seed review (§12) |
| **1c.2** | `/products` | `ViewDTO`, CTE cho trang ≥2 của popular/price, EXPLAIN partial index, đo tải PgBouncer, thiết kế `sample` (§12.B) |
| **1d** | suggest → popular → search | client ES, breaker, TokenBucket, bỏ `search_log` khi mirror, cache v2, P6 `MaskDeep` |

Mỗi route cắt riêng, theo spec gốc §6.6. Lát sau có thể bắt đầu khi PR của lát trước đã merge, **không** phải chờ mọi route của lát trước cắt xong.

## 4. Luồng request và dấu mirror

### 4.1 Topology

```
client ──► nginx ingress ──► shadowproxy ──┬─► NestJS  (trả lời client)
          (ghi XFF)          (không nối XFF)└─► Go      (chỉ mode shadow: bản mirror, response dùng để diff)
                                              (mode go: proxy chuyển thẳng sang Go)
```

### 4.2 Hợp đồng dấu mirror

1. Header là `X-Shadow-Mirror`, giá trị là bí mật `SHADOW_MIRROR_SECRET`.
2. Proxy **xoá** header này khỏi **mọi** request của client, ở cả ba mode, trước khi forward.
3. Proxy gắn header **chỉ** lên bản mirror ở mode shadow.
4. `SHADOW_MIRROR_SECRET` **bắt buộc** ở cả `cmd/shadowproxy` lẫn `cmd/api`, dài tối thiểu 32 byte. Thiếu thì **không boot**, giống `JWT_SECRET` (`config.go`, `str(…, true)`); ngắn hơn 32 byte cũng không boot (kiểm độ dài là phần mới).
   - Lý do không cho phép "env rỗng thì tắt": nếu Go thiếu bí mật mà proxy vẫn mirror, Go sẽ âm thầm ZADD và INSERT gấp đôi, và không có tín hiệu nào báo ra.
5. Go so sánh bằng `subtle.ConstantTimeCompare`.
   - Khớp: đặt cờ vào context.
   - Không khớp (kể cả khi có header với giá trị sai): coi là request thường.
   - Cả hai trường hợp đều **xoá header** trước khi đi tiếp vào trong.
   - Lý do cần bí mật: nếu ai đó gọi thẳng Go, bỏ qua proxy, thì một header tự đặt là đủ để né rate limit và né ghi log.
6. Không tầng nào được log giá trị header này.

### 4.3 Ai được đọc cờ mirror

Package `internal/platform/mirror` cung cấp:
- `Middleware(secret string) func(http.Handler) http.Handler`
- `Is(ctx context.Context) bool`
- `With(ctx context.Context) context.Context`, chỉ dùng cho test

`test/arch` khoá danh sách package được import `platform/mirror`:
- `platform/middleware` (AccessLog)
- `platform/obs`
- `platform/ratelimit`
- `cmd/api`
- Từ 1d: thêm `search`.

Import từ bất kỳ nơi nào khác là đỏ. Lý do: cờ mirror là cách **duy nhất** để Go chạy khác đi giữa shadow và thật. Nếu cờ này được đọc ở chỗ không ai ngờ, "0 diff" không còn chứng minh được gì.

### 4.4 Tác dụng phụ bị tắt khi mirror

| Tác dụng phụ | Ở Nest | Lát | Cách tắt |
|---|---|---|---|
| RateLimit ZADD | `rate-limit.guard.ts:41-54` | 1a | `ratelimit` return sớm khi `mirror.Is` |
| TokenBucket HMSET | `throttler/token-bucket.lua:25-26` | 1d | như trên |
| INSERT `search_log` | `search.service.ts:121-134` | 1d | `search` bỏ INSERT khi `mirror.Is` |
| Cache/lock search | `search-cache.service.ts:64-107`, `search-suggest.service.ts:41-45,102`, `search-popular.service.ts:94-100` | 1d | `search` bỏ qua cache khi `mirror.Is` |

Log và metric **không** bị tắt, mà được gắn nhãn `mirror` (§7.1).

## 5. Proxy (lát 1a)

Code nằm ở `internal/proxy` và `cmd/shadowproxy`. Luật 9 của ADR-004 (không phụ thuộc hạ tầng) vẫn giữ nguyên.

**P1. Không nối XFF: đổi `Director` sang `Rewrite`.** Theo `go doc` (Go 1.25):
- trước khi gọi `Rewrite`, net/http xoá `Forwarded`, `X-Forwarded-For`, `X-Forwarded-Host`, `X-Forwarded-Proto`, và **xoá các tham số query không parse được** (ví dụ chứa `;`);
- `SetURL` đổi `Host` sang host của target.

Vì vậy `Rewrite` phải chép lại từ `pr.In`:

```go
Rewrite: func(pr *httputil.ProxyRequest) {
	pr.SetURL(target)
	pr.Out.Host = pr.In.Host                    // giữ Host gốc như NewSingleHostReverseProxy
	pr.Out.URL.RawQuery = pr.In.URL.RawQuery    // giữ nguyên chuỗi query, kể cả phần Go không parse được
	for _, h := range forwardedHeaders {        // Forwarded, X-Forwarded-For, X-Forwarded-Host, X-Forwarded-Proto
		if v, ok := pr.In.Header[h]; ok {
			pr.Out.Header[h] = v
		}
	}
}
```

Test khoá riêng từng điều sau:
- Upstream nhận `X-Forwarded-For` giống từng byte với request vào, kể cả khi có nhiều dòng header.
- Không có XFF vào thì upstream cũng không có XFF.
- `Host` được giữ nguyên.
- `?a=1;b=2` tới upstream nguyên văn.
- `-Proto`/`-Host` được giữ; `-Proto` cần cho cookie `secure` ở luồng login, vẫn đi Nest.

Áp dụng cho cả ba reverse proxy, dựng bằng cùng một hàm:
- `nest`;
- `go`, dùng cho mode go;
- `mirror`, cùng đích Go, dùng cho bản mirror ở mode shadow.

Tách riêng reverse proxy `mirror` để **chỉ** nó gắn dấu mirror (P2). Nhờ vậy traffic thật ở mode go không bao giờ mang dấu.

**P2. Dấu mirror**, theo §4.2 mục 2–3. Test:
- Client gửi `X-Shadow-Mirror` ở mode nest, go hoặc shadow: header không tới upstream nào, **trừ** bản mirror.
- Bản mirror mang đúng bí mật.

**P3. Correlation id dùng chung**, chỉ ở mode shadow. Nếu request chưa có `X-Correlation-ID`, proxy sinh `req-<uuid>` (cùng định dạng hai backend đang sinh) và gắn vào request **trước khi** clone bản mirror.
- Cả hai backend đều đọc header này nếu có: `correlation-id.middleware.ts:10` bên Nest, `internal/platform/middleware/correlation.go` bên Go.
- Nhờ vậy dòng diff nối được với log của cả hai phía.

**P4. Gỡ header điều kiện**, chỉ ở mode shadow. Bỏ `If-None-Match` và `If-Modified-Since` khỏi request **trước khi** clone, nên cả hai bản đều không có. Chỉ hai header này quyết định `req.fresh` của Express.
- Cái giá: trong lúc một route đang shadow, trình duyệt nhận 200 đủ thân thay cho 304 (ID-007, §10.5).

**P5. HEAD dùng rule của GET.** Trong `Table`, một rule `GET` khớp cả request `HEAD`, trừ khi một rule `HEAD` riêng khớp trước. Thứ tự "rule đầu tiên thắng" giữ nguyên. Test:
- HEAD tới route đang shadow thì được mirror.
- Rule `HEAD` riêng đặt trước thì thắng.

**P6. Tra bảng trả về cả rule.** Thêm `(*Table).Match(method, path) Rule`; `Mode()` gọi qua hàm này. Proxy truyền `Rule.Match` (mẫu, ví dụ `GET /api/v1/categories/tree`) cho differ, để thống kê được **theo route** chứ không theo URL cụ thể.

## 6. Differ và báo cáo (lát 1a)

### 6.1 Ghi mọi cặp

Hiện `JSONDiffer.Compare` **im lặng khi khớp** (`internal/proxy/differ.go:101`), nên không đếm được số cặp đã so. Sửa thành ghi **mỗi cặp một dòng** vào `test/shadow/results.jsonl`. File này đã nằm trong `.gitignore` qua `/test/shadow/*.jsonl`; file cũ `diffs.jsonl` bị bỏ.

```json
{"ts":"2026-09-20T03:04:05.123Z","rule":"GET /api/v1/categories/tree","method":"GET",
 "uri":"/api/v1/categories/tree?x=1","correlationId":"req-…","nestStatus":200,"goStatus":200,
 "outcome":"match","diffs":[]}
```

`ts` lấy từ `platform/clock`, vì luật 7 cấm gọi `time.Now()` ngoài `clock`.

### 6.2 Luật phân loại `outcome`

Xét theo thứ tự, luật đầu tiên đúng thì thắng:

| # | Điều kiện | `outcome` | Tính vào ngưỡng? |
|---|---|---|---|
| S | Rule khai `sample` (§12.B) và proxy **không chọn** request này. Ngay sau chốt GET/HEAD, trước khi đọc body hay gỡ `If-None-Match`, proxy rút `u ∈ [0, 1)` và chỉ mirror khi `u < sample`. Request không được chọn đi đúng như mode `nest`: **không mirror**, proxy không chờ response Nest. Dòng kết quả ghi trước khi chuyển request cho Nest, nên luật này đứng trước mọi luật dưới đây. Dòng ghi `nestStatus: 0`, `goStatus: 0`, `diffs: []`, `correlationId` là header client gửi (có thể rỗng). Rule không khai `sample` hay khai 1 thì proxy không rút số và không có dòng này | `skip_sample` | không (report hiện riêng ở cột `skip_sample`, sau `skip_nest_error`; `-min`, `-min-2xx` chỉ đếm cặp đã mirror) |
| 0 | `ErrorHandler` của reverse proxy phía **Nest** chạy (client huỷ, Nest sập, từ chối kết nối). Không có response Nest để so, nên proxy **không mirror**; client vẫn nhận 502 của `ErrorHandler` như trước. Dòng kết quả ghi `nestStatus: 502`, `goStatus: 0` và `diffs: ["nest: <lỗi>"]`. Luật này đứng trước `go_error` vì không có bản mirror nào; khi leg Nest thành công thì `go_error` vẫn là luật đầu tiên | `skip_nest_error` | không (report hiện riêng) |
| 1 | `ErrorHandler` của reverse proxy phía Go chạy (lỗi transport, timeout), **hoặc** hết `mirrorTimeout` khi Go đang gửi dở thân (lúc đó `ReverseProxy` không gọi `ErrorHandler`, chỉ để lại thân cụt). Dòng kết quả ghi `goStatus: 0` và `diffs: ["go: <lỗi>"]` | `go_error` | có, **như một diff** |
| 2 | Nest hoặc Go trả 429 | `skip_429` | không |
| 3 | Nest trả 304 | `skip_304` | không |
| 4 | Không có diff | `match` | có |
| 5 | Có diff, và mọi đường diff thuộc danh sách `volatile` của rule (từ 1b) | `diff_volatile` | báo riêng |
| 6 | Còn lại | `diff` | có |

Ignore list (`docs/ignore-list.md`) vẫn **rỗng**.

### 6.3 Báo cáo

`test/shadow/report` (package `main`) đọc `results.jsonl` và in bảng Markdown theo rule, gồm các cột: tổng; tám cột outcome match, diff, diff_volatile, skip_429, skip_304, skip_nest_error, skip_sample (§12.B), go_error; rồi match_2xx (số `match` có status Nest 2xx, §11.A) và nest_2xx, nest_3xx, nest_4xx, nest_5xx (số dòng theo nhóm status Nest, §11.5). Cột skip_nest_error hiện riêng để thấy phiên có bao nhiêu request Nest lỗi, nhưng **không** tính vào ngưỡng; skip_sample cũng vậy.

Cờ dòng lệnh:
- `-since <RFC3339>`: chỉ đếm một phiên.
- `-require "<rule>" -min 200`: exit 1 nếu `match < 200`, hoặc `diff + go_error > 0`.
- Từ 1b.1: `-min-2xx N` và `-mau-volatile N` (§11.5).

Bảng này là bằng chứng dán vào PR cắt route (§10.4).

## 7. Nền phía Go (lát 1a)

### 7.1 Middleware `mirror` và nhãn

`Base()` chèn `mirror.Middleware(cfg.ShadowMirrorSecret)` **ngay sau** `CorrelationID`, trước `Recover`/`AccessLog`, để access log của request mirror mang nhãn. Thứ tự các middleware khác giữ nguyên như ADR-001 và R-19.

- AccessLog ghi thêm attr `mirror=true|false`.
- Metric HTTP của `obs` có thêm label `mirror`.

### 7.2 `httpx.ClientIP(r)`

Mô phỏng `req.ip` với `trust proxy = 1` (`BE/main.ts:52`, gói `proxy-addr`):
1. Nối mọi dòng `X-Forwarded-For` bằng `", "`, như Node gộp header lặp.
2. Tách theo `,` và trim khoảng trắng.
3. Có ít nhất một phần tử thì trả phần tử **phải nhất**.
4. Không có XFF thì trả host của `r.RemoteAddr`.

Tuyệt đối không dùng `middleware.RealIP` của chi. Hàm đó ưu tiên `True-Client-IP` và `X-Real-IP` rồi mới tới phần tử **trái nhất** của XFF, nên vừa khác Nest vừa bị giả mạo được (KS-R4). Spec gốc §4.3 đã được sửa theo (§15).

Ca đã biết: không có XFF thì Node trả dạng IPv4-mapped `::ffff:1.2.3.4` còn Go trả `1.2.3.4`. Ca này chỉ gặp ở dev, vì ingress luôn ghi XFF (ID-005).

### 7.3 `internal/platform/ratelimit`

Port nguyên `common/guards/rate-limit.guard.ts`:

| Mặt | Hành vi |
|---|---|
| Subject | `authn.UserFrom(ctx)` có user thì dùng `user.ID`, nếu không thì `httpx.ClientIP(r)`. Route public không qua authn nên luôn dùng IP, giống `jwt-auth.guard.ts:35` return trước khi gán `req.user` |
| Key | `redis.Keys.RateLimit(subject, r.URL.EscapedPath())`, tương ứng `req.path` thô của Express. `StripSlashes` (bản tự viết, §7.5) chỉ đổi `RoutePath` chứ không đổi `r.URL`, nên `/tree/` vẫn có key riêng, giống Nest Đứng sau shadowproxy, `req.path` của Nest cũng đúng bằng `EscapedPath()` của request vào proxy (đã probe, §11.3) |
| Lệnh | Một pipeline: `ZREMRANGEBYSCORE key 0 now-window` → `ZCARD key` → `ZADD key now "<now>-<6 ký tự base36 ngẫu nhiên>"` → `EXPIRE key ceil(window/1000)+1` |
| Quyết định | Theo ZCARD đọc **trước** ZADD. `count >= max` thì trả 429 `Quá nhiều request. Vui lòng thử lại sau <ceil(window/1000)> giây.` |
| Cấu hình | `RATE_LIMIT_MAX` (mặc định 100), `RATE_LIMIT_WINDOW_MS` (mặc định 60000), cùng tên env với Nest (`config/env.validation.ts:39-40`). SP1 không có route nào dùng `@RateLimit` override (chỉ auth, payment, refund, webhook có), nên chưa làm override |
| Redis lỗi | **Fail-open**: log warn rồi cho qua. Khớp ioredis: `results[1][1] ?? 0` ra 0 khi lệnh lỗi (KS-R1) |
| Mirror | `mirror.Is(ctx)` thì return ngay, không chạm Redis |

`now` lấy từ `platform/clock`, tính bằng mili giây.

### 7.4 `internal/platform/guard`

Chồng guard theo route, theo thứ tự ADR-001: JWT → RateLimit → (TokenBucket, FeatureFlag, CSRF, thêm ở lát hoặc SP sau).

```go
type Set struct {
	Verifier *authn.Verifier
	Limiter  *ratelimit.Limiter
}

func (s Set) Public() func(http.Handler) http.Handler    // RateLimit
func (s Set) Protected() func(http.Handler) http.Handler // authn → RateLimit
```

- Mỗi route trong `Mount` phải bọc bằng đúng một trong hai.
- `cmd/api/router_test.go` mở rộng phép kiểm "route không công khai trả 401" với một **danh sách route public khai tường minh**:
  - route trong danh sách, gọi không token, thì không được trả 401;
  - route ngoài danh sách thì phải trả 401.
- 404 do không khớp route không đi qua guard, nên không ZADD, giống Nest (`routes-resolver.js:72-82`).

### 7.5 `StripSlashes`, `GetHead`, health

- `buildMux` đăng ký `r.Use(middleware.StripSlashes, chimw.GetHead)`, **sau** `obs.Middleware()`. Middleware cấp mux chạy trước bước so route, nên cả hai đều có tác dụng.
  - `StripSlashes` là P5 của spec gốc. Express `strict: false` chấp nhận **một** dấu `/` cuối, và so route trên pathname **thô**. Dùng bản tự viết ở `internal/platform/middleware`, **không** dùng `chimw.StripSlashes`: bản của chi lấy `r.URL.Path` (đã decode) khi có `/` cuối, trong khi chi so trên `r.URL.RawPath` khi không có, nên `/api/v1/health/%6Cive/` và `/api/v1/health%2Flive/` từng khớp `/health/live` (Go 200, Nest 404). Bản tự viết lấy path theo đúng thứ tự của chi (`RoutePath` → `RawPath` → `Path`), cắt **một** dấu `/` rồi gán `RoutePath`, không đổi `r.URL`.
  - `GetHead` tiện tay sửa lỗi SP0 "HEAD `/health/*` trả 404" (khảo sát §7).
- `health.Mount` chuyển từ `r.Route("/health", …)` sang đường dẫn đầy đủ. ADR-004 §6 chỉ giữ `r.Route` tới khi xong P5.
- Golden HEAD và golden dấu `/` cuối được chụp **cho từng route**, không suy từ lý thuyết.

### 7.6 Config mới

| Biến | Bắt buộc | Mặc định | Dùng ở |
|---|---|---|---|
| `SHADOW_MIRROR_SECRET` | có, ≥32 byte | — | api, shadowproxy |
| `RATE_LIMIT_MAX` | không | 100 | api |
| `RATE_LIMIT_WINDOW_MS` | không | 60000 | api |

Cập nhật `.env.example` và CI theo. Giá trị dev của bí mật phải thay trước lần deploy thật đầu tiên, cùng danh sách với `JWT_SECRET`.

### 7.7 Probe `/health/ready` khi phụ thuộc sập

Khảo sát kết luận Nest trả **500** `Internal server error` khi DB hoặc Redis sập, vì indicator ném lỗi thô chứ không phải `HealthCheckError` (`health.controller.ts:63-70`). Nhưng kết luận đó đến từ **đọc code**. Go hiện trả 503 (`internal/health/handler.go:125,142,162`), và 503 đó đã được chụp từ Nest ở một kịch bản khác.

Probe `scripts/probe/p-health-down.mjs`:
- Dựng một app Nest tối giản từ `node_modules` và `dist` của repo Nest: đúng `HealthController`, đúng `HttpExceptionFilter`, với Prisma/Redis giả ném lỗi.
- Chụp status và body.
- Probe **không** chạy app Nest đầy đủ, vì một instance thứ hai sẽ chạy cron và consumer trên hạ tầng dùng chung. Probe cũng không đụng container.

Kết quả của probe được lưu thành golden `health-ready-db-down` và `health-ready-redis-down` trong `test/golden/responses/` (ghi rõ nguồn là probe, không phải app đầy đủ), và Go sửa cho khớp các golden đó. Nếu probe không kết luận được thì đăng ký diff.

## 8. Máy ép (lát 1a)

Các mục này thuộc ADR-004 §8 và phải xong **trước handler đầu tiên**.

| Mục | Làm gì | Ở đâu |
|---|---|---|
| §8.1: luật 5 có kiểu (R-09) | Dùng `go/types`, chỉ stdlib, không thêm dependency. Importer là `"gc"`, đọc export data do `go list -deps -export` sinh ra. Không dùng `"source"` vì đo được 2 phút 59 giây cho riêng `internal/health`, do go-elasticsearch kéo theo khoảng 1.100 package; `"gc"` mất khoảng 0,45 giây. Với mỗi `handler*.go`, mọi định danh dùng trong file (`types.Info.Uses`, `Types`, `Selections`) mà kiểu hoặc đối tượng thuộc `github.com/jackc/pgx*`, `internal/platform/pg`, hay package sqlc `*db` đều đỏ. Nhờ vậy bắt được cả `h.deps.Pool.Exec(…)` với `Deps` khai ở file khác. Có ca đỏ và ca xanh như các luật khác | `test/arch` |
| §8.2: luật (c) theo method sinh | Đọc các file `*.sql.go` trong package sqlc để lập map method → file `.sql` nguồn (sqlc sinh file `<nguồn>.sql.go`). Module X gọi (selector trên `*Queries`) một method sinh từ file không thuộc X, theo `db/query/<ctx>/<X>[_<chủ đề>].sql`, thì đỏ. Tên method sqlc là duy nhất trong một package, nên phân tích AST là đủ | `test/arch` |
| §8.4: danh sách module đóng | `owner`/`writers`/`readers` trong `db/ownership.yaml` phải thuộc danh sách module khai ở policy, gồm module đã có thư mục và module tương lai khai tường minh. Gõ nhầm là đỏ | `test/arch` |
| R-12 | Luật 9 (shadowproxy) kiểm trên `go list -deps ./cmd/shadowproxy`, nên bắt được driver bị kéo vào gián tiếp qua package ngoài module | `test/arch` |
| Cờ mirror | Allowlist import `platform/mirror` (§4.3) | `test/arch` |
| §8.3: analyzer `Sprintf`-SQL | Hoãn sang 1c, trước SQL dựng động đầu tiên | — |
| §8.5: RabbitMQ trong CI | Không kích hoạt trong SP1, vì read path không dùng MQ | — |

## 9. Route `GET /api/v1/categories/tree`

### 9.1 Hợp đồng Nest

Nguồn: `category.controller.ts:19-25`, `category.service.ts:69-91`.

- Handler có `@Public()`, nên bỏ qua `Authorization` hoàn toàn, kể cả token hỏng (KS-R10). Route không có DTO query, nên query lạ bị bỏ qua.
- Query `findMany` toàn bảng `catalog.categories`, `orderBy: [level asc, position asc, name asc]`, không có `take`.
- Dựng cây trong 2 lượt:
  - Lượt 1 dựng map `id → {...row, children: []}`.
  - Lượt 2 duyệt **theo thứ tự hàng**. Có `parentId` và cha tồn tại thì node được đẩy vào `children` của cha. Còn lại, gồm cả trường hợp cha không tồn tại, thì node thành root.
- Node có 10 key theo thứ tự model Prisma, cộng `children`:
  `id, name, slug, iconUrl|null, level, position, parentId|null, isActive, createdAt, updatedAt, children`
- `createdAt`/`updatedAt` là `TIMESTAMP(3)` được hiểu là UTC, in dạng `YYYY-MM-DDTHH:mm:ss.SSSZ`.
- msg là `Lấy cây category thành công`.
- Có RateLimit theo IP (route public).

### 9.2 Thiết kế Go

| File | Nội dung |
|---|---|
| `db/query/catalog/category.sql` | `-- name: ListCategoriesForTree :many`: liệt kê 10 cột tường minh, `ORDER BY level ASC, position ASC, name ASC`. PG tự sort nên collation giống hệt Nest |
| `sqlc.yaml` | thêm mục `catalogdb` theo mẫu đã comment trong file (`<<: *go_chung`, `out: internal/catalog/internal/catalogdb`) |
| `internal/catalog/category/module.go` | `Deps{DB, Guards guard.Set}`: `DB` là pool Postgres. `New` tự gọi `catalogdb.New(d.DB)`, vì `cmd/api` **không import được** `internal/catalog/internal/catalogdb` (luật `internal/` của compiler). `Mount(r)`: `r.With(d.Guards.Public()).Get("/categories/tree", h.tree)`, dùng đường dẫn đầy đủ bên dưới `/api/v1` |
| `internal/catalog/category/handler.go` | chỉ làm việc HTTP: gọi `svc.Tree(ctx)`, rồi `httpx.WriteOK(w, nodes, "Lấy cây category thành công")` |
| `internal/catalog/category/service.go` | `Tree(ctx) ([]*Node, error)`: gọi query qua một interface nhỏ không export (ADR-004 §5), rồi dựng cây đúng thuật toán 2 lượt. Dùng con trỏ `*Node` để giữ ngữ nghĩa tham chiếu như JS: node đã gắn vào cha vẫn nhận thêm con ở các lượt sau |
| `internal/catalog/category/dto.go` | `Node`: `IconURL *string`, `ParentID *uuid.UUID` (không `omitempty`), `CreatedAt`/`UpdatedAt httpx.Time`, `Children []*Node`. `Children` luôn khởi tạo `[]*Node{}` nên lá ra `[]`. Bảng rỗng trả `[]`, không phải `null` |
| `cmd/api/wire_catalog.go` | `mountCatalog(r, d, g)`: dựng `category.New(category.Deps{DB: d.Pool, Guards: g})`, rồi `Mount` |
| `db/ownership.yaml` | không đổi: `catalog.categories` đã có chủ `catalog/category` |

### 9.3 Override `timestamp` của sqlc (S11)

Với `sql_package: pgx/v5`, sqlc sinh cột `timestamp` thành `pgtype.Timestamp`, và muốn lấy giá trị thật phải tự kiểm `Valid`. Schema có 84 cột `TIMESTAMP(3)` và 1 cột `TIMESTAMP(6)` (spec gốc §5.2 ①). Quên kiểm một lần là NULL biến thành `"0001-01-01T00:00:00.000Z"`, không có lỗi nào báo. Đây là cùng lý do SP0 đã override uuid.

Thêm 2 override ở cấp gốc `sqlc.yaml`:

```yaml
      - db_type: "pg_catalog.timestamp"
        go_type: "time.Time"
      - db_type: "pg_catalog.timestamp"
        nullable: true
        go_type:
          import: "time"
          type: "Time"
          pointer: true
```

Nullable phải viết **dạng object**. Với sqlc v1.31.1, dạng chuỗi `go_type: "*time.Time"` sinh ra `**time.Time`, bật hay tắt `emit_pointers_for_null_types` đều vậy (đã chạy thử).

- Luật 10 (`test/arch/codegen_test.go`, `kiemOverrideSqlc`) đổi từ "đúng 4 override" thành "đúng 6".
- Luật 10 từ chối override nullable viết dạng chuỗi.
- Code sinh bị cấm chứa `pgtype.Timestamp` (so nguyên từ, để `pgtype.Timestamptz` không bị bắt nhầm) và con trỏ kép `**`.
- pgx đọc `timestamp` vào `time.Time` với location UTC. DTO vẫn bắt buộc dùng `httpx.Time` (spec gốc §5.2 ①).

### 9.4 Ca biên, mỗi ca có test

| Ca | Kỳ vọng | Tầng test |
|---|---|---|
| Thứ tự anh em | giữ đúng thứ tự hàng của query | unit |
| Cha không tồn tại | node thành root | unit |
| Bảng rỗng | `data: []` | unit |
| Chu trình (A↔B, hoặc A tự làm cha mình) | Nest trả **200**, và các node trong chu trình **biến mất** khỏi cây: mỗi node đều có cha tồn tại nên không node nào thành root, và từ root không đi tới được chu trình. Kết quả này đo bằng probe chạy `CategoryService.getTree()` thật (`scripts/probe/p-category-tree.mjs`); bản đầu của spec đoán sai là 500. Go khớp 200. Thêm một lưới an toàn: nếu chu trình lọt tới encoder thì `encoding/json` phát hiện chu trình con trỏ và `writeJSON` trả 500, không tràn stack | unit, so byte với output probe |
| Tên tiếng Việt, cùng `level`/`position` | thứ tự theo collation của PG. Test so với thứ tự chính PG trả về, không ghim cứng danh sách, vì Postgres dev (Alpine/musl) và CI (Debian/glibc) xếp `en_US.utf8` khác nhau | `store_integration_test.go` |
| HEAD, dấu `/` cuối, `?x=1`, `Authorization: Bearer rác` | giống request thường | golden |
| `If-None-Match` | Nest 304, Go 200 (ID-001) | golden |
| Quá ngưỡng | 429 đúng message; điền sẵn ZSET trong Redis thật | integration |
| Request mirror | không tạo key `rate_limit:*` nào | integration |

### 9.5 `routes.yaml`

```yaml
- match: "GET /api/v1/categories/tree"
  mode: shadow
- match: "*"
  mode: nest
```

HEAD tự đi theo rule GET (P5).

## 10. Kiểm chứng lát 1a

### 10.1 Golden kèm fixture, chạy trên CI

**Vấn đề.** `test/contract/golden_replay_test.go` replay sang một Go đang chạy (`GO_UPSTREAM`) và bị skip ở `-short`, nên CI không bao giờ chạy nó. Với route có dữ liệu, cách này còn mong manh: DB dev đổi là golden lệch.

**Thiết kế:**
1. Thêm một trường mới vào mục `test/golden/requests.yaml`: `fixture: [catalog.categories]`, liệt kê các bảng mà route đọc.
2. `scripts/capture-golden.sh`: với mục có `fixture`, **trong cùng một lượt**:
   - chạy `scripts/dump-fixture.sh`, tức là `docker exec flashsale_postgres pg_dump -U root -d flashsale --data-only --column-inserts --disable-triggers --strict-names -t <bảng>…`, chỉ đọc, trên container đang chạy (không khởi động container nào), ghi ra `test/golden/fixtures/<id>.sql`;
   - sau đó chụp response như hiện nay.
   - Dùng `--column-inserts` để fixture là SQL thuần, `pgx` `Exec` được (không cần `COPY FROM stdin`).
   - Dùng `--disable-triggers` vì `categories.parent_id` là FK tự tham chiếu. Nạp fixture vì vậy cần superuser; `root` ở dev và CI đều là superuser.
   - Dùng `--strict-names` để gõ sai tên bảng thì báo lỗi, không ra fixture rỗng.
3. Dời helper dựng DB trắng (`taoDatabaseTrang`, `napSchema` trong `test/integration/schema_snapshot_test.go`) sang package dùng chung `test/testdb` (file không phải `_test.go`, chỉ test import). Việc dời xảy ra ở task của route tree, vì `store_integration_test.go` của nó là nơi đầu tiên cần helper.
4. Test mới `cmd/api/golden_fixture_test.go`, skip ở `-short`:
   - Với mỗi golden có `fixture`: dựng DB trắng từ `db/schema.sql` cộng fixture, và dựng **router thật** (`buildRouter`) với pool và Redis thật.
   - Replay đúng request đã chụp, rồi so status, và so body như differ (có cấu trúc, lá tuyệt đối).
5. `make test-int` thêm `./cmd/...`, nên job `integration` của CI chạy test này.
6. Golden 200 chụp **từ Nest thật**. Golden nào Go cố ý khác (ID-001) thì test ghi rõ kỳ vọng lệch thay vì bỏ qua.

**Golden cần chụp cho tree:** 200, HEAD, dấu `/` cuối, `?x=1`, `Authorization: Bearer rác`, `If-None-Match` (lấy ETag từ lần chụp 200). Việc chụp cũng ZADD vào Redis dev, không đáng kể.

### 10.2 Sinh traffic: `test/shadow/trafficgen`

Là package `main`. Lát 1a chỉ có request ẩn danh; phần login nhiều tài khoản để sang 1b.

- **Người dùng ảo.** Mỗi người dùng ảo gắn một `X-Forwarded-For: 10.<a>.<b>.<c>` cố định của riêng nó, giả vai ingress. Proxy trong suốt với XFF (P1), còn Nest và Go đều lấy phần tử phải nhất, nên tải được trải qua nhiều bucket rate limit.
- **Nhịp độ.** Giữ dưới 100 request/phút cho mỗi cặp (IP, path). Ví dụ 300 request ở 2 request/giây với 20 IP, mỗi IP khoảng 15 request trong 150 giây.
- **Biến thể.** Kịch bản cho mỗi route là dữ liệu Go (`scenarios_<ctx>.go`). Với tree: thường, HEAD, dấu `/` cuối, `?x=1`, `Authorization: Bearer rác`, `If-None-Match` giả.
- **Cờ dòng lệnh:** `-proxy`, `-route`, `-n`, `-rps`, `-ips`.
- Unit test kiểm hai điều: kịch bản phủ đủ biến thể, và bộ lập lịch không vượt nhịp (IP, path).
- Traffic duyệt tay qua FE cũng được tính.

### 10.3 Runbook phiên shadow

1. **Nest:** do chủ dự án chạy (`:8100`), cùng hạ tầng dev. Agent **không** khởi động container.
2. **Go api:** `go run ./cmd/api` (`:8180`), dùng chung `DATABASE_URL`/`REDIS_*` với Nest, và `SHADOW_MIRROR_SECRET=<bí mật dev>`.
3. **Proxy:** `ROUTES_FILE=routes.yaml NEST_UPSTREAM=http://localhost:8100 GO_UPSTREAM=http://localhost:8180 SHADOW_MIRROR_SECRET=<cùng bí mật> go run ./cmd/shadowproxy` (`:8000`).
4. `go run ./test/shadow/trafficgen -proxy http://localhost:8000 -route categories-tree -n 300 -rps 2 -ips 20` (`-route` là tên kịch bản trong `scenarios_<ctx>.go`, không phải mẫu rule). Có request lỗi transport (proxy không nghe…) thì trafficgen in số lỗi và **exit 1**: dừng, sửa rồi chạy lại bước này.
5. `go run ./test/shadow/report -since <mốc bắt đầu> -require "GET /api/v1/categories/tree" -min 200`: **exit 0** mới đạt. Từ lát 1b thêm `-min-2xx 150` (DoD §11.A: ≥150 match có status Nest 2xx), để một phiên toàn 404 không "đạt".
6. Có `diff` hoặc `go_error` thì sửa Go, **không** sửa golden hay ignore list, rồi chạy lại từ bước 4.

### 10.4 Cắt route và `docs/cutover-log.md`

- PR 1a để tree ở `shadow`. PR body chứa bảng báo cáo của một phiên đạt ngưỡng, chạy trên đầu nhánh.
- Sau khi merge, **một PR riêng** đổi đúng một dòng `routes.yaml` sang `go`, kèm một dòng mới trong `docs/cutover-log.md`:

  | Ngày | Route | Mode | match | diff | diff_volatile | skip | go_error | PR | Ghi chú |
  |---|---|---|---|---|---|---|---|---|---|

- Rollback là revert đúng dòng đó rồi `kill -HUP` proxy.

### 10.5 `docs/intentional-diffs.md`

Mỗi mục gồm: mã, route, hành vi Nest, hành vi Go, lý do, khi nào xem lại. Các mục khởi đầu (1a):

| Mã | Phạm vi | Nest | Go / proxy | Lý do | Xem lại khi |
|---|---|---|---|---|---|
| ID-001 | mọi GET đã cắt | ETag weak, 304 khi `req.fresh` | không phát ETag, luôn 200 | byte JSON khác nhau nên không tái tạo được ETag; API không đặt `Cache-Control` | FE bắt đầu dựa vào cache HTTP |
| ID-002 | mọi route qua proxy | `%xx` hỏng trong path: 400 `Failed to decode param '<raw>'` (envelope JSON) | net/http trả 400 `text/plain` `400 Bad Request` ngay lúc parse, ở **mọi mode** | proxy không nhận được request để chuyển tiếp | có yêu cầu giữ envelope cho ca này |
| ID-003 | route đã cắt | Express không phân biệt hoa thường khi so route | `Table` và chi phân biệt, nên biến thể hoa về Nest (hoặc 404 khi đã tắt Nest) | FE luôn dùng chữ thường | trước khi tắt Nest |
| ID-004 | `OPTIONS` | Nest trả preflight | `Table` so method, nên preflight luôn về Nest | Go đã có `middleware.CORS` nhưng chưa kiểm khi thiếu Nest | trước khi tắt Nest |
| ID-005 | RateLimit | không có XFF: subject là `::ffff:a.b.c.d` | `a.b.c.d` | chỉ gặp ở dev; prod luôn có XFF từ ingress | đổi topology |
| ID-006 | route `Protected` | JWT gặp Redis lỗi: 401 `Token không hợp lệ` | 500 | R-35 của SP0: sự cố Redis không phải "không có phiên"; trả 401 sẽ đẩy mọi người dùng vào luồng refresh hoặc đăng xuất hàng loạt mỗi khi Redis chập chờn | — |
| ID-007 | route đang `shadow` | client có thể nhận 304 | client luôn nhận 200 đủ thân | P4 gỡ header điều kiện để so được | tự hết khi route rời shadow |
| ID-008 | Redis sập, ở mọi route qua RateLimit và `/health/ready` | ioredis thử lại lâu (`/health/ready`: 500 sau khoảng 43 giây) | go-redis thử lại ngắn hơn (khoảng 1,7 giây) | status và body khớp; chỉ độ trễ khác (probe Task 14) | cắt `/health/*` sang Go |
| ID-009 | mọi response JSON | không escape `<>&` | `json.Marshal` escape thành `\u003c…` | parse ra hai bên bằng nhau; chỉ byte khác | có consumer so byte |

### 10.6 DoD của lát 1a

1. CI xanh cả 3 job (`unit`, `integration`, `schema-drift`); job `integration` chạy golden-fixture của tree.
2. Mỗi thay đổi P1–P6 có test proxy riêng; differ có test cho từng dòng của §6.2 (trừ dòng 5, thuộc 1b).
3. Mỗi luật mới ở §8 có ca đỏ và ca xanh, và chạy xanh trên repo thật.
4. Probe `/health/ready` có kết luận, Go đã khớp hoặc đã đăng ký.
5. Báo cáo một phiên shadow trên đầu nhánh: `GET /api/v1/categories/tree` có **match ≥ 200, diff = 0, go_error = 0**, dán vào PR.
6. Có `docs/intentional-diffs.md` và `docs/cutover-log.md`. ADR-004 §8 đánh dấu các mục đã xong. Memory tiến độ được cập nhật.

## 11. Lát 1b: route dùng sqlc

Mục này là **addendum chi tiết** của lát 1b, viết theo quy trình ở §0 và được chủ dự án duyệt ngày 2026-09-19. Bằng chứng nằm ở [khảo sát lát 1b](../research/2026-09-19-sp1b-khao-sat.md), gọi tắt "KS1b". Khảo sát gồm 6 mảng đọc code NestJS và **probe NestJS đang chạy**; mỗi khẳng định trọng yếu có một người phản biện kiểm lại. Khẳng định nào bị bác thì **bản sửa ở cuối mảng đó là bản đúng**.

### 11.0 Chia lát và thứ tự cắt (S16)

| Lát | Route, theo thứ tự cắt | Plan / PR |
|---|---|---|
| **1b.1** | breadcrumb → `shops/:id` → images → descendants | một plan, một PR |
| **1b.2** | `products/:idOrSlug` (detail, JWT) | một plan, một PR |

- Phần nền chung (11.3–11.6) và seed dữ liệu biên (11.1) đi cùng **1b.1**.
- Rebuild `product_view`, golden có JWT, trafficgen đăng nhập và việc sửa parse Bearer đi cùng **1b.2**.
- **`volatile`:** máy (khai trong `routes.yaml`, outcome `diff_volatile`, `report -mau-volatile`, §11.5) vào **1b.1**, nhưng không rule nào của 1b.1 khai `volatile`. Rule đầu tiên dùng nó là detail của **1b.2** (§11.B).
- Mỗi route vẫn cắt riêng bằng một PR một dòng, như tree (§10.4).

### 11.1 Dữ liệu dev (S17)

**Hiện trạng** (KS1b, probe DB):
- `product_view` có **0 dòng**, nên mọi detail trả 404.
- Không có shop nào có `status≠1`, `deleted=1`, `description` NULL hay `logo_url` khác NULL.
- Không có sản phẩm `deleted=1` hay `status=0`, không có sản phẩm không ảnh; mỗi sản phẩm đúng 3 ảnh, không tie.
- Category không có `icon_url`, không có `is_active=false`, độ sâu tối đa 3.

Nếu giữ nguyên dữ liệu này, phiên shadow sẽ ra "0 diff" mà không đi qua một nhánh biên nào.

**Seed** (1b.1; agent chạy, chủ dự án đã duyệt):
- File `scripts/seed-sp1b.sql` được commit trong repo Go. Script chạy idempotent (`INSERT … ON CONFLICT DO NOTHING`) và **chỉ thêm dòng**, không sửa dòng seed cũ. Mọi id có dạng cố định `5b1b0000-0000-7000-8000-…`.
- `scripts/seed-sp1b-clean.sql` dọn dữ liệu seed bằng cách xoá theo tiền tố id, theo đúng thứ tự khoá ngoại.
- Các ca biên phải có:
  - shop `status` 0 và -1; shop `status=1` mà `deleted=1`; shop có `description` NULL kèm `logo_url` khác NULL;
  - sản phẩm `deleted=1`; sản phẩm `status=0`; sản phẩm không ảnh; sản phẩm có 2 ảnh trùng `(position, created_at)`;
  - SKU `status=0`; SKU không có dòng `inventories`;
  - category có `icon_url`, category `is_active=false`, một nhánh sâu 4 tầng, kèm đủ dòng `category_closures`.
- Seed category làm đổi output của tree, route đã cắt sang Go. Hai backend đọc chung DB nên không lệch nhau; golden tree có fixture riêng nên CI không vỡ.

**Seed bổ sung cho detail** (1b.2, S25; cùng file, cùng luật chỉ-thêm-dòng):
- Product `…0205` đủ biến thể: 2 attribute, 4 value, SKU `status=0` đứng trước SKU `status=1`, một SKU có jsonb mang key dạng số nguyên (`"10000"`) và giá trị số `1.0`, giá lẻ, inventory flash sale, `avg_rating` khác NULL, `description` NULL.
- Product `…0206` có `category_id` NULL.
- **Ba dòng `product_view` viết tay**, vì rebuild của Nest chỉ dựng view cho product `deleted=0`, còn `markDeleted` là một câu UPDATE:
  - `…0201` (product `deleted=1`): view `deleted=1` → 404;
  - `…0207` (product `deleted=1`, có attribute và SKU): view còn sống → 200 với `attributes: []`, `skus: []`;
  - `…0208` (product `deleted=2`): view `deleted=2, status=1` → 200, vì Nest so `=== 1`.

  Mỗi cột của ba dòng này bằng đúng giá trị SQL rebuild của Nest sẽ tính nếu bỏ điều kiện `deleted`; plan có bước đối chiếu bằng máy với SQL đọc từ repo Nest. View của mọi product `deleted=0` vẫn do `_rebuild-all` dựng.
- Trong một sản phẩm seed, SKU `status=0` mang id nhỏ hơn mọi SKU `status=1` và được chèn theo id tăng dần. Khi đó thứ tự index `(product_id, status, TID)`, thứ tự heap và thứ tự khoá chính trùng nhau, nên golden của id seed tất định ở cả dev lẫn DB fixture.
- Hệ quả đã biết: view `…0207` còn sống nên listing `/products`, FE và FTS của Nest sẽ thấy sản phẩm này dù product đã xoá. Lát 1c cần biết khi chụp golden listing.

**Rebuild `product_view`** (1b.2; agent chạy):
- Agent gọi `POST /api/v1/admin/product-view/_rebuild-all` của Nest bằng tài khoản admin seed, kèm cặp cookie `XSRF-TOKEN` và header `x-xsrf-token` bằng nhau. Nest trả 201 `{rebuilt, failed}` và tạo khoảng 50.000 dòng.
- Không tự chép SQL rebuild: view phải đúng là view do Nest dựng.
- Rebuild **không** phát outbox, nên Elasticsearch không đồng bộ theo. Lát 1b không đọc ES nên chấp nhận được.

**Dữ liệu cho trafficgen.** trafficgen không đọc DB. Runbook có một bước `psql` chỉ đọc, xuất file JSON gồm id category, shop, product, slug thật cùng các id seed biên. trafficgen đọc file này qua cờ `-data`.

### 11.2 Tài khoản (S18)

| Việc | Tài khoản |
|---|---|
| `capture-golden.sh` | `user_049900@flashsale.com` |
| trafficgen | `user_049901…user_049920@flashsale.com` |
| rebuild `product_view` | admin seed |

- Mọi user seed dùng chung một mật khẩu (KS1b, cùng một hash bcrypt). Mật khẩu đọc từ env `SEED_USER_PASSWORD`, mặc định lấy `SMOKE_USER_PASSWORD`. **Không hard-code.** Tiện thể sửa `capture-golden.sh`, vốn đang hard-code tài khoản smoke.
- Luồng: `POST /auth/login`, tự refresh trước khi access token hết hạn (900 giây), `POST /auth/logout` cuối phiên.
- Tác dụng phụ đã biết:
  - mỗi lần login tạo một phiên Redis 7 ngày và một dòng `platform.audit_logs` (`user.login.success`); logout xoá phiên và ghi thêm một dòng `user.logout` (đo thật khi soạn plan 1b.2: mỗi vòng login + logout là hai dòng, không còn phiên nào);
  - mỗi user tối đa 5 phiên, phiên cũ nhất bị đá.

  Dùng dải tài khoản riêng để không đá phiên của người hay công cụ khác.

### 11.3 Nền proxy (1b.1)

- **P7. Table so khớp trên `r.URL.EscapedPath()`** (KS-R7; KS1b nền Go §1).
  - Path của request phải bắt đầu bằng `/`; chỉ cắt **đúng một** `/` cuối.
  - Segment rỗng không khớp rule nào, trả `ModeNest`. Placeholder `{x}` **không khớp segment rỗng**.
  - Pattern của rule vẫn chuẩn hoá bằng `Trim` như cũ.
  - Chốt golden (`ruleThieuGoldenFixture`) cũng đổi sang `EscapedPath()`, để dùng cùng một định nghĩa với proxy.
- **P8. Rule mode `nest` so literal không phân biệt hoa thường** (ASCII `EqualFold`). Probe: `/shops/ME` ở Nest trả 401 vì khớp route `me`. Rule shadow/go vẫn phân biệt hoa thường (ID-003). Chiều này an toàn, vì chỉ đẩy thêm traffic về Nest.
- **P9. `parseRules` từ chối `*` ở mode shadow/go**, cả lúc `LoadRoutes` lẫn lúc `Reload`.
- **`routes.yaml` thêm `GET /api/v1/shops/me → nest`**, đặt trước `GET /api/v1/shops/{id}`. KS1b đã liệt kê mọi va chạm theo số segment; đây là rule nest duy nhất cần thêm.
- **Key rate limit giữ `EscapedPath()`**, và **đóng ruling hoãn từ 1a.** Probe: `ReverseProxy` ghi request-line xuống upstream bằng `EscapedPath() + ?RawQuery`, nên Nest đứng sau proxy cũng thấy `req.path` ở dạng này (key `rate_limit:…:/api/v1/shops/%7Ba%7D`). Test ở `internal/proxy` khoá tiền đề này với các ca `{a}`, `a|b`, `é`, `a#b`, `%7e`, `a;b`.

### 11.4 Nền router Go (1b.1)

Thứ tự khớp Nest: decode segment (400) → khớp route (404) → JWT (401) → RateLimit → handler.

- **Decode segment toàn cục.** Middleware cấp mux, đặt trong `buildMux` và chạy trước khi khớp route.
  - Mỗi segment của path dưới `/api/v1` (lấy từ `RawPath` nếu có, không thì từ `EscapedPath()`) phải qua được `url.PathUnescape` và cho ra UTF-8 hợp lệ.
  - Không qua thì trả 400 `{"success":false,"data":null,"msg":"Failed to decode param '<segment thô>'"}`, giữ nguyên hoa/thường của segment thô.
  - Căn cứ (KS1b, bản sửa C1 của mảng nền Go): lỗi này nằm ở middleware toàn cục `forRoutes('*')` của Nest. Nó xảy ra trước mọi guard (không 401, không ZADD), và **xảy ra cả khi không khớp route nào**.
- **`middleware.RoutePath` thay `StripSlashes`.** Đặt `rctx.RoutePath` = `r.URL.RawPath` nếu khác rỗng, không thì `r.URL.EscapedPath()`, rồi cắt một `/` cuối. Không đổi `r.URL`. Nhờ vậy param của chi luôn ở dạng thô và chỉ decode **đúng một lần**; tránh bẫy `%2541` bị decode hai lần thành `A` (KS1b, bản sửa C7).
- **`middleware.DecodePathParams`** được gắn vào đầu `guard.Set.Public()` và `Protected()`, nên mọi route có param đều có nó.
  - Param rỗng (chi khớp `/categories//breadcrumb` với `id=""`) → 404 `Cannot <METHOD> <RequestURI>`. Hàm `notFoundEnvelope` được tách thành `httpx.WriteRouteNotFound` để dùng chung.
  - Mỗi param được `PathUnescape` một lần rồi ghi đè vào `rctx.URLParams`, để handler dùng `chi.URLParam` như bình thường.
- **`httpx.Fail(w, r, err)`**: ghi envelope như `WriteError`. Khi status ≥500 thì cất `err` vào một chỗ trong context, và AccessLog ghi thêm attr `error` (việc hoãn từ 1a). Thông điệp lỗi của pgx có thể chứa input của người dùng; việc che thông tin nhạy cảm thuộc P6.
- **Giới hạn đã biết:**
  - `%zz` bị net/http chặn trước router (ID-002).
  - Response 400 do decode ở Nest **không** có header `X-Correlation-ID` (middleware correlation chưa chạy), và golden so header hai chiều. Vì vậy `DecodeSegments` của Go gỡ header này khi trả 400; golden lát 1b.1 khoá điều đó. Bản đầu của spec ghi nhầm đây là giới hạn chấp nhận được.
  - Byte non-ASCII thô trong request-line (ID-010): Nest trả 400 thân rỗng. Go route và decode trên path **thô** (`r.URL.RawPath`, không escape lại): UTF-8 hợp lệ (`é`) thì ra như dạng `%XX` tương ứng (vd `/shops/é` → 500 do 22P02, như `/shops/%C3%A9`); byte không phải UTF-8 (`\xff`) thì 400 envelope `Failed to decode param '\ufffd'` (json.Marshal đổi byte hỏng thành U+FFFD), không `X-Correlation-ID`. Trong topology thật, proxy chuyển tiếp `EscapedPath()` nên không gặp.

### 11.5 Differ và độ bền (1b.1)

- **Rule mang spec so sánh.** `proxy.Rule` có thêm con trỏ `Spec *CompareSpec{Unordered map[string][]string; Volatile map[string]bool}`, nên `Rule` vẫn so sánh được bằng `==`. `Differ.Compare` nhận cả `Rule` thay vì chuỗi. Spec đi theo đúng rule đã khớp, nên SIGHUP reload chen giữa cũng không làm đọc nhầm bảng mới.
- **Cú pháp trong `routes.yaml`.**
  - `unordered: [{path: data, by: [depth]}]`. Viết tắt `unordered: [data]` nghĩa là `by: []`.
  - `volatile: [data.viewedAt, "data.skus[*].soldCount"]`.
  - Đường JSON có dạng `^[A-Za-z_]\w*(\.[A-Za-z_]\w*|\[\*\])*$`. Differ chuẩn hoá `[0]` thành `[*]` trước khi so.
  - Validate toàn-hoặc-không ngay trong `parseRules`.
- **`unordered` có `by`** (S21, chặt hơn S6).
  - Dãy khoá `by` của hai bên phải bằng nhau theo đúng vị trí. Chỉ trong mỗi đoạn liên tiếp có khoá bằng nhau thì mới so như multiset, theo dạng chuẩn hoá của JSON.
  - Phần tử lệch được **ghép cặp theo `id`** rồi walk tiếp, để lệch lá vẫn phân loại được.
  - Descendants dùng `by: [depth]`; images dùng `by: [position, createdAt]`.
- **`volatile`.** Cặp chỉ ra `diff_volatile` khi **mọi** lệch là giá trị lá **cùng kiểu JSON** tại đường đã khai. Mất key, lệch kiểu, lệch độ dài hay lệch status vẫn là `diff`.
- **Golden replay chỉ áp `unordered`**, không áp `volatile`, vì dữ liệu fixture đóng băng.
- **Report:**
  - thêm cột đếm theo nhóm status của Nest (2xx, 4xx, 5xx);
  - thêm cờ `-min-2xx N`: exit 1 khi số cặp `match` có status Nest 2xx nhỏ hơn N;
  - thêm cờ `-mau-volatile N`: in N dòng mẫu cùng các đường volatile gặp nhiều nhất, để dán vào PR cắt route (S12).
- **Độ bền:**
  - Go đứt giữa thân: `mirrorRP` dùng một `Transport` bọc `resp.Body` để ghi lại lỗi đọc, nên cặp đó ra `go_error` thay vì `diff`.
  - Nest đứt giữa thân: leg Nest được bọc `recover`. Gặp `http.ErrAbortHandler` thì ghi `skip_nest_error` rồi panic lại, để client vẫn bị cắt kết nối như ở mode nest.

### 11.6 Golden (1b.1 và 1b.2)

- **Fixture lọc theo `WHERE`.** Mục `fixture` trong `requests.yaml` nhận thêm dạng `"<schema.bảng> WHERE <điều kiện>"`.
  - `dump-fixture.sh` sinh `INSERT` bằng một câu SELECT chỉ đọc: `format('INSERT INTO … SELECT … FROM json_populate_record(NULL::…, %L);', row_to_json(t))`. Câu này bỏ cột GENERATED (`is_generated='NEVER'`) và giữ nguyên mili giây cùng literal số. Kết quả được bọc bằng `ALTER TABLE … DISABLE/ENABLE TRIGGER ALL`. Từ 1c.1, cột `jsonb` mang JSON `null` (ví dụ `images` của review) được giữ đúng là JSON `null`: `json_populate_record` vốn biến nó thành SQL NULL và vỡ ràng buộc `NOT NULL`.
  - Dạng nguyên bảng vẫn dùng được cho bảng nhỏ (`categories`, `category_closures`, `shops`).
  - **Đuôi `ORDER BY`** (S24): `"<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]"`, định danh khớp `[a-z_][a-z0-9_]*` (gồm cả `ctid`). Khi có, dòng được sắp theo danh sách đó, khoá chính nối sau làm tie-break. Không khai thì vẫn sắp theo khoá chính, nên fixture của 1b.1 không đổi một byte.
    - Lý do: detail trả `skus` theo thứ tự Index Scan `(product_id, status, TID)`, không `ORDER BY`, và 49 840/50 000 sản phẩm dev có thứ tự heap khác thứ tự `id`. Golden detail khai `catalog.product_skus WHERE … ORDER BY status, ctid`, để thứ tự chèn trong DB fixture trùng thứ tự Nest đã trả.
    - Giới hạn: một dòng từng bị HOT update giữ TID gốc trong index nhưng mang `ctid` mới, nên `status, ctid` có thể lệch thứ tự index scan của nguồn. Trước khi chọn một sản phẩm dev làm golden 200, plan kiểm bằng SELECT chỉ đọc rằng hai thứ tự trùng nhau; lệch thì chọn sản phẩm khác.
  - Fixture phải có đủ bảng phụ mà route đọc tới. Ví dụ golden images phải kèm dòng `catalog.products` tương ứng.
  - Lý do: dump nguyên bảng quá lớn để commit — products 46 MB, product_images 33 MB, product_skus 95 MB, inventories 59 MB.
- **`auth: golden`** (1b.2). Giá trị hợp lệ: `golden` (`Authorization: Bearer <tok>`) và `golden-thua` (`Bearer <tok> thua`, ca `split(' ')` của Nest, S24). Mục có `auth` không được kèm `special` hay tự khai header `Authorization`.
  - `capture-golden.sh` login **một lần** mỗi lượt bằng `user_049900`, gắn `Authorization: Bearer <tok>` khi chụp, logout cuối lượt (kể cả khi lượt chụp hỏng giữa chừng). Token **không** được lưu vào golden; một chốt ở `-short` quét mọi golden tìm chuỗi dạng JWT.
  - Khi replay, test tự ký HS256 `{sub, role:"USER", sid, tokenType:"access", iat, exp: now+300}` bằng `JWT_SECRET` của môi trường test, `SET session:<sid>` tạm trong Redis, rồi dọn key phiên và key rate limit khi xong.
- **Chốt mở rộng:** golden kèm fixture có status **ngoài {400, 401}** mà trỏ vào route không thuộc `publicRoutes` thì bắt buộc có `auth`; thiếu thì đỏ ở `-short`. Status 400 được miễn (S24) vì DoD §11.B đòi golden `%FF` → 400 **trước auth**, tức không kèm token.

### 11.A Bốn route của 1b.1

Hợp đồng dưới đây đã probe trên NestJS thật (KS1b). **Nguyên tắc chung:**
- Id đi qua dạng text rồi ép kiểu phía server (`$1::text::uuid`, hoặc `sqlc.arg(id)::text::uuid`). Như vậy PG `uuid_in` quyết định hợp lệ: chữ hoa, `{…}`, 32 hex liền và nhóm 4 đều trả 200; chuỗi rác, `urn:uuid:` hay có khoảng trắng trả 500 `Internal server error`.
- Không dùng `uuid.Parse` của Go cho param.
- `/categories/tree/breadcrumb` trả 500 ở cả hai phía, vì chi cũng backtrack sang `{id}`.

| Route | Module (L2+) | SQL, cùng dạng Prisma | Hợp đồng |
|---|---|---|---|
| `GET /categories/{id}/breadcrumb` | `catalog/category` (đã có) | Q1: `category_closures WHERE descendant_id=$1 ORDER BY depth DESC`; Q2: `categories WHERE id = ANY($1::uuid[])`. Thứ tự cuối lấy từ **Q1**; không gom id trùng | msg `Lấy breadcrumb thành công`; mỗi node 10 key như tree, không có `children`. Q1 rỗng → 404 `Category không tồn tại`. Ancestor có trong Q1 mà mất ở Q2 (race) → phần tử `null` |
| `GET /shops/{id}` | `catalog/shop` (mới) | `shops WHERE id=$1::text::uuid AND status=1 LIMIT 1`; **không** lọc `deleted` | msg `Lấy thông tin shop thành công`; 9 key `id, ownerId, name, description\|null, logoUrl\|null, status, deleted, createdAt, updatedAt`. Không có dòng → 404 `Shop không tồn tại hoặc đã ngừng hoạt động` |
| `GET /products/{productId}/images` | `catalog/productimage` (mới); đọc chéo `catalog.products` bằng file `.sql` có header `-- cross-read: catalog.products (chủ: catalog/product)` (`readers` đã có) | kiểm `products WHERE id=$1 AND deleted=0` (**không** xét `status`); rồi `product_images WHERE product_id=$1 ORDER BY position ASC, created_at ASC` | msg `Lấy danh sách ảnh sản phẩm thành công`; 8 key `id, productId, url, alt\|null, position, isMain, createdAt, updatedAt`. Không có sản phẩm hoặc đã xoá → 404 `Không tìm thấy sản phẩm` |
| `GET /categories/{id}/descendants` | `catalog/category` | Q1: `category_closures WHERE ancestor_id=$1 AND depth>0 ORDER BY depth ASC`; Q2 như breadcrumb. Thứ tự cuối lấy từ **Q1** | msg `Lấy descendants thành công`; 10 key rồi `depth` ở cuối. Q1 rỗng → 200 `[]`. Descendant mất ở Q2 → `{"depth":n}` |

**Chi tiết:**
- **Thứ tự tie của descendants** do PG quicksort trên thứ tự vật lý của closure. Khi giữ đúng dạng Q1, Go ra y hệt Nest trên cùng DB (KS1b đã chạy thử nhiều biến thể SQL). Không được viết thành JOIN, thêm tie-break hay sort trong Go.
- **DTO:**
  - dùng type `Category` riêng: 10 key như `Node` của tree nhưng **không có `children`** (`internal/catalog/category/dto.go`). Dùng `*Node` thì mỗi phần tử thừa key `children`, sai hợp đồng Nest;
  - breadcrumb là mảng các `*Category`, để phần tử có thể là `null`;
  - descendants là struct `Descendant` nhúng `*Category` kèm `Depth`, để khi Category thiếu thì chỉ còn key `depth`;
  - thời gian dùng `httpx.Time`.
- **sqlc:** thêm query vào `db/query/catalog/category.sql`, và tạo mới `db/query/catalog/shop.sql`, `db/query/catalog/productimage.sql`. Tên method phải duy nhất trong package `catalogdb`.
- **`publicRoutes`** thêm 4 pattern, mỗi pattern kèm bằng chứng `@Public()`.
- **`routes.yaml`**, theo thứ tự cắt, rule nào cũng qua `shadow` trước rồi mới `go`:
  - `GET /api/v1/shops/me → nest` phải đứng trước `/shops/{id}`;
  - descendants khai `unordered: [{path: data, by: [depth]}]`;
  - images khai `unordered: [{path: data, by: [position, createdAt]}]`.
- **Golden mỗi route** (có fixture):
  - 200;
  - 404 hoặc `[]`;
  - 500 (id rác);
  - 400 (`%FF`);
  - 404 (param rỗng);
  - UUID viết hoa, `{uuid}`;
  - dấu `/` cuối, HEAD;
  - các id seed biên (shop `status≠1` và `deleted=1`; sản phẩm đã xoá, `status=0`, không ảnh, ảnh tie; category có icon, tắt, sâu 4 tầng).
- **trafficgen:** thêm kịch bản `categories-breadcrumb`, `shops-id`, `products-images`, `categories-descendants`, đọc id từ file `-data`. Id rác chiếm khoảng 5%, vì mỗi lần Nest trả 500 lại ghi một stack trace vào log.
- **DoD mỗi route:**
  - golden-fixture xanh trong CI;
  - phiên shadow đạt **≥200 match, 0 diff, 0 go_error, và ≥150 match có status Nest 2xx**;
  - cắt route bằng PR một dòng, kèm dòng mới trong `cutover-log`.

### 11.B Route detail của 1b.2

**Module** (S23):
- `catalog/product` import `catalog/productview`, với cạnh allowlist trong `test/arch/policy_test.go`: `{catalog/product → catalog/productview}`.
- Căn cứ:
  - `catalog.product_view` thuộc `catalog/productview` theo `ownership.yaml`, và luật (c) theo method sinh cấm `product` gọi method sinh từ file query của productview;
  - DAG của ADR-004 đã có cạnh `search → catalog/productview`;
  - Nest cũng tách như vậy (`ProductViewRepository`);
  - lát 1c sẽ đặt SQL động của view vào đúng module chủ của view.
- `product` khai một interface nhỏ không export để đọc view. Wiring ở `wire_catalog.go`.
- File query phải đặt tên `db/query/catalog/productview.sql`. Tên `product_view.sql` sẽ bị luật ownership hiểu là module `product`, chủ đề `view`.
- Đọc `catalog.inventories` (chủ `catalog/stock`) bằng header cross-read; `readers` đã có sẵn.

**Luồng** (KS1b, mảng detail, gồm cả bản sửa C6):
1. `idOrSlug` khớp regex UUID lỏng `/i` (`product.controller.ts:32-35`, port nguyên văn) thì tra view theo id, ngược lại tra theo slug.
2. `!view || deleted===1 || status!==1` → 404 `Không tìm thấy sản phẩm`.
3. Chạy **5 query**, không JOIN:
   1. `products WHERE id=$1 AND deleted=0 LIMIT 1`;
   2. `product_attributes WHERE product_id … ORDER BY position ASC`;
   3. `product_skus WHERE product_id …`, **không `ORDER BY`**;
   4. `attribute_values WHERE attribute_id = ANY(…) ORDER BY position ASC`;
   5. `inventories WHERE sku_id = ANY(…)`, không `ORDER BY`.

   Nest chạy nhánh attributes và nhánh skus song song; Go có thể chạy tuần tự vì kết quả không đổi.
4. Trả `{...25 key của view theo thứ tự trong product-view.prisma, attributes, skus}`, msg `Lấy thông tin sản phẩm thành công`. Product đã xoá mà view còn thì `attributes` và `skus` đều là `[]`.

**Thứ tự `skus`.** Thứ tự này do plan của PG quyết định: index scan trên `(product_id, status)` theo TID. FE thêm SKU active **đầu tiên** vào giỏ, nên phải khớp chính xác (S6).
- Giữ đúng dạng predicate của Prisma.
- Integration test so thứ tự Go với câu SQL nguyên văn của Prisma chạy trên cùng DB, gồm cả SKU `status` lẫn lộn.
- Differ so đúng thứ tự, không `unordered`.

**Serialization:**
- decimal dùng `shopspring .String()`;
- thời gian dùng `httpx.Time`;
- `inventory` ra `null` khi thiếu;
- jsonb (`skuAttributes`, `sku.attributes`) được **chuẩn hoá theo `JSON.parse`/`JSON.stringify` của JS** (`1.0` → `1`, giữ thứ tự key như PG trả về). Việc này kéo từ 1c về.

**Auth:**
- Route dùng `guard.Protected()`; subject của rate limit là userId.
- **Sửa parse Bearer của `internal/platform/authn` cho khớp `split(' ')` của Nest.** KS1b đã probe:
  - `Bearer <tok> thừa`: Nest chấp nhận;
  - `Bearer␣␣<tok>` (hai dấu cách): Nest trả 401 `Token không tồn tại`.

  Hợp đồng đóng băng nên phải sửa theo Nest, kèm golden cho từng ca. Thay đổi này đụng code SP0 và có hiệu lực cho mọi route Protected.

**`volatile` của detail:**

```yaml
volatile: [data.viewedAt, data.updatedAt, data.totalStock, "data.skus[*].soldCount",
  "data.skus[*].inventory.totalStock", "data.skus[*].inventory.reservedStock",
  "data.skus[*].inventory.flashSaleReserved", "data.skus[*].inventory.flashSaleSold",
  "data.skus[*].inventory.updatedAt"]
```

Căn cứ: KS-R18 và KS1b. Consumer của Nest cập nhật view bất đồng bộ, còn `inventories` và `product_skus` đổi mỗi lần checkout.

**Trình tự và DoD:**
1. Rebuild `product_view` (11.1).
2. Chụp golden `auth: golden`:
   - 200 theo id và theo slug;
   - UUID viết hoa;
   - 404 (không có, view `deleted=1`, view `status=0`);
   - `%FF` → 400 trước auth;
   - 401 cho các dạng header Authorization;
   - variants rỗng.
3. Phiên shadow, trafficgen dùng tài khoản riêng. Đạt khi **≥200 match, 0 diff, 0 go_error, và ≥150 match có status Nest 2xx**. `diff_volatile` được đếm riêng, và PR cắt route kèm mẫu đã xem bằng tay (`-mau-volatile`).

### 11.7 Hoãn

- **Timeout Redis** (liveness phụ thuộc Redis): hoãn tới PR cắt `/health/*`, hoặc trước khi probe k8s trỏ vào Go. Đổi bây giờ sẽ làm lệch phép đo của ID-008.
- Các mục khác của lát 1a hoãn sang 1b đều đã có chỗ trong 11.3–11.5.

## 12. Lát 1c: route dùng `store_dynamic`

Mục này bổ sung ngày 2026-09-21, sau khảo sát KS1c (`docs/superpowers/research/2026-09-21-sp1c-khao-sat.md`; khẳng định bị bác thì bản sửa trong bảng phản biện là đúng). Quyết định S26–S31. Nó thay nội dung "phạm vi và quyết định" trước đó của §12.

### 12.0 Chia lát và thứ tự cắt (S28)

| Lát | Route | Nền mới đi kèm | Plan / PR |
|---|---|---|---|
| **1c.1** | `GET /products/:productId/reviews` (public) | squirrel + `pg.IdentQuote`, luật `L6-sql` và `so-huu-dong`, timeout truy vấn động, `platform/pagination`, `platform/jsquery`, gộp fixture trùng + `cursorFrom`, trafficgen đọc thân response, seed review | một plan, một PR |
| **1c.2** | `GET /products` (listing, JWT) | `ViewDTO` dùng chung với detail, CTE cho trang ≥2 của popular/price (S27), đo tải PgBouncer, thiết kế `sample` | một plan, một PR, sau khi 1c.1 merge |

- Mỗi route vẫn cắt riêng bằng một PR một dòng, như tree (§10.4).
- Plan 1c.2 viết theo §12.B và KS1c; trước khi viết, nếu 1c.1 dạy thêm điều gì thì sửa §12.B và xin duyệt lại phần sửa.

### 12.1 Dữ liệu dev (S26)

**Hiện trạng** (KS1c, mảng dữ liệu):
- `catalog.product_reviews`, `review_votes`, `review_reports` đều 0 dòng và **chưa từng có dòng nào** (`n_tup_ins = 0`). Seed của Nest không tạo review.
- Tạo review qua API của Nest không khả thi: `assertReviewable` đòi đơn `COMPLETED` đã giao trong 30 ngày, dev có 0 đơn như vậy; API cũng không tạo được các ca biên cần có.
- Dev có 0 dòng `is_flash_sale = true`; `avg_rating` khác NULL chỉ ở `…0205` (4.50, 2 đánh giá, đang lệch với 0 review).

**Seed bổ sung** (1c.1; cùng luật S17: chỉ thêm dòng, idempotent, tiền tố `5b1b0000-0000-7000-8000-`, dọn được). Thêm khối "Lát 1c" vào **chính** `scripts/seed-sp1b.sql` và `scripts/seed-sp1b-clean.sql`:
- Clean xoá `catalog.review_votes` rồi `catalog.product_reviews` theo tiền tố **trước** `catalog.products`, vì FK `product_reviews → products` là `ON DELETE RESTRICT`.
- **Product `…0209`** ("nhiều đánh giá") thuộc shop `…0104`, `status = 1, deleted = 0`, kèm 1 SKU, inventory và một ảnh main. Điểm tổng hợp **ghi sẵn đúng bằng** giá trị aggregator của Nest sẽ tính cho các review được tính điểm (`PUBLISHED` + `FLAGGED`): `avg_rating = 3.68`, `review_count = 62`, `star_distribution = {"1":7,"2":7,"3":9,"4":15,"5":24}`.
- **Review trên 209:**
  - 60 `PUBLISHED`: 5★×24, 4★×15, 3★×9, 2★×6, 1★×6. Với `limit` mặc định 20 là đúng 3 trang, trang cuối đầy (nên `nextCursor = null` trên một trang đầy);
  - 2 `FLAGGED` (1★, 2★): được tính điểm, không hiện ở route public;
  - 2 `HIDDEN`, 1 `REMOVED` có `deleted_at`, 1 `PUBLISHED` có `deleted_at`: bị loại khỏi cả danh sách lẫn điểm; dùng làm cursor cho ca "nuốt dòng".
- **Review trên `…0205`:** 4★ `PUBLISHED` (có `seller_reply` + 2 ảnh), 5★ `PUBLISHED` (có `video_url`, `images = []`), 1 `HIDDEN`, 1 `REMOVED` có `deleted_at` ⇒ điểm vẫn đúng 4.50 / 2 như dòng hiện có, không sửa dòng nào.
- **Ca biên** trong các review `PUBLISHED`: 5 review trùng `created_at` tới mili giây; 3 review trùng `(helpful_count, created_at)`; `helpful_count` 0, 3, 7, 12; `images` là `[]`, 1 ảnh, 9 ảnh, jsonb `null` (quirk `hasMedia`, xem §12.A); có và không có `seller_reply`; `edited_at` + `edit_count > 0`; `is_verified = false`; `comment` NULL và có ký tự unicode; thời gian cố định với mili giây theo luật mã của file seed.
- **`review_votes`:** số dòng của mỗi review đúng bằng `helpful_count` của nó. Nest đếm lại `helpful_count` từ bảng này mỗi lần vote, nên thiếu dòng thì một cú bấm "hữu ích" trên FE sẽ đặt lại số seed và đổi thứ tự sort `helpful`.
- `user_id`: 8 user seed mới `…0005–…0012`, không login được (như user seed 1–4). `order_id`, `order_item_id` là id giả (FK mềm; `order_item_id` unique).
- **View của 209** dựng bằng endpoint rebuild **một sản phẩm** của Nest (`POST /api/v1/admin/product-view/:id/rebuild`) qua cờ mới `--id <uuid>` của `scripts/rebuild-product-view.sh`: login admin một lần, logout cuối lượt, như `_rebuild-all` (S17).
- **Tác động lên dev:** listing có thêm 1 sản phẩm (ở sort `popular` nó đứng cuối vì NULL đứng đầu khi `DESC`); FE thấy review ở 205 và 209; hàng đợi kiểm duyệt admin có 2 review `FLAGGED`; Elasticsearch không biết 209 (rebuild không phát outbox) cho tới lát 1d.
- **Không seed flash sale** (1c.2): seed một campaign `ACTIVE` sẽ hiện trên FE và có thể bị cron của Nest đụng tới; viết tay dòng view `is_flash_sale = true` thì lần `_rebuild-all` sau ghi đè. Nhánh này khoá bằng integration test + EXPLAIN (§12.B); giới hạn ghi vào `cutover-log`.

**Tài khoản:** route reviews public nên trafficgen và golden của 1c.1 không login. Lượt login duy nhất của 1c.1 là admin khi rebuild view 209. 1c.2 dùng lại S18 (`user_049900` cho golden, `user_049901…049920` cho trafficgen).

### 12.2 Nền SQL động (1c.1, S30)

- **squirrel `v1.5.4`**, dependency mới duy nhất của lát (đã có trong spec gốc §7.6). Chỉ file `store_dynamic.go` được import (luật `L6-squirrel` đã có) và DÙNG squirrel (luật `L6-sql`, kể cả không import). `.Limit()`/`.Offset()` của squirrel in literal ⇒ **cấm**; `LIMIT`/`OFFSET` đi bằng `Suffix("LIMIT ? OFFSET ?", …)` để là bind. Lý do: pgx cache mô tả câu lệnh theo nguyên văn SQL (LRU 512 mục mỗi connection); literal làm listing sinh 16 096 câu khác nhau thay vì ≤ 256.
- **`pg.IdentQuote(parts ...string) string`** (`internal/platform/pg/ident.go`, bọc `pgx.Identifier.Sanitize`) là cách quote định danh duy nhất. `internal/platform/pg/selftest.go` đang dựng SQL bằng `fmt.Sprintf` ⇒ đổi sang câu hằng có bind; danh sách ngoại lệ của `test/arch` vẫn rỗng.
- **Luật `L6-sql`** (`test/arch`, `go/ast` + `go/types`, không thêm tool). "Sink DB" = hàm của `github.com/jackc/pgx…` và `database/sql` nhận SQL, cộng mọi method `Exec|Query|QueryRow(ctx, string, ...any)` (bắt cả `DBTX` của sqlc và interface bọc viết tay), method của interface/ràng buộc kiểu tự khai trùng tên và tham số một sink, field `pgx.QueuedQuery.SQL` (và `pgproto3.Parse.Query`, `pgproto3.Query.String`, mọi field chữ của `pgx.TxOptions`; kể cả literal `&T` tỉnh lược), tên bảng và cột của `CopyFrom` (phải là literal toàn hằng), và giá trị hàm/method sink (đỏ). Luật xét MỌI file không `_test.go` ngoài cây `test/` (không chỉ `internal/`, `cmd/`).
  - Ngoài `store_dynamic.go`: đối số SQL của sink phải là **hằng biên dịch**; mọi chỗ DÙNG squirrel — gọi hay lấy giá trị hàm/method (kể cả `ToSql`, kể cả qua interface/ràng buộc tự khai), literal/chuyển kiểu/`make` kiểu squirrel, ghi khoá/phần tử, dùng giá trị map squirrel — đều đỏ, dù file không import squirrel (kiểu tự suy qua `:=`); file khác chỉ truyền builder/`Sqlizer` đi như giá trị mờ.
  - Không kiểu nào được tự cài `squirrel.Sqlizer` (`ToSql`), `squirrel.PlaceholderFormat` (`ReplacePlaceholders`) hay `pgx.QueryRewriter` (`RewriteQuery`) — squirrel chèn nguyên văn chữ SQL của mọi `Sqlizer` kể cả ở vị trí bind, pgx thay cả câu hằng bằng chữ của `QueryRewriter`. squirrel chỉ được dùng TRỰC TIẾP (loại `cam`): struct — có tên hay ẩn danh, ở bất kỳ đâu — nhúng kiểu squirrel (kể cả qua alias, lồng), khởi tạo generic có đối số kiểu chứa kiểu squirrel, tham số kiểu có ràng buộc nhắc kiểu squirrel ⇒ đỏ ở mọi file. Nhờ đó mọi `Sqlizer` là giá trị kiểu của squirrel dựng ở `store_dynamic.go`, nơi mọi chữ SQL đi vào được kiểm. `github.com/lann/builder`, `github.com/lann/ps` (bên trong squirrel) không được import ở đâu.
  - Đường mà chữ SQL đi qua không kiểm được thì cấm hẳn (loại `cam`): `sq.ConcatExpr` (phần tử `[]interface{}` in nguyên văn); giao thức thô của pgconn (`PgConn.Frontend/Conn/Hijack`, hook transport `DialFunc/BuildFrontend/AfterNetConnect`); ghi field sink ngoài literal/gán/`&field` (chuyển kiểu, struct trùng cấu trúc, `Decode`, giá trị chứa kiểu sink lọt ra hàm ngoài module và ngoài pgx như `json.Unmarshal`, hay vào interface).
  - Trong `store_dynamic.go`: phần chữ SQL chỉ được ghép từ hằng, `pg.IdentQuote(…)`, phép `+` của chúng, biến cục bộ mà mọi phép gán (kể cả ghi phần tử, `copy`) đều là chữ SQL và không lộ ra bí danh, và hàm không export KHAI TRONG `store_dynamic.go` trả chữ SQL (không có kết quả đặt tên kèm `defer`/hàm lồng); đối số của sink là hằng hoặc kết quả `ToSql()` trong cùng hàm. Vị trí chữ của squirrel (mọi đối số trừ tham số bind `args`/`values`/`value`/`rest`/`dest` và `context`; phần tử `And`/`Or`) nhận chữ SQL, kiểu có tên của squirrel (kể cả không export) hay kiểu cơ bản khác `string` — `any`/interface/struct tự viết thì đỏ. Key của map `sq.Eq{…}`… cũng phải là chữ SQL, và giá trị map squirrel (hay con trỏ tới nó) dùng ở đâu cũng phải sạch (literal, `make`, `new`, `&literal`, chuyển kiểu từ literal, biến cục bộ sạch; không lọt ra hàm ngoài squirrel, map thường hay interface).
  - Ca phải đỏ gồm `selftest.go` thật **trước khi sửa**, `Sprintf` vào `Query`, ghép chuỗi vào `Exec`, qua interface bọc, `OrderBy(input + " DESC")`, `sq.Expr(fmt.Sprintf(…))`, key `sq.Eq` từ request, `LIMIT` ghép chuỗi, `batch.Queue(biến)`, mọi đột biến của review cuối 1c.1, mọi đường lọt của ba tác tử phá luật sau đó và của hai re-review sau đợt sửa (tái hiện trên squirrel/pgx thật ở `TestNapRepo_DotBienReviewerTrenDia`, `TestNapRepo_DotBienPhaLuatTrenDia`, `TestNapRepo_PhanLotReReviewTrenDia`). Ca phải xanh gồm code sqlc sinh, hằng ghép, `IdentQuote`, `Suffix` có bind, bind tuỳ ý, `fmt.Errorf` cho log, `_test.go` và `test/**`, `conn.LoadType`, go-redis `pipe.Exec`. Có chốt "không xanh rỗng": repo thật phải thấy ít nhất số sink đếm được lúc viết luật (con số chốt trong test, tăng khi thêm code), và mỗi `store_dynamic.go` thật phải cho thấy chữ vào squirrel, hằng chuỗi và tham chiếu squirrel.
- **Luật `so-huu-dong`:** quét mọi hằng chuỗi trong `store_dynamic.go` — biểu thức gập được lớn nhất (hằng, phép `+`, `pg.IdentQuote`/`pgx.Identifier` của toàn hằng, biến cục bộ và hàm không export trong file mà mọi nguồn là hằng), đoạn phần hằng của `pg.IdentQuote`/`pgx.Identifier`; bỏ hằng ở vị trí bind —, tìm `schema.bảng` có trong `db/schema.sql` — tách token theo `scan.l` của Postgres 16 ở mọi chỗ lệch có thể giấu chữ SQL (khoảng trắng `[ \t\n\r\f\v]`, comment `--` kết thúc ở `\n`/`\r`, `E'…'`/`U&'…'` là một token chuỗi và nối qua xuống dòng giữ chế độ, thẻ dollar theo byte). Module của file phải là **owner** hoặc có tên trong **`readers`** của bảng (`db/ownership.yaml`); đọc chéo phải có comment đầu file `// cross-read: …`. Từ 1c.2 (S32), câu ĐỌC cũng phải ghi `<schema>.<bảng>` — sau `FROM` (cả danh sách sau dấu phẩy), mọi dạng `JOIN`, `USING`, `TABLE`, kể cả hằng mà squirrel in ngay sau `FROM`/`JOIN` — trừ tên CTE mà một hằng của cùng `store_dynamic.go` khai. Hằng có từ khoá ghi (kể cả `DELETE`/`INSERT`/`MERGE` cuối hằng thiếu bảng đích) hoặc lời gọi đặt bảng đích `sq.Insert/Update/Delete/Replace`, `DeleteBuilder.From`, `InsertBuilder.Into`, `UpdateBuilder.Table`, `CopyFrom` của pgx ⇒ module phải là owner/writer (1c kỳ vọng 0); hằng đích mang đuôi hay câu thứ hai được quét như mọi hằng. DDL, `COPY`, quyền, khoá bảng, bảo trì, thủ tục, khối `DO` trong hằng, hay câu sau `;` không phải đọc/ghi dữ liệu ⇒ đỏ. Tên bảng không đọc được (`U&"…"`, hằng kết thúc bằng `<schema>.` hay tên schema, bắt đầu bằng `.<bảng>` hay chỉ là một tên bảng) ⇒ đỏ. Mỗi `store_dynamic.go` **có sink DB** phải nhận ra ≥ 1 bảng. `platform/pagination/store_dynamic.go` chỉ dựng mảnh keyset với tên bảng là tham số, không chạy SQL, nên được miễn; bảng được quét ở `store_dynamic.go` của bên gọi (thực nghiệm plan 1c.1).
- **Timeout (S30):** mọi truy vấn động chạy dưới context hạn **8 giây** do handler đặt; hết hạn ⇒ pgx gửi CancelRequest, Go trả 500 và log nguyên nhân qua `httpx.Fail`. Hằng `pg.TimeoutTruyVanDong` đi vào handler qua `module.go`, vì luật L5-handler cấm `handler*.go` import `internal/platform/pg`. Lý do: Postgres và PgBouncer dev không đặt timeout nào (`statement_timeout = 0`, `query_timeout = 0`), và khảo sát đã gặp một câu chạy quá 3 phút. Nest không có timeout ⇒ đăng ký **ID-015**.

### 12.3 `internal/platform/pagination` (1c.1, S29)

- **`cursor.go`** port `shared/utils/cursor.ts`:
  - Encode: base64url **không padding** của `JSON.stringify({id, createdAt})`, `createdAt` dạng `httpx.Time`, đúng thứ tự key.
  - Decode lỏng như `Buffer.from(s, 'base64url')` của Node: nhận cả hai bảng chữ cái, bỏ qua ký tự lạ, dừng ở `=` đầu tiên, bỏ ký tự lẻ cuối.
  - Hợp lệ khi JSON là object có `id` là chuỗi và `createdAt` là chuỗi **đúng Date Time String Format của ECMA-262** (dạng V8 thử trước tiên: `YYYY`, `YYYY-MM`, `YYYY-MM-DD`, kèm `THH:mm`, `:ss`, `.sss`, `Z` hoặc `±HH:mm`; năm mở rộng `±YYYYYY`). Còn lại ⇒ không có cursor ⇒ trang 1, status 200. Chuỗi rỗng ⇒ trang 1.
  - `createdAt` không đi vào SQL; chỉ `id` được dùng.
  - Dạng "legacy" mà V8 còn nhận ngoài định dạng trên (`"1"`, `"Jan 1 2026"`, `"Sat, 01 Jan 2026"`, `"abc 1"`…): Nest dùng cursor, Go về trang 1 ⇒ đăng ký **ID-014**. (`"2026"` là dạng `YYYY` hợp lệ của ECMA-262 nên hai bên khớp.) Go nhận đúng nhánh ES5 của V8, kể cả ba mở rộng của V8 (phần lẻ 1+ chữ số, `±hhmm`, `t`/`z` thường). Dạng giờ địa phương (có giờ, không múi) sát biên `TimeClip` (±8,64e15 ms, cách biên dưới 1 ngày) phụ thuộc offset LMT của tzdata nên Go về trang 1; ca này cũng thuộc ID-014. Cursor do server phát luôn là ISO nên không bị ảnh hưởng.
- **`KeysetPrisma(bang, thuTu, cursorID)`** (trong `store_dynamic.go` của package): dựng mệnh đề keyset đúng dạng Prisma trong **một câu lệnh có subselect** `(SELECT <cột> FROM <bảng> WHERE id = $n)` cho từng cột sort, cột cuối `id <=`, kèm `LIMIT n+1 OFFSET 1`. Subselect **không** mang điều kiện WHERE ngoài (port nguyên KS-R8: dòng cursor bị lọc vẫn làm mốc và `OFFSET 1` nuốt một dòng hợp lệ). Id cursor bind `$n::text::uuid` để Postgres tự từ chối (22P02 ⇒ 500 như Nest) và vẫn nhận các dạng Postgres nhận (`{uuid}`, 32 hex liền, chữ hoa); không `uuid.Parse`.
- Integration test so dãy id của Go với câu Prisma nguyên văn (chụp bằng PROBE-PRISMA) trên cùng DB, cho mọi sort × các loại cursor.

### 12.4 `internal/platform/jsquery` (1c.1)

**Parser** (`Parse(rawQuery) Query`, không bao giờ lỗi), port `querystring.parse` của Node mà Express 5 dùng ở chế độ `simple` (`main.ts` không đặt `query parser`):
- cắt tại `#` đầu tiên (Go `net/http` giữ `#…` trong `RawQuery`);
- tách theo `&`, chỉ đọc **1000 đoạn đầu, kể cả đoạn rỗng** (`maxKeys`); bỏ đoạn rỗng; cắt tại `=` đầu tiên (thiếu `=` ⇒ giá trị `''`); `;` và `?` là ký tự thường;
- mỗi thành phần: `+` ⇒ dấu cách; không có `%XX` hợp lệ nào ⇒ giữ nguyên; có ⇒ `decodeURIComponent`, thất bại thì chỉ đổi các `%XX` hợp lệ và giải UTF-8 với U+FFFD theo luật "maximal subpart" của WHATWG (`strings.ToValidUTF8` của Go cho số lượng khác);
- key trùng (so sau decode) ⇒ mảng theo thứ tự xuất hiện;
- thứ tự key theo `Object.keys` của JS: key là chỉ số mảng (`0`…`4294967294`, dạng chính tắc) đứng trước và tăng dần, còn lại theo thứ tự chèn (dùng lại luật `chiSoMang` của `jsjson`).
- Cấm dùng `url.ParseQuery`, `r.URL.Query()`, `r.FormValue`, `url.QueryUnescape` cho các route này (lệch ở `;`, `%` hỏng, thứ tự, `#`).

**Ép kiểu:** `ToNumber` theo `StringToNumber` của ECMAScript (khoảng trắng JS, rỗng ⇒ 0, `0x`/`0o`/`0b` không dấu, `Infinity`, không nhận `_`, `010` = 10, số nguyên lớn làm tròn đúng); `ToBoolean(s) = s != ""`. Mảng được ép từng phần tử và vẫn là mảng ⇒ mọi validator trượt.

**`Schema` tái hiện `msg[0]`** (ValidationPipe toàn cục `{whitelist, forbidNonWhitelisted, transform}`, không `stopAtFirstError`, envelope lấy phần tử đầu):
1. key không thuộc schema ⇒ `property <key> should not exist`, theo thứ tự `Object.keys`; **13 key bị bỏ im lặng** (⇒ 200): `__proto__`, `prototype`, `constructor` (chỉ khi giá trị khác rỗng; `constructor=` rỗng cũng bị class-transformer bỏ) và 10 tên hàm của `Object.prototype` (`toString`, `valueOf`, `hasOwnProperty`, `isPrototypeOf`, `propertyIsEnumerable`, `toLocaleString`, `__defineGetter__`, `__defineSetter__`, `__lookupGetter__`, `__lookupSetter__`);
2. rồi từng field theo thứ tự khai báo, **field lớp con trước field kế thừa**; vắng ⇒ bỏ qua (handler đặt mặc định); `@Transform('' → undefined)` ⇒ bỏ qua;
3. trong một field, **decorator viết dưới báo trước** (bỏ `@Type`, `@IsOptional`, `@Transform`); mảng trượt check đầu.

Check dựng sẵn: `IsInt`, `Min`, `Max`, `IsPositive`, `IsBoolean`, `IsString`, `IsEnum`, `IsUUIDAll` (validator.js 13.15.35: version `[1-8]` + variant `[89ab]`, hoặc nil, hoặc max, không phân biệt hoa thường). Helper riêng cho **path**: regex lỏng của `ParseUUIDPipe` (`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$/i`), message `Validation failed (uuid is expected)`. Schema của từng route đặt trong `dto.go` của module; `jsquery` không biết route.

**Kiểm chứng:** script sinh corpus chạy chính code của Nest (`scripts/probe/`, cần repo Nest đã build khi **sinh**, không cần khi chạy test) và một corpus rút gọn khoảng 2–3 nghìn vector JSONL trong `internal/platform/jsquery/testdata/`; unit test so `(status, msg[0], giá trị số theo bit)`. Prototype trong KS1c khớp 14 724/14 724 vector.

**Byte ≥ 0x80 thô trong query** (client không percent-encode): Node trả `400 Bad Request` thân rỗng ở tầng HTTP parser; proxy chép `RawQuery` nguyên văn nên Go xử lý bình thường. Không viết code; **mở rộng ID-010** sang query.

### 12.5 Golden, trafficgen và DoD (1c.1, S28)

- **Gộp fixture trùng** (việc hoãn M12 của 1b.2), làm **trước** khi thêm golden mới: fixture lưu theo hash nội dung (`test/golden/fixtures/<12 hex đầu sha256>.sql`); ánh xạ id golden → file fixture nằm ở chỉ mục `test/golden/fixtures/chi-muc.yaml` do `capture-golden.sh` ghi, nên không byte nào của `responses/*.json` đổi; replay dựng DB **một lần cho mỗi fixture** (DB đặt chế độ chỉ đọc) rồi chạy mọi golden dùng nó. Hiện 106 golden, 2,6 MB fixture, phần lớn trùng; mỗi golden tốn khoảng 0,9 giây dựng DB. Chốt ở `-short`: file được tham chiếu phải tồn tại, không file mồ côi, hash khớp nội dung.
- **Trường `cursorFrom: <id>`** trong `requests.yaml` (song song `etagFrom`): lúc chụp, `{cursor}` trong path được thay bằng `nextCursor` của mục chụp trước; path thật được ghi vào golden; test `-short` kiểm cursor trong path bằng `nextCursor` của golden nguồn. Chốt chống rò token không bắt nhầm cursor (cursor không có dấu chấm).
- **trafficgen đọc thân response** (response của Nest, do proxy trả) cho các kịch bản có `data.items`: đếm response có `items` khác rỗng và lượt nối trang. Biến thể **nối trang** dùng `nextCursor` thật mà cùng người dùng ảo vừa nhận cho cùng khoá (path, sort, filter). trafficgen exit 1 khi thiếu ngưỡng.
- **DoD của mỗi route danh sách** (reviews, listing): ≥200 match, 0 diff, 0 go_error, ≥150 match có status Nest 2xx (như §11.A) **và** ≥100 response có `data.items` khác rỗng **và** ≥30 lượt nối trang bằng `nextCursor` do server phát mà trang đó khác rỗng. Vì DoD đã đòi 0 diff, số trafficgen đếm chính là số cặp match có nội dung.

### 12.A Route reviews của 1c.1

**Module:** `internal/catalog/review` (mới; owner `product_reviews`, `review_votes`, `review_reports` theo `ownership.yaml`; đã có trong danh sách module đóng). Route không đọc `products` ⇒ không cross-read, không cạnh allowlist. `Mount`: `r.With(guards.Public()).Get("/products/{productId}/reviews", …)`.

**Luồng** (KS1c mảng reviews; khớp thứ tự Nest: guard trước pipe, pipe query và pipe path chạy song song, lỗi query thắng):
1. decode segment toàn cục (S20): `%FF` ⇒ 400 `Failed to decode param '%FF'`;
2. `guard.Public()`: rate limit mặc định 100/60 s theo IP, key là path không kèm query;
3. `jsquery` + schema ⇒ 400 `msg[0]`;
4. regex UUID lỏng của path ⇒ 400 `Validation failed (uuid is expected)` (UUID viết hoa ⇒ hợp lệ);
5. service. **Không kiểm product tồn tại:** product không có ⇒ 200 `{items: [], nextCursor: null}`.

**Query** (DTO `review/dto/review-filter.dto.ts`, thứ tự khai báo `rating, hasMedia, hasReply, sort, cursor, limit`):

| Field | Ép kiểu | Check theo thứ tự báo lỗi | Mặc định |
|---|---|---|---|
| `rating` | `Number` | `Max(5)` `rating must not be greater than 5` → `Min(1)` `rating must not be less than 1` → `IsInt` `rating must be an integer number` | — |
| `hasMedia` | `Boolean` | `IsBoolean` `hasMedia must be a boolean value` | — |
| `hasReply` | `Boolean` | `IsBoolean` `hasReply must be a boolean value` | — |
| `sort` | — | `IsEnum` `sort must be one of the following values: recent, helpful, highest, lowest` | `recent` |
| `cursor` | — | `IsString` `cursor must be a string` | — |
| `limit` | `Number` | `Max(50)` `limit must not be greater than 50` → `Min(1)` `limit must not be less than 1` → `IsInt` `limit must be an integer number` | 20 |

Filter chỉ áp khi giá trị truthy: `hasMedia=`/`hasReply=` (ra `false`) ⇒ không lọc; `hasMedia=false` ra `true` ⇒ lọc; `rating` hợp lệ luôn khác 0 nên có mặt là lọc.

**SQL** (`store_dynamic.go`, cùng dạng Prisma; SQL nguyên văn trong KS1c):
- SELECT 17 cột mapper dùng, `status::text`.
- WHERE `product_id = $::text::uuid AND status = CAST($ AS "catalog"."ReviewStatus") AND deleted_at IS NULL` (bind `PUBLISHED`), rồi theo thứ tự: `rating = $`; `hasMedia` ⇒ `(video_url IS NOT NULL OR NOT images::jsonb = $)` với bind `"[]"` (**quirk giữ nguyên:** jsonb `null` được tính là có media, trong khi item trả `images: []`); `hasReply` ⇒ `seller_reply IS NOT NULL`; rồi keyset (§12.3) khi có cursor.
- `sortAllowlist`: `recent` = `created_at DESC, id DESC`; `helpful` = `helpful_count DESC, created_at DESC, id DESC`; `highest` = `rating DESC, created_at DESC, id DESC`; `lowest` = `rating ASC, created_at DESC, id DESC`. Không `NULLS`. Mọi thứ tự kết thúc bằng `id` ⇒ toàn phần (S31).
- `LIMIT limit+1 OFFSET 0|1`.

**Response:** `{"success":true,"data":{"items":[…],"nextCursor":…},"msg":"Thao tác thành công"}`.
- Item: 17 key theo thứ tự `id, productId, orderItemId, userId, shopId, rating, comment, images, videoUrl, status, isVerified, sellerReply, sellerReplyAt, helpfulCount, editedAt, editCount, createdAt`. Số là JSON number; thời gian `httpx.Time`; `images` qua `jsjson.Normalize`, jsonb `null` ⇒ `[]`; `null` giữ key.
- `nextCursor` = cursor của **item cuối trang**, chỉ khi DB trả `limit+1` dòng; ngược lại `null`.
- Cursor có `id` bị Postgres từ chối (`""`, `"abc"`, có khoảng trắng) ⇒ 500 `Internal server error`; `id` chứa NUL ⇒ 500 (22021).

**Proxy:** rule `GET /api/v1/products/{productId}/reviews`, mode `shadow`, đặt cạnh rule images; không `unordered`, **không `volatile`** (S31: dev không có vote trong phiên; khai `helpfulCount` sẽ che lỗi đọc nhầm cột). `/Reviews` (hoa) rơi xuống `*` ⇒ Nest (ID-003).

**Golden** (public, không `auth`; một fixture dùng chung: review seed `5b1b…`; thực nghiệm plan ra 72 mục): 4 sort × 3 trang (`cursorFrom`); `limit` nhỏ để biên trang rơi giữa nhóm trùng; filter `rating`/`hasMedia`/`hasReply` (true, `false`, rỗng); 5 ca cursor (không tồn tại ⇒ `[]`; trỏ dòng `HIDDEN`/đã xoá/product khác ⇒ nuốt một dòng; rác ⇒ trang 1; id rác ⇒ 500; id rỗng ⇒ 500); product không tồn tại; path không phải UUID; lỗi query thắng lỗi path; mỗi ô của ma trận `msg[0]`; quirk parser (`;`, `%zz`, `+`, key rỗng, key chỉ số mảng, `toString`, `constructor=`, 1000 và 1001 đoạn, `#`); HEAD; `/` cuối; `%FF`.

**trafficgen:** kịch bản `products-reviews` (không login). File `-data` thêm nhóm `reviews`: product có review (209, 205), product thật không có review, id review seed dùng làm cursor biên. Biến thể: trang 1 của 4 sort; nối trang; filter; cursor biên tự dựng; product rỗng; `%FF`; vài ca 400; HEAD; `/` cuối. Trải request trên nhiều product và IP vì bucket là (IP, path).

**Trình tự và DoD:** seed + rebuild view 209 (§12.1) → golden chụp thật → phiên shadow đạt DoD §12.5.

### 12.B Route listing của 1c.2

**Nền kèm theo, làm TRƯỚC `store_dynamic.go` thứ ba (S32, sửa sau 1c.1 theo §12.0; ADR-004 §5 khoảng trống (e), (i), (f) và §8 mục 3):**
- **Map squirrel qua vật chứa:** biểu thức có kiểu CHỨA map squirrel (phần tử slice, mảng hay map; field struct; qua con trỏ) bị xét như chính map squirrel ở mọi chỗ lọt: đối số của hàm ngoài squirrel, chuyển sang interface, đối số kiểu, `&x`. Các ca mà tác tử phá luật đã tái hiện (`json.Unmarshal(b, &ds)` với `ds := []sq.Eq{m}`, `[1]sq.Eq{m}`, `struct{ E sq.Eq }{E: m}`, rồi dùng `m`) phải đỏ.
- **Câu ĐỌC phải có schema:** `so-huu-dong` đòi `<schema>.<bảng>` ở mọi tên bảng sau `FROM`/`JOIN`, như câu ghi. Tên không schema chỉ hợp lệ khi là tên CTE mà một hằng của cùng `store_dynamic.go` khai bằng `WITH <tên> AS` (CTE `o` của listing). `SET`/`RESET` ở đầu hằng và `RuntimeParams` của pgx vẫn là khoảng trống ghi trong ADR.
- **Lexer:** nối chuỗi qua xuống dòng chỉ nhận `[ \t\f]` trước dấu xuống dòng, như `quotecontinue` của `scan.l` (khoảng trống (f)).
- **Chốt "không xanh rỗng":** `soStoreDynamicToiThieu` từ 2 lên 3; `soSinkToiThieu` nâng bằng số sink thật sau khi có listing (chỉ tăng).
- CTE của listing dựng hoàn toàn từ hằng trong `catalog/productview/store_dynamic.go`, qua `L6-sql` và `so-huu-dong` mà không có ngoại lệ nào.

**Đặt code:** route trong `catalog/product` (`guard.Protected()`, subject rate limit là userId), SQL động ở `catalog/productview/store_dynamic.go` (`Reader.FindAllCursor`, S23), qua cạnh allowlist `catalog/product → catalog/productview` đã có. Item listing = 25 key của view ⇒ tách struct `ViewDTO` nhúng vào `Detail` (encoding/json trải field nhúng theo thứ tự khai báo); test DTO của detail phải vẫn xanh từng byte. Rule proxy `GET /api/v1/products` (3 segment; không đụng detail hay `skus/search`).

**Query** (`ListProductsDto extends CursorPaginationDto`), thứ tự báo lỗi `categoryId → shopId → isFlashSale → minPrice → maxPrice → sort → cursor → limit`:
- `categoryId`, `shopId`: `'' → undefined` (bỏ filter), `IsUUIDAll` với message `categoryId phải là UUID hợp lệ` / `shopId phải là UUID hợp lệ`;
- `isFlashSale`: `Boolean()` và **vẫn lọc khi `false`** (`isFlashSale=` ⇒ `false`; `isFlashSale=false` ⇒ `true`); mảng ⇒ `isFlashSale must be a boolean value`;
- `minPrice`, `maxPrice`: `Number()`, `IsPositive` (`minPrice must be a positive number`); `Infinity`/`1e400` ⇒ 200;
- `sort`: `recent | popular | price_asc | price_desc`, mặc định `recent`;
- `cursor`: `Cursor phải là chuỗi`; `limit`: `Max(100)` `Số records tối đa là 100` → `Min(1)` `Số records tối thiểu là 1` → `IsInt` `Số records phải là số nguyên`, mặc định 20.
- Guard chạy trước pipe ⇒ không token + query sai ⇒ 401.

**SQL:** 25 cột tường minh (không `search_vector`). WHERE theo thứ tự cố định `deleted = 0 AND status = 1`, rồi `category_id = $` (so bằng, không lấy cây con), `shop_id = $`, `is_flash_sale = true|false` (**literal**, tập đóng, để partial `idx_pv_flash` dùng được bất kể chế độ plan), `min_price >= $` (minPrice), `min_price <= $` (maxPrice **cũng so `min_price`**). Decimal bind **dạng text** là biểu diễn ngắn nhất của số JS (`strconv.FormatFloat(f, 'f', -1, 64)`; `+Inf` ⇒ `'Infinity'`, Postgres numeric nhận) — không qua shopspring.
- ORDER BY: `recent` = `created_at DESC, id DESC`; `popular` = `avg_rating DESC, review_count DESC, id DESC`; `price_asc` = `min_price ASC, id DESC`; `price_desc` = `min_price DESC, id DESC`. Không `NULLS`; thứ tự toàn phần (S31).
- Trang 1 mọi sort: `LIMIT limit+1`.
- `recent` có cursor: `KeysetPrisma` (§12.3).
- **`popular`/`price_*` có cursor (S27, sửa S14):** Prisma phát câu **không LIMIT** (điều kiện tập cha có xét NULL, SQL nguyên văn trong KS1c) rồi `findIndex(id === cursor.id)` và cắt trong bộ nhớ. Go phát **một câu**:
  ```sql
  WITH o AS MATERIALIZED (
    SELECT pv.id, row_number() OVER (ORDER BY <ORDER BY của Prisma>) AS rn
    FROM catalog.product_view pv WHERE (<WHERE của Prisma, kể cả khối cursor>))
  SELECT <25 cột> FROM o JOIN catalog.product_view pv ON pv.id = o.id
  WHERE o.rn >  (SELECT rn FROM o WHERE o.id::text = $cursor)
    AND o.rn <= (SELECT rn FROM o WHERE o.id::text = $cursor) + $take
  ORDER BY o.rn
  ```
  - Tương đương: ORDER BY kết thúc bằng `id` nên `rn` là vị trí trong danh sách Prisma dựng; `o.id::text = $cursor` là so chuỗi chữ thường như `===` (cursor viết HOA hay `{uuid}` ⇒ không khớp ⇒ `[]`, đúng Prisma); một statement ⇒ một snapshot như câu của Prisma. KS1c đo 67–72 ms, 0,1 MB cấp phát (port nguyên: 221 MB cấp phát, 47 MB heap sống, ~0,3 s mỗi request); 168 ca so với câu thay thế 0 khác biệt, khớp 21 id của Prisma thật.
  - **Bắt buộc kèm:** integration test so dãy id của Go với câu Prisma **nguyên văn** trên cùng DB (mọi sort × cursor thường, NULL, cuối, không tồn tại, bị lọc, viết HOA, `{uuid}`; nhiều `take`); test EXPLAIN khoá dạng `MATERIALIZED` + subquery vô hướng (biến thể không `MATERIALIZED` từng chạy quá 3 phút); timeout §12.2.
- Response `{"items":[…],"nextCursor":…,"hasMore":…}` (`hasMore = nextCursor !== null`), msg `Lấy danh sách sản phẩm thành công`. Cursor lấy từ item cuối ở mọi sort.

**Differ:** không `unordered`; `volatile` đúng 3 đường `data.items[*].viewedAt`, `data.items[*].updatedAt`, `data.items[*].totalStock` (S31). `minPrice`, `avgRating`, `reviewCount` là khoá sort: đổi giữa hai lượt đọc làm đổi thứ tự và vẫn ra diff cứng, nên không khai (xem tay như `skus`).

**Golden** (`auth: golden`): fixture `catalog.product_view WHERE shop_id = '5b1b…0104'` (dòng hiện, dòng bị lọc 201/202/208, giá NULL, rating 4.50 của 205 và 3.68 của 209 — nhánh popular có giá trị khác NULL); 4 sort × trang 1, 2, cuối (`cursorFrom`); 8 ca biên cursor; ma trận `msg[0]`; 401; HEAD; `/` cuối; `isFlashSale=` / `false`; `maxPrice` so `min_price`. Nhánh flash sale có dữ liệu: integration test trên DB test (dòng flash tự chèn) + EXPLAIN chính câu `ToSql()` của Go qua `pg.New` có `idx_pv_flash`.

**Đo tải trước khi shadow** (spec gốc §7.1 điều kiện 2), ba bước: nền (chỉ Nest) → shadow → bậc thang 2/5/10 rps chỉ request nặng, mỗi bậc 60 giây; đo `SHOW POOLS` của PgBouncer, `pg_stat_database.temp_bytes`, p95 Nest, RSS Go. **Ngưỡng bật `sample`:** `cl_waiting > 0` hoặc `maxwait ≥ 1 s`; đỉnh `sv_active ≥ 10/20`; p95 Nest ≥ 1,2× nền; RSS Go ≥ 512 MB; Postgres > 2 core hoặc file tạm > 200 MB/s kéo dài. Nhờ S27, lượt mirror phía Go chỉ tốn khoảng 70 ms Postgres và không có file tạm.

**Trường `sample` (thiết kế, chỉ cài khi chạm ngưỡng):** `sample: <0..1>` của rule, parse strict, `0 < s ≤ 1`; proxy quyết định trước khi đọc body và trước khi gỡ `If-None-Match` (request không được chọn đi như mode nest); nguồn ngẫu nhiên tiêm được để test; differ ghi dòng `skip_sample`; report thêm outcome/cột; ngưỡng `-min` tính trên số đã mirror.

**trafficgen:** kịch bản listing login 18–20 tài khoản (S18), khoảng 48 biến thể chọn theo cặp (không nhân đủ mọi tổ hợp), có nối cursor thật; biến thể nặng (popular/price có cursor) ≤ khoảng 8 %, `-rps` ≤ 5.

**DoD:** như §12.5, cộng số đo tải ghi vào `cutover-log`.

### 12.6 Hoãn và việc mang theo

- Từ ledger 1b.2: helper `msgOf` cấp package (T1a) và sentinel error của `jsjson` (T2b) làm ở 1c.1 (reviews là consumer thứ hai của `jsjson`, và 1c.1 thêm ma trận `msg[0]`); tách `service.Detail` (T7b) làm cùng `ViewDTO` ở 1c.2; `loiLogout` và đếm lỗi transport của trafficgen (T5b, T5c) làm ở 1c.2; capture tự kiểm HOT-update (M13) vẫn hoãn.
- `volatile` thêm field "cùng lần ghi" của detail (T8b): giữ nguyên danh sách §11.B.

## 13. Lát 1d: search

Mục này bổ sung ngày 2026-09-29, sau khảo sát KS1d (`docs/superpowers/research/2026-09-29-sp1d-khao-sat.md`; khẳng định bị bác thì bản sửa trong bảng phản biện là đúng) và 8 quyết định của chủ dự án cùng ngày (`.superpowers/sdd/ks1d/quyet-dinh-chu-du-an.md`, gọi tắt QĐ1–QĐ8). Quyết định S33–S53. Nó thay nội dung "phạm vi và quyết định" trước đó của §13; điều cũ không đổi được giữ nguyên trong các mục dưới.

**Quy ước trích dẫn.**
- `KS1d <mảng> <mục>`, mảng: **Sg** (suggest), **Pp** (popular), **Sr** (search), **Nn** (nền hạ tầng: breaker, TokenBucket, client ES, P6, CI), **Hd** (hợp đồng chung, shadow, golden, trafficgen). Mã khẳng định như `Sg C5`, `Nn TB-2`; "sửa" = bản sửa phản biện.
- Đường dẫn Nest tính từ `backend/src/modules/search/`, trừ khi ghi `throttler/…`, `resilience/…` (tính từ `backend/src/`).

### 13.0 Chia lát và thứ tự cắt (S39)

| Lát | Route, theo thứ tự cắt | Nền mới đi kèm | Plan / PR |
|---|---|---|---|
| **1d.1** | `GET /search/suggest` → `GET /search/popular` | TokenBucket (Lua theo SHA), client ES cấu hình như Nest, helper cache + lock, lớp ký tự và hạ chữ theo JS, `jsquery` (field bắt buộc, `MinLength`/`MaxLength`/`Matches`), **P6**, proxy không mirror khi Nest 429, golden VCR + app Nest offline, trafficgen có TokenBucket, module `search` + sqlc `searchdb`, `docs/nest-bugs.md` | một plan, một PR (ước 11–13 task, KS1d Hd §7) |
| **1d.2** | `GET /search` | breaker `platform/breaker`, body ES + map + facets + cursor, FTS `store_dynamic.go`, `search_log`, cache v2 của `/search` | một plan, một PR, sau khi 1d.1 merge (ước 10–11 task) |

- **P6 nằm ở 1d.1**, không ở 1d.2 như QĐ7 liệt kê. Lý do: AccessLog của Go đã ghi `url` gồm `q` từ lát 1a, nên P6 phải xong **trước khi mount route search đầu tiên** (KS1d Nn §4.3, rủi ro P6). Xem quyết định 1 của controller ở cuối mục.
- Thứ tự cắt suggest → popular → search (QĐ1). Mỗi route cắt bằng **một PR một dòng** `routes.yaml` kèm dòng mới trong `docs/cutover-log.md` (§10.4).
- Nhờ key popular v1 dùng chung (S33), rollback **bất kỳ** route nào cũng không làm hai backend lệch nguồn danh sách popular (KS1d Pp §8). Rollback nhiều route thì theo thứ tự ngược.
- Lát 1d.2 bắt đầu khi PR 1d.1 đã merge, không chờ cắt. Trước khi viết plan 1d.2, nếu 1d.1 dạy thêm điều gì thì sửa §13.B và xin duyệt lại phần sửa.

**Điều kiện vào 1d.1:**
1. PR 1c.2 đã merge (#16). Listing còn ở `shadow` không chặn 1d.
2. ES dev bật (chủ dự án bật `fs-elasticsearch`) và **đã reindex 2026-09-29** qua Nest (`POST /api/v1/admin/search/reindex {"fullBackfill": true}`, admin seed login một lần rồi logout): alias `products` → `products_v1_202609290942`, 50 007 doc, 0 lỗi. **Không** rebuild `product_view`, để giữ ba dòng viết tay S25 (KS1d, phần chuẩn bị).
3. `dist` của Nest khớp `src` (build 2026-09-29 01:37), vì mọi probe offline nạp `dist`.
4. Mọi probe, lượt chụp golden và phiên shadow chỉ **đọc** ES (`_search`, `_count`, `_stats`, `_mapping`, `_settings`). Không reindex, không đổi alias, không sửa sản phẩm qua Nest trong phiên.

### 13.1 Dữ liệu dev (S35)

**Elasticsearch** (KS1d phần chuẩn bị; Sr §3, §4; Hd §3.1, C4, C5):
- ES 8.19.15 có plugin `analysis-icu`. Index 1 shard, **0 replica**, `_count` 50 007 (docs.count 360 964 kể cả doc nested). Mapping `dynamic: strict`; `minPrice`/`maxPrice` là **long**, `avgRating` float, `reviewCount`/`soldCount` integer.
- Seed: 7 doc thuộc shop `5b1b0000-0000-7000-8000-000000000104` (`…0203`–`…0207`, `…0209`, cộng `…0202` INACTIVE bị filter loại). `…0201`, `…0208` (view `deleted≠0`) không có trong index.
- `function_score` bằng 0 với mọi doc có `soldCount = 0` và `avgRating = 0`: index ghi `avgRating: 0` cho view NULL (`domain/search-document.ts:110`), nên `missing: 3.5` không bao giờ áp. Hệ quả: sort `relevance` trên dev **là `productId ASC`**, trừ `…0205` (38.461403) và `…0209` (NB-007).
- Tất định: cùng body gửi 5 lần cho cùng response (bỏ `took`); `index_total 50007`, `merges 0`, `segments 7` ở đầu và cuối khảo sát. Top-5 của suggest có tie lớn (`handcrafted`: 1 866 hit cùng `_score` 31.887; `bronze`: 6 doc cùng 16.169), nên phụ thuộc thứ tự doc của Lucene.
- Thời gian: ES 10–35 ms; `/search` miss trung vị 15,7 ms, p90 28,8 ms; hit 4,2 ms (Sr §9).

**`search.search_log`** (Pp §3.3, P3; Hd C1 sửa):
- 0 dòng, `n_tup_ins = 0`. Chỉ có partition `2026_05` và `2026_06`, **không có DEFAULT**. Khoá partition `created_at timestamp(6)`. Postgres dev: `TimeZone = UTC`, `log_min_error_statement = error`.
- Mọi INSERT của Nest lỗi `no partition of relation "search_log" found for row` và bị nuốt (`services/search-log.service.ts:48-50`). Mỗi lần để lại một cặp ERROR + STATEMENT trong log Postgres.
- Hệ quả tới hết 2026-09-30 UTC: `/search/popular` luôn trả `{"items":[]}`, `suggestions` luôn `[]`. Key `search:popular:v1:top20` là `"[]"` (Nest SET lại ở mỗi GET `/popular` 200) hoặc vắng.

**Mốc cron partition** (Pp P4 sửa; `services/search-log-partition.service.ts:25-52`):
- Cron `0 1 1 * *` Asia/Ho_Chi_Minh. Lần chạy danh nghĩa **2026-09-30T18:00Z**: CREATE `search_log_2026_10` [2026-10-01, 2026-11-01), DROP `2026_05` và `2026_06`.
- Timer chạy trên đồng hồ monotonic của libuv, **không đếm thời gian máy suspend**. Lượt chạy trễ đúng bằng tổng thời gian suspend kể từ lần (re)start Nest gần nhất: ước khoảng 2026-09-30T18:23:53Z nếu không suspend thêm.
  - Trễ qua **2026-10-01T00:00Z** thì cron tạo `2026_11`, tháng 10 vẫn thiếu, INSERT lỗi suốt tháng 10.
  - Nest restart thì timer đặt lại đúng giờ. Máy tắt thì cron không chạy.
  - Cron này chưa từng chạy trên dev (log từ 2026-05-16).
- Nếu có `2026_10`: từ 2026-10-01T00:00Z, INSERT của `/search` thành công (`created_at` do app sinh, UTC). Popular có item ngay, vì cache `"[]"` bị coi là miss. `suggestions` có item sau khi v1 được làm mới và cache suggest 300 s hết hạn. Dữ liệu này do traffic của mọi agent và FE sinh ra, không kiểm soát được.
- Plan 1d.1 kiểm `pg_inherits` của `search.search_log` lúc bắt đầu. Mỗi lượt chụp golden và mỗi phiên kiểm lại.

**Hệ quả của QĐ3:**
- Agent không tạo partition, không seed `search_log`, không SET tay key Redis nào. Lát 1d **không ghi DB dev**: không seed, reindex đã làm.
- Nhánh có dữ liệu của popular và `suggestions` được chứng minh bằng integration test (câu Go so với câu Nest nguyên văn trên DB test tự tạo partition) và golden từ app Nest offline (§13.A, §13.A2).
- Popular **miễn** ngưỡng "≥100 response có items" và "≥30 lượt nối trang" của S28. Suggest đo ngưỡng trên `data.products` (§13.A).
- Golden sống của popular và suggest chỉ tái lập được khi biết trạng thái v1 lúc chụp; cách chụp ở §13.2 (trường `redis`) và §13.A2.

**Dữ liệu cho trafficgen.** `scripts/trafficgen-data.sh` (psql chỉ đọc) thêm nhóm `search` vào file `-data`: tiền tố 2–5 ký tự và từ đầu của tên sản phẩm thật (từ vựng faker `Handcrafted/Elegant/Ergonomic/Soft/Bronze…`), category tổ tiên của seed (`…0403`), shop seed `…0104`, và các `q` seed (`seed`, `sản phẩm`, `1b`). Route search công khai nên **không login**.

### 13.2 Nền 1d.1

**TokenBucket** (`internal/platform/ratelimit/tokenbucket.go`, S44):
- **Lua:** `//go:embed token_bucket.lua`, chép từng byte `throttler/token-bucket.lua`. Test khoá sha1 `aaf85aa75566f0f94d53665f884e56bb96504181`, trùng SHA mà Nest đã `SCRIPT LOAD` (`SCRIPT EXISTS` = 1 trên Redis dev; Nn TB-4). Gọi `EVALSHA`; gặp `NOSCRIPT` thì nạp lại rồi gọi lại. `goredis.Script.Run` cho kết quả tương đương (`throttler/token-bucket-redis.store.ts:42-55`).
- **Key:** `redis.Keys.TokenBucket(name, subject)` = `tb:<name>:<subject>`. Subject là `authn.UserFrom` nếu có, không thì `httpx.ClientIP(r)`. Route public không qua authn nên luôn là IP, kể cả khi có `Bearer rác` (`throttler/token-bucket.guard.ts:38-39`; Nn TB-2 sửa). Key **không chứa path**: HEAD, `/` cuối và biến thể hoa thường dùng chung một bucket.
- **ARGV:** `capacity`, `rate` in như `String(number)` của JS (`"60"`, `"1"`, `"0.5"`, `"5"`); `cost` = `"1"`; `now` là mili giây lấy từ `platform/clock` (`store.ts:38`).
- **Tham số** (route public nên dùng tier `anon`, `throttler/throttler.config.ts:25-38`):

  | Tên | capacity | rate (token/s) | PEXPIRE |
  |---|---|---|---|
  | `search` | 60 | 1 | 120 000 ms |
  | `suggest` | 300 | 5 | 120 000 ms |
  | `popular` | 30 | 0,5 | 120 000 ms |

- **Header**, gắn **trước** khi gọi handler (`token-bucket.guard.ts:85-93`). Có trên 200, 400 validation, 429 TokenBucket và 500 của handler. Không có trên 400 decode, 404 và 429 của RateLimit.
  - `X-RateLimit-Limit` = capacity.
  - `X-RateLimit-Remaining` = `max(0, remaining)`.
  - `X-RateLimit-Reset` = `ceil((now₂ + resetMs)/1000)`, với `now₂` đọc clock **lần hai**, sau Lua.
  - `Retry-After` = `ceil(resetMs/1000)`, **chỉ khi** `resetMs > 0` và `remaining = 0`.
  - Ghi thẳng vào map header để giữ đúng chữ `X-RateLimit-*` (Go canonical hoá thành `X-Ratelimit-*`; HTTP không phân biệt, nhưng giữ đúng chữ thì rẻ).
- **Từ chối:** 429 `Rate limit exceeded for '<name>'. Retry after <ceil(resetMs/1000)>s.` (`throttler/throttler.exceptions.ts:11`), kèm log warn `throttler_deny {name, key, remaining: 0, reset_ms}`. search và suggest luôn `1s.`; popular `1s.` hoặc `2s.` (Nn §2.5).
- **Redis lỗi (S52):** chỉ khi `THROTTLER_FAIL_OPEN` bật (mặc định) **và** chuỗi lỗi chứa **đúng chữ** `ECONNREFUSED`, `Connection is closed` hoặc `READONLY` thì log warn `throttler_fail_open` rồi cho qua, không gắn header. Mọi lỗi khác ra 500 (`store.ts:58-63`).
  - Go so chuỗi con như Nest, **không** map ngữ nghĩa. go-redis báo `connect: connection refused` (chữ thường) nên ra 500, khớp Nest: ioredis có offline queue, Redis sập thì ném `MaxRetriesPerRequestError`, ra 500 (Nn §2.6, TB-5).
  - Sg §8.3 và Hd §8 đề xuất map ngữ nghĩa. Bác, vì như vậy Go trả 200 đúng lúc Nest trả 500. Độ trễ khác (Nest vài chục giây, Go khoảng 1 giây) ⇒ mở rộng ID-008.
- **Mirror:** `mirror.Is` thì gọi thẳng `next`: không chạm Redis, không gắn header (S3).
- **Guard:** `guard.Set` thêm field `TB *ratelimit.TokenBucket` và method `PublicTB(name)` = `DecodePathParams → RateLimit → TokenBucket → handler`, đúng ADR-001 (Nn TB-3). Validation chạy trong handler, nên 400 vẫn tiêu token và có header.
- **Env** cùng tên và cùng mặc định với Nest, parse như `num()`/`bool()` (`throttler.config.ts:15-20`): `THROTTLER_FAIL_OPEN` (Joi của Nest là `Joi.boolean()`: `1` làm Nest không boot — `env.validation.ts:94`; `bool()` chỉ bật với đúng chữ `true` — plan 1d.1 Task 4), `THROTTLER_SEARCH_ANON_RATE/CAP`, `THROTTLER_SEARCH_AUTH_RATE/CAP` (chưa dùng), `THROTTLER_SUGGEST_RATE/CAP`, `THROTTLER_POPULAR_RATE/CAP`.
- **Không có XFF:** Nest ghi `tb:<name>:::ffff:127.0.0.1` (hoặc `::1` khi peer IPv6), Go ghi `127.0.0.1` ⇒ mở rộng ID-005.
- **Test:** sha của Lua; bảng ARGV; header ở 200, 400, 429 và 500 của handler; thông điệp `1s.`/`2s.`; mirror không chạm Redis; fail-open với 3 chuỗi, 500 với `connection refused`; integration trên Redis thật (điền sẵn hash `tokens=0`). `ipRieng` (`cmd/api/ratelimit_integration_test.go:56-71`) dọn thêm `tb:*` (Nn §5.4).

**Client ES** (`internal/platform/es`, S44):
- Dùng go-elasticsearch **v8.19.7 đã có** trong `go.mod`, không thêm dependency. Một client duy nhất cho health, suggest và search, như provider của Nest (`infrastructure/elasticsearch-client.provider.ts:12-26`). Hiện `es.New` chỉ đặt `Addresses`, nên đang mặc định 3 lượt thử và không có timeout.
- Cấu hình (Nn §3.2; Sg §3; Sr C1 sửa):
  - `MaxRetries` = `ELASTICSEARCH_MAX_RETRIES` (mặc định 2, tối thiểu 0). **0 phải map sang `DisableRetry: true`**, vì go-elasticsearch hiểu 0 là mặc định 3 (`elastictransport.go:257-263`).
  - `RetryOnStatus: [502, 503, 504]`; `RetryOnError` **không** retry khi **ctx của request** đã huỷ hay hết hạn (mặc định `nil` retry mọi lỗi). Xét `ctx.Err()` của request, **không** xét lỗi bằng `errors.Is`: lỗi `ResponseHeaderTimeout` của net/http khớp `context.DeadlineExceeded` (`net/http/transport.go:2720`, Go 1.25.0), xét lỗi thì timeout mỗi lượt mất retry (plan 1d.1 Task 5); `RetryBackoff: nil` (Nest không chờ giữa các lượt).
  - Mỗi lượt có timeout `ELASTICSEARCH_REQUEST_TIMEOUT_MS` (mặc định 3000, tối thiểu 500), đặt bằng `http.Transport.ResponseHeaderTimeout` trên bản clone của `DefaultTransport`. Nest hiệu dụng khoảng 4 s ⇒ ID-018.
  - `CompressRequestBody: true` (Nest `compression: true`), không sniff.
- API: `(*es.Client).Search(ctx, index string, body []byte) ([]byte, error)`. `res.IsError()` thì trả `*es.ResponseError{Status, Body}`; lỗi transport và lỗi product check giữ nguyên.
- Alias hằng `products` (`constants/search-events.ts:1`), đặt ở `internal/search`.
- **Test bảng lượt thử** bằng `httptest` (mẫu `goes/main.go` của KS1d Sg): 400, 404, 429, 500 → 1 lượt; 502, 503, 504 → 3 lượt; đứt kết nối hay từ chối kết nối → 3 lượt; thiếu `X-Elastic-Product` → lỗi; chậm 3,5 s → 3 lượt, khoảng 9 s; ctx huỷ → không retry; `MaxRetries=0` → 1 lượt.
- `cmd/shadowproxy` vẫn cấm `platform/es` (ADR-004 luật 9).

**Cache và lock** (`internal/search/cache.go`; port `services/search-cache.service.ts:60-109`):
- `layHoacTinh(ctx, key, ttl, tinh)`, trong đó `tinh` trả `(giá trị, khongCache bool, err)`:
  1. `GET key`. Chuỗi khác rỗng mà parse được thì trả luôn. Parse lỗi (hoặc sai shape) thì log warn `Corrupt cache value at <key>, treating as miss` và coi như miss.
  2. `SET lock:<key> <uuid ngẫu nhiên> EX 5 NX`.
  3. Không lấy được lock: lặp 3 lần {chờ 250 ms, `GET key`, có thì trả}, rồi tự tính **không** lock.
  4. Tính. `khongCache` (kết quả degraded) thì trả mà không SET. Ngược lại `SET key <JSON> EX ttl`.
  5. Chỉ khi đã lấy lock: nhả bằng Lua compare-and-delete đúng văn bản của Nest (`search-cache.service.ts:30-36`). Nhả lỗi thì log warn rồi nuốt.
- Lỗi Redis ở `GET`, `SET` lock, poll hay `SET` giá trị thì ném tiếp ⇒ 500, như Nest.
- **Không bao giờ ghi `null`:** giá trị luôn là object hoặc mảng khác `nil`. Có test.
- Thời gian chờ đi qua một sleeper tiêm được (test không ngủ thật). Không gọi `time.Now()` (luật 7).
- Mọi key dựng ở `platform/redis.Keys`: `SearchPopularV1()`, `SearchV2SuggestResult(lc)`, `SearchV2SuggestQueries(lc)`, `SearchV2Result(h)` (1d.2), `Lock(key)`.
- **Khi mirror** (S4): service không gọi helper này; tính thẳng.

**Chuỗi theo JS** (S37; KS1d Sg §7, C4, C5 sửa; Sr §0.6–0.7):
- `scripts/probe/p-js-unicode.mjs` chạy bằng Node **v24.15.0** (ICU 78.2, Unicode 17.0). Nó quét mọi code point (trừ surrogate) với `/^\s$/u` và `/^[\p{L}\p{N}]$/u`, rồi sinh:
  - `internal/platform/jsquery/unicode_v8.go`: hai `*unicode.RangeTable`, header ghi phiên bản Node/ICU/Unicode và dòng "Code sinh — KHÔNG sửa tay";
  - corpus `internal/platform/jsquery/testdata/unicode-v8.jsonl`: biên của từng dải, các chuỗi đặc biệt, và kết quả `toLowerCase`, `trim`, `split(/\s+/)` của V8.
- `\s` của JS gồm 25 code point: `\t \n \v \f \r`, U+0020, U+00A0, U+1680, U+2000–U+200A, U+2028, U+2029, U+202F, U+205F, U+3000, U+FEFF. `\s` của Go regexp thiếu 20 trong số đó.
- `\p{L}\p{N}` của V8 nhận thêm 9 661 code point (51 dải) mà Go 1.25 (Unicode 15.0) từ chối, ví dụ Garay U+10D40–U+10D65. Không có code point nào Go nhận mà V8 từ chối.
- Hàm trong `internal/platform/jsquery/chuoijs.go` (không đặt `chuoi_js.go`: hậu tố `_js.go` là ràng buộc build `GOOS=js`):
  - `KhoangTrangJS(r)`, `ChuHoacSoJS(r)`;
  - `QueryAnToan(s)` = `/^[\p{L}\p{N}\s\-_.,]+$/u`, không rỗng;
  - `TrimJS(s)`, `TachTuJS(s)` = `s.trim().split(/\s+/).filter(Boolean)`;
  - `DoDaiIsLength(s)` = độ dài UTF-16 − số cặp surrogate − số lần khớp `/[^️︎][️︎]/g` (validator 13.15.35 `isLength.js:23-25`; đo được: 26 × `𝐀` qua `MaxLength(50)`, `'a'` + 70 × U+FE0F trượt `MaxLength(64)`);
  - `ToLowerJS(s)`: hạ chữ bằng **bảng sinh từ V8** cùng script: map hạ chữ từng code point (kể cả ánh xạ nhiều code point như `İ` → `i̇`), hai tập `Cased` và `Case_Ignorable`, và luật Final_Sigma như ICU/V8 (Σ → ς khi đứng cuối từ, bỏ qua ký tự Case_Ignorable khi tìm chữ đứng trước). Không dùng `cases.Lower` hay `strings.ToLower`. Corpus Node khoá mọi code point và các chuỗi ngữ cảnh sigma.
- **Cấm** `strings.ToLower`, `\s`/`\p{L}` của `regexp` cho `q`. `strings.ToLower` lệch ở `İ` và không có sigma cuối.
- Nhờ bảng sinh từ V8, `ToLowerJS` khớp V8 ở **mọi** code point, kể cả 55 chữ Unicode 16/17 và 463 ca sigma sau ký tự vừa `Cased` vừa `Case_Ignorable` (`ʰΣ` → `ʰσ`) mà `cases.Lower` lệch (KS1d Sg C5 sửa). Test khoá `ΣΑΣ`→`σας`, `ΑΣ`→`ας`, `İstanbul`→`i̇stanbul`, `ǅa`→`ǆa`, `ʰΣ`→`ʰσ`. Không cần mã sai khác cho hạ chữ.

**`jsquery`:**
- `Field.BatBuoc`: field vắng vẫn chạy check trên `undefined`, nên lỗi là check đầu tiên (Sr §2: `q` không có `@IsOptional`).
- Check mới: `MinLength(n, msg)` và `MaxLength(n, msg)` đếm bằng `DoDaiIsLength`; `Matches(pred, msg)`. Cả ba chỉ nhận chuỗi; mảng và giá trị không phải chuỗi đều trượt.
- Corpus `msg[0]` của hai DTO search sinh bằng chính ValidationPipe của Nest (mở rộng `scripts/probe/p-jsquery.mjs`; KS1d Sr `vmatrix.tsv` có 70 ca), chạy trong `-short`.

**P6** (S43; KS1d Nn §4, P6-1):
- `maskAttr`: `KindAny` không phải `map[string]any`, `[]any` hay `error` thì chuẩn hoá bằng **JSON round-trip** (`json.Marshal` rồi `Unmarshal` vào `any`) rồi mới `MaskDeep`. Marshal lỗi thì thay bằng `"[không serialize được <kiểu>]"`.
- `MaskDeep` ngang `maskPiiDeep` của Nest:
  - khoá PII với giá trị số hay bool: format theo JS rồi che (`phone: 912345678` → `91****5678`);
  - khoá PII với map hay slice: thay cả khối bằng `********` (`address`);
  - attr cấp ngoài `KindInt64`/`KindFloat64`/`KindBool` dưới khoá PII cũng che.
- Ca đỏ và ca xanh: đúng các dòng của bảng Nn §4.1 (struct, `*struct`, `map[string]string`, map lồng map có kiểu, số dưới `phone`, `[]string` dưới `token`, Stringer dưới `password`, khối `address`); `slog.String("q", …)` và `query` giữ nguyên.
- **`q` ghi thô** trong mọi log, như Nest (`LoggingInterceptor` ghi `url`; log `search.*` có `query`). Log `query` luôn bằng `slog.String`.
- Làm xong **trước** task mount route suggest.

**Proxy: không mirror khi Nest trả 429** (S42; KS1d Nn §1.6, Q5):
- Trong `serveShadow`, sau `copyTo(w, nestRec)` và sau nhánh `skip_nest_error`: `nestRec.Code == 429` thì **không** clone bản mirror. Differ ghi `skip_429` với `goStatus: 0`, `diffs: []`, và report vẫn đếm ở cột `skip_429`.
- Áp cho mọi rule. Lý do: Go (bỏ TokenBucket và RateLimit khi mirror) khỏi phải chạy ES, FTS hay breaker cho request mà Nest đã từ chối. Luồng vào breaker của Go vì vậy gần Nest hơn.
- Test: Go upstream nhận 0 request; dòng kết quả đúng như trên; luật 2 của §6.2 vẫn phân loại cặp 429 phía Go như cũ.

**Golden VCR và app Nest offline** (S34, S40; KS1d Hd §4, Nn §5):
- **Trường mới** trong `test/golden/requests.yaml` (đọc strict, sai tên thì đỏ):
  - `es: vcr | chet`:
    - `vcr` thì replay dùng ES giả phát lại cặp đã ghi;
    - `chet` thì client ES trỏ vào cổng đóng cố định (nhánh ES sập).
  - `redis: {<key>: <giá trị>}`: SET trước khi replay, DEL sau. Chỉ nhận key `search:popular:v1:top20` (trạng thái v1 lúc chụp).
  - `probe: search-offline`: response chụp từ app Nest offline, không từ Nest sống. File golden ghi `"nguon": "probe:p-search-offline"`.
- **Chụp mục `es: vcr`** (`scripts/capture-golden.sh`, cùng lượt):
  1. `scripts/probe/p-search-es-body.mjs` chạy ValidationPipe thật và `SearchService`/`SearchSuggestService` của `dist` với ES client giả, để lấy **body ES nguyên văn Nest sẽ gửi** cho `path` (đã chạy được: 48/48 khớp HTTP thật, KS1d Sr).
  2. POST body đó lên `products/_search` của ES dev (chỉ đọc), ghi response (bỏ `took`).
  3. Với mục chụp từ Nest sống: kiểm `EXISTS` key cache của Nest (`search:suggest:result:<lc>`, `search:suggest:queries:<lc>`, `search:result:<h>`, do probe tính bằng `hashKey` của `dist`). Còn key thì chờ hết TTL, để Nest thật sự gọi ES.
  4. Chụp HTTP như hiện nay, hoặc từ app offline khi có `probe`.
  5. POST lại body lên ES. Response phải trùng bước 2 (index đứng yên), không thì dừng lượt chụp.
  6. Ghi `test/golden/es/<id>.json` = `{"path", "request": {"index", "body"}, "response": {"status", "body"}}`.
- **Trạng thái v1 lúc chụp** (suggest, popular): capture `GET search:popular:v1:top20` trước và sau khi chụp. Khác nhau thì dừng. Giá trị vắng thì không ghi `redis`; có giá trị thì ghi vào trường `redis` của mục.
- **Replay** (`cmd/api/golden_fixture_test.go`), router thật:
  - Trước mỗi golden search: DEL `search:*`, `lock:search:*`, `tb:*`, rồi SET `redis` nếu có — trên **Redis DB 15 riêng** của replay, dưới khoá liên tiến trình, không trên DB 0 dùng chung với Nest (DEL trên DB 0 xoá cache, key v1 và bucket của Nest dev; plan 1d.1 Task 6). Breaker mới cho mỗi golden (1d.2).
  - ES giả (`httptest`) giải gzip, kiểm `POST /products/_search`, so body Go gửi với `request.body` **bằng JSON**: thứ tự mảng có nghĩa (`filter`, `sort`, `functions`), thứ tự key thì không. Lệch thì đỏ kèm diff.
  - ES giả trả `response` đã ghi, kèm `X-Elastic-Product: Elasticsearch` và `Content-Type: application/json`. Đếm đúng 1 lượt gọi (hoặc 3 với 502/503/504).
  - Golden replay chỉ áp `unordered`, không áp `volatile` (như §11.5).
- **Chốt `-short`:**
  - mục `es: vcr` phải có `test/golden/es/<id>.json` với `path` trùng; không có file mồ côi;
  - `es: chet` chỉ đi cùng `probe`;
  - `TestGoldenFixture_MoiRuleShadowGoCoGolden` nhận `es` như nguồn dữ liệu (suggest không đọc bảng PG nào): mục có `es` mà không `fixture` replay trên DB trắng.
- **App Nest offline** `scripts/probe/p-search-offline.mjs`, theo mẫu `p-health-down.mjs` (QĐ8):
  - Class thật từ `dist`: `SearchController`, ValidationPipe, `HttpExceptionFilter`, `TransformInterceptor`, `TokenBucketGuard` với store là bản JS của Lua, middleware correlation, helmet và CORS như `main.ts`.
  - `SearchService`, `SearchSuggestService`, `SearchPopularService`, `SearchFallbackService`, `SearchCacheService` đều thật.
  - ES: cổng chết (`chet`) hoặc ES giả phát lại cặp VCR. Prisma thật trên DB dev với `default_transaction_read_only=on`. Redis giả (Map), nạp sẵn từ `redis`. `SearchLogService` giả (không INSERT).
  - Không cron, không consumer.
  - **Kiểm độ trung thực** trước khi ghi: với ít nhất 3 golden sống của mỗi route, app offline với cùng VCR/`redis` phải ra đúng status, header không volatile và byte body của golden sống. Hỏng thì exit 1 và không ghi.
- **Test ES thật, chỉ chạy local** (QĐ2): `internal/search/es_that_integration_test.go`. Với mỗi `test/golden/es/*.json`, gửi **cả** body Nest đã ghi **lẫn** body Go dựng từ `path` lên ES đang chạy. Hai response (bỏ `took`) phải bằng nhau, nên bền với việc index đổi. Không nối được ES thì `t.Skip` với thông điệp to, như job `schema-drift`. CI luôn skip.
- **CI:** job `integration` đặt `ELASTICSEARCH_NODE` sang một cổng chết cố định (hiện là `http://localhost:9200` trống), để mọi nhánh "ES sập" tất định. Không thêm service ES vào CI (QĐ2).

**trafficgen** (KS1d Hd §5):
- **Mô phỏng TokenBucket** theo `(tên, ip)` bằng đúng thuật toán Lua (token thực, nạp theo thời gian, trần capacity), chừa ≥ 2 token dự phòng, chạy **song song** với mô phỏng RateLimit `(ip, path)` đang có (`scheduler.go:83`).
- Tên bucket theo route: `/search` → `search`, `/search/suggest` → `suggest`, `/search/popular` → `popular`.
- Mọi biến thể qua được guard đều tiêu token: GET, HEAD, `/` cuối, viết hoa (đi Nest), 400 validation, Bearer rác. `%FF` ở path (400 decode) và 404 thì không.
- Nhịp đề xuất: `-ips 20`; `-rps 3` cho suggest, `-rps 2` cho popular và search. Tức ≤ 0,15 request/s mỗi IP, dưới mọi rate.
- **Không bao giờ** sinh input làm ES lỗi (S36, S48): `limit > 10000`, giá ≥ 2^63, cursor tự dựng giải ra mảng. Cursor chỉ lấy từ `nextCursor` thật, dùng lại với **đúng** query (q, sort, limit, filter) đã sinh ra nó. Unit test giải mọi cursor mà kịch bản sinh ra.
- Bộ đọc thân: `data.products` cho suggest (mới); `data.items`/`data.nextCursor` cho search, dùng lại `docTrang` (`trang.go`).
- Unit test: kịch bản phủ đủ biến thể; bộ lập lịch không vượt RateLimit và TokenBucket (so với bản mô phỏng Lua trên một bảng ca).

**Bố cục** (ADR-004 L2+; `search` là context một module, `contextADR004["search"] = false`):

| File | Nội dung | Lát |
|---|---|---|
| `internal/search/module.go` | `Deps{Pool, Redis, ES, Guards, Log}`; `Mount(r)` bằng đường dẫn đầy đủ, mỗi route `Guards.PublicTB(<tên>)` | 1d.1 (+search 1d.2) |
| `internal/search/handler_suggest.go`, `handler_popular.go`, `handler.go` | chỉ HTTP: `jsquery` + schema, gọi service dưới `context.WithoutCancel` (S53), `httpx.WriteOK`/`httpx.Fail` | 1d.1 / 1d.2 |
| `internal/search/dto.go` | schema hai DTO, struct response đúng thứ tự key | 1d.1 / 1d.2 |
| `internal/search/service_suggest.go`, `service_popular.go`, `service.go` | luồng §13.A, §13.A2, §13.B; nơi duy nhất đọc `mirror.Is` | 1d.1 / 1d.2 |
| `internal/search/cache.go` | helper cache + lock | 1d.1 |
| `internal/search/es_suggest.go`, `es_search.go` | dựng body, map hit | 1d.1 / 1d.2 |
| `internal/search/cursor.go` | cursor `search_after` | 1d.2 |
| `internal/search/store.go` | bọc sqlc: `ListPopularQueries` (1d.1), `InsertSearchLog` (1d.2) | 1d.1 / 1d.2 |
| `internal/search/store_dynamic.go` | FTS, header `// cross-read: catalog.product_view (chủ: catalog/productview)` | 1d.2 |
| `internal/search/internal/searchdb/` | code sqlc sinh; mục `searchdb` trong `sqlc.yaml` thêm **cùng commit** với query đầu tiên | 1d.1 |
| `db/query/search/search_popular.sql`, `db/query/search/search_log.sql` | query tĩnh | 1d.1 / 1d.2 |
| `cmd/api/wire_search.go` | `mountSearch(r, d, g)` | 1d.1 |
| `internal/platform/ratelimit/tokenbucket.go`, `token_bucket.lua` | TokenBucket | 1d.1 |
| `internal/platform/breaker/` | breaker | 1d.2 |
| `internal/platform/jsquery/chuoijs.go`, `unicode_v8.go` (sinh) | chuỗi theo JS | 1d.1 |
| `internal/platform/pagination/cursor.go` | xuất `GiaiBase64URLNode`, `GiaiUTF8Node` (hiện là `giaiBase64`, `giaiUTF8`) | 1d.2 |
| `test/arch/policy_test.go` | `mirrorDuocImport` thêm `"internal/search"` (1d.1); `moduleADR004` thêm `"platform/breaker"` (1d.2); chốt "không xanh rỗng" (1d.2) | 1d.1 / 1d.2 |
| `cmd/api/router_test.go` | `publicRoutes` thêm 3 pattern, bằng chứng `@Public()` cấp lớp (`controllers/search.controller.ts:39`) | 1d.1 / 1d.2 |
| `docs/nest-bugs.md` | sổ lỗi Nest | 1d.1 |

- `db/ownership.yaml` không đổi: `search.search_log` có chủ `search`; `catalog.product_view` đã có `readers: [search]`.
- Không cạnh import mới: FTS đọc chéo bằng SQL, không import `catalog/productview`, dù DAG có cạnh `search → catalog/productview`.
- `pg.SelfTest` thêm kiểm `current_setting('TimeZone')` là `'UTC'` hoặc `'Etc/UTC'` (image Postgres của CI báo `Etc/UTC`; plan 1d.1 Task 9). Cửa sổ 7 ngày của popular so `timestamp` với `timestamptz`, nên TimeZone khác UTC làm cửa sổ lệch theo offset mà không báo lỗi (KS1d Pp §3.2, NB-019).

**Runbook phiên shadow (chung ba route):**
1. Trước phiên:
   - ghi `GET products/_stats/indexing,merge`;
   - không agent hay FE nào khác bắn `/search*` lên Nest trong phiên và 300 s trước phiên (cache Nest: search 60 s, suggest 300 s);
   - suggest: v1 không đổi (GET và TTL, đọc hai lần cách 300 s);
   - search: `cb_calls_total{name="es-search",outcome="fail"}` của Nest không tăng trong 30 s trước, và không có log `cb_state`.
2. Go api và proxy như §10.3. `ELASTICSEARCH_NODE` của Go trỏ ES dev.
3. Chạy trafficgen `-route search-suggest|search-popular|search`.
4. Chạy `report -require <rule> -min 200 -min-2xx 150`.
5. Sau phiên:
   - `_stats` phải bằng trước phiên, không thì bỏ phiên;
   - `SCAN search:v2:*` = 0 (mirror không ghi cache);
   - search: kiểm S2 (§13.B).
6. Có `diff` hay `go_error` thì xem tay theo `correlationId`, kể cả log `search.fallback_triggered` hai phía. Sửa Go; không sửa golden hay ignore list.

**Sổ lỗi Nest** (S38; QĐ6):
- File mới **`docs/nest-bugs.md`**, không phải một cột trong `docs/intentional-diffs.md`. Lý do:
  - `intentional-diffs` ghi chỗ Go **khác** Nest, với luật "không có dòng thì sai khác là lỗi của Go".
  - Sổ lỗi ghi chỗ Go **cố ý giống** Nest dù Nest sai, với luật ngược lại: "Go không được tự sửa hàng có trong sổ; sửa là một PR đổi hợp đồng sau cutover".
  - Trộn hai loại sẽ làm hỏng luật của file kia. Sổ riêng cũng chính là backlog "Rổ 2" mà spec gốc §7.8 đòi ghi.
- **Cột:** `Mã` (`NB-<nnn>`, không dùng lại) · `Phạm vi` · `Hành vi Nest` · `Go` (`port nguyên` / `không port → ID-xxx` / `chỉ log`) · `Hậu quả` · `Bằng chứng` · `Test Go khoá` · `Đề xuất sửa (sau cutover)` · `Trạng thái`.
- **Task đầu của 1d.1** chép các lỗi đã port ở 1a–1c vào sổ (NB-001–NB-006), rồi thêm các lỗi của 1d:

| Mã | Phạm vi | Hành vi Nest | Go | Bằng chứng |
|---|---|---|---|---|
| NB-001 | listing, search | `Boolean('false') === true`: `isFlashSale=false` lọc hàng flash sale; FE gửi đúng dạng này (`frontend/src/modules/search/services/searchService.ts:31`) | port | §1.3, §12.B; KS1d Sr §2 |
| NB-002 | reviews, listing, search | cursor hỏng hay không giải được thì im lặng về trang 1 | port | §12.3; `services/search.service.ts:293-300` |
| NB-003 | reviews, listing | `OFFSET 1` nuốt một dòng khi cursor trỏ dòng bị lọc | port | KS-R8, §12.3 |
| NB-004 | `GET /shops/:id` | lộ `ownerId` | port | §1.3, §11.A |
| NB-005 | reviews | `hasMedia`: jsonb `null` tính là có media, item lại trả `images: []` | port | §12.A |
| NB-006 | listing, search (ES và FTS) | `maxPrice` so với `min_price` | port | §12.B; `domain/filter-builder.ts:22-27`; `search-fallback.service.ts:55-57` |
| NB-007 | search | relevance suy biến thành `productId ASC` khi `soldCount = avgRating = 0` (`score_mode: sum`, `boost_mode: multiply`; index ghi `avgRating 0` thay NULL nên `missing: 3.5` không áp) | port | KS1d Sr §0.1, Hd C5; `domain/ranking-strategy.ts:11-32`; `domain/search-document.ts:110` |
| NB-008 | search (FTS) | tsquery không unaccent, `search_vector` thì có ⇒ truy vấn có dấu ra 0 kết quả khi degraded (`sản phẩm`: ES 53, FTS 0) | port | KS1d Sr §0.3, C6; `search-fallback.service.ts:131-140` |
| NB-009 | search | ES và FTS lệch ngữ nghĩa: category (ES gồm danh mục con, FTS so chính xác); giá NULL (ES là 0, FTS loại dòng); giá lẻ (ES cắt về long: `maxPrice=120000` vẫn ra `…0205` giá 120000.5); trường tìm (name+description, name+shop_name); `shopId`/`category` không phải UUID (ES 200 rỗng, FTS 500) | port | KS1d Sr §5, C8 |
| NB-010 | search | `limit`, `minPrice`, `maxPrice` không có `@Max`; cursor là mảng JSON tuỳ ý ⇒ client ẩn danh làm ES trả 4xx/5xx, mỗi lần tính một failure; 5 request trong 10 s mở breaker 30 s cho **mọi** người dùng (DoS) | port (S48) | KS1d Nn §1.4, BR-5; Sr C1 sửa; `dto/search-query.dto.ts:26-67` |
| NB-011 | search | `didYouMean` so text gợi ý của **một** token với **cả** `q` đã hạ chữ, và chỉ xét khi `items < 3` nên phụ thuộc `limit` | port | `services/search.service.ts:246-258`; KS1d Sr §4 |
| NB-012 | search | `nameHighlight` là HTML không escape: `<mark>` bọc tên thô, tên chứa `<…>` đi nguyên văn (nguy cơ XSS nếu FE render HTML) | port | KS1d Sr §4 |
| NB-013 | search | `search_log` ghi cả HEAD và 304 như một lượt tìm | port | KS1d Hd §1.3; `search.service.ts:121-134` |
| NB-014 | search | `search_log.user_id`/`session_id` luôn NULL (route `@Public` không gán `req.user`) | port | `controllers/search.controller.ts:50-54`; KS1d Sr §6 |
| NB-015 | search (vận hành) | cron partition chỉ tạo tháng kế tiếp khoảng 6 giờ trước khi cần, lỡ một lần là mất cả tháng (07–09 đã lỡ); timer trễ theo suspend, trễ qua 00:00Z thì tạo nhầm tháng; INSERT lỗi bị nuốt ⇒ popular rỗng dần | chưa port (S49) | KS1d Pp P4 sửa |
| NB-016 | popular | cache `[]` bị coi như miss ⇒ mỗi request chạy aggregate rồi SET, không lock (stampede) | port | `services/search-popular.service.ts:94-100`; KS1d Pp Q6 (i) |
| NB-017 | popular | `SET` lỗi thì trả `[]` dù DB có dòng (do GET lần hai) | port | KS1d Pp §4, Q6 (ii) |
| NB-018 | popular | `ORDER BY COUNT(*) DESC` không tie-break ⇒ tập 20 phần tử ở biên phụ thuộc plan | port (S50) | KS1d Pp P2 |
| NB-019 | popular | cửa sổ `NOW() - 7 days` so với cột `timestamp` không múi giờ ⇒ phụ thuộc `TimeZone` của phiên | port + `SelfTest` | KS1d Pp §3.2 |
| NB-020 | popular, search | `query` nhóm nguyên văn: `iphone`, `Iphone`, ` iphone` là ba nhóm; `q` không trim nên cache cũng tách | port | KS1d Pp §3.2 |
| NB-021 | suggest | danh sách popular chỉ được làm mới bởi `/popular` (FE chỉ gọi ở trang rỗng) hay cron 02:00 ICT (sống 1 giờ); suggest không tự làm mới ⇒ `suggestions` rỗng phần lớn thời gian | port | `services/search-suggest.service.ts:93-94`; KS1d Sg §5 |
| NB-022 | suggest | không breaker, không fallback: ES treo ⇒ 500 sau khoảng 12 s | port | KS1d Sg C1, Nn BR-6 |
| NB-023 | suggest | top-5 không tie-break (thứ tự doc Lucene) ⇒ đổi theo reindex, merge hay replica | port | KS1d Sg C11, Hd C8 |
| NB-024 | suggest, search | regex `q` từ chối tiếng Việt NFD (dấu tổ hợp là `\p{M}`); thiếu `q` báo `Query contains unsupported characters` | port | KS1d Sg §2, Sr §2 |
| NB-025 | TokenBucket | fail-open dựa vào chuỗi lỗi của ioredis; với offline queue, Redis sập ra `MaxRetriesPerRequestError` ⇒ 500 sau vài chục giây; fail-open gần như chỉ xảy ra với `READONLY` | port (S52) | KS1d Nn §2.6; `throttler/token-bucket-redis.store.ts:58-63` |
| NB-026 | suggest | RateLimit 100/60 s/path chặt hơn TokenBucket 300 + 5/s ⇒ TokenBucket của suggest thực tế không bao giờ chặn; header `X-RateLimit-*` báo TokenBucket, không báo RateLimit | port | KS1d Hd §1.2 |
| NB-027 | suggest, popular | key cache là JSON `null`: suggest ra `data: null` hoặc `suggestions: null` (và cache tiếp 300 s); popular và v1 ra 500 | port (quyết định 3 của controller) | KS1d Sg §6, Pp §4 |
| NB-028 | popular, suggest | key v1 là JSON hợp lệ sai shape: `/popular` trả nguyên văn, suggest 500 | không port → ID-019 | KS1d Pp Q6 (iv) |
| NB-029 | search | timeout 1500 ms của breaker không huỷ request ES (chạy nền tới 3 lượt) | không port → ID-017 | KS1d Nn BR-3 |
| NB-030 | breaker | log `cb_state` ghi `from: CLOSED` cả khi mở lại từ HALF_OPEN | chỉ log (Go ghi đúng) | `resilience/circuit-breaker.service.ts:68-72` |

### 13.A Route suggest (1d.1)

**Module:** `internal/search`, `r.With(g.PublicTB("suggest")).Get("/api/v1/search/suggest", h.suggest)`.

**Luồng** (khớp thứ tự Nest; KS1d Sg §1):
1. Decode segment toàn cục: `%FF` ⇒ 400 `Failed to decode param '%FF'`, không TokenBucket, không `X-Correlation-ID`.
2. Khớp route.
3. RateLimit 100/60 s, key `rate_limit:<ip>:<path thô>`: `/suggest` và `/suggest/` là hai key.
4. TokenBucket `suggest`.
5. `jsquery.Parse` + schema ⇒ 400 `msg[0]`.
6. Service.
7. `httpx.WriteOK(data, "Thao tác thành công")` (không có `@ResponseMessage`).

**DTO** (`dto/search-suggest.dto.ts:3-10`; KS1d Sg §2, C3):
- Chỉ có `q`, **bắt buộc**; không có `limit` hay `size`.
- Thứ tự báo lỗi:
  1. whitelist trước: `property <key> should not exist`, theo thứ tự `Object.keys`; 13 key bị bỏ im lặng (`jsquery`);
  2. rồi `Matches` → `MaxLength(50)` → `MinLength(2)` → `IsString`. `IsString` không bao giờ là `msg[0]`.
- Thông điệp nguyên văn:
  - `q must match /^[\p{L}\p{N}\s\-_.,]+$/u regular expression` (trong JSON, dấu `\` được escape đôi);
  - `q must be shorter than or equal to 50 characters`;
  - `q must be longer than or equal to 2 characters`.
- Độ dài đếm bằng `DoDaiIsLength`. Không trim, không NFC. `q` đi nguyên văn vào ES; key cache dùng `ToLowerJS(q)`.
- Ma trận (probe HTTP, KS1d Sg §2):

  | Query | Status | Kết quả |
  |---|---|---|
  | vắng `q`, `q=`, `q=ab&q=cd`, `q=ab&q=`, `q=a%2Bb`, `!`, `%00`, `%FF` trong query, `%ZZab`, `ab` + U+FE0F, NFD `die%CC%82%CC%A3n`, U+180E + `ab`, U+200B + `ab` | 400 | Matches |
  | `q=a`, `q=%C4%91`, `q=𝐀` | 400 | MinLength |
  | 51 × `a`, 51 × `𝐀` | 400 | MaxLength |
  | 50 × `a` + `!` | 400 | Matches (đứng trước MaxLength) |
  | `q=ab&limit=5`, `limit=5` | 400 | `property limit should not exist` |
  | `q%5B%5D=ab`, `Q=ab` | 400 | `property q[] should not exist`, `property Q should not exist` |
  | 26 × `𝐀`, 50 × `a`, `prototype=1&q=ab`, `q=a+b` (thành `a b`), `?&q=ab&`, `%20%20`, `%09%0A`, NBSP × 2, `\v` + `ab`, U+3000 + `ab`, BOM + `ab`, U+2028 + `ab`, Garay `𐵐𐵑` | 200 | |

**Service** (`services/search-suggest.service.ts:37-104`):
- `lc = ToLowerJS(q)`.
- **Không mirror:** `layHoacTinh("search:v2:suggest:result:<lc>", 300 s, tinh)`.
- **Mirror** (S4): gọi thẳng `tinh`, không cache, không lock.
- `tinh` chạy **song song** hai nhánh (`Promise.all`); nhánh nào lỗi thì cả request 500:
  - `sanPham(q)`: gọi ES (body dưới), map hit.
  - `goiY(q)`:
    1. Không mirror: `GET search:v2:suggest:queries:<lc>`. Chuỗi khác rỗng mà parse được thì trả; parse lỗi thì log warn rồi đi tiếp.
    2. `GET search:popular:v1:top20`, ở **mọi mode**, chỉ đọc (S33). Vắng, chuỗi rỗng hay parse lỗi (warn `Corrupt popular cache at search:popular:v1:top20, treating as empty`) ⇒ `[]`. JSON `null` ⇒ 500 (NB-027). Sai shape ⇒ `[]` (ID-019).
    3. Danh sách rỗng ⇒ trả `[]` và **không** SET key queries.
    4. Lọc `ToLowerJS(p.query)` bắt đầu bằng `lc`, lấy 5 phần tử đầu, lấy `query` giữ nguyên chữ hoa/thường gốc.
    5. Không mirror: `SET search:v2:suggest:queries:<lc> <JSON> EX 300`, **kể cả khi kết quả là `[]`**.
- Suggest không INSERT `search_log`, không qua breaker, không fallback (KS1d Sg C1, C13).

**Body ES**, `POST /products/_search`, gzip, không query param. Thứ tự key như sau (KS1d Sg §3, C2):
```json
{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"<q nguyên văn>","operator":"and"}}},"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"]}
```
`must` là **object**, không phải mảng. Body dựng bằng struct theo đúng thứ tự, encoder `SetEscapeHTML(false)`. Unit test so **byte** với body chụp từ Nest (`p-search-es-body.mjs`).

**Response** (`search-suggest.service.ts:63-73`; KS1d Sg §4, C10):
```
{"success":true,"data":{"products":[…],"suggestions":[…]},"msg":"Thao tác thành công"}
```
- `products` có tối đa 5 phần tử, giữ thứ tự hit. Key theo thứ tự `productId, name, slug, thumbnailUrl, minPrice`:
  - `productId`, `name`, `minPrice` chép từ `_source`: vắng thì **mất key**, `null` thì giữ `null`;
  - `slug` = `_source.slug ?? _source.productId`: `null` hay vắng đều lấy `productId`, và `productId` vắng thì mất key;
  - `thumbnailUrl` = `?? ''`.
- `_source` giải thành `map[string]json.RawMessage`, mỗi giá trị qua `jsjson.Normalize` (số in theo `Number.prototype.toString`: `120000.5`, `0`, `1e+21`). Không dùng `omitempty` trên số.
- `suggestions` là `string[]` tối đa 5, luôn khác `nil`.
- Hit thiếu `_source` (hay `_source: null`) ⇒ 500 (Nest ném TypeError).
- Giá trị cache v2 là đúng phần `data`, ghi lại nguyên byte. Trong ví dụ của KS1d, cache của Nest trùng từng byte với `data` (976/976 B cho `sản phẩm`).

**Cache và TTL:**

| Key | Lệnh | TTL | Khi nào |
|---|---|---|---|
| `search:v2:suggest:result:<lc>` | GET, SET | 300 s | mỗi lần tính thành công, không mirror |
| `lock:search:v2:suggest:result:<lc>` | SET NX, Lua nhả | 5 s | cache miss, không mirror |
| `search:v2:suggest:queries:<lc>` | GET, SET | 300 s | popular khác rỗng, không mirror |
| `search:popular:v1:top20` | chỉ GET | của popular | mọi mode |

**Lỗi:**
- 400 như ma trận trên.
- 429 TokenBucket: `Rate limit exceeded for 'suggest'. Retry after 1s.`. Thực tế RateLimit chặn trước (NB-026): `Quá nhiều request. Vui lòng thử lại sau 60 giây.`, không có `X-RateLimit-*`.
- 500 `Internal server error`:
  - ES lỗi mọi kiểu, sau lượt thử theo §13.2 (NB-022);
  - hit thiếu `_source`;
  - Redis lỗi ở GET, SET hay lock;
  - v1 là JSON `null`.
- Header TokenBucket có trên 200, 400, 429 và 500.

**HEAD, `/` cuối, biến thể:**
- HEAD chạy handler GET (ghi cache, tiêu token), trả thân rỗng.
- `/suggest/` ra 200 như GET. `/Search/Suggest` rơi về Nest (ID-003). `//` ra 404. `Bearer rác` ra 200.

**Proxy:**
```yaml
- match: "GET /api/v1/search/suggest"   # 4 segment; không va /search (3)
  mode: shadow
```
Không `volatile`, không `unordered`:
- thứ tự và tập top-5 tất định trên dev (1 shard, 0 replica);
- lệch **tập** thì `unordered` cũng không cứu được (KS1d Hd D3, D4, C8).

Nguồn diff dù Go đúng: index đổi trong 300 s mà Nest còn giữ cache, hoặc v1 đổi. Runbook §13.2 loại trừ cả hai.

**Golden:**
- VCR, chụp từ Nest sống:
  - 200: `bronze`, `Bronze`, `elegant+metal+key`, `handcrafted`, `se`, `sản`, `sản phẩm`, `1b`, `zzqx` (products rỗng), `%20%20`, `a%C2%A0b`, `%CE%A3%CE%91%CE%A3`, `a%F0%90%B5%90` (Garay);
  - 400: mỗi dòng của ma trận;
  - HEAD 200, HEAD 400, `/` cuối, Bearer rác;
  - If-None-Match (Nest 304, Go 200, ID-001): `es: vcr` với `q=zzqy`, `etagFrom` của `zzqx` (thân y hệt nên ETag trùng; key cache của Nest khác nên lượt chụp không phải chờ 300 s).
- Không cần ES: `%FF` ở path (400), `//` (404).
- Probe `search-offline` (QĐ8):
  - `es: chet` ⇒ 500;
  - `suggestions` khác rỗng: `redis` v1 = `[{"query":"Soft Bronze","searchCount":5},{"query":"ΣΑΣ","searchCount":3},{"query":"ʰΣΑ","searchCount":2}]`, VCR cho `q=so` (`["Soft Bronze"]`), `q=ΣΑΣ` (`["ΣΑΣ"]`), `q=Bronze` (`[]`), `q=IPh` kiểu hoa/thường;
  - `v1 = null` ⇒ 500.
- Ca `ʰΣ` khớp V8 nhờ bảng hạ chữ sinh từ V8 (S37); khoá bằng unit test và corpus, có thể làm golden.

**Integration** (Redis thật):
- chuỗi lệnh GET/SET NX/poll/Lua của `layHoacTinh`;
- mirror không tạo key `search:v2:*` hay `lock:*` nào, và chỉ GET v1;
- queries không được SET khi popular rỗng;
- nil ⇒ `[]`.

**trafficgen** `search-suggest` (chu kỳ 20; khoảng 65 % 2xx, khoảng 45 % có `products` khác rỗng; KS1d Hd §5):
- có kết quả: tiền tố 2 ký tự (`so`, `el`, `se`); từ trọn vẹn (`bronze`, `soft+bronze`); `Bronze`; dấu Việt (`sản`, `đủ+biến`); 2 tiền tố lấy từ `-data`;
- rỗng: `zzqxv`, `%20%20`, `a%C2%A0b`, `%CE%A3%CE%91%CE%A3`;
- khác: HEAD, `/suggest/?q=…`, Bearer rác;
- 400 (lần lượt): vắng `q`, `q=a`, 51 ký tự, `q=a&q=b`, `x=1`, `q=so;x`; `%FF` ở path.

**DoD:**
1. Golden-fixture (VCR) xanh trong CI. Test ES thật chạy local xanh, dán kết quả vào PR.
2. Phiên shadow: **≥200 match, 0 diff, 0 go_error, ≥150 match có status Nest 2xx**, và **≥100 response có `data.products` khác rỗng** (ngưỡng S28 đổi sang `products`; không có ngưỡng nối trang vì route không có cursor).
   - `suggestions` luôn `[]` trên dev nên không có ngưỡng; nhánh này được chứng minh bằng integration test và golden offline (S35).
3. `_stats` ES bằng nhau trước và sau phiên; `SCAN search:v2:*` = 0; v1 không đổi trong phiên.
4. PR một dòng cắt route kèm dòng `cutover-log` (ghi `_stats` và trạng thái v1).

### 13.A2 Route popular (1d.1)

**Module:** `internal/search`, `r.With(g.PublicTB("popular")).Get("/api/v1/search/popular", h.popular)`.

**Không có DTO** (`controllers/search.controller.ts:64-69`; KS1d Pp P1 sửa):
- Handler bỏ qua `r.URL.RawQuery`, không gọi `jsquery`. Mọi query mà HTTP parser nhận đều ra 200 cùng thân: `limit`, `window`, `foo`, `__proto__[x]`, `%zz`, `a[b][c]`, key rỗng, 2 000 tham số.
- Ngoại lệ ở tầng Node, trước Express:
  - byte ≥ 0x80 thô trong query ⇒ Nest 400 thân rỗng, Go 200 (mở rộng ID-010);
  - request-line cộng header > 16 KiB ⇒ 431 (ID-016);
  - GET có thân mà body-parser từ chối ⇒ 400 hoặc 500 (ID-020).

**Luồng:** decode segment ⇒ khớp route ⇒ RateLimit ⇒ TokenBucket `popular` ⇒ service ⇒ `httpx.WriteOK({"items": …}, "Thao tác thành công")`.

**Service** (`services/search-popular.service.ts:43-100`; KS1d Pp §4, §7; S33):
- **Không mirror** (sau cắt, port 1:1 `getPopular`):
  1. `docV1()` = `GET search:popular:v1:top20`. Lỗi Redis ⇒ 500. Vắng hay `""` ⇒ `[]`. Parse lỗi ⇒ warn `Corrupt popular cache at search:popular:v1:top20, treating as empty`, rồi `[]`. JSON `null` ⇒ 500 (NB-027). Sai shape (không phải mảng `{query: string, searchCount: number}`) ⇒ coi như parse lỗi (ID-019).
  2. Danh sách dài > 0 ⇒ trả luôn, không đọc DB.
  3. Ngược lại `lamMoi()`: chạy aggregate rồi `SET search:popular:v1:top20 <JSON> EX 3600`. Mọi lỗi, của DB hay của SET, đều bị nuốt: log error `search.popular.refresh_failed {errorType, error}`, không ném.
  4. Chạy `docV1()` **lần hai** rồi trả kết quả. Vì vậy SET lỗi thì trả `[]` dù DB có dòng (NB-017).
- **Mirror** (S33): `docV1()` chỉ đọc; danh sách khác rỗng thì trả. Vắng, `[]` hay hỏng thì chạy aggregate và trả thẳng các dòng (nil ⇒ `[]`), **không** SET, không đọc lần hai. DB lỗi ⇒ `[]` (S15). Redis lỗi ⇒ 500.
  - Vì proxy chỉ gửi mirror **sau** khi Nest trả lời, lúc đó v1 đã chứa giá trị Nest vừa ghi. Nhờ vậy hai bên đọc cùng danh sách; nguồn diff D6 của KS1d Hd §3.2 biến mất.
- Giá trị Go ghi vào v1: `[{"query":…,"searchCount":…}]` theo đúng thứ tự key, **rỗng là `[]`, không bao giờ `null`** (KS1d Pp P9: sqlc trả nil slice khi 0 dòng). Có test.
- Không lock, không `singleflight` (NB-016, giữ 1:1). Không đặt timeout cho câu truy vấn: câu tĩnh, ngoài S30. Chỉ việc lấy/mở kết nối có hạn 10 giây như Nest (`pg.HanLayKetNoi`; `connectionTimeoutMillis: 10_000` ở `prisma.service.ts:14-19`): mở kết nối mới cho cả pool, chờ lấy kết nối từ pool cho riêng popular. Hết hạn là một lỗi DB ⇒ `[]` (S15).
- Cron 02:00 ICT (`:42`) ở lại Nest; port ở SP4 (§14).

**SQL** (sqlc, `db/query/search/search_popular.sql`, `-- name: ListPopularQueries :many`; nguyên văn `search-popular.service.ts:49-57`):
```sql
SELECT query, COUNT(*)::int AS "searchCount"
FROM search.search_log
WHERE created_at > NOW() - INTERVAL '7 days'
  AND result_count > 0
GROUP BY query
ORDER BY COUNT(*) DESC
LIMIT 20
```
- `NOW()` là đồng hồ Postgres, không truyền thời gian từ Go.
- Không tie-break (NB-018).
- Sinh ra `ListPopularQueriesRow{Query string; SearchCount int32}`.

**Response:**
- `{"success":true,"data":{"items":[…]},"msg":"Thao tác thành công"}`. Thân rỗng dài 67 B. Nest có ETag `W/"43-WwfzUPnfULvDm2D/Js5tGudjmJI"`, Go không phát (ID-001).
- Item có key `query` (chuỗi) rồi `searchCount` (số nguyên JSON), tối đa 20 item.

**Lỗi:**
- 429 TokenBucket (request thứ 31 liên tiếp): `{"success":false,"data":null,"msg":"Rate limit exceeded for 'popular'. Retry after 2s."}` (88 B), `Retry-After: 2`. Request thứ 30 có `Remaining: 0` nhưng không có `Retry-After`.
- HEAD 429 trả thân rỗng.
- 429 RateLimit như route khác.
- DB lỗi ⇒ 200 `{items: []}`. Redis GET lỗi hay v1 `null` ⇒ 500.

**HEAD, `/` cuối, biến thể:**
- HEAD chạy handler: tiêu token; không mirror thì chạy SQL và SET.
- `/popular/` ra 200, với key RateLimit riêng. `/Popular` về Nest (ID-003).
- `popular//`, `search//popular`, `popular%00` ra 404 `Cannot GET …`.

**Proxy** (S50):
```yaml
- match: "GET /api/v1/search/popular"
  mode: shadow
  unordered:
    - path: data.items
      by: [searchCount]
```
- Item không có `id` nên differ không ghép cặp theo `id`: lệch phần tử trong một nhóm cùng `searchCount` là `diff`. Plan thêm test differ cho ca này.
- `unordered` chỉ gỡ đảo thứ tự trong nhóm, không gỡ lệch tập ở biên LIMIT 20 (KS1d Pp Q5).

**Integration test** (DB test tự tạo partition cho tháng hiện tại, DDL trong `_test.go` được miễn `L6-sql`; `db/schema.sql` chỉ có 05/06):
- Chèn dòng với `created_at` tương đối theo `now()`: 1 giờ, 6 ngày 23 giờ, 7 ngày 1 giờ (bị loại); `result_count = 0` (bị loại); `iphone`/`Iphone`/` iphone`; hơn 20 query có tie ở biên.
- So kết quả Go với **câu Nest nguyên văn** trên cùng DB, dưới **2 plan**: mặc định và `SET enable_hashagg = off`. Hai câu phải ra cùng dãy dưới mỗi plan.
- Kiểm `TimeZone`.

**Unit test:**
- Service: các ca A–L của `probe-popular.out` (KS1d Pp §7) với store và Redis giả. Kỳ vọng lấy nguyên từ probe: chuỗi GET/SET/GET; `[]` ⇒ làm mới mỗi lần; SET lỗi ⇒ `[]`; DB lỗi ⇒ `[]` không SET; GET lỗi ⇒ 500; `null` ⇒ 500. Thêm ca mirror: không SET.
- Handler: byte rỗng; byte có dữ liệu theo `app-offline.out` ca 1 và 8.

**Golden:**
- Chụp từ Nest sống:
  - 200 rỗng, HEAD, `/` cuối, `?x=1`, `q=a&q=b&a[b]=1;c=2`, Bearer rác;
  - `/%FF` 400, `popular%00` 404, `popular//` 404;
  - 429 (`special: tb-het`: lúc chụp bắn 31 GET từ một XFF riêng, giữ lần thứ 31; replay `HSET tb:popular:<ip> tokens 0 updated 9999999999999` (mili giây ở tương lai xa: Lua không nạp thêm token) rồi GET, ra `Retry after 2s.`);
  - HEAD 429;
  - If-None-Match (Nest 304, Go 200, ID-001).
- Fixture: `"search.search_log WHERE result_count > 0 AND created_at > now() - interval '7 days'"`.
- `capture-golden.sh` chỉ chụp khi:
  - (a) v1 khác rỗng và đứng yên trong lượt chụp (ghi vào `redis`, Nest trả nguyên văn, Go đọc cùng giá trị); hoặc
  - (b) v1 vắng hay `"[]"` **và** cửa sổ có 0 dòng.
  Còn lại thì dừng.
- Sau 2026-10-01, nếu không chụp được theo (a) hay (b): golden 200 rỗng chụp bằng app offline, với `$queryRaw` của Prisma trả `[]`, nguồn probe.
- Nhánh có dữ liệu: probe `search-offline` với `redis` v1 = 3 dòng có `"áo \"thun\""` và cặp hoa/thường (theo `app-offline.out` ca 1), cùng một ca 20 dòng.

**trafficgen** `search-popular` (chu kỳ 10): thường × 5, HEAD, `/` cuối, `?x=1`, Bearer rác, `/%FF` (400). `-rps 2 -ips 20`.

**DoD:**
1. Golden-fixture xanh.
2. Integration test dưới 2 plan xanh.
3. Phiên shadow **≥200 match, 0 diff, 0 go_error, ≥150 match 2xx**. Miễn ngưỡng items và nối trang (QĐ3).
4. PR một dòng cắt route kèm `cutover-log`.
5. Khi cắt, người ghi v1 đổi sang Go. PR ghi lại giá trị và TTL của v1 trước và sau lúc đổi.

### 13.B Route search (1d.2)

**Module:** `internal/search`, `r.With(g.PublicTB("search")).Get("/api/v1/search", h.search)`.

**Luồng** (`services/search.service.ts:70-162`; KS1d Sr §1):
1. Decode segment toàn cục.
2. Khớp route.
3. RateLimit, key `rate_limit:<ip>:/api/v1/search`.
4. TokenBucket `search` (60 + 1/s).
5. `jsquery` + schema ⇒ 400.
6. Service, chạy dưới `context.WithoutCancel` (S53):
   1. DTO lấy mặc định `sort = relevance`, `limit = 24`.
   2. **Không mirror:** `layHoacTinh("search:v2:result:<h>", 60 s, tinh)`. **Mirror:** gọi thẳng `tinh`.
   3. `tinh` = `breaker.Do(ES)`. Lỗi bất kỳ ⇒ log warn `search.fallback_triggered {query, error, reason}` rồi chạy FTS. Kết quả FTS có `khongCache = true`.
   4. FTS cũng lỗi ⇒ 500 `Internal server error`: không log `search.executed`, không INSERT `search_log`.
   5. Log `search.zero_result {query}` khi 0 item; log `search.executed {query, resultCount, backend (cache khi hit), degraded, cacheHit}`.
   6. INSERT `search_log` (bỏ khi mirror).
7. `httpx.WriteOK(data, "Thao tác thành công")`.

**Lý do S53:** nếu service dùng `r.Context()`, client ngắt (FE rời trang) sẽ huỷ lời gọi ES. Go sẽ tính một **failure** cho breaker mà Nest không tính, và mất dòng `search_log` mà Nest vẫn ghi. Hạn của lời gọi đến từ breaker (1,5 s), S30 (8 s cho FTS) và client ES.

**DTO** (`dto/search-query.dto.ts:13-67`; KS1d Sr §2, `vmatrix.tsv`). Whitelist báo trước. Sau đó theo thứ tự field; trong một field, decorator viết dưới báo trước.

| Field | Ép kiểu | Check, theo thứ tự báo lỗi | Mặc định |
|---|---|---|---|
| `q` (**bắt buộc**) | — | `Matches` `Query contains unsupported characters` → `MaxLength(100)` `q must be shorter than or equal to 100 characters` → `IsString` `q must be a string` | — |
| `category` | — | `MaxLength(64)` `category must be shorter than or equal to 64 characters` → `IsString` `category must be a string` | — |
| `minPrice` | `Number` | `Min(0)` `minPrice must not be less than 0` → `IsInt` `minPrice must be an integer number` | — |
| `maxPrice` | `Number` | `Min(0)` `maxPrice must not be less than 0` → `IsInt` `maxPrice must be an integer number` | — |
| `rating` | `Number` | `Min(1)` `rating must not be less than 1` → `IsInt` `rating must be an integer number` | — |
| `shopId` | — | `MaxLength(64)` `shopId must be shorter than or equal to 64 characters` → `IsString` `shopId must be a string` | — |
| `isFlashSale` | `Boolean` | `IsBoolean` `isFlashSale must be a boolean value` | — |
| `sort` | — | `IsEnum` `sort must be one of the following values: relevance, sold, price_asc, price_desc, newest, rating` | `relevance` |
| `cursor` | — | `MaxLength(500)` `cursor must be shorter than or equal to 500 characters` → `IsString` `cursor must be a string` | — |
| `limit` | `Number` | `Min(1)` `limit must not be less than 1` → `IsInt` `limit must be an integer number` | `24` |

- **Không có `@Max`** ở `limit`, `minPrice`, `maxPrice`, `rating` (NB-010). `category` và `shopId` không kiểm UUID.
- Không có `page`, không có `shop`.
- Ca đáng chú ý:
  - `minPrice=` ⇒ 0, và filter `gte: 0` **có** áp;
  - `minPrice=1e3` ⇒ 1000; `0x10` ⇒ 16; `%205` ⇒ 5; `Infinity` ⇒ `IsInt`;
  - `rating=` ⇒ 400; `rating=6` ⇒ 200; `limit=10001` ⇒ 200 (ES 400 ⇒ FTS); `limit=1e2` ⇒ 100;
  - `isFlashSale=false` và `=0` ⇒ `true` (NB-001); `isFlashSale=` ⇒ `false`;
  - `category=`, `cursor=` ⇒ `''`, không lọc, không `search_after`;
  - `q=+` ⇒ `" "` (hợp lệ); `q=%E3%80%80` ⇒ 200; NFD ⇒ 400;
  - `__proto__`, `constructor`, `toString` bị bỏ im lặng.

**Body ES** (`search.service.ts:165-213`; `domain/filter-builder.ts:9-34`; `domain/ranking-strategy.ts`; KS1d Sr §3). Body gốc (`q=soap`), thứ tự key: `query, size, track_total_hits, sort, aggs, highlight, suggest`, rồi `search_after` ở **cuối**, chỉ khi có:
```json
{"query":{"function_score":{"query":{"bool":{"must":[{"multi_match":{"query":"soap","fields":["name^3","description"],"fuzziness":"AUTO","operator":"and","minimum_should_match":"75%"}}],"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"functions":[{"field_value_factor":{"field":"soldCount","factor":0.1,"modifier":"log1p","missing":0}},{"field_value_factor":{"field":"avgRating","factor":0.5,"modifier":"none","missing":3.5}},{"filter":{"term":{"isFlashSale":true}},"weight":1.3}],"score_mode":"sum","boost_mode":"multiply"}},"size":24,"track_total_hits":1000,"sort":[{"_score":"desc"},{"productId":"asc"}],"aggs":{"categories":{"terms":{"field":"categoryPath","size":20}},"price_ranges":{"range":{"field":"minPrice","ranges":[{"to":1000000},{"from":1000000,"to":5000000},{"from":5000000,"to":20000000},{"from":20000000}]}},"ratings":{"range":{"field":"avgRating","ranges":[{"from":4},{"from":3,"to":4},{"from":1,"to":3}]}}},"highlight":{"fields":{"name":{}},"pre_tags":["<mark>"],"post_tags":["</mark>"]},"suggest":{"did_you_mean":{"text":"soap","term":{"field":"name","suggest_mode":"popular","max_edits":2}}}}
```
- `q` đi **nguyên văn**, không trim, vào `multi_match.query` và `suggest…text`.
- Filter nối **sau** hai filter cứng, theo thứ tự:

  | Tham số | Thêm vào `bool.filter` |
  |---|---|
  | `category` khác rỗng | `{"term":{"categoryPath":"<X>"}}` |
  | `shopId` khác rỗng | `{"term":{"shopId":"<X>"}}` |
  | `isFlashSale` có mặt | `{"term":{"isFlashSale":<bool>}}` |
  | `minPrice` và/hoặc `maxPrice` | `{"range":{"minPrice":{"gte":a,"lte":b}}}`, chỉ vế có mặt |
  | `rating` | `{"range":{"avgRating":{"gte":r}}}` |

- `sort` theo giá trị của tham số `sort`:
  - `relevance`: `[{"_score":"desc"},{"productId":"asc"}]`;
  - `sold`: `[{"soldCount":"desc"},{"_score":"desc"},{"productId":"asc"}]`;
  - `price_asc`/`price_desc`: `[{"minPrice":"asc"|"desc"},{"productId":"asc"}]`;
  - `newest`: `[{"createdAt":"desc"},{"productId":"asc"}]`;
  - `rating`: `[{"avgRating":"desc"},{"reviewCount":"desc"},{"productId":"asc"}]`.
- `size` = `limit`. Số in kiểu JS (`1e+21`); encoder `SetEscapeHTML(false)`.
- Unit test so **byte** với 48 body của corpus Nest, sinh lại bằng `p-search-es-body.mjs` vào `internal/search/testdata/`. Corpus trong scratchpad KS1d nằm ở `/tmp`, đã mất khi reboot.

**Map response ES** (`search.service.ts:215-268`; KS1d Sr §4, C2, C10, C14):
- `data` theo thứ tự `items, totalEstimate, nextCursor, facets, didYouMean, degraded: false, backend: "elasticsearch"`, **không** có `degradedReason`.
- Item theo thứ tự `productId, shopId, name, nameHighlight?, slug, thumbnailUrl, minPrice, maxPrice, avgRating, reviewCount, soldCount, isFlashSale`:
  - `nameHighlight` = `highlight.name[0]`; không có thì **mất key** (khớp qua `description`: `q=experience` ra 0/24);
  - `slug` = `?? productId`; `thumbnailUrl` = `?? ''`; `soldCount` = `?? 0`;
  - các field còn lại chép từ `_source`: vắng thì mất key, `null` thì giữ `null`;
  - số qua `jsjson.Normalize`; tiền là **JSON number** (`120000.5`, `99000`).
- `totalEstimate` = `hits.total.value` (bỏ qua `relation`), hoặc `hits.total` nếu là số, `?? 0`. Tối đa 1000. Trang 2 vẫn là tổng của cả truy vấn.
- `facets`:
  - `categories`: `[{categoryId: key, count: doc_count}]`, giữ thứ tự của ES;
  - `priceRanges`: `[{from?, to?, count}]`, bucket đầu **mất key `from`**, bucket cuối mất `to`;
  - `ratings`: `[{from: from ?? 0, count}]`, không có `to`; ES tự sắp `from` tăng dần `[1, 3, 4]`;
  - không có agg thì mảng rỗng;
  - số của ES (`1000000.0`, `2.0E7`) in lại kiểu JS (`1000000`, `20000000`), **không** chép nguyên `RawMessage`.
- `didYouMean`: chỉ xét khi `len(items) < 3`. Lấy entry đầu của `suggest.did_you_mean` có `options`. Nếu `options[0].text !== ToLowerJS(q)` thì lấy text đó; không thì xét entry kế. Mặc định `null` (NB-011).
- `nextCursor` = base64url **không padding** của `JSON.stringify(lastHit.sort)`: `sort` của ES đi qua `jsjson.Normalize` (`38.461403`, `3.68`, epoch ms). Chỉ có khi `len(hits) == limit` và `sort` có mặt; trang vừa đủ vẫn có cursor.
- Lỗi xảy ra trong lúc map (thiếu `_source`, JSON hỏng) là **failure** của breaker ⇒ FTS, vì Nest bọc toàn bộ `searchViaElasticsearch` trong breaker (KS1d Nn §1.1).
- ID-009: `<mark>` bị `json.Marshal` escape. So có cấu trúc vẫn khớp.

**Cursor** (`search.service.ts:210-213, 289-300`; `internal/search/cursor.go`):
- **Giải** khi `cursor` khác rỗng:
  1. base64 lỏng như `Buffer.from(s, 'base64url')` và thay UTF-8 hỏng như Node (`pagination.GiaiBase64URLNode`, `GiaiUTF8Node`);
  2. `jsjson.Normalize`, tương đương `JSON.stringify(JSON.parse(…))`: `1e400` thành `null`, `12345678901234567890` thành `12345678901234567000`, `1.0` thành `1`;
  3. gốc phải là mảng. Không phải mảng hay lỗi ⇒ không có `search_after` (NB-002).
- Mảng bất kỳ đi vào `search_after` nguyên như vậy (NB-010). ES 400 hay 500 sẽ dẫn tới FTS.
- **Mã hoá** như trên.

**Breaker** (`internal/platform/breaker`, S41; opossum 8.5.0, `resilience/resilience.config.ts:19-25,49-52`; KS1d Nn §1.1–1.2, BR-1, BR-2):
- Cấu hình `es-search`:
  - timeout 1500 ms (hằng);
  - `errorThresholdPercentage` 50, so **nghiêm** `>`;
  - `volumeThreshold` 5;
  - cửa sổ 10 000 ms gồm 10 bucket × 1000 ms;
  - `resetTimeout` 30 000 ms;
  - không `errorFilter`, `capacity` vô hạn, không warm-up, không cache/coalesce, không `abortController` (phía Nest).
- Breaker được tạo **lười** ở lần `Do` đầu tiên; pha bucket neo vào lúc tạo.
- Máy trạng thái (port 1:1):

  | # | Luật |
  |---|---|
  | R1 | `fires++` ngay lúc gọi, **kể cả khi OPEN** |
  | R2 | Trạng thái khác CLOSED và không `pendingClose` ⇒ từ chối ngay `Breaker is open` (EOPENBREAKER), `rejects++`, **không** chạy action, **không** tính failure |
  | R3 | Hết 1500 ms ⇒ từ chối `Timed out after 1500ms` (ETIMEDOUT), `timeouts++` **và** `failures++`; kết quả về muộn bị bỏ. Go **huỷ** ctx của lời gọi ES (ID-017); client ES không retry lỗi context |
  | R4 | Lỗi bất kỳ ⇒ `failures++` rồi mới xét mở, và **chỉ xét lúc có failure**: HALF_OPEN ⇒ mở ngay; tổng `fires < 5` ⇒ không mở; `failures/fires·100 > 50` ⇒ mở. Lời gọi làm breaker mở vẫn nhận lỗi gốc, nên vẫn chạy FTS |
  | R5 | Mở: state OPEN, `pendingClose = false`, ghi `openedAt`. Sau 30 s **tự** sang HALF_OPEN (`pendingClose = true`), không cần request. Go xét lười ở lời gọi kế tiếp; nhìn từ phía request thì tương đương |
  | R6 | HALF_OPEN cho **đúng 1 lượt thử**: `pendingClose = false` ngay khi lượt thử bắt đầu, lời gọi đồng thời nhận `Breaker is open`. Thử thành công ⇒ CLOSED; lỗi hay timeout ⇒ OPEN lại với hẹn 30 s **mới**, bỏ qua volume |
  | R7 | Cửa sổ lăn: chỉ số bucket = `(now − createdAt) / 1000`; stats là tổng 10 bucket gần nhất; mỗi `fire` và `failure` rơi vào bucket **tại thời điểm của chính nó**. Một sự kiện sống 9–10 s tuỳ pha |
  | R8 | Stats **không reset** khi mở hay đóng. Sau khi đóng, reject và lượt thử vẫn ở mẫu số (cần khoảng 12 lỗi liên tiếp để mở lại) |
  | R9 | Thành công ⇒ `successes++`; nếu là lượt thử HALF_OPEN ⇒ đóng |

- Thời gian lấy từ `platform/clock`, đồng hồ giả trong test.
- **Oracle** là `breaker-probe.out.txt` (ca S0–S11), chép `breaker-probe.js` vào `scripts/probe/p-breaker.mjs`.
- Không dùng `sony/gobreaker` hay `hystrix-go`: chúng reset số đếm khi đổi trạng thái hoặc đếm theo generation, nên không tái tạo được R1, R7, R8 (KS1d Nn §1.5).
- Log: warn `cb_state {name, from, to}` với `from` đúng (NB-030); `search.fallback_triggered` có thêm `reason ∈ {error, timeout, open}` để truy vết.

**Khi nào chạy FTS** (KS1d Sr C1 sửa): mọi lỗi mà `breaker.Do` trả về:
- ES trả HTTP ≥ 400: 4xx và 500 gửi 1 lượt; 502, 503, 504 gửi 3 lượt;
- lỗi kết nối, sau 3 lượt;
- ES chậm: timeout 1500 ms của breaker luôn đến trước timeout 3000 ms của client;
- breaker OPEN;
- lỗi khi map (TypeError, 200 không phải JSON, thiếu `X-Elastic-Product`).

Input do client tự gây ra được lỗi ES liệt kê ở NB-010; trafficgen không sinh chúng (S48).

**FTS** (`internal/search/store_dynamic.go`, S45; `services/search-fallback.service.ts:31-159`; KS1d Sr §5, C6):
- `toTsQuery(q)` = `TachTuJS(q)`, mỗi token bỏ mọi ký tự không thuộc `ChuHoacSoJS` (V8, không phải `\p{L}\p{N}` của Go), bỏ token rỗng, gắn `:*`, nối bằng ` & `.
  - `rustic-granite, x.y` ⇒ `rusticgranite:* & xy:*`; `sản phẩm` ⇒ `sản:* & phẩm:*`.
  - Rỗng (`...`, `"  "`) ⇒ `emptyResult()`, **không chạy SQL**, nên không thể ra 500.
- SQL cùng dạng Prisma, dựng bằng squirrel:
  ```sql
  SELECT "id", "shop_id", "name", "slug", "thumbnail_url", "sold_count", "min_price", "max_price", "avg_rating", "review_count", "is_flash_sale"
  FROM "catalog"."product_view"
  WHERE "deleted" = 0 AND "status" = 1 AND "search_vector" @@ to_tsquery('simple', $1)
    [AND "category_id" = $n::uuid] [AND "shop_id" = $n::uuid] [AND "is_flash_sale" = $n]
    [AND "min_price" >= $n] [AND "min_price" <= $n] [AND "avg_rating" >= $n]
  ORDER BY ts_rank("search_vector", to_tsquery('simple', $k)) DESC, "id" ASC
  LIMIT $m
  ```
  - `From(pg.IdentQuote("catalog", "product_view"))`.
  - tsquery bind **hai lần**.
  - `category`/`shopId`: bind text rồi `::uuid`, nên chuỗi không phải UUID gây 22P02 ⇒ 500 (NB-009).
  - `isFlashSale`: bind bool.
  - Giá và `rating`: bind text là dạng in ngắn nhất của số JS, như §12.B (Prisma gửi `String(number)`, Postgres suy kiểu `numeric`).
  - `maxPrice` so `min_price` (NB-006).
  - `LIMIT` = `min(limit, 24)`, đi bằng `Suffix("LIMIT ?", …)`.
- Hạn 8 s (S30, mở rộng ID-015).
- Header `// cross-read: catalog.product_view (chủ: catalog/productview)`. Phải qua `L6-sql` và `so-huu-dong`. Chốt "không xanh rỗng": `soStoreDynamicToiThieu` 3 → 4; `soSinkToiThieu` và `soViTriBangToiThieu` nâng bằng số thật.
- **Shape:** `data` theo thứ tự `items, totalEstimate (= len(items)), nextCursor: null, facets: null, didYouMean: null, degraded: true, degradedReason: "search_engine_unavailable", backend: "postgres-fts"`.
  - Item có 11 key `productId, shopId, name, slug (?? id), thumbnailUrl (?? ''), minPrice, maxPrice, avgRating, reviewCount, soldCount, isFlashSale`, **không bao giờ** có `nameHighlight`.
  - Numeric chuyển như `Number(Decimal.toString())`: `strconv.ParseFloat(d.String(), 64)`; NULL hay không hữu hạn ⇒ 0 (`120000.5000` ⇒ `120000.5`, `4.50` ⇒ `4.5`).
- **Integration test:** so dãy id của Go với SQL Prisma nguyên văn (chụp bằng PROBE-PRISMA, `scripts/probe/p-search-fts-sql.mjs`) trên cùng DB, cho các tổ hợp filter. Thêm 22P02 cho `shopId=abc`, dòng giá NULL bị loại (`seed` + `minPrice=0`: 4 dòng, ES 6), `…0205` bị loại khi `maxPrice=120000`, tsquery có dấu ra 0 dòng, và timeout.

**`search_log`** (S46; `services/search-log.service.ts:31-51`; KS1d Sr §6, C5; Pp P8):
- sqlc `db/query/search/search_log.sql`, `-- name: InsertSearchLog :exec`: `INSERT INTO search.search_log (user_id, session_id, query, filters_hash, result_count, source, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`. Không cần `RETURNING`: không quan sát được.
- Giá trị:
  - `user_id`, `session_id` = NULL (NB-014);
  - `query` = `q` nguyên văn. `q.slice(0,200)` không bao giờ cắt, vì `MaxLength(100)` theo code point ≤ 200 đơn vị UTF-16; test khoá 100 × `𝐀`;
  - `result_count` = `len(items)`, không phải `totalEstimate`;
  - `source` = `'search-bar'`;
  - `created_at` = `clock.Now().UTC()` cắt về mili giây, 1:1 với Prisma (partition theo đồng hồ app).
- `filters_hash` = 32 hex đầu của `sha256(JSON.stringify({category, minPrice, maxPrice, rating, sort}))`:
  - key vắng bị bỏ; `category=''` vẫn có mặt (`"category":""`);
  - số in kiểu JS, chuỗi escape kiểu JS (không escape HTML hay U+2028; dùng bộ ghi chuỗi của `pagination`);
  - `shopId`, `isFlashSale`, `cursor`, `limit` không vào hash;
  - vector test: `{"sort":"relevance"}` ⇒ `10825ba9b057c6bd95bbc5cec97e6aa1`.
- **Khi nào ghi:** mọi 200 đi qua service, gồm cache hit, FTS, `emptyResult` và HEAD (NB-013). Không ghi với 400, 429 hay 500. **Bỏ khi mirror** (S2).
- **Cách ghi:** goroutine với `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`. Lỗi thì log warn `Failed to write search_log: <msg>` rồi nuốt. Goroutine được đếm bằng WaitGroup và chờ ở pha drain của `lifecycle` khi shutdown. Hạn 5 s là phần mở rộng của ID-015.
- **Kiểm S2 trong phiên** (KS1d Hd C1 sửa 3):
  - Nếu chưa có partition cho tháng hiện tại: số lỗi `no partition of relation "search_log"` mới trong `docker logs flashsale_postgres` phải **bằng** số response 2xx của Nest trên `/search`. Gấp đôi nghĩa là Go-mirror đã INSERT.
  - Nếu đã có partition: số dòng tăng thêm phải bằng số đó (không agent nào khác bắn `/search`).

**Cache v2** (S51; `search-cache.service.ts:52-58`; KS1d Sr C4, Hd §2.3):
- Không mirror: `search:v2:result:<h>` TTL 60 s, lock `lock:search:v2:result:<h>`.
- `<h>` = 32 hex đầu của `sha256` chuỗi `k=JSON.stringify(v ?? '')`, sắp theo tên và nối bằng `&`, trên **đủ 10 field** `category, cursor, isFlashSale, limit, maxPrice, minPrice, q, rating, shopId, sort` (mặc định `sort`/`limit` đã điền; `''`, vắng và `null` là như nhau). Vector: `q=bronze&limit=3` ⇒ `9bea9796bbaf0939920ab201a8bb6402`.
- Degraded (FTS) không SET, nhưng vẫn GET, lấy lock và nhả lock như Nest.
- Hit trả đúng byte `data` đã lưu. `backend` vẫn là `"elasticsearch"`; chỉ log ghi `cache`.
- Không bao giờ ghi `null`. Mirror: không đọc, không ghi, không lock (S4).

**Differ và proxy** (S36):
```yaml
- match: "GET /api/v1/search"   # 3 segment; /api/v1/search/foo rơi về "*" (Nest 404)
  mode: shadow
```
- Không `volatile`: response không có trường thời gian. Không `unordered`: mọi sort kết thúc bằng `productId asc`, nên thứ tự toàn phần.
- Hai bên cùng ES hay cùng FTS thì tất định (KS1d Sr §11).
- Hai bên **khác nhánh** (breaker riêng từng process, timeout quanh 1,5 s): vẫn là `diff`, không có outcome mới (QĐ4). Xem tay theo `correlationId` (log `search.fallback_triggered`, `cb_state` của hai phía).
  - Phiên có diff loại này thì không đạt. Ghi nguyên nhân vào PR, rồi chạy lại phiên khi ES ổn định.
  - Go-mirror bỏ cache nên gọi breaker ở **mọi** request, trong khi Nest chỉ gọi khi miss (KS1d Hd D1). Khi không có input làm ES lỗi, điều này vô hại.

**Lỗi Nest port nguyên** (sổ §13.2): NB-001, 002, 006–014, 020, 024.

**Golden** (KS1d Hd §4.3, Sr §12):
- VCR, chụp từ Nest sống:
  - 6 sort × trang 1;
  - chuỗi `cursorFrom` cho `relevance`, `rating` (float `3.68`), `newest` (epoch ms), `price_asc`;
  - `q=Seed 1b&limit=5` (trang vừa đủ, trang sau `items: []`);
  - `limit=2` (có `didYouMean`); `đủ biến thể` (`"bike"`);
  - `isFlashSale=false`, `isFlashSale=`;
  - `category` tổ tiên `…0403` (khớp `categoryPath`), `shopId` seed, `minPrice`/`maxPrice`/`rating`, `maxPrice=120000`;
  - `cursor=rac`, cursor là object, zero-hit, `q=experience` (0 highlight), `q=soap` (12/24 highlight), `%E3%80%80` (facet rỗng), `␣␣soap␣␣`;
  - ma trận 400 (các dòng của bảng DTO và mọi ca "lỗi whitelist thắng");
  - HEAD, `/` cuối, Bearer rác.
- Không cần ES: `%FF` ở path; If-None-Match (ID-001).
- Probe `search-offline` (QĐ8), fixture `catalog.product_view WHERE shop_id = '5b1b0000-0000-7000-8000-000000000104'` (`search_vector` là cột GENERATED, tự dựng lại khi nạp):
  - `es: chet`:
    - `q=seed` (6 dòng, `ts_rank` bằng nhau nên xếp theo id);
    - `q=seed&minPrice=0` (4 dòng);
    - `q=seed&maxPrice=120000`;
    - `q=seed&category=<lá>`;
    - `q=sản phẩm` (0 dòng, NB-008);
    - `q=...` (`emptyResult`);
    - `q=seed&limit=100` (trần 24);
    - `q=seed&shopId=abc` (500);
    - `q=seed&isFlashSale=false`;
  - `es: vcr` với response 400 ghi bằng cách gọi **thẳng** ES dev (không qua breaker của Nest): `limit=10001` và cursor `WzFd` (`[1]`), để khoá nhánh ResponseError ⇒ FTS.
- Tuyệt đối không bắn `limit>10000` hay cursor bịa vào Nest sống (S48).

**trafficgen** `search` (chu kỳ 20; `docTrang` dùng lại nguyên; KS1d Hd §5 bỏ nhóm "Lỗi ES ⇒ FTS"):
- trang 1 relevance với `q` từ từ vựng;
- 5 chuỗi nối trang: `limit=7` relevance; `sort=price_asc&limit=9`; `sort=newest&limit=11`; `sort=rating&limit=13`; `sort=sold&limit=5`;
- các sort còn lại lần lượt;
- lọc: category tổ tiên, `shopId`, min/max, `rating=4`;
- `brnze&limit=2`, `isFlashSale=false`, `isFlashSale=`, `seed`, `sản+phẩm`, `cursor=rac`, zero-hit, `limit=100`;
- HEAD, `/` cuối, Bearer rác;
- 400 lần lượt: vắng `q`, `q` lặp, `x=1`, `limit=abc`, `sort=x`, `q[a]`; `%FF` ở path.

`-rps 2 -ips 20`.

**Trình tự và DoD:**
1. Breaker xanh trên bảng S0–S11. Body khớp byte 48/48. Integration FTS và `search_log` xanh. Golden-fixture xanh.
2. Phiên shadow như §12.5: **≥200 match, 0 diff, 0 go_error, ≥150 match 2xx, ≥100 response có `data.items` khác rỗng, ≥30 lượt nối trang bằng `nextCursor` thật**.
   - Không có ngưỡng FTS (QĐ4: trafficgen không làm ES lỗi); nhánh FTS được khoá bằng golden probe và integration test.
3. `_stats` ES đứng yên; `SCAN search:v2:*` = 0; kiểm S2 như trên.
4. PR một dòng cắt route kèm `cutover-log`. Sau cắt, Go INSERT `search_log`; partition vẫn do cron của Nest tạo (S49).

**Ghi chú sau plan 1d.2** (code đã chạy trên cây thực nghiệm; bằng chứng ở mục "Quyết định khi soạn" của từng task trong `docs/superpowers/plans/2026-09-30-sp1d2-search.md`). Chỗ nào dưới đây khác chữ phía trên thì theo ghi chú này:
- **Breaker:** HALF_OPEN chuyển bằng hẹn giờ `time.AfterFunc(ThoiGianMo)` như `_startTimer` của opossum (R5 cho phép xét lười; hẹn giờ cho log `cb_state` đúng giờ và khớp oracle). Bucket tính theo thời gian đã trôi cộng dồn, bỏ bước lùi của đồng hồ tường (bằng `(now − createdAt)/1000` của R7 khi đồng hồ không lùi). Log `cb_state` giữ mức của Nest: warn khi sang OPEN, info khi sang HALF_OPEN hay CLOSED; `from` luôn đúng (NB-030). `fn` panic là failure (Nest tính TypeError trong action là failure rồi chạy FTS, oracle S11). Đồng hồ giả của test là `testing/synctest`.
- **DTO:** `docTimKiem(q jsquery.Query) (timKiemDTO, error)`, lỗi là lỗi 400 của `jsquery` như `docSuggest`; field của `timKiemDTO` viết hoa (`Q`, `Category`, …, `ShopID`), field tuỳ chọn là con trỏ.
- **FTS:** numeric quét vào `pgtype.Numeric` rồi `Float64Value` (NULL, NaN, vô hạn ⇒ 0); giá và `rating` bind `String(n)` của JS (dạng mũ khi ≥ 1e21); `category`/`shopId` bind `?::uuid`; kiểu store riêng `storeFTS`.
- **`search_log` và khoá cache:** chuỗi và số theo `JSON.stringify` bằng `json.Marshal` rồi `jsjson.Normalize`; bộ ghi được chờ ở pha 2 của shutdown, SAU khi HTTP drain xong (`choSauHTTP`).
- **Cache v2:** key `search:v2:result:<h>` là JSON `null` ⇒ 500 (NB-027 mở rộng); JSON hợp lệ mà sai shape ⇒ coi như trượt (ID-019 mở rộng).
- **Map response ES:** ES trả HTTP 200 với kiểu sai ngoài 84 dòng corpus (ví dụ `options` là object có `length` chuỗi) không port ⇒ ID-021.
- **Kiểm S2:** đếm lỗi partition trong log Postgres theo dòng `STATEMENT` cùng pid: câu Prisma `INSERT INTO "search"."search_log"` tính cho Nest, câu sqlc `-- name: InsertSearchLog` tính cho Go (log Postgres dùng chung với `make test-int`).
- **Partition dev (2026-09-30):** cron của Nest tạo `search_log_2026_10` và bỏ `2026_05`, `2026_06`; tháng 9 không có partition.
- **Golden If-None-Match của `/search`:** dòng "Không cần ES: `%FF` ở path; If-None-Match (ID-001)" ở mục **Golden** phía trên sai với If-None-Match. Mục `search-tk-if-none-match` là `es: vcr` (VCR `test/golden/es/search-tk-if-none-match.json`): handler luôn chạy trước khi so ETag (lượt chụp chờ key cache của Nest hết hạn để Nest gọi ES, rồi mới ra 304), còn Go không phát ETag, luôn tính lại và trả 200 như `search-tk-zzqx` (ID-001, `lechCoChuY`), nên replay cần VCR. Trong dòng đó, chỉ `%FF` ở path là không cần ES (ngoài dòng đó, các mục 400 và `//` cũng không khai `es`).

### 13.6 Hoãn và việc mang theo

- **Cron của `search`** ở lại Nest tới SP4 (§14):
  - partition hằng tháng (`search-log-partition.service.ts:25`);
  - làm mới popular 02:00 ICT (`search-popular.service.ts:42`).
  Tắt Nest trước khi port thì INSERT của Go lỗi từ tháng kế tiếp, và `suggestions` gần như luôn rỗng.
- **Sửa lỗi trong `docs/nest-bugs.md`** sau cutover (Rổ 2), ưu tiên NB-010 (DoS), NB-012 (HTML không escape) và NB-015 (partition).
- **Shadow ở môi trường có replica** (S47, §14): chưa thiết kế.
- **`sample` cho `/search`** nếu đo tải ES ở prod thấy cần. Máy đã có từ 1c.2.
- **Chưa chụp sống:** 429 TokenBucket của suggest (cần 301 request), khoá bằng unit test theo mẫu golden 429 của popular (KS1d Hd §4.2 ý 7). 429 của `/search` đã chụp sống bằng `special: tb-het` (plan 1d.2 Task 7: `search-tk-429`, `search-tk-head-429`; 60 GET `q` zero-hit mỗi XFF, an toàn với S48).
- **Không làm:** outcome `skip_backend`, cờ `-max-skip-backend-pct`, header chẩn đoán trên bản mirror (QĐ4); `singleflight` cho popular (NB-016).
- **Tier `auth` của TokenBucket** (search 120 + 2/s) chưa dùng. TokenBucket của login và checkout (SP2, SP4) dùng lại `platform/ratelimit`.
- **Timeout Redis** (§11.7) vẫn hoãn.
- **ID-020** áp cả cho các route đã cắt ở 1a–1c; đăng ký hồi tố (quyết định 4 của controller).

### 13.7 Quyết định của controller theo uỷ quyền của chủ dự án (2026-09-29)

Chủ dự án giao controller tự soát thiết kế và chạy tới hết plan ("không cần gửi tôi"). Bốn điểm bản nháp nêu được chốt như sau:
1. **P6 ở 1d.1** (S39, S43): AccessLog của Go đã ghi `q` từ lát 1a (KS1d Nn §4.3).
2. **Hạ chữ sinh từ V8** (S37): cùng script sinh map hạ chữ, tập `Cased`/`Case_Ignorable` và cài luật Final_Sigma ⇒ lệch 0; bỏ mã sai khác hạ chữ. Đúng tinh thần QĐ5 là "khớp tuyệt đối".
3. **Nhánh `null` trong key Redis được port** (NB-027), theo QĐ6; chỉ JSON sai shape khác thuộc ngoại lệ (ID-019).
4. **ID-020 (GET có thân) đăng ký hồi tố**, không mô phỏng body-parser.

## 14. Chưa xác minh, và lát sẽ xử lý

| Điều chưa biết | Lát | Cách xử lý |
|---|---|---|
| `/health/ready` của Nest khi phụ thuộc sập | 1a | probe §7.7 |
| Nest xử lý HEAD, `/x/`, `//x` trên process thật | 1a (tree), 1b | **Đã probe (KS1b):** HEAD 200 thân rỗng; một `/` cuối khớp; segment rỗng → 404 `Cannot GET …`; khoá bằng golden từng route |
| Trình duyệt có thực sự gửi `If-None-Match` không | 1a | đếm `skip_304` (phải bằng 0 nhờ P4) và golden 304 |
| chi có backtrack từ `tree` sang `{id}` không | 1b | **Đã xác minh (KS1b):** có backtrack, `/categories/tree/breadcrumb` ra 500 ở cả hai phía; khoá bằng golden |
| Thời gian rebuild `product_view` (khoảng 50.000 dòng, một request đồng bộ) | 1b.2 | **Đã đo:** `179,6 s` (lượt lúc soạn plan) và `354,4 s` (lượt của PR 1b.2), cả hai `rebuilt=50005 failed=0`. Client dùng timeout dài: `scripts/rebuild-product-view.sh` mặc định `REBUILD_TIMEOUT=1800` |
| Thứ tự `skus` khi plan của PG đổi (dữ liệu lớn, SKU `status` lẫn lộn); tie `position` của `attribute_values` trong cùng một attribute | 1b.2 | **Đã xác minh:** integration test so với SQL nguyên văn của Prisma trên cùng DB, dưới ba plan (mặc định, sau `ANALYZE`, ép index) — `TestStore_ThuTuSkus_KhopCauPrismaNguyenVan` và `TestStore_TieViTri_KhopCauPrismaNguyenVan` (`internal/catalog/product/store_integration_test.go`) |
| Topology và collation của PG prod | 1b | ghi vào `cutover-log` khi có môi trường prod. Đã biết: Postgres dev chạy Alpine/musl, CI chạy Debian/glibc, và hai bên xếp `en_US.utf8` khác nhau. Shadow so Nest với Go trên **cùng** một DB nên không bị ảnh hưởng |
| EXPLAIN partial index qua PgBouncer | 1c.2 | **Đã probe (KS1c):** bind và literal cho cùng plan qua cổng 5432 và 6432; khoá bằng test EXPLAIN chính câu `ToSql()` của Go (§12.B) |
| Tải mirror lên PgBouncer | 1c.2 | đo ba bước trước khi shadow `/products`, ngưỡng bật `sample` ở §12.B |
| Review có dữ liệu thật: shape item, `nextCursor` khác null qua HTTP | 1c.1 | seed §12.1 rồi chụp golden; KS1c mới thấy shape qua PROBE-PRISMA |
| Unicode của V8 và Go (`toLowerCase`, `\s`) | 1d | **Đã khảo sát (KS1d Sg §7, C5 sửa):** S37 — lớp ký tự và hạ chữ đều sinh từ V8 |
| Half-open của opossum, định dạng bucket ES | 1d | **Đã probe (KS1d):** máy trạng thái R1–R9 (Nn §1.2, `breaker-probe.out.txt`); facets ở Sr §4. Khoá bằng test bảng S0–S11 và golden VCR |
| Cron partition `search_log` (`search-log-partition.service.ts:25-52`) khi tắt Nest. `L6-sql` cấm DDL trong `store_dynamic.go`, trái spec gốc §7.1 điều kiện 3 | SP4 | Chọn nơi đặt: job `platform/jobs` với DDL hằng kèm ngoại lệ có lý do, hoặc hàm PL/pgSQL qua migration. Port trước khi tắt Nest; tới lúc đó Nest giữ cron (S49, NB-015) |
| Cron làm mới popular 02:00 ICT (`search-popular.service.ts:42`) | SP4 | Port vào `platform/jobs` trước khi tắt Nest. Không có nó, v1 chỉ được `/popular` làm mới (NB-021) |
| Shadow suggest/search ở môi trường có replica (prod `replicas=1`, không đặt `preference`) | trước shadow prod | Tie-order top-5 và score có thể lệch giữa primary và replica (KS1d Sg Q6, R4; Sr §4). Phía Nest không đổi được `preference`. Chọn: `replicas=0` trong phiên, hoặc cắt dựa vào golden + phiên dev (S47) |
| DoS breaker bằng input ẩn danh | sau cutover (Rổ 2) | NB-010. Sửa bằng `@Max`, kiểm cursor, hoặc `errorFilter` bỏ qua 4xx do input: đều là đổi hợp đồng. Trong lúc chờ, chặn ở ingress nếu cần (S48) |
| Cron partition trên dev có chạy đúng quanh 2026-09-30T18:00Z không (trễ theo suspend; qua 00:00Z thì tạo `2026_11`) | 1d.1 | Kiểm `pg_inherits` trước mỗi lượt chụp và mỗi phiên. Có `2026_10` thì popular/suggestions có dữ liệu, và S2 kiểm bằng số dòng thay vì log lỗi PG |
| TimeZone phiên của pool Go và PgBouncer prod (cửa sổ 7 ngày của popular) | 1d.1 (dev), prod | `pg.SelfTest` kiểm `TimeZone` là `UTC` hoặc `Etc/UTC`; ghi TimeZone prod vào `cutover-log` (NB-019) |
| Tải mirror lên ES prod (Go bỏ cache nên ES nhận mọi request mirror) | trước shadow prod | Đo như 1c.2; bật `sample` nếu cần |
| Độ trễ ES prod gần 1,5 s (breaker) và 3–4 s (ID-018) | prod | Theo dõi p99; xem lại ID-018 |
| Nâng Node/ICU (Unicode) | khi nâng | Sinh lại `unicode_v8.go` (lớp ký tự + bảng hạ chữ) bằng `scripts/probe/p-js-unicode.mjs`, chạy corpus |
| Test ES thật không có trong CI | 1d | Mỗi PR của lát dán kết quả `make test-int` chạy local có ES; skip phải báo to |

## 15. Sửa spec gốc (cùng commit với spec này)

- **§4.3:** dòng `trust proxy = 1` đổi từ `middleware.RealIP` sang `httpx.ClientIP` (phần tử phải nhất của XFF), kèm lý do.
- **§6.2:** "GET/HEAD: idempotent, mirror an toàn" được chú thích: mirror chỉ an toàn khi Go tắt tác dụng phụ theo dấu mirror (spec SP1 §4).
- **§6.4:** thêm nguồn traffic thứ 4: `test/shadow/trafficgen` trong repo Go (S7).
- **§6.5:** thêm nguy cơ #8: GET có tác dụng phụ (RateLimit, TokenBucket, `search_log`, cache search dùng chung).
- **§9, dòng SP1:** DoD ghi rõ traffic tổng hợp được tính (S7), và trỏ về spec này.
