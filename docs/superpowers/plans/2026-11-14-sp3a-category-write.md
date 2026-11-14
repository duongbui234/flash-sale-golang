# SP3 lát 3a — Category write + replaydiff — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port bốn route ghi category (`POST /categories`, `PATCH /categories/:id`, `PATCH /categories/:id/move`, `DELETE /categories/:id`) sang Go, khớp Nest từng byte response và từng dòng DB, và dựng công cụ parallel replay (replaydiff) mà các lát 3b–3g sẽ dùng lại.

**Architecture:** Thêm phần ghi vào module có sẵn `internal/catalog/category` (sqlc cho câu cố định, `store_dynamic` cho UPDATE động, transaction có hạn kiểu Prisma theo ID-035, khoá advisory toàn cây theo ID-038). Kiểm chứng gồm ba lớp:
- app Nest offline tổng quát `scripts/probe/p-offline.mjs` chạy trên dist thật;
- golden offline `category-off-*` replay qua router Go trong CI;
- `test/shadow/replaydiff` chạy cùng kịch bản lên Nest và Go, mỗi bên một database có id tất định, so response và dump bảng.

**Tech Stack:** Go (chi, pgx v5, sqlc, squirrel), Node v24.15.0 trên dist NestJS 2026-10-03, Postgres, Redis DB 15.

**Spec:** `docs/superpowers/specs/2026-11-14-sp3-mutation-crud-design.md` (§3–§7). **Bằng chứng:** `docs/superpowers/research/2026-11-14-sp3-khao-sat.md` (KS3), probe mẫu `.superpowers/sdd/ks3/bang-chung/hop-dong/p-cat.mjs`, kết quả `ket-qua.jsonl`.

## Global Constraints

- Không ghi DB dev, không ghi Redis dev ngoài DB 15, không khởi động hay sửa NestJS (spec SP3 §0, luật dừng của spec SP2 §0).
- Thời gian ghi DB hay trả ra chỉ qua `Now()` tiêm vào (mặc định `clock.NowUTC`), cắt về mili giây. Riêng câu UPDATE `level` của move giữ `NOW()` phía server (spec §6.2).
- id hay `parentId` không phải uuid thì đưa **nguyên** xuống PG dạng `sqlc.arg(x)::text::uuid`, để PG ra 22P02 (500). Không tự kiểm uuid (spec §5).
- Mọi transaction của category tuân ID-035: `Acquire` với hạn `maxWait` (production 2 s, khác 10 s), tổng `timeout` (production 5 s, khác 300 s), lỗi hay quá hạn thì luôn `ROLLBACK` rồi mới trả kết nối.
- Khoá ID-038: `SELECT pg_advisory_xact_lock(hashtext('catalog.category_tree'))`, chuỗi literal hash **phía server**, là câu đầu tiên trong transaction của create và move.
- Database thử chỉ được sửa khi tên khớp `^schema_selftest_[0-9a-f]{12}$`.
- Không thêm dependency vào `go.mod`.
- `scripts/probe/p-auth-offline.mjs` và mọi golden `auth-*` không đổi.
- `routes.yaml` không đổi trong lát này. Mỗi route cắt ở PR riêng.
- Message DTO và message nghiệp vụ chép nguyên văn từ KS3 M1 §1.3–1.4 và corpus Node (Task 2). Không gõ tay message của class-validator.

## Review Focus

1. **`move` với id viết hoa của chính nó** (`newParentId` = `ID` viết hoa): phải ra 500 và DB không đổi như Nest, không được 400. So chuỗi `===` có phân biệt hoa thường → Task 6, test `TestMove_ChinhNoVietHoa_500KhongDoi`.
2. **Thân `{}` ở move** phải chuyển thành root (không phải 400), và **thân `{}` ở update** không được đổi `updated_at` → Task 6, test `TestMove_ThanRong_ThanhRoot`, `TestUpdate_ThanRong_KhongGhi`.
3. **Xoá category có product đã soft-delete** phải ra 500 (FK RESTRICT) chứ không 200 hay 409 → Task 6, test `TestDelete_ProductDaXoa_500`.
4. **Client ngắt kết nối giữa transaction** không được để transaction dở hay kết nối kẹt `idle in transaction` → Task 7, `khongHuyCtx` ngoài chuỗi guard; Task 4, test `TestTxHan_HetHan_RollbackVaTraKetNoi`.
5. **Hai move chéo đồng thời** không bao giờ tạo vòng, và đúng một bên nhận 400 → Task 6, test `TestMove_DuaCheo_KhongVong`.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/platform/jsquery/than.go` (sửa) | thêm `Optional` cho `FieldThan`, `MaxLengthThan`, `IsIntThan`, `IsBooleanThan` |
| `scripts/probe/p-category-dto.mjs` (mới) | corpus ValidationPipe cho 3 DTO category |
| `internal/platform/jsquery/testdata/category-dto.jsonl` (mới) | output của script trên |
| `internal/platform/pg/txhan.go` (mới) | transaction có hạn kiểu Prisma (ID-035), dùng chung từ SP3 |
| `internal/platform/pg/lock.go` (sửa) | thêm `AdvisoryXactLock` (chặn, không try) |
| `test/testdb/idtatdinh.go` (mới) | database thử có id tất định |
| `db/query/catalog/category.sql` (sửa) | câu ghi |
| `internal/catalog/category/store_dynamic.go` (mới) | UPDATE động có allowlist cột |
| `internal/catalog/category/service_ghi.go` (mới) | Create, Update, Move, Delete |
| `internal/catalog/category/dto.go`, `handler.go`, `module.go` (sửa) | schema thân, 4 handler, Mount, `Deps.Now`, `Deps.Env` |
| `cmd/api/wire_catalog.go` (sửa) | nối `Now`, `Env`, guard vào category |
| `scripts/probe/p-offline.mjs` (mới) | app Nest offline tổng quát |
| `test/golden/offline.go` (mới), `requests.yaml`, `scripts/capture-golden.sh` (sửa) | golden `category-off-*` |
| `test/shadow/replaydiff/*.go` (mới) | parallel replay |
| `cmd/api/replaydiff_test.go`, `cmd/api/golden_offline_test.go` (mới) | điểm chạy replaydiff, replay golden offline |
| `docs/nest-bugs.md`, `docs/intentional-diffs.md`, `docs/cutover-log.md` (sửa) | NB-059…NB-068, ID-038, runbook lát 3a |

---

### Task 1: Validator thân cho DTO category (`jsquery`)

**Files:**
- Modify: `internal/platform/jsquery/than.go`
- Test: `internal/platform/jsquery/than_test.go`

**Interfaces:**
- Produces:
  - `FieldThan.Optional bool`: khi `true` và giá trị là `jsbody.KieuUndefined` hay `jsbody.KieuNull`, bỏ qua **mọi** check của field (`@IsOptional` của class-validator: `value === null || value === undefined`).
  - `func MaxLengthThan(n int, msg string) CheckThan`: chuỗi, và độ dài isLength (UTF-16) ≤ n.
  - `func IsIntThan(msg string) CheckThan`: `typeof v === 'number' && Number.isInteger(v)`. `2147483648` qua; `1.5` và `"1"` không qua.
  - `func IsBooleanThan(msg string) CheckThan`: `v === true || v === false`.

- [ ] **Step 1: Viết test hỏng** `TestFieldThan_Optional_BoQuaNullVaUndefined` (field `Optional` với `IsStringThan("x must be a string")`: thân `{}`, `{"x":null}` qua; `{"x":5}` ra 400 `x must be a string`), `TestMaxLengthThan_UTF16` (255 ký tự `n` qua, 256 không qua, chuỗi 255 surrogate cặp không qua), `TestIsIntThan` (`1`, `-1`, `2147483648`, `1e3` qua; `1.5`, `"1"`, `true`, `null` không qua), `TestIsBooleanThan` (`true`, `false` qua; `"true"`, `0`, `null` không qua).
- [ ] **Step 2:** `go test ./internal/platform/jsquery -run 'Optional|MaxLength|IsInt|IsBoolean'` → FAIL (không biên dịch).
- [ ] **Step 3: Cài đặt.** Giữ panic "field không có CheckThan" cho field `Optional`.
- [ ] **Step 4:** Chạy lại → PASS. Chạy cả package (corpus auth vẫn xanh).
- [ ] **Step 5: Commit** `feat(jsquery): IsOptional, MaxLength, IsInt, IsBoolean cho schema thân (SP3 3a)`.

### Task 2: Corpus Node cho DTO category và schema của module

**Files:**
- Create: `scripts/probe/p-category-dto.mjs`, `internal/platform/jsquery/testdata/category-dto.jsonl`
- Modify: `internal/catalog/category/dto.go`
- Test: `internal/catalog/category/dto_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces (trong `package category`): `var schemaTao, schemaSua, schemaChuyen jsquery.SchemaThan`.

Script theo mẫu `scripts/probe/p-auth-dto.mjs`, chỉ nhóm `dto`, với `dto` ∈ `create | update | move` (nạp `CreateCategoryDto`, `UpdateCategoryDto`, `MoveCategoryDto` từ `backend/dist/modules/category/dto/`). Định dạng dòng giữ nguyên của `auth-dto.jsonl`. Tối thiểu 60 dòng `create`, 40 `update`, 15 `move`. Phải có mọi thân của KS3 M1 §1.4 (bảng Create, Update, Move), thêm:
- mỗi field nhận lần lượt `null`, `0`, `false`, `[]`, `{}`, `""`;
- key lạ;
- thân là mảng hay vô hướng;
- `name` có surrogate lẻ;
- `slug` `a--b`, `-a`, `a-`.

Thứ tự field và check (decorator dưới đứng trước):

| DTO | Field theo thứ tự, check theo thứ tự báo lỗi |
|---|---|
| create | `name`: MaxLength 255, MinLength 1, IsString · `slug`: Matches, MaxLength 255, MinLength 1, IsString · `parentId` (Optional): IsString · `iconUrl` (Optional): IsString · `position` (Optional): IsInt · `isActive` (Optional): IsBoolean |
| update | như create, bỏ `parentId`; mọi field Optional |
| move | `newParentId` (Optional): IsString |

Message của Matches là `Slug chỉ gồm a-z, 0-9, dấu -`. Message của các check khác lấy từ corpus, không gõ tay. Regex slug `^[a-z0-9]+(?:-[a-z0-9]+)*$` viết thành hàm so trên đơn vị UTF-16 (như `matKhauHopLe`).

- [ ] **Step 1:** Viết script, chạy `node scripts/probe/p-category-dto.mjs > internal/platform/jsquery/testdata/category-dto.jsonl` (Node v24.15.0, từ gốc repo). Kiểm: dòng `c-rong` có `msgJSON` = `"name must be shorter than or equal to 255 characters"` (khớp KS3 M1 §1.4).
- [ ] **Step 2: Viết test hỏng** `TestSchemaTao_KhopCorpusNode`, `TestSchemaSua_KhopCorpusNode`, `TestSchemaChuyen_KhopCorpusNode` (helper cùng logic `kiemSchemaCorpusDTO` của `internal/iam/auth/dto_test.go:90`, đọc file corpus mới; ngưỡng 60/40/15 dòng).
- [ ] **Step 3:** `go test ./internal/catalog/category -run KhopCorpusNode` → FAIL.
- [ ] **Step 4:** Khai ba schema trong `dto.go`.
- [ ] **Step 5:** Chạy lại → PASS.
- [ ] **Step 6: Commit** `feat(category): schema thân create/update/move khớp corpus Node (SP3 3a)`.

### Task 3: Database thử có id tất định

**Files:**
- Create: `test/testdb/idtatdinh.go`
- Test: `test/testdb/idtatdinh_test.go`

**Interfaces:**
- Produces:
  - `func TaoDatabaseIDTatDinh(t testing.TB) *DB`: như `TaoDatabaseCoSchema` rồi chạy SQL của spec §4.2 (sequence `public.thu_uuid_seq`, thay `public.uuid_generate_v7()`).
  - `func DatLaiIDTatDinh(ctx context.Context, conn interface{ Exec(context.Context, string, ...any) (pgconn.CommandTag, error) }) error`: kiểm `current_database()` khớp `^schema_selftest_[0-9a-f]{12}$`, rồi `ALTER SEQUENCE public.thu_uuid_seq RESTART`.
  - `const SQLIDTatDinh string`: đúng văn bản SQL của spec §4.2. `p-offline.mjs` giữ một bản chép, và test của Task 8 kiểm hai bản giống hệt.

- [ ] **Step 1: Test hỏng** `TestIDTatDinh_HaiDatabaseCungChuoi`: hai database, mỗi bên `SELECT public.uuid_generate_v7()` ba lần ⇒ cả hai ra `01a00000-0000-7000-8000-000000000001`, `…002`, `…003`; sau `DatLaiIDTatDinh` lại ra `…001`. `TestDatLaiIDTatDinh_TuChoiDBKhac`: kết nối tới database có tên khác mẫu ⇒ lỗi, không chạy ALTER.
- [ ] **Step 2:** `go test ./test/testdb -run IDTatDinh` → FAIL.
- [ ] **Step 3:** Cài đặt.
- [ ] **Step 4:** → PASS.
- [ ] **Step 5: Commit** `test(testdb): database thử có id tất định (SP3 QĐ3-3)`.

### Task 4: Transaction có hạn (`platform/pg`, ID-035) và khoá chặn

**Files:**
- Create: `internal/platform/pg/txhan.go`
- Modify: `internal/platform/pg/lock.go`
- Test: `internal/platform/pg/txhan_test.go`, `internal/platform/pg/txhan_integration_test.go`

**Interfaces:**
- Produces:
  - `type HanTx struct{ Cho, Tong time.Duration }` và `func HanTxTheoEnv(env string) HanTx` (production ⇒ `{2s, 5s}`, khác ⇒ `{10s, 300s}`; so đúng chữ `"production"`).
  - `type TxHan struct{…}` cài `Exec`, `Query`, `QueryRow` (thoả `DBTX` của sqlc, để `catalogdb.New(tx)` dùng được), cùng `Commit(ctx) error`, `Rollback(ctx) error`.
  - `func BatDauTxHan(ctx context.Context, pool *pgxpool.Pool, h HanTx, log *slog.Logger) (*TxHan, error)`.
  - `var ErrTxHetHan error`: câu hay COMMIT sau hạn ⇒ không gửi SQL, trả lỗi này (ra 500).
  - `func AdvisoryXactLock(ctx context.Context, tx interface{ Exec(context.Context, string, ...any) (pgconn.CommandTag, error) }, key string) error`: `SELECT pg_advisory_xact_lock(hashtext($1))`.

Hành vi chép từ `batDauDangKy` và `txDK` của `internal/iam/auth/store.go:185-…` (Acquire có hạn `Cho`, BEGIN dưới ctx gốc, hẹn giờ `Tong` từ lúc BEGIN xong, mutex quanh mọi thao tác, tới hạn thì ROLLBACK và trả kết nối, ROLLBACK lỗi thì huỷ kết nối và warn `nguon=hen_gio`). `iam/auth` **không đổi** trong lát này (gộp là việc sau).

- [ ] **Step 1: Test hỏng.** Unit: `TestHanTxTheoEnv`. Integration: `TestTxHan_PoolCan_QuaHanCho` (pool 1 kết nối đang bị giữ, `Cho` 200 ms ⇒ lỗi sau ≈ 200 ms, `pgx.QueryTracer` không thấy câu nào), `TestTxHan_HetHan_RollbackVaTraKetNoi` (`Tong` 100 ms, `pg_sleep(0.3)` ⇒ sau hạn `pg_stat_activity` không có kết nối `idle in transaction`, câu kế trả `ErrTxHetHan`), `TestAdvisoryXactLock_ChanTxThuHai` (tx 2 chờ tới khi tx 1 COMMIT).
- [ ] **Step 2:** `go test ./internal/platform/pg -run 'TxHan|HanTx|AdvisoryXactLock'` → FAIL.
- [ ] **Step 3:** Cài đặt.
- [ ] **Step 4:** → PASS (chạy integration với `DIRECT_URL`).
- [ ] **Step 5: Commit** `feat(pg): transaction có hạn kiểu Prisma (ID-035) và AdvisoryXactLock dùng chung`.

### Task 5: Câu SQL ghi của category (store)

**Files:**
- Modify: `db/query/catalog/category.sql` (rồi `sqlc generate`)
- Create: `internal/catalog/category/store_dynamic.go`
- Test: `internal/catalog/category/store_ghi_integration_test.go`, `internal/catalog/category/store_dynamic_test.go`

**Interfaces:**
- Produces (sqlc, mọi id là `sqlc.arg(x)::text::uuid`):
  - `GetCategoryByIDText(ctx, id string) (CatalogCategory, error)`;
  - `GetCategoryBySlug(ctx, slug string) (CatalogCategory, error)`;
  - `InsertCategory(ctx, InsertCategoryParams{Name, Slug string; IconUrl pgtype.Text; Position int64; IsActive bool; ParentID pgtype.Text; Level int32; CreatedAt, UpdatedAt pgtype.Timestamp}) (CatalogCategory, error)`: id lấy từ default của cột; `position` truyền int8 để PG tự báo tràn int4 (22003); `parent_id` truyền text (`""` ⇒ 22P02);
  - `InsertSelfClosure`, `CopyParentClosures(ctx, {NewID, ParentID string})`: chép đúng raw SQL `category.service.ts:56-60`;
  - `MoveDeleteOuterClosures`, `MoveInsertCrossClosures`, `MoveRecomputeLevels` (giữ `"updated_at" = NOW()`), `MoveSetParent(ctx, {ID string; ParentID pgtype.Text; UpdatedAt pgtype.Timestamp})`: chép đúng ba raw SQL `:153-185` của Nest;
  - `IsDescendant(ctx, {Ancestor, Descendant string}) (bool, error)`;
  - `CountLiveProducts(ctx, categoryID string) (int64, error)` (`deleted = 0`);
  - `CountDescendants(ctx, id string) (int64, error)` (`depth > 0`);
  - `DeleteCategory(ctx, id string) error`.
- Produces (`store_dynamic.go`): `func capNhatCategory(ctx context.Context, db catalogdb.DBTX, id string, cot []cotGhi, updatedAt time.Time) (catalogdb.CatalogCategory, error)`, với `type cotGhi struct{ Ten string; GiaTri any }`. Allowlist cột: `name, slug, icon_url, "position", is_active`; cột lạ ⇒ panic. `cot` rỗng ⇒ không UPDATE (bên gọi SELECT). Có cột ⇒ `UPDATE … SET <cột>, updated_at = $n WHERE id = $1::text::uuid RETURNING <10 cột>`.

- [ ] **Step 1: Test hỏng** (database `testdb.TaoDatabaseCoSchema` + seed cây KS3): `TestStore_CopyParentClosures_GiongNest` (thêm con dưới A1 ⇒ closure `A>con:2`, `A1>con:1`, `con>con:0`), `TestStore_MoveBaCau_GiongNest` (A1 → B ra đúng dòng `m-ok` của `ket-qua.jsonl`), `TestStore_MoveRecomputeLevels_NowUTC` (pool đặt `SET TimeZone='Asia/Ho_Chi_Minh'` ⇒ test **phải đỏ** với câu Nest, chứng minh self-test TimeZone là điều kiện cần; với `UTC` thì `updated_at` nằm trong `[giờ thật UTC trước, sau]`), `TestStore_InsertPositionTran_22003`, `TestStore_DeleteProductDaXoa_23503`, `TestCapNhatCategory_CotLaPanic`, `TestCapNhatCategory_KhongCot_KhongUpdate`.
- [ ] **Step 2:** `go test ./internal/catalog/category -run 'Store|CapNhat'` → FAIL.
- [ ] **Step 3:** Viết SQL, `make sqlc` (hoặc `sqlc generate`), viết `store_dynamic.go`. Cập nhật `db/ownership.yaml` nếu luật drift đòi.
- [ ] **Step 4:** → PASS; `make` target drift/CI arch (`go test ./test/arch`) xanh.
- [ ] **Step 5: Commit** `feat(category): câu ghi sqlc và UPDATE động (SP3 3a)`.

### Task 6: Service ghi (Create, Update, Move, Delete) và ID-038

**Files:**
- Create: `internal/catalog/category/service_ghi.go`
- Test: `internal/catalog/category/service_ghi_integration_test.go`, `internal/catalog/category/dua_integration_test.go`

**Interfaces:**
- Consumes: Task 4 (`BatDauTxHan`, `AdvisoryXactLock`, `HanTx`), Task 5.
- Produces:
  - `type Truong[T any] struct{ Co, Null bool; V T }`: field vắng (`Co=false`), `null` (`Co && Null`), có giá trị.
  - `type TaoCategory struct{ Name, Slug string; ParentID, IconURL Truong[string]; Position Truong[int64]; IsActive Truong[bool] }`.
  - `type SuaCategory struct{ Name, Slug, IconURL Truong[string]; Position Truong[int64]; IsActive Truong[bool] }`.
  - `func (s *service) Create(ctx context.Context, in TaoCategory) (*Category, error)`;
  - `func (s *service) Update(ctx context.Context, id string, in SuaCategory) (*Category, error)`;
  - `func (s *service) Move(ctx context.Context, id string, newParent Truong[string]) (*Category, error)`;
  - `func (s *service) Delete(ctx context.Context, id string) (string, error)`: trả `id` **thô**.
  - service mới cần `pool *pgxpool.Pool`, `now func() time.Time`, `han pg.HanTx`, `log *slog.Logger`: `newService` nhận thêm `cauHinhGhi{pool, now, han, log}`. Đường đọc giữ nguyên.

Lỗi nghiệp vụ dùng mẫu `loiKhongTimThay` (`service.go:73`), thêm `loiXungDot` (409, `Is` → `httpx.ErrConflict`) và `loiYeuCauSai` (400, `Is` → `httpx.ErrBadRequest`). Cả hai sentinel đã có ở `internal/platform/httpx/errmap.go:13-14`. Message chép nguyên KS3 M1 §1.4.

Thứ tự từng thao tác (spec §5, §6.1, §6.4):
- **Create:** slug (`GetCategoryBySlug` có ⇒ 409 `Slug đã tồn tại`); `ParentID.Co && !Null && V != ""` ⇒ tìm parent (vắng ⇒ 404 `Parent category không tồn tại`). **Lưu ý:** `""` không đi nhánh tìm parent mà đi thẳng vào INSERT với `parent_id = ''`, ra 22P02 (500). Tiếp theo: `BatDauTxHan`, `AdvisoryXactLock`, kiểm lại parent (vắng ⇒ 404 cùng message), INSERT (`level` = level parent + 1 đọc **sau khoá**), self closure, copy closures, COMMIT.
- **Update:** tồn tại (404 `Category không tồn tại`); `Slug.Co && !Null && V != "" && V != hiện tại` ⇒ kiểm trùng (409). Rồi `capNhatCategory` với các field `Co` (giá trị `null` ghi `NULL`, PG ra 23502 thì 500). Không cột nào ⇒ trả dòng hiện có, không UPDATE.
- **Move:** tồn tại (404 `Category không tồn tại`); `newParent` có giá trị và `V == id` (so chuỗi chính xác) ⇒ 400 `Không thể chuyển category thành parent của chính nó`; có giá trị ⇒ `IsDescendant(id, V)` ⇒ 400 `New parent nằm trong subtree của category này`, rồi parent mới tồn tại (404 `Parent mới không tồn tại`). **Truthy** theo JS: `""` coi như vắng (thành root). Tiếp theo: `BatDauTxHan`, `AdvisoryXactLock`, **kiểm lại** node, vòng, parent mới (cùng message và status), bốn câu move, `GetCategoryByIDText`, COMMIT.
- **Delete:** tồn tại (404); `CountLiveProducts > 0` ⇒ 409 `Category còn <n> sản phẩm, không thể xoá`; `CountDescendants > 0` ⇒ 409 `Category còn category con, xoá chúng trước`; `DeleteCategory` (không transaction, như Nest).

- [ ] **Step 0: Tạo file kỳ vọng.** Sinh `internal/catalog/category/testdata/ks3-hop-dong.jsonl` (commit) bằng `jq` từ `.superpowers/sdd/ks3/bang-chung/hop-dong/ca.jsonl`. Mỗi dòng gồm `ca, m, p, thanReq, status, msg, db` (thư mục `.superpowers` bị git bỏ qua nên phải chép ra). Thêm `thanReq` vào output của `p-cat.mjs` trước khi sinh.
- [ ] **Step 1: Test hỏng.** Mỗi ca của bảng Create/Update/Move/Delete (KS3 M1 §1.4) là một subtest của `TestService_GhiKhopKS3`, đọc `ks3-hop-dong.jsonl`. Subtest so `httpx.StatusFor(err)`, message và dump hai bảng (nhãn như `p-cat.mjs`). Thêm các test tên riêng:
  - `TestMove_ChinhNoVietHoa_500KhongDoi`;
  - `TestMove_ThanRong_ThanhRoot`;
  - `TestUpdate_ThanRong_KhongGhi` (`updated_at` giữ seed);
  - `TestDelete_ProductDaXoa_500`;
  - `TestDelete_IDVietHoa_TraIDTho`;
  - `TestMove_ChaHienTai_GhiUpdatedAtCayCon`;
  - `TestCreate_DuaSlug_Mot201MotLoi`: 2 goroutine × 20 lượt, đúng một dòng; bên thua ra 409 hoặc 500, cả hai đều chấp nhận như Nest.
  - Race (`dua_integration_test.go`): `TestMove_DuaCheo_KhongVong` (A→B ‖ B→A2, 50 lượt: không lượt nào có `A>B` cùng `B>A` trong closure; mỗi lượt đúng một lỗi 400 `New parent nằm trong subtree của category này`) và `TestCreate_DuaMove_ClosureDung` (create con dưới A1 ‖ move A1 → B, 50 lượt: closure của con luôn bằng closure của A1 cộng một tầng).
- [ ] **Step 2:** `go test ./internal/catalog/category -run 'Service_Ghi|Move_|Update_|Delete_|Create_'` → FAIL.
- [ ] **Step 3:** Cài đặt.
- [ ] **Step 4:** → PASS, kể cả `-race -count=3` cho hai test đua.
- [ ] **Step 5: Commit** `feat(category): service ghi và khoá cây ID-038 (SP3 3a)`.

### Task 7: Handler, Mount, wire

**Files:**
- Modify: `internal/catalog/category/handler.go`, `module.go`, `cmd/api/wire_catalog.go`, `cmd/api/hop_dong_route_guard_test.go`
- Test: `internal/catalog/category/handler_test.go`, `cmd/api/category_ghi_integration_test.go`

**Interfaces:**
- Consumes: Task 2 (schema), Task 6 (service).
- Produces: `Deps` thêm `Now func() time.Time`, `Env string` (NODE_ENV cho `HanTxTheoEnv`), `Log *slog.Logger`. Bốn handler `create`, `update`, `move`, `remove`. Mount đúng mẫu spec §3.2, bọc `khongHuyCtx` ngoài chuỗi guard: dời `khongHuyCtx` từ `internal/iam/auth/module.go` sang `internal/platform/guard` thành `guard.KhongHuyCtx`, cập nhật auth dùng bản mới và giữ test cũ của auth.

Handler: `jsbody.From(r.Context())` → `schema.Validate` → dựng `Truong` từ `Than.Lay` (`KieuUndefined` ⇒ vắng, `KieuNull` ⇒ null) → service → `httpx.WriteCreated` (create) hay `httpx.WriteOK`. Message thành công đúng bảng KS3 M1 §1.3. `Position` lấy từ `jsbody.Value.So()` ép `int64` (đã qua IsInt).

- [ ] **Step 1: Test hỏng.** `TestHopDongRouteGuard_KhopNest` thêm bốn route (401, CSRF 403, Permission 403 với USER và SELLER, đúng msg KS3 M1 §1.2). `TestCategoryGhi_RouterThat` (router thật trên database thử): mỗi ca của `testdata/ks3-hop-dong.jsonl` qua HTTP, so status, thân (thay id sinh bằng nhãn), dump. Thêm `c-than-text`, `c-than-urlenc`, `d-than-thua`.
- [ ] **Step 2:** `go test ./cmd/api -run 'HopDongRouteGuard|CategoryGhi'` → FAIL.
- [ ] **Step 3:** Cài đặt, nối wire (`Now` từ `routerDeps.Now`, `Env` từ `config.Env`).
- [ ] **Step 4:** → PASS; `go test ./...` (unit) xanh; `go test ./test/arch` xanh.
- [ ] **Step 5: Commit** `feat(category): bốn route ghi, guard và wire (SP3 3a)`.

### Task 8: App Nest offline tổng quát `p-offline.mjs`

**Files:**
- Create: `scripts/probe/p-offline.mjs`
- Test: `test/integration/probe_offline_test.go`

**Interfaces:**
- Produces (CLI):
  - `node scripts/probe/p-offline.mjs --module category --phuc-vu <cổng> --dieu-khien <cổng>`: in một dòng `{"sanSang":true,"cong":…,"congDieuKhien":…}`. Điều khiển giống `p-auth-offline.mjs`: `POST /__dieu-khien/dong-ho {"ms"}`, `POST /__dieu-khien/hang-doi {"uuid":[…]}`, `POST /__dieu-khien/xoa` (FLUSHDB DB 15 sau kiểm `db=15`; xoá dữ liệu module và nạp lại seed của module; `ALTER SEQUENCE public.thu_uuid_seq RESTART`), `GET /__dieu-khien/vet`.
  - `--chup <file.json>`: file `{"muc": <mục probe offline của requests.yaml>}`, in một dòng `{status, headers, body, dbSau}`.
  - `--kiem-golden`: replay mọi golden `category-off-*` đã commit, lệch ⇒ exit 1.
  - `--dua <file.json>`: `{"ten","song":[yêu cầu…],"lan":n}`, in mỗi lượt một dòng `{lan, status:[…], dbSau}`.
- Biến môi trường: `PROBE_DATABASE_URL` (database Go dựng; tên phải khớp mẫu), `PROBE_KHOA_DB15=da-giu`, `JWT_SECRET=ci-secret`. Vắng `PROBE_DATABASE_URL` thì tự dựng database có id tất định (chép SQL của `testdb.SQLIDTatDinh`) và DROP khi xong.
- Bảng module: `{ category: { controllers: [CategoryController], providers: [CategoryService], seed: 'test/testdb/seed/category-ks3.sql', bang: ['catalog.categories', 'catalog.category_closures'] } }`. Thêm `test/testdb/seed/category-ks3.sql` (cây seed của KS3, chép từ `SEED_SQL` của `p-cat.mjs`, kèm shop và hai product).

Dựng từ `.superpowers/sdd/ks3/bang-chung/hop-dong/p-cat.mjs` (app, guard, token, phiên) cộng đồng hồ ảo, hàng đợi và cổng điều khiển của `p-auth-offline.mjs:540-580, 2514-2580`. Token ADMIN, USER, SELLER ký bằng `ci-secret`, phiên `session:<sid>` đặt trong DB 15.

- [ ] **Step 1: Test hỏng** `TestProbeOffline_ChupKhopKS3` (bỏ qua báo to khi máy không có dist, như `canNestDistAuth`): chạy `--chup` cho các ca `c-root-ok`, `m-chinh-no-hoa`, `d-product-da-xoa`, `u-rong` ⇒ status và message trùng `testdata/ks3-hop-dong.jsonl`. `TestProbeOffline_IDTatDinh`: hai lượt `c-root-ok` liên tiếp có `xoa` ở giữa ⇒ cùng id `01a00000-0000-7000-8000-000000000001`. `TestProbeOffline_SQLIDTatDinh_TrungGo`: văn bản SQL trong script trùng `testdb.SQLIDTatDinh`. `TestProbeOffline_Dua_TaiTaoVong`: `--dua` move chéo 10 lượt ⇒ ≥ 1 lượt có vòng (ghi lại hành vi Nest; nếu 0 lượt thì báo, không đỏ).
- [ ] **Step 2:** `go test ./test/integration -run ProbeOffline` → FAIL.
- [ ] **Step 3:** Viết script.
- [ ] **Step 4:** → PASS. Ghi oracle: `node scripts/probe/p-offline.mjs --module category --dua <ca move chéo, lan 10>` > `internal/catalog/category/testdata/dua-move-nest.jsonl`.
- [ ] **Step 5: Commit** `feat(probe): app Nest offline tổng quát p-offline.mjs, module category (SP3 QĐ3-4)`.

### Task 9: Golden offline `category-off-*`

**Files:**
- Modify: `test/golden/requests.yaml`, `scripts/capture-golden.sh`
- Create: `test/golden/offline.go`, `test/golden/responses/category-off-*.json`, `cmd/api/golden_offline_test.go`
- Test: `test/golden/offline_test.go`

**Interfaces:**
- Consumes: Task 8 (`--chup`, `--kiem-golden`), Task 3, Task 7.
- Produces: mục `probe: offline` (trường `module: category`, `auth: ADMIN|USER|SELLER|""`, `csrf: true|false|lech`, `method`, `path`, `body`/`bodyB64`, `contentType`); golden ghi `"nguon": "probe:p-offline"` và `dbSau` (dump `bang` của module, id tất định). `func DocGoldenOffline(dir, tienTo string) ([]GoldenOffline, error)` trong `test/golden/offline.go`.

Một mục cho mỗi ca của KS3 M1 §1.4 (65), tên `category-off-<ca>`. `capture-golden.sh` gọi `--kiem-golden` trước khi ghi (như auth-off).

- [ ] **Step 1: Test hỏng** `TestGoldenOffline_ReplayRouterThat` (`cmd/api`): mỗi golden `category-off-*` qua router Go trên database `TaoDatabaseIDTatDinh` + seed module ⇒ status, header không volatile, thân, `dbSau` trùng; ≥ 65 golden. `TestDocGoldenOffline_TuChoiThieuDbSau`.
- [ ] **Step 2:** → FAIL.
- [ ] **Step 3:** Viết loader, mục yaml, nhánh của script; chụp: `CHI_MUC=category-off- scripts/capture-golden.sh`.
- [ ] **Step 4:** → PASS. `node scripts/probe/p-offline.mjs --module category --kiem-golden` exit 0.
- [ ] **Step 5: Commit** `test(golden): 65 golden offline category-off-* (SP3 3a)`.

### Task 10: replaydiff

**Files:**
- Create: `test/shadow/replaydiff/{ben.go,dump.go,chuanhoa.go,kichban.go,kichban3a.go,bang.go}`, `cmd/api/replaydiff_test.go`
- Test: `test/shadow/replaydiff/*_test.go`

**Interfaces:**
- Consumes: Task 3, Task 7 (router Go), Task 8 (`--phuc-vu`); dùng lại hàm xuất của `test/shadow/authdiff` (`GuiHTTP`, `DumpRedis`, các hàm chuẩn hoá), không sửa authdiff.
- Produces:
  - `type Bang struct{ Ten string; SapTheo []string }`;
  - `func DumpBang(ctx context.Context, pool *pgxpool.Pool, bs []Bang) (map[string][]map[string]string, error)` (mọi cột `::text`);
  - `func DemMoiBang(ctx context.Context, pool *pgxpool.Pool) (map[string]int64, error)` (mọi bảng thường của schema ứng dụng);
  - `func ThayNowServer(dump map[string][]map[string]string, cotThoiGian map[string][]string, dongHoAo time.Time, seed map[string]bool, cuaSo [2]time.Time) error`: giá trị không bằng đồng hồ ảo (định dạng `YYYY-MM-DD HH:MM:SS.mmm`), không thuộc seed, nằm trong cửa sổ ⇒ `<now-server>`; ngoài cửa sổ ⇒ lỗi;
  - `type BienThe struct{ Ten, Route string; Buoc []Buoc; DichDen YeuCau }`, `func KichBan3a() []BienThe`;
  - `func Chay(ctx, n *BenNest, g *BenGo, ds []BienThe, soCap int) BangKetQua` và `func (b BangKetQua) Dat(toiThieuRoute, toiThieuBienThe int) error`, `func (b BangKetQua) In(w io.Writer)`.
  - Điểm chạy `TestReplaydiff_3a` bật bằng `RUN_REPLAYDIFF=1` (Skip báo to nếu tắt), đòi `Dat(100, 5)` và in bảng theo route để dán vào PR cắt. Mỗi bên dùng `TaoDatabaseIDTatDinh` riêng; `Xoa` gọi `DatLaiIDTatDinh`.

Biến thể: mỗi ca của KS3 M1 §1.4, cộng ba chuỗi nhiều bước (spec §7.2): `create→move→delete`, `move hai tầng (A1→B rồi A→A1a lỗi rồi A→B)`, `update slug rồi create trùng slug cũ`. `soCap` = 5 cho mọi biến thể ⇒ mỗi route ≥ 100 cặp (create có 24 biến thể ⇒ 120 cặp; route nào thiếu 100 thì thêm biến thể khác dữ liệu, ví dụ `c-con-ok` dưới từng node seed).

- [ ] **Step 1: Test hỏng.** Unit: `TestThayNowServer_TrongCuaSo`, `TestThayNowServer_NgoaiCuaSoLaLoi`, `TestBangKetQua_Dat` (route 99 cặp ⇒ lỗi; biến thể 4 cặp ⇒ lỗi). Integration: `TestDumpBang_SapTheoKhoa`, `TestDemMoiBang_BatGhiNgoaiDanhSach` (INSERT vào `catalog.shops` ⇒ đếm đổi). `TestReplaydiff_PhatHienLech`: router Go giả trả `msg` khác cho `u-vang` ⇒ bảng có 1 diff, `Dat` lỗi.
- [ ] **Step 2:** → FAIL.
- [ ] **Step 3:** Cài đặt.
- [ ] **Step 4:** → PASS. Rồi `RUN_REPLAYDIFF=1 go test ./cmd/api -run TestReplaydiff_3a -v` ⇒ bốn route đều ≥ 100 cặp, 0 diff. Hồi quy `RUN_AUTHDIFF=1 go test ./cmd/api -run 'TestAuthdiff_2(a|b|c)'` ⇒ 0 diff.
- [ ] **Step 5: Commit** `feat(replaydiff): parallel replay response + dump DB, kịch bản 3a (SP3 §4.3)`.

### Task 11: Sổ lỗi, sai khác có chủ đích, runbook

**Files:**
- Modify: `docs/nest-bugs.md`, `docs/intentional-diffs.md`, `docs/cutover-log.md`, `docs/superpowers/specs/2026-11-14-sp3-mutation-crud-design.md` (mục "Ghi chú sau plan": transaction category tuân ID-035 qua `pg.BatDauTxHan`; `khongHuyCtx` dời sang `guard.KhongHuyCtx`; cùng mọi lệch khác phát hiện khi làm)

Cấp số theo KS3 M2 §2.4: a NB-059, b NB-060, c NB-061, d NB-062, e NB-063 (không port → ID-038), f NB-064, g NB-065, h NB-066, i NB-067, j NB-068. Mỗi dòng đủ cột như NB-052…NB-058: test khoá phía Go (tên test của Task 5–7), golden `category-off-*`, biến thể replaydiff. ID-038: khoá cây, cửa sổ strangler (spec §6.4), test `TestMove_DuaCheo_KhongVong`, `TestCreate_DuaMove_ClosureDung`, oracle `dua-move-nest.jsonl`. `docs/cutover-log.md` thêm mục "Lát 3a: category write" (cổng route ghi spec §4.4, lệnh replaydiff và golden, smoke trước/sau HUP chỉ đường không ghi DB, thứ tự cắt create → update → delete → move).

- [ ] **Step 1:** Viết các dòng.
- [ ] **Step 2:** Kiểm mọi tên test và golden nhắc tới đều tồn tại: `go test ./... -list '.*' | grep -c` cho từng tên, `ls test/golden/responses/category-off-*`.
- [ ] **Step 3: Commit** `docs(sp3a): NB-059…NB-068, ID-038, runbook cắt category`.

### Task 12: Cổng PR lát

- [ ] **Step 1:** `go test ./...` (unit), `go test -tags integration ./...` hay lệnh CI tương ứng trong `Makefile` ⇒ xanh.
- [ ] **Step 2:** `RUN_REPLAYDIFF=1` và `RUN_AUTHDIFF=1` như Task 10 Step 4 ⇒ 0 diff; dán bảng vào mô tả PR.
- [ ] **Step 3:** `git diff master -- routes.yaml scripts/probe/p-auth-offline.mjs` rỗng.
- [ ] **Step 4:** Push nhánh, mở PR lát 3a (body có bảng replaydiff, danh sách NB/ID, DoD spec §7.3).
