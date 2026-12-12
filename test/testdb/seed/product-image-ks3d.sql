-- test/testdb/seed/product-image-ks3d.sql — sản phẩm và ảnh của lát 3d.1
-- (docs/superpowers/specs/2026-12-12-sp3d-anh-upload.md). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch product_images, products, shops rồi nạp
-- lại — chỉ dùng trên database thử.
--
--   Shop c0001: SELLER (…0a02). Shop c0004: 049944 (người khác).
--   SP d0001 (shop SELLER): ảnh e1 main pos 0, e2 pos 1, e3 pos 1 (khác giờ).
--   SP d0002 (shop người khác): ảnh e4 main.
--   SP d0003 (shop SELLER) deleted = 1, có ảnh e5.  d0005 deleted = 2.
--   SP d0004 (shop SELLER) chưa có ảnh.
DELETE FROM catalog.product_images;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Seller', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0004', '5b2c0000-0000-7000-8000-000000049944', 'Shop Bốn', NULL, NULL, 1, 0, '2026-01-04 00:00:00', '2026-01-04 00:00:00');
INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', 'Áo', 'ao-d0001', 1, 0, '2026-03-01 00:00:00', '2026-03-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0002', '01900000-0000-7000-8000-0000000c0004', 'Quần', 'quan-d0002', 1, 0, '2026-03-02 00:00:00', '2026-03-02 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0003', '01900000-0000-7000-8000-0000000c0001', 'Mũ', 'mu-d0003', 1, 1, '2026-03-03 00:00:00', '2026-03-03 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0004', '01900000-0000-7000-8000-0000000c0001', 'Giày', 'giay-d0004', 0, 0, '2026-03-04 00:00:00', '2026-03-04 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0005', '01900000-0000-7000-8000-0000000c0001', 'Tất', 'tat-d0005', 1, 2, '2026-03-05 00:00:00', '2026-03-05 00:00:00');
INSERT INTO catalog.product_images (id, product_id, url, alt, "position", is_main, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000e0001', '01900000-0000-7000-8000-0000000d0001', 'http://localhost:9000/p/e1.png', 'mặt trước', 0, true, '2026-03-01 01:00:00', '2026-03-01 01:00:00'),
 ('01900000-0000-7000-8000-0000000e0002', '01900000-0000-7000-8000-0000000d0001', 'http://localhost:9000/p/e2.png', NULL, 1, false, '2026-03-01 02:00:00', '2026-03-01 02:00:00'),
 ('01900000-0000-7000-8000-0000000e0003', '01900000-0000-7000-8000-0000000d0001', 'https://cdn.test/e3.jpg', 'sau', 1, false, '2026-03-01 03:00:00', '2026-03-01 03:00:00'),
 ('01900000-0000-7000-8000-0000000e0004', '01900000-0000-7000-8000-0000000d0002', 'http://localhost:9000/p/e4.png', NULL, 0, true, '2026-03-02 01:00:00', '2026-03-02 01:00:00'),
 ('01900000-0000-7000-8000-0000000e0005', '01900000-0000-7000-8000-0000000d0003', 'http://localhost:9000/p/e5.png', NULL, 0, true, '2026-03-03 01:00:00', '2026-03-03 01:00:00');
