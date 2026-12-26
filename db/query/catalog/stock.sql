-- db/query/catalog/stock.sql — module catalog/stock (SP4b lát 3): giữ kho khi
-- đặt hàng (StockService.reserveStock của Nest, 3ed244e), chốt đã bán khi đơn hoàn
-- tất (confirmSold, lát 4), trả kho khi huỷ đơn (releaseStock, SP5 lát 2).

-- name: GiuKho :one
-- 0 dòng: hết hàng hay không có dòng kho. updated_at là giờ của DB như Nest.
UPDATE catalog.inventories
SET reserved_stock = reserved_stock + sqlc.arg(so_luong)::int, updated_at = NOW()
WHERE sku_id = sqlc.arg(sku_id)::uuid AND total_stock >= reserved_stock + sqlc.arg(so_luong)::int
RETURNING (total_stock - reserved_stock)::int AS con_lai;

-- name: BanKho :one
-- 0 dòng: đang giữ ít hơn số bán, hay không có dòng kho.
UPDATE catalog.inventories
SET total_stock = total_stock - sqlc.arg(so_luong)::int, reserved_stock = reserved_stock - sqlc.arg(so_luong)::int, updated_at = NOW()
WHERE sku_id = sqlc.arg(sku_id)::uuid AND reserved_stock >= sqlc.arg(so_luong)::int
RETURNING (total_stock - reserved_stock)::int AS con_lai;

-- name: CongDaBanSKU :one
UPDATE catalog.product_skus SET sold_count = sold_count + sqlc.arg(so_luong)::int
WHERE id = sqlc.arg(sku_id)::uuid
RETURNING product_id;

-- name: CongDaBanSanPham :exec
UPDATE catalog.products SET sold_count = sold_count + sqlc.arg(so_luong)::int, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(product_id)::uuid;

-- name: GhiSoKho :execrows
-- 0 dòng: đơn, SKU và loại này đã ghi sổ rồi.
INSERT INTO catalog.inventory_ledger (sku_id, change_type, delta, balance_after, order_id, actor_id, reason, idempotency_key)
VALUES (sqlc.arg(sku_id)::uuid, sqlc.arg(loai)::text::catalog."LedgerChangeType", sqlc.arg(delta)::int, sqlc.arg(con_lai)::int,
        sqlc.arg(order_id)::uuid, sqlc.arg(actor_id)::text, sqlc.arg(reason)::text, sqlc.arg(idempotency_key)::text)
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: TraKho :one
-- Trả hàng của đơn bị huỷ (StockService.releaseStock, SP5 lát 2). 0 dòng: không có
-- dòng kho.
UPDATE catalog.inventories
SET reserved_stock = GREATEST(reserved_stock - sqlc.arg(so_luong)::int, 0), updated_at = NOW()
WHERE sku_id = sqlc.arg(sku_id)::uuid
RETURNING (total_stock - reserved_stock)::int AS con_lai;
