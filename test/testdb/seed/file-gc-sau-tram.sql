-- test/testdb/seed/file-gc-sau-tram.sql — seed bước của replay file-gc: 650
-- ứng viên (> 600 = 3 lượt × 200): 250 PENDING, 250 FAILED, 150 COMPLETED
-- ref 0, đều quá hạn ⇒ nhịp dọn 200 + 200 + 150, còn 50 PENDING và 50 FAILED
-- (id lớn nhất của mỗi loại). created_at giảm dần theo id để thứ tự id khác
-- thứ tự thời gian.
INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key, original_name, mime_type, size, ref_count, status, created_at)
SELECT ('01900000-0000-7000-8000-' || lpad(to_hex(851968 + g), 12, '0'))::uuid, 'gc-650-' || g, 'flashsale', '2026/11/01',
       '2026/11/01/s' || lpad(g::text, 4, '0') || '.png', 's.png', 'image/png', 10, 0,
       (CASE WHEN g <= 250 THEN 'PENDING' WHEN g <= 500 THEN 'FAILED' ELSE 'COMPLETED' END)::platform."FileStatus",
       '2026-11-10 00:00:00'::timestamp - make_interval(secs => g)
FROM generate_series(1, 650) AS g;
INSERT INTO zz_s3.objects (key, size, content_type) SELECT object_key, size, mime_type FROM platform.file_objects;
