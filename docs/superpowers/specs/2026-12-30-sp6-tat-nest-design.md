# SP6 — Thông báo, realtime, phần còn lại, rồi tắt Nest

- **Ngày:** 2026-12-30
- **Spec cha:** `docs/superpowers/specs/2026-09-12-flash-sale-go-migration-design.md` (§9, SP6).
- **Trạng thái:** đã duyệt 2026-12-30 (chủ dự án: "Duyệt, giữ báo shop lúc đặt đơn"). Plan viết theo từng lát (§6), plan đầu tiên là đợt Nest.
- **Khảo sát làm nền:** Nest `b3212fc` (thông báo, realtime, tìm kiếm, mọi việc lúc khởi động); frontend phần thông báo và socket; `@socket.io/redis-adapter` 8.3.0; đọc dev ở chế độ chỉ đọc ngày 2026-12-30. Đường dẫn Nest tính từ `backend/src/`.

## 0. Bối cảnh

Sau SP5, Go phục vụ 126/143 route. Nest còn giữ:

| Phần | Gồm |
|---|---|
| 17 route | 6 route Go đã có code (`/health`, `/health/live`, `/health/ready`, `/metrics`, `/shops/me`, `/vouchers/my`); 6 route thông báo; 5 route quản trị tìm kiếm và product-view |
| Consumer thông báo | hai hàng đợi `notifications.dispatch.q` và `notifications.dispatch.review.q` |
| Gửi email | hàng đợi BullMQ `notifications.email` |
| Máy chủ Socket.IO | hai namespace `/flash-sale` và `/notifications` |
| Ba việc lúc khởi động | đồng bộ quyền vào DB, gieo 5 cờ tính năng mặc định, tạo index Elasticsearch nếu chưa có |
| Trang Swagger | `/api/docs`, `/api/docs-json` |

Mọi cron và consumer khác đã sang Go. Hai bộ xử lý BullMQ `reservation-expiry` và `mock-payment-confirm` còn chạy ở Nest nhưng không còn ai đưa việc vào.

**Dev hiện tại:** 5 thông báo, 5 email đều hỏng vì mailpit đã tắt, mọi hàng đợi RabbitMQ và DLQ đều rỗng.

### Phát hiện quan trọng nhất

**Người mua chỉ nhận được thông báo "đã đặt đơn", kèm một mã UUID thay cho số đơn.** Đơn đã trả tiền, đang giao, đã giao, đã huỷ: không ai được báo, vì sự kiện không mang `buyerId` mà consumer thì chỉ tìm trường đó (NB-170). Trên dev có 10 đơn huỷ, 3 đơn trả tiền, 1 đơn giao, 1 đơn nhận, và 0 thông báo. Chủ shop không bao giờ được báo đơn mới. Đơn flash sale không có thông báo nào.

**Cảnh báo công tắc khẩn cấp của flash sale đang câm.** `FlashSaleKillSwitchToggled` đọc metric chỉ Nest xuất, trong khi route sửa cờ đã chạy ở Go. Đây là lỗi đang có, không phải lỗi sẽ có khi tắt Nest.

## 1. Quyết định của chủ dự án (2026-12-30)

| Mã | Quyết định | Vì sao |
|---|---|---|
| **QĐ6-1** | SP6 kết thúc khi **Nest tắt hẳn trên dev**. Dockerfile, image CI, k8s là việc riêng sau đó | tách phần "Go thay được Nest" khỏi phần "đưa Go lên cụm" |
| **QĐ6-2** | **Sửa trọn nhóm thông báo đơn hàng** (7 loại, §7.2), gồm đơn flash sale và số đơn trong thông báo hoàn tiền. 10 loại còn lại giữ như Nest | đơn hàng là phần người dùng cần nhất và lỗi rõ nhất |
| **QĐ6-3** | Sửa **thẳng ở Go**, không vá Nest trước | consumer của Nest tắt ngay lúc cắt; bản vá Nest do ta vừa viết không phải oracle độc lập |
| **QĐ6-4** | Hàng đợi email là bảng `platform.email_delivery_logs`, thay BullMQ | không thêm thư viện; dòng email ghi cùng transaction với thông báo nên không mất, không lặp |
| **QĐ6-5** | Thêm dependency `github.com/coder/websocket`; phần Engine.IO/Socket.IO tự viết | ADR-003 |

## 2. Mục tiêu

**Mục tiêu**
- Go phục vụ mọi thứ frontend đang dùng; Nest không còn nhận request hay chạy việc nào.
- Người mua biết đơn của mình đã đặt, đã trả tiền, đang giao, đã giao, đã huỷ, đã hoàn tiền. Chủ shop biết có đơn mới.
- Lùi được về Nest ở từng bước, cho tới 7 ngày sau khi tắt.

**Không phải mục tiêu**
- Đóng gói và triển khai (QĐ6-1), gồm tracing OpenTelemetry (ID-040), đẩy log lên ELK, và sửa probe k8s (`/health/ready` trong manifest trả 404; đường đúng là `/api/v1/health/ready`).
- Sửa 10 loại thông báo ngoài nhóm đơn hàng.
- Sửa frontend.
- Trang Swagger: bỏ, không làm bản Go.
- Gửi email qua API riêng của SendGrid: bỏ. SendGrid vẫn dùng được qua SMTP.
- Socket.IO long-polling: bỏ. Frontend chỉ dùng `websocket` (`frontend/src/modules/realtime/lib/socket-manager.ts`).

**Phản mục tiêu**
- Một sự kiện sinh hai thông báo hay hai email cho cùng một người vì đổi consumer giữa chừng.
- Người mua flash sale có vé mà không thấy hộp mua, vì `checkout_ready` rơi mất lúc cắt realtime.
- Phiên đã đăng xuất vẫn nhận tin qua socket.
- Tắt Nest rồi mới phát hiện một thứ chỉ Nest làm.

## 3. Ràng buộc

- Hai bên chạy song song trong lúc cắt: chung DB, Redis, RabbitMQ. Khoá `processed_events` với tên consumer `notification-dispatch` và tên kênh Redis của Socket.IO giữ nguyên.
- Frontend không đổi một dòng, kể cả địa chỉ: proxy vẫn đứng trước Go sau khi tắt Nest.
- `go.mod` chỉ thêm `github.com/coder/websocket`. Email dùng `net/smtp`, template dùng `html/template` và `text/template` của Go.
- Commit vào repo Nest chỉ gồm hai mục ở §5. Dev là của chủ dự án.

## 4. Các cách đã cân nhắc

| Việc | Các cách | Chọn | Vì sao không chọn cách khác |
|---|---|---|---|
| Sửa thông báo đơn hàng | tra DB ở consumer Go / thêm trường vào sự kiện / vá Nest trước | tra DB ở consumer Go | thêm trường vào sự kiện phải sửa mọi chỗ phát và không cứu tin cũ; vá Nest xem QĐ6-3 |
| Hàng đợi email | bảng `email_delivery_logs` / hàng đợi RabbitMQ / nói giao thức BullMQ | bảng | RabbitMQ không có hẹn giờ thử lại sẵn; giao thức BullMQ là hàng chục script Lua đổi theo phiên bản |
| WebSocket thô | `coder/websocket` / thư viện Socket.IO cho Go / tự viết RFC 6455 | `coder/websocket` | thư viện Socket.IO kém bảo trì và không nói đúng redis-adapter (ADR-003); tự viết là rủi ro không đáng |
| Cắt realtime | cả hai namespace một lần / từng namespace | một lần | frontend mở **một** kết nối cho cả hai namespace, nên không tách được |
| Giao sự kiện tới socket | Go nghe đúng kênh redis-adapter / kênh riêng của Go | đúng kênh redis-adapter | code phát hiện có không phải đổi; sự kiện tới đủ dù client đang nối vào bên nào |
| Việc lúc khởi động | làm mỗi lần boot như Nest / lệnh chạy tay | mỗi lần boot | thêm quyền mới vào code mà quên chạy lệnh thì mọi người bị 403 |

## 5. Đợt Nest (lát 0)

Hai commit, chủ dự án duyệt từng cái rồi deploy:

1. **Migration** thêm hai cột cho `platform.email_delivery_logs`, đều nullable, không index: `html text` và `next_attempt_at timestamp(3)`. Nest không dùng hai cột này nên hành vi không đổi, nhưng mỗi lần `update` Prisma trả về cả dòng, nên migration phải chạy trước khi Nest mới lên. Sau đó `make schema` ở repo Go.
2. **Cờ `notification-dispatch`** trong `WORKER_NAMES` (`common/workers-off.ts`): bật thì Nest không đăng ký hai consumer thông báo. Worker email của Nest không cần cờ: không có consumer thì không ai đưa việc cho nó.

**Oracle SP6 = commit thứ hai, `7919b98`.**

## 6. Lát và thứ tự cắt

| Lát | Route | Chạy ngầm và việc khác |
|---|---|---|
| **0** | đợt Nest (§5) | — |
| **1 Phần lẻ (11)** | 6 route đã có code; `POST /admin/product-view/{id}/rebuild`, `POST /admin/product-view/_rebuild-all`, `POST /admin/search/reindex`, `POST /admin/search/dlq/replay`, `GET /admin/search/dlq/size` | bù metric cho ba cảnh báo (§7.6) |
| **2 Thông báo (6)** | `GET` và `PATCH /me/notification-preferences`; `GET /notifications`; `GET /notifications/unread-count`; `PATCH /notifications/read-all`; `PATCH /notifications/{id}/read` | worker `notification-dispatch`, `notification-email` |
| **3 Realtime (0)** | `GET /socket.io/` | probe P4 chiều còn lại |
| **4 Tắt Nest (0)** | `*` về Go | ba việc lúc khởi động; rà sai khác còn hẹn; dừng Nest |

- **Lát 1 trước** vì rủi ro thấp nhất, và trả lại cảnh báo công tắc khẩn cấp sớm nhất.
- **Lát 2 trước lát 3:** Go phát sự kiện thông báo lên Redis như đang làm với flash sale, nên không cần chờ máy chủ socket.
- **Cắt lát 2:** route trước, worker sau. **Thứ tự worker đã đảo (2026-12-30, sau diễn tập):** khai binding flash sale, Nest nhả trước, Go bật sau; tin chờ trong hàng đợi bền, không mất tin nào, còn thứ tự ghi dưới đây làm rơi vài thông báo. Xem `docs/runbook-sp6-lat2.md` mục 5. Bản đầu của spec: bật `notification-email` rồi `notification-dispatch` ở Go, thêm `notification-dispatch` vào `NEST_WORKERS_OFF`, khởi động lại Nest. Trong lúc chồng nhau, mỗi tin chỉ một bên xử lý (cùng hàng đợi, cùng bảng khử trùng). Tin rơi vào Nest thì ra thông báo kiểu cũ; chấp nhận được trong vài phút. Để Nest chạy thêm 2 phút cho hàng đợi BullMQ cạn (5 lần thử hết khoảng 75 giây).
- **Lùi lát 2:** bỏ hai tên khỏi `GO_WORKERS_ON`, gỡ cờ ở Nest. Email Go chưa gửi xong nằm lại trong bảng và không ai gửi tới khi Go quay lại, nên chờ hết dòng `QUEUED` có `next_attempt_at` trước khi lùi.
- **Cắt và lùi lát 3** là một dòng `routes.yaml`. Kết nối đang mở ở lại bên cũ tới khi đứt và vẫn nhận đủ sự kiện.
- **Lát 4** theo ba bước, §7.5.

## 7. Phía Go

### 7.1 Phần lẻ

- `/shops/me`, `/vouchers/my`, ba route health, `/metrics`: đã có code và golden, chỉ còn kiểm lại và cắt.
- `internal/catalog/productview` thêm hai route dựng lại. `_rebuild-all` đi từng lô (`batchSize` mặc định 200), trả `{rebuilt, failed}`.
- `internal/search` thêm reindex và DLQ:
  - Reindex tạo index mới, chép (từ index cũ, hay từ DB nếu `fullBackfill`), rồi chuyển alias. Hỏng giữa chừng thì alias còn nguyên chỗ cũ.
  - Phát lại DLQ tối đa 100 tin mỗi lần. Tin chỉ rời DLQ sau khi broker xác nhận đã nhận bản phát lại.
- Quyền, mã lỗi, giới hạn tần suất như Nest.

### 7.2 Nội dung thông báo

Bảy loại của nhóm đơn hàng. "Số đơn" là `order_number`, tra theo `orderId` của sự kiện.

| Loại | Sự kiện | Người nhận | Email | Chữ hiện ra |
|---|---|---|---|---|
| `ORDER_PLACED` | `order.placed`, **`flash-sale.order.placed`** | người mua | có | Đơn hàng #… đã đặt thành công / Cảm ơn bạn! Tổng tiền: … |
| `SELLER_NEW_ORDER` | như trên | chủ shop | không | Đơn hàng mới #… / Tổng giá trị: … |
| `ORDER_PAID` | `order.paid` | người mua | có | Đã thanh toán đơn #… / Tổng tiền: … |
| `ORDER_SHIPPED` | `order.shipped` | người mua | có | Đơn #… đang được giao / Mã vận đơn: … |
| `ORDER_DELIVERED` | `order.delivered` | người mua | không | Đơn #… đã giao / Cảm ơn bạn đã mua sắm! … |
| `ORDER_CANCELLED` | `order.cancelled` | người mua | có | Đơn #… đã hủy / Lý do: … |
| `REFUND_APPROVED` | `refund.approved` | người mua | có | Hoàn tiền đơn #… / Số tiền: … đã được hoàn. |

- **Tra ở đâu:** một câu đọc `trading.orders` nối `catalog.shops` theo id đơn, lấy số đơn, người mua, chủ shop, tổng tiền. Đây là đọc chéo module: thêm `notification` vào `readers` của hai bảng trong `db/ownership.yaml`, và file `.sql` có header `cross-read`.
- **Không tìm thấy đơn, hay đơn không có người mua:** bỏ qua, ghi cảnh báo, Ack.
- **Người mua đã ẩn danh** (email dạng `deleted-…@anonymized.local`) hay không có email: không tạo dòng email. Nest vẫn gửi tới địa chỉ giả đó.
- **Chữ giữ như template Nest**, trừ những chỗ Nest viết ra chữ hỏng:
  - bỏ câu "Dự kiến giao ngày …" vì không nơi nào có ngày này;
  - không có mã vận đơn thì bỏ câu về mã vận đơn;
  - lý do huỷ là mã máy thì đổi sang câu: `auto-cancel-timeout` và `Payment timeout …` thành "Quá hạn thanh toán"; `Payment failed: …` thành "Thanh toán không thành công"; `user-cancel` thành "Bạn đã huỷ đơn" nếu `actorId` là người mua, không thì "Quản trị viên đã huỷ đơn" (admin huỷ hộ mà không ghi lý do cũng ra mã này). Chữ người huỷ gõ vào giữ nguyên. Lý do trống thì bỏ câu lý do;
  - thông báo trong app là chữ thường, không escape HTML (Nest hiện `&#x27;` thay dấu nháy). Email vẫn escape.
- **Link:** người mua `/orders/{id}`; chủ shop `/dashboard/orders/{id}` (link của Nest, `/seller/orders/{id}`, là trang không tồn tại). Nút trong email cũng có đủ id đơn.
- **Lúc báo shop là khi đơn được đặt**, chưa trả tiền, đúng như Nest thiết kế (chủ dự án giữ, 2026-12-30). Shop vì vậy thấy cả đơn sau đó tự huỷ vì quá hạn.
- **Chủ shop mua hàng của chính mình** chỉ nhận một thông báo, là bản của người mua: bảng `notifications` giữ mỗi người một dòng cho mỗi sự kiện.

**10 loại còn lại giữ như Nest.** Chỉ `REVIEW_REPLIED_BUYER` tới được người nhận, nên Go chỉ port loại này, y nguyên cả link hỏng. Chín loại kia không có sự kiện hay không có người nhận: Go nhận tin rồi Ack, không port template. Trang cài đặt vẫn hiện đủ mọi loại như Nest.

### 7.3 Đường đi của một thông báo

`internal/notification` là package phẳng (ADR-004). Mỗi tin là **một transaction** gồm khử trùng, dòng `notifications`, và dòng email; COMMIT xong mới phát lên socket. Nest ghi ngoài transaction khử trùng nên chết giữa chừng là mất hay lặp.

- **Hàng đợi:** giữ nguyên tên, tham số và binding hiện có, thêm binding `flash-sale.order.placed`. Lùi về Nest thì Nest gặp khoá lạ này và bỏ qua.
- **`internal/platform/inbox` phải mở rộng:** một consumer nhận nhiều routing key, và handler biết routing key của tin (header `x-routing-key`, không có thì lấy từ delivery). Hiện mỗi consumer chỉ một khoá.
- **Tuỳ chọn của người dùng** theo từng kênh như Nest: tắt `IN_APP` mà bật `SOCKET` thì chỉ bắn socket với id `ephemeral-…`; đang bật cả hai thì bắn thêm `notification:unread-count`.
- **Socket:** dùng `realtime.BoPhat` có sẵn, namespace `/notifications`, phòng `user:{id}`. Phát hỏng thì ghi cảnh báo, không làm hỏng tin.

**Email.** Dòng email ghi `QUEUED`, có `html`, `next_attempt_at = now`. Worker `notification-email`:

1. Lấy dòng `QUEUED` có `next_attempt_at ≤ now`, `FOR UPDATE SKIP LOCKED`, tăng `attempts` và đẩy `next_attempt_at` tới 2 phút sau (giữ chỗ), rồi COMMIT. Tối đa 8 email cùng lúc.
2. Gửi qua SMTP, hạn 30 giây mỗi email. `Message-ID` sinh từ id của dòng, để hộp thư nhận ra bản gửi lại.
3. Xong: `SENT`, xoá `html` và `next_attempt_at`. Hỏng: thử lại sau 5, 10, 20, 40 giây; hỏng lần thứ 5 thì `FAILED`, xoá `next_attempt_at`, **giữ `html`** để gửi lại tay được.

- Process chết giữa bước 2 và 3 thì email có thể gửi hai lần, như Nest. Lần chết đó vẫn tính là một lần thử: dòng đã thử đủ 5 lần mà hết giờ giữ chỗ thì sang `FAILED`, không gửi nữa.
- Dòng do Nest tạo có `next_attempt_at` NULL nên Go không đụng tới.
- Biến env mới, cùng tên với Nest: `MAIL_FROM`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`. Bật worker mà thiếu `SMTP_HOST` thì không boot. Email là dữ liệu cá nhân: không ghi địa chỉ và nội dung vào log.

### 7.4 Máy chủ realtime

Nằm ở `internal/platform/realtime`, gồm bốn phần: Engine.IO trên WebSocket, Socket.IO (namespace, phòng, gói tin), cầu nối Redis, và hai namespace của dự án.

**Client phải thấy như Nest:**
- Đường `/socket.io/?EIO=4&transport=websocket`; `pingInterval` 25 giây, `pingTimeout` 20 giây, `maxPayload` 1.000.000 byte. `transport=polling` nhận lỗi chuẩn của Engine.IO: 400 `{"code":0,"message":"Transport unknown"}`.
- Vào namespace: trả `40` kèm sid riêng của namespace **trước**, xác thực sau. Token hỏng thì gửi `41`. Không được gửi `44`: frontend dựa vào `io server disconnect` để làm mới token rồi nối lại.
- Token hỏng ở `/flash-sale` chỉ ngắt namespace đó. Token hỏng ở `/notifications`, hay token hết hạn ở cả hai, thì đóng cả kết nối.
- Xác thực đúng luật của `SocketAuthService`: chữ ký, `tokenType` access, `session:{sid}` còn, `blocklist:sid:{sid}` không có. Đạt thì vào phòng `user:{id}` và `session:{sid}`.
- `subscribe_campaign`, `unsubscribe_campaign` trả lời bằng **sự kiện** `subscribed`, `unsubscribed`, hay `error` `{reason: "INVALID_CAMPAIGN_ID"}`, không phải ack.

**Cầu nối Redis:**
- Nghe kênh `socket.io#<namespace>#*` (gói MessagePack) và `socket.io-request#<namespace>#` (chỉ yêu cầu ngắt phiên, loại 4; loại khác bỏ qua).
- Cần bộ giải mã MessagePack. Nest gửi `createdAt` là kiểu ngày của MessagePack, phải đổi sang chuỗi ISO trước khi đưa cho client.
- Đứt Redis thì tự nối lại. Sự kiện trong lúc đứt bị mất, như Nest.
- Phòng `user:{id}` và `session:{sid}` là đường duy nhất để đăng xuất ngắt được socket, nên sau khi vào phòng phải **kiểm lại phiên** một lần. Nest không kiểm lại: đăng xuất đúng giữa hai bước để lọt một socket sống tới khi token hết hạn.

**Bẫy đã biết:**
- Handler nằm **ngoài** router chi: không qua rate limit, không vào bộ đếm drain (kết nối sống hàng giờ sẽ giữ tiến trình lúc tắt máy).
- `coder/websocket` mặc định từ chối Origin lạ; Nest không kiểm ở lớp này nên phải tắt.
- Mỗi kết nối có một hàng đợi ghi và một goroutine ghi. Client đọc chậm làm đầy hàng đợi thì bị ngắt, không được làm chậm người khác.
- Kênh nhận của go-redis bỏ tin khi đầy; phải đọc thẳng, không qua kênh mặc định.
- Tin client gửi trong lúc đang xác thực thì giữ lại, xử lý sau khi đạt.
- Tắt máy: đóng thẳng kết nối ở pha 1, **không gửi `41`**. Client thấy `transport close` thì tự nối lại; thấy `41` thì đi làm mới token vô ích.
- Kết nối mở 45 giây mà không vào namespace nào thì đóng.

Metric mới: số kết nối đang mở và số kết nối bị ngắt vì chậm.

### 7.5 Khởi động và tắt Nest

**Ba việc lúc boot**, chạy trước khi nhận HTTP, đúng luật của Nest và an toàn khi nhiều process boot cùng lúc:

| Việc | Luật | Lỗi thì |
|---|---|---|
| Đồng bộ quyền | thêm quyền và quyền-của-vai-trò còn thiếu, **không xoá**; làm nóng `perms:<vai trò>` trong Redis | không boot |
| Gieo 5 cờ mặc định | chưa có thì tạo; có rồi thì chỉ cập nhật mô tả | không boot |
| Index Elasticsearch | chưa có alias `products` thì tạo index rỗng và alias | ghi log, vẫn boot |

Dev đã có đủ cả ba nên chạy trên dev không ghi gì mới ngoài mô tả cờ và cache quyền.

**Proxy:** `internal/proxy/routes.go` hiện chỉ cho `*` đi Nest, và path lạ (có segment rỗng) cũng mặc định về Nest. Sửa để `*` nhận `mode: go`, và path lạ đi theo `*`. Vẫn cấm `*` ở `shadow`.

**Rà sổ:** ID-008 và ID-018 hẹn xem lại khi cắt health, nên rà ở lát 1. Trước khi đổi `*`, rà các dòng hẹn "trước khi tắt Nest": ID-003, 004, 009, 010, 011, 012, 014, 020, 044–048 và NB-050. Mỗi dòng kết thúc bằng một trong ba: đóng, giữ có lý do mới, hay thành việc phải sửa. Preflight `OPTIONS` (ID-004) đã đo: hai bên trả cùng mã và cùng header CORS.

**Ba bước tắt:**
1. `*` về Go, Nest vẫn chạy. Chờ ít nhất 24 giờ; bộ đếm request của Nest chỉ được tăng ở `/metrics`.
2. Dừng Nest. Unit `flashsale-nest` là unit tạm, dừng là mất, nên runbook phải có lệnh dựng lại. Giữ `dist` 7 ngày để lùi.
3. Sau 7 ngày: dọn khoá `bull:*` trong Redis, xoá `spike/` và các công cụ chỉ phục vụ so với Nest sống.

Repo Nest **không bị xoá**: nó còn là chủ schema Prisma, là oracle chạy offline từ `dist`, và chứa frontend. Lát này cập nhật `AGENTS.md`, spec tổng và chú thích đầu `routes.yaml` cho khớp.

### 7.6 Metric cho cảnh báo

Ba cảnh báo Prometheus đọc metric chỉ Nest xuất. Go xuất cùng tên, cùng nhãn:

| Cảnh báo | Metric |
|---|---|
| `FlashSaleKillSwitchToggled` (đang câm) | `feature_flag_kill_switch_toggles_total` |
| `FeatureFlagEvalErrors` | `feature_flag_eval_errors_total` |
| `ShutdownPhaseExceeded` | `shutdown_phase_duration_seconds` |

Các metric khác chỉ Nest có thì không cảnh báo hay dashboard nào dùng, nên không port. Dòng scrape `:8180` trong `prometheus.yml` của repo Nest đang là thay đổi chưa commit của chủ dự án.

## 8. Kiểm chứng

- **Route:** ≥ 100 cặp mỗi route, ≥ 5 cặp mỗi biến thể, 0 diff, kèm so bảng. Ba nhóm không so kiểu đó: health, `/metrics` (nội dung khác nhau theo bản chất) và reindex (so cấu hình index và số tài liệu sau khi chạy, trên stack offline).
- **Thông báo giữ như Nest** (`REVIEW_REPLIED_BUYER`, tuỳ chọn, khử trùng): replay với chính consumer của Nest. **Bảy loại đã sửa không có oracle:** test khoá từng câu chữ, link và người nhận.
- **Email:** gửi thật vào một mailpit tạm, đọc lại qua API của nó.
- **Realtime:** một bộ kịch bản `socket.io-client` thật của frontend, chạy **y nguyên** với Nest rồi với Go, so kết quả.

**Xong SP6 khi:**
1. Một đơn thường và một đơn flash sale đi hết vòng đời: người mua nhận đủ thông báo, đúng số đơn, đúng một lần, link mở được; chủ shop nhận đơn mới.
2. Mỗi tin gửi lại nhiều lần, và tắt đột ngột ở mọi bước ⇒ không mất, không lặp thông báo. Email chỉ có thể lặp ở khe đã nêu tại §7.3.
3. SMTP sập 1 phút rồi sống lại ⇒ email vẫn tới. Sập lâu hơn ⇒ `FAILED`, còn nội dung để gửi lại.
4. Bộ kịch bản socket cho kết quả như nhau ở Nest và Go: hai namespace, 8 sự kiện, phòng, ping/pong hết giờ, nối lại, token hỏng, token hết hạn.
5. Client nối vào Go nhận được sự kiện Nest phát, và ngược lại (nốt chiều còn lại của probe P4).
6. Đăng xuất ⇒ socket của đúng phiên đó bị ngắt trong 1 giây, dù nối vào bên nào.
7. 2.000 kết nối cùng nhận một loạt `stock_update` trong khi 50 client không đọc ⇒ người đọc bình thường nhận trong 1 giây, client không đọc bị ngắt, bộ nhớ về mức cũ sau đó, tắt máy vẫn trong hạn 27 giây.
8. Boot Go trên DB, Redis, Elasticsearch trống (chỉ có schema) ⇒ đăng nhập, phân quyền, cờ và tìm kiếm chạy được mà không cần Nest.
9. Trên dev, Nest đã dừng, frontend dùng bình thường: đăng nhập, mua, trả tiền, thông báo, flash sale, trang quản trị.

## 9. Việc của chủ dự án

1. Duyệt hai commit Nest ở §5, chạy migration trên dev, khởi động lại Nest.
2. Trước khi cắt lát 2: bật lại mailpit, thêm các biến `SMTP_*`, `MAIL_FROM` vào `.env` của Go.
3. Đồng ý tạo đơn thử trên dev khi cắt lát 2 (một đơn thường đi tới đã giao, một đơn huỷ), và một chiến dịch flash sale thử khi cắt lát 3.
4. Đổi `*`, dừng Nest, gỡ job scrape của Nest khỏi `prometheus.yml`, và sau 7 ngày dọn `bull:*`.
5. Sau cutover: quyết 10 loại thông báo còn lại và việc đóng gói.

## 10. Sai khác và lỗi giữ lại

Mã cấp khi tới lát, tiếp sau ID-051 và NB-186.

**Sai khác cố ý** (`docs/intentional-diffs.md`):
- Nhóm thông báo đơn hàng: người nhận, chữ, link, thêm đơn flash sale (§7.2). Đóng NB-170.
- Email đi qua bảng thay cho BullMQ; ghi thông báo và email cùng transaction khử trùng; không có đường API SendGrid.
- Không phục vụ Socket.IO long-polling. Kiểm lại phiên sau khi vào phòng (§7.4).
- Không có `/api/docs`.

**Lỗi Nest giữ nguyên** (`docs/nest-bugs.md`, kèm test khoá):
- `review.replied`: link `/reviews/{id}` không có trang; tên sản phẩm luôn trống.
- Sáu loại không có sự kiện nào phát đúng tên: `PAYMENT_FAILED`, `REFUND_REQUESTED`, `SELLER_APPLICATION_APPROVED`, `SELLER_APPLICATION_REJECTED`, `FLASH_SALE_REMINDER`, `FLASH_SALE_CHECKOUT_READY`. `REVIEW_REMINDER` không có cả mapping.
- `REVIEW_CREATED_SELLER`, `REVIEW_FLAGGED_ADMIN` không có người nhận.

## 11. Để người làm quyết

- Cách chia file trong `internal/notification` và `internal/platform/realtime`.
- Nhịp hỏi bảng email (gợi ý 1 giây) và cỡ hàng đợi ghi của mỗi kết nối.
- Cách so chữ tiền và ngày với `Intl` của Node: dùng lại corpus nếu có, không thì viết probe.
- Kịch bản socket chạy trên Redis tạm như `p-socket-flash.mjs`. Không bao giờ chạy trên Redis dev: kênh Pub/Sub không theo số DB, gói thử sẽ tới client thật.

## 12. Rủi ro

| Rủi ro | Chặn bằng |
|---|---|
| Giao thức Socket.IO sai ở một góc hiếm | bộ kịch bản chạy trên cả hai bên; lùi bằng một dòng `routes.yaml` |
| Người dùng nhận nhiều email hơn hẳn trước đây, vì nhóm đơn hàng nay chạy thật | đúng ý QĐ6-2; người dùng tắt được từng loại; ở dev mọi email chỉ tới mailpit |
| Consumer đọc dồn tin cũ lúc cắt, báo chuyện đã qua | hàng đợi đang rỗng; runbook kiểm lại trước khi bật |
| Còn thứ gì đó chỉ Nest làm mà khảo sát bỏ sót | 24 giờ chạy với `*` về Go trong khi Nest còn sống; bài boot trên hạ tầng trống (§8 mục 8); giữ đường lùi 7 ngày |
