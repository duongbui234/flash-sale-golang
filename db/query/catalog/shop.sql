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

-- name: GetShopByOwner :one
-- SP3 lát 3c. shopRepo.findByOwnerId: findUnique({ ownerId }) — mọi trạng
-- thái; 9 cột theo model Prisma như trên.
SELECT id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at
FROM catalog.shops
WHERE owner_id = sqlc.arg(owner_id)::text::uuid;

-- name: GetShopByID :one
-- shopRepo.findById: findUnique({ id }).
SELECT id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at
FROM catalog.shops
WHERE id = sqlc.arg(id)::text::uuid;

-- name: UpdateShopInfo :one
-- shopRepo.updateShopInfo (shop.service.ts:37-40): `dto.x ?? undefined` ⇒ chỉ
-- field có giá trị khác null mới đổi (cờ set_*). Bên gọi KHÔNG gọi khi mọi cờ
-- false: Prisma không chạy UPDATE với data rỗng (KS3 u-rong).
UPDATE catalog.shops SET
  name        = CASE WHEN sqlc.arg(set_name)::bool        THEN sqlc.narg(name)::text        ELSE name END,
  description = CASE WHEN sqlc.arg(set_description)::bool THEN sqlc.narg(description)::text ELSE description END,
  updated_at  = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::uuid
RETURNING id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at;

-- name: UpdateShopLogo :one
-- shopRepo.updateShopInfo(shop.id, { logoUrl }) của confirmLogoUpload (SP3 lát
-- 3d.2). Không có dòng = P2025 ⇒ 500.
UPDATE catalog.shops SET logo_url = sqlc.arg(logo_url)::text, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::uuid
RETURNING id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at;

-- name: UpdateShopStatus :one
-- shopRepo.updateStatus. Không có dòng = P2025 ⇒ 500.
UPDATE catalog.shops SET status = sqlc.arg(status)::int, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::uuid
RETURNING id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at;

-- name: ListShopsAdmin :many
-- shopRepo.listForAdmin findMany: status nếu !== undefined, ownerId nếu
-- truthy; skip/take; orderBy createdAt desc.
SELECT id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at
FROM catalog.shops
WHERE (NOT sqlc.arg(co_status)::bool OR status = sqlc.arg(status)::int)
  AND (sqlc.narg(owner_id)::text IS NULL OR owner_id = sqlc.narg(owner_id)::text::uuid)
ORDER BY created_at DESC
LIMIT sqlc.arg(lim)::bigint OFFSET sqlc.arg(off)::bigint;

-- name: CountShopsAdmin :one
-- shopRepo.listForAdmin count({ where }) — cùng điều kiện.
SELECT count(*)::bigint AS total
FROM catalog.shops
WHERE (NOT sqlc.arg(co_status)::bool OR status = sqlc.arg(status)::int)
  AND (sqlc.narg(owner_id)::text IS NULL OR owner_id = sqlc.narg(owner_id)::text::uuid);
