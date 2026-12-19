-- test/testdb/seed/idempotency-cleanup-moc.sql — mốc expires_at của
-- idempotency-cleanup (replay worker idempotency-cleanup, plan SP4a Task 8;
-- spec SP4 §6.2): expires_at tương đối theo NOW() của database lúc nạp (cron
-- lọc expires_at < NOW()). Bị xoá: k-tru-1s, k-tru-25h, k-tru-30-ngay; còn:
-- k-cong-1s, k-cong-23h, k-cong-1-ngay. Mọi cột thời gian khác cố định.
INSERT INTO platform.idempotency_keys (key, user_id, endpoint, method, request_hash, status, status_code,
  response_body, locked_at, completed_at, expires_at, created_at) VALUES
  ('k-tru-1s', '00000000-0000-4000-8000-000000000001', '/api/v1/orders', 'POST', '\x01', 'IN_PROGRESS', NULL,
    NULL, '2026-11-01 00:00:01', NULL, NOW() - INTERVAL '1 second', '2026-11-01 00:00:01'),
  ('k-cong-1s', '00000000-0000-4000-8000-000000000001', '/api/v1/orders', 'POST', '\x02', 'IN_PROGRESS', NULL,
    NULL, '2026-11-01 00:00:02', NULL, NOW() + INTERVAL '1 second', '2026-11-01 00:00:02'),
  ('k-tru-25h', '00000000-0000-4000-8000-000000000001', '/api/v1/orders', 'POST', '\x03', 'COMPLETED', 201,
    '{"id": "o-3", "total": "100.0000"}', NULL, '2026-11-01 00:00:03', NOW() - INTERVAL '25 hours', '2026-11-01 00:00:03'),
  ('k-cong-23h', '00000000-0000-4000-8000-000000000002', '/api/v1/orders', 'POST', '\x04', 'COMPLETED', 201,
    '{"id": "o-4"}', NULL, '2026-11-01 00:00:04', NOW() + INTERVAL '23 hours', '2026-11-01 00:00:04'),
  ('k-tru-30-ngay', '00000000-0000-4000-8000-000000000002', '/api/v1/reviews', 'POST', '\x05', 'COMPLETED', 200,
    'null', NULL, '2026-11-01 00:00:05', NOW() - INTERVAL '30 days', '2026-11-01 00:00:05'),
  ('k-cong-1-ngay', '00000000-0000-4000-8000-000000000002', '/api/v1/reviews', 'PATCH', '\x06', 'IN_PROGRESS', NULL,
    NULL, '2026-11-01 00:00:06', NULL, NOW() + INTERVAL '1 day', '2026-11-01 00:00:06');
