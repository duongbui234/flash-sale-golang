# Runbook cắt SP5 lát 4: người mua flash sale (3 route)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt) (smoke trước HUP → commit rule → pull → HUP → smoke → theo dõi → ghi `cutover-log.md`). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án. **Vòng thật ở mục 5 cần duyệt riêng.** Proxy dev ở cổng **8010**.

| Route | Cặp replay với Nest `b3212fc`, 0 diff |
|---|---|
| `POST /api/v1/flash-sale/campaigns/{id}/queue/join` | 185 |
| `GET /api/v1/flash-sale/campaigns/{id}/queue/position` | 175 |
| `POST /api/v1/flash-sale/campaigns/{id}/purchase` | 715 |

## 1. Điều kiện

- Dev chạy đủ: Postgres, PgBouncer, RabbitMQ, MinIO, Redis, Elasticsearch; Nest `b3212fc`, Go api, proxy.
- Đĩa còn chỗ cho Elasticsearch. Ngày 2026-12-29 ổ `/` đã dùng 95%. Quá 90% thì Elasticsearch không cấp shard mới, quá 95% thì khoá ghi index; khi đó mọi `product-view.updated` do chiến dịch sinh ra rơi vào `product-view.events.dlq`.

  ```bash
  df -h / | tail -1                                             # nên dưới 90%
  curl -s 'http://localhost:9200/_cat/indices?h=health,index'     # không dòng nào red
  ```
- CI của các commit lát 4 xanh.
- Ba worker đang ở **Go**: `flash-sale` phát vé và chạy lịch, `order-expiry` huỷ đơn không trả tiền, `stock-reservation` trả suất.

  ```bash
  for w in flash-sale order-expiry stock-reservation; do
    grep '^GO_WORKERS_ON=' .env | tr -d '\r' | tr '=,' '\n\n' | grep -x "$w"
  done   # in đủ ba tên
  ```

- Công tắc bật cho mọi người, và ghi mốc cho mục 6. **Chỉ đọc:**

  ```bash
  q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
  q "SELECT enabled, rollout_percentage FROM platform.feature_flags WHERE name = 'flash_sale_kill_switch'"           # t|100
  q "SELECT count(*), sum(flash_sale_stock + flash_sale_reserved + flash_sale_sold) FROM catalog.inventories"        # mốc tổng
  date -u '+%F %T'                                                                                                   # GIO
  ```

## 2. Thay binary Go: GHI DEV

Khai các hàm `bat`, `batgo`, `batproxy` ở [mục 2 của runbook lát 2](runbook-sp5-lat2.md#2-thay-binary-go-ghi-dev), rồi:

```bash
cd /home/ddevtk/code/flash-sale-golang
cp bin/api bin/api.8d808e7 && cp bin/logs/go-api.log bin/logs/go-api.8d808e7.log   # bản để lùi
T=$(mktemp -d) && git clone -q . "$T/go" && ( cd "$T/go" && go build -o "$OLDPWD/bin/api.moi" ./cmd/api )
go version -m bin/api.moi | grep vcs                                               # revision đúng commit cần, modified=false
batgo
```

`GO_WORKERS_ON` giữ nguyên. Proxy không cần thay binary. `batgo` chờ lượt mua đang chạy xong rồi mới tắt.

## 3. Smoke trước HUP

Lát `5l4`, 12 ca, không tạo đơn: mỗi route có 401, `join` và `purchase` có 403 thiếu CSRF, 404 id không có, `purchase` thiếu khoá và thân sai. Ca 404 của `purchase` ghi rồi xoá một dòng `idempotency_keys`. Không có ca 403 thiếu quyền: USER, SELLER, ADMIN đều có `flash-sale:join` và `flash-sale:purchase`.

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
SMOKE_XFF=10.150.4.15 BASE=http://localhost:8180 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 5l4
SMOKE_XFF=10.150.4.16 BASE=http://localhost:8100 scripts/smoke-sp3.sh 5l4
```

Cả hai phải `12/12`, thoát 0. Khác thì DỪNG.

## 4. Cắt: hai đợt

Hàng chờ, vé, suất, hạn mức, khoá idempotency và đơn đều nằm chung Redis và DB, nên phòng chờ ở Go mà mua ở Nest chạy được. Cắt phòng chờ trước, mua sau.

### Đợt 1: phòng chờ

Thêm **trước** `- match: "*"` trong `routes.yaml`:

```yaml
# SP5 lát 4 — người mua flash sale (docs/runbook-sp5-lat4.md).
- match: "POST /api/v1/flash-sale/campaigns/{id}/queue/join"
  mode: go
- match: "GET /api/v1/flash-sale/campaigns/{id}/queue/position"
  mode: go
```

**Cùng commit đó** khai corpus replay của lát vào cổng golden, không thì CI đỏ ở `TestGoldenFixture_MoiRuleShadowGoCoGolden`:

```bash
sed -i 's/"flash-doc", "flash-quantri"}/"flash-doc", "flash-quantri", "flash-mua"}/; s/^\/\/ flash-doc SP5 lát 1, flash-quantri SP5 lát 3\.$/\/\/ flash-doc SP5 lát 1, flash-quantri SP5 lát 3, flash-mua SP5 lát 4./' cmd/api/golden_fixture_test.go
```

Commit `cut(flash-sale): phòng chờ sang go (SP5 lát 4)`, push, chờ CI xanh, rồi trên dev `git pull --ff-only` và `kill -HUP` proxy. Sau HUP:

```bash
SMOKE_XFF=10.150.5.15 BASE=http://localhost:8010 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 5l4
```

`12/12`; bảy ca `queue/*` là `go=có`, năm ca `purchase` là `go=KHÔNG`.

### Đợt 2: mua

```yaml
- match: "POST /api/v1/flash-sale/campaigns/{id}/purchase"
  mode: go
```

Commit `cut(flash-sale): mua flash sale sang go (SP5 lát 4)`, push, CI xanh, pull, HUP, chạy lại smoke trên: `12/12`, mọi ca `go=có`.

Đã thử cả hai đợt trong một bản clone trên `579422d` (2026-12-29): `go test ./internal/proxy ./cmd/api -short` xanh sau mỗi đợt. `internal/proxy/routes_test.go` không phải sửa.

## 5. Vòng thật: GHI DEV, duyệt riêng

### 5.1 Script

```bash
set -a; . ./.env; set +a
export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH
SKU=019ea7e9-ff44-7524-8f1e-98ff3e90d1f5
node scripts/vong-chien-dich-5l2.mjs --thu mua $SKU user_04999{1,2,3}@flashsale.com   # chỉ kiểm điều kiện
node scripts/vong-chien-dich-5l2.mjs mua $SKU user_04999{1,2,3}@flashsale.com         # khoảng 24 phút
```

Đạt khi thoát 0 và dòng cuối là `mọi bước ĐẠT`. SKU cần còn ít nhất 5 suất ngân sách, và không chiến dịch nào khác đang hẹn hay mở.

Để lại trên dev: một đơn `PAID` kèm payment MOCK và **một suất bán thật** (ngân sách bớt 1, đã bán thêm 1, tổng ở mục 1 không đổi), một đơn `CANCELLED`, một chiến dịch `ENDED`, audit, outbox và thông báo của chúng. Trong lúc bán, chiến dịch hiện công khai trên `/flash-sale` của dev.

Đã diễn tập ngày 2026-12-29 trên hạ tầng tạm với Nest `b3212fc`, Go và proxy thật: smoke 12/12 ở cả ba; vòng `mua` đạt mọi bước trừ `DLQ không tăng`, vì dàn tạm không có Elasticsearch. Dựng Elasticsearch rồi phát lại thì cả 8 tin `product-view.updated` được xử lý.

### 5.2 Trình duyệt (spec SP5 §9 mục 2)

Chạy sau 5.1, vì script đòi không có chiến dịch nào khác. Frontend phải trỏ vào proxy (mặc định `:8000` trên máy này là app khác):

```bash
cd /home/ddevtk/code/flash-sale/frontend && NEXT_PUBLIC_API_URL=http://localhost:8010/api/v1 pnpm dev   # cổng 3000
```

1. ADMIN tạo chiến dịch ở `/dashboard/flash-sale/new`: mượn 3 suất của SKU trên, tối đa 2 suất một người, mở sau ít nhất 5 phút, bán 30 phút; lên lịch.
2. Một tài khoản USER mở `/flash-sale/<slug>` trước giờ mở, vào phòng chờ khi mở.
3. Phải thấy hộp mua hiện ra mà không tải lại trang (sự kiện `checkout_ready` đi qua proxy), rồi mua được hai đơn, mỗi đơn 1 suất.
4. Đơn thấy ở trang đơn hàng. Địa chỉ rỗng và không có nút thanh toán là đã biết (NB-186).

Để tự hết hạn: hai đơn `CANCELLED` sau 15,5 đến 16,5 phút (hạn giữ 15 phút 30 giây, cron `order-expiry` chạy mỗi phút), suất về chiến dịch.

## 6. Chốt chỉ đọc

Sau mục 4, sau mục 5, và một ngày sau. `q` và `GIO` ở mục 1; thay `<GIO>`.

```bash
# tổng ngân sách + giữ + bán: bằng mốc ở mục 1 nếu không ai nạp thêm ngân sách
q "SELECT count(*), sum(flash_sale_stock + flash_sale_reserved + flash_sale_sold) FROM catalog.inventories"
# số âm: 0
q "SELECT count(*) FROM catalog.inventories WHERE flash_sale_stock < 0 OR flash_sale_reserved < 0 OR flash_sale_sold < 0"
# sold_count bằng số suất trong đơn chưa huỷ: hai cột cuối bằng nhau ở mọi dòng
q "SELECT c.id, t.sku_id, t.sold_count, (SELECT coalesce(sum(i.quantity), 0) FROM trading.orders o JOIN trading.order_items i ON i.order_id = o.id WHERE o.status <> 'CANCELLED' AND i.sku_id = t.sku_id AND i.sku_info->>'campaignId' = c.id::text) FROM marketing.flash_sale_campaigns c JOIN marketing.flash_sale_items t ON t.campaign_id = c.id WHERE c.created_at >= '<GIO>'"
# outbox kẹt: 0
q "SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' AND created_at >= '<GIO>' AND created_at < (now() AT TIME ZONE 'utc') - interval '1 minute'"
# khoá Redis khi không còn chiến dịch nào: rỗng, trừ khoá suất 0 của SKU lạ (NB-182)
docker exec -e REDISCLI_AUTH="$REDIS_PASSWORD" flashsale_redis redis-cli -n "${REDIS_DB:-0}" --scan --pattern 'flash:*'
# 5xx ở ba route: rỗng
curl -s http://localhost:8180/api/v1/metrics | grep '^http_requests_total' | grep 'status_code="5' | grep flash-sale
grep '"level":"ERROR"' bin/logs/go-api.log | grep -i 'flash' | tail
# DLQ không tăng
docker exec flashsale_rabbitmq rabbitmqctl -q list_queues name messages | grep '\.dlq'
```

Log có dòng `COMPENSATION FAILED` thì Redis lệch tới khi đối soát: xem [runbook lát 2](runbook-sp5-lat2.md) trước khi làm gì tiếp.

Xong thì ghi ba dòng vào `docs/cutover-log.md`.

## 7. Lùi: GHI DEV

Đổi rule thành `nest` (hay bỏ đi), `kill -HUP` proxy. Route nào cũng được, lúc nào cũng được, kể cả đang bán: vé, hàng chờ, suất, hạn mức, khoá idempotency và đơn đều chung. Không có dữ liệu phải dọn.

Lùi binary về `bin/api.8d808e7`: đổi rule trước, bản cũ không có ba route nên trả 404.

## 8. Khác Nest đã biết

- ID-050: Redis mất trả lời giữa lúc mua thì Go không gửi lại lệnh và trả 500; suất có thể bị giữ tới khi đối soát.
- ID-051: Go đọc công tắc thẳng từ DB, bật tắt có hiệu lực ngay.
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-180 đến NB-186. Đáng chú ý: một vé dùng được cho hai lượt mua song song, chỉ hạn mức chặn (NB-180); đang giữ vé vẫn vào lại phòng chờ (NB-181); process chết giữa lúc trừ suất và tạo đơn thì bán hụt tới khi đối soát (NB-185); đơn không có địa chỉ giao hàng (NB-186).
