-- test/testdb/seed/thong-bao.sql: sáu route thông báo, SP6 lát 2. Nạp SAU auth-seed.sql,
-- chỉ dùng trên database thử; phiên đăng nhập của người 42 tới 45 ở thong-bao.redis.json.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC.
--
--   Id thông báo: 01900000-0000-7000-8000-00NN000000II, NN là người, II là số thứ tự.
--   41 (USER mặc định): 57 dòng, cứ ba dòng liền nhau trùng created_at, chia hết cho 4 thì
--     đã đọc; metadata đủ kiểu. 42: đúng 20 dòng, chưa đọc hết. 43: không có dòng nào.
--   44: 21 dòng, đã đọc hết. 45: một dòng.
TRUNCATE platform.notifications, platform.notification_preferences;

INSERT INTO platform.notifications (id, user_id, type, title, body, metadata, is_read, read_at, created_at, event_id)
SELECT ('01900000-0000-7000-8000-0041' || lpad(i::text, 8, '0'))::uuid, '5b2c0000-0000-7000-8000-000000049941',
       (enum_range(NULL::platform."NotificationType"))[1 + i % 17],
       CASE i % 5 WHEN 0 THEN 'Đơn <b>"' || i || '"</b> & ''x''' ELSE 'Tiêu đề ' || i END,
       CASE i % 7 WHEN 0 THEN '' WHEN 1 THEN E'dòng 1\ndòng 2\t😀 \u2028' ELSE 'Nội dung ' || i END,
       CASE i % 6
         WHEN 0 THEN '{}'::jsonb
         WHEN 1 THEN '{"orderId": "o", "link": "/orders/o"}'::jsonb
         WHEN 2 THEN '{"bbb": 1, "a": [1, 2.50, 1e21, -0.0], "10": {"z": null, "b": true}, "9": "x"}'::jsonb
         WHEN 3 THEN '[1, "hai", {"ba": 3}]'::jsonb
         WHEN 4 THEN 'null'::jsonb
         ELSE '{"link": "/reviews/<1>&", "productId": "Áo \"đỏ\""}'::jsonb END,
       i % 4 = 0, CASE WHEN i % 4 = 0 THEN TIMESTAMP '2026-11-01 00:00:00.5' + i * INTERVAL '1 minute' END,
       TIMESTAMP '2026-11-10 08:00:00.123' + (i / 3) * INTERVAL '37 minute', 'ev-41-' || i
FROM generate_series(1, 57) i;

INSERT INTO platform.notifications (id, user_id, type, title, body, is_read, read_at, created_at, event_id)
SELECT ('01900000-0000-7000-8000-' || x.n || lpad(i::text, 8, '0'))::uuid, x.uid::uuid, x.loai::platform."NotificationType", 'T' || i, 'B' || i,
       x.doc, CASE WHEN x.doc THEN TIMESTAMP '2026-11-11' END, TIMESTAMP '2026-11-10' + i * INTERVAL '1 second', 'ev-' || x.n || '-' || i
FROM (VALUES ('0042', '5b2c0000-0000-7000-8000-000000049942', 'ORDER_PAID', false, 20),
             ('0044', '5b2c0000-0000-7000-8000-000000049944', 'ORDER_SHIPPED', true, 21),
             ('0045', '5b2c0000-0000-7000-8000-000000049945', 'REFUND_APPROVED', false, 1),
             ('0a01', '5b2c0000-0000-7000-8000-000000000a01', 'ORDER_PLACED', false, 1),
             ('0a02', '5b2c0000-0000-7000-8000-000000000a02', 'SELLER_NEW_ORDER', false, 1)) x(n, uid, loai, doc, so),
     generate_series(1, x.so) i;

-- Người 41: hai dòng khác mặc định, một dòng trùng mặc định (Nest không tự tạo ra, nhưng đọc
-- lên vẫn là isDefault false). Người 42: tắt hết kênh của ORDER_PAID.
INSERT INTO platform.notification_preferences (user_id, type, channel, enabled, updated_at) VALUES
 ('5b2c0000-0000-7000-8000-000000049941', 'ORDER_PLACED', 'EMAIL', false, '2026-11-01'),
 ('5b2c0000-0000-7000-8000-000000049941', 'REVIEW_REMINDER', 'EMAIL', true, '2026-11-01'),
 ('5b2c0000-0000-7000-8000-000000049941', 'ORDER_SHIPPED', 'SOCKET', true, '2026-11-01'),
 ('5b2c0000-0000-7000-8000-000000049942', 'ORDER_PAID', 'IN_APP', false, '2026-11-01'),
 ('5b2c0000-0000-7000-8000-000000049942', 'ORDER_PAID', 'EMAIL', false, '2026-11-01'),
 ('5b2c0000-0000-7000-8000-000000049942', 'ORDER_PAID', 'SOCKET', false, '2026-11-01');
