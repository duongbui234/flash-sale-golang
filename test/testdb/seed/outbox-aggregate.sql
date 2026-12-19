-- test/testdb/seed/outbox-aggregate.sql — mọi aggregateType của
-- AGGREGATE_EXCHANGE_MAP (Nest 475ac71) và hai loại không có trong bảng
-- (fallback orders.events) (replay worker outbox-publisher, plan SP4a Task 7).
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at)
SELECT n, t.loai, 'agg-' || n, t.su_kien, jsonb_build_object('n', n, 'loai', t.loai),
  TIMESTAMP '2026-11-14 04:00:00' + n * INTERVAL '1 second'
FROM (VALUES
  (1, 'ProductReview', 'review.created'), (2, 'Product', 'rating.aggregated'), (3, 'Order', 'order.created'),
  (4, 'Payment', 'payment.succeeded'), (5, 'Shop', 'shop.updated'), (6, 'RefundRequest', 'refund.requested'),
  (7, 'ProductWrite', 'product.updated'), (8, 'Inventory', 'inventory.stock_changed'),
  (9, 'FlashSaleItem', 'flash_sale_item.updated'), (10, 'FlashSaleCampaign', 'flash_sale_campaign.activated'),
  (11, 'FlashSaleOrder', 'flash_sale_order.created'), (12, 'SearchSync', 'category.moved'),
  (13, 'ProductView', 'product-view.updated'), (14, 'LoaiKhongCo', 'thu.la'), (15, 'productwrite', 'thu.chu-thuong')
) AS t(n, loai, su_kien);
