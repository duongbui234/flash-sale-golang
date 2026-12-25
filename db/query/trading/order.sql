-- Module trading/order, phần đọc: port OrderRepository, OrderStatsService và
-- getShopOwner của Nest (backend/src/modules/order, 3ed244e). Danh sách có
-- filter nằm ở internal/trading/order/store_dynamic.go.

-- name: DonTheoID :one
-- order.findUnique({ where: { id } }): cột theo thứ tự model.
SELECT id, order_number, group_id, user_id, shop_id, shop_name, sub_total, shipping_fee, discount, total_price,
       currency_code, shipping_address, status::text AS status, applied_coupon, idempotency_key, version,
       created_at, updated_at, delivered_at
FROM trading.orders
WHERE id = sqlc.arg(id)::uuid;

-- name: DongCuaDon :many
-- include: { items: true }: không orderBy.
SELECT id, order_id, sku_id, sku_info, product_img, price, quantity
FROM trading.order_items
WHERE order_id = ANY(sqlc.arg(order_ids)::uuid[]);

-- name: SkuCuaDong :many
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.products (chủ: catalog/product)
-- resolveSkuMeta (order.repository.ts:50-60).
SELECT ps.id AS sku_id, ps.product_id, p.name AS product_name, ps.attributes
FROM catalog.product_skus ps
JOIN catalog.products p ON p.id = ps.product_id
WHERE ps.id = ANY(sqlc.arg(sku_ids)::uuid[]);

-- name: ShopCuaChu :one
-- cross-read: catalog.shops (chủ: catalog/shop)
-- shop.findUnique({ where: { ownerId } }): owner_id là unique.
SELECT id FROM catalog.shops WHERE owner_id = sqlc.arg(owner_id)::uuid;

-- name: ChuShop :one
-- cross-read: catalog.shops (chủ: catalog/shop)
SELECT owner_id FROM catalog.shops WHERE id = sqlc.arg(id)::uuid;

-- name: LichSuDon :many
-- orderStatusHistory.findMany({ orderBy: createdAt asc }): không khoá phụ.
SELECT id, order_id, from_status::text AS from_status, to_status::text AS to_status, reason, changed_by, metadata, created_at
FROM trading.order_status_histories
WHERE order_id = sqlc.arg(order_id)::uuid
ORDER BY created_at ASC;

-- name: DemDonShop :one
-- Ba order.count của getSellerStats gộp một câu; moc là now - 7 ngày, `gt`.
SELECT count(*) FILTER (WHERE status = 'PAID') AS paid,
       count(*) FILTER (WHERE status = 'PROCESSING') AS processing,
       count(*) FILTER (WHERE status = 'SHIPPED' AND updated_at > sqlc.arg(moc)::timestamp(3)) AS shipped_7d
FROM trading.orders
WHERE shop_id = sqlc.arg(shop_id)::uuid AND status IN ('PAID', 'PROCESSING', 'SHIPPED');

-- ── Chuyển trạng thái (OrderService.transition, SP4b lát 3) ────────────────

-- name: DonDeChuyen :one
-- findOneInTx: không khoá dòng.
SELECT id, order_number, group_id, user_id, shop_id, status::text AS status, version
FROM trading.orders
WHERE id = sqlc.arg(id)::uuid;

-- name: DoiTrangThaiDon :execrows
-- order.updateMany({ where: { id, version } }): 0 dòng là thua version. Nest ghi
-- delivered_at bằng một câu nữa cùng tx; gộp lại không ai thấy khác.
UPDATE trading.orders
SET status = sqlc.arg(sang)::text::trading."OrderStatus", version = version + 1, updated_at = sqlc.arg(luc)::timestamp(3),
    delivered_at = CASE WHEN sqlc.arg(sang)::text = 'DELIVERED' THEN sqlc.arg(luc)::timestamp(3) ELSE delivered_at END
WHERE id = sqlc.arg(id)::uuid AND version = sqlc.arg(version)::int;

-- name: ThemLichSuDon :exec
INSERT INTO trading.order_status_histories (order_id, from_status, to_status, reason, changed_by, metadata, created_at)
VALUES (sqlc.arg(order_id)::uuid, sqlc.arg(tu)::text::trading."OrderStatus", sqlc.arg(sang)::text::trading."OrderStatus",
        sqlc.arg(reason)::text, sqlc.arg(changed_by)::text, sqlc.arg(metadata)::jsonb, sqlc.arg(luc)::timestamp(3));

-- name: CoYeuCauHoanCho :one
-- cross-read: trading.refund_requests (chủ: trading/refund)
SELECT EXISTS (
  SELECT 1 FROM trading.refund_requests WHERE order_id = sqlc.arg(order_id)::uuid AND status = 'PENDING'
)::bool;

-- name: PaymentMoiNhatCuaNhom :one
-- cross-read: trading.payments (chủ: trading/payment)
SELECT id FROM trading.payments
WHERE group_id = sqlc.arg(group_id)::uuid AND user_id = sqlc.arg(user_id)::uuid
ORDER BY created_at DESC
LIMIT 1;

-- name: TaoYeuCauHoanTuDong :one
-- createRefundRequestForCancelledPaidOrder (order.service.ts, spec SP4b §5.5).
INSERT INTO trading.refund_requests (order_id, user_id, reason_code, reason_text, payment_id, created_at)
VALUES (sqlc.arg(order_id)::uuid, sqlc.arg(user_id)::uuid, 'OTHER', sqlc.arg(reason_text)::text,
        sqlc.narg(payment_id)::uuid, sqlc.arg(luc)::timestamp(3))
RETURNING id;

-- ── Hết hạn (OrderExpiryService, SP4b lát 3) ───────────────────────────────

-- name: DonQuaHan :many
-- Khoá các đơn PENDING quá hạn, cũ trước; bỏ qua đơn bên khác (Nest, pod khác,
-- webhook) đang khoá.
SELECT id FROM trading.orders
WHERE status = 'PENDING' AND created_at < sqlc.arg(moc)::timestamp(3)
ORDER BY created_at
LIMIT sqlc.arg(lay)::int
FOR UPDATE SKIP LOCKED;

-- ── Tự hoàn tất (OrderAutoCompleteService, SP4b lát 4) ─────────────────────

-- name: DonDaGiaoQua :many
-- Đơn delivered_at NULL không bao giờ vào đây (NB-148).
SELECT id FROM trading.orders
WHERE status = 'DELIVERED' AND delivered_at < sqlc.arg(moc)::timestamp(3)
ORDER BY delivered_at
LIMIT sqlc.arg(lay)::int;
