-- db/query/iam/auth.sql
-- Module iam/auth (chủ bảng iam.users, db/ownership.yaml), lát 2a: refresh
-- (spec SP2 §4.4, §5.4 bước 6); lát 2b: login, register (spec SP2 §12.1 M9).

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

-- name: UserTheoEmail :one
-- findUnique({ where: { email } }) (auth.service.ts:50, :85): so phân biệt hoa thường,
-- không trim (NB-041), không lọc status/deleted (NB-036).
SELECT id, role::text AS role, password FROM iam.users WHERE email = sqlc.arg(email);

-- name: TaoUser :one
-- user.create (auth.service.ts:57-59): role, status, deleted gửi tường minh như Prisma;
-- created_at = updated_at = đồng hồ app cắt ms UTC (KS2 M1 §9). id do DB sinh.
INSERT INTO iam.users (email, password, name, role, status, deleted, created_at, updated_at)
VALUES (sqlc.arg(email), sqlc.arg(password), sqlc.arg(name), 'USER', 1, 0, sqlc.arg(luc), sqlc.arg(luc))
RETURNING id, role::text AS role;
