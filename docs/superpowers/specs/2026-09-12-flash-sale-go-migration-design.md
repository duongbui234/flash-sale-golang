# Flash Sale — Thiết kế migrate backend NestJS → Go

- **Ngày**: 2026-09-12
- **Trạng thái**: SP0 đến SP5 đã xong và cắt trên dev; SP6 là sub-project cuối ([spec SP6](2026-12-30-sp6-tat-nest-design.md)). Chỗ nào spec của một SP khác bản này thì theo spec của SP đó. Đang cắt tới đâu: `routes.yaml` và `docs/cutover-log.md`
- **Repo nguồn**: `/home/ddevtk/code/flash-sale` (NestJS + Prisma)
- **Repo đích**: `/home/ddevtk/code/flash-sale-golang` (Go)

---

## 0. Tóm tắt

Viết lại toàn bộ backend NestJS của hệ thống flash-sale sang Go, **giữ nguyên frontend Next.js không sửa một dòng**. Hợp đồng API được đóng băng ở mức giá trị từng field; kiến trúc bên trong viết lại theo idiom Go. Cutover theo kiểu **strangler**: Go và NestJS chạy song song trên **cùng một** PostgreSQL / Redis / RabbitMQ đằng sau một reverse proxy tự viết, cắt từng route một, rollback bằng cách sửa một dòng cấu hình.

Quy mô nguồn: **27 module, 38 controller, 142 endpoint, 44 model Prisma trên 6 schema Postgres, ~40k LOC** (chưa tính code sinh tự động), 24 migration active.

---

## 1. Bối cảnh & mục tiêu

Hai mục tiêu đồng thời, không đánh đổi nhau:

1. **Thay thế production 1:1** — Go phải phục vụ đúng 142 endpoint với cùng hành vi, cùng hợp đồng, để frontend không phải sửa.
2. **Học Go và kiến trúc backend hiệu năng cao** — hợp đồng cố định chính là bộ test acceptance, nhờ đó bên trong được tự do thử nghiệm.

Hai mục tiêu này tương hỗ: có oracle khách quan (hợp đồng) thì việc thử nghiệm kiến trúc mới an toàn.

---

## 2. Ràng buộc

| # | Ràng buộc | Hệ quả |
|---|---|---|
| R1 | Frontend không sửa | Go phải khớp envelope, cookie, CSRF, Socket.IO, định dạng cursor, định dạng tiền, định dạng thời gian |
| R2 | Cùng một database | Prisma giữ quyền sở hữu DDL suốt cửa sổ migrate; Go chỉ query |
| R3 | Cùng Redis / RabbitMQ | Key format và topology phải trùng khớp tuyệt đối |
| R4 | Chưa deploy production, nhưng làm đúng quy trình production | Strangler + shadow traffic + contract test, dù traffic là tự sinh |
| R5 | Tự viết lớp Engine.IO/Socket.IO | Đây là sub-project rủi ro cao nhất, cần spike sớm |

---

## 3. Sổ quyết định

| # | Quyết định | Lý do chốt | Phương án loại bỏ |
|---|---|---|---|
| D1 | Mục tiêu: 1:1 production + học Go | Người dùng chốt | Chỉ tối ưu hot path; bước đệm microservices |
| D2 | Cutover: strangler + shadow + contract test | Tập đúng quy trình production | Big-bang |
| D3 | Kiến trúc: idiomatic Go, giữ ranh giới domain, `handler → service → store`, wiring tường minh | Học Go thật, đối chiếu contract vẫn dễ | Port sát NestJS (fx + guard giả); Clean/Hexagonal nghiêm ngặt |
| D4 | Realtime: **tự viết** lớp Engine.IO/Socket.IO tối thiểu | Giá trị học cao; kiểm soát hoàn toàn | Thư viện Go Socket.IO; giữ NestJS làm gateway; sửa FE sang WS thuần |
| D5 | Data layer: **hybrid sqlc + pgx** trên một `pgxpool` | Xem §3.1 | GORM; ent; pgx thuần toàn bộ |
| D6 | Thứ tự: **contract-first, rủi ro tăng dần** + spike Socket.IO sớm trong SP0 | Shadow diff chỉ an toàn với GET nên làm read path trước; nhưng không để rủi ro lớn nhất tới cuối | Risk-first; bounded-context theo dependency |
| D7 | Một binary, worker/cron in-process, leader election bằng advisory lock | Trùng topology hiện tại ⇒ shadow diff so sánh được tương đương | Tách api/worker ngay |
| D8 | Router: `chi` v5 | Tương thích `net/http` thuần | Gin, Echo, Fiber |
| D9 | Envelope do handler ghi, không phải middleware bọc | Go không bọc được mà không buffer cả body | Middleware bọc response |
| D10 | Proxy strangler: **tự viết bằng Go** | nginx/Traefik mirror nhưng **vứt response**, không diff được | nginx `mirror`; Traefik mirroring |
| D11 | Mutation: **parallel replay** (reset DB + so response *và* dump DB), không shadow | Mirror mutation = chạy hai lần = tác dụng phụ kép | Shadow mutation |
| D12 | So sánh: **cấu trúc + lá tuyệt đối**, không byte thô | Thứ tự key JSON khác nhau là đương nhiên và vô hại | Byte-exact |
| D13 | `platform/jobs` dùng **`hibiken/asynq`** | Gần BullMQ nhất về chức năng; tự viết sẽ lặp pattern đã học ở flash-sale | Tự viết trên Redis ZSET; RabbitMQ delayed exchange |
| D14 | `@flash-sale/shared-types`: **giữ viết tay** + golden test đối chiếu từ Go | Cả hai backend phải khớp cùng package suốt cửa sổ migrate | Sinh TS từ OpenAPI của Go (để sau cutover) |
| D15 | **Không port 863 unit test**; đọc như spec, viết lại ở tầng integration/unit | Chúng assert trên mock Prisma ⇒ pass cả với bản port sai SQL | Port 1:1 |

### 3.1 Cơ sở chọn D5 (hybrid sqlc + pgx)

Chấm điểm 4 phương án trên 9 tiêu chí, dựa trên khảo sát code thật:

| Tiêu chí | sqlc+pgx | GORM | ent | pgx thuần |
|---|:--:|:--:|:--:|:--:|
| C1 Trung thực hợp đồng | 4 | 2 | 2 | 5 |
| C2 Kiểm soát hot path | 5 | 2 | 2 | 5 |
| C3 Query động | 2 | 4 | 4 | 3 |
| C4 Transaction & lock | 5 | 4 | 3 | 5 |
| C5 Ma sát sở hữu schema | 4 | 2 | 1 | 5 |
| C6 Giá trị học | 5 | 2 | 2 | 5 |
| C7 Công sức | 3 | 4 | 3 | 2 |
| C8 An toàn refactor | 4 | 2 | 3 | 1 |
| C9 Độ chín | 4 | 3 | 2 | 5 |
| **Tổng** | **36** | 25 | 22 | **36** |

Bốn dữ kiện quyết định:

1. **Chỉ 42/142 endpoint** có SQL shape thay đổi lúc runtime (100 endpoint shape cố định). Trong 42 đó: 19 dựng WHERE/ORDER BY động, 8 `UPDATE SET` động, 3 IN-list biến thiên, 2 chọn giữa hai query theo path param. ⇒ Điểm yếu C3 của SQL viết tay bị đóng khung ở ~30% bề mặt.
2. **Codebase đã escape khỏi Prisma 63 lần trong 21 file.** Correctness nằm ở `UPDATE ... WHERE guard RETURNING`, `FOR UPDATE SKIP LOCKED`, `pg_try_advisory_xact_lock`, `ON CONFLICT DO NOTHING RETURNING`, SELECT 6-LATERAL — ORM không giúp gì ở đúng những chỗ này.
3. **ent gãy cứng**: 5 composite PK (`processed_events`, `idempotency_keys`, `notification_preferences`, `search_log`, `category_closures`); ent chỉ hỗ trợ composite PK cho edge schema 2 cột ⇒ 4/5 bảng không mô hình hoá được. `entimport` không được maintain từ 2023-05.
4. **GORM gãy cứng**: (a) `NamingStrategy.TablePrefix` global per `*gorm.DB`, `gorm.Session` không override được ⇒ 6 `*gorm.DB` không share được một `*sql.Tx`, mà checkout ghi một transaction xuyên 4 schema / 9 bảng; (b) zero-value skipping trên schema mà `deleted = 0`, `status = 1`, `isSelected = false`, `usage_limit = 0` đều là predicate load-bearing.

Hai đánh giá độc lập (một bảo vệ sqlc, một bảo vệ pgx thuần) hội tụ về cùng kết luận: **sqlc sinh ~230 query shape cố định trên cùng `pgxpool` mà pgx dùng cho 42 endpoint động** — giữ mọi điểm 5, biến C7=2/C8=1 thành 4.

---

## 4. Kiến trúc

### 4.1 Layout

**Quyết định và luật đặt file đầy đủ ở [ADR-004](../../adr/004-bo-cuc-thu-muc.md)** ("L2+": bounded context, ranh giới do máy ép). ADR đó thay cây thư mục bản đầu của mục này (27 module xếp phẳng). Tóm tắt:

```
flash-sale-golang/
├── cmd/
│   ├── api/{main.go, wire.go, wire_<ctx>.go, router_test.go}   # boot + wiring tường minh
│   └── shadowproxy/main.go                                     # proxy strangler
├── internal/
│   ├── platform/            # TẦNG 0 — hạ tầng dùng chung, KHÔNG có route HTTP, không import context
│   │   ├── config/ httpx/ clock/ middleware/ authn/ pg/ redis/ mq/ es/ log/ obs/ lifecycle/
│   │   ├── platformdb/      # sqlc của platform (← db/gen)
│   │   └── authz/ jobs/ cron/ outbox/ … (tạo khi SP cần)
│   ├── events/              # package LÁ: exchange, routing key, payload
│   ├── <ctx>/               # thư mục gom nhóm theo bounded context (khớp schema DB), KHÔNG có file .go
│   │   ├── internal/<ctx>db/  # sqlc riêng của context — compiler chặn context khác import
│   │   └── <module>/        # module.go handler.go service.go store.go [store_dynamic.go] dto.go
│   └── health/ proxy/       # SP0
├── db/{schema.sql, ownership.yaml, query/<ctx>/<module>.sql}
├── test/{arch,contract,golden,integration,shadow}/            # test/arch ép luật phụ thuộc
├── spike/                   # Go module RIÊNG, ngoài ./...
└── go.mod Makefile routes.yaml sqlc.yaml
```

Context: `iam`, `catalog`, `marketing`, `trading`, `flashsale`, `search`, `notification`, `featureflag`, `upload`. Context chỉ có một module thì module nằm thẳng ở `internal/<x>/`. `store.go` bọc sqlc; `store_dynamic.go` là pgx viết tay, chỉ có khi gặp một trong bốn điều kiện §7.1. Hai file đặt cạnh nhau để ranh giới static/động luôn nhìn thấy được.

### 4.2 Wiring

Mỗi module lộ ra đúng ba thứ:

```go
// internal/catalog/product/module.go
type shops interface { // khai ở phía DÙNG, không export, chỉ gồm method cần
	Get(ctx context.Context, id uuid.UUID) (shop.Shop, error)
}
type Deps struct { Pool *pgxpool.Pool; Shops shops /* ... */ }
func New(d Deps) *Module
func (m *Module) Mount(r chi.Router) // route + middleware per-route khai báo tại đây, ĐƯỜNG DẪN ĐẦY ĐỦ
```

- `cmd/api/wire.go` dựng platform; `cmd/api/wire_<ctx>.go` dựng module của từng context rồi `Mount`. Không DI container, không reflection. Route và guard của một endpoint nằm cùng một chỗ.
- `Mount` đăng ký **đường dẫn đầy đủ**, không bao giờ `r.Route("<tiền tố>")` trên tiền tố mà module khác cũng dùng: chi panic khi hai module cùng `r.Route("/shops")` (ADR-004).
- Phụ thuộc chéo module khai bằng interface nhỏ ở phía dùng; constructor trả kiểu concrete. Import chéo module phải có trong allowlist của `test/arch`.

### 4.3 Ánh xạ pipeline NestJS → Go

| NestJS | Go |
|---|---|
| `trust proxy = 1` | `httpx.ClientIP` — phần tử **phải nhất** của XFF. **Không** dùng `middleware.RealIP` của chi: nó ưu tiên `True-Client-IP`/`X-Real-IP` rồi lấy phần tử trái nhất, nên vừa lệch Nest vừa giả mạo được (sửa ở [spec SP1 §7.2](2026-09-19-sp1-read-path-design.md)) |
| `swaggerHelmet` /api/docs + `apiHelmet` | `middleware.SecurityHeaders` hai biến thể theo prefix |
| `cookieParser()` | không có bước toàn cục; đọc cookie tại chỗ dùng bằng `httpx.DocCookie` (cookie@0.7.2 + cookie-parser 1.4.7: cookie đầu thắng, `decodeURIComponent` khi có `%`, không lọc byte lạ như `net/http`; [spec SP2](2026-10-05-sp2-auth-design.md) §5.2) |
| CORS `origin: FRONTEND_URL, credentials: true` | `middleware.CORS` |
| `CorrelationIdMiddleware` | `middleware.CorrelationID` → `context.Context` (thay `AsyncLocalStorage`) |
| `DrainTrackerMiddleware` | `lifecycle.Drain` |
| `HttpMetricsMiddleware` | `obs.HTTPMetrics` |
| `ValidationPipe{whitelist, forbidNonWhitelisted, transform}` | query: `platform/jsquery`; thân request: `platform/jsbody` (body-parser của Express, thông điệp V8) + schema thân của `platform/jsquery` ([spec SP2](2026-10-05-sp2-auth-design.md) §5.3, A49) — không dùng `httpx.DecodeStrict[T]` cho thân auth (KS2 M4 §6.1) |
| 5 global `APP_GUARD` | middleware chain — **thứ tự xác định bằng probe P1** |
| Guard per-route (Roles/Policies/Ownership/RecentAuth/FeatureFlag) | middleware per-route tại `Mount` |
| `LoggingInterceptor` | `middleware.AccessLog` — 4xx→warn, 5xx→error |
| `TransformInterceptor` | `httpx.WriteOK(w, data, msg)` trong handler |
| `HttpExceptionFilter` `@Catch()` | `middleware.Recover` + error mapper tập trung |

### 4.4 Config & lifecycle

- Config: struct + tag, validate lúc boot, fail-fast. Cùng danh sách biến env ⇒ docker-compose hiện tại dùng lại không sửa.
- Shutdown: port nguyên 3 pha **2s / 20s / 5s** và đúng thứ tự hook (readiness flip → http stop accepting → outbox stop loop → job pause → drain 4 nguồn → đóng pool). Giữ nguyên vì K8s manifest đã đặt `terminationGracePeriodSeconds=45`.

---

## 5. Lớp tương thích hợp đồng

### 5.1 Envelope & error

Hợp đồng: `{ success: bool, data: T, msg: string }` — key là **`msg`**. Mặc định `msg = "Thao tác thành công"`.

`HttpExceptionFilter` để trống `@Catch()` ⇒ bắt mọi lỗi kể cả DB sập, luôn trả `{ success: false, data: null, msg }`. Với `message` là mảng (validation) nó lấy **phần tử đầu**.

> **SỬA LẠI (R-10, review cuối SP0).** Bản đầu của mục này trình bày `P2002 → 409` / `P2025 → 404` như hành vi **toàn cục** của NestJS. **Tiền đề đó sai.** Filter toàn cục duy nhất là `HttpExceptionFilter` với `@Catch()` rỗng (`backend/src/app.module.ts:129`) và nó **không có ánh xạ Prisma nào**. Mã lỗi Prisma được bắt **từng service một** — `review-vote.service.ts:48`, `payment.service.ts:355`, `flash-sale-campaign.service.ts:121` — và **thứ không ai bắt sẽ thành 500**. Bảng dưới đây đã được sửa cho khớp thực tế; đừng port lại bảng cũ.

Bảng ánh xạ lỗi:

| Nguồn | NestJS (thực tế) | Go |
|---|---|---|
| Validation | `ValidationPipe` → 400, `msg[0]` | `DecodeStrict` → 400, lỗi đầu tiên theo thứ tự field |
| Lỗi DB thô không ai bắt (`P2025`/`P2002`/`P2003`, CHECK…) | → **500**, `"Internal server error"` | `pgx.ErrNoRows`, `SQLSTATE 23505/23503/23514` → **500** (mặc định của `httpx.classify`) |
| Không tìm thấy — service CÓ bắt | service tự `throw NotFoundException('<msg riêng>')` | service wrap `httpx.ErrNotFound` → 404, **kèm `UserMessager`** mang nguyên văn msg đã chụp |
| Trùng unique — service CÓ bắt | service tự `throw ConflictException('<msg riêng>')` | service wrap `httpx.ErrConflict` → 409, kèm `UserMessager` |
| Guard business (CAS 0 row) | service tự quyết định status + msg | service wrap sentinel tương ứng, kèm `UserMessager` |

**Vì sao mặc định là 500 chứ không phải "đoán 404/409 cho gần đúng"**: một mặc định sai phải hỏng **ồn ào** trong shadow mode. 500 đứng cạnh 404 của Nest là diff không thể bỏ qua; còn 404 kèm một chuỗi tiếng Việt tự chế đứng cạnh 404 của Nest trông "gần đúng" — nó lọt qua mắt người đọc diff rồi ship, và frontend hiển thị một câu chưa từng tồn tại. **Mọi status 4xx và mọi chuỗi `msg` phải đến từ một bản chụp** trong `test/golden/responses/`, không từ suy đoán.

**Cảnh báo (vẫn nguyên giá trị)**: `review-vote.service.ts:48` bắt `P2002` và coi là **race lành tính** (trả thành công). Một bảng máy móc `23505` → 409 sẽ làm **sai** chính endpoint đó. Mọi chỗ bắt mã lỗi Prisma phải port có chủ đích, từng chỗ một.

### 5.2 Ba bẫy serialization

**① Thời gian.** 84 cột `TIMESTAMP(3)`, 1 cột `TIMESTAMP(6)` (`search.search_log.created_at`), **không có `TIMESTAMPTZ`**.

- JS `toISOString()` → luôn đúng 3 chữ số thập phân + `Z`
- Go `time.Time.MarshalJSON` → RFC3339Nano, **cắt số 0 cuối**

⇒ Bắt buộc có type `httpx.Time` với `Format("2006-01-02T15:04:05.000Z")`, dùng cho **mọi** field thời gian. Cấm `time.Time` trần trong DTO.

**Rủi ro hỏng dữ liệu**: cột là `TIMESTAMP WITHOUT TIME ZONE`, NestJS ghi giá trị UTC. Nếu Go ghi `time.Now()` (local +07) thì hai backend ghi hai hệ quy chiếu vào cùng cột, lệch 7 tiếng, **không có lỗi nào báo**. Biện pháp: chỉ dùng `clock.NowUTC()`, lint rule chặn `time.Now()` trong code domain, self-test ghi-đọc-đối chiếu lúc boot.

**② Tiền — không đồng nhất và phải giữ nguyên sự không đồng nhất.**

- `cart.mapper.ts:20` → `toFixed(4)` → `"100.0000"`
- `voucher.mapper.ts:41`, `refund.mapper.ts:58` → `.toString()` → `"100"`

`shopspring/decimal` trùng hành vi: `.String()` ↔ `.toString()`, `.StringFixed(4)` ↔ `.toFixed(4)`. ⇒ **Audit từng field money một**; thống nhất chúng là phá hợp đồng.

**③ Cursor.**

```
encodeCursor = base64url( JSON.stringify({ id, createdAt: date.toISOString() }) )
```

`JSON.stringify` xuất theo thứ tự object literal (`id` trước), Go xuất theo thứ tự field struct ⇒ struct phải khai đúng thứ tự, `createdAt` dùng `httpx.Time`. Có **4 định dạng cursor không tương thích** trong codebase, cả 4 port y nguyên.

### 5.3 State dùng chung với NestJS

| Key Redis | Kiểu | Dùng làm gì |
|---|---|---|
| `session:{sid}` | string JSON | allowlist phiên active — thiếu = 401 |
| `refresh_token:{sid}` | string | rotation, đọc bằng `GETDEL` |
| `blocklist:sid:{sid}` | string `"1"` | thu hồi access token trước hạn |
| `user_sessions:{userId}` | zset | liệt kê/giới hạn phiên |
| `rate_limit:{userId\|ip}:{path}` | sliding window | rate limit |
| `tb:{name}:{subject}` | token bucket (Lua) | throttler |
| `login_attempts:email:{email}` / `:ip:{ip}` | string (counter, `INCR`) | chống brute force: khoá email khi ≥ 5, IP khi ≥ 20 (`parseInt`); sai mật khẩu ⇒ `INCR`, rồi `EXPIRE` 900 s (email) / 3600 s (ip) chỉ khi `INCR` = 1 — hai lệnh rời (NB-042); đúng ⇒ `DEL` hai key. Chi tiết: [spec SP2](2026-10-05-sp2-auth-design.md) §6.2 |

JWT claims theo đúng thứ tự key của Nest: access `{ sub, role, sid, tokenType, iat, exp }`, refresh `{ sub, sid, tokenType, iat, exp }` (không `role`); header byte `{"alg":"HS256","typ":"JWT"}` — **phải kiểm `tokenType`**, nếu không refresh token dùng được như access token. Chi tiết và bẫy ký trùng byte: [spec SP2](2026-10-05-sp2-auth-design.md) §4.1.

Cookie khớp từng thuộc tính **và thứ tự thuộc tính** của cookie@0.7.2 (`Max-Age; Path; Expires; HttpOnly; Secure; SameSite`; spec SP2 §5.2): `refreshToken` (`httpOnly=true`, `sameSite=lax`, `path=/api/v1/auth/refresh`, `secure` theo `NODE_ENV`, `maxAge=7d`); `XSRF-TOKEN` (`httpOnly=false` — cố ý, FE phải đọc được; `sameSite=strict`); logout xoá như `res.clearCookie` của Express 5. CSRF so **sau** bước đọc cookie kiểu cookie-parser (`httpx.DocCookie`), header nối mọi dòng như Node, so độ dài UTF-16 rồi constant-time (`crypto/subtle.ConstantTimeCompare`) — spec SP2 §7.3; giữ nguyên danh sách `@CsrfExempt`.

### 5.4 Validation

`whitelist + forbidNonWhitelisted` ⇒ **gửi thừa key lạ là 400**, không bỏ qua. Go: query qua `platform/jsquery`; thân request qua `platform/jsbody` + schema thân của `platform/jsquery` (spec SP2 §5.3, từ lát 2b), không `json.Decoder.DisallowUnknownFields()`. `transform: true` tự ép `"1"` → số; Go parse tường minh từng param. Message lỗi phải khớp chuỗi tiếng Việt mà `class-validator` sinh ra. Thân lồng sâu: Nest 500 (`RangeError` của `stripProtoKeys`/class-transformer) từ độ sâu phụ thuộc hình dạng và JIT; Go 500 từ độ sâu cố định T = 1272, xét trước whitelist (ID-034, spec SP2 §12.8 mục 1).

---

## 6. Hạ tầng strangler

### 6.1 Proxy & route table

`cmd/shadowproxy` — `httputil.ReverseProxy` + route table + mirror + differ.

```yaml
# routes.yaml — proxy watch file, sửa là áp dụng ngay
- match: "GET /api/v1/products"
  mode: shadow
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "*"
  mode: nest
```

`*` ở `nest` suốt cửa sổ strangler; SP6 lát 4 chuyển nó sang `go` (§6.7). `*` không bao giờ ở `shadow`.

Ba chế độ: `nest` (mặc định), `shadow` (Nest trả cho client; bản sao bắn sang Go, response Go chỉ dùng để diff), `go` (đã cắt). Rollback = sửa một dòng. Canary theo % bị cắt bỏ (YAGNI — shadow đã trả lời câu hỏi trước khi có request thật nào chạm Go).

### 6.2 Hai cơ chế kiểm chứng

| Loại | Cơ chế | Lý do |
|---|---|---|
| GET/HEAD (~57 `@Get`) | **Shadow diff** | Mirror an toàn **chỉ khi** Go tắt tác dụng phụ theo dấu mirror: GET ở hệ này vẫn ghi Redis (rate limit) và `/search` ghi DB — xem [spec SP1 §4](2026-09-19-sp1-read-path-design.md) |
| Mutation (~85) | **Parallel replay** — reset DB về seed xác định, chạy kịch bản lên Nest, chụp `(response + dump DB)`; reset lại, chạy lên Go, so cả hai | Không mirror được, nhưng lặp lại được |

Parallel replay so **cả trạng thái DB sau đó** (`pg_dump --data-only` đã sort, bỏ cột sinh tự động) — quan trọng hơn response, vì một bản port có thể trả 201 giống hệt mà ghi sai `inventory_ledger`.

### 6.3 Cách so sánh

- Golden file **chụp raw bytes** (bản ghi)
- So sánh **có cấu trúc**: parse cả hai, deep-equal, nhưng **giá trị lá tuyệt đối và đúng kiểu** — `"100.0000"` ≠ `"100"`, `"...30.000Z"` ≠ `"...30Z"`, `100` ≠ `"100"`, `null` ≠ khuyết key
- **Ignore list ngắn, mỗi mục có lý do ghi trong file**: `X-Correlation-Id`, header `Date`, phần token ngẫu nhiên trong `Set-Cookie`
- Status code và header còn lại: tuyệt đối

Không so byte thô: thứ tự key JSON khác nhau là đương nhiên (Go theo thứ tự field struct, JS theo thứ tự gán) và vô hại với người tiêu thụ.

### 6.4 Nguồn traffic

1. k6 scripts trong `load-test/` — bắn qua proxy
2. Playwright E2E trong `frontend/e2e`
3. Frontend Next.js chạy tay — bắt các đường chỉ FE gọi theo một cách nhất định (thứ tự query param, header lạ)
4. `test/shadow/trafficgen` trong repo Go — k6 gọi `/products` không token nên chỉ nhận 401, Playwright không đăng nhập, FE không gọi images/descendants/`shops/:id`. Traffic tổng hợp này **được tính** vào ngưỡng §6.6 (spec SP1, quyết định S7)

### 6.5 Tám nguy cơ khi hai backend cùng sống

| # | Nguy cơ | Xử lý |
|---|---|---|
| 1 | Cron chạy đôi — `outbox-cleanup`, `idempotency-cleanup` dùng `pg_try_advisory_xact_lock(hashtext('...'))` | An toàn **chỉ khi** Go giữ `hashtext()` **phía server** với đúng chuỗi literal. Tự hash bằng Go ⇒ hai key khác nhau ⇒ cả hai cùng chạy |
| 2 | RabbitMQ consumer chạy đôi — cùng queue, message chia ngẫu nhiên | Consumer thuộc **đúng một backend tại một thời điểm**; cắt theo đơn vị consumer, có cờ cấu hình |
| 3 | **BullMQ 4 queue** — `reservation-expiry` (delay 15 phút, từ `checkout.service.ts:284`), email worker (`attempts: 5`, backoff 5s, dedup `jobId`), mock payment confirm, flash-sale processor + reconcile | `platform/jobs` (asynq) xây **trong SP0**; mỗi queue cắt cùng SP sở hữu nó. Key format asynq ≠ BullMQ ⇒ cần quy trình drain (§6.6) |
| 4 | Outbox publisher | Thực ra **an toàn chạy đôi** (`FOR UPDATE SKIP LOCKED` chia việc). Vẫn cắt dứt điểm để log đọc được |
| 5 | Cache L1 in-memory của feature flags, invalidate qua Pub/Sub `feature-flags:invalidate` | Go phải subscribe **đúng channel đó** và parse đúng payload |
| 6 | Ghi `TIMESTAMP` sai múi giờ (§5.2 ①) | `clock.NowUTC()` + lint + self-test. **Nguy cơ hỏng dữ liệu duy nhất trong bảng** |
| 7 | Prisma migrate chạy khi Go đang chạy | Expand-Contract đã có (`check-safe-migration.sh` trong husky). Thêm: mọi migration trong cửa sổ strangler phải chạy pipeline snapshot → `sqlc generate` → build Go **trước khi** apply |
| 8 | **GET có tác dụng phụ** — RateLimitGuard ZADD trên mọi GET kể cả `@Public`, TokenBucket, `/search` INSERT `search_log`, cache search dùng chung | Proxy gắn dấu mirror có bí mật; Go tắt mọi tác dụng phụ khi thấy dấu ([spec SP1 §4](2026-09-19-sp1-read-path-design.md)) |

### 6.6 Quy trình cutover

**Một route**: (1) golden contract test xanh → (2) ở `shadow` đủ **≥200 request thật, 0 diff** (hoặc diff đã giải trình trong ignore list) — chỉ cho route GET; route POST không shadow được (proxy không mirror method khác GET/HEAD) và qua cổng QĐ7 thay bước này: authdiff ≥ 100 cặp/route, mỗi biến thể ≥ 5, 0 diff, ma trận X xanh 3 lần liên tiếp, golden CI xanh ([spec SP2](2026-10-05-sp2-auth-design.md) §10.6) → (3) với mutation: parallel replay khớp response + dump DB → (4) đổi `routes.yaml` sang `go`, ghi ngày cắt + tỉ lệ diff vào bảng theo dõi → (5) quan sát; có vấn đề đổi về `nest`. **Không gộp nhiều route trong một lần cắt.**

**Một queue**: Nest ngừng enqueue qua feature flag → chờ hết cửa sổ delay lớn nhất (`reservation-expiry` = **15 phút**; email ≈ 75s cho 5 attempt) → xác nhận `bull:{queue}:{delayed,wait,active}` rỗng → bật Go enqueue + consume.

### 6.7 Kết thúc strangler

Mọi route và worker ở Go rồi thì tắt Nest theo ba bước, mỗi bước lùi được ([runbook SP6 lát 4](../../runbook-sp6-lat4.md)): `*` về Go và chờ ít nhất 24 giờ; dừng Nest, giữ bản lùi 7 ngày; dọn. Sau đó:

- **Go tự đứng được trên hạ tầng trống.** Lúc boot, Go làm ba việc trước đây của Nest: đồng bộ quyền, gieo 5 cờ mặc định, tạo index và alias `products`. Nhiều process boot cùng lúc vẫn đúng (ID-070). `TestBootTrong_*` kiểm việc này bằng binary thật.
- **Repo Nest còn sống, tiến trình Nest thì không.** Repo đó giữ Prisma (chủ của DDL, `db/schema.sql` vẫn sinh từ đó), frontend, và `dist` làm oracle chạy offline cho replay và probe.
- **Hai sổ `ID-` và `NB-` vẫn là hợp đồng.** Sửa một lỗi `NB-` là đổi hành vi có chủ đích, làm sau khi tắt Nest và phải được duyệt.
- **Không còn `/api/docs`** (ID-071).
- Mode `shadow`, bí mật mirror và `spike/` hết việc; xoá chúng là một task riêng.

---

## 7. Lớp dữ liệu

### 7.1 Quy tắc phân sqlc / dynamic

Mặc định **sqlc**. Rơi xuống `store_dynamic.go` khi gặp **một trong bốn**:

1. **`ORDER BY` đổi theo tên cột** — sqlc không làm được (issue #2061). Ảnh hưởng 4 endpoint list nóng nhất.
2. **Predicate khuyết phải *thật sự* khuyết để dùng partial index.** `coalesce(sqlc.narg())` sinh `($1 IS NULL OR col = $1)` — dạng đó **không dùng được** partial index của `catalog.product_view` (leading `[status, deleted, ...]`) hay range index của `payments`. Đây là **tụt hiệu năng**, không phải vấn đề thẩm mỹ.
3. **Nội suy identifier** — `CREATE/DROP TABLE ... PARTITION OF` (`search-log-partition.service.ts:45,79`).
4. **Fragment list có param dùng lại** — FTS fallback (`search-fallback.service.ts:37-96`): 3→9 fragment, `to_tsquery('simple', $n)` bind **hai lần** (WHERE + `ORDER BY ts_rank`).

Có optional param **không** tự động nghĩa là phải dynamic. Điều kiện 2 mới là thứ phân loại, và nó buộc đọc `EXPLAIN`.

### 7.2 Pipeline snapshot & CI drift

```
CI:  postgres:16.15 tạm  →  prisma migrate deploy (24 migration)
     →  pg_dump -s -n iam -n catalog -n trading -n marketing -n platform -n search
                   -n public -e '*' -T public._prisma_migrations
     →  filter script (bỏ REVOKE/GRANT/ALTER OWNER/SET/set_config/\restrict, dòng version
        của pg_dump, CREATE SCHEMA public; mỗi pattern bỏ có comment lý do)
     →  db/schema.sql
     →  tự kiểm extension (exit 1 nếu file thiếu dòng CREATE EXTENSION của một
        extension không built-in, hoặc extension nằm ngoài danh sách -n)
     →  git diff --exit-code db/schema.sql
     →  make sqlc-drift  (xoá code sqlc theo header → sqlc generate → git status --porcelain -- internal db)
```

Hai bước so cuối là cơ chế bắt drift: Nest thêm migration mà chưa chạy pipeline ⇒ build Go đỏ. Nửa sqlc dùng `git status --porcelain` chứ không `git diff --exit-code`, vì `git diff` bỏ qua file sinh MỚI chưa track (ADR-004). Với `omit_unused_structs`, nửa sqlc chỉ phản ứng khi schema đổi ở bảng/enum mà query đang dùng; bảng mới chưa ai query chỉ bị nửa `db/schema.sql` bắt.

**`db/schema.sql` tự đủ (R-42).** Nó gồm cả schema `public` (extension `unaccent`, hàm `uuid_generate_v7()`), nên nạp thẳng được vào một Postgres trắng. Job CI `integration` dựng schema bằng chính file này (với `check_function_bodies=off`, như `pg_dump` tự đặt) thay vì replay migrations; `test/integration/schema_snapshot_test.go` chứng minh tính tự đủ ở mỗi run. DB dựng như vậy thiếu dữ liệu seed của migration (vd system user). Bằng chứng RED/GREEN ở ADR-002.

**Tuyệt đối không dùng `prisma migrate diff --from-empty --to-schema-datamodel`** — nó sinh DDL từ `schema.prisma` và bỏ mất toàn bộ phần viết tay: cột `catalog.product_view.search_vector` (`GENERATED ALWAYS AS ... STORED`), partition của `search.search_log`, plpgsql `uuid_generate_v7()`, `catalog.immutable_unaccent(text)`, partial unique index `ux_product_images_main`, 18 CHECK constraint, `REVOKE UPDATE, DELETE ON catalog.inventory_ledger FROM PUBLIC`. Thiếu `search_vector` ⇒ `sqlc generate` **fail** ở query FTS.

### 7.3 Type wiring & pooling

Tất cả trong `pgxpool.Config.AfterConnect`: `pgxdecimal.Register` (shopspring), `pgxuuid.Register` (google/uuid), vòng lặp đăng ký **21 enum schema-qualified theo tên** (OID tra theo từng connection, không nướng cứng — OID khác nhau giữa environment). sqlc override: `pg_catalog.numeric` → `decimal.Decimal`/`NullDecimal`, `uuid` → `uuid.UUID`.

Pooling khớp PgBouncer transaction mode (`DATABASE_URL` → 6432): `emit_prepared_queries: false`, `QueryExecModeCacheDescribe`.

**Hai integration test đầu tiên của cả dự án**, viết trước mọi endpoint: port `scripts/smoke/phase-13/12-prisma-via-bouncer.ts` và `13-advisory-xact-lock.ts`. Cộng **boot self-test**: round-trip một `Decimal(19,4)`, một enum schema-qualified, một timestamp — sai thì **không nhận traffic**.

### 7.4 Hợp đồng annotation — "0 row" là tín hiệu business

| Query | Annotation | `ErrNoRows` nghĩa là |
|---|---|---|
| `stock` reserve / release / confirmSold (CAS + `RETURNING` biểu thức) | `:one` | `OUT_OF_STOCK` / `INSUFFICIENT_RESERVED` → 409 |
| `processed_events` INSERT `ON CONFLICT DO NOTHING RETURNING` | `:one` | đã xử lý → bỏ qua im lặng |
| `idempotency_keys` INSERT tương tự | `:one` | request trùng → trả kết quả cũ |
| `inventory_ledger` INSERT `ON CONFLICT (idempotency_key)` | `:one` | trùng → không append |
| `marketing.coupons` version CAS | `:execrows` | `0` = mất race optimistic lock → 409 |

Nhầm `:one` với `:many` rỗng là **đảo ngược tín hiệu business** (hết hàng thành thành công). Mỗi file `.sql` có header ghi hợp đồng annotation; mỗi dòng trên có **một integration test trên Postgres thật**.

Hai chỗ `ON CONFLICT DO NOTHING` **không khai conflict target** (`processed_events`, `idempotency_keys`) nuốt *mọi* vi phạm unique/exclusion — port phải giữ nguyên dạng không-target.

### 7.5 Kỷ luật transaction

**Store method tham gia transaction business nhận `pgx.Tx`, không bao giờ nhận `*pgxpool.Pool`.** Truy cập pool chỉ qua một type riêng, tên tường minh. Quy tắc này khiến ba leak sau **không viết ra được**:

**① Voucher auto-claim sống sót qua rollback, và comment trong code nói sai.**
`checkout.service.ts:237` truyền `tx` vào `voucher.consume(tx, ...)`. Nhưng `consume` (dòng 223) gọi `this.validateAndCompute({..., autoClaim: true})` ở dòng 233 — hàm này **không nhận `tx`**; dòng 143 nó gọi `this.claim()`, mà `claim()` dùng `this.prisma.voucherWallet.create(...)` (dòng 99). Comment dòng 232 ghi *"Re-validate ... inside tx for consistency"* — **nó không nằm trong tx**. Hai hậu quả: re-validate đọc trên connection khác nên **không thấy** stock vừa reserve chưa commit; bản ghi `voucher_wallets` do auto-claim tạo **vẫn còn sau rollback**.

**② `AuditService.log` lấy connection thứ hai từ trong tx đang mở.**
`audit.service.ts:40` dùng `this.prisma.auditLog.create(...)` fire-and-forget. Dưới PgBouncer transaction mode với pool hữu hạn, khi tải cao mọi connection đều giữ tx và cùng chờ connection thứ hai ⇒ **deadlock pool**. Go: gom audit entry vào `context`, flush **sau commit**.

**③ Bốn chỗ `tx ?? this.prisma`** (`cart.service.ts:28,68`, `product-view.service.ts:21,138`). Trong Go `tx` là tham số bắt buộc ⇒ biến thể "không tx" phải là hàm riêng, tên rõ ràng.

### 7.6 `store_dynamic.go` — ranh giới injection

Rời TypeScript là mất marker `@safe-sql` grep được. Thay bằng:

- **Một `sortAllowlist map[string]string` cho mỗi list endpoint** — chỉ map tên sort của API sang biểu thức SQL literal
- **Một hàm `identQuote()` duy nhất** là đường hợp pháp duy nhất để identifier vào câu SQL
- **Lint rule CI**: output `fmt.Sprintf` không bao giờ tới tham số `Exec`/`Query` ngoài hai helper đó

Dùng **squirrel** *chỉ trong package này* để đánh số lại `$n` — lý do cụ thể: FTS fallback bind cùng giá trị tsquery hai lần qua fragment list độ dài biến thiên; đếm `$n` bằng tay ở đó là nơi dễ sinh lỗi bind sai nhất và **không có tín hiệu compile-time**. Partition DDL đi qua `identQuote()`; **phép tính tháng retention có unit test riêng** (đường đó `DROP TABLE`, lệch một tháng là xoá analytics còn trong hạn).

### 7.7 Nạp quan hệ — 65 chỗ `include:`

Quyết định theo từng chỗ, ghi lý do:

- **Hai query + ghép map trong Go**: `order + items`, `cart + items` (bỏ luôn query thứ hai mỗi trang mà `include` đang gây ra)
- **`json_agg` / `jsonb_build_object` + một lần scan jsonb**: nơi lồng sâu, chỉ đọc — `voucher → campaign + shop`, `flashSaleItem → sku → product`
- **JOIN phẳng**: phần còn lại

Đây là **khối việc lớn nhất** của cuộc port, phải tính vào kế hoạch ngay.

`product-view`: giữ **một** query `RebuildProductView` với `AND ($1::uuid IS NULL OR p.id = $1)` (comment `product-view-sql.ts:3` nói rõ drift rebuild-vs-backfill chính là failure mode), nhưng phải `EXPLAIN` xác nhận đường backfill vẫn plan được chấp nhận; nếu không thì sinh hai biến thể **từ một template** lúc build.

### 7.8 Chính sách "port nguyên lỗi hay sửa"

> **Hợp đồng đóng băng. Nội tại tự do. Sai khác có chủ đích phải đăng ký.**

**Rổ 1 — nội tại thuần, làm ngay:**
- `:batchexec` pipelining cho vòng lặp per-item ở checkout và flash-sale order
- `UPDATE ... WHERE id = ANY($1)` gộp trong outbox publisher, **đẩy publish AMQP ra ngoài cửa sổ giữ lock** (hiện giữ tới 100 row lock xuyên 100 lần publish)
- `= ANY($1::uuid[])` thay `{ in: [...] }` để plan cache thôi thrash theo độ dài mảng
- Audit flush sau commit (§7.5 ②)

**Rổ 2 — đổi hành vi quan sát được, hoãn sau cutover, ghi backlog:**
- **Savepoint per-row trong `order-expiry`** — hiện một lỗi rollback cả batch (comment `order-expiry.service.ts:64-66` thừa nhận)
- **Cursor pagination** — 4 định dạng không tương thích; **11/13 endpoint** dùng `cursor + skip:1` (offset-từ-anchor) và **sai thật** ở route mà cột `ORDER BY` dẫn đầu không phải `id` (có thể bỏ sót và lặp row). **Port nguyên**, sửa sau như thay đổi có version

**Rổ 3 — sửa bug có chủ đích, phải đăng ký:**
- Voucher auto-claim sống sót rollback (§7.5 ①) — kiến trúc Go khiến nó **không viết ra được** nên sẽ tự được sửa. Phải khai báo trước trong `docs/intentional-diffs.md`, và **parallel replay phải biết** để diff ở đó là *kỳ vọng*, không phải hồi quy

Rổ 3 nguy hiểm nhất vì âm thầm: không đăng ký thì một sai khác **đúng** sẽ trông như lỗi và bị "sửa" về lại thành bug.

---

## 8. Kiểm chứng

### 8.1 Tháp test

| Tầng | Nội dung | Bắt được gì |
|---|---|---|
| **1. Golden contract** | Chụp response thô từ NestJS cho 142 endpoint; so cấu trúc + lá tuyệt đối | `.000Z`, `"100.0000"`, thứ tự key trong cursor, `null` vs khuyết key |
| **2. Integration (PG + Redis thật, không mock)** | Hợp đồng annotation §7.4, oversell, saga compensation, advisory lock qua PgBouncer, session xuyên backend | Nhầm `:one`/`:many`, lock không giữ, codec sai |
| **3. Unit (hàm thuần, table-driven)** | money format, cursor encode/decode, PII mask, state machine, discount calculator, VNPay signer, CSRF compare, **phép tính tháng retention** | Logic thuần |
| **4. Shadow diff + parallel replay** | §6.2 | Mọi thứ ba tầng trên bỏ sót |
| **5. k6 load** | Dùng lại `load-test/` nguyên, threshold không đổi | Hồi quy hiệu năng, zero-oversell dưới tải |

### 8.2 Về 863 unit test hiện tại

Chúng assert trên **giá trị mock của Prisma** ⇒ **pass cả với bản port sai SQL**, nên không làm oracle được. Nhưng chúng **có giá trị như đặc tả** (luật stacking voucher, state machine order, cửa sổ review, response code mapping). Cách dùng: **đọc như spec, viết lại ở tầng 2/3**, không dịch máy móc.

### 8.3 Gate

`go test -cover` không có branch coverage ⇒ đặt ngưỡng statement theo package. Nhưng **gate thật là tỉ lệ diff của tầng 4**; coverage là gate phụ. 100% coverage mà diff đỏ thì vẫn sai; 70% coverage mà 0 diff qua 10.000 request thì đã đúng.

---

## 9. Bảy sub-project

Mỗi sub-project có spec → plan → implement riêng.

| SP | Phạm vi | Definition of Done |
|---|---|---|
| **0. Nền tảng** | Layout, config, lifecycle 3 pha, `httpx`, middleware chain, `authn` verify, `pg` + AfterConnect + boot self-test, `redis`, `mq` (chỉ connection + cờ `connected`), `es` (client + ping), `log`, `obs`, pipeline sqlc + CI drift, `shadowproxy` + golden harness + differ | `/health/live` + `/health/ready` khớp Nest; proxy chạy `* → nest`; CI drift **đỏ** khi thêm migration giả; 2 integration test pooler/advisory-lock xanh; boot self-test xanh; **3 probe có kết luận ghi thành ADR** |
| **1. Read path công khai** | product, category, product-view, review read, search (ES + FTS fallback), shop public. Nơi `store_dynamic` + squirrel + allowlist ra mắt | Mỗi route shadow ≥200 request (traffic tổng hợp từ `trafficgen` được tính), 0 diff, cắt **từng route một**. Chi tiết: [spec SP1](2026-09-19-sp1-read-path-design.md) |
| **2. Auth phát hành** | register/login/refresh/logout, CSRF issue, ghi session allowlist, refresh rotation + reuse detection, blocklist, RBAC permission, policies, user anonymize. Ownership strategy và require-recent-auth dời sang SP3 (QĐ6). Chi tiết: [spec SP2](2026-10-05-sp2-auth-design.md) | **Test xuyên backend**: login ở Nest → dùng token ở Go → refresh ở Go → dùng token mới ở Nest, và chiều ngược lại (vì `GETDEL refresh_token:{sid}` là rotation một lần) — ma trận X1–X8, xanh 3 lần liên tiếp. Mỗi route qua **cổng QĐ7** trước PR cắt: authdiff ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff; ma trận X; golden CI (spec SP2 §1.3, §10.6). SP2 **xong khi 5 route ở mode `go`**: refresh, logout, login, register, anonymize (spec SP2 §1.3, §13.6) |
| **3. Mutation CRUD** | shop, seller-application, product write, product-image, upload/MinIO presigned, category write, voucher, review write, admin; ownership strategy và require-recent-auth (dời từ SP2, cùng lát với route đầu tiên dùng). Idempotency interceptor xong ở đây | Parallel replay khớp **cả response lẫn dump DB** |
| **4. Trading core** | `platform/jobs` (asynq) — consumer đầu tiên xuất hiện ở đây; `mq` publisher + consumer base; cart, checkout, order, payment (VNPay/MoMo signer + webhook), refund, saga, outbox, idempotency, stock. Cắt queue `reservation-expiry` + mock payment confirm | Oversell test; saga compensation test; **VNPay signer khớp byte**; parallel replay xanh |
| **5. Flash-sale engine** | Lua atomic, queue, worker, reconcile, metrics, prewarm, kill switch. **Hai file `.lua` dùng lại nguyên xi** (không phụ thuộc ngôn ngữ; port = copy + giữ load theo SHA) | 200 buyer đồng thời, stock = 50 → `sold == 50`, `remaining == 0`, không bao giờ âm |
| **6. Realtime & phần còn lại** | Engine.IO/Socket.IO server, notification (in-app/socket/email), feature flags, expose `/metrics`, ba việc lúc boot, rồi tắt Nest (§6.7). Chi tiết: [spec SP6](2026-12-30-sp6-tat-nest-design.md) | Conformance test dùng **chính `socket.io-client` thật**: 2 namespace, 8 event, room `campaign:{id}`, reconnect, ping/pong timeout, ack |

---

## 10. Open items & probe

Ba probe phải hoàn thành trong SP0, kết quả ghi thành ADR:

| ID | Probe | Cách làm | Nếu thất bại |
|---|---|---|---|
| **P1** | Thứ tự 5 global guard của NestJS | Bắn request vi phạm nhiều guard cùng lúc (không token + CSRF sai + vượt rate limit) vào Nest đang chạy, xem trả `401`/`403`/`429`. 3 request, ~10 phút | Không thất bại được — kết quả *là* câu trả lời |
| **P2** | Khả thi tự viết Engine.IO/Socket.IO | 1-2 ngày: server Go tối thiểu, cho `socket.io-client` **thật** của FE connect, verify handshake EIO4 / namespace / room / ack / ping-pong | Quay lại chọn lại phương án realtime (thư viện Go, giữ Nest gateway, hoặc sửa FE) — chi phí gần 0 vì phát hiện tuần 1 |
| **P3** | sqlc parser tiêu hoá được snapshot | Một buổi: nạp `pg_dump` snapshot, xác nhận catalog nhận `GENERATED ALWAYS` thêm qua `ALTER TABLE`, `PARTITION BY RANGE` + `PARTITION OF` không khai cột, plpgsql dollar-quoted, 5× `ALTER TYPE ADD VALUE` | Stub tối thiểu trong `db/schema/99_codegen_stubs.sql`, có header ghi rõ là đơn giản hoá cho generator |

**P4 — probe bắt buộc TRƯỚC khi mở SP6** (phát sinh từ kết luận P2, 2026-09-12): `@socket.io/redis-adapter` compatibility giữa server Socket.IO của Go và của NestJS khi cả hai cùng sống trong cửa sổ strangler. Nếu realtime không cắt nguyên tử (cắt từng namespace một), message do NestJS publish phải tới được client đang nối vào Go qua cùng Redis pub/sub — nghĩa là Go phải nói đúng định dạng message của adapter đó, không chỉ đúng giao thức Engine.IO. P2 đã xác nhận giao thức phía client khả thi; câu này là phía server-to-server và **chưa hề được kiểm**.

**P5 — ĐIỀU KIỆN VÀO BẮT BUỘC trước lần cutover route đầu tiên** (phát sinh từ final review SP0): `GET /api/v1/health/live/` (có gạch chéo cuối) — NestJS trả **200**, chi trả **404**. Express mặc định coi `/path` và `/path/` là cùng một route; chi thì không. Ảnh hưởng **mọi endpoint**, không riêng health. Hiện KHÔNG có phơi nhiễm vì `routes.yaml` để `* → nest`, nhưng nó thành thật ngay khi route đầu tiên được cắt. Phải xử lý (chụp golden từ NestJS rồi khớp, nhiều khả năng bằng `StripSlashes` của chi) **trước** lần cutover đầu, không phải trong backlog.

**P6 — khoảng trống của lá chắn PII, nay đã thành vấn đề sống** (phát sinh từ final review SP0): `MaskDeep` (`internal/platform/log/pii.go`) chỉ duyệt `map[string]any` và `[]any`. Từ khi masking được nối vào logger (Important 7), một lời gọi `logger.Info("req", "body", someStruct)` hoặc `map[string]string` sẽ **đi thẳng vào log không được che**. Trước đây vô hại vì hàm không được gọi; giờ nó là lỗ hổng thật trong một lá chắn an ninh. SP1 phải mở rộng `MaskDeep` sang struct qua reflection, hoặc cấm log giá trị có cấu trúc.

Hạng mục khác chưa quyết, không chặn SP0:

- **Cursor pagination v2** — thiết kế keyset thống nhất, có version token. Thuộc Rổ 2, sau cutover.
- **Sinh TS từ OpenAPI của Go** (swaggo → openapi-typescript) — sau cutover; trong migration giữ `shared-types` viết tay (D14).
- **Tách api/worker thành hai binary** — sau cutover (D7).

---

## 11. Ngoài phạm vi (dùng lại, không sửa)

- `frontend/` — **không sửa một dòng** (R1)
- `docker-compose.yml` 14 service
- Stack ELK + Prometheus + Grafana + Alertmanager (`docker/observability/`, `deploy/k8s/observability/`)
- `load-test/` k6 scripts
- K8s manifests — chỉ đổi image; giữ `terminationGracePeriodSeconds=45` vì §4.4 port đúng budget 2/20/5
- `prisma/` — vẫn là chủ sở hữu DDL duy nhất suốt cửa sổ migrate (R2)

---

## Phụ lục A — Dữ kiện đã verify

Mọi con số dưới đây được kiểm tra trực tiếp trên repo, không suy diễn.

| Dữ kiện | Cách verify |
|---|---|
| 142 endpoint (57 GET / 43 POST / 30 PATCH / 12 DELETE) trên 38 controller | `grep -rhoE '@(Get\|Post\|Put\|Patch\|Delete)\(' src --include='*.controller.ts' \| wc -l` |
| 42/142 endpoint có SQL shape động; 100 cố định | Khảo sát từng repository method |
| 44 model Prisma, 6 schema | `grep '^model ' prisma/models` ; `schema.prisma` |
| **24** migration active (+17 trong `migrations.archive`) | `ls -d prisma/migrations/*/ \| wc -l` |
| **`relationMode` KHÔNG được set** ⇒ FK là ràng buộc DDL thật (20 FK trong initial migration) | `grep -rn relationMode prisma/` → không có |
| 5 composite PK | `grep -rn '@@id(' prisma/models/` |
| 84 cột `TIMESTAMP(3)`, 1 cột `TIMESTAMP(6)`, **0 cột `TIMESTAMPTZ`** | `grep -oE 'TIMESTAMP\([0-9]\)' prisma/migrations/*/migration.sql \| sort \| uniq -c` |
| Envelope key là `msg` | `src/shared/dto/response.dto.ts` |
| Money hai kiểu: `toFixed(4)` vs `.toString()` | `cart.mapper.ts:20` vs `voucher.mapper.ts:41`, `refund.mapper.ts:58` |
| Cursor = `base64url(JSON.stringify({id, createdAt}))` | `order/dto/order-list-query.dto.ts:86-96` |
| 5 global `APP_GUARD` đăng ký ở 5 chỗ | `grep -rn APP_GUARD src/` |
| Cookie `refreshToken` / `XSRF-TOKEN` thuộc tính | `auth.controller.ts:36-41,110-112` ; `csrf.service.ts:14-18` |
| JWT claims `{sub, role, sid, exp, tokenType}` | `common/guards/jwt-auth.guard.ts:8-14` |
| Redis key session/refresh/blocklist/user_sessions | `auth.service.ts:139-145,171-178,214-226,242-243,273-275` |
| Voucher leak: `consume(tx)` → `validateAndCompute` (không tx) → `claim()` dùng `this.prisma` | `voucher.service.ts:223,233-237,141-143,99` |
| `AuditService.log` dùng `this.prisma` fire-and-forget | `audit.service.ts:40` |
| 4 chỗ `tx ?? this.prisma` | `cart.service.ts:28,68` ; `product-view.service.ts:21,138` |
| BullMQ 4 queue; `reservation-expiry` delay 15 phút; email `attempts:5` backoff 5s | `checkout.service.ts:284-288` ; `jobs/processors/reservation-expiry.processor.ts:10` ; `notification/email/email.service.ts:33-46` |
| Socket.IO: 2 namespace, 8 event, room `campaign:{cid}` | `frontend/src/modules/realtime/context/SocketProvider.tsx` ; `notifications/hooks/useNotificationSocket.ts` ; `notification.gateway.ts:6` ; `flash-sale.gateway.ts:44` |
| Lua atomic 2 file | `modules/flash-sale/lua/flash_purchase.lua`, `flash_compensate.lua` |
