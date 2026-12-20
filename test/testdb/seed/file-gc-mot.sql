-- test/testdb/seed/file-gc-mot.sql — seed bước của replay file-gc: một file
-- PENDING tạo 2 giờ trước MS, có object trên MinIO giả.
INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key, original_name, mime_type, size, ref_count, status, created_at) VALUES
 ('01900000-0000-7000-8000-0000000a0001', 'gc-mot', 'flashsale', '2026/11/14', '2026/11/14/mot.png', 'mot.png', 'image/png', 10, 0, 'PENDING', '2026-11-14 01:04:05.678');
INSERT INTO zz_s3.objects (key, size, content_type) VALUES ('2026/11/14/mot.png', 10, 'image/png');
