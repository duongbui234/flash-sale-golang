-- test/testdb/seed/flash-quantri.sql — sáu route quản trị chiến dịch, SP5 lát 3
-- (docs/superpowers/plans/2026-12-26-sp5-lat3-quan-tri.md). Nạp SAU auth-seed.sql, chỉ
-- dùng trên database thử.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC.
--
--   Sản phẩm: d0001 (SKU f0001–f0004, f000a), d0002 (f0005–f0008), d0003 đã xoá mềm
--     (f0009), d0004 (f1001–f1500, để thêm 500 item một lượt).
--   SKU: f0002 giá lẻ 100000.5; f0004 không có dòng kho; f0005 ngân sách 0; f0006 ngân
--     sách 10, còn cờ is_flash_sale = false; f0007 đã ngừng bán (status 0); f000a giá
--     0.0001. Mỗi SKU còn lại: giá 100000, ngân sách ban đầu 100.
--   Chiến dịch (ca00N): 1 DRAFT hai item; 2 DRAFT không item; 3 SCHEDULED; 4 PRE_WARMING;
--     5 ACTIVE đã bán 2; 6 ENDED; 7 CANCELLED; 8, 9, a DRAFT mở sau đúng 5 phút, −1 ms,
--     +1 ms; b DRAFT giờ đã qua; c DRAFT 20 item chèn ngược; d SCHEDULED không item.
--   Item (b0CSS: chiến dịch C, SKU SS): mỗi item cấp 10 suất, đang giữ phần chưa bán.
TRUNCATE platform.outbox_events, platform.audit_logs, marketing.flash_sale_items, marketing.flash_sale_campaigns;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;

INSERT INTO catalog.shops (id, owner_id, name, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Một', 1, 0, '2026-01-01', '2026-01-01');
INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', 'Áo', 'ao', 1, 0, '2026-03-01', '2026-03-01'),
 ('01900000-0000-7000-8000-0000000d0002', '01900000-0000-7000-8000-0000000c0001', 'Quần', 'quan', 1, 0, '2026-03-01', '2026-03-01'),
 ('01900000-0000-7000-8000-0000000d0003', '01900000-0000-7000-8000-0000000c0001', 'Mũ xoá', 'mu', 0, 1, '2026-03-01', '2026-03-01'),
 ('01900000-0000-7000-8000-0000000d0004', '01900000-0000-7000-8000-0000000c0001', 'Nhiều SKU', 'nhieu', 1, 0, '2026-03-01', '2026-03-01');
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status)
SELECT ('01900000-0000-7000-8000-0000000f000' || s)::uuid, ('01900000-0000-7000-8000-0000000d000' || p)::uuid, 'S' || s, gia, 120000, '{}', tt
FROM (VALUES ('1', 1, 100000, 1), ('2', 1, 100000.5, 1), ('3', 1, 100000, 1), ('4', 1, 100000, 1), ('5', 2, 100000, 1), ('6', 2, 100000, 1),
             ('7', 2, 100000, 0), ('8', 2, 100000, 1), ('9', 3, 100000, 1), ('a', 1, 0.0001, 1)) AS v(s, p, gia, tt);
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status)
SELECT ('01900000-0000-7000-8000-0000000f1' || lpad(n::text, 3, '0'))::uuid, '01900000-0000-7000-8000-0000000d0004', 'N' || n, 100000, 120000, '{}', 1
FROM generate_series(1, 500) n;
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e' || right(id::text, 4))::uuid, id, 100, 20, right(id::text, 5) <> 'f0006',
       CASE right(id::text, 5) WHEN 'f0005' THEN 0 WHEN 'f0006' THEN 10 ELSE 100 END, '2026-03-01', '2026-03-01'
FROM catalog.product_skus WHERE right(id::text, 5) <> 'f0004' ORDER BY id;

INSERT INTO marketing.flash_sale_campaigns (id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms, created_by, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000ca00' || c)::uuid, 'Chiến dịch <b>"' || c || '"</b>', 'sale-' || c, mo::timestamp, dong::timestamp, tt::marketing."FlashSaleCampaignStatus",
       2, 10, 1000, CASE WHEN c = '2' THEN NULL ELSE '5b2c0000-0000-7000-8000-000000000a01'::uuid END, '2026-11-01 01:02:03.004', '2026-11-02'
FROM (VALUES ('1', 'DRAFT', '2026-11-20 03:00', '2026-11-20 05:00'), ('2', 'DRAFT', '2026-11-20 03:00', '2026-11-20 05:00'),
             ('3', 'SCHEDULED', '2026-11-20 03:00', '2026-11-20 05:00'), ('4', 'PRE_WARMING', '2026-11-14 03:05', '2026-11-14 05:00'),
             ('5', 'ACTIVE', '2026-11-14 03:00', '2026-11-14 05:00'), ('6', 'ENDED', '2026-11-13 03:00', '2026-11-13 05:00'),
             ('7', 'CANCELLED', '2026-11-20 03:00', '2026-11-20 05:00'), ('8', 'DRAFT', '2026-11-14 03:09:05.678', '2026-11-14 05:00'),
             ('9', 'DRAFT', '2026-11-14 03:09:05.677', '2026-11-14 05:00'), ('a', 'DRAFT', '2026-11-14 03:09:05.679', '2026-11-14 05:00:00.001'),
             ('b', 'DRAFT', '2026-11-10 03:00', '2026-11-10 05:00'), ('c', 'DRAFT', '2026-11-20 03:00', '2026-11-20 05:00'),
             ('d', 'SCHEDULED', '2026-11-20 03:00', '2026-11-20 05:00')) AS v(c, tt, mo, dong);

INSERT INTO marketing.flash_sale_items (id, campaign_id, sku_id, flash_sale_price, allocated_stock, sold_count, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000b' || c || '00' || s)::uuid, ('01900000-0000-7000-8000-0000000ca00' || c)::uuid, ('01900000-0000-7000-8000-0000000f000' || s)::uuid,
       gia, 10, ban, '2026-11-01', '2026-11-01'
FROM (VALUES ('1', '2', 90000.5, 0), ('1', '1', 1, 0), ('3', '8', 5, 0), ('3', '2', 70000, 0), ('4', '1', 1, 0), ('5', '8', 1, 2), ('6', '1', 1, 3),
             ('7', '1', 1, 0), ('8', '1', 1, 0), ('9', '1', 1, 0), ('a', '1', 1, 0), ('b', '1', 1, 0)) AS v(c, s, gia, ban);
INSERT INTO marketing.flash_sale_items (id, campaign_id, sku_id, flash_sale_price, allocated_stock, sold_count, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000bc' || lpad(n::text, 3, '0'))::uuid, '01900000-0000-7000-8000-0000000ca00c',
       ('01900000-0000-7000-8000-0000000f1' || lpad(n::text, 3, '0'))::uuid, n, 10, 0, '2026-11-01', '2026-11-01'
FROM generate_series(20, 1, -1) n;
UPDATE catalog.inventories i SET flash_sale_stock = i.flash_sale_stock - x.giu - x.ban, flash_sale_reserved = x.giu, flash_sale_sold = x.ban
FROM (SELECT t.sku_id, sum(CASE WHEN c.status IN ('ENDED', 'CANCELLED') THEN 0 ELSE t.allocated_stock - t.sold_count END)::int AS giu, sum(t.sold_count)::int AS ban
      FROM marketing.flash_sale_items t JOIN marketing.flash_sale_campaigns c ON c.id = t.campaign_id GROUP BY t.sku_id) x
WHERE x.sku_id = i.sku_id;
