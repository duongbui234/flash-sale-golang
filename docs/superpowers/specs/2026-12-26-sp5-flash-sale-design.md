# SP5 — Flash sale: chiến dịch, phòng chờ, mua, đối soát, trả kho

- **Ngày:** 2026-12-26
- **Spec cha:** `docs/superpowers/specs/2026-09-12-flash-sale-go-migration-design.md` (§9, SP5).
- **Trạng thái:** đã duyệt 2026-12-26 (chủ dự án: "Duyệt"). Plan viết theo từng lát (§6), plan đầu tiên là đợt sửa Nest.
- **Khảo sát làm nền:** đọc hết `backend/src/modules/flash-sale` và consumer trả kho của Nest `3ed244e`; frontend phần flash sale; đọc dev ở chế độ chỉ đọc ngày 2026-12-26. Mọi số dòng là của Nest `3ed244e`, đường dẫn tính từ `backend/src/modules/`.

## 0. Bối cảnh

Sau SP4b, Go phục vụ 114/143 route. 29 route còn ở Nest gồm 11 route flash sale, 1 route tìm SKU chỉ trang quản trị flash sale dùng, và 17 route của SP6 (thông báo, quản trị tìm kiếm, health, …). Nest còn giữ ba việc chạy ngầm liên quan: bộ xử lý chiến dịch (BullMQ), đo đạc mỗi 30 giây, và consumer trả kho khi huỷ đơn. Consumer này trả kho cho **mọi** đơn bị huỷ, kể cả đơn thường.

**Flash sale chạy thế nào** (giữ nguyên ở Go):

1. Admin tạo chiến dịch, thêm SKU. Mỗi suất được chuyển từ ngân sách (`flash_sale_stock`) sang giữ chỗ (`flash_sale_reserved`).
2. Lên lịch. 5 phút trước giờ mở, số suất và cấu hình được nạp vào Redis. Đúng giờ, chiến dịch mở bán.
3. Người mua vào phòng chờ (Redis ZSET). Mỗi `queueIntervalMs` có `queueBatchSize` người được phát vé 5 phút.
4. Có vé thì mua: script Lua trừ suất và hạn mức trong Redis, rồi một transaction tạo đơn `PENDING`. Transaction hỏng thì Lua trả suất.
5. Hết giờ: đối soát bộ đếm theo đơn thật, trả suất chưa bán về ngân sách, xoá khoá Redis.

**Dev hiện tại:** 0 chiến dịch, 0 đơn flash sale, 0 khoá `flash:*`, không job BullMQ nào đang chờ. 37.720 SKU có ngân sách flash sale. Nghĩa là không có gì phải chuyển giao giữa chừng, nhưng cũng không có dữ liệu thật để so.

### Phát hiện quan trọng nhất

**Đơn flash sale hiện không trả tiền được.** `createOrderInTx` tạo đơn không có `group_id` (`flash-sale/order/flash-sale-order.service.ts:255`), mà `POST /payments` tìm đơn theo `groupId` (`payment/payment.service.ts:123`). Frontend cũng không có nút thanh toán ở trang đơn, và đơn được ghi với địa chỉ giao hàng rỗng (`:266`). Mọi đơn flash sale vì vậy tự huỷ sau 15 phút 30 giây.

## 1. Quyết định của chủ dự án (2026-12-26)

| Mã | Quyết định | Vì sao |
|---|---|---|
| **QĐ5-1** | Sửa 4 nhóm lỗi ở §5 tại **Nest trước**, rồi port bản đã sửa. Chủ dự án duyệt từng commit Nest | như QĐ4b-1: ba nhóm làm sai số kho flash sale, một nhóm khiến đơn không trả tiền được |
| **QĐ5-2** | Bỏ BullMQ và **không dùng asynq**: Go đọc lịch chiến dịch từ DB mỗi giây (§7.2). Đóng D13 của spec tổng cho flash sale | không thêm thư viện; process chết hay Redis lỗi thì nhịp sau tự làm bù; không cần quy trình xả hàng đợi |
| **QĐ5-3** | WebSocket **ở lại Nest tới SP6**. Go phát sự kiện qua Redis, đúng định dạng mà các pod Nest dùng với nhau (§7.3) | đúng cách Go đang ngắt phiên hiện nay; không kéo SP6 vào SP5 |
| **QĐ5-4** | SP5 chỉ thêm `group_id` cho đơn flash sale, để API trả tiền được. **Nút thanh toán và địa chỉ giao hàng ở frontend là việc riêng**, sau cutover | luật R1: không sửa frontend trong lúc chuyển |
| **QĐ5-5** | Kéo `GET /products/skus/search` vào SP5 | chỉ trang chọn SKU của chiến dịch dùng |
| **QĐ5-6** | Đợt sửa Nest rồi 4 lát: đọc → chạy ngầm → quản trị → người mua (§6). Plan viết theo từng lát, như SP4b | rủi ro tăng dần; bộ chạy ngầm phải sang Go trước route lên lịch |

## 2. Mục tiêu

**Mục tiêu**
- Port 12 route và 3 việc chạy ngầm (§6), khớp Nest sau đợt sửa, trừ các sai khác ở §10.1.
- Không bán quá số suất trong mọi tình huống, kể cả khi Go và Nest cùng nhận đơn.
- Sau SP5, Nest không còn ghi vào kho.

**Không phải mục tiêu**
- Máy chủ WebSocket, thông báo, email (SP6).
- Sửa frontend. Flash sale sau SP5 vẫn chưa bán được trọn vẹn cho khách thật (QĐ5-4).
- Khôi phục chiến dịch đang mở khi Redis mất dữ liệu (§10.2).
- Tối ưu hiệu năng ngoài mức Nest đang có.

**Phản mục tiêu**
- Tổng `flash_sale_stock + flash_sale_reserved + flash_sale_sold` của một SKU thay đổi, hay một trong ba số bị âm.
- Đơn thường bị huỷ mà không được trả kho trong lúc chuyển consumer.
- Go sửa thêm hành vi Nest ngoài danh sách đã duyệt.

## 3. Ràng buộc

- Chung DB, Redis, RabbitMQ với Nest. Khoá Redis `flash:*`, JSON trong `flash:campaign:{id}` và chuỗi endpoint idempotency (`POST /api/v1/flash-sale/campaigns/:id/purchase`) giống Nest từng ký tự.
- Hai file `.lua` dùng nguyên văn, để hai bên cùng SHA.
- Không thêm dependency.
- Commit vào repo Nest chỉ gồm các mục ở §5 sau khi được duyệt. Dev là của chủ dự án.

## 4. Các cách đã cân nhắc

| Việc | Các cách | Chọn | Vì sao không chọn cách khác |
|---|---|---|---|
| Lỗi Nest | sửa Nest trước / port nguyên / chỉ sửa ở Go | sửa Nest trước | port nguyên thì mang lỗi kho sang; chỉ sửa ở Go thì mất oracle để so |
| Lịch chạy | đọc DB mỗi giây / asynq / nói đúng giao thức BullMQ | đọc DB | asynq là dependency mới và vẫn cần xả hàng đợi; giao thức BullMQ là hàng chục script Lua đổi theo phiên bản |
| WebSocket | phát qua Redis tới Nest / làm máy chủ Socket.IO ngay / để route mua ở Nest tới SP6 | phát qua Redis | máy chủ Socket.IO là phần rủi ro nhất dự án, tách riêng; để route mua lại thì Nest còn ghi kho |
| Chỗ đặt consumer trả kho | `internal/flashsale` / `internal/trading/order` / package riêng | `internal/flashsale` | ADR-004 cho `flashsale → trading, catalog/stock`, không cho chiều ngược lại; consumer cần cả hai kệ kho |

## 5. Đợt sửa Nest (lát 0)

"Tái hiện" nghĩa là đã chạy đúng các câu SQL của Nest trên Postgres tạm. Ca nào không ghi thế là đọc mã.

**1. Mua đúng lúc đối soát.** Transaction tạo đơn không khoá hay kiểm chiến dịch. Đơn vào trước giờ kết thúc nhưng ghi DB sau khi đối soát đã khoá dòng item thì phải chờ, rồi ghi tiếp sau khi mọi suất đã được trả.
- *Tái hiện:* 10 suất, 1 đơn ⇒ `stock=10, reserved=-1, sold=1`. Ngân sách dư 1 suất không có thật, đợt sau bán quá.
- *Sửa:* câu đầu của transaction tạo đơn khoá dòng chiến dịch `FOR SHARE` và kiểm lại `ACTIVE`; không còn `ACTIVE` ⇒ 400 `FLASH_SALE_CAMPAIGN_NOT_ACTIVE`, và `order_result` báo "Chiến dịch đã kết thúc".
- *Sửa kèm:* đơn hỏng vì bất cứ lý do gì thì chỉ cộng lại Redis khi khoá cấu hình của chiến dịch còn đó. Nếu không, lượt cộng tạo ra khoá mồ côi không hạn sau khi đối soát đã dọn.

**2. Hai admin cùng lấy một ngân sách.** `addItems` đọc ngân sách, kiểm trong code, rồi trừ không điều kiện (`flash-sale/campaign/flash-sale-campaign.service.ts:249-258`).
- *Tái hiện:* ngân sách 10, hai người cùng lấy 10 ⇒ `stock=-10, reserved=20`.
- *Sửa:* trừ bằng UPDATE có điều kiện `flash_sale_stock >= số lấy`; 0 dòng ⇒ 400 `FLASH_SALE_STOCK_INSUFFICIENT` như hiện nay.

**3. Trả kho hai lần cho chiến dịch đã huỷ.** Nhiều đường cùng một gốc: kiểm trạng thái và đọc danh sách item ngoài transaction, rồi ghi không điều kiện.
- *Bấm huỷ hai lần cùng lúc* (`:486-534`): cả hai lượt đều trả suất.
- *Huỷ xen với xoá hay thêm item:* suất bị trả hai lần, hoặc kẹt ở `reserved` mãi.
- *Huỷ đúng lúc nạp sẵn:* bước nạp sẵn ghi `PRE_WARMING` không điều kiện (`flash-sale/workers/flash-sale.processor.ts:139`) nên đè lên `CANCELLED`. Gỡ job đang chạy thì ném lỗi và bỏ dở, nên hai job sau còn nguyên: chiến dịch đã huỷ vẫn mở bán.
- *Job kết thúc còn sót:* đối soát chỉ bỏ qua `ENDED`, không bỏ qua `CANCELLED` (`flash-sale/workers/flash-sale-reconcile.service.ts:150`). *Tái hiện:* 10 suất đã trả ⇒ `stock=20, reserved=-10`.
- *Sửa:*
  - `update`, `addItems`, `removeItem`, `schedule`, `cancel` khoá dòng chiến dịch `FOR UPDATE` trong transaction, rồi đọc lại **cả trạng thái lẫn danh sách item**. Mã lỗi giữ nguyên. Chiến dịch đã rời `DRAFT`/`SCHEDULED` thì từ chối luôn, không khoá: lúc đang bán, khoá đó phải xếp sau mọi lượt mua.
  - `schedule` gỡ job cũ trùng id trước khi xếp job mới, vì Redis đứng giữa chừng có thể để lại job của lượt hỏng.
  - Nạp sẵn và mở bán ghi có điều kiện theo trạng thái cũ; 0 dòng ⇒ bỏ qua. Lệnh Redis nào lỗi lúc nạp sẵn thì trạng thái lùi lại.
  - Đối soát gặp `CANCELLED` hay `DRAFT` thì dừng, không ghi gì. `DRAFT` vì job kết thúc mồ côi vẫn đóng được chiến dịch mà admin đang sửa item.
  - Dọn Redis xoá khoá cấu hình trước khi quét, để lượt mua chen vào không tạo thêm khoá hạn mức (không có hạn).

**4. Đơn không trả tiền được** (QĐ5-4).
- *Sửa:* đơn flash sale nhận một `group_id` mới. Không đổi gì khác: hạn thanh toán, IPN, huỷ, hoàn đã đi theo nhóm.

**Kèm theo:** thêm `flash-sale` và `flash-sale-metrics` vào `WORKER_NAMES` (`common/workers-off.ts`), để tắt được bộ xử lý và phần đo đạc của Nest.

**Không phải lỗi:** spec SP4b §5.6 để lại việc chặn giá flash sale lẻ cho SP5. DTO đã chặn sẵn (`IsNumberString` với `no_symbols`): `99000.5` và cả `99000.00` đều ra 400. Go giữ đúng luật đó.

Thứ tự khoá chung của mọi luồng: chiến dịch → item → kho. Mua và trả kho dùng `FOR SHARE`, còn lại dùng `FOR UPDATE`.

Ba commit: kho (1–3) `6322865`, `group_id` (4) `4fbf1ee`, cờ `b3212fc`. Mỗi sửa có test jest.

**Oracle SP5 = Nest `b3212fc`** (master `duongbui234/flash-sale`, 2026-12-26). Golden và replaydiff của lát 1–4 lấy từ bản này, không phải `3ed244e`.

## 6. Lát và thứ tự cắt

| Lát | Route | Việc chạy ngầm |
|---|---|---|
| **0** | đợt sửa Nest (§5), chủ dự án deploy | — |
| **1 Đọc (3)** | `GET /flash-sale/campaigns`, `GET /flash-sale/campaigns/{idOrSlug}`, `GET /products/skus/search` | — |
| **2 Chạy ngầm (0)** | — | `flash-sale`, `flash-sale-metrics`, `stock-reservation`, cắt từng cái |
| **3 Quản trị (6)** | `POST /flash-sale/campaigns`, `PATCH …/{id}`, `POST …/{id}/items`, `DELETE …/{id}/items/{itemId}`, `POST …/{id}/schedule`, `POST …/{id}/cancel` | — |
| **4 Người mua (3)** | `POST …/{id}/queue/join`, `GET …/{id}/queue/position`, `POST …/{id}/purchase` | — |

- **Vì sao chạy ngầm trước quản trị:** Go lên lịch thì không tạo job BullMQ, nên bộ xử lý của Go phải đang chạy. Chiều ngược lại không sao: Nest lên lịch thì Go vẫn thấy trong DB.
- **Điều kiện cắt `flash-sale`:** không có chiến dịch nào `SCHEDULED`, `PRE_WARMING` hay `ACTIVE`. Dev đang thoả. Tắt Nest trước, bật Go sau.
- **`stock-reservation`** cắt theo cách của SP4a: bật Go trước, tắt Nest sau. Hai bên chia tin trên cùng hàng đợi và cùng bảng khử trùng, nên chạy chồng an toàn.
- **Lùi `flash-sale`:** chiến dịch do Go lên lịch không có job BullMQ, Nest sẽ không chạy chúng. Chỉ lùi khi không còn chiến dịch đang hẹn hay đang mở; lùi route `schedule` cùng lúc. Job mà Nest tạo giữa lát 2 và lát 3 nằm lại trong Redis và sẽ chạy muộn khi lùi; các chốt trạng thái ở §5 mục 3 làm chúng vô hại.

## 7. Phía Go

### 7.1 Module

- `internal/flashsale` là một package phẳng (ADR-004: context một module). Hai file Lua nhúng bằng `go:embed`, chạy theo SHA, tự nạp lại khi gặp `NOSCRIPT`.
- `internal/catalog/stock` thêm phần nhả kho thường (`releaseStock`), dùng câu ghi sổ có sẵn.
- `internal/platform/realtime` thêm phần phát sự kiện.
- Công tắc `flash_sale_kill_switch` đọc qua `internal/featureflag`: tắt hay không có cờ ⇒ 503.
- `db/ownership.yaml` đã khai sẵn quyền ghi của `flashsale` từ ADR-004; chỉ bổ sung phần consumer cần.

### 7.2 Bộ chạy lịch (QĐ5-2)

Mỗi nhịp tìm chiến dịch tới hạn trong DB. Bộ chạy ngủ tới mốc gần nhất, lâu nhất 1 giây.

| Việc | Điều kiện | Làm |
|---|---|---|
| Nạp sẵn | `SCHEDULED`, còn ≤ 5 phút tới giờ mở | ghi suất và cấu hình vào Redis, sang `PRE_WARMING` |
| Mở bán | `PRE_WARMING`, đã tới giờ mở | sửa trạng thái trong Redis **trước khi COMMIT** `ACTIVE`; outbox `flash_sale.campaign.activated` |
| Phát vé | `ACTIVE`, mỗi `queue_interval_ms` | lấy một lô khỏi phòng chờ, phát vé 300 giây. Có lấy được người thì phát `checkout_ready`, `queue_position`, `stock_update` |
| Kết thúc | `SCHEDULED`, `PRE_WARMING` hay `ACTIVE`, đã tới giờ kết thúc | đối soát và trả suất, sang `ENDED`; outbox `inventory.changed` cho từng SKU và `flash_sale.campaign.ended` |
| Dọn | `ENDED` mà khoá cấu hình trong Redis còn | sửa cấu hình trong Redis sang `ENDED` trước, để lượt mua chen vào không tạo thêm khoá; xoá các khoá khác; phát `campaign_ended`. Khoá cấu hình xoá **sau cùng**, làm dấu "đã dọn xong" |

- Mỗi lần chuyển trạng thái là một transaction khoá dòng chiến dịch `FOR UPDATE SKIP LOCKED` rồi kiểm lại trạng thái, nên nhiều process chạy cùng lúc vẫn chỉ làm một lần.
- Bước nào hỏng thì trạng thái giữ nguyên, nhịp sau làm lại, không giới hạn số lần. Lệnh Redis nào trong lô nạp sẵn lỗi cũng tính là hỏng.
- Mở bán ghi Redis trước vì chiều ngược lại không cứu được: DB đã `ACTIVE` mà Redis chưa đổi thì không nhịp nào làm lại, và không ai vào được phòng chờ. Redis đổi mà COMMIT hỏng thì lượt mua bị chặn ở bước khoá chiến dịch, nhịp sau làm lại.
- Mở bán mà Redis không còn cấu hình thì nạp lại rồi mới mở. An toàn vì chưa ai mua được trước `ACTIVE`.
- Phát vé dùng khoá Redis theo từng nhịp, để hai process không phát gấp đôi.
- Việc dọn tách riêng vì ở Nest, dọn hỏng là bỏ luôn: lượt thử lại thấy `ENDED` thì dừng, `campaign_ended` không phát, và khoá hạn mức, khoá phòng chờ (không có hạn) nằm lại mãi. Chỉ xét chiến dịch vừa kết thúc trong 3 giờ, đúng bằng hạn dư của khoá cấu hình.

### 7.3 Phát sự kiện tới người xem (QĐ5-3)

- Năm sự kiện của namespace `/flash-sale`: `checkout_ready`, `order_result` (phòng `user:{id}`); `stock_update`, `queue_position`, `campaign_ended` (phòng `campaign:{id}`).
- Go `PUBLISH` lên kênh `socket.io#/flash-sale#<phòng>#` một gói MessagePack `[uid, packet, opts]` như `@socket.io/redis-adapter` 8.3.0. Tự viết phần mã hoá nhỏ đủ cho năm gói này.
- **`checkout_ready` là đường duy nhất để người mua thấy hộp xác nhận mua.** Trang flash sale có hỏi `queue/position` mỗi 2 giây nhưng không dùng kết quả (`frontend/src/app/(protected)/flash-sale/[slug]/page.tsx`), nên mất sự kiện này là có vé mà không mua được. Bốn sự kiện kia chỉ cập nhật hiển thị.
- Gửi hỏng thì ghi cảnh báo và đếm bằng metric, không làm hỏng việc chính, như Nest.

### 7.4 Giữ nguyên như Nest

- Thứ tự kiểm khi mua: công tắc → có cấu hình trong Redis → `ACTIVE` → trong giờ → có vé → Lua (hạn mức trước, suất sau) → transaction.
- Vé chỉ bị xoá khi mua xong. Số đơn `FS-<ngày UTC>-<6 hex>`, tiền VND, phí ship 0.
- Giới hạn tần suất: `join` và `purchase` 5 lượt/10 giây, `position` 30 lượt/10 giây. `position` không đòi quyền riêng.
- Trả kho khi huỷ: đếm lại từ đơn thật, không cộng trừ theo tin; chiến dịch còn mở thì suất về `reserved` và Redis, đã đóng thì về ngân sách. Cộng Redis sau khi transaction COMMIT.
- `startTime`, `endTime` nhận mọi thứ `new Date()` nhận: dùng lại corpus ngày của V8 đã có (`scripts/probe/p-ngay-v8.mjs`).

## 8. Kiểm chứng

- **Route:** cổng như SP4b: ≥ 100 cặp mỗi route, ≥ 5 cặp mỗi biến thể, 0 diff, kèm so bảng và khoá Redis. Lát 1 không chạy shadow trên dev được vì dev không có chiến dịch; `limit` không phải số của `GET /products/skus/search` thì chụp từ Nest rồi làm theo.
- **Chạy ngầm:** replay từng việc với chính hàm xử lý của Nest, ở đúng mốc thời gian và lệch ±1 ms.
- **Sự kiện:** `socket.io-client` thật nối vào một pod Nest thật, Go phát; đúng phòng nhận được, phòng khác không. Đây cũng là một nửa probe P4 của SP6.

**Xong SP5 khi:**
1. 200 người mua cùng lúc, 50 suất ⇒ đúng 50 đơn, Redis còn 0, không số nào âm. Chạy cả khi nửa số người đi Go, nửa đi Nest.
2. Mua dồn dập ngay giờ kết thúc, và admin bấm huỷ, sửa, thêm, xoá, lên lịch chồng nhau, lặp nhiều vòng: tổng ba số kho không đổi, không số nào âm, số đã bán bằng số đơn thật.
3. Đơn hết hạn bị cron huỷ ⇒ suất quay lại kệ và người khác mua được; tổng không vượt số cấp.
4. Tắt đột ngột giữa lúc nạp sẵn, mở bán, đối soát, dọn ⇒ lần chạy sau làm nốt; kho và trạng thái chỉ đổi một lần. Hai process chạy song song cũng vậy.
5. Mọi đơn thường bị huỷ vẫn được trả kho trong và sau khi chuyển consumer.
6. Đơn flash sale trả tiền được qua `POST /payments` và đi hết vòng đời.

`load-test/flash-sale.js` của Nest không dùng được để chứng minh: mọi người ảo dùng chung một tài khoản và không ai vào phòng chờ, nên không lượt nào tới được bước trừ suất. Bài kiểm 200 người viết bằng Go.

## 9. Việc của chủ dự án

1. Duyệt ba commit Nest của §5, rồi deploy.
2. Đồng ý tạo chiến dịch thử trên dev, bằng tài khoản ADMIN, mượn vài suất của một SKU, mỗi lần hẹn trước ít nhất 5 phút:
   - *khi cắt lát 2:* một chiến dịch đi hết vòng nạp sẵn, mở, phát vé, kết thúc, với route quản trị còn ở Nest;
   - *khi cắt lát 4:* mua hai đơn qua trang web, trả tiền một đơn bằng API qua cổng MOCK, để đơn kia tự hết hạn.
3. Sau cutover: quyết việc frontend (nút thanh toán, địa chỉ giao hàng).

## 10. Sai khác và lỗi giữ lại

### 10.1 Sai khác cố ý, ghi `docs/intentional-diffs.md` khi tới lát

- **ID-047 (lát 2):** lịch chạy đọc từ DB thay cho job BullMQ. Khác thấy được: bước hỏng được làm lại tới khi xong thay vì bỏ cuộc sau 3 lần; Redis mất dữ liệu trước giờ mở thì nạp lại thay vì mở một chiến dịch không ai vào được; dọn Redis hỏng thì nhịp sau dọn nốt; gọi người khỏi phòng chờ và phát vé là một lệnh nên process chết giữa chừng không làm ai mất chỗ.
- **ID-048 (lát 2):** Go khai thêm `orders.dlq` để giữ tin đơn hàng hỏng; Nest để broker bỏ.
- **ID-049 (lát 3):** thêm item và huỷ chiến dịch khoá dòng kho theo `sku_id` trước khi ghi, để không khoá chéo với đặt hàng.

### 10.2 Lỗi Nest giữ nguyên, ghi `docs/nest-bugs.md` ở lát có test khoá

- Sửa giờ sao cho bắt đầu ≥ kết thúc: DB chặn trước, nên ra 500 thay vì 400 như code định.
- Vé không bị tiêu nguyên tử: hai lượt mua song song khác khoá idempotency cùng dùng một vé (vẫn bị hạn mức chặn).
- Mua với SKU ngoài chiến dịch để lại một khoá `flash:stock:*` bằng 0 không có hạn, tới khi chiến dịch kết thúc.
- Process chết giữa Lua và transaction: suất bị giữ tới khi đối soát (bán hụt, không bán quá).
- Redis mất dữ liệu khi chiến dịch đang mở: chiến dịch ngừng bán tới giờ kết thúc.
- Số đo của chiến dịch đã kết thúc còn lại trên `/metrics` tới khi khởi động lại.
- Đơn flash sale có địa chỉ giao hàng rỗng.
- Đối soát khoá nhiều dòng kho không theo thứ tự SKU, nên có thể khoá chéo với checkout; Postgres huỷ một bên. Bộ chạy lịch của Go tự làm lại ở nhịp sau. Thao tác quản trị thì Go khoá theo thứ tự (ID-049).

Job BullMQ trùng id bị bỏ qua chứ không thay job cũ như comment của Nest (`flash-sale-campaign.service.ts:428-430`); ở Go lỗi này mất theo BullMQ.

## 11. Để người làm quyết

Tên file, hàm, metric; cách chia package con nếu `internal/flashsale` quá lớn; tên khoá Redis của nhịp phát vé; cách dừng process giữa chừng trong test.

## 12. Rủi ro

| Rủi ro | Xử lý |
|---|---|
| Khoá `FOR SHARE` ở mỗi lượt mua làm chậm lúc cao điểm | nhiều khoá SHARE không chặn nhau; đo trong bài 200 người, so với Nest trước khi sửa |
| Consumer trả kho sai ảnh hưởng mọi đơn thường | cắt riêng, có câu chốt kho trước và sau; replay cả đơn thường lẫn flash sale |
| Gói MessagePack lệch định dạng làm mất `checkout_ready` mà không báo lỗi: có vé nhưng không ai mua được | kiểm bằng pod và client thật ở lát 2, trước khi bộ chạy lịch của Go phát vé; vòng thật ở lát 4 mở trang bằng trình duyệt |
| Dev không có dữ liệu flash sale | chiến dịch thử ở lát 4; bằng chứng chính là replay và bài 200 người |
| Lùi về Nest khi đang có chiến dịch do Go hẹn | điều kiện lùi ở §6, ghi vào runbook |
