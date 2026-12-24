# SP4: Trading core — thiết kế (khung chung + chi tiết SP4a)

- **Ngày:** 2026-12-20. **Nhánh gốc:** master `2d49c5d`.
- **Spec gốc:** [`2026-09-12-flash-sale-go-migration-design.md`](2026-09-12-flash-sale-go-migration-design.md), §9 dòng SP4, §6.5 (nguy cơ #1–#4), §7.4, §7.7, §7.8. **Mẫu:** [spec SP3](2026-11-14-sp3-mutation-crud-design.md).
- **Oracle Nest:** repo `duongbui234/flash-sale`, commit **`475ac71`** (HEAD lúc viết spec, cũng là bản dev đang chạy). Đường dẫn Nest tính từ `backend/src/`.
- Spec này chỉ chứa quyết định đã chốt với chủ dự án trong buổi brainstorm ngày 2026-12-20 và những điều người viết tự điền (đánh dấu **[người viết]**). Không chứa giá trị bí mật nào.

## 0. Quy trình

SP4 chia hai nửa (QĐ4-1):

| Nửa | Nội dung | Trạng thái trong spec này |
|---|---|---|
| **SP4a** | Nền chạy ngầm không đụng tiền: outbox publisher, 2 cron dọn, 4 consumer, 3 cron của module đã có Go (§3–§8) | thiết kế chi tiết |
| **SP4b** | Trading: 35 route, `platform/jobs` (asynq), 2 queue BullMQ, consumer trả kho, 3 cron đơn/thanh toán (§9) | khung; addendum riêng trong file này trước plan của nó |

SP4 chạm tiền, ownership, idempotency, outbox, MQ ⇒ **quy trình đầy đủ** (spec quy trình nhanh, mục "Giữ nguyên quy trình cũ"): spec → plan (`writing-plans`) → làm → cổng → cắt từng worker/route một. Không dùng phiếu module một trang của 3c–3g.

**Luật dừng hỏi chủ dự án:** giữ 7 điểm của spec SP3 §0. Thêm điểm 8: commit vào repo Nest (`duongbui234/flash-sale`) ngoài commit cờ worker đã duyệt ở §7.1.

## 1. Mục tiêu, DoD

### 1.1 Mục tiêu SP4a

Đưa phần chạy ngầm không đụng tiền sang Go trước, để khi SP4b cắt route tiền thì khung publish/consume/cron bên dưới đã được thử ở chỗ không có tiền.

### 1.2 DoD SP4a (QĐ4-2)

SP4a **xong** khi cả 10 worker ở §2 qua cổng offline (§6.4) và CI xanh. Cắt trên dev **không** thuộc DoD của SP4a: làm sau, theo runbook §7, nhưng có ràng buộc thứ tự QĐ4-9.

### 1.3 Ngoài SP4a

- Consumer `notification-dispatch` (SP6), cron `flash-sale-metrics` (SP5), processor BullMQ `flash-sale` (SP5).
- Mọi thứ của trading (§9).
- Admin endpoint của search gọi `ensureNextMonthPartition` / backfill (route, không phải worker).
- **Bắt kịp Nest cho route đã cắt** (§10, R1): việc riêng, làm ngay sau spec này, không nằm trong SP4.

## 2. Sổ quyết định

| Mã | Quyết định | Nguồn |
|---|---|---|
| **QĐ4-1** | Chia SP4a (nền chạy ngầm) trước, SP4b (trading) sau | chủ dự án, 2026-12-20 |
| **QĐ4-2** | SP4a xong khi qua kiểm offline + CI; cắt dev làm sau | chủ dự án, 2026-12-20 |
| **QĐ4-3** | Phạm vi SP4a: 10 worker ở bảng dưới | chủ dự án, 2026-12-20 |
| **QĐ4-4** | Oracle Nest = `475ac71` (dev chạy HEAD), thay `e250ac0` của SP3 | chủ dự án, 2026-12-20 |
| **QĐ4-5** | Thêm cờ tắt từng worker vào Nest (`NEST_WORKERS_OFF`, mặc định rỗng), commit vào repo flash-sale | chủ dự án, 2026-12-20 |
| **QĐ4-6** | Kiểm kết hợp: replay mức handler với bộ ghi lệnh gửi ra (logic) + bộ test RabbitMQ thật nhỏ (giao nhận) | chủ dự án, 2026-12-20 |
| **QĐ4-7** | Khung Go tự viết mỏng trên `amqp091-go` + `robfig/cron/v3`; không Watermill, không gocron | chủ dự án, 2026-12-20 |
| **QĐ4-8** | Outbox publisher publish cả lô có confirm rồi đánh dấu bằng **một** `UPDATE … WHERE id = ANY($1)` (Rổ 1); ghi đúng cửa sổ phát lại (§4.1) | chủ dự án, 2026-12-20 |
| **QĐ4-9** | 9 worker (trừ `file-gc`) phải chạy bằng Go trên dev **trước** khi cắt route tiền đầu tiên của SP4b. `file-gc` không chặn SP4b | chủ dự án, 2026-12-20 |
| **QĐ4-10** | NB-015 (cron partition) **port nguyên**, sửa sau cutover như đã ghi trong `nest-bugs.md` | quyết định có sẵn (spec SP1 §13.1, S49) |

**10 worker** (tên dùng chung cho cờ hai bên, QĐ4-3):

| Tên worker | Loại | Nest | Module Go | Khoá chống chạy đôi (giữ nguyên Nest) |
|---|---|---|---|---|
| `outbox-publisher` | cron mỗi giây | `outbox/outbox-publisher.service.ts` | `platform/outbox` | `FOR UPDATE SKIP LOCKED` (chạy đôi an toàn) |
| `outbox-cleanup` | cron mỗi giờ | `outbox/outbox-cleanup.service.ts` | `platform/outbox` | `pg_try_advisory_xact_lock(hashtext('outbox-cleanup-cron'))` |
| `idempotency-cleanup` | cron mỗi giờ | `idempotency/idempotency-cleanup.service.ts` | `platform/idempotency` | `pg_try_advisory_xact_lock(hashtext('idempotency-cleanup-cron'))` |
| `review-aggregation` | consumer, 4 queue | `review/consumers/review-aggregation.consumer.ts` | `catalog/review` | `processed_events` |
| `product-view` | consumer, 9 queue | `product-view/consumers/product-view.consumer.ts` | `catalog/productview` | `processed_events` |
| `search-sync` | consumer, 1 queue | `search/consumers/search-sync.consumer.ts` | `search` | `processed_events` |
| `search-category-moved` | consumer, 1 queue | `search/consumers/search-category-moved.consumer.ts` | `search` | `processed_events` |
| `search-log-partition` | cron `0 1 1 * *` Asia/Ho_Chi_Minh | `search/services/search-log-partition.service.ts` | `search` | không khoá (Nest không khoá; `IF NOT EXISTS`) |
| `search-popular` | cron `0 2 * * *` Asia/Ho_Chi_Minh | `search/services/search-popular.service.ts` | `search` | không khoá (Nest không khoá; `SET` ghi đè) |
| `file-gc` | cron mỗi giờ | `core/storage/file-garbage-collector.service.ts` | `platform/storage` | Redis `SET cron:file-garbage-collector 1 EX 600 NX` |

## 3. Khung chạy ngầm bên Go (QĐ4-7)

Theo ADR-004, vốn đã dành chỗ `platform/{mq,inbox}` (`db/ownership.yaml`, dòng ghi chú platform/inbox).

### 3.1 `platform/mq`

- Giữ `Conn` hiện có (cờ `connected` cho `/health/ready`). Gỡ comment "KHÔNG publisher, KHÔNG consumer… thuộc SP4".
- **Publisher** trên một channel riêng ở chế độ confirm. Khi `connected == false` ⇒ trả lỗi **ngay**, không xếp hàng chờ nối lại. Khớp lý do Nest kiểm `amqp.connected` trước khi publish (`outbox-publisher.service.ts:208`): publish bị đệm khi mất kết nối sẽ treo transaction đang giữ khoá dòng.
- **Topology**: bảng exchange/DLX/DLQ chép nguyên `messaging/topology.ts` (kể cả exchange/DLX của review, product, inventory, flash_sale, search, product-view, orders) thành một bảng Go literal; khai báo lúc worker đầu tiên khởi động, và khai lại trên channel mới sau khi nối lại (§12 mục 14). Queue của consumer do từng consumer khai (§3.2).
- Thuộc tính message khi publish: `messageId = id outbox`, `type = eventType`, `persistent`, `timestamp = giây Unix`, header `x-aggregate-type`, `x-aggregate-id`, `x-event-id` (`outbox-publisher.service.ts:230-240`). Trace context lấy từ `trace_context` của dòng outbox như Nest.

### 3.2 `platform/inbox`

Consumer base theo khuôn `messaging/consumers/base-consumer.ts` (Template Method):

1. Mở tx. `INSERT INTO platform.processed_events (event_id, consumer) … ON CONFLICT DO NOTHING RETURNING` — **không khai conflict target** (spec tổng §7.4). Annotation `:one`; `ErrNoRows` ⇒ đã xử lý ⇒ commit/ack, bỏ qua.
2. Gọi handler với `pgx.Tx` (spec tổng §7.5).
3. Handler lỗi (mọi lỗi: business, constraint, mạng) ⇒ rollback, `Nack(requeue=false)` ⇒ message sang DLX. Không thử lại (khớp `base-consumer.ts:113-121`).
4. Thành công ⇒ commit, rồi ack.

- Giá trị cột `consumer` trong `processed_events` phải là **đúng** `consumerName` của Nest: `review.aggregation`, `product-view`, `search-sync-product`, `search-category-moved`. Khác chuỗi ⇒ hai backend không khử trùng được cho nhau trong quãng chạy chồng (§7.3).
- `event_id` = header `x-event-id` nếu là chuỗi, không thì `properties.messageId` (`base-consumer.ts:75-80`). Không có cả hai ⇒ log warning và **xử lý luôn, không khử trùng** (`base-consumer.ts:82-86`), port nguyên.
- Mỗi consumer khai queue với **đúng** tham số `queueOptions` của Nest (`durable`, `deadLetterExchange`, và mọi argument khác); sai một tham số là RabbitMQ báo `PRECONDITION_FAILED` cho bên khai sau.
- Prefetch **10** mỗi channel, khớp `messaging.module.ts:46`.
- Bảng `platform.processed_events`: owner `platform/inbox` (đã có trong `db/ownership.yaml`). Câu SQL ở `db/query/platform/inbox.sql` (sqlc).

### 3.3 `platform/cron`

- `robfig/cron/v3` với `cron.WithSeconds()`; mỗi job có `*time.Location` riêng (hai cron search chạy theo `Asia/Ho_Chi_Minh`, các cron còn lại theo nhịp tương đối nên múi giờ không đổi kết quả).
- Hai helper khoá dùng chung:
  - `KhoaAdvisoryTx(ctx, tx, ten)`: `SELECT pg_try_advisory_xact_lock(hashtext($1))` — hash **phía server**, đúng chuỗi literal của Nest (nguy cơ #1 spec tổng §6.5). Tự hash bằng Go là sai.
  - `KhoaRedis(ctx, key, ttl)`: `SET key 1 EX ttl NX`.
- Mỗi nhịp bỏ qua nếu nhịp trước của cùng job chưa xong **[người viết: khớp hành vi `@Cron` của Nest không chạy chồng? người làm kiểm bằng Nest thật; nếu Nest cho chồng thì Go cũng cho]**.

### 3.4 Chạy ở đâu, bật tắt

- Cùng binary `cmd/api` (D7). Wiring mới ở `cmd/api/wire_workers.go`.
- Biến env `GO_WORKERS_ON`: danh sách tên worker cách nhau dấu phẩy, mặc định rỗng (không worker nào chạy). Tên lạ ⇒ **không khởi động** (fail-fast). Bên Nest là `NEST_WORKERS_OFF` (§7.1). Hai tên biến khác nhau nên dùng chung một file `.env` không giẫm nhau.
- Kết nối MQ cho publisher/consumer chỉ mở khi có ít nhất một worker cần nó.

### 3.5 Tắt máy 3 pha

Theo `platform/lifecycle` hiện có (2s / 20s / 5s):

- **Pha 1:** dừng nhận nhịp cron mới (cờ `shouldStop` như `outbox-publisher.service.ts:102-117`), huỷ consumer (`basic.cancel`) để broker ngừng giao message.
- **Pha 2:** chờ việc đang chạy xong; mỗi worker là một nguồn trong `DrainTracker`: `consumer:<tên worker>` cho worker consumer, `cron:<tên worker>` cho cron và outbox publisher (nhịp mỗi giây của publisher là một cron: `cron:outbox-publisher`).
- **Pha 3:** đóng channel và `mq` (đã có hook `mq-close`).

## 4. Từng worker

Mọi worker **port nguyên** hành vi Nest `475ac71`. Không có sai khác cố ý nào cần đăng ký vào `docs/intentional-diffs.md`. Dưới đây chỉ ghi chỗ có quyết định hay bẫy.

### 4.1 `outbox-publisher` (QĐ4-8)

- Nhịp mỗi giây. Câu chọn giữ y nguyên (`outbox-publisher.service.ts:122-132`): `status = 'PENDING' AND (next_retry_at IS NULL OR next_retry_at <= NOW()) ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 100`, trong một transaction.
- **Bảng exchange theo `aggregateType`** lấy từ HEAD `AGGREGATE_EXCHANGE_MAP`, kể cả `SEARCH_SYNC` (mới sau `e250ac0`) và fallback về `orders.events`.
- Thử lại khi publish một event thất bại: `retry_count + 1`; nếu `>= max_retries` thì `FAILED`, ngược lại vẫn `PENDING`; `next_retry_at = NOW() + n² giây`; `last_error = 'AMQP publish returned false'` (nguyên chuỗi). Mỗi lần publish bọc 3 lần thử (200 ms → 2 s, jitter) trong breaker `rabbitmq-publish` (timeout 2 s, ngưỡng lỗi 30 %, volume 10), như `resilience.config.ts`, qua `platform/breaker`.
- **Rổ 1 (QĐ4-8):** publish lần lượt cả lô (mỗi event chờ confirm của broker), rồi đánh dấu mọi event thành công bằng **một** câu `UPDATE platform.outbox_events SET status='PUBLISHED', published_at=NOW() WHERE id = ANY($1)`; event thất bại cập nhật từng dòng như trên. Transaction vẫn giữ khoá dòng suốt lô, chỉ bớt 100 round-trip UPDATE.
- **Cửa sổ phát lại (ghi đúng, không phải "không phát trùng"):** nếu tiến trình chết sau khi publish và trước khi commit, mọi UPDATE của lô rollback và **cả lô (tối đa 100 event) được phát lại** ở nhịp sau, kể cả event đã tới broker. Cửa sổ này **giữ nguyên so với Nest**: các UPDATE của Nest cũng nằm chung một `$transaction` bao cả vòng lặp (`outbox-publisher.service.ts:120-185`). An toàn nhờ consumer khử trùng bằng `processed_events`.
- `published_at` dùng `NOW()` của Postgres, cố định trong một transaction ở cả hai bên ⇒ gộp UPDATE không đổi giá trị quan sát được.
- Không đưa publish ra ngoài cửa sổ giữ khoá: enum `OutboxStatus` chỉ có `PENDING`, `PUBLISHED`, `FAILED`; thêm trạng thái "đang gửi" cần migration Prisma (R2), ngoài phạm vi.

### 4.2 `outbox-cleanup`, `idempotency-cleanup`

- Mỗi giờ, trong transaction, khoá advisory như bảng §2; không lấy được khoá ⇒ bỏ qua nhịp.
- `DELETE FROM platform.outbox_events WHERE status = 'PUBLISHED' AND published_at < NOW() - 7 ngày` (`outbox-cleanup.service.ts:44-46`).
- `DELETE FROM platform.idempotency_keys WHERE expires_at < NOW()` (`idempotency-cleanup.service.ts:31-33`).

### 4.3 `review-aggregation`

- 4 queue trên exchange `review.events`, DLX `review.events.dlx`: `review.aggregation.{created,edited,removed,status}.q`.
- Mỗi handler: `SELECT id FROM catalog.products WHERE id = $1 FOR UPDATE` rồi cập nhật các cột rating, đúng `review/services/review-aggregation.service.ts` (`applyCreate`, `applyEdit`, `applyRemove`, `applyStatusChange`, `rebuild`), và ghi event `rating.aggregated` (aggregateType `Product`) vào outbox qua dispatcher như Nest (`review/dispatchers/review-event.dispatcher.ts:135`).
- Ghi `catalog.products` từ `catalog/review` đã được khai trong `db/ownership.yaml` (writers: `avg_rating, review_count, star_distribution, rating_updated_at, updated_at`).

### 4.4 `product-view` (phần nặng nhất)

- 9 queue (`product-view.*.q`) trên `product.events`, `inventory.events`, `review.events`, `flash_sale.events`, mỗi queue DLX theo exchange của nó (`product-view.consumer.ts:107-229`).
- Go mới có phía đọc (`catalog/productview` Reader). Thêm phía ghi:
  - **Rebuild**: chép **nguyên** câu của `product-view/helpers/product-view-sql.ts`, giữ **một** query cho cả rebuild một product lẫn backfill như spec tổng §7.7 (kèm `EXPLAIN` đường backfill).
  - `markDeleted`, `applyRatingUpdate`, `applyStockUpdate` (hai hàm sau có nhánh fallback về rebuild) đúng `product-view.service.ts`.
  - Sau mỗi rebuild/markDeleted, ghi event `product-view.updated` vào outbox **trong cùng tx dispatch** (`product-view.consumer.ts:94-102`).
  - Hai handler campaign (`activated`, `ended`) rebuild từng product của campaign như Nest.
- Bản Nest dùng `tx ?? this.prisma` (`product-view.service.ts:21,138`): bên Go biến thể "không tx" là hàm riêng, tên rõ (spec tổng §7.5 ③).

### 4.5 `search-sync`

- Queue `search.sync.product-view` trên `product-view.events` (routing key `product-view.updated`), DLX `product-view.events.dlx`.
- Đọc `catalog.product_view`; không có hoặc `deleted != 0` ⇒ xoá doc ES; ngược lại upsert. Cả hai qua breaker `es-bulk-index` như `search/services/search-sync.service.ts`.

### 4.6 `search-category-moved`

- Queue `search.sync.category-moved` trên `search.events`, DLX `search.events.dlx`.
- Mỗi message reindex **một lô** (`search-backfill.service.ts` `reindexCategoryBatch`); còn lô sau thì ghi event `category.moved` mới (aggregateType `SEARCH_SYNC`, payload `{categoryId, cursor}`) vào outbox trong cùng tx (`search-category-moved.consumer.ts:56-75`).
- Phía phát event là `PATCH /categories/{id}/move` của Nest HEAD. Route này đang chạy bằng Go trên dev và **chưa** phát event (§10, R1) ⇒ ràng buộc cắt ở §7.2.

### 4.7 `search-log-partition` (NB-015, QĐ4-10)

- Cron `0 1 1 * *`, múi giờ `Asia/Ho_Chi_Minh`. Port nguyên, **kể cả lỗi**: tháng đích tính theo UTC từ `new Date()` lúc chạy, chỉ tạo tháng kế tiếp; `CREATE TABLE IF NOT EXISTS "search"."search_log_YYYY_MM" PARTITION OF … FOR VALUES FROM … TO …`; rồi drop partition cũ hơn 90 ngày qua `pg_inherits`.
- Tên bảng đi qua `identQuote()` (spec tổng §7.6); **phép tính tháng có unit test riêng** (đường `DROP TABLE`, lệch một tháng là xoá dữ liệu còn hạn).
- Ghi đè hành vi Nest khi lỗi (nuốt hay ném) đúng như Nest.

### 4.8 `search-popular`

- Cron `0 2 * * *`, `Asia/Ho_Chi_Minh`. Câu aggregate top 20 trong 7 ngày (`result_count > 0`) rồi `SET <key> <json> EX <ttl>` đúng key, TTL và byte JSON của Nest (`search-popular.service.ts:42-60`). Key và dạng JSON phải khớp thứ mà `GET /search/popular` (đã ở Go) đọc.
- Lỗi ⇒ tăng metric `popularRefreshErrors{error_type}` và log như Nest.

### 4.9 `file-gc`

- Mỗi giờ, khoá Redis như bảng §2. Ba lượt quét, mỗi lượt tối đa 200 dòng (`BATCH_LIMIT`): `PENDING` quá 1 giờ, `FAILED` quá 24 giờ, `COMPLETED` không còn tham chiếu quá 24 giờ; xoá object MinIO rồi dòng `platform.file_objects`, đếm `minioFailures` như Nest.
- Owner `platform/storage` (ownership.yaml). Kiểm offline chỉ trên MinIO giả (`replaydiff/s3gia.go`). Xoá thật trên MinIO dev chờ chủ dự án (luật dừng 7).

## 5. Dữ liệu

- Không thêm bảng, không đổi DDL (R2). Câu SQL mới: `db/query/platform/{outbox_publish,inbox}.sql`, `db/query/catalog/productview_ghi.sql`, `db/query/catalog/review_aggregation.sql`, `db/query/search/{partition,popular}.sql`, `db/query/platform/storage_gc.sql` **[người viết: tên file là gợi ý]**. Câu cần nội suy identifier (partition) ở `store_dynamic.go` theo §7.1 điều 3.
- Mọi thời gian ghi từ Go dùng `clock.NowUTC()` hoặc `NOW()` phía Postgres đúng như câu Nest; không `time.Now()` trong code domain (nguy cơ #6).
- Cập nhật `db/ownership.yaml` nếu module Go mới ghi bảng chưa khai (người làm chạy `test/arch` để biết).

## 6. Kiểm chứng (QĐ4-6)

### 6.1 Replay mức handler

Mở rộng `test/shadow/replaydiff` và `scripts/probe/p-offline.mjs`:

- **Hai loại bước mới** bên cạnh request HTTP:
  - `message`: `{worker, queue, routingKey, payload, messageId, headers}` — đưa một message vào consumer.
  - `nhip`: `{worker}` — chạy một nhịp cron hoặc publisher.
- **Phía Nest:** `p-offline.mjs --module worker-<tên>` dựng consumer/service THẬT của Nest (bảng `MODULE` thêm mục), gọi thẳng method handler với một `ConsumeMessage` giả có `properties` và `headers` như broker giao, ghi kết quả trả về (`undefined` = ack, `Nack` = nack). Bước `nhip` gọi thẳng method `@Cron`.
- **Phía Go:** gọi handler qua `platform/inbox` (cùng đường code với broker thật, chỉ thay nguồn message) và job qua `platform/cron` (gọi hàm job trực tiếp).
- **Bộ ghi lệnh gửi ra (cả hai phía):**
  - AMQP: thay `AmqpConnection` (Nest) / Publisher (Go) bằng bộ ghi `{exchange, routingKey, body, properties}`; có công tắc "broker từ chối" và "đang mất kết nối".
  - ES: client giả ghi `{method, path, body}` và trả response cố định theo kịch bản.
  - MinIO: `s3gia` của lát 3d.2.
- **So sánh mỗi cặp:** dump mọi bảng + số dòng mọi bảng, Redis (`ChuanRedis`), nhật ký AMQP (bỏ `timestamp`, trace), nhật ký ES, thao tác MinIO, ack/nack.
- **Body AMQP và body ES so theo D12** (cấu trúc + lá tuyệt đối và đúng kiểu, không so byte thô): Nest đọc jsonb `payload` qua Prisma rồi `JSON.stringify` lại, nên khoảng trắng và thứ tự key phía Go có thể khác mà consumer không thấy khác. Lá số so như số JSON chính xác (không làm tròn). Ghi một dòng vào `docs/ignore-list.md` cho "thứ tự key và khoảng trắng của body AMQP/ES" **[người viết]**.
- **Cột do `NOW()` phía Postgres ghi** (`published_at`, `next_retry_at`, `processed_events.processed_at`, …) không tất định: chuẩn hoá thành "có/không và cùng thứ tự", mỗi cột một dòng trong `docs/ignore-list.md` kèm lý do. Cron có điều kiện theo `NOW()` (7 ngày, 24 giờ, 90 ngày) dùng seed tính **tương đối** theo giờ của database lúc dựng seed.
- Database thử có id tất định (QĐ3-3), Redis DB 15, đồng hồ ảo `Date` phía Nest / `Deps.Now` phía Go như SP3.

### 6.2 Biến thể (sinh bằng script, `scripts/probe/sinh-muc-sp4a.mjs`)

- **Consumer:** payload hợp lệ theo từng routing key; thiếu trường; sai kiểu; id không tồn tại; cùng `x-event-id` gửi hai lần (lần hai phải ack bỏ qua); chỉ có `messageId`; không có cả hai (xử lý không khử trùng); handler lỗi giữa chừng (ràng buộc DB) ⇒ nack, DB không đổi.
- **Publisher:** 0, 1, 100, 101 dòng `PENDING`; `next_retry_at` ở tương lai; `retry_count = max_retries − 1`; broker từ chối (đi nhánh retry/FAILED); đang mất kết nối; mọi `aggregateType` trong bảng exchange + một loại không có trong bảng (fallback).
- **Cron:** dữ liệu sát mốc (7 ngày ± 1 s, `expires_at` ± 1 s, 90 ngày ± 1 ngày, PENDING 1 giờ ± 1 s, …); khoá đang bị phiên khác giữ (advisory giữ trong một tx mở, Redis key có sẵn); đổi tháng tại những thời điểm giờ VN và UTC khác tháng (ví dụ 2027-01-01 01:00 giờ VN = 2026-12-31 18:00Z), đúng chỗ của NB-015.

### 6.3 Test với RabbitMQ thật

CI thêm service `rabbitmq:3-management-alpine` (cùng image `docker-compose.yml` của Nest) vào job integration.

1. **Topology khớp Nest:** chụp một lần từ Nest `475ac71` (khởi động app trên broker trắng rồi đọc management API `/api/queues`, `/api/exchanges`, `/api/bindings`) thành fixture trong `test/golden/`; Go khai trên broker trắng rồi so từng queue, exchange, binding và argument với fixture. Sau đó khai lại theo tham số fixture: không `PRECONDITION_FAILED`.
2. Handler lỗi ⇒ message vào đúng DLQ.
3. Gửi lại cùng event ⇒ `processed_events` chặn, handler không chạy lần hai.
4. Prefetch 10 có hiệu lực.
5. Broker tắt giữa nhịp publisher ⇒ publish trả lỗi ngay, transaction không treo, event ở lại `PENDING` với retry đúng luật.
6. Tắt máy khi đang xử lý một message ⇒ message xong và được ack trước khi đóng channel.

### 6.4 Cổng của mỗi worker

| Loại | Cổng replay | Thêm |
|---|---|---|
| Consumer, publisher | ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff | — |
| Cron | đủ mọi biến thể mốc ở §6.2, mỗi biến thể ≥ 5 cặp, 0 diff | `search-log-partition`: unit test phép tính tháng |

Chung cho SP4a: bộ test RabbitMQ thật §6.3 xanh **3 lần liên tiếp**; CI xanh (build, vet, gofmt, unit, integration, `test/arch`, drift sqlc).

## 7. Cắt trên dev

### 7.1 Commit cờ bên Nest (QĐ4-5)

Một commit vào `duongbui234/flash-sale` (thẳng nhánh chính, không PR, không `Co-Authored-By`), làm trong SP4a, là **việc cuối** của SP4a trước runbook **[người viết]**. Cần quyền đẩy vào repo Nest (kênh gắn khi tới bước này); không có quyền thì chuẩn bị patch để chủ dự án áp. Commit này không đổi oracle: với danh sách rỗng hành vi y hệt `475ac71`, replay vẫn dựng Nest từ `475ac71`.

- Biến `NEST_WORKERS_OFF`: danh sách tên worker (bảng §2) cách nhau dấu phẩy, mặc định rỗng. Kiểm bằng Joi trong `config/env.validation.ts`; tên lạ ⇒ app không khởi động.
- Consumer có tên trong danh sách bị **loại khỏi `providers` của module lúc nạp** ⇒ Golevelup không thấy handler, không subscribe queue.
- Cron và outbox publisher kiểm cờ ở đầu mỗi nhịp, có tên thì `return`.
- Thêm dòng vào `backend/.env.example`; mỗi worker một unit test cho nhánh bật/tắt. Danh sách rỗng ⇒ hành vi y như trước commit.
- **Đổi cờ nào cũng phải khởi động lại app Nest** (env đọc lúc boot; consumer còn bị loại lúc nạp module). Mỗi lần cắt, các route còn ở mode `nest` gián đoạn một nhịp khởi động. Chấp nhận được trên dev; runbook nói trước.

### 7.2 Thứ tự cắt (ít rủi ro trước)

1. `search-popular` → 2. `idempotency-cleanup` → 3. `outbox-cleanup` → 4. `search-log-partition` → 5. `review-aggregation` → 6. `product-view` → 7. `search-sync` → 8. `search-category-moved` → 9. `outbox-publisher` → 10. `file-gc`.

- `search-category-moved` chỉ cắt **sau** khi Go đã bắt kịp `PATCH /categories/{id}/move` (§10, R1).
- `file-gc` cắt cuối, chỉ khi chủ dự án cho xoá thật trên MinIO dev (luật dừng 7); không chặn SP4b (QĐ4-9).

### 7.3 Các bước cắt một worker

Runbook mới `docs/runbook-cat-sp4a.md` (giống `runbook-cat-3c-3g.md`), người có quyền trên dev làm; Claude không đụng dev.

1. **Kiểm trước:** binary Go trên dev ≥ commit đạt cổng của worker; env Go đủ (`MINIO_*` cho `file-gc`, kết nối RabbitMQ, ES); container Go cùng TZ với Nest.
2. **Bật Go trước:** thêm tên vào `GO_WORKERS_ON`, khởi động lại Go. Quãng chạy chồng an toàn: consumer khử trùng qua `processed_events` (cùng chuỗi `consumer`), cron dùng chung khoá, publisher chia dòng bằng `SKIP LOCKED`, hai cron search không khoá nhưng idempotent.
3. **Tắt Nest sau:** thêm tên vào `NEST_WORKERS_OFF`, khởi động lại Nest.
4. **Quan sát ít nhất một chu kỳ đầy đủ** của worker: độ dài queue, số message vào DLQ, số outbox `PENDING`/`FAILED`, log lỗi hai bên. `search-log-partition` chạy mỗi tháng một lần: dựa vào cổng offline, rồi kiểm `pg_inherits` vào ngày 1 kế tiếp.
5. **Rollback:** bỏ tên khỏi `NEST_WORKERS_OFF` (restart Nest), rồi bỏ khỏi `GO_WORKERS_ON` (restart Go).
6. **Ghi nhật ký:** một dòng trong `docs/cutover-log.md`, mục mới "Worker SP4a": ngày, worker, commit Go, chiều (`nest → go` hay ngược lại), số liệu quan sát.

## 8. Rủi ro SP4a

| # | Rủi ro | Xử lý |
|---|---|---|
| S1 | Lệch tham số queue ⇒ `PRECONDITION_FAILED` làm bên khởi động sau không consume được | fixture topology chụp từ Nest + test §6.3 mục 1 |
| S2 | Chuỗi `consumer` trong `processed_events` khác Nest ⇒ quãng chạy chồng xử lý đôi | §3.2; biến thể "gửi lại" chạy chéo: Nest xử lý trước, Go nhận lại phải bỏ qua |
| S3 | Tự hash khoá advisory bằng Go ⇒ hai cron cùng chạy | helper chỉ nhận chuỗi, hash phía server (§3.3) |
| S4 | Câu rebuild product_view lệch Nest ⇒ read model sai âm thầm, lan sang ES | chép nguyên câu, replay so dump `catalog.product_view` + nhật ký ES |
| S5 | Phép tính tháng partition lệch ⇒ `DROP TABLE` nhầm tháng còn hạn | unit test + biến thể đổi tháng §6.2 |
| S6 | Restart Nest mỗi lần cắt làm gián đoạn route còn ở Nest trên dev | chấp nhận trên dev; runbook báo trước (§7.1) |

## 9. SP4b — khung (addendum chi tiết viết sau)

- **Route (35):** cart 7, checkout 2, orders 8, payments 3, admin payments 3, webhook 4 (VNPay `ipn` + `return`, MoMo `ipn`, mock `ipn`), refund 4, admin refund 4.
- **Chạy ngầm của trading:** `platform/jobs` (asynq, D13) dựng ở đây cùng queue `reservation-expiry` (delay 15 phút) và mock payment confirm (chỉ non-prod); consumer `stock-reservation` (trả kho khi `order.cancelled`); cron `order-expiry` (mỗi phút, `SKIP LOCKED`), `payment-expiry` (mỗi phút, khoá riêng), `order-auto-complete` (mỗi giờ, Redis SETNX). Các worker này dùng lại khung §3; queue BullMQ cắt theo quy trình drain của spec tổng §6.6.
- **Saga:** `saga/order-saga.orchestrator.ts` chỉ ghi một dòng `SagaState` khi `OrderPlaced`, không có bước bù trừ. "Saga compensation test" trong DoD tổng (§9) thực chất là kiểm consumer trả kho cùng cron hết hạn đơn/thanh toán.
- **Nest drift cần theo:** `d9a4aae` (huỷ/hoàn tất đơn có hàng flash sale thì trả về kho flash sale, `order.service.ts`, `stock-reservation.consumer.ts`) thuộc oracle `475ac71` ⇒ SP4b port theo nó.
- **Lỗi Nest:** NB-047 (USER có `payment:read`), NB-048 (USER thiếu `order:update`) **port nguyên**, sửa sau cutover (NB-047 sửa đầu tiên). Chúng **không** phải cổng chặn trước SP4 (dòng runbook 3c–3g quanh 420 ghi sai điều này; sửa ở việc riêng). Route của hai NB nằm trong SP4b, thêm test như `nest-bugs.md` hẹn.
- **Rổ 3 đã đăng ký từ spec tổng:** voucher auto-claim sống sót rollback (§7.5 ①) tự được sửa trong checkout Go; khai vào `intentional-diffs.md` trước khi viết code SP4b.
- **DoD tổng giữ nguyên:** oversell test, VNPay signer khớp byte, parallel replay xanh; mỗi route qua cổng route ghi của SP3 §4.4 và cắt từng route một. Thứ tự lát, khảo sát và quyết định mở do addendum SP4b chốt.

## 10. Việc liên quan nằm ngoài SP4

- **R1 — Go lệch Nest HEAD trên dev (ưu tiên, làm ngay sau spec này theo chủ dự án):** 26 route đang ở mode `go` được port từ `e250ac0`, trong khi dev chạy `475ac71`. Đã chắc 2 route lệch:
  - `PATCH /categories/{id}/move`: Nest HEAD dựng lại `category_path` cho cả cây con và ghi event `search.category_moved` vào outbox (`category.service.ts:215`, commit `ab2a4b5`); Go không làm cả hai ⇒ mỗi lần move trên dev, đường dẫn danh mục của cây con và chỉ mục ES cũ đi mà không báo lỗi.
  - `GET /products`: Nest HEAD lọc gồm cả category con (`f238617`).
  - **Thứ tự:** R1 làm xong (merge master) **trước** khi bắt đầu code SP4a, theo chủ dự án ("bắt kịp sau" = ngay sau spec). R1 chạm cùng chỗ với SP4a (route move bắt đầu ghi outbox `SEARCH_SYNC`/`category.moved`, module search, `platform/outbox`, `db/ownership.yaml`), nên plan SP4a viết trên master đã có R1 và lấy payload event theo bản đó.
  - Bước đầu của việc này: đối chiếu 32 commit `e250ac0..475ac71` với 26 route đang chạy Go (và 54 route 3c–3g chưa cắt, vốn cũng port từ `e250ac0`) để ra danh sách lệch đầy đủ. Các commit đáng ngờ khác: `d6e4a86` (parse boolean query), `431da4e` (xoá cache).
  - **Đã xong (2026-12-20, commit master: phần a `058b0dd`, phần b `8950fdd`).** Đối chiếu đủ 32 commit ra 9 chỗ lệch, Go đã sửa cả 9:
    1. `19055f1` thân lỗi `buildErrorBody` (thêm `message`, `code`, `statusCode`, `errors`, `details`, `correlationId`) cho mọi route, guard và 404; mã lỗi riêng của voucher (`VOUCHER_*`) và idempotency (`IDEMPOTENCY_*`).
    2. `ab2a4b5` move category dựng lại `category_path` của cây con trong `catalog.product_view` và ghi outbox `SEARCH_SYNC`/`category.moved` (consumer thuộc SP4a).
    3. `f238617` `GET /products?categoryId` gồm category con.
    4. `d6e4a86` ToBoolean cho `isFlashSale`, `hasMedia`, `hasReply`.
    5. `4c6c34b` ngắt socket của phiên khi logout, thu hồi phiên và đẩy phiên cũ lúc login: PUBLISH `socket.io-request#<nsp>#` đúng định dạng `@socket.io/redis-adapter` 8.3.0 cho `/notifications` và `/flash-sale`, đã thử với pod socket.io 4.8.4 thật.
    6. Nâng `@nestjs/common` 11.2.10: ValidationPipe báo đủ mảng lỗi (ngân sách 1.000.000 đơn vị), thân vô hướng hay mảng qua kiểm vẫn 400 `Validation failed (object is expected)`, thân mảng đọc field trên `Array.prototype` (`values` là hàm).
    7. Nâng helmet 8.3: đổi thứ tự chỉ thị CSP.
    8. `7445e40` che email nằm trong chuỗi tự do của audit.
    9. Health 503 của terminus: `details` có `status`, `info`, `details` (ID-041 cho message lỗi ES).
    Không lệch: `431da4e` (Go không giữ cache L1 của flag, authz tĩnh), log/tracing, realtime, CI, frontend. Replaydiff 8 lát 3a–3g với dist Nest `475ac71`: 10525 cặp, 0 diff. Oracle của runbook 3c–3g đổi sang `475ac71`.
- Sửa dòng runbook 3c–3g về NB-047/NB-015 (§9).

## 11. Còn để người làm quyết

- Tên consumer tag, số channel (một channel publish, mỗi consumer một channel hay dùng chung) — miễn hành vi quan sát được khớp Nest.
- Tên file SQL, tên package con trong mỗi module.
- Cách dựng app Nest trên broker trắng để chụp fixture topology (§6.3 mục 1).
- Hành vi chạy chồng nhịp của `@Cron` (§3.3) — chép theo Nest sau khi đo trên Nest thật.

## 12. Ghi chú sau plan

Điều đổi so với các mục trên khi làm SP4a (plan `docs/superpowers/plans/2026-12-20-sp4a-nen-chay-ngam.md`, Task 1–15, 2026-12-20). Mục nào ở đây khác chữ phía trên thì mục ở đây đúng. Runbook cắt trên dev: `docs/runbook-cat-sp4a.md`.

1. **§4.7, §5 — DDL partition không nằm ở `store_dynamic.go`.** Luật arch `so-huu-dong` và `L6-sql` cấm DDL trong `store_dynamic.go`, và danh sách ngoại lệ của luật cố ý để trống. DDL của `search-log-partition` là hằng trong `internal/search/store.go`: một câu `set_config(…, true)` gán tên partition và hai mốc vào biến cục bộ của transaction (tham số bind), rồi khối `DO` dựng `CREATE TABLE IF NOT EXISTS … PARTITION OF … FOR VALUES FROM … TO …` và `DROP TABLE IF EXISTS` bằng `format('%I … %L')` phía Postgres. Tên vẫn được quote như `identQuote()`, kết quả DDL y như Nest (replay 80 cặp 0 diff). Hệ quả: câu chỉ hiện trong log Postgres khi `log_statement = all` (khối `DO` không thuộc lớp `ddl`), và phải chạy trong một transaction (PgBouncer `transaction` pooling được, `statement` pooling thì không).
2. **§5 — tên file SQL thật:** `db/query/platform/{outbox,inbox,idempotency,storage}.sql`, `db/query/catalog/{productview,review}.sql`, `db/query/search/search_partition.sql`; câu aggregate của popular dùng lại `db/query/search/search_popular.sql` của lát 1d.1. `db/ownership.yaml` không đổi.
3. **§3.3 — chồng nhịp cron:** `@nestjs/schedule` không chờ nhịp async nên Nest có thể chồng nhịp; Go dùng `cron.SkipIfStillRunning`. Mọi job chồng được đều có khoá, `SKIP LOCKED` hay idempotent, nên bỏ nhịp chồng chỉ giảm song song, không đổi dữ liệu.
4. **§3.2 bước 3 — thân rỗng hay không phải JSON:** golevelup 9.1.2 `JSON.parse` thân trước handler và lỗi đi `defaultSubscribeErrorBehavior = REQUEUE` ⇒ `Nack(requeue=true)`, không vào DLX, không dòng `processed_events`. Go port nguyên (kết quả ba trạng thái Ack/Nack/NackRequeue của `inbox.XuLy`); message độc quay vòng như Nest (NB-107). Thêm: handler nuốt lỗi SQL làm COMMIT thành ROLLBACK thì Prisma 7.10 không ném ⇒ Ack mà không ghi gì; Go port cho hai handler campaign của `product-view` (NB-109).
5. **§3.1 — thuộc tính message:** `ContentType` để trống như Golevelup/amqplib; không có trace context (Go chưa có OpenTelemetry, ID-040; `timestamp` và trace bỏ khỏi phép so, `docs/ignore-list.md`).
6. **§4.1 — biến env của breaker `rabbitmq-publish`:** Go đọc `RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS` và `RESILIENCE_RABBITMQ_PUBLISH_ERROR_THR_PCT` như Nest (`resilience.config.ts:38-44`; Joi `min(100)` mặc định 2000 và `min(1).max(100)` mặc định 30 của `env.validation.ts:84-85`, số lẻ được, sai thì không boot), qua `config.Config` vào `outbox.CauHinhBreaker` — cùng cách Task 11 port `RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS`. SP4a không thêm sai khác cố ý nào vào `docs/intentional-diffs.md` (trừ ID-042, điểm 17).
7. **§4.1 — việc theo sau trước khi cắt `outbox-publisher` trên dev:** NotifyBlocked fast-fail cho `mq.Publisher`. Khi broker chặn connection (memory/disk alarm), mỗi publish treo tới breaker timeout 2 s và để lại 2 goroutine và 1 channel id tới khi bỏ alarm; breaker không mở (5 lượt/10 s dưới volume 10); hết `channel_max` 2047 sau khoảng 68 phút alarm. Nest tương tự (lời hứa treo). Runbook mục 5.9 ghi cách theo dõi alarm khi cắt trước lúc việc này xong. **Đã xong** sau khi cắt (điểm 17).
8. **§4.3 — `rebuild()` của review aggregation không port:** chỉ route admin reconcile gọi nó, không có đường consumer; port cùng route admin.
9. **§4.5, §4.6 — client ES ghi:** `Index`/`Delete`/`Bulk` của worker search chép vòng thử lại của `@elastic/transport` **8.11.0** (bản Nest 475ac71 thật sự cài, không phải 8.4.1): không thử lại khi timeout, lỗi kết nối thử lại sau backoff 1–2 s rồi 2–4 s. Đường `/search` và suggest (lát 1d) chưa đổi: ID-018 cần đo lại dưới 8.11.0 / undici 6.29.1 (đã ghi trong dòng ID-018). Tắt máy Go có thể chờ khoảng 6 s cho vòng thử lại ES và khoảng 0,9 s ngủ không huỷ được của RetryService (runbook P5).
10. **§6.3 — CI:** image ghim `rabbitmq:3.13.7-management-alpine` thay cho tag trôi `3-management-alpine`. Bộ test (nó xoá sạch vhost `/`) chỉ chạy khi có `RABBITMQ_TEST_XOA_SACH=1` (thiếu ⇒ Skip; broker dev cũng ở `localhost`, nên loopback thôi không đủ) và `RABBITMQ_URL`, `RABBITMQ_MGMT_URL` trỏ loopback (không ⇒ Fatal); `scripts/probe/p-chup-topology.sh` cùng hai rào. Ca `connection.blocked` thật cần `rabbitmqctl`, chỉ chạy ở local.
11. **§7.1 — commit cờ Nest** là `b6ed003` (repo `duongbui234/flash-sale`, master, cha `475ac71`), subject `feat(workers): …` theo commitlint của repo đó. `@Cron` của `search-popular` chuyển sang method mới `refreshPopularTick()` để cờ không đổi hành vi `GET /search/popular` (route vẫn gọi `refreshPopular()` khi trượt cache). `NEST_WORKERS_OFF` đọc lúc import module, trước ConfigModule: chỉ có tác dụng khi đặt trong env của tiến trình hay `backend/.env`, không trong `backend/.env.<NODE_ENV>`.
12. **Lỗi Nest port nguyên, thêm khi làm SP4a:** NB-107 … NB-113 (`docs/nest-bugs.md`).
13. **Kết quả cổng (§6.4):** bảng ở mục 1 của `docs/runbook-cat-sp4a.md`; mọi dòng 0 diff, bộ test RabbitMQ thật xanh 3 lần liên tiếp ở local và xanh trên CI master `d2b4d16`.
14. **§3.1, §3.2 — khai lại topology sau khi nối lại** (sửa sau review cuối): Golevelup 9.1.2 chạy `setupInitChannel` (14 exchange, 6 DLQ, 6 binding DLQ) qua `channel.addSetup`, nên amqp-connection-manager chạy lại nó trên channel mới sau mỗi lần nối lại, trước setup của subscriber. Go khai `mq.KhaiTopology` (cùng bảng, cùng tham số) lúc boot, mỗi lần `mq.Publisher` mở channel confirm, và trước khi inbox đăng ký lại một consumer (trước `QueueBind`). Broker mất definitions thì publish không 404 mãi (event không trôi sang `FAILED`) và đăng ký lại không `NOT_FOUND`. Bộ test RabbitMQ thật có ca `TestTopology_MatDinhNghia_PhucHoi`.
15. **§12.7 — metric** (sửa sau review cuối): bộ `cb_*` (`cb_state`, `cb_calls_total`, `cb_state_transitions_total`) đăng ký một lần vào registry của obs (`routerDeps.MetricBreaker`, dựng ở `run()`) và dùng chung cho ba breaker của process: `es-search`, `rabbitmq-publish`, `es-bulk-index`, nhãn `name` như Nest. Như breaker `es-search` từ SP1, `cb_state{name=…} 0` có ngay khi breaker được dựng (Nest chỉ có chuỗi từ lần đổi trạng thái đầu). `search_sync_events_total{event_type,status}` (`search-sync.consumer.ts:99-101`) port cùng tên, help, nhãn và chỗ tăng (quanh lambda gọi `upsertProduct` trong tx dispatch: message trùng không tăng; payload null, `productId` sai kiểu và lỗi ES là `error`). `search_sync_dlq_size` không port: Nest khai báo mà không chỗ nào tăng.
16. **§4.4 — hạn tx của `applyRatingUpdate`/`applyStockUpdate`** (Task 10, ruling R-12): Go chạy hai việc này trong tx riêng có hạn `pg.HanTxTheoEnv` (production: chờ kết nối 2 s, tổng 5 s); Nest chạy chúng trên client Prisma toàn cục, không có hạn tx, chỉ có chờ kết nối của pool (`connectionTimeoutMillis` 10 s). Khác nhau chỉ khi DB chịu tải (chờ kết nối quá 2 s hay việc quá 5 s: Go lỗi ⇒ Nack, Nest vẫn chờ). Đây là hệ quả của R-12 (mọi hàm worker mở tx đều nhận `pg.HanTx`), không ghi vào `docs/intentional-diffs.md` (SP4a không thêm sai khác cố ý nào, trừ ID-042, điểm 17).
17. **§4.1 — broker chặn connection: fail nhanh rồi bỏ qua nhịp (2026-12-24, sau khi đã cắt `outbox-publisher` trên dev theo cách theo dõi alarm của runbook 5.9):** `mq.Conn` nghe `connection.blocked`/`connection.unblocked` (`NotifyBlocked`, đăng ký lại mỗi lần nối lại; connection mới coi là chưa bị chặn tới khi chính nó báo). Khi bị chặn, `mq.Publisher.Publish` trả lỗi bọc `mq.ErrBiChan` ngay, không mở channel, không goroutine; lượt đang chờ lúc tin chặn tới cũng trả ngay (chỉ lượt đó để lại ≤ 2 goroutine tới khi bỏ chặn) — `b9f97e0`. Outbox publisher **bỏ qua nhịp** khi bị chặn (chủ dự án chọn "Bỏ qua nhịp", `8b1c7b5`): đầu nhịp, connection sống mà bị chặn ⇒ không mở tx, không chọn/khoá event, không publish, không gọi breaker; event ở nguyên `PENDING`, `retry_count` không đổi, tự đi tiếp khi bỏ chặn; warn một lần mỗi đợt, info khi chạy lại. Bị chặn giữa lô ⇒ lô dừng ở event gặp chặn: event trước đó ghi như thường, event gặp chặn và các event sau ở nguyên; lượt đang chờ lúc bị chặn là một failure của breaker (như lượt hết giờ của Nest), mọi nhịp bỏ qua không chạm breaker. Mất kết nối vẫn đi nhánh hỏng như Nest. Nest: lô nhỏ đi nhánh hỏng sau 2 s mỗi event (tới `FAILED` khi alarm dài, `outcome="timeout"` trên breaker), lô lớn rollback ở tx 30 s. Khác biệt ghi ở **ID-042** trong `docs/intentional-diffs.md`. Đường treo (mạng ngừng chuyển byte, không có `connection.blocked`) không đổi. Dev chỉ có hành vi này khi Go api chạy binary từ `8b1c7b5` trở về sau (runbook P1b). Cổng replay `outbox-publisher` chạy lại sau `8b1c7b5`: 104 cặp 0 diff.
