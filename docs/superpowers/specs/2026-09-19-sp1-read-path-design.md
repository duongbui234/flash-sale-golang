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
| 7 | `GET /products/:productId/reviews` | public | 1c | `store_dynamic` (§7.1 điều kiện 1) |
| 8 | `GET /products` | JWT | 1c | `store_dynamic` (§7.1 điều kiện 1, 2, 4) |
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
| S4 | Cache search: khi shadow, Go bỏ qua cache (không đọc, không ghi, không lock); sau khi cắt, dùng namespace key **v2** | chủ dự án | KS-R3 |
| S5 | Khi shadow, proxy gỡ `If-None-Match`/`If-Modified-Since`; Go không phát ETag (sai khác đăng ký); differ loại cặp 304 làm lưới an toàn | chủ dự án | KS-R5 |
| S6 | Thứ tự không xác định: phát SQL **cùng dạng Prisma**; differ so **multiset** cho descendants, popular, images; `skus` của detail so **đúng thứ tự** | chủ dự án | KS-R13 |
| S7 | Traffic tổng hợp từ script trong repo Go **được tính** vào ngưỡng ≥200 | chủ dự án | KS-R11 |
| S8 | Proxy đứng sau ingress, **trong suốt với XFF**; Go lấy IP = phần tử **phải nhất** của XFF | chủ dự án | KS-R4 |
| S9 | Chia 4 lát dọc 1a→1d | chủ dự án | §3 |
| S10 | Dấu mirror mang **bí mật bắt buộc** `SHADOW_MIRROR_SECRET` ở cả proxy lẫn Go | chủ dự án | §4 |
| S11 | Override sqlc `timestamp` → `time.Time` / `*time.Time`; luật 10 nâng lên 6 override | chủ dự án | §9.3 |
| S12 | Field hay đổi → outcome `diff_volatile`, **không** đọc lại Nest | chủ dự án | §11 |
| S13 | HEAD dùng rule GET ở proxy, và `middleware.GetHead` ở Go | mặc định | KS-R6 |
| S14 | Cursor popular/price quét toàn bảng: port nguyên; tối ưu keyset sau cutover, kèm property test | mặc định | KS-R8 |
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
| **1c** | reviews → `/products` | gói `jsquery`, ma trận `msg[0]`, `store_dynamic` + squirrel + allowlist sort, analyzer `Sprintf` (ADR-004 §8.3), port cursor Prisma, EXPLAIN partial index |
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
| 0 | `ErrorHandler` của reverse proxy phía **Nest** chạy (client huỷ, Nest sập, từ chối kết nối). Không có response Nest để so, nên proxy **không mirror**; client vẫn nhận 502 của `ErrorHandler` như trước. Dòng kết quả ghi `nestStatus: 502`, `goStatus: 0` và `diffs: ["nest: <lỗi>"]`. Luật này đứng trước `go_error` vì không có bản mirror nào; khi leg Nest thành công thì `go_error` vẫn là luật đầu tiên | `skip_nest_error` | không (report hiện riêng) |
| 1 | `ErrorHandler` của reverse proxy phía Go chạy (lỗi transport, timeout), **hoặc** hết `mirrorTimeout` khi Go đang gửi dở thân (lúc đó `ReverseProxy` không gọi `ErrorHandler`, chỉ để lại thân cụt). Dòng kết quả ghi `goStatus: 0` và `diffs: ["go: <lỗi>"]` | `go_error` | có, **như một diff** |
| 2 | Nest hoặc Go trả 429 | `skip_429` | không |
| 3 | Nest trả 304 | `skip_304` | không |
| 4 | Không có diff | `match` | có |
| 5 | Có diff, và mọi đường diff thuộc danh sách `volatile` của rule (từ 1b) | `diff_volatile` | báo riêng |
| 6 | Còn lại | `diff` | có |

Ignore list (`docs/ignore-list.md`) vẫn **rỗng**.

### 6.3 Báo cáo

`test/shadow/report` (package `main`) đọc `results.jsonl` và in bảng Markdown theo rule, gồm các cột: tổng, match, diff, diff_volatile, skip_429, skip_304, skip_nest_error, go_error. Cột skip_nest_error hiện riêng để thấy phiên có bao nhiêu request Nest lỗi, nhưng **không** tính vào ngưỡng.

Cờ dòng lệnh:
- `-since <RFC3339>`: chỉ đếm một phiên.
- `-require "<rule>" -min 200`: exit 1 nếu `match < 200`, hoặc `diff + go_error > 0`.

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
  - `dump-fixture.sh` sinh `INSERT` bằng một câu SELECT chỉ đọc: `format('INSERT INTO … SELECT … FROM json_populate_record(NULL::…, %L);', row_to_json(t))`. Câu này bỏ cột GENERATED (`is_generated='NEVER'`) và giữ nguyên mili giây cùng literal số. Kết quả được bọc bằng `ALTER TABLE … DISABLE/ENABLE TRIGGER ALL`.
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

## 12. Lát 1c: `store_dynamic` (phạm vi và quyết định)

**Route**, theo thứ tự cắt: reviews → `/products`.

**Nền mới:**
- **`internal/platform/jsquery`:** decode query theo ngữ nghĩa Express `simple` (`node:querystring`), và ép kiểu như class-transformer (KS-R9):
  - Key lặp thành mảng, và mọi field DTO gặp mảng thì 400.
  - `a[b]` giữ nguyên thành một key.
  - `;` giữ nguyên.
  - `%` hỏng được giữ nguyên.
  - `Number()`: `''` thành 0, `'0x10'` thành 16, `'1e1'` thành 10, `' 5'` thành 5, `Infinity`.
  - `Boolean()`: `'false'` và `'0'` thành `true`, `''` thành `false`.
  - Lọc `prototype`/`constructor`/`__proto__` (`stripProtoKeys`).
- **Ma trận `msg[0]`**, chụp golden cho từng route. Thứ tự: lỗi whitelist trước; field lớp con trước field kế thừa; trong một field, decorator viết dưới báo trước. **Lỗi query thắng lỗi `ParseUUIDPipe` của path.**
- **`store_dynamic.go`**, theo spec gốc §7.6: squirrel chỉ ở file này, `sortAllowlist` cho mỗi endpoint, `identQuote()`, và **analyzer `Sprintf`-SQL** trong `test/arch` (ADR-004 §8.3), xong trước SQL dựng động đầu tiên.
- **Port nguyên cursor của Prisma** (KS-R8):
  - recent: keyset qua subselect với `LIMIT n+1 OFFSET 1`.
  - popular/price: điều kiện tập cha có xét NULL, không LIMIT, rồi `findIndex`/slice trong bộ nhớ.
  - reviews: keyset trên giá trị **hiện tại** của dòng cursor, cột cuối dùng `<=`, kèm `OFFSET 1`.
  - Không có mệnh đề `NULLS`.
  - Đủ 5 ca biên trong khảo sát, mỗi ca một golden.
- **EXPLAIN** các biến thể dùng partial `idx_pv_flash` qua `QueryExecModeCacheDescribe` + PgBouncer (spec gốc §7.1 điều kiện 2).

**Quyết định đã chốt:**
- Quét toàn bảng ở trang ≥2 của popular/price được port nguyên (S14).
- Đo tải mirror lên PgBouncer **trước** khi shadow `/products`. Nếu không chịu nổi, thêm trường `sample: <0..1>` cho rule trong `routes.yaml` (proxy mirror theo tỉ lệ), và ngưỡng ≥200 tính trên số đã mirror.
- `/products` liệt kê **25 cột tường minh**, không lấy `search_vector`. Decimal là chuỗi đã cắt số 0 cuối (shopspring `.String()`). jsonb (`skuAttributes`, `images` của review) được decode rồi encode lại theo ngữ nghĩa JS. `helpfulCount` là số.

## 13. Lát 1d: search (phạm vi và quyết định)

**Route**, theo thứ tự cắt: suggest → popular → search.

**Nền mới:**
- **Client ES** cấu hình như Nest: MaxRetries 2, RequestTimeout 3000 (`elasticsearch-client.provider.ts:14-21`). Chỉ đọc alias `products`.
- **Breaker port đúng tham số opossum:** timeout 1500, ngưỡng lỗi 50%, volume 5, cửa sổ 10s, reset 30s, không `errorFilter` (KS-R17). Breaker chạy theo từng process, nên Nest và Go có thể lệch nhau về `degraded`/`backend`. Cách phân loại các diff này được chốt trong addendum 1d.
- **TokenBucket:** dùng lại **nguyên file** `token-bucket.lua`, load theo SHA. Fail-open chỉ khi lỗi chứa `ECONNREFUSED`, `Connection is closed` hoặc `READONLY`; lỗi khác trả 500. Bỏ qua khi mirror.
- **`search_log`:**
  - bỏ INSERT khi mirror (S2);
  - `user_id` và `session_id` luôn NULL;
  - INSERT kiểu fire-and-forget, lỗi thì nuốt và log. Nest nuốt lỗi y như vậy; DB dev hiện thiếu partition tháng 9.
- **Cache:** shadow thì bỏ qua (S4); sau khi cắt, dùng namespace v2 (ví dụ `search:v2:result:<h>`), **không bao giờ** ghi `null`.
- **P6:** mở rộng `MaskDeep` sang struct, hoặc cấm log giá trị có cấu trúc. Làm **trước** log đầu tiên có `q`.

**Hợp đồng đặc thù:**
- Tiền trong `/search` là **JSON number**.
- `nameHighlight` và các field chép từ `_source` có thể **khuyết key**.
- `totalEstimate` bị chặn trên ở 1000.
- Nhánh FTS có shape riêng (khảo sát §3).
- Golden cho mapping ES/FTS chụp trên dữ liệu đóng băng.

**Xung đột đã biết, giải trong addendum 1d:** khảo sát xếp suggest trước popular vì Go-suggest sẽ đọc key popular do Nest ghi. Với namespace v2 (S4), Go-suggest không còn đọc key đó nữa, nên thứ tự và nguồn danh sách popular cho suggest phải thiết kế lại.

**Điều kiện vào:** chủ dự án bật container Elasticsearch dev. Chạy seed → rebuild `product_view` → reindex.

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
| EXPLAIN partial index qua PgBouncer | 1c | §12 |
| Tải mirror lên PgBouncer | 1c | đo trước khi shadow `/products` |
| Unicode của V8 và Go (`toLowerCase`, `\s`) | 1d | golden với chuỗi đặc biệt |
| Half-open của opossum, định dạng bucket ES | 1d | probe riêng trong addendum |

## 15. Sửa spec gốc (cùng commit với spec này)

- **§4.3:** dòng `trust proxy = 1` đổi từ `middleware.RealIP` sang `httpx.ClientIP` (phần tử phải nhất của XFF), kèm lý do.
- **§6.2:** "GET/HEAD: idempotent, mirror an toàn" được chú thích: mirror chỉ an toàn khi Go tắt tác dụng phụ theo dấu mirror (spec SP1 §4).
- **§6.4:** thêm nguồn traffic thứ 4: `test/shadow/trafficgen` trong repo Go (S7).
- **§6.5:** thêm nguy cơ #8: GET có tác dụng phụ (RateLimit, TokenBucket, `search_log`, cache search dùng chung).
- **§9, dòng SP1:** DoD ghi rõ traffic tổng hợp được tính (S7), và trỏ về spec này.
