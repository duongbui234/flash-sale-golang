# SP5 lát 4 — Người mua flash sale (3 route) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go nhận `queue/join`, `queue/position` và `purchase` của Nest `b3212fc`, 0 diff trên replaydiff. 200 người mua cùng lúc 50 suất thì đúng 50 đơn, kho không lệch, kể cả khi nửa số người đi Go, nửa đi Nest.

**Architecture:** Thêm vào `internal/flashsale` đường người mua. Phòng chờ chỉ đụng Redis. Mua đi đúng thứ tự của Nest: công tắc → cấu hình trong Redis → vé → `flash_purchase.lua` → một transaction tạo đơn → trả suất bằng `flash_compensate.lua` nếu transaction hỏng. Vé, hàng chờ, suất, hạn mức và khoá idempotency dùng chung với Nest, nên hai bên chạy lẫn được.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, go-redis, `shopspring/decimal`, chi, `idempotency`, `outbox`, `realtime`, `featureflag`, `jsbody`/`jsquery`, `replaydiff`; Node `v24.15.0`. Không thêm gói Go.

**Spec:** [`docs/superpowers/specs/2026-12-26-sp5-flash-sale-design.md`](../specs/2026-12-26-sp5-flash-sale-design.md) (§6 lát 4, §7.3, §7.4, §8, §9, §10). Đây là lát cuối của SP5.

## Global Constraints

- Oracle: Nest `b3212fc`, `backend/src/modules/flash-sale/{order,queue,dto}` và `modules/idempotency`. Port nguyên hành vi, kể cả lỗi. Sai khác cố ý: chỉ hai mục ở "Cần chủ dự án quyết".
- Không đổi DDL. `routes.yaml` không đổi trong Task 0–5.
- Khoá Redis, hai file `.lua` (cùng SHA), endpoint idempotency `POST /api/v1/flash-sale/campaigns/:id/purchase` giống Nest từng ký tự.
- **Không lệnh ghi Redis nào được gửi lại:** đường mua dùng client `appredis.NewNgam` (`routerDeps.RedisNgam`). Client thường của go-redis gửi lại 3 lần, `DECRBY` hai lần là mất suất.
- **Sau khi Lua trừ suất, không gì được cắt ngang:** route bọc `guard.KhongHuyCtx`; tắt process thì chờ lượt mua đang chạy xong.
- `campaignId`, `skuId` giữ đúng chữ khách gửi khi ghép khoá Redis, thân outbox, `skuInfo` và thông điệp.
- Thứ tự khoá trong transaction: chiến dịch (`FOR SHARE`) → item → kho.
- Giới hạn lượt theo user và path: `join`, `purchase` 5 lượt/10 giây; `position` 30 lượt/10 giây.
- Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff, so cả bảng, khoá Redis và sự kiện. Chạy trên hạ tầng tạm.
- `RUN_CROSS_BACKEND=0` khi gọi `go test` thẳng. Không `go run ./cmd/api`. Không commit ba file đang có thay đổi của chủ dự án.

| Route | Guard thêm sau JWT | Status | Trả về |
|---|---|---|---|
| `POST …/{id}/queue/join` | quyền `flash-sale:join` | 201 | `{position, estimatedWaitSeconds}` |
| `GET …/{id}/queue/position` | không đòi quyền | 200 | `IN_QUEUE` + hai số trên, `CHECKOUT_READY` hay `NOT_IN_QUEUE` |
| `POST …/{id}/purchase` | quyền `flash-sale:purchase`, `Idempotency-Key` bắt buộc | 201 | đơn `PENDING` kèm `items` |

Công tắc `flash_sale_kill_switch` chỉ chặn `purchase`, không chặn phòng chờ.

## Thứ tự kiểm khi mua (lỗi đầu tiên thắng)

| # | Điều kiện | Trả | Có trả suất |
|---|---|---|---|
| 1 | guard toàn cục, rồi quyền | 401, 429, 403 | |
| 2 | thiếu khoá, khoá đang chạy, khoá dùng cho thân khác; khoá đã xong thì phát lại đơn cũ | 400, 409, 422, 201 | |
| 3 | `id` không phải UUID, thân sai (thứ tự hai lỗi này: Task 0) | 400 | |
| 4 | công tắc tắt hay không có cờ | 503 | |
| 5 | Redis không có cấu hình | 404 `FLASH_SALE_CAMPAIGN_NOT_FOUND` | |
| 6 | trạng thái ≠ `ACTIVE`; ngoài giờ | 400 `…_NOT_ACTIVE`, `…_TIME_BOUND` | |
| 7 | không có vé | 400 `FLASH_SALE_CHECKOUT_TOKEN_MISSING` | |
| 8 | Lua trả −3, −2, −1 | 400 `…_NOT_ACTIVE`, 409 `…_USER_LIMIT_EXCEEDED`, 409 `…_OUT_OF_STOCK` | Lua không trừ |
| 9 | trong transaction, chiến dịch đã đóng | 400 `…_NOT_ACTIVE`, phát `order_result` thất bại | **không** (đối soát tính theo đơn thật) |
| 10 | transaction hỏng vì bất cứ lý do khác | 500 `FLASH_SALE_ORDER_DB_FAIL`, phát `order_result` thất bại | **có**, nếu cấu hình trong Redis còn |
| 11 | COMMIT xong | xoá vé (lỗi thì bỏ qua), phát `order_result` thành công, 201 | |

Transaction: khoá chiến dịch và kiểm lại `ACTIVE` → đọc item kèm SKU, sản phẩm, shop → tạo đơn `FS-<ngày UTC>-<6 hex>` và dòng hàng (`skuInfo.source = 'flash-sale'`, địa chỉ `{}`, VND, ship 0, `group_id` mới) → cộng `sold_count` → chuyển suất từ `reserved` sang `sold` → outbox `inventory.changed` rồi `flash-sale.order.placed`.

## Review Focus

1. **Bán quá:** dồn dập, hai backend chung Redis, mua đúng giờ kết thúc → số đơn không bao giờ vượt số suất, không số nào âm → Task 4.
2. **Mất suất:** transaction hỏng thì suất và hạn mức trở lại đúng; Redis mất trả lời thì không trừ hai lần → Task 3.
3. **Một khoá, một đơn:** bấm đúp, gửi lại sau khi mất mạng, gửi lại sang backend kia đều ra cùng một đơn → Task 3, 4.
4. **Người mua thấy hộp mua và thấy đơn:** vé do Go phát đi qua proxy tới trình duyệt; đơn trả tiền được → Task 0 mục 9, Task 4, vòng thật.
5. **Trang hiện tại không thấy khác:** mã lỗi, thông điệp, trường kèm theo, dạng đơn giống từng byte → Task 2, 3 replay.

## Cần chủ dự án quyết

Duyệt cùng plan này. Cả hai chỉ khác Nest khi có sự cố hay khi sửa cờ thẳng trong DB.

| # | Việc | Nest | Đề xuất cho Go | Nếu không chọn |
|---|---|---|---|---|
| 1 | **ID-050 (mới):** Redis mất trả lời giữa lúc mua | ioredis bật `autoResendUnfulfilledCommands`: nối lại thì gửi lại `EVALSHA`, có thể trừ suất và hạn mức hai lần | không gửi lại, trả 500. Lệnh đã chạy ở Redis thì suất đó bị giữ tới khi đối soát, người mua hết lượt cho SKU đó. **Khuyên chọn** | gửi lại như Nest: một lần rớt mạng có thể mất hai suất cho một đơn |
| 2 | **ID-051 (mới):** đọc công tắc | cache trong process 30 giây và trong Redis 60 giây, bật/tắt qua API thì xoá cache ngay | đọc thẳng DB mỗi lượt mua, một câu theo khoá chính. **Khuyên chọn** | port cả cache hai tầng và pub/sub vào Go |

**Lỗi của Nest sẽ giữ nguyên**, trừ khi chủ dự án muốn sửa ở Nest trước (Task 0 xác nhận từng dòng, Task 5 ghi NB):

- Vé không bị tiêu nguyên tử: hai lượt mua song song khác khoá cùng dùng một vé, chỉ hạn mức chặn lại.
- Đang giữ vé vẫn vào lại phòng chờ được và nhận thêm vé.
- SKU ngoài chiến dịch (kể cả `skuId` viết hoa) trả "hết hàng" và để lại một khoá suất bằng 0 không hạn.
- Lua trả −3 thì câu lỗi là "đang ở trạng thái ACTIVE".
- Endpoint idempotency không chứa id chiến dịch: cùng khoá, cùng thân, gọi sang chiến dịch khác thì nhận lại đơn cũ.
- Process chết giữa Lua và transaction: suất bị giữ tới khi đối soát (bán hụt).
- Đơn flash sale có địa chỉ giao hàng rỗng (việc frontend, spec §9 mục 3).

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/flashsale/phongcho.go` | vào phòng chờ, hỏi vị trí |
| `internal/flashsale/mua.go` | thứ tự kiểm, Lua, transaction, trả suất, `order_result` |
| `internal/flashsale/mua_dto.go`, `handler_mua.go` | schema thân, dạng đơn (dùng `order.Don[order.Dong]`), ba handler, mã lỗi mới |
| `internal/flashsale/module.go` | `Deps` thêm `RedisMua`, `Phat`, `Idem`, `Co`, `NhomDon`, `Ngau3` |
| `internal/featureflag` | hàm đánh giá một cờ cho một user, dùng lại `danhGia` |
| `db/query/flashsale/flashsale_mua.sql` | khoá `FOR SHARE`, đọc item kèm SKU/sản phẩm/shop (`cross-read`), tạo đơn, dòng hàng |
| `cmd/api/wire_flashsale.go` | nối `Deps` mới |
| `scripts/probe/{p-offline,sinh-muc-5l4}.mjs`, `test/shadow/replaydiff/kichban5l4.go`, `test/testdb/seed/flash-mua.{sql,redis.json}`, `cmd/api/{replaydiff_sp5,mua_xuyen}_test.go` | cổng replay, hai backend chung DB và Redis |

`db/ownership.yaml` đã cho `flashsale` INSERT `trading.orders`, `trading.order_items` và ghi cột kho. ADR-004 cho `flashsale → trading, featureflag`. `test/arch` báo thiếu thì thêm kèm dòng nguồn.

---

### Task 0: Mốc và chụp hành vi

- [ ] **Step 1:** `git -C ../flash-sale log -1 --format=%h` → `b3212fc`, `backend/dist` mới hơn commit đó. `make test`, `make lint` xanh. Ghi SHA mốc.
- [ ] **Step 2: Chụp từ Nest thật** (app offline, hạ tầng tạm), ghi vào `.superpowers/sdd/2026-12-29-sp5-lat4-nguoi-mua/progress.md`. Không đoán mục nào:

| # | Câu hỏi |
|---|---|
| 1 | hai lỗi cùng lúc: CSRF, quyền, rate limit, thiếu khoá, `id` sai, thân sai — lỗi nào thắng |
| 2 | `USER`, `SELLER`, `ADMIN` được gì ở ba route |
| 3 | byte của đơn 201: thứ tự khoá, chuỗi tiền (`99000` hay `99000.0000`), `skuInfo.attributes`, ngày; thân và status khi phát lại theo khoá |
| 4 | id đơn và id dòng hàng do Prisma sinh hay do `DEFAULT` của DB (quyết cách làm replay tất định) |
| 5 | thân của `order_result`, `queue_position`; lượt nào không phát |
| 6 | `estimatedWaitSeconds` khi lô lớn, nhịp lẻ, mất cấu hình |
| 7 | thân lỗi 404, 503, 500 đúng từng trường |
| 8 | `quantity` là `"1"`, `1.0`, `true`, 0, 101; `skuId` viết hoa, không phải UUID |
| 9 | client Socket.IO nối **qua proxy** có nâng lên WebSocket và nhận `checkout_ready` do Go phát không (frontend lấy địa chỉ socket từ `API_URL`) |

Mục 9 hỏng thì **DỪNG** và báo: cắt proxy không đủ cho người mua.

### Task 1: Thân request, công tắc, dạng đơn

**Interfaces — Produces:**

```go
// featureflag
func NewDanhGia(db *pgxpool.Pool, log *slog.Logger) *DanhGia
func (d *DanhGia) Bat(ctx context.Context, ten, userID string) bool // không có cờ hay PG lỗi ⇒ false

// flashsale
type Mua struct { SkuID string; SoLuong int32 } // SkuID đúng chữ khách gửi
```

- [ ] **Step 1: Corpus** bằng `p-dto.mjs` trên `PlaceFlashSaleOrderDto` thật: mọi trường × vắng, `null`, sai kiểu, biên dưới, biên trên, trường lạ, thân không phải object.
- [ ] **Step 2: Test hỏng** `TestSchemaMua_KhopCorpusNode`, `TestDanhGia_KhopNest` (bật/tắt, phần trăm 0/50/100, danh sách user, không có cờ; so với `evaluateFlag` của dist).
- [ ] **Step 3:** FAIL → viết → PASS.

### Task 2: Phòng chờ

**Interfaces — Produces:**

```go
func (s *muaHang) VaoHang(ctx context.Context, cd string, uid uuid.UUID) (ViTri, error)
func (s *muaHang) ViTri(ctx context.Context, cd string, uid uuid.UUID) (TrangThaiCho, error)
func uocCho(viTri int64, lo, nhipMs int32) int64 // ceil(ceil(viTri / max(1, lo)) * nhipMs / 1000)
```

`join`: cấu hình → `ACTIVE` → trong giờ → `ZADD NX <ms> <uid>` → `ZRANK`; không còn hạng ⇒ 400 `FLASH_SALE_QUEUE_RACE`. `position`: có hạng ⇒ `IN_QUEUE` (mất cấu hình thì chờ = hạng × 5); không hạng mà có vé ⇒ `CHECKOUT_READY`; còn lại `NOT_IN_QUEUE`.

- [ ] **Step 1: Test hỏng** (Redis DB 15) `TestVaoHang` (mọi trạng thái, biên giờ ±1 ms, vào hai lần giữ nguyên chỗ), `TestViTri`, `TestUocCho_KhopNode`, `TestHang_GoVaNhipPhatVe` (vào hàng qua route rồi `Lich.PhatVe` thật phát vé).
- [ ] **Step 2:** FAIL → viết → PASS. Test bảng route và `test/arch` xanh.
- [ ] **Step 3: Replay** hai route, so cả ZSET và TTL. 0 diff.

### Task 3: Mua

**Interfaces — Produces:**

```go
func (s *muaHang) Mua(ctx context.Context, cd string, uid uuid.UUID, in Mua) (*order.Don[order.Dong], error)
```

- [ ] **Step 1: Test hỏng** (DB + Redis) cho **từng dòng** của bảng thứ tự kiểm; mỗi ca lỗi kiểm suất, hạn mức, vé, đơn, kho, outbox. Thêm:
  - `TestMua_TxHong_TraSuat` (ép lỗi ở từng câu ghi của transaction): suất, hạn mức về như cũ, vé còn, 500.
  - `TestMua_DongGiuaChung_KhongTra`: chiến dịch sang `ENDED` sau Lua.
  - `TestMua_MatCauHinh_KhongTra`, `TestMua_TraSuatHong` (Redis chết lúc trả: vẫn 500, có log).
  - `TestMua_RedisMatTraLoi_GuiMotLan`: proxy TCP cắt trả lời, đếm đúng một `EVALSHA` (ID-050).
  - `TestMua_ClientNgat_VanXong`, `TestMua_BamDup` (một khoá, 20 lượt song song: một đơn), `TestMua_XongHongThiNha`.
- [ ] **Step 2:** FAIL → viết → PASS.
- [ ] **Step 3: Mục replay `flash-mua`** trong `p-offline.mjs`: controller, service, interceptor idempotency, outbox, cờ thật; gateway thật với server là bộ ghi. Cố định `randomUUID` và `randomBytes(3)` của `flash-sale-order.service` như đã làm cho checkout. So bảng `orders`, `order_items`, `order_status_histories`, `flash_sale_items`, `inventories`, `outbox_events`, `idempotency_keys`, khoá Redis và sự kiện.
- [ ] **Step 4: Biến thể:** mọi dòng bảng thứ tự kiểm, giá lẻ phần nghìn đã có trong DB, số lượng bằng hạn mức và hơn một, suất còn đúng bằng và kém một, mua hai lần tới hạn mức, phát lại khoá (cả sau lỗi), id hoa. Chuỗi trọn vòng vào hàng → phát vé → mua → phát lại. 0 diff, ≥ 100 cặp.
- [ ] **Step 5: Đột biến ≥ 15 chỗ:** đổi thứ tự công tắc và cấu hình, bỏ kiểm vé, bỏ từng kiểm giờ, bỏ `FOR SHARE`, bỏ kiểm lại `ACTIVE`, trả suất khi chiến dịch đã đóng, không trả khi tx hỏng, đổi chỗ `reserved`/`sold`, bỏ từng sự kiện, không xoá vé, xoá vé khi lỗi, client có gửi lại ⇒ đều đỏ.

### Task 4: Dồn dập và đi hết vòng đời (tiêu chí xong SP5, spec §8)

**Files:** `internal/flashsale/mua_dua_integration_test.go`, `cmd/api/mua_xuyen_test.go`

- [ ] **Step 1:** `TestMua_200Nguoi50Suat`: 200 tài khoản vào hàng, phát vé, mua cùng lúc; đúng 50 đơn, Redis còn 0, 150 lượt 409, không lượt 500, không số nào âm. 20 vòng.
- [ ] **Step 2:** `TestMua_GoVaNest` (bật bằng `RUN_REPLAYDIFF=1`): như trên, nửa số người đi Go, nửa đi Nest, chung DB và Redis; thêm lượt phát lại khoá chéo backend.
- [ ] **Step 3:** `TestMua_DungGioKetThuc`: mua dồn dập trong lúc bộ chạy lịch thật đối soát, 100 vòng. Số đã bán bằng số đơn chưa huỷ, tổng ba số kho không đổi, không đơn nào tạo sau khi đã đóng.
- [ ] **Step 4:** `TestMua_HetHanRoiNguoiKhacMua`: đơn bị cron `order-expiry` huỷ → consumer `stock-reservation` thật trả suất → người khác mua được; tổng không vượt số cấp.
- [ ] **Step 5:** `TestMua_TraTienDuoc`: `POST /payments` với `groupId` của đơn → IPN cổng MOCK → `PAID` → xác nhận, giao, nhận. `GET /orders/{id}` đọc được đơn địa chỉ rỗng.
- [ ] **Step 6: Đo** thời gian mua p50/p99 của Go và Nest ở bài 200 người (cùng máy, cùng cỡ pool), ghi vào ledger. Go chậm hơn Nest rõ rệt thì báo trước khi cắt.

### Task 5: Cổng cuối, sổ, smoke, runbook

- [ ] **Step 1: Cổng cuối.** `make lint`, `make test`, `make sqlc-drift`, test tích hợp cả bộ trên hạ tầng riêng, `TestReplaydiff_5l4`, hồi quy `5l1`, `5l3`, checkout (`p-offline` đã đổi) và replay ba worker; gói `flashsale` chạy thêm `-race` và trên Postgres Debian như CI.
- [ ] **Step 2:** Đọc lại toàn bộ diff theo Review Focus; sửa một lượt, mỗi sửa có test đỏ trước.
- [ ] **Step 3:** **DỪNG**, xin duyệt commit: `feat(sp5): phòng chờ và mua flash sale`, `test(sp5): replay, dồn dập và vòng đời đơn flash sale`.
- [ ] **Step 4: Sổ.** `ID-050`, `ID-051` theo quyết định; NB từ `NB-180`, mỗi dòng có test khoá.
- [ ] **Step 5: Smoke và script.** `scripts/smoke-sp3.sh 5l4` không tạo đơn: 401, 403 CSRF, 403 quyền, 400 thiếu khoá, 400 thân sai, 404 chiến dịch không có (lượt 404 ghi rồi xoá một dòng `idempotency_keys`). `scripts/vong-chien-dich-5l2.mjs` thêm chế độ `mua`. Thử trên hạ tầng tạm với Nest, Go, proxy thật.
- [ ] **Step 6: Runbook** `docs/runbook-sp5-lat4.md`.
- [ ] **Step 7:** **DỪNG**, xin duyệt commit docs và push.

### Cắt trên dev (xin duyệt riêng)

- [ ] **Điều kiện:** dev chạy lại đủ container, Nest, Go, proxy; CI xanh; binary cũ giữ ở `bin/api.<SHA>`.
- [ ] **Xin trong cùng lượt duyệt:** bật frontend `:3000` với `NEXT_PUBLIC_API_URL=http://localhost:8010/api/v1` (mặc định `:8000` trên máy này là app khác); một tài khoản người mua; chiến dịch thử bằng ADMIN, mượn vài suất của một SKU, `maxUserPerSku` 2, hẹn trước ≥ 5 phút.
- [ ] **Đợt 1:** hai rule phòng chờ, commit `cut(flash-sale): …`, một HUP, smoke trước và sau.
- [ ] **Đợt 2:** rule `purchase`, commit riêng, một HUP, smoke.
- [ ] **Vòng thật** (spec §9 mục 2): mở trang bằng trình duyệt, vào hàng, nhận hộp mua, mua hai đơn; trả tiền một đơn bằng API qua cổng MOCK; để đơn kia tự hết hạn (15 phút 30 giây) và xem suất quay lại.
- [ ] **Câu chốt:** tổng ba số kho của mọi SKU không đổi (trừ đúng số đã bán thật), 0 số âm, `sold_count` bằng số đơn chưa huỷ, không còn khoá `flash:*` sau khi chiến dịch kết thúc, 0 lỗi 5xx ở ba route, outbox không kẹt, DLQ không tăng. Ghi `docs/cutover-log.md`.
- [ ] **Lùi:** bỏ rule rồi HUP, route nào cũng được, lúc nào cũng được: vé, suất, hạn mức, khoá idempotency và đơn đều chung.
