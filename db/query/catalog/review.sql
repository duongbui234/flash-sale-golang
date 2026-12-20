-- db/query/catalog/review.sql
-- Module catalog/review (chủ catalog.product_reviews, catalog.review_reports,
-- catalog.review_votes — db/ownership.yaml). Câu tĩnh của các route ghi (SP3
-- lát 3g); route danh sách giữ SQL động ở store_dynamic.go.
-- cross-read: trading.order_items (chủ: trading/order)
-- cross-read: trading.orders (chủ: trading/order)
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: trading.refund_requests (chủ: trading/refund)
-- cross-read: catalog.shops (chủ: catalog/shop)
-- cross-read: platform.file_objects (chủ: platform/storage)
-- cross-read: catalog.products (chủ: catalog/product)
--
-- id nhận từ path đi TEXT rồi ép ::uuid như Prisma (chuỗi hỏng ⇒ 22P02 ⇒
-- 500). Mốc thời gian (created_at, updated_at…) do app gửi: Prisma tự điền
-- @default(now()) và @updatedAt phía client (đồng hồ app, luc).

-- name: LoadOrderItemContext :many
-- cross-read: trading.order_items (chủ: trading/order)
-- cross-read: trading.orders (chủ: trading/order)
-- cross-read: catalog.product_skus (chủ: catalog/product)
-- cross-read: trading.refund_requests (chủ: trading/refund)
-- loadOrderItemContext (review.service.ts:473-520): câu raw của Nest, riêng
-- refund_status (refund mới nhất) rút về cờ "= APPROVED" — assertReviewable
-- chỉ so với APPROVED.
SELECT
    oi.id            AS order_item_id,
    oi.order_id      AS order_id,
    ps.product_id    AS product_id,
    o.shop_id        AS shop_id,
    o.user_id        AS order_user_id,
    o.status::text   AS order_status,
    o.delivered_at   AS delivered_at,
    COALESCE((SELECT rr.status::text
       FROM trading.refund_requests rr
      WHERE rr.order_id = o.id
      ORDER BY rr.created_at DESC
      LIMIT 1) = 'APPROVED', false)::bool AS refund_approved
FROM trading.order_items oi
JOIN trading.orders o ON o.id = oi.order_id
JOIN catalog.product_skus ps ON ps.id = oi.sku_id
WHERE oi.id = sqlc.arg(order_item_id)::text::uuid
LIMIT 1;

-- name: ReviewIDByOrderItem :many
-- findUnique({ where: { orderItemId }, select: { id } }).
SELECT id FROM catalog.product_reviews WHERE order_item_id = sqlc.arg(order_item_id)::text::uuid;

-- name: CreateReview :one
-- tx.productReview.create (review.service.ts:136). id theo uuid_generate_v7();
-- helpful_count, edit_count theo DEFAULT.
INSERT INTO catalog.product_reviews (
  product_id, order_id, order_item_id, user_id, shop_id, rating, comment, images, video_url,
  status, is_verified, profanity_hits, created_at, updated_at
) VALUES (
  sqlc.arg(product_id), sqlc.arg(order_id), sqlc.arg(order_item_id)::text::uuid, sqlc.arg(user_id)::text::uuid,
  sqlc.arg(shop_id), sqlc.arg(rating), sqlc.narg(comment), sqlc.arg(images)::text::jsonb, sqlc.narg(video_url),
  sqlc.arg(status)::text::catalog."ReviewStatus", true, sqlc.narg(profanity_hits)::text::jsonb,
  sqlc.arg(luc), sqlc.arg(luc)
)
RETURNING *;

-- name: GetReview :many
-- findUnique({ where: { id } }) với select của từng service: đọc đủ hàng.
SELECT * FROM catalog.product_reviews WHERE id = sqlc.arg(id)::text::uuid;

-- name: SoftDeleteReview :exec
-- softDelete (review.service.ts:292): status REMOVED, deletedAt, @updatedAt.
UPDATE catalog.product_reviews SET status = 'REMOVED', deleted_at = sqlc.arg(luc), updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid;

-- name: EditReview :one
-- update (review.service.ts:242): editCount { increment: 1 }, editedAt.
UPDATE catalog.product_reviews SET
  rating = sqlc.arg(rating), comment = sqlc.narg(comment), images = sqlc.arg(images)::text::jsonb,
  video_url = sqlc.narg(video_url), status = sqlc.arg(status)::text::catalog."ReviewStatus",
  profanity_hits = sqlc.narg(profanity_hits)::text::jsonb, edit_count = edit_count + 1,
  edited_at = sqlc.arg(luc), updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid
RETURNING *;

-- name: ReplyReview :one
-- sellerReply (review.service.ts:343).
UPDATE catalog.product_reviews SET seller_reply = sqlc.arg(reply), seller_reply_at = sqlc.arg(luc), updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid
RETURNING *;

-- name: SetReviewStatus :one
-- moderate (review-admin.service.ts:70) và auto-flag của report
-- (review-report.service.ts:78).
UPDATE catalog.product_reviews SET status = sqlc.arg(status)::text::catalog."ReviewStatus", updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid
RETURNING *;

-- name: ShopOwnerForReply :many
-- cross-read: catalog.shops (chủ: catalog/shop)
-- sellerReply: raw `SELECT owner_id FROM catalog.shops WHERE id = … AND deleted = 0 LIMIT 1`.
SELECT owner_id FROM catalog.shops WHERE id = sqlc.arg(id) AND deleted = 0 LIMIT 1;

-- name: ShopIDsOfOwner :many
-- cross-read: catalog.shops (chủ: catalog/shop)
-- listByShopOwner: raw `SELECT id FROM catalog.shops WHERE owner_id = … AND deleted = 0`.
SELECT id FROM catalog.shops WHERE owner_id = sqlc.arg(owner_id)::text::uuid AND deleted = 0;

-- name: CreateReviewReport :exec
-- reviewReport.create (review-report.service.ts:57). Trùng (review, reporter)
-- ⇒ 23505 (uniq_review_report) ⇒ 409.
INSERT INTO catalog.review_reports (review_id, reporter_id, reason, detail, created_at)
VALUES (sqlc.arg(review_id)::text::uuid, sqlc.arg(reporter_id)::text::uuid, sqlc.arg(reason), sqlc.narg(detail), sqlc.arg(luc));

-- name: CountRecentReports :one
-- reviewReport.count({ reviewId, createdAt: { gte } }).
SELECT count(*)::int AS n FROM catalog.review_reports
WHERE review_id = sqlc.arg(review_id)::text::uuid AND created_at >= sqlc.arg(tu);

-- name: LockReview :many
-- review-vote.service.ts:43,66: SELECT id … FOR UPDATE.
SELECT id FROM catalog.product_reviews WHERE id = sqlc.arg(id)::text::uuid FOR UPDATE;

-- name: GetReviewVote :many
-- reviewVote.findUnique({ reviewId_userId }).
SELECT id FROM catalog.review_votes WHERE review_id = sqlc.arg(review_id)::text::uuid AND user_id = sqlc.arg(user_id)::text::uuid;

-- name: DeleteReviewVote :exec
DELETE FROM catalog.review_votes WHERE id = sqlc.arg(id);

-- name: CreateReviewVote :exec
INSERT INTO catalog.review_votes (review_id, user_id, created_at)
VALUES (sqlc.arg(review_id)::text::uuid, sqlc.arg(user_id)::text::uuid, sqlc.arg(luc));

-- name: DeleteReviewVotesOfUser :exec
-- unvote: deleteMany({ reviewId, userId }).
DELETE FROM catalog.review_votes WHERE review_id = sqlc.arg(review_id)::text::uuid AND user_id = sqlc.arg(user_id)::text::uuid;

-- name: CountReviewVotes :one
SELECT count(*)::int AS n FROM catalog.review_votes WHERE review_id = sqlc.arg(review_id)::text::uuid;

-- name: SetHelpfulCount :execrows
-- productReview.update({ data: { helpfulCount } }): 0 dòng ⇒ P2025 ⇒ 500.
UPDATE catalog.product_reviews SET helpful_count = sqlc.arg(n), updated_at = sqlc.arg(luc)
WHERE id = sqlc.arg(id)::text::uuid;

-- name: FileObjectIDByKey :many
-- cross-read: platform.file_objects (chủ: platform/storage)
-- attachMediaReferences: fileObject.findUnique({ where: { objectKey } }).
SELECT id FROM platform.file_objects WHERE object_key = sqlc.arg(object_key);

-- Consumer review.aggregation (SP4a Task 9, spec SP4 §4.3;
-- review-aggregation.consumer.ts + review-aggregation.service.ts). id đi TEXT
-- rồi ép ::uuid phía Postgres như tham số Prisma: Postgres tự phân tích (chữ
-- hoa, không gạch, ngoặc nhọn đều nhận); chuỗi hỏng ⇒ 22P02 ⇒ Nack.

-- name: KhoaSanPhamTongHop :many
-- cross-read: catalog.products (chủ: catalog/product)
-- $queryRaw`SELECT id FROM catalog.products WHERE id = ${p.productId}::uuid FOR UPDATE`:
-- productId undefined/null ⇒ NULL ⇒ 0 dòng, không lỗi.
SELECT id FROM catalog.products WHERE id = sqlc.narg(id)::text::uuid FOR UPDATE;

-- name: DocTongHopSanPham :one
-- cross-read: catalog.products (chủ: catalog/product)
-- product.findUniqueOrThrow({ select: { avgRating, reviewCount,
-- starDistribution } }): không có ⇒ ErrNoRows (P2025) ⇒ Nack. avg_rating đi
-- text, NULL ⇒ '' ('NaN' giữ được: Decimal của Prisma cũng giữ NaN).
SELECT COALESCE(avg_rating::text, '')::text AS avg_rating, review_count, star_distribution
FROM catalog.products WHERE id = sqlc.arg(id)::text::uuid;

-- name: GhiTongHopSanPham :exec
-- product.update của applyCreate/applyRemove (+ @updatedAt). avg là chuỗi
-- toFixed(2) của JS (Prisma.Decimal), NULL khi count về 0.
UPDATE catalog.products
SET avg_rating = sqlc.narg(avg)::text::numeric, review_count = sqlc.arg(review_count),
    star_distribution = sqlc.arg(star_distribution)::jsonb,
    rating_updated_at = sqlc.arg(luc)::timestamp, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::text::uuid;

-- name: GhiTongHopSuaSanPham :exec
-- product.update của applyEdit: không đụng review_count.
UPDATE catalog.products
SET avg_rating = sqlc.arg(avg)::text::numeric, star_distribution = sqlc.arg(star_distribution)::jsonb,
    rating_updated_at = sqlc.arg(luc)::timestamp, updated_at = sqlc.arg(luc)::timestamp
WHERE id = sqlc.arg(id)::text::uuid;
