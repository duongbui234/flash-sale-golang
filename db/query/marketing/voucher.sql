-- db/query/marketing/voucher.sql — module marketing/voucher (SP3 lát 3f).
-- Bảng của module: marketing.campaigns, coupons, voucher_wallets,
-- payment_discounts (db/ownership.yaml). Danh sách có cursor (keyset Prisma)
-- ở internal/marketing/voucher/store_dynamic.go.

-- name: ShopCuaChu :one
-- cross-read: catalog.shops (chủ: catalog/shop)
-- prisma.shop.findFirst({ where: { ownerId } }) của SellerVoucherController.
SELECT id FROM catalog.shops WHERE owner_id = sqlc.arg(owner_id) LIMIT 1;

-- name: CouponTheoCode :one
-- cross-read: catalog.shops (chủ: catalog/shop)
-- VoucherRepository.findByCode: include campaign (đủ) và shop {id, name}.
SELECT c.id, c.code, c.kind::text AS kind, c.type::text AS type, c.discount_value, c.min_order_value,
       c.max_discount, c.usage_limit, c.usage_count, c.per_user_limit, c.is_active, c.deleted,
       c.shop_id, c.created_at, c.campaign_id,
       cp.name AS campaign_name, cp.start_date AS campaign_start, cp.end_date AS campaign_end,
       cp.is_active AS campaign_active, s.name AS shop_name, s.owner_id AS shop_owner
FROM marketing.coupons c
JOIN marketing.campaigns cp ON cp.id = c.campaign_id
LEFT JOIN catalog.shops s ON s.id = c.shop_id
WHERE c.code = sqlc.arg(code)::text;

-- name: CouponTheoID :one
-- cross-read: catalog.shops (chủ: catalog/shop)
-- VoucherRepository.findById: include campaign (đủ) và shop {id, name, ownerId}.
SELECT c.id, c.code, c.kind::text AS kind, c.type::text AS type, c.discount_value, c.min_order_value,
       c.max_discount, c.usage_limit, c.usage_count, c.per_user_limit, c.is_active, c.deleted,
       c.shop_id, c.created_at, c.campaign_id,
       cp.name AS campaign_name, cp.start_date AS campaign_start, cp.end_date AS campaign_end,
       cp.is_active AS campaign_active, s.name AS shop_name, s.owner_id AS shop_owner
FROM marketing.coupons c
JOIN marketing.campaigns cp ON cp.id = c.campaign_id
LEFT JOIN catalog.shops s ON s.id = c.shop_id
WHERE c.id = sqlc.arg(id);

-- name: CoTrongVi :one
-- VoucherRepository.findWalletEntry (unique user_id, coupon_id).
SELECT EXISTS (
  SELECT 1 FROM marketing.voucher_wallets
  WHERE user_id = sqlc.arg(user_id) AND coupon_id = sqlc.arg(coupon_id)
)::bool;

-- name: ThemVaoVi :one
-- voucherWallet.create: claimedAt là @default(now()) phía Prisma (đồng hồ app).
INSERT INTO marketing.voucher_wallets (user_id, coupon_id, claimed_at, expires_at)
VALUES (sqlc.arg(user_id), sqlc.arg(coupon_id), sqlc.arg(claimed_at), sqlc.arg(expires_at))
RETURNING id, claimed_at, used_at, expires_at;

-- name: ViCuaMa :one
-- VoucherRepository.findWalletEntry, phần checkout cần (SP4b lát 3).
SELECT used_at, expires_at FROM marketing.voucher_wallets
WHERE user_id = sqlc.arg(user_id) AND coupon_id = sqlc.arg(coupon_id);

-- name: NhanViTrongTx :execrows
-- Tự nhận mã trong tx của checkout (ID-044). Đua với lượt nhận khác ⇒ 0 dòng,
-- không làm hỏng tx như lỗi unique.
INSERT INTO marketing.voucher_wallets (user_id, coupon_id, claimed_at, expires_at)
VALUES (sqlc.arg(user_id), sqlc.arg(coupon_id), sqlc.arg(claimed_at), sqlc.arg(expires_at))
ON CONFLICT (user_id, coupon_id) DO NOTHING;

-- name: PhienBanCoupon :one
-- VoucherService.consume đọc lại mã trong tx để lấy version.
SELECT id, version, kind::text AS kind, shop_id FROM marketing.coupons WHERE code = sqlc.arg(code)::text;

-- name: TruLuotCoupon :execrows
-- 0 dòng: hết lượt, bị tắt, hay version đã đổi. Không đổi updated_at, như Nest.
UPDATE marketing.coupons
SET usage_count = usage_count + 1, version = version + 1
WHERE id = sqlc.arg(id)::uuid AND (usage_limit = 0 OR usage_count < usage_limit) AND version = sqlc.arg(version)::int
  AND is_active = true AND deleted = 0;

-- name: DungVi :execrows
UPDATE marketing.voucher_wallets
SET used_at = sqlc.arg(luc)::timestamp(3), order_group_id = sqlc.arg(group_id)::uuid
WHERE user_id = sqlc.arg(user_id)::uuid AND coupon_id = sqlc.arg(coupon_id)::uuid AND used_at IS NULL;

-- name: ThemGiamGia :exec
INSERT INTO marketing.payment_discounts (group_id, coupon_id, coupon_code, coupon_kind, shop_id, discount_amount, created_at)
VALUES (sqlc.arg(group_id)::uuid, sqlc.arg(coupon_id)::uuid, sqlc.arg(coupon_code)::text, sqlc.arg(coupon_kind)::text::marketing."CouponKind",
        sqlc.narg(shop_id)::uuid, sqlc.arg(discount_amount)::numeric, sqlc.arg(luc)::timestamp(3));

-- name: MaCuaNhom :many
-- VoucherService.release (SP4b lát 5): không orderBy; một mã nhiều dòng thì trả nhiều lượt.
SELECT coupon_id FROM marketing.payment_discounts WHERE group_id = sqlc.arg(group_id)::uuid;

-- name: TraLuotCoupon :execrows
UPDATE marketing.coupons
SET usage_count = usage_count - 1, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id)::uuid;

-- name: TraVi :exec
UPDATE marketing.voucher_wallets SET used_at = NULL, order_group_id = NULL
WHERE user_id = sqlc.arg(user_id)::uuid AND coupon_id = sqlc.arg(coupon_id)::uuid;

-- name: TaoCampaign :one
-- prisma.campaign.create({ name, startDate, endDate }).
INSERT INTO marketing.campaigns (name, start_date, end_date)
VALUES (sqlc.arg(name), sqlc.arg(start_date), sqlc.arg(end_date))
RETURNING id;

-- name: TaoCoupon :one
-- prisma.coupon.create: tiền gửi NGUYÊN chuỗi @IsNumberString như Prisma gửi
-- Decimal (numeric(19,4) tự làm tròn; tràn ⇒ 22003). createdAt/updatedAt do
-- Prisma điền (đồng hồ app).
INSERT INTO marketing.coupons (campaign_id, shop_id, code, kind, type, discount_value, min_order_value,
                               max_discount, usage_limit, per_user_limit, created_at, updated_at)
VALUES (sqlc.arg(campaign_id), sqlc.narg(shop_id), sqlc.arg(code),
        sqlc.arg(kind)::text::marketing."CouponKind", sqlc.arg(type)::text::marketing."DiscountType",
        sqlc.arg(discount_value)::text::numeric, sqlc.narg(min_order_value)::text::numeric,
        sqlc.narg(max_discount)::text::numeric, sqlc.arg(usage_limit), sqlc.arg(per_user_limit),
        sqlc.arg(now), sqlc.arg(now))
RETURNING id;

-- name: DoiEndDateCampaign :execrows
-- prisma.campaign.update({ where: { id }, data: { endDate } }).
UPDATE marketing.campaigns SET end_date = sqlc.arg(end_date) WHERE id = sqlc.arg(id);

-- name: SuaCoupon :execrows
-- prisma.coupon.update: chỉ field có mặt (COALESCE), updatedAt luôn đổi.
UPDATE marketing.coupons
SET usage_limit = COALESCE(sqlc.narg(usage_limit), usage_limit),
    is_active = COALESCE(sqlc.narg(is_active), is_active),
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: XoaMemCoupon :execrows
-- prisma.coupon.update({ data: { isActive: false, deleted: 1 } }).
UPDATE marketing.coupons SET is_active = false, deleted = 1, updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: ThongKeCoupon :one
-- statsForOwner: hai count và _sum.discountAmount (không dòng ⇒ 0, mapper in "0" như `?? '0'`).
SELECT (SELECT count(*) FROM marketing.voucher_wallets w WHERE w.coupon_id = sqlc.arg(coupon_id))::bigint AS claimed,
       (SELECT count(*) FROM marketing.voucher_wallets w WHERE w.coupon_id = sqlc.arg(coupon_id) AND w.used_at IS NOT NULL)::bigint AS used,
       COALESCE((SELECT sum(p.discount_amount) FROM marketing.payment_discounts p WHERE p.coupon_id = sqlc.arg(coupon_id)), 0)::numeric AS total;

-- name: AuditCoupon :many
-- VoucherRepository.auditUsage: orderBy createdAt desc, take 100 (không có
-- cột phụ: dòng cùng created_at theo thứ tự Postgres trả).
SELECT id, group_id, coupon_id, coupon_code, coupon_kind::text AS coupon_kind, shop_id, discount_amount, created_at
FROM marketing.payment_discounts
WHERE coupon_id = sqlc.arg(coupon_id)
ORDER BY created_at DESC
LIMIT 100;
