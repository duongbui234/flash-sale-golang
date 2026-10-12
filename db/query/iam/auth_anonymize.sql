-- db/query/iam/auth_anonymize.sql
-- Module iam/auth (chủ bảng iam.users; writer insert của platform.audit_logs,
-- db/ownership.yaml), lát 2c: anonymize (spec SP2 §13.1 M6, §13.2). Ba câu chạy
-- trong MỘT transaction READ COMMITTED (store.batDauAnDanh; ID-024, ID-035).

-- name: UserChoAnDanh :one
-- findUnique({ where: { id } }) (user-anonymization.service.ts:28): id bind dạng text để PG tự parse như
-- Prisma — hoa, {…}, không gạch, gạch lạ đều khớp; khác ⇒ 22P02 ⇒ 500. KHÔNG FOR UPDATE (port nguyên:
-- hai anonymize đồng thời ⇒ hai UPDATE, hai dòng audit, như ba câu rời của Nest).
SELECT email, deleted FROM iam.users WHERE id = sqlc.arg(id)::text::uuid;

-- name: AnDanhUser :execrows
-- user.update (:35-46); updated_at = đồng hồ app cắt ms UTC (Prisma @updatedAt). Email trùng ⇒ 23505 ⇒ 500.
-- 0 dòng ⇒ 500 như P2025 của Prisma (hôm nay không đạt được vì không có xoá cứng).
UPDATE iam.users SET email = sqlc.arg(email), name = 'Deleted User', phone = NULL, avatar = NULL,
  password = '__anonymized__', deleted = 1, status = 0, updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid;

-- name: GhiAuditAnDanh :exec
-- auditLog.create (:49-60): user_id = uuid CHUẨN HOÁ của id thô, entity_id = id THÔ; ip_address,
-- user_agent, correlation_id NULL; new_value gửi dạng text cho PG parse jsonb như Prisma (NUL ⇒ 22P05,
-- surrogate lẻ ⇒ 22P02, như Nest).
INSERT INTO platform.audit_logs (user_id, action, entity_type, entity_id, new_value, created_at)
VALUES (sqlc.arg(id)::text::uuid, 'user.anonymized', 'User', sqlc.arg(id_tho),
        sqlc.arg(new_value)::text::jsonb, sqlc.arg(luc));
