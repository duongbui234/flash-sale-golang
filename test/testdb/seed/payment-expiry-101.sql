-- Bước của worker-payment-expiry, trên trading-ks4b3.sql: 97 payment quá hạn nữa
-- (với 4 cái sẵn có là 101, hơn một lô 100), mỗi cái một đơn, hạn cách nhau 1 s.
INSERT INTO trading.payments (id, group_id, user_id, amount, provider, status, expired_at, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e1' || lpad(i::text, 3, '0'))::uuid, ('01900000-0000-7000-8000-0000000e2' || lpad(i::text, 3, '0'))::uuid,
       '5b2c0000-0000-7000-8000-000000049941', 1, 'VNPAY', 'PENDING', '2026-11-14 02:00:00'::timestamp + i * interval '1 second', i % 3,
       '2026-11-14 01:45:00', '2026-11-14 01:45:00' FROM generate_series(1, 97) AS i ORDER BY i;
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e3' || lpad(i::text, 3, '0'))::uuid, 'ORD-101-' || i, ('01900000-0000-7000-8000-0000000e2' || lpad(i::text, 3, '0'))::uuid,
       '5b2c0000-0000-7000-8000-000000049941', '01900000-0000-7000-8000-0000000c0001', 'Shop', 1, 1, '{}', 'PENDING', 0,
       '2026-11-14 01:45:00', '2026-11-14 01:45:00' FROM generate_series(1, 97) AS i ORDER BY i;
