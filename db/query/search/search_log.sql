-- db/query/search/search_log.sql
-- Module search (chủ bảng search.search_log, db/ownership.yaml), chủ đề log.

-- name: InsertSearchLog :exec
-- GET /api/v1/search (spec SP1 §13.B "search_log"; S46). Cùng cột, cùng thứ tự
-- tham số với câu Prisma của SearchLogService.log (search-log.service.ts:37-47;
-- KS1d Sr §6, Hd §2.3):
--   - created_at do app gửi (Prisma tính @default(now()) phía client), không
--     dùng DEFAULT now() của DB: partition theo đồng hồ app (Pp P8);
--   - id do DB sinh (gen_random_uuid());
--   - không RETURNING: Nest không đọc dòng trả về, không quan sát được.
-- Chưa có partition cho tháng của created_at thì PG báo 23514 `no partition of
-- relation "search_log" found for row`; bên gọi nuốt lỗi như Nest.
INSERT INTO search.search_log (user_id, session_id, query, filters_hash, result_count, source, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);
