-- db/query/iam/sellerapp.sql
-- Module iam/sellerapp (chủ bảng iam.seller_applications, db/ownership.yaml;
-- SP3 lát 3c). Ghi chéo có khai writers: INSERT catalog.shops và UPDATE
-- iam.users(role, updated_at) khi duyệt đơn
-- (seller-application.service.ts:72,81). id/user_id đi dạng TEXT rồi ép phía
-- server: PG uuid_in quyết định hợp lệ như Prisma (rác ⇒ 22P02 ⇒ 500).
-- Status đọc ra dạng text (enum iam."ApplicationStatus").

-- name: GetSellerAppByUser :one
-- sellerApplication.findUnique({ where: { userId } }) (service.ts:18, :140).
SELECT id, user_id, shop_name, description, tax_code, status::text AS status, reject_reason,
       reviewed_by, reviewed_at, created_at, updated_at
FROM iam.seller_applications
WHERE user_id = sqlc.arg(user_id)::text::uuid;

-- name: GetSellerAppByID :one
-- sellerApplication.findUnique({ where: { id } }) (service.ts:48, :113).
SELECT id, user_id, shop_name, description, tax_code, status::text AS status, reject_reason,
       reviewed_by, reviewed_at, created_at, updated_at
FROM iam.seller_applications
WHERE id = sqlc.arg(id)::text::uuid;

-- name: InsertSellerApp :one
-- sellerApplication.create({ userId, ...dto }) (service.ts:39-44): created_at
-- = updated_at = luc (Prisma @default(now()) và @updatedAt tính ở client).
INSERT INTO iam.seller_applications (user_id, shop_name, description, tax_code, created_at, updated_at)
VALUES (sqlc.arg(user_id)::text::uuid, sqlc.arg(shop_name)::text, sqlc.narg(description)::text,
        sqlc.narg(tax_code)::text, sqlc.arg(luc)::timestamp, sqlc.arg(luc)::timestamp)
RETURNING id, user_id, shop_name, description, tax_code, status::text AS status, reject_reason,
          reviewed_by, reviewed_at, created_at, updated_at;

-- name: ReapplySellerApp :one
-- update({ where: { userId }, data: { ...dto, status: PENDING, rejectReason:
-- null } }) (service.ts:28-36): key vắng trong thân giữ giá trị cũ (cờ set_*),
-- null ghi NULL. reviewed_by/reviewed_at giữ nguyên.
UPDATE iam.seller_applications SET
  shop_name     = sqlc.arg(shop_name)::text,
  description   = CASE WHEN sqlc.arg(set_description)::bool THEN sqlc.narg(description)::text ELSE description END,
  tax_code      = CASE WHEN sqlc.arg(set_tax_code)::bool    THEN sqlc.narg(tax_code)::text    ELSE tax_code END,
  status        = 'PENDING',
  reject_reason = NULL,
  updated_at    = sqlc.arg(luc)::timestamp
WHERE user_id = sqlc.arg(user_id)::text::uuid
RETURNING id, user_id, shop_name, description, tax_code, status::text AS status, reject_reason,
          reviewed_by, reviewed_at, created_at, updated_at;

-- name: ApproveSellerApp :execrows
-- tx.sellerApplication.updateMany({ where: { id, status: PENDING } })
-- (service.ts:55-62): 0 dòng ⇒ 409 "Đơn này đã được xử lý rồi".
UPDATE iam.seller_applications SET
  status = 'APPROVED', reviewed_by = sqlc.arg(admin_id)::text::uuid,
  reviewed_at = sqlc.arg(luc)::timestamp, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::text::uuid AND status = 'PENDING';

-- name: InsertShopForApp :one
-- tx.shop.create({ name, description, ownerId }) (service.ts:72-78; ghi chéo
-- catalog.shops, writers của db/ownership.yaml). status/deleted lấy default
-- của DB (1, 0). owner_id trùng ⇒ 23505 ⇒ 500, rollback như Nest.
INSERT INTO catalog.shops (name, description, owner_id, created_at, updated_at)
VALUES (sqlc.arg(name)::text, sqlc.narg(description)::text, sqlc.arg(owner_id)::uuid,
        sqlc.arg(luc)::timestamp, sqlc.arg(luc)::timestamp)
RETURNING id;

-- name: PromoteUserToSeller :execrows
-- tx.user.update({ where: { id }, data: { role: 'SELLER' } }) (service.ts:81;
-- ghi chéo iam.users cột role, updated_at). 0 dòng = P2025 ⇒ 500.
UPDATE iam.users SET role = 'SELLER', updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::uuid;

-- name: RejectSellerApp :one
-- update({ where: { id }, data: { REJECTED, rejectReason, reviewedBy,
-- reviewedAt } }) (service.ts:118-126). Không có dòng = P2025 ⇒ 500.
UPDATE iam.seller_applications SET
  status = 'REJECTED', reject_reason = sqlc.arg(reason)::text,
  reviewed_by = sqlc.arg(admin_id)::text::uuid,
  reviewed_at = sqlc.arg(luc)::timestamp, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::text::uuid
RETURNING id, user_id, shop_name, description, tax_code, status::text AS status, reject_reason,
          reviewed_by, reviewed_at, created_at, updated_at;

-- name: ListPendingSellerApps :many
-- findMany({ where: { status: PENDING }, orderBy: { createdAt: 'desc' } })
-- (service.ts:144-149).
SELECT id, user_id, shop_name, description, tax_code, status::text AS status, reject_reason,
       reviewed_by, reviewed_at, created_at, updated_at
FROM iam.seller_applications
WHERE status = 'PENDING'
ORDER BY created_at DESC;
