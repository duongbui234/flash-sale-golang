-- test/testdb/seed/search-popular.sql — seed nền của replay worker
-- search-popular (plan SP4a Task 12; spec SP4 §4.8, §6.2). Nạp SAU
-- auth-seed.sql. Partition DEFAULT (tạo nếu chưa có) để seed bước chèn được
-- dòng created_at theo NOW() thật của database (cron lọc created_at > NOW() −
-- 7 ngày) — db/schema.sql chỉ có partition 2026_05, 2026_06. Chỉ dùng trên
-- database thử.
CREATE TABLE IF NOT EXISTS search.search_log_zz_mac_dinh PARTITION OF search.search_log DEFAULT;
TRUNCATE search.search_log;
