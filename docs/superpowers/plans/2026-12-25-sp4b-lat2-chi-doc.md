# SP4b lát 2 — Chỉ đọc (13 route) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port 13 route đọc đơn hàng, thanh toán, hoàn tiền của Nest `3ed244e` sang Go, 0 diff trên replaydiff, kèm runbook để cắt trên dev.

**Architecture:** Ba module mới `internal/trading/{order,payment,refund}`, lát này chỉ có phần đọc; lát 3–5 viết tiếp vào chính các module đó. Mỗi module: DTO query, mapper thuần, SQL tĩnh bằng sqlc và danh sách có filter bằng `store_dynamic.go`. Kiểm bằng một app Nest offline chung (`p-offline.mjs --module trading`, controller và service thật) so với router Go, vì service hoàn tiền của Nest gọi service thanh toán và đơn.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, squirrel, `shopspring/decimal`, chi, go-redis; `jsquery`/`jsjson`/`jsbody`, `pagination`, `dtocorpus`, `replaydiff`; Node `v24.15.0` (`p-dto.mjs`, `p-offline.mjs`).

**Spec:** [`docs/superpowers/specs/2026-12-24-sp4b-trading-design.md`](../specs/2026-12-24-sp4b-trading-design.md) (§3, §5.10(h), §6 lát 2, §7.1, §7.4, §7.5, §8, §10.2).

## Global Constraints

- Oracle: Nest `3ed244e`, `backend/src/modules/{order,payment,refund}`. Port nguyên hành vi, kể cả lỗi (Task 6 ghi NB). **Không** thêm sai khác vào `docs/intentional-diffs.md`.
- Không đổi DDL, không thêm biến env, không thêm gói Go. `routes.yaml` **không đổi** trong plan này.
- Không route nào ghi DB. Ghi duy nhất: cache Redis `stats:seller:<userId>`, TTL 60 s, chung key và chung định dạng với Nest.
- Tiền ra JSON như `Decimal.toString()`: `decimal.Decimal.String()` (cắt số 0 thừa), **không** `StringFixed(4)` như giỏ hàng.
- Thời gian ra JSON bằng `httpx.Time`. Cột JSON qua `jsjson.Normalize`; NULL ra `null`.
- Mọi route thành công có `msg` `Thao tác thành công` (`httpx.DefaultOKMessage`), trừ `/webhooks/vnpay/return` trả JSON trần.
- Không `time.Now()` trong code domain; đồng hồ và múi giờ tiêm qua `Deps.Now`, `Deps.Loc` (nil ⇒ `time.Local`, như `voucher.Deps`).
- Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff.
- Theo `AGENTS.md` bản `d588de2`: commit thẳng `master`, không trailer, `git pull --rebase` trước push; author như spec §3. Dừng xin duyệt đúng hai lần: sau Task 5 (code và test, khi replay đã 0 diff) và cuối Task 6 (docs, commit, push).
- Sau khi nạp `.env`, mọi lệnh `go test` gọi thẳng đặt `RUN_CROSS_BACKEND=0` ở đầu: `.env` để 1, tức test đăng nhập Nest thật và ghi dev. Không `go run ./cmd/api`; build ra ngoài `bin/`. Log và số đo thô để ở `.superpowers/`.
- Không đưa vào commit `.claude/settings.json` và `docs/phong-van/02-kien-thuc-go.md` (thay đổi riêng của chủ dự án).

## Review Focus

1. **Lật trang khi nhiều đơn trùng giờ tạo.** Dev có 42.746 nhóm (người mua, `created_at`) trùng: đơn không được lặp hay sót, kể cả khi trang 1 do Go trả và trang 2 do Nest trả → Task 5 `TestTrading_LatTrangXenKe`.
2. **Xem đơn của người khác.** Người mua khác nhận 403, chủ shop của đơn và admin xem được; payment của người khác phải là 404 (không lộ là có) kể cả với admin → Task 2 `TestChiTiet_Quyen`, Task 3 `TestThanhToan_NguoiKhac_404`.
3. **Con số trên bảng người bán ngay sau khi đơn đổi trạng thái.** Nest vẫn là bên đổi trạng thái tới lát 4 và xoá cache bằng `DEL`: Go phải dùng đúng key đó → Task 5 `TestTrading_CacheThongKeChung`.
4. **Đơn cũ có SKU đã xoá, `sku_info` NULL hay không có tên.** Trang chi tiết và yêu cầu hoàn vẫn mở được → Task 2 `TestChiTiet_SKUMat`, Task 4 `TestTenHang`.
5. **Dán cursor hỏng hoặc của danh sách khác.** Không bao giờ ra 200 với trang sai; mã lỗi như Nest → Task 2 `TestGiaiConTro`.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/platform/jsquery/{schema,decimal}.go` | thêm transform, mảng CSV, field không kiểm; `DecimalJS` dời từ `productview` |
| `internal/trading/order/{dto,contro,mapper,service,store_dynamic,handler,module}.go` | 4 route `/orders*` |
| `internal/trading/payment/{dto,mapper,vnpayreturn,service,store_dynamic,handler,module}.go` | 5 route thanh toán |
| `internal/trading/refund/{dto,mapper,service,store_dynamic,handler,module}.go` | 4 route hoàn tiền |
| `db/query/trading/{order,payment,refund}.sql` → `internal/trading/internal/tradingdb/` | SQL tĩnh (sqlc sinh) |
| `cmd/api/wire_trading.go` | nối dây ba module |
| `test/shadow/replaydiff/kichban4b2.go`, `cmd/api/replaydiff_sp4b_test.go`, `cmd/api/trading_xuyen_test.go` | cổng replay; hai bên chung DB và Redis |
| `scripts/so-doc-4b2.sh` | so trực tiếp Go và Nest trên dữ liệu dev |

Task 2, 3, 4 không dùng chung kiểu nào; chỉ cùng sửa `wire_trading.go`, `router_test.go` và cùng sinh `tradingdb`.

---

### Task 0: Mốc

**Files:** không.

- [ ] **Step 1:** `git -C /home/ddevtk/code/flash-sale log -1 --format=%h` → `3ed244e`; `backend/dist/modules/{order,payment,refund}` mới hơn commit đó.
- [ ] **Step 2:** `make test` và `make lint` xanh trên HEAD hiện tại (`d588de2` lúc viết plan). Ghi SHA mốc.

### Task 1: Nền cho DTO query

**Files:**
- Modify: `internal/platform/jsquery/schema.go`, `internal/platform/jsquery/schema_test.go`, `internal/catalog/productview/consumer.go`, `scripts/probe/p-dto.mjs`, `internal/platform/redis/keys.go`
- Create: `internal/platform/jsquery/decimal.go`, `internal/platform/jsquery/decimal_test.go`

**Interfaces — Produces:**

```go
// jsquery.Field thêm ba trường; schema cũ giữ nguyên hành vi.
BienDoi   func(string) string // @Transform chỉ chạm chuỗi; mảng (key lặp) giữ nguyên. Sau Conv, trước Checks
TachCSV   bool                // chuỗi ⇒ split(",") rồi TrimJS từng phần; key lặp ⇒ giữ từng phần, KHÔNG trim; rồi BienDoi từng phần
KhongKiem bool                // DTO chỉ có @IsOptional: mọi giá trị qua, kể cả mảng. Checks phải rỗng, trái lại panic

func IsArray(msg string) Check
func EachIsEnum(msg string, vals ...string) Check
func IsDateString(msg string) Check           // dùng LaISO8601 như IsDateStringThan
func (v Values) Mang(name string) []string    // field TachCSV hay KhongKiem; 1 phần tử khi key không lặp

var ErrDecimalJS error
func DecimalJS(s string) (string, error)      // new Prisma.Decimal(s).toString()

func (keyBuilder) StatsSeller(ownerID string) string // "stats:seller:" + ownerID
```

- [ ] **Step 1: Test hỏng** `TestSchema_TachCSV` (field `statuses`, `BienDoi: strings.ToUpper`, `EachIsEnum` với `PAID`, `SHIPPED`): `statuses=paid, shipped` ⇒ `[PAID SHIPPED]`; `statuses=paid&statuses=SHIPPED` ⇒ `[PAID SHIPPED]`; `statuses=paid&statuses=%20paid` ⇒ lỗi (key lặp không trim); `statuses=` ⇒ lỗi; `statuses=PAID,` ⇒ lỗi; vắng ⇒ `Has` false.
- [ ] **Step 2: Test hỏng** `TestSchema_KhongKiem`: `minAmount=abc` ⇒ `Mang` `[abc]`; `minAmount=1&minAmount=2` ⇒ `[1 2]`; `minAmount=` ⇒ `[""]`; có `Checks` ⇒ panic. `TestSchema_BienDoi`: `status=paid` ⇒ `PAID`; `status=paid&status=paid` ⇒ trượt `IsEnum`.
- [ ] **Step 3: Test hỏng** `TestDecimalJS` (đo bằng Node trên `3ed244e`): `"100000"`→`100000`, `"1e3"`→`1000`, `"0x10"`→`16`, `"0b11"`→`3`, `"1_000"`→`1000`, `"-1"`→`-1`, `"Infinity"`, `"NaN"` giữ nguyên; `"abc"`, `" 5"`, `"5 "`, `""` ⇒ `ErrDecimalJS`.
- [ ] **Step 4:** `go test ./internal/platform/jsquery/ -run 'TachCSV|KhongKiem|BienDoi|DecimalJS'` → FAIL.
- [ ] **Step 5:** Viết. `DecimalJS` là `docDecimalJS` cùng các hàm và regex nó gọi, **dời** từ `productview/consumer.go`; `productview` gọi lại bản mới và đổi lỗi về `errDecimal` của nó.
- [ ] **Step 6:** `p-dto.mjs`: mục cấu hình query nhận thêm `"them": [["id","chuỗi query"], …]`, nối sau các ca tự sinh. Không có `them` thì đầu ra không đổi: chạy lại với cấu hình `internal/marketing/voucher/testdata/dto.cau-hinh.json`, `diff` với `dto.jsonl` đã commit → rỗng.
- [ ] **Step 7:** `go test ./internal/platform/... ./internal/catalog/productview/ ./internal/marketing/voucher/` → PASS.

### Task 2: Module `trading/order` (4 route)

**Files:**
- Create: `internal/trading/order/{dto,contro,mapper,service,store_dynamic,handler,module}.go`, test cùng tên, `service_integration_test.go`, `testdata/dto.cau-hinh.json`, `testdata/dto.jsonl` (sinh); `db/query/trading/order.sql`
- Modify: `cmd/api/wire_trading.go`

**Interfaces:**
- Consumes: Task 1.
- Produces: `order.New(order.Deps) *order.Module`, `(*Module).Mount(chi.Router)`; `Deps{DB *pgxpool.Pool; Redis *goredis.Client; Guards guard.Set; Now func() time.Time; Loc *time.Location}`. Kiểu response, đúng thứ tự key:

```go
type Don[D any] struct { // object Prisma thô của Order rồi items
	ID uuid.UUID `json:"id"`; OrderNumber string `json:"orderNumber"`; GroupID *uuid.UUID `json:"groupId"`
	UserID *uuid.UUID `json:"userId"`; ShopID uuid.UUID `json:"shopId"`; ShopName string `json:"shopName"`
	SubTotal string `json:"subTotal"`; ShippingFee string `json:"shippingFee"`; Discount string `json:"discount"`
	TotalPrice string `json:"totalPrice"`; CurrencyCode string `json:"currencyCode"`
	ShippingAddress json.RawMessage `json:"shippingAddress"`; Status string `json:"status"`
	AppliedCoupon *string `json:"appliedCoupon"`; IdempotencyKey *string `json:"idempotencyKey"`
	Version int32 `json:"version"`; CreatedAt httpx.Time `json:"createdAt"`; UpdatedAt httpx.Time `json:"updatedAt"`
	DeliveredAt *httpx.Time `json:"deliveredAt"`; Items []D `json:"items"` // luôn non-nil
}
type Dong struct {
	ID uuid.UUID `json:"id"`; OrderID uuid.UUID `json:"orderId"`; SkuID uuid.UUID `json:"skuId"`
	SkuInfo json.RawMessage `json:"skuInfo"`; ProductImg *string `json:"productImg"`
	Price string `json:"price"`; Quantity int32 `json:"quantity"`
}
type DongChiTiet struct { Dong; ProductID *uuid.UUID `json:"productId"`; ProductName *string `json:"productName"`; SkuAttributes json.RawMessage `json:"skuAttributes"` }
type TrangDon struct { Items []Don[Dong] `json:"items"`; HasMore bool `json:"hasMore"`; NextCursor *string `json:"nextCursor"` }
type LichSu struct { ID, OrderID uuid.UUID; FromStatus, ToStatus string; Reason *string; ChangedBy string; Metadata json.RawMessage; CreatedAt httpx.Time } // key: id, orderId, fromStatus, toStatus, reason, changedBy, metadata, createdAt
```

| Route | Quyền | Guard |
|---|---|---|
| `GET /orders`, `/orders/seller/stats`, `/orders/{id}`, `/orders/{id}/timeline` | `authz.OrderRead` | `g.ProtectedCSRF(guard.JWTLai(), guard.Perm(p))`, rate limit mặc định |

- [ ] **Step 1: Corpus.** `dto.cau-hinh.json`: `list` ← `modules/order/dto/order-list-query.dto.js` lớp `OrderListQueryDto`, `query`, với `them`: `status=paid`, `status=Paid&status=PAID`, `scope=SELLER`, `statuses=PAID,PROCESSING`, `statuses=%20paid%20,shipped`, `statuses=PAID,`, `statuses=PAID,xyz`, `statuses=PAID&statuses=shipped`, `statuses=PAID&statuses=%20PAID`. Sinh `dto.jsonl`.
- [ ] **Step 2: Test hỏng** `TestSchema_KhopCorpusNode` (`dtocorpus.KiemQuery`, ngưỡng = số dòng corpus). Schema, check theo thứ tự báo lỗi (corpus lệch thì corpus đúng):

| Field | Biến đổi | Checks |
|---|---|---|
| `cursor` | — | `cursor must be a string` |
| `limit` | `ConvNumber`, mặc định 20 | Max 100, Min 1, IsInt (`limit must be an integer number`) |
| `status` | hoa | IsEnum 8 trạng thái: `status phải là 1 trong PENDING\|PAID\|PROCESSING\|...` |
| `statuses` | `TachCSV`, hoa | EachIsEnum (`each value in statuses must be one of the following values: …`), IsArray |
| `groupId` | — | IsUUIDAll `groupId must be a UUID` |
| `scope` | thường | IsEnum `buyer`, `seller` |

- [ ] **Step 3: Test hỏng** `TestGiaiConTro`, cho `giaiConTro(s string, loc *time.Location) (*conTro, error)`, `type conTro struct { Luc time.Time; ID *string; Hong error }`:

| Cursor (nội dung trước base64url) | Kết quả |
|---|---|
| `x`, `{`, `null`, base64 rác | lỗi 400 `INVALID_CURSOR`, `Cursor không hợp lệ — vui lòng dùng nextCursor từ response trước` |
| `{"id":"<uuid>","createdAt":"2026-12-01T00:00:00.000Z"}` | đủ hai trường |
| `{}`, `"abc"`, `1`, `[]`, `createdAt` `"x"` hay object | `Hong != nil` (Invalid Date ⇒ Prisma ném ⇒ 500) |
| `createdAt` `null`, `0`, `true`, `"2026"` | `Luc` = epoch, epoch, epoch+1 ms, `2026-01-01Z` |
| `createdAt` `["2026"]` (`new Date` nối mảng thành chuỗi) | như `"2026"` |
| thiếu `id`, `createdAt` hợp lệ | `ID == nil` ⇒ vế thứ hai chỉ còn `created_at = Luc` |
| `id` là số, `null`, object | `Hong != nil` |
| `id` chuỗi không phải uuid | qua; Postgres từ chối lúc chạy ⇒ 500 |

  `Hong` chỉ thành lỗi **khi chạy truy vấn**: `scope=seller` của người không có shop trả rỗng 200 trước đó.
- [ ] **Step 4: Test hỏng** `TestDungDon`: `SubTotal` của `250000.5000` ⇒ `"250000.5"`, `0.0000` ⇒ `"0"`; JSON `{"10":"x","2":1.0}` ⇒ `{"2":1,"10":"x"}`; đơn không dòng ⇒ `"items":[]`; thứ tự key đúng như kiểu trên.
- [ ] **Step 5:** `go test ./internal/trading/order/` → FAIL. Viết `dto.go`, `contro.go`, `mapper.go` → PASS.
- [ ] **Step 6: SQL.** `order.sql`, câu đọc chéo mang header `-- cross-read: …`:

| Query | Câu |
|---|---|
| `DonTheoID :one` | mọi cột theo `id` |
| `DongCuaDon :many` | `WHERE order_id = ANY(…::uuid[])`, **không** `ORDER BY` |
| `SkuCuaDong :many` | `product_skus` JOIN `products`: `sku_id, product_id, product_name, attributes` theo `ANY` (`order.repository.ts:50-60`) |
| `ShopCuaChu :one`, `ChuShop :one` | `catalog.shops` theo `owner_id`; `owner_id` theo `id` |
| `LichSuDon :many` | `ORDER BY created_at ASC`, không khoá phụ |
| `DemDonShop :one` | ba `count(*) FILTER`: `PAID`; `PROCESSING`; `SHIPPED AND updated_at > moc` |

  `store_dynamic.go`: `danhSach(ctx, loc locDon) ([]dongDon, error)` trên `trading.orders`: cột chủ (`user_id` hay `shop_id`), trạng thái, `group_id`, keyset `created_at < ? OR (created_at = ? AND id < ?::text::uuid)`, `ORDER BY created_at DESC, id DESC`, `LIMIT ?` = limit + 1. **Không** dùng `pagination.KeysetPrisma` (Nest tự viết OR, không dùng cursor Prisma). Dùng `pg.TimeoutTruyVanDong`.
  `make sqlc`, rồi `go test ./test/arch/ -short` → PASS; luật đòi khai thêm thì sửa `db/ownership.yaml`.
- [ ] **Step 7: Test hỏng** tích hợp (`testdb.TaoDatabaseCoSchema`):
  - `TestDanhSach_TrungGioTao`: 7 đơn cùng `created_at`, `limit=3` ⇒ 3 trang đủ 7 id, không lặp, `hasMore` true, true, false, trang cuối `nextCursor` null.
  - `TestDanhSach_Loc`: `statuses` thắng `status`; `groupId` lọc; `scope=seller` **bỏ qua** `statuses` và `groupId`, chỉ theo `status` (`order.controller.ts:78`); người không có shop ⇒ `items: []` kể cả khi `Hong != nil`.
  - `TestChiTiet_Quyen`: chủ đơn, chủ shop, ADMIN ⇒ 200; người khác ⇒ 403 `ORDER_ACCESS_DENIED` `Bạn không có quyền xem order này`; đơn `user_id` NULL ⇒ 403 với người mua; id không có ⇒ 404 `ORDER_NOT_FOUND`, `Order <id nguyên văn> không tồn tại`, `details` `{"orderId":<nguyên văn>}`. Timeline cùng kết quả.
  - `TestChiTiet_SKUMat`: dòng có SKU không còn ⇒ `productId`, `productName`, `skuAttributes` đều `null`, vẫn 200.
  - `TestThongKe`: role USER ⇒ 403 `SELLER_ONLY` `Chỉ seller được truy cập stats`, kể cả khi có shop; không shop ⇒ `{"paid":0,"processing":0,"shipped7d":0}` và **không** ghi Redis; có shop ⇒ đếm đúng, đơn SHIPPED `updated_at` đúng bằng mốc 7 ngày không tính, hơn 1 ms thì tính; Redis có đúng chuỗi `{"paid":1,"processing":2,"shipped7d":1}`, TTL 60; cache có sẵn ⇒ trả cache, không đọc DB; cache không phải JSON ⇒ lỗi 500.
- [ ] **Step 8:** FAIL → viết `store_dynamic.go`, `service.go` → `go test -race ./internal/trading/order/` PASS.
- [ ] **Step 9: Test hỏng** `handler_test.go`: `TestHandler_PathRac` (`/orders/rac` và `/orders/rac/timeline` ⇒ 400 `jsquery.MsgPathUUID`), `TestHandler_CursorRong` (`cursor=` ⇒ trang đầu), `TestHandler_ThongKeKhongLaID` (`/orders/seller/stats` không vào route `{id}`). Viết `handler.go`, `module.go`, thêm vào `mountTrading` → `go test ./internal/trading/order/ ./cmd/api/ -run 'Handler|HopDongRouteGuard' -count=1` PASS.

### Task 3: Module `trading/payment` (5 route)

**Files:**
- Create: `internal/trading/payment/{dto,mapper,vnpayreturn,service,store_dynamic,handler,module}.go`, test cùng tên, `service_integration_test.go`, `testdata/dto.cau-hinh.json`, `testdata/dto.jsonl` (sinh); `db/query/trading/payment.sql`
- Modify: `cmd/api/wire_trading.go`, `cmd/api/router_test.go` (`publicRoutes`: `GET /api/v1/webhooks/vnpay/return`)

**Interfaces:**
- Consumes: Task 1.
- Produces: `payment.New(payment.Deps) *payment.Module`, `Mount`; `Deps{DB *pgxpool.Pool; Guards guard.Set; Env string; Loc *time.Location}`.

| Route | Guard | Thân |
|---|---|---|
| `GET /payments/providers` | `PaymentRead`, **60/60 s** | mảng `{name, displayName, logoUrl, enabled}` |
| `GET /payments/{id}` | `PaymentRead`, **60/60 s** | `id, groupId, status, provider, amount, refundedAmount, currencyCode, paidAt, failedAt, refundedAt, expiredAt, failureCode, createdAt` |
| `GET /admin/payments` | `PaymentReadAll`, **30/60 s** | **mảng trần** object Prisma: `id, groupId, userId, amount, refundedAmount, currencyCode, provider, providerTxnId, status, paidAt, expiredAt, failedAt, refundedAt, metadata, failureCode, version, createdAt, updatedAt` |
| `GET /admin/payments/{id}/transactions` | `PaymentReadAll`, mặc định | mảng `id, paymentId, type, status, amount, providerRef, providerCode, errorMessage, rawRequest, rawResponse, createdAt` |
| `GET /webhooks/vnpay/return` | `g.PublicRL(30, time.Second)` | JSON trần |

Rate limit riêng: `g.ProtectedCSRFRL(60, time.Minute, guard.JWTLai(), guard.Perm(p))`. `TestHopDongRouteGuard` **không** so số rate limit, nên Task 5 có chuỗi 429 cho từng route.

- [ ] **Step 1: Corpus.** `admin` ← `modules/payment/dto/admin-payment-filter.dto.js` lớp `AdminPaymentFilterDto`, `them`: `status=paid`, `provider=MOMO`, `minAmount=1&minAmount=2`, `cursor=a&cursor=b`, `fromDate=` với `2026-12-01`, `2026-12-12T10:00+07`, `2026-W51`, `2026-02-31`, `12/12/2026`.
- [ ] **Step 2: Test hỏng** `TestSchema_KhopCorpusNode`. `status` IsEnum `PENDING, COMPLETED, FAILED, EXPIRED, REFUNDED` (không đổi hoa); `provider` chỉ `VNPAY, MOCK` (**thiếu MOMO**, port nguyên); `userId`, `groupId` IsUUIDAll; `fromDate`, `toDate` IsDateString; `minAmount`, `maxAmount`, `cursor` `KhongKiem`; `limit` như Task 2.
- [ ] **Step 3: Test hỏng** `TestVNPayReturn` cho `traVNPay(q jsquery.Query) []byte`:

| Query | Thân |
|---|---|
| `vnp_ResponseCode=00&vnp_TransactionStatus=00&vnp_TxnRef=p1&vnp_TransactionNo=123` | `{"success":true,"paymentId":"p1","providerTxnId":"123","responseCode":"00"}` |
| `vnp_ResponseCode=24&vnp_TxnRef=p1` | `{"success":false,"paymentId":"p1","responseCode":"24"}` (key vắng thì bỏ) |
| rỗng | `{"success":false}` |
| `vnp_TxnRef=a&vnp_TxnRef=b` | `"paymentId":["a","b"]` |
| `vnp_ResponseCode=00&vnp_ResponseCode=00&vnp_TransactionStatus=00` | `success` false, `"responseCode":["00","00"]` |

- [ ] **Step 4: Test hỏng** `TestCong`: `Env` khác `production` ⇒ `VNPAY` (`VNPay`, `/logos/vnpay.svg`), `MOMO` (`MoMo`, `/logos/momo.svg`), `MOCK` (`Mock (Dev)`, `/logos/mock.svg`), đều `enabled` true; `production` ⇒ hai cổng đầu (spec §5.10(h)).
- [ ] **Step 5:** FAIL → viết `dto.go`, `mapper.go`, `vnpayreturn.go` → PASS.
- [ ] **Step 6: SQL.** `payment.sql`: `PaymentTheoID :one` (mọi cột), `GiaoDichCuaPayment :many` (`ORDER BY created_at DESC`, không khoá phụ). `store_dynamic.go`: `danhSachAdmin` trên `trading.payments`: filter bằng nhau, `created_at >=` và `<=`, `amount >=` và `<=`, `pagination.KeysetPrisma("trading.payments", [created_at giảm, id giảm], cursor)`, `LIMIT ? OFFSET ?` (OFFSET 1 khi có cursor); take đúng `limit`, **không** +1. `make sqlc`, `go test ./test/arch/ -short` → PASS.
- [ ] **Step 7: Test hỏng** tích hợp:
  - `TestThanhToan_NguoiKhac_404`: của người khác, của ADMIN xem hộ, `user_id` NULL, id không có ⇒ cùng 404 `Payment <id nguyên văn> not found`, `code` `NOT_FOUND`.
  - `TestAdminDanhSach_Tien`: `minAmount=1e5&maxAmount=0x30D40` lọc đúng [100000, 200000]; `minAmount=` ⇒ bỏ qua; `minAmount=abc` hay key lặp ⇒ 500, không phải 400.
  - `TestAdminDanhSach_ConTro`: 5 payment trùng `created_at`, lật `limit=2` bằng id dòng cuối ⇒ đủ 5; cursor không phải uuid hay key lặp ⇒ 500; cursor là uuid không có ⇒ `[]`; cursor trỏ dòng ngoài filter vẫn làm mốc và nuốt một dòng hợp lệ (OFFSET 1, như Prisma).
  - `TestAdminDanhSach_Ngay`: `fromDate`, `toDate` bao hai đầu; ngày không múi giờ đọc theo `Loc`; `2026-W51` (qua DTO, `new Date` hỏng) ⇒ 500.
  - `TestGiaoDich`: payment không có ⇒ 404; có mà chưa giao dịch ⇒ `[]`.
- [ ] **Step 8:** FAIL → viết `store_dynamic.go`, `service.go`, `handler.go`, `module.go`, nối dây → `go test -race ./internal/trading/payment/ ./cmd/api/ -run 'ThanhToan|Admin|GiaoDich|VNPay|Cong|Schema|Router|HopDongRouteGuard' -count=1` PASS.

### Task 4: Module `trading/refund` (4 route)

**Files:**
- Create: `internal/trading/refund/{dto,mapper,service,store_dynamic,handler,module}.go`, test cùng tên, `service_integration_test.go`, `testdata/dto.cau-hinh.json`, `testdata/dto.jsonl` (sinh); `db/query/trading/refund.sql`
- Modify: `cmd/api/wire_trading.go`

**Interfaces:**
- Consumes: Task 1.
- Produces: `refund.New(refund.Deps) *refund.Module`, `Mount`; `Deps{DB *pgxpool.Pool; Guards guard.Set}`. `YeuCau` (key: `id, orderId, userId, reasonCode, reasonText, evidenceUrls, status, adminNote, paymentId, refundedAmount, providerRefundId, createdAt, processedAt`); `YeuCauAdmin` = `YeuCau` rồi `order {id, orderNumber, status, deliveredAt, totalPrice, items[{id, name, quantity, unitPrice, thumbnailUrl}], payment|null {id, provider, amount, status}}`, `user {id, email, name}`; trang `{items, nextCursor}`.

| Route | Quyền (rate limit mặc định) |
|---|---|
| `GET /refund-requests/me`, `GET /refund-requests/{id}` | `authz.OrderRead` |
| `GET /admin/refund-requests`, `GET /admin/refund-requests/{id}` | `authz.RefundManage` |

- [ ] **Step 1: Corpus** `list` ← `modules/refund/dto/refund-request-filter.dto.js` lớp `RefundRequestFilterDto`, `them` `status=pending`, `status=PENDING&status=PENDING`. **Test hỏng** `TestSchema_KhopCorpusNode`: `status` hoa, IsEnum `PENDING, APPROVED, REJECTED, CANCELLED`; `cursor` IsString; `limit` 1–**50**, mặc định 20.
- [ ] **Step 2: Test hỏng** `TestTenHang` cho `tenHang(skuInfo []byte, sku uuid.UUID) string`: `{"name":" Áo "}` ⇒ `" Áo "` (chỉ kiểm rỗng, không cắt); `{"name":"  "}`, `{"name":5}`, `{}`, `[{"name":"x"}]`, `"x"`, NULL ⇒ `SKU ` + 8 ký tự đầu của id. `TestDungYeuCau`: `refundedAmount` NULL ⇒ `null`, `50000.0000` ⇒ `"50000"`.
- [ ] **Step 3:** FAIL → viết `dto.go`, `mapper.go` → PASS.
- [ ] **Step 4: SQL.** `refund.sql`: `YeuCauTheoID :one`; đọc chéo `DonCuaYeuCau :many` và `DongHangCuaDon :many` (theo `ANY`, dòng hàng không `ORDER BY`), `NguoiYeuCau :many` (`id, email, name`), `PaymentTheoLo :many`, `PaymentCuoiCuaNhom :one` (`WHERE group_id = … ORDER BY created_at DESC LIMIT 1`, gọi từng dòng như Nest để cùng cách chọn khi trùng giờ). `store_dynamic.go`: danh sách theo `user_id` (tuỳ chọn), `status`, `KeysetPrisma("trading.refund_requests", …)`, `LIMIT` limit + 1, `OFFSET` 1 khi có cursor. `make sqlc`, `go test ./test/arch/ -short` → PASS.
- [ ] **Step 5: Test hỏng** tích hợp:
  - `TestCuaToi_LatTrang`: 5 yêu cầu trùng `created_at`, `limit=2` ⇒ đủ 5, `nextCursor` là id dòng cuối trang, trang cuối null.
  - `TestMotYeuCau_Quyen`: không có ⇒ 404 `Refund request not found`; của người khác ⇒ 403 `Not your refund request`, **kể cả** ADMIN; admin route xem được mọi yêu cầu.
  - `TestAdmin_Payment`: `payment_id` có ⇒ đúng payment đó, dù nhóm có payment mới hơn; `payment_id` trỏ dòng không còn ⇒ `payment: null` (không lùi sang nhóm); `payment_id` NULL ⇒ payment mới nhất của `group_id`; đơn không nhóm ⇒ `null`.
- [ ] **Step 6:** FAIL → viết phần còn lại, nối dây → `go test -race ./internal/trading/refund/ ./cmd/api/ -run 'CuaToi|MotYeuCau|Admin|TenHang|Dung|Schema|HopDongRouteGuard' -count=1` PASS.
- [ ] **Step 7:** `make test`, `make lint` xanh. Chưa commit: Task 5 còn có thể sửa code.

### Task 5: Replaydiff với Nest thật, hai bên chung DB

**Files:**
- Create: `test/testdb/seed/trading-ks4b2.sql`, `trading-ks4b2.redis.json`, `scripts/probe/sinh-muc-4b2.mjs`, `test/golden/offline/trading.muc.jsonl` (sinh), `test/shadow/replaydiff/kichban4b2.go`, `cmd/api/trading_xuyen_test.go`
- Modify: `scripts/probe/p-offline.mjs` (mục `trading`; `x-correlation-id: ks4b2-offline`, `user-agent: ks4b2-probe`), `test/shadow/replaydiff/chay.go` (`RouteCua`; `DungYeuCau` đặt đúng hai header trên), `cmd/api/replaydiff_sp4b_test.go` (`TestReplaydiff_4b2`), `cmd/api/golden_fixture_test.go` (thêm `"trading"`), `cmd/api/cart_xuyen_test.go` (`moHaiBenChungDB` kiểm có `dist/modules` thay vì `<module>.controller.js`)

**Interfaces — Produces:** `replaydiff.KichBan4b2(file string) ([]BienThe, error)`, `RouteTrading4b2 []string` (13), `SoBienTheMuc4b2`. Mục `trading` của `p-offline` là nơi lát 3–5 thay đồ giả bằng đồ thật.

- [ ] **Step 1: Mục `trading`.** Controller thật: `OrderController`, `PaymentController`, `VNPayWebhookController`, `RefundAdminController`, và **hai** lớp cùng tên `RefundController` (`payment/admin/refund.controller.js`, `refund/refund.controller.js`). Provider thật: `OrderService`, `OrderStatsService`, `OrderRepository`, `PaymentService`, `PaymentRepository`, `PaymentProviderRegistry`, `RefundService`, `OutboxWriterService`, `IdempotencyService`, `IdempotencyInterceptor`, audit của `auditProbe()`. `PAYMENT_PROVIDER` = ba object `{name}` theo thứ tự `VNPAY, MOMO, MOCK` (`payment.module.ts:48-50`). Đồ giả: `StockService`, `EventBus`, `VoucherService`, `PaymentConfig`, `PaymentMetrics` (DI đòi thêm lớp nào thì cũng vậy) dùng `camCham(ten)`, một Proxy ném `probe: lát 2 không được chạm <ten>.<method>`, trừ `then`, `constructor`, symbol và hook vòng đời Nest thì trả `undefined`. `bang`: `trading.orders`, `trading.order_items`, `trading.payments`, `trading.refund_requests` theo `id` (chứng minh không ghi).
- [ ] **Step 2: Seed** (nạp sau `auth-seed.sql`; `TRUNCATE` các bảng trading, **không** `DELETE`, để thứ tự heap hai database giống nhau; ghi bảng này vào đầu file):

| Dữ liệu | Nội dung |
|---|---|
| Phiên | USER 049941; `user2` 049945 không có gì; `user3` 049942; `chushop` 049944 role USER, chủ `c2` (dev: 1.999/2.000 chủ shop có role USER); SELLER `…0a02` chủ `c1`; `seller2` 049946 role SELLER không shop; ADMIN không shop |
| Đơn của USER | đủ 8 trạng thái, trải `c1` và `c2`; 3 đơn cùng `created_at`; một nhóm `g1` hai shop; tiền `250000.5`, `0.0001`, `999999999999999`; `shipping_address` có khoá số, `1.0`, số quá 2^53, `<b>`, dấu; có đơn đủ `applied_coupon`, `idempotency_key`, `delivered_at`; một đơn không dòng hàng |
| Đơn của `user3` | 25 đơn (`generate_series`), 10 đơn đầu cùng `created_at` |
| Đơn mồ côi | `user_id` NULL |
| Dòng hàng | một đơn 3 dòng; SKU không còn; `sku_info` NULL, `[]`, có `name`, `name` toàn dấu cách; `attributes` khó như seed lát 1 |
| Mốc 7 ngày của `c1` | SHIPPED `updated_at` đúng mốc, mốc − 1 ms, mốc + 1 ms |
| Lịch sử | một đơn 3 dòng, hai dòng cùng `created_at`, `metadata` NULL và object; một đơn không lịch sử |
| Payment | 5 trạng thái × 3 cổng; 5 payment cùng `created_at`; `user_id` NULL; `metadata.needsRefund`; hoàn một phần; nhóm có hai payment (EXPIRED rồi COMPLETED) |
| Giao dịch | 3 loại × 3 trạng thái, hai dòng cùng `created_at`, `raw_request` và `raw_response` khó |
| Yêu cầu hoàn | đủ 4 trạng thái, 5 lý do; 5 dòng cùng `created_at` (mỗi dòng một đơn: unique `(order_id, status)`); `evidence_urls` `{}`, hai URL, NULL; bốn ca payment của `TestAdmin_Payment`; một của `user3` |

- [ ] **Step 3: Biến thể** (`sinh-muc-4b2.mjs`, khuôn `sinh-muc-4b1.mjs`). Mọi route có guard: `caAuth` (không token, token rác) và mọi phiên ở seed. Thêm:

| Route | Biến thể |
|---|---|
| `GET /orders` | `limit` 1, 100, 0, 101, `abc`, `1.5`; `status` hoa, thường, sai; `statuses` CSV, có cách, key lặp, rỗng, sai; `status` cùng `statuses`; `groupId` có, không có, sai; `scope` `buyer`, `SELLER`, sai; `scope=seller` kèm `status`, kèm `statuses`, kèm `groupId`; mọi dòng bảng `TestGiaiConTro`, cộng cursor hỏng với `scope=seller` của `user2`; key thừa; gạch cuối |
| `GET /orders/seller/stats` | SELLER, `seller2`, ADMIN, USER, `chushop`; query lạ |
| `GET /orders/{id}`, `…/timeline` | mỗi đơn đặc biệt ở seed; chủ đơn, chủ shop, ADMIN, người khác; id HOA, rác, không có, đơn mồ côi |
| `GET /payments/providers` | mọi role; query lạ |
| `GET /payments/{id}` | mỗi trạng thái; của người khác; ADMIN; `user_id` NULL; id HOA, rác, không có |
| `GET /admin/payments` | mỗi filter đúng và sai; `provider=MOMO`; tiền `1e5`, `0x30D40`, `-1`, `Infinity`, `NaN`, `abc`, rỗng, key lặp; ngày như corpus; `limit` như trên; cursor đúng, ngoài filter, không có, rác, HOA, key lặp, rỗng |
| `GET /admin/payments/{id}/transactions` | có, rỗng, không có, rác, HOA |
| `GET /refund-requests/me` | `status` hoa, thường, sai; `limit` 1, 50, 51; cursor đúng, của người khác, không có, rác, rỗng |
| `GET /refund-requests/{id}` | mỗi trạng thái; người khác; ADMIN; không có, rác, HOA |
| `GET /admin/refund-requests` | như `me`, cộng mọi ca payment |
| `GET /admin/refund-requests/{id}` | mỗi ca payment; không có, rác |
| `GET /webhooks/vnpay/return` | bảng `TestVNPayReturn`; có token rác; `%E1%BA%A1`, `%zz`, `+`; key không `vnp_` |

- [ ] **Step 4: Chuỗi** trong `KichBan4b2`:
  - lật hết trang của `user3` với `limit=3` bằng `nextCursor` của chính bên đang chạy, thêm ký hiệu `{nextCursor:N}` cạnh `{id:N}` (`ThayIDBuoc`); cùng cách cho `refund-requests/me` và `admin/refund-requests`;
  - stats hai lần liên tiếp (lần hai từ cache; bộ so Redis có sẵn kiểm luôn giá trị và TTL ±3 s);
  - 429: `payments/providers` 61 lần, `payments/{id}` 61, `admin/payments` 31, `vnpay/return` 31, cùng đồng hồ ⇒ lần cuối 429.
- [ ] **Step 5:** `TestReplaydiff_4b2`, khuôn `TestReplaydiff_4b1`, `cfg.Env = "development"`, `d.Loc` như app Nest offline. Dò lệch một cặp mỗi biến thể trước:

```bash
export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH; set -a; . ./.env; set +a
RUN_CROSS_BACKEND=0 REPLAYDIFF_TOI_THIEU_ROUTE=1 REPLAYDIFF_TOI_THIEU_BIEN_THE=1 RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run TestReplaydiff_4b2 -v
```

  FAIL ở cổng số cặp là đúng; chỉ đọc cột diff. Nest khác bảng trong plan thì Nest đúng: sửa code và sửa dòng plan đó. Không thêm luật bỏ qua vào bộ so.
- [ ] **Step 6:** Bản production của `providers`: chạy `NODE_ENV=production node scripts/probe/p-offline.mjs --module trading --chup <muc>` cho `GET /api/v1/payments/providers`; thân phải bằng kỳ vọng production của `TestCong`.
- [ ] **Step 7:** `trading_xuyen_test.go`, trên `moHaiBenChungDB(t, "trading", "trading-ks4b2.sql")`:
  - `TestTrading_LatTrangXenKe`: `GET /orders?limit=3` của `user3`, trang lẻ gọi Go, trang chẵn gọi Nest, dùng `nextCursor` của bên trước ⇒ đủ 25 đơn, không lặp; mỗi trang gọi cả hai bên và thân **bằng nhau từng byte**.
  - `TestTrading_CacheThongKeChung`: Nest tính và ghi cache → sửa một đơn trong DB → Go trả số cũ (đọc cache của Nest) → `DEL stats:seller:<id>` (việc Nest làm khi đổi trạng thái) → Go tính số mới và ghi cache → Nest trả đúng số mới từ cache của Go; thân hai bên bằng nhau.
- [ ] **Step 8:** Lượt đủ: `RUN_CROSS_BACKEND=0 RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run 'TestReplaydiff_4b2|TestTrading_|TestCart_|TestGoldenFixture_MoiRuleShadowGoCoGolden' -v` → PASS, ≥ 100 cặp mỗi route, 0 diff. Ghi bảng số cặp và dấu bảng.
- [ ] **Step 9:** `make test`, `make lint`. **DỪNG**, gửi chủ dự án tóm tắt code và bảng số cặp. Duyệt thì hai commit: `feat(sp4b): 13 route chỉ đọc đơn, thanh toán, hoàn tiền theo Nest 3ed244e (chưa cắt)`, `test(sp4b): replaydiff 13 route chỉ đọc và lật trang xen kẽ Go/Nest`. Sau đó `make sqlc-drift` xanh (lệnh so với bản đã commit).

### Task 6: Sổ lỗi, smoke, so trên dữ liệu dev, runbook

**Files:**
- Create: `scripts/so-doc-4b2.sh`, `docs/runbook-sp4b-lat2.md`
- Modify: `docs/nest-bugs.md`, `scripts/smoke-sp3.sh`

- [ ] **Step 1:** `nest-bugs.md`, mỗi dòng trỏ test hay biến thể khoá:

| Mã | Lỗi |
|---|---|
| NB-120 | `GET /orders?scope=seller` bỏ qua im lặng `statuses` và `groupId` |
| NB-121 | cursor giải mã được nhưng sai nội dung (thiếu `createdAt`, `id` không phải uuid) ra 500 thay vì 400; cursor không phải uuid của `refund-requests` và `admin/payments` cũng 500 |
| NB-122 | `GET /admin/payments`: `minAmount`, `maxAmount` không được kiểm, chuỗi rác hay key lặp ra 500 |
| NB-123 | `GET /admin/payments?provider=MOMO` ra 400: DTO quên MOMO |
| NB-124 | `GET /orders*` trả cả `idempotencyKey` cho chủ shop; `GET /admin/payments` trả `metadata` và `version` thô |
| NB-125 | `GET /webhooks/vnpay/return` không kiểm chữ ký: ai cũng dựng được URL ra `success: true` (không ghi gì) |
| NB-126 | thứ tự dòng hàng của đơn, và lịch sử hay giao dịch trùng `created_at`, không xác định |

- [ ] **Step 2:** Smoke lát `4b2` trong `smoke-sp3.sh` (`so=8`), 27 ca, không ghi DB:

| Route | Ca |
|---|---|
| 12 route có guard | `an` 401 |
| `/orders` | `tok` 200; `tok` `?limit=0` 400 `limit must not be less than 1` |
| `/orders/seller/stats` | `tok` 403 `Chỉ seller được truy cập stats` |
| `/orders/{id}` | `tok` id rác 400 `uuid is expected`; `tok` id vắng 404 `không tồn tại` |
| `/orders/{id}/timeline`, `/payments/{id}`, `/refund-requests/{id}` | `tok` id vắng 404 |
| `/payments/providers`, `/refund-requests/me` | `tok` 200 |
| `/admin/payments`, `/admin/payments/{id}/transactions` | `tok` 403 `lacks 'payment:read-all'` |
| `/admin/refund-requests`, `/admin/refund-requests/{id}` | `tok` 403 `lacks 'refund:manage'` |
| `/webhooks/vnpay/return` | `an` 200 |

- [ ] **Step 3: `scripts/so-doc-4b2.sh <email>`** so hai gốc URL `A` (mặc định Go `http://localhost:8180`) và `B` (mặc định Nest `http://localhost:8100`) trên dữ liệu thật, vì dev có 150.000 đơn mà replay chỉ có seed. Login một lần, rồi gọi hai bên cùng URL, so status và thân (bỏ `correlationId`), in số cặp và số lệch, thoát 1 khi có lệch:
  - `GET /orders` lật hết trang với `limit=20` và `limit=7`; mỗi `status`; `statuses=PAID,PROCESSING`; lặp lại với `scope=seller` và `limit=20`;
  - `GET /orders/{id}` và `/timeline` của **mọi** đơn thu được;
  - `payments/providers`, `refund-requests/me`.

  Giữ dưới 100 request mỗi path (hai bên chung bộ đếm rate limit). Tài khoản dùng: `user_000691@flashsale.com` (109 đơn, 29 mốc giờ) và `user_001336@flashsale.com` (chủ shop 110 đơn). Script chỉ `GET` sau login; login và logout để lại 2 dòng audit và một phiên.
  Dev **không có** payment, giao dịch hay yêu cầu hoàn nào (đo 2026-12-25), nên bảy route đọc chúng (`/payments/{id}`, hai `/admin/payments*`, bốn `*refund-requests*`) chỉ được chứng minh bằng replay; runbook ghi rõ điều này.
- [ ] **Step 4: Runbook**, khuôn `runbook-sp4b-lat1.md` (trỏ sang, không chép lại). Nội dung riêng:
  - điều kiện: binary Go từ commit Task 5; bảng số cặp replay; cách nhận ra binary cũ (`GET :8180/api/v1/orders` không token ra 404 thay vì 401);
  - `so-doc-4b2.sh` chạy thẳng hai cổng **trước** khi cắt rule nào, 0 lệch mới cắt. **Cần chủ dự án đồng ý** vì có login;
  - 13 rule, ba lần HUP, rule tĩnh đứng trước rule `{id}` cùng tiền tố (ID-003). Viết gọn ở đây; trong `routes.yaml` viết dạng khối như các rule khác:

```yaml
# 4b2a — tĩnh và công khai
- {match: "GET /api/v1/orders/seller/stats", mode: go}
- {match: "GET /api/v1/payments/providers", mode: go}
- {match: "GET /api/v1/refund-requests/me", mode: go}
- {match: "GET /api/v1/webhooks/vnpay/return", mode: go}
# 4b2b — người mua, người bán
- {match: "GET /api/v1/orders", mode: go}
- {match: "GET /api/v1/orders/{id}/timeline", mode: go}
- {match: "GET /api/v1/orders/{id}", mode: go}
- {match: "GET /api/v1/payments/{id}", mode: go}
- {match: "GET /api/v1/refund-requests/{id}", mode: go}
# 4b2c — admin
- {match: "GET /api/v1/admin/payments", mode: go}
- {match: "GET /api/v1/admin/payments/{id}/transactions", mode: go}
- {match: "GET /api/v1/admin/refund-requests", mode: go}
- {match: "GET /api/v1/admin/refund-requests/{id}", mode: go}
```

  - thử đủ 13 rule trong một `git worktree` riêng, **không** sửa `routes.yaml` của checkout này (proxy dev đọc nó khi nhận HUP): `go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard'` xanh; ghi kết quả vào runbook;
  - sau mỗi HUP: smoke 4b2 qua proxy, `A=http://localhost:8000 scripts/so-doc-4b2.sh …`, 5 phút xem log Go không có 5xx; lùi: đổi `nest`, HUP (không có dữ liệu phải dọn);
  - việc còn lại trước lát 3: chủ dự án chạy lượt sandbox VNPay (spec §9) và xử lý SKU giá lẻ `5b1b0000-0000-7000-8000-000000000304`.
- [ ] **Step 5:** `bash -n scripts/smoke-sp3.sh && bash -n scripts/so-doc-4b2.sh`; mọi ca smoke khớp một biến thể replay (cùng status và thông điệp).
- [ ] **Step 6: Cổng cuối.** `make test` và `make lint` chạy song song. Rồi **lần lượt**, vì chung Redis DB15: `make test-int`; `TestReplaydiff_4b2`, `TestReplaydiff_4b1`, `TestReplaydiff_3f` (hồi quy harness, `jsquery`); `TestReplayWorker` phần `product-view` (hồi quy `DecimalJS`); `TestAuthdiff_*`. `make sqlc-drift` cuối cùng, một mình.
- [ ] **Step 7:** **DỪNG**, xin duyệt hai việc trong một tin: commit `docs(sp4b): runbook cắt lát 2, NB-120…126, smoke 4b2`; push. Push xong chờ CI xanh. Deploy và cắt là việc riêng theo runbook.
