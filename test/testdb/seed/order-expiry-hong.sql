-- Như order-expiry-gio.sql, thêm trigger thử của payment-expiry-hong.sql (seed nền
-- bỏ nó ở cặp sau): một đơn không huỷ được làm cả lô lùi lại (NB-135).
UPDATE trading.orders o SET created_at = o.created_at - x.rn * interval '1 millisecond'
FROM (SELECT id, row_number() OVER (PARTITION BY created_at ORDER BY id) - 1 AS rn FROM trading.orders) AS x
WHERE x.id = o.id AND x.rn > 0;
CREATE OR REPLACE FUNCTION public.zz_hong_don() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.id = '01900000-0000-7000-8000-000000a20131' THEN RAISE EXCEPTION 'đơn hỏng (thử)'; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER zz_hong BEFORE UPDATE ON trading.orders FOR EACH ROW EXECUTE FUNCTION public.zz_hong_don();
