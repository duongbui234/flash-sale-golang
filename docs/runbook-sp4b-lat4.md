# Runbook cắt SP4b lát 4 — thao tác đơn (4 route, 1 cron)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt). Cắt worker theo [runbook SP4a](runbook-cat-sp4a.md). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án.

## 1. Điều kiện

- Lát 3 đã cắt (`cutover-log.md`, 2026-12-26). Nest `3ed244e`. Kiểm Go đã có route:

  ```bash
  curl -s -o /dev/null -w '%{http_code}\n' -X POST http://localhost:8180/api/v1/orders/x/cancel   # 401; 404 = binary cũ
  ```

- Replaydiff 2026-12-26 với Nest `3ed244e`: 1440 cặp, 0 diff.

  | Route | Cặp (ghi vào `cutover-log.md`) |
  |---|---|
  | `PATCH /api/v1/orders/{id}/confirm` | 335 |
  | `PATCH /api/v1/orders/{id}/ship` | 395 |
  | `POST /api/v1/orders/{id}/confirm-delivered` | 285 |
  | `POST /api/v1/orders/{id}/cancel` | 425 |
  | worker `order-auto-complete` | 65 |

- Không có biến env mới, trừ tên worker trong `GO_WORKERS_ON`.

## 2. Thứ tự cắt

Bốn bước, mỗi bước một HUP, smoke và chốt ở mục 4 xong mới sang bước sau. Thêm rule **trước** `- match: "*"`. Huỷ đơn để cuối vì nó sinh yêu cầu hoàn tiền.

```yaml
# SP4b lát 4 — thao tác đơn, cắt theo bốn bước.
- match: "PATCH /api/v1/orders/{id}/confirm"
  mode: go
- match: "PATCH /api/v1/orders/{id}/ship"
  mode: go
- match: "POST /api/v1/orders/{id}/confirm-delivered"
  mode: go
- match: "POST /api/v1/orders/{id}/cancel"
  mode: go
```

- **Cron `order-auto-complete`** đi cùng bước 3: thêm vào `GO_WORKERS_ON`, khởi động lại Go; rồi thêm vào `NEST_WORKERS_OFF`, khởi động lại Nest. Hai bên cùng chạy trong lúc chuyển thì khoá Redis `cron:order-auto-complete` loại trừ nhau.
- `POST /orders/{id}/refund-request` (lát 5) không khớp rule nào ở trên nên vẫn về Nest. Yêu cầu hoàn do Go tạo khi huỷ đơn cũng do Nest duyệt tới lát 5.
- Hàng của đơn bị huỷ được trả kho bởi consumer `stock-reservation` của Nest, như lát 3.

Thử 4 rule trước khi commit: `RUN_CROSS_BACKEND=0 go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard|TestRouter_'` (nạp `.env` trước).

## 3. Smoke

Lát `4b4`, 12 ca, không ghi DB: ca nào cũng dừng ở 401, 403 hay thiếu `Idempotency-Key`. Không gửi khoá thật, vì khoá nào cũng ghi một dòng `idempotency_keys`.

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
BASE=http://localhost:8180 scripts/smoke-sp3.sh 4b4
SMOKE_XFF=10.150.4.11 BASE=http://localhost:8100 scripts/smoke-sp3.sh 4b4
# …commit rule, HUP…
SMOKE_XFF=10.150.5.21 BASE=http://localhost:8010 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 4b4
```

**Vòng thật ghi dev, chỉ khi được đồng ý.** `scripts/vong-don-4b4.sh <đơn 1> <đơn 2>` đưa hai đơn `PAID` đi qua proxy: đơn một xác nhận, giao, nhận; đơn hai bị người mua huỷ và phải sinh một yêu cầu hoàn `PENDING`. Cần hai tài khoản: người mua, và chủ shop của hai đơn đó.

Cron không thử được bằng vòng thật: đơn phải giao đủ 7 ngày. Bằng chứng là replay và test.

## 4. Chốt chỉ đọc sau mỗi bước

Dữ liệu seed cũ trên dev không theo các luật này, nên chỉ xét dòng lịch sử ghi từ giờ cắt (`GIO`, giờ UTC):

```bash
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
GIO='2026-12-26 00:00:00'
q "SELECT count(*) FROM trading.order_status_histories h WHERE h.created_at > '$GIO' AND h.to_status = 'CANCELLED' AND h.from_status IN ('PAID','PROCESSING') AND NOT EXISTS (SELECT 1 FROM trading.refund_requests r WHERE r.order_id = h.order_id)"   # 0
q "SELECT count(*) FROM trading.order_status_histories h JOIN trading.orders o ON o.id = h.order_id WHERE h.created_at > '$GIO' AND h.to_status = 'DELIVERED' AND o.delivered_at IS NULL"   # 0
q "SELECT count(*) FROM catalog.inventories WHERE reserved_stock > total_stock OR reserved_stock < 0"                                        # 0
q "SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' AND created_at < now() - interval '1 minute'"                      # 0
curl -s http://localhost:8180/api/v1/metrics | grep '^http_requests_total' | grep 'status_code="5'                                           # không có dòng mới
grep -c 'Auto-complete failed' bin/logs/go-api.log                                                                                           # 0
```

## 5. Lùi

Đổi rule về `nest`, HUP. Không có dữ liệu phải dọn: mỗi bước của một đơn chạy được ở backend nào cũng được (`TestDon_LuongTron_GoVaNest`), và khoá idempotency dùng chung (`TestDon_GuiLaiQuaBackendKia`). Lùi worker: bật lại ở Nest trước, rồi mới bỏ khỏi `GO_WORKERS_ON`.

**Lùi cả binary Go** (về bản trước lát 4) thì phải theo đúng thứ tự: đổi 4 rule về `nest` và HUP; bật `order-auto-complete` ở Nest; bỏ tên đó khỏi `GO_WORKERS_ON`; rồi mới đổi binary. Bản cũ không biết tên worker này nên không boot nếu tên còn trong env.

## 6. Khác Nest đã biết

- Không có sai khác cố ý mới.
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-145 đến NB-152.
