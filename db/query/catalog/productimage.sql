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
