-- test/testdb/seed/outbox-tram.sql — 100 event outbox PENDING, created_at
-- tăng dần theo id (replay worker outbox-publisher, plan SP4a Task 7).
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at)
SELECT g, 'Inventory', 'sku-' || g, 'inventory.stock_changed',
  jsonb_build_object('skuId', 'sku-' || g, 'stock', g * 3, 'reserved', 0),
  TIMESTAMP '2026-11-14 00:00:00' + g * INTERVAL '1 second'
FROM generate_series(1, 100) g;
