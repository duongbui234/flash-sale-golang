-- test/testdb/seed/worker-rong.sql — seed rỗng của replay worker SP4a
-- (spec SP4 §6.1; plan SP4a Task 5). Nạp SAU auth-seed.sql. Idempotent: xoá
-- sạch các bảng mà 10 worker SP4a đọc/ghi — chỉ dùng trên database thử. Dữ
-- liệu của từng biến thể nạp bằng seed của bước (BuocWorker.Seed).
TRUNCATE platform.outbox_events, platform.processed_events, platform.idempotency_keys,
  platform.file_references, platform.file_objects, search.search_log;
