-- db/query/catalog/shop.sql
-- Module catalog/shop (chủ bảng catalog.shops, db/ownership.yaml).

-- name: GetPublicShop :one
-- GET /api/v1/shops/{id} (spec SP1 §11.A). Khớp findFirst của
-- shop.repository.ts:30-34, cùng dạng SQL Prisma phát ra (KS1b mảng shops
-- §2): 9 cột theo thứ tự model Prisma, lọc id + status = 1, KHÔNG lọc deleted
-- (hợp đồng đóng băng: shop status=1 mà deleted=1 vẫn 200). id đi dạng TEXT
-- rồi ép phía server: PG uuid_in quyết định hợp lệ như Prisma (HOA, {…}, 32
-- hex liền → hợp lệ; "abc", "admin" → 22P02 → 500). id là khoá chính nên
-- LIMIT 1 cho cùng kết quả với LIMIT 1 OFFSET 0 của Prisma.
SELECT id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at
FROM catalog.shops
WHERE id = sqlc.arg(id)::text::uuid AND status = 1
LIMIT 1;
