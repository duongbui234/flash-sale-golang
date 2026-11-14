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
