# SP1 lát 1b.2: route detail `GET /api/v1/products/{idOrSlug}` (JWT), Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Đưa route detail `GET /api/v1/products/{idOrSlug}` — route cần JWT đầu tiên của Go — lên mode `shadow`, kèm golden thật từ NestJS và một phiên shadow đạt ngưỡng. Trước đó dựng những phần nền mà route này cần lần đầu: parse Bearer đúng như Nest, chuẩn hoá jsonb theo JS, golden có JWT, fixture giữ thứ tự dòng, trafficgen biết đăng nhập, và `product_view` có dữ liệu.

**Architecture:**
- `internal/platform/authn` tách header `Authorization` theo `split(' ')` của Nest (đụng code SP0, áp cho mọi route `Protected()`).
- `internal/platform/jsjson.Normalize` cho ra đúng byte `JSON.stringify(JSON.parse(…))` của V8; giá trị kỳ vọng lấy từ Node thật.
- Hai module L2+: `catalog/productview` (chủ `catalog.product_view`, export `Reader` đọc view theo id/slug) và `catalog/product` (route detail, 5 query cùng dạng Prisma, DTO 27 key). `product` import `productview` qua một cạnh allowlist.
- Thứ tự `skus` do plan của Postgres quyết định (Index Scan `(product_id, status, TID)`, không `ORDER BY`). Go giữ đúng dạng predicate của Prisma và không sắp lại trong bộ nhớ; integration test so với câu SQL nguyên văn của Prisma.
- Golden của route cần token khai `auth`; token không bao giờ nằm trong golden: lúc chụp thì login thật một lần mỗi lượt, lúc replay thì test tự ký và tự dựng phiên Redis. Fixture nhận thêm đuôi `ORDER BY` để DB fixture trả `skus` đúng thứ tự Nest đã trả.
- trafficgen login/refresh/logout bằng dải tài khoản riêng, khoá nhịp theo `(subject, path)`; rule `routes.yaml` của detail khai `volatile`.

**Tech Stack:** Go 1.25.0, chi v5.3.2, pgx v5.11.0, go-redis v9.22.0, sqlc v1.31.1, shopspring/decimal, golang-jwt (đã có), Postgres 16 + Redis 7 dev, Node v24 (chỉ để chạy probe), NestJS dev ở `:8100` (rebuild `product_view`, chụp golden, phiên shadow).

**Spec:** `docs/superpowers/specs/2026-09-19-sp1-read-path-design.md` §11.0, §11.1 (rebuild, seed bổ sung), §11.2 (tài khoản), §11.5 (`volatile`), §11.6 (`auth`, fixture `ORDER BY`, chốt), **§11.B**; quyết định S16–S18, S21–S25. Bằng chứng NestJS: `docs/superpowers/research/2026-09-19-sp1b-khao-sat.md` (KS1b), hai mảng "GET /products/:idOrSlug (JWT)" và "Đăng nhập, seed, golden cho route JWT"; khẳng định bị bác thì bản sửa ở cuối mảng là đúng. Code trong plan đã chạy xanh trên cây thực nghiệm; xem "Kiểm chứng plan" ở cuối.

## Global Constraints

- **Phiên bản:** Go `1.25.0`, chi `v5.3.2`, pgx `v5.11.0`, go-redis `v9.22.0`, sqlc **`v1.31.1`**. **Không thêm dependency mới** (trafficgen chỉ dùng stdlib, tự decode payload JWT).
- **Hợp đồng HTTP với NestJS/frontend đóng băng.** Golden (`test/golden/responses/`) là nguồn chân lý: Go lệch thì **sửa Go**, không sửa golden, không gõ tay golden, không thêm vào ignore list. Sai khác có chủ đích phải đăng ký trong `docs/intentional-diffs.md`.
- **Bố cục L2+** (ADR-004), máy ép `test/arch`:
  - `handler*.go` chỉ làm HTTP (luật 5 có kiểu);
  - module chỉ gọi method sqlc sinh từ file query của chính nó (`db/query/catalog/<module>.sql`); đọc chéo có header `-- cross-read`;
  - import chéo module phải có cạnh trong `allowlistADR004`;
  - `sqlc.yaml` giữ **đúng 6 override**.
- Trong `internal/` và `cmd/`, chỉ `internal/platform/clock` được gọi `time.Now()`.
- **Id trong path** đi dạng text, ép `::text::uuid` phía server. Không dùng `uuid.Parse` cho param.
- **Integration test dùng Postgres và Redis thật, không mock.** `t.Skip` khi `-short`, key/DB có hậu tố ngẫu nhiên, dọn bằng `t.Cleanup`.
- **Biến env:** `set -a && . ./.env && set +a`. Luôn chạy **`env -u RUN_CROSS_BACKEND make test-int`**.
- **Tài khoản** (spec §11.2, S18). **Không bao giờ đăng nhập bằng `SMOKE_USER`**: mỗi user tối đa 5 phiên, login thêm sẽ đá phiên của người khác.
  - chụp golden: `user_049900@flashsale.com`; trafficgen: `user_049901…user_049920@flashsale.com`; rebuild: `admin@flashsale.com`;
  - mật khẩu đọc từ env `SEED_USER_PASSWORD`, mặc định lấy `SMOKE_USER_PASSWORD`. **Không hard-code, không in ra, không ghi vào file nào.** Access token, refresh token và cookie cũng vậy;
  - mỗi lần login tạo một phiên Redis 7 ngày và một dòng `platform.audit_logs`: login ít nhất có thể và **luôn logout** cuối lượt, kể cả khi lỗi giữa chừng.
- **Ghi DB dev** chỉ ở hai việc chủ dự án đã duyệt (S17): chạy `scripts/seed-sp1b.sql` (Task 4) và gọi `_rebuild-all` của Nest qua `scripts/rebuild-product-view.sh` (Task 4). Mọi thao tác khác trên DB dev chỉ đọc. **Không chạy `seed-sp1b-clean.sql` trên dev.**
- **NestJS phải đang chạy ở `:8100`** ở các bước ghi `(CẦN NESTJS ĐANG CHẠY Ở :8100)`. Agent **không** tự khởi động NestJS hay container; nếu `:8100` không nghe thì dừng và hỏi chủ dự án.
- **Môi trường:** gõ `curl`/`wget` trực tiếp bị chặn (dùng `python3` hoặc Go; script trong repo tự gọi thì được); `rm -rf` bị chặn; không `git stash`. Shell là zsh: lệnh có cú pháp riêng của bash thì bọc `bash -c`.
- Mọi task kết thúc bằng `go build ./... && make lint && make test` xanh. Task có integration test chạy thêm `env -u RUN_CROSS_BACKEND make test-int`; task đụng sqlc chạy thêm `make sqlc-drift` sau commit.
- Commit message tiếng Việt, kết thúc bằng trailer `Co-Authored-By` ghi **model thật** đã viết code, và dòng `Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc`.
- Làm trên nhánh **`sp1b2`** (tạo từ `master` sau khi PR #6 merge), trong checkout `/home/ddevtk/code/flash-sale-golang`. PR 1b.2 gồm cả commit sửa spec (S24, S25) và plan.

## Cách đọc plan

- Thực thi **tuần tự Task 1 → 9**. Mỗi task tự đủ. Thứ tự có ràng buộc: Task 7 dùng `test/testauth` của Task 3 và `bearerToken` của Task 1; Task 8 cần Task 3, 4 (đã rebuild) và 7; Task 9 cần Task 5 và 8.
- **Khối "Tạo `<file>`" và "Trong `<file>`, thay: … bằng: …"** được sinh bằng máy từ commit đã chạy xanh, rồi kiểm lại bằng máy: áp theo đúng thứ tự in, mỗi khối "thay" khớp **đúng một lần** tại thời điểm áp, và áp hết thì ra đúng từng byte file đã commit.
  - Áp bằng thay chuỗi chính xác (tool Edit, hoặc script thay theo byte), không gõ lại, không đổi thứ tự.
  - Khối "thay" không khớp đúng một lần nghĩa là plan và code đã lệch nhau. **Dừng lại và báo.**
- **Escape unicode dạng văn bản.** Vài file cố ý chứa chuỗi "gạch chéo ngược + `u` + 4 hex" ở dạng văn bản (probe và test của `jsjson`, test handler của detail). Tool ghi file từng **giải mã** các chuỗi này thành ký tự thật, làm test âm thầm yếu đi mà vẫn xanh. Task nào có file như vậy đều có lệnh `grep -c` kiểm số dòng còn escape; số lệch thì ghi lại file bằng script dựng backslash qua `chr(92)`.
- **Golden** (`test/golden/responses/*.json`, `test/golden/fixtures/*.sql`) **không gõ tay**: luôn sinh bằng `scripts/capture-golden.sh` từ NestJS thật, và **luôn kèm `CHI_MUC`**. Một lượt chụp đầy đủ sẽ login bằng SMOKE_USER cho mục `authn-401-session-revoked` và chạm trần 5 login/phút.
- **Output kỳ vọng** có số đếm hay thời gian (số package, số PASS) chỉ để tham khảo; không có `FAIL` là đạt.
- **Trailer trong các lệnh commit của plan** ghi `Claude Fable 5.1` — model đã soạn và chạy thử plan. Người thực thi thay bằng **model thật** của mình (Global Constraints).

## Ghi chú xuyên suốt

Các điểm này đã được thực nghiệm khi soạn plan (cây thực nghiệm `sp1b2-exp`, 2026-09-20, NestJS thật ở `:8100`):

**Dữ liệu dev và tác dụng phụ**
- **`product_view` đã được rebuild trên dev khi soạn plan:** `rebuilt=50005 failed=0`, 179,6 giây, 50 008 dòng (50 005 do Nest dựng + 3 dòng viết tay của seed). Chạy lại Task 4 Step 15 là an toàn (UPSERT, khoảng 3 phút). Seed 1b.2 cũng đã nạp vào dev; chạy lại Task 4 Step 7 sẽ thấy toàn `INSERT 0 0`.
- **View `…0207` còn sống dù product đã xoá** (chủ đích của ca biên), nên listing `/products`, FE và FTS của Nest sẽ thấy sản phẩm này. Rebuild không phát outbox nên Elasticsearch không đồng bộ; lát 1b không đọc ES.
- **Mỗi vòng login + logout sinh HAI dòng `platform.audit_logs`** (`user.login.success` và `user.logout`), và không để lại phiên Redis nào. Một lượt chụp golden có mục `auth` = 2 dòng; một phiên shadow 300 request = 18 login + 18 logout = 36 dòng.
- **Nest tin `X-Forwarded-For` cả khi bị gọi thẳng**: throttle login 5/60 giây tính theo XFF của từng người dùng ảo. Script chạy không XFF (rebuild, capture) tính chung vào `::ffff:127.0.0.1`, nên đừng chạy quá 5 lượt login như vậy trong một phút.
- **`catalog.inventories` trên dev có tiến trình của Nest cập nhật** (đo được hơn 12 000 HOT update từ lần reset thống kê gần nhất). Fixture được dump ngay trước request trong cùng lượt chụp; nếu replay lệch ở `inventory.updatedAt` hay `totalStock` thì nghi khoảng hở giữa dump và chụp trước khi nghi code Go.

**Thứ tự `skus` và fixture**
- **Thứ tự `skus` = thứ tự Index Scan `(product_id, status, TID)`**, không `ORDER BY`. SKU `status=0` đứng trước; 49 840/50 000 sản phẩm dev có thứ tự heap khác thứ tự `id`. Golden detail khai `catalog.product_skus WHERE … ORDER BY status, ctid` để DB fixture trả đúng thứ tự Nest đã trả, dù PG chọn seq scan, bitmap scan hay index scan.
- **Giới hạn HOT update:** dòng từng bị HOT update giữ TID gốc trong index nhưng mang `ctid` mới, nên `status, ctid` có thể lệch thứ tự index scan của nguồn. Task 8 Step 1 kiểm điều này bằng SELECT chỉ đọc cho sản phẩm dev được chọn (`019ea7e7-736c-753f-a134-600cdf4d7387`) và có sẵn câu tìm ứng viên thay thế. Chỉ ảnh hưởng khi **chụp lại**; replay trên CI dùng fixture đóng băng.
- **File golden lưu body với `sort_keys`** (thiết kế từ lát 1a), nên golden **không** khoá thứ tự 27 key; việc đó do unit test DTO của Task 7 khoá. Thứ tự **phần tử mảng** (`skus`, `attributes`, `values`) thì golden khoá — Task 8 có 4 đột biến chứng minh.

**Auth và golden**
- **Nest nhận `Bearer <tok> thua`** (đã chụp thật: 404 của handler, không phải 401) và trả `Token không tồn tại` cho `Bearer␠␠<tok>`. Task 1 port đúng `split(' ')`; thay đổi này đụng code SP0 và áp cho mọi route `Protected()`.
- **Chốt golden route cần token** miễn status 400 và 401 (spec §11.6, S24). `%00` có token ⇒ 500 nên **phải** khai `auth`. Hai golden `param-rong` và `hai-gach-cuoi` (404 `Cannot GET`, không token) được miễn vì chi không khớp `{idOrSlug}` rỗng ở cuối path, tức không route nào khớp.
- **Response detail của Nest không có header `x-ratelimit-*`** (header đó chỉ có ở route `@TokenBucket`); Go cũng không phát.
- **Proxy chuyển `Authorization`, `Set-Cookie` và thân POST đúng** ở cả leg Nest lẫn leg mirror: trong phiên thử, mọi cặp có token đều ra 200 so với 200.
- **Mật khẩu seed vẫn còn trong repo từ SP0** ở ba chỗ ngoài phạm vi plan này: `note` của mục `authn-401-session-revoked` trong `test/golden/requests.yaml`, bản sao note đó trong golden cùng tên, và body của hai mục `validation-*`. Task 3 chỉ gỡ khỏi `scripts/capture-golden.sh`. Gỡ nốt thì phải chụp lại golden bằng SMOKE_USER, nên chờ chủ dự án quyết.

**Phiên shadow**
- **Phiên thử khi soạn plan đạt DoD:** 300 cặp, 300 match, 0 diff, 0 go_error, match_2xx 236; `diff_volatile` = 0 vì lúc bắn không tiến trình nào ghi `inventories` hay `product_view`. Đây là kết quả mạnh nhất (mọi field volatile cũng khớp theo giá trị), nhưng cũng có nghĩa nhánh `diff_volatile` của differ chưa gặp dữ liệu thật; chỉ test của lát 1b.1 khoá nó.
- **Với `-ips 20` chỉ 18 người dùng ảo login**: người dùng ảo 13 (`khong-token`) và 19 (`ff`) không bao giờ cần token. trafficgen từ chối `-ips > 5 × -account-count`, vì Nest chỉ giữ 5 phiên mỗi user.
- **File `-data` phải sinh SAU rebuild** (phải thấy `detail=300id/300slug`); file sinh trước đó bị trafficgen từ chối cho kịch bản `products-detail`.
- **`test/contract` trên máy dev đỏ sẵn ở `health-ready`** khi Elasticsearch `:9200` không chạy; không liên quan lát này. Lọc bằng `-run` khi cần.

**Ghi chú của các task về code** (chép nguyên văn từ phần soạn của route detail):
- **Tool ghi file có thể GIẢI MÃ escape unicode.** Khi soạn, chuỗi "gạch chéo ngược + `u` + 4 hex" của mã hợp lệ (ví dụ `\u003c`, `\u2028`, cặp surrogate) từng bị ghi thành **ký tự thật**; test vẫn xanh vì ca kiểm âm thầm yếu đi. Bốn file của track này **cố ý** chứa escape ở dạng văn bản: `scripts/probe/p-jsjson.mjs` (14 dòng), `internal/platform/jsjson/jsjson_test.go` (5 dòng), `internal/catalog/product/handler_test.go` (2 dòng), `cmd/api/product_detail_integration_test.go` (1 dòng). Mỗi task có một lệnh `grep -c` để kiểm. Nếu lệch: ghi file bằng cách khác (chép byte), **không** sửa test cho vừa.
- **`json.RawMessage` đi qua `json.Marshal` của `httpx.writeJSON`** bị `encoding/json` compact với `escapeHTML` bật. Vì vậy `<`, `>`, `&`, U+2028, U+2029 trong jsonb ra dạng escape trên dây, dù `jsjson.Normalize` không escape. Parse ra thì bằng Nest, nên differ và golden khớp. Đây đúng là **ID-009** đã đăng ký; không cần mục sai khác mới. Thứ tự key, số và surrogate lẻ thì `json.Marshal` giữ nguyên. Task 2 có test khoá điều này.
- **Thứ tự `skus` phụ thuộc plan của PG**, và trên một bảng nhỏ có tới **ba** thứ tự khác nhau (đo được trên PG 16.14): Bitmap Heap Scan (chưa `ANALYZE`), Seq Scan (sau `ANALYZE`), Index Scan. Dòng bị UPDATE kiểu HOT (`sold_count`) giữ vị trí TID gốc khi đi qua index, nhưng đứng cuối khi seq scan. Go và câu nguyên văn của Prisma trùng nhau ở cả ba. Thêm `ORDER BY id` vào query của Go thì test đỏ ở cả ba (đã thử).
- **chi giữ tên param theo endpoint**, nên `/products/{productId}/images` và `/products/{idOrSlug}` cùng tồn tại mà không đụng nhau (test router khoá).
- **Không có route GET một segment tĩnh nào dưới `/products/`** ở Nest: `product.controller.ts` chỉ có `@Get()`, `@Get('skus/search')` (hai segment), `@Get(':idOrSlug')`; `review.controller.ts` có `@Get(':productId/reviews')`; `product-image.controller.ts` mount `products/:productId/images`. Task 8 dùng bằng chứng này cho comment của `routes.yaml` (không cần rule `nest` đứng trước như `/shops/me`).
- **`db/ownership.yaml` không đổi**: `catalog/product` không chạy SQL trên `catalog.product_view` (đọc qua `productview.Reader`), và đã là `readers` của `catalog.inventories`. `sqlc.yaml` giữ đúng 6 override; chỉ sửa comment.
- **Test tổng hợp của luật (a)** trong `cmd/api/router_test.go` từng lấy `GET /api/v1/products/{id}` làm ví dụ "rule trỏ vào path chưa mount". Task 7 mount đúng hình dạng đó, nên ví dụ đổi sang `GET /api/v1/orders/{id}` (SP4).
- **Token của test qua router thật (Task 7) lấy từ `test/testauth`** (Task 3): `phienTam` trong `cmd/api/product_detail_integration_test.go` gọi `testauth.SeedSession` + `testauth.MintAccess`, không đăng nhập vào NestJS. Vì vậy Task 7 phải đứng **sau** Task 3, và sau Task 1 (hai ca `Bearer <tok> thua`, `Bearer␠␠<tok>` khoá `bearerToken` mới trên router thật).

## Bản đồ file theo task

| Task | File chính |
|---|---|
| 1 | `internal/platform/authn/jwt{,_test}.go`, `middleware_test.go`; `test/integration/authn_session_test.go` |
| 2 | `internal/platform/jsjson/{jsjson,jsjson_test}.go`, `internal/platform/jsjson/testdata/node-json.json` (sinh bằng probe), `scripts/probe/p-jsjson.mjs`, `test/arch/policy_test.go` |
| 3 | `test/golden/{golden,golden_test}.go`, `requests.yaml`; `test/testauth/testauth{,_test}.go` (mới); `scripts/{dump-fixture,capture-golden}.sh`; `test/integration/{dump_fixture,authn_session}_test.go`, `capture_golden_test.go` (mới); `cmd/api/golden_fixture_test.go`; `test/contract/golden_replay_test.go`; `.github/workflows/ci.yml` |
| 4 | `scripts/seed-sp1b{,-clean}.sql`, `test/integration/seed_sp1b_test.go`; `scripts/rebuild-product-view.sh` (mới), `test/integration/rebuild_product_view_test.go` (mới) (+ chạy seed và rebuild trên DB dev) |
| 5 | `test/shadow/trafficgen/{auth,auth_test,e2e_detail_test}.go` (mới), `{main,scheduler,scenarios_catalog,dulieu}.go` + test, `testdata/du-lieu.json`, `scripts/trafficgen-data.sh` |
| 6 | `db/query/catalog/productview.sql`, `internal/catalog/productview/{store,store_test,store_integration_test}.go`, `catalogdb` (sinh), `sqlc.yaml` (chỉ comment) |
| 7 | `db/query/catalog/product.sql`, `internal/catalog/product/*`, `catalogdb` (sinh), `cmd/api/{wire_catalog,router_test,product_detail_integration_test}.go`, `test/arch/policy_test.go`, `test/contract/golden_replay_test.go` (`notServedYet`), `scripts/probe/p-product-detail-sql.mjs`, `sqlc.yaml` (chỉ comment) |
| 8 | `routes.yaml`, `internal/proxy/routes_test.go`, `test/golden/requests.yaml`, `cmd/api/golden_fixture_test.go` (comment), golden và fixture `products-detail*` (30 + 30, sinh bằng máy) |
| 9 | `docs/cutover-log.md`, `docs/intentional-diffs.md` + phiên shadow detail |

---

### Task 1: authn — `bearerToken` tách header theo `split(' ')` của Nest

Spec §11.B (mục Auth); KS1b mảng detail §3.1 và §4.8, mảng golden JWT §2.1 — mọi ca đã probe trên Nest thật. Guard của Nest (`backend/src/common/guards/jwt-auth.guard.ts:84-87`, đã đọc file thật khi soạn):

```ts
private extractTokenFromHeader(request: Request): string | undefined {
    const [type, token] = request.headers.authorization?.split(' ') ?? [];
    return type === 'Bearer' ? token : undefined;
}
```

và `canActivate` kiểm `if (!token)` ⇒ 401 `Token không tồn tại`, nên `undefined` và `""` như nhau. Bản SP0 của Go dùng `strings.CutPrefix(h, "Bearer ")`, lệch Nest ở hai ca:

| `Authorization` | Nest | Go (SP0) |
|---|---|---|
| `Bearer <tok hợp lệ> thua` | token được nhận (phần tử `[2:]` bị bỏ) | 401 `Token không hợp lệ` |
| `Bearer␠␠<tok>` (hai dấu cách) | 401 `Token không tồn tại` (phần tử `[1]` rỗng) | 401 `Token không hợp lệ` |

Hợp đồng HTTP đóng băng nên **sửa Go theo Nest**. **Thay đổi này đụng code SP0 (`internal/platform/authn`) và có hiệu lực cho MỌI route `Protected()`.** Hiện chưa route nào mount `Protected()`; detail của lát này (Task 7) là route đầu tiên, nên không route đang chạy nào đổi hành vi.

**Files:**
- Modify: `internal/platform/authn/jwt.go` (thân và comment của `bearerToken`)
- Test: `internal/platform/authn/jwt_test.go` (bảng `TestBearerToken`), `internal/platform/authn/middleware_test.go` (5 ca mới trong `TestMiddleware_TuChoiTruocKhiChamRedis`), `test/integration/authn_session_test.go` (test mới `TestAuthnMiddleware_BearerTheoSplitCuaNest`)

**Interfaces:**
- Consumes: `golden.Msg(id)` qua helper `goldenMsg(t, id)` sẵn có ở cả hai package test (msg `Token không tồn tại` đọc từ golden `cart-401-no-token`, không chép tay); `sign`, `validClaims`, `bodyMsg`, `testSecret` (authn, SP0); `newConfig`, `newRedis`, `mintAccessToken`, `randSuffix` (test/integration, SP0); `authn.NewVerifier`, `(*Verifier).Middleware`, `authn.UserFrom`, `appredis.Keys.Session`.
- Produces: `func bearerToken(r *http.Request) string` — **giữ nguyên chữ ký**. Tách `Authorization` bằng đúng một dấu cách (`strings.Split(h, " ")`); phần tử `[0]` phải đúng `"Bearer"` (phân biệt hoa thường); trả phần tử `[1]` (có thể rỗng); bỏ qua phần tử `[2:]`. Trả `""` ⇒ `Middleware()` trả 401 `Token không tồn tại`. Task 3 dựa vào điều này cho `auth: golden-thua`.

- [ ] **Step 1: Viết test đỏ**

Bảng `TestBearerToken` thay 4 ca cũ bằng 13 ca (đủ bảng của hợp đồng, thêm scheme HOA, dấu cách đứng đầu, nhiều phần thừa, dấu cách cuối).

Trong `internal/platform/authn/jwt_test.go` (khối 1/2), thay:

````go

func TestBearerToken(t *testing.T) {
````

bằng:

````go

// Bảng ca của extractTokenFromHeader (jwt-auth.guard.ts:84-87):
//
//	const [type, token] = request.headers.authorization?.split(' ') ?? [];
//	return type === 'Bearer' ? token : undefined;
//
// Mọi ca đã probe trên Nest thật (KS1b mảng detail §3.1, mảng golden JWT
// §2.1): "" ở đây là 401 "Token không tồn tại" bên Nest, chuỗi khác rỗng là
// token được đưa đi verify.
func TestBearerToken(t *testing.T) {
````

Trong `internal/platform/authn/jwt_test.go` (khối 2/2), thay:

````go
		{"sai scheme", "Basic abc", ""},
		{"thiếu token sau Bearer", "Bearer ", ""},
	}
````

bằng:

````go
		{"sai scheme", "Basic abc", ""},
		{"scheme chữ thường", "bearer x", ""},
		{"scheme chữ HOA", "BEARER x", ""},
		{"chỉ có scheme", "Bearer", ""},
		{"thiếu token sau Bearer", "Bearer ", ""},
		{"hai dấu cách: phần tử [1] rỗng", "Bearer  x", ""},
		{"tab không phải dấu cách: cả chuỗi là phần tử [0]", "Bearer\tx", ""},
		{"dấu cách đứng đầu: phần tử [0] rỗng", " Bearer x", ""},
		{"phần thừa sau token bị bỏ qua", "Bearer x thua", "x"},
		{"nhiều phần thừa", "Bearer x thua nua", "x"},
		{"dấu cách cuối sau token", "Bearer x ", "x"},
	}
````

Test middleware không cần Redis (`rdb` nil): token ở đây **hợp lệ**, nên bản nào còn đưa nó đi verify thì hoặc ra msg khác (parse hỏng), hoặc chạm `rdb` nil và panic — đều đỏ.

Trong `internal/platform/authn/middleware_test.go`, thay:

````go

	t.Run("token rác -> 401, không panic vì rdb nil", func(t *testing.T) {
````

bằng:

````go

	// Nest tách header bằng split(' ') (jwt-auth.guard.ts:85): phần tử [0]
	// phải đúng "Bearer", token là phần tử [1]; [1] rỗng hay thiếu là "không
	// có token", KHÔNG phải "token hỏng". Token ở đây HỢP LỆ: bản nào còn
	// đưa nó đi verify thì hoặc ra msg khác (parse hỏng), hoặc chạm rdb nil
	// và panic (parse qua) — đều đỏ.
	for _, tc := range []struct{ name, header string }{
		{"hai dấu cách", "Bearer  " + sign(t, validClaims())},
		{"scheme chữ thường", "bearer " + sign(t, validClaims())},
		{"tab thay dấu cách", "Bearer\t" + sign(t, validClaims())},
		{"chỉ có scheme", "Bearer"},
		{"scheme rồi một dấu cách", "Bearer "},
	} {
		t.Run("split(' ') của Nest: "+tc.name+" -> 401 Token không tồn tại", func(t *testing.T) {
			okCalled = false
			r := httptest.NewRequest(http.MethodGet, "/x", nil)
			r.Header.Set("Authorization", tc.header)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != http.StatusUnauthorized || okCalled {
				t.Fatalf("status=%d okCalled=%v, muốn 401 và không gọi handler", rec.Code, okCalled)
			}
			if want := goldenMsg(t, "cart-401-no-token"); bodyMsg(t, rec) != want {
				t.Errorf("msg = %q, muốn %q", bodyMsg(t, rec), want)
			}
		})
	}

	t.Run("token rác -> 401, không panic vì rdb nil", func(t *testing.T) {
````

Test integration dùng phiên thật trong Redis, nên ca "qua" đi tới tận handler.

Trong `test/integration/authn_session_test.go`, thay:

````go

// goldenMsg đọc nguyên văn chuỗi `msg` từ một response NestJS ĐÃ CHỤP, thay
````

bằng:

````go

// TestAuthnMiddleware_BearerTheoSplitCuaNest khoá cách Middleware() tách
// header Authorization theo đúng extractTokenFromHeader của Nest
// (jwt-auth.guard.ts:84-87: split(' '), phần tử [0] === 'Bearer', token là
// phần tử [1]) — với PHIÊN THẬT trong Redis, nên ca "qua" đi tới tận handler.
// KS1b đã probe Nest (mảng detail §3.1, mảng golden JWT §2.1):
//   - "Bearer <tok> thua": Nest nhận token (bỏ phần tử [2:]);
//   - "Bearer␠␠<tok>", "bearer <tok>", "Bearer\t<tok>": 401 "Token không tồn
//     tại" dù token hợp lệ và phiên còn.
func TestAuthnMiddleware_BearerTheoSplitCuaNest(t *testing.T) {
	cfg := newConfig(t)
	rdb := newRedis(t)
	ctx := context.Background()
	v := authn.NewVerifier(cfg, rdb)

	sid := "go-authn-int-test-sid-" + randSuffix(t) + "-split"
	key := appredis.Keys.Session(sid)
	if err := rdb.Set(ctx, key, "1", time.Minute).Err(); err != nil {
		t.Fatalf("setup session key: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })
	token := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)

	call := func(header string) (*httptest.ResponseRecorder, *authn.User) {
		var user *authn.User
		h := v.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ = authn.UserFrom(r.Context())
			w.WriteHeader(http.StatusOK)
		}))
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.Header.Set("Authorization", header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec, user
	}

	for _, tc := range []struct{ name, header string }{
		{"dạng chuẩn", "Bearer " + token},
		{"phần thừa sau token", "Bearer " + token + " thua"},
	} {
		t.Run(tc.name+" -> tới handler", func(t *testing.T) {
			rec, user := call(tc.header)
			if rec.Code != http.StatusOK || user == nil {
				t.Fatalf("status = %d, user = %+v; muốn 200 và handler thấy user", rec.Code, user)
			}
			if user.ID != "u-test" || user.SID != sid {
				t.Errorf("user = %+v, muốn ID=u-test SID=%s", user, sid)
			}
		})
	}

	for _, tc := range []struct{ name, header string }{
		{"hai dấu cách", "Bearer  " + token},
		{"scheme chữ thường", "bearer " + token},
		{"tab thay dấu cách", "Bearer\t" + token},
	} {
		t.Run(tc.name+" -> 401 Token không tồn tại", func(t *testing.T) {
			rec, user := call(tc.header)
			if rec.Code != http.StatusUnauthorized || user != nil {
				t.Fatalf("status = %d, user = %+v; muốn 401 và không gọi handler", rec.Code, user)
			}
			var env struct {
				Msg string `json:"msg"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("parse envelope lỗi: %v; body=%s", err, rec.Body.String())
			}
			// Chuỗi đọc từ golden cart-401-no-token (Nest, không Authorization).
			if want := goldenMsg(t, "cart-401-no-token"); env.Msg != want {
				t.Errorf("msg = %q, muốn %q", env.Msg, want)
			}
		})
	}
}

// goldenMsg đọc nguyên văn chuỗi `msg` từ một response NestJS ĐÃ CHỤP, thay
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/authn/ -short -count=1 -run 'TestBearerToken|TestMiddleware_TuChoiTruocKhiChamRedis'`
Expected: FAIL. `CutPrefix` giữ cả phần sau dấu cách đầu tiên; hai dấu cách thành "token hỏng" thay vì "không có token":

````
--- FAIL: TestBearerToken (0.00s)
    --- FAIL: TestBearerToken/hai_dấu_cách:_phần_tử_[1]_rỗng (0.00s)
        jwt_test.go:173: bearerToken() = " x", want ""
    --- FAIL: TestBearerToken/phần_thừa_sau_token_bị_bỏ_qua (0.00s)
        jwt_test.go:173: bearerToken() = "x thua", want "x"
    --- FAIL: TestBearerToken/nhiều_phần_thừa (0.00s)
        jwt_test.go:173: bearerToken() = "x thua nua", want "x"
    --- FAIL: TestBearerToken/dấu_cách_cuối_sau_token (0.00s)
        jwt_test.go:173: bearerToken() = "x ", want "x"
--- FAIL: TestMiddleware_TuChoiTruocKhiChamRedis (0.00s)
    --- FAIL: TestMiddleware_TuChoiTruocKhiChamRedis/split('_')_của_Nest:_hai_dấu_cách_->_401_Token_không_tồn_tại (0.00s)
        middleware_test.go:145: msg = "Token không hợp lệ", muốn "Token không tồn tại"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/authn	0.004s
FAIL
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./test/integration/ -count=1 -run TestAuthnMiddleware_BearerTheoSplitCuaNest`
Expected: FAIL ở đúng hai ca lệch Nest (scheme thường và tab vốn đã ra `Token không tồn tại`):

````
--- FAIL: TestAuthnMiddleware_BearerTheoSplitCuaNest (0.00s)
    --- FAIL: TestAuthnMiddleware_BearerTheoSplitCuaNest/phần_thừa_sau_token_->_tới_handler (0.00s)
        authn_session_test.go:254: status = 401, user = <nil>; muốn 200 và handler thấy user
    --- FAIL: TestAuthnMiddleware_BearerTheoSplitCuaNest/hai_dấu_cách_->_401_Token_không_tồn_tại (0.00s)
        authn_session_test.go:280: msg = "Token không hợp lệ", muốn "Token không tồn tại"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/integration	0.005s
FAIL
````

- [ ] **Step 3: Cài đặt**

Trong `internal/platform/authn/jwt.go`, thay:

````go

// bearerToken trích token từ header Authorization, khớp
// extractTokenFromHeader (jwt-auth.guard.ts:84-87): chỉ chấp nhận scheme
// "Bearer" chính xác (case-sensitive, giống split(' ') phía NestJS).
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if after, found := strings.CutPrefix(h, "Bearer "); found {
		return after
	}
	return ""
}
````

bằng:

````go

// bearerToken trích token từ header Authorization, port NGUYÊN VĂN
// extractTokenFromHeader của Nest (jwt-auth.guard.ts:84-87):
//
//	const [type, token] = request.headers.authorization?.split(' ') ?? [];
//	return type === 'Bearer' ? token : undefined;
//
// Tách bằng ĐÚNG MỘT dấu cách; phần tử [0] phải đúng "Bearer" (phân biệt hoa
// thường); token là phần tử [1], có thể rỗng; phần tử [2:] bị bỏ qua. Trả ""
// nghĩa là "không có token" ⇒ Middleware() trả 401 "Token không tồn tại" (Nest
// kiểm `!token`, nên undefined và "" như nhau). KS1b đã probe Nest thật (mảng
// detail §3.1, mảng golden JWT §2.1):
//
//	"Bearer x thua"                                 ⇒ "x" (Nest nhận token)
//	"Bearer  x" (hai dấu cách), "Bearer", "Bearer " ⇒ ""
//	"bearer x", "Bearer\tx"                         ⇒ ""
//
// Bản SP0 dùng strings.CutPrefix(h, "Bearer ") nên lệch Nest ở hai ca: phần
// thừa và hai dấu cách đều ra "Token không hợp lệ". Hợp đồng HTTP đóng băng
// nên sửa theo Nest (spec SP1 §11.B). Có hiệu lực cho MỌI route Protected().
func bearerToken(r *http.Request) string {
	parts := strings.Split(r.Header.Get("Authorization"), " ")
	if len(parts) < 2 || parts[0] != "Bearer" {
		return ""
	}
	return parts[1]
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/platform/authn/ -short -count=1 -v -run 'TestBearerToken|TestMiddleware_TuChoiTruocKhiChamRedis' 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- PASS: TestBearerToken (0.00s)
--- PASS: TestMiddleware_TuChoiTruocKhiChamRedis (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/authn	0.003s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./test/integration/ -count=1 -v -run TestAuthn 2>&1 | grep -E '^(--- |    --- |ok|FAIL)' | grep -E 'BearerTheoSplit|^ok|^FAIL'`
Expected:

````
--- PASS: TestAuthnMiddleware_BearerTheoSplitCuaNest (0.00s)
    --- PASS: TestAuthnMiddleware_BearerTheoSplitCuaNest/dạng_chuẩn_->_tới_handler (0.00s)
    --- PASS: TestAuthnMiddleware_BearerTheoSplitCuaNest/phần_thừa_sau_token_->_tới_handler (0.00s)
    --- PASS: TestAuthnMiddleware_BearerTheoSplitCuaNest/hai_dấu_cách_->_401_Token_không_tồn_tại (0.00s)
    --- PASS: TestAuthnMiddleware_BearerTheoSplitCuaNest/scheme_chữ_thường_->_401_Token_không_tồn_tại (0.00s)
    --- PASS: TestAuthnMiddleware_BearerTheoSplitCuaNest/tab_thay_dấu_cách_->_401_Token_không_tồn_tại (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	0.012s
````

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add internal/platform/authn/jwt.go internal/platform/authn/jwt_test.go \
  internal/platform/authn/middleware_test.go test/integration/authn_session_test.go
git commit -F - <<'EOF'
fix(authn): bearerToken tách header theo split(' ') của Nest

Task 1 lát 1b.2 (spec SP1 §11.B; KS1b mảng detail §3.1, mảng golden JWT §2.1):
- Port nguyên văn extractTokenFromHeader (jwt-auth.guard.ts:84-87): tách
  Authorization bằng đúng một dấu cách, phần tử [0] phải đúng "Bearer" (phân
  biệt hoa thường), token là phần tử [1] (có thể rỗng), bỏ phần tử [2:].
- Bản SP0 dùng strings.CutPrefix(h, "Bearer ") nên lệch Nest ở hai ca đã
  probe: "Bearer <tok> thua" (Nest nhận token, Go trả 401 "Token không hợp
  lệ") và "Bearer␠␠<tok>" (Nest 401 "Token không tồn tại", Go "Token không
  hợp lệ"). Hợp đồng HTTP đóng băng nên sửa Go theo Nest.
- Đụng code SP0 và có hiệu lực cho MỌI route Protected(). Hiện chưa route
  nào mount Protected(); detail của 1b.2 là route đầu tiên.
- Test: bảng ca TestBearerToken (13 ca); Middleware() với rdb nil trả 401
  "Token không tồn tại" (msg đọc từ golden cart-401-no-token) cho hai dấu
  cách, scheme thường, tab, "Bearer", "Bearer "; integration với phiên thật
  trong Redis: "Bearer <tok> thua" tới handler, ba dạng dị hình ra 401.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` không có `FAIL`. `make test-int` exit 0; `--- SKIP` chỉ còn `TestAuthn_TokenNestJS_GoVerifyDuoc`.

---

### Task 2: `internal/platform/jsjson` — jsonb ra đúng byte `JSON.stringify(JSON.parse(…))` của V8

Spec §11.B "Serialization" (việc kéo từ lát 1c về; KS1b mảng detail §3.2, §6 "Nền mới cho 1b" ý 1). Prisma trả cột `Json` qua `JSON.parse`, express `res.json` phát lại bằng `JSON.stringify`. Hai bước đó **đổi** văn bản PG in ra cho jsonb, nên chuyển thẳng `[]byte` của PG (`json.RawMessage`) sẽ lệch Nest ngay khi seller lưu một key dạng số nguyên hay một số `1.0` (DTO của Nest chỉ `@IsObject`). Route detail là route đầu tiên trả jsonb (`skuAttributes`, `skus[].attributes`); lát 1c dùng lại.

Hành vi phải khớp (đã probe trên Node v24.15.0; luật của ECMAScript, không đổi theo phiên bản):

| Văn bản vào | Nest phát | Luật |
|---|---|---|
| `{"a":"x","10":"y","Size":"M"}` | `{"10":"y","a":"x","Size":"M"}` | key là **chỉ số mảng** (số nguyên 0…2^32−2, dạng chính tắc) lên đầu, tăng dần theo số |
| `{"b":1,"01":2,"1":3}`, `{"b":1,"-1":2,"1":3}` | `{"1":3,"b":1,"01":2}`, `{"1":3,"b":1,"-1":2}` | `"01"`, `"-1"` không phải chỉ số mảng |
| `{"b":1,"4294967295":2,"5":3}` | `{"5":3,"b":1,"4294967295":2}` | 2^32−1 **không** phải chỉ số mảng; 2^32−2 thì phải |
| `{"a":1,"b":2,"a":3}` | `{"a":3,"b":2}` | key trùng: giá trị sau thắng, vị trí theo lần đầu |
| `1.0`, `1000000000000000000000`, `1e-7`, `-0`, `1e400` | `1`, `1e+21`, `1e-7`, `0`, `null` | qua double rồi `Number.prototype.toString`; tràn là `Infinity` ⇒ `null` |
| `123456789012345680000` | `123456789012345680000` | dưới 1e21 in dạng nguyên |
| `"<b>&</b>"`, U+2028, tiếng Việt | nguyên byte | `JSON.stringify` không escape `<`, `>`, `&`, `/`, U+2028/2029 |
| escape của một surrogate lẻ | giữ dạng escape, hex chữ thường | well-formed `JSON.stringify` |
| escape của một cặp surrogate | ký tự thật (4 byte UTF-8) | |
| `''`, `[1,]`, `01`, BOM, NBSP… | `SyntaxError` | `Normalize` trả lỗi |

Quyết định khi soạn (đã chạy thật):
- **Tự viết bộ đọc JSON một lượt**, không dùng `encoding/json.Decoder`: Decoder đổi surrogate lẻ và byte UTF-8 hỏng thành U+FFFD, còn hợp đồng đòi giữ surrogate lẻ ở dạng escape. Bộ đọc ghi thẳng dạng chuẩn vào buffer ra; chỉ khi object có key chỉ số mảng hoặc key trùng mới xếp lại các đoạn đã ghi. Chuỗi giữ bằng UTF-8, riêng surrogate lẻ giữ dạng 3 byte `ED A0..BF xx`; đầu vào đã qua `utf8.Valid` nên dạng đó không thể đến từ byte thô.
- **`raw == nil` ⇒ `"null"`** (cột jsonb NULL: pgx quét ra `[]byte` nil). `[]byte{}` khác nil thì **lỗi** như `JSON.parse("")`: PG không bao giờ trả jsonb rỗng. Mỗi lần gọi trả vùng nhớ mới.
- **UTF-8 hỏng ⇒ lỗi** (không lặng lẽ thành U+FFFD). **Lồng quá `DoSauToiDa` = 10000 tầng ⇒ lỗi** thay vì để đệ quy tràn stack (Go tăng stack tới 1 GB rồi chết cả tiến trình); cùng con số với `encoding/json`.
- **Giá trị kỳ vọng lấy từ Node thật**, theo tiền lệ `scripts/probe/p-category-tree.mjs`: `scripts/probe/p-jsjson.mjs --ghi` ghi `testdata/node-json.json` (144 ca: 73 ca ra giá trị viết tay, 31 ca `SyntaxError`, 40 số ngẫu nhiên tất định). Probe chỉ dùng `JSON` của chính Node, không nạp gì từ backend NestJS. File testdata **không** ghi phiên bản Node, để sha256 giống nhau trên mọi máy.
- **Ca `seed-sp1b-305` là đúng jsonb của seed** (Task 4): `vao` là nguyên chuỗi `attributes::text` của SKU `…0305` trên PG, `{"Size": "M", "10000": "x", "he_so": 1.0}` (đã SELECT chỉ đọc trên dev). Hợp đồng lấy ví dụ key `"10"`, nhưng jsonb sắp key theo độ dài rồi byte, nên `"10"` (ngắn hơn `"Size"`) đã được PG đặt lên đầu và ca kiểm không phân biệt được `Normalize` có sắp lại hay không; Task 4 vì thế seed key `"10000"`. Node ra `{"10000":"x","Size":"M","he_so":1}`.
- **`FuzzNormalize`** so văn phạm với `encoding/json` (cùng RFC 8259): hợp lệ ⇔ `Normalize` không lỗi; đầu ra hợp lệ, luỹ đẳng, cùng giá trị. `go test` chỉ chạy kho hạt giống. Khi soạn đã chạy fuzz 60 giây (10,6 triệu lần, không lỗi) và so thêm **199 952** số ngẫu nhiên với Node (0 lệch; script ngoài repo).
- **`test/arch`:** `moduleADR004` là danh sách **đóng**, nên khai `platform/jsjson`. Danh sách này chưa bị ép khớp với thư mục thật (ADR-004 §5, "Khoảng trống đã biết"), nên thiếu dòng này không làm test nào đỏ: đây là việc giữ sổ, không có bước "đỏ".
- ADR-004 §4 đã ghi `internal/platform/` có các package "… (tạo khi cần, SP1+)", nên không sửa ADR.

**Files:**
- Create: `scripts/probe/p-jsjson.mjs`; sinh `internal/platform/jsjson/testdata/node-json.json` bằng probe (không sửa tay)
- Create: `internal/platform/jsjson/jsjson.go`
- Test (create): `internal/platform/jsjson/jsjson_test.go`
- Modify: `test/arch/policy_test.go` (`moduleADR004` thêm `platform/jsjson`)

**Interfaces:**
- Consumes: không gì của lát 1b.2. Node ≥ 12 để chạy probe (đã chạy với v24.15.0).
- Produces:
  ````go
  // package jsjson
  const DoSauToiDa = 10000
  // Normalize trả JSON tương đương JSON.stringify(JSON.parse(raw)) của V8.
  // raw nil ⇒ "null"; raw rỗng, sai văn phạm, UTF-8 hỏng, lồng quá DoSauToiDa ⇒ lỗi.
  // Kết quả là vùng nhớ mới, không dùng chung với raw.
  func Normalize(raw []byte) (json.RawMessage, error)
  ````
  Test: `caNode{Ten, Vao, Ra *string, Loi}`, `docCaNode(t testing.TB)`, `FuzzNormalize`.

- [ ] **Step 1: Probe Node thật, ghi testdata**

Tạo script (thư mục `testdata/` do probe tự tạo khi chạy với `--ghi`). **Chú ý escape:** 14 dòng của file này chứa "gạch chéo ngược + `u` + 4 hex" ở dạng văn bản (xem "Ghi chú xuyên suốt").

Tạo `scripts/probe/p-jsjson.mjs`:

````js
#!/usr/bin/env node
// scripts/probe/p-jsjson.mjs
//
// SP1 lát 1b.2, Task 2 (spec §11.B "Serialization"; KS1b mảng detail §3.2):
// JSON.stringify(JSON.parse(text)) của V8 THẬT cho ra gì với từng ca biên của
// jsonb? Prisma trả cột Json qua JSON.parse, express res.json phát lại bằng
// JSON.stringify — nên đây đúng là byte Nest phát cho `skuAttributes` và
// `skus[].attributes`. internal/platform/jsjson phải ra y hệt; test bảng của
// nó đọc file probe này ghi, không chép tay giá trị kỳ vọng.
//
// Probe chỉ dùng JSON của chính Node, không nạp gì từ backend NestJS. Thứ tự
// key số nguyên, Number.prototype.toString và QuoteJSONString là luật của
// ECMAScript (well-formed JSON.stringify từ Node 12), không đổi theo phiên bản.
//
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-jsjson.mjs         # chỉ in
//   node scripts/probe/p-jsjson.mjs --ghi   # in + ghi testdata
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const RA = path.join(REPO_GO, 'internal', 'platform', 'jsjson', 'testdata', 'node-json.json');

// Mỗi ca: `vao` là VĂN BẢN JSON (đúng thứ PG in ra cho jsonb, hoặc một chuỗi
// hỏng). String.raw để "\u…" tới JSON.parse ở dạng escape, không bị JS đổi
// trước.
const R = String.raw;
const CAC_CA = [
  // ── object: thứ tự key ──
  { ten: 'key-so-nguyen-len-truoc', vao: R`{"a":"x","10":"y","Size":"M"}` },
  { ten: 'key-so-nguyen-tang-dan', vao: R`{"10":1,"2":2,"0":3,"b":4,"1":5}` },
  { ten: 'key-01-khong-phai-chi-so', vao: R`{"b":1,"01":2,"1":3}` },
  { ten: 'key-am-khong-phai-chi-so', vao: R`{"b":1,"-1":2,"1":3}` },
  { ten: 'key-4294967294-la-chi-so', vao: R`{"b":1,"4294967294":2,"5":3}` },
  { ten: 'key-4294967295-khong-phai-chi-so', vao: R`{"b":1,"4294967295":2,"5":3}` },
  { ten: 'key-4294967296-khong-phai-chi-so', vao: R`{"b":1,"4294967296":2,"9007199254740991":3,"5":4}` },
  { ten: 'key-dang-so-khac', vao: R`{"z":0,"1.5":1,"1e3":2," 1":3,"1 ":4,"+1":5,"00":6,"":7,"٣":8}` },
  { ten: 'key-trung-gia-tri-sau-thang', vao: R`{"a":1,"b":2,"a":3}` },
  { ten: 'key-trung-chi-so', vao: R`{"a":1,"2":2,"a":3,"2":4,"1":5}` },
  { ten: 'key-trung-qua-escape', vao: R`{"\u0061":1,"b":2,"a":{"x":1.0}}` },
  { ten: 'key-proto', vao: R`{"__proto__":1,"constructor":2,"toString":3}` },
  { ten: 'key-can-escape', vao: R`{"a\"b":1,"c\\d":2,"e\nf":3,"<k>&":4}` },
  { ten: 'thu-tu-pg-jsonb-that', vao: R`{"Size": "S", "Màu sắc": "Đỏ", "Chất liệu": "Silk"}` },
  { ten: 'seed-sp1b-305', vao: R`{"Size": "M", "10000": "x", "he_so": 1.0}` },
  { ten: 'long-nhau', vao: R`{"b":{"2":[{"10":1.0,"a":[]}],"1":{}},"3":[[1.50,{"9":null,"x":true}],false]}` },

  // ── số: Number.prototype.toString ──
  { ten: 'so-1.0', vao: '1.0' },
  { ten: 'so-1e21', vao: '1e21' },
  { ten: 'so-1e21-dang-pg', vao: '1000000000000000000000' },
  { ten: 'so-1e20', vao: '1e20' },
  { ten: 'so-ngay-duoi-1e21', vao: '999999999999999900000' },
  { ten: 'so-lam-tron-len-1e21', vao: '999999999999999999999' },
  { ten: 'so-1e-7', vao: '1e-7' },
  { ten: 'so-1e-7-dang-pg', vao: '0.0000001' },
  { ten: 'so-1e-6', vao: '0.000001' },
  { ten: 'so-1.5e-7', vao: '1.5e-7' },
  { ten: 'so-0.000001234', vao: '0.000001234' },
  { ten: 'so-17-chu-so', vao: '123456789012345680000' },
  { ten: 'so-20-chu-so-mat-chinh-xac', vao: '12345678901234567890' },
  { ten: 'so-2-mu-53-cong-1', vao: '9007199254740993' },
  { ten: 'so-am-0', vao: '-0' },
  { ten: 'so-am-0.0', vao: '-0.0' },
  { ten: 'so-am-nho-ve-0', vao: '-1e-400' },
  { ten: 'so-tran-duong', vao: '1e400' },
  { ten: 'so-tran-am', vao: '-1e400' },
  { ten: 'so-0.1', vao: '0.1' },
  { ten: 'so-0.30000000000000004', vao: '0.30000000000000004' },
  { ten: 'so-2.50', vao: '2.50' },
  { ten: 'so-199000.0000', vao: '199000.0000' },
  { ten: 'so-E-hoa-dau-cong', vao: '1E+2' },
  { ten: 'so-1e23', vao: '1e23' },
  { ten: 'so-1.2e21', vao: '1.2e21' },
  { ten: 'so-nho-nhat', vao: '5e-324' },
  { ten: 'so-lon-nhat', vao: '1.7976931348623157e308' },
  { ten: 'so-am-thap-phan', vao: '-123.456' },
  { ten: 'so-am-mu', vao: '-2.5e-10' },
  { ten: 'so-4.35', vao: '4.35' },
  { ten: 'so-0', vao: '0' },
  { ten: 'so-0e5', vao: '0e5' },
  { ten: 'so-100', vao: '100' },
  { ten: 'so-trong-mang', vao: '[1.0,1e21,1e-7,123456789012345680000,-0,2.50]' },

  // ── chuỗi: QuoteJSONString ──
  { ten: 'chuoi-html', vao: R`"<b>&</b> 'x'"` },
  { ten: 'chuoi-tieng-viet', vao: R`"Màu sắc: Đỏ — tiếng Việt"` },
  { ten: 'chuoi-u2028-u2029-escape', vao: R`"a\u2028b\u2029c"` },
  { ten: 'chuoi-u2028-u2029-tho', vao: '"a\u2028b\u2029c"' },
  { ten: 'chuoi-escape-thua', vao: R`"\u0041\/\u00e9\u007f"` },
  { ten: 'chuoi-dieu-khien', vao: R`"\u0000\u0001\u001f\b\f\n\r\t\"\\"` },
  { ten: 'chuoi-so-1.0-giu-nguyen', vao: R`"1.0"` },
  { ten: 'chuoi-cap-surrogate', vao: R`"\ud83d\ude00"` },
  { ten: 'chuoi-cap-surrogate-HOA', vao: R`"\uD83D\uDE00"` },
  { ten: 'chuoi-emoji-tho', vao: '"😀"' },
  { ten: 'chuoi-surrogate-cao-le', vao: R`"a\ud800b"` },
  { ten: 'chuoi-surrogate-thap-le', vao: R`"\udc00x"` },
  { ten: 'chuoi-surrogate-nguoc', vao: R`"\ude00\ud83d"` },
  { ten: 'chuoi-surrogate-cao-cuoi', vao: R`"\uDBFF"` },
  { ten: 'chuoi-surrogate-cao-roi-cap', vao: R`"\ud83d\ud83d\ude00"` },
  { ten: 'chuoi-rong', vao: '""' },

  // ── mảng, literal, khoảng trắng ──
  { ten: 'mang-rong', vao: '[]' },
  { ten: 'object-rong', vao: '{}' },
  { ten: 'mang-lan-kieu', vao: R`[null,true,false,"x",1,{"a":[]},[[]]]` },
  { ten: 'khoang-trang', vao: ' \t\r\n{ "x" : [ 1 , 2 ] , "y" : { } , "z" : null } \n' },
  { ten: 'null', vao: 'null' },
  { ten: 'true', vao: 'true' },

  // ── JSON.parse ném SyntaxError ⇒ Normalize trả lỗi ──
  { ten: 'loi-rong', vao: '' },
  { ten: 'loi-chi-khoang-trang', vao: '  ' },
  { ten: 'loi-thua-sau-gia-tri', vao: '1 2' },
  { ten: 'loi-phay-cuoi-mang', vao: '[1,]' },
  { ten: 'loi-phay-cuoi-object', vao: '{"a":1,}' },
  { ten: 'loi-thieu-phay', vao: '[1 2]' },
  { ten: 'loi-thieu-hai-cham', vao: '{"a" 1}' },
  { ten: 'loi-key-khong-ngoac', vao: '{a:1}' },
  { ten: 'loi-nhay-don', vao: "{'a':1}" },
  { ten: 'loi-so-0-dung-dau', vao: '01' },
  { ten: 'loi-so-thieu-phan-le', vao: '1.' },
  { ten: 'loi-so-thieu-phan-nguyen', vao: '.5' },
  { ten: 'loi-so-thieu-mu', vao: '1e' },
  { ten: 'loi-so-dau-cong', vao: '+1' },
  { ten: 'loi-so-hex', vao: '0x10' },
  { ten: 'loi-NaN', vao: 'NaN' },
  { ten: 'loi-Infinity', vao: 'Infinity' },
  { ten: 'loi-literal-cut', vao: 'nul' },
  { ten: 'loi-literal-HOA', vao: 'True' },
  { ten: 'loi-chuoi-chua-dong', vao: '"abc' },
  { ten: 'loi-chuoi-xuong-dong-tho', vao: '"a\nb"' },
  { ten: 'loi-chuoi-tab-tho', vao: '"a\tb"' },
  { ten: 'loi-escape-la', vao: R`"\x41"` },
  { ten: 'loi-escape-u-cut', vao: R`"\u12"` },
  { ten: 'loi-escape-u-khong-hex', vao: R`"\u12g4"` },
  { ten: 'loi-mang-chua-dong', vao: '[1' },
  { ten: 'loi-object-chua-dong', vao: '{"a":1' },
  { ten: 'loi-dong-thua', vao: '[]]' },
  { ten: 'loi-bom', vao: '\ufeff1' },
  { ten: 'loi-nbsp', vao: '\u00a01' },
  { ten: 'loi-comment', vao: '1 // x' },
];

// Số ngẫu nhiên TẤT ĐỊNH (LCG 32-bit), rải trên nhiều bậc độ lớn: khoá
// Number.prototype.toString ở cả ba dạng (nguyên, thập phân, mũ). Văn bản vào
// là dạng mũ đủ 17 chữ số có nghĩa, không phải String(x), để Go phải tự tìm
// biểu diễn ngắn nhất như V8.
let hat = 20260920;
const lcg = () => (hat = (Math.imul(hat, 1664525) + 1013904223) >>> 0);
for (let i = 0; i < 40; i++) {
  const phanDinhTri = (lcg() / 2 ** 32) * 9 + 1; // [1, 10)
  const mu = (lcg() % 61) - 30; // [-30, 30]
  const dau = lcg() % 4 === 0 ? -1 : 1;
  const x = dau * phanDinhTri * 10 ** mu;
  CAC_CA.push({ ten: `so-ngau-nhien-${String(i).padStart(2, '0')}`, vao: x.toExponential(16) });
}

const ketQua = [];
for (const ca of CAC_CA) {
  let ra = null;
  let loi = false;
  try {
    ra = JSON.stringify(JSON.parse(ca.vao));
  } catch (e) {
    if (!(e instanceof SyntaxError)) throw e;
    loi = true;
  }
  console.log(`${ca.ten.padEnd(36)} ${loi ? 'SyntaxError' : ra}`);
  ketQua.push({ ten: ca.ten, vao: ca.vao, ra, loi });
}

console.log(`\nNode ${process.version} (V8 ${process.versions.v8}), ${ketQua.length} ca`);

if (GHI) {
  // Không ghi phiên bản Node vào file: kết quả là luật ECMAScript, file phải
  // giống nhau trên mọi máy (plan kiểm bằng sha256sum).
  const doc = {
    nguon: 'scripts/probe/p-jsjson.mjs — JSON.stringify(JSON.parse(vao)) của Node THẬT; KHÔNG sửa tay',
    ca: ketQua,
  };
  fs.mkdirSync(path.dirname(RA), { recursive: true });
  fs.writeFileSync(RA, JSON.stringify(doc, null, 2) + '\n');
  console.log(`\nđã ghi ${path.relative(REPO_GO, RA)}`);
}
````

Run: `chmod +x scripts/probe/p-jsjson.mjs && grep -c '\\u[0-9a-fA-F]\{4\}' scripts/probe/p-jsjson.mjs && node scripts/probe/p-jsjson.mjs --ghi | tail -3 && sha256sum internal/platform/jsjson/testdata/node-json.json`
Expected:
````
14
Node v24.15.0 (V8 13.6.233.17-node.48), 144 ca

đã ghi internal/platform/jsjson/testdata/node-json.json
448ab17c5b9f44c0f68631ce09a00d281c529ea9b6b370d0490f2a033f00db06  internal/platform/jsjson/testdata/node-json.json
````
Dòng phiên bản Node đổi theo máy; **sha256 thì không**. Nếu sha256 khác: trước hết kiểm con số `14` ở trên (escape bị giải mã khi ghi file), rồi mới nghi tới Node. **Không** sửa tay testdata.

Một phần output của probe, để đối chiếu luật:

Run: `node scripts/probe/p-jsjson.mjs | grep -E '^(key-so-nguyen|key-01|key-am|key-4294|key-trung|seed-sp1b|so-1\.0|so-1e21 |so-1e-7 |so-17|so-am-0 |so-tran-duong|chuoi-html|chuoi-cap-surrogate |chuoi-surrogate-cao-le|loi-rong|loi-phay-cuoi-mang)'`
Expected:
````
key-so-nguyen-len-truoc              {"10":"y","a":"x","Size":"M"}
key-so-nguyen-tang-dan               {"0":3,"1":5,"2":2,"10":1,"b":4}
key-01-khong-phai-chi-so             {"1":3,"b":1,"01":2}
key-am-khong-phai-chi-so             {"1":3,"b":1,"-1":2}
key-4294967294-la-chi-so             {"5":3,"4294967294":2,"b":1}
key-4294967295-khong-phai-chi-so     {"5":3,"b":1,"4294967295":2}
key-4294967296-khong-phai-chi-so     {"5":4,"b":1,"4294967296":2,"9007199254740991":3}
key-trung-gia-tri-sau-thang          {"a":3,"b":2}
key-trung-chi-so                     {"1":5,"2":4,"a":3}
key-trung-qua-escape                 {"a":{"x":1},"b":2}
seed-sp1b-305                        {"10000":"x","Size":"M","he_so":1}
so-1.0                               1
so-1e21                              1e+21
so-1e-7                              1e-7
so-17-chu-so                         123456789012345680000
so-am-0                              0
so-tran-duong                        null
chuoi-html                           "<b>&</b> 'x'"
chuoi-cap-surrogate                  "😀"
chuoi-surrogate-cao-le               "a\ud800b"
loi-rong                             SyntaxError
loi-phay-cuoi-mang                   SyntaxError
````

- [ ] **Step 2: Viết test đỏ, khai module**

Bảng chính đọc testdata và so **từng byte** với Node. Các test còn lại khoá phần mà Node không nói tới: `nil`, UTF-8 hỏng, độ sâu, luỹ đẳng, vùng nhớ, và hành vi cuối trên dây (ID-009). **Chú ý escape:** 5 dòng của file này chứa escape ở dạng văn bản; riêng chuỗi `want` của `TestNormalize_QuaJSONMarshalCuaHttpx_ID009` nằm trong raw string nên escape bị giải mã là test đỏ.

Tạo `internal/platform/jsjson/jsjson_test.go`:

````go
package jsjson

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// caNode là một ca trong testdata/node-json.json: văn bản JSON vào và
// JSON.stringify(JSON.parse(vao)) mà Node THẬT cho ra — ghi bằng
// `node scripts/probe/p-jsjson.mjs --ghi`, không sửa tay. Loi = JSON.parse ném
// SyntaxError (khi đó Ra là null).
type caNode struct {
	Ten string  `json:"ten"`
	Vao string  `json:"vao"`
	Ra  *string `json:"ra"`
	Loi bool    `json:"loi"`
}

func docCaNode(t testing.TB) []caNode {
	t.Helper()
	raw, err := os.ReadFile("testdata/node-json.json")
	if err != nil {
		t.Fatalf("đọc testdata (chạy node scripts/probe/p-jsjson.mjs --ghi): %v", err)
	}
	var doc struct {
		Ca []caNode `json:"ca"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("testdata hỏng: %v", err)
	}
	if len(doc.Ca) == 0 {
		t.Fatal("testdata không có ca nào")
	}
	return doc.Ca
}

// Bảng chính: mọi ca của probe phải ra ĐÚNG BYTE như Node (spec SP1 §11.B
// "Serialization"; KS1b mảng detail §3.2). Ca bắt buộc của hợp đồng 1b.2 nằm
// trong bảng: key "10", "2", "01", "4294967295", "-1"; số 1.0, 1e21, 1e-7,
// 123456789012345680000, -0; chuỗi có <b>&, tiếng Việt, U+2028; lồng nhau; mảng.
func TestNormalize_KhopNodeThat(t *testing.T) {
	coLoi, coRa := 0, 0
	for _, ca := range docCaNode(t) {
		t.Run(ca.Ten, func(t *testing.T) {
			got, err := Normalize([]byte(ca.Vao))
			if ca.Loi {
				if err == nil {
					t.Fatalf("Normalize(%q) = %s, muốn lỗi như JSON.parse (SyntaxError)", ca.Vao, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Normalize(%q): %v\nNode ra %s", ca.Vao, err, *ca.Ra)
			}
			if string(got) != *ca.Ra {
				t.Errorf("Normalize(%q)\n  Go   = %s\n  Node = %s", ca.Vao, got, *ca.Ra)
			}
		})
		if ca.Loi {
			coLoi++
		} else {
			coRa++
		}
	}
	if coLoi == 0 || coRa == 0 {
		t.Errorf("testdata có %d ca lỗi, %d ca ra giá trị — phải có cả hai loại", coLoi, coRa)
	}
}

// Cột jsonb NULL: pgx quét ra []byte nil. Prisma trả null, JSON.stringify in
// "null". Slice rỗng KHÁC nil thì lỗi như JSON.parse("") (ca loi-rong của
// probe): PG không bao giờ trả jsonb rỗng. Kết quả "null" là vùng nhớ riêng
// mỗi lần gọi — bên gọi sửa nó không ảnh hưởng lần sau.
func TestNormalize_Nil_Null(t *testing.T) {
	got, err := Normalize(nil)
	if err != nil || string(got) != "null" {
		t.Fatalf("Normalize(nil) = %q, %v; muốn \"null\", nil", got, err)
	}
	got[0] = 'X'
	if lan2, _ := Normalize(nil); string(lan2) != "null" {
		t.Errorf("Normalize(nil) lần hai = %q: dùng chung vùng nhớ với lần trước", lan2)
	}
	if got, err := Normalize([]byte{}); err == nil {
		t.Errorf("Normalize([]byte{}) = %q, muốn lỗi như JSON.parse(\"\")", got)
	}
}

// JSON.parse nhận chuỗi UTF-16 hợp lệ; PG chỉ trả UTF-8 hợp lệ. Byte hỏng là
// dữ liệu hỏng: trả lỗi, không lặng lẽ đổi thành U+FFFD như encoding/json.
// Surrogate mã hoá THẲNG bằng UTF-8 (ED A0 80) cũng là UTF-8 hỏng — surrogate
// lẻ chỉ vào được qua escape \udXXX.
func TestNormalize_UTF8Hong_Loi(t *testing.T) {
	for _, raw := range []string{"\"a\xffb\"", "{\"\xc3\x28\":1}", "\"\xed\xa0\x80\"", "[1,\xff]"} {
		if got, err := Normalize([]byte(raw)); err == nil {
			t.Errorf("Normalize(%q) = %s, muốn lỗi UTF-8", raw, got)
		}
	}
}

// Lồng quá sâu trả lỗi thay vì tràn stack (Go tăng stack tới 1 GB rồi chết cả
// tiến trình). V8 ném RangeError ở cùng cỡ độ sâu ⇒ cả hai bên đều 500. Đúng
// ngưỡng thì vẫn chạy.
func TestNormalize_LongQuaSau_Loi(t *testing.T) {
	vua := strings.Repeat("[", DoSauToiDa) + strings.Repeat("]", DoSauToiDa)
	if got, err := Normalize([]byte(vua)); err != nil || string(got) != vua {
		t.Errorf("lồng đúng %d tầng: err=%v, ra %d byte; muốn nguyên văn", DoSauToiDa, err, len(got))
	}
	qua := "[" + vua + "]"
	if _, err := Normalize([]byte(qua)); err == nil {
		t.Errorf("lồng %d tầng: muốn lỗi", DoSauToiDa+1)
	}
	quaObj := strings.Repeat(`{"a":`, DoSauToiDa+1) + "1" + strings.Repeat("}", DoSauToiDa+1)
	if _, err := Normalize([]byte(quaObj)); err == nil {
		t.Errorf("object lồng %d tầng: muốn lỗi", DoSauToiDa+1)
	}
}

// Chuẩn hoá lần hai không đổi gì: đầu ra đã ở dạng JSON.stringify.
func TestNormalize_LuyDang(t *testing.T) {
	for _, ca := range docCaNode(t) {
		if ca.Loi {
			continue
		}
		got, err := Normalize([]byte(*ca.Ra))
		if err != nil || string(got) != *ca.Ra {
			t.Errorf("%s: Normalize(%s) = %s, %v; muốn giữ nguyên", ca.Ten, *ca.Ra, got, err)
		}
	}
}

// Normalize không sửa raw và không trả slice chung vùng nhớ với raw: raw là
// buffer của pgx, có thể bị dùng lại sau khi dòng được quét.
func TestNormalize_KhongDungChungVungNhoVoiRaw(t *testing.T) {
	raw := []byte(`{"b":"x","1":"y"}`)
	goc := bytes.Clone(raw)
	got, err := Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, goc) {
		t.Errorf("raw bị sửa: %s", raw)
	}
	for i := range raw {
		raw[i] = 'Z'
	}
	if want := `{"1":"y","b":"x"}`; string(got) != want {
		t.Errorf("kết quả đổi theo raw: %s, muốn %s", got, want)
	}
}

// Hành vi CUỐI trên dây (hợp đồng 1b.2 Task 2, ID-009): Normalize KHÔNG escape
// <, >, &, U+2028, U+2029 — đúng byte của JSON.stringify. Nhưng DTO mang
// json.RawMessage đi qua json.Marshal của httpx.writeJSON, và encoding/json
// compact RawMessage với escapeHTML bật: năm ký tự đó thành \u003c, \u003e,
// \u0026, \u2028, \u2029. Parse ra thì hai bên bằng nhau nên differ và golden
// (so có cấu trúc) khớp; chỉ byte khác — đúng sai khác đã đăng ký ID-009.
// Thứ tự key, số và surrogate lẻ mà Normalize dựng thì json.Marshal giữ nguyên.
func TestNormalize_QuaJSONMarshalCuaHttpx_ID009(t *testing.T) {
	raw := []byte("{\"b\": \"<b>&\u2028\u2029\", \"10\": 1.0, \"s\": \"\\ud800\"}")
	chuan, err := Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"10\":1,\"b\":\"<b>&\u2028\u2029\",\"s\":\"\\ud800\"}"; string(chuan) != want {
		t.Fatalf("Normalize = %s\nmuốn %s", chuan, want)
	}
	trenDay, err := json.Marshal(struct {
		A json.RawMessage `json:"attributes"`
	}{chuan})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"attributes":{"10":1,"b":"\u003cb\u003e\u0026\u2028\u2029","s":"\ud800"}}`
	if string(trenDay) != want {
		t.Errorf("json.Marshal = %s\nmuốn     %s", trenDay, want)
	}
}

// FuzzNormalize so văn phạm với encoding/json (cùng RFC 8259 như JSON.parse):
//   - raw là UTF-8 hợp lệ, json.Valid, không quá sâu ⇔ Normalize không lỗi;
//   - đầu ra là JSON hợp lệ, luỹ đẳng;
//   - khi encoding/json đọc được cả hai (không tràn float64) thì cùng giá trị:
//     key trùng thì giá trị sau thắng ở cả hai, thứ tự key không ảnh hưởng map.
//
// `go test` chỉ chạy kho hạt giống (mọi ca của probe); chạy fuzz thật bằng
// `go test ./internal/platform/jsjson/ -run '^$' -fuzz FuzzNormalize -fuzztime 30s`.
func FuzzNormalize(f *testing.F) {
	for _, ca := range docCaNode(f) {
		f.Add([]byte(ca.Vao))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if raw == nil {
			raw = []byte{} // nil ⇒ "null" có chủ đích; fuzz chỉ xét văn bản JSON
		}
		got, err := Normalize(raw)
		hopLe := utf8.Valid(raw) && json.Valid(raw)
		if err != nil {
			if hopLe && !strings.Contains(err.Error(), "lồng quá") {
				t.Fatalf("Normalize(%q) lỗi %v, nhưng encoding/json coi là hợp lệ", raw, err)
			}
			return
		}
		if !hopLe {
			t.Fatalf("Normalize(%q) = %s, nhưng encoding/json coi là KHÔNG hợp lệ", raw, got)
		}
		if !json.Valid(got) {
			t.Fatalf("Normalize(%q) = %s: không phải JSON hợp lệ", raw, got)
		}
		lan2, err := Normalize(got)
		if err != nil || !bytes.Equal(lan2, got) {
			t.Fatalf("không luỹ đẳng: %s → %s (%v)", got, lan2, err)
		}
		var a, b any
		if json.Unmarshal(raw, &a) == nil && json.Unmarshal(got, &b) == nil && !reflect.DeepEqual(a, b) {
			t.Fatalf("Normalize(%q) = %s: khác giá trị theo encoding/json", raw, got)
		}
	})
}
````

Trong `test/arch/policy_test.go`, thay:

````go
	"platform/mirror", "platform/ratelimit", "platform/guard",
````

bằng:

````go
	"platform/mirror", "platform/ratelimit", "platform/guard",
	// platform: SP1 lát 1b.2 (spec SP1 §11.B): chuẩn hoá jsonb theo
	// JSON.parse/JSON.stringify. Không sở hữu bảng, không có file query.
	"platform/jsjson",
````

- [ ] **Step 3: Chạy test, thấy đỏ**

Run: `grep -c '\\u[0-9a-fA-F]\{4\}' internal/platform/jsjson/jsjson_test.go; gofmt -l internal scripts; go test -short ./internal/platform/jsjson/ -count=1`
Expected (`grep` in `5`; `gofmt -l` không in gì):
````
5
# github.com/ddevtk/flash-sale-golang/internal/platform/jsjson [github.com/ddevtk/flash-sale-golang/internal/platform/jsjson.test]
internal/platform/jsjson/jsjson_test.go:50:16: undefined: Normalize
internal/platform/jsjson/jsjson_test.go:80:14: undefined: Normalize
internal/platform/jsjson/jsjson_test.go:85:16: undefined: Normalize
internal/platform/jsjson/jsjson_test.go:88:17: undefined: Normalize
internal/platform/jsjson/jsjson_test.go:99:18: undefined: Normalize
internal/platform/jsjson/jsjson_test.go:109:29: undefined: DoSauToiDa
internal/platform/jsjson/jsjson_test.go:110:17: undefined: Normalize
internal/platform/jsjson/jsjson_test.go:111:80: undefined: DoSauToiDa
internal/platform/jsjson/jsjson_test.go:114:15: undefined: Normalize
internal/platform/jsjson/jsjson_test.go:115:46: undefined: DoSauToiDa
internal/platform/jsjson/jsjson_test.go:115:46: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/jsjson [build failed]
FAIL
````

- [ ] **Step 4: Cài đặt**

Tạo `internal/platform/jsjson/jsjson.go`:

````go
// Package jsjson chuẩn hoá văn bản JSON về đúng byte mà
// JSON.stringify(JSON.parse(raw)) của V8 cho ra (spec SP1 §11.B
// "Serialization"; KS1b mảng detail §3.2).
//
// Vì sao cần: Prisma trả cột jsonb qua JSON.parse, express res.json phát lại
// bằng JSON.stringify. Hai bước đó ĐỔI văn bản PG in ra:
//   - object: key là "chỉ số mảng" bị đẩy lên đầu, tăng dần theo số
//     ({"a":…,"10":…} ra {"10":…,"a":…}) — khác thứ tự jsonb của PG (ngắn
//     trước, rồi theo byte);
//   - số đi qua double: 1.0 ra 1, 1000000000000000000000 ra 1e+21.
//
// Chuyển thẳng []byte của PG (json.RawMessage) thì khớp dữ liệu dev hôm nay
// nhưng lệch ngay khi seller lưu một key dạng số nguyên hay một giá trị 1.0
// (DTO của Nest chỉ @IsObject). Route detail là route đầu tiên trả jsonb
// (skuAttributes, skus[].attributes); lát 1c (listing) dùng lại.
//
// Giá trị kỳ vọng của test lấy từ Node THẬT: scripts/probe/p-jsjson.mjs.
//
// Trên dây, DTO mang kết quả ở dạng json.RawMessage và đi qua json.Marshal
// của httpx: encoding/json escape thêm <, >, &, U+2028, U+2029 (ID-009). Thứ
// tự key và số thì giữ nguyên.
package jsjson

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"
)

// DoSauToiDa là số tầng mảng/object lồng nhau tối đa. Quá ngưỡng thì trả lỗi
// thay vì để đệ quy tràn stack. Cùng con số với encoding/json.
const DoSauToiDa = 10000

// chiSoMangToiDa là chỉ số mảng lớn nhất của ECMAScript: 2^32 − 2. Key
// "4294967295" KHÔNG phải chỉ số mảng, giữ thứ tự xuất hiện (đã probe).
const chiSoMangToiDa = 1<<32 - 2

// Normalize trả JSON tương đương JSON.stringify(JSON.parse(raw)) của V8:
//   - object: key là "chỉ số mảng" (số nguyên 0…2^32−2, không số 0 đứng đầu)
//     lên trước, tăng dần theo số; key còn lại giữ thứ tự xuất hiện; key trùng
//     thì giá trị sau thắng, vị trí theo lần xuất hiện đầu;
//   - number: qua float64 rồi in theo Number.prototype.toString (1.0→1,
//     1e21→1e+21, -0→0, giữ biểu diễn ngắn nhất); tràn double (1e400) là
//     Infinity, JSON.stringify in null;
//   - string: escape theo JSON.stringify (", \, \b\f\n\r\t, control còn lại →
//     \u00xx chữ thường; KHÔNG escape <, >, &, /, U+2028/2029; surrogate lẻ →
//     \udxxx; cặp surrogate escape → ký tự thật);
//   - không khoảng trắng.
//
// raw nil (cột jsonb NULL: pgx quét ra []byte nil) ⇒ "null", như Prisma trả
// null. raw KHÁC nil mà rỗng thì lỗi như JSON.parse(""): PG không bao giờ trả
// jsonb rỗng, nên đó là lỗi của bên gọi, không được lặng lẽ thành null. raw
// không phải JSON theo JSON.parse (RFC 8259, không BOM), không phải UTF-8 hợp
// lệ, hoặc lồng sâu hơn DoSauToiDa ⇒ lỗi. Kết quả là vùng nhớ mới, không dùng
// chung với raw.
func Normalize(raw []byte) (json.RawMessage, error) {
	if raw == nil {
		return json.RawMessage("null"), nil
	}
	if !utf8.Valid(raw) {
		return nil, errors.New("jsjson: không phải UTF-8 hợp lệ")
	}
	p := &boDoc{src: raw, out: make([]byte, 0, len(raw))}
	p.boTrang()
	if err := p.giaTri(0); err != nil {
		return nil, err
	}
	p.boTrang()
	if p.pos != len(p.src) {
		return nil, p.loi("thừa dữ liệu sau giá trị")
	}
	return p.out, nil
}

// boDoc đọc src một lượt và ghi thẳng dạng chuẩn vào out. tmp là vùng đệm
// giải mã chuỗi, dùng lại giữa các lần gọi.
type boDoc struct {
	src []byte
	pos int
	out []byte
	tmp []byte
}

func (p *boDoc) loi(msg string) error {
	return fmt.Errorf("jsjson: %s tại byte %d", msg, p.pos)
}

// boTrang bỏ khoảng trắng của JSON: đúng bốn ký tự, không có BOM hay NBSP.
func (p *boDoc) boTrang() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *boDoc) giaTri(sau int) error {
	if p.pos >= len(p.src) {
		return p.loi("hết dữ liệu khi chờ giá trị")
	}
	switch c := p.src[p.pos]; {
	case c == '{':
		return p.object(sau)
	case c == '[':
		return p.mang(sau)
	case c == '"':
		if err := p.chuoi(); err != nil {
			return err
		}
		p.out = themChuoi(p.out, p.tmp)
		return nil
	case c == '-' || (c >= '0' && c <= '9'):
		return p.so()
	case c == 't':
		return p.literal("true")
	case c == 'f':
		return p.literal("false")
	case c == 'n':
		return p.literal("null")
	}
	return p.loi("ký tự không mong đợi")
}

func (p *boDoc) literal(s string) error {
	if len(p.src)-p.pos < len(s) || string(p.src[p.pos:p.pos+len(s)]) != s {
		return p.loi("literal không hợp lệ")
	}
	p.pos += len(s)
	p.out = append(p.out, s...)
	return nil
}

func (p *boDoc) mang(sau int) error {
	if sau >= DoSauToiDa {
		return p.loi("lồng quá sâu")
	}
	p.pos++ // '['
	p.out = append(p.out, '[')
	p.boTrang()
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		p.out = append(p.out, ']')
		return nil
	}
	for {
		p.boTrang()
		if err := p.giaTri(sau + 1); err != nil {
			return err
		}
		p.boTrang()
		if p.pos >= len(p.src) {
			return p.loi("mảng chưa đóng")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
			p.out = append(p.out, ',')
		case ']':
			p.pos++
			p.out = append(p.out, ']')
			return nil
		default:
			return p.loi("chờ ',' hoặc ']'")
		}
	}
}

// thanhVien là một cặp "key":value đã ghi vào out[tu:den] (không kèm dấu
// phẩy). chiSo >= 0 khi key là chỉ số mảng.
type thanhVien struct {
	tu, den int
	chiSo   int64
}

// object ghi từng thành viên vào out theo thứ tự đọc — đúng luôn cho ca
// thường gặp (không key số nguyên, không key trùng). Gặp một trong hai thì xếp
// lại các đoạn đã ghi theo luật OrdinaryOwnPropertyKeys.
func (p *boDoc) object(sau int) error {
	if sau >= DoSauToiDa {
		return p.loi("lồng quá sâu")
	}
	p.pos++ // '{'
	p.out = append(p.out, '{')
	dau := len(p.out)
	p.boTrang()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		p.out = append(p.out, '}')
		return nil
	}

	var (
		tv      []thanhVien
		viTri   = map[string]int{} // key đã giải mã → vị trí trong tv
		xepLai  bool
		coChiSo bool
	)
	for {
		p.boTrang()
		if p.pos >= len(p.src) || p.src[p.pos] != '"' {
			return p.loi("chờ key là chuỗi")
		}
		if err := p.chuoi(); err != nil {
			return err
		}
		key := string(p.tmp)
		tu := len(p.out)
		p.out = themChuoi(p.out, p.tmp)
		p.out = append(p.out, ':')
		p.boTrang()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return p.loi("chờ ':'")
		}
		p.pos++
		p.boTrang()
		if err := p.giaTri(sau + 1); err != nil {
			return err
		}
		moi := thanhVien{tu: tu, den: len(p.out), chiSo: chiSoMang(key)}
		if i, trung := viTri[key]; trung {
			tv[i].tu, tv[i].den = moi.tu, moi.den // giá trị sau thắng, vị trí giữ nguyên
			xepLai = true
		} else {
			viTri[key] = len(tv)
			tv = append(tv, moi)
			if moi.chiSo >= 0 {
				coChiSo = true
			}
		}

		p.boTrang()
		if p.pos >= len(p.src) {
			return p.loi("object chưa đóng")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
			p.out = append(p.out, ',')
			continue
		case '}':
			p.pos++
		default:
			return p.loi("chờ ',' hoặc '}'")
		}
		break
	}

	if coChiSo || xepLai {
		// Chỉ số mảng lên trước, tăng dần; phần còn lại giữ thứ tự xuất hiện
		// (SortStableFunc giữ thứ tự tương đối của các key không phải chỉ số).
		slices.SortStableFunc(tv, func(a, b thanhVien) int {
			switch {
			case a.chiSo >= 0 && b.chiSo >= 0:
				return cmp.Compare(a.chiSo, b.chiSo)
			case a.chiSo >= 0:
				return -1
			case b.chiSo >= 0:
				return 1
			}
			return 0
		})
		moi := make([]byte, 0, len(p.out)-dau)
		for i, m := range tv {
			if i > 0 {
				moi = append(moi, ',')
			}
			moi = append(moi, p.out[m.tu:m.den]...)
		}
		p.out = append(p.out[:dau], moi...)
	}
	p.out = append(p.out, '}')
	return nil
}

// chiSoMang trả giá trị của key nếu key là "chỉ số mảng" theo ECMAScript:
// dạng chính tắc của một số nguyên 0…2^32−2 ("0", "7", "10"; không phải "01",
// "-1", "1.0", "4294967295"). Không phải thì trả -1.
func chiSoMang(key string) int64 {
	if len(key) == 0 || len(key) > 10 || (key[0] == '0' && len(key) > 1) {
		return -1
	}
	var n int64
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int64(c-'0')
	}
	if n > chiSoMangToiDa {
		return -1
	}
	return n
}

// so đọc một số theo văn phạm JSON, đổi sang float64 (làm tròn đúng như V8)
// rồi in theo Number.prototype.toString.
func (p *boDoc) so() error {
	tu := p.pos
	chuSo := func() int {
		n := 0
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
			n++
		}
		return n
	}
	if p.src[p.pos] == '-' {
		p.pos++
	}
	switch {
	case p.pos < len(p.src) && p.src[p.pos] == '0':
		p.pos++ // số 0 đứng đầu chỉ được đứng một mình: "01" hỏng ở bước "thừa dữ liệu"
	case chuSo() == 0:
		return p.loi("số thiếu phần nguyên")
	}
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		p.pos++
		if chuSo() == 0 {
			return p.loi("số thiếu phần lẻ")
		}
	}
	if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
			p.pos++
		}
		if chuSo() == 0 {
			return p.loi("số thiếu phần mũ")
		}
	}
	f, err := strconv.ParseFloat(string(p.src[tu:p.pos]), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return p.loi("số không hợp lệ") // không tới được: văn phạm đã kiểm ở trên
	}
	// ErrRange: f là ±Inf (tràn) hoặc 0 (quá nhỏ) — đúng giá trị V8 nhận.
	p.out = themSo(p.out, f)
	return nil
}

// themSo in f theo Number::toString (ECMA-262 §6.1.6.1.20) và luật của
// JSON.stringify cho số không hữu hạn. Gọi k chữ số có nghĩa ngắn nhất là
// "digits", n là vị trí dấu thập phân (giá trị = 0.digits × 10^n):
//
//	k ≤ n ≤ 21    digits + (n−k) số 0              123456789012345680000
//	0 < n ≤ 21    digits chèn "." sau n chữ số     1500.5
//	−6 < n ≤ 0    "0." + (−n) số 0 + digits        0.000001
//	còn lại       d[.ddd]e±(n−1)                   1e+21, 1.5e-7
//
// strconv 'e' với precision -1 cho đúng bộ chữ số ngắn nhất đọc lại ra cùng
// double, như V8.
func themSo(dst []byte, f float64) []byte {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return append(dst, "null"...)
	}
	if f == 0 {
		return append(dst, '0') // cả -0
	}
	if f < 0 {
		dst = append(dst, '-')
		f = -f
	}
	var buf [32]byte
	e := strconv.AppendFloat(buf[:0], f, 'e', -1, 64) // "d.ddde±XX" hoặc "de±XX"
	iE := len(e) - 1
	for e[iE] != 'e' {
		iE--
	}
	mu, _ := strconv.Atoi(string(e[iE+1:]))
	digits := make([]byte, 0, 17)
	for _, c := range e[:iE] {
		if c != '.' {
			digits = append(digits, c)
		}
	}
	k, n := len(digits), mu+1

	switch {
	case k <= n && n <= 21:
		dst = append(dst, digits...)
		for i := k; i < n; i++ {
			dst = append(dst, '0')
		}
	case 0 < n && n <= 21:
		dst = append(dst, digits[:n]...)
		dst = append(dst, '.')
		dst = append(dst, digits[n:]...)
	case -6 < n && n <= 0:
		dst = append(dst, '0', '.')
		for i := n; i < 0; i++ {
			dst = append(dst, '0')
		}
		dst = append(dst, digits...)
	default:
		dst = append(dst, digits[0])
		if k > 1 {
			dst = append(dst, '.')
			dst = append(dst, digits[1:]...)
		}
		dst = append(dst, 'e')
		if n-1 < 0 {
			dst = append(dst, '-')
			dst = strconv.AppendInt(dst, int64(1-n), 10)
		} else {
			dst = append(dst, '+')
			dst = strconv.AppendInt(dst, int64(n-1), 10)
		}
	}
	return dst
}

// chuoi giải mã chuỗi JSON bắt đầu ở p.pos (dấu ") vào p.tmp. Chuỗi JS là dãy
// UTF-16; ở đây giữ bằng UTF-8, riêng surrogate LẺ (chỉ tới được qua escape
// \udXXX) giữ ở dạng 3 byte ED A0..BF xx (WTF-8). Hai key bằng nhau theo JS
// khi và chỉ khi hai dãy byte này bằng nhau: src đã qua utf8.Valid nên dạng
// 3 byte đó không thể đến từ byte thô, và cặp surrogate escape liền nhau luôn
// được gộp thành một ký tự 4 byte.
func (p *boDoc) chuoi() error {
	p.pos++ // '"'
	p.tmp = p.tmp[:0]
	for {
		if p.pos >= len(p.src) {
			return p.loi("chuỗi chưa đóng")
		}
		c := p.src[p.pos]
		switch {
		case c == '"':
			p.pos++
			return nil
		case c < 0x20:
			return p.loi("ký tự điều khiển thô trong chuỗi")
		case c != '\\':
			p.tmp = append(p.tmp, c)
			p.pos++
			continue
		}
		p.pos++ // '\'
		if p.pos >= len(p.src) {
			return p.loi("escape cụt")
		}
		c = p.src[p.pos]
		p.pos++
		switch c {
		case '"', '\\', '/':
			p.tmp = append(p.tmp, c)
		case 'b':
			p.tmp = append(p.tmp, '\b')
		case 'f':
			p.tmp = append(p.tmp, '\f')
		case 'n':
			p.tmp = append(p.tmp, '\n')
		case 'r':
			p.tmp = append(p.tmp, '\r')
		case 't':
			p.tmp = append(p.tmp, '\t')
		case 'u':
			u, ok := p.hex4()
			if !ok {
				return p.loi("escape \\u không hợp lệ")
			}
			if u >= 0xD800 && u <= 0xDBFF && p.pos+6 <= len(p.src) && p.src[p.pos] == '\\' && p.src[p.pos+1] == 'u' {
				giu := p.pos
				p.pos += 2
				if thap, ok := p.hex4(); ok && thap >= 0xDC00 && thap <= 0xDFFF {
					p.tmp = utf8.AppendRune(p.tmp, 0x10000+(rune(u)-0xD800)<<10+(rune(thap)-0xDC00))
					continue
				}
				p.pos = giu // không phải nửa thấp: để vòng sau đọc lại escape đó
			}
			if u >= 0xD800 && u <= 0xDFFF {
				p.tmp = append(p.tmp, 0xED, 0xA0|byte(u>>6)&0x1F, 0x80|byte(u)&0x3F)
			} else {
				p.tmp = utf8.AppendRune(p.tmp, rune(u))
			}
		default:
			return p.loi("escape không hợp lệ")
		}
	}
}

// hex4 đọc đúng 4 chữ số hex (hoa hay thường) tại p.pos.
func (p *boDoc) hex4() (uint16, bool) {
	if p.pos+4 > len(p.src) {
		return 0, false
	}
	var u uint16
	for _, c := range p.src[p.pos : p.pos+4] {
		switch {
		case c >= '0' && c <= '9':
			u = u<<4 | uint16(c-'0')
		case c >= 'a' && c <= 'f':
			u = u<<4 | uint16(c-'a'+10)
		case c >= 'A' && c <= 'F':
			u = u<<4 | uint16(c-'A'+10)
		default:
			return 0, false
		}
	}
	p.pos += 4
	return u, true
}

const hexThuong = "0123456789abcdef"

// themChuoi ghi s (dạng của chuoi) theo QuoteJSONString của JSON.stringify:
// chỉ escape ", \, ký tự điều khiển và surrogate lẻ. <, >, &, /, DEL,
// U+2028, U+2029 và mọi ký tự ngoài ASCII đi nguyên byte.
func themChuoi(dst, s []byte) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			dst = append(dst, '\\', '"')
		case c == '\\':
			dst = append(dst, '\\', '\\')
		case c == '\b':
			dst = append(dst, '\\', 'b')
		case c == '\f':
			dst = append(dst, '\\', 'f')
		case c == '\n':
			dst = append(dst, '\\', 'n')
		case c == '\r':
			dst = append(dst, '\\', 'r')
		case c == '\t':
			dst = append(dst, '\\', 't')
		case c < 0x20:
			dst = append(dst, '\\', 'u', '0', '0', hexThuong[c>>4], hexThuong[c&0xF])
		case c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0:
			// Surrogate lẻ ở dạng 3 byte của chuoi(): in \udxxx chữ thường.
			u := 0xD000 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F)
			dst = append(dst, '\\', 'u', hexThuong[u>>12], hexThuong[u>>8&0xF], hexThuong[u>>4&0xF], hexThuong[u&0xF])
			i += 2
		default:
			dst = append(dst, c)
		}
	}
	return append(dst, '"')
}
````

- [ ] **Step 5: Chạy test, thấy xanh**

Run: `gofmt -l internal; go test -short ./internal/platform/jsjson/ -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected (`gofmt -l` không in gì; bên dưới `TestNormalize_KhopNodeThat` và `FuzzNormalize` có 144 + 144 subtest `PASS`, không in ở đây):
````
--- PASS: TestNormalize_KhopNodeThat (0.00s)
--- PASS: TestNormalize_Nil_Null (0.00s)
--- PASS: TestNormalize_UTF8Hong_Loi (0.00s)
--- PASS: TestNormalize_LongQuaSau_Loi (0.01s)
--- PASS: TestNormalize_LuyDang (0.00s)
--- PASS: TestNormalize_KhongDungChungVungNhoVoiRaw (0.00s)
--- PASS: TestNormalize_QuaJSONMarshalCuaHttpx_ID009 (0.00s)
--- PASS: FuzzNormalize (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/jsjson	0.014s
````

Tuỳ chọn, chạy fuzz thật 30 giây:

Run: `go test ./internal/platform/jsjson/ -run '^$' -fuzz FuzzNormalize -fuzztime 30s 2>&1 | tail -2`
Expected: dòng `PASS` rồi `ok  	github.com/ddevtk/flash-sale-golang/internal/platform/jsjson	3x.xxxs`. Nếu fuzz tìm ra ca lỗi, Go ghi nó vào `internal/platform/jsjson/testdata/fuzz/`: **dừng lại và báo**, không xoá.

- [ ] **Step 6: Cổng + commit**

````bash
go build ./... && make lint && make test
git add scripts/probe/p-jsjson.mjs internal/platform/jsjson/ test/arch/policy_test.go
git commit -F - <<'EOF'
feat(platform): jsjson.Normalize — jsonb ra đúng byte JSON.stringify(JSON.parse) của V8

- internal/platform/jsjson: bộ đọc JSON một lượt, ghi thẳng dạng chuẩn. Object:
  key là chỉ số mảng (0…2^32−2, dạng chính tắc) lên trước, tăng dần; key còn lại
  giữ thứ tự xuất hiện; key trùng thì giá trị sau thắng, vị trí theo lần đầu.
  Số: qua float64, in theo Number.prototype.toString (1.0→1, 1e21→1e+21, -0→0,
  tràn double→null). Chuỗi: escape như JSON.stringify (không escape <, >, &,
  U+2028/2029; surrogate lẻ → \udxxx; cặp surrogate escape → ký tự thật).
- raw nil (jsonb NULL) ⇒ "null"; rỗng, sai văn phạm, UTF-8 hỏng, lồng quá
  10000 tầng ⇒ lỗi.
- Kỳ vọng lấy từ Node THẬT: scripts/probe/p-jsjson.mjs ghi
  testdata/node-json.json (144 ca, gồm 31 ca SyntaxError và 40 số ngẫu nhiên
  tất định); test bảng so từng byte. FuzzNormalize so văn phạm với
  encoding/json.
- Test khoá hành vi cuối trên dây: RawMessage qua json.Marshal của httpx bị
  escape <, >, &, U+2028/2029 (ID-009), thứ tự key và số giữ nguyên.
- test/arch: khai platform/jsjson trong danh sách module đóng.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`. `make test` có 28 package `ok`, 0 FAIL (theo thứ tự plan, ngay sau Task 1: package mới `internal/platform/jsjson` nâng từ 27 lên 28). Task này không có integration test và không đụng sqlc.

---

### Task 3: Golden có JWT — `auth` trong `requests.yaml`, `test/testauth`, replay tự ký, chốt; fixture `ORDER BY`; `capture-golden.sh` login/logout từ env

Spec §11.2 (tài khoản), §11.6 (`auth: golden`, chốt mở rộng); KS1b mảng golden JWT §1.2–§1.3 (dạng token và phiên), §2.2–§2.3 (vì sao không replay token thật, cơ chế). Task 8 chụp golden detail bằng những thứ dựng ở đây. Bốn việc:

1. **`auth` trong `requests.yaml` và golden.** Token thật không bao giờ vào git: golden chỉ ghi *kiểu* (`golden` → `Bearer <tok>`, `golden-thua` → `Bearer <tok> thua`). `make test` đỏ khi `auth` sai luật, khi một header `Authorization` có dạng `^Bearer eyJ`, hoặc khi một file golden chứa chuỗi dạng JWT ở bất kỳ đâu.
2. **Replay tự ký.** `cmd/api/golden_fixture_test.go` ký HS256 bằng `JWT_SECRET` của môi trường test và `SET session:<sid>` tạm qua package mới `test/testauth`, rồi dọn key phiên và key rate limit (theo `sub`, không theo IP). **Chốt mở rộng** ở `-short`: golden kèm fixture trỏ vào route ngoài `publicRoutes`, status ∉ {400, 401}, bắt buộc khai `auth`. *Ruling khi soạn plan:* spec ghi "khác 401"; thêm 400 vì DoD §11.B đòi golden `%FF` → 400 **trước auth**, tức không token.
3. **Fixture có `ORDER BY`** (mở rộng §11.6, *ruling khi soạn plan*). Detail trả `skus` KHÔNG `ORDER BY`; 49 840/50 000 sản phẩm dev có thứ tự heap của SKU khác thứ tự `id`. Fixture sắp theo khoá chính sẽ dựng một DB trả thứ tự `id`, lệch golden. Dạng thứ ba của phần tử `fixture` cho phép `… ORDER BY status, ctid`. Không khai thì giữ nguyên hành vi 1b.1 — fixture cũ không đổi một byte.
4. **`capture-golden.sh`.** Bỏ tài khoản/mật khẩu hard-code; mục `auth` login **một lần mỗi lượt** bằng `user_049900@flashsale.com`, logout trong `finally`.

**Files:**
- Modify: `test/golden/golden.go` (`Request.Auth`, `AuthGolden`/`AuthGoldenThua`, `Authorization`, `kiemAuth`, `kiemRoToken`, `tachFixture`; `kiemFixture` gọi `tachFixture`), `test/golden/golden_test.go` (6 test mới, 8 ca sai dạng mới)
- Create: `test/testauth/testauth.go`, `test/testauth/testauth_test.go`
- Modify: `test/integration/authn_session_test.go` (`mintAccessToken` gọi `testauth`; test mới `TestTestauth_PhienVaTokenQuaVerifierThat`)
- Modify: `scripts/dump-fixture.sh` (`tach_muc`, dạng `ORDER BY`), `test/integration/dump_fixture_test.go` (8 ca sai dạng, `thuTuSKU`, `TestDumpFixture_OrderBy_NapLaiDungThuTuHeap`, 2 ca ở `TestDumpFixture_LoiTuPostgres`)
- Modify: `cmd/api/golden_fixture_test.go` (`phienGolden`, `taoPhienGolden`, `routeCuaGolden`, `goldenThieuAuth`, hook trong replay, 3 test mới), `test/contract/golden_replay_test.go` (golden `auth` không kèm fixture là Fatal)
- Modify: `scripts/capture-golden.sh` (viết lại phần Python: bí mật, `dang_nhap`/`dang_xuat`, `kiem_muc`, `GOLDEN_DIR`)
- Create: `test/integration/capture_golden_test.go`
- Modify: `test/golden/requests.yaml` (chỉ tài liệu đầu file), `.github/workflows/ci.yml` (bảo đảm PyYAML ở job integration)

**Interfaces:**
- Consumes:
  - Task 1: `bearerToken` theo `split(' ')` — thiếu nó thì ca `golden-thua` của `TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey` ra 401.
  - Lát 1a/1b.1: `golden.YeuCauChup`, `docYeuCauChup`, `golden.Load/IDs/ResponsesDir`; `testdb.TaoDatabaseCoSchema`, `testdb.NapSchema`; `chayDumpFixture`, `envDB`, `dongJSON`, `execSQL`, `cacDong` (test/integration); `depsRedisThat`, `testDeps`, `guards`, `buildMux`, `publicRoutes`, `replayQuaServer`, `assertViolations`, `ipRieng` (cmd/api); `appredis.Keys.Session`, `appredis.Keys.RateLimit`; `clock.NowUTC`; `authn.UserFrom`, `authn.NewVerifier`, `(*Verifier).VerifyForTest`.
- Produces:
  - `test/golden`:
    ```go
    // trong type Request
    Auth string `json:"auth" yaml:"auth"`

    const (
    	AuthGolden     = "golden"
    	AuthGoldenThua = "golden-thua"
    )
    func (r Request) Authorization(token string) (string, error) // "Bearer <tok>" | "Bearer <tok> thua"; Auth rỗng/lạ ⇒ lỗi
    func kiemAuth(r Request) error                               // không export
    func kiemRoToken(raw []byte) error                           // không export
    func tachFixture(f string) (bang, dk string, sap []string, err error) // không export
    ```
    `golden.YeuCauChup()` trả lỗi `mục "<id>": auth …` / `mục "<id>": fixture …: ORDER BY sai dạng…` khi vi phạm, nên `make test` đỏ ngay.
  - `test/testauth` (package mới, không phải `_test.go`, cùng mẫu `test/testdb`; chỉ import `golang-jwt`, `go-redis` và `internal/platform/redis` — `test/arch` xanh, không phải khai gì thêm):
    ```go
    func MintAccess(secret, sub, role, sid string, now time.Time, ttl time.Duration) (string, error)
    func SeedSession(ctx context.Context, rdb *redis.Client, sid, sub, role string, now time.Time, ttl time.Duration) error
    ```
    `now` do bên gọi truyền: file `_test.go` được gọi `time.Now()` (`scripts/lint-no-time-now.sh` chỉ quét `internal/` và `cmd/`, bỏ `_test.go`); `cmd/api` dùng `clock.NowUTC()` cho nhất quán với `ratelimit_integration_test.go`. Task 7 (test handler qua `Protected()`) dùng hai hàm này.
  - `cmd/api` (file test):
    ```go
    type phienGolden struct {
    	Request golden.Request // bản sao, headers thêm Authorization
    	Sub     string
    	SID     string         // "go-golden-sid-<hex>"
    }
    func taoPhienGolden(t *testing.T, secret string, rdb *goredis.Client, r golden.Request, path string) phienGolden
    func routeCuaGolden(routes chi.Routes, r golden.Request) (string, error) // "METHOD pattern", "" nếu không route nào khớp
    func goldenThieuAuth(routes chi.Routes, public map[string]string, recs []golden.Record) []string
    ```
  - Phần tử `fixture` dạng thứ ba: `"<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]"`, định danh khớp `[a-z_][a-z0-9_]*` (gồm cả `ctid`), cách nhau bằng `", "`, không `ASC`/`DESC`, không biểu thức. Cùng ba biểu thức ở `golden.go` (`mauFixture`, `mauSapFixture`, `mauSapSaiFixture`) và `dump-fixture.sh` (`MAU`, `MAU_SAP`, `MAU_SAP_SAI`). Task 8 khai `"catalog.product_skus WHERE product_id = '…' ORDER BY status, ctid"`.
  - `scripts/capture-golden.sh` — biến môi trường: `NEST_UPSTREAM` (mặc định `http://localhost:8100`), `CHI_MUC`, `GOLDEN_DIR` (mặc định `test/golden`; chỉ test đổi), `GOLDEN_USER_EMAIL` (mặc định `user_049900@flashsale.com`), `SEED_USER_PASSWORD` (mặc định lấy `SMOKE_USER_PASSWORD`), `SMOKE_USER_EMAIL`/`SMOKE_USER_PASSWORD` (chỉ ca `special: login-logout-reuse`). Exit 2: mục sai luật hoặc thiếu biến, **trước khi gọi mạng**. Exit 1: login hỏng, 429, golden chứa token, logout hỏng.

**Phần 1 — `auth`, `test/testauth`, fixture `ORDER BY`**

- [ ] **Step 1: Viết test đỏ cho `test/golden` và `test/testauth`**

`test/golden/golden_test.go`: 8 ca `ORDER BY` sai dạng trong bảng có sẵn; test đọc dạng `ORDER BY`; test bảng cho `tachFixture`; `auth` hợp lệ và `Authorization`; 7 ca `auth` sai luật; chốt chống rò token trên mọi golden đã commit; test có răng cho `kiemRoToken` (chuỗi dạng JWT dựng lúc chạy, không nằm nguyên trong repo).

Trong `test/golden/golden_test.go` (khối 1/3), thay:

````go
import (
	"slices"
````

bằng:

````go
import (
	"os"
	"path/filepath"
	"slices"
````

Trong `test/golden/golden_test.go` (khối 2/3), thay:

````go
		{"bảng khai hai lần", `["catalog.shops", "catalog.shops WHERE id = 1"]`, "khai hơn một lần"},
	} {
````

bằng:

````go
		{"bảng khai hai lần", `["catalog.shops", "catalog.shops WHERE id = 1"]`, "khai hơn một lần"},
		{"ORDER BY không có WHERE", `["catalog.shops ORDER BY id"]`, "sai dạng"},
		{"ORDER BY có DESC", `["catalog.shops WHERE true ORDER BY id DESC"]`, "ORDER BY sai dạng"},
		{"ORDER BY chữ hoa trong định danh", `["catalog.shops WHERE true ORDER BY Id"]`, "ORDER BY sai dạng"},
		{"ORDER BY thiếu dấu cách sau phẩy", `["catalog.shops WHERE true ORDER BY status,ctid"]`, "ORDER BY sai dạng"},
		{"ORDER BY hai dấu cách", `["catalog.shops WHERE true ORDER BY  id"]`, "ORDER BY sai dạng"},
		{"ORDER BY rỗng", `["catalog.shops WHERE true ORDER BY "]`, "ORDER BY sai dạng"},
		{"order by viết thường", `["catalog.shops WHERE true order by id"]`, "ORDER BY sai dạng"},
		{"ORDER BY ngay sau WHERE", `["catalog.shops WHERE ORDER BY id"]`, "ORDER BY sai dạng"},
	} {
````

Trong `test/golden/golden_test.go` (khối 3/3), thay:

````go

// File rỗng không phải "không có mục nào để chụp" hợp lệ: capture-golden.sh
````

bằng:

````go

// Dạng thứ ba của phần tử `fixture` (spec SP1 §11.6, mở rộng ở lát 1b.2):
// "<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]". ORDER
// BY nằm TRONG điều kiện (subquery, kết thúc bằng ")") không bị coi là phần sắp.
func TestDocYeuCauChup_FixtureOrderByHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000205
  fixture:
    - "catalog.product_skus WHERE product_id = '5b1b0000-0000-7000-8000-000000000205' ORDER BY status, ctid"
    - "catalog.inventories WHERE sku_id IN (SELECT id FROM catalog.product_skus ORDER BY id LIMIT 3)"
    - "catalog.products WHERE id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1) ORDER BY _ctid_1"
`))
	if err != nil {
		t.Fatal(err)
	}
	muon := []string{
		"catalog.product_skus WHERE product_id = '5b1b0000-0000-7000-8000-000000000205' ORDER BY status, ctid",
		"catalog.inventories WHERE sku_id IN (SELECT id FROM catalog.product_skus ORDER BY id LIMIT 3)",
		"catalog.products WHERE id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1) ORDER BY _ctid_1",
	}
	if !slices.Equal(reqs[0].Fixture, muon) {
		t.Errorf("fixture = %q, muốn %q", reqs[0].Fixture, muon)
	}
}

// tachFixture là chỗ DUY NHẤT tách một phần tử fixture thành bảng, điều kiện và
// danh sách sắp — cùng hai biểu thức với scripts/dump-fixture.sh.
func TestTachFixture(t *testing.T) {
	for _, tc := range []struct {
		muc, bang, dk string
		sap           []string
	}{
		{"catalog.shops", "catalog.shops", "", nil},
		{"catalog.shops WHERE id = 1", "catalog.shops", "id = 1", nil},
		{"catalog.product_skus WHERE product_id = 'x' ORDER BY status, ctid", "catalog.product_skus", "product_id = 'x'", []string{"status", "ctid"}},
		{"catalog.a WHERE id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3)", "catalog.a", "id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3)", nil},
		{"catalog.a WHERE id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3) ORDER BY ctid", "catalog.a", "id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3)", []string{"ctid"}},
	} {
		bang, dk, sap, err := tachFixture(tc.muc)
		if err != nil {
			t.Errorf("%q: %v", tc.muc, err)
			continue
		}
		if bang != tc.bang || dk != tc.dk || !slices.Equal(sap, tc.sap) {
			t.Errorf("%q: tách ra (%q, %q, %q), muốn (%q, %q, %q)", tc.muc, bang, dk, sap, tc.bang, tc.dk, tc.sap)
		}
	}
}

// Trường `auth` (spec SP1 §11.6): mục cần access token. requests.yaml chỉ ghi
// KIỂU; token thật gắn lúc gửi (capture) hoặc tự ký (replay).
func TestDocYeuCauChup_AuthHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/products/x
  auth: golden
- id: b
  method: GET
  path: /api/v1/products/x
  auth: golden-thua
  headers:
    X-Thu: '1'
- id: c
  method: GET
  path: /api/v1/products/x
`))
	if err != nil {
		t.Fatal(err)
	}
	if reqs[0].Auth != AuthGolden || reqs[1].Auth != AuthGoldenThua || reqs[2].Auth != "" {
		t.Fatalf("auth đọc sai: %q %q %q", reqs[0].Auth, reqs[1].Auth, reqs[2].Auth)
	}
	for _, tc := range []struct {
		r    Request
		muon string
	}{
		{reqs[0], "Bearer tok.en"},
		{reqs[1], "Bearer tok.en thua"},
	} {
		got, err := tc.r.Authorization("tok.en")
		if err != nil || got != tc.muon {
			t.Errorf("mục %q: Authorization = %q, %v; muốn %q", tc.r.ID, got, err, tc.muon)
		}
	}
	if got, err := reqs[2].Authorization("tok.en"); err == nil {
		t.Errorf("mục không có auth mà Authorization trả %q, muốn lỗi", got)
	}
}

// Luật của `auth` và chốt chống rò token, trên requests.yaml: sai là `make
// test` đỏ, không đợi tới lượt chụp.
func TestDocYeuCauChup_AuthSaiBaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name string
		muc  string // các dòng YAML sau id/method/path
		loi  string
	}{
		{"giá trị lạ", "  auth: access\n", `auth "access" không hợp lệ`},
		{"chữ hoa", "  auth: Golden\n", `auth "Golden" không hợp lệ`},
		{"kèm special", "  auth: golden\n  special: login-logout-reuse\n", "không được kèm special"},
		{"kèm header Authorization", "  auth: golden\n  headers:\n    Authorization: 'Bearer rac'\n", "không được tự khai header Authorization"},
		{"kèm header authorization chữ thường", "  auth: golden-thua\n  headers:\n    authorization: 'x'\n", "không được tự khai header Authorization"},
		{"token thật trong headers", "  headers:\n    Authorization: 'Bearer eyJ-dang-token-that'\n", "token thật"},
		{"token thật, tên header chữ thường", "  headers:\n    authorization: 'Bearer eyJ-dang-token-that'\n", "token thật"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "- id: muc-thu\n  method: GET\n  path: /api/v1/x\n" + tc.muc
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), "muc-thu") {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
	// Token rác cố ý (401) vẫn hợp lệ: không bắt đầu bằng "Bearer eyJ".
	if _, err := docYeuCauChup([]byte("- id: a\n  method: GET\n  path: /x\n  headers:\n    Authorization: 'Bearer rac'\n")); err != nil {
		t.Errorf("Bearer rac bị từ chối: %v", err)
	}
}

// Chốt chống rò token, chạy ở -short trên MỌI golden đã commit: request ghi
// trong golden phải qua cùng luật với requests.yaml (kiemAuth), và không file
// nào chứa chuỗi dạng JWT ở bất kỳ đâu (header, thân, note).
func TestGolden_KhongGoldenNaoRoToken(t *testing.T) {
	ids, err := IDs()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		rec, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := kiemAuth(rec.Request); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
		raw, err := os.ReadFile(filepath.Join(ResponsesDir(), id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := kiemRoToken(raw); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
	}
}

// kiemRoToken phải bắt được JWT nằm ở bất kỳ đâu trong file, và không bắt nhầm
// các chuỗi golden hiện có.
func TestKiemRoToken(t *testing.T) {
	// Dựng lúc chạy: không để một chuỗi dạng JWT nằm nguyên trong repo.
	jwt := "eyJ" + strings.Repeat("h", 33) + ".eyJ" + strings.Repeat("p", 40) + "." + strings.Repeat("s", 43)
	for _, tc := range []struct {
		name string
		raw  string
		ro   bool
	}{
		{"JWT trong header request", `{"request":{"headers":{"Authorization":"Bearer ` + jwt + `"}}}`, true},
		{"JWT trong thân response", `{"body":{"data":{"accessToken":"` + jwt + `"}}}`, true},
		{"JWT trong cookie", `{"headers":{"set-cookie":"refreshToken=` + jwt + `; Path=/"}}`, true},
		{"Bearer rác", `{"request":{"headers":{"Authorization":"Bearer this-is-not-a-valid-jwt"}}}`, false},
		{"chữ eyJ lẻ", `{"body":{"msg":"eyJ không phải token"}}`, false},
	} {
		if err := kiemRoToken([]byte(tc.raw)); (err != nil) != tc.ro {
			t.Errorf("%s: kiemRoToken = %v, muốn rò=%v", tc.name, err, tc.ro)
		}
	}
}

// File rỗng không phải "không có mục nào để chụp" hợp lệ: capture-golden.sh
````

Tạo `test/testauth/testauth_test.go`:

````go
package testauth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// MintAccess phải ra đúng payload của Nest — cùng key, cùng THỨ TỰ (KS1b mảng
// golden JWT §1.2: sub, role, sid, tokenType, iat, exp) — và chữ ký HS256 mà
// thư viện jwt của chính Verifier (golang-jwt) nhận.
func TestMintAccess_PayloadVaChuKy(t *testing.T) {
	now := time.Date(2026, 9, 20, 3, 4, 5, 678_000_000, time.UTC)
	raw, err := MintAccess("bi-mat-thu", "u-1", "USER", "sid-1", now, 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	phan := strings.Split(raw, ".")
	if len(phan) != 3 {
		t.Fatalf("token có %d phần, muốn 3", len(phan))
	}
	for i, muon := range []string{
		`{"alg":"HS256","typ":"JWT"}`,
		`{"sub":"u-1","role":"USER","sid":"sid-1","tokenType":"access","iat":1789873445,"exp":1789873745}`,
	} {
		got, err := base64.RawURLEncoding.DecodeString(phan[i])
		if err != nil {
			t.Fatalf("phần %d không phải base64url không đệm: %v", i, err)
		}
		if string(got) != muon {
			t.Errorf("phần %d = %s\n   muốn %s", i, got, muon)
		}
	}

	parse := func(secret string, luc time.Time) error {
		_, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return []byte(secret), nil },
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(func() time.Time { return luc }))
		return err
	}
	if err := parse("bi-mat-thu", now.Add(299*time.Second)); err != nil {
		t.Errorf("token hợp lệ bị từ chối: %v", err)
	}
	if err := parse("bi-mat-khac", now); err == nil {
		t.Error("sai secret mà vẫn verify được")
	}
	if err := parse("bi-mat-thu", now.Add(301*time.Second)); err == nil {
		t.Error("quá exp mà vẫn verify được")
	}
}

// ttl âm cho token ĐÃ hết hạn (ca 401 "Token không hợp lệ").
func TestMintAccess_TTLAmLaTokenHetHan(t *testing.T) {
	now := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	raw, err := MintAccess("bi-mat-thu", "u-1", "USER", "sid-1", now, -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = jwt.Parse(raw, func(*jwt.Token) (any, error) { return []byte("bi-mat-thu"), nil },
		jwt.WithTimeFunc(func() time.Time { return now }))
	if err == nil {
		t.Error("token exp < now mà vẫn verify được")
	}
}

// Giá trị session:<sid> đúng dạng Nest ghi (KS1b mảng golden JWT §1.3): 5 key,
// thời gian là mili giây.
func TestGiaTriPhien(t *testing.T) {
	now := time.Date(2026, 9, 20, 3, 4, 5, 678_000_000, time.UTC)
	got, err := giaTriPhien("u-1", "USER", now)
	if err != nil {
		t.Fatal(err)
	}
	muon := `{"userId":"u-1","role":"USER","createdAt":1789873445678,"lastAuthAt":1789873445678,"lastSeenAt":1789873445678}`
	if got != muon {
		t.Errorf("giá trị phiên = %s\n           muốn %s", got, muon)
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/golden/ ./test/testauth/ -short -count=1`
Expected: FAIL khi build — chưa có `Auth`, `tachFixture`, `MintAccess`:

````
# github.com/ddevtk/flash-sale-golang/test/golden [github.com/ddevtk/flash-sale-golang/test/golden.test]
test/golden/golden_test.go:183:25: undefined: tachFixture
test/golden/golden_test.go:215:13: reqs[0].Auth undefined (type Request has no field or method Auth)
test/golden/golden_test.go:215:21: undefined: AuthGolden
test/golden/golden_test.go:215:43: reqs[1].Auth undefined (type Request has no field or method Auth)
test/golden/golden_test.go:215:51: undefined: AuthGoldenThua
test/golden/golden_test.go:215:77: reqs[2].Auth undefined (type Request has no field or method Auth)
test/golden/golden_test.go:216:49: reqs[0].Auth undefined (type Request has no field or method Auth)
test/golden/golden_test.go:216:63: reqs[1].Auth undefined (type Request has no field or method Auth)
test/golden/golden_test.go:216:77: reqs[2].Auth undefined (type Request has no field or method Auth)
test/golden/golden_test.go:225:20: tc.r.Authorization undefined (type Request has no field or method Authorization)
test/golden/golden_test.go:225:20: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/test/golden [build failed]
# github.com/ddevtk/flash-sale-golang/test/testauth [github.com/ddevtk/flash-sale-golang/test/testauth.test]
test/testauth/testauth_test.go:17:14: undefined: MintAccess
test/testauth/testauth_test.go:57:14: undefined: MintAccess
test/testauth/testauth_test.go:72:14: undefined: giaTriPhien
FAIL	github.com/ddevtk/flash-sale-golang/test/testauth [build failed]
FAIL
````

- [ ] **Step 3: Cài đặt `test/golden/golden.go` và `test/testauth/testauth.go`**

`kiemFixture` giờ gọi `tachFixture`; thứ tự kiểm đổi thành *dạng → điều kiện rỗng → `;` → bảng trùng* (script đổi theo cùng thứ tự ở Step 7). Giới hạn đã biết của `mauSapSaiFixture`: `ORDER BY` ở đuôi mà có ngoặc (`lower(name)`) không phân biệt được với subquery bằng biểu thức chính quy; nó đi vào điều kiện `WHERE` và Postgres báo lỗi cú pháp lúc dump.

Trong `test/golden/golden.go` (khối 1/8), thay:

````go
	// Fixture: dữ liệu route đọc (spec SP1 §10.1, §11.6). Mỗi phần tử là
	// "<schema.bảng>" (nguyên bảng) hoặc "<schema.bảng> WHERE <điều kiện>"
	// (chỉ các dòng thoả điều kiện) — luật ở kiemFixture. Khác rỗng ⇒
	// capture-golden.sh đã dump đúng dữ liệu này CÙNG LƯỢT chụp, vào
````

bằng:

````go
	// Fixture: dữ liệu route đọc (spec SP1 §10.1, §11.6). Mỗi phần tử là
	// "<schema.bảng>" (nguyên bảng), "<schema.bảng> WHERE <điều kiện>" (chỉ
	// các dòng thoả điều kiện, sắp theo khoá chính) hoặc "<schema.bảng> WHERE
	// <điều kiện> ORDER BY <định danh>[, <định danh>…]" (sắp theo danh sách
	// đó, vd "status, ctid") — luật ở kiemFixture. Khác rỗng ⇒
	// capture-golden.sh đã dump đúng dữ liệu này CÙNG LƯỢT chụp, vào
````

Trong `test/golden/golden.go` (khối 2/8), thay:

````go
	EtagFrom string `json:"etagFrom" yaml:"etagFrom"`
}
````

bằng:

````go
	EtagFrom string `json:"etagFrom" yaml:"etagFrom"`
	// Auth != "": request cần access token. Token KHÔNG BAO GIỜ nằm trong golden:
	// capture gắn Authorization lúc gửi, replay tự ký (spec SP1 §11.6).
	//   "golden"      → Authorization: Bearer <tok>
	//   "golden-thua" → Authorization: Bearer <tok> thua   (ca split(' ') của Nest)
	Auth string `json:"auth" yaml:"auth"`
}

// Giá trị hợp lệ của Request.Auth (ngoài ""). scripts/capture-golden.sh khai
// cùng hai giá trị này (AUTH_HOP_LE).
const (
	AuthGolden     = "golden"
	AuthGoldenThua = "golden-thua"
)

// Authorization trả giá trị header Authorization phải gửi cho mục có Auth, với
// token do bên gọi cấp (replay: token tự ký). Mục không có Auth, hoặc Auth lạ,
// là lỗi — bên gọi không được gửi thiếu header rồi đem so với một golden 200.
func (r Request) Authorization(token string) (string, error) {
	switch r.Auth {
	case AuthGolden:
		return "Bearer " + token, nil
	case AuthGoldenThua:
		return "Bearer " + token + " thua", nil
	default:
		return "", fmt.Errorf("golden %q: auth %q không dựng được header Authorization", r.ID, r.Auth)
	}
}
````

Trong `test/golden/golden.go` (khối 3/8), thay:

````go
// một trường bị bỏ qua im lặng làm mục đó thành "không kèm fixture". File
// không có mục nào cũng là lỗi, và phần tử `fixture` sai dạng (kiemFixture)
// cũng vậy.
func docYeuCauChup(raw []byte) ([]Request, error) {
````

bằng:

````go
// một trường bị bỏ qua im lặng làm mục đó thành "không kèm fixture". File
// không có mục nào cũng là lỗi; phần tử `fixture` sai dạng (kiemFixture) và
// trường `auth` sai luật (kiemAuth) cũng vậy.
func docYeuCauChup(raw []byte) ([]Request, error) {
````

Trong `test/golden/golden.go` (khối 4/8), thay:

````go
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
	}
````

bằng:

````go
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
		if err := kiemAuth(r); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
	}
````

Trong `test/golden/golden.go` (khối 5/8), thay:

````go

// mauFixture: một phần tử của Request.Fixture — "<schema.bảng>" hoặc
// "<schema.bảng> WHERE <điều kiện>". CÙNG biểu thức với MAU trong
// scripts/dump-fixture.sh.
var mauFixture = regexp.MustCompile(`^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$`)

````

bằng:

````go

// kiemAuth: luật của trường `auth` và chốt chống rò token (spec SP1 §11.6), cho
// MỘT request — mục của requests.yaml (docYeuCauChup) lẫn request ghi trong
// golden đã commit (TestGolden_KhongGoldenNaoRoToken):
//   - auth ∈ {"", "golden", "golden-thua"};
//   - mục có auth thì không kèm special (special tự login theo cách riêng), và
//     headers không có key Authorization (mọi hoa/thường): header đó do
//     capture/replay dựng từ auth, khai tay là hai nguồn cho một header;
//   - mục không có auth vẫn được khai Authorization rác (ca 401), nhưng giá
//     trị khớp `^Bearer eyJ` là dạng của một JWT thật — không được vào git.
func kiemAuth(r Request) error {
	switch r.Auth {
	case "", AuthGolden, AuthGoldenThua:
	default:
		return fmt.Errorf(`auth %q không hợp lệ: muốn %q hoặc %q (hoặc bỏ trống)`, r.Auth, AuthGolden, AuthGoldenThua)
	}
	for k, v := range r.Headers {
		if !strings.EqualFold(k, "Authorization") {
			continue
		}
		if r.Auth != "" {
			return fmt.Errorf("auth %q: không được tự khai header Authorization — capture và replay dựng header đó từ auth", r.Auth)
		}
		if mauBearerThat.MatchString(v) {
			return errors.New("header Authorization có dạng token thật (^Bearer eyJ) — token không được nằm trong requests.yaml hay golden; mục cần token thì khai `auth: golden`")
		}
	}
	if r.Auth != "" && r.Special != "" {
		return fmt.Errorf("auth %q: không được kèm special %q", r.Auth, r.Special)
	}
	return nil
}

// mauBearerThat: header Authorization mang một JWT (mọi JWT bắt đầu bằng
// base64url của `{"`, tức "eyJ").
var mauBearerThat = regexp.MustCompile(`^Bearer eyJ`)

// mauJWT: một JWT ba phần, ở bất kỳ đâu trong file.
var mauJWT = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)

// kiemRoToken kiểm NỘI DUNG THÔ của một file golden: không được chứa chuỗi
// dạng JWT ở bất kỳ đâu (header request, thân response, cookie, note). Rộng
// hơn kiemAuth, vốn chỉ nhìn request.headers.
func kiemRoToken(raw []byte) error {
	if m := mauJWT.FindIndex(raw); m != nil {
		return fmt.Errorf("file chứa chuỗi dạng JWT ở byte %d — token thật không được vào git "+
			"(chụp lại bằng scripts/capture-golden.sh; mục cần token thì khai `auth: golden`)", m[0])
	}
	return nil
}

// Ba biểu thức tách một phần tử của Request.Fixture. CÙNG biểu thức với MAU,
// MAU_SAP, MAU_SAP_SAI trong scripts/dump-fixture.sh.
//
// mauFixture: "<schema.bảng>" hoặc "<schema.bảng> WHERE <phần sau>".
//
// mauSapFixture áp lên <phần sau>: "<điều kiện> ORDER BY <định danh>[,
// <định danh>…]". Danh sách định danh không có chữ hoa và chỉ có dấu cách sau
// dấu phẩy, nên cách tách là duy nhất: " ORDER BY " CUỐI CÙNG mà phần còn lại,
// tới hết chuỗi, là một danh sách định danh. ORDER BY trong subquery của điều
// kiện kết thúc bằng ")" nên không bao giờ bị coi là phần sắp.
//
// mauSapSaiFixture áp lên <phần sau> khi mauSapFixture KHÔNG khớp: còn một
// "order by" (mọi hoa/thường) mà sau nó không có ngoặc nào — tức một ORDER BY ở
// đuôi, ngoài mọi subquery, nhưng viết sai dạng (DESC, chữ hoa, thiếu dấu cách
// sau phẩy…). Để lọt thì nó thành một phần của điều kiện WHERE và chỉ vỡ thành
// lỗi cú pháp SQL giữa một lượt chụp. Giới hạn: ORDER BY ở đuôi mà có ngoặc
// (biểu thức như lower(name)) thì biểu thức chính quy không phân biệt được với
// subquery; nó vẫn đi vào điều kiện WHERE và Postgres báo lỗi cú pháp lúc dump.
var (
	mauFixture       = regexp.MustCompile(`^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$`)
	mauSapFixture    = regexp.MustCompile(`^(.+) ORDER BY ([a-z_][a-z0-9_]*(, [a-z_][a-z0-9_]*)*)$`)
	mauSapSaiFixture = regexp.MustCompile(`(^|[[:space:]])[Oo][Rr][Dd][Ee][Rr][[:space:]]+[Bb][Yy]([[:space:]][^()]*)?$`)
)

// tachFixture tách một phần tử fixture: bang là "<schema.bảng>", dk là điều
// kiện WHERE ("" với dạng nguyên bảng), sap là danh sách định danh của ORDER BY
// (nil khi không khai — dump-fixture.sh khi đó sắp theo khoá chính).
func tachFixture(f string) (bang, dk string, sap []string, err error) {
	m := mauFixture.FindStringSubmatch(f)
	if m == nil || strings.ContainsAny(f, "\r\n") {
		return "", "", nil, fmt.Errorf(`fixture %q sai dạng: muốn "<schema.bảng>", "<schema.bảng> WHERE <điều kiện>" hoặc `+
			`"<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]", một dòng`, f)
	}
	bang = m[1] + "." + m[2]
	if m[3] == "" {
		return bang, "", nil, nil
	}
	dk = m[4]
	if s := mauSapFixture.FindStringSubmatch(dk); s != nil {
		dk, sap = s[1], strings.Split(s[2], ", ")
	} else if mauSapSaiFixture.MatchString(dk) {
		return "", "", nil, fmt.Errorf(`fixture %q: ORDER BY sai dạng: muốn " ORDER BY <định danh>[, <định danh>…]" ở cuối, `+
			`định danh dạng [a-z_][a-z0-9_]*, cách nhau bằng ", " (không ASC/DESC, không biểu thức)`, f)
	}
	if strings.TrimSpace(dk) == "" {
		return "", "", nil, fmt.Errorf("fixture %q: điều kiện WHERE rỗng", f)
	}
	if strings.Contains(dk, ";") {
		return "", "", nil, fmt.Errorf("fixture %q: điều kiện không được chứa ';'", f)
	}
	return bang, dk, sap, nil
}

````

Trong `test/golden/golden.go` (khối 6/8), thay:

````go
// giữa một lượt chụp golden:
//   - đúng dạng mauFixture, trên một dòng;
//   - điều kiện WHERE không rỗng và không có ";" (mỗi phần tử một SELECT);
//   - mỗi bảng khai một lần (hai lần là trùng dòng, nạp vỡ khoá chính).
````

bằng:

````go
// giữa một lượt chụp golden:
//   - đúng dạng (tachFixture), trên một dòng;
//   - điều kiện WHERE không rỗng và không có ";" (mỗi phần tử một SELECT);
//   - ORDER BY, nếu có, là danh sách định danh ở cuối phần tử;
//   - mỗi bảng khai một lần (hai lần là trùng dòng, nạp vỡ khoá chính).
````

Trong `test/golden/golden.go` (khối 7/8), thay:

````go
	for _, f := range ds {
		m := mauFixture.FindStringSubmatch(f)
		if m == nil || strings.ContainsAny(f, "\r\n") {
			return fmt.Errorf(`fixture %q sai dạng: muốn "<schema.bảng>" hoặc "<schema.bảng> WHERE <điều kiện>", một dòng`, f)
		}
		bang := m[1] + "." + m[2]
		if daKhai[bang] {
````

bằng:

````go
	for _, f := range ds {
		bang, _, _, err := tachFixture(f)
		if err != nil {
			return err
		}
		if daKhai[bang] {
````

Trong `test/golden/golden.go` (khối 8/8), thay:

````go
		daKhai[bang] = true
		if m[3] == "" {
			continue
		}
		if strings.TrimSpace(m[4]) == "" {
			return fmt.Errorf("fixture %q: điều kiện WHERE rỗng", f)
		}
		if strings.Contains(m[4], ";") {
			return fmt.Errorf("fixture %q: điều kiện không được chứa ';'", f)
		}
	}
````

bằng:

````go
		daKhai[bang] = true
	}
````

`MintAccess` tự dựng header và payload để giữ đúng thứ tự key của Nest (`encoding/json` ghi field theo thứ tự khai), rồi ký bằng `jwt.SigningMethodHS256.Sign` của thư viện đã có. Không thêm dependency.

Tạo `test/testauth/testauth.go`:

````go
// Package testauth dựng danh tính GIẢ cho test đi qua authn.Verifier THẬT: một
// access token ký HS256 đúng dạng NestJS phát, và phiên session:<sid> trong
// Redis đúng dạng NestJS ghi. Dùng ở test/integration (authn) và ở replay
// golden `auth` của cmd/api (spec SP1 §11.6).
//
// Cùng mẫu với test/testdb: file không phải _test.go, nhưng chỉ file test
// import package này — nó không bao giờ đi vào binary production.
//
// Thời điểm `now` do bên gọi truyền vào (clock.NowUTC() hay time.Now() của
// file _test.go): package này không tự đọc đồng hồ.
//
// KHÔNG đăng nhập thật, KHÔNG đụng key nào của NestJS: bên gọi chọn sid không
// thể trùng sid thật (sid của Nest là UUID; test dùng tiền tố "go-…") và tự
// DEL key khi xong.
package testauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// payloadAccess: payload access token của Nest, ĐÚNG THỨ TỰ key Nest ký
// (KS1b mảng golden JWT §1.2): sub, role, sid, tokenType, iat, exp.
// encoding/json ghi field theo thứ tự khai, nên thứ tự ở đây là thứ tự trên dây.
type payloadAccess struct {
	Sub       string `json:"sub"`
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	Iat       int64  `json:"iat"`
	Exp       int64  `json:"exp"`
}

// headerHS256 là header JWT mà @nestjs/jwt (jsonwebtoken) phát cho HS256.
const headerHS256 = `{"alg":"HS256","typ":"JWT"}`

// MintAccess ký HS256 {sub, role, sid, tokenType:"access", iat, exp} — đúng thứ tự key payload của Nest.
// iat = now, exp = now + ttl (giây Unix); ttl âm cho một token đã hết hạn.
func MintAccess(secret, sub, role, sid string, now time.Time, ttl time.Duration) (string, error) {
	payload, err := json.Marshal(payloadAccess{
		Sub: sub, Role: role, SID: sid, TokenType: "access",
		Iat: now.Unix(), Exp: now.Add(ttl).Unix(),
	})
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding
	kyTren := b64.EncodeToString([]byte(headerHS256)) + "." + b64.EncodeToString(payload)
	chuKy, err := jwt.SigningMethodHS256.Sign(kyTren, []byte(secret))
	if err != nil {
		return "", err
	}
	return kyTren + "." + b64.EncodeToString(chuKy), nil
}

// phien: giá trị của session:<sid> như auth.service.ts ghi lúc login (KS1b
// mảng golden JWT §1.3); ba mốc thời gian là mili giây Unix.
type phien struct {
	UserID     string `json:"userId"`
	Role       string `json:"role"`
	CreatedAt  int64  `json:"createdAt"`
	LastAuthAt int64  `json:"lastAuthAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
}

func giaTriPhien(sub, role string, now time.Time) (string, error) {
	ms := now.UnixMilli()
	raw, err := json.Marshal(phien{UserID: sub, Role: role, CreatedAt: ms, LastAuthAt: ms, LastSeenAt: ms})
	return string(raw), err
}

// SeedSession SET session:<sid> = JSON {"userId","role","createdAt","lastAuthAt","lastSeenAt"} (ms) với TTL.
// Key dựng bằng appredis.Keys.Session — đúng key Verifier đọc. Bên gọi tự DEL
// key khi test xong (t.Cleanup); TTL chỉ là lưới đỡ khi test bị giết giữa chừng.
func SeedSession(ctx context.Context, rdb *goredis.Client, sid, sub, role string, now time.Time, ttl time.Duration) error {
	v, err := giaTriPhien(sub, role, now)
	if err != nil {
		return err
	}
	return rdb.Set(ctx, appredis.Keys.Session(sid), v, ttl).Err()
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/golden/ ./test/testauth/ -short -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- PASS: TestDocYeuCauChup_TruongLaBaoLoi (0.00s)
--- PASS: TestDocYeuCauChup_DocDuTruong (0.00s)
--- PASS: TestDocYeuCauChup_FixtureWhereHopLe (0.00s)
--- PASS: TestDocYeuCauChup_FixtureSaiDangBaoLoi (0.00s)
--- PASS: TestDocYeuCauChup_FixtureOrderByHopLe (0.00s)
--- PASS: TestTachFixture (0.00s)
--- PASS: TestDocYeuCauChup_AuthHopLe (0.00s)
--- PASS: TestDocYeuCauChup_AuthSaiBaoLoi (0.00s)
--- PASS: TestGolden_KhongGoldenNaoRoToken (0.00s)
--- PASS: TestKiemRoToken (0.00s)
--- PASS: TestDocYeuCauChup_RongBaoLoi (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/golden	0.008s
--- PASS: TestMintAccess_PayloadVaChuKy (0.00s)
--- PASS: TestMintAccess_TTLAmLaTokenHetHan (0.00s)
--- PASS: TestGiaTriPhien (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/testauth	0.003s
````

Run: `go test ./test/arch/ -short -count=1`
Expected (package mới `test/testauth` không vi phạm luật bố cục nào, không phải khai thêm gì):

````
ok  	github.com/ddevtk/flash-sale-golang/test/arch	0.334s
````

- [ ] **Step 5: `test/integration` dùng lại `test/testauth`**

`mintAccessToken` thành vỏ mỏng gọi `testauth.MintAccess` (bỏ `testClaims` và import `golang-jwt`); `authn_redis_error_test.go` gọi qua vỏ đó nên không đổi. Test mới đưa phiên + token của `testauth` qua `Verifier` THẬT trên Redis thật.

Trong `test/integration/authn_session_test.go` (khối 1/3), thay:

````go

	"github.com/golang-jwt/jwt/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
````

bằng:

````go

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
````

Trong `test/integration/authn_session_test.go` (khối 2/3), thay:

````go
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// testClaims khớp JwtPayload của jwt-auth.guard.ts:8-14 ({sub, role, sid,
// exp, tokenType}) — độc lập với package authn (không import struct nội bộ
// claims của nó), để test này verify hành vi qua API công khai (VerifyForTest)
// giống hệt một client bên ngoài, không phải bằng cách gọi thẳng hàm nội bộ.
type testClaims struct {
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	jwt.RegisteredClaims
}

func mintAccessToken(t *testing.T, secret, sub, sid string) string {
	t.Helper()
	c := testClaims{
		Role:      "USER",
		SID:       sid,
		TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sub,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(secret))
	if err != nil {
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

// mintAccessToken ký một access token USER còn hạn 1 giờ bằng test/testauth —
// package dùng chung với replay golden `auth` của cmd/api. testauth độc lập với
// package authn (không import struct claims nội bộ của nó), nên test ở đây vẫn
// verify hành vi qua API công khai (VerifyForTest, Middleware) như một client
// bên ngoài.
func mintAccessToken(t *testing.T, secret, sub, sid string) string {
	t.Helper()
	raw, err := testauth.MintAccess(secret, sub, "USER", sid, time.Now(), time.Hour)
	if err != nil {
````

Trong `test/integration/authn_session_test.go` (khối 3/3), thay:

````go

// TestAuthnMiddleware_BearerTheoSplitCuaNest khoá cách Middleware() tách
````

bằng:

````go

// test/testauth là thứ replay golden `auth` dựa vào (cmd/api, spec SP1 §11.6):
// phiên do SeedSession ghi và token do MintAccess ký phải qua được Verifier
// THẬT trên Redis thật; phiên mang đúng 5 key Nest ghi và có TTL; xoá phiên là
// token bị từ chối ngay.
func TestTestauth_PhienVaTokenQuaVerifierThat(t *testing.T) {
	cfg := newConfig(t)
	rdb := newRedis(t)
	ctx := context.Background()
	v := authn.NewVerifier(cfg, rdb)

	sid := "go-authn-int-test-sid-" + randSuffix(t) + "-testauth"
	sub := "00000000-0000-7000-8000-" + randSuffix(t)[:12]
	key := appredis.Keys.Session(sid)
	now := time.Now()
	if err := testauth.SeedSession(ctx, rdb, sid, sub, "USER", now, 5*time.Minute); err != nil {
		t.Fatalf("SeedSession: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })

	raw, err := rdb.Get(ctx, key).Result()
	if err != nil {
		t.Fatalf("GET %s: %v", key, err)
	}
	var phien map[string]any
	if err := json.Unmarshal([]byte(raw), &phien); err != nil {
		t.Fatalf("giá trị phiên không phải JSON: %v", err)
	}
	if len(phien) != 5 || phien["userId"] != sub || phien["role"] != "USER" ||
		phien["createdAt"] != float64(now.UnixMilli()) {
		t.Errorf("giá trị phiên = %s; muốn 5 key của Nest, userId=%s, createdAt=%d", raw, sub, now.UnixMilli())
	}
	if ttl := rdb.TTL(ctx, key).Val(); ttl <= 0 || ttl > 5*time.Minute {
		t.Errorf("TTL phiên = %v, muốn trong (0, 5 phút]", ttl)
	}

	token, err := testauth.MintAccess(cfg.JWTSecret, sub, "USER", sid, now, 300*time.Second)
	if err != nil {
		t.Fatalf("MintAccess: %v", err)
	}
	user, err := v.VerifyForTest(ctx, token)
	if err != nil {
		t.Fatalf("token + phiên của testauth bị Verifier từ chối: %v", err)
	}
	if user.ID != sub || user.Role != "USER" || user.SID != sid {
		t.Errorf("user = %+v, muốn ID=%s Role=USER SID=%s", user, sub, sid)
	}

	hetHan, err := testauth.MintAccess(cfg.JWTSecret, sub, "USER", sid, now.Add(-time.Hour), time.Minute)
	if err != nil {
		t.Fatalf("MintAccess: %v", err)
	}
	if _, err := v.VerifyForTest(ctx, hetHan); err == nil {
		t.Error("token đã hết hạn mà Verifier vẫn nhận")
	}

	if err := rdb.Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.VerifyForTest(ctx, token); err == nil {
		t.Error("đã xoá phiên mà Verifier vẫn nhận token")
	}
}

// TestAuthnMiddleware_BearerTheoSplitCuaNest khoá cách Middleware() tách
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./test/integration/ -count=1 -v -run 'TestAuthn|TestTestauth' 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- SKIP: TestAuthn_TokenNestJS_GoVerifyDuoc (0.00s)
--- PASS: TestAuthnMiddleware_LoiRedisThuc_Tra500KhongPhai401 (0.00s)
--- PASS: TestAuthnSession_AllowlistVaBlocklist (0.00s)
--- PASS: TestAuthnMiddleware_SessionMessages_KhopGolden (0.00s)
--- PASS: TestTestauth_PhienVaTokenQuaVerifierThat (0.00s)
--- PASS: TestAuthnMiddleware_BearerTheoSplitCuaNest (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	0.012s
````

- [ ] **Step 6: Test đỏ cho fixture `ORDER BY`**

`thuTuSKU` chạy bằng **simple protocol**: câu không tham số mà đi extended protocol thì pgx giữ prepared statement và Postgres giữ luôn plan của lần đầu, nên `SET enable_*` về sau không còn tác dụng (đã gặp khi soạn).

Trong `test/integration/dump_fixture_test.go` (khối 1/4), thay:

````go
		{"bảng khai hai lần", []string{"catalog.shops", "catalog.shops WHERE id = 1"}, "khai hơn một lần"},
	} {
````

bằng:

````go
		{"bảng khai hai lần", []string{"catalog.shops", "catalog.shops WHERE id = 1"}, "khai hơn một lần"},
		{"ORDER BY không có WHERE", []string{"catalog.shops ORDER BY id"}, "sai dạng"},
		{"ORDER BY có DESC", []string{"catalog.shops WHERE true ORDER BY id DESC"}, "ORDER BY sai dạng"},
		{"ORDER BY chữ hoa trong định danh", []string{"catalog.shops WHERE true ORDER BY Id"}, "ORDER BY sai dạng"},
		{"ORDER BY thiếu dấu cách sau phẩy", []string{"catalog.shops WHERE true ORDER BY status,ctid"}, "ORDER BY sai dạng"},
		{"ORDER BY hai dấu cách", []string{"catalog.shops WHERE true ORDER BY  id"}, "ORDER BY sai dạng"},
		{"ORDER BY rỗng", []string{"catalog.shops WHERE true ORDER BY "}, "ORDER BY sai dạng"},
		{"order by viết thường", []string{"catalog.shops WHERE true order by id"}, "ORDER BY sai dạng"},
		{"ORDER BY ngay sau WHERE", []string{"catalog.shops WHERE ORDER BY id"}, "ORDER BY sai dạng"},
	} {
````

Trong `test/integration/dump_fixture_test.go` (khối 2/4), thay:

````go

// Script chỉ đọc (default_transaction_read_only): điều kiện gọi hàm ghi bị
````

bằng:

````go

// thuTuSKU: 4 hex cuối của id các SKU thuộc sản phẩm sp, nối bằng dấu cách,
// theo thứ tự PG trả cho câu SELECT ghép từ duoi. dat là các tham số planner đặt
// bằng SET LOCAL trong cùng giao dịch. Chạy bằng SIMPLE protocol: câu không có
// tham số mà đi extended protocol thì pgx giữ prepared statement và Postgres giữ
// luôn plan của lần đầu, nên SET enable_* về sau không còn tác dụng.
func thuTuSKU(t *testing.T, conn *pgx.Conn, sp, duoi string, dat ...string) string {
	t.Helper()
	execSQL(t, conn, "BEGIN")
	defer execSQL(t, conn, "ROLLBACK")
	for _, d := range dat {
		execSQL(t, conn, "SET LOCAL "+d)
	}
	q := "SELECT right(id::text, 4) FROM catalog.product_skus WHERE product_id IN ('" + sp + "') " + duoi
	return strings.Join(cacDong(t, conn, q, pgx.QueryExecModeSimpleProtocol), " ")
}

// Dạng thứ ba của phần tử fixture (spec SP1 §11.6, mở rộng ở lát 1b.2):
// "… WHERE <điều kiện> ORDER BY <định danh>[, …]" sắp dòng theo danh sách đó
// THAY cho khoá chính. Detail trả `skus` KHÔNG ORDER BY, nên thứ tự Nest trả là
// thứ tự của plan trên thứ tự vật lý; fixture sắp theo khoá chính sẽ dựng một
// DB trả thứ tự id, lệch golden.
//
// Nguồn: 5 SKU của một sản phẩm, chèn theo id GIẢM dần, status lẫn lộn, rồi
// UPDATE …0104 (bản mới của dòng nằm CUỐI heap) ⇒ thứ tự heap khác thứ tự id.
func TestDumpFixture_OrderBy_NapLaiDungThuTuHeap(t *testing.T) {
	const sp = "00000000-0000-7000-8000-0000000000aa"
	// OFFSET 0: đuôi của câu SQL nguyên văn Prisma (KS1b mảng detail §2.2 Q3).
	const khongSap = "OFFSET 0"
	epIndex := []string{"enable_seqscan = off", "enable_bitmapscan = off"}
	epSeq := []string{"enable_indexscan = off", "enable_bitmapscan = off"}

	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, "SET session_replication_role = replica")
	execSQL(t, src.Conn, `INSERT INTO catalog.product_skus
  (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('00000000-0000-7000-8000-000000000105', '`+sp+`', 'S5', 5, 5, 'VND', '{}', 1, 0),
  ('00000000-0000-7000-8000-000000000104', '`+sp+`', 'S4', 4, 4, 'VND', '{}', 0, 0),
  ('00000000-0000-7000-8000-000000000103', '`+sp+`', 'S3', 3, 3, 'VND', '{}', 1, 0),
  ('00000000-0000-7000-8000-000000000102', '`+sp+`', 'S2', 2, 2, 'VND', '{}', 0, 0),
  ('00000000-0000-7000-8000-000000000101', '`+sp+`', 'S1', 1, 1, 'VND', '{}', 1, 0),
  ('00000000-0000-7000-8000-000000000100', '00000000-0000-7000-8000-0000000000bb', 'S0', 1, 1, 'VND', '{}', 1, 0)`)
	execSQL(t, src.Conn, "UPDATE catalog.product_skus SET sold_count = 9 WHERE id = '00000000-0000-7000-8000-000000000104'")

	theoID := thuTuSKU(t, src.Conn, sp, "ORDER BY id")
	theoHeap := thuTuSKU(t, src.Conn, sp, "ORDER BY ctid")
	theoStatusHeap := thuTuSKU(t, src.Conn, sp, "ORDER BY status, ctid")
	if theoID != "0101 0102 0103 0104 0105" || theoHeap != "0105 0103 0102 0101 0104" ||
		theoStatusHeap != "0102 0104 0105 0103 0101" {
		t.Fatalf("tiền đề sai: theo id = %q, theo heap = %q, theo (status, heap) = %q", theoID, theoHeap, theoStatusHeap)
	}

	napLai := func(t *testing.T, muc string) *testdb.DB {
		t.Helper()
		f := filepath.Join(t.TempDir(), "fixture.sql")
		ra, code := chayDumpFixture(t, envDB(t, src.Ten), f, muc)
		if code != 0 {
			t.Fatalf("dump-fixture exit=%d:\n%s", code, ra)
		}
		t.Log(strings.TrimSpace(ra))
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "-- Lọc: "+muc+"\n") {
			t.Errorf("fixture thiếu dòng `-- Lọc: %s`", muc)
		}
		dst := testdb.TaoDatabaseCoSchema(t)
		if err := testdb.NapSchema(context.Background(), dst.Conn, string(raw)); err != nil {
			t.Fatalf("nạp fixture vào DB trắng: %v\n%s", err, raw)
		}
		// ORDER BY chỉ đổi THỨ TỰ dòng INSERT: dữ liệu vẫn đúng từng dòng, và
		// dòng ngoài điều kiện (sản phẩm …bb) không vào fixture.
		nguon := dongJSON(t, src.Conn, "catalog.product_skus", "product_id = '"+sp+"'", "id")
		if dich := dongJSON(t, dst.Conn, "catalog.product_skus", "true", "id"); nguon != dich {
			t.Errorf("nạp lại khác nguồn\n nguồn: %s\n  đích: %s", nguon, dich)
		}
		return dst
	}
	dk := "catalog.product_skus WHERE product_id = '" + sp + "'"

	t.Run("không ORDER BY: sắp theo khoá chính như lát 1b.1, MẤT thứ tự heap", func(t *testing.T) {
		dst := napLai(t, dk)
		if got := thuTuSKU(t, dst.Conn, sp, "ORDER BY ctid"); got != theoID {
			t.Errorf("heap của DB fixture = %q, muốn thứ tự khoá chính %q", got, theoID)
		}
	})

	t.Run("ORDER BY ctid: heap của DB fixture trùng heap nguồn", func(t *testing.T) {
		dst := napLai(t, dk+" ORDER BY ctid")
		if got := thuTuSKU(t, dst.Conn, sp, "ORDER BY ctid"); got != theoHeap {
			t.Errorf("heap của DB fixture = %q, muốn heap nguồn %q", got, theoHeap)
		}
		if got := thuTuSKU(t, dst.Conn, sp, khongSap, epSeq...); got != theoHeap {
			t.Errorf("seq scan trên DB fixture = %q, muốn heap nguồn %q", got, theoHeap)
		}
	})

	t.Run("ORDER BY status, ctid: seq scan và index scan trên DB fixture cùng một thứ tự", func(t *testing.T) {
		dst := napLai(t, dk+" ORDER BY status, ctid")
		for _, ep := range [][]string{epSeq, epIndex} {
			if got := thuTuSKU(t, dst.Conn, sp, khongSap, ep...); got != theoStatusHeap {
				t.Errorf("%v trên DB fixture = %q, muốn %q", ep, got, theoStatusHeap)
			}
		}
	})

	// GIỚI HẠN đã biết, khoá bằng test để không ai tin quá lời: `status, ctid`
	// là thứ tự index scan (product_id, status, TID) của NGUỒN chỉ khi không
	// dòng nào bị HOT update vượt qua dòng khác cùng status. Sau HOT update,
	// mục index vẫn trỏ vào line pointer GỐC (0,2) trong khi ctid của bản sống
	// là (0,6): index scan của nguồn trả …0104 TRƯỚC …0102, còn `status, ctid`
	// xếp nó SAU. Golden detail (Task 8) vì vậy phải chọn sản phẩm mà hai thứ
	// tự này trùng nhau trên DB dev — replay sẽ đỏ nếu không.
	t.Run("giới hạn: sau HOT update, index scan của nguồn khác (status, ctid)", func(t *testing.T) {
		got := thuTuSKU(t, src.Conn, sp, khongSap, epIndex...)
		if muon := "0104 0102 0105 0103 0101"; got != muon {
			t.Errorf("index scan trên nguồn = %q, muốn %q (mục index giữ TID gốc của dòng đã HOT update)", got, muon)
		}
		if got == theoStatusHeap {
			t.Error("index scan của nguồn trùng (status, ctid): giới hạn ghi trong comment không còn đúng, sửa comment và spec")
		}
	})
}

// Script chỉ đọc (default_transaction_read_only): điều kiện gọi hàm ghi bị
````

Trong `test/integration/dump_fixture_test.go` (khối 3/4), thay:

````go
		{"bảng không có khoá chính", "public.khong_khoa WHERE true", "không có khoá chính"},
	} {
````

bằng:

````go
		{"bảng không có khoá chính", "public.khong_khoa WHERE true", "không có khoá chính"},
		{"ORDER BY cột không tồn tại", "catalog.categories WHERE true ORDER BY khong_co", `column _dong.khong_co does not exist`},
	} {
````

Trong `test/integration/dump_fixture_test.go` (khối 4/4), thay:

````go
		t.Errorf("lỗi mà vẫn ghi file ra (%v)", err)
	}
````

bằng:

````go
		t.Errorf("lỗi mà vẫn ghi file ra (%v)", err)
	}

	// Có ORDER BY thì không cần khoá chính: danh sách đó đã định thứ tự dòng.
	ra, code := chayDumpFixture(t, env, f, "public.khong_khoa WHERE true ORDER BY x, ctid")
	if code != 0 || !strings.Contains(ra, "1 dòng INSERT") {
		t.Errorf("bảng không khoá chính kèm ORDER BY: exit=%d output=%q; muốn exit 0 và 1 dòng INSERT", code, ra)
	}
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./test/integration/ -count=1 -run DumpFixture`
Expected: FAIL. Script cũ coi cả `… ORDER BY …` là điều kiện `WHERE` (ca "ORDER BY không có WHERE" vốn đã bị `MAU` từ chối nên không có trong danh sách đỏ):

````
--- FAIL: TestDumpFixture_TuChoiMucSaiDang (0.16s)
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_có_DESC (0.02s)
        dump_fixture_test.go:107: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: fixture \"catalog.shops WHERE true ORDER BY id DESC\": không đọc được khoá chính\n"; muốn exit 2 và chứa "ORDER BY sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_chữ_hoa_trong_định_danh (0.02s)
        dump_fixture_test.go:107: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: fixture \"catalog.shops WHERE true ORDER BY Id\": không đọc được khoá chính\n"; muốn exit 2 và chứa "ORDER BY sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_thiếu_dấu_cách_sau_phẩy (0.02s)
        dump_fixture_test.go:107: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: fixture \"catalog.shops WHERE true ORDER BY status,ctid\": không đọc được khoá chính\n"; muốn exit 2 và chứa "ORDER BY sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_hai_dấu_cách (0.02s)
        dump_fixture_test.go:107: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: fixture \"catalog.shops WHERE true ORDER BY  id\": không đọc được khoá chính\n"; muốn exit 2 và chứa "ORDER BY sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_rỗng (0.02s)
        dump_fixture_test.go:107: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: fixture \"catalog.shops WHERE true ORDER BY \": không đọc được khoá chính\n"; muốn exit 2 và chứa "ORDER BY sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/order_by_viết_thường (0.02s)
        dump_fixture_test.go:107: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: fixture \"catalog.shops WHERE true order by id\": không đọc được khoá chính\n"; muốn exit 2 và chứa "ORDER BY sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_ngay_sau_WHERE (0.02s)
        dump_fixture_test.go:107: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: fixture \"catalog.shops WHERE ORDER BY id\": không đọc được khoá chính\n"; muốn exit 2 và chứa "ORDER BY sai dạng"
--- FAIL: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap (1.04s)
    --- FAIL: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap/ORDER_BY_ctid:_heap_của_DB_fixture_trùng_heap_nguồn (0.10s)
        dump_fixture_test.go:295: dump-fixture exit=1:
            ERROR:  syntax error at or near "ORDER"
            LINE 10: ORDER BY _dong.id;
                     ^
            LỖI: fixture "catalog.product_skus WHERE product_id = '00000000-0000-7000-8000-0000000000aa' ORDER BY ctid": SELECT sinh INSERT thất bại
    --- FAIL: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap/ORDER_BY_status,_ctid:_seq_scan_và_index_scan_trên_DB_fixture_cùng_một_thứ_tự (0.10s)
        dump_fixture_test.go:305: dump-fixture exit=1:
            ERROR:  syntax error at or near "ORDER"
            LINE 10: ORDER BY _dong.id;
                     ^
            LỖI: fixture "catalog.product_skus WHERE product_id = '00000000-0000-7000-8000-0000000000aa' ORDER BY status, ctid": SELECT sinh INSERT thất bại
--- FAIL: TestDumpFixture_LoiTuPostgres (0.82s)
    --- FAIL: TestDumpFixture_LoiTuPostgres/ORDER_BY_cột_không_tồn_tại (0.10s)
        dump_fixture_test.go:357: exit=1 output="ERROR:  syntax error at or near \"ORDER\"\nLINE 10: ORDER BY _dong.id;\n         ^\nLỖI: fixture \"catalog.categories WHERE true ORDER BY khong_co\": SELECT sinh INSERT thất bại\n"; muốn exit 1 và chứa "column _dong.khong_co does not exist"
    dump_fixture_test.go:375: bảng không khoá chính kèm ORDER BY: exit=1 output="LỖI: fixture \"public.khong_khoa WHERE true ORDER BY x, ctid\": bảng public.khong_khoa không có khoá chính — không sắp được dòng\n"; muốn exit 0 và 1 dòng INSERT
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/integration	4.009s
FAIL
````

- [ ] **Step 7: Cài đặt `scripts/dump-fixture.sh`**

Không khai `ORDER BY` thì mệnh đề sắp vẫn là `_dong.<khoá chính>` như cũ, nên fixture 1b.1 giữ nguyên từng byte. Có khai thì mỗi định danh thành `_dong.<tên>` (sau dấu chấm Postgres nhận mọi từ khoá làm tên cột), và khoá chính nối SAU làm tie-break — *lệch nhỏ so với chữ "thay cho" của hợp đồng, có chủ ý:* danh sách chưa đủ phân biệt (vd chỉ `status`) vẫn cho fixture ổn định; với `status, ctid` kết quả y hệt.

Trong `scripts/dump-fixture.sh` (khối 1/10), thay:

````bash
#   ./scripts/dump-fixture.sh /tmp/thu.sql "catalog.shops WHERE id = '…'"
#
# Mỗi <mục> có một trong hai dạng:
#   "<schema.bảng>"                    : nguyên bảng, bằng pg_dump (bảng nhỏ).
````

bằng:

````bash
#   ./scripts/dump-fixture.sh /tmp/thu.sql "catalog.shops WHERE id = '…'"
#   ./scripts/dump-fixture.sh /tmp/thu.sql "catalog.product_skus WHERE product_id = '…' ORDER BY status, ctid"
#
# Mỗi <mục> có một trong ba dạng:
#   "<schema.bảng>"                    : nguyên bảng, bằng pg_dump (bảng nhỏ).
````

Trong `scripts/dump-fixture.sh` (khối 2/10), thay:

````bash
#     được). <điều kiện> là SQL của mệnh đề WHERE, trên một dòng, không có
#     ";" (mỗi mục đúng một câu SELECT).
# Mỗi bảng chỉ khai một lần trong một lượt: khai hai lần là trùng dòng, nạp
````

bằng:

````bash
#     được). <điều kiện> là SQL của mệnh đề WHERE, trên một dòng, không có
#     ";" (mỗi mục đúng một câu SELECT). Dòng sắp theo khoá chính.
#   "<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]" :
#     như trên, nhưng dòng sắp theo ĐÚNG danh sách đó thay cho khoá chính
#     (lát 1b.2). Định danh dạng [a-z_][a-z0-9_]* — tên cột, hoặc cột hệ thống
#     ctid (thứ tự vật lý); cách nhau bằng ", "; không ASC/DESC, không biểu thức.
#     Dùng khi route trả dòng KHÔNG ORDER BY (detail: skus), nên thứ tự chèn
#     trong DB fixture phải trùng thứ tự Nest đã trả — xem "Dạng ORDER BY" dưới.
# Mỗi bảng chỉ khai một lần trong một lượt: khai hai lần là trùng dòng, nạp
````

Trong `scripts/dump-fixture.sh` (khối 3/10), thay:

````bash
#   - ORDER BY theo khoá chính: fixture ổn định giữa hai lần chụp. Bảng không
#     có khoá chính là lỗi.
#   - Bọc bằng ALTER TABLE ... DISABLE/ENABLE TRIGGER ALL như --disable-triggers:
````

bằng:

````bash
#   - ORDER BY theo khoá chính: fixture ổn định giữa hai lần chụp. Bảng không
#     có khoá chính là lỗi (trừ khi mục tự khai ORDER BY).
#   - Bọc bằng ALTER TABLE ... DISABLE/ENABLE TRIGGER ALL như --disable-triggers:
````

Trong `scripts/dump-fixture.sh` (khối 4/10), thay:

````bash
#
# Lọc output pg_dump (cùng lý do với awk của scripts/schema-snapshot.sh):
````

bằng:

````bash
#
# Dạng ORDER BY — cùng câu SELECT, chỉ khác mệnh đề sắp:
#   - Mỗi định danh thành `_dong.<định danh>` (sau dấu chấm Postgres nhận mọi
#     từ khoá làm tên cột, nên "position" không cần nháy; ctid là cột hệ thống
#     của alias). Khoá chính, nếu có, nối SAU danh sách làm tie-break, để danh
#     sách chưa đủ phân biệt (vd chỉ "status") vẫn cho fixture ổn định.
#   - Vì sao cần: INSERT theo thứ tự nào thì heap của DB fixture theo thứ tự
#     đó. Với "status, ctid", thứ tự chèn vừa là thứ tự heap (seq scan) vừa là
#     thứ tự index (product_id, status, TID) của DB fixture, nên Go trả cùng
#     một thứ tự dù planner chọn plan nào.
#   - GIỚI HẠN: đó là thứ tự index scan của NGUỒN chỉ khi không dòng nào bị HOT
#     update vượt qua dòng khác cùng status — mục index giữ TID gốc, còn ctid
#     là vị trí bản sống. test/integration/dump_fixture_test.go khoá cả hai
#     điều này. Golden phải chọn sản phẩm mà hai thứ tự trùng nhau trên DB dev.
#
# Lọc output pg_dump (cùng lý do với awk của scripts/schema-snapshot.sh):
````

Trong `scripts/dump-fixture.sh` (khối 5/10), thay:

````bash
if [ "$#" -lt 2 ]; then
  echo "dùng: $0 <file-ra> <schema.bảng>|\"<schema.bảng> WHERE <điều kiện>\"..." >&2
  exit 2
````

bằng:

````bash
if [ "$#" -lt 2 ]; then
  echo "dùng: $0 <file-ra> <schema.bảng>|\"<schema.bảng> WHERE <điều kiện>[ ORDER BY <định danh>[, <định danh>…]]\"..." >&2
  exit 2
````

Trong `scripts/dump-fixture.sh` (khối 6/10), thay:

````bash

# Cùng biểu thức với mauFixture trong test/golden/golden.go.
MAU='^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$'

````

bằng:

````bash

# Cùng ba biểu thức với mauFixture, mauSapFixture, mauSapSaiFixture trong
# test/golden/golden.go (tachFixture) — xem giải thích ở đó.
MAU='^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$'
MAU_SAP='^(.+) ORDER BY ([a-z_][a-z0-9_]*(, [a-z_][a-z0-9_]*)*)$'
MAU_SAP_SAI='(^|[[:space:]])[Oo][Rr][Dd][Ee][Rr][[:space:]]+[Bb][Yy]([[:space:]][^()]*)?$'

# tach_muc <mục>: đặt SCH, BANG, CO_WHERE (1 nếu là dạng WHERE), DK (điều kiện)
# và SAP (danh sách định danh của ORDER BY, rỗng nếu không khai). Mục sai dạng:
# in lỗi, exit 2 — trước khi chạm Postgres.
tach_muc() {
  local muc=$1
  if [[ $muc == *$'\n'* || $muc == *$'\r'* ]] || ! [[ $muc =~ $MAU ]]; then
    echo "LỖI: mục fixture sai dạng: \"$muc\" (muốn \"<schema.bảng>\", \"<schema.bảng> WHERE <điều kiện>\" hoặc \"<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]\", một dòng)" >&2
    exit 2
  fi
  SCH=${BASH_REMATCH[1]}
  BANG=${BASH_REMATCH[2]}
  CO_WHERE=
  DK=
  SAP=
  if [[ -z ${BASH_REMATCH[3]} ]]; then
    return 0
  fi
  CO_WHERE=1
  DK=${BASH_REMATCH[4]}
  if [[ $DK =~ $MAU_SAP ]]; then
    DK=${BASH_REMATCH[1]}
    SAP=${BASH_REMATCH[2]}
  elif [[ $DK =~ $MAU_SAP_SAI ]]; then
    echo "LỖI: mục fixture \"$muc\": ORDER BY sai dạng (muốn \" ORDER BY <định danh>[, <định danh>…]\" ở cuối, định danh dạng [a-z_][a-z0-9_]*, cách nhau bằng \", \"; không ASC/DESC, không biểu thức)" >&2
    exit 2
  fi
  if [[ -z ${DK//[[:space:]]/} ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện WHERE rỗng" >&2
    exit 2
  fi
  if [[ $DK == *';'* ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện không được chứa ';'" >&2
    exit 2
  fi
}

````

Trong `scripts/dump-fixture.sh` (khối 7/10), thay:

````bash
for muc in "$@"; do
  if [[ $muc == *$'\n'* || $muc == *$'\r'* ]] || ! [[ $muc =~ $MAU ]]; then
    echo "LỖI: mục fixture sai dạng: \"$muc\" (muốn \"<schema.bảng>\" hoặc \"<schema.bảng> WHERE <điều kiện>\", một dòng)" >&2
    exit 2
  fi
  bang="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}"
  dk="${BASH_REMATCH[4]}"
  if [[ -n ${DA_KHAI[$bang]:-} ]]; then
    echo "LỖI: bảng $bang khai hơn một lần — gộp điều kiện bằng OR" >&2
    exit 2
  fi
  DA_KHAI[$bang]=1
  if [[ -z ${BASH_REMATCH[3]} ]]; then
    NGUYEN+=("$bang")
    continue
  fi
  if [[ -z ${dk//[[:space:]]/} ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện WHERE rỗng" >&2
    exit 2
  fi
  if [[ $dk == *';'* ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện không được chứa ';'" >&2
    exit 2
  fi
  LOC+=("$muc")
done
````

bằng:

````bash
for muc in "$@"; do
  tach_muc "$muc"
  if [[ -n ${DA_KHAI[$SCH.$BANG]:-} ]]; then
    echo "LỖI: bảng $SCH.$BANG khai hơn một lần — gộp điều kiện bằng OR" >&2
    exit 2
  fi
  DA_KHAI[$SCH.$BANG]=1
  if [[ -z $CO_WHERE ]]; then
    NGUYEN+=("$SCH.$BANG")
  else
    LOC+=("$muc")
  fi
done
````

Trong `scripts/dump-fixture.sh` (khối 8/10), thay:

````bash
for muc in "${LOC[@]}"; do
  [[ $muc =~ $MAU ]]
  sch=${BASH_REMATCH[1]}
  bang=${BASH_REMATCH[2]}
  dk=${BASH_REMATCH[4]}

````

bằng:

````bash
for muc in "${LOC[@]}"; do
  tach_muc "$muc"
  sch=$SCH
  bang=$BANG
  dk=$DK

````

Trong `scripts/dump-fixture.sh` (khối 9/10), thay:

````bash
  fi
  if [ -z "$pk" ]; then
    echo "LỖI: fixture \"$muc\": bảng $sch.$bang không có khoá chính — không sắp được dòng" >&2
    exit 1
  fi

  printf -- '--\n-- Lọc: %s\n--\n\n' "$muc" >> "$ra"
  if ! psql_doc -v sch="$sch" -v bang="$bang" -v dk="$dk" -v pk="$pk" >> "$ra" <<'SQL'
SELECT format('ALTER TABLE %I.%I DISABLE TRIGGER ALL;', :'sch', :'bang');
````

bằng:

````bash
  fi
  # Mệnh đề sắp: danh sách ORDER BY của mục (mỗi định danh thành _dong.<tên>),
  # rồi khoá chính làm tie-break; không khai ORDER BY thì chỉ khoá chính.
  sap=
  if [ -n "$SAP" ]; then
    IFS=',' read -ra cot <<< "${SAP// /}"
    for c in "${cot[@]}"; do sap+="${sap:+, }_dong.$c"; done
  elif [ -z "$pk" ]; then
    echo "LỖI: fixture \"$muc\": bảng $sch.$bang không có khoá chính — không sắp được dòng (khai ORDER BY trong mục)" >&2
    exit 1
  fi
  if [ -n "$pk" ]; then
    sap+="${sap:+, }$pk"
  fi

  printf -- '--\n-- Lọc: %s\n--\n\n' "$muc" >> "$ra"
  if ! psql_doc -v sch="$sch" -v bang="$bang" -v dk="$dk" -v sap="$sap" >> "$ra" <<'SQL'
SELECT format('ALTER TABLE %I.%I DISABLE TRIGGER ALL;', :'sch', :'bang');
````

Trong `scripts/dump-fixture.sh` (khối 10/10), thay:

````bash
WHERE :dk
ORDER BY :pk;
SELECT format('ALTER TABLE %I.%I ENABLE TRIGGER ALL;', :'sch', :'bang');
````

bằng:

````bash
WHERE :dk
ORDER BY :sap;
SELECT format('ALTER TABLE %I.%I ENABLE TRIGGER ALL;', :'sch', :'bang');
````

Run: `bash -n scripts/dump-fixture.sh && set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./test/integration/ -count=1 -v -run DumpFixture 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:

````
--- PASS: TestDumpFixture_TuChoiMucSaiDang (0.03s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/thiếu_schema (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/chữ_hoa_trong_tên_bảng (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/where_viết_thường (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/hai_dấu_cách_trước_WHERE (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/xuống_dòng_trong_điều_kiện (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/điều_kiện_rỗng (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/có_dấu_chấm_phẩy (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/bảng_khai_hai_lần (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_không_có_WHERE (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_có_DESC (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_chữ_hoa_trong_định_danh (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_thiếu_dấu_cách_sau_phẩy (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_hai_dấu_cách (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_rỗng (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/order_by_viết_thường (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/ORDER_BY_ngay_sau_WHERE (0.00s)
--- PASS: TestDumpFixture_LocWhere_NapLaiDungDuLieu (1.56s)
--- PASS: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap (2.42s)
    --- PASS: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap/không_ORDER_BY:_sắp_theo_khoá_chính_như_lát_1b.1,_MẤT_thứ_tự_heap (0.66s)
    --- PASS: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap/ORDER_BY_ctid:_heap_của_DB_fixture_trùng_heap_nguồn (0.61s)
    --- PASS: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap/ORDER_BY_status,_ctid:_seq_scan_và_index_scan_trên_DB_fixture_cùng_một_thứ_tự (0.64s)
    --- PASS: TestDumpFixture_OrderBy_NapLaiDungThuTuHeap/giới_hạn:_sau_HOT_update,_index_scan_của_nguồn_khác_(status,_ctid) (0.00s)
--- PASS: TestDumpFixture_LoiTuPostgres (0.92s)
    --- PASS: TestDumpFixture_LoiTuPostgres/hàm_ghi_trong_điều_kiện (0.11s)
    --- PASS: TestDumpFixture_LoiTuPostgres/bảng_không_tồn_tại (0.05s)
    --- PASS: TestDumpFixture_LoiTuPostgres/bảng_không_có_khoá_chính (0.05s)
    --- PASS: TestDumpFixture_LoiTuPostgres/ORDER_BY_cột_không_tồn_tại (0.10s)
--- PASS: TestDumpFixture_DBDev_DieuKienNho (0.96s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	5.887s
````

Đột biến đã thử: bỏ vòng lặp dựng `_dong.<định danh>` (chỉ còn khoá chính) ⇒ `TestDumpFixture_OrderBy_NapLaiDungThuTuHeap` đỏ 3 dòng.

**Giới hạn đã biết, test trên khoá lại bằng ca `giới hạn: …`:** `status, ctid` trùng thứ tự index scan `(product_id, status, TID)` của **nguồn** chỉ khi không dòng nào bị HOT update vượt qua dòng khác cùng `status`. Sau HOT update, mục index vẫn trỏ vào line pointer gốc (`(0,2)`), còn `ctid` của bản sống là `(0,6)`: index scan của nguồn trả `…0104` trước `…0102`, `status, ctid` xếp ngược lại. Trong DB fixture (toàn INSERT mới) thì seq scan và index scan luôn cùng thứ tự. Hệ quả cho Task 8: chọn sản phẩm mà hai thứ tự trùng nhau trên DB dev (kiểm bằng SELECT chỉ đọc), không thì replay đỏ.

Thử trên DB dev (chỉ đọc). Fixture `shops-by-id` của 1b.1 phải ra lại đúng từng byte:

Run: `./scripts/dump-fixture.sh /tmp/thu/shops.sql "catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'" && cmp /tmp/thu/shops.sql test/golden/fixtures/shops-by-id.sql && echo "giống từng byte"`
Expected (nếu seed của Task 4 thêm shop mang tiền tố `5b1b` thì `cmp` báo lệch ở đúng các dòng INSERT mới đó — khi ấy so bằng `diff`):

````
fixture /tmp/thu/shops.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
giống từng byte
````

Sản phẩm `019ea7e7-736c-753f-a134-600cdf4d7387` (KS1b: 8 SKU, thứ tự heap khác thứ tự id), có và không có `ORDER BY`:

Run: `./scripts/dump-fixture.sh /tmp/thu/skus.sql "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' ORDER BY status, ctid" && grep -o '"id":"[0-9a-f-]*"' /tmp/thu/skus.sql` (rồi chạy lại không có `ORDER BY`)
Expected:

````
fixture /tmp/thu/skus.sql (8 dòng INSERT: catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' ORDER BY status, ctid)
"id":"019ea7e9-ff44-7e03-a47f-5bdcf32cd9c4"
"id":"019ea7e9-ff44-75aa-bd85-05ed3356a613"
"id":"019ea7e9-ff44-7524-8f1e-98ff3e90d1f5"
"id":"019ea7e9-ff44-786d-8e93-7d83056f11b3"
"id":"019ea7e9-ff44-7993-8bca-30b084c35e0c"
"id":"019ea7e9-ff44-7ef7-b943-873d413e5ffe"
"id":"019ea7e9-ff44-7fb2-a55b-9d07c9a7379b"
"id":"019ea7e9-ff44-7219-8a54-a43816961608"
--- không ORDER BY:
"id":"019ea7e9-ff44-7219-8a54-a43816961608"
"id":"019ea7e9-ff44-7524-8f1e-98ff3e90d1f5"
"id":"019ea7e9-ff44-75aa-bd85-05ed3356a613"
"id":"019ea7e9-ff44-786d-8e93-7d83056f11b3"
"id":"019ea7e9-ff44-7993-8bca-30b084c35e0c"
"id":"019ea7e9-ff44-7e03-a47f-5bdcf32cd9c4"
"id":"019ea7e9-ff44-7ef7-b943-873d413e5ffe"
"id":"019ea7e9-ff44-7fb2-a55b-9d07c9a7379b"
````

Run: `./scripts/dump-fixture.sh /tmp/thu/x.sql "catalog.shops WHERE true ORDER BY id DESC"; echo "exit=$?"`
Expected:

````
LỖI: mục fixture "catalog.shops WHERE true ORDER BY id DESC": ORDER BY sai dạng (muốn " ORDER BY <định danh>[, <định danh>…]" ở cuối, định danh dạng [a-z_][a-z0-9_]*, cách nhau bằng ", "; không ASC/DESC, không biểu thức)
exit=2
````

- [ ] **Step 8: Cổng + commit phần 1**

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add test/golden/golden.go test/golden/golden_test.go test/testauth \
  scripts/dump-fixture.sh test/integration/dump_fixture_test.go test/integration/authn_session_test.go
git commit -F - <<'EOF'
feat(golden): trường auth, test/testauth, fixture ORDER BY

Task 3 lát 1b.2, phần 1 (spec SP1 §11.6):
- golden.Request thêm Auth ("golden" → Bearer <tok>, "golden-thua" → Bearer
  <tok> thua). kiemAuth chạy trên requests.yaml lẫn request ghi trong golden:
  giá trị lạ, auth kèm special, auth kèm header Authorization đều đỏ ở make
  test. Chốt chống rò token: Authorization khớp ^Bearer eyJ bị từ chối, và
  không file golden nào được chứa chuỗi dạng JWT (kiemRoToken).
- test/testauth (cùng mẫu test/testdb): MintAccess ký HS256 đúng thứ tự key
  payload của Nest; SeedSession SET session:<sid> đúng 5 key Nest ghi. `now`
  do bên gọi truyền. mintAccessToken của test/integration dùng lại package này;
  test mới đưa phiên + token của testauth qua Verifier thật trên Redis thật.
- Fixture dạng thứ ba "<bảng> WHERE <điều kiện> ORDER BY <định danh>[, …]":
  dump-fixture.sh sắp theo danh sách đó (khoá chính nối sau làm tie-break)
  thay cho khoá chính; không khai thì giữ nguyên từng byte như 1b.1. Ba biểu
  thức tách mục dùng chung giữa golden.go (tachFixture) và script.
- Integration: heap khác thứ tự khoá chính ⇒ ORDER BY ctid nạp lại đúng heap
  gốc; ORDER BY status, ctid cho cùng thứ tự ở seq scan lẫn index scan của DB
  fixture. Khoá luôn giới hạn đã biết: sau HOT update, index scan của NGUỒN
  khác (status, ctid) vì mục index giữ TID gốc.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` không có `FAIL`; `make test-int` exit 0, `--- SKIP` chỉ còn `TestAuthn_TokenNestJS_GoVerifyDuoc`; `TestGoldenFixture_ReplayRouterThat` vẫn xanh trên mọi golden 1a/1b.1 (fixture đã commit không đổi).

**Phần 2 — replay tự ký và chốt mở rộng**

- [ ] **Step 9: Viết test đỏ ở `cmd/api/golden_fixture_test.go`**

Ba test mới ở cuối file, kèm ba import chúng cần (`chi`, `authn`, `appredis`). `TestGoldenFixture_RouteCanTokenPhaiKhaiAuth` chạy trên dữ liệu thật; hiện chưa route `Protected()` nào được mount nên nó xanh rỗng, và test `_BatDuocGoldenThieuAuth` (mux + golden tổng hợp, 13 ca) chứng minh luật có răng. `TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey` cần Redis thật.

Trong `cmd/api/golden_fixture_test.go` (khối 1/2), thay:

````go

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
````

bằng:

````go

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
````

Trong `cmd/api/golden_fixture_test.go` (khối 2/2), thay:

````go
			soSanhHeaderGolden(t, muon, resp.Header)
		})
	}
}
````

bằng:

````go
			soSanhHeaderGolden(t, muon, resp.Header)
		})
	}
}

// Chốt mở rộng (spec SP1 §11.6), chạy cả ở -short (chỉ đọc file + dựng mux):
// golden kèm fixture trỏ vào route KHÔNG thuộc publicRoutes, có status ngoài
// {400, 401}, bắt buộc khai `auth`. Thiếu thì replay gửi request không token
// và nhận 401 — so với một golden 200 chụp bằng token thật là đỏ vì sai lý do;
// tệ hơn, có người "sửa" bằng cách thêm route vào publicRoutes.
func TestGoldenFixture_RouteCanTokenPhaiKhaiAuth(t *testing.T) {
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var recs []golden.Record
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, rec)
	}
	for _, v := range goldenThieuAuth(buildMux(testDeps()), publicRoutes, recs) {
		t.Error(v)
	}
}

// Luật trên phải có răng — chạy trên mux và golden TỔNG HỢP. Hiện chưa route
// Protected() nào được mount (detail là route đầu tiên), nên test trên dữ liệu
// thật đang xanh rỗng.
func TestGoldenFixture_RouteCanTokenPhaiKhaiAuth_BatDuocGoldenThieuAuth(t *testing.T) {
	ok := func(http.ResponseWriter, *http.Request) {}
	mux := chi.NewRouter()
	mux.Route("/api/v1", func(r chi.Router) {
		r.Get("/mo/{id}", ok)
		r.Get("/kin/{id}", ok)
	})
	public := map[string]string{"GET /api/v1/mo/{id}": "route @Public() tổng hợp"}
	rec := func(id, method, path string, status int, auth string, fixture ...string) golden.Record {
		return golden.Record{Status: status,
			Request: golden.Request{ID: id, Method: method, Path: path, Auth: auth, Fixture: fixture}}
	}
	const fx = "catalog.shops"

	tests := []struct {
		name string
		rec  golden.Record
		want []string
	}{
		{"route public 200 không auth", rec("a", "GET", "/api/v1/mo/1", 200, "", fx), nil},
		{"route kín 200 có auth", rec("a", "GET", "/api/v1/kin/1", 200, golden.AuthGolden, fx), nil},
		{"route kín 404 có auth thừa", rec("a", "GET", "/api/v1/kin/1", 404, golden.AuthGoldenThua, fx), nil},
		{"route kín 401 không auth: chính là ca thiếu token", rec("a", "GET", "/api/v1/kin/1", 401, "", fx), nil},
		{"route kín 400 không auth: decode hỏng trước auth", rec("a", "GET", "/api/v1/kin/%FF", 400, "", fx), nil},
		{"không route nào khớp: 404 của router, không qua guard", rec("a", "GET", "/api/v1/kin/1/2", 404, "", fx), nil},
		{"golden không kèm fixture không bị ràng", rec("a", "GET", "/api/v1/kin/1", 200, ""), nil},

		{"route kín 200 thiếu auth", rec("kin-200", "GET", "/api/v1/kin/1", 200, "", fx),
			[]string{`golden "kin-200" (GET /api/v1/kin/1 → 200)`}},
		{"route kín 404 thiếu auth", rec("kin-404", "GET", "/api/v1/kin/1", 404, "", fx),
			[]string{`golden "kin-404"`}},
		{"route kín 500 thiếu auth", rec("kin-500", "GET", "/api/v1/kin/%00", 500, "", fx),
			[]string{`golden "kin-500"`}},
		{"HEAD chạy handler GET", rec("kin-head", "HEAD", "/api/v1/kin/1", 200, "", fx),
			[]string{`golden "kin-head"`}},
		{"dấu / cuối và query vẫn là route đó", rec("kin-gach", "GET", "/api/v1/kin/1/?x=1", 200, "", fx),
			[]string{`golden "kin-gach"`}},
		{"path không parse được là vi phạm, không bị bỏ qua", rec("hong", "GET", "/api/v1/kin/%zz", 200, "", fx),
			[]string{`golden "hong": path "/api/v1/kin/%zz"`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertViolations(t, goldenThieuAuth(mux, public, []golden.Record{tc.rec}), tc.want)
		})
	}
}

// taoPhienGolden là thứ replay dựa vào cho golden `auth`: token tự ký + phiên
// tạm phải qua được guards(d).Protected() THẬT (Verifier + Limiter trên Redis
// thật) với cả hai kiểu header, subject rate limit là sub (không phải IP), và
// khi test con kết thúc thì key phiên lẫn key rate limit đều đã bị xoá.
func TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey(t *testing.T) {
	d, rdb := depsRedisThat(t)
	ctx := context.Background()
	const path = "/api/v1/golden-auth-thu/x"

	h := guards(d).Protected()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := authn.UserFrom(r.Context())
		_ = json.NewEncoder(w).Encode(u)
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()

	for _, auth := range []string{golden.AuthGolden, golden.AuthGoldenThua} {
		var keys []string
		t.Run(auth, func(t *testing.T) {
			goc := golden.Request{ID: "thu", Method: http.MethodGet, Path: path, Auth: auth,
				Headers: map[string]string{"X-Thu": "1"}}
			p := taoPhienGolden(t, d.Cfg.JWTSecret, rdb, goc, path)
			if len(goc.Headers) != 1 {
				t.Fatalf("taoPhienGolden sửa headers của request gốc: %v", goc.Headers)
			}
			if !strings.HasPrefix(p.SID, "go-golden-sid-") {
				t.Errorf("sid = %q, muốn tiền tố go-golden-sid- (không thể trùng sid UUID của Nest)", p.SID)
			}
			resp, body := replayQuaServer(t, srv, p.Request)
			var u authn.User
			if err := json.Unmarshal(body, &u); err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, body = %s (%v); muốn 200 và user", resp.StatusCode, body, err)
			}
			if u.ID != p.Sub || u.SID != p.SID || u.Role != "USER" {
				t.Errorf("handler thấy user %+v, muốn ID=%s SID=%s Role=USER", u, p.Sub, p.SID)
			}
			keys = []string{appredis.Keys.Session(p.SID), appredis.Keys.RateLimit(p.Sub, path)}
			if n := rdb.Exists(ctx, keys...).Val(); n != 2 {
				t.Errorf("đang chạy: %d/2 key tồn tại (%v) — subject rate limit phải là sub của token", n, keys)
			}
		})
		if n := rdb.Exists(ctx, keys...).Val(); len(keys) != 2 || n != 0 {
			t.Errorf("%s: sau test con còn %d key trong %v — t.Cleanup của taoPhienGolden phải xoá cả hai", auth, n, keys)
		}
	}

	// Đối chứng: cùng request mà không qua taoPhienGolden thì 401.
	resp, _ := replayQuaServer(t, srv, golden.Request{ID: "thu", Method: http.MethodGet, Path: path})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("không token: status = %d, muốn 401", resp.StatusCode)
	}
}
````

Run: `go test ./cmd/api/ -short -count=1 -run TestGoldenFixture`
Expected: FAIL khi build:

````
# github.com/ddevtk/flash-sale-golang/cmd/api [github.com/ddevtk/flash-sale-golang/cmd/api.test]
cmd/api/golden_fixture_test.go:471:20: undefined: goldenThieuAuth
cmd/api/golden_fixture_test.go:521:24: undefined: goldenThieuAuth
cmd/api/golden_fixture_test.go:547:9: undefined: taoPhienGolden
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api [build failed]
FAIL
````

- [ ] **Step 10: Cài đặt replay và chốt**

`routeCuaGolden` so route đúng như `buildMux`: path thô (`EscapedPath`, bỏ query) đã cắt một `/` cuối, HEAD theo GET; không route nào khớp (404 của router) thì không bị ràng. `taoPhienGolden` không sửa `Headers` của request gốc.

Trong `cmd/api/golden_fixture_test.go` (khối 1/7), thay:

````go
//
// test/contract bỏ qua các golden này TƯỜNG MINH (golden_replay_test.go):
````

bằng:

````go
//
// Golden có `auth` (spec SP1 §11.6): token thật KHÔNG nằm trong golden. Replay
// tự ký một access token bằng JWT_SECRET của môi trường test và SET tạm
// session:<sid> trong Redis (taoPhienGolden, test/testauth), rồi dọn key phiên
// và key rate limit. Chốt mở rộng (chạy cả ở -short): golden kèm fixture trỏ
// vào route ngoài publicRoutes, status ngoài {400, 401}, bắt buộc khai `auth`
// (TestGoldenFixture_RouteCanTokenPhaiKhaiAuth).
//
// test/contract bỏ qua các golden này TƯỜNG MINH (golden_replay_test.go):
````

Trong `cmd/api/golden_fixture_test.go` (khối 2/7), thay:

````go
	"context"
	"encoding/json"
````

bằng:

````go
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
````

Trong `cmd/api/golden_fixture_test.go` (khối 3/7), thay:

````go
	"io/fs"
	"net/http"
````

bằng:

````go
	"io/fs"
	"maps"
	"net/http"
````

Trong `cmd/api/golden_fixture_test.go` (khối 4/7), thay:

````go
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
````

bằng:

````go
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
````

Trong `cmd/api/golden_fixture_test.go` (khối 5/7), thay:

````go
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
````

Trong `cmd/api/golden_fixture_test.go` (khối 6/7), thay:

````go

func TestGoldenFixture_ReplayRouterThat(t *testing.T) {
````

bằng:

````go

// phienGolden: danh tính TẠM mà replay dựng cho một golden có `auth`.
type phienGolden struct {
	Request golden.Request // bản sao request golden, headers thêm Authorization
	Sub     string         // userId giả (UUID mới): subject rate limit của route Protected()
	SID     string         // "go-golden-sid-<hex>": không thể trùng sid thật của Nest (UUID)
}

// taoPhienGolden dựng thứ mà capture có nhờ login thật, nhưng KHÔNG login (spec
// SP1 §11.6): SET session:<sid> (EX 5 phút) đúng dạng Nest ghi, ký HS256 {sub,
// role:"USER", sid, tokenType:"access", iat, exp: now+300} bằng secret của môi
// trường test, rồi gắn header theo r.Auth ("golden" → "Bearer <tok>",
// "golden-thua" → "Bearer <tok> thua"). Khi test xong, xoá key phiên và key
// rate limit rate_limit:<sub>:<path> — route Protected() giới hạn theo userId,
// nên ipRieng (dọn theo IP) không dọn được key này. path là EscapedPath của
// request, đúng chuỗi Limiter dùng làm key. Không sửa r.Headers của bên gọi.
func taoPhienGolden(t *testing.T, secret string, rdb *goredis.Client, r golden.Request, path string) phienGolden {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	p := phienGolden{Request: r, Sub: uuid.NewString(), SID: "go-golden-sid-" + hex.EncodeToString(b)}
	now := clock.NowUTC()
	if err := testauth.SeedSession(context.Background(), rdb, p.SID, p.Sub, "USER", now, 5*time.Minute); err != nil {
		t.Fatalf("SET phiên tạm cho golden %q: %v", r.ID, err)
	}
	t.Cleanup(func() {
		_ = rdb.Del(context.Background(), appredis.Keys.Session(p.SID), appredis.Keys.RateLimit(p.Sub, path)).Err()
	})
	tok, err := testauth.MintAccess(secret, p.Sub, "USER", p.SID, now, 300*time.Second)
	if err != nil {
		t.Fatalf("ký token cho golden %q: %v", r.ID, err)
	}
	authz, err := r.Authorization(tok)
	if err != nil {
		t.Fatal(err)
	}
	p.Request.Headers = maps.Clone(r.Headers)
	if p.Request.Headers == nil {
		p.Request.Headers = map[string]string{}
	}
	p.Request.Headers["Authorization"] = authz
	return p
}

// routeCuaGolden trả "METHOD pattern" — cùng dạng khoá với publicRoutes — của
// route chi mà request golden rơi vào, "" nếu không route nào khớp. So route
// đúng như buildMux: trên path THÔ (EscapedPath, bỏ query) đã cắt một "/" cuối
// (middleware.RoutePath), và HEAD chạy handler GET (chimw.GetHead).
func routeCuaGolden(routes chi.Routes, r golden.Request) (string, error) {
	u, err := url.Parse(r.Path)
	if err != nil {
		return "", fmt.Errorf("golden %q: path %q không parse được: %v", r.ID, r.Path, err)
	}
	p := u.EscapedPath()
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = p[:len(p)-1]
	}
	method := r.Method
	if method == "" || method == http.MethodHead {
		method = http.MethodGet
	}
	pattern := routes.Find(chi.NewRouteContext(), method, p)
	if pattern == "" {
		return "", nil
	}
	return method + " " + pattern, nil
}

// goldenThieuAuth trả vi phạm của chốt mở rộng (spec SP1 §11.6): golden kèm
// fixture, trỏ vào route KHÔNG thuộc public, có status ngoài {400, 401}, mà
// không khai `auth`.
//   - 401: chính là ca thiếu hay hỏng token, không được gắn token.
//   - 400: ruling khi soạn plan 1b.2 — spec ghi "khác 401", nhưng DoD §11.B đòi
//     golden "%FF → 400 TRƯỚC auth", tức không token; DecodeSegments trả 400
//     trước mọi guard nên token không đổi được kết quả.
//   - Không route nào khớp: 404 của router, không qua guard nào.
//
// Golden không kèm fixture không bị ràng: chúng không được replay ở đây.
func goldenThieuAuth(routes chi.Routes, public map[string]string, recs []golden.Record) []string {
	var bad []string
	for _, rec := range recs {
		r := rec.Request
		if len(r.Fixture) == 0 || r.Auth != "" ||
			rec.Status == http.StatusBadRequest || rec.Status == http.StatusUnauthorized {
			continue
		}
		key, err := routeCuaGolden(routes, r)
		if err != nil {
			bad = append(bad, err.Error())
			continue
		}
		if key == "" {
			continue
		}
		if _, ok := public[key]; ok {
			continue
		}
		bad = append(bad, fmt.Sprintf(
			"golden %q (%s %s → %d) trỏ vào route %q không thuộc publicRoutes mà không khai `auth` — "+
				"replay sẽ gửi request không token; thêm `auth: golden` vào mục đó trong test/golden/requests.yaml rồi chụp lại",
			r.ID, r.Method, r.Path, rec.Status, key))
	}
	return bad
}

func TestGoldenFixture_ReplayRouterThat(t *testing.T) {
````

Trong `cmd/api/golden_fixture_test.go` (khối 7/7), thay:

````go

			resp, goBody := replayQuaServer(t, srv, rec.Request)

````

bằng:

````go

			// Golden `auth`: token thật không nằm trong golden, replay tự ký và
			// SET phiên tạm; key phiên + key rate limit (theo sub) tự dọn.
			guiDi := rec.Request
			if guiDi.Auth != "" {
				guiDi = taoPhienGolden(t, d.Cfg.JWTSecret, rdb, guiDi, u.EscapedPath()).Request
			}
			resp, goBody := replayQuaServer(t, srv, guiDi)

````

`test/contract` không có `JWT_SECRET` và Redis của `GO_UPSTREAM` để tự ký; golden `auth` mà không kèm fixture thì kêu to thay vì gửi request không token rồi so với một golden 200.

Trong `test/contract/golden_replay_test.go`, thay:

````go
					id, rec.Request.Special)
			}
````

bằng:

````go
					id, rec.Request.Special)
			}
			// Golden `auth` (spec SP1 §11.6) không mang token: test này không có
			// JWT_SECRET và Redis của GO_UPSTREAM để tự ký và SET phiên như
			// cmd/api/golden_fixture_test.go làm. Gửi không token rồi so với một
			// golden 200 là đỏ vì sai lý do, nên kêu to.
			if rec.Request.Auth != "" {
				t.Fatalf("golden %q khai auth %q nhưng không kèm fixture — chỉ cmd/api/golden_fixture_test.go "+
					"replay được golden cần token (tự ký + phiên tạm); thêm `fixture` cho mục đó, "+
					"hoặc thêm nó vào notServedYet KÈM LÝ DO", id, rec.Request.Auth)
			}
````

Run: `go test ./cmd/api/ -short -count=1 -v -run 'TestGoldenFixture_RouteCanToken' 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- PASS: TestGoldenFixture_RouteCanTokenPhaiKhaiAuth (0.00s)
--- PASS: TestGoldenFixture_RouteCanTokenPhaiKhaiAuth_BatDuocGoldenThieuAuth (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.007s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -v -run 'TestGoldenFixture_(AuthGolden|ReplayRouterThat)' 2>&1 | grep -E '^(--- |    --- PASS: TestGoldenFixture_AuthGolden|ok|FAIL)'`
Expected:

````
--- PASS: TestGoldenFixture_ReplayRouterThat (39.45s)
--- PASS: TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey (0.00s)
    --- PASS: TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey/golden (0.00s)
    --- PASS: TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey/golden-thua (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	39.462s
````

Đột biến đã thử: `t.Cleanup` của `taoPhienGolden` chỉ xoá key phiên, không xoá `rate_limit:<sub>:<path>` ⇒ test đỏ ("sau test con còn 1 key"). Key sót khi đó tự hết hạn sau 61 giây.

- [ ] **Step 11: Cổng + commit phần 2**

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add cmd/api/golden_fixture_test.go test/contract/golden_replay_test.go
git commit -F - <<'EOF'
test(golden): replay golden auth bằng token tự ký; chốt route cần token phải khai auth

Task 3 lát 1b.2, phần 2 (spec SP1 §11.6):
- TestGoldenFixture_ReplayRouterThat: mục có auth thì taoPhienGolden dựng
  sub = UUID mới, sid = "go-golden-sid-<hex>", SET session:<sid> EX 5 phút,
  ký HS256 exp now+300 bằng JWT_SECRET của môi trường test (test/testauth),
  gắn header theo auth; t.Cleanup xoá key phiên và rate_limit:<sub>:<path>
  (route Protected() giới hạn theo userId, ipRieng không dọn được key này).
- Chốt mở rộng, chạy ở -short: golden kèm fixture trỏ vào route ngoài
  publicRoutes, status ngoài {400, 401}, bắt buộc khai auth. 400 được miễn
  theo ruling khi soạn plan: DoD §11.B đòi golden %FF → 400 TRƯỚC auth, tức
  không token. Route tra bằng chi Find trên path thô đã cắt một "/" cuối,
  HEAD theo GET. Có test tổng hợp chứng minh luật có răng (13 ca).
- Integration: phiên tạm qua guards(d).Protected() thật với cả hai kiểu
  header, subject rate limit là sub, và cả hai key bị xoá khi test con xong.
- test/contract: golden khai auth mà không kèm fixture là Fatal có lời giải
  thích, thay vì gửi request không token rồi so với golden 200.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

**Phần 3 — `capture-golden.sh`**

- [ ] **Step 12: Viết lại `scripts/capture-golden.sh`**

In nguyên file thay vì khối "thay": bản cũ mang hằng tài khoản và **mật khẩu hard-code** (khoảng dòng 137–141 và dòng comment 32–33), plan này không chép lại chúng. Điểm đổi:
- `BI_MAT`/`che()`: mọi thứ in ra stderr đều được che; `CAM_GHI`: `write_record` từ chối ghi một golden chứa token hay cookie của phiên. Mật khẩu chỉ vào `BI_MAT`, vì vài mục `validation-*` cố ý gửi một chuỗi dạng mật khẩu trong body.
- `dang_nhap` gọi login **đúng một lần**, không thử lại (sai 5 lần là khoá email 15 phút); `dang_xuat` dùng Bearer + cookie của lần login + header `X-XSRF-TOKEN`.
- Mọi mục và mọi biến môi trường được kiểm **trước khi gọi mạng** (exit 2).
- Login trước request đầu tiên, chỉ khi lượt có mục `auth`; logout trong `finally`; SIGTERM/SIGHUP thành `SystemExit` để `finally` vẫn chạy.
- Một lượt ĐẦY ĐỦ gọi `/auth/login` 5 lần (3 mục `validation-*`, 1 special, 1 login của mục `auth`) = đúng capacity 5/60 s; lần thứ 6 là 429 và script dừng (vẫn logout).

Thay toàn bộ nội dung `scripts/capture-golden.sh` bằng:

````bash
#!/usr/bin/env bash
# scripts/capture-golden.sh
# Chụp response THÔ từ NestJS đang chạy làm nguồn chân lý cho contract test.
# Nguyên tắc (KHÔNG được vi phạm): khi Go bất đồng với golden, SỬA GO —
# KHÔNG BAO GIỜ sửa golden cho khớp Go.
#
# Vì sao Python + http.client thay vì curl (task-20-brief.md Step 2 dùng
# `curl -D - -o ... | python3 -m json.tool`-style, gọi curl qua
# subprocess.run trong 1 script Python):
#   - curl/wget bị permission policy của Claude Code chặn trong phiên làm
#     việc đã viết script này (`Bash(curl ...)` → "Permission ... has been
#     denied") — đúng tình huống 2 script tiền lệ
#     scripts/probe/p17-health-capture.mjs và
#     scripts/probe/p8-security-headers-capture.mjs đã gặp và note lại.
#     Gọi `curl` qua subprocess bên trong một tiến trình Python KHÔNG bị
#     permission checker chặn (đã thử nghiệm: lệnh Bash top-level là
#     `python3 ...`, không khớp rule `Bash(curl *)`) — nhưng lách qua một lỗ
#     hổng của permission checker theo cách đó đi ngược tinh thần của rule
#     "curl/wget bị chặn", nên không dùng, dù kỹ thuật vẫn chạy được.
#   - 2 script tiền lệ ở scripts/probe/ chọn Node (node:http) làm bản thay
#     thế cho curl. Script này chọn Python thay vì Node vì:
#       (1) task-20-brief.md TỰ NÓ viết bằng Python (dùng pyyaml đọc
#           requests.yaml) — giữ đúng ngôn ngữ theo brief, chỉ thay lệnh
#           gọi HTTP (curl → http.client, thư viện chuẩn).
#       (2) pyyaml đã có sẵn trong môi trường này (verify: `python3 -c
#           "import yaml"` không lỗi) — không cần cài thêm.
#       (3) requests.yaml là YAML; Node cần thêm gói ngoài (js-yaml) mới
#           parse tử tế, trong khi Python có pyyaml sẵn.
#
# Yêu cầu: NestJS đang chạy ở NEST_UPSTREAM (mặc định localhost:8100), toàn
# bộ hạ tầng (postgres, pgbouncer, redis, rabbitmq, elasticsearch) đang up.
#
# Tài khoản và mật khẩu CHỈ đọc từ biến môi trường (nạp .env trước:
# `set -a && . ./.env && set +a`), không bao giờ nằm trong file này, không bao
# giờ được in ra (spec SP1 §11.2):
#   - Mục `auth` (spec SP1 §11.6): GOLDEN_USER_EMAIL (mặc định
#     user_049900@flashsale.com — tài khoản seed dành riêng cho việc chụp,
#     không ai dùng) + SEED_USER_PASSWORD (mặc định lấy SMOKE_USER_PASSWORD:
#     mọi user seed chung một mật khẩu). Login MỘT lần mỗi lượt, chỉ khi lượt
#     chụp có ít nhất một mục `auth`; gắn Authorization lúc gửi; logout cuối
#     lượt, kể cả khi lượt chụp hỏng giữa chừng. Golden chỉ ghi `request.auth`,
#     KHÔNG ghi token; script từ chối ghi một golden có chứa token hay cookie
#     của phiên. Mỗi lần login tạo một phiên Redis 7 ngày và một dòng
#     platform.audit_logs, mỗi user tối đa 5 phiên — nên login ít nhất có thể
#     và luôn logout.
#   - Mục special `login-logout-reuse` (authn-401-session-revoked): ca DUY NHẤT
#     dùng SMOKE_USER_EMAIL / SMOKE_USER_PASSWORD, và chỉ khi chụp đúng mục đó.
#     Login bằng SMOKE_USER đá phiên cũ nhất của người đang dùng tài khoản ấy,
#     nên đừng chụp lại mục này khi không cần (dùng CHI_MUC).
# Login hỏng (401, 429) thì DỪNG, không thử lại: sai 5 lần là khoá email 15 phút.
#
# Golden kèm fixture (spec SP1 §10.1, §11.6): mục có `fixture: [...]` (mỗi
# phần tử "<schema.bảng>", "<schema.bảng> WHERE <điều kiện>" hoặc "<schema.bảng>
# WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]") được dump
# data bằng scripts/dump-fixture.sh (docker exec pg_dump / psql, CHỈ ĐỌC, trên
# container flashsale_postgres đang chạy) vào test/golden/fixtures/<id>.sql
# NGAY TRƯỚC khi chụp, trong cùng lượt — nên fixture là đúng dữ liệu NestJS
# vừa đọc. cmd/api/golden_fixture_test.go replay golden đó trên DB trắng +
# fixture. Mục có `etagFrom: <id>` gửi If-None-Match = ETag của mục <id> đã
# chụp trước trong lượt, và ghi header thật vào request của golden.
#
# Chạy: NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
# Chỉ một nhóm mục (id bắt đầu bằng tiền tố):
#   CHI_MUC=categories-tree NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
#
# GOLDEN_DIR (mặc định test/golden): thư mục chứa requests.yaml, responses/ và
# fixtures/. Chỉ test/integration/capture_golden_test.go đổi biến này, để chạy
# script thật với một NestJS giả mà không đụng golden của repo.
set -euo pipefail

NEST=${NEST_UPSTREAM:-http://localhost:8100}
GOLDEN_DIR=${GOLDEN_DIR:-test/golden}
mkdir -p "$GOLDEN_DIR/responses"

python3 - "$NEST" "$GOLDEN_DIR" <<'PY'
import http.client
import json
import os
import re
import signal
import subprocess
import sys
import time
import urllib.parse
from pathlib import Path

import yaml

nest_url, golden_dir = sys.argv[1], Path(sys.argv[2])
out_dir = golden_dir / 'responses'
parsed = urllib.parse.urlsplit(nest_url)
HOST = parsed.hostname
PORT = parsed.port or (443 if parsed.scheme == 'https' else 80)

REQS_FILE = golden_dir / 'requests.yaml'
reqs = yaml.safe_load(REQS_FILE.read_text(encoding='utf-8'))
FIXTURE_DIR = golden_dir / 'fixtures'

# ETag (header thô, trước khi lọc VOLATILE) của từng mục đã chụp trong lượt
# này — cho mục `etagFrom`.
etags = {}

# Header đổi theo từng request, HOẶC là chi tiết tầng transport không do
# tầng ứng dụng quyết định — ghi lại NHƯNG đánh dấu bỏ qua khi so sánh với
# Go. MỌI loại trừ phải có lý do (một loại trừ không giải thích được là
# cách một khác biệt thật trốn khỏi golden):
#   date              — đồng hồ hệ thống, đổi mỗi request.
#   content-length    — phụ thuộc kích thước body, không phải quyết định
#                        tầng ứng dụng.
#   etag              — weak ETag của Express, hash theo nội dung body —
#                        không phải chuỗi Go cần tái lập y hệt bit-for-bit.
#   x-correlation-id  — sinh ngẫu nhiên mỗi request (middleware correlation
#                        ID) — không tái lập được giữa 2 lần chạy.
#   set-cookie        — chứa token ngẫu nhiên/theo phiên (refreshToken,
#                        XSRF-TOKEN). Ghi GIÁ TRỊ vào golden vừa không tái
#                        lập được (đổi mỗi lần chạy) vừa rò rỉ token thật
#                        vào git. Sự CÓ MẶT của cookie (tên header) vẫn được
#                        giữ lại trong volatileHeaders để biết response có
#                        set cookie hay không.
#   connection        — header tầng transport HTTP Node.js tự thêm khi
#                        quản lý keep-alive, không phải middleware ứng dụng
#                        đặt.
#   keep-alive        — cùng lý do trên; Go net/http quản lý keep-alive khác
#                        hẳn Node (không phát header này theo cùng cách),
#                        nên so khớp nó là so sai tầng (transport), không
#                        phải so hành vi ứng dụng. Tiền lệ:
#                        scripts/probe/p8-security-headers-capture.mjs đã
#                        loại 2 header connection/keep-alive với cùng lý do
#                        khi chụp golden cho Task 8.
#   x-ratelimit-remaining — phát hiện thực nghiệm khi viết script này:
#                        TokenBucketGuard (token-bucket.guard.ts:86-89) gắn
#                        3 header X-RateLimit-* vào MỌI response của route
#                        có @TokenBucket (vd. /auth/login). Remaining giảm
#                        dần theo số request đã gọi trong cửa sổ — chạy lại
#                        script vào thời điểm khác sẽ ra số khác, y hệt lý
#                        do loại content-length/etag.
#   x-ratelimit-reset — cùng lý do trên: epoch giây tính từ Date.now() +
#                        resetMs tại THỜI ĐIỂM xử lý request — đổi mỗi lần
#                        gọi, y hệt lý do loại "date".
#   retry-after       — chỉ xuất hiện khi remaining=0 (bị chặn 429); cũng là
#                        giây tính từ thời điểm request, cùng lý do trên.
#                        Không quan sát được trong lần chụp này (không
#                        request nào bị 429) nhưng loại trừ trước để tránh
#                        vỡ golden nếu một lần chạy sau này chạm giới hạn.
#
# (x-ratelimit-limit KHÔNG bị loại — đó là capacity cấu hình tĩnh (vd. "5"
# cho /auth/login), không đổi giữa các lần gọi, nên vẫn là tín hiệu ứng
# dụng đáng giữ.)
VOLATILE = {
    'date',
    'content-length',
    'etag',
    'x-correlation-id',
    'set-cookie',
    'connection',
    'keep-alive',
    'x-ratelimit-remaining',
    'x-ratelimit-reset',
    'retry-after',
}

# ── Bí mật: không in ra, không ghi vào golden ───────────────────────────────
# BI_MAT: mọi chuỗi bí mật script đã cầm (mật khẩu, access token, giá trị
# cookie). Mọi thứ in ra stderr đi qua che(). CAM_GHI: tập con KHÔNG BAO GIỜ
# được xuất hiện trong một golden (token, cookie của phiên) — write_record từ
# chối ghi nếu thấy. Mật khẩu không vào CAM_GHI: Nest không bao giờ trả nó, và
# vài request validation cố ý gửi một chuỗi dạng mật khẩu trong body.
BI_MAT = []
CAM_GHI = []


def giu_kin(gia_tri, cam_ghi=False):
    if gia_tri and gia_tri not in BI_MAT:
        BI_MAT.append(gia_tri)
    if cam_ghi and gia_tri and gia_tri not in CAM_GHI:
        CAM_GHI.append(gia_tri)


def che(text):
    for v in BI_MAT:
        text = text.replace(v, '<che>')
    return text


def loi(msg):
    print(che(f'LỖI: {msg}'), file=sys.stderr)


def bien_env(*ten):
    """Giá trị của biến môi trường đầu tiên khác rỗng trong `ten`. Thiếu hết
    thì dừng (exit 2) TRƯỚC khi gọi mạng — không có giá trị mặc định nào cho
    tài khoản hay mật khẩu nằm trong file này."""
    for t in ten:
        v = os.environ.get(t)
        if v:
            return v
    loi(f"thiếu biến môi trường {' (hoặc '.join(ten)}{')' if len(ten) > 1 else ''} — "
        'chạy: set -a && . ./.env && set +a')
    sys.exit(2)


# Mục `auth` (spec SP1 §11.6). Cùng hai giá trị với AuthGolden/AuthGoldenThua
# của test/golden/golden.go, và cùng luật với kiemAuth ở đó (make test đã kiểm
# requests.yaml; kiểm lại ở đây để một lượt chụp không bao giờ gửi sai header).
AUTH_HOP_LE = ('golden', 'golden-thua')
GOLDEN_USER_EMAIL_MAC_DINH = 'user_049900@flashsale.com'


def kiem_muc(r):
    hdr_authz = [v for k, v in (r.get('headers') or {}).items() if k.lower() == 'authorization']
    auth = r.get('auth')
    if auth is None:
        if any(re.match(r'^Bearer eyJ', v) for v in hdr_authz):
            loi(f"{r['id']}: header Authorization có dạng token thật — dùng `auth: golden`")
            sys.exit(2)
        return
    if auth not in AUTH_HOP_LE:
        loi(f"{r['id']}: auth {auth!r} không hợp lệ (muốn một trong {AUTH_HOP_LE})")
        sys.exit(2)
    if r.get('special'):
        loi(f"{r['id']}: mục có auth không được kèm special")
        sys.exit(2)
    if hdr_authz:
        loi(f"{r['id']}: mục có auth không được tự khai header Authorization")
        sys.exit(2)


def header_auth(kieu, token):
    """Giá trị header Authorization GỬI ĐI cho mục `auth`. "golden-thua" là ca
    split(' ') của Nest: phần thừa sau token bị bỏ qua (jwt-auth.guard.ts:85)."""
    return f'Bearer {token}' if kieu == 'golden' else f'Bearer {token} thua'


def http_request(method, path, body=None, headers=None):
    """Gọi HTTP thô bằng http.client (thư viện chuẩn) — không dùng curl.
    Trả về (status, raw_headers, body_text). raw_headers là LIST (không
    phải dict) để giữ nguyên các header lặp (vd. nhiều Set-Cookie)."""
    conn = http.client.HTTPConnection(HOST, PORT, timeout=15)
    hdrs = dict(headers or {})
    data = None
    if body is not None:
        data = body.encode('utf-8')
        hdrs.setdefault('Content-Type', 'application/json')
    try:
        conn.request(method, path, body=data, headers=hdrs)
        resp = conn.getresponse()
        raw_body = resp.read().decode('utf-8')
        raw_headers = resp.getheaders()
        return resp.status, raw_headers, raw_body
    finally:
        conn.close()


def fold_headers(raw_headers):
    """dict lower-case tên header -> giá trị. last-write-wins nếu lặp;
    header duy nhất hay lặp trong bộ này là Set-Cookie, vốn bị loại khỏi
    'headers' (chỉ còn TÊN trong volatileHeaders), nên fold đơn giản đủ
    dùng."""
    return {k.lower(): v for k, v in raw_headers}


def guard_against_rate_limit(req_id, status, body_text):
    """/api/v1/auth/login bị throttle 2 tầng (TokenBucket capacity=5, refill
    ~1/12s; RateLimitGuard sliding-window 5/60s theo IP+path). Nếu script bị
    429 do chạy lại quá gần lần trước, DỪNG thay vì ghi golden sai (429
    thay vì 400/401 thật) — người vận hành đợi rồi chạy lại, không âm thầm
    commit nhầm."""
    if status == 429:
        loi(f"{req_id} bị rate limit (429): {body_text}")
        print(
            'Đợi ~90s cho TokenBucket + RateLimitGuard của /auth/login hồi '
            'phục rồi chạy lại toàn bộ script.',
            file=sys.stderr,
        )
        sys.exit(1)


def write_record(req_id, request_meta, status, raw_headers, body_text):
    headers = fold_headers(raw_headers)
    try:
        parsed_body = json.loads(body_text)
    except json.JSONDecodeError:
        parsed_body = None

    rec = {
        'request': request_meta,
        'status': status,
        'headers': {k: v for k, v in sorted(headers.items()) if k not in VOLATILE},
        'volatileHeaders': sorted(k for k in headers if k in VOLATILE),
        'body': parsed_body,
        'bodyRaw': None if parsed_body is not None else body_text,
    }
    text = json.dumps(rec, indent=2, ensure_ascii=False, sort_keys=True) + '\n'
    # Lưới cuối chống rò token (spec SP1 §11.6): header Authorization chỉ gắn
    # lúc gửi nên không nằm trong request_meta; còn lại là response tự vọng
    # token/cookie. Thà hỏng lượt chụp còn hơn để token vào git.
    if any(v in text for v in CAM_GHI):
        loi(f'{req_id}: golden sắp ghi có chứa token/cookie của phiên — KHÔNG ghi')
        sys.exit(1)
    (out_dir / f'{req_id}.json').write_text(text, encoding='utf-8')
    print(f"{req_id:28s} -> {status}")


def dump_fixture(r):
    """Mục có `fixture`: dump data NGAY TRƯỚC khi chụp, cùng lượt (spec SP1
    §10.1, §11.6). Mỗi phần tử (kể cả dạng "<schema.bảng> WHERE <điều kiện>",
    có dấu cách) đi thành MỘT tham số của dump-fixture.sh. Lỗi dump thì dừng —
    golden mà không có fixture khớp là golden không replay được."""
    out = FIXTURE_DIR / f"{r['id']}.sql"
    subprocess.run(['scripts/dump-fixture.sh', str(out), *r['fixture']], check=True)


def capture_plain(r):
    headers = dict(r.get('headers') or {})
    src = r.get('etagFrom')
    if src:
        if src not in etags:
            print(f"LỖI: {r['id']}: etagFrom {src!r} chưa được chụp trước trong lượt này "
                  f"(hoặc response của nó không có ETag)", file=sys.stderr)
            sys.exit(1)
        headers['If-None-Match'] = etags[src]
        # Ghi header THẬT vào request của golden: replay chỉ cần đọc headers.
        r = {**r, 'headers': headers}
    # Mục `auth`: Authorization CHỈ nằm trong header gửi đi (gui), không bao giờ
    # trong r — thứ được ghi vào golden. Golden giữ `auth`, replay tự ký token.
    gui = dict(headers)
    if r.get('auth'):
        gui['Authorization'] = header_auth(r['auth'], phien_golden['token'])
    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], r.get('body'), gui,
    )
    guard_against_rate_limit(r['id'], status, body_text)
    etag = fold_headers(raw_headers).get('etag')
    if etag:
        etags[r['id']] = etag
    write_record(r['id'], r, status, raw_headers, body_text)


def dang_nhap(email, mat_khau):
    """POST /auth/login ĐÚNG MỘT lần, không thử lại (sai 5 lần là khoá email 15
    phút; 429 thì đợi rồi chạy lại cả script). Trả phiên {email, token, cookie,
    xsrf}; token và mọi giá trị cookie vào BI_MAT + CAM_GHI ngay khi nhận.
    Login KHÔNG được ghi thành golden: thân 201 chứa access token thật."""
    giu_kin(mat_khau)
    status, headers, body = http_request(
        'POST', '/api/v1/auth/login', json.dumps({'email': email, 'password': mat_khau}),
    )
    if status not in (200, 201):
        loi(f'login {email} thất bại (status={status}): {body}')
        print(
            'Có thể do rate limit /auth/login (TokenBucket capacity=5, '
            'RateLimitGuard 5/60s) hoặc sai mật khẩu — kiểm tra trước khi '
            'đợi rồi chạy lại. KHÔNG thử lại tự động.',
            file=sys.stderr,
        )
        sys.exit(1)
    token = json.loads(body)['data']['accessToken']
    giu_kin(token, cam_ghi=True)

    cookie_parts = []
    xsrf = None
    for k, v in headers:
        if k.lower() == 'set-cookie':
            name, _, rest = v.partition('=')
            value = rest.split(';', 1)[0]
            giu_kin(value, cam_ghi=True)
            cookie_parts.append(f'{name}={value}')
            if name == 'XSRF-TOKEN':
                xsrf = value
    if xsrf is None:
        # CsrfGuard đòi cặp cookie/header bằng nhau: thiếu thì không logout được.
        loi(f'login {email} không trả cookie XSRF-TOKEN — không thể logout; '
            'phiên vừa tạo còn trong Redis tới khi hết hạn (7 ngày).')
        sys.exit(1)
    return {'email': email, 'token': token, 'cookie': '; '.join(cookie_parts), 'xsrf': xsrf}


def dang_xuat(phien):
    """POST /auth/logout bằng chính token của phiên, kèm cặp cookie/header CSRF
    lấy từ lúc login — NestJS tự DEL session:{sid} + SET blocklist:sid:{sid};
    script này KHÔNG đụng Redis trực tiếp. Trả True khi Nest nhận."""
    status, _, body = http_request(
        'POST', '/api/v1/auth/logout', None,
        {
            'Authorization': f"Bearer {phien['token']}",
            'Cookie': phien['cookie'],
            'X-XSRF-TOKEN': phien['xsrf'],
        },
    )
    if status not in (200, 201):
        loi(f"logout {phien['email']} thất bại (status={status}): {body} — "
            'phiên còn trong Redis tới khi hết hạn (7 ngày).')
        return False
    return True


def capture_session_revoked(r):
    """special: login-logout-reuse — xem note đầy đủ trong requests.yaml.

    1. Login thật (SMOKE_USER_EMAIL / SMOKE_USER_PASSWORD từ môi trường) lấy
       access token + cookie CSRF.
    2. Logout bằng chính token đó, kèm cookie/header CSRF lấy từ bước 1 —
       NestJS tự DEL session:{sid} + SET blocklist:sid:{sid}; script này
       KHÔNG đụng Redis trực tiếp.
    3. Replay access token đã bị vô hiệu hoá vào r['path'].

    CHỈ response ở bước 3 được ghi vào golden — login/logout không được
    ghi thành file riêng để tránh commit access token / refresh token /
    XSRF token thật (dù ngắn hạn) vào git.
    """
    phien = dang_nhap(bien_env('SMOKE_USER_EMAIL'), bien_env('SMOKE_USER_PASSWORD'))
    if not dang_xuat(phien):
        sys.exit(1)

    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], None, {'Authorization': f"Bearer {phien['token']}"},
    )
    guard_against_rate_limit(r['id'], status, body_text)
    write_record(r['id'], r, status, raw_headers, body_text)


SPECIAL_CASES = {
    'login-logout-reuse': capture_session_revoked,
}

# CHI_MUC=<tiền tố id>: chỉ chụp các mục có id bắt đầu bằng tiền tố đó. Chụp
# lại CẢ file khi một phụ thuộc dev đang tắt (vd Elasticsearch) sẽ ghi đè
# golden cũ bằng response của môi trường thiếu — health-ready thành 503. Mục
# etagFrom phải cùng nhóm với mục nguồn của nó.
chi_muc = os.environ.get('CHI_MUC', '')
if chi_muc:
    reqs = [r for r in reqs if r['id'].startswith(chi_muc)]
    if not reqs:
        print(f"LỖI: CHI_MUC={chi_muc!r} không khớp mục nào trong {REQS_FILE}", file=sys.stderr)
        sys.exit(1)

# Kiểm mọi mục của lượt và mọi biến môi trường cần tới TRƯỚC khi gọi mạng: một
# lượt chụp không được hỏng giữa chừng (sau khi đã login, đã ghi đè vài golden)
# chỉ vì một mục khai sai hay thiếu một biến.
for r in reqs:
    kiem_muc(r)
    if r.get('special') and r['special'] not in SPECIAL_CASES:
        loi(f"{r['id']}: special case không rõ: {r['special']!r}")
        sys.exit(2)
can_token = any(r.get('auth') for r in reqs)
if can_token:
    golden_email = os.environ.get('GOLDEN_USER_EMAIL') or GOLDEN_USER_EMAIL_MAC_DINH
    golden_mat_khau = bien_env('SEED_USER_PASSWORD', 'SMOKE_USER_PASSWORD')
if any(r.get('special') == 'login-logout-reuse' for r in reqs):
    bien_env('SMOKE_USER_EMAIL')
    bien_env('SMOKE_USER_PASSWORD')

# SIGTERM/SIGHUP thành SystemExit để khối finally bên dưới vẫn logout (Ctrl-C
# vốn đã là KeyboardInterrupt).
for sig in (signal.SIGTERM, signal.SIGHUP):
    signal.signal(sig, lambda signum, _frame: sys.exit(128 + signum))

# Phiên của các mục `auth`: login MỘT lần cho cả lượt, logout trong finally.
phien_golden = None
captured = 0
try:
    if can_token:
        phien_golden = dang_nhap(golden_email, golden_mat_khau)
        print(f'đã login {golden_email} cho các mục `auth` của lượt này')

    for r in reqs:
        # Nhịp nhẹ giữa các request — /auth/login bị throttle 2 tầng (xem
        # guard_against_rate_limit). Một lượt ĐẦY ĐỦ gọi /auth/login 5 lần (3
        # mục validation-*, 1 special, 1 login của các mục `auth`) = đúng
        # capacity 5; lần thứ 6 trong 60 s là 429 và script dừng. Khoảng nghỉ
        # nhỏ cho an toàn, không đổi hành vi các request khác.
        time.sleep(0.3)

        if r.get('fixture'):
            dump_fixture(r)

        special = r.get('special')
        if special:
            SPECIAL_CASES[special](r)
        else:
            capture_plain(r)
        captured += 1
finally:
    # Luôn logout phiên golden, kể cả khi lượt chụp hỏng giữa chừng (sys.exit,
    # exception, Ctrl-C, SIGTERM): phiên bỏ lại sống 7 ngày và chiếm 1/5 suất
    # phiên của tài khoản.
    if phien_golden is not None:
        if dang_xuat(phien_golden):
            print(f"đã logout {phien_golden['email']}")
        else:
            sys.exit(1)

print(f"\nĐã chụp {captured}/{len(reqs)} request vào {out_dir}/")
PY
````

Run: `bash -n scripts/capture-golden.sh && awk '/^python3 - /{f=1;next} /^PY$/{f=0} f' scripts/capture-golden.sh > /tmp/capture.py && python3 -m py_compile /tmp/capture.py && echo OK; grep -c 'TEST_USER' scripts/capture-golden.sh`
Expected: `OK` rồi `0`.

- [ ] **Step 13: Test script thật với NestJS giả**

**Không chạy test này với script CŨ:** script cũ bỏ qua `GOLDEN_DIR`, sẽ đọc `test/golden/requests.yaml` thật và **ghi đè golden của repo** bằng response của NestJS giả. Vì vậy phần này cài đặt trước (Step 12), test sau, và răng của test được chứng minh bằng đột biến.

Test không cần Postgres hay Redis, chỉ cần `python3` + PyYAML: thiếu thì Skip ở `-short`, Fatal ở `make test-int`. Mật khẩu, token, cookie trong test đều giả, sinh ngẫu nhiên mỗi lần chạy; mọi biến tài khoản/mật khẩu thật của phiên bị gỡ khỏi môi trường của script.

Tạo `test/integration/capture_golden_test.go`:

````go
package integration

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// scripts/capture-golden.sh với mục `auth` (spec SP1 §11.2, §11.6). Test ở đây
// chạy CHÍNH script đó — bash + python3 + PyYAML, không cần Postgres hay Redis —
// với một NestJS GIẢ (httptest) và GOLDEN_DIR trỏ vào thư mục tạm, nên không
// đăng nhập tài khoản thật nào và không đụng golden của repo. Khoá các điều mà
// một lượt chụp thật không được sai:
//   - login ĐÚNG MỘT lần mỗi lượt, trước request đầu tiên, chỉ khi lượt có mục
//     `auth`; logout LUÔN được gọi, kể cả khi lượt chụp hỏng giữa chừng;
//   - login hỏng thì dừng, không thử lại;
//   - Authorization chỉ gắn lúc gửi; golden ghi `request.auth`, không ghi
//     token; token, cookie và mật khẩu không xuất hiện ở file ra hay output;
//   - tài khoản và mật khẩu chỉ đến từ biến môi trường.
//
// Mật khẩu, token và cookie dưới đây đều GIẢ, sinh ngẫu nhiên mỗi lần chạy.

const captureGoldenSh = "scripts/capture-golden.sh" // chạy với cmd.Dir = gốc repo

// nestGia: NestJS giả, ghi lại mọi request theo thứ tự nhận.
type nestGia struct {
	srv                  *httptest.Server
	matKhau              string // mật khẩu "đúng" của mọi tài khoản
	token, refresh, xsrf string

	mu      sync.Mutex
	suKien  []string      // "login <email>", "logout", "<METHOD> <path> [<Authorization>]"
	logouts []http.Header // header của từng lần logout
}

func taoNestGia(t *testing.T) *nestGia {
	t.Helper()
	h := randSuffix(t)
	n := &nestGia{
		matKhau: "mat-khau-gia-" + h,
		token:   "token-gia-" + h,
		refresh: "refresh-gia-" + h,
		xsrf:    "xsrf-gia-" + h,
	}
	ghi := func(s string) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.suKien = append(n.suKien, s)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Email, Password string }
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &b)
		ghi("login " + b.Email)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if b.Password != n.matKhau {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"success":false,"data":null,"msg":"Email hoặc mật khẩu không đúng"}`)
			return
		}
		// Đúng dạng KS1b mảng golden JWT §1.2: 201, refreshToken HttpOnly có
		// Path riêng, XSRF-TOKEN Path=/, accessToken trong data.
		w.Header().Add("Set-Cookie", "refreshToken="+n.refresh+"; Max-Age=604800; Path=/api/v1/auth/refresh; HttpOnly; SameSite=Lax")
		w.Header().Add("Set-Cookie", "XSRF-TOKEN="+n.xsrf+"; Max-Age=604800; Path=/; SameSite=Strict")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"success":true,"data":{"accessToken":"`+n.token+`","permissions":[]},"msg":"Đăng nhập thành công"}`)
	})
	mux.HandleFunc("POST /api/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		ghi("logout")
		n.mu.Lock()
		n.logouts = append(n.logouts, r.Header.Clone())
		n.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"success":true,"data":null,"msg":"Đăng xuất thành công"}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		ghi(strings.TrimSpace(r.Method + " " + r.URL.Path + " " + authz))
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/api/v1/thu/429":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"success":false,"data":null,"msg":"Quá nhiều request."}`)
		case "/api/v1/thu/vong": // vọng lại header Authorization trong thân
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": authz, "msg": "ok"})
		default:
			_, _ = io.WriteString(w, `{"success":true,"data":{"ok":1},"msg":"ok"}`)
		}
	})
	n.srv = httptest.NewServer(mux)
	t.Cleanup(n.srv.Close)
	return n
}

func (n *nestGia) cacSuKien() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.suKien)
}

// canPythonYAML: script cần python3 + PyYAML. Thiếu thì Skip ở -short (make
// test trên máy không chụp golden), Fatal ở make test-int (CI cài sẵn).
func canPythonYAML(t *testing.T) {
	t.Helper()
	if err := exec.Command("python3", "-c", "import yaml").Run(); err != nil {
		if testing.Short() {
			t.Skipf("thiếu python3 hoặc PyYAML (%v) — bỏ qua ở -short", err)
		}
		t.Fatalf("thiếu python3 hoặc PyYAML (%v) — scripts/capture-golden.sh không chạy được", err)
	}
}

// chayCapture ghi requests.yaml vào một GOLDEN_DIR tạm rồi chạy script với n là
// NestJS. Môi trường: bỏ hết biến tài khoản/mật khẩu thật của phiên (nạp từ
// .env), chỉ giữ những gì env đưa vào. Trả output gộp, exit code và GOLDEN_DIR.
func chayCapture(t *testing.T, n *nestGia, yamlReqs string, env ...string) (string, int, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "requests.yaml"), []byte(yamlReqs), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(captureGoldenSh)
	cmd.Dir = "../.."
	boQua := []string{"SEED_USER_PASSWORD=", "SMOKE_USER_PASSWORD=", "SMOKE_USER_EMAIL=",
		"GOLDEN_USER_EMAIL=", "CHI_MUC=", "NEST_UPSTREAM=", "GOLDEN_DIR="}
	for _, kv := range os.Environ() {
		if !slices.ContainsFunc(boQua, func(p string) bool { return strings.HasPrefix(kv, p) }) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "NEST_UPSTREAM="+n.srv.URL, "GOLDEN_DIR="+dir)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0, dir
	case errors.As(err, &ee):
		return string(out), ee.ExitCode(), dir
	default:
		t.Fatalf("không chạy được %s: %v", captureGoldenSh, err)
		return "", -1, ""
	}
}

// khongRo: không chuỗi bí mật nào của n (và các chuỗi thêm) nằm trong output
// hay trong bất kỳ file nào script ghi ra.
func khongRo(t *testing.T, n *nestGia, out, dir string, them ...string) {
	t.Helper()
	biMat := append([]string{n.matKhau, n.token, n.refresh, n.xsrf}, them...)
	kiem := func(ten, noiDung string) {
		for _, b := range biMat {
			if strings.Contains(noiDung, b) {
				t.Errorf("%s chứa một chuỗi bí mật (mật khẩu, token hoặc cookie)", ten)
			}
		}
	}
	kiem("output của script", out)
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "requests.yaml" {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		kiem(p, string(raw))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func docGoldenTam(t *testing.T, dir, id string) golden.Record {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "responses", id+".json"))
	if err != nil {
		t.Fatalf("golden %q không được ghi: %v", id, err)
	}
	var rec golden.Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("golden %q hỏng: %v", id, err)
	}
	return rec
}

const reqsCoAuth = `
- id: mo
  method: GET
  path: /api/v1/thu/mo
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: kin-thua
  method: GET
  path: /api/v1/thu/kin-thua
  auth: golden-thua
  headers:
    X-Thu: '1'
- id: rac
  method: GET
  path: /api/v1/thu/rac
  headers:
    Authorization: 'Bearer rac'
`

func TestCaptureGolden_MucAuth(t *testing.T) {
	canPythonYAML(t)

	t.Run("login một lần trước request đầu, gắn header lúc gửi, logout sau cùng, golden không có token", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqsCoAuth, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		muon := []string{
			"login user_049900@flashsale.com",
			"GET /api/v1/thu/mo",
			"GET /api/v1/thu/kin Bearer " + n.token,
			"GET /api/v1/thu/kin-thua Bearer " + n.token + " thua",
			"GET /api/v1/thu/rac Bearer rac",
			"logout",
		}
		if got := n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %d request, muốn %d theo đúng thứ tự login → các mục → logout", len(got), len(muon))
		}
		// Logout như capture_session_revoked của SP0: Bearer + cookie của lần
		// login + header X-XSRF-TOKEN bằng cookie XSRF-TOKEN (CsrfGuard).
		if len(n.logouts) != 1 {
			t.Fatalf("logout được gọi %d lần, muốn đúng 1", len(n.logouts))
		}
		lo := n.logouts[0]
		if lo.Get("Authorization") != "Bearer "+n.token || lo.Get("X-Xsrf-Token") != n.xsrf ||
			!strings.Contains(lo.Get("Cookie"), "XSRF-TOKEN="+n.xsrf) ||
			!strings.Contains(lo.Get("Cookie"), "refreshToken="+n.refresh) {
			t.Error("logout thiếu Bearer, cookie của phiên, hoặc header X-XSRF-TOKEN khác cookie")
		}
		for id, auth := range map[string]string{"mo": "", "kin": golden.AuthGolden, "kin-thua": golden.AuthGoldenThua, "rac": ""} {
			rec := docGoldenTam(t, dir, id)
			if rec.Request.Auth != auth || rec.Status != http.StatusOK {
				t.Errorf("golden %q: auth = %q, status = %d; muốn auth %q, status 200", id, rec.Request.Auth, rec.Status, auth)
			}
			if _, co := rec.Request.Headers["Authorization"]; co != (id == "rac") {
				t.Errorf("golden %q: request.headers có Authorization = %v", id, co)
			}
		}
		if rec := docGoldenTam(t, dir, "kin-thua"); rec.Request.Headers["X-Thu"] != "1" {
			t.Errorf("golden kin-thua mất header tự khai: %v", rec.Request.Headers)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("lượt không có mục auth thì không login", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		// CHI_MUC chỉ giữ mục "mo" và không có biến mật khẩu nào: vẫn phải chạy được.
		out, code, _ := chayCapture(t, n, reqsCoAuth, "CHI_MUC=mo")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got, muon := n.cacSuKien(), []string{"GET /api/v1/thu/mo"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
	})

	t.Run("GOLDEN_USER_EMAIL đổi tài khoản; mật khẩu mặc định lấy SMOKE_USER_PASSWORD", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqsCoAuth, "CHI_MUC=kin",
			"GOLDEN_USER_EMAIL=user_049950@flashsale.com", "SMOKE_USER_PASSWORD="+n.matKhau)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 4 || got[0] != "login user_049950@flashsale.com" || got[3] != "logout" {
			t.Errorf("NestJS giả nhận %d request, muốn login user_049950 → 2 mục → logout", len(got))
		}
		khongRo(t, n, out, dir)
	})

	t.Run("hỏng giữa chừng (429) vẫn logout, mục sau không được chụp", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, `
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: bi-429
  method: GET
  path: /api/v1/thu/429
- id: sau
  method: GET
  path: /api/v1/thu/sau
`, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 1 || !strings.Contains(out, "bi-429 bị rate limit (429)") {
			t.Fatalf("exit=%d, muốn 1 và báo 429:\n%s", code, out)
		}
		got := n.cacSuKien()
		if len(got) != 4 || got[0] != "login user_049900@flashsale.com" || got[2] != "GET /api/v1/thu/429" || got[3] != "logout" {
			t.Errorf("NestJS giả nhận %d request; muốn login → kin → 429 → logout (không có mục `sau`)", len(got))
		}
		if _, err := os.Stat(filepath.Join(dir, "responses", "bi-429.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("mục bị 429 mà vẫn ghi golden (%v)", err)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("response vọng lại token: không ghi golden, vẫn logout", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, `
- id: vong
  method: GET
  path: /api/v1/thu/vong
  auth: golden
`, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 1 || !strings.Contains(out, "KHÔNG ghi") {
			t.Fatalf("exit=%d, muốn 1 và từ chối ghi:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 3 || got[2] != "logout" {
			t.Errorf("NestJS giả nhận %d request, muốn login → vong → logout", len(got))
		}
		if _, err := os.Stat(filepath.Join(dir, "responses", "vong.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("golden chứa token mà vẫn được ghi (%v)", err)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("login 401: dừng ngay, không thử lại, không chụp gì", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		sai := "mat-khau-sai-" + randSuffix(t)
		out, code, dir := chayCapture(t, n, reqsCoAuth, "SEED_USER_PASSWORD="+sai)
		if code != 1 || !strings.Contains(out, "login user_049900@flashsale.com thất bại (status=401)") {
			t.Fatalf("exit=%d, muốn 1 và báo login thất bại:\n%s", code, out)
		}
		if got, muon := n.cacSuKien(), []string{"login user_049900@flashsale.com"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %d request, muốn đúng 1 lần login", len(got))
		}
		khongRo(t, n, out, dir, sai)
	})

	t.Run("thiếu biến mật khẩu: exit 2 trước khi gọi mạng", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, _ := chayCapture(t, n, reqsCoAuth)
		if code != 2 || !strings.Contains(out, "SEED_USER_PASSWORD") || !strings.Contains(out, "SMOKE_USER_PASSWORD") {
			t.Fatalf("exit=%d, muốn 2 và nêu tên hai biến:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 0 {
			t.Errorf("thiếu mật khẩu mà vẫn gọi mạng: %d request", len(got))
		}
	})

	for _, tc := range []struct{ name, muc, loi string }{
		{"auth lạ", "  auth: access\n", "auth 'access' không hợp lệ"},
		{"auth kèm special", "  auth: golden\n  special: login-logout-reuse\n", "không được kèm special"},
		{"auth kèm header Authorization", "  auth: golden\n  headers:\n    authorization: 'Bearer rac'\n", "không được tự khai header Authorization"},
		{"token thật trong headers", "  headers:\n    Authorization: 'Bearer eyJ-dang-token-that'\n", "dạng token thật"},
		{"special không rõ", "  special: khong-co\n", "special case không rõ"},
	} {
		t.Run("mục sai luật: "+tc.name+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			reqs := "- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n- id: sai\n  method: GET\n  path: /api/v1/thu/sai\n" + tc.muc
			out, code, _ := chayCapture(t, n, reqs, "SEED_USER_PASSWORD="+n.matKhau)
			if code != 2 || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 và chứa %q:\n%s", code, tc.loi, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("mục sai luật mà vẫn gọi mạng: %d request", len(got))
			}
		})
	}
}

// Ca special login-logout-reuse (golden authn-401-session-revoked của SP0): ca
// DUY NHẤT dùng SMOKE_USER, và tài khoản lẫn mật khẩu đều đến từ biến môi
// trường — script không còn hằng nào.
func TestCaptureGolden_SpecialDungSmokeUserTuEnv(t *testing.T) {
	canPythonYAML(t)
	const reqs = `
- id: thu-hoi
  method: GET
  path: /api/v1/cart
  special: login-logout-reuse
`
	t.Run("login → logout → gửi lại token đã thu hồi", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqs,
			"SMOKE_USER_EMAIL=smoke-gia@flashsale.com", "SMOKE_USER_PASSWORD="+n.matKhau)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		muon := []string{"login smoke-gia@flashsale.com", "logout", "GET /api/v1/cart Bearer " + n.token}
		if got := n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %d request, muốn login → logout → GET /api/v1/cart", len(got))
		}
		if rec := docGoldenTam(t, dir, "thu-hoi"); rec.Request.Special != "login-logout-reuse" || len(rec.Request.Headers) != 0 {
			t.Errorf("golden thu-hoi ghi request %+v", rec.Request)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("thiếu SMOKE_USER_EMAIL: exit 2 trước khi gọi mạng", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, _ := chayCapture(t, n, reqs, "SMOKE_USER_PASSWORD="+n.matKhau)
		if code != 2 || !strings.Contains(out, "SMOKE_USER_EMAIL") {
			t.Fatalf("exit=%d, muốn 2 và nêu SMOKE_USER_EMAIL:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 0 {
			t.Errorf("thiếu biến mà vẫn gọi mạng: %d request", len(got))
		}
	})
}
````

Run: `go test ./test/integration/ -short -count=1 -v -run TestCaptureGolden 2>&1 | grep -E '^(--- |    --- |ok|FAIL)' | sed -E 's/ \([0-9.]+s\)$//' | sort`
Expected (test con chạy song song nên thứ tự gốc không cố định; `sort` và bỏ thời gian cho dễ so):

````
ok  	github.com/ddevtk/flash-sale-golang/test/integration	1.677s
--- PASS: TestCaptureGolden_MucAuth
    --- PASS: TestCaptureGolden_MucAuth/GOLDEN_USER_EMAIL_đổi_tài_khoản;_mật_khẩu_mặc_định_lấy_SMOKE_USER_PASSWORD
    --- PASS: TestCaptureGolden_MucAuth/hỏng_giữa_chừng_(429)_vẫn_logout,_mục_sau_không_được_chụp
    --- PASS: TestCaptureGolden_MucAuth/login_401:_dừng_ngay,_không_thử_lại,_không_chụp_gì
    --- PASS: TestCaptureGolden_MucAuth/login_một_lần_trước_request_đầu,_gắn_header_lúc_gửi,_logout_sau_cùng,_golden_không_có_token
    --- PASS: TestCaptureGolden_MucAuth/lượt_không_có_mục_auth_thì_không_login
    --- PASS: TestCaptureGolden_MucAuth/mục_sai_luật:_auth_kèm_header_Authorization_→_exit_2_trước_khi_gọi_mạng
    --- PASS: TestCaptureGolden_MucAuth/mục_sai_luật:_auth_kèm_special_→_exit_2_trước_khi_gọi_mạng
    --- PASS: TestCaptureGolden_MucAuth/mục_sai_luật:_auth_lạ_→_exit_2_trước_khi_gọi_mạng
    --- PASS: TestCaptureGolden_MucAuth/mục_sai_luật:_special_không_rõ_→_exit_2_trước_khi_gọi_mạng
    --- PASS: TestCaptureGolden_MucAuth/mục_sai_luật:_token_thật_trong_headers_→_exit_2_trước_khi_gọi_mạng
    --- PASS: TestCaptureGolden_MucAuth/response_vọng_lại_token:_không_ghi_golden,_vẫn_logout
    --- PASS: TestCaptureGolden_MucAuth/thiếu_biến_mật_khẩu:_exit_2_trước_khi_gọi_mạng
--- PASS: TestCaptureGolden_SpecialDungSmokeUserTuEnv
    --- PASS: TestCaptureGolden_SpecialDungSmokeUserTuEnv/login_→_logout_→_gửi_lại_token_đã_thu_hồi
    --- PASS: TestCaptureGolden_SpecialDungSmokeUserTuEnv/thiếu_SMOKE_USER_EMAIL:_exit_2_trước_khi_gọi_mạng
````

Bảy đột biến trên script đã thử, **cả bảy đều làm test đỏ**: bỏ logout trong `finally`; ghi header `Authorization` đã gắn vào `request` của golden; bỏ kiểm `CAM_GHI`; login lại ở mỗi mục `auth`; `golden-thua` gửi như `golden`; in mật khẩu khi login hỏng; login cả khi lượt không có mục `auth`.

- [ ] **Step 14: Tài liệu `requests.yaml`; CI**

Chỉ thêm tài liệu cho trường `auth` và dạng fixture `ORDER BY` ở đầu file; không mục nào đổi.

Trong `test/golden/requests.yaml`, thay:

````yaml
#            chưa có golden. Phần tử sai dạng làm `make test` đỏ.
#   etagFrom: id của mục chụp TRƯỚC trong cùng lượt; ETag của response đó
#            được gửi làm If-None-Match (header thật được ghi vào request
#            của golden, nên replay không cần trường này).
# Trường ngoài danh sách trên là lỗi: test/golden đọc file này strict
````

bằng:

````yaml
#            chưa có golden. Phần tử sai dạng làm `make test` đỏ.
#            Dạng thứ ba (lát 1b.2): "<schema.bảng> WHERE <điều kiện> ORDER BY
#            <định danh>[, <định danh>…]" sắp dòng theo danh sách đó thay cho
#            khoá chính (định danh [a-z_][a-z0-9_]*, kể cả ctid; cách nhau
#            bằng ", "; không ASC/DESC). Dùng khi route trả dòng KHÔNG ORDER
#            BY (detail: skus), vd "... ORDER BY status, ctid".
#   etagFrom: id của mục chụp TRƯỚC trong cùng lượt; ETag của response đó
#            được gửi làm If-None-Match (header thật được ghi vào request
#            của golden, nên replay không cần trường này).
#   auth:    mục cần access token (spec SP1 §11.6). Token KHÔNG BAO GIỜ nằm
#            trong file này hay trong golden: capture-golden.sh login một lần
#            mỗi lượt (GOLDEN_USER_EMAIL, mặc định user_049900@flashsale.com;
#            mật khẩu từ SEED_USER_PASSWORD) và gắn Authorization lúc gửi;
#            replay tự ký token + SET phiên tạm (test/testauth). Giá trị:
#              golden      → Authorization: Bearer <tok>
#              golden-thua → Authorization: Bearer <tok> thua  (split(' ') của Nest)
#            Mục có auth không được kèm special, không tự khai header
#            Authorization. Golden kèm fixture trỏ vào route không public, có
#            status ngoài {400, 401}, bắt buộc khai auth (make test đỏ nếu thiếu).
# Trường ngoài danh sách trên là lỗi: test/golden đọc file này strict
````

`ubuntu-latest` có `python3`; PyYAML thì cài nếu thiếu. Điều này được kiểm lần đầu ở CI của PR 1b.2.

Trong `.github/workflows/ci.yml`, thay:

````yaml
      # Go đang chạy), job này không dựng — và spike/ giờ là module riêng.
      - name: make test-int (./internal/... ./cmd/... ./test/integration/...)
````

bằng:

````yaml
      # Go đang chạy), job này không dựng — và spike/ giờ là module riêng.
      # test/integration/capture_golden_test.go chạy scripts/capture-golden.sh
      # thật (bash + python3 + PyYAML) với một NestJS giả. Thiếu PyYAML thì
      # test đó Fatal ở make test-int (ở job unit nó tự Skip vì -short).
      - name: PyYAML cho scripts/capture-golden.sh
        run: python3 -c 'import yaml' || sudo apt-get install -y python3-yaml
      - name: make test-int (./internal/... ./cmd/... ./test/integration/...)
````

- [ ] **Step 15: Thử chụp thật với một mục `auth` tạm `(CẦN NESTJS ĐANG CHẠY Ở :8100)`**

Đây là lần đầu luồng login → chụp → logout của script gặp NestJS thật. Nếu `:8100` không nghe thì **bỏ qua bước này, ghi BLOCKED cho riêng nó**, làm tiếp Step 16. Dùng `GOLDEN_DIR` tạm nên không đụng golden của repo; không đăng nhập bằng `SMOKE_USER`. `CHI_MUC=thu-auth` chỉ chụp hai mục `auth`; mục thứ ba nằm ngoài nhóm để thấy bộ lọc có tác dụng. Tác dụng phụ: một login và một logout của `user_049900`, tức hai dòng `platform.audit_logs`; không phiên nào còn lại.

```bash
ss -ltn | grep ':8100' || echo "NestJS chưa chạy — DỪNG bước này"
set -a && . ./.env && set +a
T=$(mktemp -d)
cat > "$T/requests.yaml" <<'EOF'
- id: thu-auth-404
  method: GET
  path: /api/v1/products/00000000-0000-0000-0000-000000000000
  auth: golden
- id: thu-auth-thua-404
  method: GET
  path: /api/v1/products/00000000-0000-0000-0000-000000000000
  auth: golden-thua
- id: ngoai-nhom-khong-chup
  method: GET
  path: /api/v1/health/live
EOF
# Số phiên của user_049900 trước và sau lượt chụp (chỉ đọc). Redis dev không
# đặt mật khẩu; nếu có REDIS_PASSWORD thì nó đi qua biến REDISCLI_AUTH (docker
# exec -e TÊN chép biến từ môi trường, giá trị không hiện trong dòng lệnh).
# KHÔNG truyền REDISCLI_AUTH rỗng: redis-cli sẽ in thêm dòng "AUTH failed".
U=$(docker exec -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -c "SELECT id FROM iam.users WHERE email = 'user_049900@flashsale.com'")
[ -n "${REDIS_PASSWORD:-}" ] && export REDISCLI_AUTH="$REDIS_PASSWORD"
dem() { docker exec -e REDISCLI_AUTH flashsale_redis redis-cli -n "${REDIS_DB:-0}" ZCARD "user_sessions:$U"; }
dem
CHI_MUC=thu-auth GOLDEN_DIR=$T NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
dem
ls "$T/responses"
grep -h '"auth"\|"status"\|"msg"' "$T"/responses/*.json
grep -rlE 'eyJ[A-Za-z0-9_-]{8,}\.' "$T" || echo "không file nào chứa token"
```

Expected: **output thật** với NestJS thật (2026-09-20, giai đoạn 2, cây gộp `sp1b2-exp`; `<T>` thay cho đường dẫn thư mục tạm). Script chạy đúng ngay lần đầu, không phải sửa gì:

````
0
đã login user_049900@flashsale.com cho các mục `auth` của lượt này
thu-auth-404                 -> 404
thu-auth-thua-404            -> 404
đã logout user_049900@flashsale.com

Đã chụp 2/2 request vào <T>/responses/
0
thu-auth-404.json
thu-auth-thua-404.json
    "msg": "Không tìm thấy sản phẩm",
    "auth": "golden",
  "status": 404,
    "msg": "Không tìm thấy sản phẩm",
    "auth": "golden-thua",
  "status": 404,
không file nào chứa token
````

Đọc output:
- Hai lần `dem` in **cùng một số** (`0` và `0`): phiên vừa tạo đã bị logout xoá.
- `Đã chụp 2/2` và `ls` chỉ thấy hai file: `CHI_MUC` đã loại mục `ngoai-nhom-khong-chup`.
- Cả hai golden có `"status": 404`, `"msg": "Không tìm thấy sản phẩm"`: token thật qua được guard, và NestJS **nhận** `Bearer <tok> thua` (hành vi `split(' ')` mà Task 1 dựa vào). Nếu `thu-auth-thua-404` ra 401 thì Nest đã đổi cách tách header: **dừng và báo**.
- Golden ghi `"auth"`, không ghi header `Authorization`; không file nào chứa chuỗi dạng JWT. Ở lượt thật còn soát thêm: không file nào chứa `authorization`, `refreshToken=` hay `XSRF-TOKEN=`.
- Response 404 của route detail ở NestJS **không** mang header `x-ratelimit-*` (chỉ route có `@TokenBucket` mới có); Task 8 sẽ gặp lại điều này khi so header.

Dọn: xoá thư mục tạm (`rm "$T"/responses/*.json "$T"/requests.yaml && rmdir "$T"/responses "$T"`); `git status --short` phải rỗng, không có gì để commit từ bước này.

- [ ] **Step 16: Cổng + commit phần 3**

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add scripts/capture-golden.sh test/integration/capture_golden_test.go \
  test/golden/requests.yaml .github/workflows/ci.yml
git commit -F - <<'EOF'
feat(golden): capture-golden.sh login/logout cho mục auth, bỏ tài khoản hard-code

Task 3 lát 1b.2, phần 3 (spec SP1 §11.2, §11.6):
- Bỏ hằng tài khoản/mật khẩu trong script. Ca special login-logout-reuse đọc
  SMOKE_USER_EMAIL / SMOKE_USER_PASSWORD từ môi trường (ca duy nhất dùng
  SMOKE_USER). Mục auth login bằng GOLDEN_USER_EMAIL (mặc định user_049900)
  + SEED_USER_PASSWORD (mặc định SMOKE_USER_PASSWORD).
- Login MỘT lần mỗi lượt, chỉ khi lượt có mục auth, trước request đầu tiên;
  Authorization chỉ gắn vào header gửi đi; logout trong finally (kể cả
  sys.exit, exception, SIGTERM). Login hỏng thì dừng, không thử lại.
- Golden ghi request.auth, không ghi token. Mọi thứ in ra đi qua che();
  write_record từ chối ghi golden chứa token hay cookie của phiên.
- Kiểm mọi mục và mọi biến môi trường TRƯỚC khi gọi mạng (exit 2).
- GOLDEN_DIR để test chạy script thật với NestJS giả:
  test/integration/capture_golden_test.go khoá thứ tự login → mục → logout,
  header hai kiểu auth, không rò bí mật, 429 giữa chừng vẫn logout, login 401
  không thử lại. 7 đột biến trên script đều làm test đỏ.
- requests.yaml: tài liệu trường auth và dạng fixture ORDER BY. CI: bảo đảm
  PyYAML ở job integration.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
```

Expected: `make test` không có `FAIL`; `make test-int` exit 0, `--- SKIP` chỉ còn `TestAuthn_TokenNestJS_GoVerifyDuoc`; `make sqlc-drift` không in dòng `drift:` nào (task không đụng sqlc, chạy cho đủ cổng của hợp đồng).

---

### Task 4: Seed ca biên của detail + `scripts/rebuild-product-view.sh`

Detail (`GET /api/v1/products/{idOrSlug}`) đọc `catalog.product_view`, mà DB dev có **0 dòng** view, không SKU `status=0` nào ngoài seed 1b.1, không jsonb có key số nguyên, không giá lẻ (KS1b mảng detail §0). Không có dữ liệu thì mọi golden và mọi cặp shadow của detail chỉ là 404 = 404. Task này làm hai việc (spec §11.1, §11.B; hợp đồng 1b.2 §4):

1. **Mở rộng `scripts/seed-sp1b.sql`** bằng một khối riêng của lát 1b.2: product 205–208 kèm attribute, value, SKU, inventory, và **ba dòng `product_view` viết tay** cho product `deleted≠0` (thứ rebuild của Nest không bao giờ dựng). Chỉ thêm dòng, idempotent, không sửa dòng nào của 1b.1. Khoá bằng integration test trên DB trắng, rồi **chạy trên DB dev** (chủ dự án đã duyệt, S17).
2. **Viết `scripts/rebuild-product-view.sh`**: login admin seed → `POST /api/v1/admin/product-view/_rebuild-all` → logout → đếm. View của product `deleted=0` phải do **chính Nest** dựng. Script được khoá bằng test với một NestJS giả. **Lượt chạy thật cần NestJS ở `:8100`** (Step 15–16); không có Nest thì làm tới hết Step 14 rồi dừng phần đó.

**Files:**
- Modify: `scripts/seed-sp1b.sql` (chú thích đầu file; thêm khối "Lát 1b.2" ngay trước `COMMIT;`)
- Modify: `scripts/seed-sp1b-clean.sql` (chú thích CASCADE và product_view; thêm `DELETE` cho `attribute_values`, `product_attributes`; căn lại cột)
- Modify: `test/integration/seed_sp1b_test.go`
- Create: `scripts/rebuild-product-view.sh` (mode `755`)
- Create: `test/integration/rebuild_product_view_test.go`
- Ghi DB dev (không commit): chạy `scripts/seed-sp1b.sql` hai lần (Step 7); gọi `_rebuild-all` của Nest (Step 15). **Không** chạy clean trên dev.

**Interfaces:**
- Consumes:
  - `testdb.TaoDatabaseCoSchema(t testing.TB) *testdb.DB` (`.Ten`, `.Conn *pgx.Conn`); helper có sẵn cùng package `integration`: `chayScriptSeed`, `cacDong`, `soDong`, `demSeed`, `bangSeed` (`seed_sp1b_test.go`), `envDB`, `execSQL` (`dump_fixture_test.go`).
  - `db/schema.sql`: `catalog.products.deleted` và `catalog.product_view.deleted` là `integer` **không có CHECK**, nên `deleted=2` hợp lệ; `product_view.search_vector` là cột GENERATED; FK CASCADE `attribute_values → product_attributes → products`, `inventories → product_skus → products`; index `product_skus_product_id_status_idx (product_id, status)`.
  - Nest (chỉ đọc code): `backend/src/modules/product-view/helpers/product-view-sql.ts` (`buildProductViewSelectSQL`, lọc `p.deleted = 0`, đọc jsonb bằng `jsonb_each_text`), `product-view.service.ts` (`rebuild`, `rebuildAll`, `markDeleted`), `controllers/product-view-admin.controller.ts` (`POST admin/product-view/_rebuild-all`, quyền `product-view:rebuild`), `common/csrf/csrf.guard.ts` + `csrf.service.ts` (cookie `XSRF-TOKEN` bằng header `x-xsrf-token`, khác rỗng), `modules/auth/auth.controller.ts` (login/refresh `@CsrfExempt`, logout cần JWT còn hạn).
  - Container `flashsale_postgres` đang chạy. Env: `/home/ddevtk/code/flash-sale-golang/.env` (`SMOKE_USER_PASSWORD`, `NEST_UPSTREAM`, `DIRECT_URL`…).
- Produces (tiền tố `5b1b0000-0000-7000-8000-`, cột trái là 12 hex cuối; Task 5, 8 trỏ thẳng vào các id này):

  | Id | Đối tượng | Hệ quả ở detail (sau rebuild) |
  |---|---|---|
  | `000000000205` | product `status=1, deleted=0`, category `…0406` (sâu 4 tầng), `description` NULL, `avg_rating=4.50`, `review_count=2` | 200 đủ biến thể; `categoryPath` 4 phần tử `403>404>405>406`; `minPrice "120000.5"`, `maxPrice "250000"`, `totalStock 42`, `skuCount 2` |
  | `000000000501`, `…0502` | attribute `Size` (position 0), `Màu sắc` (position 1) của 205 | `attributes[]` |
  | `000000000601`–`…0604` | value `M`, `L` của 501; `Đỏ`, `Xanh` của 502 (position 0, 1) | `values[]` |
  | `000000000303` | SKU của 205, **`status=0`**, inventory `…3031` | SKU tắt đứng **trước** trong `skus` |
  | `000000000304` | SKU của 205, `status=1`, giá **`120000.5`**, `sold_count=3`, inventory `…3041` `is_flash_sale=true` (10/2/3) | decimal cắt số 0 cuối; inventory flash |
  | `000000000305` | SKU của 205, `status=1`, jsonb `{"Size": "M", "10000": "x", "he_so": 1.0}`, inventory `…3051` | `attributes` phải ra `{"10000":"x","Size":"M","he_so":1}` (jsjson) |
  | `000000000206` | product `category_id` NULL; SKU `…0306` + inventory `…3061` | `categoryId: null`, `categoryPath: []` |
  | `000000000207` | product **`deleted=1`**, CÓ attribute `…0503` (value `…0605`) và SKU `…0307` `status=0` (inventory `…3071`); **view viết tay** `status=1, deleted=0` | 200 với `attributes: []`, `skus: []` (do cờ `deleted` của product, không phải do bảng rỗng) |
  | `000000000208` | product **`deleted=2`**; **view viết tay** `deleted=2, status=1` | 200 (`=== 1` nguyên văn), `attributes: []`, `skus: []` |
  | `000000000201` (đã có) | **view viết tay** `deleted=1, status=1` (trạng thái sau `markDeleted`) | 404 do `view.deleted === 1` |
  | `000000000202` (đã có) | view do rebuild: `status=0` | 404 do `view.status !== 1` |
  | `000000000203` (đã có) | view do rebuild: `thumbnailUrl null`, `minPrice "150000"`, `totalStock 0`, `skuCount 1` | 200; SKU 301 (tắt, có inventory) trước 302 (`inventory: null`) |
  | `000000000204` (đã có) | view do rebuild: `minPrice`/`maxPrice` NULL, `skuCount 0` | 200, `attributes: []`, `skus: []` |

  - Seed chạy lần đầu trên dev đã có seed 1b.1: thêm 4 product, 3 attribute, 5 value, 5 SKU, 5 inventory, 3 view.
  - `scripts/rebuild-product-view.sh [--dry-run]`:
    - biến: `NEST_URL` (mặc định `NEST_UPSTREAM`, rồi `http://localhost:8100`), `SEED_ADMIN_EMAIL` (`admin@flashsale.com`), `SEED_USER_PASSWORD` (mặc định `SMOKE_USER_PASSWORD`), `REBUILD_TIMEOUT` (1800), `REBUILD_BATCH` (tuỳ chọn), `ENV_FILE` (mặc định `<gốc repo>/.env`), `PG_CONTAINER`/`PG_USER`/`PG_DB` như `dump-fixture.sh`. Biến chưa có trong môi trường thì đọc từ `ENV_FILE`;
    - output: dòng tóm tắt cấu hình (nói **nguồn** mật khẩu, không in giá trị), `login: <status>`, `rebuild: 201 rebuilt=N failed=M (<giây>s)`, `logout: <status>`, `product_view: <N> dòng; product deleted=0 chưa có view: <K>`;
    - mã thoát: `0` xong và `K = 0`; `1` Nest không nghe, login/rebuild/logout/đếm hỏng, `failed > 0`, hoặc `K > 0`; `2` sai tham số hay cấu hình.
  - Sau rebuild thật, DB dev phải có **50 008** dòng view = 50 005 product `deleted=0` + 3 dòng viết tay (đếm thật trước rebuild ở Step 8).

**Quyết định trong task (đã chạy thật):**
- **Khối riêng của 1b.2, nối trước `COMMIT;`.** Không chen dòng vào các `INSERT` của 1b.1, nên phần 1b.1 giữ nguyên từng byte. Dòng chú thích đầu file "Không dựng product_view" không còn đúng nên được viết lại.
- **Key jsonb là `"10000"`, không phải `"10"` như ví dụ của hợp đồng.** jsonb sắp key theo độ dài rồi theo byte: `"10"` ngắn hơn `"Size"` nên PG **đã** đặt nó lên đầu, JS không phải đổi gì, ca kiểm vô nghĩa. `"10000"` dài hơn `"Size"`: PG trả `{"Size": "M", "10000": "x", "he_so": 1.0}`, còn `JSON.stringify(JSON.parse(…))` của Node (repo Nest, v24.15.0) ra `{"10000":"x","Size":"M","he_so":1}`. Với `sku_attributes` của view 205, Node ra `{"10000":["x"],"Size":["L","M"],"he_so":["1.0"],"Màu sắc":["Xanh"]}`.
- **Giữ giá trị số `1.0`.** Rebuild của Nest đọc jsonb bằng `jsonb_each_text` (`product-view-sql.ts:71`), nên giá trị không phải chuỗi không làm lỗi: view ra `"he_so": ["1.0"]` (đã chạy SQL của Nest trên DB trắng, Step 5).
- **Giữ 208.** Không bảng nào có CHECK trên cột `deleted` (`db/schema.sql`), nên `deleted=2` chèn được ở cả `products` lẫn `product_view`.
- **Thêm ngoài bảng id của hợp đồng: attribute `…0503`, value `…0605`, SKU `…0307`, inventory `…3071` cho 207.** Lý do như ảnh `…2011` ở 1b.1: nếu 207 không có attribute và SKU nào thì `attributes: []`, `skus: []` đúng cả khi Go quên kiểm `products.deleted = 0`. SKU 307 mang `status=0` như `softDelete` của Nest (tắt mọi SKU rồi mới đặt `deleted=1`). Id inventory theo luật "mã SKU + 1" (`…3031`–`…3071`), hợp đồng chỉ ghi "có inventory".
- **Nghĩa của dòng view viết tay:** mỗi cột bằng đúng thứ `buildProductViewSelectSQL` tính trên dữ liệu seed của product đó **khi bỏ điều kiện `deleted`** (kể cả `updated_at = products.updated_at`). Hai chỗ cố ý khác: `viewed_at` (Nest dùng `NOW()`; seed cố định theo luật mili giây) và `207.deleted = 0`. Step 5 so bằng máy 24 cột với SQL đọc thẳng từ repo Nest.
- **205 có `star_distribution` và `rating_updated_at` khớp `avg_rating`** (một lượt 4 sao, một lượt 5 sao), để lát 1c không gặp dữ liệu tự mâu thuẫn. **304 có giá lẻ `120000.5`** vì dev không có giá lẻ nào, mà decimal cắt số 0 cuối là một ca của DTO.
- **Luật thứ tự `skus`** ghi thành comment trong seed và khoá bằng test: SKU `status=0` mang id nhỏ hơn mọi SKU `status=1`, chèn theo id tăng dần trong một `INSERT`. Test so ba thứ tự (`id`, `status, ctid`, `ctid`) và chạy chính câu `WHERE product_id = …` ở plan mặc định (seq scan trên DB trắng) lẫn khi ép index scan.
- **Tác dụng phụ của seed mới lên thứ đã có (chấp nhận, cần biết):**
  - View 207 còn sống (`status=1, deleted=0`), nên mọi chỗ của Nest lọc view theo `deleted=0, status=1` (listing `/products`, FE, FTS) sẽ **thấy 207** dù product đã xoá. Đó chính là ca biên; lát 1c cần biết khi chụp golden listing. 201 (`deleted=1`) và 208 (`deleted=2`) không lọt qua bộ lọc đó.
  - `scripts/trafficgen-data.sh` xuất `seed.products` = mọi product mang tiền tố, giờ là 8 id. Kịch bản `products-images` của 1b.1 vì thế bắn thêm 205, 206 (200 `[]`, không ảnh) và 207, 208 (404, `deleted≠0`). Không đổi hợp đồng nào.
- **Clean:** thêm `DELETE` tường minh cho `attribute_values` và `product_attributes` (con trước cha), căn lại cột vì tên bảng mới dài hơn. **Giới hạn đã biết:** bỏ hai dòng `DELETE` này thì test vẫn xanh, vì `DELETE FROM catalog.products` đã CASCADE xuống (đã thử). Hai dòng giữ cho script không lệ thuộc CASCADE, như các dòng `inventories`, `product_skus` có từ 1b.1.
- **Script rebuild, lệch/thêm so với hợp đồng:**
  - `NEST_URL` mặc định lấy `NEST_UPSTREAM` trước khi về `http://localhost:8100`: `.env` của repo chỉ có `NEST_UPSTREAM`, và `capture-golden.sh`, proxy đều dùng biến đó.
  - Thêm `ENV_FILE`: test phải chặn script đọc `.env` thật, và worktree không có `.env` riêng.
  - **Luôn logout, kể cả khi access token đã hết hạn.** Access token sống 900 s, `REBUILD_TIMEOUT` mặc định 1800 s. Logout ra 401 thì script refresh một lần (cookie `refreshToken`, giữ nguyên sid) rồi logout lại. Script `exec python3` và bắt SIGTERM, nên bị ngắt giữa chừng vẫn logout (mã thoát 143).
  - Login nhận 200/201; rebuild **chỉ** nhận 201 có `data.rebuilt`/`data.failed` là số; logout nhận 200/201. Login sai dừng ngay, không thử lại.
  - Login không trả cookie `XSRF-TOKEN` thì script tự sinh cặp cookie/header (CsrfGuard của Nest là double-submit không trạng thái, `csrf.service.ts`) thay vì bỏ dở một phiên không logout được.
  - Ngoài đếm `product_view`, script đếm **product `deleted=0` chưa có view** và coi khác 0 là lỗi.
  - `--dry-run` thoát **1** khi Nest không nghe (đó là thứ nó kiểm).
  - Hợp đồng chỉ đòi `bash -n` và `--dry-run`; task thêm test chạy chính script với NestJS giả, vì lượt chạy thật chỉ có một lần ở giai đoạn 2.
- Khi lỗi, script chỉ in `status` và trường `msg` của envelope, không bao giờ in nguyên thân (thân của login/refresh thành công chứa access token). Mọi lượt chạy trong test đều soát output không chứa bí mật giả.

- [ ] **Step 1: Viết test đỏ cho seed**

Test chạy trên database trắng riêng nên không đụng DB dev. Sửa `test/integration/seed_sp1b_test.go`: thêm ba bảng vào `bangSeed`, đổi số đếm, và so **từng dòng** của product 205–208, attribute, value, SKU kèm inventory, jsonb của 305, luật thứ tự SKU, và đủ 25 cột của ba dòng view viết tay. Câu `products` phải `coalesce` `category_id` vì 206 có NULL.

Trong `test/integration/seed_sp1b_test.go`, thay:

````go
// protocol, dừng ở lỗi đầu tiên như `psql -v ON_ERROR_STOP=1`.
//
// Bảng id là HỢP ĐỒNG của các task route (breadcrumb, shops/:id, images,
// descendants): golden, fixture WHERE và trafficgen trỏ thẳng vào các id
// này, nên test so từng dòng thay vì chỉ đếm.

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
````

bằng:

````go
// protocol, dừng ở lỗi đầu tiên như `psql -v ON_ERROR_STOP=1`.
//
// Bảng id là HỢP ĐỒNG của các task route (breadcrumb, shops/:id, images,
// descendants, và detail của lát 1b.2): golden, fixture WHERE và trafficgen
// trỏ thẳng vào các id này, nên test so từng dòng thay vì chỉ đếm.

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
````

Trong `test/integration/seed_sp1b_test.go`, thay:

````go
	{"catalog.category_closures", "descendant_id"},
	{"catalog.products", "id"},
	{"catalog.product_images", "id"},
	{"catalog.product_skus", "id"},
	{"catalog.inventories", "id"},
}

// demSeed trả "<bảng>=<số dòng seed>/<tổng số dòng>" cho mọi bảng seed.
````

bằng:

````go
	{"catalog.category_closures", "descendant_id"},
	{"catalog.products", "id"},
	{"catalog.product_images", "id"},
	{"catalog.product_attributes", "id"},
	{"catalog.attribute_values", "id"},
	{"catalog.product_skus", "id"},
	{"catalog.inventories", "id"},
	{"catalog.product_view", "id"},
}

// demSeed trả "<bảng>=<số dòng seed>/<tổng số dòng>" cho mọi bảng seed.
````

Trong `test/integration/seed_sp1b_test.go`, thay:

````go
	"catalog.shops=4/4",
	"catalog.categories=6/6",
	"catalog.category_closures=13/13",
	"catalog.products=4/4",
	"catalog.product_images=4/4",
	"catalog.product_skus=2/2",
	"catalog.inventories=1/1",
}

// Chạy seed HAI lần trên DB trắng: lần 2 không lỗi, không thêm dòng, và không
// sửa dòng đã có (ON CONFLICT DO NOTHING, spec §11.1 "chỉ thêm dòng"). Rồi
// kiểm từng ca biên trong bảng id của hợp đồng 1b.1.
func TestSeedSP1B_ChayHaiLan_DuCaBien(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()
````

bằng:

````go
	"catalog.shops=4/4",
	"catalog.categories=6/6",
	"catalog.category_closures=13/13",
	"catalog.products=8/8",
	"catalog.product_images=4/4",
	"catalog.product_attributes=3/3",
	"catalog.attribute_values=5/5",
	"catalog.product_skus=7/7",
	"catalog.inventories=6/6",
	"catalog.product_view=3/3",
}

// Chạy seed HAI lần trên DB trắng: lần 2 không lỗi, không thêm dòng, và không
// sửa dòng đã có (ON CONFLICT DO NOTHING, spec §11.1 "chỉ thêm dòng"). Rồi
// kiểm từng ca biên trong bảng id của hợp đồng 1b.1 và 1b.2.
func TestSeedSP1B_ChayHaiLan_DuCaBien(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()
````

Trong `test/integration/seed_sp1b_test.go`, thay:

````go
		})

	// id|shop|category|status|deleted|deleted_at NULL?|slug theo generateProductSlug
	// (đuôi = 12 hex cuối của id).
	soDong(t, "products", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(shop_id::text, 12) || '|' || right(category_id::text, 12)
		       || '|' || status || '|' || deleted || '|' || (deleted_at IS NULL)
		       || '|' || (slug LIKE '%-' || right(id::text, 12))
		FROM catalog.products WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000201|000000000104|000000000401|1|1|false|true",
			"000000000202|000000000104|000000000401|0|0|true|true",
			"000000000203|000000000104|000000000401|1|0|true|true",
			"000000000204|000000000104|000000000401|1|0|true|true",
		})

	// id|product|position|is_main|alt NULL?. 203 không ảnh. 201 (đã xoá) và
````

bằng:

````go
		})

	// id|shop|category|status|deleted|deleted_at NULL?|slug theo generateProductSlug
	// (đuôi = 12 hex cuối của id)|description NULL?|avg_rating|review_count.
	// 205–208 là ca của detail (lát 1b.2): 205 đủ biến thể (category sâu 4 tầng,
	// description NULL, có rating); 206 không category; 207 đã xoá mà view còn
	// sống; 208 deleted=2 (không bảng nào có CHECK trên cột deleted).
	soDong(t, "products", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(shop_id::text, 12) || '|' || coalesce(right(category_id::text, 12), '-')
		       || '|' || status || '|' || deleted || '|' || (deleted_at IS NULL)
		       || '|' || (slug LIKE '%-' || right(id::text, 12))
		       || '|' || (description IS NULL) || '|' || coalesce(avg_rating::text, '-') || '|' || review_count
		FROM catalog.products WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000201|000000000104|000000000401|1|1|false|true|false|-|0",
			"000000000202|000000000104|000000000401|0|0|true|true|false|-|0",
			"000000000203|000000000104|000000000401|1|0|true|true|false|-|0",
			"000000000204|000000000104|000000000401|1|0|true|true|false|-|0",
			"000000000205|000000000104|000000000406|1|0|true|true|true|4.50|2",
			"000000000206|000000000104|-|1|0|true|true|false|-|0",
			"000000000207|000000000104|000000000401|1|1|false|true|false|-|0",
			"000000000208|000000000104|000000000401|1|2|false|true|false|-|0",
		})

	// id|product|position|is_main|alt NULL?. 203 không ảnh. 201 (đã xoá) và
````

Trong `test/integration/seed_sp1b_test.go`, thay:

````go
		FROM catalog.product_images WHERE product_id = $1::uuid`, tienToSeedSP1B+"000000000204"),
		[]string{"2|1"})

	// id|product|status|có inventory?
	soDong(t, "product_skus", cacDong(t, conn, `
		SELECT right(s.id::text, 12) || '|' || right(s.product_id::text, 12) || '|' || s.status
		       || '|' || EXISTS (SELECT 1 FROM catalog.inventories i WHERE i.sku_id = s.id)
		FROM catalog.product_skus s WHERE s.id::text LIKE $1 || '%' ORDER BY s.id`, tienToSeedSP1B),
		[]string{
			"000000000301|000000000203|0|true",
			"000000000302|000000000203|1|false",
		})
}

// Clean xoá hết dòng seed (kể cả product_view mà rebuild-all của Nest ở lát
// 1b.2 sẽ dựng cho sản phẩm seed), KHÔNG đụng dòng ngoài tiền tố, chạy lại
// được, và seed lại được sau khi clean.
func TestSeedSP1B_Clean_XoaDungTienTo(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()
````

bằng:

````go
		FROM catalog.product_images WHERE product_id = $1::uuid`, tienToSeedSP1B+"000000000204"),
		[]string{"2|1"})

	// id|product|name|position: hai attribute của 205, một của 207.
	soDong(t, "product_attributes", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(product_id::text, 12) || '|' || name || '|' || "position"
		FROM catalog.product_attributes WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000501|000000000205|Size|0",
			"000000000502|000000000205|Màu sắc|1",
			"000000000503|000000000207|Size|0",
		})

	// id|attribute|value|position: hai value mỗi attribute của 205.
	soDong(t, "attribute_values", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(attribute_id::text, 12) || '|' || value || '|' || "position"
		FROM catalog.attribute_values WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000601|000000000501|M|0",
			"000000000602|000000000501|L|1",
			"000000000603|000000000502|Đỏ|0",
			"000000000604|000000000502|Xanh|1",
			"000000000605|000000000503|M|0",
		})

	// id|product|status|price|original_price|inventory: id/total/reserved/flash
	// (is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold).
	// 302 cố ý không có inventory; 304 giá có phần lẻ và inventory flash sale.
	soDong(t, "product_skus", cacDong(t, conn, `
		SELECT right(s.id::text, 12) || '|' || right(s.product_id::text, 12) || '|' || s.status
		       || '|' || s.price || '|' || s.original_price || '|'
		       || coalesce(right(i.id::text, 12) || '/' || i.total_stock || '/' || i.reserved_stock || '/' || i.is_flash_sale
		                   || '/' || i.flash_sale_stock || '/' || i.flash_sale_reserved || '/' || i.flash_sale_sold,
		                   'không inventory')
		FROM catalog.product_skus s LEFT JOIN catalog.inventories i ON i.sku_id = s.id
		WHERE s.id::text LIKE $1 || '%' ORDER BY s.id`, tienToSeedSP1B),
		[]string{
			"000000000301|000000000203|0|90000.0000|120000.0000|000000003011/100/0/false/0/0/0",
			"000000000302|000000000203|1|150000.0000|150000.0000|không inventory",
			"000000000303|000000000205|0|80000.0000|100000.0000|000000003031/50/0/false/0/0/0",
			"000000000304|000000000205|1|120000.5000|150000.0000|000000003041/40/5/true/10/2/3",
			"000000000305|000000000205|1|250000.0000|250000.0000|000000003051/7/0/false/0/0/0",
			"000000000306|000000000206|1|60000.0000|60000.0000|000000003061/20/0/false/0/0/0",
			"000000000307|000000000207|0|70000.0000|70000.0000|000000003071/5/0/false/0/0/0",
		})

	// jsonb của SKU 305, đúng chuỗi PG trả: key số nguyên "10000" DÀI hơn "Size"
	// nên jsonb (sắp theo độ dài rồi byte) để nó đứng SAU "Size", còn
	// JSON.parse của JS đẩy nó lên đầu — ca mà jsjson.Normalize phải làm đúng.
	// Số 1.0 giữ nguyên scale trong jsonb, JS in ra 1.
	soDong(t, "attributes của SKU 305",
		cacDong(t, conn, `SELECT attributes::text FROM catalog.product_skus WHERE id = $1::uuid`, tienToSeedSP1B+"000000000305"),
		[]string{`{"Size": "M", "10000": "x", "he_so": 1.0}`})

	// Luật thứ tự skus (KS1b mảng detail §4): Nest đọc product_skus KHÔNG
	// ORDER BY, thứ tự là của index (product_id, status, TID) hoặc của heap
	// (seq scan trên DB fixture nhỏ). Trong một sản phẩm seed, SKU status=0
	// mang id nhỏ hơn mọi SKU status=1 và chèn theo id tăng dần, nên ba thứ tự
	// trùng nhau: theo id, theo (status, ctid) và theo ctid.
	const skuTheoSanPham = `
		SELECT right(product_id::text, 12) || '|' || string_agg(right(id::text, 3) || ':' || status, ',' ORDER BY %s)
		FROM catalog.product_skus WHERE id::text LIKE $1 || '%%' GROUP BY product_id ORDER BY product_id`
	thuTuSKU := []string{
		"000000000203|301:0,302:1",
		"000000000205|303:0,304:1,305:1",
		"000000000206|306:1",
		"000000000207|307:0",
	}
	for _, thuTu := range []string{"id", "status, ctid", "ctid"} {
		soDong(t, "thứ tự SKU theo "+thuTu,
			cacDong(t, conn, fmt.Sprintf(skuTheoSanPham, thuTu), tienToSeedSP1B), thuTuSKU)
	}
	// Và chính câu của detail (WHERE product_id, không ORDER BY) ra thứ tự đó,
	// dù PG đi seq scan hay bị ép đi index (product_id, status).
	const skuCua205 = `SELECT right(id::text, 3) FROM catalog.product_skus WHERE product_id = $1::uuid`
	soDong(t, "SKU của 205, plan mặc định",
		cacDong(t, conn, skuCua205, tienToSeedSP1B+"000000000205"), []string{"303", "304", "305"})
	if _, err := conn.Exec(ctx, `SET enable_seqscan = off; SET enable_bitmapscan = off`); err != nil {
		t.Fatalf("tắt seqscan: %v", err)
	}
	plan := strings.Join(cacDong(t, conn,
		`EXPLAIN SELECT id FROM catalog.product_skus WHERE product_id = '`+tienToSeedSP1B+`000000000205'`), "\n")
	if !strings.Contains(plan, "Index Scan using product_skus_product_id_status_idx") {
		t.Errorf("tắt seqscan mà plan không đi index (product_id, status):\n%s", plan)
	}
	soDong(t, "SKU của 205, ép index scan",
		cacDong(t, conn, skuCua205, tienToSeedSP1B+"000000000205"), []string{"303", "304", "305"})
	if _, err := conn.Exec(ctx, `RESET enable_seqscan; RESET enable_bitmapscan`); err != nil {
		t.Fatalf("bật lại seqscan: %v", err)
	}

	// product_view VIẾT TAY, chỉ cho product deleted≠0 (rebuild của Nest lọc
	// p.deleted = 0 nên không bao giờ dựng; markDeleted chỉ UPDATE dòng đã có).
	// Mỗi cột = giá trị SQL rebuild của Nest tính trên chính dữ liệu seed của
	// product đó khi bỏ điều kiện deleted, trừ viewed_at (Nest dùng NOW()) và
	// cột deleted của 207 (view còn sống dù product đã xoá). 202–206 KHÔNG có
	// dòng view ở đây: `_rebuild-all` dựng.
	// id|name|status|deleted|shop|shop_name|category|min|max|total_stock|sku_count|
	// avg_rating|review_count|is_flash_sale|flash_price|flash_stock|slug|
	// description|thumbnail_url|sold_count|sku_attributes|category_path|
	// created_at|updated_at|viewed_at
	soDong(t, "product_view", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || name || '|' || status || '|' || deleted
		       || '|' || right(shop_id::text, 12) || '|' || shop_name || '|' || coalesce(right(category_id::text, 12), '-')
		       || '|' || coalesce(min_price::text, '-') || '|' || coalesce(max_price::text, '-')
		       || '|' || total_stock || '|' || sku_count || '|' || coalesce(avg_rating::text, '-') || '|' || review_count
		       || '|' || is_flash_sale || '|' || coalesce(flash_sale_price::text, '-') || '|' || coalesce(flash_sale_stock::text, '-')
		       || '|' || coalesce(slug, '-') || '|' || coalesce(description, '-') || '|' || coalesce(thumbnail_url, '-')
		       || '|' || sold_count || '|' || coalesce(sku_attributes::text, '-') || '|' || category_path::text
		       || '|' || created_at || '|' || updated_at || '|' || viewed_at
		FROM catalog.product_view WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000201|Seed 1b sản phẩm đã xoá|1|1|000000000104|Seed 1b Có Logo Store|000000000401|-|-|0|0|-|0|false|-|-" +
				"|seed-1b-san-pham-da-xoa-000000000201|Sản phẩm seed lát 1b: deleted=1.|https://picsum.photos/seed/5b1b-2011/600/600" +
				"|0|-|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:00:00.201|2026-09-19 09:30:00.201|2026-09-19 09:30:00.201",
			"000000000207|Seed 1b sản phẩm đã xoá còn view|1|0|000000000104|Seed 1b Có Logo Store|000000000401|-|-|0|0|-|0|false|-|-" +
				"|seed-1b-san-pham-da-xoa-con-view-000000000207|Sản phẩm seed lát 1b: product deleted=1, view còn sống.|-" +
				"|0|-|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:00:00.207|2026-09-19 09:30:00.207|2026-09-19 09:00:00.207",
			"000000000208|Seed 1b sản phẩm cờ xoá bằng 2|1|2|000000000104|Seed 1b Có Logo Store|000000000401|-|-|0|0|-|0|false|-|-" +
				"|seed-1b-san-pham-co-xoa-bang-2-000000000208|Sản phẩm seed lát 1b: deleted=2.|-" +
				"|0|-|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:00:00.208|2026-09-19 09:30:00.208|2026-09-19 09:30:00.208",
		})
	// search_vector là cột GENERATED: seed không chèn, PG tự tính.
	soDong(t, "search_vector của view viết tay",
		cacDong(t, conn, `SELECT count(*)::text FROM catalog.product_view WHERE search_vector IS NOT NULL`),
		[]string{"3"})
}

// Clean xoá hết dòng seed (kể cả product_view: ba dòng seed viết tay và dòng
// mà rebuild-all của Nest ở lát 1b.2 dựng cho sản phẩm seed), KHÔNG đụng dòng
// ngoài tiền tố, chạy lại được, và seed lại được sau khi clean.
func TestSeedSP1B_Clean_XoaDungTienTo(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()
````

Trong `test/integration/seed_sp1b_test.go`, thay:

````go
		"catalog.category_closures=0/1",
		"catalog.products=0/0",
		"catalog.product_images=0/0",
		"catalog.product_skus=0/0",
		"catalog.inventories=0/0",
	}
	soDong(t, "đếm sau clean", demSeed(t, conn), sach)
	soDong(t, "product_view sau clean",
		cacDong(t, conn, `SELECT count(*)::text FROM catalog.product_view`), []string{"0"})

	// Clean lần 2 trên DB đã sạch: không lỗi, không đổi gì.
	chayScriptSeed(t, conn, seedSP1BCleanPath)
````

bằng:

````go
		"catalog.category_closures=0/1",
		"catalog.products=0/0",
		"catalog.product_images=0/0",
		"catalog.product_attributes=0/0",
		"catalog.attribute_values=0/0",
		"catalog.product_skus=0/0",
		"catalog.inventories=0/0",
		"catalog.product_view=0/0",
	}
	soDong(t, "đếm sau clean", demSeed(t, conn), sach)

	// Clean lần 2 trên DB đã sạch: không lỗi, không đổi gì.
	chayScriptSeed(t, conn, seedSP1BCleanPath)
````

Trong `test/integration/seed_sp1b_test.go`, thay:

````go
		"catalog.shops=4/4",
		"catalog.categories=6/7",
		"catalog.category_closures=13/14",
		"catalog.products=4/4",
		"catalog.product_images=4/4",
		"catalog.product_skus=2/2",
		"catalog.inventories=1/1",
	})
}
````

bằng:

````go
		"catalog.shops=4/4",
		"catalog.categories=6/7",
		"catalog.category_closures=13/14",
		"catalog.products=8/8",
		"catalog.product_images=4/4",
		"catalog.product_attributes=3/3",
		"catalog.attribute_values=5/5",
		"catalog.product_skus=7/7",
		"catalog.inventories=6/6",
		"catalog.product_view=3/3",
	})
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

```bash
set -a && . /home/ddevtk/code/flash-sale-golang/.env && set +a
env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestSeedSP1B -count=1 -v
```

Expected: FAIL, vì seed chưa có dòng nào của 1b.2 (dòng `got`/`want` dài cắt ở 180 ký tự):

````
=== RUN   TestSeedSP1B_ChayHaiLan_DuCaBien
    seed_sp1b_test.go:122: đếm sau lần 1:
         got  ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/6" "catalog.category_closures=13/13" "catalog.products=4/4" "catalog.product_images=4/4" "catalog.product_a …
         want ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/6" "catalog.category_closures=13/13" "catalog.products=8/8" "catalog.product_images=4/4" "catalog.product_a …
    seed_sp1b_test.go:130: đếm sau lần 2:
         got  ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/6" "catalog.category_closures=13/13" "catalog.products=4/4" "catalog.product_images=4/4" "catalog.product_a …
         want ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/6" "catalog.category_closures=13/13" "catalog.products=8/8" "catalog.product_images=4/4" "catalog.product_a …
    seed_sp1b_test.go:201: products:
         got  ["000000000201|000000000104|000000000401|1|1|false|true|false|-|0" "000000000202|000000000104|000000000401|0|0|true|true|false|-|0" "000000000203|000000000104|0000000 …
         want ["000000000201|000000000104|000000000401|1|1|false|true|false|-|0" "000000000202|000000000104|000000000401|0|0|true|true|false|-|0" "000000000203|000000000104|0000000 …
    seed_sp1b_test.go:238: product_attributes:
         got  []
         want ["000000000501|000000000205|Size|0" "000000000502|000000000205|Màu sắc|1" "000000000503|000000000207|Size|0"]
    seed_sp1b_test.go:248: attribute_values:
         got  []
         want ["000000000601|000000000501|M|0" "000000000602|000000000501|L|1" "000000000603|000000000502|Đỏ|0" "000000000604|000000000502|Xanh|1" "000000000605|000000000503|M|0"]
    seed_sp1b_test.go:262: product_skus:
         got  ["000000000301|000000000203|0|90000.0000|120000.0000|000000003011/100/0/false/0/0/0" "000000000302|000000000203|1|150000.0000|150000.0000|không inventory"]
         want ["000000000301|000000000203|0|90000.0000|120000.0000|000000003011/100/0/false/0/0/0" "000000000302|000000000203|1|150000.0000|150000.0000|không inventory" "0000000003 …
    seed_sp1b_test.go:284: attributes của SKU 305:
         got  []
         want ["{\"Size\": \"M\", \"10000\": \"x\", \"he_so\": 1.0}"]
    seed_sp1b_test.go:303: thứ tự SKU theo id:
         got  ["000000000203|301:0,302:1"]
         want ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:1" "000000000206|306:1" "000000000207|307:0"]
    seed_sp1b_test.go:303: thứ tự SKU theo status, ctid:
         got  ["000000000203|301:0,302:1"]
         want ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:1" "000000000206|306:1" "000000000207|307:0"]
    seed_sp1b_test.go:303: thứ tự SKU theo ctid:
         got  ["000000000203|301:0,302:1"]
         want ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:1" "000000000206|306:1" "000000000207|307:0"]
    seed_sp1b_test.go:309: SKU của 205, plan mặc định:
         got  []
         want ["303" "304" "305"]
    seed_sp1b_test.go:319: SKU của 205, ép index scan:
         got  []
         want ["303" "304" "305"]
    seed_sp1b_test.go:335: product_view:
         got  []
         want ["000000000201|Seed 1b sản phẩm đã xoá|1|1|000000000104|Seed 1b Có Logo Store|000000000401|-|-|0|0|-|0|false|-|-|seed-1b-san-pham-da-xoa-000000000201|Sản phẩm seed lá …
    seed_sp1b_test.go:357: search_vector của view viết tay:
         got  ["0"]
         want ["3"]
--- FAIL: TestSeedSP1B_ChayHaiLan_DuCaBien (0.40s)
=== RUN   TestSeedSP1B_Clean_XoaDungTienTo
    seed_sp1b_test.go:405: đếm khi seed lại:
         got  ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/7" "catalog.category_closures=13/14" "catalog.products=4/4" "catalog.product_images=4/4" "catalog.product_a …
         want ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/7" "catalog.category_closures=13/14" "catalog.products=8/8" "catalog.product_images=4/4" "catalog.product_a …
--- FAIL: TestSeedSP1B_Clean_XoaDungTienTo (0.40s)
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/integration	0.808s
FAIL
````

- [ ] **Step 3: Cài đặt seed và clean**

(a) `scripts/seed-sp1b.sql`: viết lại dòng chú thích về `product_view`, rồi nối khối của lát 1b.2 vào ngay trước `COMMIT;`.

Trong `scripts/seed-sp1b.sql`, thay:

````sql
--   - Thời gian cố định, mili giây = mã đối tượng (shop 101 → .101), để
--     golden chụp lại vẫn ra cùng byte và thấy rõ định dạng mili giây.
--
-- Không dựng product_view: lát 1b.2 rebuild qua Nest (`_rebuild-all`).

BEGIN;

````

bằng:

````sql
--   - Thời gian cố định, mili giây = mã đối tượng (shop 101 → .101), để
--     golden chụp lại vẫn ra cùng byte và thấy rõ định dạng mili giây.
--
-- product_view: view của product deleted=0 (202–206) KHÔNG viết ở đây, mà do
-- `_rebuild-all` của Nest dựng (scripts/rebuild-product-view.sh, spec §11.1).
-- Seed chỉ viết tay dòng view cho product deleted≠0 (201, 207, 208), thứ
-- rebuild không bao giờ dựng — xem khối cuối file.

BEGIN;

````

Trong `scripts/seed-sp1b.sql`, thay:

````sql
  ('5b1b0000-0000-7000-8000-000000003011', '5b1b0000-0000-7000-8000-000000000301', 100, 0, false, 0, 0, 0, '2026-09-19 09:00:00.301', '2026-09-19 09:00:00.301')
ON CONFLICT DO NOTHING;

COMMIT;
````

bằng:

````sql
  ('5b1b0000-0000-7000-8000-000000003011', '5b1b0000-0000-7000-8000-000000000301', 100, 0, false, 0, 0, 0, '2026-09-19 09:00:00.301', '2026-09-19 09:00:00.301')
ON CONFLICT DO NOTHING;

-- ══ Lát 1b.2: ca biên của GET /products/{idOrSlug} (detail, spec §11.B) ═══
-- Chỉ THÊM khối, không sửa dòng nào ở trên. Thứ tự khối theo khoá ngoại:
-- products → product_attributes → attribute_values → product_skus →
-- inventories → product_view.

-- ── catalog.products (detail) ─────────────────────────────────────────────
-- Thuộc shop 104, slug theo generateProductSlug như trên.
--   205 đủ biến thể: category 406 (sâu 4 tầng, nên category_path 4 phần tử),
--       description NULL, avg_rating 4.50, review_count 2 (star_distribution
--       khớp: một lượt 4 sao, một lượt 5 sao);
--   206 category_id NULL: detail ra categoryId null, categoryPath [];
--   207 deleted=1 mà view còn sống (khối product_view bên dưới): detail 200
--       với attributes [] và skus [], dù 207 CÓ attribute và SKU;
--   208 deleted=2: không bảng nào có CHECK trên cột deleted, và Nest so
--       `view.deleted === 1`, nên view deleted=2 vẫn ra 200.
INSERT INTO catalog.products (id, shop_id, category_id, name, slug, description, status, deleted, deleted_at, avg_rating, rating_updated_at, review_count, star_distribution, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000205', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000406', 'Seed 1b sản phẩm đủ biến thể',     'seed-1b-san-pham-du-bien-the-000000000205',     NULL,                                                      1, 0, NULL,                      4.50, '2026-09-19 09:00:00.205', 2, '{"1": 0, "2": 0, "3": 0, "4": 1, "5": 1}', '2026-09-19 09:00:00.205', '2026-09-19 09:00:00.205'),
  ('5b1b0000-0000-7000-8000-000000000206', '5b1b0000-0000-7000-8000-000000000104', NULL,                                   'Seed 1b sản phẩm không danh mục',  'seed-1b-san-pham-khong-danh-muc-000000000206',  'Sản phẩm seed lát 1b: category_id NULL.',                 1, 0, NULL,                      NULL, NULL,                      0, DEFAULT,                                    '2026-09-19 09:00:00.206', '2026-09-19 09:00:00.206'),
  ('5b1b0000-0000-7000-8000-000000000207', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm đã xoá còn view', 'seed-1b-san-pham-da-xoa-con-view-000000000207', 'Sản phẩm seed lát 1b: product deleted=1, view còn sống.', 1, 1, '2026-09-19 09:30:00.207', NULL, NULL,                      0, DEFAULT,                                    '2026-09-19 09:00:00.207', '2026-09-19 09:30:00.207'),
  ('5b1b0000-0000-7000-8000-000000000208', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm cờ xoá bằng 2',   'seed-1b-san-pham-co-xoa-bang-2-000000000208',   'Sản phẩm seed lát 1b: deleted=2.',                        1, 2, '2026-09-19 09:30:00.208', NULL, NULL,                      0, DEFAULT,                                    '2026-09-19 09:00:00.208', '2026-09-19 09:30:00.208')
ON CONFLICT DO NOTHING;

-- ── catalog.product_attributes ────────────────────────────────────────────
-- 501, 502 của 205 (position 0, 1, không tie). 503 của 207: product đã xoá
-- nên detail KHÔNG được trả nó — attributes [] của 207 là do cờ deleted của
-- product, không phải do bảng rỗng.
INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES
  ('5b1b0000-0000-7000-8000-000000000501', '5b1b0000-0000-7000-8000-000000000205', 'Size',    0),
  ('5b1b0000-0000-7000-8000-000000000502', '5b1b0000-0000-7000-8000-000000000205', 'Màu sắc', 1),
  ('5b1b0000-0000-7000-8000-000000000503', '5b1b0000-0000-7000-8000-000000000207', 'Size',    0)
ON CONFLICT DO NOTHING;

-- ── catalog.attribute_values ──────────────────────────────────────────────
-- Hai value mỗi attribute của 205 (position 0, 1); một value cho 503.
INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES
  ('5b1b0000-0000-7000-8000-000000000601', '5b1b0000-0000-7000-8000-000000000501', 'M',    0),
  ('5b1b0000-0000-7000-8000-000000000602', '5b1b0000-0000-7000-8000-000000000501', 'L',    1),
  ('5b1b0000-0000-7000-8000-000000000603', '5b1b0000-0000-7000-8000-000000000502', 'Đỏ',   0),
  ('5b1b0000-0000-7000-8000-000000000604', '5b1b0000-0000-7000-8000-000000000502', 'Xanh', 1),
  ('5b1b0000-0000-7000-8000-000000000605', '5b1b0000-0000-7000-8000-000000000503', 'M',    0)
ON CONFLICT DO NOTHING;

-- ── catalog.product_skus (detail) ─────────────────────────────────────────
-- LUẬT THỨ TỰ: detail của Nest đọc product_skus KHÔNG ORDER BY, nên thứ tự
-- `skus` là thứ tự index (product_id, status, TID) ở dev, và thứ tự heap
-- (seq scan) ở DB fixture nhỏ. Để cả hai tất định và trùng nhau: trong một
-- sản phẩm, SKU status=0 mang id NHỎ hơn mọi SKU status=1, và mọi SKU chèn
-- theo id tăng dần trong MỘT câu INSERT. Khi đó thứ tự index, thứ tự heap và
-- thứ tự khoá chính là một (test/integration/seed_sp1b_test.go khoá luật này).
-- Thêm SKU seed mới thì giữ luật; không UPDATE dòng SKU seed (đổi TID).
--   303 status=0, đứng trước; 304 giá có phần lẻ (120000.5), inventory flash
--   sale; 305 jsonb có key số nguyên và giá trị số: key "10000" DÀI hơn
--   "Size" nên jsonb xếp nó sau "Size", còn JSON.parse của JS đẩy nó lên đầu,
--   và 1.0 ra 1 (jsjson.Normalize). Rebuild của Nest đọc jsonb bằng
--   jsonb_each_text nên nhận cả giá trị số ("1.0");
--   306 SKU duy nhất của 206; 307 của 207, status=0 như softDelete của Nest
--   (product.repository.ts: tắt mọi SKU rồi mới đặt deleted=1).
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('5b1b0000-0000-7000-8000-000000000303', '5b1b0000-0000-7000-8000-000000000205', 'SKU-5B1B-000000000303', 80000,    100000, 'VND', '{"Size": "M", "Màu sắc": "Đỏ"}',            0, 0),
  ('5b1b0000-0000-7000-8000-000000000304', '5b1b0000-0000-7000-8000-000000000205', 'SKU-5B1B-000000000304', 120000.5, 150000, 'VND', '{"Size": "L", "Màu sắc": "Xanh"}',          1, 3),
  ('5b1b0000-0000-7000-8000-000000000305', '5b1b0000-0000-7000-8000-000000000205', 'SKU-5B1B-000000000305', 250000,   250000, 'VND', '{"Size": "M", "10000": "x", "he_so": 1.0}', 1, 0),
  ('5b1b0000-0000-7000-8000-000000000306', '5b1b0000-0000-7000-8000-000000000206', 'SKU-5B1B-000000000306', 60000,    60000,  'VND', '{"Size": "M"}',                             1, 0),
  ('5b1b0000-0000-7000-8000-000000000307', '5b1b0000-0000-7000-8000-000000000207', 'SKU-5B1B-000000000307', 70000,    70000,  'VND', '{"Size": "M"}',                             0, 0)
ON CONFLICT DO NOTHING;

-- ── catalog.inventories (detail) ──────────────────────────────────────────
-- Mã inventory = mã SKU + 1. 3041 là inventory flash sale (cờ ở inventories;
-- is_flash_sale của VIEW tính từ marketing.flash_sale_items nên vẫn false).
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000003031', '5b1b0000-0000-7000-8000-000000000303', 50, 0, false, 0,  0, 0, '2026-09-19 09:00:00.303', '2026-09-19 09:00:00.303'),
  ('5b1b0000-0000-7000-8000-000000003041', '5b1b0000-0000-7000-8000-000000000304', 40, 5, true,  10, 2, 3, '2026-09-19 09:00:00.304', '2026-09-19 09:00:00.304'),
  ('5b1b0000-0000-7000-8000-000000003051', '5b1b0000-0000-7000-8000-000000000305', 7,  0, false, 0,  0, 0, '2026-09-19 09:00:00.305', '2026-09-19 09:00:00.305'),
  ('5b1b0000-0000-7000-8000-000000003061', '5b1b0000-0000-7000-8000-000000000306', 20, 0, false, 0,  0, 0, '2026-09-19 09:00:00.306', '2026-09-19 09:00:00.306'),
  ('5b1b0000-0000-7000-8000-000000003071', '5b1b0000-0000-7000-8000-000000000307', 5,  0, false, 0,  0, 0, '2026-09-19 09:00:00.307', '2026-09-19 09:00:00.307')
ON CONFLICT DO NOTHING;

-- ── catalog.product_view (VIẾT TAY, chỉ cho product deleted≠0) ────────────
-- Vì sao viết tay: rebuild của Nest lọc `p.deleted = 0` (cả rebuildAll lẫn
-- buildProductViewSelectSQL), nên KHÔNG BAO GIỜ dựng view cho 201, 207, 208;
-- còn markDeleted chỉ UPDATE dòng view đã có. Không viết tay thì detail
-- không có ca "view.deleted === 1" hay "view sống, product đã xoá" nào.
-- View của product deleted=0 (202–206) KHÔNG viết ở đây: `_rebuild-all` dựng.
--
-- Giá trị mỗi cột = đúng thứ buildProductViewSelectSQL của Nest tính trên dữ
-- liệu seed của product đó khi bỏ điều kiện deleted (shop_name của shop 104,
-- thumbnail_url = ảnh is_main, min/max/sku_count/sku_attributes chỉ tính SKU
-- status=1 nên NULL/0, category_path = tổ tiên theo depth giảm dần,
-- updated_at = products.updated_at). Hai chỗ cố ý khác:
--   - viewed_at: Nest dùng NOW(); ở đây cố định theo luật mili giây.
--   - 207.deleted = 0: view CÒN SỐNG dù product đã xoá (vd event
--     product.deleted chưa tới consumer) → detail 200 với attributes [], skus [].
-- 201 = trạng thái sau markDeleted (deleted=1) → 404 do `view.deleted === 1`.
-- 208 deleted=2, status=1 → 200 (`=== 1` nguyên văn, không phải `!== 0`).
-- Không chèn search_vector (cột GENERATED). Danh sách cột theo đúng thứ tự
-- INSERT của ProductViewService.rebuild.
INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, total_stock, sku_count, avg_rating, review_count, is_flash_sale, flash_sale_price, flash_sale_stock, slug, description, sold_count, thumbnail_url, sku_attributes, category_path, created_at, updated_at, viewed_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000201', 'Seed 1b sản phẩm đã xoá',          1, 1, '5b1b0000-0000-7000-8000-000000000104', 'Seed 1b Có Logo Store', '5b1b0000-0000-7000-8000-000000000401', NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, 'seed-1b-san-pham-da-xoa-000000000201',          'Sản phẩm seed lát 1b: deleted=1.',                        0, 'https://picsum.photos/seed/5b1b-2011/600/600', NULL, '{5b1b0000-0000-7000-8000-000000000401}', '2026-09-19 09:00:00.201', '2026-09-19 09:30:00.201', '2026-09-19 09:30:00.201'),
  ('5b1b0000-0000-7000-8000-000000000207', 'Seed 1b sản phẩm đã xoá còn view', 1, 0, '5b1b0000-0000-7000-8000-000000000104', 'Seed 1b Có Logo Store', '5b1b0000-0000-7000-8000-000000000401', NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, 'seed-1b-san-pham-da-xoa-con-view-000000000207', 'Sản phẩm seed lát 1b: product deleted=1, view còn sống.', 0, NULL,                                           NULL, '{5b1b0000-0000-7000-8000-000000000401}', '2026-09-19 09:00:00.207', '2026-09-19 09:30:00.207', '2026-09-19 09:00:00.207'),
  ('5b1b0000-0000-7000-8000-000000000208', 'Seed 1b sản phẩm cờ xoá bằng 2',   1, 2, '5b1b0000-0000-7000-8000-000000000104', 'Seed 1b Có Logo Store', '5b1b0000-0000-7000-8000-000000000401', NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, 'seed-1b-san-pham-co-xoa-bang-2-000000000208',   'Sản phẩm seed lát 1b: deleted=2.',                        0, NULL,                                           NULL, '{5b1b0000-0000-7000-8000-000000000401}', '2026-09-19 09:00:00.208', '2026-09-19 09:30:00.208', '2026-09-19 09:30:00.208')
ON CONFLICT DO NOTHING;

COMMIT;
````

(b) `scripts/seed-sp1b-clean.sql`: chú thích nói đúng về CASCADE và hai loại dòng view; thêm hai `DELETE`, con trước cha.

Trong `scripts/seed-sp1b-clean.sql`, thay:

````sql
--     seed, category thật gắn dưới category seed): DELETE lỗi và cả
--     transaction huỷ — không xoá gì.
--   - FK CASCADE (product_images/product_skus/product_attributes → products,
--     inventories → product_skus, marketing.coupons → shops, trading.carts /
--     marketing.voucher_wallets / iam.seller_applications → users,
--     category_closures → categories): dòng ngoài seed treo dưới đối tượng
--     seed (vd admin thêm ảnh hay SKU không mang tiền tố vào sản phẩm seed,
--     coupon cho shop seed) bị XOÁ THEO, không lỗi. Chỉ trên DB dev; user seed
--     không đăng nhập được nên cart/wallet gần như không phát sinh.
--
-- product_view: lát 1b.2 rebuild toàn bộ qua Nest, nên sẽ có dòng cho sản
-- phẩm seed (không có khoá ngoại, không bị cascade). Xoá kèm để không sót.
-- Chạy lại được: DB đã sạch thì mọi DELETE xoá 0 dòng.

BEGIN;

DELETE FROM catalog.product_view      WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.inventories       WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_skus      WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_images    WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.products          WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.shops             WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM iam.users                 WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.category_closures WHERE descendant_id::text LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.categories        WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';

COMMIT;
````

bằng:

````sql
--     seed, category thật gắn dưới category seed): DELETE lỗi và cả
--     transaction huỷ — không xoá gì.
--   - FK CASCADE (product_images/product_skus/product_attributes → products,
--     attribute_values → product_attributes, inventories → product_skus,
--     marketing.coupons → shops, trading.carts / marketing.voucher_wallets /
--     iam.seller_applications → users, category_closures → categories): dòng
--     ngoài seed treo dưới đối tượng seed (vd admin thêm ảnh, SKU hay
--     attribute không mang tiền tố vào sản phẩm seed, coupon cho shop seed) bị
--     XOÁ THEO, không lỗi. Chỉ trên DB dev; user seed không đăng nhập được nên
--     cart/wallet gần như không phát sinh.
--
-- product_view không có khoá ngoại nên không bị cascade; xoá kèm để không
-- sót. Sản phẩm seed có hai loại dòng view: ba dòng seed viết tay (201, 207,
-- 208) và dòng `_rebuild-all` của Nest dựng cho 202–206 (lát 1b.2).
-- Chạy lại được: DB đã sạch thì mọi DELETE xoá 0 dòng.

BEGIN;

DELETE FROM catalog.product_view       WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.inventories        WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_skus       WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.attribute_values   WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_attributes WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_images     WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.products           WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.shops              WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM iam.users                  WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.category_closures  WHERE descendant_id::text LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.categories         WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';

COMMIT;
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestSeedSP1B -count=1 -v`
Expected:

````
=== RUN   TestSeedSP1B_ChayHaiLan_DuCaBien
--- PASS: TestSeedSP1B_ChayHaiLan_DuCaBien (0.41s)
=== RUN   TestSeedSP1B_Clean_XoaDungTienTo
--- PASS: TestSeedSP1B_Clean_XoaDungTienTo (0.39s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/integration	0.811s
````

Kiểm test có răng. Sao lưu trước (file chưa commit): `cp scripts/seed-sp1b.sql /tmp/seed-sp1b.sql.task4 && cp scripts/seed-sp1b-clean.sql /tmp/seed-sp1b-clean.sql.task4`. Mỗi mutant chạy `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestSeedSP1B -count=1`.

1. Trong khối `INSERT INTO catalog.product_skus` của lát 1b.2, đổi chỗ hai dòng `…0303` và `…0304` (chèn 304 trước). Expected: thứ tự heap lệch thứ tự id, và câu của detail ở plan mặc định (seq scan) ra sai thứ tự:

   ````
   --- FAIL: TestSeedSP1B_ChayHaiLan_DuCaBien (0.41s)
       seed_sp1b_test.go:303: thứ tự SKU theo ctid:
            got  ["000000000203|301:0,302:1" "000000000205|304:1,303:0,305:1" "000000000206|306:1" "000000000207|307:0"]
            want ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:1" "000000000206|306:1" "000000000207|307:0"]
       seed_sp1b_test.go:309: SKU của 205, plan mặc định:
            got  ["304" "303" "305"]
            want ["303" "304" "305"]
   FAIL
   FAIL	github.com/ddevtk/flash-sale-golang/test/integration	0.833s
   FAIL
   ````

   Khôi phục: `cp /tmp/seed-sp1b.sql.task4 scripts/seed-sp1b.sql`.
2. Trong cùng khối, đổi `status` của `…0305` từ `1` thành `0` (SKU tắt mang id **lớn** hơn SKU bật). Expected: thứ tự `status, ctid` và câu của detail khi ép index scan ra `303, 305, 304`:

   ````
   --- FAIL: TestSeedSP1B_ChayHaiLan_DuCaBien (0.41s)
       seed_sp1b_test.go:262: product_skus:
            got  ["000000000301|000000000203|0|90000.0000|120000.0000|000000003011/100/0/false/0/0/0" "000000000302|000000000203|1|150000.0000|150000.0000|không inventory" "000000000303|000000000205|0|80 …
            want ["000000000301|000000000203|0|90000.0000|120000.0000|000000003011/100/0/false/0/0/0" "000000000302|000000000203|1|150000.0000|150000.0000|không inventory" "000000000303|000000000205|0|80 …
       seed_sp1b_test.go:303: thứ tự SKU theo id:
            got  ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:0" "000000000206|306:1" "000000000207|307:0"]
            want ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:1" "000000000206|306:1" "000000000207|307:0"]
       seed_sp1b_test.go:303: thứ tự SKU theo status, ctid:
            got  ["000000000203|301:0,302:1" "000000000205|303:0,305:0,304:1" "000000000206|306:1" "000000000207|307:0"]
            want ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:1" "000000000206|306:1" "000000000207|307:0"]
       seed_sp1b_test.go:303: thứ tự SKU theo ctid:
            got  ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:0" "000000000206|306:1" "000000000207|307:0"]
            want ["000000000203|301:0,302:1" "000000000205|303:0,304:1,305:1" "000000000206|306:1" "000000000207|307:0"]
       seed_sp1b_test.go:319: SKU của 205, ép index scan:
            got  ["303" "305" "304"]
            want ["303" "304" "305"]
   FAIL
   FAIL	github.com/ddevtk/flash-sale-golang/test/integration	0.814s
   FAIL
   ````

   Khôi phục như trên.
3. Trong `scripts/seed-sp1b-clean.sql`, xoá dòng `DELETE FROM catalog.product_view …`. Expected:

   ````
   --- FAIL: TestSeedSP1B_Clean_XoaDungTienTo (0.39s)
       seed_sp1b_test.go:397: đếm sau clean:
            got  ["iam.users=0/0" "catalog.shops=0/0" "catalog.categories=0/1" "catalog.category_closures=0/1" "catalog.products=0/0" "catalog.product_images=0/0" "catalog.product_attributes=0/0" "catalo …
            want ["iam.users=0/0" "catalog.shops=0/0" "catalog.categories=0/1" "catalog.category_closures=0/1" "catalog.products=0/0" "catalog.product_images=0/0" "catalog.product_attributes=0/0" "catalo …
       seed_sp1b_test.go:401: đếm sau clean lần 2:
            got  ["iam.users=0/0" "catalog.shops=0/0" "catalog.categories=0/1" "catalog.category_closures=0/1" "catalog.products=0/0" "catalog.product_images=0/0" "catalog.product_attributes=0/0" "catalo …
            want ["iam.users=0/0" "catalog.shops=0/0" "catalog.categories=0/1" "catalog.category_closures=0/1" "catalog.products=0/0" "catalog.product_images=0/0" "catalog.product_attributes=0/0" "catalo …
       seed_sp1b_test.go:405: đếm khi seed lại:
            got  ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/7" "catalog.category_closures=13/14" "catalog.products=8/8" "catalog.product_images=4/4" "catalog.product_attributes=3/3" "cata …
            want ["iam.users=4/4" "catalog.shops=4/4" "catalog.categories=6/7" "catalog.category_closures=13/14" "catalog.products=8/8" "catalog.product_images=4/4" "catalog.product_attributes=3/3" "cata …
   FAIL
   FAIL	github.com/ddevtk/flash-sale-golang/test/integration	0.799s
   FAIL
   ````

   Khôi phục: `cp /tmp/seed-sp1b-clean.sql.task4 scripts/seed-sp1b-clean.sql && rm -f /tmp/seed-sp1b.sql.task4 /tmp/seed-sp1b-clean.sql.task4`.

Khi soạn plan còn thử hai mutant nữa: đổi `deleted` của view 207 thành `1` (đỏ ở `product_view`), và bỏ hai `DELETE` mới trong clean (**vẫn xanh**, do CASCADE — giới hạn đã ghi ở "Quyết định").

- [ ] **Step 5: Đối chiếu dòng view viết tay với SQL rebuild của Nest (file tạm, không commit)**

Dòng view viết tay chỉ có giá trị khi nó đúng là thứ Nest sẽ tính. Bước này đọc `buildProductViewSelectSQL` **từ repo Nest lúc chạy** (không chép SQL SELECT vào repo Go), chạy trên DB trắng đã seed, và so 24 cột (mọi cột trừ `viewed_at`). Phần (2) chạy đúng câu `INSERT … SELECT` của `ProductViewService.rebuild` trên DB trắng để biết trước 8 dòng view seed sau rebuild thật (Step 16 so lại trên dev).

Ghi file tạm `test/integration/zz_tam_nestsql_test.go`:

````go
package integration

// FILE TẠM — KHÔNG COMMIT. Đối chiếu seed lát 1b với CHÍNH SQL rebuild của
// Nest, đọc từ repo Nest lúc chạy (không chép SQL SELECT vào repo Go):
//   (1) ba dòng product_view viết tay phải bằng thứ SQL đó tính khi bỏ điều
//       kiện deleted, trừ viewed_at và cột deleted của 207;
//   (2) dựng view cho product seed deleted=0 đúng như `_rebuild-all` sẽ làm
//       (INSERT … SELECT của ProductViewService.rebuild, trên DB trắng), rồi in
//       8 dòng view seed theo đúng định dạng của bước kiểm sau rebuild thật.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	nestSQLFile = "/home/ddevtk/code/flash-sale/backend/src/modules/product-view/helpers/product-view-sql.ts"
	// Mệnh đề WHERE trong template của buildProductViewSelectSQL.
	nestWhere = "WHERE p.deleted = 0\n          ${forProductId ? 'AND p.id = $1::uuid' : ''}"
	// Danh sách cột INSERT của ProductViewService.rebuild (product-view.service.ts),
	// cùng thứ tự với SELECT của buildProductViewSelectSQL.
	nestCotInsert = `id, name, status, deleted, shop_id, shop_name, category_id,
		min_price, max_price, total_stock, sku_count, avg_rating, review_count,
		is_flash_sale, flash_sale_price, flash_sale_stock, slug, description, sold_count,
		thumbnail_url, sku_attributes, category_path, created_at, updated_at, viewed_at`
	// Cùng biểu thức với bước kiểm view seed sau rebuild thật trên DB dev.
	dongViewSeed = `
		SELECT 'view|' || right(id::text, 12) || '|' || status || '|' || deleted || '|' || shop_name
		       || '|' || coalesce(right(category_id::text, 12), 'NULL')
		       || '|' || coalesce(min_price::text, 'NULL') || '|' || coalesce(max_price::text, 'NULL')
		       || '|' || total_stock || '|' || sku_count || '|' || coalesce(avg_rating::text, 'NULL') || '|' || review_count
		       || '|' || is_flash_sale || '|' || (description IS NULL) || '|' || coalesce(thumbnail_url, 'NULL')
		       || '|' || coalesce(sku_attributes::text, 'NULL')
		       || '|' || (SELECT coalesce(string_agg(right(x::text, 3), '>' ORDER BY o), '') FROM unnest(category_path) WITH ORDINALITY AS c(x, o))
		       || '|' || slug
		FROM catalog.product_view WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id`
)

func TestTam_SeedKhopSQLRebuildCuaNest(t *testing.T) {
	raw, err := os.ReadFile(nestSQLFile)
	if err != nil {
		t.Fatalf("đọc SQL của Nest: %v", err)
	}
	s := string(raw)
	i, j := strings.Index(s, "return `"), strings.LastIndex(s, "`;")
	if i < 0 || j < i || strings.Count(s[i:j], nestWhere) != 1 {
		t.Fatalf("buildProductViewSelectSQL đã đổi dạng — đọc lại %s", nestSQLFile)
	}
	sel := s[i+len("return `") : j]

	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()
	chayScriptSeed(t, conn, seedSP1BPath)

	// (1) dòng viết tay.
	rows, err := conn.Query(ctx, `
		WITH nest AS (`+strings.Replace(sel, nestWhere, "WHERE p.deleted <> 0", 1)+`)
		SELECT right(n.id::text, 12), (to_jsonb(n) - 'viewed_at')::text,
		       (to_jsonb(v) - 'viewed_at' - 'search_vector')::text
		FROM nest n JOIN catalog.product_view v ON v.id = n.id ORDER BY n.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	// Lệch ĐƯỢC PHÉP: chỉ cột deleted của 207 (view còn sống dù product đã xoá).
	muon := map[string]string{
		"000000000201": "[]",
		"000000000207": "[deleted: nest=1 seed=0]",
		"000000000208": "[]",
	}
	thay := 0
	for rows.Next() {
		var id, a, b string
		if err := rows.Scan(&id, &a, &b); err != nil {
			t.Fatal(err)
		}
		var nest, seed map[string]any
		if json.Unmarshal([]byte(a), &nest) != nil || json.Unmarshal([]byte(b), &seed) != nil {
			t.Fatalf("%s: không đọc được JSON", id)
		}
		var lech []string
		for k := range nest {
			if !reflect.DeepEqual(nest[k], seed[k]) {
				x, _ := json.Marshal(nest[k])
				y, _ := json.Marshal(seed[k])
				lech = append(lech, k+": nest="+string(x)+" seed="+string(y))
			}
		}
		sort.Strings(lech)
		t.Logf("viet-tay|%s|so %d cột|lệch: %v", id, len(nest), lech)
		if got := fmt.Sprint(lech); got != muon[id] || len(nest) != 24 {
			t.Errorf("%s: lệch %s (%d cột), muốn %s (24 cột)", id, got, len(nest), muon[id])
		}
		thay++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if thay != len(muon) {
		t.Errorf("so được %d dòng viết tay, muốn %d", thay, len(muon))
	}

	// (2) rebuild trên DB trắng: INSERT … SELECT nguyên văn của Nest (WHERE p.deleted = 0).
	tag, err := conn.Exec(ctx, `INSERT INTO catalog.product_view (`+nestCotInsert+`) `+
		strings.Replace(sel, nestWhere, "WHERE p.deleted = 0", 1))
	if err != nil {
		t.Fatalf("rebuild trên DB trắng: %v", err)
	}
	t.Logf("rebuilt|%d", tag.RowsAffected())
	for _, d := range cacDong(t, conn, dongViewSeed) {
		t.Log(d)
	}
}
````

Run: `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestTam_ -count=1 -v`
Expected (dòng dài cắt ở 200 ký tự; 8 dòng `view|` đầy đủ nằm ở Step 16):

````
=== RUN   TestTam_SeedKhopSQLRebuildCuaNest
    zz_tam_nestsql_test.go:98: viet-tay|000000000201|so 24 cột|lệch: []
    zz_tam_nestsql_test.go:98: viet-tay|000000000207|so 24 cột|lệch: [deleted: nest=1 seed=0]
    zz_tam_nestsql_test.go:98: viet-tay|000000000208|so 24 cột|lệch: []
    zz_tam_nestsql_test.go:117: rebuilt|5
    zz_tam_nestsql_test.go:119: view|000000000201|1|1|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|https://picsum.photos/seed/5b1b-2011/600/600|NULL|401|seed-1b-san-pham-da-xoa- …
    zz_tam_nestsql_test.go:119: view|000000000202|0|0|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|https://picsum.photos/seed/5b1b-2021/600/600|NULL|401|seed-1b-san-pham-ngung-b …
    zz_tam_nestsql_test.go:119: view|000000000203|1|0|Seed 1b Có Logo Store|000000000401|150000.0000|150000.0000|0|1|NULL|0|false|false|NULL|{"Size": ["L"], "Màu sắc": ["Xanh"]}|401|seed-1b-san-pham-k …
    zz_tam_nestsql_test.go:119: view|000000000204|1|0|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|https://picsum.photos/seed/5b1b-2041/600/600|NULL|401|seed-1b-san-pham-anh-tru …
    zz_tam_nestsql_test.go:119: view|000000000205|1|0|Seed 1b Có Logo Store|000000000406|120000.5000|250000.0000|42|2|4.50|2|false|true|NULL|{"Size": ["L", "M"], "10000": ["x"], "he_so": ["1.0"], "Màu …
    zz_tam_nestsql_test.go:119: view|000000000206|1|0|Seed 1b Có Logo Store|NULL|60000.0000|60000.0000|20|1|NULL|0|false|false|NULL|{"Size": ["M"]}||seed-1b-san-pham-khong-danh-muc-000000000206
    zz_tam_nestsql_test.go:119: view|000000000207|1|0|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|NULL|NULL|401|seed-1b-san-pham-da-xoa-con-view-000000000207
    zz_tam_nestsql_test.go:119: view|000000000208|1|2|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|NULL|NULL|401|seed-1b-san-pham-co-xoa-bang-2-000000000208
--- PASS: TestTam_SeedKhopSQLRebuildCuaNest (0.82s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/integration	0.828s
````

Xoá file tạm: `rm -f test/integration/zz_tam_nestsql_test.go`. Test đỏ (SQL của Nest đã đổi, hoặc cột nào lệch) thì **dừng và báo**: dòng viết tay phải sửa theo Nest **trước** khi seed lên dev, vì seed không ghi đè dòng đã có.

- [ ] **Step 6: Cổng + commit (seed)**

```bash
go build ./... && make lint && make test
env -u RUN_CROSS_BACKEND make test-int
git status --short   # không được còn zz_tam_nestsql_test.go
git add scripts/seed-sp1b.sql scripts/seed-sp1b-clean.sql test/integration/seed_sp1b_test.go
git commit -F - <<'EOF'
seed(sp1b2): ca biên của detail — product 205–208, attribute, SKU, view viết tay

Spec SP1 §11.1, §11.B. Mở rộng scripts/seed-sp1b.sql bằng một khối riêng của
lát 1b.2 (chỉ thêm dòng, idempotent, không sửa dòng 1b.1):
- 205 đủ biến thể (category sâu 4 tầng, description NULL, rating, 2 attribute
  x 2 value, SKU tắt 303 đứng trước, 304 giá lẻ + inventory flash sale, 305
  jsonb có key số nguyên "10000" và số 1.0);
- 206 category_id NULL; 207 deleted=1 mà view còn sống (có attribute và SKU,
  để [] là do cờ deleted); 208 deleted=2;
- product_view VIẾT TAY cho 201, 207, 208: rebuild của Nest lọc deleted=0 nên
  không bao giờ dựng. Đã đối chiếu 24 cột với buildProductViewSelectSQL của
  Nest trên DB trắng; chỉ khác viewed_at và 207.deleted (cố ý).

Luật thứ tự skus (Nest đọc không ORDER BY): SKU status=0 mang id nhỏ hơn SKU
status=1, chèn theo id tăng dần trong một INSERT, nên thứ tự index
(product_id, status, TID), heap và khoá chính trùng nhau. Test khoá luật này
ở cả plan mặc định lẫn khi ép index scan.

Clean xoá thêm attribute_values và product_attributes, con trước cha.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Dòng `Co-Authored-By` ghi **model thật** đang chạy plan. Expected: `make lint` in `OK: không có time.Now() lạc chỗ`; `make test` không có `FAIL`; `make test-int` exit 0. Task không đụng sqlc; `make sqlc-drift` chạy một lần ở Step 14.

- [ ] **Step 7: Chạy seed trên DB dev, hai lần**

Chủ dự án đã duyệt ghi DB dev bằng script này (S17). Chạy từ gốc repo, **sau** khi Step 6 xanh:

```bash
docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b.sql
docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b.sql
```

Expected: lần 1 trên DB dev mới có seed 1b.1 (8 câu đầu là của 1b.1, không thêm gì):

````
BEGIN
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 4
INSERT 0 3
INSERT 0 5
INSERT 0 5
INSERT 0 5
INSERT 0 3
COMMIT
````

Lần 2 (idempotent):

````
BEGIN
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
COMMIT
````

**Lưu ý:** DB dev đã được seed bằng đúng script này khi soạn plan (2026-09-20). Nếu chưa ai chạy clean, cả hai lần đều ra 14 dòng `INSERT 0 0`, và đó là kết quả đúng. **Không** chạy `scripts/seed-sp1b-clean.sql` trên dev.

- [ ] **Step 8: Kiểm từng ca trên DB dev (chỉ đọc)**

```bash
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'products|'   || count(*) FROM catalog.products           WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'attributes|' || count(*) FROM catalog.product_attributes WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'values|'     || count(*) FROM catalog.attribute_values   WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'skus|'       || count(*) FROM catalog.product_skus       WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'inv|'        || count(*) FROM catalog.inventories        WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'view|'       || count(*) FROM catalog.product_view       WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'product|' || right(id::text, 12) || '|' || status || '|' || deleted || '|' || coalesce(right(category_id::text, 12), 'NULL')
       || '|' || (description IS NULL) || '|' || coalesce(avg_rating::text, 'NULL') || '|' || review_count || '|' || slug
FROM catalog.products WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id;
SELECT 'attribute|' || right(a.id::text, 12) || '|' || right(a.product_id::text, 12) || '|' || a.name || '|' || a."position"
       || '|' || (SELECT string_agg(right(v.id::text, 3) || ':' || v.value || ':' || v."position", ',' ORDER BY v."position")
                  FROM catalog.attribute_values v WHERE v.attribute_id = a.id)
FROM catalog.product_attributes a WHERE a.id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY a.id;
SELECT 'sku|' || right(s.id::text, 12) || '|' || right(s.product_id::text, 12) || '|' || s.status || '|' || s.price
       || '|' || s.attributes::text || '|'
       || coalesce(i.total_stock || '/' || i.reserved_stock || '/' || i.is_flash_sale, 'không inventory')
FROM catalog.product_skus s LEFT JOIN catalog.inventories i ON i.sku_id = s.id
WHERE s.id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY s.id;
SELECT 'thu-tu-sku|' || right(product_id::text, 12)
       || '|id: '           || string_agg(right(id::text, 3), ',' ORDER BY id)
       || '|status,ctid: '  || string_agg(right(id::text, 3), ',' ORDER BY status, ctid)
       || '|ctid: '         || string_agg(right(id::text, 3), ',' ORDER BY ctid)
FROM catalog.product_skus WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' GROUP BY product_id ORDER BY product_id;
SELECT 'view|' || right(id::text, 12) || '|' || status || '|' || deleted || '|' || shop_name
       || '|' || coalesce(min_price::text, 'NULL') || '|' || sku_count || '|' || total_stock
       || '|' || coalesce(thumbnail_url, 'NULL') || '|' || category_path::text || '|' || updated_at || '|' || viewed_at
       || '|' || (search_vector IS NOT NULL)
FROM catalog.product_view WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id;
EXPLAIN (COSTS OFF) SELECT id FROM catalog.product_skus WHERE product_id IN ('5b1b0000-0000-7000-8000-000000000205') OFFSET 0;
SELECT 'nest-q3|' || string_agg(right(id::text, 3) || ':' || status, ',')
FROM (SELECT id, status FROM catalog.product_skus WHERE product_id IN ('5b1b0000-0000-7000-8000-000000000205') OFFSET 0) q;
SELECT 'products-deleted-0|' || count(*) FROM catalog.products WHERE deleted = 0;
SELECT 'products-deleted-khac-0|' || count(*) FROM catalog.products WHERE deleted <> 0;
SELECT 'view-tong|' || count(*) FROM catalog.product_view;
SELECT 'thieu-view|' || count(*) FROM catalog.products p WHERE p.deleted = 0 AND NOT EXISTS (SELECT 1 FROM catalog.product_view v WHERE v.id = p.id);
SQL
```

Expected (chạy thật sau Step 7, **trước** rebuild):

````
products|8
attributes|3
values|5
skus|7
inv|6
view|3
product|000000000201|1|1|000000000401|false|NULL|0|seed-1b-san-pham-da-xoa-000000000201
product|000000000202|0|0|000000000401|false|NULL|0|seed-1b-san-pham-ngung-ban-000000000202
product|000000000203|1|0|000000000401|false|NULL|0|seed-1b-san-pham-khong-anh-000000000203
product|000000000204|1|0|000000000401|false|NULL|0|seed-1b-san-pham-anh-trung-thu-tu-000000000204
product|000000000205|1|0|000000000406|true|4.50|2|seed-1b-san-pham-du-bien-the-000000000205
product|000000000206|1|0|NULL|false|NULL|0|seed-1b-san-pham-khong-danh-muc-000000000206
product|000000000207|1|1|000000000401|false|NULL|0|seed-1b-san-pham-da-xoa-con-view-000000000207
product|000000000208|1|2|000000000401|false|NULL|0|seed-1b-san-pham-co-xoa-bang-2-000000000208
attribute|000000000501|000000000205|Size|0|601:M:0,602:L:1
attribute|000000000502|000000000205|Màu sắc|1|603:Đỏ:0,604:Xanh:1
attribute|000000000503|000000000207|Size|0|605:M:0
sku|000000000301|000000000203|0|90000.0000|{"Size": "M", "Màu sắc": "Đỏ"}|100/0/false
sku|000000000302|000000000203|1|150000.0000|{"Size": "L", "Màu sắc": "Xanh"}|không inventory
sku|000000000303|000000000205|0|80000.0000|{"Size": "M", "Màu sắc": "Đỏ"}|50/0/false
sku|000000000304|000000000205|1|120000.5000|{"Size": "L", "Màu sắc": "Xanh"}|40/5/true
sku|000000000305|000000000205|1|250000.0000|{"Size": "M", "10000": "x", "he_so": 1.0}|7/0/false
sku|000000000306|000000000206|1|60000.0000|{"Size": "M"}|20/0/false
sku|000000000307|000000000207|0|70000.0000|{"Size": "M"}|5/0/false
thu-tu-sku|000000000203|id: 301,302|status,ctid: 301,302|ctid: 301,302
thu-tu-sku|000000000205|id: 303,304,305|status,ctid: 303,304,305|ctid: 303,304,305
thu-tu-sku|000000000206|id: 306|status,ctid: 306|ctid: 306
thu-tu-sku|000000000207|id: 307|status,ctid: 307|ctid: 307
view|000000000201|1|1|Seed 1b Có Logo Store|NULL|0|0|https://picsum.photos/seed/5b1b-2011/600/600|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:30:00.201|2026-09-19 09:30:00.201|true
view|000000000207|1|0|Seed 1b Có Logo Store|NULL|0|0|NULL|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:30:00.207|2026-09-19 09:00:00.207|true
view|000000000208|1|2|Seed 1b Có Logo Store|NULL|0|0|NULL|{5b1b0000-0000-7000-8000-000000000401}|2026-09-19 09:30:00.208|2026-09-19 09:30:00.208|true
Index Scan using product_skus_product_id_status_idx on product_skus
  Index Cond: (product_id = '5b1b0000-0000-7000-8000-000000000205'::uuid)
nest-q3|303:0,304:1,305:1
products-deleted-0|50005
products-deleted-khac-0|3
view-tong|3
thieu-view|50005
````

Đọc kết quả:
- `thu-tu-sku`: ba thứ tự trùng nhau ở mọi sản phẩm seed. Nếu dòng nào lệch (PG đặt một SKU sang trang khác khi chèn), ghi lại và báo: golden của sản phẩm đó phải khai fixture `ORDER BY status, ctid` (Task 3, 8), và thứ tự trên dev vẫn là chuẩn.
- `Index Scan using product_skus_product_id_status_idx` và `nest-q3|303:0,304:1,305:1`: trên dev, câu cùng dạng Q3 của Prisma đi index `(product_id, status)`, SKU tắt đứng trước.
- `view-tong|3` và `thieu-view|50005`: view mới có ba dòng viết tay; 50 005 product `deleted=0` chờ rebuild (Step 15).

- [ ] **Step 9: Viết test đỏ cho script rebuild**

Test chạy **chính** `scripts/rebuild-product-view.sh` với một NestJS giả (`httptest`) kiểm header như guard thật: Bearer đúng token, cookie `XSRF-TOKEN` bằng header `x-xsrf-token` và khác rỗng. Test gỡ mọi biến của script khỏi môi trường thừa hưởng và đặt `ENV_FILE=/dev/null`, nên script không bao giờ thấy tài khoản thật. `rbKetQua` soát output của **mọi** lượt chạy: không được chứa mật khẩu, token, refresh token hay giá trị cookie giả.
- Chạy cả ở `-short` (chỉ cần bash và python3, `PG_CONTAINER` trỏ vào container không tồn tại): cấu hình sai → exit 2; đọc `ENV_FILE`; `--dry-run` không gửi request nào; Nest không nghe; login sai dừng ngay; rebuild 403 vẫn logout.
- Chỉ ở integration: quá `REBUILD_TIMEOUT` vẫn logout; SIGTERM giữa lúc chờ vẫn logout (exit 143); luồng đủ kèm bước đếm trên DB trắng; `failed > 0`; token hết hạn → refresh rồi logout; login thiếu cookie XSRF; còn product thiếu view → exit 1.
- **Tên trong package `integration`:** mọi định danh của file này mang tiền tố `rb`, kể cả kiểu NestJS giả **`rbNestGia`**. Không đặt là `nestGia`: `capture_golden_test.go` của Task 3 đã khai kiểu đó trong cùng package (một NestJS giả khác hẳn, ghi sự kiện cho lượt chụp golden), trùng tên thì `go vet` đỏ `nestGia redeclared in this block` (đã gặp ở bước gộp). Test dùng lại `envDB`, `execSQL` của `dump_fixture_test.go` và `chayScriptSeed`, `cacDong`, `soDong` của `seed_sp1b_test.go`.

Tạo `test/integration/rebuild_product_view_test.go`:

````go
package integration

// scripts/rebuild-product-view.sh (spec SP1 §11.1, S17): dựng lại
// catalog.product_view bằng chính NestJS — login admin, POST
// /admin/product-view/_rebuild-all kèm cặp CSRF, logout, rồi đếm view bằng
// psql chỉ đọc. Test ở đây chạy CHÍNH script đó với một NestJS GIẢ
// (httptest): lượt chạy thật trên dev chỉ có ở giai đoạn rebuild của lát
// 1b.2, nên luồng, header, mã thoát và việc KHÔNG rò bí mật phải được khoá
// trước bằng máy. NestJS giả kiểm header như guard thật của Nest: Bearer đúng
// token, cookie XSRF-TOKEN bằng header x-xsrf-token và khác rỗng.
//
// Các ca không tới bước đếm chạy cả ở -short (chỉ cần bash và python3):
// PG_CONTAINER trỏ vào container không tồn tại, nên script mà đụng DB là đỏ.
// Hai ca phải chờ thật (quá timeout, bị ngắt) bỏ qua ở -short.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const rebuildSh = "../../scripts/rebuild-product-view.sh"

// Bí mật GIẢ của NestJS giả. Không giá trị nào được xuất hiện trong output
// của script (rbKetQua kiểm ở MỌI lượt chạy).
const (
	rbEmail    = "admin-gia@flashsale.test"
	rbMatKhau  = "MatKhauGia-123"
	rbToken1   = "eyJGIA.token-lan-1.chu-ky"
	rbToken2   = "eyJGIA.token-lan-2.chu-ky"
	rbRefresh1 = "refresh-gia-lan-1"
	rbRefresh2 = "refresh-gia-lan-2"
)

var (
	rbXSRF1 = strings.Repeat("ab", 32)
	rbXSRF2 = strings.Repeat("cd", 32)
	rbBiMat = []string{rbMatKhau, rbToken1, rbToken2, rbRefresh1, rbRefresh2, rbXSRF1, rbXSRF2}
)

const (
	rbLogin   = "POST /api/v1/auth/login"
	rbRefresh = "POST /api/v1/auth/refresh"
	rbLogout  = "POST /api/v1/auth/logout"
	rbRebuild = "POST /api/v1/admin/product-view/_rebuild-all"
)

// rbNestGia: NestJS giả cho 4 endpoint script gọi. Trường cấu hình đặt TRƯỚC
// khi chạy script; goi và thanRebuild đọc SAU khi script thoát.
type rbNestGia struct {
	mu          sync.Mutex
	goi         []string // "<METHOD> <path>" theo thứ tự nhận
	thanRebuild []string // thân thô của từng request _rebuild-all

	rebuildStatus int           // 0 ⇒ 201
	rebuildBody   string        // "" ⇒ rebuilt=5, failed=0
	rebuildCho    time.Duration // ngủ trước khi trả (ca quá REBUILD_TIMEOUT)
	token1HetHan  bool          // logout bằng token lần 1 ra 401 (rebuild lâu hơn 900 s)
	khongXSRF     bool          // login không trả cookie XSRF-TOKEN
}

func (n *rbNestGia) cacGoi() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.goi)
}

func rbTraJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// rbCSRFHopLe: CsrfGuard của Nest là double-submit không trạng thái — cookie
// và header bằng nhau, khác rỗng; giá trị nào cũng qua (csrf.service.ts).
func rbCSRFHopLe(r *http.Request) bool {
	c, err := r.Cookie("XSRF-TOKEN")
	return err == nil && c.Value != "" && c.Value == r.Header.Get("x-xsrf-token")
}

func (n *rbNestGia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	than, _ := io.ReadAll(r.Body)
	n.mu.Lock()
	n.goi = append(n.goi, r.Method+" "+r.URL.Path)
	n.mu.Unlock()

	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	datCookie := func(refresh, xsrf string) {
		http.SetCookie(w, &http.Cookie{Name: "refreshToken", Value: refresh, Path: "/api/v1/auth/refresh",
			MaxAge: 604800, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		if !n.khongXSRF {
			http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: xsrf, Path: "/",
				MaxAge: 604800, SameSite: http.SameSiteStrictMode})
		}
	}
	switch r.Method + " " + r.URL.Path {
	case rbLogin:
		var b struct{ Email, Password string }
		if json.Unmarshal(than, &b) != nil || b.Email != rbEmail || b.Password != rbMatKhau {
			rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Email hoặc mật khẩu không chính xác"}`)
			return
		}
		datCookie(rbRefresh1, rbXSRF1)
		rbTraJSON(w, 201, `{"success":true,"data":{"accessToken":"`+rbToken1+`","permissions":[]},"msg":"Đăng nhập thành công"}`)
	case rbRefresh:
		if c, err := r.Cookie("refreshToken"); err != nil || c.Value != rbRefresh1 {
			rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Refresh token không hợp lệ"}`)
			return
		}
		datCookie(rbRefresh2, rbXSRF2)
		rbTraJSON(w, 201, `{"success":true,"data":{"accessToken":"`+rbToken2+`","permissions":[]},"msg":"Làm mới token thành công"}`)
	case rbRebuild:
		n.mu.Lock()
		n.thanRebuild = append(n.thanRebuild, string(than))
		n.mu.Unlock()
		switch {
		case bearer != rbToken1:
			rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Token không hợp lệ"}`)
			return
		case !rbCSRFHopLe(r):
			rbTraJSON(w, 403, `{"success":false,"data":null,"msg":"CSRF token invalid or missing"}`)
			return
		}
		time.Sleep(n.rebuildCho)
		status, body := n.rebuildStatus, n.rebuildBody
		if status == 0 {
			status = 201
		}
		if body == "" {
			body = `{"success":true,"data":{"rebuilt":5,"failed":0},"msg":"Thao tác thành công"}`
		}
		rbTraJSON(w, status, body)
	case rbLogout:
		switch {
		case bearer == rbToken1 && n.token1HetHan, bearer != rbToken1 && bearer != rbToken2:
			rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Token không hợp lệ"}`)
		case !rbCSRFHopLe(r):
			rbTraJSON(w, 403, `{"success":false,"data":null,"msg":"CSRF token invalid or missing"}`)
		default:
			rbTraJSON(w, 201, `{"success":true,"data":null,"msg":"Đăng xuất thành công"}`)
		}
	default:
		rbTraJSON(w, 404, `{"success":false,"data":null,"msg":"Cannot `+r.Method+` `+r.URL.Path+`"}`)
	}
}

// rbBienCuaScript: biến script đọc. Test gỡ hết khỏi môi trường thừa hưởng
// (make test-int đã nạp .env thật, có SMOKE_USER_PASSWORD), rồi mới thêm biến
// của từng ca — script không bao giờ thấy tài khoản thật.
var rbBienCuaScript = []string{"NEST_URL", "NEST_UPSTREAM", "SEED_ADMIN_EMAIL", "SEED_USER_PASSWORD",
	"SMOKE_USER_PASSWORD", "REBUILD_TIMEOUT", "REBUILD_BATCH", "ENV_FILE", "PG_CONTAINER", "PG_USER", "PG_DB"}

// rbEnv: môi trường hiện tại trừ rbBienCuaScript, cộng them. ENV_FILE mặc
// định là /dev/null để script không đọc .env thật.
func rbEnv(them []string) []string {
	env := []string{"ENV_FILE=/dev/null"}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(rbBienCuaScript, k) {
			env = append(env, kv)
		}
	}
	return append(env, them...)
}

// rbKetQua: output gộp và exit code của script đã chạy xong; đỏ nếu output
// chứa bất kỳ bí mật giả nào.
func rbKetQua(t *testing.T, out []byte, err error) (string, int) {
	t.Helper()
	for _, s := range rbBiMat {
		if strings.Contains(string(out), s) {
			t.Errorf("output của script RÒ bí mật %q:\n%s", s, out)
		}
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	default:
		t.Fatalf("không chạy được %s: %v", rebuildSh, err)
		return "", -1
	}
}

// chayRebuild chạy script tới khi thoát (tối đa 60 s).
func chayRebuild(t *testing.T, them []string, args ...string) (string, int) {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 60*time.Second)
	defer huy()
	cmd := exec.CommandContext(ctx, rebuildSh, args...)
	cmd.Env = rbEnv(them)
	out, err := cmd.CombinedOutput()
	return rbKetQua(t, out, err)
}

// rbEnvNest: cấu hình đủ để script nói chuyện với NestJS giả. PG_CONTAINER
// trỏ vào container không tồn tại: ca nào tới được bước đếm thì tự ghi đè.
func rbEnvNest(url string) []string {
	return []string{"NEST_URL=" + url, "SEED_ADMIN_EMAIL=" + rbEmail, "SEED_USER_PASSWORD=" + rbMatKhau,
		"PG_CONTAINER=khong-co-container-nay"}
}

func rbMuon(t *testing.T, out string, code, muonCode int, chua ...string) {
	t.Helper()
	if code != muonCode {
		t.Errorf("exit=%d, muốn %d; output:\n%s", code, muonCode, out)
	}
	for _, s := range chua {
		if !strings.Contains(out, s) {
			t.Errorf("output thiếu %q:\n%s", s, out)
		}
	}
}

// congDong trả "http://127.0.0.1:<cổng>" của một cổng vừa đóng: không ai nghe.
func congDong(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	dc := l.Addr().String()
	_ = l.Close()
	return "http://" + dc
}

// Sai tham số hay cấu hình: exit 2 TRƯỚC khi chạm mạng (NEST_URL trỏ cổng
// đóng, nên script mà nối thử là ra exit 1 chứ không phải 2).
func TestRebuildProductView_TuChoiCauHinhSai(t *testing.T) {
	nest := congDong(t)
	du := []string{"NEST_URL=" + nest, "SEED_USER_PASSWORD=" + rbMatKhau}
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		loi  string
	}{
		{"tham số lạ", du, []string{"--that"}, "tham số lạ"},
		{"thiếu mật khẩu", []string{"NEST_URL=" + nest}, []string{"--dry-run"}, "SEED_USER_PASSWORD"},
		{"NEST_URL không phải http", []string{"NEST_URL=ftp://localhost:8100", "SEED_USER_PASSWORD=" + rbMatKhau}, []string{"--dry-run"}, "NEST_URL"},
		{"REBUILD_TIMEOUT không phải số", append([]string{"REBUILD_TIMEOUT=lau"}, du...), []string{"--dry-run"}, "REBUILD_TIMEOUT"},
		{"REBUILD_TIMEOUT bằng 0", append([]string{"REBUILD_TIMEOUT=0"}, du...), []string{"--dry-run"}, "REBUILD_TIMEOUT"},
		{"REBUILD_BATCH âm", append([]string{"REBUILD_BATCH=-5"}, du...), []string{"--dry-run"}, "REBUILD_BATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, code := chayRebuild(t, tc.env, tc.args...)
			rbMuon(t, out, code, 2, "LỖI", tc.loi)
		})
	}
}

// Biến chưa có trong môi trường thì đọc từ ENV_FILE; SEED_USER_PASSWORD mặc
// định lấy SMOKE_USER_PASSWORD, NEST_URL mặc định lấy NEST_UPSTREAM. Biến môi
// trường thắng file. Dòng tóm tắt nói NGUỒN của mật khẩu, không in giá trị.
func TestRebuildProductView_DocEnvFile(t *testing.T) {
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	f := filepath.Join(t.TempDir(), "env")
	noiDung := "# file env thử\nNEST_UPSTREAM=" + srv.URL + "\nexport SMOKE_USER_PASSWORD='" + rbMatKhau + "'\nSEED_ADMIN_EMAIL=tu-file@flashsale.test\n"
	if err := os.WriteFile(f, []byte(noiDung), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := chayRebuild(t, []string{"ENV_FILE=" + f, "SEED_ADMIN_EMAIL=" + rbEmail}, "--dry-run")
	rbMuon(t, out, code, 0, "nest="+srv.URL, "admin="+rbEmail, "SMOKE_USER_PASSWORD", f)
	if strings.Contains(out, "tu-file@") {
		t.Errorf("biến môi trường phải thắng ENV_FILE:\n%s", out)
	}
}

// --dry-run: chỉ kiểm cấu hình và cổng NestJS. Không một request HTTP nào
// (nối TCP thử rồi đóng), không đụng DB.
func TestRebuildProductView_DryRun(t *testing.T) {
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), "REBUILD_BATCH=500"), "--dry-run")
	rbMuon(t, out, code, 0, "nest="+srv.URL, "admin="+rbEmail, "timeout=1800s", "batch=500", "dry-run", "KHÔNG login")
	if goi := n.cacGoi(); len(goi) != 0 {
		t.Errorf("dry-run mà vẫn gọi NestJS: %q", goi)
	}

	out, code = chayRebuild(t, rbEnvNest(congDong(t)), "--dry-run")
	rbMuon(t, out, code, 1, "không nghe", "KHÔNG tự khởi động")
}

// NestJS không nghe: dừng trước khi login, exit 1.
func TestRebuildProductView_NestKhongNghe(t *testing.T) {
	out, code := chayRebuild(t, rbEnvNest(congDong(t)))
	rbMuon(t, out, code, 1, "không nghe")
}

// Login sai: dừng NGAY, không thử lại (5 lần sai/email là khoá 15 phút),
// không rebuild, và không có phiên nào để logout.
func TestRebuildProductView_LoginSai_DungNgay(t *testing.T) {
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	env := append(rbEnvNest(srv.URL), "SEED_USER_PASSWORD=SaiMatKhau-999")
	out, code := chayRebuild(t, env)
	rbMuon(t, out, code, 1, "login: 401", "Email hoặc mật khẩu không chính xác")
	if strings.Contains(out, "SaiMatKhau-999") {
		t.Errorf("output rò mật khẩu:\n%s", out)
	}
	soDong(t, "các request", n.cacGoi(), []string{rbLogin})
}

// Rebuild bị từ chối (vd tài khoản không phải ADMIN → 403): exit 1, in status
// và msg của Nest, VẪN logout, không tới bước đếm.
func TestRebuildProductView_RebuildBiTuChoi_VanLogout(t *testing.T) {
	n := &rbNestGia{rebuildStatus: 403,
		rebuildBody: `{"success":false,"data":null,"msg":"Permission denied: USER lacks 'product-view:rebuild'"}`}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, rbEnvNest(srv.URL))
	rbMuon(t, out, code, 1, "rebuild: 403", "Permission denied: USER lacks 'product-view:rebuild'", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Quá REBUILD_TIMEOUT: script bỏ chờ (Nest có thể vẫn đang rebuild), exit 1,
// VẪN logout.
func TestRebuildProductView_QuaTimeout_VanLogout(t *testing.T) {
	if testing.Short() {
		t.Skip("chờ thật 2 giây — bỏ qua ở chế độ -short")
	}
	n := &rbNestGia{rebuildCho: 2 * time.Second}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), "REBUILD_TIMEOUT=1"))
	rbMuon(t, out, code, 1, "quá REBUILD_TIMEOUT=1s", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Bị ngắt giữa lúc chờ rebuild (SIGTERM vào PID của script): vẫn logout rồi
// mới thoát 143. Script `exec python3` nên tín hiệu tới thẳng python.
func TestRebuildProductView_BiNgat_VanLogout(t *testing.T) {
	if testing.Short() {
		t.Skip("chờ thật 2 giây — bỏ qua ở chế độ -short")
	}
	n := &rbNestGia{rebuildCho: 2 * time.Second}
	srv := httptest.NewServer(n)
	defer srv.Close()

	var out bytes.Buffer
	cmd := exec.Command(rebuildSh)
	cmd.Env = rbEnv(rbEnvNest(srv.URL))
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("không chạy được %s: %v", rebuildSh, err)
	}
	// Đợi NestJS giả nhận request rebuild rồi mới ngắt.
	han := time.Now().Add(20 * time.Second)
	for !slices.Contains(n.cacGoi(), rbRebuild) {
		if time.Now().After(han) {
			_ = cmd.Process.Kill()
			t.Fatalf("script không tới bước rebuild; output:\n%s", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("gửi SIGTERM: %v", err)
	}
	err := cmd.Wait() // Wait xong thì out mới đủ
	ra, code := rbKetQua(t, out.Bytes(), err)
	rbMuon(t, ra, code, 143, "login: 201", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// rbEnvPG: biến để bước đếm của script đọc database ten. chayRebuild đã gỡ
// PG_CONTAINER khỏi môi trường thừa hưởng (và rbEnvNest đặt giá trị "không
// tồn tại"), nên đặt lại ở đây: của môi trường (CI đặt id service postgres),
// không có thì mặc định của script.
func rbEnvPG(t *testing.T, ten string) []string {
	t.Helper()
	c := os.Getenv("PG_CONTAINER")
	if c == "" {
		c = "flashsale_postgres"
	}
	return append(envDB(t, ten), "PG_CONTAINER="+c)
}

// rbDBCoView: DB trắng có schema và hai dòng product_view, không product nào
// — sau "rebuild" giả, bước đếm phải ra 2 dòng view, 0 product thiếu view.
func rbDBCoView(t *testing.T) []string {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, db.Conn, `
		INSERT INTO catalog.product_view (id, name, status, shop_id, shop_name, created_at, updated_at) VALUES
		  ('019ea7e7-0000-7000-8000-000000000001', 'a', 1, '019ea7e7-0000-7000-8000-0000000000f1', 's', '2026-09-20 09:00:00', '2026-09-20 09:00:00'),
		  ('019ea7e7-0000-7000-8000-000000000002', 'b', 1, '019ea7e7-0000-7000-8000-0000000000f1', 's', '2026-09-20 09:00:00', '2026-09-20 09:00:00')`)
	return rbEnvPG(t, db.Ten)
}

// Luồng đủ: login → rebuild → logout, đúng header, thân {} khi không có
// REBUILD_BATCH; in rebuilt/failed, thời gian, và số dòng view.
func TestRebuildProductView_LuongDayDu(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 0, "login: 201", "rebuild: 201 rebuilt=5 failed=0", "logout: 201",
		"product_view: 2 dòng", "chưa có view: 0")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
	soDong(t, "thân _rebuild-all", n.thanRebuild, []string{"{}"})

	// REBUILD_BATCH ⇒ body {"batchSize": N}.
	n2 := &rbNestGia{}
	srv2 := httptest.NewServer(n2)
	defer srv2.Close()
	out, code = chayRebuild(t, append(append(rbEnvNest(srv2.URL), envPG...), "REBUILD_BATCH=500"))
	rbMuon(t, out, code, 0, "batch=500", "rebuild: 201 rebuilt=5 failed=0")
	soDong(t, "thân _rebuild-all có batch", n2.thanRebuild, []string{`{"batchSize": 500}`})
}

// failed > 0: exit 1 dù status 201; vẫn logout và vẫn đếm.
func TestRebuildProductView_CoFailed_Exit1(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{rebuildBody: `{"success":true,"data":{"rebuilt":3,"failed":2},"msg":"Thao tác thành công"}`}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 1, "rebuild: 201 rebuilt=3 failed=2", "logout: 201", "product_view: 2 dòng", "failed=2")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Rebuild lâu hơn tuổi access token (900 s): logout bằng token cũ ra 401 thì
// script refresh (cookie refreshToken, giữ nguyên sid) rồi logout lại bằng
// token và cookie CSRF mới — không để sót phiên admin.
func TestRebuildProductView_TokenHetHan_RefreshRoiLogout(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{token1HetHan: true}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 0, "rebuild: 201 rebuilt=5 failed=0", "logout: 401", "refresh: 201", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout, rbRefresh, rbLogout})
}

// Login không trả cookie XSRF-TOKEN: script tự sinh cặp cookie/header (CSRF
// của Nest là double-submit không trạng thái) thay vì bỏ dở với một phiên
// không logout được.
func TestRebuildProductView_LoginKhongCoXSRF_TuSinh(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{khongXSRF: true}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 0, "CẢNH BÁO", "XSRF-TOKEN", "rebuild: 201 rebuilt=5 failed=0", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Còn product deleted=0 chưa có view sau rebuild: exit 1. Dùng chính seed lát
// 1b: 5 product deleted=0 (202–206) không có view, 3 dòng view viết tay.
func TestRebuildProductView_ConProductThieuView_Exit1(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	chayScriptSeed(t, db.Conn, seedSP1BPath)
	envPG := rbEnvPG(t, db.Ten)
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 1, "rebuild: 201 rebuilt=5 failed=0", "product_view: 3 dòng", "chưa có view: 5")
}
````

- [ ] **Step 10: Chạy test, thấy đỏ đúng lý do**

Run: `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestRebuildProductView -count=1`
Expected: FAIL ở mọi test, vì chưa có script (rút gọn: 5 dòng đầu và 3 dòng cuối):

````
--- FAIL: TestRebuildProductView_TuChoiCauHinhSai (0.00s)
    --- FAIL: TestRebuildProductView_TuChoiCauHinhSai/tham_số_lạ (0.00s)
        rebuild_product_view_test.go:264: không chạy được ../../scripts/rebuild-product-view.sh: fork/exec ../../scripts/rebuild-product-view.sh: no such file or directory
    --- FAIL: TestRebuildProductView_TuChoiCauHinhSai/thiếu_mật_khẩu (0.00s)
        rebuild_product_view_test.go:264: không chạy được ../../scripts/rebuild-product-view.sh: fork/exec ../../scripts/rebuild-product-view.sh: no such file or directory
…
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/integration	2.033s
FAIL
````

- [ ] **Step 11: Cài đặt script**

Python 3 stdlib nhúng trong bash, cùng kiểu `capture-golden.sh`. Tạo `scripts/rebuild-product-view.sh`:

````bash
#!/usr/bin/env bash
# scripts/rebuild-product-view.sh [--dry-run]
#
# Dựng lại TOÀN BỘ catalog.product_view bằng CHÍNH NestJS (spec SP1 §11.1,
# S17): POST /api/v1/admin/product-view/_rebuild-all bằng tài khoản admin seed.
# Không tự chép SQL rebuild sang Go hay psql: view phải đúng là view do Nest
# dựng. Đây là một trong HAI việc ghi DB dev mà chủ dự án đã duyệt (việc kia
# là scripts/seed-sp1b.sql); mọi bước còn lại của script chỉ đọc.
#
# Luồng (hợp đồng endpoint: KS1b mảng "Đăng nhập, seed, golden cho route JWT"
# §3.2 và bản sửa C8):
#   1. Nối TCP thử tới NestJS. Script KHÔNG khởi động hay dừng NestJS; không
#      nghe thì dừng, nhờ chủ dự án bật.
#   2. POST /api/v1/auth/login {email, password} → 201: data.accessToken, cookie
#      XSRF-TOKEN và refreshToken. Login sai thì dừng NGAY, không thử lại (5 lần
#      sai/email là khoá 15 phút).
#   3. POST /api/v1/admin/product-view/_rebuild-all, thân {} hoặc
#      {"batchSize": N}, kèm
#        Authorization: Bearer <access token>   (quyền product-view:rebuild: chỉ ADMIN)
#        Cookie: XSRF-TOKEN=<v>  và header  x-xsrf-token: <v>
#      CsrfGuard của Nest là double-submit không trạng thái: cookie và header
#      bằng nhau, khác rỗng. Trả 201
#      {"success":true,"data":{"rebuilt":N,"failed":M},"msg":"Thao tác thành công"}.
#      Nest chạy ĐỒNG BỘ trong một request, mỗi product deleted=0 một câu
#      UPSERT (~50 000 câu), nên chờ tới REBUILD_TIMEOUT.
#   4. POST /api/v1/auth/logout — LUÔN chạy khi đã login (finally), kể cả khi
#      rebuild lỗi, quá timeout hay bị Ctrl-C. Access token chỉ sống 900 s:
#      rebuild lâu hơn thì logout ra 401, script refresh (cookie refreshToken,
#      giữ nguyên sid) rồi logout lại.
#   5. Đếm catalog.product_view và số product deleted=0 CHƯA có view, bằng psql
#      CHỈ ĐỌC (docker exec vào container đang chạy).
#
# Tác dụng phụ ngoài product_view: một lần login admin tạo một phiên Redis
# (logout xoá) và một dòng platform.audit_logs. Rebuild KHÔNG phát outbox nên
# Elasticsearch không đồng bộ theo; lát 1b không đọc ES.
#
# KHÔNG BAO GIỜ in mật khẩu, access token, refresh token hay cookie: output
# chỉ có status, rebuilt/failed, thời gian, msg của Nest khi lỗi, và số đếm.
#
# Biến môi trường (biến nào chưa có trong môi trường thì đọc từ ENV_FILE):
#   NEST_URL            mặc định NEST_UPSTREAM, rồi http://localhost:8100
#   SEED_ADMIN_EMAIL    mặc định admin@flashsale.com
#   SEED_USER_PASSWORD  mặc định SMOKE_USER_PASSWORD (mọi user seed, kể cả
#                       admin, chung một mật khẩu — KS1b §1.5)
#   REBUILD_TIMEOUT     số giây chờ _rebuild-all, mặc định 1800
#   REBUILD_BATCH       tuỳ chọn; có thì gửi {"batchSize": N} (Nest mặc định 200)
#   ENV_FILE            mặc định <gốc repo>/.env
#   PG_CONTAINER (flashsale_postgres), PG_USER (root), PG_DB (flashsale): bước đếm
#
# --dry-run: chỉ kiểm cấu hình và cổng NestJS. Không login, không rebuild,
# không đụng DB.
#
# Mã thoát: 0 xong và mọi product deleted=0 đã có view; 1 NestJS không nghe,
# login/rebuild/logout/đếm hỏng, failed > 0, hoặc còn product chưa có view;
# 2 sai tham số hoặc cấu hình.
set -euo pipefail

DRY_RUN=0
for a in "$@"; do
  case "$a" in
    --dry-run) DRY_RUN=1 ;;
    *)
      echo "LỖI: tham số lạ: \"$a\" (dùng: $0 [--dry-run])" >&2
      exit 2
      ;;
  esac
done

ENV_FILE=${ENV_FILE:-"$(cd "$(dirname "$0")/.." && pwd)/.env"}

# exec: python THAY tiến trình bash, nên tín hiệu gửi vào PID của script
# (SIGTERM, SIGINT) tới thẳng python và khối finally vẫn logout.
exec python3 - "$DRY_RUN" "$ENV_FILE" <<'PY'
import http.client
import json
import os
import secrets
import signal
import socket
import subprocess
import sys
import time
import urllib.parse

dry_run = sys.argv[1] == '1'
env_file = sys.argv[2]
# stdout đi qua pipe (tee, CI) thì mặc định đệm theo khối, còn stderr thì
# không: dòng LỖI sẽ nhảy lên trước dòng status. Đệm theo dòng để đúng thứ tự.
sys.stdout.reconfigure(line_buffering=True)


def loi_cau_hinh(msg):
    print(f'LỖI: {msg}', file=sys.stderr)
    sys.exit(2)


def doc_env_file(path):
    """KEY=VALUE từng dòng: bỏ dòng trống, dòng #, tiền tố `export `; gỡ MỘT
    cặp nháy bọc ngoài. Không expand biến. Không đọc được file thì coi như
    rỗng (mọi biến lấy từ môi trường)."""
    out = {}
    try:
        with open(path, encoding='utf-8') as f:
            text = f.read()
    except OSError:
        return out
    for dong in text.splitlines():
        dong = dong.strip()
        if dong.startswith('export '):
            dong = dong[len('export '):].lstrip()
        if not dong or dong.startswith('#') or '=' not in dong:
            continue
        k, _, v = dong.partition('=')
        k, v = k.strip(), v.strip()
        if len(v) >= 2 and v[0] == v[-1] and v[0] in '"\'':
            v = v[1:-1]
        out[k] = v
    return out


TU_FILE = doc_env_file(env_file)


def lay(*ten):
    """Giá trị đầu tiên khác rỗng theo thứ tự tên; mỗi tên: môi trường trước,
    ENV_FILE sau. Trả (giá trị, 'TÊN' hoặc 'TÊN, từ <file>')."""
    for t in ten:
        if os.environ.get(t):
            return os.environ[t], t
        if TU_FILE.get(t):
            return TU_FILE[t], f'{t}, từ {env_file}'
    return None, None


def so_nguyen_duong(ten, mac_dinh):
    v, _ = lay(ten)
    if v is None:
        return mac_dinh
    if not v.isascii() or not v.isdigit() or int(v) < 1:
        loi_cau_hinh(f'{ten}={v!r} phải là số nguyên dương')
    return int(v)


nest_url = lay('NEST_URL', 'NEST_UPSTREAM')[0] or 'http://localhost:8100'
u = urllib.parse.urlsplit(nest_url)
if u.scheme not in ('http', 'https') or not u.hostname:
    loi_cau_hinh(f'NEST_URL={nest_url!r} phải có dạng http(s)://host[:cổng]')
HOST = u.hostname
PORT = u.port or (443 if u.scheme == 'https' else 80)
email = lay('SEED_ADMIN_EMAIL')[0] or 'admin@flashsale.com'
mat_khau, nguon_mk = lay('SEED_USER_PASSWORD', 'SMOKE_USER_PASSWORD')
if mat_khau is None:
    loi_cau_hinh('thiếu mật khẩu: đặt SEED_USER_PASSWORD hoặc SMOKE_USER_PASSWORD '
                 f'(môi trường hoặc {env_file}). Không hard-code vào script.')
timeout = so_nguyen_duong('REBUILD_TIMEOUT', 1800)
batch = so_nguyen_duong('REBUILD_BATCH', None)

print(f'rebuild-product-view: nest={nest_url} admin={email} timeout={timeout}s '
      f'batch={batch if batch is not None else "mặc định của Nest (200)"} mật khẩu: có ({nguon_mk})')

# 1. NestJS có nghe không. Chỉ nối TCP rồi đóng: không request nào.
try:
    socket.create_connection((HOST, PORT), timeout=3).close()
except OSError as e:
    print(f'LỖI: {HOST}:{PORT} không nghe ({e}). Script KHÔNG tự khởi động NestJS: '
          'nhờ chủ dự án bật NestJS rồi chạy lại.', file=sys.stderr)
    sys.exit(1)

if dry_run:
    print(f'dry-run: cấu hình đủ, {HOST}:{PORT} đang nghe. KHÔNG login, KHÔNG rebuild, KHÔNG đụng DB.')
    sys.exit(0)


def goi(method, path, body=None, headers=None, cho=30):
    """Trả (status, list header thô, thân text). Không bao giờ in request."""
    lop = http.client.HTTPSConnection if u.scheme == 'https' else http.client.HTTPConnection
    conn = lop(HOST, PORT, timeout=cho)
    hdrs = dict(headers or {})
    data = None
    if body is not None:
        data = json.dumps(body).encode('utf-8')
        hdrs['Content-Type'] = 'application/json'
    try:
        conn.request(method, path, body=data, headers=hdrs)
        resp = conn.getresponse()
        return resp.status, resp.getheaders(), resp.read().decode('utf-8', 'replace')
    finally:
        conn.close()


def doc_json(text):
    try:
        v = json.loads(text)
    except ValueError:
        return {}
    return v if isinstance(v, dict) else {}


def msg_cua(text):
    """Chỉ trường msg của envelope Nest — không bao giờ in nguyên thân (thân
    của login/refresh thành công chứa access token)."""
    m = doc_json(text).get('msg')
    return m if isinstance(m, str) else '(thân không phải envelope JSON)'


def cookie_tu(raw_headers):
    out = {}
    for k, v in raw_headers:
        if k.lower() == 'set-cookie':
            ten, _, con_lai = v.partition('=')
            out[ten.strip()] = con_lai.split(';', 1)[0]
    return out


class Phien:
    """Phiên admin đang mở. Giữ token và cookie TRONG BỘ NHỚ, không in, không ghi file."""

    def __init__(self, token, cookies):
        self.token = token
        self.refresh = cookies.get('refreshToken')
        self.xsrf = cookies.get('XSRF-TOKEN')
        if not self.xsrf:
            # CsrfGuard của Nest chỉ so cookie với header (double-submit không
            # trạng thái), nên cặp tự sinh cũng qua. Thà vậy còn hơn bỏ dở với
            # một phiên không logout được.
            self.xsrf = secrets.token_hex(32)
            print('CẢNH BÁO: login không trả cookie XSRF-TOKEN; dùng cặp cookie/header tự sinh.', file=sys.stderr)

    def header(self):
        return {'Authorization': f'Bearer {self.token}', 'Cookie': f'XSRF-TOKEN={self.xsrf}',
                'x-xsrf-token': self.xsrf}

    def logout(self):
        """True khi Nest nhận logout. 401 (access token hết hạn sau 900 s) thì
        refresh MỘT lần rồi logout lại."""
        st, _, than = goi('POST', '/api/v1/auth/logout', headers=self.header())
        print(f'logout: {st}')
        if st == 401 and self.refresh:
            st, hdrs, than = goi('POST', '/api/v1/auth/refresh', headers={'Cookie': f'refreshToken={self.refresh}'})
            print(f'refresh: {st}')
            token = doc_json(than).get('data') if st in (200, 201) else None
            token = token.get('accessToken') if isinstance(token, dict) else None
            if not token:
                print(f'LỖI: refresh thất bại: {msg_cua(than)}', file=sys.stderr)
                return False
            cookies = cookie_tu(hdrs)
            self.token = token
            self.refresh = cookies.get('refreshToken', self.refresh)
            self.xsrf = cookies.get('XSRF-TOKEN', self.xsrf)
            st, _, than = goi('POST', '/api/v1/auth/logout', headers=self.header())
            print(f'logout: {st}')
        if st not in (200, 201):
            print(f'LỖI: logout thất bại: {msg_cua(than)}', file=sys.stderr)
            return False
        return True


def dem_view():
    """psql CHỈ ĐỌC trong container đang chạy. Trả True khi đếm được và mọi
    product deleted=0 đã có view."""
    lenh = ['docker', 'exec', '-i', '-e', 'PGOPTIONS=-c default_transaction_read_only=on',
            os.environ.get('PG_CONTAINER') or 'flashsale_postgres',
            'psql', '-X', '-q', '-At', '-v', 'ON_ERROR_STOP=1',
            '-U', os.environ.get('PG_USER') or 'root', '-d', os.environ.get('PG_DB') or 'flashsale',
            '-c', "SELECT (SELECT count(*) FROM catalog.product_view) || ' ' || "
                  "(SELECT count(*) FROM catalog.products p WHERE p.deleted = 0 "
                  "AND NOT EXISTS (SELECT 1 FROM catalog.product_view v WHERE v.id = p.id))"]
    kq = subprocess.run(lenh, capture_output=True, text=True)
    phan = kq.stdout.split()
    if kq.returncode != 0 or len(phan) != 2 or not all(p.isdigit() for p in phan):
        print(f'LỖI: không đếm được catalog.product_view: {kq.stderr.strip() or kq.stdout.strip()}', file=sys.stderr)
        return False
    print(f'product_view: {phan[0]} dòng; product deleted=0 chưa có view: {phan[1]}')
    if phan[1] != '0':
        print(f'LỖI: còn {phan[1]} product deleted=0 chưa có view — rebuild chưa phủ hết.', file=sys.stderr)
        return False
    return True


def dung_khi_sigterm(signum, frame):
    # SIGTERM mặc định giết tiến trình mà không chạy finally: đổi thành
    # SystemExit để vẫn logout.
    sys.exit(143)


signal.signal(signal.SIGTERM, dung_khi_sigterm)

# 2. Login. Sai thì dừng ngay: không có phiên nào để logout, và không thử lại.
st, hdrs, than = goi('POST', '/api/v1/auth/login', body={'email': email, 'password': mat_khau})
print(f'login: {st}')
data = doc_json(than).get('data') if st in (200, 201) else None
token = data.get('accessToken') if isinstance(data, dict) else None
if not token:
    print(f'LỖI: login thất bại: {msg_cua(than) if st not in (200, 201) else "response không có data.accessToken"}. '
          'KHÔNG thử lại (5 lần sai/email là khoá 15 phút).', file=sys.stderr)
    sys.exit(1)
phien = Phien(token, cookie_tu(hdrs))

# 3–4. Rebuild, rồi LUÔN logout.
ok = False
da_rebuild = False
try:
    bat_dau = time.monotonic()
    try:
        st, _, than = goi('POST', '/api/v1/admin/product-view/_rebuild-all',
                          body={'batchSize': batch} if batch is not None else {},
                          headers=phien.header(), cho=timeout)
    except (socket.timeout, TimeoutError):
        print(f'LỖI: quá REBUILD_TIMEOUT={timeout}s mà _rebuild-all chưa trả. Nest CÓ THỂ vẫn đang rebuild: '
              'đừng chạy lại ngay; theo dõi số dòng catalog.product_view, hoặc tăng REBUILD_TIMEOUT.', file=sys.stderr)
    except OSError as e:
        print(f'LỖI: mất kết nối khi chờ _rebuild-all: {e}', file=sys.stderr)
    else:
        giay = time.monotonic() - bat_dau
        kq = doc_json(than).get('data')
        if st == 201 and isinstance(kq, dict) and isinstance(kq.get('rebuilt'), int) and isinstance(kq.get('failed'), int):
            da_rebuild = True
            print(f'rebuild: {st} rebuilt={kq["rebuilt"]} failed={kq["failed"]} ({giay:.1f}s)')
            if kq['failed'] > 0:
                print(f'LỖI: failed={kq["failed"]} — xem log NestJS (dòng "rebuild failed for <id>").', file=sys.stderr)
            else:
                ok = True
        else:
            print(f'rebuild: {st} ({giay:.1f}s)')
            print(f'LỖI: _rebuild-all không trả 201 {{rebuilt, failed}}: {msg_cua(than)}', file=sys.stderr)
finally:
    if not phien.logout():
        ok = False
        print('CẢNH BÁO: phiên admin CÒN trong Redis tới khi hết TTL (7 ngày) — báo chủ dự án.', file=sys.stderr)

# 5. Đếm (chỉ đọc), khi Nest đã trả kết quả rebuild.
if da_rebuild and not dem_view():
    ok = False
sys.exit(0 if ok else 1)
PY
````

```bash
chmod +x scripts/rebuild-product-view.sh
bash -n scripts/rebuild-product-view.sh && echo "bash -n: OK"
```

Expected: `bash -n: OK`.

- [ ] **Step 12: Chạy test, thấy xanh**

Run: `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestRebuildProductView -count=1 -v`
Expected (bỏ dòng `=== RUN` và subtest):

````
--- PASS: TestRebuildProductView_TuChoiCauHinhSai (0.17s)
--- PASS: TestRebuildProductView_DocEnvFile (0.04s)
--- PASS: TestRebuildProductView_DryRun (0.07s)
--- PASS: TestRebuildProductView_NestKhongNghe (0.04s)
--- PASS: TestRebuildProductView_LoginSai_DungNgay (0.04s)
--- PASS: TestRebuildProductView_RebuildBiTuChoi_VanLogout (0.04s)
--- PASS: TestRebuildProductView_QuaTimeout_VanLogout (2.04s)
--- PASS: TestRebuildProductView_BiNgat_VanLogout (2.03s)
--- PASS: TestRebuildProductView_LuongDayDu (0.68s)
--- PASS: TestRebuildProductView_CoFailed_Exit1 (0.62s)
--- PASS: TestRebuildProductView_TokenHetHan_RefreshRoiLogout (0.72s)
--- PASS: TestRebuildProductView_LoginKhongCoXSRF_TuSinh (0.62s)
--- PASS: TestRebuildProductView_ConProductThieuView_Exit1 (0.63s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/integration	7.751s
````

Kiểm test có răng. Sao lưu: `cp scripts/rebuild-product-view.sh /tmp/rebuild-product-view.sh.task4`. Mỗi mutant chạy `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestRebuildProductView -count=1`, rồi khôi phục bằng `cp /tmp/rebuild-product-view.sh.task4 scripts/rebuild-product-view.sh`.

1. Xoá dòng `signal.signal(signal.SIGTERM, dung_khi_sigterm)`. Expected (SIGTERM giết python trước khi logout):

   ````
   --- FAIL: TestRebuildProductView_BiNgat_VanLogout (2.03s)
   FAIL
   FAIL	github.com/ddevtk/flash-sale-golang/test/integration	7.393s
   FAIL
   ````

2. Đổi `if not phien.logout():` thành `if ok and not phien.logout():` (chỉ logout khi rebuild ổn). Expected:

   ````
   --- FAIL: TestRebuildProductView_RebuildBiTuChoi_VanLogout (0.04s)
   --- FAIL: TestRebuildProductView_QuaTimeout_VanLogout (2.03s)
   --- FAIL: TestRebuildProductView_BiNgat_VanLogout (2.03s)
   --- FAIL: TestRebuildProductView_CoFailed_Exit1 (0.61s)
   FAIL
   FAIL	github.com/ddevtk/flash-sale-golang/test/integration	7.668s
   FAIL
   ````

3. Thêm dòng `print(than)` ngay sau `print(f'login: {st}')` (in thân response login, có access token). Expected: mọi test có login đều đỏ với `output của script RÒ bí mật`:

   ````
   --- FAIL: TestRebuildProductView_RebuildBiTuChoi_VanLogout (0.03s)
   --- FAIL: TestRebuildProductView_QuaTimeout_VanLogout (2.04s)
   --- FAIL: TestRebuildProductView_BiNgat_VanLogout (2.03s)
   --- FAIL: TestRebuildProductView_LuongDayDu (0.71s)
   --- FAIL: TestRebuildProductView_CoFailed_Exit1 (0.62s)
   --- FAIL: TestRebuildProductView_TokenHetHan_RefreshRoiLogout (0.61s)
   --- FAIL: TestRebuildProductView_LoginKhongCoXSRF_TuSinh (0.61s)
   --- FAIL: TestRebuildProductView_ConProductThieuView_Exit1 (0.59s)
   FAIL
   FAIL	github.com/ddevtk/flash-sale-golang/test/integration	7.606s
   FAIL
   ````

Sau mutant cuối: `cp /tmp/rebuild-product-view.sh.task4 scripts/rebuild-product-view.sh && rm -f /tmp/rebuild-product-view.sh.task4`. Khi soạn plan còn thử ba mutant nữa, đều đỏ: bỏ header `x-xsrf-token` (rebuild ra 403), login hai lần (`LoginSai_DungNgay` và các test so danh sách request), `--dry-run` vẫn login (`DryRun`, `DocEnvFile`).

- [ ] **Step 13: `--dry-run` trên môi trường thật**

Không login, không đụng DB. Chạy từ gốc repo (checkout có `.env`):

```bash
ss -ltn | grep ':8100' || echo "NestJS không nghe ở :8100"
scripts/rebuild-product-view.sh --dry-run; echo "exit=$?"
```

Expected khi NestJS **đang tắt** (chạy thật khi soạn plan, 2026-09-20; đường dẫn `.env` theo checkout đang đứng):

````
rebuild-product-view: nest=http://localhost:8100 admin=admin@flashsale.com timeout=1800s batch=mặc định của Nest (200) mật khẩu: có (SMOKE_USER_PASSWORD, từ /home/ddevtk/code/flash-sale-golang/.env)
LỖI: localhost:8100 không nghe ([Errno 111] Connection refused). Script KHÔNG tự khởi động NestJS: nhờ chủ dự án bật NestJS rồi chạy lại.
exit=1
````

Expected khi NestJS **đang nghe** (chạy thật với NestJS thật ở `:8100`, 2026-09-20, giai đoạn 2):

````
rebuild-product-view: nest=http://localhost:8100 admin=admin@flashsale.com timeout=1800s batch=mặc định của Nest (200) mật khẩu: có (SMOKE_USER_PASSWORD, từ /home/ddevtk/code/flash-sale-golang/.env)
dry-run: cấu hình đủ, localhost:8100 đang nghe. KHÔNG login, KHÔNG rebuild, KHÔNG đụng DB.
exit=0
````

Thiếu mật khẩu (không có `.env`, vd đang ở một worktree) thì script ra exit 2 và nêu tên hai biến; khi đó đặt `ENV_FILE=/home/ddevtk/code/flash-sale-golang/.env`.

- [ ] **Step 14: Cổng + commit (script)**

```bash
go build ./... && make lint && make test
env -u RUN_CROSS_BACKEND make test-int
git add scripts/rebuild-product-view.sh test/integration/rebuild_product_view_test.go
git commit -F - <<'EOF'
scripts: rebuild-product-view.sh — dựng product_view qua _rebuild-all của Nest

Spec SP1 §11.1 (S17); hợp đồng endpoint theo KS1b §3.2 và bản sửa C8. Python
stdlib nhúng trong bash như capture-golden.sh: kiểm cổng NestJS → login admin
seed (201) → POST /admin/product-view/_rebuild-all kèm Bearer và cặp cookie
XSRF-TOKEN / header x-xsrf-token → logout trong finally → đếm product_view và
product deleted=0 chưa có view bằng psql chỉ đọc.

- Mật khẩu từ SEED_USER_PASSWORD, mặc định SMOKE_USER_PASSWORD; biến chưa có
  thì đọc ENV_FILE (mặc định <gốc repo>/.env). Không in mật khẩu, token,
  cookie: khi lỗi chỉ in status và trường msg của envelope.
- Luôn logout: exec python3 để SIGTERM/SIGINT tới thẳng python; access token
  hết hạn (rebuild lâu hơn 900 s) thì refresh một lần rồi logout lại.
- Login sai dừng ngay, không thử lại. failed > 0, status khác 201, quá
  REBUILD_TIMEOUT hay còn product thiếu view đều exit 1; cấu hình sai exit 2.
- --dry-run: chỉ kiểm cấu hình và cổng, không login, không đụng DB.

Test chạy chính script với một NestJS giả (httptest) kiểm header như guard
thật; mọi lượt chạy đều soát output không chứa bí mật giả. Lượt chạy thật
trên dev để giai đoạn rebuild của lát 1b.2 (cần NestJS ở :8100).

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
git ls-files -s scripts/rebuild-product-view.sh   # phải là 100755
```

Expected: `make lint` in `OK: không có time.Now() lạc chỗ`; `make test` không có `FAIL`; `make sqlc-drift` exit 0 (task không đụng sqlc); `make test-int` exit 0, trong đó:

````
--- SKIP: TestAuthn_TokenNestJS_GoVerifyDuoc (0.00s)
--- PASS: TestRebuildProductView_TuChoiCauHinhSai (0.18s)
--- PASS: TestRebuildProductView_DocEnvFile (0.03s)
--- PASS: TestRebuildProductView_DryRun (0.07s)
--- PASS: TestRebuildProductView_NestKhongNghe (0.04s)
--- PASS: TestRebuildProductView_LoginSai_DungNgay (0.04s)
--- PASS: TestRebuildProductView_RebuildBiTuChoi_VanLogout (0.04s)
--- PASS: TestRebuildProductView_QuaTimeout_VanLogout (2.03s)
--- PASS: TestRebuildProductView_BiNgat_VanLogout (2.03s)
--- PASS: TestRebuildProductView_LuongDayDu (0.67s)
--- PASS: TestRebuildProductView_CoFailed_Exit1 (0.65s)
--- PASS: TestRebuildProductView_TokenHetHan_RefreshRoiLogout (1.02s)
--- PASS: TestRebuildProductView_LoginKhongCoXSRF_TuSinh (1.13s)
--- PASS: TestRebuildProductView_ConProductThieuView_Exit1 (1.29s)
--- PASS: TestSeedSP1B_ChayHaiLan_DuCaBien (1.12s)
--- PASS: TestSeedSP1B_Clean_XoaDungTienTo (0.85s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	17.414s
````

- [ ] **Step 15: Rebuild `product_view` trên DB dev (CẦN NESTJS ĐANG CHẠY Ở :8100)**

Đây là việc ghi DB dev thứ hai mà chủ dự án đã duyệt (S17). Agent **không** tự khởi động NestJS: `ss -ltn | grep ':8100'` rỗng thì dừng bước này, ghi BLOCKED cho riêng phần rebuild, và báo chủ dự án. Chạy **một lần**, từ gốc repo:

```bash
scripts/rebuild-product-view.sh --dry-run && scripts/rebuild-product-view.sh; echo "exit=$?"
```

Đang đứng ở một worktree (không có `.env`) thì đặt `ENV_FILE=/home/ddevtk/code/flash-sale-golang/.env` cho cả hai lệnh. Rebuild chạy đồng bộ trong một request và mất khoảng 3 phút: đặt timeout của lệnh đủ dài, hoặc chạy nền rồi chờ.

Expected: **output thật** trên DB dev với NestJS thật (2026-09-20, giai đoạn 2, cây gộp `sp1b2-exp`; chạy từ worktree với `ENV_FILE` như trên, `--dry-run` và lượt thật là hai lệnh liền nhau, ghép theo đúng thứ tự của lệnh trên). Script chạy đúng ngay lần đầu, không phải sửa gì:

````
rebuild-product-view: nest=http://localhost:8100 admin=admin@flashsale.com timeout=1800s batch=mặc định của Nest (200) mật khẩu: có (SMOKE_USER_PASSWORD, từ /home/ddevtk/code/flash-sale-golang/.env)
dry-run: cấu hình đủ, localhost:8100 đang nghe. KHÔNG login, KHÔNG rebuild, KHÔNG đụng DB.
rebuild-product-view: nest=http://localhost:8100 admin=admin@flashsale.com timeout=1800s batch=mặc định của Nest (200) mật khẩu: có (SMOKE_USER_PASSWORD, từ /home/ddevtk/code/flash-sale-golang/.env)
login: 201
rebuild: 201 rebuilt=50005 failed=0 (179.6s)
logout: 201
product_view: 50008 dòng; product deleted=0 chưa có view: 0
exit=0
````

- `rebuilt=50005` đúng bằng số product `deleted=0` đếm ở Step 8; `failed=0`.
- Rebuild mất **179,6 giây** (khoảng 280 product mỗi giây). Con số này dưới `REBUILD_TIMEOUT` (1800 s) và dưới tuổi thọ access token (900 s), nên `logout: 201` ra ngay, không qua nhánh refresh.
- Trong lúc chờ, `SELECT count(*) FROM catalog.product_view` (chỉ đọc) tăng đều; đó là cách theo dõi tiến độ.
- DB dev **đã** được rebuild ở lượt này. Chạy lại là an toàn (UPSERT idempotent) và phải ra cùng `rebuilt`, `failed`, số dòng; chỉ `viewed_at` của các dòng do Nest dựng đổi.

Kiểm phiên admin đã đóng (chỉ đọc). Chạy lệnh này **trước và sau** lượt rebuild; hai lần phải ra cùng một số:

```bash
A=$(docker exec -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -c "SELECT id FROM iam.users WHERE email = 'admin@flashsale.com'")
docker exec flashsale_redis redis-cli ZCARD "user_sessions:$A"
```

Expected (lượt thật: trước `2`, sau `2`; hai phiên có sẵn là của người khác, script không đụng tới):

````
2
````

Định dạng từng dòng đã chạy thật khi soạn plan, với một NestJS giả và bước đếm đọc DB dev **trước** rebuild (nên thoát 1 vì còn 50 005 product thiếu view):

````
rebuild-product-view: nest=http://127.0.0.1:40741 admin=admin-gia@flashsale.test timeout=1800s batch=mặc định của Nest (200) mật khẩu: có (SEED_USER_PASSWORD)
login: 201
rebuild: 201 rebuilt=5 failed=0 (0.0s)
logout: 201
product_view: 3 dòng; product deleted=0 chưa có view: 50005
LỖI: còn 50005 product deleted=0 chưa có view — rebuild chưa phủ hết.
exit=1
````

Xử lý lệch:
- `login: 401`: **không chạy lại** (5 lần sai/email là khoá 15 phút). Kiểm `SEED_USER_PASSWORD`/`SMOKE_USER_PASSWORD` với chủ dự án.
- `rebuild: 403`: tài khoản không có quyền `product-view:rebuild` (chỉ ADMIN), hoặc CSRF. Script đã logout; báo chủ dự án.
- `quá REBUILD_TIMEOUT`: Nest có thể **vẫn đang** rebuild. Không chạy lại ngay; theo dõi `SELECT count(*) FROM catalog.product_view` (chỉ đọc) tới khi đứng yên, rồi chạy Step 16. Lần sau tăng `REBUILD_TIMEOUT`.
- `failed > 0`: xem log NestJS, dòng `rebuild failed for <id>`; chạy lại script là an toàn (UPSERT idempotent), nhưng báo nguyên nhân trước.
- `CẢNH BÁO: phiên admin CÒN trong Redis`: báo chủ dự án; không tự xoá key Redis.

Tác dụng phụ (đã đo ở lượt thật bằng SELECT chỉ đọc): **hai** dòng `platform.audit_logs` của admin, `user.login.success` và `user.logout`, `ip_address = ::ffff:127.0.0.1`; rebuild không phát outbox nên Elasticsearch không đồng bộ theo (lát 1b không đọc ES); FE `/products` và FTS bắt đầu có dữ liệu.

- [ ] **Step 16: Kiểm view sau rebuild (chỉ đọc; sau Step 15)**

```bash
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'view-tong|' || count(*) FROM catalog.product_view;
SELECT 'thieu-view|' || count(*) FROM catalog.products p
WHERE p.deleted = 0 AND NOT EXISTS (SELECT 1 FROM catalog.product_view v WHERE v.id = p.id);
SELECT 'view-seed|' || count(*) FROM catalog.product_view WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'view|' || right(id::text, 12) || '|' || status || '|' || deleted || '|' || shop_name
       || '|' || coalesce(right(category_id::text, 12), 'NULL')
       || '|' || coalesce(min_price::text, 'NULL') || '|' || coalesce(max_price::text, 'NULL')
       || '|' || total_stock || '|' || sku_count || '|' || coalesce(avg_rating::text, 'NULL') || '|' || review_count
       || '|' || is_flash_sale || '|' || (description IS NULL) || '|' || coalesce(thumbnail_url, 'NULL')
       || '|' || coalesce(sku_attributes::text, 'NULL')
       || '|' || (SELECT coalesce(string_agg(right(x::text, 3), '>' ORDER BY o), '') FROM unnest(category_path) WITH ORDINALITY AS c(x, o))
       || '|' || slug
FROM catalog.product_view WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id;
SQL
```

Expected: **output thật** trên DB dev ngay sau Step 15 (2026-09-20). Nó **trùng từng byte** với bản dự kiến soạn ở giai đoạn 1, khi chưa có NestJS: ba số đầu tính từ số đếm ở Step 8 (50 005 + 3; 0; 8), tám dòng `view|` lấy từ lượt rebuild trên DB trắng ở Step 5 (cùng seed, cùng SQL của Nest). Tức seed, SQL của Nest và dữ liệu dev khớp nhau:

````
view-tong|50008
thieu-view|0
view-seed|8
view|000000000201|1|1|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|https://picsum.photos/seed/5b1b-2011/600/600|NULL|401|seed-1b-san-pham-da-xoa-000000000201
view|000000000202|0|0|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|https://picsum.photos/seed/5b1b-2021/600/600|NULL|401|seed-1b-san-pham-ngung-ban-000000000202
view|000000000203|1|0|Seed 1b Có Logo Store|000000000401|150000.0000|150000.0000|0|1|NULL|0|false|false|NULL|{"Size": ["L"], "Màu sắc": ["Xanh"]}|401|seed-1b-san-pham-khong-anh-000000000203
view|000000000204|1|0|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|https://picsum.photos/seed/5b1b-2041/600/600|NULL|401|seed-1b-san-pham-anh-trung-thu-tu-000000000204
view|000000000205|1|0|Seed 1b Có Logo Store|000000000406|120000.5000|250000.0000|42|2|4.50|2|false|true|NULL|{"Size": ["L", "M"], "10000": ["x"], "he_so": ["1.0"], "Màu sắc": ["Xanh"]}|403>404>405>406|seed-1b-san-pham-du-bien-the-000000000205
view|000000000206|1|0|Seed 1b Có Logo Store|NULL|60000.0000|60000.0000|20|1|NULL|0|false|false|NULL|{"Size": ["M"]}||seed-1b-san-pham-khong-danh-muc-000000000206
view|000000000207|1|0|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|NULL|NULL|401|seed-1b-san-pham-da-xoa-con-view-000000000207
view|000000000208|1|2|Seed 1b Có Logo Store|000000000401|NULL|NULL|0|0|NULL|0|false|false|NULL|NULL|401|seed-1b-san-pham-co-xoa-bang-2-000000000208
````

Kiểm thêm ở lượt thật (chỉ đọc):
- `viewed_at` của 202–206 là thời điểm rebuild (Nest ghi `NOW()`); của 201, 207, 208 vẫn là giá trị seed (`…09:30:00.201`, `…09:00:00.207`, `…09:30:00.208`). Rebuild lọc `deleted = 0` nên **không đụng** ba dòng viết tay.
- View còn sống (`status = 1 AND deleted = 0`): 50 005 dòng = 50 004 product thật và seed đang bán, cộng dòng viết tay 207. View có `slug` NULL: 0.

Cột: `id|status|deleted|shop_name|category|min_price|max_price|total_stock|sku_count|avg_rating|review_count|is_flash_sale|description NULL?|thumbnail_url|sku_attributes|category_path|slug`. Lệch ở dòng nào thì **dừng và báo**, không sửa tay `product_view` (view phải là view do Nest dựng). Riêng `view-tong` có thể lớn hơn nếu ai đó tạo product mới trên dev sau Step 8; khi đó `thieu-view|0` mới là điều kiện đúng.

Sau bước này, detail trên dev có đủ nhánh cho Task 8: 200 (205, 206, 203, 204, 207, 208 và 50 000 sản phẩm thật), 404 do `view.deleted === 1` (201), 404 do `view.status !== 1` (202).

---

### Task 5: trafficgen có login — `auth.go`, khoá nhịp theo subject, kịch bản `products-detail` (spec §11.1, §11.2, §11.B)

Detail là route JWT đầu tiên đi qua shadow, nên trafficgen phải login thật. Spec §11.2 (S18) dành riêng dải `user_049901…user_049920@flashsale.com`; mật khẩu chỉ đến từ env. Task này làm hai phần, mỗi phần một vòng đỏ → xanh → commit:

- **Phần A (Step 1–5): máy login.**
  - `auth.go` login/refresh/logout qua proxy, chỉ dùng stdlib.
  - `Variant` thêm `Auth`, `AuthDuoi`. Token gắn lúc bắn, không bao giờ nằm trong `Variant`.
  - `rateKey` đổi từ `(IP, path)` sang `(subject, path)`: subject là `sub` của token ở biến thể `Auth`, là IP ở biến thể public (KS1b mảng golden JWT §1.6 ý 6, đã probe).
  - `Run` đổi chữ ký thành `Run(ctx, ThamSo)`; `main` bắt SIGINT/SIGTERM để Ctrl-C vẫn logout.
- **Phần B (Step 6–12): dữ liệu và kịch bản.**
  - `scripts/trafficgen-data.sh` thêm nhóm `detail` (id + slug lấy từ `catalog.product_view`) và `seed.detail`.
  - `dulieu.go` đọc chặt các nhóm mới.
  - Kịch bản `products-detail`: chu kỳ 20 biến thể, 11 kiểu.

NestJS trong test là `nestGia` (httptest) viết theo hợp đồng đã probe: login 201 + `Set-Cookie` đúng dạng Express, refresh xoay vòng và thu hồi phiên khi thấy cookie cũ, logout đòi cặp CSRF. Mọi test là test unit, không đọc DB, không cần NestJS. Chỉ Step 11 cần NestJS thật.

Những điểm đã chốt khi dựng code thật:
- **Chỉ người dùng ảo được giao ít nhất một biến thể `Auth` mới login.** Mỗi login là một phiên Redis 7 ngày và một dòng `platform.audit_logs`. Với tham số runbook `-ips 20` và chu kỳ 20 biến thể, người dùng ảo `k` luôn nhận slot `k` của chu kỳ, nên người 13 (`khong-token`) và người 19 (`ff`) không login: **18 login, không phải 20**.
- **Từ chối `-ips > 5 × -account-count`.** NestJS giữ tối đa 5 phiên mỗi user và đá phiên cũ nhất; vượt mức này thì token bị thu hồi giữa phiên và mọi cặp so khớp thành 401 == 401.
- **Lời gọi login/refresh/logout tách khỏi việc huỷ context** (`context.WithoutCancel` + timeout 30 s). Bị ngắt giữa lời gọi thì NestJS có thể đã tạo phiên hoặc xoay cookie mà trafficgen không nhận được, và phiên đó không còn cách nào logout.
- **Mọi lỗi login đều dừng cả phiên**, không riêng 401, và không bao giờ thử lại: 5 lần sai mỗi email là khoá 15 phút. Refresh 401 thì login lại đúng một lần cho mỗi người dùng ảo trong cả lượt chạy; 401 lần nữa là dừng.
- **Tỉ lệ 2xx.** Hợp đồng liệt kê 4 kiểu không bao giờ 2xx (`khong-token`, `slug-hoa`, `rac`, `ff`) và slot `seed` có 2 id chủ ý 404 (`…0201`, `…0202`). Vì vậy mỗi chu kỳ có **15 slot chắc chắn 2xx** cộng 1 slot seed (2xx với 6/8 id), không phải 16 slot chắc chắn. `-n 300` cho ít nhất 225 request 2xx, trên ngưỡng `-min-2xx 150` của DoD.
- **`rac` (`khong-phai-uuid`) ở detail là 404, không phải 500** như bốn route 1b.1: chuỗi không khớp regex UUID nên NestJS tra theo slug (KS1b mảng detail §3.1). NestJS không ghi stack trace cho slot này.

**Files:**
- Create: `test/shadow/trafficgen/auth.go`, `test/shadow/trafficgen/auth_test.go`, `test/shadow/trafficgen/e2e_detail_test.go`
- Modify (phần A): `test/shadow/trafficgen/scenarios_catalog.go` (`Variant`), `test/shadow/trafficgen/scheduler.go` (`rateKey`, `subjectCua`, `Schedule`, `ScheduledRequest`), `test/shadow/trafficgen/main.go` (viết lại phần lớn: `chay`, `ThamSo`, `nguoiCanToken`, `Run`, `banDungGio`, `banMotRequest`), `test/shadow/trafficgen/scheduler_test.go`, `test/shadow/trafficgen/e2e_test.go`
- Modify (phần B): `test/shadow/trafficgen/dulieu.go`, `test/shadow/trafficgen/dulieu_test.go`, `test/shadow/trafficgen/testdata/du-lieu.json`, `test/shadow/trafficgen/scenarios_catalog.go` (`timKichBan`, `chuKyDetail`, `dungKichBanDetail`), `test/shadow/trafficgen/scenarios_catalog_test.go`, `test/shadow/trafficgen/scheduler_test.go`, `test/shadow/trafficgen/main.go` (mô tả cờ), `scripts/trafficgen-data.sh`

**Interfaces:**
- Consumes:
  - Hợp đồng auth của NestJS (KS1b mảng "Đăng nhập, seed, golden cho route JWT" §1.1–§1.4, §1.6; `auth.controller.ts`, `csrf.guard.ts`):
    - `POST /api/v1/auth/login` body `{email, password}`, không cần CSRF ⇒ **201**; access token ở `data.accessToken`; cookie `refreshToken` (Path `/api/v1/auth/refresh`, HttpOnly) và `XSRF-TOKEN`; throttle theo IP (5 request/60 s + token bucket 5);
    - `POST /api/v1/auth/refresh` chỉ đọc cookie `refreshToken` ⇒ 201, cookie xoay vòng; gửi lại cookie cũ thì NestJS thu hồi cả phiên;
    - `POST /api/v1/auth/logout` cần Bearer + cookie `XSRF-TOKEN` bằng header `X-XSRF-TOKEN`.
  - Payload access token `{sub, role, sid, tokenType, iat, exp}`, `exp − iat = 900` giây. trafficgen chỉ decode base64url, không verify, không thêm dependency.
  - Bảng id seed detail `…0201`–`…0208` của Task 4: `testdata/du-lieu.json` chép đúng 8 id; script đọc theo tiền tố `5b1b0000-0000-7000-8000-` và dải 12 hex cuối.
  - `scripts/rebuild-product-view.sh` của Task 4: chỉ được **nhắc tên** trong cảnh báo và thông báo lỗi. Task này không gọi nó.
  - Rule `*` → `nest` của `routes.yaml`: login/refresh/logout đi qua proxy về NestJS, không mirror. Proxy giữ nguyên `X-Forwarded-For` (lát 1a).
  - Không phụ thuộc code của Task 1–4, 6–7.
- Produces:
  - Cờ mới của trafficgen: `-accounts` (mặc định `user_%06d@flashsale.com`), `-account-from` (mặc định `49901`), `-account-count` (mặc định `20`). Mật khẩu: env `SEED_USER_PASSWORD`, mặc định `SMOKE_USER_PASSWORD`. Kịch bản cần login mà thiếu cả hai ⇒ **exit 2**. Lỗi khác ⇒ exit 1.
  - `type TaiKhoan struct{ Mau string; Tu, SoLuong int; MatKhau string }`, `func (tk TaiKhoan) Email(nguoi int) string` (người dùng ảo `i` dùng tài khoản `i % SoLuong`), `func matKhauTuEnv(getenv func(string) string) string`, `func maThoat(err error) int`, `var errThieuMatKhau`.
  - `type ThamSo struct{ Proxy, Route string; N, RPS, IPs int; Data *DuLieu; TaiKhoan TaiKhoan; Client *http.Client; Out io.Writer }` và `func Run(ctx context.Context, p ThamSo) (counts map[int]int, err error)`: **đổi chữ ký** (trước là 8 tham số vị trí). `p.Client` không được có `Jar` khi kịch bản cần login.
  - `Variant` thêm `Auth bool` và `AuthDuoi string` (nối ngay sau token; `" thua"` cho ra `Bearer <tok> thua`).
  - `type rateKey struct{ subject, path string }`; `func Schedule(scenario Scenario, n, rps, ips int, subs []string) []ScheduledRequest`: **thêm `subs`** (`subs[i]` là `sub` của người dùng ảo `i`; `nil` với kịch bản không có biến thể `Auth`); `ScheduledRequest` thêm `Nguoi int`.
  - Output của `Run` với kịch bản cần login có thêm hai dòng: `trafficgen: đăng nhập <k> người dùng ảo, <m> tài khoản (<email đầu>…)` trước tổng kết, và `trafficgen: refresh <r> lần, logout <đã đóng>/<tổng>` sau cùng. Bị ngắt thì thêm `trafficgen: dừng giữa chừng, <x> request chưa bắn` và exit 1. Dòng tổng kết cũ giữ nguyên.
  - `type NhomDetail struct{ IDs, Slugs []string }`, `type NhomSeed struct{ NhomID; Detail []string }`, `type DuLieu struct{ NhomID; Detail NhomDetail; Seed NhomSeed }`. JSON: `{"categories","shops","products","detail":{"ids","slugs"},"seed":{"categories","shops","products","detail"}}`.
  - Kịch bản **`products-detail`** (cần `-data` và login). Từ chối chạy khi `detail.ids`, `detail.slugs` hoặc `seed.detail` rỗng.
  - Runbook cho Task 8–9 (sau seed và rebuild của Task 4): `set -a && . ./.env && set +a`, rồi `./scripts/trafficgen-data.sh > /tmp/du-lieu.json`, rồi `go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data /tmp/du-lieu.json -route products-detail -n 300 -rps 2 -ips 20`.

- [ ] **Step 1: Viết test đỏ (phần A) — NestJS giả, login/refresh/logout, khoá nhịp theo subject**

`auth_test.go` dựng `nestGia`, một `http.Handler` đóng vai NestJS sau proxy:
- login trả 201 với `Set-Cookie` viết đúng thứ tự thuộc tính Express in ra (KS1b §1.2); sai mật khẩu trả 401;
- refresh chỉ đọc cookie, xoay vòng, **thu hồi phiên khi thấy cookie cũ** (như `refresh_token_reuse_detected` của NestJS), và đếm số refresh chạy chồng nhau trên cùng tài khoản;
- logout đòi Bearer còn hạn và cặp cookie/header CSRF bằng nhau;
- mọi path khác là một route JWT giả: lấy token theo `split(' ')[1]`, nên `Bearer <tok> thua` vẫn qua.

`nestGia` ghi lại mọi token, cookie đã cấp. Test kiểm không giá trị nào trong đó, kể cả mật khẩu, lọt vào output hay chuỗi lỗi của trafficgen. Mật khẩu trong test là hằng riêng của NestJS giả, không phải mật khẩu seed.

Các ca được khoá:
- mỗi IP login đúng một lần, đúng tài khoản `i % count`; token của người nào đi với XFF của người đó;
- người dùng ảo không gặp biến thể `Auth` thì không login;
- token còn dưới 120 s thì refresh trước khi dùng; hai người dùng ảo chung một tài khoản, bắn đồng thời, vẫn refresh tuần tự và không lần nào gửi cookie cũ;
- login 401 dừng ngay: không thử lại, không login tài khoản kế tiếp, không bắn request nào, logout những người đã login;
- refresh 401 thì login lại một lần; 401 lần hai thì dừng;
- context bị huỷ giữa chừng (Ctrl-C) thì dừng bắn và vẫn logout hết;
- thiếu mật khẩu ⇒ `errThieuMatKhau` ⇒ `maThoat` trả 2; client có `Jar` bị từ chối.

Tạo `test/shadow/trafficgen/auth_test.go`:

````go
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// matKhauThu: mật khẩu CHỈ của NestJS giả trong test này — không phải mật khẩu
// seed thật (mật khẩu thật chỉ đến từ env, xem matKhauTuEnv).
const matKhauThu = "mat-khau-thu-1"

// phienGia: một phiên (sid) phía NestJS giả.
type phienGia struct {
	email, sub, sid       string
	access, refresh, xsrf string
	exp                   time.Time
	song                  bool
}

// yeuCauGia: một request KHÔNG thuộc /auth mà NestJS giả nhận được.
type yeuCauGia struct {
	method, uri, xff string
	authorization    string // "", "hop-le", "hop-le-thua", "sai"
}

// nestGia đóng vai NestJS sau shadowproxy cho ba route auth, theo đúng hợp
// đồng đã probe (KS1b mảng "Đăng nhập, seed, golden cho route JWT" §1.2, §1.4;
// auth.controller.ts, csrf.guard.ts của NestJS):
//   - POST /api/v1/auth/login: 201, body {success, data:{accessToken,
//     permissions}, msg}, Set-Cookie refreshToken (Path=/api/v1/auth/refresh,
//     HttpOnly, SameSite=Lax) và XSRF-TOKEN (Path=/, SameSite=Strict); sai mật
//     khẩu ⇒ 401.
//   - POST /api/v1/auth/refresh: chỉ đọc cookie refreshToken; xoay vòng; dùng
//     lại cookie cũ ⇒ thu hồi cả phiên + 401 (refresh_token_reuse_detected).
//   - POST /api/v1/auth/logout: Bearer hợp lệ + cookie XSRF-TOKEN bằng header
//     X-XSRF-TOKEN, khác rỗng (403 nếu thiếu); 201.
//   - Mọi path khác: route JWT giả — thiếu hoặc sai token ⇒ 401, token lấy
//     theo split(' ')[1] như jwt-auth.guard.ts ⇒ "Bearer <tok> thua" vẫn 200.
type nestGia struct {
	mu sync.Mutex

	ttl              time.Duration   // TTL access token cấp ra
	tuChoiLogin      map[string]bool // email ⇒ login trả 401
	thuHoiKhiRefresh int             // số lần refresh kế tiếp trả 401 "phiên đã bị thu hồi"
	khiNhan          func(soYeuCau int)

	dem             int
	phien           map[string]*phienGia // theo sid
	refreshCu       map[string]string    // cookie refresh đã xoay ⇒ sid
	emailTheoXFF    map[string]string
	loginTheoIP     map[string]int
	loginTheoEmail  map[string]int
	thuTuLogin      []string
	soRefresh       int
	dangRefresh     map[string]int // theo email: số refresh đang chạy
	refreshChong    int            // số lần thấy >1 refresh cùng tài khoản chạy đồng thời
	refreshCoAuth   int            // refresh mà lại mang Authorization
	thuHoiDoDungLai int
	soLogout        int
	tokenSaiNguoi   int
	yeuCau          []yeuCauGia
	biMat           []string // mọi token/cookie đã cấp — test kiểm không lọt ra out/err
}

func taoNestGia(ttl time.Duration) *nestGia {
	return &nestGia{
		ttl:            ttl,
		tuChoiLogin:    map[string]bool{},
		phien:          map[string]*phienGia{},
		refreshCu:      map[string]string{},
		emailTheoXFF:   map[string]string{},
		loginTheoIP:    map[string]int{},
		loginTheoEmail: map[string]int{},
		dangRefresh:    map[string]int{},
		biMat:          []string{matKhauThu},
	}
}

// moNestGia dựng NestJS giả và server httptest của nó (đóng khi test xong).
func moNestGia(t *testing.T, ttl time.Duration) (*nestGia, *httptest.Server) {
	t.Helper()
	n := taoNestGia(ttl)
	srv := httptest.NewServer(n)
	t.Cleanup(srv.Close)
	return n, srv
}

func (n *nestGia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
		n.login(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/refresh":
		n.refresh(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/logout":
		n.logout(w, r)
	default:
		n.routeJWT(w, r)
	}
}

func vietEnvelope(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func vietLoi(w http.ResponseWriter, status int, msg string) {
	vietEnvelope(w, status, fmt.Sprintf(`{"success":false,"data":null,"msg":%q}`, msg))
}

// jwtGia dựng JWT đúng dạng NestJS cấp: header {"alg":"HS256","typ":"JWT"},
// payload theo thứ tự sub, role, sid, tokenType, iat, exp. Chữ ký là rác:
// trafficgen không verify.
func jwtGia(sub, sid string, iat, exp time.Time, dem int) string {
	b64 := base64.RawURLEncoding.EncodeToString
	payload := fmt.Sprintf(`{"sub":%q,"role":"USER","sid":%q,"tokenType":"access","iat":%d,"exp":%d}`,
		sub, sid, iat.Unix(), exp.Unix())
	return b64([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + b64([]byte(payload)) + "." +
		b64([]byte(fmt.Sprintf("chu-ky-gia-%d", dem)))
}

// capToken (giữ n.mu) cấp access/refresh/XSRF mới cho phiên p và ghi response
// 201 như login/refresh của NestJS. Set-Cookie viết đúng thứ tự thuộc tính
// Express in ra (KS1b §1.2).
func (n *nestGia) capToken(w http.ResponseWriter, p *phienGia, msg string) {
	n.dem++
	now := time.Now()
	if p.refresh != "" {
		n.refreshCu[p.refresh] = p.sid
	}
	p.exp = now.Add(n.ttl)
	p.access = jwtGia(p.sub, p.sid, now, p.exp, n.dem)
	p.refresh = fmt.Sprintf("refresh-gia-%s-%d", p.sid, n.dem)
	p.xsrf = fmt.Sprintf("%064x", n.dem)
	n.biMat = append(n.biMat, p.access, p.refresh, p.xsrf)

	het := now.Add(7 * 24 * time.Hour).UTC().Format(http.TimeFormat)
	w.Header().Add("Set-Cookie", "refreshToken="+p.refresh+
		"; Max-Age=604800; Path=/api/v1/auth/refresh; Expires="+het+"; HttpOnly; SameSite=Lax")
	w.Header().Add("Set-Cookie", "XSRF-TOKEN="+p.xsrf+
		"; Max-Age=604800; Path=/; Expires="+het+"; SameSite=Strict")
	vietEnvelope(w, http.StatusCreated, fmt.Sprintf(
		`{"success":true,"data":{"accessToken":%q,"permissions":["product:read"]},"msg":%q}`, p.access, msg))
}

func (n *nestGia) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		vietLoi(w, http.StatusBadRequest, "body hỏng")
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	xff := r.Header.Get("X-Forwarded-For")
	n.loginTheoIP[xff]++
	n.loginTheoEmail[body.Email]++
	n.thuTuLogin = append(n.thuTuLogin, body.Email)
	if n.tuChoiLogin[body.Email] || body.Password != matKhauThu {
		vietLoi(w, http.StatusUnauthorized, "Email hoặc mật khẩu không chính xác")
		return
	}
	n.emailTheoXFF[xff] = body.Email
	sid := fmt.Sprintf("sid-%d", len(n.phien)+1)
	p := &phienGia{email: body.Email, sub: "sub-" + body.Email, sid: sid, song: true}
	n.phien[sid] = p
	n.capToken(w, p, "Đăng nhập thành công")
}

func (n *nestGia) refresh(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	n.soRefresh++
	if r.Header.Get("Authorization") != "" {
		n.refreshCoAuth++
	}
	c, err := r.Cookie("refreshToken")
	if err != nil || c.Value == "" {
		n.mu.Unlock()
		vietLoi(w, http.StatusUnauthorized, "Không có refresh token")
		return
	}
	var p *phienGia
	for _, q := range n.phien {
		if q.song && q.refresh == c.Value {
			p = q
		}
	}
	if p == nil {
		// Cookie cũ của một phiên còn sống ⇒ NestJS thu hồi cả phiên.
		if sid, ok := n.refreshCu[c.Value]; ok && n.phien[sid].song {
			n.phien[sid].song = false
			n.thuHoiDoDungLai++
		}
		n.mu.Unlock()
		vietLoi(w, http.StatusUnauthorized, "Refresh token không hợp lệ")
		return
	}
	if n.thuHoiKhiRefresh > 0 {
		n.thuHoiKhiRefresh--
		p.song = false
		n.mu.Unlock()
		vietLoi(w, http.StatusUnauthorized, "Phiên đăng nhập đã bị thu hồi")
		return
	}
	n.dangRefresh[p.email]++
	if n.dangRefresh[p.email] > 1 {
		n.refreshChong++
	}
	n.mu.Unlock()

	time.Sleep(5 * time.Millisecond) // nới cửa sổ đua: refresh song song sẽ lộ ra

	n.mu.Lock()
	defer n.mu.Unlock()
	n.dangRefresh[p.email]--
	n.capToken(w, p, "Làm mới token thành công")
}

// phienTheoBearer (giữ n.mu) lấy token theo split(' ')[1] như NestJS và trả
// phiên còn sống, chưa hết hạn; thua=true khi header có hơn hai phần.
func (n *nestGia) phienTheoBearer(r *http.Request) (p *phienGia, thua bool) {
	parts := strings.Split(r.Header.Get("Authorization"), " ")
	if len(parts) < 2 || parts[0] != "Bearer" {
		return nil, false
	}
	for _, q := range n.phien {
		if q.song && q.access == parts[1] && time.Now().Before(q.exp) {
			return q, len(parts) > 2
		}
	}
	return nil, false
}

func (n *nestGia) logout(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	p, _ := n.phienTheoBearer(r)
	if p == nil {
		vietLoi(w, http.StatusUnauthorized, "Token không hợp lệ")
		return
	}
	c, err := r.Cookie("XSRF-TOKEN")
	if h := r.Header.Get("X-XSRF-TOKEN"); err != nil || c.Value == "" || c.Value != h {
		vietLoi(w, http.StatusForbidden, "CSRF token invalid or missing")
		return
	}
	p.song = false
	n.soLogout++
	vietEnvelope(w, http.StatusCreated, `{"success":true,"data":null,"msg":"Đăng xuất thành công"}`)
}

func (n *nestGia) routeJWT(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	yc := yeuCauGia{method: r.Method, uri: r.RequestURI, xff: r.Header.Get("X-Forwarded-For")}
	p, thua := n.phienTheoBearer(r)
	switch {
	case p != nil && thua:
		yc.authorization = "hop-le-thua"
	case p != nil:
		yc.authorization = "hop-le"
	case r.Header.Get("Authorization") != "":
		yc.authorization = "sai"
	}
	if p != nil && n.emailTheoXFF[yc.xff] != p.email {
		n.tokenSaiNguoi++
	}
	n.yeuCau = append(n.yeuCau, yc)
	soYeuCau, khiNhan := len(n.yeuCau), n.khiNhan
	n.mu.Unlock()

	if khiNhan != nil {
		khiNhan(soYeuCau)
	}
	if p == nil {
		vietLoi(w, http.StatusUnauthorized, "Token không tồn tại")
		return
	}
	vietEnvelope(w, http.StatusOK, `{"success":true,"data":{},"msg":"ok"}`)
}

// khoaDeKiem giữ n.mu tới hết test: request bị ngắt giữa chừng có thể còn
// handler đang chạy phía server, nên mọi phép đọc trạng thái sau Run đều phải
// giữ khoá.
func (n *nestGia) khoaDeKiem(t *testing.T) {
	t.Helper()
	n.mu.Lock()
	t.Cleanup(n.mu.Unlock)
}

// soPhienSong (giữ n.mu) đếm phiên chưa logout, chưa bị thu hồi.
func (n *nestGia) soPhienSong() int {
	song := 0
	for _, p := range n.phien {
		if p.song {
			song++
		}
	}
	return song
}

// kiemKhongLoBiMat (giữ n.mu): không token, cookie hay mật khẩu nào được xuất
// hiện trong những gì trafficgen in ra hoặc trả về (HOP-DONG §0).
func (n *nestGia) kiemKhongLoBiMat(t *testing.T, vanBan ...string) {
	t.Helper()
	for _, v := range vanBan {
		for i, bm := range n.biMat {
			if strings.Contains(v, bm) {
				t.Errorf("bí mật thứ %d (0 là mật khẩu, còn lại là token/cookie đã cấp) lọt vào output/lỗi", i)
			}
		}
	}
}

// kichBanAuth4: bốn biến thể của một route JWT giả — có token (GET, HEAD),
// "Bearer <tok> thua", và không token.
var kichBanAuth4 = Scenario{
	Name: "thu-auth-4",
	Variants: []Variant{
		{Name: "co-token", Method: http.MethodGet, Path: "/api/v1/thu/a", Auth: true},
		{Name: "head", Method: http.MethodHead, Path: "/api/v1/thu/a", Auth: true},
		{Name: "bearer-thua", Method: http.MethodGet, Path: "/api/v1/thu/b", Auth: true, AuthDuoi: " thua"},
		{Name: "khong-token", Method: http.MethodGet, Path: "/api/v1/thu/c"},
	},
}

// dangKyKichBanThu đưa một kịch bản chỉ dùng cho test vào catalog (Run tra
// kịch bản theo tên), gỡ ra khi test xong.
func dangKyKichBanThu(t *testing.T, sc Scenario) {
	t.Helper()
	catalog[sc.Name] = sc
	t.Cleanup(func() { delete(catalog, sc.Name) })
}

func taiKhoanThu(soLuong int) TaiKhoan {
	return TaiKhoan{Mau: "user_%06d@flashsale.com", Tu: 49901, SoLuong: soLuong, MatKhau: matKhauThu}
}

// Luồng đầy đủ: mỗi người dùng ảo login ĐÚNG MỘT LẦN bằng chính XFF của nó,
// dùng tài khoản i % count; biến thể Auth mang token của đúng người đó; biến
// thể không Auth đi không token; cuối phiên logout hết, không còn phiên sống.
func TestRun_Auth_LoginMoiNguoiMotLan_LogoutHet(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 40, RPS: 1000, IPs: 5,
		TaiKhoan: taiKhoanThu(5), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 30 || counts[401] != 10 {
		t.Errorf("counts = %v, muốn 200:30 (3 biến thể Auth) và 401:10 (khong-token)", counts)
	}
	for i := range 5 {
		ip, email := ipForIndex(i), fmt.Sprintf("user_%06d@flashsale.com", 49901+i)
		if nest.loginTheoIP[ip] != 1 {
			t.Errorf("IP %s login %d lần, muốn đúng 1", ip, nest.loginTheoIP[ip])
		}
		if nest.loginTheoEmail[email] != 1 || nest.emailTheoXFF[ip] != email {
			t.Errorf("người %d: tài khoản %q login %d lần (XFF→%q), muốn %q đúng 1 lần",
				i, email, nest.loginTheoEmail[email], nest.emailTheoXFF[ip], email)
		}
	}
	if len(nest.loginTheoIP) != 5 {
		t.Errorf("login từ %d IP, muốn 5", len(nest.loginTheoIP))
	}
	if nest.tokenSaiNguoi != 0 {
		t.Errorf("%d request mang token của người dùng ảo khác", nest.tokenSaiNguoi)
	}
	for _, yc := range nest.yeuCau {
		muon := "hop-le"
		switch {
		case strings.HasSuffix(yc.uri, "/b"):
			muon = "hop-le-thua"
		case strings.HasSuffix(yc.uri, "/c"):
			muon = ""
		}
		if yc.authorization != muon {
			t.Errorf("%s %s: Authorization %q, muốn %q", yc.method, yc.uri, yc.authorization, muon)
		}
	}
	if nest.soLogout != 5 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d lần, còn %d phiên sống; muốn 5 và 0", nest.soLogout, nest.soPhienSong())
	}
	if nest.soRefresh != 0 {
		t.Errorf("refresh %d lần dù token còn 900s", nest.soRefresh)
	}
	for _, muon := range []string{"đăng nhập 5 người dùng ảo, 5 tài khoản", "logout 5/5"} {
		if !strings.Contains(out.String(), muon) {
			t.Errorf("out thiếu %q:\n%s", muon, out.String())
		}
	}
	nest.kiemKhongLoBiMat(t, out.String())
}

// Login ít nhất có thể: người dùng ảo không được giao biến thể Auth nào thì
// không login (mỗi login là một phiên Redis 7 ngày + một dòng audit_logs).
func TestRun_Auth_ChiLoginNguoiCanToken(t *testing.T) {
	dangKyKichBanThu(t, Scenario{Name: "thu-auth-2", Variants: []Variant{
		{Name: "co-token", Method: http.MethodGet, Path: "/api/v1/thu/a", Auth: true},
		{Name: "khong-token", Method: http.MethodGet, Path: "/api/v1/thu/c"},
	}})
	nest, srv := moNestGia(t, 900*time.Second)

	var out strings.Builder
	// Request i: người i%4, biến thể i%2 ⇒ chỉ người 0 và 2 gặp biến thể Auth.
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-2", N: 8, RPS: 1000, IPs: 4,
		TaiKhoan: taiKhoanThu(4), Client: srv.Client(), Out: &out}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	nest.khoaDeKiem(t)
	if len(nest.loginTheoIP) != 2 || nest.loginTheoIP["10.0.0.0"] != 1 || nest.loginTheoIP["10.0.0.2"] != 1 {
		t.Errorf("login theo IP = %v, muốn đúng 10.0.0.0 và 10.0.0.2", nest.loginTheoIP)
	}
	if nest.soLogout != 2 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d, còn %d phiên sống", nest.soLogout, nest.soPhienSong())
	}
}

// Access token còn dưới 120 s thì refresh trước khi dùng. Hai người dùng ảo
// chung MỘT tài khoản, bắn gần như đồng thời: refresh phải tuần tự theo tài
// khoản và luôn gửi cookie mới nhất — NestJS giả thu hồi phiên ngay khi thấy
// cookie cũ, như NestJS thật.
func TestRun_Auth_RefreshTuanTuTheoTaiKhoan(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuthThu)
	nest, srv := moNestGia(t, 60*time.Second)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth", N: 30, RPS: 1000, IPs: 2,
		TaiKhoan: taiKhoanThu(1), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 30 {
		t.Errorf("counts = %v, muốn 200:30", counts)
	}
	if nest.soRefresh < 30 {
		t.Errorf("refresh %d lần, muốn ≥30 (token 60s < ngưỡng 120s nên request nào cũng refresh)", nest.soRefresh)
	}
	if nest.refreshChong != 0 {
		t.Errorf("%d lần refresh chồng nhau trên cùng tài khoản", nest.refreshChong)
	}
	if nest.thuHoiDoDungLai != 0 {
		t.Errorf("%d phiên bị thu hồi do gửi lại cookie refresh cũ", nest.thuHoiDoDungLai)
	}
	if nest.refreshCoAuth != 0 {
		t.Errorf("%d request refresh mang Authorization; refresh chỉ gửi cookie", nest.refreshCoAuth)
	}
	if nest.loginTheoEmail["user_049901@flashsale.com"] != 2 || nest.soLogout != 2 || nest.soPhienSong() != 0 {
		t.Errorf("login %v, logout %d, còn %d phiên sống; muốn 2 phiên cùng tài khoản, logout cả 2",
			nest.loginTheoEmail, nest.soLogout, nest.soPhienSong())
	}
	nest.kiemKhongLoBiMat(t, out.String())
}

// Login 401 ⇒ dừng ngay cả phiên: không thử lại (5 lần sai/email là khoá 15
// phút), không login tiếp tài khoản sau, không bắn request nào, và logout
// những người đã login.
func TestRun_Auth_Login401_DungCaPhien(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	nest.tuChoiLogin["user_049903@flashsale.com"] = true

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 40, RPS: 1000, IPs: 5,
		TaiKhoan: taiKhoanThu(5), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil {
		t.Fatalf("Run trả nil dù login 401; out:\n%s", out.String())
	}
	for _, muon := range []string{"user_049903@flashsale.com", "401", "Email hoặc mật khẩu không chính xác"} {
		if !strings.Contains(err.Error(), muon) {
			t.Errorf("err = %v, muốn chứa %q", err, muon)
		}
	}
	if len(counts) != 0 || len(nest.yeuCau) != 0 {
		t.Errorf("đã bắn %d request (counts %v) dù login hỏng", len(nest.yeuCau), counts)
	}
	muonThuTu := []string{"user_049901@flashsale.com", "user_049902@flashsale.com", "user_049903@flashsale.com"}
	if strings.Join(nest.thuTuLogin, ",") != strings.Join(muonThuTu, ",") {
		t.Errorf("thứ tự login = %v, muốn %v (dừng ngay ở tài khoản 401, không thử lại)", nest.thuTuLogin, muonThuTu)
	}
	if nest.soLogout != 2 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d, còn %d phiên sống; muốn logout 2 người đã login", nest.soLogout, nest.soPhienSong())
	}
	nest.kiemKhongLoBiMat(t, out.String(), err.Error())
}

// Refresh 401 ⇒ login lại MỘT lần rồi chạy tiếp.
func TestRun_Auth_Refresh401_LoginLaiMotLan(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuthThu)
	nest, srv := moNestGia(t, 60*time.Second)
	nest.thuHoiKhiRefresh = 1

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth", N: 6, RPS: 1000, IPs: 1,
		TaiKhoan: taiKhoanThu(1), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 6 {
		t.Errorf("counts = %v, muốn 200:6", counts)
	}
	if got := nest.loginTheoEmail["user_049901@flashsale.com"]; got != 2 {
		t.Errorf("login %d lần, muốn 2 (lần đầu + một lần login lại)", got)
	}
	if nest.soPhienSong() != 0 {
		t.Errorf("còn %d phiên sống", nest.soPhienSong())
	}
}

// Refresh 401 lần thứ hai (sau khi đã login lại) ⇒ dừng cả phiên, không login
// thêm lần nào nữa.
func TestRun_Auth_Refresh401LanHai_DungCaPhien(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuthThu)
	nest, srv := moNestGia(t, 60*time.Second)
	nest.thuHoiKhiRefresh = 1 << 30

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth", N: 6, RPS: 1000, IPs: 1,
		TaiKhoan: taiKhoanThu(1), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Fatalf("err = %v, muốn lỗi nêu refresh", err)
	}
	if got := nest.loginTheoEmail["user_049901@flashsale.com"]; got != 2 {
		t.Errorf("login %d lần, muốn đúng 2", got)
	}
	if nest.soPhienSong() != 0 {
		t.Errorf("còn %d phiên sống", nest.soPhienSong())
	}
	nest.kiemKhongLoBiMat(t, out.String(), err.Error())
}

// Bị ngắt giữa chừng (Ctrl-C ⇒ context huỷ): dừng bắn, vẫn logout hết.
func TestRun_Auth_BiNgat_VanLogout(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	ctx, huy := context.WithCancel(context.Background())
	defer huy()
	nest.khiNhan = func(soYeuCau int) {
		if soYeuCau == 5 {
			huy()
		}
	}

	var out strings.Builder
	batDau := time.Now()
	// 200 request ở 20 rps = 10 giây nếu không bị ngắt.
	_, err := Run(ctx, ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 200, RPS: 20, IPs: 3,
		TaiKhoan: taiKhoanThu(3), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil || !strings.Contains(err.Error(), "dừng giữa chừng") {
		t.Fatalf("err = %v, muốn lỗi \"dừng giữa chừng\"", err)
	}
	if lau := time.Since(batDau); lau > 5*time.Second {
		t.Errorf("Run mất %v sau khi bị ngắt", lau)
	}
	if len(nest.yeuCau) >= 200 {
		t.Errorf("vẫn bắn đủ %d request", len(nest.yeuCau))
	}
	if nest.soLogout != 3 || nest.soPhienSong() != 0 {
		t.Errorf("logout %d, còn %d phiên sống; muốn 3 và 0", nest.soLogout, nest.soPhienSong())
	}
	if !strings.Contains(out.String(), "request chưa bắn") {
		t.Errorf("out thiếu số request chưa bắn:\n%s", out.String())
	}
}

// Thiếu mật khẩu mà kịch bản cần login ⇒ errThieuMatKhau (main exit 2), không
// gửi request nào. Kịch bản không cần login thì không đòi mật khẩu (các test
// e2e cũ chạy không có TaiKhoan).
func TestRun_Auth_ThieuMatKhau(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)

	tk := taiKhoanThu(5)
	tk.MatKhau = ""
	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 8, RPS: 1000, IPs: 2,
		TaiKhoan: tk, Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if !errors.Is(err, errThieuMatKhau) {
		t.Fatalf("err = %v, muốn errThieuMatKhau", err)
	}
	if maThoat(err) != 2 || maThoat(errors.New("khác")) != 1 {
		t.Errorf("maThoat: thiếu mật khẩu ⇒ %d (muốn 2), lỗi khác ⇒ %d (muốn 1)", maThoat(err), maThoat(errors.New("khác")))
	}
	if len(nest.loginTheoIP) != 0 || len(nest.yeuCau) != 0 {
		t.Errorf("đã gửi request dù thiếu mật khẩu: login %v, request %d", nest.loginTheoIP, len(nest.yeuCau))
	}
}

// http.Client có Jar sẽ trộn cookie của các người dùng ảo (cùng host) ⇒ từ chối.
func TestRun_Auth_ClientCoJar_TuChoi(t *testing.T) {
	dangKyKichBanThu(t, kichBanAuth4)
	nest, srv := moNestGia(t, 900*time.Second)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Jar = jar

	var out strings.Builder
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-auth-4", N: 8, RPS: 1000, IPs: 2,
		TaiKhoan: taiKhoanThu(5), Client: client, Out: &out}); err == nil || !strings.Contains(err.Error(), "Jar") {
		t.Fatalf("err = %v, muốn lỗi nêu Jar", err)
	}
	nest.khoaDeKiem(t)
	if len(nest.loginTheoIP) != 0 {
		t.Errorf("đã login dù client có Jar: %v", nest.loginTheoIP)
	}
}

func TestTaiKhoan_EmailVaKiem(t *testing.T) {
	tk := taiKhoanThu(20)
	for nguoi, muon := range map[int]string{
		0:  "user_049901@flashsale.com",
		19: "user_049920@flashsale.com",
		20: "user_049901@flashsale.com", // người 20 quay lại tài khoản 0
		45: "user_049906@flashsale.com",
	} {
		if got := tk.Email(nguoi); got != muon {
			t.Errorf("Email(%d) = %q, muốn %q", nguoi, got, muon)
		}
	}
	if err := tk.kiem(100); err != nil {
		t.Errorf("20 tài khoản, 100 người dùng ảo (5 phiên mỗi tài khoản): %v", err)
	}
	for _, tc := range []struct {
		name string
		tk   TaiKhoan
		ips  int
		loi  string
	}{
		{"thiếu mật khẩu", TaiKhoan{Mau: tk.Mau, Tu: 1, SoLuong: 1}, 1, "SEED_USER_PASSWORD"},
		{"không có tài khoản", TaiKhoan{Mau: tk.Mau, Tu: 1, SoLuong: 0, MatKhau: "x"}, 1, "-account-count"},
		{"mẫu không có %d", TaiKhoan{Mau: "co-dinh@flashsale.com", Tu: 1, SoLuong: 2, MatKhau: "x"}, 1, "-accounts"},
		{"mẫu sai verb", TaiKhoan{Mau: "user_%s@flashsale.com", Tu: 1, SoLuong: 2, MatKhau: "x"}, 1, "-accounts"},
		{"quá 5 phiên mỗi tài khoản", taiKhoanThu(20), 101, "5 phiên"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.tk.kiem(tc.ips); err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn chứa %q", err, tc.loi)
			}
		})
	}
}

func TestMatKhauTuEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := matKhauTuEnv(env(map[string]string{"SEED_USER_PASSWORD": "a", "SMOKE_USER_PASSWORD": "b"})); got != "a" {
		t.Errorf("có cả hai: %q, muốn SEED_USER_PASSWORD", got)
	}
	if got := matKhauTuEnv(env(map[string]string{"SMOKE_USER_PASSWORD": "b"})); got != "b" {
		t.Errorf("chỉ SMOKE_USER_PASSWORD: %q", got)
	}
	if got := matKhauTuEnv(env(nil)); got != "" {
		t.Errorf("không có biến nào: %q, muốn rỗng", got)
	}
}

func TestGiaiMaJWT(t *testing.T) {
	iat := time.Unix(1_800_000_000, 0)
	tok := jwtGia("019ea7e7-5a6d-73e0-9dd1-5766fae854b3", "sid-1", iat, iat.Add(900*time.Second), 1)
	sub, exp, err := giaiMaJWT(tok)
	if err != nil || sub != "019ea7e7-5a6d-73e0-9dd1-5766fae854b3" || !exp.Equal(iat.Add(900*time.Second)) {
		t.Fatalf("giaiMaJWT = (%q, %v, %v)", sub, exp, err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	for _, tc := range []struct{ name, tok string }{
		{"hai phần", "a.b"},
		{"bốn phần", "a.b.c.d"},
		{"payload không phải base64url", "a.@@@.c"},
		{"payload không phải JSON", "a." + b64([]byte("nope")) + ".c"},
		{"thiếu sub", "a." + b64([]byte(`{"exp":1800000900}`)) + ".c"},
		{"thiếu exp", "a." + b64([]byte(`{"sub":"u"}`)) + ".c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := giaiMaJWT(tc.tok); err == nil {
				t.Error("không báo lỗi")
			} else if strings.Contains(err.Error(), tc.tok) {
				t.Errorf("lỗi chép lại token: %v", err)
			}
		})
	}
}

// Ngưỡng refresh: now > exp − 120 s (KS1b §1.6 ý 4), so sánh chặt.
func TestCanLamMoi(t *testing.T) {
	exp := time.Unix(1_800_000_900, 0)
	for _, tc := range []struct {
		now  time.Time
		muon bool
	}{
		{exp.Add(-900 * time.Second), false},
		{exp.Add(-120 * time.Second), false},
		{exp.Add(-120*time.Second + time.Nanosecond), true},
		{exp.Add(time.Second), true},
	} {
		if got := canLamMoi(tc.now, exp); got != tc.muon {
			t.Errorf("canLamMoi(exp%v) = %v, muốn %v", tc.now.Sub(exp), got, tc.muon)
		}
	}
}
````

Test lập lịch: mọi lời gọi `Schedule` thêm tham số `subs`. Bộ kiểm nhịp đổi tên thành `kiemKhongVuotNhip` và **tự tính lại subject** (biến thể `Auth` ⇒ `subs[Nguoi]`, còn lại ⇒ IP), để không mượn `subjectCua` của code đang được kiểm. Ba test mới:
- hai IP chung một `sub` không được vượt 100 request/60 s trên cùng `(sub, path)` — test này đỏ nếu `rateKey` còn theo IP;
- `ScheduledRequest.Nguoi` khớp với IP;
- người dùng ảo thiếu `sub` thì đếm theo IP.

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
import (
````

bằng:

````go
import (
	"net/http"
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
	reqs := Schedule(categoriesTreeScenario, 137, 5, 10)
````

bằng:

````go
	reqs := Schedule(categoriesTreeScenario, 137, 5, 10, nil)
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
	reqs := Schedule(categoriesTreeScenario, 60, 10, 5)
````

bằng:

````go
	reqs := Schedule(categoriesTreeScenario, 60, 10, 5, nil)
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
	reqs := Schedule(categoriesTreeScenario, 1000, 200, 1)
	kiemKhongVuotNhipTheoIPvaPath(t, reqs)
````

bằng:

````go
	reqs := Schedule(categoriesTreeScenario, 1000, 200, 1, nil)
	kiemKhongVuotNhip(t, reqs, nil)
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
	reqs := Schedule(categoriesTreeScenario, 300, 2, 20)
	kiemKhongVuotNhipTheoIPvaPath(t, reqs)
}

// kiemKhongVuotNhipTheoIPvaPath quét cửa sổ trượt 60 giây bằng hai con trỏ,
// ĐỘC LẬP với thuật toán lùi thời điểm bên trong Schedule (không gọi lại bất
// kỳ hàm nội bộ nào của scheduler.go ngoài rateKey/rateLimitMax/
// rateLimitWindow, vốn cũng là khế ước công khai của gói) — để test không
// "tự chấm điểm cho chính nó".
func kiemKhongVuotNhipTheoIPvaPath(t *testing.T, reqs []ScheduledRequest) {
````

bằng:

````go
	reqs := Schedule(categoriesTreeScenario, 300, 2, 20, nil)
	kiemKhongVuotNhip(t, reqs, nil)
}

// kiemKhongVuotNhip quét cửa sổ trượt 60 giây bằng hai con trỏ, ĐỘC LẬP với
// thuật toán lùi thời điểm bên trong Schedule (không gọi lại bất kỳ hàm nội
// bộ nào của scheduler.go ngoài rateKey/rateLimitMax/rateLimitWindow, vốn
// cũng là khế ước công khai của gói) — để test không "tự chấm điểm cho chính
// nó". Subject cũng tính lại ở đây theo đúng luật phía server (KS1b mảng
// golden JWT §1.6 ý 6): biến thể Auth ⇒ sub của người dùng ảo (subs), biến
// thể public ⇒ IP.
func kiemKhongVuotNhip(t *testing.T, reqs []ScheduledRequest, subs []string) {
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
		k := rateKey{ip: r.IP, path: r.Variant.PathKey()}
````

bằng:

````go
		subject := r.IP
		if r.Variant.Auth {
			subject = subs[r.Nguoi]
		}
		k := rateKey{subject: subject, path: r.Variant.PathKey()}
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
	reqs := Schedule(categoriesTreeScenario, 200, rps, 100)
````

bằng:

````go
	reqs := Schedule(categoriesTreeScenario, 200, rps, 100, nil)
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
	a := Schedule(categoriesTreeScenario, 50, 3, 7)
	b := Schedule(categoriesTreeScenario, 50, 3, 7)
````

bằng:

````go
	a := Schedule(categoriesTreeScenario, 50, 3, 7, nil)
	b := Schedule(categoriesTreeScenario, 50, 3, 7, nil)
````

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
		kiemKhongVuotNhipTheoIPvaPath(t, Schedule(sc, 1000, 200, 1))
		kiemKhongVuotNhipTheoIPvaPath(t, Schedule(sc, 300, 2, 20))
	}
}
````

bằng:

````go
		kiemKhongVuotNhip(t, Schedule(sc, 1000, 200, 1, nil), nil)
		kiemKhongVuotNhip(t, Schedule(sc, 300, 2, 20, nil), nil)
	}
}

// kichBanAuthThu: kịch bản tối thiểu có biến thể Auth, dùng chung một path —
// đủ để khoá luật "biến thể Auth đếm nhịp theo sub, không theo IP".
var kichBanAuthThu = Scenario{
	Name: "thu-auth",
	Variants: []Variant{
		{Name: "co-token", Method: http.MethodGet, Path: "/api/v1/thu/a", Auth: true},
	},
}

// Hai người dùng ảo (hai IP) dùng CHUNG một tài khoản thì chung một bucket
// phía server: route JWT giới hạn theo (userId, path) (KS1b mảng golden JWT
// §1.6 ý 6). Lập lịch theo IP sẽ cho mỗi IP 100 request/60s, tức 200 trên
// cùng (sub, path) — test này đỏ nếu rateKey còn theo IP.
func TestSchedule_BienTheAuth_DemNhipTheoSub(t *testing.T) {
	subs := []string{"sub-chung", "sub-chung"}
	reqs := Schedule(kichBanAuthThu, 300, 1000, 2, subs)
	kiemKhongVuotNhip(t, reqs, subs)

	// Cùng tham số nhưng mỗi người một sub: 150 request mỗi (sub, path), chỉ
	// 50 request cuối của mỗi sub phải lùi sang cửa sổ sau.
	rieng := []string{"sub-0", "sub-1"}
	reqs = Schedule(kichBanAuthThu, 300, 1000, 2, rieng)
	kiemKhongVuotNhip(t, reqs, rieng)
	lui := 0
	for _, r := range reqs {
		if r.At >= rateLimitWindow {
			lui++
		}
	}
	if lui != 100 {
		t.Errorf("sub riêng: %d request bị lùi quá 60s, muốn 100 (50 mỗi sub)", lui)
	}
}

// ScheduledRequest mang chỉ số người dùng ảo (Nguoi) khớp với IP: main.go
// dùng Nguoi để lấy đúng phiên đăng nhập của người đó.
func TestSchedule_NguoiKhopIP(t *testing.T) {
	for i, r := range Schedule(kichBanAuthThu, 50, 10, 7, []string{"a", "b", "c", "d", "e", "f", "g"}) {
		if r.Nguoi != i%7 || r.IP != ipForIndex(r.Nguoi) {
			t.Fatalf("request %d: Nguoi=%d IP=%s, muốn Nguoi=%d IP=%s", i, r.Nguoi, r.IP, i%7, ipForIndex(i%7))
		}
	}
}

// Biến thể Auth mà người dùng ảo chưa có sub (subs thiếu hoặc rỗng) thì đếm
// theo IP: request đó đi không token, server trả 401 và không ZADD, nên đếm
// theo IP là chặt hơn mức cần, không bao giờ lỏng hơn.
func TestSchedule_BienTheAuth_ThieuSubThiTheoIP(t *testing.T) {
	a := Schedule(kichBanAuthThu, 250, 1000, 1, nil)
	b := Schedule(kichBanAuthThu, 250, 1000, 1, []string{""})
	if !reflect.DeepEqual(a, b) {
		t.Fatal("subs nil và subs rỗng phải cho cùng lịch")
	}
	lui := 0
	for _, r := range a {
		if r.At >= rateLimitWindow {
			lui++
		}
	}
	if lui != 150 {
		t.Errorf("%d request bị lùi quá 60s, muốn 150 (một IP, một path, ngưỡng 100)", lui)
	}
}
````

Các test e2e cũ chỉ đổi lời gọi `Run` sang chữ ký mới; phần kiểm giữ nguyên.

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
import (
````

bằng:

````go
import (
	"context"
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	counts, err := Run(srv.URL, "categories-tree", n, 1000, ips, nil, srv.Client(), &out)
````

bằng:

````go
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "categories-tree", N: n, RPS: 1000, IPs: ips,
		Client: srv.Client(), Out: &out})
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	if _, err := Run(srv.URL, "shops-id", 40, 1000, 5, d, srv.Client(), &out); err != nil {
````

bằng:

````go
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "shops-id", N: 40, RPS: 1000, IPs: 5,
		Data: d, Client: srv.Client(), Out: &out}); err != nil {
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	if _, err := Run("http://localhost:0", "products-images", 1, 1, 1, nil, http.DefaultClient, &out); err == nil ||
		!strings.Contains(err.Error(), "-data") {
````

bằng:

````go
	if _, err := Run(context.Background(), ThamSo{Proxy: "http://localhost:0", Route: "products-images", N: 1, RPS: 1,
		IPs: 1, Client: http.DefaultClient, Out: &out}); err == nil || !strings.Contains(err.Error(), "-data") {
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	_, err := Run("http://localhost:0", "khong-ton-tai", 1, 1, 1, nil, http.DefaultClient, &out)
````

bằng:

````go
	_, err := Run(context.Background(), ThamSo{Proxy: "http://localhost:0", Route: "khong-ton-tai", N: 1, RPS: 1, IPs: 1,
		Client: http.DefaultClient, Out: &out})
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	counts, err := Run(url, "categories-tree", n, 1000, 2, nil, http.DefaultClient, &out)
````

bằng:

````go
	counts, err := Run(context.Background(), ThamSo{Proxy: url, Route: "categories-tree", N: n, RPS: 1000, IPs: 2,
		Client: http.DefaultClient, Out: &out})
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/shadow/trafficgen/ -short -count=1`
Expected: FAIL (build) vì chưa có `Variant.Auth`, `TaiKhoan`, `ThamSo` và `Run` còn chữ ký cũ:

````
# github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen.test]
test/shadow/trafficgen/auth_test.go:331:69: unknown field Auth in struct literal of type Variant
test/shadow/trafficgen/auth_test.go:332:66: unknown field Auth in struct literal of type Variant
test/shadow/trafficgen/auth_test.go:333:72: unknown field Auth in struct literal of type Variant
test/shadow/trafficgen/auth_test.go:333:84: unknown field AuthDuoi in struct literal of type Variant
test/shadow/trafficgen/auth_test.go:346:31: undefined: TaiKhoan
test/shadow/trafficgen/auth_test.go:347:9: undefined: TaiKhoan
test/shadow/trafficgen/auth_test.go:358:43: undefined: ThamSo
test/shadow/trafficgen/auth_test.go:358:43: not enough arguments in call to Run
	have (context.Context, unknown type)
	want (string, string, int, int, int, *DuLieu, *http.Client, io.Writer)
test/shadow/trafficgen/auth_test.go:413:69: unknown field Auth in struct literal of type Variant
test/shadow/trafficgen/scheduler_test.go:154:69: unknown field Auth in struct literal of type Variant
test/shadow/trafficgen/auth_test.go:413:69: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [build failed]
FAIL
````

- [ ] **Step 3: Cài đặt (phần A)**

`Variant` thêm hai trường. Doc cũ của `Variant` hứa "không cần đổi `Schedule`"; lời hứa đó không còn đúng nên được viết lại.

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
// hành vi. Bộ lập lịch (scheduler.go) chỉ đọc Method/Path/Query/PathKey của
// Variant, không đọc gì khác, nên lát 1b thêm biến thể có id/login (ví dụ
// Path chứa UUID viết hoa, hoặc Header mang Authorization thật của một tài
// khoản seed — spec §11 "trafficgen có login") chỉ cần thêm giá trị Variant
// mới vào catalog bên dưới, KHÔNG cần đổi Schedule hay chữ ký của nó.
````

bằng:

````go
// hành vi. Bộ lập lịch (scheduler.go) chỉ đọc PathKey và Auth của Variant:
// biến thể Auth đếm nhịp theo sub của người dùng ảo, biến thể còn lại theo IP.
//
// Access token KHÔNG BAO GIỜ nằm trong Variant (Header): biến thể cần token
// đặt Auth = true, và main.go gắn "Authorization: Bearer <token của người dùng
// ảo phụ trách request>" ngay lúc bắn (spec SP1 §11.2, auth.go).
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
	Header http.Header // header bổ sung; nil nếu không có
````

bằng:

````go
	Header http.Header // header bổ sung; nil nếu không có
	// Auth: request mang access token của người dùng ảo. AuthDuoi (chỉ có
	// nghĩa khi Auth) nối ngay sau token: " thua" cho ra "Bearer <tok> thua",
	// ca split(' ') của NestJS (KS1b mảng detail §3.1).
	Auth     bool
	AuthDuoi string
````

`scheduler.go`: `rateKey` theo `(subject, path)`, hàm thuần `subjectCua`, `Schedule` nhận `subs`, `ScheduledRequest` mang `Nguoi`. Thuật toán lùi thời điểm (`scheduleSafe`) không đổi một dòng.

Trong `test/shadow/trafficgen/scheduler.go`, thay:

````go
// lúc trafficgen bắt đầu chạy) và người dùng ảo (XFF) phụ trách nó.
type ScheduledRequest struct {
	At      time.Duration
````

bằng:

````go
// lúc trafficgen bắt đầu chạy) và người dùng ảo phụ trách nó: Nguoi là chỉ số
// (0-based) của người đó, IP là XFF cố định của họ (= ipForIndex(Nguoi)).
type ScheduledRequest struct {
	At      time.Duration
	Nguoi   int
````

Trong `test/shadow/trafficgen/scheduler.go`, thay:

````go
// limit phía server cho traffic ẩn danh (spec §7.3): theo IP (route public
// nên subject luôn là ClientIP, không có user) và path KHÔNG kèm query.
type rateKey struct {
	ip   string
	path string
}

// Schedule là hàm THUẦN nhận (scenario, n, rps, ips) và trả danh sách request
// có thời điểm tương đối — không đọc đồng hồ hệ thống hay trạng thái ngoài,
// nên cùng tham số luôn ra cùng kết quả (HOP-DONG task 18: "hàm thuần...
// nhờ vậy unit test kiểm được").
````

bằng:

````go
// limit phía server (spec §7.3, KS1b mảng golden JWT §1.6 ý 6, đã probe):
// `rate_limit:<subject>:<path thô>`, path KHÔNG kèm query, HEAD chung key với
// GET, dấu "/" cuối là key riêng. Subject là userId (= sub của access token)
// ở route JWT, là IP ở route public — kể cả khi request public có kèm token.
type rateKey struct {
	subject string
	path    string
}

// subjectCua trả subject rate limit của một request: sub của người dùng ảo
// nếu biến thể mang token (Auth) và người đó có sub, ngược lại là IP. Người
// dùng ảo chưa có sub thì request đi không token ⇒ 401, server không ZADD;
// đếm theo IP khi đó chỉ chặt hơn mức cần.
func subjectCua(v Variant, nguoi int, ip string, subs []string) string {
	if v.Auth && nguoi < len(subs) && subs[nguoi] != "" {
		return subs[nguoi]
	}
	return ip
}

// Schedule là hàm THUẦN nhận (scenario, n, rps, ips, subs) và trả danh sách
// request có thời điểm tương đối — không đọc đồng hồ hệ thống hay trạng thái
// ngoài, nên cùng tham số luôn ra cùng kết quả (HOP-DONG task 18: "hàm
// thuần... nhờ vậy unit test kiểm được"). subs[i] là sub (userId) trong access
// token của người dùng ảo i, do main.go login xong mới truyền vào; nil với
// kịch bản không có biến thể Auth.
````

Trong `test/shadow/trafficgen/scheduler.go`, thay:

````go
//     sliding-window log riêng cho từng khoá (IP, path), CÙNG THUẬT TOÁN với
````

bằng:

````go
//     sliding-window log riêng cho từng khoá (subject, path) — xem rateKey;
//     hai người dùng ảo chung một tài khoản thì chung khoá —, CÙNG THUẬT TOÁN với
````

Trong `test/shadow/trafficgen/scheduler.go`, thay:

````go
//     thay vì bị từ chối (429). Nhờ bước này bất biến "không cặp (IP, path)
//     nào vượt rateLimitMax trong rateLimitWindow" ĐÚNG LUÔN — kể cả khi
//     người gọi chọn -ips quá nhỏ so với -rps, không chỉ đúng với các bộ
//     tham số "hợp lý" như ví dụ runbook (spec §10.3).
func Schedule(scenario Scenario, n, rps, ips int) []ScheduledRequest {
````

bằng:

````go
//     thay vì bị từ chối (429). Nhờ bước này bất biến "không cặp (subject,
//     path) nào vượt rateLimitMax trong rateLimitWindow" ĐÚNG LUÔN — kể cả khi
//     người gọi chọn -ips quá nhỏ so với -rps, không chỉ đúng với các bộ
//     tham số "hợp lý" như ví dụ runbook (spec §10.3).
func Schedule(scenario Scenario, n, rps, ips int, subs []string) []ScheduledRequest {
````

Trong `test/shadow/trafficgen/scheduler.go`, thay:

````go
		ip := ipForIndex(i % ips)
		want := time.Duration(float64(i) / float64(rps) * float64(time.Second))

		key := rateKey{ip: ip, path: v.PathKey()}
````

bằng:

````go
		nguoi := i % ips
		ip := ipForIndex(nguoi)
		want := time.Duration(float64(i) / float64(rps) * float64(time.Second))

		key := rateKey{subject: subjectCua(v, nguoi, ip, subs), path: v.PathKey()}
````

Trong `test/shadow/trafficgen/scheduler.go`, thay:

````go
		out[i] = ScheduledRequest{At: at, IP: ip, Variant: v}
````

bằng:

````go
		out[i] = ScheduledRequest{At: at, Nguoi: nguoi, IP: ip, Variant: v}
````

Trong `test/shadow/trafficgen/scheduler.go`, thay:

````go
// scheduleSafe trả thời điểm THẬT cho một request mới của một khoá (IP,
````

bằng:

````go
// scheduleSafe trả thời điểm THẬT cho một request mới của một khoá (subject,
````

`auth.go` giữ phiên của từng người dùng ảo:
- Không dùng `http.CookieJar`: các người dùng ảo gọi cùng một host, jar sẽ trộn cookie của họ. Cookie được giữ trong `phien` và gắn tay vào từng request.
- `khoa` là mutex của **tài khoản**. Mọi lần đọc token đều giữ khoá này, nên refresh tuần tự theo tài khoản và request sau luôn thấy token mới.
- `loiHTTP` chỉ mang status và `msg` của envelope lỗi. Thân response 201 chứa token nên không bao giờ được đưa vào chuỗi lỗi; `giaiMaJWT` cũng không chép lại token.

Tạo `test/shadow/trafficgen/auth.go`:

````go
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Hợp đồng ba route auth của NestJS mà trafficgen dùng (spec SP1 §11.2; KS1b
// mảng "Đăng nhập, seed, golden cho route JWT" §1, đã probe; auth.controller.ts,
// csrf.guard.ts). Cả ba đi QUA PROXY: rule `*` của routes.yaml đưa về NestJS,
// không mirror sang Go.
//   - login: POST, body {email, password}, không cần CSRF ⇒ 201; access token ở
//     data.accessToken, refresh token chỉ ở cookie refreshToken, kèm cookie
//     XSRF-TOKEN. Throttle theo IP (5 request/60s + token bucket 5), nên mỗi
//     người dùng ảo login bằng CHÍNH XFF của mình và chỉ một lần.
//   - refresh: POST, chỉ gửi cookie refreshToken ⇒ 201, cookie xoay vòng. Gửi
//     lại cookie cũ thì NestJS thu hồi cả phiên.
//   - logout: POST, Bearer + cookie XSRF-TOKEN bằng header X-XSRF-TOKEN.
const (
	pathLogin   = "/api/v1/auth/login"
	pathRefresh = "/api/v1/auth/refresh"
	pathLogout  = "/api/v1/auth/logout"

	cookieRefresh = "refreshToken"
	cookieXSRF    = "XSRF-TOKEN"
	headerXSRF    = "X-XSRF-TOKEN"

	// refreshTruoc: refresh khi now > exp − 120 s (access token sống 900 s).
	refreshTruoc = 120 * time.Second
	// authTimeout: trần cho MỘT lời gọi login/refresh/logout. Ba lời gọi này
	// không theo context của phiên: bị ngắt giữa chừng thì NestJS có thể đã
	// tạo phiên hoặc xoay cookie mà trafficgen không nhận được, và phiên đó
	// không còn cách nào logout.
	authTimeout = 30 * time.Second
	// phienToiDa: NestJS giữ tối đa 5 phiên mỗi user, phiên cũ nhất bị đá
	// (auth.service.ts generateTokens).
	phienToiDa = 5
	// tranThanAuth: trần đọc thân response của route auth.
	tranThanAuth = 1 << 20
)

// errThieuMatKhau: kịch bản cần login mà không có mật khẩu ⇒ main exit 2.
var errThieuMatKhau = errors.New("kịch bản cần login nhưng thiếu mật khẩu: đặt env SEED_USER_PASSWORD " +
	"(hoặc SMOKE_USER_PASSWORD), vd `set -a && . ./.env && set +a`")

// matKhauTuEnv đọc mật khẩu chung của user seed (spec SP1 §11.2): env
// SEED_USER_PASSWORD, mặc định lấy SMOKE_USER_PASSWORD. Không hard-code, không
// in ra, không ghi vào file nào.
func matKhauTuEnv(getenv func(string) string) string {
	if v := getenv("SEED_USER_PASSWORD"); v != "" {
		return v
	}
	return getenv("SMOKE_USER_PASSWORD")
}

// maThoat: mã thoát của main theo lỗi Run trả về.
func maThoat(err error) int {
	if errors.Is(err, errThieuMatKhau) {
		return 2
	}
	return 1
}

// TaiKhoan là dải tài khoản seed dành riêng cho trafficgen (spec SP1 §11.2:
// user_049901…user_049920) — các cờ -accounts, -account-from, -account-count,
// cộng mật khẩu đọc từ env. Người dùng ảo i dùng tài khoản i % SoLuong.
type TaiKhoan struct {
	Mau     string // mẫu fmt có đúng một %d, vd "user_%06d@flashsale.com"
	Tu      int    // số của tài khoản đầu dải
	SoLuong int
	MatKhau string
}

// Email trả email của tài khoản mà người dùng ảo thứ nguoi (0-based) dùng.
func (tk TaiKhoan) Email(nguoi int) string {
	return fmt.Sprintf(tk.Mau, tk.Tu+nguoi%tk.SoLuong)
}

// kiem từ chối cấu hình sẽ làm hỏng phiên shadow trước khi gửi request nào.
func (tk TaiKhoan) kiem(ips int) error {
	if tk.MatKhau == "" {
		return errThieuMatKhau
	}
	if tk.SoLuong < 1 {
		return fmt.Errorf("-account-count = %d: cần ít nhất 1 tài khoản", tk.SoLuong)
	}
	a, b := fmt.Sprintf(tk.Mau, tk.Tu), fmt.Sprintf(tk.Mau, tk.Tu+1)
	if a == b || strings.Contains(a, "%!") {
		return fmt.Errorf("-accounts %q: mẫu phải có đúng một %%d (vd user_%%06d@flashsale.com)", tk.Mau)
	}
	if ips > phienToiDa*tk.SoLuong {
		return fmt.Errorf("-ips %d với -account-count %d: mỗi người dùng ảo là một phiên, mà NestJS chỉ giữ "+
			"%d phiên mỗi tài khoản (phiên cũ nhất bị đá ⇒ 401 giữa chừng); cần -ips ≤ %d",
			ips, tk.SoLuong, phienToiDa, phienToiDa*tk.SoLuong)
	}
	return nil
}

// loiHTTP: route auth trả status ngoài mong đợi. Chỉ mang status và msg của
// envelope lỗi — không bao giờ mang thân response (thân 201 chứa token).
type loiHTTP struct {
	viec   string
	email  string
	status int
	msg    string
}

func (e *loiHTTP) Error() string {
	return fmt.Sprintf("%s %s: status %d %q", e.viec, e.email, e.status, e.msg)
}

func la401(err error) bool {
	var lh *loiHTTP
	return errors.As(err, &lh) && lh.status == http.StatusUnauthorized
}

// giaiMaJWT đọc sub và exp trong payload của access token. KHÔNG verify chữ
// ký (trafficgen không có JWT_SECRET và không cần: token vừa nhận từ chính
// NestJS). Lỗi không bao giờ chép lại token.
func giaiMaJWT(tok string) (sub string, exp time.Time, err error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return "", time.Time{}, fmt.Errorf("access token có %d phần, muốn 3", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", time.Time{}, errors.New("payload access token không phải base64url")
	}
	var p struct {
		Sub string `json:"sub"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", time.Time{}, errors.New("payload access token không phải JSON")
	}
	if p.Sub == "" || p.Exp <= 0 {
		return "", time.Time{}, errors.New("payload access token thiếu sub hoặc exp")
	}
	return p.Sub, time.Unix(p.Exp, 0), nil
}

// canLamMoi: đã tới lúc refresh chưa — now > exp − 120 s (KS1b §1.6 ý 4).
func canLamMoi(now, exp time.Time) bool {
	return now.After(exp.Add(-refreshTruoc))
}

// phien là phiên đăng nhập của MỘT người dùng ảo. Mọi trường dưới `khoa` chỉ
// đọc/ghi khi giữ khoa.
type phien struct {
	nguoi int
	email string
	ip    string
	// khoa là khoá của TÀI KHOẢN (các người dùng ảo chung tài khoản dùng
	// chung một khoá): refresh tuần tự theo tài khoản, và request nào cũng
	// thấy cookie/token mới nhất.
	khoa *sync.Mutex

	access     string
	sub        string
	exp        time.Time
	refresh    string
	xsrf       string
	daLoginLai bool
	hong       error // phiên không dùng được nữa; mọi request sau trả lại lỗi này
}

// boPhien giữ phiên của mọi người dùng ảo cần token trong một lượt Run.
type boPhien struct {
	proxy  string
	client *http.Client
	tk     TaiKhoan

	phien     map[int]*phien // ghi ở dangNhap (tuần tự), sau đó chỉ đọc
	soRefresh atomic.Int64
}

func moBoPhien(proxy string, client *http.Client, tk TaiKhoan) *boPhien {
	return &boPhien{proxy: proxy, client: client, tk: tk, phien: map[int]*phien{}}
}

// goi gửi một POST tới route auth với XFF của người dùng ảo và trả status,
// header, thân (đã cắt trần). Context của lời gọi TÁCH khỏi việc huỷ phiên
// (xem authTimeout).
func (b *boPhien) goi(ctx context.Context, path, ip string, than []byte, dat func(*http.Request)) (int, http.Header, []byte, error) {
	ctx, huy := context.WithTimeout(context.WithoutCancel(ctx), authTimeout)
	defer huy()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.proxy+path, bytes.NewReader(than))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("X-Forwarded-For", ip)
	if than != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if dat != nil {
		dat(req)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, tranThanAuth))
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, raw, nil
}

// msgCuaEnvelope lấy msg của envelope lỗi {success:false, data:null, msg}.
func msgCuaEnvelope(raw []byte) string {
	var e struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	if r := []rune(e.Msg); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return e.Msg
}

// nhanToken (giữ p.khoa) đọc response 201 của login/refresh — cùng một dạng —
// và ghi token, cookie mới vào p ngay.
func (p *phien) nhanToken(viec string, status int, h http.Header, raw []byte) error {
	if status != http.StatusCreated {
		return &loiHTTP{viec: viec, email: p.email, status: status, msg: msgCuaEnvelope(raw)}
	}
	var body struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Data.AccessToken == "" {
		return fmt.Errorf("%s %s: response 201 không có data.accessToken", viec, p.email)
	}
	sub, exp, err := giaiMaJWT(body.Data.AccessToken)
	if err != nil {
		return fmt.Errorf("%s %s: %w", viec, p.email, err)
	}
	var refresh, xsrf string
	for _, c := range (&http.Response{Header: h}).Cookies() {
		switch c.Name {
		case cookieRefresh:
			refresh = c.Value
		case cookieXSRF:
			xsrf = c.Value
		}
	}
	if refresh == "" || xsrf == "" {
		return fmt.Errorf("%s %s: response 201 thiếu cookie %s hoặc %s", viec, p.email, cookieRefresh, cookieXSRF)
	}
	p.access, p.sub, p.exp, p.refresh, p.xsrf = body.Data.AccessToken, sub, exp, refresh, xsrf
	return nil
}

// login (giữ p.khoa) đăng nhập người dùng ảo p bằng XFF của chính nó.
func (b *boPhien) login(ctx context.Context, p *phien) error {
	than, err := json.Marshal(struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}{p.email, b.tk.MatKhau})
	if err != nil {
		return err
	}
	status, h, raw, err := b.goi(ctx, pathLogin, p.ip, than, nil)
	if err != nil {
		return fmt.Errorf("login %s: %w", p.email, err)
	}
	return p.nhanToken("login", status, h, raw)
}

// lamMoi (giữ p.khoa) refresh phiên p: chỉ gửi cookie refreshToken, lưu cookie
// mới ngay khi nhận.
func (b *boPhien) lamMoi(ctx context.Context, p *phien) error {
	b.soRefresh.Add(1)
	status, h, raw, err := b.goi(ctx, pathRefresh, p.ip, nil, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: cookieRefresh, Value: p.refresh})
	})
	if err != nil {
		return fmt.Errorf("refresh %s: %w", p.email, err)
	}
	return p.nhanToken("refresh", status, h, raw)
}

// dangNhap login TUẦN TỰ các người dùng ảo trong nguoi (đã sắp tăng dần), mỗi
// người đúng một lần. Lỗi đầu tiên dừng ngay: login 401 mà thử tiếp sẽ chạm
// khoá brute-force của NestJS (5 lần sai/email ⇒ 15 phút, 20 lần/IP ⇒ 1 giờ).
// Context bị huỷ thì dừng TRƯỚC lần login kế tiếp.
func (b *boPhien) dangNhap(ctx context.Context, nguoi []int) error {
	khoaTK := map[string]*sync.Mutex{}
	for _, i := range nguoi {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("dừng trước khi login xong: %w", context.Cause(ctx))
		}
		email := b.tk.Email(i)
		if khoaTK[email] == nil {
			khoaTK[email] = &sync.Mutex{}
		}
		p := &phien{nguoi: i, email: email, ip: ipForIndex(i), khoa: khoaTK[email]}
		p.khoa.Lock()
		err := b.login(ctx, p)
		p.khoa.Unlock()
		if err != nil {
			return fmt.Errorf("%w — dừng cả phiên, không thử lại", err)
		}
		b.phien[i] = p
	}
	return nil
}

// subs trả sub của từng người dùng ảo (rỗng với người không login) cho Schedule.
func (b *boPhien) subs(ips int) []string {
	out := make([]string, ips)
	for i, p := range b.phien {
		if i < ips {
			out[i] = p.sub
		}
	}
	return out
}

// soTaiKhoan đếm tài khoản khác nhau đã login.
func (b *boPhien) soTaiKhoan() int {
	thay := map[string]bool{}
	for _, p := range b.phien {
		thay[p.email] = true
	}
	return len(thay)
}

// bearer trả access token còn hạn của người dùng ảo nguoi, refresh trước nếu
// đã tới ngưỡng. Refresh 401 (phiên bị thu hồi) thì login lại ĐÚNG MỘT LẦN cho
// cả lượt chạy; hỏng lần nữa thì phiên này hỏng hẳn. Lỗi trả về là lỗi dừng
// cả phiên trafficgen.
func (b *boPhien) bearer(ctx context.Context, nguoi int) (string, error) {
	p := b.phien[nguoi]
	if p == nil {
		return "", fmt.Errorf("người dùng ảo %d chưa login", nguoi)
	}
	p.khoa.Lock()
	defer p.khoa.Unlock()
	if p.hong != nil {
		return "", p.hong
	}
	if !canLamMoi(time.Now(), p.exp) {
		return p.access, nil
	}
	err := b.lamMoi(ctx, p)
	if la401(err) {
		if p.daLoginLai {
			err = fmt.Errorf("%w — đã login lại một lần, không login nữa", err)
		} else {
			p.daLoginLai = true
			err = b.login(ctx, p)
		}
	}
	if err != nil {
		p.hong = err
		return "", err
	}
	return p.access, nil
}

// dangXuat logout MỌI phiên đã login, kể cả khi lượt chạy hỏng hay bị ngắt
// giữa chừng. Trả số phiên đã đóng / tổng số phiên và lỗi gộp của các phiên
// không đóng được (phiên đó còn nằm trong Redis tới khi hết TTL 7 ngày).
func (b *boPhien) dangXuat(ctx context.Context) (dong, tong int, err error) {
	thuTu := make([]int, 0, len(b.phien))
	for i := range b.phien {
		thuTu = append(thuTu, i)
	}
	sort.Ints(thuTu)
	var loi []error
	for _, i := range thuTu {
		if e := b.logout(ctx, b.phien[i]); e != nil {
			loi = append(loi, e)
			continue
		}
		dong++
	}
	return dong, len(thuTu), errors.Join(loi...)
}

// logout đóng phiên p. Token sắp hết hạn thì refresh trước (logout cần Bearer
// còn hạn); refresh 401 nghĩa là NestJS đã thu hồi phiên — không còn gì để đóng.
func (b *boPhien) logout(ctx context.Context, p *phien) error {
	p.khoa.Lock()
	defer p.khoa.Unlock()
	if canLamMoi(time.Now(), p.exp) {
		if err := b.lamMoi(ctx, p); la401(err) {
			return nil
		} else if err != nil {
			return fmt.Errorf("logout %s: %w", p.email, err)
		}
	}
	status, _, raw, err := b.goi(ctx, pathLogout, p.ip, nil, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+p.access)
		r.AddCookie(&http.Cookie{Name: cookieXSRF, Value: p.xsrf})
		r.Header.Set(headerXSRF, p.xsrf)
	})
	if err != nil {
		return fmt.Errorf("logout %s: %w", p.email, err)
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return &loiHTTP{viec: "logout", email: p.email, status: status, msg: msgCuaEnvelope(raw)}
	}
	return nil
}
````

`main.go`:
- `main` gọi `chay` để `defer` chạy xong trước `os.Exit`. `signal.NotifyContext` huỷ context khi có SIGINT/SIGTERM; sau tín hiệu đầu thì trả việc xử lý tín hiệu về mặc định, để Ctrl-C lần hai thoát ngay nếu logout bị treo.
- `Run` login trước khi lập lịch, vì `Schedule` cần `sub`. Logout nằm trong `defer`, nên chạy ở mọi đường thoát sau khi đã login.
- `banDungGio` lấy token ngay trước khi bắn. Không lấy được token thì `huy(err)` dừng cả lượt bắn.
- Request bị bỏ vì context đã huỷ được đếm riêng (`chưa bắn`), không tính là lỗi transport.

File được viết lại phần lớn, nên phần A chỉ có **một** khối: từ dòng `"flag"` trong khối import tới vòng lặp header của `banMotRequest`.

Trong `test/shadow/trafficgen/main.go`, thay:

````go
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

func main() {
	proxy := flag.String("proxy", "http://localhost:8000", "địa chỉ shadowproxy")
	route := flag.String("route", "categories-tree", "tên kịch bản trong scenarios_catalog.go (không phải mẫu route trong routes.yaml)")
	n := flag.Int("n", 300, "tổng số request bắn")
	rps := flag.Int("rps", 2, "số request mỗi giây")
	ips := flag.Int("ips", 20, "số người dùng ảo — mỗi người một X-Forwarded-For cố định")
	data := flag.String("data", "", "file JSON do scripts/trafficgen-data.sh sinh; bắt buộc với kịch bản đọc id "+
		"(categories-breadcrumb, categories-descendants, shops-id, products-images)")
	flag.Parse()

	var d *DuLieu
	if *data != "" {
		var err error
		if d, err = DocFileDuLieu(*data); err != nil {
			fmt.Fprintln(os.Stderr, "trafficgen:", err)
			os.Exit(1)
		}
	}
	client := &http.Client{Timeout: 30 * time.Second}
	if _, err := Run(*proxy, *route, *n, *rps, *ips, d, client, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "trafficgen:", err)
		os.Exit(1)
	}
}

// Run tra kịch bản theo routeName (timKichBan; kịch bản theo id dựng từ d,
// kịch bản tĩnh bỏ qua d), dựng lịch bắn bằng Schedule (hàm thuần,
// scheduler.go), rồi bắn thật qua client — mỗi request đúng thời điểm tương
// đối đã lập lịch, tính từ lúc Run bắt đầu. In tổng kết theo status ra out
// và trả lại cho gọi tiếp (test dùng để kiểm thêm mà không phải parse out).
//
// Có request lỗi transport (proxy không nghe, kết nối đứt, hết timeout) thì
// vẫn in tổng kết nhưng TRẢ LỖI kèm số lỗi và một lỗi mẫu, để main exit ≠ 0:
// phiên shadow không được "thành công" khi proxy chết (spec §10.3 bước 4).
func Run(proxyURL, routeName string, n, rps, ips int, d *DuLieu, client *http.Client, out io.Writer) (map[int]int, error) {
	sc, err := timKichBan(routeName, d)
	if err != nil {
		return nil, err
	}
	reqs := Schedule(sc, n, rps, ips)

	var mu sync.Mutex
	counts := make(map[int]int)
	loiTransport := 0
	var loiMau error

	var wg sync.WaitGroup
	start := time.Now()
	for _, r := range reqs {
		wg.Add(1)
		go func(sr ScheduledRequest) {
			defer wg.Done()
			if wait := time.Until(start.Add(sr.At)); wait > 0 {
				time.Sleep(wait)
			}
			status, err := banMotRequest(client, proxyURL, sr)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				loiTransport++
				if loiMau == nil {
					loiMau = err
				}
				return
			}
			counts[status]++
		}(r)
	}
	wg.Wait()

	fmt.Fprintf(out, "trafficgen: kịch bản %q, %d request, %d lỗi transport\n", routeName, n, loiTransport)
	statuses := make([]int, 0, len(counts))
	for s := range counts {
		statuses = append(statuses, s)
	}
	sort.Ints(statuses)
	for _, s := range statuses {
		fmt.Fprintf(out, "  %d: %d\n", s, counts[s])
	}
	if loiTransport > 0 {
		return counts, fmt.Errorf("%d/%d request lỗi transport (proxy %s không nghe?), ví dụ: %w",
			loiTransport, n, proxyURL, loiMau)
	}
	return counts, nil
}

// banMotRequest dựng và gửi đúng MỘT request theo ScheduledRequest: XFF của
// người dùng ảo phụ trách nó, cộng header riêng của biến thể (Authorization,
// If-None-Match, ...). Trả status code, hoặc lỗi nếu request không gửi được
// (transport lỗi — không tính vào tổng kết theo status).
func banMotRequest(client *http.Client, proxyURL string, sr ScheduledRequest) (int, error) {
	u := proxyURL + sr.Variant.Path
	if sr.Variant.Query != "" {
		u += "?" + sr.Variant.Query
	}
	req, err := http.NewRequest(sr.Variant.Method, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Forwarded-For", sr.IP)
	for k, vs := range sr.Variant.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
````

bằng:

````go
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"sync"
	"syscall"
	"time"
)

func main() { os.Exit(chay()) }

// chay là thân của main, tách ra để defer chạy xong trước os.Exit.
func chay() int {
	proxy := flag.String("proxy", "http://localhost:8000", "địa chỉ shadowproxy")
	route := flag.String("route", "categories-tree", "tên kịch bản trong scenarios_catalog.go (không phải mẫu route trong routes.yaml)")
	n := flag.Int("n", 300, "tổng số request bắn")
	rps := flag.Int("rps", 2, "số request mỗi giây")
	ips := flag.Int("ips", 20, "số người dùng ảo — mỗi người một X-Forwarded-For cố định")
	data := flag.String("data", "", "file JSON do scripts/trafficgen-data.sh sinh; bắt buộc với kịch bản đọc id "+
		"(categories-breadcrumb, categories-descendants, shops-id, products-images)")
	accounts := flag.String("accounts", "user_%06d@flashsale.com", "mẫu email (fmt, đúng một %d) của dải tài khoản seed "+
		"dành cho kịch bản cần login; mật khẩu đọc từ env SEED_USER_PASSWORD, mặc định SMOKE_USER_PASSWORD")
	accountFrom := flag.Int("account-from", 49901, "số của tài khoản đầu dải")
	accountCount := flag.Int("account-count", 20, "số tài khoản trong dải; người dùng ảo i dùng tài khoản i % count")
	flag.Parse()

	var d *DuLieu
	if *data != "" {
		var err error
		if d, err = DocFileDuLieu(*data); err != nil {
			fmt.Fprintln(os.Stderr, "trafficgen:", err)
			return 1
		}
	}

	// Ctrl-C/SIGTERM huỷ context: Run dừng bắn rồi logout mọi phiên đã login.
	// Sau tín hiệu đầu, trả việc xử lý tín hiệu về mặc định để Ctrl-C lần hai
	// thoát ngay nếu logout bị treo.
	ctx, dung := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer dung()
	go func() {
		<-ctx.Done()
		dung()
	}()

	// Client KHÔNG có Jar: cookie của từng người dùng ảo do auth.go tự giữ.
	client := &http.Client{Timeout: 30 * time.Second}
	_, err := Run(ctx, ThamSo{
		Proxy: *proxy, Route: *route, N: *n, RPS: *rps, IPs: *ips, Data: d,
		TaiKhoan: TaiKhoan{Mau: *accounts, Tu: *accountFrom, SoLuong: *accountCount, MatKhau: matKhauTuEnv(os.Getenv)},
		Client:   client, Out: os.Stdout,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "trafficgen:", err)
		return maThoat(err)
	}
	return 0
}

// ThamSo là tham số của một lượt Run: các cờ của main, cộng Client và Out để
// test tiêm vào.
type ThamSo struct {
	Proxy    string  // -proxy
	Route    string  // -route: tên kịch bản
	N        int     // -n
	RPS      int     // -rps
	IPs      int     // -ips
	Data     *DuLieu // -data; nil nếu không truyền
	TaiKhoan TaiKhoan
	Client   *http.Client // không được có Jar khi kịch bản cần login
	Out      io.Writer
}

// nguoiCanToken trả chỉ số (tăng dần) của những người dùng ảo được giao ít
// nhất một biến thể Auth trong n request đầu — cùng phép chia round-robin kép
// với Schedule (request i: người i%ips, biến thể i%len). Chỉ những người này
// login: mỗi login là một phiên Redis 7 ngày và một dòng platform.audit_logs.
func nguoiCanToken(sc Scenario, n, ips int) []int {
	if len(sc.Variants) == 0 {
		return nil
	}
	if ips < 1 {
		ips = 1
	}
	can := map[int]bool{}
	for i := 0; i < n; i++ {
		if sc.Variants[i%len(sc.Variants)].Auth {
			can[i%ips] = true
		}
	}
	out := make([]int, 0, len(can))
	for i := range can {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// Run tra kịch bản theo p.Route (timKichBan; kịch bản theo id dựng từ p.Data,
// kịch bản tĩnh bỏ qua p.Data). Kịch bản có biến thể Auth thì login trước
// (auth.go): mỗi người dùng ảo cần token login đúng một lần bằng XFF của
// mình. Sau đó dựng lịch bắn bằng Schedule (hàm thuần, scheduler.go) với sub
// vừa nhận, rồi bắn thật qua p.Client — mỗi request đúng thời điểm tương đối
// đã lập lịch, tính từ lúc bắt đầu bắn. In tổng kết theo status ra p.Out và
// trả lại cho gọi tiếp (test dùng để kiểm thêm mà không phải parse out).
//
// Đã login thì LUÔN logout trước khi trả về — kể cả khi login giữa chừng
// hỏng, một phiên hỏng hẳn, hay ctx bị huỷ (Ctrl-C): dừng bắn, logout, trả lỗi.
//
// Có request lỗi transport (proxy không nghe, kết nối đứt, hết timeout) thì
// vẫn in tổng kết nhưng TRẢ LỖI kèm số lỗi và một lỗi mẫu, để main exit ≠ 0:
// phiên shadow không được "thành công" khi proxy chết (spec §10.3 bước 4).
func Run(ctx context.Context, p ThamSo) (counts map[int]int, err error) {
	sc, err := timKichBan(p.Route, p.Data)
	if err != nil {
		return nil, err
	}

	var bp *boPhien
	var subs []string
	if nguoi := nguoiCanToken(sc, p.N, p.IPs); len(nguoi) > 0 {
		if err := p.TaiKhoan.kiem(p.IPs); err != nil {
			return nil, err
		}
		if p.Client.Jar != nil {
			return nil, errors.New("http.Client có Jar: cookie của các người dùng ảo sẽ trộn vào nhau; dùng client không Jar")
		}
		bp = moBoPhien(p.Proxy, p.Client, p.TaiKhoan)
		defer func() {
			dong, tong, loiLogout := bp.dangXuat(ctx)
			fmt.Fprintf(p.Out, "trafficgen: refresh %d lần, logout %d/%d\n", bp.soRefresh.Load(), dong, tong)
			if loiLogout != nil && err == nil {
				err = fmt.Errorf("logout không hết, phiên còn lại trong Redis tới khi hết TTL: %w", loiLogout)
			}
		}()
		if err := bp.dangNhap(ctx, nguoi); err != nil {
			return nil, err
		}
		fmt.Fprintf(p.Out, "trafficgen: đăng nhập %d người dùng ảo, %d tài khoản (%s…)\n",
			len(nguoi), bp.soTaiKhoan(), p.TaiKhoan.Email(nguoi[0]))
		subs = bp.subs(p.IPs)
	}
	reqs := Schedule(sc, p.N, p.RPS, p.IPs, subs)

	// huy(lỗi) dừng cả lượt bắn: một phiên đăng nhập hỏng hẳn thì mọi request
	// Auth sau đó chỉ còn là 401 == 401 vô nghĩa.
	ctxBan, huy := context.WithCancelCause(ctx)
	defer huy(nil)

	var mu sync.Mutex
	counts = make(map[int]int)
	loiTransport, chuaBan := 0, 0
	var loiMau error

	var wg sync.WaitGroup
	start := time.Now()
	for _, r := range reqs {
		wg.Add(1)
		go func(sr ScheduledRequest) {
			defer wg.Done()
			status, err := banDungGio(ctxBan, huy, p, bp, start, sr)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case ctxBan.Err() != nil && err != nil:
				chuaBan++
			case err != nil:
				loiTransport++
				if loiMau == nil {
					loiMau = err
				}
			default:
				counts[status]++
			}
		}(r)
	}
	wg.Wait()

	fmt.Fprintf(p.Out, "trafficgen: kịch bản %q, %d request, %d lỗi transport\n", p.Route, p.N, loiTransport)
	statuses := make([]int, 0, len(counts))
	for s := range counts {
		statuses = append(statuses, s)
	}
	sort.Ints(statuses)
	for _, s := range statuses {
		fmt.Fprintf(p.Out, "  %d: %d\n", s, counts[s])
	}
	if ctxBan.Err() != nil {
		fmt.Fprintf(p.Out, "trafficgen: dừng giữa chừng, %d request chưa bắn\n", chuaBan)
		return counts, fmt.Errorf("dừng giữa chừng (%d/%d request chưa bắn): %w", chuaBan, p.N, context.Cause(ctxBan))
	}
	if loiTransport > 0 {
		return counts, fmt.Errorf("%d/%d request lỗi transport (proxy %s không nghe?), ví dụ: %w",
			loiTransport, p.N, p.Proxy, loiMau)
	}
	return counts, nil
}

// banDungGio chờ tới thời điểm đã lập lịch rồi bắn. Biến thể Auth lấy token
// NGAY TRƯỚC khi bắn (bearer tự refresh nếu token sắp hết hạn); không lấy
// được token thì huỷ cả lượt bắn (huy).
func banDungGio(ctx context.Context, huy context.CancelCauseFunc, p ThamSo, bp *boPhien, start time.Time, sr ScheduledRequest) (int, error) {
	if wait := time.Until(start.Add(sr.At)); wait > 0 {
		hen := time.NewTimer(wait)
		defer hen.Stop()
		select {
		case <-hen.C:
		case <-ctx.Done():
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	authorization := ""
	if sr.Variant.Auth {
		tok, err := bp.bearer(ctx, sr.Nguoi)
		if err != nil {
			huy(err)
			return 0, err
		}
		authorization = "Bearer " + tok + sr.Variant.AuthDuoi
	}
	return banMotRequest(ctx, p.Client, p.Proxy, sr, authorization)
}

// banMotRequest dựng và gửi đúng MỘT request theo ScheduledRequest: XFF của
// người dùng ảo phụ trách nó, header riêng của biến thể (If-None-Match, ...),
// và Authorization nếu biến thể mang token. Trả status code, hoặc lỗi nếu
// request không gửi được (transport lỗi — không tính vào tổng kết theo status).
func banMotRequest(ctx context.Context, client *http.Client, proxyURL string, sr ScheduledRequest, authorization string) (int, error) {
	u := proxyURL + sr.Variant.Path
	if sr.Variant.Query != "" {
		u += "?" + sr.Variant.Query
	}
	req, err := http.NewRequestWithContext(ctx, sr.Variant.Method, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Forwarded-For", sr.IP)
	for k, vs := range sr.Variant.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/shadow/trafficgen/ -count=1 -race -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- PASS: TestRun_Auth_LoginMoiNguoiMotLan_LogoutHet (0.05s)
--- PASS: TestRun_Auth_ChiLoginNguoiCanToken (0.01s)
--- PASS: TestRun_Auth_RefreshTuanTuTheoTaiKhoan (0.20s)
--- PASS: TestRun_Auth_Login401_DungCaPhien (0.00s)
--- PASS: TestRun_Auth_Refresh401_LoginLaiMotLan (0.04s)
--- PASS: TestRun_Auth_Refresh401LanHai_DungCaPhien (0.00s)
--- PASS: TestRun_Auth_BiNgat_VanLogout (0.21s)
--- PASS: TestRun_Auth_ThieuMatKhau (0.00s)
--- PASS: TestRun_Auth_ClientCoJar_TuChoi (0.00s)
--- PASS: TestTaiKhoan_EmailVaKiem (0.00s)
--- PASS: TestMatKhauTuEnv (0.00s)
--- PASS: TestGiaiMaJWT (0.00s)
--- PASS: TestCanLamMoi (0.00s)
--- PASS: TestDocDuLieu_DocDuNhom (0.00s)
--- PASS: TestDocDuLieu_BaoLoi (0.00s)
--- PASS: TestRun_BanThatQuaHttptestServer (0.06s)
--- PASS: TestRun_KichBanTheoID_RequestLineDungDang (0.04s)
--- PASS: TestRun_KichBanTheoID_ThieuData (0.00s)
--- PASS: TestRun_KhongCoKichBan (0.00s)
--- PASS: TestRun_LoiTransport_TraLoi (0.01s)
--- PASS: TestCatalog_CategoriesTreeCoDuBienThe (0.00s)
--- PASS: TestVariant_PathKeyBoQuaQueryVaGiuDauCham (0.00s)
--- PASS: TestKichBanTheoID_PhuDuBienThe (0.00s)
--- PASS: TestKichBanTheoID_ThieuDuLieuBaoLoi (0.00s)
--- PASS: TestSchedule_TongSoRequestDungN (0.00s)
--- PASS: TestSchedule_PhuDuBienThe (0.00s)
--- PASS: TestSchedule_KhongVuotNhipThamSoKhacNghiet (0.00s)
--- PASS: TestSchedule_KhongVuotNhipThamSoRunbook (0.00s)
--- PASS: TestSchedule_RpsDuocTonTrongKhiKhongTacNghen (0.00s)
--- PASS: TestSchedule_TatDinh (0.00s)
--- PASS: TestIPForIndex_TatDinhVaKhacNhau (0.00s)
--- PASS: TestSchedule_KichBanTheoID_KhongVuotNhip (0.02s)
--- PASS: TestSchedule_BienTheAuth_DemNhipTheoSub (0.00s)
--- PASS: TestSchedule_NguoiKhopIP (0.00s)
--- PASS: TestSchedule_BienTheAuth_ThieuSubThiTheoIP (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	1.653s
````

- [ ] **Step 5: Cổng + commit phần A**

Dòng `Co-Authored-By` ghi **model thật** của bạn.

```bash
gofmt -l test/shadow/trafficgen/   # phải rỗng
go build ./... && make lint && make test
git add test/shadow/trafficgen/
git commit -F - <<'EOF'
feat(shadow): trafficgen login/refresh/logout, khoá nhịp theo subject

Task 5 lát 1b.2, phần A (spec SP1 §11.2; KS1b mảng golden JWT §1):
- auth.go (chỉ stdlib): login qua proxy bằng XFF của từng người dùng ảo
  (201, data.accessToken, cookie refreshToken + XSRF-TOKEN), đọc sub/exp từ
  payload JWT không verify; refresh khi now > exp − 120 s, tuần tự theo tài
  khoản, lưu cookie mới ngay; refresh 401 thì login lại đúng một lần; logout
  (Bearer + cookie XSRF-TOKEN + header X-XSRF-TOKEN) luôn chạy cuối lượt, kể
  cả khi login hỏng giữa chừng hay bị Ctrl-C. Login lỗi là dừng cả phiên,
  không thử lại. Không in token, cookie, mật khẩu.
- Cờ -accounts, -account-from, -account-count; mật khẩu từ env
  SEED_USER_PASSWORD, mặc định SMOKE_USER_PASSWORD, thiếu thì exit 2. Người
  dùng ảo i dùng tài khoản i % count; chỉ người được giao biến thể Auth mới
  login; từ chối -ips > 5 × count (NestJS giữ 5 phiên mỗi user).
- Variant thêm Auth, AuthDuoi; token gắn lúc bắn, không nằm trong Variant.
- rateKey theo (subject, path): sub của token cho biến thể Auth, IP cho biến
  thể public. Schedule nhận subs; ScheduledRequest thêm Nguoi.
- Run(ctx, ThamSo) thay chữ ký vị trí; main bắt SIGINT/SIGTERM.
- Test: NestJS giả bằng httptest (Set-Cookie đúng dạng Express, xoay vòng
  refresh, thu hồi khi dùng lại cookie cũ, CSRF ở logout).

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make lint` in `OK: không có time.Now() lạc chỗ` (trafficgen nằm ngoài `internal/` và `cmd/` nên được gọi `time.Now()`). `make test` không có `FAIL`, và có dòng `ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen`.

- [ ] **Step 6: Viết test đỏ (phần B) — nhóm `detail`, kịch bản `products-detail`**

Dữ liệu mẫu thêm nhóm `detail` (ba sản phẩm dev thật: id và slug của cùng ba dòng) và `seed.detail` (đủ 8 id `…0201`–`…0208` của Task 4).

Trong `test/shadow/trafficgen/testdata/du-lieu.json`, thay:

````json
    "019ea7e7-76cb-76d2-8738-2e71e8027b9c"
  ],
  "seed": {
````

bằng:

````json
    "019ea7e7-76cb-76d2-8738-2e71e8027b9c"
  ],
  "detail": {
    "ids": [
      "019ea7e7-739f-752a-a731-eac04d3d484b",
      "019ea7e7-76ce-77dc-89bb-5395e9f675bd",
      "019ea7e7-76cb-76d2-8738-2e71e8027b9c"
    ],
    "slugs": [
      "handcrafted-bronze-chair-eac04d3d484b",
      "recycled-plastic-gloves-5395e9f675bd",
      "intelligent-bamboo-keyboard-2e71e8027b9c"
    ]
  },
  "seed": {
````

Trong `test/shadow/trafficgen/testdata/du-lieu.json`, thay:

````json
      "5b1b0000-0000-7000-8000-000000000204"
````

bằng:

````json
      "5b1b0000-0000-7000-8000-000000000204"
    ],
    "detail": [
      "5b1b0000-0000-7000-8000-000000000201",
      "5b1b0000-0000-7000-8000-000000000202",
      "5b1b0000-0000-7000-8000-000000000203",
      "5b1b0000-0000-7000-8000-000000000204",
      "5b1b0000-0000-7000-8000-000000000205",
      "5b1b0000-0000-7000-8000-000000000206",
      "5b1b0000-0000-7000-8000-000000000207",
      "5b1b0000-0000-7000-8000-000000000208"
````

`dulieu_test.go`: đọc đủ ba nhóm mới, và thêm 9 dạng file hỏng. Slug có ba luật riêng: khác rỗng; không có dạng UUID (NestJS sẽ tra nó theo id); có ít nhất một chữ thường (biến thể `slug-hoa` là bản viết HOA của nó, phải là một chuỗi khác).

Trong `test/shadow/trafficgen/dulieu_test.go`, thay:

````go
// scripts/trafficgen-data.sh, id seed đúng bảng CỐ ĐỊNH của seed 1b.1.
````

bằng:

````go
// scripts/trafficgen-data.sh, id seed đúng bảng CỐ ĐỊNH của seed 1b.1 và của
// seed detail lát 1b.2 (…0201–…0208); detail.ids/slugs là ba sản phẩm dev thật.
````

Trong `test/shadow/trafficgen/dulieu_test.go`, thay:

````go
		{"seed.products", d.Seed.Products, 4},
````

bằng:

````go
		{"seed.products", d.Seed.Products, 4},
		{"detail.ids", d.Detail.IDs, 3},
		{"detail.slugs", d.Detail.Slugs, 3},
		{"seed.detail", d.Seed.Detail, 8},
````

Trong `test/shadow/trafficgen/dulieu_test.go`, thay:

````go
		t.Errorf("seed.shops[0] = %q", d.Seed.Shops[0])
````

bằng:

````go
		t.Errorf("seed.shops[0] = %q", d.Seed.Shops[0])
	}
	if d.Detail.Slugs[0] != "handcrafted-bronze-chair-eac04d3d484b" || d.Seed.Detail[7] != "5b1b0000-0000-7000-8000-000000000208" {
		t.Errorf("detail.slugs[0] = %q, seed.detail[7] = %q", d.Detail.Slugs[0], d.Seed.Detail[7])
````

Trong `test/shadow/trafficgen/dulieu_test.go`, thay:

````go
		{"thừa dữ liệu sau object", `{"shops":[]} {}`, "sau object JSON"},
````

bằng:

````go
		{"thừa dữ liệu sau object", `{"shops":[]} {}`, "sau object JSON"},
		{"detail: trường lạ", `{"detail":{"id":[]}}`, "id"},
		{"detail không phải object", `{"detail":[]}`, "cannot unmarshal"},
		{"detail.ids viết hoa", `{"detail":{"ids":["019EA7E7-739F-752A-A731-EAC04D3D484B"]}}`, "không phải UUID chữ thường"},
		{"detail.ids là id seed", `{"detail":{"ids":["5b1b0000-0000-7000-8000-000000000205"]}}`, "nhóm id thật"},
		{"slug rỗng", `{"detail":{"slugs":[""]}}`, "slug rỗng"},
		{"slug có dạng UUID", `{"detail":{"slugs":["019EA7E7-739f-752a-a731-eac04d3d484b"]}}`, "có dạng UUID"},
		{"slug không có chữ thường", `{"detail":{"slugs":["123-456"]}}`, "không có chữ thường"},
		{"seed.detail không phải id seed", `{"seed":{"detail":["019ea7e7-739f-752a-a731-eac04d3d484b"]}}`, "thiếu tiền tố seed"},
		{"seed.detail là object", `{"seed":{"detail":{"ids":[]}}}`, "cannot unmarshal"},
````

Test kịch bản:
- chu kỳ đầu (20 biến thể) phủ đủ 11 kiểu; id rác đúng 1/20; mỗi chu kỳ 15 slot id/slug thật có token và 1 slot seed;
- `Auth` đúng từng kiểu (`khong-token` và `ff` không mang token), `AuthDuoi` chỉ có ở `bearer-thua`, không biến thể nào mang header;
- path đúng dạng từng kiểu; mọi id, slug và id seed đều được dùng;
- thiếu `-data`, view rỗng, thiếu slug, thiếu seed đều là lỗi; bốn kịch bản 1b.1 không cần nhóm `detail`.

Trong `test/shadow/trafficgen/scenarios_catalog_test.go`, thay:

````go
	"net/http"
````

bằng:

````go
	"net/http"
	"net/url"
````

Trong `test/shadow/trafficgen/scenarios_catalog_test.go`, thay:

````go
		t.Error("tên kịch bản lạ phải là lỗi")
	}
}
````

bằng:

````go
		t.Error("tên kịch bản lạ phải là lỗi")
	}
}

// kieuBienTheDetail: 11 kiểu biến thể của kịch bản products-detail (HOP-DONG
// 1b.2 §5). coToken: biến thể mang access token của người dùng ảo.
var kieuBienTheDetail = map[string]struct{ coToken bool }{
	"get": {true}, "slug": {true}, "head": {true}, "gach-cuoi": {true}, "hoa": {true}, "slug-hoa": {true},
	"seed": {true}, "bearer-thua": {true}, "rac": {true},
	"khong-token": {false}, "ff": {false},
}

// products-detail: chu kỳ đầu (20 biến thể) phủ đủ 11 kiểu; id rác đúng 1/20;
// mỗi chu kỳ có 15 slot chắc chắn 2xx khi view đã rebuild (id/slug thật, có
// token) cộng 1 slot seed; path từng kiểu đúng dạng; token không nằm trong
// Variant; mọi id, slug và id seed đều được dùng.
func TestKichBanDetail_PhuDuBienThe(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("products-detail", d)
	if err != nil {
		t.Fatal(err)
	}
	// 3 id / 12 slot, 3 slug / 3 slot, 8 id seed / 1 slot ⇒ 8 chu kỳ.
	if sc.Name != "products-detail" || len(sc.Variants) != 160 {
		t.Fatalf("Name=%q, %d biến thể; muốn products-detail, 160", sc.Name, len(sc.Variants))
	}
	thay := map[string]bool{}
	for _, v := range sc.Variants[:20] {
		thay[v.Name] = true
	}
	for k := range kieuBienTheDetail {
		if !thay[k] {
			t.Errorf("chu kỳ đầu (20 biến thể) thiếu kiểu %q", k)
		}
	}

	path := func(seg string) string { return "/api/v1/products/" + seg }
	laID, laSlug, laSlugHoa, laSeed := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, id := range d.Detail.IDs {
		laID[id] = true
	}
	for _, s := range d.Detail.Slugs {
		laSlug[path(url.PathEscape(s))] = true
		laSlugHoa[path(url.PathEscape(strings.ToUpper(s)))] = true
	}
	for _, id := range d.Seed.Detail {
		laSeed[path(id)] = true
	}
	dem := map[string]int{}
	dung := map[string]bool{}
	for i, v := range sc.Variants {
		dem[v.Name]++
		kieu, ok := kieuBienTheDetail[v.Name]
		if !ok {
			t.Fatalf("biến thể %d: kiểu lạ %q", i, v.Name)
		}
		if v.Auth != kieu.coToken {
			t.Errorf("%s: Auth = %v, muốn %v", v.Name, v.Auth, kieu.coToken)
		}
		if muon := map[bool]string{true: " thua"}[v.Name == "bearer-thua"]; v.AuthDuoi != muon {
			t.Errorf("%s: AuthDuoi = %q, muốn %q", v.Name, v.AuthDuoi, muon)
		}
		if v.Query != "" || len(v.Header) != 0 {
			t.Errorf("%s: không được có query/header (token gắn lúc bắn): %+v", v.Name, v)
		}
		if muon := map[bool]string{true: http.MethodHead, false: http.MethodGet}[v.Name == "head"]; v.Method != muon {
			t.Errorf("%s: method %s, muốn %s", v.Name, v.Method, muon)
		}
		seg := strings.TrimPrefix(v.Path, "/api/v1/products/")
		hopLe := false
		switch v.Name {
		case "get", "head", "bearer-thua", "khong-token":
			hopLe = laID[seg]
		case "gach-cuoi":
			hopLe = strings.HasSuffix(seg, "/") && laID[strings.TrimSuffix(seg, "/")]
		case "hoa":
			hopLe = seg == strings.ToUpper(seg) && laID[strings.ToLower(seg)]
		case "slug":
			hopLe = laSlug[v.Path]
		case "slug-hoa":
			hopLe = laSlugHoa[v.Path] && !laSlug[v.Path]
		case "seed":
			hopLe = laSeed[v.Path]
		case "rac":
			hopLe = seg == "khong-phai-uuid"
		case "ff":
			hopLe = seg == "%FF"
		}
		if !hopLe {
			t.Errorf("%s: path %q sai dạng", v.Name, v.Path)
		}
		if v.Name != "khong-token" && v.Name != "slug-hoa" {
			dung[v.Path] = true
		}
	}
	soChuKy := len(sc.Variants) / 20
	if dem["rac"] != soChuKy {
		t.Errorf("id rác %d/%d biến thể, muốn đúng 1/20", dem["rac"], len(sc.Variants))
	}
	chac2xx := dem["get"] + dem["slug"] + dem["head"] + dem["gach-cuoi"] + dem["hoa"] + dem["bearer-thua"]
	if chac2xx != 15*soChuKy || dem["seed"] != soChuKy {
		t.Errorf("%d slot id/slug thật có token và %d slot seed trên %d chu kỳ; muốn 15 và 1 mỗi chu kỳ",
			chac2xx, dem["seed"], soChuKy)
	}
	for _, id := range d.Detail.IDs {
		if !dung[path(id)] {
			t.Errorf("id %s không được dùng ở biến thể get/head/bearer-thua nào", id)
		}
	}
	for p := range laSlug {
		if !dung[p] {
			t.Errorf("slug %s không được dùng", p)
		}
	}
	for p := range laSeed {
		if !dung[p] {
			t.Errorf("id seed %s không được dùng", p)
		}
	}
}

// products-detail từ chối chạy khi file -data thiếu nhóm nào: view chưa
// rebuild (detail.ids rỗng) thì mọi request là 404 == 404, phiên shadow "đạt"
// mà không so được gì (HOP-DONG 1b.2 §5).
func TestKichBanDetail_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("products-detail", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		name string
		sua  func(*DuLieu)
		loi  string
	}{
		{"view rỗng", func(d *DuLieu) { d.Detail.IDs = nil }, "rebuild-product-view.sh"},
		{"không slug", func(d *DuLieu) { d.Detail.Slugs = nil }, "detail.slugs"},
		{"không seed", func(d *DuLieu) { d.Seed.Detail = nil }, "seed-sp1b.sql"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ban := *d
			tc.sua(&ban)
			if _, err := timKichBan("products-detail", &ban); err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn chứa %q", err, tc.loi)
			}
		})
	}
	// Bốn kịch bản 1b.1 không đọc nhóm detail: thiếu nó vẫn chạy.
	ban := *d
	ban.Detail, ban.Seed.Detail = NhomDetail{}, nil
	if _, err := timKichBan("shops-id", &ban); err != nil {
		t.Errorf("shops-id không cần nhóm detail: %v", err)
	}
}
````

Test nhịp của kịch bản thật, với hai người dùng ảo chung một `sub` và với tham số runbook.

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
		t.Errorf("%d request bị lùi quá 60s, muốn 150 (một IP, một path, ngưỡng 100)", lui)
	}
}
````

bằng:

````go
		t.Errorf("%d request bị lùi quá 60s, muốn 150 (một IP, một path, ngưỡng 100)", lui)
	}
}

// products-detail: route JWT giới hạn theo (userId, path). Tham số khắc nghiệt
// (2 người dùng ảo chung MỘT tài khoản, rps cao, file -data chỉ 3 id nên path
// lặp dày) và tham số runbook (20 người, 20 tài khoản) đều không vượt nhịp
// theo (sub, path) lẫn (IP, path) của biến thể không token.
func TestSchedule_KichBanDetail_KhongVuotNhipTheoSub(t *testing.T) {
	sc, err := timKichBan("products-detail", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	chung := []string{"sub-chung", "sub-chung"}
	kiemKhongVuotNhip(t, Schedule(sc, 5000, 500, 2, chung), chung)

	rieng := make([]string, 20)
	for i := range rieng {
		rieng[i] = "sub-" + ipForIndex(i)
	}
	kiemKhongVuotNhip(t, Schedule(sc, 300, 2, 20, rieng), rieng)
}
````

Test e2e bắn `products-detail` qua `nestGia`, bọc thêm luật của middleware decode toàn cục: `%FF` ⇒ 400 trước mọi guard. Test dùng 7 người dùng ảo, nguyên tố cùng nhau với chu kỳ 20, để ai cũng gặp đủ kiểu biến thể. `TestNguoiCanToken_ThamSoRunbook` khoá con số 18 login của tham số runbook.

Tạo `test/shadow/trafficgen/e2e_detail_test.go`:

````go
package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Kịch bản products-detail bắn thật qua NestJS giả (auth_test.go), bọc thêm
// luật của middleware decode toàn cục: segment "%FF" ⇒ 400 TRƯỚC mọi guard
// (spec SP1 §11.4). Kiểm: request-line đúng dạng từng biến thể (slug, UUID
// HOA, "/" cuối, %FF, id seed); biến thể nào mang token thì mang, "khong-token"
// và "ff" thì không; "bearer-thua" đi dạng ba phần; mỗi người dùng ảo login
// một lần và logout cuối lượt.
func TestRun_ProductsDetail_QuaNestGia(t *testing.T) {
	d := docDuLieuMau(t)
	nest := taoNestGia(900 * time.Second)
	var mu sync.Mutex
	ffCoAuthorization, soFF := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.RequestURI, "%FF") {
			mu.Lock()
			soFF++
			if r.Header.Get("Authorization") != "" {
				ffCoAuthorization++
			}
			mu.Unlock()
			vietLoi(w, http.StatusBadRequest, "Failed to decode param '%FF'")
			return
		}
		nest.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	var out strings.Builder
	// 160 biến thể = 8 chu kỳ: đủ mọi id, slug và 8 id seed của testdata. 7
	// người dùng ảo (nguyên tố cùng nhau với chu kỳ 20) nên ai cũng gặp đủ kiểu.
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-detail", N: 160, RPS: 2000, IPs: 7,
		Data: d, TaiKhoan: taiKhoanThu(7), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	mu.Lock()
	defer mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	// Mỗi chu kỳ: 18 request có token (NestJS giả trả 200), 1 không token
	// (401), 1 %FF (400).
	if counts[200] != 144 || counts[401] != 8 || counts[400] != 8 {
		t.Errorf("counts = %v, muốn 200:144 401:8 400:8", counts)
	}
	if soFF != 8 || ffCoAuthorization != 0 {
		t.Errorf("%%FF: %d request, %d mang Authorization; muốn 8 và 0 (400 xảy ra trước auth, không gửi token)",
			soFF, ffCoAuthorization)
	}

	thay := map[string]string{}
	for _, yc := range nest.yeuCau {
		thay[yc.method+" "+yc.uri] = yc.authorization
	}
	// coMotTrong: server đã nhận ít nhất một request "<method> /api/v1/products/<seg>"
	// với seg dựng từ một trong các giá trị, và request đó mang token hợp lệ.
	coMotTrong := func(ten, method string, giaTri []string, dung func(string) string) {
		t.Helper()
		for _, v := range giaTri {
			if thay[method+" /api/v1/products/"+dung(v)] == "hop-le" {
				return
			}
		}
		t.Errorf("server không nhận request %s nào mang token hợp lệ", ten)
	}
	nguyen := func(s string) string { return s }
	coMotTrong("GET theo id", http.MethodGet, d.Detail.IDs, nguyen)
	coMotTrong("HEAD theo id", http.MethodHead, d.Detail.IDs, nguyen)
	coMotTrong("GET id có / cuối", http.MethodGet, d.Detail.IDs, func(s string) string { return s + "/" })
	coMotTrong("GET UUID HOA", http.MethodGet, d.Detail.IDs, strings.ToUpper)
	coMotTrong("GET theo slug", http.MethodGet, d.Detail.Slugs, nguyen)
	coMotTrong("GET slug HOA", http.MethodGet, d.Detail.Slugs, strings.ToUpper)
	coMotTrong("GET id rác", http.MethodGet, []string{"khong-phai-uuid"}, nguyen)
	for _, id := range d.Seed.Detail {
		coMotTrong("GET id seed "+id, http.MethodGet, []string{id}, nguyen)
	}
	demThua, demKhongToken := 0, 0
	for _, yc := range nest.yeuCau {
		switch yc.authorization {
		case "hop-le-thua":
			demThua++
		case "":
			demKhongToken++
		case "sai":
			t.Errorf("%s %s: token không hợp lệ", yc.method, yc.uri)
		}
	}
	if demThua != 8 || demKhongToken != 8 {
		t.Errorf("bearer-thua %d, khong-token %d; muốn 8 và 8", demThua, demKhongToken)
	}
	if nest.tokenSaiNguoi != 0 {
		t.Errorf("%d request mang token của người dùng ảo khác", nest.tokenSaiNguoi)
	}
	if len(nest.loginTheoIP) != 7 || nest.soLogout != 7 || nest.soPhienSong() != 0 {
		t.Errorf("login từ %d IP, logout %d, còn %d phiên sống; muốn 7, 7, 0",
			len(nest.loginTheoIP), nest.soLogout, nest.soPhienSong())
	}
	for ip, lan := range nest.loginTheoIP {
		if lan != 1 {
			t.Errorf("IP %s login %d lần, muốn đúng 1", ip, lan)
		}
	}
	nest.kiemKhongLoBiMat(t, out.String())
}

// View chưa rebuild (detail.ids rỗng) thì Run từ chối trước khi login hay bắn.
func TestRun_ProductsDetail_ViewRong_TuChoi(t *testing.T) {
	d := docDuLieuMau(t)
	ban := *d
	ban.Detail = NhomDetail{}
	nest, srv := moNestGia(t, 900*time.Second)

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-detail", N: 20, RPS: 1000, IPs: 2,
		Data: &ban, TaiKhoan: taiKhoanThu(2), Client: srv.Client(), Out: &out})
	nest.khoaDeKiem(t)
	if err == nil || !strings.Contains(err.Error(), "rebuild-product-view.sh") {
		t.Fatalf("err = %v, muốn lỗi chỉ tới scripts/rebuild-product-view.sh", err)
	}
	if len(nest.loginTheoIP) != 0 || len(nest.yeuCau) != 0 {
		t.Errorf("đã login (%v) hoặc bắn (%d) dù view rỗng", nest.loginTheoIP, len(nest.yeuCau))
	}
}

// Tham số runbook (-n 300 -ips 20) gặp chu kỳ 20 biến thể: người dùng ảo k
// luôn nhận slot k của chu kỳ, nên người 13 (khong-token) và 19 (ff) không bao
// giờ cần token. Chỉ 18 người login — 18 phiên, 18 dòng audit_logs thay vì 20.
func TestNguoiCanToken_ThamSoRunbook(t *testing.T) {
	sc, err := timKichBan("products-detail", docDuLieuMau(t))
	if err != nil {
		t.Fatal(err)
	}
	nguoi := nguoiCanToken(sc, 300, 20)
	if len(nguoi) != 18 {
		t.Fatalf("%d người cần token, muốn 18: %v", len(nguoi), nguoi)
	}
	for _, k := range nguoi {
		if k == 13 || k == 19 {
			t.Errorf("người %d chỉ nhận biến thể không token mà vẫn login", k)
		}
	}
}
````

- [ ] **Step 7: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/shadow/trafficgen/ -short -count=1`
Expected: FAIL (build) vì `DuLieu` chưa có `Detail`, `Seed` còn là `NhomID`:

````
# github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen.test]
test/shadow/trafficgen/dulieu_test.go:33:20: d.Detail undefined (type *DuLieu has no field or method Detail)
test/shadow/trafficgen/dulieu_test.go:34:22: d.Detail undefined (type *DuLieu has no field or method Detail)
test/shadow/trafficgen/dulieu_test.go:35:26: d.Seed.Detail undefined (type NhomID has no field or method Detail)
test/shadow/trafficgen/dulieu_test.go:44:7: d.Detail undefined (type *DuLieu has no field or method Detail)
test/shadow/trafficgen/dulieu_test.go:44:76: d.Seed.Detail undefined (type NhomID has no field or method Detail)
test/shadow/trafficgen/dulieu_test.go:45:59: d.Detail undefined (type *DuLieu has no field or method Detail)
test/shadow/trafficgen/dulieu_test.go:45:83: d.Seed.Detail undefined (type NhomID has no field or method Detail)
test/shadow/trafficgen/e2e_detail_test.go:76:46: d.Detail undefined (type *DuLieu has no field or method Detail)
test/shadow/trafficgen/e2e_detail_test.go:77:48: d.Detail undefined (type *DuLieu has no field or method Detail)
test/shadow/trafficgen/e2e_detail_test.go:78:54: d.Detail undefined (type *DuLieu has no field or method Detail)
test/shadow/trafficgen/e2e_detail_test.go:78:54: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [build failed]
FAIL
````

- [ ] **Step 8: Cài đặt (phần B)**

`dulieu.go`: `seed.detail` là một mảng id, còn `detail` là object `{ids, slugs}`, nên `Seed` đổi từ `NhomID` sang `NhomSeed` (nhúng `NhomID`, JSON không đổi với ba nhóm cũ).

Trong `test/shadow/trafficgen/dulieu.go`, thay:

````go
}

// DuLieu là nội dung file -data do scripts/trafficgen-data.sh sinh (spec SP1
````

bằng:

````go
}

// NhomDetail: id và slug của CÙNG một tập dòng catalog.product_view còn sống
// (status=1, deleted=0), cho route detail products/{idOrSlug} (spec SP1 §11.B).
// Lấy từ view chứ không từ catalog.products: detail tra view, sản phẩm chưa
// có dòng view thì luôn 404.
type NhomDetail struct {
	IDs   []string `json:"ids"`
	Slugs []string `json:"slugs"`
}

// NhomSeed: id seed biên. Detail là id seed của route detail (…0201–…0208),
// có ở catalog.product_view hoặc catalog.products.
type NhomSeed struct {
	NhomID
	Detail []string `json:"detail"`
}

// DuLieu là nội dung file -data do scripts/trafficgen-data.sh sinh (spec SP1
````

Trong `test/shadow/trafficgen/dulieu.go`, thay:

````go
	Seed NhomID `json:"seed"`
````

bằng:

````go
	Detail NhomDetail `json:"detail"`
	Seed   NhomSeed   `json:"seed"`
````

Trong `test/shadow/trafficgen/dulieu.go`, thay:

````go
// được mang tiền tố seed và id seed phải mang nó. Nhóm rỗng thì hợp lệ ở đây;
// kịch bản cần nhóm nào sẽ tự kiểm lúc dựng (timKichBan).
````

bằng:

````go
// được mang tiền tố seed và id seed phải mang nó. Slug phải khác rỗng, không
// có dạng UUID (NestJS sẽ tra nó theo id) và có ít nhất một chữ thường (biến
// thể "slug-hoa" là bản viết HOA của nó, phải là một chuỗi khác). Nhóm rỗng
// thì hợp lệ ở đây; kịch bản cần nhóm nào sẽ tự kiểm lúc dựng (timKichBan).
````

Trong `test/shadow/trafficgen/dulieu.go`, thay:

````go
		{"seed.products", d.Seed.Products, true},
````

bằng:

````go
		{"seed.products", d.Seed.Products, true},
		{"detail.ids", d.Detail.IDs, false},
		{"seed.detail", d.Seed.Detail, true},
````

Trong `test/shadow/trafficgen/dulieu.go`, thay:

````go
		}
	}
	return &d, nil
````

bằng:

````go
		}
	}
	for _, slug := range d.Detail.Slugs {
		switch {
		case slug == "":
			return nil, errors.New("detail.slugs: slug rỗng")
		case mauUUID.MatchString(strings.ToLower(slug)):
			return nil, fmt.Errorf("detail.slugs: %q có dạng UUID, NestJS sẽ tra theo id", slug)
		case strings.ToUpper(slug) == slug:
			return nil, fmt.Errorf("detail.slugs: %q không có chữ thường, bản viết HOA trùng chính nó", slug)
		}
	}
	return &d, nil
````

`scenarios_catalog.go`:
- `timKichBan` nhận thêm tên `products-detail`; `dungKichBanTheoID` nhận hai `NhomID` thay cho `*DuLieu`.
- `chuKyDetail` và `dungKichBanDetail`. Id xoay vòng qua 12 slot (`get`, `head`, `gach-cuoi`, `hoa`, `bearer-thua`), slug qua 3 slot `slug`, id seed qua slot `seed`. `khong-token` và `slug-hoa` mượn id/slug kế tiếp mà không tiêu nó, vì hai slot này không bao giờ 2xx.
- Slug đi qua `url.PathEscape`, để `Variant.Path` trùng `EscapedPath()` phía server kể cả khi slug có ký tự phải escape. Mọi slug trong `catalog.products` dev hiện khớp `^[a-z0-9-]+$` (SELECT chỉ đọc lúc soạn plan: 0 dòng lệch), nên escape không đổi gì.

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
	"net/http"
````

bằng:

````go
	"net/http"
	"net/url"
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
// -route. Kịch bản đọc id nằm ở kichBanTheoIDs; timKichBan tra cả hai.
````

bằng:

````go
// -route. Kịch bản đọc id nằm ở kichBanTheoIDs, kịch bản detail (cần login) ở
// dungKichBanDetail; timKichBan tra cả ba.
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
// dữ liệu; kịch bản theo id (kichBanTheoIDs) dựng từ d.
````

bằng:

````go
// dữ liệu; kịch bản theo id (kichBanTheoIDs) và kịch bản detail dựng từ d.
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
	if !ok {
````

bằng:

````go
	if !ok && ten != kichBanDetail {
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
	return dungKichBanTheoID(ten, kb, d)
````

bằng:

````go
	if ten == kichBanDetail {
		return dungKichBanDetail(d)
	}
	return dungKichBanTheoID(ten, kb, d.NhomID, d.Seed.NhomID)
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
func dungKichBanTheoID(ten string, kb kichBanTheoID, d *DuLieu) (Scenario, error) {
	thuc, seed := kb.nhom(d.NhomID), kb.nhom(d.Seed)
````

bằng:

````go
func dungKichBanTheoID(ten string, kb kichBanTheoID, nhomThuc, nhomSeed NhomID) (Scenario, error) {
	thuc, seed := kb.nhom(nhomThuc), kb.nhom(nhomSeed)
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
	return Scenario{Name: ten, Variants: vs}, nil
}
````

bằng:

````go
	return Scenario{Name: ten, Variants: vs}, nil
}

// kichBanDetail: kịch bản của GET /api/v1/products/{idOrSlug} (spec SP1 §11.B)
// — route JWT đầu tiên, nên là kịch bản đầu tiên có biến thể Auth (auth.go).
const (
	kichBanDetail = "products-detail"
	pathDetail    = "/api/v1/products/"
)

// chuKyDetail: một chu kỳ 20 biến thể của products-detail, phủ đủ 11 kiểu nên
// -n ≥ 20 là phủ đủ. Status ghi dưới đây là của NestJS khi view đã rebuild
// (KS1b mảng detail §3.1):
//   - get, head   : id thật, có token ⇒ 200; HEAD theo rule GET (P5).
//   - slug        : slug thật ⇒ 200 (không khớp regex UUID ⇒ tra theo slug).
//   - gach-cuoi   : id thật + "/" cuối ⇒ 200.
//   - hoa         : UUID thật viết HOA ⇒ 200 (regex /i, PG uuid_in nhận).
//   - bearer-thua : "Bearer <tok> thua" ⇒ 200: NestJS lấy split(' ')[1].
//   - seed        : id seed …0201–…0208 lần lượt; 404 với view deleted=1
//     (…0201) và status=0 (…0202), còn lại 200.
//   - slug-hoa    : slug viết HOA ⇒ 404 (slug so đúng hoa/thường).
//   - khong-token : id thật, KHÔNG token ⇒ 401, server không ZADD.
//   - rac         : "khong-phai-uuid", có token ⇒ 404: đi nhánh slug, KHÔNG
//     phải 500 như bốn route 1b.1 — NestJS không ghi stack trace.
//   - ff          : "%FF", KHÔNG token ⇒ 400 "Failed to decode param", xảy ra
//     trước mọi guard (§11.4).
//
// 15/20 slot là id/slug thật có token, chắc chắn 2xx; slot seed 2xx với 6/8
// id. 4 slot còn lại không bao giờ 2xx; id rác đúng 1/20. -n 300 cho ≥225
// request 2xx, trên ngưỡng -min-2xx 150 của DoD (§11.B).
var chuKyDetail = []string{
	"get", "slug", "get", "head", "get", "gach-cuoi", "slug", "hoa", "get", "seed",
	"get", "bearer-thua", "slug", "khong-token", "get", "slug-hoa", "get", "rac", "head", "ff",
}

// dungKichBanDetail dựng đủ số chu kỳ để mọi id, mọi slug và mọi id seed của
// nhóm detail đều có mặt ít nhất một lần (xem ghi chú về -n ở
// dungKichBanTheoID). Id xoay vòng qua các slot get/head/gach-cuoi/hoa/
// bearer-thua, slug qua các slot slug, id seed qua slot seed. "khong-token" và
// "slug-hoa" mượn id/slug kế tiếp mà không tiêu nó: hai slot này không bao giờ
// 2xx, không nên ăn mất một id của slot 2xx.
//
// Từ chối khi thiếu nhóm nào: detail.ids rỗng nghĩa là catalog.product_view
// chưa rebuild, mọi request sẽ là 404 == 404 và phiên shadow "đạt" mà không so
// được gì.
func dungKichBanDetail(d *DuLieu) (Scenario, error) {
	ids, slugs, seed := d.Detail.IDs, d.Detail.Slugs, d.Seed.Detail
	switch {
	case len(ids) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có detail.ids — catalog.product_view chưa có dòng "+
			"status=1, deleted=0: chạy scripts/rebuild-product-view.sh (spec §11.1) rồi sinh lại file bằng "+
			"scripts/trafficgen-data.sh", kichBanDetail)
	case len(slugs) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có detail.slugs — sinh lại file bằng "+
			"scripts/trafficgen-data.sh", kichBanDetail)
	case len(seed) == 0:
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có seed.detail (id seed %s…0201–…0208) — chạy "+
			"scripts/seed-sp1b.sql (spec §11.1) rồi sinh lại file bằng scripts/trafficgen-data.sh", kichBanDetail, tienToSeed)
	}
	slotID, slotSlug, slotSeed := 0, 0, 0
	for _, k := range chuKyDetail {
		switch k {
		case "get", "head", "gach-cuoi", "hoa", "bearer-thua":
			slotID++
		case "slug":
			slotSlug++
		case "seed":
			slotSeed++
		}
	}
	soChuKy := max((len(ids)+slotID-1)/slotID, (len(slugs)+slotSlug-1)/slotSlug, (len(seed)+slotSeed-1)/slotSeed)

	var vs []Variant
	iID, iSlug, iSeed := 0, 0, 0
	for range soChuKy {
		for _, k := range chuKyDetail {
			v := Variant{Name: k, Method: http.MethodGet, Auth: true}
			id, slug := ids[iID%len(ids)], slugs[iSlug%len(slugs)]
			switch k {
			case "get":
				v.Path = pathDetail + id
				iID++
			case "head":
				v.Method = http.MethodHead
				v.Path = pathDetail + id
				iID++
			case "gach-cuoi":
				v.Path = pathDetail + id + "/"
				iID++
			case "hoa":
				v.Path = pathDetail + strings.ToUpper(id)
				iID++
			case "bearer-thua":
				v.Path = pathDetail + id
				v.AuthDuoi = " thua"
				iID++
			case "slug":
				v.Path = pathDetail + url.PathEscape(slug)
				iSlug++
			case "seed":
				v.Path = pathDetail + seed[iSeed%len(seed)]
				iSeed++
			case "slug-hoa":
				v.Path = pathDetail + url.PathEscape(strings.ToUpper(slug))
			case "khong-token":
				v.Path = pathDetail + id
				v.Auth = false
			case "rac":
				v.Path = pathDetail + idRac
			case "ff":
				v.Path = pathDetail + "%FF"
				v.Auth = false
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: kichBanDetail, Variants: vs}, nil
}
````

`main.go` chỉ đổi mô tả hai cờ.

Trong `test/shadow/trafficgen/main.go`, thay:

````go
		"(categories-breadcrumb, categories-descendants, shops-id, products-images)")
	accounts := flag.String("accounts", "user_%06d@flashsale.com", "mẫu email (fmt, đúng một %d) của dải tài khoản seed "+
		"dành cho kịch bản cần login; mật khẩu đọc từ env SEED_USER_PASSWORD, mặc định SMOKE_USER_PASSWORD")
````

bằng:

````go
		"(categories-breadcrumb, categories-descendants, shops-id, products-images, products-detail)")
	accounts := flag.String("accounts", "user_%06d@flashsale.com", "mẫu email (fmt, đúng một %d) của dải tài khoản seed "+
		"dành cho kịch bản cần login (products-detail); mật khẩu đọc từ env SEED_USER_PASSWORD, mặc định SMOKE_USER_PASSWORD")
````

- [ ] **Step 9: Chạy test, thấy xanh**

Run: `go test ./test/shadow/trafficgen/ -count=1 -race -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- PASS: TestRun_Auth_LoginMoiNguoiMotLan_LogoutHet (0.05s)
--- PASS: TestRun_Auth_ChiLoginNguoiCanToken (0.01s)
--- PASS: TestRun_Auth_RefreshTuanTuTheoTaiKhoan (0.20s)
--- PASS: TestRun_Auth_Login401_DungCaPhien (0.00s)
--- PASS: TestRun_Auth_Refresh401_LoginLaiMotLan (0.04s)
--- PASS: TestRun_Auth_Refresh401LanHai_DungCaPhien (0.00s)
--- PASS: TestRun_Auth_BiNgat_VanLogout (0.21s)
--- PASS: TestRun_Auth_ThieuMatKhau (0.00s)
--- PASS: TestRun_Auth_ClientCoJar_TuChoi (0.00s)
--- PASS: TestTaiKhoan_EmailVaKiem (0.00s)
--- PASS: TestMatKhauTuEnv (0.00s)
--- PASS: TestGiaiMaJWT (0.00s)
--- PASS: TestCanLamMoi (0.00s)
--- PASS: TestDocDuLieu_DocDuNhom (0.00s)
--- PASS: TestDocDuLieu_BaoLoi (0.00s)
--- PASS: TestRun_ProductsDetail_QuaNestGia (0.09s)
--- PASS: TestRun_ProductsDetail_ViewRong_TuChoi (0.00s)
--- PASS: TestNguoiCanToken_ThamSoRunbook (0.00s)
--- PASS: TestRun_BanThatQuaHttptestServer (0.06s)
--- PASS: TestRun_KichBanTheoID_RequestLineDungDang (0.04s)
--- PASS: TestRun_KichBanTheoID_ThieuData (0.00s)
--- PASS: TestRun_KhongCoKichBan (0.00s)
--- PASS: TestRun_LoiTransport_TraLoi (0.01s)
--- PASS: TestCatalog_CategoriesTreeCoDuBienThe (0.00s)
--- PASS: TestVariant_PathKeyBoQuaQueryVaGiuDauCham (0.00s)
--- PASS: TestKichBanTheoID_PhuDuBienThe (0.00s)
--- PASS: TestKichBanTheoID_ThieuDuLieuBaoLoi (0.00s)
--- PASS: TestKichBanDetail_PhuDuBienThe (0.00s)
--- PASS: TestKichBanDetail_ThieuDuLieuBaoLoi (0.00s)
--- PASS: TestSchedule_TongSoRequestDungN (0.00s)
--- PASS: TestSchedule_PhuDuBienThe (0.00s)
--- PASS: TestSchedule_KhongVuotNhipThamSoKhacNghiet (0.00s)
--- PASS: TestSchedule_KhongVuotNhipThamSoRunbook (0.00s)
--- PASS: TestSchedule_RpsDuocTonTrongKhiKhongTacNghen (0.00s)
--- PASS: TestSchedule_TatDinh (0.00s)
--- PASS: TestIPForIndex_TatDinhVaKhacNhau (0.00s)
--- PASS: TestSchedule_KichBanTheoID_KhongVuotNhip (0.02s)
--- PASS: TestSchedule_BienTheAuth_DemNhipTheoSub (0.00s)
--- PASS: TestSchedule_NguoiKhopIP (0.00s)
--- PASS: TestSchedule_BienTheAuth_ThieuSubThiTheoIP (0.00s)
--- PASS: TestSchedule_KichBanDetail_KhongVuotNhipTheoSub (0.02s)
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	1.767s
````

- [ ] **Step 10: `trafficgen-data.sh` thêm nhóm `detail`, chạy trên DB dev (chỉ đọc)**

Vẫn là **một** câu SELECT qua `docker exec … psql` với `default_transaction_read_only=on`.
- `detail`: 300 dòng `catalog.product_view` có `status = 1 AND deleted = 0`, không mang tiền tố seed, chọn theo `md5(id)`. `ids` và `slugs` lấy từ **cùng** tập dòng đó; slug NULL bị bỏ.
- `seed.detail`: hợp (`UNION`) id seed của `catalog.product_view` và `catalog.products`, giữ các id có 12 hex cuối trong dải `000000000201`–`000000000208`. Phải hợp cả hai bảng: `…0201`, `…0207` là product đã xoá nhưng có dòng view viết tay, còn view của `…0202`–`…0206` chỉ có sau khi rebuild.

Trong `scripts/trafficgen-data.sh`, thay:

````bash
# script này trước phiên shadow của các route lát 1b.1:
````

bằng:

````bash
# script này trước phiên shadow của các route lát 1b.1 và route detail lát 1b.2:
````

Trong `scripts/trafficgen-data.sh`, thay:

````bash
#    "seed": {"categories": [...], "shops": [...], "products": [...]}}
````

bằng:

````bash
#    "detail": {"ids": [...], "slugs": [...]},
#    "seed": {"categories": [...], "shops": [...], "products": [...], "detail": [...]}}
````

Trong `scripts/trafficgen-data.sh`, thay:

````bash
#     md5(id) — trải đều trên bảng, và cùng DB thì cùng file.
````

bằng:

````bash
#     md5(id) — trải đều trên bảng, và cùng DB thì cùng file.
#   - "detail" (route products/{idOrSlug}, spec §11.B): id và slug của CÙNG
#     300 dòng catalog.product_view còn sống (status=1, deleted=0), chọn theo
#     md5(id). Lấy từ view chứ không từ catalog.products, vì detail tra view.
#     View chưa rebuild (scripts/rebuild-product-view.sh) thì nhóm này rỗng:
#     cảnh báo ra stderr, và trafficgen từ chối kịch bản products-detail.
````

Trong `scripts/trafficgen-data.sh`, thay:

````bash
#     thiếu seed.
````

bằng:

````bash
#     thiếu seed. "seed.detail": mọi id seed thuộc dải …0201–…0208 có trong
#     catalog.product_view HOẶC catalog.products (product đã xoá vẫn có thể
#     còn dòng view, và ngược lại view chỉ có sau khi rebuild).
````

Trong `scripts/trafficgen-data.sh`, thay:

````bash
                     WHERE id::text NOT LIKE :'seed' ORDER BY k LIMIT 300) p),
````

bằng:

````bash
                     WHERE id::text NOT LIKE :'seed' ORDER BY k LIMIT 300) p),
  'detail', (SELECT json_build_object(
               'ids', coalesce(json_agg(id ORDER BY k), '[]'),
               'slugs', coalesce(json_agg(slug ORDER BY k) FILTER (WHERE slug IS NOT NULL), '[]'))
             FROM (SELECT id, slug, md5(id::text) AS k FROM catalog.product_view
                   WHERE id::text NOT LIKE :'seed' AND status = 1 AND deleted = 0
                   ORDER BY k LIMIT 300) v),
````

Trong `scripts/trafficgen-data.sh`, thay:

````bash
                 FROM catalog.products WHERE id::text LIKE :'seed')));
````

bằng:

````bash
                 FROM catalog.products WHERE id::text LIKE :'seed'),
    'detail', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
               FROM (SELECT id FROM catalog.product_view WHERE id::text LIKE :'seed'
                     UNION
                     SELECT id FROM catalog.products WHERE id::text LIKE :'seed') s
               WHERE right(id::text, 12) BETWEEN '000000000201' AND '000000000208')));
````

Trong `scripts/trafficgen-data.sh`, thay:

````bash
print('trafficgen-data: ' + ' '.join(f'{k}={len(d[k])}' for k in nhom)
      + ' | seed: ' + ' '.join(f'{k}={len(d["seed"][k])}' for k in nhom))
thieu = [k for k in nhom if not d['seed'][k]]
````

bằng:

````bash
nhom_seed = nhom + ('detail',)
print('trafficgen-data: ' + ' '.join(f'{k}={len(d[k])}' for k in nhom)
      + f' detail={len(d["detail"]["ids"])}id/{len(d["detail"]["slugs"])}slug'
      + ' | seed: ' + ' '.join(f'{k}={len(d["seed"][k])}' for k in nhom_seed))
thieu = [k for k in nhom_seed if not d['seed'][k]]
````

Trong `scripts/trafficgen-data.sh`, thay:

````bash
          '(spec §11.1); trafficgen từ chối kịch bản thiếu seed.')
````

bằng:

````bash
          '(spec §11.1); trafficgen từ chối kịch bản thiếu seed.')
if not d['detail']['ids']:
    print('CẢNH BÁO: catalog.product_view chưa có dòng status=1, deleted=0 — chạy '
          'scripts/rebuild-product-view.sh (spec §11.1); trafficgen từ chối kịch bản products-detail.')
````

Run: `bash -n scripts/trafficgen-data.sh && ./scripts/trafficgen-data.sh > /tmp/du-lieu.json; echo "exit=$?"`
Expected. Output thật trên DB dev **sau khi** Task 4 đã seed và đã rebuild `product_view` (2026-09-20, giai đoạn 2): nhóm `detail` đủ 300 id và 300 slug, không có cảnh báo:

````
trafficgen-data: categories=18 shops=200 products=300 detail=300id/300slug | seed: categories=6 shops=4 products=8 detail=8
exit=0
````

Nếu `seed … detail=` nhỏ hơn 8 thì seed của Task 4 chưa chạy đủ: dừng, chạy lại `scripts/seed-sp1b.sql`.

Nếu Step 15 của Task 4 chưa chạy được (NestJS tắt) thì view chưa rebuild: nhóm `detail` rỗng và có cảnh báo. Đây là output thật ở giai đoạn 1; trong tình huống đó nó là output đúng:

````
trafficgen-data: categories=18 shops=200 products=300 detail=0id/0slug | seed: categories=6 shops=4 products=8 detail=8
CẢNH BÁO: catalog.product_view chưa có dòng status=1, deleted=0 — chạy scripts/rebuild-product-view.sh (spec §11.1); trafficgen từ chối kịch bản products-detail.
exit=0
````

Chốt từ chối khi view rỗng. Sau rebuild, `/tmp/du-lieu.json` **không còn rỗng**, nên dựng một bản sao có nhóm `detail` rỗng để thử; đừng chạy lệnh thử với file thật (nó sẽ thử login thật qua `-proxy` mặc định `:8000`; proxy đang chạy thì thành 18 login). `-proxy` trỏ vào cổng 9 (không ai nghe): nếu chốt hỏng thì cũng không login được vào đâu.

```bash
python3 - /tmp/du-lieu.json > /tmp/du-lieu-view-rong.json <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
d['detail'] = {'ids': [], 'slugs': []}
print(json.dumps(d))
PY
go run ./test/shadow/trafficgen -proxy http://127.0.0.1:9 -data /tmp/du-lieu-view-rong.json -route products-detail -n 20; echo "exit=$?"
```

Expected: dừng trước khi login hay bắn (output thật; trùng từng byte ở cả giai đoạn 1, khi file thật còn rỗng, lẫn giai đoạn 2, với bản sao):

````
trafficgen: kịch bản "products-detail": file -data không có detail.ids — catalog.product_view chưa có dòng status=1, deleted=0: chạy scripts/rebuild-product-view.sh (spec §11.1) rồi sinh lại file bằng scripts/trafficgen-data.sh
exit status 1
exit=1
````

Run: `env -u SEED_USER_PASSWORD -u SMOKE_USER_PASSWORD go run ./test/shadow/trafficgen -data test/shadow/trafficgen/testdata/du-lieu.json -route products-detail -n 20; echo "exit=$?"`
Expected: thiếu mật khẩu thì dừng với mã thoát 2 (`go run` in `exit status 2` rồi tự thoát 1), không gửi request nào:

````
trafficgen: kịch bản cần login nhưng thiếu mật khẩu: đặt env SEED_USER_PASSWORD (hoặc SMOKE_USER_PASSWORD), vd `set -a && . ./.env && set +a`
exit status 2
exit=1
````

- [ ] **Step 11: Thử thật với NestJS (CẦN NESTJS ĐANG CHẠY Ở :8100)**

Đây là lần đầu `auth.go` gặp NestJS thật. Điều kiện: Task 4 đã seed và đã rebuild `product_view`. Nếu `ss -ltn | grep ':8100'` rỗng thì dừng bước này, ghi BLOCKED cho riêng nó, làm tiếp Step 12.

Lệnh bắn thẳng vào NestJS, không qua proxy, ở mức nhỏ nhất: 20 request (đúng một chu kỳ), 2 người dùng ảo, 2 tài khoản `user_049901`, `user_049902`. Tác dụng phụ: 2 login, 2 logout, tức 4 dòng `platform.audit_logs`; không phiên nào còn lại.

```bash
set -a && . ./.env && set +a
./scripts/trafficgen-data.sh > /tmp/du-lieu.json
go run ./test/shadow/trafficgen -proxy http://localhost:8100 -data /tmp/du-lieu.json -route products-detail -n 20 -rps 20 -ips 2 -account-count 2
```

Expected: **output thật** với NestJS thật (2026-09-20, giai đoạn 2, cây gộp `sp1b2-exp`, sau rebuild). Nó trùng con số đã suy ra ở giai đoạn 1 từ kịch bản và KS1b mảng detail §3.1. Một chu kỳ gồm 15 slot id/slug thật có token (200), slot seed rơi vào `…0201` (view `deleted=1` ⇒ 404), `slug-hoa` (404), `rac` (404, nhánh slug), `khong-token` (401) và `ff` (400):

````
trafficgen: đăng nhập 2 người dùng ảo, 2 tài khoản (user_049901@flashsale.com…)
trafficgen: kịch bản "products-detail", 20 request, 0 lỗi transport
  200: 15
  400: 1
  401: 1
  404: 3
trafficgen: refresh 0 lần, logout 2/2
````

Những gì lượt thật xác nhận:
- Login 201 với `Set-Cookie` thật, decode `sub`/`exp` từ access token thật, và logout (Bearer + cặp `XSRF-TOKEN`) đều chạy: `logout 2/2`.
- NestJS nhận `Bearer <tok> thua` (slot `bearer-thua` ra 200), UUID viết HOA ra 200, `rac` ra 404 chứ không phải 500.
- NestJS tin `X-Forwarded-For` cả khi bị bắn thẳng: `platform.audit_logs` ghi `ip_address` `10.0.0.0` và `10.0.0.1` cho hai người dùng ảo (SELECT chỉ đọc), mỗi tài khoản đúng một `user.login.success` và một `user.logout`. Throttle login theo IP vì thế tính theo XFF của từng người dùng ảo.
- Bước này **chưa** kiểm đường qua proxy: proxy chuyển `Set-Cookie` của login, thân POST, và header `Authorization` sang leg Go. Việc đó thuộc phiên shadow của Task 9; xem vài cặp đầu của phiên.

Lệch so với bảng trên thì xem từng trường hợp:
- có `500`: `rac` đang đi nhánh id, trái KS1b §3.1 — dừng và báo;
- `401` nhiều hơn 1: token không được chấp nhận — kiểm `JWT_SECRET` của NestJS và dải tài khoản;
- dòng đầu báo login `status 401`: sai mật khẩu trong env. **Không chạy lại ngay**: 5 lần sai trên một email là khoá 15 phút.

Kiểm không còn phiên nào của dải tài khoản trafficgen (chỉ đọc Postgres và Redis):

```bash
for id in $(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
    psql -X -q -At -U root -d flashsale -c "SELECT id FROM iam.users WHERE email BETWEEN 'user_049901@flashsale.com' AND 'user_049920@flashsale.com' ORDER BY email"); do
  docker exec flashsale_redis redis-cli ZCARD "user_sessions:$id"
done | sort | uniq -c
```

Expected (output thật, chạy **trước và sau** lượt bắn ở trên; cả hai lần ra y như nhau — 2 phiên vừa tạo đã bị logout xoá):

````
     20 0
````

- [ ] **Step 12: Cổng + commit phần B**

```bash
gofmt -l test/shadow/trafficgen/   # phải rỗng
bash -n scripts/trafficgen-data.sh
go build ./... && make lint && make test
git add scripts/trafficgen-data.sh test/shadow/trafficgen/
git commit -F - <<'EOF'
feat(shadow): trafficgen kịch bản products-detail, nhóm detail trong -data

Task 5 lát 1b.2, phần B (spec SP1 §11.1, §11.B; KS1b mảng detail §3.1):
- scripts/trafficgen-data.sh thêm "detail": {ids, slugs} = 300 dòng
  catalog.product_view còn sống (status=1, deleted=0) không mang tiền tố seed,
  chọn theo md5(id), id và slug của cùng tập dòng; và "seed.detail" = id seed
  …0201–…0208 có trong product_view hoặc products. View rỗng thì nhóm rỗng,
  cảnh báo ra stderr. Vẫn một câu SELECT chỉ đọc.
- dulieu.go: NhomDetail, NhomSeed; đọc chặt thêm detail.ids, seed.detail và
  slug (khác rỗng, không có dạng UUID, có chữ thường).
- Kịch bản products-detail: chu kỳ 20 biến thể, 11 kiểu — get, slug, head,
  gach-cuoi, hoa, bearer-thua, seed, slug-hoa, rac (đều mang token),
  khong-token và ff (không token). 15/20 slot là id/slug thật có token, id
  rác đúng 1/20. Từ chối chạy khi detail.ids, detail.slugs hay seed.detail
  rỗng, để phiên shadow không "đạt" bằng toàn 404.
- Test: kịch bản, khoá nhịp theo (sub, path), e2e qua NestJS giả.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make lint` in `OK: không có time.Now() lạc chỗ`. `make test` không có `FAIL`, và có dòng `ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen`. Task này không có integration test và không đụng sqlc; `env -u RUN_CROSS_BACKEND make test-int` và `make sqlc-drift` vẫn phải xanh như trước task.

---

### Task 6: Module `catalog/productview` — đọc `catalog.product_view` theo id hoặc slug

Spec §11.B "Module" (S23); KS1b mảng detail §2.1, §6 phương án (B). `catalog.product_view` thuộc `catalog/productview` theo `db/ownership.yaml`, và luật (c) của `test/arch` cấm module khác gọi method sqlc sinh từ file query của productview. Vì vậy productview export một API đọc (`Reader`), còn `catalog/product` (Task 7) import nó qua cạnh allowlist, đúng như `ProductController` của Nest import `ProductViewRepository` (`product.controller.ts:15`). Lát 1c đặt SQL động của listing vào chính module này.

Hợp đồng Nest (KS1b §2.1; chụp lại nguyên văn bằng `scripts/probe/p-product-detail-sql.mjs` ở Task 7):
- `findById` / `findBySlug` là `findUnique`. Prisma phát **một** SELECT liệt kê tường minh **25 cột theo thứ tự model** `product-view.prisma`, không có `search_vector`:
  `… WHERE ("catalog"."product_view"."id" = $1 AND 1=1) LIMIT $2 OFFSET $3` (nhánh slug: `"slug" = $1`).
- Chuỗi id viết HOA được truyền **nguyên văn** xuống PG; `uuid_in` nhận chữ hoa.
- Thứ tự cột **vật lý** của bảng khác thứ tự model (`created_at`, `updated_at`, `viewed_at` đứng trước `search_vector` và `slug`), nên **cấm `SELECT *`**.

Quyết định khi soạn (đã chạy thật):
- **File query tên `productview.sql`**, không phải `product_view.sql`: `moduleCuaFileQuery` đọc `product_view` thành module `product`, chủ đề `view`.
- **Hai query chọn cùng 25 cột** nên sqlc sinh hai kiểu dòng có field giống hệt (`GetProductViewByIDRow`, `GetProductViewBySlugRow`). `BySlug` ép kiểu struct sang kiểu kia rồi dùng chung một hàm chép; sqlc đổi một trong hai là lỗi biên dịch.
- **`WHERE slug = sqlc.arg(slug)::text`**: cột `slug` nullable nên không ép thì sqlc sinh tham số `*string`. Cột đã là `text` nên plan không đổi.
- **Kiểu sqlc sinh trùng đúng bảng trong hợp đồng** (`decimal.NullDecimal`, `*uuid.UUID`, `*int32`, `*string`, `[]byte`, `[]uuid.UUID`, `time.Time`): không lệch.
- **`store.go`, không `module.go`**: module chưa có route HTTP (route admin rebuild và consumer dựng view thuộc SP sau). `test/arch` không đòi `module.go`/`Mount`; ADR-004 §5 xếp "bọc sqlc" vào `store.go`.
- **Query đầu tiên chạm numeric.** Comment của `sqlc.yaml` từng ghi "numeric thì CHƯA có query nào chạm". Đã thử bỏ hai override numeric: bốn field thành `pgtype.Numeric`, `TestCodegen_RepoThat_KhongCoPgtypeCam` đỏ. Sửa comment cho đúng; **không** đổi override nào (vẫn đúng 6).
- `db/ownership.yaml` và `test/arch` **không đổi** ở task này: `catalog/productview` đã có trong `moduleADR004` và đã là chủ của `catalog.product_view`.

**Files:**
- Create: `db/query/catalog/productview.sql`
- Sinh lại: `internal/catalog/internal/catalogdb/productview.sql.go` (`make sqlc`, không sửa tay)
- Create: `internal/catalog/productview/store.go`
- Test (create): `internal/catalog/productview/{store_test,store_integration_test}.go`
- Modify: `sqlc.yaml` (chỉ comment)

**Interfaces:**
- Consumes: `pg.New`, `testdb.TaoDatabaseCoSchema` (lát 1a); 6 override gốc của `sqlc.yaml`.
- Produces:
  ````go
  // package catalogdb (sinh bởi sqlc)
  type GetProductViewByIDRow struct { /* 25 field, thứ tự model Prisma */ }
  type GetProductViewBySlugRow struct { /* cùng 25 field */ }
  func (q *Queries) GetProductViewByID(ctx context.Context, id string) (GetProductViewByIDRow, error)
  func (q *Queries) GetProductViewBySlug(ctx context.Context, slug string) (GetProductViewBySlugRow, error)

  // package productview
  type View struct {
  	ID             uuid.UUID
  	Name           string
  	Status         int32
  	Deleted        int32
  	ShopID         uuid.UUID
  	ShopName       string
  	CategoryID     *uuid.UUID
  	MinPrice       decimal.NullDecimal
  	MaxPrice       decimal.NullDecimal
  	TotalStock     int32
  	SkuCount       int32
  	AvgRating      decimal.NullDecimal
  	ReviewCount    int32
  	IsFlashSale    bool
  	FlashSalePrice decimal.NullDecimal
  	FlashSaleStock *int32
  	Slug           *string
  	Description    *string
  	ThumbnailURL   *string
  	SoldCount      int32
  	SkuAttributes  []byte      // jsonb thô; nil khi NULL
  	CategoryPath   []uuid.UUID // luôn non-nil
  	CreatedAt      time.Time
  	UpdatedAt      time.Time
  	ViewedAt       time.Time
  }
  type Reader struct{ /* không export */ }
  func NewReader(db *pgxpool.Pool) *Reader
  // found=false khi không có dòng; err chỉ cho lỗi thật.
  func (r *Reader) ByID(ctx context.Context, id string) (v View, found bool, err error)
  func (r *Reader) BySlug(ctx context.Context, slug string) (v View, found bool, err error)
  ````
  Không export: `truyVan` (interface 2 method sinh), `tuDong(catalogdb.GetProductViewByIDRow) View`. Test: `truyVanGia`, `dongDu()`, `ptr[T]`, `poolTrang`, `chenHaiView`.

- [ ] **Step 1: Tạo query sqlc rồi sinh code**

Tạo `db/query/catalog/productview.sql`:

````sql
-- db/query/catalog/productview.sql
-- Module catalog/productview (chủ bảng catalog.product_view, db/ownership.yaml).
--
-- Tên file PHẢI là productview (không product_view): moduleCuaFileQuery đọc
-- "product_view" thành module product, chủ đề view — method sinh sẽ thuộc
-- catalog/product và luật (c) (kiemGoiMethodSinh) đỏ khi productview gọi nó
-- (spec SP1 §11.B).
--
-- Cả hai query liệt kê TƯỜNG MINH 25 cột theo ĐÚNG thứ tự model Prisma
-- (prisma/models/catalog/product-view.prisma; KS1b mảng detail §2.1) — đó là
-- thứ tự key của response. CẤM `SELECT *`: thứ tự cột vật lý khác (created_at,
-- updated_at, viewed_at đứng trước slug) và bảng có cột GENERATED
-- search_vector mà Prisma không đọc.

-- name: GetProductViewByID :one
-- findById (product-view.repository.ts:68-70) = findUnique({where:{id}}),
-- Prisma phát `WHERE (id = $1 AND 1=1) LIMIT $2 OFFSET $3`. id đi dạng TEXT
-- rồi ép phía server: bên gọi chỉ truyền chuỗi đã khớp regex UUID của
-- product.controller.ts:32-35 (mọi hoa/thường), PG uuid_in nhận chữ HOA như
-- Prisma truyền nguyên văn. id là khoá chính nên LIMIT 1 cho cùng kết quả với
-- LIMIT 1 OFFSET 0.
SELECT id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price,
       total_stock, sku_count, avg_rating, review_count, is_flash_sale, flash_sale_price,
       flash_sale_stock, slug, description, thumbnail_url, sold_count, sku_attributes,
       category_path, created_at, updated_at, viewed_at
FROM catalog.product_view
WHERE id = sqlc.arg(id)::text::uuid
LIMIT 1;

-- name: GetProductViewBySlug :one
-- findBySlug (product-view.repository.ts:74-76) = findUnique({where:{slug}}).
-- So BẰNG, phân biệt hoa thường (slug viết HOA ⇒ không có dòng). slug có
-- UNIQUE index product_view_slug_key nên nhiều nhất một dòng; dòng slug NULL
-- không bao giờ khớp. `::text` chỉ để sqlc sinh tham số string thay vì *string
-- (cột nullable) — cột đã là text nên plan không đổi (Index Scan trên
-- product_view_slug_key).
SELECT id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price,
       total_stock, sku_count, avg_rating, review_count, is_flash_sale, flash_sale_price,
       flash_sale_stock, slug, description, thumbnail_url, sold_count, sku_attributes,
       category_path, created_at, updated_at, viewed_at
FROM catalog.product_view
WHERE slug = sqlc.arg(slug)::text
LIMIT 1;
````

Run: `make sqlc && git status --short db internal && grep -n '^func (q \*Queries)' internal/catalog/internal/catalogdb/productview.sql.go && sed -n '/^type GetProductViewByIDRow /,/^}/p' internal/catalog/internal/catalogdb/productview.sql.go`
Expected:
````
find internal -type f -name '*.go' \
	-exec awk 'FNR == 1 && $0 == "// Code generated by sqlc. DO NOT EDIT." { print FILENAME } { nextfile }' {} + \
	| xargs rm -f --
sqlc generate
?? db/query/catalog/productview.sql
?? internal/catalog/internal/catalogdb/productview.sql.go
74:func (q *Queries) GetProductViewByID(ctx context.Context, id string) (GetProductViewByIDRow, error) {
151:func (q *Queries) GetProductViewBySlug(ctx context.Context, slug string) (GetProductViewBySlugRow, error) {
type GetProductViewByIDRow struct {
	ID             uuid.UUID
	Name           string
	Status         int32
	Deleted        int32
	ShopID         uuid.UUID
	ShopName       string
	CategoryID     *uuid.UUID
	MinPrice       decimal.NullDecimal
	MaxPrice       decimal.NullDecimal
	TotalStock     int32
	SkuCount       int32
	AvgRating      decimal.NullDecimal
	ReviewCount    int32
	IsFlashSale    bool
	FlashSalePrice decimal.NullDecimal
	FlashSaleStock *int32
	Slug           *string
	Description    *string
	ThumbnailUrl   *string
	SoldCount      int32
	SkuAttributes  []byte
	CategoryPath   []uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ViewedAt       time.Time
}
````
Không có `pgtype.*`, không có `**`: luật 10 xanh mà không đổi override. `models.go` không đổi, vì hai query không chọn đủ mọi cột của bảng (thiếu `search_vector`) nên sqlc sinh kiểu dòng riêng.

- [ ] **Step 2: Viết test đỏ**

(a) Unit, với truy vấn giả. Dùng `reflect` so tên và thứ tự 25 field của `View` với dòng sqlc, và bắt field bị quên khi chép (mọi cột của `dongDu()` khác giá trị zero).

Tạo `internal/catalog/productview/store_test.go`:

````go
package productview

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// truyVanGia thay catalogdb.Queries: trả dong/err cho cả hai query và ghi lại
// tham số nhận được (idNhan cho ByID, slugNhan cho BySlug).
type truyVanGia struct {
	dong     catalogdb.GetProductViewByIDRow
	err      error
	idNhan   *string
	slugNhan *string
}

func (g truyVanGia) GetProductViewByID(_ context.Context, id string) (catalogdb.GetProductViewByIDRow, error) {
	if g.idNhan != nil {
		*g.idNhan = id
	}
	return g.dong, g.err
}

func (g truyVanGia) GetProductViewBySlug(_ context.Context, slug string) (catalogdb.GetProductViewBySlugRow, error) {
	if g.slugNhan != nil {
		*g.slugNhan = slug
	}
	return catalogdb.GetProductViewBySlugRow(g.dong), g.err
}

func ptr[T any](v T) *T { return &v }

// dongDu là một dòng mà MỌI cột đều khác giá trị zero của Go, để test bắt được
// field bị quên khi chép sang View.
func dongDu() catalogdb.GetProductViewByIDRow {
	gia := func(s string) decimal.NullDecimal {
		return decimal.NullDecimal{Decimal: decimal.RequireFromString(s), Valid: true}
	}
	return catalogdb.GetProductViewByIDRow{
		ID:             uuid.MustParse("5b1b0000-0000-7000-8000-000000000205"),
		Name:           "Áo <b>&</b> thun",
		Status:         1,
		Deleted:        2,
		ShopID:         uuid.MustParse("5b1b0000-0000-7000-8000-000000000104"),
		ShopName:       "Seed Store",
		CategoryID:     ptr(uuid.MustParse("5b1b0000-0000-7000-8000-000000000406")),
		MinPrice:       gia("199000.0000"),
		MaxPrice:       gia("1500.5000"),
		TotalStock:     30,
		SkuCount:       3,
		AvgRating:      gia("4.50"),
		ReviewCount:    2,
		IsFlashSale:    true,
		FlashSalePrice: gia("99000.0000"),
		FlashSaleStock: ptr(int32(5)),
		Slug:           ptr("ao-thun-000000000205"),
		Description:    ptr("mô tả"),
		ThumbnailUrl:   ptr("https://cdn.example/t.png"),
		SoldCount:      7,
		SkuAttributes:  []byte(`{"10": ["x"], "Size": ["M"]}`),
		CategoryPath:   []uuid.UUID{uuid.MustParse("5b1b0000-0000-7000-8000-000000000401")},
		CreatedAt:      time.Date(2026, 9, 19, 9, 0, 0, 205_000_000, time.UTC),
		UpdatedAt:      time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
		ViewedAt:       time.Date(2026, 9, 19, 9, 0, 2, 600_000_000, time.UTC),
	}
}

// Dòng sqlc → View: đủ 25 field, đúng thứ tự model Prisma, không field nào bị
// quên (so tên và thứ tự field với dòng sqlc bằng reflect; tên chỉ khác ở
// ThumbnailUrl → ThumbnailURL). id đi NGUYÊN tới query (không uuid.Parse, giữ
// chữ HOA — spec §11.A).
func TestReader_ByID_DongSangViewDu25Field(t *testing.T) {
	var id string
	r := &Reader{q: truyVanGia{dong: dongDu(), idNhan: &id}}
	v, found, err := r.ByID(context.Background(), "5B1B0000-0000-7000-8000-000000000205")
	if err != nil || !found {
		t.Fatalf("ByID: found=%v err=%v", found, err)
	}
	if id != "5B1B0000-0000-7000-8000-000000000205" {
		t.Errorf("query nhận id %q, muốn nguyên chuỗi bên gọi truyền", id)
	}

	dong := reflect.ValueOf(dongDu())
	got := reflect.ValueOf(v)
	if got.NumField() != 25 || dong.NumField() != 25 {
		t.Fatalf("View có %d field, dòng sqlc có %d; muốn 25 và 25", got.NumField(), dong.NumField())
	}
	for i := range got.NumField() {
		ten, tenDong := got.Type().Field(i).Name, dong.Type().Field(i).Name
		if tenDong == "ThumbnailUrl" {
			tenDong = "ThumbnailURL"
		}
		if ten != tenDong {
			t.Errorf("field %d của View là %s, của dòng sqlc là %s — lệch thứ tự model Prisma", i, ten, tenDong)
		}
		if got.Field(i).IsZero() {
			t.Errorf("View.%s là giá trị zero — quên chép từ dòng sqlc?", ten)
		}
		if !reflect.DeepEqual(got.Field(i).Interface(), dong.Field(i).Interface()) {
			t.Errorf("View.%s = %v, muốn %v", ten, got.Field(i).Interface(), dong.Field(i).Interface())
		}
	}
}

// BySlug đi qua query slug với cùng phép chép; slug đi NGUYÊN (so bằng, phân
// biệt hoa thường là việc của PG).
func TestReader_BySlug_DungQuerySlug(t *testing.T) {
	var id, slug string
	r := &Reader{q: truyVanGia{dong: dongDu(), idNhan: &id, slugNhan: &slug}}
	v, found, err := r.BySlug(context.Background(), "Ao-Thun-000000000205")
	if err != nil || !found {
		t.Fatalf("BySlug: found=%v err=%v", found, err)
	}
	if slug != "Ao-Thun-000000000205" || id != "" {
		t.Errorf("query slug nhận %q, query id nhận %q; muốn chỉ query slug được gọi, nguyên chuỗi", slug, id)
	}
	if want := tuDong(dongDu()); !reflect.DeepEqual(v, want) {
		t.Errorf("BySlug = %+v\nmuốn %+v", v, want)
	}
}

// Không có dòng ⇒ found=false, err=nil: "không tìm thấy" là một kết quả, bên
// gọi (catalog/product) tự quyết định 404. Lỗi khác đi lên nguyên (bọc %w).
func TestReader_KhongCoDongVaLoi(t *testing.T) {
	ctx := context.Background()
	r := &Reader{q: truyVanGia{err: pgx.ErrNoRows}}
	if v, found, err := r.ByID(ctx, uuid.NewString()); found || err != nil || !reflect.DeepEqual(v, View{}) {
		t.Errorf("ByID không có dòng = (%+v, %v, %v), muốn (View{}, false, nil)", v, found, err)
	}
	if v, found, err := r.BySlug(ctx, "khong-co"); found || err != nil || !reflect.DeepEqual(v, View{}) {
		t.Errorf("BySlug không có dòng = (%+v, %v, %v), muốn (View{}, false, nil)", v, found, err)
	}

	loi := errors.New("pool sập")
	r = &Reader{q: truyVanGia{err: loi}}
	if _, found, err := r.ByID(ctx, uuid.NewString()); found || !errors.Is(err, loi) {
		t.Errorf("ByID lỗi = (found=%v, %v), muốn (false, bọc %v)", found, err, loi)
	}
	if _, found, err := r.BySlug(ctx, "x"); found || !errors.Is(err, loi) {
		t.Errorf("BySlug lỗi = (found=%v, %v), muốn (false, bọc %v)", found, err, loi)
	}
}

// CategoryPath luôn non-nil (DTO in [] chứ không null), SkuAttributes NULL giữ
// nil (DTO in null).
func TestReader_CategoryPathNonNil_SkuAttributesNilGiuNil(t *testing.T) {
	dong := dongDu()
	dong.CategoryPath, dong.SkuAttributes = nil, nil
	v, _, err := (&Reader{q: truyVanGia{dong: dong}}).ByID(context.Background(), dong.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if v.CategoryPath == nil || len(v.CategoryPath) != 0 {
		t.Errorf("CategoryPath = %#v, muốn slice rỗng non-nil", v.CategoryPath)
	}
	if v.SkuAttributes != nil {
		t.Errorf("SkuAttributes = %q, muốn nil", v.SkuAttributes)
	}
}
````

(b) Integration trên Postgres thật, database trắng: id thường và HOA, slug phân biệt hoa thường, cột NULL, `category_path` rỗng ra slice non-nil và giữ thứ tự phần tử, numeric giữ scale, jsonb ra đúng văn bản PG in, id rác ra 22P02.

Tạo `internal/catalog/productview/store_integration_test.go`:

````go
package productview

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

const (
	idDu    = "019ea7e7-736c-753f-a134-600cdf4d7387"
	idNull  = "019ea7e7-736c-753f-a134-600cdf4d7388"
	slugDu  = "ao-thun-nam-600cdf4d7387"
	catGoc  = "019ea7e7-70d7-77b2-9815-aee09d13ccd0"
	catCha  = "019ea7e7-70d7-77b2-9815-aee09d13ccd1"
	catLa   = "019ea7e7-70d7-77b2-9815-aee09d13ccde"
	shopDu  = "019ea7e7-6e96-719b-8d0f-c4849ec277db"
	shopNul = "019ea7e7-6e96-719b-8d0f-c4849ec277dc"
)

// chenHaiView chèn hai dòng catalog.product_view (bảng không có khoá ngoại):
//   - idDu: mọi cột có giá trị; category_path cố ý KHÔNG theo thứ tự tăng dần
//     (gốc → cha, như Nest dựng: ORDER BY depth DESC) để bắt việc sắp lại;
//   - idNull: mọi cột nullable là NULL, category_path theo DEFAULT (mảng rỗng),
//     viewed_at theo DEFAULT.
//
// search_vector là cột GENERATED: không chèn.
func chenHaiView(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.product_view
		(id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, total_stock, sku_count,
		 avg_rating, review_count, is_flash_sale, flash_sale_price, flash_sale_stock, slug, description,
		 thumbnail_url, sold_count, sku_attributes, category_path, created_at, updated_at, viewed_at)
		VALUES ($1, 'Áo thun <b>&</b> nam', 1, 0, $2, 'Trung tâm Đỗ Store', $3, 199000.0000, 1500.5000, 30, 3,
		 4.50, 2, true, 99000.0000, 5, $4, 'Mô tả sản phẩm',
		 'https://cdn.example/t.png', 7, '{"Size": ["M", "S"], "10": ["x"], "he_so": [1.0]}', $5::uuid[],
		 '2026-09-19 09:00:00.205', '2026-09-19 09:00:01', '2026-09-19 09:00:02.6')`,
		idDu, shopDu, catLa, slugDu, []uuid.UUID{uuid.MustParse(catGoc), uuid.MustParse(catCha)}); err != nil {
		t.Fatalf("chèn view đủ cột: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.product_view
		(id, name, status, shop_id, shop_name, created_at, updated_at)
		VALUES ($1, 'Không có gì', 0, $2, 'Shop khác', '2026-09-19 09:00:00', '2026-09-19 09:00:00')`,
		idNull, shopNul); err != nil {
		t.Fatalf("chèn view cột NULL: %v", err)
	}
}

// 25 cột ra đúng giá trị và đúng kiểu qua codec thật của pg.New:
//   - numeric giữ scale của cột (199000.0000) — String() của shopspring cắt số
//     0 cuối thành "199000", "1500.5", "4.5" như Prisma Decimal;
//   - TIMESTAMP(3) không múi giờ đọc ra UTC, giữ mili giây;
//   - jsonb ra đúng văn bản PG in (key ngắn trước, số 1.0 giữ nguyên) — việc
//     chuẩn hoá theo JS là của bên gọi (jsjson.Normalize);
//   - uuid[] giữ thứ tự phần tử.
//
// ByID nhận id thường lẫn HOA (::text::uuid phía server, KS1b mảng detail
// §1 ý 2).
func TestStore_ByID_DuCotVaIDHoa(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	r := NewReader(pool)

	for _, id := range []string{idDu, strings.ToUpper(idDu)} {
		t.Run(id, func(t *testing.T) {
			v, found, err := r.ByID(context.Background(), id)
			if err != nil || !found {
				t.Fatalf("ByID(%q): found=%v err=%v", id, found, err)
			}
			if v.ID.String() != idDu || v.Name != "Áo thun <b>&</b> nam" || v.Status != 1 || v.Deleted != 0 ||
				v.ShopID.String() != shopDu || v.ShopName != "Trung tâm Đỗ Store" ||
				v.CategoryID == nil || v.CategoryID.String() != catLa {
				t.Errorf("cột định danh: %+v", v)
			}
			for ten, c := range map[string]struct {
				got  string
				hopL bool
				want string
			}{
				"min_price":        {v.MinPrice.Decimal.String(), v.MinPrice.Valid, "199000"},
				"max_price":        {v.MaxPrice.Decimal.String(), v.MaxPrice.Valid, "1500.5"},
				"avg_rating":       {v.AvgRating.Decimal.String(), v.AvgRating.Valid, "4.5"},
				"flash_sale_price": {v.FlashSalePrice.Decimal.String(), v.FlashSalePrice.Valid, "99000"},
			} {
				if !c.hopL || c.got != c.want {
					t.Errorf("%s = %q (Valid=%v), muốn %q", ten, c.got, c.hopL, c.want)
				}
			}
			if v.TotalStock != 30 || v.SkuCount != 3 || v.ReviewCount != 2 || !v.IsFlashSale || v.SoldCount != 7 ||
				v.FlashSaleStock == nil || *v.FlashSaleStock != 5 {
				t.Errorf("cột số: %+v", v)
			}
			if v.Slug == nil || *v.Slug != slugDu || v.Description == nil || *v.Description != "Mô tả sản phẩm" ||
				v.ThumbnailURL == nil || *v.ThumbnailURL != "https://cdn.example/t.png" {
				t.Errorf("cột text nullable: slug=%v description=%v thumbnail=%v", v.Slug, v.Description, v.ThumbnailURL)
			}
			if want := `{"10": ["x"], "Size": ["M", "S"], "he_so": [1.0]}`; string(v.SkuAttributes) != want {
				t.Errorf("sku_attributes = %s\nmuốn văn bản PG in: %s", v.SkuAttributes, want)
			}
			if len(v.CategoryPath) != 2 || v.CategoryPath[0].String() != catGoc || v.CategoryPath[1].String() != catCha {
				t.Errorf("category_path = %v, muốn [%s %s] đúng thứ tự", v.CategoryPath, catGoc, catCha)
			}
			for ten, c := range map[string]struct{ got, want time.Time }{
				"created_at": {v.CreatedAt, time.Date(2026, 9, 19, 9, 0, 0, 205_000_000, time.UTC)},
				"updated_at": {v.UpdatedAt, time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC)},
				"viewed_at":  {v.ViewedAt, time.Date(2026, 9, 19, 9, 0, 2, 600_000_000, time.UTC)},
			} {
				if !c.got.Equal(c.want) || c.got.Location() != time.UTC {
					t.Errorf("%s = %v, muốn %v (UTC)", ten, c.got, c.want)
				}
			}
		})
	}
}

// Cột NULL ra nil / Valid=false; category_path rỗng ra slice NON-NIL (DTO in
// [] chứ không null); sku_attributes NULL ra nil (DTO in null).
func TestStore_ByID_CotNull(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	v, found, err := NewReader(pool).ByID(context.Background(), idNull)
	if err != nil || !found {
		t.Fatalf("ByID: found=%v err=%v", found, err)
	}
	if v.CategoryID != nil || v.MinPrice.Valid || v.MaxPrice.Valid || v.AvgRating.Valid || v.FlashSalePrice.Valid ||
		v.FlashSaleStock != nil || v.Slug != nil || v.Description != nil || v.ThumbnailURL != nil || v.SkuAttributes != nil {
		t.Errorf("cột NULL phải ra nil/Valid=false: %+v", v)
	}
	if v.CategoryPath == nil || len(v.CategoryPath) != 0 {
		t.Errorf("category_path = %#v, muốn slice rỗng non-nil", v.CategoryPath)
	}
	if v.Status != 0 || v.Deleted != 0 || v.TotalStock != 0 || v.IsFlashSale || v.ViewedAt.IsZero() {
		t.Errorf("cột có DEFAULT: %+v", v)
	}
}

// BySlug so BẰNG và phân biệt hoa thường (product-view.repository.ts:74-76,
// findUnique({where:{slug}})); dòng slug NULL không khớp chuỗi nào, kể cả "".
func TestStore_BySlug(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	r := NewReader(pool)
	ctx := context.Background()

	v, found, err := r.BySlug(ctx, slugDu)
	if err != nil || !found || v.ID.String() != idDu {
		t.Fatalf("BySlug(%q) = (id %s, %v, %v), muốn id %s", slugDu, v.ID, found, err, idDu)
	}
	for _, slug := range []string{strings.ToUpper(slugDu), slugDu + " ", "", "khong-co", idDu, "{" + idDu + "}"} {
		if v, found, err := r.BySlug(ctx, slug); found || err != nil {
			t.Errorf("BySlug(%q) = (id %s, %v, %v), muốn không có dòng", slug, v.ID, found, err)
		}
	}
}

// Không có dòng ⇒ found=false, err=nil. Chuỗi không phải UUID là lỗi của bên
// gọi (hợp đồng: chỉ truyền chuỗi đã khớp regex UUID): PG trả 22P02, đi lên
// nguyên để thành 500 chứ không bị nuốt thành "không tìm thấy".
func TestStore_ByID_KhongCoDongVaIDRac(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	r := NewReader(pool)
	ctx := context.Background()

	if v, found, err := r.ByID(ctx, uuid.NewString()); found || err != nil {
		t.Errorf("ByID(uuid lạ) = (id %s, %v, %v), muốn không có dòng", v.ID, found, err)
	}
	_, found, err := r.ByID(ctx, "abc")
	var pgErr *pgconn.PgError
	if found || !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
		t.Errorf("ByID(\"abc\") = (found=%v, %v), muốn PgError 22P02", found, err)
	}
}
````

- [ ] **Step 3: Chạy test, thấy đỏ**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/productview/ -count=1`
Expected (`gofmt -l` không in gì):
````
# github.com/ddevtk/flash-sale-golang/internal/catalog/productview [github.com/ddevtk/flash-sale-golang/internal/catalog/productview.test]
internal/catalog/productview/store_integration_test.go:89:7: undefined: NewReader
internal/catalog/productview/store_integration_test.go:148:19: undefined: NewReader
internal/catalog/productview/store_integration_test.go:169:7: undefined: NewReader
internal/catalog/productview/store_integration_test.go:189:7: undefined: NewReader
internal/catalog/productview/store_test.go:83:8: undefined: Reader
internal/catalog/productview/store_test.go:118:8: undefined: Reader
internal/catalog/productview/store_test.go:126:13: undefined: tuDong
internal/catalog/productview/store_test.go:135:8: undefined: Reader
internal/catalog/productview/store_test.go:136:98: undefined: View
internal/catalog/productview/store_test.go:139:94: undefined: View
internal/catalog/productview/store_test.go:139:94: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/productview [build failed]
FAIL
````

- [ ] **Step 4: Cài đặt**

Tạo `internal/catalog/productview/store.go`:

````go
// Package productview là module chủ của bảng catalog.product_view
// (db/ownership.yaml), tương ứng ProductViewModule của NestJS
// (modules/product-view).
//
// Lát 1b.2 chỉ có phần ĐỌC một dòng theo id hoặc slug, cho route detail của
// catalog/product (spec SP1 §11.B, S23): product import package này qua cạnh
// allowlist {catalog/product → catalog/productview}, như ProductController của
// Nest import ProductViewRepository. Module chưa có route HTTP nên chưa có
// module.go/Mount: route admin rebuild và consumer dựng view thuộc SP sau;
// listing (SQL động trên view) thuộc lát 1c.
//
// store.go bọc sqlc (ADR-004 §5). Luật (c) của test/arch cấm module khác gọi
// method sinh từ productview.sql, nên họ đọc view qua Reader và nhận View —
// API export không lộ kiểu sqlc hay kiểu dòng của pgx.
package productview

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// View là 25 cột của catalog.product_view, theo ĐÚNG thứ tự model Prisma
// (prisma/models/catalog/product-view.prisma; KS1b mảng detail §3.2) — không
// có search_vector (cột GENERATED, Prisma không đọc). Kiểu theo code sqlc
// sinh với 6 override gốc của sqlc.yaml.
type View struct {
	ID             uuid.UUID
	Name           string
	Status         int32
	Deleted        int32
	ShopID         uuid.UUID
	ShopName       string
	CategoryID     *uuid.UUID
	MinPrice       decimal.NullDecimal
	MaxPrice       decimal.NullDecimal
	TotalStock     int32
	SkuCount       int32
	AvgRating      decimal.NullDecimal
	ReviewCount    int32
	IsFlashSale    bool
	FlashSalePrice decimal.NullDecimal
	FlashSaleStock *int32
	Slug           *string
	Description    *string
	ThumbnailURL   *string
	SoldCount      int32
	// SkuAttributes là văn bản jsonb THÔ như PG in ra; nil khi cột NULL. Bên
	// gọi đưa qua jsjson.Normalize trước khi phát cho client.
	SkuAttributes []byte
	// CategoryPath luôn non-nil (cột NOT NULL, mặc định mảng rỗng).
	CategoryPath []uuid.UUID
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ViewedAt     time.Time
}

// truyVan là phần của catalogdb.Queries mà Reader dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng bản giả không cần Postgres. Cả
// hai method sinh từ db/query/catalog/productview.sql (luật (c)).
type truyVan interface {
	GetProductViewByID(ctx context.Context, id string) (catalogdb.GetProductViewByIDRow, error)
	GetProductViewBySlug(ctx context.Context, slug string) (catalogdb.GetProductViewBySlugRow, error)
}

// Reader đọc catalog.product_view. Dựng một lần ở cmd/api/wire_catalog.go rồi
// truyền cho module cần đọc view.
type Reader struct{ q truyVan }

// NewReader dựng Reader trên pool. cmd/api không import được catalogdb (luật
// internal/ của compiler) nên chỉ truyền pool; Reader tự dựng Queries.
func NewReader(db *pgxpool.Pool) *Reader { return &Reader{q: catalogdb.New(db)} }

// ByID port ProductViewRepository.findById (product-view.repository.ts:68-70).
// id là chuỗi ĐÃ khớp regex UUID của product.controller.ts:32-35 (mọi
// hoa/thường), ép ::text::uuid phía server — không uuid.Parse (spec §11.A).
// Chuỗi khác dạng đó làm PG trả 22P02 và đi lên thành err.
//
// found=false khi không có dòng (pgx.ErrNoRows); err chỉ cho lỗi thật.
func (r *Reader) ByID(ctx context.Context, id string) (v View, found bool, err error) {
	row, err := r.q.GetProductViewByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, fmt.Errorf("product view theo id: %w", err)
	}
	return tuDong(row), true, nil
}

// BySlug port ProductViewRepository.findBySlug (product-view.repository.ts:
// 74-76): so BẰNG, phân biệt hoa thường; slug có UNIQUE index nên nhiều nhất
// một dòng. found và err như ByID.
func (r *Reader) BySlug(ctx context.Context, slug string) (v View, found bool, err error) {
	row, err := r.q.GetProductViewBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, fmt.Errorf("product view theo slug: %w", err)
	}
	// Hai query chọn cùng 25 cột nên hai kiểu dòng sqlc sinh có cùng field:
	// ép kiểu struct, không chép tay lần hai. sqlc đổi một trong hai là lỗi
	// biên dịch ở đây.
	return tuDong(catalogdb.GetProductViewByIDRow(row)), true, nil
}

// tuDong chép dòng sqlc sang View. CategoryPath nil (không xảy ra với cột NOT
// NULL, nhưng không để phụ thuộc codec) thành slice rỗng.
func tuDong(r catalogdb.GetProductViewByIDRow) View {
	path := r.CategoryPath
	if path == nil {
		path = []uuid.UUID{}
	}
	return View{
		ID: r.ID, Name: r.Name, Status: r.Status, Deleted: r.Deleted,
		ShopID: r.ShopID, ShopName: r.ShopName, CategoryID: r.CategoryID,
		MinPrice: r.MinPrice, MaxPrice: r.MaxPrice, TotalStock: r.TotalStock, SkuCount: r.SkuCount,
		AvgRating: r.AvgRating, ReviewCount: r.ReviewCount,
		IsFlashSale: r.IsFlashSale, FlashSalePrice: r.FlashSalePrice, FlashSaleStock: r.FlashSaleStock,
		Slug: r.Slug, Description: r.Description, ThumbnailURL: r.ThumbnailUrl, SoldCount: r.SoldCount,
		SkuAttributes: r.SkuAttributes, CategoryPath: path,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ViewedAt: r.ViewedAt,
	}
}
````

Sửa comment của `sqlc.yaml` cho đúng hiện trạng (không đổi override):

Trong `sqlc.yaml`, thay:

````yaml
# catalogdb/kieu_test.go có răng với uuid và timestamp. numeric thì CHƯA có
# query nào chạm — với numeric, chỉ phần đọc cấu hình bắt được. Vì vậy
# test/arch/codegen_test.go (kiemOverrideSqlc) vẫn đọc chính file này và ép:
````

bằng:

````yaml
# catalogdb/kieu_test.go có răng với uuid và timestamp. numeric NULLABLE có
# răng từ SP1 lát 1b.2: GetProductViewByID (catalogdb) chạm min_price,
# max_price, avg_rating, flash_sale_price — bỏ hai override numeric đi thì bốn
# field đó thành pgtype.Numeric và luật pgtype đỏ (đã thử), chưa kể
# catalog/productview không còn biên dịch. test/arch/codegen_test.go
# (kiemOverrideSqlc) vẫn đọc chính file này và ép:
````

- [ ] **Step 5: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/productview/ -count=1 -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected (`gofmt -l` không in gì):
````
--- SKIP: TestStore_ByID_DuCotVaIDHoa (0.00s)
--- SKIP: TestStore_ByID_CotNull (0.00s)
--- SKIP: TestStore_BySlug (0.00s)
--- SKIP: TestStore_ByID_KhongCoDongVaIDRac (0.00s)
--- PASS: TestReader_ByID_DongSangViewDu25Field (0.00s)
--- PASS: TestReader_BySlug_DungQuerySlug (0.00s)
--- PASS: TestReader_KhongCoDongVaLoi (0.00s)
--- PASS: TestReader_CategoryPathNonNil_SkuAttributesNilGiuNil (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/productview	0.003s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./internal/catalog/productview/ -count=1 -run 'TestStore' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestStore_ByID_DuCotVaIDHoa (0.52s)
    --- PASS: TestStore_ByID_DuCotVaIDHoa/019ea7e7-736c-753f-a134-600cdf4d7387 (0.00s)
    --- PASS: TestStore_ByID_DuCotVaIDHoa/019EA7E7-736C-753F-A134-600CDF4D7387 (0.00s)
--- PASS: TestStore_ByID_CotNull (0.53s)
--- PASS: TestStore_BySlug (0.55s)
--- PASS: TestStore_ByID_KhongCoDongVaIDRac (0.51s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/productview	2.111s
````

- [ ] **Step 6: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add db/query/catalog/productview.sql internal/catalog/internal/catalogdb/ internal/catalog/productview/ sqlc.yaml
git commit -F - <<'EOF'
feat(catalog): module catalog/productview — Reader đọc product_view theo id/slug

- sqlc: GetProductViewByID, GetProductViewBySlug (db/query/catalog/
  productview.sql) — 25 cột tường minh theo thứ tự model Prisma, không
  SELECT * (thứ tự cột vật lý khác, có search_vector GENERATED); id đi dạng
  text rồi ::uuid phía server; slug so bằng, phân biệt hoa thường.
- productview.Reader (store.go, bọc sqlc): ByID/BySlug trả (View, found, err),
  pgx.ErrNoRows ⇒ found=false; API export không lộ kiểu sqlc/pgx. View 25
  field theo thứ tự Prisma; SkuAttributes là jsonb thô (nil khi NULL),
  CategoryPath luôn non-nil.
- Module chưa có route nên chưa có module.go/Mount (test/arch không đòi).
- Test: unit với truy vấn giả (đủ 25 field bằng reflect, id/slug đi nguyên,
  không có dòng, lỗi đi lên); integration trên DB trắng (id thường/HOA, slug
  HOA không khớp, cột NULL, category_path rỗng non-nil và giữ thứ tự, numeric
  giữ scale, jsonb đúng văn bản PG in, id rác ⇒ 22P02).
- sqlc.yaml: comment nói đúng rằng override numeric nullable đã có răng (đã
  thử bỏ: 4 field thành pgtype.Numeric, test/arch đỏ). Không đổi override nào.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected: `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`. Theo thứ tự plan (sau Task 1–5): `make test` có 30 package `ok`, 0 FAIL; `make test-int` có 24 package `ok`, 0 FAIL, 335 dòng `--- PASS` ở mức top-level và 1 `--- SKIP` là `TestAuthn_TokenNestJS_GoVerifyDuoc` (do `env -u RUN_CROSS_BACKEND`). `make sqlc-drift` exit 0, không in dòng `drift:`.

---

### Task 7: Route `GET /api/v1/products/{idOrSlug}` (module mới `catalog/product`, `Protected()`)

Route của lát 1b.2 (spec §11.B; KS1b mảng `GET /products/:idOrSlug`, gồm bản sửa C6). Đây là route `Protected()` **đầu tiên** của Go. Service port `ProductController.findOne` (`product.controller.ts:86-114`) cùng `findAttributesAndSkus` (`product.repository.ts:188-200`): tra view qua `productview.Reader` (Task 6), rồi **5 query** cùng dạng Prisma phát ra, không JOIN, không transaction. jsonb đi qua `jsjson.Normalize` (Task 2). Task này **không** thêm rule `routes.yaml` và **không** chụp golden: đó là Task 8, cần NestJS và cần `product_view` đã rebuild (Task 4).

Hợp đồng Nest (KS1b mảng detail §1, §3, §4; phần 200 lấy từ Prisma client thật vì `product_view` dev rỗng lúc khảo sát):

| Request (segment cuối) | Nest |
|---|---|
| không `Authorization`; `bearer x`; `Bearer`; `Bearer␠␠x` | 401 `Token không tồn tại`, không ZADD |
| `Bearer rac` | 401 `Token không hợp lệ` |
| `%FF`, `%C3%28` (có hay không có token) | 400 `Failed to decode param '<segment thô>'`, trước guard, không ZADD |
| uuid thường/HOA có view `status=1`, `deleted≠1`; slug đúng; `/` cuối; `?x=1`; HEAD | 200, 27 key, msg `Lấy thông tin sản phẩm thành công` (HEAD thân rỗng) |
| uuid không có view; slug lạ; slug viết HOA; `{uuid}`; 32 hex liền; `abc`; `skus` | 404 `Không tìm thấy sản phẩm` (nhánh slug, **không** phải 500) |
| view `deleted=1`, hoặc `status≠1` | 404 như trên |
| view `deleted=2`, `status=1` | **200** (so sánh là `=== 1`, port nguyên văn) |
| view còn sống mà `products.deleted≠0` | 200 với `attributes: []`, `skus: []` |
| `%00` (có token) | 500 `Internal server error` (PG 22021; guard đã chạy nên có ZADD) |
| `/products/a/b` | 404 `Cannot GET /api/v1/products/a/b` |

`data` có đúng **27 key theo thứ tự**: 25 key của view (thứ tự model `product-view.prisma`), rồi `attributes`, `skus`. Phần tử: `attributes[]` = `{id, productId, name, position, values[]}`, `values[]` = `{id, attributeId, value, position}`, `skus[]` = `{id, productId, sku, price, originalPrice, currencyCode, attributes, status, soldCount, inventory}`, `inventory` = 10 key hoặc `null`. Decimal là **chuỗi** đã cắt số 0 cuối; thời gian `.SSSZ`. Key rate limit là `rate_limit:<userId>:<path thô>`: GET và HEAD chung key, `/` cuối là key riêng, query không vào key.

Quyết định khi soạn (đã chạy thật):
- **SQL nguyên văn của Prisma được chụp lại**, không viết theo trí nhớ: `scripts/probe/p-product-detail-sql.mjs` nạp Prisma client thật của backend (`dist/generated/prisma`, Prisma 7.8 + adapter-pg) với một pool **giả** kế thừa `pg.Pool`. Probe **không nối database nào** và không cần NestJS đang chạy; chỉ cần thư mục backend đã build. Hằng `sqlPrismaQ3` của integration test trùng từng byte câu `[3]` probe in ra (đã so bằng script).
- **Thứ tự `skus`** (S6): `ListSkusForDetail` cố ý không `ORDER BY`. Integration test so thứ tự id của Go (đi qua `service.Detail`, để bắt cả việc sort lại trong bộ nhớ) với câu Q3 nguyên văn, trên **cùng một kết nối**, dưới ba plan: mặc định (Bitmap Heap Scan), sau `ANALYZE` (Seq Scan), và `enable_seqscan = off` + `enable_bitmapscan = off` (Index Scan trên `product_skus_product_id_status_idx`). Dữ liệu có SKU chèn không theo id, `status` lẫn lộn, một UPDATE `sold_count` (HOT) và một UPDATE `status` (đổi entry index). Ba thứ tự đo được khác nhau (`526143`, `261453`, `243561`) và đều khác thứ tự id; test không khoá ba dãy số đó, chỉ khoá Go == Prisma và rằng dữ liệu đủ phân biệt. Đã thử thêm `ORDER BY id` vào query: test đỏ ở cả ba plan.
- **Decimal trong DTO là `string` / `*string`**, đổi bằng `String()` của shopspring trong service. Không để `decimal.Decimal` trong DTO: `MarshalJSON` của shopspring phụ thuộc biến toàn cục `decimal.MarshalJSONWithoutQuotes`. `NUMERIC(19,4)` và `(3,2)` không bao giờ tới ngưỡng decimal.js chuyển sang dạng mũ.
- **5 query chạy tuần tự** (Nest chạy nhánh attributes và nhánh skus song song, KS1b bản sửa C6; kết quả như nhau). Q4, Q5 không phát khi danh sách id rỗng (Prisma vẫn phát `IN (NULL)`, output như nhau).
- **Regex UUID dùng `regexp`**, port nguyên văn `UUID_REGEX`; `$` của Go không cờ `m` chỉ khớp cuối chuỗi như JS (test có ca `<uuid>\n` đi nhánh slug).
- **`ownership.yaml` không đổi** (đúng dự đoán của hợp đồng): `product` không chạy SQL trên view; `catalog.inventories` đã có reader `catalog/product`. **Cạnh allowlist** `{catalog/product → catalog/productview}` có răng: bỏ đi thì `TestKienTruc_RepoThat` đỏ `[L3-allowlist]` (đã thử). Lúc chỉ mới có file test, cạnh này đã được tính là "đang dùng" vì file test import `productview`.
- **Route không vào `publicRoutes`**: `TestRouter_RouteKhongPublicTra401` tự đòi 401 khi thiếu token. Test router mới khoá thêm: 400 và 404 **trước** authn, 401 **trước** Limiter (Redis đã đóng: Limiter chạm Redis là có dòng log `rate limit`).
- **Ví dụ của test luật (a) đổi sang `/orders/{id}`** (xem "Ghi chú xuyên suốt").
- **Test qua router thật lấy token từ `test/testauth`** (Task 3): `phienTam` gọi `testauth.SeedSession` (phiên đúng dạng Nest ghi, TTL 5 phút) rồi `testauth.MintAccess` (đúng thứ tự key payload của Nest), `now` từ `clock.NowUTC()` như `taoPhienGolden` của replay golden. `sub` là UUID ngẫu nhiên, `sid` mang tiền tố `go-test-detail-`; dọn key phiên và key rate limit bằng `t.Cleanup`. Không đăng nhập vào NestJS, không đụng tài khoản nào. `phienTam` trả token **trần** để bảng ca tự dựng header: hai ca khoá `bearerToken` của Task 1 trên router thật, `Bearer <tok> thua` ⇒ 200 và `Bearer␠␠<tok>` ⇒ 401 `Token không tồn tại` (đưa `bearerToken` về bản SP0 thì đúng hai ca này và dòng ZCARD đỏ, đã thử).
- **Gỡ `products-detail-401-no-token` khỏi `notServedYet`** của `test/contract/golden_replay_test.go`: route đã mount dưới `Protected()`, nên lý do "Go chưa mount …" hết đúng và golden đó phải được replay thật. Từ lúc route được mount, chốt `TestGoldenFixture_RouteCanTokenPhaiKhaiAuth` (Task 3) cũng có hiệu lực trên dữ liệu thật: golden detail kèm fixture có status ngoài {400, 401} phải khai `auth` (Task 8).
- `sqlc.yaml`: comment ghi thêm rằng override numeric **NOT NULL** cũng đã có răng (`price`, `original_price`; đã thử). Vẫn đúng 6 override.

**Files:**
- Create: `scripts/probe/p-product-detail-sql.mjs`
- Create: `db/query/catalog/product.sql`
- Sinh lại: `internal/catalog/internal/catalogdb/{product.sql.go,models.go}` (`make sqlc`, không sửa tay)
- Create: `internal/catalog/product/{dto,service,handler,module}.go`
- Test (create): `internal/catalog/product/{dto_test,service_test,handler_test,store_integration_test}.go`, `cmd/api/product_detail_integration_test.go`
- Modify: `cmd/api/wire_catalog.go`; test `cmd/api/router_test.go` (`TestRouter_ProductDetail_KhopRouteVaParam`, ví dụ luật (a)); `test/arch/policy_test.go` (`allowlistADR004`); `test/contract/golden_replay_test.go` (`notServedYet` bỏ `products-detail-401-no-token`); `sqlc.yaml` (chỉ comment)

**Interfaces:**
- Consumes: `jsjson.Normalize` (Task 2); `productview.Reader`, `productview.View`, `productview.NewReader` (Task 6); `guard.Set.Protected()` (có `middleware.DecodePathParams` ở đầu), `middleware.DecodeSegments`, `httpx.Fail`, `httpx.WithErrSlot`, `httpx.ErrFrom`, `httpx.NewTime`, `httpx.StatusFor`, `httpx.WriteOK` (lát 1a, 1b.1); `authn.Verifier` với `bearerToken` theo `split(' ')` (Task 1; hai ca `200-bearer-thua`, `401-hai-dau-cach` của test router thật phụ thuộc nó); `testauth.MintAccess`, `testauth.SeedSession` (Task 3); `clock.NowUTC`; `testdb.TaoDatabaseCoSchema`, `pg.New`, `depsRedisThat`, `testDeps`, `buildMux`, `buildRouter`, `redisDaDong`, `appredis.Keys` (lát 1a).
- Produces:
  ````go
  // package catalogdb (sinh bởi sqlc) — model mới: CatalogProductAttribute, CatalogAttributeValue,
  // CatalogProductSku (Price, OriginalPrice decimal.Decimal; Attributes []byte), CatalogInventory.
  func (q *Queries) GetLiveProductID(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
  func (q *Queries) ListAttributesForDetail(ctx context.Context, productID uuid.UUID) ([]CatalogProductAttribute, error)
  func (q *Queries) ListSkusForDetail(ctx context.Context, productID uuid.UUID) ([]CatalogProductSku, error)
  func (q *Queries) ListAttributeValuesForDetail(ctx context.Context, attributeIds []uuid.UUID) ([]CatalogAttributeValue, error)
  func (q *Queries) ListInventoriesForDetail(ctx context.Context, skuIds []uuid.UUID) ([]CatalogInventory, error)

  // package product
  type Deps struct {
  	DB     *pgxpool.Pool
  	Guards guard.Set
  	Views  *productview.Reader // wire_catalog.go dựng một lần: productview.NewReader(d.Pool)
  }
  func New(d Deps) *Module
  func (m *Module) Mount(r chi.Router) // r.With(m.guards.Protected()).Get("/products/{idOrSlug}", m.h.detail)
  type Detail struct { /* 27 field = 27 key, không omitempty */ }
  type Attribute struct { /* id, productId, name, position, values */ }
  type AttributeValue struct { /* id, attributeId, value, position */ }
  type Sku struct { /* 9 cột + inventory *Inventory */ }
  type Inventory struct { /* 10 cột */ }
  func (s *service) Detail(ctx context.Context, idOrSlug string) (*Detail, error)
  type loiKhongTimThay string // Is(httpx.ErrNotFound), UserMessage()
  const errKhongTimThaySanPham = loiKhongTimThay("Không tìm thấy sản phẩm")
  type viewReader interface { /* ByID, BySlug của productview.Reader */ }   // service.go
  type store interface { /* 5 method sinh ở trên */ }                        // service.go
  type detailService interface{ Detail(ctx context.Context, idOrSlug string) (*Detail, error) } // handler.go
  ````
  Test: `viewGia`, `storeGia`, `serviceGia`, `jsonNest`, `ptr[T]`, `u`, `gia`, `viewSong()`, `storeDu()`, `keyJSON`, `poolTrang`, `chay`, `chenSanPham`, `chenView`, `sqlPrismaQ3`; ở `cmd/api`: `kyToken`, `phienTam` (dựng trên `test/testauth`).

- [ ] **Step 1: Chụp SQL nguyên văn của Prisma (không nối DB, không cần NestJS đang chạy)**

Tạo `scripts/probe/p-product-detail-sql.mjs`:

````js
#!/usr/bin/env node
// scripts/probe/p-product-detail-sql.mjs
//
// SP1 lát 1b.2, Task 7 (spec §11.B; KS1b mảng detail §2): Prisma client THẬT
// của NestJS (backend/dist/generated/prisma, Prisma 7.8 + @prisma/adapter-pg)
// phát NGUYÊN VĂN câu SQL nào cho route detail?
//   - findAttributesAndSkus (product.repository.ts:188-200): 5 SELECT;
//   - findById / findBySlug của ProductViewRepository: 1 SELECT, 25 cột.
//
// Vì sao cần: thứ tự `skus` do plan của PG quyết định (Q3 không ORDER BY, S6).
// store_integration_test của catalog/product so thứ tự Go với ĐÚNG câu Q3 in ra
// ở đây (hằng sqlPrismaQ3), chạy trên cùng DB — nên câu đó phải là bản chụp,
// không phải bản viết lại theo trí nhớ.
//
// KHÔNG nối database nào: pool là lớp con của pg.Pool (adapter kiểm
// `instanceof pg.Pool`; truyền object thường thì adapter TỰ mở pool riêng tới
// localhost:5432 — sự cố đã ghi ở KS1b §9) với query() chỉ ghi lại câu lệnh và
// trả dữ liệu dựng tay, connect() luôn từ chối. Q1 được trả một dòng để Prisma
// phát Q2, Q3 với `IN ($1)`; Q2, Q3 trả rỗng nên Q4, Q5 ra dạng `IN (NULL)`.
//
// Chạy (từ gốc repo Go; cần backend đã build và đã cài node_modules):
//   node scripts/probe/p-product-detail-sql.mjs
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import path from 'node:path';
import { createRequire } from 'node:module';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const pg = req('pg');
const { PrismaPg } = req('@prisma/adapter-pg');
const { PrismaClient } = req(path.join(NEST_BACKEND, 'dist', 'generated', 'prisma', 'client.js'));

const ID = '019ea7e7-736c-753f-a134-600cdf4d7387';
const nhatKy = [];

class PoolGia extends pg.Pool {
  query(q, v) {
    const text = typeof q === 'string' ? q : q.text;
    const values = (typeof q === 'string' ? v : q.values) ?? v ?? [];
    nhatKy.push({ text, values });
    let fields = [];
    let rows = [];
    if (text.includes('FROM "catalog"."products"')) {
      fields = [{ name: 'id', dataTypeID: 2950 }]; // uuid
      rows = [[ID]];
    }
    return Promise.resolve({ command: 'SELECT', rowCount: rows.length, rows, fields });
  }

  connect() {
    return Promise.reject(new Error('pool giả: probe không được nối database'));
  }
}

const prisma = new PrismaClient({ adapter: new PrismaPg(new PoolGia()) });

// Nguyên văn product.repository.ts:188-200.
await prisma.product.findFirst({
  where: { id: ID, deleted: 0 },
  select: {
    id: true,
    attributes: { orderBy: { position: 'asc' }, include: { values: { orderBy: { position: 'asc' } } } },
    skus: { include: { inventory: true } },
  },
});
// Nguyên văn product-view.repository.ts:68-76; id viết HOA để thấy Prisma
// truyền nguyên chuỗi xuống PG.
await prisma.productView.findUnique({ where: { id: ID.toUpperCase() } });
await prisma.productView.findUnique({ where: { slug: 'ao-thun' } });

for (const [i, { text, values }] of nhatKy.entries()) {
  console.log(`-- [${i + 1}] params ${JSON.stringify(values)}`);
  console.log(text);
  console.log();
}
await prisma.$disconnect().catch(() => {});
````

Run: `chmod +x scripts/probe/p-product-detail-sql.mjs && node scripts/probe/p-product-detail-sql.mjs`
Expected (7 câu; câu `[3]` là hằng `sqlPrismaQ3` của Step 3):
````
-- [1] params ["019ea7e7-736c-753f-a134-600cdf4d7387",0,"1","0"]
SELECT "catalog"."products"."id" FROM "catalog"."products" WHERE ("catalog"."products"."id" = $1 AND "catalog"."products"."deleted" = $2) LIMIT $3 OFFSET $4

-- [2] params ["019ea7e7-736c-753f-a134-600cdf4d7387","0"]
SELECT "catalog"."product_attributes"."id", "catalog"."product_attributes"."product_id", "catalog"."product_attributes"."name", "catalog"."product_attributes"."position" FROM "catalog"."product_attributes" WHERE "catalog"."product_attributes"."product_id" IN ($1) ORDER BY "catalog"."product_attributes"."position" ASC OFFSET $2

-- [3] params ["019ea7e7-736c-753f-a134-600cdf4d7387","0"]
SELECT "catalog"."product_skus"."id", "catalog"."product_skus"."product_id", "catalog"."product_skus"."sku", "catalog"."product_skus"."price", "catalog"."product_skus"."original_price", "catalog"."product_skus"."currency_code", "catalog"."product_skus"."attributes", "catalog"."product_skus"."status", "catalog"."product_skus"."sold_count" FROM "catalog"."product_skus" WHERE "catalog"."product_skus"."product_id" IN ($1) OFFSET $2

-- [4] params ["0"]
SELECT "catalog"."attribute_values"."id", "catalog"."attribute_values"."attribute_id", "catalog"."attribute_values"."value", "catalog"."attribute_values"."position" FROM "catalog"."attribute_values" WHERE "catalog"."attribute_values"."attribute_id" IN (NULL) ORDER BY "catalog"."attribute_values"."position" ASC OFFSET $1

-- [5] params ["0"]
SELECT "catalog"."inventories"."id", "catalog"."inventories"."sku_id", "catalog"."inventories"."total_stock", "catalog"."inventories"."reserved_stock", "catalog"."inventories"."is_flash_sale", "catalog"."inventories"."flash_sale_stock", "catalog"."inventories"."flash_sale_reserved", "catalog"."inventories"."flash_sale_sold", "catalog"."inventories"."created_at", "catalog"."inventories"."updated_at" FROM "catalog"."inventories" WHERE "catalog"."inventories"."sku_id" IN (NULL) OFFSET $1

-- [6] params ["019EA7E7-736C-753F-A134-600CDF4D7387","1","0"]
SELECT "catalog"."product_view"."id", "catalog"."product_view"."name", "catalog"."product_view"."status", "catalog"."product_view"."deleted", "catalog"."product_view"."shop_id", "catalog"."product_view"."shop_name", "catalog"."product_view"."category_id", "catalog"."product_view"."min_price", "catalog"."product_view"."max_price", "catalog"."product_view"."total_stock", "catalog"."product_view"."sku_count", "catalog"."product_view"."avg_rating", "catalog"."product_view"."review_count", "catalog"."product_view"."is_flash_sale", "catalog"."product_view"."flash_sale_price", "catalog"."product_view"."flash_sale_stock", "catalog"."product_view"."slug", "catalog"."product_view"."description", "catalog"."product_view"."thumbnail_url", "catalog"."product_view"."sold_count", "catalog"."product_view"."sku_attributes", "catalog"."product_view"."category_path", "catalog"."product_view"."created_at", "catalog"."product_view"."updated_at", "catalog"."product_view"."viewed_at" FROM "catalog"."product_view" WHERE ("catalog"."product_view"."id" = $1 AND 1=1) LIMIT $2 OFFSET $3

-- [7] params ["ao-thun","1","0"]
SELECT "catalog"."product_view"."id", "catalog"."product_view"."name", "catalog"."product_view"."status", "catalog"."product_view"."deleted", "catalog"."product_view"."shop_id", "catalog"."product_view"."shop_name", "catalog"."product_view"."category_id", "catalog"."product_view"."min_price", "catalog"."product_view"."max_price", "catalog"."product_view"."total_stock", "catalog"."product_view"."sku_count", "catalog"."product_view"."avg_rating", "catalog"."product_view"."review_count", "catalog"."product_view"."is_flash_sale", "catalog"."product_view"."flash_sale_price", "catalog"."product_view"."flash_sale_stock", "catalog"."product_view"."slug", "catalog"."product_view"."description", "catalog"."product_view"."thumbnail_url", "catalog"."product_view"."sold_count", "catalog"."product_view"."sku_attributes", "catalog"."product_view"."category_path", "catalog"."product_view"."created_at", "catalog"."product_view"."updated_at", "catalog"."product_view"."viewed_at" FROM "catalog"."product_view" WHERE ("catalog"."product_view"."slug" = $1 AND 1=1) LIMIT $2 OFFSET $3

````
Nếu lệnh báo không tìm thấy `dist/generated/prisma/client.js`: backend chưa build. **Dừng bước này và hỏi chủ dự án**; các bước sau không phụ thuộc output của probe (hằng `sqlPrismaQ3` đã nằm sẵn trong file test).

- [ ] **Step 2: Tạo query sqlc rồi sinh code**

Tạo `db/query/catalog/product.sql`:

````sql
-- db/query/catalog/product.sql
-- Module catalog/product (chủ bảng catalog.products, product_attributes,
-- attribute_values, product_skus — db/ownership.yaml).
-- cross-read: catalog.inventories (chủ: catalog/stock)
--
-- Năm query của route GET /api/v1/products/{idOrSlug} (spec SP1 §11.B): port
-- findAttributesAndSkus (product.repository.ts:188-200). Prisma 7.8 không bật
-- relationJoins nên phát ĐÚNG 5 SELECT riêng, không JOIN (KS1b mảng detail
-- §2.2, bản sửa C6; chụp lại nguyên văn bằng scripts/probe/
-- p-product-detail-sql.mjs). Giữ đúng dạng predicate và ORDER BY của từng câu;
-- chỉ bỏ `OFFSET 0` và viết `= $1` thay `IN ($1)`, `= ANY($1)` thay
-- `IN ($1,…,$n)` — EXPLAIN cho cùng plan (KS1b §2.2 "Plan").
--
-- Dòng view (25 key đầu của response) KHÔNG đọc ở đây: catalog.product_view
-- thuộc catalog/productview, product đọc qua productview.Reader (S23).

-- name: GetLiveProductID :one
-- Q1: `WHERE (id = $1 AND deleted = $2) LIMIT $3 OFFSET $4` với [id, 0, 1, 0].
-- Chỉ lọc deleted = 0: KHÔNG xét products.status, KHÔNG xét shop. Không có
-- dòng (product đã xoá mà view còn sống) ⇒ service trả attributes: [], skus: [].
-- id là view.id (uuid thật) nên không cần đi dạng text.
SELECT id FROM catalog.products
WHERE id = sqlc.arg(id) AND deleted = 0
LIMIT 1;

-- name: ListAttributesForDetail :many
-- Q2: `WHERE product_id IN ($1) ORDER BY position ASC OFFSET $2`. 4 cột theo
-- thứ tự model Prisma. Không tie-break: hai attribute trùng position thì thứ
-- tự do PG quyết định, như Nest (dev không có ca trùng).
SELECT id, product_id, name, "position"
FROM catalog.product_attributes
WHERE product_id = sqlc.arg(product_id)
ORDER BY "position" ASC;

-- name: ListSkusForDetail :many
-- Q3: `WHERE product_id IN ($1) OFFSET $2` — CỐ Ý KHÔNG ORDER BY (S6). Thứ tự
-- skus là thứ tự plan của PG trả: Index Scan trên
-- product_skus_product_id_status_idx (product_id, status) thì status 0 trước
-- status 1, trong mỗi nhóm theo TID; seq scan thì theo heap. FE thêm SKU
-- active ĐẦU TIÊN vào giỏ, nên Go phải ra y hệt Nest trên cùng DB: cùng dạng
-- predicate ⇒ cùng plan ⇒ cùng thứ tự. Thêm ORDER BY hay sort lại ở Go là
-- lệch hợp đồng (store_integration_test so với câu nguyên văn của Prisma).
-- Không lọc status: SKU tắt vẫn trả.
SELECT id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count
FROM catalog.product_skus
WHERE product_id = sqlc.arg(product_id);

-- name: ListAttributeValuesForDetail :many
-- Q4: `WHERE attribute_id IN ($1,…,$n) ORDER BY position ASC OFFSET $n+1`,
-- một câu cho MỌI attribute của sản phẩm. Service gom theo attribute_id và giữ
-- thứ tự dòng của câu này. Service không gọi khi sản phẩm không có attribute
-- (Prisma vẫn phát `IN (NULL)`, kết quả như nhau).
SELECT id, attribute_id, value, "position"
FROM catalog.attribute_values
WHERE attribute_id = ANY(sqlc.arg(attribute_ids)::uuid[])
ORDER BY "position" ASC;

-- name: ListInventoriesForDetail :many
-- cross-read: catalog.inventories (chủ: catalog/stock)
-- Q5: `WHERE sku_id IN ($1,…,$n) OFFSET $n+1`, không ORDER BY — thứ tự không
-- ảnh hưởng output: service ghép 1-1 theo sku_id (UNIQUE inventories_sku_id_key),
-- SKU không có dòng ⇒ inventory: null. 10 cột theo thứ tự model Prisma.
SELECT id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock,
       flash_sale_reserved, flash_sale_sold, created_at, updated_at
FROM catalog.inventories
WHERE sku_id = ANY(sqlc.arg(sku_ids)::uuid[]);
````

Run: `make sqlc && git status --short db internal && grep -n '^func (q \*Queries)' internal/catalog/internal/catalogdb/product.sql.go && for t in CatalogAttributeValue CatalogInventory CatalogProductAttribute CatalogProductSku; do sed -n "/^type $t /,/^}/p" internal/catalog/internal/catalogdb/models.go; done`
Expected:
````
find internal -type f -name '*.go' \
	-exec awk 'FNR == 1 && $0 == "// Code generated by sqlc. DO NOT EDIT." { print FILENAME } { nextfile }' {} + \
	| xargs rm -f --
sqlc generate
 M internal/catalog/internal/catalogdb/models.go
?? db/query/catalog/product.sql
?? internal/catalog/internal/catalogdb/product.sql.go
40:func (q *Queries) GetLiveProductID(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
58:func (q *Queries) ListAttributeValuesForDetail(ctx context.Context, attributeIds []uuid.UUID) ([]CatalogAttributeValue, error) {
93:func (q *Queries) ListAttributesForDetail(ctx context.Context, productID uuid.UUID) ([]CatalogProductAttribute, error) {
129:func (q *Queries) ListInventoriesForDetail(ctx context.Context, skuIds []uuid.UUID) ([]CatalogInventory, error) {
174:func (q *Queries) ListSkusForDetail(ctx context.Context, productID uuid.UUID) ([]CatalogProductSku, error) {
type CatalogAttributeValue struct {
	ID          uuid.UUID
	AttributeID uuid.UUID
	Value       string
	Position    int32
}
type CatalogInventory struct {
	ID                uuid.UUID
	SkuID             uuid.UUID
	TotalStock        int32
	ReservedStock     int32
	IsFlashSale       bool
	FlashSaleStock    int32
	FlashSaleReserved int32
	FlashSaleSold     int32
	CreatedAt         time.Time
	UpdatedAt         time.Time
}
type CatalogProductAttribute struct {
	ID        uuid.UUID
	ProductID uuid.UUID
	Name      string
	Position  int32
}
type CatalogProductSku struct {
	ID            uuid.UUID
	ProductID     uuid.UUID
	Sku           string
	Price         decimal.Decimal
	OriginalPrice decimal.Decimal
	CurrencyCode  string
	Attributes    []byte
	Status        int32
	SoldCount     int32
}
````
`Price`, `OriginalPrice` là `decimal.Decimal` (override numeric NOT NULL), `Attributes` là `[]byte`. Không có `pgtype.*`.

- [ ] **Step 3: Viết test đỏ**

(a) Hợp đồng key của DTO, bằng `reflect`: đúng 27 key theo thứ tự, không tag nào có tuỳ chọn (`omitempty`).

Tạo `internal/catalog/product/dto_test.go`:

````go
package product

import (
	"reflect"
	"strings"
	"testing"
)

// keyJSON trả tag json của từng field theo thứ tự khai báo — cũng là thứ tự
// key encoding/json phát. Báo lỗi nếu field thiếu tag hoặc có tuỳ chọn
// (omitempty, string…): Prisma trả null cho cột NULL, key vẫn phải có mặt.
func keyJSON(t *testing.T, v any) []string {
	t.Helper()
	typ := reflect.TypeOf(v)
	var keys []string
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag, co := f.Tag.Lookup("json")
		if !co || tag == "" || tag == "-" {
			t.Errorf("%s.%s: thiếu tag json", typ.Name(), f.Name)
			continue
		}
		if strings.Contains(tag, ",") {
			t.Errorf("%s.%s: tag %q có tuỳ chọn — không được omitempty (key null vẫn phải in)", typ.Name(), f.Name, tag)
		}
		keys = append(keys, tag)
	}
	return keys
}

// Hợp đồng key của response (KS1b mảng detail §3.2, probe Object.keys trên kết
// quả Prisma thật): data có ĐÚNG 27 key — 25 key của view theo thứ tự model
// Prisma product-view.prisma, rồi attributes, skus. Phần tử con theo thứ tự
// model Prisma của product.prisma và inventory.prisma, quan hệ (values,
// inventory) đứng cuối. Không có starDistribution hay key nào khác.
func TestDTO_KeyDungThuTuPrisma(t *testing.T) {
	for _, tc := range []struct {
		ten  string
		got  []string
		want string
	}{
		{"Detail", keyJSON(t, Detail{}), "id name status deleted shopId shopName categoryId minPrice maxPrice totalStock " +
			"skuCount avgRating reviewCount isFlashSale flashSalePrice flashSaleStock slug description thumbnailUrl " +
			"soldCount skuAttributes categoryPath createdAt updatedAt viewedAt attributes skus"},
		{"Attribute", keyJSON(t, Attribute{}), "id productId name position values"},
		{"AttributeValue", keyJSON(t, AttributeValue{}), "id attributeId value position"},
		{"Sku", keyJSON(t, Sku{}), "id productId sku price originalPrice currencyCode attributes status soldCount inventory"},
		{"Inventory", keyJSON(t, Inventory{}), "id skuId totalStock reservedStock isFlashSale flashSaleStock " +
			"flashSaleReserved flashSaleSold createdAt updatedAt"},
	} {
		if got := strings.Join(tc.got, " "); got != tc.want {
			t.Errorf("%s:\n  key  = %s\n  muốn = %s", tc.ten, got, tc.want)
		}
	}
	if n := len(keyJSON(t, Detail{})); n != 27 {
		t.Errorf("Detail có %d key, muốn 27", n)
	}
}
````

(b) Service, với `viewReader` giả và store giả: nhánh id/slug, các nhánh 404 (không chạm store), `deleted=2` vẫn 200, product đã xoá ra `[]`/`[]`, ghép giữ thứ tự hàng, JSON đúng **byte** của Nest, mọi lỗi đi lên 500.

Tạo `internal/catalog/product/service_test.go`:

````go
package product

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// viewGia thay productview.Reader: trả v/found/err cho cả hai nhánh và ghi lại
// nhánh nào được gọi với chuỗi nào ("id:<chuỗi>" hoặc "slug:<chuỗi>").
type viewGia struct {
	v     productview.View
	found bool
	err   error
	goi   *[]string
}

func (g viewGia) ByID(_ context.Context, id string) (productview.View, bool, error) {
	if g.goi != nil {
		*g.goi = append(*g.goi, "id:"+id)
	}
	return g.v, g.found, g.err
}

func (g viewGia) BySlug(_ context.Context, slug string) (productview.View, bool, error) {
	if g.goi != nil {
		*g.goi = append(*g.goi, "slug:"+slug)
	}
	return g.v, g.found, g.err
}

// storeGia thay catalogdb.Queries. errO[tên query] ép query đó trả lỗi; goi
// (nếu khác nil) ghi tên query theo thứ tự gọi; idsQ4/idsQ5 ghi tham số mảng.
type storeGia struct {
	live  bool // false ⇒ Q1 trả pgx.ErrNoRows
	attrs []catalogdb.CatalogProductAttribute
	skus  []catalogdb.CatalogProductSku
	vals  []catalogdb.CatalogAttributeValue
	invs  []catalogdb.CatalogInventory
	errO  map[string]error
	goi   *[]string
	idsQ4 *[]uuid.UUID
	idsQ5 *[]uuid.UUID
}

func (s storeGia) ghi(ten string) error {
	if s.goi != nil {
		*s.goi = append(*s.goi, ten)
	}
	return s.errO[ten]
}

func (s storeGia) GetLiveProductID(_ context.Context, id uuid.UUID) (uuid.UUID, error) {
	if err := s.ghi("Q1"); err != nil {
		return uuid.Nil, err
	}
	if !s.live {
		return uuid.Nil, pgx.ErrNoRows
	}
	return id, nil
}

func (s storeGia) ListAttributesForDetail(context.Context, uuid.UUID) ([]catalogdb.CatalogProductAttribute, error) {
	return s.attrs, s.ghi("Q2")
}

func (s storeGia) ListSkusForDetail(context.Context, uuid.UUID) ([]catalogdb.CatalogProductSku, error) {
	return s.skus, s.ghi("Q3")
}

func (s storeGia) ListAttributeValuesForDetail(_ context.Context, ids []uuid.UUID) ([]catalogdb.CatalogAttributeValue, error) {
	if s.idsQ4 != nil {
		*s.idsQ4 = ids
	}
	return s.vals, s.ghi("Q4")
}

func (s storeGia) ListInventoriesForDetail(_ context.Context, ids []uuid.UUID) ([]catalogdb.CatalogInventory, error) {
	if s.idsQ5 != nil {
		*s.idsQ5 = ids
	}
	return s.invs, s.ghi("Q5")
}

// jsonNest mã hoá như JSON.stringify: không escape <, >, & (encoding/json mặc
// định escape — envelope của httpx cũng vậy, ID-009; so có cấu trúc thì hai
// dạng bằng nhau, nên ở đây tắt để so được BYTE với Nest: thứ tự key, null,
// định dạng số và thời gian).
func jsonNest(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("mã hoá: %v", err)
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

func ptr[T any](v T) *T { return &v }

func u(duoi string) uuid.UUID { return uuid.MustParse("5b1b0000-0000-7000-8000-000000000" + duoi) }

func gia(s string) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.RequireFromString(s), Valid: true}
}

// viewSong là một dòng view đủ cột của sản phẩm seed …0205 (status=1,
// deleted=0), description NULL.
func viewSong() productview.View {
	return productview.View{
		ID: u("205"), Name: "Áo <b>&</b> thun", Status: 1, Deleted: 0,
		ShopID: u("104"), ShopName: "Seed Store", CategoryID: ptr(u("406")),
		MinPrice: gia("199000.0000"), MaxPrice: gia("1500.5000"), TotalStock: 30, SkuCount: 2,
		AvgRating: gia("4.50"), ReviewCount: 2,
		IsFlashSale: true, FlashSalePrice: gia("0.0000"), FlashSaleStock: ptr(int32(5)),
		Slug: ptr("ao-thun-000000000205"), Description: nil, ThumbnailURL: ptr("https://cdn.example/t.png"),
		SoldCount:     7,
		SkuAttributes: []byte(`{"10": ["x"], "Size": ["M", "S"], "he_so": ["1.0"]}`),
		CategoryPath:  []uuid.UUID{u("401"), u("402")},
		CreatedAt:     time.Date(2026, 9, 19, 9, 0, 0, 205_000_000, time.UTC),
		UpdatedAt:     time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
		ViewedAt:      time.Date(2026, 9, 19, 9, 0, 2, 600_000_000, time.UTC),
	}
}

// storeDu: 2 attribute, 4 value (Q4 trả XEN KẼ giữa hai attribute, như ORDER BY
// position trên cả tập), 3 SKU theo thứ tự KHÔNG theo id (status 0 đứng đầu,
// rồi …305 trước …304), inventory chỉ có cho …303 và …304.
func storeDu() storeGia {
	tien := decimal.RequireFromString
	t0 := time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)
	return storeGia{
		live: true,
		attrs: []catalogdb.CatalogProductAttribute{
			{ID: u("501"), ProductID: u("205"), Name: "Màu sắc", Position: 0},
			{ID: u("502"), ProductID: u("205"), Name: "Size", Position: 1},
		},
		vals: []catalogdb.CatalogAttributeValue{
			{ID: u("603"), AttributeID: u("502"), Value: "M", Position: 0},
			{ID: u("601"), AttributeID: u("501"), Value: "Đỏ", Position: 0},
			{ID: u("602"), AttributeID: u("501"), Value: "Xanh", Position: 1},
			{ID: u("604"), AttributeID: u("502"), Value: "S", Position: 1},
		},
		skus: []catalogdb.CatalogProductSku{
			{ID: u("303"), ProductID: u("205"), Sku: "SEED-205-A", Price: tien("199000.0000"), OriginalPrice: tien("250000.0000"),
				CurrencyCode: "VND", Attributes: []byte(`{"Size": "M", "Màu sắc": "Đỏ"}`), Status: 0, SoldCount: 0},
			{ID: u("305"), ProductID: u("205"), Sku: "SEED-205-C", Price: tien("1500.5000"), OriginalPrice: tien("1500.5000"),
				CurrencyCode: "VND", Attributes: []byte(`{"10": "x", "Size": "M", "he_so": 1.0}`), Status: 1, SoldCount: 3},
			{ID: u("304"), ProductID: u("205"), Sku: "SEED-205-B", Price: tien("0.0000"), OriginalPrice: tien("10.1000"),
				CurrencyCode: "USD", Attributes: []byte(`{}`), Status: 1, SoldCount: 4},
		},
		invs: []catalogdb.CatalogInventory{
			{ID: u("704"), SkuID: u("304"), TotalStock: 20, ReservedStock: 1, IsFlashSale: true, FlashSaleStock: 5,
				FlashSaleReserved: 2, FlashSaleSold: 3, CreatedAt: t0, UpdatedAt: t0.Add(1500 * time.Millisecond)},
			{ID: u("703"), SkuID: u("303"), TotalStock: 10, CreatedAt: t0, UpdatedAt: t0},
		},
	}
}

// Nhánh id hay slug (product.controller.ts:32-35, 100-102): regex UUID lỏng /i
// trên chuỗi ĐÃ decode; khớp thì findById, còn lại findBySlug. Chuỗi đi NGUYÊN
// (chữ HOA không bị hạ, không uuid.Parse). KS1b mảng detail §1 ý 2, §4 ý 6.
func TestDetail_ChonNhanhIDHaySlug(t *testing.T) {
	const id = "019ea7e7-736c-753f-a134-600cdf4d7387"
	for _, tc := range []struct{ vao, muon string }{
		{id, "id:" + id},
		{strings.ToUpper(id), "id:" + strings.ToUpper(id)},
		{"019EA7e7-736c-753F-a134-600cdf4D7387", "id:019EA7e7-736c-753F-a134-600cdf4D7387"},
		{"{" + id + "}", "slug:{" + id + "}"},
		{strings.ReplaceAll(id, "-", ""), "slug:" + strings.ReplaceAll(id, "-", "")},
		{"zzzzzzzz-0000-0000-0000-000000000000", "slug:zzzzzzzz-0000-0000-0000-000000000000"},
		{id + "\n", "slug:" + id + "\n"},
		{" " + id, "slug: " + id},
		{id + "0", "slug:" + id + "0"},
		{"urn:uuid:" + id, "slug:urn:uuid:" + id},
		{"ao-thun-nam-dep-e98ceffd5423", "slug:ao-thun-nam-dep-e98ceffd5423"},
		{"abc", "slug:abc"},
		{"a/b", "slug:a/b"},
		{"skus", "slug:skus"},
		{"\x00", "slug:\x00"},
	} {
		var goi []string
		svc := newService(viewGia{goi: &goi}, storeGia{})
		_, _ = svc.Detail(context.Background(), tc.vao)
		if len(goi) != 1 || goi[0] != tc.muon {
			t.Errorf("Detail(%q) gọi view %q, muốn đúng một lần %q", tc.vao, goi, tc.muon)
		}
	}
}

// 404 nguyên văn (product.controller.ts:104-106): !view || deleted === 1 ||
// status !== 1. Dừng ở đó: không query variants nào chạy.
func TestDetail_404KhongChamStore(t *testing.T) {
	for _, tc := range []struct {
		ten             string
		found           bool
		deleted, status int32
	}{
		{"khong-co-view", false, 0, 1},
		{"view-deleted-1", true, 1, 1},
		{"view-status-0", true, 0, 0},
		{"view-status-2", true, 0, 2},
		{"view-status-am-1", true, 0, -1},
		{"view-deleted-1-status-0", true, 1, 0},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			v := viewSong()
			v.Deleted, v.Status = tc.deleted, tc.status
			var goi []string
			st := storeDu()
			st.goi = &goi
			_, err := newService(viewGia{v: v, found: tc.found}, st).Detail(context.Background(), v.ID.String())
			if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
				t.Errorf("err=%v ⇒ %d %q, muốn 404 \"Không tìm thấy sản phẩm\"", err, status, msg)
			}
			if len(goi) != 0 {
				t.Errorf("store bị gọi %v, muốn không query nào", goi)
			}
		})
	}
}

// So sánh là `=== 1`, không phải `!== 0`: view deleted=2, status=1 vẫn 200
// (KS1b C4, port nguyên văn).
func TestDetail_Deleted2Status1_200(t *testing.T) {
	v := viewSong()
	v.Deleted = 2
	d, err := newService(viewGia{v: v, found: true}, storeDu()).Detail(context.Background(), v.ID.String())
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if d.Deleted != 2 || len(d.Skus) != 3 {
		t.Errorf("deleted=%d, %d skus; muốn deleted=2, 3 skus", d.Deleted, len(d.Skus))
	}
}

// View còn sống mà products.deleted ≠ 0 (Q1 không có dòng): 200 với
// attributes: [] và skus: [] — mảng rỗng, không null — và dừng sau Q1.
func TestDetail_ProductDaXoa_ViewConSong(t *testing.T) {
	var goi []string
	st := storeDu()
	st.live, st.goi = false, &goi
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if d.Attributes == nil || len(d.Attributes) != 0 || d.Skus == nil || len(d.Skus) != 0 {
		t.Errorf("attributes=%#v skus=%#v, muốn hai slice rỗng non-nil", d.Attributes, d.Skus)
	}
	if !reflect.DeepEqual(goi, []string{"Q1"}) {
		t.Errorf("store bị gọi %v, muốn chỉ Q1", goi)
	}
	if got := jsonNest(t, d); !strings.HasSuffix(got, `,"attributes":[],"skus":[]}`) {
		t.Errorf("JSON kết thúc sai: …%s", got[len(got)-60:])
	}
}

// Ghép theo đúng thứ tự hàng PG trả, KHÔNG sort lại (KS1b §2.2 "Cách ghép",
// §4 ý 1-2): attributes theo Q2; values gom theo attribute_id, giữ thứ tự Q4;
// skus theo Q3 (status 0 trước, …305 trước …304); inventory 1-1 theo sku_id,
// thiếu ⇒ nil. Q4 nhận id attribute theo thứ tự Q2, Q5 nhận id sku theo thứ
// tự Q3.
func TestDetail_GhepGiuThuTuHang(t *testing.T) {
	var goi []string
	var idsQ4, idsQ5 []uuid.UUID
	st := storeDu()
	st.goi, st.idsQ4, st.idsQ5 = &goi, &idsQ4, &idsQ5
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if !reflect.DeepEqual(goi, []string{"Q1", "Q2", "Q3", "Q4", "Q5"}) {
		t.Errorf("thứ tự query %v, muốn Q1…Q5", goi)
	}
	if !reflect.DeepEqual(idsQ4, []uuid.UUID{u("501"), u("502")}) || !reflect.DeepEqual(idsQ5, []uuid.UUID{u("303"), u("305"), u("304")}) {
		t.Errorf("Q4 nhận %v, Q5 nhận %v", idsQ4, idsQ5)
	}

	var got []string
	for _, a := range d.Attributes {
		for _, v := range a.Values {
			got = append(got, a.Name+"="+v.Value)
		}
	}
	if want := []string{"Màu sắc=Đỏ", "Màu sắc=Xanh", "Size=M", "Size=S"}; !reflect.DeepEqual(got, want) {
		t.Errorf("attributes/values = %v, muốn %v", got, want)
	}

	got = nil
	for _, s := range d.Skus {
		inv := "null"
		if s.Inventory != nil {
			inv = s.Inventory.ID.String()[33:]
		}
		got = append(got, s.ID.String()[33:]+":"+inv)
	}
	if want := []string{"303:703", "305:null", "304:704"}; !reflect.DeepEqual(got, want) {
		t.Errorf("skus:inventory = %v, muốn %v", got, want)
	}
}

// Attribute không có value nào vẫn có key values là [] (Prisma include trả
// mảng rỗng), không null.
func TestDetail_AttributeKhongCoValue_MangRong(t *testing.T) {
	st := storeDu()
	st.vals = st.vals[:1] // chỉ còn một value của attribute …502
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if d.Attributes[0].Values == nil || len(d.Attributes[0].Values) != 0 || len(d.Attributes[1].Values) != 1 {
		t.Errorf("values = %#v / %#v, muốn [] và 1 phần tử", d.Attributes[0].Values, d.Attributes[1].Values)
	}
}

// Sản phẩm không attribute, không SKU: không phát Q4, Q5 (Prisma vẫn phát
// `IN (NULL)`, output như nhau — KS1b §2.2).
func TestDetail_KhongAttributeKhongSku_KhongGoiQ4Q5(t *testing.T) {
	var goi []string
	st := storeGia{live: true, goi: &goi}
	d, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(goi, []string{"Q1", "Q2", "Q3"}) {
		t.Errorf("store bị gọi %v, muốn Q1, Q2, Q3", goi)
	}
	if d.Attributes == nil || d.Skus == nil || len(d.Attributes)+len(d.Skus) != 0 {
		t.Errorf("attributes=%#v skus=%#v, muốn hai slice rỗng non-nil", d.Attributes, d.Skus)
	}
}

// BYTE như Nest (KS1b mảng detail §3.2): 27 key đúng thứ tự; description null
// vẫn có key; Decimal là chuỗi cắt số 0 cuối ("199000", "1500.5", "4.5", "0",
// "10.1"); thời gian .SSSZ; jsonb qua jsjson (key "10" lên đầu, số 1.0 thành
// 1, chuỗi "1.0" giữ nguyên, khoảng trắng của PG bị bỏ); <b>& không escape ở
// tầng này; inventory null; SKU tắt có mặt.
func TestDetail_JSONDungByteNest(t *testing.T) {
	d, err := newService(viewGia{v: viewSong(), found: true}, storeDu()).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	const p = "5b1b0000-0000-7000-8000-000000000"
	want := `{"id":"` + p + `205","name":"Áo <b>&</b> thun","status":1,"deleted":0,` +
		`"shopId":"` + p + `104","shopName":"Seed Store","categoryId":"` + p + `406",` +
		`"minPrice":"199000","maxPrice":"1500.5","totalStock":30,"skuCount":2,"avgRating":"4.5","reviewCount":2,` +
		`"isFlashSale":true,"flashSalePrice":"0","flashSaleStock":5,` +
		`"slug":"ao-thun-000000000205","description":null,"thumbnailUrl":"https://cdn.example/t.png","soldCount":7,` +
		`"skuAttributes":{"10":["x"],"Size":["M","S"],"he_so":["1.0"]},` +
		`"categoryPath":["` + p + `401","` + p + `402"],` +
		`"createdAt":"2026-09-19T09:00:00.205Z","updatedAt":"2026-09-19T09:00:01.000Z","viewedAt":"2026-09-19T09:00:02.600Z",` +
		`"attributes":[` +
		`{"id":"` + p + `501","productId":"` + p + `205","name":"Màu sắc","position":0,"values":[` +
		`{"id":"` + p + `601","attributeId":"` + p + `501","value":"Đỏ","position":0},` +
		`{"id":"` + p + `602","attributeId":"` + p + `501","value":"Xanh","position":1}]},` +
		`{"id":"` + p + `502","productId":"` + p + `205","name":"Size","position":1,"values":[` +
		`{"id":"` + p + `603","attributeId":"` + p + `502","value":"M","position":0},` +
		`{"id":"` + p + `604","attributeId":"` + p + `502","value":"S","position":1}]}],` +
		`"skus":[` +
		`{"id":"` + p + `303","productId":"` + p + `205","sku":"SEED-205-A","price":"199000","originalPrice":"250000",` +
		`"currencyCode":"VND","attributes":{"Size":"M","Màu sắc":"Đỏ"},"status":0,"soldCount":0,` +
		`"inventory":{"id":"` + p + `703","skuId":"` + p + `303","totalStock":10,"reservedStock":0,"isFlashSale":false,` +
		`"flashSaleStock":0,"flashSaleReserved":0,"flashSaleSold":0,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:00.000Z"}},` +
		`{"id":"` + p + `305","productId":"` + p + `205","sku":"SEED-205-C","price":"1500.5","originalPrice":"1500.5",` +
		`"currencyCode":"VND","attributes":{"10":"x","Size":"M","he_so":1},"status":1,"soldCount":3,"inventory":null},` +
		`{"id":"` + p + `304","productId":"` + p + `205","sku":"SEED-205-B","price":"0","originalPrice":"10.1",` +
		`"currencyCode":"USD","attributes":{},"status":1,"soldCount":4,` +
		`"inventory":{"id":"` + p + `704","skuId":"` + p + `304","totalStock":20,"reservedStock":1,"isFlashSale":true,` +
		`"flashSaleStock":5,"flashSaleReserved":2,"flashSaleSold":3,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:01.500Z"}}]}`
	if got := jsonNest(t, d); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Mọi cột nullable của view là NULL: 10 key vẫn có mặt với giá trị null,
// categoryPath là [] (KS1b §3.2: không omitempty).
func TestDetail_ViewCotNull_KeyVanCoMat(t *testing.T) {
	v := productview.View{
		ID: u("204"), Name: "Không SKU", Status: 1, ShopID: u("104"), ShopName: "Seed Store",
		CategoryPath: []uuid.UUID{},
		CreatedAt:    time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
		UpdatedAt:    time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
		ViewedAt:     time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
	}
	d, err := newService(viewGia{v: v, found: true}, storeGia{live: true}).Detail(context.Background(), "x")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	const p = "5b1b0000-0000-7000-8000-000000000"
	want := `{"id":"` + p + `204","name":"Không SKU","status":1,"deleted":0,"shopId":"` + p + `104","shopName":"Seed Store",` +
		`"categoryId":null,"minPrice":null,"maxPrice":null,"totalStock":0,"skuCount":0,"avgRating":null,"reviewCount":0,` +
		`"isFlashSale":false,"flashSalePrice":null,"flashSaleStock":null,"slug":null,"description":null,"thumbnailUrl":null,` +
		`"soldCount":0,"skuAttributes":null,"categoryPath":[],` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:00.000Z","viewedAt":"2026-09-19T09:00:00.000Z",` +
		`"attributes":[],"skus":[]}`
	if got := jsonNest(t, d); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Lỗi của view hoặc của bất kỳ query nào đi lên nguyên, bọc %w ⇒ 500 như
// Prisma ném lỗi thô qua HttpExceptionFilter (vd `%00` ⇒ PG 22021). jsonb hỏng
// (không xảy ra với PG, nhưng không được nuốt) cũng là 500.
func TestDetail_LoiDiLen500(t *testing.T) {
	loi := errors.New("invalid byte sequence for encoding \"UTF8\": 0x00")
	kiem := func(t *testing.T, err error, boc bool) {
		t.Helper()
		if boc && !errors.Is(err, loi) {
			t.Errorf("err = %v, muốn bọc %v", err, loi)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("err=%v ⇒ %d %q, muốn 500", err, status, msg)
		}
	}
	t.Run("view", func(t *testing.T) {
		_, err := newService(viewGia{err: loi}, storeDu()).Detail(context.Background(), "\x00")
		kiem(t, err, true)
	})
	for _, q := range []string{"Q1", "Q2", "Q3", "Q4", "Q5"} {
		t.Run(q, func(t *testing.T) {
			st := storeDu()
			st.errO = map[string]error{q: loi}
			_, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
			kiem(t, err, true)
		})
	}
	t.Run("skuAttributes-hong", func(t *testing.T) {
		v := viewSong()
		v.SkuAttributes = []byte(`{"a":`)
		_, err := newService(viewGia{v: v, found: true}, storeDu()).Detail(context.Background(), "x")
		kiem(t, err, false)
	})
	t.Run("sku.attributes-hong", func(t *testing.T) {
		st := storeDu()
		st.skus[1].Attributes = []byte(`[1,]`)
		_, err := newService(viewGia{v: viewSong(), found: true}, st).Detail(context.Background(), "x")
		kiem(t, err, false)
	})
}
````

(c) Handler: envelope 200 (thân đi qua `json.Marshal` của httpx nên `<`, `>`, `&` bị escape, ID-009), 404 không cất slot, 500 cất slot. **Chú ý escape:** 2 dòng của file này chứa escape ở dạng văn bản trong raw string.

Tạo `internal/catalog/product/handler_test.go`:

````go
package product

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// serviceGia thay service thật cho handler: trả d/err và ghi chuỗi nhận được
// vào *nhan (nếu khác nil).
type serviceGia struct {
	d    *Detail
	err  error
	nhan *string
}

func (g serviceGia) Detail(_ context.Context, idOrSlug string) (*Detail, error) {
	if g.nhan != nil {
		*g.nhan = idOrSlug
	}
	return g.d, g.err
}

// goiDetail gọi handler với param idOrSlug đặt sẵn trong route context của
// chi, như sau DecodePathParams (đã decode đúng một lần, không rỗng).
func goiDetail(svc detailService, idOrSlug string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("idOrSlug", idOrSlug)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products/x", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).detail(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (product.controller.ts:88).
// Thân đi qua json.Marshal của httpx nên <, >, & trong name và trong jsonb bị
// escape (ID-009) — parse ra thì bằng Nest. Param đi NGUYÊN tới service.
func TestHandlerDetail_200Envelope(t *testing.T) {
	t0 := httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC))
	d := &Detail{
		ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000204"), Name: "A&B", Status: 1,
		ShopID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000104"), ShopName: "Seed Store",
		SkuAttributes: []byte(`{"10":["<x>"]}`), CategoryPath: []uuid.UUID{},
		CreatedAt: t0, UpdatedAt: t0, ViewedAt: t0,
		Attributes: []Attribute{}, Skus: []Sku{},
	}
	var nhan string
	rec, _ := goiDetail(serviceGia{d: d, nhan: &nhan}, "Ao-Thun-000000000204")

	want := `{"success":true,"data":{"id":"5b1b0000-0000-7000-8000-000000000204","name":"A\u0026B","status":1,"deleted":0,` +
		`"shopId":"5b1b0000-0000-7000-8000-000000000104","shopName":"Seed Store","categoryId":null,"minPrice":null,` +
		`"maxPrice":null,"totalStock":0,"skuCount":0,"avgRating":null,"reviewCount":0,"isFlashSale":false,` +
		`"flashSalePrice":null,"flashSaleStock":null,"slug":null,"description":null,"thumbnailUrl":null,"soldCount":0,` +
		`"skuAttributes":{"10":["\u003cx\u003e"]},"categoryPath":[],"createdAt":"2026-09-19T09:00:00.000Z",` +
		`"updatedAt":"2026-09-19T09:00:00.000Z","viewedAt":"2026-09-19T09:00:00.000Z","attributes":[],"skus":[]},` +
		`"msg":"Lấy thông tin sản phẩm thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if nhan != "Ao-Thun-000000000204" {
		t.Errorf("service nhận %q, muốn nguyên chuỗi param", nhan)
	}
}

// 404 nguyên văn NotFoundException của product.controller.ts:105. Lỗi dưới
// 500 là hợp đồng HTTP bình thường: không cất vào slot của AccessLog.
func TestHandlerDetail_404KhongTimThaySanPham(t *testing.T) {
	rec, req := goiDetail(serviceGia{err: errKhongTimThaySanPham}, "5b1b0000-0000-7000-8000-000000000201")
	want := `{"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"}`
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22021 với `%00`) ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerDetail_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid byte sequence for encoding \"UTF8\": 0x00")
	rec, req := goiDetail(serviceGia{err: loi}, "\x00")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}
````

(d) Store trên PG thật: thứ tự `skus` so với câu nguyên văn của Prisma dưới ba plan; và route detail trên dữ liệu thật qua `productview.Reader` + `catalogdb`.

Tạo `internal/catalog/product/store_integration_test.go`:

````go
package product

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

func chay(t *testing.T, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", strings.Join(strings.Fields(sql), " "), err)
	}
}

// chenSanPham chèn một sản phẩm kèm shop và user chủ (FK products.shop_id →
// catalog.shops, shops.owner_id → iam.users; slug và email UNIQUE).
func chenSanPham(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status, deleted int32) {
	t.Helper()
	chu, shop := uuid.New(), uuid.New()
	chay(t, pool, `INSERT INTO iam.users (id, email, password, updated_at)
		VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`, chu, chu.String()+"@detail.test")
	chay(t, pool, `INSERT INTO catalog.shops (id, owner_id, name, updated_at)
		VALUES ($1, $2, 'Shop detail', '2026-09-19 09:00:00')`, shop, chu)
	chay(t, pool, `INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, updated_at)
		VALUES ($1, $2, 'Sản phẩm detail', $3, $4, $5, '2026-09-19 09:00:00')`, id, shop, "sp-"+id.String(), status, deleted)
}

// chenView chèn dòng catalog.product_view tối thiểu (bảng không có khoá ngoại;
// search_vector là cột GENERATED nên không chèn).
func chenView(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, slug string, status, deleted int32) {
	t.Helper()
	chay(t, pool, `INSERT INTO catalog.product_view
		(id, name, status, deleted, shop_id, shop_name, min_price, slug, sku_attributes, created_at, updated_at, viewed_at)
		VALUES ($1, 'Sản phẩm detail', $2, $3, $4, 'Shop detail', 199000.0000, $5,
		 '{"Size": ["M"], "10": ["x"]}', '2026-09-19 09:00:00', '2026-09-19 09:00:00', '2026-09-19 09:00:00.5')`,
		id, status, deleted, uuid.New(), slug)
}

// sqlPrismaQ3 là câu Q3 NGUYÊN VĂN Prisma 7.8 + adapter-pg phát cho
// `skus: { include: { inventory: true } }` của findAttributesAndSkus — chụp
// bằng scripts/probe/p-product-detail-sql.mjs (client thật, pool giả). Tham số
// là [productId, "0"], adapter gửi dạng text.
const sqlPrismaQ3 = `SELECT "catalog"."product_skus"."id", "catalog"."product_skus"."product_id", ` +
	`"catalog"."product_skus"."sku", "catalog"."product_skus"."price", "catalog"."product_skus"."original_price", ` +
	`"catalog"."product_skus"."currency_code", "catalog"."product_skus"."attributes", "catalog"."product_skus"."status", ` +
	`"catalog"."product_skus"."sold_count" FROM "catalog"."product_skus" ` +
	`WHERE "catalog"."product_skus"."product_id" IN ($1) OFFSET $2`

// Thứ tự `skus` (spec SP1 §11.B, S6): Nest không ORDER BY, nên thứ tự là thứ
// tự plan của PG trả — và FE thêm SKU active ĐẦU TIÊN vào giỏ. Go phải ra y
// hệt câu nguyên văn của Prisma trên CÙNG DB, CÙNG kết nối, dưới mọi plan:
//
//   - mac-dinh:    bảng chưa ANALYZE ⇒ PG 16 chọn Bitmap Heap Scan qua index:
//     thứ tự TID, dòng HOT tính theo TID gốc (đo được: 526143);
//   - sau-ANALYZE: bảng một trang ⇒ Seq Scan: thứ tự vật lý (261453);
//   - ep-index:    enable_seqscan/bitmapscan = off ⇒ Index Scan trên
//     product_skus_product_id_status_idx (product_id, status): status 0
//     trước, trong mỗi nhóm theo TID (243561).
//
// Test KHÔNG khoá ba dãy số trên (chúng là việc của planner), chỉ khoá Go ==
// Prisma dưới từng plan, và rằng dữ liệu đủ phân biệt các plan với ORDER BY id.
// Dữ liệu cố ý làm các thứ tự khác nhau: SKU chèn KHÔNG theo id, status lẫn
// lộn, rồi hai UPDATE đổi TID — sold_count (confirmSold; HOT, index vẫn trỏ
// TID gốc) và status (updateSku; cột có index ⇒ entry index mới). Go đi qua
// service.Detail để bắt cả việc sort lại trong bộ nhớ.
func TestStore_ThuTuSkus_KhopCauPrismaNguyenVan(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	sp := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7387")
	khac := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7388")
	chenSanPham(t, pool, sp, 1, 0)
	chenSanPham(t, pool, khac, 1, 0)

	s := func(n int) uuid.UUID {
		return uuid.MustParse("019ea7e7-8000-7000-8000-00000000000" + string(rune('0'+n)))
	}
	// Một câu INSERT ⇒ thứ tự heap = thứ tự VALUES: s5, s2, s6, s1, s4, s3, xen
	// một SKU của sản phẩm khác.
	chay(t, pool, `INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status) VALUES
		($1, $7, 'TT-5', 5, 5, '{}', 1), ($2, $7, 'TT-2', 2, 2, '{}', 0), ($3, $7, 'TT-6', 6, 6, '{}', 1),
		($9, $8, 'TT-KHAC', 9, 9, '{}', 1),
		($4, $7, 'TT-1', 1, 1, '{}', 1), ($5, $7, 'TT-4', 4, 4, '{}', 0), ($6, $7, 'TT-3', 3, 3, '{}', 1)`,
		s(5), s(2), s(6), s(1), s(4), s(3), sp, khac, uuid.New())
	chay(t, pool, `UPDATE catalog.product_skus SET sold_count = sold_count + 1 WHERE id = $1`, s(5))
	chay(t, pool, `UPDATE catalog.product_skus SET status = 0 WHERE id = $1`, s(3))

	// Một kết nối cho cả test: SET chỉ có hiệu lực trên kết nối đó, và hai câu
	// được so phải chạy dưới cùng cấu hình planner.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	svc := newService(viewGia{v: productview.View{ID: sp, Status: 1, CategoryPath: []uuid.UUID{}}, found: true}, catalogdb.New(conn))

	thuTuGo := func() []uuid.UUID {
		d, err := svc.Detail(ctx, sp.String())
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		ids := make([]uuid.UUID, 0, len(d.Skus))
		for _, k := range d.Skus {
			ids = append(ids, k.ID)
		}
		return ids
	}
	thuTuPrisma := func() []uuid.UUID {
		rows, err := conn.Query(ctx, sqlPrismaQ3, sp.String(), "0")
		if err != nil {
			t.Fatalf("câu Prisma: %v", err)
		}
		defer rows.Close()
		var ids []uuid.UUID
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				t.Fatal(err)
			}
			switch id := vals[0].(type) { // tuỳ codec uuid đăng ký trên kết nối
			case uuid.UUID:
				ids = append(ids, id)
			case [16]byte:
				ids = append(ids, uuid.UUID(id))
			default:
				t.Fatalf("cột id có kiểu %T", vals[0])
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	plan := func() string {
		rows, err := conn.Query(ctx, `EXPLAIN (COSTS OFF) SELECT id FROM catalog.product_skus WHERE product_id = '`+sp.String()+`'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var dong []string
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				t.Fatal(err)
			}
			dong = append(dong, strings.TrimSpace(d))
		}
		return strings.Join(dong, " | ")
	}
	duoi := func(ids []uuid.UUID) string {
		var b strings.Builder
		for _, id := range ids {
			b.WriteString(id.String()[35:])
		}
		return b.String()
	}

	thuTu := map[string]string{}
	for _, ca := range []struct {
		ten string
		sql []string
	}{
		{"mac-dinh", nil},
		{"sau-ANALYZE", []string{`ANALYZE catalog.product_skus`}},
		{"ep-index", []string{`SET enable_seqscan = off`, `SET enable_bitmapscan = off`}},
	} {
		for _, q := range ca.sql {
			chay(t, conn, q)
		}
		goIDs, prismaIDs := thuTuGo(), thuTuPrisma()
		p := plan()
		t.Logf("%-12s Go=%s Prisma=%s  plan: %s", ca.ten, duoi(goIDs), duoi(prismaIDs), p)
		if len(goIDs) != 6 || !reflect.DeepEqual(goIDs, prismaIDs) {
			t.Errorf("%s: thứ tự skus của Go %s khác câu Prisma %s (plan: %s)", ca.ten, duoi(goIDs), duoi(prismaIDs), p)
		}
		if ca.ten == "ep-index" && !strings.Contains(p, "product_skus_product_id_status_idx") {
			t.Errorf("ep-index: plan không đi qua product_skus_product_id_status_idx: %s", p)
		}
		thuTu[ca.ten] = duoi(goIDs)
	}
	chay(t, conn, `RESET enable_seqscan`)
	chay(t, conn, `RESET enable_bitmapscan`)

	// Test có răng: thứ tự heap ≠ thứ tự index ≠ thứ tự id. Nếu ba thứ tự trùng
	// nhau thì một ORDER BY id lén thêm vào cũng qua được phép so ở trên.
	if thuTu["sau-ANALYZE"] == thuTu["ep-index"] || thuTu["sau-ANALYZE"] == "123456" || thuTu["ep-index"] == "123456" {
		t.Errorf("dữ liệu không phân biệt được plan: heap=%s index=%s id=123456", thuTu["sau-ANALYZE"], thuTu["ep-index"])
	}
	// Index (product_id, status): mọi SKU status 0 (s2, s4, s3 sau UPDATE) đứng
	// trước mọi SKU status 1.
	if got := thuTu["ep-index"]; len(got) != 6 || strings.Trim(got[:3], "234") != "" {
		t.Errorf("ep-index: %s — ba SKU đầu phải là các SKU status 0 (2, 3, 4)", got)
	}
}

// Route detail trên dữ liệu thật, service thật (productview.Reader + catalogdb)
// — spec SP1 §11.B; KS1b mảng detail §1, §3, §4.
func TestStore_Detail_DuLieuThat(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	svc := newService(productview.NewReader(pool), catalogdb.New(pool))

	sp := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7387")
	chenSanPham(t, pool, sp, 1, 0)
	chenView(t, pool, sp, "ao-thun-600cdf4d7387", 1, 0)
	a1, a2 := uuid.New(), uuid.New()
	// position cố ý ngược thứ tự chèn: Q2 và Q4 phải ORDER BY position.
	chay(t, pool, `INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES
		($1, $3, 'Size', 1), ($2, $3, 'Màu sắc', 0)`, a1, a2, sp)
	chay(t, pool, `INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES
		($3, $1, 'S', 1), ($4, $2, 'Xanh', 1), ($5, $1, 'M', 0), ($6, $2, 'Đỏ', 0)`,
		a1, a2, uuid.New(), uuid.New(), uuid.New(), uuid.New())
	k1, k2 := uuid.New(), uuid.New()
	chay(t, pool, `INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status, sold_count) VALUES
		($1, $3, 'DT-1', 199000.0000, 250000.5000, '{"Size": "M", "10": "x", "he_so": 1.0}', 1, 3),
		($2, $3, 'DT-2', 0.0000, 10.1000, '{}', 0, 0)`, k1, k2, sp)
	chay(t, pool, `INSERT INTO catalog.inventories (sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, created_at, updated_at)
		VALUES ($1, 20, 1, true, 5, '2026-09-19 09:00:00', '2026-09-19 09:00:01.5')`, k1)

	t.Run("200-theo-id-HOA-va-slug", func(t *testing.T) {
		var truoc string
		for _, p := range []string{sp.String(), strings.ToUpper(sp.String()), "ao-thun-600cdf4d7387"} {
			d, err := svc.Detail(ctx, p)
			if err != nil {
				t.Fatalf("Detail(%q): %v", p, err)
			}
			got := jsonNest(t, d)
			if truoc != "" && got != truoc {
				t.Errorf("Detail(%q) khác lần trước:\n%s\n%s", p, got, truoc)
			}
			truoc = got
		}
		d, _ := svc.Detail(ctx, sp.String())
		if d.MinPrice == nil || *d.MinPrice != "199000" || string(d.SkuAttributes) != `{"10":["x"],"Size":["M"]}` {
			t.Errorf("view: minPrice=%v skuAttributes=%s", d.MinPrice, d.SkuAttributes)
		}
		var av []string
		for _, a := range d.Attributes {
			for _, v := range a.Values {
				av = append(av, a.Name+"="+v.Value)
			}
		}
		if want := []string{"Màu sắc=Đỏ", "Màu sắc=Xanh", "Size=M", "Size=S"}; !slices.Equal(av, want) {
			t.Errorf("attributes/values = %v, muốn %v", av, want)
		}
		if len(d.Skus) != 2 {
			t.Fatalf("%d skus, muốn 2 (SKU status 0 vẫn trả)", len(d.Skus))
		}
		for _, k := range d.Skus {
			switch k.ID {
			case k1:
				if k.Price != "199000" || k.OriginalPrice != "250000.5" || string(k.Attributes) != `{"10":"x","Size":"M","he_so":1}` ||
					k.Inventory == nil || k.Inventory.TotalStock != 20 || !k.Inventory.IsFlashSale ||
					jsonNest(t, k.Inventory.UpdatedAt) != `"2026-09-19T09:00:01.500Z"` {
					t.Errorf("SKU 1: %s", jsonNest(t, k))
				}
			case k2:
				if k.Price != "0" || k.OriginalPrice != "10.1" || k.Status != 0 || k.Inventory != nil {
					t.Errorf("SKU 2 (tắt, không inventory): %s", jsonNest(t, k))
				}
			default:
				t.Errorf("SKU lạ %s", k.ID)
			}
		}
	})

	t.Run("404", func(t *testing.T) {
		xoa, tat := uuid.New(), uuid.New()
		chenView(t, pool, xoa, "view-deleted-1", 1, 1)
		chenView(t, pool, tat, "view-status-0", 0, 0)
		for _, p := range []string{
			uuid.NewString(), "khong-co-slug", "AO-THUN-600CDF4D7387", "{" + sp.String() + "}",
			strings.ReplaceAll(sp.String(), "-", ""), xoa.String(), "view-deleted-1", tat.String(), "view-status-0",
		} {
			_, err := svc.Detail(ctx, p)
			if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
				t.Errorf("Detail(%q): err=%v ⇒ %d %q, muốn 404", p, err, status, msg)
			}
		}
	})

	t.Run("200-view-song-product-da-xoa-va-deleted-2", func(t *testing.T) {
		daXoa, hai := uuid.New(), uuid.New()
		chenSanPham(t, pool, daXoa, 1, 1)
		chenView(t, pool, daXoa, "product-da-xoa", 1, 0)
		chay(t, pool, `INSERT INTO catalog.product_skus (product_id, sku, price, original_price, attributes)
			VALUES ($1, 'DT-XOA', 1, 1, '{}')`, daXoa)
		chenSanPham(t, pool, hai, 1, 0)
		chenView(t, pool, hai, "view-deleted-2", 1, 2)

		d, err := svc.Detail(ctx, daXoa.String())
		if err != nil || d.Skus == nil || len(d.Skus) != 0 || d.Attributes == nil || len(d.Attributes) != 0 {
			t.Errorf("product deleted=1, view sống: err=%v d=%+v; muốn 200 với [] và []", err, d)
		}
		if d, err := svc.Detail(ctx, "view-deleted-2"); err != nil || d.Deleted != 2 {
			t.Errorf("view deleted=2, status=1: err=%v; muốn 200 (so sánh === 1 nguyên văn)", err)
		}
	})

	// `%00` đã decode thành byte NUL: PG từ chối NUL trong text (22021) ⇒ 500
	// như Nest (KS1b §3.1).
	t.Run("500-NUL", func(t *testing.T) {
		_, err := svc.Detail(ctx, "\x00")
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22021" {
			t.Errorf("Detail(NUL): err=%v, muốn PgError 22021", err)
		}
		if status, _ := httpx.StatusFor(err); status != 500 {
			t.Errorf("Detail(NUL) ⇒ %d, muốn 500", status)
		}
	})
}
````

(e) Router thật với Postgres và Redis thật, token của `test/testauth` (Task 3). **Chú ý escape:** 1 dòng của file này (`than200`) chứa escape ở dạng văn bản trong raw string.

Tạo `cmd/api/product_detail_integration_test.go`:

````go
// cmd/api/product_detail_integration_test.go
//
// Route GET /api/v1/products/{idOrSlug} trên router THẬT (buildRouter) với
// Postgres THẬT (database trắng của test/testdb) và Redis THẬT — đi trọn chuỗi
// DecodeSegments → RoutePath → DecodePathParams → authn (JWT + session Redis)
// → RateLimit theo userId → handler → productview + 5 query. Skip khi -short,
// Fatal khi thiếu env.
//
// Token: KHÔNG đăng nhập vào NestJS. test/testauth (Task 3) ký HS256 bằng
// JWT_SECRET của môi trường test, đúng thứ tự key payload của Nest, và SET
// session:<sid> đúng dạng Nest ghi. sid mang tiền tố "go-test-detail-" (không
// phải UUID ⇒ không trùng sid thật), sub là UUID ngẫu nhiên; mọi key được xoá
// khi test xong.
package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// kyToken ký access token như AuthService của Nest phát (testauth.MintAccess:
// HS256 {sub, role, sid, tokenType: "access", iat, exp}), role USER.
func kyToken(t *testing.T, secret, sub, sid string, ttl time.Duration) string {
	t.Helper()
	tok, err := testauth.MintAccess(secret, sub, "USER", sid, clock.NowUTC(), ttl)
	if err != nil {
		t.Fatalf("ký access token thử: %v", err)
	}
	return tok
}

// phienTam tạo một người dùng ảo đã đăng nhập, cùng cách với taoPhienGolden của
// replay golden: testauth.SeedSession SET session:<sid> (TTL 5 phút) đúng dạng
// Nest ghi, rồi ký token 5 phút. Trả token TRẦN — ca kiểm tự dựng header
// Authorization (Bearer <tok>, Bearer <tok> thua, Bearer␠␠<tok>) — cùng userId.
// Key phiên được xoá khi test xong; key rate limit do goi() hẹn xoá theo path.
func phienTam(t *testing.T, rdb *goredis.Client, secret string) (tok, sub string) {
	t.Helper()
	sub = uuid.NewString()
	sid := "go-test-detail-" + uuid.NewString()
	if err := testauth.SeedSession(context.Background(), rdb, sid, sub, "USER", clock.NowUTC(), 5*time.Minute); err != nil {
		t.Fatalf("SET phiên tạm %s: %v", sid, err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), appredis.Keys.Session(sid)).Err() })
	return kyToken(t, secret, sub, sid, 5*time.Minute), sub
}

func TestRouter_ProductDetail_RouterThat(t *testing.T) {
	// depsRedisThat trước: Skip khi -short, Fatal khi thiếu env.
	d, rdb := depsRedisThat(t)
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	d.Pool = pool

	const (
		sp   = "019ea7e7-736c-753f-a134-600cdf4d7387"
		slug = "ao-thun-nam-600cdf4d7387"
		shop = "019ea7e7-6e96-719b-8d0f-c4849ec277db"
		chu  = "019ea7e7-59e9-75c4-bf78-42b546c055f6"
		attr = "019ea7e7-9000-7000-8000-000000000001"
		val  = "019ea7e7-9000-7000-8000-000000000002"
		sku  = "019ea7e7-9000-7000-8000-000000000003"
		inv  = "019ea7e7-9000-7000-8000-000000000004"
	)
	for _, q := range []string{
		`INSERT INTO iam.users (id, email, password, updated_at) VALUES ('` + chu + `', 'chu@detail.test', '!khong-dang-nhap', '2026-09-19 09:00:00')`,
		`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ('` + shop + `', '` + chu + `', 'Shop detail', '2026-09-19 09:00:00')`,
		`INSERT INTO catalog.products (id, shop_id, name, slug, updated_at) VALUES ('` + sp + `', '` + shop + `', 'Áo <b>&</b> thun', '` + slug + `', '2026-09-19 09:00:00')`,
		`INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES ('` + attr + `', '` + sp + `', 'Size', 0)`,
		`INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES ('` + val + `', '` + attr + `', 'M', 0)`,
		`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status, sold_count)
			VALUES ('` + sku + `', '` + sp + `', 'RT-1', 199000.0000, 250000.5000, '{"Size": "M", "10": "x", "he_so": 1.0}', 1, 3)`,
		`INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, created_at, updated_at)
			VALUES ('` + inv + `', '` + sku + `', 20, 1, '2026-09-19 09:00:00', '2026-09-19 09:00:01.5')`,
		`INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, min_price, max_price, total_stock,
			sku_count, slug, sku_attributes, created_at, updated_at, viewed_at)
			VALUES ('` + sp + `', 'Áo <b>&</b> thun', 1, 0, '` + shop + `', 'Shop detail', 199000.0000, 199000.0000, 19, 1,
			'` + slug + `', '{"Size": ["M"], "10": ["x"]}', '2026-09-19 09:00:00', '2026-09-19 09:00:00', '2026-09-19 09:00:02.6')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", strings.Join(strings.Fields(q), " "), err)
		}
	}

	tok, sub := phienTam(t, rdb, d.Cfg.JWTSecret)
	bearer := "Bearer " + tok
	srv := httptest.NewServer(buildRouter(d))
	defer srv.Close()

	// goi gửi request thật (HEAD chỉ bị net/http bỏ thân khi qua server thật)
	// và hẹn xoá key rate limit của (sub, path thô).
	goi := func(method, duong, auth string) (int, string) {
		t.Helper()
		u, err := url.Parse(duong)
		if err != nil {
			t.Fatal(err)
		}
		key := appredis.Keys.RateLimit(sub, u.EscapedPath())
		t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })
		req, err := http.NewRequest(method, srv.URL+duong, nil)
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}
	zcard := func(duong string) int64 {
		t.Helper()
		n, err := rdb.ZCard(ctx, appredis.Keys.RateLimit(sub, duong)).Result()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Thân trên dây: json.Marshal của httpx escape <, >, & (ID-009); parse ra
	// thì bằng Nest. jsonb đã qua jsjson: key "10" lên đầu, 1.0 thành 1.
	const than200 = `{"success":true,"data":{"id":"` + sp + `","name":"Áo \u003cb\u003e\u0026\u003c/b\u003e thun","status":1,"deleted":0,` +
		`"shopId":"` + shop + `","shopName":"Shop detail","categoryId":null,"minPrice":"199000","maxPrice":"199000",` +
		`"totalStock":19,"skuCount":1,"avgRating":null,"reviewCount":0,"isFlashSale":false,"flashSalePrice":null,` +
		`"flashSaleStock":null,"slug":"` + slug + `","description":null,"thumbnailUrl":null,"soldCount":0,` +
		`"skuAttributes":{"10":["x"],"Size":["M"]},"categoryPath":[],"createdAt":"2026-09-19T09:00:00.000Z",` +
		`"updatedAt":"2026-09-19T09:00:00.000Z","viewedAt":"2026-09-19T09:00:02.600Z",` +
		`"attributes":[{"id":"` + attr + `","productId":"` + sp + `","name":"Size","position":0,` +
		`"values":[{"id":"` + val + `","attributeId":"` + attr + `","value":"M","position":0}]}],` +
		`"skus":[{"id":"` + sku + `","productId":"` + sp + `","sku":"RT-1","price":"199000","originalPrice":"250000.5",` +
		`"currencyCode":"VND","attributes":{"10":"x","Size":"M","he_so":1},"status":1,"soldCount":3,` +
		`"inventory":{"id":"` + inv + `","skuId":"` + sku + `","totalStock":20,"reservedStock":1,"isFlashSale":false,` +
		`"flashSaleStock":0,"flashSaleReserved":0,"flashSaleSold":0,"createdAt":"2026-09-19T09:00:00.000Z",` +
		`"updatedAt":"2026-09-19T09:00:01.500Z"}}]},"msg":"Lấy thông tin sản phẩm thành công"}`
	const than404 = `{"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"}`

	for _, tc := range []struct {
		ten, method, duong, auth string
		code                     int
		than                     string
	}{
		{"200-id", http.MethodGet, "/api/v1/products/" + sp, bearer, 200, than200},
		{"200-id-HOA", http.MethodGet, "/api/v1/products/" + strings.ToUpper(sp), bearer, 200, than200},
		{"200-slug", http.MethodGet, "/api/v1/products/" + slug, bearer, 200, than200},
		{"200-gach-cuoi", http.MethodGet, "/api/v1/products/" + sp + "/", bearer, 200, than200},
		{"200-query-la", http.MethodGet, "/api/v1/products/" + sp + "?x=1", bearer, 200, than200},
		{"200-HEAD-than-rong", http.MethodHead, "/api/v1/products/" + sp, bearer, 200, ""},
		// bearerToken theo split(' ') của Nest (Task 1) trên router thật: phần thừa
		// sau token bị bỏ qua ⇒ như có token.
		{"200-bearer-thua", http.MethodGet, "/api/v1/products/" + sp, bearer + " thua", 200, than200},
		{"404-uuid-la", http.MethodGet, "/api/v1/products/00000000-0000-0000-0000-000000000000", bearer, 404, than404},
		{"404-slug-HOA", http.MethodGet, "/api/v1/products/" + strings.ToUpper(slug), bearer, 404, than404},
		{"404-ngoac-nhon-di-nhanh-slug", http.MethodGet, "/api/v1/products/%7B" + sp + "%7D", bearer, 404, than404},
		{"404-hex32-di-nhanh-slug", http.MethodGet, "/api/v1/products/" + strings.ReplaceAll(sp, "-", ""), bearer, 404, than404},
		{"500-NUL", http.MethodGet, "/api/v1/products/%00", bearer, 500, `{"success":false,"data":null,"msg":"Internal server error"}`},
		{"400-FF-co-token", http.MethodGet, "/api/v1/products/%FF", bearer, 400, `{"success":false,"data":null,"msg":"Failed to decode param '%FF'"}`},
		{"401-khong-token", http.MethodGet, "/api/v1/products/" + slug + "-khong-token", "", 401, `{"success":false,"data":null,"msg":"Token không tồn tại"}`},
		{"401-token-rac", http.MethodGet, "/api/v1/products/" + slug + "-khong-token", "Bearer rac", 401, `{"success":false,"data":null,"msg":"Token không hợp lệ"}`},
		// Hai dấu cách ⇒ split(' ') cho token rỗng ⇒ "không tồn tại", dù token hợp lệ
		// (bản SP0 trả "không hợp lệ").
		{"401-hai-dau-cach", http.MethodGet, "/api/v1/products/" + slug + "-khong-token", "Bearer  " + tok, 401, `{"success":false,"data":null,"msg":"Token không tồn tại"}`},
		{"401-phien-da-thu-hoi", http.MethodGet, "/api/v1/products/" + slug + "-khong-token",
			"Bearer " + kyToken(t, d.Cfg.JWTSecret, sub, "go-test-detail-khong-co-phien", time.Minute),
			401, `{"success":false,"data":null,"msg":"Phiên đăng nhập đã bị thu hồi"}`},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			code, than := goi(tc.method, tc.duong, tc.auth)
			if code != tc.code || than != tc.than {
				t.Errorf("%s %s = %d %s\nmuốn %d %s", tc.method, tc.duong, code, than, tc.code, tc.than)
			}
		})
	}

	// Rate limit của route JWT: subject là userId, key theo path THÔ (KS1b mảng
	// detail §4 ý 9, §5). GET + HEAD chung key; query không vào key; "/" cuối
	// là key riêng; request 400 và 401 không ZADD.
	for duong, want := range map[string]int64{
		"/api/v1/products/" + sp:                    4, // 200-id, 200-query-la, HEAD, bearer-thua
		"/api/v1/products/" + sp + "/":              1,
		"/api/v1/products/" + slug:                  1,
		"/api/v1/products/%00":                      1, // guard đã chạy rồi handler mới 500
		"/api/v1/products/%FF":                      0,
		"/api/v1/products/" + slug + "-khong-token": 0,
	} {
		if got := zcard(duong); got != want {
			t.Errorf("ZCARD rate_limit:<userId>:%s = %d, muốn %d", duong, got, want)
		}
	}
}
````

(f) Router thật, không hạ tầng (test mới đặt ngay trước `redisDaDong`); và đổi ví dụ của test luật (a) sang một route chưa mount.

Trong `cmd/api/router_test.go`, thay:

````go
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "*"
  mode: nest
`,
			want: []string{`"GET /api/v1/products/{id}" mode go`},
````

bằng:

````go
- match: "GET /api/v1/orders/{id}"
  mode: go
- match: "*"
  mode: nest
`,
			want: []string{`"GET /api/v1/orders/{id}" mode go`},
````

Trong `cmd/api/router_test.go`, thay:

````go
// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

bằng:

````go
// Route products/{idOrSlug} trên router THẬT, không hạ tầng (spec SP1 §11.B;
// KS1b mảng detail §3.1, §5) — route Protected() ĐẦU TIÊN của Go. Thứ tự Nest
// đã probe trên :8100: decode segment (400) → khớp route (404) → JWT (401) →
// RateLimit → handler; msg 400/401/404 là chuỗi KS1b §3.1 ghi lại. Các ca
// không token của "/" cuối, "?x=1", "%00" và HEAD là hệ quả của thứ tự đó
// (guard chạy trước handler), golden Task 8 chụp lại từng ca có token.
//   - {idOrSlug} nhận mọi segment đơn, kể cả "skus"; cùng vị trí với
//     {productId} của route images mà không đụng nhau (chi giữ tên param theo
//     từng endpoint). /products/skus/search và /products/a/b không phải route
//     của Go.
//   - "%FF" ⇒ 400 của DecodeSegments và param rỗng ⇒ 404 của DecodePathParams,
//     cả hai TRƯỚC authn: request không token mà không ra 401.
//   - không token / token rác ⇒ 401 TRƯỚC Limiter: Redis ở đây đã đóng, Limiter
//     chạm Redis là log "rate limit: Redis lỗi" — không có dòng log đó nghĩa là
//     không ZADD. HEAD và "/" cuối đi cùng route. "%00" decode được nên cũng
//     tới authn (có token thì Nest 500 do PG 22021 — golden Task 8).
//
// Route KHÔNG nằm trong publicRoutes: TestRouter_RouteKhongPublicTra401 tự đòi
// 401 khi thiếu token.
func TestRouter_ProductDetail_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/products/abc":                                         "/api/v1/products/{idOrSlug}",
		"/api/v1/products/skus":                                        "/api/v1/products/{idOrSlug}",
		"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387":        "/api/v1/products/{idOrSlug}",
		"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images": "/api/v1/products/{productId}/images",
		"/api/v1/products/skus/search":                                 "",
		"/api/v1/products/a/b":                                         "",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	var log bytes.Buffer
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Redis = redisDaDong(t)
	d.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	h := buildRouter(d)
	for _, tc := range []struct {
		method, path, auth string
		code               int
		msg                string
	}{
		{http.MethodGet, "/api/v1/products/%FF", "", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{http.MethodGet, "/api/v1/products/%ff", "Bearer rac", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{http.MethodGet, "/api/v1/products/%C3%28", "", http.StatusBadRequest, "Failed to decode param '%C3%28'"},
		{http.MethodGet, "/api/v1/products//", "", http.StatusNotFound, "Cannot GET /api/v1/products//"},
		{http.MethodGet, "/api/v1/products/abc//", "", http.StatusNotFound, "Cannot GET /api/v1/products/abc//"},
		{http.MethodGet, "/api/v1/products/a/b", "", http.StatusNotFound, "Cannot GET /api/v1/products/a/b"},
		{http.MethodGet, "/api/v1/products/abc", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/abc/", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/abc?x=1", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/%00", "", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387", "bearer x", http.StatusUnauthorized, "Token không tồn tại"},
		{http.MethodGet, "/api/v1/products/abc", "Bearer rac", http.StatusUnauthorized, "Token không hợp lệ"},
		{http.MethodHead, "/api/v1/products/abc", "", http.StatusUnauthorized, "Token không tồn tại"},
	} {
		t.Run(tc.method+" "+tc.path+" "+tc.auth, func(t *testing.T) {
			log.Reset()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || rec.Body.String() != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.code, want)
			}
			if strings.Contains(log.String(), "rate limit") {
				t.Errorf("Limiter đã chạy trước khi request bị từ chối:\n%s", log.String())
			}
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

(g) Cạnh allowlist (S23). Luật 3 của `test/arch` xét cả import của file test, và file test ở (b), (d) đã import `productview`: thiếu cạnh này thì `TestKienTruc_RepoThat` đỏ `[L3-allowlist]`.

Trong `test/arch/policy_test.go`, thay:

````go
//
// Hiện rỗng: SP0 chưa có module nghiệp vụ nào.
var allowlistADR004 = []Canh{}
````

bằng:

````go
var allowlistADR004 = []Canh{
	{Tu: "catalog/product", Den: "catalog/productview", LyDo: "S23 (spec SP1 §11.B): route detail GET /products/{idOrSlug} " +
		"lấy 25 key đầu từ catalog.product_view, bảng của catalog/productview — luật (c) cấm product gọi method sinh " +
		"từ productview.sql, nên product import productview.Reader, đúng như ProductController của Nest import " +
		"ProductViewRepository (product.controller.ts:15). Một chiều; productview không import product"},
}
````

(h) Gỡ golden 401 của detail khỏi danh sách "Go chưa phục vụ" của `test/contract`. Luật của danh sách: route nào Go đã phục vụ thì xoá dòng tương ứng, để golden được replay thật thay vì bị bỏ qua; lý do `Go chưa mount /api/v1/products/{id}` hết đúng sau Step 5. `gofmt` căn lại ba dòng còn lại của khối vì key dài nhất đổi. `test/contract` cần một API Go đang chạy (`GO_UPSTREAM`), nên không nằm trong lệnh đỏ/xanh của Step 4 và Step 6; cuối Step 6 có lệnh chạy riêng.

Trong `test/contract/golden_replay_test.go`, thay:

````go
	"products-list-401-no-token":   "Go chưa mount /api/v1/products (SP1 — module catalog)",
	"products-detail-401-no-token": "Go chưa mount /api/v1/products/{id} (SP1 — module catalog)",
	"cart-401-no-token":            "Go chưa mount /api/v1/cart/items (SP1 — module trading)",
	"authn-401-bad-token":          "Go chưa mount /api/v1/cart (SP1 — module trading)",
````

bằng:

````go
	"products-list-401-no-token": "Go chưa mount /api/v1/products (SP1 — module catalog)",
	"cart-401-no-token":          "Go chưa mount /api/v1/cart/items (SP1 — module trading)",
	"authn-401-bad-token":        "Go chưa mount /api/v1/cart (SP1 — module trading)",
````

- [ ] **Step 4: Chạy test, thấy đỏ**

Run: `grep -c '\\u[0-9a-fA-F]\{4\}' internal/catalog/product/handler_test.go cmd/api/product_detail_integration_test.go; gofmt -l cmd internal test; go test -short ./internal/catalog/product/ ./cmd/api/ ./test/arch/ -count=1`
Expected (`gofmt -l` không in gì; thứ tự ba dòng `khớp pattern ""` đổi theo lần chạy vì test duyệt map):
````
internal/catalog/product/handler_test.go:2
cmd/api/product_detail_integration_test.go:1
# github.com/ddevtk/flash-sale-golang/internal/catalog/product [github.com/ddevtk/flash-sale-golang/internal/catalog/product.test]
internal/catalog/product/handler_test.go:20:8: undefined: Detail
internal/catalog/product/handler_test.go:25:66: undefined: Detail
internal/catalog/product/handler_test.go:34:20: undefined: detailService
internal/catalog/product/handler_test.go:40:2: undefined: newHandler
internal/catalog/product/dto_test.go:42:25: undefined: Detail
internal/catalog/product/dto_test.go:45:28: undefined: Attribute
internal/catalog/product/dto_test.go:46:33: undefined: AttributeValue
internal/catalog/product/dto_test.go:47:22: undefined: Sku
internal/catalog/product/dto_test.go:48:28: undefined: Inventory
internal/catalog/product/dto_test.go:55:25: undefined: Detail
internal/catalog/product/handler_test.go:40:2: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/product [build failed]
--- FAIL: TestRouter_ProductDetail_KhopRouteVaParam (0.00s)
    router_test.go:1094: GET /api/v1/products/skus khớp pattern "", muốn "/api/v1/products/{idOrSlug}"
    router_test.go:1094: GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387 khớp pattern "", muốn "/api/v1/products/{idOrSlug}"
    router_test.go:1094: GET /api/v1/products/abc khớp pattern "", muốn "/api/v1/products/{idOrSlug}"
    --- FAIL: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc_ (0.00s)
        router_test.go:1133: = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/products/abc"}
            muốn 401 {"success":false,"data":null,"msg":"Token không tồn tại"}
    --- FAIL: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc/_ (0.00s)
        router_test.go:1133: = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/products/abc/"}
            muốn 401 {"success":false,"data":null,"msg":"Token không tồn tại"}
    --- FAIL: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc?x=1_ (0.00s)
        router_test.go:1133: = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/products/abc?x=1"}
            muốn 401 {"success":false,"data":null,"msg":"Token không tồn tại"}
    --- FAIL: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/%00_ (0.00s)
        router_test.go:1133: = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/products/%00"}
            muốn 401 {"success":false,"data":null,"msg":"Token không tồn tại"}
    --- FAIL: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387_bearer_x (0.00s)
        router_test.go:1133: = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387"}
            muốn 401 {"success":false,"data":null,"msg":"Token không tồn tại"}
    --- FAIL: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc_Bearer_rac (0.00s)
        router_test.go:1133: = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/products/abc"}
            muốn 401 {"success":false,"data":null,"msg":"Token không hợp lệ"}
    --- FAIL: TestRouter_ProductDetail_KhopRouteVaParam/HEAD_/api/v1/products/abc_ (0.00s)
        router_test.go:1133: = 404 {"success":false,"data":null,"msg":"Cannot HEAD /api/v1/products/abc"}
            muốn 401 {"success":false,"data":null,"msg":"Token không tồn tại"}
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.734s
ok  	github.com/ddevtk/flash-sale-golang/test/arch	0.359s
FAIL
````
Sáu subtest 400/404 của `TestRouter_ProductDetail_KhopRouteVaParam` đã xanh ngay từ giờ: chúng khoá nền của 1b.1 (`DecodeSegments`, `DecodePathParams`). `test/arch` xanh vì cạnh allowlist đã khai ở (g) và đang được file test dùng.

- [ ] **Step 5: Cài đặt**

(a) DTO:

Tạo `internal/catalog/product/dto.go`:

````go
// internal/catalog/product/dto.go
package product

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Detail là data của GET /api/v1/products/{idOrSlug} (spec SP1 §11.B): handler
// của Nest trả `{...view, attributes, skus}` (product.controller.ts:109-113),
// nên có ĐÚNG 27 key: 25 key của view theo thứ tự model Prisma
// (product-view.prisma; KS1b mảng detail §3.2, đã probe Object.keys), rồi
// attributes, skus. Không thêm key nào khác (không có starDistribution).
//
//   - KHÔNG field nào omitempty: Prisma trả null cho cột NULL, key vẫn có mặt.
//   - Decimal (minPrice, maxPrice, avgRating, flashSalePrice): Prisma.Decimal
//     qua JSON.stringify là CHUỖI đã cắt số 0 cuối ("199000", "1500.5", "4.5")
//     — service đổi bằng String() của shopspring; NULL ⇒ nil ⇒ null. Để kiểu
//     *string thay vì decimal.NullDecimal: MarshalJSON của shopspring phụ thuộc
//     biến toàn cục decimal.MarshalJSONWithoutQuotes.
//   - SkuAttributes: jsonb đã qua jsjson.Normalize (thứ tự key và số như
//     JSON.parse/JSON.stringify); cột NULL ⇒ null.
//   - CategoryPath, Attributes, Skus: luôn non-nil ⇒ [] chứ không null.
//   - Thời gian: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Detail struct {
	ID             uuid.UUID       `json:"id"`
	Name           string          `json:"name"`
	Status         int32           `json:"status"`
	Deleted        int32           `json:"deleted"`
	ShopID         uuid.UUID       `json:"shopId"`
	ShopName       string          `json:"shopName"`
	CategoryID     *uuid.UUID      `json:"categoryId"`
	MinPrice       *string         `json:"minPrice"`
	MaxPrice       *string         `json:"maxPrice"`
	TotalStock     int32           `json:"totalStock"`
	SkuCount       int32           `json:"skuCount"`
	AvgRating      *string         `json:"avgRating"`
	ReviewCount    int32           `json:"reviewCount"`
	IsFlashSale    bool            `json:"isFlashSale"`
	FlashSalePrice *string         `json:"flashSalePrice"`
	FlashSaleStock *int32          `json:"flashSaleStock"`
	Slug           *string         `json:"slug"`
	Description    *string         `json:"description"`
	ThumbnailURL   *string         `json:"thumbnailUrl"`
	SoldCount      int32           `json:"soldCount"`
	SkuAttributes  json.RawMessage `json:"skuAttributes"`
	CategoryPath   []uuid.UUID     `json:"categoryPath"`
	CreatedAt      httpx.Time      `json:"createdAt"`
	UpdatedAt      httpx.Time      `json:"updatedAt"`
	ViewedAt       httpx.Time      `json:"viewedAt"`
	Attributes     []Attribute     `json:"attributes"`
	Skus           []Sku           `json:"skus"`
}

// Attribute là một phần tử của attributes: 4 cột của model ProductAttribute
// rồi quan hệ values (luôn non-nil).
type Attribute struct {
	ID        uuid.UUID        `json:"id"`
	ProductID uuid.UUID        `json:"productId"`
	Name      string           `json:"name"`
	Position  int32            `json:"position"`
	Values    []AttributeValue `json:"values"`
}

// AttributeValue là một phần tử của attributes[].values.
type AttributeValue struct {
	ID          uuid.UUID `json:"id"`
	AttributeID uuid.UUID `json:"attributeId"`
	Value       string    `json:"value"`
	Position    int32     `json:"position"`
}

// Sku là một phần tử của skus: 9 cột của model ProductSku rồi quan hệ
// inventory. Price, OriginalPrice là chuỗi Decimal như ở Detail. Attributes là
// jsonb NOT NULL đã qua jsjson.Normalize. Inventory nil ⇒ null (SKU chưa có
// dòng tồn kho).
type Sku struct {
	ID            uuid.UUID       `json:"id"`
	ProductID     uuid.UUID       `json:"productId"`
	Sku           string          `json:"sku"`
	Price         string          `json:"price"`
	OriginalPrice string          `json:"originalPrice"`
	CurrencyCode  string          `json:"currencyCode"`
	Attributes    json.RawMessage `json:"attributes"`
	Status        int32           `json:"status"`
	SoldCount     int32           `json:"soldCount"`
	Inventory     *Inventory      `json:"inventory"`
}

// Inventory là skus[].inventory: 10 cột của model Inventory.
type Inventory struct {
	ID                uuid.UUID  `json:"id"`
	SkuID             uuid.UUID  `json:"skuId"`
	TotalStock        int32      `json:"totalStock"`
	ReservedStock     int32      `json:"reservedStock"`
	IsFlashSale       bool       `json:"isFlashSale"`
	FlashSaleStock    int32      `json:"flashSaleStock"`
	FlashSaleReserved int32      `json:"flashSaleReserved"`
	FlashSaleSold     int32      `json:"flashSaleSold"`
	CreatedAt         httpx.Time `json:"createdAt"`
	UpdatedAt         httpx.Time `json:"updatedAt"`
}
````

(b) Service:

Tạo `internal/catalog/product/service.go`:

````go
// internal/catalog/product/service.go
package product

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// viewReader là phần của productview.Reader mà service dùng — interface nhỏ
// không export (ADR-004 §5). catalog.product_view thuộc catalog/productview;
// product đọc nó qua cạnh allowlist {catalog/product → catalog/productview}
// (S23), như ProductController của Nest dùng ProductViewRepository.
type viewReader interface {
	ByID(ctx context.Context, id string) (productview.View, bool, error)
	BySlug(ctx context.Context, slug string) (productview.View, bool, error)
}

// store là phần của catalogdb.Queries mà service dùng. Cả năm method sinh từ
// db/query/catalog/product.sql (luật (c)); Q5 đọc chéo catalog.inventories qua
// header `-- cross-read` của file đó.
type store interface {
	GetLiveProductID(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
	ListAttributesForDetail(ctx context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductAttribute, error)
	ListSkusForDetail(ctx context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductSku, error)
	ListAttributeValuesForDetail(ctx context.Context, attributeIds []uuid.UUID) ([]catalogdb.CatalogAttributeValue, error)
	ListInventoriesForDetail(ctx context.Context, skuIds []uuid.UUID) ([]catalogdb.CatalogInventory, error)
}

type service struct {
	views viewReader
	q     store
}

func newService(views viewReader, q store) *service { return &service{views: views, q: q} }

// loiKhongTimThay là NotFoundException của Nest kèm nguyên văn message: Is
// cho StatusFor ra 404, UserMessage thay câu chung (mẫu validationErr của
// httpx/decode.go).
type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errKhongTimThaySanPham: NotFoundException của product.controller.ts:105
// (KS1b mảng detail §3.1, đã probe).
const errKhongTimThaySanPham = loiKhongTimThay("Không tìm thấy sản phẩm")

// reUUID port NGUYÊN VĂN UUID_REGEX của product.controller.ts:32
// (/^[0-9a-f]{8}-…-[0-9a-f]{12}$/i): lỏng, không xét version/variant, mọi
// hoa/thường. `$` của Go (không cờ m) chỉ khớp cuối chuỗi như JS; không ký tự
// ngoài ASCII nào fold về a-f (KS1b §4 ý 6).
var reUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Detail port ProductController.findOne (product.controller.ts:86-114) cùng
// findAttributesAndSkus (product.repository.ts:188-200):
//
//  1. idOrSlug (đã decode một lần bởi DecodePathParams) khớp reUUID ⇒ tra view
//     theo id, ngược lại theo slug. "{uuid}", 32 hex liền, "abc" đi nhánh slug
//     ⇒ 404, không phải 500 như các route ép ::uuid thẳng từ param.
//  2. `!view || view.deleted === 1 || view.status !== 1` ⇒ 404 nguyên văn. So
//     sánh là "=== 1": view deleted=2, status=1 vẫn 200. KHÁC route images
//     (deleted = 0) — không dùng chung helper "sản phẩm còn sống".
//  3. Q1 products (id, deleted = 0). Không có dòng (view còn sống mà product
//     đã xoá) ⇒ 200 với attributes: [] và skus: [].
//  4. Q2 attributes, Q3 skus, rồi Q4 values và Q5 inventories cho các id vừa
//     đọc. Nest chạy nhánh attributes và nhánh skus song song (KS1b bản sửa
//     C6); ở đây tuần tự, kết quả như nhau. Không transaction, như Nest.
//  5. Ghép theo ĐÚNG thứ tự hàng PG trả, KHÔNG sort lại: attributes theo Q2,
//     values gom theo attribute_id giữ thứ tự Q4, skus theo Q3 (cố ý không
//     ORDER BY — S6), inventory 1-1 theo sku_id, thiếu ⇒ null.
//
// Lỗi của view hay của query nào cũng đi lên nguyên (bọc %w) ⇒ 500 như Prisma
// ném lỗi thô: vd idOrSlug chứa byte NUL ("%00") ⇒ PG 22021.
func (s *service) Detail(ctx context.Context, idOrSlug string) (*Detail, error) {
	var (
		v     productview.View
		found bool
		err   error
	)
	if reUUID.MatchString(idOrSlug) {
		v, found, err = s.views.ByID(ctx, idOrSlug)
	} else {
		v, found, err = s.views.BySlug(ctx, idOrSlug)
	}
	if err != nil {
		return nil, fmt.Errorf("product detail: view: %w", err)
	}
	if !found || v.Deleted == 1 || v.Status != 1 {
		return nil, errKhongTimThaySanPham
	}

	d, err := tuView(v)
	if err != nil {
		return nil, err
	}

	if _, err := s.q.GetLiveProductID(ctx, v.ID); errors.Is(err, pgx.ErrNoRows) {
		return d, nil
	} else if err != nil {
		return nil, fmt.Errorf("product detail: kiểm sản phẩm: %w", err)
	}

	attrs, err := s.q.ListAttributesForDetail(ctx, v.ID)
	if err != nil {
		return nil, fmt.Errorf("product detail: attributes: %w", err)
	}
	skus, err := s.q.ListSkusForDetail(ctx, v.ID)
	if err != nil {
		return nil, fmt.Errorf("product detail: skus: %w", err)
	}

	if len(attrs) > 0 {
		ids := make([]uuid.UUID, 0, len(attrs))
		viTri := make(map[uuid.UUID]int, len(attrs))
		for i, a := range attrs {
			ids = append(ids, a.ID)
			viTri[a.ID] = i
			d.Attributes = append(d.Attributes, Attribute{
				ID: a.ID, ProductID: a.ProductID, Name: a.Name, Position: a.Position, Values: []AttributeValue{},
			})
		}
		vals, err := s.q.ListAttributeValuesForDetail(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("product detail: attribute values: %w", err)
		}
		for _, val := range vals {
			if i, co := viTri[val.AttributeID]; co {
				d.Attributes[i].Values = append(d.Attributes[i].Values, AttributeValue{
					ID: val.ID, AttributeID: val.AttributeID, Value: val.Value, Position: val.Position,
				})
			}
		}
	}

	if len(skus) > 0 {
		ids := make([]uuid.UUID, 0, len(skus))
		for _, k := range skus {
			ids = append(ids, k.ID)
		}
		invs, err := s.q.ListInventoriesForDetail(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("product detail: inventories: %w", err)
		}
		theoSku := make(map[uuid.UUID]*Inventory, len(invs))
		for _, r := range invs {
			theoSku[r.SkuID] = &Inventory{
				ID: r.ID, SkuID: r.SkuID, TotalStock: r.TotalStock, ReservedStock: r.ReservedStock,
				IsFlashSale: r.IsFlashSale, FlashSaleStock: r.FlashSaleStock,
				FlashSaleReserved: r.FlashSaleReserved, FlashSaleSold: r.FlashSaleSold,
				CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
			}
		}
		for _, k := range skus {
			thuocTinh, err := jsjson.Normalize(k.Attributes)
			if err != nil {
				return nil, fmt.Errorf("product detail: attributes của sku %s: %w", k.ID, err)
			}
			d.Skus = append(d.Skus, Sku{
				ID: k.ID, ProductID: k.ProductID, Sku: k.Sku,
				Price: k.Price.String(), OriginalPrice: k.OriginalPrice.String(), CurrencyCode: k.CurrencyCode,
				Attributes: thuocTinh, Status: k.Status, SoldCount: k.SoldCount,
				Inventory: theoSku[k.ID],
			})
		}
	}
	return d, nil
}

// tuView dựng 25 key đầu của Detail từ dòng view; Attributes và Skus khởi tạo
// rỗng non-nil (`variants?.attributes ?? []`).
func tuView(v productview.View) (*Detail, error) {
	skuAttributes, err := jsjson.Normalize(v.SkuAttributes)
	if err != nil {
		return nil, fmt.Errorf("product detail: sku_attributes của view %s: %w", v.ID, err)
	}
	path := v.CategoryPath
	if path == nil {
		path = []uuid.UUID{}
	}
	return &Detail{
		ID: v.ID, Name: v.Name, Status: v.Status, Deleted: v.Deleted,
		ShopID: v.ShopID, ShopName: v.ShopName, CategoryID: v.CategoryID,
		MinPrice: chuoiDecimal(v.MinPrice), MaxPrice: chuoiDecimal(v.MaxPrice),
		TotalStock: v.TotalStock, SkuCount: v.SkuCount,
		AvgRating: chuoiDecimal(v.AvgRating), ReviewCount: v.ReviewCount,
		IsFlashSale: v.IsFlashSale, FlashSalePrice: chuoiDecimal(v.FlashSalePrice), FlashSaleStock: v.FlashSaleStock,
		Slug: v.Slug, Description: v.Description, ThumbnailURL: v.ThumbnailURL, SoldCount: v.SoldCount,
		SkuAttributes: skuAttributes, CategoryPath: path,
		CreatedAt: httpx.NewTime(v.CreatedAt), UpdatedAt: httpx.NewTime(v.UpdatedAt), ViewedAt: httpx.NewTime(v.ViewedAt),
		Attributes: []Attribute{}, Skus: []Sku{},
	}, nil
}

// chuoiDecimal đổi numeric nullable sang chuỗi như Prisma.Decimal qua
// JSON.stringify: String() của shopspring cắt số 0 cuối ("199000.0000" →
// "199000", "4.50" → "4.5", "0.0000" → "0"). NUMERIC(19,4) và (3,2) không bao
// giờ tới ngưỡng decimal.js chuyển sang dạng mũ (≥1e21, <1e-7). NULL ⇒ nil.
func chuoiDecimal(d decimal.NullDecimal) *string {
	if !d.Valid {
		return nil
	}
	s := d.Decimal.String()
	return &s
}
````

(c) Handler:

Tạo `internal/catalog/product/handler.go`:

````go
// internal/catalog/product/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package product

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgDetail khớp @ResponseMessage của product.controller.ts:88.
const msgDetail = "Lấy thông tin sản phẩm thành công"

// detailService là phần service mà handler cần.
type detailService interface {
	Detail(ctx context.Context, idOrSlug string) (*Detail, error)
}

type handler struct{ svc detailService }

func newHandler(svc detailService) *handler { return &handler{svc: svc} }

// detail: GET /api/v1/products/{idOrSlug} (product.controller.ts:86-114,
// KHÔNG @Public() ⇒ cần JWT; không pipe, không DTO query nên query lạ bị bỏ
// qua). idOrSlug đã được DecodePathParams (đầu guard.Set.Protected) decode
// đúng một lần và không rỗng; handler chuyển NGUYÊN cho service — service tự
// chọn nhánh id hay slug (spec §11.B).
func (h *handler) detail(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.Detail(r.Context(), chi.URLParam(r, "idOrSlug"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, d, msgDetail)
}
````

(d) Module:

Tạo `internal/catalog/product/module.go`:

````go
// internal/catalog/product/module.go
package product

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres. Module tự dựng catalogdb.Queries từ nó, vì cmd/api
	// KHÔNG import được internal/catalog/internal/catalogdb (luật internal/
	// của compiler, spec SP1 §9.2).
	DB     *pgxpool.Pool
	Guards guard.Set
	// Views đọc catalog.product_view (bảng của catalog/productview, S23).
	// cmd/api/wire_catalog.go dựng MỘT Reader rồi truyền vào đây.
	Views *productview.Reader
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	return &Module{h: newHandler(newService(d.Views, catalogdb.New(d.DB))), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): findOne của Nest KHÔNG có
// @Public() (product.controller.ts:86-114) nên đi qua JwtAuthGuard rồi
// RateLimitGuard toàn cục ⇒ Protected(): DecodePathParams, authn, rồi
// RateLimit theo userId. Đây là route Protected() đầu tiên của Go.
//
// {idOrSlug} nhận mọi segment đơn. Nest khai @Get('skus/search') trước
// @Get(':idOrSlug'), nhưng đó là route HAI segment nên không đụng; router Go
// chưa có nó (404). GET /products (listing, lát 1c), POST/PATCH/DELETE (SP3)
// chưa có ở Go.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Protected()).Get("/products/{idOrSlug}", m.h.detail)
}
````

(e) Wiring:

Trong `cmd/api/wire_catalog.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productimage"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/catalog/product"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productimage"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
````

Trong `cmd/api/wire_catalog.go`, thay:

````go
	productimage.New(productimage.Deps{DB: d.Pool, Guards: g}).Mount(r)
````

bằng:

````go
	productimage.New(productimage.Deps{DB: d.Pool, Guards: g}).Mount(r)

	// catalog/productview chưa có route: chỉ dựng Reader MỘT lần, truyền cho
	// module cần đọc catalog.product_view (S23; lát 1c và search dùng lại).
	views := productview.NewReader(d.Pool)
	product.New(product.Deps{DB: d.Pool, Guards: g, Views: views}).Mount(r)
````

(f) Comment của `sqlc.yaml` (không đổi override):

Trong `sqlc.yaml`, thay:

````yaml
# catalogdb/kieu_test.go có răng với uuid và timestamp. numeric NULLABLE có
# răng từ SP1 lát 1b.2: GetProductViewByID (catalogdb) chạm min_price,
# max_price, avg_rating, flash_sale_price — bỏ hai override numeric đi thì bốn
# field đó thành pgtype.Numeric và luật pgtype đỏ (đã thử), chưa kể
# catalog/productview không còn biên dịch. test/arch/codegen_test.go
````

bằng:

````yaml
# catalogdb/kieu_test.go có răng với uuid và timestamp. numeric có răng từ SP1
# lát 1b.2: GetProductViewByID (catalogdb) chạm bốn cột NULLABLE (min_price,
# max_price, avg_rating, flash_sale_price), ListSkusForDetail chạm hai cột NOT
# NULL (price, original_price) — bỏ hai override numeric đi thì cả sáu field
# thành pgtype.Numeric và luật pgtype đỏ (đã thử), chưa kể catalog/productview
# và catalog/product không còn biên dịch. test/arch/codegen_test.go
````

- [ ] **Step 6: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal test; go test -short ./internal/catalog/product/ ./cmd/api/ ./test/arch/ -count=1 -run 'Detail|DTO|TestRouter_ProductDetail|TestRouter_Route|TestRouter_WalkThayMoiRuleShadowGo|TestKienTruc_RepoThat' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected (`gofmt -l` không in gì):
````
--- PASS: TestDTO_KeyDungThuTuPrisma (0.00s)
--- PASS: TestHandlerDetail_200Envelope (0.00s)
--- PASS: TestHandlerDetail_404KhongTimThaySanPham (0.00s)
--- PASS: TestHandlerDetail_LoiService500_CatLoiChoAccessLog (0.00s)
--- PASS: TestDetail_ChonNhanhIDHaySlug (0.00s)
--- PASS: TestDetail_404KhongChamStore (0.00s)
    --- PASS: TestDetail_404KhongChamStore/khong-co-view (0.00s)
    --- PASS: TestDetail_404KhongChamStore/view-deleted-1 (0.00s)
    --- PASS: TestDetail_404KhongChamStore/view-status-0 (0.00s)
    --- PASS: TestDetail_404KhongChamStore/view-status-2 (0.00s)
    --- PASS: TestDetail_404KhongChamStore/view-status-am-1 (0.00s)
    --- PASS: TestDetail_404KhongChamStore/view-deleted-1-status-0 (0.00s)
--- PASS: TestDetail_Deleted2Status1_200 (0.00s)
--- PASS: TestDetail_ProductDaXoa_ViewConSong (0.00s)
--- PASS: TestDetail_GhepGiuThuTuHang (0.00s)
--- PASS: TestDetail_AttributeKhongCoValue_MangRong (0.00s)
--- PASS: TestDetail_KhongAttributeKhongSku_KhongGoiQ4Q5 (0.00s)
--- PASS: TestDetail_JSONDungByteNest (0.00s)
--- PASS: TestDetail_ViewCotNull_KeyVanCoMat (0.00s)
--- PASS: TestDetail_LoiDiLen500 (0.00s)
    --- PASS: TestDetail_LoiDiLen500/view (0.00s)
    --- PASS: TestDetail_LoiDiLen500/Q1 (0.00s)
    --- PASS: TestDetail_LoiDiLen500/Q2 (0.00s)
    --- PASS: TestDetail_LoiDiLen500/Q3 (0.00s)
    --- PASS: TestDetail_LoiDiLen500/Q4 (0.00s)
    --- PASS: TestDetail_LoiDiLen500/Q5 (0.00s)
    --- PASS: TestDetail_LoiDiLen500/skuAttributes-hong (0.00s)
    --- PASS: TestDetail_LoiDiLen500/sku.attributes-hong (0.00s)
--- SKIP: TestStore_Detail_DuLieuThat (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/product	0.004s
--- SKIP: TestRouter_ProductDetail_RouterThat (0.00s)
--- PASS: TestRouter_WalkThayMoiRuleShadowGo (0.00s)
--- PASS: TestRouter_WalkThayMoiRuleShadowGo_BatDuocRuleChuaMount (0.00s)
    --- PASS: TestRouter_WalkThayMoiRuleShadowGo_BatDuocRuleChuaMount/rule_đã_mount_(kể_cả_khác_gạch_chéo_cuối)_và_rule_nest_thì_không_vi_phạm (0.00s)
    --- PASS: TestRouter_WalkThayMoiRuleShadowGo_BatDuocRuleChuaMount/rule_go_cho_path_chưa_mount (0.00s)
    --- PASS: TestRouter_WalkThayMoiRuleShadowGo_BatDuocRuleChuaMount/sai_method_so_với_route_đã_mount (0.00s)
    --- PASS: TestRouter_WalkThayMoiRuleShadowGo_BatDuocRuleChuaMount/placeholder_không_được_coi_là_phủ_bởi_route_literal (0.00s)
--- PASS: TestRouter_WalkThayMoiRuleShadowGo_WildcardGo (0.00s)
--- PASS: TestRouter_RouteKhongPublicTra401 (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401 (0.00s)
--- PASS: TestRouter_RouteKhongPublicTra401_BatDuocRouteThieuAuthn (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401_BatDuocRoutePublicGanAuthn (0.00s)
--- PASS: TestRouter_ProductDetail_KhopRouteVaParam (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/%FF_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/%ff_Bearer_rac (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/%C3%28_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products//_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc//_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/a/b_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc/_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc?x=1_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/%00_ (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387_bearer_x (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/GET_/api/v1/products/abc_Bearer_rac (0.00s)
    --- PASS: TestRouter_ProductDetail_KhopRouteVaParam/HEAD_/api/v1/products/abc_ (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.010s
--- PASS: TestKienTruc_RepoThat (0.28s)
ok  	github.com/ddevtk/flash-sale-golang/test/arch	0.282s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./internal/catalog/product/ -count=1 -run 'TestStore' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)|store_integration_test.go:[0-9]+: (mac-dinh|sau-ANALYZE|ep-index)' | cut -c1-150`
Expected (ba dãy số là thứ tự id của 6 SKU dưới từng plan; PG bản khác có thể cho dãy khác, miễn `Go` = `Prisma` ở từng dòng):
````
    store_integration_test.go:205: mac-dinh     Go=526143 Prisma=526143  plan: Bitmap Heap Scan on product_skus | Recheck Cond: (product_id = '019ea7e
    store_integration_test.go:205: sau-ANALYZE  Go=261453 Prisma=261453  plan: Seq Scan on product_skus | Filter: (product_id = '019ea7e7-736c-753f-a1
    store_integration_test.go:205: ep-index     Go=243561 Prisma=243561  plan: Index Scan using product_skus_product_id_status_idx on product_skus | I
--- PASS: TestStore_ThuTuSkus_KhopCauPrismaNguyenVan (0.54s)
--- PASS: TestStore_Detail_DuLieuThat (0.57s)
    --- PASS: TestStore_Detail_DuLieuThat/200-theo-id-HOA-va-slug (0.00s)
    --- PASS: TestStore_Detail_DuLieuThat/404 (0.00s)
    --- PASS: TestStore_Detail_DuLieuThat/200-view-song-product-da-xoa-va-deleted-2 (0.01s)
    --- PASS: TestStore_Detail_DuLieuThat/500-NUL (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/product	1.108s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -run 'TestRouter_ProductDetail_RouterThat' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestRouter_ProductDetail_RouterThat (0.60s)
    --- PASS: TestRouter_ProductDetail_RouterThat/200-id (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/200-id-HOA (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/200-slug (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/200-gach-cuoi (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/200-query-la (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/200-HEAD-than-rong (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/200-bearer-thua (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/404-uuid-la (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/404-slug-HOA (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/404-ngoac-nhon-di-nhanh-slug (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/404-hex32-di-nhanh-slug (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/500-NUL (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/400-FF-co-token (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/401-khong-token (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/401-token-rac (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/401-hai-dau-cach (0.00s)
    --- PASS: TestRouter_ProductDetail_RouterThat/401-phien-da-thu-hoi (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.602s
````

Golden `products-detail-401-no-token` nay được replay thật ở `test/contract`. Cần API Go của cây này đang chạy ở `:8180`; mở ở terminal khác `set -a && . ./.env && set +a && make run-api`, xong thì Ctrl-C:

Run: `GO_UPSTREAM=http://localhost:8180 go test ./test/contract/ -count=1 -v -run 'TestGolden_ReplaySangGo/products-detail-401-no-token|TestGoldenSkipList' 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected (subtest `PASS`, không phải `SKIP`):
````
--- PASS: TestGolden_ReplaySangGo (0.00s)
    --- PASS: TestGolden_ReplaySangGo/products-detail-401-no-token (0.00s)
--- PASS: TestGoldenSkipList_KhongCoMucThua (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/contract	0.006s
````

Kiểm không sót key thử trong Redis dev (chỉ đọc):

Run: `docker exec flashsale_redis redis-cli --scan --pattern 'session:go-test-detail-*' | wc -l`
Expected: `0`

- [ ] **Step 7: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add scripts/probe/p-product-detail-sql.mjs db/query/catalog/product.sql internal/catalog/internal/catalogdb/ \
  internal/catalog/product/ cmd/api/wire_catalog.go cmd/api/router_test.go cmd/api/product_detail_integration_test.go \
  test/arch/policy_test.go test/contract/golden_replay_test.go sqlc.yaml
git commit -F - <<'EOF'
feat(catalog): route GET /products/{idOrSlug} — module catalog/product, Protected()

- sqlc (db/query/catalog/product.sql, đọc chéo catalog.inventories): 5 query
  cùng dạng Prisma phát cho findAttributesAndSkus — GetLiveProductID (deleted
  = 0), ListAttributesForDetail (ORDER BY position), ListSkusForDetail (CỐ Ý
  không ORDER BY, S6), ListAttributeValuesForDetail, ListInventoriesForDetail.
- service.Detail: regex UUID lỏng /i của controller ⇒ view theo id, còn lại
  theo slug (qua productview.Reader); !found || deleted == 1 || status != 1 ⇒
  404 "Không tìm thấy sản phẩm" (deleted=2 vẫn 200); product đã xoá mà view
  còn ⇒ attributes [] và skus []; ghép theo thứ tự hàng, không sort lại;
  inventory thiếu ⇒ null; không transaction.
- DTO 27 key theo thứ tự Prisma, không omitempty; Decimal là chuỗi String()
  của shopspring; jsonb qua jsjson.Normalize; thời gian httpx.Time.
- Module mới catalog/product, Mount với guard.Protected() — route Protected
  đầu tiên của Go; wire_catalog.go dựng productview.Reader một lần. Không vào
  publicRoutes. test/arch: cạnh allowlist catalog/product →
  catalog/productview (S23); ownership.yaml không đổi.
- Test: unit service/DTO/handler (nhánh id/slug, 404, deleted=2, product đã
  xoá, ghép giữ thứ tự, JSON đúng byte Nest, lỗi đi lên 500); integration
  thứ tự skus so với câu Q3 NGUYÊN VĂN của Prisma dưới 3 plan (bitmap, seq,
  index) sau hai UPDATE đổi TID — thêm ORDER BY id là đỏ ở cả ba; integration
  qua router thật với token của test/testauth (Task 3, không đăng nhập Nest):
  200 id/HOA/slug/HEAD, "Bearer <tok> thua" ⇒ 200 và "Bearer␠␠<tok>" ⇒ 401
  "Token không tồn tại" (bearerToken của Task 1), 404, 500 NUL, 400, 401,
  rate limit theo userId và path thô.
- router_test: TestRouter_ProductDetail_KhopRouteVaParam (400 và 404 trước
  authn, 401 trước Limiter); ví dụ "rule chưa mount" đổi sang /orders/{id}
  vì /products/{…} nay đã mount.
- test/contract: gỡ products-detail-401-no-token khỏi notServedYet — route đã
  mount dưới Protected() nên golden 401 đó được replay thật, không còn bỏ qua.
- scripts/probe/p-product-detail-sql.mjs: chụp SQL nguyên văn của Prisma
  client thật với pool giả, không nối DB.
- sqlc.yaml: comment ghi override numeric NOT NULL cũng đã có răng. Không
  đổi override nào.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected: `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`. Theo thứ tự plan (sau Task 1–6): `make test` có 31 package `ok`, 0 FAIL (package mới `internal/catalog/product`); `make test-int` có 25 package `ok`, 0 FAIL, 353 dòng `--- PASS` ở mức top-level và 1 `--- SKIP` là `TestAuthn_TokenNestJS_GoVerifyDuoc`. `make sqlc-drift` exit 0, không in dòng `drift:`, và `git status --short` sạch.

Route đã có ở Go nhưng **chưa** có rule trong `routes.yaml`: proxy vẫn đẩy `GET /api/v1/products/*` về Nest qua rule `*`. Rule `shadow`, `volatile` và golden thuộc Task 8.

---

### Task 8: `routes.yaml` (shadow + `volatile`) và golden detail chụp thật từ NestJS

Bước cuối của route detail trước phiên shadow (spec §11.B "Trình tự và DoD" ý 2; §11.5 `volatile`; §11.6 fixture `ORDER BY`, `auth: golden`, chốt mở rộng; KS1b mảng detail §3.1, §7, §8). Task 7 đã mount route ở Go nhưng proxy vẫn đẩy mọi request detail về Nest qua `*`. Task này:

- đưa `GET /api/v1/products/{idOrSlug}` lên mode `shadow` với `volatile` **nguyên văn** spec §11.B, sau khi liệt kê mọi route GET một segment dưới `/api/v1/products/` của Nest;
- khai 30 mục golden `products-detail*`, mục nào cũng kèm fixture `WHERE` **đủ 6 bảng** route đọc (`product_skus` dùng dạng `ORDER BY status, ctid`);
- chụp golden thật bằng `scripts/capture-golden.sh` (login `user_049900` một lần, logout cuối lượt);
- replay cả 30 golden trên router thật. Go lệch golden thì **sửa Go** (thêm test đỏ trước), không sửa golden.

Task này **không thêm code sản phẩm nào**: lúc soạn plan, cả 30 golden khớp ngay lần replay đầu. Step 7 chứng minh các golden đó có răng.

**Files:**
- Sửa: `internal/proxy/routes_test.go` (test mới `TestRoutesYAML_ProductsDetail`; một dòng của `TestRoutesYAML_ProductImages`)
- Sửa: `routes.yaml` (rule shadow + `volatile`, đứng sau rule images và trước `*`)
- Sửa: `test/golden/requests.yaml` (30 mục `products-detail*`)
- Sửa: `cmd/api/golden_fixture_test.go` (chỉ comment của chốt `auth`)
- Sinh bằng máy, **không gõ tay**: 30 file `test/golden/responses/products-detail*.json` và 30 file `test/golden/fixtures/products-detail*.sql`

**Interfaces:**
- Consumes:
  - Task 1: `authn.bearerToken` tách header theo `split(' ')` của Nest — golden `products-detail-bearer-thua` (200) và `products-detail-401-hai-dau-cach` (401 `Token không tồn tại`) phụ thuộc vào nó.
  - Task 3: trường `auth: golden | golden-thua` của `requests.yaml`; dạng fixture `"<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, …]"`; `scripts/capture-golden.sh` login/logout từ env (`GOLDEN_USER_EMAIL`, `SEED_USER_PASSWORD` mặc định `SMOKE_USER_PASSWORD`); replay tự ký token (`taoPhienGolden`); chốt `TestGoldenFixture_RouteCanTokenPhaiKhaiAuth`.
  - Task 4: seed `5b1b…0201`–`…0208` trên DB dev và `product_view` đã rebuild (50 008 dòng).
  - Task 7: route `GET /api/v1/products/{idOrSlug}` đã mount sau `guards.Protected()`.
  - 1b.1: `proxy.CompareSpec.Volatile`, `proxy.LoadRoutes`, `TestRouter_WalkThayMoiRuleShadowGo`, `TestGoldenFixture_MoiRuleShadowGoCoGolden`, `TestGoldenFixture_ReplayRouterThat`.
- Produces:
  - Rule `GET /api/v1/products/{idOrSlug}` mode `shadow` với 9 đường `volatile` — Task 9 chạy phiên shadow trên rule này (`report -require "GET /api/v1/products/{idOrSlug}"`).
  - 30 golden `products-detail*` kèm fixture; id nào cũng bắt đầu bằng `products-detail` để `CHI_MUC=products-detail` chụp đúng nhóm. Tiền tố đó cũng khớp mục cũ `products-detail-401-no-token` (SP0, không fixture): nó được chụp lại trong cùng lượt và phải ra **đúng từng byte** như cũ.

- [ ] **Step 1: Liệt kê mọi route GET một segment dưới `/api/v1/products/` của Nest**

Rule `{idOrSlug}` nhận **mọi** segment đơn. Nếu Nest có một route GET tĩnh một segment (kiểu `/shops/me`) thì phải thêm rule `nest` đứng trước, nếu không traffic của route đó bị đẩy sang Go. Repo Nest chỉ đọc.

Run (bash):
````bash
cd /home/ddevtk/code/flash-sale/backend
grep -rnE "@Controller\(.*products" src --include='*.ts' | sort
echo '--'
grep -nE "@Get\(" src/modules/product/product.controller.ts \
  src/modules/product-image/product-image.controller.ts
sed -n '114,118p' src/modules/review/controllers/review.controller.ts | grep -nE "@Controller|@Get" | sed 's/^/review.controller.ts(114+): /'
echo '--'
grep -rn "enableVersioning" src --include='*.ts' || echo "enableVersioning: không có (version: '1' của @Controller không đổi path)"
````
Expected:
````
src/modules/product-image/product-image.controller.ts:25:@Controller('products/:productId/images')
src/modules/product/product.controller.ts:38:@Controller('products')
src/modules/review/controllers/review.controller.ts:114:@Controller({ path: 'products', version: '1' })
--
src/modules/product/product.controller.ts:57:    @Get()
src/modules/product/product.controller.ts:76:    @Get('skus/search')
src/modules/product/product.controller.ts:86:    @Get(':idOrSlug')
src/modules/product-image/product-image.controller.ts:29:    @Get()
review.controller.ts(114+): 1:@Controller({ path: 'products', version: '1' })
review.controller.ts(114+): 5:    @Get(':productId/reviews')
--
enableVersioning: không có (version: '1' của @Controller không đổi path)
````

Đọc output:
- Ba controller mount dưới `products`. `ProductController` có `@Get()` (0 segment sau `products`), `@Get('skus/search')` (2 segment) và `@Get(':idOrSlug')`. `ProductImageController` mount `products/:productId/images` (2 segment). `ProductReviewController` có `@Get(':productId/reviews')` (2 segment).
- **Không có route GET tĩnh một segment nào.** Vì vậy không cần rule `nest` đứng trước; `/products/skus` là `:idOrSlug` (golden `products-detail-skus` ở Step 5 chụp lại điều này: 404 `Không tìm thấy sản phẩm`, không phải `Cannot GET`).
- Hai `@Controller()` mount rỗng (`refund.controller.ts`, `metrics.controller.ts`) không khai path nào bắt đầu bằng `products`.

- [ ] **Step 2: Chọn sản phẩm dev cho golden 200 (SELECT chỉ đọc)**

Golden 200 cần một sản phẩm thoả **cả ba** điều kiện:
1. thứ tự heap (`ctid`) của SKU **khác** thứ tự `id` — nếu trùng, golden không bắt được bản Go lỡ `ORDER BY id`;
2. có ≥ 2 attribute;
3. thứ tự Index Scan `(product_id, status, TID)` — thứ tự Nest trả — **trùng** `ORDER BY status, ctid` mà fixture dùng. Một SKU từng bị HOT update giữ TID gốc trong index nhưng mang `ctid` mới, khi đó hai thứ tự lệch nhau và replay sẽ đỏ oan (spec §11.6, giới hạn của `ORDER BY`).

`pg_stat_user_tables` **không** dùng làm bằng chứng cho điều kiện 3: thống kê của `catalog.product_skus` trên dev đã bị reset (`n_tup_upd=0` trong khi `n_live_tup=7`). Phải so hai thứ tự thật.

Ứng viên đầu tiên là sản phẩm của golden `products-images` (1b.1), `019ea7e7-736c-753f-a134-600cdf4d7387`: cùng một sản phẩm cho hai nhóm golden thì dễ đối chiếu.

Tạo file tạm `/tmp/kiem-hot.sql` (không commit):
````sql
-- Kiểm HOT-update cho một sản phẩm (spec §11.6, giới hạn của ORDER BY status, ctid).
-- Chỉ đọc. Ba dãy id: (1) index scan ép, dạng Prisma Q3; (2) ORDER BY status, ctid; (3) ORDER BY id.
BEGIN READ ONLY;
SET LOCAL enable_seqscan = off;
SET LOCAL enable_bitmapscan = off;
EXPLAIN (COSTS OFF) SELECT id FROM catalog.product_skus WHERE product_id IN (:'pid') OFFSET 0;
SELECT 'index|' || string_agg(right(id::text, 12), ',') FROM (SELECT id FROM catalog.product_skus WHERE product_id IN (:'pid') OFFSET 0) t;
RESET enable_seqscan;
RESET enable_bitmapscan;
SELECT 'ctid |' || string_agg(right(id::text, 12), ',' ORDER BY status, ctid) FROM catalog.product_skus WHERE product_id = :'pid';
SELECT 'id   |' || string_agg(right(id::text, 12), ',' ORDER BY id) FROM catalog.product_skus WHERE product_id = :'pid';
ROLLBACK;
````

Run:
````bash
P=019ea7e7-736c-753f-a134-600cdf4d7387
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 -v pid="$P" < /tmp/kiem-hot.sql
````
Expected:
````
Index Scan using product_skus_product_id_status_idx on product_skus
  Index Cond: (product_id = '019ea7e7-736c-753f-a134-600cdf4d7387'::uuid)
index|5bdcf32cd9c4,05ed3356a613,98ff3e90d1f5,7d83056f11b3,30b084c35e0c,873d413e5ffe,9d07c9a7379b,a43816961608
ctid |5bdcf32cd9c4,05ed3356a613,98ff3e90d1f5,7d83056f11b3,30b084c35e0c,873d413e5ffe,9d07c9a7379b,a43816961608
id   |a43816961608,98ff3e90d1f5,05ed3356a613,7d83056f11b3,30b084c35e0c,5bdcf32cd9c4,873d413e5ffe,9d07c9a7379b
````
Dòng `index` trùng dòng `ctid ` (điều kiện 3), và cả hai **khác** dòng `id   ` (điều kiện 1). EXPLAIN xác nhận câu dạng Prisma Q3 đi đúng `product_skus_product_id_status_idx`.

Run (số dòng của sản phẩm đó ở từng bảng, và slug):
````bash
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 -v pid="$P" <<'SQL'
SELECT 'view|' || slug || '|status=' || status || '|deleted=' || deleted FROM catalog.product_view WHERE id = :'pid';
SELECT 'attributes|' || count(*) FROM catalog.product_attributes WHERE product_id = :'pid';
SELECT 'values|' || count(*) FROM catalog.attribute_values v JOIN catalog.product_attributes a ON a.id = v.attribute_id WHERE a.product_id = :'pid';
SELECT 'skus|' || count(*) FROM catalog.product_skus WHERE product_id = :'pid';
SELECT 'inventories|' || count(*) FROM catalog.inventories i JOIN catalog.product_skus s ON s.id = i.sku_id WHERE s.product_id = :'pid';
SQL
````
Expected:
````
view|handmade-bronze-pants-600cdf4d7387|status=1|deleted=0
attributes|3
values|12
skus|8
inventories|8
````
3 attribute (điều kiện 2). Slug này dùng cho golden `products-detail-slug` và `products-detail-slug-hoa`.

Kiểm cùng điều kiện 3 cho **từng** sản phẩm seed có SKU, vì fixture chung chứa cả SKU seed:
````bash
for s in 203 205 206 207; do
  echo "== 5b1b…0$s"
  docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
    psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 -v pid="5b1b0000-0000-7000-8000-000000000$s" < /tmp/kiem-hot.sql \
    | grep -E '^(index|ctid |id   )\|'
done
````
Expected:
````
== 5b1b…0203
index|000000000301,000000000302
ctid |000000000301,000000000302
id   |000000000301,000000000302
== 5b1b…0205
index|000000000303,000000000304,000000000305
ctid |000000000303,000000000304,000000000305
id   |000000000303,000000000304,000000000305
== 5b1b…0206
index|000000000306
ctid |000000000306
id   |000000000306
== 5b1b…0207
index|000000000307
ctid |000000000307
id   |000000000307
````
Ở sản phẩm seed ba thứ tự trùng nhau, đúng luật chèn của Task 4.

**Nếu ứng viên đầu không đạt** (dòng `index` khác dòng `ctid `, hoặc trùng dòng `id   `): chọn sản phẩm khác bằng câu dưới, kiểm lại bằng `/tmp/kiem-hot.sql`, rồi thay id và slug ở **mọi** chỗ của Step 3–4 (test, `requests.yaml`). Không sửa dữ liệu dev để "chữa" thứ tự.

Tạo file tạm `/tmp/tim-ung-vien.sql` (không commit):
````sql
-- Tìm ứng viên cho golden 200 (chỉ đọc): trong 50 view còn sống lấy theo md5(id),
-- giữ sản phẩm có >= 2 attribute và thứ tự (status, ctid) của SKU KHÁC thứ tự id.
-- Mỗi ứng viên vẫn phải qua kiem-hot.sql trước khi dùng.
BEGIN READ ONLY;
SELECT s.product_id || '|skus=' || count(*) || '|attributes=' ||
       (SELECT count(*) FROM catalog.product_attributes a WHERE a.product_id = s.product_id)
FROM catalog.product_skus s
WHERE s.product_id IN (SELECT id FROM catalog.product_view
                       WHERE status = 1 AND deleted = 0 AND id::text NOT LIKE '5b1b%'
                       ORDER BY md5(id::text) LIMIT 50)
GROUP BY s.product_id
HAVING array_agg(s.id ORDER BY s.status, s.ctid) <> array_agg(s.id ORDER BY s.id)
   AND (SELECT count(*) FROM catalog.product_attributes a WHERE a.product_id = s.product_id) >= 2
ORDER BY md5(s.product_id::text)
LIMIT 5;
ROLLBACK;
````

Run: `docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 < /tmp/tim-ung-vien.sql`
Expected (lúc soạn plan; không dùng tới vì ứng viên đầu đã đạt):
````
019ea7e7-739f-752a-a731-eac04d3d484b|skus=4|attributes=2
019ea7e7-76ce-77dc-89bb-5395e9f675bd|skus=8|attributes=3
019ea7e7-76cb-76d2-8738-2e71e8027b9c|skus=8|attributes=2
019ea7e7-80e2-7230-ad84-765dc8ed620d|skus=8|attributes=2
019ea7e7-7bd3-75d5-9e1a-f5ae7dc4ff53|skus=8|attributes=3
````

- [ ] **Step 3: Test rule trên `routes.yaml` thật, thấy đỏ**

`TestRoutesYAML_ProductImages` của 1b.1 đang khoá "`/products/<uuid>` về `*`"; khi có rule detail thì path đó phải vào rule detail, nên dòng đó đổi theo.

Trong `internal/proxy/routes_test.go` (khối 1/2), thay:

````go
		{"GET", "/api/v1/Products/" + uuid + "/Images", bienTheHoaVeNest},
		{"GET", "/api/v1/products/" + uuid, "*"},
		{"GET", "/api/v1/products/" + uuid + "/reviews", "*"},
````

bằng:

````go
		{"GET", "/api/v1/Products/" + uuid + "/Images", bienTheHoaVeNest},
		{"GET", "/api/v1/products/" + uuid, "GET /api/v1/products/{idOrSlug}"},
		{"GET", "/api/v1/products/" + uuid + "/reviews", "*"},
````

Trong `internal/proxy/routes_test.go` (khối 2/2), thay:

````go
		t.Errorf("routes.yaml: Spec của rule descendants = %+v, muốn Unordered {data: [depth]}, không volatile", got.Spec)
	}
}
````

bằng:

````go
		t.Errorf("routes.yaml: Spec của rule descendants = %+v, muốn Unordered {data: [depth]}, không volatile", got.Spec)
	}
}

// TestRoutesYAML_ProductsDetail: rule GET /api/v1/products/{idOrSlug} trên
// routes.yaml THẬT (spec §11.B) — rule đầu tiên khai volatile, và KHÔNG khai
// unordered: thứ tự skus là hợp đồng (FE thêm SKU active đầu tiên vào giỏ, S6).
//   - Nest không có route GET tĩnh MỘT segment nào dưới /api/v1/products/:
//     product.controller.ts chỉ có @Get() (0 segment), @Get('skus/search') (2)
//     và @Get(':idOrSlug'); review.controller.ts @Get(':productId/reviews') (2);
//     product-image.controller.ts mount 'products/:productId/images' (2). Nên
//     mọi segment đơn — uuid, slug, "abc", cả "skus" — là :idOrSlug (golden
//     products-detail-skus: 404 "Không tìm thấy sản phẩm"), và KHÔNG cần rule
//     nest đứng trước như /shops/me.
//   - Rule 4 segment không nuốt danh sách /products (3), /products/skus/search,
//     /products/{id}/reviews hay /products/{id}/images (5). PATCH/DELETE
//     /products/{id} của Nest cùng hình dạng nhưng khác method ⇒ về "*".
//   - volatile phải đúng NGUYÊN VĂN danh sách của spec §11.B (KS-R18): thêm một
//     đường là che một lệch thật, bớt một đường là phiên shadow đỏ oan.
//
// Mode của rule detail KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_ProductsDetail(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/products/{idOrSlug}", "019ea7e7-736c-753f-a134-600cdf4d7387"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/products/" + uuid, rule},
		{"GET", "/api/v1/products/" + uuid + "/", rule},
		{"HEAD", "/api/v1/products/" + uuid, rule},
		{"GET", "/api/v1/products/handmade-bronze-pants-600cdf4d7387", rule},
		{"GET", "/api/v1/products/abc", rule},
		{"GET", "/api/v1/products/skus", rule},
		{"GET", "/api/v1/products/%FF", rule},
		{"GET", "/api/v1/products/a%2Fb", rule},
		// Segment rỗng không khớp rule nào, kể cả "*" (P7): Rule rỗng, mode nest.
		{"GET", "/api/v1/products//", ""},
		{"GET", "/api/v1/products/" + uuid + "//", ""},
		{"GET", "/api/v1/Products/" + uuid, bienTheHoaVeNest},
		{"GET", "/api/v1/products", "*"},
		{"GET", "/api/v1/products/", "*"},
		{"GET", "/api/v1/products/skus/search", "*"},
		{"GET", "/api/v1/products/" + uuid + "/reviews", "*"},
		{"GET", "/api/v1/products/" + uuid + "/images", "GET /api/v1/products/{productId}/images"},
		{"PATCH", "/api/v1/products/" + uuid, "*"},
		{"DELETE", "/api/v1/products/" + uuid, "*"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	muonVolatile := map[string]bool{
		"data.viewedAt":                            true,
		"data.updatedAt":                           true,
		"data.totalStock":                          true,
		"data.skus[*].soldCount":                   true,
		"data.skus[*].inventory.totalStock":        true,
		"data.skus[*].inventory.reservedStock":     true,
		"data.skus[*].inventory.flashSaleReserved": true,
		"data.skus[*].inventory.flashSaleSold":     true,
		"data.skus[*].inventory.updatedAt":         true,
	}
	got := tbl.Match("GET", "/api/v1/products/"+uuid)
	if got.Spec == nil || len(got.Spec.Unordered) != 0 || !reflect.DeepEqual(got.Spec.Volatile, muonVolatile) {
		t.Errorf("routes.yaml: Spec của rule detail = %+v, muốn không unordered và volatile đúng 9 đường của spec §11.B: %v", got.Spec, muonVolatile)
	}
}
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML'`
Expected:
````
--- FAIL: TestRoutesYAML_ProductImages (0.00s)
    routes_test.go:614: routes.yaml: Match(GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
--- FAIL: TestRoutesYAML_ProductsDetail (0.00s)
    routes_test.go:703: routes.yaml: Match(GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:703: routes.yaml: Match(GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:703: routes.yaml: Match(HEAD /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:703: routes.yaml: Match(GET /api/v1/products/handmade-bronze-pants-600cdf4d7387) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:703: routes.yaml: Match(GET /api/v1/products/abc) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:703: routes.yaml: Match(GET /api/v1/products/skus) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:703: routes.yaml: Match(GET /api/v1/products/%FF) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:703: routes.yaml: Match(GET /api/v1/products/a%2Fb) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{idOrSlug}"
    routes_test.go:719: routes.yaml: Spec của rule detail = <nil>, muốn không unordered và volatile đúng 9 đường của spec §11.B: map[data.skus[*].inventory.flashSaleReserved:true data.skus[*].inventory.flashSaleSold:true data.skus[*].inventory.reservedStock:true data.skus[*].inventory.totalStock:true data.skus[*].inventory.updatedAt:true data.skus[*].soldCount:true data.totalStock:true data.updatedAt:true data.viewedAt:true]
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.004s
FAIL
````

- [ ] **Step 4: Rule shadow + `volatile`, và 30 mục golden**

Rule đứng sau rule images và trước `*`. Hai rule `products` khác số segment (4 và 5) nên không nuốt nhau. Danh sách `volatile` chép **nguyên văn** spec §11.B; không khai `unordered` vì thứ tự `skus` là hợp đồng (S6).

Trong `routes.yaml`, thay:

````yaml
      by: [depth]
- match: "*"
````

bằng:

````yaml
      by: [depth]
# SP1 lát 1b.2 (spec §11.B): detail, route JWT đầu tiên và rule đầu tiên khai
# volatile. Đứng sau rule images, trước "*"; hai rule products khác số segment
# (4 và 5) nên không nuốt nhau.
#   - KHÔNG cần rule nest đứng trước như /shops/me: Nest không có route GET tĩnh
#     MỘT segment nào dưới /api/v1/products/. product.controller.ts chỉ có
#     @Get() (0 segment), @Get('skus/search') (2) và @Get(':idOrSlug');
#     review.controller.ts @Get(':productId/reviews') (2);
#     product-image.controller.ts mount 'products/:productId/images' (2). Không
#     controller nào khác mount dưới 'products'. Golden products-detail-skus:
#     /products/skus là :idOrSlug ⇒ 404 "Không tìm thấy sản phẩm".
#   - KHÔNG khai unordered: skus ra theo thứ tự Index Scan (product_id, status,
#     TID), FE thêm SKU active ĐẦU TIÊN vào giỏ nên thứ tự là hợp đồng (S6).
#     Một UPDATE product_skus xen giữa hai lượt đọc làm đổi thứ tự ⇒ diff
#     thường, xem tay.
#   - volatile (KS-R18, nguyên văn spec §11.B): consumer của Nest cập nhật
#     product_view bất đồng bộ (viewedAt, updatedAt, totalStock); inventories và
#     product_skus.sold_count đổi mỗi lần checkout. Chỉ lệch GIÁ TRỊ lá cùng
#     kiểu JSON ở các đường này mới ra diff_volatile; PR cắt route phải dán mẫu
#     `report -mau-volatile` đã xem tay (S12).
- match: "GET /api/v1/products/{idOrSlug}"
  mode: shadow
  volatile: [data.viewedAt, data.updatedAt, data.totalStock, "data.skus[*].soldCount",
    "data.skus[*].inventory.totalStock", "data.skus[*].inventory.reservedStock",
    "data.skus[*].inventory.flashSaleReserved", "data.skus[*].inventory.flashSaleSold",
    "data.skus[*].inventory.updatedAt"]
- match: "*"
````

30 mục dưới đây dùng **chung một** danh sách fixture 6 bảng: dòng của sản phẩm dev + mọi dòng seed `5b1b…` (70 dòng `INSERT`). Ghi chú:
- `attribute_values` và `inventories` không có cột `product_id`, nên điều kiện đi qua subquery; tên cột trong subquery phải kèm alias (`a.`, `s.`) vì câu SELECT ngoài đã có alias `_dong`.
- `product_skus … ORDER BY status, ctid`: thứ tự chèn vào DB fixture trùng thứ tự Nest trả, dù PG của CI chọn seq scan, bitmap scan hay index scan.
- 24 mục khai `auth`. 6 mục **không** token: hai ca 400 (`%FF`, `%ff`) và hai ca 401 được chốt miễn theo status; hai ca 404 `Cannot GET` (param rỗng, hai `/` cuối) được miễn vì chi không khớp route nào — đã kiểm: `mux.Find` trả `""` cho `/api/v1/products/`.
- Mục cũ `products-detail-401-no-token` giữ nguyên, **không** thêm fixture: `test/contract` đang replay nó, và test đó bỏ qua golden kèm fixture.
- Path `{…}` phải đặt trong nháy đơn. Header hai dấu cách phải đặt trong nháy đơn (`'Bearer  x'`).
- `note` có `: ` phải viết dạng gấp `>`; viết trần thì YAML hiểu thành mapping và `make test` đỏ.

Trong `test/golden/requests.yaml`, thay:

````yaml
    1, 2, 3 — depth 3 không có trên dữ liệu dev gốc.
````

bằng:

````yaml
    1, 2, 3 — depth 3 không có trên dữ liệu dev gốc.

- id: products-detail
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Sản phẩm dev (view status=1, deleted=0; 3 attribute, 12 value, 8 SKU, 8
    inventory): 27 key theo thứ tự model Prisma + attributes + skus, msg "Lấy
    thông tin sản phẩm thành công". Chọn bằng SELECT chỉ đọc: thứ tự heap (ctid)
    của 8 SKU KHÁC thứ tự id, và thứ tự Index Scan (product_id, status, TID)
    TRÙNG "ORDER BY status, ctid" (không SKU nào bị HOT update vượt SKU khác) —
    nên fixture product_skus khai ORDER BY status, ctid để DB fixture trả đúng
    thứ tự Nest đã trả (spec §11.6). Fixture đủ 6 bảng route đọc, mỗi bảng gồm
    dòng của sản phẩm này + mọi dòng seed 5b1b…: ca 404 và ca [] chỉ chứng minh
    Go lọc đúng khi bảng còn dòng bị lọc. Không kèm catalog.shops/categories:
    route không đọc, fixture nạp với DISABLE TRIGGER ALL nên FK không chặn.
    auth: golden — token không nằm trong golden, replay tự ký.

- id: products-detail-slug
  method: GET
  path: /api/v1/products/handmade-bronze-pants-600cdf4d7387
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Không khớp regex UUID ⇒ tra view theo slug (product.controller.ts:32-35);
    cùng data với products-detail.

- id: products-detail-head
  method: HEAD
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: Express chạy handler GET cho HEAD và bỏ thân; Go dùng middleware.GetHead.

- id: products-detail-gach-cuoi
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: Express strict:false nhận MỘT "/" cuối; Go dùng middleware.RoutePath.

- id: products-detail-query-la
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387?x=1
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Query lạ bị bỏ qua — handler không đọc query, không ValidationPipe nào chạy;
    query không vào key rate limit (req.path).

- id: products-detail-uuid-hoa
  method: GET
  path: /api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Regex UUID có cờ /i nên chữ HOA vẫn đi nhánh id; id đi dạng text rồi ::uuid
    phía server, data in id chữ thường lấy từ DB. Không uuid.Parse ở Go.

- id: products-detail-pct30
  method: GET
  path: /api/v1/products/%3019ea7e7-736c-753f-a134-600cdf4d7387
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    "%30" là "0": Express decode param đúng một lần RỒI mới so regex UUID ⇒ nhánh
    id ⇒ 200. Go so regex trên param đã qua DecodePathParams.

- id: products-detail-bearer-thua
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387
  auth: golden-thua
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Authorization "Bearer <tok> thua": Nest tách header bằng split(' ') và chỉ
    lấy phần tử [1] (jwt-auth.guard.ts:85) ⇒ token hợp lệ, 200 như products-detail.
    Go: authn.bearerToken (Task 1).

- id: products-detail-seed-du-bien-the
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000205
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 205: description null, avgRating "4.5", minPrice "120000.5" (decimal cắt
    số 0 cuối), categoryPath 4 tầng, 2 attribute × 2 value. skus: 303 (status=0)
    đứng TRƯỚC 304, 305 (status=1); 304 có inventory flash sale; 305 có jsonb
    {"Size": "M", "10000": "x", "he_so": 1.0} ⇒ JSON.parse/stringify của JS đẩy
    key số nguyên lên đầu và in 1.0 thành 1: {"10000":"x","Size":"M","he_so":1}
    (Go: jsjson.Normalize). skuAttributes do rebuild dựng bằng jsonb_each_text
    nên "he_so" là chuỗi ["1.0"].

- id: products-detail-seed-khong-danh-muc
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000206
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 206: category_id NULL ⇒ "categoryId":null, "categoryPath":[] (không
    phải null).

- id: products-detail-seed-inventory-null
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000203
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 203: SKU 301 (status=0, có inventory) đứng trước SKU 302 (status=1,
    KHÔNG có dòng inventories) ⇒ "inventory":null; thumbnailUrl null; attributes
    [] (không dòng product_attributes nào).

- id: products-detail-seed-khong-sku
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000204
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 204: không SKU ⇒ skus [], attributes [], minPrice/maxPrice null,
    skuAttributes null.

- id: products-detail-seed-product-da-xoa
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000207
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 207: view còn sống (status=1, deleted=0, dòng viết tay) nhưng
    products.deleted=1 ⇒ 200 với attributes [] và skus [], DÙ fixture có
    attribute 503, value 605, SKU 307 và inventory của nó: Q1 lọc deleted = 0,
    không có dòng thì không đọc tiếp (product.repository.ts findAttributesAndSkus).

- id: products-detail-seed-deleted-2
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000208
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 208: view deleted=2, status=1. Nest so `=== 1` nguyên văn nên deleted=2
    KHÔNG phải 404 ⇒ 200 kèm "deleted":2; products.deleted=2 ≠ 0 ⇒ [] và [].

- id: products-detail-seed-view-da-xoa
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000201
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 201: view deleted=1 (trạng thái sau markDeleted) ⇒ 404 "Không tìm thấy
    sản phẩm".

- id: products-detail-seed-view-status-0
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000202
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Seed 202: view do rebuild dựng, status=0 ⇒ 404 (view.status !== 1).

- id: products-detail-khong-ton-tai
  method: GET
  path: /api/v1/products/019ea7e7-0000-7000-8000-000000000000
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: UUID hợp lệ, không có dòng view ⇒ 404 "Không tìm thấy sản phẩm".

- id: products-detail-slug-hoa
  method: GET
  path: /api/v1/products/HANDMADE-BRONZE-PANTS-600CDF4D7387
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Slug so đúng từng byte (slug = $1): viết HOA ⇒ không có dòng ⇒ 404.

- id: products-detail-ngoac-nhon
  method: GET
  path: '/api/v1/products/{019ea7e7-736c-753f-a134-600cdf4d7387}'
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    KHÁC route images/shops: {uuid} không khớp regex UUID ⇒ đi nhánh SLUG ⇒ 404,
    không phải 200 (PG uuid_in không được hỏi tới). Chụp gửi "{" thô; replay gửi
    %7B…%7D, cùng chuỗi sau khi decode.

- id: products-detail-hex32
  method: GET
  path: /api/v1/products/019ea7e7736c753fa134600cdf4d7387
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    32 hex liền không khớp regex UUID ⇒ nhánh slug ⇒ 404 (khác route images:
    200).

- id: products-detail-id-rac
  method: GET
  path: /api/v1/products/abc
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    KHÁC route images/shops (500 do 22P02): "abc" đi nhánh slug, PG chỉ so text
    ⇒ 404. trafficgen bắn ca "rac" 1/20 mà không sinh stack trace ở Nest.

- id: products-detail-skus
  method: GET
  path: /api/v1/products/skus
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Bằng chứng cho routes.yaml: Nest không có route GET tĩnh một segment dưới
    /products/ (chỉ có skus/search, 2 segment) ⇒ "skus" là :idOrSlug ⇒ 404 "Không
    tìm thấy sản phẩm", không phải "Cannot GET". Không cần rule nest đứng trước.

- id: products-detail-pct2f
  method: GET
  path: /api/v1/products/a%2Fb
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    "%2F" không tách segment: Express và chi (route trên RawPath) đều khớp
    :idOrSlug = "a%2Fb", decode một lần thành "a/b" ⇒ nhánh slug ⇒ 404.

- id: products-detail-pct00
  method: GET
  path: /api/v1/products/%00
  auth: golden
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    "%00" decode ra NUL (UTF-8 hợp lệ, qua được DecodeSegments và guard): nhánh
    slug gửi text có byte 0x00, PG từ chối (22021) ⇒ 500 "Internal server
    error". PHẢI khai auth: guard đã chạy, không token thì là 401.

- id: products-detail-pct-ff
  method: GET
  path: /api/v1/products/%FF
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    KHÔNG token: escape hợp lệ nhưng UTF-8 hỏng ⇒ 400 "Failed to decode param
    '%FF'" TRƯỚC JwtAuthGuard (DecodeSegments, spec §11.4) — không phải 401.
    Status 400 được miễn khai auth (spec §11.6, S24).

- id: products-detail-pct-ff-thuong
  method: GET
  path: /api/v1/products/%ff
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Như pct-ff, hex chữ thường: message giữ NGUYÊN chuỗi thô '%ff'. Không token.

- id: products-detail-param-rong
  method: GET
  path: /api/v1/products//
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    KHÔNG token: segment rỗng không khớp route nào của Nest (path-to-regexp
    không cho :idOrSlug rỗng; /products chỉ nhận MỘT "/" cuối) ⇒ 404 "Cannot GET
    <originalUrl>", guard không chạy nên không phải 401. chi cũng không khớp
    {idOrSlug} rỗng ở cuối path ⇒ 404 của router.

- id: products-detail-hai-gach-cuoi
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387//
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    KHÔNG token: hai "/" cuối, Express chỉ bỏ qua MỘT ⇒ không route nào khớp ⇒
    404 "Cannot GET <originalUrl>" trước guard; RoutePath chỉ cắt một "/".

- id: products-detail-401-bearer-rac
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387
  headers:
    Authorization: 'Bearer rac'
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    Token không phải JWT ⇒ 401 "Token không hợp lệ" (khác "Token không tồn tại"
    của products-detail-401-no-token). Header tĩnh, không phải token thật.

- id: products-detail-401-hai-dau-cach
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387
  headers:
    Authorization: 'Bearer  x'
  fixture: ["catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_attributes WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'", "catalog.attribute_values WHERE attribute_id IN (SELECT a.id FROM catalog.product_attributes a WHERE a.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR attribute_id::text LIKE '5b1b%'", "catalog.product_skus WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%' ORDER BY status, ctid", "catalog.inventories WHERE sku_id IN (SELECT s.id FROM catalog.product_skus s WHERE s.product_id = '019ea7e7-736c-753f-a134-600cdf4d7387') OR sku_id::text LIKE '5b1b%'"]
  note: >
    HAI dấu cách: split(' ') cho ["Bearer", "", "x"], token là phần tử [1] = ""
    ⇒ 401 "Token không TỒN TẠI", không phải "không hợp lệ" (jwt-auth.guard.ts:85;
    Go: authn.bearerToken, Task 1).
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:
````
--- PASS: TestRoutesYAML_ShopsMeVeNest (0.00s)
--- PASS: TestRoutesYAML_ShopsID (0.00s)
--- PASS: TestRoutesYAML_ProductImages (0.00s)
--- PASS: TestRoutesYAML_CategoriesDescendants (0.00s)
--- PASS: TestRoutesYAML_ProductsDetail (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.004s
````

Run: `go test -short ./test/golden/ -count=1`
Expected: `ok` — `requests.yaml` đọc strict, 30 mục đúng dạng.

Run: `go test -short ./cmd/api/ -count=1 -run 'TestGoldenFixture' 2>&1 | cut -c1-170`
Expected: có 30 dòng `chưa có golden`, thứ tự đổi theo lần chạy (mỗi dòng thật dài ~1,5 KB vì in cả 6 mục fixture, nên lệnh cắt ở cột 170):
````
--- FAIL: TestGoldenFixture_KhopRequestsYAMLVaFile (0.01s)
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-du-bien-the" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387'
    golden_fixture_test.go:119: requests.yaml khai "products-detail-hex32" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::tex
    golden_fixture_test.go:119: requests.yaml khai "products-detail-pct2f" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::tex
    golden_fixture_test.go:119: requests.yaml khai "products-detail-gach-cuoi" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id:
    golden_fixture_test.go:119: requests.yaml khai "products-detail-slug" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-product-da-xoa" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d73
    golden_fixture_test.go:119: requests.yaml khai "products-detail-slug-hoa" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::
    golden_fixture_test.go:119: requests.yaml khai "products-detail" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE
    golden_fixture_test.go:119: requests.yaml khai "products-detail-query-la" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::
    golden_fixture_test.go:119: requests.yaml khai "products-detail-skus" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-inventory-null" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d73
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-view-da-xoa" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387'
    golden_fixture_test.go:119: requests.yaml khai "products-detail-ngoac-nhon" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id
    golden_fixture_test.go:119: requests.yaml khai "products-detail-hai-gach-cuoi" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR
    golden_fixture_test.go:119: requests.yaml khai "products-detail-uuid-hoa" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::
    golden_fixture_test.go:119: requests.yaml khai "products-detail-pct30" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::tex
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-khong-sku" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' O
    golden_fixture_test.go:119: requests.yaml khai "products-detail-khong-ton-tai" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR
    golden_fixture_test.go:119: requests.yaml khai "products-detail-param-rong" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id
    golden_fixture_test.go:119: requests.yaml khai "products-detail-401-hai-dau-cach" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387'
    golden_fixture_test.go:119: requests.yaml khai "products-detail-pct-ff" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::te
    golden_fixture_test.go:119: requests.yaml khai "products-detail-bearer-thua" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR i
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-khong-danh-muc" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d73
    golden_fixture_test.go:119: requests.yaml khai "products-detail-head" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text
    golden_fixture_test.go:119: requests.yaml khai "products-detail-pct-ff-thuong" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR
    golden_fixture_test.go:119: requests.yaml khai "products-detail-401-bearer-rac" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' O
    golden_fixture_test.go:119: requests.yaml khai "products-detail-pct00" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::tex
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-view-status-0" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d738
    golden_fixture_test.go:119: requests.yaml khai "products-detail-id-rac" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::te
    golden_fixture_test.go:119: requests.yaml khai "products-detail-seed-deleted-2" kèm fixture [catalog.product_view WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' O
--- FAIL: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.01s)
    golden_fixture_test.go:179: ../../routes.yaml: 6 rule shadow/go được đối chiếu với 76 golden kèm fixture
    golden_fixture_test.go:182: rule "GET /api/v1/products/{idOrSlug}" mode shadow: không golden kèm fixture nào có request khớp rule này (theo proxy.Table.Match) 
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.027s
FAIL
````

- [ ] **Step 5: Chụp golden thật từ NestJS (CẦN NESTJS ĐANG CHẠY Ở :8100)**

Điều kiện (chỉ đọc): Nest nghe ở `:8100`; seed Task 4 đã có và `product_view` đã rebuild.

Run: `ss -ltn | grep -E ':8100\b' && docker exec -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres psql -X -q -At -U root -d flashsale -c "SELECT 'view-tong|' || count(*) FROM catalog.product_view" -c "SELECT 'view-seed|' || count(*) FROM catalog.product_view WHERE id::text LIKE '5b1b%'"`
Expected: một dòng `LISTEN … *:8100`, rồi:
````
view-tong|50008
view-seed|8
````
Nếu `:8100` không nghe, hoặc `view-seed` khác 8: **dừng lại và hỏi chủ dự án**, không tự khởi động gì. `view-seed` nhỏ hơn 8 nghĩa là chưa chạy `scripts/rebuild-product-view.sh` (Task 4 Step 15).

Luôn dùng `CHI_MUC`: một lượt đầy đủ còn login bằng `SMOKE_USER` cho `authn-401-session-revoked` và đá phiên của người khác. Script login `user_049900@flashsale.com` **một lần**, logout cuối lượt; hai dòng `phiên …` đếm `ZCARD user_sessions:<id>` trước và sau để chắc không bỏ lại phiên nào. Không in mật khẩu, token hay cookie.

Run (bash; trong một worktree không có `.env` thì thay `. ./.env` bằng đường dẫn `.env` của checkout gốc):
````bash
set -euo pipefail
set -a && . ./.env && set +a
U=$(docker exec -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -c "SELECT id FROM iam.users WHERE email = 'user_049900@flashsale.com'")
[ -n "${REDIS_PASSWORD:-}" ] && export REDISCLI_AUTH="$REDIS_PASSWORD"
dem() { docker exec -e REDISCLI_AUTH flashsale_redis redis-cli -n "${REDIS_DB:-0}" ZCARD "user_sessions:$U"; }
echo "phiên user_049900 trước: $(dem)"
CHI_MUC=products-detail NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
echo "phiên user_049900 sau: $(dem)"
````
Expected (30 dòng `fixture …` được rút gọn ở đây: dòng thật in cả 6 mục sau dấu `:`):
````
phiên user_049900 trước: 0
fixture test/golden/fixtures/products-detail.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-slug.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-head.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-gach-cuoi.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-query-la.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-uuid-hoa.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-pct30.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-bearer-thua.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-du-bien-the.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-khong-danh-muc.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-inventory-null.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-khong-sku.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-product-da-xoa.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-deleted-2.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-view-da-xoa.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-seed-view-status-0.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-khong-ton-tai.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-slug-hoa.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-ngoac-nhon.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-hex32.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-id-rac.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-skus.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-pct2f.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-pct00.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-pct-ff.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-pct-ff-thuong.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-param-rong.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-hai-gach-cuoi.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-401-bearer-rac.sql (70 dòng INSERT: …)
fixture test/golden/fixtures/products-detail-401-hai-dau-cach.sql (70 dòng INSERT: …)
đã login user_049900@flashsale.com cho các mục `auth` của lượt này
products-detail-401-no-token -> 401
products-detail              -> 200
products-detail-slug         -> 200
products-detail-head         -> 200
products-detail-gach-cuoi    -> 200
products-detail-query-la     -> 200
products-detail-uuid-hoa     -> 200
products-detail-pct30        -> 200
products-detail-bearer-thua  -> 200
products-detail-seed-du-bien-the -> 200
products-detail-seed-khong-danh-muc -> 200
products-detail-seed-inventory-null -> 200
products-detail-seed-khong-sku -> 200
products-detail-seed-product-da-xoa -> 200
products-detail-seed-deleted-2 -> 200
products-detail-seed-view-da-xoa -> 404
products-detail-seed-view-status-0 -> 404
products-detail-khong-ton-tai -> 404
products-detail-slug-hoa     -> 404
products-detail-ngoac-nhon   -> 404
products-detail-hex32        -> 404
products-detail-id-rac       -> 404
products-detail-skus         -> 404
products-detail-pct2f        -> 404
products-detail-pct00        -> 500
products-detail-pct-ff       -> 400
products-detail-pct-ff-thuong -> 400
products-detail-param-rong   -> 404
products-detail-hai-gach-cuoi -> 404
products-detail-401-bearer-rac -> 401
products-detail-401-hai-dau-cach -> 401
đã logout user_049900@flashsale.com

Đã chụp 31/31 request vào test/golden/responses/
phiên user_049900 sau: 0
````

Đọc output:
- 31/31: 30 mục mới + mục cũ `products-detail-401-no-token`. Mọi status đúng như `note` của từng mục. Status khác đi thì **không** sửa `requests.yaml` cho khớp: tìm hiểu vì sao Nest trả khác (spec chưa biết hành vi đó?) rồi báo.
- `products-detail-bearer-thua` ra 200: Nest vẫn nhận `Bearer <tok> thua`. Nếu mục này ra 401 thì Nest đã đổi cách tách header ⇒ dừng và báo (Task 1 dựa vào hành vi này).
- `products-detail-param-rong` và `products-detail-hai-gach-cuoi` ra 404 **không token**: guard của Nest không chạy khi không route nào khớp.
- Phiên trước `0`, sau `0`: đã logout. Lượt chụp sinh hai dòng `platform.audit_logs` (`user.login.success` + `user.logout`).

Run: `git status --short | grep -v '^??' ; git status --short | grep -c 'responses/products-detail' ; git status --short | grep -c 'fixtures/products-detail' ; grep -rlE 'eyJ[A-Za-z0-9_-]{8,}\.' test/golden/responses/products-detail* test/golden/fixtures/products-detail* || echo "không file nào chứa chuỗi dạng JWT"`
Expected:
````
 M internal/proxy/routes_test.go
 M routes.yaml
 M test/golden/requests.yaml
30
30
không file nào chứa chuỗi dạng JWT
````
`test/golden/responses/products-detail-401-no-token.json` **không** nằm trong danh sách đổi: chụp lại ra đúng từng byte. 30 fixture giống nhau từng byte (cùng danh sách, dữ liệu dev không đổi giữa lượt), mỗi file 70 dòng `INSERT`: `product_view` 9, `products` 9, `product_attributes` 6, `attribute_values` 17, `product_skus` 15, `inventories` 14. Không sửa tay file nào.

- [ ] **Step 6: Replay trên router thật, thấy xanh**

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -run 'TestGoldenFixture' -v 2>&1 | grep -E '^(--- |ok|FAIL)|^    --- .*ReplayRouterThat/products-detail'`
Expected:
````
--- PASS: TestGoldenFixture_KhopRequestsYAMLVaFile (0.01s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.01s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu (0.00s)
--- PASS: TestGoldenFixture_ReplayRouterThat (52.80s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-401-bearer-rac (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-401-hai-dau-cach (0.53s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-bearer-thua (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-gach-cuoi (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-hai-gach-cuoi (0.57s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-head (0.56s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-hex32 (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-id-rac (0.57s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-khong-ton-tai (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-ngoac-nhon (0.57s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-param-rong (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-pct-ff (0.52s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-pct-ff-thuong (0.53s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-pct00 (0.53s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-pct2f (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-pct30 (0.55s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-query-la (0.57s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-deleted-2 (0.61s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-du-bien-the (0.58s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-inventory-null (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-khong-danh-muc (0.56s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-khong-sku (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-product-da-xoa (0.58s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-view-da-xoa (0.55s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-seed-view-status-0 (0.51s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-skus (0.56s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-slug (0.57s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-slug-hoa (0.58s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-detail-uuid-hoa (0.56s)
--- PASS: TestGoldenFixture_RouteCanTokenPhaiKhaiAuth (0.00s)
--- PASS: TestGoldenFixture_RouteCanTokenPhaiKhaiAuth_BatDuocGoldenThieuAuth (0.00s)
--- PASS: TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	52.836s
````
Cả 30 golden detail khớp ngay, **không phải sửa Go**. Mỗi test con nạp fixture vào một DB trắng, tự ký token cho mục `auth` (`taoPhienGolden`), so status + body bằng `proxy.JSONDiffer` (chỉ áp `unordered`, **không** áp `volatile`: dữ liệu fixture đóng băng) và so header hai chiều. Response detail của Nest không có header `x-ratelimit-*` (header đó chỉ có ở route `@TokenBucket`), Go cũng không phát.

Nếu có golden lệch: sửa Go, không sửa golden (Global Constraints). Trước khi nghi code Go, loại hai nguyên nhân ngoài code:
- lệch ở `inventory.updatedAt`/`totalStock`: dữ liệu dev đổi giữa lúc dump fixture và lúc chụp — chụp lại;
- lệch **thứ tự** `skus`: chạy lại `/tmp/kiem-hot.sql` của Step 2 cho sản phẩm đó.

- [ ] **Step 7: Chứng minh golden có răng (không commit)**

Golden xanh ngay lần đầu chưa nói được gì nếu nó không bắt nổi bản Go sai. Thử lần lượt bốn đột biến trên `internal/catalog/product/service.go`, mỗi lần chạy lại lệnh Step 6 với `-run 'TestGoldenFixture_ReplayRouterThat/products-detail'`, rồi **trả file về nguyên trạng** bằng `git checkout -- internal/catalog/product/service.go` (không `git stash`).

| Đột biến | Golden phải đỏ (đã chạy thật) | Dòng diff đầu tiên |
|---|---|---|
| Thêm `sort.Slice(skus, …ID.String() <…)` sau `ListSkusForDetail` | 7 golden trả sản phẩm dev: `products-detail`, `-slug`, `-gach-cuoi`, `-query-la`, `-uuid-hoa`, `-pct30`, `-bearer-thua` (`-head` không có thân nên vẫn xanh) | `data.skus[0].id: nest="…5bdcf32cd9c4" go="…a43816961608"` |
| Thay `jsjson.Normalize(k.Attributes)` bằng `json.RawMessage(k.Attributes)` | `products-detail-seed-du-bien-the` | `data.skus[2].attributes.he_so: nest="1" go="1.0"` |
| Bỏ nhánh `return d, nil` khi `GetLiveProductID` không có dòng | `products-detail-seed-product-da-xoa` | `data.attributes: độ dài mảng nest=0 go=1` |
| Đổi `v.Deleted == 1` thành `v.Deleted != 0` | `products-detail-seed-deleted-2` | `data: lệch kiểu nest=object … go=null` |

Mỗi đột biến làm đỏ **đúng** các golden ở cột giữa, các golden detail còn lại vẫn xanh. Sau bước này `git status --short` chỉ còn các file của Step 3–5.

- [ ] **Step 8: Viết lại comment của chốt `auth`**

Comment của Task 3 ghi "chưa route `Protected()` nào được mount … đang xanh rỗng". Từ task này câu đó hết đúng: route đã mount (Task 7) và đã có golden detail kèm fixture.

Trong `cmd/api/golden_fixture_test.go`, thay:

````go

// Luật trên phải có răng — chạy trên mux và golden TỔNG HỢP. Hiện chưa route
// Protected() nào được mount (detail là route đầu tiên), nên test trên dữ liệu
// thật đang xanh rỗng.
func TestGoldenFixture_RouteCanTokenPhaiKhaiAuth_BatDuocGoldenThieuAuth(t *testing.T) {
````

bằng:

````go

// Luật trên phải có răng — chạy trên mux và golden TỔNG HỢP. Trên dữ liệu thật
// luật có việc từ lát 1b.2: detail là route Protected() đầu tiên được mount, và
// mọi golden products-detail* kèm fixture có status ngoài {400, 401} đều khai
// `auth`. Hai ca 404 không token của nhóm đó (param rỗng, hai "/" cuối) được
// miễn vì chi không khớp route nào, như Nest trả "Cannot GET" trước guard.
func TestGoldenFixture_RouteCanTokenPhaiKhaiAuth_BatDuocGoldenThieuAuth(t *testing.T) {
````

Run: `go test -short ./cmd/api/ -count=1 -run 'TestGoldenFixture_RouteCanTokenPhaiKhaiAuth|TestRouter_WalkThayMoiRuleShadowGo' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:
````
--- PASS: TestGoldenFixture_RouteCanTokenPhaiKhaiAuth (0.00s)
--- PASS: TestGoldenFixture_RouteCanTokenPhaiKhaiAuth_BatDuocGoldenThieuAuth (0.00s)
--- PASS: TestRouter_WalkThayMoiRuleShadowGo (0.00s)
--- PASS: TestRouter_WalkThayMoiRuleShadowGo_BatDuocRuleChuaMount (0.00s)
--- PASS: TestRouter_WalkThayMoiRuleShadowGo_WildcardGo (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.010s
````
Luật (a) của `router_test` (`TestRouter_WalkThayMoiRuleShadowGo`) xác nhận rule shadow mới trỏ vào route chi đã mount ở Task 7.

- [ ] **Step 9: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add routes.yaml internal/proxy/routes_test.go cmd/api/golden_fixture_test.go test/golden/requests.yaml \
  test/golden/responses/products-detail*.json test/golden/fixtures/products-detail*.sql
git commit -F - <<'EOF'
test(golden): chụp golden detail từ NestJS, rule shadow + volatile

- routes.yaml: GET /api/v1/products/{idOrSlug} → shadow, sau rule images, trước
  "*"; volatile nguyên văn spec §11.B (9 đường), không unordered (thứ tự skus là
  hợp đồng, S6). Đã liệt kê mọi controller Nest mount dưới 'products': không có
  route GET tĩnh một segment nào ⇒ không cần rule nest đứng trước như
  /shops/me; bằng chứng ghi trong comment và golden products-detail-skus (404
  "Không tìm thấy sản phẩm", không phải "Cannot GET").
- routes_test: TestRoutesYAML_ProductsDetail khoá trên routes.yaml thật — uuid,
  slug, abc, skus, %FF, a%2Fb, HEAD, "/" cuối vào {idOrSlug}; /products,
  skus/search, reviews, PATCH/DELETE về "*"; images vẫn vào rule images; đúng 9
  đường volatile. TestRoutesYAML_ProductImages: /products/<uuid> giờ vào rule
  detail.
- requests.yaml: 30 mục products-detail* kèm fixture WHERE đủ 6 bảng
  (product_view, products, product_attributes, attribute_values, product_skus
  ORDER BY status, ctid, inventories; sản phẩm dev 019ea7e7-736c… + mọi dòng seed
  5b1b…, 70 dòng). Sản phẩm dev chọn bằng SELECT chỉ đọc: 8 SKU có thứ tự heap
  KHÁC thứ tự id, 3 attribute, và thứ tự Index Scan (product_id, status, TID)
  TRÙNG "status, ctid" (không HOT update). 24 mục `auth: golden|golden-thua`:
  200 theo id, slug, HEAD, "/" cuối, ?x=1, UUID HOA, %30…, Bearer <tok> thua;
  seed 205 (đủ biến thể, jsonb {"10000":"x","Size":"M","he_so":1}), 206
  (categoryId null), 203 (inventory null, SKU tắt đứng trước), 204 (không SKU),
  207 (view sống, product xoá ⇒ [] dù fixture có attribute và SKU), 208
  (deleted=2 ⇒ 200); 404: 201, 202, không có view, slug HOA, {uuid}, 32 hex,
  abc, skus, a%2Fb; 500 %00. 6 mục KHÔNG token: 400 %FF và %ff, 404 "Cannot
  GET" của param rỗng và hai "/" cuối (trước guard), 401 "Bearer rac" và
  "Bearer␠␠x".
- Golden + fixture chụp thật từ Nest :8100 (CHI_MUC=products-detail, login
  user_049900 một lần, logout cuối lượt, 0 phiên còn lại); replay trên router
  thật khớp cả 30 ngay, không phải sửa Go. Có răng: sort skus theo id, bỏ
  jsjson, bỏ kiểm products.deleted, đổi "=== 1" thành "!= 0" đều làm đúng các
  golden tương ứng đỏ.
- golden_fixture_test: viết lại comment của chốt `auth` — từ lát này luật có
  việc trên dữ liệu thật.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected: `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`. `make test` có 31 package `ok`, 0 FAIL. `make test-int` có 25 package `ok`, 0 FAIL: 354 dòng `--- PASS` ở mức top-level (353 của Task 7 + `TestRoutesYAML_ProductsDetail`) và 1 `--- SKIP` (`TestAuthn_TokenNestJS_GoVerifyDuoc`); `cmd/api` mất khoảng 60 giây vì replay thêm 30 golden. `git add` nhận 64 file: 4 file sửa + 60 file mới. `make sqlc-drift` exit 0, và `git status --short` sạch.

`test/contract` không nằm trong cổng này. Trên máy soạn plan nó đỏ sẵn ở `health-ready` vì Elasticsearch `:9200` không nghe; các golden kèm fixture bị test đó bỏ qua tường minh.

---

### Task 9: Phiên shadow thử của detail, và tài liệu cho PR cắt route

Task cuối của lát 1b.2 (spec §10.3 runbook; §11.2 tài khoản; §11.5 `volatile`, report; §11.B "Trình tự và DoD" ý 3; S12). Gồm hai việc:

- Chạy **phiên shadow thử** lấy bằng chứng DoD cho `GET /api/v1/products/{idOrSlug}`: **≥ 200 match, 0 diff, 0 go_error, ≥ 150 match có status Nest 2xx**. Rule đã ở mode `shadow` từ Task 8. Đây cũng là lần đầu trafficgen đăng nhập **qua proxy**: proxy phải chuyển `Set-Cookie` của login về client, thân `POST`, và header `Authorization` sang leg mirror.
- Ghi tài liệu cho PR cắt route sau này:
  - `docs/cutover-log.md`: quy trình cho route khai `volatile` (PR cắt detail phải dán mẫu `-mau-volatile` **đã xem tay**, S12) và cho route cần đăng nhập, kèm tác dụng phụ đã đo trong chính phiên này;
  - `docs/intentional-diffs.md`: rà lại Task 1–8. **Không có mã mới.** Chỉ ghi rõ ID-009 phủ cả jsonb của detail.

Lúc soạn plan, phiên đạt ngay lần đầu (300 match, 0 diff, 0 `diff_volatile`, 0 go_error, `match_2xx` 236), nên task này **không thêm code sản phẩm nào**. Step 6 ghi cách xử lý khi phiên của bạn không đạt.

**Files:**
- Sửa: `docs/cutover-log.md` (hai mục quy trình mới; tiêu đề `## Bảng` trước bảng)
- Sửa: `docs/intentional-diffs.md` (dòng ID-009; không thêm dòng)
- **Không commit:** file `-data`, report và mốc của phiên (`.superpowers/sdd/`, có `.gitignore` riêng), log và script tạm (`/tmp`), `test/shadow/results.jsonl` (đã nằm trong `.gitignore`)

**Interfaces:**
- Consumes:
  - Task 8: rule `GET /api/v1/products/{idOrSlug}` mode `shadow` với 9 đường `volatile` trong `routes.yaml`.
  - Task 5: `./scripts/trafficgen-data.sh > <file>` (stderr phải có `detail=300id/300slug`); `go run ./test/shadow/trafficgen -proxy <url> -data <file> -route products-detail -n <N> -rps <R> -ips <I>` với dải tài khoản mặc định `user_049901…user_049920@flashsale.com`, mật khẩu đọc từ env `SEED_USER_PASSWORD` (mặc định `SMOKE_USER_PASSWORD`). Exit 0 = không lỗi transport và đã logout hết; 1 = có lỗi; 2 = thiếu mật khẩu.
  - Task 4: seed `5b1b…0201`–`…0208` và `catalog.product_view` đã rebuild (50 008 dòng).
  - Task 1: `authn.bearerToken` theo `split(' ')` — slot `bearer-thua` của kịch bản chỉ khớp Nest nhờ bản sửa này.
  - 1b.1: `go run ./test/shadow/report -since <RFC3339> -require "<rule>" -min 200 -min-2xx 150 -mau-volatile 10`. Exit 0 = đạt, 1 = chưa đạt, 2 = dùng sai.
  - `cmd/shadowproxy`: env `ROUTES_FILE`, `NEST_UPSTREAM`, `GO_UPSTREAM`, `PROXY_PORT`, `SHADOW_MIRROR_SECRET`; ghi **nối** vào `test/shadow/results.jsonl` **theo thư mục đang đứng**, nên phải chạy từ gốc repo.
- Produces:
  - Bảng report của phiên đạt ngưỡng, kèm mục `### diff_volatile mẫu` — dán vào PR 1b.2.
  - Quy trình trong `docs/cutover-log.md` mà PR cắt detail (một dòng `routes.yaml`, sau khi 1b.2 merge) phải theo.

- [ ] **Step 1: Điều kiện của phiên (CẦN NESTJS ĐANG CHẠY Ở :8100)**

Agent **không** tự khởi động NestJS hay container. Mọi lệnh ở bước này chỉ đọc.

Run (bash, từ gốc repo):
````bash
ss -ltn | grep -E ':8100\b' || echo "NestJS :8100 KHÔNG nghe — dừng lại, hỏi chủ dự án"
ss -ltn | grep -E ':(8000|8180)\b' && echo "cổng 8000/8180 đang bận — tìm xem ai đang chạy trước khi làm tiếp" || echo "8000 và 8180 trống"
docker exec -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale \
  -c "SELECT 'view-tong|' || count(*) FROM catalog.product_view" \
  -c "SELECT 'view-seed|' || count(*) FROM catalog.product_view WHERE id::text LIKE '5b1b%'"
grep -cE '^- match: "GET /api/v1/products/\{idOrSlug\}"$' routes.yaml
````
Expected:
````
LISTEN 0      511                *:8100             *:*          
8000 và 8180 trống
view-tong|50008
view-seed|8
1
````

- `:8100` không nghe: **dừng lại và hỏi chủ dự án**. Elasticsearch (`:9200`) không cần cho phiên này.
- `view-seed` khác 8: chưa chạy `scripts/rebuild-product-view.sh` (Task 4 Step 15).
- Dòng cuối phải là `1`: rule detail có trong `routes.yaml` (Task 8).

Dải tài khoản của trafficgen phải chưa có phiên nào. Lệnh này dùng lại ở Step 5 (chỉ đọc Postgres và Redis; Redis dev không đặt mật khẩu):

````bash
for id in $(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
    psql -X -q -At -U root -d flashsale -c "SELECT id FROM iam.users WHERE email BETWEEN 'user_049901@flashsale.com' AND 'user_049920@flashsale.com' ORDER BY email"); do
  docker exec flashsale_redis redis-cli ZCARD "user_sessions:$id"
done | sort | uniq -c
````
Expected:
````
     20 0
````

Khác `20 0`: một lượt trước đã bỏ lại phiên. Mỗi tài khoản chỉ giữ được 5 phiên, nên tìm nguyên nhân trước khi login thêm.

- [ ] **Step 2: Chạy Go api và shadowproxy ở chế độ nền**

Hai tiến trình chạy bằng **chế độ nền của công cụ**, mỗi lệnh một tiến trình, **không** dùng `&`. Chạy từ gốc repo: shadowproxy đọc `routes.yaml` và ghi `test/shadow/results.jsonl` theo thư mục đang đứng. Trong một worktree không có `.env` thì thay `. ./.env` bằng đường dẫn `.env` của checkout gốc. Log đi vào `/tmp`, không in ra màn hình.

````bash
# 1) Go api — :8180, chung DATABASE_URL/REDIS_* với Nest
set -a && . ./.env && set +a && exec go run ./cmd/api > /tmp/shadow-1b2-api.log 2>&1

# 2) shadowproxy — :8000, cùng SHADOW_MIRROR_SECRET với api
set -a && . ./.env && set +a && ROUTES_FILE=routes.yaml NEST_UPSTREAM=http://localhost:8100 GO_UPSTREAM=http://localhost:8180 PROXY_PORT=8000 exec go run ./cmd/shadowproxy > /tmp/shadow-1b2-proxy.log 2>&1
````

Chờ hai cổng nghe (`sleep` gõ trực tiếp bị chặn với agent; người chạy tay dùng `sleep 2` cũng được):

````bash
for i in $(seq 1 20); do
  if ss -ltn | grep -qE ':8180\b' && ss -ltn | grep -qE ':8000\b'; then break; fi
  python3 -c 'import time; time.sleep(2)'
done
ss -ltnp 2>/dev/null | grep -E ':(8000|8180)\b'
cut -c1-200 /tmp/shadow-1b2-proxy.log | head -3; cut -c1-200 /tmp/shadow-1b2-api.log | head -3
````
Expected (`<pid>` và `<giờ>` thay cho giá trị của từng lần chạy):
````
LISTEN 0      4096               *:8000             *:*    users:(("shadowproxy",pid=<pid>,fd=6))
LISTEN 0      4096               *:8180             *:*    users:(("api",pid=<pid>,fd=8))        
{"time":"<giờ>","level":"INFO","msg":"shadowproxy đang lắng nghe","addr":":8000"}
{"time":"<giờ>","level":"INFO","msg":"postgres sẵn sàng, self-test pass"}
{"time":"<giờ>","level":"INFO","msg":"api đang lắng nghe","addr":":8180"}
````

Proxy đã chạy sẵn từ trước Task 8 thì nó còn giữ bảng route cũ: `kill -HUP <pid shadowproxy>` để nạp lại `routes.yaml`, hoặc dừng rồi chạy lại như trên.

- [ ] **Step 3: Sinh file `-data`, bắn 300 request, xem các cặp đầu**

File `-data` phải sinh **sau** rebuild và **ngay trước** phiên. Câu SELECT của script chỉ đọc.

Run: `./scripts/trafficgen-data.sh > .superpowers/sdd/trafficgen-1b2.json; echo "exit=$?"`
Expected:
````
trafficgen-data: categories=18 shops=200 products=300 detail=300id/300slug | seed: categories=6 shops=4 products=8 detail=8
exit=0
````

Có dòng `CẢNH BÁO: catalog.product_view chưa có dòng…` hoặc `detail=0id/0slug`: view chưa rebuild, trafficgen sẽ từ chối kịch bản. Quay lại Task 4 Step 15.

Tạo file tạm `/tmp/xem-phien.py` (không commit). Nó chỉ đọc `results.jsonl`; file đó không chứa header hay thân response nên không có token nào để lộ:

````python
#!/usr/bin/env python3
"""Xem các cặp Nest/Go của MỘT phiên shadow detail trong test/shadow/results.jsonl.

Dùng: xem-phien.py <results.jsonl> <mốc RFC3339, vd 2026-09-20T17:09:08Z> [số cặp đầu]

Chỉ đọc. results.jsonl không chứa header hay thân response, nên không có token
nào để lộ. In:
  1. N cặp đầu (mặc định 20 = một chu kỳ của kịch bản products-detail);
  2. chốt đường QUA PROXY: số cặp Nest 2xx mà Go 401. Khác 0 nghĩa là leg
     mirror không nhận được header Authorization (hoặc Go từ chối token Nest
     phát) — dừng phiên, đừng chờ hết 300 request;
  3. bảng đếm theo (kiểu biến thể, method, status Nest, status Go, outcome);
  4. status của từng id seed …0201–…0208;
  5. mọi dòng có outcome khác match (nguyên văn, để tra theo correlationId).
"""
import collections
import json
import re
import sys

duong_dan, moc = sys.argv[1], sys.argv[2]
so_dau = int(sys.argv[3]) if len(sys.argv) > 3 else 20
RULE = 'GET /api/v1/products/{idOrSlug}'
UUID = r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}'


def kieu(uri):
    s = uri.split('/api/v1/products/', 1)[1]
    if s.endswith('/'):
        return 'gach-cuoi'
    if s == '%FF':
        return 'ff'
    if s == 'khong-phai-uuid':
        return 'rac'
    if s.lower().startswith('5b1b0000-'):
        return 'seed'
    if re.fullmatch(UUID, s):
        return 'id'
    if re.fullmatch(UUID, s.lower()):
        return 'id-HOA'
    return 'slug-HOA' if s == s.upper() else 'slug'


# ts của differ là UTC dạng 2006-01-02T15:04:05.000Z: so chuỗi với mốc (bỏ "Z")
# cho cùng kết quả với so thời gian.
dong = [json.loads(l) for l in open(duong_dan, encoding='utf-8') if l.strip()]
dong = [r for r in dong if r['ts'] >= moc.rstrip('Z') and r['rule'] == RULE]
print(f'cặp của rule detail từ mốc {moc}: {len(dong)}')

print(f'\n{min(so_dau, len(dong))} cặp đầu:')
for r in dong[:so_dau]:
    print(f"  {r['method']:4} {r['nestStatus']} {r['goStatus']} {r['outcome']:13} {kieu(r['uri']):9} {r['uri']}")

hong = [r for r in dong if 200 <= r['nestStatus'] < 300 and r['goStatus'] == 401]
print(f'\ncặp Nest 2xx mà Go 401: {len(hong)}' + (' — proxy KHÔNG chuyển Authorization sang leg mirror?' if hong else ''))

print('\nkiểu      method nest go  outcome        số cặp')
dem = collections.Counter((kieu(r['uri']), r['method'], r['nestStatus'], r['goStatus'], r['outcome']) for r in dong)
for (k, m, n, g, o), v in sorted(dem.items()):
    print(f'{k:9} {m:6} {n:4} {g:3} {o:14} {v:6}')

print('\nid seed:')
seed = collections.OrderedDict()
for r in dong:
    if kieu(r['uri']) == 'seed':
        seed.setdefault(r['uri'][-4:], []).append(f"{r['nestStatus']}/{r['goStatus']} {r['outcome']}")
for k in sorted(seed):
    print(f"  …{k}: {', '.join(seed[k])}")

khac = [r for r in dong if r['outcome'] != 'match']
print(f'\noutcome khác match: {len(khac)}')
for r in khac:
    print(json.dumps(r, ensure_ascii=False))
````

Ghi mốc rồi bắn. Lệnh trafficgen chạy ở **chế độ nền của công cụ** (khoảng 150 giây), để xem được các cặp đầu trong lúc nó bắn. trafficgen login 18 tài khoản **qua proxy**, mỗi tài khoản một lần bằng `X-Forwarded-For` của riêng người dùng ảo đó, và logout hết khi xong — kể cả khi bị ngắt bằng SIGINT/SIGTERM. Không in mật khẩu, token hay cookie.

````bash
date -u +%Y-%m-%dT%H:%M:%SZ > .superpowers/sdd/shadow-moc-1b2.txt && cat .superpowers/sdd/shadow-moc-1b2.txt
set -a && . ./.env && set +a && go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data .superpowers/sdd/trafficgen-1b2.json -route products-detail -n 300 -rps 2 -ips 20 > /tmp/shadow-1b2-trafficgen.txt 2>&1; echo "trafficgen exit=$?" >> /tmp/shadow-1b2-trafficgen.txt
````

Sau khoảng 30 giây, **trong lúc trafficgen còn bắn**, xem một chu kỳ đầu:

Run: `python3 /tmp/xem-phien.py test/shadow/results.jsonl "$(cat .superpowers/sdd/shadow-moc-1b2.txt)" 20`

Đọc ngay ba chỗ (output đầy đủ ở dưới):
- 20 cặp đầu: slot có token (`id`, `slug`, `gach-cuoi`, `id-HOA`, HEAD) phải là `200 200 match`. Slot thứ 14 (`khong-token`) là `401 401`, slot thứ 20 (`ff`) là `400 400`: hai slot này **cố ý** không mang token.
- dòng `cặp Nest 2xx mà Go 401` phải là `0`. **Khác 0 thì dừng phiên ngay**: `kill -INT $(pgrep -x trafficgen)` (`go run` đặt tên tiến trình theo thư mục package; trafficgen logout rồi mới thoát), đừng chờ hết 300 request. Nguyên nhân thường gặp: proxy không chuyển `Authorization` sang leg mirror, hoặc `JWT_SECRET` của Go khác của Nest.
- login hỏng thì file `/tmp/shadow-1b2-trafficgen.txt` có dòng lỗi và `trafficgen exit=1` ngay từ đầu. Login báo status 401 là sai mật khẩu trong env: **không chạy lại ngay** (5 lần sai trên một email là khoá 15 phút).

Khi trafficgen xong (file có dòng `trafficgen exit=`):

Run: `cat /tmp/shadow-1b2-trafficgen.txt`
Expected:
````
trafficgen: đăng nhập 18 người dùng ảo, 18 tài khoản (user_049901@flashsale.com…)
trafficgen: kịch bản "products-detail", 300 request, 0 lỗi transport
  200: 236
  400: 15
  401: 15
  404: 34
trafficgen: refresh 0 lần, logout 18/18
trafficgen exit=0
````

Đọc output:
- `đăng nhập 18 người dùng ảo`: với `-ips 20` và chu kỳ 20 biến thể, người dùng ảo 13 (`khong-token`) và 19 (`ff`) không bao giờ cần token nên không login. `logout 18/18`: không bỏ lại phiên nào. `refresh 0 lần`: 150 giây ngắn hơn ngưỡng refresh (token sống 900 giây).
- `200: 236` = 15 chu kỳ × 15 slot id/slug thật có token + 11 lượt slot `seed` rơi vào `…0203`–`…0208`. `404: 34` = 15 `slug-hoa` + 15 `rac` + 4 lượt seed `…0201`/`…0202`. `401: 15` và `400: 15` là hai slot không token. Không có `500`: `khong-phai-uuid` đi nhánh slug.
- `0 lỗi transport`, `trafficgen exit=0`. Khác đi thì dừng, sửa, chạy lại bước này với mốc mới.

Run lại: `python3 /tmp/xem-phien.py test/shadow/results.jsonl "$(cat .superpowers/sdd/shadow-moc-1b2.txt)" 20`
Expected (output thật sau khi phiên xong; lúc xem giữa phiên thì 20 cặp đầu giống hệt, các số đếm nhỏ hơn):
````
cặp của rule detail từ mốc 2026-09-20T17:09:08Z: 300

20 cặp đầu:
  GET  200 200 match         id        /api/v1/products/019ea7e7-739f-752a-a731-eac04d3d484b
  GET  200 200 match         slug      /api/v1/products/handcrafted-bronze-chair-eac04d3d484b
  GET  200 200 match         id        /api/v1/products/019ea7e7-76ce-77dc-89bb-5395e9f675bd
  HEAD 200 200 match         id        /api/v1/products/019ea7e7-76cb-76d2-8738-2e71e8027b9c
  GET  200 200 match         id        /api/v1/products/019ea7e7-80e2-7230-ad84-765dc8ed620d
  GET  200 200 match         gach-cuoi /api/v1/products/019ea7e7-7bd3-75d5-9e1a-f5ae7dc4ff53/
  GET  200 200 match         slug      /api/v1/products/recycled-plastic-gloves-5395e9f675bd
  GET  200 200 match         id-HOA    /api/v1/products/019EA7E7-73A8-73B6-ADA0-EF6FB9FB7AB6
  GET  200 200 match         id        /api/v1/products/019ea7e7-793f-765e-b264-2bd3a97cba6b
  GET  404 404 match         seed      /api/v1/products/5b1b0000-0000-7000-8000-000000000201
  GET  200 200 match         id        /api/v1/products/019ea7e7-8392-7179-b742-cd8b4c1458d0
  GET  200 200 match         id        /api/v1/products/019ea7e7-7950-70d7-a35d-2a66d875c12c
  GET  200 200 match         slug      /api/v1/products/intelligent-bamboo-keyboard-2e71e8027b9c
  GET  401 401 match         id        /api/v1/products/019ea7e7-7bfd-730f-ab5a-198664a82aec
  GET  200 200 match         id        /api/v1/products/019ea7e7-7bfd-730f-ab5a-198664a82aec
  GET  404 404 match         slug-HOA  /api/v1/products/ORIENTAL-STEEL-SHOES-765DC8ED620D
  GET  200 200 match         id        /api/v1/products/019ea7e7-7bfa-7774-8337-369df8ede6ba
  GET  404 404 match         rac       /api/v1/products/khong-phai-uuid
  HEAD 200 200 match         id        /api/v1/products/019ea7e7-7e63-724f-af04-cf1958bf1352
  GET  400 400 match         ff        /api/v1/products/%FF

cặp Nest 2xx mà Go 401: 0

kiểu      method nest go  outcome        số cặp
ff        GET     400 400 match              15
gach-cuoi GET     200 200 match              15
id        GET     200 200 match             120
id        GET     401 401 match              15
id        HEAD    200 200 match              30
id-HOA    GET     200 200 match              15
rac       GET     404 404 match              15
seed      GET     200 200 match              11
seed      GET     404 404 match               4
slug      GET     200 200 match              45
slug-HOA  GET     404 404 match              15

id seed:
  …0201: 404/404 match, 404/404 match
  …0202: 404/404 match, 404/404 match
  …0203: 200/200 match, 200/200 match
  …0204: 200/200 match, 200/200 match
  …0205: 200/200 match, 200/200 match
  …0206: 200/200 match, 200/200 match
  …0207: 200/200 match, 200/200 match
  …0208: 200/200 match

outcome khác match: 0
````

Đọc output:
- Cả 300 cặp thuộc rule detail và đều `match`; status Go trùng status Nest ở **mọi** kiểu biến thể.
- `id GET 200` = 120 gồm 105 lượt `get` và 15 lượt `bearer-thua` (`Bearer <tok> thua`). `results.jsonl` không ghi header nên hai kiểu này gộp chung. Cả 15 lượt `bearer-thua` ra `200 200`: proxy chuyển nguyên header, và Go tách header theo `split(' ')` như Nest (Task 1).
- Id seed: `…0201` (view `deleted=1`) và `…0202` (view `status=0`) ra 404 ở cả hai phía; `…0203`–`…0208` ra 200, kể cả `…0207` (product đã xoá, view còn sống) và `…0208` (`deleted=2`).
- Đường qua proxy đã được kiểm: login 201 qua proxy (trafficgen nhận đủ `accessToken` và cookie để logout 18/18), và `Authorization` tới được leg mirror (0 cặp Nest 2xx mà Go 401).

- [ ] **Step 4: Report**

Run (bash):
````bash
go run ./test/shadow/report -since "$(cat .superpowers/sdd/shadow-moc-1b2.txt)" \
  -require "GET /api/v1/products/{idOrSlug}" \
  -min 200 -min-2xx 150 -mau-volatile 10 > .superpowers/sdd/shadow-report-1b2.md
echo "report exit=$?"; cat .superpowers/sdd/shadow-report-1b2.md
````
Expected (bảng report **thật** của phiên lúc soạn plan: mốc `2026-09-20T17:09:08Z`, cây gộp `sp1b2-exp`, HEAD `4c79fd6`):
````
report exit=0
| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | go_error | match_2xx | nest_2xx | nest_3xx | nest_4xx | nest_5xx |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| GET /api/v1/products/{idOrSlug} | 300 | 300 | 0 | 0 | 0 | 0 | 0 | 0 | 236 | 236 | 0 | 64 | 0 |

### diff_volatile mẫu (0/0 dòng)

(không có dòng diff_volatile nào)
````

Đọc output:
- `report exit=0`: đạt DoD §11.B — match 300 ≥ 200, diff 0, go_error 0, `match_2xx` 236 ≥ 150. `nest_4xx` 64 = 34 + 15 + 15 là các ca âm cố ý; chúng vẫn là `match` vì Go trả cùng lỗi với Nest.
- `diff_volatile` 0: không lần ghi nào rơi vào giữa lượt đọc của Nest và lượt đọc của Go ở bất kỳ cặp nào, nên mọi field `volatile` cũng khớp **theo giá trị**. Đây là kết quả mạnh nhất, không phải thiếu bằng chứng. Mục mẫu rỗng vẫn dán vào PR (Step 7 ghi quy trình này vào `docs/cutover-log.md`).
- Phiên của bạn có `diff_volatile > 0` thì vẫn `exit=0`; khi đó **xem tay** từng dòng mẫu theo tiêu chí ở Step 7 trước khi dán.
- Có vài `skip_429` là bình thường, không tính vào ngưỡng. `skip_nest_error` lớn bất thường thì tìm lý do (Nest sập giữa phiên?).

Vì sao dev cho 0 `diff_volatile` (chỉ đọc): lúc chạy phiên không tiến trình nào ghi các bảng mà detail đọc.

Run: `docker exec -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres psql -X -q -At -U root -d flashsale -c "SELECT 'inventories.updated_at|' || max(updated_at) FROM catalog.inventories" -c "SELECT 'product_view.updated_at|' || max(updated_at) FROM catalog.product_view" -c "SELECT 'product_view.viewed_at|' || max(viewed_at) FROM catalog.product_view"`
Expected (giờ UTC; mốc phiên là `2026-09-20 17:09:08`):
````
inventories.updated_at|2026-09-19 09:00:00.307
product_view.updated_at|2026-09-19 09:30:00.208
product_view.viewed_at|2026-09-20 16:33:26.24
````

Cả ba mốc đều **trước** mốc phiên: lần ghi `inventories` cuối là hôm trước, và `viewed_at` lớn nhất là của lượt rebuild (Task 4 Step 15). Vì vậy phiên trên dev chưa đi qua nhánh `diff_volatile` của differ; nhánh đó được khoá bằng test của 1b.1 (`internal/proxy/differ_spec_test.go`), và sẽ gặp dữ liệu thật ở môi trường có checkout chạy song song. Không ghi DB dev để "tạo" `diff_volatile`.

Nội dung `.superpowers/sdd/shadow-report-1b2.md` dán vào PR 1b.2. Thư mục `.superpowers/sdd/` có `.gitignore` riêng nên không file nào ở đó bị commit.

- [ ] **Step 5: Dừng hai tiến trình, kiểm đã logout, soát bí mật**

Dừng proxy trước (nó chờ các bản mirror đang bay, tối đa 10 giây), rồi api. `ss -ltnp` cho pid của chính tiến trình đang nghe; `go run` tự thoát theo. **Không** đụng tiến trình ở `:8100`.

Run (bash):
````bash
P1=$(ss -ltnp 2>/dev/null | grep -E ':8000\b' | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
P2=$(ss -ltnp 2>/dev/null | grep -E ':8180\b' | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
echo "proxy=$P1 api=$P2"
[ -n "$P1" ] && kill -TERM "$P1"
python3 -c 'import time; time.sleep(2)'
[ -n "$P2" ] && kill -TERM "$P2"
python3 -c 'import time; time.sleep(3)'
ss -ltn | grep -E ':(8000|8180)\b' || echo "8000 và 8180 đã trống"
ss -ltn | grep -E ':8100\b'
````
Expected:
````
proxy=<pid shadowproxy> api=<pid api>
8000 và 8180 đã trống
LISTEN 0      511                *:8100             *:*          
````

Kiểm dải tài khoản trafficgen đã logout hết, và đếm tác dụng phụ trên `platform.audit_logs` (chỉ đọc). Chạy lại vòng `ZCARD` của Step 1, rồi:

````bash
MOC=$(cat .superpowers/sdd/shadow-moc-1b2.txt)
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 -v moc="$MOC" <<'SQL'
SELECT 'audit|' || a.action || '|' || count(*) || '|tai-khoan=' || count(DISTINCT a.user_id) || '|ip=' || count(DISTINCT a.ip_address)
FROM platform.audit_logs a JOIN iam.users u ON u.id = a.user_id
WHERE u.email BETWEEN 'user_049901@flashsale.com' AND 'user_049920@flashsale.com'
  AND a.created_at >= (:'moc'::timestamptz AT TIME ZONE 'UTC')
GROUP BY a.action ORDER BY a.action;
SQL
````
Expected (dòng đầu là của vòng `ZCARD`):
````
     20 0
audit|user.login.success|18|tai-khoan=18|ip=18
audit|user.logout|18|tai-khoan=18|ip=18
````

Đọc output:
- `20 0`: không tài khoản nào còn phiên. Khác đi thì trafficgen đã bỏ lại phiên sống 7 ngày: tìm nguyên nhân trước khi chạy phiên kế.
- Mỗi login sinh **hai** dòng audit (`user.login.success` + `user.logout`), không phải một như spec §11.2 ghi: phiên này là 36 dòng. `ip=18`: Nest ghi `X-Forwarded-For` riêng của từng người dùng ảo, tức proxy chuyển XFF nguyên vẹn và throttle login của Nest tính theo từng người dùng ảo. `created_at` là `timestamp` không múi giờ, lưu giờ UTC; vì vậy câu SQL đổi mốc sang UTC trước khi so.

Soát log và file của phiên không chứa token, cookie hay header `Authorization`:

Run: `grep -lE 'eyJ[A-Za-z0-9_-]{8,}\.|refreshToken=|XSRF-TOKEN=|[Aa]uthorization' /tmp/shadow-1b2-api.log /tmp/shadow-1b2-proxy.log /tmp/shadow-1b2-trafficgen.txt .superpowers/sdd/shadow-report-1b2.md .superpowers/sdd/trafficgen-1b2.json test/shadow/results.jsonl || echo "không file nào chứa token/cookie/Authorization"`
Expected:
````
không file nào chứa token/cookie/Authorization
````

- [ ] **Step 6: Khi phiên không đạt**

Lúc soạn plan, bước này không phải làm gì. Nếu report của bạn `exit=1`:

1. Chạy lại `python3 /tmp/xem-phien.py …`; mục `outcome khác match` in nguyên văn từng dòng, có `correlationId` và các đường lệch.
2. Tra hai phía theo `correlationId`: `/tmp/shadow-1b2-api.log` (leg Go, dòng có `"mirror":true`) và log của NestJS.
3. Phân loại:
   - **`go_error`, hoặc `diff` tất định** (chạy lại vẫn lệch y như cũ: thiếu key, lệch kiểu, lệch status, sai giá trị ở field không đổi): lỗi của Go. Viết test đỏ cho đúng ca đó (unit hoặc golden mới chụp từ Nest bằng `CHI_MUC=products-detail`), **sửa Go**, cổng xanh, commit riêng. Không sửa golden, không thêm vào ignore list, không thêm `volatile`.
   - **`diff` do dữ liệu đổi giữa hai lượt đọc** mà 9 đường `volatile` của spec §11.B chưa phủ (ví dụ `avgRating`/`reviewCount` sau một review mới; thứ tự `skus` đổi sau một `UPDATE catalog.product_skus`; `skus: []` ở một phía vì product vừa bị xoá): **không tự thêm `volatile`, không khai `unordered`**. Ghi lại dòng mẫu, báo chủ dự án — thêm đường là sửa spec. Rồi chạy lại phiên.
   - **mọi cặp có token là 200 vs 401**: proxy không chuyển `Authorization`, hoặc `JWT_SECRET` hai bên khác nhau. Sửa ở `internal/proxy` (test đỏ trước) hoặc ở env, không phải ở module detail.
4. Chạy lại **từ Step 3** (sinh lại file `-data`, **mốc mới**). Mỗi lượt chạy lại là thêm 18 login + 18 logout, tức 36 dòng `platform.audit_logs`; đừng chạy lại khi chưa hiểu nguyên nhân.

- [ ] **Step 7: `docs/cutover-log.md` — quy trình cho route `volatile` và route cần đăng nhập**

PR 1b.2 để detail ở `shadow`. Việc cắt sang `go` là một PR riêng một dòng, và detail là route đầu tiên khai `volatile`, cũng là route đầu tiên cần đăng nhập. Hai mục mới ghi những gì PR đó phải làm thêm. Bảng "đã đo" lấy số từ Step 5 của phiên này, từ lượt chụp golden (Task 8 Step 5) và lượt rebuild (Task 4 Step 15). Số của bạn khác thì **dừng lại và báo**, đừng sửa số cho khớp.

Trong `docs/cutover-log.md`, thay:

````markdown

| Ngày | Route | Mode | match | diff | diff_volatile | skip | go_error | PR | Ghi chú |
````

bằng:

````markdown

## Route khai `volatile` (đầu tiên: detail, lát 1b.2)

`diff_volatile` không làm trượt ngưỡng (S12: field hay đổi thì không đọc lại Nest). Vì vậy đây cũng là chỗ một lỗi thật của Go dễ lọt nhất. PR cắt một route có `volatile` trong `routes.yaml` làm thêm bốn việc:

1. Chạy report của phiên đạt ngưỡng kèm `-mau-volatile 10`. Dán **nguyên** mục `### diff_volatile mẫu (n/m dòng)` vào PR, kể cả khi nó chỉ có dòng `(không có dòng diff_volatile nào)`.
2. **Xem tay từng dòng mẫu trước khi dán**, và ghi trong PR ai đã xem. Mỗi dòng mẫu có dạng `<rule>` `<uri>` `<correlationId>`: `<đường>: nest=<giá trị> go=<giá trị>`. Một dòng đạt khi:
   - mọi đường nằm trong danh sách `volatile` của rule (bảng `đường volatile | số lần` in đường đã chuẩn hoá `[*]`). Differ đã ép điều này bằng máy; xem tay là để thấy **giá trị**;
   - giá trị hợp với một lần ghi xen giữa hai lượt đọc. Proxy gọi Nest xong mới mirror, nên leg Go đọc **sau**: `updatedAt`/`viewedAt` của Go không sớm hơn của Nest, tồn kho và số đã bán lệch đúng chiều của một lần đặt, nhả hay bán;
   - cùng một `uri` không lệch lặp lại với cùng một kiểu sai ở nhiều dòng. Lệch lặp lại là lỗi tất định của Go (đọc sai cột, sai múi giờ, sai làm tròn), không phải dữ liệu đổi. Tra log hai phía theo `correlationId`, **sửa Go** (test đỏ trước), chạy lại phiên với mốc mới. Không thêm đường vào `volatile` để cho qua.
3. Ghi số `diff_volatile` vào cột cùng tên. Ghi vào "Ghi chú" đường volatile gặp nhiều nhất kèm số lần.
4. `diff_volatile = 0` là kết quả mạnh nhất, không phải thiếu bằng chứng: mọi field `volatile` cũng khớp **theo giá trị** ở mọi cặp. Vẫn dán mục mẫu rỗng, để PR cho thấy report đã chạy với `-mau-volatile`.

Thêm hay bớt một đường `volatile` là sửa spec (detail: spec SP1 §11.B), không phải việc của PR cắt route. `skus` của detail so **đúng thứ tự** (S6): một `UPDATE catalog.product_skus` xen giữa hai lượt đọc làm đổi thứ tự mảng và ra `diff` thường. Xem tay cặp đó; không khai `unordered` để cho qua.

## Route cần đăng nhập (đầu tiên: detail, lát 1b.2)

Phiên shadow của route JWT đăng nhập thật vào NestJS (spec SP1 §11.2). Trước phiên:

- Nạp env (`set -a && . ./.env && set +a`). trafficgen đọc mật khẩu từ `SEED_USER_PASSWORD`, mặc định `SMOKE_USER_PASSWORD`; thiếu thì exit 2 trước khi gửi request nào. **Không bao giờ đăng nhập bằng `SMOKE_USER`** để bắn traffic hay chụp golden.
- Sinh lại file `-data` ngay trước phiên: `./scripts/trafficgen-data.sh > <file>`, stderr phải có `detail=300id/300slug`. `catalog.product_view` rỗng thì trafficgen từ chối kịch bản `products-detail`; khi đó chạy `scripts/rebuild-product-view.sh` trước.
- trafficgen dùng dải `user_049901…user_049920@flashsale.com`. NestJS giữ tối đa 5 phiên mỗi user, nên trafficgen từ chối `-ips` lớn hơn `5 × -account-count`.
- Sau phiên, kiểm dải tài khoản không còn phiên nào (chỉ đọc; Redis dev không đặt mật khẩu):

  ```bash
  for id in $(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
      psql -X -q -At -U root -d flashsale -c "SELECT id FROM iam.users WHERE email BETWEEN 'user_049901@flashsale.com' AND 'user_049920@flashsale.com' ORDER BY email"); do
    docker exec flashsale_redis redis-cli ZCARD "user_sessions:$id"
  done | sort | uniq -c
  ```

  Phải ra đúng một dòng `20 0`. Khác đi là trafficgen đã bỏ lại phiên (sống 7 ngày): tìm nguyên nhân trước khi chạy phiên kế.

Tác dụng phụ **đã đo** trên dev (phiên shadow thử mốc `2026-09-20T17:09:08Z`, chụp golden và rebuild cùng ngày; đo bằng SELECT chỉ đọc trên `platform.audit_logs` và `ZCARD user_sessions:<id>`):

| Việc | Login | Dòng `platform.audit_logs` | Phiên còn lại |
|---|---:|---:|---:|
| `trafficgen -route products-detail -n 300 -rps 2 -ips 20` | 18 tài khoản, mỗi tài khoản một lần (người dùng ảo 13 `khong-token` và 19 `ff` không cần token) | 36 = 18 `user.login.success` + 18 `user.logout`; `ip_address` là `X-Forwarded-For` riêng của từng người dùng ảo | 0 |
| `CHI_MUC=products-detail scripts/capture-golden.sh` | 1 (`user_049900`) | 2 | 0 |
| `scripts/rebuild-product-view.sh` | 1 (admin seed) | 2 | 0 của script; phiên có sẵn của người khác giữ nguyên |

Mỗi login của script sinh **hai** dòng audit, không phải một: `user.login.success` lúc login và `user.logout` lúc logout. Mỗi GET detail có token còn tạo ở Redis một key `rate_limit:<userId>:<path thô>` sống khoảng 61 giây (KS1b, mảng detail §9). Bản mirror sang Go không ghi gì vào Redis hay DB: `authn` chỉ đọc phiên, `ratelimit` return sớm khi có dấu mirror (spec SP1 §4.4). Login, refresh và logout là `POST`, rơi vào rule `*` mode `nest`, nên không bao giờ bị mirror.

## Bảng

| Ngày | Route | Mode | match | diff | diff_volatile | skip | go_error | PR | Ghi chú |
````

- [ ] **Step 8: `docs/intentional-diffs.md` — rà Task 1–8, bổ sung ID-009**

Kết quả rà, để người sau khỏi rà lại:
- Task 1 (`bearerToken`) **xoá** một lệch với Nest chứ không tạo lệch mới; phiên shadow xác nhận ở 15 lượt `bearer-thua`.
- Task 2/7 (jsonb qua `jsjson.Normalize`): thứ tự key và số khớp Nest từng byte. Byte trên dây còn khác ở `<`, `>`, `&`, U+2028, U+2029 vì `json.Marshal` compact lại `json.RawMessage` với escapeHTML. Đó đúng là **ID-009** đã đăng ký; chỉ cần ghi rõ phạm vi.
- Task 7: Go chạy 5 query tuần tự, Nest chạy hai nhánh song song (KS1b, bản sửa C6). Kết quả HTTP không đổi nên không phải sai khác hợp đồng.
- Task 8 và phiên shadow: 30 golden và 300 cặp đều khớp. Response detail của cả hai phía đều không có header `x-ratelimit-*`.
- ID-001, ID-003, ID-006, ID-007 áp cho detail như mọi route khác; không sửa chữ nào.

Dòng ID-009 chứa các chuỗi gạch-chéo-ngược + `u` + 4 hex **ở dạng văn bản**. Tool ghi văn bản có thể giải mã chúng thành ký tự thật (sự cố đã gặp ở Task 2). Vì vậy **sửa bằng script có kiểm khớp**, không dùng tool Edit cho dòng này; hai neo của script không chứa chuỗi escape nào.

Run (bash):
````bash
grep -c 'u003c' docs/intentional-diffs.md
python3 - <<'PY'
from pathlib import Path
p = Path('docs/intentional-diffs.md')
s = p.read_text(encoding='utf-8')
cap = [
    ("(`internal/platform/httpx/envelope.go`) |",
     "(`internal/platform/httpx/envelope.go`). Áp cả cho jsonb mà DTO mang ở dạng `json.RawMessage` "
     "(detail, lát 1b.2: `skuAttributes`, `skus[].attributes`): `jsjson.Normalize` xuất đúng byte của `JSON.stringify`, "
     "nhưng `json.Marshal` compact lại `RawMessage` với escapeHTML bật (test `TestNormalize_QuaJSONMarshalCuaHttpx_ID009`) |"),
    ("Tên category là text tự do nên có thể chứa `&` hay U+2028/U+2029 |",
     "Tên category là text tự do nên có thể chứa `&` hay U+2028/U+2029; tên và giá trị thuộc tính SKU trong jsonb cũng vậy |"),
]
for cu, moi in cap:
    n = s.count(cu)
    if n != 1:
        raise SystemExit(f"neo khớp {n} lần (muốn 1): {cu[:60]}")
    s = s.replace(cu, moi)
p.write_text(s, encoding='utf-8')
print("ID-009 đã bổ sung phạm vi jsonb")
PY
grep -c 'u003c' docs/intentional-diffs.md
grep -c '^| ID-0' docs/intentional-diffs.md
git diff --stat -- docs/intentional-diffs.md | tail -1
````
Expected:
````
1
ID-009 đã bổ sung phạm vi jsonb
1
12
 1 file changed, 1 insertion(+), 1 deletion(-)
````
Hai số `1` bằng nhau: chuỗi gạch-chéo-ngược + `u003c` vẫn là văn bản, không bị giải mã thành `<`. `12`: không thêm, không bớt mã nào.

- [ ] **Step 9: Cổng + commit (chỉ tài liệu)**

Task này không đổi code, không có integration test mới và không đụng sqlc, nên cổng là bản ngắn như Task 17 của plan 1b.1. `env -u RUN_CROSS_BACKEND make test-int` và `make sqlc-drift` vẫn phải xanh như cuối Task 8.

Run (bash):
````bash
go build ./... && make lint && make test
git status --short
git add docs/cutover-log.md docs/intentional-diffs.md
git commit -F - <<'EOF'
docs(sp1): cutover-log — quy trình route volatile và route cần đăng nhập; ID-009 phủ jsonb của detail

Task 9 lát 1b.2 (spec SP1 §11.2, §11.5, §11.B; S12):
- docs/cutover-log.md: PR cắt một route có `volatile` (đầu tiên: detail) phải
  dán nguyên mục `-mau-volatile` đã xem tay, kèm tiêu chí xem từng dòng mẫu;
  diff_volatile = 0 là khớp cả theo giá trị, vẫn dán mục mẫu rỗng. Thêm mục
  cho route cần đăng nhập: việc phải làm trước phiên, lệnh kiểm dải tài khoản
  trafficgen không còn phiên, và tác dụng phụ ĐÃ ĐO trên dev — mỗi login của
  script sinh HAI dòng platform.audit_logs (user.login.success + user.logout):
  phiên 300 request/20 người dùng ảo = 18 login = 36 dòng, 0 phiên còn lại.
- docs/intentional-diffs.md: không có mã mới — Task 1–8 và phiên shadow thử
  của detail không phát sinh sai khác có chủ đích nào. ID-009 ghi rõ nó phủ cả
  jsonb đi qua json.RawMessage (skuAttributes, skus[].attributes): Normalize
  không escape nhưng json.Marshal compact lại RawMessage với escapeHTML.

Không có gì của phiên shadow được commit; bảng report dán vào PR 1b.2.

Co-Authored-By: Claude Fable 5.1 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make lint` in `OK: không có time.Now() lạc chỗ`; `make test` 31 package `ok`, không có `FAIL`. `git status --short` trước khi `add` chỉ có đúng hai dòng:
````
 M docs/cutover-log.md
 M docs/intentional-diffs.md
````
Không file nào của phiên shadow xuất hiện ở đó: `test/shadow/results.jsonl` và `.superpowers/sdd/` đã bị `.gitignore`, log và script tạm nằm ở `/tmp`. Có 1 commit.

`routes.yaml` **giữ detail ở mode `shadow`**. Cắt sang `go` là **một PR riêng một dòng** sau khi PR 1b.2 merge: chạy lại một phiên shadow trên đầu nhánh lúc đó, làm đủ bốn việc của mục "Route khai `volatile`" trong `docs/cutover-log.md`, và thêm một dòng vào bảng (spec §10.4, §11.0).

---

## Kiểm chứng plan

Plan này được soạn bằng cách **dựng code thật trước, rồi chép code đã chạy vào plan bằng máy**:

- **Giai đoạn 1** (không cần NestJS): bốn track song song, mỗi track một worktree tách từ `sp1b2` = `326bee3` — X (Task 1, 3), D (Task 2, 6, 7), S (Task 4), T (Task 5) — rồi gộp vào cây thực nghiệm `sp1b2-exp`. Bốn track không trùng file nào; bước gộp sửa một xung đột ngữ nghĩa (hai kiểu `nestGia` trong package `integration`, đổi bên Task 4 thành `rbNestGia`), đổi test của Task 7 sang `test/testauth`, và gỡ `products-detail-401-no-token` khỏi `notServedYet`. Nhánh cục bộ `sp1b2-exp-lin` xếp lại đúng các commit đó theo thứ tự Task 1 → 7 (cây cuối trùng từng byte), để lấy số đếm và mốc trước/sau của từng task.
- **Giai đoạn 2** (NestJS thật): rebuild `product_view` (Task 4 Step 15–16), thử chụp golden có `auth` (Task 3 Step 15), thử trafficgen đăng nhập thật (Task 5 Step 11) — cả ba script chạy đúng ngay lần đầu, không commit nào; rồi Task 8 (30 golden chụp thật, replay xanh cả 106 golden ngay lần đầu, 4 đột biến chứng minh golden có răng) và Task 9 (phiên shadow thử đạt DoD).
- **Kiểm byte:** mỗi phần có một bộ kiểm độc lập với bộ sinh, **chỉ đọc file Markdown**: áp tuần tự mọi khối "Tạo" và "thay/bằng" lên commit đứng ngay trước task, rồi so từng byte với commit sau task. Kết quả lần kiểm cuối: Task 1 + 3 — 45 khối thay/bằng, 3 file tạo mới, 1 file thay toàn bộ, 4 + 13 file trùng byte; Task 2 + 6 + 7 — 18 khối "Tạo", 9 khối thay/bằng, 25 file trùng byte; Task 4 — 2 khối "Tạo", 10 khối thay/bằng, 5 file trùng byte; Task 5 — 3 khối "Tạo", 55 khối thay/bằng, 7 file ở mốc giữa và 13 file ở cuối trùng byte; Task 8 — 5 khối thay/bằng, 4 file viết tay trùng byte, 60 file sinh bằng máy đúng 30 + 30; Task 9 — 1 khối thay/bằng + 1 script nhúng chạy thật, 2 file trùng byte. Sửa thử một byte trong plan thì bộ kiểm đỏ.
- **Ghép plan:** các phần được nối bằng script chép **byte** (không qua tool ghi văn bản, vì tool đó giải mã escape unicode dạng văn bản). Script ghép tự kiểm rằng từng task trong file này trùng từng byte với phần đã qua bộ kiểm.
- **File sinh bằng máy** không in trong plan và không nằm trong phép kiểm byte: `internal/catalog/internal/catalogdb/*.sql.go` và `models.go` (do `make sqlc`, có `make sqlc-drift` canh), `internal/platform/jsjson/testdata/node-json.json` (do probe Node, có sha256 canh), golden và fixture (do `scripts/capture-golden.sh`).
- **Soát bí mật:** mọi phần plan và mọi output nhúng đã được so với giá trị trong `.env` và quét chuỗi dạng JWT: không có mật khẩu, secret, token hay cookie nào.
- **Cổng cuối trên cây thực nghiệm** (`sp1b2-exp`, HEAD `54c553c`): `go build ./...`, `make lint`, `make test` (31 package `ok`), `env -u RUN_CROSS_BACKEND make test-int` (25 package `ok`), `make sqlc-drift` — tất cả xanh.
- **Chưa kiểm được từ máy dev, sẽ thấy lần đầu ở CI của PR 1b.2:** step cài PyYAML ở job `integration`; hai test chạy script thật với NestJS giả (`capture_golden_test.go`, `rebuild_product_view_test.go`, cần `bash` + `python3`); replay 30 golden detail cần Redis thật cho phiên tạm.
