-- Module trading/refund, phần đọc: port RefundService của Nest
-- (backend/src/modules/refund, 3ed244e). Danh sách có filter nằm ở
-- internal/trading/refund/store_dynamic.go; include của Prisma là truy vấn
-- riêng theo lô.

-- name: YeuCauTheoID :one
-- refundRequest.findUnique({ where: { id } }).
SELECT id, order_id, user_id, reason_code::text AS reason_code, reason_text, evidence_urls, status::text AS status,
       admin_note, payment_id, refunded_amount, provider_refund_id, created_at, processed_at
FROM trading.refund_requests
WHERE id = sqlc.arg(id)::uuid;

-- name: DonCuaYeuCau :many
-- cross-read: trading.orders (chủ: trading/order)
SELECT id, order_number, group_id, status::text AS status, delivered_at, total_price
FROM trading.orders
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DongHangCuaDon :many
-- cross-read: trading.order_items (chủ: trading/order)
-- include: { items: true }: không orderBy.
SELECT id, order_id, sku_id, sku_info, product_img, price, quantity
FROM trading.order_items
WHERE order_id = ANY(sqlc.arg(order_ids)::uuid[]);

-- name: NguoiYeuCau :many
-- cross-read: iam.users (chủ: iam/auth)
SELECT id, email, name FROM iam.users WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: PaymentTheoLo :many
-- cross-read: trading.payments (chủ: trading/payment)
SELECT id, provider::text AS provider, amount, status::text AS status
FROM trading.payments
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: PaymentCuoiCuaNhom :one
-- cross-read: trading.payments (chủ: trading/payment)
-- payment.findFirst({ where: { groupId }, orderBy: createdAt desc }): không
-- khoá phụ, gọi từng dòng như Nest.
SELECT id, provider::text AS provider, amount, status::text AS status
FROM trading.payments
WHERE group_id = sqlc.arg(group_id)::uuid
ORDER BY created_at DESC
LIMIT 1;
