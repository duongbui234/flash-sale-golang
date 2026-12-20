-- test/testdb/seed/review-tonghop.sql — seed nền của replay worker
-- review-aggregation (plan SP4a Task 9; spec SP4 §4.3). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch các bảng liên quan rồi nạp lại — chỉ
-- dùng trên database thử. Consumer chỉ đọc/ghi catalog.products (cột rating),
-- platform.outbox_events và platform.processed_events; không có review nào vì
-- không handler nào đọc product_reviews (rebuild chỉ admin gọi).
--
--   Shop c0091 của SELLER …0a02.
--   Sản phẩm 4000NN (id 01900000-0000-7000-8000-0000004000NN):
--     01 rỗng: avg NULL, count 0, phân bố mặc định
--     02 avg 4.00, count 7, {3:1,4:5,5:1}: thêm 5 ⇒ 33/8 = 4.125 (toFixed hoà ⇒ 4.13)
--     03 avg 4.67, count 3, {4:1,5:2}: thêm 5 ⇒ 4.7525 (payload số lẻ dài)
--     04 avg 1.00, count 1, {1:1}: bỏ 1 ⇒ count 0, avg NULL
--     05 avg 9.99, count 4, phân bố lạ {"1":"2","3":null,"5":1.5,"x":9}
--     06 phân bố jsonb null, avg NULL, count 0
--     07 phân bố là mảng [10,11,12,13,14,15], avg 2.00, count 2
--     08 avg 9.99, count 1: thêm 9 ⇒ 9.495; thêm 50 ⇒ tràn numeric(3,2)
--     09 đã xoá mềm (deleted 1, deleted_at), avg 3.00, count 2, {3:2}
--     10 avg 3.00 nhưng count 0 (lệch): edit ⇒ applyEdit thoát vì count <= 0
--     11 avg 1.00, count 2, {1:2}: bỏ 5 ⇒ (2−5)/1 = −3.00
--     12 phân bố là chuỗi jsonb "abc", avg 5.00, count 1
--   Không có sản phẩm 01900000-0000-7000-8000-000000409999 (id không tồn tại).
TRUNCATE platform.outbox_events, platform.processed_events, platform.idempotency_keys,
  platform.file_references, platform.file_objects, search.search_log;
ALTER SEQUENCE platform.outbox_events_id_seq RESTART;
DELETE FROM catalog.review_votes;
DELETE FROM catalog.review_reports;
DELETE FROM catalog.product_reviews;
DELETE FROM trading.refund_requests;
DELETE FROM trading.order_items;
DELETE FROM trading.orders;
DELETE FROM catalog.product_images;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0091', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Tổng Hợp', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00');
INSERT INTO catalog.products (id, shop_id, name, slug, created_at, updated_at, deleted, deleted_at,
  avg_rating, review_count, star_distribution, rating_updated_at) VALUES
 ('01900000-0000-7000-8000-000000400001', '01900000-0000-7000-8000-0000000c0091', 'SP rỗng', 'sp-01', '2026-02-01 00:00:00', '2026-02-01 00:00:00', 0, NULL,
  NULL, 0, '{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0}', NULL),
 ('01900000-0000-7000-8000-000000400002', '01900000-0000-7000-8000-0000000c0091', 'SP bảy', 'sp-02', '2026-02-02 00:00:00', '2026-02-02 00:00:00', 0, NULL,
  4.00, 7, '{"1": 0, "2": 0, "3": 1, "4": 5, "5": 1}', '2026-10-01 00:00:00'),
 ('01900000-0000-7000-8000-000000400003', '01900000-0000-7000-8000-0000000c0091', 'SP ba', 'sp-03', '2026-02-03 00:00:00', '2026-02-03 00:00:00', 0, NULL,
  4.67, 3, '{"1": 0, "2": 0, "3": 0, "4": 1, "5": 2}', '2026-10-02 00:00:00'),
 ('01900000-0000-7000-8000-000000400004', '01900000-0000-7000-8000-0000000c0091', 'SP một', 'sp-04', '2026-02-04 00:00:00', '2026-02-04 00:00:00', 0, NULL,
  1.00, 1, '{"1": 1, "2": 0, "3": 0, "4": 0, "5": 0}', '2026-10-03 00:00:00'),
 ('01900000-0000-7000-8000-000000400005', '01900000-0000-7000-8000-0000000c0091', 'SP phân bố lạ', 'sp-05', '2026-02-05 00:00:00', '2026-02-05 00:00:00', 0, NULL,
  9.99, 4, '{"1": "2", "3": null, "5": 1.5, "x": 9}', '2026-10-04 00:00:00'),
 ('01900000-0000-7000-8000-000000400006', '01900000-0000-7000-8000-0000000c0091', 'SP phân bố null', 'sp-06', '2026-02-06 00:00:00', '2026-02-06 00:00:00', 0, NULL,
  NULL, 0, 'null', NULL),
 ('01900000-0000-7000-8000-000000400007', '01900000-0000-7000-8000-0000000c0091', 'SP phân bố mảng', 'sp-07', '2026-02-07 00:00:00', '2026-02-07 00:00:00', 0, NULL,
  2.00, 2, '[10, 11, 12, 13, 14, 15]', '2026-10-05 00:00:00'),
 ('01900000-0000-7000-8000-000000400008', '01900000-0000-7000-8000-0000000c0091', 'SP sát trần', 'sp-08', '2026-02-08 00:00:00', '2026-02-08 00:00:00', 0, NULL,
  9.99, 1, '{"1": 0, "2": 0, "3": 0, "4": 0, "5": 1}', '2026-10-06 00:00:00'),
 ('01900000-0000-7000-8000-000000400009', '01900000-0000-7000-8000-0000000c0091', 'SP đã xoá', 'sp-09', '2026-02-09 00:00:00', '2026-02-09 00:00:00', 1, '2026-09-01 00:00:00',
  3.00, 2, '{"1": 0, "2": 0, "3": 2, "4": 0, "5": 0}', '2026-10-07 00:00:00'),
 ('01900000-0000-7000-8000-000000400010', '01900000-0000-7000-8000-0000000c0091', 'SP lệch', 'sp-10', '2026-02-10 00:00:00', '2026-02-10 00:00:00', 0, NULL,
  3.00, 0, '{"1": 0, "2": 0, "3": 1, "4": 0, "5": 0}', '2026-10-08 00:00:00'),
 ('01900000-0000-7000-8000-000000400011', '01900000-0000-7000-8000-0000000c0091', 'SP âm', 'sp-11', '2026-02-11 00:00:00', '2026-02-11 00:00:00', 0, NULL,
  1.00, 2, '{"1": 2, "2": 0, "3": 0, "4": 0, "5": 0}', '2026-10-09 00:00:00'),
 ('01900000-0000-7000-8000-000000400012', '01900000-0000-7000-8000-0000000c0091', 'SP phân bố chuỗi', 'sp-12', '2026-02-12 00:00:00', '2026-02-12 00:00:00', 0, NULL,
  5.00, 1, '"abc"', '2026-10-10 00:00:00');
