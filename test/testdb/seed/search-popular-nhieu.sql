-- test/testdb/seed/search-popular-nhieu.sql — seed bước của replay
-- search-popular: 30 truy vấn, truy vấn thứ k có k dòng (tổng 465) trong 7
-- ngày ⇒ LIMIT 20 cắt giữa k = 11 và k = 10; số lần khác nhau từng đôi nên
-- tập top 20 không phụ thuộc plan (NB-018 chỉ ở biên có hoà).
INSERT INTO search.search_log (id, query, result_count, created_at)
SELECT ('5e110000-0000-7000-8000-' || lpad(to_hex(k * 100 + j), 12, '0'))::uuid,
       'truy van ' || k, k, NOW() - make_interval(mins => k * 7 + j)
FROM generate_series(1, 30) AS k, generate_series(1, 30) AS j
WHERE j <= k;
