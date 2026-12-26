# Runbook cắt SP5 lát 1 — đọc flash sale (3 route)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt) (smoke trước HUP → commit rule → pull → HUP → smoke → theo dõi → ghi `cutover-log.md`). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án. Không route nào ghi DB hay Redis (ngoài khoá rate limit). Proxy dev ở cổng **8010**.

## 1. Điều kiện

- Nest `b3212fc` đang chạy trên dev (`cutover-log.md`, 2026-12-26).
- Binary Go từ commit `55fb62c` trở đi. Giữ bản cũ ở `bin/api.f13f4fe`, dừng api cũ, chạy bản mới như [mục 3 của runbook 3c–3g](runbook-cat-3c-3g.md#3-chuẩn-bị-một-lần-trên-dev); `GO_WORKERS_ON` giữ nguyên 13 worker. Rồi kiểm Go đã có route:

  ```bash
  curl -s -w ' %{http_code}\n' http://localhost:8180/api/v1/flash-sale/campaigns   # 200 và "data":[]; 404 = binary cũ
  ```

- Replaydiff 2026-12-26 với Nest `b3212fc`: 826 cặp, 0 diff. Chạy lại (Node `v24.15.0`, vài phút): `set -a; . ./.env; set +a; RUN_CROSS_BACKEND=0 RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -timeout 30m -run 'TestReplaydiff_5l1' -v`.

  | Route | Cặp (ghi vào `cutover-log.md`) |
  |---|---|
  | `GET /api/v1/products/skus/search` | 365 |
  | `GET /api/v1/flash-sale/campaigns` | 245 |
  | `GET /api/v1/flash-sale/campaigns/{idOrSlug}` | 216 |

## 2. So trên dữ liệu thật, trước khi cắt

`scripts/so-doc-5l1.sh` gọi cùng 52 URL tới Go (`:8180`) và Nest (`:8100`), so status và từng giá trị JSON. **Cần chủ dự án đồng ý**, vì script đăng nhập: mỗi lượt để lại 2 dòng audit.

```bash
set -a; . ./.env; set +a
scripts/so-doc-5l1.sh user_049991@flashsale.com
```

Chỉ cắt khi `0 lệch` và thoát 0. Thoát 2 là lượt không dùng được, không phải khớp. Hai lượt cách nhau ít nhất một phút: mỗi lượt dùng khoảng 90 trong 100 request mỗi phút của route tìm SKU.

Lượt này chứng minh route tìm SKU trên 377.412 SKU thật. Dev **không có chiến dịch nào**, nên hai route chiến dịch chỉ so được danh sách rỗng, 400 và 404; phần có dữ liệu dựa vào replay.

## 3. Cắt

Một nhóm, một HUP. Thêm **trước** `- match: "*"` trong `routes.yaml`:

```yaml
# SP5 lát 1 — đọc flash sale (docs/runbook-sp5-lat1.md).
- match: "GET /api/v1/flash-sale/campaigns"
  mode: go
- match: "GET /api/v1/flash-sale/campaigns/{idOrSlug}"
  mode: go
- match: "GET /api/v1/products/skus/search"
  mode: go
```

**Cùng commit đó** sửa `internal/proxy/routes_test.go`: hai dòng đang ghim `skus/search` về `"*"` (`TestRoutesYAML_ProductsDetail`, `TestRoutesYAML_ProductsList`) đổi thành rule mới. Quên thì CI đỏ.

```bash
sed -i 's#{"GET", "/api/v1/products/skus/search", "\*"},#{"GET", "/api/v1/products/skus/search", "GET /api/v1/products/skus/search"},#' internal/proxy/routes_test.go
```

Đã thử cả hai thay đổi trong một bản clone trên `08f8733` (2026-12-26): `RUN_CROSS_BACKEND=0 go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard|TestRouter_'` xanh (nạp `.env` trước).

Sáu route quản trị và ba route người mua cùng tiền tố `/flash-sale/campaigns` không khớp rule nào ở trên nên vẫn về Nest: chúng là `POST`, `PATCH`, `DELETE`, hay có thêm đoạn sau id (`GET …/{id}/queue/position`).

## 4. Smoke

Lát `5l1`, 7 ca, không ghi DB. Trước HUP chạy thẳng Go và Nest, sau HUP chạy qua proxy:

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
BASE=http://localhost:8180 scripts/smoke-sp3.sh 5l1
SMOKE_XFF=10.150.4.13 BASE=http://localhost:8100 scripts/smoke-sp3.sh 5l1
# …commit rule, pull, HUP…
SMOKE_XFF=10.150.5.13 BASE=http://localhost:8010 scripts/smoke-sp3.sh 5l1
```

Login giới hạn 5 lần mỗi phút cho mỗi IP: chạy sát nhau thì đổi `SMOKE_XFF`, `SO_XFF`. Sau HUP theo dõi log Go 5 phút, không có 5xx.

Mở thêm trang `/flash-sale` và ô chọn SKU ở trang tạo chiến dịch (tài khoản ADMIN) để thấy bằng mắt.

## 5. Lùi

Đổi ba rule thành `nest`, `kill -HUP` proxy. Không có dữ liệu phải dọn.

## 6. Khác Nest đã biết

- Tìm SKU có hạn 8 giây, hết hạn ra 500 (ID-015). Từ khoá thường mất 0,07–0,65 giây.
- Path viết hoa vẫn về Nest (ID-003).
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-160 đến NB-165. Đáng chú ý nhất là NB-160: khách xem được chiến dịch nháp.
