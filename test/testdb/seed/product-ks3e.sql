-- test/testdb/seed/product-ks3e.sql — sản phẩm của lát 3e (ghi product,
-- docs/superpowers/specs/2026-12-12-sp3e-product-ghi.md). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch các bảng catalog liên quan và outbox rồi
-- nạp lại — chỉ dùng trên database thử. Phiên Redis đi kèm:
-- product-ks3e.redis.json (lastAuthAt cho RequireRecentAuth).
--
--   User: ADMIN …0a01, SELLER …0a02 (shop c0001 active), 049944 (shop c0004
--   active, token role SELLER qua phiên off-seller2), 049945 (shop c0005 bị
--   khoá, phiên off-seller3), 049946 (không shop, phiên off-seller4).
--   Category: 1001, 1002.
--   SP d0001 (shop SELLER): 2 thuộc tính (Màu: Đỏ, Xanh; Size: M), 2 SKU
--     s0001 (Đỏ/M), s0002 (Xanh/M), kho riêng.
--   SP d0002 (shop c0004): 1 thuộc tính, 1 SKU s0003.
--   SP d0003 (shop SELLER) deleted = 1, SKU s0004 status 0.
--   SP d0004 (shop SELLER) không thuộc tính, không SKU.
--   SP d0005 (shop SELLER) deleted = 2.
DELETE FROM platform.outbox_events;
ALTER SEQUENCE platform.outbox_events_id_seq RESTART;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.attribute_values;
DELETE FROM catalog.product_attributes;
DELETE FROM catalog.product_images;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;
DELETE FROM catalog.category_closures;
DELETE FROM catalog.categories;
INSERT INTO catalog.categories (id, name, slug, level, "position", parent_id, is_active, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-000000001001', 'Điện thoại', 'dien-thoai', 0, 0, NULL, true, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-000000001002', 'Áo', 'ao', 0, 1, NULL, true, '2026-01-01 00:00:00', '2026-01-01 00:00:00');
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Seller', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0004', '5b2c0000-0000-7000-8000-000000049944', 'Shop Bốn', NULL, NULL, 1, 0, '2026-01-04 00:00:00', '2026-01-04 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0005', '5b2c0000-0000-7000-8000-000000049945', 'Shop Khoá', NULL, NULL, 2, 0, '2026-01-05 00:00:00', '2026-01-05 00:00:00');
INSERT INTO catalog.products (id, shop_id, category_id, name, description, slug, status, deleted, deleted_at, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', '01900000-0000-7000-8000-000000001001', 'Điện thoại A', '<p>mô tả</p>', 'dien-thoai-a-0000000d0001', 1, 0, NULL, '2026-03-01 00:00:00', '2026-03-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0002', '01900000-0000-7000-8000-0000000c0004', '01900000-0000-7000-8000-000000001002', 'Quần', NULL, 'quan-0000000d0002', 1, 0, NULL, '2026-03-02 00:00:00', '2026-03-02 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0003', '01900000-0000-7000-8000-0000000c0001', NULL, 'Mũ', NULL, 'mu-0000000d0003', 1, 1, '2026-04-01 00:00:00', '2026-03-03 00:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0004', '01900000-0000-7000-8000-0000000c0001', '01900000-0000-7000-8000-000000001001', 'Giày', NULL, 'giay-0000000d0004', 0, 0, NULL, '2026-03-04 00:00:00', '2026-03-04 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0005', '01900000-0000-7000-8000-0000000c0001', NULL, 'Tất', NULL, 'tat-0000000d0005', 1, 2, NULL, '2026-03-05 00:00:00', '2026-03-05 00:00:00');
INSERT INTO catalog.product_attributes (id, product_id, name, "position") VALUES
 ('01900000-0000-7000-8000-0000000a0001', '01900000-0000-7000-8000-0000000d0001', 'Màu', 0),
 ('01900000-0000-7000-8000-0000000a0002', '01900000-0000-7000-8000-0000000d0001', 'Size', 1),
 ('01900000-0000-7000-8000-0000000a0003', '01900000-0000-7000-8000-0000000d0002', 'Size', 0);
INSERT INTO catalog.attribute_values (id, attribute_id, value, "position") VALUES
 ('01900000-0000-7000-8000-0000000b0001', '01900000-0000-7000-8000-0000000a0001', 'Đỏ', 0),
 ('01900000-0000-7000-8000-0000000b0002', '01900000-0000-7000-8000-0000000a0001', 'Xanh', 1),
 ('01900000-0000-7000-8000-0000000b0003', '01900000-0000-7000-8000-0000000a0002', 'M', 0),
 ('01900000-0000-7000-8000-0000000b0004', '01900000-0000-7000-8000-0000000a0003', 'L', 0);
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status) VALUES
 ('01900000-0000-7000-8000-0000000f0001', '01900000-0000-7000-8000-0000000d0001', 'DT-A-DO-M', 1000000.5, 1200000, '{"Màu": "Đỏ", "Size": "M"}', 1),
 ('01900000-0000-7000-8000-0000000f0002', '01900000-0000-7000-8000-0000000d0001', 'DT-A-XANH-M', 990000, 1200000, '{"Màu": "Xanh", "Size": "M"}', 1),
 ('01900000-0000-7000-8000-0000000f0003', '01900000-0000-7000-8000-0000000d0002', 'QUAN-L', 250000, 300000, '{"Size": "L"}', 1),
 ('01900000-0000-7000-8000-0000000f0004', '01900000-0000-7000-8000-0000000d0003', 'MU-1', 50000, 50000, '{}', 0);
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000e0001', '01900000-0000-7000-8000-0000000f0001', 10, 2, '2026-03-01 00:00:00', '2026-03-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000e0002', '01900000-0000-7000-8000-0000000f0002', 5, 0, '2026-03-01 00:00:00', '2026-03-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000e0003', '01900000-0000-7000-8000-0000000f0003', 7, 0, '2026-03-02 00:00:00', '2026-03-02 00:00:00');
