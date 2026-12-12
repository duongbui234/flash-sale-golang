-- db/query/catalog/productimage.sql
-- Module catalog/productimage (chủ bảng catalog.product_images, db/ownership.yaml).
-- cross-read: catalog.products (chủ: catalog/product)
--
-- Tên file PHẢI là productimage (không product_image): moduleCuaFileQuery
-- đọc "product_image" thành module product, chủ đề image — method sinh sẽ
-- thuộc catalog/product và luật (c) (kiemGoiMethodSinh) đỏ khi productimage
-- gọi nó (KS1b mảng images §6).

-- name: GetProductIDForImages :one
-- cross-read: catalog.products (chủ: catalog/product)
-- GET /api/v1/products/{productId}/images (spec SP1 §11.A) — Q1 của list(),
-- ensureProductExists (product-image.service.ts:115-121), cùng dạng SQL
-- Prisma phát ra (KS1b mảng images §1): lọc id + deleted = 0, KHÔNG xét
-- status (sản phẩm status=0 vẫn 200). deleted = 0 là so BẰNG: mọi giá trị
-- khác 0 đều 404 — khác route detail, không dùng chung helper "sản phẩm còn
-- sống". id đi dạng TEXT rồi ép phía server: PG uuid_in quyết định hợp lệ như
-- Prisma (HOA, {…}, 32 hex liền → hợp lệ; "abc", "a/b" → 22P02 → 500). id là
-- khoá chính nên LIMIT 1 cho cùng kết quả với LIMIT 1 OFFSET 0 của Prisma.
SELECT id FROM catalog.products
WHERE id = sqlc.arg(product_id)::text::uuid AND deleted = 0
LIMIT 1;

-- name: ListProductImages :many
-- Q2 của list() (product-image.service.ts:37-40): 8 cột theo thứ tự model
-- Prisma, ORDER BY position, created_at, KHÔNG tie-break theo id — giữ nguyên
-- Prisma (S6); hai ảnh trùng (position, created_at) có thứ tự không xác định,
-- differ so đoạn đó như multiset (routes.yaml unordered by
-- [position, createdAt]). Prisma truyền lại chuỗi thô productId; ở đây nhận
-- uuid lấy từ Q1 — cùng giá trị nên cùng tập dòng. Bỏ OFFSET 0 của Prisma.
SELECT id, product_id, url, alt, "position", is_main, created_at, updated_at
FROM catalog.product_images
WHERE product_id = sqlc.arg(product_id)
ORDER BY "position" ASC, created_at ASC;

-- ── SP3 lát 3d.1: ghi ảnh sản phẩm (product-image.service.ts:45-138) ───────
-- created_at/updated_at nhận đồng hồ của app (luc): Prisma tự điền
-- @default(now()) và @updatedAt phía client, kể cả trên updateMany.

-- name: GetProductOwnerForImages :one
-- cross-read: catalog.products (chủ: catalog/product)
-- cross-read: catalog.shops (chủ: catalog/shop)
-- assertOwnership (product-image.service.ts:126-137): product.findFirst
-- { id, deleted: 0 } select shop.ownerId. shop_id NOT NULL + FK nên JOIN trong
-- luôn ra đúng một shop. id đi TEXT rồi ép như GetProductIDForImages (rác ⇒
-- 22P02 ⇒ 500).
SELECT p.id, s.owner_id
FROM catalog.products p
JOIN catalog.shops s ON s.id = p.shop_id
WHERE p.id = sqlc.arg(product_id)::text::uuid AND p.deleted = 0
LIMIT 1;

-- name: ClearMainProductImages :exec
-- create() nhánh isMain (service.ts:52-57): updateMany { productId, isMain:
-- true } → { isMain: false } (+ updated_at).
UPDATE catalog.product_images SET is_main = false, updated_at = sqlc.arg(luc)::timestamp
WHERE product_id = sqlc.arg(product_id) AND is_main = true;

-- name: InsertProductImage :one
-- create() (service.ts:59-67); id do uuid_generate_v7() của DB như Prisma
-- (dbgenerated).
INSERT INTO catalog.product_images (product_id, url, alt, "position", is_main, created_at, updated_at)
VALUES (sqlc.arg(product_id), sqlc.arg(url)::text, sqlc.narg(alt)::text, sqlc.arg(pos)::int,
        sqlc.arg(is_main)::boolean, sqlc.arg(luc)::timestamp, sqlc.arg(luc)::timestamp)
RETURNING id, product_id, url, alt, "position", is_main, created_at, updated_at;

-- name: FindProductImage :one
-- findFirst { id: imageId, productId } (service.ts:84-86, :109-112). imageId
-- đi TEXT rồi ép (rác ⇒ 22P02 ⇒ 500, NB-081).
SELECT id FROM catalog.product_images
WHERE id = sqlc.arg(image_id)::text::uuid AND product_id = sqlc.arg(product_id)
LIMIT 1;

-- name: ClearOtherProductImages :exec
-- setMain() bước 1 (service.ts:91-94): updateMany { productId, NOT: { id } } →
-- { isMain: false } — MỌI ảnh khác của sản phẩm, kể cả ảnh không phải main,
-- đều nhận updated_at mới.
UPDATE catalog.product_images SET is_main = false, updated_at = sqlc.arg(luc)::timestamp
WHERE product_id = sqlc.arg(product_id) AND id <> sqlc.arg(image_id);

-- name: SetMainProductImage :one
-- setMain() bước 2 (service.ts:97-100): update { id } → { isMain: true }.
UPDATE catalog.product_images SET is_main = true, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(image_id)
RETURNING id, product_id, url, alt, "position", is_main, created_at, updated_at;

-- name: DeleteProductImage :execrows
-- delete() (service.ts:115).
DELETE FROM catalog.product_images WHERE id = sqlc.arg(image_id);
