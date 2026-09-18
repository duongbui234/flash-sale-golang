# ADR-002: Pipeline sinh DDL snapshot cho sqlc + xác nhận parser

> **Đường dẫn đã đổi (ADR-004).** Bằng chứng bên dưới được ghi nguyên văn
> theo layout lúc chạy: `db/gen/` (package `db`) và `db/query/*.sql`. Từ PR
> bố cục, code sqlc nằm ở `internal/platform/platformdb/` (package
> `platformdb`) và `internal/<ctx>/internal/<ctx>db/`, query ở
> `db/query/<ctx>/`. Nửa sqlc của cổng drift giờ là `make sqlc-drift` (xoá
> code sinh theo header, sinh lại, rồi `git status --porcelain -- internal
> db`) thay cho `rm -f db/gen/*.go && sqlc generate && git diff --exit-code
> db/gen`.

## Bối cảnh

Go side dùng **sqlc + pgx**: SQL viết tay được sinh code type-safe, nhưng
schema (DDL) vẫn do **Prisma sở hữu duy nhất** — Go không bao giờ chạy
migration. sqlc cần một file DDL phẳng (`db/schema.sql`) làm input cho
`schema:` trong `sqlc.yaml`. Vấn đề: Prisma không tự xuất ra một file DDL
phẳng — nó chỉ có `schema.prisma` (datamodel, không phải DDL thật) và 24
thư mục migration rời rạc dưới `backend/prisma/migrations/`.

Cách sai đã bị loại từ trước (viết sẵn trong task brief, học từ kinh
nghiệm thực tế): `prisma migrate diff --to-schema-datamodel`. Lệnh này
sinh DDL **từ `schema.prisma`** (datamodel Prisma hiểu), không phải từ
migration SQL thật đã áp dụng — nên nó bỏ sót mọi thứ Prisma's datamodel
không biểu diễn được, tức là mọi phần **viết tay bằng raw SQL trong
migration** (qua `prisma migrate dev --create-only` rồi sửa tay). Cụ thể,
7 object sau sẽ biến mất nếu dùng `--to-schema-datamodel`:

1. Cột `GENERATED ALWAYS AS (...) STORED` — `catalog.product_view.search_vector`
   (tsvector, dùng cho full-text search).
2. Partition RANGE của `search.search_log` (2 partition tháng
   `search_log_2026_05`, `search_log_2026_06`).
3. Hàm plpgsql `public.uuid_generate_v7()` (UUID v7 time-ordered, xem
   migration `20260425234401_initial_schema_v7_uuid_bigint`).
4. Hàm `catalog.immutable_unaccent(text)` (wrapper IMMUTABLE quanh
   `unaccent()`, cần để `search_vector` là generated column hợp lệ —
   Postgres yêu cầu mọi hàm trong generated column phải IMMUTABLE).
5. Partial unique index `ux_product_images_main` (`WHERE is_main = true`).
6. 18 CHECK constraint viết tay rải khắp các bảng.
7. `REVOKE UPDATE, DELETE ON catalog.inventory_ledger FROM PUBLIC` — ràng
   buộc bảo mật tầng DB cho bảng sổ cái tồn kho.

Thiếu riêng `search_vector` đã đủ làm `sqlc generate` fail ngay ở query
full-text-search (probe ở Step 4 bên dưới dùng chính cột này để buộc lộ
vấn đề sớm, thay vì phát hiện muộn ở Task 12).

## Phương pháp

**Quyết định:** REPLAY 24 migration thật (`prisma migrate deploy`, không
phải `migrate dev`/`db push`) vào một Postgres 16 tạm (container Docker
`sqlc-schema-snapshot`, cổng `55432`, tách biệt hoàn toàn khỏi
`flashsale_postgres` thật đang chạy ở `5432`), sau đó `pg_dump -s` (schema
only) chính Postgres tạm đó ra DDL phẳng. Vì migration thật là raw SQL đã
áp dụng vào DB thật, `pg_dump` phản ánh đúng 100% những gì đang chạy —
kể cả 7 object viết tay ở trên — không đi qua lớp trừu tượng datamodel
của Prisma.

Script: `scripts/schema-snapshot.sh`. Tự chạy container tạm, đợi sẵn sàng
(`pg_isready`), `prisma migrate deploy` với `DATABASE_URL`/`DIRECT_URL`
override qua biến môi trường (không đụng `backend/.env` thật — theo đúng
constraint), `pg_dump` 6 schema ứng dụng (`iam, catalog, trading,
marketing, platform, search` — **không** có `public`, xem "Khoảng trống đã
biết" bên dưới), rồi lọc qua `awk` và dọn container bằng `trap ... EXIT`
(chạy cả khi script fail giữa chừng — đã kiểm bằng cách cố tình trỏ `NEST`
tới path không tồn tại, xem Bằng chứng).

## Bằng chứng (chạy thật, 2026-09-12)

### Chạy script lần đầu

```
$ ./scripts/schema-snapshot.sh
...
24 migrations found in prisma/migrations
Applying migration `20260425234401_initial_schema_v7_uuid_bigint`
...
Applying migration `20260528005501_phase_14_system_user`
All migrations have been successfully applied.
wrote db/schema.sql (2831 dòng)
```

### Ba grep xác nhận object viết tay còn sống (theo đúng brief)

```
$ grep -c "GENERATED ALWAYS AS" db/schema.sql
1
$ grep -c "PARTITION OF"        db/schema.sql
0
$ grep -c "uuid_generate_v7"    db/schema.sql
34
```

**`PARTITION OF` = 0 — khác kỳ vọng brief (`>= 2`), đây là kết quả thật,
không phải lỗi script.** `pg_dump` của Postgres 16.15 dump bảng partition
theo kiểu `CREATE TABLE search.search_log_2026_05 (...)` (cột đầy đủ,
không có mệnh đề `PARTITION OF`) rồi `ALTER TABLE ... ATTACH PARTITION ...
FOR VALUES FROM (...) TO (...)` riêng — không dùng cú pháp inline `CREATE
TABLE x PARTITION OF y FOR VALUES (...)`. Bằng chứng tương đương xác nhận
2 partition thật sự có mặt:

```
$ grep -c "PARTITION BY RANGE" db/schema.sql
1
$ grep -n "CREATE TABLE" db/schema.sql | grep search_log
1110:CREATE TABLE search.search_log (
1130:CREATE TABLE search.search_log_2026_05 (
1149:CREATE TABLE search.search_log_2026_06 (
$ grep -c "ATTACH PARTITION search.search_log_" db/schema.sql
8   # 2 bảng + 6 index (idx_search_log_zero, search_log_pkey,
    # search_log_query_created_at_idx, mỗi cái x2 partition)
```

Ghi chú cho Task 12: nếu CI drift-check tái dùng đúng 3 grep của brief,
`PARTITION OF` cần đổi thành `PARTITION BY RANGE|ATTACH PARTITION` hoặc
tương đương — literal text brief giả định không khớp output `pg_dump`
16.15 thật.

### Các object viết tay khác — xác nhận thêm

```
$ grep -c "CHECK (" db/schema.sql
18
$ grep -n "search_vector tsvector GENERATED" db/schema.sql
559:    search_vector tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig,
    ((catalog.immutable_unaccent(COALESCE(name, ''::text)) || ' '::text) ||
    catalog.immutable_unaccent(COALESCE(shop_name, ''::text))))) STORED,
$ grep -n "ux_product_images_main" db/schema.sql
2011:-- Name: ux_product_images_main; Type: INDEX; Schema: catalog; Owner: root
2014:CREATE UNIQUE INDEX ux_product_images_main ON catalog.product_images USING btree (product_id) WHERE (is_main = true);
$ grep -n "CREATE FUNCTION catalog.immutable_unaccent" db/schema.sql
345:CREATE FUNCTION catalog.immutable_unaccent(text) RETURNS text
```

18 CHECK constraint và cả 2 hàm/1 index viết tay đều có mặt nguyên vẹn.

### Bug phát hiện: dump không deterministic — đã sửa

Chạy lại script hai lần liên tiếp (schema thật không đổi) cho ra
`db/schema.sql` khác nhau (`md5sum` lệch dù `wc -l` giống nhau). Nguyên
nhân: `pg_dump` 16.15 tự chèn cặp dòng

```
\restrict <32-ký-tự-random>
...
\unrestrict <cùng token>
```

Đây là meta-command `psql` mà `pg_dump`/`pg_restore` bản mới (hardening
sau một CVE liên quan tới thực thi meta-command lúc restore) tự thêm vào
đầu/cuối file — token random mỗi lần chạy, không mang ý nghĩa DDL nào.
Giữ lại 2 dòng này phá thẳng mục tiêu "deterministic" mà Task 12 cần để
làm CI drift-check (schema không đổi vẫn báo diff). Đã thêm pattern lọc
`^\restrict ` / `^\unrestrict ` vào `awk` (xem Quyết định bên dưới) và xác
nhận lại:

```
$ ./scripts/schema-snapshot.sh >/dev/null 2>&1; md5sum db/schema.sql
74264c02f06a13032aae65433fbaa098  db/schema.sql
$ ./scripts/schema-snapshot.sh >/dev/null 2>&1; md5sum db/schema.sql
74264c02f06a13032aae65433fbaa098  db/schema.sql
```

Byte-for-byte giống nhau qua 2 lần chạy độc lập. Số dòng sau khi thêm
filter: 2829 (2 dòng `\restrict`/`\unrestrict` bị bỏ so với 2831 ban đầu).

### Cleanup container kể cả khi script fail giữa chừng

```
$ NEST=/tmp/does-not-exist ./scripts/schema-snapshot.sh
./scripts/schema-snapshot.sh: line 30: cd: /tmp/does-not-exist/backend: No such file or directory
$ docker ps -a --format '{{.Names}}' | grep sqlc-schema-snapshot
(không có output — container đã bị `trap cleanup EXIT` xoá)
```

### sqlc generate — kết quả parser thật

```
$ sqlc generate; echo "EXIT=$?"
EXIT=0
$ find db/gen -type f
db/gen/probe.sql.go
db/gen/models.go
db/gen/db.go
```

**PASS ngay lần chạy đầu tiên — không cần stub nào** (`db/schema/99_codegen_stubs.sql`
không được tạo). `catalog.product_view.search_vector` được parse ra kiểu
Go `interface{}` (tsvector không có mapping cụ thể trong sqlc — chấp nhận
được, đây chỉ là probe FTS, không dùng field này ở phía Go). Cột `id`
(uuid) map `pgtype.UUID`, `name` map `string`. Kiểm tra thêm cột tiền tệ
để không vi phạm constraint "money không bao giờ map float":

```
$ grep -n "pgtype.Numeric\|float" db/gen/models.go | head -5
1011:	AvgRating        pgtype.Numeric
1065:	Price         pgtype.Numeric
1066:	OriginalPrice pgtype.Numeric
```

Không có `float` nào trong `db/gen/models.go`; mọi `numeric(19,4)` map
`pgtype.Numeric`.

**Khoảng trống đã biết (không chặn PASS, nhưng cần ghi lại trung thực):**
script `pg_dump` chỉ liệt kê 6 schema ứng dụng (`iam, catalog, trading,
marketing, platform, search`) — **không có `public`** — vì đây là danh
sách `-n` cho verbatim trong brief. `public.uuid_generate_v7()` (hàm
plpgsql thật) được định nghĩa trong schema `public`, nên **định nghĩa hàm
không có trong `db/schema.sql`** — chỉ có các chỗ dùng nó
(`DEFAULT public.uuid_generate_v7()` trên cột `id`) là còn lại. sqlc
(dùng `pg_query_go`/`libpg_query`, parser cú pháp, không phải Postgres
thật) không cần resolve tồn tại của hàm trong biểu thức `DEFAULT` để build
catalog kiểu cột — nên `sqlc generate` vẫn PASS dù thiếu định nghĩa hàm
này. Nếu sau này có query nào cần biết kiểu trả về của
`uuid_generate_v7()` một cách tường minh (vd. gọi trực tiếp trong
`SELECT`), sẽ cần thêm `-n public` vào lệnh `pg_dump` hoặc một stub —
không cần cho probe này.

Tương tự, dump thô (`/tmp/schema.raw.sql`, trước khi qua `awk`) **không có
dòng `GRANT`/`REVOKE` nào** dù migration `20260425234401` có
`REVOKE UPDATE, DELETE ON catalog.inventory_ledger FROM PUBLIC;`. Lý do:
`PUBLIC` mặc định đã không có quyền `UPDATE`/`DELETE` trên bảng do
`root` sở hữu (default privilege của Postgres), nên statement REVOKE này
là no-op về ACL — không tạo ra khác biệt so với default để `pg_dump` phải
dump lại. Pattern lọc `^REVOKE ` trong `awk` (xem Quyết định) vẫn được
giữ làm phòng thủ (defense-in-depth) cho trường hợp một REVOKE tương lai
thật sự thay đổi ACL khác default.

## Quyết định

Mỗi pattern `awk` lọc bỏ khỏi `db/schema.sql`, kèm lý do:

| Pattern | Lý do bỏ |
|---|---|
| `^SET ` | Session setup của `pg_dump` (`SET statement_timeout`, `SET client_encoding`, ...) — không phải DDL. |
| `^SELECT pg_catalog\.set_config` | `pg_dump` tự chèn để set `search_path` phiên dump — không phải DDL. |
| `OWNER TO ` | `ALTER ... OWNER TO root` — phân quyền sở hữu, không ảnh hưởng kiểu dữ liệu hay cấu trúc bảng mà sqlc cần. |
| `^GRANT ` | Phân quyền, không ảnh hưởng kiểu dữ liệu. |
| `^REVOKE ` | Phân quyền, không ảnh hưởng kiểu dữ liệu (thực tế lần chạy này raw dump không có dòng nào khớp — xem "Khoảng trống đã biết" — pattern giữ làm phòng thủ). |
| `^\\restrict ` | Meta-command `psql` do `pg_dump` 16.10+ tự chèn (hardening), theo sau là token random mỗi lần chạy — giữ lại phá tính deterministic của snapshot (phát hiện thực nghiệm, xem Bằng chứng). |
| `^\\unrestrict ` | Cùng lý do — dòng đóng cặp với `\restrict`, cùng token random. |

**Kết quả parser sqlc: PASS ngay lần đầu, không cần stub.**
`db/schema/99_codegen_stubs.sql` không được tạo (brief chỉ yêu cầu tạo file
này "nếu parser từ chối" — không xảy ra ở đây).

## Hệ quả

- `db/schema.sql` (2829 dòng) được **commit** — là input `schema:` của
  `sqlc.yaml`. Đây là generated file nhưng cần track để Task 12 (CI drift
  check) so sánh được: chạy lại `scripts/schema-snapshot.sh` rồi `git
  diff --exit-code db/schema.sql` — script đã được xác nhận deterministic
  (byte-for-byte giống nhau qua 2 lần chạy độc lập) nên diff chỉ xuất hiện
  khi schema thật (migration Prisma) đổi, không phải nhiễu từ tool.
- Task 12 khi tái dùng 3 grep xác minh của brief nên đổi grep `PARTITION
  OF` (0 match với `pg_dump` 16.15 thật) sang `PARTITION BY RANGE` hoặc
  `ATTACH PARTITION` — nếu không, CI sẽ luôn "pass giả" hoặc cần review
  lại kỳ vọng.
- **[Đã thay bằng R-42, xem mục cuối]** `public.uuid_generate_v7()` không
  có định nghĩa trong `db/schema.sql` (chỉ có chỗ dùng). Không chặn Task 12 vì sqlc không cần nó, nhưng nếu
  tương lai có query gọi trực tiếp hàm này, cần thêm `-n public` vào
  `pg_dump` trong `scripts/schema-snapshot.sh` (không phải stub, vì đây là
  object thật, chỉ đơn giản là mở rộng danh sách `-n`).
- `db/gen/` (output của `sqlc generate`) **không commit** — đã thêm
  `/db/gen/` vào `.gitignore`. `db/schema.sql` là nguồn cần track; `db/gen`
  là build artifact tái sinh được bất kỳ lúc nào bằng `sqlc generate`,
  và Task 12 mới là nơi chốt cấu hình gen thật (type override cho
  `numeric(19,4)`, danh sách query đầy đủ, ...) — commit `db/gen` ở probe
  này sẽ tạo code sinh ra từ 1 query duy nhất, gây nhiễu diff cho Task 12.
- Container tạm `sqlc-schema-snapshot` (cổng `55432`) không bao giờ đụng
  tới `flashsale_postgres` (5432) hay `flashsale_pgbouncer` (6432) —
  script không sửa `backend/.env` thật, chỉ override `DATABASE_URL`/
  `DIRECT_URL` qua biến môi trường khi gọi `pnpm exec prisma migrate
  deploy`. Đã xác nhận 7 container thật (`flashsale_postgres`,
  `flashsale_pgbouncer`, `flashsale_redis`, `flashsale_rabbitmq`,
  `flashsale_minio`, `flash-sale-mailpit`, `fs-elasticsearch`) không đổi
  trước/sau khi chạy script, và NestJS dev server ở `:8100` không bị động
  tới.

## Bằng chứng gate drift BÁO ĐỎ (bổ sung 2026-09-17)

DoD SP0 ghi "CI drift **đỏ** khi thêm migration giả". Các mục ở trên chỉ
chứng minh script **deterministic**: không đổi thì không có diff. Chúng
chưa chứng minh chiều ngược lại, rằng có đổi thì gate đỏ. Một gate chưa
từng được thấy đỏ thì chưa phải là gate. Mục này đóng khoảng trống đó.

### Cách làm — không đụng repo NestJS

Dựng bản sao tạm `nest/backend` trong scratchpad:
- `prisma.config.ts` và `package.json` là **file chép thật**, vì đường dẫn
  `prisma/migrations` được resolve tương đối theo vị trí file config.
- `node_modules`, `schema.prisma`, `models/` là symlink sang repo thật.
- `prisma/migrations/` là **thư mục chép thật**, để thả được migration giả
  vào.

Sau đó chạy **đúng lệnh gate của CI** (`ci.yml`, job `schema-drift`) hai
lần: một lần đối chứng, một lần có migration giả.

### Lần đối chứng đầu tiên VÔ HIỆU — ghi lại vì nó là bài học

Bản sao đầu tiên symlink cả từng thư mục migration. Kết quả:

```
No migration found in prisma/migrations
pg_dump: error: no matching schemas were found
$ git diff --exit-code db/schema.sql
EXIT=0
```

**Prisma không đi theo symlink thư mục migration**, nên áp 0 migration.
`pg_dump` lỗi, script (`set -e`) thoát **trước** bước `awk` ghi file,
`db/schema.sql` giữ nguyên, và `git diff` sạch. `EXIT=0` ở đây có nghĩa là
"không ghi gì", **không** có nghĩa là "khớp".

Nếu bỏ qua lần đối chứng mà chạy thẳng lần có migration giả, kết quả cũng
sẽ là "không đỏ", và sẽ dẫn tới kết luận SAI rằng gate hỏng. Lỗi bị che
chỉ vì lệnh test cục bộ nối script qua `| tail` nên mất exit code. Trên CI
thì không bị che: bước `run:` của GitHub Actions chạy `bash -eo pipefail`,
nên script lỗi là bước đỏ.

### Lần 1 — đối chứng hợp lệ (24 migration chép thật)

```
24 migrations found in prisma/migrations
All migrations have been successfully applied.
wrote db/schema.sql (2829 dòng)
script exit=0
$ git diff --exit-code db/schema.sql
gate exit=0
```

Bản sao tạm sinh ra `db/schema.sql` **giống từng byte** bản đã commit. Vậy
mọi diff ở lần 2 chỉ có thể đến từ migration giả.

### Lần 2 — thêm migration giả `20991231000000_drift_gate_canary`

```sql
CREATE TABLE "catalog"."drift_gate_canary" (
  "id" UUID NOT NULL DEFAULT public.uuid_generate_v7(),
  "note" TEXT NOT NULL,
  CONSTRAINT "drift_gate_canary_pkey" PRIMARY KEY ("id")
);
```

```
25 migrations found in prisma/migrations
All migrations have been successfully applied.
wrote db/schema.sql (2848 dòng)
script exit=0
$ git diff --exit-code db/schema.sql
+CREATE TABLE catalog.drift_gate_canary (
+    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
+    note text NOT NULL
+);
+ALTER TABLE ONLY catalog.drift_gate_canary
+    ADD CONSTRAINT drift_gate_canary_pkey PRIMARY KEY (id);
gate exit=1
```

**Đỏ.** Diff có +19 dòng, gồm đúng bảng giả và primary key của nó, không có
dòng nhiễu nào (đã lược comment `-- Name:` của `pg_dump` ở trên).

### Lần 2b — nửa sqlc của gate

Chạy trên `db/schema.sql` đã có bảng giả:

```
$ rm -f db/gen/*.go && sqlc generate && git diff --exit-code db/gen
+type CatalogDriftGateCanary struct {
+	ID   uuid.UUID
+	Note string
+}
gate exit=1
```

**Đỏ.** Cả hai nửa của gate đều bắt được migration giả. Sau đó cây code đã
được khôi phục bằng `git checkout -- db/schema.sql db/gen`.

### Trên CI — nhánh thử `ci-canary-drift` (đã xoá)

Nhánh thử thêm đúng một bước vào job `schema-drift`: thả migration giả ở
trên vào repo NestJS vừa checkout, **trước** bước sinh lại snapshot. Các
bước gate giữ nguyên. Run
[35209183464](https://github.com/duongbui234/flash-sale-golang/actions/runs/35209183464):

| Bước | Kết quả |
|---|---|
| Checkout NestJS (deploy key) | success |
| Báo to khi bỏ qua drift gate | skipped — tức là checkout **đã** thành công |
| pnpm install / CANARY — thả migration giả | success |
| Sinh lại snapshot (`25 migrations found`, `Applying migration 20991231000000_drift_gate_canary`) | success |
| **Đỏ nếu schema đã trôi** | **failure** — `::error::db/schema.sql đã trôi so với migrations của Prisma.` |

Đỏ ở đúng bước gate, vì đúng lý do. Không phải đỏ do hạ tầng.

**Đối chứng trên CI** là run
[35206530400](https://github.com/duongbui234/flash-sale-golang/actions/runs/35206530400)
(commit `5b8bace`, không có migration giả). Cùng job `schema-drift`, cùng
các bước, nhưng xanh: schema sinh lại trên máy CI khớp từng byte bản đã
commit. Vậy diff ở nhánh thử chỉ có thể đến từ migration giả.

Nhánh thử **không bao giờ merge**. Nó đã bị xoá cả local lẫn remote sau
khi lấy bằng chứng.

## R-42: `db/schema.sql` tự đủ, drift gate phủ schema `public` (bổ sung 2026-09-18)

### Vấn đề

`pg_dump` chỉ dump 6 schema nghiệp vụ. Schema `public` chứa ba thứ:
- extension `unaccent`, mà `catalog.immutable_unaccent()` gọi tới, và cột
  GENERATED `search_vector` dựa trên hàm đó;
- hàm plpgsql `uuid_generate_v7()`, là `DEFAULT` của 34 cột uuid;
- bảng `_prisma_migrations`, sổ sách riêng của Prisma.

Hai hệ quả:
1. `db/schema.sql` không nạp được vào DB trắng, nên job `integration` buộc
   phải replay migrations, tức là phụ thuộc repo NestJS.
2. Drift gate **mù** với mọi thay đổi ở `public`.

### Khảo sát (trước khi sửa)

| Phép thử | Kết quả |
|---|---|
| Chỉ thêm `-n public` | **Chưa đủ**: không sinh `CREATE EXTENSION`, phải thêm `-e unaccent` |
| Nạp bản có `-n public -e unaccent` vào DB trắng | Lỗi `schema "public" already exists`, vì dòng `CREATE SCHEMA public;` |
| Bỏ dòng đó rồi nạp, sau đó dump lại | Nạp exit 0; dump lại khớp đầu vào **0 dòng khác** |
| `sqlc generate` trên bản mới | `db/gen` giống từng byte |

Phát hiện thêm: `db/schema.sql` ghi cứng `16.15 (Debian 16.15-1.pgdg13+2)`
trong hai dòng `-- Dumped from/by`, trong khi script dùng tag trôi
`postgres:16`. Khi Docker Hub đẩy `postgres:16` lên bản mới, CI kéo image mới
về và gate **đỏ giả** dù schema không đổi.

### Thay đổi

- `scripts/schema-snapshot.sh`:
  - pin `PG_IMAGE=postgres:16.15`, cùng lập luận R-24 pin sqlc (`postgres:16.15`
    trùng image ID `f1c3376c…` với `postgres:16` đang có ở local, nên output
    không đổi);
  - thêm `-n public -e unaccent -T public._prisma_migrations` (sau review:
    `-e '*'` và bước tự kiểm extension, xem mục review bên dưới);
  - awk bỏ `-- Dumped from/by … version` và `CREATE SCHEMA public;`.
- CI `integration`: nạp `db/schema.sql` bằng `psql -v ON_ERROR_STOP=1`, bỏ
  checkout NestJS, pnpm và Prisma; service pin `postgres:16.15`.
- `test/integration/schema_snapshot_test.go`: 2 test tĩnh (chạy cả `-short`)
  và 1 test nạp vào database trắng (sau review: thêm 2 test).

### RED — trước khi sửa script

Ba test mới trên `db/schema.sql` cũ:

```
--- FAIL: TestSchemaSQL_CoDuPhuThuocSchemaPublic
    db/schema.sql thiếu "CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;"
    db/schema.sql thiếu "CREATE FUNCTION public.uuid_generate_v7() RETURNS uuid"
--- FAIL: TestSchemaSQL_KhongCoDongPhuThuocMoiTruong
    còn 2 dòng phụ thuộc môi trường: ["-- Dumped from database version 16.15 (Debian 16.15-1.pgdg13+2)" …]
--- FAIL: TestSchemaSQL_NapDuocVaoDatabaseTrang
    nạp db/schema.sql vào database trắng lỗi — file không tự đủ:
    ERROR: function unaccent(unknown, text) does not exist (SQLSTATE 42883)
```

Gate cũ, trên bản sao tạm của repo NestJS có thêm migration giả **chỉ đụng
`public`** (`CREATE FUNCTION public.drift_gate_public_canary() …`):

```
25 migrations found in prisma/migrations
Applying migration `20991231000001_public_canary`
All migrations have been successfully applied.
wrote db/schema.sql (2829 dòng)
script exit=0
$ git diff --exit-code db/schema.sql
gate exit=0
```

Migration giả **được áp thật**, nhưng file vẫn 2829 dòng như cũ và gate xanh.
Đây là bằng chứng gate mù với `public`.

### GREEN — sau khi sửa script

Cùng migration giả đó:

```
wrote db/schema.sql (2907 dòng)
+-- Name: drift_gate_public_canary(); Type: FUNCTION; Schema: public; Owner: root
+CREATE FUNCTION public.drift_gate_public_canary() RETURNS integer
gate exit=1
```

Sinh lại từ repo NestJS thật (không có migration giả):
- 2897 dòng; chạy hai lần **giống từng byte**;
- so với bản cũ: **+70 −2**. Hai dòng bị xoá đúng là hai dòng `-- Dumped
  from/by`, phần thêm chỉ gồm object của `public`;
- `make sqlc`: `db/gen` không đổi một byte;
- ba test mới: PASS; database thử được dọn (0 database `schema_selftest_*`
  sót lại).

Tổng duyệt job `integration` ở local: container `postgres:16.15` trắng, chạy
đúng lệnh nạp của CI (`psql exit=0`), rồi `go test ./test/integration/...`
với bộ biến môi trường của CI. Kết quả: 10 test, 9 PASS và 1 SKIP (test
xuyên backend cần NestJS chạy, tự skip như thiết kế). Bản đầu của ADR này ghi
nhầm "10 PASS"; review đã bắt được. `TestPgBouncer_SelfTestPass` qua
nghĩa là đủ 21 enum mà `pg.New` nạp lúc kết nối đều có trong file.

### Hệ quả

- Job `integration` không còn cần repo NestJS; chỉ `schema-drift` cần.
- So với DB replay migrations, DB dựng từ `db/schema.sql` **thiếu dữ liệu
  seed** mà migration chèn vào (row system user `iam.users`
  `00000000-0000-0000-0000-000000000000`, từ migration `phase_14_system_user`;
  `pg_dump -s` không dump data) và **thiếu bảng `_prisma_migrations`**. Test
  nào cần system user thì phải tự tạo nó.
- DB đó **không** thiếu GRANT/REVOKE nào: `pg_dump` hiện không sinh dòng nào,
  vì `REVOKE UPDATE, DELETE ON catalog.inventory_ledger FROM PUBLIC` là no-op
  (PUBLIC vốn không có các quyền đó; ACL thực tế của hai DB như nhau). Bản đầu
  của ADR này ghi sai điều ngược lại. Rủi ro thật nằm ở tương lai, với một
  GRANT/REVOKE **có hiệu lực**: lần đầu tiên trên một object để lại header
  `-- Name: …; Type: ACL` (awk không lọc header), nên gate đỏ nhưng diff không
  cho biết quyền gì; mọi thay đổi quyền sau đó trên object đó thì gate mù.
- **Gate không thấy phiên bản extension.** pg_dump không bao giờ in `VERSION`
  (chỉ in khi `--binary-upgrade`), nên `CREATE EXTENSION pg_trgm VERSION '1.3'`
  và `ALTER EXTENSION … UPDATE` không đổi byte nào. DB nạp từ file luôn có bản
  mặc định của image. Đây là giới hạn của pg_dump, không sửa được bằng script.
- Nâng Postgres: đổi `PG_IMAGE` và image service CI **cùng lúc** với một
  commit sinh lại `db/schema.sql`.

### Review đối nghịch R-42 (2026-09-18)

Có 4 góc nhìn (job CI, toàn vẹn gate, chất lượng test, độ đúng của tài liệu),
ra 12 phát hiện. Mỗi phát hiện được 2 người kiểm chứng độc lập tìm cách bác
bỏ. Không có phát hiện critical. Xử lý:

| Phát hiện | Xử lý | Bằng chứng |
|---|---|---|
| `-e unaccent` là **allowlist** (có `-n` thì pg_dump chỉ dump extension khớp `-e`). Migration thêm `pg_trgm` không làm file đổi byte nào: file không còn phản ánh đúng DB, và mất tính tự đủ ngay khi có object dùng tới extension đó | `-e '*'`, cộng **bước tự kiểm** trong script: mọi extension có OID ≥ 16384 (cùng luật "built-in" của pg_dump) trong DB dựng từ migrations phải có `CREATE EXTENSION` trong file, thiếu thì script `exit 1` | **RED:** giữ `-e unaccent`, migration giả `CREATE EXTENSION pg_trgm` → `LỖI: … THIẾU …: pg_trgm`, script exit 1. **GREEN:** `-e '*'` → exit 0, file có `CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;`, gate thấy +14 −0 (2 câu lệnh: `CREATE EXTENSION` và `COMMENT ON EXTENSION pg_trgm`). Với migration thật: giống từng byte bản đã commit |
| awk bỏ `SET check_function_bodies = false;`, mà từ R-42 file được **thực thi**. pg_dump xếp hàm trước bảng, nên hàm `LANGUAGE sql` đọc bảng sẽ làm việc nạp đỏ | Nơi nạp tự đặt option: CI dùng `docker exec -e PGOPTIONS='-c check_function_bodies=off'`, test dùng `napSchema` | **RED:** `TestNapSchema_ChapNhanHamThamChieuBangKhaiBaoSau` → `relation "public.t" does not exist`. **GREEN:** PASS. psql thật: không có PGOPTIONS thì `ERROR`, có thì exit 0 |
| Health check `pg_isready` qua Unix socket báo sẵn sàng cả khi server tạm lúc init đang chạy | `-h 127.0.0.1` ở service CI và ở vòng chờ của script | Tự đo trên `postgres:16.15`: có 2 lần dò socket=0 trong khi TCP=2. Hai người kiểm chứng **bất đồng** về xác suất xảy ra trên runner GitHub (một người tái hiện được khi đĩa chậm; người kia đo 8 run thật, thấy khoảng cách luôn đủ an toàn). Vẫn sửa vì rẻ và đã kiểm chứng |
| Cờ `-T public._prisma_migrations` không có test bảo vệ | `TestSchemaSQL_KhongChuaSoSachPrisma` | **Mutation:** chèn DDL `_prisma_migrations` vào `db/schema.sql` → FAIL; khôi phục → PASS |
| Tài liệu sai: "10 PASS"; "mất GRANT/REVOKE"; `\restrict` "từ 16.15"; commit message nói "script exit 1" | Sửa: 9 PASS + 1 SKIP; thứ thật sự mất là dữ liệu seed và `_prisma_migrations`; `\restrict` từ 16.10; chính xác là **gate** exit 1 | Đo lại, grep dump thô: 0 dòng GRANT/REVOKE |
| Rò database thử khi `go test` bị timeout; kiểm uuid chỉ nhìn nibble version | **Không sửa**: cả 2 người kiểm chứng kết luận không phải lỗi | — |

Tổng duyệt lại job `integration` với lệnh nạp mới: `psql exit=0`, rồi 12
test, **11 PASS và 1 SKIP**.

### Vòng cố phá các bản sửa (2026-09-18)

Sau khi sửa theo review, 3 tác tử khác cố phá riêng từng bản sửa.

| Kết quả | Xử lý | Bằng chứng |
|---|---|---|
| **Phá được bước tự kiểm extension.** Nó so chuỗi con bằng `grep -F`: chỉ cần một comment trong thân hàm chứa `CREATE EXTENSION IF NOT EXISTS pg_trgm ` là bước kiểm tưởng extension đã có | Postgres tự sinh **đúng dòng** mà pg_dump sẽ in (`format` + `quote_ident`, cùng luật quote với `fmtId` của pg_dump), rồi so **khớp cả dòng** (`grep -qxF`) | **RED:** bản sao script bị ép về `-e unaccent`, migration giả `pg_trgm` + hàm plpgsql có comment đó → script **exit 0**, file có 0 dòng `CREATE EXTENSION pg_trgm` thật. **GREEN:** cùng ca đó → exit 1, in đúng dòng còn thiếu |
| Extension nằm trong schema **không thuộc danh sách `-n`** (ví dụ `CREATE EXTENSION citext SCHEMA extensions`): bước kiểm báo ổn nhưng file nạp lỗi | Bước kiểm thứ hai: schema của mọi extension phải thuộc `SCHEMAS` hoặc `pg_catalog`. `SCHEMAS` là nguồn duy nhất của danh sách `-n` | **RED:** script HEAD → exit 0, rồi nạp file thì lỗi `schema "extensions" does not exist`. **GREEN:** exit 1, `citext (schema extensions)` |
| Gate không thấy phiên bản extension | Ghi thành giới hạn (mục Hệ quả): pg_dump không in `VERSION` | — |
| Test loader **xanh giả** khi shell có sẵn `PGOPTIONS='-c check_function_bodies=off'` | Test tự đặt `check_function_bodies = on` trước khi gọi `napSchema` | Mutant bỏ `SET` khỏi `napSchema`, chạy với `PGOPTIONS`: bản test cũ PASS (xanh giả), bản test mới FAIL `relation "public.t" does not exist` |
| Rò database `schema_selftest_*` khi `go test` bị giết giữa chừng (`-timeout`, Ctrl-C) | Ghi thành giới hạn trong comment, kèm câu lệnh dọn tay. CI không bị vì runner mới mỗi lần | — |
| Câu chữ: GRANT đầu tiên trên một object để lại header ACL (gate đỏ, không mù); "mọi hàm trước mọi bảng" là nói quá; pg_trgm làm gate thấy +14 dòng chứ không phải 2; test còn lại là bốn chứ không phải ba; sơ đồ spec đặt bước tự kiểm trước bước ghi file | Sửa từng câu | — |
| **Không phá được:** `PGOPTIONS` qua `docker exec -e` tới đúng phiên psql; YAML và health-cmd hợp lệ (actionlint sạch, cách đặt ngoặc kép giống run thật đã chạy); `SET` áp cho `Exec` sau trên cùng connection; test không phụ thuộc thứ tự (`-shuffle`, `-count=3`); OID 16384 đúng là ngưỡng `g_last_builtin_oid + 1` của pg_dump 16 | — | — |

Sau vòng này, sinh lại từ migration thật vẫn **giống từng byte** bản đã
commit, qua hai lần chạy.
