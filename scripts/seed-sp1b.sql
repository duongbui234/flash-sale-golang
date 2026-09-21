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
-- product_view: view của product deleted=0 (202–206) KHÔNG viết ở đây, mà do
-- `_rebuild-all` của Nest dựng (scripts/rebuild-product-view.sh, spec §11.1).
-- Seed chỉ viết tay dòng view cho product deleted≠0 (201, 207, 208), thứ
-- rebuild không bao giờ dựng — xem khối cuối file.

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

-- ══ Lát 1b.2: ca biên của GET /products/{idOrSlug} (detail, spec §11.B) ═══
-- Chỉ THÊM khối, không sửa dòng nào ở trên. Thứ tự khối theo khoá ngoại:
-- products → product_attributes → attribute_values → product_skus →
-- inventories → product_view.

-- ── catalog.products (detail) ─────────────────────────────────────────────
-- Thuộc shop 104, slug theo generateProductSlug như trên.
--   205 đủ biến thể: category 406 (sâu 4 tầng, nên category_path 4 phần tử),
--       description NULL, avg_rating 4.50, review_count 2 (star_distribution
--       khớp: một lượt 4 sao, một lượt 5 sao);
--   206 category_id NULL: detail ra categoryId null, categoryPath [];
--   207 deleted=1 mà view còn sống (khối product_view bên dưới): detail 200
--       với attributes [] và skus [], dù 207 CÓ attribute và SKU;
--   208 deleted=2: không bảng nào có CHECK trên cột deleted, và Nest so
--       `view.deleted === 1`, nên view deleted=2 vẫn ra 200.
INSERT INTO catalog.products (id, shop_id, category_id, name, slug, description, status, deleted, deleted_at, avg_rating, rating_updated_at, review_count, star_distribution, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000205', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000406', 'Seed 1b sản phẩm đủ biến thể',     'seed-1b-san-pham-du-bien-the-000000000205',     NULL,                                                      1, 0, NULL,                      4.50, '2026-09-19 09:00:00.205', 2, '{"1": 0, "2": 0, "3": 0, "4": 1, "5": 1}', '2026-09-19 09:00:00.205', '2026-09-19 09:00:00.205'),
  ('5b1b0000-0000-7000-8000-000000000206', '5b1b0000-0000-7000-8000-000000000104', NULL,                                   'Seed 1b sản phẩm không danh mục',  'seed-1b-san-pham-khong-danh-muc-000000000206',  'Sản phẩm seed lát 1b: category_id NULL.',                 1, 0, NULL,                      NULL, NULL,                      0, DEFAULT,                                    '2026-09-19 09:00:00.206', '2026-09-19 09:00:00.206'),
  ('5b1b0000-0000-7000-8000-000000000207', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm đã xoá còn view', 'seed-1b-san-pham-da-xoa-con-view-000000000207', 'Sản phẩm seed lát 1b: product deleted=1, view còn sống.', 1, 1, '2026-09-19 09:30:00.207', NULL, NULL,                      0, DEFAULT,                                    '2026-09-19 09:00:00.207', '2026-09-19 09:30:00.207'),
  ('5b1b0000-0000-7000-8000-000000000208', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm cờ xoá bằng 2',   'seed-1b-san-pham-co-xoa-bang-2-000000000208',   'Sản phẩm seed lát 1b: deleted=2.',                        1, 2, '2026-09-19 09:30:00.208', NULL, NULL,                      0, DEFAULT,                                    '2026-09-19 09:00:00.208', '2026-09-19 09:30:00.208')
ON CONFLICT DO NOTHING;

-- ── catalog.product_attributes ────────────────────────────────────────────
-- 501, 502 của 205 (position 0, 1, không tie). 503 của 207: product đã xoá
-- nên detail KHÔNG được trả nó — attributes [] của 207 là do cờ deleted của
-- product, không phải do bảng rỗng.
INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES
  ('5b1b0000-0000-7000-8000-000000000501', '5b1b0000-0000-7000-8000-000000000205', 'Size',    0),
  ('5b1b0000-0000-7000-8000-000000000502', '5b1b0000-0000-7000-8000-000000000205', 'Màu sắc', 1),
  ('5b1b0000-0000-7000-8000-000000000503', '5b1b0000-0000-7000-8000-000000000207', 'Size',    0)
ON CONFLICT DO NOTHING;

-- ── catalog.attribute_values ──────────────────────────────────────────────
-- Hai value mỗi attribute của 205 (position 0, 1); một value cho 503.
INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES
  ('5b1b0000-0000-7000-8000-000000000601', '5b1b0000-0000-7000-8000-000000000501', 'M',    0),
  ('5b1b0000-0000-7000-8000-000000000602', '5b1b0000-0000-7000-8000-000000000501', 'L',    1),
  ('5b1b0000-0000-7000-8000-000000000603', '5b1b0000-0000-7000-8000-000000000502', 'Đỏ',   0),
  ('5b1b0000-0000-7000-8000-000000000604', '5b1b0000-0000-7000-8000-000000000502', 'Xanh', 1),
  ('5b1b0000-0000-7000-8000-000000000605', '5b1b0000-0000-7000-8000-000000000503', 'M',    0)
ON CONFLICT DO NOTHING;

-- ── catalog.product_skus (detail) ─────────────────────────────────────────
-- LUẬT THỨ TỰ: detail của Nest đọc product_skus KHÔNG ORDER BY, nên thứ tự
-- `skus` là thứ tự index (product_id, status, TID) ở dev, và thứ tự heap
-- (seq scan) ở DB fixture nhỏ. Để cả hai tất định và trùng nhau: trong một
-- sản phẩm, SKU status=0 mang id NHỎ hơn mọi SKU status=1, và mọi SKU chèn
-- theo id tăng dần trong MỘT câu INSERT. Khi đó thứ tự index, thứ tự heap và
-- thứ tự khoá chính là một (test/integration/seed_sp1b_test.go khoá luật này).
-- Thêm SKU seed mới thì giữ luật; không UPDATE dòng SKU seed (đổi TID).
--   303 status=0, đứng trước; 304 giá có phần lẻ (120000.5), inventory flash
--   sale; 305 jsonb có key số nguyên và giá trị số: key "10000" DÀI hơn
--   "Size" nên jsonb xếp nó sau "Size", còn JSON.parse của JS đẩy nó lên đầu,
--   và 1.0 ra 1 (jsjson.Normalize). Rebuild của Nest đọc jsonb bằng
--   jsonb_each_text nên nhận cả giá trị số ("1.0");
--   306 SKU duy nhất của 206; 307 của 207, status=0 như softDelete của Nest
--   (product.repository.ts: tắt mọi SKU rồi mới đặt deleted=1).
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('5b1b0000-0000-7000-8000-000000000303', '5b1b0000-0000-7000-8000-000000000205', 'SKU-5B1B-000000000303', 80000,    100000, 'VND', '{"Size": "M", "Màu sắc": "Đỏ"}',            0, 0),
  ('5b1b0000-0000-7000-8000-000000000304', '5b1b0000-0000-7000-8000-000000000205', 'SKU-5B1B-000000000304', 120000.5, 150000, 'VND', '{"Size": "L", "Màu sắc": "Xanh"}',          1, 3),
  ('5b1b0000-0000-7000-8000-000000000305', '5b1b0000-0000-7000-8000-000000000205', 'SKU-5B1B-000000000305', 250000,   250000, 'VND', '{"Size": "M", "10000": "x", "he_so": 1.0}', 1, 0),
  ('5b1b0000-0000-7000-8000-000000000306', '5b1b0000-0000-7000-8000-000000000206', 'SKU-5B1B-000000000306', 60000,    60000,  'VND', '{"Size": "M"}',                             1, 0),
  ('5b1b0000-0000-7000-8000-000000000307', '5b1b0000-0000-7000-8000-000000000207', 'SKU-5B1B-000000000307', 70000,    70000,  'VND', '{"Size": "M"}',                             0, 0)
ON CONFLICT DO NOTHING;

-- ── catalog.inventories (detail) ──────────────────────────────────────────
-- Mã inventory = mã SKU + 1. 3041 là inventory flash sale (cờ ở inventories;
-- is_flash_sale của VIEW tính từ marketing.flash_sale_items nên vẫn false).
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000003031', '5b1b0000-0000-7000-8000-000000000303', 50, 0, false, 0,  0, 0, '2026-09-19 09:00:00.303', '2026-09-19 09:00:00.303'),
  ('5b1b0000-0000-7000-8000-000000003041', '5b1b0000-0000-7000-8000-000000000304', 40, 5, true,  10, 2, 3, '2026-09-19 09:00:00.304', '2026-09-19 09:00:00.304'),
  ('5b1b0000-0000-7000-8000-000000003051', '5b1b0000-0000-7000-8000-000000000305', 7,  0, false, 0,  0, 0, '2026-09-19 09:00:00.305', '2026-09-19 09:00:00.305'),
  ('5b1b0000-0000-7000-8000-000000003061', '5b1b0000-0000-7000-8000-000000000306', 20, 0, false, 0,  0, 0, '2026-09-19 09:00:00.306', '2026-09-19 09:00:00.306'),
  ('5b1b0000-0000-7000-8000-000000003071', '5b1b0000-0000-7000-8000-000000000307', 5,  0, false, 0,  0, 0, '2026-09-19 09:00:00.307', '2026-09-19 09:00:00.307')
ON CONFLICT DO NOTHING;

-- ── catalog.product_view (VIẾT TAY, chỉ cho product deleted≠0) ────────────
-- Vì sao viết tay: rebuild của Nest lọc `p.deleted = 0` (cả rebuildAll lẫn
-- buildProductViewSelectSQL), nên KHÔNG BAO GIỜ dựng view cho 201, 207, 208;
-- còn markDeleted chỉ UPDATE dòng view đã có. Không viết tay thì detail
-- không có ca "view.deleted === 1" hay "view sống, product đã xoá" nào.
-- View của product deleted=0 (202–206) KHÔNG viết ở đây: `_rebuild-all` dựng.
--
-- Giá trị mỗi cột = đúng thứ buildProductViewSelectSQL của Nest tính trên dữ
-- liệu seed của product đó khi bỏ điều kiện deleted (shop_name của shop 104,
-- thumbnail_url = ảnh is_main, min/max/sku_count/sku_attributes chỉ tính SKU
-- status=1 nên NULL/0, category_path = tổ tiên theo depth giảm dần,
-- updated_at = products.updated_at). Hai chỗ cố ý khác:
--   - viewed_at: Nest dùng NOW(); ở đây cố định theo luật mili giây.
--   - 207.deleted = 0: view CÒN SỐNG dù product đã xoá (vd event
--     product.deleted chưa tới consumer) → detail 200 với attributes [], skus [].
-- 201 = trạng thái sau markDeleted (deleted=1) → 404 do `view.deleted === 1`.
-- 208 deleted=2, status=1 → 200 (`=== 1` nguyên văn, không phải `!== 0`).
-- Không chèn search_vector (cột GENERATED). Danh sách cột theo đúng thứ tự
-- INSERT của ProductViewService.rebuild.
-- PHÉP ĐỐI CHIẾU với SQL rebuild của Nest (buildProductViewSelectSQL) chỉ chạy
-- BẰNG TAY lúc soạn plan và lúc review, không có test thường trực: test seed
-- chỉ khoá đúng các giá trị viết dưới đây. Nest đổi buildProductViewSelectSQL
-- thì phải đối chiếu lại ba dòng này (chạy câu của Nest trên dev, bỏ điều kiện
-- `p.deleted = 0`, so từng cột) và sửa cả ở đây lẫn ở test seed.
INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, total_stock, sku_count, avg_rating, review_count, is_flash_sale, flash_sale_price, flash_sale_stock, slug, description, sold_count, thumbnail_url, sku_attributes, category_path, created_at, updated_at, viewed_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000201', 'Seed 1b sản phẩm đã xoá',          1, 1, '5b1b0000-0000-7000-8000-000000000104', 'Seed 1b Có Logo Store', '5b1b0000-0000-7000-8000-000000000401', NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, 'seed-1b-san-pham-da-xoa-000000000201',          'Sản phẩm seed lát 1b: deleted=1.',                        0, 'https://picsum.photos/seed/5b1b-2011/600/600', NULL, '{5b1b0000-0000-7000-8000-000000000401}', '2026-09-19 09:00:00.201', '2026-09-19 09:30:00.201', '2026-09-19 09:30:00.201'),
  ('5b1b0000-0000-7000-8000-000000000207', 'Seed 1b sản phẩm đã xoá còn view', 1, 0, '5b1b0000-0000-7000-8000-000000000104', 'Seed 1b Có Logo Store', '5b1b0000-0000-7000-8000-000000000401', NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, 'seed-1b-san-pham-da-xoa-con-view-000000000207', 'Sản phẩm seed lát 1b: product deleted=1, view còn sống.', 0, NULL,                                           NULL, '{5b1b0000-0000-7000-8000-000000000401}', '2026-09-19 09:00:00.207', '2026-09-19 09:30:00.207', '2026-09-19 09:00:00.207'),
  ('5b1b0000-0000-7000-8000-000000000208', 'Seed 1b sản phẩm cờ xoá bằng 2',   1, 2, '5b1b0000-0000-7000-8000-000000000104', 'Seed 1b Có Logo Store', '5b1b0000-0000-7000-8000-000000000401', NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, 'seed-1b-san-pham-co-xoa-bang-2-000000000208',   'Sản phẩm seed lát 1b: deleted=2.',                        0, NULL,                                           NULL, '{5b1b0000-0000-7000-8000-000000000401}', '2026-09-19 09:00:00.208', '2026-09-19 09:30:00.208', '2026-09-19 09:30:00.208')
ON CONFLICT DO NOTHING;

COMMIT;
