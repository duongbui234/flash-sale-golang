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
