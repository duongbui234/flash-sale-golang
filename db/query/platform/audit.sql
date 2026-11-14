-- db/query/platform/audit.sql
-- Module platform/audit (chủ bảng platform.audit_logs, db/ownership.yaml).

-- name: GhiAudit :exec
-- AuditService.log (core/audit/audit.service.ts:29-58; spec SP2 §4.4, §4.5,
-- A36). Cùng chín cột, cùng thứ tự tham số với câu Prisma (KS2 M2 §2.2,
-- p-auth-sql.out); created_at do app gửi (Prisma tính @default(now()) phía
-- client), không dùng DEFAULT của DB:
--   - user_id bind dạng TEXT rồi ép ::uuid (hợp đồng 2a §3 ý 3): Prisma gửi
--     chuỗi thô, PG tự parse (hoa, {}, không gạch nối đều được; chuỗi không
--     phải uuid ⇒ 22P02). Go không tự parse uuid. NULL khi vắng (login.failed,
--     2b) — Prisma bỏ hẳn cột, cùng kết quả;
--   - old_value: NULL ở auth (spec SP2 §4.5); feature-flag update/delete
--     ghi bản trước (spec SP3 §9.4);
--   - id do DB sinh (uuid_generate_v7()); không RETURNING: Nest không đọc
--     dòng trả về.
INSERT INTO platform.audit_logs (user_id, action, entity_type, entity_id, old_value, new_value,
  ip_address, user_agent, correlation_id, created_at)
VALUES (sqlc.narg(user_id)::text::uuid, sqlc.arg(action), sqlc.arg(entity_type), sqlc.arg(entity_id),
  sqlc.narg(old_value), sqlc.narg(new_value), sqlc.narg(ip_address), sqlc.narg(user_agent), sqlc.narg(correlation_id), sqlc.arg(created_at));
