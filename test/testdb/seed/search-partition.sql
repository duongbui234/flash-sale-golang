-- test/testdb/seed/search-partition.sql — seed nền của replay worker
-- search-log-partition (plan SP4a Task 12; spec SP4 §4.7, §6.2). Nạp SAU
-- auth-seed.sql, và lại ở đầu MỖI cặp: đưa search.search_log về đúng hai
-- partition của db/schema.sql (2026_05, 2026_06), rỗng — mọi partition khác
-- (do cron tạo hay seed bước dựng) bị DROP. Chỉ dùng trên database thử.
--
-- zz_part.partitions là view danh sách partition con của search.search_log
-- (tên, schema, biên pg_get_expr) — bộ so dump nó như một bảng, nên partition
-- được tạo / xoá và biên của nó đều lộ thành diff.
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT n.nspname, c.relname FROM pg_inherits i
    JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE i.inhparent = 'search.search_log'::regclass
  LOOP
    EXECUTE format('DROP TABLE %I.%I', r.nspname, r.relname);
  END LOOP;
END $$;
CREATE TABLE search.search_log_2026_05 PARTITION OF search.search_log FOR VALUES FROM ('2026-05-01') TO ('2026-06-01');
CREATE TABLE search.search_log_2026_06 PARTITION OF search.search_log FOR VALUES FROM ('2026-06-01') TO ('2026-07-01');
CREATE SCHEMA IF NOT EXISTS zz_part;
CREATE OR REPLACE VIEW zz_part.partitions AS
  SELECT c.relname::text AS ten, n.nspname::text AS schema, pg_get_expr(c.relpartbound, c.oid) AS bien
  FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE i.inhparent = 'search.search_log'::regclass;
