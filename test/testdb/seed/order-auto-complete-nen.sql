-- test/testdb/seed/order-auto-complete-nen.sql — seed bước của replay
-- order-auto-complete (SP4b lát 4), nạp trên trading-ks4b4.sql. Mốc 7 ngày của đồng
-- hồ ảo mặc định là 2026-11-07 03:04:05.678. delivered_at của mọi đơn khác nhau: cron
-- sắp theo nó, không khoá phụ.
--   a7001 giao 03:04:05.677 (quá 1 ms), hai SKU không theo thứ tự SKU.
--   a7002 03:04:05.678 (vừa đúng mốc).  a7003 03:04:05.679.
--   a7004 hàng flash sale.              a7005 flash sale lẫn hàng thường, và
--         campaignId là số.             a7006 hai dòng cùng SKU (NB-146).
--   a7007 không dòng hàng, không người mua.  a7008 delivered_at NULL (NB-148).
UPDATE trading.orders SET delivered_at = '2026-11-13 00:00:00'::timestamp + right(id::text, 4)::int * interval '1 millisecond' WHERE delivered_at IS NOT NULL;
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at, delivered_at)
SELECT ('01900000-0000-7000-8000-000000a070' || ca)::uuid, 'ORD-HT-' || ca, NULL, CASE WHEN ca <> '07' THEN '5b2c0000-0000-7000-8000-000000049941'::uuid END,
       ('01900000-0000-7000-8000-0000000c00' || shop)::uuid, 'Shop', 1, 1, '{}', 'DELIVERED', 4, '2026-10-01 00:00:00', '2026-10-02 00:00:00', luc::timestamp
FROM (VALUES ('01', '01', '2026-11-07 03:04:05.677'), ('02', '01', '2026-11-07 03:04:05.678'), ('03', '02', '2026-11-07 03:04:05.679'), ('04', '01', '2026-11-01 00:00:00'),
             ('05', '02', '2026-11-02 00:00:00'), ('06', '01', '2026-11-03 00:00:00'), ('07', '01', '2026-11-04 00:00:00'), ('08', '01', NULL)) AS v(ca, shop, luc) ORDER BY ca;
INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-000000b07' || ca || d)::uuid, ('01900000-0000-7000-8000-000000a070' || ca)::uuid, ('01900000-0000-7000-8000-0000000f000' || sku)::uuid, info::jsonb, 1, so
FROM (VALUES ('01', 1, 3, '{"name": "A"}', 2), ('01', 2, 1, NULL, 1), ('02', 1, 1, 'null', 1), ('03', 1, 4, '[]', 5), ('04', 1, 2, '{"source": "flash-sale", "campaignId": "c1"}', 3),
             ('05', 1, 5, '{"source": "flash-sale", "campaignId": ""}', 1), ('05', 2, 4, '{"source": "flash-sale", "campaignId": 5}', 1), ('05', 3, 5, '{"source": "flash"}', 2),
             ('06', 1, 2, '{}', 1), ('06', 2, 2, '"flash-sale"', 4), ('08', 1, 1, '{}', 1)) AS v(ca, d, sku, info, so) ORDER BY ca, d;
