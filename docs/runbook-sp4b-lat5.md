# Runbook cắt SP4b lát 5 — hoàn tiền (6 route)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án.

## 1. Điều kiện

- Lát 4 đã cắt (`cutover-log.md`, 2026-12-26). Nest `3ed244e`. Kiểm Go đã có route:

  ```bash
  curl -s -o /dev/null -w '%{http_code}\n' -X PATCH http://localhost:8180/api/v1/refund-requests/x/cancel   # 401; 404 = binary cũ
  ```

- Replaydiff 2026-12-26 với Nest `3ed244e`: 3.225 cặp, 0 diff.

  | Route | Cặp (ghi vào `cutover-log.md`) |
  |---|---|
  | `POST /api/v1/orders/{id}/refund-request` | 450 |
  | `PATCH /api/v1/refund-requests/{id}/cancel` | 205 |
  | `PATCH /api/v1/admin/refund-requests/{id}/approve` | 780 |
  | `PATCH /api/v1/admin/refund-requests/{id}/reject` | 260 |
  | `POST /api/v1/admin/payments/{id}/refund` | 920 |
  | `PATCH /api/v1/admin/payments/{id}/refund-transactions/{txnId}/resolve` | 610 |

- **Env mới của Go**, chép từ `.env` của Nest (file đó dùng CRLF, phải bỏ `\r`), không in giá trị:

  | Biến | Vắng thì |
  |---|---|
  | `VNPAY_API_URL`, `VNPAY_API_TIMEOUT_MS` | mặc định sandbox, 30000 |
  | `MOMO_REFUND_ENDPOINT` | hoàn qua MoMo ra "không rõ kết quả", payment bị khoá (NB-153) |

- **Chưa được chứng minh:** API hoàn của VNPay và MoMo thật. Replay chỉ cho thấy Go gửi đúng từng byte như Nest; chưa bên nào thử hoàn trên sandbox.

## 2. Thứ tự cắt

Ba bước, mỗi bước một HUP, smoke và chốt ở mục 4 xong mới sang bước sau. Thêm rule **trước** `- match: "*"`. Các route gọi cổng để sau.

```yaml
# SP4b lát 5 — hoàn tiền, cắt theo ba bước.
- match: "POST /api/v1/orders/{id}/refund-request"
  mode: go
- match: "PATCH /api/v1/refund-requests/{id}/cancel"
  mode: go
- match: "PATCH /api/v1/admin/refund-requests/{id}/reject"
  mode: go
- match: "PATCH /api/v1/admin/refund-requests/{id}/approve"
  mode: go
- match: "POST /api/v1/admin/payments/{id}/refund"
  mode: go
- match: "PATCH /api/v1/admin/payments/{id}/refund-transactions/{txnId}/resolve"
  mode: go
```

Bước 1 là ba rule đầu, bước 2 là `approve`, bước 3 là hai rule cuối.

Hai bên chạy lẫn nhau được: dù hai admin bấm ở hai backend, cổng chỉ bị gọi một lần cho mỗi khoản (`TestHoan_DuaGiuaGoVaNest`), và lượt hoàn của bên này chốt tay được ở bên kia (`TestChot_GiaoDichCuaBenKia`).

Thử 6 rule trước khi commit: `RUN_CROSS_BACKEND=0 go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard|TestRouter_'` (nạp `.env` trước).

## 3. Smoke

Lát `4b5`, 12 ca, không ghi DB: ca nào cũng dừng ở 401, thiếu CSRF hay thiếu quyền.

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
BASE=http://localhost:8180 scripts/smoke-sp3.sh 4b5
SMOKE_XFF=10.150.4.12 BASE=http://localhost:8100 scripts/smoke-sp3.sh 4b5
# …commit rule, HUP…
SMOKE_XFF=10.150.5.31 BASE=http://localhost:8010 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 4b5
```

**Vòng thật ghi dev, chỉ khi được đồng ý.** `scripts/vong-hoan-4b5.sh <đơn 1> <đơn 2>` chạy qua proxy, bằng cổng MOCK: duyệt hoàn cho một đơn đã huỷ, rồi tạo và từ chối yêu cầu của một đơn đã giao. Cần hai tài khoản: người mua của hai đơn, và ADMIN.

## 4. Chốt chỉ đọc sau mỗi bước

```bash
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
q "SELECT count(*) FROM trading.payment_transactions WHERE type = 'REFUND' AND status = 'PENDING' AND created_at < (now() AT TIME ZONE 'UTC') - interval '2 minutes'"   # 0
q "SELECT count(*) FROM trading.payments p WHERE refunded_amount <> (SELECT coalesce(sum(amount), 0) FROM trading.payment_transactions WHERE payment_id = p.id AND type = 'REFUND' AND status IN ('SUCCESS','PENDING'))"   # không tăng
q "SELECT count(*) FROM trading.refund_requests r WHERE status = 'APPROVED' AND NOT EXISTS (SELECT 1 FROM trading.payment_transactions WHERE payment_id = r.payment_id AND type = 'REFUND' AND status = 'SUCCESS')"   # không tăng
q "SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' AND created_at < now() - interval '1 minute'"   # 0
curl -s http://localhost:8180/api/v1/metrics | grep -E '^http_requests_total.*status_code="5|^refund_unknown_outcome_total'   # không có dòng mới
grep -cE 'REFUND_OUTCOME_UNKNOWN|REFUND_SETTLE_FAILED|Refund paid but' bin/logs/go-api.log   # 0
```

**Có lượt hoàn `PENDING` quá 2 phút** nghĩa là cổng không trả lời rõ, hoặc process chết giữa chừng. Payment đó không hoàn thêm được cho tới khi có người xử lý:

1. Tra giao dịch trên trang merchant của cổng theo id payment và số tiền.
2. Chốt bằng `PATCH /admin/payments/{id}/refund-transactions/{txnId}/resolve`: `SUCCESS` nếu cổng đã trả tiền, `FAILED` nếu chưa. Chốt `FAILED` khi cổng đã trả là hoàn hai lần ở lượt sau.
3. Chốt được từ 60 giây sau khi lượt hoàn bắt đầu, ở backend nào cũng được.

## 5. Lùi

Đổi rule về `nest`, HUP. Không có dữ liệu phải dọn. Lượt hoàn đang `PENDING` do Go tạo thì Nest chốt được. Lùi cả binary Go thì đổi 6 rule về `nest` và HUP trước; bản cũ bỏ qua các biến env mới.

## 6. Khác Nest đã biết

- Không có sai khác cố ý mới. Khác với `POST /payments` (ID-046), request hoàn không bị cắt khi breaker hết giờ: nó chạy nốt tới hạn HTTP như ở Nest.
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-149, NB-153 đến NB-159.
