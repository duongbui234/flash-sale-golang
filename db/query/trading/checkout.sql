-- Module trading/checkout: port CheckoutController và CheckoutService của Nest
-- (backend/src/modules/checkout, 3ed244e).

-- name: GioDangDung :one
-- cross-read: trading.carts (chủ: trading/cart)
-- preview-discount đọc thẳng giỏ ACTIVE, không tạo mới (checkout.controller.ts:94).
SELECT id FROM trading.carts
WHERE user_id = sqlc.arg(user_id)::uuid AND status = 'ACTIVE'
LIMIT 1;

-- name: DongDeTinhTien :many
-- cross-read: trading.cart_items (chủ: trading/cart)
-- cartItem.findMany({ where: { cartId, isSelected: true } }): không orderBy.
SELECT shop_id, price, quantity FROM trading.cart_items
WHERE cart_id = sqlc.arg(cart_id)::uuid AND is_selected = true;

-- ── Đặt hàng (CheckoutService.checkout, SP4b lát 3) ────────────────────────

-- name: DonTheoTienToKhoa :many
-- cross-read: trading.orders (chủ: trading/order)
-- order.findMany({ where: { idempotencyKey: { startsWith } } }): Prisma không
-- thoát "%", "_" trong khoá; bên gọi lọc lại cho đúng cả chuỗi. Không orderBy.
SELECT id, order_number, group_id, user_id, shop_id, shop_name, sub_total, shipping_fee, discount, total_price,
       currency_code, shipping_address, status::text AS status, applied_coupon, idempotency_key, version,
       created_at, updated_at, delivered_at
FROM trading.orders
WHERE idempotency_key LIKE sqlc.arg(mau)::text;

-- name: DongCuaCacDon :many
-- cross-read: trading.order_items (chủ: trading/order)
SELECT id, order_id, sku_id, sku_info, product_img, price, quantity
FROM trading.order_items
WHERE order_id = ANY(sqlc.arg(order_ids)::uuid[]);

-- name: ThemDon :one
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, shipping_fee, discount, total_price,
                            shipping_address, applied_coupon, idempotency_key, created_at, updated_at)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(order_number)::text, sqlc.arg(group_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(shop_id)::uuid,
        sqlc.arg(shop_name)::text, sqlc.arg(sub_total)::numeric, sqlc.arg(shipping_fee)::numeric, sqlc.arg(discount)::numeric,
        sqlc.arg(total_price)::numeric, sqlc.arg(shipping_address)::jsonb, sqlc.narg(applied_coupon)::text,
        sqlc.arg(idempotency_key)::text, sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3))
RETURNING id, order_number, group_id, user_id, shop_id, shop_name, sub_total, shipping_fee, discount, total_price,
          currency_code, shipping_address, status::text AS status, applied_coupon, idempotency_key, version,
          created_at, updated_at, delivered_at;

-- name: ThemDongDon :many
-- Các mảng cùng độ dài, mỗi vị trí một dòng hàng. product_imgs là văn bản JSON
-- (chuỗi hay null) vì mảng text không mang được NULL.
INSERT INTO trading.order_items (order_id, sku_id, sku_info, product_img, price, quantity)
SELECT sqlc.arg(order_id)::uuid, d.sku_id, d.sku_info::jsonb, d.product_img::jsonb #>> '{}', d.price, d.quantity
FROM (SELECT unnest(sqlc.arg(sku_ids)::uuid[]) AS sku_id, unnest(sqlc.arg(sku_infos)::text[]) AS sku_info,
             unnest(sqlc.arg(product_imgs)::text[]) AS product_img, unnest(sqlc.arg(prices)::numeric[]) AS price,
             unnest(sqlc.arg(quantities)::int[]) AS quantity) AS d
RETURNING id, order_id, sku_id, sku_info, product_img, price, quantity;

-- name: XoaDongDaDat :exec
DELETE FROM trading.cart_items WHERE cart_id = sqlc.arg(cart_id)::uuid AND is_selected = true;
