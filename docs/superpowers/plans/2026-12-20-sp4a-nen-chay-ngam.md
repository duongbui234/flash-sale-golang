# SP4a — Nền chạy ngầm: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port 10 worker chạy ngầm không đụng tiền (outbox publisher, 2 cron dọn, 4 consumer, 3 cron) sang Go, khớp Nest `475ac71`, qua cổng replay offline và bộ test RabbitMQ thật.

**Architecture:** Lớp mỏng tự viết: `platform/mq` (publisher confirm + bảng topology), `platform/inbox` (consumer base kiểu BaseConsumer), `platform/cron` (robfig/cron/v3 + khoá advisory/Redis), `platform/worker` (tên worker + bật tắt qua `GO_WORKERS_ON`). Mỗi worker nằm trong module chủ của bảng nó ghi (ADR-004), chạy trong binary `cmd/api`. Kiểm bằng replay mức handler (mở rộng replaydiff + p-offline) và một bộ test RabbitMQ thật trong CI.

**Tech Stack:** Go, pgx/v5 + sqlc, `github.com/rabbitmq/amqp091-go` (đã có), `github.com/robfig/cron/v3` (mới), go-redis v9, `platform/breaker`, `platform/es`, `platform/storage`; Node (p-offline.mjs) cho phía Nest.

**Spec:** [`docs/superpowers/specs/2026-12-20-sp4-trading-design.md`](../specs/2026-12-20-sp4-trading-design.md) (gọi tắt "spec", trích `§x`). Đọc spec trước task nào cũng vậy.

## Global Constraints

- Oracle Nest: repo `duongbui234/flash-sale`, commit `475ac71` (QĐ4-4). Đường dẫn Nest tính từ `backend/src/`.
- **Task 0 (đợi R1) phải xong trước mọi task khác** (spec §10 R1): R1 sửa cùng route move category, module search, `platform/outbox`, `db/ownership.yaml`.
- Không đổi DDL; Prisma giữ DDL (R2). Không `time.Now()` trong code domain: `clock.NowUTC()` hoặc `NOW()` phía Postgres đúng như câu Nest.
- Port nguyên hành vi Nest, kể cả NB-015 (QĐ4-10). Không thêm sai khác cố ý nào vào `docs/intentional-diffs.md`.
- 10 tên worker, dùng chung hai bên: `outbox-publisher`, `outbox-cleanup`, `idempotency-cleanup`, `review-aggregation`, `product-view`, `search-sync`, `search-category-moved`, `search-log-partition`, `search-popular`, `file-gc`.
- Chuỗi `consumer` trong `platform.processed_events` = `consumerName` Nest: `review.aggregation`, `product-view`, `search-sync-product`, `search-category-moved`.
- Khoá: `hashtext('outbox-cleanup-cron')`, `hashtext('idempotency-cleanup-cron')` qua `pg_try_advisory_xact_lock` **hash phía server**; Redis `cron:file-garbage-collector` TTL 600 s NX.
- Prefetch 10 mỗi channel consumer. Consumer lỗi ⇒ `Nack(requeue=false)`, không thử lại.
- Biến env: `GO_WORKERS_ON` (Go, mặc định rỗng), `NEST_WORKERS_OFF` (Nest, mặc định rỗng); tên lạ ⇒ không khởi động.
- Cổng replay: consumer/publisher ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff; cron: đủ biến thể mốc spec §6.2, mỗi biến thể ≥ 5 cặp, 0 diff (spec §6.4).
- Commit: thẳng `master`, author và committer `duongbui234 <buiducduong2342000@gmail.com>`, **không** `Co-Authored-By`, không `Claude-Session`. `git pull --rebase` trước mỗi push, không force-push (R1 và luồng khác cùng đẩy master).
- Claude không đụng dev; mọi bước cắt dev là của chủ dự án (Task 15 chỉ viết runbook).

## Review Focus

1. **Quãng chạy chồng Nest + Go trên cùng queue:** message đã được Nest xử lý (dòng `processed_events` với chuỗi consumer Nest) tới Go thì Go ack và bỏ qua. Test: Task 3 `TestXuLy_DongCuaNestDaCo_BoQua`.
2. **Broker mất kết nối giữa nhịp publisher:** publish trả lỗi ngay, transaction không giữ khoá dòng quá breaker timeout, event về nhánh retry. Test: Task 2 `TestPublish_MatKetNoi_TraLoiNgay`, Task 13 mục 5.
3. **Đổi tháng ở biên múi giờ:** cron partition chạy 2027-01-01 01:00 giờ VN (= 2026-12-31T18:00Z) tạo đúng tên bảng Nest tạo (`search_log_2027_01`, vì Nest tính theo UTC của lúc chạy: tháng UTC là 12 ⇒ tháng kế = 2027-01). Test: Task 10 `TestThangDich_BienMuiGio`.
4. **Message không có `x-event-id` lẫn `messageId`:** xử lý luôn, không ghi `processed_events`, log warning. Test: Task 3 `TestXuLy_KhongCoEventID_XuLyKhongKhuTrung`.
5. **Payload jsonb có số lớn / số thập phân:** body AMQP Go khớp `JSON.stringify` của Nest theo D12 (lá số chính xác). Test: Task 5 `TestThanAMQP_SoLon_KhopNest` dùng payload `{"n": 12345678901234567, "p": "100.0000"}` (số nguyên vượt 2^53 thì Nest làm tròn: Go phải ra đúng giá trị Nest ra, ghi trong test giá trị Nest chụp được từ p-offline).

---

### Task 0: Đợi R1 merge

**Files:** không.

- [ ] **Step 1:** `git pull --rebase origin master`. Kiểm `git log --oneline origin/master` có commit của R1 (mục "bắt kịp Nest") và `internal/catalog/category` đã ghi outbox `search.category_moved` khi move: `grep -rn "category.moved\|category_moved" internal/catalog/category`. Không có ⇒ **dừng**, báo chủ dự án.
- [ ] **Step 2:** `make test` xanh trên master đó.

### Task 1: `platform/worker` — tên worker và `GO_WORKERS_ON`

**Files:**
- Create: `internal/platform/worker/worker.go`, `internal/platform/worker/worker_test.go`
- Modify: `internal/platform/config/config.go` (field `WorkersOn []string`, đọc `GO_WORKERS_ON`)
- Test: `internal/platform/config/config_test.go`

**Interfaces:**
- Produces:
```go
package worker
const (
    OutboxPublisher = "outbox-publisher"; OutboxCleanup = "outbox-cleanup"; IdempotencyCleanup = "idempotency-cleanup"
    ReviewAggregation = "review-aggregation"; ProductView = "product-view"; SearchSync = "search-sync"
    SearchCategoryMoved = "search-category-moved"; SearchLogPartition = "search-log-partition"
    SearchPopular = "search-popular"; FileGC = "file-gc"
)
var TatCa = []string{ /* 10 tên trên, theo thứ tự cắt spec §7.2 */ }
func PhanTich(s string) ([]string, error) // tách dấu phẩy, bỏ khoảng trắng, bỏ phần tử rỗng; tên lạ ⇒ lỗi nêu tên
type Worker struct {
    Ten  string
    Chay func(ctx context.Context) error // khởi động, không chặn
    Dung func(ctx context.Context) error // pha 1: ngừng nhận việc mới
    Cho  func(ctx context.Context) error // pha 2: chờ việc đang chạy
}
```
- `config.Config.WorkersOn []string`

- [ ] **Step 1: Test** `TestPhanTich`: `""`→`[]`, `" outbox-publisher , file-gc,"`→`["outbox-publisher","file-gc"]`, `"outbox-publish"`→ lỗi chứa `outbox-publish`, trùng tên ⇒ giữ một. `TestLoad_GoWorkersOnTenLa_Loi` (config): `GO_WORKERS_ON=abc` ⇒ `Load()` lỗi.
- [ ] **Step 2:** `go test ./internal/platform/worker/ ./internal/platform/config/ -run 'PhanTich|GoWorkersOn' -count=1` → FAIL.
- [ ] **Step 3:** Viết `PhanTich`, `TatCa`, `Worker`; `Load()` gọi `worker.PhanTich(os.Getenv("GO_WORKERS_ON"))`.
- [ ] **Step 4:** Chạy lại → PASS; `go test ./test/arch/ -count=1` xanh.
- [ ] **Step 5: Commit** `feat(sp4a): platform/worker và GO_WORKERS_ON`.

### Task 2: `platform/mq` — Publisher confirm và bảng topology

**Files:**
- Create: `internal/platform/mq/publisher.go`, `internal/platform/mq/topology.go`, `internal/platform/mq/publisher_test.go`, `internal/platform/mq/topology_test.go`
- Modify: `internal/platform/mq/mq.go` (gỡ comment "KHÔNG publisher…"; thêm `func (c *Conn) Channel() (*amqp.Channel, error)` trả channel mới trên connection hiện tại, `ErrMatKetNoi` khi `!connected`)

**Interfaces:**
- Produces:
```go
var ErrMatKetNoi = errors.New("mq: mất kết nối")
type TinNhan struct {
    Exchange, RoutingKey string
    Body                 []byte
    MessageID, Type      string
    Timestamp            time.Time            // ghi giây Unix
    Headers              amqp.Table           // x-aggregate-type, x-aggregate-id, x-event-id
}
type Publisher struct{ /* channel confirm, mutex */ }
func (c *Conn) NewPublisher() (*Publisher, error)
func (p *Publisher) Publish(ctx context.Context, m TinNhan) error // persistent; chờ confirm; !connected ⇒ ErrMatKetNoi ngay; nack ⇒ lỗi
type Exchange struct{ Ten, Loai string; Durable bool }
type Queue struct{ Ten string; Durable bool; Args amqp.Table }
type Binding struct{ Queue, Exchange, RoutingKey string }
var Exchanges []Exchange // chép messaging/topology.ts RABBITMQ_EXCHANGES
var DLQs []Queue; var DLQBindings []Binding // RABBITMQ_QUEUES
func KhaiTopology(ch *amqp.Channel) error
```

- [ ] **Step 1: Test** `TestPublish_MatKetNoi_TraLoiNgay`: Conn giả `connected=false` ⇒ `Publish` trả `ErrMatKetNoi` trong < 50 ms. `TestTinNhan_ThuocTinh`: hàm thuần `thuocTinh(m) amqp.Publishing` ra `DeliveryMode=2`, `MessageId`, `Type`, `Timestamp` cắt giây, `ContentType="application/json"` **[kiểm Golevelup đặt gì: đọc `@golevelup/nestjs-rabbitmq` trong node_modules của Nest và ghi giá trị vào test]**, headers nguyên. `TestTopology_KhopNest`: bảng `Exchanges`/`DLQs` so với fixture `testdata/topology-475ac71.json` sinh bằng script ở Step 3.
- [ ] **Step 2:** `go test ./internal/platform/mq/ -count=1 -short` → FAIL.
- [ ] **Step 3:** Viết `scripts/probe/p-topology.mjs` đọc `dist/modules/messaging/topology.js` của Nest `475ac71` và in JSON exchange/queue/binding; chạy, lưu `internal/platform/mq/testdata/topology-475ac71.json`. Viết `publisher.go`, `topology.go`.
- [ ] **Step 4:** Chạy lại → PASS.
- [ ] **Step 5: Commit** `feat(sp4a): mq publisher confirm và topology`.

### Task 3: `platform/inbox` — consumer base

**Files:**
- Create: `internal/platform/inbox/inbox.go`, `internal/platform/inbox/chay.go`, `internal/platform/inbox/inbox_integration_test.go`, `internal/platform/inbox/inbox_test.go`, `db/query/platform/inbox.sql`
- Modify: `internal/platform/platformdb/*` (sqlc sinh lại)

**Interfaces:**
- Consumes: `mq.Conn.Channel()`, `worker.Worker`.
- Produces:
```go
type TinNhanDen struct{ Body []byte; MessageID string; Headers amqp.Table }
type KetQua int // const Ack KetQua = iota; Nack
type Consumer struct {
    TenNest    string // processed_events.consumer, vd "review.aggregation"
    Queue      string
    Exchange   string
    RoutingKey string
    QueueArgs  amqp.Table // đúng queueOptions Nest (x-dead-letter-exchange, …)
    Durable    bool
    Handler    func(ctx context.Context, tx pgx.Tx, body []byte) error
}
func EventID(m TinNhanDen) (string, bool) // header x-event-id (chuỗi) ưu tiên, rồi MessageID
func XuLy(ctx context.Context, pool *pgxpool.Pool, c Consumer, m TinNhanDen, log *slog.Logger) KetQua
func NewWorker(ten string, conn *mq.Conn, pool *pgxpool.Pool, cs []Consumer, drain *lifecycle.DrainTracker, log *slog.Logger) worker.Worker
```
- SQL `-- name: DanhDauDaXuLy :one` = `INSERT INTO platform.processed_events (event_id, consumer) VALUES ($1, $2) ON CONFLICT DO NOTHING RETURNING event_id` (không conflict target, spec §3.2). Cột khác (`processed_at`) để mặc định DB nếu Nest cũng để mặc định — đọc `processed-event.service.ts:24-30` và chép đúng cột Nest ghi.

- [ ] **Step 1: Test (integration, PG thật qua `testdb.TaoDatabaseCoSchema`):**
  - `TestXuLy_LanDau_ChayHandler_Ack`: handler được gọi một lần, có 1 dòng `processed_events(event_id, consumer)`.
  - `TestXuLy_DongCuaNestDaCo_BoQua`: chèn trước dòng `('e1','review.aggregation')` ⇒ `Ack`, handler không chạy.
  - `TestXuLy_HandlerLoi_RollbackNack`: handler ghi một bảng rồi trả lỗi ⇒ `Nack`, bảng không đổi, không có dòng `processed_events`.
  - `TestXuLy_KhongCoEventID_XuLyKhongKhuTrung`: không header, không MessageID ⇒ handler chạy, `Ack`, 0 dòng `processed_events`.
  - Unit `TestEventID`: header chuỗi thắng MessageID; header không phải chuỗi ⇒ dùng MessageID; cả hai rỗng ⇒ `("", false)`.
- [ ] **Step 2:** `go test ./internal/platform/inbox/ -count=1` → FAIL.
- [ ] **Step 3:** Viết SQL, `make sqlc`, `XuLy` (tx → `DanhDauDaXuLy` → `ErrNoRows` ⇒ commit, Ack → handler → lỗi ⇒ rollback, Nack → commit, Ack). `NewWorker`: mỗi `Consumer` một channel, `Qos(10)`, `QueueDeclare(Queue, Durable, false, false, false, QueueArgs)`, `QueueBind`, `Consume` với consumer tag riêng; `Dung` = `Cancel` mọi tag; `Cho` = `drain.AwaitDrain("consumer:"+ten)`.
- [ ] **Step 4:** Chạy lại → PASS; `make sqlc-drift` xanh.
- [ ] **Step 5: Commit** `feat(sp4a): platform/inbox consumer base`.

### Task 4: `platform/cron` — lịch và khoá

**Files:**
- Create: `internal/platform/cron/cron.go`, `internal/platform/cron/khoa.go`, `internal/platform/cron/cron_test.go`, `internal/platform/cron/khoa_integration_test.go`
- Modify: `go.mod`, `go.sum` (`github.com/robfig/cron/v3`)

**Interfaces:**
- Produces:
```go
type Job struct {
    Ten      string         // tên worker
    BieuThuc string         // 6 trường có giây, vd "* * * * * *", "0 0 * * * *", "0 0 1 1 * *"
    Loc      *time.Location // nil ⇒ UTC
    Chay     func(ctx context.Context)
}
func NewWorker(j Job, drain *lifecycle.DrainTracker, log *slog.Logger) worker.Worker // Dung: ngừng nhịp mới; Cho: chờ nhịp đang chạy
func KhoaAdvisoryTx(ctx context.Context, tx pgx.Tx, ten string) (bool, error) // SELECT pg_try_advisory_xact_lock(hashtext($1))
func KhoaRedis(ctx context.Context, rdb *goredis.Client, key string, ttl time.Duration) (bool, error) // SET key 1 EX ttl NX
```
- Biểu thức Nest đổi sang 6 trường: `EVERY_SECOND`=`* * * * * *`, `EVERY_HOUR`=`0 0 * * * *`, `'0 1 1 * *'`=`0 0 1 1 * *`, `'0 2 * * *'`=`0 0 2 * * *`.

- [ ] **Step 1: Test:** `TestJob_LichGioVN`: với đồng hồ giả, job `0 0 2 * * *` Loc `Asia/Ho_Chi_Minh` chạy lúc `19:00Z` ngày trước. `TestJob_DungThiKhongNhipMoi`. `TestKhoaAdvisoryTx_HaiTx` (integration): tx A giữ ⇒ tx B nhận `false`; A commit ⇒ tx C nhận `true`; câu SQL chứa `hashtext(` (đọc qua `pg_stat_statements` không cần: kiểm bằng `SELECT pg_try_advisory_xact_lock(hashtext('outbox-cleanup-cron'))` ở tx khác trả `false` khi A đang giữ qua helper). `TestKhoaRedis_NX` (testredis DB 15): lần một `true`, lần hai `false`, TTL ≈ 600 s.
- [ ] **Step 2:** `go test ./internal/platform/cron/ -count=1` → FAIL.
- [ ] **Step 3:** Viết. Hành vi chồng nhịp: chép Nest (đo bằng p-offline ở Task 5 nếu cần; mặc định `cron.SkipIfStillRunning` và ghi kết luận vào comment đầu file).
- [ ] **Step 4:** PASS.
- [ ] **Step 5: Commit** `feat(sp4a): platform/cron lịch và khoá`.

### Task 5: Harness replay worker (Go + Nest)

**Files:**
- Modify: `test/golden/offline.go` (type mới), `test/shadow/replaydiff/chay.go`, `test/shadow/replaydiff/ben.go`, `scripts/probe/p-offline.mjs` (bảng `MODULE` thêm `worker-<tên>`, cổng điều khiển `/worker`, bộ ghi AMQP/ES giả)
- Create: `test/shadow/replaydiff/worker.go`, `test/shadow/replaydiff/ghilenh.go`, `test/shadow/replaydiff/worker_test.go`, `scripts/probe/sinh-muc-sp4a.mjs`
- Modify: `docs/ignore-list.md` (cột do `NOW()` Postgres ghi; thứ tự key/khoảng trắng body AMQP/ES — spec §6.1)

**Interfaces:**
- Consumes: `inbox.XuLy`, `cron.Job.Chay`, `mq.TinNhan`.
- Produces:
```go
// test/golden
type BuocWorker struct {
    Loai       string          `json:"loai"` // "message" | "nhip"
    Worker     string          `json:"worker"`
    Queue      string          `json:"queue,omitempty"`
    RoutingKey string          `json:"routingKey,omitempty"`
    Payload    json.RawMessage `json:"payload,omitempty"`
    MessageID  *string         `json:"messageId,omitempty"`
    Headers    map[string]any  `json:"headers,omitempty"`
    MsDongHo   int64           `json:"msDongHo"`
    BrokerTuChoi bool          `json:"brokerTuChoi,omitempty"` // publisher: bộ ghi AMQP trả lỗi
    MatKetNoi    bool          `json:"matKetNoi,omitempty"`
    ESTraVe      json.RawMessage `json:"esTraVe,omitempty"`     // response ES giả
    Seed       string          `json:"seed,omitempty"`        // file seed SQL tương đối giờ DB
}
// replaydiff
type BanGhiAMQP struct{ Exchange, RoutingKey string; Body json.RawMessage; MessageID, Type string; Headers map[string]any }
type BanGhiES struct{ Method, Path string; Body json.RawMessage }
type ThaoTacS3 struct{ Method, Key string }                       // S3Gia (s3gia.go) thêm nhật ký thao tác
type KetQuaWorker struct{ Ack bool; AMQP []BanGhiAMQP; ES []BanGhiES; S3 []ThaoTacS3 }
type BenWorker interface { Ben; GuiWorker(ctx context.Context, b golden.BuocWorker) (KetQuaWorker, error) }
func DocMucWorker(file string) ([]BienTheWorker, error)
func ChayWorker(ctx context.Context, n, g BenWorker, st NoiTrangThai, ds []BienTheWorker, toiThieu, toiThieuBienThe int) (BangKetQua, error)
func SoThan(n, g json.RawMessage) string // D12: cấu trúc + lá tuyệt đối đúng kiểu; "" = khớp
```
- p-offline: `--module worker-<tên>` dựng consumer/service THẬT của Nest; `AmqpConnection` giả có `connected` và `publish()` ghi `{exchange, routingKey, body: Buffer→JSON, options}`; client ES giả ghi request, trả `esTraVe`; bước `message` gọi method handler với `{content, properties:{messageId, headers}}`, trả `undefined`⇒ack, `Nack`⇒nack; bước `nhip` gọi method `@Cron`.

- [ ] **Step 1: Test:** `TestSoThan`: `{"a":1,"b":"x"}` vs `{"b":"x","a":1}` ⇒ khớp; `1` vs `"1"` ⇒ lệch; `"100.0000"` vs `"100"` ⇒ lệch; `null` vs thiếu key ⇒ lệch. `TestChayWorker_DemCap`: 3 biến thể × 5 cặp với `toiThieuBienThe=5` qua, 4 cặp ⇒ lỗi cổng.
- [ ] **Step 2:** `go test ./test/shadow/replaydiff/ -run 'SoThan|ChayWorker' -count=1 -short` → FAIL.
- [ ] **Step 3:** Viết phía Go và phía Nest. Dump trạng thái dùng lại `NoiTrangThai` (mọi bảng + số dòng, `ChuanRedis`). Chuẩn hoá cột `NOW()` theo danh sách trong `docs/ignore-list.md` (mỗi cột một dòng, lý do).
- [ ] **Step 4:** PASS. Chạy thử với một mục `nhip` của `search-popular` trên DB rỗng: hai bên cùng `SET` key rỗng `[]` ⇒ 0 diff.
- [ ] **Step 5: Commit** `test(sp4a): replaydiff bước message/nhip, bộ ghi AMQP/ES`.

### Task 6: `wire_workers` — bật worker theo cờ, tắt máy 3 pha

**Files:**
- Create: `cmd/api/wire_workers.go`, `cmd/api/wire_workers_test.go`
- Modify: `cmd/api/main.go` (gọi `dungWorkers` sau `buildRouter`; đăng ký pha 1 `workers-stop`, pha 2 `workers-drain` trước `drain-http`; pha 3 giữ `mq-close`)

**Interfaces:**
- Consumes: `worker.Worker`, `config.WorkersOn`, các constructor worker của Task 7–12 (đăng ký dần; task đó thêm một dòng vào bảng).
- Produces: `func dungWorkers(d routerDeps, bat []string) ([]worker.Worker, error)` — tra bảng `map[string]func(routerDeps) (worker.Worker, error)`; tên có trong `bat` mà bảng chưa có ⇒ lỗi boot.

- [ ] **Step 1: Test** `TestDungWorkers_Rong_KhongGiChay`; `TestDungWorkers_TenChuaDangKy_Loi`; `TestShutdown_WorkerDungTruocHTTP` (thứ tự hook: `workers-stop` ở pha 1, `workers-drain` ở pha 2).
- [ ] **Step 2:** FAIL. **Step 3:** Viết; topology (`mq.KhaiTopology`) chạy một lần khi có ≥ 1 worker cần MQ. **Step 4:** PASS, `go test ./cmd/api/ -count=1 -short`.
- [ ] **Step 5: Commit** `feat(sp4a): bật worker theo GO_WORKERS_ON`.

### Task 7: `outbox-publisher` và `outbox-cleanup`

**Files:**
- Create: `internal/platform/outbox/publisher.go`, `internal/platform/outbox/cleanup.go`, `internal/platform/outbox/exchange.go`, `internal/platform/outbox/publisher_integration_test.go`, `test/golden/offline/worker-outbox-publisher.muc.jsonl`, `test/golden/offline/worker-outbox-cleanup.muc.jsonl`
- Modify: `db/query/platform/outbox.sql` (`ChonSuKienCho :many`, `DanhDauDaPhat :exec` với `id = ANY($1::bigint[])` **[kiểu id theo `models.go`]**, `GhiThatBai :exec`, `XoaSuKienCu :execrows`), `internal/platform/outbox/outbox.go` (sửa comment đầu file), `cmd/api/wire_workers.go`

**Interfaces:**
- Consumes: `mq.TinNhan`, `cron.Job`, `cron.KhoaAdvisoryTx`, `breaker`.
- Produces:
```go
type NoiPhat interface{ Publish(ctx context.Context, m mq.TinNhan) error } // *mq.Publisher thoả
func ExchangeCua(aggregateType string) string // bảng AGGREGATE_EXCHANGE_MAP của HEAD, fallback "orders.events"
type Publisher struct{ /* pool, NoiPhat, breaker, log, now */ }
func NewPublisher(pool *pgxpool.Pool, p NoiPhat, br *breaker.Breaker, log *slog.Logger) *Publisher
func (p *Publisher) MotNhip(ctx context.Context) (daPhat, thatBai int, err error)
func DonDep(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) (int64, error) // outbox-cleanup một nhịp
```
- Giá trị spec §4.1–§4.2: `LIMIT 100`; retry `n²` giây; `last_error = 'AMQP publish returned false'`; `>= max_retries` ⇒ `FAILED`; breaker `rabbitmq-publish` timeout 2 s, ngưỡng lỗi 30 %, volume 10 + 3 lần thử 200 ms→2 s jitter (đọc `resilience.config.ts` để chép đủ khoá); xoá `PUBLISHED` cũ hơn 7 ngày.

- [ ] **Step 1: Test (integration):**
  - `TestMotNhip_PhatCaLo_MotUpdate`: 3 dòng PENDING ⇒ NoiPhat giả nhận đúng 3 `TinNhan` (exchange theo `ExchangeCua`, `MessageID` = id, header `x-event-id` = id), cả 3 thành `PUBLISHED` cùng `published_at`.
  - `TestMotNhip_ThatBai_ThuLai`: NoiPhat trả lỗi ⇒ `retry_count=1`, `PENDING`, `next_retry_at = NOW()+1s` (±1 s), `last_error` đúng chuỗi; `retry_count = max_retries-1` ⇒ `FAILED`.
  - `TestMotNhip_NextRetryTuongLai_KhongChon`; `TestMotNhip_101Dong_ChiLay100`.
  - `TestThanAMQP_SoLon_KhopNest` (Review Focus 5).
  - `TestExchangeCua`: mọi aggregateType của HEAD gồm `SEARCH_SYNC`; loại lạ ⇒ `orders.events`.
  - `TestDonDep_KhoaDangGiu_BoQua`, `TestDonDep_MocBayNgay`.
- [ ] **Step 2:** FAIL. **Step 3:** Viết (cả lô publish tuần tự chờ confirm → một `DanhDauDaPhat` cho id thành công → `GhiThatBai` từng id lỗi, cùng tx). Comment đầu `publisher.go` ghi cửa sổ phát lại tối đa 100, giữ nguyên Nest (spec §4.1). Đăng ký hai worker vào `wire_workers.go`.
- [ ] **Step 4:** PASS. Sinh mục bằng `node scripts/probe/sinh-muc-sp4a.mjs outbox-publisher` và `outbox-cleanup` (biến thể spec §6.2), chạy `go test ./cmd/api/ -run 'ReplayWorker/outbox' -count=1` → ≥ 100 cặp (publisher), đủ biến thể mốc (cleanup), 0 diff.
- [ ] **Step 5: Commit** `feat(sp4a): outbox publisher và cleanup`.

### Task 8: `idempotency-cleanup`

**Files:** Create `internal/platform/idempotency/cleanup.go`, `cleanup_integration_test.go`, `test/golden/offline/worker-idempotency-cleanup.muc.jsonl`; Modify `db/query/platform/idempotency.sql` (`XoaKeyHetHan :execrows` = `DELETE … WHERE expires_at < NOW()`), `cmd/api/wire_workers.go`.

**Interfaces:** Produces `func DonDep(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) (int64, error)`.

- [ ] **Step 1: Test** `TestDonDep_ExpiresAtBien` (±1 s), `TestDonDep_KhoaDangGiu_BoQua`.
- [ ] **Step 2–4:** FAIL → viết → PASS; replay đủ biến thể, 0 diff.
- [ ] **Step 5: Commit** `feat(sp4a): idempotency cleanup`.

### Task 9: `review-aggregation`

**Files:** Create `internal/catalog/review/tonghop.go`, `tonghop_consumer.go`, `tonghop_integration_test.go`, `test/golden/offline/worker-review-aggregation.muc.jsonl`; Modify `db/query/catalog/review.sql` (khoá `FOR UPDATE` và các UPDATE của `review-aggregation.service.ts`), `cmd/api/wire_workers.go`.

**Interfaces:**
- Consumes: `inbox.Consumer`, `outbox.Ghi` (event `rating.aggregated`, aggregateType `Product`).
- Produces: `func ConsumerTongHop(m *Module) []inbox.Consumer` — 4 consumer, `TenNest = "review.aggregation"`, queue `review.aggregation.{created,edited,removed,status}.q`, exchange `review.events`, `QueueArgs{"x-dead-letter-exchange": "review.events.dlx"}` + đủ option khác Nest khai.

- [ ] **Step 1: Test** mỗi handler một test integration so cột rating sau xử lý với giá trị tính tay từ `review-aggregation.service.ts` (`applyCreate` rating 5 trên product rỗng ⇒ `review_count=1`, `avg_rating=5.00` (đúng scale cột), `star_distribution` đúng dạng jsonb Nest); và một dòng outbox `rating.aggregated` payload đúng `review-event.dispatcher.ts:135`.
- [ ] **Step 2–4:** FAIL → viết → PASS; replay ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff.
- [ ] **Step 5: Commit** `feat(sp4a): consumer review.aggregation`.

### Task 10: `product-view` — phía ghi và 9 queue

**Files:** Create `internal/catalog/productview/ghi.go`, `consumer.go`, `ghi_integration_test.go`, `test/golden/offline/worker-product-view.muc.jsonl`; Modify `db/query/catalog/productview.sql` (thêm `RebuildProductView` chép nguyên `product-view/helpers/product-view-sql.ts`, `MarkProductViewDeleted`, hai UPDATE nhanh của `applyRatingUpdate`/`applyStockUpdate`), `cmd/api/wire_workers.go`.

**Interfaces:**
- Produces:
```go
type Ghi struct{ /* pool, now */ }
func NewGhi(pool *pgxpool.Pool, now func() time.Time) *Ghi
func (g *Ghi) RebuildTx(ctx context.Context, tx pgx.Tx, productID uuid.UUID) error
func (g *Ghi) MarkDeletedTx(ctx context.Context, tx pgx.Tx, productID uuid.UUID) error
func (g *Ghi) ApDiem(ctx context.Context, productID uuid.UUID, avg decimal.NullDecimal, count int32) error // applyRatingUpdate, có nhánh fallback rebuild
func (g *Ghi) ApTonKho(ctx context.Context, productID uuid.UUID) error                                    // applyStockUpdate
func Consumers(g *Ghi) []inbox.Consumer // 9 consumer, TenNest "product-view", queue/exchange/DLX như product-view.consumer.ts:107-229
```

- [ ] **Step 1: Test:** `TestRebuild_KhopNest`: seed product + sku + flash item, `RebuildTx` ⇒ dòng `catalog.product_view` bằng golden dump chụp từ Nest (p-offline `nhip`/`message` một lần, lưu `testdata/`); `TestRebuild_GhiOutboxProductViewUpdated` cùng tx; `TestCampaignActivated_RebuildMoiProduct`; `EXPLAIN` đường backfill không seq scan toàn bảng khi có `productID` (spec §4.4, §7.7 spec tổng).
- [ ] **Step 2–4:** FAIL → viết → PASS; replay ≥ 100 cặp, mỗi biến thể ≥ 5 (9 routing key × hợp lệ/thiếu trường/id lạ/gửi lại), 0 diff.
- [ ] **Step 5: Commit** `feat(sp4a): product-view phía ghi và consumer`.

### Task 11: `search-sync` và `search-category-moved`

**Files:** Create `internal/search/dongbo.go`, `dongbo_consumer.go`, `dongbo_test.go`, `test/golden/offline/worker-search-sync.muc.jsonl`, `test/golden/offline/worker-search-category-moved.muc.jsonl`; Modify `internal/search/module.go`, `cmd/api/wire_workers.go`.

**Interfaces:**
- Consumes: `es.Client`, breaker `es-bulk-index` (cấu hình chép `resilience.config.ts`), `outbox.Ghi`.
- Produces:
```go
func (s *Service) UpsertProduct(ctx context.Context, productID uuid.UUID) error  // view thiếu hoặc deleted != 0 ⇒ DeleteProduct
func (s *Service) DeleteProduct(ctx context.Context, productID uuid.UUID) error
func (s *Service) ReindexCategoryBatch(ctx context.Context, categoryID uuid.UUID, cursor *string) (soLuong, daIndex, loi int, cursorSau *string, err error)
func ConsumerDongBo(s *Service) inbox.Consumer        // TenNest "search-sync-product", queue "search.sync.product-view", exchange "product-view.events", DLX "product-view.events.dlx"
func ConsumerCategoryMoved(s *Service) inbox.Consumer // TenNest "search-category-moved", queue "search.sync.category-moved", exchange "search.events", DLX "search.events.dlx"
```
- [ ] **Step 1: Test (ES giả bằng `httptest`):** request upsert/delete/bulk đúng path, index alias và body như `search-sync.service.ts`; category-moved còn lô ⇒ một dòng outbox `category.moved` payload `{"categoryId":…, "cursor":…}`, aggregateType `SEARCH_SYNC` **[đúng chuỗi hằng Nest]**; hết lô ⇒ không ghi.
- [ ] **Step 2–4:** FAIL → viết → PASS; replay mỗi consumer ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff (so nhật ký ES).
- [ ] **Step 5: Commit** `feat(sp4a): consumer search-sync và search-category-moved`.

### Task 12: `search-log-partition`, `search-popular`, `file-gc`

**Files:** Create `internal/search/partition.go`, `partition_test.go`, `internal/search/popular_cron.go`, `internal/platform/storage/gc.go`, `gc_integration_test.go`, ba file `test/golden/offline/worker-{search-log-partition,search-popular,file-gc}.muc.jsonl`; Modify `internal/search/store_dynamic.go` (DDL partition qua `identQuote()`), `db/query/search/*.sql`, `db/query/platform/storage.sql`, `cmd/api/wire_workers.go`.

**Interfaces:**
- Produces:
```go
func ThangDich(luc time.Time) (ten string, tu, den string)           // port nguyên Nest: tháng UTC của luc + 1; "search_log_YYYY_MM", "YYYY-MM-DD"
func (s *Service) XoayPartition(ctx context.Context) error            // ensureNextMonthPartition rồi dropPartitionsOlderThan(90)
func (s *Service) LamMoiPopular(ctx context.Context) error            // dùng lại appredis.Keys.SearchPopularV1() và ttlPopularV1; lỗi ⇒ tăng metric popularRefreshErrors{error_type} như Nest (internal/search/metric.go)
func (s *storage.Service) DonFile(ctx context.Context) (ThongKeGC, error) // khoá Redis, 3 lượt × 200, xoá MinIO rồi DB
```
- Lịch: partition `0 0 1 1 * *` Loc `Asia/Ho_Chi_Minh`; popular `0 0 2 * * *` Loc `Asia/Ho_Chi_Minh`; file-gc `0 0 * * * *`.

- [ ] **Step 1: Test:** `TestThangDich_BienMuiGio` (Review Focus 3: `2026-12-31T18:00Z` ⇒ `search_log_2027_01`, `2027-01-01`, `2027-02-01`), `TestThangDich_ThangMuoiHai` (`2026-12-15Z` ⇒ `search_log_2027_01`), `TestXoaPartitionCu_90Ngay` (integration, mốc ±1 ngày), `TestLamMoiPopular_KhopKeyVaJSON` (byte JSON giống bản `GET /search/popular` đang đọc), `TestDonFile_BaLuot` (s3gia), `TestDonFile_KhoaDangGiu_BoQua`.
- [ ] **Step 2–4:** FAIL → viết → PASS; replay đủ biến thể mốc spec §6.2, mỗi biến thể ≥ 5, 0 diff.
- [ ] **Step 5: Commit** `feat(sp4a): cron partition, popular, file-gc`.

### Task 13: Bộ test RabbitMQ thật và CI

**Files:** Create `test/integration/rabbitmq_sp4a_test.go`, `test/golden/rabbitmq-topology-475ac71.json`, `scripts/probe/p-chup-topology.sh`; Modify `.github/workflows/ci.yml` (service `rabbitmq:3-management-alpine`, env cổng 5672/15672 cho job integration), `Makefile` (`test-int` thêm package nếu cần).

- [ ] **Step 1:** Chụp fixture: `p-chup-topology.sh` khởi động Nest `475ac71` (p-offline hay `node dist/main`) trên RabbitMQ trắng, đọc `/api/queues`, `/api/exchanges`, `/api/bindings` (vhost `/`), lọc trường cấu hình (tên, loại, durable, arguments, binding), lưu JSON đã sắp.
- [ ] **Step 2: Test (skip khi không có `RABBITMQ_URL`, CI có):** `TestTopology_GoKhopNest` (Go khai trên broker trắng, đọc management API, so fixture); `TestTopology_KhaiLaiThamSoNest_KhongPreconditionFailed`; `TestConsumer_LoiVaoDLQ`; `TestConsumer_GuiLai_ProcessedEventsChan`; `TestConsumer_Prefetch10`; `TestPublisher_BrokerTat_TraVeNgay` (dừng container hoặc đóng connection; nhịp xong trong < breaker timeout + 1 s, event còn `PENDING` với `retry_count=1`); `TestShutdown_ChoMessageDangXuLy`.
- [ ] **Step 3:** Chạy 3 lần liên tiếp `go test ./test/integration/ -run 'Topology|Consumer_|Publisher_|Shutdown_Cho' -count=1` → xanh cả 3.
- [ ] **Step 4: Commit** `test(sp4a): bộ test RabbitMQ thật, CI thêm rabbitmq`; push, CI xanh.

### Task 14: Cờ `NEST_WORKERS_OFF` bên Nest

Cần quyền đẩy vào `duongbui234/flash-sale` (luật dừng 8 của spec §0: chỉ commit này đã được duyệt). Không có quyền ⇒ làm Step 1–4 trên bản clone, lưu `git format-patch -1 --stdout > /mnt/project-files/patches/nest-workers-off.patch`, báo chủ dự án, bỏ Step 5.

**Files (repo Nest):** Modify `backend/src/config/env.validation.ts`, `backend/.env.example`, các module có consumer (`review.module.ts`, `product-view.module.ts`, `search.module.ts`), 6 service cron/publisher của bảng spec §2; Create `backend/src/common/workers-off.ts` (`isWorkerOff(name): boolean`, đọc `process.env.NEST_WORKERS_OFF` một lần), test `*.spec.ts` tương ứng.

- [ ] **Step 1: Test (jest):** Joi từ chối `NEST_WORKERS_OFF=abc`, nhận chuỗi rỗng và mọi tên hợp lệ; module có consumer bị tắt không còn provider consumer; cron bị tắt `return` trước truy vấn đầu tiên.
- [ ] **Step 2:** `pnpm --filter backend test -- workers-off` → FAIL. **Step 3:** Viết (consumer: providers tính từ `isWorkerOff` lúc nạp module; cron: dòng đầu hàm `if (isWorkerOff('<tên>')) return;`).
- [ ] **Step 4:** PASS, `pnpm --filter backend build` xanh; với `NEST_WORKERS_OFF` rỗng, chạy lại replay một worker bất kỳ (Task 7) với Nest build từ commit mới ⇒ 0 diff (không đổi hành vi).
- [ ] **Step 5: Commit + push** (repo Nest, nhánh chính, không `Co-Authored-By`): `feat(workers): NEST_WORKERS_OFF tắt từng worker cho strangler`.

### Task 15: Runbook cắt dev và tài liệu

**Files:** Create `docs/runbook-cat-sp4a.md`; Modify `docs/cutover-log.md` (mục "Worker SP4a" có bảng: ngày, worker, commit Go, chiều, quan sát), `db/ownership.yaml` (nếu `test/arch` báo), `docs/superpowers/specs/2026-12-20-sp4-trading-design.md` (mục "Ghi chú sau plan" nếu có điều đổi khi làm).

- [ ] **Step 1:** Viết runbook theo spec §7.2–§7.3: thứ tự 10 worker, mỗi worker: kiểm trước, bật Go trước, tắt Nest sau (báo trước Nest restart làm gián đoạn route còn ở Nest), quan sát một chu kỳ (lệnh xem độ dài queue và DLQ qua management API, câu SQL đếm outbox `PENDING`/`FAILED`), rollback, dòng nhật ký. Ghi ràng buộc: `search-category-moved` sau R1; `file-gc` cần chủ dự án cho xoá MinIO dev; 9 worker trước route tiền đầu tiên của SP4b (QĐ4-9).
- [ ] **Step 2:** `make test` + `go test ./test/arch/ -count=1` xanh.
- [ ] **Step 3: Commit** `docs(sp4a): runbook cắt worker trên dev`; push; CI xanh. Báo chủ dự án: danh sách worker đạt cổng (bảng số cặp), commit, việc của họ (cắt dev theo runbook, quyết MinIO dev).
