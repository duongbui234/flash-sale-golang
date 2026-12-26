-- db/query/flashsale/flashsale_kho.sql
-- Giữ kệ kho flash sale khớp với ĐƠN THẬT: port flash-sale-inventory-sync.service.ts và
-- phần đọc đơn của stock-reservation.consumer.ts (Nest b3212fc).
--
-- Số đã bán lấy bằng cách ĐẾM LẠI từ đơn, không cộng trừ theo tin, nên gọi bao nhiêu lần
-- cũng ra một kết quả. Bên gọi phải khoá dòng chiến dịch trước (consumer FOR SHARE, kết
-- thúc FOR UPDATE), để trả suất và kết thúc chiến dịch không đan vào nhau.
-- cross-read: trading.orders (chủ: trading/order)
-- cross-read: trading.order_items (chủ: trading/order)
-- cross-read: catalog.product_skus (chủ: catalog/product)

-- name: KhoaChienDichChiaSe :many
SELECT status::text AS status FROM marketing.flash_sale_campaigns WHERE id = sqlc.arg(id)::text::uuid FOR SHARE;

-- name: NguoiMuaCuaDon :many
SELECT user_id FROM trading.orders WHERE id = sqlc.arg(id)::text::uuid;

-- name: DongCuaDon :many
SELECT sku_id, sku_info FROM trading.order_items WHERE order_id = sqlc.arg(order_id)::text::uuid;

-- name: KhoaItem :many
SELECT sold_count FROM marketing.flash_sale_items
WHERE campaign_id = sqlc.arg(campaign_id) AND sku_id = sqlc.arg(sku_id)
FOR UPDATE;

-- name: DemBanTuDon :one
SELECT COALESCE(SUM(oi.quantity), 0)::int AS so
FROM trading.order_items oi
JOIN trading.orders o ON o.id = oi.order_id
WHERE oi.sku_id = sqlc.arg(sku_id)
  AND oi.sku_info->>'source' = 'flash-sale'
  AND oi.sku_info->>'campaignId' = sqlc.arg(campaign_id)::text
  AND o.status <> 'CANCELLED';

-- name: DatDaBan :exec
UPDATE marketing.flash_sale_items SET sold_count = sqlc.arg(sold_count), updated_at = sqlc.arg(luc)
WHERE campaign_id = sqlc.arg(campaign_id) AND sku_id = sqlc.arg(sku_id);

-- name: ChuyenSuat :execrows
-- Chuyển suất giữa ba ngăn của kệ flash sale; tổng của ba độ lệch luôn bằng 0. 0 dòng:
-- không có dòng kho (Prisma P2025).
UPDATE catalog.inventories
SET flash_sale_stock = flash_sale_stock + sqlc.arg(ngan_sach)::int, flash_sale_reserved = flash_sale_reserved + sqlc.arg(giu)::int,
    flash_sale_sold = flash_sale_sold + sqlc.arg(ban)::int, updated_at = sqlc.arg(luc)
WHERE sku_id = sqlc.arg(sku_id);

-- name: SanPhamCuaSku :many
SELECT product_id FROM catalog.product_skus WHERE id = sqlc.arg(id);
