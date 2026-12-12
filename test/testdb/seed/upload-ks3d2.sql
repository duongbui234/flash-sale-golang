-- test/testdb/seed/upload-ks3d2.sql — file và shop của lát 3d.2 (upload, logo
-- shop; docs/superpowers/specs/2026-12-12-sp3d-anh-upload.md). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch audit_logs, file_references,
-- file_objects, products, shops và object của MinIO giả rồi nạp lại — chỉ
-- dùng trên database thử.
--
-- zz_s3.objects là "MinIO" của replaydiff (replaydiff.S3Gia đọc/ghi): object
-- có trên storage, cỡ và Content-Type; 'x-loi-500' ⇒ S3 giả trả 500.
--
--   Shop c0001: SELLER, active, chưa logo. Shop c0002: ADMIN, bị ban.
--   USER (…049941) không có shop.
--   File (bucket flashsale):
--     f01 COMPLETED ck-xong  (r01 sống, r06 đã xoá)        f02 PENDING ck-cho   (S3 khớp)
--     f03 PENDING ck-lech-co (S3 cỡ khác)                   f04 PENDING ck-lech-mime (S3 image/jpeg)
--     f05 PENDING ck-khong-ct (S3 không Content-Type)      f06 PENDING ck-chua-len (không có trên S3)
--     f07 FAILED  ck-hong                                   f08 PENDING ck-video (mp4 4 MB, S3 khớp)
--     f09 PENDING ck-loi-s3 (S3 500)                        f10 PENDING ck-to (png 3 MB, S3 khớp)
--     f11 COMPLETED ck-xong2 ref 1 (r02)                    f12 COMPLETED ck-xong3 ref 2 (r03, r04, r07 deleted=2)
--     f13 COMPLETED ck-xong-loi ref 1 (r05; S3 500)         f14 PENDING ck-logo (webp 50 000, S3 khớp)
--     f15 PENDING ck-logo-to (png 1,5 MB, S3 khớp)
--   S3 còn có object cho key tất định đầu tiên của ngày 2026/11/14 (UUID
--   0a000000-…-000000000001) đuôi png và mp4, để chuỗi ký → xác nhận chạy hết.
DELETE FROM platform.audit_logs;
DELETE FROM platform.file_references;
DELETE FROM platform.file_objects;
DELETE FROM catalog.product_images;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;
CREATE SCHEMA IF NOT EXISTS zz_s3;
CREATE TABLE IF NOT EXISTS zz_s3.objects (key text PRIMARY KEY, size bigint NOT NULL, content_type text);
DELETE FROM zz_s3.objects;
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Seller', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0002', '5b2c0000-0000-7000-8000-000000000a01', 'Shop Admin Bị Ban', NULL, 'https://anh.test/cu.png', -1, 0, '2026-01-02 00:00:00', '2026-01-02 00:00:00');
INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key, original_name, mime_type, size, ref_count, status, created_at) VALUES
 ('01900000-0000-7000-8000-0000000f0001', 'ck-xong', 'flashsale', '2026/11/01', '2026/11/01/xong.png', 'xong.png', 'image/png', 1000, 1, 'COMPLETED', '2026-11-01 00:00:01'),
 ('01900000-0000-7000-8000-0000000f0002', 'ck-cho', 'flashsale', '2026/11/01', '2026/11/01/cho.png', 'cho.png', 'image/png', 2048, 0, 'PENDING', '2026-11-01 00:00:02'),
 ('01900000-0000-7000-8000-0000000f0003', 'ck-lech-co', 'flashsale', '2026/11/01', '2026/11/01/lech-co.png', 'lech-co.png', 'image/png', 2048, 0, 'PENDING', '2026-11-01 00:00:03'),
 ('01900000-0000-7000-8000-0000000f0004', 'ck-lech-mime', 'flashsale', '2026/11/01', '2026/11/01/lech-mime.png', 'lech-mime.png', 'image/png', 500, 0, 'PENDING', '2026-11-01 00:00:04'),
 ('01900000-0000-7000-8000-0000000f0005', 'ck-khong-ct', 'flashsale', '2026/11/01', '2026/11/01/khong ct+ả.png', 'khong ct+ả.png', 'image/png', 300, 0, 'PENDING', '2026-11-01 00:00:05'),
 ('01900000-0000-7000-8000-0000000f0006', 'ck-chua-len', 'flashsale', '2026/11/01', '2026/11/01/chua-len.png', 'chua-len.png', 'image/png', 300, 0, 'PENDING', '2026-11-01 00:00:06'),
 ('01900000-0000-7000-8000-0000000f0007', 'ck-hong', 'flashsale', '2026/11/01', '2026/11/01/hong.png', 'hong.png', 'image/png', 300, 0, 'FAILED', '2026-11-01 00:00:07'),
 ('01900000-0000-7000-8000-0000000f0008', 'ck-video', 'flashsale', '2026/11/01', '2026/11/01/v.mp4', 'v.mp4', 'video/mp4', 4194304, 0, 'PENDING', '2026-11-01 00:00:08'),
 ('01900000-0000-7000-8000-0000000f0009', 'ck-loi-s3', 'flashsale', '2026/11/01', '2026/11/01/loi.png', 'loi.png', 'image/png', 300, 0, 'PENDING', '2026-11-01 00:00:09'),
 ('01900000-0000-7000-8000-0000000f0010', 'ck-to', 'flashsale', '2026/11/01', '2026/11/01/to.png', 'to.png', 'image/png', 3145728, 0, 'PENDING', '2026-11-01 00:00:10'),
 ('01900000-0000-7000-8000-0000000f0011', 'ck-xong2', 'flashsale', '2026/11/01', '2026/11/01/xong2.png', 'xong2.png', 'image/png', 1000, 1, 'COMPLETED', '2026-11-01 00:00:11'),
 ('01900000-0000-7000-8000-0000000f0012', 'ck-xong3', 'flashsale', '2026/11/01', '2026/11/01/xong3.png', 'xong3.png', 'image/png', 1000, 2, 'COMPLETED', '2026-11-01 00:00:12'),
 ('01900000-0000-7000-8000-0000000f0013', 'ck-xong-loi', 'flashsale', '2026/11/01', '2026/11/01/xong-loi.png', 'xong-loi.png', 'image/png', 1000, 1, 'COMPLETED', '2026-11-01 00:00:13'),
 ('01900000-0000-7000-8000-0000000f0014', 'ck-logo', 'flashsale', '2026/11/01', '2026/11/01/logo.webp', 'logo.webp', 'image/webp', 50000, 0, 'PENDING', '2026-11-01 00:00:14'),
 ('01900000-0000-7000-8000-0000000f0015', 'ck-logo-to', 'flashsale', '2026/11/01', '2026/11/01/logo-to.png', 'logo-to.png', 'image/png', 1500000, 0, 'PENDING', '2026-11-01 00:00:15');
INSERT INTO platform.file_references (id, file_id, entity_type, entity_id, uploaded_by, deleted_by, deleted, created_at, deleted_at) VALUES
 ('01900000-0000-7000-8000-0000000f1001', '01900000-0000-7000-8000-0000000f0001', 1, 'sp-1', '5b2c0000-0000-7000-8000-000000000a02', NULL, 0, '2026-11-02 00:00:01', NULL),
 ('01900000-0000-7000-8000-0000000f1002', '01900000-0000-7000-8000-0000000f0011', 1, 'sp-2', '5b2c0000-0000-7000-8000-000000000a02', NULL, 0, '2026-11-02 00:00:02', NULL),
 ('01900000-0000-7000-8000-0000000f1003', '01900000-0000-7000-8000-0000000f0012', 1, 'sp-3', '5b2c0000-0000-7000-8000-000000000a02', NULL, 0, '2026-11-02 00:00:03', NULL),
 ('01900000-0000-7000-8000-0000000f1004', '01900000-0000-7000-8000-0000000f0012', 8, 'rv-4', '5b2c0000-0000-7000-8000-000000049941', NULL, 0, '2026-11-02 00:00:04', NULL),
 ('01900000-0000-7000-8000-0000000f1005', '01900000-0000-7000-8000-0000000f0013', 1, 'sp-5', '5b2c0000-0000-7000-8000-000000000a02', NULL, 0, '2026-11-02 00:00:05', NULL),
 ('01900000-0000-7000-8000-0000000f1006', '01900000-0000-7000-8000-0000000f0001', 1, 'sp-6', '5b2c0000-0000-7000-8000-000000000a02', '5b2c0000-0000-7000-8000-000000000a02', 1, '2026-11-02 00:00:06', '2026-11-03 00:00:06'),
 ('01900000-0000-7000-8000-0000000f1007', '01900000-0000-7000-8000-0000000f0012', 1, 'sp-7', '5b2c0000-0000-7000-8000-000000000a02', NULL, 2, '2026-11-02 00:00:07', NULL);
INSERT INTO zz_s3.objects (key, size, content_type) VALUES
 ('2026/11/01/xong.png', 1000, 'image/png'),
 ('2026/11/01/cho.png', 2048, 'image/png'),
 ('2026/11/01/lech-co.png', 999, 'image/png'),
 ('2026/11/01/lech-mime.png', 500, 'image/jpeg'),
 ('2026/11/01/khong ct+ả.png', 300, NULL),
 ('2026/11/01/hong.png', 300, 'image/png'),
 ('2026/11/01/v.mp4', 4194304, 'video/mp4'),
 ('2026/11/01/loi.png', 300, 'x-loi-500'),
 ('2026/11/01/to.png', 3145728, 'image/png'),
 ('2026/11/01/xong2.png', 1000, 'image/png'),
 ('2026/11/01/xong3.png', 1000, 'image/png'),
 ('2026/11/01/xong-loi.png', 1000, 'x-loi-500'),
 ('2026/11/01/logo.webp', 50000, 'image/webp'),
 ('2026/11/01/logo-to.png', 1500000, 'image/png'),
 ('2026/11/14/0a000000-0000-4000-8000-000000000001.png', 1234, 'image/png'),
 ('2026/11/14/0a000000-0000-4000-8000-000000000001.mp4', 777777, 'video/mp4'),
 ('2026/11/14/0a000000-0000-4000-8000-000000000001.webp', 4321, 'image/webp');
