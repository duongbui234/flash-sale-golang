# SP4b lát 0 — Đợt sửa Nest (và phần Go đi kèm) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Sửa 5 lỗi tiền/bảo mật, làm tròn voucher, NB-047/048, chặn số lẻ và các phần đi kèm ở Nest bằng 3 commit chủ dự án duyệt từng cái, cùng phần Go phải đổi theo (quyền, chặn số lẻ), để dev hết lỗi và có oracle cho SP4b.

**Architecture:** Repo Nest `duongbui234/flash-sale` (working copy `/home/claude/flash-sale-flag`, master `b6ed003`): ba commit, mỗi commit dừng chờ chủ dự án duyệt rồi mới push. Repo Go (master): hai commit đi theo (sau commit Nest 1 và 2) cập nhật dữ liệu quyền, golden và validate. Không đụng dev; deploy là việc của chủ dự án.

**Tech Stack:** NestJS + Prisma + jest (`pnpm --filter backend test`), class-validator, Redis Lua; Go, `jsquery`, `dtocorpus`, replaydiff + `scripts/probe/p-offline.mjs`, `scripts/capture-golden.sh`, `scripts/dump-fixture.sh`.

**Spec:** `docs/superpowers/specs/2026-12-24-sp4b-trading-design.md` (§5 là phần plan này làm; §1 bảng quyết định). Spec cha `docs/superpowers/specs/2026-12-20-sp4-trading-design.md` (luật dừng 8).

## Global Constraints

- Commit repo Go và repo Nest: tác giả **và** committer `duongbui234 <buiducduong2342000@gmail.com>`, không Co-Authored-By hay trailer nào, không PR, `git pull --rebase` trước push, không force-push.
- Commit Nest (luật dừng 8): **dừng trước mỗi push**, gửi chủ dự án diff tóm tắt + kết quả test, push chỉ sau khi họ duyệt commit đó.
- Không đụng dev. Deploy Nest, deploy Go, chạy SQL trên dev là việc của chủ dự án.
- Không đổi schema DB (spec §5.2): cờ trong `payments.metadata`, liên kết trong `payment_transactions.raw_request`.
- Mọi số dòng trong plan là của Nest `475ac71`/`b6ed003` (hai commit không khác ở các file này).
- Oracle SP4b = SHA commit Nest 3 sau khi push (ghi vào spec ở Task 13).
- Tên 3 cron phía Go (`order-expiry`, `payment-expiry`, `order-auto-complete`) **không** khai ở lát 0 mà ở lát 3/4 cùng worker thật (lệch spec §11 mục 1, quyết định khi viết plan: khai tên trước khi có worker cho phép bật `GO_WORKERS_ON` một tên không làm gì, rồi tắt Nest là mất cron).
- Không cài gói mới ngoài lockfile hiện có (cài theo lockfile đã được duyệt); đổi phiên bản gói là Task 0, chỉ làm khi chủ dự án chọn.

## Review Focus

1. **Hai admin duyệt cùng một payment cùng lúc** (cả #21 lẫn #34): cổng bị gọi đúng một lần, người thua nhận 409 → test ở Task 12 (`hai lượt refund song song`).
2. **Cổng trả mã "đang xử lý"** (VNPay 94, MoMo 1000/7000/9000): phải giữ PENDING, không nhả → test bảng mã ở Task 11.
3. **Khách mở lại trang thanh toán** sau vài phút: URL mới giữ `vnp_CreateDate = created_at` và `vnp_ExpireDate = expired_at` đã kẹp → test ở Task 9 (`replay PENDING giữ ngày`) và Task 11 (`vnp_CreateDate`).
4. **Idempotency key có `%` hoặc `_`** không khớp nhầm đơn của key khác cùng user → test ở Task 3.
5. **Hoàn đơn thứ hai của nhóm khi đơn thứ nhất đã hoàn**: payment sang REFUNDED, voucher nhả đúng một lần → test ở Task 12 (`hoàn lần hai đủ tiền`).

---

### Task 0: Quyết định CI repo Nest đang đỏ (việc của chủ dự án)

CI Nest trên `b6ed003` (kiểm 2026-12-24): `audit`, `Docker build check`, `Build & push images to GHCR` đỏ vì `pnpm audit --prod --audit-level=high` (14 lỗ: 1 critical, 5 high — `cross-spawn <7.1.1`, `socket.io`/`engine.io <6.6.13`, `ws <8.23.0`, …). Không phải do commit cờ; ảnh Nest không build được trên CI nên chủ dự án không deploy được bản sửa qua đường ảnh CI.

- [ ] **Step 1:** Hỏi chủ dự án (một câu, trước Task 1):
  1. **Nâng gói trong một commit Nest riêng trước commit 1:** `overrides:` trong `pnpm-workspace.yaml` cho các gói trên tới bản vá, `pnpm install` cập nhật lockfile, chạy toàn bộ jest + build. Cần họ duyệt việc đổi lockfile (gói mới tải về) và duyệt commit đó.
  2. **Để nguyên:** họ build ảnh tay (bỏ bước audit) khi deploy.
- [ ] **Step 2:** Nếu chọn 1: làm đúng như mô tả, `pnpm --filter backend test` và `pnpm --filter backend build` xanh, commit `chore(deps): vá lỗ pnpm audit (cross-spawn, socket.io, ws, …)`, dừng chờ duyệt, push, kiểm CI Nest `audit` xanh. Nếu chọn 2: ghi một dòng vào báo cáo cuối.

### Task 1: Chuẩn bị working copy Nest

**Files:** không đổi file.

- [ ] **Step 1:** `cd /home/claude/flash-sale-flag && git fetch origin && git checkout master && git pull --rebase` → HEAD là `b6ed003` (hay commit Task 0). File `.agents/skills/gitnexus-cli/` chưa theo dõi: để nguyên, không add.
- [ ] **Step 2:** `pnpm install --frozen-lockfile` (lockfile không đổi) rồi `pnpm --filter backend test` → xanh làm mốc. Ghi số test.

---

## Commit Nest 1 — quyền, cờ, idempotency, khoá cron

### Task 2: NB-047 tách quyền admin, NB-048 `order:update` cho USER

**Files:**
- Modify: `packages/shared-types/src/permissions.ts` (thêm `PERMISSIONS.PAYMENT.READ_ALL`, thêm `PERMISSIONS.ORDER.UPDATE` vào `ROLE_PERMISSIONS.USER`)
- Modify: `backend/src/modules/payment/admin/refund.controller.ts:66,74` (`payment:read` → `payment:read-all`)
- Test: `backend/src/modules/payment/admin/refund.controller.spec.ts` (tạo nếu chưa có), `backend/src/modules/authz/authz.service.spec.ts`, `backend/src/modules/order/order.controller.spec.ts`

**Interfaces:**
- Produces: khoá `payment:read-all` (mô tả `View all payments (admin)`), đặt **cuối** khối `PAYMENT` của `PERMISSIONS` (id DB cấp theo thứ tự upsert lúc boot, nên các id cũ không đổi). ADMIN có qua `__ALL__`. USER và SELLER giữ `payment:read`.

- [ ] **Step 1: Test hỏng:**
  - `ROLE_PERMISSIONS.USER chứa order:update`, `không chứa payment:read-all`; `SELLER kế thừa order:update` (qua `ROLE_HIERARCHY`).
  - `GET /admin/payments` và `GET /admin/payments/:id/transactions` khai `@RequirePermissions('payment:read-all')` (đọc metadata bằng `Reflector` như các spec controller sẵn có).
  - USER vẫn qua guard của `GET /payments/providers` và `GET /payments/:id` (`payment:read`).
  - `PATCH /orders/:id/confirm` và `PATCH /orders/:id/ship` với USER không phải seller của đơn ⇒ lỗi như service hiện trả (403/404, giữ đúng mã hiện tại); với seller của đơn ⇒ qua.
- [ ] **Step 2:** `pnpm --filter backend test -- authz refund.controller order.controller` → FAIL.
- [ ] **Step 3:** Sửa hai file trên. Không sửa seed hay migration: `AuthzService.onModuleInit` đồng bộ `PERMISSION_DEFS` và `ROLE_PERMISSIONS` vào DB lúc boot (`authz.service.ts:19-21,78-110`).
- [ ] **Step 4:** Test → PASS; `pnpm --filter @flash-sale/shared-types build` xanh.

### Task 3: Idempotency checkout gắn với user (spec §5.1)

**Files:**
- Modify: `backend/src/modules/checkout/checkout.service.ts:61-66,193,315-319`
- Test: `backend/src/modules/checkout/checkout.service.spec.ts`

**Interfaces:**
- Produces: `orders.idempotency_key` = `` `${userId}:${idempotencyKey}_${shopId}` ``; `findExistingByIdempotencyKey(userId: string, idempotencyKey: string)`.

- [ ] **Step 1: Test hỏng:** `hai user cùng key ⇒ hai bộ đơn riêng`; `cùng user cùng key ⇒ trả lại groupId cũ`; `key "a%" không khớp đơn của key "ab"` và `key "a_" không khớp đơn của key "ab"` cùng user.
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Sửa. Nếu `startsWith` của Prisma không thoát `%`/`_` (test sẽ cho thấy), lọc thêm bằng so tiền tố trên chuỗi đã đọc về (`key.startsWith(prefix)`) sau truy vấn, hoặc thoát wildcard; chọn cách qua test. Đơn tạo trước bản sửa (định dạng cũ) sẽ không còn được trả lại theo key: chấp nhận, ghi một dòng comment.
- [ ] **Step 4:** PASS.

### Task 4: Cờ `NEST_WORKERS_OFF` thêm 4 worker (spec §5.8)

**Files:**
- Modify: `backend/src/common/workers-off.ts` (`WORKER_NAMES` thêm `'stock-reservation'`, `'order-expiry'`, `'payment-expiry'`, `'order-auto-complete'`)
- Modify: `backend/src/modules/messaging/messaging.module.ts` (loại `StockReservationConsumer` khỏi `providers` khi tắt, cùng cách các consumer SP4a)
- Modify: `backend/src/modules/order/order-expiry.service.ts:36`, `backend/src/modules/order/order-auto-complete.service.ts:26`, `backend/src/modules/payment/payment-expiry.service.ts:24` (dòng đầu mỗi nhịp `if (isWorkerOff('<tên>')) return;`)
- Test: `backend/src/common/workers-off.spec.ts`, spec của 3 cron, spec module messaging

- [ ] **Step 1: Test hỏng:** mỗi cron với cờ chứa tên của nó ⇒ không truy vấn DB, không gọi Redis `set`; `NEST_WORKERS_OFF=stock-reservation` ⇒ module không có provider consumer; Joi nhận 4 tên mới, vẫn chặn tên lạ.
- [ ] **Step 2:** FAIL. **Step 3:** Sửa. **Step 4:** PASS.

### Task 5: Khoá Redis của `order-auto-complete` so-giá-trị-rồi-xoá (spec §5.9)

**Files:**
- Modify: `backend/src/modules/order/order-auto-complete.service.ts:8,28,66`
- Test: `backend/src/modules/order/order-auto-complete.service.spec.ts`

- [ ] **Step 1: Test hỏng:** `nhả khoá không xoá khoá của bên khác` (đặt sẵn `cron:order-auto-complete` = token khác, chạy `processBatch`, khoá còn nguyên); giá trị khoá là UUID, `EX` giữ nguyên `LOCK_TTL_SECONDS`.
- [ ] **Step 2:** FAIL. **Step 3:** Dùng đúng script Lua và cách sinh token của `payment-expiry.service.ts:44-60`. **Step 4:** PASS.
- [ ] **Step 5: Commit Nest 1** (cả Task 2-5): `pnpm --filter backend test` và `pnpm --filter backend lint` xanh, rồi
  `git commit -m "fix(trading): tách quyền đọc payment admin (NB-047), order:update cho USER (NB-048), idempotency checkout theo user, cờ 4 worker giao dịch, khoá auto-complete an toàn"`.
- [ ] **Step 6: DỪNG.** Gửi chủ dự án: danh sách file, tóm tắt diff từng mục, số test trước/sau. Push (`git pull --rebase && git push origin master`) chỉ sau khi họ duyệt; ghi SHA.

### Task 6 (Go): quyền mới theo commit Nest 1

**Files:**
- Modify: `internal/platform/authz/authz.go` (63 hằng: thêm `PaymentReadAll = "payment:read-all"` đúng vị trí trong `PERMISSIONS`; `TatCa` theo), `internal/platform/authz/authz_test.go` (62 → 63)
- Modify: `internal/platform/authz/testdata/permissions-node.json` (sinh lại), `test/testdb/seed/rbac.sql` (dump lại)
- Modify: các golden auth có danh sách quyền trong `test/golden/responses/` (sinh lại), `cmd/api/auth_xuyen_backend_test.go` nếu X7 so danh sách quyền
- Modify: `docs/nest-bugs.md` (NB-047, NB-048: "ĐÃ SỬA ở Nest `<SHA commit 1>`", NB-047 ghi cách sửa là tách quyền admin)

- [ ] **Step 1:** `NEST_BACKEND=/home/claude/flash-sale-flag/backend node scripts/probe/p-permissions.mjs > internal/platform/authz/testdata/permissions-node.json` (build `shared-types` trước). `go test ./internal/platform/authz/ -count=1` → FAIL (62 ≠ 63).
- [ ] **Step 2:** Thêm hằng → PASS.
- [ ] **Step 3:** Dựng DB thử, boot Nest đã sửa một lần cho `AuthzService` đồng bộ quyền, `scripts/dump-fixture.sh` với cùng bộ lọc đầu file `rbac.sql` → `test/testdb/seed/rbac.sql`. Kiểm `git diff`: chỉ thêm dòng `payment:read-all`, dòng `role_permissions` USER→`order:update`, ADMIN→khoá mới; id cũ không đổi.
- [ ] **Step 4:** Sinh lại golden auth bằng `scripts/capture-golden.sh` (nhóm `auth-off-*` theo luật `CHI_MUC` trong file; nhóm `auth-*` sống theo cùng script với Nest đã sửa). Kiểm bằng một lệnh so: mọi file đổi chỉ khác ở mảng quyền (thêm `order:update` cho USER/SELLER, `payment:read-all` cho ADMIN).
- [ ] **Step 5:** `go test ./... -count=1 -short` và `RUN_REPLAYDIFF=1 go test ./cmd/api/ -run 'Replaydiff_3|Authdiff' -count=1` xanh.
- [ ] **Step 6: Commit Go** `test(sp4b): quyền payment:read-all và order:update cho USER theo Nest <SHA>`; pull --rebase, push master, CI xanh.

---

## Commit Nest 2 — IPN trễ, làm tròn voucher, chặn số lẻ

### Task 7: Làm tròn xuống voucher phần trăm (spec §5.6)

**Files:**
- Modify: `backend/src/modules/voucher/discount-calculator.ts:139-141`
- Test: `backend/src/modules/voucher/discount-calculator.spec.ts` (tạo nếu chưa có)

- [ ] **Step 1: Test hỏng:** `12.5% của 99999 ⇒ 12499`; `10% của 15 ⇒ 1`; `33% của 100 với maxDiscount 30 ⇒ 30`; `làm tròn trước khi so maxDiscount` (`12.5% của 1001`, max `125` ⇒ `125`); bảng ca này lưu thêm ra `backend/src/modules/voucher/__fixtures__/rounding-corpus.json` để lát 3 làm corpus Go.
- [ ] **Step 2:** FAIL. **Step 3:** `.toDecimalPlaces(0, Prisma.Decimal.ROUND_DOWN)` ngay sau phép tính phần trăm. **Step 4:** PASS.

### Task 8: Chặn số lẻ ở đầu vào (spec §5.6, QĐ4b-16)

**Files:**
- Modify: `backend/src/modules/product/dto/create-product.dto.ts:44-52` và `update-sku.dto.ts:5-15` (`@IsNumber()` → `@IsInt()` cho `price`, `originalPrice`; giữ `@Min(0)`)
- Modify: `backend/src/modules/voucher/dto/create-admin-voucher.dto.ts:22-24`, `create-seller-voucher.dto.ts:20-22` (`minOrderValue`, `maxDiscount`: thêm `@Matches(/^\d+$/, { message: '$property must be an integer number string' })` sau `@IsNumberString()`)
- Modify: `backend/src/modules/voucher/voucher.service.ts:394,528` (khi `type === 'FIXED_AMOUNT'` và `discountValue` không khớp `/^\d+$/` ⇒ `BadRequestException` theo đúng dạng lỗi các nhánh khác trong service, `code: 'VOUCHER_AMOUNT_NOT_INTEGER'`, `message: 'discountValue phải là số nguyên đồng khi type = FIXED_AMOUNT'`)
- Test: spec DTO sản phẩm, `voucher.service.spec.ts`

- [ ] **Step 1: Test hỏng:** `price 1000.5 ⇒ 400 "price must be an integer number"`; `originalPrice 0.1` tương tự; `maxDiscount "1000.5" ⇒ 400`; `minOrderValue "1e3" ⇒ 400`; `FIXED_AMOUNT discountValue "5000.5" ⇒ 400 VOUCHER_AMOUNT_NOT_INTEGER`; `PERCENTAGE discountValue "12.5" ⇒ qua`; `price 1000 ⇒ qua`.
- [ ] **Step 2:** FAIL. **Step 3:** Sửa. **Step 4:** PASS.

### Task 9: IPN trễ — kẹp hạn, cờ `needsRefund` (spec §5.2)

**Files:**
- Modify: `backend/src/modules/payment/payment.service.ts:145-166` (nhánh trả lại PENDING), `:176-194` (tạo payment: `expiredAt` kẹp; từ chối nhóm có đơn đã hết hạn), `:287-296` (IPN cho payment EXPIRED/FAILED), `:390-400` (IPN cho đơn không còn PENDING)
- Modify: `backend/src/modules/payment/providers/payment-provider.interface.ts` (`CreatePaymentRequest` thêm `expiresAt: Date`)
- Modify: `backend/src/modules/payment/providers/vnpay/vnpay.provider.ts:41-61` (`vnp_ExpireDate` = `request.expiresAt`)
- Test: `payment.service.spec.ts`, `vnpay.provider.spec.ts`

**Interfaces:**
- Produces: `payments.metadata.needsRefund: boolean` (giữ mọi khoá `metadata` sẵn có); dòng `payment_transactions` type `WEBHOOK` status `SUCCESS` amount = số cổng báo cho ca EXPIRED/FAILED; metric counter `payment_late_success_total{provider, reason}` với `reason ∈ {order_not_pending, payment_expired, payment_failed}` (dùng bộ metric sẵn có của Nest); hạn đơn = `order.createdAt + 15'30"` (cùng hằng với cron `order-expiry`, import chứ không chép số).

- [ ] **Step 1: Test hỏng:**
  - `expiredAt = min(now + timeoutMs, hạn sớm nhất của các đơn)`;
  - `nhóm có đơn đã quá hạn ⇒ 409 PAYMENT_ORDER_EXPIRED`, không tạo payment;
  - `replay PENDING giữ ngày`: URL VNPay dựng lại có `vnp_ExpireDate` = `expired_at` (không phải now+15');
  - `IPN thành công, đơn đã CANCELLED ⇒ payment COMPLETED, metadata.needsRefund = true, metric reason=order_not_pending, đơn vẫn CANCELLED`;
  - `IPN thành công, payment EXPIRED ⇒ payment giữ EXPIRED, needsRefund = true, có dòng WEBHOOK SUCCESS, trả "00"`; cùng ca cho FAILED.
- [ ] **Step 2:** FAIL. **Step 3:** Sửa (MoMo không nhận trường hạn mới — spec §5.2). **Step 4:** PASS.
- [ ] **Step 5: Commit Nest 2** (Task 7-9): test + lint xanh, `git commit -m "fix(trading): kẹp hạn thanh toán theo hạn đơn và cờ needsRefund cho IPN trễ, làm tròn xuống voucher %, chặn số lẻ ở giá SKU và tiền voucher"`.
- [ ] **Step 6: DỪNG** chờ duyệt như Task 5 Step 6; push sau khi duyệt; ghi SHA.

### Task 10 (Go): chặn số lẻ phía Go theo commit Nest 2

**Files:**
- Modify: `internal/catalog/product/dto_ghi.go:47,51,100,104` (`IsNumberThan` → `IsIntThan("<trường> must be an integer number")`, giữ thứ tự kiểm như metadata Nest)
- Modify: `internal/marketing/voucher/dto.go:162-181` (`minOrderValue`, `maxDiscount` thêm kiểm regex sau `IsNumberStringThan`), `internal/marketing/voucher/service.go` (kiểm `FIXED_AMOUNT` cùng mã và thông điệp Task 8)
- Modify: `internal/catalog/product/testdata/dto-ghi.jsonl`, `internal/marketing/voucher/testdata/dto.jsonl` (sinh lại), `scripts/probe/sinh-muc-3e.mjs`, `sinh-muc-3f.mjs` (thêm biến thể số lẻ), `test/golden/offline/product.muc.jsonl`, `voucher.muc.jsonl` (sinh lại)

- [ ] **Step 1:** Sinh lại corpus DTO từ Nest đã sửa (build `backend` trước): `NEST_BACKEND=/home/claude/flash-sale-flag/backend node scripts/probe/p-dto-product.mjs > internal/catalog/product/testdata/dto-ghi.jsonl`, và `p-dto.mjs` với cấu hình voucher đang dùng. `go test ./internal/catalog/product/ ./internal/marketing/voucher/ -run Dto -count=1` → FAIL ở các dòng số lẻ.
- [ ] **Step 2:** Sửa validate Go → PASS.
- [ ] **Step 3:** Thêm biến thể vào `sinh-muc-3e.mjs` (`price` lẻ khi tạo, thêm SKU, sửa SKU; `originalPrice` lẻ) và `sinh-muc-3f.mjs` (admin và seller: `FIXED_AMOUNT` lẻ, `PERCENTAGE` 12.5, `maxDiscount` lẻ, `minOrderValue` lẻ), sinh lại `.muc.jsonl`.
- [ ] **Step 4:** Replaydiff với oracle = Nest commit 2: `NEST_BACKEND=/home/claude/flash-sale-flag/backend RUN_REPLAYDIFF=1 go test ./cmd/api/ -run 'Replaydiff_3e|Replaydiff_3f' -count=1` → mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff.
- [ ] **Step 5: Commit Go** `feat(sp4b): chặn số lẻ ở giá SKU và tiền voucher theo Nest <SHA commit 2>`; push, CI xanh.

---

## Commit Nest 3 — hoàn tiền

### Task 11: Provider trả ba kết cục và ngày gốc VNPay (spec §5.3)

**Files:**
- Modify: `backend/src/modules/payment/providers/payment-provider.interface.ts:21-31,62-69`
- Modify: `backend/src/modules/payment/providers/vnpay/vnpay.provider.ts:41-61,92-145`, `momo/momo.provider.ts` (refund), `mock/mock.provider.ts` (refund)
- Create: `backend/src/modules/payment/providers/refund-outcome.ts`
- Test: `vnpay.provider.spec.ts`, `momo.provider.spec.ts`, `refund-outcome.spec.ts`

**Interfaces:**
- Produces:
  - `RefundRequest` thêm `fullRefund: boolean` (VNPay `vnp_TransactionType` `'02'` khi true, `'03'` khi false) và `originalCreatedAt: Date`.
  - `RefundResult` thêm `outcome: 'SUCCEEDED' | 'DECLINED' | 'UNKNOWN'` (`success` giữ, bằng `outcome === 'SUCCEEDED'`).
  - `classifyVnpayRefund(code: string | undefined): RefundOutcome`, `classifyMomoRefund(code: number | undefined): RefundOutcome` trong `refund-outcome.ts`.
  - VNPay: `vnp_CreateDate` của URL thanh toán = `formatVNDate(payment.createdAt)` (`CreatePaymentRequest` thêm `createdAt: Date`, cả lần đầu lẫn nhánh trả lại PENDING); refund gửi `vnp_TransactionDate = formatVNDate(request.originalCreatedAt)`.
- **Danh sách từ chối rõ ràng** (spec §5.3 giao cho plan này; chỉ những mã tài liệu nói yêu cầu bị từ chối và không có tiền nào đi):
  - VNPay refund `vnp_ResponseCode`: `00` ⇒ SUCCEEDED; `02`, `03`, `91`, `95`, `97` ⇒ DECLINED; còn lại (gồm `94` đang xử lý, `99`) ⇒ UNKNOWN.
  - MoMo refund `resultCode`: `0` ⇒ SUCCEEDED; `11`, `12`, `13`, `20`, `21`, `22`, `42`, `1080`, `1088` ⇒ DECLINED; còn lại (gồm `1081` "giao dịch gốc có thể đã được hoàn" — chủ dự án duyệt 2026-12-24 giữ PENDING để admin kiểm, `1000`, `7000`, `7002`, `8000`, `9000`, `40`, `41`, `99`) ⇒ UNKNOWN.
  - Lỗi mạng, timeout, HTTP không 2xx, thân không đọc được ⇒ UNKNOWN. Breaker mở, lỗi kiểm tra trước khi gửi ⇒ DECLINED (request chưa đi).
  - Mock: theo `MOCK_PAYMENT_FAIL_RATE` như hiện nay, thất bại ⇒ DECLINED.

- [ ] **Step 1:** Mở trang tài liệu hoàn tiền chính thức của VNPay và MoMo, đối chiếu từng mã DECLINED ở trên; mã nào tài liệu không nói rõ là "bị từ chối, chưa xử lý" thì chuyển sang UNKNOWN. Ghi nguồn (URL tài liệu) vào comment đầu `refund-outcome.ts`.
- [ ] **Step 2: Test hỏng:** bảng mã cho hai hàm phân loại (mọi mã trong danh sách + một mã lạ + `undefined`); `NETWORK_ERROR`/`HTTP_ERROR` ⇒ UNKNOWN; VNPay refund một phần gửi `'03'`, đủ gửi `'02'`; `vnp_TransactionDate` = `originalCreatedAt` định dạng giờ VN; URL thanh toán có `vnp_CreateDate` = `createdAt` (cả khi dựng lại).
- [ ] **Step 3:** FAIL. **Step 4:** Sửa. **Step 5:** PASS.

### Task 12: Giành quyền trước khi gọi cổng, hoàn từng đơn, `needsRefund` (spec §5.2, §5.3, §5.4)

**Files:**
- Modify: `backend/src/modules/payment/payment.service.ts:460-634` (`refund`)
- Modify: `backend/src/modules/payment/admin/refund.controller.ts:31-62` (#21 nhận payment có `needsRefund`)
- Test: `payment.service.spec.ts` (đơn vị), `backend/test/integration/refund-race.int-spec.ts` (DB thật, `pnpm --filter backend test:int`)

**Interfaces:**
- Consumes: `RefundRequest`/`RefundResult` Task 11.
- Produces: `refund(input: RefundPaymentInput & { targetOrderId?: string; refundRequestId?: string })`; trả 409 `REFUND_IN_PROGRESS` khi payment có REFUND PENDING; 502 `REFUND_OUTCOME_UNKNOWN` khi kết cục UNKNOWN (sau khi đã ghi PENDING); metric `refund_unknown_outcome_total{provider}`.
- Luật: tx 1 = CAS `payments` theo `version` + trạng thái (COMPLETED, hay EXPIRED/FAILED khi `needsRefund`), kiểm `refunded_amount + amount ≤ payment.amount`, cộng trước vào `refunded_amount`, ghi REFUND PENDING với `raw_request.refundRequestId`, `raw_request.targetOrderId`. Số hoàn: `totalPrice` đơn đích, hay phần còn lại khi không có đơn đích. Sau cổng: SUCCEEDED ⇒ REFUND SUCCESS; đơn đích PAID/DELIVERED/COMPLETED → REFUNDED, đơn CANCELLED giữ nguyên; payment → REFUNDED và `voucher.release` khi `refunded_amount = amount`, gỡ `needsRefund`. DECLINED ⇒ REFUND FAILED, trừ lại. UNKNOWN ⇒ giữ nguyên PENDING.

- [ ] **Step 1: Test hỏng:**
  - `hai lượt refund song song` (integration, hai `Promise.all`) ⇒ provider mock được gọi 1 lần, một bên 409;
  - `UNKNOWN ⇒ REFUND PENDING, refunded_amount giữ, lượt sau 409 REFUND_IN_PROGRESS, provider không gọi lần 2`;
  - `DECLINED ⇒ FAILED, refunded_amount trả về cũ`;
  - `nhóm 2 đơn, hoàn A ⇒ payment COMPLETED, refunded_amount = A, voucher chưa nhả, VNPay '03'`; `hoàn lần hai đủ tiền ⇒ REFUNDED, voucher nhả đúng 1 lần, '03'` (phần còn lại không phải toàn bộ payment);
  - `hoàn toàn bộ một lần ⇒ '02'`;
  - `payment EXPIRED + needsRefund ⇒ #21 hoàn được, kết thúc REFUNDED, needsRefund = false`; `payment EXPIRED không cờ ⇒ 409 như cũ`;
  - `đơn đích CANCELLED ⇒ giữ CANCELLED, không ném INVALID_ORDER_TRANSITION`.
- [ ] **Step 2:** FAIL. **Step 3:** Sửa. **Step 4:** PASS (cả `test:int`).

### Task 13: Yêu cầu hoàn — huỷ đơn đã trả, duyệt, route chốt PENDING (spec §5.3, §5.5)

**Files:**
- Modify: `backend/src/modules/order/order.service.ts:57-208` (`transition` sang CANCELLED từ PAID/PROCESSING tạo `refund_requests` PENDING trong cùng tx)
- Modify: `backend/src/modules/refund/refund.service.ts:107-198` (`cancel`, `approve`)
- Modify: `backend/src/modules/payment/admin/refund.controller.ts` (route mới), `backend/src/modules/payment/payment.service.ts` (hàm `resolveRefundTransaction`)
- Create: `backend/src/modules/payment/dto/resolve-refund.dto.ts`
- Test: `order.service.spec.ts`, `refund.service.spec.ts` (tạo nếu chưa có), `refund.controller.spec.ts`

**Interfaces:**
- Consumes: `refund(...)` Task 12.
- Produces:
  - Yêu cầu tự tạo: `userId` = người mua của đơn, `reason` = lý do huỷ, audit ghi người huỷ.
  - `approve`: nhận đơn CANCELLED có payment COMPLETED (bỏ cửa sổ 7 ngày cho ca này); gọi `refund({ targetOrderId, refundRequestId })`; SUCCEEDED ⇒ APPROVED như cũ; UNKNOWN ⇒ 502 `REFUND_OUTCOME_UNKNOWN`, yêu cầu giữ PENDING; DECLINED ⇒ lỗi như nhánh thất bại hiện có, yêu cầu giữ PENDING.
  - `cancel`: đơn của yêu cầu là CANCELLED ⇒ 409 `REFUND_REQUEST_LOCKED`.
  - Route `PATCH /admin/payments/:id/refund-transactions/:txnId/resolve`, thân `ResolveRefundDto { result: 'SUCCESS' | 'FAILED'; note: string }` (`@IsIn`, `@IsString @MinLength(1) @MaxLength(500)`), `@RequirePermissions('refund:manage')`, `RequireRecentAuthGuard`, `@Throttle` giống #21, audit `payment.refund.resolve`. REFUND không PENDING ⇒ 409 `REFUND_TXN_NOT_PENDING`. SUCCESS ⇒ nhánh SUCCEEDED của Task 12 + yêu cầu liên kết (nếu có) sang APPROVED (`refundedAmount`, `providerRefundId` = null) và outbox `refund.approved`; FAILED ⇒ nhánh DECLINED, yêu cầu giữ PENDING.

- [ ] **Step 1: Test hỏng:**
  - `admin huỷ đơn PAID ⇒ CANCELLED + 1 yêu cầu PENDING userId = người mua`; `đơn đã có yêu cầu PENDING ⇒ không tạo trùng, không 500`; `huỷ đơn PENDING ⇒ không tạo yêu cầu`;
  - `duyệt yêu cầu của đơn CANCELLED ⇒ hoàn đúng totalPrice đơn đó`;
  - `người mua huỷ yêu cầu của đơn CANCELLED ⇒ 409 REFUND_REQUEST_LOCKED`;
  - `approve gặp UNKNOWN ⇒ 502, yêu cầu PENDING`; `resolve SUCCESS ⇒ yêu cầu APPROVED + outbox refund.approved`; `resolve FAILED ⇒ nhả, yêu cầu PENDING, duyệt lại được`; `resolve txn đã SUCCESS ⇒ 409`; `USER gọi resolve ⇒ 403`.
- [ ] **Step 2:** FAIL. **Step 3:** Sửa. **Step 4:** PASS.
- [ ] **Step 5: Commit Nest 3** (Task 11-13): test + test:int + lint xanh, `git commit -m "fix(refund): giành quyền trước khi gọi cổng, kết quả không rõ giữ PENDING và route chốt tay, hoàn từng đơn, yêu cầu hoàn khi huỷ đơn đã trả, ngày gốc VNPay"`.
- [ ] **Step 6: DỪNG** chờ duyệt; push sau khi duyệt; ghi SHA.

### Task 14: Chốt lát 0 trong repo Go

**Files:**
- Modify: `docs/superpowers/specs/2026-12-24-sp4b-trading-design.md` (§5: dòng "Oracle SP4b = Nest `<SHA commit 3>`")
- Create: `docs/runbook-sp4b-lat0.md`

- [ ] **Step 1:** Viết runbook (việc của chủ dự án, theo thứ tự): deploy Nest commit 3 (hay ảnh build tay nếu Task 0 chọn 2) và Go master lên dev cùng đợt; kiểm boot Nest log đồng bộ quyền; `GET /admin/payments` bằng USER ⇒ 403, bằng ADMIN ⇒ 200; tạo SKU `price: 1000.5` ⇒ 400; chạy câu SQL chỉ đọc ở spec §5.6 và xử lý dòng lẻ trước lát 3; `scripts/smoke-sp3.sh`; một dòng `docs/cutover-log.md` "lát 0 deploy".
- [ ] **Step 2: Commit Go** `docs(sp4b): runbook lát 0, oracle Nest <SHA>`; push, CI xanh.
- [ ] **Step 3:** Báo chủ dự án: SHA 3 commit Nest, 2-3 commit Go, CI hai repo, runbook, việc của họ.
