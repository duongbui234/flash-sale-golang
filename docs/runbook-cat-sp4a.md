# Runbook cắt worker SP4a trên dev

Dành cho người vận hành dev (chủ dự án). Claude không đụng dev: mọi bước dưới đây do người có quyền trên dev làm (spec SP4 §7.3). Mỗi bước có lệnh chạy được; lệnh chỉ đọc trừ chỗ đánh dấu **GHI DEV — chỉ làm khi chủ dự án đồng ý**.

Cắt một worker nghĩa là chuyển việc chạy ngầm đó từ Nest sang Go: bật tên worker trong `GO_WORKERS_ON` của Go, rồi tắt nó bên Nest bằng `NEST_WORKERS_OFF`. Không đổi `routes.yaml`, không HUP proxy. Spec: [`docs/superpowers/specs/2026-12-20-sp4-trading-design.md`](superpowers/specs/2026-12-20-sp4-trading-design.md) §7, §8 và mục 12 "Ghi chú sau plan".

Đường dẫn trên dev (như runbook 3c–3g):

- Go: `/home/ddevtk/code/flash-sale-golang`. Go api nghe `:8180`.
- Nest: `/home/ddevtk/code/flash-sale`. Nest nghe `:8100`.
- Container: `flashsale_postgres`, `flashsale_redis`, `flashsale_rabbitmq` (management `:15672`), `flashsale_minio`.

Đường dẫn khác thì sửa trong lệnh.

> **Cảnh báo — không chạy bộ test RabbitMQ thật trên máy dev.** `test/integration/rabbitmq_sp4a_test.go` (và `scripts/probe/p-chup-topology.sh`) xoá **mọi** queue, exchange và connection của vhost `/`. Chúng chỉ chạy khi có `RABBITMQ_TEST_XOA_SACH=1` (thiếu thì test Skip, script dừng) **và** `RABBITMQ_URL`/`RABBITMQ_MGMT_URL` trỏ loopback. Broker dev nghe đúng `localhost:5672`/`:15672`, nên rào loopback không cứu được: **không bao giờ đặt `RABBITMQ_TEST_XOA_SACH` trên máy dev.** Chỉ CI hoặc broker thử riêng.

## 1. Cổng đã đạt

Mỗi worker qua cổng replay mức handler (Nest `475ac71` thật so với Go, spec §6.4) và bộ test RabbitMQ thật (spec §6.3). Thứ tự bảng là thứ tự cắt (§3).

| # | Worker | Loại | Commit Go | Cặp replay | Biến thể | Diff |
|---|---|---|---|---:|---:|---:|
| 1 | `search-popular` | cron `0 2 * * *` giờ VN | `d2bf254` | 45 | 9 | 0 |
| 2 | `idempotency-cleanup` | cron mỗi giờ, khoá advisory | `32b7bef`, `129cb1b` | 30 | 6 | 0 |
| 3 | `outbox-cleanup` | cron mỗi giờ, khoá advisory | `eb03875`, `2b01eb0` | 30 | 6 | 0 |
| 4 | `search-log-partition` | cron `0 1 1 * *` giờ VN | `d2bf254` | 80 | 16 | 0 |
| 5 | `review-aggregation` | 4 consumer | `da7c68f` | 355 | 71 | 0 |
| 6 | `product-view` | 9 consumer | `066f98a` | 545 | 109 | 0 |
| 7 | `search-sync` | 1 consumer | `3cddf7d`, `143443c` | 160 + 30 (hạn ES) | 32 + 6 | 0 |
| 8 | `search-category-moved` | 1 consumer | `3cddf7d`, `143443c` | 155 | 31 | 0 |
| 9 | `outbox-publisher` | nhịp mỗi giây | `eb03875`, `2b01eb0`, `cb3ad06` (env breaker), `8b1c7b5` (bỏ qua nhịp khi broker chặn, ID-042; replay chạy lại sau commit này) | 104 | 13 | 0 |
| 10 | `file-gc` | cron mỗi giờ, khoá Redis | `d2bf254` | 60 | 12 | 0 |

- Bộ test RabbitMQ thật (`e3da3e5`, sửa `d2b4d16`): topology Go khớp fixture chụp từ Nest `475ac71`, khai lại theo tham số Nest không `PRECONDITION_FAILED`, lỗi vào DLQ, gửi lại bị `processed_events` chặn, prefetch 10, đăng ký lại, broker cắt/treo/chặn giữa nhịp publisher, tắt máy chờ message đang xử lý. Xanh 3 lần liên tiếp ở local (RabbitMQ 3.12.1, 18 PASS mỗi lần) và trên CI master `d2b4d16` (image ghim `rabbitmq:3.13.7-management-alpine`). Sửa sau review cuối thêm ca broker mất definitions (`TestTopology_MatDinhNghia_PhucHoi`: publisher và consumer khai lại topology sau khi nối lại); cả bộ xanh 2 lần liên tiếp ở local.
- Hồi quy cờ Nest: `TestReplayWorker` chạy với dist build từ code của commit cờ (`b6ed003`; lần amend cuối chỉ đổi `backend/.env.example`), cờ `NEST_WORKERS_OFF` rỗng: 11/11 dòng 0 diff. Với danh sách rỗng, commit cờ không đổi hành vi.
- Chạy lại cổng replay ở máy làm việc (không phải máy dev): `NEST_BACKEND=<backend Nest đã build> RUN_REPLAYDIFF=1 go test ./cmd/api/ -run TestReplayWorker -count=1 -timeout 50m -v`.

## 2. Chuẩn bị một lần trên dev

**P0. Hàm tiện dùng.** Mọi lệnh ở các mục sau giả định đã chạy khối này trong cùng shell. `q` mở giao dịch chỉ đọc như runbook 3c–3g. `mqq` in số message và consumer của từng queue; consumer của Go có tag `go-<worker>-<queue>`, consumer không có tiền tố đó là của Nest.

```bash
cd /home/ddevtk/code/flash-sale-golang && set -a; . ./.env; set +a
q()  { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
r()  { docker exec flashsale_redis redis-cli ${REDIS_PASSWORD:+-a "$REDIS_PASSWORD" --no-auth-warning} -n "${REDIS_DB:-0}" "$@"; }
mqget() { curl -s -u "$RABBITMQ_USER:$RABBITMQ_PASS" "http://localhost:15672/api/$1"; }
mqq() {
  for x in "$@"; do
    mqget "queues/%2F/$x" | python3 -c '
import json, sys
q = sys.argv[1]
try:
    d = json.load(sys.stdin)
except ValueError:
    print(q, "LOI: management API khong tra JSON"); sys.exit()
if "name" not in d:
    print(q, "KHONG CO QUEUE:", d.get("reason", d)); sys.exit()
tags = [c.get("consumer_tag", "") for c in d.get("consumer_details", [])]
go = sum(1 for t in tags if t.startswith("go-"))
rd = d.get("message_stats", {}).get("redeliver_details", {}).get("rate", 0)
print("%s messages=%s ready=%s unacked=%s consumers=%s go=%d nest=%d redeliver/s=%s" % (
    q, d.get("messages"), d.get("messages_ready"), d.get("messages_unacknowledged"),
    d.get("consumers"), go, len(tags) - go, rd))' "$x"
  done
}
mqalarm() { mqget nodes | python3 -c 'import json, sys
for n in json.load(sys.stdin): print(n["name"], "mem_alarm=%s disk_free_alarm=%s" % (n.get("mem_alarm"), n.get("disk_free_alarm")))'; }
PG=$(ss -ltnpH 'sport = :8180' | grep -oP 'pid=\K[0-9]+' | head -1)   # Go api
PN=$(ss -ltnpH 'sport = :8100' | grep -oP 'pid=\K[0-9]+' | head -1)   # Nest
envcua() { tr '\0' '\n' < "/proc/$1/environ" | sed -n "s/^$2=//p" | tail -1; }

# Queue của từng worker (tên lấy từ code Go, trùng Nest 475ac71)
Q_REVIEW="review.aggregation.created.q review.aggregation.edited.q review.aggregation.removed.q review.aggregation.status.q"
Q_PV="product-view.product-created.q product-view.product-updated.q product-view.product-deleted.q product-view.inventory-changed.q product-view.rating-aggregated.q product-view.flash-item-added.q product-view.flash-item-removed.q product-view.flash-campaign-activated.q product-view.flash-campaign-ended.q"
DLQ_ALL="review.events.dlq product.events.dlq inventory.events.dlq flash_sale.events.dlq search.sync.product.dlq product-view.events.dlq orders.dlq"   # orders.dlq có từ SP5 lát 2 (ID-048)
TEN_HOP="outbox-publisher outbox-cleanup idempotency-cleanup review-aggregation product-view search-sync search-category-moved search-log-partition search-popular file-gc"
kiemten() { for t in $(echo "$1" | tr ',' ' '); do case " $TEN_HOP " in *" $t "*) ;; *) echo "TEN LA: $t";; esac; done; }
```

Nest và Go chạy trong container thì đọc env bằng `docker exec <container> env` thay cho `envcua`. Câu SQL có `NOW() - interval` (file-gc, outbox) so với cột `timestamp` ghi bằng giờ UTC của app (NB-019): chỉ đúng khi TimeZone của phiên psql là UTC; kiểm bằng `q "SHOW TimeZone"`, khác UTC thì thêm `-c TimeZone=UTC` vào `PGOPTIONS` của `q`.

**P1. Binary Go api phải từ master `cb3ad06` trở về sau** (commit code cuối của SP4a: có mọi worker, R1 và đọc `RESILIENCE_RABBITMQ_PUBLISH_*`; binary cũ hơn vẫn chạy nhưng lặng lẽ dùng 2000/30 dù P4 báo khớp). Xem binary đang chạy, build lại nếu cũ, theo P1 của `docs/runbook-cat-3c-3g.md`:

```bash
go version -m "$(readlink -f /proc/$PG/exe)" | grep -E 'vcs.revision|vcs.modified'
git -C /home/ddevtk/code/flash-sale-golang merge-base --is-ancestor cb3ad06 <revision ở trên> && echo "đủ mới"
```

**P1b. Bỏ qua nhịp khi broker chặn connection (ID-042) cần binary Go api từ master `8b1c7b5` trở về sau.** Binary cũ hơn vẫn chạy đúng nhưng khác khi broker bật alarm (mục 5.9): từ `b9f97e0` tới trước `8b1c7b5` mỗi event bị chặn hỏng ngay và đi nhánh retry (alarm dài ⇒ `FAILED`, breaker có thể mở); cũ hơn `b9f97e0` (vd `b177f97` lúc cắt `outbox-publisher`) mỗi publish bị chặn treo 2 s và giữ goroutine, channel id tới khi bỏ alarm. Kiểm như P1, thay `cb3ad06` bằng `8b1c7b5`:

```bash
REV=$(go version -m "$(readlink -f /proc/$PG/exe)" | sed -n 's/.*vcs\.revision=//p')
git -C /home/ddevtk/code/flash-sale-golang merge-base --is-ancestor 8b1c7b5 "$REV" && echo "có bỏ qua nhịp"
```

**P2. Nest trên dev phải có commit cờ `b6ed003`** (repo `duongbui234/flash-sale`, master; cha trực tiếp là oracle `475ac71`). Không có commit này thì Nest không hiểu `NEST_WORKERS_OFF` và **không tắt được worker nào**: cắt bên Go lúc đó là hai backend cùng chạy mãi.

```bash
cd /home/ddevtk/code/flash-sale && git merge-base --is-ancestor b6ed003 HEAD && echo "có b6ed003"
git diff --stat b6ed003 -- backend/src/modules/{outbox,idempotency,review,product-view,search,messaging} backend/src/core/storage backend/src/common backend/src/config backend/src/resilience backend/package.json pnpm-lock.yaml pnpm-workspace.yaml patches
grep -l NEST_WORKERS_OFF backend/dist/common/workers-off.js   # Nest chạy từ dist: dist phải build sau khi pull
```

Đạt khi có dòng `có b6ed003`, `diff --stat` rỗng và `grep` in tên file. Thiếu thì pull, build lại Nest, khởi động lại **lúc dev rảnh** (route còn ở mode `nest` gián đoạn một nhịp khởi động), rồi kiểm lại. `diff --stat` khác rỗng thì DỪNG: chạy lại cổng replay với dist Nest của dev trước khi cắt.

Nest chạy bằng image container thì lưu ý: từ 2026-12-20, build image Nest (`backend/Dockerfile` chạy `pnpm audit --prod --audit-level=high`) đang **bị chặn** bởi cảnh báo mới của `cross-spawn`, `socket.io`/`engine.io`, `ws` (lockfile không đổi, CI `475ac71` còn xanh). Build `dist` trên host không bị ảnh hưởng. Lần nâng dependency để qua `audit` sẽ đổi `pnpm-lock.yaml` nên kiểm drift ở trên sẽ báo: phải chạy lại cổng replay trước khi cắt.

**P3. Chỗ đặt hai cờ.**

- Go đọc env của tiến trình (không tự đọc file `.env`): sửa `GO_WORKERS_ON` trong `.env` của checkout Go rồi chạy lại Go api theo đúng cách vẫn chạy (`set -a; . ./.env; set +a`). Đổi cờ phải khởi động lại Go api.
- Nest đọc `NEST_WORKERS_OFF` **lúc import module** (trước ConfigModule): chỉ đặt trong env của tiến trình (compose/k8s/systemd) hoặc trong `backend/.env`, **không bao giờ** trong `backend/.env.<NODE_ENV>`. Đặt ở `.env.<NODE_ENV>` thì Joi vẫn kiểm (thấy cấu hình đã gộp) nhưng cờ không có tác dụng: Nest vẫn chạy worker trong khi tưởng đã tắt. Kiểm:

  ```bash
  grep -nE '^\s*(export\s+)?NEST_WORKERS_OFF=' /home/ddevtk/code/flash-sale/backend/.env.* 2>/dev/null | grep -v '\.env\.example'   # phải rỗng
  ```

- Tên lạ ở bất kỳ bên nào ⇒ bên đó **không khởi động**, kéo theo mọi route của nó. Luôn chạy `kiemten "<giá trị mới>"` trước khi khởi động lại; không in gì mới được restart.
- Hai tên biến khác nhau nên dùng chung một file `.env` không giẫm nhau.

**P4. Hạ tầng Go đủ cho worker.**

- RabbitMQ: Go api nối broker lúc boot (đã có từ SP0). Có worker MQ thì Go khai topology (exchange, DLX, DLQ) lúc khởi động; broker từ chối khai ⇒ Go không boot. Sau mỗi lần nối lại, Go khai lại như Golevelup chạy lại `setupInitChannel` trên channel mới: publisher khai lại mỗi lần mở channel confirm, consumer khai lại trước khi đăng ký lại. Broker khởi động lại mất definitions (không giữ volume) thì cả hai bên tự dựng lại topology; chỉ queue của consumer đang tắt ở cả hai bên là không có lại. Phiên bản broker: `mqget overview | python3 -c 'import json,sys; print(json.load(sys.stdin)["rabbitmq_version"])'` (CI thử 3.13.7, local 3.12.1). Không có alarm: `mqalarm` phải in `mem_alarm=False disk_free_alarm=False`.
- TZ và `MINIO_*` của Go giống Nest: chạy lệnh P3 của `docs/runbook-cat-3c-3g.md` (in độ dài và `khop`/`LECH`, không in giá trị). Hai cron search dùng `Asia/Ho_Chi_Minh` nhúng trong binary nên không phụ thuộc TZ, nhưng `MINIO_*` phải `khop` trước khi cắt `file-gc` (thiếu `MINIO_ENDPOINT`/`MINIO_BUCKET` thì Go từ chối boot khi bật `file-gc`).
- ES: `ELASTICSEARCH_NODE`, `ELASTICSEARCH_REQUEST_TIMEOUT_MS`, `ELASTICSEARCH_MAX_RETRIES`, `RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS` của Go giống Nest trước khi cắt `search-sync` và `search-category-moved` (cùng cách so `khop`/`LECH` như trên, thay danh sách biến).
- Breaker `rabbitmq-publish`: Go đọc `RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS` (≥ 100, mặc định 2000) và `RESILIENCE_RABBITMQ_PUBLISH_ERROR_THR_PCT` (1..100, mặc định 30) như Nest; giá trị sai thì Go không boot, như Joi của Nest. Hai biến của Go giống Nest trước khi cắt `outbox-publisher` (cùng cách so `khop`/`LECH` như trên; cả hai bên đều vắng cũng là `khop`).
- `NODE_ENV` của Go giống Nest (cùng cách so `khop`/`LECH` như trên). Hạn của mọi transaction worker (tx dispatch của consumer, tx của cron ghi Postgres, tx riêng `applyRatingUpdate`/`applyStockUpdate` của `product-view`) lấy từ `pg.HanTxTheoEnv(cfg.Env)`: đúng chữ `production` ⇒ chờ kết nối 2 s, tổng 5 s (mặc định Prisma, như `PrismaService` của Nest khi `NODE_ENV=production`); giá trị khác ⇒ 10 s và 5 phút. Go thiếu biến thì `cfg.Env` là `development`, nên Go có thể chạy hạn 10 s/5 phút trong khi Nest chạy 2 s/5 s mà mọi so sánh khác vẫn `khop`. Cổng replay đo với `production` (hai bên cùng hạn). Lệch thì dưới tải DB một bên hết hạn tx (consumer Nack sang DLQ, nhịp cron rollback) trong khi bên kia vẫn xong, hoặc ngược lại một bên giữ khoá dòng lâu hơn hẳn: hành vi khác đúng lúc khó chẩn đoán nhất.
- Postgres: Go đi qua PgBouncer `POOL_MODE: transaction` (`DATABASE_URL`). Khoá advisory của hai cron dọn là khoá **theo transaction** và DDL partition chạy trong một transaction, nên chế độ transaction dùng được. Đổi PgBouncer sang `statement` pooling là làm hỏng cả hai.

**P5. Tắt máy Go phải được đủ thời gian.** Go tắt 3 pha: 2 s ngừng nhận việc, tối đa 20 s chờ việc đang chạy, 5 s đóng tài nguyên (tổng tối đa khoảng 27 s). Trong pha 2, một message của `search-sync`/`search-category-moved` đang gọi ES có thể kéo dài khoảng **6 s** (backoff khi ES từ chối kết nối: 1–2 s rồi 2–4 s, như transport 8.11.0 của Nest), cộng tới khoảng **0,9 s** ngủ của RetryService không huỷ được (như `setTimeout` của Nest). Trình quản lý tiến trình phải cho Go ít nhất **30 s** trước SIGKILL (`docker stop -t 30`, `TimeoutStopSec=30`; mặc định của `docker stop` chỉ 10 s). Bị giết sớm thì message chưa ack quay lại queue và lô outbox đang publish rollback rồi được phát lại; consumer khử trùng bằng `processed_events` nên an toàn, chỉ tốn xử lý lại.

**P6. Ghi mốc ban đầu** trước lần cắt đầu tiên, để so về sau:

```bash
date -u +%FT%TZ
mqq $DLQ_ALL
q "SELECT status, count(*) FROM platform.outbox_events GROUP BY status ORDER BY 1"
q "SELECT consumer, count(*), max(processed_at) FROM platform.processed_events WHERE processed_at > NOW() - interval '1 day' GROUP BY consumer ORDER BY 1"
```

DLQ dùng chung với consumer Nest chưa port (cùng DLX), nên theo dõi **độ tăng** so với mốc, không đòi bằng 0.

## 3. Thứ tự cắt và ràng buộc

Thứ tự (spec §7.2, ít rủi ro trước): `search-popular` → `idempotency-cleanup` → `outbox-cleanup` → `search-log-partition` → `review-aggregation` → `product-view` → `search-sync` → `search-category-moved` → `outbox-publisher` → `file-gc`.

- Mỗi lần cắt **một** worker, quan sát đủ một chu kỳ (mục 4 bước 4) rồi mới sang worker kế.
- `search-category-moved` chỉ cắt sau R1 (Go phát `category.moved` khi move category): **đã xong** ở master `058b0dd`, `8950fdd`, có trong binary ≥ `cb3ad06` (P1).
- `outbox-publisher`: Go bỏ qua nhịp khi broker chặn connection (NotifyBlocked, ID-042) từ master `8b1c7b5`; binary Go trên dev phải có commit đó (P1b). Binary cũ hơn thì làm theo phần binary cũ của mục 5.9 (theo dõi alarm như lúc cắt ngày 2026-12-21; event `FAILED` vì alarm đưa về tay).
- `file-gc` cắt cuối, chỉ khi chủ dự án cho Go **xoá thật** trên MinIO dev (luật dừng 7). Không chặn SP4b.
- QĐ4-9: chín worker còn lại (mọi worker trừ `file-gc`) phải chạy bằng Go **trước** route tiền đầu tiên của SP4b.

## 4. Quy trình mỗi lần cắt

Thay `<w>` bằng tên worker. Giá trị cờ là danh sách tích luỹ: lần cắt thứ n có n tên.

1. **Kiểm trước.** P1–P5 đạt. Mục của worker ở mục 5 có bước "kiểm trước" riêng thì làm. Ghi mốc của worker (lệnh "quan sát" ở mục 5) kèm `date -u`.

2. **Bật Go trước.** Thêm `<w>` vào `GO_WORKERS_ON` trong `.env` của Go, `kiemten`, khởi động lại Go api (P1 của runbook 3c–3g; route ở mode `go` gián đoạn vài giây). Log Go phải có `worker chạy ngầm đã bật` với `"worker":"<w>"`, và không có lỗi boot `worker chưa được port sang Go`, `khai topology rabbitmq`, `khởi động worker`:

   ```bash
   envcua "$(ss -ltnpH 'sport = :8180' | grep -oP 'pid=\K[0-9]+' | head -1)" GO_WORKERS_ON
   ```

   Quãng chạy chồng (cả hai bên cùng chạy `<w>`) an toàn: consumer khử trùng qua `processed_events` bằng **cùng** chuỗi `consumer` với Nest (`review.aggregation`, `product-view`, `search-sync-product`, `search-category-moved`); hai cron dọn dùng chung khoá `hashtext('outbox-cleanup-cron')`/`hashtext('idempotency-cleanup-cron')`; `file-gc` chung khoá Redis `cron:file-garbage-collector`; publisher chia dòng bằng `FOR UPDATE SKIP LOCKED`; hai cron search không khoá: `search-popular` ghi đè bằng `SET` nên chạy trùng vô hại; `search-log-partition` thì **không** an toàn khi hai bên chạy cùng lúc (hai `CREATE TABLE IF NOT EXISTS … PARTITION OF` đồng thời có thể cùng qua bước kiểm "chưa có" và bên sau lỗi), nhưng nhịp của nó chỉ chạy 01:00 giờ VN ngày 1 mỗi tháng, nên chạy chồng an toàn trừ quanh nhịp đó (không cắt quanh tối ngày cuối tháng giờ VN, mục 5.4). Với consumer: queue có `go=1 nest=1` (`mqq`).

   **Luôn Go trước, Nest sau.** Tắt một consumer bên Nest thì Nest thôi khai queue của consumer đó; Go phải đang khai queue y hệt (tham số đã so với fixture topology của Nest ở bộ test RabbitMQ thật). Làm ngược lại thì có quãng không ai consume, và nếu queue chưa có thì message publish vào exchange bị bỏ.

3. **Tắt Nest sau.** Thêm `<w>` vào `NEST_WORKERS_OFF` (P3: env tiến trình hoặc `backend/.env`), `kiemten`, khởi động lại Nest. **Báo trước:** mọi route còn ở mode `nest` gián đoạn một nhịp khởi động của Nest (spec §7.1, rủi ro S6). Kiểm Nest đã nhận cờ:

   ```bash
   PN=$(ss -ltnpH 'sport = :8100' | grep -oP 'pid=\K[0-9]+' | head -1)
   envcua "$PN" NEST_WORKERS_OFF; grep -n '^NEST_WORKERS_OFF=' /home/ddevtk/code/flash-sale/backend/.env
   ```

   Giá trị hiệu lực: nếu `NEST_WORKERS_OFF` có trong env của tiến trình (`tr '\0' '\n' < /proc/$PN/environ | grep '^NEST_WORKERS_OFF='` in một dòng, kể cả rỗng) thì là giá trị đó, vì dotenv không ghi đè biến đã có; không có thì là dòng trong `backend/.env`. Giá trị hiệu lực phải chứa `<w>`. Consumer: `mqq` phải ra `go=1 nest=0` trên mọi queue của worker. Cron và publisher bên Nest không log gì khi bị tắt (`return` ở dòng đầu nhịp): kiểm bằng việc log của worker chỉ còn xuất hiện bên Go (mục 5).

4. **Quan sát ít nhất một chu kỳ đầy đủ** của worker bằng lệnh ở mục 5: độ dài queue và DLQ, số outbox `PENDING`/`FAILED`, `processed_events` theo consumer, log lỗi hai bên. Sau đó vài giờ không có lỗi lạ:

   ```bash
   curl -s http://localhost:8180/api/v1/metrics | grep -E '^go_goroutines|^cb_state|^search_popular_refresh_errors_total|^search_sync_events_total'
   ```

   Log Go: không có `"level":"ERROR"` mới của worker; với consumer thêm `inbox: consumer handler failed`, `inbox: ack/nack failed`, `inbox: consumer re-subscribe failed`. Readiness `/health/ready` 503 là chuyện cũ (runbook 3c–3g), không do lần cắt.

5. **Ghi một dòng vào `docs/cutover-log.md`, mục "Worker SP4a":** ngày, worker, commit Go (revision của binary ở P1), chiều `nest → go`, quan sát (giờ bật Go, giờ tắt Nest, số liệu trước/sau của mục 5, `go=1 nest=0` với consumer). Commit lên master.

**Rollback** một worker: bỏ `<w>` khỏi `NEST_WORKERS_OFF`, khởi động lại Nest (Nest khai lại queue và consume tiếp; quãng chồng an toàn như bước 2); rồi bỏ `<w>` khỏi `GO_WORKERS_ON`, khởi động lại Go. Thêm dòng `go → nest` kèm lý do vào bảng. Dữ liệu Go đã ghi **không** bị hoàn tác; Nest đọc tiếp được vì cùng bảng, cùng dạng cột (replay so cả trạng thái DB sau mỗi bước). Gấp mà Go đang làm hỏng dữ liệu thì bỏ tên khỏi `GO_WORKERS_ON` và khởi động lại Go **trước**: quãng không ai chạy worker ngắn hơn quãng sai dữ liệu (message nằm lại trong queue, cron chạy bù ở nhịp sau).

## 5. Từng worker

### 5.1. `search-popular` (cron 02:00 giờ VN = 19:00Z)

Ghi `search:popular:v1:top20` (JSON top 20 truy vấn 7 ngày, `EX 3600`); `GET /search/popular` của Go đọc đúng key này và tự làm mới khi trượt (không phụ thuộc worker). Bên Nest, commit cờ tách `@Cron` sang `refreshPopularTick`, nên tắt worker không đổi hành vi route.

Quan sát (sau 02:00 giờ VN kế tiếp):

```bash
r TTL search:popular:v1:top20; r GET search:popular:v1:top20 | head -c 300; echo
```

Ngay sau 02:00 giờ VN TTL gần 3600. Log Go có `Refreshed <n> popular searches` lúc 02:00:00 giờ VN; log Nest không còn dòng đó vào đúng phút ấy (dòng cùng chữ lúc khác là route làm mới khi trượt cache). Lỗi: log `search.popular.refresh_failed` và metric `search_popular_refresh_errors_total`.

### 5.2. `idempotency-cleanup` (cron phút 0 mỗi giờ)

Xoá `platform.idempotency_keys` có `expires_at < NOW()` dưới khoá advisory `hashtext('idempotency-cleanup-cron')`.

```bash
q "SELECT count(*) FROM platform.idempotency_keys WHERE expires_at < NOW()"
```

Sau phút 0 của giờ kế: về 0 (hay chỉ còn key vừa hết hạn sau phút 0). Log Go `Idempotency cleanup: deleted <n> expired rows` khi n > 0; lỗi `Idempotency cleanup failed`.

### 5.3. `outbox-cleanup` (cron phút 0 mỗi giờ)

Xoá outbox `PUBLISHED` có `published_at` quá 7 ngày, dưới khoá advisory `hashtext('outbox-cleanup-cron')`.

```bash
q "SELECT count(*) FROM platform.outbox_events WHERE status = 'PUBLISHED' AND published_at < NOW() - interval '7 days'"
```

Sau phút 0 của giờ kế: về 0. Log Go `Outbox cleanup: deleted <n> rows older than 7 days` khi n > 0; lỗi `Outbox cleanup failed`.

### 5.4. `search-log-partition` (cron 01:00 giờ VN ngày 1 mỗi tháng)

Port nguyên NB-015: tháng đích tính theo **tháng UTC** của lúc chạy, cộng một. Nhịp 01:00 giờ VN ngày 1 = 18:00Z ngày cuối tháng trước, nên tháng UTC lúc chạy là tháng vừa hết và nhịp tạo partition của **chính tháng vừa bắt đầu**, chỉ khoảng 6 giờ trước khi cần (00:00Z = 07:00 giờ VN ngày 1). Nhịp tháng trước đã tạo partition của tháng trước, không phải tháng này: lỡ một nhịp là cả tháng không có partition (ghi `search_log` lỗi). Sau đó nhịp `DROP` partition hết hạn quá 90 ngày qua `pg_inherits`.

- Không cắt worker này, và không khởi động lại Go hay Nest, quanh nhịp: tối ngày cuối tháng giờ VN.
- Kiểm `pg_inherits` (lệnh dưới) **ngay sau 01:00 giờ VN ngày 1 và trước 07:00**: còn thiếu partition tháng mới thì còn kịp tạo tay trong cửa sổ 6 giờ này.
- Ngoài nhịp, dựa vào cổng offline (80 cặp, có biến thể đổi tháng ở biên múi giờ).

```bash
q "SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent JOIN pg_namespace n ON n.oid = p.relnamespace WHERE n.nspname = 'search' AND p.relname = 'search_log' ORDER BY 1"
```

Trước và sau nhịp ngày 1: danh sách khác nhau đúng như cổng offline dự đoán (partition tháng hiện tại có, partition hết hạn quá 90 ngày mất). Log Go `Ensured partition search_log_YYYY_MM [...)` và `Dropped old partition <tên>`; lỗi `search-log-partition: nhịp lỗi`. Thiếu partition của tháng đang ghi thì `INSERT search_log` của `GET /search` lỗi (warn `Failed to write search_log`, nuốt) ở **cả hai** backend, vì đây là lỗi NB-015 port nguyên.

Khác Nest về **hình** câu (không về kết quả): Go chạy DDL qua `set_config(…, true)` rồi khối `DO` dựng `CREATE TABLE IF NOT EXISTS`/`DROP TABLE IF EXISTS` bằng `format('%I … %L')`, trong một transaction (mục 12 spec). Hệ quả vận hành:

- Audit bằng `log_statement = ddl` **không** thấy DDL của Go (khối `DO` không thuộc lớp DDL); chỉ `log_statement = all` thấy. Nest (`$executeRawUnsafe`) thì thấy ở mức `ddl`.
- Cần transaction: PgBouncer `transaction` pooling dùng được, `statement` pooling thì không (P4).

### 5.5. `review-aggregation` (4 consumer)

Queue `$Q_REVIEW` (DLX `review.events.dlx` → DLQ `review.events.dlq`), chuỗi consumer `review.aggregation`. Gộp điểm vào `catalog.products`, ghi `rating.aggregated` vào outbox.

```bash
mqq $Q_REVIEW review.events.dlq
q "SELECT count(*), max(processed_at) FROM platform.processed_events WHERE consumer = 'review.aggregation' AND processed_at > NOW() - interval '1 hour'"
```

Đạt: mỗi queue `go=1 nest=0`, `ready` không dồn lên, DLQ không tăng so với mốc, `processed_events` của `review.aggregation` tăng khi có review mới (tạo, sửa, xoá, đổi trạng thái review trên dev là cách tạo một chu kỳ). NB-108 port nguyên: payload sai kiểu có thể ghi `avg_rating` `NaN` như Nest.

### 5.6. `product-view` (9 consumer)

Queue `$Q_PV`, DLX theo exchange nguồn: `product.events.dlx` (3 queue product), `inventory.events.dlx`, `review.events.dlx` (`rating-aggregated`), `flash_sale.events.dlx` (4 queue flash). Chuỗi consumer `product-view`. Dựng lại `catalog.product_view`, ghi `product-view.updated` vào outbox (đầu vào của `search-sync`).

```bash
mqq $Q_PV product.events.dlq inventory.events.dlq review.events.dlq flash_sale.events.dlq
q "SELECT count(*), max(processed_at) FROM platform.processed_events WHERE consumer = 'product-view' AND processed_at > NOW() - interval '1 hour'"
q "SELECT count(*) FROM platform.outbox_events WHERE event_type = 'product-view.updated' AND created_at > NOW() - interval '1 hour'"
```

Đạt: 9 queue `go=1 nest=0`, `ready` không dồn, DLQ không tăng so với mốc, sửa một sản phẩm trên dev thì `processed_events` và outbox `product-view.updated` cùng tăng. NB-109 port nguyên: message campaign có một sản phẩm lỗi SQL thì được Ack mà không ghi gì (log `inbox: COMMIT resulted in ROLLBACK …`).

### 5.7. `search-sync` (1 consumer)

Queue `search.sync.product-view` (DLX `product-view.events.dlx` → DLQ `product-view.events.dlq`), chuỗi consumer `search-sync-product`. Đưa view vào ES (PUT hay DELETE trên alias `products`) qua breaker `es-bulk-index`. Kiểm trước: biến ES của P4 `khop`.

```bash
mqq search.sync.product-view product-view.events.dlq
q "SELECT count(*), max(processed_at) FROM platform.processed_events WHERE consumer = 'search-sync-product' AND processed_at > NOW() - interval '1 hour'"
```

Đạt: `go=1 nest=0`, DLQ không tăng, sửa một sản phẩm thì tài liệu ES của nó đổi (đọc qua `GET /api/v1/search` hay Kibana). ES lỗi: message Nack sang DLQ sau vòng thử lại như Nest (NB-112). Tắt máy có thể lâu thêm tới khoảng 7 s (P5). Metric (cùng tên, nhãn như Nest): `search_sync_events_total{event_type="upsert",status="ok"|"error"}` tăng mỗi message được xử lý (message trùng không tăng; chỉ có chuỗi từ lần tăng đầu), `cb_state{name="es-bulk-index"}` cho breaker dùng chung với `search-category-moved`. `status="error"` tăng đều thì xem DLQ và log `search.sync.failed`.

### 5.8. `search-category-moved` (1 consumer)

Queue `search.sync.category-moved` (DLX `search.events.dlx` → DLQ `search.sync.product.dlq`), chuỗi consumer `search-category-moved`. Mỗi message reindex một lô 200 view của cây danh mục; còn lô thì ghi `category.moved` kế tiếp (aggregate `SearchSync`) vào outbox trong cùng tx. Kiểm trước: R1 có trong binary (P1), biến ES `khop`.

```bash
mqq search.sync.category-moved search.sync.product.dlq
q "SELECT count(*), max(processed_at) FROM platform.processed_events WHERE consumer = 'search-category-moved' AND processed_at > NOW() - interval '1 day'"
q "SELECT status, count(*) FROM platform.outbox_events WHERE event_type = 'category.moved' AND created_at > NOW() - interval '1 day' GROUP BY status"
```

Chu kỳ chỉ có khi có người move category (`PATCH /api/v1/categories/{id}/move`, đã ở mode `go`). Không có thì dựa vào cổng offline và quan sát lần move đầu. NB-111 port nguyên: `categoryId` rỗng reindex lô 200 view đầu của cả catalog.

### 5.9. `outbox-publisher` (nhịp mỗi giây)

Chọn `PENDING` đến hạn `FOR UPDATE SKIP LOCKED LIMIT 100`, publish qua channel confirm với breaker `rabbitmq-publish` (timeout 2 s mặc định theo `RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS`, 3 lần thử), đánh dấu `PUBLISHED` một câu cho cả lô; thất bại thì `retry_count + 1`, `next_retry_at = NOW() + n² giây`, tới `max_retries` thì `FAILED`.

**Khi broker bật memory/disk alarm (`connection.blocked`): bỏ qua nhịp (ID-042).** Cần binary Go api từ `8b1c7b5` trở về sau (P1b). Binary cũ hơn:

- Từ `b9f97e0` tới trước `8b1c7b5`: mỗi event tới hạn hỏng ngay (`AMQP publish failed for event … mq: broker chặn connection …`), đi nhánh retry; alarm dài hơn khoảng 30 s đưa event sang `FAILED` (đưa về tay như dưới), breaker có thể mở.
- Cũ hơn `b9f97e0` (vd `b177f97`, binary lúc cắt): mỗi publish bị chặn treo 2 s, giữ 2 goroutine và 1 channel id tới khi bỏ alarm; khoảng 68 phút alarm thì hết `channel_max` 2047 trên connection dùng chung với consumer. Theo dõi như lúc cắt: `go_goroutines` tăng đều hay alarm quá 30 phút thì khởi động lại Go api sau khi bỏ alarm.

Với binary đủ mới, trong lúc alarm người vận hành thấy:

- `mqalarm` ra `mem_alarm=True` hay `disk_free_alarm=True`.
- Log Go: warn `mq: connection blocked by broker` kèm `"reason":"low on memory"` (hay `low on disk space`) khi connection của Go bị chặn (broker báo ngay khi alarm bật cho connection đã từng publish; connection chưa publish lần nào thì ở lượt publish đầu tiên). Ngay sau đó, **một lần** cho cả đợt: warn `Outbox publish paused: broker blocked the AMQP connection (connection.blocked) — skipping ticks, events stay PENDING until unblocked`. Trong lúc bị chặn không có `Outbox tick`, `AMQP publish failed`, `retry_attempt`.
- Outbox: số `PENDING` đến hạn tăng dần (event mới tạo trong lúc alarm), `retry_count` không đổi, không có `FAILED` mới vì alarm.
- Metric: `cb_calls_total{name="rabbitmq-publish"}` đứng yên (nhịp bỏ qua không gọi breaker; nhiều nhất +1 `outcome="fail"` cho lượt đang chờ đúng lúc bị chặn), `cb_state{name="rabbitmq-publish"}` ở 0. Khác Nest: Nest tăng `outcome="timeout"` mỗi event bị chặn; khi Go giữ publisher, nhận biết alarm bằng `mqalarm` và hai dòng log trên, không bằng metric breaker.
- `go_goroutines` không tăng theo nhịp: chỉ lượt đang chờ đúng lúc bị chặn giữ ≤ 2 goroutine tới khi bỏ alarm; Go không mở channel nào trong lúc bị chặn. Không có lý do khởi động lại.

```bash
mqalarm
curl -s http://localhost:8180/api/v1/metrics | grep -E '^go_goroutines|^cb_state\{name="rabbitmq-publish"|^cb_calls_total\{name="rabbitmq-publish"'
q "SELECT status, retry_count, count(*) FROM platform.outbox_events WHERE status <> 'PUBLISHED' GROUP BY 1, 2 ORDER BY 1, 2"
```

Bỏ alarm: info `mq: connection unblocked by broker`, nhịp kế info `Outbox publish resumed: broker unblocked the AMQP connection` rồi `Outbox tick: published=<n> failed=0 duration=<ms>ms`. Event đang chờ được publish ngay (tối đa 100 mỗi nhịp), không sửa dòng, không khởi động lại. Một event có thể tới consumer hai lần: lượt đang chờ đúng lúc bị chặn được Go bỏ (dòng outbox ở nguyên `PENDING`) nhưng frame đã gửi vẫn có thể được broker nhận khi bỏ alarm, rồi Go publish lại; vô hại vì consumer khử trùng bằng `processed_events` (cùng `x-event-id` = id outbox).

Event `FAILED` (sau `max_retries` lần hỏng: broker nack, mất kết nối kéo dài, hay alarm khi binary còn ở `b9f97e0` … trước `8b1c7b5`) phải đưa về `PENDING` bằng tay. Alarm với binary đủ mới không tạo `FAILED`. Đây là **GHI DEV — chỉ làm khi chủ dự án đồng ý**, sau khi nguyên nhân đã hết (`mqalarm` `False/False`, Go connected) và xem từng dòng:

```bash
q "SELECT id, event_type, aggregate_type, aggregate_id, retry_count, created_at FROM platform.outbox_events WHERE status = 'FAILED' AND last_error = 'AMQP publish returned false' ORDER BY id"
```

```sql
UPDATE platform.outbox_events SET status = 'PENDING', retry_count = 0, next_retry_at = NULL
WHERE status = 'FAILED' AND last_error = 'AMQP publish returned false' AND id IN (<id đã xem>);
```

Event đưa về có thể đã tới consumer (frame được confirm muộn sau khi dòng đã đi nhánh retry); publish lại vô hại vì consumer khử trùng bằng `processed_events`.

Mạng tới broker **treo** (không có `connection.blocked`, `mqalarm` `False/False`) thì vẫn như cũ: mỗi publish chờ trọn breaker timeout 2 s rồi đi nhánh retry, giữ 2 goroutine tới khi đường thông. Phân biệt bằng `mqalarm` và việc có hay không dòng `mq: connection blocked by broker` / `Outbox publish paused`.

Quan sát:

```bash
q "SELECT status, count(*) FROM platform.outbox_events GROUP BY status ORDER BY 1"
q "SELECT count(*), min(created_at) FROM platform.outbox_events WHERE status = 'PENDING' AND (next_retry_at IS NULL OR next_retry_at <= NOW()) AND created_at < NOW() - interval '1 minute'"
q "SELECT id, event_type, retry_count, last_error FROM platform.outbox_events WHERE status = 'FAILED' ORDER BY id DESC LIMIT 5"
mqalarm
```

Đạt: `PENDING` đến hạn cũ hơn 1 phút ở 0 (publisher theo kịp), `FAILED` không tăng so với mốc, consumer đầu kia vẫn nhận (queue của mục 5.5–5.8 không có `ready` dồn). Log Go có `Outbox tick: published=<n> failed=<m> duration=<ms>ms` khi có việc; sau khi tắt Nest, log Nest không còn dòng `Outbox tick` nào. Lỗi: `Outbox publish tick failed`, `AMQP publish failed for event …`, `retry_attempt` (tên `rabbitmq-publish`). Metric: `cb_state{name="rabbitmq-publish"}` (0 đóng, 1 nửa mở, 2 mở; cảnh báo `CircuitBreakerOpen` của Nest xét `cb_state == 2`), `cb_calls_total{name="rabbitmq-publish",outcome=…}`, `cb_state_transitions_total{name="rabbitmq-publish",…}`, cùng tên, nhãn như Nest. Sau khi tắt Nest chỉ Go còn phát chuỗi này.

Cửa sổ phát lại giữ nguyên như Nest: tiến trình chết giữa publish và commit thì cả lô (tối đa 100 event) được phát lại ở nhịp sau; consumer khử trùng nên an toàn. Ghi đè breaker bằng `RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS`/`_ERROR_THR_PCT` có tác dụng ở bên nào đang giữ publisher: sau khi cắt, đổi chúng ở env của Go (giữ hai bên giống nhau để rollback không đổi hành vi, P4).

### 5.10. `file-gc` (cron phút 0 mỗi giờ) — GHI DEV — chỉ làm khi chủ dự án đồng ý

Mỗi giờ, dưới khoá Redis `SET cron:file-garbage-collector 1 EX 600 NX`, ba lượt (mỗi lượt tối đa 200 dòng): `PENDING` quá 1 giờ, `FAILED` quá 24 giờ, `COMPLETED` có `ref_count <= 0` quá 24 giờ; xoá object MinIO rồi dòng `platform.file_objects` (reference xoá theo CASCADE). Đây là **xoá thật** trên MinIO dev do Go làm (luật dừng 7): chỉ bật khi chủ dự án đồng ý.

Kiểm trước: `MINIO_*` `khop` (P4); và host MinIO phân giải được từ máy chạy Go, vì NB-113 port nguyên: lỗi DNS `ENOTFOUND` bị coi là "đã xoá" ⇒ xoá dòng `file_objects` trong khi blob còn nguyên (blob mồ côi vĩnh viễn):

```bash
getent hosts "$MINIO_ENDPOINT" || echo "KHONG PHAN GIAI DUOC — DUNG"
```

Quan sát:

```bash
q "SELECT 'pending' AS luot, count(*) FROM platform.file_objects WHERE status = 'PENDING' AND created_at < NOW() - interval '1 hour'
   UNION ALL SELECT 'failed', count(*) FROM platform.file_objects WHERE status = 'FAILED' AND created_at < NOW() - interval '24 hours'
   UNION ALL SELECT 'orphan', count(*) FROM platform.file_objects WHERE status = 'COMPLETED' AND ref_count <= 0 AND created_at < NOW() - interval '24 hours'"
r TTL cron:file-garbage-collector
```

Sau phút 0 của giờ kế: ba số về 0 (hay giảm 200 mỗi lượt nếu tồn đọng lớn); khoá Redis không còn sau nhịp (`TTL` ra `-2`; còn TTL dương lâu sau nhịp là nhịp chết giữa chừng, khoá tự hết sau 600 s). Log Go `GC sweep done — pending:<a> failed:<b> orphan:<c> minioFailures:<d>`; `minioFailures` > 0 kèm warn `MinIO removeObject failed for …` thì xem MinIO trước nhịp sau.

## 6. Sau khi cắt đủ

Việc theo sau còn treo: kiểm nhất quán cờ Nest trong `main.ts` (sau `NestFactory.create`, so tập đã cache của `workers-off.ts` với `ConfigService.get('NEST_WORKERS_OFF')`, khác thì dừng boot) để chặn trường hợp đặt cờ ở `.env.<NODE_ENV>`. Chưa làm; P3 đang thay bằng lệnh kiểm tay.


- Chín worker trừ `file-gc` chạy bằng Go: điều kiện trước route tiền đầu tiên của SP4b (QĐ4-9).
- Việc còn treo của SP4a: đưa binary Go api trên dev lên `8b1c7b5` trở về sau (P1b, bỏ qua nhịp khi broker chặn; publisher đã cắt từ 2026-12-21 với binary chưa có, mục 5.9) rồi thử một event thật end to end (mục 7); đo lại ID-018 (thử lại `/search`, suggest khi ES chậm dưới transport 8.11.0 / undici 6.29.1).

## 7. Thử một event thật end to end

Lúc cắt (mục 4 bước 4) các worker chỉ được quan sát trên traffic nền; chưa có event nào được tạo ra có chủ đích để đi hết chuỗi Go. Mục này cho **một** event đi hết chuỗi, từng chặng có lệnh kiểm và kết quả mong đợi:

`PATCH /api/v1/products/{id}` (Go) → outbox `ProductWrite`/`product.updated` → `outbox-publisher` → exchange `product.events` → queue `product-view.product-updated.q` → consumer `product-view` → `catalog.product_view` và outbox `ProductView`/`product-view.updated` (cùng giao dịch) → `outbox-publisher` → exchange `product-view.events` → queue `search.sync.product-view` → consumer `search-sync-product` → tài liệu ES trong alias `products` → `GET /api/v1/search`.

Việc ghi có chủ đích chỉ có **một**: đổi tên một sản phẩm (thêm một mốc vào cuối tên) rồi đổi lại. Hai lần `PATCH` đó, và bước build lại, khởi động lại Go api ở 7.1 nếu binary cũ, là **GHI DEV — chỉ làm khi chủ dự án đồng ý**. Vài lệnh khác cũng ghi, như tác dụng phụ, không đổi dữ liệu nghiệp vụ: đăng nhập ADMIN (audit `user.login.success`; Redis `session:<sid>`, `refresh_token:<sid>`, `user_sessions:<id>`), đăng xuất (audit `user.logout`; xoá phiên Redis, đặt `blocklist:sid:<sid>` tới hết hạn access token), `GET /api/v1/search` (dòng `search.search_log`, cache kết quả 60 s `search:v2:result:<hash>`). Mọi lệnh còn lại chỉ đọc: SQL qua `q` (giao dịch read-only), RabbitMQ qua `mqget`/`mqq` (GET của management API, không lấy message nào ra khỏi queue), ES qua `GET _doc`. Không dùng `POST …/get` của management API (lấy message ra, kể cả chế độ requeue).

Tác dụng phụ: `catalog.products.updated_at` của sản phẩm tiến lên (không đổi lại được), hai lượt chuỗi (sửa, sửa lại) để lại 2 dòng outbox `product.updated`, 2 dòng `product-view.updated`, 4 dòng `processed_events`; cộng các ghi phụ của login/logout và `/search` nói trên.

### 7.1. Trước khi thử, theo thứ tự

1. **Binary Go api từ `8b1c7b5` trở về sau** (P1, P1b). Cũ hơn thì build lại từ master và khởi động lại Go api — **GHI DEV — chỉ làm khi chủ dự án đồng ý** (thay tiến trình đang phục vụ mọi route mode `go` và mọi worker Go; route gián đoạn vài giây; P1 của runbook 3c–3g), chạy lại khối P0 để `PG` trỏ tiến trình mới, rồi kiểm lại P1b.
2. **Đủ 10 worker bên Go, cả 10 tắt bên Nest** (P3; giá trị hiệu lực của `NEST_WORKERS_OFF` như mục 4 bước 3), broker không alarm, hai queue của chuỗi chỉ có consumer Go:

   ```bash
   GWO=$(envcua "$PG" GO_WORKERS_ON); kiemten "$GWO"
   if tr '\0' '\n' < "/proc/$PN/environ" | grep -q '^NEST_WORKERS_OFF='; then NWO=$(envcua "$PN" NEST_WORKERS_OFF)
   else NWO=$(sed -n 's/^NEST_WORKERS_OFF=//p' /home/ddevtk/code/flash-sale/backend/.env | tail -1); fi
   for t in $TEN_HOP; do
     case ",$(printf %s "$GWO" | tr -d '[:space:]')," in *",$t,"*) ;; *) echo "GO CHUA BAT: $t" ;; esac
     case ",$(printf %s "$NWO" | tr -d "[:space:]\"'")," in *",$t,"*) ;; *) echo "NEST CHUA TAT: $t" ;; esac
   done
   mqalarm
   mqq product-view.product-updated.q search.sync.product-view
   ```

   Đạt: `kiemten` và vòng `for` không in gì, `mqalarm` ra `False/False`, hai queue `go=1 nest=0 ready=0 unacked=0`. Thiếu tên nào thì làm mục 4 cho worker đó trước, không thử.
3. **Hàm đếm và mốc.** `mqdem` in số đếm cộng dồn của queue, `mqdemx` của exchange (chỉ đọc `message_stats`, không lấy message). Management API gom số liệu mỗi 5 s nên số đếm trễ tới khoảng 5–10 s.

   ```bash
   mqdem() { for x in "$@"; do mqget "queues/%2F/$x" | python3 -c '
   import json, sys
   d = json.load(sys.stdin)
   if "name" not in d: sys.exit(print(sys.argv[1], "KHONG CO QUEUE:", d.get("reason", d)))
   s = d.get("message_stats", {})
   print(sys.argv[1], "publish=%s deliver_get=%s ack=%s redeliver=%s messages=%s" % (s.get("publish", 0),
         s.get("deliver_get", 0), s.get("ack", 0), s.get("redeliver", 0), d.get("messages")))' "$x"; done; }
   mqdemx() { for x in "$@"; do mqget "exchanges/%2F/$x" | python3 -c '
   import json, sys
   d = json.load(sys.stdin)
   if "name" not in d: sys.exit(print(sys.argv[1], "KHONG CO EXCHANGE:", d.get("reason", d)))
   s = d.get("message_stats", {})
   print(sys.argv[1], "publish_in=%s publish_out=%s" % (s.get("publish_in", 0), s.get("publish_out", 0)))' "$x"; done; }
   date -u +%FT%TZ
   mqq $DLQ_ALL
   mqdem product-view.product-updated.q search.sync.product-view
   mqdemx product.events product-view.events
   ```

### 7.2. Chọn sản phẩm (chỉ đọc)

Một sản phẩm đang bán, chưa xoá, đã có view, tên không có ký tự mà bộ lọc HTML của `name` (`@SanitizePlain`) đổi (`<`, `>`, `&`, `"`) và không có khoảng trắng đầu/cuối (bị trim): nhờ vậy đổi lại đúng tên gốc từng byte.

```bash
q "SELECT p.id, p.name FROM catalog.products p JOIN catalog.product_view v ON v.id = p.id
   WHERE p.deleted = 0 AND p.status = 1 AND v.deleted = 0 AND p.name !~ '[<>&\"]|^\\s|\\s\$'
   ORDER BY p.created_at LIMIT 5"
PID_SP=<id chọn ở trên>
TEN_GOC=$(q "SELECT name FROM catalog.products WHERE id = '$PID_SP'"); printf '%s\n' "$TEN_GOC"
MOC=sp4athu$(date -u +%m%d%H%M)
curl -s "$ELASTICSEARCH_NODE/products/_doc/$PID_SP" | python3 -c 'import json, sys; d = json.load(sys.stdin); s = d.get("_source", {}); print(d.get("found"), d.get("_index"), s.get("name"), s.get("status"), s.get("isDeleted"))'
```

ES phải ra `True <index> <tên gốc> ACTIVE False` (sản phẩm đã có trong ES). **Không** gọi `GET /search?q=$MOC` trước khi sửa: kết quả tìm được cache 60 s theo bộ tham số (`search:v2:result:<hash>`), gọi sớm thì kết quả rỗng bị giữ 60 s.

### 7.3. Đăng nhập ADMIN và sửa tên — GHI DEV — chỉ làm khi chủ dự án đồng ý

Route đi qua proxy `:8000` (`PATCH /api/v1/products/{id}` và `GET /api/v1/search` đều mode `go` trong `routes.yaml`). Guard của route: JWT, CSRF, đăng nhập gần đây, quyền `product:update`, chủ sở hữu (ADMIN bỏ qua bước chủ sở hữu). Thân chỉ có `name` (`UpdateProductDto`: `name`, `description`, `categoryId` đều tuỳ chọn), không đổi `slug`. Mật khẩu đi qua file tạm, không lên dòng lệnh, không in.

```bash
BASE=http://localhost:8000; XFF=10.150.7.1
TMP=$(mktemp -d); chmod 700 "$TMP"; JAR="$TMP/jar"
python3 -c 'import json, os, sys; json.dump({"email": os.environ.get("SEED_ADMIN_EMAIL") or "admin@flashsale.com",
  "password": os.environ.get("SEED_USER_PASSWORD") or os.environ["SMOKE_USER_PASSWORD"]}, open(sys.argv[1], "w"))' "$TMP/login.json"
curl -s -o "$TMP/login.out" -w 'login %{http_code}\n' -X POST "$BASE/api/v1/auth/login" -H 'Content-Type: application/json' \
  -H "X-Forwarded-For: $XFF" -c "$JAR" --data-binary @"$TMP/login.json"; rm -f "$TMP/login.json"
TOKEN=$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["data"]["accessToken"])' "$TMP/login.out"); rm -f "$TMP/login.out"
CSRF=$(awk '$6 == "XSRF-TOKEN" {print $7}' "$JAR" | tail -1)
suaten() {  # $1 = tên mới; in status, id, tên và updatedAt trả về
  python3 -c 'import json, sys; json.dump({"name": sys.argv[1]}, open(sys.argv[2], "w"), ensure_ascii=False)' "$1" "$TMP/sua.json"
  date -u +%FT%TZ
  curl -s -o "$TMP/sua.out" -w 'patch %{http_code}\n' -X PATCH "$BASE/api/v1/products/$PID_SP" \
    -H "Authorization: Bearer $TOKEN" -H "X-XSRF-TOKEN: $CSRF" -b "$JAR" -H "X-Forwarded-For: $XFF" \
    -H "X-Correlation-ID: thu-e2e-$MOC-$2" -H 'Content-Type: application/json' --data-binary @"$TMP/sua.json"
  python3 -c 'import json, sys; d = json.load(open(sys.argv[1])); x = d.get("data") or {}; print(x.get("id"), x.get("name"), x.get("updatedAt"), d.get("message"))' "$TMP/sua.out"
}
suaten "$TEN_GOC $MOC" sua
```

Đạt: `login 201`, `patch 200`, dòng sau in `<PID_SP> <tên gốc> sp4athu… <updatedAt>`. `login` khác 201 thì dừng (sai mật khẩu: login giới hạn 5 lần mỗi phút mỗi IP; đổi `XFF` nếu cần thử lại). `patch` 401/403 thì in `message` để biết guard nào chặn; không sửa gì đã xảy ra.

### 7.4. Kiểm từng chặng (chỉ đọc)

Cả chuỗi thường xong trong **dưới 10 s** (hai nhịp publisher mỗi giây và hai consumer). Chạy lần lượt; chặng nào chưa đạt sau **30 s** thì xem 7.6.

1. **Outbox `product.updated`** (ghi cùng giao dịch với `PATCH`):

   ```bash
   E1=$(q "SELECT max(id) FROM platform.outbox_events WHERE aggregate_type = 'ProductWrite' AND aggregate_id = '$PID_SP' AND event_type = 'product.updated'")
   q "SELECT id, status, retry_count, created_at, published_at, COALESCE(last_error, '') FROM platform.outbox_events WHERE id = $E1"
   ```

   Đạt: `created_at` khớp giờ `PATCH` (giờ UTC của app), `status` `PUBLISHED` với `published_at` sau `created_at` khoảng 1–2 s, `retry_count` 0, `last_error` rỗng. Exchange đích là `product.events` (`ProductWrite` ⇒ `product.events`, routing key = `event_type`).
2. **RabbitMQ, chặng 1** (sau 10 s cho số đếm kịp gom):

   ```bash
   mqdemx product.events; mqdem product-view.product-updated.q; mqq product-view.product-updated.q product.events.dlq
   ```

   Đạt: so với mốc 7.1, `publish_in` của `product.events` và `publish`, `deliver_get`, `ack` của queue mỗi số tăng ít nhất 1 (traffic khác của dev có thể cộng thêm), `redeliver` không tăng; queue `ready=0 unacked=0`; `product.events.dlq` bằng mốc.
3. **`processed_events` của event 1**: chỉ consumer `product-view` nghe `product.updated` (khoá khử trùng `event_id` = header `x-event-id` = id outbox).

   ```bash
   q "SELECT consumer, processed_at FROM platform.processed_events WHERE event_id = '$E1' ORDER BY consumer"
   ```

   Đạt: đúng một dòng `product-view|<processed_at>`, `processed_at` sau `published_at` của E1 khoảng dưới 1 s.
4. **`catalog.product_view`** (dựng lại trong cùng giao dịch dispatch với dòng `processed_events`):

   ```bash
   q "SELECT v.name, v.updated_at = p.updated_at AS khop_updated_at, v.viewed_at, v.deleted FROM catalog.product_view v JOIN catalog.products p ON p.id = v.id WHERE v.id = '$PID_SP'"
   ```

   Đạt: `name` là tên mới, `khop_updated_at` `t` (view chép `updated_at` của sản phẩm), `viewed_at` xấp xỉ `processed_at` ở bước 3, `deleted` 0.
5. **Outbox `product-view.updated`** (consumer `product-view` ghi):

   ```bash
   E2=$(q "SELECT min(id) FROM platform.outbox_events WHERE aggregate_type = 'ProductView' AND aggregate_id = '$PID_SP' AND event_type = 'product-view.updated' AND id > $E1")
   q "SELECT id, status, retry_count, created_at, published_at, COALESCE(last_error, '') FROM platform.outbox_events WHERE id = $E2"
   ```

   Đạt: có dòng (`E2` không rỗng), `created_at` xấp xỉ `processed_at` bước 3, `PUBLISHED` sau 1–2 s, `retry_count` 0. Exchange đích `product-view.events`.
6. **RabbitMQ, chặng 2**:

   ```bash
   mqdemx product-view.events; mqdem search.sync.product-view; mqq search.sync.product-view product-view.events.dlq
   ```

   Đạt như bước 2: số đếm tăng ít nhất 1, `ready=0 unacked=0`, `product-view.events.dlq` bằng mốc.
7. **`processed_events` của event 2**:

   ```bash
   q "SELECT consumer, processed_at FROM platform.processed_events WHERE event_id = '$E2' ORDER BY consumer"
   ```

   Đạt: đúng một dòng `search-sync-product|<processed_at>`.
8. **Tài liệu ES** (id tài liệu = id sản phẩm, alias `products`; `GET _doc` đọc thời gian thực, không chờ refresh):

   ```bash
   curl -s "$ELASTICSEARCH_NODE/products/_doc/$PID_SP" | python3 -c 'import json, sys; d = json.load(sys.stdin); s = d.get("_source", {}); print(d.get("found"), s.get("name"), s.get("updatedAt"), s.get("status"), s.get("isDeleted"))'
   q "SELECT to_char(updated_at, 'YYYY-MM-DD\"T\"HH24:MI:SS.MS\"Z\"') FROM catalog.products WHERE id = '$PID_SP'"
   ```

   Đạt: `True <tên mới> <updatedAt> ACTIVE False`, `updatedAt` trùng chuỗi của câu SQL (cột `timestamp` ghi giờ UTC của app).
9. **Search API** (chỉ gọi sau khi bước 8 đạt; ES refresh mặc định 1 s):

   ```bash
   curl -s "$BASE/api/v1/search?q=$MOC&limit=5" -H "X-Forwarded-For: $XFF" | python3 -c 'import json, sys; d = json.load(sys.stdin)["data"]; print(d["backend"], d["degraded"], [(i["productId"], i["name"]) for i in d["items"]])'
   ```

   Đạt: `elasticsearch False [('<PID_SP>', '<tên mới>')]`. Rỗng mà bước 8 đã đạt: có thể đã gọi trước khi ES refresh và bị cache 60 s; đổi `limit=6` (khoá cache khác) hoặc chờ 60 s rồi gọi lại.

### 7.5. Đổi lại tên gốc — GHI DEV — chỉ làm khi chủ dự án đồng ý, rồi đăng xuất

```bash
suaten "$TEN_GOC" sualai
```

Rồi chạy lại 7.4 bước 1–8 (các câu tự lấy E1, E2 mới nhất): chuỗi đi lần nữa, mọi chặng đạt như trên với tên gốc. Kiểm tên đã về đúng từng byte ở cả ba nơi:

```bash
[ "$(q "SELECT name FROM catalog.products WHERE id = '$PID_SP'")" = "$TEN_GOC" ] && echo "products: ten goc"
[ "$(q "SELECT name FROM catalog.product_view WHERE id = '$PID_SP'")" = "$TEN_GOC" ] && echo "product_view: ten goc"
[ "$(curl -s "$ELASTICSEARCH_NODE/products/_doc/$PID_SP" | python3 -c 'import json, sys; print(json.load(sys.stdin)["_source"]["name"])')" = "$TEN_GOC" ] && echo "es: ten goc"
curl -s -o /dev/null -w 'logout %{http_code}\n' -X POST "$BASE/api/v1/auth/logout" -H "Authorization: Bearer $TOKEN" \
  -H "X-XSRF-TOKEN: $CSRF" -b "$JAR" -c "$JAR" -H "X-Forwarded-For: $XFF"; rm -rf "$TMP"
```

Đạt: ba dòng `ten goc`, `logout 201`. Hơn 60 s sau, `GET /search?q=$MOC&limit=5` không còn sản phẩm này (trước đó có thể còn kết quả cache). Ghi một dòng vào `docs/cutover-log.md`, mục "Worker SP4a": ngày, revision binary (P1b), `PID_SP`, E1/E2 của hai lượt, thời gian từng chặng.

### 7.6. Chặng không đạt

Log Go là log JSON của Go api (file `GO_LOG` như runbook 3c–3g, hay `docker logs`/`journalctl` theo cách Go api đang chạy). Tìm theo request: `grep -F 'thu-e2e-'"$MOC" <log>`; theo event: `grep -F '"event_id":"'"$E1"'"' <log>` (đổi `E2` cho chặng 2).

- **Bước 1, không có dòng outbox:** `PATCH` không 200 (xem `message` ở 7.3). Có dòng mà còn `PENDING` sau vài giây: publisher không chạy bên nào (`GO_WORKERS_ON`, 7.1 bước 2; log Go `Outbox publish tick failed`). `retry_count` > 0: publish lỗi, log Go `AMQP publish failed for event <E1> (product.updated): …` cho biết lý do; event tự đi lại khi tới `next_retry_at`. Còn `PENDING` với `retry_count` 0 mà log có `Outbox publish paused` (hay `mqalarm` báo `True`): broker đang chặn, publisher bỏ qua nhịp (mục 5.9); event tự đi khi bỏ alarm, không sửa gì.
- **Bước 2–3, đã `PUBLISHED` mà không có `processed_events`:** `mqq product-view.product-updated.q` có `ready` > 0 ⇒ không ai consume (`go=0`: Go chưa bật `product-view` hay consumer chết, log `inbox: consumer re-subscribe failed`). `product.events.dlq` tăng ⇒ handler lỗi, message đã sang DLQ: log `inbox: consumer handler failed` với `"consumer":"product-view"` và `event_id` E1. `redeliver` tăng đều ⇒ message quay vòng (thân không phải JSON, NB-107; log `inbox: Error processing message on handler`). Không DLQ, không log, `publish` của queue không tăng ⇒ message không tới queue: kiểm binding `mqget "exchanges/%2F/product.events/bindings/source"` có `product-view.product-updated.q` với routing key `product.updated`.
- **Bước 4, có `processed_events` mà view chưa đổi:** log `inbox: COMMIT resulted in ROLLBACK …` với event E1 (handler nuốt lỗi SQL, message bị Ack mà không ghi gì, như Prisma).
- **Bước 5–7:** như bước 1–3 với E2, queue `search.sync.product-view`, DLQ `product-view.events.dlq`, consumer `search-sync-product`. Thêm log Go `search.sync.failed` và metric `search_sync_events_total{event_type="upsert",status="error"}`, `cb_state{name="es-bulk-index"}` (2 = breaker mở: ES lỗi liên tiếp).
- **Bước 8, đã có `processed_events` của E2 mà ES còn tên cũ:** alias còn trỏ index không (`curl -s "$ELASTICSEARCH_NODE/_alias/products"`), `ELASTICSEARCH_NODE` của Go có trỏ đúng cụm ES mà bạn đang đọc không (P4, `khop`).
- **Bước 9, `backend` là `postgres-fts` hay `degraded True`:** `/search` đang dùng đường dự phòng vì ES lỗi hay breaker `es-search` mở (`cb_state{name="es-search"}`); chuỗi ghi vẫn có thể đúng (bước 8).

DLQ không được đọc bằng `POST …/get` ở đây; số message tăng thì ghi lại mốc và xử lý theo runbook của worker đó (mục 5.6, 5.7).
