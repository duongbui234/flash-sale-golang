-- Thêm 101 đơn DELIVERED quá 7 ngày, giao cách nhau 1 s, mỗi đơn một cái của một
-- trong ba SKU: hơn một lô 100.
UPDATE trading.orders SET delivered_at = '2026-11-13 00:00:00'::timestamp + right(id::text, 4)::int * interval '1 millisecond' WHERE delivered_at IS NOT NULL;
INSERT INTO trading.orders (id, order_number, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at, delivered_at)
SELECT ('01900000-0000-7000-8000-000000a08' || lpad(i::text, 3, '0'))::uuid, 'ORD-HT1-' || i, NULL, '01900000-0000-7000-8000-0000000c0001', 'Shop', 1, 1, '{}', 'DELIVERED', i % 3,
       '2026-10-01 00:00:00', '2026-10-02 00:00:00', '2026-11-01 00:00:00'::timestamp + i * interval '1 second' FROM generate_series(1, 101) AS i ORDER BY i;
INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-000000b08' || lpad(i::text, 3, '0'))::uuid, ('01900000-0000-7000-8000-000000a08' || lpad(i::text, 3, '0'))::uuid,
       ('01900000-0000-7000-8000-0000000f000' || 1 + i % 3)::uuid, '{}', 1, 1 FROM generate_series(1, 101) AS i ORDER BY i;
