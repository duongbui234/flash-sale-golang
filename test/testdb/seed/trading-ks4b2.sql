-- test/testdb/seed/trading-ks4b2.sql — đơn, thanh toán, hoàn tiền của SP4b lát 2
-- (docs/superpowers/plans/2026-12-25-sp4b-lat2-chi-doc.md, Task 5). Nạp SAU
-- auth-seed.sql. Idempotent: xoá sạch đơn, thanh toán, hoàn tiền và catalog rồi
-- nạp lại — chỉ dùng trên database thử. Phiên Redis đi kèm: trading-ks4b2.redis.json.
-- Đồng hồ ảo mặc định 1794625445678 = 2026-11-14 03:04:05.678 UTC, nên mốc 7
-- ngày của thống kê là 2026-11-07 03:04:05.678.
--
-- Id: 01900000-0000-7000-8000-… (shop 0000000c00NN, SKU 0000000f00NN, đơn
-- 000000a00NNN, dòng hàng 000000b00NNN, lịch sử 000000c00NNN, payment
-- 000000d00NNN, giao dịch 000000e00NNN, yêu cầu hoàn 000000f00NNN, nhóm
-- 00000009N NNN).
--
--   Phiên: USER 049941; user2 049945 không có gì; user3 049942; chushop 049944
--         role USER, chủ c0002 (tên có <b> và dấu); SELLER …0a02 chủ c0001;
--         seller2 049946 role SELLER, không shop; ADMIN không shop.
--   SKU:  f0001 (Áo), f0002 (Quần), f0011 attributes khó; ffff1 không tồn tại.
--   Đơn của USER (a001–a018): đủ 8 trạng thái trên c0001 và c0002;
--         a001 đủ coupon, idempotency_key, địa chỉ khó; a002–a004 cùng
--         created_at; a005, a006 cùng nhóm g1 (90001) hai shop; a007 tiền
--         0.0001; a008 tiền 999999999999999; a009 không dòng hàng, không lịch
--         sử; a010 giao rồi (delivered_at); a011–a013 SHIPPED của c0001 với
--         updated_at đúng mốc 7 ngày, mốc − 1 ms, mốc + 1 ms; a014–a018 cho
--         payment và yêu cầu hoàn.
--   a090  đơn mồ côi (user_id NULL) của c0001.
--   Đơn của user3 (a101–a125): 25 đơn, 10 đơn đầu cùng created_at.
--   Dòng hàng: a001 ba dòng (SKU còn, SKU attributes khó, SKU đã mất);
--         sku_info NULL (a002), [] (a003), name toàn dấu cách (a004), có name
--         (a005), chuỗi JSON (a006), null JSON (a007), name số (a008).
--   Lịch sử a001: 3 dòng, hai dòng cùng created_at, metadata NULL và object.
--   Payment: d001–d015 = 5 trạng thái × 3 cổng, d001–d005 cùng created_at;
--         d016 user_id NULL; d017 metadata.needsRefund; d018 hoàn một phần;
--         d019 EXPIRED rồi d020 COMPLETED của nhóm g3 (90003); d021 của user3.
--   Giao dịch: d001 có 9 dòng (3 loại × 3 trạng thái), hai dòng cuối cùng
--         created_at, raw_request và raw_response khó; d002 không có dòng nào.
--   Yêu cầu hoàn: r001 PENDING payment_id có; r002 APPROVED payment_id không
--         còn; r003 REJECTED payment_id NULL, nhóm có hai payment (g3) ⇒ lấy
--         payment mới nhất; r004 CANCELLED, đơn không nhóm ⇒ payment null;
--         r001–r005 cùng created_at, mỗi dòng một lý do, mỗi dòng một đơn;
--         r006–r011 trải giờ; r020 của user3.
-- TRUNCATE (không DELETE): thứ tự các dòng trùng created_at và truy vấn không
-- ORDER BY đi theo vị trí vật lý trên heap; DELETE để lại chỗ trống mà hai
-- database tái dùng khác nhau.
TRUNCATE trading.refund_requests, trading.payment_transactions, trading.payments,
         trading.order_status_histories, trading.order_items, trading.orders;
DELETE FROM catalog.inventories;
DELETE FROM catalog.product_skus;
DELETE FROM catalog.products;
DELETE FROM catalog.shops;

INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000c0001', '5b2c0000-0000-7000-8000-000000000a02', 'Shop Một', NULL, NULL, 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000c0002', '5b2c0000-0000-7000-8000-000000049944', 'Shop <b>Hai</b> & "Đà Nẵng"', NULL, NULL, 1, 0, '2026-01-02 00:00:00', '2026-01-02 00:00:00');

INSERT INTO catalog.products (id, shop_id, category_id, name, description, slug, status, deleted, deleted_at, created_at, updated_at) VALUES
 ('01900000-0000-7000-8000-0000000d0001', '01900000-0000-7000-8000-0000000c0001', NULL, 'Áo <mới> & "đẹp"', NULL, 'ao-4b2', 1, 0, NULL, '2026-03-01 00:00:00', '2026-03-01 00:00:00'),
 ('01900000-0000-7000-8000-0000000d0002', '01900000-0000-7000-8000-0000000c0002', NULL, 'Quần', NULL, 'quan-4b2', 1, 1, '2026-04-01 00:00:00', '2026-03-02 00:00:00', '2026-04-01 00:00:00');

INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status) VALUES
 ('01900000-0000-7000-8000-0000000f0001', '01900000-0000-7000-8000-0000000d0001', 'S1',  100000, 120000, '{"Màu": "Đỏ", "Size": "M"}', 1),
 ('01900000-0000-7000-8000-0000000f0002', '01900000-0000-7000-8000-0000000d0002', 'S2',  250000.5, 300000, '{}', 0),
 ('01900000-0000-7000-8000-0000000f0011', '01900000-0000-7000-8000-0000000d0002', 'S11', 150000, 150000, '{"10": "x", "2": 1.0, "a<b": "Đỏ & to", "n": 12345678901234567890}', 1);

-- Đơn của USER và đơn mồ côi.
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, shipping_fee, discount, total_price, currency_code, shipping_address, status, applied_coupon, idempotency_key, version, created_at, updated_at, delivered_at)
SELECT ('01900000-0000-7000-8000-000000a00' || id)::uuid, 'ORD-4B2-' || id,
       CASE WHEN nhom IS NULL THEN NULL ELSE ('01900000-0000-7000-8000-000000090' || nhom)::uuid END,
       CASE WHEN id = '090' THEN NULL ELSE '5b2c0000-0000-7000-8000-000000049941'::uuid END,
       ('01900000-0000-7000-8000-0000000c00' || shop)::uuid,
       CASE shop WHEN '01' THEN 'Shop Một' ELSE 'Shop <b>Hai</b> & "Đà Nẵng"' END,
       tong, phi, giam, tra, 'VND', dia_chi::jsonb, tt::trading."OrderStatus", ma, khoa, ver, tao::timestamp(3), sua::timestamp(3), giao::timestamp(3)
FROM (VALUES
 ('001', '011', '01', 250000.5, 30000, 5000.25, 275000.25, '{"10": "khoá số", "2": 1.0, "line1": "12 <b>Đường</b> & \"Hẻm\"", "n": 12345678901234567890, "phone": "0900000001", "x": null}', 'PAID', 'GIAM5K', 'idem-4b2-001', 2, '2026-11-10 08:00:00.123', '2026-11-10 08:05:00', NULL),
 ('002', '012', '02', 100000, 0, 0, 100000, '{}', 'PENDING', NULL, NULL, 0, '2026-11-09 08:00:00', '2026-11-09 08:00:00', NULL),
 ('003', '013', '01', 100000, 0, 0, 100000, '[]', 'PROCESSING', NULL, NULL, 1, '2026-11-09 08:00:00', '2026-11-09 08:00:00', NULL),
 ('004', '014', '02', 100000, 0, 0, 100000, '"chuỗi"', 'DELIVERED', NULL, NULL, 3, '2026-11-09 08:00:00', '2026-11-09 09:00:00', '2026-11-09 09:00:00'),
 ('005', '001', '01', 200000, 15000, 0, 215000, '{"city": "Huế"}', 'PAID', NULL, 'idem-4b2-g1', 1, '2026-11-08 07:00:00', '2026-11-08 07:01:00', NULL),
 ('006', '001', '02', 90000, 15000, 0, 105000, '{"city": "Huế"}', 'PAID', NULL, NULL, 1, '2026-11-08 07:00:00.001', '2026-11-08 07:01:00', NULL),
 ('007', NULL,  '01', 0.0001, 0, 0, 0.0001, '{"a": 0.10}', 'CANCELLED', NULL, NULL, 1, '2026-11-07 07:00:00', '2026-11-07 07:01:00', NULL),
 ('008', '015', '02', 999999999999999, 0, 0, 999999999999999, '{"a": 1e2}', 'REFUNDED', '', NULL, 4, '2026-11-06 07:00:00', '2026-11-06 07:01:00', NULL),
 ('009', '016', '01', 0, 0, 0, 0, '{}', 'COMPLETED', NULL, NULL, 5, '2026-11-05 07:00:00', '2026-11-05 07:01:00', '2026-10-01 00:00:00'),
 ('010', '003', '01', 300000, 0, 0, 300000, '{}', 'DELIVERED', NULL, NULL, 4, '2026-11-04 07:00:00', '2026-11-12 07:00:00', '2026-11-12 07:00:00.999'),
 ('011', '017', '01', 1000, 0, 0, 1000, '{}', 'SHIPPED', NULL, NULL, 2, '2026-11-03 07:00:00', '2026-11-07 03:04:05.678', NULL),
 ('012', '018', '01', 1000, 0, 0, 1000, '{}', 'SHIPPED', NULL, NULL, 2, '2026-11-03 06:00:00', '2026-11-07 03:04:05.677', NULL),
 ('013', '019', '01', 1000, 0, 0, 1000, '{}', 'SHIPPED', NULL, NULL, 2, '2026-11-03 05:00:00', '2026-11-07 03:04:05.679', NULL),
 ('014', '020', '02', 50000, 0, 0, 50000, '{}', 'DELIVERED', NULL, NULL, 4, '2026-11-02 07:00:00', '2026-11-02 08:00:00', '2026-11-02 08:00:00'),
 ('015', NULL,  '02', 60000, 0, 0, 60000, '{}', 'DELIVERED', NULL, NULL, 4, '2026-11-02 06:00:00', '2026-11-02 08:00:00', '2026-11-02 08:00:00'),
 ('016', '021', '01', 70000, 0, 0, 70000.1, '{}', 'COMPLETED', NULL, NULL, 5, '2026-11-02 05:00:00', '2026-11-02 08:00:00', '2026-11-02 08:00:00'),
 ('017', '022', '01', 80000, 0, 0, 80000, '{}', 'CANCELLED', NULL, NULL, 2, '2026-11-02 04:00:00', '2026-11-02 08:00:00', NULL),
 ('018', '023', '02', 85000, 0, 0, 85000, '{}', 'REFUNDED', NULL, NULL, 5, '2026-11-02 03:00:00', '2026-11-02 08:00:00', '2026-11-02 08:00:00'),
 ('090', '024', '01', 12000, 0, 0, 12000, '{}', 'PAID', NULL, NULL, 1, '2026-11-01 07:00:00', '2026-11-01 07:01:00', NULL)
) AS v(id, nhom, shop, tong, phi, giam, tra, dia_chi, tt, ma, khoa, ver, tao, sua, giao);

-- 25 đơn của user3: 10 đơn đầu cùng created_at, số còn lại lùi từng giờ.
INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000a00' || (100 + i))::uuid, 'ORD-4B2-' || (100 + i),
       ('01900000-0000-7000-8000-000000091' || lpad(i::text, 3, '0'))::uuid, '5b2c0000-0000-7000-8000-000000049942',
       CASE WHEN i % 2 = 0 THEN '01900000-0000-7000-8000-0000000c0001'::uuid ELSE '01900000-0000-7000-8000-0000000c0002'::uuid END,
       CASE WHEN i % 2 = 0 THEN 'Shop Một' ELSE 'Shop Hai' END, i * 1000, i * 1000, '{}',
       (ARRAY['PENDING', 'PAID', 'PROCESSING', 'COMPLETED', 'CANCELLED'])[1 + i % 5]::trading."OrderStatus",
       '2026-11-01 00:00:00'::timestamp - greatest(i - 10, 0) * interval '1 hour', '2026-11-01 00:00:00'
FROM generate_series(1, 25) AS i;

INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, product_img, price, quantity)
SELECT ('01900000-0000-7000-8000-000000b00' || id)::uuid, ('01900000-0000-7000-8000-000000a00' || don)::uuid,
       ('01900000-0000-7000-8000-0000000' || sku)::uuid, info::jsonb, anh, gia, sl
FROM (VALUES
 ('001', '001', 'f0001', '{"name": "Áo <cũ>", "attributes": {"10": "x", "2": 1.0}}', 'https://img.test/a.png?x=1&y=<2>', 100000, 1),
 ('002', '001', 'f0011', '{"sku": "S11", "n": 12345678901234567890}', NULL, 50000.25, 3),
 ('003', '001', 'ffff1', '{"name": "Hàng đã mất"}', NULL, 0.25, 1),
 ('004', '002', 'f0002', NULL, NULL, 100000, 1),
 ('005', '003', 'f0001', '[]', NULL, 100000, 1),
 ('006', '004', 'ffff1', '{"name": "   "}', NULL, 100000, 1),
 ('007', '005', 'f0001', '{"name": "Áo Huế"}', NULL, 200000, 1),
 ('008', '006', 'f0002', '"chuỗi"', NULL, 90000, 1),
 ('009', '007', 'ffff1', 'null', NULL, 0.0001, 1),
 ('010', '008', 'f0002', '{"name": 123}', NULL, 999999999999999, 1),
 ('011', '010', 'f0001', '{"name": "Áo nhóm ba"}', NULL, 300000, 1),
 ('012', '011', 'f0001', '{}', NULL, 1000, 1),
 ('013', '014', 'ffff1', NULL, NULL, 25000, 2),
 ('014', '015', 'f0002', '{"name": "Quần"}', NULL, 60000, 1),
 ('015', '016', 'f0001', '{"name": "Áo A"}', NULL, 35000.05, 2),
 ('016', '016', 'f0011', '{"name": " Quần B "}', NULL, 1, 1),
 ('017', '017', 'f0001', '{"name": ""}', NULL, 80000, 1),
 ('018', '018', 'f0002', '{"name": null}', NULL, 85000, 1),
 ('019', '090', 'f0001', '{"name": "Áo mồ côi"}', NULL, 12000, 1)
) AS v(id, don, sku, info, anh, gia, sl);

INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity)
SELECT ('01900000-0000-7000-8000-000000b00' || (100 + i))::uuid, ('01900000-0000-7000-8000-000000a00' || (100 + i))::uuid,
       '01900000-0000-7000-8000-0000000f0001', jsonb_build_object('name', 'Áo ' || i), i * 1000, 1
FROM generate_series(1, 25) AS i;

INSERT INTO trading.order_status_histories (id, order_id, from_status, to_status, reason, changed_by, metadata, created_at)
SELECT ('01900000-0000-7000-8000-000000c00' || id)::uuid, ('01900000-0000-7000-8000-000000a00' || don)::uuid,
       tu::trading."OrderStatus", den::trading."OrderStatus", ly_do, ai, meta::jsonb, luc::timestamp(3)
FROM (VALUES
 ('003', '001', 'PENDING', 'PENDING', NULL, 'SYSTEM', NULL, '2026-11-10 08:00:00.123'),
 ('002', '001', 'PENDING', 'PAID', 'Thanh toán <b>xong</b>', 'SYSTEM', '{"10": 1, "2": 1.0, "paymentId": "d001"}', '2026-11-10 08:05:00'),
 ('001', '001', 'PAID', 'PAID', '', '5b2c0000-0000-7000-8000-000000000a01', '[]', '2026-11-10 08:05:00'),
 ('004', '002', 'PENDING', 'PENDING', NULL, 'SYSTEM', NULL, '2026-11-09 08:00:00'),
 ('005', '090', 'PENDING', 'PAID', NULL, 'SYSTEM', '{}', '2026-11-01 07:01:00'),
 ('006', '101', 'PENDING', 'PAID', NULL, 'SYSTEM', '{}', '2026-11-01 07:01:00')
) AS v(id, don, tu, den, ly_do, ai, meta, luc);

-- Payment: d001–d015 = 5 trạng thái × 3 cổng.
INSERT INTO trading.payments (id, group_id, user_id, amount, refunded_amount, provider, provider_txn_id, status, paid_at, expired_at, failed_at, refunded_at, metadata, failure_code, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000d00' || lpad(n::text, 3, '0'))::uuid,
       CASE n WHEN 1 THEN '01900000-0000-7000-8000-000000090011'::uuid
              ELSE ('01900000-0000-7000-8000-000000092' || lpad(n::text, 3, '0'))::uuid END,
       '5b2c0000-0000-7000-8000-000000049941',
       (ARRAY[275000.25, 100000, 200000.5, 0.0001, 999999999999999])[1 + (n - 1) % 5],
       CASE WHEN tt = 'REFUNDED' THEN (ARRAY[275000.25, 100000, 200000.5, 0.0001, 999999999999999])[1 + (n - 1) % 5] ELSE 0 END,
       cong::trading."PaymentProvider", CASE WHEN tt = 'PENDING' THEN NULL ELSE 'TXN-4B2-' || n END, tt::trading."PaymentStatus",
       CASE WHEN tt IN ('COMPLETED', 'REFUNDED') THEN '2026-11-10 08:05:00.5'::timestamp END,
       '2026-11-10 08:15:00.123'::timestamp,
       CASE WHEN tt = 'FAILED' THEN '2026-11-10 08:06:00'::timestamp END,
       CASE WHEN tt = 'REFUNDED' THEN '2026-11-11 00:00:00'::timestamp END,
       CASE n % 3 WHEN 0 THEN NULL WHEN 1 THEN '{"10": "x", "2": 1.0, "n": 12345678901234567890, "ghi": "<b>&"}'::jsonb ELSE '{}'::jsonb END,
       CASE WHEN tt = 'FAILED' THEN 'PROVIDER_24' END, n,
       CASE WHEN n <= 5 THEN '2026-11-10 08:00:00'::timestamp ELSE '2026-11-10 08:00:00'::timestamp - n * interval '1 hour' END,
       '2026-11-10 08:05:00'
FROM (SELECT row_number() OVER (ORDER BY c.i, t.i) AS n, c.v AS cong, t.v AS tt
      FROM unnest(ARRAY['VNPAY', 'MOMO', 'MOCK']) WITH ORDINALITY AS c(v, i),
           unnest(ARRAY['COMPLETED', 'PENDING', 'FAILED', 'EXPIRED', 'REFUNDED']) WITH ORDINALITY AS t(v, i)) AS x
ORDER BY n;

INSERT INTO trading.payments (id, group_id, user_id, amount, refunded_amount, provider, provider_txn_id, status, paid_at, expired_at, metadata, version, created_at, updated_at)
SELECT ('01900000-0000-7000-8000-000000d00' || id)::uuid, ('01900000-0000-7000-8000-000000090' || nhom)::uuid,
       CASE uid WHEN '' THEN NULL ELSE ('5b2c0000-0000-7000-8000-000000' || uid)::uuid END, tien, hoan,
       cong::trading."PaymentProvider", txn, tt::trading."PaymentStatus", tra::timestamp(3), '2026-11-08 00:00:00', meta::jsonb, 1, tao::timestamp(3), tao::timestamp(3)
FROM (VALUES
 ('016', '024', '',       12000,  0,        'MOCK',  'TXN-4B2-16', 'COMPLETED', '2026-11-01 07:01:00', NULL, '2026-11-01 07:00:30'),
 ('017', '022', '049941', 80000,  0,        'VNPAY', 'TXN-4B2-17', 'COMPLETED', '2026-11-02 04:01:00', '{"needsRefund": true, "reason": "ORDER_CANCELLED"}', '2026-11-02 04:00:30'),
 ('018', '001', '049941', 320000, 105000.5, 'MOMO',  'TXN-4B2-18', 'COMPLETED', '2026-11-08 07:01:00', '{"refunds": ["a006"]}', '2026-11-08 07:00:30'),
 ('019', '003', '049941', 300000, 0,        'VNPAY', NULL,         'EXPIRED',   NULL, NULL, '2026-11-04 07:00:10'),
 ('020', '003', '049941', 300000, 0,        'MOCK',  'TXN-4B2-20', 'COMPLETED', '2026-11-04 07:05:00', NULL, '2026-11-04 07:04:00'),
 ('021', '099', '049942', 1000,   0,        'MOCK',  'TXN-4B2-21', 'COMPLETED', '2026-11-01 00:01:00', NULL, '2026-11-01 00:00:30')
) AS v(id, nhom, uid, tien, hoan, cong, txn, tt, tra, meta, tao);

INSERT INTO trading.payment_transactions (id, payment_id, type, status, amount, provider_ref, provider_code, error_message, raw_request, raw_response, created_at)
SELECT ('01900000-0000-7000-8000-000000e00' || lpad(n::text, 3, '0'))::uuid, '01900000-0000-7000-8000-000000d00001',
       loai::trading."PaymentTransactionType", tt::trading."PaymentTransactionStatus", 275000.25,
       CASE WHEN n % 2 = 0 THEN 'REF-' || n END, CASE WHEN n % 3 = 0 THEN '24' END,
       CASE WHEN tt = 'FAILED' THEN 'Lỗi <cổng> & "mạng"' END,
       CASE n % 3 WHEN 0 THEN NULL WHEN 1 THEN '{"10": "x", "2": 1.0, "n": 12345678901234567890}'::jsonb ELSE '[]'::jsonb END,
       CASE n % 2 WHEN 0 THEN 'null'::jsonb ELSE '{"vnp_OrderInfo": "Áo <b> & \"x\"", "e": 1.50}'::jsonb END,
       '2026-11-10 08:00:00'::timestamp + least(n, 8) * interval '1 second'
FROM (SELECT row_number() OVER (ORDER BY l.i, t.i) AS n, l.v AS loai, t.v AS tt
      FROM unnest(ARRAY['CHARGE', 'WEBHOOK', 'REFUND']) WITH ORDINALITY AS l(v, i),
           unnest(ARRAY['PENDING', 'SUCCESS', 'FAILED']) WITH ORDINALITY AS t(v, i)) AS x
ORDER BY n;

INSERT INTO trading.payment_transactions (id, payment_id, type, status, amount, created_at) VALUES
 ('01900000-0000-7000-8000-000000e00016', '01900000-0000-7000-8000-000000d00016', 'CHARGE', 'SUCCESS', 12000, '2026-11-01 07:01:00');

INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, evidence_urls, status, admin_note, admin_user_id, payment_id, refunded_amount, provider_refund_id, created_at, processed_at)
SELECT ('01900000-0000-7000-8000-000000f00' || id)::uuid, ('01900000-0000-7000-8000-000000a00' || don)::uuid,
       ('5b2c0000-0000-7000-8000-000000' || uid)::uuid, ly_do::trading."RefundReasonCode", chu, anh::text[], tt::trading."RefundRequestStatus",
       note, CASE WHEN note IS NULL THEN NULL ELSE '5b2c0000-0000-7000-8000-000000000a01'::uuid END,
       CASE WHEN pay IS NULL THEN NULL ELSE ('01900000-0000-7000-8000-000000' || pay)::uuid END, hoan, ref, tao::timestamp(3), xong::timestamp(3)
FROM (VALUES
 ('001', '001', '049941', 'WRONG_ITEM',       'Sai <hàng> & "màu"', '{}', 'PENDING',  NULL, 'd00001', NULL, NULL, '2026-11-12 08:00:00', NULL),
 ('002', '016', '049941', 'DAMAGED',          'Vỡ', '{https://img.test/1.png,"https://img.test/2.png?a=1&b=<2>"}', 'APPROVED', 'Đồng ý', 'dffff1', 70000.1, 'RF-2', '2026-11-12 08:00:00', '2026-11-12 09:00:00.5'),
 ('003', '010', '049941', 'NOT_AS_DESCRIBED', 'Không giống', NULL, 'REJECTED', '', NULL, NULL, NULL, '2026-11-12 08:00:00', '2026-11-12 09:00:00'),
 ('004', '015', '049941', 'QUALITY_ISSUE',    'Kém', '{}', 'CANCELLED', NULL, NULL, NULL, NULL, '2026-11-12 08:00:00', '2026-11-12 09:00:00'),
 ('005', '014', '049941', 'OTHER',            'Khác', '{}', 'PENDING',  NULL, NULL, NULL, NULL, '2026-11-12 08:00:00', NULL),
 ('006', '004', '049941', 'OTHER',            'Tên hàng toàn dấu cách', '{}', 'PENDING', NULL, NULL, NULL, NULL, '2026-11-11 08:00:00', NULL),
 ('007', '003', '049941', 'OTHER',            'sku_info mảng', '{}', 'PENDING', NULL, NULL, NULL, NULL, '2026-11-11 07:00:00', NULL),
 ('008', '009', '049941', 'OTHER',            'Đơn không dòng hàng', '{}', 'PENDING', NULL, NULL, NULL, NULL, '2026-11-11 06:00:00', NULL),
 ('009', '008', '049941', 'OTHER',            'name là số', '{}', 'APPROVED', 'ok', 'd00015', 999999999999999, 'RF-9', '2026-11-11 05:00:00', '2026-11-11 06:00:00'),
 ('010', '017', '049941', 'OTHER',            'Huỷ đơn đã trả', '{}', 'PENDING', NULL, 'd00017', NULL, NULL, '2026-11-11 04:00:00', NULL),
 ('011', '001', '049941', 'OTHER',            'Lần trước', '{}', 'CANCELLED', NULL, 'd00001', NULL, NULL, '2026-11-11 03:00:00', '2026-11-11 04:00:00'),
 ('020', '103', '049942', 'DAMAGED',          'Của user3', '{}', 'PENDING', NULL, 'd00021', NULL, NULL, '2026-11-10 08:00:00', NULL)
) AS v(id, don, uid, ly_do, chu, anh, tt, note, pay, hoan, ref, tao, xong);
