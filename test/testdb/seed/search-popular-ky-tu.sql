-- test/testdb/seed/search-popular-ky-tu.sql — seed bước của replay
-- search-popular: query có ký tự mà json.Marshal của Go escape còn
-- JSON.stringify thì không (<, >, &, U+2028, U+2029), nháy kép, gạch chéo
-- ngược, tab, chữ Việt, emoji ngoài BMP — byte của key v1 phải trùng. Số lần khác nhau từng đôi (4, 3, 2,
-- 1) nên thứ tự không phụ thuộc plan.
INSERT INTO search.search_log (id, query, result_count, created_at) VALUES
 ('5e120000-0000-7000-8000-000000000001', '<b>&"thun"</b>', 1, NOW() - INTERVAL '1 hour'),
 ('5e120000-0000-7000-8000-000000000002', '<b>&"thun"</b>', 1, NOW() - INTERVAL '2 hours'),
 ('5e120000-0000-7000-8000-000000000003', '<b>&"thun"</b>', 1, NOW() - INTERVAL '3 hours'),
 ('5e120000-0000-7000-8000-000000000004', E'dong\u2028moi\u2029', 1, NOW() - INTERVAL '1 hour'),
 ('5e120000-0000-7000-8000-000000000005', E'dong\u2028moi\u2029', 1, NOW() - INTERVAL '2 hours'),
 ('5e120000-0000-7000-8000-000000000006', E'gach\\cheo\ttab', 1, NOW() - INTERVAL '1 hour'),
 ('5e120000-0000-7000-8000-000000000007', 'áo thun 🎉 nữ', 1, NOW() - INTERVAL '1 hour'),
 ('5e120000-0000-7000-8000-000000000008', 'áo thun 🎉 nữ', 1, NOW() - INTERVAL '2 hours'),
 ('5e120000-0000-7000-8000-000000000009', 'áo thun 🎉 nữ', 1, NOW() - INTERVAL '3 hours'),
 ('5e120000-0000-7000-8000-000000000010', 'áo thun 🎉 nữ', 1, NOW() - INTERVAL '4 hours');
