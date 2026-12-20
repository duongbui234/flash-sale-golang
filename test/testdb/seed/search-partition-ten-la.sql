-- test/testdb/seed/search-partition-ten-la.sql — seed bước của replay
-- search-log-partition: partition tên lạ. Không khớp
-- ^search_log_(\d{4})_(\d{2})$ (không bao giờ DROP dù cũ): search_log_2020_1,
-- search_log_2020_01_x, x_search_log_2020_02, search_log_mac_dinh (DEFAULT,
-- rỗng). Khớp mẫu nhưng số tháng tràn / năm hai chữ số (Date.UTC chuẩn hoá):
-- search_log_2026_00 (cuối = 2026-01-01 ⇒ DROP), search_log_2026_13 (cuối =
-- 2027-02-01 ⇒ giữ), search_log_0099_12 (năm 99 ⇒ 1999, cuối 2000-01-01 ⇒
-- DROP). Biên của chúng đặt ở những năm không chồng nhau.
CREATE TABLE search.search_log_2020_1 PARTITION OF search.search_log FOR VALUES FROM ('2020-01-01') TO ('2020-02-01');
CREATE TABLE search.search_log_2020_01_x PARTITION OF search.search_log FOR VALUES FROM ('2020-02-01') TO ('2020-03-01');
CREATE TABLE search.x_search_log_2020_02 PARTITION OF search.search_log FOR VALUES FROM ('2020-03-01') TO ('2020-04-01');
CREATE TABLE search.search_log_2026_00 PARTITION OF search.search_log FOR VALUES FROM ('2010-01-01') TO ('2010-02-01');
CREATE TABLE search.search_log_2026_13 PARTITION OF search.search_log FOR VALUES FROM ('2011-01-01') TO ('2011-02-01');
CREATE TABLE search.search_log_0099_12 PARTITION OF search.search_log FOR VALUES FROM ('2012-01-01') TO ('2012-02-01');
CREATE TABLE search.search_log_mac_dinh PARTITION OF search.search_log DEFAULT;
