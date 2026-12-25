-- Như order-expiry-gio.sql, thêm 100 đơn PENDING quá hạn (với đơn sẵn có là hơn một
-- lô 100), cách nhau 1 s.
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e4' || lpad(i::text, 3, '0'))::uuid, 'ORD-HH-' || i, NULL, NULL, '01900000-0000-7000-8000-0000000c0001', 'Shop', 1, 1, '{}', 'PENDING', i % 3,
       '2026-11-14 01:45:00'::timestamp + i * interval '1 second', '2026-11-14 01:45:00' FROM generate_series(1, 100) AS i ORDER BY i;
UPDATE trading.orders o SET created_at = o.created_at - x.rn * interval '1 millisecond'
FROM (SELECT id, row_number() OVER (PARTITION BY created_at ORDER BY id) - 1 AS rn FROM trading.orders) AS x
WHERE x.id = o.id AND x.rn > 0;
