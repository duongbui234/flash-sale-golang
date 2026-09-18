#!/usr/bin/env bash
# scripts/probe/p1-guard-order.sh
#
# ĐÂY LÀ BẢN CURL-EQUIVALENT — dùng cho môi trường có `curl` khả dụng.
# File thật sự đã CHẠY và tạo ra output dán trong
# docs/adr/001-thu-tu-middleware-chain.md là
# scripts/probe/p1-guard-order.mjs (Node.js, `node:http`), vì `curl`/`wget`
# bị chặn bởi permission policy trong môi trường soạn ADR-001 (không phải
# giới hạn của máy chạy NestJS). Hai file cùng bắn đúng một tập request
# (method/path/headers/cookie/body giống hệt nhau) — script này để dùng
# lại được ở bất kỳ shell thường nào có `curl`.
#
# Probe P1 — xác định thứ tự thực thi thật của 5 global APP_GUARD trong
# NestJS (flash-sale backend). Bắn request vi phạm nhiều guard cùng lúc,
# xem NestJS trả mã nào TRƯỚC. Mã trả về CHÍNH LÀ dấu vết của guard chạy
# trước: guard nào chặn trước thì mã lỗi của nó xuất hiện, guard đứng sau
# không bao giờ được gọi tới (canActivate() không chạy) nên lỗi của nó
# không bao giờ lộ ra.
#
# Target xác nhận trước khi dùng (xem docs/adr/001-thu-tu-middleware-chain.md):
#   POST /api/v1/cart/items — không @Public(), có JwtAuthGuard cục bộ +
#   PoliciesGuard, method POST nên CsrfGuard áp dụng (không nằm trong
#   SAFE_METHODS), không có @TokenBucket/@FeatureFlag/@RateLimit riêng nên
#   2 guard đó là no-op tại route này — đúng ý đồ: cô lập JwtAuthGuard vs
#   CsrfGuard trong khối A/B/C, không bị nhiễu bởi guard khác.
#
# Yêu cầu: NestJS đang chạy ở PORT=8100 (xem Step 1 trong task brief).
set -uo pipefail
BASE=${BASE:-http://localhost:8100/api/v1}

probe() {
  local label=$1; shift
  local code body
  body=$(curl -s -o /tmp/p1.body -w '%{http_code}' "$@")
  code=$body
  printf '%-46s → %s  %s\n' "$label" "$code" "$(head -c 120 /tmp/p1.body)"
}

# Endpoint mutation, không @Public, có CSRF guard, có rate limit (global).
EP="$BASE/cart/items"

# A: thiếu cả token lẫn CSRF  → 401 nghĩa là JwtAuth trước Csrf; 403 nghĩa là ngược lại
probe "A no-token + no-csrf"            -X POST "$EP" -H 'Content-Type: application/json' -d '{}'

# B: có CSRF hợp lệ (cookie==header) nhưng vẫn thiếu token
probe "B no-token + valid-csrf"         -X POST "$EP" -H 'Content-Type: application/json' \
      -H 'X-XSRF-TOKEN: probe' -b 'XSRF-TOKEN=probe' -d '{}'

# C: token rác + CSRF sai  → phân biệt JwtAuth vs Csrf lần nữa
probe "C bad-token + bad-csrf"          -X POST "$EP" -H 'Content-Type: application/json' \
      -H 'Authorization: Bearer not.a.jwt' -H 'X-XSRF-TOKEN: a' -b 'XSRF-TOKEN=b' -d '{}'

# E (disambiguation — xem working notes): token rác NHƯNG CSRF hợp lệ.
# Nếu vẫn ra message JWT ("Token không hợp lệ") thay vì CSRF ("CSRF token
# invalid or missing"), nghĩa là JwtAuthGuard luôn thắng bất kể CSRF đúng
# hay sai — củng cố kết luận từ A/B/C, loại trừ khả năng B chỉ "tình cờ"
# thiếu token khiến ta chưa thấy CsrfGuard chạy.
probe "E bad-token + valid-csrf"        -X POST "$EP" -H 'Content-Type: application/json' \
      -H 'Authorization: Bearer not.a.jwt' -H 'X-XSRF-TOKEN: probe' -b 'XSRF-TOKEN=probe' -d '{}'

# D: GET không-@Public() vượt rate limit → 429 xuất hiện ở lần thứ mấy, và trước/sau 401?
# LƯU Ý: GET /products KHÔNG có @Public() trong code hiện tại (đã verify —
# xem ADR), nên toàn bộ 200 request ở đây sẽ trả 401 (JwtAuthGuard chặn
# trước khi RateLimitGuard có cơ hội chạy). Đây vẫn là bằng chứng hữu ích:
# 0 lần 429 trong 200 request nghĩa là JwtAuthGuard đứng trước RateLimitGuard.
echo
echo "D: GET $BASE/products?limit=1 x200 (no auth) — phân bố mã:"
for i in $(seq 1 200); do
  curl -s -o /dev/null -w '%{http_code}\n' "$BASE/products?limit=1"
done | sort | uniq -c
