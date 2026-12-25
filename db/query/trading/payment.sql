-- Module trading/payment, phần đọc: port PaymentRepository của Nest
-- (backend/src/modules/payment, 3ed244e). Danh sách admin có filter nằm ở
-- internal/trading/payment/store_dynamic.go.

-- name: PaymentTheoID :one
-- payment.findUnique({ where: { id } }): cột theo thứ tự model.
SELECT id, group_id, user_id, amount, refunded_amount, currency_code, provider::text AS provider, provider_txn_id,
       status::text AS status, paid_at, expired_at, failed_at, refunded_at, metadata, failure_code, version,
       created_at, updated_at
FROM trading.payments
WHERE id = sqlc.arg(id)::uuid;

-- name: GiaoDichCuaPayment :many
-- paymentTransaction.findMany({ orderBy: createdAt desc }): không khoá phụ.
SELECT id, payment_id, type::text AS type, status::text AS status, amount, provider_ref, provider_code, error_message,
       raw_request, raw_response, created_at
FROM trading.payment_transactions
WHERE payment_id = sqlc.arg(payment_id)::uuid
ORDER BY created_at DESC;

-- ── Webhook (PaymentService.handleWebhook, SP4b lát 3) ─────────────────────

-- name: DonCuaNhom :many
-- cross-read: trading.orders (chủ: trading/order)
-- order.findMany({ where: { groupId } }): không orderBy.
SELECT id, status::text AS status
FROM trading.orders
WHERE group_id = sqlc.arg(group_id)::uuid;

-- name: HongPaymentNhomRong :exec
-- Không tăng version, như Nest.
UPDATE trading.payments
SET status = 'FAILED', failed_at = sqlc.arg(luc)::timestamp(3), failure_code = 'NO_ORDERS_FOUND',
    updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND status = 'PENDING';

-- name: ChotPayment :execrows
-- PENDING sang COMPLETED hay FAILED: 0 dòng là thua cron hết hạn hay một IPN
-- khác. Tham số NULL ⇒ giữ cột.
UPDATE trading.payments
SET status = sqlc.arg(sang)::text::trading."PaymentStatus",
    provider_txn_id = sqlc.arg(provider_txn_id)::text,
    paid_at = coalesce(sqlc.narg(paid_at)::timestamp(3), paid_at),
    failed_at = coalesce(sqlc.narg(failed_at)::timestamp(3), failed_at),
    failure_code = coalesce(sqlc.narg(failure_code)::text, failure_code),
    metadata = coalesce(sqlc.narg(metadata)::jsonb, metadata),
    version = version + 1,
    updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND status = 'PENDING' AND version = sqlc.arg(version)::int;

-- name: GanCanHoan :execrows
-- Tiền thu sau khi payment đã đóng: giữ status, chỉ đổi metadata.
UPDATE trading.payments
SET metadata = sqlc.arg(metadata)::jsonb, version = version + 1, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND status = sqlc.arg(status)::text::trading."PaymentStatus" AND version = sqlc.arg(version)::int;

-- name: ThemGiaoDichWebhook :exec
-- amount là văn bản thập phân cổng báo, Postgres làm tròn về numeric(19,4).
INSERT INTO trading.payment_transactions (payment_id, type, status, amount, provider_ref, provider_code, raw_request, raw_response, created_at)
VALUES (sqlc.arg(payment_id)::uuid, 'WEBHOOK', sqlc.arg(status)::text::trading."PaymentTransactionStatus",
        sqlc.arg(amount)::text::numeric, sqlc.arg(provider_ref)::text, sqlc.arg(provider_code)::text,
        sqlc.arg(raw_request)::jsonb, sqlc.arg(raw_response)::jsonb, sqlc.arg(luc)::timestamp(3));
