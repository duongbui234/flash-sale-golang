-- db/query/platform/idempotency.sql
-- Module platform/idempotency (chủ platform.idempotency_keys — db/ownership.yaml).
-- Port các câu của modules/idempotency/idempotency.service.ts (SP3 lát 3g)
-- và idempotency-cleanup.service.ts (SP4a). Mốc thời gian của service do app
-- gửi (new Date() phía Node ⇒ đồng hồ app, không now() của DB); riêng cron
-- dọn (XoaKeyHetHan) dùng NOW() như Nest. user_id bind TEXT rồi ép ::uuid như
-- ${userId}::uuid của Nest.

-- name: ClaimIdempotency :many
-- claim(): INSERT ... ON CONFLICT DO NOTHING RETURNING key (service.ts:58).
-- Không dòng nào ⇒ trùng khoá chính (user_id, endpoint, key).
INSERT INTO platform.idempotency_keys (
  user_id, endpoint, method, key, request_hash, status, locked_at, expires_at, created_at
) VALUES (
  sqlc.arg(user_id)::text::uuid, sqlc.arg(endpoint), sqlc.arg(method), sqlc.arg(key),
  sqlc.arg(request_hash), 'IN_PROGRESS', sqlc.arg(now), sqlc.arg(expires_at), sqlc.arg(now)
)
ON CONFLICT DO NOTHING
RETURNING key;

-- name: GetIdempotency :many
-- findUnique({ where: { userId_endpoint_key } }) trong cùng tx. response_body
-- đọc dạng text của jsonb để Go dựng lại đúng JSON Prisma trả (thứ tự key của
-- jsonb), rồi chuẩn hoá như JSON.parse/JSON.stringify.
SELECT request_hash, status::text AS status, status_code, (response_body IS NULL)::bool AS body_null,
  COALESCE(response_body::text, '')::text AS response_body, locked_at
FROM platform.idempotency_keys
WHERE user_id = sqlc.arg(user_id)::text::uuid AND endpoint = sqlc.arg(endpoint) AND key = sqlc.arg(key);

-- name: TakeoverIdempotency :exec
-- Khoá cũ (>30s): update({ data: { lockedAt: now } }).
UPDATE platform.idempotency_keys SET locked_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id)::text::uuid AND endpoint = sqlc.arg(endpoint) AND key = sqlc.arg(key);

-- name: CompleteIdempotency :execrows
-- complete(): status COMPLETED + cache response (service.ts:139). Prisma
-- update không thấy dòng ⇒ P2025 ⇒ interceptor ném 500 (sau khi handler đã
-- chạy xong); Go trả số dòng để tầng trên tái hiện.
UPDATE platform.idempotency_keys
SET status = 'COMPLETED', status_code = sqlc.arg(status_code), response_body = sqlc.arg(response_body)::text::jsonb,
    completed_at = sqlc.arg(now), locked_at = NULL
WHERE user_id = sqlc.arg(user_id)::text::uuid AND endpoint = sqlc.arg(endpoint) AND key = sqlc.arg(key);

-- name: ReleaseIdempotency :exec
-- release(): delete(...).catch(() => undefined).
DELETE FROM platform.idempotency_keys
WHERE user_id = sqlc.arg(user_id)::text::uuid AND endpoint = sqlc.arg(endpoint) AND key = sqlc.arg(key);

-- name: XoaKeyHetHan :execrows
-- IdempotencyCleanupService.cleanup() (idempotency-cleanup.service.ts:31),
-- trong tx đã giữ khoá advisory 'idempotency-cleanup-cron'. Khác các câu
-- trên: mốc là NOW() của database, đúng như câu $executeRaw của Nest.
DELETE FROM platform.idempotency_keys
WHERE expires_at < NOW();
