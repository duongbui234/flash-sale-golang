# Runbook cắt SP4b lát 3 — lõi tiền (6 route, 2 cron)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt). Cắt worker theo [runbook SP4a](runbook-cat-sp4a.md). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án. Đây là lát đầu tiên ghi tiền, kho và voucher.

## 1. Điều kiện

- Lát 2 đã cắt (`cutover-log.md`, 2026-12-25). Nest `3ed244e`. Binary Go từ commit `58ad4a4` trở đi.
- Replaydiff 2026-12-26 với Nest `3ed244e`: 3655 cặp, 0 diff.

  | Route | Cặp (ghi vào `cutover-log.md`) |
  |---|---|
  | `POST /api/v1/checkout/preview-discount` | 450 |
  | `GET /api/v1/webhooks/vnpay/ipn` | 500 |
  | `POST /api/v1/webhooks/momo/ipn` | 580 |
  | `POST /api/v1/webhooks/mock/ipn` | 525 |
  | `POST /api/v1/payments` | 1020 |
  | `POST /api/v1/checkout` | 580 |
  | worker `payment-expiry` | 60 |
  | worker `order-expiry` | 55 |

- **Lượt sandbox VNPay** (spec SP4b §9 mục 2, QĐ4b-9) là điều kiện của năm route ghi. Ngày 2026-12-26 chủ dự án yêu cầu cắt toàn bộ lát 3 khi lượt này **chưa chạy**. Go ký giống Nest từng byte nên dev không tệ hơn trước, nhưng chưa có lượt này thì chưa biết VNPay thật có nhận URL và chữ ký hay không, ở cả hai bên (rủi ro chính: `vnp_OrderInfo` có dấu cách, code ký `%20`, mẫu của VNPay dùng `+`).
- **SKU giá lẻ** `5b1b0000-0000-7000-8000-000000000304` (`120000.5`) để nguyên: đó là dòng seed cố ý của `scripts/seed-sp1b.sql`, nhiều golden đọc đúng giá này và file seed cấm `UPDATE`. Đơn có SKU này ra tổng lẻ ở cả hai bên như nhau (`tien-off-dat-gia-le-*`); đừng dùng nó cho vòng thật ở mục 4.

## 2. Biến cổng thanh toán

Hai `.env` phải khớp từng byte: payment do Nest tạo thì IPN về Go và ngược lại. File của Nest dùng CRLF, còn Go nhận giá trị qua `. ./.env` của shell, nên ký tự CR chép nhầm sẽ nằm trong khoá ký: mọi IPN thành sai chữ ký, và MoMo nhận 204 nên không gửi lại. Vì vậy lệnh dưới so **giá trị sau khi nạp bằng shell**, chỉ in độ dài và `khop`/`LECH`.

```bash
(set -a; . ./.env; set +a; python3 - <<'PY'
import os
n = {}
for l in open('../flash-sale/backend/.env', encoding='utf-8', newline=''):
    l = l.rstrip('\r\n')
    if '=' in l and not l.lstrip().startswith('#'):
        k, v = l.split('=', 1)
        n[k.strip()] = v.strip().strip('"\'')
for k in '''VNPAY_TMN_CODE VNPAY_HASH_SECRET VNPAY_BASE_URL VNPAY_IPN_URL VNPAY_LOCALE MOMO_PARTNER_CODE MOMO_ACCESS_KEY
MOMO_SECRET_KEY MOMO_ENDPOINT MOMO_IPN_URL MOMO_REDIRECT_URL MOCK_PAYMENT_DELAY_MS MOCK_PAYMENT_FAIL_RATE MOCK_HASH_SECRET
PAYMENT_TIMEOUT_MINUTES PAYMENT_EXPIRY_BATCH_SIZE PAYMENT_EXPIRY_LOCK_TTL_SECONDS NODE_ENV FRONTEND_URL'''.split():
    g = os.environ.get(k)
    print(f'{k:34} nest={len(n.get(k, ""))} go={len(g or "")}', 'khop' if g == n.get(k) else 'LECH')
PY
)
```

Mọi dòng phải `khop`. Cổng proxy từ 2026-12-25 là **8010**: `VNPAY_IPN_URL` và `MOMO_IPN_URL` (tunnel) phải trỏ về cổng proxy đang chạy, không phải 8000.

## 3. Thứ tự cắt

Bốn bước, mỗi bước một HUP, chốt chỉ đọc ở mục 5 xong mới sang bước sau. Thêm rule **trước** `- match: "*"`.

```yaml
# SP4b lát 3 — lõi tiền, cắt theo bốn bước.
# Bước 1: chỉ đọc
- match: "POST /api/v1/checkout/preview-discount"
  mode: go
# Bước 2: IPN của ba cổng
- match: "GET /api/v1/webhooks/vnpay/ipn"
  mode: go
- match: "POST /api/v1/webhooks/momo/ipn"
  mode: go
- match: "POST /api/v1/webhooks/mock/ipn"
  mode: go
# Bước 3: tạo payment
- match: "POST /api/v1/payments"
  mode: go
# Bước 4: đặt hàng
- match: "POST /api/v1/checkout"
  mode: go
```

- **Không để `GET /webhooks/vnpay/ipn` ở `mode: shadow`:** proxy cho phép vì là GET, nhưng route này ghi dữ liệu ở cả hai bên.
- **IPN cắt trước `POST /payments`:** Go xử lý được payment do Nest tạo, vì chung DB và chung khoá ký.
- **Cron:** `payment-expiry` đi cùng bước 3, `order-expiry` đi cùng bước 4. Thêm tên vào `GO_WORKERS_ON` rồi khởi động lại Go, sau đó thêm vào `NEST_WORKERS_OFF` rồi khởi động lại Nest. Hai bên cùng chạy trong lúc chuyển thì vẫn an toàn: `payment-expiry` có khoá Redis chung, `order-expiry` dùng `SKIP LOCKED`. **Không** để cả hai bên cùng tắt.
- `stock-reservation` và `order-auto-complete` ở lại Nest (SP5, lát 4). Đơn bị Go huỷ vẫn được trả kho: Go ghi `order.cancelled` vào outbox, consumer của Nest nhận.

Thử 6 rule trước khi commit: `RUN_CROSS_BACKEND=0 go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard|TestRouter_'` (nạp `.env` trước).

HUP theo cổng đang chạy, sau khi kiểm đúng tiến trình:

```bash
P=$(ss -ltnpH 'sport = :8010' | grep -oP 'pid=\K[0-9]+' | head -1); ps -o pid=,args= -p "$P"   # phải là bin/shadowproxy
kill -HUP "$P"
```

## 4. Smoke

Lát `4b3`, 13 ca, không ghi DB nghiệp vụ: ca nào cũng dừng ở 401, 403, 400, hay ở chữ ký IPN sai.

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
BASE=http://localhost:8180 scripts/smoke-sp3.sh 4b3
SMOKE_XFF=10.150.4.10 BASE=http://localhost:8100 scripts/smoke-sp3.sh 4b3
# …commit rule, HUP…
SMOKE_XFF=10.150.5.10 BASE=http://localhost:8010 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 4b3 "POST /api/v1/checkout"
```

**Vòng thật ghi dev, chỉ khi được đồng ý.** `scripts/vong-tien-4b3.sh` (tài khoản `SMOKE_EMAIL`, qua proxy): thêm một SKU vào giỏ, xem giảm giá, đặt hàng, gửi lại cùng khoá, trả bằng cổng MOCK, chờ đơn `PAID`; rồi đặt thêm một đơn không trả để cron huỷ. Mỗi lượt để lại hai đơn, một payment, và giữ một đơn vị kho của SKU đó.

## 5. Chốt chỉ đọc sau mỗi bước

```bash
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
q "SELECT count(*) FROM catalog.inventories WHERE reserved_stock > total_stock"                                                        # 0
q "SELECT count(*) FROM trading.payments WHERE status = 'PENDING' AND expired_at < now() - interval '3 minutes'"                        # 0
q "SELECT count(*) FROM trading.orders WHERE status = 'PENDING' AND created_at < now() - interval '16 minutes 30 seconds'"              # 0
q "SELECT id, group_id, provider FROM trading.payments WHERE metadata->>'needsRefund' = 'true'"                                         # xử lý tay
q "SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' AND created_at < now() - interval '1 minute'"                # 0
curl -s http://localhost:8180/api/v1/metrics | grep '^http_requests_total' | grep 'status_code="5'                                      # không có dòng mới
grep -c 'Invalid webhook signature' bin/logs/go-api.log                                                                                # chỉ tăng đúng số ca IPN của smoke (3 mỗi lượt 4b3)
```

## 6. Lùi

Đổi rule về `nest`, HUP. Không có dữ liệu phải dọn:

- đơn và payment do Go tạo thì Nest xử lý tiếp được, và ngược lại (`TestTien_LuongTron`, `TestCheckout_GuiLaiQuaBackendKia`);
- đơn Go tạo không có job BullMQ (ID-043): cron `order-expiry` của bên nào cũng huỷ được;
- hẹn giờ mock của Go nằm trong bộ nhớ (ID-046): Go khởi động lại thì mất hẹn, `payment-expiry` đóng payment đó.

Lùi worker: bật lại ở Nest trước, rồi mới bỏ khỏi `GO_WORKERS_ON`.

## 7. Khác Nest đã biết

- Cố ý: ID-043 (không có job BullMQ), ID-044 (ví voucher), ID-045 (hai IPN chồng nhau), ID-046 (MoMo hết giờ, hẹn giờ mock).
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-127 đến NB-144.
