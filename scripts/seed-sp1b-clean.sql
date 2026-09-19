-- scripts/seed-sp1b-clean.sql — dọn dữ liệu của scripts/seed-sp1b.sql (spec
-- SP1 §11.1).
--
--   docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b-clean.sql
--
-- Xoá THEO TIỀN TỐ id 5b1b0000-0000-7000-8000-, con trước cha theo khoá
-- ngoại. Chỉ xoá dòng mà CHÍNH id (hoặc descendant_id với closure) mang tiền
-- tố: nếu dòng ngoài seed trỏ vào dòng seed bằng khoá ngoại RESTRICT (vd đơn
-- hàng ở shop seed, category thật gắn dưới category seed), DELETE lỗi và cả
-- transaction huỷ, thay vì âm thầm xoá dữ liệu không phải của seed.
--
-- product_view: lát 1b.2 rebuild toàn bộ qua Nest, nên sẽ có dòng cho sản
-- phẩm seed (không có khoá ngoại, không bị cascade). Xoá kèm để không sót.
-- Chạy lại được: DB đã sạch thì mọi DELETE xoá 0 dòng.

BEGIN;

DELETE FROM catalog.product_view      WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.inventories       WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_skus      WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_images    WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.products          WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.shops             WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM iam.users                 WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.category_closures WHERE descendant_id::text LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.categories        WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';

COMMIT;
