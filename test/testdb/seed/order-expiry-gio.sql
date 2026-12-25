-- Bước của worker-order-expiry, trên trading-ks4b3.sql: created_at của các đơn không
-- còn trùng nhau. Cron sắp theo created_at không khoá phụ, dòng trùng giờ ra theo
-- plan mà Postgres chọn. Đơn đầu của mỗi mốc giữ nguyên giờ.
UPDATE trading.orders o SET created_at = o.created_at - x.rn * interval '1 millisecond'
FROM (SELECT id, row_number() OVER (PARTITION BY created_at ORDER BY id) - 1 AS rn FROM trading.orders) AS x
WHERE x.id = o.id AND x.rn > 0;
