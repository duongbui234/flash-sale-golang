# SP4b lát 4 — Thao tác đơn (4 route, 1 cron) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port bốn route huỷ, xác nhận, giao, nhận đơn và cron `order-auto-complete` của Nest `3ed244e` sang Go, 0 diff trên replaydiff, chạy xen kẽ được với Nest trên cùng DB, kèm runbook cắt.

**Architecture:** `order.Chuyen` (lát 3) đã đổi trạng thái đơn trong transaction của bên gọi. Lát này mở nó thêm một đường tự mở transaction (`Chay`) và hai trạng thái còn thiếu: `DELIVERED` ghi `delivered_at`, `COMPLETED` ghi nhận đã bán qua `catalog/stock`. Bốn handler mỏng bọc bằng `idempotency.Service` có sẵn; cron theo khuôn `payment-expiry` (khoá Redis có token, mỗi đơn một transaction).

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, chi, go-redis, robfig/cron; `jsquery`/`jsbody`, `idempotency`, `outbox`, `audit`, `replaydiff`; Node `v24.15.0`. Không thêm gói Go.

**Spec:** [`docs/superpowers/specs/2026-12-24-sp4b-trading-design.md`](../specs/2026-12-24-sp4b-trading-design.md) (§5.5, §5.7, §5.8, §5.9, §6 lát 4, §7, §8, §10).

## Global Constraints

- Oracle: Nest `3ed244e`, `backend/src/modules/{order,stock,idempotency}`. Port nguyên hành vi, kể cả lỗi (Task 5 ghi NB). Lát này **không có** sai khác cố ý mới.
- Không đổi DDL. `routes.yaml` không đổi trong Task 0–5; cắt là phần riêng ở cuối plan.
- Guard cả bốn route: `ProtectedCSRF(JWTLai(), Perm(authz.OrderUpdate))`, rate limit mặc định, không recent-auth; bọc `guard.KhongHuyCtx`.
- Endpoint idempotency dùng chung với Nest từng ký tự: `POST /api/v1/orders/:id/cancel`, `PATCH /api/v1/orders/:id/confirm`, `PATCH /api/v1/orders/:id/ship`, `POST /api/v1/orders/:id/confirm-delivered`. Khoá bắt buộc.
- Khoá Redis dùng chung: `cron:order-auto-complete` (EX 300), `stats:seller:<userId>`. Ledger key `sha256("<orderId>:<skuId>:COMMIT")` hex.
- Đồng hồ: `orders.*`, `order_status_histories.created_at`, `products.updated_at` là đồng hồ app cắt tới ms; `inventories.updated_at` là `NOW()` của DB; `inventory_ledger.created_at` là mặc định của DB. Không `time.Now()` trong code domain.
- Hạn transaction: `pg.HanTxTheoEnv(Env)`.
- Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff. Mọi `go test` gọi thẳng sau khi nạp `.env` đặt `RUN_CROSS_BACKEND=0` ở đầu.
- Theo `AGENTS.md`: commit thẳng `master`, không trailer. Không đưa vào commit `.claude/settings.json`, `docs/phong-van/02-kien-thuc-go.md` và thay đổi của chủ dự án ở `AGENTS.md`.

## Review Focus

1. **Bấm nút hai lần, hay mạng chậm gửi lại:** cùng `Idempotency-Key` trả lại đúng kết quả cũ, đơn chỉ chuyển một lần, chỉ một dòng lịch sử, một sự kiện outbox → Task 3 `TestThaoTac_GuiLai`, Task 4 chuỗi `don-chuoi-*-gui-lai`.
2. **Người mua huỷ đúng lúc IPN báo đã trả tiền:** đơn ra `PAID`, hoặc ra `CANCELLED` kèm dấu cần hoàn; không bao giờ mất dấu tiền đã thu → Task 4 `TestDon_HuyDuaVoiIPN`.
3. **Huỷ đơn đã trả tiền:** luôn có đúng một yêu cầu hoàn `PENDING` của **người mua**, kể cả khi admin bấm huỷ hay hai người cùng bấm → Task 2 `TestChuyen_HuyDonDaTra` (có từ lát 3), Task 3 `TestHuy_DonDaTra_AdminHuy`.
4. **Đơn hoàn tất mà kho không khớp** (`reserved_stock` thiếu): đơn đó giữ nguyên `DELIVERED`, kho không âm, các đơn khác trong lô vẫn hoàn tất → Task 2 `TestBanXong_ThieuGiu`, Task 5 `TestTuHoanTat_MotDonHong_LamTiep`.
5. **Đường dẫn viết hoa hay id rác:** id hoa vẫn chuyển đúng đơn và trả lại đúng chữ khách gửi; id rác ra 400 sau khi đã kiểm khoá → Task 3 `TestThaoTac_HTTP`.

## Dữ liệu dev (đo 2026-12-26, chỉ đọc)

- 50.143 đơn `DELIVERED` đều có `delivered_at` NULL, nên cron không đụng tới đơn nào; chưa có đơn `COMPLETED` hay yêu cầu hoàn nào. Bật cron trên dev vì vậy không gây thay đổi hàng loạt.
- Cron chỉ kiểm được bằng test và replay: trên dev phải đợi 7 ngày sau lần xác nhận nhận hàng đầu tiên.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/catalog/stock/stock.go`, `db/query/catalog/stock.sql` | thêm `BanXong` (kho, ledger `COMMIT`, `sold_count`) |
| `internal/trading/order/chuyen.go` | lõi chuyển trạng thái; `TrongTx` giữ nguyên chữ ký, thêm `Chay` |
| `internal/trading/order/thaotac.go` | bốn thao tác: đọc đơn, kiểm chủ, gọi `Chay` |
| `internal/trading/order/{dto,loi,handler,module}.go` | hai DTO thân, hai lỗi 403, bốn handler, gắn route |
| `internal/trading/order/hoantat.go` | cron `order-auto-complete` |
| `internal/platform/idempotency/http.go` | `Chay` nhận thêm thông điệp của route |
| `internal/platform/worker/worker.go`, `cmd/api/{wire_trading,wire_workers}.go` | tên worker, nối dây |
| `scripts/probe/{p-dto,p-offline,p-offline-worker,sinh-muc-4b4,sinh-muc-sp4a}.mjs` | corpus, app Nest offline, biến thể |
| `test/shadow/replaydiff/kichban4b4.go`, `cmd/api/{replaydiff_sp4b,replayworker,don_xuyen}_test.go`, `test/testdb/seed/trading-ks4b4.{sql,redis.json}` | cổng replay, hai bên chung DB |

`db/ownership.yaml` đã khai sẵn quyền ghi `sold_count` của `catalog/stock`. Import chéo mới trong `test/arch/policy_test.go`: `trading/order` → `catalog/stock`.

---

### Task 0: Mốc

- [ ] **Step 1:** Nest ở `3ed244e`, `backend/dist` mới hơn commit đó; `make test`, `make lint` xanh; ghi SHA mốc.
- [ ] **Step 2: Đo một điểm chưa chắc.** `transition()` truyền `metadata: null` cho cột `Json?` khi huỷ, xác nhận, nhận hàng. Chạy một lượt `cancel` trên app Nest offline và đọc `metadata IS NULL` ở `order_status_histories`: ghi vào ledger là SQL `NULL` hay jsonb `null`. Task 2 làm đúng theo kết quả đo.

### Task 1: Thân của huỷ và giao

**Files:** Modify `internal/trading/order/dto.go`, `dto_test.go`, `testdata/` (sinh), `scripts/probe/p-dto.mjs`.

**Interfaces — Produces:**

```go
var schemaHuy, schemaGiao jsquery.SchemaThan
func lyDoHuy(t jsquery.Than) string                // vắng hay null ⇒ "user-cancel"; "" giữ nguyên ""
func metadataGiao(t jsquery.Than) json.RawMessage  // {"trackingNumber":…,"provider":…,"note":…}; note vắng ⇒ bỏ khoá, null ⇒ null
```

| Trường | Luật, theo thứ tự |
|---|---|
| `reason` (huỷ) | tuỳ chọn; `reason phải là chuỗi`; `reason tối đa 500 ký tự` |
| `trackingNumber` | `trackingNumber phải là chuỗi`; `trackingNumber không được rỗng`; `trackingNumber tối đa 100 ký tự` |
| `provider` | thông điệp mặc định của `@IsString`, `@IsNotEmpty`, `@MaxLength(50)` |
| `note` | tuỳ chọn; mặc định của `@IsString`, `@MaxLength(500)` |

Thứ tự thông điệp khi sai nhiều luật lấy từ corpus, không suy từ thứ tự decorator.

- [ ] **Step 1: Corpus** `huy-don`, `giao-don` bằng `p-dto.mjs` với hai DTO thật: mỗi trường vắng, `null`, số, mảng, object, rỗng, đúng biên, quá biên một ký tự, emoji (đếm UTF-16), khoá lạ, thân vắng, thân là mảng. ≥ 60 ca mỗi DTO.
- [ ] **Step 2: Test hỏng** `TestSchemaThaoTac_KhopCorpusNode` (thông điệp và giá trị qua DTO khớp từng ca; đếm số ca để corpus rỗng không xanh giả); `TestMetadataGiao`: note vắng ⇒ `{"trackingNumber":"A","provider":"GHN"}`, note null ⇒ có `"note":null`.
- [ ] **Step 3:** Viết hai schema và hai hàm. **Step 4:** `go test ./internal/trading/order -run 'TestSchemaThaoTac|TestMetadataGiao'` → PASS.

### Task 2: `DELIVERED`, `COMPLETED` và đường tự mở transaction

**Files:**
- Modify: `internal/catalog/stock/stock.go`, `db/query/catalog/stock.sql`, `stock_integration_test.go`; `internal/trading/order/chuyen.go`, `chuyen_integration_test.go`; `db/query/trading/order.sql`; `test/arch/policy_test.go`; `cmd/api/{wire_trading,wire_workers}.go`

**Interfaces — Produces:**

```go
// package stock
var ErrThieuGiu = errors.New("stock: số đang giữ ít hơn số bán")
func BanXong(ctx context.Context, tx DB, skuID uuid.UUID, soLuong int32, donID uuid.UUID, nguoi, lyDo string, luc time.Time) error

// package order
type YeuCauChuyen struct {
	DonID    uuid.UUID
	IDTho    string          // id đúng chữ khách gửi; rỗng ⇒ DonID.String()
	Sang     string
	NguoiDoi string
	LyDo     string
	Metadata json.RawMessage // nil ⇒ như Nest truyền null (Task 0 Step 2)
}
type KetQuaChuyen struct {
	OrderID    string `json:"orderId"` // IDTho
	FromStatus string `json:"fromStatus"`
	ToStatus   string `json:"toStatus"`
	Version    int32  `json:"version"`
}
type ChuyenDeps struct { DB *pgxpool.Pool; Redis *goredis.Client; Audit *audit.Bo; Env string; Now func() time.Time; Logger *slog.Logger }
func (c *Chuyen) TrongTx(ctx context.Context, tx pgx.Tx, y YeuCauChuyen) error // chữ ký cũ, payment và order-expiry không đổi
func (c *Chuyen) Chay(ctx context.Context, y YeuCauChuyen) (KetQuaChuyen, error)
```

**Luật:**
- `BanXong` theo thứ tự: `UPDATE catalog.inventories` trừ cả `total_stock` lẫn `reserved_stock` khi `reserved_stock >= soLuong`, 0 dòng ⇒ `ErrThieuGiu`; ledger `COMMIT`, delta `-soLuong`, `ON CONFLICT DO NOTHING`; **chỉ khi ledger thêm được dòng** mới cộng `product_skus.sold_count` và `products.sold_count` (`products.updated_at = luc`).
- `COMPLETED`: bỏ dòng hàng flash sale, tức `sku_info` là object có `source = "flash-sale"` **và** `campaignId` là chuỗi; phần còn lại theo SKU tăng dần (giữ thứ tự khi trùng), lý do `order.completed`, người là `NguoiDoi`.
- `DELIVERED`: `delivered_at = luc` trong cùng câu đổi trạng thái.
- `IDTho` đi vào: thông điệp 404, `orderId` của kết quả và của audit, `aggregate_id` và `payload.orderId` của outbox. Các cột uuid dùng `DonID`.
- Tác dụng phụ sau khi đổi: audit `refund.requested` nếu vừa tạo yêu cầu hoàn (`entityType` `RefundRequest`, `newValue` `{orderId, reasonCode: "OTHER", source: "order.cancelled", cancelledBy}`, kèm IP, user agent và correlation id của request như mọi audit khác; đo bằng replay), rồi xoá `stats:seller:<chủ shop>`. `Chay` làm hai việc này **sau COMMIT**, đọc chủ shop trên pool; `TrongTx` làm trước COMMIT của bên gọi như Nest. Audit trong `TrongTx` hiện không tới được (webhook và cron chỉ huỷ đơn `PENDING`), vẫn port để lát 5 dùng.
- `ChuyenDeps.Audit` nil ⇒ không ghi audit; `DB` nil thì chỉ `Chay` không dùng được.

- [ ] **Step 1: Test hỏng** ở `catalog/stock`:
  - `TestBanXong`: tồn 10, giữ 3, bán 2 ⇒ `total 8, reserved 1`, một dòng ledger `COMMIT|-2|7`, hai `sold_count` cộng 2.
  - `TestBanXong_ThieuGiu`: giữ 1, bán 2 ⇒ `ErrThieuGiu`, không bảng nào đổi sau khi lùi.
  - `TestBanXong_GoiLai`: cùng đơn và SKU lần hai ⇒ kho trừ tiếp, ledger một dòng, `sold_count` không cộng thêm (NB-146).
- [ ] **Step 2: Test hỏng** ở `trading/order`:
  - `TestChuyen_Chay_Commit`: `PAID → PROCESSING` ⇒ version +1, một dòng lịch sử, một outbox `order.processing`, cache thống kê mất sau COMMIT.
  - `TestChuyen_Chay_Loi_KhongDauVet`: chuyển sai trạng thái ⇒ không dòng nào, cache còn nguyên.
  - `TestChuyen_DaGiao`: `delivered_at` bằng đồng hồ tiêm.
  - `TestChuyen_HoanTat`: đơn hai SKU thường và một dòng flash sale ⇒ kho hai SKU trừ theo thứ tự SKU, dòng flash sale không đụng kho; `sku_info` có `source` flash sale nhưng `campaignId` là số thì vẫn trừ kho.
  - `TestChuyen_IDHoa`: `IDTho` viết hoa ⇒ kết quả và outbox giữ chữ hoa, cột uuid đúng.
  - `TestChuyen_HuyDonDaTra` (có sẵn) thêm: `Chay` ghi đúng một audit `refund.requested`; Redis chết vẫn xong.
- [ ] **Step 3:** Chạy hai gói → FAIL đúng lý do. **Step 4:** Viết code, bỏ `errChuaPort`, `make sqlc`. **Step 5:** `-race` cả hai gói cùng `trading/payment` (dùng `TrongTx`) → PASS.
- [ ] **Step 6: Đột biến**, mỗi cái phải có test đỏ: bỏ điều kiện `reserved_stock >=`; cộng `sold_count` không cần ledger; bỏ lọc flash sale; đọc `campaignId` không kiểm kiểu; xoá cache trước COMMIT trong `Chay`; dùng `DonID` thay `IDTho`.

### Task 3: Bốn route

**Files:**
- Create: `internal/trading/order/thaotac.go`, `thaotac_integration_test.go`
- Modify: `internal/trading/order/{loi,handler,module}.go`, `handler_test.go`; `internal/platform/idempotency/http.go` và chỗ gọi ở `trading/payment/handler.go`; `cmd/api/{wire_trading,router_test}.go`

**Interfaces — Consumes:** `Chuyen.Chay` (Task 2), `schemaHuy`, `schemaGiao`, `lyDoHuy`, `metadataGiao` (Task 1). **Produces:**

```go
func (s *service) Huy(ctx context.Context, id string, u nguoi, lyDo string) (KetQuaChuyen, error)
func (s *service) XacNhan(ctx context.Context, id string, u nguoi) (KetQuaChuyen, error)
func (s *service) Giao(ctx context.Context, id string, u nguoi, meta json.RawMessage) (KetQuaChuyen, error)
func (s *service) DaNhan(ctx context.Context, id string, u nguoi) (*KetQuaNhan, error)
type KetQuaNhan struct { OrderID uuid.UUID `json:"orderId"`; DeliveredAt httpx.Time `json:"deliveredAt"` } // đọc lại từ DB sau COMMIT
// idempotency: msg rỗng ⇒ httpx.DefaultOKMessage
func (s *Service) Chay(w http.ResponseWriter, r *http.Request, userID, mauRoute string, batBuoc bool, status int, msg string, chay func() (any, error))
```

| Route | Status, `msg` | Ai được | Sang, lý do |
|---|---|---|---|
| `POST …/cancel` | 201 `Đã hủy đơn hàng` | người mua, ADMIN | `CANCELLED`, `reason` hay `user-cancel` |
| `PATCH …/confirm` | 200 `Đã xác nhận đơn hàng` | chủ shop, ADMIN | `PROCESSING`, `seller-confirm` |
| `PATCH …/ship` | 200 `Đã giao đơn cho vận chuyển` | chủ shop, ADMIN | `SHIPPED`, `seller-ship`, metadata vận đơn |
| `POST …/confirm-delivered` | 201 `Đã xác nhận nhận hàng` | người mua, ADMIN | `DELIVERED`, `buyer-confirm-delivered` |

- Thứ tự (đo bằng replay): khoá idempotency → thân → `ParseUUIDPipe` → đọc đơn (404 `ORDER_NOT_FOUND`) → chủ (403) → chuyển. Lỗi 403: `ORDER_BUYER_ONLY` `Chỉ buyer hoặc admin được thực hiện hành động này`; `ORDER_SELLER_ONLY` `Chỉ seller của shop hoặc admin được thực hiện hành động này`. Đọc chủ shop lỗi DB cũng là 403.
- Hai route không có thân vẫn đưa thân vào hash của khoá, nhưng không validate.
- Phát lại từ khoá cũng mang `msg` của route.

- [ ] **Step 1: Test hỏng** `thaotac_integration_test.go`:
  - `TestHuy_DonDaTra_AdminHuy`: đơn `PAID`, ADMIN huỷ ⇒ yêu cầu hoàn `PENDING` có `user_id` là người mua, `payment_id` là payment mới nhất của nhóm, audit `cancelledBy` là admin.
  - `TestThaoTac_Quyen`: bảng 4 route × {người mua, chủ shop, người lạ, ADMIN} ⇒ đúng mã ở bảng trên; người mua đồng thời là chủ shop qua được cả bốn.
  - `TestThaoTac_SaiTrangThai`: huỷ đơn `SHIPPED` ⇒ 400 `INVALID_ORDER_TRANSITION`, không ghi gì.
  - `TestHuy_HaiNguoiCungLuc`: hai khoá khác nhau trên một đơn `PAID` ⇒ một lượt xong, lượt kia 409 hay 400; đúng một yêu cầu hoàn.
- [ ] **Step 2: Test hỏng** qua HTTP:
  - `TestThaoTac_HTTP`: thứ tự lỗi 401, 403 CSRF, 403 quyền, 400 thiếu khoá trước 400 thân trước 400 id rác; id viết hoa trả lại đúng chữ; status và `msg` từng route.
  - `TestThaoTac_GuiLai`: cùng khoá hai lần ⇒ cùng thân, cùng status, một dòng lịch sử.
  - `TestThaoTac_ClientNgat_VanGhi`: client ngắt giữa chừng, đơn vẫn chuyển và khoá vẫn đóng.
- [ ] **Step 3:** FAIL. **Step 4:** Viết code. **Step 5:** PASS với `-race`; `TestHopDongRouteGuard`, `TestRouter_*` xanh.

### Task 4: Replay bốn route và chạy xen kẽ với Nest

**Files:**
- Create: `test/testdb/seed/trading-ks4b4.sql`, `trading-ks4b4.redis.json`; `scripts/probe/sinh-muc-4b4.mjs`; `test/golden/offline/don.muc.jsonl` (sinh); `test/shadow/replaydiff/kichban4b4.go`; `cmd/api/don_xuyen_test.go`
- Modify: `scripts/probe/p-offline.mjs` (module `don`: `OrderController` với `OrderService`, `OrderStatsService`, `OrderRepository`, `OutboxWriterService`, idempotency, `AuditService` thật; `EventBus` rỗng vì không ai nghe `OrderTransitionedEvent`); `cmd/api/{replaydiff_sp4b,golden_fixture}_test.go`

Seed: một đơn cho mỗi trạng thái của mỗi vai (người mua, chủ shop role USER, SELLER chủ shop, ADMIN, người lạ); đơn `PAID` và `PROCESSING` có payment, không payment, nhóm hai payment, đã có yêu cầu hoàn `PENDING`, đơn mồ côi (`user_id` NULL); đơn flash sale; đơn không dòng hàng. Bảng dump: `orders`, `order_items`, `order_status_histories`, `payments`, `refund_requests`, `outbox_events`, `idempotency_keys`, `audit_logs` (bỏ cột `id`), `inventories`, `inventory_ledger`.

- [ ] **Step 1:** Seed, module `don`, `sinh-muc-4b4.mjs`: mỗi route ≥ 20 biến thể một bước: 8 trạng thái nguồn, 5 vai, khoá vắng/rỗng/đã xong/đang giữ/khác thân, id rác/hoa/không có, và riêng thân của huỷ và giao theo Task 1.
- [ ] **Step 2: Chuỗi** trong `KichBan4b4`: xác nhận → giao → nhận trọn vòng rồi đọc timeline; mỗi route gửi lại cùng khoá (`don-chuoi-*-gui-lai`); cùng khoá cho **hai đơn khác nhau** (NB-145); đọc thống kê shop, xác nhận, đọc lại; huỷ rồi huỷ lần nữa bằng khoá khác.
- [ ] **Step 3:** `TestReplaydiff_4b4` ≥ 100 cặp mỗi route, 0 diff. Cấy ba lỗi vào Go (bỏ audit, sai `msg`, dùng id thường) ⇒ mỗi lỗi đều đỏ.
- [ ] **Step 4: Hai bên chung DB** (`don_xuyen_test.go`, khuôn `tien_xuyen_test.go`):
  - `TestDon_LuongTron_GoVaNest`: xác nhận ở Go, giao ở Nest, nhận ở Go, và chiều ngược lại.
  - `TestDon_GuiLaiQuaBackendKia`: gửi ở Go, gửi lại cùng khoá ở Nest ⇒ cùng thân.
  - `TestDon_HuyDuaVoiIPN`: người mua huỷ ở một bên cùng lúc IPN thành công ở bên kia, 20 lượt đổi vai ⇒ đơn `PAID` và payment `COMPLETED`, hoặc đơn `CANCELLED` và (payment có `needsRefund` hoặc có yêu cầu hoàn `PENDING`).
- [ ] **Step 5: DỪNG** xin duyệt commit chặng A: `feat(sp4b): huỷ, xác nhận, giao, nhận đơn theo Nest 3ed244e (chưa cắt)` và `test(sp4b): replaydiff thao tác đơn`.

### Task 5: Cron `order-auto-complete`

**Files:**
- Create: `internal/trading/order/hoantat.go`, `hoantat_integration_test.go`; `test/golden/offline/worker-order-auto-complete.muc.jsonl` (sinh); `test/testdb/seed/order-auto-complete-{gio,101,hong}.sql`
- Modify: `db/query/trading/order.sql`; `internal/platform/worker/worker.go` và test; `cmd/api/{wire_workers,wire_workers_test,replayworker_test}.go`; `scripts/probe/{p-offline-worker,sinh-muc-sp4a}.mjs`

**Interfaces — Produces:**

```go
type DepsHoanTat struct { DB *pgxpool.Pool; Redis *goredis.Client; Chuyen *Chuyen; Now func() time.Time; Logger *slog.Logger }
func NewHoanTat(d DepsHoanTat) *HoanTat
func (h *HoanTat) MotNhip(ctx context.Context) (int, error)
func (h *HoanTat) Job() cron.Job // worker.OrderAutoComplete = "order-auto-complete", "0 0 * * * *"
```

**Luật:** khoá `cron.KhoaRedisToken(…, "cron:order-auto-complete", token, 300s)`; tối đa 100 đơn `DELIVERED` có `delivered_at < now − 7 ngày`, `ORDER BY delivered_at`; mỗi đơn một `Chuyen.Chay` (`COMPLETED`, `SYSTEM`, `auto-complete-7d`, không metadata); đơn hỏng chỉ cảnh báo. Lỗi hỏi khoá hay lỗi câu đọc lô: nhịp trả lỗi, khoá vẫn được nhả.

- [ ] **Step 1: Test hỏng:** `TestTuHoanTat_Bien` (7 ngày ±1 ms, đúng 7 ngày thì chưa), `TestTuHoanTat_101` (100 rồi 1), `TestTuHoanTat_MotDonHong_LamTiep` (một đơn thiếu `reserved_stock`: nó giữ `DELIVERED`, đơn khác xong), `TestTuHoanTat_KhoaDangGiu_BoQua`, `TestTuHoanTat_DeliveredAtNull_BoQua`, `TestTuHoanTat_Job`.
- [ ] **Step 2:** Viết code, khai tên worker cuối `TatCa`, nối dây; `make sqlc`.
- [ ] **Step 3: Replay** `TestReplayWorker/order-auto-complete`: nền, biên ±1 ms, hai nhịp, 101 đơn, đơn hỏng, đơn flash sale, hai dòng cùng SKU, khoá đang giữ, Redis lỗi; ≥ 5 cặp mỗi biến thể, 0 diff. Dump thêm `product_skus`, `products`, `inventories`, `inventory_ledger`.
- [ ] **Step 4: Đột biến:** `<` thành `<=`; bỏ `LIMIT`; dừng ở đơn hỏng đầu tiên ⇒ đều đỏ.
- [ ] **Step 5: DỪNG** xin duyệt commit chặng B: `feat(sp4b): cron order-auto-complete theo Nest 3ed244e (chưa cắt)` và `test(sp4b): replay cron tự hoàn tất`.

### Task 6: Sổ lỗi, smoke, runbook

**Files:** Create `docs/runbook-sp4b-lat4.md`. Modify `docs/nest-bugs.md`, `scripts/smoke-sp3.sh` (lát `4b4`, `so=11`), `.env.example` (13 tên worker).

- [ ] **Step 1: `nest-bugs.md`**, mỗi dòng trỏ test hay biến thể khoá:

| Mã | Lỗi |
|---|---|
| NB-145 | Khoá idempotency tính theo mẫu đường dẫn (`/orders/:id/confirm`) và hash thân, không theo id đơn: dùng lại một khoá với cùng thân cho đơn khác thì nhận kết quả của đơn đầu, đơn thứ hai không đổi. Frontend sinh khoá mới mỗi lần bấm nên hiện không gặp |
| NB-146 | Đơn có hai dòng cùng SKU (NB-115): lúc hoàn tất kho trừ đủ hai dòng nhưng ledger và `sold_count` chỉ tính dòng đầu, vì khoá ledger là đơn + SKU |
| NB-147 | Cron tự hoàn tất lấy 100 đơn cũ nhất mỗi giờ mà không bỏ qua đơn hỏng: 100 đơn hỏng cũ nhất chặn mọi đơn sau |
| NB-148 | Đơn `DELIVERED` có `delivered_at` NULL không bao giờ tự hoàn tất (dev có 50.143 đơn như vậy, từ dữ liệu seed) |

- [ ] **Step 2: Smoke `4b4`,** không ghi DB: mỗi route 401, 403 thiếu CSRF, 400 thiếu `Idempotency-Key`. Không gửi khoá thật, vì khoá nào cũng ghi một dòng `idempotency_keys`.
- [ ] **Step 3: Runbook,** khuôn `runbook-sp4b-lat3.md`, theo mục "Cắt" dưới đây; kèm cách lùi và chốt chỉ đọc. Dữ liệu seed cũ trên dev không theo các luật này, nên hai chốt đầu chỉ xét dòng lịch sử ghi từ giờ cắt: đơn chuyển từ `PAID`/`PROCESSING` sang `CANCELLED` mà không có yêu cầu hoàn = 0; đơn chuyển sang `DELIVERED` mà `delivered_at` NULL = 0; `reserved_stock > total_stock` = 0.
- [ ] **Step 4: Cổng cuối,** trên cùng một cây code: `make lint`, `make test`, `make test-int`; `TestReplaydiff_4b4`, `4b3`, `4b2`; `TestReplayWorker`; `make sqlc-drift`. `TestAuthdiff_*` chỉ khi guard hay `iam` có đổi.
- [ ] **Step 5:** Một reviewer mới đọc toàn lát, kèm mục Review Focus. **DỪNG** xin duyệt commit docs và push.

---

## Cắt (sau khi Task 6 được duyệt)

Bốn bước, mỗi bước một HUP, smoke và chốt chỉ đọc rồi mới sang bước sau. Huỷ đơn để cuối vì nó sinh yêu cầu hoàn tiền.

1. `PATCH /api/v1/orders/{id}/confirm`
2. `PATCH /api/v1/orders/{id}/ship`
3. `POST /api/v1/orders/{id}/confirm-delivered`, rồi cron `order-auto-complete`: bật ở Go trước, tắt ở Nest sau
4. `POST /api/v1/orders/{id}/cancel`

Vòng thật trên dev (ghi dữ liệu, cần đồng ý): dùng lại hai đơn `PAID` mà lát 3 để lại. Đơn một đi trọn xác nhận → giao → nhận; đơn hai bị huỷ và phải sinh một yêu cầu hoàn `PENDING`. Chủ shop của SKU thử là tài khoản dải `user_0…` đăng nhập được, không cần tài khoản SELLER.

Yêu cầu hoàn đó do Nest duyệt tới khi lát 5 cắt.

## Cần chủ dự án quyết

| # | Việc | Mặc định trong plan | Ảnh hưởng nếu đổi |
|---|---|---|---|
| 1 | NB-145: khoá idempotency không gắn với id đơn | port nguyên, ghi sổ | sửa thì theo QĐ4b-1 phải sửa ở Nest trước, vì hai bên chung bảng khoá |
| 2 | Vòng thật trên dev làm thay đổi hai đơn `PAID` của lát 3 và tạo một yêu cầu hoàn | làm khi cắt | không làm thì bước cắt chỉ có smoke và chốt chỉ đọc |
