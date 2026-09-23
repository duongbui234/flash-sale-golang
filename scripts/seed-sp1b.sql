-- scripts/seed-sp1b.sql — dữ liệu biên cho lát 1b và 1c (spec SP1 §11.1,
-- §12.1; S17, S26).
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
--     golden chụp lại vẫn ra cùng byte và thấy rõ định dạng mili giây. Mã 4
--     chữ số: ảnh và inventory lấy mã sản phẩm/SKU (2011 → .201); review và
--     vote của lát 1c lấy 3 chữ số cuối của chính mã (7013 → .013), trừ các
--     nhóm cố ý trùng thời điểm (xem khối lát 1c).
--
-- product_view: view của product deleted=0 (202–206, và 209 của lát 1c)
-- KHÔNG viết ở đây, mà do Nest dựng (scripts/rebuild-product-view.sh:
-- `_rebuild-all`, hoặc `--id <uuid>` cho một sản phẩm; spec §11.1, §12.1).
-- Seed chỉ viết tay dòng view cho product deleted≠0 (201, 207, 208), thứ
-- rebuild không bao giờ dựng — xem khối product_view của lát 1b.2.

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

-- ══ Lát 1c.1: review của GET /products/{productId}/reviews (spec §12.1, S26) ═
-- Chỉ THÊM khối, không sửa dòng nào ở trên. Thứ tự khối theo khoá ngoại:
-- users → products → product_images → product_skus → inventories →
-- product_reviews (FK product_id → products, ON DELETE RESTRICT) →
-- review_votes (không có khoá ngoại nào). Không seed flash sale (spec §12.1).

-- ── iam.users (người mua) ─────────────────────────────────────────────────
-- Tác giả review và người vote. Role USER; password không phải hash bcrypt
-- như user 1–4, nên không ai đăng nhập được. Id cố định: chạy được cả trên
-- DB fixture/CI, và không làm bẩn /reviews/me của user thật.
INSERT INTO iam.users (id, email, password, name, role, status, deleted, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000005', 'seed-sp1c-nguoi-mua-05@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 05', 'USER', 1, 0, '2026-09-19 09:00:00.005', '2026-09-19 09:00:00.005'),
  ('5b1b0000-0000-7000-8000-000000000006', 'seed-sp1c-nguoi-mua-06@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 06', 'USER', 1, 0, '2026-09-19 09:00:00.006', '2026-09-19 09:00:00.006'),
  ('5b1b0000-0000-7000-8000-000000000007', 'seed-sp1c-nguoi-mua-07@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 07', 'USER', 1, 0, '2026-09-19 09:00:00.007', '2026-09-19 09:00:00.007'),
  ('5b1b0000-0000-7000-8000-000000000008', 'seed-sp1c-nguoi-mua-08@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 08', 'USER', 1, 0, '2026-09-19 09:00:00.008', '2026-09-19 09:00:00.008'),
  ('5b1b0000-0000-7000-8000-000000000009', 'seed-sp1c-nguoi-mua-09@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 09', 'USER', 1, 0, '2026-09-19 09:00:00.009', '2026-09-19 09:00:00.009'),
  ('5b1b0000-0000-7000-8000-000000000010', 'seed-sp1c-nguoi-mua-10@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 10', 'USER', 1, 0, '2026-09-19 09:00:00.010', '2026-09-19 09:00:00.010'),
  ('5b1b0000-0000-7000-8000-000000000011', 'seed-sp1c-nguoi-mua-11@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 11', 'USER', 1, 0, '2026-09-19 09:00:00.011', '2026-09-19 09:00:00.011'),
  ('5b1b0000-0000-7000-8000-000000000012', 'seed-sp1c-nguoi-mua-12@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1c Người mua 12', 'USER', 1, 0, '2026-09-19 09:00:00.012', '2026-09-19 09:00:00.012')
ON CONFLICT DO NOTHING;

-- ── catalog.products (nhiều đánh giá) ─────────────────────────────────────
-- 209 thuộc shop 104, category 401, status 1, deleted 0. Điểm tổng hợp GHI
-- SẴN đúng bằng ReviewAggregationService.rebuild() của Nest tính trên các
-- review được tính điểm của khối review bên dưới (PUBLISHED + FLAGGED,
-- deleted_at NULL): 62 review, tổng 228 sao, 228/62 = 3.677… → toFixed(2)
-- = "3.68"; star_distribution đủ 5 key như ZERO_DIST. Seed SQL không chạy
-- consumer nào của Nest, nên không ghi sẵn thì điểm lệch với review mãi.
-- rating_updated_at = updated_at = lúc của sự kiện cuối cùng làm đổi điểm
-- (7065 bị xoá, 2026-09-21 11:30:00.065): consumer của Nest ghi products qua
-- Prisma nên @updatedAt đổi theo. Sau rebuild view, view của 209 mang cùng
-- avg_rating, review_count và updated_at.
INSERT INTO catalog.products (id, shop_id, category_id, name, slug, description, status, deleted, deleted_at, avg_rating, rating_updated_at, review_count, star_distribution, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000209', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1c nhiều đánh giá', 'seed-1c-nhieu-danh-gia-000000000209', 'Sản phẩm seed lát 1c: 60 đánh giá hiện, 62 đánh giá được tính điểm.', 1, 0, NULL, 3.68, '2026-09-21 11:30:00.065', 62, '{"1": 7, "2": 7, "3": 9, "4": 15, "5": 24}', '2026-09-19 09:00:00.209', '2026-09-21 11:30:00.065')
ON CONFLICT DO NOTHING;

-- ── catalog.product_images, product_skus, inventories (của 209) ───────────
-- Một ảnh main, một SKU status=1 có inventory: view do Nest dựng
-- (scripts/rebuild-product-view.sh --id, spec §12.1) có thumbnail_url,
-- min_price, total_stock. Mã ảnh = mã sản phẩm + 1, inventory = mã SKU + 1.
INSERT INTO catalog.product_images (id, product_id, url, alt, "position", is_main, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000002091', '5b1b0000-0000-7000-8000-000000000209', 'https://picsum.photos/seed/5b1b-2091/600/600', 'Product image 1', 0, true, '2026-09-19 09:00:00.209', '2026-09-19 09:00:00.209')
ON CONFLICT DO NOTHING;

INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('5b1b0000-0000-7000-8000-000000000308', '5b1b0000-0000-7000-8000-000000000209', 'SKU-5B1B-000000000308', 99000, 129000, 'VND', '{"Size": "M"}', 1, 0)
ON CONFLICT DO NOTHING;

INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000003081', '5b1b0000-0000-7000-8000-000000000308', 100, 0, false, 0, 0, 0, '2026-09-19 09:00:00.308', '2026-09-19 09:00:00.308')
ON CONFLICT DO NOTHING;

-- ── catalog.product_reviews ───────────────────────────────────────────────
-- Mã review 7001–7066 thuộc 209, 7101–7104 thuộc 205. Mỗi dòng VALUES là
-- một review; cột suy từ mã (xem SELECT): order_item_id = mã + 1000 (80NN,
-- 81NN; unique), order_id = mã + 2000 (90NN, 91NN) — id giả, FK mềm;
-- user_id = user seed 0005 + (mã − 1) mod 8; shop_id = shop 104 của sản
-- phẩm; anh = số ảnh (URL picsum theo mã) hoặc 'null' (jsonb null); video
-- = có video_url; profanity_hits chỉ ở review FLAGGED.
--
-- Thời gian: review tạo ngày 2026-09-20; mili giây của mọi mốc = 3 chữ số
-- cuối của mã (7013 → .013), TRỪ hai nhóm cố ý trùng thời điểm (lấy thời
-- điểm của mã nhỏ nhất nhóm) và 7064. created_at KHÔNG tăng theo mã, nên
-- sort recent khác thứ tự id. updated_at = lần ghi cuối của dòng:
-- max(created_at, edited_at, seller_reply_at, vote cuối — @updatedAt của
-- Prisma, lúc kiểm duyệt/xoá).
--
-- 209 — 60 PUBLISHED sống: 5★×24, 4★×15, 3★×9, 2★×6, 1★×6. limit mặc định
-- 20 ⇒ đúng 3 trang, trang cuối đầy nên nextCursor null. Vị trí theo sort
-- recent (created_at DESC, id DESC) và ca biên:
--   vị trí 18–22: 7039, 7031, 7023, 7015, 7007 trùng created_at tới mili giây
--     (14:30:00.007), biên trang 1/2 của limit 20 rơi giữa nhóm; ba review
--     4★ 7031, 7015, 7007 trùng cả (rating, created_at);
--   vị trí 39–41: 7054, 7046, 7038 trùng (helpful_count = 3, created_at
--     11:20:00.038), biên trang 2/3 rơi giữa nhóm;
--   helpful_count: 7001 = 12, 7050 = 7, 7010 và nhóm trên = 3, còn lại 0;
--   images: 7002 [] + video; 7012, 7023, 7057 một ảnh; 7033 hai ảnh + video;
--     7044 ba ảnh; 7020 chín ảnh; 7027 jsonb null (quirk hasMedia: SQL của
--     Prisma tính là có media, item trả images []); còn lại [] không video;
--   seller_reply + seller_reply_at: 7001, 7005, 7015, 7020, 7029, 7036,
--     7048, 7058;
--   đã sửa: 7011 (edit_count 1), 7042 (edit_count 3); is_verified = false:
--     7016, 7053;
--   comment NULL: 7004, 7018, 7025, 7037, 7049; comment rỗng '': 7032;
--     7013 có emoji ngoài BMP, CJK, <b> và &.
-- 209 — không hiện ở route public (cursor biên của spec §12.A):
--   7061 (1★), 7062 (2★) FLAGGED: vẫn được tính điểm;
--   7063 HIDDEN, created_at giữa vị trí 11 và 12; 7064 HIDDEN, created_at
--     trùng nhóm 14:30:00.007 và id lớn hơn cả nhóm;
--   7065 REMOVED + deleted_at, giữa vị trí 30 và 31; 7066 PUBLISHED +
--     deleted_at, giữa 50 và 51 — Nest không tự sinh trạng thái này (xoá
--     của user đặt REMOVED); có để khoá riêng điều kiện deleted_at IS NULL.
-- 205 — điểm vẫn đúng 4.50 / 2 / {"4": 1, "5": 1} như dòng products của
--   lát 1b.2 (không sửa dòng đó): 7101 4★ PUBLISHED (hai ảnh, seller_reply,
--   helpful_count 2; created_at giữa vị trí 25 và 26 của 209 ⇒ cursor
--   "product khác" nuốt một dòng), 7102 5★ PUBLISHED (video, images []),
--   7103 HIDDEN, 7104 REMOVED + deleted_at. rating_updated_at của 205 (seed
--   1b.2) vì thế sớm hơn các review này; không route nào đọc cột đó.
INSERT INTO catalog.product_reviews (id, product_id, order_id, order_item_id, user_id, shop_id, rating, comment, images, video_url, status, is_verified, profanity_hits, seller_reply, seller_reply_at, helpful_count, edited_at, edit_count, created_at, updated_at, deleted_at)
SELECT ('5b1b0000-0000-7000-8000-00000000' || r.ma)::uuid,
       ('5b1b0000-0000-7000-8000-000000000' || r.sp)::uuid,
       ('5b1b0000-0000-7000-8000-00000000' || (r.ma::int + 2000))::uuid,
       ('5b1b0000-0000-7000-8000-00000000' || (r.ma::int + 1000))::uuid,
       ('5b1b0000-0000-7000-8000-0000000000' || lpad((5 + (r.ma::int - 1) % 8)::text, 2, '0'))::uuid,
       '5b1b0000-0000-7000-8000-000000000104'::uuid,
       r.sao,
       r.binh_luan,
       CASE WHEN r.anh = 'null' THEN 'null'::jsonb
            ELSE (SELECT coalesce(jsonb_agg('https://picsum.photos/seed/5b1b-' || r.ma || '-' || i || '/600/600' ORDER BY i), '[]'::jsonb)
                  FROM generate_series(1, r.anh::int) AS i) END,
       CASE WHEN r.video THEN 'https://seed-1c.flashsale.test/video/5b1b-' || r.ma || '.mp4' END,
       r.trang_thai::catalog."ReviewStatus",
       r.xac_minh,
       CASE WHEN r.trang_thai = 'FLAGGED' THEN '{"hits": [{"word": "seed-tu-cam", "severity": "heavy"}], "score": 3}'::jsonb END,
       r.phan_hoi, r.phan_hoi_luc::timestamp, r.huu_ich, r.sua_luc::timestamp, r.so_lan_sua,
       r.tao_luc::timestamp, r.cap_nhat_luc::timestamp, r.xoa_luc::timestamp
FROM (VALUES
  ('7001', '209', 5, 'PUBLISHED', '2026-09-20 11:50:00.001', 12, '0', false, 'Seed 1c: 5 sao (7001).', 'Shop cảm ơn bạn (7001).', '2026-09-21 08:05:00.001', NULL, 0, true, '2026-09-21 10:12:00.512', NULL),
  ('7002', '209', 4, 'PUBLISHED', '2026-09-20 15:40:00.002', 0, '0', true, 'Seed 1c: 4 sao (7002).', NULL, NULL, NULL, 0, true, '2026-09-20 15:40:00.002', NULL),
  ('7003', '209', 5, 'PUBLISHED', '2026-09-20 09:20:00.003', 0, '0', false, 'Seed 1c: 5 sao (7003).', NULL, NULL, NULL, 0, true, '2026-09-20 09:20:00.003', NULL),
  ('7004', '209', 3, 'PUBLISHED', '2026-09-20 13:10:00.004', 0, '0', false, NULL, NULL, NULL, NULL, 0, true, '2026-09-20 13:10:00.004', NULL),
  ('7005', '209', 5, 'PUBLISHED', '2026-09-20 17:00:00.005', 0, '0', false, 'Seed 1c: 5 sao (7005).', 'Shop cảm ơn bạn (7005).', '2026-09-21 08:10:00.005', NULL, 0, true, '2026-09-21 08:10:00.005', NULL),
  ('7006', '209', 1, 'PUBLISHED', '2026-09-20 10:40:00.006', 0, '0', false, 'Seed 1c: 1 sao (7006).', NULL, NULL, NULL, 0, true, '2026-09-20 10:40:00.006', NULL),
  ('7007', '209', 4, 'PUBLISHED', '2026-09-20 14:30:00.007', 0, '0', false, 'Seed 1c: 4 sao (7007).', NULL, NULL, NULL, 0, true, '2026-09-20 14:30:00.007', NULL),
  ('7008', '209', 5, 'PUBLISHED', '2026-09-20 08:10:00.008', 0, '0', false, 'Seed 1c: 5 sao (7008).', NULL, NULL, NULL, 0, true, '2026-09-20 08:10:00.008', NULL),
  ('7009', '209', 2, 'PUBLISHED', '2026-09-20 12:00:00.009', 0, '0', false, 'Seed 1c: 2 sao (7009).', NULL, NULL, NULL, 0, true, '2026-09-20 12:00:00.009', NULL),
  ('7010', '209', 5, 'PUBLISHED', '2026-09-20 15:50:00.010', 3, '0', false, 'Seed 1c: 5 sao (7010).', NULL, NULL, NULL, 0, true, '2026-09-21 10:15:00.515', NULL),
  ('7011', '209', 4, 'PUBLISHED', '2026-09-20 09:30:00.011', 0, '0', false, 'Seed 1c: 4 sao (7011).', NULL, NULL, '2026-09-20 11:30:00.011', 1, true, '2026-09-20 11:30:00.011', NULL),
  ('7012', '209', 3, 'PUBLISHED', '2026-09-20 13:20:00.012', 0, '1', false, 'Seed 1c: 3 sao (7012).', NULL, NULL, NULL, 0, true, '2026-09-20 13:20:00.012', NULL),
  ('7013', '209', 5, 'PUBLISHED', '2026-09-20 17:10:00.013', 0, '0', false, 'Hàng tốt 👍 — giao nhanh, 好评! <b>5 sao</b> & sẽ mua lại (7013).', NULL, NULL, NULL, 0, true, '2026-09-20 17:10:00.013', NULL),
  ('7014', '209', 5, 'PUBLISHED', '2026-09-20 10:50:00.014', 0, '0', false, 'Seed 1c: 5 sao (7014).', NULL, NULL, NULL, 0, true, '2026-09-20 10:50:00.014', NULL),
  ('7015', '209', 4, 'PUBLISHED', '2026-09-20 14:30:00.007', 0, '0', false, 'Seed 1c: 4 sao (7015).', 'Shop cảm ơn bạn (7015).', '2026-09-21 08:15:00.015', NULL, 0, true, '2026-09-21 08:15:00.015', NULL),
  ('7016', '209', 1, 'PUBLISHED', '2026-09-20 08:20:00.016', 0, '0', false, 'Seed 1c: 1 sao (7016).', NULL, NULL, NULL, 0, false, '2026-09-20 08:20:00.016', NULL),
  ('7017', '209', 5, 'PUBLISHED', '2026-09-20 12:10:00.017', 0, '0', false, 'Seed 1c: 5 sao (7017).', NULL, NULL, NULL, 0, true, '2026-09-20 12:10:00.017', NULL),
  ('7018', '209', 3, 'PUBLISHED', '2026-09-20 16:00:00.018', 0, '0', false, NULL, NULL, NULL, NULL, 0, true, '2026-09-20 16:00:00.018', NULL),
  ('7019', '209', 2, 'PUBLISHED', '2026-09-20 09:40:00.019', 0, '0', false, 'Seed 1c: 2 sao (7019).', NULL, NULL, NULL, 0, true, '2026-09-20 09:40:00.019', NULL),
  ('7020', '209', 4, 'PUBLISHED', '2026-09-20 13:30:00.020', 0, '9', false, 'Seed 1c: 4 sao (7020).', 'Shop cảm ơn bạn (7020).', '2026-09-21 08:20:00.020', NULL, 0, true, '2026-09-21 08:20:00.020', NULL),
  ('7021', '209', 5, 'PUBLISHED', '2026-09-20 17:20:00.021', 0, '0', false, 'Seed 1c: 5 sao (7021).', NULL, NULL, NULL, 0, true, '2026-09-20 17:20:00.021', NULL),
  ('7022', '209', 4, 'PUBLISHED', '2026-09-20 11:00:00.022', 0, '0', false, 'Seed 1c: 4 sao (7022).', NULL, NULL, NULL, 0, true, '2026-09-20 11:00:00.022', NULL),
  ('7023', '209', 5, 'PUBLISHED', '2026-09-20 14:30:00.007', 0, '1', false, 'Seed 1c: 5 sao (7023).', NULL, NULL, NULL, 0, true, '2026-09-20 14:30:00.007', NULL),
  ('7024', '209', 3, 'PUBLISHED', '2026-09-20 08:30:00.024', 0, '0', false, 'Seed 1c: 3 sao (7024).', NULL, NULL, NULL, 0, true, '2026-09-20 08:30:00.024', NULL),
  ('7025', '209', 5, 'PUBLISHED', '2026-09-20 12:20:00.025', 0, '0', false, NULL, NULL, NULL, NULL, 0, true, '2026-09-20 12:20:00.025', NULL),
  ('7026', '209', 1, 'PUBLISHED', '2026-09-20 16:10:00.026', 0, '0', false, 'Seed 1c: 1 sao (7026).', NULL, NULL, NULL, 0, true, '2026-09-20 16:10:00.026', NULL),
  ('7027', '209', 4, 'PUBLISHED', '2026-09-20 09:50:00.027', 0, 'null', false, 'Seed 1c: 4 sao (7027).', NULL, NULL, NULL, 0, true, '2026-09-20 09:50:00.027', NULL),
  ('7028', '209', 5, 'PUBLISHED', '2026-09-20 13:40:00.028', 0, '0', false, 'Seed 1c: 5 sao (7028).', NULL, NULL, NULL, 0, true, '2026-09-20 13:40:00.028', NULL),
  ('7029', '209', 2, 'PUBLISHED', '2026-09-20 17:30:00.029', 0, '0', false, 'Seed 1c: 2 sao (7029).', 'Shop cảm ơn bạn (7029).', '2026-09-21 08:25:00.029', NULL, 0, true, '2026-09-21 08:25:00.029', NULL),
  ('7030', '209', 5, 'PUBLISHED', '2026-09-20 11:10:00.030', 0, '0', false, 'Seed 1c: 5 sao (7030).', NULL, NULL, NULL, 0, true, '2026-09-20 11:10:00.030', NULL),
  ('7031', '209', 4, 'PUBLISHED', '2026-09-20 14:30:00.007', 0, '0', false, 'Seed 1c: 4 sao (7031).', NULL, NULL, NULL, 0, true, '2026-09-20 14:30:00.007', NULL),
  ('7032', '209', 3, 'PUBLISHED', '2026-09-20 08:40:00.032', 0, '0', false, '', NULL, NULL, NULL, 0, true, '2026-09-20 08:40:00.032', NULL),
  ('7033', '209', 5, 'PUBLISHED', '2026-09-20 12:30:00.033', 0, '2', true, 'Seed 1c: 5 sao (7033).', NULL, NULL, NULL, 0, true, '2026-09-20 12:30:00.033', NULL),
  ('7034', '209', 5, 'PUBLISHED', '2026-09-20 16:20:00.034', 0, '0', false, 'Seed 1c: 5 sao (7034).', NULL, NULL, NULL, 0, true, '2026-09-20 16:20:00.034', NULL),
  ('7035', '209', 4, 'PUBLISHED', '2026-09-20 10:00:00.035', 0, '0', false, 'Seed 1c: 4 sao (7035).', NULL, NULL, NULL, 0, true, '2026-09-20 10:00:00.035', NULL),
  ('7036', '209', 1, 'PUBLISHED', '2026-09-20 13:50:00.036', 0, '0', false, 'Seed 1c: 1 sao (7036).', 'Shop cảm ơn bạn (7036).', '2026-09-21 08:30:00.036', NULL, 0, true, '2026-09-21 08:30:00.036', NULL),
  ('7037', '209', 5, 'PUBLISHED', '2026-09-20 17:40:00.037', 0, '0', false, NULL, NULL, NULL, NULL, 0, true, '2026-09-20 17:40:00.037', NULL),
  ('7038', '209', 3, 'PUBLISHED', '2026-09-20 11:20:00.038', 3, '0', false, 'Seed 1c: 3 sao (7038).', NULL, NULL, NULL, 0, true, '2026-09-21 10:18:00.518', NULL),
  ('7039', '209', 2, 'PUBLISHED', '2026-09-20 14:30:00.007', 0, '0', false, 'Seed 1c: 2 sao (7039).', NULL, NULL, NULL, 0, true, '2026-09-20 14:30:00.007', NULL),
  ('7040', '209', 4, 'PUBLISHED', '2026-09-20 08:50:00.040', 0, '0', false, 'Seed 1c: 4 sao (7040).', NULL, NULL, NULL, 0, true, '2026-09-20 08:50:00.040', NULL),
  ('7041', '209', 5, 'PUBLISHED', '2026-09-20 12:40:00.041', 0, '0', false, 'Seed 1c: 5 sao (7041).', NULL, NULL, NULL, 0, true, '2026-09-20 12:40:00.041', NULL),
  ('7042', '209', 4, 'PUBLISHED', '2026-09-20 16:30:00.042', 0, '0', false, 'Seed 1c: 4 sao (7042).', NULL, NULL, '2026-09-20 19:30:00.042', 3, true, '2026-09-20 19:30:00.042', NULL),
  ('7043', '209', 5, 'PUBLISHED', '2026-09-20 10:10:00.043', 0, '0', false, 'Seed 1c: 5 sao (7043).', NULL, NULL, NULL, 0, true, '2026-09-20 10:10:00.043', NULL),
  ('7044', '209', 3, 'PUBLISHED', '2026-09-20 14:00:00.044', 0, '3', false, 'Seed 1c: 3 sao (7044).', NULL, NULL, NULL, 0, true, '2026-09-20 14:00:00.044', NULL),
  ('7045', '209', 5, 'PUBLISHED', '2026-09-20 17:50:00.045', 0, '0', false, 'Seed 1c: 5 sao (7045).', NULL, NULL, NULL, 0, true, '2026-09-20 17:50:00.045', NULL),
  ('7046', '209', 1, 'PUBLISHED', '2026-09-20 11:20:00.038', 3, '0', false, 'Seed 1c: 1 sao (7046).', NULL, NULL, NULL, 0, true, '2026-09-21 10:21:00.521', NULL),
  ('7047', '209', 4, 'PUBLISHED', '2026-09-20 15:20:00.047', 0, '0', false, 'Seed 1c: 4 sao (7047).', NULL, NULL, NULL, 0, true, '2026-09-20 15:20:00.047', NULL),
  ('7048', '209', 5, 'PUBLISHED', '2026-09-20 09:00:00.048', 0, '0', false, 'Seed 1c: 5 sao (7048).', 'Shop cảm ơn bạn (7048).', '2026-09-21 08:35:00.048', NULL, 0, true, '2026-09-21 08:35:00.048', NULL),
  ('7049', '209', 2, 'PUBLISHED', '2026-09-20 12:50:00.049', 0, '0', false, NULL, NULL, NULL, NULL, 0, true, '2026-09-20 12:50:00.049', NULL),
  ('7050', '209', 5, 'PUBLISHED', '2026-09-20 16:40:00.050', 7, '0', false, 'Seed 1c: 5 sao (7050).', NULL, NULL, NULL, 0, true, '2026-09-21 10:28:00.528', NULL),
  ('7051', '209', 4, 'PUBLISHED', '2026-09-20 10:20:00.051', 0, '0', false, 'Seed 1c: 4 sao (7051).', NULL, NULL, NULL, 0, true, '2026-09-20 10:20:00.051', NULL),
  ('7052', '209', 3, 'PUBLISHED', '2026-09-20 14:10:00.052', 0, '0', false, 'Seed 1c: 3 sao (7052).', NULL, NULL, NULL, 0, true, '2026-09-20 14:10:00.052', NULL),
  ('7053', '209', 5, 'PUBLISHED', '2026-09-20 18:00:00.053', 0, '0', false, 'Seed 1c: 5 sao (7053).', NULL, NULL, NULL, 0, false, '2026-09-20 18:00:00.053', NULL),
  ('7054', '209', 5, 'PUBLISHED', '2026-09-20 11:20:00.038', 3, '0', false, 'Seed 1c: 5 sao (7054).', NULL, NULL, NULL, 0, true, '2026-09-21 10:31:00.531', NULL),
  ('7055', '209', 4, 'PUBLISHED', '2026-09-20 15:30:00.055', 0, '0', false, 'Seed 1c: 4 sao (7055).', NULL, NULL, NULL, 0, true, '2026-09-20 15:30:00.055', NULL),
  ('7056', '209', 1, 'PUBLISHED', '2026-09-20 09:10:00.056', 0, '0', false, 'Seed 1c: 1 sao (7056).', NULL, NULL, NULL, 0, true, '2026-09-20 09:10:00.056', NULL),
  ('7057', '209', 5, 'PUBLISHED', '2026-09-20 13:00:00.057', 0, '1', false, 'Seed 1c: 5 sao (7057).', NULL, NULL, NULL, 0, true, '2026-09-20 13:00:00.057', NULL),
  ('7058', '209', 3, 'PUBLISHED', '2026-09-20 16:50:00.058', 0, '0', false, 'Seed 1c: 3 sao (7058).', 'Shop cảm ơn bạn (7058).', '2026-09-21 08:40:00.058', NULL, 0, true, '2026-09-21 08:40:00.058', NULL),
  ('7059', '209', 2, 'PUBLISHED', '2026-09-20 10:30:00.059', 0, '0', false, 'Seed 1c: 2 sao (7059).', NULL, NULL, NULL, 0, true, '2026-09-20 10:30:00.059', NULL),
  ('7060', '209', 4, 'PUBLISHED', '2026-09-20 14:20:00.060', 0, '0', false, 'Seed 1c: 4 sao (7060).', NULL, NULL, NULL, 0, true, '2026-09-20 14:20:00.060', NULL),
  ('7061', '209', 1, 'FLAGGED', '2026-09-20 16:25:00.061', 0, '0', false, 'Seed 1c: đánh giá bị gắn cờ (7061).', NULL, NULL, NULL, 0, true, '2026-09-20 16:25:00.061', NULL),
  ('7062', '209', 2, 'FLAGGED', '2026-09-20 12:15:00.062', 0, '0', false, 'Seed 1c: đánh giá bị gắn cờ (7062).', NULL, NULL, NULL, 0, true, '2026-09-20 12:15:00.062', NULL),
  ('7063', '209', 3, 'HIDDEN', '2026-09-20 16:15:00.063', 0, '0', false, 'Seed 1c: 3 sao (7063).', NULL, NULL, NULL, 0, true, '2026-09-21 11:00:00.063', NULL),
  ('7064', '209', 5, 'HIDDEN', '2026-09-20 14:30:00.007', 0, '0', false, 'Seed 1c: 5 sao (7064).', NULL, NULL, NULL, 0, true, '2026-09-21 11:05:00.064', NULL),
  ('7065', '209', 1, 'REMOVED', '2026-09-20 13:05:00.065', 0, '0', false, 'Seed 1c: 1 sao (7065).', NULL, NULL, NULL, 0, true, '2026-09-21 11:30:00.065', '2026-09-21 11:30:00.065'),
  ('7066', '209', 4, 'PUBLISHED', '2026-09-20 09:45:00.066', 0, '0', false, 'Seed 1c: 4 sao (7066).', NULL, NULL, NULL, 0, true, '2026-09-21 11:15:00.066', '2026-09-21 11:15:00.066'),
  ('7101', '205', 4, 'PUBLISHED', '2026-09-20 13:55:00.101', 2, '2', false, 'Seed 1c: 4 sao (7101).', 'Shop cảm ơn bạn (7101).', '2026-09-21 08:45:00.101', NULL, 0, true, '2026-09-21 10:33:00.533', NULL),
  ('7102', '205', 5, 'PUBLISHED', '2026-09-20 11:25:00.102', 0, '0', true, 'Seed 1c: 5 sao (7102).', NULL, NULL, NULL, 0, true, '2026-09-20 11:25:00.102', NULL),
  ('7103', '205', 2, 'HIDDEN', '2026-09-20 15:35:00.103', 0, '0', false, 'Seed 1c: 2 sao (7103).', NULL, NULL, NULL, 0, true, '2026-09-21 11:10:00.103', NULL),
  ('7104', '205', 1, 'REMOVED', '2026-09-20 10:35:00.104', 0, '0', false, 'Seed 1c: 1 sao (7104).', NULL, NULL, NULL, 0, true, '2026-09-21 11:20:00.104', '2026-09-21 11:20:00.104')
) AS r (ma, sp, sao, trang_thai, tao_luc, huu_ich, anh, video, binh_luan, phan_hoi, phan_hoi_luc, sua_luc, so_lan_sua, xac_minh, cap_nhat_luc, xoa_luc)
ON CONFLICT DO NOTHING;

-- ── catalog.review_votes ──────────────────────────────────────────────────
-- Số dòng của mỗi review ĐÚNG BẰNG helpful_count của nó: Nest đếm lại
-- helpful_count từ bảng này mỗi lần vote/bỏ vote (review-vote.service.ts),
-- nên thiếu dòng thì một cú bấm "hữu ích" trên FE đặt lại số seed và đổi
-- thứ tự sort helpful. Người vote: user seed 0005→0012 trừ tác giả, rồi
-- 0001→0004, cuối cùng chính tác giả — chỉ 7001 (12 vote) cần tới, và Nest
-- không cấm tự vote. unique (review_id, user_id). Mã vote 7501–7533, vote
-- ngày 2026-09-21, mili giây = 3 chữ số cuối của mã.
INSERT INTO catalog.review_votes (id, review_id, user_id, created_at)
SELECT ('5b1b0000-0000-7000-8000-00000000' || v.ma)::uuid,
       ('5b1b0000-0000-7000-8000-00000000' || v.review)::uuid,
       ('5b1b0000-0000-7000-8000-0000000000' || v.nguoi)::uuid,
       v.tao_luc::timestamp
FROM (VALUES
  ('7501', '7001', '06', '2026-09-21 10:01:00.501'),
  ('7502', '7001', '07', '2026-09-21 10:02:00.502'),
  ('7503', '7001', '08', '2026-09-21 10:03:00.503'),
  ('7504', '7001', '09', '2026-09-21 10:04:00.504'),
  ('7505', '7001', '10', '2026-09-21 10:05:00.505'),
  ('7506', '7001', '11', '2026-09-21 10:06:00.506'),
  ('7507', '7001', '12', '2026-09-21 10:07:00.507'),
  ('7508', '7001', '01', '2026-09-21 10:08:00.508'),
  ('7509', '7001', '02', '2026-09-21 10:09:00.509'),
  ('7510', '7001', '03', '2026-09-21 10:10:00.510'),
  ('7511', '7001', '04', '2026-09-21 10:11:00.511'),
  ('7512', '7001', '05', '2026-09-21 10:12:00.512'),
  ('7513', '7010', '05', '2026-09-21 10:13:00.513'),
  ('7514', '7010', '07', '2026-09-21 10:14:00.514'),
  ('7515', '7010', '08', '2026-09-21 10:15:00.515'),
  ('7516', '7038', '05', '2026-09-21 10:16:00.516'),
  ('7517', '7038', '06', '2026-09-21 10:17:00.517'),
  ('7518', '7038', '07', '2026-09-21 10:18:00.518'),
  ('7519', '7046', '05', '2026-09-21 10:19:00.519'),
  ('7520', '7046', '06', '2026-09-21 10:20:00.520'),
  ('7521', '7046', '07', '2026-09-21 10:21:00.521'),
  ('7522', '7050', '05', '2026-09-21 10:22:00.522'),
  ('7523', '7050', '07', '2026-09-21 10:23:00.523'),
  ('7524', '7050', '08', '2026-09-21 10:24:00.524'),
  ('7525', '7050', '09', '2026-09-21 10:25:00.525'),
  ('7526', '7050', '10', '2026-09-21 10:26:00.526'),
  ('7527', '7050', '11', '2026-09-21 10:27:00.527'),
  ('7528', '7050', '12', '2026-09-21 10:28:00.528'),
  ('7529', '7054', '05', '2026-09-21 10:29:00.529'),
  ('7530', '7054', '06', '2026-09-21 10:30:00.530'),
  ('7531', '7054', '07', '2026-09-21 10:31:00.531'),
  ('7532', '7101', '05', '2026-09-21 10:32:00.532'),
  ('7533', '7101', '06', '2026-09-21 10:33:00.533')
) AS v (ma, review, nguoi, tao_luc)
ON CONFLICT DO NOTHING;

COMMIT;
