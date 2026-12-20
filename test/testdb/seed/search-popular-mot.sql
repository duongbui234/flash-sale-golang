-- test/testdb/seed/search-popular-mot.sql — seed bước của replay
-- search-popular: một dòng search_log một giờ trước (theo NOW() database).
INSERT INTO search.search_log (id, query, result_count, created_at) VALUES
 ('5e100000-0000-7000-8000-000000000001', 'iphone', 3, NOW() - INTERVAL '1 hour');
