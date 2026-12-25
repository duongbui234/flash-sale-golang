# SP4b lát 5 — Hoàn tiền (6 route) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port sáu route hoàn tiền của Nest `3ed244e` sang Go, 0 diff trên replaydiff, không bao giờ gọi cổng hoàn hai lần cho cùng một khoản, chạy xen kẽ được với Nest trên cùng DB, kèm runbook cắt. Đây là lát cuối của SP4b.

**Architecture:** Ba lớp. (1) `payment/provider`: gọi API hoàn của VNPay, MoMo, Mock, trả một trong ba kết cục (xong, từ chối, không rõ). (2) `trading/payment`: `HoanTien` giành quyền bằng một transaction ngắn, gọi cổng **ngoài** transaction, rồi chốt bằng transaction thứ hai; `Chot` cho admin chốt tay lượt không rõ. (3) `trading/refund`: vòng đời yêu cầu hoàn, gọi lớp (2) khi duyệt.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, `shopspring/decimal`, chi, `breaker`, `idempotency`, `outbox`, `audit`, `jsbody`/`jsquery`, `replaydiff`; Node `v24.15.0`. Không thêm gói Go.

**Spec:** [`docs/superpowers/specs/2026-12-24-sp4b-trading-design.md`](../specs/2026-12-24-sp4b-trading-design.md) (§5.2–§5.5, §5.7, §5.10, §6 lát 5, §7, §8.3 mục 4–5, §10).

## Global Constraints

- Oracle: Nest `3ed244e`, `backend/src/modules/{payment,refund,voucher,order}`. Port nguyên hành vi, kể cả lỗi (Task 6 ghi NB) và các mục (c)–(f) của spec §5.10. **Không có** sai khác cố ý mới: request hoàn không bị cắt khi breaker hết giờ, vẫn chạy tới hạn HTTP riêng như Nest (khác `POST /payments`, ID-046).
- Không đổi DDL. `routes.yaml` không đổi trong Task 0–6.
- Số tiền: `shopspring/decimal`; ra JSON và `raw_request.amount` theo `Decimal.toString()`.
- Hạn transaction: hai transaction của lượt hoàn và của chốt tay `{Cho: <của HanTxTheoEnv>, Tong: 10s}`; duyệt, từ chối yêu cầu `pg.HanTxTheoEnv(Env)`.
- Mọi route ghi bọc `guard.KhongHuyCtx`.
- Dùng chung với Nest từng ký tự: endpoint idempotency `PATCH /api/v1/admin/refund-requests/:id/approve`; sự kiện outbox `refund.approved`, `refund.rejected` với `aggregate_type` `RefundRequest`; metric `refund_unknown_outcome_total{provider}`.
- Không in bí mật cổng ra log, test hay docs. Test và replay chỉ dùng cổng giả; **không gọi VNPay, MoMo thật**.
- Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff.
- Theo `AGENTS.md`: commit thẳng `master`, không trailer; không đưa vào commit ba file có thay đổi của chủ dự án.

| Route | Guard | Rate | Status |
|---|---|---|---|
| `POST /admin/payments/{id}/refund` | `payment:refund`, recent-auth | 5/60 s | 201 |
| `PATCH /admin/payments/{id}/refund-transactions/{txnId}/resolve` | `refund:manage`, recent-auth | 5/60 s | 200 |
| `POST /orders/{id}/refund-request` | `order:update`, recent-auth | mặc định | 201 |
| `PATCH /refund-requests/{id}/cancel` | `order:update`, recent-auth | mặc định | 200 |
| `PATCH /admin/refund-requests/{id}/approve` | `refund:manage`, recent-auth, idempotency bắt buộc | 5/60 s | 200 |
| `PATCH /admin/refund-requests/{id}/reject` | `refund:manage`, recent-auth | mặc định | 200 |

Mọi route theo thứ tự JWT → quyền → recent-auth. **Env mới của Go** (tên, mặc định, luật Joi như Nest): `VNPAY_API_URL` (uri, `https://sandbox.vnpayment.vn/merchant_webapi/api/transaction`), `VNPAY_API_TIMEOUT_MS` (nguyên 5000–60000, 30000), `MOMO_REFUND_ENDPOINT` (không kiểm lúc boot, vắng thì lỗi lúc gọi), `RESILIENCE_VNPAY_CHARGE_TIMEOUT_MS` (≥ 100, 5000), `RESILIENCE_VNPAY_CHARGE_ERROR_THR_PCT` (1–100, 50).

## Review Focus

1. **Hai admin cùng bấm hoàn, hay một bấm hoàn cả payment và một bấm duyệt yêu cầu:** cổng bị gọi đúng một lần, người thua nhận 409 → Task 3 `TestHoan_HaiAdminCungLuc`, Task 5 `TestHoan_DuaGiuaGoVaNest`.
2. **Cổng treo hay trả lời lạ:** không hứa "đã hoàn", không cho hoàn lại, số tiền vẫn bị giữ tới khi admin chốt tay; chốt "thất bại" mới hoàn lại được → Task 3 `TestHoan_KhongRo_RoiChot`.
3. **Nhóm nhiều đơn, hoàn từng đơn:** mỗi đơn hoàn đúng tiền của nó, tổng không vượt số đã thu, voucher chỉ trả lại khi cả nhóm đã hoàn → Task 3 `TestHoan_TungDon_DuCaNhom`.
4. **Go chết giữa lúc gọi cổng:** giao dịch REFUND còn `PENDING`, chặn lượt mới, và chốt tay được sau 60 giây ở cả hai backend → Task 5 `TestChot_GiaoDichCuaBenKia`.
5. **Người mua bấm "yêu cầu hoàn" hai lần, hay cho đơn của người khác:** một yêu cầu; đơn người khác 403 → Task 4 `TestTaoYeuCau_*`.

## Cần chủ dự án quyết

Không việc nào chặn viết code hay cắt trên dev bằng cổng MOCK.

| # | Việc | Mặc định trong plan |
|---|---|---|
| 1 | Lượt sandbox VNPay (trả tiền, IPN, hoàn một phần) chưa chạy | cắt trên dev; ghi rõ trong `cutover-log.md` rằng hoàn qua VNPay và MoMo chỉ chứng minh giống Nest, chưa chứng minh cổng thật nhận |
| 2 | Vòng thật trên dev duyệt yêu cầu hoàn đang `PENDING` của đơn thử lát 4 (cổng MOCK, không có tiền thật) | làm khi cắt |

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/trading/payment/provider/hoan.go`, `hoan_test.go`, `testdata/hoan.jsonl` | ba kết cục, gọi API hoàn của ba cổng, dịch lỗi mạng sang câu axios |
| `internal/trading/payment/hoan.go` | `HoanTien.Hoan`: kiểm, giành quyền, gọi cổng, chốt |
| `internal/trading/payment/chot.go` | chốt tay; hai nhánh xong/từ chối dùng chung |
| `internal/trading/payment/{dto,handler,module}.go` | hai DTO, hai handler admin |
| `internal/marketing/voucher/nha.go`, `db/query/marketing/voucher.sql` | `Nha`: trả lượt voucher của cả nhóm |
| `internal/trading/refund/{ghi,dto,handler,module}.go`, `db/query/trading/refund.sql` | tạo, huỷ, duyệt, từ chối yêu cầu |
| `scripts/probe/{p-hoan,p-dto,p-offline,sinh-muc-4b5}.mjs` | corpus cổng, corpus DTO, app Nest offline, biến thể |
| `test/shadow/replaydiff/{conggia,kichban4b5}.go`, `cmd/api/{replaydiff_sp4b,hoan_xuyen}_test.go`, `test/testdb/seed/trading-ks4b5.{sql,redis.json}` | cổng hoàn giả, cổng replay, hai bên chung DB |

Import chéo mới trong `test/arch/policy_test.go`: `trading/payment` → `marketing/voucher`; `trading/refund` → `trading/payment`. `db/ownership.yaml`: writer `trading/payment` (update) và reader cho `trading.refund_requests`; reader `trading/refund` cho `trading.orders` đã có.

---

### Task 0: Mốc

- [ ] Nest ở `3ed244e`, `make test`, `make lint` xanh, ghi SHA. Bảng nguồn: `payment.service.ts:492-1053, 1264-1385`, `refund.service.ts`, `providers/refund-outcome.ts`.

### Task 1: Ba cổng hoàn tiền

**Interfaces — Produces:**

```go
type KetCuc string
const (HoanXong KetCuc = "SUCCEEDED"; HoanTuChoi KetCuc = "DECLINED"; HoanKhongRo KetCuc = "UNKNOWN")
type YeuCauHoan struct {
	PaymentID, MaGD, IP, NguoiGoi string
	SoTien decimal.Decimal
	HoanDu bool        // vnp_TransactionType 02 hay 03
	TaoGoc time.Time   // vnp_TransactionDate
	LyDo   jsbody.Value
}
type KetQuaHoan struct {
	KetCuc KetCuc
	MaHoan, MaLoi *string
	Loi    jsbody.Value    // errorMessage; undefined khi xong. MoMo có thể trả không phải chuỗi
	Tho    json.RawMessage // rawResponse
}
type CongHoan interface { Hoan(ctx context.Context, y YeuCauHoan) KetQuaHoan; HanHoan() time.Duration }
```

**Luật:** mã từ chối VNPay `02 03 91 95 97`, MoMo `11 12 13 20 21 22 42 1080 1088`; `00`/`0` là xong; **mọi thứ khác là không rõ**. Breaker mở ⇒ từ chối `CIRCUIT_OPEN`. Lỗi mạng ⇒ không rõ, `NETWORK_ERROR` (VNPay) hay `HTTP_ERROR` (MoMo). Thiếu cấu hình đọc ngoài breaker ⇒ không rõ `PROVIDER_THREW` với đúng câu của Nest; thiếu endpoint (đọc trong breaker) ⇒ lỗi mạng. MoMo `MaGD` không phải số ⇒ từ chối `INVALID_TXN_ID`, không gọi. Cắt lý do theo đơn vị UTF-16: 250 (VNPay), 200 (MoMo), kể cả khi cắt đôi một emoji. Mock luôn xong, mã `MOCK-RFND-<8 ký tự>`.

- [ ] **Step 1: Corpus** `p-hoan.mjs`: provider thật của dist, HttpService giả giữ lại URL, thân, header; mỗi cổng ≥ 40 ca: đủ mã trong hai danh sách và mã lạ, mã là số/chuỗi/vắng/null, thân mảng/chuỗi/null, `message` không phải chuỗi, `transId` null, lý do 249/250/251 ký tự và emoji ở ranh giới, surrogate lẻ, tiền lẻ, hoàn đủ và một phần, thiếu từng biến cấu hình, HTTP 500, breaker mở.
- [ ] **Step 2: Test hỏng** `TestHoan_KhopCorpusNode` (kết cục, mã, thông điệp, `Tho` và **từng byte thân gửi đi**), `TestHoan_LoiMang` (timeout, từ chối kết nối, DNS, đứt giữa chừng ⇒ không rõ, câu của axios), `TestHoan_BreakerHetGio_RequestVanChay` (breaker hết giờ ⇒ không rõ, nhưng request không bị huỷ).
- [ ] **Step 3:** Viết `hoan.go`, thêm env vào `config.go` có test `TestConfig_HoanTien_NhuJoi`. **Step 4:** PASS. **Step 5: Đột biến:** thêm `94` vào danh sách từ chối; bỏ nhánh breaker mở; cắt theo rune; đổi `02`/`03` ⇒ đều đỏ.

### Task 2: Trả voucher và thân bốn DTO

**Produces:** `func (g *GiamGia) Nha(ctx context.Context, tx DB, nhomID, uid uuid.UUID) error`; `schemaHoan`, `schemaChot` (`trading/payment`); `schemaTaoYC`, `schemaDuyet`, `schemaTuChoi` (`trading/refund`).

- `Nha`: mỗi dòng `payment_discounts` của nhóm (theo dòng, không gộp): `usage_count - 1`, `updated_at` đồng hồ app, coupon không còn thì lỗi; rồi ví `used_at`, `order_group_id` về NULL. Không đổi `version`.
- [ ] Corpus DTO cho năm lớp bằng `p-dto.mjs`; test `TestSchema*_KhopCorpusNode`, `TestNha` (hai mã, một mã lặp hai dòng, nhóm không mã, ví của người khác không đổi).

### Task 3: Hoàn và chốt tay

**Interfaces — Produces:**

```go
type LenhHoan struct {
	PaymentID, NguoiGoi, IP string // PaymentID đúng chữ khách gửi
	LyDo      jsbody.Value
	DaGiaoOK  bool       // allowFulfilledOrders
	DonDich   *uuid.UUID // targetOrderId
	YeuCauID  string     // refundRequestId, đúng chữ khách gửi; rỗng ⇒ không có
}
type KetQuaHoan struct { Success bool; RefundTransactionID uuid.UUID; ProviderRefundID *string; Amount string; RefundedAt httpx.Time } // JSON camelCase đúng thứ tự Nest
type HoanTien struct { … }
func (h *HoanTien) Hoan(ctx context.Context, l LenhHoan) (*KetQuaHoan, error)
func (h *HoanTien) DonDaHoan(ctx context.Context, paymentID, donID uuid.UUID) (bool, error)
func (h *HoanTien) Chot(ctx context.Context, l LenhChot) (*KetQuaChot, error)
```

**Thứ tự kiểm của `Hoan`** (lỗi đầu tiên thắng): 404 payment → 400 `CANNOT_REFUND` → 409 `REFUND_IN_PROGRESS` → 400 thiếu `providerTxnId` → 400 `CANNOT_FULL_REFUND` → 400 `REFUND_TARGET_ORDER_NOT_FOUND` → 400 `REFUND_TARGET_ORDER_NOT_FULFILLED` → 400 `ALREADY_REFUNDED` → 400 `REFUND_AMOUNT_EXCEEDED` → 400 `REFUND_ORDER_NOT_REFUNDABLE` → 400 `UNSUPPORTED_PROVIDER` → giành quyền.

**Ba giai đoạn:**
1. Giành quyền (một tx): không còn REFUND `PENDING`; CAS `version` + `status`; cộng trước số hoàn vào `refunded_amount`; ghi REFUND `PENDING` với `raw_request`. Thua ⇒ 409, không gọi cổng.
2. Gọi cổng, không giữ transaction hay kết nối nào.
3. Xong ⇒ REFUND `SUCCESS`, chuyển đơn, payment `REFUNDED` khi đã đủ, gỡ `needsRefund`, trả voucher khi đã đủ. Từ chối ⇒ REFUND `FAILED`, trừ lại số đã giữ, 422 `REFUND_FAILED`. Không rõ ⇒ giữ nguyên, chỉ ghi câu trả lời của cổng, log `REFUND_OUTCOME_UNKNOWN`, metric, 502.

Chốt giai đoạn 3 hỏng sau khi cổng đã hoàn ⇒ log error `REFUND_SETTLE_FAILED`, trả lỗi, REFUND còn `PENDING` để chốt tay.

- [ ] **Step 1: Test hỏng** (integration, cổng giả trong tiến trình đếm số lần gọi): `TestHoan_ThuTuLoi`; `TestHoan_TungDon_DuCaNhom`; `TestHoan_CaPayment`; `TestHoan_NeedsRefund` (COMPLETED có đơn CANCELLED, EXPIRED lấy mã từ dòng WEBHOOK, bỏ đơn đã có yêu cầu PENDING); `TestHoan_HaiAdminCungLuc` (20 vòng, cổng gọi đúng một lần mỗi vòng); `TestHoan_TuChoi_NhaSoGiu`; `TestHoan_KhongRo_RoiChot`; `TestHoan_ChotHong_ConPending`; `TestHoan_KhongGiuKetNoi` (pool một kết nối: trong lúc cổng treo, truy vấn khác vẫn chạy); `TestNgayGoc` (`vnp_CreateDate` trong URL cũ, thiếu, hỏng).
- [ ] **Step 2: Test hỏng** chốt tay: `TestChot_ThuTuLoi` (404, 409 không còn PENDING, 409 `REFUND_TXN_IN_FLIGHT` ±1 ms quanh mốc 60 s), `TestChot_Xong_DuyetYeuCau`, `TestChot_ThatBai_NhaSoGiu`, `TestChot_HaiLanCungLuc`.
- [ ] **Step 3:** Viết code. **Step 4:** `-race` PASS cả `trading/payment`, `trading/order`, `marketing/voucher`. **Step 5: Đột biến:** bỏ kiểm PENDING trong tx; bỏ CAS version; gọi cổng trong tx; không cộng trước; nhánh không rõ nhả số giữ; trả voucher khi chưa đủ ⇒ đều đỏ.

### Task 4: Bốn route yêu cầu hoàn

- [ ] **Step 1: Test hỏng:** `TestTaoYeuCau_ThuTuLoi` (404, 403, trạng thái đơn, thiếu `delivered_at`, quá 7 ngày ±1 ms, không payment, payment chưa `COMPLETED`, đã hoàn, đã có yêu cầu), `TestTaoYeuCau_HaiLanCungLuc`, `TestHuyYeuCau_*` (khoá `REFUND_REQUEST_LOCKED`, của người khác 409, huỷ lần hai cho cùng đơn 500), `TestDuyet_*` (đơn `CANCELLED` bỏ cửa sổ 7 ngày, `payment_id` lệch, kết quả cổng không rõ giữ `PENDING`, xong ghi `APPROVED` + outbox + audit), `TestTuChoi_*`, `TestYeuCau_HTTP` (thứ tự lỗi, recent-auth, rate 5/60 s, idempotency chỉ ở duyệt).
- [ ] **Step 2:** Viết `ghi.go`, handler, gắn route, nối dây. **Step 3:** PASS, `TestHopDongRouteGuard`, `test/arch` xanh.

### Task 5: Replay và chạy xen kẽ với Nest

- [ ] **Step 1:** Cổng hoàn giả dùng chung hai bên (`conggia.go`): MoMo và VNPay, kịch bản chọn theo số tiền; mọi request nhả vào thân trả lời nên so `raw_response` là so request từng byte. Mã xong, từng mã từ chối, mã lạ, chậm quá breaker, đứt, HTTP 500, thân lạ.
- [ ] **Step 2:** Seed `trading-ks4b5.sql`, module `hoan` ở `p-offline.mjs`, `sinh-muc-4b5.mjs`: mỗi route ≥ 25 biến thể; chuỗi: hoàn từng đơn tới đủ nhóm, không rõ → chốt xong/thất bại → duyệt lại, duyệt gửi lại cùng khoá, tạo → huỷ → tạo, huỷ đơn đã trả rồi duyệt, 429.
- [ ] **Step 3:** `TestReplaydiff_4b5` 0 diff; cấy bốn lỗi đều bị bắt.
- [ ] **Step 4: Hai bên chung DB** (`hoan_xuyen_test.go`): `TestHoan_DuaGiuaGoVaNest` (hai admin ở hai backend, cổng giả đếm đúng một lần gọi mỗi khoản), `TestChot_GiaoDichCuaBenKia`, `TestDuyet_GuiLaiQuaBackendKia`, `TestHoan_LuongTron`.

### Task 6: Sổ lỗi, smoke, runbook, cổng cuối

- [ ] `nest-bugs.md` từ NB-153: thiếu cấu hình cổng bị coi là "không rõ" dù chưa gửi gì, nên payment kẹt tới khi chốt tay; huỷ yêu cầu hai lần cho cùng đơn ra 500 (unique `(order_id, status)`); chốt xong mà bước ghi `APPROVED` của yêu cầu hỏng thì yêu cầu còn `PENDING` dù tiền đã hoàn; những gì đọc code thấy thêm. Cập nhật NB-149 bằng test khoá.
- [ ] Smoke `4b5` (`so=12`), không ghi DB; `docs/runbook-sp4b-lat5.md`; `scripts/vong-hoan-4b5.sh`; `.env.example`.
- [ ] Cổng cuối: lint, test, test-int, replay `4b5`, `4b4`, `4b3`, worker, `sqlc-drift`. Reviewer mới đọc toàn lát.

---

## Cắt

Ba bước, mỗi bước một HUP, smoke và chốt chỉ đọc rồi mới sang bước sau:

1. `POST /orders/{id}/refund-request`, `PATCH /refund-requests/{id}/cancel`, `PATCH /admin/refund-requests/{id}/reject` (không gọi cổng)
2. `PATCH /admin/refund-requests/{id}/approve`
3. `POST /admin/payments/{id}/refund`, `PATCH /admin/payments/{id}/refund-transactions/{txnId}/resolve`

Vòng thật bằng cổng MOCK: duyệt yêu cầu đang `PENDING` của đơn thử lát 4; tạo yêu cầu cho đơn thử đã giao, từ chối nó. Chốt chỉ đọc: REFUND `PENDING` quá 2 phút = 0; `refunded_amount > amount` = 0; tổng REFUND `SUCCESS` + `PENDING` của mỗi payment bằng `refunded_amount`; yêu cầu `APPROVED` không có REFUND `SUCCESS` = 0.
