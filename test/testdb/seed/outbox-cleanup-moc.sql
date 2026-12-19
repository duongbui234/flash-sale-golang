-- test/testdb/seed/outbox-cleanup-moc.sql — mốc 7 ngày của outbox-cleanup
-- (replay worker outbox-cleanup, plan SP4a Task 7; spec SP4 §6.2):
-- published_at tương đối theo NOW() của database lúc nạp. Chỉ PUBLISHED có
-- published_at < NOW() − 7 ngày bị xoá (id 1, 6).
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, retry_count,
  published_at, next_retry_at, created_at) VALUES
  (1, 'Order', 'o-1', 'order.created', '{"i": 1}', 'PUBLISHED', 0, NOW() - INTERVAL '7 days' - INTERVAL '1 second', NULL, '2026-11-01 00:00:01'),
  (2, 'Order', 'o-2', 'order.created', '{"i": 2}', 'PUBLISHED', 0, NOW() - INTERVAL '7 days' + INTERVAL '1 second', NULL, '2026-11-01 00:00:02'),
  (3, 'Order', 'o-3', 'order.created', '{"i": 3}', 'FAILED', 5, NOW() - INTERVAL '30 days', NOW() - INTERVAL '29 days', '2026-11-01 00:00:03'),
  (4, 'Order', 'o-4', 'order.created', '{"i": 4}', 'PENDING', 1, NOW() - INTERVAL '30 days', NOW() - INTERVAL '29 days', '2026-11-01 00:00:04'),
  (5, 'Order', 'o-5', 'order.created', '{"i": 5}', 'PUBLISHED', 0, NULL, NULL, '2026-11-01 00:00:05'),
  (6, 'Order', 'o-6', 'order.created', '{"i": 6}', 'PUBLISHED', 2, NOW() - INTERVAL '90 days', NULL, '2026-11-01 00:00:06'),
  (7, 'Order', 'o-7', 'order.created', '{"i": 7}', 'PUBLISHED', 0, NOW() - INTERVAL '1 hour', NULL, '2026-11-01 00:00:07');
