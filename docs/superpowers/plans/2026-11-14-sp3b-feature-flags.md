# SP3 lát 3b — Feature-flags admin + bootstrap — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Port 5 route admin feature-flags (`GET`, `GET :name`, `POST`, `PATCH :name`, `DELETE :name`) và `GET /feature-flags/bootstrap` sang Go, khớp Nest từng byte response, từng dòng DB và audit, từng message Pub/Sub; mỗi lần Go ghi thì xoá được L1 của Nest (nguy cơ #5).

**Architecture:**
- **Module mới** `internal/featureflag`: store sqlc, service, `invalidate.go` (`HDEL` rồi `PUBLISH`), `evaluator.go`, handler.
- **Kiểm chứng** dùng lại công cụ 3a:
  - mục `feature-flags` trong `p-offline.mjs`;
  - golden `feature-flags-off-*`;
  - replaydiff `KichBan3b`.
- **Phần mới cho 3b:** so audit và Pub/Sub, cùng test kiểm chéo "Go ghi ⇒ L1 Nest bị xoá".

**Tech Stack:** Go (chi, pgx v5, sqlc, go-redis), Node v24.15.0 trên dist NestJS 2026-10-03, Postgres, Redis DB 15.

**Spec:** `docs/superpowers/specs/2026-11-14-sp3-mutation-crud-design.md` §9 (cùng §4). **Bằng chứng:** `docs/superpowers/research/2026-11-14-sp3b-khao-sat.md` (KS3b); probe `.superpowers/sdd/ks3b/bang-chung/p-ff.mjs`; kết quả `kq.jsonl`, `ket-qua-n.jsonl`.

## Global Constraints

- Không ghi DB dev, không ghi Redis dev ngoài DB 15. **Không publish lên kênh `feature-flags:invalidate` mặc định** từ bất kỳ test hay probe nào: mọi test và probe dùng kênh `ks3b-…` riêng (spec §9.7 điểm 1).
- Thời gian ghi DB và thời gian trả ra (`evaluatedAt`) chỉ qua `Now()` tiêm vào, cắt về ms. Không có `NOW()` phía server trong lát này.
- id flag do DB sinh (`uuid_generate_v7()`); Go không tự sinh id (spec §4.2).
- Payload `PUBLISH` đúng byte: `{"flagName":"<name>","version":<n>,"action":"updated"|"deleted"}`. Create ⇒ `version` 1, `updated`. Update ⇒ version mới, `updated`. Delete ⇒ `before.version + 1`, `deleted` (spec §9.4).
- Kênh lấy từ env `FEATURE_FLAGS_PUBSUB_CHANNEL`, mặc định `feature-flags:invalidate`; hash L2 là `feature-flags:cache`.
- Update và delete **không** dùng transaction, giữ đúng thứ tự câu lệnh của Nest (spec §9.4).
- Message DTO lấy từ corpus Node (Task 2), message nghiệp vụ chép nguyên văn từ KS3b. Không gõ tay message class-validator.
- Không thêm dependency vào `go.mod`. `routes.yaml` không đổi trong lát. `p-auth-offline.mjs`, golden `auth-*` và `category-*` không đổi.
- Database thử chỉ được sửa khi tên khớp `^schema_selftest_[0-9a-f]{12}$`.

## Review Focus

1. **`PUBLISH` lỗi sau khi DB đã ghi** ⇒ 500, DB vẫn ghi, audit vẫn có (như Nest). `HDEL` lỗi ⇒ chỉ warn, vẫn 2xx → Task 5, `TestGhi_PublishLoi_500SauGhi`, `TestGhi_HDELLoi_VanThanhCong`.
2. **PATCH có field optional `null` mà flag vắng** ⇒ 500, không 404 → Task 5, `TestUpdate_NullTruongKhongNull_500KeCaVang`.
3. **GET `:name` gặp lỗi PG (NUL)** ⇒ 200 `{data: null}`, không 500 → Task 5, `TestGet_LoiPG_TraNull`.
4. **Bootstrap với token hỏng, refresh hay hết hạn** ⇒ coi như ẩn danh, 200, không 401 → Task 6, test và golden `feature-flags-off-b-*`.
5. **Test hay probe vô tình dùng kênh mặc định** ⇒ phải từ chối chạy → Task 8, `p-offline.mjs` thoát 2; Task 4, `TestInvalidator_KenhRong_Panic`.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/platform/jsquery/than.go` (sửa) | `IsArrayThan`, `EachIsStringThan`, `MinThan`, `MaxThan` |
| `scripts/probe/p-feature-flag-dto.mjs`, `internal/platform/jsquery/testdata/feature-flag-dto.jsonl` (mới) | corpus ValidationPipe 2 DTO |
| `db/query/featureflag/feature_flag.sql`, `sqlc.yaml` (sửa), `internal/featureflag/db/*` (sinh) | câu SQL |
| `internal/featureflag/dto.go` | schema thân, chuyển thân ⇒ input |
| `internal/featureflag/invalidate.go` | `HDEL` + `PUBLISH` |
| `internal/featureflag/service.go` | List, Get, Create, Update, Delete |
| `internal/featureflag/evaluator.go`, `bootstrap.go` | `evaluateFlag`, `hashBucket`, Bootstrap |
| `internal/platform/authn/token.go` (sửa) | `DocAccessBestEffort` |
| `internal/platform/audit/audit.go` (sửa) | `Muc.OldValue` |
| `internal/platform/config` (sửa) | `FeatureFlagsPubSubChannel` |
| `internal/featureflag/handler.go`, `module.go`, `cmd/api/wire_featureflag.go` | handler, Mount, wire |
| `test/testdb/seed/feature-flags-ks3b.sql` | 5 flag DEFAULT id cố định + `ks_a`, `ks_b`, `ks_kill` |
| `scripts/probe/p-offline.mjs` (sửa) | mục `feature-flags`, chặn kênh mặc định, warm L1 khi `xoa`, `cho-audit`, header `authorization` thô |
| `test/golden/offline.go` (sửa), `test/golden/offline/feature-flags-*` | `MucOffline.Authorization`, `GoldenOffline.Pub`; golden |
| `test/shadow/replaydiff/*.go` (sửa), `cmd/api/replaydiff_test.go` (sửa) | `KichBan3b`, so Pub/Sub, chờ audit, `evaluatedAt` |
| `cmd/api/featureflag_xuyen_test.go` | kiểm chéo backend |
| `docs/nest-bugs.md`, `docs/intentional-diffs.md`, `docs/cutover-log.md` | NB-069…, ID-039, runbook 3b |

---

### Task 1: Validator mảng và số (`jsquery`)

**Files:** Modify `internal/platform/jsquery/than.go`; Test `internal/platform/jsquery/than_test.go`.

**Interfaces — Produces:**
- `func IsArrayThan(msg string) CheckThan`: đúng `Array.isArray`.
- `func EachIsStringThan(msg string) CheckThan`: không phải mảng ⇒ lỗi (class-validator `each` trên giá trị không phải mảng thì kiểm chính giá trị); mảng ⇒ mọi phần tử là chuỗi.
- `func MinThan(n float64, msg string) CheckThan`, `func MaxThan(n float64, msg string) CheckThan`: `typeof v === 'number' && v >= n` (hay `<=`). Chuỗi `"5"` không qua.

- [x] **Step 1: Test hỏng.**
  - `TestIsArrayThan`: `[]`, `["a"]` qua; `"u1"`, `{}`, `null` không qua.
  - `TestEachIsStringThan`: `[]`, `["x","x"]` qua; `[1]`, `[null]`, `"u1"` không qua.
  - `TestMinMaxThan`: Min 0 với `0`, `100` qua; `-1`, `"5"` không qua. Max 100 với `100` qua; `101`, `"5"` không qua.
- [x] **Step 2:** `go test ./internal/platform/jsquery -run 'IsArray|EachIsString|MinMax'` → FAIL (chưa biên dịch).
- [x] **Step 3:** Cài đặt bốn check.
- [x] **Step 4:** Chạy lại cả package → PASS; corpus auth và category vẫn xanh.
- [x] **Step 5: Commit** `feat(jsquery): IsArray, each IsString, Min, Max cho schema thân (SP3 3b)`.

### Task 2: Corpus Node cho DTO feature-flag và schema

**Files:** Create `scripts/probe/p-feature-flag-dto.mjs`, `internal/platform/jsquery/testdata/feature-flag-dto.jsonl`, `internal/featureflag/dto.go`; Test `internal/featureflag/dto_test.go`.

**Interfaces:**
- Consumes: Task 1.
- Produces (`package featureflag`):
  - `var schemaTao, schemaSua jsquery.SchemaThan`;
  - `type Truong[T any] struct{ Co, Null bool; V T }`;
  - `type TaoFlag struct{ Name string; Description Truong[string]; Enabled, ClientVisible, KillSwitch Truong[bool]; Rollout Truong[int64]; UserIDs, Roles Truong[[]string] }`;
  - `type SuaFlag struct{ ExpectedVersion int64; Description Truong[string]; Enabled, ClientVisible, KillSwitch Truong[bool]; Rollout Truong[int64]; UserIDs, Roles Truong[[]string] }`;
  - `func taoTuThan(jsquery.Than) TaoFlag`, `func suaTuThan(jsquery.Than) SuaFlag`.

Script theo mẫu `scripts/probe/p-category-dto.mjs`: nạp `CreateFeatureFlagDto`, `UpdateFeatureFlagDto` từ `backend/dist/modules/admin/dto/feature-flag.dto.js`, cùng định dạng dòng.

Nội dung corpus:
- mọi thân trong bảng KS3b §1.2;
- ma trận mỗi field × giá trị (`null`, `0`, `-1`, `1.5`, `100`, `101`, `2147483648`, `"5"`, `"true"`, `true`, `[]`, `[1]`, `[null]`, `["x","x"]`, `{}`, `""`, NUL, chuỗi 64/65 ký tự `a`, `"abc\n"`);
- thân là mảng hay vô hướng; key lạ.

Ngưỡng tối thiểu: 120 dòng `create`, 100 dòng `update`.

Ca có kỳ vọng ghi tay (lệch ⇒ exit 1):

| Thân | Kỳ vọng |
|---|---|
| `c-rong` `{}` | `name must be lowercase snake_case, start with letter, 3-64 chars` |
| `c-rollout-chuoi` | `rolloutPercentage must not be greater than 100` |
| `u-thieu-version` | `expectedVersion must not be less than 1` |
| `u-name` | `property name should not exist` |

Regex `name` `^[a-z][a-z0-9_]{2,63}$` viết thành hàm trên `[]uint16`.

`Rollout` và `ExpectedVersion` là `int64` (đã qua IsInt), **không** chặn > int32: ca đó để PG hoặc Prisma ra 500 (Task 3, Task 5).

- [x] **Step 1:** Viết script, chạy với Node v24.15.0 từ gốc repo, ghi ra file corpus. Exit 0.
- [x] **Step 2: Test hỏng** `TestSchemaTao_KhopCorpusNode`, `TestSchemaSua_KhopCorpusNode` (cùng helper corpus của `internal/catalog/category/dto_test.go`, ngưỡng 120/100), `TestTaoTuThan_NullVaVang` (`description: null` ⇒ `Co && Null`; vắng ⇒ `!Co`).
- [x] **Step 3:** `go test ./internal/featureflag -run 'KhopCorpus|TuThan'` → FAIL.
- [x] **Step 4:** Khai schema và hai hàm chuyển.
- [x] **Step 5:** Chạy lại → PASS.
- [x] **Step 6: Commit** `feat(featureflag): schema thân create/update khớp corpus Node (SP3 3b)`.

### Task 3: Store sqlc và seed

**Files:**
- Create: `db/query/featureflag/feature_flag.sql`, `test/testdb/seed/feature-flags-ks3b.sql`, `internal/featureflag/store_integration_test.go`.
- Modify: `sqlc.yaml` (mục `featureflagdb` theo mẫu `catalogdb`; kiểu uuid và timestamp như khối đã có).

**Interfaces — Produces (package `featureflagdb`):**
- `ListFlags`: `ORDER BY name`.
- `GetFlagByName(name text)`.
- `InsertFlag(name, description *text, enabled, rollout_percentage int4, allowed_user_ids, allowed_roles text[], client_visible, kill_switch, luc timestamp, user_id text::uuid) RETURNING *`.
- `UpdateFlagVersioned`: `set_*` + `CASE` cho 7 cột như `UpdateCategory`, cộng `version = version + 1`, `updated_at = luc`, `updated_by_id`; `WHERE name = $ AND version = $expected::bigint`; trả số dòng.
- `DeleteFlagByName`: trả số dòng.

Mọi câu trả cột theo thứ tự trường Prisma: `id, name, description, enabled, rollout_percentage, allowed_user_ids, allowed_roles, client_visible, kill_switch, version, created_at, updated_at, created_by_id, updated_by_id`.

Hai cột int phải đi qua `bigint` rồi để PG ép về `int4`, để giá trị > int32 ra lỗi PG (22003), không tràn ở phía Go.

Seed:
- xoá `platform.audit_logs` và `platform.feature_flags`, rồi INSERT 8 dòng: 5 flag DEFAULT với nội dung `feature-flags.defaults.ts` và id `01900000-0000-7000-8000-0000000ffd01…05`, cộng `ks_a`, `ks_b`, `ks_kill` như KS3b;
- `created_at` = `updated_at` = `2026-01-01 00:00:00`, người tạo là `SYS`.

- [x] **Step 1: Test hỏng** `TestStore_UpdateVersioned_DieuKienVersion` (version lệch ⇒ 0 dòng, khớp ⇒ 1 dòng và version + 1), `TestStore_Insert_TrungTen_23505`, `TestStore_Insert_NUL_22021`, `TestStore_Update_VersionTranInt32_22003` (database thử, seed mới).
- [x] **Step 2:** `go test ./internal/featureflag -run TestStore` → FAIL.
- [x] **Step 3:** Viết câu SQL và seed, rồi chạy `make sqlc`.
- [x] **Step 4:** Chạy lại → PASS; `go test ./db/...` và test kiến trúc (ownership) xanh.
- [x] **Step 5: Commit** `feat(featureflag): câu sqlc và seed KS3b (SP3 3b)`.

### Task 4: Invalidator, cấu hình kênh, audit có `OldValue`

**Files:**
- Create: `internal/featureflag/invalidate.go`.
- Modify: `internal/platform/config/config.go`, `internal/platform/audit/audit.go`.
- Test: `internal/featureflag/invalidate_test.go`, `internal/platform/audit/audit_test.go`.

**Interfaces — Produces:**
- `cfg.FeatureFlagsPubSubChannel string`: env `FEATURE_FLAGS_PUBSUB_CHANNEL`, mặc định `feature-flags:invalidate`.
- `type Invalidator struct{ rdb *goredis.Client; kenh string; log *slog.Logger }`.
- `func NewInvalidator(rdb *goredis.Client, kenh string, log *slog.Logger) *Invalidator`: kênh rỗng ⇒ panic.
- `func (iv *Invalidator) Xoa(ctx context.Context, name string, version int64, action string) error`:
  - `HDEL feature-flags:cache name`: lỗi ⇒ warn rồi đi tiếp;
  - `PUBLISH`: lỗi ⇒ trả lỗi.
- `audit.Muc.OldValue json.RawMessage`: mask như `NewValue`; nil ⇒ NULL.

- [x] **Step 1: Test hỏng.**
  - `TestInvalidator_PayloadDungByte`: miniredis hay Redis DB 15 subscribe kênh thử; `Xoa(ctx,"ks_a",2,"updated")` nhận đúng `{"flagName":"ks_a","version":2,"action":"updated"}` và field `ks_a` trong hash đã bị xoá.
  - `TestInvalidator_HDELLoi_VanPublish`.
  - `TestInvalidator_PublishLoi_TraLoi`.
  - `TestInvalidator_KenhRong_Panic`.
  - `TestConfig_KenhMacDinh`.
  - `TestBo_Ghi_OldValueMask`.
- [x] **Step 2:** Chạy các test → FAIL.
- [x] **Step 3:** Cài đặt.
- [x] **Step 4:** Chạy lại → PASS; `go test ./internal/platform/...` xanh (audit của auth không đổi: `OldValue` nil ⇒ NULL).
- [x] **Step 5: Commit** `feat(featureflag): invalidate HDEL+PUBLISH, kênh cấu hình, audit oldValue (SP3 3b)`.

### Task 5: Service admin (List, Get, Create, Update, Delete)

**Files:** Create `internal/featureflag/service.go`; Test `internal/featureflag/service_integration_test.go`.

**Interfaces:**
- Consumes: Task 2 (`TaoFlag`, `SuaFlag`), Task 3, Task 4.
- Produces:
  - `type Flag struct{ ID, Name string; Description *string; Enabled bool; RolloutPercentage int32; AllowedUserIDs, AllowedRoles []string; ClientVisible, KillSwitch bool; Version int32; CreatedAt, UpdatedAt time.Time; CreatedByID, UpdatedByID string }`, có `MarshalJSON` theo thứ tự key Prisma, ngày ISO có ms và `Z`, mảng NULL ⇒ `[]`.
  - `type Service struct{…}`, `func NewService(pool *pgxpool.Pool, rdb *goredis.Client, iv *Invalidator, au *audit.Bo, now func() time.Time, log *slog.Logger) *Service`.
  - `List(ctx) ([]Flag, error)`.
  - `Get(ctx, name) (*Flag, error)`: lỗi PG ⇒ `nil, nil` kèm warn.
  - `Create(ctx, user string, in TaoFlag, ng audit.Nguon) (Flag, error)`.
  - `Update(ctx, name, user string, in SuaFlag, ng audit.Nguon) (Flag, error)`.
  - `Delete(ctx, name, user string, ng audit.Nguon) error`.
  - Lỗi nghiệp vụ: `loiKhongThay` (404 `Feature flag "<name>" not found`), `loiLechVersion` (409 `Version mismatch: expected X, got Y. Refresh và thử lại.`).

Thứ tự câu lệnh theo spec §9.4. Update có field `Co && Null` ở 6 cột NOT NULL ⇒ trả lỗi 500 **trước** SELECT before (ra cùng status như Nest; không ghi, không audit, không publish).

Audit:
- `new_value` và `old_value` là JSON 10 khoá `id, name, description, enabled, rolloutPercentage, allowedUserIds, allowedRoles, clientVisible, killSwitch, version`;
- update có before vắng (bị xoá giữa chừng) ⇒ `OldValue` nil.

Kill switch đổi `enabled` ⇒ `log.Warn` với message `Kill switch flag "<name>" toggled to <bool> by user <id>`.

- [x] **Step 1: Test hỏng** (database thử có id tất định, seed Task 3, Redis DB 15, kênh thử):
  - `TestCreate_ToiThieu_GhiAuditVaPublish`: DB, audit `feature_flag.created`, payload `version` 1 `updated`.
  - `TestCreate_TrungTen_500` (23505, không audit, không publish).
  - `TestUpdate_Ok_TangVersion`.
  - `TestUpdate_ChiExpectedVersion_VanTangVersion`.
  - `TestUpdate_LechVersion_409Message`: `ks_b` v3, gửi 1 ⇒ `Version mismatch: expected 1, got 3. Refresh và thử lại.`.
  - `TestUpdate_Vang_404`.
  - `TestUpdate_NullTruongKhongNull_500KeCaVang`.
  - `TestUpdate_DescriptionNull_GhiNULL`.
  - `TestDelete_Ok_PayloadVersionBeforeCong1`: `ks_b` v3 ⇒ `version` 4 `deleted`.
  - `TestDelete_Vang_404KhongAudit`.
  - `TestGet_Vang_Nil`.
  - `TestGet_LoiPG_TraNull` (`a\x00b`).
  - `TestList_SapTheoTen`.
  - `TestGhi_PublishLoi_500SauGhi`.
  - `TestGhi_HDELLoi_VanThanhCong`.
  - `TestUpdate_DuaCungVersion` (2 goroutine × 20 lượt: đúng một thành công và một 409, một audit, một publish).
  - `TestCreate_DuaTrungTen`.
- [x] **Step 2:** `go test ./internal/featureflag -run 'Create|Update|Delete|Get|List|Ghi'` → FAIL.
- [x] **Step 3:** Cài đặt `Flag`, `Service`.
- [x] **Step 4:** Chạy lại với `-race -count=3` → PASS.
- [x] **Step 5: Commit** `feat(featureflag): service admin create/update/delete/list/get (SP3 3b)`.

### Task 6: Evaluator và bootstrap

**Files:**
- Create: `internal/featureflag/evaluator.go`, `internal/featureflag/bootstrap.go`.
- Modify: `internal/platform/authn/token.go`.
- Test: `internal/featureflag/evaluator_test.go`, `internal/platform/authn/token_test.go`.

**Interfaces — Produces:**
- `type DanhTinh struct{ UserID string; UserIDTruthy, UserIDLaChuoi bool; Role string; RoleTruthy, RoleLaChuoi bool }`: `UserID`/`Role` là `String(v)` của JS; `Truthy` theo JS; `LaChuoi` để mô phỏng `includes` so `===`.
- `func DocAccessBestEffort(secret, raw string, now time.Time) (DanhTinh, bool)` (trong `authn`): dùng `xacMinhJWS` và cùng luật `exp`/`nbf` số thực như `DocRefresh`; bắt buộc `tokenType === "access"`.
- `func hashBucket(name, userID string) int`: SHA-256 của `name + ":" + userID`, 8 hex đầu ⇒ `uint32` ⇒ `% 100`.
- `func danhGia(f *Flag, d DanhTinh) bool`: đúng thứ tự 7 bước của `feature-flags.evaluator.ts`.
- `func (s *Service) Bootstrap(ctx context.Context, d DanhTinh) (map[string]bool, []string, error)`: map kèm thứ tự key theo `name`.

- [x] **Step 1: Test hỏng.**
  - `TestHashBucket_KhopNode`: bảng ≥ 20 cặp `(name, userId) ⇒ bucket` sinh bằng một lệnh `node -e` dùng `hashBucket` của dist, dán vào test kèm lệnh sinh.
  - `TestDanhGia_ThuTu`: flag `nil` ⇒ false; tắt ⇒ false; userId trong allowlist ⇒ true; role ⇒ true; 100 ⇒ true; 30 + userId ⇒ theo bucket; 30 không userId ⇒ false; userId `""` ⇒ không truthy.
  - `TestDocAccessBestEffort`: hợp lệ; hết hạn; sai secret; refresh token; thiếu `tokenType`; `sub` là số ⇒ `UserIDLaChuoi` false.
- [x] **Step 2:** Chạy → FAIL.
- [x] **Step 3:** Cài đặt.
- [x] **Step 4:** Chạy lại → PASS.
- [x] **Step 5: Commit** `feat(featureflag): evaluator, hashBucket, bootstrap và JWT best-effort (SP3 3b)`.

### Task 7: Handler, Mount, wire

**Files:**
- Create: `internal/featureflag/handler.go`, `internal/featureflag/module.go`, `cmd/api/wire_featureflag.go`.
- Modify: `cmd/api/wire.go`, `cmd/api/hop_dong_route_guard_test.go` (nếu bảng route cần mục mới).
- Test: `cmd/api/featureflag_integration_test.go`.

**Interfaces:**
- Consumes: Task 5, Task 6.
- Produces: `featureflag.New(featureflag.Deps{DB, Redis, Guards, Now, Env, Logger, Audit, Kenh, JWTSecret}) *Module`, `(*Module).Mount(r chi.Router)`.

Mount:
- ghi: `r.With(guard.KhongHuyCtx, guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.FeatureFlagManage)))`;
- GET admin: `guards.Protected(guard.JWTLai(), guard.Perm(authz.FeatureFlagManage))`;
- `GET /feature-flags/bootstrap`: `guards.Public()`.

Thân thành công:
- admin: `{success, data: {data: …}, msg}`; list thêm `total`;
- bootstrap: `{success, data: {flags, evaluatedAt}, msg}`;
- DELETE: 204, không thân, không `Content-Type`.

`audit.NguonTu(r)` đọc trước service.

- [x] **Step 1: Test hỏng** `TestFeatureFlag_RouterThat` (router thật, database thử, kênh thử). Bảng ca:
  - 401 không token;
  - 403 CSRF;
  - 403 `Permission denied: USER lacks 'feature_flag:manage'`;
  - ADMIN GET không CSRF ⇒ 200;
  - create 201;
  - DELETE 204 với header rỗng đúng như trên;
  - `%FF` ⇒ 400 `Failed to decode param '%FF'`;
  - `/admin/feature-flags/` ⇒ 200 danh sách;
  - bootstrap ẩn danh và có token.
- [x] **Step 2:** `go test ./cmd/api -run TestFeatureFlag_RouterThat` → FAIL.
- [x] **Step 3:** Cài đặt; chạy `TestHopDongRouteGuard_KhopNest` (thêm 6 route nếu bảng đòi).
- [x] **Step 4:** Chạy lại → PASS; `go test ./cmd/api` xanh.
- [x] **Step 5: Commit** `feat(featureflag): handler, mount, wire 6 route (SP3 3b)`.

### Task 8: `p-offline.mjs` mục `feature-flags`

**Files:**
- Modify: `scripts/probe/p-offline.mjs`, `test/golden/offline.go`.
- Test: `test/integration/p_offline_featureflag_test.go`.

**Interfaces — Produces:**
- `MucOffline.Authorization *string` (`json:"authorization,omitempty"`): khi có, thay header `authorization` do `auth` sinh; dùng cho bootstrap token hỏng.
- `GoldenOffline.Pub []string` (`json:"pub,omitempty"`).
- Mục `MODULE['feature-flags']`:
  - controllers: `FeatureFlagsAdminController`, `FeatureFlagsPublicController`;
  - providers thật: Service, Repository, Cache, PubSub, AuditService; metrics giả;
  - `seed: 'feature-flags-ks3b.sql'`;
  - `bang`: `platform.feature_flags` (`name`), `platform.audit_logs` (`created_at`, `id`).
- Chế độ:
  - `--kiem-golden` và `--ghi-golden` so thêm `pub`;
  - `--phuc-vu` thêm điều khiển `cho-audit` (chờ mọi promise audit đang chạy);
  - `xoa` warm lại L1.

Quy tắc:
- `FEATURE_FLAGS_PUBSUB_CHANNEL` vắng hay bằng `feature-flags:invalidate` ⇒ `sai(...)`, exit 2, trước mọi I/O.
- `--chup`/`--ghi-golden` tự đặt kênh `ks3b-<hex>` riêng của tiến trình.
- AuditService bọc bằng lớp con giữ promise của `prisma.auditLog.create` để chờ được.
- Golden: `evaluatedAt` trong thân thay bằng `<now>`.

- [x] **Step 1: Test hỏng** `TestPOffline_FeatureFlag_TuChoiKenhMacDinh` (exit 2, không tạo database), `TestPOffline_FeatureFlag_XoaWarmL1` (`--phuc-vu`: GET `ks_a`, sửa DB qua điều khiển `xoa` với seed mới, GET lại ⇒ giá trị seed, không giá trị cũ).
- [x] **Step 2:** Chạy → FAIL.
- [x] **Step 3:** Cài đặt.
- [x] **Step 4:** Chạy lại → PASS; `node scripts/probe/p-offline.mjs --module category --kiem-golden` vẫn 65/65.
- [x] **Step 5: Commit** `feat(probe): p-offline mục feature-flags, chặn kênh mặc định, cho-audit (SP3 3b)`.

### Task 9: Golden offline `feature-flags-off-*`

**Files:**
- Create: `test/golden/offline/feature-flags.muc.jsonl`, `test/golden/offline/feature-flags-off-*.json`.
- Modify: `cmd/api/golden_offline_test.go`.

**Interfaces — Consumes:** Task 7, Task 8.

Danh sách mục:
- mọi ca đơn của `kq.jsonl` và `ket-qua-n.jsonl` (bỏ ca chuỗi có bước SQL ngoài luồng `r-get-roi-ngoai-sua-roi-get`: thuộc ID-039);
- ca chuỗi viết thành các mục liên tiếp;
- ≥ 12 mục bootstrap `b-*`: ẩn danh; ADMIN; USER thuộc `allowedUserIds` của `ks_b`; SELLER; token hết hạn; sai secret; refresh token; `Bearer  x` (hai dấu cách); `Basic x`; `Bearer` trống; `sub` số; không flag `clientVisible` (sau DELETE ba flag).

- [x] **Step 1:** `node scripts/probe/p-offline.mjs --module feature-flags --ghi-golden test/golden/offline/feature-flags.muc.jsonl` rồi `--kiem-golden` ⇒ `KHỚP`. Đối chiếu tay: golden `c-trung` 500, `d-ok` 204 thân rỗng, `r-vang` `{data:null}`, `u-version-lech` 409 đúng message của KS3b.
- [x] **Step 2: Test hỏng** `TestGoldenOffline_ReplayRouterThat` mở rộng cho tiền tố `feature-flags-off-` (so thêm `pub`). Chạy → FAIL ở các lệch thật.
- [x] **Step 3:** Sửa code Go (Task 5–7) cho tới khi khớp. Lệch có chủ đích chỉ được là ID-023 (urlencoded) và ID-039; ghi trong `lechCoChuY` kèm mã ID.
- [x] **Step 4:** `go test ./cmd/api -run 'TestGoldenOffline|TestGoldenFixture_MoiRuleShadowGoCoGolden'` → PASS.
- [x] **Step 5: Commit** `test(golden): golden offline feature-flags-off-* (SP3 3b)`.

### Task 10: replaydiff `KichBan3b`

**Files:**
- Modify: `test/shadow/replaydiff/chay.go`, `test/shadow/replaydiff/ben.go`, `cmd/api/replaydiff_test.go`.
- Test: `test/shadow/replaydiff/chay_test.go`.

**Interfaces — Produces:**
- `Ben` thêm `ChoAudit(ctx) error`: N gọi điều khiển `cho-audit`; G gọi `audit.Bo.Cho`.
- `NoiTrangThai.KenhN`, `KenhG string`: harness subscribe hai kênh qua go-redis, lấy danh sách message của mỗi cặp. Cách này thay điểm `pub` của spec §9.7.1 vì cùng mục đích; ghi Ruling khi làm.
- `func KichBan3b(fileMuc string) ([]BienThe, error)`: đòi đủ 6 route của `RouteGhi3b`, ≥ 1 biến thể mỗi ca của Task 9.
- `RouteCua` nhận segment `{name}` của `/admin/feature-flags/`.
- Chuẩn hoá `evaluatedAt` ⇒ `<now>` ở cả hai bên.

So mỗi cặp: status, header không volatile, thân, dump hai bảng, Redis DB 15 (hash `feature-flags:cache`, TTL ±3 s), danh sách Pub/Sub đúng byte và đúng thứ tự.

- [x] **Step 1: Test hỏng** `TestKichBan3b_DuBienThe`, `TestSoCap_PhatHienLechPub` (một bên thêm một message ⇒ diff), `TestSoCap_PhatHienLechAudit`.
- [x] **Step 2:** Chạy → FAIL.
- [x] **Step 3:** Cài đặt; thêm `TestReplaydiff_3b` (cần `RUN_REPLAYDIFF=1`), mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5.
- [x] **Step 4:** `RUN_REPLAYDIFF=1 go test -count=1 ./cmd/api -run 'TestReplaydiff_3(a|b)' -v` → 0 diff cả hai. Thử đột biến: tạm đổi `action` của create thành `created` ⇒ diff, rồi trả lại.
- [x] **Step 5: Commit** `test(replaydiff): KichBan3b — so Pub/Sub, audit, evaluatedAt (SP3 3b)`.

### Task 11: Kiểm chéo backend (QĐ3b-1)

**Files:** Create `cmd/api/featureflag_xuyen_test.go`.

**Interfaces — Consumes:** Task 7, Task 8 (`--phuc-vu`), `replaydiff.MoAppNest`.

- [x] **Step 1: Test** `TestFeatureFlag_GoGhiXoaL1Nest`:
  - app offline `--phuc-vu` và router Go dùng chung **một** database thử và **một** kênh thử;
  - Nest GET `ks_a` (L1 ấm);
  - Go PATCH `ks_a` `{expectedVersion:1, description:"moi"}` ⇒ Nest GET ⇒ `moi`;
  - Go DELETE `ks_b` ⇒ Nest GET ⇒ `null`;
  - Nest GET `ks_moi` (L1 âm) ⇒ Go POST `ks_moi` ⇒ Nest GET thấy flag.

  Ca đối chứng `TestFeatureFlag_GoKhongPublish_NestGiuCu`: Go dựng với `Invalidator` trỏ kênh khác ⇒ Nest GET vẫn trả giá trị cũ.
- [x] **Step 2:** Chạy → PASS cả hai (test bắt được lỗi nhờ ca đối chứng; nếu ca chính xanh khi Invalidator tắt thì test hỏng, phải sửa test).
- [x] **Step 3: Commit** `test(featureflag): kiểm chéo Go ghi ⇒ L1 Nest bị xoá (SP3 3b, QĐ3b-1)`.

### Task 12: Sổ lỗi, ID-039, runbook

**Files:** Modify `docs/nest-bugs.md`, `docs/intentional-diffs.md`, `docs/cutover-log.md`, `Makefile` và `.github/workflows/ci.yml` nếu cần.

- [x] **Step 1:** NB-069 trở đi cho ứng viên a, b, c, d, e, g, h, i của KS3b §2.7. Mỗi dòng ghi test khoá, golden và biến thể replaydiff tương ứng.
- [x] **Step 2:** ID-039 theo spec §9.6, kèm test khoá (`TestGet_KhongChamRedis`: GET `:name` không phát lệnh Redis nào, kiểm bằng `MONITOR` hay hook go-redis).
- [x] **Step 3:** Runbook "Lát 3b" trong `docs/cutover-log.md`:
  - cổng spec §9.8, gồm lệnh replaydiff 3a và 3b, `--kiem-golden`, `TestFeatureFlag_GoGhiXoaL1Nest`, race `-race -count=3`, authdiff;
  - smoke theo từng loại route;
  - dòng nguy cơ #5 ghi rằng Go là người publish từ lúc cắt POST.
- [x] **Step 4:** `make test-unit test-int` với Node v24.15.0 xanh.
- [x] **Step 5: Commit** `docs(sp3b): NB-069…, ID-039, runbook lát 3b`.

### Task 13: Cổng lát

- [x] **Step 1:** `test -z "$(gofmt -l internal test cmd)"`, `make lint`, `make test-unit`, `make test-int` (Node v24.15.0) xanh; `TestReplaydiff_3a` và `TestReplaydiff_3b` 0 diff; `TestAuthdiff_2a/2b/2c` PASS.
- [x] **Step 2:** Ghi bảng replaydiff vào `docs/superpowers/specs/…` mục "Ghi chú sau plan (lát 3b)" cùng các lệch spec có Ruling.
