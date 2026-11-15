# SP3: Mutation CRUD — thiết kế

- **Ngày:** 2026-11-14. **Nhánh:** `sp3-spec` (master `43a78a8` + khảo sát KS3).
- **Spec gốc:** [`2026-09-12-flash-sale-go-migration-design.md`](2026-09-12-flash-sale-go-migration-design.md), §9 dòng SP3, §6.2 (parallel replay), §6.5 (nguy cơ #5, #6). **Mẫu:** [spec SP2](2026-10-05-sp2-auth-design.md).
- **Bằng chứng:** [khảo sát KS3](../research/2026-11-14-sp3-khao-sat.md), trích dạng `KS3 M<n> §x`. Bằng chứng thô ở `.superpowers/sdd/ks3/bang-chung/`.
- Đường dẫn Nest tính từ `backend/src/`. Spec này không chứa giá trị bí mật nào.

## 0. Quy trình

SP3 port khoảng 47 route ghi và 14 GET có xác thực của 9 module (KS3 M4), chia **7 lát**. Spec này thiết kế khung chung của SP3 (§1–§4) và **chi tiết lát 3a** (§5–§7). Lát 3b–3g mỗi lát có khảo sát bổ sung và addendum riêng trong file này trước plan của nó, như §12 và §13 của spec SP2.

**Trình tự mỗi lát:** khảo sát bổ sung, rồi addendum, rồi plan (`writing-plans`), rồi SDD, rồi PR lát (CI xanh cùng DoD của lát), rồi **một PR cắt cho mỗi route** (một dòng `routes.yaml` và một dòng `docs/cutover-log.md`, kèm bảng replaydiff chạy trên đầu master). Không gộp hai route trong một PR cắt.

**Luật dừng hỏi chủ dự án:** giữ nguyên 6 điểm của spec SP2 §0. Thêm điểm 7: cần ghi MinIO dev (từ lát 3d).

## 1. Phạm vi, mục tiêu, DoD

### 1.1 Lát

| Lát | Nội dung | Route cắt, theo thứ tự |
|---|---|---|
| **3a** | category write; **replaydiff** (parallel replay); app Nest offline tổng quát; database thử có id tất định | `POST /categories` → `PATCH /categories/:id` → `DELETE /categories/:id` → `PATCH /categories/:id/move` |
| 3b | feature-flags admin; invalidate Pub/Sub `feature-flags:invalidate` (nguy cơ #5) | khảo sát bổ sung quyết định |
| 3c | seller-application, shop (kể cả `GET /shops/me`); EventEmitter, audit | như trên |
| 3d | upload, product-image; so trạng thái bucket MinIO | như trên |
| 3e | product write; **Ownership, RequireRecentAuth** (dời từ SP2, QĐ6); outbox | như trên |
| 3f | voucher (admin, seller, claim) và 7 GET | như trên |
| 3g | review write; **Idempotency interceptor**; outbox, MQ, notification | như trên |

Thứ tự lát và phương án "category trước để dựng công cụ" do chủ dự án chốt ngày 2026-11-14.

### 1.2 Ngoài SP3

Consumer RabbitMQ và BullMQ, outbox publisher, cron (SP4). Các route khác dùng idempotency (order, payment, refund, flash-sale) thuộc SP4 và SP5.

### 1.3 DoD của SP3

Mọi route ghi của 9 module ở mode `go`, mỗi route qua **cổng route ghi** (§4.4). Mọi GET có xác thực của các module đó ở mode `go` sau shadow như SP1 (≥ 200 request, 0 diff). Đúng như §9 của thiết kế tổng: "parallel replay khớp cả response lẫn dump DB".

## 2. Sổ quyết định

| Mã | Quyết định | Nguồn |
|---|---|---|
| **QĐ3-1** | Chia 7 lát theo §1.1; lát 3a là category write cùng công cụ replay | chủ dự án, 2026-11-14 |
| **QĐ3-2** | Move chéo đồng thời tạo vòng cha–con (KS3 M2 §2.3, ứng viên e) **không port**: Go khoá cây category trong transaction và kiểm lại bên trong (ID-038, §6.4) | chủ dự án, 2026-11-14 |
| **QĐ3-3** | Database thử của replay có **id tất định**: `public.uuid_generate_v7()` bị thay bằng hàm sinh theo sequence (§4.2) | chủ dự án, 2026-11-14 |
| **QĐ3-4** | **Một app Nest offline tổng quát** (`scripts/probe/p-offline.mjs`) nhận danh sách module; `p-auth-offline.mjs` giữ nguyên | chủ dự án, 2026-11-14 |
| **QĐ3-5** | Các lỗi 500 hay hành vi lạ còn lại của category (ứng viên a–d, f–j) **port nguyên**, ghi vào `docs/nest-bugs.md` | theo QĐ3 của SP2 (port nguyên trừ khi hỏng dữ liệu hay an ninh) |
| **QĐ3-6** | Golden của route ghi SP3 **chỉ chụp từ app offline**: Nest sống ghi DB dev, mà DB dev chỉ được đọc | luật dừng điểm 2 |

## 3. Kiến trúc

### 3.1 Module

Category write nằm trong module đã có `internal/catalog/category` (bảng `catalog.categories` và `catalog.category_closures` đã thuộc module này theo `db/ownership.yaml:65-69`). Thêm:

- `db/query/catalog/category.sql`: các câu ghi (sqlc). Raw SQL closure của create và move chép **nguyên câu** của Nest (KS3 M2 §2.1), đổi tham số sang `$n`.
- `service.go`: `Create`, `Update`, `Move`, `Delete`.
- `handler.go`: bốn handler, chỉ làm việc HTTP (ADR-004 §5 luật 5).
- `dto.go`: ba DTO, kiểm bằng validator đã port ở SP2 (`platform/jsbody` cho thân, luật message của ValidationPipe).
- `Deps` thêm `Now func() time.Time` (nil ⇒ `clock.NowUTC`) như `iam/auth`, để replaydiff đặt đồng hồ.

Đếm product trước khi xoá đọc `catalog.products` (đã khai ở `db/ownership.yaml:130`).

### 3.2 Mount

Cả bốn route theo mẫu anonymize (`internal/iam/auth/module.go:153`):

    r.With(m.guards.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.CategoryCreate))).Post("/categories", m.h.create)
    … Patch("/categories/{id}", …CategoryUpdate…)
    … Patch("/categories/{id}/move", …CategoryUpdate…)
    … Delete("/categories/{id}", …CategoryDelete…)

Thứ tự lỗi phải khớp KS3 M1 §1.2: 401, rồi CSRF 403, rồi Permission 403, rồi mới đến DTO 400. `khongHuyCtx` cũng áp dụng: Nest không huỷ handler khi client ngắt kết nối, nên một transaction đã bắt đầu vẫn phải chạy xong.

## 4. Kiểm chứng route ghi của SP3

### 4.1 App Nest offline tổng quát (`scripts/probe/p-offline.mjs`, QĐ3-4)

Rút từ `p-auth-offline.mjs` phần dùng chung: database thử, Redis DB 15 dưới khoá file, đồng hồ ảo `Date`, hàng đợi `randomUUID`, 5 APP_GUARD theo ADR-001, ValidationPipe, filter và interceptor như `main.ts`, chế độ `--phuc-vu` có cổng điều khiển (`dong-ho`, `hang-doi`, `xoa`, `vet`). Đối số `--module category[,…]` chọn controller và provider từ một bảng khai báo trong script, mỗi lát thêm một mục vào bảng. Mẫu dựng của lát 3a là `.superpowers/sdd/ks3/bang-chung/hop-dong/p-cat.mjs`.

Chế độ thêm so với `p-auth-offline.mjs`:

- `--kiem-golden`: replay golden offline đã commit, giống `--kiem`.
- `--chup <file>`: chụp golden offline mới.
- `--dua <file>`: chạy song song N request, như KS3 M2 §2.3.

`p-auth-offline.mjs` **không đổi**, vì golden `auth-off-*` và oracle của SP2 đang phụ thuộc vào nó.

### 4.2 Database thử có id tất định (QĐ3-3)

Hàm dựng database thử của replay (cả bên N lẫn bên G) chạy thêm, **sau** khi nạp schema:

    CREATE SEQUENCE public.thu_uuid_seq;
    CREATE OR REPLACE FUNCTION public.uuid_generate_v7() RETURNS uuid LANGUAGE sql AS
      $$ SELECT ('01a00000-0000-7000-8000-' || lpad(to_hex(nextval('public.thu_uuid_seq')), 12, '0'))::uuid $$;

Bước `xoa` của cả hai bên chạy `ALTER SEQUENCE public.thu_uuid_seq RESTART`. Từ đó, id do DB sinh trùng nhau giữa N và G khi hai bên chạy cùng kịch bản. Điều kiện: Go **không tự sinh** id cho bảng nào mà Nest để DB sinh. Category đáp ứng (Prisma `dbgenerated`), và replaydiff phát hiện ngay nếu điều kiện này bị phá. Hàm chỉ được thay trên database tên `schema_selftest_<12 hex>`, kiểm tên trước như `kiemDBThu`.

`test/testdb` thêm `TaoDatabaseIDTatDinh(t)`. Các test cũ không đổi.

### 4.3 replaydiff (`test/shadow/replaydiff`)

Package mới, khung theo authdiff (`BenNest`, `BenGo`, `Xoa`, `TrangThai`). Dùng lại hàm xuất của `authdiff` (gửi HTTP, dump Redis, chuẩn hoá, so) mà **không refactor authdiff** trong lát 3a. Phần mới:

- **Kịch bản:** mỗi biến thể là một chuỗi bước (bước dựng SQL trên database của chính bên đó, rồi request đích). Một cặp là một biến thể chạy một lần ở N và một lần ở G, mỗi bên trên database riêng vừa `xoa`.
- **Dump DB theo bảng:** mỗi lát khai danh sách bảng và khoá sắp. Dump mọi cột, giá trị dạng văn bản của PG (`::text`), sắp theo khoá. Lát 3a dump `catalog.categories` (sắp theo `id`) và `catalog.category_closures` (sắp theo `ancestor_id, descendant_id`). Bảng không khai mà có số dòng đổi thì cũng báo lỗi: đếm `count(*)` của mọi bảng thường trong các schema ứng dụng trước và sau request, tương tự B2-M2 của SP2. Database thử nhỏ nên làm được. Không dùng `pg_stat_user_tables`, vì bộ đếm đó cập nhật trễ.
- **Thời gian phía server** (`NOW()`, KS3 M2 §2.2): giá trị cột thời gian không bằng đồng hồ ảo, không bằng giá trị seed và nằm trong cửa sổ giờ thật của request thì được thay bằng `<now-server>` ở **cả hai bên**. Giá trị nằm ngoài cửa sổ đó là diff. Mọi giá trị khác so tuyệt đối.
- **Khớp:** status, header không volatile, thân (so có cấu trúc, lá tuyệt đối) và dump hai bảng sau chuẩn hoá giống hệt nhau. Redis DB 15 so như authdiff.
- **Bảng kết quả** in theo route và biến thể: số cặp, số khớp, diff đầu tiên. Đây là bảng dán vào PR cắt.

### 4.4 Cổng route ghi (thay cổng QĐ7 cho SP3)

Một route được cắt khi, trên đầu master:

1. **replaydiff:** ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff.
2. **Golden offline** của route xanh trong CI, gồm `--kiem-golden` (app offline cho đúng mọi golden đã commit) và replay qua router Go.
3. **Test race** (chỉ những route có ID race) xanh.
4. Smoke trước HUP: Go `:8180` không token ⇒ 401 `Token không tồn tại`, trùng Nest. Smoke sau HUP chỉ dùng đường không ghi DB (401, 403 CSRF, 403 Permission), giống 2c.
5. Hồi quy: `TestAuthdiff_2a/2b/2c` 0 diff (route auth dùng chung guard).

Ma trận X của SP2 không áp dụng vì nó dành riêng cho phiên và token.

## 5. Lát 3a: hợp đồng HTTP

Toàn bộ hợp đồng là các bảng của KS3 M1 §1.3 và §1.4. Mỗi dòng của các bảng đó là một biến thể replaydiff (§7.2). Tóm tắt chỗ dễ sai:

- Status thành công: create 201, update, move và delete 200. `data` có thứ tự key `id, name, slug, iconUrl, level, position, parentId, isActive, createdAt, updatedAt`; DELETE trả `{"id": <id thô từ path>}`.
- Thứ tự kiểm: **create** kiểm slug rồi parent. **update** kiểm tồn tại rồi slug (bỏ qua khi slug trùng chính nó). **move** kiểm tồn tại, rồi `newParentId === id` (so chuỗi, phân biệt hoa thường), rồi vòng, rồi parent mới. **delete** kiểm tồn tại, rồi product sống, rồi con.
- `@IsOptional` cho qua `null`: `parentId: null` thành root; `newParentId` vắng hay `null` thành root. Ở update, `null` cho `name`, `slug`, `position` hay `isActive` ra 500 (cột NOT NULL; `slug: null` bỏ qua bước kiểm trùng), còn `iconUrl: null` xoá icon. Chỉ `name: null` đã đo (KS3 M1 §1.4); ba trường kia suy từ code, sẽ đo khi chụp golden.
- id hay `parentId` là chuỗi không phải uuid (kể cả `""`) thì đưa **nguyên** xuống PG và để PG ra 22P02, thành 500. Không tự kiểm uuid, như tiền lệ breadcrumb (SP1 §11.A).
- `update` với `{}`: **không** chạy UPDATE, `updated_at` giữ nguyên, trả dòng hiện có.
- Message 409 của delete: `Category còn <n> sản phẩm, không thể xoá` với `n` là số đếm.

## 6. Lát 3a: dữ liệu

### 6.1 Transaction và câu lệnh

- **create:** kiểm (ngoài transaction), rồi transaction gồm INSERT category (id do DB sinh, `created_at` = `updated_at` = `Now()`), INSERT closure tự trỏ, INSERT…SELECT closure của parent với depth + 1.
- **update:** kiểm, rồi `UPDATE … SET <các cột có trong thân>, updated_at = Now()`. Trường vắng không đổi; trường `null` ghi `NULL` (với `name` thì PG báo NOT NULL 23502, thành 500 như Nest). Thân rỗng thì chỉ SELECT.
- **move:** kiểm, rồi transaction: khoá (§6.4), kiểm lại, DELETE, INSERT cross join, UPDATE `level` với `updated_at = NOW()` (**câu của Nest, NOW() phía server**), UPDATE `parent_id` với `updated_at = Now()` (đồng hồ client), rồi SELECT.
- **delete:** kiểm, rồi DELETE. FK RESTRICT của product đã soft-delete thành 500 (NB, ứng viên g).

### 6.2 Thời gian (nguy cơ #6)

Chép đúng nguồn của Nest (KS3 M2 §2.2): cột do Prisma ghi thì Go dùng `Now()` (UTC, cắt về ms); cột do raw SQL ghi `NOW()` thì Go giữ nguyên `NOW()` trong SQL. Self-test TimeZone lúc boot đã có; thêm test tích hợp xác nhận `NOW()` qua pool của Go ghi ra giá trị UTC.

### 6.3 Lỗi Nest port nguyên (QĐ3-5)

Cấp số khi viết vào `docs/nest-bugs.md` ở lát 3a, nối tiếp NB-058. Ứng viên a, b, c, d, f, g, h, i, j của KS3 M2 §2.4. Mỗi NB ghi test khoá phía Go, golden offline và biến thể replaydiff tương ứng.

Race slug (d) cho ra 500 ở Go một cách tự nhiên: kiểm ngoài transaction, INSERT gặp 23505, lỗi không phải HttpException nên ra 500.

### 6.4 ID-038: khoá cây category (QĐ3-2)

- **Cơ chế:** câu đầu tiên trong transaction của **move** và **create** là `SELECT pg_advisory_xact_lock(hashtext('catalog.category_tree'))`. Chuỗi literal được hash **phía server**, theo quy ước của nguy cơ #1. Sau khi có khoá, move kiểm lại (node còn tồn tại, parent mới còn tồn tại, không vòng); create kiểm lại parent còn tồn tại.
- **Lỗi khi kiểm lại:** dùng **đúng message và status** của bước kiểm tương ứng ngoài transaction (400 vòng, 404 parent hay node). Khi không có race, response và DB **giống hệt Nest**, nên replaydiff vẫn 0 diff.
- **Tại sao khoá toàn cây:** create dưới một node đang bị move cũng chép closure cũ (cùng loại lỗi). Ghi category là thao tác hiếm của ADMIN, khoá toàn cục không đáng kể.
- **Cửa sổ strangler:** khoá chỉ bảo vệ các transaction **của Go**. Move được cắt cuối cùng (§1.1). Trước đó, move ở Nest vẫn có lỗi gốc. Sau khi move và create cùng ở Go, lỗi biến mất. Ghi điều này vào dòng ID-038.
- **Test:** `TestMove_DuaCheo_KhongVong` (Go, database thử, hai move chéo × 50 lượt: không lượt nào có vòng, đúng một request nhận 400 ở mỗi lượt khi lệnh còn lại tạo ra quan hệ chặn) và `TestCreate_DuaMove_ClosureDung`. Ca đua của Nest (`p-offline.mjs --dua`) lưu thành oracle `testdata/dua-move-nest.jsonl` để ghi lại hành vi bị bỏ, không so.

## 7. Lát 3a: kiểm chứng

### 7.1 Golden offline

Một golden cho mỗi dòng của KS3 M1 §1.4 (65 ca thường; 2 ca race đi theo §6.4), tên `category-off-<ca>`, nguồn `probe:p-offline`. Golden mang thân request, status, header không volatile, thân response (id đã tất định theo §4.2) và dump hai bảng sau. CI replay chúng qua router Go trên database thử có id tất định.

### 7.2 Biến thể replaydiff

Tối thiểu mỗi dòng của KS3 M1 §1.4 là một biến thể, cộng chuỗi nhiều bước: create rồi move rồi delete; move hai tầng; update slug rồi create trùng slug cũ. Mỗi biến thể ≥ 5 cặp, mỗi route ≥ 100 cặp (§4.4).

### 7.3 DoD lát 3a

1. `p-offline.mjs --module category` cho golden offline 0 lệch so với dist; `--kiem-golden` xanh.
2. replaydiff chạy được với 4 route category, 0 diff, đạt ngưỡng §4.4.
3. Test ID-038 xanh; oracle đua Nest được commit.
4. NB mới và ID-038 có trong `docs/nest-bugs.md` và `docs/intentional-diffs.md`.
5. CI xanh 3 job. `TestAuthdiff_2a/2b/2c` 0 diff.
6. `routes.yaml` **chưa đổi**. Mỗi route cắt trong PR riêng theo §0.

## 8. Còn để người làm quyết

- Bố cục mã của `p-offline.mjs` (tách module con hay giữ một file) và cách tái dùng mã từ `p-auth-offline.mjs` mà không đổi file đó (chép, hay import qua một file chung mới).
- API Go của replaydiff (tên kiểu, cách khai kịch bản), miễn đạt §4.3.
- Cách tiêm `Now` vào `category.Deps` và vào router của replaydiff, theo mẫu `cmd/api/wire.go:68`.
- Sinh câu UPDATE động của `update` bằng `store_dynamic` (squirrel, có allowlist cột) hay bằng bốn câu sqlc. Đề xuất: `store_dynamic`, vì thiết kế tổng §7.1 dành nó cho đúng loại câu này.

## Ghi chú sau plan (lát 3a, 2026-11-14)

Lệch giữa spec và bản làm, theo bằng chứng (ledger `.superpowers/sdd/2026-11-14-sp3a-category-write/progress.md`):

1. **§5 `newParentId: ""`** không thành root: Nest `parentId: dto.newParentId ?? null` giữ `""` ⇒ Prisma lỗi uuid ⇒ ROLLBACK ⇒ 500. Go theo Nest (`TestMove_ChaRong_500`, NB-059).
2. **§6.1, §8 UPDATE của update** là một câu sqlc tĩnh (cờ `set_*` + `CASE`), không `store_dynamic`: cùng tập cột đổi như Prisma, không qua squirrel. `null` cho cột NOT NULL ⇒ PG 23502 ⇒ 500 (Prisma từ chối ở client ⇒ 500; NB-061).
3. **Transaction** của create và move tuân ID-035 qua `pg.BatDauTxHan` (hạn `maxWait`/`timeout` theo NODE_ENV). `TxHan` không cài DBTX (luật L6-sql cấm chuyển tiếp chữ SQL); bên gọi dùng `TxHan.Chay(ctx, func(pgx.Tx) error)`.
4. **`khongHuyCtx`** dời từ `iam/auth` thành `guard.KhongHuyCtx`, bọc cả bốn route ghi category.
5. **§4.1, §7.1 golden offline** ở `test/golden/offline/` với danh sách `category.muc.jsonl`, chụp bằng `p-offline.mjs --ghi-golden` — không qua `requests.yaml` (đọc strict) hay `capture-golden.sh`. Cổng điều khiển của `p-offline.mjs` chỉ có `dong-ho`, `xoa`.
6. **ID-023** (Go không parse thân urlencoded) phủ thêm bốn route category: golden `category-off-c-than-urlenc` và replaydiff chỉ so status và DB.
7. Kết quả cổng trên nhánh lát: replaydiff 480 cặp 0 diff; 65/65 golden offline khớp; hồi quy authdiff 2a/2b/2c PASS.

## 9. Addendum lát 3b: feature-flags admin và bootstrap

**Bằng chứng:** [KS3b](../research/2026-11-14-sp3b-khao-sat.md), trích dạng `KS3b §x`. Bằng chứng thô ở `.superpowers/sdd/ks3b/bang-chung/`. Mọi mục §1–§4 vẫn áp dụng; mục này chỉ ghi phần riêng của 3b.

### 9.1 Sổ quyết định

| Mã | Quyết định | Nguồn |
|---|---|---|
| **QĐ3b-1** | Mỗi lần Go ghi flag thành công: `HDEL feature-flags:cache <name>` rồi `PUBLISH <kênh> <payload>`, đúng như Nest (KS3b §2.3). Kiểm chéo "Go ghi ⇒ L1 của Nest bị xoá" (§9.7 điểm 4) là **điều kiện cắt** route ghi đầu tiên | chủ dự án, 2026-11-14 |
| **QĐ3b-2** | `GET /admin/feature-flags/:name` ở Go đọc thẳng PG, không L1, không L2, không subscribe. Lệch so với Nest ghi thành ID-039 (§9.6) | chủ dự án, 2026-11-14 |
| **QĐ3b-3** | Các lỗi 500 và hành vi lạ a–e, g–i của KS3b §2.7 port nguyên (theo QĐ3-5) | chủ dự án, 2026-11-14 |
| **QĐ3b-4** | `GET /feature-flags/bootstrap` (public) gộp vào 3b | chủ dự án, 2026-11-14 |
| **QĐ3b-5** | Các GET của 3b **không** đi shadow trên dev (shadow cần token ADMIN). Thay vào đó, GET qua cổng §4.4 bằng replaydiff offline. Thứ tự cắt: `POST` → `PATCH` → `DELETE` → `GET /admin/feature-flags` → `GET /admin/feature-flags/{name}` → `GET /feature-flags/bootstrap` | chủ dự án, 2026-11-14 |

QĐ3b-5 sửa §1.3 ("GET có xác thực đi shadow") cho riêng lát này.

### 9.2 Module

Module Go mới `internal/featureflag` (owner `featureflag` theo `db/ownership.yaml:216`), gồm:

- `db/query/featureflag/feature_flag.sql` (sqlc): `ListFlags` (`ORDER BY name`), `GetFlagByName`, `InsertFlag` (id do DB sinh), `UpdateFlagVersioned` (`WHERE name = $ AND version = $`, `version = version + 1`), `DeleteFlagByName`. Cột trả về theo thứ tự trường Prisma.
- `service.go`: `List`, `Get`, `Create`, `Update`, `Delete`, `Bootstrap`.
- `invalidate.go`: `HDEL` rồi `PUBLISH`. Kênh đọc từ `FEATURE_FLAGS_PUBSUB_CHANNEL`, mặc định `feature-flags:invalidate`, thêm vào `platform/config`.
- `evaluator.go`: port `evaluateFlag` và `hashBucket` (SHA-256 của `"<name>:<userId>"`, 8 ký tự hex đầu thành số nguyên không dấu, `% 100`).
- `dto.go`, `handler.go`, `module.go`; nối trong `cmd/api`. `Deps` có `Now`, `Env`, `Logger` như category.

Mount:
- ghi: `ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.FeatureFlagManage))` kèm `guard.KhongHuyCtx`;
- GET admin: `Protected(guard.JWTLai(), guard.Perm(authz.FeatureFlagManage))`;
- bootstrap: `Public()`.

`platform/audit` thêm `OldValue` (mask như `newValue`), vì hiện `Muc` bỏ trường này (auth luôn để NULL).

### 9.3 Hợp đồng HTTP

Toàn bộ là KS3b §1. Mỗi ca đơn của `kq.jsonl` và `ket-qua-n.jsonl` thành một biến thể replaydiff (§9.7). Chỗ dễ sai:

- Thân thành công lồng `data` hai tầng: `{success, data: {data: <flag>|[…], total?}, msg}`. Trường flag theo thứ tự Prisma; ngày là ISO có ms và `Z`.
- DELETE trả **204, thân rỗng, không `Content-Type`**.
- GET `:name` vắng ⇒ 200 `{data: null}`. Lỗi PG khi đọc (ví dụ NUL) **cũng** ⇒ 200 `{data: null}`, vì Nest nuốt lỗi trong `FeatureFlagsCache.get`.
- `:name` không validate. `%FF` ⇒ 400 `Failed to decode param '%FF'` (theo tiền lệ của SP1).
- DTO dùng thông báo đầu tiên theo thứ tự của class-validator, ví dụ `rolloutPercentage: "5"` ⇒ `must not be greater than 100`, `expectedVersion` thiếu ⇒ `must not be less than 1`. `jsquery` thêm `IsArray`, `IsString({each})`, `Matches` kèm thông báo riêng, `Min`, `Max`. Kỳ vọng lấy từ corpus Node `scripts/probe/p-feature-flag-dto.mjs`, không chép tay.
- Lỗi 500 port nguyên (QĐ3b-3, KS3b §1.3):
  - create trùng `name` (23505);
  - NUL trong chuỗi;
  - PATCH có field optional `null` mà cột là NOT NULL. Ca này ⇒ 500 **kể cả khi flag vắng**, nên Go kiểm sau DTO, trước truy vấn ghi;
  - `expectedVersion` > int32.

### 9.4 Dữ liệu

- **create:** INSERT với `created_at` = `updated_at` = `Now()` (đồng hồ client, như Prisma); `created_by_id` = `updated_by_id` = user. Mặc định: `enabled false`, `rollout 0`, mảng `[]`, `description` vắng hay `null` ⇒ NULL.
- **update:** giữ đúng thứ tự của Nest và **không transaction** (KS3b §2.1):
  1. SELECT before;
  2. UPDATE có điều kiện version (`updated_at = Now()`, `updated_by_id`);
  3. 0 dòng ⇒ SELECT: vắng ⇒ 404 `Feature flag "<name>" not found`, còn ⇒ 409 `Version mismatch: expected X, got Y. Refresh và thử lại.`;
  4. ≥ 1 dòng ⇒ SELECT after.

  Trường vắng thì không đổi; `description: null` ghi NULL. Thân chỉ có `expectedVersion` vẫn tăng version.
- **delete:** SELECT before rồi DELETE; 0 dòng ⇒ 404, không audit, không publish.
- **Sau khi ghi thành công**, theo thứ tự của Nest:
  1. audit bất đồng bộ (`platform/audit`; `feature_flag.created|updated|deleted`, `entity_type` `FeatureFlag`, `old_value`/`new_value` 10 khoá như KS3b §2.2);
  2. `HDEL`: lỗi ⇒ warn rồi đi tiếp (như `deleteL2Safe`);
  3. `PUBLISH`: lỗi ⇒ 500, dù DB đã ghi (như Nest).
- **Payload `PUBLISH`** đúng byte: `{"flagName":"<name>","version":<n>,"action":"updated"|"deleted"}`.

  | Thao tác | `version` | `action` |
  |---|---|---|
  | create | 1 | `updated` |
  | update | version mới | `updated` |
  | delete | before + 1 | `deleted` |

- **Kill switch** (`killSwitch` và `enabled` đổi): log warn `Kill switch flag "<name>" toggled to <bool> by user <id>`. Metric tuỳ người làm.
- Go **không seed** 5 flag DEFAULT (KS3b §2.5).

### 9.5 Bootstrap (QĐ3b-4)

- Port `FeatureFlagsPublicController.bootstrap`:
  - `findAll` theo `name`, lọc `clientVisible`, tính `evaluateFlag` cho từng flag;
  - trả `{flags: {<name>: bool…}, evaluatedAt: <ISO now>}`, trong đó `evaluatedAt` dùng `Now()`.
- **Parse JWT kiểu best-effort:**
  - `Authorization` tách bằng `split(' ')`; phải là `Bearer` và token khác rỗng;
  - `jwtService.verify` theo secret access và tuỳ chọn của `JwtModule` Nest;
  - `tokenType` phải là `access`;
  - mọi lỗi ⇒ ẩn danh, không 401;
  - không kiểm phiên hay blocklist.
- Plan **đo trước** bằng app offline (KS3b chỉ đọc code phần này): token hết hạn, sai secret, refresh token, `Bearer  x` hai dấu cách, thiếu `sub` hay `role`, `role` lạ, không có flag `clientVisible`.
- `evaluatedAt` là trường volatile: replaydiff và golden thay nó bằng `<now>` ở cả hai bên.

### 9.6 ID và NB

- **ID-039** (QĐ3b-2): Go không giữ L1 hay L2 cho `GET /admin/feature-flags/:name`.
  - Nest trả L1 cũ khi DB đổi mà không có invalidate; Go luôn đọc PG.
  - Nest `HGET` L2 khi hụt L1 và `HSET`+`EXPIRE 60` khi PG có; Go không chạm Redis.
  - Hai bên khác nhau chỉ trong hai trường hợp: flag được tạo sau khi Nest boot (Nest ghi L2, Go không), và DB bị sửa ngoài luồng ghi (ca f).
- **NB-069…** cho ứng viên a–e, g–i của KS3b §2.7. Mỗi NB ghi test khoá phía Go, golden offline và biến thể replaydiff.

### 9.7 Kiểm chứng

1. **`p-offline.mjs`:** thêm mục `feature-flags` vào bảng `MODULE`, gồm `FeatureFlagsAdminController`, `FeatureFlagsPublicController` và service, repository, cache, pubsub, audit **thật**, cùng metrics giả.
   - Kênh Pub/Sub luôn là kênh thử riêng: script **từ chối chạy** nếu `FEATURE_FLAGS_PUBSUB_CHANNEL` bằng kênh mặc định.
   - `xoa` đặt lại DB **rồi warm lại L1** (gọi `warmL1()` hoặc dựng lại app).
   - Seed `test/testdb/seed/feature-flags-ks3b.sql` gồm 5 flag DEFAULT với id cố định, cộng `ks_a`, `ks_b`, `ks_kill`. Seed nạp ở cả hai bên, vì Go không seed.
   - Cổng điều khiển thêm `pub` để trả và xoá danh sách message đã nghe.
2. **replaydiff (`KichBan3b`):**
   - dump `platform.feature_flags` (sắp theo `name`) và `platform.audit_logs` (sắp theo `created_at, id`, đều tất định);
   - trước khi dump thì chờ audit ghi xong: Go dùng `audit.Bo.Cho`, Nest chờ promise của `AuditService`;
   - so danh sách message Pub/Sub theo thứ tự, đúng byte;
   - hash `feature-flags:cache` so như Redis của SP2 (TTL ±3 s).
   - ≥ 100 cặp mỗi route, kể cả các GET (QĐ3b-5); mỗi biến thể ≥ 5 cặp.
3. **Golden offline** `feature-flags-off-*` cho mỗi ca đơn; `--kiem-golden` và replay qua router Go trong CI.
4. **Kiểm chéo backend** (QĐ3b-1), tên `TestFeatureFlag_GoGhiXoaL1Nest`:
   - app offline `--phuc-vu` (L1 thật, subscribe kênh thử) đọc `ks_a` để L1 ấm;
   - Go `PATCH`, `DELETE`, `POST` trên cùng database thử, cùng kênh;
   - app offline đọc lại thì thấy giá trị mới.
   - Có thêm ca đối chứng: Go tắt invalidate ⇒ app offline trả giá trị cũ, chứng minh test bắt được lỗi.
5. **Race** (KS3b §2.6), test Go:
   - `TestUpdate_DuaCungVersion`: đúng một 200 và một 409, một audit, một publish;
   - `TestCreate_DuaTrungTen`: một 201 và một 500.

### 9.8 Cổng cắt 3b

Gồm §4.4 điểm 1, 2, 4, 5, cộng các điểm sau:
- **Route ghi:** §9.7 điểm 4 và 5 xanh trên đầu master.
- **Smoke sau HUP, route ghi:** như 3a (401, 403 CSRF, 403 Permission với USER).
- **Smoke sau HUP, GET admin:** không token ⇒ 401; USER ⇒ 403. Không gửi request ADMIN nào lên dev.
- **Bootstrap:** smoke ẩn danh qua `:8000`, so `flags` với Nest `:8100` trước HUP. Đây là đọc thuần, chỉ có `ZADD` của RateLimit.

### 9.9 DoD lát 3b

1. `p-offline.mjs --module feature-flags` cho golden offline 0 lệch; `--kiem-golden` xanh; corpus DTO khớp.
2. replaydiff 6 route 0 diff, đạt ngưỡng §9.7.
3. Kiểm chéo backend và race xanh.
4. ID-039 và NB mới có trong tài liệu; dòng nguy cơ #5 trong `docs/cutover-log.md` ghi rằng Go là người publish.
5. CI xanh 3 job; `TestAuthdiff_2a/2b/2c` và `TestReplaydiff_3a` 0 diff.
6. `routes.yaml` chưa đổi; mỗi route cắt trong PR riêng theo QĐ3b-5.

### 9.10 Còn để người làm quyết

- Đặt evaluator và invalidate trong `internal/featureflag`, hay tách ra `platform` để SP5 (đặt đơn flash-sale, người đọc giữ L1) dùng lại. Subscriber của Go thuộc SP5, không thuộc lát này.
- Cách app offline chờ audit (bọc `AuditService.log` để giữ promise, hay đợi số dòng audit ổn định).
- Hình dạng API `KichBan3b` và cách khai cột volatile `evaluatedAt`.

### Ghi chú sau plan (lát 3b)

Đã cài sáu route, chưa đổi `routes.yaml`. Node oracle v24.15.0, dist NestJS hiện có; mọi lượt oracle dùng database thử và Redis DB15, kênh `ks3b-…` riêng.

| Route | Biến thể | Cặp | Khớp | Diff |
|---|---:|---:|---:|---:|
| DELETE /api/v1/admin/feature-flags/{name} | 6 | 102 | 102 | 0 |
| GET /api/v1/admin/feature-flags | 7 | 105 | 105 | 0 |
| GET /api/v1/admin/feature-flags/{name} | 12 | 108 | 108 | 0 |
| GET /api/v1/feature-flags/bootstrap | 17 | 102 | 102 | 0 |
| PATCH /api/v1/admin/feature-flags/{name} | 29 | 145 | 145 | 0 |
| POST /api/v1/admin/feature-flags | 44 | 220 | 220 | 0 |

115 biến thể, 782 cặp; mỗi biến thể ≥5, mỗi route ≥100. Dấu bảng `548f87d29ed2de07`. Mutation create `action:created` làm 64 cặp lệch Pub/Sub; đã khôi phục `updated`. Golden Nest 110/110 và router Go 110/110. Kiểm chéo L1 Nest cả ca cùng kênh và đối chứng khác kênh đều PASS.

Quyết định khi thực thi:

- `DanhTinh` đặt trong `authn` để tránh import vòng; evaluator nhận kiểu đó.
- `EachIsStringThan` trên giá trị không phải mảng kiểm chính giá trị như class-validator; `IsArrayThan` chặn chuỗi, corpus Node khoá kết quả.
- sqlc sinh tại `internal/featureflag/internal/featureflagdb`, query `featureflag.sql` theo luật ownership. Version đầu vào ép bigint rồi int4 để overflow trả 500 như Prisma.
- Prisma từ chối null ở cả hai cột mảng dù PG cho phép; service kiểm trước UPDATE. Audit SQL thêm `old_value`, mask dùng chung old/new.
- `NewService` không nhận Redis thừa; chỉ Invalidator dùng Redis. Flag dùng tag JSON theo thứ tự Prisma và `httpx.Time` như category.
- GET admin dùng `ProtectedCSRF(JWTLai, Perm)` có sẵn: CSRF bỏ qua GET/HEAD, cùng thứ tự guard Nest; không mở rộng API Protected. IAM trả bộ ghi audit để feature flags dùng chung một drain.
- Replaydiff subscribe kênh N/G, dùng kênh barrier riêng để drain đúng thứ tự thay endpoint pub. ID-039 chỉ miễn so hash `feature-flags:cache`; mọi key Redis khác, response, DB/audit và payload Pub/Sub vẫn so.
- Chuỗi nhiều bước khoá trong replaydiff; golden đơn reset sau mỗi request. Ca bootstrap rỗng phải xoá bốn flag visible (ba DEFAULT và `ks_b`).
- Probe kiểm golden tự sinh kênh thử khi thiếu; `--phuc-vu` vẫn từ chối kênh vắng, mặc định, hay không có prefix `ks3b-`. Correlation ID/user-agent thử cố định, không mask audit provenance.
- Kiểm chéo cần dist Nest: thiếu artifact thì Skip rõ như các probe ở CI, nhưng `RUN_REPLAYDIFF=1` thiếu artifact là lỗi. Cổng local phải chạy kiểm chéo trước cắt.
- Dùng `make test` theo CI (repo không có `make test-unit`). Không thêm alias hoặc dependency.

Ghi nhận vận hành: lượt test router ban đầu đã publish invalidate cho tên thử `ks_moi` lên kênh mặc định qua Redis DB15 do helper chưa cấu hình kênh. Đã sửa `testDeps` dùng `ks3b-router-test` trước các lượt tiếp theo. Request feature flags chỉ ghi database thử. Tuy nhiên .env bật RUN_CROSS_BACKEND=1 đã khiến các lượt suite rộng chạy bộ auth X cũ trên dev (audit, phiên, login_attempts); depsRedisThat cũ cũng dùng Redis dev theo config. Đã dừng lượt kiểm khi phát hiện, không xoá dữ liệu dev để hoàn tác. Mọi lượt xác minh sau đó tắt RUN_CROSS_BACKEND, helper Redis dùng DB15 có khoá và kênh ks3b riêng. Đây là sự cố phạm vi kiểm thử, không được xem là không có ghi dev.

Review cuối có ba phát hiện và đã sửa trong một lượt: constructor Invalidator từ chối kênh mặc định khi client Redis ở DB15 (DB0 vẫn cho phép mặc định); JWT dùng UseNumber để giữ Infinity trong mảng, lỗi ép chuỗi object chỉ truyền ra khi evaluator thật sự cần băm; ví dụ lệnh sinh DTO trỏ đúng corpus feature flags. `danhGia` trả thêm error và danh tính giữ dấu lỗi ép chuỗi để bảo toàn thứ tự short-circuit của Nest, không biến claim đã verify thành ẩn danh.

Ruling bổ sung khi xác minh: các helper Redis integration cũ được đổi sang `testredis.DB15` để cổng toàn repo không ghi Redis dev; bốn test DB15 đã RED DB0 → GREEN DB15. `make test-int` luôn tắt `RUN_CROSS_BACKEND` (bộ auth dev vẫn chạy riêng bằng lệnh opt-in trực tiếp). Giữ `REDIS_DB` mô tả DB dev, không đặt nó bằng 15: testredis dùng biến đó để ngăn FLUSHDB nhầm DB dev.

Xác minh cuối trên mã đã sửa:

- `make lint test`: PASS; gofmt sạch, không thêm dependency, `routes.yaml` không đổi.
- Integration: lượt an toàn chạy tuần tự cho toàn bộ package; các package ngoài `cmd/api` đều PASS (`test/integration` 317.177s). Hai ca `cmd/api` bị ảnh hưởng bởi đổi helper đã sửa; chạy lại **toàn bộ** `RUN_CROSS_BACKEND=0 RUN_REPLAYDIFF=1 go test -count=1 ./cmd/api -v` PASS 144.523s. Không lặp lại các package probe không đổi đã xanh. Những lượt trước từng timeout do tranh DB15, từng panic do kênh thử thiếu và hai test helper đỏ được giữ trong log; không coi chúng là lượt xanh.
- Replay cuối: 3a 480/480, 3b 782/782, 0 diff; dấu bảng không đổi. Authdiff 2a/2b/2c đã PASS 245/259/203 cặp.
- Golden offline feature flags Nest 110/110 và router Go 110/110; category 65/65. Kiểm chéo L1 cả cùng kênh và đối chứng khác kênh PASS. Race feature flags `-race -count=3` PASS.
- Review độc lập có ba phát hiện đã sửa; không còn finding hoãn. Chưa chạy CI GitHub hay cắt route. Giữ workspace/log kiểm thử để truy vết sự cố phạm vi ở trên.
