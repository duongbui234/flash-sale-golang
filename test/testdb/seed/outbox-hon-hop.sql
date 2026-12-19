-- test/testdb/seed/outbox-hon-hop.sql — trạng thái hỗn hợp (replay worker
-- outbox-publisher, plan SP4a Task 7; spec SP4 §6.2): chỉ dòng PENDING có
-- next_retry_at NULL hay đã qua được chọn. next_retry_at/published_at tương
-- đối theo NOW() của database lúc nạp (cột NOW() chuẩn hoá khi so).
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, retry_count,
  next_retry_at, published_at, last_error, created_at) VALUES
  (1, 'Order', 'o-1', 'order.created', '{"orderId": "o-1"}', 'PENDING', 1, NOW() + INTERVAL '1 hour', NULL,
    'AMQP publish returned false', '2026-11-14 01:00:00'),
  (2, 'Order', 'o-2', 'order.created', '{"orderId": "o-2"}', 'PENDING', 2, NOW() - INTERVAL '1 second', NULL,
    'AMQP publish returned false', '2026-11-14 01:00:01'),
  (3, 'Order', 'o-3', 'order.created', '{"orderId": "o-3"}', 'FAILED', 5, NOW() - INTERVAL '1 hour', NULL,
    'AMQP publish returned false', '2026-11-14 01:00:02'),
  (4, 'Order', 'o-4', 'order.created', '{"orderId": "o-4"}', 'PUBLISHED', 0, NULL, NOW() - INTERVAL '1 day',
    NULL, '2026-11-14 01:00:03'),
  (5, 'Payment', 'pay-5', 'payment.succeeded', '{"paymentId": "pay-5"}', 'PENDING', 0, NULL, NULL,
    NULL, '2026-11-14 00:59:59'),
  (6, 'Order', 'o-6', 'order.created', '{"orderId": "o-6"}', 'PENDING', 1, NOW() + INTERVAL '5 seconds', NULL,
    'AMQP publish returned false', '2026-11-14 00:59:58');
