# Runbook cắt SP6 lát 3: máy chủ Socket.IO

Quy trình chung ở [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt) (smoke trước HUP → commit rule → pull → HUP → smoke → theo dõi → ghi `cutover-log.md`). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án. Proxy dev ở cổng **8010**. Cắt và lùi là một dòng `routes.yaml`: `GET /socket.io/`.

Ba điều cần nhớ:

- **Kết nối đang mở không chuyển bên.** HUP chỉ đổi đường của kết nối mới. Trình duyệt đang nối Nest ở lại Nest tới khi token hết hạn, tải lại trang hay rớt mạng. Hai bên cùng nghe Redis nên cả hai đều nhận đủ sự kiện.
- **Khởi động lại bên nào thì socket bên đó rớt**, rồi client tự nối lại theo rule đang có. Sự kiện phát trong lúc rớt thì mất, như Nest.
- **Không phát gói thử lên Redis dev.** Kênh Pub/Sub không theo số DB, gói thử tới thẳng trình duyệt thật. `TestKichBanSocket` và `TestTaiSocket` chỉ chạy trên Redis tạm.

## 1. Điều kiện

- CI của các commit lát 3 xanh.
- Dev chạy đủ: Postgres, PgBouncer, RabbitMQ, Redis; Nest `7919b98`, Go api, proxy.
- `routes.yaml` đã có rule `GET /socket.io/` với `mode: nest`, đứng trước `*`. Rule `*` **không** kéo theo rule này: ngày `*` về Go thì socket phải được cắt riêng từ trước.
- Không có chiến dịch hẹn hay đang mở, vì thay binary làm rớt socket. **Chỉ đọc:**

  ```bash
  q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
  q "SELECT status, count(*) FROM marketing.flash_sale_campaigns WHERE status IN ('SCHEDULED','PRE_WARMING','ACTIVE') GROUP BY 1"   # rỗng
  ```

## 2. Thay binary Go: GHI DEV

Khai các hàm `bat`, `batgo`, `batproxy` ở [mục 2 của runbook SP5 lát 2](runbook-sp5-lat2.md#2-thay-binary-go-ghi-dev), rồi:

```bash
cd /home/ddevtk/code/flash-sale-golang
CU=$(go version -m bin/api | sed -n 's/.*vcs\.revision=//p' | cut -c1-7); echo "$CU"   # 474ea59 nếu chưa ai thay
echo "$CU" > bin/logs/cu.sp6-lat3                                                       # mục 6 đọc lại, vì $CU mất khi mở shell mới
cp bin/api "bin/api.$CU" && cp bin/logs/go-api.log "bin/logs/go-api.$CU.log"            # bản để lùi
T=$(mktemp -d) && git clone -q . "$T/go" && ( cd "$T/go" && go build -o "$OLDPWD/bin/api.moi" ./cmd/api )
go version -m bin/api.moi | grep vcs                                                    # revision đúng commit cần, modified=false
batgo
echo "$T"; rm -rf "$T"                                                                   # bản clone tạm, chỉ dùng để build
```

Không có biến env mới. Go nghe Redis ngay lúc boot, không nghe được thì không lên. Lúc này chưa client nào tới Go.

Proxy không cần thay binary: `nest` và `go` chuyển tiếp WebSocket được từ trước. Bản mới chỉ sửa rule `shadow` gặp WebSocket (trước đây trả 502), mà rule này không bao giờ đặt `shadow`.

## 3. Smoke trước HUP

`scripts/smoke-socket.mjs`, 8 ca, dùng `socket.io-client` của frontend: bên nào trả lời, token hỏng, nối hai namespace, `subscribe_campaign` đúng và sai, giữ kết nối, đăng xuất, đăng xuất ngắt socket. **GHI DEV nhẹ:** mỗi lượt là một lần login và logout của tài khoản smoke. Script không phát gì lên Redis.

```bash
set -a; . ./.env; set +a
export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH SMOKE_EMAIL=user_049991@flashsale.com
SMOKE_XFF=10.150.6.1 MONG=go   BASE=http://localhost:8180 node scripts/smoke-socket.mjs
SMOKE_XFF=10.150.6.2 MONG=nest BASE=http://localhost:8100 node scripts/smoke-socket.mjs
SMOKE_XFF=10.150.6.3 MONG=nest BASE=http://localhost:8010 node scripts/smoke-socket.mjs
```

Cả ba phải in `mọi ca đạt`, thoát 0. Khác thì DỪNG.

## 4. Cắt: GHI DEV

```yaml
- match: "GET /socket.io/"
  mode: go          # trước là nest
```

Commit `cut(realtime): socket.io sang go (SP6 lát 3)`, push, chờ CI xanh, rồi trên dev:

```bash
git pull --ff-only
date +%T; kill -HUP "$(ss -ltnpH 'sport = :8010' | grep -oP 'pid=\K[0-9]+' | head -1)"; sleep 1
tail -1 bin/logs/proxy.log   # "đã nạp lại routes.yaml", giờ của dòng phải bằng hoặc sau giờ vừa in
```

Không phải khai golden cho rule này: nó nằm ngoài router chi, và `TestCatRealtime_BaCongVanXanh` đã chạy các cổng của `cmd/api` với cả `nest` lẫn `go`.

## 5. Kiểm sau

1. Smoke qua proxy, giữ 60 giây để qua ít nhất hai nhịp ping:

   ```bash
   SMOKE_XFF=10.150.6.4 MONG=go GIU=60 BASE=http://localhost:8010 node scripts/smoke-socket.mjs
   ```

2. Trình duyệt, frontend trỏ vào proxy (`NEXT_PUBLIC_API_URL=http://localhost:8010/api/v1 pnpm dev`): đăng nhập, mở hai tab, đánh dấu đã đọc một thông báo ở tab này thì số chưa đọc ở tab kia đổi mà không tải lại. Khi route thông báo còn ở Nest, đây là chiều Nest phát, Go chuyển. **GHI DEV:** một thông báo thành đã đọc.

3. Metric và log. **Chỉ đọc:**

   ```bash
   curl -s http://localhost:8180/api/v1/metrics | grep '^realtime_'
   grep 'realtime:' bin/logs/go-api.log | tail
   ```

   - `realtime_connections_open`: tăng dần khi trình duyệt nối lại, về 0 khi đóng hết tab.
   - `realtime_slow_disconnects_total`: phải đứng ở 0 khi dùng bình thường.
   - `mất kết nối nghe redis` phải có `đã nghe lại redis` theo sau. `bỏ gói hỏng từ redis` thì DỪNG và lùi: có bên phát gói Go không đọc được.

Xem lại metric và log sau một giờ và sau một ngày. Chiến dịch flash sale đầu tiên sau khi cắt là lúc kiểm `stock_update`, `checkout_ready` và `campaign_ended` thật.

Xong thì ghi một dòng vào `docs/cutover-log.md`.

## 6. Lùi: GHI DEV

Đổi rule về `nest`, `kill -HUP` proxy, chạy smoke mục 3 dòng cuối. Lùi được lúc nào cũng được, không có dữ liệu phải dọn.

Client đang nối Go ở lại Go và vẫn nhận đủ. Nếu lùi vì chính máy chủ socket của Go hỏng thì đẩy chúng về Nest bằng `batgo` sau khi HUP: Go tắt, client nối lại và rơi vào Nest.

Lùi binary: đổi rule và HUP **trước**, rồi `CU=$(cat bin/logs/cu.sp6-lat3); cp "bin/api.$CU" bin/api.moi && batgo`. Bản cũ không có `/socket.io/`, trả 404.

## 7. Đã kiểm và chưa kiểm

Trên hạ tầng tạm, ngày 2026-12-30:

- `TestKichBanSocket`: 17 ca và ca tắt máy, bốn tổ hợp máy chủ Nest hay Go với bên phát Nest hay Go, kết quả giống nhau trừ ID-064 và ID-068. Một lượt chạy với Nest `7919b98` nguyên vẹn.
- `TestTaiSocket`: 2.000 kết nối nhận đủ 687 sự kiện, trễ nhất 350 ms; 50 client không đọc bị ngắt sau 14 giây; tắt máy 1,04 giây; bộ nhớ về gần mức đầu.
- `TestKhungDo_VanDongDungHan`: client gửi khung dở rồi im vẫn bị cắt đúng hạn, tắt máy không bị nó giữ lại.
- `TestVao_RedisChopTat_VanVao`: Redis lỗi vài lần lúc client đang nối thì thử lại trong hạn 10 giây, không gửi `41`.
- `smoke-socket.mjs` với binary Go, Nest và proxy thật khi rule là `nest`: cả ba lệnh mục 3 đạt đủ 8 ca.
- `TestProxyWS_CatVaLui`: đổi bảng thì kết nối mới theo bảng mới, kết nối đang mở ở lại.

- Diễn tập với tiến trình thật (Nest `7919b98`, api, `shadowproxy`), có socket mở:
  - HUP `nest` → `go`: client nối từ trước ở lại Nest và vẫn nhận đủ sự kiện; client mới vào Go và nhận đúng sự kiện Nest phát.
  - `GIU=55` qua proxy: đủ 8 ca. HUP lùi về `nest` khi còn client ở Go: client đó vẫn nhận sự kiện, smoke `MONG=nest` đạt.
  - Tắt Go api khi còn client nối: process thoát sau 52 ms, client thấy `transport close` và nối lại sang Nest sau 0,3 giây.

## 8. Khác Nest đã biết

- ID-064: chỉ WebSocket, polling trả 400. Frontend đã đặt `transports: ['websocket']`.
- ID-065: kiểm lại phiên sau khi vào phòng, nên đăng xuất đúng lúc nối không để sót socket.
- ID-066: gói gửi trước khi xác thực xong được giữ lại rồi mới xử lý.
- ID-067: client đọc chậm bị cắt khi hàng đợi đầy hay một khung ghi quá 10 giây.
- ID-068: gói nhị phân từ client bị coi là gói hỏng.
- Lỗi của Nest giữ nguyên: `nest-bugs.md` NB-205 đến NB-209.
