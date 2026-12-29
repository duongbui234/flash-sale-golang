# SP6 lát 4: phần code, test và runbook để tắt Nest

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go tự khởi động và phục vụ trên hạ tầng trống mà không cần Nest; proxy nhận `*` về Go; có runbook ba bước để chủ dự án tắt Nest.

**Architecture:** Ba việc boot của Nest thành `viecBoot` trong `cmd/api/wire_boot.go`, gọi trước worker và HTTP. Quyền và cờ ghi bằng câu "thiếu mới thêm", quyền nằm trong một transaction có khoá advisory; index Elasticsearch tạo dưới khoá advisory riêng, hỏng thì chỉ ghi log. Bài boot chạy đúng binary `cmd/api` trên DB, Redis, RabbitMQ, Elasticsearch trống và so với Nest thật boot trên cùng loại hạ tầng.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, go-redis, go-elasticsearch v8, chi. Oracle: Nest `7919b98` chạy từ `dist` trên Node v24.15.0. Không thêm gói Go.

**Spec:** [`docs/superpowers/specs/2026-12-30-sp6-tat-nest-design.md`](../specs/2026-12-30-sp6-tat-nest-design.md) (§6 lát 4, §7.5, §8 mục 8, §10).

## Global Constraints

- Không tắt Nest, không cắt route, không chạm dev, không push. `routes.yaml` chỉ sửa chú thích.
- Port nguyên hành vi Nest, kể cả lỗi. Sai khác cố ý: `ID-070`…`ID-075`; lỗi Nest giữ lại: `NB-213`…`NB-220`.
- Quyền: thêm phần thiếu, không xoá; lỗi thì không boot. Cờ: có rồi thì chỉ cập nhật mô tả; lỗi thì không boot. Index: lỗi thì ghi log, vẫn boot.
- `*` nhận `nest` hoặc `go`, vẫn cấm `shadow`.
- `AGENTS.md` và `docs/phong-van/` không sửa; đề xuất viết vào sổ việc.
- Test Redis dùng DB 15 qua `test/testredis`; test xoá broker qua `moBroker`; Elasticsearch thử chỉ nhận `ES_THAT` ở loopback, khác cổng 9200.

## Đã đo trên Nest (DB, Redis, Elasticsearch trống)

| Thứ | Kết quả |
|---|---|
| `iam.permissions` | 63 dòng, id 1 đến 63 theo thứ tự `PERMISSIONS`, `description` null |
| `iam.role_permissions` | ADMIN 63 (id 1 đến 63), SELLER 17 (64 đến 80), USER 23 (81 đến 103) |
| Cờ | 5 dòng, `version` 1, người tạo là UUID toàn số 0 |
| Redis | `perms:ADMIN`, `perms:SELLER`, `perms:USER`, TTL 3600 |
| Elasticsearch | `products_v1_<YYYYMMDDHHmm UTC>`, alias `products` |
| Boot lần hai | quyền không đổi, sequence đứng yên; cờ chỉ đổi `updated_at` |
| 4 Nest boot cùng lúc | cả 4 lên, dữ liệu đúng; cuộc đua có trong code (`SELECT` rồi `INSERT`) nhưng không lộ ra |

## File Structure

| File | Việc |
|---|---|
| `db/query/iam/rbac.sql`, `internal/iam/rbac/dongbo.go` | đồng bộ quyền và làm nóng cache |
| `db/query/featureflag/featureflag.sql`, `internal/featureflag/gieo.go` | gieo 5 cờ |
| `internal/platform/es/alias.go`, `internal/search/index_boot.go` | kiểm alias, tạo index |
| `cmd/api/wire_boot.go`, `cmd/api/main.go` | nối ba việc vào boot |
| `internal/proxy/routes.go` | `*` nhận `go`, path lạ theo `*` |
| `internal/platform/httpx/envelope.go` | 404 ngoài `/api/v1` như Nest (ID-011) |
| `test/integration/boot_trong_test.go`, `boot_trong_nest_test.go` | bài boot |
| `docs/…` | hai sổ, spec tổng, runbook |

---

### Task 1: Đồng bộ quyền

**Files:** Create `internal/iam/rbac/dongbo.go`, `dongbo_test.go`, `dongbo_integration_test.go`; Modify `db/query/iam/rbac.sql`, `internal/iam/rbac/{module,store}.go`.

**Interfaces — Produces:** `func (m *Module) DongBo(ctx context.Context) error`; `Deps` thêm `Now func() time.Time` (nil ⇒ `clock.NowUTC`).

- [ ] **Step 1: Test đỏ, không hạ tầng.** `TestQuyenVaiTro_KhopSharedTypes`: bảng `quyenVaiTro` trùng `rolePermissions` của `internal/platform/authz/testdata/permissions-node.json`, cả thứ tự.
- [ ] **Step 2: Test đỏ trên Postgres.** `TestDongBo_DBTrong_NhuNest` (id và thứ tự ở bảng trên, thứ tự `SMEMBERS`, TTL 3600), `TestDongBo_LanHai_KhongGhi` (so `xmin` từng dòng và `last_value` của hai sequence), `TestDongBo_KhongXoaQuyenLa` (quyền không có trong code còn nguyên, ADMIN được thêm quyền đó, USER giữ dòng tự thêm), `TestDongBo_NhieuProcess` (8 lượt cùng lúc trên DB trống, 8 pool), `TestDongBo_DBLoi_KhongGhiCache`, `TestDongBo_RedisLoi_TraLoi`.
- [ ] **Step 3: Viết.** SQL:

```sql
-- name: ThemQuyenConThieu :execrows
INSERT INTO iam.permissions (key, created_at)
SELECT k.khoa, sqlc.arg(luc)::timestamp
FROM unnest(sqlc.arg(khoa)::text[]) WITH ORDINALITY AS k(khoa, tt)
WHERE NOT EXISTS (SELECT 1 FROM iam.permissions p WHERE p.key = k.khoa)
ORDER BY k.tt
ON CONFLICT (key) DO NOTHING;

-- name: ThemMoiQuyenChoAdmin :execrows
INSERT INTO iam.role_permissions (role, permission_id, created_at)
SELECT 'ADMIN'::iam."Role", p.id, sqlc.arg(luc)::timestamp FROM iam.permissions p
WHERE NOT EXISTS (SELECT 1 FROM iam.role_permissions rp WHERE rp.role = 'ADMIN' AND rp.permission_id = p.id)
ORDER BY p.id
ON CONFLICT (role, permission_id) DO NOTHING;

-- name: ThemQuyenChoVaiTro :execrows
INSERT INTO iam.role_permissions (role, permission_id, created_at)
SELECT sqlc.arg(role)::text::iam."Role", p.id, sqlc.arg(luc)::timestamp
FROM unnest(sqlc.arg(khoa)::text[]) WITH ORDINALITY AS k(khoa, tt) JOIN iam.permissions p ON p.key = k.khoa
WHERE NOT EXISTS (SELECT 1 FROM iam.role_permissions rp
                  WHERE rp.role = sqlc.arg(role)::text::iam."Role" AND rp.permission_id = p.id)
ORDER BY k.tt
ON CONFLICT (role, permission_id) DO NOTHING;
```

`DongBo`: một transaction giữ `pg_advisory_xact_lock(hashtext('boot-dong-bo-quyen'))`, ba câu trên, COMMIT, rồi `dungLai` cho ADMIN, SELLER, USER.

- [ ] **Step 4:** `make sqlc`, chạy test của gói, `make lint`. Commit `feat(sp6): đồng bộ quyền lúc boot`.

### Task 2: Gieo cờ, nối boot

**Files:** Create `internal/featureflag/gieo.go`, `gieo_test.go`, `gieo_integration_test.go`, `internal/featureflag/testdata/co-mac-dinh-node.json`, `scripts/probe/p-co-mac-dinh.mjs`, `cmd/api/wire_boot.go`, `wire_boot_test.go`; Modify `db/query/featureflag/featureflag.sql`, `cmd/api/main.go`.

**Interfaces — Produces:** `func GieoMacDinh(ctx context.Context, db *pgxpool.Pool, now func() time.Time) error`; `func viecBoot(ctx context.Context, d routerDeps) error`.

- [ ] **Step 1: Test đỏ.** `TestCoMacDinh_KhopNest` (so snapshot do probe ghi từ `dist`), `TestGieo_DBTrong`, `TestGieo_CoRoi_ChiDoiMoTa` (cờ bị admin sửa hết các cột, `version` 7: sau gieo chỉ `description` và `updated_at` đổi), `TestGieo_NhieuProcess`, `TestViecBoot_LoiQuyen_KhongBoot`, `TestRun_ViecBootTruocWorker` (đọc AST của `run`: `viecBoot` đứng trước `dungWorkers` và `ListenAndServe`).
- [ ] **Step 2: Viết.**

```sql
-- name: SeedFlag :exec
INSERT INTO platform.feature_flags (name, description, enabled, rollout_percentage, allowed_user_ids,
    allowed_roles, client_visible, kill_switch, created_at, updated_at, created_by_id, updated_by_id)
VALUES (…)
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description, updated_at = EXCLUDED.updated_at;
```

- [ ] **Step 3:** Test hai gói, `make lint`. Commit `feat(sp6): gieo cờ mặc định và nối việc boot`.

### Task 3: Proxy cho `*` về Go

**Files:** Modify `internal/proxy/{routes.go,routes_test.go,proxy_test.go}`, chú thích đầu `routes.yaml`, test ở `cmd/api` nào ghim `*` ở `nest`.

- [ ] **Step 1: Test đỏ.** `TestTable_WildcardNhanNestVaGo_CamShadow`; `TestTable_PathLa_TheoWildcard` (`//x`, `/a//b`, `/a//`, `/`, `*`, chuỗi rỗng: theo `*` ở cả hai mode; không có `*` thì về Nest); `TestProxy_WildcardGo_NestChet` (upstream Nest là cổng chết: path lạ, `OPTIONS`, method lạ, route ngoài bảng đều được Go trả lời).
- [ ] **Step 2: Viết.** `parseRules` chỉ từ chối `*` ở `shadow`; `Match` trả `duPhong(rules)` ở hai chỗ đang trả `Rule{Mode: ModeNest}`:

```go
// duPhong là kết cục của request không rule nào nhận: theo "*", không có "*" thì về Nest.
func duPhong(rules []rule) Rule {
	if n := len(rules); n > 0 && rules[n-1].wildAll {
		return rules[n-1].snapshot()
	}
	return Rule{Mode: ModeNest}
}
```

- [ ] **Step 3:** Thử lật `*`, `GET /api/v1/shops/me`, `GET /api/v1/vouchers/my` sang `go` trong bản chép tạm rồi chạy `go test ./internal/proxy ./cmd/api -short`. Test nào ghim `nest` thì nới để lần cắt chỉ là đổi `routes.yaml`.
- [ ] **Step 4:** Commit `feat(sp6): proxy nhận * về go`.

### Task 4: Rà sổ

**Files:** Modify `internal/platform/httpx/envelope.go` + test, `docs/intentional-diffs.md`, `docs/nest-bugs.md`; test ở `cmd/api/router_test.go`.

- [ ] **Step 1: ID-011, test đỏ.** `TestNotFound_NgoaiApiV1_KhongCorrelation`: `/`, `/zzz`, `/api`, `//`, `/api//v1/x`, `/favicon.ico` ⇒ 404 không `X-Correlation-ID`, `correlationId` là `unknown`; `/api/v1`, `/api/v1/nope`, `/API/V1/nope` ⇒ có header như cũ. Sửa `WriteRouteNotFound`.
- [ ] **Step 2: ID-004, test khoá.** `TestOptions_KhongCanNest`: `OPTIONS` tới route có, route không có, path ngoài `/api/v1` ⇒ 204 và header CORS như Nest đã đo.
- [ ] **Step 3: Kết luận từng dòng** ID-003, 004, 009, 010, 011, 012, 013, 014, 020, 044 đến 048, NB-050: đóng, giữ kèm lý do mới, hay phải sửa. Bằng chứng là lệnh đã chạy, ghi ngay trong dòng.
- [ ] **Step 4:** Thêm dòng ID cho `/api/docs` và cho khoá của việc boot. Commit `docs(sp6): rà sổ trước khi tắt nest`.

### Task 5: Index Elasticsearch

**Files:** Create `internal/platform/es/alias.go` + test, `internal/search/index_boot.go` + test; Modify `cmd/api/wire_boot.go`.

**Interfaces — Consumes** của lát 1 (Ruling ở sổ việc nếu lát 1 chưa commit): `search.CauHinhIndexProducts(env) []byte`, `TenIndexProducts`, `PhienBanIndex`, `(*es.Client).TaoIndex`. **Produces:** `func (c *Client) CoAlias(ctx, ten string) (bool, error)`; `func TaoIndexNeuThieu(ctx, DepsIndexBoot)`.

- [ ] **Step 1: Test đỏ với ES giả:** có alias ⇒ chỉ một `HEAD`; thiếu ⇒ `HEAD`, `HEAD`, `PUT /products_v1_<phút UTC>` với `settings`, `mappings`, `aliases`; 400 `resource_already_exists` mà alias đã có ⇒ không phải lỗi; 500, từ chối kết nối, treo ⇒ một dòng log lỗi, trả về trong 10 giây.
- [ ] **Step 2: Test đỏ trên ES thật** (`ES_THAT`): 8 lượt cùng lúc, mỗi lượt lấy một phút khác nhau ⇒ đúng một index; `GET /products` trùng `settings`, `mappings` của index Nest tạo.
- [ ] **Step 3: Viết.** Kiểm alias; thiếu thì mở transaction, `pg_advisory_xact_lock(hashtext('boot-index-products'))`, kiểm lại, tạo. Cả bước có hạn 10 giây.
- [ ] **Step 4:** Commit `feat(sp6): tạo index products lúc boot`.

### Task 6: Bài boot trên hạ tầng trống

**Files:** Create `test/integration/boot_trong_test.go`, `boot_trong_nest_test.go`.

- [ ] **Step 1:** Khung: build `cmd/api` ra `t.TempDir()`, chạy với môi trường tự dựng (không thừa hưởng biến lạ), DB mới từ `db/schema.sql`, Redis DB 15, broker đã xoá sạch, Elasticsearch đã xoá `products*`, `GO_WORKERS_ON` là mọi tên của `worker.TatCa`.
- [ ] **Step 2:** `TestBootTrong_DungDuoc`: đăng ký, đăng nhập, người mua bị 403 ở trang quản trị và admin vào được, 3 cờ cho client, exchange và queue đủ, người bán đăng sản phẩm qua API rồi `GET /search` tìm ra nó.
- [ ] **Step 3:** `TestBootTrong_LanHaiKhongGhi`: so `xmin` mọi bảng, sequence, khoá Redis. `TestBootTrong_NhieuProcess`: 8 process cùng lúc. `TestBootTrong_ESChet_VanBoot`, `TestBootTrong_LoiQuyen_KhongNgheHTTP`.
- [ ] **Step 4:** `TestBootTrong_KhopNest`: Nest `dist/main` và Go boot trên hai DB trống, so quyền, quyền-của-vai-trò, cờ, khoá Redis cùng TTL, mapping và settings.
- [ ] **Step 5:** Commit `test(sp6): boot trên hạ tầng trống`.

### Task 7: Docs và runbook

- [ ] Spec tổng, chú thích `routes.yaml`, `docs/runbook-sp6-lat4.md` ba bước (kiểm trước, lệnh, kiểm sau, lùi; lệnh ghi dev đánh dấu GHI DEV; lệnh xoá có bước xem trước). Diễn tập các hàm shell của runbook trên hạ tầng tạm: đổi `*`, đọc bộ đếm của Nest, dừng và dựng lại Nest, dọn `bull:*`.
- [ ] Đề xuất đoạn đổi `AGENTS.md` vào sổ việc. Commit `docs(sp6): runbook tắt nest`.

### Task 8: Cổng cuối

- [ ] `make test`, `make lint`, `make sqlc-drift`, `kiemint.sh 4`; dọn process, DB, container của mình.

## Review Focus

1. **DB dev có quyền hay dòng vai trò mà code không biết:** phải giữ nguyên, và ADMIN vẫn được nhận (Task 1, `TestDongBo_KhongXoaQuyenLa`).
2. **Admin đã chỉnh cờ, rồi Go khởi động lại:** công tắc và tỉ lệ không được về mặc định (Task 2, `TestGieo_CoRoi_ChiDoiMoTa`).
3. **Elasticsearch treo, không từ chối kết nối:** boot không được chờ tới hết 30 giây rồi chết (Task 5, ca treo).
4. **Hai process boot ở hai phút khác nhau:** không được ra hai index dưới một alias (Task 5, Step 2).
5. **Nest chết mà proxy vẫn gửi path lạ sang đó:** 502 thay vì 404 (Task 3, `TestProxy_WildcardGo_NestChet`).

## Tự rà

- §7.5 ba việc boot: Task 1, 2, 5. Proxy: Task 3. Rà sổ: Task 4. Ba bước tắt: Task 7. §8 mục 8: Task 6. §10 `/api/docs`: Task 4.
- Ba rule `nest` còn lại trong `routes.yaml` (`shops/me`, `vouchers/my`, `*`): hai rule đầu do lát 1 cắt, runbook lát 4 kiểm trước rằng chỉ còn `*`.
