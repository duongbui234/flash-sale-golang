-- db/query/catalog/product.sql
-- Module catalog/product (chủ bảng catalog.products, product_attributes,
-- attribute_values, product_skus — db/ownership.yaml).
-- cross-read: catalog.inventories (chủ: catalog/stock)
--
-- Năm query của route GET /api/v1/products/{idOrSlug} (spec SP1 §11.B): port
-- findAttributesAndSkus (product.repository.ts:188-200). Prisma 7.8 không bật
-- relationJoins nên phát ĐÚNG 5 SELECT riêng, không JOIN (KS1b mảng detail
-- §2.2, bản sửa C6; chụp lại nguyên văn bằng scripts/probe/
-- p-product-detail-sql.mjs). Giữ đúng dạng predicate và ORDER BY của từng câu;
-- chỉ bỏ `OFFSET 0` và viết `= $1` thay `IN ($1)`, `= ANY($1)` thay
-- `IN ($1,…,$n)` — EXPLAIN cho cùng plan (KS1b §2.2 "Plan").
--
-- Dòng view (25 key đầu của response) KHÔNG đọc ở đây: catalog.product_view
-- thuộc catalog/productview, product đọc qua productview.Reader (S23).

-- name: GetLiveProductID :one
-- Q1: `WHERE (id = $1 AND deleted = $2) LIMIT $3 OFFSET $4` với [id, 0, 1, 0].
-- Chỉ lọc deleted = 0: KHÔNG xét products.status, KHÔNG xét shop. Không có
-- dòng (product đã xoá mà view còn sống) ⇒ service trả attributes: [], skus: [].
-- id là view.id (uuid thật) nên không cần đi dạng text.
SELECT id FROM catalog.products
WHERE id = sqlc.arg(id) AND deleted = 0
LIMIT 1;

-- name: ListAttributesForDetail :many
-- Q2: `WHERE product_id IN ($1) ORDER BY position ASC OFFSET $2`. 4 cột theo
-- thứ tự model Prisma. Không tie-break: hai attribute trùng position thì thứ
-- tự do PG quyết định, như Nest (dev không có ca trùng).
SELECT id, product_id, name, "position"
FROM catalog.product_attributes
WHERE product_id = sqlc.arg(product_id)
ORDER BY "position" ASC;

-- name: ListSkusForDetail :many
-- Q3: `WHERE product_id IN ($1) OFFSET $2` — CỐ Ý KHÔNG ORDER BY (S6). Thứ tự
-- skus là thứ tự plan của PG trả: Index Scan trên
-- product_skus_product_id_status_idx (product_id, status) thì status 0 trước
-- status 1, trong mỗi nhóm theo TID; seq scan thì theo heap. FE thêm SKU
-- active ĐẦU TIÊN vào giỏ, nên Go phải ra y hệt Nest trên cùng DB: cùng dạng
-- predicate ⇒ cùng plan ⇒ cùng thứ tự. Thêm ORDER BY hay sort lại ở Go là
-- lệch hợp đồng (store_integration_test so với câu nguyên văn của Prisma).
-- Không lọc status: SKU tắt vẫn trả.
SELECT id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count
FROM catalog.product_skus
WHERE product_id = sqlc.arg(product_id);

-- name: ListAttributeValuesForDetail :many
-- Q4: `WHERE attribute_id IN ($1,…,$n) ORDER BY position ASC OFFSET $n+1`,
-- một câu cho MỌI attribute của sản phẩm. Service gom theo attribute_id và giữ
-- thứ tự dòng của câu này. Service không gọi khi sản phẩm không có attribute
-- (Prisma vẫn phát `IN (NULL)`, kết quả như nhau).
SELECT id, attribute_id, value, "position"
FROM catalog.attribute_values
WHERE attribute_id = ANY(sqlc.arg(attribute_ids)::uuid[])
ORDER BY "position" ASC;

-- name: ListInventoriesForDetail :many
-- cross-read: catalog.inventories (chủ: catalog/stock)
-- Q5: `WHERE sku_id IN ($1,…,$n) OFFSET $n+1`, không ORDER BY — thứ tự không
-- ảnh hưởng output: service ghép 1-1 theo sku_id (UNIQUE inventories_sku_id_key),
-- SKU không có dòng ⇒ inventory: null. 10 cột theo thứ tự model Prisma.
SELECT id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock,
       flash_sale_reserved, flash_sale_sold, created_at, updated_at
FROM catalog.inventories
WHERE sku_id = ANY(sqlc.arg(sku_ids)::uuid[]);
