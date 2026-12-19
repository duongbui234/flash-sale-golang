-- test/testdb/seed/outbox-mot.sql — một event outbox PENDING (replay worker
-- outbox-publisher, plan SP4a Task 7). Nạp trên worker-rong.sql; id và
-- created_at cố định để thứ tự chọn (ORDER BY created_at) tất định.
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at)
VALUES (1, 'ProductWrite', '0a000000-0000-4000-8000-000000000001', 'product.created',
  '{"productId": "0a000000-0000-4000-8000-000000000001", "shopId": "s-1", "price": "100.0000"}', '2026-11-14 03:00:00');
