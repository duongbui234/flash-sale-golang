-- test/testdb/seed/trading-ks4b4.sql — thao tác đơn của SP4b lát 4
-- (docs/superpowers/plans/2026-12-26-sp4b-lat4-thao-tac-don.md, Task 4). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch bảng trading và catalog rồi nạp lại — chỉ
-- dùng trên database thử. Phiên Redis đi kèm: trading-ks4b4.redis.json.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC.
--
-- Id: 01900000-0000-7000-8000-…: shop 0000000c00NN, SKU 0000000f00NN, đơn
-- 000000a0NNNN, dòng hàng 000000b<đơn><số>, payment 000000d0NNNN, yêu cầu hoàn
-- 000000e0NNNN, nhóm 00000009NNNN.
--
--   Shop: c0001 (SELLER …0a02), c0002 (049944, role USER).
--   Đơn a0<shop><tt>1 của USER 049941, tt = 0 PENDING, 1 PAID, 2 PROCESSING,
--         3 SHIPPED, 4 DELIVERED, 5 COMPLETED, 6 CANCELLED, 7 REFUNDED (a0101 là
--         PENDING của c0001, a0211 là PAID của c0002…); mỗi đơn hai SKU.
--   Ca riêng trên c0001, người mua USER trừ khi ghi khác:
--     a9001 PAID, nhóm có ba payment: hai của USER, một mới hơn của người khác.
--     a9002 PAID, có nhóm mà không payment.      a9003 PAID, không nhóm.
--     a9004 PAID, đã có yêu cầu hoàn PENDING.    a9005 PAID, có yêu cầu REJECTED.
--     a9006 PAID, không người mua.               a9007 PAID, hàng flash sale.
--     a9008 PAID, không dòng hàng.               a9009 PROCESSING, chỉ payment của người khác.
--     a9010 PENDING, payment còn PENDING.        a9011 SHIPPED, không người mua.
--     a9012 PAID, a9013 SHIPPED: của c0002, người mua chính là chủ shop 049944.
--     a9014 PROCESSING, a9015 SHIPPED, version 7, đã có lịch sử.
--   Khoá idempotency của ADMIN trên cả bốn route: dang-chay-moi (giữ 29,999 s),
--   dang-chay-cu (30 s), da-xong; hash của thân {"reason":"cu"}.
-- TRUNCATE và dãy id phụ cho audit: xem đầu trading-ks4b3.sql.
DROP TRIGGER IF EXISTS zz_hong ON trading.orders;
CREATE SEQUENCE IF NOT EXISTS public.thu_phu_seq;
ALTER SEQUENCE public.thu_phu_seq RESTART;
CREATE OR REPLACE FUNCTION public.thu_uuid_phu() RETURNS uuid LANGUAGE sql AS
  $$ SELECT ('01b00000-0000-7000-8000-' || lpad(to_hex(nextval('public.thu_phu_seq')), 12, '0'))::uuid $$;
ALTER TABLE platform.audit_logs ALTER COLUMN id SET DEFAULT public.thu_uuid_phu();
TRUNCATE trading.refund_requests, trading.payment_transactions, trading.payments,
         trading.order_status_histories, trading.order_items, trading.orders,
         trading.cart_items, trading.carts, trading.saga_states,
         catalog.inventory_ledger, platform.outbox_events, platform.idempotency_keys, platform.audit_logs RESTART IDENTITY;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;

INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Một', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0002', '5b2c0000-0000-7000-8000-000000049944', 'Shop <b>Hai</b> & "Đà Nẵng"', NULL, NULL, 1, 0, '2026-01-02 00:00:00', '2026-01-02 00:00:00');
INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, sold_count, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e000' || n)::uuid, ('01900000-0000-7000-8000-0000000c000' || n)::uuid, 'Sản phẩm ' || n, 'sp-4b4-' || n, 1, 0, 10 * n,
       '2026-03-01 00:00:00', '2026-03-01 00:00:00' FROM generate_series(1, 2) n;
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status, sold_count)
SELECT ('01900000-0000-7000-8000-0000000f000' || n)::uuid, ('01900000-0000-7000-8000-0000000e000' || 1 + n / 4)::uuid, 'S' || n, 100000, 100000, '{"Size": "M"}', 1, n
FROM generate_series(1, 5) n;
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000f100' || n)::uuid, ('01900000-0000-7000-8000-0000000f000' || n)::uuid, 100, 50, '2026-03-01 00:00:00', '2026-03-01 00:00:00'
FROM generate_series(1, 5) n;

-- Đơn đủ 8 trạng thái trên hai shop, mỗi đơn một nhóm.
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at, delivered_at)
SELECT ('01900000-0000-7000-8000-000000a0' || shop || tt || '1')::uuid, 'ORD-4B4-' || shop || tt, ('01900000-0000-7000-8000-00000009' || shop || tt || '1')::uuid,
       '5b2c0000-0000-7000-8000-000000049941', ('01900000-0000-7000-8000-0000000c00' || shop)::uuid, 'Shop', 300000, 330000, '{"city": "Hà Nội"}',
       (ARRAY['PENDING', 'PAID', 'PROCESSING', 'SHIPPED', 'DELIVERED', 'COMPLETED', 'CANCELLED', 'REFUNDED'])[tt + 1]::trading."OrderStatus", tt,
       '2026-11-14 03:00:00', '2026-11-14 03:00:00', CASE WHEN tt IN (4, 5) THEN '2026-11-13 00:00:00'::timestamp END
FROM (VALUES ('01'), ('02')) AS s(shop), generate_series(0, 7) tt ORDER BY shop, tt;

INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000a090' || ca)::uuid, 'ORD-4B4-9' || ca, CASE WHEN nhom THEN ('01900000-0000-7000-8000-000000099' || lpad(ca, 3, '0'))::uuid END,
       CASE WHEN nguoi <> '' THEN ('5b2c0000-0000-7000-8000-000000' || nguoi)::uuid END, ('01900000-0000-7000-8000-0000000c00' || shop)::uuid, 'Shop', 300000, 330000,
       '{"city": "Hà Nội"}', tt::trading."OrderStatus", ver, '2026-11-14 03:00:00', '2026-11-14 03:00:00'
FROM (VALUES ('01', 'PAID', true, '049941', '01', 1), ('02', 'PAID', true, '049941', '01', 1), ('03', 'PAID', false, '049941', '01', 1), ('04', 'PAID', true, '049941', '01', 1),
             ('05', 'PAID', true, '049941', '01', 1), ('06', 'PAID', true, '', '01', 1), ('07', 'PAID', true, '049941', '01', 1), ('08', 'PAID', true, '049941', '01', 1),
             ('09', 'PROCESSING', true, '049941', '01', 2), ('10', 'PENDING', true, '049941', '01', 0), ('11', 'SHIPPED', true, '', '01', 3), ('12', 'PAID', true, '049944', '02', 1),
             ('13', 'SHIPPED', true, '049944', '02', 3), ('14', 'PROCESSING', true, '049941', '01', 7), ('15', 'SHIPPED', true, '049941', '01', 7)) AS v(ca, tt, nhom, nguoi, shop, ver) ORDER BY ca;

INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-00000b' || substr(o.id::text, 32) || d)::uuid, o.id, ('01900000-0000-7000-8000-0000000f000' || 3 - d)::uuid,
       CASE WHEN o.order_number = 'ORD-4B4-907' THEN '{"source": "flash-sale", "campaignId": "c1"}' WHEN d = 1 THEN '{"name": "Áo <1>"}' END::jsonb, 100000, d
FROM trading.orders o, generate_series(1, 2) d WHERE o.order_number <> 'ORD-4B4-908' ORDER BY o.id, d;

INSERT INTO trading.payments (id, group_id, user_id, amount, provider, status, expired_at, metadata, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000d0' || id)::uuid, ('01900000-0000-7000-8000-000000099' || nhom)::uuid, ('5b2c0000-0000-7000-8000-000000' || nguoi)::uuid, 330000, 'MOCK',
       tt::trading."PaymentStatus", '2026-11-14 03:15:00', '{}', 0, tao::timestamp, tao::timestamp
FROM (VALUES ('9001', '001', '049941', 'FAILED', '2026-11-14 03:00:01'), ('9002', '001', '049941', 'COMPLETED', '2026-11-14 03:00:02'), ('9003', '001', '049942', 'COMPLETED', '2026-11-14 03:00:03'),
             ('9004', '004', '049941', 'COMPLETED', '2026-11-14 03:00:04'), ('9009', '009', '049942', 'COMPLETED', '2026-11-14 03:00:05'), ('9010', '010', '049941', 'PENDING', '2026-11-14 03:00:06'))
     AS v(id, nhom, nguoi, tt, tao) ORDER BY id;
INSERT INTO trading.payments (id, group_id, user_id, amount, provider, status, expired_at, metadata, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000d0' || shop || tt || '1')::uuid, ('01900000-0000-7000-8000-00000009' || shop || tt || '1')::uuid, '5b2c0000-0000-7000-8000-000000049941', 330000,
       'VNPAY', 'COMPLETED', '2026-11-14 03:15:00', NULL, 1, '2026-11-14 03:00:07', '2026-11-14 03:00:07'
FROM (VALUES ('01'), ('02')) AS s(shop), generate_series(1, 5) tt ORDER BY shop, tt;

INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, status, created_at) VALUES
 ('01900000-0000-7000-8000-000000e09004', '01900000-0000-7000-8000-000000a09004', '5b2c0000-0000-7000-8000-000000049941', 'OTHER', 'có sẵn', 'PENDING', '2026-11-14 03:01:00'),
 ('01900000-0000-7000-8000-000000e09005', '01900000-0000-7000-8000-000000a09005', '5b2c0000-0000-7000-8000-000000049941', 'DAMAGED', 'bị từ chối', 'REJECTED', '2026-11-14 03:01:01');
INSERT INTO trading.order_status_histories (id, order_id, from_status, to_status, reason, changed_by, metadata, created_at)
SELECT ('01900000-0000-7000-8000-000000c0' || ca || '0' || n)::uuid, ('01900000-0000-7000-8000-000000a090' || ca)::uuid, 'PENDING', 'PAID', 'cũ', 'PAYMENT_WEBHOOK', NULL, ('2026-11-14 03:00:0' || n)::timestamp
FROM (VALUES ('14'), ('15')) AS v(ca), generate_series(10, 11) n0, LATERAL (SELECT n0 - 9) AS x(n) ORDER BY 1;

INSERT INTO platform.idempotency_keys (key, user_id, endpoint, method, request_hash, status, status_code, response_body, locked_at, completed_at, expires_at, created_at)
SELECT khoa, '5b2c0000-0000-7000-8000-000000000a01', split_part(r, ' ', 1) || ' /api/v1/orders/:id/' || split_part(r, ' ', 2), split_part(r, ' ', 1),
       sha256(convert_to('{"reason":"cu"}', 'UTF8')), tt::platform."IdempotencyStatus", ma, than::jsonb, giu::timestamp(3), xong::timestamp(3), '2026-11-15 03:00:00', '2026-11-14 03:00:00'
FROM (VALUES ('POST cancel'), ('PATCH confirm'), ('PATCH ship'), ('POST confirm-delivered')) AS e(r),
     (VALUES ('dang-chay-moi', 'IN_PROGRESS', NULL::int, NULL, '2026-11-14 03:03:35.679', NULL), ('dang-chay-cu', 'IN_PROGRESS', NULL, NULL, '2026-11-14 03:03:35.678', NULL),
             ('da-xong', 'COMPLETED', 202, '{"orderId": "cu", "version": 9}', NULL, '2026-11-14 03:00:00')) AS v(khoa, tt, ma, than, giu, xong);
