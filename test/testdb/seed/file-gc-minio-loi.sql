-- test/testdb/seed/file-gc-minio-loi.sql — seed bước của replay file-gc:
-- removeObject lỗi theo từng loại (replaydiff.S3Gia): m1 'x-loi-500' (500
-- InternalError ⇒ giữ dòng, minioFailures), m2 'x-loi-404-nosuchkey' (404 có
-- NoSuchKey trong message ⇒ coi như đã xoá, xoá dòng), m3 'x-loi-404-trong'
-- (404 không thân ⇒ message 'Not Found', không khớp ⇒ giữ), m4 bình thường.
INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key, original_name, mime_type, size, ref_count, status, created_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', 'gc-m1', 'flashsale', '2026/11/01', '2026/11/01/m1.png', 'm1.png', 'image/png', 10, 0, 'PENDING', '2026-11-01 00:00:01'),
 ('01900000-0000-7000-8000-0000000c0002', 'gc-m2', 'flashsale', '2026/11/01', '2026/11/01/m2.png', 'm2.png', 'image/png', 10, 0, 'FAILED', '2026-11-01 00:00:02'),
 ('01900000-0000-7000-8000-0000000c0003', 'gc-m3', 'flashsale', '2026/11/01', '2026/11/01/m3.png', 'm3.png', 'image/png', 10, 0, 'COMPLETED', '2026-11-01 00:00:03'),
 ('01900000-0000-7000-8000-0000000c0004', 'gc-m4', 'flashsale', '2026/11/01', '2026/11/01/m4.png', 'm4.png', 'image/png', 10, 0, 'PENDING', '2026-11-01 00:00:04');
INSERT INTO zz_s3.objects (key, size, content_type) VALUES
 ('2026/11/01/m1.png', 10, 'x-loi-500'),
 ('2026/11/01/m2.png', 10, 'x-loi-404-nosuchkey'),
 ('2026/11/01/m3.png', 10, 'x-loi-404-trong'),
 ('2026/11/01/m4.png', 10, 'image/png');
