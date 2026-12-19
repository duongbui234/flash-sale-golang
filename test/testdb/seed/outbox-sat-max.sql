-- test/testdb/seed/outbox-sat-max.sql — biên retry (replay worker
-- outbox-publisher, plan SP4a Task 7; spec SP4 §6.2): retry_count =
-- max_retries − 1 (thất bại ⇒ FAILED), max_retries 1 (thất bại đầu ⇒
-- FAILED), retry_count 3 / 5 (thất bại ⇒ PENDING, chờ 16 s), dòng mới.
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, retry_count, max_retries,
  next_retry_at, created_at) VALUES
  (1, 'ProductReview', 'r-1', 'review.created', '{"reviewId": "r-1", "rating": 5}', 4, 5, NOW() - INTERVAL '1 second',
    '2026-11-14 02:00:00'),
  (2, 'ProductReview', 'r-2', 'review.edited', '{"reviewId": "r-2", "rating": 3}', 0, 1, NULL, '2026-11-14 02:00:01'),
  (3, 'Product', 'p-3', 'rating.aggregated', '{"productId": "p-3", "avgRating": "4.50"}', 3, 5, NOW() - INTERVAL '2 seconds',
    '2026-11-14 02:00:02'),
  (4, 'ProductReview', 'r-4', 'review.removed', '{"reviewId": "r-4"}', 0, 5, NULL, '2026-11-14 02:00:03'),
  (5, 'ProductReview', 'r-5', 'review.status_changed', '{"reviewId": "r-5"}', 9, 10, NOW() - INTERVAL '3 seconds',
    '2026-11-14 02:00:04');
