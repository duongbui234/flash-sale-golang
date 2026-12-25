-- test/testdb/seed/trading-ks4b5.sql — hoàn tiền của SP4b lát 5
-- (docs/superpowers/plans/2026-12-26-sp4b-lat5-hoan-tien.md, Task 5). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch bảng trading, voucher và catalog rồi nạp lại —
-- chỉ dùng trên database thử. Phiên Redis đi kèm: trading-ks4b5.redis.json.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC ("bây giờ").
--
-- Id 01900000-0000-7000-8000-<6 số loại><nhóm 4 số><số 2 số>: nhóm đơn 000009…00,
-- đơn 00000a, payment 00000d…00, yêu cầu hoàn 00000e, giao dịch 00000f. Người mua là
-- USER 049941 trừ khi ghi khác. Mọi nhóm dùng mã VA; nhóm 0001, 0002 thêm mã VB.
--
--   00xx admin hoàn cả payment (MOCK):
--     01 hai đơn PAID, lẻ tiền.  02 DELIVERED, COMPLETED, CANCELLED, mỗi đơn một yêu
--     cầu PENDING.  03 có đơn SHIPPED, DELIVERED.  04 PAID và hai PROCESSING.
--     05 PENDING.  06 FAILED.  07 REFUNDED.  08 thiếu mã giao dịch.  09 mã rỗng.
--     10 đang có lượt hoàn PENDING.  11 COMPLETED đã hoàn hết.  12 đã hoàn một đơn.
--     13 needsRefund: đơn huỷ còn nợ 02, 03; 04 đã hoàn; 05 đang có yêu cầu.
--     14 needsRefund không còn nợ.  15 EXPIRED needsRefund, hai dòng WEBHOOK.
--     16 FAILED needsRefund, không dòng WEBHOOK.  17 EXPIRED, needsRefund là chuỗi.
--     18 metadata mảng.  19 không người mua.  20 nhóm không đơn.
--     21 EXPIRED needsRefund, có đơn PAID.  22 needsRefund, hai đơn huỷ còn nợ, một
--     đơn có yêu cầu PENDING.  23 FAILED needsRefund, WEBHOOK SUCCESS không mã.
--   1<kk> VNPAY, 2<kk> MOMO: một đơn PAID 100000 + kk, kk là kịch bản của cổng hoàn giả
--     (replaydiff.MoCongHoanGia); thêm yêu cầu hoàn trên đơn DELIVERED ở 14<kk>, 24<kk>.
--   015x VNPAY, ngày gốc: 0 URL cũ, 1 URL thiếu ngày, 2 ngày hỏng, 3 không phải URL,
--     4 raw_response mảng, 5 hai dòng CHARGE, 6 tháng 13 ngày 45.
--   026x MOMO mã giao dịch: 0 'abc', 1 '1e3', 2 ' 12 ', 3 quá 2^53, 4 tiền lẻ .5.
--   03xx người mua tạo, huỷ yêu cầu; 04xx admin duyệt, từ chối: xem cột ghi chú.
--   05xx chốt tay lượt hoàn PENDING: xem cột ghi chú.
-- TRUNCATE và dãy id phụ cho audit: xem đầu trading-ks4b3.sql.
DROP TRIGGER IF EXISTS zz_hong ON trading.orders;
CREATE SEQUENCE IF NOT EXISTS public.thu_phu_seq;
ALTER SEQUENCE public.thu_phu_seq RESTART;
CREATE OR REPLACE FUNCTION public.thu_uuid_phu() RETURNS uuid LANGUAGE sql AS
  $$ SELECT ('01b00000-0000-7000-8000-' || lpad(to_hex(nextval('public.thu_phu_seq')), 12, '0'))::uuid $$;
ALTER TABLE platform.audit_logs ALTER COLUMN id SET DEFAULT public.thu_uuid_phu();
CREATE OR REPLACE FUNCTION public.thu_id(loai text, nhom text, so text) RETURNS uuid LANGUAGE sql IMMUTABLE AS
  $$ SELECT ('01900000-0000-7000-8000-' || loai || nhom || so)::uuid $$;
CREATE OR REPLACE FUNCTION public.thu_nguoi(duoi text) RETURNS uuid LANGUAGE sql IMMUTABLE AS
  $$ SELECT CASE WHEN duoi <> '-' THEN ('5b2c0000-0000-7000-8000-000000' || duoi)::uuid END $$;
TRUNCATE trading.refund_requests, trading.payment_transactions, trading.payments,
         trading.order_status_histories, trading.order_items, trading.orders,
         trading.cart_items, trading.carts, trading.saga_states, marketing.payment_discounts, marketing.voucher_wallets, marketing.coupons,
         catalog.inventory_ledger, platform.outbox_events, platform.idempotency_keys, platform.audit_logs RESTART IDENTITY CASCADE;
DELETE FROM marketing.campaigns;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;

INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Một', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00');

-- ── Payment: nhóm, cổng, trạng thái, tiền, đã hoàn, mã giao dịch, metadata, người mua ──
INSERT INTO trading.payments (id, group_id, user_id, amount, refunded_amount, provider, provider_txn_id, status, expired_at, paid_at, metadata, version, created_at, updated_at)
SELECT thu_id('00000d', n, '00'), thu_id('000009', n, '00'), thu_nguoi(coalesce(nguoi, '049941')), tien::numeric, hoan::numeric, cong::trading."PaymentProvider",
       CASE coalesce(ma, '=') WHEN '=' THEN '2820' || n WHEN '-' THEN NULL ELSE ma END, tt::trading."PaymentStatus", '2026-11-01 17:15:01', '2026-11-01 17:01:00', meta::jsonb, 3,
       '2026-11-01 17:00:01.500', '2026-11-01 17:01:00'
FROM (VALUES
 ('0001', 'MOCK', 'COMPLETED', '330000.5', '0', NULL, '{"returnUrl": "u"}', NULL), ('0002', 'MOCK', 'COMPLETED', '300000', '0', NULL, NULL, NULL),
 ('0003', 'MOCK', 'COMPLETED', '3000', '0', NULL, NULL, NULL), ('0004', 'MOCK', 'COMPLETED', '3000', '0', NULL, NULL, NULL),
 ('0005', 'MOCK', 'PENDING', '1000', '0', NULL, NULL, NULL), ('0006', 'MOCK', 'FAILED', '1000', '0', NULL, '{"needsRefund": false}', NULL),
 ('0007', 'MOCK', 'REFUNDED', '1000', '1000', NULL, NULL, NULL), ('0008', 'MOCK', 'COMPLETED', '1000', '0', '-', NULL, NULL),
 ('0009', 'MOCK', 'COMPLETED', '1000', '0', '', NULL, NULL), ('0010', 'MOCK', 'COMPLETED', '3000', '1000', NULL, NULL, NULL),
 ('0011', 'MOCK', 'COMPLETED', '1000', '1000', NULL, NULL, NULL), ('0012', 'MOCK', 'COMPLETED', '300000', '100000', NULL, NULL, NULL),
 ('0013', 'MOCK', 'COMPLETED', '207000', '20000', NULL, '{"giu": [1], "needsRefund": true}', NULL), ('0014', 'MOCK', 'COMPLETED', '30000', '20000', NULL, '{"needsRefund": true}', NULL),
 ('0015', 'MOCK', 'EXPIRED', '80000', '0', '-', '{"needsRefund": true}', NULL), ('0016', 'MOCK', 'FAILED', '1000', '0', NULL, '{"needsRefund": true}', NULL),
 ('0017', 'MOCK', 'EXPIRED', '1000', '0', NULL, '{"needsRefund": "true"}', NULL), ('0018', 'MOCK', 'COMPLETED', '1000', '0', NULL, '[{"needsRefund": true}]', NULL),
 ('0019', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, '-'), ('0020', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL),
 ('0021', 'MOCK', 'EXPIRED', '3000', '0', '-', '{"needsRefund": true}', NULL), ('0022', 'MOCK', 'COMPLETED', '100000', '0', NULL, '{"needsRefund": true}', NULL),
 ('0023', 'MOCK', 'FAILED', '1000', '0', NULL, '{"needsRefund": true}', NULL),
 ('0150', 'VNPAY', 'COMPLETED', '100000', '0', NULL, NULL, NULL), ('0151', 'VNPAY', 'COMPLETED', '100000', '0', NULL, NULL, NULL), ('0152', 'VNPAY', 'COMPLETED', '100000', '0', NULL, NULL, NULL),
 ('0153', 'VNPAY', 'COMPLETED', '100000', '0', NULL, NULL, NULL), ('0154', 'VNPAY', 'COMPLETED', '100000', '0', NULL, NULL, NULL), ('0155', 'VNPAY', 'COMPLETED', '100000', '0', NULL, NULL, NULL),
 ('0156', 'VNPAY', 'COMPLETED', '100000', '0', NULL, NULL, NULL),
 ('0260', 'MOMO', 'COMPLETED', '100000', '0', 'abc', NULL, NULL), ('0261', 'MOMO', 'COMPLETED', '100000', '0', '1e3', NULL, NULL), ('0262', 'MOMO', 'COMPLETED', '100000', '0', ' 12 ', NULL, NULL),
 ('0263', 'MOMO', 'COMPLETED', '100000', '0', '12345678901234567890', NULL, NULL), ('0264', 'MOMO', 'COMPLETED', '99999.5', '0', NULL, NULL, NULL),
 ('0301', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0302', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0303', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL),
 ('0304', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0305', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0308', 'MOCK', 'PENDING', '1000', '0', NULL, NULL, NULL),
 ('0309', 'MOCK', 'REFUNDED', '1000', '1000', NULL, NULL, NULL), ('0310', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, '049942'), ('0311', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL),
 ('0312', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0313', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0314', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL),
 ('0315', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0316', 'MOCK', 'COMPLETED', '2000', '1000', NULL, NULL, NULL), ('0317', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, '049942'),
 ('0318', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, '-'), ('0319', 'MOCK', 'COMPLETED', '2000', '1000', NULL, NULL, NULL),
 ('0401', 'MOCK', 'COMPLETED', '1000.5', '0', NULL, NULL, NULL), ('0402', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0403', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL),
 ('0404', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0405', 'MOCK', 'REFUNDED', '1000', '1000', NULL, NULL, NULL), ('0406', 'MOCK', 'EXPIRED', '1000', '0', NULL, '{"needsRefund": true}', NULL),
 ('0407', 'MOCK', 'EXPIRED', '1000', '0', NULL, NULL, NULL), ('0412', 'MOCK', 'COMPLETED', '2000', '1000', NULL, NULL, NULL), ('0413', 'MOCK', 'COMPLETED', '2000', '1500', NULL, NULL, NULL),
 ('0414', 'MOCK', 'COMPLETED', '2000', '1000', NULL, NULL, NULL), ('0416', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL), ('0417', 'MOCK', 'COMPLETED', '1000', '0', NULL, NULL, NULL),
 ('0418', 'MOCK', 'COMPLETED', '1000', '0', '-', NULL, NULL), ('0419', 'MOCK', 'FAILED', '1000', '0', NULL, '{"needsRefund": true}', NULL),
 ('0501', 'MOCK', 'COMPLETED', '3000', '1000', NULL, NULL, NULL), ('0502', 'VNPAY', 'COMPLETED', '1000', '1000', NULL, NULL, NULL), ('0503', 'MOMO', 'COMPLETED', '1000', '1000', NULL, NULL, NULL),
 ('0504', 'MOCK', 'COMPLETED', '3000', '1000', NULL, '{"needsRefund": true}', NULL), ('0505', 'MOCK', 'COMPLETED', '3000', '2000', NULL, NULL, NULL), ('0506', 'MOCK', 'COMPLETED', '9000', '7000', NULL, NULL, NULL),
 ('0507', 'MOCK', 'COMPLETED', '1000', '1000', NULL, NULL, NULL), ('0508', 'MOCK', 'COMPLETED', '1000', '1000', NULL, NULL, NULL), ('0509', 'MOCK', 'EXPIRED', '1000', '1000', NULL, '{"needsRefund": true}', NULL),
 ('0510', 'MOCK', 'COMPLETED', '1000', '1000', NULL, NULL, '-'), ('0511', 'MOCK', 'COMPLETED', '2000', '500', NULL, NULL, NULL)
) AS v(n, cong, tt, tien, hoan, ma, meta, nguoi) ORDER BY n;
-- Payment mới hơn của cùng nhóm thắng payment cũ.
INSERT INTO trading.payments (id, group_id, user_id, amount, provider, status, expired_at, version, created_at, updated_at) VALUES
 (thu_id('00000d', '0311', '01'), thu_id('000009', '0311', '00'), thu_nguoi('049941'), 1000, 'VNPAY', 'FAILED', '2026-11-02 17:15:01', 1, '2026-11-02 17:00:01', '2026-11-02 17:00:01');
INSERT INTO trading.payments (id, group_id, user_id, amount, provider, provider_txn_id, status, expired_at, version, created_at, updated_at)
SELECT thu_id('00000d', loai || lpad(kk::text, 2, '0'), '00'), thu_id('000009', loai || lpad(kk::text, 2, '0'), '00'), thu_nguoi('049941'), 100000 + kk, cong::trading."PaymentProvider",
       '2820' || loai || lpad(kk::text, 2, '0'), 'COMPLETED', '2026-11-01 17:15:01', 3, '2026-11-01 17:00:01.500', '2026-11-01 17:01:00'
FROM (VALUES ('10', 'VNPAY'), ('20', 'MOMO'), ('14', 'VNPAY'), ('24', 'MOMO')) AS l(loai, cong), generate_series(0, 39) kk ORDER BY loai, kk;

-- ── Đơn: nhóm, số, trạng thái, tiền, giao lúc, người mua ──
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at, delivered_at)
SELECT thu_id('00000a', n, so), 'ORD-4B5-' || n || so, CASE WHEN n NOT IN ('0306', '0415') THEN thu_id('000009', n, '00') END, thu_nguoi(coalesce(nguoi, '049941')),
       '01900000-0000-7000-8000-0000000c0001', 'Shop', tien::numeric, tien::numeric, '{"city": "Hà Nội"}', tt::trading."OrderStatus", 2, '2026-11-01 17:00:00', '2026-11-01 17:00:00',
       CASE giao WHEN '=' THEN '2026-11-13 00:00:00' WHEN '-' THEN NULL ELSE giao END::timestamp(3)
FROM (VALUES
 ('0001', '01', 'PAID', '200000', '-', NULL), ('0001', '02', 'PAID', '130000.5', '-', NULL),
 ('0002', '01', 'DELIVERED', '100000.5', '=', NULL), ('0002', '02', 'COMPLETED', '99999.5', '=', NULL), ('0002', '03', 'CANCELLED', '100000', '-', NULL),
 ('0003', '01', 'SHIPPED', '1000', '-', NULL), ('0003', '02', 'PAID', '1000', '-', NULL), ('0003', '03', 'DELIVERED', '1000', '=', NULL),
 ('0004', '01', 'PAID', '1000', '-', NULL), ('0004', '02', 'PROCESSING', '1000', '-', NULL), ('0004', '03', 'PROCESSING', '1000', '-', NULL),
 ('0005', '01', 'PENDING', '1000', '-', NULL), ('0006', '01', 'CANCELLED', '1000', '-', NULL), ('0007', '01', 'REFUNDED', '1000', '-', NULL),
 ('0008', '01', 'PAID', '1000', '-', NULL), ('0009', '01', 'PAID', '1000', '-', NULL), ('0010', '01', 'DELIVERED', '1000', '=', NULL), ('0010', '02', 'PAID', '2000', '-', NULL),
 ('0011', '01', 'PAID', '1000', '-', NULL), ('0012', '01', 'REFUNDED', '100000', '=', NULL), ('0012', '02', 'PAID', '200000', '-', NULL),
 ('0013', '01', 'PAID', '100000', '-', NULL), ('0013', '02', 'CANCELLED', '50000', '-', NULL), ('0013', '03', 'CANCELLED', '30000', '-', NULL), ('0013', '04', 'CANCELLED', '20000', '-', NULL),
 ('0013', '05', 'CANCELLED', '7000', '-', NULL), ('0014', '01', 'SHIPPED', '10000', '-', NULL), ('0014', '02', 'CANCELLED', '20000', '-', NULL),
 ('0015', '01', 'CANCELLED', '50000', '-', NULL), ('0015', '02', 'CANCELLED', '30000', '-', NULL), ('0016', '01', 'CANCELLED', '1000', '-', NULL), ('0017', '01', 'CANCELLED', '1000', '-', NULL),
 ('0018', '01', 'PAID', '1000', '-', NULL), ('0019', '01', 'PAID', '1000', '-', '-'), ('0021', '01', 'PAID', '1000', '-', NULL), ('0021', '02', 'CANCELLED', '2000', '-', NULL),
 ('0022', '01', 'CANCELLED', '30000', '-', NULL), ('0022', '02', 'CANCELLED', '70000', '-', NULL), ('0023', '01', 'CANCELLED', '1000', '-', NULL),
 ('0150', '01', 'PAID', '100000', '-', NULL), ('0151', '01', 'PAID', '100000', '-', NULL), ('0152', '01', 'PAID', '100000', '-', NULL), ('0153', '01', 'PAID', '100000', '-', NULL),
 ('0154', '01', 'PAID', '100000', '-', NULL), ('0155', '01', 'PAID', '100000', '-', NULL), ('0156', '01', 'PAID', '100000', '-', NULL),
 ('0260', '01', 'PAID', '100000', '-', NULL), ('0261', '01', 'PAID', '100000', '-', NULL), ('0262', '01', 'PAID', '100000', '-', NULL), ('0263', '01', 'PAID', '100000', '-', NULL), ('0264', '01', 'PAID', '99999.5', '-', NULL),
 ('0301', '01', 'DELIVERED', '1000', '2026-11-07 03:04:05.678', NULL), ('0302', '01', 'DELIVERED', '1000', '2026-11-07 03:04:05.677', NULL), ('0303', '01', 'DELIVERED', '1000', '-', NULL),
 ('0304', '01', 'SHIPPED', '1000', '-', NULL), ('0305', '01', 'COMPLETED', '1000', '=', NULL), ('0306', '01', 'DELIVERED', '1000', '=', NULL), ('0307', '01', 'DELIVERED', '1000', '=', NULL),
 ('0308', '01', 'DELIVERED', '1000', '=', NULL), ('0309', '01', 'DELIVERED', '1000', '=', NULL), ('0310', '01', 'DELIVERED', '1000', '=', NULL), ('0311', '01', 'DELIVERED', '1000', '=', NULL),
 ('0312', '01', 'DELIVERED', '1000', '=', NULL), ('0313', '01', 'DELIVERED', '1000', '=', NULL), ('0314', '01', 'DELIVERED', '1000', '=', NULL), ('0315', '01', 'DELIVERED', '1000', '=', NULL),
 ('0316', '01', 'DELIVERED', '1000', '=', NULL), ('0316', '02', 'DELIVERED', '1000', '=', NULL), ('0317', '01', 'DELIVERED', '1000', '=', '049942'), ('0318', '01', 'DELIVERED', '1000', '=', '-'),
 ('0319', '01', 'DELIVERED', '1000', '=', NULL), ('0319', '02', 'DELIVERED', '1000', '=', NULL),
 ('0401', '01', 'DELIVERED', '1000.5', '=', NULL), ('0402', '01', 'DELIVERED', '1000', '2026-11-01 00:00:00', NULL), ('0403', '01', 'CANCELLED', '1000', '2026-10-01 00:00:00', NULL),
 ('0404', '01', 'DELIVERED', '1000', '=', NULL), ('0405', '01', 'DELIVERED', '1000', '=', NULL), ('0406', '01', 'CANCELLED', '1000', '-', NULL), ('0407', '01', 'DELIVERED', '1000', '=', NULL),
 ('0412', '01', 'DELIVERED', '1000', '=', NULL), ('0412', '02', 'DELIVERED', '1000', '=', NULL), ('0413', '01', 'DELIVERED', '1000', '=', NULL), ('0414', '01', 'CANCELLED', '1000', '-', NULL),
 ('0414', '02', 'PAID', '1000', '-', NULL), ('0415', '01', 'DELIVERED', '1000', '=', NULL), ('0416', '01', 'DELIVERED', '1000', '=', NULL), ('0417', '01', 'DELIVERED', '1000', '=', NULL),
 ('0418', '01', 'DELIVERED', '1000', '=', NULL), ('0419', '01', 'DELIVERED', '1000', '=', NULL),
 ('0501', '01', 'DELIVERED', '1000', '=', NULL), ('0501', '02', 'DELIVERED', '2000', '=', NULL), ('0502', '01', 'PAID', '1000', '-', NULL), ('0503', '01', 'PAID', '1000', '-', NULL),
 ('0504', '01', 'PAID', '2000', '-', NULL), ('0504', '02', 'CANCELLED', '1000', '-', NULL), ('0505', '01', 'DELIVERED', '3000', '=', NULL), ('0506', '01', 'DELIVERED', '9000', '=', NULL),
 ('0507', '01', 'PROCESSING', '1000', '-', NULL), ('0508', '01', 'DELIVERED', '1000', '=', NULL), ('0509', '01', 'CANCELLED', '1000', '-', NULL), ('0510', '01', 'PAID', '1000', '-', '-'),
 ('0511', '01', 'PAID', '2000', '-', NULL)
) AS v(n, so, tt, tien, giao, nguoi) ORDER BY n, so;
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, version, created_at, updated_at, delivered_at)
SELECT thu_id('00000a', loai || lpad(kk::text, 2, '0'), '01'), 'ORD-4B5-' || loai || lpad(kk::text, 2, '0'), thu_id('000009', loai || lpad(kk::text, 2, '0'), '00'), thu_nguoi('049941'),
       '01900000-0000-7000-8000-0000000c0001', 'Shop', 100000 + kk, 100000 + kk, '{"city": "Hà Nội"}', tt::trading."OrderStatus", 2, '2026-11-01 17:00:00', '2026-11-01 17:00:00', giao::timestamp(3)
FROM (VALUES ('10', 'PAID', NULL), ('20', 'PAID', NULL), ('14', 'DELIVERED', '2026-11-13 00:00:00'), ('24', 'DELIVERED', '2026-11-13 00:00:00')) AS l(loai, tt, giao), generate_series(0, 39) kk ORDER BY loai, kk;
INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-00000b' || substr(id::text, 31))::uuid, id, '01900000-0000-7000-8000-0000000f0001', '{"name": "Áo <1>"}', total_price, 1 FROM trading.orders ORDER BY id;

-- ── Yêu cầu hoàn: nhóm, số đơn, trạng thái, lý do, payment ('=' của nhóm, '-' NULL) ──
INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, evidence_urls, status, admin_note, payment_id, created_at, processed_at)
SELECT thu_id('00000e', n, coalesce(yc, so)), thu_id('00000a', n, so), thu_nguoi(CASE n WHEN '0317' THEN '049942' ELSE '049941' END), 'DAMAGED', lydo, ARRAY['https://a.vn/1.png'], tt::trading."RefundRequestStatus",
       CASE WHEN tt = 'REJECTED' THEN 'cũ' END, CASE pay WHEN '=' THEN thu_id('00000d', n, '00') WHEN '-' THEN NULL ELSE thu_id('00000d', pay, '00') END, '2026-11-13 01:00:00',
       CASE WHEN tt <> 'PENDING' THEN '2026-11-13 02:00:00'::timestamp END
FROM (VALUES
 ('0002', '01', NULL, 'PENDING', 'rách "vai" <b>', '='), ('0002', '02', NULL, 'PENDING', 'sai màu', '='), ('0002', '03', NULL, 'PENDING', 'đổi ý', '='),
 ('0013', '05', NULL, 'PENDING', 'đổi ý', '='), ('0022', '02', NULL, 'PENDING', 'đổi ý', '='),
 ('0312', '01', NULL, 'PENDING', 'hỏng', '='), ('0313', '01', NULL, 'APPROVED', 'hỏng', '='), ('0314', '01', NULL, 'REJECTED', 'hỏng', '='), ('0315', '01', NULL, 'CANCELLED', 'hỏng', '='),
 ('0317', '01', NULL, 'PENDING', 'hỏng', '='),
 ('0401', '01', NULL, 'PENDING', 'hỏng', '='), ('0402', '01', NULL, 'PENDING', 'hỏng', '='), ('0403', '01', NULL, 'PENDING', 'huỷ đơn', '='), ('0404', '01', NULL, 'PENDING', 'hỏng', '-'),
 ('0405', '01', NULL, 'PENDING', 'hỏng', '='), ('0406', '01', NULL, 'PENDING', 'huỷ đơn', '='), ('0407', '01', NULL, 'PENDING', 'hỏng', '='), ('0412', '02', NULL, 'PENDING', 'hỏng', '='),
 ('0413', '01', NULL, 'PENDING', 'hỏng', '='), ('0414', '01', NULL, 'PENDING', 'huỷ đơn', '='), ('0415', '01', NULL, 'PENDING', 'hỏng', '-'),
 ('0416', '01', '01', 'PENDING', 'hỏng', '='), ('0416', '01', '02', 'APPROVED', 'cũ', '='), ('0416', '01', '03', 'REJECTED', 'cũ', '='),
 ('0417', '01', NULL, 'PENDING', E'dài: \U0001F600 &|"\\ \u2028 xuống\ndòng', '='), ('0418', '01', NULL, 'PENDING', 'hỏng', '='), ('0419', '01', NULL, 'PENDING', 'hỏng', '='),
 ('0501', '01', NULL, 'PENDING', 'hỏng', '='), ('0501', '02', NULL, 'PENDING', 'hỏng', '-'), ('0508', '01', NULL, 'REJECTED', 'hỏng', '=')
) AS v(n, so, yc, tt, lydo, pay) ORDER BY n, yc, so;
INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, status, payment_id, created_at)
SELECT thu_id('00000e', loai || lpad(kk::text, 2, '0'), '01'), thu_id('00000a', loai || lpad(kk::text, 2, '0'), '01'), thu_nguoi('049941'), 'OTHER', 'kịch bản ' || kk, 'PENDING', thu_id('00000d', loai || lpad(kk::text, 2, '0'), '00'), '2026-11-13 01:00:00'
FROM (VALUES ('14'), ('24')) AS l(loai), generate_series(0, 39) kk ORDER BY loai, kk;

-- ── Giao dịch: nhóm, số, loại, trạng thái, tiền, mã, raw_request, raw_response, lúc ──
INSERT INTO trading.payment_transactions (id, payment_id, type, status, amount, provider_ref, raw_request, raw_response, created_at)
SELECT thu_id('00000f', n, so), thu_id('00000d', n, '00'), loai::trading."PaymentTransactionType", tt::trading."PaymentTransactionStatus", tien::numeric, ma, req::jsonb, res::jsonb, luc::timestamp(3)
FROM (VALUES
 ('0010', '01', 'REFUND', 'PENDING', '1000', NULL, '{"targetOrderId": "01900000-0000-7000-8000-00000a001001"}', NULL, '2026-11-14 03:03:55'),
 ('0012', '01', 'REFUND', 'SUCCESS', '100000', 'R', '{"targetOrderId": "01900000-0000-7000-8000-00000a001201"}', NULL, '2026-11-10 00:00:00'),
 ('0012', '02', 'REFUND', 'FAILED', '200000', NULL, '{"targetOrderId": "01900000-0000-7000-8000-00000a001202"}', NULL, '2026-11-10 00:00:01'),
 ('0013', '01', 'REFUND', 'SUCCESS', '20000', 'R', '{"needsRefund": true, "coveredOrderIds": ["01900000-0000-7000-8000-00000a001304", 5]}', NULL, '2026-11-10 00:00:00'),
 ('0014', '01', 'REFUND', 'SUCCESS', '20000', 'R', '{"needsRefund": true, "coveredOrderIds": ["01900000-0000-7000-8000-00000a001402"]}', NULL, '2026-11-10 00:00:00'),
 ('0015', '01', 'WEBHOOK', 'SUCCESS', '80000', 'MUON-CU', '{}', NULL, '2026-11-02 00:00:00'), ('0015', '02', 'WEBHOOK', 'SUCCESS', '80000', 'MUON-MOI', '{}', NULL, '2026-11-02 00:00:01'),
 ('0015', '03', 'WEBHOOK', 'FAILED', '80000', 'MUON-HONG', '{}', NULL, '2026-11-02 00:00:02'), ('0016', '01', 'WEBHOOK', 'FAILED', '1000', 'HONG', '{}', NULL, '2026-11-02 00:00:02'),
 ('0021', '01', 'WEBHOOK', 'SUCCESS', '3000', 'MUON', '{}', NULL, '2026-11-02 00:00:00'), ('0023', '01', 'WEBHOOK', 'SUCCESS', '1000', NULL, '{}', NULL, '2026-11-02 00:00:00'),
 ('0150', '01', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '{"paymentUrl": "https://vnpay.thu/pay?vnp_Amount=1&vnp_CreateDate=20261031235959&vnp_X=a%20b"}', '2026-11-01 17:00:02'),
 ('0151', '01', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '{"paymentUrl": "https://vnpay.thu/pay?vnp_Amount=1"}', '2026-11-01 17:00:02'),
 ('0152', '01', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '{"paymentUrl": "https://vnpay.thu/pay?vnp_CreateDate=2026103123595"}', '2026-11-01 17:00:02'),
 ('0153', '01', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '{"paymentUrl": "khong-phai-url"}', '2026-11-01 17:00:02'),
 ('0154', '01', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '["x"]', '2026-11-01 17:00:02'),
 ('0155', '01', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '{"paymentUrl": "https://vnpay.thu/pay?vnp_CreateDate=20261101000000"}', '2026-11-01 17:00:03'),
 ('0155', '02', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '{"paymentUrl": "https://vnpay.thu/pay?vnp_CreateDate=20261030010203"}', '2026-11-01 17:00:02'),
 ('0156', '01', 'CHARGE', 'SUCCESS', '100000', NULL, '{}', '{"paymentUrl": "https://vnpay.thu/pay?vnp_CreateDate=20261345256199"}', '2026-11-01 17:00:02'),
 ('0316', '01', 'REFUND', 'SUCCESS', '1000', 'R', '{"targetOrderId": "01900000-0000-7000-8000-00000a031601"}', NULL, '2026-11-10 00:00:00'),
 ('0319', '01', 'REFUND', 'PENDING', '1000', NULL, '{"coveredOrderIds": ["01900000-0000-7000-8000-00000a031901"]}', NULL, '2026-11-10 00:00:00'),
 ('0412', '01', 'REFUND', 'PENDING', '1000', NULL, '{"targetOrderId": "01900000-0000-7000-8000-00000a041201"}', NULL, '2026-11-10 00:00:00'),
 ('0414', '01', 'REFUND', 'SUCCESS', '1000', 'R', '{"needsRefund": true, "coveredOrderIds": ["01900000-0000-7000-8000-00000a041401"]}', NULL, '2026-11-10 00:00:00'),
 ('0501', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "Lý do <gốc>", "initiatedBy": "x", "amount": "1000", "targetOrderId": "01900000-0000-7000-8000-00000a050101", "refundRequestId": "01900000-0000-7000-8000-00000E050101"}', '{"a": 1e3, "resolution": "cũ"}', '2026-11-14 03:00:00'),
 ('0502', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "đúng mốc"}', '{"error": "x"}', '2026-11-14 03:03:05.678'),
 ('0503', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "còn 1 ms"}', '{"error": "x"}', '2026-11-14 03:03:05.679'),
 ('0504', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "phần thừa", "needsRefund": true, "coveredOrderIds": ["01900000-0000-7000-8000-00000a050402"]}', NULL, '2026-11-14 03:00:00'),
 ('0505', '01', 'REFUND', 'SUCCESS', '1000', 'R', '{}', NULL, '2026-11-14 03:00:00'), ('0505', '02', 'REFUND', 'FAILED', '1000', NULL, '{}', NULL, '2026-11-14 03:00:01'),
 ('0505', '03', 'WEBHOOK', 'PENDING', '1000', NULL, '{}', NULL, '2026-11-14 03:00:02'),
 ('0506', '01', 'REFUND', 'PENDING', '1000', NULL, NULL, NULL, '2026-11-14 03:00:01'), ('0506', '02', 'REFUND', 'PENDING', '1000', NULL, '["x"]', '["x"]', '2026-11-14 03:00:02'),
 ('0506', '03', 'REFUND', 'PENDING', '1000', NULL, '{"reason": 5, "targetOrderId": 5, "refundRequestId": 5, "needsRefund": "true"}', '"chuỗi"', '2026-11-14 03:00:03'),
 ('0506', '04', 'REFUND', 'PENDING', '1000', NULL, '{"refundRequestId": "khong-phai-uuid"}', 'null', '2026-11-14 03:00:04'),
 ('0506', '05', 'REFUND', 'PENDING', '1000', NULL, '{"refundRequestId": "01900000-0000-7000-8000-00000effffff"}', NULL, '2026-11-14 03:00:05'),
 ('0506', '06', 'REFUND', 'PENDING', '1000', NULL, '{"targetOrderId": "01900000-0000-7000-8000-00000a000101"}', NULL, '2026-11-14 03:00:06'),
 ('0506', '07', 'REFUND', 'PENDING', '1000', NULL, '{"targetOrderId": "01900000-0000-7000-8000-00000A050601"}', NULL, '2026-11-14 03:00:07'),
 ('0507', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "đơn đang xử lý"}', NULL, '2026-11-14 03:00:00'),
 ('0508', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "yêu cầu đã từ chối", "targetOrderId": "01900000-0000-7000-8000-00000a050801", "refundRequestId": "01900000-0000-7000-8000-00000e050801"}', NULL, '2026-11-14 03:00:00'),
 ('0509', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "thu muộn", "needsRefund": true, "coveredOrderIds": []}', NULL, '2026-11-14 03:00:00'),
 ('0510', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "không người mua"}', NULL, '2026-11-14 03:00:00'),
 ('0511', '01', 'REFUND', 'PENDING', '1000', NULL, '{"reason": "số giữ thấp hơn"}', NULL, '2026-11-14 03:00:00')
) AS v(n, so, loai, tt, tien, ma, req, res, luc) ORDER BY n, so;

-- ── Mã giảm giá ──
INSERT INTO marketing.campaigns (id, name, start_date, end_date) VALUES ('01900000-0000-7000-8000-0000000cc001', 'Sale', '2026-01-01', '2027-01-01');
INSERT INTO marketing.coupons (id, campaign_id, code, kind, type, discount_value, usage_limit, usage_count, version, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000ca001', '01900000-0000-7000-8000-0000000cc001', 'VA', 'DISCOUNT', 'FIXED_AMOUNT', 1000, 0, 50, 4, '2026-01-01', '2026-01-01'),
 ('01900000-0000-7000-8000-0000000ca002', '01900000-0000-7000-8000-0000000cc001', 'VB', 'SHIPPING', 'FIXED_AMOUNT', 1000, 5, 5, 4, '2026-01-01', '2026-01-01');
INSERT INTO marketing.voucher_wallets (id, user_id, coupon_id, claimed_at, used_at, order_group_id, expires_at)
SELECT ('01900000-0000-7000-8000-0000000cb0' || i || c)::uuid, thu_nguoi(u), ('01900000-0000-7000-8000-0000000ca00' || c)::uuid, '2026-01-01', '2026-11-01 17:00:00', thu_id('000009', '0001', '00'), '2027-01-01'
FROM (VALUES (1, '049941'), (2, '049942')) AS n(i, u), generate_series(1, 2) c ORDER BY 1;
INSERT INTO marketing.payment_discounts (id, group_id, coupon_id, coupon_code, coupon_kind, discount_amount, created_at)
SELECT ('01900000-0000-7000-8000-00000c' || substr(group_id::text, 31, 4) || '01')::uuid, group_id, '01900000-0000-7000-8000-0000000ca001', 'VA', 'DISCOUNT', 1, '2026-11-01 17:00:00'
FROM (SELECT DISTINCT group_id FROM trading.payments) g ORDER BY 1;
INSERT INTO marketing.payment_discounts (id, group_id, coupon_id, coupon_code, coupon_kind, discount_amount, created_at)
SELECT ('01900000-0000-7000-8000-00000c' || n || '0' || d)::uuid, thu_id('000009', n, '00'), '01900000-0000-7000-8000-0000000ca002', 'VB', 'SHIPPING', 1, '2026-11-01 17:00:00'
FROM (VALUES ('0001', 2), ('0002', 2), ('0002', 3)) AS v(n, d) ORDER BY 1;

-- Khoá idempotency của ADMIN trên route duyệt: dang-chay-moi (giữ 29,999 s), dang-chay-cu (30 s), da-xong; hash của thân {"adminNote":"cu"}.
INSERT INTO platform.idempotency_keys (key, user_id, endpoint, method, request_hash, status, status_code, response_body, locked_at, completed_at, expires_at, created_at)
SELECT khoa, '5b2c0000-0000-7000-8000-000000000a01', 'PATCH /api/v1/admin/refund-requests/:id/approve', 'PATCH',
       sha256(convert_to('{"adminNote":"cu"}', 'UTF8')), tt::platform."IdempotencyStatus", ma, than::jsonb, giu::timestamp(3), xong::timestamp(3), '2026-11-15 03:00:00', '2026-11-14 03:00:00'
FROM (VALUES ('dang-chay-moi', 'IN_PROGRESS', NULL::int, NULL, '2026-11-14 03:03:35.679', NULL), ('dang-chay-cu', 'IN_PROGRESS', NULL, NULL, '2026-11-14 03:03:35.678', NULL),
             ('da-xong', 'COMPLETED', 202, '{"id": "cu"}', NULL, '2026-11-14 03:00:00')) AS v(khoa, tt, ma, than, giu, xong);
