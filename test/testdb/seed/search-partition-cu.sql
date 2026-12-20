-- test/testdb/seed/search-partition-cu.sql — seed bước của replay
-- search-log-partition: thêm partition tháng 2026-07 … 2026-12 (mỗi tháng một
-- dòng search_log, id cố định) để mốc 90 ngày cắt giữa chúng; 2026_12 đã có ⇒
-- biến thể "partition tháng kế đã tồn tại" khi nhịp chạy trong tháng 11.
CREATE TABLE search.search_log_2026_07 PARTITION OF search.search_log FOR VALUES FROM ('2026-07-01') TO ('2026-08-01');
CREATE TABLE search.search_log_2026_08 PARTITION OF search.search_log FOR VALUES FROM ('2026-08-01') TO ('2026-09-01');
CREATE TABLE search.search_log_2026_09 PARTITION OF search.search_log FOR VALUES FROM ('2026-09-01') TO ('2026-10-01');
CREATE TABLE search.search_log_2026_10 PARTITION OF search.search_log FOR VALUES FROM ('2026-10-01') TO ('2026-11-01');
CREATE TABLE search.search_log_2026_11 PARTITION OF search.search_log FOR VALUES FROM ('2026-11-01') TO ('2026-12-01');
CREATE TABLE search.search_log_2026_12 PARTITION OF search.search_log FOR VALUES FROM ('2026-12-01') TO ('2027-01-01');
INSERT INTO search.search_log (id, query, result_count, created_at) VALUES
 ('5e000000-0000-7000-8000-000000000005', 'thang 5', 1, '2026-05-15 00:00:00'),
 ('5e000000-0000-7000-8000-000000000006', 'thang 6', 1, '2026-06-15 00:00:00'),
 ('5e000000-0000-7000-8000-000000000007', 'thang 7', 1, '2026-07-15 00:00:00'),
 ('5e000000-0000-7000-8000-000000000008', 'thang 8', 1, '2026-08-31 23:59:59.999'),
 ('5e000000-0000-7000-8000-000000000009', 'thang 9', 1, '2026-09-01 00:00:00'),
 ('5e000000-0000-7000-8000-000000000010', 'thang 10', 1, '2026-10-15 00:00:00'),
 ('5e000000-0000-7000-8000-000000000011', 'thang 11', 1, '2026-11-15 00:00:00'),
 ('5e000000-0000-7000-8000-000000000012', 'thang 12', 1, '2026-12-15 00:00:00');
