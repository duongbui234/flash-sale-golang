-- db/query/iam/auth.sql
-- Module iam/auth (chủ bảng iam.users, db/ownership.yaml), lát 2a: refresh
-- (spec SP2 §4.4, §5.4 bước 6).

-- name: UserTheoID :one
-- User theo id cho refresh: thay prisma.user.findUnique({ where: { id:
-- user_id } }) (auth.service.ts:184), chỉ lấy hai cột mà generateTokens dùng
-- (user.id, user.role).
--   - id bind dạng text rồi ép uuid trên PG, như câu Prisma gửi tham số dạng
--     chữ (WHERE "id" = $1): chuỗi không phải uuid ⇒ 22P02 (Nest: lỗi Prisma
--     ⇒ 500); uuid viết hoa, có ngoặc nhọn hay không gạch nối vẫn khớp, và id
--     trả về luôn ở dạng chuẩn (chữ thường, có gạch nối).
--   - Không lọc status, deleted: user bị khoá hay đã anonymize vẫn refresh
--     được (NB-036).
SELECT id, role::text AS role FROM iam.users WHERE id = sqlc.arg(id)::text::uuid;
