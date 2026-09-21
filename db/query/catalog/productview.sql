-- db/query/catalog/productview.sql
-- Module catalog/productview (chủ bảng catalog.product_view, db/ownership.yaml).
--
-- Tên file PHẢI là productview (không product_view): moduleCuaFileQuery đọc
-- "product_view" thành module product, chủ đề view — method sinh sẽ thuộc
-- catalog/product và luật (c) (kiemGoiMethodSinh) đỏ khi productview gọi nó
-- (spec SP1 §11.B).
--
-- Cả hai query liệt kê TƯỜNG MINH 25 cột theo ĐÚNG thứ tự model Prisma
-- (prisma/models/catalog/product-view.prisma; KS1b mảng detail §2.1) — đó là
-- thứ tự key của response. CẤM `SELECT *`: thứ tự cột vật lý khác (created_at,
-- updated_at, viewed_at đứng trước slug) và bảng có cột GENERATED
-- search_vector mà Prisma không đọc.

-- name: GetProductViewByID :one
-- findById (product-view.repository.ts:68-70) = findUnique({where:{id}}),
-- Prisma phát `WHERE (id = $1 AND 1=1) LIMIT $2 OFFSET $3`. id đi dạng TEXT
-- rồi ép phía server: bên gọi chỉ truyền chuỗi đã khớp regex UUID của
-- product.controller.ts:32-35 (mọi hoa/thường), PG uuid_in nhận chữ HOA như
-- Prisma truyền nguyên văn. id là khoá chính nên LIMIT 1 cho cùng kết quả với
-- LIMIT 1 OFFSET 0.
SELECT id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price,
       total_stock, sku_count, avg_rating, review_count, is_flash_sale, flash_sale_price,
       flash_sale_stock, slug, description, thumbnail_url, sold_count, sku_attributes,
       category_path, created_at, updated_at, viewed_at
FROM catalog.product_view
WHERE id = sqlc.arg(id)::text::uuid
LIMIT 1;

-- name: GetProductViewBySlug :one
-- findBySlug (product-view.repository.ts:74-76) = findUnique({where:{slug}}).
-- So BẰNG, phân biệt hoa thường (slug viết HOA ⇒ không có dòng). slug có
-- UNIQUE index product_view_slug_key nên nhiều nhất một dòng; dòng slug NULL
-- không bao giờ khớp. `::text` chỉ để sqlc sinh tham số string thay vì *string
-- (cột nullable) — cột đã là text nên plan không đổi (Index Scan trên
-- product_view_slug_key).
SELECT id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price,
       total_stock, sku_count, avg_rating, review_count, is_flash_sale, flash_sale_price,
       flash_sale_stock, slug, description, thumbnail_url, sold_count, sku_attributes,
       category_path, created_at, updated_at, viewed_at
FROM catalog.product_view
WHERE slug = sqlc.arg(slug)::text
LIMIT 1;
