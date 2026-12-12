-- test/testdb/seed/shop-ks3c.sql — shop và đơn đăng ký seller của lát 3c
-- (docs/superpowers/specs/2026-12-12-sp3c-shop-seller-app.md). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch audit_logs, products, shops,
-- seller_applications, trả role/updated_at của user bị approve về như
-- auth-seed.sql rồi nạp lại — chỉ dùng trên database thử.
--
--   Shop: SELLER (…0a02) Active; 049942 bị ban; 049943 Inactive; 049944 Active.
--   Đơn:  049945 PENDING; 049946 REJECTED; 049947 APPROVED; 049948 PENDING (mới
--         hơn); 049942 PENDING nhưng đã có shop (approve đụng unique owner_id).
--   USER (…049941) chưa có đơn, chưa có shop.
DELETE FROM platform.audit_logs;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;
DELETE FROM iam.seller_applications;
UPDATE iam.users SET role = 'USER', updated_at = '2026-10-05 00:00:00.000'
 WHERE id IN ('5b2c0000-0000-7000-8000-000000049941', '5b2c0000-0000-7000-8000-000000049942',
              '5b2c0000-0000-7000-8000-000000049943', '5b2c0000-0000-7000-8000-000000049944',
              '5b2c0000-0000-7000-8000-000000049945', '5b2c0000-0000-7000-8000-000000049946',
              '5b2c0000-0000-7000-8000-000000049947', '5b2c0000-0000-7000-8000-000000049948');
UPDATE iam.users SET role = 'SELLER', updated_at = '2026-10-05 00:00:00.000'
 WHERE id = '5b2c0000-0000-7000-8000-000000000a02';
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Seller', 'Mô tả <b>cũ</b>', NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0002', '5b2c0000-0000-7000-8000-000000049942', 'Shop Bị Ban', NULL, NULL, -1, 0, '2026-01-02 00:00:00', '2026-01-02 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0003', '5b2c0000-0000-7000-8000-000000049943', 'Shop Nghỉ', 'tạm nghỉ', 'https://anh.test/logo3.png', 0, 0, '2026-01-03 00:00:00', '2026-01-03 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0004', '5b2c0000-0000-7000-8000-000000049944', 'Shop Bốn', NULL, NULL, 1, 0, '2026-01-04 00:00:00', '2026-01-04 00:00:00');
INSERT INTO iam.seller_applications (id, user_id, shop_name, description, tax_code, status, reject_reason, reviewed_by, reviewed_at, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000ca001', '5b2c0000-0000-7000-8000-000000049945', 'Shop Năm', 'đơn chờ', '0101', 'PENDING', NULL, NULL, NULL, '2026-02-01 00:00:00', '2026-02-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000ca002', '5b2c0000-0000-7000-8000-000000049946', 'Shop Sáu', NULL, NULL, 'REJECTED', 'thiếu giấy tờ', '5b2c0000-0000-7000-8000-000000000a01', '2026-02-03 00:00:00', '2026-02-02 00:00:00', '2026-02-03 00:00:00'),
 ('01900000-0000-7000-8000-0000000ca003', '5b2c0000-0000-7000-8000-000000049947', 'Shop Bảy', NULL, NULL, 'APPROVED', NULL, '5b2c0000-0000-7000-8000-000000000a01', '2026-02-04 00:00:00', '2026-02-03 00:00:00', '2026-02-04 00:00:00'),
 ('01900000-0000-7000-8000-0000000ca004', '5b2c0000-0000-7000-8000-000000049948', 'Shop Tám', NULL, NULL, 'PENDING', NULL, NULL, NULL, '2026-02-05 00:00:00', '2026-02-05 00:00:00'),
 ('01900000-0000-7000-8000-0000000ca005', '5b2c0000-0000-7000-8000-000000049942', 'Shop Trùng', NULL, NULL, 'PENDING', NULL, NULL, NULL, '2026-02-04 12:00:00', '2026-02-04 12:00:00');
