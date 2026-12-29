# SP6 lát 0 — Đợt Nest cho thông báo và email Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Hai commit Nest mở đường cho lát 2: hai cột mới của bảng email, và cờ tắt consumer thông báo. Commit thứ hai là oracle của SP6.

**Architecture:** Chỉ thêm, không đổi hành vi. Migration thêm hai cột nullable mà Nest không đọc. Cờ `notification-dispatch` loại `NotificationDispatchConsumer` khỏi `NotificationModule` lúc nạp, đúng cách các consumer trước đã làm. Sau đó repo Go sinh lại `db/schema.sql`.

**Tech Stack:** NestJS 11, Prisma 7, jest; Go repo: `make schema`, sqlc 1.31.1.

**Spec:** [`docs/superpowers/specs/2026-12-30-sp6-tat-nest-design.md`](../specs/2026-12-30-sp6-tat-nest-design.md) (§5, §6 lát 0, §7.3, §9 mục 1).

## Global Constraints

- Repo Nest: `/home/ddevtk/code/flash-sale`, mốc `b3212fc`. Làm trong bản clone riêng ở scratchpad; **không ghi gì vào repo thật cho tới khi chủ dự án duyệt commit đó**. Repo thật đang có thay đổi chưa commit của chủ dự án (`docker-compose.yml`, `prometheus.yml`, `opencode.json`, hai file pdf): không đụng, không commit kèm.
- Commit Nest: tác giả `duongbui234`, Conventional Commits, nội dung tiếng Việt, không trailer. Tên biến và hàm tiếng Anh, comment tiếng Việt.
- Migration chỉ có `ADD COLUMN` nullable, không default, không index: `html text`, `next_attempt_at timestamp(3)`.
- Node v24.15.0 (`export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH`), pnpm 11.1.2.
- Test chỉ chạy trên hạ tầng tạm, không nạp `.env` của dev, không chạy hai lượt cùng lúc trên một Redis. **Jest đơn vị của Nest cũng nối Redis thật** (mặc định `localhost:6379` là Redis dev): luôn đặt `REDIS_HOST`, `REDIS_PORT`.
- Deploy lên dev là việc của chủ dự án.

## Review Focus

1. **Nest mới chạy trước khi migration chạy:** `markSent` và `markFailed` trả về cả dòng nên đọc cột chưa có ⇒ mọi email hỏng. Runbook chạy migration trước khi thay `dist`, và có câu kiểm cột → Task 1 bước 2 (thấy lỗi thật), Task 4 bước 3.
2. **Lùi về `dist` cũ sau khi đã migration:** bản cũ phải chạy như trước → Task 1 bước 5.
3. **Bật cờ thì chỉ mất consumer:** 6 route, socket và worker email còn nguyên, app vẫn khởi động → Task 2 bước 1 và bước 5.
4. **Gõ sai tên cờ** (`notification-dispatcher`, `notifications-dispatch`): app từ chối khởi động, không lặng lẽ chạy tiếp consumer → Task 2 bước 1.
5. **Bật cờ trên dev quá sớm:** không ai ăn hàng đợi, thông báo ngừng hẳn cho tới lát 2 → Task 4 bước 3 (runbook ghi giữ nguyên 16 tên, có câu kiểm số consumer).

---

### Task 1: Hai cột cho `email_delivery_logs` (commit Nest 1)

**Files:**
- Create: `backend/prisma/migrations/<yyyymmddhhmmss>_sp6_email_queue_columns/migration.sql`
- Modify: `backend/prisma/models/platform/notification.prisma` (model `EmailDeliveryLog`)
- Test: `backend/test/integration/email-delivery-log.int-spec.ts` (mới)

**Interfaces:**
- Produces: `EmailDeliveryLog.html: String?` (`@db.Text`), `EmailDeliveryLog.nextAttemptAt: DateTime?` (`@map("next_attempt_at")`). Go đọc cột `html`, `next_attempt_at` ở lát 2.

- [x] **Step 1: Dựng chỗ làm và viết test hỏng**

Clone repo thật vào scratchpad, `git checkout b3212fc`, `pnpm install --frozen-lockfile --offline`, `pnpm build:shared`. Dựng Postgres 16.15, Redis 7, RabbitMQ 3 tạm trên cổng không trùng máy (`docker ps`); DB phải tên `flash_sale_test`.

Thêm hai trường vào model, kèm comment `// SP6: hàng đợi email của backend Go; Nest không đọc hai cột này`, rồi `prisma generate`. Chưa viết migration. Test chỉ dựng `PrismaService` và `EmailDeliveryLogService`, không dựng `AppModule`:

```ts
it('dòng do Nest tạo để trống hai cột của Go, kể cả sau khi gửi xong hay hỏng', async () => {
    const sent = await service.createQueued({ toEmail: 'a@example.test', subject: 's' });
    const failed = await service.createQueued({ toEmail: 'b@example.test', subject: 's' });
    await service.markSent(sent, 'provider-1');
    await service.markFailed(failed, 'boom', false);
    const rows = await prisma.emailDeliveryLog.findMany({ where: { id: { in: [sent, failed] } } });
    expect(rows.map((r) => r.status).sort()).toEqual(['FAILED', 'SENT']);
    for (const row of rows) expect(row).toMatchObject({ html: null, nextAttemptAt: null, attempts: 1 });
});

it('hai cột nullable, không default, đúng kiểu', async () => {
    const cols = await prisma.$queryRaw`
        SELECT column_name, data_type, datetime_precision, is_nullable, column_default
        FROM information_schema.columns
        WHERE table_schema = 'platform' AND table_name = 'email_delivery_logs'
          AND column_name IN ('html', 'next_attempt_at') ORDER BY column_name`;
    expect(cols).toEqual([
        { column_name: 'html', data_type: 'text', datetime_precision: null, is_nullable: 'YES', column_default: null },
        { column_name: 'next_attempt_at', data_type: 'timestamp without time zone', datetime_precision: 3, is_nullable: 'YES', column_default: null },
    ]);
});
```

- [x] **Step 2: Chạy, thấy đỏ đúng lý do**

Run: `TEST_DATABASE_URL=… REDIS_HOST=127.0.0.1 REDIS_PORT=… pnpm test:int -- email-delivery-log`
Expected: FAIL ở `markSent` vì cột không tồn tại (P2022). Đây chính là thứ dev sẽ gặp nếu thay `dist` trước migration; chép câu lỗi vào ghi chú cho runbook.

- [x] **Step 3: Viết migration**

```sql
-- SP6: hàng đợi email của backend Go (thay BullMQ). Nest không đọc hai cột này.
--   html            thân email chờ gửi, Go xoá khi đã gửi xong
--   next_attempt_at giờ thử gửi kế tiếp; NULL = không nằm trong hàng đợi của Go
ALTER TABLE "platform"."email_delivery_logs"
  ADD COLUMN "html" TEXT,
  ADD COLUMN "next_attempt_at" TIMESTAMP(3);
```

- [x] **Step 4: Chạy lại, xanh; schema và migration khớp nhau**

Run: lệnh ở bước 2 → PASS cả hai ca.
Run: `DIRECT_URL=<DB tạm> pnpm exec prisma migrate diff --from-config-datasource --to-schema prisma --script | grep -c email_delivery_logs` → `0`. (Lệnh vẫn in khác biệt của các bảng khác: phần SQL viết tay cũ, có từ trước.)

- [x] **Step 5: `dist` cũ chạy được trên schema mới**

Script Node tạm ở scratchpad, nạp `PrismaService` và `EmailDeliveryLogService` từ `/home/ddevtk/code/flash-sale/backend/dist` (bản `b3212fc`, chỉ đọc file) nối vào DB tạm: `createQueued`, `markSent`, `markFailed` không lỗi, hai cột vẫn NULL.

- [x] **Step 6: Commit trong clone**

`bash backend/scripts/migration/check-safe-migration.sh backend/prisma/migrations/<thư mục mới>` → `Migration safety check passed`. Rồi commit: `feat(notification): cột nội dung và giờ gửi lại cho hàng đợi email của backend go`.

---

### Task 2: Cờ `notification-dispatch` (commit Nest 2)

**Files:**
- Modify: `backend/src/common/workers-off.ts` (`WORKER_NAMES`), `backend/src/modules/notification/notification.module.ts`, `backend/.env.example` (danh sách tên hợp lệ)
- Test: `backend/src/common/workers-off.spec.ts`, `backend/src/common/workers-off.wiring.spec.ts`

**Interfaces:**
- Consumes: `isWorkerOff(name: WorkerName): boolean`; trong test: `withWorkersOff(value, run)`, `providersOf(module)`.
- Produces: tên cờ `notification-dispatch`, trùng tên consumer trong `platform.processed_events` và tên worker Go ở lát 2.

- [x] **Step 1: Viết test hỏng**

`workers-off.spec.ts`: ca đếm tên đổi thành `17 tên: … + 1 của SP6`, thêm `'notification-dispatch'`; thêm ca Joi:

```ts
it('nhận tên worker thông báo (SP6), vẫn chặn tên gần giống', () => {
    expect(schema.validate('notification-dispatch').error).toBeUndefined();
    for (const name of ['notification-dispatcher', 'notifications-dispatch', 'notification-email']) {
        expect(schema.validate(name).error?.message).toContain(name);
    }
});
```

`workers-off.wiring.spec.ts`, theo khuôn ca `flash-sale`: với `['', true]`, `['notification-dispatch', false]`, `['flash-sale', true]`:

```ts
expect(providersOf(NotificationModule).includes(NotificationDispatchConsumer)).toBe(present);
for (const kept of [NotificationGateway, NotificationService, EmailWorker, EmailDispatcher]) {
    expect(providersOf(NotificationModule)).toContain(kept);
}
expect(Reflect.getMetadata(MODULE_METADATA.CONTROLLERS, NotificationModule)).toHaveLength(2);
```

Sửa chú thích đầu file wiring cho đủ 17 worker.

- [x] **Step 2: Chạy, thấy đỏ**

Run: `REDIS_HOST=127.0.0.1 REDIS_PORT=<tạm> pnpm test -- workers-off`
Expected: FAIL ở ca đếm, ca Joi, ca wiring.

- [x] **Step 3: Cài**

Thêm tên vào `WORKER_NAMES` với comment `// SP6 — thông báo: cả hai consumer (orders.events và review.events) nằm chung một class.` Trong module: `...(isWorkerOff('notification-dispatch') ? [] : [NotificationDispatchConsumer])`. Không có cờ cho worker email (spec §5 mục 2).

- [x] **Step 4: Chạy lại, xanh**

Run: lệnh ở bước 2 → PASS.

- [x] **Step 5: App thật khởi động được khi bật cờ**

Trên RabbitMQ tạm còn trắng, chạy một spec dựng `AppModule` (`order.int-spec.ts`) hai lượt, giữa hai lượt đọc `rabbitmqctl -q list_queues name`:
- `NEST_WORKERS_OFF=notification-dispatch` → PASS, **không** có `notifications.dispatch.q` và `notifications.dispatch.review.q`;
- cờ rỗng → PASS, có đủ hai hàng đợi.

- [x] **Step 6: Commit trong clone**

`feat(notification): cờ tắt consumer thông báo cho backend go`. Thân commit ghi: mặc định không đổi; tắt cờ này chỉ bỏ consumer, còn route, WebSocket và worker email vẫn ở Nest.

---

### Task 3: Kiểm toàn bộ, đưa chủ dự án duyệt, áp vào repo thật

- [x] **Step 1: Kiểm từng commit trong clone.** `tsc --noEmit`, `eslint` (không `--fix`), `jest`, `pnpm --filter backend build`: 0 lỗi ở cả hai commit. Test tích hợp `email-delivery-log` và `order` ở commit cuối.
- [x] **Step 2: Bộ so của Go chạy được với bản mới.** `NEST=<clone> OUT=<scratchpad>/schema.sql ./scripts/schema-snapshot.sh`: diff với `db/schema.sql` chỉ gồm hai cột mới. Rồi `RUN_REPLAYDIFF=1 NEST_BACKEND=<clone>/backend go test ./cmd/api -count=1 -run 'TestReplaydiff_3a$' -v` → 0 diff.
- [x] **Step 3: Gửi chủ dự án hai diff, xin duyệt từng commit.** Kèm câu hỏi về hook, vì cần chủ dự án đồng ý rõ: `check-safe-migration.sh` quét cả migration cũ nên đang đỏ sẵn (exit 1 trên `b3212fc`), do đó chặn mọi commit có migration. Đề xuất: commit 1 dùng `--no-verify`, sau khi đã tự chạy tay ba thứ hook kiểm (migration mới, eslint, commitlint). Cách kia là sửa script để chỉ quét migration đang commit, tức thêm một commit Nest ngoài spec.
- [x] **Step 4: Áp vào repo thật.** Chỉ commit đã duyệt, chỉ các file của commit đó, trên `b3212fc`. `git status` sau đó phải còn nguyên năm thay đổi sẵn có của chủ dự án.
- [x] **Step 5: Push (duyệt chung với push repo Go ở Task 4).** Chờ CI Nest xanh.

---

### Task 4: Repo Go — schema, oracle, runbook

**Files:**
- Modify: `db/schema.sql` (sinh ra), `docs/superpowers/specs/2026-12-30-sp6-tat-nest-design.md` §5
- Create: `docs/runbook-sp6-lat0.md`

- [x] **Step 1: Sinh lại schema.** `make schema && make sqlc`. Expected: `db/schema.sql` thêm đúng hai cột; code sqlc không đổi (chưa query nào đọc bảng này).
- [x] **Step 2: Kiểm.** `make test`, `make lint`; rồi `set -a; . ./.env; set +a; make test-int`.
- [x] **Step 3: Viết runbook** theo khuôn `docs/runbook-sp5-lat0.md`, đánh dấu **GHI DEV** từng khối ghi. Thứ tự bắt buộc:
  1. Kiểm trước, chỉ đọc: `_prisma_migrations` có 24 dòng xong; repo Nest ở commit oracle; `NEST_WORKERS_OFF` đủ 16 tên; không có chiến dịch đang chờ hay đang mở.
  2. Giữ bản lùi: `cp -a backend/dist` sang `bin/nest-dist.b3212fc`.
  3. **Migration trước khi thay `dist`** (ghi câu lỗi chép ở Task 1): `prisma migrate status` báo đúng một migration chờ, rồi `prisma migrate deploy`; kiểm hai cột bằng SQL chỉ đọc.
  4. `pnpm build:shared && pnpm --filter backend build`, rồi bật lại bằng hàm `batnest` của `docs/runbook-sp5-lat2.md` mục 2.
  5. Kiểm sau, chỉ đọc: route thông báo trả 401 khi không có token; log không có `ERROR`; `notifications.dispatch.q` và `notifications.dispatch.review.q` mỗi cái còn **1 consumer**.
  - Ghi rõ: **không** thêm `notification-dispatch` vào `NEST_WORKERS_OFF` ở lát này, vì Go chưa có consumer.
  - Lùi: trả `dist` cũ rồi bật lại. Hai cột để nguyên, không viết migration xoá.
- [x] **Step 4: Ghi SHA commit Nest thứ hai** vào spec §5 làm oracle SP6.
- [x] **Step 5: Commit** (duyệt chung docs + kiểm tra + commit): `docs(sp6): lát 0, schema email và runbook`. Push **sau** repo Nest: cổng drift của CI Go đọc migration từ `master` của repo Nest, push trước thì đỏ.

**Xong lát 0 khi:** hai commit Nest trên `master`, CI hai repo xanh, chủ dự án đã deploy theo runbook và mục kiểm sau đạt.
