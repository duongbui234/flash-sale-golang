# Khảo sát SP1 lát 1b

> Khảo sát ngày 2026-09-19, sau khi lát 1a merge (PR #4) và `categories/tree` đã cắt sang Go (PR #5). Sáu mảng khảo sát song song: đọc code NestJS (chỉ đọc) và **probe NestJS đang chạy** (`:8100`, chỉ GET, cộng 1–2 lần login bằng tài khoản smoke), đọc DB dev chỉ đọc. Mỗi khẳng định trọng yếu được một người phản biện độc lập kiểm lại bằng probe. Kết quả phản biện ở cuối mỗi mảng: **khẳng định bị bác thì bản sửa mới là đúng, và bản sửa thắng nội dung báo cáo phía trên nó**.

> Các script probe (`prisma-capture.cjs`, `probe*.py`, `chiprobe/`…) nằm trong scratchpad của phiên và không được commit.


---

# Mảng Category: breadcrumb và descendants

## Khảo sát lát 1b: `GET /api/v1/categories/:id/breadcrumb` và `GET /api/v1/categories/:id/descendants`

Quy ước: **[PROBE]** là kết quả chạy thật (Nest :8100, psql chỉ đọc, Prisma 7.8.0 thật chạy offline, Go/chi thật trong scratchpad). **[CODE]** là suy ra từ code, chưa chạy. Script probe nằm ở `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/` và chưa commit:
- `prisma-capture.cjs`, `pc2.cjs`: PrismaClient + PrismaPg + CategoryService thật, nạp từ `backend/dist`, chạy trên một `pg.Pool` giả. Pool giả ghi lại SQL và trả dòng soạn sẵn; probe **không mở kết nối DB nào**.
- `probe_http.py`, `probe2.py`: gửi GET/HEAD tới Nest.
- `q1.sql`, `q2.sql`, `q3.sql`: đưa vào psql.
- `chiprobe/`, `jsonprobe/`, `sqlcprobe/`: chương trình Go nhỏ, chạy chi v5.3.2 / encoding/json / sqlc v1.31.1.

Không đăng nhập Nest, vì cả hai route đều `@Public()`. Không có POST nào.

---

### 1. Nguồn Nest

- Controller: `category.controller.ts:27-33` (descendants), `:35-41` (breadcrumb). Cả hai `@Public()`, `@Param('id') id: string`, **không pipe**, không DTO query. `@Get('tree')` khai ở `:19`, **trước** `:id/...`.
- Service:
  - `category.service.ts:93-100` `getDescendants(id, includeSelf=false)`: controller không truyền `includeSelf`, nên điều kiện luôn là `depth > 0`.
  - `category.service.ts:112-120` `getBreadcrumb`: 404 **chỉ khi** `closures.length === 0`. Điều kiện này không kiểm category có tồn tại hay không.
- Không lọc `is_active`: category tắt vẫn xuất hiện ở cả hai route [CODE].
- Model: `prisma/models/catalog/category.prisma`. `CategoryClosure` có PK `(ancestorId, descendantId)`, index `(descendantId, depth)`. Cả hai FK đều `ON DELETE CASCADE` (`db/schema.sql:1491-1492, 1864, 2657-2666`).
- Prisma 7.8.0, adapter-pg 7.8.0. Generator không có `previewFeatures`, nên `include` **không** dùng JOIN mà tách thành 2 query [PROBE].

### 2. SQL mà Prisma phát ra [PROBE, `prisma-capture.cjs`]

Mỗi request luôn chạy **đúng 2 query**, kể cả khi Q1 rỗng. Chuỗi SQL chép nguyên văn, có dấu cách ở cuối.

**descendants, Q1** (args `[id, 0, "0"]`):
```sql
SELECT "catalog"."category_closures"."ancestor_id", "catalog"."category_closures"."descendant_id", "catalog"."category_closures"."depth" FROM "catalog"."category_closures" WHERE ("catalog"."category_closures"."ancestor_id" = $1 AND "catalog"."category_closures"."depth" > $2) ORDER BY "catalog"."category_closures"."depth" ASC OFFSET $3 
```

**breadcrumb, Q1** (args `[id, "0"]`):
```sql
SELECT "catalog"."category_closures"."ancestor_id", "catalog"."category_closures"."descendant_id", "catalog"."category_closures"."depth" FROM "catalog"."category_closures" WHERE "catalog"."category_closures"."descendant_id" = $1 ORDER BY "catalog"."category_closures"."depth" DESC OFFSET $2 
```

**Q2, chung cho cả hai route.** Dùng `IN` với danh sách tham số, **không phải `ANY`**. Không có ORDER BY. Id lấy theo thứ tự dòng của Q1 và không khử trùng:
```sql
SELECT "catalog"."categories"."id", "catalog"."categories"."name", "catalog"."categories"."slug", "catalog"."categories"."icon_url", "catalog"."categories"."level", "catalog"."categories"."position", "catalog"."categories"."parent_id", "catalog"."categories"."is_active", "catalog"."categories"."created_at", "catalog"."categories"."updated_at" FROM "catalog"."categories" WHERE "catalog"."categories"."id" IN ($1,$2,$3) OFFSET $4 
```

Khi Q1 rỗng, Q2 vẫn chạy với `... WHERE "catalog"."categories"."id" IN (NULL) OFFSET $1`, args `["0"]`.

**Tham số:**
- `id` được gửi nguyên chuỗi, Prisma không validate uuid (probe `id='abc'` vẫn phát SQL).
- `pg` gửi tham số không kèm kiểu [CODE]. Khi PREPARE đúng chuỗi SQL này mà không khai kiểu, PG suy ra kiểu `{uuid,integer,bigint}` cho descendants và `{uuid,bigint}` cho breadcrumb [PROBE, `pg_prepared_statements`].
- `OFFSET 0` không sinh node Limit trong plan [PROBE, EXPLAIN].

**Plan trên dev** [PROBE, `q1.sql`]:
```
Sort (Sort Key: depth; Sort Method: quicksort)
  -> Seq Scan on category_closures
       Filter: ((depth > 0) AND (ancestor_id = '…'::uuid))
```
Plan của breadcrumb có cùng dạng, với `Sort Key: depth DESC`.

**Ghép kết quả** [PROBE]:
- Thứ tự cuối cùng **là thứ tự của Q1**. Probe cho Q2 trả dòng theo thứ tự ngược, output vẫn theo Q1.
- Descendant không có trong Q2: output là `{"depth":1}` (spread `undefined`).
- Ancestor không có trong Q2: output là `null`. Ví dụ: `[null,{…}]`.
- Nhờ FK CASCADE, hai trường hợp này chỉ xảy ra khi có race: category bị xoá giữa Q1 và Q2, vì hai query không chạy chung transaction.

#### Thứ tự và tie trong cùng depth

- **Breadcrumb** tất định. Mỗi `(descendant_id, depth)` chỉ có một dòng [PROBE: `GROUP BY descendant_id, depth HAVING count(*)>1` ra 0].
- **Descendants** có tie trong cùng depth. Thứ tự tie do quicksort của PG quyết định, trên thứ tự vật lý của seq scan. Thứ tự này **không** phải thứ tự chèn, cũng không phải thứ tự ngược:
  - Ví dụ Điện tử: thứ tự ctid ở depth 1 là `716e(0,83), 7185(0,94), 7191(0,102)`.
  - Nest trả `Phụ kiện(7191), Laptop(7185), Điện thoại(716e)`.
  - Depth 2 ra `Xiaomi, Dell, MacBook, iPhone, Samsung`.
  - Kết quả: sort ổn định trong Go **không** tái tạo được thứ tự này (khẳng định KS-R13).
- Chạy cùng SQL đó trong psql, kể cả biến thể `$1::text::uuid`, `depth > 0` literal, không OFFSET và chỉ lấy 2 cột, đều ra **đúng thứ tự Nest** [PROBE `q1.sql`/`q2.sql`]. 5 lần GET liên tiếp ra 1 thứ tự duy nhất [PROBE].
- JOIN một query (Hash Join rồi Sort) cũng ra cùng thứ tự trên dev, ở cả 6 ancestor [PROBE `q3.sql`]. Tuy vậy, đầu vào của Sort khi đó là thứ tự probe của hash join, không phải thứ tự vật lý của closure, nên **không có bảo đảm** [CODE]. Không dùng JOIN.

### 3. Hợp đồng HTTP

**Envelope** `{"success":…,"data":…,"msg":…}`, `Content-Type: application/json; charset=utf-8`, ETag weak (ID-001).

**Node của breadcrumb** có 10 key, theo đúng thứ tự:
`id, name, slug, iconUrl|null, level, position, parentId|null, isActive, createdAt, updatedAt`

**Node của descendants** có đúng 10 key đó, rồi `depth` (int ≥1) ở **cuối**.

Thời gian in dạng `YYYY-MM-DDTHH:mm:ss.SSSZ`, ví dụ `"2026-06-08T15:43:43.510Z"` (giữ số 0 cuối). `id` trong data luôn là chữ thường chuẩn lấy từ DB, kể cả khi request dùng UUID viết hoa hoặc `{}` [PROBE].

| Hạng mục | breadcrumb | descendants |
|---|---|---|
| msg OK | `Lấy breadcrumb thành công` | `Lấy descendants thành công` |
| Thứ tự | root → leaf, chính node nằm cuối (`depth DESC`) | `depth ASC`; tie trong cùng depth theo quicksort của PG |
| id hợp lệ nhưng không có closure | **404** `{"success":false,"data":null,"msg":"Category không tồn tại"}` | **200** `{"success":true,"data":[],"msg":"Lấy descendants thành công"}` |
| Lá | mảng 3/2/1 phần tử theo độ sâu | 200 `[]` |

#### Bảng ca biên [PROBE, `bc.txt`/`ds.txt`/`probe2.py`]

Mọi 500 có body `{"success":false,"data":null,"msg":"Internal server error"}`.

| Ca (segment id) | breadcrumb | descendants | Ghi chú |
|---|---|---|---|
| leaf iPhone / mid / root | 200 (3 / 2 / 1 node) | 200 (`[]` / 3 / 8) | |
| uuid hợp lệ, không tồn tại; nil uuid | 404 `Category không tồn tại` | 200 `[]` | |
| UUID viết HOA (có / không tồn tại) | 200 / 404 | 200 | PG `uuid_in` không phân biệt hoa thường |
| `%7B…%7D` và `{…}` thô | 200 | 200 | PG nhận `{}` |
| 32 hex liền (thường, HOA); nhóm 4 `019e-a7e7-…` | 200 | 200 | |
| `%30` + phần còn lại của uuid (`0` bị encode) | 200 | 200 | Express decode param |
| `urn:uuid:…` | 500 | 500 | 22P02 |
| `%20`+uuid, uuid+`%20`, `+`uuid | 500 | 500 | PG từ chối khoảng trắng |
| `abc`, `.`, 300×`a`, uuid+`0`, `%C3%A1`, `%25`, `%2525`, `uuid;x=1` | 500 | 500 | error.log ghi `invalid input syntax for type uuid: "…"` |
| `%00` | 500 | 500 | |
| `tree` (`/categories/tree/breadcrumb`) | **500** | **500** | Nest coi `tree` là `:id`. error.log ghi `type uuid: \"tree\"` |
| `a%2Fb`, `019ea7e7%2F7176-…` | 500 | 500 | Một segment, param decode thành `a/b` (error.log ghi `"a/b"`) |
| `%zz`, `%E0%A4%A`, `50%` | 400 `Failed to decode param '%zz'` (chép nguyên chuỗi thô) | như breadcrumb | ID-002: proxy net/http trả 400 text/plain trước |
| `%FF`, `%C3%28`, `%ED%A0%80`, `%C0%AF` (escape hợp lệ, UTF-8 hỏng) | 400 `Failed to decode param '%FF'` (v.v.) | như breadcrumb | **Mới cho Go**: net/http cho qua |
| `/categories//breadcrumb` (segment rỗng) | **404** `Cannot GET /api/v1/categories//breadcrumb` | 404 `Cannot GET /api/v1/categories//descendants` | |
| dấu `/` cuối | 200 | 200 | |
| `//` cuối | 404 `Cannot GET …/breadcrumb//` | 404 | |
| `?x=1`, `#frag`, `Authorization: Bearer rac` | 200 | 200 | @Public bỏ qua token |
| HEAD (id hợp lệ / `abc`) | 200 / 500, thân rỗng | 200 / 500 | |
| `If-None-Match` = ETag vừa nhận | 304 thân rỗng | 304 | ID-001 / ID-007 |
| `/api/v1/CATEGORIES/…/BREADCRUMB` | 200 | 200 | ID-003 |
| `/api/v1//categories/…` | 404 `Cannot GET /api/v1//categories/…` | 404 | |

**Tác dụng phụ** [PROBE, Redis `--scan rate_limit:10.79.0.*`]:
- Ca 500 (`abc`, `tree`) và ca HEAD **có** ZADD vào `rate_limit:<ip>:<req.path thô>`.
- Ca 404 do không khớp route (`//breadcrumb`) và ca 400 do decode (`%FF`) **không** ZADD, vì Express xử lý chúng trước guard.

Nguồn chuỗi 400: `router@2.2.0/lib/layer.js:219-233` (`decodeURIComponent`, `URIError` → `Failed to decode param '<val>'`, status 400).

### 4. Dữ liệu dev [PROBE psql]

- **Category:** 18 dòng: 3 root, 8 ở level 1, 7 ở level 2.
  - 18/18 `is_active=true`, 18/18 `icon_url NULL`.
  - Hệ quả: dữ liệu dev không có ca `iconUrl` là chuỗi, `isActive:false`, hay độ sâu ≥ 3.
- **Closure:** 40 dòng: 18 self-row depth 0, cộng 22 dòng depth ≥ 1.
  - `max(depth) = 2`, cả bảng nằm trong 1 page.
  - Nhất quán: mọi category đều có self-row; depth 1 khớp `parent_id`; `level` = max depth.
- **Có tie trong cùng depth:**

  | Ancestor | depth 1 | depth 2 |
  |---|---|---|
  | Điện tử | 3 | 5 |
  | Thời trang | 3 | 2 |
  | Điện thoại | 3 | |
  | Laptop | 2 | |
  | Áo | 2 | |
  | Gia dụng | 2 | |

- UUID mẫu: iPhone `019ea7e7-7176-728b-b5a1-b1c3f825bf7a`, Điện thoại `019ea7e7-716e-72ed-80cd-9e3ab35a97c1`, Điện tử `019ea7e7-70d7-77b2-9815-aee09d13ccde`, Thời trang `019ea7e7-7195-75cc-9bc3-60c3c52da896`.
- FE chỉ gọi breadcrumb (`frontend/src/modules/category/services/category.service.ts:14`). Descendants không có caller FE.

### 5. Hành vi Go/chi đã đo [PROBE `chiprobe/`, chi v5.3.2, Go 1.25.0, dùng StripSlashes chép từ repo]

- **chi backtrack được** từ `tree` sang `{id}`: `/categories/tree/breadcrumb` → `{id}="tree"`, trong khi `/categories/tree` và `/categories/tree/` vẫn vào route TREE. Khớp Nest (500 qua 22P02).
- **`{id}` khớp segment RỖNG:** `/categories//breadcrumb` → handler chạy với `id=""`. Không xử lý thì Go ra 500 (`''::uuid`), trong khi Nest ra 404 `Cannot GET …`.
  - Thử `{id:.+}` / `{id:[^/]+}`: kết quả **không nhất quán**, tuỳ cấu trúc cây route. Có lần ra 404, có lần vẫn `id=""`. Đừng dựa vào regex của chi.
- **Giá trị `chi.URLParam` phụ thuộc `r.URL.RawPath`:**
  - Có `RawPath` (ví dụ `a%2Fb`, `%3019ea…`): param là chuỗi **THÔ**, chưa decode (`"a%2Fb"`, `"%3019ea"`).
  - Không có `RawPath` (ví dụ `%C3%A1`, `%7B…%7D`, `%2525`, `%FF`): param **đã decode** (`"á"`, `"{abc}"`, `"%25"`, `"\xff"`).
  - Hệ quả 1: không decode ở nhánh thô thì `%3019ea7e7-…` ra 500, trong khi Nest ra 200.
  - Hệ quả 2: decode lần nữa ở nhánh đã decode thì `%2525` thành `%` (sai).
- **`%FF`, `%C3%28`** đi tới handler dưới dạng chuỗi UTF-8 hỏng. Go ra 500 (PG 22021), trong khi Nest ra 400. `%zz` và `50%` bị net/http trả 400 `400 Bad Request` (ID-002).
- `/CATEGORIES/...` ra 404 (ID-003). `/api/v1//categories/...` ra 404, khớp Nest.
- **Proxy** (`internal/proxy/routes.go:165-194`): `strings.Trim` + split, placeholder `{id}` khớp cả segment rỗng. Vì vậy `/categories//breadcrumb` sẽ đi sang Go khi route ở mode shadow/go, và Go phải tự trả 404 cho đúng.

### 6. Đề xuất thiết kế Go

#### 6.1 Query: `db/query/catalog/category.sql` (module `catalog/category`, không đổi `ownership.yaml`)

Đã chạy `sqlc generate` v1.31.1 trên bản chép schema + override gốc [PROBE `sqlcprobe/`]:
```sql
-- name: ListBreadcrumbClosures :many
-- GET /categories/:id/breadcrumb — Q1 của category.service.ts:113-117, cùng dạng Prisma.
-- id là TEXT, PG uuid_in quyết định hợp lệ (spec §11): 22P02 → 500.
SELECT ancestor_id, descendant_id, depth
FROM catalog.category_closures
WHERE descendant_id = sqlc.arg(id)::text::uuid
ORDER BY depth DESC;

-- name: ListDescendantClosures :many
-- GET /categories/:id/descendants — Q1 của category.service.ts:94-98. KHÔNG thêm
-- tie-break, KHÔNG JOIN: thứ tự tie trong cùng depth = quicksort của PG trên seq scan.
SELECT ancestor_id, descendant_id, depth
FROM catalog.category_closures
WHERE ancestor_id = sqlc.arg(id)::text::uuid AND depth > 0
ORDER BY depth ASC;

-- name: ListCategoriesByIDs :many
-- Q2 chung. Prisma dùng IN ($1..$n); ANY cho cùng tập dòng, và thứ tự Q2 không ảnh hưởng output.
SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
WHERE id = ANY(sqlc.arg(ids)::uuid[]);
```

Chữ ký sinh ra:
- `ListBreadcrumbClosures(ctx, id string) ([]CatalogCategoryClosure, error)`
- `ListDescendantClosures(ctx, id string) (...)`
- `ListCategoriesByIDs(ctx, ids []uuid.UUID) ([]CatalogCategory, error)`
- `CatalogCategoryClosure{AncestorID, DescendantID uuid.UUID; Depth int32}`

Lý do các lựa chọn:
- Giữ 3 cột trong SELECT như Prisma, cho an toàn.
- `depth > 0` viết literal và bỏ `OFFSET 0`: với custom plan, cả hai không đổi plan [PROBE: psql ra cùng plan, cùng thứ tự].
- pgx `QueryExecModeCacheDescribe` dùng unnamed statement, tức custom plan giống `pg` [CODE].

#### 6.2 Service: `internal/catalog/category/service.go`

- Mở rộng interface `store` thêm 3 method.
- `Breadcrumb(ctx, id string) ([]*Category, error)`:
  1. Chạy Q1; lỗi thì wrap lên (500).
  2. `len==0` thì trả lỗi 404: wrap `httpx.ErrNotFound`, kèm `UserMessage()` = `"Category không tồn tại"` (theo mẫu `validationErr` ở `httpx/decode.go:52`).
  3. Chạy Q2 với các `AncestorID` theo thứ tự Q1.
  4. Dựng `map[uuid.UUID]*Category`, rồi `out[i] = m[c.AncestorID]`. Thiếu thì là `nil`, và JSON ra `null`, khớp Nest.
- `Descendants(ctx, id string) ([]Descendant, error)`:
  1. Q1 rỗng thì trả `[]Descendant{}`. Có thể bỏ Q2 vì không quan sát được.
  2. Ngược lại chạy Q2, rồi `Descendant{Category: m[c.DescendantID], Depth: c.Depth}`.
- Thứ tự luôn lặp theo Q1. **Không sort trong Go.**

#### 6.3 DTO: `dto.go`

- `Category`: 10 field, thứ tự và tag như `Node` nhưng không có `Children`.
- `type Descendant struct { *Category; Depth int32 \`json:"depth"\` }`.
  - Đã đo [PROBE `jsonprobe/`]: embed con trỏ nil cho ra `{"depth":2}`, khớp output Prisma khi thiếu dòng.
  - `depth` luôn đứng cuối.
- `[]*Category` chứa `nil` cho ra `null`.
- Có thể refactor `Node` thành `Category` + `Children` về sau. Không bắt buộc.

#### 6.4 Param đường dẫn, và thứ tự so với guard

Đặt helper mới ở `internal/platform/httpx` (hoặc `platform/middleware`), dạng middleware theo tên param. Middleware này đứng **trước** guard, để 404/400 không ZADD, giống Nest:
```go
r.With(httpx.PathParam("id"), m.guards.Public()).Get("/categories/{id}/breadcrumb", m.h.breadcrumb)
r.With(httpx.PathParam("id"), m.guards.Public()).Get("/categories/{id}/descendants", m.h.descendants)
```

Logic, mô phỏng `router/lib/layer.js:219-233` cộng path-to-regexp `[^/]+`:
```go
raw := chi.URLParam(r, name)
if raw == "" { WriteErr(w, 404, "Cannot "+r.Method+" "+r.URL.RequestURI()); return } // như notFoundEnvelope của wire.go
var val string
if r.URL.RawPath != "" { val, _ = url.PathUnescape(raw) } // chi route trên RawPath → param thô
else { val = raw; raw = (&url.URL{Path: val}).EscapedPath() } // RawPath=="" ⇔ escape(Path)==chuỗi gốc
if !utf8.ValidString(val) { WriteErr(w, 400, "Failed to decode param '"+raw+"'"); return }
// đặt val vào context cho handler
```

- `utf8.ValidString` từ chối overlong, surrogate và > U+10FFFF, đúng các ca `decodeURIComponent` ném `URIError` (đã probe phía Nest: `%FF`, `%C3%28`, `%ED%A0%80`, `%C0%AF`).
- Nên tách `notFoundEnvelope` của `cmd/api/wire.go:135-138` sang `httpx` để dùng chung.
- Handler chỉ làm việc HTTP:
  - `httpx.WriteOK(w, data, "Lấy breadcrumb thành công")`
  - `httpx.WriteOK(w, data, "Lấy descendants thành công")`
  - Lỗi thì `httpx.WriteError`.
- **Không** dùng `uuid.Parse` (spec §11).

#### 6.5 `routes.yaml`, golden, trafficgen

- **Rule:**
  - `GET /api/v1/categories/{id}/breadcrumb`: shadow.
  - `GET /api/v1/categories/{id}/descendants`: shadow, `unordered: [data]` (S6) làm lưới an toàn khi closure bị ghi giữa lượt đọc của Nest và của Go.
  - Hai rule này không đụng rule `tree`, vì khác số segment.
- **Fixture golden:** `[catalog.categories, catalog.category_closures]`. `pg_dump --column-inserts` đọc theo thứ tự seq scan, nên nạp vào DB trắng vẫn giữ thứ tự vật lý tương đối. Nhờ vậy golden của descendants tái tạo **đúng byte**, kể cả tie [CODE; cần chạy golden-fixture để xác nhận].
- **Golden nên chụp:**
  - leaf, mid, root (descendants root 8 phần tử có tie)
  - uuid không tồn tại (404 và `[]`), HOA, `{}`, hex32, `%30…` (bắt lỗi thiếu unescape)
  - `urn:`, `abc`, `tree/breadcrumb` và `tree/descendants` (spec §14), `a%2Fb`, `%C3%A1` (500)
  - `%FF` (400, bắt lỗi thiếu kiểm UTF-8), `//breadcrumb` (404), `/` cuối, `//` cuối
  - `?x=1`, Bearer rác, HEAD, `If-None-Match` (304 theo ID-001)
  - `%zz` và `50%` không replay được qua net/http: ghi là ID-002.
- **Trafficgen:** thêm kịch bản `categories-breadcrumb` và `categories-descendants` với các biến thể trên, gồm UUID HOA, id rác và `tree`.

#### 6.6 Test

- **Unit, service:** Q2 trả ngược thì output vẫn theo Q1; thiếu dòng cho ra `null` / `{"depth":n}`; Q1 rỗng cho ra 404 / `[]`.
- **Unit, helper param:** rỗng, `a%2Fb`, `%3019…`, `%2525`, `%FF`, `{}` thô.
- **`store_integration_test.go`:**
  - So thứ tự descendants với chính PG, không ghim cứng.
  - `[]uuid.UUID` được mã hoá cho `uuid[]` qua pgxuuid.
  - `abc` cho ra 22P02.
- **Router test:** `/categories/tree/breadcrumb` vào handler breadcrumb với `id="tree"`.


## Kết quả phản biện (Category: breadcrumb và descendants)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | getBreadcrumb/getDescendants luôn phát đúng 2 query (Q1 closure rồi Q2 categories), kể cả khi Q1 rỗng (Q2 lúc đó là `IN (NULL)`). Q2 dùng `IN ($1,…,$n)` chứ không dùng ANY, và không có ORDER BY. | có | **BÁC** — xem bản sửa |
| C2 | Thứ tự output bằng thứ tự dòng Q1; thứ tự của Q2 không ảnh hưởng. Descendant thiếu trong Q2 ra `{"depth":n}`; ancestor thiếu ra `null`. | có | đứng vững |
| C3 | Tie trong cùng depth của descendants là kết quả quicksort của PG trên thứ tự seq scan, không phải thứ tự chèn. Chạy cùng SQL (kể cả `$1::text::uuid`, `depth > 0` literal, không OFFSET) trên cùng DB ra đúng thứ tự Nest, và ổn định qua 5 lần gọi. | có | đứng vững |
| C4 | breadcrumb trả 404 `{"success":false,"data":null,"msg":"Category không tồn tại"}` khi và chỉ khi Q1 rỗng (uuid hợp lệ nhưng không có closure, kể cả nil uuid và UUID HOA không tồn tại). descendants với id như vậy trả 200 `{"success":true,"data":[],"msg":"Lấy descendants thành công"}`. | có | đứng vững |
| C5 | Id không hợp lệ theo PG uuid_in (urn:uuid:, khoảng trắng đầu hoặc cuối, +, abc, tree, a/b, á, %, NUL, chuỗi dài) cho ra 500 `Internal server error`. PG nhận UUID HOA, {…}, 32 hex liền và nhóm 4 hex, nên các dạng này ra 200. | có | đứng vững |
| C6 | Nest coi `tree` là :id: `/categories/tree/breadcrumb` và `/tree/descendants` ra 500 (không phải 404). chi v5.3.2 cũng backtrack từ static `tree` sang `{id}`. | có | đứng vững |
| C7 | `/categories//breadcrumb` ở Nest ra 404 `Cannot GET /api/v1/categories//breadcrumb` và không ZADD; chi lại khớp `{id}` với id="". Go phải tự trả 404 cho id rỗng; regex `{id:.+}` của chi không đáng tin, vì kết quả thay đổi theo cấu trúc cây route. | có | đứng vững |
| C8 | Escape hợp lệ nhưng UTF-8 hỏng (%FF, %C3%28, %ED%A0%80, %C0%AF) cho ra 400 `Failed to decode param '<raw>'` trước guard, không ZADD. Go net/http cho các ca này qua (chi param `"\xff"`), nên Go phải kiểm utf8.ValidString, nếu không sẽ ra 500. | có | **BÁC** — xem bản sửa |

**Bản sửa C1:** C1 is right about the SQL shape but wrong on "luôn đúng 2 query". The correct statement: when Q1 SUCCEEDS, getBreadcrumb/getDescendants always issue exactly 2 queries, Q1 on category_closures then Q2 on categories. That still holds when Q1 returns 0 rows: Q2 is then `... WHERE "catalog"."categories"."id" IN (NULL) OFFSET $1` with args ["0"]. After that, breadcrumb throws 404 "Category không tồn tại" and descendants returns 200 with data []. Q2 uses `IN ($1,…,$n)` (not ANY) and has no ORDER BY. EXCEPTION: when :id is not a valid uuid (for example "abc"), Postgres rejects Q1 with a uuid cast error, so only 1 query runs, no Q2, and Nest returns HTTP 500 {"success":false,"data":null,"msg":"Internal server error"} (probed on breadcrumb). Details the claim leaves out: (a) both queries end with `OFFSET $k` bound to the string "0". Q1 for descendants is `WHERE (ancestor_id = $1 AND depth > $2) ORDER BY depth ASC OFFSET $3` with args [id, 0, "0"]. Q1 for breadcrumb is `WHERE descendant_id = $1 ORDER BY depth DESC OFFSET $2`. (b) Q2 does not deduplicate ids: its parameters follow Q1's descendant/ancestor ids in Q1 order, and the final order of the result comes from Q1 (mapped in JS), not from Q2. (c) Neither controller route has a ParseUUIDPipe (category.controller.ts:31, :40), so non-uuid ids reach the DB.


**Bản sửa C8:** Phần Nest trong C8 đúng, và rộng hơn khẳng định gốc. Phần Go sai một nửa, nên cách sửa "kiểm utf8.ValidString" là chưa đủ.

(A) Nest (ĐÃ PROBE THẬT). Mọi param route có escape mà decodeURIComponent ném lỗi đều cho 400, Content-Type application/json; charset=utf-8, body đúng từng byte:
{"success":false,"data":null,"msg":"Failed to decode param '<raw>'"}
Thứ tự key là success, data, msg. <raw> là đoạn param THÔ lấy từ URL, giữ nguyên hoa/thường và các escape khác. Ví dụ: '%ff', '%c3%28', '%FF%41', 'a%FFb'.
- Các ca gây 400: UTF-8 hỏng (%FF, %C3%28, %ED%A0%80, %C0%AF) và cả escape không hợp lệ (%ZZ).
- Có ở cả 5 route của lát 1b: breadcrumb, descendants, shops/:id, products/:id/images, products/:idOrSlug.
- Lỗi xảy ra trước guard: /products/%FF không kèm token vẫn ra 400, không ra 401. Không có ZADD, tức là không có key rate_limit nào.
- Có "/" cuối cũng vậy: /categories/%FF/breadcrumb/ vẫn ra 400 '%FF'.

(B) Go net/http + chi v5.3.2 (ĐÃ PROBE THẬT trên server TCP thật):
- Escape viết HOA, chuẩn (%FF, %C3%28, %ED%A0%80, %C0%AF, a%FFb): RawPath rỗng, chi.URLParam trả chuỗi ĐÃ decode ("\xff", "\xc3(", ...). Với nhóm này utf8.ValidString bắt được.
- Escape viết THƯỜNG hoặc không chuẩn (%ff, %c3%28, %FF%41, và cả %c3%a9 hợp lệ): r.URL.RawPath khác rỗng, chi route trên RawPath, nên URLParam trả chuỗi CHƯA decode ("%ff", "%FF%41", "%c3%a9"). Chuỗi này là UTF-8 hợp lệ, utf8.ValidString không bắt được. Nest thì trả 400 cho %ff/%FF%41, còn %c3%a9 được decode thành "é".
- %ZZ: net/http tự trả "400 Bad Request" dạng text/plain trước khi tới chi hay handler. Khác Nest (JSON envelope). Handler không sửa được chỗ này.

Kết luận cho Go: mỗi handler hoặc middleware có param phải làm lại đúng decodeURIComponent trên đoạn THÔ:
1. Lấy raw = chi.URLParam khi r.URL.RawPath != "". Nếu RawPath rỗng thì lấy đoạn tương ứng trong r.URL.EscapedPath().
2. Gọi v, err := url.PathUnescape(raw). Nếu err != nil hoặc !utf8.ValidString(v) thì trả 400 "Failed to decode param '"+raw+"'", đặt TRƯỚC guard hoặc rate limit.
3. Dùng v, đã decode, làm id.

Riêng câu "nếu không sẽ ra 500" là SUY TỪ CODE, chưa probe được vì handler Go của lát 1b chưa có. Nó hợp lý vì Nest trả 500 "Internal server error" cho id không phải UUID như abc và %C3%A9.


## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Breadcrumb: khảo sát cũ (§1 dòng 2) ghi "sqlc JOIN phẳng". Đề xuất đổi sang 2 query như Prisma (Q1 closure theo depth DESC, rồi Q2 `ANY`, ghép theo Q1), giống descendants. Hai phương án: (a) 2 query: khớp Nest cả khi closure hỏng hoặc bị race (ra null); (b) JOIN: nhanh hơn một round-trip, khác Nest ở đúng các ca đó. Khuyến nghị (a).
- Validate param (id rỗng ra 404 `Cannot GET …`, UTF-8 hỏng ra 400 `Failed to decode param '…'`) nên chạy TRƯỚC guard: `r.With(httpx.PathParam("id"), guards.Public())`. Như vậy các ca này không ZADD rate limit và không bị 429 che, giống Nest. Phương án khác: kiểm trong handler (sau guard) và đăng ký một mục intentional-diff mới. Khuyến nghị kiểm trước guard. Cần biết router_test hoặc test/arch có đang ép 'mỗi route chỉ đúng một middleware With' hay không.
- Dữ liệu dev không có iconUrl là chuỗi, isActive=false, hay độ sâu ≥3. Hai phương án: (a) giữ nguyên dev, phủ các ca này bằng fixture SQL viết tay trong store_integration_test và unit test; (b) chủ dự án thêm category qua Nest admin (việc ghi dev nằm ngoài quyền agent). Khuyến nghị (a).
- Descendants: thứ tự thực ra tái tạo được byte-exact nếu Q1 giữ nguyên dạng. Đề xuất vẫn giữ `unordered: [data]` (S6) làm lưới an toàn cho shadow, và golden-fixture so ĐÚNG thứ tự để bắt lỗi thứ tự giữa các depth, vì multiset toàn mảng không bắt được lỗi này. Chủ dự án có đồng ý không?

## Rủi ro

- Thứ tự tie của descendants phụ thuộc thứ tự vật lý của closure và thuật toán quicksort của PG. Nếu có move/create category giữa lượt đọc của Nest và bản mirror, thứ tự sẽ lệch; multiset S6 che được ca này. Viết lại Q1 dạng JOIN, thêm tie-break, hay sort trong Go đều cho ra diff.
- chi `{id}` khớp segment rỗng (đã probe). Nếu thiếu kiểm id rỗng, `/categories//breadcrumb` ra 500 thay vì 404. Proxy Table cũng cho placeholder khớp segment rỗng, nên request này sẽ tới Go khi route ở mode shadow hoặc go.
- Decode param sai cách (decode hai lần, hoặc không decode khi có RawPath) gây diff ở `%3019…` (Nest 200) và `%2525`. Thiếu kiểm UTF-8 thì `%FF` ra 500 thay vì 400.
- Encode `[]uuid.UUID` sang `uuid[]` qua pgxuuid (pool.go:60-62) chưa được chạy thật. Cần store_integration_test để xác nhận.
- Q1 và Q2 không chạy chung transaction (giống Nest). Nếu category bị xoá giữa hai query, output chứa null (breadcrumb) hoặc {depth} (descendants). Go chỉ khớp được nếu dùng DTO nhúng con trỏ như đề xuất.
- Key rate limit: nếu client gửi `{` thô, proxy chuyển thành `%7B` (EscapedPath). Nest và Go phía sau proxy đều thấy `%7B` nên key khớp nhau, nhưng khác với khi gọi Nest trực tiếp. Chưa probe ca byte không phải ASCII gửi thô trong request line.
- `%zz`, `%E0%A4%A` và `50%` không replay được qua net/http (ID-002). Golden cho các ca này phải ghi là lệch có chủ đích, không bỏ qua.
- Plan có thể đổi khi bảng lớn lên (index PK `(ancestor_id, descendant_id)` làm đổi thứ tự đầu vào của Sort). Nest và Go vẫn khớp nhau nếu SQL cùng dạng, nhưng thứ tự trong golden chụp ở dev có thể không đại diện cho prod.

---

# Mảng GET /shops/:id

## Khảo sát lát 1b: `GET /api/v1/shops/:id`

Ký hiệu: **[PROBE]** là đã chạy thật trên Nest `:8100`, DB dev hoặc Redis dev. **[CODE]** là suy ra từ đọc code. `BE` = `/home/ddevtk/code/flash-sale/backend/src`, `GO` = `/home/ddevtk/code/flash-sale-golang`.

### 0. Tóm tắt

- **Query** là Prisma `findFirst({ where: { id, status: 1 } })` (`BE/modules/shop/shop.repository.ts:30-34`). Prisma phát đúng một SELECT 9 cột, `WHERE id = $1 AND status = $2 LIMIT $3 OFFSET $4` [PROBE: chụp SQL bằng pool pg giả]. Tham số id là chuỗi không định kiểu, nên PG tự chạy `uuid_in`. Câu query **không lọc `deleted`**.
- **Điều kiện 404**: không có hàng nào có `id` đó **và** `status = 1`. Tức là shop không tồn tại, hoặc `status` là 0, -1 hay bất kỳ giá trị nào khác 1. Shop có `deleted = 1` mà `status = 1` vẫn trả **200**.
- **500** khi id không hợp lệ với PG `uuid_in` (22P02). Ví dụ: `abc`, `admin`, `urn:uuid:…`, khoảng trắng đầu hoặc cuối, `%00`, `a%2Fb`.
- **400** `Failed to decode param '<raw>'` khi percent-escape **đúng cú pháp** nhưng giải ra không phải UTF-8 hợp lệ (`%FF`, `%ff`, `%E0%A4`). net/http **không** chặn ca này, nên Go phải tự làm (xem §6.3).
- **Phát hiện chính cho proxy**: Express so route **không phân biệt hoa thường**. `/shops/ME` và `/shops/Me` rơi vào route `me` (401), không phải `:id`. Nếu rule `GET /api/v1/shops/me → nest` so khớp phân biệt hoa thường như `Table` hiện nay, thì `/shops/ME` lọt xuống `{id}` và sang Go. Go trả 500 trong khi Nest trả 401.
- **Dữ liệu dev** [PROBE]: 2500 shop, **tất cả** `status = 1`, `deleted = 0`, `logo_url` NULL, `description` khác NULL. Tất cả có cùng một `created_at`/`updated_at`. Vì vậy **không có** hàng nào để chụp golden cho các ca status≠1, deleted=1, description null hay logoUrl có giá trị.

### 1. Code Nest liên quan

| Mặt | Bằng chứng |
|---|---|
| Route | `BE/modules/shop/shop.controller.ts:107-113`: `@Get(':id') @Public() @ResponseMessage('Lấy thông tin shop thành công')`. Không có pipe, không có DTO query |
| Service | `BE/modules/shop/shop.service.ts:125-129`: `findPublicById(id)`; kết quả null thì `NotFoundException('Shop không tồn tại hoặc đã ngừng hoạt động')` |
| Repository | `BE/modules/shop/shop.repository.ts:29-34`: `prisma.shop.findFirst({ where: { id, status: 1 } })` |
| Model | `backend/prisma/models/catalog/shop.prisma:1-19`: `id uuid, ownerId uuid, name String, description String?, logoUrl String?, status Int @default(1), deleted Int @default(0), createdAt, updatedAt` |
| Guard toàn cục | `BE/app.module.ts:133-134`: `APP_GUARD JwtAuthGuard` rồi `APP_GUARD RateLimitGuard`. `@Public()` làm JwtAuth bỏ qua (`BE/common/guards/jwt-auth.guard.ts:30-35`), nên Authorization rác bị bỏ qua |
| Filter lỗi | `BE/common/filters/http-exception.filter.ts:21-44`: lỗi không phải HttpException thì 500 `Internal server error` |
| Decode param | `router@2.2.0/lib/layer.js:219-228`: `decodeURIComponent`; lỗi thì 400 `Failed to decode param '<val>'` |
| Ai ghi `deleted` | Không ai. Chỉ `shop.repository.ts:37,44` (update name/description/logoUrl/status) và `seller-application.service.ts:72` (create, không set deleted) ghi bảng này. `deleted = 1` chỉ có được bằng SQL tay [CODE] |
| Giá trị `status` | Seller chỉ chuyển được 0↔1 (`dto/update-shop-status.dto.ts:8`). Admin ban thì -1, unban thì 1 (`shop.service.ts:149,168`) |

### 2. SQL Prisma phát ra [PROBE]

Cách chụp: script `scratchpad/shops-ks/../prisma-sql.cjs` nạp `dist/generated/prisma/client.js` với `PrismaPg` bọc một `pg.Pool` giả. Pool giả ghi lại SQL và trả rỗng, không chạm DB.

```sql
SELECT "catalog"."shops"."id", "catalog"."shops"."owner_id", "catalog"."shops"."name",
       "catalog"."shops"."description", "catalog"."shops"."logo_url", "catalog"."shops"."status",
       "catalog"."shops"."deleted", "catalog"."shops"."created_at", "catalog"."shops"."updated_at"
FROM "catalog"."shops"
WHERE ("catalog"."shops"."id" = $1 AND "catalog"."shops"."status" = $2) LIMIT $3 OFFSET $4
-- ARGS: ["019ea7e7-6e96-719b-8d0f-c4849ec277db", 1, "1", "0"]
```

- Không có `ORDER BY` và không lọc `deleted`. `id` là PK nên có tối đa một hàng, và `LIMIT 1 OFFSET 0` tương đương `LIMIT 1`.
- `$1` gửi dạng text không định kiểu, PG suy ra kiểu uuid và gọi `uuid_in`. Lỗi 22P02 đi qua adapter-pg (`@prisma/adapter-pg/dist/index.js:467-471`, `InvalidInputValue`), thành `PrismaClientKnownRequestError` rồi thành 500. Log Nest xác nhận `Invalid input value: invalid input syntax for type uuid: "a/b"` (`backend/logs/error.log`, url `/api/v1/shops/a%2Fb`).
- `$1::text::uuid` chạy trên psql cho kết quả **giống hệt** Nest ở mọi biến thể đã thử [PROBE]:
  - chấp nhận: chữ HOA, `{…}`, 32 hex liền, nhóm 4 (`019e-a7e7-…`);
  - từ chối với 22P02: khoảng trắng đầu hoặc cuối, `urn:uuid:`, `abc`.

### 3. Hợp đồng HTTP

#### 3.1 Thành công 200 [PROBE]

```
GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db
200  Content-Type: application/json; charset=utf-8  Content-Length: 364  ETag: W/"16c-qbzFM7l2RH8qCQia7eTANHke/Rs"
{"success":true,"data":{"id":"019ea7e7-6e96-719b-8d0f-c4849ec277db","ownerId":"019ea7e7-59e9-75c4-bf78-42b546c055f6","name":"Trung tâm Đỗ Store","description":"Diverse user-facing local area network","logoUrl":null,"status":1,"deleted":0,"createdAt":"2026-06-08T15:43:42.957Z","updatedAt":"2026-06-08T15:43:42.957Z"},"msg":"Lấy thông tin shop thành công"}
```

`data` có **9 key, đúng thứ tự này** (theo model Prisma):

| # | key | kiểu JSON | ghi chú |
|---|---|---|---|
| 1 | `id` | string uuid chữ thường có gạch | lấy từ DB. Gửi UUID HOA hay `{…}` thì vẫn ra dạng chuẩn thường [PROBE] |
| 2 | `ownerId` | string uuid | lộ owner, là hợp đồng đóng băng (spec §11) |
| 3 | `name` | string | 2434/2500 tên có ký tự ngoài ASCII |
| 4 | `description` | string \| **null** (key luôn có) | dev: không có null. Mô tả đi qua `@SanitizeRich` nên có thể chứa `<>&` (ID-009) [CODE] |
| 5 | `logoUrl` | string \| **null** (key luôn có) | dev: 100% null |
| 6 | `status` | number nguyên | chỉ có thể là 1 (vì câu query lọc `status = 1`) |
| 7 | `deleted` | number nguyên (0 hoặc 1, không phải boolean) | dev: 100% là 0 |
| 8 | `createdAt` | `YYYY-MM-DDTHH:mm:ss.SSSZ` | `timestamp(3) without time zone`, hiểu là UTC |
| 9 | `updatedAt` | như trên | |

Envelope: `{success, data, msg}` theo đúng thứ tự đó.

#### 3.2 Bảng ca biên (mọi dòng đều [PROBE], trừ khi ghi khác)

| Request | Status | msg / ghi chú | ZADD `rate_limit:*`? |
|---|---|---|---|
| `/shops/<uuid thường>` | 200 | như §3.1 | có |
| `/shops/<UUID HOA>` | 200 | `id` trả về chữ thường | có |
| `/shops/%7B<uuid>%7D` (`{…}`) | 200 | | có |
| `/shops/<32 hex liền>` | 200 | | có |
| `/shops/019e-a7e7-…` (nhóm 4) | 200 | | có |
| `/shops/<uuid>/` (một `/` cuối) | 200 | key RL **riêng** `…/<uuid>/` | có (key riêng) |
| `HEAD /shops/<uuid>` | 200 | thân rỗng, `Content-Length: 364`, cùng ETag | có |
| `?x=1`, `Authorization: Bearer rac` | 200 | query lạ và token rác bị bỏ qua | có |
| `If-None-Match: <ETag>` | 304 | thân 0 byte (ID-001/ID-007) | có |
| `/shops/00000000-0000-0000-0000-000000000000` | 404 | `Shop không tồn tại hoặc đã ngừng hoạt động` | có |
| status 0 / -1 / khác 1 | 404 | cùng msg [CODE + SQL đã chụp] | có |
| status 1, `deleted = 1` | **200**, `"deleted":1` | [CODE + SQL đã chụp]; dev không có hàng nào để probe | có |
| `/shops/abc`, `/shops/admin` | 500 | `Internal server error` | có |
| `urn:uuid:…`, `%20<uuid>`, `<uuid>%20`, `%00`, `%C3%A9`, `a%2Fb`, `m%65`, `%4De` | 500 | `Internal server error`. `m%65` **không** khớp route `me` vì Express so trên path thô | có |
| `/shops/%FF`, `/shops/%ff`, `/shops/%E0%A4` | 400 | `Failed to decode param '%FF'` / `'%ff'` / `'%E0%A4'`: giữ **nguyên văn chuỗi thô**, kể cả hoa thường của hex | **không** (lỗi ở router, trước guard) |
| `/shops/<uuid>//` | 404 | `Cannot GET /api/v1/shops/<uuid>//` | không |
| `/shops//<uuid>` | 404 | `Cannot GET /api/v1/shops//<uuid>` | không |
| `/shops`, `/shops/` | 404 | `Cannot GET /api/v1/shops` / `Cannot GET /api/v1/shops/` | không |
| `/api/v1/SHOPS/<uuid>`, `/API/V1/shops/<uuid>` | 200 | Express không phân biệt hoa thường (ID-003) | có |

Bằng chứng ZADD: sau các lượt probe với XFF `10.99.2.3`, `redis-cli --scan --pattern '*10.99.2.3*'` chỉ ra đúng 5 key: `/shops/0000…`, `/shops/<uuid>/`, `/shops/admin`, `/shops/abc`, `/shops/<uuid>`. Các request trả 401 (`me`, `admin/list`, `abc/vouchers`) và 400 (`%FF`) **không** tạo key. TTL là 2 giây sau khoảng 60 giây. Member có dạng `1789811889184-xi7uv6`.

### 4. Mọi route GET dưới `/api/v1/shops/*` trong Nest

Chỉ có 2 controller khai `@Controller('shops')`: `BE/modules/shop/shop.controller.ts:18` và `BE/modules/voucher/shop-voucher.controller.ts:19` (grep `@Controller(`). Thứ tự module: `ShopModule` (`app.module.ts:96`) nạp trước `VoucherModule` (`:108`).

| Route | Số segment sau `/shops` | Guard | Không token [PROBE] | SP |
|---|---|---|---|---|
| `GET /shops/me` (`shop.controller.ts:24-32`) | 1 | APP JwtAuth, rồi method `JwtAuthGuard` + `PoliciesGuard`, `shop:read` | 401 `Token không tồn tại`. `/shops/ME`, `/shops/Me`, `/shops/me/` cũng 401. `Bearer rac` thì 401 `Token không hợp lệ` | SP3 |
| `GET /shops/admin/list` (`:76-83`) | 2 | JwtAuth + Policies, `shop:delete` | 401 `Token không tồn tại`. `/shops/ADMIN/list` cũng 401 | SP3 |
| `GET /shops/:id` (`:107-113`) | 1 | `@Public()` + RateLimit | xem §3 | **1b** |
| `GET /shops/:shopId/vouchers` (`shop-voucher.controller.ts:23-26`) | 2 | **không** `@Public()`, nên phải có JWT (APP_GUARD). `ParseUUIDPipe` chạy sau guard | 401 `Token không tồn tại`, **kể cả** `/shops/abc/vouchers`. Khảo sát cũ gọi route này là "public"; thực tế cần JWT | cụm voucher |

- **Không phải GET** (không khớp rule GET, đi `*`→nest): `PATCH me`, `PATCH me/status`, `POST me/logo/upload-url`, `PATCH me/logo/confirm`, `PATCH admin/:id/ban`, `PATCH admin/:id/unban`.
- `GET /shops/me/status` và `GET /shops/admin/x/ban` trả 404 `Cannot GET …` [PROBE].
- `GET /shops/admin` (1 segment) **không** phải route admin. Nó khớp `:id` và trả 500 [PROBE]. Go trả 500 giống vậy nếu nhận request này.
- Nest thắng `me` so với `:id` chỉ nhờ **thứ tự khai báo** (`shop.controller.ts:24` trước `:107`, và comment ở `:74`). Không có cơ chế ưu tiên route tĩnh.

#### 4.1 Hệ quả cho `routes.yaml` / `Table`

Trong 1 segment, placeholder `{id}` chỉ đụng với **một** route tĩnh GET là `me`. `admin` không phải route GET 1 segment. Route 2 segment không trùng hình với `{id}`.

1. `Table.Match` hiện so literal **phân biệt hoa thường** (`GO/internal/proxy/routes.go:184`), còn Express thì không. Nếu chỉ thêm rule `GET /api/v1/shops/me → nest` trước `{id}`, `/shops/ME` vẫn lọt xuống `{id}` và sang Go:
   - Go trả 500 (22P02), Nest trả 401;
   - lúc shadow, cặp này ra `diff`;
   - lúc mode go, client nhận sai hợp đồng.
2. **Đề xuất (khuyến nghị):** rule có `mode: nest` so literal theo **ASCII case-fold**. So trên `EscapedPath` theo spec §11, nên `m%65` vẫn không khớp `me`, đúng như Express.
   - Hướng sai của thay đổi này an toàn: request đi về Nest, tức là hành vi gốc.
   - Rule shadow/go giữ so đúng hoa thường, để `/API/…/tree` vẫn về Nest (ID-003 không đổi).
   - Chỉ fold ASCII: chế độ `i` không có `u` của JS không fold ký tự ngoài ASCII về ASCII, còn `strings.EqualFold` thì có, ví dụ `K` (Kelvin) thành `k`.
   - Phương án thay thế: thêm trường tường minh `caseInsensitive: true` cho rule. Cách này dễ review hơn nhưng dễ quên.
3. `Trim` đã làm `/shops/me/` và `/shops/ME/` khớp rule `me` (nếu có fold).
   - HEAD đi theo rule GET (P5).
   - `/shops/<uuid>//` khớp `{id}` và sang Go. Go phải trả 404 `Cannot GET /api/v1/shops/<uuid>//`; đã có `TestRouter_HaiGachCheo_404`.
4. Test Table cần có: `me`, `ME`, `Me`, `me/`, `HEAD ME` đều ra nest; `m%65`, `abc`, `admin`, `<uuid>`, `<uuid>/` đều ra shadow.

`routes.yaml` đề xuất:

```yaml
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "GET /api/v1/shops/me"      # PHẢI đứng trước {id}; so literal ASCII không phân biệt hoa thường (Express)
  mode: nest
- match: "GET /api/v1/shops/{id}"
  mode: shadow
- match: "*"
  mode: nest
```

### 5. Dữ liệu dev [PROBE]

Lệnh: `SELECT count(*), … FROM catalog.shops` và các biến thể.

| Chỉ số | Giá trị |
|---|---|
| Tổng shop | 2500 |
| status=1 / 0 / -1 / khác | 2500 / 0 / 0 / 0 |
| deleted≠0 | 0 |
| logo_url NULL | 2500 (100%) |
| description NULL / rỗng | 0 / 0 (độ dài 16–57) |
| name/description chứa `<>&` hoặc `"\` | 0 |
| created_at khác nhau | 1 (`2026-06-08 15:43:42.957`), updated_at cũng vậy |
| created_at có ms = .000 | 0 |
| owner tồn tại trong iam.users | 2500/2500 |
| Kích thước `pg_dump --column-inserts -t catalog.shops` | 817.505 byte **cho mỗi fixture** |

Bảng: `id uuid PK default uuid_generate_v7()`, `owner_id uuid UNIQUE FK iam.users`, `status integer not null default 1`, `deleted integer not null default 0`, `created_at`/`updated_at timestamp(3)`.

### 6. Thiết kế Go (theo ADR-004)

#### 6.1 Vị trí và sở hữu

- Module `internal/catalog/shop/`, package `shop`.
- `db/ownership.yaml:145-146`: `catalog.shops` có `owner: catalog/shop`, nên **không cần sửa ownership**.
- `catalog/shop` đã có trong `moduleADR004` (`GO/test/arch/policy_test.go:82`).
- DAG có `iam/sellerapp → catalog/shop` (`:46`), không liên quan tới lát này.
- File query **phải** là `db/query/catalog/shop.sql` hoặc `shop_<chủ đề>.sql`, vì luật (c) theo method sinh (ADR-004 §8.2).

#### 6.2 SQL, đã chạy thử `sqlc generate` v1.31.1 trong thư mục tạm

```sql
-- db/query/catalog/shop.sql
-- Module catalog/shop (chủ bảng catalog.shops, db/ownership.yaml).

-- name: GetPublicShop :one
-- GET /api/v1/shops/:id. Khớp findFirst của shop.repository.ts:30-34: id + status = 1,
-- KHÔNG lọc deleted (hợp đồng đóng băng). id nhận TEXT, ép ::uuid phía server để
-- PG uuid_in quyết định hợp lệ như Prisma (22P02 → 500).
SELECT id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at
FROM catalog.shops
WHERE id = sqlc.arg(id)::text::uuid AND status = 1
LIMIT 1;
```

Kết quả sinh: `func (q *Queries) GetPublicShop(ctx context.Context, id string) (CatalogShop, error)`, với `CatalogShop{ID uuid.UUID; OwnerID uuid.UUID; Name string; Description *string; LogoUrl *string; Status int32; Deleted int32; CreatedAt time.Time; UpdatedAt time.Time}`. Không có `pgtype.*` và không có `**`, nên luật 10 xanh.

#### 6.3 Các file

| File | Nội dung |
|---|---|
| `internal/catalog/shop/module.go` | `Deps{DB *pgxpool.Pool; Guards guard.Set}`. `New` gọi `catalogdb.New(d.DB)`. `Mount`: `r.With(httpx.DecodeParams("id"), m.guards.Public()).Get("/shops/{id}", m.h.getPublic)`. Đặt decode param **trước** guard để 400 không ZADD, giống Nest (xem dưới) |
| `internal/catalog/shop/handler.go` | chỉ làm việc HTTP. Lấy id đã decode, gọi `svc.GetPublic(ctx, id)`, rồi `httpx.WriteOK(w, shop, "Lấy thông tin shop thành công")` |
| `internal/catalog/shop/service.go` | `GetPublic(ctx, id string) (*Shop, error)`. Gặp `pgx.ErrNoRows` thì trả lỗi bọc `httpx.ErrNotFound` và cài `UserMessager` với msg `Shop không tồn tại hoặc đã ngừng hoạt động`. Lỗi khác (22P02, 22021 do NUL) trả thô, `errmap` biến thành 500 `Internal server error` (`GO/internal/platform/httpx/errmap.go:70-84`). Qua interface nhỏ không export |
| `internal/catalog/shop/dto.go` | `Shop{ID uuid.UUID "id"; OwnerID uuid.UUID "ownerId"; Name string "name"; Description *string "description"; LogoURL *string "logoUrl"; Status int32 "status"; Deleted int32 "deleted"; CreatedAt httpx.Time "createdAt"; UpdatedAt httpx.Time "updatedAt"}`. **Không** `omitempty`. Thứ tự field = thứ tự key |
| `cmd/api/wire_catalog.go` | thêm `shop.New(shop.Deps{DB: d.Pool, Guards: g}).Mount(r)` |
| `cmd/api/router_test.go` | `publicRoutes` thêm `"GET /api/v1/shops/{id}": "modules/shop/shop.controller.ts:107-113 @Get(':id') @Public() getPublicShop()"` |
| `sqlc.yaml` | không đổi (đã có mục `catalogdb`) |

**Nền mới cần cho lát 1b (dùng chung với breadcrumb, images, descendants):** `httpx.DecodeParams` / `PathParam`, mô phỏng `decodeURIComponent` của Express `decodeParam`.

- chi trả `URLParam` **không nhất quán** [PROBE bằng chương trình chi nhỏ]:
  - Khi `RawPath` rỗng, chi trả bản **đã decode**: `%FF` thành `"\xff"`, `a%20b` thành `"a b"`, `%7Babc%7D` thành `"{abc}"`.
  - Khi `RawPath` có giá trị, chi trả bản **thô**: `%30%31` giữ `"%30%31"`, `m%65` giữ `"m%65"`, `a%2Fb` giữ `"a%2Fb"`.
- Hệ quả: UUID bị percent-encode toàn phần sẽ 200 ở Nest nhưng 500 ở Go, và `%FF` sẽ 500 ở Go thay vì 400.
- Đề xuất: lấy segment **thô** từ `r.URL.EscapedPath()`. Cách làm: cho `StripSlashes` luôn đặt `rctx.RoutePath` từ `EscapedPath()` để chi luôn route và trả param thô, hoặc cắt theo vị trí placeholder. Sau đó:
  1. `url.PathUnescape`;
  2. kiểm `utf8.ValidString`;
  3. không hợp lệ thì trả 400 `Failed to decode param '<raw thô>'` (giữ nguyên hoa thường của hex).
- `EscapedPath()` giữ `%ff` (thường) nhờ `RawPath`, và trả `%FF`/`%E0%A4` đúng như client gửi khi dạng escape là mặc định.
- Việc route trên escaped path không đổi kết quả route của các literal hiện có (chỉ chữ, số, `-`), nhưng phải chạy lại golden tree và health.

#### 6.4 Golden cần chụp (kèm `fixture: [catalog.shops]`)

- `shops-by-id` (200)
- `shops-by-id-hoa` (UUID HOA, 200)
- `shops-by-id-ngoac` (`{…}`, 200)
- `shops-by-id-32hex` (200)
- `shops-by-id-gach-cuoi` (200)
- `shops-by-id-head`, `shops-by-id-query-la`, `shops-by-id-bearer-rac`
- `shops-by-id-if-none-match` (304)
- `shops-by-id-404` (uuid không tồn tại)
- `shops-by-id-rac` (`abc`, 500), `shops-admin` (500)
- `shops-by-id-decode-400` (`%FF`, `%ff`, `%E0%A4`)
- `shops-by-id-hai-gach` (404)

Hai lưu ý:
- `/shops/me` 401 là nest-only. **Không** đưa vào replay Go, hoặc đưa vào skip list của `test/contract/golden_replay_test.go`, vì Go không phục vụ route này.
- Theo commit `42235ad`, rule shadow/go phải có golden kèm fixture (`TestGoldenFixture_MoiRuleShadowGoCoGolden`).

#### 6.5 trafficgen `scenarios_catalog.go`

Thêm kịch bản `shops-by-id`:
- id **lấy mẫu từ nhiều shop** (đọc danh sách id một lần qua psql, hoặc gắn cứng khoảng 20 id);
- biến thể: thường, HOA, `{}`, 32hex, `/` cuối, HEAD, `?x=1`, `Bearer rac`, `If-None-Match` giả, uuid không tồn tại, `abc`, `admin`, `%FF`, `ME` (kiểm rule nest);
- request `ME` phải được trafficgen đếm riêng, vì nó không vào rule shadow.

### 7. Ca biên phải có test phía Go

| Ca | Kỳ vọng | Tầng |
|---|---|---|
| shop status 0 / -1 / 2 | 404 đúng msg | `store_integration_test.go` (DB trắng + INSERT) |
| status 1 + deleted 1 | 200, `"deleted":1` | integration |
| description NULL, logo_url có giá trị | `"description":null`, `"logoUrl":"…"` | integration / unit DTO |
| created_at `.000` | `"…:42.000Z"` | unit (httpx.Time đã khoá) |
| 22P02 (`abc`, `urn:uuid:`, `' '+uuid`) | 500 `Internal server error` | integration |
| `%00` | 500 (PG 22021; Nest cũng 500 [PROBE]) | integration |
| `%FF` / `%ff` / `%E0%A4` | 400 `Failed to decode param '<raw>'`, **không** ZADD | unit + integration RL |
| UUID percent-encode toàn phần (`%30%31…`) | 200 như Nest [CODE, suy từ decodeURIComponent] | golden, cần chụp thêm |
| mirror | không tạo key `rate_limit:*` | integration (đã có mẫu ở 1a) |
| Table: `ME`/`Me`/`me/` ra nest; `m%65`/`admin`/`abc` ra shadow | | `internal/proxy/routes_test.go` |

### 8. Tác dụng phụ quan sát được trong khảo sát

- Khoảng 55 request GET/HEAD tới Nest, với XFF `10.99.1.1` và `10.99.2.2`–`10.99.2.5`. Mỗi request trả 200/404/500 tạo hoặc ZADD một key `rate_limit:<ip>:<path>` với TTL khoảng 61 giây; 401/400/404-route thì không.
- Mỗi request 500 ghi một dòng `Unhandled exception` kèm stack vào `backend/logs/error.log` và `combined.log`.
- **Không** đăng nhập (0 lần POST `/auth/login`): route này là public, và 401 của `/shops/me` không token đã đủ chứng minh việc so route.
- Không có INSERT/UPDATE/DDL. `sqlc generate` và chương trình chi chạy trong thư mục tạm.
- Lưu ý: scratchpad **dùng chung** với agent song song. Một lần chạy `probe.py` bị file của agent khác ghi đè; sau đó chuyển sang `scratchpad/shops-ks/`.

## Kết quả phản biện (GET /shops/:id)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | Prisma phát đúng SQL: SELECT 9 cột FROM catalog.shops WHERE (id = $1 AND status = $2) LIMIT $3 OFFSET $4, args [id,1,'1','0']; không lọc deleted, không ORDER BY | có | đứng vững |
| C2 | 404 'Shop không tồn tại hoặc đã ngừng hoạt động' xảy ra khi không có hàng id+status=1 (không tồn tại, status 0/-1/khác); shop status=1 deleted=1 vẫn 200 | không | **BÁC** — xem bản sửa |
| C3 | Id không hợp lệ với PG uuid_in → 500 'Internal server error'; PG chấp nhận HOA, {…}, 32 hex, nhóm 4; từ chối urn:uuid:, khoảng trắng đầu/cuối, abc; $1::text::uuid cho kết quả giống hệt | có | đứng vững |
| C4 | Percent-escape đúng cú pháp nhưng không phải UTF-8 hợp lệ (%FF, %ff, %E0%A4) → 400 'Failed to decode param '<raw nguyên văn>'' TRƯỚC guard (không ZADD); net/http không chặn ca này nên Go phải tự mô phỏng | có | đứng vững |
| C5 | data có 9 key theo thứ tự id, ownerId, name, description, logoUrl, status, deleted, createdAt, updatedAt; status/deleted là number; logoUrl null có mặt; thời gian dạng .SSSZ; msg 'Lấy thông tin shop thành công'; Content-Length 364 cho shop mẫu | có | đứng vững |
| C6 | Express so route không phân biệt hoa thường: /shops/ME, /shops/Me, /shops/ADMIN/list khớp route JWT (401 'Token không tồn tại'), không khớp :id; còn /shops/m%65 khớp :id (500) vì so trên path thô | có | đứng vững |
| C7 | Table của proxy so literal phân biệt hoa thường, nên chỉ thêm rule 'GET /api/v1/shops/me → nest' vẫn để /shops/ME lọt xuống {id} và sang Go (Go 500 vs Nest 401) | không | đứng vững |
| C8 | /shops/admin (1 segment) không phải route admin: khớp :id và trả 500; /shops/:shopId/vouchers KHÔNG public (401 kể cả id rác) vì thiếu @Public() và APP_GUARD JwtAuthGuard chạy trước ParseUUIDPipe | có | đứng vững |

**Bản sửa C2:** GET /api/v1/shops/:id (@Public, KHÔNG có ParseUUIDPipe) chạy prisma.shop.findFirst({ where: { id, status: 1 } }). Có ba nhánh chứ không phải hai:
(a) id là chuỗi Postgres parse được thành uuid và có hàng status=1 → 200 {"success":true,"data":{id,ownerId,name,description,logoUrl,status,deleted,createdAt,updatedAt},"msg":"Lấy thông tin shop thành công"}. Postgres chấp nhận cả chữ HOA, dạng 32 hex không gạch, dạng bọc {…} và gạch đặt sai chỗ; data.id luôn trả dạng thường có gạch. Không lọc deleted, nên theo code thì shop status=1 deleted=1 vẫn 200 (chỉ SUY TỪ CODE, chưa probe).
(b) id parse được thành uuid nhưng không có hàng nào khớp id+status=1 (không tồn tại, hoặc status 0/-1/khác) → 404 {"success":false,"data":null,"msg":"Shop không tồn tại hoặc đã ngừng hoạt động"}. Nhánh không tồn tại ĐÃ PROBE; nhánh status≠1 chỉ SUY TỪ CODE.
(c) id Postgres không parse được thành uuid (ví dụ "not-a-uuid", uuid có dấu cách ở cuối) → Prisma ném lỗi không phải HttpException → 500 {"success":false,"data":null,"msg":"Internal server error"}, KHÔNG phải 404 (ĐÃ PROBE).


## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Dữ liệu dev không có shop nào ở status 0 hoặc -1, deleted=1, description NULL hay logo_url khác NULL, nên không chụp được golden Nest cho các ca này. Phương án: (a) chủ dự án tự thêm hoặc sửa khoảng 4 shop trong DB dev bằng SQL trước khi chụp golden (status=0; status=-1; status=1 và deleted=1; description=NULL kèm logo_url khác NULL). Ca deleted=1 chỉ tạo được bằng SQL vì Nest không bao giờ ghi cột này. (b) Chỉ phủ các ca này bằng integration test Go trên DB trắng, dựa vào SQL Prisma đã chụp, không có golden Nest. Khuyến nghị: (a). Spec §11 vốn đã có mục 'Seed + rebuild product_view … cần đủ ca null (logoUrl, description)', nên gộp vào đợt seed đó, và (b) vẫn làm song song.
- Mỗi fixture catalog.shops nặng khoảng 817 KB. Với khoảng 14 golden thì mỗi lần chụp commit khoảng 11 MB vào git. Phương án: (a) chấp nhận; (b) thêm trường cho phép nhiều golden dùng chung một fixture, ví dụ `fixtureFrom: <id>` (cần sửa capture-golden.sh, requests.yaml và golden_fixture_test); (c) dump-fixture hỗ trợ lọc theo hàng, không dùng pg_dump mà sinh INSERT từ psql SELECT. Khuyến nghị: (b). Nó giữ nguyên nguyên tắc 'fixture chụp cùng lượt', chỉ cần sửa tooling một lần, và lát 1b còn products/categories dùng lại được.
- Để rule `GET /api/v1/shops/me → nest` bắt được cả /shops/ME, /shops/Me (Express không phân biệt hoa thường; đã probe là 401), Table cần so literal không phân biệt hoa thường. Phương án: (a) rule mode nest luôn so literal theo ASCII case-fold (ngầm định, hướng sai an toàn vì đi về Nest); (b) thêm trường tường minh `caseInsensitive: true` cho rule trong routes.yaml; (c) không sửa, đăng ký /shops/ME là sai khác có chủ đích (Go 500, Nest 401). Khuyến nghị: (a), kèm test Table, vì quên khai (b) ở các cặp tĩnh/placeholder sau này (ví dụ /products/skus/search với /products/{idOrSlug}) sẽ im lặng đẩy sai route sang Go.

## Rủi ro

- Nếu không sửa Table, /shops/ME, /shops/Me (và HEAD) sẽ bị mirror hoặc chuyển sang Go ở mode shadow/go. Go trả 500, Nest trả 401: ở shadow đó là một diff thật, ở mode go client nhận sai hợp đồng. Ngay cả khi SP3 đã port /shops/me sang Go, chi vẫn đẩy /shops/ME vào {id} (đã probe), nên lệch này kéo dài tới khi tắt Nest (mở rộng ID-003).
- chi.URLParam trả chuỗi thô hay đã decode tuỳ RawPath có giá trị hay không. Nếu handler dùng thẳng URLParam: UUID percent-encode toàn phần ra 500 ở Go trong khi Nest 200; /shops/%FF ra 500 ở Go trong khi Nest 400 'Failed to decode param'. Cần helper decode param mô phỏng decodeURIComponent, dùng chung cho mọi route :id của lát 1b, và nó phải chạy trước guard để 400 không ZADD.
- Helper UUID dùng chung sẽ sai nếu ai đó dùng uuid.Parse hoặc để sqlc nhận tham số uuid.UUID: Go sẽ nhận `urn:uuid:` (Nest 500) và parse phía client thay vì để PG uuid_in quyết định. Truy vấn phải giữ `sqlc.arg(id)::text::uuid` và tham số kiểu string.
- Trafficgen bắn id rác (abc, admin, %00) sẽ làm mỗi request ghi một stack 'Unhandled exception' vào backend/logs/error.log và combined.log của Nest. Đây là nhiễu log trong phiên shadow; nên giới hạn tỉ lệ biến thể rác.
- Golden cho /shops/me là 401 nest-only. Nếu thêm vào requests.yaml mà không đưa vào skip list của golden_replay_test, hoặc thêm fixture, thì test replay sang Go sẽ đỏ (Go trả 500). Chỉ nên dùng nó làm bằng chứng cho test Table.
- description đi qua @SanitizeRich nên có thể chứa `<>&`. Go json.Marshal escape thành < (ID-009): parse ra bằng nhau nhưng khác byte, nên golden nào so byte sẽ lệch khi dữ liệu có HTML. Dữ liệu dev hiện không có ký tự này nên ca này chưa được phủ.
- Scratchpad dùng chung với các agent song song: file probe.py của khảo sát này từng bị ghi đè giữa chừng, nên một lượt probe (XFF 10.99.2.2) chạy bằng script khác và kết quả của lượt đó bị bỏ. Mọi bằng chứng trong báo cáo lấy từ script trong scratchpad/shops-ks/.

---

# Mảng GET /products/:productId/images

## Khảo sát lát 1b: `GET /api/v1/products/:productId/images`

Nguồn sự thật: NestJS đang chạy ở `:8100`, DB dev (chỉ đọc), Redis dev (chỉ đọc). Tôi **không đăng nhập** (route này là `@Public`, không cần token), và không gửi request nào ngoài GET/HEAD. Tác dụng phụ duy nhất là khoảng 45 GET/HEAD tới Nest. Mỗi request thành công hoặc lỗi DB tạo hay cập nhật ZSET `rate_limit:::ffff:127.0.0.1:<path thô>`, với TTL 61 giây. Request bị 400 do decode thì **không** ghi key (xem §4).

Quy ước nhãn: **[PROBE]** là đã chạy thật (có lệnh và output); **[CODE]** là suy ra từ code. `BE/` = `/home/ddevtk/code/flash-sale/backend/src/`, `GO/` = `/home/ddevtk/code/flash-sale-golang/`.

---

### 1. Handler và SQL thật

Nguồn: `BE/modules/product-image/product-image.controller.ts:25-37` và `product-image.service.ts:35-41,115-121`.

- `@Controller('products/:productId/images')` + `@Get()` + `@Public()`, msg `@ResponseMessage('Lấy danh sách ảnh sản phẩm thành công')` (controller `:29-32`).
- Route không có DTO và `ParseUUIDPipe`. `productId: string` đi thẳng vào Prisma.
- `list()` = `ensureProductExists(productId)` rồi `findMany`. Hai câu chạy riêng lẻ, **không** bọc transaction.

**Q1: kiểm tra sản phẩm tồn tại** [PROBE: câu SQL lấy từ `pg_stat_activity.query` ngay sau request tới uuid không tồn tại]
```sql
SELECT "catalog"."products"."id" FROM "catalog"."products"
WHERE ("catalog"."products"."id" = $1 AND "catalog"."products"."deleted" = $2) LIMIT $3 OFFSET $4
```
- Điều kiện 404 **chính xác**: không có dòng nào với `id = productId AND deleted = 0` (`service.ts:116-120`).
- **Không xét `status`**. Câu SQL chụp được chỉ có `id` và `deleted`. Vì vậy sản phẩm `status=0` vẫn trả 200 kèm ảnh [CODE + dạng SQL đã PROBE; dev không có dòng status≠1 để thử].
- `deleted = 0` là so **bằng** 0. Mọi giá trị khác 0 (1, 2…) đều ra 404. Điều này khác route detail, vốn dùng `deleted===1 || status!==1`.
- Route này **không** đọc `product_view`, nên vẫn chạy khi view rỗng (dev hiện có 0 dòng `product_view`).

**Q2: lấy danh sách ảnh** [PROBE: `pg_stat_activity` sau request 200]
```sql
SELECT "catalog"."product_images"."id", ..."product_id", ..."url", ..."alt", ..."position", ..."is_main", ..."created_at", ..."updated_at"
FROM "catalog"."product_images" WHERE "catalog"."product_images"."product_id" = $1
ORDER BY "catalog"."product_images"."position" ASC, "catalog"."product_images"."created_at" ASC OFFSET $2
```
- Không tie-break theo `id`. Hai ảnh trùng `(position, created_at)` thì thứ tự không xác định (KS-R13, S6).
- Plan [PROBE `EXPLAIN`]: Index Scan `product_images_product_id_position_idx`, sau đó Incremental Sort (presorted `position`).
- Q2 truyền lại **chuỗi thô** `productId`. Kết quả vẫn tương đương khi dùng uuid lấy từ Q1, vì PG so bằng giá trị uuid.

### 2. Hợp đồng HTTP

| Trường hợp | Status | Body (nguyên văn) | Nhãn |
|---|---|---|---|
| uuid tồn tại, `deleted=0` | 200 | `{"success":true,"data":[…],"msg":"Lấy danh sách ảnh sản phẩm thành công"}` | PROBE |
| uuid hợp lệ nhưng không tồn tại (`0000…`, `…7388`) | 404 | `{"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"}` | PROBE |
| sản phẩm `deleted≠0` | 404 | như trên | CODE (dev có 0 dòng deleted) |
| sản phẩm `status=0`, `deleted=0` | 200 | ảnh bình thường | CODE + SQL đã PROBE |
| sản phẩm không có ảnh | 200 | `data: []` | CODE (dev không có ca này) |
| id không parse được thành uuid (`abc`, slug, `skus`, `urn:uuid:…`, `%20`+uuid, uuid+`%20`, `a%2Fb`, `%C3%A9`, `%00`, `%F0%9F%98%80`) | 500 | `{"success":false,"data":null,"msg":"Internal server error"}` | PROBE |
| uuid VIẾT HOA, `{uuid}`, 32 hex liền, nhóm 4 (`019e-a7e7-…`) | 200 | **giống từng byte** bản thường (cùng ETag `W/"39c-ok2T42…"`). `productId` trong body là chữ thường, lấy từ DB | PROBE |
| `%30` + 35 ký tự còn lại (escape của ký tự `0`) | 200 | Express decode param rồi mới tra | PROBE |
| segment có `%` hợp lệ nhưng không phải UTF-8 hợp lệ (`%FF`, `%C0%AF`, `%ED%A0%80`, `a%2Fb%FF`, `%FF%2F`) | 400 | `{"success":false,"data":null,"msg":"Failed to decode param '<segment thô>'"}`, **không** có `X-Correlation-ID`, **không** ZADD | PROBE |
| `%zz` | 400 | `Failed to decode param '%zz'` ở Nest; net/http trả 400 text/plain (ID-002) | PROBE |
| `/products//images` (segment rỗng) | 404 | `Cannot GET /api/v1/products//images` | PROBE |
| `/images/` (một `/` cuối) | 200 | như thường | PROBE |
| `/images//` | 404 | `Cannot GET /api/v1/products/<id>/images//` | PROBE |
| `/images/<imageId>` (GET) | 404 | `Cannot GET …` (chỉ DELETE có route này) | PROBE |
| `/%69mages` | 404 | `Cannot GET …/%69mages` (so route trên pathname thô) | PROBE |
| `/api/v1//products/<id>/images` | 404 | `Cannot GET /api/v1//products/…` | PROBE |
| `/Products/<id>/Images` | 200 | Express không phân biệt hoa thường (ID-003: proxy chuyển về Nest) | PROBE |
| HEAD | 200 | thân rỗng, `content-length: 924`, có ETag | PROBE |
| `?x=1&productId=abc` | 200 | query bị bỏ qua | PROBE |
| `Authorization: Bearer rac` | 200 | `@Public` bỏ qua hoàn toàn | PROBE |
| `If-None-Match` = ETag thật | 304 | thân rỗng (ID-001) | PROBE |
| `If-None-Match: W/"gia"` | 200 | | PROBE |

**Phần tử của `data`** gồm 8 key, đúng thứ tự sau [PROBE]:
```json
{"id":"019ea7ed-5a43-7a86-a891-b3f93106746a","productId":"019ea7e7-736c-753f-a134-600cdf4d7387",
 "url":"https://picsum.photos/seed/019ea7e7-0/600/600","alt":"Product image 1","position":0,
 "isMain":true,"createdAt":"2026-06-08T15:50:10.632Z","updatedAt":"2026-06-08T15:50:10.632Z"}
```
- `id` và `productId`: uuid chữ thường.
- `url`: string.
- `alt`: string hoặc **null**, và key luôn có mặt (Prisma `String?`; dev không có alt NULL nên đây là CODE).
- `position`: JSON number nguyên.
- `isMain`: JSON bool.
- `createdAt` và `updatedAt`: `TIMESTAMP(3)` hiểu là UTC, dạng `YYYY-MM-DDTHH:mm:ss.SSSZ`.
- Header: `content-type: application/json; charset=utf-8`, ETag weak, `X-Correlation-ID: req-<uuid>` (trừ ca 400 decode).

Rate limit: key `rate_limit:<ip>:<req.path thô>` [PROBE: `redis-cli --scan --pattern 'rate_limit:*images*'` thấy key có path thô, ví dụ `…/%3019ea7e7…/images`, `…/%C3%A9/images`; TTL 61; không có key nào chứa `%FF` hay `%C0`].

### 3. Dữ liệu dev [PROBE psql]

- `catalog.products`: 50.000 dòng, `deleted=1`: 0, `status≠1`: 0.
- `catalog.product_images`: 150.000 dòng, thuộc 50.000 product, tức **mọi** product có đúng 3 ảnh ở position 0/1/2.
  - `is_main=true`: đúng 1 ảnh mỗi product, ở position 0.
  - `alt NULL`: 0.
  - Trùng `(product_id, position)`: 0, tức **0 tie**.
  - Ba ảnh của một product có cùng `created_at`, và `created_at = updated_at`.
  - url đều là `https://picsum.photos/...`, không chứa `<>&`.
  - Không có ảnh mồ côi.
- **Không có** các ca sau: sản phẩm không ảnh, sản phẩm đã xoá, `status=0`, tie thứ tự. Các nhánh 404-deleted, `[]`, status0 và tie **không tái hiện được** trên dev nếu không seed.
- Kích thước dump `--column-inserts`: `product_images` 49,1 MB, `products` 30,4 MB.

### 4. Phát hiện cắt ngang: decode segment toàn cục của Nest [PROBE]

`app.module.ts:139` có `consumer.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*')`. Dưới global prefix, middleware này trở thành layer wildcard `/api/v1/{*path}`. router@2.2.0 `decodeParam` (`node_modules/.pnpm/router@2.2.0/.../lib/layer.js:219-234`) decode **từng segment**. Vì vậy:
- **Mọi** path dưới `/api/v1/` có một segment `decodeURIComponent` ném lỗi thì nhận 400 `Failed to decode param '<segment thô đầu tiên hỏng>'`, **trước** mọi route và guard. Điều này đúng cả khi không route nào khớp:
  - `/api/v1/nope/%FF/%C0%AF` → `'%FF'`
  - `/api/v1/categories/tree/%FF` → 400
- Ngoài prefix thì chỉ ra 404: `/%FF` → `Cannot GET /%FF`, `/api/%FF` → `Cannot GET /api/%FF`.
- Query không bị decode theo cách này: `?q=%FF` vẫn ra 200.
- Go hiện chưa mô phỏng hành vi này.
  - Với images, `%FF` hợp lệ về cú pháp nên net/http nhận, proxy chuyển sang Go.
  - chi gán `productId="\xff"`, PG báo lỗi, Go ra **500**, trong khi Nest trả **400**.
  - ID-002 chỉ phủ `%zz`.

`url.PathUnescape` + `utf8.ValidString` của Go cho cùng kết quả với Nest trên mọi mẫu đã probe: `%FF`, `%C0%AF`, `%ED%A0%80` và `a%2Fb%FF` đều hỏng; `%C3%A9`, `%00` và `%F0%9F%98%80` đều qua (chạy `utf8probe/main.go`).

### 5. Hành vi chi v5.3.2 và proxy Table [PROBE, chương trình Go dùng đúng `strip.go` của repo]

| Path | chi | Nest | Table (1a: `r.URL.Path`, `Trim`) |
|---|---|---|---|
| `/products//images` | **khớp**, `productId=""` | 404 `Cannot GET` | **khớp** rule `{productId}` với segment rỗng, nên request đi sang Go |
| `/products/a%2Fb/images` | khớp, `productId="a%2Fb"` (**thô**, vì chi route trên RawPath) | 500 | không khớp (Path đã decode thành 6 segment); từ 1b dùng EscapedPath thì khớp |
| `/products/%30…/images` | khớp, `productId="%30…"` (**chưa decode**) | 200 | khớp |
| `/products/%FF/images` | khớp, `productId="\xff"` (RawPath rỗng) | 400 | khớp |
| `/images/` | khớp (StripSlashes) | 200 | khớp |
| `/images//` | 404 `Cannot GET …//` | 404 cùng message | khớp (Trim bỏ mọi `/` cuối), sang Go, ra 404 giống Nest |
| `/products/skus/images` | khớp rule images, `productId="skus"` | 500 (rule images) | khớp rule images; hai bên nhất quán |
| `/products/skus/search` | route skus | route skus | 5 segment, segment cuối `search` ≠ `images`, không bị rule images nuốt |
| `/products/images`, `/products/skus` | `{idOrSlug}` | detail | 4 segment, không đụng rule images |
| `/Products/x/Images`, `/api/v1//products/x/images` | 404 | 200 / 404 | không khớp, sang Nest |

Kết luận cho rule proxy: `GET /api/v1/products/{productId}/images` (5 segment) **không** va chạm với `{idOrSlug}` (4 segment), `skus/search` hay `{productId}/reviews` (segment cuối khác). Không cần rule chặn trước. Có hai lỗ cần sửa:
- placeholder khớp segment rỗng;
- param chưa được decode khi chi route trên RawPath.

### 6. Đề xuất thiết kế Go (theo ADR-004)

**Module:**
- Đặt ở `internal/catalog/productimage/` (package `productimage`).
- `catalog/productimage` **đã có** trong `moduleADR004` (`GO/test/arch/policy_test.go:83`).
- `db/ownership.yaml` **đã có** `catalog.product_images.owner: catalog/productimage` (`:94-97`) và `catalog.products.readers: [… catalog/productimage …]` (`:131`, bằng chứng `product-image.service.ts:116,128`). Không cần sửa ownership.
- Nên sửa doc ADR-004 §4: thêm ★ cho `productimage/`. Bảng ánh xạ hiện ghi product-image ở SP3; nên ghi thêm "1 (đọc), 3 (ghi)".

**`db/query/catalog/productimage.sql`:**
- Tên file phải đúng `productimage`. Viết `product_image` sẽ bị `moduleCuaFileQuery` hiểu thành module `product`, chủ đề `image`.
- Q1 cross-read **phải** nằm trong file này, không nằm trong `product.sql`. Lý do: luật (c) theo method sinh (`kiemGoiMethodSinh`) sẽ đỏ nếu productimage gọi method sinh từ file của catalog/product.

```sql
-- db/query/catalog/productimage.sql
-- Module catalog/productimage (chủ bảng catalog.product_images, db/ownership.yaml).
-- cross-read: catalog.products (chủ: catalog/product)

-- name: FindLiveProductIDForImages :one
-- cross-read: catalog.products (chủ: catalog/product)
-- GET /products/:productId/images, Q1 (product-image.service.ts:115-121):
-- chỉ xét deleted = 0, KHÔNG xét status. Tham số là text, ép ::uuid phía server
-- để PG uuid_in quyết định hợp lệ (22P02 ⇒ 500, KS-R14).
SELECT id FROM catalog.products
WHERE id = sqlc.arg(product_id)::text::uuid AND deleted = 0
LIMIT 1;

-- name: ListProductImages :many
-- Q2 (product-image.service.ts:37-40): 8 cột theo thứ tự model Prisma,
-- ORDER BY position, created_at, không tie-break (giữ nguyên Prisma, S6).
SELECT id, product_id, url, alt, "position", is_main, created_at, updated_at
FROM catalog.product_images
WHERE product_id = sqlc.arg(product_id)
ORDER BY "position" ASC, created_at ASC;
```

Q2 nhận `uuid.UUID` lấy từ Q1. Kết quả giống Prisma truyền chuỗi thô, vì uuid bằng nhau.

**Các file của module:**

| File | Nội dung |
|---|---|
| `module.go` | `Deps{DB *pgxpool.Pool; Guards guard.Set}`. `Mount`: `r.With(<chặn param rỗng/decode>, m.guards.Public()).Get("/products/{productId}/images", m.h.list)` |
| `handler.go` | lấy param qua helper chung (xem dưới), `svc.List`, `httpx.WriteOK(w, imgs, "Lấy danh sách ảnh sản phẩm thành công")`. Không import pgx hay catalogdb (L5) |
| `service.go` | interface `store` nhỏ, không export. Q1: `pgx.ErrNoRows` thì trả lỗi bọc `httpx.ErrNotFound` + `UserMessage()="Không tìm thấy sản phẩm"`; lỗi khác (kể cả 22P02) đi thẳng lên thành 500. Q2: map sang DTO, khởi tạo `[]Image{}` để mảng rỗng ra `[]`. Không dùng transaction (Nest cũng không) |
| `dto.go` | `Image{ID uuid.UUID "id"; ProductID uuid.UUID "productId"; URL string "url"; Alt *string "alt"` (không omitempty)`; Position int32 "position"; IsMain bool "isMain"; CreatedAt, UpdatedAt httpx.Time}` |
| `cmd/api/wire_catalog.go` | thêm `productimage.New(...).Mount(r)` |

**Nền chung cho 1b** (dùng cho breadcrumb, shops, descendants, detail; images cũng cần):
1. **Middleware decode segment** (mới, chưa có trong spec §11). Đặt ở `buildMux` sau `StripSlashes`, trước routing, và chỉ áp cho path bắt đầu `/api/v1/`.
   - Tách `r.URL.EscapedPath()` phần sau `/api/v1/` theo `/`.
   - Segment đầu tiên mà `url.PathUnescape` lỗi, hoặc cho kết quả không phải UTF-8 hợp lệ, thì trả 400 `Failed to decode param '<segment thô>'`.
   - Middleware chạy trước guard, nên không ZADD, khớp Nest.
2. **Helper `PathParam(r, name)`**:
   - `r.URL.RawPath != ""` thì `url.PathUnescape(chi.URLParam(...))`, vì chi trả giá trị thô khi route trên RawPath;
   - ngược lại dùng nguyên giá trị (đã decode).
   - Thiếu helper này, ca `%30…` ra 500 thay vì 200.
3. **Param rỗng thì 404** `Cannot <METHOD> <RequestURI>` (dùng lại `notFoundEnvelope`), chặn **trước** guard.
4. **Proxy `Table`**: placeholder `{x}` không khớp segment rỗng (Express `:param` cần ít nhất 1 ký tự). Sửa cùng lúc với chuyển so khớp sang `EscapedPath` (KS-R7).
5. Không dùng `uuid.Parse` của Go (S11/KS-R14). `$1::text::uuid` đã được xác nhận khớp PG `uuid_in` trên các mẫu: hoa, `{}`, 32 hex, nhóm 4 đều OK; `urn:`, khoảng trắng đầu hoặc cuối, `}` lẻ, rỗng đều lỗi.

**routes.yaml** (thứ tự cắt: sau `shops/:id`):
```yaml
- match: "GET /api/v1/products/{productId}/images"
  mode: shadow
  # unordered: [data]   ← xem câu hỏi 3
```

**Golden đề xuất** (mỗi mục kèm fixture):
- 200;
- HEAD;
- `/` cuối;
- `?x=1`;
- `Bearer rac`;
- If-None-Match (ID-001);
- uuid HOA; `{uuid}`; 32 hex;
- uuid không tồn tại → 404;
- `abc` → 500; slug → 500;
- `%30…` → 200;
- `a%2Fb` → 500;
- `%FF` → 400;
- `/images//` → 404.

Cần seed thêm:
- deleted → 404;
- status0 → 200;
- không ảnh → `[]`.

`/products//images` chỉ test phía Go và proxy: Nest trả 404, và golden chụp được.

**trafficgen:** route không có traffic từ FE. trafficgen chỉ dùng stdlib và không đọc DB, nên cần nguồn product id: cờ `-ids-file`, file do runbook sinh bằng `psql -Atc "SELECT id FROM catalog.products ORDER BY random() LIMIT 300"` (chỉ đọc). Mỗi id là một path riêng, nên bucket RL (IP, path) tự trải đều. Biến thể gồm:
- thường, HEAD, `/` cuối, `?x=1`, Bearer rác, If-None-Match giả;
- HOA, `{}`, uuid không tồn tại, `abc`, `%30…`, `%FF`.


## Kết quả phản biện (GET /products/:productId/images)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | 404 'Không tìm thấy sản phẩm' xảy ra đúng khi không có products với id = productId AND deleted = 0; status KHÔNG được xét | có | **BÁC** — xem bản sửa |
| C2 | Query ảnh là WHERE product_id=$1 ORDER BY position ASC, created_at ASC (không tie-break id, có OFFSET $2), không transaction | có | đứng vững |
| C3 | Phần tử data có 8 key theo thứ tự id, productId, url, alt, position, isMain, createdAt, updatedAt; position là number, isMain là bool, thời gian dạng YYYY-MM-DDTHH:mm:ss.SSSZ; msg 'Lấy danh sách ảnh sản phẩm thành công' | có | đứng vững |
| C4 | alt có thể null (key giữ nguyên); sản phẩm không ảnh trả data [] ; sản phẩm status=0 vẫn 200; deleted≠0 ra 404 | không | đứng vững |
| C5 | productId không parse được thành uuid (abc, slug, skus, urn:uuid:, khoảng trắng đầu/cuối, a%2Fb, %C3%A9, %00, emoji) → 500 'Internal server error'; uuid HOA / {uuid} / 32 hex / nhóm 4 → 200 giống từng byte bản thường (ETag W/"39c-ok2T42wWx052Y+IKILP9/XQ/cLA") | có | đứng vững |
| C6 | Mọi path dưới /api/v1/ có segment mà decodeURIComponent ném lỗi (%FF, %C0%AF, %ED%A0%80) → 400 "Failed to decode param '<segment thô đầu tiên>'" trước route/guard, không X-Correlation-ID, không ZADD — kể cả route không tồn tại; ngoài prefix thì 404 | có | đứng vững |
| C7 | %30<35 ký tự còn lại của uuid> → Nest 200 (param được decode), nhưng chi v5.3.2 trả URLParam THÔ '%30…' khi RawPath khác rỗng ⇒ Go phải PathUnescape param | có | đứng vững |
| C8 | /api/v1/products//images: Nest 404 'Cannot GET /api/v1/products//images', nhưng chi khớp route với productId="" và proxy Table (strings.Split sau Trim) cũng khớp placeholder với segment rỗng ⇒ Go sẽ trả 500 nếu không chặn | có | đứng vững |

**Bản sửa C1:** The core of C1 holds. Nest returns 404 {"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"} (key order success, data, msg) when catalog.products has no row with id = productId AND deleted = 0, and status is not checked. The claim is incomplete, though: this only applies when Postgres can cast productId to uuid. The route has no ParseUUIDPipe and no validation, so productId goes straight to Prisma. If the cast fails, Postgres raises a uuid syntax error, which Nest does not map to 404. The response is HTTP 500 {"success":false,"data":null,"msg":"Internal server error"}. Examples that give 500: 'not-a-uuid', a UUID one hex digit short, a UUID containing 'G', and a UUID with a leading or trailing space or tab. Postgres also accepts these other spellings, and they are matched against the same row: uppercase, wrapped in {braces}, 32 hex digits without hyphens, and hyphens every 4 hex digits. The existing id in those forms gives 200. The all-zero UUID in the braces form or without hyphens gives 404. The Go port must not answer 404 for every string. It has to split the cases like Postgres uuid_in: a string Postgres can parse is looked up and gives 404 or 200; a string it cannot parse gives 500 'Internal server error'.


## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Seed dữ liệu dev cho các ca âm của images (agent bị cấm ghi DB). Dev hiện không có sản phẩm deleted, không có status=0, không có sản phẩm không ảnh, không có tie (position, created_at). Vì vậy golden 404-deleted, 200 [] và 200 status0 không chụp được từ Nest, và phiên shadow ≥200 sẽ không bao giờ đi qua các nhánh này. Phương án: (a) chủ dự án chạy một script seed nhỏ, có commit trong repo Go: 1 sản phẩm deleted=1, 1 sản phẩm status=0, 1 sản phẩm không ảnh, 1 sản phẩm có 2 ảnh trùng (position, created_at), gộp vào đợt 'Seed + rebuild product_view' của §11; (b) chỉ test các ca này bằng unit/integration phía Go, không có golden từ Nest. Khuyến nghị (a), vì §1.3 yêu cầu hợp đồng lấy từ Nest thật.
- Fixture golden cho route đọc bảng lớn. Dump full theo cơ chế 1a là 49 MB (product_images) + 30 MB (products) cho mỗi mục golden. Phương án: (a) mở rộng `fixture` trong requests.yaml cho phép `{table, where}`. dump-fixture.sh sinh INSERT bằng `SELECT format('INSERT INTO %s SELECT * FROM json_populate_record(NULL::%s, %L);', ...) FROM <bảng> WHERE <where>`, vẫn chỉ đọc; (b) fixture viết tay; (c) chấp nhận file lớn. Khuyến nghị (a). Việc này đổi cơ chế 1a nên cần chủ dự án duyệt.
- S6 đã chốt so images như multiset (unordered: [data]). Dev có 0 tie, nên so đúng thứ tự vẫn đạt 0 diff, và bắt được lỗi quên ORDER BY mà multiset che mất. Phương án: (a) giữ multiset theo S6; (b) images so đúng thứ tự trong shadow, chỉ bật `unordered` nếu gặp tie sau khi seed. Khuyến nghị (b), kèm integration test khoá ORDER BY.

## Rủi ro

- Chưa có trong spec: Nest trả 400 `Failed to decode param '<seg>'` cho mọi path /api/v1/* có segment %-hợp lệ nhưng không phải UTF-8 hợp lệ (ví dụ %FF), trước route và guard. net/http nhận các path này nên proxy chuyển sang Go, và Go hiện trả 500 (PG báo lỗi byte). Cần một middleware decode toàn cục ở buildMux; nó ảnh hưởng mọi route có path param của 1b (breadcrumb, shops, descendants, detail, images).
- chi route trên RawPath và trả URLParam CHƯA decode khi RawPath khác rỗng (ví dụ %30…). Nếu không có helper PathUnescape, Go ra 500 trong khi Nest ra 200.
- Segment rỗng: `/api/v1/products//images` khớp cả proxy Table (placeholder không kiểm rỗng) lẫn chi (productId=""), nên Go ra 500 thay vì 404 `Cannot GET …`. Cần sửa Table và chặn param rỗng trước guard.
- Kiểm tra decode hay param rỗng mà đặt sau guard.Public() thì Go ZADD ở những ca Nest không ZADD. Differ không thấy (differ không so Redis), nhưng bucket rate limit sẽ lệch sau cutover.
- Dữ liệu dev đồng nhất (3 ảnh/product, 0 deleted, 0 status0, 0 tie), nên phiên shadow '0 diff' không chứng minh được các nhánh 404-deleted, [], status0 hay tie.
- Nếu S6 giữ multiset cho images, differ sẽ không bắt được lỗi thứ tự (ví dụ quên ORDER BY). Chỉ golden hoặc integration test so đúng thứ tự mới bắt được.
- Fixture full-table theo cơ chế 1a sẽ đưa khoảng 80 MB cho mỗi mục golden vào repo.
- Route images và route detail lọc `deleted` khác nhau: images dùng `deleted = 0`, detail dùng `deleted===1` / `status!==1`. Port chung một helper 'sản phẩm còn sống' sẽ làm sai một trong hai.
- Ca 400 decode của Nest không có header X-Correlation-ID, còn Go luôn phát header này (CorrelationID nằm trong Base). Differ không so header nên vô hại, nhưng golden có so header thì phải lọc.
- Client gửi byte non-ASCII thô (không %-encode) trong path: EscapedPath của Go escape lại nên có thể lệch Nest ở thông điệp 400. Ca này hiếm và chưa probe.
- Route không có traffic FE, trafficgen lại không đọc DB, nên cần nguồn product id (cờ `-ids-file`). Id cũ có thể bị xoá sau này.
- ADR-004 §4 ghi product-image thuộc SP3 và không đánh ★ cho productimage; cần sửa doc để khỏi lệch với spec SP1 §1.1.

---

# Mảng GET /products/:idOrSlug (JWT)

## Khảo sát lát 1b: `GET /api/v1/products/:idOrSlug` (detail, cần JWT)

Quy ước đường dẫn: `BE/` = `/home/ddevtk/code/flash-sale/backend/src/`, `GO/` = `/home/ddevtk/code/flash-sale-golang/`.
Nhãn bằng chứng:
- **[PROBE-HTTP]**: gọi Nest thật ở :8100.
- **[PROBE-PRISMA]**: chạy Prisma 7.8.0 client thật (`backend/dist/generated/prisma`) với `@prisma/adapter-pg` 7.8.0 thật, qua một `pg.Pool` giả. Pool giả ghi lại SQL và params, rồi chạy câu SELECT qua `docker exec psql`, chỉ đọc. Script nằm ở scratchpad: `prisma-probe.cjs`, `run-variants.cjs`, `run-view.cjs`, `run-empty.cjs`.
- **[PROBE-DB]**: psql chỉ đọc hoặc `EXPLAIN`.
- **[PROBE-GO]**: test Go trong scratchpad trên chi v5.3.2.
- **[CODE]**: suy từ đọc code, chưa chạy.

### 0. Dữ liệu dev (quan trọng nhất) [PROBE-DB]

| Bảng | Số dòng |
|---|---|
| `catalog.product_view` | **0** |
| `catalog.products` | 50 000 (cả 50 000 đều `deleted=0, status=1`) |
| `catalog.product_skus` | 377 404 (không SKU nào `status=0`) |
| `catalog.inventories` | 377 404 (SKU nào cũng có inventory) |
| `catalog.product_attributes` | 124 942 |
| `catalog.attribute_values` | 374 860 |

- Không có `position` trùng: 0 cặp trong attributes, 0 cặp trong values.
- jsonb `product_skus.attributes`: mọi giá trị là string, không có key dạng số nguyên.
- Giá không có phần lẻ.

**Hệ quả:** vì view rỗng, detail luôn trả **404 trên dev**. Probe HTTP chỉ xác nhận được nhánh 404/401/400/500. Mọi shape 200 bên dưới lấy từ PROBE-PRISMA: dữ liệu variants thật, còn dòng view thì dựng tay.

Thêm một điểm: 49 840/50 000 sản phẩm có thứ tự SKU theo heap (ctid) **khác** thứ tự theo `id`. Chi tiết ở §4.

### 1. Luồng chính xác của Nest

Handler: `BE/modules/product/product.controller.ts:86-114`.

**Guard.** Handler **không** có `@Public()`. Vì vậy nó đi qua các APP_GUARD toàn cục: `JwtAuthGuard` → `RateLimitGuard` (`BE/app.module.ts:133-134`). CsrfGuard bỏ qua GET/HEAD (`csrf.guard.ts:8,22`). Không có PoliciesGuard hay permission.

Các bước xử lý:

1. **Decode param.** Express decode path param **trước mọi guard**. Nếu `decodeURIComponent` lỗi thì trả 400 `Failed to decode param '<raw>'`: không 401, không ZADD. [PROBE-HTTP] `%FF` và `%C3%28` **không kèm token** đều ra 400, và không có key `rate_limit:*%C3*`.
2. **Chọn nhánh id hay slug.**
   - Regex: `UUID_REGEX = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i` (`:32-35`).
   - Khớp thì gọi `productViewRepo.findById(idOrSlug)`, còn lại gọi `findBySlug(idOrSlug)` (`:100-102`; `BE/modules/product-view/product-view.repository.ts:68-76`).
   - Chuỗi dạng UUID viết HOA được truyền **nguyên văn** xuống PG (`id = $1`), và PG `uuid_in` nhận chữ hoa.
   - `{uuid}`, 32 hex liền và `zzzzzzzz-…` không khớp regex nên đi nhánh slug.
3. **404.** Điều kiện là `!view || view.deleted === 1 || view.status !== 1`, trả `NotFoundException('Không tìm thấy sản phẩm')` (`:104-106`).
   - So sánh là **`=== 1`**, không phải `!== 0`. Vì vậy dòng view có `deleted=2, status=1` vẫn ra **200**. Go phải port nguyên văn. [CODE]
4. **Variants.** `productService.findAttributesAndSkus(view.id)` (`product.service.ts:134-136`) gọi `productRepository.findAttributesAndSkus` (`product.repository.ts:188-200`).
   - Truy vấn là `findFirst({where:{id, deleted:0}, select:{id, attributes:{orderBy:position asc, include values orderBy position asc}, skus:{include inventory}}})`.
   - Chỉ lọc `products.deleted = 0`. **Không** lọc `products.status`, **không** lọc `shop.status`. `findOnePublic` và `ProductService.findOne` là code chết (KS-R12).
5. **Response.** Trả `{...view, attributes: variants?.attributes ?? [], skus: variants?.skus ?? []}` (`:109-113`).
   - Nếu view còn "sống" nhưng `products.deleted ≠ 0` (view cũ), response là **200 với `attributes: [], skus: []`**.
   - Không có transaction: 1 query view, rồi 5 query variants, lần lượt, trên pool.

**Envelope và message.**
- Thành công: `{success:true, data, msg:"Lấy thông tin sản phẩm thành công"}` (`@ResponseMessage`, `:88`).
- Lỗi: `{success:false, data:null, msg}`.

### 2. SQL Prisma phát ra [PROBE-PRISMA, nguyên văn]

#### 2.1 Tra view (1 query; nhánh 404 dừng ở đây)

```sql
SELECT "catalog"."product_view"."id", …name, status, deleted, shop_id, shop_name, category_id, min_price, max_price,
  total_stock, sku_count, avg_rating, review_count, is_flash_sale, flash_sale_price, flash_sale_stock, slug, description,
  thumbnail_url, sold_count, sku_attributes, category_path, created_at, updated_at, viewed_at
FROM "catalog"."product_view" WHERE ("catalog"."product_view"."id" = $1 AND 1=1) LIMIT $2 OFFSET $3
-- params ["019EA7E7-736C-753F-A134-600CDF4D7387","1","0"]   (UUID HOA truyền nguyên văn)
-- nhánh slug: WHERE ("catalog"."product_view"."slug" = $1 AND 1=1) LIMIT $2 OFFSET $3
```

- Liệt kê tường minh **25 cột theo thứ tự model**, không có `search_vector`.
- Thứ tự cột vật lý trong DB khác thứ tự này: `created_at`, `updated_at`, `viewed_at` đứng trước `search_vector` và `slug` (`GO/db/schema.sql:606-633`). Vì vậy **cấm `SELECT *`**.
- EXPLAIN nhánh slug: `Index Scan using product_view_slug_key`.

#### 2.2 Variants: **luôn đúng 5 query**, theo thứ tự này

```sql
-- Q1
SELECT "catalog"."products"."id" FROM "catalog"."products"
 WHERE ("catalog"."products"."id" = $1 AND "catalog"."products"."deleted" = $2) LIMIT $3 OFFSET $4      -- [id,0,"1","0"]
-- Q2
SELECT id, product_id, name, position FROM "catalog"."product_attributes"
 WHERE "product_id" IN ($1) ORDER BY "position" ASC OFFSET $2
-- Q3 — KHÔNG ORDER BY
SELECT id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count FROM "catalog"."product_skus"
 WHERE "product_id" IN ($1) OFFSET $2
-- Q4 — mỗi phần tử IN là một param riêng
SELECT id, attribute_id, value, position FROM "catalog"."attribute_values"
 WHERE "attribute_id" IN ($1,$2,$3) ORDER BY "position" ASC OFFSET $4
-- Q5
SELECT id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold,
       created_at, updated_at FROM "catalog"."inventories" WHERE "sku_id" IN ($1,…,$8) OFFSET $9
```

(Tên cột trong khối trên được rút gọn. Bản thật mọi cột đều viết đủ dạng `"catalog"."bảng"."cột"`.)

- Prisma 7.8 **không bỏ query con khi tập cha rỗng**. Nó vẫn phát `… IN (NULL) …`. Khi Q1 không ra dòng, vẫn đủ 5 query và kết quả là `null`. [PROBE-PRISMA `run-empty.cjs`]
- Go không cần phát các query rỗng đó, vì output quan sát được giống hệt.
- Không có `previewFeatures` (`dist/generated/prisma/internal/class.js:39` là `[]`), nên chiến lược nạp quan hệ là `query`, không phải JOIN.

**Cách ghép [PROBE-PRISMA]:**
- `attributes` theo thứ tự Q2.
- `values` gom theo `attribute_id`, giữ thứ tự của Q4.
- `skus` theo thứ tự Q3.
- `inventory` khớp 1-1 theo `sku_id`, thiếu thì là `null` (ca C của `run-empty.cjs`).
- Trên sản phẩm `019ea7e7-736c-753f-a134-600cdf4d7387`, thứ tự 8 SKU Prisma trả về trùng thứ tự ctid `(0,1)…(0,8)`, và khác thứ tự theo `id`.

**Plan [PROBE-DB EXPLAIN]:**
- `IN ('x')` và `= 'x'` ra cùng plan: `Index Scan using product_skus_product_id_status_idx … Index Cond: (product_id = …)`.
- `IN (a,b,c)` và `= ANY('{a,b,c}'::uuid[])` ra plan **giống hệt**: `Sort(position)` trên `Index Scan attribute_values_attribute_id_idx`, Index Cond `= ANY(...)`.
- Q5 dùng `inventories_sku_id_key`.

### 3. Hợp đồng HTTP

#### 3.1 Bảng status

| Ca | Nest [PROBE-HTTP] |
|---|---|
| Không `Authorization` | 401 `Token không tồn tại` (không ZADD) |
| `Bearer rac` | 401 `Token không hợp lệ` |
| `bearer <tok>` (chữ thường), `Bearer`, `Bearer `, `Bearer␠␠xyz`, `Bearer\txyz` | 401 `Token không tồn tại` |
| `Bearer <tok> thua` (3 phần) | **token được chấp nhận** (`split(' ')[1]`), vào handler → 404. Thêm 1 ZADD vào `/abc` |
| Session bị thu hồi | 401 `Phiên đăng nhập đã bị thu hồi` (golden SP0); blocklist: `Token / Phiên đăng nhập đã bị thu hồi` [CODE `jwt-auth.guard.ts:58,64`] |
| UUID thường hoặc HOA có trong `products` nhưng view rỗng; UUID 000…; slug có thật; `abc`; `%7B<uuid>%7D`; 32 hex; `zzzzzzzz-0000-…`; `a%2Fb`; `skus`; `abc?x=1`; `<uuid>/` | 404 `{"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"}` |
| HEAD `<uuid>` | 404, `content-type: application/json; charset=utf-8`, thân rỗng, **có ZADD** (chung key với GET) |
| `%00` | **500** `Internal server error` (PG từ chối byte NUL trong text; guard đã chạy nên có ZADD) |
| `%FF`, `%C3%28` (có hoặc không token) | 400 `Failed to decode param '%FF'` / `'%C3%28'`, xảy ra trước guard, không ZADD |
| `/products/a/b` | 404 `Cannot GET /api/v1/products/a/b` (không khớp route) |

Response 404 có ETag weak `W/"45-q+ysGQvGpoBAa+wva0siQ6E/jOM"`. Ca này thuộc ID-001.

#### 3.2 `data` khi 200: đúng 27 key theo thứ tự

25 key đầu là của view. Thứ tự đã probe bằng `Object.keys` trên kết quả Prisma thật (`run-view.cjs`, "KEYS> 25").

| # | key | JSON | Go (đề xuất) |
|---|---|---|---|
| 1 | `id` | string uuid thường | `uuid.UUID` |
| 2 | `name` | string | `string` |
| 3 | `status` | int | `int32` |
| 4 | `deleted` | int | `int32` |
| 5 | `shopId` | uuid | `uuid.UUID` |
| 6 | `shopName` | string | `string` |
| 7 | `categoryId` | uuid \| null | `*uuid.UUID` (không omitempty) |
| 8 | `minPrice` | chuỗi Decimal \| null | `decimal.NullDecimal` |
| 9 | `maxPrice` | chuỗi Decimal \| null | `decimal.NullDecimal` |
| 10 | `totalStock` | int | `int32` |
| 11 | `skuCount` | int | `int32` |
| 12 | `avgRating` | chuỗi Decimal \| null | `decimal.NullDecimal` |
| 13 | `reviewCount` | int | `int32` |
| 14 | `isFlashSale` | bool | `bool` |
| 15 | `flashSalePrice` | chuỗi Decimal \| null | `decimal.NullDecimal` |
| 16 | `flashSaleStock` | int \| null | `*int32` |
| 17 | `slug` | string \| null | `*string` |
| 18 | `description` | string \| null | `*string` |
| 19 | `thumbnailUrl` | string \| null | `*string` |
| 20 | `soldCount` | int | `int32` |
| 21 | `skuAttributes` | jsonb đã normalize theo JS \| null | `json.RawMessage` (đã normalize), nil thì ra `null` |
| 22 | `categoryPath` | mảng uuid, `[]` khi rỗng | `[]uuid.UUID`, luôn non-nil |
| 23 | `createdAt` | ISO `.SSSZ` | `httpx.Time` |
| 24 | `updatedAt` | ISO `.SSSZ` | `httpx.Time` |
| 25 | `viewedAt` | ISO `.SSSZ` | `httpx.Time` |
| 26 | `attributes` | mảng, `[]` khi variants null | slice non-nil |
| 27 | `skus` | mảng, `[]` khi variants null | slice non-nil |

**Phần tử của `attributes[]`** [PROBE-PRISMA]:
- Key: `{id, productId, name, position, values}`.
- Phần tử của `values[]`: `{id, attributeId, value, position}`.

**Phần tử của `skus[]`** [PROBE-PRISMA]:
- Key: `{id, productId, sku, price, originalPrice, currencyCode, attributes, status, soldCount, inventory}`.
- `inventory` là object `{id, skuId, totalStock, reservedStock, isFlashSale, flashSaleStock, flashSaleReserved, flashSaleSold, createdAt, updatedAt}`, hoặc `null`.
- Có cả SKU `status=0`, vì không lọc.

**Định dạng số, thời gian, jsonb [PROBE-PRISMA]:**
- Decimal: `'199000.0000'`→`"199000"`, `'1500.5000'`→`"1500.5"`, `'4.50'`→`"4.5"`, `'0.0000'`→`"0"`. Dùng shopspring `.String()`.
- Thời gian: `'…06:58:01.6'`→`"…06:58:01.600Z"`, `'…06:58:01'`→`"…06:58:01.000Z"`.
- jsonb đi qua `JSON.parse`:
  - **key dạng số nguyên bị JS đẩy lên đầu**: `{"a":…,"10":…,"Size":…}` ra `{"10":…,"a":…,"Size":…}`;
  - `"1.0"` trong chuỗi giữ nguyên;
  - số `1.0` sẽ thành `1` (KS §3).
- Trên dữ liệu thật: `{"Size":"S","Màu sắc":"Đỏ","Chất liệu":"Silk"}` giữ đúng thứ tự key mà PG jsonb xuất (ngắn trước).
- `name` chứa `<b>&` ra nguyên văn. Go escape `<`, thuộc ID-009.

### 4. Ca biên, và cách Go phải xử lý

1. **Thứ tự `skus`** = thứ tự của `product_skus_product_id_status_idx`, tức (product_id, status, TID). Hệ quả:
   - SKU `status=0` đứng **trước** SKU `status=1`.
   - Mọi UPDATE vào `product_skus` (ví dụ `sold_count` ở confirmSold, hay `updateSku`) tạo tuple mới, nên **thứ tự đổi theo thời gian**.
   - Go phải phát đúng `WHERE product_id = $1`, không ORDER BY (S6), và **không** sort lại trong bộ nhớ.
2. **Ghép values**: giữ thứ tự hàng của Q4. Tie `position` trong cùng attribute thì thứ tự do PG quyết định; dev hiện không có tie.
3. **`deleted===1` và `status!==1`** port nguyên văn. `products.deleted≠0` thì trả `[]` cho cả hai mảng.
4. **Param decode theo Express** [PROBE-GO chi v5.3.2]:
   - `chi.URLParam` trả **chuỗi thô** khi `r.URL.RawPath != ""`, ví dụ `a%2Fb`, `%41bc`, `%c3%a1o`. Còn lại nó trả chuỗi **đã decode**, ví dụ `%FF`→`"\xff"`, `%2541`→`"%41"`.
   - Helper phải làm như sau: nếu `RawPath != ""` thì `url.PathUnescape(p)`, ngược lại giữ nguyên `p`. **Không** unescape 2 lần: `%2541` phải ra `%41`, giống Express.
   - Nếu kết quả `!utf8.ValidString` thì trả 400 `Failed to decode param '<đoạn thô trong EscapedPath>'`.
   - `url.ParseRequestURI` của net/http chỉ từ chối `%zz` và `%`; nó **nhận** `%FF`. Vì vậy ID-002 không phủ ca `%FF`, và Go phải tự trả 400.
   - Kiểm tra này phải đứng **ngoài** `Protected()`, tức chạy trước JWT và RateLimit. Nếu không, Go trả 401 hoặc ZADD trong khi Nest trả 400.
5. **`%00`**: pgx gửi text có byte NUL, PG trả 22021, rồi về 500 mặc định (`GO/internal/platform/httpx/errmap.go:70-84`). Cần golden. Kết luận Go khớp là [CODE]; phía Nest đã probe.
6. **Regex**: `(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, chạy trên param **đã decode**. `$` của Go khi không có `(?m)` khớp như JS. Không có ký tự ngoài ASCII nào fold về a-f.
7. **Nhánh id**: truyền text rồi `$1::text::uuid`. Chuỗi đã khớp regex thì luôn là UUID hợp lệ, nên không có 22P02. Không dùng `uuid.Parse`.
8. **Bearer** [PROBE-HTTP so với `GO/internal/platform/authn/jwt.go:78-84` `CutPrefix`]: Go đang lệch ở 2 ca.
   - `Bearer <tok> thua`: Nest chấp nhận, Go trả 401 `Token không hợp lệ`.
   - `Bearer␠␠xyz`: Nest trả `Token không tồn tại`, Go trả `Token không hợp lệ`.
   - Detail là route `Protected()` **đầu tiên** được mount ở Go, vì hiện chưa có chỗ nào gọi `Protected()`. Vì vậy phải port `split(' ')` nguyên văn: phần tử [0] phải `== "Bearer"`, token là phần tử [1], rỗng thì `Token không tồn tại`.
9. **HEAD, dấu `/` cuối, query lạ**: giống GET và giống `/<id>`.
   - Key rate limit của `/<id>/` là key riêng (`rate_limit:<uid>:/api/v1/products/<id>/`, đã quan sát).
   - HEAD dùng chung key với GET.
   - Query string không nằm trong key.
10. **Không có `starDistribution`**, và Go không được thêm key nào ngoài 27 key trên (KS §3).

### 5. Guard và rate limit

- **Go:** `r.With(<decode-param>, m.guards.Protected()).Get("/products/{idOrSlug}", h.detail)`. `Protected()` = authn ngoài, RateLimit trong (`GO/internal/platform/guard/guard.go:33-41`). Subject là `user.ID` (`GO/internal/platform/ratelimit/ratelimit.go:99-104`).
- **Nest [PROBE-HTTP + redis]:** mỗi request có token hợp lệ ghi `rate_limit:019ea7e7-5a6d-73e0-9dd1-5766fae854b3:<req.path thô>`, TTL 61s. Request 401 và 400 decode không ghi gì.
- **Go:** mirror thì bỏ RateLimit (S3). Ca Redis lỗi thuộc ID-006.
- **router_test:** detail **không** vào `publicRoutes`. Luật (b) sẽ tự đòi 401 khi thiếu token.

### 6. Module Go theo ADR-004

**Khuyến nghị (A): `internal/catalog/product/`.** Controller Nest sở hữu route này là ProductController.

| Việc | Chi tiết |
|---|---|
| File query | `db/query/catalog/product_detail.sql`: tên file thuộc module product, nên luật (c) "method sinh" cho product gọi các query này |
| Header cross-read | `-- cross-read: catalog.product_view (chủ: catalog/productview)` và `-- cross-read: catalog.inventories (chủ: catalog/stock)` |
| Chủ các bảng còn lại | `products`, `product_attributes`, `attribute_values`, `product_skus` đều do `catalog/product` làm chủ (`db/ownership.yaml:62-121`) |
| `db/ownership.yaml` | **thêm `catalog/product` vào `readers` của `catalog.product_view`**; hiện chỉ có `search` (`:115-118`). `inventories` đã có reader `catalog/product` (`:83`) |
| Allowlist, DAG | không cần mục allowlist `allowlistADR004`, không cần cạnh DAG |
| Wiring | `wire_catalog.go` thêm `product.New(product.Deps{DB: d.Pool, Guards: g}).Mount(r)` |

**Phương án (B):** module `catalog/productview` export một hàm đọc view; product import nó, cần cạnh allowlist `{catalog/product → catalog/productview}`. Cách này giống cấu trúc Nest 1:1, vì `product.controller.ts:15` import `ProductViewRepository`. Phương án này nằm trong câu hỏi cho chủ dự án.

**SQL sqlc đề xuất:**

```sql
-- name: GetProductViewByID :one   (25 cột tường minh, thứ tự Prisma)
SELECT id,name,status,deleted,shop_id,shop_name,category_id,min_price,max_price,total_stock,sku_count,avg_rating,review_count,
       is_flash_sale,flash_sale_price,flash_sale_stock,slug,description,thumbnail_url,sold_count,sku_attributes,category_path,
       created_at,updated_at,viewed_at
FROM catalog.product_view WHERE id = sqlc.arg(id)::text::uuid LIMIT 1;
-- name: GetProductViewBySlug :one   … WHERE slug = sqlc.arg(slug) LIMIT 1;
-- name: GetLiveProductID :one
SELECT id FROM catalog.products WHERE id = $1 AND deleted = 0 LIMIT 1;
-- name: ListAttributesForDetail :many
SELECT id, product_id, name, position FROM catalog.product_attributes WHERE product_id = $1 ORDER BY position ASC;
-- name: ListSkusForDetail :many   -- CỐ Ý không ORDER BY (S6, khớp Prisma Q3)
SELECT id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count
FROM catalog.product_skus WHERE product_id = $1;
-- name: ListAttributeValuesForDetail :many
SELECT id, attribute_id, value, position FROM catalog.attribute_values
WHERE attribute_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY position ASC;
-- name: ListInventoriesForDetail :many
SELECT id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold,
       created_at, updated_at FROM catalog.inventories WHERE sku_id = ANY(sqlc.arg(ids)::uuid[]);
```

**Service:**
- Tra view; nếu `pgx.ErrNoRows`, hoặc `Deleted==1`, hoặc `Status!=1` thì trả lỗi 404.
  - Lỗi 404 bọc `httpx.ErrNotFound` và triển khai `UserMessager` với `"Không tìm thấy sản phẩm"`.
- Gọi `GetLiveProductID`; nếu không có dòng thì `[]`/`[]`.
- Gọi attributes và skus.
- Gọi values và inventories khi danh sách id khác rỗng.
- Ghép theo thứ tự hàng.
- Không dùng transaction, giống Nest.

**Handler:** gọi `httpx.WriteOK(w, dto, "Lấy thông tin sản phẩm thành công")`.

**Nền mới cho 1b** (theo luật §3 của spec: món nền vào lát đầu tiên cần nó):
1. **Bộ normalize jsonb theo JS.** Spec §12 xếp nó vào 1c, nhưng detail là route **đầu tiên** trả jsonb (`skuAttributes`, `skus[].attributes`). Bộ này phải:
   - decode giữ thứ tự key;
   - đẩy key là chỉ số mảng hợp lệ (số nguyên 0…2^32−2, không có số 0 đứng đầu) lên đầu, xếp tăng dần;
   - in số theo `Number.prototype.toString`.
   - `encoding/json` compact `RawMessage` và escape `<>&`, thuộc ID-009.
2. **Middleware decode param kiểu Express** chạy trước guard (§4.4). Dùng chung cho breadcrumb, `shops/:id`, images, descendants.
3. **Sửa `bearerToken` theo `split(' ')`** (§4.8), kèm golden 3 ca.
4. **Golden-fixture có JWT:**
   - Test phải **tự ký** access token bằng `JWT_SECRET` của test và SET `session:<sid>` trong Redis test, vì token đã chụp hết hạn sau 15 phút.
   - `capture-golden.sh` cần login (dùng SMOKE_USER).
5. **Fixture tập con.** Dump nguyên bảng bằng `--column-inserts` không khả thi: `product_skus` 61 MB, `inventories` 37 MB, `products` 34 MB, `attribute_values` 28 MB, `product_attributes` 10 MB. Cần cơ chế lọc theo từng bảng (xem câu hỏi).

### 7. KS-R18: field hay đổi, dùng `volatile` (S12)

**Phần view** (`BE/modules/product-view/product-view.service.ts`):
- `applyStockUpdate` ghi `totalStock` và `viewedAt` (`:115-135`). `updatedAt` cũng đổi theo, do Prisma `@updatedAt` trên `update`.
- `applyRatingUpdate` ghi `avgRating`, `reviewCount`, `viewedAt`, `updatedAt` (`:99-111`).
- `markDeleted` ghi `deleted` và `viewedAt`.
- Khi rebuild bằng upsert (các event product hoặc flash), gần như mọi cột đều có thể đổi.
- Spec §11 chốt `viewedAt`, `updatedAt`, `totalStock`.

**Phần variants** đọc thẳng bảng ghi, và đây là phần đổi **nhanh nhất** khi có checkout hay flash sale. Spec §11 **chưa** liệt kê phần này:
- `skus[*].inventory.{reservedStock,totalStock,flashSaleStock,flashSaleReserved,flashSaleSold,isFlashSale,updatedAt}`
- `skus[*].soldCount`

Thêm nữa: một UPDATE `product_skus` xen giữa hai lần đọc sẽ **đổi thứ tự mảng**. Diff khi đó không nằm ở lá, nên `volatile` theo đường dẫn không che được.

**Đề xuất:**
```yaml
volatile: [viewedAt, updatedAt, totalStock, "skus[*].inventory.reservedStock", "skus[*].inventory.totalStock",
           "skus[*].inventory.flashSaleReserved", "skus[*].inventory.flashSaleSold", "skus[*].inventory.updatedAt", "skus[*].soldCount"]
```
Cú pháp đường dẫn phải hỗ trợ `[*]`. Diff đổi thứ tự `skus` ghi `diff` thường, rồi xem tay.

### 8. Golden và test cần có

**Golden:**
- 404 theo UUID thường, UUID hoa, slug, `abc`, `{uuid}`, 32 hex.
- 500 `%00`.
- 400 `%FF` không kèm token.
- 401: không token, `Bearer rac`, `Bearer␠␠x`.
- 404 với `Bearer <tok> thua`.
- HEAD, dấu `/` cuối, `?x=1`.
- 200 (sau khi rebuild view): có và không có `categoryId`/`avgRating`/`minPrice`; view còn sống nhưng product đã xoá (`[]`); `deleted=2, status=1`.

**Unit:**
- Đủ 25 + 2 key theo thứ tự, giữ key null, `categoryPath: []`.
- Decimal được cắt số 0 cuối.
- jsonb với key `"10"` và số `1.0`.
- Ghép giữ thứ tự hàng, `inventory: null`.

**Store integration:** sau `UPDATE product_skus` một dòng, thứ tự Go phải trùng thứ tự của câu Prisma chạy qua psql.

### 9. Tác dụng phụ quan sát được của lượt probe này

**Login 1 lần** (POST `/api/v1/auth/login` → 201 `Đăng nhập thành công`):
- Redis tạo `session:bd1d5298-3e39-48a5-a719-4496db711909` và `refresh_token:bd1d5298-…`, TTL khoảng 604 800s.
- `ZADD user_sessions:019ea7e7-5a6d-73e0-9dd1-5766fae854b3`. Tập này đã có 5 phiên, nên **phiên cũ nhất `7e2c1107-4b60-40d8-b893-c2b3d907cf0f` bị đẩy ra**:
  - `DEL session:7e2c…` và `refresh_token:7e2c…`;
  - `SET blocklist:sid:7e2c… EX 900`.
- Tạo `tb:login:::ffff:127.0.0.1` và `rate_limit:::ffff:127.0.0.1:/api/v1/auth/login`.
- DB: INSERT `platform.audit_logs` `user.login.success` lúc 2026-09-19 10:00:49.636.
- Cookie `XSRF-TOKEN` được phát.

**Các GET detail:** tạo 12 key `rate_limit:019ea7e7-5a6d-…:/api/v1/products/<path thô>`, TTL 61s. Request 401 và 400 không tạo key nào.

**Sự cố nhỏ:** lần chạy đầu của probe Prisma truyền pool giả không phải `instanceof pg.Pool`. Vì vậy adapter-pg tự mở kết nối tới `localhost:5432` theo mặc định. Kết nối **thất bại ở bước SASL** (không có mật khẩu), nên không câu lệnh nào được thực thi.

**Có agent khác chạy song song** với cùng tài khoản và cùng product id: key `rate_limit` và phiên `83cb62e2…` đã có sẵn trước lượt probe này. Scratchpad `chiprobe/` cũng có file của agent đó; tôi không sửa file nào của họ.

## Kết quả phản biện (GET /products/:idOrSlug (JWT))

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | product_view dev đang RỖNG: 0 dòng. products có 50000 dòng (đều deleted=0,status=1), skus 377404, inventories 377404, attributes 124942, attribute_values 374860. Detail trên dev luôn trả 404; chưa probe HTTP được nhánh 200. | có | đứng vững |
| C2 | Route cần JWT (không có @Public, JwtAuthGuard là APP_GUARD toàn cục) và không kiểm permission. Thứ tự guard: JWT → RateLimit. Request 401 không ZADD. | có | đứng vững |
| C3 | Nhánh id/slug chọn bằng regex /^[0-9a-f]{8}-…-[0-9a-f]{12}$/i trên param đã decode. UUID HOA được truyền nguyên văn xuống PG (id = $1). {uuid}, 32 hex và zzzzzzzz-… đi nhánh slug. | có | đứng vững |
| C4 | 404 'Không tìm thấy sản phẩm' khi !view \|\| view.deleted === 1 \|\| view.status !== 1. So sánh là ===1, nên view có deleted=2,status=1 vẫn ra 200. | không | đứng vững |
| C5 | Tra view phát 1 query liệt kê 25 cột theo thứ tự model, không có search_vector: WHERE (id = $1 AND 1=1) LIMIT $2 OFFSET $3 (nhánh slug là slug = $1). | có | đứng vững |
| C6 | findAttributesAndSkus LUÔN phát đúng 5 query theo thứ tự products → product_attributes (IN ($1) ORDER BY position ASC) → product_skus (IN ($1), KHÔNG ORDER BY) → attribute_values (IN ($1..$n) ORDER BY position ASC) → inventories (IN ($1..$n)). Tập cha rỗng thì Prisma vẫn phát IN (NULL). | có | **BÁC** — xem bản sửa |
| C7 | Không có relationJoins: previewFeatures rỗng nên chiến lược nạp quan hệ là query, không phải JOIN. | có | đứng vững |
| C8 | Thứ tự skus = thứ tự Index Scan trên product_skus_product_id_status_idx (product_id, status, TID). Trên dev thứ tự đó trùng ctid và khác thứ tự id ở 49840/50000 sản phẩm. IN ($1) và = $1 ra cùng plan. | có | đứng vững |

**Bản sửa C6:** Phần đúng: findAttributesAndSkus (product.repository.ts:188-200, Prisma 7.8.0 + adapter-pg 7.8.0, không bật relationJoins nên dùng chiến lược query riêng) LUÔN phát đúng 5 SELECT. Không có query nào dùng JOIN. Các câu SQL: (1) products `WHERE (id = $1 AND deleted = $2) LIMIT $3 OFFSET $4`, params [id, 0, "1", "0"]; (2) product_attributes `WHERE product_id IN ($1) ORDER BY position ASC OFFSET $2`; (3) product_skus `WHERE product_id IN ($1) OFFSET $2`, không có ORDER BY; (4) attribute_values `WHERE attribute_id IN ($1..$n) ORDER BY position ASC OFFSET $n+1`; (5) inventories `WHERE sku_id IN ($1..$n) OFFSET $n+1`, không có ORDER BY. Câu con nào cũng kèm `OFFSET` với param chuỗi "0". Khi tập cha rỗng, Prisma vẫn phát câu con với `IN (NULL)` và khi đó OFFSET là $1. Kể cả khi không tìm thấy sản phẩm, vẫn đủ 5 query và kết quả là null.

Phần SAI: 5 query KHÔNG chạy tuần tự theo một thứ tự cố định. Bộ thông dịch của Prisma xử lý nút `join` bằng `Promise.all` trên các nhánh con. Sau khi có products, hai nhánh chạy song song: nhánh attributes (product_attributes rồi attribute_values) và nhánh skus (product_skus rồi inventories). Mỗi query ngoài transaction đi qua pg.Pool.query nên có thể nằm trên các connection khác nhau. Chỉ có ba điều được bảo đảm:
- products luôn chạy trước tiên;
- product_attributes được gửi trước product_skus, nhưng hai câu chạy chồng lên nhau;
- attribute_values chạy sau product_attributes, và inventories chạy sau product_skus.

Thứ tự giữa attribute_values và inventories tùy độ trễ của DB. Go không cần và không nên khẳng định thứ tự tuần tự 1→5. Go chỉ cần giữ đúng tập query, ORDER BY và cách ghép kết quả.


## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Rebuild product_view trên dev: view đang 0 dòng, nên mọi shadow hay golden của detail chỉ ra 404 và '0 diff' không chứng minh được gì. Phương án: (a) chủ dự án tự gọi POST /api/v1/admin/product-view/_rebuild-all (cần cặp cookie/header CSRF) cho 50k sản phẩm hiện có; (b) làm (a), rồi thêm script seed trong repo Go tạo các ca biên: view deleted=1 và status=0, deleted=2 status=1, product đã xoá nhưng view còn sống, SKU status=0, SKU thiếu inventory, jsonb có key số nguyên hoặc value số 1.0, các cột null; (c) không đụng dev, chỉ dựng golden trên fixture viết tay. Khuyến nghị (b): dev hiện đồng nhất tuyệt đối (không tie, không status 0), nên shadow sẽ không bắt được lỗi ở các ca biên.
- Đặt module cho detail (và cho /products ở 1c, cùng controller): (A) catalog/product đọc chéo product_view bằng SQL có header cross-read, thêm readers trong ownership.yaml, không cần allowlist; (B) tạo module catalog/productview export một API đọc, product import nó, cần thêm cạnh allowlist {catalog/product → catalog/productview}. (B) giống cấu trúc Nest 1:1 và dùng chung được DTO 25 key với search (DAG đã có search → catalog/productview). Khuyến nghị (A): ít nghi lễ hơn, đúng tinh thần ADR-004 'đọc chéo bằng SQL', và DTO 25 key vẫn dùng chung được trong module product cho 1c.
- Mở rộng volatile cho detail: spec §11 chỉ ghi viewedAt, updatedAt, totalStock. Nhưng variants đọc thẳng inventories và product_skus, là hai bảng đổi mỗi lần reserve/release/confirmSold. Phương án: (a) thêm skus[*].inventory.{reservedStock,totalStock,flashSaleReserved,flashSaleSold,updatedAt} và skus[*].soldCount, cú pháp đường dẫn hỗ trợ [*]; (b) giữ đúng spec và chấp nhận diff khi có checkout song song. Khuyến nghị (a). Diff đổi thứ tự skus (do UPDATE xen giữa hai lần đọc) vẫn tính là diff thường và phải xem tay.
- Fixture cho golden detail: spec §10.1 dump nguyên bảng, nhưng tổng các bảng của detail khoảng 170 MB (--column-inserts còn lớn hơn). Máy ép 'mỗi rule shadow/go phải có golden kèm fixture' buộc phải chọn một hướng: (a) mở rộng requests.yaml cho fixture lọc theo từng bảng (ví dụ {table, where}), trích bằng psql COPY (SELECT …) sinh INSERT, vẫn cùng lượt chụp với Nest; (b) một DB nhỏ riêng cho golden. Khuyến nghị (a); đây là thay đổi định dạng của §10.1 nên cần chủ dự án duyệt.

## Rủi ro

- product_view dev rỗng: nếu cắt detail khi chưa rebuild, 100% traffic ra 404 ở cả hai phía, báo cáo đạt ngưỡng 'match ≥200, diff=0' mà không kiểm được gì của nhánh 200.
- Thứ tự skus phụ thuộc plan (Index Scan theo product_id, status, TID). Nếu Go thêm ORDER BY, sort lại trong bộ nhớ, hoặc PG đổi plan (bitmap scan khi dữ liệu lớn), thứ tự sẽ lệch. Mọi UPDATE product_skus đổi ctid nên đổi thứ tự theo thời gian; SKU status=0 đứng trước status=1. FE thêm vào giỏ SKU active đầu tiên.
- Go authn đang lệch Nest ở 2 ca Bearer ('Bearer <tok> thừa' và hai dấu cách). Detail là route Protected() đầu tiên, nên lệch này lộ ra ngay khi shadow. Sửa authn là đụng code SP0 (R-34), phải có golden đi kèm.
- Ca decode %FF và %C3%28 ở Go: chi trả param đã decode nhưng là UTF-8 hỏng. Nếu kiểm tra nằm trong handler hoặc sau guard, Go sẽ trả 401 hay ZADD rồi 500/404, trong khi Nest trả 400 trước guard. ID-002 không phủ ca này vì net/http nhận %FF.
- Unescape 2 lần: nếu Go luôn gọi PathUnescape lên chi.URLParam thì %2541 thành 'A' thay vì '%41'. Chỉ unescape khi RawPath != "".
- jsonb: passthrough bằng RawMessage khớp dữ liệu dev hiện tại, nhưng sẽ lệch khi có key dạng số nguyên hoặc số như 1.0 (DTO chỉ @IsObject). Bộ normalize theo JS phải có từ 1b, không đợi 1c như spec §12 ghi.
- Golden-fixture có JWT: token đã chụp hết hạn sau 15 phút, nên test replay phải tự ký token và SET session:{sid}. Nếu không, golden 200 và 404 sẽ ra 401 khi replay.
- Tác dụng phụ khi đăng nhập probe: mỗi lần login đẩy phiên cũ nhất của SMOKE_USER ra khỏi tập (tối đa 5 phiên), có thể vô hiệu hoá token của agent hoặc phiên khác đang dùng cùng tài khoản. Trong lượt này đã quan sát có agent khác dùng chung tài khoản và scratchpad. trafficgen cần nhiều tài khoản riêng.
- Hai lần đọc (view, rồi variants) không nằm trong transaction ở cả hai phía. Mirror đọc sau Nest nên có thể thấy product vừa bị xoá (skus [] ở một phía) hoặc view vừa rebuild; các diff này không nằm trong danh sách volatile.
- Nest ETag/304 (ID-001/ID-007) áp dụng cả cho 404 của detail (ETag W/"45-…").

---

# Mảng Đăng nhập, seed, golden cho route JWT

## Lát 1b: hạ tầng dữ liệu và traffic (login trafficgen, golden cho route JWT, product_view)

Nhãn bằng chứng: **[PROBE]** là đã chạy thật trên Nest `:8100`, Postgres hoặc Redis dev (có lệnh và output). **[CODE]** là suy từ mã nguồn, chưa chạy. `BE/` = `/home/ddevtk/code/flash-sale/backend/`, `GO/` = `/home/ddevtk/code/flash-sale-golang/`.

**Việc đã làm trong khảo sát:**
- 1 lần `POST /api/v1/auth/login` (được phép tối đa 2) bằng `SMOKE_USER_EMAIL=user_000006@flashsale.com`. Mật khẩu đọc từ `GO/.env` và không in ra.
- Khoảng 15 GET tới Nest.
- Đọc DB bằng `BEGIN READ ONLY; …; COMMIT` (helper `scratchpad/q.sh`). Đọc Redis bằng `GET/ZRANGE/TTL/SCAN/HGETALL/EXISTS`.
- Không gọi POST nào khác. Không rebuild, không seed. File token tạm đã xoá.

---

### 1. Hợp đồng `POST /api/v1/auth/login` (trafficgen cần)

#### 1.1 Request

| Mục | Giá trị | Bằng chứng |
|---|---|---|
| Decorator | `@Post('login') @Public() @CsrfExempt() @RateLimit({max:5, windowMs:60_000}) @TokenBucket({name:'login'}) @ResponseMessage('Đăng nhập thành công')` | [CODE] `BE/src/modules/auth/auth.controller.ts:60-74` |
| Body | `{"email","password"}`. `LoginDto = OmitType(RegisterDto,['name'])`. email: `@IsEmail` (msg `Email không hợp lệ`) và `@IsNotEmpty` (`Email không được để trống`). password: `@IsString`, `@MinLength(8)`, `@Matches(/^(?=.*[a-zA-Z])(?=.*\d)[A-Za-z\d@$!%*?&]{8,}$/)` (`Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số`), `@IsNotEmpty`. Key lạ bị chặn (golden `validation-key-la`) | [CODE] `dto/login.dto.ts:4`, `dto/register.dto.ts:5-22` |
| CSRF | **Không cần.** `@CsrfExempt()`, và CsrfGuard chỉ kiểm method không an toàn khi route không exempt | [CODE] `common/csrf/csrf.guard.ts:22-35`. [PROBE] login không gửi cookie hay header CSRF vẫn 201 |
| IP | `trust proxy = 1`, nên `req.ip` là phần tử **phải nhất** của XFF. `@Ip()` được ghi vào `login_attempts:ip:*` và audit | [CODE] `BE/src/main.ts:52`. [PROBE] audit ghi `{"ip": "10.99.0.6"}` đúng XFF đã gửi |
| Throttle | Hai tầng, **theo IP** (route public nên `req.user` rỗng):<br>(a) RateLimitGuard: ZSET `rate_limit:{ip}:/api/v1/auth/login`, tối đa 5 request/60s, msg 429 `Quá nhiều request. Vui lòng thử lại sau 60 giây.`<br>(b) TokenBucket `login`: `tb:login:{ip}`, capacity 5, refill 0.083/s (khoảng 1 token/12s), PEXPIRE `ceil(cap/rate*1000*2)` ≈ 120 s. 429 msg `Rate limit exceeded for 'login'. Retry after Ns.` | [CODE] `rate-limit.guard.ts:36-62`, `throttler/throttler.config.ts:39-41`, `token-bucket.lua:25-26`, `throttler.exceptions.ts:11`. [PROBE] header `X-RateLimit-Limit: 5`, `X-RateLimit-Remaining: 4`; `HGETALL tb:login:10.99.0.6` → `tokens 4`, PTTL 113651; `rate_limit:10.99.0.6:/api/v1/auth/login` ZCARD 1, TTL 54 |
| Khoá brute-force | Chỉ tăng khi **sai**:<br>`login_attempts:email:{email}` ≥5 thì khoá 15 phút (`Tài khoản bị tạm khóa do sai quá 5 lần. Vui lòng thử lại sau 15 phút.`).<br>`login_attempts:ip:{ip}` ≥20 thì khoá 1 giờ.<br>Đúng mật khẩu thì DEL cả hai key | [CODE] `auth.service.ts:74-134` |

#### 1.2 Response thành công ([PROBE] `scratchpad/login.py`, XFF `10.99.0.6`)

- **Status `201`**, không phải 200. Controller không có `@HttpCode`; Swagger ghi 200 là sai.
- Body giữ đúng thứ tự key: `{"success":true,"data":{"accessToken":"<JWT 295 ký tự>","permissions":[…22 quyền của USER…]},"msg":"Đăng nhập thành công"}`.
  - Thứ tự key cấp ngoài là `['success','data','msg']`.
  - `data` gồm `['accessToken','permissions']`.
  - **Không** có refreshToken trong body.
- `Set-Cookie` (giá trị đã che):
  - `refreshToken=<277 ký tự>; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=…; HttpOnly; SameSite=Lax`
  - `XSRF-TOKEN=<64 hex>; Max-Age=604800; Path=/; Expires=…; SameSite=Strict`
  - Không có `Secure`, vì `NODE_ENV` không phải production.
- Header khác: bộ helmet, CORS `Access-Control-Allow-Origin: http://localhost:3000`, `X-RateLimit-Limit/Remaining/Reset`, `ETag W/"2ff-…"`, `X-Correlation-ID`.
- Thời gian khoảng 68 ms (bcrypt cost 10 của seed).
- JWT header là `{"alg":"HS256","typ":"JWT"}`. Thứ tự key payload: `sub, role, sid, tokenType, iat, exp`. `tokenType:"access"`, **`exp − iat = 900` giây (15 phút)**.
  - `generateTokens` truyền cứng `expiresIn:'15m'` (`auth.service.ts:204`); env `JWT_ACCESS_EXP` mặc định cũng là `15m` (`config/env.validation.ts:36`).
  - Refresh token là `7d`, ký bằng `JWT_REFRESH_SECRET`.
- `JWT_SECRET` của `GO/.env` và `BE/.env` giống nhau: [PROBE] HMAC-SHA256 tính bằng secret của **cả hai** file đều khớp chữ ký token vừa lấy. Go verify được token Nest phát khi shadow.

#### 1.3 Tác dụng phụ của MỘT lần login ([PROBE], snapshot Redis trước và sau)

| Key hoặc bảng | Thay đổi quan sát được |
|---|---|
| `session:{sid}` (sid mới `83cb62e2-…`) | SET JSON `{"userId":…,"role":"USER","createdAt":<ms>,"lastAuthAt":<ms>,"lastSeenAt":<ms>}`, TTL 604800 (7 ngày) |
| `refresh_token:{sid}` | SET sha256 hex của refresh token, TTL 604800 |
| `user_sessions:{userId}` | ZADD sid với score ms. **Không có TTL** (TTL = -1) |
| **Phiên cũ nhất bị đá** | User đã có 5 phiên nên phiên cũ nhất `d965583d-…` bị xử lý: `session:`/`refresh_token:` bị DEL (EXISTS=0), ZREM, và `blocklist:sid:d965583d-…` được SET = `1` với TTL 900. Tối đa 5 phiên mỗi user (`auth.service.ts:234-245`) |
| `tb:login:{ip}` | HMSET tokens/updated, PTTL khoảng 120 s |
| `rate_limit:{ip}:/api/v1/auth/login` | ZADD, TTL 61 |
| `login_attempts:*` | DEL (không có key nào) |
| **Postgres** `platform.audit_logs` | **INSERT** `action=user.login.success, entity_type=User, new_value={"ip":"10.99.0.6"}` (fire-and-forget, `auth.service.ts:115-121`, `core/audit/audit.service.ts:41`) |
| `perms:{role}` | Chỉ đọc (SMEMBERS). Nếu rỗng thì nạp lại từ DB (`authz.service.ts:44-54`) |

#### 1.4 Refresh ([CODE], không probe vì cấm POST)

- `POST /api/v1/auth/refresh`: `@Public @CsrfExempt @RateLimit({max:20, windowMs:60_000})` theo IP. Đọc cookie `refreshToken`; thiếu cookie thì 401 `Không có refresh token`.
- Verify bằng `JWT_REFRESH_SECRET`, rồi kiểm theo thứ tự:
  1. `session:{sid}` phải còn. Mất thì revoke và trả 401 `Phiên đăng nhập đã bị thu hồi`.
  2. `GETDEL refresh_token:{sid}` phải khớp hash. **Dùng lại refresh token cũ thì revoke cả phiên** (DEL session, blocklist 900 s) và trả 401 `Refresh token không hợp lệ`.
- Thành công: 201 `{accessToken, permissions}`, cookie refresh mới (xoay vòng), **giữ nguyên sid** (không tạo phiên mới, không đá phiên). Session TTL được đặt lại 7 ngày, `createdAt` giữ nguyên.
- Nguồn: `auth.controller.ts:76-93`, `auth.service.ts:158-197`.

#### 1.5 Tài khoản seed ([PROBE] DB, không in hash)

- `iam.users` = **50 001** dòng. Tất cả `status=1, deleted=0`. Phân bổ:
  - 49 999 khớp `^user_[0-9]{6}@flashsale\.com$` (`user_000001`…`user_049999`).
  - `admin@flashsale.com` (ADMIN).
  - 1 tài khoản lạ `probe-1789194455088@example.com` (tạo 2026-09-12, mật khẩu khác).
- `role`: USER 50 000, ADMIN 1. **Không có SELLER** dù 2 500 user sở hữu shop.
- **Mật khẩu chung:** 50 000 tài khoản seed (user_* và admin) có **đúng 1 hash bcrypt** (`count(DISTINCT password)=1`). Hash trùng từng byte (cùng salt), nên chắc chắn cùng mật khẩu. Đó là hằng số ở `BE/prisma/seeds/seed-users.ts:11`, và `seed.ts:60-61` in nó ra. `SMOKE_USER_PASSWORD` trong `GO/.env` đăng nhập được, nên dùng được cho mọi user seed.
- Chủ shop: admin và `user_000001`…`user_002499` (seed-shops lấy 2 500 user đầu, `seed-shops.ts:12`). Từ `user_002500` trở đi không có shop.
- `user_000006` (SMOKE) đang có 5 phiên, tức đã chạm trần 5.
- load-test dùng `buyer@test.com`, không có trong DB dev (`load-test/lib/config.js:23-24`).

#### 1.6 Đề xuất thiết kế trafficgen có login

1. **Tài khoản riêng:** một dải không ai dùng, ví dụ `user_049901…user_049999` (cờ `-accounts 'user_%06d@flashsale.com' -account-from 49901 -account-count 20`). Mật khẩu đọc từ env `TRAFFICGEN_PASSWORD`, mặc định lấy `SMOKE_USER_PASSWORD`; không hard-code.
2. **Mỗi người dùng ảo i** giữ XFF `ipForIndex(i)` cố định (như 1a) và tài khoản `i % count`. Login **một lần** với chính XFF đó. Như vậy mỗi IP chỉ tốn 1 lượt trong bucket login (RL 5/phút, TB cap 5), không bao giờ 429. Login có thể đi thẳng Nest (`-nest`) hoặc qua proxy (rule `*`→nest, không mirror).
3. Parse `data.accessToken`, cookie `refreshToken`, cookie `XSRF-TOKEN`. Decode (không verify) payload JWT để lấy `sub` (cho khoá nhịp) và `exp`.
4. **Refresh:** access TTL 900 s. Phiên runbook (300 request @2 rps = 150 s) không cần refresh. Với phiên dài hơn khoảng 13 phút thì refresh khi `now > exp−120 s` qua `POST /auth/refresh` (chỉ gửi cookie). Refresh **tuần tự theo tài khoản** (khoá mutex), lưu cookie refresh mới ngay, vì dùng lại token cũ sẽ tự revoke phiên. 401 khi refresh thì login lại.
5. **Kết thúc:** `POST /auth/logout` với Bearer + `Cookie: XSRF-TOKEN=v` + header `X-XSRF-TOKEN: v` (như `capture_session_revoked` trong `scripts/capture-golden.sh:279-289`). Logout DEL `session:`/`refresh_token:`, ZREM, và chỉ để lại `blocklist:sid:*` (TTL còn lại ≤ 900 s) cùng dòng audit.
6. **Khoá nhịp:** biến thể JWT phải dùng subject = `sub` của token, biến thể public dùng subject = IP. [PROBE] `/products/:id/images` gửi kèm token hợp lệ vẫn ZADD `rate_limit:10.99.0.7:…`, tức subject là IP; detail với token ZADD `rate_limit:{userId}:{path}`. Hai khoá đều giữ path thô, gồm hoa/thường và dấu `/` cuối ([PROBE]: có 2 key riêng `…/387` và `…/387/`; HEAD dùng chung key với GET). `rateKey` của `scheduler.go:40` cần thêm trường subject.
7. Login 401 thì **dừng ngay**, để không kích khoá `login_attempts` (5 lần/email khoá 15 phút; 20 lần/IP khoá 1 giờ).
8. Nguồn id/slug: file `-ids-file` sinh bằng `psql` chỉ đọc (`SELECT id, slug FROM catalog.product_view …`). trafficgen vẫn chỉ dùng stdlib. Biến thể gợi ý: UUID thường và UUID viết hoa (Nest 200 vì regex `/i` và PG `uuid_in` nhận chữ hoa), slug, slug viết hoa (404), id rác, UUID không tồn tại, dấu `/` cuối, HEAD.

---

### 2. Golden cho route JWT (`GET /products/:idOrSlug`)

#### 2.1 Hành vi Nest của authn trên route detail ([PROBE] `scratchpad/probe2.py`)

Token tự ký bằng `JWT_SECRET` dev. Mọi 401 đều **không** ZADD: không có key `rate_limit:*10.99.0.8*` nào.

| Authorization | Status | msg |
|---|---|---|
| (thiếu) | 401 | `Token không tồn tại` (golden `products-detail-401-no-token` đã có) |
| token hết hạn | 401 | `Token không hợp lệ` |
| `tokenType:"refresh"` | 401 | `Token không hợp lệ` |
| sid hợp lệ nhưng không có `session:{sid}` | 401 | `Phiên đăng nhập đã bị thu hồi` |
| `bearer <tok>` (b thường) | 401 | `Token không tồn tại` |
| `Bearer  <tok>` (2 dấu cách), `Bearer`, `Bearer ` | 401 | `Token không tồn tại` |
| **`Bearer <tok hợp lệ> extra`** | **404** | `Không tìm thấy sản phẩm`, tức **Nest chấp nhận token** vì `split(' ')[1]` |
| token hợp lệ, view rỗng (UUID, slug, UUID hoa, dấu `/` cuối) | 404 | `Không tìm thấy sản phẩm` |
| HEAD, token hợp lệ | 404 | thân rỗng, `Content-Type: application/json; charset=utf-8` |

**Lệch Go [CODE]:**
- `GO/internal/platform/authn/jwt.go:225-231` dùng `strings.CutPrefix(h,"Bearer ")`. Kết quả:
  - `Bearer <tok> extra` ra 401 `Token không hợp lệ`, trong khi Nest ra 200/404.
  - `Bearer  <tok>` (2 dấu cách) ra 401 `Token không hợp lệ`, trong khi Nest ra `Token không tồn tại`.
- Detail là route JWT đầu tiên được cắt, nên 1b phải port đúng `split(' ')` (lấy phần tử `[1]`, rỗng thì coi là "không tồn tại") hoặc đăng ký sai khác. Đề xuất port, kèm golden `auth: access-extra-part`.
- Go còn đòi `sub != ""` (`jwt.go:216`), Nest thì không. Token do Nest phát luôn có `sub`, nên không lệch trên thực tế.

#### 2.2 Vì sao không replay token thật trên CI

- CI dùng `JWT_SECRET: ci-secret` (`GO/.github/workflows/ci.yml:117`), còn token chụp được ký bằng secret dev.
- `session:{sid}` không tồn tại trong Redis CI.
- Token hết hạn sau 15 phút.
- Hơn nữa `write_record` ghi nguyên `request` (gồm `headers`) vào golden (`scripts/capture-golden.sh:194-203`). Nếu đặt `Authorization` vào `headers`, token thật sẽ vào git.

#### 2.3 Cơ chế đề xuất (cụ thể)

**`test/golden/requests.yaml`: thêm 2 trường.** Phải thêm cả vào `golden.Request` vì file đọc strict `KnownFields`.
- `auth: access`: request cần access token hợp lệ.
  - Capture: login thật **một lần mỗi lượt**. Tài khoản lấy từ `SMOKE_USER_*` trong `.env`, bỏ hằng hard-code ở `capture-golden.sh:139-140`. Gắn `Authorization` **chỉ lúc gửi**. Golden ghi `request.auth: "access"`, `request.headers` không có Authorization. Cuối lượt gọi logout để không để lại phiên.
  - Có thể thêm `auth: no-session` / `auth: expired` / `auth: access-extra-part` nếu muốn golden 401 riêng cho route detail. Capture tự ký bằng `JWT_SECRET` đọc từ `.env`; replay tự ký bằng `cfg.JWTSecret`.
- `fixtureWhere: {<bảng>: "<điều kiện SQL>"}`: dump **tập con**. Lý do:
  - Bảng lớn: `product_skus` 61 MB, `inventories` 36 MB, `products` 34 MB, `attribute_values` 28 MB, `product_images` 21 MB ([PROBE] `pg_relation_size`).
  - Fixture tree hiện có 6 file, mỗi file khoảng 6 KB.
  - `pg_dump` không lọc được theo dòng.

**`scripts/dump-fixture.sh`:**
- Bảng có `fixtureWhere` thì dùng psql chỉ đọc sinh
  `INSERT INTO t (<cột không generated>) SELECT <cột> FROM json_populate_recordset(NULL::t, '<json_agg(t ORDER BY ctid)>');`.
  - Loại cột generated: [PROBE] catalog chỉ có `product_view.search_vector`.
  - Giữ `ORDER BY ctid` để thứ tự vật lý giống pg_dump.
  - Bọc bằng `SET session_replication_role = replica; … RESET session_replication_role;`, tương đương `--disable-triggers`, vì tập con thiếu dòng cha (FK tới shops, categories).
  - [PROBE] câu sinh INSERT chạy được trên `product_skus` và giữ `numeric(19,4)` (`2376120.0000`) lẫn jsonb tiếng Việt.
- Bảng không có `fixtureWhere` thì dùng `pg_dump` như hiện nay.

**Bảng fixture theo route:**

| Route | Bảng |
|---|---|
| breadcrumb, descendants | `catalog.categories` + `catalog.category_closures` (18 và 40 dòng, dump cả bảng) |
| `shops/:id` | `catalog.shops WHERE id=…` |
| images | `catalog.products WHERE id=…` + `catalog.product_images WHERE product_id=…` (route gọi `ensureProductExists` với `deleted:0`) |
| detail | `product_view WHERE id=…` (hoặc `slug=…`), `products WHERE id=…`, `product_attributes WHERE product_id=…`, `attribute_values WHERE attribute_id IN (SELECT id FROM catalog.product_attributes WHERE product_id=…)`, `product_skus WHERE product_id=…`, `inventories WHERE sku_id IN (SELECT id FROM catalog.product_skus WHERE product_id=…)` (theo `product.repository.ts:188-200`, `product-view.repository.ts:68-76`) |

**`cmd/api/golden_fixture_test.go`: khi `rec.Request.Auth=="access"`:**
1. `sub` = UUID v7 ngẫu nhiên; `sid` = `"go-golden-sid-"+rand` (không bao giờ trùng sid thật).
2. `SET session:{sid}` bằng JSON giống Nest (`{"userId":sub,"role":"USER","createdAt":…,"lastAuthAt":…,"lastSeenAt":…}`), EX 5 phút.
3. Ký HS256 `{sub, role:"USER", sid, tokenType:"access", iat, exp=iat+900}` bằng `d.Cfg.JWTSecret`, rồi đặt `Authorization: Bearer …`.
4. `t.Cleanup`: DEL `session:{sid}` và `rate_limit:{sub}:{EscapedPath}`. Lưu ý `ipRieng` chỉ dọn key theo IP, còn route Protected dùng subject là userId (`guard.go:33-41`).
5. Body detail không phụ thuộc user, nên so thẳng bằng `proxy.JSONDiffer` như tree.

**Gom helper:** tách `mintAccessToken` (`test/integration/authn_session_test.go:32-48`) sang package dùng chung `test/testauth`, gồm `MintAccess(secret, sub, sid, ttl)` và `SeedSession(ctx, rdb, sid, sub, role)`. Cùng mẫu với `test/testdb`, không phải `_test.go`. Test integration dùng lại package này.

**Chốt máy mới** (chạy cả ở `-short`, trong `TestGoldenFixture_KhopRequestsYAMLVaFile`):
- `auth` ∈ {"", "access", …} đã khai.
- Không golden nào có `request.headers.Authorization` khớp `^Bearer eyJ` (chặn rò token thật).
- Mục có `auth` thì không được `special`.

**Golden 200 chụp từ Nest bằng token thật:** so được, vì authn chỉ quyết 401/qua và body 200 không chứa gì của user. CI thay token thật bằng token tự ký có phiên thật trong Redis CI. Điều kiện tiên quyết là `product_view` có dữ liệu (mục 3).

---

### 3. `product_view` và dữ liệu đa dạng

#### 3.1 Hiện trạng DB dev ([PROBE] một câu `UNION ALL` read-only)

| Chỉ số | Giá trị |
|---|---|
| `catalog.product_view` | **0** dòng |
| products | 50 000. `deleted<>0`: 0; `status<>1`: 0; `description NULL`: 0; `avg_rating NULL`: **50 000**; `category_id NULL`: 0; không SKU: 0; không ảnh: 0 |
| product_skus | 377 404 (status≠1: 0), inventories 377 404 |
| product_images | 150 000 (`alt NULL`: 0) |
| product_attributes / attribute_values | 124 942 / 374 860 |
| product_reviews | 0 |
| shops | 2 500. `logo_url NULL`: 2 500; `description NULL`: 0; `deleted<>0`: 0; `status<>1`: 0 |
| categories | 18 (`icon_url NULL`: 18; inactive: 0); closures 40 |

Như vậy hiện **không có** ca nào sau đây: logoUrl khác null, description null, avgRating khác null, minPrice null, sản phẩm đã xoá hoặc không active, sản phẩm không ảnh, shop status≠1, category có icon hoặc inactive.

[PROBE] Với token thật, `GET /products/<uuid thật>`, slug và UUID viết hoa đều ra **404** `Không tìm thấy sản phẩm`, vì view rỗng. `GET /products/<id>/images` ra 200 kèm 3 ảnh (`url` picsum, `alt:"Product image 1"`).

#### 3.2 Quy trình rebuild ([CODE], không gọi)

- **Endpoint:**
  - `POST /api/v1/admin/product-view/_rebuild-all`, body `{"batchSize"?: number}` (mặc định 200). Body không có DTO class nên ValidationPipe không kiểm.
  - `POST /api/v1/admin/product-view/:id/rebuild` (`ParseUUIDPipe`).
  - `version:'1'` trên controller không có tác dụng (không `enableVersioning`).
  - Nguồn: `product-view/controllers/product-view-admin.controller.ts:8-26`.
- **Guard:**
  - JwtAuthGuard toàn cục (route không `@Public`).
  - `PoliciesGuard` + `@RequirePermissions('product-view:rebuild')`: [PROBE] `iam.role_permissions` chỉ gán quyền này cho **ADMIN**. Chỉ có `admin@flashsale.com`, cùng mật khẩu seed; admin hiện có 2 phiên.
  - **CsrfGuard** toàn cục (`csrf.module.ts:8`), POST không exempt: cần cookie `XSRF-TOKEN` và header `x-xsrf-token` **bằng nhau, khác rỗng**. Là double-submit không trạng thái, giá trị bất kỳ đều qua (`csrf.service.ts:29-37`); login cũng cấp sẵn cookie. Thiếu thì 403 `CSRF token invalid or missing`.
  - RateLimit mặc định 100/phút theo (adminId, path).
  - Script `BE/scripts/smoke/pv-s2-rebuild.sh:14-15` không gửi CSRF nên đã lỗi thời.
- **Response dự kiến** (không `@ResponseMessage`, POST không `@HttpCode`):
  - all: `201 {"success":true,"data":{"rebuilt":N,"failed":M},"msg":"Thao tác thành công"}`
  - theo id: `{"ok":true,"productId":…}`
- **Tác dụng phụ:**
  - UPSERT từng product `deleted=0`, **mỗi dòng một câu** (50 000 câu, `product-view.service.ts:63-97`).
  - `viewed_at=NOW()`, `updated_at` chép từ products.
  - **Không phát outbox**, nên ES không đồng bộ; cần `POST /admin/search/reindex` riêng, mà ES dev đang tắt.
  - Chạy đồng bộ trong một HTTP request. Đo SELECT một sản phẩm [PROBE]: plan khoảng 3 ms + exec 0.5–1.8 ms; 500 sản phẩm hết 204 ms. Kèm INSERT và bảo trì 11 index (3 GIN), **ước lượng vài phút** cho 50k (suy luận).
  - FE `/products` và FTS `/search` bắt đầu có dữ liệu.
  - Login admin kéo theo tác dụng phụ ở §1.3 (phiên admin, audit).
  - Product `deleted=1` **không bao giờ** được rebuild tạo view (`WHERE p.deleted=0`). `view.deleted=1` chỉ xuất hiện khi soft-delete một product **đã có** view (`markDeleted`, `product-view.service.ts:137-148`).
- **Cách khác, không khuyến nghị:** `BE/scripts/backfill-product-view.ts` dựng **toàn bộ AppModule**. Khi đó `onModuleInit` đồng bộ lại `perms:*`, consumer RabbitMQ tranh message với Nest đang chạy, v.v.

#### 3.3 Seed Nest tạo gì ([CODE])

`seed.ts:15-26` gồm các bước: cleanup, users, shops, categories, products, SKU + inventory, images, campaigns, carts, orders. **Không** dựng `product_view`, **không** có review.
- Shop: có description, không logo (`seed-shops.ts:24-28`).
- Product: luôn có description, category lá active, `avg_rating` null (`seed-products.ts:37-51`).
- SKU: 2–3 attribute, tối đa 8 SKU, status 1, `is_flash_sale` 10% ở inventory (`seed-skus.ts`).
- Mỗi product đúng 3 ảnh picsum, `position` 0 là main (`seed-product-images.ts`).

#### 3.4 Đề xuất dữ liệu đa dạng, đụng dev ít nhất

- **Khối lượng:** rebuild **toàn bộ** qua `_rebuild-all`. Đây là trạng thái chuẩn "seed rồi rebuild" mà khảo sát §4 mô tả, và lát 1c `/products` cũng cần. Chủ dự án tự chạy, vì agent bị cấm POST.
- **Đa dạng:** một script SQL **chỉ thêm dòng, idempotent** trong repo Go (ví dụ `scripts/dev-seed-sp1b.sql`), id cố định trong một namespace. Chọn version 7 và variant 8 để qua cả `IsUUID('all')` của 1c, ví dụ `5b1b0000-0000-7000-8000-0000000000NN`. Không sửa dòng seed nào. Dọn bằng `DELETE … WHERE id::text LIKE '5b1b0000-%'`. Các ca:
  - **Shop:** S1 có `logo_url` và `description NULL`; S2 `status=0` (ra 404 `Shop không tồn tại hoặc đã ngừng hoạt động`, `shop.repository.ts:30-34`); S3 `deleted=1, status=1` (vẫn 200 vì hợp đồng không lọc deleted). Owner là user seed chưa có shop, ví dụ `user_049990`, vì có unique owner.
  - **Product thuộc S1:**
    - P1: description NULL, `avg_rating=4.50`, `review_count=2`.
    - P2: **không SKU**, nên `minPrice/maxPrice NULL`, `attributes`/`skus` rỗng.
    - P3: không ảnh (thumbnail NULL, images `[]`).
    - P4: `status=0` (detail 404; images **200**, vì chỉ kiểm deleted).
    - P5: `deleted=1` (images 404; detail 404).
    - P6: có SKU `status=0` lẫn status 1, và SKU không có inventory (`inventory:null`).
    - P7: `category_id NULL` (`category_path []`).
  - **Tuỳ chọn category:** thêm một nhánh có `icon_url` và một category `is_active=false`, kèm closure đúng.
  - Sau đó rebuild từng id qua Nest `POST /admin/product-view/:id/rebuild` để view do **SQL của Nest** tính. Riêng view `deleted=1`: rebuild P5 khi còn `deleted=0`, rồi soft-delete qua Nest (cần recent-auth + CSRF + ownership) hoặc `UPDATE product_view SET deleted=1` (đúng việc `markDeleted` làm).
- **Phương án khác:**
  - (B) đi hoàn toàn qua API Nest (POST `/products`, `skus: []`, không description; ảnh qua upload), tác dụng phụ lớn: outbox, MQ, ES DLQ, MinIO.
  - (C) clone DB và chạy Nest thứ hai ở cổng khác: không đụng dev nhưng nặng về vận hành.

---

### 4. Đề xuất Go (tóm tắt việc cho plan 1b)

1. `test/shadow/trafficgen`:
   - `auth.go`: login, refresh, logout, cookie jar theo tài khoản, decode `sub/exp`.
   - `Variant.Auth bool`; `rateKey{subject,path}`.
   - Cờ `-nest`, `-accounts`, `-account-from`, `-account-count`, `-ids-file`; mật khẩu lấy từ env.
   - Unit test: không vượt nhịp (subject, path); login mỗi IP không quá 5/phút; refresh tuần tự.
2. `test/golden`: thêm trường `Auth`, `FixtureWhere`; chốt máy chống rò token.
3. `scripts/dump-fixture.sh`: chế độ tập con bằng `json_populate_recordset` + `session_replication_role`.
4. `scripts/capture-golden.sh`: login 1 lần mỗi lượt từ `.env`, gắn Bearer lúc gửi, logout cuối lượt; bỏ mật khẩu hard-code.
5. `test/testauth` (MintAccess, SeedSession); `golden_fixture_test.go` ký token và seed phiên cho mục `auth`.
6. `internal/platform/authn/jwt.go` `bearerToken`: port `split(' ')` của Nest, kèm golden `Bearer <tok> extra` và `Bearer  <tok>`.
7. Runbook 1b: chủ dự án chạy rebuild (và seed đa dạng nếu duyệt) **trước** khi chụp golden; ghi lại số dòng `product_view` vào `cutover-log`.

## Kết quả phản biện (Đăng nhập, seed, golden cho route JWT)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | POST /api/v1/auth/login trả 201 (không phải 200), body {success,data:{accessToken,permissions},msg:'Đăng nhập thành công'}; refreshToken chỉ ở cookie HttpOnly Path=/api/v1/auth/refresh Max-Age=604800; XSRF-TOKEN cookie Path=/ SameSite=Strict; không cần CSRF khi login | có | đứng vững |
| C2 | Access token HS256, payload {sub,role,sid,tokenType:'access',iat,exp}, exp-iat=900s (15 phút); refresh 7d | có | đứng vững |
| C3 | Login throttle theo IP (XFF phải nhất): RateLimit 5/60s trên rate_limit:{ip}:/api/v1/auth/login và TokenBucket login cap 5, refill 0.083/s trên tb:login:{ip}; trafficgen dùng XFF riêng mỗi tài khoản thì không 429 | có | đứng vững |
| C4 | Mỗi login tạo session:{sid} và refresh_token:{sid} (TTL 604800), ZADD user_sessions:{uid} (không TTL), INSERT platform.audit_logs user.login.success; user đã có 5 phiên thì phiên cũ nhất bị DEL và blocklist:sid:{old} EX 900 | có | đứng vững |
| C5 | DB dev có 50 001 user; 49 999 user_000001…user_049999 + admin@flashsale.com dùng CHUNG một hash bcrypt (cùng mật khẩu seed); thêm 1 tài khoản probe-…@example.com khác mật khẩu | có | đứng vững |
| C6 | catalog.product_view đang có 0 dòng, nên detail trả 404 'Không tìm thấy sản phẩm' với mọi UUID/slug kể cả khi có token hợp lệ | có | đứng vững |
| C7 | Dữ liệu dev thiếu mọi ca đa dạng: avg_rating NULL ở cả 50 000 product; không product nào có description NULL, deleted, status≠1, thiếu SKU hay thiếu ảnh; 2 500/2 500 shop có logo_url NULL, description khác NULL, status 1, deleted 0; 18 category đều icon NULL và active; 0 review | có | đứng vững |
| C8 | Rebuild product_view: POST /api/v1/admin/product-view/_rebuild-all (hoặc /:id/rebuild) cần access token ADMIN (quyền product-view:rebuild chỉ ADMIN có), cặp cookie XSRF-TOKEN và header x-xsrf-token bằng nhau khác rỗng (giá trị bất kỳ), trả 201 {rebuilt,failed}; không phát outbox; chỉ rebuild product deleted=0 | không | **BÁC** — xem bản sửa |

**Bản sửa C8:** The core of C8 holds (ADMIN-only permission, CSRF cookie/header pair, 201, no outbox). Three parts are wrong or missing.

Corrected: POST /api/v1/admin/product-view/_rebuild-all and POST /api/v1/admin/product-view/:id/rebuild both need:
(1) Header `Authorization: Bearer <access token>`. The JWT must have tokenType='access' and a sid. Redis `session:{sid}` must exist and `blocklist:sid:{sid}` must not. The role is read from the JWT payload, not from the DB. Only the ADMIN role has 'product-view:rebuild'. The permission check reads Redis set `perms:ADMIN`; on a cache miss it loads from iam.role_permissions, with hierarchy ADMIN > SELLER > USER.
(2) Cookie `XSRF-TOKEN` and header `x-xsrf-token` that are equal, the same length and not empty. Any value works.

Both return HTTP 201, because there is no @HttpCode. The body is always wrapped by the global TransformInterceptor, so it is not a bare {rebuilt,failed}:
- _rebuild-all returns `{"success":true,"data":{"rebuilt":N,"failed":M},"msg":"Thao tác thành công"}`. The request body can carry `batchSize` (default 200).
- :id/rebuild returns `{"success":true,"data":{"ok":true,"productId":"<id>"},"msg":"Thao tác thành công"}`. The id must pass ParseUUIDPipe, or the route returns 400.

Neither route writes to the outbox. They call rebuild() without a tx, using the global prisma client. The outbox event `product-view.updated` is only emitted from ProductViewConsumer.

Only products with deleted=0 are rebuilt. rebuildAll lists `WHERE deleted = 0`, and the SELECT in buildProductViewSelectSQL also has `WHERE p.deleted = 0`. So for /:id/rebuild on a deleted or nonexistent product, the INSERT…SELECT touches 0 rows, but the route still returns 201 with ok:true. It does not mark the product_view row as deleted.

Errors (from code, not probed): wrong CSRF gives 403 'CSRF token invalid or missing'. Missing permission gives 403 "Permission denied: <ROLE> lacks 'product-view:rebuild'".


## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Q1 — Rebuild product_view trên dev (hiện 0 dòng, nên detail luôn 404 và golden 200 không chụp được). Phương án: (a) chủ dự án chạy POST /api/v1/admin/product-view/_rebuild-all bằng admin kèm cặp cookie/header XSRF: ra 50 000 dòng, mất vài phút, FE /products bắt đầu có dữ liệu, ES không đồng bộ; (b) chỉ rebuild theo id cho khoảng 50–500 product: dấu chân nhỏ, nhưng 1c /products sẽ phải làm lại; (c) chạy SQL INSERT…SELECT trực tiếp: chép SQL của Nest nên có nguy cơ trôi. Khuyến nghị (a): đây là trạng thái chuẩn 'seed rồi rebuild', lát 1c cũng cần. Agent bị cấm POST nên chủ dự án là người chạy.
- Q2 — Tạo dữ liệu đa dạng (logoUrl khác null, description null, avgRating khác null, minPrice null, product deleted/inactive, không ảnh, shop status≠1/deleted, SKU không inventory). Phương án: (A) script SQL chỉ THÊM dòng, idempotent, đặt trong repo Go với id cố định namespace 5b1b0000-0000-7000-8000-…, không sửa dòng seed; sau đó rebuild từng id qua Nest; dọn được bằng DELETE theo tiền tố; (B) đi hoàn toàn qua API Nest (tạo product với skus:[], upload ảnh, soft-delete): đúng luồng nhưng kéo theo outbox, MQ, ES DLQ, MinIO, audit; (C) clone DB và chạy Nest thứ hai: không đụng dev nhưng nặng vận hành. Khuyến nghị (A). Cần anh/chị duyệt việc ghi vào DB dev và chọn người chạy.
- Q3 — Có thêm category đa dạng (icon_url khác null, is_active=false, kèm closure) không? Việc này làm đổi output GET /categories/tree, route đã cắt sang Go (Nest và Go vẫn đọc chung DB nên không lệch; golden tree có fixture riêng nên CI không vỡ). Khuyến nghị: thêm một nhánh nhỏ, rồi chụp lại golden tree cho khớp dev.
- Q4 — trafficgen dùng dải tài khoản riêng (đề xuất user_049901…user_049999, không có shop, không script nào dùng), mật khẩu đọc từ env (TRAFFICGEN_PASSWORD, mặc định SMOKE_USER_PASSWORD), logout cuối phiên. Mỗi lần login tạo 1 dòng platform.audit_logs và phiên Redis 7 ngày; không logout thì user chạm trần 5 phiên, phiên cũ nhất bị đá. Anh/chị đồng ý dải tài khoản và việc trafficgen gọi POST login/refresh/logout vào Nest không?
- Q5 — Lệch parse Bearer (probe: Nest chấp nhận 'Bearer <tok> extra', và trả 'Token không tồn tại' cho 'Bearer  <tok>'; Go trả 401 'Token không hợp lệ' cho cả hai). Chỗ sửa là internal/platform/authn của SP0, nên ảnh hưởng mọi route Protected. Phương án: port đúng split(' ') của Nest kèm golden (khuyến nghị, vì hợp đồng đóng băng), hoặc đăng ký ID-0xx. Cần anh/chị chốt vì chạm code SP0.
- Q6 — capture-golden.sh đang hard-code tài khoản và mật khẩu smoke (dòng 139-140), và login bằng user_000006 (hiện đã đủ 5 phiên). Đề xuất: đọc SMOKE_USER_* từ .env, login 1 lần mỗi lượt, logout cuối lượt (một POST ghi Redis). Anh/chị duyệt không?

## Rủi ro

- Tác dụng phụ của chính khảo sát này (đã quan sát): login lúc 09:59:51 UTC tạo session:83cb62e2-2733-4d14-a2fb-6dd4f4da4e16 và refresh_token (TTL 7 ngày), ZADD user_sessions:019ea7e7-5a6d-73e0-9dd1-5766fae854b3, ĐÁ phiên cũ nhất d965583d-… của user_000006 (DEL session/refresh, blocklist:sid EX 900), ghi tb:login:10.99.0.6 và rate_limit:10.99.0.6:/api/v1/auth/login, INSERT 1 dòng platform.audit_logs. Các GET tạo khoảng 8 key rate_limit (theo uid và theo 10.99.0.7), đều tự hết hạn sau 61 giây. Phiên mới còn nằm trong Redis tới khi hết TTL, vì agent không được logout.
- Trần 5 phiên mỗi user: login lặp lại (capture-golden, probe, trafficgen) trên cùng tài khoản sẽ đá phiên thật của người đang dùng tài khoản đó trên FE dev. user_000006 hiện đã đủ 5.
- Xoay vòng refresh token: trafficgen refresh song song trên cùng tài khoản, hoặc dùng lại cookie cũ, sẽ khiến Nest revoke phiên; mọi request sau đó 401 và thành diff giả.
- Access token chỉ sống 900 giây: phiên shadow dài hơn 15 phút mà không refresh thì toàn bộ request detail thành 401 ở cả hai bên. Differ vẫn 'match', nhưng các match đó không có ý nghĩa.
- product_view rỗng nên mọi so khớp detail là 404 == 404. Phải rebuild trước khi tính ngưỡng ≥200 match, và nên đặt điều kiện: report tách 200 với 404 cho detail.
- Rebuild toàn bộ chạy đồng bộ trong một HTTP request, ước lượng vài phút (chưa đo), giữ kết nối PgBouncer. Client cần timeout dài. Rebuild không phát outbox nên ES và view lệch nhau.
- Sau khi rebuild, view stale hoặc volatile (KS-R18): viewedAt, updatedAt, totalStock đổi theo consumer, nên cần volatile paths trong routes.yaml.
- Fixture tập con: thứ tự skus (Prisma không ORDER BY) phụ thuộc thứ tự vật lý và kế hoạch truy vấn. Dev dùng index (product_id, status) nên xếp theo status rồi TID; DB fixture nhỏ dùng seq scan nên xếp theo thứ tự chèn. Hai bên chỉ trùng khi mọi SKU cùng status (dev hiện đúng vậy). Ca P6 có status lẫn lộn có thể làm golden lệch thứ tự.
- Fixture tập con thiếu dòng cha (shops, categories) nên phải nạp với session_replication_role=replica (cần superuser; root ở dev và CI đều là superuser).
- Rò token: capture-golden.sh ghi nguyên request.headers vào golden. Nếu ai đặt Authorization thật vào requests.yaml thì token lọt vào git; cần chốt máy regex ^Bearer eyJ.
- Lệch parse Bearer Go/Nest (đã probe phía Nest) gây diff hoặc go_error trên detail nếu client gửi header dị dạng; sửa ở authn ảnh hưởng mọi route Protected của SP0.
- Seed dùng chung một mật khẩu cho 50 000 tài khoản, gồm cả ADMIN. Chấp nhận được ở dev, nhưng trafficgen hay script không được hard-code mật khẩu vào repo Go (capture-golden.sh hiện đang hard-code).
- Thêm dữ liệu đa dạng vào DB dev làm đổi kết quả route đã cắt (tree, nếu thêm category) và kết quả FE hay FTS. Reset DB bằng seed Nest (cleanup.ts) sẽ xoá dữ liệu đó, nên script phải idempotent và được ghi vào runbook.
- Một lần login cũng ghi Postgres (platform.audit_logs), nên trafficgen không hoàn toàn chỉ đọc.

---

# Mảng Nền Go: proxy, differ, bố cục

## Mảng: nền Go cho lát 1b (proxy, differ, router, guard, golden, ADR-004)

Nguồn sự thật là NestJS đang chạy ở `:8100`. Nhãn dùng trong báo cáo:
- **[PROBE]**: đã chạy thật trên Nest, trên Go 1.25.0 + chi v5.3.2, hoặc trên DB/Redis dev.
- **[CODE]**: suy ra từ đọc code.

Script probe nằm trong scratchpad `/tmp/claude-1000/-home-ddevtk-code-flash-sale-golang/c9a539f5-c977-47f4-a0b0-49431edd53b4/scratchpad/` (`probe1.py`, `probe2.py`, `login.py`, `pu.js`, `gop/`, `gop2/`, `gop3/`).

---

### 0. Tóm tắt các quyết định đề xuất

| # | Hạng mục | Đề xuất | Vào 1b? |
|---|---|---|---|
| 1 | Table so khớp path | Dùng `r.URL.EscapedPath()`. Cắt đúng **một** `/` cuối, không dùng `Trim` mọi `/`. Placeholder không khớp segment rỗng | Có |
| 1' | chi route trên path nào | `StripSlashes` (đổi tên thành `RoutePath`) **luôn** đặt `rctx.RoutePath = EscapedPath()` bỏ một `/` cuối. Nhờ vậy param chi luôn ở dạng escape | Có |
| 1'' | Decode param kiểu Express | Middleware `DecodePathParams` đặt **trước** authn và RateLimit: param rỗng thì 404 `Cannot GET …`; `PathUnescape` + kiểm UTF-8; hỏng thì 400 `Failed to decode param '<raw>'`. Gắn vào `guard.Set.Public()`/`Protected()` | Có |
| 2 | Rule nest | Chỉ **một** rule bắt buộc: `GET /api/v1/shops/me → nest` đứng trước `{id}`. Literal của rule **mode nest** so không phân biệt hoa thường | Có |
| 3 | `unordered`/`volatile` | Schema YAML cạnh rule. Đường JSON có `[*]`. Multiset theo nhóm `by`. `volatile` chỉ áp cho lệch **giá trị lá cùng kiểu**. `Rule` mang `*CompareSpec` để vẫn so sánh được bằng `==` | Có |
| 4 | Key rate limit | **Giữ `EscapedPath()`, không đổi code.** Đóng ruling hoãn từ 1a, vì sau shadowproxy thì Nest cũng nhận dạng EscapedPath (đã probe) | Có (đóng ruling, thêm test khoá) |
| 5 | router_test + chốt golden | Thêm 4 mục `publicRoutes`; detail đi qua `Protected`; thêm trường `auth: smoke` trong requests.yaml; replay tự ký token; fixture **lọc theo WHERE** | Có |
| 6 | ADR-004 | Thêm `catalog/shop`, `catalog/productimage`, `catalog/product`, `catalog/productview`; allowlist `catalog/product → catalog/productview` | Có |
| 7a | Log lỗi khi 500 | Slot lỗi trong ctx, AccessLog ghi `error` khi status ≥ 500 | Có |
| 7b | Go đứt giữa thân bị gắn nhãn `diff` thay vì `go_error` | Transport của mirror bọc Body để ghi lỗi đọc | Có (nhỏ) |
| 7c | Nest đứt giữa thân thì mất dòng differ | `recover(http.ErrAbortHandler)` trong `serveShadow` → `skip_nest_error` → panic lại | Có (nhỏ) hoặc hoãn |
| 7d | Chặn `*` ở mode shadow/go ngay lúc Reload | Validate trong `parseRules` | Có (1 dòng) |
| 7e | Timeout Redis (liveness) | Để sau, trước khi cắt `/health/*` hoặc trước khi probe k8s trỏ vào Go | Không |

---

### 1. Table so khớp trên `EscapedPath` (KS-R7)

#### 1.1 Express so route như thế nào [PROBE + CODE]

- **Path đem so là pathname thô, không decode.**
  - `router@2.2.0/index.js:224` gọi `getPathname(req)` = `parseurl(req).pathname` (`index.js:478-484`).
  - `parseurl@1.3.3` `fastparse` chỉ cắt ở `?`. Gặp `#`, khoảng trắng, `\t\n\f\r`, `0xa0` hoặc `0xfeff` thì chuyển sang `url.parse`.
  - Probe `node pu.js`:
    - `/api/v1/shops/a%2Fb?x=1` → pathname `/api/v1/shops/a%2Fb`;
    - `/api/v1/shops/a#b?c` → `/api/v1/shops/a`;
    - absolute-form `http://h/api/v1/shops/{a}|b` → `/api/v1/shops/%7Ba%7D%7Cb` (`url.parse` tự escape).
- **Tuỳ chọn so khớp.** path-to-regexp@8.4.2 được gọi với `sensitive:false` (Express không bật `case sensitive routing`, `express application.js:75-76`), `trailing: !strict` (`layer.js:86-90`), và `loosen` bỏ các `/` cuối của **mẫu** (`layer.js:239-248`).
  - `:id` là `[^/]+`: `a%2Fb` là **một** segment.
  - Segment rỗng **không** khớp: `/shops/` và `/shops//` đều `false` (probe `pu.js`).
  - Đúng một `/` cuối được chấp nhận; `x//` không khớp.
- **Param được decode bằng `decodeURIComponent`** (`layer.js:72` → `decodeParam`, `layer.js:219-233`). `URIError` bị bắt và thành status 400 với message `Failed to decode param '<val>'`.

Probe Nest thật (`probe1.py`; XFF `10.77.3.x`; TTL của key rate limit là 61s):

| Request | Nest | Key rate limit được tạo |
|---|---|---|
| `GET /api/v1/shops/%FF` | 400 `{"success":false,"data":null,"msg":"Failed to decode param '%FF'"}` | **không** |
| `GET /api/v1/shops/%C0%80` | 400 `…"Failed to decode param '%C0%80'"}` | không |
| `GET /api/v1/products/%FF` (route JWT, **không token**) | **400**, không phải 401 | không |
| `GET /api/v1/products/%FF/images` | 400 | không |
| `GET /api/v1/shops/a%2Fb` | 500 `Internal server error` | `rate_limit:10.77.3.2:/api/v1/shops/a%2Fb` |
| `GET /api/v1/shops/%3019ea7e7-…` (ký tự đầu được escape) | **200**, cùng thân với id thường ⇒ param **có decode** | `…:/api/v1/shops/%3019ea7e7-…` (key theo path thô) |
| `GET /api/v1/shops/<id>/` | 200 | key riêng `…/<id>/` |
| `HEAD /api/v1/shops/<id>` | 200, `Content-Length: 364`, thân rỗng | — |
| `GET /api/v1/categories//breadcrumb` | 404 `…"Cannot GET /api/v1/categories//breadcrumb"}` | không |
| `GET /api/v1/products//images` | 404 `…"Cannot GET /api/v1/products//images"}` | không |
| `GET /api/v1/shops/ME` | **401** `Token không tồn tại` (khớp `@Get('me')`, không phân biệt hoa thường) | không |
| `GET /api/v1/shops/%6De` | 500 (khớp trên path thô, rơi vào `:id`, param decode ra `me`) | `…:/api/v1/shops/%6De` |
| `GET /api/v1/categories/tree/breadcrumb` | 500 (`tree` bị coi là `:id`) | có |
| `GET /api/v1/categories/<UUID HOA>/breadcrumb` | 200 | có |
| `GET /api/v1/shops/%7Ba%7D` | 500 | có |

Kết luận:
- Lỗi decode và 404 do param rỗng xảy ra **trước** mọi guard: không 401, không ZADD.
- Key rate limit dùng pathname thô.

#### 1.2 Go net/http và chi [PROBE `gop/`, Go 1.25.0, chi v5.3.2]

**Các trường path của net/http** (qua server thật):

| Request-target | `Path` | `RawPath` | `EscapedPath()` |
|---|---|---|---|
| `/api/v1/shops/a%2Fb?x=1` | `/api/v1/shops/a/b` | `/api/v1/shops/a%2Fb` | `/api/v1/shops/a%2Fb` |
| `/api/v1/shops/%41bc` | `/api/v1/shops/Abc` | `/api/v1/shops/%41bc` | `/api/v1/shops/%41bc` |
| `/api/v1/shops/{a}` | `/api/v1/shops/{a}` | `/api/v1/shops/{a}` | `/api/v1/shops/%7Ba%7D` |
| `/api/v1/shops/é` (byte UTF-8 thô) | — | thô | `/api/v1/shops/%C3%A9` |
| `/api/v1/shops/%FF` | `/api/v1/shops/\xff` | `""` | `/api/v1/shops/%FF` |
| `/api/v1/shops/a#b?c` | `/api/v1/shops/a#b` | thô | `/api/v1/shops/a%23b` |
| `http://h:1/api/v1/shops/a%2Fb?q=1` | `/api/v1/shops/a/b` | `/api/v1/shops/a%2Fb` | `/api/v1/shops/a%2Fb` |
| `/api/v1/shops/%zz` | net/http trả 400 `400 Bad Request` (ID-002) | | |

**Hành vi so route của chi:**
- **Có backtrack.** `/api/v1/categories/tree/breadcrumb` khớp `{id}/breadcrumb` với `id=tree`, giống Nest.
- **chi KHỚP param rỗng khi param nằm giữa path.** `/api/v1/categories//breadcrumb` → handler breadcrumb với `id=""`. Nest trả 404. ⇒ phải chặn ở Go.
  - Param rỗng ở **cuối** path (`/api/v1/shops/`) thì chi trả 404.
- Hai route cùng vị trí param nhưng khác tên (`/products/{idOrSlug}`, `/products/{productId}/images`) cùng tồn tại được, không panic, route đúng.
- `/api/v1/products/skus/search` → 404 trong chi (Go không có route này). Route này thuộc SP5 và vẫn đi nest.

**Bẫy decode hai lần** (probe `gop/main.go`):
- Khi `RawPath == ""`, chi route trên `Path` đã decode, nên param đã decode sẵn.
  - `/api/v1/shops/%2541`: `RawPath=""`, chi param = `%41`. Nếu gọi `PathUnescape` lần nữa thì ra `A`, trong khi Nest ra `%41`.
- Khi `RawPath != ""`, param ở dạng thô (`%41bc`).
- Đặt `rctx.RoutePath = EscapedPath()` thì mọi trường hợp thống nhất:

| path | param thô | sau `PathUnescape` |
|---|---|---|
| `%2541` | `%2541` | `%41` ✓ |
| `%FF` | `%FF` | `\xff` → UTF-8 hỏng → 400 `Failed to decode param '%FF'` ✓ (đúng chuỗi của Nest) |
| `{a}` | `%7Ba%7D` | `{a}` ✓ |
| `a%2Fb/` | `a%2Fb` | `a/b` ✓ |

- `/api/v1/health/%6Cive` vẫn 404 và `/api/v1/health/live/` vẫn 200, nên test SP0/1a (`TestRouter_GachCheoCuoi_SoTrenPathTho`) giữ nguyên kết quả.

#### 1.3 Sau shadowproxy, Nest nhận path ở dạng nào [PROBE `gop2/`, `gop3/`]

Một ReverseProxy dựng giống `newReverseProxy` (`Rewrite` + `SetURL`, giữ `RawQuery`) forward request-line xuống upstream bằng `URL.RequestURI()` = **`EscapedPath()` + `?` + RawQuery**:
- `{a}` → upstream nhận `/api/v1/shops/%7Ba%7D`;
- `a|b` → `a%7Cb`;
- `é` → `%C3%A9`;
- `a#b?c` → `/api/v1/shops/a%23b?c`;
- absolute-form `http://h/api/v1/shops/{a}?q` → `/api/v1/shops/%7Ba%7D?q`;
- `%7e`, `a;b`, `%FF`, `a%2Fb/` giữ nguyên.

Probe Nest thật qua proxy Go (`gop3/`), key Redis sinh ra:
- `rate_limit:10.77.3.61:/api/v1/shops/%7Ba%7D`
- `rate_limit:10.77.3.62:/api/v1/shops/a%7Cb`

⇒ Trong topology thật (ingress → shadowproxy → Nest/Go), `req.path` của Nest **bằng** `EscapedPath()` của request vào proxy. Go, ở mode go hay mirror, cũng nhận đúng chuỗi đó.

#### 1.4 Thiết kế

**Proxy (`internal/proxy/routes.go`):**
- `ServeHTTP` gọi `p.table.Match(r.Method, r.URL.EscapedPath())`. Doc comment của `Match` ghi rõ "path phải ở dạng escape". Luật 9: không import platform, nên helper viết tại chỗ.
- Tách path request:
  - bắt buộc bắt đầu bằng đúng `/`;
  - bỏ đúng **một** `/` cuối;
  - `strings.Split(…, "/")`;
  - có segment rỗng thì không khớp rule nào, trả `ModeNest`;
  - placeholder `{x}` chỉ khớp segment **khác rỗng**.
- Pattern của rule vẫn chuẩn hoá bằng `Trim`, để rule cũ như `"POST /api/v1/cart/"` không đổi nghĩa.
- Literal so **phân biệt hoa thường** với rule shadow/go, và **`strings.EqualFold` (ASCII)** với rule mode nest. Lý do ở §2.
- `ruleThieuGoldenFixture` (`cmd/api/golden_fixture_test.go`) đổi `u.Path` thành `u.EscapedPath()`, để cùng một định nghĩa với proxy.

**Tác động lên rule hiện có (`GET /api/v1/categories/tree → go`):**
- `/api/v1/categories/tre%65` và `/api/v1/categories%2Ftree`:
  - hiện đi Go (so trên `Path` đã decode), rồi chi 404;
  - sau khi sửa: đi Nest, Nest cũng 404;
  - ⇒ response client không đổi.
- `//api/v1/categories/tree` và `/api/v1/categories/tree//`: hiện đi Go (404); sau khi sửa đi Nest (404). Không đổi.

**Ví dụ lỗi hiện tại mà `EscapedPath` sửa được:**
- `/api/v1/products/x%2Fimages`:
  - `Path` = `/api/v1/products/x/images`, nên Table hiện tại khớp rule **images**;
  - nhưng chi và Express đều route nó vào **detail** (`{idOrSlug}=x%2Fimages`);
  - differ vì vậy thống kê sai rule.

**HEAD:** không ảnh hưởng. `methodKhop` giữ nguyên (P5).

**`shapeOf` (router_test):** so **pattern** với **pattern**, không so path request, nên không cần đổi logic. Chỉ sửa comment "ĐÚNG như proxy.Table.Mode (strings.Trim)" thành "pattern của rule được Trim như parseRules".

**Go api:**
1. `middleware.StripSlashes` đổi thành `RoutePath`: `p := r.URL.EscapedPath()`; nếu `len(p)>1` và kết thúc bằng `/` thì cắt một dấu; gán `rctx.RoutePath = p`. Vẫn không đổi `r.URL`, nên 404 in `RequestURI()` và key rate limit dùng `EscapedPath()`.
2. `middleware.DecodePathParams` chạy sau khi chi đã khớp route, tức phải là middleware inline qua `With`. Với mỗi `rctx.URLParams.Values[i]`:
   - rỗng: ghi 404 `Cannot <METHOD> <RequestURI>`. Tách `notFoundEnvelope` của `wire.go:135-138` thành `httpx.WriteRouteNotFound(w, r)` để dùng chung;
   - `v, err := url.PathUnescape(raw)`; `err != nil || !utf8.ValidString(v)` thì 400 `Failed to decode param '` + raw + `'`;
   - ghi đè `Values[i] = v`, để handler dùng `chi.URLParam` bình thường.
3. `guard.Set.Public()` = `DecodePathParams → Limiter`; `Protected()` = `DecodePathParams → authn → Limiter`. Mỗi route đã bắt buộc bọc đúng một trong hai (spec §7.4), nên không route nào quên được. Route không có param (health, metrics) thì middleware không làm gì.
   - Thứ tự này khớp Nest: routing/decode (400/404) → JwtAuthGuard (401) → RateLimit → pipe → handler.
4. Test router mới, duyệt theo `chi.Walk` (cùng kiểu với `routesWithoutAuthn`): mọi route có param, gọi với `%FF` ở param, phải trả 400 `Failed to decode param '%FF'`, **kể cả route Protected khi không có token**.

**Ca biên cần có golden hoặc test:**
- `%FF`, `%C0%80` → 400;
- `a%2Fb` → 500;
- `%30<uuid>` → 200;
- `//breadcrumb` → 404 và không có key rate limit;
- `ME` → nest;
- `tree/breadcrumb` → 500;
- `%2541` → 500 (Nest decode ra `%41`), Go không được decode hai lần;
- UUID viết hoa → 200;
- `/x/` → 200;
- HEAD.

---

### 2. Rule nest cần có trong `routes.yaml`

**Liệt kê route GET của Nest trùng tiền tố** [CODE, grep `@Controller`/`@Get`]:

| Controller | Route GET |
|---|---|
| `shop.controller.ts` | `@Get('me')` :24, `@Get('admin/list')` :76, `@Get(':id') @Public()` :107-108 |
| `shop-voucher.controller.ts:19,23` | `shops/:shopId/vouchers` |
| `product.controller.ts` | `@Get()` :57, `@Get('skus/search')` :76, `@Get(':idOrSlug')` :86 |
| `product-image.controller.ts:25,29-30` | `products/:productId/images` `@Get() @Public()` |
| `review.controller.ts:114,118-119` | `products/:productId/reviews` |
| `category.controller.ts` | `tree` :19, `:id/descendants` :27, `:id/breadcrumb` :35 |

**Va chạm theo số segment:**
- `GET /api/v1/shops/{id}` (2 segment) chỉ nuốt nhầm **`/shops/me`**.
  - `admin/list` có 3 segment nên không va.
  - `/shops/admin` (2 segment) thì Nest cũng coi là `:id` và trả 500, Go giống.
- `GET /api/v1/products/{idOrSlug}` (2 segment): không có literal GET 2 segment nào khác.
  - `skus/search` có 3 segment.
  - `/products/skus` thì Nest cũng coi là detail.
- `GET /api/v1/products/{productId}/images`: không va. `skus/search` khác literal cuối.
- Hai rule category: không va. `tree/breadcrumb` thì Nest cũng coi là `:id`.

**⇒ Chỉ cần đúng một rule nest:**

```yaml
- match: "GET /api/v1/shops/me"   # Nest khai @Get('me') TRƯỚC @Get(':id') (shop.controller.ts:24,107)
  mode: nest
- match: "GET /api/v1/shops/{id}"
  mode: shadow
```

**Phân biệt hoa thường** [PROBE]:
- `/api/v1/shops/ME` → Nest 401 (route `me`).
- Nếu literal so phân biệt hoa thường, `ME`, `Me`, `mE` rơi vào `{id}` và đi Go, Go trả 500. Đây là **diff thật**, và sau cutover là **đổi hợp đồng** (401/403/200 thành 500).
- **Đề xuất:** rule mode nest so literal bằng `EqualFold`. Chiều an toàn: chỉ làm tăng lượng traffic đi Nest.
  - Rule shadow/go giữ phân biệt hoa thường, như ID-003: biến thể hoa về Nest.
- Phương án thay thế không đổi code: khai 4 rule `me`/`Me`/`mE`/`ME`.

**Không cần rule cho:**
- `/shops/%6De`: Express khớp trên path thô, rơi vào `:id`, 500; Go giống.
- `/shops/me/`: một `/` cuối vẫn khớp rule `me` qua cắt một `/`.

**Test Table cần thêm:**
- `/api/v1/shops/me`, `/api/v1/shops/ME`, `/api/v1/shops/me/`, `HEAD /api/v1/shops/me` → nest;
- `/api/v1/shops/<uuid>` → shadow;
- đổi thứ tự (`{id}` đứng trước `me`) thì `/shops/me` → shadow. Test này để chứng minh thứ tự là thứ quyết định.

---

### 3. `unordered`/`volatile` trong `routes.yaml` và differ

#### 3.1 Schema YAML đề xuất

```yaml
- match: "GET /api/v1/categories/{id}/descendants"
  mode: shadow
  unordered:
    - path: data          # mảng gốc của envelope
      by: [depth]         # thứ tự GIÁ TRỊ depth phải giữ; trong một nhóm depth bằng nhau thì so multiset
- match: "GET /api/v1/products/{productId}/images"
  mode: shadow
  unordered:
    - path: data
      by: [position, createdAt]   # đúng ORDER BY của Prisma (product-image.service.ts:39,118)
- match: "GET /api/v1/products/{idOrSlug}"
  mode: shadow
  volatile: [data.viewedAt, data.updatedAt, data.totalStock]   # KS-R18; xem câu hỏi cho chủ dự án về skus[*].inventory.*
```

**Căn cứ chọn `by`:**
- Descendants: `orderBy: [{depth:'asc'}]` (`category.service.ts:93-100`). Tie chỉ nằm **trong** cùng depth.
  - Multiset trên cả mảng thì yếu hơn quyết định §11 ("thứ tự cuối lấy từ Q1; tie trong cùng depth so multiset"), vì sẽ chấp nhận cả khi depth bị xếp sai.
- `by` rỗng hoặc vắng tương đương multiset toàn mảng. Viết tắt chuỗi `unordered: [data]` được chấp nhận và nghĩa là `by: []`.

**Cú pháp đường JSON:**
- Regex: `^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*|\[\*\])*$`.
- Chỉ số mảng viết `[*]`.
- Đường cụ thể differ sinh ra (`data.skus[0].inventory.updatedAt`) được chuẩn hoá `\[\d+\]` → `[*]` trước khi so.

**Validate ngay trong `parseRules`, theo luật toàn-hoặc-không:**
- sai cú pháp thì lỗi;
- `by` rỗng tên field thì lỗi;
- khai trùng đường thì lỗi;
- đường `unordered` lồng trong một đường `unordered` khác thì lỗi (1b không cần; thuật toán giữ đơn giản).

#### 3.2 Kiểu dữ liệu

```go
type UnorderedSpec struct{ Path string; By []string }
type CompareSpec struct {
    Unordered map[string][]string // đường chuẩn hoá → by
    Volatile  map[string]bool     // đường chuẩn hoá
}
type Rule struct { Match, Method, Path string; Mode Mode; Spec *CompareSpec } // con trỏ ⇒ Rule vẫn comparable
type Differ interface { Compare(rule Rule, req *http.Request, nest, goResp *Captured) }
```

- `Rule` phải còn so sánh được bằng `==`:
  - `golden_fixture_test.go` dùng `map[proxy.Rule]bool`;
  - `routes_test.go` so `got != (Rule{Mode: ModeNest})`.
- Mang spec **theo `Rule` đã khớp**, không tra lại bảng trong goroutine mirror, để không đọc nhầm bảng mới khi SIGHUP Reload chen vào giữa lúc khớp rule và lúc diff.
- Report vẫn thống kê theo `rule.Match`.

#### 3.3 Thuật toán

**Tái cấu trúc.** `walk` trả `[]lech{Path, Kind, Msg}` thay cho chuỗi. `Kind` thuộc một trong các giá trị:

| Kind | Nghĩa |
|---|---|
| `gia-tri` | lá cùng kiểu JSON, khác giá trị |
| `kieu` | khác kiểu |
| `thieu-key` | Go thiếu key |
| `thua-key` | Go thừa key |
| `do-dai` | độ dài mảng lệch |
| `phan-tu` | phần tử không có cặp |
| `status` | status lệch |

`Diffs` vẫn được format thành `"<path>: <msg>"` như cũ, nên dòng `results.jsonl` không đổi định dạng.

**Mảng `unordered`.** Khi walk gặp mảng tại đường `p` và chuẩn hoá của `p` thuộc `Unordered` với `by`:
1. Độ dài lệch → `do-dai` (không volatile).
2. `key(e)` = `json.Marshal([e[b] for b in by])`. Phần tử không phải object thì key rỗng. So **dãy** key theo vị trí; lệch ở `i` → `lech{p, phan-tu, "thứ tự nhóm theo <by> lệch tại [i]: nest=… go=…"}`.
3. Chia thành các run liên tiếp có key bằng nhau (hai bên trùng ranh giới vì dãy key đã bằng nhau). Trong mỗi run:
   - `canon(e)` = `json.Marshal(e)`. Giá trị đã decode bằng `UseNumber`; Marshal sắp key của map và giữ literal `json.Number`, nên nhất quán với R-41.
   - Đếm multiset: nest +1, go −1. Loại các cặp trùng canon.
4. Phần tử còn lại được **ghép cặp theo `id`**, nếu mọi phần tử là object có `id` kiểu chuỗi. Mỗi cặp được walk với đường `p[<chỉ số nest>]`, sinh lệch lá thật, để `volatile` vẫn phân loại được.
   - Nếu không ghép theo `id`: `updatedAt` đổi trong một phần tử sẽ thành "phần tử không có cặp" (diff cứng), không bao giờ thành `diff_volatile`.
5. Phần tử không ghép được → `phan-tu` ("nest [i] (id=…) không có ở go" / "go thừa phần tử (id=…)").

Độ phức tạp O(n log n). Đường diff trong mảng unordered dùng **chỉ số phía nest**; ghi rõ điều này trong doc comment.

**Phân loại `outcome`** (§6.2 luật 5), sau `match`: `diff_volatile` khi và chỉ khi mọi lệch có `Kind == gia-tri` **và** đường chuẩn hoá nằm trong `Volatile`.
- `thieu-key`, `kieu`, `status` và `do-dai` **không bao giờ** volatile. Ví dụ `totalStock` 5 vs `"5"`, hay mất key `viewedAt`, là lỗi thật.

**Golden replay** (`TestGoldenFixture_ReplayRouterThat`):
- Gọi `Compare(Rule{Match:"golden:"+id, Spec: chỉ-Unordered-của(tbl.Match(method, u.EscapedPath()).Spec)}, …)`.
- Golden đi trên dữ liệu đóng băng nên **không** nới volatile; vẫn đòi `OutcomeMatch`.

**Tác động lên report** (`test/shadow/report`):
- Cột `diff_volatile` đã có (`report.go:70,102`).
- `check` không đổi: `match < min` hoặc `diff+go_error > 0` thì exit 1. `diff_volatile` không chặn, theo S12.
- Đề xuất thêm cờ `-mau-volatile N`: in N dòng mẫu (uri, correlationId, diffs) và top đường volatile kèm số lần, để dán vào PR cắt route theo S12.

**Test differ cần thêm:**
- multiset khớp khi hoán vị trong run;
- run sai thứ tự `by` → diff;
- phần tử khác 1 field volatile trong mảng unordered → `diff_volatile`;
- mất key volatile → `diff`;
- lệch kiểu ở đường volatile → `diff`;
- lệch ở đường không volatile trộn với lệch volatile → `diff`;
- `Rule` có `Spec` nil → hành vi 1a giữ nguyên;
- Reload YAML sai cú pháp đường → giữ bảng cũ.

---

### 4. Key rate limit: `EscapedPath` hay path thô từ `RequestURI` (ruling hoãn từ 1a)

**Premise của ruling 1a đúng khi gọi thẳng Nest.** Express `req.path` là path thô: `{a}` giữ nguyên, còn Go `EscapedPath` thành `%7Ba%7D`. Nhưng **trong topology thật, request đi qua shadowproxy**, và `httputil.ReverseProxy` ghi request-line bằng `URL.RequestURI()` = `EscapedPath()`.

Probe `gop3/` với Nest thật: key là `rate_limit:10.77.3.61:/api/v1/shops/%7Ba%7D`. Go phía sau proxy nhận cùng request-line đó, nên với request đã qua proxy thì `r.RequestURI` trước `?` bằng đúng `r.URL.EscapedPath()`.

⇒ Hai phương án cho **cùng một key** với mọi request qua proxy. Chúng chỉ khác khi client gọi thẳng Go hoặc thẳng Nest, bỏ qua proxy (dev).

**Đề xuất:**
- Đóng ruling với quyết định **giữ `r.URL.EscapedPath()`**, không đổi code.
- Thêm test ở `internal/proxy`: upstream nhận `RequestURI` = `EscapedPath(in)` + `?` + RawQuery cho `{a}`, `a|b`, `é`, `a#b`, `%7e`, `a;b`. Test này khoá premise "Nest thấy dạng EscapedPath".
- Sửa comment ở `ratelimit.go` (Middleware) và spec §7.3: key = `req.path` của Nest **khi đứng sau shadowproxy**.

**Nếu chủ dự án vẫn muốn path thô**, thiết kế `httpx.RawPath(r)`:

```go
func RawPath(r *http.Request) string {
    s := r.RequestURI
    if s == "" || s[0] != '/' { // test tự dựng, "*", hoặc absolute-form
        return r.URL.EscapedPath() // absolute-form: Node url.parse cũng tự escape {}|… nên gần như trùng (probe pu.js)
    }
    if i := strings.IndexAny(s, "?#"); i >= 0 { // parseurl: pathname dừng ở '?' hoặc '#'
        s = s[:i]
    }
    return s
}
```

Rủi ro của phương án này:
- sau proxy thì kết quả giống hệt `EscapedPath`, không lợi gì;
- ca `#` gọi thẳng khác `url.parse` (tự escape);
- thêm một định nghĩa "path" thứ tư trong hệ.

---

### 5. `cmd/api/router_test` và chốt golden

#### 5.1 `publicRoutes` (khoá theo pattern mà `chi.Walk` in ra)

```go
"GET /api/v1/categories/{id}/breadcrumb":  "modules/category/category.controller.ts:35-36 @Get(':id/breadcrumb') @Public()",
"GET /api/v1/categories/{id}/descendants": "modules/category/category.controller.ts:27-28 @Get(':id/descendants') @Public()",
"GET /api/v1/shops/{id}":                  "modules/shop/shop.controller.ts:107-108 @Get(':id') @Public()",
"GET /api/v1/products/{productId}/images": "modules/product-image/product-image.controller.ts:25,29-30 @Controller('products/:productId/images') @Get() @Public()",
```

- `GET /api/v1/products/{idOrSlug}` **không** thuộc `publicRoutes`: `product.controller.ts:86`, không `@Public()`.
  - Probe: gọi không token → 401 `Token không tồn tại`.
  - `routesWithoutAuthn` gọi `/api/v1/products/1` không token. `DecodePathParams` cho `"1"` đi tiếp, nên authn trả 401 ✓.
- Các route public gọi với `Pool == nil` → panic → Recover → 500. Luật chỉ đòi "không phải 401", nên vẫn hợp lệ.
- `sampleParamValues` (`"1"`, uuid, `"x"`) đủ cho cả 5 pattern (chi `Find` về đúng pattern).

#### 5.2 Chốt golden (`TestGoldenFixture_MoiRuleShadowGoCoGolden`)

- Đổi `u.Path` thành `u.EscapedPath()` (§1.4).
- Mỗi rule 1b chuyển sang shadow phải có ít nhất một golden kèm fixture, trong cùng PR.

**Detail cần JWT.** Access token của Nest sống 900 giây (`exp-iat=900`, HS256, claims `exp, iat, role, sid, sub, tokenType`), và `sid` phải có `session:<sid>` trong Redis. Golden chứa token thật sẽ hết hạn và làm lộ credential.

Thiết kế:
- `requests.yaml` thêm trường `auth: smoke`. Phải thêm vào struct `golden.Request`, vì file được đọc strict (`KnownFields`).
- `capture-golden.sh`:
  - lượt chụp nào có mục `auth` thì `POST /api/v1/auth/login` **một lần** bằng `SMOKE_USER_*`;
  - gắn `Authorization: Bearer <tok>` khi chụp;
  - trong golden chỉ ghi `auth: smoke`, **không ghi token**.
- Replay:
  - tự ký HS256 `{sub: <uuid ngẫu nhiên>, role: "USER", sid: <uuid ngẫu nhiên>, tokenType: "access", iat, exp: now+300}` bằng `cfg.JWTSecret`;
  - `SET session:<sid> "{}" EX 300` trên Redis test;
  - cleanup xoá `session:<sid>` và `rate_limit:<sub>:<EscapedPath>`;
  - detail không phụ thuộc user (controller không đọc `req.user`), nên golden không lệ thuộc `sub`.
- Mở rộng chốt: golden kèm fixture có status khác 401, trỏ vào route không thuộc `publicRoutes` mà thiếu `auth`, thì đỏ ở `-short`.

**Tác dụng phụ của login (quan sát thật lúc probe, 1 lần POST):**
- tạo `session:b6ce1548-…` (TTL khoảng 604 787 giây), `refresh_token:b6ce1548-…`, ZADD vào `user_sessions:019ea7e7-5a6d-73e0-9dd1-5766fae854b3`;
- tạo key `rate_limit:10.77.3.50:/api/v1/auth/login` (TTL khoảng 48 giây);
- **đuổi phiên cũ nhất**: `auth.service.ts:234-244` giới hạn 5 phiên cho mỗi user. `session:4ce97cde-…` bị DEL, `blocklist:sid:4ce97cde-…` được SET với EX 900, ZCARD vẫn là 5.

Các GET detail có token tạo `rate_limit:<userId>:/api/v1/products/<id>`, `…/<id>/` và `…/khong-co-slug`, đúng như subject của Nest là user id.

**Fixture phải LỌC dòng.** Kích thước bảng dev (`pg_total_relation_size`):

| Bảng | Kích thước |
|---|---|
| product_skus | 95 MB |
| inventories | 59 MB |
| attribute_values | 46 MB |
| products | 46 MB |
| product_images | 33 MB |
| shops | 952 kB |
| category_closures | 72 kB |

`pg_dump -t` nguyên bảng (cách của 1a) không dùng được cho images/detail. Tree mỗi golden là 6 KB × 6 bản.

Đề xuất giữ kiểu `[]string` và cho phép phần tử dạng `"<schema.bảng> WHERE <điều kiện>"`:
- `dump-fixture.sh` với mục có WHERE chạy SELECT chỉ đọc sau (đã chạy thử trên dev, ra `INSERT` đúng):

```sql
WITH cols AS (SELECT string_agg(quote_ident(column_name), ', ' ORDER BY ordinal_position) c
              FROM information_schema.columns
              WHERE table_schema='catalog' AND table_name='product_images' AND is_generated='NEVER')
SELECT format('INSERT INTO catalog.product_images (%s) SELECT %s FROM json_populate_record(NULL::catalog.product_images, %L);',
              cols.c, cols.c, row_to_json(t)::text)
FROM catalog.product_images t, cols WHERE t.product_id = '…' ORDER BY t.id;
```

- `is_generated='NEVER'` loại `product_view.search_vector` (GENERATED; đã kiểm có đúng 1 cột như vậy).
- Bọc bằng `ALTER TABLE … DISABLE/ENABLE TRIGGER ALL` như `--disable-triggers`.
- `row_to_json` giữ mili giây (`"2026-06-08T15:50:10.632"`) và literal numeric.

#### 5.3 Dữ liệu dev cho detail [PROBE DB]

- `catalog.product_view` có **0 dòng** (products 50 000, deleted 0).
- Mọi detail vì vậy trả 404 `Không tìm thấy sản phẩm` (probe 2 request có token).
- Golden 200 và phiên shadow cho detail cần seed + rebuild view: POST có CSRF, là việc của chủ dự án.

---

### 6. ADR-004: module, thư mục, allowlist, ownership

| Route | Module Go (thư mục) | File query | Đọc chéo |
|---|---|---|---|
| breadcrumb, descendants | `catalog/category` (`internal/catalog/category/`, đã có) | `db/query/catalog/category.sql`, hoặc `category_closure.sql`, vẫn là module `category` | không. `categories` và `category_closures` đều thuộc `catalog/category` |
| `shops/:id` | `catalog/shop` (`internal/catalog/shop/`) | `db/query/catalog/shop.sql` | không. `catalog.shops` thuộc `catalog/shop` |
| images | `catalog/productimage` (`internal/catalog/productimage/`) | `db/query/catalog/productimage.sql` | `catalog.products` (`ensureProductExists`, `product-image.service.ts:115-121`). `readers` **đã có** `catalog/productimage`; thêm header `-- cross-read: catalog.products (chủ: catalog/product)` |
| detail | `catalog/product` (`internal/catalog/product/`), cùng `catalog/productview` (`internal/catalog/productview/`) | `product.sql` (attributes, values, skus+inventories); `productview.sql` (findById/findBySlug) | `catalog.inventories` (chủ `catalog/stock`; `readers` **đã có** `catalog/product`); thêm header cross-read |

**Vì sao detail cần hai module.** Nest `ProductController` gọi `ProductViewRepository` (`product.controller.ts:63,95-97`). `catalog.product_view` thuộc `catalog/productview` (ownership.yaml). Luật (c) theo method sinh cấm module `product` gọi method sinh từ `productview.sql`.

Vì vậy:
- `product` import `productview` qua **allowlist**:

```go
var allowlistADR004 = []Canh{
  {Tu: "catalog/product", Den: "catalog/productview",
   LyDo: "GET /products/:idOrSlug (và GET /products ở 1c) đọc ProductView qua ProductViewRepository — product.controller.ts:63,95-97"},
}
```

- `product` khai interface nhỏ không export `viewReader{ByID, BySlug}`, trả `*productview.View`. Wiring ở `cmd/api/wire_catalog.go`: `product.New(product.Deps{DB, Guards, View: productview.New(productview.Deps{DB})})`.
- DTO detail: struct nhúng `productview.View` (25 key theo thứ tự model), rồi `Attributes`, rồi `Skus`. Thứ tự key JSON khớp `{...view, attributes, skus}` (`product.controller.ts:109-113`).
- Phương án thay thế: `product` đọc chéo `product_view` bằng file `product.sql` và thêm `readers: [catalog/product]`. Nhược điểm:
  - 1c (`/products`, `store_dynamic`) sẽ đặt SQL động của bảng không thuộc mình trong `product`;
  - luật ownership không quét SQL trong Go.
  - Không khuyến nghị.
- **Bẫy đặt tên:** file `db/query/catalog/product_view.sql` bị hiểu là module `product`, chủ đề `view` (luật `<X>[_<chủ đề>].sql`). Bắt buộc đặt tên `productview.sql`.

**Không cần đổi:**
- `contextADR004`, `dagADR004` (chỉ có cạnh trong context);
- `moduleADR004`: đã có sẵn cả 4 module (`policy_test.go:94-96`);
- `ownership.yaml`: không cần mục `readers` mới với phương án khuyến nghị.

**Khác:**
- Mount bằng đường dẫn đầy đủ trong `mountCatalog` (ADR-004 §3 ý 4). chi chấp nhận `{idOrSlug}` và `{productId}` ở cùng vị trí (đã probe).
- Tên method sqlc phải duy nhất trong package `catalogdb`.
- 1b là lần đầu dùng override timestamp nullable (luật 10) và numeric → `decimal.Decimal`.

---

### 7. Các mục hoãn từ 1a

**7a. Log lỗi khi 500 → VÀO 1b.**
- Lý do: 1b là lát đầu tiên có 500 trong traffic thường. Ví dụ `/shops/abc`, `/categories/tree/breadcrumb` và `a%2Fb` ra 500 do 22P02, trong khi DB sập cũng ra 500. Hiện `category/handler.go:31` gọi `httpx.WriteError(w, err)` mà không log nguyên nhân (ledger 1a Task 16).
- Thiết kế:
  - `httpx` thêm slot lỗi trong ctx (`httpx.WithErrSlot(ctx)` / `httpx.ErrFrom(ctx)`);
  - thêm `httpx.Fail(w, r, err)`: gọi `StatusFor`, nếu ≥500 thì ghi err vào slot, rồi ghi envelope;
  - `AccessLog` cài slot trước `next` và thêm attr `error` khi status ≥ 500.
  - Không đổi chữ ký `WriteError`, để không đụng health.
- Rủi ro: thông điệp pgx có chứa input người dùng (`invalid input syntax for type uuid: "abc"`). Chấp nhận được, nhưng ghi vào P6.

**7b. Go đứt giữa thân bị gắn nhãn `diff` → VÀO 1b.**
- Vấn đề: ctx của mirror không có `http.ServerContextKey`, nên `ReverseProxy` nuốt lỗi chép thân. Recorder giữ 200 cùng thân cụt, nên differ ra `diff` thay vì `go_error` (ledger Task 9).
- Thiết kế: đặt `mirrorRP.Transport` là một RoundTripper bọc `resp.Body`. Lỗi `Read` đầu tiên khác `io.EOF` được ghi vào `*loiMirror` lấy từ ctx (`loiMirrorKey`), nên `goiMirror` trả `Captured.Err`, thành `go_error`.
- Test: httptest server hijack và cắt giữa thân.

**7c. Nest đứt giữa thân → VÀO 1b (nhỏ) hoặc hoãn.**
- Vấn đề: ở nhánh shadow, leg Nest chạy trong ctx của server, nên `ReverseProxy` gọi `panic(http.ErrAbortHandler)`. Kết quả: không có dòng differ, client bị cắt mà không nhận byte nào.
- Thiết kế: bọc `p.nest.ServeHTTP` trong một func có `recover`:
  - nếu `rec == http.ErrAbortHandler`: gọi `Compare` với `skip_nest_error` ("nest đứt giữa thân"), `copyTo(w, nestRec)` phần đã nhận, rồi `panic(http.ErrAbortHandler)` để client bị cắt giống mode nest;
  - panic khác thì panic lại nguyên.

**7d. Chặn `*` ở mode shadow/go lúc Reload → VÀO 1b.**
- Hiện `parseRules` chỉ kiểm `*` phải đứng cuối. Chỉ `router_test` bắt `* go`, còn SIGHUP thì không.
- Thêm: `r.Match == "*" && r.Mode != ModeNest` → lỗi. Spec §1.2 cấm wildcard shadow.

**7e. Timeout Redis (liveness) → HOÃN.**
- Health vẫn `→ nest` và 1b không cắt `/health/*`.
- Với route 1b, Limiter fail-open sau timeout mặc định của go-redis (`redis.go:15-21` chưa đặt Dial/Read/WriteTimeout). Nest còn chậm hơn (ID-008).
- Đổi timeout bây giờ sẽ làm lệch phép đo của ID-008. Làm cùng PR cắt health hoặc trước khi probe k8s trỏ vào Go.

---

### 8. Thứ tự task gợi ý cho plan 1b (phần nền)

1. Table dùng `EscapedPath`, cắt một `/`, placeholder khác rỗng, `EqualFold` cho rule nest, chặn `*` shadow/go, đổi `ruleThieuGoldenFixture`, test khoá "upstream nhận EscapedPath".
2. `middleware.RoutePath` (thay `StripSlashes`), `middleware.DecodePathParams`, `httpx.WriteRouteNotFound`, `guard.Set` gắn decode, test Walk với `%FF`.
3. `Rule.Spec`, differ có cấu trúc, `unordered` theo `by`, ghép cặp `id`, `diff_volatile`, `Differ.Compare(Rule, …)`, report `-mau-volatile`.
4. `httpx.Fail` + AccessLog `error`; transport mirror bắt lỗi thân; recover leg Nest.
5. Golden: `auth: smoke`, fixture có `WHERE`, replay tự ký token.
6. Module theo thứ tự cắt: breadcrumb/descendants (category) → shop → productimage → productview + product. Mỗi bước kèm `publicRoutes`, golden và rule `routes.yaml`.


## Kết quả phản biện (Nền Go: proxy, differ, bố cục)

| Mã | Khẳng định | Probe | Phản biện |
|---|---|---|---|
| C1 | Express/router@2.2.0 so route trên pathname THÔ (parseurl, không decode), rồi decode từng param bằng decodeURIComponent. Param lỗi UTF-8 ra 400 envelope `Failed to decode param '<raw>'` TRƯỚC mọi guard, kể cả route JWT (không 401, không ZADD). | có | **BÁC** — xem bản sửa |
| C2 | Nest decode param: /api/v1/shops/%30<phần còn lại của uuid> trả 200 với thân giống id thường, và key rate limit dùng path thô (%30…). | có | đứng vững |
| C3 | Param rỗng ở giữa path: Nest 404 `Cannot GET <originalUrl>` và không ZADD; chi v5.3.2 lại KHỚP route với param rỗng (id=""), nên Go phải tự chặn. | có | đứng vững |
| C4 | GET /api/v1/shops/ME (và me) trên Nest khớp route @Get('me') do Express không phân biệt hoa thường, trả 401 `Token không tồn tại`. Nếu Table so phân biệt hoa thường, ME rơi vào {id} và đi Go (500), tức là một diff/đổi hợp đồng thật. | có | đứng vững |
| C5 | Sau một httputil.ReverseProxy dựng như newReverseProxy (Rewrite+SetURL), upstream nhận request-line = EscapedPath()+?RawQuery. Nest phía sau proxy vì vậy có req.path (và key rate limit) ở dạng EscapedPath: {a} → %7Ba%7D, a\|b → a%7Cb. | có | đứng vững |
| C6 | Ruling 1a 'key rate limit dùng path thô từ RequestURI' không đổi kết quả cho request qua proxy, vì Go nhận request-line đã chuẩn hoá (RequestURI trước '?' == EscapedPath). Giữ EscapedPath là đúng với Nest trong topology thật. | có | đứng vững |
| C7 | Khi RawPath rỗng, chi route trên Path đã decode nên param đã decode một lần. Ví dụ /shops/%2541 cho param "%41", và PathUnescape thêm lần nữa ra "A" (decode hai lần). Đặt rctx.RoutePath = EscapedPath() thì param luôn ở dạng escape: %2541 → "%41", %FF → "\xff" (UTF-8 hỏng ⇒ 400 đúng chuỗi của Nest), {a} → "{a}". | có | **BÁC** — xem bản sửa |
| C8 | chi v5.3.2 có backtrack: /api/v1/categories/tree/breadcrumb khớp {id}/breadcrumb với id=tree, giống Nest (500). Hai route /products/{idOrSlug} và /products/{productId}/images (khác tên param cùng vị trí) cùng tồn tại được, không panic. | có | đứng vững |

**Bản sửa C1:** C1 is only partly right. What it predicts for the 5 lát-1b routes is correct, but its explanation and its scope are wrong. Express 5.2.1 with router@2.2.0 matches layers on the raw pathname from parseurl, which is not decoded (index.js:224 → getPathname, index.js:478-484). It then runs decodeParam = decodeURIComponent on every param of the layer it is matching (lib/layer.js:72 for RegExp paths; lib/layer.js:86-90 passes decode: decodeParam to path-to-regexp 8.4.2 match; lib/layer.js:219-233 sets the message 'Failed to decode param \'<raw>\'' and status 400). The layer that actually throws first is NOT the route's :id/:productId param. It is the global Nest middleware layer. AppModule.configure applies CorrelationIdMiddleware, DrainTrackerMiddleware and HttpMetricsMiddleware with forRoutes('*') (app.module.ts:139). With setGlobalPrefix('api/v1') (main.ts:38), Nest registers that as '/api/v1/{*path}' (route-info-path-extractor.js + legacy-route-converter.js:37). For a wildcard, path-to-regexp splits the value on '/' and decodes each segment (path-to-regexp dist/index.js:231). Consequences, all probed: (1) ANY path segment under /api/v1 that decodeURIComponent rejects gives HTTP 400 with body {"success":false,"data":null,"msg":"Failed to decode param '<raw segment>'"}. This covers bad UTF-8 (%FF, %C0%80, %E0%A4) and also malformed escapes (%zz). It happens whether or not the segment is a route param, and even when no route matches (400, not 404). <raw segment> is only that segment, still percent-encoded. (2) This happens before every guard, including on JWT routes: no 401, no RateLimitGuard ZADD (no rate_limit:<ip>:* key), and no X-Correlation-ID response header, because CorrelationIdMiddleware never runs. (3) Outside /api/v1 (e.g. /zzz/%FF) there is no decode error, only 404 'Cannot GET /zzz/%FF'. A valid UTF-8 escape (%E1%BB%87) passes decoding and gets to the guards: a ZADD happens with the key using the raw path, e.g. rate_limit:10.88.1.8:/api/v1/shops/%E1%BB%87 (the /shops handler then returned 500). Implication for Go: the 400 check has to cover every segment of the whole path after /api/v1, not only route params. It must run before auth and rate limit, and must not emit X-Correlation-ID.


**Bản sửa C7:** Phần cơ chế của C7 ĐÚNG, phần kết luận "luôn ... đúng chuỗi Nest" SAI khi path có ký tự khiến RawPath bị coi là không hợp lệ.
(1) ĐÚNG: khi r.URL.RawPath rỗng, chi v5.3.2 route trên r.URL.Path (đã decode) nên param đã bị decode một lần: /shops/%2541 cho param "%41", PathUnescape lần nữa ra "A" (decode hai lần). Nest thì decodeURIComponent đúng một lần, ra "%41". Chi chỉ route trên path thô khi RawPath khác rỗng. middleware.StripSlashes tự viết của dự án cũng đi theo thứ tự RoutePath → RawPath → Path, nên có "/" cuối vẫn dính lỗi này.
(2) SAI MỘT PHẦN: nếu gán rctx.RoutePath = r.URL.EscapedPath() thì param KHÔNG luôn là chuỗi thô gốc. Khi RawPath chứa ký tự làm validEncoded thất bại ({ } | ^ ` " < > \ hoặc byte non-ASCII thô), EscapedPath() bỏ RawPath và trả escape(Path), nên chuỗi bị escape lại: {a} cho param "%7Ba%7D" (giá trị decode vẫn là "{a}", khớp Nest), nhưng chuỗi lỗi thì lệch. Ví dụ /shops/{a}%FF: Go ra "Failed to decode param '%7Ba%7D%FF'", Nest ra "Failed to decode param '{a}%FF'". /shops/%FF|x: Go ra '%FF%7Cx', Nest ra '%FF|x'.
Cách đúng: rctx.RoutePath = r.URL.RawPath nếu khác rỗng, còn không thì r.URL.EscapedPath(). Lúc RawPath rỗng, EscapedPath() chính là path gốc, vì url.setPath chỉ xoá RawPath khi escape(Path) trùng với path gốc. Sau đó cắt MỘT dấu "/" cuối (thay StripSlashes hoặc đặt trước nó, vì StripSlashes ưu tiên RoutePath). Handler PathUnescape param rồi kiểm utf8.ValidString. Nếu hỏng thì trả 400 với msg "Failed to decode param '<param thô>'". Dạng thô này giữ nguyên hoa/thường, ví dụ '%ff' khác '%FF'.
Giới hạn ngoài tầm C7 (đã probe): /shops/%zz bị net/http chặn trước router, ra 400 text/plain "400 Bad Request", trong khi Nest ra 400 JSON "Failed to decode param '%zz'". Byte é thô trong path: Nest 400 thân rỗng, Go 200.
Các điểm phụ đúng: /api/v1/health/%6Cive vẫn 404, /api/v1/health/live/ vẫn 200 (khớp Nest).


## Câu hỏi cho chủ dự án (nguyên văn người khảo sát)

- Schema `unordered`: spec §11 ghi dạng danh sách đường (`unordered: [<đường JSON>]`, tức multiset trên cả mảng). Đề xuất dạng object `{path, by: [field…]}`, vẫn nhận viết tắt chuỗi. Dạng này giữ thứ tự nhóm theo `by` và chỉ so multiset trong các tie, nên khớp quyết định §11 'descendants: tie trong cùng depth so multiset'. Phương án: (a) object + `by` (khuyến nghị); (b) chỉ multiset toàn mảng như spec (đơn giản hơn, nhưng chấp nhận cả khi depth bị xếp sai).
- Chống đi nhầm `/shops/ME`: (a) Table so literal bằng `EqualFold` CHỈ với rule mode nest (khuyến nghị: an toàn một chiều, chỉ đẩy thêm traffic về Nest); (b) giữ phân biệt hoa thường và khai 4 rule `me`/`Me`/`mE`/`ME`; (c) chấp nhận diff và đăng ký sai khác (không khuyến nghị: sau cutover, `/shops/ME` từ 401/200 thành 500).
- Ruling hoãn từ 1a về key rate limit: probe cho thấy sau shadowproxy thì Nest cũng thấy path ở dạng EscapedPath (`rate_limit:…:/api/v1/shops/%7Ba%7D`). Đề xuất (a) đóng ruling, giữ `EscapedPath`, thêm test khoá premise (khuyến nghị); (b) vẫn đổi sang path thô từ `RequestURI`: sau proxy kết quả y hệt, chỉ khác khi gọi thẳng Go.
- Fixture golden cho 1b: không dump nguyên bảng được (products 46MB, product_images 33MB, product_skus 95MB…). Đề xuất cho phép mục `fixture` dạng `"<bảng> WHERE <điều kiện>"`; `dump-fixture.sh` sinh INSERT bằng SELECT chỉ đọc qua `json_populate_record`, bỏ cột GENERATED. Duyệt mở rộng này? Phương án khác: fixture tổng hợp viết tay (không còn là dữ liệu Nest vừa đọc).
- Golden cho route JWT (detail): đề xuất thêm trường `auth: smoke`. `capture-golden.sh` login smoke MỘT lần mỗi lượt và không lưu token vào golden; replay tự ký token bằng `JWT_SECRET` của CI và SET `session:<sid>` tạm. Tác dụng phụ đã thấy khi login: đuổi phiên cũ nhất của `user_000006` (giới hạn 5 phiên, SET `blocklist:sid` EX 900). Chấp nhận? Hay dùng một tài khoản seed riêng cho golden và trafficgen, để khỏi đá phiên của nhau?
- Golden 200 và phiên shadow cho detail cần `product_view` có dữ liệu. Dev hiện có 0 dòng, nên mọi detail đều 404. Chủ dự án chạy seed + `POST /api/v1/admin/product-view/_rebuild-all` (cần CSRF) trước khi viết plan detail, hay chấp nhận golden detail chỉ có ca 404/401/400 ở PR đầu và bổ sung 200 sau?
- Danh sách `volatile` của detail: KS-R18 chỉ nêu `data.viewedAt`, `data.updatedAt`, `data.totalStock`. `skus[*].inventory` được đọc live từ bảng nguồn và đổi liên tục khi có checkout (`reservedStock`, `flashSaleReserved`, `flashSaleSold`, `updatedAt`, và `skus[*].soldCount`). Thêm các đường này (khuyến nghị, kèm mẫu soát tay theo S12), hay giữ 3 field và để diff lộ ra?
- Hai mục hoãn tuỳ chọn: (a) timeout Redis/liveness: đề xuất HOÃN tới PR cắt `/health/*`; (b) Nest đứt giữa thân (recover `ErrAbortHandler` → `skip_nest_error`): đưa vào 1b (nhỏ, khuyến nghị) hay tiếp tục hoãn?

## Rủi ro

- chi v5.3.2 khớp param rỗng khi param nằm giữa path (`/categories//breadcrumb`, `/products//images`), trong khi Nest trả 404 `Cannot GET …` và không ZADD. Thiếu `DecodePathParams` đặt trước guard thì Go trả 500 và còn ZADD.
- Decode hai lần: nếu handler gọi `url.PathUnescape(chi.URLParam)` mà chi route trên `Path` (khi `RawPath == ""`), thì `%2541` ra `A` thay vì `%41`. Bắt buộc đặt `RoutePath = EscapedPath()` hoặc chỉ decode khi `RawPath != ""`.
- Lỗi decode param (400) và param rỗng (404) phải xảy ra TRƯỚC authn/RateLimit. Nếu decode trong handler, route detail trả 401 thay vì 400 cho `%FF` không token, và mọi route ZADD thêm so với Nest.
- Table so phân biệt hoa thường làm `/api/v1/shops/ME` đi Go (500) trong khi Nest trả 401/403/200 (route me): vừa là diff khi shadow vừa đổi hợp đồng khi cutover.
- Đổi interface `Differ.Compare` sang nhận `Rule` phải giữ `Rule` so sánh được bằng `==` (map key trong `golden_fixture_test`, phép so trong `routes_test`). Test giả của proxy (`proxy_match_test` `TestProxy_TruyenMauRuleChoDiffer`) cũng phải sửa theo.
- Mảng `unordered` mà không ghép cặp theo `id` thì một thay đổi volatile (`updatedAt`) bên trong phần tử thành 'phần tử không có cặp', tức `diff` cứng, không bao giờ thành `diff_volatile`.
- Đặt tên file query `product_view.sql` bị luật ownership hiểu là module `product`, chủ đề `view`. Phải đặt `productview.sql`; nếu không, luật (c) theo method sinh chặn sai hoặc cho qua sai.
- Fixture nguyên bảng cho images/detail nặng hàng chục đến hàng trăm MB, không commit được; chưa có cơ chế fixture lọc WHERE. Fixture lọc phải bao đủ bảng phụ (`products` cho `ensureProductExists`, `inventories` cho skus), nếu không golden replay trên DB trắng sẽ khác Nest.
- `product_view` dev có 0 dòng: không chụp được golden 200 cho detail, và phiên shadow detail sẽ toàn 404, cho '0 diff' vô nghĩa, cho tới khi có seed + rebuild (thao tác POST của chủ dự án).
- Giới hạn 5 phiên mỗi user: mỗi lần login đuổi phiên cũ nhất (đã quan sát: `session:4ce97cde…` bị xoá, `blocklist:sid` EX 900). Nhiều agent, trafficgen và capture dùng chung tài khoản smoke sẽ vô hiệu token của nhau, gây 401 `Phiên đăng nhập đã bị thu hồi` ngoài ý muốn.
- Log err khi 500 sẽ ghi thông điệp pgx có chứa input người dùng (`invalid input syntax for type uuid: "…"`). Cần xét cùng P6 (`MaskDeep`).
- Ca `#` hoặc ký tự lạ khi gọi thẳng Nest (không qua proxy) cho `req.path` khác `EscapedPath`. Chỉ ảnh hưởng dev hoặc gọi trực tiếp, không ảnh hưởng topology thật. Test khoá 'upstream nhận EscapedPath' là thứ giữ premise này.
- Tie thứ tự khi dữ liệu lớn: dev hiện 0 nhóm tie (`product_id`, `position`, `created_at`) ở `product_images` và 0 tie `position` ở `product_attributes`, nên golden trên dev không kiểm được nhánh multiset. Cần test unit tổng hợp cho differ.
- Recover `http.ErrAbortHandler` ở leg Nest phải panic lại để client bị cắt như mode nest; nuốt panic sẽ đổi hành vi client (trả 200 với thân cụt).
