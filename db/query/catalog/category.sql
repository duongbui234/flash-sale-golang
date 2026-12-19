-- db/query/catalog/category.sql
-- Module catalog/category (chủ bảng catalog.categories, db/ownership.yaml).

-- name: ListCategoriesForTree :many
-- GET /api/v1/categories/tree (spec SP1 §9). Khớp findMany của
-- category.service.ts:69-72: toàn bảng, không LIMIT, orderBy level → position
-- → name. PG tự sort nên collation của name giống hệt Prisma. Liệt kê 10 cột
-- tường minh theo thứ tự model Prisma.
SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
ORDER BY level ASC, "position" ASC, name ASC;

-- name: ListBreadcrumbClosures :many
-- GET /api/v1/categories/{id}/breadcrumb (spec SP1 §11.A) — Q1 của
-- getBreadcrumb (category.service.ts:113-117), cùng dạng SQL Prisma phát ra
-- (KS1b mảng Category §2): 3 cột của closure, lọc descendant_id, depth DESC
-- (root trước, chính node cuối). Mỗi (descendant_id, depth) chỉ một dòng nên
-- thứ tự tất định. id đi dạng TEXT rồi ép phía server: PG uuid_in quyết định
-- hợp lệ như Prisma (HOA, {…}, 32 hex liền → hợp lệ; "abc", "tree" → 22P02 →
-- 500). Bỏ OFFSET 0 của Prisma: không đổi plan (KS1b đã EXPLAIN).
SELECT ancestor_id, descendant_id, depth
FROM catalog.category_closures
WHERE descendant_id = sqlc.arg(id)::text::uuid
ORDER BY depth DESC;

-- name: ListDescendantClosures :many
-- GET /api/v1/categories/{id}/descendants (spec SP1 §11.A) — Q1 của
-- getDescendants (category.service.ts:93-100, includeSelf=false nên depth > 0),
-- cùng dạng SQL Prisma phát ra (KS1b mảng Category §2): 3 cột của closure, lọc
-- ancestor_id, depth ASC. KHÔNG thêm tie-break, KHÔNG JOIN: thứ tự các dòng
-- cùng depth là quicksort của PG trên thứ tự seq scan — cùng dạng SQL thì Go
-- ra y hệt Nest trên cùng DB (KS1b C3). id đi dạng TEXT như breadcrumb. Bỏ
-- OFFSET 0 và viết literal 0 thay tham số: không đổi plan (KS1b §6.1).
SELECT ancestor_id, descendant_id, depth
FROM catalog.category_closures
WHERE ancestor_id = sqlc.arg(id)::text::uuid AND depth > 0
ORDER BY depth ASC;

-- name: ListCategoriesByIDs :many
-- Q2 chung của breadcrumb và descendants (category.service.ts:115 `include`):
-- Prisma phát `id IN ($1,…,$n)` không ORDER BY; ANY cho cùng tập dòng, và
-- thứ tự Q2 không ảnh hưởng output (service ghép theo thứ tự Q1).
SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- ── Ghi (SP3 lát 3a, spec SP3 §6.1) ─────────────────────────────────────────
-- Mọi id đi dạng TEXT rồi ép phía server: PG uuid_in quyết định hợp lệ như
-- Prisma (HOA, {…} hợp lệ; "abc", "" ⇒ 22P02 ⇒ 500; spec SP3 §5).

-- name: GetCategoryByIDText :one
-- findUnique({ where: { id } }) của update, move, delete và parent của
-- create (category.service.ts:33,123,136,147,197).
SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
WHERE id = sqlc.arg(id)::text::uuid;

-- name: GetCategoryBySlug :one
-- findUnique({ where: { slug } }) của create và update (category.service.ts:27,127).
SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
WHERE slug = sqlc.arg(slug)::text;

-- name: InsertCategory :one
-- tx.category.create (category.service.ts:39-49): id do DB sinh (Prisma
-- dbgenerated), created_at = updated_at = luc (Prisma @default(now()) và
-- @updatedAt tính ở client, cùng một giá trị). position đi BIGINT để PG tự báo
-- tràn int4 (22003) như Nest (KS3 c-position-tran); parent_id "" ⇒ 22P02.
INSERT INTO catalog.categories (name, slug, icon_url, "position", is_active, parent_id, level, created_at, updated_at)
VALUES (sqlc.arg(name)::text, sqlc.arg(slug)::text, sqlc.narg(icon_url)::text, sqlc.arg(position)::bigint,
        sqlc.arg(is_active)::bool, sqlc.narg(parent_id)::text::uuid, sqlc.arg(level)::int,
        sqlc.arg(luc)::timestamp, sqlc.arg(luc)::timestamp)
RETURNING id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at;

-- name: InsertSelfClosure :exec
-- category.service.ts:52-54: closure tự trỏ depth 0.
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
VALUES (sqlc.arg(id)::text::uuid, sqlc.arg(id)::text::uuid, 0);

-- name: CopyParentClosures :exec
-- Raw SQL của category.service.ts:56-61: chép closure của parent, depth + 1.
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
SELECT ancestor_id, sqlc.arg(new_id)::text::uuid, depth + 1
FROM catalog.category_closures
WHERE descendant_id = sqlc.arg(parent_id)::text::uuid;

-- name: UpdateCategory :one
-- prisma.category.update({ data: dto }) (category.service.ts:132): chỉ cột có
-- trong thân đổi (cờ set_*); giá trị null ghi NULL (name/slug/position/
-- is_active ⇒ 23502 ⇒ 500, như Prisma từ chối null). updated_at = luc
-- (@updatedAt). Bên gọi KHÔNG gọi câu này khi mọi cờ false: Prisma không chạy
-- UPDATE với data rỗng (KS3 u-rong, spec SP3 §5). Một câu tĩnh thay UPDATE
-- động (plan sp3a Task 5, ruling).
UPDATE catalog.categories SET
  name       = CASE WHEN sqlc.arg(set_name)::bool      THEN sqlc.narg(name)::text      ELSE name END,
  slug       = CASE WHEN sqlc.arg(set_slug)::bool      THEN sqlc.narg(slug)::text      ELSE slug END,
  icon_url   = CASE WHEN sqlc.arg(set_icon_url)::bool  THEN sqlc.narg(icon_url)::text  ELSE icon_url END,
  "position" = CASE WHEN sqlc.arg(set_position)::bool  THEN sqlc.narg(position)::bigint ELSE "position" END,
  is_active  = CASE WHEN sqlc.arg(set_is_active)::bool THEN sqlc.narg(is_active)::bool ELSE is_active END,
  updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::text::uuid
RETURNING id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at;

-- name: IsDescendant :one
-- categoryClosure.findFirst({ ancestorId, descendantId, depth > 0 })
-- (category.service.ts:143-145): chống vòng của move.
SELECT EXISTS (
  SELECT 1 FROM catalog.category_closures
  WHERE ancestor_id = sqlc.arg(ancestor)::text::uuid
    AND descendant_id = sqlc.arg(descendant)::text::uuid
    AND depth > 0
);

-- name: MoveDeleteOuterClosures :exec
-- Raw SQL 1 của move (category.service.ts:155-163), nguyên văn.
DELETE FROM catalog.category_closures
WHERE descendant_id IN (
    SELECT descendant_id FROM catalog.category_closures WHERE ancestor_id = sqlc.arg(id)::text::uuid
)
AND ancestor_id NOT IN (
    SELECT descendant_id FROM catalog.category_closures WHERE ancestor_id = sqlc.arg(id)::text::uuid
);

-- name: MoveInsertCrossClosures :exec
-- Raw SQL 2 của move (category.service.ts:165-173), nguyên văn.
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
SELECT super.ancestor_id, sub.descendant_id, super.depth + sub.depth + 1
FROM catalog.category_closures super
CROSS JOIN catalog.category_closures sub
WHERE super.descendant_id = sqlc.arg(new_parent_id)::text::uuid
  AND sub.ancestor_id = sqlc.arg(id)::text::uuid;

-- name: MoveRecomputeLevels :exec
-- Raw SQL 3 của move (category.service.ts:176-187), nguyên văn: updated_at =
-- NOW() PHÍA SERVER (theo TimeZone của phiên — nguy cơ #6, spec SP3 §6.2).
UPDATE catalog.categories c
SET level = sub.max_depth, updated_at = NOW()
FROM (
    SELECT descendant_id, MAX(depth) AS max_depth
    FROM catalog.category_closures
    GROUP BY descendant_id
) sub
WHERE c.id = sub.descendant_id
  AND c.id IN (
    SELECT descendant_id FROM catalog.category_closures WHERE ancestor_id = sqlc.arg(id)::text::uuid
  );

-- name: MoveSetParent :exec
-- tx.category.update({ data: { parentId } }) (category.service.ts:190-193):
-- updated_at = luc (@updatedAt, đồng hồ client).
UPDATE catalog.categories
SET parent_id = sqlc.narg(parent_id)::text::uuid, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::text::uuid;

-- name: MoveRebuildCategoryPath :exec
-- Raw SQL 4 của move (category.service.ts:200-210 tại Nest 475ac71, commit
-- ab2a4b5), nguyên văn: dựng lại product_view.category_path cho mọi sản phẩm
-- của cây con theo closure mới, updated_at = NOW() PHÍA SERVER. Ghi
-- catalog.product_view là ngoại lệ writers trong db/ownership.yaml.
UPDATE catalog.product_view pv
SET category_path = COALESCE((
        SELECT array_agg(cc.ancestor_id ORDER BY cc.depth DESC)
        FROM catalog.category_closures cc
        WHERE cc.descendant_id = pv.category_id
    ), ARRAY[]::uuid[]),
    updated_at = NOW()
WHERE pv.category_id IN (
    SELECT descendant_id FROM catalog.category_closures WHERE ancestor_id = sqlc.arg(id)::text::uuid
);

-- name: CountLiveProducts :one
-- Cross-read catalog.products (db/ownership.yaml): product.count({ categoryId,
-- deleted: 0 }) của delete (category.service.ts:200-202).
SELECT count(*) FROM catalog.products
WHERE category_id = sqlc.arg(category_id)::text::uuid AND deleted = 0;

-- name: CountDescendants :one
-- categoryClosure.count({ ancestorId, depth > 0 }) của delete (category.service.ts:208-210).
SELECT count(*) FROM catalog.category_closures
WHERE ancestor_id = sqlc.arg(id)::text::uuid AND depth > 0;

-- name: DeleteCategory :exec
-- prisma.category.delete (category.service.ts:215): closure tự xoá theo FK
-- CASCADE; product (kể cả deleted = 1) chặn bằng FK RESTRICT ⇒ 23503 ⇒ 500.
DELETE FROM catalog.categories WHERE id = sqlc.arg(id)::text::uuid;
