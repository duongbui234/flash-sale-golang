-- Module trading/cart: port CartService và CartValidationService của Nest
-- (backend/src/modules/cart, 3ed244e). created_at, updated_at là đồng hồ app
-- cắt ms (Prisma @default(now()), @updatedAt); id do uuid_generate_v7().

-- name: GioActive :one
-- prisma.cart.findFirst({ where: { userId, status: ACTIVE } }): không orderBy.
SELECT id, user_id, status::text AS status, updated_at
FROM trading.carts
WHERE user_id = sqlc.arg(user_id)::uuid AND status = 'ACTIVE'
LIMIT 1;

-- name: TaoGio :one
INSERT INTO trading.carts (user_id, status, created_at, updated_at)
VALUES (sqlc.arg(user_id)::uuid, 'ACTIVE', sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3))
RETURNING id, user_id, status::text AS status, updated_at;

-- name: GioTheoID :one
SELECT id, user_id, status::text AS status, updated_at
FROM trading.carts
WHERE id = sqlc.arg(id)::uuid;

-- name: DongCuaGio :many
-- cartItem.findMany({ orderBy: createdAt asc }): không khoá phụ.
SELECT id, cart_id, shop_id, shop_name, sku_id, sku_info, product_img, price, quantity, is_selected, version
FROM trading.cart_items
WHERE cart_id = sqlc.arg(cart_id)::uuid
ORDER BY created_at ASC;

-- name: DongDaChon :many
-- cartItem.findMany({ where: { cartId, isSelected: true } }): không orderBy.
SELECT id, cart_id, shop_id, shop_name, sku_id, sku_info, product_img, price, quantity, is_selected, version
FROM trading.cart_items
WHERE cart_id = sqlc.arg(cart_id)::uuid AND is_selected = true;

-- name: DongKemGio :one
-- cartItem.findUnique({ where: { id }, include: { cart: true } }).
SELECT i.id, i.cart_id, i.sku_id, c.user_id, c.status::text AS status
FROM trading.cart_items i
JOIN trading.carts c ON c.id = i.cart_id
WHERE i.id = sqlc.arg(id)::uuid;

-- name: DongTheoSku :one
-- cartItem.findFirst({ where: { cartId, skuId } }): không orderBy.
SELECT id, quantity, version
FROM trading.cart_items
WHERE cart_id = sqlc.arg(cart_id)::uuid AND sku_id = sqlc.arg(sku_id)::uuid
LIMIT 1;

-- name: DemDong :one
SELECT count(*) FROM trading.cart_items WHERE cart_id = sqlc.arg(cart_id)::uuid;

-- name: SkuDeBan :one
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.products (chủ: catalog/product)
-- cross-read: catalog.shops (chủ: catalog/shop)
-- cross-read: catalog.inventories (chủ: catalog/stock)
-- productSku.findUnique include product.shop và inventory.
SELECT k.id, p.shop_id, s.name AS shop_name, k.price, k.attributes, k.status,
       p.status AS sp_status, p.deleted AS sp_deleted, s.status AS shop_status, s.deleted AS shop_deleted,
       i.total_stock, i.reserved_stock
FROM catalog.product_skus k
JOIN catalog.products p ON p.id = k.product_id
JOIN catalog.shops s ON s.id = p.shop_id
LEFT JOIN catalog.inventories i ON i.sku_id = k.id
WHERE k.id = sqlc.arg(id)::uuid;

-- name: SkuDeBanTheoLo :many
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.products (chủ: catalog/product)
-- cross-read: catalog.shops (chủ: catalog/shop)
-- cross-read: catalog.inventories (chủ: catalog/stock)
-- productSku.findMany({ where: { id: { in } } }) của validateCart.
SELECT k.id, p.shop_id, s.name AS shop_name, k.price, k.attributes, k.status,
       p.status AS sp_status, p.deleted AS sp_deleted, s.status AS shop_status, s.deleted AS shop_deleted,
       i.total_stock, i.reserved_stock
FROM catalog.product_skus k
JOIN catalog.products p ON p.id = k.product_id
JOIN catalog.shops s ON s.id = p.shop_id
LEFT JOIN catalog.inventories i ON i.sku_id = k.id
WHERE k.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: TonCuaSku :one
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.inventories (chủ: catalog/stock)
-- Sửa số lượng chỉ đọc SKU và tồn kho (không kiểm sản phẩm, shop: NB-118).
SELECT k.id, i.total_stock, i.reserved_stock
FROM catalog.product_skus k
LEFT JOIN catalog.inventories i ON i.sku_id = k.id
WHERE k.id = sqlc.arg(id)::uuid;

-- name: ThemDong :exec
INSERT INTO trading.cart_items
    (cart_id, shop_id, shop_name, sku_id, sku_info, product_img, price, quantity, is_selected, version, created_at, updated_at)
VALUES (sqlc.arg(cart_id)::uuid, sqlc.arg(shop_id)::uuid, sqlc.arg(shop_name)::text, sqlc.arg(sku_id)::uuid,
        sqlc.arg(sku_info)::jsonb, NULL, sqlc.arg(price)::numeric, sqlc.arg(quantity)::int, true, 0,
        sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3));

-- name: DatSoLuong :execrows
-- updateMany({ where: { id, version } }): 0 dòng ⇒ xung đột version.
UPDATE trading.cart_items
SET quantity = sqlc.arg(quantity)::int, version = version + 1, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND version = sqlc.arg(phien_ban)::int;

-- name: DatChon :execrows
UPDATE trading.cart_items
SET is_selected = sqlc.arg(is_selected)::bool, version = version + 1, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND version = sqlc.arg(phien_ban)::int;

-- name: XoaDong :execrows
DELETE FROM trading.cart_items WHERE id = sqlc.arg(id)::uuid;

-- name: XoaHetDong :exec
DELETE FROM trading.cart_items WHERE cart_id = sqlc.arg(cart_id)::uuid;
