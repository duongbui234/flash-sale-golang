# Runbook cắt SP5 lát 2: việc chạy ngầm của flash sale (3 worker)

Quy trình mỗi lần cắt một worker giống [runbook SP4a mục 4](runbook-cat-sp4a.md#4-quy-trình-mỗi-lần-cắt). Ở đây chỉ ghi phần riêng của lát này. Không đổi `routes.yaml`, không HUP proxy.

Mọi bước trên dev là của chủ dự án. **Tạo chiến dịch thử (mục 5) cần duyệt riêng.** Proxy dev ở cổng **8010**.

| Worker | Việc | Cặp replay với Nest `b3212fc`, 0 diff |
|---|---|---|
| `stock-reservation` | đơn bị huỷ thì trả hàng về kho, trả suất về chiến dịch | 605 (cả hai) |
| `flash-sale` | nạp sẵn, mở bán, gọi người khỏi phòng chờ, kết thúc chiến dịch | |
| `flash-sale-metrics` | số suất và số người chờ trên `/metrics`, mỗi 30 giây | không replay: `TestSoDo` |

Route quản trị và mua hàng vẫn ở Nest tới lát 3. Người mua vẫn nối WebSocket tới Nest; Go gửi sự kiện qua Redis.

## 1. Điều kiện

- Nest `b3212fc` đang chạy. Dev tắt thì bật lại trước, bằng các hàm ở mục 2: `batnest; batgo; batproxy`.
- Binary Go có `orders.dlq` (build ở mục 2 rồi kiểm):

  ```bash
  REV=$(go version -m bin/api.moi | sed -n 's/.*vcs\.revision=//p')
  git merge-base --is-ancestor "$(git log -1 --format=%H -- internal/platform/mq/topology.go)" "$REV" && echo "đủ mới"
  ```

- Không có chiến dịch nào hẹn hay đang mở, và không có tin nào đang chờ. Mở `bash` (không phải zsh), chạy khối P0 của [runbook SP4a](runbook-cat-sp4a.md#2-chuẩn-bị-một-lần-trên-dev) để có `q`, `mqq`, `r`, `kiemten`, rồi trong cùng shell đó:

  ```bash
  TEN_HOP="$TEN_HOP payment-expiry order-expiry order-auto-complete stock-reservation flash-sale flash-sale-metrics"
  q "SELECT status, count(*) FROM marketing.flash_sale_campaigns WHERE status IN ('SCHEDULED','PRE_WARMING','ACTIVE') GROUP BY 1"   # rỗng
  mqq orders.stock-reservation.q $DLQ_ALL                                                                                          # ghi lại số message của từng DLQ
  date -u '+%F %T'                                                                                                                 # GIO, dùng ở mục 6
  ```

  `orders.dlq` báo `KHONG CO QUEUE` trước khi binary mới chạy lần đầu là đúng.

## 2. Thay binary Go: GHI DEV

Khai các hàm bật tiến trình trước, mọi mục sau đều dùng. Mỗi tiến trình là một unit riêng của systemd: phiên T3 Code hay Claude Code chạy trong một scope có `KillMode=control-group`, nên tiến trình bật từ phiên đó tắt theo khi phiên đóng, kể cả đã `setsid nohup` (đã gặp 2026-12-25 và 2026-12-26).

```bash
G=/home/ddevtk/code/flash-sale-golang; N=/home/ddevtk/code/flash-sale/backend; NODE=$HOME/.nvm/versions/node/v24.15.0/bin/node
bat() {   # bat <unit> <cổng> <thư mục> <log> <lệnh>: dừng tiến trình đang giữ cổng, chạy lệnh thành unit riêng, chờ sẵn sàng
  local p i; systemctl --user stop "$1" 2>/dev/null
  p=$(ss -ltnpH "sport = :$2" | grep -oP 'pid=\K[0-9]+' | head -1)
  [ -n "$p" ] && kill "$p" && while kill -0 "$p" 2>/dev/null; do sleep 0.2; done
  [ "$1" = flashsale-go ] && [ -f "$G/bin/api.moi" ] && mv "$G/bin/api.moi" "$G/bin/api"
  systemd-run --user --quiet --collect --unit="$1" -p WorkingDirectory="$3" -p StandardOutput=append:"$4" -p StandardError=append:"$4" -p TimeoutStopSec=40 bash -c "$5"
  for i in $(seq 80); do curl -sf -o /dev/null "http://localhost:$2/api/v1/flash-sale/campaigns" && { echo "$1 sẵn sàng $(date +%T)"; return; }; sleep 0.5; done
  echo "$1 KHÔNG LÊN sau 40 giây:"; tail -5 "$4"; return 1
}
batnest()  { bat flashsale-nest 8100 "$N" "$G/bin/logs/nest.log" "exec $NODE dist/main"; }
batgo()    { bat flashsale-go 8180 "$G" "$G/bin/logs/go-api.log" "set -a; . ./.env; set +a; exec bin/api"; }
batproxy() { bat flashsale-proxy 8010 "$G" "$G/bin/logs/proxy.log" "set -a; . ./.env; set +a; PROXY_PORT=8010 exec bin/shadowproxy"; }
```

Dừng một tiến trình: `systemctl --user stop flashsale-go`. HUP proxy vẫn là `kill -HUP <pid>`.

Rồi thay binary, chưa đổi `GO_WORKERS_ON`. Go tự khai `orders.dlq` lúc lên.

```bash
cd /home/ddevtk/code/flash-sale-golang
cp bin/api bin/api.7524107 && cp bin/logs/go-api.log bin/logs/go-api.7524107.log   # bản để lùi
T=$(mktemp -d) && git clone -q . "$T/go" && ( cd "$T/go" && go build -o "$OLDPWD/bin/api.moi" ./cmd/api ) && rm -rf "$T"   # clone sạch: checkout có thể đang sửa dở
go version -m bin/api.moi | grep vcs                                               # revision đúng commit cần, modified=false
batgo
mqq orders.dlq   # messages=0
```

## 3. Cắt: GHI DEV

Ba bước theo đúng thứ tự này. Nest chỉ khởi động lại một lần. Trước mỗi bước chạy `kiemten "<danh sách mới>"`; tên lạ thì bên đó không boot. `backend/.env` của Nest kết thúc dòng bằng CRLF: thêm tên **trước** `\r`, sai chỗ là thành tên lạ (`sed -i '/^NEST_WORKERS_OFF=/s/\r\?$/,<tên>&/' $N/.env`). Số của `mqq` trễ tới khoảng 10 giây sau khi khởi động lại: thấy `go=0` thì chờ rồi hỏi lại.

1. **Go nhận thêm `stock-reservation`.** Thêm tên vào `GO_WORKERS_ON` trong `.env`, `batgo`. Hai bên cùng nhận tin trên một hàng đợi, khử trùng chung bằng `processed_events`.

   ```bash
   mqq orders.stock-reservation.q   # go=1 nest=1
   ```

2. **Nest tắt cả ba.** Thêm `stock-reservation,flash-sale,flash-sale-metrics` vào `NEST_WORKERS_OFF` trong `backend/.env`, `batnest`.

   ```bash
   mqq orders.stock-reservation.q   # go=1 nest=0
   ```

3. **Go nhận thêm `flash-sale,flash-sale-metrics`.** Sửa `.env`, `batgo`. Nest phải tắt trước: đây là chỗ ngược với runbook SP4a, vì hai bên không có khoá chung cho việc gọi người khỏi phòng chờ. Quãng giữa bước 2 và 3 không ai chạy chiến dịch, nên mới cần điều kiện "không có chiến dịch nào".

   ```bash
   grep 'worker chạy ngầm đã bật' bin/logs/go-api.log | tail -16 | grep -oE '"worker":"[^"]+"'   # đủ 16, có ba tên mới
   ```

## 4. Thử một đơn thường: GHI DEV

Đặt một đơn, không thanh toán, rồi huỷ, khoảng 10 giây. Hàng phải về kho đúng một lần.

```bash
set -a; . ./.env; set +a
export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH
SKU=019ea7e9-ff44-7524-8f1e-98ff3e90d1f5   # 2026-12-26: tồn 123, giữ 1, ngân sách flash sale 24
node scripts/vong-chien-dich-5l2.mjs --thu don $SKU user_049991@flashsale.com   # chỉ kiểm điều kiện
node scripts/vong-chien-dich-5l2.mjs don $SKU user_049991@flashsale.com
```

## 5. Thử một chiến dịch thật: GHI DEV, duyệt riêng

Khoảng 9 phút. ADMIN tạo chiến dịch 5 suất, mở sau 5 phút rưỡi, bán 3 phút. Ba người vào phòng chờ, người 1 mua rồi huỷ, người 2 mua, chiến dịch kết thúc, người 2 huỷ. Script cũng so danh sách và chi tiết giữa Go và Nest lúc đang bán (phần lát 1 chưa so được trên dev).

```bash
node scripts/vong-chien-dich-5l2.mjs --thu chien-dich $SKU user_04999{1,2,3}@flashsale.com
node scripts/vong-chien-dich-5l2.mjs chien-dich $SKU user_04999{1,2,3}@flashsale.com
```

Chỉ đạt khi thoát 0 và dòng cuối là `mọi bước ĐẠT`. Trong lúc bán, chiến dịch hiện công khai trên trang `/flash-sale` của dev. Để lại một chiến dịch `ENDED`, hai đơn `CANCELLED`, và audit, thông báo của chúng; kho của SKU về như cũ.

Hỏng giữa chừng hay Ctrl-C: script huỷ các đơn còn treo, và huỷ chiến dịch nếu nó chưa nạp sẵn. Đã nạp sẵn thì không huỷ được, để nó tự kết thúc.

Đã diễn tập ngày 2026-12-26 trên hạ tầng tạm, với Nest `b3212fc`, Go và proxy thật: cả hai vòng, Ctrl-C, ba bước của mục 3, lùi (mục 8), phát lại tin hỏng (mục 7).

## 6. Chốt chỉ đọc

Ngay sau mục 4, sau mục 5, và một ngày sau. `GIO` là giờ UTC ghi ở mục 1.

```bash
GIO='2026-12-26 00:00:00'
# đơn thường đã huỷ | trong đó thiếu dòng trả kho: số sau phải 0
q "SELECT count(*), count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM catalog.inventory_ledger l WHERE l.order_id = h.order_id AND l.change_type = 'RELEASE')) FROM trading.order_status_histories h WHERE h.created_at > '$GIO' AND h.created_at < now() - interval '1 minute' AND h.to_status = 'CANCELLED' AND NOT EXISTS (SELECT 1 FROM trading.order_items i WHERE i.order_id = h.order_id AND i.sku_info->>'source' = 'flash-sale')"
# số kho vô lý: 0
q "SELECT count(*) FROM catalog.inventories WHERE reserved_stock < 0 OR reserved_stock > total_stock OR flash_sale_stock < 0 OR flash_sale_reserved < 0 OR flash_sale_sold < 0"
# suất đang giữ khi không có chiến dịch nào từ DRAFT tới ACTIVE: chỉ SKU seed …000304, giữ 2
q "SELECT sku_id, flash_sale_reserved FROM catalog.inventories WHERE flash_sale_reserved <> 0"
r --scan --pattern 'flash:*' | head                                             # rỗng khi không có chiến dịch
mqq orders.stock-reservation.q $DLQ_ALL                                          # go=1 nest=0; DLQ không tăng
q "SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' AND created_at < now() - interval '1 minute'"   # 0
grep '"level":"ERROR"' bin/logs/go-api.log | grep -E 'flash sale|stock-reservation' | tail   # rỗng
```

Mốc trên dev trước khi cắt, 2026-12-26: 33.403 đơn đã huỷ, không đơn nào thiếu dòng trả kho, không số kho nào vô lý.

Hai cảnh báo `FlashSaleOversell` và `FlashSaleQueueDepthHigh` đọc số đo của worker mới: Prometheus phải scrape thẳng Go `:8180` (ID-022), không qua proxy.

Xong thì ghi vào `docs/cutover-log.md`: ba dòng ở mục "Worker SP4a", một dòng deploy ở mục "SP5". Câu đầu bỏ qua phút vừa rồi: phải thấy số trước ít nhất là 1, `0|0` là chạy sớm quá.

## 7. Khi `orders.dlq` có tin

Go và Nest không tự đọc hàng đợi này (ID-048). Nó chứa tin hỏng của **hai** hàng đợi: `orders.stock-reservation.q` (trả kho, Go chạy) và `notifications.dispatch.q` (thông báo, Nest chạy).

Xem mà không lấy ra:

```bash
curl -s -u "$RABBITMQ_USER:$RABBITMQ_PASS" http://localhost:15672/api/queues/%2F/orders.dlq/get -X POST -H 'Content-Type: application/json' \
  -d '{"count":50,"ackmode":"ack_requeue_true","encoding":"auto"}' | python3 -c '
import json, sys
for m in json.load(sys.stdin):
    h = m["properties"].get("headers", {})
    print("id=%s tu=%s loai=%s don=%s" % (h.get("x-event-id"), h.get("x-first-death-queue"), m["routing_key"], h.get("x-aggregate-id")))'
grep 'inbox: consumer handler failed' bin/logs/go-api.log | grep stock-reservation | tail   # vì sao hỏng
```

Tin từ `orders.stock-reservation.q` nghĩa là đơn đã huỷ mà hàng chưa về kho. Sửa nguyên nhân trước, rồi cho outbox gửi lại đúng sự kiện đó. **GHI DEV:**

```sql
UPDATE platform.outbox_events SET status = 'PENDING', retry_count = 0, next_retry_at = NULL, published_at = NULL, last_error = NULL
WHERE id IN (<id đã xem>) AND event_type = 'order.cancelled' AND status = 'PUBLISHED';
```

- Gửi lại an toàn: consumer nào đã xử lý sự kiện thì `processed_events` chặn, nên người mua không nhận thông báo lần hai. Gửi nhầm một tin đã xong cũng không đổi gì.
- Làm trong **7 ngày**: sau đó `outbox-cleanup` xoá dòng, phải trả kho bằng tay.
- Kiểm bằng câu đầu của mục 6. Kho đúng rồi mới bỏ tin khỏi `orders.dlq`: gọi lại lệnh xem với `"ackmode":"ack_requeue_false"` và `count` bằng đúng số tin đã xử lý. Lệnh lấy từ đầu hàng đợi, nên khi còn tin chưa xử lý thì để nguyên.

## 8. Lùi: GHI DEV

Bỏ tên khỏi `NEST_WORKERS_OFF`, `batnest`; rồi bỏ khỏi `GO_WORKERS_ON`, `batgo`.

- **`stock-reservation`:** lúc nào cũng được.
- **`flash-sale`, `flash-sale-metrics`:** chỉ khi không còn chiến dịch hẹn hay đang mở. Lùi giữa lúc đang bán thì Nest không gọi ai khỏi phòng chờ nữa, vì nhịp gọi người của Nest chỉ được tạo khi chính Nest mở bán. Sau khi [cắt lát 3](runbook-sp5-lat3.md), lùi route `schedule` về Nest **trước**, rồi mới chờ hết chiến dịch: chiến dịch do Go lên lịch không có job BullMQ, Nest sẽ không bao giờ mở nó. Chiến dịch Go hẹn còn xa thì huỷ, rồi tạo lại và lên lịch qua Nest (`CANCELLED` không lên lịch lại được).
- **Lùi binary về `bin/api.7524107`:** bỏ cả ba tên khỏi `GO_WORKERS_ON` trước, bản cũ không biết tên này nên không boot. `orders.dlq` ở lại trên broker, vô hại.

Không có dữ liệu phải dọn. Mỗi lần lên lịch, Nest vẫn đưa ba job vào Redis (`bull:flash-sale:*`) dù worker của nó đã tắt. Khi bật lại, Nest bỏ qua job của chiến dịch đã kết thúc: log `status=ENDED (expected SCHEDULED) → skip`.

## 9. Khác Nest đã biết

- ID-047: lịch đọc từ DB, bước hỏng làm lại tới khi xong. ID-048: `orders.dlq`.
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-167 đến NB-169. Đáng chú ý nhất là NB-167: Redis mất dữ liệu lúc đang bán thì chiến dịch ngừng bán tới giờ kết thúc.
