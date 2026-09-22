-- scripts/seed-sp1b-clean.sql — dọn dữ liệu của scripts/seed-sp1b.sql (spec
-- SP1 §11.1).
--
--   docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b-clean.sql
--
-- Xoá THEO TIỀN TỐ id 5b1b0000-0000-7000-8000-, con trước cha theo khoá
-- ngoại. Các DELETE chỉ CHỌN dòng mà chính id (hoặc descendant_id với
-- closure) mang tiền tố, nhưng khoá ngoại vẫn quyết định số phận dòng ngoài
-- seed trỏ vào dòng seed:
--   - FK RESTRICT (vd đơn hàng, review hay flash_sale_items ở sản phẩm/shop
--     seed, category thật gắn dưới category seed): DELETE lỗi và cả
--     transaction huỷ — không xoá gì.
--   - FK CASCADE (product_images/product_skus/product_attributes → products,
--     attribute_values → product_attributes, inventories → product_skus,
--     marketing.coupons → shops, trading.carts / marketing.voucher_wallets /
--     iam.seller_applications → users, category_closures → categories): dòng
--     ngoài seed treo dưới đối tượng seed (vd admin thêm ảnh, SKU hay
--     attribute không mang tiền tố vào sản phẩm seed, coupon cho shop seed) bị
--     XOÁ THEO, không lỗi. Chỉ trên DB dev; user seed không đăng nhập được nên
--     cart/wallet gần như không phát sinh.
--
-- product_view không có khoá ngoại nên không bị cascade; xoá kèm để không
-- sót. Sản phẩm seed có hai loại dòng view: ba dòng seed viết tay (201, 207,
-- 208) và dòng rebuild của Nest dựng cho 202–206 (lát 1b.2) và 209 (lát 1c).
--
-- Review (lát 1c): product_reviews → products là FK RESTRICT, nên review seed
-- phải xoá TRƯỚC products. review_votes và review_reports không có khoá
-- ngoại nào: xoá theo review_id (không theo id), như một CASCADE tự làm —
-- vote/report của người ngoài seed trên review seed (bấm trên FE) cũng đi
-- theo, thay vì mồ côi. Review ngoài seed trên sản phẩm seed thì vẫn chặn
-- (RESTRICT, như trên).
-- Chạy lại được: DB đã sạch thì mọi DELETE xoá 0 dòng.

BEGIN;

DELETE FROM catalog.review_votes       WHERE review_id::text     LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.review_reports     WHERE review_id::text     LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_reviews    WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_view       WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.inventories        WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_skus       WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.attribute_values   WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_attributes WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_images     WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.products           WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.shops              WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM iam.users                  WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.category_closures  WHERE descendant_id::text LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.categories         WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';

COMMIT;
