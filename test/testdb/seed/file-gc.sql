-- test/testdb/seed/file-gc.sql — seed nền của replay worker file-gc (plan
-- SP4a Task 12; spec SP4 §4.9, §6.2). Nạp SAU auth-seed.sql. Idempotent: bỏ
-- trigger thử của seed bước, xoá sạch file_references, file_objects và
-- object của MinIO giả (zz_s3.objects, replaydiff.S3Gia) — chỉ dùng trên
-- database thử. Dữ liệu của từng biến thể nạp bằng seed bước. Mọi created_at
-- là hằng tính theo đồng hồ app mặc định MS = 2026-11-14 03:04:05.678 UTC
-- (cron so với Date.now() − 1 giờ / 24 giờ của app, không với NOW()).
DROP TRIGGER IF EXISTS zz_chan_xoa ON platform.file_objects;
DELETE FROM platform.file_references;
DELETE FROM platform.file_objects;
CREATE SCHEMA IF NOT EXISTS zz_s3;
CREATE TABLE IF NOT EXISTS zz_s3.objects (key text PRIMARY KEY, size bigint NOT NULL, content_type text);
DELETE FROM zz_s3.objects;
