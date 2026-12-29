-- db/query/flashsale/flashsale_mua.sql
-- Đường mua flash sale: port createOrderInTx của flash-sale-order.service.ts (Nest b3212fc).
-- Id đơn và dòng hàng do DEFAULT uuid_generate_v7() sinh; giờ là đồng hồ app.
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.products (chủ: catalog/product)
-- cross-read: catalog.shops (chủ: catalog/shop)

-- name: ItemDeMua :one
-- flashSaleItem.findUnique kèm sku.product, rồi shop.findUnique (không còn shop ⇒ tên rỗng).
SELECT i.id, i.flash_sale_price, s.product_id, s.price AS gia_goc, s.attributes, p.name AS ten_san_pham, p.shop_id,
       COALESCE(sh.name, '')::text AS ten_shop
FROM marketing.flash_sale_items i
JOIN catalog.product_skus s ON s.id = i.sku_id
JOIN catalog.products p ON p.id = s.product_id
LEFT JOIN catalog.shops sh ON sh.id = p.shop_id
WHERE i.campaign_id = sqlc.arg(campaign_id)::text::uuid AND i.sku_id = sqlc.arg(sku_id)::text::uuid;

-- name: TaoDonFlash :one
INSERT INTO trading.orders (order_number, group_id, user_id, shop_id, shop_name, sub_total, shipping_fee, discount, total_price,
                            currency_code, shipping_address, status, idempotency_key, created_at, updated_at)
VALUES (sqlc.arg(order_number)::text, sqlc.arg(group_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(shop_id)::uuid,
        sqlc.arg(shop_name)::text, sqlc.arg(tong)::numeric, 0, 0, sqlc.arg(tong)::numeric, 'VND', '{}', 'PENDING',
        sqlc.arg(idempotency_key)::text, sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3))
RETURNING id, order_number, group_id, user_id, shop_id, shop_name, sub_total, shipping_fee, discount, total_price,
          currency_code, shipping_address, status::text AS status, applied_coupon, idempotency_key, version,
          created_at, updated_at, delivered_at;

-- name: ThemDongFlash :one
INSERT INTO trading.order_items (order_id, sku_id, sku_info, price, quantity)
VALUES (sqlc.arg(order_id)::uuid, sqlc.arg(sku_id)::text::uuid, sqlc.arg(sku_info)::jsonb, sqlc.arg(price)::numeric, sqlc.arg(quantity)::int)
RETURNING id, order_id, sku_id, sku_info, product_img, price, quantity;

-- name: CongDaBan :exec
-- Quá suất cấp thì CHECK sold_count <= allocated_stock chặn: transaction huỷ, trả suất.
UPDATE marketing.flash_sale_items SET sold_count = sold_count + sqlc.arg(so)::int, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid;

-- name: BanSuat :execrows
-- reserved sang sold. Cột không có CHECK nên có thể âm, như Nest (NB). 0 dòng: SKU không có dòng kho.
UPDATE catalog.inventories
SET flash_sale_reserved = flash_sale_reserved - sqlc.arg(so)::int,
    flash_sale_sold = flash_sale_sold + sqlc.arg(so)::int,
    updated_at = sqlc.arg(luc)::timestamp(3)
WHERE sku_id = sqlc.arg(sku_id)::text::uuid;
