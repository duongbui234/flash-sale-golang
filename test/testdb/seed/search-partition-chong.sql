-- test/testdb/seed/search-partition-chong.sql — seed bước của replay
-- search-log-partition: partition tên khác (search_log_chong) phủ một phần
-- tháng 2026-12 ⇒ CREATE của tháng đích lỗi 42P17 ⇒ nhịp ném, KHÔNG chạy
-- bước DROP (2026_05, 2026_06 còn nguyên).
CREATE TABLE search.search_log_chong PARTITION OF search.search_log FOR VALUES FROM ('2026-12-15') TO ('2027-01-15');
