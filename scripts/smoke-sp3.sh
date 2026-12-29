#!/usr/bin/env bash
# scripts/smoke-sp3.sh — smoke KHÔNG GHI DB cho các route SP3 lát 3c–3g và SP4b
# lát 1 (4b1, giỏ hàng), lát 2 (4b2, chỉ đọc), lát 3 (4b3, lõi tiền), lát 4 (4b4, thao
# tác đơn), lát 5 (4b5, hoàn tiền), SP5 lát 1 (5l1, đọc flash sale), lát 3 (5l3, quản
# trị chiến dịch), lát 4 (5l4, người mua flash sale), SP6 lát 1 (6l1, health, metrics,
# hai route đọc của người dùng, quản trị tìm kiếm và product view), SP6 lát 2 (6l2, thông
# báo) sau khi cắt sang Go.
# Runbook: docs/runbook-cat-3c-3g.md, docs/runbook-sp4b-lat{1,2,3,4,5}.md,
# docs/runbook-sp5-lat{1,3,4}.md, docs/runbook-sp6-lat{1,2}.md.
#
# Mọi ca chỉ đi đường dừng TRƯỚC khi chạm dữ liệu: không token (401), thiếu
# CSRF (403), thiếu quyền (403), hay lỗi validate / ParseUUIDPipe / thiếu
# Idempotency-Key (400). GET chỉ đọc; lát 4b1 không có ca GET kèm token vì
# GET /cart tạo giỏ. Không ca nào gửi thân hợp lệ tới route ghi, trừ một ca purchase
# của lát 5l4 vào chiến dịch không tồn tại (404, ghi rồi xoá một dòng idempotency_keys).
# Không ca nào dùng tài khoản SELLER. ADMIN chỉ dùng ở lát 5l3 và 6l1 (kiểu adm): ca
# dừng ở 400 hay 404, ca đếm DLQ, và ca dựng lại product view với batchSize 0 (không đụng
# sản phẩm nào). Thêm một phiên login/logout của ADMIN. Tác dụng phụ duy nhất:
# một phiên login/logout của tài khoản smoke (2 dòng audit), khoá rate limit
# Redis do chính API tạo (POST /reviews dùng 1/3 lượt mỗi giờ, báo cáo 1/5
# lượt mỗi ngày của tài khoản smoke; lát 4b3 dùng 3 trong 10 token của bucket
# checkout, hồi 1 token mỗi 6 giây). Ca IPN của 4b3 không có chữ ký nên bị từ chối
# trước khi đọc DB.
#
# Dùng, từ gốc repo, sau khi nạp env (không in mật khẩu):
#   set -a; . ./.env; set +a
#   SMOKE_EMAIL=user_049991@flashsale.com scripts/smoke-sp3.sh 3c
#   SMOKE_EMAIL=… scripts/smoke-sp3.sh 3c "PATCH /api/v1/shops/me"   # chỉ ca của một rule
#
# Biến:
#   BASE           gốc URL, mặc định http://localhost:8000 (proxy). Trước HUP có
#                  thể trỏ thẳng Go api (http://localhost:8180) để biết Go đã có route.
#   SMOKE_EMAIL    bắt buộc; tài khoản USER dự trữ (vd user_04999x). KHÔNG dùng
#                  tài khoản SMOKE_USER, SELLER hay ADMIN.
#   SMOKE_PASSWORD mặc định $SEED_USER_PASSWORD.
#   ADMIN_EMAIL    chỉ lát 5l3, 6l1; mặc định admin@flashsale.com.
#   ADMIN_PASSWORD mặc định $SEED_USER_PASSWORD.
#   SMOKE_XFF      X-Forwarded-For, mặc định 10.150.3.<số theo lát>. Login giới hạn
#                  5 lần mỗi phút cho mỗi IP: chạy lại cùng lát nhiều lần thì cách
#                  nhau ít nhất 15 giây, hay đổi SMOKE_XFF.
#   GO_LOG         (tuỳ chọn) file log JSON của Go api: mỗi ca in thêm "go=có"
#                  nếu correlationId của ca có trong log, tức proxy đã đưa request
#                  sang Go.
# Thoát 0 khi mọi ca đạt, 1 khi có ca trượt, 2 khi sai tham số hay login hỏng.
set -euo pipefail

LAT=${1:-}
LOC=${2:-}
BASE=${BASE:-http://localhost:8000}
case "$LAT" in 3c) so=1 ;; 3d1) so=2 ;; 3d2) so=3 ;; 3e) so=4 ;; 3f) so=5 ;; 3g) so=6 ;; 4b1) so=7 ;; 4b2) so=8 ;; 4b3) so=10 ;; 4b4) so=11 ;; 4b5) so=12 ;; 5l1) so=13 ;; 5l3) so=14 ;; 5l4) so=15 ;; 6l1) so=16 ;; 6l2) so=17 ;; *) so=9 ;; esac
XFF=${SMOKE_XFF:-10.150.3.$so}
PW=${SMOKE_PASSWORD:-${SEED_USER_PASSWORD:-}}
VANG=00000000-0000-4000-8000-00000000dead
# Lát 5l4: join và purchase chỉ 5 lượt mỗi 10 giây cho một user và một path. Id đổi mỗi lần
# chạy thì smoke thẳng Go, thẳng Nest, qua proxy liền nhau không dính 429.
MOI=00000000-0000-4000-8000-$(date +%H%M%S%N | cut -c1-12)
RAC=khong-phai-uuid

if [[ -z "$LAT" || -z "${SMOKE_EMAIL:-}" || -z "$PW" ]]; then
	echo "cần: <lát 3c|3d1|3d2|3e|3f|3g|4b1|4b2|4b3|4b4|4b5|5l1|5l3|5l4|6l1|6l2>, SMOKE_EMAIL và SMOKE_PASSWORD (hay SEED_USER_PASSWORD)" >&2
	exit 2
fi
case "$SMOKE_EMAIL" in
	*admin* | *seller* | "${SMOKE_USER:-khong-co}")
		echo "SMOKE_EMAIL phải là tài khoản USER dự trữ, không phải SMOKE_USER, SELLER hay ADMIN" >&2
		exit 2
		;;
esac

# Ca: lát | rule (mẫu routes.yaml) | method | path thật | kiểu | thân | status | đoạn msg
# kiểu: an = không token; tok = token USER, không CSRF; csrf = token USER + CSRF;
# adm = token ADMIN + CSRF; khoa = như csrf, thêm Idempotency-Key.
# Thân "-" = không gửi thân.
CA=$(
	cat <<EOF
3c|POST /api/v1/seller-application/apply|POST|/api/v1/seller-application/apply|an|{}|401|Token không tồn tại
3c|POST /api/v1/seller-application/apply|POST|/api/v1/seller-application/apply|tok|{}|403|CSRF token invalid or missing
3c|POST /api/v1/seller-application/apply|POST|/api/v1/seller-application/apply|csrf|{}|400|
3c|GET /api/v1/seller-application/me|GET|/api/v1/seller-application/me|an|-|401|Token không tồn tại
3c|GET /api/v1/seller-application/me|GET|/api/v1/seller-application/me|tok|-|200|
3c|GET /api/v1/seller-application/pending|GET|/api/v1/seller-application/pending|an|-|401|Token không tồn tại
3c|GET /api/v1/seller-application/pending|GET|/api/v1/seller-application/pending|tok|-|403|lacks 'seller_application:read'
3c|PATCH /api/v1/seller-application/{id}/approve|PATCH|/api/v1/seller-application/$VANG/approve|an|{}|401|Token không tồn tại
3c|PATCH /api/v1/seller-application/{id}/approve|PATCH|/api/v1/seller-application/$VANG/approve|tok|{}|403|CSRF token invalid or missing
3c|PATCH /api/v1/seller-application/{id}/approve|PATCH|/api/v1/seller-application/$VANG/approve|csrf|{}|403|lacks 'seller_application:update'
3c|PATCH /api/v1/seller-application/{id}/reject|PATCH|/api/v1/seller-application/$VANG/reject|an|{}|401|Token không tồn tại
3c|PATCH /api/v1/seller-application/{id}/reject|PATCH|/api/v1/seller-application/$VANG/reject|tok|{}|403|CSRF token invalid or missing
3c|PATCH /api/v1/seller-application/{id}/reject|PATCH|/api/v1/seller-application/$VANG/reject|csrf|{}|403|lacks 'seller_application:update'
3c|PATCH /api/v1/shops/me|PATCH|/api/v1/shops/me|an|{}|401|Token không tồn tại
3c|PATCH /api/v1/shops/me|PATCH|/api/v1/shops/me|tok|{}|403|CSRF token invalid or missing
3c|PATCH /api/v1/shops/me|PATCH|/api/v1/shops/me|csrf|{}|403|lacks 'shop:update'
3c|PATCH /api/v1/shops/me/status|PATCH|/api/v1/shops/me/status|an|{}|401|Token không tồn tại
3c|PATCH /api/v1/shops/me/status|PATCH|/api/v1/shops/me/status|tok|{}|403|CSRF token invalid or missing
3c|PATCH /api/v1/shops/me/status|PATCH|/api/v1/shops/me/status|csrf|{}|403|lacks 'shop:update'
3c|GET /api/v1/shops/admin/list|GET|/api/v1/shops/admin/list|an|-|401|Token không tồn tại
3c|GET /api/v1/shops/admin/list|GET|/api/v1/shops/admin/list|tok|-|403|lacks 'shop:delete'
3c|PATCH /api/v1/shops/admin/{id}/ban|PATCH|/api/v1/shops/admin/$VANG/ban|an|{}|401|Token không tồn tại
3c|PATCH /api/v1/shops/admin/{id}/ban|PATCH|/api/v1/shops/admin/$VANG/ban|tok|{}|403|CSRF token invalid or missing
3c|PATCH /api/v1/shops/admin/{id}/ban|PATCH|/api/v1/shops/admin/$VANG/ban|csrf|{}|403|lacks 'shop:delete'
3c|PATCH /api/v1/shops/admin/{id}/unban|PATCH|/api/v1/shops/admin/$VANG/unban|an|{}|401|Token không tồn tại
3c|PATCH /api/v1/shops/admin/{id}/unban|PATCH|/api/v1/shops/admin/$VANG/unban|tok|{}|403|CSRF token invalid or missing
3c|PATCH /api/v1/shops/admin/{id}/unban|PATCH|/api/v1/shops/admin/$VANG/unban|csrf|{}|403|lacks 'shop:delete'
3d1|POST /api/v1/products/{productId}/images|POST|/api/v1/products/$VANG/images|an|{}|401|Token không tồn tại
3d1|POST /api/v1/products/{productId}/images|POST|/api/v1/products/$VANG/images|tok|{}|403|CSRF token invalid or missing
3d1|POST /api/v1/products/{productId}/images|POST|/api/v1/products/$VANG/images|csrf|{}|403|lacks 'product:image:manage'
3d1|PATCH /api/v1/products/{productId}/images/{imageId}/main|PATCH|/api/v1/products/$VANG/images/$VANG/main|an|{}|401|Token không tồn tại
3d1|PATCH /api/v1/products/{productId}/images/{imageId}/main|PATCH|/api/v1/products/$VANG/images/$VANG/main|tok|{}|403|CSRF token invalid or missing
3d1|PATCH /api/v1/products/{productId}/images/{imageId}/main|PATCH|/api/v1/products/$VANG/images/$VANG/main|csrf|{}|403|lacks 'product:image:manage'
3d1|DELETE /api/v1/products/{productId}/images/{imageId}|DELETE|/api/v1/products/$VANG/images/$VANG|an|-|401|Token không tồn tại
3d1|DELETE /api/v1/products/{productId}/images/{imageId}|DELETE|/api/v1/products/$VANG/images/$VANG|tok|-|403|CSRF token invalid or missing
3d1|DELETE /api/v1/products/{productId}/images/{imageId}|DELETE|/api/v1/products/$VANG/images/$VANG|csrf|-|403|lacks 'product:image:manage'
3d2|POST /api/v1/upload/presigned|POST|/api/v1/upload/presigned|an|{}|401|Token không tồn tại
3d2|POST /api/v1/upload/presigned|POST|/api/v1/upload/presigned|tok|{}|403|CSRF token invalid or missing
3d2|POST /api/v1/upload/presigned|POST|/api/v1/upload/presigned|csrf|{}|403|lacks 'upload:create'
3d2|POST /api/v1/upload/confirm|POST|/api/v1/upload/confirm|an|{}|401|Token không tồn tại
3d2|POST /api/v1/upload/confirm|POST|/api/v1/upload/confirm|tok|{}|403|CSRF token invalid or missing
3d2|POST /api/v1/upload/confirm|POST|/api/v1/upload/confirm|csrf|{}|403|lacks 'upload:create'
3d2|DELETE /api/v1/upload/{id}|DELETE|/api/v1/upload/$VANG|an|-|401|Token không tồn tại
3d2|DELETE /api/v1/upload/{id}|DELETE|/api/v1/upload/$VANG|tok|-|403|CSRF token invalid or missing
3d2|DELETE /api/v1/upload/{id}|DELETE|/api/v1/upload/$VANG|csrf|-|403|lacks 'upload:create'
3d2|POST /api/v1/upload/review-image|POST|/api/v1/upload/review-image|an|{}|401|Token không tồn tại
3d2|POST /api/v1/upload/review-image|POST|/api/v1/upload/review-image|tok|{}|403|CSRF token invalid or missing
3d2|POST /api/v1/upload/review-image|POST|/api/v1/upload/review-image|csrf|{}|400|
3d2|POST /api/v1/upload/review-video|POST|/api/v1/upload/review-video|an|{}|401|Token không tồn tại
3d2|POST /api/v1/upload/review-video|POST|/api/v1/upload/review-video|tok|{}|403|CSRF token invalid or missing
3d2|POST /api/v1/upload/review-video|POST|/api/v1/upload/review-video|csrf|{}|400|
3d2|POST /api/v1/shops/me/logo/upload-url|POST|/api/v1/shops/me/logo/upload-url|an|{}|401|Token không tồn tại
3d2|POST /api/v1/shops/me/logo/upload-url|POST|/api/v1/shops/me/logo/upload-url|tok|{}|403|CSRF token invalid or missing
3d2|POST /api/v1/shops/me/logo/upload-url|POST|/api/v1/shops/me/logo/upload-url|csrf|{}|403|lacks 'shop:update'
3d2|PATCH /api/v1/shops/me/logo/confirm|PATCH|/api/v1/shops/me/logo/confirm|an|{}|401|Token không tồn tại
3d2|PATCH /api/v1/shops/me/logo/confirm|PATCH|/api/v1/shops/me/logo/confirm|tok|{}|403|CSRF token invalid or missing
3d2|PATCH /api/v1/shops/me/logo/confirm|PATCH|/api/v1/shops/me/logo/confirm|csrf|{}|403|lacks 'shop:update'
3e|POST /api/v1/products|POST|/api/v1/products|an|{}|401|Token không tồn tại
3e|POST /api/v1/products|POST|/api/v1/products|tok|{}|403|CSRF token invalid or missing
3e|POST /api/v1/products|POST|/api/v1/products|csrf|{}|403|lacks 'product:create'
3e|PATCH /api/v1/products/{id}|PATCH|/api/v1/products/$VANG|an|{}|401|Token không tồn tại
3e|PATCH /api/v1/products/{id}|PATCH|/api/v1/products/$VANG|tok|{}|403|CSRF token invalid or missing
3e|PATCH /api/v1/products/{id}|PATCH|/api/v1/products/$VANG|csrf|{}|403|lacks 'product:update'
3e|DELETE /api/v1/products/{id}|DELETE|/api/v1/products/$VANG|an|-|401|Token không tồn tại
3e|DELETE /api/v1/products/{id}|DELETE|/api/v1/products/$VANG|tok|-|403|CSRF token invalid or missing
3e|DELETE /api/v1/products/{id}|DELETE|/api/v1/products/$VANG|csrf|-|403|lacks 'product:delete'
3e|PATCH /api/v1/products/{id}/restore|PATCH|/api/v1/products/$VANG/restore|an|{}|401|Token không tồn tại
3e|PATCH /api/v1/products/{id}/restore|PATCH|/api/v1/products/$VANG/restore|tok|{}|403|CSRF token invalid or missing
3e|PATCH /api/v1/products/{id}/restore|PATCH|/api/v1/products/$VANG/restore|csrf|{}|403|lacks 'product:update'
3e|PATCH /api/v1/products/{id}/skus/{skuId}|PATCH|/api/v1/products/$VANG/skus/$VANG|an|{}|401|Token không tồn tại
3e|PATCH /api/v1/products/{id}/skus/{skuId}|PATCH|/api/v1/products/$VANG/skus/$VANG|tok|{}|403|CSRF token invalid or missing
3e|PATCH /api/v1/products/{id}/skus/{skuId}|PATCH|/api/v1/products/$VANG/skus/$VANG|csrf|{}|403|lacks 'product:update'
3e|POST /api/v1/products/{id}/attributes|POST|/api/v1/products/$VANG/attributes|an|{}|401|Token không tồn tại
3e|POST /api/v1/products/{id}/attributes|POST|/api/v1/products/$VANG/attributes|tok|{}|403|CSRF token invalid or missing
3e|POST /api/v1/products/{id}/attributes|POST|/api/v1/products/$VANG/attributes|csrf|{}|403|lacks 'product:manage-sub'
3e|POST /api/v1/products/{id}/skus|POST|/api/v1/products/$VANG/skus|an|{}|401|Token không tồn tại
3e|POST /api/v1/products/{id}/skus|POST|/api/v1/products/$VANG/skus|tok|{}|403|CSRF token invalid or missing
3e|POST /api/v1/products/{id}/skus|POST|/api/v1/products/$VANG/skus|csrf|{}|403|lacks 'product:manage-sub'
3f|GET /api/v1/vouchers|GET|/api/v1/vouchers|an|-|401|Token không tồn tại
3f|GET /api/v1/vouchers|GET|/api/v1/vouchers|tok|-|200|
3f|GET /api/v1/vouchers/my|GET|/api/v1/vouchers/my|an|-|401|Token không tồn tại
3f|GET /api/v1/vouchers/my|GET|/api/v1/vouchers/my|tok|-|200|
3f|GET /api/v1/vouchers/{code}|GET|/api/v1/vouchers/SMOKE-KHONG-CO|an|-|401|Token không tồn tại
3f|GET /api/v1/vouchers/{code}|GET|/api/v1/vouchers/SMOKE-KHONG-CO|tok|-|404|
3f|POST /api/v1/vouchers/claim|POST|/api/v1/vouchers/claim|an|{}|401|Token không tồn tại
3f|POST /api/v1/vouchers/claim|POST|/api/v1/vouchers/claim|tok|{}|403|CSRF token invalid or missing
3f|POST /api/v1/vouchers/claim|POST|/api/v1/vouchers/claim|csrf|{}|400|
3f|GET /api/v1/shops/{id}/vouchers|GET|/api/v1/shops/$VANG/vouchers|an|-|401|Token không tồn tại
3f|GET /api/v1/shops/{id}/vouchers|GET|/api/v1/shops/$RAC/vouchers|tok|-|400|
3f|POST /api/v1/dashboard/vouchers|POST|/api/v1/dashboard/vouchers|an|{}|401|Token không tồn tại
3f|POST /api/v1/dashboard/vouchers|POST|/api/v1/dashboard/vouchers|tok|{}|403|CSRF token invalid or missing
3f|POST /api/v1/dashboard/vouchers|POST|/api/v1/dashboard/vouchers|csrf|{}|403|lacks 'voucher:create:shop'
3f|GET /api/v1/dashboard/vouchers|GET|/api/v1/dashboard/vouchers|an|-|401|Token không tồn tại
3f|GET /api/v1/dashboard/vouchers|GET|/api/v1/dashboard/vouchers|tok|-|200|
3f|PATCH /api/v1/dashboard/vouchers/{id}|PATCH|/api/v1/dashboard/vouchers/$VANG|an|{}|401|Token không tồn tại
3f|PATCH /api/v1/dashboard/vouchers/{id}|PATCH|/api/v1/dashboard/vouchers/$VANG|tok|{}|403|CSRF token invalid or missing
3f|PATCH /api/v1/dashboard/vouchers/{id}|PATCH|/api/v1/dashboard/vouchers/$VANG|csrf|{}|403|lacks 'voucher:manage:shop'
3f|DELETE /api/v1/dashboard/vouchers/{id}|DELETE|/api/v1/dashboard/vouchers/$VANG|an|-|401|Token không tồn tại
3f|DELETE /api/v1/dashboard/vouchers/{id}|DELETE|/api/v1/dashboard/vouchers/$VANG|tok|-|403|CSRF token invalid or missing
3f|DELETE /api/v1/dashboard/vouchers/{id}|DELETE|/api/v1/dashboard/vouchers/$VANG|csrf|-|403|lacks 'voucher:manage:shop'
3f|GET /api/v1/dashboard/vouchers/{id}/stats|GET|/api/v1/dashboard/vouchers/$VANG/stats|an|-|401|Token không tồn tại
3f|GET /api/v1/dashboard/vouchers/{id}/stats|GET|/api/v1/dashboard/vouchers/$VANG/stats|tok|-|403|lacks 'voucher:manage:shop'
3f|POST /api/v1/admin/vouchers|POST|/api/v1/admin/vouchers|an|{}|401|Token không tồn tại
3f|POST /api/v1/admin/vouchers|POST|/api/v1/admin/vouchers|tok|{}|403|CSRF token invalid or missing
3f|POST /api/v1/admin/vouchers|POST|/api/v1/admin/vouchers|csrf|{}|403|lacks 'voucher:create:platform'
3f|GET /api/v1/admin/vouchers|GET|/api/v1/admin/vouchers|an|-|401|Token không tồn tại
3f|GET /api/v1/admin/vouchers|GET|/api/v1/admin/vouchers|tok|-|403|lacks 'voucher:manage:platform'
3f|PATCH /api/v1/admin/vouchers/{id}|PATCH|/api/v1/admin/vouchers/$VANG|an|{}|401|Token không tồn tại
3f|PATCH /api/v1/admin/vouchers/{id}|PATCH|/api/v1/admin/vouchers/$VANG|tok|{}|403|CSRF token invalid or missing
3f|PATCH /api/v1/admin/vouchers/{id}|PATCH|/api/v1/admin/vouchers/$VANG|csrf|{}|403|lacks 'voucher:manage:platform'
3f|DELETE /api/v1/admin/vouchers/{id}|DELETE|/api/v1/admin/vouchers/$VANG|an|-|401|Token không tồn tại
3f|DELETE /api/v1/admin/vouchers/{id}|DELETE|/api/v1/admin/vouchers/$VANG|tok|-|403|CSRF token invalid or missing
3f|DELETE /api/v1/admin/vouchers/{id}|DELETE|/api/v1/admin/vouchers/$VANG|csrf|-|403|lacks 'voucher:manage:platform'
3f|GET /api/v1/admin/vouchers/{id}/audit|GET|/api/v1/admin/vouchers/$VANG/audit|an|-|401|Token không tồn tại
3f|GET /api/v1/admin/vouchers/{id}/audit|GET|/api/v1/admin/vouchers/$VANG/audit|tok|-|403|lacks 'voucher:audit'
3g|GET /api/v1/reviews/me|GET|/api/v1/reviews/me|an|-|401|Token không tồn tại
3g|GET /api/v1/reviews/me|GET|/api/v1/reviews/me|tok|-|200|
3g|GET /api/v1/seller/reviews|GET|/api/v1/seller/reviews|an|-|401|Token không tồn tại
3g|GET /api/v1/seller/reviews|GET|/api/v1/seller/reviews|tok|-|200|
3g|GET /api/v1/admin/reviews/queue|GET|/api/v1/admin/reviews/queue|an|-|401|Token không tồn tại
3g|GET /api/v1/admin/reviews/queue|GET|/api/v1/admin/reviews/queue|tok|-|403|lacks 'review:moderate'
3g|POST /api/v1/reviews/{id}/votes|POST|/api/v1/reviews/$RAC/votes|an|-|401|Token không tồn tại
3g|POST /api/v1/reviews/{id}/votes|POST|/api/v1/reviews/$RAC/votes|tok|-|403|CSRF token invalid or missing
3g|POST /api/v1/reviews/{id}/votes|POST|/api/v1/reviews/$RAC/votes|csrf|-|400|uuid is expected
3g|DELETE /api/v1/reviews/{id}/votes|DELETE|/api/v1/reviews/$RAC/votes|an|-|401|Token không tồn tại
3g|DELETE /api/v1/reviews/{id}/votes|DELETE|/api/v1/reviews/$RAC/votes|tok|-|403|CSRF token invalid or missing
3g|DELETE /api/v1/reviews/{id}/votes|DELETE|/api/v1/reviews/$RAC/votes|csrf|-|400|uuid is expected
3g|POST /api/v1/reviews/{id}/reports|POST|/api/v1/reviews/$RAC/reports|an|{}|401|Token không tồn tại
3g|POST /api/v1/reviews/{id}/reports|POST|/api/v1/reviews/$RAC/reports|tok|{}|403|CSRF token invalid or missing
3g|POST /api/v1/reviews/{id}/reports|POST|/api/v1/reviews/$RAC/reports|csrf|{}|400|
3g|PATCH /api/v1/seller/reviews/{id}/reply|PATCH|/api/v1/seller/reviews/$VANG/reply|an|{}|401|Token không tồn tại
3g|PATCH /api/v1/seller/reviews/{id}/reply|PATCH|/api/v1/seller/reviews/$VANG/reply|tok|{}|403|CSRF token invalid or missing
3g|PATCH /api/v1/seller/reviews/{id}/reply|PATCH|/api/v1/seller/reviews/$VANG/reply|csrf|{}|403|lacks 'review:reply'
3g|PATCH /api/v1/admin/reviews/{id}/status|PATCH|/api/v1/admin/reviews/$VANG/status|an|{}|401|Token không tồn tại
3g|PATCH /api/v1/admin/reviews/{id}/status|PATCH|/api/v1/admin/reviews/$VANG/status|tok|{}|403|CSRF token invalid or missing
3g|PATCH /api/v1/admin/reviews/{id}/status|PATCH|/api/v1/admin/reviews/$VANG/status|csrf|{}|403|lacks 'review:moderate'
3g|DELETE /api/v1/reviews/{id}|DELETE|/api/v1/reviews/$RAC|an|-|401|Token không tồn tại
3g|DELETE /api/v1/reviews/{id}|DELETE|/api/v1/reviews/$RAC|tok|-|403|CSRF token invalid or missing
3g|DELETE /api/v1/reviews/{id}|DELETE|/api/v1/reviews/$RAC|csrf|-|400|uuid is expected
3g|PATCH /api/v1/reviews/{id}|PATCH|/api/v1/reviews/$RAC|an|{}|401|Token không tồn tại
3g|PATCH /api/v1/reviews/{id}|PATCH|/api/v1/reviews/$RAC|tok|{}|403|CSRF token invalid or missing
3g|PATCH /api/v1/reviews/{id}|PATCH|/api/v1/reviews/$RAC|csrf|{}|400|uuid is expected
3g|POST /api/v1/reviews|POST|/api/v1/reviews|an|{}|401|Token không tồn tại
3g|POST /api/v1/reviews|POST|/api/v1/reviews|tok|{}|403|CSRF token invalid or missing
3g|POST /api/v1/reviews|POST|/api/v1/reviews|csrf|{}|400|Idempotency-Key
4b1|GET /api/v1/cart|GET|/api/v1/cart|an|-|401|Token không tồn tại
4b1|GET /api/v1/cart/validation|GET|/api/v1/cart/validation|an|-|401|Token không tồn tại
4b1|PATCH /api/v1/cart/items/{id}/select|PATCH|/api/v1/cart/items/$VANG/select|an|{}|401|Token không tồn tại
4b1|PATCH /api/v1/cart/items/{id}/select|PATCH|/api/v1/cart/items/$VANG/select|tok|{}|403|CSRF token invalid or missing
4b1|PATCH /api/v1/cart/items/{id}/select|PATCH|/api/v1/cart/items/$VANG/select|csrf|{}|400|isSelected phải là boolean
4b1|PATCH /api/v1/cart/items/{id}|PATCH|/api/v1/cart/items/$VANG|an|{}|401|Token không tồn tại
4b1|PATCH /api/v1/cart/items/{id}|PATCH|/api/v1/cart/items/$VANG|tok|{}|403|CSRF token invalid or missing
4b1|PATCH /api/v1/cart/items/{id}|PATCH|/api/v1/cart/items/$VANG|csrf|{}|400|quantity phải là số nguyên
4b1|DELETE /api/v1/cart/items/{id}|DELETE|/api/v1/cart/items/$RAC|an|-|401|Token không tồn tại
4b1|DELETE /api/v1/cart/items/{id}|DELETE|/api/v1/cart/items/$RAC|tok|-|403|CSRF token invalid or missing
4b1|DELETE /api/v1/cart/items/{id}|DELETE|/api/v1/cart/items/$RAC|csrf|-|400|uuid is expected
4b1|POST /api/v1/cart/items|POST|/api/v1/cart/items|an|{}|401|Token không tồn tại
4b1|POST /api/v1/cart/items|POST|/api/v1/cart/items|tok|{}|403|CSRF token invalid or missing
4b1|POST /api/v1/cart/items|POST|/api/v1/cart/items|csrf|{}|400|skuId phải là UUID hợp lệ
4b1|DELETE /api/v1/cart|DELETE|/api/v1/cart|an|-|401|Token không tồn tại
4b1|DELETE /api/v1/cart|DELETE|/api/v1/cart|tok|-|403|CSRF token invalid or missing
4b2|GET /api/v1/orders/seller/stats|GET|/api/v1/orders/seller/stats|an|-|401|Token không tồn tại
4b2|GET /api/v1/orders/seller/stats|GET|/api/v1/orders/seller/stats|tok|-|403|Chỉ seller được truy cập stats
4b2|GET /api/v1/payments/providers|GET|/api/v1/payments/providers|an|-|401|Token không tồn tại
4b2|GET /api/v1/payments/providers|GET|/api/v1/payments/providers|tok|-|200|
4b2|GET /api/v1/refund-requests/me|GET|/api/v1/refund-requests/me|an|-|401|Token không tồn tại
4b2|GET /api/v1/refund-requests/me|GET|/api/v1/refund-requests/me|tok|-|200|
4b2|GET /api/v1/webhooks/vnpay/return|GET|/api/v1/webhooks/vnpay/return|an|-|200|"success":false
4b2|GET /api/v1/orders|GET|/api/v1/orders|an|-|401|Token không tồn tại
4b2|GET /api/v1/orders|GET|/api/v1/orders|tok|-|200|
4b2|GET /api/v1/orders|GET|/api/v1/orders?limit=0|tok|-|400|limit must not be less than 1
4b2|GET /api/v1/orders/{id}/timeline|GET|/api/v1/orders/$VANG/timeline|an|-|401|Token không tồn tại
4b2|GET /api/v1/orders/{id}/timeline|GET|/api/v1/orders/$VANG/timeline|tok|-|404|không tồn tại
4b2|GET /api/v1/orders/{id}|GET|/api/v1/orders/$VANG|an|-|401|Token không tồn tại
4b2|GET /api/v1/orders/{id}|GET|/api/v1/orders/$RAC|tok|-|400|uuid is expected
4b2|GET /api/v1/orders/{id}|GET|/api/v1/orders/$VANG|tok|-|404|không tồn tại
4b2|GET /api/v1/payments/{id}|GET|/api/v1/payments/$VANG|an|-|401|Token không tồn tại
4b2|GET /api/v1/payments/{id}|GET|/api/v1/payments/$VANG|tok|-|404|not found
4b2|GET /api/v1/refund-requests/{id}|GET|/api/v1/refund-requests/$VANG|an|-|401|Token không tồn tại
4b2|GET /api/v1/refund-requests/{id}|GET|/api/v1/refund-requests/$VANG|tok|-|404|Refund request not found
4b2|GET /api/v1/admin/payments|GET|/api/v1/admin/payments|an|-|401|Token không tồn tại
4b2|GET /api/v1/admin/payments|GET|/api/v1/admin/payments|tok|-|403|lacks 'payment:read-all'
4b2|GET /api/v1/admin/payments/{id}/transactions|GET|/api/v1/admin/payments/$VANG/transactions|an|-|401|Token không tồn tại
4b2|GET /api/v1/admin/payments/{id}/transactions|GET|/api/v1/admin/payments/$VANG/transactions|tok|-|403|lacks 'payment:read-all'
4b2|GET /api/v1/admin/refund-requests|GET|/api/v1/admin/refund-requests|an|-|401|Token không tồn tại
4b2|GET /api/v1/admin/refund-requests|GET|/api/v1/admin/refund-requests|tok|-|403|lacks 'refund:manage'
4b2|GET /api/v1/admin/refund-requests/{id}|GET|/api/v1/admin/refund-requests/$VANG|an|-|401|Token không tồn tại
4b2|GET /api/v1/admin/refund-requests/{id}|GET|/api/v1/admin/refund-requests/$VANG|tok|-|403|lacks 'refund:manage'
4b3|POST /api/v1/checkout/preview-discount|POST|/api/v1/checkout/preview-discount|an|{}|401|Token không tồn tại
4b3|POST /api/v1/checkout/preview-discount|POST|/api/v1/checkout/preview-discount|tok|{}|403|CSRF token invalid or missing
4b3|POST /api/v1/checkout/preview-discount|POST|/api/v1/checkout/preview-discount|csrf|{"couponCodes":"NT10"}|400|couponCodes must be an array
4b3|GET /api/v1/webhooks/vnpay/ipn|GET|/api/v1/webhooks/vnpay/ipn|an|-|200|"RspCode":"97"
4b3|POST /api/v1/webhooks/momo/ipn|POST|/api/v1/webhooks/momo/ipn|an|{}|204|
4b3|POST /api/v1/webhooks/mock/ipn|POST|/api/v1/webhooks/mock/ipn|an|{}|200|"RspCode":"97"
4b3|POST /api/v1/payments|POST|/api/v1/payments|an|{}|401|Token không tồn tại
4b3|POST /api/v1/payments|POST|/api/v1/payments|tok|{}|403|CSRF token invalid or missing
4b3|POST /api/v1/payments|POST|/api/v1/payments|csrf|{}|400|IDEMPOTENCY_KEY_MISSING
4b3|POST /api/v1/checkout|POST|/api/v1/checkout|an|{}|401|Token không tồn tại
4b3|POST /api/v1/checkout|POST|/api/v1/checkout|tok|{}|403|CSRF token invalid or missing
4b3|POST /api/v1/checkout|POST|/api/v1/checkout|csrf|{"couponCodes":"NT10"}|400|couponCodes must be an array
4b3|POST /api/v1/checkout|POST|/api/v1/checkout|csrf|{}|400|IDEMPOTENCY_KEY_MISSING
4b4|PATCH /api/v1/orders/{id}/confirm|PATCH|/api/v1/orders/$VANG/confirm|an|{}|401|Token không tồn tại
4b4|PATCH /api/v1/orders/{id}/confirm|PATCH|/api/v1/orders/$VANG/confirm|tok|{}|403|CSRF token invalid or missing
4b4|PATCH /api/v1/orders/{id}/confirm|PATCH|/api/v1/orders/$VANG/confirm|csrf|{}|400|IDEMPOTENCY_KEY_MISSING
4b4|PATCH /api/v1/orders/{id}/ship|PATCH|/api/v1/orders/$VANG/ship|an|{}|401|Token không tồn tại
4b4|PATCH /api/v1/orders/{id}/ship|PATCH|/api/v1/orders/$VANG/ship|tok|{}|403|CSRF token invalid or missing
4b4|PATCH /api/v1/orders/{id}/ship|PATCH|/api/v1/orders/$VANG/ship|csrf|{}|400|IDEMPOTENCY_KEY_MISSING
4b4|POST /api/v1/orders/{id}/confirm-delivered|POST|/api/v1/orders/$VANG/confirm-delivered|an|{}|401|Token không tồn tại
4b4|POST /api/v1/orders/{id}/confirm-delivered|POST|/api/v1/orders/$VANG/confirm-delivered|tok|{}|403|CSRF token invalid or missing
4b4|POST /api/v1/orders/{id}/confirm-delivered|POST|/api/v1/orders/$VANG/confirm-delivered|csrf|{}|400|IDEMPOTENCY_KEY_MISSING
4b4|POST /api/v1/orders/{id}/cancel|POST|/api/v1/orders/$VANG/cancel|an|{}|401|Token không tồn tại
4b4|POST /api/v1/orders/{id}/cancel|POST|/api/v1/orders/$VANG/cancel|tok|{}|403|CSRF token invalid or missing
4b4|POST /api/v1/orders/{id}/cancel|POST|/api/v1/orders/$VANG/cancel|csrf|{}|400|IDEMPOTENCY_KEY_MISSING
4b5|POST /api/v1/orders/{id}/refund-request|POST|/api/v1/orders/$VANG/refund-request|an|{}|401|Token không tồn tại
4b5|POST /api/v1/orders/{id}/refund-request|POST|/api/v1/orders/$VANG/refund-request|tok|{}|403|CSRF token invalid or missing
4b5|PATCH /api/v1/refund-requests/{id}/cancel|PATCH|/api/v1/refund-requests/$VANG/cancel|an|{}|401|Token không tồn tại
4b5|PATCH /api/v1/refund-requests/{id}/cancel|PATCH|/api/v1/refund-requests/$VANG/cancel|tok|{}|403|CSRF token invalid or missing
4b5|PATCH /api/v1/admin/refund-requests/{id}/reject|PATCH|/api/v1/admin/refund-requests/$VANG/reject|an|{}|401|Token không tồn tại
4b5|PATCH /api/v1/admin/refund-requests/{id}/reject|PATCH|/api/v1/admin/refund-requests/$VANG/reject|csrf|{}|403|lacks 'refund:manage'
4b5|PATCH /api/v1/admin/refund-requests/{id}/approve|PATCH|/api/v1/admin/refund-requests/$VANG/approve|an|{}|401|Token không tồn tại
4b5|PATCH /api/v1/admin/refund-requests/{id}/approve|PATCH|/api/v1/admin/refund-requests/$VANG/approve|csrf|{}|403|lacks 'refund:manage'
4b5|POST /api/v1/admin/payments/{id}/refund|POST|/api/v1/admin/payments/$VANG/refund|an|{}|401|Token không tồn tại
4b5|POST /api/v1/admin/payments/{id}/refund|POST|/api/v1/admin/payments/$VANG/refund|csrf|{}|403|lacks 'payment:refund'
4b5|PATCH /api/v1/admin/payments/{id}/refund-transactions/{txnId}/resolve|PATCH|/api/v1/admin/payments/$VANG/refund-transactions/$VANG/resolve|an|{}|401|Token không tồn tại
4b5|PATCH /api/v1/admin/payments/{id}/refund-transactions/{txnId}/resolve|PATCH|/api/v1/admin/payments/$VANG/refund-transactions/$VANG/resolve|csrf|{}|403|lacks 'refund:manage'
5l1|GET /api/v1/flash-sale/campaigns|GET|/api/v1/flash-sale/campaigns|an|-|200|Thao tác thành công
5l1|GET /api/v1/flash-sale/campaigns|GET|/api/v1/flash-sale/campaigns?status=xyz|an|-|400|Status không hợp lệ
5l1|GET /api/v1/flash-sale/campaigns|GET|/api/v1/flash-sale/campaigns?limit=0|an|-|400|limit must not be less than 1
5l1|GET /api/v1/flash-sale/campaigns/{idOrSlug}|GET|/api/v1/flash-sale/campaigns/khong-co-chien-dich|an|-|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l1|GET /api/v1/flash-sale/campaigns/{idOrSlug}|GET|/api/v1/flash-sale/campaigns/$VANG|an|-|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l1|GET /api/v1/products/skus/search|GET|/api/v1/products/skus/search|an|-|401|Token không tồn tại
5l1|GET /api/v1/products/skus/search|GET|/api/v1/products/skus/search?limit=1|tok|-|200|Tìm SKU thành công
5l3|POST /api/v1/flash-sale/campaigns|POST|/api/v1/flash-sale/campaigns|an|{}|401|Token không tồn tại
5l3|POST /api/v1/flash-sale/campaigns|POST|/api/v1/flash-sale/campaigns|csrf|{}|403|lacks 'flash-sale:create'
5l3|PATCH /api/v1/flash-sale/campaigns/{id}|PATCH|/api/v1/flash-sale/campaigns/$VANG|an|{}|401|Token không tồn tại
5l3|PATCH /api/v1/flash-sale/campaigns/{id}|PATCH|/api/v1/flash-sale/campaigns/$VANG|csrf|{}|403|lacks 'flash-sale:update'
5l3|POST /api/v1/flash-sale/campaigns/{id}/items|POST|/api/v1/flash-sale/campaigns/$VANG/items|an|{}|401|Token không tồn tại
5l3|POST /api/v1/flash-sale/campaigns/{id}/items|POST|/api/v1/flash-sale/campaigns/$VANG/items|csrf|{}|403|lacks 'flash-sale:update'
5l3|DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}|DELETE|/api/v1/flash-sale/campaigns/$VANG/items/$VANG|an|-|401|Token không tồn tại
5l3|DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}|DELETE|/api/v1/flash-sale/campaigns/$VANG/items/$VANG|csrf|-|403|lacks 'flash-sale:update'
5l3|POST /api/v1/flash-sale/campaigns/{id}/schedule|POST|/api/v1/flash-sale/campaigns/$VANG/schedule|an|-|401|Token không tồn tại
5l3|POST /api/v1/flash-sale/campaigns/{id}/schedule|POST|/api/v1/flash-sale/campaigns/$VANG/schedule|csrf|-|403|lacks 'flash-sale:schedule'
5l3|POST /api/v1/flash-sale/campaigns/{id}/cancel|POST|/api/v1/flash-sale/campaigns/$VANG/cancel|an|-|401|Token không tồn tại
5l3|POST /api/v1/flash-sale/campaigns/{id}/cancel|POST|/api/v1/flash-sale/campaigns/$VANG/cancel|csrf|-|403|lacks 'flash-sale:schedule'
5l3|POST /api/v1/flash-sale/campaigns|POST|/api/v1/flash-sale/campaigns|adm|{}|400|VALIDATION_FAILED
5l3|PATCH /api/v1/flash-sale/campaigns/{id}|PATCH|/api/v1/flash-sale/campaigns/$VANG|adm|{"name":5}|400|VALIDATION_FAILED
5l3|PATCH /api/v1/flash-sale/campaigns/{id}|PATCH|/api/v1/flash-sale/campaigns/$VANG|adm|{}|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l3|POST /api/v1/flash-sale/campaigns/{id}/items|POST|/api/v1/flash-sale/campaigns/$VANG/items|adm|{}|400|VALIDATION_FAILED
5l3|POST /api/v1/flash-sale/campaigns/{id}/items|POST|/api/v1/flash-sale/campaigns/$VANG/items|adm|{"items":[{"skuId":"$VANG","flashSalePrice":"1","allocatedStock":1}]}|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l3|DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}|DELETE|/api/v1/flash-sale/campaigns/$RAC/items/$VANG|adm|-|400|uuid is expected
5l3|DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}|DELETE|/api/v1/flash-sale/campaigns/$VANG/items/$VANG|adm|-|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l3|POST /api/v1/flash-sale/campaigns/{id}/schedule|POST|/api/v1/flash-sale/campaigns/$RAC/schedule|adm|-|400|uuid is expected
5l3|POST /api/v1/flash-sale/campaigns/{id}/schedule|POST|/api/v1/flash-sale/campaigns/$VANG/schedule|adm|-|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l3|POST /api/v1/flash-sale/campaigns/{id}/cancel|POST|/api/v1/flash-sale/campaigns/$RAC/cancel|adm|-|400|uuid is expected
5l3|POST /api/v1/flash-sale/campaigns/{id}/cancel|POST|/api/v1/flash-sale/campaigns/$VANG/cancel|adm|-|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l4|POST /api/v1/flash-sale/campaigns/{id}/queue/join|POST|/api/v1/flash-sale/campaigns/$MOI/queue/join|an|-|401|Token không tồn tại
5l4|POST /api/v1/flash-sale/campaigns/{id}/queue/join|POST|/api/v1/flash-sale/campaigns/$MOI/queue/join|tok|-|403|CSRF token invalid or missing
5l4|POST /api/v1/flash-sale/campaigns/{id}/queue/join|POST|/api/v1/flash-sale/campaigns/$MOI/queue/join|csrf|-|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
5l4|POST /api/v1/flash-sale/campaigns/{id}/queue/join|POST|/api/v1/flash-sale/campaigns/$RAC/queue/join|csrf|-|400|uuid is expected
5l4|GET /api/v1/flash-sale/campaigns/{id}/queue/position|GET|/api/v1/flash-sale/campaigns/$MOI/queue/position|an|-|401|Token không tồn tại
5l4|GET /api/v1/flash-sale/campaigns/{id}/queue/position|GET|/api/v1/flash-sale/campaigns/$MOI/queue/position|tok|-|200|NOT_IN_QUEUE
5l4|GET /api/v1/flash-sale/campaigns/{id}/queue/position|GET|/api/v1/flash-sale/campaigns/$RAC/queue/position|tok|-|400|uuid is expected
5l4|POST /api/v1/flash-sale/campaigns/{id}/purchase|POST|/api/v1/flash-sale/campaigns/$MOI/purchase|an|{}|401|Token không tồn tại
5l4|POST /api/v1/flash-sale/campaigns/{id}/purchase|POST|/api/v1/flash-sale/campaigns/$MOI/purchase|tok|{}|403|CSRF token invalid or missing
5l4|POST /api/v1/flash-sale/campaigns/{id}/purchase|POST|/api/v1/flash-sale/campaigns/$MOI/purchase|csrf|{}|400|Idempotency-Key
5l4|POST /api/v1/flash-sale/campaigns/{id}/purchase|POST|/api/v1/flash-sale/campaigns/$MOI/purchase|khoa|{}|400|VALIDATION_FAILED
5l4|POST /api/v1/flash-sale/campaigns/{id}/purchase|POST|/api/v1/flash-sale/campaigns/$MOI/purchase|khoa|{"skuId":"$VANG","quantity":1}|404|FLASH_SALE_CAMPAIGN_NOT_FOUND
6l1|GET /api/v1/health/live|GET|/api/v1/health/live|an|-|200|"memory_heap":{"status":"up"}
6l1|GET /api/v1/health/ready|GET|/api/v1/health/ready|an|-|200|"elasticsearch":{"status":"up"
6l1|GET /api/v1/health|GET|/api/v1/health|an|-|200|"elasticsearch":{"status":"up"
6l1|GET /api/v1/shops/me|GET|/api/v1/shops/me|an|-|401|Token không tồn tại
6l1|GET /api/v1/shops/me|GET|/api/v1/shops/me|tok|-|403|lacks 'shop:read'
6l1|GET /api/v1/vouchers/my|GET|/api/v1/vouchers/my|an|-|401|Token không tồn tại
6l1|GET /api/v1/vouchers/my|GET|/api/v1/vouchers/my?limit=2|tok|-|200|Thao tác thành công
6l1|GET /api/v1/vouchers/my|GET|/api/v1/vouchers/my?status=xyz|tok|-|400|VALIDATION_FAILED
6l1|GET /api/v1/admin/search/dlq/size|GET|/api/v1/admin/search/dlq/size|an|-|401|Token không tồn tại
6l1|GET /api/v1/admin/search/dlq/size|GET|/api/v1/admin/search/dlq/size|tok|-|403|lacks 'search:admin'
6l1|GET /api/v1/admin/search/dlq/size|GET|/api/v1/admin/search/dlq/size|adm|-|200|"size":
6l1|POST /api/v1/admin/search/dlq/replay|POST|/api/v1/admin/search/dlq/replay|an|{}|401|Token không tồn tại
6l1|POST /api/v1/admin/search/dlq/replay|POST|/api/v1/admin/search/dlq/replay|tok|{}|403|CSRF token invalid or missing
6l1|POST /api/v1/admin/search/dlq/replay|POST|/api/v1/admin/search/dlq/replay|csrf|{}|403|lacks 'search:admin'
6l1|POST /api/v1/admin/search/reindex|POST|/api/v1/admin/search/reindex|an|{}|401|Token không tồn tại
6l1|POST /api/v1/admin/search/reindex|POST|/api/v1/admin/search/reindex|tok|{}|403|CSRF token invalid or missing
6l1|POST /api/v1/admin/search/reindex|POST|/api/v1/admin/search/reindex|csrf|{}|403|lacks 'search:admin'
6l1|POST /api/v1/admin/search/reindex|POST|/api/v1/admin/search/reindex|adm|{"fullBackfill":"co"}|400|VALIDATION_FAILED
6l1|POST /api/v1/admin/product-view/{id}/rebuild|POST|/api/v1/admin/product-view/$VANG/rebuild|an|{}|401|Token không tồn tại
6l1|POST /api/v1/admin/product-view/{id}/rebuild|POST|/api/v1/admin/product-view/$VANG/rebuild|tok|{}|403|CSRF token invalid or missing
6l1|POST /api/v1/admin/product-view/{id}/rebuild|POST|/api/v1/admin/product-view/$VANG/rebuild|csrf|{}|403|lacks 'product-view:rebuild'
6l1|POST /api/v1/admin/product-view/_rebuild-all|POST|/api/v1/admin/product-view/_rebuild-all|an|{}|401|Token không tồn tại
6l1|POST /api/v1/admin/product-view/_rebuild-all|POST|/api/v1/admin/product-view/_rebuild-all|tok|{}|403|CSRF token invalid or missing
6l1|POST /api/v1/admin/product-view/_rebuild-all|POST|/api/v1/admin/product-view/_rebuild-all|csrf|{}|403|lacks 'product-view:rebuild'
6l1|POST /api/v1/admin/product-view/_rebuild-all|POST|/api/v1/admin/product-view/_rebuild-all|adm|{"batchSize":0}|201|"rebuilt":0
6l1|GET /api/v1/metrics|GET|/api/v1/metrics|an|-|200|http_requests_total{
6l2|GET /api/v1/notifications|GET|/api/v1/notifications|an|-|401|Token không tồn tại
6l2|GET /api/v1/notifications|GET|/api/v1/notifications?limit=1&filter=unread|tok|-|200|"nextCursor":
6l2|GET /api/v1/notifications|GET|/api/v1/notifications?limit=0|tok|-|400|VALIDATION_FAILED
6l2|GET /api/v1/notifications/unread-count|GET|/api/v1/notifications/unread-count|an|-|401|Token không tồn tại
6l2|GET /api/v1/notifications/unread-count|GET|/api/v1/notifications/unread-count|tok|-|200|"count":
6l2|PATCH /api/v1/notifications/read-all|PATCH|/api/v1/notifications/read-all|an|-|401|Token không tồn tại
6l2|PATCH /api/v1/notifications/read-all|PATCH|/api/v1/notifications/read-all|tok|-|403|CSRF token invalid or missing
6l2|PATCH /api/v1/notifications/{id}/read|PATCH|/api/v1/notifications/$VANG/read|an|-|401|Token không tồn tại
6l2|PATCH /api/v1/notifications/{id}/read|PATCH|/api/v1/notifications/$VANG/read|tok|-|403|CSRF token invalid or missing
6l2|PATCH /api/v1/notifications/{id}/read|PATCH|/api/v1/notifications/$RAC/read|csrf|-|400|uuid is expected
6l2|PATCH /api/v1/notifications/{id}/read|PATCH|/api/v1/notifications/$VANG/read|csrf|-|404|Notification not found
6l2|GET /api/v1/me/notification-preferences|GET|/api/v1/me/notification-preferences|an|-|401|Token không tồn tại
6l2|GET /api/v1/me/notification-preferences|GET|/api/v1/me/notification-preferences|tok|-|200|"ORDER_PLACED"
6l2|PATCH /api/v1/me/notification-preferences|PATCH|/api/v1/me/notification-preferences|an|{}|401|Token không tồn tại
6l2|PATCH /api/v1/me/notification-preferences|PATCH|/api/v1/me/notification-preferences|tok|{}|403|CSRF token invalid or missing
6l2|PATCH /api/v1/me/notification-preferences|PATCH|/api/v1/me/notification-preferences|csrf|{}|400|VALIDATION_FAILED
EOF
)

CHON=$(printf '%s\n' "$CA" | awk -F'|' -v l="$LAT" -v r="$LOC" '$1 == l && (r == "" || $2 == r)')
if [[ -z "$CHON" ]]; then
	echo "không có ca nào cho lát '$LAT'${LOC:+ rule '$LOC'}" >&2
	exit 2
fi

TMP=$(mktemp -d)
chmod 700 "$TMP"
TOKEN=""
CSRF=""
AD_TOKEN=""
AD_CSRF=""
dang_xuat_mot() { # <token> <csrf> <jar>
	[[ -n "$1" ]] || return 0
	local s
	s=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/api/v1/auth/logout" \
		-H "Authorization: Bearer $1" -H "X-XSRF-TOKEN: $2" -H "X-Forwarded-For: $XFF" \
		-b "$3" -c "$3") || s=lỗi
	echo "logout: $s"
}
dang_xuat() {
	dang_xuat_mot "$TOKEN" "$CSRF" "$TMP/jar"
	dang_xuat_mot "$AD_TOKEN" "$AD_CSRF" "$TMP/jar-adm"
	rm -rf "$TMP"
}
trap dang_xuat EXIT

# dang_nhap <email> <mật khẩu> <jar>: đặt T, C là token và CSRF. Mật khẩu đi qua stdin
# của curl, không nằm trên dòng lệnh.
dang_nhap() {
	local s
	printf '{"email":"%s","password":"%s"}' "$1" "$2" >"$TMP/login.json"
	s=$(curl -s -o "$TMP/login.out" -w '%{http_code}' -X POST "$BASE/api/v1/auth/login" \
		-H 'Content-Type: application/json' -H "X-Forwarded-For: $XFF" -c "$3" --data-binary @"$TMP/login.json")
	rm -f "$TMP/login.json"
	if [[ "$s" != 201 ]]; then
		echo "login $1: $s (cần 201)" >&2
		exit 2
	fi
	T=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["data"]["accessToken"])' "$TMP/login.out")
	C=$(awk '$6 == "XSRF-TOKEN" {print $7}' "$3" | tail -1)
	rm -f "$TMP/login.out"
	if [[ -z "$T" || -z "$C" ]]; then
		echo "login không có accessToken hay cookie XSRF-TOKEN" >&2
		exit 2
	fi
	echo "login $1: 201"
}
dang_nhap "$SMOKE_EMAIL" "$PW" "$TMP/jar"
TOKEN=$T CSRF=$C
if grep -q '|adm|' <<<"$CHON"; then
	dang_nhap "${ADMIN_EMAIL:-admin@flashsale.com}" "${ADMIN_PASSWORD:-$PW}" "$TMP/jar-adm"
	AD_TOKEN=$T AD_CSRF=$C
fi

PHIEN=$(date -u +%H%M%S)
n=0
truot=0
while IFS='|' read -r lat rule method path kieu than st msg; do
	n=$((n + 1))
	cid="smoke-$lat-$PHIEN-$n"
	args=(-s -o "$TMP/out" -D "$TMP/hdr" -w '%{http_code}' -X "$method" "$BASE$path"
		-H "X-Correlation-ID: $cid" -H "X-Forwarded-For: $XFF")
	case "$kieu" in
		tok) args+=(-H "Authorization: Bearer $TOKEN") ;;
		csrf) args+=(-H "Authorization: Bearer $TOKEN" -H "X-XSRF-TOKEN: $CSRF" -b "$TMP/jar") ;;
		khoa) args+=(-H "Authorization: Bearer $TOKEN" -H "X-XSRF-TOKEN: $CSRF" -b "$TMP/jar" -H "Idempotency-Key: $cid") ;;
		adm) args+=(-H "Authorization: Bearer $AD_TOKEN" -H "X-XSRF-TOKEN: $AD_CSRF" -b "$TMP/jar-adm") ;;
	esac
	if [[ "$than" != - ]]; then
		args+=(-H 'Content-Type: application/json' --data-binary "$than")
	fi
	got=$(curl "${args[@]}") || got=lỗi
	body=$(head -c 300 "$TMP/out" | tr '\n' ' ')
	ok=1
	[[ "$got" == "$st" ]] || ok=0
	if [[ -n "$msg" ]] && ! grep -qF -- "$msg" "$TMP/out"; then ok=0; fi
	go=""
	if [[ -n "${GO_LOG:-}" ]]; then
		sleep 0.2
		if grep -qF -- "$cid" "$GO_LOG"; then go=" go=có"; else go=" go=KHÔNG"; fi
	fi
	if ((ok)); then
		printf 'ĐẠT  %-5s %-6s %s %s [%s]%s\n' "$kieu" "$method" "$path" "$got" "$cid" "$go"
	else
		truot=$((truot + 1))
		printf 'TRƯỢT %-5s %-6s %s: %s, cần %s%s [%s]%s\n    thân: %s\n' \
			"$kieu" "$method" "$path" "$got" "$st" "${msg:+ + \"$msg\"}" "$cid" "$go" "$body"
	fi
done <<<"$CHON"

echo "lát $LAT${LOC:+ ($LOC)}: $((n - truot))/$n ca đạt"
((truot == 0))
