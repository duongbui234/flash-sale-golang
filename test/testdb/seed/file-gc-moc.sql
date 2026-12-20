-- test/testdb/seed/file-gc-moc.sql — seed bước của replay file-gc: mốc của ba
-- lượt so với MS = 2026-11-14 03:04:05.678 (created_at < cutoff, nghiêm
-- ngặt). PENDING (1 giờ: cutoff 02:04:05.678): p1 −1 s (xoá), p2 −1 ms
-- (xoá), p3 đúng mốc (giữ), p4 +1 s (giữ), p5 có 2 reference (xoá, reference
-- theo CASCADE), p6 key có dấu cách, '+', chữ Việt (đường dẫn ký SigV4).
-- FAILED (24 giờ: cutoff 2026-11-13 03:04:05.678): f1 −1 s (xoá), f2 đúng mốc
-- (giữ), f3 +1 s (giữ), f4 không có object trên MinIO (DELETE vẫn 204 ⇒ xoá).
-- COMPLETED: c1 ref 0 −1 s (xoá), c2 ref 0 đúng mốc (giữ), c3 ref −1 (≤ 0 ⇒
-- xoá), c4 ref 1 cũ (giữ), c5 ref 0 +1 s (giữ).
INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key, original_name, mime_type, size, ref_count, status, created_at) VALUES
 ('01900000-0000-7000-8000-0000000b0001', 'gc-p1', 'flashsale', '2026/11/14', '2026/11/14/p1.png', 'p1.png', 'image/png', 10, 0, 'PENDING', '2026-11-14 02:04:04.678'),
 ('01900000-0000-7000-8000-0000000b0002', 'gc-p2', 'flashsale', '2026/11/14', '2026/11/14/p2.png', 'p2.png', 'image/png', 10, 0, 'PENDING', '2026-11-14 02:04:05.677'),
 ('01900000-0000-7000-8000-0000000b0003', 'gc-p3', 'flashsale', '2026/11/14', '2026/11/14/p3.png', 'p3.png', 'image/png', 10, 0, 'PENDING', '2026-11-14 02:04:05.678'),
 ('01900000-0000-7000-8000-0000000b0004', 'gc-p4', 'flashsale', '2026/11/14', '2026/11/14/p4.png', 'p4.png', 'image/png', 10, 0, 'PENDING', '2026-11-14 02:04:06.678'),
 ('01900000-0000-7000-8000-0000000b0005', 'gc-p5', 'flashsale', '2026/11/14', '2026/11/14/p5.png', 'p5.png', 'image/png', 10, 0, 'PENDING', '2026-11-14 00:00:00'),
 ('01900000-0000-7000-8000-0000000b0006', 'gc-p6', 'flashsale', '2026/11/14', '2026/11/14/khong ct+ả.png', 'khong ct+ả.png', 'image/png', 10, 0, 'PENDING', '2026-11-14 00:00:01'),
 ('01900000-0000-7000-8000-0000000b0011', 'gc-f1', 'flashsale', '2026/11/13', '2026/11/13/f1.png', 'f1.png', 'image/png', 10, 0, 'FAILED', '2026-11-13 03:04:04.678'),
 ('01900000-0000-7000-8000-0000000b0012', 'gc-f2', 'flashsale', '2026/11/13', '2026/11/13/f2.png', 'f2.png', 'image/png', 10, 0, 'FAILED', '2026-11-13 03:04:05.678'),
 ('01900000-0000-7000-8000-0000000b0013', 'gc-f3', 'flashsale', '2026/11/13', '2026/11/13/f3.png', 'f3.png', 'image/png', 10, 0, 'FAILED', '2026-11-13 03:04:06.678'),
 ('01900000-0000-7000-8000-0000000b0014', 'gc-f4', 'flashsale', '2026/11/01', '2026/11/01/f4.png', 'f4.png', 'image/png', 10, 0, 'FAILED', '2026-11-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000b0021', 'gc-c1', 'flashsale', '2026/11/13', '2026/11/13/c1.png', 'c1.png', 'image/png', 10, 0, 'COMPLETED', '2026-11-13 03:04:04.678'),
 ('01900000-0000-7000-8000-0000000b0022', 'gc-c2', 'flashsale', '2026/11/13', '2026/11/13/c2.png', 'c2.png', 'image/png', 10, 0, 'COMPLETED', '2026-11-13 03:04:05.678'),
 ('01900000-0000-7000-8000-0000000b0023', 'gc-c3', 'flashsale', '2026/11/01', '2026/11/01/c3.png', 'c3.png', 'image/png', 10, -1, 'COMPLETED', '2026-11-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000b0024', 'gc-c4', 'flashsale', '2026/11/01', '2026/11/01/c4.png', 'c4.png', 'image/png', 10, 1, 'COMPLETED', '2026-11-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000b0025', 'gc-c5', 'flashsale', '2026/11/13', '2026/11/13/c5.png', 'c5.png', 'image/png', 10, 0, 'COMPLETED', '2026-11-13 03:04:06.678');
INSERT INTO platform.file_references (id, file_id, entity_type, entity_id, uploaded_by, deleted_by, deleted, created_at, deleted_at) VALUES
 ('01900000-0000-7000-8000-0000000b1001', '01900000-0000-7000-8000-0000000b0005', 1, 'sp-1', '5b2c0000-0000-7000-8000-000000000a02', NULL, 0, '2026-11-14 00:00:00', NULL),
 ('01900000-0000-7000-8000-0000000b1002', '01900000-0000-7000-8000-0000000b0005', 8, 'rv-1', '5b2c0000-0000-7000-8000-000000049941', NULL, 1, '2026-11-14 00:00:00', '2026-11-14 00:30:00'),
 ('01900000-0000-7000-8000-0000000b1003', '01900000-0000-7000-8000-0000000b0024', 1, 'sp-2', '5b2c0000-0000-7000-8000-000000000a02', NULL, 0, '2026-11-01 00:00:00', NULL);
INSERT INTO zz_s3.objects (key, size, content_type)
SELECT object_key, size, mime_type FROM platform.file_objects WHERE checksum <> 'gc-f4';
