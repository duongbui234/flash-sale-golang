# Runbook SP6 lát 0: deploy đợt Nest cho thông báo và email

Chỉ Nest đổi, kèm một migration thêm hai cột. Không cắt route hay worker nào. Lệnh chỉ đọc trừ chỗ đánh dấu **GHI DEV: chỉ làm khi chủ dự án đồng ý**. Spec: [`2026-12-30-sp6-tat-nest-design.md`](superpowers/specs/2026-12-30-sp6-tat-nest-design.md) §5.

## 1. Những gì được deploy

| Commit Nest | Nội dung | Thấy khác ở đâu |
|---|---|---|
| `854a9ec` | thêm cột `html`, `next_attempt_at` vào `platform.email_delivery_logs` | không gì: Nest không ghi hai cột này, để NULL |
| `7919b98` | tên worker mới `notification-dispatch` trong `NEST_WORKERS_OFF`. **Oracle SP6** | không gì, khi cờ giữ nguyên |

**Giữ nguyên `NEST_WORKERS_OFF`** (16 tên). Chưa thêm `notification-dispatch`: Go chưa có consumer thông báo, thêm bây giờ là tin nằm lại trong hàng đợi và không ai nhận được thông báo.

## 2. Kiểm trước (chỉ đọc)

Mở `bash` (không phải zsh) và dùng một shell cho cả runbook.

```bash
G=/home/ddevtk/code/flash-sale-golang; N=/home/ddevtk/code/flash-sale/backend; NODE=$HOME/.nvm/versions/node/v24.15.0/bin/node
export PATH=$(dirname $NODE):$PATH
cd $G
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
cot() { q "SELECT column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema='platform' AND table_name='email_delivery_logs' AND column_name IN ('html','next_attempt_at') ORDER BY 1"; }

git -C $N log -1 --format='%h %s'                                            # mong: 7919b98, và CI của repo Nest ở commit này xanh
q "SELECT count(*), count(*) FILTER (WHERE finished_at IS NULL) FROM _prisma_migrations"   # mong: 24|0
cot                                                                          # mong: rỗng
grep '^NEST_WORKERS_OFF=' $N/.env | cut -d= -f2 | tr ',' '\n' | grep -c .    # mong: 16
q "SELECT status, count(*) FROM marketing.flash_sale_campaigns WHERE status IN ('SCHEDULED','PRE_WARMING','ACTIVE') GROUP BY 1"   # mong: rỗng
docker exec flashsale_rabbitmq rabbitmqctl -q list_queues name messages consumers | grep notifications   # mong: hai hàng đợi, mỗi cái 0 tin, 1 consumer
```

Có chiến dịch `SCHEDULED`, `PRE_WARMING` hay `ACTIVE` thì đợi nó xong: khởi động lại giữa lúc bán làm rớt WebSocket của người đang chờ.

## 3. Deploy: GHI DEV: chỉ làm khi chủ dự án đồng ý

Các route còn ở Nest gián đoạn vài giây; route đã cắt không ảnh hưởng.

**Migration phải chạy trước khi thay `dist`.** Bản Nest mới đọc cả hai cột mỗi lần cập nhật dòng email. Thiếu cột thì `markSent` và `markFailed` hỏng với câu:

```
The column `email_delivery_logs.html` does not exist in the current database.
```

Chiều ngược lại an toàn: bản Nest cũ (`b3212fc`) đã chạy thử trên schema mới, không lỗi.

1. Giữ bản lùi, rồi xem migration đang chờ (chưa ghi DB):

   ```bash
   [ ! -e $G/bin/nest-dist.b3212fc ] && cp -a $N/dist $G/bin/nest-dist.b3212fc
   test -f $G/bin/nest-dist.b3212fc/main.js && echo "có bản lùi"   # không thấy câu này thì dừng: build xoá dist
   cd $N && pnpm exec prisma migrate status
   ```

   Mong: đúng **một** migration chờ, `20261229180634_sp6_email_queue_columns`. Thấy tên khác hay báo lệch thì dừng.

2. Chạy migration. Nó chỉ thêm hai cột nullable, không có giá trị mặc định, nên không viết lại bảng:

   ```bash
   pnpm exec prisma migrate deploy
   cot   # mong: html|text|YES và next_attempt_at|timestamp without time zone|YES
   ```

3. Khai hai hàm (thân giống [runbook SP5 lát 2 mục 2](runbook-sp5-lat2.md#2-thay-binary-go-ghi-dev)), build, rồi bật lại:

   ```bash
   bat() {   # bat <unit> <cổng> <thư mục> <log> <lệnh>: dừng tiến trình đang giữ cổng, chạy lệnh thành unit riêng, chờ sẵn sàng
     local p i; systemctl --user stop "$1" 2>/dev/null
     p=$(ss -ltnpH "sport = :$2" | grep -oP 'pid=\K[0-9]+' | head -1)
     [ -n "$p" ] && kill "$p" && while kill -0 "$p" 2>/dev/null; do sleep 0.2; done
     systemd-run --user --quiet --collect --unit="$1" -p WorkingDirectory="$3" -p StandardOutput=append:"$4" -p StandardError=append:"$4" -p TimeoutStopSec=40 bash -c "$5"
     for i in $(seq 80); do curl -sf -o /dev/null "http://localhost:$2/api/v1/flash-sale/campaigns" && { echo "$1 sẵn sàng $(date +%T)"; return; }; sleep 0.5; done
     echo "$1 KHÔNG LÊN sau 40 giây:"; tail -5 "$4"; return 1
   }
   batnest() { bat flashsale-nest 8100 "$N" "$G/bin/logs/nest.log" "exec $NODE dist/main"; }

   cd $N/.. && pnpm build:shared && pnpm --filter backend build && test -f $N/dist/main.js && MOC=$(wc -l < $G/bin/logs/nest.log) && batnest
   ```

   Build hỏng thì Nest cũ vẫn chạy từ bộ nhớ nhưng `dist` có thể đã mất: chép bản lùi về chỗ cũ (mục 5, bỏ hai lệnh `systemctl` và `batnest`) rồi mới tìm nguyên nhân. `MOC` là số dòng log trước khi bật lại, mục 4 dùng nó để chỉ đọc phần log mới.

## 4. Kiểm sau (chỉ đọc)

```bash
for u in notifications notifications/unread-count me/notification-preferences; do curl -s -o /dev/null -w "$u %{http_code}\n" "http://localhost:8100/api/v1/$u"; done   # mong: 401 cả ba
curl -s -o /dev/null -w "qua proxy %{http_code}\n" http://localhost:8010/api/v1/notifications                                    # mong: 401
tail -n +$((MOC+1)) $G/bin/logs/nest.log | sed 's/\x1b\[[0-9;]*m//g' | grep -E ' ERROR |successfully started'                    # mong: chỉ dòng "successfully started"
docker exec flashsale_rabbitmq rabbitmqctl -q list_queues name messages consumers | grep notifications                           # mong: hai hàng đợi, mỗi cái vẫn 1 consumer
```

`0` consumer ở một trong hai hàng đợi nghĩa là Nest đang tắt nhầm việc thông báo: xem lại `NEST_WORKERS_OFF`.

## 5. Lùi: GHI DEV

```bash
systemctl --user stop flashsale-nest
test -f $G/bin/nest-dist.b3212fc/main.js && rm -rf $N/dist && cp -a $G/bin/nest-dist.b3212fc $N/dist
batnest
```

Mở shell mới thì khai lại các biến ở mục 2 và hai hàm ở mục 3 trước.

Để nguyên hai cột, không viết migration xoá: bản Nest cũ không nhìn tới chúng.

## 6. Ghi lại

Thêm một mục vào `docs/cutover-log.md`: giờ deploy, commit Nest, tên migration, kết quả mục 4.
