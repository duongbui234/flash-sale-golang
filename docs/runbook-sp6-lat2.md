# Runbook cắt SP6 lát 2: thông báo và email (6 route, 2 worker)

Route trước, worker sau. Quy trình cắt route như [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt); ở đây chỉ ghi phần riêng. Lệnh chỉ đọc trừ chỗ đánh dấu **GHI DEV: chỉ làm khi chủ dự án đồng ý**. Proxy dev ở cổng **8010**. Spec: [SP6](superpowers/specs/2026-12-30-sp6-tat-nest-design.md) §6, §7.2, §7.3.

| Route | Cặp replay với Nest `7919b98`, 0 diff |
|---|---|
| `GET /api/v1/notifications` | 620 |
| `GET /api/v1/notifications/unread-count` | 110 |
| `PATCH /api/v1/notifications/read-all` | 120 |
| `PATCH /api/v1/notifications/{id}/read` | 525 |
| `GET /api/v1/me/notification-preferences` | 110 |
| `PATCH /api/v1/me/notification-preferences` | 705 |

Sau khi cắt worker, người dùng nhận **nhiều thông báo và email hơn hẳn**: nhóm đơn hàng nay mới chạy thật (ID-056).

## 1. Điều kiện (chỉ đọc)

Mở `bash` (không phải zsh), dùng một shell cho cả runbook. Khai `bat`, `batnest`, `batgo`, `batproxy` và các biến `G`, `N`, `NODE` ở [mục 2 của runbook SP5 lát 2](runbook-sp5-lat2.md#2-thay-binary-go-ghi-dev), rồi:

```bash
cd $G; export PATH=$(dirname $NODE):$PATH; set -a; . ./.env; set +a
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1" </dev/null; }
hang() { docker exec flashsale_rabbitmq rabbitmqctl -q list_queues name messages consumers | grep -E "$1"; }

git -C $N log -1 --format=%h                                       # 7919b98 (lát 0 đã deploy)
q "SELECT count(*) FROM information_schema.columns WHERE table_schema='platform' AND table_name='email_delivery_logs' AND column_name IN ('html','next_attempt_at')"   # 2
hang '^notifications'                                              # hai hàng đợi, 0 tin, 1 consumer (Nest)
hang 'dlq'                                                         # ghi lại số tin của từng DLQ
q "SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED'"   # 0
q "SELECT status, count(*) FROM marketing.flash_sale_campaigns WHERE status IN ('SCHEDULED','PRE_WARMING','ACTIVE') GROUP BY 1"   # rỗng
```

CI của các commit lát 2 xanh. Hàng đợi có tin cũ thì chờ Nest đọc hết, không thì người dùng nhận thông báo về chuyện đã qua.

## 2. SMTP cho dev và thay binary: GHI DEV

Mailpit của dev là container `flash-sale-mailpit`, đang tắt (2026-12-30).

```bash
docker start flash-sale-mailpit && sleep 2
curl -s -o /dev/null -w '%{http_code}\n' http://localhost:8025/api/v1/info   # 200
cp .env .env.truoc-6l2
```

Thêm vào `.env` của Go (chưa đụng `GO_WORKERS_ON`):

```
MAIL_FROM=no-reply@flash-sale.local
SMTP_HOST=localhost
SMTP_PORT=1025
SMTP_USER=
SMTP_PASS=
```

Chỉ hỗ trợ STARTTLS và AUTH PLAIN, không hỗ trợ cổng 465. Có `SMTP_PASS` mà máy chủ không phải localhost và không có TLS thì mọi thư đều hỏng.

Thay binary:

```bash
CU=$(go version -m bin/api | sed -n 's/.*vcs\.revision=//p' | cut -c1-7); echo "đang chạy $CU"
cp bin/api bin/api.$CU && cp bin/logs/go-api.log bin/logs/go-api.$CU.log   # bản để lùi
T=$(mktemp -d) && git clone -q . "$T/go" && ( cd "$T/go" && go build -o "$OLDPWD/bin/api.moi" ./cmd/api )
go version -m bin/api.moi | grep vcs                                       # revision đúng commit cần, modified=false
batgo
```

## 3. Smoke trước HUP

Lát `6l2`, 16 ca, không ghi thông báo hay tuỳ chọn nào.

```bash
export SMOKE_EMAIL=user_049991@flashsale.com
SMOKE_XFF=10.150.4.17 BASE=http://localhost:8180 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 6l2
SMOKE_XFF=10.150.4.18 BASE=http://localhost:8100 scripts/smoke-sp3.sh 6l2
```

Cả hai phải `16/16`, thoát 0. Khác thì DỪNG.

## 4. Cắt 6 route: GHI DEV

Một lần HUP cho cả sáu: chung bảng, và frontend gọi chúng từ cùng một màn hình. Thêm **trước** `- match: "*"` trong `routes.yaml`:

```yaml
# SP6 lát 2 — thông báo (docs/runbook-sp6-lat2.md).
- match: "GET /api/v1/notifications"
  mode: go
- match: "GET /api/v1/notifications/unread-count"
  mode: go
- match: "PATCH /api/v1/notifications/read-all"
  mode: go
- match: "PATCH /api/v1/notifications/{id}/read"
  mode: go
- match: "GET /api/v1/me/notification-preferences"
  mode: go
- match: "PATCH /api/v1/me/notification-preferences"
  mode: go
```

**Cùng commit đó** khai corpus của lát vào cổng golden (`corpusReplaydiffPhuRule` trong `cmd/api/golden_fixture_test.go`), không thì CI đỏ ở `TestGoldenFixture_MoiRuleShadowGoCoGolden`: thêm `"thong-bao"` vào cuối danh sách và `thong-bao SP6 lát 2` vào comment phía trên. Đã thử trong một bản clone: `go test ./internal/proxy ./cmd/api -short` xanh.

Commit `cut(notification): sáu route thông báo sang go (SP6 lát 2)`, push, chờ CI xanh, rồi trên dev `git pull --ff-only`, `kill -HUP` proxy và:

```bash
SMOKE_XFF=10.150.5.17 BASE=http://localhost:8010 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 6l2   # 16/16, mọi ca go=có
```

Lúc này thông báo mới vẫn do Nest ghi; Go đọc cùng bảng.

## 5. Cắt worker: GHI DEV

Làm lúc không ai đặt đơn. Từ bước 1 tới hết bước 2 hai bên chia nhau tin. Tin rơi vào Nest thì "đã đặt đơn" ra kiểu cũ, còn trả tiền, giao, huỷ và đơn flash sale thì không ai được báo. Diễn tập với 60 sự kiện bắn vào đúng lúc này: 10 thông báo kiểu cũ, 2 đơn flash sale mất thông báo. Bước 3 tìm và gửi bù phần bị mất.

1. **Go nhận.** Ghi mốc giờ, thêm hai tên vào cuối `GO_WORKERS_ON` trong `.env`, bật lại:

   ```bash
   GIO=$(date -u '+%F %T'); echo "$GIO"
   sed -i '/^GO_WORKERS_ON=/s/\r\?$/,notification-email,notification-dispatch&/' .env && grep '^GO_WORKERS_ON=' .env
   batgo
   grep 'worker chạy ngầm đã bật' bin/logs/go-api.log | tail -2   # có notification-dispatch và notification-email
   hang '^notifications'                                          # mỗi hàng đợi 2 consumer
   ```

   Go không lên: xem dòng cuối của log. `SMTP_HOST` trống là không boot.

2. **Nest nhả.** `backend/.env` kết thúc dòng bằng CRLF nên phải thêm tên **trước** `\r`:

   ```bash
   cp $N/.env bin/nest-env.truoc-6l2
   sed -i '/^NEST_WORKERS_OFF=/s/\r\?$/,notification-dispatch&/' $N/.env
   grep '^NEST_WORKERS_OFF=' $N/.env | cut -d= -f2 | tr -d '\r' | tr ',' '\n' | grep -c .   # 17
   batnest
   hang '^notifications'                                          # mỗi hàng đợi 1 consumer, 0 tin
   ```

   Để Nest chạy tiếp ít nhất 2 phút cho email nó đã nhận cạn. Lệnh dưới phải ra `0`:

   ```bash
   docker exec -e REDISCLI_AUTH="$REDIS_PASSWORD" flashsale_redis redis-cli -n "${REDIS_DB:-0}" EXISTS bull:notifications.email:wait bull:notifications.email:active bull:notifications.email:delayed
   ```

3. **Tìm tin đơn hàng rơi vào Nest mà không ai được báo.** Mong rỗng:

   ```bash
   SOT="SELECT x.id FROM platform.outbox_events x JOIN platform.processed_events e ON e.event_id = x.id::text AND e.consumer = 'notification-dispatch' WHERE x.created_at >= '$GIO' AND x.event_type IN ('order.placed','flash-sale.order.placed','order.paid','order.shipped','order.delivered','order.cancelled','refund.approved') AND NOT EXISTS (SELECT 1 FROM platform.notifications n WHERE n.event_id = x.id::text)"
   q "$SOT"
   ```

   Có id thì gửi bù. **GHI DEV**, thay `<id…>`:

   ```sql
   BEGIN;
   DELETE FROM platform.processed_events WHERE consumer = 'notification-dispatch' AND event_id IN ('<id…>');
   UPDATE platform.outbox_events SET status = 'PENDING', retry_count = 0, next_retry_at = NULL, published_at = NULL, last_error = NULL WHERE id IN (<id…>);
   COMMIT;
   ```

   Consumer khác đã xử lý thì không làm lại, vì mỗi consumer có dòng khử trùng riêng. Người dùng tắt cả kênh trong app của loại đó thì sự kiện cũng hiện ở đây dù không mất gì.

**Đề xuất, chờ chủ dự án chọn:** đảo bước 1 và 2 (Nest nhả trước, Go nhận sau). Tin nằm chờ vài giây trong hàng đợi bền rồi Go đọc hết. Diễn tập: 60/60 sự kiện ra đủ thông báo kiểu mới, không cần bước 3. Spec §6 đang ghi thứ tự ở trên.

## 6. Thử một vòng đơn thật: GHI DEV, duyệt riêng

Ba script có sẵn, đi qua đủ bảy loại. Để lại trên dev: một đơn `DELIVERED`, một đơn đã hoàn tiền, hai đơn tự huỷ sau 15,5 đến 16,5 phút.

```bash
SKU=019ea7e9-ff44-7524-8f1e-98ff3e90d1f5
export BASE=http://localhost:8010 MUA_EMAIL=$SMOKE_EMAIL ADMIN_EMAIL=admin@flashsale.com
export BAN_EMAIL=$(q "SELECT u.email FROM catalog.product_skus k JOIN catalog.products p ON p.id = k.product_id JOIN catalog.shops s ON s.id = p.shop_id JOIN iam.users u ON u.id = s.owner_id WHERE k.id = '$SKU'")
scripts/vong-tien-4b3.sh $SKU          # in id đơn 1, đã trả tiền
VONG_XFF=10.150.6.11 scripts/vong-tien-4b3.sh $SKU          # in id đơn 2, đã trả tiền
scripts/vong-don-4b4.sh <đơn 1> <đơn 2>    # đơn 1 giao và nhận; đơn 2 huỷ
scripts/vong-hoan-4b5.sh <đơn 2> <đơn 1>   # duyệt hoàn đơn 2
```

Chờ 17 phút cho hai đơn không trả tiền tự huỷ, rồi so:

```bash
q "SELECT u.role, n.type, count(*) FROM platform.notifications n JOIN iam.users u ON u.id = n.user_id WHERE n.created_at >= '$GIO' GROUP BY 1, 2 ORDER BY 1, 2"
```

| Người | Mong |
|---|---|
| Người mua | `ORDER_PLACED` 4, `ORDER_PAID` 2, `ORDER_SHIPPED` 1, `ORDER_DELIVERED` 1, `ORDER_CANCELLED` 3, `REFUND_APPROVED` 1 |
| Chủ shop | `SELLER_NEW_ORDER` 4 |

Mailpit (`http://localhost:8025`) có thêm 11 thư. Mở trang thông báo bằng tài khoản người mua: số đơn đúng, bấm vào ra đúng đơn. Đơn flash sale thử cùng lát 3 (spec §9 mục 3).

## 7. Chốt chỉ đọc

Sau mục 5, sau mục 6, và một ngày sau. Shell mới thì khai lại mục 1, `GIO` (đúng giờ đã in ở mục 5) và `SOT`.

```bash
hang '^notifications'                                              # 0 tin, 1 consumer
hang 'dlq'                                                         # không tăng so với mục 1
q "SELECT status, next_attempt_at IS NOT NULL AS con_hen, count(*) FROM platform.email_delivery_logs WHERE created_at >= '$GIO' GROUP BY 1, 2"   # chỉ SENT|f
q "$SOT"                                                           # rỗng
grep '"level":"ERROR"' bin/logs/go-api.log | grep -iE 'notification|inbox' | tail
curl -s http://localhost:8180/api/v1/metrics | grep '^http_requests_total' | grep 'status_code="5' | grep -i notification   # rỗng
```

- **Thư `FAILED`:** thử đủ năm lần trong 75 giây mà máy chủ thư chưa sống. Nội dung còn trong bảng. Sửa máy chủ thư rồi gửi lại, **GHI DEV**:

  ```sql
  UPDATE platform.email_delivery_logs SET status = 'QUEUED', attempts = 0, next_attempt_at = now() AT TIME ZONE 'UTC', updated_at = now() AT TIME ZONE 'UTC'
  WHERE status = 'FAILED' AND html IS NOT NULL AND created_at >= '<GIO>';
  ```

- **Tin hỏng vào `orders.dlq`** mang header `x-first-death-queue: notifications.dispatch.q`; xem và gửi lại theo [runbook SP5 lát 2 mục 7](runbook-sp5-lat2.md).

Xong thì ghi `docs/cutover-log.md`: sáu route, hai worker, giờ, commit.

## 8. Lùi: GHI DEV

**Route:** đổi sáu rule thành `nest`, `kill -HUP` proxy. Lúc nào cũng được, không phụ thuộc worker.

**Worker:** phải gửi hết thư trước khi tắt `notification-email`, vì Nest không đọc thư Go để lại trong bảng.

```bash
sed -i '/^GO_WORKERS_ON=/s/,notification-dispatch//' .env && batgo          # tin mới nằm chờ trong hàng đợi
q "SELECT count(*) FROM platform.email_delivery_logs WHERE status = 'QUEUED' AND next_attempt_at IS NOT NULL"   # hỏi lại tới khi 0, thường dưới 80 giây
sed -i '/^GO_WORKERS_ON=/s/,notification-email//' .env && batgo
sed -i '/^NEST_WORKERS_OFF=/s/,notification-dispatch//' $N/.env && batnest
hang '^notifications'                                                      # 1 consumer, tin chờ về 0
```

Nest nhận lại thì thông báo đơn hàng trở về như trước: chỉ "đã đặt đơn", không số đơn. Binding `flash-sale.order.placed` ở lại, Nest gặp thì bỏ qua (đã diễn tập, DLQ rỗng).

**Binary:** lùi route và worker trước, rồi `cp bin/api.$CU bin/api.moi && batgo` (`batgo` tự đổi `api.moi` thành `api`). Bản cũ không biết hai tên worker nên không boot, và không có sáu route.

## 9. Đã diễn tập

2026-12-30 trên hạ tầng tạm, Nest `7919b98`, Go và proxy thật: smoke 16/16 thẳng Go, thẳng Nest, qua proxy trước và sau HUP; cắt worker, lùi worker, gửi bù như mục 5 và 8. Vòng đời năm đơn, `kill -9` chín lần và máy chủ thư sập rồi sống lại: `scripts/vong-thong-bao-6l2.mjs`.

## 10. Khác Nest đã biết

- ID-056: người nhận, chữ và link của nhóm đơn hàng. ID-057: email qua bảng, không SendGrid.
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-195 đến NB-200. Đáng chú ý: thông báo "shop trả lời đánh giá" dẫn tới trang không có (NB-195), và chín loại trong trang cài đặt không bao giờ tới ai (NB-196 đến NB-198).
