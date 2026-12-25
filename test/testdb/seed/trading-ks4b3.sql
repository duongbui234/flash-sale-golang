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
--         ca007 user7 049950: mỗi dòng một lý do chặn của bước kiểm giỏ, và hai
--               dòng đổi giá.
--         ca008 user8 049951: 5 SKU của hai shop xen kẽ, không theo thứ tự SKU, đủ
--               kho; giá cũ, thiếu tên shop, sku_info khó.
--         ca009 user9 049952: một dòng có sku_info NULL.
--         ca010 user10 049953: hai dòng cùng SKU f0018 ×3 trên kho 5 (qua bước
--               kiểm, thua lúc giữ kho), ví rỗng.
--   SKU: f0001–f0006 đúng giá trong giỏ; f0011 tắt; f0012 sản phẩm xoá; f0013
--         shop c0004 tắt; f0014 hết hàng; f0015 còn 3; f0016 giá tăng; f0017
--         không có dòng kho; f0021–f0025 của user8.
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
--   Nhóm 94<k>, đơn a4<k><số>: POST /payments. Tổng tiền 1000xx là kịch bản của
--   cổng MoMo giả (replaydiff.MoCongGia). Đơn tạo lúc: m 03:04:00; c 03:00:00;
--   n đúng bây giờ - 30 s (hai hạn bằng nhau); h đúng hạn 15'30"; i hạn + 1 ms.
--     001 một đơn; 002 hai đơn lẻ tiền; 004 bốn đơn; 005 mã đơn có dấu.
--     010..015 các lỗi theo thứ tự kiểm; 016 có đơn của người khác; 017 USD.
--     1xx đơn cho cổng giả; 2xx payment MOMO PENDING cho cổng giả.
--     301 payment FAILED; 302 EXPIRED; 303 PENDING hạn vượt hạn đơn, returnUrl là
--     số; 304 PENDING đã quá hạn, metadata NULL; 305 MOCK PENDING; 306 returnUrl null.
--   Khoá idempotency của USER trên nhóm 94001: dang-chay-moi (giữ 29,999 s),
--   dang-chay-cu (30 s), da-xong.
--   expired_at không trùng nhau (payment d01001 hết hạn đúng 03:14:05.678, cái khác
--   sớm hơn): cron sắp theo expired_at không khoá phụ, dòng trùng giờ ra theo plan
--   mà Postgres chọn.
-- TRUNCATE (không DELETE) các bảng được dump: truy vấn không ORDER BY đi theo vị
-- trí vật lý trên heap; DELETE để lại chỗ trống mà hai database tái dùng khác nhau.
-- RESTART IDENTITY: platform.outbox_events.id là dãy số. zz_hong: trigger thử của
-- payment-expiry-hong.sql.
DROP TRIGGER IF EXISTS zz_hong ON trading.orders;
-- Ví voucher, saga và audit lấy id từ dãy riêng: Go và Nest ghi chúng vào lúc khác
-- nhau (ID-044; saga và audit chạy nền ở Nest), id chung dãy sẽ làm lệch id của mọi
-- bảng ghi sau.
CREATE SEQUENCE IF NOT EXISTS public.thu_phu_seq;
ALTER SEQUENCE public.thu_phu_seq RESTART;
CREATE OR REPLACE FUNCTION public.thu_uuid_phu() RETURNS uuid LANGUAGE sql AS
  $$ SELECT ('01b00000-0000-7000-8000-' || lpad(to_hex(nextval('public.thu_phu_seq')), 12, '0'))::uuid $$;
ALTER TABLE marketing.voucher_wallets ALTER COLUMN id SET DEFAULT public.thu_uuid_phu();
ALTER TABLE trading.saga_states ALTER COLUMN id SET DEFAULT public.thu_uuid_phu();
ALTER TABLE platform.audit_logs ALTER COLUMN id SET DEFAULT public.thu_uuid_phu();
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

INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0004', '5b2c0000-0000-7000-8000-000000049955', 'Shop Tắt', NULL, NULL, 0, 0, '2026-01-04 00:00:00', '2026-01-04 00:00:00');
INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000e000' || n)::uuid, ('01900000-0000-7000-8000-0000000c000' || shop)::uuid, 'Sản phẩm ' || n, 'sp-4b3-' || n, 1, xoa,
       '2026-03-01 00:00:00', '2026-03-01 00:00:00' FROM (VALUES (1, 1, 0), (2, 2, 0), (3, 1, 1), (4, 4, 0)) AS v(n, shop, xoa);
WITH sku (n, sp, gia, tt, tong, giu) AS (VALUES
 ('01', 1, 100000::numeric, 1, 50, 0), ('02', 2, 250001, 1, 50, 3), ('03', 1, 99000, 1, 50, 0), ('04', 2, 150000, 1, 50, 0), ('05', 1, 120000.5, 1, 50, 0), ('06', 1, 50000, 1, 50, 0),
 ('11', 1, 1000, 0, 50, 0), ('12', 3, 1000, 1, 50, 0), ('13', 4, 1000, 1, 50, 0), ('14', 1, 1000, 1, 5, 5), ('15', 1, 1000, 1, 5, 2), ('16', 1, 1500.25, 1, 50, 0), ('17', 1, 1000, 1, NULL, NULL),
 ('18', 1, 7000, 1, 5, 0), ('21', 1, 11, 1, 50, 0), ('22', 2, 22, 1, 50, 0), ('23', 1, 33.3333, 1, 50, 0), ('24', 2, 44, 1, 4, 0), ('25', 1, 55, 1, 50, 0)
), them AS (
 INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status)
 SELECT ('01900000-0000-7000-8000-0000000f00' || n)::uuid, ('01900000-0000-7000-8000-0000000e000' || sp)::uuid, 'S' || n, gia, gia, '{}', tt FROM sku ORDER BY n
 RETURNING id
)
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-0000000f10' || n)::uuid, ('01900000-0000-7000-8000-0000000f00' || n)::uuid, tong, giu, '2026-03-01 00:00:00', '2026-03-01 00:00:00'
FROM sku WHERE tong IS NOT NULL ORDER BY n;

INSERT INTO trading.carts (id, user_id, session_id, status, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000ca001', '5b2c0000-0000-7000-8000-000000049941', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00.123'),
 ('01900000-0000-7000-8000-0000000ca003', '5b2c0000-0000-7000-8000-000000049942', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca004', '5b2c0000-0000-7000-8000-000000049943', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca005', '5b2c0000-0000-7000-8000-000000049948', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca006', '5b2c0000-0000-7000-8000-000000049949', NULL, 'CHECKOUT', '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca007', '5b2c0000-0000-7000-8000-000000049950', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca008', '5b2c0000-0000-7000-8000-000000049951', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca009', '5b2c0000-0000-7000-8000-000000049952', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00'),
 ('01900000-0000-7000-8000-0000000ca010', '5b2c0000-0000-7000-8000-000000049953', NULL, 'ACTIVE',   '2026-11-01 09:00:00', '2026-11-01 09:00:00');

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

INSERT INTO trading.cart_items (id, cart_id, shop_id, shop_name, sku_id, sku_info, product_img, price, quantity, is_selected, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-00000000b' || b)::uuid, ('01900000-0000-7000-8000-0000000ca' || c)::uuid,
       ('01900000-0000-7000-8000-0000000c000' || s)::uuid, ten, ('01900000-0000-7000-8000-0000000f00' || sku)::uuid,
       info::jsonb, anh, gia, so, true, 0, '2026-11-01 09:00:00', '2026-11-01 09:00:00'
FROM (VALUES ('701', '007', 1, 'Shop 1', '11', '{}', NULL, 1000::numeric, 1), ('702', '007', 1, 'Shop 1', '99', '{}', NULL, 1000, 1), ('703', '007', 1, 'Shop 1', '12', '{}', NULL, 1000, 1),
             ('704', '007', 4, 'Shop 4', '13', '{}', NULL, 1000, 1), ('705', '007', 1, 'Shop 1', '14', '{}', NULL, 1000, 1), ('706', '007', 1, 'Shop 1', '15', '{}', NULL, 1000, 4),
             ('707', '007', 1, 'Shop 1', '16', '{}', NULL, 1500, 1), ('708', '007', 1, 'Shop 1', '17', '{}', NULL, 1000, 1), ('709', '007', 1, 'Shop 1', '15', '{}', NULL, 1000.5, 3),
             ('801', '008', 2, NULL, '24', '{"10": 1, "2": 2, "n": 1.0, "lon": 12345678901234567890, "<b>": "&"}', 'http://a/"anh"?x=<1>&y=2', 44, 4),
             ('802', '008', 1, 'Shop <b>"Một"</b>', '25', '{"Màu": "Đỏ"}', '', 50, 2), ('803', '008', 2, 'tên sau', '22', '[1, null]', NULL, 22, 1),
             ('804', '008', 1, NULL, '21', '"chuỗi"', 'anh', 11, 3), ('805', '008', 1, 'x', '23', '{}', NULL, 33.3333, 7),
             ('901', '009', 1, 'Shop 1', '01', NULL, NULL, 100000, 1),
             ('a01', '010', 2, 'Shop 2', '02', '{}', NULL, 250001, 1), ('a02', '010', 1, 'Shop 1', '18', '{}', NULL, 7000, 3), ('a03', '010', 1, 'Shop 1', '18', '{}', NULL, 7000, 3)
     ) AS v(b, c, s, ten, sku, info, anh, gia, so);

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
        CASE WHEN tt IN ('COMPLETED', 'REFUNDED') THEN 'CU-' || c || k END, tt::trading."PaymentStatus",
        het_han::timestamp(3) - (c * 100 + k::int - 101) * interval '1 second', meta::jsonb, 3, '2026-11-14 03:00:00', '2026-11-14 03:00:00'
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

WITH nhom (k, don) AS (VALUES
 ('001', 'PENDING:250000:VND:m'),
 ('002', 'PENDING:100000.5:VND:c,PENDING:99999.25:VND:m'),
 ('004', 'PENDING:1:VND:m,PENDING:2:VND:n,PENDING:3:VND:m,PENDING:4:VND:m'),
 ('005', 'PENDING:12345678901234.5678:VND:n'),
 ('010', 'PENDING:1:VND:h,CANCELLED:1:USD:m'),
 ('011', 'PENDING:1:USD:h,PENDING:1:VND:m,PENDING:1:USD:m'),
 ('012', 'PENDING:1:VND:h,PENDING:1:VND:m'),
 ('013', 'PENDING:1:VND:i'),
 ('014', 'PENDING:0:VND:m'),
 ('015', 'PENDING:1:VND:m:khac'),
 ('016', 'PENDING:7:VND:m,PENDING:9:USD:h:khac'),
 ('017', 'PENDING:12.5:USD:m'),
 ('101', 'PENDING:100001:VND:m'), ('102', 'PENDING:100002:VND:m'), ('103', 'PENDING:100003:VND:m'), ('104', 'PENDING:100004:VND:m'),
 ('105', 'PENDING:100005:VND:m'), ('106', 'PENDING:100006:VND:m'), ('107', 'PENDING:100007:VND:m'), ('108', 'PENDING:100008:VND:m'),
 ('141', 'PENDING:100041:VND:m'), ('142', 'PENDING:100042:VND:m'), ('143', 'PENDING:100043:VND:m'), ('150', 'PENDING:100500:VND:m'),
 ('201', 'PENDING:1:VND:m'), ('202', 'PENDING:1:VND:m'), ('203', 'PENDING:1:VND:m'), ('204', 'PENDING:1:VND:m'), ('205', 'PENDING:1:VND:m'),
 ('241', 'PENDING:1:VND:m'), ('242', 'PENDING:1:VND:m'), ('243', 'PENDING:1:VND:m'), ('250', 'PENDING:1:VND:m'),
 ('301', 'PENDING:5:VND:m'), ('302', 'PENDING:5:VND:m'), ('303', 'PENDING:5:VND:c'), ('304', 'PENDING:5:VND:m'), ('305', 'PENDING:5:VND:m'), ('306', 'PENDING:5:VND:m')
), pay (k, cong, tt, tien, te, het_han, meta) AS (VALUES
 ('201', 'MOMO', 'PENDING', 100001::numeric, 'VND', '2026-11-14 03:19:00', NULL), ('202', 'MOMO', 'PENDING', 100002, 'VND', '2026-11-14 03:19:00', NULL),
 ('203', 'MOMO', 'PENDING', 100003, 'VND', '2026-11-14 03:19:00', NULL), ('204', 'MOMO', 'PENDING', 100004, 'VND', '2026-11-14 03:19:00', NULL),
 ('205', 'MOMO', 'PENDING', 100005, 'VND', '2026-11-14 03:19:00', NULL), ('241', 'MOMO', 'PENDING', 100041, 'VND', '2026-11-14 03:19:00', NULL),
 ('242', 'MOMO', 'PENDING', 100042, 'VND', '2026-11-14 03:19:00', NULL), ('243', 'MOMO', 'PENDING', 100043, 'VND', '2026-11-14 03:19:00', NULL),
 ('250', 'MOMO', 'PENDING', 100500, 'VND', '2026-11-14 03:19:00', NULL),
 ('301', 'VNPAY', 'FAILED', 5, 'VND', '2026-11-14 03:19:00', NULL), ('302', 'MOMO', 'EXPIRED', 5, 'VND', '2026-11-14 03:03:00', NULL),
 ('303', 'VNPAY', 'PENDING', 5, 'VND', '2026-11-14 04:00:00', '{"returnUrl": 5}'), ('304', 'VNPAY', 'PENDING', 5, 'VND', '2026-11-14 03:03:00', NULL),
 ('305', 'MOCK', 'PENDING', 6.5, 'VND', '2026-11-14 03:19:00', '{"returnUrl": "http://cu/x"}'), ('306', 'VNPAY', 'PENDING', 5, 'USD', '2026-11-14 03:19:00', '{"returnUrl": null}')
), them_pay AS (
 INSERT INTO trading.payments (id, group_id, user_id, amount, currency_code, provider, status, expired_at, metadata, version, created_at, updated_at)
 SELECT ('01900000-0000-7000-8000-000000d04' || k)::uuid, ('01900000-0000-7000-8000-000000094' || k)::uuid, '5b2c0000-0000-7000-8000-000000049941', tien, te,
        cong::trading."PaymentProvider", tt::trading."PaymentStatus", het_han::timestamp(3) - k::int * interval '1 millisecond', meta::jsonb, 0, '2026-11-14 03:02:03.004', '2026-11-14 03:02:03.004'
 FROM pay ORDER BY k
)
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, currency_code, shipping_address, status, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000a4' || k || o)::uuid, CASE k WHEN '005' THEN 'ĐƠN <b>"4B3"</b> & 50% +1' ELSE 'ORD-4B3-4' || k || o END,
       ('01900000-0000-7000-8000-000000094' || k)::uuid,
       CASE split_part(d, ':', 5) WHEN 'khac' THEN '5b2c0000-0000-7000-8000-000000049945' ELSE '5b2c0000-0000-7000-8000-000000049941' END::uuid,
       ('01900000-0000-7000-8000-0000000c000' || (1 + o % 2))::uuid, 'Shop', 1, split_part(d, ':', 2)::numeric, split_part(d, ':', 3), '{}',
       split_part(d, ':', 1)::trading."OrderStatus", 0, t, t
FROM nhom CROSS JOIN LATERAL unnest(string_to_array(don, ',')) WITH ORDINALITY AS u(d, o)
CROSS JOIN LATERAL (SELECT ('2026-11-14 ' || CASE split_part(d, ':', 4) WHEN 'm' THEN '03:04:00' WHEN 'c' THEN '03:00:00' WHEN 'n' THEN '03:03:35.678'
                            WHEN 'h' THEN '02:48:35.678' WHEN 'i' THEN '02:48:35.679' END)::timestamp(3) AS t) AS g
ORDER BY k, o;

INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-00000b' || substr(id::text, 32) || '1')::uuid, id, '01900000-0000-7000-8000-0000000f0001', '{"name": "Áo"}', 1, 1
FROM trading.orders WHERE id::text LIKE '01900000-0000-7000-8000-000000a4%' ORDER BY id;

INSERT INTO platform.idempotency_keys (key, user_id, endpoint, method, request_hash, status, status_code, response_body, locked_at, completed_at, expires_at, created_at)
SELECT khoa, '5b2c0000-0000-7000-8000-000000049941', 'POST /api/v1/payments', 'POST',
       sha256(convert_to('{"groupId":"01900000-0000-7000-8000-000000094001","provider":"VNPAY","returnUrl":"http://localhost:3000/tra"}', 'UTF8')),
       tt::platform."IdempotencyStatus", ma, than::jsonb, giu::timestamp(3), xong::timestamp(3), '2026-11-15 03:00:00', '2026-11-14 03:00:00'
FROM (VALUES ('dang-chay-moi', 'IN_PROGRESS', NULL::int, NULL, '2026-11-14 03:03:35.679', NULL), ('dang-chay-cu', 'IN_PROGRESS', NULL, NULL, '2026-11-14 03:03:35.678', NULL),
             ('da-xong-4b3', 'COMPLETED', 201, '{"paymentId": "cu", "amount": "1"}', NULL, '2026-11-14 03:00:00')) AS v(khoa, tt, ma, than, giu, xong);
