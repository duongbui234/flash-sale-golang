# SP5 lát 0 — Đợt sửa Nest cho flash sale Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Sửa bốn nhóm lỗi flash sale ở Nest bằng ba commit mà chủ dự án duyệt từng cái, để dev hết lỗi và SP5 có oracle.

**Architecture:** Mọi thao tác quản trị khoá dòng chiến dịch trong transaction rồi mới đọc trạng thái và item. Mua khoá cùng dòng đó ở chế độ chia sẻ, nên xếp hàng được với đối soát. Dùng lại `FlashSaleInventorySyncService.lockCampaignStatus` và `FlashSaleCampaignRepository.findByIdInTx` đã có.

**Tech Stack:** NestJS 11, Prisma 7, jest; test tích hợp của repo (`test/integration`) trên Postgres, Redis, RabbitMQ tạm.

**Spec:** [`docs/superpowers/specs/2026-12-26-sp5-flash-sale-design.md`](../specs/2026-12-26-sp5-flash-sale-design.md) (§5, §6 lát 0, §9).

## Global Constraints

- Repo Nest: `/home/ddevtk/code/flash-sale`, mốc `3ed244e`. Làm trong bản clone riêng; **không ghi gì vào repo thật cho tới khi chủ dự án duyệt commit đó**.
- Commit Nest: tác giả `duongbui234`, Conventional Commits, nội dung tiếng Việt, không trailer. Tên biến và hàm tiếng Anh, comment tiếng Việt (AGENTS.md của repo Nest).
- Không đổi schema, không đổi hai file `.lua`, không thêm gói, không thêm biến env.
- Mã lỗi và status hiện có giữ nguyên. Lỗi mới duy nhất: mua mà chiến dịch vừa đóng ⇒ 400 `FLASH_SALE_CAMPAIGN_NOT_ACTIVE` (trước đây 201).
- Thứ tự khoá của mọi luồng: chiến dịch → item → kho.
- Test tích hợp chỉ chạy trên hạ tầng tạm, không nạp `.env` của dev. Deploy là việc của chủ dự án.
- **Jest đơn vị của Nest cũng nối Redis thật** (`flash_purchase.spec.ts`, `order-auto-complete.service.spec.ts`, mặc định `localhost:6379` là Redis dev). Luôn đặt `REDIS_HOST`, `REDIS_PORT` sang Redis tạm, và không chạy hai lượt cùng lúc trên một Redis.

## Review Focus

1. **Admin bấm "Huỷ" hai lần:** trả kho một lần, lượt hai 400 → Task 2 `hai lượt huỷ cùng lúc`.
2. **Khách mua đúng giây kết thúc:** hoặc có đơn và suất đó được tính là đã bán, hoặc bị từ chối và không mất gì → Task 1 `mua dồn dập lúc đối soát`.
3. **Mua hỏng sau khi chiến dịch đã dọn:** không để lại khoá Redis nào → Task 1 `không tạo khoá mồ côi`.
4. **Huỷ đúng lúc nạp sẵn chạy:** chiến dịch đã huỷ không bao giờ mở bán → Task 3.
5. **Đơn cũ không có `group_id`:** không bị ảnh hưởng → Task 4 không sửa dữ liệu cũ; mọi chỗ đọc đã chấp nhận NULL.

---

## Commit 1 — kho flash sale

### Task 1: Mua khoá chiến dịch

**Files:**
- Modify: `backend/src/modules/flash-sale/order/flash-sale-order.service.ts`
- Test: `flash-sale-order.service.spec.ts`, `backend/test/integration/flash-sale-races.int-spec.ts` (mới)

**Interfaces:**
- Consumes: `lockCampaignStatus(tx, campaignId, 'share'): Promise<FlashSaleCampaignStatus | null>`.

- [x] **Step 1: Test hỏng.** Unit: khoá là câu đầu của transaction; status khác `ACTIVE` ⇒ `CampaignNotActiveException`, không tạo đơn; `null` ⇒ `CampaignNotFoundException`; hỏng mà khoá cấu hình không còn ⇒ không gọi `executeFlashCompensate`; còn ⇒ gọi. Tích hợp: `mua dồn dập lúc đối soát` (nhiều vòng, 30 người mua và một lượt `reconcile` cùng lúc): không số nào âm, tổng ba số không đổi, `flashSaleSold` = `soldCount` = số đơn thật; `không tạo khoá mồ côi` (không còn khoá `flash:*` nào của chiến dịch).
- [x] **Step 2:** Chạy, thấy đỏ đúng lý do.
- [x] **Step 3:** `createOrderInTx` khoá và kiểm trước mọi câu khác. Nhánh lỗi: chỉ hoàn Redis khi khoá `flash:campaign:{id}` còn; lỗi "chiến dịch đã đóng" ném nguyên (400), lỗi khác vẫn 500 `FLASH_SALE_ORDER_DB_FAIL`.
- [x] **Step 4:** Xanh.

### Task 2: Năm thao tác quản trị khoá chiến dịch

**Files:**
- Modify: `backend/src/modules/flash-sale/campaign/flash-sale-campaign.service.ts`
- Test: `flash-sale-campaign.service.spec.ts`, `flash-sale-races.int-spec.ts`

**Interfaces:**
- Produces: `private lockCampaign(tx, campaignId): Promise<CampaignWithItems>` — `FOR UPDATE`, không có thì `CampaignNotFoundException`, trả bản đọc **sau** khi khoá.

- [x] **Step 1: Test hỏng.** Tích hợp: `hai lượt huỷ cùng lúc` (một thành công, một 400, kho trả một lần); `huỷ cùng lúc với thêm item`, `huỷ cùng lúc với xoá item` (sau đó `flashSaleReserved = 0`, ngân sách bằng ban đầu); `hai admin lấy cùng ngân sách` (một thành công, một `FLASH_SALE_STOCK_INSUFFICIENT`); `hai lượt lên lịch cùng lúc` (một thành công). Unit cũ sửa theo chỗ đọc mới, giữ nguyên mọi khẳng định về mã lỗi.
- [x] **Step 2:** Đỏ.
- [x] **Step 3:** `update`, `addItems`, `removeItem`, `schedule`, `cancel` gọi `lockCampaign` ở đầu transaction, kiểm theo đúng thứ tự lỗi cũ. `addItems` trừ bằng `updateMany` có điều kiện `flashSaleStock >= allocatedStock`; 0 dòng ⇒ đọc lại số còn rồi ném `FlashSaleStockInsufficientException`. `schedule` vẫn xếp job trước khi đổi trạng thái, trong lúc giữ khoá. Audit ghi sau COMMIT.
- [x] **Step 4:** Xanh.

### Task 3: Bộ xử lý không đè lên chiến dịch đã huỷ

**Files:**
- Modify: `backend/src/modules/flash-sale/workers/flash-sale.processor.ts`, `workers/flash-sale-reconcile.service.ts`
- Test: `workers/flash-sale.processor.spec.ts` (mới), `flash-sale-reconcile.service.spec.ts`, `flash-sale-races.int-spec.ts`

- [x] **Step 1: Test hỏng.** Nạp sẵn, mở bán: trạng thái đổi giữa lúc đọc và lúc ghi ⇒ `{ skipped: true }`, không outbox, không hẹn phát vé. Đối soát gặp `CANCELLED` ⇒ không ghi kho, không đổi trạng thái, không outbox. Tích hợp: `huỷ xong mà job kết thúc vẫn chạy` (kho không đổi).
- [x] **Step 2:** Đỏ.
- [x] **Step 3:** Hai bước ghi trạng thái dùng `updateMany` kèm trạng thái cũ. `handleEnd` bỏ qua mọi trạng thái cuối (`isFlashSaleCampaignTerminal`); `reconcile` kiểm lại sau khi khoá.
- [x] **Step 4:** Xanh. Commit: `fix(flash-sale): khoá chiến dịch khi mua, quản trị và đối soát để kho không lệch`.

### Task 3b: Sửa theo bản đọc độc lập (gộp vào commit 1)

- [x] `schedule` gỡ job cũ trùng id trước khi xếp: transaction hết giờ trong lúc Redis đứng để lại job cho chiến dịch vẫn `DRAFT`.
- [x] `reconcile` dừng ở `DRAFT` như ở `CANCELLED`: item chỉ sửa được khi `DRAFT`, nên từ `SCHEDULED` danh sách đọc ngoài khoá vẫn đúng.
- [x] Nạp sẵn soát lỗi từng lệnh trong kết quả `pipeline.exec()`: ioredis không reject.
- [x] `lockCampaign` không khoá khi chiến dịch đã rời `DRAFT`/`SCHEDULED`; dọn Redis xoá khoá cấu hình trước khi quét.
- [x] Mỗi mục một test đỏ trước. Ca đua dựa vào `sleep` đổi sang chờ đúng điều kiện.

## Commit 2 — đơn trả tiền được

### Task 4: `group_id` cho đơn flash sale

**Files:**
- Modify: `flash-sale-order.service.ts`
- Test: `flash-sale-order.service.spec.ts`, `flash-sale-races.int-spec.ts`

- [x] **Step 1: Test hỏng.** Unit: `order.create` nhận `groupId` là UUID, hai đơn hai nhóm. Tích hợp: `đơn flash sale trả tiền được` (`PaymentService.createPayment` với `groupId` của đơn, cổng MOCK).
- [x] **Step 2–4:** Đỏ, thêm `groupId: randomUUID()`, xanh. Commit: `fix(flash-sale): đơn flash sale có group_id để thanh toán được`.

## Commit 3 — cờ tắt worker

### Task 5: `flash-sale`, `flash-sale-metrics` trong `NEST_WORKERS_OFF`

**Files:**
- Modify: `backend/src/common/workers-off.ts`, `backend/src/modules/flash-sale/flash-sale.module.ts`, `flash-sale-metrics.scheduler.ts`
- Test: `workers-off.spec.ts`, `workers-off.wiring.spec.ts`

- [x] **Step 1: Test hỏng.** Danh sách đủ 16 tên; cờ `flash-sale` ⇒ module không có `FlashSaleProcessor` nhưng vẫn có service và route; cờ `flash-sale-metrics` ⇒ nhịp trả về ngay, không chạm Redis.
- [x] **Step 2–4:** Đỏ, sửa, xanh. Commit: `feat(flash-sale): cờ tắt bộ xử lý chiến dịch và phần đo đạc`.

---

### Task 6: Kiểm toàn bộ và đưa chủ dự án duyệt

- [x] `jest`, `tsc --noEmit`, `eslint` (không `--fix`) trên bản clone ở **từng** commit; test tích hợp flash sale ở commit cuối.
- [x] Ba file patch và diff gọn cho chủ dự án. Commit nào được duyệt thì áp vào repo thật rồi push, chờ CI xanh.
- [x] Ghi SHA cuối vào spec §5 làm oracle của SP5: `b3212fc`.
- [x] Soạn `docs/runbook-sp5-lat0.md` cho lượt deploy.
