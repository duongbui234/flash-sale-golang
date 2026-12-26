# SP5 lát 3 — Quản trị chiến dịch flash sale (6 route) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go nhận sáu route quản trị chiến dịch của Nest `b3212fc`, 0 diff trên replaydiff. Admin bấm chồng nhau, chen với bộ chạy lịch hay với người đang đặt hàng, thì ba số kho flash sale vẫn khớp.

**Architecture:** Thêm vào `internal/flashsale` một lớp ghi: mỗi thao tác là một transaction, khoá dòng chiến dịch rồi mới kiểm trạng thái. Lên lịch chỉ đổi trạng thái trong DB; bộ chạy lịch của lát 2 tự thấy ở nhịp kế (tối đa 1 giây). Không đụng BullMQ, không đụng Redis.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, `shopspring/decimal`, chi, `outbox`, `audit`, `sanitize`, `jsbody`/`jsquery`, `replaydiff`; Node `v24.15.0`. Không thêm gói Go.

**Spec:** [`docs/superpowers/specs/2026-12-26-sp5-flash-sale-design.md`](../specs/2026-12-26-sp5-flash-sale-design.md) (§6 lát 3, §7.4, §8, §10). Ba route người mua (`queue/join`, `queue/position`, `purchase`) là lát 4, plan riêng.

## Global Constraints

- Oracle: Nest `b3212fc`, `backend/src/modules/flash-sale/{campaign,dto}`. Port nguyên hành vi, kể cả lỗi (Task 5 ghi NB). Sai khác cố ý: chỉ hai mục ở "Cần chủ dự án quyết".
- Không đổi DDL. `routes.yaml` không đổi trong Task 0–5.
- Thứ tự khoá: chiến dịch → kho theo `sku_id` tăng dần. Khoá chiến dịch là `FOR UPDATE` **có chờ** (bộ chạy lịch dùng `SKIP LOCKED`, đặt hàng dùng `FOR SHARE`).
- Bất biến mỗi SKU: `flash_sale_stock + flash_sale_reserved + flash_sale_sold` không đổi, không số nào âm; `flash_sale_reserved` bằng tổng `allocated_stock − sold_count` của các item thuộc chiến dịch chưa `ENDED`, chưa `CANCELLED`.
- Hạn transaction `pg.HanTxTheoEnv(Env)`. Mọi route bọc `guard.KhongHuyCtx`. `updated_at` là đồng hồ app cắt mili giây, tiêm qua `Deps.Now`.
- Chữ khách gửi giữ nguyên: `campaignId`, `skuId`, `itemId` viết hoa thì ra outbox, thông điệp, audit và câu trả lời đúng như đã gửi; giá trị đọc từ DB thì viết thường.
- Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff. Chạy trên hạ tầng tạm.
- `RUN_CROSS_BACKEND=0` khi gọi `go test` thẳng. Không `go run ./cmd/api`. Không commit ba file đang có thay đổi của chủ dự án.

| Route | Quyền | Status | Trả về |
|---|---|---|---|
| `POST /flash-sale/campaigns` | `flash-sale:create` | 201 | chiến dịch, **không có** `items` |
| `PATCH /flash-sale/campaigns/{id}` | `flash-sale:update` | 200 | chiến dịch, không có `items` |
| `POST /flash-sale/campaigns/{id}/items` | `flash-sale:update` | 201 | mảng item vừa tạo, theo thứ tự gửi |
| `DELETE /flash-sale/campaigns/{id}/items/{itemId}` | `flash-sale:update` | 200 | rỗng (dạng chính xác: Task 0) |
| `POST /flash-sale/campaigns/{id}/schedule` | `flash-sale:schedule` | 201 | `{campaignId, status}` |
| `POST /flash-sale/campaigns/{id}/cancel` | `flash-sale:schedule` | 201 | `{campaignId, status}` |

Cả sáu: JWT → quyền, rate limit mặc định, không recent-auth, không idempotency. Chỉ role ADMIN có ba quyền này.

## Review Focus

1. **Admin huỷ đúng lúc bộ chạy lịch nạp sẵn:** hoặc huỷ được và chiến dịch không bao giờ mở, hoặc bị từ chối và chiến dịch chạy bình thường; kho không bị trả hai lần → Task 4 `TestHuy_DungLucNapSan`.
2. **Bấm đúp thêm sản phẩm, hay hai chiến dịch giành cùng ngân sách:** tổng suất giữ không vượt ngân sách, lượt thua nhận 400 hay 409, không trừ kho nửa chừng → Task 3 `TestThemItem_*`.
3. **Admin thêm hay huỷ nhiều SKU trong lúc khách đặt hàng cùng SKU:** không bên nào nhận 500 vì khoá chéo, trừ giỏ nhiều shop (NB-133) → Task 4 `TestKhoaCheo_*`.
4. **Lên lịch từ Go rồi chiến dịch thật sự chạy:** mở, bán, kết thúc đúng giờ mà không có job BullMQ nào → Task 4 `TestLenLich_TuChay`, và vòng thật lúc cắt.
5. **Trang quản trị hiện tại không thấy khác:** thông điệp, mã lỗi, trường kèm theo (`allowed`, `available`, `minLeadMinutes`…) giống từng byte → Task 2, 3 replay.

## Cần chủ dự án quyết

Duyệt cùng plan này. Cả hai chỉ khác Nest khi có tranh chấp hay sự cố; bấm bình thường thì giống từng byte.

| # | Việc | Nest | Đề xuất cho Go | Nếu không chọn |
|---|---|---|---|---|
| 1 | **ID-049 (mới):** khoá kho theo thứ tự khi thêm item, huỷ chiến dịch | khoá theo thứ tự khách gửi hay thứ tự DB trả, nên có thể khoá chéo với một lượt đặt hàng; Postgres huỷ một bên, bên đó nhận 500. Bên bị huỷ có thể là **khách đang đặt hàng** | khoá mọi dòng kho theo `sku_id` trước khi ghi. Hết khoá chéo với giỏ một shop và giữa các admin; giỏ nhiều shop thì vẫn có thể, vì đặt hàng khoá theo từng shop (NB-133, có sẵn). **Khuyên chọn** | port nguyên, ghi NB; khách thỉnh thoảng nhận 500 lúc admin đang sửa chiến dịch |
| 2 | **ID-047 (mở rộng):** lên lịch và huỷ không cần Redis | Redis hỏng thì lên lịch ra 500, chiến dịch còn `DRAFT` | vẫn lên lịch được, vì lịch nằm trong DB. Hệ quả của QĐ5-2, đã nêu ở spec §6 | không có cách khác nếu không kéo BullMQ vào Go |

**Lỗi của Nest sẽ giữ nguyên**, trừ khi chủ dự án muốn sửa ở Nest trước: nhật ký **không ghi ai** đã lên lịch hay huỷ chiến dịch; sửa, thêm item, xoá item thì không có dòng nhật ký nào.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/flashsale/quantri.go` | sáu thao tác ghi |
| `internal/flashsale/quantri_dto.go` | ba schema thân, đọc giá trị, dạng trả lời không có `items` |
| `internal/flashsale/{handler,module,dto}.go` | sáu handler, `Deps` thêm `Env`, `Now`, `Loc`, `Audit`; mã lỗi mới |
| `internal/flashsale/trangthai.go` | bảng chuyển trạng thái và lỗi của nó |
| `internal/flashsale/kho.go` | `giuSuat`, `traSuat`, dùng chung `chuyen`, `outbox` |
| `internal/platform/jsquery/than_5l3.go` | `IsDateThan`, `IsNumberStringThan` bản không dấu, ép kiểu `@Type(() => Date)` |
| `db/query/flashsale/flashsale_quantri.sql` | khoá chờ, tạo, sửa, thêm/xoá item, giữ suất có điều kiện |
| `cmd/api/wire_flashsale.go` | nối `Deps` mới |
| `scripts/probe/{p-offline,p-dto,sinh-muc-5l3}.mjs` | app Nest offline có đường ghi, corpus DTO, biến thể |
| `test/shadow/replaydiff/kichban5l3.go`, `cmd/api/{replaydiff_sp5,quantri_xuyen}_test.go`, `test/testdb/seed/flash-quantri.sql` | cổng replay, hai backend chung DB |

`db/ownership.yaml` đã cho `flashsale` ghi các cột kho cần dùng và đọc `product_skus`; `test/arch` báo thiếu thì thêm kèm dòng nguồn. Không có import chéo mới.

---

### Task 0: Mốc và chụp hành vi

- [ ] **Step 1:** `git -C ../flash-sale log -1 --format=%h` → `b3212fc`, `backend/dist` mới hơn commit đó. `make test`, `make lint` xanh. Ghi SHA mốc.
- [ ] **Step 2: Chụp từ Nest thật** (app offline, hạ tầng tạm), ghi kết quả vào `.superpowers/sdd/2026-12-26-sp5-lat3-quan-tri/progress.md`. Không đoán mục nào:

| # | Câu hỏi |
|---|---|
| 1 | `PATCH` thân `{}` có đổi `updated_at` không |
| 2 | `null` ở từng trường của `POST` và `PATCH` (dự đoán: `POST` lấy mặc định; `PATCH` ra 500) |
| 3 | `startTime` là số, boolean, mảng, object, `{"toString":1,"valueOf":1}`, năm âm, năm 275760 |
| 4 | `allocatedStock` vượt int32 (`@IsInt` cho qua) |
| 5 | SKU không có dòng kho; SKU `status` khác 1; sản phẩm đã xoá mềm |
| 6 | path sai và thân sai cùng lúc: lỗi nào thắng; `DELETE` trả `data` là gì |
| 7 | 500 item một lượt: mất bao lâu, có chạm hạn transaction của Prisma không |
| 8 | thứ tự khoá thật của `cancel`: thứ tự item PG trả (NB-165) |

### Task 1: Thân request và bảng trạng thái

**Files:** `internal/platform/jsquery/than_5l3.go`, `internal/flashsale/{quantri_dto,trangthai}.go` và test; `scripts/probe/p-dto.mjs`

**Interfaces — Produces:**

```go
// jsquery
func KieuDate(loc *time.Location) func(jsbody.Value) jsbody.Value // new Date(v) của class-transformer: null, undefined giữ nguyên; mảng ⇒ từng phần tử
func IsDateThan(msg string) CheckThan
func IsNumberStringKhongDauThan(msg string) CheckThan              // no_symbols: ^[0-9]+$

// flashsale
type TaoCD  struct { Ten, Slug string; BatDau, KetThuc time.Time; ToiDa, Lo, NhipMs int32 }        // mặc định 1, 50, 5000
type SuaCD  struct { Ten *string; BatDau, KetThuc *time.Time; ToiDa, Lo, NhipMs *int32; CoNull bool } // nil ⇒ không gửi; CoNull theo Task 0 mục 2
type ThemItem struct { SkuID string; Gia decimal.Decimal; Suat int64 }                               // SkuID đúng chữ khách gửi
func chuyenDuoc(tu, sang string) error // nil hay INVALID_FLASH_SALE_CAMPAIGN_TRANSITION
```

Cách đưa giá trị `Date` qua `jsbody.Value` do người làm chọn; giờ địa phương theo `Loc` như voucher (`jsquery.NgayJS` đã port bộ phân tích của V8).

| Từ | Sang được |
|---|---|
| `DRAFT` | `SCHEDULED`, `CANCELLED` |
| `SCHEDULED` | `PRE_WARMING`, `CANCELLED` |
| `PRE_WARMING` | `ACTIVE` |
| `ACTIVE` | `ENDED` |
| `ENDED`, `CANCELLED` | không: `Campaign X là terminal state — không thể transition sang Y` |

Lỗi chuyển trạng thái kèm `from`, `to`, `allowed[]`; trạng thái chưa kết thúc thì câu là `Không thể chuyển campaign từ X → Y. Cho phép: [A, B]`.

- [ ] **Step 1: Corpus** bằng `p-dto.mjs` trên ba lớp DTO thật: mọi trường × vắng, `null`, sai kiểu, biên dưới, biên trên, ngoài biên; `name` và `slug` có HTML, khoảng trắng, NUL, surrogate lẻ, 2/3/255/256 ký tự; slug hoa, gạch đầu, gạch đôi; ngày theo danh sách của `p-ngay-v8.mjs` và Task 0 mục 3; giá `0`, `007`, `99000.00`, `-1`, `+1`, `1e3`, số thay vì chuỗi, 40 chữ số; `items` rỗng, 1, 500, 501, không phải mảng, phần tử `null`, mảng lồng, trường lạ.
- [ ] **Step 2: Test hỏng** `TestSchemaQuanTri_KhopCorpusNode` (thông điệp, thứ tự, giá trị sau biến đổi), `TestChuyenDuoc_KhopNode` (6 × 6 cặp, sinh từ `assertFlashSaleCampaignTransition` của dist).
- [ ] **Step 3:** FAIL → viết → PASS. Corpus `KhopCorpusNode` của các module khác vẫn xanh.

### Task 2: Tạo và sửa chiến dịch

**Files:** `internal/flashsale/{quantri,handler,module}.go`, `db/query/flashsale/flashsale_quantri.sql`, `cmd/api/wire_flashsale.go`

**Interfaces — Produces:**

```go
type quanTri struct { … } // db, kho *khoFlash, audit *audit.Bo, env, now
func (q *quanTri) khoaDeGhi(ctx, tx, id uuid.UUID, chuID string) (flashsaledb.MarketingFlashSaleCampaign, []flashsaledb.MarketingFlashSaleItem, error)
func (q *quanTri) Tao(ctx, admin uuid.UUID, in TaoCD, ng audit.Nguon) (*ChienDichTran, error)
func (q *quanTri) Sua(ctx, id uuid.UUID, chuID string, in SuaCD) (*ChienDichTran, error)
```

`khoaDeGhi` như `lockCampaign`: đọc trước; không có ⇒ 404 `FLASH_SALE_CAMPAIGN_NOT_FOUND`; đã rời `DRAFT`, `SCHEDULED` ⇒ trả luôn, **không khoá** (lúc đang bán, khoá ghi phải xếp hàng sau mọi lượt mua); còn lại khoá có chờ rồi đọc lại cả trạng thái lẫn item.

| Thao tác | Luật, lỗi đầu tiên thắng |
|---|---|
| Tạo | bắt đầu ≥ kết thúc ⇒ 400 `FLASH_SALE_INVALID_TIME_RANGE`; slug trùng ⇒ 409 `FLASH_SALE_SLUG_DUPLICATE` kèm `slug`; audit `flash_sale.campaign.created` có `userId`, `{slug, startTime, endTime}` |
| Sửa | không `DRAFT` ⇒ 400 `FLASH_SALE_UPDATE_NOT_DRAFT` kèm `currentStatus`; chỉ ghi trường có gửi; giờ ngược ⇒ CHECK của DB chặn ⇒ **500** (NB); không audit |

- [ ] **Step 1: Test hỏng** (DB) `TestTao`, `TestTao_SlugTrungCungLuc` (20 lượt song song: một 201, còn lại 409), `TestSua_BangTrangThai` (sáu trạng thái, kèm lượt không khoá: phiên khác giữ `FOR SHARE` trên chiến dịch `ACTIVE` ⇒ trả 400 ngay), `TestSua_ChoLuotDangKhoa` (chờ rồi thấy trạng thái mới), `TestSua_GioNguoc500`.
- [ ] **Step 2:** FAIL → viết → PASS. `test/arch` và test bảng route xanh. Tên param chi phải hợp với route đọc `{idOrSlug}` đang có.
- [ ] **Step 3: Mục replay `flash-quantri`** trong `p-offline.mjs`: controller, service, repository, `FlashSaleInventorySyncService`, outbox, audit thật; hàng đợi là bộ ghi, `getJob` trả `undefined`. So bảng `flash_sale_campaigns`, `flash_sale_items`, `inventories`, `outbox_events`, `audit_logs`. Đồng hồ ảo hai bên bằng nhau, nên giờ và số `delay` trong audit phải khớp tuyệt đối, không che.
- [ ] **Step 4: Biến thể** của hai route: mọi dòng ở bảng trên, 401, 403 (USER, SELLER), id không có, id viết hoa, thân JSON hỏng, thân rỗng, và các ca Task 0 mục 1–3, 6. 0 diff.

### Task 3: Thêm item, xoá item, lên lịch, huỷ

**Interfaces — Produces:**

```go
func (q *quanTri) ThemItem(ctx, id uuid.UUID, chuID string, ds []ThemItem) ([]Item, error)
func (q *quanTri) XoaItem(ctx, id uuid.UUID, chuID, itemID string) error
func (q *quanTri) LenLich(ctx, id uuid.UUID, chuID string, ng audit.Nguon) (*KetQuaCD, error)
func (q *quanTri) Huy(ctx, id uuid.UUID, chuID string, ng audit.Nguon) (*KetQuaCD, error)
```

| Thao tác | Luật, lỗi đầu tiên thắng |
|---|---|
| Thêm | không `DRAFT` ⇒ 400 `FLASH_SALE_ADD_ITEMS_NOT_DRAFT`. Khoá kho mọi SKU theo thứ tự (ID-049). Rồi **từng item theo thứ tự gửi**: không có SKU ⇒ 400 `FLASH_SALE_SKU_NOT_FOUND`; giá ≤ 0 hay ≥ giá SKU ⇒ 400 `FLASH_SALE_PRICE_INVALID`; ngân sách thiếu ⇒ 400 `FLASH_SALE_STOCK_INSUFFICIENT` kèm `requested`, `available`; chuyển `n` từ ngân sách sang giữ chỗ, `is_flash_sale = true`; outbox `inventory.changed`; ghi item, trùng ⇒ 409 `FLASH_SALE_ITEM_DUPLICATE`; outbox `flash_sale.item.added` |
| Xoá | không `DRAFT` ⇒ 400 `FLASH_SALE_REMOVE_ITEM_NOT_DRAFT`; so `itemId` **đúng chữ**, viết hoa ⇒ 400 `FLASH_SALE_ITEM_NOT_FOUND`; trả suất về ngân sách; outbox `inventory.changed`; xoá item; outbox `flash_sale.item.removed`. `is_flash_sale` giữ `true` |
| Lên lịch | chuyển trạng thái; 0 item ⇒ 400 `FLASH_SALE_NO_ITEMS`; còn dưới 5 phút tới giờ mở ⇒ 400 `FLASH_SALE_SCHEDULE_TOO_SOON` kèm `minLeadMinutes: 5`; sang `SCHEDULED`; sau COMMIT audit `flash_sale.campaign.scheduled` `{preWarmDelay, activateDelay, endDelay}`, không `userId` |
| Huỷ | chuyển trạng thái; khoá kho theo thứ tự (ID-049); mỗi item: trả suất, outbox `inventory.changed`, `flash_sale.item.removed`; sang `CANCELLED`; sau COMMIT audit `flash_sale.campaign.cancelled`, không `userId` |

Lỗi ở item bất kỳ thì cả lượt ROLLBACK, kể cả outbox. Thứ tự dòng outbox của huỷ theo thứ tự item DB trả như Nest, không theo thứ tự khoá.

- [ ] **Step 1: Test hỏng** (DB) cho từng dòng lỗi ở bảng trên, mỗi ca kiểm kho, item, outbox **không đổi** sau lỗi. Thêm: `TestThemItem_LapTrongMotThan` (SKU lặp ⇒ 409, không trừ kho), `TestThemItem_LoiOItemThuHai`, `TestThemItem_HaiChienDichMotNganSach` (ngân sách 10, hai lượt 7 cùng lúc, 20 vòng: đúng một lượt được), `TestThemItem_BamDup` (cùng thân hai lần cùng lúc: một 201, một 409), `TestLenLich_Bien5Phut` (đúng 5 phút, −1 ms, +1 ms), `TestHuy_TuDraftVaScheduled`, `TestVong_ThemRoiHuy` (thêm, xoá, thêm lại, huỷ ⇒ ba số kho về như đầu).
- [ ] **Step 2:** FAIL → viết → PASS.
- [ ] **Step 3: Replay** bốn route: mọi dòng lỗi × trạng thái, biên số lượng (bằng ngân sách, hơn một), giá bằng, kém một đồng, giá SKU lẻ phần nghìn, 1/2/20/500 item, id hoa ở path và thân, các ca Task 0 mục 4, 5, 7; chuỗi trọn vòng tạo → sửa → thêm → xoá → lên lịch → huỷ. Chiến dịch nhiều item khi huỷ: so outbox theo tập nếu Task 0 mục 8 cho thấy thứ tự không cố định. 0 diff, ≥ 100 cặp mỗi route.
- [ ] **Step 4: Đột biến ≥ 15 chỗ:** bỏ khoá chiến dịch, bỏ đọc lại sau khoá, bỏ điều kiện ngân sách, `<` thành `<=` ở giá và ở 5 phút, đổi chỗ hai ngăn kho, bỏ từng sự kiện outbox, dùng id đã viết thường ⇒ đều đỏ.

### Task 4: Chồng nhau

**Files:** `internal/flashsale/quantri_dua_integration_test.go`, `cmd/api/quantri_xuyen_test.go`

- [ ] **Step 1:** `TestQuanTri_ChongNhau` (spec §8 điều 2): 8 luồng bấm ngẫu nhiên sửa, thêm, xoá, lên lịch, huỷ trên 3 chiến dịch chung 4 SKU, 200 vòng, hạt giống in ra khi hỏng. Sau mỗi vòng kiểm hai bất biến; không lượt nào 500; mỗi lượt thành công đúng một bộ sự kiện outbox.
- [ ] **Step 2:** `TestHuy_DungLucNapSan`: `napSan` thật chạy cùng `Huy`, 50 vòng, cả hai thứ tự. Kết cục chỉ được là `CANCELLED` với kho đã trả, hay `PRE_WARMING` với huỷ bị 400. Thêm ca nạp sẵn hỏng giữa chừng để lại khoá Redis rồi admin huỷ: không khoá nào cho mua, mọi khoá có hạn.
- [ ] **Step 3:** `TestKhoaCheo_DatHang` (thêm và huỷ với SKU gửi giảm dần, chen với giữ kho của checkout, giỏ một shop) và `TestKhoaCheo_HaiHuy` (hai chiến dịch chung 10 SKU huỷ cùng lúc): 0 lượt 500, 100 vòng. Bỏ khoá trước thì test phải đỏ.
- [ ] **Step 4:** `TestLenLich_TuChay`: `LenLich` qua route thật rồi bộ chạy lịch thật (đồng hồ ảo) đưa chiến dịch qua mở bán tới `ENDED`, không có khoá `bull:*` nào. `TestLenLich_KhopJobNest`: ba `delay` mà Nest xếp bằng đúng ba mốc của `viecCua`.
- [ ] **Step 5:** `TestQuanTri_GoVaNest` (bật bằng `RUN_REPLAYDIFF=1`): Go và Nest offline chung một DB, chia nhau lệnh ngẫu nhiên. Kiểm hai bất biến; 500 chỉ được phép khi Postgres báo deadlock với một lượt của Nest.

### Task 5: Cổng cuối, sổ, smoke, runbook

- [ ] **Step 1: Cổng cuối.** `make lint`, `make test`, `make sqlc-drift`, test tích hợp cả bộ (chia nhóm chạy song song trên hạ tầng riêng), `TestReplaydiff_5l3`, hồi quy `TestReplaydiff_5l1` và replay ba worker của lát 2 (đã đụng `kho.go`); gói `flashsale` chạy thêm với `-race` và trên Postgres Debian như CI.
- [ ] **Step 2:** Đọc lại toàn bộ diff theo Review Focus; sửa một lượt, mỗi sửa có test đỏ trước.
- [ ] **Step 3:** **DỪNG**, xin duyệt commit: `feat(sp5): sáu route quản trị chiến dịch`, `test(sp5): replay và đua của quản trị chiến dịch`.
- [ ] **Step 4: Sổ.** `ID-047` mở rộng, `ID-049` theo quyết định ở trên. NB đánh số từ `NB-171`, mỗi dòng có test khoá:

| Lỗi giữ nguyên |
|---|
| Sửa giờ sao cho bắt đầu ≥ kết thúc ra 500 thay vì 400 `FLASH_SALE_INVALID_TIME_RANGE` như code định |
| Gửi `null` khi sửa, hay số suất vượt int32, ra 500 (nếu Task 0 xác nhận) |
| Giá flash sale chỉ nhận số nguyên: `99000.00`, chính ví dụ trong Swagger, bị từ chối |
| Nhật ký không ghi ai lên lịch, ai huỷ; sửa chiến dịch, thêm và xoá item không có nhật ký |

  Thêm hành vi đáng ngờ tìm được ở Task 0 (vd SKU đã ngừng bán vẫn thêm được). Spec §10.2 cập nhật mục khoá chéo theo ID-049.
- [ ] **Step 5: Smoke và script.** `scripts/smoke-sp3.sh 5l3`, không ghi DB: mỗi route có 401 và 403 (USER); ADMIN có 400 thân sai và 404 id không có. `scripts/vong-chien-dich-5l2.mjs` thêm chế độ `quan-tri`: tạo → sửa → thêm → xoá → thêm lại → lên lịch → huỷ, kiểm kho về như đầu, dưới một phút. Thử cả hai chế độ trên hạ tầng tạm với Nest, Go và proxy thật.
- [ ] **Step 6: Runbook** `docs/runbook-sp5-lat3.md`; sửa mục 8 của `docs/runbook-sp5-lat2.md`: lùi worker `flash-sale` về Nest thì lùi route `schedule` trước, rồi chờ hết chiến dịch đang hẹn hay đang mở (chiến dịch do Go lên lịch không có job).
- [ ] **Step 7:** **DỪNG**, xin duyệt commit docs và push.

### Cắt trên dev (xin duyệt riêng)

- [ ] Điều kiện: CI xanh; worker `flash-sale` đang chạy ở Go (đạt từ 2026-12-26). Đổi binary, giữ bản cũ ở `bin/api.<SHA>`.
- [ ] Sáu rule trong `routes.yaml` (kèm `internal/proxy/routes_test.go`), một commit `cut(flash-sale): …`, một HUP, smoke trước và sau.
- [ ] Vòng thật: `quan-tri`, rồi `chien-dich` (khoảng 9 phút, mượn 5 suất của một SKU thử rồi trả). Đây là lần đầu một chiến dịch **do Go lên lịch** chạy trọn trên dev.
- [ ] Câu chốt: hai bất biến kho trên mọi SKU có `is_flash_sale`, trừ SKU seed `5b1b0000-0000-7000-8000-000000000304` luôn giữ 2 mà không thuộc chiến dịch nào (đo 2026-12-26: 0 số âm); 0 lỗi 5xx ở sáu route; DLQ không tăng. Ghi `docs/cutover-log.md`.
- [ ] Lùi: bỏ rule rồi HUP, lúc nào cũng được khi worker `flash-sale` còn ở Go (Nest lên lịch thì Go vẫn thấy trong DB).
