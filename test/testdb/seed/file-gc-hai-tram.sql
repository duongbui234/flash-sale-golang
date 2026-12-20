-- test/testdb/seed/file-gc-hai-tram.sql — seed bước của replay file-gc: đúng
-- 200 file PENDING quá hạn (BATCH_LIMIT) — lượt 1 dọn hết.
INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key, original_name, mime_type, size, ref_count, status, created_at)
SELECT ('01900000-0000-7000-8000-' || lpad(to_hex(786432 + g), 12, '0'))::uuid, 'gc-200-' || g, 'flashsale', '2026/11/10',
       '2026/11/10/h' || lpad(g::text, 4, '0') || '.png', 'h.png', 'image/png', 10, 0, 'PENDING', '2026-11-10 00:00:00'::timestamp + make_interval(secs => g)
FROM generate_series(1, 200) AS g;
INSERT INTO zz_s3.objects (key, size, content_type) SELECT object_key, size, mime_type FROM platform.file_objects;
