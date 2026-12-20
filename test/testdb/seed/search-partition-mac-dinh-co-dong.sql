-- test/testdb/seed/search-partition-mac-dinh-co-dong.sql — seed bước của
-- replay search-log-partition: partition DEFAULT có một dòng thuộc tháng
-- 2026-12 ⇒ CREATE partition tháng đích lỗi 23514 (ràng buộc của DEFAULT bị
-- vi phạm) ⇒ nhịp ném, không DROP.
CREATE TABLE search.search_log_mac_dinh PARTITION OF search.search_log DEFAULT;
INSERT INTO search.search_log (id, query, result_count, created_at) VALUES
 ('5e000000-0000-7000-8000-0000000000d1', 'mac dinh', 1, '2026-12-02 00:00:00');
