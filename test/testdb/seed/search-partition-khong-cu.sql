-- test/testdb/seed/search-partition-khong-cu.sql — seed bước của replay
-- search-log-partition: không còn partition nào quá 90 ngày — bỏ 2026_05,
-- 2026_06 của nền, chỉ còn 2026_10 và 2026_11 (nhịp tháng 11 không DROP gì).
DROP TABLE search.search_log_2026_05;
DROP TABLE search.search_log_2026_06;
CREATE TABLE search.search_log_2026_10 PARTITION OF search.search_log FOR VALUES FROM ('2026-10-01') TO ('2026-11-01');
CREATE TABLE search.search_log_2026_11 PARTITION OF search.search_log FOR VALUES FROM ('2026-11-01') TO ('2026-12-01');
