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
