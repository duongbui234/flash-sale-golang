-- db/query/flashsale/flashsale_lich.sql
-- Bộ chạy lịch chiến dịch (SP5 lát 2, ID-047): port flash-sale.processor.ts và
-- flash-sale-reconcile.service.ts của Nest b3212fc, lịch đọc từ DB thay cho BullMQ.
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.inventories (chủ: catalog/stock)

-- name: ChienDichTheoDoi :many
-- Chiến dịch còn việc phải làm: đang hẹn hay đang mở, và vừa kết thúc mà có thể chưa dọn
-- xong Redis.
SELECT id, status::text AS status, start_time, end_time, queue_interval_ms
FROM marketing.flash_sale_campaigns
WHERE status IN ('SCHEDULED', 'PRE_WARMING', 'ACTIVE') OR (status = 'ENDED' AND end_time > sqlc.arg(don_tu)::timestamp(3));

-- name: KhoaChienDichGhi :many
-- SKIP LOCKED: process khác đang làm (hay admin đang sửa) thì bỏ, nhịp sau xem lại. Bên
-- gọi phải kiểm status sau khi có khoá.
SELECT id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms,
       created_by, created_at, updated_at
FROM marketing.flash_sale_campaigns
WHERE id = sqlc.arg(id)
FOR UPDATE SKIP LOCKED;

-- name: KhoaKho :exec
SELECT 1 FROM catalog.inventories WHERE sku_id = ANY(sqlc.arg(skus)::uuid[]) ORDER BY sku_id FOR UPDATE;

-- name: DatTrangThai :exec
UPDATE marketing.flash_sale_campaigns
SET status = sqlc.arg(status)::text::marketing."FlashSaleCampaignStatus", updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id);

-- name: SanPhamCuaCacSku :many
SELECT product_id FROM catalog.product_skus WHERE id = ANY(sqlc.arg(ids)::uuid[]);
