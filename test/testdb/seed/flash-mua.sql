-- test/testdb/seed/flash-mua.sql — ba route người mua, SP5 lát 4
-- (docs/superpowers/plans/2026-12-29-sp5-lat4-nguoi-mua.md). Nạp SAU auth-seed.sql, chỉ dùng
-- trên database thử; trạng thái Redis đi cùng ở flash-mua.redis.json.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC.
--
--   Người mua (5b2c…0499NN): 41 (USER mặc định) có vé; 42 không có vé; 43 đã đạt hạn mức f0001,
--     còn một suất hạn mức f0002; 44 không có trong danh sách của công tắc; 45 có vé, chưa mua.
--   SKU của chiến dịch cb001: f0001 thường; f0002 giá lẻ; f0003 còn một suất; f0004 hết suất;
--     f0005 DB đã bán đủ (CHECK sold_count ≤ allocated_stock chặn ⇒ 500); f0006 có trong Redis,
--     không có item; f0007 có item, Redis không có khoá suất; f0008 kho reserved = 0 (CHECK ⇒ 500).
--   Chiến dịch (cb00N, trạng thái DB / trong Redis): 1 ACTIVE; 2 PRE_WARMING; 3 ACTIVE chưa tới giờ;
--     4 ACTIVE đúng giờ đóng; 5 ACTIVE đúng giờ mở, đóng sau 1 ms; 6 ENDED / ACTIVE; 7 không có /
--     ACTIVE; 8 ENDED; 9 ACTIVE / mất cấu hình; a ACTIVE lô 50 nhịp 1500; b không có / lô 0.
TRUNCATE platform.outbox_events, platform.audit_logs, platform.idempotency_keys, trading.order_items,
  trading.order_status_histories, trading.orders, marketing.flash_sale_items, marketing.flash_sale_campaigns CASCADE;
DELETE FROM platform.feature_flags;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;

INSERT INTO platform.feature_flags (id, name, enabled, rollout_percentage, allowed_user_ids, kill_switch, created_at, updated_at, created_by_id, updated_by_id) VALUES
 ('01900000-0000-7000-8000-0000000fa901', 'flash_sale_kill_switch', true, 0,
  ARRAY['5b2c0000-0000-7000-8000-000000049941', '5b2c0000-0000-7000-8000-000000049942', '5b2c0000-0000-7000-8000-000000049943',
        '5b2c0000-0000-7000-8000-000000049945', '5b2c0000-0000-7000-8000-000000000a01', '5b2c0000-0000-7000-8000-000000000a02'],
  true, '2026-01-01', '2026-01-01', '5b2c0000-0000-7000-8000-000000000a01', '5b2c0000-0000-7000-8000-000000000a01');

INSERT INTO catalog.shops (id, owner_id, name, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop <Một> & "Hai"', 1, 0, '2026-01-01', '2026-01-01');
INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', 'Áo <b>"đỏ"</b> & quần', 'ao', 1, 0, '2026-03-01', '2026-03-01');
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status)
SELECT ('01900000-0000-7000-8000-0000000f000' || s)::uuid, '01900000-0000-7000-8000-0000000d0001', 'S' || s,
       CASE s WHEN '2' THEN 100000.5 ELSE 100000 END, 120000, '{"màu": "đỏ <&>", "kích cỡ": "XL", "b": 1.50, "aa": [1, null, {"z": 1, "a": 2}]}', 1
FROM (VALUES ('1'), ('2'), ('3'), ('4'), ('5'), ('6'), ('7'), ('8')) AS v(s);
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e' || right(id::text, 4))::uuid, id, 100, 20, true, 50,
       CASE right(id::text, 5) WHEN 'f0008' THEN 0 ELSE 10 END, 0, '2026-03-01', '2026-03-01'
FROM catalog.product_skus ORDER BY id;

INSERT INTO marketing.flash_sale_campaigns (id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms, created_by, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000cb00' || c)::uuid, 'Mua ' || c, 'mua-' || c, mo::timestamp, dong::timestamp, tt::marketing."FlashSaleCampaignStatus",
       2, 3, 1000, '5b2c0000-0000-7000-8000-000000000a01', '2026-11-01', '2026-11-02'
FROM (VALUES ('1', 'ACTIVE', '2026-11-14 02:00', '2026-11-14 05:00'), ('2', 'PRE_WARMING', '2026-11-14 03:05', '2026-11-14 05:00'),
             ('3', 'ACTIVE', '2026-11-14 03:04:05.679', '2026-11-14 05:00'), ('4', 'ACTIVE', '2026-11-14 02:00', '2026-11-14 03:04:05.678'),
             ('5', 'ACTIVE', '2026-11-14 03:04:05.678', '2026-11-14 03:04:05.679'), ('6', 'ENDED', '2026-11-14 02:00', '2026-11-14 05:00'),
             ('8', 'ENDED', '2026-11-13 03:00', '2026-11-13 05:00'), ('9', 'ACTIVE', '2026-11-14 02:00', '2026-11-14 05:00'),
             ('a', 'ACTIVE', '2026-11-14 02:00', '2026-11-14 05:00')) AS v(c, tt, mo, dong);

INSERT INTO marketing.flash_sale_items (id, campaign_id, sku_id, flash_sale_price, allocated_stock, sold_count, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000b' || c || '00' || s)::uuid, ('01900000-0000-7000-8000-0000000cb00' || c)::uuid, ('01900000-0000-7000-8000-0000000f000' || s)::uuid,
       gia, cap, ban, '2026-11-01', '2026-11-01'
FROM (VALUES ('1', '1', 1000, 10, 0), ('1', '2', 90000.5, 10, 0), ('1', '3', 1000, 1, 0), ('1', '4', 1000, 10, 0), ('1', '5', 1000, 1, 1),
             ('1', '7', 1000, 10, 0), ('1', '8', 1000, 10, 0), ('5', '1', 1000, 10, 0), ('6', '1', 1000, 10, 0)) AS v(c, s, gia, cap, ban);
