-- db/query/catalog/stock.sql — module catalog/stock (SP4b lát 3): giữ kho khi
-- đặt hàng (StockService.reserveStock của Nest, 3ed244e). Trả kho và chốt đã bán
-- còn ở Nest (consumer stock-reservation, tới SP5).

-- name: GiuKho :one
-- 0 dòng: hết hàng hay không có dòng kho. updated_at là giờ của DB như Nest.
UPDATE catalog.inventories
SET reserved_stock = reserved_stock + sqlc.arg(so_luong)::int, updated_at = NOW()
WHERE sku_id = sqlc.arg(sku_id)::uuid AND total_stock >= reserved_stock + sqlc.arg(so_luong)::int
RETURNING (total_stock - reserved_stock)::int AS con_lai;

-- name: GhiSoKho :exec
INSERT INTO catalog.inventory_ledger (sku_id, change_type, delta, balance_after, order_id, actor_id, reason, idempotency_key)
VALUES (sqlc.arg(sku_id)::uuid, sqlc.arg(loai)::text::catalog."LedgerChangeType", sqlc.arg(delta)::int, sqlc.arg(con_lai)::int,
        sqlc.arg(order_id)::uuid, sqlc.arg(actor_id)::text, sqlc.arg(reason)::text, sqlc.arg(idempotency_key)::text)
ON CONFLICT (idempotency_key) DO NOTHING;
