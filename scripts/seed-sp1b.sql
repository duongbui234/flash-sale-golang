-- scripts/seed-sp1b.sql — dữ liệu biên cho lát 1b (spec SP1 §11.1, S17).
--
-- DB dev (chủ dự án đã duyệt, S17):
--   docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b.sql
-- Dọn: scripts/seed-sp1b-clean.sql.
--
-- Luật:
--   - CHỈ THÊM dòng, idempotent: mọi INSERT có ON CONFLICT DO NOTHING (không
--     target, nên cả trùng khoá chính lẫn trùng unique như email, slug, sku).
--     Chạy lại không thêm và không sửa dòng nào, kể cả dòng seed đã bị sửa tay.
--   - Mọi id có dạng 5b1b0000-0000-7000-8000-<12 hex> (version 7, variant 8,
--     qua cả IsUUID('all') của lát 1c). Bảng id là hợp đồng của các task route:
--     golden, fixture WHERE và trafficgen trỏ thẳng vào các id này.
--   - SQL thuần, không meta-command của psql: test nạp nguyên file bằng pgx
--     (test/integration/seed_sp1b_test.go).
--   - Thời gian cố định, mili giây = mã đối tượng (shop 101 → .101), để
--     golden chụp lại vẫn ra cùng byte và thấy rõ định dạng mili giây.
--
-- Không dựng product_view: lát 1b.2 rebuild qua Nest (`_rebuild-all`).

BEGIN;

-- ── iam.users ─────────────────────────────────────────────────────────────
-- Mỗi shop một owner (unique shops_owner_id_key). Role SELLER như luồng
-- duyệt seller-application của Nest. Password KHÔNG phải hash bcrypt:
-- bcrypt.compare của Nest trả false, nên không ai đăng nhập được.
INSERT INTO iam.users (id, email, password, name, role, status, deleted, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000001', 'seed-sp1b-seller@flashsale.test',     '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller',     'SELLER', 1, 0, '2026-09-19 09:00:00.001', '2026-09-19 09:00:00.001'),
  ('5b1b0000-0000-7000-8000-000000000002', 'seed-sp1b-seller-101@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller 101', 'SELLER', 1, 0, '2026-09-19 09:00:00.002', '2026-09-19 09:00:00.002'),
  ('5b1b0000-0000-7000-8000-000000000003', 'seed-sp1b-seller-102@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller 102', 'SELLER', 1, 0, '2026-09-19 09:00:00.003', '2026-09-19 09:00:00.003'),
  ('5b1b0000-0000-7000-8000-000000000004', 'seed-sp1b-seller-103@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller 103', 'SELLER', 1, 0, '2026-09-19 09:00:00.004', '2026-09-19 09:00:00.004')
ON CONFLICT DO NOTHING;

-- ── catalog.shops ─────────────────────────────────────────────────────────
-- GET /shops/{id} lọc status=1 và KHÔNG lọc deleted: 101, 102 → 404;
-- 103 → 200 kèm deleted=1; 104 → 200 kèm description null, logoUrl khác null.
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000101', '5b1b0000-0000-7000-8000-000000000002', 'Seed 1b Tạm Ngưng Store', 'Shop seed lát 1b: status=0.',  NULL, 0,  0, '2026-09-19 09:00:00.101', '2026-09-19 09:00:00.101'),
  ('5b1b0000-0000-7000-8000-000000000102', '5b1b0000-0000-7000-8000-000000000003', 'Seed 1b Bị Khoá Store',   'Shop seed lát 1b: status=-1.', NULL, -1, 0, '2026-09-19 09:00:00.102', '2026-09-19 09:00:00.102'),
  ('5b1b0000-0000-7000-8000-000000000103', '5b1b0000-0000-7000-8000-000000000004', 'Seed 1b Đã Xoá Store',    'Shop seed lát 1b: deleted=1.', NULL, 1,  1, '2026-09-19 09:00:00.103', '2026-09-19 09:00:00.103'),
  ('5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000001', 'Seed 1b Có Logo Store',   NULL, 'https://picsum.photos/seed/5b1b-shop-104/200/200', 1, 0, '2026-09-19 09:00:00.104', '2026-09-19 09:00:00.104')
ON CONFLICT DO NOTHING;

-- ── catalog.categories ────────────────────────────────────────────────────
-- Cha trước con (FK parent_id). Gốc lấy position 3, 4: cây seed Nest dùng
-- 0..2 ở level 0, nên thứ tự cây không có tie mới.
--   401 gốc có icon_url; 402 con của 401, is_active=false;
--   403 → 404 → 405 → 406: nhánh sâu 4 tầng (dev hiện sâu tối đa 3).
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000401', 'Seed 1b Có icon',    'seed-1b-co-icon',    'https://picsum.photos/seed/5b1b-cat-401/64/64', 0, 3, NULL,                                   true,  '2026-09-19 09:00:00.401', '2026-09-19 09:00:00.401'),
  ('5b1b0000-0000-7000-8000-000000000402', 'Seed 1b Đã tắt',     'seed-1b-da-tat',     NULL,                                            1, 0, '5b1b0000-0000-7000-8000-000000000401', false, '2026-09-19 09:00:00.402', '2026-09-19 09:00:00.402'),
  ('5b1b0000-0000-7000-8000-000000000403', 'Seed 1b Sâu tầng 1', 'seed-1b-sau-tang-1', NULL,                                            0, 4, NULL,                                   true,  '2026-09-19 09:00:00.403', '2026-09-19 09:00:00.403'),
  ('5b1b0000-0000-7000-8000-000000000404', 'Seed 1b Sâu tầng 2', 'seed-1b-sau-tang-2', NULL,                                            1, 0, '5b1b0000-0000-7000-8000-000000000403', true,  '2026-09-19 09:00:00.404', '2026-09-19 09:00:00.404'),
  ('5b1b0000-0000-7000-8000-000000000405', 'Seed 1b Sâu tầng 3', 'seed-1b-sau-tang-3', NULL,                                            2, 0, '5b1b0000-0000-7000-8000-000000000404', true,  '2026-09-19 09:00:00.405', '2026-09-19 09:00:00.405'),
  ('5b1b0000-0000-7000-8000-000000000406', 'Seed 1b Sâu tầng 4', 'seed-1b-sau-tang-4', NULL,                                            3, 0, '5b1b0000-0000-7000-8000-000000000405', true,  '2026-09-19 09:00:00.406', '2026-09-19 09:00:00.406')
ON CONFLICT DO NOTHING;

-- ── catalog.category_closures ─────────────────────────────────────────────
-- Đủ dòng như insertNode của seed Nest: self depth 0, rồi mọi tổ tiên depth+1.
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES
  ('5b1b0000-0000-7000-8000-000000000401', '5b1b0000-0000-7000-8000-000000000401', 0),
  ('5b1b0000-0000-7000-8000-000000000402', '5b1b0000-0000-7000-8000-000000000402', 0),
  ('5b1b0000-0000-7000-8000-000000000401', '5b1b0000-0000-7000-8000-000000000402', 1),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000403', 0),
  ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000404', 0),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000404', 1),
  ('5b1b0000-0000-7000-8000-000000000405', '5b1b0000-0000-7000-8000-000000000405', 0),
  ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000405', 1),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000405', 2),
  ('5b1b0000-0000-7000-8000-000000000406', '5b1b0000-0000-7000-8000-000000000406', 0),
  ('5b1b0000-0000-7000-8000-000000000405', '5b1b0000-0000-7000-8000-000000000406', 1),
  ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000406', 2),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000406', 3)
ON CONFLICT DO NOTHING;

-- ── catalog.products ──────────────────────────────────────────────────────
-- Thuộc shop 104, category 401. Slug theo generateProductSlug của Nest:
-- slug(name, rfc3986) + '-' + 12 hex cuối của id.
--   201 deleted=1 (xoá mềm như product.repository.ts:216: deleted_at khác null);
--   202 status=0; 203 không ảnh; 204 hai ảnh trùng (position, created_at).
INSERT INTO catalog.products (id, shop_id, category_id, name, slug, description, status, deleted, deleted_at, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000201', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm đã xoá',           'seed-1b-san-pham-da-xoa-000000000201',           'Sản phẩm seed lát 1b: deleted=1.',                 1, 1, '2026-09-19 09:30:00.201', '2026-09-19 09:00:00.201', '2026-09-19 09:30:00.201'),
  ('5b1b0000-0000-7000-8000-000000000202', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm ngừng bán',        'seed-1b-san-pham-ngung-ban-000000000202',        'Sản phẩm seed lát 1b: status=0.',                  0, 0, NULL,                      '2026-09-19 09:00:00.202', '2026-09-19 09:00:00.202'),
  ('5b1b0000-0000-7000-8000-000000000203', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm không ảnh',        'seed-1b-san-pham-khong-anh-000000000203',        'Sản phẩm seed lát 1b: không ảnh.',                 1, 0, NULL,                      '2026-09-19 09:00:00.203', '2026-09-19 09:00:00.203'),
  ('5b1b0000-0000-7000-8000-000000000204', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm ảnh trùng thứ tự', 'seed-1b-san-pham-anh-trung-thu-tu-000000000204', 'Sản phẩm seed lát 1b: hai ảnh trùng thứ tự sort.', 1, 0, NULL,                      '2026-09-19 09:00:00.204', '2026-09-19 09:00:00.204')
ON CONFLICT DO NOTHING;

-- ── catalog.product_images ────────────────────────────────────────────────
-- Mã ảnh = mã sản phẩm + số thứ tự. Mỗi sản phẩm tối đa một ảnh is_main
-- (unique ux_product_images_main). 201 và 202 CÓ ảnh: images của 201 ra 404
-- vì deleted chứ không vì rỗng, của 202 ra 200 có phần tử. 2041 và 2042 trùng
-- cả position lẫn created_at; 2042 có alt NULL.
INSERT INTO catalog.product_images (id, product_id, url, alt, "position", is_main, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000002011', '5b1b0000-0000-7000-8000-000000000201', 'https://picsum.photos/seed/5b1b-2011/600/600', 'Product image 1', 0, true,  '2026-09-19 09:00:00.201', '2026-09-19 09:00:00.201'),
  ('5b1b0000-0000-7000-8000-000000002021', '5b1b0000-0000-7000-8000-000000000202', 'https://picsum.photos/seed/5b1b-2021/600/600', 'Product image 1', 0, true,  '2026-09-19 09:00:00.202', '2026-09-19 09:00:00.202'),
  ('5b1b0000-0000-7000-8000-000000002041', '5b1b0000-0000-7000-8000-000000000204', 'https://picsum.photos/seed/5b1b-2041/600/600', 'Product image 1', 0, true,  '2026-09-19 09:00:00.204', '2026-09-19 09:00:00.204'),
  ('5b1b0000-0000-7000-8000-000000002042', '5b1b0000-0000-7000-8000-000000000204', 'https://picsum.photos/seed/5b1b-2042/600/600', NULL,              0, false, '2026-09-19 09:00:00.204', '2026-09-19 09:00:00.204')
ON CONFLICT DO NOTHING;

-- ── catalog.product_skus ──────────────────────────────────────────────────
-- Cả hai thuộc sản phẩm 203 (status 1, deleted 0), để detail ở lát 1b.2 thấy
-- SKU status=0 lẫn SKU status=1 không có inventory; 204 không SKU nào.
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('5b1b0000-0000-7000-8000-000000000301', '5b1b0000-0000-7000-8000-000000000203', 'SKU-5B1B-000000000301', 90000,  120000, 'VND', '{"Size": "M", "Màu sắc": "Đỏ"}',   0, 0),
  ('5b1b0000-0000-7000-8000-000000000302', '5b1b0000-0000-7000-8000-000000000203', 'SKU-5B1B-000000000302', 150000, 150000, 'VND', '{"Size": "L", "Màu sắc": "Xanh"}', 1, 0)
ON CONFLICT DO NOTHING;

-- ── catalog.inventories ───────────────────────────────────────────────────
-- Chỉ SKU 301 có dòng tồn kho; SKU 302 cố ý không có.
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000003011', '5b1b0000-0000-7000-8000-000000000301', 100, 0, false, 0, 0, 0, '2026-09-19 09:00:00.301', '2026-09-19 09:00:00.301')
ON CONFLICT DO NOTHING;

COMMIT;
