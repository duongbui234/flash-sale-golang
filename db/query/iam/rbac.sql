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

-- Đồng bộ quyền lúc boot (SP6 lát 4, spec SP6 §7.5): ba câu dưới chỉ THÊM dòng
-- còn thiếu, không sửa, không xoá, và không đụng sequence khi đã đủ. Chạy trong
-- một tx giữ khoá advisory 'boot-dong-bo-quyen' (rbac.Module.DongBo, ID-070);
-- ON CONFLICT để Nest boot cùng lúc (không giữ khoá đó) không làm hỏng lượt này.

-- name: ThemQuyenConThieu :execrows
-- permission.upsert({ where: { key }, create: { key }, update: {} }) cho từng
-- khoá của PERMISSION_DEFS (authz.service.ts, syncPermissions): id cấp theo thứ
-- tự khai, description để NULL.
INSERT INTO iam.permissions (key, created_at)
SELECT k.khoa, sqlc.arg(luc)::timestamp
FROM unnest(sqlc.arg(khoa)::text[]) WITH ORDINALITY AS k(khoa, tt)
WHERE NOT EXISTS (SELECT 1 FROM iam.permissions p WHERE p.key = k.khoa)
ORDER BY k.tt
ON CONFLICT (key) DO NOTHING;

-- name: ThemMoiQuyenChoAdmin :execrows
-- ROLE_PERMISSIONS.ADMIN = '__ALL__': mọi quyền đang có trong DB, kể cả khoá
-- không còn trong code.
INSERT INTO iam.role_permissions (role, permission_id, created_at)
SELECT 'ADMIN'::iam."Role", p.id, sqlc.arg(luc)::timestamp
FROM iam.permissions p
WHERE NOT EXISTS (SELECT 1 FROM iam.role_permissions rp WHERE rp.role = 'ADMIN' AND rp.permission_id = p.id)
ORDER BY p.id
ON CONFLICT (role, permission_id) DO NOTHING;

-- name: ThemQuyenChoVaiTro :execrows
-- createMany({ data, skipDuplicates: true }) cho SELLER, USER, theo thứ tự khai
-- trong ROLE_PERMISSIONS (thứ tự id là thứ tự mảng permissions của refresh).
INSERT INTO iam.role_permissions (role, permission_id, created_at)
SELECT sqlc.arg(role)::text::iam."Role", p.id, sqlc.arg(luc)::timestamp
FROM unnest(sqlc.arg(khoa)::text[]) WITH ORDINALITY AS k(khoa, tt)
JOIN iam.permissions p ON p.key = k.khoa
WHERE NOT EXISTS (SELECT 1 FROM iam.role_permissions rp
                  WHERE rp.role = sqlc.arg(role)::text::iam."Role" AND rp.permission_id = p.id)
ORDER BY k.tt
ON CONFLICT (role, permission_id) DO NOTHING;
