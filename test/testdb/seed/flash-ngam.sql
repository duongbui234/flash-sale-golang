-- test/testdb/seed/flash-ngam.sql — việc chạy ngầm của flash sale, SP5 lát 2
-- (docs/superpowers/plans/2026-12-26-sp5-lat2-chay-ngam.md, Task 2–3). Nạp SAU
-- auth-seed.sql, chỉ dùng trên database thử. Khoá Redis: flash-ngam.redis.json.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC.
--
--   Shop c0001; sản phẩm d0001 (SKU 1–4), d0002 (SKU 5–8). Mỗi SKU: tồn 100, giữ 20.
--   Chiến dịch (6000N): 1 ACTIVE, 2 SCHEDULED, 3 PRE_WARMING, 4 DRAFT, 5 ENDED,
--     6 CANCELLED, 7 ACTIVE không item, 8 ACTIVE mà bộ đếm lệch với đơn thật,
--     9 SCHEDULED không item.
--   Mỗi item cấp 10 suất; ngân sách ban đầu mỗi SKU 100.
--   Đơn (a00NN): 1 thường 3 SKU; 2 flash của c1, 2 suất; 3 như 2 nhưng user_id NULL;
--     4 flash của c5; 5 flash của c3; 6 flash trỏ chiến dịch không có; 7 sku_info NULL,
--     mảng, chuỗi, thiếu campaignId, campaignId là số; 8 campaignId rác; 9 thường và
--     flash trong một đơn. Các đơn này đều đã CANCELLED.
--     20–23 là đơn còn sống của c1 và c8; 24 của c8 đã huỷ nhưng chưa trả suất.
TRUNCATE platform.outbox_events, platform.processed_events, catalog.inventory_ledger, trading.order_items, trading.orders,
  marketing.flash_sale_items, marketing.flash_sale_campaigns CASCADE;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;

INSERT INTO catalog.shops (id, owner_id, name, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Một', 1, 0, '2026-01-01', '2026-01-01');
INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', 'Áo', 'ao', 1, 0, '2026-03-01', '2026-03-01'),
 ('01900000-0000-7000-8000-0000000d0002', '01900000-0000-7000-8000-0000000c0001', 'Quần', 'quan', 1, 0, '2026-03-01', '2026-03-01');
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status)
SELECT ('01900000-0000-7000-8000-0000000f000' || n)::uuid, ('01900000-0000-7000-8000-0000000d000' || CASE WHEN n <= 4 THEN 1 ELSE 2 END)::uuid,
       'S' || n, 100000, 120000, '{}', 1 FROM generate_series(1, 8) n;
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e000' || n)::uuid, ('01900000-0000-7000-8000-0000000f000' || n)::uuid, 100, 20, true, 100, '2026-03-01', '2026-03-01'
FROM generate_series(1, 8) n;

INSERT INTO marketing.flash_sale_campaigns (id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-000000060001', 'Đang <b>"bán"</b>', 'c1', '2026-11-14 03:00:00.123', '2026-11-14 05:00', 'ACTIVE', 2, 3, 1000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060002', 'Hẹn', 'c2', '2026-11-14 03:09:05.678', '2026-11-14 05:00', 'SCHEDULED', 1, 50, 5000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060003', 'Đã nạp', 'c3', '2026-11-14 03:04:05.678', '2026-11-14 05:00:00.001', 'PRE_WARMING', 1, 50, 5000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060004', 'Nháp', 'c4', '2026-11-14 03:00', '2026-11-14 05:00', 'DRAFT', 1, 50, 5000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060005', 'Xong', 'c5', '2026-11-14 01:00', '2026-11-14 03:00', 'ENDED', 1, 50, 5000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060006', 'Huỷ', 'c6', '2026-11-14 03:00', '2026-11-14 05:00', 'CANCELLED', 1, 50, 5000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060007', 'Rỗng', 'c7', '2026-11-14 03:00', '2026-11-14 05:00', 'ACTIVE', 1, 50, 5000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060008', 'Lệch', 'c8', '2026-11-14 03:00', '2026-11-14 05:00', 'ACTIVE', 1, 50, 5000, '2026-11-01', '2026-11-01'),
 ('01900000-0000-7000-8000-000000060009', 'Hẹn rỗng', 'c9', '2026-11-14 03:09', '2026-11-14 05:00', 'SCHEDULED', 1, 50, 5000, '2026-11-01', '2026-11-01');
-- Item (7CSS: chiến dịch C, SKU S), chèn không theo thứ tự.
INSERT INTO marketing.flash_sale_items (id, campaign_id, sku_id, flash_sale_price, allocated_stock, sold_count, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-00000007' || c || '00' || s)::uuid, ('01900000-0000-7000-8000-00000006000' || c)::uuid, ('01900000-0000-7000-8000-0000000f000' || s)::uuid,
       gia, 10, ban, '2026-11-01', '2026-11-01'
FROM (VALUES (1, 5, 90000.5, 0), (1, 1, 1, 4), (1, 2, 0.0001, 0), (2, 3, 90000.5, 0), (2, 1, 70000, 0), (3, 2, 999999999999999, 0), (3, 6, 5, 0),
             (4, 4, 1, 0), (5, 1, 1, 2), (5, 7, 1, 0), (6, 4, 1, 0), (8, 3, 1, 6), (8, 7, 1, 1), (8, 8, 1, 3)) AS v(c, s, gia, ban);
-- Mỗi item của chiến dịch chưa xong đang giữ phần chưa bán; của c5 đã trả phần thừa.
UPDATE catalog.inventories i SET flash_sale_stock = 100 - x.cap, flash_sale_reserved = x.giu, flash_sale_sold = x.ban
FROM (SELECT t.sku_id, sum(CASE c.status WHEN 'ENDED' THEN t.sold_count WHEN 'CANCELLED' THEN 0 ELSE 10 END)::int AS cap,
             sum(CASE WHEN c.status IN ('ENDED', 'CANCELLED') THEN 0 ELSE 10 - t.sold_count END)::int AS giu, sum(t.sold_count)::int AS ban
      FROM marketing.flash_sale_items t JOIN marketing.flash_sale_campaigns c ON c.id = t.campaign_id GROUP BY t.sku_id) x
WHERE x.sku_id = i.sku_id;

INSERT INTO trading.orders (id, order_number, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000a000' || lpad(n::text, 2, '0'))::uuid, 'D' || n, CASE WHEN n = 3 THEN NULL ELSE '5b2c0000-0000-7000-8000-000000049941'::uuid END,
       '01900000-0000-7000-8000-0000000c0001', 'Shop Một', 1, 1, '{}',
       (CASE WHEN n BETWEEN 20 AND 23 THEN 'PENDING' ELSE 'CANCELLED' END)::trading."OrderStatus", '2026-11-14 03:01', '2026-11-14 03:01'
FROM (SELECT generate_series(1, 9) UNION SELECT generate_series(20, 24)) AS v(n);
INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-00000000b' || lpad(d::text, 2, '0') || k)::uuid, ('01900000-0000-7000-8000-000000a000' || lpad(d::text, 2, '0'))::uuid,
       ('01900000-0000-7000-8000-0000000f000' || s)::uuid, tt::jsonb, 1, sl
FROM (VALUES
 (1, 1, 8, 3, '{"name":"Quần"}'), (1, 2, 1, 1, '{"name":"Áo"}'), (1, 3, 4, 2, '{}'),
 (2, 1, 1, 2, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060001"}'),
 (3, 1, 1, 1, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060001"}'),
 (4, 1, 1, 1, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060005"}'),
 (5, 1, 2, 1, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060003"}'),
 (6, 1, 1, 1, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-0000000fffff"}'),
 (7, 1, 1, 1, NULL), (7, 2, 2, 1, '["flash-sale"]'), (7, 3, 3, 1, '"flash-sale"'), (7, 4, 4, 1, '{"source":"flash-sale"}'),
 (7, 5, 5, 1, '{"source":"flash-sale","campaignId":5}'), (7, 6, 6, 1, '{"source":"Flash-Sale","campaignId":"01900000-0000-7000-8000-000000060001"}'),
 (8, 1, 1, 1, '{"source":"flash-sale","campaignId":"rác"}'),
 (9, 1, 1, 1, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060001"}'), (9, 2, 8, 1, '{}'),
 (20, 1, 1, 1, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060001"}'),
 (21, 1, 3, 4, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060008"}'),
 (22, 1, 7, 3, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060008"}'),
 (23, 1, 8, 2, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060008"}'),
 (24, 1, 8, 1, '{"source":"flash-sale","campaignId":"01900000-0000-7000-8000-000000060008"}')
) AS v(d, k, s, sl, tt);
