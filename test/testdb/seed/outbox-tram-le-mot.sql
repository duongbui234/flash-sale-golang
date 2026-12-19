-- test/testdb/seed/outbox-tram-le-mot.sql — 101 event outbox PENDING: một
-- nhịp chỉ lấy 100 (LIMIT 100), dòng created_at mới nhất ở lại (replay worker
-- outbox-publisher, plan SP4a Task 7).
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at)
SELECT g, 'ProductView', 'p-' || g, 'product-view.updated', jsonb_build_object('productId', 'p-' || g),
  TIMESTAMP '2026-11-14 00:00:00' + g * INTERVAL '1 second'
FROM generate_series(1, 101) g;
