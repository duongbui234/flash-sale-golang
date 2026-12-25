# SP4b lát 1 — Giỏ hàng (7 route) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port 7 route giỏ hàng của Nest `3ed244e` sang Go, 0 diff trên replaydiff, chạy xen kẽ được với Nest trên cùng DB, kèm runbook để chủ dự án cắt từng route trên dev.

**Architecture:** Context mới `internal/trading` với module đầu tiên `trading/cart` (ADR-004: module, handler, service, sqlc `tradingdb`). Hai phần thuần (dựng tóm tắt giỏ, kiểm giỏ) tách khỏi DB để lát 3 dùng lại cho checkout. Kiểm bằng `p-offline.mjs --module cart` (controller và service thật của Nest) so với router Go, cộng một test hai bên cùng ghi một DB.

**Tech Stack:** Go, pgx/v5 + sqlc v1.31.1, `shopspring/decimal`, chi; `jsquery`/`jsbody`/`jsjson`, `dtocorpus`, `replaydiff`; Node (`p-dto.mjs`, `p-offline.mjs`).

**Spec:** [`docs/superpowers/specs/2026-12-24-sp4b-trading-design.md`](../specs/2026-12-24-sp4b-trading-design.md) (§3 ràng buộc, §6 lát 1, §7.1, §7.4, §8, §10.2). Quy trình route ghi: SP3 §4.4.

## Global Constraints

- Oracle: Nest `3ed244e`, module `backend/src/modules/cart` và `shared/constants/cart.constant.ts`. Mọi trích dẫn `cart.service.ts:…` là của bản này.
- Port nguyên hành vi Nest, kể cả lỗi (Task 8 ghi NB). **Không** thêm sai khác vào `docs/intentional-diffs.md`.
- Không đổi DDL, không thêm biến env, không thêm gói Go.
- Không `time.Now()` trong code domain; `created_at`, `updated_at` là đồng hồ app cắt tới ms (Prisma `@default(now())`, `@updatedAt`); `id` do DB sinh (`uuid_generate_v7()`).
- Tiền: `shopspring/decimal`, ra JSON bằng `StringFixed(4)`. Số học chính xác, không giả lập ngưỡng 20 chữ số của decimal.js: giá nguyên lớn nhất `999999999999999` × 99 × 100 dòng vẫn dưới 20 chữ số nên hai bên bằng nhau.
- Transaction ghi: `pg.BatDauTxHan` với `pg.HanTxTheoEnv(Env)`; audit ghi **sau** COMMIT.
- Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff.
- Commit: `master`, author và committer `duongbui234 <buiducduong2342000@gmail.com>`, không `Co-Authored-By` hay trailer nào. Mỗi commit và push chỉ làm khi chủ dự án duyệt (AGENTS.md); `git pull --rebase` trước push, không force-push.
- `routes.yaml` **không đổi** trong plan này. Cắt route trên dev là việc của chủ dự án theo runbook Task 8.

**Phạm vi harness chung (§8.1).** Đồng hồ tiêm và UUID tất định đã có trong `p-offline.mjs` và `replaydiff`. Lát 1 thêm đúng phần nó dùng: module `trading` đầu tiên trong `p-offline`, danh sách bảng dump, test hai bên chung DB. Cổng VNPay/MoMo giả, `randomBytes(3)` của số đơn và mock confirm để tới plan lát 3 và 5, nơi có code dùng tới.

## Review Focus

1. **Hai tab sửa cùng một dòng giỏ**, kể cả một tab qua Go và một tab qua Nest trong lúc cắt dở: đúng một bên thành công, bên kia 409 `CART_ITEM_VERSION_CONFLICT`, không mất cập nhật → Task 4 `TestSuaSoLuong_HaiLuotCungVersion_MotThang`, Task 7.
2. **Giỏ có hai dòng cùng một SKU** (dev đang có 1.214 cặp như vậy): thêm SKU đó chỉ cộng vào một dòng, đúng dòng Nest chọn; `GET /cart` vẫn hiện đủ hai dòng → seed `g6`, biến thể `them-sku-trung-dong` ở Task 6.
3. **Thêm hàng thất bại ở user chưa có giỏ** (SKU không tồn tại, hết hàng): không để lại giỏ rỗng trong DB → Task 4 `TestThemDong_Loi_KhongDeLaiGio`.
4. **Giỏ có giá lẻ cũ** (thêm trước lát 0): vẫn đọc và cộng được, `120000.5` × 3 ra `"360001.5000"` → Task 2 `TestDungTomTat/gia-le-cu`.
5. **Người dùng ngắt kết nối giữa lúc thêm hàng:** ghi vẫn xong trọn vẹn như Nest, không nửa chừng → Task 5 `TestThemDong_ClientNgat_VanGhi`.

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/trading/cart/dto.go` | schema 3 thân request; kiểu response `Gio`, `KetQuaKiem` |
| `internal/trading/cart/loi.go` | lỗi có `code` và `details` |
| `internal/trading/cart/tomtat.go` | `dungTomTat` (port `cart.mapper.ts`), thuần |
| `internal/trading/cart/kiemgio.go` | `kiemCacDong` (port vòng lặp `cart-validation.service.ts:93-170`), thuần |
| `internal/trading/cart/service.go` | đọc và ghi, transaction, audit |
| `internal/trading/cart/handler.go`, `module.go` | HTTP, guard, `Mount` |
| `db/query/trading/cart.sql` → `internal/trading/internal/tradingdb/` | SQL (sqlc sinh) |
| `cmd/api/wire_trading.go` | nối dây context trading |
| `test/shadow/replaydiff/kichban4b1.go` | kịch bản nhiều bước |
| `cmd/api/replaydiff_sp4b_test.go`, `cmd/api/cart_xuyen_test.go` | cổng replay; hai bên chung DB |

---

### Task 0: Mốc

**Files:** không.

- [ ] **Step 1:** `git -C /home/ddevtk/code/flash-sale log -1 --format=%h` → `3ed244e`, và `backend/dist/modules/cart/cart.service.js` mới hơn commit đó. Đường dẫn Nest khác thì đặt `NEST_BACKEND` cho mọi lệnh dưới.
- [ ] **Step 2:** `make test` và `make lint` xanh trên master Go. Ghi SHA mốc.

### Task 1: DTO và corpus

**Files:**
- Create: `internal/trading/cart/dto.go`, `internal/trading/cart/dto_test.go`, `internal/trading/cart/testdata/dto.cau-hinh.json`, `internal/trading/cart/testdata/dto.jsonl` (sinh, không sửa tay)

**Interfaces:**
- Produces: `schemaThem`, `schemaSua`, `schemaChon` (`jsquery.SchemaThan`), và kiểu response với đúng thứ tự key:

```go
type Gio struct {
	CartID            uuid.UUID  `json:"cartId"`
	Status            string     `json:"status"`
	Shops             []NhomShop `json:"shops"` // luôn non-nil
	TotalItemCount    int        `json:"totalItemCount"`
	SelectedItemCount int        `json:"selectedItemCount"`
	SelectedSubtotal  string     `json:"selectedSubtotal"`
	UpdatedAt         httpx.Time `json:"updatedAt"`
}
type NhomShop struct {
	ShopID            uuid.UUID `json:"shopId"`
	ShopName          *string   `json:"shopName"`
	Items             []DongGio `json:"items"`
	Subtotal          string    `json:"subtotal"`
	SelectedSubtotal  string    `json:"selectedSubtotal"`
	SelectedItemCount int       `json:"selectedItemCount"`
}
type DongGio struct {
	ID         uuid.UUID       `json:"id"`
	SkuID      uuid.UUID       `json:"skuId"`
	Quantity   int32           `json:"quantity"`
	Price      string          `json:"price"`
	LineTotal  string          `json:"lineTotal"`
	IsSelected bool            `json:"isSelected"`
	Version    int32           `json:"version"`
	ProductImg *string         `json:"productImg"`
	SkuInfo    json.RawMessage `json:"skuInfo"` // NULL ⇒ null; qua jsjson.Normalize
}
type KetQuaKiem struct {
	OK           bool    `json:"ok"`
	Blocking     []VanDe `json:"blocking"` // luôn non-nil
	Warnings     []VanDe `json:"warnings"` // luôn non-nil
	LatestPrices BangGia `json:"latestPrices"`
}
type VanDe struct {
	ItemID   string          `json:"itemId"` // "" ở ca không chọn dòng nào
	SkuID    string          `json:"skuId"`
	Kind     string          `json:"kind"`
	Severity string          `json:"severity"`
	Message  string          `json:"message"`
	Details  json.RawMessage `json:"details,omitempty"`
}
// BangGia giữ thứ tự chèn như object JS (json.Marshal của map Go sắp theo key).
type BangGia []GiaMoi
type GiaMoi struct{ ItemID, Gia string }
func (b BangGia) MarshalJSON() ([]byte, error) // rỗng ⇒ {}
```

- [ ] **Step 1:** Ghi `dto.cau-hinh.json`:

```json
[
  {"dto":"them","file":"modules/cart/dto/add-cart-item.dto.js","lop":"AddCartItemDto","loai":"body"},
  {"dto":"sua","file":"modules/cart/dto/update-cart-item.dto.js","lop":"UpdateCartItemDto","loai":"body"},
  {"dto":"chon","file":"modules/cart/dto/toggle-select.dto.js","lop":"ToggleSelectDto","loai":"body"}
]
```

rồi `node scripts/probe/p-dto.mjs internal/trading/cart/testdata/dto.cau-hinh.json > internal/trading/cart/testdata/dto.jsonl`. Đếm số dòng mỗi `dto`, dùng làm ngưỡng `toiThieu` ở Step 2.
- [ ] **Step 2: Test hỏng** `TestSchema_KhopCorpusNode` (khuôn `internal/marketing/voucher/dto_test.go`): `dtocorpus.KiemThan` cho `them` (`skuId`, `quantity`), `sua` (`quantity`, `expectedVersion`), `chon` (`isSelected`, `expectedVersion`). Và `TestBangGia_GiuThuTu`: `BangGia{{"b","2.0000"},{"a","1.0000"}}` ⇒ `{"b":"2.0000","a":"1.0000"}`; `BangGia(nil)` ⇒ `{}`.
- [ ] **Step 3:** `go test ./internal/trading/cart/ -run 'Schema|BangGia'` → FAIL (chưa có schema).
- [ ] **Step 4:** Viết `dto.go`. Check theo thứ tự **báo lỗi** (decorator dưới đứng trước):

| Schema | Field | Checks |
|---|---|---|
| `them` | `skuId` | `IsUUIDAllThan("skuId phải là UUID hợp lệ")` |
| `them`, `sua` | `quantity` | `MaxThan(99, "quantity tối đa là 99")`, `MinThan(1, "quantity tối thiểu là 1")`, `IsIntThan("quantity phải là số nguyên")` |
| `sua` | `expectedVersion` | `MinThan(0, "expectedVersion must not be less than 0")`, `IsIntThan("expectedVersion phải là số nguyên")` |
| `chon` | `isSelected` | `IsBooleanThan("isSelected phải là boolean")` |
| `chon` | `expectedVersion` | `MinThan(0, "expectedVersion must not be less than 0")`, `IsIntThan("expectedVersion must be an integer number")` |

Corpus lệch với bảng này thì corpus đúng.
- [ ] **Step 5:** Test → PASS.

### Task 2: Tóm tắt giỏ và kiểm giỏ (thuần)

**Files:**
- Create: `internal/trading/cart/tomtat.go`, `tomtat_test.go`, `kiemgio.go`, `kiemgio_test.go`

**Interfaces:**
- Consumes: `Gio`, `KetQuaKiem`, `VanDe`, `BangGia` (Task 1).
- Produces:

```go
type gio struct { ID uuid.UUID; UserID *uuid.UUID; Status string; UpdatedAt time.Time }
type dongGio struct {
	ID, CartID, ShopID, SkuID uuid.UUID
	ShopName, ProductImg      *string
	SkuInfo                   []byte // jsonb thô, nil khi NULL
	Price                     decimal.Decimal
	Quantity, Version         int32
	IsSelected                bool
}
// skuBan là SKU kèm sản phẩm, shop, tồn kho. CoKho=false khi không có dòng inventories.
type skuBan struct {
	ID, ShopID                                 uuid.UUID
	Status, SPStatus, SPDeleted, ShopStatus, ShopDeleted int32
	ShopName                                   string
	Price                                      decimal.Decimal
	Attributes                                 []byte
	CoKho                                      bool
	TotalStock, ReservedStock                  int32
}
func (s skuBan) conBan() int32 // max(0, total-reserved); !CoKho ⇒ 0
func dungTomTat(g gio, ds []dongGio) (*Gio, error)
func kiemCacDong(ds []dongGio, theoID map[uuid.UUID]skuBan) *KetQuaKiem
```

- [ ] **Step 1: Test hỏng** `TestDungTomTat` (bảng):
  - `rong`: không dòng ⇒ `Shops == []NhomShop{}`, `SelectedSubtotal == "0.0000"`, hai số đếm 0.
  - `gom-theo-shop-giu-thu-tu`: dòng shop B, A, B ⇒ `Shops` là [B(2 dòng), A(1 dòng)].
  - `ten-shop-dong-dau`: hai dòng cùng shop khác `ShopName` chụp lại ⇒ nhóm lấy tên của dòng đầu.
  - `bo-tick`: dòng không chọn vào `Subtotal` và `TotalItemCount`, không vào `SelectedSubtotal` và `SelectedItemCount` (cả cấp nhóm lẫn cấp giỏ).
  - `gia-le-cu`: giá `120000.5` × 3 ⇒ `Price "120000.5000"`, `LineTotal "360001.5000"`.
  - `gia-lon-nhat`: giá `999999999999999` × 99 ⇒ `"98999999999999901.0000"`.
  - `sku-info`: `{"10":"x","2":1.0}` ⇒ `{"2":1,"10":"x"}`; nil ⇒ `null`.
- [ ] **Step 2: Test hỏng** `TestKiemCacDong` (bảng; `message` nguyên văn):

| Ca | `kind` | `message` | `details` |
|---|---|---|---|
| không dòng nào | `SKU_INACTIVE`, `itemId` và `skuId` `""` | `Không có sản phẩm nào được chọn để thanh toán` | vắng |
| SKU không có trong map (không vào `latestPrices`) | `SKU_INACTIVE` | `SKU is currently inactive` | vắng |
| `Status != 1` | `SKU_INACTIVE` | như trên | vắng |
| `SPDeleted == 1`; `SPStatus != 1` | `PRODUCT_DELETED` | `Product is no longer available` | vắng |
| `ShopStatus != 1`; `ShopDeleted == 1` | `SHOP_INACTIVE` | `Shop is currently inactive` | vắng |
| còn bán 0; không có dòng kho; reserved > total | `OUT_OF_STOCK` | `Product is currently out of stock` | vắng |
| số lượng 7, còn 6 | `QUANTITY_EXCEEDS_STOCK` | `Số lượng yêu cầu vượt quá tồn kho` | `{"requested":7,"available":6}` |
| số lượng 6, còn 6 | không có vấn đề, `ok` true | | |
| giá 88000 → 99000 | `PRICE_INCREASED`, `WARNING`, `ok` vẫn true | `Giá đã tăng so với lúc thêm vào giỏ` | `{"oldPrice":"88000.0000","newPrice":"99000.0000"}` |
| giá 300000 → 250000.5 | `PRICE_DECREASED`, `WARNING` | `Giá đã giảm so với lúc thêm vào giỏ` | `{"oldPrice":"300000.0000","newPrice":"250000.5000"}` |
| SKU tắt **và** đổi giá | chỉ `SKU_INACTIVE`, không cảnh báo giá; `latestPrices` **có** dòng này | | |

  Mọi dòng trừ hai dòng `WARNING` có `severity` `BLOCKING`. `latestPrices` theo thứ tự `ds`.
- [ ] **Step 3:** `go test ./internal/trading/cart/ -run 'DungTomTat|KiemCacDong'` → FAIL.
- [ ] **Step 4:** Viết hai file. `kiemCacDong` kiểm đúng thứ tự hàng trong bảng, dừng ở vấn đề chặn đầu tiên của mỗi dòng.
- [ ] **Step 5:** Test → PASS.

### Task 3: SQL và đường đọc

**Files:**
- Create: `db/query/trading/cart.sql`, `internal/trading/internal/tradingdb/` (sinh), `internal/trading/cart/service.go`, `internal/trading/cart/service_integration_test.go`
- Modify: `sqlc.yaml` (mục `trading`, khuôn mục `marketing`: `queries: db/query/trading`, `package: tradingdb`, `out: internal/trading/internal/tradingdb`)

`db/ownership.yaml` đã khai đủ chủ (`trading/cart`) và quyền đọc chéo SKU, sản phẩm, shop, tồn kho; không sửa.

**Interfaces:**
- Consumes: `gio`, `dongGio`, `skuBan`, `dungTomTat`, `kiemCacDong` (Task 2).
- Produces:

```go
type service struct { pool *pgxpool.Pool; q *tradingdb.Queries; au *audit.Bo; now func() time.Time; han pg.HanTx; log *slog.Logger }
func (s *service) luc() time.Time // UTC, cắt ms
func (s *service) layHayTaoGio(ctx context.Context, q *tradingdb.Queries, uid uuid.UUID) (gio, error)
func (s *service) XemGio(ctx context.Context, uid uuid.UUID) (*Gio, error)
func (s *service) KiemGio(ctx context.Context, uid uuid.UUID) (*KetQuaKiem, error)
```

- [ ] **Step 1:** Viết `cart.sql`. Câu đọc chéo mang header `-- cross-read: catalog.<bảng> (chủ: …)`.

| Query | Câu |
|---|---|
| `GioActive :one` | giỏ theo `user_id`, `status = 'ACTIVE'`, `LIMIT 1`, **không** `ORDER BY` (`cart.service.ts:31`) |
| `TaoGio :one` | `INSERT (user_id, status, created_at, updated_at)` = (uid, `ACTIVE`, luc, luc) `RETURNING` |
| `GioTheoID :one` | cho `DELETE /cart` |
| `DongCuaGio :many` | mọi dòng của giỏ, `ORDER BY created_at ASC`, không khoá phụ |
| `DongDaChon :many` | `is_selected = true`, **không** `ORDER BY` (`cart-validation.service.ts:41`) |
| `DongKemGio :one` | dòng theo `id` JOIN `trading.carts` |
| `SkuDeBan :one`, `SkuDeBanTheoLo :many` | đủ cột của `skuBan`: `product_skus` JOIN `products` JOIN `shops` LEFT JOIN `inventories`; theo `id` và theo `id = ANY(…::uuid[])` |
| `TonCuaSku :one` | `product_skus` LEFT JOIN `inventories` theo `id` (chỉ cho sửa số lượng) |
| `DongTheoSku :one` | `(cart_id, sku_id)`, `LIMIT 1`, **không** `ORDER BY` (`cart.service.ts:152`) |
| `DemDong :one` | `count(*)` theo giỏ |
| `ThemDong :exec` | `INSERT` đủ cột trừ `id`; `product_img` NULL, `is_selected` true, `version` 0 |
| `DatSoLuong :execrows`, `DatChon :execrows` | `SET … , version = version + 1, updated_at = luc WHERE id AND version = phienBan` |
| `XoaDong :execrows`, `XoaHetDong :exec` | theo `id`; theo `cart_id` |

- [ ] **Step 2:** `make sqlc` rồi `go test ./test/arch/ -short` → PASS.
- [ ] **Step 3: Test hỏng** trên Postgres thật (`testdb.TaoDatabaseCoSchema`, khuôn `internal/catalog/product/store_integration_test.go`):
  - `TestXemGio_ChuaCoGio_TaoMotGio`: gọi hai lần ⇒ cùng `cartId`, `trading.carts` có đúng 1 dòng, `created_at == updated_at ==` đồng hồ tiêm.
  - `TestXemGio_BoQuaGioKhoa`: user chỉ có giỏ `CHECKOUT` ⇒ tạo giỏ ACTIVE mới, giỏ cũ nguyên.
  - `TestKiemGio_ChiDongDaChon`: dòng không chọn của SKU đã tắt không sinh vấn đề.
- [ ] **Step 4:** `go test ./internal/trading/cart/ -run 'XemGio|KiemGio'` → FAIL.
- [ ] **Step 5:** Viết `layHayTaoGio`, `XemGio`, `KiemGio` (ngoài transaction, như Nest). → PASS.

### Task 4: Đường ghi

**Files:**
- Create: `internal/trading/cart/loi.go`, `internal/trading/cart/loi_test.go`
- Modify: `internal/trading/cart/service.go`, `internal/trading/cart/service_integration_test.go`

**Interfaces:**
- Consumes: query và `service` (Task 3).
- Produces (`skuID`, `itemID` là chuỗi **nguyên văn** của client vì Nest in lại nó vào thông điệp và audit; `phienBan` là số JS chưa ép):

```go
func (s *service) ThemDong(ctx context.Context, uid uuid.UUID, skuID string, soLuong int32, ng audit.Nguon) (*Gio, error)
func (s *service) SuaSoLuong(ctx context.Context, uid uuid.UUID, itemID string, soLuong int32, phienBan float64, ng audit.Nguon) (*Gio, error)
func (s *service) ChonDong(ctx context.Context, uid uuid.UUID, itemID string, chon bool, phienBan float64) (*Gio, error)
func (s *service) XoaDong(ctx context.Context, uid uuid.UUID, itemID string, ng audit.Nguon) (*Gio, error)
func (s *service) XoaHet(ctx context.Context, uid uuid.UUID, ng audit.Nguon) (*Gio, error)
```

**Lỗi** (`loi.go`: kiểu mang `UserMessage`, `MaLoi`, `ChiTietLoi`; sentinel của `httpx`):

| Mã | HTTP | Thông điệp | `details` |
|---|---|---|---|
| `CART_ITEM_NOT_FOUND` | 404 | `CartItem <itemID nguyên văn> not found` | — |
| `CART_FORBIDDEN` | 403 | `Access denied to this cart` | — |
| `CART_LOCKED` | 409 | `Cart <id> is in status <status> and cannot be modified` | `cartId`, `currentStatus` |
| `SKU_NOT_FOUND` | 404 | `SKU <id> not found` (thêm: `skuID` nguyên văn; sửa: id trong DB) | — |
| `SKU_INACTIVE`, `PRODUCT_DELETED`, `SHOP_INACTIVE` | 400 | như bảng Task 2 | — |
| `QUANTITY_INVALID` | 400 | `Quantity must be an integer in [1, 99]` | `received` |
| `ITEM_LIMIT_EXCEEDED` | 400 | `Cart cannot exceed 100 distinct items` | `limit` 100, `current` |
| `OUT_OF_STOCK` | 409 | `Product is currently out of stock` | `available` |
| `CART_ITEM_VERSION_CONFLICT` | 409 | `Cart item has been modified by another process` | — |

**Thứ tự kiểm** (quyết định lỗi nào thắng, giữ đúng):
- **Thêm** (một tx): lấy hay tạo giỏ → SKU có → SKU bật → sản phẩm → shop → đã có dòng cùng SKU? **Có:** tổng ≤ 99 → đủ kho → `DatSoLuong` theo version vừa đọc. **Chưa:** số dòng < 100 → đủ kho → `ThemDong` (`sku_info` = `jsjson.Normalize(attributes)`, vì Nest ghi lại JSON đã qua JS).
- **Sửa số lượng** (một tx): dòng có → đúng chủ (giỏ khách `user_id` NULL ⇒ 403) → giỏ ACTIVE → SKU có → đủ kho → `phienBan` vừa int4 (không ⇒ lỗi thường, 500) → `DatSoLuong`.
- **Chọn** (một tx): dòng có → đúng chủ → giỏ ACTIVE → int4 → `DatChon`. Không audit.
- **Xoá dòng** (một tx): dòng có → đúng chủ → giỏ ACTIVE → `XoaDong`; 0 dòng (vừa bị xoá song song) ⇒ lỗi thường, 500 như P2025 của Prisma.
- **Xoá hết:** lấy hay tạo giỏ **ngoài** tx → tx: đọc lại giỏ (mất ⇒ bỏ qua) → ACTIVE → `XoaHetDong`.
- Sau COMMIT: audit rồi trả `XemGio`.

**Audit:**

| Hàm | `action` | `entityType` / `entityId` | `newValue` |
|---|---|---|---|
| Thêm | `cart.item.added` | `Cart` / id giỏ | `{"skuId":<nguyên văn>,"quantity":n}` (số client gửi, không phải tổng) |
| Sửa | `cart.item.quantity_updated` | `CartItem` / `itemID` | `{"quantity":n,"expectedVersion":v}` |
| Xoá dòng | `cart.item.removed` | `CartItem` / `itemID` | — |
| Xoá hết | `cart.cleared` | `Cart` / id giỏ | — |

- [ ] **Step 1: Test hỏng** `loi_test.go` `TestLoi_Than`: mỗi dòng bảng lỗi qua `httpx.ThanLoiTu` ⇒ đúng status, code, thông điệp, `details` theo thứ tự key.
- [ ] **Step 2: Test hỏng** tích hợp:
  - `TestThemDong_Moi`: ghi đủ snapshot (`shop_name`, `price`, `sku_info`), `version` 0; `sku_info` lưu `{"2": 1, "10": "x"}` khi SKU có `1.0`.
  - `TestThemDong_CongDon`: 2 rồi 3 ⇒ một dòng `quantity` 5, `version` 1, giá snapshot **không** đổi dù SKU đã đổi giá.
  - `TestThemDong_ThuTuLoi`: SKU tắt của shop bị khoá ⇒ `SKU_INACTIVE`; dòng có sẵn 97, thêm 3, kho còn 1 ⇒ `QUANTITY_INVALID` `received` 100 (không phải `OUT_OF_STOCK`).
  - `TestThemDong_Loi_KhongDeLaiGio`: user chưa có giỏ, SKU không tồn tại ⇒ 404 và `trading.carts` 0 dòng.
  - `TestThemDong_DongThu101`: giỏ 100 dòng ⇒ `ITEM_LIMIT_EXCEEDED`; thêm SKU đã có trong giỏ đó vẫn được.
  - `TestSuaSoLuong_VersionNgoaiInt4`: `phienBan` 3e9 ⇒ không phải lỗi HTTP có mã (500), DB không đổi; cùng version đó nhưng hết hàng ⇒ 409 `OUT_OF_STOCK`.
  - `TestGioKhoa_MoiThaoTac`: giỏ `CHECKOUT`, `CONVERTED`, `ABANDONED` × sửa, chọn, xoá dòng ⇒ `CART_LOCKED`.
  - `TestDongNguoiKhac_403`: dòng của user khác và dòng giỏ khách (`user_id` NULL).
  - `TestAudit`: đúng bảng audit trên; lỗi thì không có dòng audit; chọn không ghi audit.
- [ ] **Step 3: Test hỏng** đua:
  - `TestSuaSoLuong_HaiLuotCungVersion_MotThang`: 20 vòng, hai goroutine cùng `phienBan` ⇒ đúng một thành công, một `CART_ITEM_VERSION_CONFLICT`, `version` tăng 1.
  - `TestThemDong_HaiLuotSongSong_KhongMatCapNhat`: 20 vòng, dòng đã có, hai lượt cộng 1 ⇒ số lượng tăng đúng bằng số lượt thành công.
  - `TestXoaDong_BiXoaTruoc_500`: tx ngoài đã `DELETE` dòng mà chưa commit; gọi `XoaDong`, chờ nó bị chặn (`pg_stat_activity.wait_event_type = 'Lock'`), commit tx ngoài ⇒ `XoaDong` trả lỗi không mang mã HTTP.
- [ ] **Step 4:** `go test ./internal/trading/cart/` → FAIL. **Step 5:** Viết `loi.go` và 5 hàm. **Step 6:** `go test -race -count=3 ./internal/trading/cart/` → PASS.

### Task 5: HTTP và nối dây

**Files:**
- Create: `internal/trading/cart/handler.go`, `handler_test.go`, `module.go`; `cmd/api/wire_trading.go`
- Modify: `cmd/api/wire.go` (`mountTrading(r, d, g, au)` sau `mountMarketing`); `test/contract/golden_replay_test.go` (`notServedYet`)

**Interfaces:**
- Consumes: 7 method service (Task 3, 4), qua interface `gioService` trong `handler.go`.
- Produces: `cart.New(cart.Deps) *cart.Module`, `(*Module).Mount(chi.Router)`; `Deps{DB *pgxpool.Pool; Guards guard.Set; Audit *audit.Bo; Now func() time.Time; Env string; Logger *slog.Logger}` (`Audit` nil ⇒ panic, như `sellerapp`).

| Route | Quyền | HTTP | `msg` |
|---|---|---|---|
| `GET /cart` | `CartRead` | 200 | `Lấy giỏ hàng thành công` |
| `GET /cart/validation` | `CartRead` | 200 | `Validate giỏ hàng thành công` |
| `POST /cart/items` | `CartCreate` | **201** | `Thêm vào giỏ hàng thành công` |
| `PATCH /cart/items/{id}` | `CartUpdate` | 200 | `Cập nhật giỏ hàng thành công` |
| `PATCH /cart/items/{id}/select` | `CartUpdate` | 200 | `Cập nhật lựa chọn thành công` |
| `DELETE /cart/items/{id}` | `CartDelete` | 200 | `Xóa sản phẩm khỏi giỏ thành công` |
| `DELETE /cart` | `CartDelete` | 200 | `Đã xóa toàn bộ giỏ hàng` |

Mọi route: `r.With(guard.KhongHuyCtx, g.ProtectedCSRF(guard.JWTLai(), guard.Perm(p)))`. Hai GET cũng bọc `KhongHuyCtx` vì có thể tạo giỏ. Rate limit mặc định, không RecentAuth, không Idempotency-Key.

- [ ] **Step 1: Test hỏng** `handler_test.go` với service giả:
  - `TestHandler_MsgVaStatus`: bảng 7 route trên.
  - `TestSua_DTOTruocPathSau`: `PATCH /cart/items/rac` thân `{}` ⇒ 400 lỗi DTO; thân hợp lệ ⇒ 400 `jsquery.MsgPathUUID` (luật KS1c C3, như voucher; ca replay `sua-id-rac-dto-sai` chốt với Nest).
  - `TestThem_GiuNguyenVanSkuID`: `skuId` chữ HOA tới service nguyên văn.
- [ ] **Step 2: Test hỏng** `TestThemDong_ClientNgat_VanGhi` (tích hợp, qua `Mount`): giữ khoá dòng `cart_items` bằng tx ngoài, gửi `POST /cart/items`, huỷ request, nhả khoá ⇒ số lượng vẫn tăng, có dòng audit.
- [ ] **Step 3:** FAIL. **Step 4:** Viết handler, module, wiring. **Step 5:** `go test ./internal/trading/... ./cmd/api/ -run 'Handler|Sua_|Them|HopDongRouteGuard' -count=1` → PASS. `TestHopDongRouteGuard_KhopNest` tự duyệt 7 route mới so với `nest-route-guards.json` (đã có sẵn cart).
- [ ] **Step 6:** Trong `notServedYet`: xoá `cart-401-no-token` và `authn-401-bad-token` (Go nay có route); `authn-401-session-revoked` ở lại nhưng bỏ vế "Go chưa mount", giữ lý do `login-logout-reuse`. Kiểm bằng api chạy từ cây này ở cổng tạm, tắt worker, không đụng api dev `:8180` (hai request đều dừng ở 401):

```bash
PORT=8181 GO_WORKERS_ON= go run ./cmd/api &   # tắt sau khi test xong
GO_UPSTREAM=http://localhost:8181 go test ./test/contract/ -count=1 -run 'TestGolden_ReplaySangGo/(cart-401-no-token|authn-401-bad-token)|TestGoldenSkipList' -v
```

  → PASS, hai golden đó chạy thật (không `SKIP`).
- [ ] **Step 7:** `make test`, `make lint` xanh. **DỪNG**, gửi chủ dự án tóm tắt và kết quả test. Duyệt thì commit `feat(sp4b): giỏ hàng — 7 route Go theo Nest 3ed244e (chưa cắt)`, rồi `make sqlc-drift` xanh (lệnh này so với bản đã commit nên chỉ chạy được sau commit).

### Task 6: Replaydiff với Nest thật

**Files:**
- Create: `test/testdb/seed/cart-ks4b1.sql`, `test/testdb/seed/cart-ks4b1.redis.json`, `scripts/probe/sinh-muc-4b1.mjs`, `test/golden/offline/cart.muc.jsonl` (sinh), `test/shadow/replaydiff/kichban4b1.go`, `cmd/api/replaydiff_sp4b_test.go`
- Modify: `scripts/probe/p-offline.mjs` (mục `cart`; `x-correlation-id: ks4b1-offline`, `user-agent: ks4b1-probe`), `test/shadow/replaydiff/chay.go` (`RouteCua`; nhánh `"cart"` trong `DungYeuCau` đặt đúng hai header trên), `cmd/api/golden_fixture_test.go` (thêm `"cart"` vào `corpusReplaydiffPhuRule`)

**Interfaces:**
- Produces: `replaydiff.KichBan4b1(file string) ([]BienThe, error)`, `replaydiff.RouteCart4b1 []string` (7 route), `SoBienTheMuc4b1`; `TestReplaydiff_4b1`.
- `RouteCua`: `/cart/items/<x>` ⇒ `/cart/items/{id}`, `/cart/items/<x>/select` ⇒ `/cart/items/{id}/select`.

- [ ] **Step 1:** Mục `cart` trong `MODULE`: controller `CartController`; provider `CartService`, `CartValidationService`, `[AuditService, ProbeAuditService]` của `auditProbe()`. Bảng dump: `trading.carts` (`id`), `trading.cart_items` (`id`), `platform.audit_logs` (`created_at`, `id`).
- [ ] **Step 2:** Seed `cart-ks4b1.sql` (nạp sau `auth-seed.sql`, xoá rồi nạp lại, khuôn `voucher-ks3f.sql`; ghi bảng dưới vào đầu file):

| Dữ liệu | Nội dung |
|---|---|
| Shop | `c1` bật; `c2` bật, tên có `<b>` và dấu; `c3` `status` 0; `c4` `deleted` 1 |
| Sản phẩm | `p1` (c1), `p2` (c2) bật; `p3` `status` 0; `p4` `deleted` 1; `p5` (c3); `p6` (c4) |
| SKU | `s1` 100000, kho 50; `s2` 250000.5, kho 10 giữ 4; `s3` 99000, kho 200; `s4` tắt; `s5`–`s8` của `p3`–`p6`; `s9` không có dòng kho; `s10` kho 5 giữ 7; `s11` `attributes` `{"10":"x","2":1.0,"a<b":"Đỏ & to","n":12345678901234567890}`; `s12` giá 999999999999999, kho 100 |
| `g1` USER 049941 ACTIVE | `s1`×2 chọn; `s3`×97 bỏ chọn, giá chụp 88000, `version` 3; `s2`×1 giá chụp 300000; `s11`×1; hai dòng cùng `created_at` |
| user2 049945 | không có giỏ |
| user3 049942 | ba giỏ `CHECKOUT`, `CONVERTED`, `ABANDONED`, mỗi giỏ một dòng; không giỏ ACTIVE |
| user4 049943 | ACTIVE đủ 100 dòng (`generate_series`) |
| user5 049948 | **hai** giỏ ACTIVE; giỏ đầu có hai dòng cùng `s1` (`g6`) |
| user6 049949 | ACTIVE chọn sẵn `s4`–`s10`, thêm `s2`×7 (còn 6), một SKU không tồn tại |
| SELLER | ACTIVE rỗng |
| Giỏ khách | `user_id` NULL, một dòng |

- [ ] **Step 3:** `sinh-muc-4b1.mjs` (khuôn `sinh-muc-3f.mjs`; `caAuth`, `caRole` cho cả 7 route):

| Route | Biến thể ngoài auth và role |
|---|---|
| `GET /cart` | mỗi user ở seed; query lạ; giỏ mới (user2) |
| `GET /cart/validation` | mỗi user; giỏ rỗng; không giỏ; chỉ giỏ khoá |
| `POST /cart/items` | mỗi SKU `s1`–`s12`, SKU không có, `skuId` HOA; `them-cham-99` (97+2), `them-vuot-99` (97+3); vượt kho dòng mới và dòng cũ; `them-day-gio` (user4, SKU mới và SKU đã có); `them-sku-trung-dong` (user5); user2 với SKU lỗi (kiểm không để lại giỏ); DTO: thiếu, null, chuỗi `"2"`, 0, 100, 1.5, key thừa, mảng, JSON hỏng, `text/plain`, không thân |
| `PATCH …/{id}` | đúng version; version cũ, tương lai, 3e9; id HOA, rác, không có; `sua-id-rac-dto-sai`; dòng của người khác, của giỏ khách, của 3 giỏ khoá; vừa bằng kho và hơn 1; SKU đã tắt (vẫn sửa được) |
| `PATCH …/{id}/select` | true, false, giữ nguyên giá trị; version như trên; `"true"`, 1, null; giỏ khoá; người khác |
| `DELETE …/{id}` | có, không có, id HOA, rác; người khác; giỏ khách; 3 giỏ khoá; kèm thân |
| `DELETE /cart` | có dòng; rỗng; không giỏ; chỉ giỏ khoá; hai giỏ ACTIVE; kèm thân |

  Sinh `cart.muc.jsonl`, ghi số dòng vào `SoBienTheMuc4b1`.
- [ ] **Step 4:** `KichBan4b1`: các biến thể trên cộng chuỗi:
  - thêm → xem → sửa (version 0) → sửa lại version 0 (409) → chọn (version 1) → kiểm giỏ → xoá dòng → xem;
  - thêm cùng SKU hai lần → xem; thêm → xoá hết → thêm lại → xem;
  - xoá dòng hai lần (404 lần hai); user2 xem → thêm → xem (cùng giỏ);
  - hai dòng thêm ở **cùng** đồng hồ → sửa dòng đầu → xem (chốt thứ tự khi `created_at` bằng nhau) → kiểm giỏ (chốt thứ tự không `ORDER BY`).
- [ ] **Step 5:** `TestReplaydiff_4b1` theo khuôn `TestReplaydiff_3f`, có `REPLAYDIFF_LOC`, `REPLAYDIFF_TOI_THIEU_ROUTE`, `REPLAYDIFF_TOI_THIEU_BIEN_THE`; chờ audit của Go như `TestReplaydiff_3c`. Dò lệch bằng một cặp mỗi biến thể trước:

```bash
set -a; . ./.env; set +a
REPLAYDIFF_TOI_THIEU_ROUTE=1 REPLAYDIFF_TOI_THIEU_BIEN_THE=1 RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run TestReplaydiff_4b1 -v
```

  Lượt này báo FAIL ở cổng số cặp là đúng (`b.Dat(100, 5)`); chỉ đọc cột diff.
- [ ] **Step 6:** Sửa Go tới khi 0 diff. Nest khác bảng trong plan thì Nest đúng: sửa code và sửa lại dòng plan đó. Không thêm luật bỏ qua vào bộ so.
- [ ] **Step 7:** Lượt đủ: `RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run 'TestReplaydiff_4b1|TestGoldenFixture_MoiRuleShadowGoCoGolden' -v` → PASS, ≥ 100 cặp mỗi route, 0 diff. Ghi số cặp từng route và hash cho runbook.

### Task 7: Go và Nest cùng một DB

**Files:** Create: `cmd/api/cart_xuyen_test.go` (khuôn `cmd/api/featureflag_xuyen_test.go`: một database cho cả hai, Skip khi thiếu dist, Fatal khi `RUN_REPLAYDIFF=1`)

**Interfaces:** Produces `moHaiBenChungDB(t *testing.T, module, seed string) (n *replaydiff.BenNest, g *replaydiff.BenGo, pool *pgxpool.Pool)`; lát 3 dùng lại cho test bán quá kho (spec §8.3 mục 1).

- [ ] **Step 1:** `TestCart_XenKeGoNest`: Nest thêm `s1`×2 → Go sửa thành 5 (version 0) → Nest chọn false (version 1) → `GET /cart` hai bên **bằng nhau từng byte** → Go sửa version 0 ⇒ 409 → Nest xoá dòng → Go xem không còn dòng đó.
- [ ] **Step 2:** `TestCart_DuaGoNest`: 20 vòng, gửi cùng lúc `PATCH` cùng version tới hai bên ⇒ mỗi vòng đúng một 200 và một 409 `CART_ITEM_VERSION_CONFLICT`, `version` cuối tăng 20.
- [ ] **Step 3:** `RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run 'TestCart_(XenKe|Dua)GoNest' -v` → PASS.
- [ ] **Step 4:** **DỪNG**, gửi chủ dự án bảng số cặp. Duyệt thì commit `test(sp4b): replaydiff giỏ hàng và chạy xen kẽ Go/Nest`.

### Task 8: Sổ lỗi, smoke, runbook

**Files:**
- Create: `docs/runbook-sp4b-lat1.md`
- Modify: `docs/nest-bugs.md`, `scripts/smoke-sp3.sh`, spec §11 (một dòng: harness cổng giả dời sang lát 3 và 5)

- [ ] **Step 1:** `nest-bugs.md`, mỗi dòng trỏ test khoá:

| Mã | Lỗi | Test |
|---|---|---|
| NB-114 | hai request đầu tiên song song tạo hai giỏ ACTIVE (không unique); `findFirst` không `ORDER BY` | user5 ở replay |
| NB-115 | hai `POST /cart/items` song song cùng SKU mới tạo hai dòng (không unique `(cart_id, sku_id)`); sau đó chỉ cộng vào một dòng. Dev 2026-12-25: 1.214 cặp trùng, 0 user có hai giỏ ACTIVE | `them-sku-trung-dong` |
| NB-116 | hai `DELETE` song song cùng dòng: lượt sau P2025 ⇒ 500, dù comment `cart.service.ts:268-272` nói 404 | `TestXoaDong_BiXoaTruoc_500` |
| NB-117 | `expectedVersion` ngoài int4 qua được DTO rồi 500 | `TestSuaSoLuong_VersionNgoaiInt4` |
| NB-118 | sửa số lượng không kiểm SKU, sản phẩm, shop còn bán | `sua` với SKU đã tắt |

- [ ] **Step 2:** Smoke lát `4b1` trong `smoke-sp3.sh` (`so=7`), 16 ca, không ghi DB. Không có ca `GET` kèm token vì nó tạo giỏ (`user_04999x` trên dev chưa có giỏ ACTIVE):

| Route | Ca |
|---|---|
| `GET /cart`, `GET /cart/validation` | `an` 401 |
| `POST /cart/items` | `an` 401; `tok` 403 CSRF; `csrf` `{}` 400 `skuId phải là UUID hợp lệ` |
| `PATCH /cart/items/{id}` | `an` 401; `tok` 403; `csrf` `{}` 400 `quantity phải là số nguyên` |
| `PATCH /cart/items/{id}/select` | `an` 401; `tok` 403; `csrf` `{}` 400 `isSelected phải là boolean` |
| `DELETE /cart/items/{id}` | `an` 401; `tok` 403; `csrf` id rác 400 `uuid is expected` |
| `DELETE /cart` | `an` 401; `tok` 403 (không có ca `csrf`: nó xoá thật) |

- [ ] **Step 3:** Runbook, khuôn `runbook-cat-3c-3g.md` mục 4 (trỏ sang, không chép lại). Nội dung riêng:
  - điều kiện: lát 0 đã deploy (`cutover-log.md`, 2026-12-25), binary Go từ commit Task 7 trở đi, số cặp replay;
  - 7 rule `routes.yaml` đúng thứ tự cắt: `GET /api/v1/cart` và `GET /api/v1/cart/validation` chung một HUP; rồi từng rule `PATCH /api/v1/cart/items/{id}/select`, `PATCH /api/v1/cart/items/{id}`, `DELETE /api/v1/cart/items/{id}`, `POST /api/v1/cart/items`, `DELETE /api/v1/cart`;
  - chốt chỉ đọc trước và sau mỗi lần cắt: số user có hơn một giỏ ACTIVE (mốc 0), số cặp trùng `(cart_id, sku_id)` (mốc 1.214), không tăng;
  - **GHI DEV — chỉ làm khi chủ dự án đồng ý:** một vòng thật bằng `user_049991` (xem → thêm → sửa → chọn → kiểm → xoá dòng → xoá hết); để lại một giỏ rỗng và vài dòng audit;
  - lùi từng rule: đổi `nest`, HUP. Dữ liệu Go đã ghi Nest đọc tiếp được (Task 7 chứng minh);
  - trong lúc cắt dở, checkout vẫn ở Nest và đọc giỏ do Go ghi: thử một `POST /checkout/preview-discount` với giỏ vừa thêm qua Go.
- [ ] **Step 4:** `BASE=http://localhost:8180 SMOKE_EMAIL=user_049991@flashsale.com scripts/smoke-sp3.sh 4b1` chỉ chạy khi chủ dự án đã deploy binary mới; plan này chỉ cần `bash -n scripts/smoke-sp3.sh` qua và bảng ca khớp replay.
- [ ] **Step 5:** Cổng cuối. `make test` và `make lint` chạy song song được. Sau đó **lần lượt**, vì dùng chung Redis DB15: `make test-int`; `TestReplaydiff_4b1`, `TestReplaydiff_3f` (hồi quy harness); `TestAuthdiff_*` (spec §8.2). `make sqlc-drift` chạy cuối, một mình: nó xoá rồi sinh lại file Go nên làm hỏng test đang biên dịch.
- [ ] **Step 6:** **DỪNG**, gửi chủ dự án. Duyệt thì commit `docs(sp4b): runbook cắt lát 1, NB-114…118, smoke 4b1`; push, CI xanh.
