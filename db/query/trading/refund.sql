-- Module trading/refund: port RefundService của Nest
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

-- ── Tạo, huỷ, duyệt, từ chối (SP4b lát 5) ──────────────────────────────────

-- name: DonDeXinHoan :one
-- cross-read: trading.orders (chủ: trading/order)
SELECT user_id, group_id, status::text AS status, delivered_at FROM trading.orders WHERE id = sqlc.arg(id)::uuid;

-- name: PaymentDeHoan :one
-- cross-read: trading.payments (chủ: trading/payment)
SELECT id, status::text AS status
FROM trading.payments
WHERE group_id = sqlc.arg(group_id)::uuid AND user_id = sqlc.arg(user_id)::uuid
ORDER BY created_at DESC
LIMIT 1;

-- name: DaCoYeuCau :one
SELECT EXISTS (SELECT 1 FROM trading.refund_requests
               WHERE order_id = sqlc.arg(order_id)::uuid AND status IN ('PENDING', 'APPROVED', 'REJECTED'));

-- name: ThemYeuCau :one
INSERT INTO trading.refund_requests (order_id, user_id, reason_code, reason_text, evidence_urls, payment_id, created_at)
VALUES (sqlc.arg(order_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(reason_code)::text::trading."RefundReasonCode",
        sqlc.arg(reason_text)::text, sqlc.arg(evidence_urls)::text[], sqlc.arg(payment_id)::uuid, sqlc.arg(luc)::timestamp(3))
RETURNING id, order_id, user_id, reason_code::text AS reason_code, reason_text, evidence_urls, status::text AS status,
          admin_note, payment_id, refunded_amount, provider_refund_id, created_at, processed_at;

-- name: TrangThaiDeHuy :one
-- cross-read: trading.orders (chủ: trading/order)
SELECT r.status::text AS status, o.status::text AS don
FROM trading.refund_requests r JOIN trading.orders o ON o.id = r.order_id
WHERE r.id = sqlc.arg(id)::uuid AND r.user_id = sqlc.arg(user_id)::uuid;

-- name: HuyYeuCau :one
UPDATE trading.refund_requests
SET status = 'CANCELLED', processed_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND user_id = sqlc.arg(user_id)::uuid AND status = 'PENDING'
RETURNING id, order_id, user_id, reason_code::text AS reason_code, reason_text, evidence_urls, status::text AS status,
          admin_note, payment_id, refunded_amount, provider_refund_id, created_at, processed_at;

-- name: DuyetYeuCau :one
-- Không kiểm lại PENDING, như Nest. admin_note NULL ⇒ giữ cột.
UPDATE trading.refund_requests
SET status = 'APPROVED', admin_user_id = sqlc.arg(admin_user_id)::uuid, admin_note = coalesce(sqlc.narg(admin_note)::text, admin_note),
    payment_id = sqlc.arg(payment_id)::uuid, refunded_amount = sqlc.arg(refunded_amount)::numeric,
    provider_refund_id = sqlc.narg(provider_refund_id)::text, processed_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid
RETURNING id, order_id, user_id, reason_code::text AS reason_code, reason_text, evidence_urls, status::text AS status,
          admin_note, payment_id, refunded_amount, provider_refund_id, created_at, processed_at;

-- name: TuChoiYeuCau :one
UPDATE trading.refund_requests
SET status = 'REJECTED', admin_user_id = sqlc.arg(admin_user_id)::uuid, admin_note = sqlc.arg(admin_note)::text,
    processed_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND status = 'PENDING'
RETURNING id, order_id, user_id, reason_code::text AS reason_code, reason_text, evidence_urls, status::text AS status,
          admin_note, payment_id, refunded_amount, provider_refund_id, created_at, processed_at;
