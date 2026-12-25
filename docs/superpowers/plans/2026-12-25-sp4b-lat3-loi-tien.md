# SP4b lát 3 — Lõi tiền (6 route, 2 cron) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port sáu route đặt hàng và thanh toán cùng cron `payment-expiry`, `order-expiry` của Nest `3ed244e` sang Go, 0 diff trên replaydiff (trừ ID-043, ID-044 đã duyệt), chạy xen kẽ được với Nest trên cùng DB, kèm runbook cắt.

**Architecture:** Bốn chặng theo thứ tự cắt của spec §6, mỗi chặng tự đứng được và dừng chờ duyệt commit: (A) `preview-discount` với bộ tính giảm giá trong `marketing/voucher`; (B) ba webhook với chữ ký cổng và chuyển trạng thái đơn; (C) `POST /payments`, mock tự xác nhận, `payment-expiry`; (D) `POST /checkout`, giữ kho trong `catalog/stock`, saga, `order-expiry`. Phần thuần (giảm giá, chữ ký) khoá bằng corpus sinh từ class thật của Nest; phần có DB khoá bằng app Nest offline với cổng MoMo giả.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, `shopspring/decimal`, chi, go-redis, robfig/cron; `jsquery`/`jsbody`/`jsjson`, `idempotency`, `outbox`, `audit`, `breaker`, `dtocorpus`, `replaydiff`; Node `v24.15.0`.

**Spec:** [`docs/superpowers/specs/2026-12-24-sp4b-trading-design.md`](../specs/2026-12-24-sp4b-trading-design.md) (§3, §5.1, §5.2, §5.6, §5.10, §6 lát 3, §7, §8, §9, §10).

## Global Constraints

- Oracle: Nest `3ed244e`, `backend/src/modules/{checkout,payment,order,voucher,stock,saga}`. Port nguyên hành vi, kể cả lỗi (Task 11 ghi NB). Sai khác duy nhất được phép: **ID-043** (không tạo job `reservation-expiry`) và **ID-044** (nhận voucher trong cùng tx với đơn); ghi cả hai vào `docs/intentional-diffs.md` ở Task 2 (ID-044) và Task 10 (ID-043).
- Không đổi DDL, không thêm gói Go. `routes.yaml` **không đổi** trong plan này.
- Tiền: `shopspring/decimal`. Nhân, chia trong bộ tính giảm giá làm tròn **20 chữ số có nghĩa, nửa lên** như decimal.js của Prisma (đo: `precision 20`, `rounding 4`). Ra JSON: cột Prisma và `preview-discount` theo `Decimal.toString()` (`.String()`), `totalAmount` và outbox theo `StringFixed(4)`.
- Không `time.Now()` trong code domain. `created_at`, `updated_at`, `paid_at`… là đồng hồ app cắt tới ms. Riêng `catalog.inventories.updated_at` là `NOW()` của DB và `catalog.inventory_ledger.created_at` là mặc định của DB, như Nest.
- Hạn tx: checkout và các tx không ghi hạn ⇒ `pg.HanTxTheoEnv(Env)`; webhook `pg.HanTx{Cho: <của HanTxTheoEnv>, Tong: 10s}`; mỗi payment hết hạn 8 s; `order-expiry` `{Cho: 5s, Tong: 30s}`.
- Mọi route ghi, kể cả `GET /webhooks/vnpay/ipn`, bọc `guard.KhongHuyCtx`.
- Dùng chung với Nest từng ký tự: khoá Redis `cron:payment-expire`, `stats:seller:<userId>`; endpoint idempotency `POST /api/v1/payments`; `orders.idempotency_key` = `<userId>:<key>_<shopId>`; ledger key `sha256("<orderId>:<skuId>:RESERVE")` hex.
- Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff. Test cần hạ tầng chạy **lần lượt**; sau khi nạp `.env` mọi `go test` gọi thẳng đặt `RUN_CROSS_BACKEND=0` ở đầu.
- Theo `AGENTS.md`: commit thẳng `master`, không trailer; **dừng xin duyệt** ở cuối mỗi chặng (commit code và test) và cuối Task 11 (docs; rồi push). Không in giá trị bí mật của cổng thanh toán ra log, test hay docs.
- Không đưa vào commit `.claude/settings.json` và `docs/phong-van/02-kien-thuc-go.md`.

**Env mới của Go** (cùng tên, mặc định và luật Joi với `env.validation.ts:47-64, 81-82`; sai luật ⇒ không boot):

| Biến | Luật, mặc định |
|---|---|
| `PAYMENT_TIMEOUT_MINUTES` / `_EXPIRY_BATCH_SIZE` / `_EXPIRY_LOCK_TTL_SECONDS` | nguyên 1–60 (15) / 1–1000 (100) / 10–300 (50) |
| `VNPAY_TMN_CODE`, `VNPAY_HASH_SECRET`, `VNPAY_IPN_URL` | tuỳ chọn, cho rỗng |
| `VNPAY_BASE_URL`, `VNPAY_LOCALE` | `https://sandbox.vnpayment.vn/paymentv2/vpcpay.html`; `vn` hay `en` (`vn`) |
| `MOMO_PARTNER_CODE`, `_ACCESS_KEY`, `_SECRET_KEY`, `_ENDPOINT`, `_IPN_URL`, `_REDIRECT_URL` | không kiểm lúc boot; vắng thì lỗi **lúc gọi** (`getOrThrow`) |
| `MOCK_PAYMENT_DELAY_MS`, `_FAIL_RATE`, `MOCK_HASH_SECRET` | nguyên 0–60000 (3000); 0–1 (0); ≥ 10 ký tự (`mock-dev-secret-not-for-production`) |
| `RESILIENCE_MOMO_CHARGE_TIMEOUT_MS`, `_ERROR_THR_PCT` | ≥ 100 (5000); 1–100 (50) |
| `THROTTLER_CHECKOUT_RATE`, `THROTTLER_CHECKOUT_CAP` | 0.166; 10 |

## Review Focus

1. **Bấm "Đặt hàng" hai lần, hay gửi lại vì mạng chậm:** cùng `Idempotency-Key` trả lại đúng đơn cũ, không trừ kho và không trừ voucher lần hai; người khác dùng trùng key thì có đơn riêng → Task 9 `TestDatHang_GuiLai`, `TestDatHang_HaiNguoiCungKey`.
2. **Nhiều người tranh hàng cuối cùng, một nửa qua Go, một nửa qua Nest:** không bán quá kho, ai thua không mất voucher hay giỏ → Task 9 `TestCheckout_KhongBanQuaKho_GoVaNest`, `TestDatHang_ThuaKho_KhongMatGi`.
3. **Tiền đã trừ nhưng đơn vừa hết hạn:** luôn còn dấu `needsRefund`, dòng WEBHOOK và metric; không bao giờ trả lời cổng "xong" mà không ghi gì → Task 5 `TestWebhook_ThanhCongMuon`, `TestWebhook_DuaVoiHetHan`.
4. **Cổng gửi IPN trùng, sai chữ ký, sai số tiền:** không đổi trạng thái hai lần, không nhận tiền giả → Task 5 `TestWebhook_Trung`, biến thể `chu-ky-*`, `so-tien-*`.
5. **Go khởi động lại, hay mất cấu hình cổng, giữa lúc khách đang trả tiền:** route thanh toán ra lỗi có mã thay vì sập tiến trình; payment treo vẫn được cron đóng → Task 6 `TestTao_ThieuCauHinhCong`, Task 7.

## Cần chủ dự án quyết

Plan viết theo cột "Mặc định"; đổi ý thì chỉ sửa chỗ ghi ở cột cuối.

| # | Việc | Mặc định trong plan | Ảnh hưởng nếu đổi |
|---|---|---|---|
| 1 | IPN MoMo mã **đang xử lý** (1000, 7000, 8000, 9000) bị Nest coi là thất bại: payment FAILED và đơn bị huỷ (`momo.provider.ts` `isSuccess` chỉ nhận 0) | port nguyên, ghi NB-127, vì dev chưa từng nhận IPN MoMo thật | theo QĐ4b-1 thì sửa ở Nest trước, chụp lại corpus Task 3 và biến thể MoMo Task 5 |
| 2 | Cắt `preview-discount` trước lượt sandbox VNPay | cho phép: route chỉ đọc, không chạm cổng. Năm route còn lại vẫn chờ sandbox (QĐ4b-9) | chỉ đổi runbook |

**Điều kiện cắt, không chặn viết code** (việc của chủ dự án): lượt sandbox VNPay (spec §9 mục 2); SKU giá lẻ `5b1b0000-0000-7000-8000-000000000304` (`120000.5`, vẫn còn trên dev lúc viết plan, là dòng lẻ duy nhất); chép biến cổng thanh toán từ `.env` của Nest sang `.env` của Go.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/marketing/voucher/giamgia.go` | bộ tính giảm giá thuần (port `discount-calculator.ts`) |
| `internal/marketing/voucher/dungma.go` | `GiamGia`: kiểm mã, ví, trừ lượt trong tx của bên gọi |
| `internal/catalog/stock/stock.go`, `db/query/catalog/stock.sql` | `Giu` (giữ kho + ledger) |
| `internal/trading/checkout/{dto,loi,gom,service,handler,module}.go`, `db/query/trading/checkout.sql` | `POST /checkout`, `POST /checkout/preview-discount` |
| `internal/trading/saga/saga.go`, `db/query/trading/saga.sql` | dòng `saga_states` |
| `internal/trading/order/{trangthai,chuyen,hethan}.go` | máy trạng thái, chuyển trạng thái trong tx, cron `order-expiry` |
| `internal/trading/payment/provider/{vnpay,momo,mock}/` | chữ ký, URL, đọc webhook, gọi MoMo |
| `internal/trading/payment/{cong,tao,webhook,hethan,mocktudong}.go` | registry cổng, tạo payment, xử lý IPN, cron, hẹn giờ mock |
| `internal/platform/cron/khoa.go`, `internal/platform/worker/worker.go` | khoá Redis có token; hai tên worker |
| `scripts/probe/{p-giamgia,p-chuky,sinh-muc-4b3}.mjs` | corpus thuần; biến thể replay |
| `test/shadow/replaydiff/{conggia,kichban4b3}.go`, `cmd/api/{replaydiff_sp4b,replayworker,tien_xuyen}_test.go` | cổng MoMo giả, cổng replay, hai bên chung DB |

Import chéo mới trong `test/arch/policy_test.go` (thêm cùng code dùng nó; DAG đã cho phép): `trading/checkout` → `trading/cart`, `trading/saga`, `marketing/voucher`, `catalog/stock`; `trading/payment` → `trading/order`. `db/ownership.yaml` thêm writer `trading/order` (insert) cho `trading.refund_requests` và reader mới của các bảng đọc chéo.

---

### Task 0: Mốc

**Files:** không.

- [ ] **Step 1:** `git -C /home/ddevtk/code/flash-sale log -1 --format=%h` → `3ed244e`; `backend/dist` mới hơn commit đó. `make test`, `make lint` xanh. Ghi SHA mốc.
- [ ] **Step 2:** Chạy `TestReplaydiff_4b1` làm mốc. Biến thể `gio-chuoi-cung-dong-ho*` có thể lệch thứ tự dòng trùng giờ (đã có từ trước lát 2, chưa rõ cơ chế); mọi biến thể khác phải 0 diff. Đây là mốc hồi quy cho việc mở hàm của `trading/cart` ở Task 9.

## Chặng A — `POST /checkout/preview-discount`

### Task 1: Bộ tính giảm giá

**Files:**
- Create: `internal/marketing/voucher/giamgia.go`, `giamgia_test.go`, `testdata/giamgia.jsonl` (sinh), `scripts/probe/p-giamgia.mjs`

**Interfaces — Produces:**

```go
type DonTinh struct { ShopID uuid.UUID; TienHang, PhiShip decimal.Decimal }
type GiamDon struct { ShopID uuid.UUID; Giam, PhiShip decimal.Decimal }
type GiamShop struct { ShopID uuid.UUID; Tien decimal.Decimal }
type KetQuaGiam struct {
	Don                 []GiamDon
	NenTang, VanChuyen  decimal.Decimal
	Shop                []GiamShop // theo thứ tự mã shop được áp
	TongGiam, PhaiTra   decimal.Decimal
	CanhBao, Chan       []string // không bao giờ nil
}
type maApDung struct {
	ID uuid.UUID; Code, Kind, Type string; GiaTri decimal.Decimal
	ShopID *uuid.UUID; ToiThieu, ToiDa decimal.NullDecimal
}
func apDung(don []DonTinh, nenTang *maApDung, shop []maApDung, ship *maApDung) KetQuaGiam
func phanBo(tong decimal.Decimal, trongSo []decimal.Decimal) []decimal.Decimal
func nhan20(a, b decimal.Decimal) decimal.Decimal
func chia20(a, b decimal.Decimal) decimal.Decimal
```

**Luật** (`discount-calculator.ts:53-169`), theo thứ tự:
1. **Shop:** `TienHang < ToiThieu` ⇒ chặn `Voucher <mã> cần đơn shop ≥ <min>`; không thì cộng vào `Giam` của đơn đó.
2. **Nền tảng:** nền tính là tổng `TienHang − Giam` sau bước 1; dưới mức ⇒ `Voucher <mã> cần đơn ≥ <min>`; tiền giảm chia theo `TienHang − Giam` bằng `phanBo`.
3. **Ship:** mức tối thiểu so với tổng `TienHang`, chặn `Voucher ship <mã> cần đơn hàng ≥ <min>`; số giảm = `min(GiaTri, tổng PhiShip)`, **bỏ qua `Type`** (mã ship kiểu phần trăm thành số tiền, NB-128).
4. Phần trăm: `chia20(nhan20(tiền, GiaTri), 100)` cắt xuống đồng rồi mới so `ToiDa`; cố định: `min(GiaTri, tiền)`.
5. `phanBo` (Hamilton): tổng trọng số 0 ⇒ toàn 0; phần nguyên `floor`, phần dư phát từng đồng theo phần lẻ giảm dần, bằng nhau thì giữ thứ tự (`sort.SliceStable`); vòng phát chạy khi `k < dư`, nên dư `0.5` vẫn phát một đồng.

`chia20`: làm tròn **một lần** từ thương đúng. Lấy `q, r` nguyên của `a·10^k / b` với `k` sao cho `q` có đúng 20 chữ số, rồi nửa lên theo `2r ≥ b`; không dùng `DivRound` rồi làm tròn lại (tròn hai lần).

- [ ] **Step 1: Corpus.** `p-giamgia.mjs` gọi `DiscountCalculator` thật trong dist, PRNG có seed cố định, ≥ 3.000 ca: 1–8 đơn; tiền 1 … 999.999.999.999.999 và số lẻ `.5`, `.0001`; ba loại mã có hay không, bật tắt `ToiThieu`, `ToiDa`; phần trăm `12.5`, `33.3333`, `100`, `150`; trọng số bằng nhau; đơn 0 đồng. Kèm ca tay của spec §5.6: 12,5% của 99.999 ⇒ 12.499. Mỗi dòng: đầu vào và `perOrder`, `breakdown`, `totalDiscount`, `finalAmount`, `warnings`, `blocking` dạng chuỗi.
- [ ] **Step 2: Test hỏng** `giamgia_test.go`:
  - `TestApDung_KhopCorpusNode`: mọi dòng corpus bằng nhau từng chuỗi; đếm dòng ≥ 3.000 để corpus rỗng không xanh giả.
  - `TestPhanBo`: `(100, [1,1,1])` ⇒ `34, 33, 33`; `(1, [1,1])` ⇒ `1, 0`; `(0.5, [1,1])` ⇒ `1, 0`; `(5, [0,0])` ⇒ `0, 0`.
  - `TestChia20`: `1/3` ⇒ `0.33333333333333333333`; `2/3` ⇒ `0.66666666666666666667`; `999999999999999*33.3333` qua `nhan20` có đúng 20 chữ số.
- [ ] **Step 3:** `go test ./internal/marketing/voucher/ -run 'TestApDung|TestPhanBo|TestChia20'` → FAIL (chưa có hàm). **Step 4:** Viết `giamgia.go`. **Step 5:** Chạy lại → PASS.

### Task 2: Kiểm mã và route `preview-discount`

**Files:**
- Create: `internal/marketing/voucher/dungma.go`, `dungma_integration_test.go`; `internal/trading/checkout/{dto,gom,service,handler,module}.go` và test; `db/query/trading/checkout.sql`; `test/testdb/seed/trading-ks4b3.sql`, `trading-ks4b3.redis.json`; `scripts/probe/sinh-muc-4b3.mjs`, `test/golden/offline/tien.muc.jsonl` (sinh); `test/shadow/replaydiff/kichban4b3.go`
- Modify: `db/query/marketing/voucher.sql`; `cmd/api/wire_trading.go`; `scripts/probe/p-offline.mjs` (module `tien`); `test/shadow/replaydiff/chay.go` (`RouteCua`); `cmd/api/replaydiff_sp4b_test.go` (`TestReplaydiff_4b3`); `docs/intentional-diffs.md` (ID-044); `test/arch/policy_test.go`; `db/ownership.yaml`

**Interfaces — Produces:**

```go
// marketing/voucher
type DB = marketingdb.DBTX
type CheDoVi int
const (
	KhongNhan    CheDoVi = iota // preview: thiếu ví ⇒ chặn
	CoiNhuDaNhan                // trước tx checkout: mã nhận được thì coi như đã có ví, KHÔNG ghi (ID-044)
	NhanTrongTx                 // trong tx checkout: INSERT ví
)
type GiamGia struct{ /* now */ }
func NewGiamGia(now func() time.Time) *GiamGia
func (g *GiamGia) Tinh(ctx context.Context, db DB, uid uuid.UUID, don []DonTinh, ma []string, cd CheDoVi) (KetQuaGiam, error)
// trading/checkout
const PhiShip = 30000
func gomTheoShop(ds []dongChon) []nhomShop // giữ thứ tự gặp; ShopName NULL ⇒ ""
type Deps struct { DB *pgxpool.Pool; Redis *goredis.Client; Guards guard.Set; Audit *audit.Bo; Now func() time.Time; Env string; Logger *slog.Logger; SinhV7 *uuidv7.Sinh; SinhUUID func() string; Hex6 func() string }
func New(Deps) *Module
```

**`Tinh`** (`voucher.service.ts:128-222`): bỏ mã rỗng, khử trùng giữ thứ tự đầu; không còn mã ⇒ `apDung` không mã. Mỗi mã theo thứ tự, lỗi đầu tiên thắng:

| Kiểm | Chuỗi chặn |
|---|---|
| không có, hay `deleted ≠ 0` | `Voucher <mã> không tồn tại` |
| `is_active` tắt | `<mã>: Voucher đã bị tắt` |
| campaign tắt, `end_date ≤ now`, `start_date > now` | `<mã>: Voucher hết hạn hoặc chưa bắt đầu` |
| `usage_limit > 0` và đã đủ lượt | `<mã>: Voucher đã hết lượt` |
| chưa có ví | `KhongNhan`: `Voucher <mã> chưa có trong ví`; `NhanTrongTx`: `INSERT … ON CONFLICT DO NOTHING` 0 dòng ⇒ `<mã>: không claim được` |
| ví đã dùng / `expires_at ≤ now` | `Voucher <mã> đã sử dụng` / `Voucher <mã> đã hết hạn` |
| mã shop thứ hai cùng shop / shop không có trong đơn | `Mỗi shop chỉ được 1 voucher (<mã> bị bỏ)` / `Voucher <mã>: shop không có trong đơn` |

Hết vòng: `Chỉ chọn 1 voucher platform`, `Chỉ chọn 1 voucher ship` (vẫn áp mã đầu). Chuỗi của `apDung` đứng **trước** các chuỗi này. Lượt dùng mỗi người (`per_user_limit`) Nest không kiểm (NB-129).

**Route:** `ProtectedCSRF(JWTLai(), Perm(CartRead))`, 201, `msg` mặc định. Đọc giỏ ACTIVE **không tạo mới**; không có giỏ hay không dòng nào được chọn ⇒ `{"perOrder":[],"breakdown":{"platform":"0","shop":{},"shipping":"0"},"totalDiscount":"0","finalAmount":"0","warnings":[],"blocking":["Cart trống"]}`. DTO: `couponCodes?` mảng ≤ 20 chuỗi. `breakdown.shop` là object theo thứ tự `KetQuaGiam.Shop`.

- [ ] **Step 1: Seed** (nạp sau `auth-seed.sql`; `TRUNCATE` các bảng trading, `payment_discounts`, `voucher_wallets`, `inventory_ledger`, **không** `UPDATE` sau khi `INSERT` để thứ tự heap hai database giống nhau; ghi bảng này vào đầu file):

| Dữ liệu | Nội dung |
|---|---|
| Người mua | USER 049941 giỏ hai shop ba dòng (một không chọn); `user2` không giỏ; `user3` giỏ không chọn dòng nào; `user4` một dòng hết hàng; `user5` giá giỏ cũ; `user6` SKU đã tắt; `user7` kho còn đúng 1 |
| Kho | dư; còn đúng số cần; thiếu 1; không có dòng `inventories` |
| Mã | nền tảng phần trăm có và không `max_discount`, cố định, hết lượt, tắt, hết hạn, chưa bắt đầu, campaign tắt, đã xoá mềm; shop 1 (hai mã), shop 2, shop lạ; ship đủ lớn, nhỏ, kiểu phần trăm; `min_order_value` vừa đúng và thiếu 1 đồng; mã có dấu và khoảng trắng |
| Ví | chưa nhận, đã nhận, đã dùng, hết hạn đúng `now` |
| Đơn và payment | nhóm PENDING một và hai shop, tạo cách mốc 15'30" ±1 ms; nhóm có đơn CANCELLED; payment PENDING, COMPLETED, FAILED, EXPIRED, REFUNDED ở ba cổng; `metadata` NULL, object, mảng |

- [ ] **Step 2: Test hỏng** `dungma_integration_test.go`: `TestTinh_TungDongBang` (mỗi dòng bảng trên một ca, so đúng chuỗi), `TestTinh_ThuTuChan` (mã sai và mã thiếu mức cùng lúc ⇒ chuỗi của `apDung` đứng trước), `TestTinh_CoiNhuDaNhan_KhongGhiVi` (đếm `voucher_wallets` không đổi).
- [ ] **Step 3: Test hỏng** `checkout`: corpus DTO (`TestSchemaPreview_KhopCorpusNode`), `TestGomTheoShop`, `TestXemTruoc_KhongTaoGio` (user2 gọi xong vẫn 0 giỏ).
- [ ] **Step 4:** Chạy → FAIL. **Step 5:** Viết code; `make sqlc`. **Step 6:** Chạy → PASS.
- [ ] **Step 7: Harness.** Mục `tien` trong `p-offline`: `CheckoutController`, `PaymentController`, ba webhook controller và service thật (`CheckoutService`, `CartService`, `CartValidationService`, `StockService`, `VoucherService`, `DiscountCalculator`, `PaymentService`, `OrderService`, `OrderSagaOrchestrator`, `SagaStateRepository`, ba provider, `CircuitBreakerService`, `HttpService`). Đồ giả: `Queue` chỉ ghi lại `add`; `EventBus.publish(OrderPlacedEvent)` gọi thẳng `handleOrderPlaced` và được chờ như audit, sự kiện khác bỏ qua. Tất định: `randomUUID` gọi từ `checkout.service`, `momo.provider`, `mock.provider` và `randomBytes(3)` từ `checkout.utils` lấy bộ đếm về 0 mỗi `xoa()`, cùng kiểu đang có cho `minio.service`; phía Go tiêm `SinhUUID`, `Hex6`, `SinhV7`. Bảng dump: `trading.{carts,cart_items,orders,order_items,order_status_histories,payments,payment_transactions,refund_requests,saga_states}`, `catalog.{inventories,inventory_ledger}`, `marketing.{coupons,voucher_wallets,payment_discounts}`, `platform.{outbox_events,idempotency_keys,audit_logs}`.
- [ ] **Step 8: Biến thể `preview-discount`:** mọi phiên ở seed; mỗi mã ở seed một mình; từng cặp nền tảng + shop, nền tảng + ship, hai mã cùng loại; mã lặp; `[]`, `[""]`, 20 và 21 mã; không phải mảng, phần tử số, `null`, khoá lạ, thân rỗng, thân không phải JSON; thiếu CSRF, không token.
- [ ] **Step 9:** `RUN_CROSS_BACKEND=0 RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run TestReplaydiff_4b3 -v` → PASS, ≥ 100 cặp, 0 diff, dump không bảng nào đổi. Nest khác bảng trong plan thì Nest đúng: sửa code và dòng plan đó.
- [ ] **Step 10:** `make test`, `make lint`, `make test-int`. **DỪNG** xin duyệt commit: `feat(sp4b): preview-discount và bộ tính voucher theo Nest 3ed244e (chưa cắt)`, `test(sp4b): replaydiff preview-discount`. Sau commit: `make sqlc-drift`.

## Chặng B — Ba webhook

### Task 3: Chữ ký và đọc thân của ba cổng

**Files:**
- Create: `internal/trading/payment/provider/{vnpay,momo,mock}/{ky,doc}.go` và test; `internal/trading/payment/cong.go`; `scripts/probe/p-chuky.mjs`; `internal/trading/payment/provider/*/testdata/*.jsonl` (sinh)
- Modify: `internal/platform/config/config.go` (bảng env); `internal/platform/es/ghi.go` (dời `maHoaURIComponent` thành `jsquery.MaHoaURIComponent`)

**Interfaces — Produces:**

```go
// package payment
type KetQuaIPN struct {
	HopLe, ThanhCong            bool
	PaymentID, MaGDCong, MaTraLoi string
	SoTien                      decimal.Decimal
	Than                        map[string]string // ghi vào raw_request
}
type Cong interface {
	Ten() string // "VNPAY" | "MOMO" | "MOCK"
	DocIPN(than map[string]string) (KetQuaIPN, error) // lỗi: thiếu cấu hình, số tiền không đọc được
	TaoURL(ctx context.Context, y YeuCauTao) (KetQuaTao, error)
}
type YeuCauTao struct {
	PaymentID uuid.UUID; SoTien decimal.Decimal; TienTe, MoTa, IP, ReturnURL string
	NgonNgu *string; HetHan, TaoLuc time.Time
}
type KetQuaTao struct { URL, MaGDCong string } // MaGDCong "" ⇒ vắng
```

**Luật giữ đúng:**
- **VNPay** (`vnpay.signer.ts`): bỏ giá trị rỗng, sắp khoá theo mã đơn vị, `MaHoaURIComponent` (dấu cách ra `%20`), HMAC-SHA512 hex thường; URL kết bằng `&vnp_SecureHash=…&vnp_SecureHashType=HmacSHA512`. Kiểm: chữ ký phải khớp `^[a-f0-9]{128}$` (không phân biệt hoa), bỏ `vnp_SecureHash`, `vnp_SecureHashType`, so hằng thời gian. Bí mật dưới 4 ký tự ⇒ lỗi lúc gọi. Ngày `yyyyMMddHHmmss` giờ +7 cộng tay. Số tiền gửi `×100` không lẻ; nhận `÷100`.
- **MoMo** (`momo.signer.ts`): HMAC-SHA256 chuỗi thô thứ tự khoá cố định, **không** mã hoá URL; IPN 13 khoá, `accessKey` lấy từ cấu hình. Thành công chỉ khi `resultCode` là 0 (NB-127).
- **Mock** (`mock.signer.ts`): như VNPay nhưng HMAC-SHA256, 64 hex, bí mật ≥ 10 ký tự.
- **Số tiền đọc trước khi xét chữ ký:** `vnp_Amount=abc` ⇒ lỗi (VNPay trả `99`), không phải `97`; vắng ⇒ 0. Dùng `jsquery.DecimalJS`.

- [ ] **Step 1: Corpus** `p-chuky.mjs` từ signer và provider thật: ký, URL, kiểm IPN; giá trị có dấu cách, tiếng Việt, `!'()*~`, `&=%+`, emoji, rỗng, 2.000 ký tự, số 15 chữ số; chữ ký hoa, sai một ký tự, thiếu; ngày sát nửa đêm và cuối năm giờ +7. ≥ 200 dòng mỗi cổng. Bí mật trong corpus là chuỗi thử, không lấy từ `.env`.
- [ ] **Step 2: Test hỏng:** `TestKy_KhopCorpusNode`, `TestDocIPN_KhopCorpusNode` ở ba gói; `TestBiMat_KhongLot` (lỗi và `%+v` của cấu hình không chứa bí mật); `TestConfig_ThanhToan` (mỗi dòng bảng env: mặc định, biên, ngoài biên ⇒ lỗi boot; `MOMO_*` vắng ⇒ boot được).
- [ ] **Step 3:** Chạy → FAIL. **Step 4:** Viết code. **Step 5:** `go test -race ./internal/trading/payment/... ./internal/platform/config ./internal/platform/es` → PASS.

### Task 4: Chuyển trạng thái đơn

**Files:**
- Create: `internal/trading/order/{trangthai,chuyen}.go`, `trangthai_test.go`, `chuyen_integration_test.go`
- Modify: `db/query/trading/order.sql`, `internal/trading/order/loi.go`, `db/ownership.yaml`

**Interfaces — Produces:**

```go
type YeuCauChuyen struct {
	DonID    uuid.UUID
	Sang     string // OrderStatus
	NguoiDoi string // "PAYMENT_WEBHOOK", "PAYMENT_EXPIRY_CRON", "SYSTEM"
	LyDo     string
	Metadata json.RawMessage
}
type Chuyen struct{ /* pool, redis, audit, now, log */ }
func NewChuyen(d ChuyenDeps) *Chuyen // ChuyenDeps{DB, Redis, Audit, Now, Logger}
func (c *Chuyen) TrongTx(ctx context.Context, tx pgx.Tx, y YeuCauChuyen) error
const HanGiuDon = 15*time.Minute + 30*time.Second // ORDER_PENDING_HOLD_MS: Task 6 và Task 10 dùng chung
```

**`TrongTx`** (`order.service.ts:59-222`), trong tx của bên gọi: đọc đơn (không khoá) → 404 `ORDER_NOT_FOUND` `Order <id> không tồn tại` (`orderId`) → máy trạng thái → `UPDATE … WHERE id AND version` tăng `version`, 0 dòng ⇒ 409 `ORDER_VERSION_MISMATCH` `Order đã bị thay đổi đồng thời — vui lòng retry` → dòng lịch sử → outbox `Order`/`order.<sang chữ thường>` với `orderId, orderNumber, fromStatus, toStatus, actorId, reason, items[{skuId,qty}], metadata`. Sau đó `DEL stats:seller:<chủ shop>` **ngay, trước COMMIT của bên gọi**, lỗi Redis chỉ cảnh báo.

- Bảng chuyển port nguyên `ORDER_TRANSITIONS`; sai ⇒ 400 `INVALID_ORDER_TRANSITION` với `from`, `to`, `allowed` và hai dạng thông điệp của `assertTransition`.
- `CANCELLED` từ `PAID`, `PROCESSING` tạo yêu cầu hoàn PENDING và audit `refund.requested` (§5.5): webhook và cron có thể gặp đơn vừa sang PAID giữa chừng, nên nhánh này phải có ngay ở lát 3.
- `DELIVERED`, `COMPLETED` thuộc lát 4: trả `errChuaPort` (500), không ghi gì.

- [ ] **Step 1: Test hỏng** `TestMayTrangThai`: đủ 64 cặp trạng thái so với bảng Nest, cùng thông điệp.
- [ ] **Step 2: Test hỏng** tích hợp: `TestChuyen_PendingSangPaid` (đơn, lịch sử, outbox đúng từng trường, cache bị xoá); `TestChuyen_HuyDonDaTra` (một yêu cầu PENDING, chủ là người mua; gọi khi đã có yêu cầu PENDING ⇒ không tạo thêm; đơn không người mua ⇒ không tạo); `TestChuyen_HaiLuotSongSong` (20 vòng, đúng một thắng, thua 409 hay 400, lịch sử một dòng); `TestChuyen_RedisChet_VanXong`; `TestChuyen_RollbackBenGoi` (không còn đơn đổi, lịch sử hay outbox).
- [ ] **Step 3:** Chạy → FAIL. **Step 4:** Viết code. **Step 5:** `go test -race -count=3 ./internal/trading/order/` → PASS.

### Task 5: Ba route webhook

**Files:**
- Create: `internal/trading/payment/webhook.go`, `webhook_integration_test.go`
- Modify: `internal/trading/payment/{handler,module}.go`, `db/query/trading/payment.sql`, `cmd/api/wire_trading.go`, `cmd/api/router_test.go`, danh sách `csrfMienGo`; `sinh-muc-4b3.mjs`

**Interfaces:**
- Consumes: `Cong` (Task 3), `order.Chuyen` (Task 4).
- Produces: `func (w *webhook) XuLy(ctx context.Context, cong string, than map[string]string) (TraLoi, error)`; `TraLoi{Ma, ThongDiep string}`; `payment.Deps` thêm `Redis`, `Audit`, `Cfg`, `HTTP *http.Client`, `Idem *idempotency.Service`, `MetricBreaker`, `Registry prometheus.Registerer`, `SinhUUID`, `Now`, `Logger`, `ChoPha2`.

| Kết cục | `Ma`, `ThongDiep` |
|---|---|
| xong | `00` `Success` |
| đã xử lý, hay thành công muộn đã ghi | `00` `Already processed` |
| không có payment | `01` `Payment not found` |
| thua cập nhật mà payment không ở EXPIRED/FAILED, hay IPN là thất bại | `02` `Payment already expired` |
| lệch tiền | `04` `Amount mismatch` |
| sai chữ ký | `97` `Invalid signature` |
| nhóm không có đơn (payment sang FAILED `NO_ORDERS_FOUND`), hay thua cập nhật ở nhánh muộn | `99` `Internal error` |

**Thứ tự** (`payment.service.ts:306-486, 1166-1262`): đọc IPN → chữ ký → payment → trạng thái khác PENDING (EXPIRED/FAILED **và** thành công ⇒ nhánh muộn) → số tiền → đơn của nhóm → tx 10 s: dòng `payment_transactions` WEBHOOK → payment theo `status` và `version` (`provider_txn_id`, `paid_at` hay `failed_at` + `failure_code`, `metadata.needsRefund` khi thành công mà có đơn đã rời PENDING) → chuyển từng đơn **còn PENDING** sang PAID hay CANCELLED, `NguoiDoi` `PAYMENT_WEBHOOK`, lý do `Payment confirmed via <cổng> webhook` / `Payment failed: code=<mã>`. Thua cập nhật và IPN thành công ⇒ đọc lại payment, đang EXPIRED/FAILED thì đi nhánh muộn (§5.10 (a)).

**Nhánh muộn:** giữ trạng thái, một tx ghi dòng WEBHOOK SUCCESS và `needsRefund: true` (giữ các khoá `metadata` cũ; `metadata` không phải object ⇒ thay bằng object mới), tăng `version`; log error `PAYMENT_LATE_SUCCESS`; metric `payment_late_success_total{provider,reason}`, `reason` ∈ `order_not_pending`, `payment_expired`, `payment_failed`.

| Route | Guard | Trả lời |
|---|---|---|
| `GET /webhooks/vnpay/ipn` | `PublicRL(100, 1s)` | 200 JSON trần `{"RspCode","Message"}`; **mọi** lỗi ⇒ `99` `Internal error` |
| `POST /webhooks/momo/ipn` | `PublicRL(100, 1s)`, miễn CSRF | 204 không thân, kể cả sai chữ ký; lỗi ⇒ thân lỗi 5xx/4xx như Nest. Mỗi giá trị: `null` ⇒ `""`, còn lại `String(v)` |
| `POST /webhooks/mock/ipn` | `Public()`, miễn CSRF; **chỉ mount khi `Env ≠ production`** | 200 `{"RspCode","Message"}` |

- [ ] **Step 1: Test hỏng** tích hợp, chạy cho cả ba cổng khi có nghĩa:
  - `TestWebhook_ThanhCong`, `TestWebhook_ThatBai`: nhóm hai đơn, đủ bảng ghi.
  - `TestWebhook_Trung`: 20 lượt song song cùng một IPN ⇒ đúng một dòng WEBHOOK, một lần chuyển đơn, mọi lượt trả `00` hay `02`; lượt sau cùng `00` `Already processed`.
  - `TestWebhook_ThanhCongMuon`: payment EXPIRED, FAILED; và payment PENDING có một đơn CANCELLED ⇒ `needsRefund`, metric đúng `reason`, đơn CANCELLED giữ nguyên.
  - `TestWebhook_DuaVoiHetHan`: tx ngoài đổi payment sang EXPIRED rồi giữ khoá; gọi webhook thành công, chờ bị chặn (`pg_stat_activity.wait_event_type = 'Lock'`), commit tx ngoài ⇒ `00`, có `needsRefund`. Cùng ca với IPN thất bại ⇒ `02`, không ghi gì.
  - `TestWebhook_SaiChuKy_KhongDocDB`: pool đã đóng mà vẫn trả `97`.
  - `TestWebhook_ClientNgat_VanGhi`: huỷ request giữa chừng, dữ liệu vẫn đủ.
  - `TestMock_Production_404`.
- [ ] **Step 2:** Chạy → FAIL. **Step 3:** Viết code. **Step 4:** `go test -race ./internal/trading/payment/` → PASS.
- [ ] **Step 5: Biến thể**, chữ ký sinh trong `sinh-muc-4b3.mjs` bằng bí mật thử: ba cổng × payment ở mỗi trạng thái × thành công, thất bại; `so-tien-lech`, `so-tien-chu`, `so-tien-vang`, `so-tien-am`; `chu-ky-{sai,thieu,hoa,ngan}`; payment id không phải uuid, HOA, không có; nhóm rỗng, nhóm có đơn CANCELLED; `metadata` NULL và mảng; MoMo `resultCode` 0, 1003, 1000, 7000, 9000, `"0"`, `null`, vắng; thân không có, `[]`, `text/plain`, giá trị lồng object; VNPay khoá lặp, khoá thừa, `%zz`, `+`; hai IPN cùng `transId` cho hai payment (unique `provider_txn_id` ⇒ VNPay `99`, MoMo 500); 429 ở lượt 101 cùng đồng hồ. Chuỗi: tạo thất bại rồi thành công, thành công rồi trùng.
- [ ] **Step 6:** `TestReplaydiff_4b3` → PASS, ≥ 100 cặp mỗi route. `TestTien_WebhookXenKe` (`tien_xuyen_test.go`, hai bên chung DB): cùng một IPN gửi Go trước Nest và ngược lại ⇒ bên sau `00` `Already processed`, một dòng WEBHOOK.
- [ ] **Step 7:** `make test`, `make lint`, `make test-int`. **DỪNG** xin duyệt commit: `feat(sp4b): webhook VNPay, MoMo, mock và chuyển trạng thái đơn theo Nest 3ed244e (chưa cắt)`, `test(sp4b): replaydiff webhook`.

## Chặng C — `POST /payments`

### Task 6: Tạo payment

**Files:**
- Create: `internal/trading/payment/{tao,mocktudong}.go` và test; `internal/trading/payment/provider/momo/goi.go`; `test/shadow/replaydiff/conggia.go`
- Modify: `internal/trading/payment/{dto,handler,module}.go`, `internal/platform/breaker/breaker.go` (`CauHinhMoMo`), `sinh-muc-4b3.mjs`, `p-offline.mjs` (đặt lại breaker mỗi `xoa()`)

**Interfaces — Produces:** `func (s *service) Tao(ctx context.Context, uid uuid.UUID, y yeuCauTaoPayment, khoa string, ng audit.Nguon) (*PaymentMoi, error)`; `mocktudong`: `func (m *MockTuDong) Hen(id uuid.UUID, soTien decimal.Decimal, maGD string)`, `Cho(ctx) error` (đăng ký `ChoPha2`); `replaydiff.MoCongGia() *CongGia` (nhận kịch bản status, thân, độ trễ; ghi lại path, header, thân từng request để so hai bên).

**Route:** `ProtectedCSRFRL(10, 60s, JWTLai(), Perm(PaymentCreate), RecentAuth())` → idempotency bắt buộc, endpoint `POST /api/v1/payments` → DTO → khoá dưới 10 ký tự ⇒ 400 `MISSING_IDEMPOTENCY_KEY` `Header Idempotency-Key required (min 10 chars)`. Lỗi ở mọi bước sau claim đều nhả khoá. 201, `amount` là `.String()`. DTO: `groupId` uuid; `provider` ∈ `VNPAY, MOCK, MOMO`; `returnUrl` `IsUrlThan` với `require_tld: false`; `locale?` ∈ `vn, en`.

**Thứ tự** (`payment.service.ts:118-300`), lỗi đầu tiên thắng:

| Bước | Lỗi |
|---|---|
| đơn của nhóm **và của user** | 404 `GROUP_NOT_FOUND` `Không tìm thấy orders cho groupId="<id>"` |
| mọi đơn PENDING | 409 `ORDERS_NOT_PENDING` `<n>/<tổng> orders đã thay đổi trạng thái` |
| một loại tiền | 400 `MIXED_CURRENCY` kèm `currencies` |
| `MOCK` ở production | 403 `MOCK_NOT_ALLOWED` `Mock provider không khả dụng ở production` |
| `min(created_at) + 15'30" ≤ now` | 409 `PAYMENT_ORDER_EXPIRED` `Đơn trong nhóm đã quá hạn thanh toán` |
| đã có payment PENDING của nhóm | trả lại nó, dựng URL mới bằng **cổng cũ** (bỏ qua `provider` khách vừa chọn, NB-130), hạn `min(expired_at, hạn đơn)`, `vnp_CreateDate` = `created_at` của payment; lỗi cổng ở đây ra thẳng 502, không đổi payment |
| `INSERT` payment | `expired_at` = `min(now + PAYMENT_TIMEOUT_MINUTES, hạn đơn)`; `metadata` `{returnUrl, locale?, clientIp, userAgent?, idempotencyKey}` |
| gọi cổng, ngoài tx | lỗi bất kỳ ⇒ payment FAILED `PROVIDER_ERROR`, 503 `PROVIDER_UNAVAILABLE` `Provider tạm thời không khả dụng, vui lòng thử lại` |
| tx: `provider_txn_id` (khi có) + dòng CHARGE SUCCESS | `raw_request` `{groupId, provider, returnUrl}`, `raw_response` `{paymentUrl, providerTxnId?}` |

Mô tả đơn: một đơn ⇒ `Thanh toan don hang <số>`; nhiều ⇒ `Thanh toan <n> don: <3 số đầu, cách ", ">` và ` (+<n-3> đơn)`.

**MoMo** (`goi.go`): `POST MOMO_ENDPOINT` thân JSON đúng thứ tự khoá của `momo.provider.ts:79-93`, `amount` `floor(x + 0.5)`, `lang` `en` hay `vi`, HTTP 10 s, qua breaker `momo-charge` (5 s, 50%, 5 lượt, cửa sổ 10 s, mở 30 s; cấu hình như `CauHinhESSearch`). `resultCode ≠ 0` hay thiếu `payUrl` ⇒ lỗi. `provider_txn_id` là `requestId` **trong thân trả lời**. **Mock:** URL `<FRONTEND_URL>/payment/mock-pending?paymentId=<id>`, mã `MOCK-<8 ký tự đầu của uuid, HOA>`, rồi `Hen`.

**Hẹn giờ mock:** một hẹn cho mỗi payment id; tới `MOCK_PAYMENT_DELAY_MS` thì dựng thân IPN, ký, gọi thẳng `webhook.XuLy("MOCK", …)`; lỗi thì thử lại tối đa 3 lần, cách 1 s rồi 2 s. `FAIL_RATE` chọn mã `51, 24, 11, 07` theo tỷ lệ 0.4/0.3/0.2/0.1. Tắt máy: huỷ hẹn chưa tới, chờ lượt đang chạy.

- [ ] **Step 1: Test hỏng:**
  - `TestSchemaTao_KhopCorpusNode`; `TestTao_ThuTuLoi` (mỗi dòng bảng, dữ liệu vi phạm cả dòng dưới).
  - `TestTao_KepHan`: đơn còn 3 phút ⇒ `expired_at` = hạn đơn, `vnp_ExpireDate` khớp; đơn mới ⇒ `now + 15'`.
  - `TestTao_TraLaiPending`: gọi lại với khoá khác ⇒ cùng `paymentId`, không thêm dòng CHARGE, `vnp_CreateDate` không đổi.
  - `TestTao_HaiKhoaSongSong`: 20 vòng ⇒ đúng một payment PENDING; lượt thua 500 (unique `uq_one_pending_payment_per_group`), khoá idempotency của nó đã nhả.
  - `TestTao_ThieuCauHinhCong`: `MOMO_*` vắng, `VNPAY_HASH_SECRET` rỗng ⇒ 503 và payment FAILED; tiến trình còn sống.
  - `TestTao_TongBang0`: ràng buộc `amount > 0` ⇒ 500, không để lại payment.
  - `TestMockTuDong`: delay 0 ⇒ đơn PAID; `Hen` hai lần ⇒ một IPN; `Cho` chờ lượt đang chạy; lỗi hai lần rồi thành công.
- [ ] **Step 2:** Chạy → FAIL. **Step 3:** Viết code. **Step 4:** `go test -race ./internal/trading/payment/...` → PASS.
- [ ] **Step 5: Biến thể:** mỗi lỗi ở bảng; ba cổng × một, hai, bốn đơn; `locale` có, vắng, sai; `returnUrl` localhost, có query, không scheme, có dấu; MoMo giả trả 0, 41, thiếu `payUrl`, HTTP 500, thân không phải JSON, trễ quá breaker (đặt `RESILIENCE_MOMO_CHARGE_TIMEOUT_MS=300` cho cả hai bên), 5 lỗi liền rồi `Breaker is open`; idempotency: thiếu, 9 ký tự, gửi lại cùng thân, khác thân, đang chạy, khoá cũ quá 30 s; phiên không còn "gần đây"; thiếu CSRF; nhóm người khác; 429 ở lượt 11.
- [ ] **Step 6:** `TestReplaydiff_4b3` → PASS (≥ 100 cặp, request tới cổng giả bằng nhau từng byte).

### Task 7: Cron `payment-expiry`

**Files:**
- Create: `internal/trading/payment/hethan.go`, `hethan_integration_test.go`; `test/golden/offline/worker-payment-expiry.muc.jsonl` (sinh)
- Modify: `internal/platform/cron/khoa.go`, `internal/platform/worker/worker.go` và test, `cmd/api/wire_workers.go`, `cmd/api/replayworker_test.go`, `p-offline.mjs`

**Interfaces — Produces:** `cron.KhoaRedisToken(ctx, rdb, key, token string, ttl time.Duration) (nha func(context.Context) error, ok bool, err error)` (nhả bằng Lua so giá trị rồi xoá; lát 4 dùng lại); `worker.PaymentExpiry = "payment-expiry"`, nối cuối `TatCa`; `payment.JobHetHan(d) cron.Job`, biểu thức `0 * * * * *`.

Một nhịp (`payment-expiry.service.ts`): giữ `cron:payment-expire` (token cố định của tiến trình, `PAYMENT_EXPIRY_LOCK_TTL_SECONDS`), không được ⇒ bỏ nhịp; lấy tối đa `PAYMENT_EXPIRY_BATCH_SIZE` payment PENDING có `expired_at < now`, cũ trước; mỗi payment một tx 8 s: EXPIRED, `failed_at`, `failure_code` `TIMEOUT`, `version` +1; chuyển mọi đơn PENDING của nhóm sang CANCELLED, `NguoiDoi` `PAYMENT_EXPIRY_CRON`, lý do `Payment timeout <n> phút`, `metadata` `{paymentId, expiredAt}`. Một payment hỏng thì cảnh báo và làm tiếp.

- [ ] **Step 1: Test hỏng:** `TestHetHan_Bien` (`expired_at` = now − 1 ms, = now, = now + 1 ms ⇒ chỉ cái đầu); `TestHetHan_MotCaiHong_LamTiep`; `TestHetHan_KhoaDangGiu_BoQua`; `TestKhoaRedisToken_KhongXoaKhoaNguoiKhac`; `TestPhanTich`/`TestTatCa` cập nhật danh sách.
- [ ] **Step 2:** Chạy → FAIL. **Step 3:** Viết code. **Step 4:** PASS. **Step 5:** `TestReplayWorker/payment-expiry` → 0 diff (biên, hai đơn, đơn đã PAID, khoá đang giữ, 101 payment).
- [ ] **Step 6:** `make test`, `make lint`, `make test-int`. **DỪNG** xin duyệt commit: `feat(sp4b): POST /payments, mock tự xác nhận và cron payment-expiry theo Nest 3ed244e (chưa cắt)`, `test(sp4b): replaydiff tạo payment với cổng MoMo giả`.

## Chặng D — `POST /checkout`

### Task 8: Giữ kho và trừ voucher trong tx

**Files:**
- Create: `internal/catalog/stock/stock.go`, `stock_integration_test.go`, `db/query/catalog/stock.sql`
- Modify: `internal/marketing/voucher/dungma.go`, `db/query/marketing/voucher.sql`

**Interfaces — Produces:**

```go
// catalog/stock
var ErrHetHang error
func Giu(ctx context.Context, tx DB, skuID uuid.UUID, soLuong int32, donID uuid.UUID, nguoi, lyDo string) error
// marketing/voucher
func (g *GiamGia) TieuThu(ctx context.Context, tx DB, uid, nhomID uuid.UUID, don []DonTinh, ma []string) (KetQuaGiam, error)
```

- `Giu`: đúng câu `UPDATE … WHERE total_stock >= reserved_stock + qty RETURNING` của `stock.service.ts:34-41`, 0 dòng ⇒ `ErrHetHang`; rồi `INSERT` ledger RESERVE, `delta` = −qty, `ON CONFLICT (idempotency_key) DO NOTHING`.
- `TieuThu` (`voucher.service.ts:244-373`): `Tinh(…, NhanTrongTx)`; có chuỗi chặn ⇒ 409 `VOUCHER_STACKING_VIOLATION`, thông điệp nối `; `. Rồi **theo danh sách mã gốc, kể cả mã lặp**: đọc `id, version` mọi mã trước; `UPDATE coupons` theo `version` và còn lượt, 0 dòng ⇒ 409 `VOUCHER_EXHAUSTED` `Voucher <mã> đã hết lượt hoặc bị tắt`; đánh dấu ví `used_at IS NULL`, 0 dòng ⇒ 409 `VOUCHER_ALREADY_USED` `Voucher <mã> đã dùng`; ghi `payment_discounts` cho nền tảng (> 0), từng shop, ship (> 0). Mã trùng giữa `couponCodes` và `couponCode` vì vậy ra 409 (spec §10.2).

- [ ] **Step 1: Test hỏng:** `TestGiu_VuaDu`, `TestGiu_Thieu1`, `TestGiu_KhongCoDongKho`; `TestGiu_DongThoi` (50 lượt giữ 1 trên kho 10 ⇒ đúng 10 thành công, `reserved_stock` 10, 10 dòng ledger); `TestTieuThu_DuBang`; `TestTieuThu_MaLap_409`; `TestTieuThu_NhanTrongTx_RollbackMatVi` (ID-044); `TestTieuThu_LuotCuoi_HaiNguoi` (20 vòng ⇒ đúng một thắng).
- [ ] **Step 2:** FAIL. **Step 3:** Viết code. **Step 4:** `go test -race -count=3 ./internal/catalog/stock/ ./internal/marketing/voucher/` → PASS.

### Task 9: Đặt hàng

**Files:**
- Create: `internal/trading/checkout/loi.go`, `internal/trading/saga/saga.go` và test, `db/query/trading/saga.sql`, `cmd/api/tien_xuyen_test.go` (thêm ca)
- Modify: `internal/trading/checkout/{dto,service,handler,module}.go`, `db/query/trading/checkout.sql`; `internal/trading/cart` (mở `LayHayTaoGio`, `DongDaChon`, `KiemCacDong` cho checkout, không đổi hành vi); `internal/platform/guard/guard.go` (`ProtectedCSRFTB`); `internal/platform/ratelimit/tokenbucket.go` và config (bucket `checkout`)

**Interfaces — Produces:** `func (s Set) ProtectedCSRFTB(ten string, buoc ...Buoc)` với thứ tự JWT → RateLimit → CSRF → TokenBucket như `nest-app-guards.json`; `saga.Bat(ctx, db, now, SagaDon) error`; `func (s *service) DatHang(ctx, uid uuid.UUID, y yeuCauDatHang, khoa string, ng audit.Nguon) (*KetQuaDatHang, error)`.

**Route:** `ProtectedCSRFTB("checkout", JWTLai(), Perm(OrderCreate))`, 201, `msg` `Đặt hàng thành công`. DTO trước, header sau: `Idempotency-Key` vắng hay toàn khoảng trắng ⇒ 400 `IDEMPOTENCY_KEY_MISSING` `Idempotency-Key header is required`; trên 255 (đếm trước khi trim) ⇒ cùng mã, `Idempotency-Key tối đa 255 ký tự`. Đây là khoá riêng của checkout, **không** qua `platform/idempotency`.

**Thứ tự** (`checkout.service.ts:59-339`):
1. Tìm đơn theo tiền tố `<uid>:<key>_` (LIKE **không thoát** `%`, `_` như Nest) rồi lọc đúng `<tiền tố><shopId>`; có ⇒ trả lại nhóm cũ, không ghi gì. Nhóm NULL ⇒ coi như chưa có.
2. Lấy hay tạo giỏ (ngoài tx) → dòng đã chọn; rỗng ⇒ 400 `NO_SELECTED_ITEMS` `Không có sản phẩm nào được chọn`.
3. Kiểm giỏ, có chặn ⇒ 422 `CART_VALIDATION_FAILED` `Cart validation failed — see issues` kèm `validation` (đúng thân của `GET /cart/validation`).
4. Gom theo shop; mã = `couponCodes` rồi `couponCode`; có mã ⇒ `Tinh(…, CoiNhuDaNhan)`, có chặn ⇒ 422 cùng mã, `Voucher không áp dụng được` kèm `voucherErrors`.
5. Một tx, từng shop: id đơn v7 → `Giu` theo `skuId` tăng dần, hết ⇒ 409 `OUT_OF_STOCK_AT_RESERVE` `Có sản phẩm hết hàng tại bước reserve` kèm `skuId` → đơn (`ORD-<YYYYMMDD UTC>-<6 hex HOA>`, `applied_coupon` = `couponCode`, `idempotency_key`) và dòng hàng (giá, `sku_info` theo giỏ) → outbox `order.placed`. Rồi `TieuThu` khi có mã, xoá dòng đã chọn khỏi giỏ.
6. Sau COMMIT: saga từng đơn (đã có thì bỏ qua; lỗi chỉ log), audit `order.placed`. **Không** tạo job hết hạn (ID-043). Trả `{groupId, orders[kèm items], totalAmount}`.

Saga chạy đồng bộ trước khi trả lời (Nest bắn rồi quên): cùng dữ liệu, không mất khi tắt máy.

- [ ] **Step 1: Test hỏng:**
  - `TestSchemaDatHang_KhopCorpusNode` (địa chỉ lồng nhau, thiếu `shippingAddress`, khoá lạ ở cả hai tầng); `TestLoi_Than`.
  - `TestDatHang_HaiShop`: đủ mọi bảng ghi; dòng không chọn còn trong giỏ.
  - `TestDatHang_GuiLai`: cùng khoá ⇒ cùng `groupId`, kho, voucher, outbox không đổi; khoá có `%`, `_` không khớp đơn của khoá khác; `TestDatHang_HaiNguoiCungKey`.
  - `TestDatHang_CungKeySongSong`: 20 vòng ⇒ một nhóm đơn, kho trừ một lần; lượt kia ra 201 cùng `groupId`, 400, 422 hay 500 tuỳ lúc, không bao giờ thêm đơn.
  - `TestDatHang_ThuaKho_KhongMatGi`: shop thứ hai hết hàng ⇒ 409; kho shop một, giỏ, lượt voucher, ví, đơn, outbox như cũ.
  - `TestDatHang_SagaLoi_VanXong`; `TestDatHang_ClientNgat_VanGhi`; `TestDatHang_GiaLeCu` (giỏ `120000.5`).
  - `TestProtectedCSRFTB_ThuTu`: lượt 11 ⇒ 429 của bucket `checkout`; thiếu CSRF không trừ token.
- [ ] **Step 2:** FAIL. **Step 3:** Viết code. **Step 4:** `go test -race ./internal/trading/... ./internal/platform/guard` → PASS; `TestReplaydiff_4b1` như mốc Task 0.
- [ ] **Step 5: Biến thể:** mọi người mua ở seed; không mã, từng loại mã, ba loại cùng lúc, mã sai, mã lặp giữa hai trường, `couponCode` rỗng; chưa nhận và đã nhận ví; khoá vắng, khoảng trắng, 255 và 256 ký tự, có dấu; địa chỉ biên 100/255/500 ký tự, có dấu và `<b>`; 429. Chuỗi: đặt rồi gửi lại; đặt rồi xem giỏ; đặt → tạo payment mock → IPN → xem đơn; đặt → IPN thất bại → đơn huỷ.
  Biến thể "voucher tự nhận rồi rollback" khác Nest theo ID-044: đánh dấu `KhacDaDuyet: "ID-044"` trong `kichban4b3.go`, bộ so **đòi đúng** khác biệt đó (Nest thừa một dòng ví chưa dùng, mọi thứ khác bằng nhau); không khác hay khác thêm đều đỏ.
- [ ] **Step 6: Hai bên chung DB** (`tien_xuyen_test.go`):
  - `TestCheckout_KhongBanQuaKho_GoVaNest`: 40 người, kho 10, xen kẽ hai backend ⇒ đúng 10 đơn, `reserved_stock` 10 ≤ `total_stock`, 10 dòng ledger.
  - `TestCheckout_GuiLaiQuaBackendKia`: đặt ở Go, gửi lại cùng khoá ở Nest và ngược lại ⇒ cùng `groupId`.
  - `TestTien_LuongTron`: đặt ở Go, tạo payment ở Nest, IPN về Go, xem đơn ở Nest; và chiều ngược.
- [ ] **Step 7:** `TestReplaydiff_4b3` lượt đủ → PASS.

### Task 10: Cron `order-expiry`

**Files:**
- Create: `internal/trading/order/hethan.go`, `hethan_integration_test.go`; `test/golden/offline/worker-order-expiry.muc.jsonl` (sinh)
- Modify: `worker.go`, `wire_workers.go`, `replayworker_test.go`, `p-offline.mjs`, `docs/intentional-diffs.md` (ID-043)

**Interfaces — Produces:** `worker.OrderExpiry = "order-expiry"`; `order.JobHetHan(d) cron.Job`, biểu thức `0 * * * * *`. Dùng `order.HanGiuDon` (Task 4).

Một nhịp là **một** tx: `SELECT id … WHERE status = 'PENDING' AND created_at < now − HanGiuDon ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 100`, chuyển từng đơn sang CANCELLED, `NguoiDoi` `SYSTEM`, lý do `auto-cancel-timeout`, `metadata` `{timeoutMinutes: 15, gracePeriodSeconds: 30}`. Một đơn lỗi ⇒ rollback cả lô, log error, nhịp sau thử lại (port nguyên). Không trả kho ở đây: outbox `order.cancelled` do consumer Nest xử lý (QĐ4b-8).

- [ ] **Step 1: Test hỏng:** `TestHetHanDon_Bien` (−1 ms, đúng mốc, +1 ms); `TestHetHanDon_HaiTienTrinh` (hai nhịp song song trên 150 đơn ⇒ mỗi đơn huỷ một lần); `TestHetHanDon_MotDonHong_RollbackCaLo`; `TestHetHanDon_101`.
- [ ] **Step 2:** FAIL. **Step 3:** Viết code. **Step 4:** PASS. **Step 5:** `TestReplayWorker/order-expiry` → 0 diff.
- [ ] **Step 6:** `make test`, `make lint`, `make test-int`. **DỪNG** xin duyệt commit: `feat(sp4b): POST /checkout, giữ kho, saga và cron order-expiry theo Nest 3ed244e (chưa cắt)`, `test(sp4b): replaydiff checkout, không bán quá kho khi Go và Nest cùng nhận`.

### Task 11: Sổ lỗi, smoke, runbook

**Files:**
- Create: `docs/runbook-sp4b-lat3.md`
- Modify: `docs/nest-bugs.md`, `scripts/smoke-sp3.sh` (lát `4b3`), `.env.example` nếu repo có

- [ ] **Step 1:** `nest-bugs.md`, mỗi dòng trỏ test hay biến thể khoá:

| Mã | Lỗi |
|---|---|
| NB-127 | IPN MoMo mã đang xử lý bị coi là thất bại, đơn bị huỷ |
| NB-128 | voucher ship kiểu phần trăm bị tính như số tiền |
| NB-129 | `per_user_limit` của voucher không được kiểm ở đâu |
| NB-130 | còn payment PENDING thì chọn cổng khác vẫn nhận URL của cổng cũ; với MoMo còn gọi tạo lần hai cùng `orderId` |
| NB-131 | mã voucher lặp giữa `couponCodes` và `couponCode` ra 409; hai người giành cùng voucher có thể báo hết lượt giả |
| NB-132 | hai request song song cùng khoá checkout, hay hai khoá cùng nhóm tạo payment, ra 500 (P2002) |
| NB-133 | khoá kho chỉ sắp trong từng shop: hai giỏ nhiều shop ngược thứ tự có thể deadlock, một bên ra 500 |
| NB-134 | tổng nhóm 0 đồng không tạo được payment (500) |
| NB-135 | `order-expiry`: một đơn lỗi làm cả lô 100 đơn lùi lại; cache thống kê bị xoá trước COMMIT |
| NB-136 | IPN trùng không bị chặn bởi `provider_ref` (cột không unique); chỉ an toàn nhờ kiểm trạng thái và `version` |
| NB-137 | IPN thất bại huỷ luôn đơn: khách không thử trả lại được, phải đặt lại từ đầu |
| NB-138 | giữ kho gọi lại cho cùng đơn và SKU vẫn trừ kho lần hai: `ON CONFLICT DO NOTHING` chỉ chặn dòng ledger, chạy sau `UPDATE` |

- [ ] **Step 2:** Smoke `4b3` (`so=10`), **không ghi DB nghiệp vụ**, mỗi route chỉ đi đường dừng sớm: `preview-discount` 401, 403 thiếu CSRF, 400 `couponCodes` không phải mảng; `checkout` 401, 403, 400 thân `{}`, 400 thiếu khoá; `payments` 401, 403, 400 `IDEMPOTENCY_KEY_MISSING`; `vnpay/ipn` không tham số ⇒ `97`; `momo/ipn` thân `{}` ⇒ 204; `mock/ipn` thân `{}` ⇒ `97`. Mọi ca phải khớp một biến thể replay.
- [ ] **Step 3: Runbook**, khuôn `runbook-sp4b-lat2.md`. Nội dung riêng:
  - điều kiện: ba việc của chủ dự án ở mục "Cần chủ dự án quyết"; lệnh so **độ dài và khớp/lệch** từng biến cổng giữa hai `.env`, không in giá trị (khuôn P3 của runbook 3c–3g);
  - cắt theo bốn bước, mỗi bước một HUP, theo dõi rồi mới sang bước sau: (1) `POST /checkout/preview-discount`; (2) ba webhook; (3) `POST /payments`, rồi bật `payment-expiry` ở Go, sau đó tắt ở Nest; (4) `POST /checkout`, rồi `order-expiry` như vậy. Đổi worker phải khởi động lại từng bên, Go trước;
  - tìm pid proxy theo cổng nó đang chạy (từ 2026-12-25 là **8010**) và kiểm `bin/shadowproxy` trước khi HUP; `VNPAY_IPN_URL` (tunnel) phải trỏ đúng cổng đó;
  - vòng thật **ghi dev, chỉ khi được đồng ý**: `user_049991` thêm hàng → xem giảm giá → đặt → trả bằng MOCK → đơn PAID; một đơn thứ hai để hết hạn; kèm câu SQL chỉ đọc kiểm kho, ledger, outbox trước và sau;
  - chốt chỉ đọc sau mỗi bước: `reserved_stock > total_stock` = 0 dòng; payment PENDING quá hạn 3 phút = 0; đơn PENDING quá `16'30"` = 0; dòng `metadata->>'needsRefund' = 'true'` liệt kê để xử lý tay;
  - lùi: đổi rule về `nest`, HUP. Đơn và payment do Go tạo Nest xử lý tiếp được (`TestTien_LuongTron`); hẹn giờ mock của Go mất khi khởi động lại, payment đó do `payment-expiry` đóng; đơn Go tạo không có job BullMQ, `order-expiry` bao.
- [ ] **Step 4:** Thử 6 rule trong một worktree riêng: `go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard|TestRouter_'` (đã nạp `.env`, `RUN_CROSS_BACKEND=0`) xanh; ghi vào runbook.
- [ ] **Step 5: Cổng cuối,** lần lượt: `make test` và `make lint`; `make test-int`; `TestReplaydiff_4b3`, `TestReplaydiff_4b2`, `TestReplaydiff_4b1`, `TestReplaydiff_3f` (hồi quy voucher); `TestReplayWorker`; `TestAuthdiff_*` với `RUN_AUTHDIFF=1`; `make sqlc-drift` cuối cùng, một mình.
- [ ] **Step 6:** Nhờ một reviewer mới đọc toàn lát, kèm mục Review Focus. **DỪNG** xin duyệt commit `docs(sp4b): runbook cắt lát 3, NB-127…138, smoke 4b3`; push là lần duyệt riêng. Deploy và cắt là việc riêng theo runbook.
