-- db/query/flashsale/flashsale_quantri.sql
-- Sáu route quản trị chiến dịch (SP5 lát 3): port flash-sale-campaign.service.ts của Nest
-- b3212fc. Id do DEFAULT uuid_generate_v7() sinh; created_at, updated_at là đồng hồ app.
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: catalog.inventories (chủ: catalog/stock)

-- name: KhoaChienDichCho :exec
-- lockCampaignStatus(tx, id, 'update'): chờ, không SKIP LOCKED.
SELECT 1 FROM marketing.flash_sale_campaigns WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: TaoChienDich :one
INSERT INTO marketing.flash_sale_campaigns (name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size,
                                            queue_interval_ms, created_by, created_at, updated_at)
VALUES (sqlc.arg(name), sqlc.arg(slug), sqlc.arg(start_time), sqlc.arg(end_time), 'DRAFT', sqlc.arg(max_user_per_sku),
        sqlc.arg(queue_batch_size), sqlc.arg(queue_interval_ms), sqlc.arg(created_by), sqlc.arg(luc), sqlc.arg(luc))
RETURNING id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms,
          created_by, created_at, updated_at;

-- name: SuaChienDich :one
-- Cột nào NULL thì giữ nguyên. Giờ ngược thì CHECK của bảng chặn (Nest cũng ra 500).
UPDATE marketing.flash_sale_campaigns
SET name = COALESCE(sqlc.narg(name), name),
    start_time = COALESCE(sqlc.narg(start_time), start_time),
    end_time = COALESCE(sqlc.narg(end_time), end_time),
    max_user_per_sku = COALESCE(sqlc.narg(max_user_per_sku), max_user_per_sku),
    queue_batch_size = COALESCE(sqlc.narg(queue_batch_size), queue_batch_size),
    queue_interval_ms = COALESCE(sqlc.narg(queue_interval_ms), queue_interval_ms),
    updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)
RETURNING id, name, slug, start_time, end_time, status, max_user_per_sku, queue_batch_size, queue_interval_ms,
          created_by, created_at, updated_at;

-- name: SkuDeThem :many
SELECT product_id, price FROM catalog.product_skus WHERE id = sqlc.arg(id);

-- name: GiuSuat :execrows
-- Chuyển suất từ ngân sách sang giữ chỗ. Điều kiện nằm trong UPDATE: hai chiến dịch lấy
-- cùng một ngân sách thì bên sau thấy số đã trừ.
UPDATE catalog.inventories
SET flash_sale_stock = flash_sale_stock - sqlc.arg(suat)::int, flash_sale_reserved = flash_sale_reserved + sqlc.arg(suat)::int,
    is_flash_sale = true, updated_at = sqlc.arg(luc)
WHERE sku_id = sqlc.arg(sku_id) AND flash_sale_stock >= sqlc.arg(suat)::int;

-- name: NganSachConLai :many
SELECT flash_sale_stock FROM catalog.inventories WHERE sku_id = sqlc.arg(sku_id);

-- name: ThemItem :one
INSERT INTO marketing.flash_sale_items (campaign_id, sku_id, flash_sale_price, allocated_stock, created_at, updated_at)
VALUES (sqlc.arg(campaign_id), sqlc.arg(sku_id), sqlc.arg(flash_sale_price), sqlc.arg(allocated_stock), sqlc.arg(luc), sqlc.arg(luc))
RETURNING id, campaign_id, sku_id, flash_sale_price, allocated_stock, sold_count, created_at, updated_at;

-- name: XoaItem :exec
DELETE FROM marketing.flash_sale_items WHERE id = sqlc.arg(id);
