# SP6 lát 1 — Phần lẻ (11 route, 3 metric) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go trả lời được 11 route còn lại không thuộc thông báo hay realtime, và xuất ba metric mà cảnh báo Prometheus đang đọc từ Nest.

**Architecture:** Hai route dựng lại nằm trong `internal/catalog/productview`, ba route tìm kiếm nằm trong `internal/search`. Lệnh quản lý index đi qua `internal/platform/es`, phát lại DLQ đi qua `internal/platform/mq` (publisher có confirm sẵn). Sáu route cũ đã có code: chỉ chạy lại cổng với oracle mới.

**Tech Stack:** Go, chi, pgx/v5 + sqlc v1.31.1, go-elasticsearch v8, amqp091, client_golang, `replaydiff`; Node `v24.15.0`. Không thêm gói Go.

**Spec:** [`docs/superpowers/specs/2026-12-30-sp6-tat-nest-design.md`](../specs/2026-12-30-sp6-tat-nest-design.md) (§6 dòng lát 1, §7.1, §7.5 "Rà sổ", §7.6, §8).

## Global Constraints

- Oracle: Nest `7919b98`. Port nguyên hành vi, kể cả lỗi.
- Không đổi DDL, không đổi `routes.yaml`, không chạm dev. Test chạy trên hạ tầng tạm của lát 1.
- Mã sổ dành cho lát này: `ID-052…055`, `NB-187…194`.
- Reindex hỏng ở bất kỳ bước nào trước bước chuyển alias ⇒ alias giữ nguyên chỗ cũ.
- Phát lại DLQ tối đa 100 tin mỗi lần gọi; chỉ `Ack` ở DLQ sau khi broker xác nhận bản phát lại.
- Cổng: ≥ 100 cặp mỗi route, ≥ 5 cặp mỗi biến thể, 0 diff, so cả bảng, Elasticsearch và RabbitMQ. Health và `/metrics` không so kiểu cặp.
- Các lát 2, 3, 4 sửa song song: ở file dùng chung chỉ thêm dòng, không sắp xếp lại.

| Route | Quyền | Trả |
|---|---|---|
| `POST /admin/product-view/{id}/rebuild` | `product-view:rebuild` | 201 `{ok, productId}`, kể cả khi sản phẩm không có |
| `POST /admin/product-view/_rebuild-all` | `product-view:rebuild` | 201 `{rebuilt, failed}` |
| `POST /admin/search/reindex` | `search:admin` | 201 `{newIndex, oldIndices, docsCopied, durationMs}`, thêm `backfill` khi `fullBackfill` |
| `POST /admin/search/dlq/replay` | `search:admin` | 201 `{replayed, failed}` |
| `GET /admin/search/dlq/size` | `search:admin` | 200 `{size}` |

Năm route không có `JwtAuthGuard` cục bộ (chỉ JWT toàn cục), không đòi recent-auth, dùng giới hạn tần suất mặc định.

## Review Focus

1. **Reindex hỏng giữa chừng:** tài liệu không hợp mapping `strict`, ES từ chối lệnh chuyển alias, ES trả lời quá 60 giây → khách nhận 500, tìm kiếm vẫn chạy trên index cũ → Task 2.
2. **Tin hỏng ở đầu DLQ:** không phải JSON → Nest đếm `failed: 100` rồi dừng, tin sau không được phát lại; Go làm y hệt và có NB → Task 3.
3. **Broker đứt giữa lúc phát lại:** không tin nào mất, request không treo mãi → Task 3.
4. **`batchSize` lạ:** `"5"` chạy, `0` trả `{0,0}`, `2.5`, `-1`, `"abc"`, `{}` ra 500 như Nest → Task 4.
5. **Bật công tắc lần đầu sau khi process mới lên:** `increase()` phải thấy lần đó → Task 5.

## Phát hiện khi đọc Nest (Task 6 đo lại bằng oracle)

| Phát hiện | Xử lý |
|---|---|
| Alias `products` chưa có: `getAlias` bỏ qua 404 nên trả thân lỗi, code đọc thành hai index cũ tên `error`, `status`; `_reindex` hỏng, 500, để lại index mồ côi | giữ nguyên, NB-187 |
| Tin không phải JSON ở đầu DLQ bị trả về đầu hàng, lấy lại 100 lần | giữ nguyên, NB-188 |
| `batchSize` không qua DTO, đi thẳng vào `LIMIT` | giữ nguyên, NB-189 |
| Reindex thường không chép ghi xảy ra giữa lúc chép và lúc chuyển alias; `fullBackfill` mới bù | giữ nguyên, NB-190, runbook khuyên `fullBackfill` |
| Counter có nhãn chỉ hiện sau lần tăng đầu, nên lần bật công tắc đầu tiên không làm `increase()` > 0 | Go mở sẵn chuỗi ở 0, ID-052 |
| Pha tắt máy đo xong thì process đã ngừng nghe, Prometheus không đọc được `shutdown_phase_duration_seconds` | giữ nguyên, NB-191 |
| Client Elasticsearch của Nest (transport 8.11.0) không thử lại khi hết giờ; Go thử 3 lần | sửa Go, viết lại ID-018 |

---

## File Structure

| File | Trách nhiệm |
|---|---|
| `internal/platform/es/quanly.go` | lấy alias, tạo index, chép index (hạn 60 giây), chuyển alias |
| `internal/platform/es/es.go` | `thuLaiKhiLoi` không thử lại khi hết giờ chờ header |
| `internal/search/chimuc.go` | cấu hình index `products` và tên index |
| `internal/search/reindex.go` | `Reindex`, `DongBo.BackfillAll` |
| `internal/search/dlq.go` | phát lại và đếm DLQ |
| `internal/search/handler_admin.go`, `module_admin.go` | ba handler, `NewAdmin`, `Mount` |
| `internal/catalog/productview/{module,handler,dunglai}.go` | hai route dựng lại |
| `db/query/catalog/productview.sql` | thêm `LoIDProductDungLai` |
| `internal/featureflag/metric.go` | hai counter, mở sẵn chuỗi |
| `internal/platform/lifecycle/metric.go` | histogram pha tắt máy |
| `cmd/api/{main,wire,wire_search,wire_catalog,wire_featureflag,wire_flashsale}.go` | nối dây |
| `scripts/probe/{p-offline,sinh-muc-6l1}.mjs`, `test/shadow/replaydiff/kichban6l1.go`, `test/testdb/seed/quantri-6l1.sql`, `cmd/api/replaydiff_sp6l1_test.go` | cổng replay |
| `scripts/smoke-sp3.sh`, `docs/runbook-sp6-lat1.md`, hai sổ | cắt |

---

### Task 1: Client Elasticsearch

**Files:** Create `internal/platform/es/quanly.go`, `quanly_test.go`; Modify `internal/platform/es/es.go` (`thuLaiKhiLoi`, comment `New`), `es_test.go`.

**Interfaces — Produces:**

```go
// LayAlias = es.indices.getAlias({name}, {ignore:[404]}): thân response nguyên văn, kể cả thân 404.
func (c *Client) LayAlias(ctx context.Context, ten string) ([]byte, error)
func (c *Client) TaoIndex(ctx context.Context, index string, than []byte) error
// ChepIndex = es.reindex(body, {requestTimeout: 60000}); trả thân response.
func (c *Client) ChepIndex(ctx context.Context, than []byte) ([]byte, error)
func (c *Client) DoiAlias(ctx context.Context, than []byte) error
```

- [ ] **Step 1:** Chụp request của Nest (method, path, query, thân) cho bốn lệnh bằng client thật của oracle trỏ vào một server HTTP tạm.
- [ ] **Step 2: Test đỏ** `TestLayAlias_404TraThan`, `TestTaoIndex_RequestNhuNest`, `TestChepIndex_HanRieng60s_KhongTheoHanChung`, `TestDoiAlias_RequestNhuNest`, `TestQuanLy_LoiThanhResponseError`. Chạy `go test ./internal/platform/es -run 'LayAlias|TaoIndex|ChepIndex|DoiAlias|QuanLy'` → không biên dịch.
- [ ] **Step 3:** Viết bốn hàm trên vòng `goiGhi`. `ChepIndex` cần transport riêng vì hạn chờ header nằm ở transport: thêm trường `chep *elastic.Client`, dựng bằng `taoTransport(60 * time.Second)`. `goiGhi` nhận client làm tham số.
- [ ] **Step 4: Test đỏ cho ID-018:** đổi `TestSearch_ChamQuaTimeout_…` và `TestSearch_ChamQuaMacDinh3s_…` thành 1 lượt, khoảng 3 giây. Rồi sửa:

```go
func thuLaiKhiLoi(req *http.Request, err error) bool {
	return req.Context().Err() == nil && TenLoiNest(err) != "TimeoutError"
}
```

- [ ] **Step 5:** `go test ./internal/platform/es ./internal/search` xanh, `make lint`. Commit `feat(sp6): lệnh quản lý index, không thử lại khi es hết giờ`.

### Task 2: Reindex

**Files:** Create `internal/search/{chimuc,reindex,handler_admin,module_admin}.go` kèm test; Modify `cmd/api/{wire,wire_search}.go`.

**Interfaces — Produces:**

```go
func CauHinhIndexProducts(env string) []byte      // {"settings":…,"mappings":…}; lát 4 dùng lại lúc boot
func TenIndexProducts(phienBan string) string     // products_v<phienBan>
func PhienBanIndex(luc time.Time) string          // 1_YYYYMMDDHHmm theo UTC
func (s *DongBo) BackfillAll(ctx context.Context) (KetQuaBackfill, error) // lô 500, kể cả sản phẩm ẩn
type DepsAdmin struct { Pool; ES; MQ; Ngat func() *breaker.Breaker; Guards; Now; Env string; Log }
func NewAdmin(d DepsAdmin) *Admin                 // Mount(r chi.Router)
```

Thứ tự: DTO → tên index → alias → trùng tên thì 400 `Index <tên> already exists` → tạo index → chép nếu có index cũ → chuyển alias trong một lệnh → `fullBackfill` thì nạp lại từ DB.

- [ ] **Step 1: Test đỏ** với Elasticsearch giả (`httptest`) ghi lại chuỗi lệnh: thường, `fullBackfill`, `targetVersion`, trùng tên, hỏng ở từng bước. Hỏng trước bước 6 thì chuỗi lệnh không có `POST /_aliases`.
- [ ] **Step 2: Test đỏ trên ES thật** (`ES_THAT`, tên index có hậu tố riêng): alias trước và sau, số tài liệu, tài liệu trái mapping làm chép hỏng ⇒ alias còn chỗ cũ.
- [ ] **Step 3:** Viết code. Route bọc `guard.KhongHuyCtx`: khách đóng trình duyệt không cắt ngang reindex.
- [ ] **Step 4:** `TestHopDongRouteGuard_KhopNest` xanh với route mới. Commit `feat(sp6): route reindex`.

### Task 3: DLQ

**Files:** Create `internal/search/dlq.go`, `dlq_test.go`, `dlq_integration_test.go`; Modify `handler_admin.go`, `module_admin.go`.

```go
type kenhDLQ interface { // phần của *amqp.Channel cần dùng
	Get(queue string, autoAck bool) (amqp.Delivery, bool, error)
	QueueDeclarePassive(name string, durable, autoDelete, exclusive, noWait bool, args amqp.Table) (amqp.Queue, error)
	Close() error
}
func (d *dlq) PhatLai(ctx context.Context) (replayed, failed int, err error)
func (d *dlq) SoTin(ctx context.Context) (int, error)
```

- [ ] **Step 1: Test đỏ:** phát lại giữ `messageId` và header (`x-event-id`, `x-death`), đặt `type`, giờ mới; 101 tin thì còn 1; broker từ chối bản phát lại ⇒ không `Ack`, `failed` tăng, tin còn trong DLQ; tin không phải JSON ở đầu ⇒ `{0, 100}`; thân `null` ⇒ phát thân rỗng; mất kết nối ⇒ 500 ngay.
- [ ] **Step 2:** Viết code: mỗi request mở một channel, đóng khi xong (tin chưa `Ack` tự về hàng). Publish qua `mq.Conn.NewPublisher()`.
- [ ] **Step 3:** Test tích hợp trên RabbitMQ tạm: broker đứt giữa lúc phát lại ⇒ số tin ở DLQ cộng số tin đã phát lại không nhỏ hơn số tin ban đầu.
- [ ] **Step 4:** Commit `feat(sp6): phát lại và đếm dlq của tìm kiếm`.

### Task 4: Dựng lại product view

**Files:** Create `internal/catalog/productview/{module,handler,dunglai}.go` kèm test; Modify `db/query/catalog/productview.sql`, `cmd/api/wire_catalog.go`, comment đầu `store.go`.

```sql
-- name: LoIDProductDungLai :many
SELECT p.id::text FROM catalog.products p
WHERE p.deleted = 0 AND (sqlc.narg(sau)::text IS NULL OR p.id > sqlc.narg(sau)::text::uuid)
ORDER BY p.id LIMIT sqlc.arg(lo)::text::bigint;
```

- [ ] **Step 1:** Chạy oracle với các `batchSize` lạ (chuỗi số, khoảng trắng, `"0x10"`, `1e2`, `true`, mảng, object, thân không phải object) để chốt bảng ép kiểu.
- [ ] **Step 2: Test đỏ** theo bảng đó, cộng: nhiều lô; một sản phẩm hỏng ⇒ `failed` tăng, các sản phẩm sau vẫn dựng; id không phải UUID ⇒ 400; sản phẩm không có ⇒ 201.
- [ ] **Step 3:** `make sqlc`, viết code. Mỗi sản phẩm một câu lệnh tự commit như Nest, ngoài transaction. Commit `feat(sp6): hai route dựng lại product view`.

### Task 5: Metric

**Files:** Create `internal/featureflag/metric.go`, `internal/platform/lifecycle/metric.go` kèm test; Modify `service.go`, `danhgia.go`, `module.go`, `shutdown.go`, `cmd/api/{main,wire_featureflag,wire_flashsale}.go`.

| Metric | Nhãn | Tăng khi |
|---|---|---|
| `feature_flag_kill_switch_toggles_total` | `flag`, `new_state` (`enabled`, `disabled`) | cờ `killSwitch` đổi `enabled`, sau khi ghi audit |
| `feature_flag_eval_errors_total` | `source` (`pg`; Go không đọc L2 nên không có `redis`) | đọc một cờ mà Postgres lỗi |
| `shutdown_phase_duration_seconds` | `phase` (`1`, `2`, `3`), bucket `0.1 0.5 1 2 5 10 20 30` | hết mỗi pha, kể cả pha rỗng |

- [ ] **Step 1: Test đỏ:** đổi công tắc ⇒ counter từ 0 lên 1 (chuỗi có sẵn ở 0 trước khi đổi); cờ thường ⇒ không tăng; ghi hỏng hay lệch version ⇒ không tăng; Postgres lỗi ⇒ `pg` tăng, cờ không tồn tại ⇒ không tăng; ba pha đều có số đo.
- [ ] **Step 2:** Viết code; `featureflag.MoMetric(ctx, pool, reg, log)` chạy một lần lúc boot, đọc danh sách cờ công tắc và mở chuỗi; đọc lỗi thì chỉ ghi log.
- [ ] **Step 3:** Chạy ba file rule thật của repo Nest bằng `promtool test rules` (ảnh `prom/prometheus` có sẵn trên máy; không có thì đánh giá biểu thức bằng tay trên `/metrics`). Commit `feat(sp6): metric cho ba cảnh báo prometheus`.

### Task 6: Cổng replay

- [ ] **Step 1:** Thêm vào `p-offline.mjs` hai module dựng controller và service thật: `pv-quantri`, `search-quantri` (Elasticsearch và AmqpConnection thật, trỏ hạ tầng tạm).
- [ ] **Step 2:** Bộ chạy đặt lại Elasticsearch và RabbitMQ trước mỗi ca, chụp lại sau mỗi bước: alias, cấu hình index, tài liệu, tin còn trong DLQ, tin đã phát lại. Chụp bằng cùng một hàm cho cả hai bên.
- [ ] **Step 3:** Sinh kịch bản, seed, `TestReplaydiff_6l1ProductView`, `TestReplaydiff_6l1Search`. Đạt cổng.
- [ ] **Step 4:** Chạy lại `TestReplaydiff_3c`, `TestReplaydiff_3f` lọc theo `/shops/me`, `/vouchers/my` với oracle `7919b98`; golden của health và `/metrics`.
- [ ] **Step 5:** Commit `test(sp6): replay cho năm route quản trị`.

### Task 7: Sổ, smoke, runbook

- [ ] **Step 1:** NB-187…191, ID-052…; viết lại ID-008, ID-018.
- [ ] **Step 2:** `smoke-sp3.sh` thêm lát `6l1` (chỉ ca đọc và ca bị chặn trước khi ghi).
- [ ] **Step 3:** Đổi thử 11 route sang `go` trong một bản sao `routes.yaml`, chạy các test đọc `routes.yaml`; trả lại file cũ.
- [ ] **Step 4:** `docs/runbook-sp6-lat1.md`. Thứ tự cắt: health → hai route đọc của người dùng → `dlq/size` → các route ghi quản trị → `/metrics` cuối. Commit `docs(sp6): sổ và runbook lát 1`.

### Task 8: Đóng lát

- [ ] `make test`, `make lint`, `kiemint.sh 1` xanh; đọc lại toàn bộ diff; dọn container thêm; cây sạch; ghi sổ việc.
