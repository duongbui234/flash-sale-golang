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
