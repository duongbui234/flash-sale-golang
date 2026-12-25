# Runbook cắt SP4b lát 2 — chỉ đọc (13 route đơn, thanh toán, hoàn tiền)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt) (smoke trước HUP → commit rule → pull → HUP → smoke → theo dõi → ghi `cutover-log.md`). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án. Không route nào ghi DB; ghi duy nhất là cache Redis `stats:seller:<userId>` (60 giây), chung key với Nest.

## 1. Điều kiện

- Lát 1 đã cắt (`cutover-log.md`, 2026-12-25). Nest `3ed244e`.
- Binary Go từ commit `65ffd1a` trở đi (`42bddb2` đã có 13 route nhưng chưa có bản sửa ngày năm ≤ 0). Dừng api cũ, chạy binary mới như [mục 3 của runbook 3c–3g](runbook-cat-3c-3g.md#3-chuẩn-bị-một-lần-trên-dev), rồi kiểm Go đã có route:

  ```bash
  curl -s -w ' %{http_code}\n' http://localhost:8180/api/v1/orders   # 401 "Token không tồn tại"; 404 = binary cũ
  ```

- Replaydiff 2026-12-25 với Nest `3ed244e`: 2915 cặp, 0 diff, dấu bảng `b33d3b6d10a11dc8`. Chạy lại (Node `v24.15.0`, 10 đến 16 phút): `set -a; . ./.env; set +a; RUN_CROSS_BACKEND=0 RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -timeout 60m -run 'TestReplaydiff_4b2' -v`.

  | Route | Cặp (ghi vào `cutover-log.md`) |
  |---|---|
  | `GET /api/v1/admin/payments` | 605 |
  | `GET /api/v1/admin/payments/{id}/transactions` | 108 |
  | `GET /api/v1/admin/refund-requests` | 190 |
  | `GET /api/v1/admin/refund-requests/{id}` | 125 |
  | `GET /api/v1/orders` | 645 |
  | `GET /api/v1/orders/seller/stats` | 104 |
  | `GET /api/v1/orders/{id}` | 195 |
  | `GET /api/v1/orders/{id}/timeline` | 195 |
  | `GET /api/v1/payments/providers` | 108 |
  | `GET /api/v1/payments/{id}` | 190 |
  | `GET /api/v1/refund-requests/me` | 190 |
  | `GET /api/v1/refund-requests/{id}` | 140 |
  | `GET /api/v1/webhooks/vnpay/return` | 120 |

## 2. So trên dữ liệu thật, trước khi cắt rule nào

Replay chỉ có seed nhỏ. `scripts/so-doc-4b2.sh` gọi cùng URL tới Go (`:8180`) và Nest (`:8100`) trên dữ liệu dev, so status và từng giá trị JSON theo đúng thứ tự khoá (chỉ bỏ qua cách escape `<`, `>`, `&`, ID-009). **Cần chủ dự án đồng ý**, vì script đăng nhập: mỗi lượt để lại 2 dòng audit và khoá rate limit.

```bash
set -a; . ./.env; set +a
scripts/so-doc-4b2.sh user_000691@flashsale.com                       # 109 đơn, 29 mốc giờ tạo
SO_XFF=10.150.3.19 scripts/so-doc-4b2.sh user_001336@flashsale.com    # chủ shop 110 đơn
```

Chỉ cắt khi cả hai lượt `0 lệch` và thoát 0. Thoát 2 là lượt không dùng được (login hỏng, một backend không trả lời, 429, không có đơn), không phải khớp. Script tự chờ khi gần chạm 100 request mỗi phút của một path, nên một lượt có thể mất hơn một phút.

Lệch chỉ ở thứ tự dòng hàng hay lịch sử của một đơn: đó là NB-126 (Nest không có khoá phụ). Ghi lại đơn đó và hỏi trước khi cắt, đừng bỏ qua.

Lượt này chỉ chứng minh trên dữ liệu thật cho ba route: `/orders`, `/orders/{id}`, `/orders/{id}/timeline`. Phần còn lại dựa vào replay:

- Dev **không có** payment, giao dịch hay yêu cầu hoàn nào (đo 2026-12-25), nên bảy route đọc chúng (`/payments/{id}`, hai `/admin/payments*`, bốn `*refund-requests*`) chưa gặp dữ liệu thật. Script có gọi `/refund-requests/me`, nhưng chỉ so được danh sách rỗng.
- `/orders/seller/stats`: script không so. Hai bên chung cache `stats:seller:<id>`, nên bên gọi sau đọc lại đúng số bên trước vừa ghi và lúc nào cũng khớp.
- `/payments/providers` và `/webhooks/vnpay/return` không đọc DB.

## 3. Thứ tự cắt

Thêm rule **trước** `- match: "*"` trong `routes.yaml`, đúng thứ tự dưới: rule tĩnh đứng trước rule `{id}` cùng tiền tố. Ba nhóm, mỗi nhóm một HUP.

```yaml
# 4b2a — tĩnh và công khai
- match: "GET /api/v1/orders/seller/stats"
  mode: go
- match: "GET /api/v1/payments/providers"
  mode: go
- match: "GET /api/v1/refund-requests/me"
  mode: go
- match: "GET /api/v1/webhooks/vnpay/return"
  mode: go
# 4b2b — người mua, người bán
- match: "GET /api/v1/orders"
  mode: go
- match: "GET /api/v1/orders/{id}/timeline"
  mode: go
- match: "GET /api/v1/orders/{id}"
  mode: go
- match: "GET /api/v1/payments/{id}"
  mode: go
- match: "GET /api/v1/refund-requests/{id}"
  mode: go
# 4b2c — admin
- match: "GET /api/v1/admin/payments"
  mode: go
- match: "GET /api/v1/admin/payments/{id}/transactions"
  mode: go
- match: "GET /api/v1/admin/refund-requests"
  mode: go
- match: "GET /api/v1/admin/refund-requests/{id}"
  mode: go
```

Đã thử đủ 13 rule trong một worktree riêng trên `9c3f7d5` (2026-12-25): `RUN_CROSS_BACKEND=0 go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard|TestRouter_'` xanh (nạp `.env` trước, vì vài ca `TestRouter_` cần Redis). Rule nào cũng có route Go đã mount, có corpus replay và cùng guard với Nest.

Các route ghi cùng tiền tố (`POST /orders/{id}/cancel`, `PATCH /admin/refund-requests/{id}/approve`, …) không khớp rule nào ở trên nên vẫn về Nest.

## 4. Smoke

Lát `4b2`, 27 ca, không ghi DB. Trước HUP chạy thẳng Go và Nest, sau HUP chạy qua proxy:

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
BASE=http://localhost:8180 scripts/smoke-sp3.sh 4b2
SMOKE_XFF=10.150.4.8 BASE=http://localhost:8100 scripts/smoke-sp3.sh 4b2
# …commit nhóm rule, pull, HUP…
SMOKE_XFF=10.150.5.8 scripts/smoke-sp3.sh 4b2
SO_XFF=10.150.5.9 A=http://localhost:8000 scripts/so-doc-4b2.sh user_000691@flashsale.com   # cần đồng ý như mục 2
```

Login giới hạn 5 lần mỗi phút cho mỗi IP: chạy sát nhau thì đổi `SMOKE_XFF`, `SO_XFF`.

Sau mỗi HUP theo dõi log Go 5 phút, không có 5xx.

## 5. Lùi

Đổi `mode: go` của nhóm vừa cắt thành `nest`, `kill -HUP` proxy. Không có dữ liệu phải dọn: con trỏ trang của Go dùng tiếp được ở Nest và ngược lại (`TestTrading_LatTrangXenKe`), cache thống kê cũng vậy (`TestTrading_CacheThongKeChung`).

## 6. Khác Nest đã biết

- Path viết hoa (ID-003): `/payments/PROVIDERS` và `/refund-requests/ME` khớp rule `{id}` của Go nên ra 400; ở Nest chúng là route tĩnh. Frontend luôn dùng chữ thường.
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-120 đến NB-126.

## 7. Trước lát 3

- Chủ dự án chạy lượt sandbox VNPay (spec SP4b §9).
- Xử lý SKU giá lẻ `5b1b0000-0000-7000-8000-000000000304`.
