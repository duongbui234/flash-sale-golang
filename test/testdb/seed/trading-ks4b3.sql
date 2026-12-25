-- test/testdb/seed/trading-ks4b3.sql — lõi tiền của SP4b lát 3
-- (docs/superpowers/plans/2026-12-25-sp4b-lat3-loi-tien.md, Task 2). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch bảng trading, voucher, catalog rồi nạp
-- lại — chỉ dùng trên database thử. Phiên Redis đi kèm: trading-ks4b3.redis.json.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC ("bây giờ").
--
--   Shop: c0001 (SELLER …0a02), c0002 (049944), c0003 (049946, không có trong
--         giỏ nào).
--   Giỏ:  ca001 USER 049941: shop 1 100000×2, shop 2 250001×1, shop 1 99000×3
--               KHÔNG chọn, shop 2 150000×1 ⇒ shop 1 200000, shop 2 400001,
--               tổng 600001.
--         —     user2 049945: không có giỏ.
--         ca003 user3 049942: ACTIVE, không chọn dòng nào.
--         ca004 user4 049943: shop 1 giá lẻ cũ 120000.5×3; đã nhận mọi mã.
--         ca005 user5 049948: shop 1 50000×1; ví rỗng.
--         ca006 user6 049949: giỏ CHECKOUT (không ACTIVE).
--   Mã (campaign cp0NN, coupon 0NN); USER và user4 có ví còn hạn trừ khi ghi khác:
--     nền tảng: NT10 10% tối đa 50000; NT125 12.5%; NT33 33.3333%; NTCD 70001;
--       NTTAT tắt; NTHET hết campaign đúng bây giờ; NTSAP bắt đầu bây giờ + 1 ms;
--       NTCP campaign tắt; NTXOA xoá mềm; NTLUOT hết lượt; NTCON còn 1 lượt;
--       NTMIN mức 600001 (vừa đúng); NTMIN1 mức 600002; NTVI chưa ai nhận;
--       NTDUNG ví đã dùng; NTVIHET ví hết hạn đúng bây giờ; 'TẾT 50%' 50%.
--     shop: S1A 1000, S1B 2000 (c0001); S2P 7.77% (c0002); S2CAO mức 400002;
--       S9 (c0003).
--     ship: VC30 30000; VC999 999000; VCIT 10001; VCPT "50%"; VCMIN mức 600002.
--   Payment d0<cổng><tình huống>, cổng 1 VNPAY, 2 MOMO, 3 MOCK; 250000 đồng của
--   USER; mỗi payment một nhóm đơn (đơn a<cổng><tình huống><số>):
--     001 PENDING, hai đơn PENDING; metadata object.  002 COMPLETED.
--     003 FAILED, metadata NULL.   004 EXPIRED, metadata object.  005 REFUNDED.
--     006 PENDING, nhóm rỗng.      007 PENDING, đơn CANCELLED + PENDING + PAID; metadata mảng.
--     008 PENDING, mọi đơn CANCELLED; metadata NULL.  009 EXPIRED, metadata mảng.
--     010 PENDING, 250000.5 đồng, không người mua.    011 FAILED, needsRefund đã gỡ.
--     012 PENDING, một đơn (ca trùng mã giao dịch).   013 PENDING đã quá expired_at.
-- TRUNCATE (không DELETE) các bảng được dump: truy vấn không ORDER BY đi theo vị
-- trí vật lý trên heap; DELETE để lại chỗ trống mà hai database tái dùng khác nhau.
-- RESTART IDENTITY: platform.outbox_events.id là dãy số.
TRUNCATE trading.refund_requests, trading.payment_transactions, trading.payments,
         trading.order_status_histories, trading.order_items, trading.orders,
         trading.cart_items, trading.carts, trading.saga_states,
         marketing.payment_discounts, marketing.voucher_wallets, marketing.coupons, marketing.campaigns,
         catalog.inventory_ledger, platform.outbox_events, platform.idempotency_keys, platform.audit_logs RESTART IDENTITY;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;

INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Một', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0002', '5b2c0000-0000-7000-8000-000000049944', 'Shop <b>Hai</b> & "Đà Nẵng"', NULL, NULL, 1, 0, '2026-01-02 00:00:00', '2026-01-02 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0003', '5b2c0000-0000-7000-8000-000000049946', 'Shop Ba', NULL, NULL, 1, 0, '2026-01-03 00:00:00', '2026-01-03 00:00:00');

INSERT INTO trading.carts (id, user_id, session_id, status, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000ca001', '5b2c0000-0000-7000-8000-000000049941', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00.123'),
 ('01900000-0000-7000-8000-0000000ca003', '5b2c0000-0000-7000-8000-000000049942', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca004', '5b2c0000-0000-7000-8000-000000049943', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca005', '5b2c0000-0000-7000-8000-000000049948', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca006', '5b2c0000-0000-7000-8000-000000049949', NULL, 'CHECKOUT', '2026-11-01 09:00:00', '2026-11-01 09:00:00');

INSERT INTO trading.cart_items (id, cart_id, shop_id, shop_name, sku_id, sku_info, product_img, price, quantity, is_selected, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-00000000b' || b)::uuid, ('01900000-0000-7000-8000-0000000ca' || c)::uuid,
       ('01900000-0000-7000-8000-0000000c000' || s)::uuid, 'Shop ' || s, ('01900000-0000-7000-8000-0000000f00' || sku)::uuid,
       '{"Size": "M"}', NULL, gia, so, chon, 0, ('2026-11-01 09:0' || right(b, 1) || ':00')::timestamp, '2026-11-01 09:00:00'
FROM (VALUES ('001', '001', 1, '01', 100000::numeric, 2, true), ('002', '001', 2, '02', 250001, 1, true),
             ('003', '001', 1, '03', 99000, 3, false),          ('004', '001', 2, '04', 150000, 1, true),
             ('031', '003', 1, '01', 100000, 1, false),
             ('041', '004', 1, '05', 120000.5, 3, true),
             ('051', '005', 1, '06', 50000, 1, true),
             ('061', '006', 1, '01', 100000, 1, true)) AS v(b, c, s, sku, gia, so, chon);

-- Mã: n, code, kind, type, giá trị, mức tối thiểu, tối đa, lượt, đã dùng, shop,
-- bật, xoá, campaign bật, bắt đầu, kết thúc, ví ('co', 'khong', 'dung', 'het').
WITH ma (n, code, kind, type, gia_tri, toi_thieu, toi_da, luot, da_dung, shop, bat, xoa, cp_bat, bat_dau, ket_thuc, vi) AS (VALUES
 ('001', 'NT10',    'DISCOUNT', 'PERCENTAGE',   10::numeric, NULL::numeric, 50000::numeric, 0, 0, NULL::int, true,  0, true,  '2026-01-01'::timestamp, '2027-01-01'::timestamp, 'co'),
 ('002', 'NT125',   'DISCOUNT', 'PERCENTAGE',   12.5,    NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('003', 'NT33',    'DISCOUNT', 'PERCENTAGE',   33.3333, NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('004', 'NTCD',    'DISCOUNT', 'FIXED_AMOUNT', 70001,   NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('005', 'NTTAT',   'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, false, 0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('006', 'NTHET',   'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2026-11-14 03:04:05.678', 'co'),
 ('007', 'NTSAP',   'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-11-14 03:04:05.679', '2027-01-01', 'co'),
 ('008', 'NTCP',    'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, true,  0, false, '2026-01-01', '2027-01-01', 'co'),
 ('009', 'NTXOA',   'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, true,  1, true,  '2026-01-01', '2027-01-01', 'co'),
 ('010', 'NTLUOT',  'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 5, 5, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('011', 'NTCON',   'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 5, 4, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('012', 'NTMIN',   'DISCOUNT', 'FIXED_AMOUNT', 1000,    600001, NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('013', 'NTMIN1',  'DISCOUNT', 'FIXED_AMOUNT', 1000,    600002, NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('014', 'NTVI',    'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'khong'),
 ('015', 'NTDUNG',  'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'dung'),
 ('016', 'NTVIHET', 'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'het'),
 ('017', 'TẾT 50%', 'DISCOUNT', 'PERCENTAGE',   50,      NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('021', 'S1A',     'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, 1,    true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('022', 'S1B',     'DISCOUNT', 'FIXED_AMOUNT', 2000,    NULL,   NULL, 0, 0, 1,    true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('023', 'S2P',     'DISCOUNT', 'PERCENTAGE',   7.77,    NULL,   NULL, 0, 0, 2,    true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('024', 'S2CAO',   'DISCOUNT', 'FIXED_AMOUNT', 1000,    400002, NULL, 0, 0, 2,    true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('025', 'S9',      'DISCOUNT', 'FIXED_AMOUNT', 1000,    NULL,   NULL, 0, 0, 3,    true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('031', 'VC30',    'SHIPPING', 'FIXED_AMOUNT', 30000,   NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('032', 'VC999',   'SHIPPING', 'FIXED_AMOUNT', 999000,  NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('033', 'VCIT',    'SHIPPING', 'FIXED_AMOUNT', 10001,   NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('034', 'VCPT',    'SHIPPING', 'PERCENTAGE',   50,      NULL,   NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co'),
 ('035', 'VCMIN',   'SHIPPING', 'FIXED_AMOUNT', 10000,   600002, NULL, 0, 0, NULL, true,  0, true,  '2026-01-01', '2027-01-01', 'co')
), cp AS (
 INSERT INTO marketing.campaigns (id, name, start_date, end_date, is_active)
 SELECT ('01900000-0000-7000-8000-000000cb0' || n)::uuid, 'Chiến dịch ' || code, bat_dau, ket_thuc, cp_bat FROM ma ORDER BY n
), cu AS (
 INSERT INTO marketing.coupons (id, campaign_id, code, kind, type, discount_value, min_order_value, max_discount, usage_limit, usage_count,
                                per_user_limit, is_active, deleted, shop_id, version, created_at, updated_at)
 SELECT ('01900000-0000-7000-8000-000000cc0' || n)::uuid, ('01900000-0000-7000-8000-000000cb0' || n)::uuid, code,
        kind::marketing."CouponKind", type::marketing."DiscountType", gia_tri, toi_thieu, toi_da, luot, da_dung, 1, bat, xoa,
        ('01900000-0000-7000-8000-0000000c000' || shop)::uuid, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00' FROM ma ORDER BY n
)
INSERT INTO marketing.voucher_wallets (id, user_id, coupon_id, claimed_at, used_at, expires_at)
SELECT ('01900000-0000-7000-8000-000' || u.dau || n)::uuid, u.id::uuid, ('01900000-0000-7000-8000-000000cc0' || n)::uuid,
       '2026-11-01 00:00:00', CASE vi WHEN 'dung' THEN '2026-11-02 00:00:00'::timestamp END,
       CASE vi WHEN 'het' THEN '2026-11-14 03:04:05.678'::timestamp ELSE '2026-12-31 00:00:00' END
FROM ma CROSS JOIN (VALUES ('0000a1', '5b2c0000-0000-7000-8000-000000049941'), ('0000a4', '5b2c0000-0000-7000-8000-000000049943')) AS u(dau, id)
WHERE vi <> 'khong' ORDER BY u.dau, n;

-- Đơn và payment cho webhook. don: trạng thái từng đơn của nhóm.
WITH tinh (k, tt, don, tien, meta, het_han) AS (VALUES
 ('001', 'PENDING',   'PENDING,PENDING',        250000::numeric, '{"returnUrl": "http://localhost:3000/tra?x=1&y=<2>", "n": 1.0, "lon": 12345678901234567890, "2": 1, "10": null}', '2026-11-14 03:14:05.678'),
 ('002', 'COMPLETED', 'PAID',                   250000,   '{"returnUrl": "u"}', '2026-11-14 03:14:05.678'),
 ('003', 'FAILED',    'CANCELLED',              250000,   NULL,                 '2026-11-14 03:14:05.678'),
 ('004', 'EXPIRED',   'CANCELLED,CANCELLED',    250000,   '{"returnUrl": "u", "khoá": "Đà Nẵng"}', '2026-11-14 02:00:00'),
 ('005', 'REFUNDED',  'REFUNDED',               250000,   '{}',                 '2026-11-14 02:00:00'),
 ('006', 'PENDING',   '',                       250000,   NULL,                 '2026-11-14 03:14:05.678'),
 ('007', 'PENDING',   'CANCELLED,PENDING,PAID', 250000,   '[1, {"a": 2}]',      '2026-11-14 03:14:05.678'),
 ('008', 'PENDING',   'CANCELLED',              250000,   NULL,                 '2026-11-14 03:14:05.678'),
 ('009', 'EXPIRED',   'CANCELLED',              250000,   '["x"]',              '2026-11-14 02:00:00'),
 ('010', 'PENDING',   'PENDING',                250000.5, 'null',               '2026-11-14 03:14:05.678'),
 ('011', 'FAILED',    'CANCELLED',              250000,   '{"needsRefund": false, "needsRefundClearedAt": "2026-11-13T00:00:00.000Z"}', '2026-11-14 02:00:00'),
 ('012', 'PENDING',   'PENDING',                250000,   '{}',                 '2026-11-14 03:14:05.678'),
 ('013', 'PENDING',   'PENDING',                250000,   '"chuỗi"',            '2026-11-14 03:00:00')
), pay AS (
 INSERT INTO trading.payments (id, group_id, user_id, amount, refunded_amount, provider, provider_txn_id, status, expired_at, metadata, version, created_at, updated_at)
 SELECT ('01900000-0000-7000-8000-000000d0' || c || k)::uuid, ('01900000-0000-7000-8000-00000009' || c || k)::uuid,
        CASE k WHEN '010' THEN NULL ELSE '5b2c0000-0000-7000-8000-000000049941'::uuid END, tien,
        CASE tt WHEN 'REFUNDED' THEN tien ELSE 0 END, cong::trading."PaymentProvider",
        CASE WHEN tt IN ('COMPLETED', 'REFUNDED') THEN 'CU-' || c || k END, tt::trading."PaymentStatus", het_han::timestamp(3), meta::jsonb,
        3, '2026-11-14 03:00:00', '2026-11-14 03:00:00'
 FROM tinh CROSS JOIN (VALUES (1, 'VNPAY'), (2, 'MOMO'), (3, 'MOCK')) AS g(c, cong) ORDER BY c, k
), don AS (
 SELECT c, k, o, st, ('01900000-0000-7000-8000-000000a' || c || k || o)::uuid AS id
 FROM tinh CROSS JOIN generate_series(1, 3) AS c CROSS JOIN LATERAL unnest(string_to_array(nullif(don, ''), ',')) WITH ORDINALITY AS u(st, o)
), them_don AS (
 INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at)
 SELECT id, 'ORD-4B3-' || c || k || o, ('01900000-0000-7000-8000-00000009' || c || k)::uuid,
        CASE k WHEN '010' THEN NULL ELSE '5b2c0000-0000-7000-8000-000000049941'::uuid END,
        ('01900000-0000-7000-8000-0000000c000' || (1 + o % 2))::uuid, 'Shop', 100000, 100000, '{}', st::trading."OrderStatus", o,
        '2026-11-14 03:00:00', '2026-11-14 03:00:00' FROM don ORDER BY id
)
INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-00000b' || c || k || o || n)::uuid, id, ('01900000-0000-7000-8000-0000000f000' || n)::uuid, '{"name": "Áo"}', 50000, n
FROM don CROSS JOIN generate_series(1, 2) AS n ORDER BY 1;
