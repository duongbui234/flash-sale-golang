-- db/query/flashsale/flashsale_chiendich.sql
-- Module flashsale (chủ marketing.flash_sale_campaigns và flash_sale_items,
-- db/ownership.yaml). Port flash-sale-campaign.repository.ts của Nest b3212fc.
--
-- Hai câu item CỐ Ý không ORDER BY, cùng dạng predicate với Prisma: thứ tự item là
-- thứ tự PG trả (NB-165). Chiến dịch trùng start_time cũng vậy.

-- name: ChienDichTheoID :many
SELECT id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms,
       created_by, created_at, updated_at
FROM marketing.flash_sale_campaigns
WHERE id = sqlc.arg(id);

-- name: ChienDichTheoSlug :many
SELECT id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms,
       created_by, created_at, updated_at
FROM marketing.flash_sale_campaigns
WHERE slug = sqlc.arg(slug);

-- name: DanhSachChienDich :many
SELECT id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms,
       created_by, created_at, updated_at
FROM marketing.flash_sale_campaigns
WHERE status = ANY(sqlc.arg(trang_thai)::text[]::marketing."FlashSaleCampaignStatus"[])
ORDER BY start_time ASC
LIMIT sqlc.arg(gioi_han)::int;

-- name: ItemCuaChienDich :many
SELECT id, campaign_id, sku_id, flash_sale_price, allocated_stock, sold_count, created_at, updated_at
FROM marketing.flash_sale_items
WHERE campaign_id = sqlc.arg(campaign_id);

-- name: ItemCuaNhieuChienDich :many
SELECT id, campaign_id, sku_id, flash_sale_price, allocated_stock, sold_count, created_at, updated_at
FROM marketing.flash_sale_items
WHERE campaign_id = ANY(sqlc.arg(campaign_ids)::uuid[]);
