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

-- ── Tạo payment (PaymentService.createPayment, SP4b lát 3) ─────────────────

-- name: DonDeThanhToan :many
-- cross-read: trading.orders (chủ: trading/order)
-- order.findMany({ where: { groupId, userId } }): không orderBy, thứ tự đi vào
-- mô tả đơn gửi cổng.
SELECT status::text AS status, total_price, currency_code, order_number, created_at
FROM trading.orders
WHERE group_id = sqlc.arg(group_id)::uuid AND user_id = sqlc.arg(user_id)::uuid;

-- name: PaymentChoCuaNhom :one
-- findPendingByGroupId: nhiều nhất một dòng (uq_one_pending_payment_per_group).
SELECT id, amount, currency_code, provider::text AS provider, expired_at, metadata, created_at
FROM trading.payments
WHERE group_id = sqlc.arg(group_id)::uuid AND status = 'PENDING';

-- name: ThemPayment :one
INSERT INTO trading.payments (group_id, user_id, amount, currency_code, provider, expired_at, metadata, created_at, updated_at)
VALUES (sqlc.arg(group_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(amount)::numeric, sqlc.arg(currency_code)::text,
        sqlc.arg(provider)::text::trading."PaymentProvider", sqlc.arg(expired_at)::timestamp(3), sqlc.arg(metadata)::jsonb,
        sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3))
RETURNING id;

-- name: HongPaymentDoCong :exec
-- Không tăng version, như Nest.
UPDATE trading.payments
SET status = 'FAILED', failed_at = sqlc.arg(luc)::timestamp(3), failure_code = 'PROVIDER_ERROR', updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND status = 'PENDING';

-- name: GhiMaGiaoDich :exec
UPDATE trading.payments
SET provider_txn_id = sqlc.arg(provider_txn_id)::text, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid;

-- name: ThemGiaoDichCharge :exec
INSERT INTO trading.payment_transactions (payment_id, type, status, amount, provider_ref, raw_request, raw_response, created_at)
VALUES (sqlc.arg(payment_id)::uuid, 'CHARGE', 'SUCCESS', sqlc.arg(amount)::numeric, sqlc.narg(provider_ref)::text,
        sqlc.arg(raw_request)::jsonb, sqlc.arg(raw_response)::jsonb, sqlc.arg(luc)::timestamp(3));

-- ── Hết hạn (PaymentExpiryService, SP4b lát 3) ─────────────────────────────

-- name: PaymentQuaHan :many
-- findStalePayments.
SELECT id, group_id, expired_at, version
FROM trading.payments
WHERE status = 'PENDING' AND expired_at < sqlc.arg(luc)::timestamp(3)
ORDER BY expired_at ASC
LIMIT sqlc.arg(lay)::int;

-- name: HetHanPayment :execrows
-- 0 dòng là thua webhook.
UPDATE trading.payments
SET status = 'EXPIRED', failed_at = sqlc.arg(luc)::timestamp(3), failure_code = 'TIMEOUT', version = version + 1,
    updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND status = 'PENDING' AND version = sqlc.arg(version)::int;

-- name: DonChoCuaNhom :many
-- cross-read: trading.orders (chủ: trading/order)
SELECT id FROM trading.orders WHERE group_id = sqlc.arg(group_id)::uuid AND status = 'PENDING';

-- ── Hoàn tiền (PaymentService.refund, resolveRefundTransaction, SP4b lát 5) ─

-- name: CoLuotHoanCho :one
SELECT EXISTS (SELECT 1 FROM trading.payment_transactions
               WHERE payment_id = sqlc.arg(payment_id)::uuid AND type = 'REFUND' AND status = 'PENDING');

-- name: MaGiaoDichThuMuon :one
-- findLateChargeProviderRef: payment EXPIRED, FAILED không giữ provider_txn_id.
SELECT provider_ref FROM trading.payment_transactions
WHERE payment_id = sqlc.arg(payment_id)::uuid AND type = 'WEBHOOK' AND status = 'SUCCESS'
ORDER BY created_at DESC
LIMIT 1;

-- name: DonDeHoan :many
-- cross-read: trading.orders (chủ: trading/order)
-- order.findMany({ where: { groupId } }): không orderBy, thứ tự đi vào thông điệp lỗi.
SELECT id, status::text AS status, total_price
FROM trading.orders
WHERE group_id = sqlc.arg(group_id)::uuid;

-- name: LuotHoanDaGiu :many
-- raw_request của các lượt hoàn đã xong hay đang chờ.
SELECT raw_request FROM trading.payment_transactions
WHERE payment_id = sqlc.arg(payment_id)::uuid AND type = 'REFUND' AND status IN ('SUCCESS', 'PENDING');

-- name: DonDangXinHoan :many
-- cross-read: trading.refund_requests (chủ: trading/refund)
SELECT order_id FROM trading.refund_requests
WHERE order_id = ANY(sqlc.arg(order_ids)::uuid[]) AND status = 'PENDING';

-- name: GiuTienHoan :execrows
-- Giành quyền: cộng trước số định hoàn. 0 dòng là thua một lượt khác.
UPDATE trading.payments
SET refunded_amount = refunded_amount + sqlc.arg(so_tien)::numeric, version = version + 1, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND version = sqlc.arg(version)::int AND status = sqlc.arg(status)::text::trading."PaymentStatus";

-- name: ThemLuotHoan :one
INSERT INTO trading.payment_transactions (payment_id, type, status, amount, raw_request, created_at)
VALUES (sqlc.arg(payment_id)::uuid, 'REFUND', 'PENDING', sqlc.arg(amount)::numeric, sqlc.arg(raw_request)::jsonb, sqlc.arg(luc)::timestamp(3))
RETURNING id;

-- name: ChargeDau :one
SELECT raw_response FROM trading.payment_transactions
WHERE payment_id = sqlc.arg(payment_id)::uuid AND type = 'CHARGE'
ORDER BY created_at ASC
LIMIT 1;

-- name: GhiKetQuaHoan :execrows
-- 0 dòng là lượt hoàn đã được chốt. Tham số NULL ⇒ giữ cột.
UPDATE trading.payment_transactions
SET status = sqlc.arg(sang)::text::trading."PaymentTransactionStatus",
    provider_ref = coalesce(sqlc.narg(provider_ref)::text, provider_ref),
    provider_code = coalesce(sqlc.narg(provider_code)::text, provider_code),
    error_message = coalesce(sqlc.narg(error_message)::text, error_message),
    raw_response = sqlc.arg(raw_response)::jsonb
WHERE id = sqlc.arg(id)::uuid AND status = 'PENDING';

-- name: NhaTienHoan :exec
UPDATE trading.payments
SET refunded_amount = refunded_amount - sqlc.arg(so_tien)::numeric, version = version + 1, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid;

-- name: ChotHoanPayment :execrows
-- da_du: cả payment đã hoàn. 0 dòng là payment vừa đổi.
UPDATE trading.payments
SET status = CASE WHEN sqlc.arg(da_du)::bool THEN 'REFUNDED' ELSE status END,
    refunded_at = CASE WHEN sqlc.arg(da_du)::bool THEN sqlc.arg(luc)::timestamp(3) ELSE refunded_at END,
    metadata = coalesce(sqlc.narg(metadata)::jsonb, metadata),
    version = version + 1,
    updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND version = sqlc.arg(version)::int;

-- name: LuotHoanTheoID :one
SELECT id, status::text AS status, amount, raw_request, raw_response, created_at
FROM trading.payment_transactions
WHERE id = sqlc.arg(id)::uuid AND payment_id = sqlc.arg(payment_id)::uuid AND type = 'REFUND';

-- name: DuyetYeuCauKhiChot :one
-- cross-write: trading.refund_requests (chủ: trading/refund)
-- Chốt tay SUCCESS duyệt luôn yêu cầu còn PENDING; không dòng nào là yêu cầu đã xử lý.
UPDATE trading.refund_requests
SET status = 'APPROVED', admin_user_id = sqlc.arg(admin_user_id)::uuid, admin_note = sqlc.arg(admin_note)::text,
    payment_id = sqlc.arg(payment_id)::uuid, refunded_amount = sqlc.arg(refunded_amount)::numeric, provider_refund_id = NULL,
    processed_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid AND status = 'PENDING'
RETURNING order_id, user_id;
