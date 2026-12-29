# Runbook cắt SP6 lát 1: phần lẻ (11 route)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt) (smoke trước HUP → commit rule → pull → HUP → smoke → theo dõi → ghi `cutover-log.md`). Ở đây chỉ ghi phần riêng của lát này. Proxy dev ở cổng **8010**. Lệnh nào ghi vào dev thì đánh dấu **GHI DEV**.

| Đợt | Route | Bằng chứng với Nest `7919b98` |
|---|---|---|
| 1 | `GET /health`, `/health/live`, `/health/ready` | golden của Nest cho sáu trạng thái, thân 200 khớp từng byte |
| 1 | `GET /shops/me` | 105 cặp, 0 diff |
| 1 | `GET /vouchers/my` | 130 cặp, 0 diff |
| 1 | `GET /admin/search/dlq/size` | 108 cặp, 0 diff |
| 2 | `POST /admin/search/dlq/replay` | 120 cặp, 0 diff, so cả hàng đợi và tin phát lại |
| 2 | `POST /admin/search/reindex` | 235 cặp, 0 diff, so cả alias, cấu hình index và tài liệu |
| 2 | `POST /admin/product-view/{id}/rebuild` | 195 cặp, 0 diff, so bảng |
| 2 | `POST /admin/product-view/_rebuild-all` | 290 cặp, 0 diff, so bảng |
| 3 | `GET /metrics` | ba rule cảnh báo chạy qua `promtool test rules` |

Đã diễn tập ngày 2026-12-30 trên stack tạm với Nest `7919b98`, Go và proxy thật: smoke 26/26 sau từng đợt và sau khi lùi hết.

## 1. Điều kiện

- Dev chạy đủ: Postgres, PgBouncer, RabbitMQ, Redis, Elasticsearch; Nest `7919b98`, Go api, proxy.
- Worker `search-sync` và `product-view` đang ở **Go**.
- CI của commit sẽ deploy xanh.

Mở `bash` (không phải zsh), dùng một shell cho cả runbook. Chỉ đọc:

```bash
cd /home/ddevtk/code/flash-sale-golang
. .superpowers/sdd/sp6-tong/ham.sh          # G, N, NODE, q, bat, batnest; mất file thì lấy ở mục 2 của runbook-sp5-lat2.md
set -a; . ./.env; set +a
ES=$ELASTICSEARCH_NODE; P=http://localhost:8010/api/v1
chimuc() { curl -s "$ES/_cat/aliases/products?h=alias,index"; curl -s "$ES/_cat/indices/products_v*?h=health,index,docs.count,store.size&s=index"; }

for w in search-sync product-view; do grep '^GO_WORKERS_ON=' .env | tr -d '\r' | tr '=,' '\n\n' | grep -x "$w"; done   # đủ hai tên
curl -s http://localhost:8100/api/v1/health/ready | cut -c1-60    # mong: "status":"ok"
chimuc                                                            # ghi lại: alias trỏ một index, health không red
df -h / | tail -1                                                 # nên dưới 85%: reindex cần thêm chỗ bằng một index nữa
docker exec flashsale_rabbitmq rabbitmqctl -q list_queues name messages | grep 'product-view.events.dlq'   # ghi lại
```

`/health/ready` của Nest không `ok` thì sửa hạ tầng trước: hai ca health của smoke cần 200.

## 2. Thay binary Go: GHI DEV

```bash
batgo() { [ -f bin/api.moi ] && mv bin/api.moi bin/api; bat flashsale-go 8180 "$G" "$G/bin/logs/go-api.log" "set -a; . ./.env; set +a; exec bin/api"; }

go version -m bin/api | grep vcs.revision                                          # đang chạy 474ea59…; khác thì đổi tên bản lùi dưới đây
cp -n bin/api bin/api.474ea59 && cp -n bin/logs/go-api.log bin/logs/go-api.474ea59.log   # -n: chạy lại khối này không đè bản lùi
rm -f bin/api.moi; X=$(mktemp -d) && git clone -q . "$X/go" && ( cd "$X/go" && go build -o "$G/bin/api.moi" ./cmd/api )
dung() { [ -f bin/api.moi ] && go version -m bin/api.moi | grep -q "vcs.revision=$(git rev-parse HEAD)" && go version -m bin/api.moi | grep -q 'vcs.modified=false'; }
dung && batgo || echo "DỪNG: build hỏng hay sai revision, dev vẫn chạy bản cũ"
```

Không biến env mới, không đổi `GO_WORKERS_ON`. Proxy không cần thay binary.

Kiểm ngay (chỉ đọc). Từ lúc này cảnh báo của công tắc flash sale hoạt động, chưa cần cắt route nào:

```bash
curl -s http://localhost:8180/api/v1/metrics | grep -E '^feature_flag_kill_switch_toggles_total|^feature_flag_eval_errors_total|^shutdown_phase_duration_seconds_count'
```

Mong: hai dòng cho mỗi công tắc trong DB, một dòng `source="pg"`, ba dòng `phase`. Tất cả bằng 0.

## 3. Smoke trước HUP

Lát `6l1`, 26 ca. ADMIN đăng nhập một lần, cho ca đếm DLQ, ca 400 của reindex, và ca `_rebuild-all` với `batchSize: 0` (không đụng sản phẩm nào). Không ca nào phát lại tin hay tạo index.

```bash
export SMOKE_EMAIL=user_049991@flashsale.com
SMOKE_XFF=10.150.4.17 BASE=http://localhost:8180 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 6l1
SMOKE_XFF=10.150.4.18 BASE=http://localhost:8100 scripts/smoke-sp3.sh 6l1
```

Cả hai phải `26/26`, thoát 0. Khác thì DỪNG.

## 4. Cắt: ba đợt

Mỗi đợt là một commit chỉ đổi `routes.yaml`; không test nào phải sửa (đã thử: `go test ./cmd/api ./internal/proxy -short` xanh sau từng đợt). Push, chờ CI xanh, `git pull --ff-only` trên dev, rồi HUP và smoke. Đừng dùng khối HUP của runbook 3c–3g: nó tìm cổng 8000 và đè biến `P`.

```bash
date +%T; kill -HUP "$(ss -ltnpH 'sport = :8010' | grep -oP 'pid=\K[0-9]+' | head -1)"; sleep 1
tail -1 bin/logs/proxy.log      # "đã nạp lại routes.yaml", giờ của dòng phải bằng hoặc sau giờ vừa in
set -o pipefail
SMOKE_XFF=10.150.5.17 BASE=http://localhost:8010 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 6l1 | tee /tmp/6l1.txt | tail -3
grep -c 'go=có' /tmp/6l1.txt    # đợt 1: 11, đợt 2: 25, đợt 3: 26
```

Đổi số cuối của `SMOKE_XFF` cho mỗi lần chạy.

### Đợt 1: các route đọc

Hai rule đã có thì đổi `mode`, giữ nguyên chỗ đứng:

```bash
sed -i -E '/match: "GET \/api\/v1\/(shops\/me|vouchers\/my)"$/{n;s/nest/go/}' routes.yaml
```

Bốn rule mới thêm **trước** `- match: "*"`:

```yaml
# SP6 lát 1 — phần lẻ (docs/runbook-sp6-lat1.md).
- match: "GET /api/v1/health"
  mode: go
- match: "GET /api/v1/health/live"
  mode: go
- match: "GET /api/v1/health/ready"
  mode: go
- match: "GET /api/v1/admin/search/dlq/size"
  mode: go
```

Commit `cut(sp6): health và các route đọc lẻ sang go`. Từ đây health qua proxy nói về Go api. Muốn xem sức khoẻ của Nest thì gọi thẳng `:8100`.

### Đợt 2: bốn route quản trị

```yaml
- match: "POST /api/v1/admin/search/dlq/replay"
  mode: go
- match: "POST /api/v1/admin/search/reindex"
  mode: go
- match: "POST /api/v1/admin/product-view/{id}/rebuild"
  mode: go
- match: "POST /api/v1/admin/product-view/_rebuild-all"
  mode: go
```

Commit `cut(sp6): quản trị tìm kiếm và product view sang go`. Rồi chạy mục 5.

### Đợt 3: `/metrics`

Cắt cuối. Sau đợt này, proxy chỉ còn cho thấy số đo của Go; số đo của Nest chỉ xem được ở `:8100`. Kiểm trước, chỉ đọc: target `flash-sale-api-go` (scrape thẳng `:8180`) đang UP trong Prometheus.

```yaml
- match: "GET /api/v1/metrics"
  mode: go
```

Commit `cut(sp6): metrics sang go`. Nếu job `flash-sale-api` của Prometheus đang scrape qua proxy thì từ đây nó đo trùng với `flash-sale-api-go`, mỗi cảnh báo kêu hai lần. Trên máy dev job đó trỏ cổng 8000, nơi không ai nghe, nên chỉ đang DOWN. Cả hai trường hợp: bỏ job đó trong `docker/observability/prometheus/prometheus.yml` của repo Nest. Bước tắt Nest cần đếm request của Nest thì đọc thẳng `http://localhost:8100/api/v1/metrics`.

## 5. Vòng thật của bốn route quản trị: GHI DEV

Khai một lần:

```bash
advao() {   # đăng nhập ADMIN; token ở trong biến, không in ra
  J=$(mktemp); T=$(printf '{"email":"%s","password":"%s"}' "${ADMIN_EMAIL:-admin@flashsale.com}" "${ADMIN_PASSWORD:-$SEED_USER_PASSWORD}" |
    curl -s -c "$J" -H 'Content-Type: application/json' --data-binary @- "$P/auth/login" | python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["accessToken"])')
  C=$(awk '$6 == "XSRF-TOKEN" {print $7}' "$J" | tail -1); [ -n "$T" ] && [ -n "$C" ] && echo "đã vào"
}
ad() { curl -s -w ' [%{http_code}, %{time_total}s]\n' -X "$1" "$P$2" -H "Authorization: Bearer $T" -H "X-XSRF-TOKEN: $C" -b "$J" -H 'Content-Type: application/json' ${3:+-d "$3"}; }
adra() { ad POST /auth/logout; rm -f "$J"; unset T C J; }
advao
```

1. **Dựng lại một sản phẩm.** Chỉ ghi dòng `product_view` của nó, không đụng Elasticsearch.

   ```bash
   SP=$(q "SELECT id FROM catalog.product_view WHERE deleted = 0 ORDER BY id LIMIT 1")
   q "SELECT md5(ROW(name, slug, status, min_price, max_price, total_stock, sku_count, shop_name)::text) FROM catalog.product_view WHERE id = '$SP'"
   ad POST /admin/product-view/$SP/rebuild      # 201, {"ok":true,"productId":…}
   # chạy lại câu md5: cùng kết quả, trừ khi view vốn đang lệch với bảng gốc
   q "SELECT viewed_at > (now() AT TIME ZONE 'utc') - interval '1 minute' FROM catalog.product_view WHERE id = '$SP'"   # t: đã ghi thật
   ```

   `_rebuild-all` không cần chạy thật: smoke đã đi qua nó. Nó dựng lần lượt từng sản phẩm trong một request, và chạy tới hết dù người gọi ngắt. Chưa đo thời gian với cả danh mục.

2. **Reindex.** Dùng `fullBackfill`: bản thường bỏ sót sản phẩm đổi giữa lúc chép (NB-190). **Một lượt một lúc:** Ctrl-C không dừng được lượt đang chạy, và hai lượt chồng nhau làm alias trỏ hai index, hỏng mọi lệnh ghi (NB-192). Muốn gọi lại thì đợi `_tasks` bên dưới trống và `chimuc` đứng yên.

   ```bash
   ad POST /admin/search/reindex '{"fullBackfill":true}'   # 201; "errors":0; "total" bằng số view chưa xoá
   sleep 2; chimuc                                         # alias có đúng MỘT dòng, là index mới
   curl -s "$ES/products/_count" | grep -o '"count":[0-9]*' # bằng "total"; đừng so docs.count, số đó đếm cả tài liệu con
   curl -s "$P/search?q=ao&limit=3" | grep -o '"degraded":[a-z]*'   # "degraded":false
   ```

   Đo trên stack tạm: 50.001 sản phẩm mất 12 giây, bản thường 6 giây.

   - Alias có hai dòng: hai lượt đã chồng nhau. Đợi cả hai xong rồi chạy lại một lượt `fullBackfill`.
   - `_count` lớn hơn `total`: có sản phẩm bị xoá giữa lúc chép (NB-190). Tìm id có trong index mà view đã xoá, rồi xoá đúng tài liệu đó.
   - 400 `already exists`: tên index tính theo phút, đợi sang phút sau.
   - 500: xem `chimuc` trước khi làm gì tiếp. Alias còn trỏ index cũ thì tìm kiếm không bị ảnh hưởng, chỉ có một index mới dở dang phải dọn. Alias đã sang index mới thì bản chép đã xong, chỉ bước nạp lại từ DB hỏng: chạy lại `fullBackfill` sang phút sau.
   - Chép quá 60 giây cũng ra 500, còn Elasticsearch vẫn chép tiếp: `curl -s "$ES/_tasks?actions=*reindex"`.

   **Dọn index thừa.** Mỗi lần reindex để lại index cũ. Giữ nó một ngày để lùi, rồi xoá đúng tên, không dùng `*`:

   ```bash
   curl -s "$ES/_cat/aliases/products?h=index"      # tên này KHÔNG được xoá
   curl -s -X DELETE "$ES/<tên index cũ>"
   ```

3. **Phát lại DLQ.** Chỉ chạy khi có tin; `0` thì bỏ qua.

   ```bash
   ad GET /admin/search/dlq/size
   ad POST /admin/search/dlq/replay                 # tối đa 100 tin một lần: {"replayed":…,"failed":…}
   ```

   `{"replayed":0,"failed":100}` nghĩa là tin đầu hàng không phải JSON và đang chặn các tin sau (NB-188). Xem tin đó ở giao diện RabbitMQ và quyết định bỏ hay giữ; chạy lại không giúp gì.

Xong thì `adra`.

## 6. Kiểm sau, chỉ đọc

Sau mỗi đợt, và một ngày sau đợt cuối:

```bash
for r in health health/live health/ready; do curl -s -o /dev/null -w "$r %{http_code}\n" $P/$r; done             # 200 cả ba
curl -s http://localhost:8180/api/v1/metrics | grep '^http_requests_total' | grep 'status_code="5' | grep -E 'health|shops/me|vouchers/my|admin/(search|product-view)|metrics'   # rỗng
grep '"level":"ERROR"' bin/logs/go-api.log | tail -5
chimuc
docker exec flashsale_rabbitmq rabbitmqctl -q list_queues name messages | grep '\.dlq'                           # không tăng
```

Xong thì ghi từng route vào `docs/cutover-log.md`.

## 7. Lùi: GHI DEV

Route nào cũng lùi riêng được, lúc nào cũng được: hai backend dùng chung DB, Elasticsearch và RabbitMQ, không có dữ liệu phải dọn. Đổi rule về `mode: nest`, rồi `kill -HUP` proxy.

- **`/shops/me` và `/vouchers/my`: đổi `mode`, không xoá rule.** Xoá đi thì `GET /shops/{id}` và `GET /vouchers/{code}` nhận mất hai path này.
- Các rule khác đổi `mode` hay xoá đều được.
- Một request reindex hay dựng lại đang chạy vẫn chạy tới hết ở backend đã nhận nó.
- **Lùi alias tìm kiếm** về index cũ, một lệnh, không cần lùi route:

  ```bash
  curl -s -X POST "$ES/_aliases" -H 'Content-Type: application/json' -d '{"actions":[{"remove":{"index":"<index mới>","alias":"products"}},{"add":{"index":"<index cũ>","alias":"products"}}]}'
  ```

  Index cũ thiếu những thay đổi từ lúc reindex, nên chỉ dùng khi index mới hỏng.
- **Lùi binary** (`cp bin/api.474ea59 bin/api.moi && batgo`): đổi năm rule `admin/…` về `nest` trước, bản cũ không có năm route đó nên trả 404. Sáu route còn lại có sẵn trong bản cũ. Bản cũ cũng không có ba metric cảnh báo.

## 8. Khác Nest đã biết

- ID-008, ID-018: Redis hay Elasticsearch sập thì Go báo lỗi sau vài giây, Nest có thể treo tới hơn 40 giây. Cùng mã và cùng thân.
- ID-052: metric của công tắc có sẵn từ 0, nên lần bật tắt đầu tiên đã làm cảnh báo kêu.
- ID-053: mất kết nối RabbitMQ thì phát lại DLQ trả 500 ngay, không treo.
- ID-054: `/shops/ME`, `/vouchers/MY` viết hoa không còn là route của người đang đăng nhập.
- ID-055: `/metrics` của Go không có các số đo riêng của Node. Không cảnh báo nào dùng chúng.
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-187 đến NB-192.
