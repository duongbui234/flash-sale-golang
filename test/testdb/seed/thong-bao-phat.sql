-- test/testdb/seed/thong-bao-phat.sql: seed của replay worker-notification-dispatch (SP6 lát 2).
-- Nạp SAU auth-seed.sql. Idempotent: chỉ dùng trên database thử.
TRUNCATE platform.notifications, platform.notification_preferences, platform.processed_events, platform.email_delivery_logs;

-- Người 6120 + i tắt các kênh theo bit của i: 1 = IN_APP, 2 = SOCKET, 4 = EMAIL.
INSERT INTO platform.notification_preferences (user_id, type, channel, enabled, updated_at)
SELECT ('5b2c0000-0000-7000-8000-00000000612' || i)::uuid, 'REVIEW_REPLIED_BUYER', k.kenh::platform."NotificationChannel", (i & k.bit) = 0, '2026-01-01'
FROM generate_series(0, 7) i, (VALUES ('IN_APP', 1), ('SOCKET', 2), ('EMAIL', 4)) k(kenh, bit);
-- Người 6129 tắt đúng loại này trong app, nhưng dòng của loại khác không được tính.
INSERT INTO platform.notification_preferences (user_id, type, channel, enabled, updated_at) VALUES
 ('5b2c0000-0000-7000-8000-000000006129', 'ORDER_PAID', 'IN_APP', false, '2026-01-01'),
 ('5b2c0000-0000-7000-8000-000000006129', 'ORDER_PAID', 'SOCKET', false, '2026-01-01');

-- Người 6130 có 3 thông báo, 2 chưa đọc; 'co-san' là dòng đã ghi trước khi tin được giao lại.
INSERT INTO platform.notifications (id, user_id, type, title, body, metadata, is_read, read_at, created_at, event_id) VALUES
 ('01900000-0000-7000-8000-000000006131', '5b2c0000-0000-7000-8000-000000006130', 'ORDER_PAID', 'Cũ 1', 'a', '{}', false, NULL, '2026-01-01', 'cu-1'),
 ('01900000-0000-7000-8000-000000006132', '5b2c0000-0000-7000-8000-000000006130', 'ORDER_PAID', 'Cũ 2', 'b', '{}', true, '2026-01-02', '2026-01-01', 'cu-2'),
 ('01900000-0000-7000-8000-000000006133', '5b2c0000-0000-7000-8000-000000006130', 'REVIEW_REPLIED_BUYER', 'Có sẵn', 'c',
  '{"so": 1.5, "nguyen": 7, "co": true, "rong": null, "mang": [1, "x", {"b": 1, "a": 2}], "vat": {}}', false, NULL, '2026-01-01 01:02:03.004', 'co-san');
