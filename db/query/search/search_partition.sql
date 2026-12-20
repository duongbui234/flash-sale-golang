-- db/query/search/search_partition.sql
-- Module search (chủ bảng search.search_log, db/ownership.yaml), chủ đề cron
-- search-log-partition (spec SP4 §4.7).

-- name: ListSearchLogPartitions :many
-- dropPartitionsOlderThan (search-log-partition.service.ts:66-74): câu
-- $queryRaw nguyên văn (chỉ thêm tiền tố pg_catalog. cho sqlc nhận ra bảng
-- catalog; pg_catalog luôn đứng đầu search_path nên cùng bảng), không ORDER BY — thứ tự DROP là thứ tự Postgres trả
-- (cùng câu nên cùng plan với Nest). Chỉ lọc tên cha 'search_log' và schema
-- của bảng CON (không lọc schema của cha), như Nest. Con của index
-- partitioned (search_log_2026_05_pkey…) có cha là index, không phải
-- 'search_log', nên không lọt vào.
SELECT child.relname AS partition_name
FROM pg_catalog.pg_inherits
JOIN pg_catalog.pg_class parent ON pg_inherits.inhparent = parent.oid
JOIN pg_catalog.pg_class child  ON pg_inherits.inhrelid  = child.oid
JOIN pg_catalog.pg_namespace ns ON child.relnamespace    = ns.oid
WHERE parent.relname = 'search_log'
  AND ns.nspname     = 'search';
