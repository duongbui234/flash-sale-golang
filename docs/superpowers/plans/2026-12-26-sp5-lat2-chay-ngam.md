# SP5 lát 2 — Việc chạy ngầm của flash sale Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go nhận ba việc chạy ngầm `stock-reservation`, `flash-sale`, `flash-sale-metrics` của Nest `b3212fc`, sao cho kho, trạng thái chiến dịch và sự kiện tới người xem giống Nest, và process chết giữa chừng không để lại việc dở.

**Architecture:** Tất cả nằm trong `internal/flashsale`. `stock-reservation` là một consumer trên `platform/inbox`. `flash-sale` là một vòng lặp đọc DB (QĐ5-2): một hàm thuần quyết định "chiến dịch này tới hạn việc gì", mỗi việc là một transaction tự kiểm lại trạng thái. Sự kiện WebSocket phát qua Redis tới pod Nest (QĐ5-3). Route quản trị và người mua vẫn ở Nest trong lát này.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, go-redis, amqp091; MessagePack tự viết. Không thêm gói. Node `v24.15.0` cho replay.

**Spec:** [`docs/superpowers/specs/2026-12-26-sp5-flash-sale-design.md`](../specs/2026-12-26-sp5-flash-sale-design.md) (§6 lát 2, §7.2, §7.3, §8, §9, §10).

## Global Constraints

- Oracle: Nest `b3212fc`. Sai khác cố ý: **ID-047**, **ID-048** (Task 7). Lỗi khác port nguyên.
- Thứ tự khoá: chiến dịch → item → kho. Consumer khoá chiến dịch `FOR SHARE`; bộ chạy lịch `FOR UPDATE SKIP LOCKED` rồi kiểm lại trạng thái.
- Bất biến mỗi SKU: `flash_sale_stock + flash_sale_reserved + flash_sale_sold` không đổi, không số nào âm.
- Cấu hình trong Redis (`flash:campaign:{id}`) đúng tên khoá, thứ tự khoá JSON và TTL của Nest: Nest vẫn đọc nó cho route mua tới lát 4.
- `updated_at` của item, chiến dịch và các cột `flash_sale_*` là đồng hồ app (`@updatedAt`); của `reserved_stock` là `NOW()`. Đồng hồ app tiêm qua `Deps.Now`, cắt mili giây.
- **Pub/Sub của Redis không theo DB:** test phát sự kiện phải dùng tiền tố kênh riêng (`ks5l2-<ngẫu nhiên>`), không bao giờ `socket.io`, kẻo tới pod Nest của dev.
- Cổng replay: mỗi biến thể ≥ 5 cặp, 0 diff. Chạy trên hạ tầng tạm (Postgres, Redis riêng).
- Test có thứ tự chữ thì so với câu nguyên văn của Prisma, không ghim tay (dev là alpine, CI là Debian).
- `RUN_CROSS_BACKEND=0` khi gọi `go test` thẳng. Không `go run ./cmd/api`. Dừng xin duyệt hai lần: cuối Task 6 (code, test), cuối Task 7 (docs, push). Cắt trên dev và tạo chiến dịch thử là lượt duyệt riêng.

## Review Focus

1. **Huỷ một đơn thường** (không dính flash sale) sau khi chuyển consumer: hàng về kệ đúng một lần, kể cả khi tin tới hai lần, một lần Nest và một lần Go → Task 2 `TestTraKho_TinTrungHaiBen`.
2. **Người chờ trong phòng khi có hai process Go:** không ai được gọi hai lần, không ai bị bỏ qua, mỗi lượt không quá `queueBatchSize` người → Task 4 `TestLich_HaiTienTrinh`.
3. **Go tắt suốt giờ mở bán rồi bật lại:** còn trong giờ thì mở bán ngay; quá giờ kết thúc thì trả hết suất về ngân sách, không mở → Task 4 `TestLich_BatMuon`.
4. **Khách huỷ đơn đúng giây kết thúc:** suất về ngân sách đúng một lần → Task 4 `TestKetThuc_SongSongHuyDon`.
5. **Một chiến dịch lỗi hay chậm** không làm chiến dịch khác trễ giờ mở hay trễ phát vé → Task 4 `TestLich_MotCaiKet`.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/platform/realtime/{msgpack,phat}.go` | mã hoá gói Socket.IO, PUBLISH, đếm lỗi |
| `internal/platform/inbox/inbox.go` | thêm việc chạy sau khi COMMIT |
| `internal/platform/worker/worker.go`, `internal/platform/redis/keys.go` | ba tên worker; khoá `flash:*` |
| `internal/catalog/stock/stock.go`, `db/query/catalog/stock.sql` | `Tra`: nhả kho thường |
| `internal/flashsale/kho.go`, `db/query/flashsale/flashsale_kho.sql` | khoá chiến dịch, đếm lại từ đơn thật |
| `internal/flashsale/lua/*.lua`, `lua.go` | hai file Lua của Nest, `go:embed` |
| `internal/flashsale/consumer.go` | `stock-reservation` |
| `internal/flashsale/viec_{napsan,moban,phatve,ketthuc}.go` | năm việc của bộ chạy lịch (dọn nằm cùng kết thúc) |
| `internal/flashsale/lich.go` | khi nào làm việc gì, vòng lặp, tắt máy |
| `internal/flashsale/sodo.go` | `flash-sale-metrics` |
| `scripts/probe/p-offline-worker.mjs`, `cmd/api/replayworker_test.go` | hai mục replay mới |

---

### Task 0: Mốc

- [x] `git -C ../flash-sale log -1 --format=%h` → `b3212fc`, `backend/dist` mới hơn commit đó. `make test`, `make lint` xanh. Ghi SHA mốc.

### Task 1: Nền dùng chung

**Files:** `internal/platform/realtime/{msgpack,phat}.go` và test; `internal/platform/inbox/{inbox,inbox_integration_test}.go`; `internal/platform/worker/worker.go`; `internal/platform/redis/keys.go`; `internal/flashsale/lua.go`, `internal/flashsale/lua/{flash_purchase,flash_compensate}.lua`

**Interfaces — Produces:**

```go
// realtime
type Cap struct{ Khoa string; GiaTri any }   // GiaTri: string, int64, Doi, []any
type Doi []Cap                                // object giữ thứ tự khoá
type SuKien struct{ Phong, Ten string; DuLieu Doi }
func NewBoPhat(rdb *goredis.Client, tienTo string, reg prometheus.Registerer, log *slog.Logger) *BoPhat // tienTo "" ⇒ "socket.io"
func (b *BoPhat) Phat(ctx context.Context, nsp string, ds ...SuKien) // một pipeline, hạn 2 s; lỗi ⇒ cảnh báo + realtime_publish_errors_total{event}, không trả lỗi

// inbox.Consumer thêm một trường; đặt đúng một trong hai
HandlerSau func(ctx context.Context, tx pgx.Tx, body []byte) (sau func(context.Context), err error) // sau chạy sau COMMIT, trước Ack; panic bị bắt

// worker: FlashSale = "flash-sale", FlashSaleMetrics = "flash-sale-metrics", StockReservation = "stock-reservation"
// redis.Keys: FlashCampaign(cid), FlashQueue(cid), FlashCheckout(cid, uid), FlashUserLimit(cid, uid, skuID), FlashNhip(cid string, luot int64) "flash:nhip:{cid}:{luot}"
```

- [x] **Step 1: Test hỏng** `TestGoi_DungByteNest`: ba gói bắt từ `@socket.io/redis-adapter` 8.3.0 thật (2026-12-26, uid `WHLSXf`), so từng byte. Kênh `socket.io#/flash-sale#<phòng>#`.

| Sự kiện | hex |
|---|---|
| `checkout_ready` tới `user:u1`, `{campaignId:"c1", expiresInSeconds:300, message:"Đến lượt"}` | `93a657484c53586683a47479706502a46461746192ae636865636b6f75745f726561647983aa63616d706169676e4964a26331b065787069726573496e5365636f6e6473cd012ca76d657373616765aec490e1babf6e206cc6b0e1bba374a36e7370ab2f666c6173682d73616c6583a5726f6f6d7391a7757365723a7531a665786365707490a5666c61677380` |
| `stock_update` tới `campaign:c1`, `stocks {a:5, b:0, c:-2, d:70000}`, `updatedAt "2026-12-26T00:00:00.000Z"` | `93a657484c53586683a47479706502a46461746192ac73746f636b5f75706461746583aa63616d706169676e4964a26331a673746f636b7384a16105a16200a163fea164ce00011170a9757064617465644174b8323032362d31322d32365430303a30303a30302e3030305aa36e7370ab2f666c6173682d73616c6583a5726f6f6d7391ab63616d706169676e3a6331a665786365707490a5666c61677380` |
| `queue_position` tới `campaign:c1`, `{totalInQueue:128, lastBatchSize:50}` | `93a657484c53586683a47479706502a46461746192ae71756575655f706f736974696f6e82ac746f74616c496e5175657565cc80ad6c617374426174636853697a6532a36e7370ab2f666c6173682d73616c6583a5726f6f6d7391ab63616d706169676e3a6331a665786365707490a5666c61677380` |

- [x] **Step 2: Test hỏng** `TestMaHoa_Bien`: số nguyên ở mọi ngưỡng cỡ (−32769, −129, −33, −32, 0, 127, 128, 255, 256, 65535, 65536, 2³², 2⁵³), chuỗi 31/32/255/256/65536 byte, map và mảng 15/16 phần tử. Kỳ vọng sinh bằng `notepack.io` của Nest vào `testdata/msgpack.jsonl`.
- [x] **Step 3: Test hỏng** `TestXuLy_SauCommit`: COMMIT xong mới chạy; handler lỗi, COMMIT hỏng, tin trùng ⇒ không chạy; `sau` panic ⇒ vẫn Ack, có log. `TestLua_TrungNest`: SHA1 của hai file là `e4a5ac1dcc6bf8bd1c53a67d5d8f3762b0e3693f` và `c15f1471401d7c81a9625b066afb84c769946855` (log boot của Nest).
- [x] **Step 4:** FAIL → viết → PASS. `TestReplayWorker` của `product-view` và `review-aggregation` xanh (đã đụng nền consumer chung).

### Task 2: `stock-reservation`

**Files:** `internal/flashsale/{kho,consumer}.go` và test; `internal/catalog/stock/{stock,stock_integration_test}.go`; `db/query/flashsale/flashsale_kho.sql`; `db/ownership.yaml` (thêm `flashsale` vào `readers` của `trading.orders`, nguồn `flash-sale-inventory-sync.service.ts`); `cmd/api/wire_workers.go`; replay `worker-stock-reservation`

**Interfaces:**
- Consumes: `inbox.HandlerSau`, `Keys.*`, Lua của Task 1.
- Produces:

```go
func stock.Tra(ctx context.Context, tx DB, skuID uuid.UUID, soLuong int32, donID uuid.UUID, nguoi, lyDo string) error // không có dòng kho ⇒ cảnh báo, nil
type khoFlash struct{ … }
func (k *khoFlash) khoaChienDich(ctx, tx, id, cheDo) (trangThai string, co bool, err error) // cheDo: chiaSe | ghi | ghiBoQua (SKIP LOCKED)
func (k *khoFlash) dongBoItem(ctx, tx, cid, skuID, traVe) (truoc, sau int32, err error)      // traVe: veChienDich | veNganSach
type DepsNgam struct { DB *pgxpool.Pool; Redis *goredis.Client; Phat *realtime.BoPhat; Env string; Now func() time.Time; Logger *slog.Logger; Registry prometheus.Registerer }
func ConsumerTraKho(d DepsNgam) inbox.Consumer
```

Consumer: queue `orders.stock-reservation.q`, exchange `orders.events`, routing key `order.cancelled`, DLX như topology của Nest, tên khử trùng `stock-reservation`.

- [x] **Step 1: Test hỏng** (DB) `TestTra`: trừ `reserved_stock`, không xuống dưới 0; ledger `RELEASE` dương, khoá idempotency `sha256(đơn:sku:RELEASE)`; gọi lại thì kho trừ nữa nhưng ledger không thêm (NB-169); SKU không có dòng kho ⇒ không lỗi.
- [x] **Step 2: Test hỏng** (DB, Redis) `TestDongBoItem`: bảng (trạng thái chiến dịch × số đã bán so với đơn thật: nhiều hơn, bằng, ít hơn) ⇒ ba số kho, `sold_count`, một `inventory.changed` khi có đổi.
- [x] **Step 3: Test hỏng** `TestTraKho_*`: đơn thường nhiều SKU; đơn flash sale lúc `ACTIVE` (suất về `reserved`, Redis cộng lại, hạn mức giảm và không âm) và lúc `ENDED` (về ngân sách, không chạm Redis); cấu hình Redis không `ACTIVE` ⇒ không cộng; `user_id` NULL ⇒ không cộng Redis; Redis lỗi ⇒ vẫn Ack, một log lỗi; payload thiếu `orderId`, `items` rỗng ⇒ Nack; `qty` ≤ 0 ⇒ bỏ qua; SKU không theo thứ tự ⇒ xử lý theo SKU tăng dần. `TestTraKho_TinTrungHaiBen`: `processed_events` đã có dòng của Nest ⇒ không trả lần hai.
- [x] **Step 4:** FAIL → viết → PASS.
- [x] **Step 5: Replay** `worker-stock-reservation` với `StockReservationConsumer`, `StockService`, `FlashSaleInventorySyncService` thật: mọi ca trên, cộng payload lạ (`qty` chuỗi, số lẻ, `items` không phải mảng, SKU rác, đơn không có trong DB, `sku_info` NULL hay mảng). So bảng `inventories`, `inventory_ledger`, `flash_sale_items`, `outbox_events`, `processed_events` và Redis. 0 diff.

### Task 3: Năm việc của bộ chạy lịch

**Files:** `internal/flashsale/viec_{napsan,moban,phatve,ketthuc}.go` và test; `db/query/flashsale/flashsale_lich.sql`; replay `worker-flash-sale`

**Interfaces — Produces** (mỗi hàm trả `false, nil` khi trạng thái không còn hợp hay dòng đang bị bên khác khoá):

```go
func (l *lich) napSan(ctx context.Context, id uuid.UUID) (bool, error)
func (l *lich) moBan(ctx context.Context, id uuid.UUID) (bool, error)
func (l *lich) phatVe(ctx context.Context, id uuid.UUID, luot int64) (soNguoi int, err error)
func (l *lich) ketThuc(ctx context.Context, id uuid.UUID) (bool, error)
func (l *lich) don(ctx context.Context, id uuid.UUID) (bool, error)
```

| Việc | Thứ tự bên trong |
|---|---|
| `napSan` | tx: khoá, kiểm `SCHEDULED` → sang `PRE_WARMING` → pipeline Redis ghi suất và cấu hình, TTL `ceil((kết thúc − bây giờ)/1000 + 10800)`; lệnh nào lỗi thì ROLLBACK → COMMIT |
| `moBan` | tx: khoá, kiểm `PRE_WARMING` → sang `ACTIVE`, outbox `flash_sale.campaign.activated {campaignId, affectedProductIds}` → cấu hình Redis sang `ACTIVE` (giữ TTL; mất TTL thì `max(60, ceil((kết thúc − bây giờ)/1000) + 10800)`; **không còn cấu hình thì ghi lại như `napSan`**) → COMMIT |
| `phatVe` | `SET flash:nhip:{id}:{luot} 1 NX EX`; không giữ được ⇒ 0. Cấu hình không `ACTIVE` ⇒ 0. `ZPOPMIN` đủ lô → pipeline đặt vé 300 giây → phát `checkout_ready` từng người (`message` `Đến lượt bạn! Bạn có 5 phút để hoàn tất thanh toán.`), `queue_position`, `stock_update` |
| `ketThuc` | đọc số còn lại trong Redis (chỉ để log lệch; Redis lỗi thì bỏ qua bước này) → tx hạn 30 s: khoá, kiểm chưa `ENDED`/`CANCELLED`/`DRAFT` → từng item: `dongBoItem(veChienDich)`, trả phần chưa bán về ngân sách, outbox `inventory.changed` → `ENDED`, outbox `flash_sale.campaign.ended` → COMMIT → `don` |
| `don` | khoá `lock:flash-sale-don:{id}` 60 s (`cron.KhoaRedisToken`) → cấu hình sang `ENDED` (giữ TTL) → `DEL` mọi khoá `flash:*:{id}*` trừ cấu hình, lô 100, `SCAN COUNT 200` → phát `campaign_ended` → `DEL` cấu hình |

- [x] **Step 1: Test hỏng** cho từng việc: trạng thái hợp lệ và mọi trạng thái còn lại (5 trạng thái ⇒ không ghi gì); chiến dịch không có item; hai phiên gọi cùng lúc ⇒ một lần. `TestMoBan_MatCauHinh`: xoá hết Redis trước giờ mở ⇒ mở được, suất đủ. `TestKetThuc_RedisChet`: kho vẫn chốt, `don` làm sau. `TestDon_ChiChamChienDichNay`: khoá của chiến dịch khác còn nguyên.
- [x] **Step 2: Mục replay `worker-flash-sale`.** `FlashSaleProcessor`, `FlashSaleQueueService`, `FlashSaleReconcileService`, `FlashSaleGateway` thật; `gateway.server` là namespace của Socket.IO thật với `createAdapter(pub, sub, {key: <tiền tố thử>})`; hàng đợi BullMQ là bộ ghi. `golden.BuocWorker` thêm `Viec` (`prewarm-campaign`, `activate-campaign`, `process-queue-batch`, `end-campaign`) và `ChienDich`. Bộ so thêm gói bắt được trên `<tiền tố>#/flash-sale#*`, giải mã, bỏ uid, giữ thứ tự theo kênh.
- [x] **Step 3: Biến thể:** mỗi việc × sáu trạng thái; phòng chờ rỗng, ít hơn, bằng, nhiều hơn một lô; suất Redis lệch với đơn thật (bán ma, thiếu); đơn `CANCELLED` chưa trả suất; nhiều SKU cùng sản phẩm; giá lẻ `90000.5` trong cấu hình; chạy lại việc đã xong; trọn vòng đời bốn bước.
- [x] **Step 4:** FAIL → viết → 0 diff.

### Task 4: Bộ chạy lịch

**Files:** `internal/flashsale/{lich,lich_test,lich_integration_test}.go`; `cmd/api/wire_workers.go`

**Interfaces — Produces:**

```go
type viec int // khongGi, vNapSan, vMoBan, vPhatVe, vKetThuc, vDon
func viecCua(c dongLich, now time.Time) (v viec, luot int64, tiep time.Time) // thuần; tiep là mốc kế, zero khi không có
func NewLich(d DepsNgam) worker.Worker
```

Một nhịp: đọc chiến dịch `SCHEDULED`, `PRE_WARMING`, `ACTIVE`, và `ENDED` có `end_time` trong 3 giờ qua → `viecCua` → mỗi chiến dịch một goroutine, cái đang chạy thì bỏ qua → ngủ tới mốc gần nhất, lâu nhất 1 giây. Việc xong mà còn việc kế tới hạn thì làm luôn. `luot = floor((bây giờ − giờ mở)/interval)`.

- [x] **Step 1: Test hỏng** `TestViecCua`: mỗi trạng thái ở mốc −1 ms, đúng mốc, +1 ms của: giờ mở − 5 phút, giờ mở, giờ kết thúc, ranh giới lượt phát vé, kết thúc + 3 giờ. Quá giờ kết thúc luôn là `vKetThuc`, kể cả `SCHEDULED`.
- [x] **Step 2: Test hỏng** (DB, Redis thật, vòng lặp thật): `TestLich_VongDoi` (nạp sẵn → mở → hai lượt phát vé → kết thúc → sạch khoá, trong ~5 giây); `TestLich_BatMuon`; `TestLich_AdminHuy` (huỷ bằng đúng câu của Nest lúc nạp sẵn ⇒ không bao giờ mở); `TestLich_MotCaiKet` (một chiến dịch bị giữ khoá, một chiến dịch panic, cái thứ ba vẫn đúng giờ).
- [x] **Step 3: Test hỏng** `TestLich_HaiTienTrinh`: hai vòng lặp, 3 chiến dịch, 500 người chờ, lặp 5 lần: một `activated`, một `ended`, một `campaign_ended` mỗi chiến dịch; mỗi người đúng một `checkout_ready`; không lượt nào quá lô.
- [x] **Step 4: Test hỏng** `TestLich_ChetGiuaChung`: hook go-redis và tracer pgx làm hỏng lệnh thứ n, n chạy từ 1 tới hết, cho từng việc trừ phát vé; rồi chạy lại bình thường. Mọi n phải ra cùng trạng thái cuối (DB, Redis, số sự kiện outbox) như lượt không hỏng.
- [x] **Step 5: Test hỏng** `TestKetThuc_SongSongHuyDon`: 40 đơn flash sale huỷ qua consumer cùng lúc với `ketThuc`, 20 vòng: bất biến kho, `sold` bằng số đơn chưa huỷ, `reserved` về 0.
- [x] **Step 6:** FAIL → viết → PASS, chạy với `-race`. Tắt máy: `Dung` ngừng nhịp mới, `Cho` chờ việc đang chạy (`TestLich_TatMay`).

### Task 5: `flash-sale-metrics`

**Files:** `internal/flashsale/{sodo,sodo_integration_test}.go`; `cmd/api/wire_workers.go`

- [x] **Step 1: Test hỏng** `TestSoDo`: cron `*/30 * * * * *`; gauge `flash_sale_stock_remaining{campaign_id,sku_id}`, `flash_sale_queue_depth{campaign_id}`, đúng `help` của Nest; chỉ chiến dịch `ACTIVE`; khoá suất vắng thì không đặt; chiến dịch đã hết vẫn giữ số cũ (NB-168); Redis lỗi ⇒ một cảnh báo, nhịp sau chạy tiếp.
- [x] **Step 2:** FAIL → viết → PASS.

### Task 6: Nối thật với pod Nest, cổng cuối

**Files:** `scripts/probe/p-socket-flash.mjs`, `cmd/api/socket_song_test.go`

- [x] **Step 1:** `TestSocketSong` (bật bằng `RUN_REPLAYDIFF=1`): script dựng app Nest tối thiểu (`FlashSaleGateway`, `SocketAuthService`, `RedisIoAdapter` thật) trên Redis tạm; hai `socket.io-client` 4.8 (của frontend) đăng nhập hai user, một người vào phòng chiến dịch; Go phát đủ năm sự kiện. Đúng người nhận đúng thân; người ngoài phòng không nhận gì; hai tab của một user đều nhận.
- [x] **Step 2: Cổng cuối.** `make lint`, `make test`, test tích hợp cả bộ (chia nhóm), replay `worker-stock-reservation`, `worker-flash-sale`, và hồi quy mọi worker cũ dùng `inbox`; gói mới chạy thêm trên Postgres Debian như CI. Đột biến ≥ 20 chỗ, tập trung vào điều kiện trạng thái, thứ tự Redis/COMMIT và khoá.
- [x] **Step 3:** Một reviewer độc lập đọc toàn bộ diff cùng Review Focus; sửa một lượt, mỗi sửa có test đỏ trước.
- [x] **Step 4:** **DỪNG**, xin duyệt commit: `feat(sp5): consumer trả kho khi huỷ đơn`, `feat(sp5): bộ chạy lịch chiến dịch và phần đo đạc`, `test(sp5): replay việc chạy ngầm flash sale` (chưa bật worker nào).

### Task 7: Sổ, script thử trên dev, runbook

**Files:** `docs/intentional-diffs.md`, `docs/nest-bugs.md`, `scripts/vong-chien-dich-5l2.mjs`, `docs/runbook-sp5-lat2.md`

- [x] **Step 1: ID-047:** lịch đọc từ DB thay job BullMQ. Khác thấy được: bước hỏng được làm lại tới khi xong thay vì bỏ sau 3 lần; Redis mất dữ liệu trước giờ mở thì nạp lại; Redis hỏng lúc kết thúc thì kho vẫn chốt, dọn sau; lượt phát vé tính đều từ giờ mở; gọi người khỏi phòng chờ và phát vé là một lệnh nên không ai mất chỗ. **ID-048** (thêm khi làm, duyệt 2026-12-26): Go khai `orders.dlq`, vì `orders.dlx` của Nest không gắn hàng đợi nào nên tin trả kho hỏng bị bỏ.
- [x] **Step 2: NB** (NB-166 không cấp: chỗ đó Go đã sửa, thành ID-047):

| Mã | Lỗi giữ nguyên |
|---|---|
| NB-167 | Redis mất dữ liệu khi đang bán: chiến dịch ngừng bán tới giờ kết thúc |
| NB-168 | số đo của chiến dịch đã hết còn trên `/metrics` tới khi khởi động lại |
| NB-169 | trả kho lần hai cho cùng đơn và SKU vẫn trừ `reserved_stock`: khoá idempotency chỉ chặn dòng ledger. Chỉ gặp khi tin không có id |

- [x] **Step 3: `vong-chien-dich-5l2.mjs`:** tạo chiến dịch trên dev bằng ADMIN (mượn 5 suất của một SKU, mở sau 5 phút rưỡi, bán 3 phút), cho 3 tài khoản thử vào phòng chờ, một người mua rồi huỷ, để chiến dịch kết thúc. Kiểm ở mỗi mốc: trạng thái, ba số kho, vé, sự kiện nhận được qua `socket.io-client` nối pod Nest dev, khoá Redis còn lại; so Go với Nest cho danh sách và chi tiết lúc `ACTIVE` (nợ của lát 1). Có `--thu` chỉ kiểm điều kiện, và vòng `don` riêng cho một đơn thường. Thử script trên hạ tầng tạm trước.
- [x] **Step 4: Runbook.** Điều kiện: không có chiến dịch `SCHEDULED`, `PRE_WARMING`, `ACTIVE`. Thứ tự, để Nest chỉ khởi động lại một lần:
  1. Go bật thêm `stock-reservation`; hai bên cùng nhận tin trên một queue, khử trùng chung.
  2. Nest thêm `stock-reservation,flash-sale,flash-sale-metrics` vào `NEST_WORKERS_OFF`.
  3. Go bật thêm `flash-sale,flash-sale-metrics` (Nest tắt trước, để không bao giờ có hai bên cùng phát vé).
  4. `vong-chien-dich-5l2.mjs don`, rồi `chien-dich`.

  Câu chốt: đơn `CANCELLED` trong cửa sổ cắt mà không có dòng ledger `RELEASE` (đơn thường) = 0; bất biến ba số kho; `flash_sale_reserved` = 0 khi không có chiến dịch nào từ `DRAFT` tới `ACTIVE`, trừ SKU seed `5b1b0000-0000-7000-8000-000000000304` luôn giữ 2; DLQ không tăng. Đo trên dev 2026-12-26 trước khi cắt: 33.403 đơn đã huỷ, 0 đơn thiếu `RELEASE`, 0 số âm.
  Lùi: `stock-reservation` lùi lúc nào cũng được (bật Nest trước, tắt Go sau). `flash-sale` chỉ lùi khi không còn chiến dịch đang hẹn hay đang mở.
  Cảnh báo `FlashSaleOversell`, `FlashSaleQueueDepthHigh` đọc hai metric này: Prometheus phải scrape Go (ID-022).
- [x] **Step 5:** **DỪNG**, xin duyệt commit docs và push. Cắt trên dev xin duyệt riêng. (Cắt 2026-12-26, `docs/cutover-log.md`.)
- [x] **Step 6:** Chiến dịch thử trên dev bằng ADMIN, xin duyệt riêng. (2026-12-26, mọi bước đạt, `docs/cutover-log.md`.)
