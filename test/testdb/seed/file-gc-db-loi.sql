-- test/testdb/seed/file-gc-db-loi.sql — seed bước của replay file-gc: xoá
-- dòng lỗi SAU khi blob đã xoá. Trigger thử (file-gc.sql bỏ nó ở cặp sau):
-- d1 RAISE (Prisma ném) ⇒ false; d2 BEFORE trả NULL ⇒ DELETE 0 dòng ⇒ Prisma
-- P2025 ⇒ false; d3 xoá bình thường. Cả ba đều có DELETE trên MinIO.
CREATE OR REPLACE FUNCTION zz_s3.chan_xoa() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.checksum = 'gc-d1' THEN RAISE EXCEPTION 'chặn xoá (thử)'; END IF;
  IF OLD.checksum = 'gc-d2' THEN RETURN NULL; END IF;
  RETURN OLD;
END $$;
CREATE TRIGGER zz_chan_xoa BEFORE DELETE ON platform.file_objects FOR EACH ROW EXECUTE FUNCTION zz_s3.chan_xoa();
INSERT INTO platform.file_objects (id, checksum, bucket, folder, object_key, original_name, mime_type, size, ref_count, status, created_at) VALUES
 ('01900000-0000-7000-8000-0000000d0001', 'gc-d1', 'flashsale', '2026/11/01', '2026/11/01/d1.png', 'd1.png', 'image/png', 10, 0, 'PENDING', '2026-11-01 00:00:01'),
 ('01900000-0000-7000-8000-0000000d0002', 'gc-d2', 'flashsale', '2026/11/01', '2026/11/01/d2.png', 'd2.png', 'image/png', 10, 0, 'PENDING', '2026-11-01 00:00:02'),
 ('01900000-0000-7000-8000-0000000d0003', 'gc-d3', 'flashsale', '2026/11/01', '2026/11/01/d3.png', 'd3.png', 'image/png', 10, 0, 'PENDING', '2026-11-01 00:00:03');
INSERT INTO zz_s3.objects (key, size, content_type) SELECT object_key, size, mime_type FROM platform.file_objects;
