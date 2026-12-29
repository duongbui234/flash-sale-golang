# SP6 lát 2 — Thông báo và email (6 route, 2 worker) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go nhận trọn module thông báo của Nest `7919b98`: 6 route giống từng byte, và hai worker làm cho bảy loại thông báo đơn hàng tới được người nhận, đúng một lần.

**Architecture:** Package phẳng `internal/notification`. Mỗi tin là một transaction gồm dòng khử trùng, dòng `notifications` và dòng email; COMMIT xong mới phát socket. Email là hàng đợi nằm trong bảng `platform.email_delivery_logs`, một worker khác lấy ra gửi SMTP. `internal/platform/inbox` nhận thêm nhiều routing key cho một consumer.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, amqp091, go-redis, chi, `realtime.BoPhat`, `net/smtp`, `html/template`, `replaydiff`; Node `v24.15.0`; mailpit cho kiểm tra. Không thêm gói Go.

**Spec:** [`docs/superpowers/specs/2026-12-30-sp6-tat-nest-design.md`](../specs/2026-12-30-sp6-tat-nest-design.md) (§6 lát 2, §7.2, §7.3, §8, §10).

## Global Constraints

- Oracle: Nest `7919b98`, `backend/src/modules/notification`. Sáu route, tuỳ chọn, khử trùng và `REVIEW_REPLIED_BUYER` port nguyên hành vi, kể cả lỗi. Bảy loại đơn hàng theo bảng §7.2 của spec.
- Không đổi DDL. `routes.yaml` không đổi. Không chạm dev.
- Hàng đợi giữ nguyên tên, tham số, binding: `notifications.dispatch.q` trên `orders.events` (DLX `orders.dlx`), `notifications.dispatch.review.q` trên `review.events` (DLX `review.events.dlx`). Thêm đúng một binding: `flash-sale.order.placed`.
- `processed_events.consumer = "notification-dispatch"`, dùng chung với Nest.
- Socket: namespace `/notifications`, phòng `user:<id>`, gói giống Nest từng byte (kể cả `createdAt` kiểu ngày của MessagePack). Phát hỏng không làm hỏng tin.
- Không ghi địa chỉ email, tiêu đề, nội dung hay chữ trả lời của SMTP vào log.
- Env: `MAIL_FROM` (mặc định `no-reply@flash-sale.local`), `SMTP_HOST` (không mặc định), `SMTP_PORT` (mặc định 1025), `SMTP_USER`, `SMTP_PASS`. Bật `notification-email` mà thiếu `SMTP_HOST` thì không boot.
- Email: ≤ 8 cùng lúc, hạn 30 giây, giữ chỗ 2 phút, thử lại sau 5/10/20/40 giây, tối đa 5 lần.
- Cổng route: ≥ 100 cặp mỗi route, ≥ 5 cặp mỗi biến thể, 0 diff, so cả bảng và sự kiện.
- Mã: ID-056…063, NB-195…204. Mọi test chạy với `env.l2`.

| Route | Quyền | Status | Trả |
|---|---|---|---|
| `GET /notifications?cursor&limit&filter` | `notification:read` | 200 | `{items, nextCursor, unreadCount}` |
| `GET /notifications/unread-count` | `notification:read` | 200 | `{count}` |
| `PATCH /notifications/{id}/read` | `notification:update` | 204 | rỗng; phát `notification:read`, `notification:unread-count` |
| `PATCH /notifications/read-all` | `notification:update` | 200 | `{count}`; phát `notification:unread-count` 0 |
| `GET /me/notification-preferences` | `notification_preference:manage` | 200 | `{items}`, 17 loại × 3 kênh |
| `PATCH /me/notification-preferences` | `notification_preference:manage` | 200 | như trên, sau khi ghi |

## Chữ của bảy loại đơn hàng

`#` là `order_number`. `₫` đứng sau một dấu cách, số theo `toLocaleString('vi-VN')`.

| Loại | Tiêu đề | Nội dung | Tiêu đề email | Link |
|---|---|---|---|---|
| `ORDER_PLACED` | Đơn hàng #… đã đặt thành công | Cảm ơn bạn! Tổng tiền: … ₫. | [FlashSale] Đơn #… đã đặt | `/orders/{id}` |
| `SELLER_NEW_ORDER` | Đơn hàng mới #… | Tổng giá trị: … ₫ | không | `/dashboard/orders/{id}` |
| `ORDER_PAID` | Đã thanh toán đơn #… | Tổng tiền: … ₫ | [FlashSale] Đã thanh toán đơn #… | `/orders/{id}` |
| `ORDER_SHIPPED` | Đơn #… đang được giao | Mã vận đơn: …. (không có mã thì trống) | [FlashSale] Đơn #… đang được giao | `/orders/{id}` |
| `ORDER_DELIVERED` | Đơn #… đã giao | Cảm ơn bạn đã mua sắm! Nếu hài lòng, để lại đánh giá. | không | `/orders/{id}` |
| `ORDER_CANCELLED` | Đơn #… đã hủy | Lý do: … (không có lý do thì trống) | [FlashSale] Đơn #… đã hủy | `/orders/{id}` |
| `REFUND_APPROVED` | Hoàn tiền đơn #… | Số tiền: … ₫ đã được hoàn. | [FlashSale] Hoàn tiền đơn #… thành công | `/orders/{id}` |

Bảy loại này không còn chỗ nào hiện ngày (câu "Dự kiến giao ngày" đã bỏ), nên chỉ phải so chữ tiền với `Intl` của Node.

## Review Focus

1. **Mất hay lặp thông báo khi process chết:** `kill -9` lúc đang xử lý, broker giao lại → mỗi người đúng một dòng cho mỗi sự kiện → Task 4 (`TestPhanPhat_ChetOTungBuoc_DungMotLan`), Task 6 (kill thật).
2. **SMTP treo, không trả lời:** một máy chủ nhận kết nối rồi im lặng không được chặn các email khác quá 30 giây, không giữ dòng mãi → Task 5 (`TestThu_MayChuIm_HetHan`).
3. **Chữ khách gõ chứa HTML, xuống dòng, emoji, 500 ký tự:** trong app hiện đúng chữ, email không bị chèn thẻ, header không bị chèn dòng → Task 3 (`TestNoiDung_ChuKhachGo`), Task 5 (`TestDungThu_KhongChenHeader`).
4. **Người đã ẩn danh hay đã mất dữ liệu:** đơn không còn, không có người mua, email giả → không nổ, không Nack, không gửi thư → Task 4 (`TestPhanPhat_KhongCoNguoiNhan`).
5. **Hai tin cùng một người chạy song song, hay cùng một tin tới cả Go lẫn Nest:** không deadlock, đúng một dòng, số chưa đọc cuối cùng đúng → Task 4 (`TestPhanPhat_SongSong_MotNguoi`).

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/platform/inbox/{inbox,chay}.go` | `Consumer.RoutingKeys`, `HandlerTin`, `Tin`, `TinNhanDen.RoutingKey` |
| `internal/platform/realtime/msgpack.go` | mã hoá thêm `time.Time`, `bool`, `nil` |
| `internal/platform/config/config.go`, `internal/platform/worker/worker.go` | 5 biến email, 2 tên worker |
| `internal/notification/loai.go` | 17 loại, 3 kênh, mặc định bật tắt |
| `internal/notification/{module,handler,dto,service,tuychon}.go` | sáu route |
| `internal/notification/{tien,noidung,noidung_thu}.go`, `mau/*.html` | chữ, link, lý do huỷ, HTML email |
| `internal/notification/{consumer,phanphat}.go` | hai consumer; một tin thành các dòng và sự kiện |
| `internal/notification/{jobs,smtp}.go` | worker gửi thư; dựng và gửi một thư |
| `db/query/notification/notification_{route,phanphat,thu}.sql` | mọi câu SQL; `phanphat` có header `cross-read` |
| `cmd/api/wire_notification.go` | nối route và hai worker; `wire.go`, `wire_workers.go` mỗi file vài dòng |
| `scripts/probe/{p-offline,p-offline-worker,sinh-muc-sp4a}.mjs`, `scripts/probe/{sinh-muc-6l2,p-tien-vi}.mjs`, `test/testdb/seed/thong-bao.*`, `test/shadow/replaydiff/kichban6l2.go`, `cmd/api/replaydiff_sp6l2_test.go` | cổng replay |
| `scripts/vong-thong-bao-6l2.mjs` | vòng đời hai đơn và `kill -9` trên stack tạm |

`db/ownership.yaml`: thêm `notification` vào `readers` của `trading.orders`, `catalog.shops` (`iam.users` đã có).

---

### Task 1: Inbox nhận nhiều routing key

**Files:** Modify `internal/platform/inbox/{inbox,chay}.go`, `test/shadow/replaydiff/worker.go` (`TinNhanDenCua` chuyển `RoutingKey`). Test `inbox_test.go`, `inbox_integration_test.go`.

**Interfaces — Produces:**

```go
// Consumer thêm:
RoutingKeys []string // khác rỗng ⇒ bind từng khoá theo thứ tự, thay RoutingKey
// HandlerTin thay Handler, HandlerSau khi handler cần biết routing key hay eventId.
HandlerTin func(ctx context.Context, tx pgx.Tx, t Tin) (sau func(context.Context), err error)

type Tin struct {
	EventID    string // như EventID; "" khi tin không có
	RoutingKey string // header x-routing-key nếu là chuỗi, không thì của delivery; "" khi không có
	Body       []byte
}
// TinNhanDen thêm RoutingKey string (d.RoutingKey của delivery)
func RoutingKeyCua(m TinNhanDen) string
```

- [ ] **Step 1: Test hỏng.** `TestRoutingKeyCua` (header chuỗi, header rỗng, header số, không header), `TestKhaiVaConsume_NhieuKhoa` (kenhGhi: đủ `QueueBind` theo thứ tự, trước `Consume`; consumer một khoá vẫn đúng một bind), `TestXuLy_HandlerTin` (nhận EventID và RoutingKey, `sau` chạy sau COMMIT, lỗi thì `sau` không chạy).
- [ ] **Step 2:** `go test ./internal/platform/inbox/ -count=1` → FAIL biên dịch.
- [ ] **Step 3:** Viết. Trong `XuLy`: `c.HandlerTin` ưu tiên, rồi `HandlerSau`, rồi `Handler`. `khaiVaConsume` lặp qua khoá.
- [ ] **Step 4: Integration** `TestInbox_NhieuKhoa_BrokerThat`: queue tạm, hai khoá, gửi ba tin (hai khoá đã bind, một khoá lạ) → handler thấy đúng hai tin kèm khoá.
- [ ] **Step 5:** PASS cả bộ cũ. Commit `feat(sp6): inbox nhận nhiều routing key`.

### Task 2: Sáu route

**Files:** `internal/notification/{loai,module,handler,dto,service,tuychon}.go`, `db/query/notification/notification_route.sql`, `sqlc.yaml`, `cmd/api/{wire.go,wire_notification.go}`, bộ replay `thong-bao`.

**Interfaces — Produces:**

```go
type Deps struct {
	DB *pgxpool.Pool; Guards guard.Set; Phat phat; Env string; Now func() time.Time; Logger *slog.Logger
}
type phat interface{ Phat(ctx context.Context, nsp string, ds ...realtime.SuKien) }
func New(d Deps) *Module
func (m *Module) Mount(r chi.Router)

var loaiTatCa, kenhTatCa []string           // thứ tự Object.values của Prisma
func macDinhBat(loai, kenh string) bool     // false: FLASH_SALE_REMINDER/EMAIL, REVIEW_REMINDER/EMAIL
func skMoi(uid string, tb ThongBaoSocket) realtime.SuKien
func skSoChuaDoc(uid string, n int64) realtime.SuKien
func skDaDoc(uid, id string) realtime.SuKien
```

- [ ] **Step 1: Chụp Nest.** Thêm module `thong-bao` vào `p-offline.mjs` (controller, service thật; gateway thật với server giả ghi `kich:pub`), seed `thong-bao.sql`. Chụp rồi ghi kết quả vào `l2.md`: thứ tự khoá của một item; cursor không tồn tại, của người khác, của dòng đã đọc khi `filter=unread`; thân `[]`, `{"items":[[]]}`, 51 item; hai item trùng khoá trái giá trị; id viết hoa.
- [ ] **Step 2: Corpus DTO** `testdata/dto.jsonl` bằng `p-dto.mjs` cho `ListNotificationsQueryDto`, `UpdatePreferencesDto` (lồng `PreferenceItemDto`). Test hỏng `TestSchema_KhopCorpusNode`.
- [ ] **Step 3:** Viết schema → PASS.
- [ ] **Step 4: Test hỏng** `TestDanhSach_PhanTrang` (đi hết trang không sót, không lặp; `created_at` trùng nhau), `TestDocMot_*`, `TestTuyChon_*` (bằng mặc định thì xoá dòng, khác thì ghi), trên DB thật.
- [ ] **Step 5:** Viết SQL, service, handler, mount → PASS. `test/arch`, test bảng route, test hợp đồng guard xanh.
- [ ] **Step 6: Replay** `TestReplaydiff_6l2` ≥ 100 cặp mỗi route, 0 diff; bảng `platform.notifications`, `platform.notification_preferences`; chuỗi 429 từng route, chuỗi đọc rồi đọc lại, đọc hết rồi đếm.
- [ ] **Step 7:** Commit `feat(sp6): sáu route thông báo`.

### Task 3: Nội dung

**Files:** `internal/notification/{tien,noidung,noidung_thu}.go`, `mau/*.html`, `testdata/tien-vi.jsonl`, `scripts/probe/p-tien-vi.mjs`.

**Interfaces — Produces:**

```go
func tienVi(s string) string // formatVnd: "1.234.567 ₫"; không phải số hữu hạn ⇒ giữ chuỗi

type donHang struct{ ID, SoDon, TongTien string; NguoiMua, ChuShop string } // "" ⇒ không có
type noiDung struct {
	Loai, NguoiNhan, TieuDe, NoiDung string
	Metadata realtime.Doi
	Thu      *thuMau // nil ⇒ loại không có email
}
type thuMau struct{ TieuDe string; mau string; duLieu any }
func (t thuMau) HTML(frontendURL string) (string, error)
func soanDon(khoa string, than jsbody.Value, d donHang) []noiDung // [] ⇒ khoá không phải nhóm đơn
func lyDoHuy(lyDo, nguoiDoi, nguoiMua string) string
```

- [ ] **Step 1: Corpus tiền** từ `Number(x).toLocaleString('vi-VN')` của Node: 0, số nguyên, 1 tới 4 chữ số lẻ, các mốc làm tròn `.0005`, `1.0005`, âm, 15 chữ số, `1e21`, chuỗi rác, rỗng.
- [ ] **Step 2: Test hỏng** `TestTienVi_KhopNode`, `TestNoiDung_BayLoai` (khoá nguyên chữ cả bảng trên, người nhận, metadata, link), `TestLyDoHuy`, `TestNoiDung_ChuKhachGo`, `TestThu_NamMau` (HTML năm loại: số đơn, tiền, nút trỏ `FRONTEND_URL/orders/{id}` đủ id, link cài đặt), `TestNoiDung_ChuShopTuMua` (chỉ bản người mua).
- [ ] **Step 3:** FAIL → viết → PASS. Commit `feat(sp6): nội dung thông báo và email`.

### Task 4: Worker `notification-dispatch`

**Files:** `internal/notification/{consumer,phanphat}.go`, `db/query/notification/notification_phanphat.sql`, `db/ownership.yaml`, `internal/platform/{worker/worker.go,realtime/msgpack.go}`, `cmd/api/{wire_notification,wire_workers}.go`, mục `worker-notification-dispatch` của bộ replay.

**Interfaces — Produces:**

```go
type DepsPhanPhat struct {
	DB *pgxpool.Pool; Phat phat; FrontendURL string; Now func() time.Time; Logger *slog.Logger
}
func Consumers(d DepsPhanPhat) []inbox.Consumer // đúng hai consumer
```

Một tin: khoá → nội dung → với mỗi người nhận: đọc tuỳ chọn → `IN_APP` bật thì ghi `notifications` (`ON CONFLICT (event_id, user_id) DO NOTHING`, trùng thì đọc dòng cũ) → email bật và địa chỉ dùng được thì ghi `email_delivery_logs` (`QUEUED`, `html`, `next_attempt_at = now`). Sau COMMIT: đếm chưa đọc rồi phát.

- [ ] **Step 1: Test hỏng MessagePack:** thêm ngày (ms = 0, ms lẻ, âm, sau 2106), `true`, `false`, `null` vào `p-msgpack.mjs`; `TestMaHoa_KhopNotepack` đỏ → viết → xanh.
- [ ] **Step 2: Test hỏng** `TestPhanPhat_BayLoai` (tin thật qua `inbox.XuLy`, so dòng và sự kiện), `TestPhanPhat_TuyChon` (8 tổ hợp kênh), `TestPhanPhat_KhongCoNguoiNhan`, `TestPhanPhat_GuiLai_MotLan`, `TestPhanPhat_ChetOTungBuoc_DungMotLan` (cho hỏng ở từng câu SQL và ở COMMIT, rồi gửi lại), `TestPhanPhat_SongSong_MotNguoi`, `TestPhanPhat_RedisHong_VanAck`, `TestConsumers_KhopNest` (tên, tham số, khoá).
- [ ] **Step 3:** FAIL → viết → PASS.
- [ ] **Step 4: Replay với consumer thật của Nest** (gateway thật qua redis-adapter thật): `review.replied` × tuỳ chọn × thân lạ, khử trùng (`x-event-id` hai lần, chỉ `messageId`, không id), khoá lạ, thiếu khoá, các loại không có người nhận. ≥ 100 cặp, ≥ 5 mỗi biến thể, 0 diff, so cả gói Socket.IO.
- [ ] **Step 5:** `worker_test.go`, `wire_workers_test.go` có tên mới. Commit `feat(sp6): worker notification-dispatch`.

### Task 5: Worker `notification-email`

**Files:** `internal/notification/{jobs,smtp}.go`, `db/query/notification/notification_thu.sql`, `internal/platform/config/config.go`, `.env.example`, `cmd/api/wire_notification.go`.

**Interfaces — Produces:**

```go
type SMTP struct{ Host string; Port int; User, Pass, From string }
type DepsThu struct {
	DB *pgxpool.Pool; SMTP SMTP; Now func() time.Time; Logger *slog.Logger
	Han, NhipHoi time.Duration // 0 ⇒ 30 giây, 1 giây
}
func NewGuiThu(d DepsThu) (*GuiThu, error)                       // thiếu Host, From hỏng ⇒ lỗi
func (g *GuiThu) Worker(drain *lifecycle.DrainTracker) worker.Worker
func (g *GuiThu) motLuot(ctx context.Context) (int, error)       // lấy tới hạn, giao cho goroutine
```

Lấy việc: `WITH chon AS MATERIALIZED (SELECT id … FOR UPDATE SKIP LOCKED LIMIT n) UPDATE …` trong một câu, `n` = số chỗ còn trống. Ghi "xong" không cần đúng lượt; ghi "hỏng" chỉ khi `attempts` còn đúng lượt của mình.

- [ ] **Step 1: Test hỏng cấu hình** `TestLoad_Email` (mặc định, cổng hỏng), `TestTaoNotificationEmail_ThieuHost_KhongBoot`.
- [ ] **Step 2: Test hỏng gửi thư** với máy chủ SMTP giả trong process: `TestDungThu` (header, `Message-ID` cố định theo id, UTF-8 đọc lại đúng), `TestDungThu_KhongChenHeader`, `TestThu_DangNhap` (AUTH chỉ qua TLS), `TestThu_MayChuIm_HetHan`, `TestThu_LogKhongCoDiaChi`.
- [ ] **Step 3: Test hỏng vòng gửi:** `TestGuiThu_LichThuLai` (5/10/20/40 rồi `FAILED`, còn `html`), `TestGuiThu_Xong_XoaNoiDung`, `TestGuiThu_ChetGiuaChung` (giữ chỗ 2 phút, đủ 5 lần thì `FAILED` không gửi), `TestGuiThu_HaiWorker_KhongGuiDoi`, `TestGuiThu_ToiDa8`, `TestGuiThu_KhongDungDongNest`, `TestGuiThu_TatMay_ChoThuDangGui`.
- [ ] **Step 4:** FAIL → viết → PASS.
- [ ] **Step 5: Mailpit thật** `TestGuiThu_Mailpit` (bỏ qua khi thiếu `MAILPIT_SMTP`, `MAILPIT_API`): năm loại, đọc lại qua API, so tiêu đề, người nhận, chữ, link, `Message-ID`.
- [ ] **Step 6:** Commit `feat(sp6): worker notification-email`.

### Task 6: Stack tạm: vòng đời, kill, SMTP sập

**Files:** Create `scripts/vong-thong-bao-6l2.mjs`.

- [ ] **Step 1:** Script tự tạo DB thử trên `sp6t2-pg`, vhost riêng trên `sp6t2-rabbit`, chạy binary thật (build ra thư mục tạm) với các worker cần, và mailpit `sp6t2-mailpit`. Từ chối mọi cổng của dev.
- [ ] **Step 2: Vòng đời:** đơn thường (đặt → trả tiền → xác nhận → giao → nhận), đơn thường bị huỷ, đơn hoàn tiền, đơn flash sale, đơn quá hạn. So: từng người nhận đúng tập thông báo, đúng số đơn, link đúng dạng, email đúng bộ, mỗi thứ đúng một lần.
- [ ] **Step 3: Kill:** bơm 300 sự kiện, `kill -9` rồi bật lại nhiều lần giữa chừng, phát lại toàn bộ tin → mỗi (sự kiện, người) đúng một dòng và một dòng email; hàng đợi và DLQ rỗng.
- [ ] **Step 4: SMTP:** dừng mailpit 1 phút rồi bật → mọi email tới. Dừng lâu hơn 75 giây → `FAILED`, còn `html`.
- [ ] **Step 5:** Commit `test(sp6): vòng đời thông báo trên stack tạm`.

### Task 7: Sổ và runbook

- [ ] **Step 1:** `ID-056` nội dung nhóm đơn hàng; `ID-057` email qua bảng, chung transaction, không SendGrid; `NB-195…` theo §10 và những gì Task 2 chụp được; NB-170 ghi đã đóng.
- [ ] **Step 2:** `docs/runbook-sp6-lat2.md`: điều kiện, SMTP cho dev, thay binary, smoke, cắt 6 route, cắt worker theo §6, kiểm sau, lùi. Mọi lệnh ghi dev có chữ **GHI DEV**. Thêm lát `6l2` vào `scripts/smoke-sp3.sh`.
- [ ] **Step 3:** Commit `docs(sp6): sổ và runbook lát 2`.

### Task 8: Cổng cuối

- [ ] `make test`, `make lint`, `make sqlc-drift`, `kiemint.sh 2`, `TestReplaydiff_6l2`, `TestReplayWorker/notification-dispatch` xanh trên commit cuối. Dọn `sp6t2-mailpit` và tiến trình thử. Ghi `l2.md`.
