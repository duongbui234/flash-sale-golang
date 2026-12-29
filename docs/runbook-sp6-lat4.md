# Runbook SP6 lát 4: tắt Nest

Ba bước, mỗi bước lùi được: (1) `*` về Go, Nest vẫn chạy, chờ ít nhất 24 giờ; (2) dừng Nest, giữ bản lùi 7 ngày; (3) sau 7 ngày thì dọn. Spec: [`2026-12-30-sp6-tat-nest-design.md`](superpowers/specs/2026-12-30-sp6-tat-nest-design.md) §7.5.

Mọi lệnh chỉ đọc, trừ chỗ đánh dấu **GHI DEV: chỉ làm khi chủ dự án đồng ý**. Mỗi bước xin duyệt riêng. Proxy dev ở cổng **8010**. Repo Nest không bị xoá: nó còn giữ schema Prisma, frontend, và `dist` để replay offline.

## 1. Khai hàm

Mở `bash` (không phải zsh), dùng một shell cho cả bước. Mở shell mới thì khai lại.

```bash
G=/home/ddevtk/code/flash-sale-golang; N=/home/ddevtk/code/flash-sale/backend; NODE=$HOME/.nvm/versions/node/v24.15.0/bin/node
export PATH=$(dirname $NODE):$PATH; cd $G; set -a; . ./.env; set +a
NEST=http://localhost:8100; GO=http://localhost:8180; PROXY=http://localhost:8010
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1" </dev/null; }
rd() { docker exec ${REDIS_PASSWORD:+-e "REDISCLI_AUTH=$REDIS_PASSWORD"} flashsale_redis redis-cli -n "${REDIS_DB:-0}" "$@" </dev/null; }
rb() { docker exec ${REDIS_PASSWORD:+-e "REDISCLI_AUTH=$REDIS_PASSWORD"} flashsale_redis redis-cli -n 0 "$@" </dev/null; }   # BullMQ của Nest luôn ở DB 0, không theo REDIS_DB
mqq() { docker exec flashsale_rabbitmq rabbitmqctl -q list_queues name messages consumers </dev/null; }
bat() {   # bat <unit> <cổng> <thư mục> <log> <lệnh>: dừng tiến trình đang giữ cổng, chạy lệnh thành unit riêng, chờ sẵn sàng
  local p i; systemctl --user stop "$1" 2>/dev/null
  p=$(ss -ltnpH "sport = :$2" | grep -oP 'pid=\K[0-9]+' | head -1)
  [ -n "$p" ] && kill "$p" && while kill -0 "$p" 2>/dev/null; do sleep 0.2; done
  [ "$1" = flashsale-go ] && [ -f "$G/bin/api.moi" ] && mv "$G/bin/api.moi" "$G/bin/api"
  [ "$1" = flashsale-proxy ] && [ -f "$G/bin/shadowproxy.moi" ] && mv "$G/bin/shadowproxy.moi" "$G/bin/shadowproxy"
  systemd-run --user --quiet --collect --unit="$1" -p WorkingDirectory="$3" -p StandardOutput=append:"$4" -p StandardError=append:"$4" -p TimeoutStopSec=40 bash -c "$5"
  for i in $(seq 80); do curl -sf -o /dev/null "http://localhost:$2/api/v1/flash-sale/campaigns" && { echo "$1 sẵn sàng $(date +%T)"; return; }; sleep 0.5; done
  echo "$1 KHÔNG LÊN sau 40 giây:"; tail -5 "$4"; return 1
}
batnest()  { bat flashsale-nest 8100 "$N" "$G/bin/logs/nest.log" "exec $NODE dist/main"; }
batgo()    { bat flashsale-go 8180 "$G" "$G/bin/logs/go-api.log" "set -a; . ./.env; set +a; exec bin/api"; }
batproxy() { bat flashsale-proxy 8010 "$G" "$G/bin/logs/proxy.log" "set -a; . ./.env; set +a; PROXY_PORT=8010 exec bin/shadowproxy"; }
hup() { kill -HUP "$(ss -ltnpH 'sport = :8010' | grep -oP 'pid=\K[0-9]+' | head -1)"; sleep 1; tail -1 $G/bin/logs/proxy.log; }

# smoke <lát> <số cuối của IP giả>: mỗi lượt một IP, vì login chỉ 5 lần mỗi phút một IP. In dòng tổng và mọi ca trượt hay không tới Go.
# Không dùng lát 3g ở đây: nó tốn lượt đánh giá, chỉ 3 lượt mỗi giờ một tài khoản, chạy lại là 429.
export SMOKE_EMAIL=user_049991@flashsale.com
smoke() { SMOKE_XFF=10.150.7.$2 BASE=$PROXY GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh $1 | grep -E 'ca đạt|TRƯỢT|KHÔNG'; }

# Bộ đếm request của Nest, bỏ /metrics. Dòng đầu là giờ Nest khởi động: khác nhau giữa hai lần đọc thì bộ đếm đã về 0.
demnest() { systemctl --user show -p ExecMainStartTimestamp flashsale-nest; curl -sf $NEST/api/v1/metrics | grep '^http_requests_total{' | grep -v 'route="/api/v1/metrics"' | sort; }

# Việc còn trong bốn hàng đợi BullMQ của Nest. Không hàng nào được có việc đang chờ.
HANGDOI='flash-sale reservation-expiry mock-payment-confirm notifications.email'
dembull() {
  local h l z
  for h in $HANGDOI; do
    printf '%s' "$h"
    for l in wait active paused; do printf ' %s=%s' $l "$(rb LLEN bull:$h:$l)"; done
    for z in prioritized delayed failed completed; do printf ' %s=%s' $z "$(rb ZCARD bull:$h:$z)"; done
    echo
  done
}
```

## 2. Kiểm trước, dùng cho cả bước 1 và bước 2

Khai một lần, rồi gọi `kiemcat`. Hàm này kiểm từng route và từng worker theo tên, vì route chưa có rule riêng thì đi theo `*` và không hiện ra khi chỉ tìm chữ `nest`.

```bash
kiemcat() {
  local r loi=0
  while read -r r; do
    awk -v m="- match: \"$r\"" 'index($0, m) == 1 { getline; if ($2 == "go") ok = 1 } END { exit !ok }' routes.yaml || { echo "CHƯA CẮT: $r"; loi=1; }
  done <<'R'
GET /api/v1/health
GET /api/v1/health/live
GET /api/v1/health/ready
GET /api/v1/metrics
GET /api/v1/shops/me
GET /api/v1/vouchers/my
GET /api/v1/admin/search/dlq/size
POST /api/v1/admin/search/dlq/replay
POST /api/v1/admin/search/reindex
POST /api/v1/admin/product-view/{id}/rebuild
POST /api/v1/admin/product-view/_rebuild-all
GET /api/v1/me/notification-preferences
PATCH /api/v1/me/notification-preferences
GET /api/v1/notifications
GET /api/v1/notifications/unread-count
PATCH /api/v1/notifications/read-all
PATCH /api/v1/notifications/{id}/read
GET /socket.io/
R
  grep -A1 '^- match:' routes.yaml | grep -B1 'mode: \(nest\|shadow\)' | grep match | grep -v '"\*"' && { echo "CÒN RULE CHƯA VỀ GO"; loi=1; }
  tenw() { tr -d '\r' | cut -d= -f2 | tr ',' '\n' | grep . | sort; }
  # mọi tên worker mà Go biết đều phải đang bật
  comm -23 <(sed -n '/^const (/,/^)/p' internal/platform/worker/worker.go | grep -oP '= "\K[^"]+' | sort) <(grep '^GO_WORKERS_ON=' .env | tenw) | grep . && { echo "WORKER TRÊN CHƯA BẬT Ở GO"; loi=1; }
  # Nest phải tắt mọi thứ Go đang chạy; chỉ notification-email là Nest không có cờ
  comm -23 <(grep '^GO_WORKERS_ON=' .env | tenw) <(grep '^NEST_WORKERS_OFF=' $N/.env | tenw) | grep -vx notification-email && { echo "WORKER TRÊN CHƯA TẮT Ở NEST"; loi=1; }
  [ $loi = 0 ] && echo "đã cắt hết"; return $loi
}
kiemcat                                                               # mong đúng một dòng "đã cắt hết"; khác thì dừng
q "SELECT status, count(*) FROM marketing.flash_sale_campaigns WHERE status IN ('SCHEDULED','PRE_WARMING','ACTIVE') GROUP BY 1"   # mong rỗng
curl -s "http://localhost:9200/_cat/aliases/products?h=alias,index"   # mong một dòng
curl -s $GO/api/v1/health/ready | head -c 300; echo                   # mong "status":"ok"
```

Prometheus đang chạy thì target `flash-sale-api-go` (scrape thẳng `:8180`) phải UP và job `flash-sale-api` cũ đã gỡ: mục đợt 3 của [runbook lát 1](runbook-sp6-lat1.md).

## 3. Bước 1: `*` về Go

### 3.1 Thay hai binary: GHI DEV: chỉ làm khi chủ dự án đồng ý

Proxy **phải** thay trước khi đổi `*`: bản cũ từ chối `*` ở `go`, giữ nguyên bảng cũ và chỉ ghi một dòng lỗi. Khởi động lại proxy làm rớt WebSocket đang mở; client tự nối lại.

```bash
q "SELECT (SELECT count(*) FROM iam.permissions), (SELECT count(*) FROM iam.role_permissions), (SELECT count(*) FROM platform.feature_flags)"   # ghi lại
q "SELECT name, enabled, rollout_percentage, kill_switch, version FROM platform.feature_flags ORDER BY 1" > bin/logs/co.truoc-tat-nest

CU=$(go version -m bin/api | grep -oP 'vcs.revision=\K.{7}')
echo "bản đang chạy: $CU"                                                           # mong 7 ký tự; rỗng thì tự đặt CU
[ -n "$CU" ] && cp bin/api bin/api.$CU && cp bin/shadowproxy bin/shadowproxy.truoc-tat-nest && echo $CU > bin/logs/cu.truoc-tat-nest   # bản để lùi, và tên của nó
T=$(mktemp -d) && git clone -q . "$T/go" && ( cd "$T/go" && go build -o "$G/bin/api.moi" ./cmd/api && go build -o "$G/bin/shadowproxy.moi" ./cmd/shadowproxy )
go version -m bin/api.moi | grep vcs; go version -m bin/shadowproxy.moi | grep vcs  # đúng commit cần, modified=false
```

Đúng commit rồi mới chạy khối này. Thiếu một trong hai bản mới hay bản lùi thì nó không làm gì:

```bash
[ -f bin/api.moi ] && [ -f bin/shadowproxy.moi ] && [ -s bin/logs/cu.truoc-tat-nest ] && batgo && batproxy || echo "DỪNG: thiếu bản build, thiếu bản lùi, hay một bên không lên"
```

Từ bản này Go làm ba việc lúc boot như Nest: đồng bộ quyền, gieo cờ, tạo index `products`. Dev đã đủ cả ba nên chỉ mô tả cờ, `updated_at` của cờ và cache `perms:*` được ghi. Kiểm:

```bash
q "SELECT (SELECT count(*) FROM iam.permissions), (SELECT count(*) FROM iam.role_permissions), (SELECT count(*) FROM platform.feature_flags)"   # bằng số đã ghi
q "SELECT name, enabled, rollout_percentage, kill_switch, version FROM platform.feature_flags ORDER BY 1" | diff bin/logs/co.truoc-tat-nest - && echo "cờ không đổi"
grep '"level":"ERROR"' bin/logs/go-api.log | tail -3                            # không có dòng mới
```

### 3.2 Đổi rule: GHI DEV: chỉ làm khi chủ dự án đồng ý

Trong `routes.yaml`, rule cuối:

```yaml
- match: "*"
  mode: go
```

`go test ./internal/proxy ./cmd/api -short` chỉ xanh khi Go có đủ 143 route của Nest. Commit `cut(proxy): mọi thứ còn lại sang go (SP6 lát 4)`, push, chờ CI xanh, rồi:

```bash
git pull --ff-only && demnest > bin/logs/nest-dem.T0 && hup      # mong dòng log báo đã nạp bảng route
```

### 3.3 Kiểm sau

```bash
curl -s -o /dev/null -w '%{http_code}\n' $NEST/api/docs                                   # 200: Nest còn sống
curl -s -o /dev/null -w '%{http_code}\n' $PROXY/api/docs                                  # 404: qua proxy là Go trả (ID-071)
curl -s -w ' %{http_code}\n' $PROXY/khong-co                                              # 404, thân có "Cannot GET /khong-co"
curl -s -w ' %{http_code}\n' --path-as-is $PROXY//api/v1/products                         # 404
curl -s -o /dev/null -w '%{http_code}\n' -X OPTIONS -H "Origin: $FRONTEND_URL" -H 'Access-Control-Request-Method: POST' $PROXY/api/v1/cart   # 204
# chạy lần lượt: mỗi tài khoản chỉ giữ 5 phiên, chạy cùng lúc quá 5 lát thì lát đăng nhập trước bị đá và trượt 401
smoke 3c 30; smoke 3e 31; smoke 4b1 32; smoke 4b3 33; smoke 5l4 34      # năm dòng "n/n ca đạt", không dòng nào khác
for u in notifications notifications/unread-count me/notification-preferences; do curl -s -o /dev/null -w "$u %{http_code}\n" $PROXY/api/v1/$u; done   # 401 cả ba
SMOKE_XFF=10.150.7.35 MONG=go BASE=$PROXY node scripts/smoke-socket.mjs | tail -1      # mọi ca đạt
```

### 3.4 Chờ ít nhất 24 giờ

Dùng frontend như thường, qua proxy. Rồi đọc lại:

```bash
demnest | diff bin/logs/nest-dem.T0 - && echo "Nest không nhận request nào"
ss -tnH state established '( sport = :8100 )'                    # mong rỗng
```

- `diff` có dòng `route=…` tăng: còn ai đó gọi thẳng `:8100`, hay còn rule chưa cắt. Tìm ra rồi mới sang bước 2.
- `diff` lệch ở dòng giờ khởi động: Nest đã khởi động lại, bộ đếm về 0. Đọc lại mốc và chờ tiếp cho đủ 24 giờ.
- Bộ đếm chỉ thấy đường dưới `/api/v1`. `/socket.io` và `/api/docs` không được đếm, nên phải xem thêm `ss`: kết nối mở trên `:8100` là WebSocket cũ chưa rời đi.
- Smoke hay ma trận `RUN_CROSS_BACKEND=1` trỏ thẳng vào `:8100` cũng làm bộ đếm tăng. Đừng chạy chúng trong 24 giờ này.

### 3.5 Lùi: GHI DEV

Đổi `*` về `nest`, `hup`. Nest vẫn sống nên có hiệu lực ngay, không có dữ liệu phải dọn. Lùi binary: đổi `*` **trước**, rồi:

```bash
CU=$(cat bin/logs/cu.truoc-tat-nest) && cp bin/api.$CU bin/api.moi && batgo && cp bin/shadowproxy.truoc-tat-nest bin/shadowproxy.moi && batproxy
```

## 4. Bước 2: dừng Nest

### 4.1 Kiểm trước

Mục 2 và mục 3.4 đều đạt, rồi:

```bash
dembull                                                         # wait, active, paused, prioritized, delayed đều 0, trừ "flash-sale delayed" nói ở dưới. failed, completed khác 0 thì được
mqq | awk '$1 ~ /\.dlq$/ || $3 == 0'                            # ghi lại: các DLQ, và hàng đợi không ai đọc
q "SELECT status, count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' GROUP BY 1"
```

- Lúc này `mqq` đếm cả consumer của Nest, nên nó không chứng minh Go đang đọc hàng đợi nào. `kiemcat` ở mục 2 và mục 4.3 mới là chỗ kiểm việc đó.
- `notifications.email` còn việc chờ: email Nest nhận trước khi cắt lát 2 mà chưa gửi. Để Nest gửi nốt rồi mới dừng.
- `flash-sale delayed` khác 0: job hẹn giờ của chiến dịch Nest lên lịch trước 2026-12-26. Mọi chiến dịch đã kết thúc (mục 2 rỗng) thì bỏ được, vì Nest cũng chỉ bỏ qua chúng.

### 4.2 Dừng: GHI DEV: chỉ làm khi chủ dự án đồng ý

`flashsale-nest` là unit tạm: dừng là mất khai báo. Lệnh dựng lại là `batnest` ở mục 1. Giữ bản lùi trước:

```bash
CN=$(git -C $N log -1 --format=%h)                               # commit của dist đang chạy; ai đã pull repo Nest sau khi build thì tự đặt CN
[ -e bin/nest-dist.$CN ] || cp -a $N/dist bin/nest-dist.$CN
if diff -rq $N/dist bin/nest-dist.$CN && cp $N/.env bin/nest-env.truoc-tat-nest && echo $CN > bin/logs/cn.truoc-tat-nest; then
  echo "có bản lùi $CN"; systemctl --user stop flashsale-nest; date '+dừng %F %T'
  sed -i 's/^RUN_CROSS_BACKEND=1/RUN_CROSS_BACKEND=0/' .env      # ma trận xuyên backend cần Nest sống
else echo "DỪNG: chưa có bản lùi đúng, Nest vẫn chạy"; fi
```

### 4.3 Kiểm sau

```bash
ss -ltnH 'sport = :8100'                                         # rỗng
mqq | awk '$1 !~ /\.dlq$/ && $3 == 0'                            # rỗng: mọi hàng đợi, trừ DLQ, vẫn có người đọc (là Go)
curl -s $PROXY/api/v1/health/ready | head -c 300; echo           # "status":"ok"
smoke 3c 40; smoke 3e 41; smoke 4b1 42; smoke 4b3 43; smoke 5l4 44     # như mục 3.3
for u in notifications notifications/unread-count me/notification-preferences; do curl -s -o /dev/null -w "$u %{http_code}\n" $PROXY/api/v1/$u; done   # 401 cả ba
SMOKE_XFF=10.150.7.45 MONG=go BASE=$PROXY node scripts/smoke-socket.mjs | tail -1      # mọi ca đạt
```

`mqq` có một hàng đợi không ai đọc: tên worker tương ứng thiếu trong `GO_WORKERS_ON`. Lùi (mục 4.4) trước, tìm nguyên nhân sau.

Rồi dùng frontend một vòng (spec §8 mục 9). Việc này **ghi dev**, cần duyệt riêng: đăng nhập, mua một đơn thường, trả tiền MOCK, thấy thông báo tới ngay không tải lại trang, một chiến dịch flash sale, trang quản trị. Frontend trỏ vào proxy: `cd /home/ddevtk/code/flash-sale/frontend && NEXT_PUBLIC_API_URL=http://localhost:8010/api/v1 pnpm dev`.

Đọc lại sau 10 phút và sau một ngày:

```bash
grep '"level":"ERROR"' bin/logs/go-api.log | tail -5
grep -c 'connection refused' bin/logs/proxy.log                  # không tăng: proxy không còn gửi gì sang :8100
q "SELECT count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' AND created_at < (now() AT TIME ZONE 'utc') - interval '1 minute'"   # 0
mqq | grep '\.dlq'                                               # không tăng so với 4.1
```

Trong 7 ngày này, không chạy migration Prisma làm bản lùi hỏng (bỏ hay đổi tên cột). Buộc phải chạy thì coi như hết đường lùi về Nest.

Hai script còn mặc định gọi Nest. Từ đây chạy với địa chỉ của Go: `NEST_URL=http://localhost:8180 scripts/rebuild-product-view.sh`, `NEST=http://localhost:8180 node scripts/vong-chien-dich-5l2.mjs …`.

### 4.4 Lùi: GHI DEV

```bash
CN=$(cat bin/logs/cn.truoc-tat-nest) && test -f bin/nest-dist.$CN/main.js && {
  diff -rq $N/dist bin/nest-dist.$CN >/dev/null || { mv $N/dist $N/dist.thay-$(date +%s); cp -a bin/nest-dist.$CN $N/dist; }   # luôn chạy đúng bản đã dừng
  diff $N/.env bin/nest-env.truoc-tat-nest >/dev/null || echo "CHÚ Ý: .env của Nest đã đổi từ lúc dừng, xem lại trước khi chạy tiếp"
  batnest; }                                                     # chờ thấy "sẵn sàng" rồi mới đổi rule
```

Rồi đổi về `nest` những rule cần lùi, `hup`. Nest boot lại không ghi gì ngoài mô tả cờ, cache quyền và khoá `test`. `NEST_WORKERS_OFF` giữ nguyên thì không worker nào chạy đôi. Lùi cả worker thì theo runbook của lát đã cắt nó, tắt ở Go trước. Nest chạy lại rồi thì đặt lại `RUN_CROSS_BACKEND=1` trong `.env` của Go.

## 5. Bước 3: dọn, sau 7 ngày

Từ đây không còn lùi về Nest bằng một lệnh. Kiểm Nest đã dừng đủ 7 ngày: `ss -ltnH 'sport = :8100'` rỗng, và giờ dừng trong `cutover-log.md`.

### 5.1 Khoá Redis của Nest

Xem trước:

```bash
dembull                                                                                          # wait, active, paused, prioritized, delayed vẫn 0, trừ "flash-sale delayed" đã xét ở mục 4.1
rb --scan --pattern 'bull:*' | cut -d: -f1,2 | sort | uniq -c                                    # chỉ được có bốn tên trong HANGDOI
for h in $HANGDOI; do rb --scan --pattern "bull:$h:*"; done | sort -u > bin/logs/bull-se-xoa.txt; wc -l < bin/logs/bull-se-xoa.txt; head bin/logs/bull-se-xoa.txt
for j in $(rb ZRANGE bull:notifications.email:failed 0 4); do rb HGET "bull:notifications.email:$j" failedReason; done   # năm email hỏng cũ nhất, nếu có
rd GET test                                                                                      # connected: khoá thử kết nối của Nest
```

Có tên hàng đợi lạ, hay hàng nào còn việc chờ ngoài ngoại lệ trên, thì dừng. **GHI DEV: chỉ làm khi chủ dự án đồng ý:**

```bash
if [ -s bin/logs/bull-se-xoa.txt ] && ! grep -qvE '^bull:(flash-sale|reservation-expiry|mock-payment-confirm|notifications\.email):' bin/logs/bull-se-xoa.txt; then
  xargs -r -a bin/logs/bull-se-xoa.txt -n 200 docker exec ${REDIS_PASSWORD:+-e "REDISCLI_AUTH=$REDIS_PASSWORD"} flashsale_redis redis-cli -n 0 UNLINK
else echo "DỪNG: danh sách rỗng hay có khoá lạ, không xoá gì"; fi
[ "$(rd GET test)" = connected ] && rd DEL test
rb --scan --pattern 'bull:*' | wc -l                                                             # 0
```

Không lùi được. Các khoá này chỉ BullMQ của Nest đọc; Go không đọc khoá nào.

Hàng đợi RabbitMQ không phải dọn: Go dùng đúng các tên của Nest.

### 5.2 Bản lùi trên đĩa: GHI DEV

```bash
du -sh bin/nest-dist.* bin/nest-env.* bin/shadowproxy.truoc-tat-nest      # xem trước; giữ lại thứ gì thì bỏ khỏi lệnh dưới
rm -r bin/nest-dist.* bin/nest-env.* bin/shadowproxy.truoc-tat-nest
```

Giữ `$N/dist`: replay và probe offline chạy từ đó.

### 5.3 Code chỉ phục vụ so với Nest sống

Một commit riêng, xin duyệt riêng. Xem trước bằng `git rm -rn --dry-run <đường dẫn>`.

| Xoá | Vì sao xoá được |
|---|---|
| `spike/` | code thử của SP0, module riêng, không ai import; ADR-004 hẹn xoá sau SP6 |
| `test/shadow/report`, `test/shadow/trafficgen`, `scripts/trafficgen-data.sh`, `scripts/do-tai-listing.sh` | sinh và đếm traffic cho mode `shadow` |
| mode `shadow` của `internal/proxy` (mirror, differ) và `internal/platform/mirror` | cần hai backend sống. Kéo theo `SHADOW_MIRROR_SECRET` và các nhánh "đang mirror" trong module, nên là một task riêng |
| `cmd/api/auth_xuyen_backend_test.go`, `RUN_CROSS_BACKEND`, `test/shadow/kiemphien` | đăng nhập ở Nest sống, hay kiểm phiên hai bên dùng chung |
| `scripts/so-doc-4b2.sh`, `scripts/so-doc-5l1.sh` | so dữ liệu thật giữa `:8180` và `:8100` |

**Giữ:** `test/shadow/replaydiff`, `test/shadow/authdiff` và `scripts/probe/` (chạy Nest offline từ `dist`), `scripts/capture-golden.sh` (muốn chụp lại golden thì bật Nest tạm), `test/golden/`, hai sổ `ID-` và `NB-`.

## 6. Dựng hạ tầng mới không có Nest

`TestBootTrong_*` (`test/integration/boot_trong_test.go`) chạy binary thật trên DB chỉ có schema, Redis, RabbitMQ và Elasticsearch trống: đăng ký, đăng nhập, phân quyền, cờ, đăng bán rồi tìm kiếm đều được. Ba việc còn phải làm tay:

- **Quản trị viên đầu tiên:** `UPDATE iam.users SET role = 'ADMIN' WHERE email = '…'`, rồi đăng nhập lại. Nest cũng vậy.
- **Phân vùng `search_log`:** schema chỉ có tháng 05 và 06/2026, cron chỉ tạo tháng kế tiếp (NB-015). Tháng đầu tiên, từ khoá tìm kiếm không được ghi lại cho tới khi tạo phân vùng bằng tay. Tìm kiếm vẫn chạy.
- **Elasticsearch chết đúng lúc Go boot (NB-213):** log có `Failed to bootstrap product index`. Bật Elasticsearch rồi khởi động lại Go **trước** khi có ai sửa sản phẩm. Lỡ muộn thì `curl -s localhost:9200/_cat/indices/products?h=index` in ra `products`, tức một index tự sinh đang chiếm tên của alias. Gỡ, GHI DEV: `curl -XDELETE localhost:9200/products`, khởi động lại Go, rồi gọi `POST /api/v1/admin/search/reindex` với thân `{"fullBackfill":true}` bằng tài khoản quản trị. Thiếu thân đó thì reindex chỉ chép index cũ đang rỗng, và tìm kiếm trả rỗng thay vì rơi về Postgres.
- **Elasticsearch mới trên DB đã có sản phẩm:** Go chỉ tạo index rỗng. Cũng gọi reindex với `{"fullBackfill":true}` một lần.

## 7. Ghi lại

Mỗi bước một dòng ở `docs/cutover-log.md`: giờ, commit, kết quả kiểm sau. Bước 2 ghi rõ giờ dừng, vì bước 3 tính 7 ngày từ đó. Dừng xong, một commit docs:

- đóng NB-050 trong `docs/nest-bugs.md`;
- `.env.example`: `RUN_CROSS_BACKEND=0` và bỏ câu nói máy dev luôn có Nest ở `:8100`;
- `AGENTS.md`: đoạn đề xuất nằm trong sổ việc của lát 4.
