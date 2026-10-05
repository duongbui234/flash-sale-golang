# ADR-004: Bố cục thư mục "L2+": bounded context, ranh giới do máy ép

- **Trạng thái:** Đã chốt (2026-09-18); đã triển khai ở PR bố cục (nhánh bo-cuc-l2)
- **Người quyết định:** chủ dự án, chọn qua câu hỏi có bảng điểm
- **Bằng chứng:** vòng đánh giá 10 tác tử. Khảo sát đồ thị 27 module NestJS và quy ước Go; 4 phương án thiết kế cụ thể cho repo này; 3 giám khảo với 3 bộ trọng số; tổng hợp. Báo cáo gốc: `.superpowers/research/2026-09-18-layout-enterprise.md` (không commit).
- **Thay thế:** cây thư mục ở spec §4.1 và phần wiring ở §4.2. **Giữ nguyên** D3 (idiomatic Go, `handler → service → store`, wiring tường minh) và §7.5 (`pgx.Tx` qua ranh giới).

## 1. Bối cảnh

SP0 đã merge theo layout của spec §4.1: `cmd/` + `internal/platform/*` + dự kiến 27 module xếp phẳng dưới `internal/`. Khi bắt đầu SP1, chủ dự án yêu cầu *"tổ chức cấu trúc thư mục chuẩn enterprise"*. Yêu cầu này **bắt buộc cho mọi package và file mới**.

### "Chuẩn enterprise" trong Go nghĩa là gì

Go **không có** chuẩn "enterprise" chính thức cho cây thư mục.

- **Quy ước chính thức** của Go team (go.dev/doc/modules/layout, CodeReviewComments, blog package-names):
  - `cmd/<bin>/main.go`, logic server nằm trong `internal/`;
  - luật `internal/` do compiler ép;
  - interface khai ở package **dùng**;
  - tên package ngắn, trùng tên thư mục.
- **`golang-standards/project-layout`** (`api/ configs/ build/ deployments/ pkg/ tools/`…) *tự ghi* trong README rằng nó "NOT an official standard". Russ Cox (tech lead Go) đã phản đối việc gọi nó là chuẩn. Dùng nó như **bảng gợi ý tên khi đã có file thật**, không phải checklist phải lấp đủ.
- **Codebase Go lớn**: Grafana, Kubernetes, CockroachDB chủ yếu **đóng gói theo feature**. Mattermost và Gitea chia theo tầng, và phải trả giá bằng package rất lớn.

**Định nghĩa dùng cho repo này.** "Enterprise" gồm 4 điều đo được:
1. Đúng quy ước chính thức ở trên.
2. Ranh giới dữ liệu và phụ thuộc **hiện ra trên cây** và **được máy ép** (compiler `internal/` + `test/arch` chạy trong `go test -short`).
3. Chia được việc: CODEOWNERS theo thư mục; người mới đọc cây là nắm được hệ thống.
4. Chỉ tạo thư mục khi đã có file thật.

## 2. Phương án đã xét

| Phương án | Ý chính |
|---|---|
| L1 feature phẳng | 22 package phẳng dưới `internal/`, mỗi module NestJS một package, sqlc riêng từng module |
| **L2 bounded context** | Module gom theo vùng nghiệp vụ khớp schema DB: `internal/<ctx>/<module>/`, sqlc riêng từng vùng |
| L3 hexagonal | `internal/<ctx>/{domain,ports,app,adapters/…}` |
| L4 theo tầng | `internal/{handler,service,repository,model,dto}/` |

**10 tiêu chí** (0–5):
- C1: idiom & tooling
- C2: truy vết về NestJS
- C3: sở hữu dữ liệu
- C4: phụ thuộc chéo không vòng import
- C5: test
- C6: quy mô đội & luật do máy ép
- C7: cắt / rollback từng route
- C8: giá trị học Go
- C9: số file phải chạm để thêm một endpoint
- C10: không lật quyết định cũ

| Phương án | C1 | C2 | C3 | C4 | C5 | C6 | C7 | C8 | C9 | C10 | Idiom | Enterprise | Migration | **TB** |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| **L2** | 4.0 | 3.5 | **4.5** | 4.0 | 3.7 | **4.5** | 4.0 | 4.2 | 3.8 | 3.7 | 74.2 | **80.9** | **82.4** | **79.2** |
| L1 | 4.0 | **4.2** | 2.8 | **4.2** | **4.0** | 3.3 | 4.0 | 4.2 | **4.0** | 3.3 | **79.1** | 72.0 | 77.8 | 76.3 |
| L3 | 1.7 | 2.0 | 4.0 | 3.2 | 3.7 | 3.0 | 3.2 | 2.0 | 1.3 | 1.0 | 39.7 | 59.0 | 46.5 | 48.4 |
| L4 | 2.0 | 3.0 | 1.3 | 2.2 | 2.8 | 1.5 | 2.5 | 1.7 | 2.3 | 2.2 | 41.5 | 40.5 | 43.7 | 41.9 |

- Các cột C1–C10 là điểm trung bình của 3 giám khảo.
- L2 thắng 2/3 giám khảo, và vẫn thắng khi mọi tiêu chí có trọng số bằng nhau (79.7 so với 76.0).
- **L3 bị loại** vì phải lật D3, và bảo đảm transaction lùi từ kiểm lúc compile (`pgx.Tx`) xuống type assertion lúc runtime.
- **L4 bị loại** vì xoá ranh giới giữa 27 module: port 1:1 sẽ đụng tên hàng loạt.
- **L1 là phương án dự phòng.** Nếu ưu tiên "ít nghi lễ" hơn "đội lớn điều hướng được", L1 thắng.

## 3. Quyết định: L2+

L2 làm khung, ghép thêm các ý tốt từ phương án khác:

1. **`internal/<ctx>/` chỉ là thư mục gom nhóm, không chứa file `.go`**, giống `internal/platform` hôm nay. Không có facade theo context. Wiring nằm ở `cmd/api/wire_<ctx>.go`.
2. **`internal/platform/` là hạ tầng, KHÔNG có route HTTP.** Có route thì đó là module, không phải platform (feature-flags → `internal/featureflag`, upload → `internal/upload`).
3. **Phụ thuộc chéo module khai bằng interface nhỏ, không export, ở phía dùng.** Constructor trả kiểu concrete.
4. **Mount route bằng đường dẫn đầy đủ.** Không bao giờ `r.Route("<tiền tố>")` trên tiền tố mà module khác cũng dùng. Đã tái hiện: hai module cùng `r.Route("/shops")` làm chi v5 panic `attempting to Mount() a handler on an existing path, '/shops'`. Tiền tố `/products` được product, review và product-image dùng chung; `/shops` được shop và voucher dùng chung.
5. **`cmd/api/router_test.go`:** `chi.Walk` phải thấy mọi rule `shadow`/`go` trong `routes.yaml`, và mọi route không nằm trong danh sách public phải trả 401 khi thiếu token.
6. **`internal/events/` là package lá**, gồm exchange, routing key và payload, mỗi context phát sự kiện có một file. Chỉ tạo khi có producer đầu tiên.
7. **Allowlist cạnh phụ thuộc ở mức module**, áp cả cho cạnh bên trong một context. Cạnh đã khai (`allowlistADR004` trong `test/arch/policy_test.go`, mỗi cạnh kèm lý do): `catalog/product → catalog/productview` (SP1 lát 1b.2, S23: route detail đọc `catalog.product_view` qua `productview.Reader`); `iam/auth → iam/rbac` (SP2 lát 2a, spec SP2 §3.2, A30: refresh, rồi login và register ở 2b, trả `permissions` như `AuthService` gọi `AuthzService.getPermissionsForRole`; `iam/auth` giữ `rbac.Module` qua interface nhỏ ở phía dùng). Cả hai một chiều.
8. **`db/ownership.yaml`:** chủ của từng bảng ở mức module, ngoại lệ ghi tới mức cột, `readers` cho đọc chéo. Test đỏ khi có bảng không chủ.
9. **Luật mức file:** `handler*.go` không import `*db` hay pgx; squirrel và SQL dựng bằng `fmt.Sprintf` chỉ được có trong `store_dynamic.go` (§7.6). Code SP0 duy nhất từng vi phạm luật này — internal/health/handler.go — đã được tách (Deps sang module.go, indicator sang checks.go), nên danh sách ngoại lệ của test/arch bắt đầu RỖNG.
10. **Cổng drift dùng `git status --porcelain`**, vì `git diff` bỏ qua file sinh mới chưa được track. Chạy lại bằng chứng "migration giả thì gate phải đỏ" trên đường dẫn mới.
11. **`spike/` là Go module riêng**, để ra khỏi `./...`: `go test ./...` và `go vet ./...` không còn compile code throwaway.
12. **Không tạo thư mục rỗng** cho đủ bộ golang-standards. `routes.yaml` và `sqlc.yaml` giữ ở gốc. `configs/`, `api/`, `build/`, `deployments/` chỉ tạo khi có file thật.

## 4. Cây thư mục

★ = có module của SP1.

```
flash-sale-golang/
├── .github/{CODEOWNERS, workflows/ci.yml}
├── cmd/
│   ├── api/{main.go, wire.go, wire_<ctx>.go, router_test.go}
│   └── shadowproxy/main.go
├── internal/
│   ├── events/                    package lá (tạo khi có producer đầu tiên, SP3/SP4)
│   ├── health/  proxy/            SP0, giữ nguyên
│   ├── platform/                  TẦNG 0: không import context nào, không có route HTTP
│   │   ├── authn/ clock/ config/ es/ httpx/ lifecycle/ log/ middleware/ mq/ obs/ pg/ redis/   (SP0)
│   │   ├── platformdb/            ← db/gen (sqlc, package platformdb)
│   │   ├── mirror/ ratelimit/ guard/ jsjson/ jsquery/ breaker/ pagination/                (SP1)
│   │   ├── jsbody/ audit/         (SP2 lát 2a: body-parser JSON; ghi platform.audit_logs)
│   │   └── authz/ (SP2 lát 2c) storage/ inbox/ … (tạo khi cần)
│   ├── iam/{internal/iamdb, auth, rbac, sellerapp}       auth, rbac: SP2 lát 2a; sellerapp: SP3
│   ├── catalog/                   schema catalog
│   │   ├── internal/catalogdb/    sqlc riêng vùng
│   │   ├── category/ ★ shop/ ★ product/ ★ productview/ ★ review/ ★
│   │   └── productimage/ stock/
│   ├── marketing/{internal/marketingdb, voucher}                                     SP3
│   ├── trading/{internal/tradingdb, cart, checkout, order, payment, refund, saga}     SP4
│   ├── flashsale/                 SP5 (context một module)
│   ├── search/ ★                  schema search (context một module)
│   ├── notification/  featureflag/  upload/                                          SP3–SP6
├── db/
│   ├── schema.sql                 (tự đủ từ R-42, PR #2)
│   ├── ownership.yaml
│   └── query/<ctx>/<module>[_<chủ đề>].sql
├── test/{arch, contract, golden, integration, shadow}/
├── scripts/  docs/
├── spike/                         Go module riêng; xoá sau SP6
└── go.mod go.sum Makefile routes.yaml sqlc.yaml .env.example
```

**Ánh xạ 27 module NestJS → Go**

| NestJS | Go | SP |
|---|---|---|
| category, shop, product, product-view, review | `catalog/{category,shop,product,productview,review}` | 1 (đọc), 3 (ghi) |
| search | `search` | 1 |
| auth · authz | `iam/auth` · `platform/authz` (cơ chế) + `iam/rbac` (dữ liệu) | 2 |
| seller-application · product-image · voucher · upload · admin, feature-flags · idempotency | `iam/sellerapp` · `catalog/productimage` · `marketing/voucher` · `upload` · `featureflag` · `platform/idempotency` | 3 |
| cart, checkout, order, payment, refund, saga · stock · outbox · jobs · messaging | `trading/*` · `catalog/stock` · `platform/outbox` · `platform/jobs` · `platform/{mq,inbox}` | 4 |
| flash-sale | `flashsale` | 5 |
| notification | `notification` | 6 |

**Chủ bảng hạ tầng dùng chung.** Sáu bảng, thuộc bốn chủ, mà ADR chưa ghi thẳng ở bản đầu, chốt trong `db/ownership.yaml` dựa trên bằng chứng từ code NestJS, chủ dự án duyệt 2026-09-19: `platform.file_objects`/`platform.file_references` → `platform/storage`; `platform.audit_logs` → `platform/audit`; `platform.processed_events` → `platform/inbox`; `iam.permissions`/`iam.role_permissions` → `iam/rbac`.

**DAG giữa các context.** Mũi tên đọc là "được phép import".

```
flashsale ──► trading ──► marketing/voucher
   │  │          │
   │  └──────────┴──► catalog/stock        iam/sellerapp ──► catalog/shop
   └──► featureflag                        search ──► catalog/productview
mọi context ──► platform, events       platform ──► events (chỉ vậy)
```

Đọc chéo schema được làm bằng **SQL trong file `.sql` của bên đọc**, kèm header `-- cross-read`, chứ **không** bằng import. Ví dụ review kiểm "đã mua" đọc `trading.orders`. Nếu biến chỗ này thành import thì DAG bị phá.

## 5. Luật đặt file

**Tên package** viết chữ thường, không gạch ngang, trùng tên thư mục. Đổi tên từ NestJS: `flash-sale→flashsale`, `product-view→productview`, `product-image→productimage`, `seller-application→sellerapp`, `feature-flags→featureflag`.

| Loại | Đặt ở |
|---|---|
| `main` của binary | `cmd/<bin>/main.go`, chỉ boot và lifecycle |
| Wiring | `cmd/api/wire.go`, `cmd/api/wire_<ctx>.go` |
| Module NestJS `X` | `internal/<ctx>/<x>/`; context chỉ có một module thì `internal/<x>/` |
| Đăng ký route + guard | `module.go` → `Mount(r)` bằng **đường dẫn đầy đủ** |
| Controller chính / phụ | `handler.go` / `handler_<tên>.go` |
| Nghiệp vụ, ranh giới tx | `service.go` / `service_<tên>.go`. Method tham gia tx của bên gọi nhận `pgx.Tx` và có hậu tố `Tx` |
| Query tĩnh | `db/query/<ctx>/<module>[_<chủ đề>].sql` |
| Code sqlc sinh | `internal/<ctx>/internal/<ctx>db/` · `internal/platform/platformdb/`. Không sửa tay |
| Bọc sqlc / pgx + squirrel viết tay | `store.go` / `store_dynamic.go`, chỉ khi gặp một trong 4 điều kiện §7.1 |
| Đọc bảng của module khác | File `.sql` của bên đọc, header `-- cross-read: <schema.table> (chủ: <ctx>/<m>)`, khai `readers` trong `db/ownership.yaml` |
| DTO JSON | `dto.go` |
| Interface cho dependency | Package **dùng**, không export, nhỏ |
| Consumer RabbitMQ / job nghiệp vụ | `consumer.go` / `jobs.go` của module xử lý |
| Exchange, routing key, payload | `internal/events/<ctx phát>.go` |
| Cơ chế dùng chung không có route | `internal/platform/<tên>/` |
| Unit test | `*_test.go` cạnh code |
| Integration mức store | `<module>/store_integration_test.go` |
| Integration xuyên context / hạ tầng | `test/integration/` |
| Golden / contract / kiến trúc | `test/golden/` / `test/contract/` / `test/arch/` |
| Code throwaway | `spike/` (Go module riêng) |
| Config vận hành, Dockerfile | Gốc repo, cho tới khi có ≥2 file cùng loại |

**Luật phụ thuộc** (máy ép):
1. `platform` không import context nào.
2. `<ctx>db` chỉ context đó import được (luật `internal/`, compiler ép).
3. Import chéo module phải có trong allowlist; import chéo context phải theo DAG.
4. `events` là lá.
5. Handler không chạm DB. `test/arch` ép ở hai mức:
   - **Import:** `handler*.go` không import `database/sql`, hệ pgx của jackc, `internal/platform/pg` hay package sqlc `*db`.
   - **Kiểu** (luật `L5-kieu`, từ SP1 lát 1a): `go/types`, với importer `"gc"` đọc export data của `go list -deps -export`, bắt mọi định danh trong `handler*.go` có object hoặc kiểu thuộc các package đó. Luật này bắt cả khi handler đi qua field của struct khai ở file khác, ví dụ `h.d.Pool.Exec(…)`. Không dùng importer `"source"`, vì riêng `internal/health` đã mất 2 phút 59 giây.
6. squirrel và SQL dựng lúc chạy (có `fmt.Sprintf` hay không) chỉ được có trong `store_dynamic.go`. `test/arch` ép bằng ba luật:
   - **Import** (`L6-squirrel`): chỉ file tên `store_dynamic.go` được import squirrel, kể cả file `_test.go`. Thư viện bên trong của squirrel (`github.com/lann/builder`, `github.com/lann/ps`) thì không file nào được import, kể cả `store_dynamic.go`: `builder.Set(b, "Limit", s)` ghi thẳng chữ SQL vào builder.
   - **Chữ SQL** (`L6-sql`, từ SP1 lát 1c.1, spec SP1 §12.2): `go/types` tìm mọi **sink DB** — hàm và method của `github.com/jackc/pgx…`, `database/sql` có tham số `string` tên `sql` hoặc `query`; mọi method `Exec|Query|QueryRow(context.Context, string, ...any)` bất kể package (bắt cả `DBTX` của sqlc và interface bọc viết tay); method của interface hay ràng buộc kiểu tự khai mà trùng tên và đúng tham số một sink (`Prepare` qua interface cục bộ); field `pgx.QueuedQuery.SQL`, `pgproto3.Parse.Query`, `pgproto3.Query.String` và mọi field chữ của `pgx.TxOptions` — `BeginQuery`, `CommitQuery`, `IsoLevel`, `AccessMode`, `DeferrableMode`: `BeginTx`/`Commit` chạy nguyên văn (literal, kể cả `&T` tỉnh lược trong `[]*T{{…}}` mà `gofmt -s` tự viết ra; gán; lấy địa chỉ); tên bảng và danh sách cột của `CopyFrom` (pgx, pgxpool, kể cả qua interface tự khai khớp — định danh được quote, nhưng bảng và cột là chữ SQL do bên gọi chọn). Trong MỌI file không `_test.go` ngoài cây `test/` — không chỉ `internal/`, `cmd/`: production import được mọi package trong module trừ `test/**` —, đối số chữ SQL của sink phải là **hằng biên dịch** (`CopyFrom`: literal toàn hằng `pgx.Identifier{"schema", "bảng"}`, `[]string{"cột", …}`): giá trị đi bằng tham số bind; định danh động chỉ dựng trong `store_dynamic.go`, qua `pg.IdentQuote`. Lấy giá trị hàm/method sink (`q := pool.Exec`) cũng đỏ: gọi qua giá trị hàm không lộ chữ SQL. Kiểm tại sink chứ không lần theo luồng `Sprintf → Exec`, nên mọi cách dựng chuỗi lúc chạy đều đỏ, có `Sprintf` hay không. File `_test.go` và cây `test/` được miễn.
   - **squirrel chỉ được DÙNG trong `store_dynamic.go`** (cũng `L6-sql`, đợt sửa sau review cuối 1c.1): ở file khác, mọi chỗ dùng squirrel đều đỏ, dù file không import squirrel (kiểu tự suy qua `:=`, alias khai ở `store_dynamic.go`) — gọi hay lấy giá trị hàm/method của squirrel (kể cả `ToSql`, kể cả qua interface/ràng buộc kiểu tự khai trùng tên và tham số một method squirrel), literal/chuyển kiểu/`make` kiểu của squirrel, ghi khoá/phần tử hay `append` vào map/slice của squirrel, dùng giá trị map squirrel. File khác chỉ được truyền builder/`Sqlizer` đi như **giá trị mờ**.
   - **Không kiểu tự cài** (cũng `L6-sql`): không kiểu nào (cấp package, cục bộ, generic, nhúng; file không `_test.go` ngoài `test/`) được cài `ToSql() (string, []interface{}, error)` của `squirrel.Sqlizer`, `ReplacePlaceholders(string) (string, error)` của `squirrel.PlaceholderFormat` hay `RewriteQuery` của `pgx.QueryRewriter`, trừ khi method đến từ chính pgx (`pgx.NamedArgs` nhúng) hay squirrel (method thăng cấp từ kiểu squirrel nhúng không phải tự cài — nhưng chính việc nhúng thì đỏ, bullet dưới). Lý do: squirrel chèn NGUYÊN VĂN chữ SQL mà `ToSql()` trả, kể cả ở vị trí bind (`Expr`, `Set`, `Values`) và phần tử `And`/`Or`, và gọi `ReplacePlaceholders` trên cả câu; pgx thay cả câu hằng của sink bằng chữ mà `RewriteQuery` trả khi một `QueryRewriter` đứng đầu tham số bind.
   - **squirrel chỉ được dùng TRỰC TIẾP** (cũng `L6-sql`, loại `cam`, lượt vá hẹp sau hai re-review của đợt sửa cuối 1c.1): (a) không kiểu struct nào — có tên hay ẩn danh, ở bất kỳ đâu (khai biến, field, tham số, literal, chuyển kiểu, đối số kiểu) — có field NHÚNG mà kiểu, sau alias và con trỏ, là kiểu của squirrel, hay (lồng) là kiểu struct của phần được xét có field nhúng như vậy; kiểu struct khai ngoài phần được xét (cây `test/`, thư viện ngoài) mà nhúng squirrel thì đỏ ở chỗ đầu tiên mỗi file dùng tới. `struct{ sq.Eq }` là `Sqlizer` mà squirrel không dựng: khoá ghi được qua field nhúng ngoài tầm luật (`json.Unmarshal`) rồi squirrel in nguyên văn, ở vị trí chữ lẫn vị trí bind — kể cả khi file không import squirrel mà nhúng qua alias (`type LocEq = sq.Eq` ở `store_dynamic.go`); nhúng builder hay interface của squirrel thì bọc giá trị squirrel thành kiểu không phải của squirrel. (b) Không lời khởi tạo generic nào (tường minh hay suy kiểu; generic khai ở file hay package nào) có đối số kiểu là hay CHỨA kiểu squirrel — qua con trỏ, slice, mảng, map, chan, field, chữ ký hàm, method/phần nhúng của interface, đối số kiểu, alias —, và không tham số kiểu khai trong file nào có ràng buộc nhắc kiểu squirrel (nhúng `sq.Sqlizer`, `~sq.Eq`, union, method, interface có tên nhắc squirrel): thân generic thao tác `T` như chính kiểu squirrel — `T(m)` từ map thường, `t[k] = v`, trả về `Sqlizer` — mà luật, xét theo kiểu tĩnh `T`, không thấy (kể cả `doi[eqAlias](m)` ở file không import squirrel, và `maps.Copy`/`slices.Insert` trên kiểu squirrel). Chốt "không xanh rỗng": go/types phải thấy ≥ 10 lời khởi tạo generic trên repo thật (17 lúc viết luật). **Tiền đề** của `L6-sql`, nhờ luật tự cài và hai luật này: trong tầm luật (khoảng trống ở dưới: `unsafe`, reflection, thư viện ngoài), mọi `Sqlizer`/`PlaceholderFormat` của code production là giá trị kiểu của squirrel dùng trực tiếp, dựng ở `store_dynamic.go` nơi mọi chữ SQL đi vào (vị trí chữ, khoá map) được kiểm, và mọi `QueryRewriter` là của pgx — nên luật nhận `ToSql()` gọi trên interface `sq.Sqlizer` ở sink, nhận kiểu có tên của squirrel ở vị trí chữ, và miễn tham số bind.
   - **Đường cấm hẳn** (cũng `L6-sql`, loại `cam`, từ đợt phá luật sau review cuối 1c.1): đường mà chữ SQL đi qua không kiểm được thì đỏ ở mọi file, không lần theo. (1) `sq.ConcatExpr` trong `store_dynamic.go` (ngoài đó đã là chỗ dùng squirrel): `concatExpr` là `[]interface{}` mà squirrel in nguyên văn phần tử `string`; kiểu nền trùng `[]interface{}` nên phần tử ghi được qua gán lại từ literal, chuyển kiểu, gán ngầm, `&x[i]`, `copy`, `slices.Insert/Replace`, hàm nhận `[]any` — dùng `sq.Expr` với chữ theo văn phạm. (2) Giao thức thô của pgconn: gọi hay lấy giá trị `PgConn.Frontend`, `PgConn.Conn`, `PgConn.Hijack` (kể cả qua interface tự khai khớp), ghi `pgconn.Config.DialFunc`/`BuildFrontend`/`AfterNetConnect` — thông điệp tự dựng (pgproto3, kiểu tự cài `FrontendMessage`, byte ghi thẳng `net.Conn`) tới thẳng Postgres, không qua sink nào. (3) Ghi field sink ngoài literal/gán/`&field`: chuyển kiểu sang kiểu có field sink (hay con trỏ tới nó) từ kiểu khác; kiểu struct, có tên hay không, trùng cấu trúc một kiểu sink bỏ qua tag (struct không tên gán thẳng được); `Decode`/`Unmarshal*` của kiểu sink; giá trị chứa kiểu sink qua con trỏ/slice/map/chan (field export) — `*pgx.QueuedQuery`, `*pgx.Batch`, `&opts` — truyền cho hàm ngoài module và ngoài pgx (`json.Unmarshal`, `reflect.ValueOf`…), cho hàm qua giá trị hàm hay method của interface, cho tham số interface/tham số kiểu, hay chuyển ngầm sang interface. Hàm của pgx và hàm của module nhận đúng kiểu thì luật thấy mọi lần ghi bên trong: qua.
   - **Trong `store_dynamic.go`** (cũng `L6-sql`): đối số của sink là hằng, hoặc kết quả thứ nhất của `ToSql()` của squirrel gán trong cùng hàm. **Vị trí chữ** của squirrel — mọi đối số trừ tham số bind theo tên (`value`; variadic `args`, `values`, `rest` của `Join*`/`Having`, `dest` của `Scan`) và `context`, cộng phần tử của `And`/`Or` (literal, `append`, ghi phần tử) — chỉ nhận: `string`/`[]string` đúng văn phạm xuất xứ; kiểu có tên của squirrel (kể cả không export như `dollarFormat` của `sq.Dollar`); kiểu cơ bản khác `string`. `any`, interface tự khai, struct tự viết… ⇒ đỏ. **Văn phạm xuất xứ**: ghép từ hằng, `pg.IdentQuote(…)`, phép `+` của chúng; biến cục bộ mà mọi phép gán — kể cả ghi phần tử `x[i] = …` của slice/mảng, `copy(x, …)` — đều như vậy, và slice/mảng đó không lộ ra bí danh (`y := x`, `x[a:b]`, `&x`, truyền cho hàm không phải squirrel/`pg.IdentQuote`, làm phần tử, return từ hàm lồng; ghi qua chỉ số lồng hạ biến gốc); hàm không export KHAI TRONG `store_dynamic.go` (không phải file khác cùng package) trả chữ như vậy, trừ hàm có kết quả đặt tên mà thân có `defer` hay hàm lồng. **Map squirrel** (`sq.Eq`, `sq.Lt`…) và con trỏ tới nó (`*sq.Eq` cũng là `Sqlizer`): khoá là chữ SQL (literal kể cả `&T` tỉnh lược `[]*sq.Eq{{k: v}}`, `x[k] = v`, `(*p)[k] = v`, literal map trong `sq.Eq(…)`); giá trị ở MỌI chỗ dùng (đối số, kể cả bind; phần tử; return; receiver `ToSql`; gán sang interface/field) phải sạch — literal, `make`, `new`, `&literal`, chuyển kiểu từ literal map, biến cục bộ mà mọi phép gán đều sạch; tham số, field, biến package, phần tử slice, `sq.Eq(m)` với `m` không phải literal ⇒ đỏ; truyền cho hàm ngoài squirrel (`maps.Copy`, `json.Unmarshal`…), đổi sang map thường, hay con trỏ vào interface ⇒ đỏ. **Vật chứa** map squirrel (S32, lát 1c.2) — biểu thức có kiểu CHỨA map squirrel qua con trỏ, phần tử slice/mảng/map/chan, field struct (kể cả nhúng, qua kiểu có tên của module, lồng), chữ ký hàm — bị xét như chính map squirrel ở mọi chỗ lọt: đối số của hàm/method ngoài squirrel (`json.Unmarshal(b, &ds)`, `rows.Scan(&ds)`, hàm của module, giá trị hàm, `panic`), chuyển (ngầm) sang interface hay tham số kiểu ⇒ đỏ (ở file khác: chỗ dùng squirrel). Map là kiểu tham chiếu: `ds := []sq.Eq{m}` mang đúng `m`, json dùng lại map có sẵn trong phần tử và ghi khoá vào `m`. Truy cập phần tử/field, `&x`, gán vào biến hay field kiểu vật chứa, phần tử của vật chứa khác, `len`/`append`/`copy`, `range`, đối số của squirrel thì không lọt: giá trị nhận được vẫn là vật chứa, xét ở chỗ nó được dùng, và phần tử lấy ra từ vật chứa không bao giờ sạch. `sq.And`/`sq.Or` và `[]sq.Sqlizer` không phải vật chứa (Sqlizer là interface). Lấy giá trị hàm của squirrel (`w := b.Where`) ⇒ đỏ. Cấm `.Limit()`/`.Offset()` của squirrel (in số vào chữ SQL, mỗi giá trị một câu trong cache mô tả câu lệnh của pgx); `LIMIT`/`OFFSET` đi bằng `Suffix("LIMIT ? OFFSET ?", …)`.
   - **Bảng mà SQL động chạm** (`so-huu-dong`, `test/arch/ownership_test.go`): quét mọi hằng chuỗi của `store_dynamic.go` — biểu thức **gập được** lớn nhất: hằng, phép `+`, `pg.IdentQuote`/`pgx.Identifier{…}` của toàn hằng, biến cục bộ và hàm không export khai trong file mà mọi nguồn là hằng (mọi giá trị có thể, ≤ 16; `+=`, ghi phần tử, `&x`, `copy`, `append` thì không gập), slice hằng trải vào `pg.IdentQuote(x...)`; các đoạn phần hằng của `pg.IdentQuote`/`pgx.Identifier` có phần không phải hằng; bỏ hằng ở vị trí bind (giá trị, không phải chữ SQL) —, tìm `<schema>.<bảng>` có trong `db/schema.sql`. Vì văn phạm chỉ nhận hàm khai trong `store_dynamic.go`, mọi mảnh chữ SQL mà file dùng nằm trong tầm quét. Module của file phải là chủ hoặc có tên trong `readers`; đọc chéo phải có comment đầu file `// cross-read: <schema.bảng> (chủ: <ctx>/<m>)`. **Câu ĐỌC cũng phải ghi `<schema>.<bảng>`** (S32, lát 1c.2; trước đó chỉ câu ghi): tên sau `FROM` (cả danh sách sau dấu phẩy), mọi dạng `JOIN`, `USING` của `DELETE`/`MERGE`, câu `TABLE`, phần tử đầu trong ngoặc bọc `JOIN`, kể cả hằng mà squirrel in ngay sau `FROM`/`JOIN` (`From`, `Join`, `LeftJoin`…) — thiếu schema thì bảng thật do `search_path` quyết định, luật không gán được chủ ⇒ đỏ. Trừ tên CTE mà một hằng của CÙNG file khai (`WITH <tên> AS [NOT] [MATERIALIZED] (`, `, <tên> AS (`; CTE `o` của listing), tên theo sau là `(` (hàm: `unnest(…)`) và `FROM (`/`JOIN (` (subquery); `FROM` của `EXTRACT`/`SUBSTRING`/`TRIM`/`OVERLAY(…)`, của `IS [NOT] DISTINCT FROM` không phải chỗ đặt bảng. Câu ghi trong hằng (kể cả `DELETE`/`INSERT`/`MERGE` đứng cuối hằng, thiếu bảng đích) và lời gọi đặt bảng đích — squirrel `Insert/Update/Delete/Replace`, `DeleteBuilder.From`, `InsertBuilder.Into`, `UpdateBuilder.Table` (kể cả trên builder rỗng), `CopyFrom` của pgx (INSERT, bảng từ literal `pgx.Identifier`) — qua đúng luật ghi (c) của `db/ownership.yaml`; hằng đích chỉ được coi là "chỉ làm đích ghi" khi là ĐÚNG một tên bảng, đuôi hay câu thứ hai trong nó được quét như mọi hằng. Hằng được tách token theo quy tắc từ vựng của Postgres 16 (`src/backend/parser/scan.l`) ở mọi chỗ mà lệch có thể giấu chữ SQL (lượt vá hẹp sau re-review 1c.1): khoảng trắng `[ \t\n\r\f\v]`; comment `--` kết thúc ở `\n` hay `\r`; comment khối lồng nhau; `E'…'` (`\` thoát ký tự sau), `U&'…'`, `B'…'`, `X'…'` là MỘT token chuỗi, chỉ ở đầu token (`xE'…'` là định danh `xE` rồi chuỗi thường); chuỗi nối qua xuống dòng giữ chế độ (`E'x'` + xuống dòng + `'…'` vẫn là `E'…'`), và trước xuống dòng đầu tiên chỉ nhận `[ \t\f]` và comment như `quotecontinue` (từ 1c.2); thẻ `$tag$` so theo byte (`$ư$` là thẻ); `$` thuộc định danh. SQL động chỉ đọc/ghi dữ liệu: hằng mở đầu bằng `ALTER`, `DROP`, `CREATE`, `GRANT`, `REVOKE`, `COPY`, `LOCK`, `CALL`, `VACUUM`, `ANALYZE`, `REINDEX`, `CLUSTER`, `CHECKPOINT`, `REASSIGN`, `COMMENT ON`, `REFRESH MATERIALIZED`, `SECURITY LABEL`, `IMPORT FOREIGN`, `DO $$…$$` (hay `DO E'…'`, `DO U&'…'`), `LOAD '…'`, hay có câu sau `;` không mở bằng `SELECT/WITH/INSERT/UPDATE/DELETE/MERGE/VALUES/TABLE` ⇒ đỏ — "mở đầu" là token đầu tiên không phải khoảng trắng hay comment (`\fDROP …`, `-- x\rDROP …` cũng đỏ) (trước đây `ALTER`/`DROP`/`COPY … FROM` trên bảng chỉ được đọc bị tính là một lần đọc). Tên bảng không đọc được thì đỏ: định danh `U&"…"`, hằng kết thúc bằng `<schema>.` hay bằng tên schema, bắt đầu bằng `.<bảng>` hay chỉ là một tên bảng — mảnh tên ghép lúc chạy mà phép gập không nối lại được (`pg.IdentQuote("catalog", t)`, `"catalog." + t`, `pg.IdentQuote("catalog")`, `[]string{"catalog", …}`). File có sink DB phải nhận ra ít nhất một bảng.
7. Chỉ `platform/clock` gọi `time.Now()` (đã có `scripts/lint-no-time-now.sh`).

Bốn luật bổ sung, cũng do `test/arch` ép:

8. Chỉ `internal/platform/**` và `internal/health` được import `internal/platform/platformdb`. Compiler không ép được điều này vì platformdb nằm ngay dưới `internal/` của gốc.
9. `cmd/shadowproxy` không phụ thuộc (kể cả gián tiếp) `internal/platform/{pg,redis,mq,es}` hay context nào; bao đóng phụ thuộc của nó cũng không được import trực tiếp (hay gián tiếp) DRIVER — đường dẫn bắt đầu bằng `github.com/jackc/pgx`, `github.com/redis/go-redis`, `github.com/rabbitmq/amqp091-go` hay `github.com/elastic/go-elasticsearch` (`test/arch/policy_test.go`, biến `shadowProxyCam` và `shadowProxyCanImport`). Tiền tố so bằng chuỗi thuần, không đòi ranh giới `/`, nên wrapper cùng tiền tố như `github.com/jackc/pgx-shopspring-decimal` cũng bị cấm. Lý do: proxy là đường cutover VÀ rollback của cả cuộc di trú, lỗi hạ tầng hay bug nghiệp vụ không được kéo chết nó. Từ SP1 lát 1a (R-12), luật duyệt cả bao đóng qua package **ngoài** module (dữ liệu `go list -deps`), nên driver bị kéo vào gián tiếp qua thư viện ngoài cũng đỏ. Ví dụ: `pgx-google-uuid` kéo theo `pgx/v5/pgtype`.
10. **6 override** kiểu ở cấp gốc `sqlc.yaml` phải còn đúng như vậy:
    - numeric → `decimal.Decimal`/`decimal.NullDecimal`;
    - uuid → `uuid.UUID`/`*uuid.UUID`;
    - timestamp → `time.Time`/`*time.Time`, từ SP1 lát 1a. Override nullable của timestamp phải viết **dạng object** `{import, type, pointer: true}`, vì với sqlc v1.31.1 dạng chuỗi `"*time.Time"` sinh ra `**time.Time`.

    Không mục `sql[]` nào tự khai `overrides` (override theo cột ở đó che được override gốc). `test/arch` đọc `sqlc.yaml` để ép điều này (`test/arch/codegen_test.go`, `kiemOverrideSqlc`). Code sqlc sinh cũng không được chứa `pgtype.UUID`/`pgtype.Numeric`/`pgtype.Timestamp` (so nguyên từ, để `pgtype.Timestamptz` không bị bắt nhầm), hay con trỏ kép `**`. Với `omit_unused_structs`, luật cấm kiểu trong code sinh chỉ có răng từ khi có query chạm cột kiểu đó. Trước lúc đó, phần đọc `sqlc.yaml` là thứ duy nhất có răng.
11. Chỉ `internal/platform/middleware`, `internal/platform/obs`, `internal/platform/ratelimit` và `cmd/api` được import `internal/platform/mirror`, **kể cả trong file `_test.go`** (spec SP1 §4.3). Lý do: cờ mirror là cách duy nhất để Go chạy khác đi giữa shadow và thật. Nếu nó được đọc ở chỗ không ai ngờ, "0 diff" không còn chứng minh được gì.

Luật bố cục (`bo-cuc`, cũng do `test/arch` ép): mỗi thư mục `internal/<x>` phải là context đã khai (hoặc `platform`, `events`, `health`, `proxy`); `internal/`, `internal/platform/` và `internal/<ctx nhiều module>/` không chứa file `.go`; dưới `internal/<ctx>/internal/` chỉ đúng thư mục `<ctx>db/` được chứa file `.go`. Package nằm dưới `internal/<ctx>/internal/` được coi là sqlc riêng vùng và miễn allowlist, nên code khác đặt ở đó sẽ lách luật 3.

Ngoại lệ (`ngoaiLeADR004`, hiện rỗng) miễn theo cặp (luật, package hoặc file), tức là miễn MỌI vi phạm của luật đó ở chỗ ấy. Không ngoại lệ nào miễn được lỗi của chính dữ liệu policy (DAG, allowlist, ngoại lệ).

Các luật ở mức package (1, 3, 4, 8, 9 ở trên) cũng phủ cả thư mục mà mọi file `.go` bị build tag loại trừ — `test/arch` tổng hợp package cho thư mục đó từ lượt quét file thay vì chỉ từ `go list` — trừ đúng một ngoại lệ: thư mục gốc của module.

**Khoảng trống đã biết của việc ép luật:**
- **SQL trong code Go chỉ được quét một phần.**
  - Đã đóng ở SP1 lát 1a: luật 5 **mức kiểu** (`L5-kieu`) bắt `h.d.Pool.Exec(…)` đi qua field của struct khai ở file khác.
  - Chuỗi SQL trong file `.go` khác `store_dynamic.go` (kể cả `store.go`) không được quét tìm bảng: luật `ownership` chỉ đọc file `.sql` tĩnh dưới `db/query/`, còn `so-huu-dong` chỉ đọc `store_dynamic.go`. Nhờ `L6-sql`, SQL trong các file đó chỉ còn là chuỗi hằng viết tay ở sink, và `store_dynamic.go` không lấy được mảnh chữ SQL nào từ các file đó (văn phạm chỉ nhận hàm khai trong chính `store_dynamic.go`). Hàm/procedure có ghi, và `COPY`/`CopyFrom` ở file khác `store_dynamic.go`, nằm ngoài luật (trong `store_dynamic.go`: `COPY` bằng SQL bị cấm, `CopyFrom` là INSERT).
  - `so-huu-dong` chỉ thấy tên bảng mà hằng — hay phép gập — để lộ. Còn lọt, có chủ đích: (a) helper nhận CẢ schema lẫn bảng qua tham số, gọi từ file khác (`pg.IdentQuote(sc, bg)` với cả hai là tham số: trong file không còn mảnh nào; `pagination.KeysetPrisma` dùng đúng mẫu này, bảng được quét ở `store_dynamic.go` của bên gọi) — cấm thì cấm luôn helper phân trang; (b) tên ghép qua đường phép gập không đi (ghi phần tử, `append`, field, biến quá 16 giá trị, tham số) mà không mảnh nào là tên schema hay tên bảng trọn vẹn — phải chẻ GIỮA định danh (`"cata"` + tham số + `"log.inventories"`), gượng ép, cần cố ý; (c) bảng mà Postgres chạm qua chuỗi (`query_to_xml('select … from catalog.x', …)`, `dblink`, `nextval('catalog.x_seq')`) hay thân hàm/procedure — chuỗi `'…'` không bị quét, dò hết thì phải hiểu ngữ nghĩa từng hàm. Viết tên bảng bằng MỘT hằng `"<schema>.<bảng>"` (như `pagination.KeysetPrisma`). Tên thiếu schema thì integration test cũng đỏ, vì `search_path` không có `catalog`. Báo nhầm có thể — viết lại câu chữ, hay dùng `pg.IdentQuote` đủ schema, bảng, cột: hằng không phải SQL (thông báo lỗi) trông như câu ghi/DDL, hay là tên schema/tên bảng đứng riêng (cột trùng tên bảng truyền cho helper); `u & "x"` (toán tử `&` với định danh trong nháy kép) bị báo là `U&"…"`. Module ghi mà không đọc vẫn phải có tên trong `readers` nếu bảng xuất hiện ngoài vị trí đích ghi (kể cả khi hằng đích mang thêm đuôi, hay tên bảng nằm ở biến khai trước lời gọi ghi). Mỗi bảng đọc chỉ báo ở dòng đọc đầu tiên; câu ghi báo ở mọi chỗ (hàm không export trả câu ghi: cả chỗ khai lẫn chỗ gọi).
- Luật `L6-sql` không thấy: `unsafe`, `//go:linkname`, và reflection trên giá trị mà luật không coi là chứa chữ SQL (giá trị chứa kiểu sink qua con trỏ đưa cho `reflect` thì đỏ); thư viện SQL khác ngoài pgx và `database/sql` (kể cả bản fork của squirrel ở đường dẫn khác); kiểu của thư viện ngoài cài `Sqlizer`/`PlaceholderFormat`/`QueryRewriter` (`go.mod` hiện không có thư viện nào như vậy ngoài squirrel và pgx); giá trị kiểu sink (`pgx.TxOptions`, `*pgx.QueuedQuery`) do thư viện ngoài DỰNG rồi trả về — kể cả pgx quét dòng DB vào nó (`pgx.RowToStructByName[pgx.QueuedQuery]`, chữ SQL "bậc hai" lấy từ dữ liệu) — luật chặn chiều đưa vào (kể cả `rows.Scan(q)`: pgx ghi vào tham số `any`), không chặn chiều nhận ra; file bị build constraint loại khỏi build mặc định (`go/types` không nạp; build production không dùng tag — `Makefile`, CI). Báo nhầm có thể của đường cấm hẳn: giá trị chứa kiểu sink đưa cho `fmt`/`slog` để log, struct của nghiệp vụ trùng cấu trúc `pgproto3.Query` (`struct{ String string }`), cột tên như từ khoá DDL (`cot("lock")`) — viết lại. Wrapper viết tay kiểu cụ thể thì luật xét lời gọi sink bên trong nó; wrapper qua interface chỉ gọi được method cùng tên và chữ ký, nên bị khớp theo tên và tham số. Văn phạm trong `store_dynamic.go` xét từng hàm, không theo thứ tự câu lệnh; chữ SQL đi qua field struct, biến package, giá trị hàm, bí danh slice/mảng hay tham số bị coi là không hợp lệ (báo nhầm thì viết lại cho đúng văn phạm). Mỗi đường lọt mà review cuối lát 1c.1, ba tác tử phá luật sau đó, và hai re-review sau đợt sửa đã chạy có ca tái hiện trên squirrel/pgx thật: `TestNapRepo_DotBienReviewerTrenDia`, `TestNapRepo_DotBienPhaLuatTrenDia`, `TestNapRepo_PhanLotReReviewTrenDia`.
  - ~~`so-huu-dong` **không gán chủ cho câu ĐỌC dùng tên bảng không schema** (`SELECT … FROM inventories`; chỉ câu ghi mới đòi `<schema>.<bảng>`)~~ — **phần tên bảng đóng ở SP1 lát 1c.2 (Task 1, S32):** câu đọc cũng phải ghi schema, trừ tên CTE khai trong một hằng của cùng file (luật 6 ở trên). Còn lại, có chủ đích: tên CTE được nhận theo từ vựng ở MỌI hằng của file — câu không có `WITH` đó (hay một hằng khai giả `, inventories AS (`) mà đọc tên ấy thì luật không thấy; mảnh hằng đứng SAU phần không gập được trong đối số `From`/`Join` (`pg.IdentQuote(t) + ", inventories"`) không được xét như danh sách FROM — cùng lớp với tên bảng ghép lúc chạy, cần cố ý; `search_path` mặc định không có `catalog` nên integration test đỏ. Báo nhầm có thể: hàm SQL không ngoặc sau `FROM` (`FROM current_date`) — viết lại. `search_path` vẫn quyết định hàm, kiểu, toán tử không schema (và tên CTE giả ở trên): `SET search_path` ở ĐẦU hằng không đỏ (không phân biệt được với mảnh UPDATE `" SET cột = ?"`; sau `;` thì đỏ), và `RuntimeParams` của pgx — cấu hình pool, ngoài `store_dynamic.go` — đặt được `search_path` lẫn `standard_conforming_strings` (`off` thì `\` trong `'…'` là ký tự thoát như `E'…'`, bộ tách token lệch). Hai điểm này (đặt `search_path`, `standard_conforming_strings`) vẫn mở sau 1c.2.
  - Khoảng trống mới, có chủ đích (lượt vá hẹp): (a) mỗi hằng — biểu thức gập được lớn nhất — được tách token từ trạng thái đầu; mảnh ghép lúc chạy qua đường phép gập không đi (`+=`, ghi phần tử, `append`…) mà kết thúc giữa chuỗi/comment/chuỗi dollar, hay tách tiền tố `E`/`U&` khỏi dấu nháy, đổi cách Postgres đọc mảnh sau — cùng lớp với tên bảng chẻ giữa định danh (gap (b) ở trên), cần cố ý; bắt được thì phải lần trạng thái lexer qua luồng ghép chuỗi. (b) `timLenhCam` chỉ xét từ khoá mở câu: câu bọc (`EXPLAIN ANALYZE CREATE TABLE … AS`, `PREPARE … AS`) và `SET`/`RESET` ở đầu hằng không đỏ — cần hiểu văn phạm, không phải từ vựng; code review chặn. Cùng lớp (track A phát hiện lúc soạn plan SP1 lát 1c.2): `SELECT … INTO bảng_mới FROM …` trong `store_dynamic.go` — tương đương `CREATE TABLE … AS` — mở bằng `SELECT` nên `timLenhCam` không đỏ, và `so-huu-dong` không coi tên sau `INTO` của `SELECT` là đích ghi (`INTO catalog.x`, `INTO x`, `INTO TEMP x` đều qua): SQL động tạo được bảng mà không luật nào thấy. Cũng như câu bọc, code review chặn. (c) Luật khởi tạo generic không mở kiểu nền của kiểu có tên: kiểu (không generic) có FIELD kiểu squirrel làm đối số kiểu thì qua — thân generic không với tới field qua `T`; mọi đường cấu trúc tới kiểu squirrel cần một đối số kiểu khác mang thẳng kiểu đó (đỏ). (d) Struct khai ngoài phần được xét chỉ được mở khi package của nó có squirrel trong bao đóng import (`types.Package.Imports()` của export data). ~~(e) **Map squirrel sạch bị ghi khoá qua vật chứa** (tác tử phá luật sau lượt vá hẹp, tái hiện trên `94a15ba`): `m := sq.Eq{}; ds := []sq.Eq{m}; json.Unmarshal(b, &ds)` rồi dùng `m` — json ghi khoá vào đúng map `m` vì dùng lại map có sẵn trong phần tử; cũng vậy với `[1]sq.Eq{m}` và `struct{ E sq.Eq }{E: m}`. Luật map sạch chỉ xét biểu thức CÓ KIỂU map squirrel (hay con trỏ tới nó), còn `&ds` có kiểu `*[]sq.Eq`. Cần cố ý (đặt map vào vật chứa, decode vật chứa, dùng biến gốc); code thật không đưa vật chứa map squirrel ra hàm nào. Hướng vá: coi biểu thức có kiểu CHỨA map squirrel như chính map squirrel ở mọi chỗ lọt (hàm ngoài squirrel, interface, tham số kiểu, `&x`) — bắt buộc làm ở 1c.2, trước `store_dynamic.go` thứ ba (§8 mục 3).~~ **Đóng ở SP1 lát 1c.2 (Task 1, S32):** luật vật chứa map squirrel (luật 6 ở trên); ba biến thể nguyên văn đỏ trong `TestNapRepo_NenS32TrenDia`. Còn lại: vật chứa vào interface bị coi là lọt kể cả khi bên nhận chỉ đọc (`fmt`, `slog`) — báo nhầm thì viết lại; reflection và `unsafe` vẫn là khoảng trống chung của luật 6. ~~(f) Nối chuỗi qua xuống dòng (`quotecontinue` của scan.l) nhận cả `\v` trước dấu xuống dòng, trong khi Postgres chỉ nhận `[ \t\f]`: `E'x'\v\n'a\' …` bị tách token như một chuỗi `E` nối tiếp nên giấu phần sau — Postgres thì báo lỗi cú pháp (hai hằng chuỗi liền nhau), không câu nào chạy, nên không khai thác được.~~ **Đóng ở SP1 lát 1c.2 (Task 1):** `noiTiep` chỉ nhận `[ \t\f]` và comment trước xuống dòng đầu tiên, sau đó mọi khoảng trắng, đúng `quotecontinue`; đột biến nguyên văn của re-review (`mutX11`) đỏ trong `TestNapRepo_NenS32TrenDia`.
- Phía ĐỌC chéo schema (`readers`) của file `.sql` tĩnh chưa bị ép; chỉ phía ghi. Với SQL động, `so-huu-dong` ép cả phía đọc.
- Với `omit_unused_structs`, nửa sqlc của cổng drift chỉ phản ứng khi schema đổi ở bảng/enum mà query đang dùng; bảng mới chưa ai query chỉ bị nửa `db/schema.sql` bắt.
- Luật `ownership` (c) ép quyền ghi CHÉO CONTEXT (do compiler bảo chứng: package sqlc của mỗi context nằm ở `internal/<ctx>/internal/<ctx>db`, code ngoài context không import được), và TRONG một context, từ SP1 lát 1a, ép theo **method sinh**: module X chỉ được gọi method sqlc sinh từ `db/query/<ctx>/X[_<chủ đề>].sql`. Luật kiểm theo tên trên AST, nên có thể báo nhầm khi một method viết tay trùng tên với method sinh của module khác trong cùng context.
- Luật 3 chỉ xét import TRỰC TIẾP của package nằm trong context. Cạnh chéo module có thể ẩn qua một package trung gian ngoài `internal/` — vd module A import helper `test/**` (trong file test), helper đó import module B — và allowlist/DAG không thấy. `internal/health` import context cũng không bị luật nào xét (luật 1 chỉ áp cho platform, luật 3 chỉ cho package trong context).
- Luật `ownership` (c) không đếm đủ hai dạng ghi: thân `DO $$…$$` là một token chuỗi với bộ tách token, nên câu ghi bên trong không được thấy; `TRUNCATE … CASCADE` chỉ được tính cho các bảng liệt kê, trong khi `CASCADE` xoá cả hàng của bảng khác (có thể của chủ khác) có khoá ngoại trỏ tới.
- Danh sách module đã đóng từ SP1 lát 1a (`moduleADR004` trong `test/arch/policy_test.go`): gõ nhầm `owner`/`writers`/`readers` sẽ đỏ ngay. Danh sách chưa bị ép khớp với thư mục thật, vì module tương lai được khai trước.

**Ai ép luật nào.** Luật 2 do compiler ép. Luật 7 do `scripts/lint-no-time-now.sh` ép, chạy trong `make lint` (CI job `unit` gọi `make lint`), không phải `test/arch`. Các luật 1, 3, 4, 5 (mức import và mức kiểu), 6 (`L6-squirrel`, `L6-sql`, `so-huu-dong`), 8, 9, 10, 11, luật bố cục và các luật của `db/ownership.yaml` do `test/arch` ép, chạy trong `go test ./... -short`, tức là cả trên CI job `unit`.

## 6. Hệ quả và rủi ro

- **Khoảng cách L2 và L1 hẹp** (79.2 so với 76.3), và phụ thuộc trọng số. Nếu thực tế cho thấy nghi lễ quá nặng thì L1 là đường lùi, với chi phí di chuyển thấp.
- **Context chỉ khớp schema một phần.** Schema `platform` chia cho platform, notification và featureflag; `marketing` chia cho voucher và flashsale. Vì vậy `ownership.yaml` phải theo **từng bảng**, không chỉ theo schema.
- **Đọc chéo schema là khớp nối ngầm** (ít nhất 9 chỗ). Test chỉ ép được phía **ghi**; phía đọc giữ trật tự bằng header và `readers`.
- **Dùng chung `pgx.Tx` xuyên context** nghĩa là đây là modular monolith, không phải bounded context tự trị kiểu DDD. Tách thành service riêng về sau sẽ phải thiết kế lại thành saga.
- **Enum bị nhân bản** khi hai package sqlc cùng đọc một kiểu. Phải dùng kỷ luật ép `::text` khi đọc chéo.
- **`GET /health`:** P5 (`StripSlashes`) đã xong ở SP1 lát 1a. Từ đó health mount bằng đường dẫn đầy đủ như mọi module, và đi qua `guard.Public()` (rate limit) như Nest.
- **Flash-sale ghi `catalog.inventories` ở 6 chỗ.** API của `catalog/stock` phải phủ đủ cả 6 chỗ trước SP5.

## 7. Triển khai

Một PR "bố cục" **trước dòng code SP1 đầu tiên**. Đây là lúc rẻ nhất, vì SP0 chưa có module domain nào:

- `git mv db/gen internal/platform/platformdb`; `db/query/health.sql` → `db/query/platform/`; `sqlc.yaml` chuyển sang nhiều package, 4 override đưa lên cấp gốc.
- Code SP0 phải chạm 3 file: import ở `internal/health/handler.go`, tách `buildRouter` ra `cmd/api/wire.go`, và một comment ở `enum_drift_test.go`.
- Các file mới: `spike/go.mod`, `test/arch/*`, `db/ownership.yaml`, `.github/CODEOWNERS`, `cmd/api/router_test.go`.
- `Makefile` và `ci.yml`: cổng drift chuyển sang `git status --porcelain`. **Sửa luôn lỗi gofmt vô hiệu trong `make lint`**: `(! read)` dưới dash luôn exit 0; CI không bị vì chạy bash.
- Spec §4.1/§4.2 trỏ về ADR này. Chạy lại bằng chứng ADR-002 trên đường dẫn mới. (Khi triển khai, việc này được thay bằng canary query; lý do ở "Kết quả triển khai" bên dưới.)

Kế hoạch chi tiết (TDD, từng bước) sẽ được viết vào `docs/superpowers/plans/` sau khi ADR này được duyệt.

### Kết quả triển khai

**Danh sách commit** (nhánh `bo-cuc-l2`, base `783dabd`):

- `e49bb61` fix(lint): bước gofmt của make lint đỏ thật dưới dash; CI gọi make
- `0e5a0fb` build(spike): spike/ thành Go module riêng, ra khỏi ./...
- `20507b3` refactor(sqlc): code sinh sang internal/platform/platformdb, sqlc.yaml theo context
- `c9c02a6` ci(drift): cổng drift bằng git status --porcelain; test-int phủ ./internal/...
- `ac984b2` refactor(health): handler.go chỉ còn HTTP — phần chạm DB sang checks.go
- `bf059cf` test(arch): ép luật phụ thuộc ADR-004 bằng test Go thuần
- `6d320e7` test(arch): sửa I1, I2 — thư mục build-tag loại trừ, driver trực tiếp shadowproxy
- `de4a08c` test(arch): db/ownership.yaml — chủ từng bảng + luật ghi
- `7461e74` fix(arch): IS DISTINCT FROM lexer bug + giới hạn rule (c) doc
- `17282e6` docs(arch): chỉ rõ luật (c) ĐỀ ĐẢM BẢO ACROSS CONTEXTS (compiler-backed)
- `ffd1cc5` refactor(api): dựng router ở cmd/api/wire.go; router_test ép routes.yaml + 401
- `c227707` docs(adr-004): ghi nhận triển khai bố cục L2+; thêm CODEOWNERS
- `2e07b5a` fix(adr-004): sửa số bảng hạ tầng (6, không phải 4) + bỏ lặp "bằng bằng chứng"

Đợt sửa sau final review của cả nhánh:

- `19d004d` fix(arch): L5 cấm handler import internal/platform/pg; ADR ghi rõ L5 chỉ kiểm import
- `7cdddd9` test(arch): ép 4 override cấp gốc của sqlc.yaml (luật 10 có răng ngay hôm nay)
- `4929748` fix(arch): shadowproxy cấm cả Elasticsearch và wrapper driver cùng tiền tố
- `fb8410a` fix(arch): ngoại lệ không che được vi phạm policy; bo-cuc phủ internal/<ctx>/internal/
- `8d72942` fix(arch): ownership dẫn context từ policy, chặn luật (c) xanh rỗng, comment tiếng Việt
- `1f64b64` test(api): khoá "không đổi HTTP" trong CI — router thật so byte với golden NestJS
- commit này: `docs: dọn comment cũ, ADR-004 ghi đúng ai ép luật nào, khoảng trống và việc bắt buộc SP1`

Các hash trên đúng khi PR được merge bằng merge commit (như PR #1 `b28edda` và PR #2 `b4cc029`); nếu squash thì hash đổi, tra lại theo tiêu đề commit.

**Bằng chứng RED/GREEN** (trích từ báo cáo từng task, `.superpowers/sdd/2026-09-18-bo-cuc-l2/task-*-report.md`):

- **Task 1 — gofmt.** Cổng cũ luôn xanh dù có file chưa format: dưới dash, `read` không tên là lỗi cú pháp và `!` lật kết quả thành 0. RED (file `func   X( ) {}` chưa format): `make lint exit=0`. GREEN sau khi đổi cổng gofmt sang kiểm bằng `find`: `make lint exit=2`, in đúng tên file chưa format.
- **Task 2 — spike.** RED: `go list ./... | grep -c spike` = `2` (hai package throwaway compile trong `./...` gốc). GREEN: `0`, sau khi `spike/` thành Go module riêng (`spike/go.mod`) và `coder/websocket` rời `go.mod` gốc.
- **Vì sao không chạy lại "migration giả ⇒ đỏ" của ADR-002 (§3 ý 10, §7).** Với `omit_unused_structs` và query duy nhất là `SELECT 1`, một migration giả (thêm bảng) KHÔNG đổi code sqlc sinh, nên nửa sqlc của cổng xanh — đó là hành vi đúng, không chứng minh được gì về cổng. Nửa `db/schema.sql` của cổng (job `schema-drift`: sinh lại snapshot từ Prisma migrations rồi `git diff --exit-code db/schema.sql`) KHÔNG đổi đường dẫn hay lệnh trong PR này (`scripts/` không đổi), nên bằng chứng R-42/ADR-002 cho nửa đó vẫn đúng nguyên. Nửa sqlc — thứ PR này thật sự đổi: nhiều package, `git status --porcelain` — được chứng minh bằng canary query ở Task 4 ngay dưới đây.
- **Task 4 — cổng drift porcelain.** RED: `git diff --exit-code -- internal db` báo `exit=0` (XANH GIẢ) dù có 2 file sinh mới hoàn toàn CHƯA track (`?? db/query/platform/zz_canary.sql`, `?? internal/platform/platformdb/zz_canary.sql.go`) — `git diff` bỏ qua file untracked, `git status --porcelain` bắt được cả hai. GREEN: `make sqlc-drift` trên cây sạch → `exit=0`; dựng lại canary → `exit=2` kèm đúng hai dòng `??` ở trên; dọn canary → cây sạch, lại `exit=0`.
- **Task 6 — luật L5 thật + fix round 1.** RED trên repo thật (chèn `_ "github.com/jackc/pgx/v5/pgxpool"` vào `internal/health/handler.go`): `[L5-handler] internal/health/handler.go: import "github.com/jackc/pgx/v5/pgxpool" — handler không chạm DB, đi qua service (ADR-004 §5 luật 5)`. Fix round 1: (I1) thư mục mà mọi file bị build tag loại trừ trước đó VÔ HÌNH với luật mức package vì `napRepo` chỉ tổng hợp từ `go list` — sửa để tổng hợp thêm từ lượt quét file; (I2) `cmd/shadowproxy` import thẳng driver (`pgx`, `go-redis`, `amqp091-go`) trước đó lọt qua luật `shadowproxy` (chỉ xét package trong module) — sửa để kiểm cả import ngoài module của bao đóng phụ thuộc.
- **Task 7 — bảng mất chủ + fix round 1.** RED: xoá mục `catalog.categories` khỏi `db/ownership.yaml` → `db/schema.sql:437: bảng catalog.categories chưa có chủ trong db/ownership.yaml`. Fix round 1 (I1): `docCotSet` dừng đọc cột SET tại từ khoá `FROM`, kể cả khi `FROM` là một phần của `IS [NOT] DISTINCT FROM` trong biểu thức, nên một cột UPDATE ngoài grant đứng sau `IS DISTINCT FROM` bị bỏ sót (RED: "mong 1 lỗi, có 0"); sửa bằng cách phân biệt `FROM` mệnh đề với `DISTINCT FROM` biểu thức, GREEN lại.

**Số liệu cuối** (chạy trên nhánh `bo-cuc-l2` sau khi cả 9 task đã có mặt, Task 9 §"Kiểm cả gói lần cuối"):

- `go build ./... && make lint && make test`: XANH — `go vet`, `lint-no-time-now.sh` và toàn bộ package của `go test ./... -short` đều `ok` hoặc `[no test files]`, không có `FAIL` (bao gồm `test/arch`, ép mọi luật ở mục 5).
- `make test-int` (nạp `.env`, unset `RUN_CROSS_BACKEND`/`GO_UPSTREAM`, NestJS không chạy): 112 `PASS`, đúng 1 `SKIP` (`TestAuthn_TokenNestJS_GoVerifyDuoc`, test xuyên backend cần NestJS đang chạy), 0 `FAIL`.
- `make sqlc-drift`: `exit=0` trên cây đã commit.
- `go list ./... | grep -c spike`: `0`.

Sau đợt sửa final review (báo cáo `.superpowers/sdd/2026-09-18-bo-cuc-l2/final-fix-report.md`): `go build ./... && go vet ./... && make lint && make test` XANH; `make test-int` vẫn 112 `PASS`, 1 `SKIP` (cùng test), 0 `FAIL` — các test mới nằm ở `test/arch` và `cmd/api`, ngoài phạm vi `make test-int`.

## 8. Việc bắt buộc khi vào SP1

Các khoảng trống ở §5 không được để trôi qua SP1. Mỗi mục có mốc riêng:

1. **Kiểm luật 5 có kiểu** — trước handler đầu tiên. **XONG ở SP1 lát 1a (Task 11):** luật `L5-kieu`, dùng `go/types` với importer `"gc"` trên export data. Importer `"source"` mất 2 phút 59 giây cho riêng `internal/health`.
2. **Luật (c) theo method sinh mà module gọi** — cùng query thật đầu tiên: module X chỉ được gọi method sqlc sinh từ `db/query/<ctx>/X[_<chủ đề>].sql`, không chỉ suy chủ từ tên file. **XONG ở SP1 lát 1a (Task 12).**
3. **Analyzer `fmt.Sprintf`-SQL** (nửa sau luật 6, spec §7.6) — trước SQL dựng động đầu tiên. **XONG ở SP1 lát 1c.1**, trước `store_dynamic.go` đầu tiên: luật `L6-sql` (cả hai nửa) và `so-huu-dong`. Ca dương thật duy nhất lúc viết luật, `internal/platform/pg/selftest.go`, đổi sang câu hằng có bind; danh sách ngoại lệ vẫn rỗng. Đợt sửa sau review cuối 1c.1 làm kín ranh giới (luật 6 ở §5): squirrel chỉ được DÙNG — không chỉ import — trong `store_dynamic.go`; cấm kiểu tự cài `Sqlizer`/`PlaceholderFormat`/`QueryRewriter` và `lann/builder`; kiểu ở vị trí chữ; map squirrel phải sạch; văn phạm chỉ nhận hàm khai trong `store_dynamic.go`; kín bí danh slice/mảng, `copy`, chỉ số lồng, `defer` sửa kết quả; field sink của pgx; gọi qua interface/ràng buộc tự khai; giá trị hàm sink; phạm vi mọi file ngoài `test/`; `so-huu-dong` thấy đích ghi đổi qua `From/Into/Table` và tên bảng ghép. Đợt phá luật sau đó (ba tác tử, 15 đường lọt) đóng thêm: cấm `sq.ConcatExpr`, giao thức thô của pgconn và mọi đường ghi field sink ngoài tầm luật (loại `cam`); field chữ của `pgx.TxOptions` và bảng/cột của `CopyFrom` là sink; literal `&T` tỉnh lược; con trỏ tới map squirrel và map squirrel nhúng; `so-huu-dong` gập hằng qua biến/hàm cục bộ, bỏ hằng ở vị trí bind, đỏ với mảnh tên bảng rời, quét hằng đích ghi mang đuôi, coi `CopyFrom` là ghi, cấm DDL/`COPY`/quyền/bảo trì trong SQL động. Mỗi đường lọt reviewer và tác tử đã chạy có ca tái hiện trên squirrel/pgx thật (`TestNapRepo_DotBienReviewerTrenDia`, `TestNapRepo_DotBienPhaLuatTrenDia`); hai `store_dynamic.go` thật không đổi. Lượt vá hẹp sau hai re-review (6 phần lọt R1–R6) đóng thêm: squirrel chỉ được dùng trực tiếp — struct nhúng kiểu squirrel và generic mang kiểu squirrel (khởi tạo lẫn ràng buộc) là `cam`; bộ tách token của `so-huu-dong` theo `scan.l` của Postgres 16 (khoảng trắng `\f`/`\v`, comment `--` kết thúc ở `\r`, lệnh cấm sau khoảng trắng lạ, chuỗi `E'…'` nối qua xuống dòng, thẻ dollar theo byte, `DO E'…'`); ca tái hiện `TestNapRepo_PhanLotReReviewTrenDia`; hai `store_dynamic.go` thật vẫn không đổi. **XONG ở 1c.2 Task 1** (S32), trước `store_dynamic.go` thứ ba (listing): khoảng trống (e) ở §5 — vật chứa map squirrel (`[]sq.Eq{m}`, `[1]sq.Eq{m}`, `struct{ E sq.Eq }{E: m}` rồi `json.Unmarshal(b, &vậtChứa)`) bị xét như chính map squirrel ở mọi chỗ lọt; `so-huu-dong` đòi schema cho câu ĐỌC, trừ tên CTE khai trong hằng của cùng file (CTE `MATERIALIZED` của listing), kể cả hằng ở `From`/`Join` của squirrel (chốt mới `soViTriBangToiThieu`); lệch từ vựng (f) sửa theo `quotecontinue`. Ca tái hiện nguyên văn: `TestNapRepo_NenS32TrenDia`; hai `store_dynamic.go` thật không đổi. Ba chốt "không xanh rỗng" của `test/arch` **XONG ở 1c.2 Task 3**, cùng `store_dynamic.go` thứ ba (`internal/catalog/productview`, `Reader.FindAllCursor` của listing): `soStoreDynamicToiThieu` 2 → 3, `soSinkToiThieu` 20 → 21, `soViTriBangToiThieu` 1 → 5.
4. **Danh sách module đóng** — trước query thật đầu tiên: luật `ownership` (b) từ chối module không có trong danh sách, để gõ nhầm `owner`/`writers`/`readers` đỏ ngay. **XONG ở SP1 lát 1a (Task 12).**
5. **Service RabbitMQ trong job CI `integration`** — khi `store_integration_test.go` đầu tiên cần MQ (job hiện chỉ có `postgres` và `redis`). Không kích hoạt trong SP1, vì read path không dùng MQ.
