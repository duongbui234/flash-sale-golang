-- test/testdb/seed/search-popular-moc.sql — seed bước của replay
-- search-popular: mốc 7 ngày ± 1 s (created_at > NOW() − 7 ngày, NOW() của
-- database lúc nạp; câu chạy trong vài ms sau), result_count 0 bị loại, nhóm
-- theo query nguyên văn (iphone, Iphone, ' iphone' là ba nhóm — NB-020).
INSERT INTO search.search_log (id, query, result_count, created_at) VALUES
 ('5e100000-0000-7000-8000-000000000101', 'trong-moc', 1, NOW() - INTERVAL '7 days' + INTERVAL '1 second'),
 ('5e100000-0000-7000-8000-000000000102', 'trong-moc', 1, NOW() - INTERVAL '1 day'),
 ('5e100000-0000-7000-8000-000000000103', 'ngoai-moc', 1, NOW() - INTERVAL '7 days' - INTERVAL '1 second'),
 ('5e100000-0000-7000-8000-000000000104', 'ngoai-moc', 1, NOW() - INTERVAL '30 days'),
 ('5e100000-0000-7000-8000-000000000105', 'ngoai-moc', 1, NOW() - INTERVAL '8 days'),
 ('5e100000-0000-7000-8000-000000000106', 'khong-ket-qua', 0, NOW() - INTERVAL '1 hour'),
 ('5e100000-0000-7000-8000-000000000107', 'khong-ket-qua', 0, NOW() - INTERVAL '2 hours'),
 ('5e100000-0000-7000-8000-000000000108', 'khong-ket-qua', 2, NOW() - INTERVAL '3 hours'),
 ('5e100000-0000-7000-8000-000000000109', 'iphone', 5, NOW() - INTERVAL '1 hour'),
 ('5e100000-0000-7000-8000-000000000110', 'iphone', 5, NOW() - INTERVAL '2 hours'),
 ('5e100000-0000-7000-8000-000000000111', 'iphone', 5, NOW() - INTERVAL '3 hours'),
 ('5e100000-0000-7000-8000-000000000112', 'iphone', 5, NOW() - INTERVAL '4 hours'),
 ('5e100000-0000-7000-8000-000000000113', 'Iphone', 5, NOW() - INTERVAL '1 hour'),
 ('5e100000-0000-7000-8000-000000000114', ' iphone', 5, NOW() - INTERVAL '1 hour'),
 ('5e100000-0000-7000-8000-000000000115', ' iphone', 5, NOW() - INTERVAL '2 hours'),
 ('5e100000-0000-7000-8000-000000000116', ' iphone', 5, NOW() - INTERVAL '3 hours');
