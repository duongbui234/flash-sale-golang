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

-- ── Phía ghi (SP4a Task 10, spec SP4 §4.4) ──────────────────────────────────
-- cross-read: catalog.products (chủ: catalog/product)
-- cross-read: catalog.shops (chủ: catalog/shop)
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.inventories (chủ: catalog/stock)
-- cross-read: marketing.flash_sale_items (chủ: flashsale)
-- cross-read: marketing.flash_sale_campaigns (chủ: flashsale)
-- cross-read: catalog.product_images (chủ: catalog/productimage)
-- cross-read: catalog.category_closures (chủ: catalog/category)

-- name: RebuildProductView :exec
-- rebuild(productId) (product-view.service.ts:19-61): INSERT … SELECT … ON
-- CONFLICT, phần SELECT chép NGUYÊN buildProductViewSelectSQL
-- (product-view/helpers/product-view-sql.ts:17-83). MỘT query cho cả rebuild
-- một sản phẩm lẫn backfill (spec tổng §7.7): điều kiện `${forProductId ?
-- 'AND p.id = $1::uuid' : ''}` thành `($1 IS NULL OR p.id = $1::uuid)` —
-- product_id NULL ⇒ backfill mọi sản phẩm. Bên gọi một sản phẩm KHÔNG BAO GIỜ
-- truyền NULL (Ghi.RebuildTx nhận chuỗi). product_id đi dạng TEXT, ép ::uuid
-- phía server như Prisma truyền chuỗi thô (uuid_in nhận hoa, ngoặc nhọn,
-- không gạch; chuỗi hỏng ⇒ 22P02). EXPLAIN của cả hai đường:
-- ghi_integration_test.go TestRebuild_ExplainKhongQuetToanBang.
INSERT INTO catalog.product_view (
    id, name, status, deleted, shop_id, shop_name, category_id,
    min_price, max_price, total_stock, sku_count,
    avg_rating, review_count,
    is_flash_sale, flash_sale_price, flash_sale_stock,
    slug, description, sold_count,
    thumbnail_url, sku_attributes, category_path,
    created_at, updated_at, viewed_at
 )
    SELECT
        p.id, p.name, p.status, p.deleted, p.shop_id,
        s.name AS shop_name, p.category_id,
        sku_agg.min_price, sku_agg.max_price,
        COALESCE(inv_agg.total_stock, 0) AS total_stock,
        COALESCE(sku_agg.sku_count, 0)    AS sku_count,
        p.avg_rating, p.review_count,
        COALESCE(fs.is_flash_sale, false) AS is_flash_sale,
        fs.flash_sale_price, fs.flash_sale_stock,
        p.slug, p.description, p.sold_count,
        img.thumbnail_url,
        attrs.sku_attributes,
        COALESCE(paths.category_path, ARRAY[]::uuid[]) AS category_path,
        p.created_at, p.updated_at, NOW() AS viewed_at
    FROM catalog.products p
    JOIN catalog.shops s ON s.id = p.shop_id
    LEFT JOIN LATERAL (
        SELECT MIN(ps.price)::numeric(19,4) AS min_price,
               MAX(ps.price)::numeric(19,4) AS max_price,
               COUNT(*)::int                 AS sku_count
        FROM catalog.product_skus ps
        WHERE ps.product_id = p.id AND ps.status = 1
    ) sku_agg ON true
    LEFT JOIN LATERAL (
        SELECT SUM(GREATEST(i.total_stock - i.reserved_stock, 0))::int AS total_stock
        FROM catalog.product_skus ps
        JOIN catalog.inventories i ON i.sku_id = ps.id
        WHERE ps.product_id = p.id AND ps.status = 1
    ) inv_agg ON true
    LEFT JOIN LATERAL (
        SELECT (COUNT(*) > 0) AS is_flash_sale,
               MIN(fsi.flash_sale_price)::numeric(19,4)            AS flash_sale_price,
               SUM(fsi.allocated_stock - fsi.sold_count)::int       AS flash_sale_stock
        FROM marketing.flash_sale_items fsi
        JOIN marketing.flash_sale_campaigns c ON c.id = fsi.campaign_id
        JOIN catalog.product_skus ps ON ps.id = fsi.sku_id
        WHERE ps.product_id = p.id
          AND c.status = 'ACTIVE'
          AND NOW() BETWEEN c.start_time AND c.end_time
    ) fs ON true
    LEFT JOIN LATERAL (
        SELECT pi.url AS thumbnail_url
        FROM catalog.product_images pi
        WHERE pi.product_id = p.id AND pi.is_main = true
        LIMIT 1
    ) img ON true
    LEFT JOIN LATERAL (
        SELECT jsonb_object_agg(inner_attrs.key, inner_attrs.value_array) AS sku_attributes
        FROM (
            SELECT kv.attr_key AS key,
                   jsonb_agg(DISTINCT kv.attr_val) AS value_array
            FROM catalog.product_skus ps2,
                 jsonb_each_text(ps2.attributes) AS kv(attr_key, attr_val)
            WHERE ps2.product_id = p.id AND ps2.status = 1
            GROUP BY kv.attr_key
        ) inner_attrs
    ) attrs ON true
    LEFT JOIN LATERAL (
        SELECT array_agg(cc.ancestor_id ORDER BY cc.depth DESC) AS category_path
        FROM catalog.category_closures cc
        WHERE cc.descendant_id = p.category_id
    ) paths ON true
    WHERE p.deleted = 0
      AND (sqlc.narg(product_id)::text IS NULL OR p.id = sqlc.narg(product_id)::text::uuid)
 ON CONFLICT (id) DO UPDATE SET
    name             = EXCLUDED.name,
    status           = EXCLUDED.status,
    deleted          = EXCLUDED.deleted,
    shop_id          = EXCLUDED.shop_id,
    shop_name        = EXCLUDED.shop_name,
    category_id      = EXCLUDED.category_id,
    min_price        = EXCLUDED.min_price,
    max_price        = EXCLUDED.max_price,
    total_stock      = EXCLUDED.total_stock,
    sku_count        = EXCLUDED.sku_count,
    avg_rating       = EXCLUDED.avg_rating,
    review_count     = EXCLUDED.review_count,
    is_flash_sale    = EXCLUDED.is_flash_sale,
    flash_sale_price = EXCLUDED.flash_sale_price,
    flash_sale_stock = EXCLUDED.flash_sale_stock,
    slug             = EXCLUDED.slug,
    description      = EXCLUDED.description,
    sold_count       = EXCLUDED.sold_count,
    thumbnail_url    = EXCLUDED.thumbnail_url,
    sku_attributes   = EXCLUDED.sku_attributes,
    category_path    = EXCLUDED.category_path,
    updated_at       = EXCLUDED.updated_at,
    viewed_at        = NOW();

-- name: DanhDauXoaProductView :execrows
-- markDeleted (product-view.service.ts:136-148) = productView.update({where:
-- {id}, data: {deleted: 1, viewedAt: new Date()}}): @updatedAt ⇒ updated_at
-- cùng đồng hồ app. 0 dòng = P2025 (bên gọi bỏ qua).
UPDATE catalog.product_view
SET deleted = 1, viewed_at = sqlc.arg(luc), updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid;

-- name: KiemDiemProductView :exec
-- Ép giá trị avgRating (văn bản thập phân của Prisma.Decimal) sang
-- numeric(3,2) của cột avg_rating TRƯỚC khi UPDATE: Prisma gửi tham số qua
-- statement không tên nên Postgres luôn gập phép ép lúc plan ⇒ tràn (≥ 9.995,
-- Infinity) lỗi kể cả khi WHERE không khớp dòng nào. pgx cache statement
-- (plan generic sau vài lần) sẽ chỉ ép theo từng dòng, nên ép riêng ở đây.
SELECT sqlc.narg(avg)::text::numeric(3,2);

-- name: CapNhatDiemProductView :execrows
-- applyRatingUpdate (product-view.service.ts:105-118) = productView.update({
-- where: {id}, data: {avgRating, reviewCount, viewedAt: new Date()}}).
-- reviewCount của Prisma Int: số (đã cắt phần lẻ) ⇒ set; object một phép
-- {set|increment|decrement|multiply|divide} ⇒ phép trên cột; undefined ⇒ giữ.
-- Phép tính ở Postgres theo từng dòng (tràn int4, chia 0 chỉ lỗi khi có dòng).
-- 0 dòng = P2025 (bên gọi rebuild).
UPDATE catalog.product_view
SET avg_rating   = sqlc.narg(avg)::text::numeric,
    review_count = CASE sqlc.arg(phep)::text
        WHEN 'set' THEN sqlc.arg(n)::int
        WHEN 'increment' THEN review_count + sqlc.arg(n)::int
        WHEN 'decrement' THEN review_count - sqlc.arg(n)::int
        WHEN 'multiply' THEN review_count * sqlc.arg(n)::int
        WHEN 'divide' THEN review_count / sqlc.arg(n)::int
        ELSE review_count
    END,
    viewed_at    = sqlc.arg(luc),
    updated_at   = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid;

-- name: TinhTonKhoProductView :one
-- applyStockUpdate (product-view.service.ts:121-126), chép nguyên.
SELECT COALESCE(SUM(GREATEST(i.total_stock - i.reserved_stock, 0))::int, 0)::int AS total_stock
FROM catalog.product_skus ps
JOIN catalog.inventories i ON i.sku_id = ps.id
WHERE ps.product_id = sqlc.narg(product_id)::text::uuid AND ps.status = 1;

-- name: CapNhatTonKhoProductView :execrows
-- applyStockUpdate (product-view.service.ts:129-133) = productView.update({
-- where: {id}, data: {totalStock, viewedAt: new Date()}}). 0 dòng = P2025.
UPDATE catalog.product_view
SET total_stock = sqlc.arg(total_stock), viewed_at = sqlc.arg(luc), updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid;

-- name: LoIDProductDungLai :many
-- rebuildAll (product-view.service.ts:86-96): một lô id theo con trỏ. sau NULL ⇒ lô đầu. lo là
-- batchSize của khách dưới dạng văn bản, để Postgres ép như với tham số của Prisma: "1_0" và
-- "0x10" chạy, "2.5" và "abc" lỗi, NULL là không giới hạn.
SELECT p.id::text FROM catalog.products p
WHERE p.deleted = 0 AND (sqlc.narg(sau)::text IS NULL OR p.id > sqlc.narg(sau)::text::uuid)
ORDER BY p.id ASC LIMIT sqlc.narg(lo)::text::bigint;
