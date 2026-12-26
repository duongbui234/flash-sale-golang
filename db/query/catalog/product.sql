-- db/query/catalog/product.sql
-- Module catalog/product (chủ bảng catalog.products, product_attributes,
-- attribute_values, product_skus — db/ownership.yaml).
-- cross-read: catalog.inventories (chủ: catalog/stock)
-- cross-read: catalog.shops (chủ: catalog/shop)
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

-- ── Lát 3e: ghi sản phẩm (spec docs/superpowers/specs/2026-12-12-sp3e-product-ghi.md) ──
-- Câu chép theo SQL Prisma 7.8 phát cho product.repository.ts (chụp bằng client
-- thật trên DB thử). id/path param đi dạng TEXT rồi ép phía server: PG uuid_in
-- quyết định hợp lệ như Prisma ("abc" ⇒ 22P02 ⇒ 500). Chuỗi đã thay surrogate
-- lẻ bằng U+FFFD (pg của Node làm vậy), số int4 ngoài miền service chặn TRƯỚC
-- câu lệnh (Prisma lỗi lúc bind, không tốn nextval), numeric quá miền để PG báo.

-- name: ShopDangBanCuaChu :many
-- cross-read: catalog.shops (chủ: catalog/shop)
-- shop.repository.ts:17-21 findFirst {ownerId, status: 1}: không lọc deleted.
SELECT id FROM catalog.shops
WHERE owner_id = sqlc.arg(owner_id)::text::uuid AND status = 1
LIMIT 1;

-- name: ShopTheoIDChoSanPham :many
-- cross-read: catalog.shops (chủ: catalog/shop)
-- shop.repository.ts:23-25 findUnique {id}: mọi status, mọi deleted.
SELECT id FROM catalog.shops
WHERE id = sqlc.arg(id)::text::uuid
LIMIT 1;

-- name: SanPhamGhiTonTai :many
-- findOne (product.repository.ts:145-165): ca_da_xoa = includeDeleted. Chỉ cần
-- biết có dòng; tên thuộc tính đọc riêng (TenThuocTinhSanPham) cho addSku.
SELECT id FROM catalog.products
WHERE id = sqlc.arg(id)::text::uuid AND (sqlc.arg(ca_da_xoa)::bool OR deleted = 0)
LIMIT 1;

-- name: TenThuocTinhSanPham :many
SELECT name FROM catalog.product_attributes
WHERE product_id = sqlc.arg(product_id)
ORDER BY "position" ASC;

-- name: ThemSanPham :exec
-- id, slug sinh phía app (uuidv7 + generateProductSlug); created_at = updated_at
-- = đồng hồ app như Prisma (@default(now()) và @updatedAt đều phía client).
-- star_distribution, status, deleted, review_count, sold_count để default DB
-- (Prisma gửi đúng các giá trị default đó).
INSERT INTO catalog.products (id, shop_id, category_id, name, slug, description, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(shop_id), sqlc.arg(category_id)::text::uuid, sqlc.arg(name), sqlc.arg(slug),
        sqlc.narg(description), sqlc.arg(luc), sqlc.arg(luc));

-- name: ThemThuocTinh :one
INSERT INTO catalog.product_attributes (product_id, name, "position")
VALUES (sqlc.arg(product_id), sqlc.arg(name), sqlc.arg(position))
RETURNING id;

-- name: ThemGiaTriThuocTinh :exec
-- Prisma gộp nhiều giá trị vào MỘT INSERT nhiều dòng; gọi lần lượt từng dòng
-- theo đúng thứ tự cho cùng chuỗi nextval.
INSERT INTO catalog.attribute_values (attribute_id, value, "position")
VALUES (sqlc.arg(attribute_id), sqlc.arg(value), sqlc.arg(position));

-- name: ThemSku :one
INSERT INTO catalog.product_skus (product_id, sku, price, original_price, attributes)
VALUES (sqlc.arg(product_id), sqlc.arg(sku), sqlc.arg(price), sqlc.arg(original_price), sqlc.arg(attributes)::jsonb)
RETURNING id;

-- name: ThemTonKhoSku :one
-- Ghi catalog.inventories (chủ: catalog/stock): catalog/product là writer
-- insert (db/ownership.yaml, nested create của product.repository.ts).
INSERT INTO catalog.inventories (sku_id, total_stock, created_at, updated_at)
VALUES (sqlc.arg(sku_id), sqlc.arg(total_stock), sqlc.arg(luc), sqlc.arg(luc))
RETURNING id;

-- name: LaySanPhamGhi :many
-- 16 cột theo thứ tự model Prisma (đọc lại sau create, và update rỗng).
SELECT id, shop_id, category_id, name, slug, description, status, deleted, avg_rating,
       review_count, star_distribution, rating_updated_at, sold_count, created_at, updated_at, deleted_at
FROM catalog.products
WHERE id = sqlc.arg(id)::text::uuid
LIMIT 1;

-- name: ListThuocTinhKhongSapXep :many
-- include của create: KHÔNG ORDER BY (thứ tự heap như Prisma).
SELECT id, product_id, name, "position"
FROM catalog.product_attributes
WHERE product_id = sqlc.arg(product_id);

-- name: ListGiaTriKhongSapXep :many
-- include values của create/addAttribute: KHÔNG ORDER BY.
SELECT id, attribute_id, value, "position"
FROM catalog.attribute_values
WHERE attribute_id = ANY(sqlc.arg(attribute_ids)::uuid[]);

-- name: SuaSanPham :many
-- update (product.repository.ts updateInTx): chỉ SET cột có trong thân, cộng
-- updated_at (@updatedAt). Thân rỗng ⇒ service đọc LaySanPhamGhi, không UPDATE.
UPDATE catalog.products SET
    name = CASE WHEN sqlc.arg(co_name)::bool THEN sqlc.arg(name)::text ELSE name END,
    description = CASE WHEN sqlc.arg(co_description)::bool THEN sqlc.narg(description)::text ELSE description END,
    category_id = CASE WHEN sqlc.arg(co_category)::bool THEN sqlc.narg(category_id)::text::uuid ELSE category_id END,
    updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid
RETURNING id, shop_id, category_id, name, slug, description, status, deleted, avg_rating,
       review_count, star_distribution, rating_updated_at, sold_count, created_at, updated_at, deleted_at;

-- name: DatTrangThaiSkuCuaSanPham :execrows
-- updateMany skus của softDelete (status 0) và restore (status 1).
UPDATE catalog.product_skus SET status = sqlc.arg(status)
WHERE product_id = sqlc.arg(product_id)::text::uuid;

-- name: DatXoaSanPham :many
-- softDelete: deleted 1, deleted_at = updated_at = đồng hồ app; restore:
-- deleted 0, deleted_at NULL.
UPDATE catalog.products SET deleted = sqlc.arg(deleted), deleted_at = sqlc.narg(deleted_at), updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid
RETURNING id, shop_id, category_id, name, slug, description, status, deleted, avg_rating,
       review_count, star_distribution, rating_updated_at, sold_count, created_at, updated_at, deleted_at;

-- name: SkuCuaSanPhamTonTai :many
-- findSkuByIdAndProduct (findFirst {id: skuId, productId}).
SELECT id FROM catalog.product_skus
WHERE id = sqlc.arg(sku_id)::text::uuid AND product_id = sqlc.arg(product_id)::text::uuid
LIMIT 1;

-- name: SuaSku :execrows
-- updateSku: chỉ SET cột có trong thân (không có updated_at trên product_skus).
UPDATE catalog.product_skus SET
    price = CASE WHEN sqlc.arg(co_price)::bool THEN sqlc.arg(price)::numeric ELSE price END,
    original_price = CASE WHEN sqlc.arg(co_original_price)::bool THEN sqlc.arg(original_price)::numeric ELSE original_price END,
    status = CASE WHEN sqlc.arg(co_status)::bool THEN sqlc.arg(status)::int4 ELSE status END
WHERE id = sqlc.arg(id);

-- name: LaySkuGhi :many
SELECT id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count
FROM catalog.product_skus
WHERE id = sqlc.arg(id)
LIMIT 1;

-- name: LayThuocTinhGhi :many
SELECT id, product_id, name, "position"
FROM catalog.product_attributes
WHERE id = sqlc.arg(id)
LIMIT 1;

-- name: TimSku :many
-- cross-read: catalog.shops (chủ: catalog/shop)
-- GET /products/skus/search (SP5 lát 1): searchSkus của product.repository.ts.
-- Không lọc products.status và shops.deleted, như Nest (NB-164). tu đi thẳng vào
-- ILIKE nên %, _, \ là ký tự đại diện (NB-163). sku là UNIQUE nên thứ tự xác định.
SELECT s.id, s.sku, s.price, s.original_price, s.attributes, p.id AS product_id, p.name AS product_name
FROM catalog.product_skus s
JOIN catalog.products p ON p.id = s.product_id
JOIN catalog.shops h ON h.id = p.shop_id
WHERE s.status = 1 AND p.deleted = 0 AND h.status = 1
  AND (sqlc.narg(tu)::text IS NULL OR s.sku ILIKE '%' || sqlc.narg(tu)::text || '%'
       OR p.name ILIKE '%' || sqlc.narg(tu)::text || '%')
ORDER BY p.name ASC, s.sku ASC
LIMIT sqlc.arg(gioi_han)::int;
