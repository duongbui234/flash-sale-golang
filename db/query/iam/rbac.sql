-- db/query/iam/rbac.sql
-- Module iam/rbac (chủ bảng iam.permissions, iam.role_permissions,
-- db/ownership.yaml), phần đọc quyền (spec SP2 §8.1; lát 2a).

-- name: KhoaQuyenCuaRole :many
-- Khoá quyền TRỰC TIẾP của một role (không kế thừa), theo rp.id. Thay hai câu
-- Prisma của AuthzService.cacheRolePermissions (authz.service.ts:177-190:
-- role_permissions rồi permissions WHERE id IN (…), KHÔNG ORDER BY, kết quả
-- theo thứ tự dòng role_permissions mà Postgres trả); rbac.QuyenCuaRole gọi
-- câu này một lần cho mỗi role trong chuỗi BFS của ROLE_HIERARCHY.
--   - ORDER BY rp.id thay thứ tự vật lý (ID-030, NB-051): trùng kết quả Nest
--     khi heap theo thứ tự id (dev hôm nay, fixture test/testdb/seed/rbac.sql),
--     và không đổi khi heap sắp lại hay planner đổi plan.
--   - role bind dạng text rồi ép sang enum như Prisma
--     (CAST($1::text AS "iam"."Role")): chuỗi ngoài ADMIN, SELLER, USER ⇒
--     22P02 (Nest: PrismaClientValidationError ⇒ 500).
SELECT p.key FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = rp.permission_id
WHERE rp.role = sqlc.arg(role)::text::iam."Role" ORDER BY rp.id;

-- name: ChuCuaSanPham :many
-- cross-read: catalog.products (chủ: catalog/product)
-- cross-read: catalog.shops (chủ: catalog/shop)
-- ProductOwnershipStrategy.checkOwnership (product-ownership.strategy.ts:9-20;
-- lát 3e): product.findUnique { id } include shop.ownerId — KHÔNG lọc
-- deleted. shop_id NOT NULL + FK nên JOIN trong ra đúng một shop. id đi TEXT
-- rồi ép (rác ⇒ 22P02 ⇒ 500 như lỗi Prisma của Nest). 0 dòng ⇒ không phải chủ.
SELECT s.owner_id
FROM catalog.products p
JOIN catalog.shops s ON s.id = p.shop_id
WHERE p.id = sqlc.arg(product_id)::text::uuid
LIMIT 1;
