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
