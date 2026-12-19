-- test/testdb/seed/outbox-payload.sql — payload jsonb mà JSON.parse →
-- JSON.stringify của Nest đổi (replay worker outbox-publisher, plan SP4a
-- Task 7; Review Focus 5): số nguyên vượt 2^53 (làm tròn tới double), số
-- thập phân dạng chuỗi, 1.0, 1e21, key dạng chỉ số mảng, unicode, lồng nhau,
-- jsonb null (thân rỗng), chuỗi, mảng.
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at) VALUES
  (1, 'Order', 'o-1', 'order.created', '{"n": 12345678901234567, "p": "100.0000"}', '2026-11-14 05:00:01'),
  (2, 'Order', 'o-2', 'order.created', '{"a": 1.0, "b": 1e21, "c": -0.000001, "d": 0.1, "e": 9007199254740993}', '2026-11-14 05:00:02'),
  (3, 'Order', 'o-3', 'order.created', '{"z": 1, "10": "muoi", "2": "hai", "a": [3, 2, 1]}', '2026-11-14 05:00:03'),
  (4, 'Order', 'o-4', 'order.created', '{"ten": "Áo thun \u00e9 \"trích\" <b>&</b>", "emoji": "😀", "dong": "a\nb"}', '2026-11-14 05:00:04'),
  (5, 'Order', 'o-5', 'order.created', '{"l1": {"l2": {"l3": [null, true, false, {"x": []}]}}}', '2026-11-14 05:00:05'),
  (6, 'Order', 'o-6', 'order.created', 'null', '2026-11-14 05:00:06'),
  (7, 'Order', 'o-7', 'order.created', '"chuoi"', '2026-11-14 05:00:07'),
  (8, 'Order', 'o-8', 'order.created', '[1, "2", {"3": 4}]', '2026-11-14 05:00:08'),
  (9, 'Order', 'o-9', 'order.created', '{}', '2026-11-14 05:00:09');
