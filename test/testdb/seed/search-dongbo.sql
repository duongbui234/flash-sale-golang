-- test/testdb/seed/search-dongbo.sql — seed nền của replay worker search-sync
-- và search-category-moved (plan SP4a Task 11; spec SP4 §4.5–§4.6). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch các bảng liên quan rồi nạp lại — chỉ
-- dùng trên database thử. Hai worker chỉ ĐỌC catalog.product_view (không FK)
-- và ghi platform.processed_events / platform.outbox_events. Mọi thời điểm
-- cố định để dump và thân ES tất định.
--
--   Sản phẩm lẻ 6000NN (id 01900000-0000-7000-8000-0000006000NN), danh mục
--   c3010 (gốc) > c3011:
--     01 đủ cột: danh mục c3011, path {c3010,c3011}, giá 100/250.5, điểm
--        4.50, flash, slug, mô tả, ảnh, SKU {"Size":[…],"Color":[…]}.
--     02 mọi cột nhận NULL đều NULL, path rỗng.
--     03 có category_id mà path rỗng ⇒ categoryPath = [categoryId].
--     04 deleted 1 ⇒ xoá khỏi ES.  07 deleted 2 ⇒ cũng xoá (deleted !== 0).
--     05 ẩn (status 0) ⇒ vẫn upsert, status INACTIVE.
--     06 avg_rating NaN ⇒ 0; min_price 15 chữ số nguyên (Number làm tròn);
--        SKU có key dạng chỉ số mảng (thứ tự Object.entries của JS), giá trị
--        không phải mảng, phần tử không phải chuỗi.
--     08 SKU là mảng, 09 SKU là chuỗi, 10 SKU là JSON null ⇒ skuAttributes [].
--   Không có view 600099 (id không tồn tại).
--
--   Lô category.moved (lô 200, take 201, sắp created_at DESC, id DESC; hai
--   dòng liên tiếp chung created_at để id phân thứ tự):
--     c3101 (con c3102): 401 dòng 610001–610401; n%3: 0 ⇒ category c3101 path
--        {c3101}, 1 ⇒ category c3102 path {c3101,c3102}, 2 ⇒ category c3101
--        path rỗng; n%7 = 0 ⇒ ẩn (vẫn lấy); n%11 = 0 ⇒ deleted (loại) ⇒ 365
--        dòng: lô 200 rồi lô 165.
--     c3201: 200 dòng còn sống 620001–620200 + 620201 đã xoá ⇒ một lô, không
--        lô sau.
--     c3301: 201 dòng 630001–630201 ⇒ lô 200 rồi lô 1.
--     c3401: 3 dòng 640001–640003 (640002 ẩn).
--     c3501: không dòng nào.
TRUNCATE platform.outbox_events, platform.processed_events, catalog.product_view;
ALTER SEQUENCE platform.outbox_events_id_seq RESTART;

INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, total_stock, sku_count,
  avg_rating, review_count, is_flash_sale, flash_sale_price, flash_sale_stock, slug, description, sold_count, thumbnail_url, sku_attributes, category_path,
  created_at, updated_at, viewed_at) VALUES
 ('01900000-0000-7000-8000-000000600001', 'Áo đủ "cột" ✓', 1, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', '01900000-0000-7000-8000-0000000c3011',
  100.0000, 250.5000, 7, 3, 4.50, 2, true, 50, 7, 'sd-01', 'Mô tả\ndòng 2', 12, 'https://cdn.example/a.jpg',
  '{"Size": ["S", "M"], "Color": ["Đỏ"]}',
  ARRAY['01900000-0000-7000-8000-0000000c3010', '01900000-0000-7000-8000-0000000c3011']::uuid[],
  '2026-03-01 08:09:10.123', '2026-03-02 01:02:03.456', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600002', 'Trống', 1, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', NULL,
  NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, NULL, NULL, 0, NULL, NULL, ARRAY[]::uuid[],
  '2026-03-01 08:00:00', '2026-03-01 08:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600003', 'Path rỗng', 1, 0, '01900000-0000-7000-8000-0000000c0093', 'Shop Phụ', '01900000-0000-7000-8000-0000000c3011',
  5, 5, 1, 1, 3.00, 1, false, NULL, NULL, 'sd-03', '', 0, '', '{}', ARRAY[]::uuid[],
  '2026-03-01 07:00:00', '2026-03-01 07:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600004', 'Đã xoá', 1, 1, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', '01900000-0000-7000-8000-0000000c3011',
  1, 1, 0, 1, NULL, 0, false, NULL, NULL, 'sd-04', NULL, 0, NULL, NULL, ARRAY['01900000-0000-7000-8000-0000000c3011']::uuid[],
  '2026-03-01 06:00:00', '2026-03-01 06:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600005', 'Ẩn', 0, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', '01900000-0000-7000-8000-0000000c3010',
  9.9900, 19.9900, 0, 2, 1.25, 4, false, NULL, NULL, 'sd-05', 'ẩn', 3, 'https://cdn.example/e.jpg', '{"Màu": ["Xanh", "Vàng"]}',
  ARRAY['01900000-0000-7000-8000-0000000c3010']::uuid[],
  '2026-03-01 05:00:00.001', '2026-03-01 05:00:00.999', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600006', 'Số lạ', 1, 0, '01900000-0000-7000-8000-0000000c0093', 'Shop Phụ', '01900000-0000-7000-8000-0000000c3011',
  999999999999999.9999, 0.0001, 1, 1, 'NaN', 2147483647, false, NULL, NULL, 'sd-06', NULL, 2147483647, NULL,
  '{"a": ["x"], "12": ["y"], "b": "không mảng", "1": [1, "z", null, "w", ["q"]], "": ["rỗng"]}',
  ARRAY['01900000-0000-7000-8000-0000000c3011']::uuid[],
  '2026-03-01 04:00:00', '2026-03-01 04:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600007', 'Deleted 2', 1, 2, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', NULL,
  NULL, NULL, 0, 0, NULL, 0, false, NULL, NULL, 'sd-07', NULL, 0, NULL, NULL, ARRAY[]::uuid[],
  '2026-03-01 03:00:00', '2026-03-01 03:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600008', 'SKU mảng', 1, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', NULL,
  2, 3, 0, 0, 0.00, 0, false, NULL, NULL, 'sd-08', NULL, 0, NULL, '["a", "b"]', ARRAY[]::uuid[],
  '2026-03-01 02:00:00', '2026-03-01 02:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600009', 'SKU chuỗi', 1, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', NULL,
  2, 3, 0, 0, 5.00, 0, false, NULL, NULL, 'sd-09', NULL, 0, NULL, '"abc"', ARRAY[]::uuid[],
  '2026-03-01 01:00:00', '2026-03-01 01:00:00', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000600010', 'SKU null', 1, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', NULL,
  2, 3, 0, 0, NULL, 0, false, NULL, NULL, 'sd-10', NULL, 0, NULL, 'null', ARRAY[]::uuid[],
  '2026-03-01 00:00:00', '2026-03-01 00:00:00', '2026-04-01 00:00:00');

-- Lô c3101 / c3102.
INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, total_stock, sku_count,
  avg_rating, review_count, is_flash_sale, slug, description, sold_count, thumbnail_url, sku_attributes, category_path,
  created_at, updated_at, viewed_at)
SELECT ('01900000-0000-7000-8000-000000610' || lpad(n::text, 3, '0'))::uuid, 'A ' || n,
  CASE WHEN n % 7 = 0 THEN 0 ELSE 1 END, CASE WHEN n % 11 = 0 THEN 1 ELSE 0 END,
  '01900000-0000-7000-8000-0000000c0092', 'Shop Xem',
  CASE WHEN n % 3 = 1 THEN '01900000-0000-7000-8000-0000000c3102' ELSE '01900000-0000-7000-8000-0000000c3101' END::uuid,
  n + 0.5, n * 2, n, 1, (n % 5) + 0.25, n % 9, n % 13 = 0,
  CASE WHEN n % 2 = 0 THEN 'sa-' || n END, CASE WHEN n % 4 = 0 THEN 'mô tả ' || n END, n % 17,
  CASE WHEN n % 5 = 0 THEN 'https://cdn.example/a' || n || '.jpg' END,
  CASE WHEN n % 6 = 0 THEN NULL ELSE ('{"k": ["v' || n || '"]}')::jsonb END,
  CASE n % 3
    WHEN 0 THEN ARRAY['01900000-0000-7000-8000-0000000c3101']::uuid[]
    WHEN 1 THEN ARRAY['01900000-0000-7000-8000-0000000c3101', '01900000-0000-7000-8000-0000000c3102']::uuid[]
    ELSE ARRAY[]::uuid[] END,
  TIMESTAMP '2026-02-01 00:00:00' + (n / 2) * INTERVAL '1 minute' + (n / 2) * INTERVAL '7 milliseconds',
  TIMESTAMP '2026-02-02 00:00:00' + n * INTERVAL '1 second', TIMESTAMP '2026-04-01 00:00:00'
FROM generate_series(1, 401) AS n;

-- Lô c3201: 200 dòng còn sống + 1 đã xoá.
INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, total_stock, sku_count,
  review_count, is_flash_sale, sold_count, category_path, created_at, updated_at, viewed_at)
SELECT ('01900000-0000-7000-8000-000000620' || lpad(n::text, 3, '0'))::uuid, 'B ' || n, 1, CASE WHEN n = 201 THEN 1 ELSE 0 END,
  '01900000-0000-7000-8000-0000000c0093', 'Shop Phụ', '01900000-0000-7000-8000-0000000c3201', 0, 0, 0, false, 0,
  ARRAY['01900000-0000-7000-8000-0000000c3201']::uuid[],
  TIMESTAMP '2026-01-15 00:00:00' + n * INTERVAL '1 second', TIMESTAMP '2026-01-15 00:00:00', TIMESTAMP '2026-04-01 00:00:00'
FROM generate_series(1, 201) AS n;

-- Lô c3301: 201 dòng.
INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, total_stock, sku_count,
  review_count, is_flash_sale, sold_count, category_path, created_at, updated_at, viewed_at)
SELECT ('01900000-0000-7000-8000-000000630' || lpad(n::text, 3, '0'))::uuid, 'E ' || n, 1, 0,
  '01900000-0000-7000-8000-0000000c0093', 'Shop Phụ', '01900000-0000-7000-8000-0000000c3301', 0, 0, 0, false, 0,
  ARRAY['01900000-0000-7000-8000-0000000c3301']::uuid[],
  TIMESTAMP '2026-01-10 00:00:00' + n * INTERVAL '1 second', TIMESTAMP '2026-01-10 00:00:00', TIMESTAMP '2026-04-01 00:00:00'
FROM generate_series(1, 201) AS n;

-- Lô c3401: 3 dòng, 640002 ẩn.
INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, total_stock, sku_count,
  avg_rating, review_count, is_flash_sale, slug, sold_count, sku_attributes, category_path, created_at, updated_at, viewed_at) VALUES
 ('01900000-0000-7000-8000-000000640001', 'C 1', 1, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', '01900000-0000-7000-8000-0000000c3401',
  1.5, 2.5, 1, 1, 4.00, 1, false, 'sc-1', 1, '{"x": ["1"]}', ARRAY['01900000-0000-7000-8000-0000000c3401']::uuid[],
  '2026-01-05 00:00:01', '2026-01-05 00:00:01', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000640002', 'C 2', 0, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', '01900000-0000-7000-8000-0000000c3401',
  NULL, NULL, 0, 0, NULL, 0, false, NULL, 0, NULL, ARRAY[]::uuid[],
  '2026-01-05 00:00:02', '2026-01-05 00:00:02', '2026-04-01 00:00:00'),
 ('01900000-0000-7000-8000-000000640003', 'C 3', 1, 0, '01900000-0000-7000-8000-0000000c0092', 'Shop Xem', '01900000-0000-7000-8000-0000000c3011',
  3, 3, 1, 1, 2.00, 1, true, 'sc-3', 2, '{"y": ["2", "3"]}',
  ARRAY['01900000-0000-7000-8000-0000000c3401', '01900000-0000-7000-8000-0000000c3011']::uuid[],
  '2026-01-05 00:00:03', '2026-01-05 00:00:03', '2026-04-01 00:00:00');
