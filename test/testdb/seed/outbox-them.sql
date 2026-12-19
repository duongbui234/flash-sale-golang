-- test/testdb/seed/outbox-them.sql — hai event PENDING id 1001, 1002, nạp ở
-- bước sau của một biến thể đã có dòng id nhỏ (replay worker
-- outbox-publisher, plan SP4a Task 7).
INSERT INTO platform.outbox_events (id, aggregate_type, aggregate_id, event_type, payload, created_at) VALUES
  (1001, 'FlashSaleCampaign', 'c-1', 'flash_sale_campaign.ended', '{"campaignId": "c-1"}', '2026-11-14 06:00:01'),
  (1002, 'SearchSync', 'cat-2', 'category.moved', '{"categoryId": "cat-2", "cursor": null}', '2026-11-14 06:00:02');
