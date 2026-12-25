-- Bước của worker-payment-expiry, trên trading-ks4b3.sql: đơn của payment d02013
-- không huỷ được (trigger thử, seed nền bỏ nó ở cặp sau); ba payment quá hạn kia
-- vẫn phải đóng.
CREATE OR REPLACE FUNCTION public.zz_hong_don() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.id = '01900000-0000-7000-8000-000000a20131' THEN RAISE EXCEPTION 'đơn hỏng (thử)'; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER zz_hong BEFORE UPDATE ON trading.orders FOR EACH ROW EXECUTE FUNCTION public.zz_hong_don();
