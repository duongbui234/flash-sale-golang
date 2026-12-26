# Runbook cắt SP5 lát 3: quản trị chiến dịch flash sale (6 route)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt) (smoke trước HUP → commit rule → pull → HUP → smoke → theo dõi → ghi `cutover-log.md`). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án. **Hai vòng thật ở mục 5 cần duyệt riêng.** Proxy dev ở cổng **8010**.

| Route | Cặp replay với Nest `b3212fc`, 0 diff |
|---|---|
| `POST /api/v1/flash-sale/campaigns` | 930 |
| `PATCH /api/v1/flash-sale/campaigns/{id}` | 485 |
| `POST /api/v1/flash-sale/campaigns/{id}/items` | 560 |
| `DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}` | 265 |
| `POST /api/v1/flash-sale/campaigns/{id}/schedule` | 205 |
| `POST /api/v1/flash-sale/campaigns/{id}/cancel` | 205 |

Ba route người mua (`queue/join`, `queue/position`, `purchase`) vẫn ở Nest tới lát 4.

## 1. Điều kiện

- CI của commit lát 3 xanh. Nest `b3212fc` đang chạy.
- Worker `flash-sale` đang chạy ở **Go** (từ 2026-12-26): chiến dịch Go lên lịch không có job BullMQ, chỉ bộ chạy lịch của Go thấy.

  ```bash
  grep '^NEST_WORKERS_OFF=' /home/ddevtk/code/flash-sale/backend/.env | tr -d '\r' | tr '=,' '\n\n' | grep -x flash-sale   # in flash-sale
  grep '^GO_WORKERS_ON=' .env | tr -d '\r' | tr '=,' '\n\n' | grep -x flash-sale                                            # in flash-sale
  ```

- Ghi mốc cho mục 6. **Chỉ đọc:**

  ```bash
  q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
  q "SELECT count(*), sum(flash_sale_stock + flash_sale_reserved + flash_sale_sold) FROM catalog.inventories"   # 2026-12-26: 377411|2059752
  date -u '+%F %T'                                                                                              # GIO
  ```

## 2. Thay binary Go: GHI DEV

Khai các hàm `bat`, `batgo`, `batproxy` ở [mục 2 của runbook lát 2](runbook-sp5-lat2.md#2-thay-binary-go-ghi-dev), rồi:

```bash
cd /home/ddevtk/code/flash-sale-golang
cp bin/api bin/api.f135d9d && cp bin/logs/go-api.log bin/logs/go-api.f135d9d.log   # bản để lùi
T=$(mktemp -d) && git clone -q . "$T/go" && ( cd "$T/go" && go build -o "$OLDPWD/bin/api.moi" ./cmd/api )
go version -m bin/api.moi | grep vcs                                               # revision đúng commit cần, modified=false
batgo
```

`GO_WORKERS_ON` giữ nguyên. Proxy không cần thay binary.

## 3. Smoke trước HUP

Lát `5l3`, 23 ca, không ghi DB: mỗi route có 401 và 403 (USER), ADMIN có 400 thân sai và 404 id không có. Khác các lát trước, smoke này đăng nhập **cả ADMIN**, nên thêm một cặp dòng audit login/logout.

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
SMOKE_XFF=10.150.4.14 BASE=http://localhost:8180 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 5l3
SMOKE_XFF=10.150.4.15 BASE=http://localhost:8100 scripts/smoke-sp3.sh 5l3
```

Cả hai phải `23/23`, thoát 0. Khác thì DỪNG.

## 4. Cắt: một commit, một HUP

Sáu route cắt chung một lần: thêm item ở Go mà huỷ ở Nest thì thứ tự khoá lệch nhau (ID-049), và admin thấy một trang quản trị nửa này nửa kia.

Thêm **trước** `- match: "*"` trong `routes.yaml`:

```yaml
# SP5 lát 3 — quản trị chiến dịch flash sale (docs/runbook-sp5-lat3.md).
- match: "POST /api/v1/flash-sale/campaigns"
  mode: go
- match: "PATCH /api/v1/flash-sale/campaigns/{id}"
  mode: go
- match: "POST /api/v1/flash-sale/campaigns/{id}/items"
  mode: go
- match: "DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}"
  mode: go
- match: "POST /api/v1/flash-sale/campaigns/{id}/schedule"
  mode: go
- match: "POST /api/v1/flash-sale/campaigns/{id}/cancel"
  mode: go
```

**Cùng commit đó** khai corpus replay của lát vào cổng golden, không thì CI đỏ ở `TestGoldenFixture_MoiRuleShadowGoCoGolden`:

```bash
sed -i 's/"don", "hoan", "flash-doc"}/"don", "hoan", "flash-doc", "flash-quantri"}/; s/^\/\/ flash-doc SP5 lát 1\.$/\/\/ flash-doc SP5 lát 1, flash-quantri SP5 lát 3./' cmd/api/golden_fixture_test.go
```

Đã thử cả hai thay đổi trong một bản clone trên `baf447f` (2026-12-26): `go test ./internal/proxy ./cmd/api -short` xanh, 648 test. `internal/proxy/routes_test.go` không phải sửa.

Commit `cut(flash-sale): sáu route quản trị sang go (SP5 lát 3)`, push, chờ CI xanh, rồi trên dev `git pull --ff-only` và `kill -HUP` proxy. Sau HUP:

```bash
SMOKE_XFF=10.150.5.14 BASE=http://localhost:8010 GO_LOG=bin/logs/go-api.log scripts/smoke-sp3.sh 5l3   # 23/23, mọi ca go=có
```

## 5. Vòng thật: GHI DEV, duyệt riêng

SKU thử như lát 2. Đường của script đi qua proxy, nên sáu route là của Go.

```bash
set -a; . ./.env; set +a
export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH
SKU=019ea7e9-ff44-7524-8f1e-98ff3e90d1f5
node scripts/vong-chien-dich-5l2.mjs --thu quan-tri $SKU   # chỉ kiểm điều kiện
node scripts/vong-chien-dich-5l2.mjs quan-tri $SKU         # vài giây
node scripts/vong-chien-dich-5l2.mjs --thu chien-dich $SKU user_04999{1,2,3}@flashsale.com
node scripts/vong-chien-dich-5l2.mjs chien-dich $SKU user_04999{1,2,3}@flashsale.com   # khoảng 9 phút
```

Mỗi vòng chỉ đạt khi thoát 0 và dòng cuối là `mọi bước ĐẠT`.

- `quan-tri`: tạo → sửa → thêm 5 suất → xoá → thêm lại → lên lịch → huỷ, kho về như đầu. Để lại một chiến dịch `CANCELLED`, ba dòng audit và outbox của nó.
- `chien-dich`: như [mục 5 của runbook lát 2](runbook-sp5-lat2.md#5-thử-một-chiến-dịch-thật-ghi-dev-duyệt-riêng). Đây là lần đầu trên dev một chiến dịch **do Go lên lịch** chạy trọn vòng. Tên chiến dịch vẫn ghi "lát 2".

Đã diễn tập ngày 2026-12-26 trên hạ tầng tạm với Nest `b3212fc`, Go và proxy thật: smoke 23/23 ở cả Go và Nest, `quan-tri` đạt qua cả hai, `chien-dich` qua Go.

## 6. Chốt chỉ đọc

Ngay sau mục 4, sau mục 5, và một ngày sau. `q` và `GIO` ở mục 1.

```bash
# tổng ngân sách + giữ + bán: bằng mốc ở mục 1 nếu không ai nạp thêm ngân sách
q "SELECT count(*), sum(flash_sale_stock + flash_sale_reserved + flash_sale_sold) FROM catalog.inventories"
# số âm: 0
q "SELECT count(*) FROM catalog.inventories WHERE flash_sale_stock < 0 OR flash_sale_reserved < 0 OR flash_sale_sold < 0"
# suất đang giữ khác tổng item của chiến dịch chưa kết thúc: chỉ SKU seed 5b1b0000-0000-7000-8000-000000000304 (giữ 2, item 0)
q "SELECT i.sku_id, i.flash_sale_reserved, coalesce(m.muon, 0) FROM catalog.inventories i LEFT JOIN (SELECT t.sku_id, sum(t.allocated_stock - t.sold_count) muon FROM marketing.flash_sale_items t JOIN marketing.flash_sale_campaigns c ON c.id = t.campaign_id WHERE c.status NOT IN ('ENDED','CANCELLED') GROUP BY 1) m ON m.sku_id = i.sku_id WHERE i.flash_sale_reserved <> coalesce(m.muon, 0)"
# 5xx ở sáu route: rỗng
curl -s http://localhost:8180/api/v1/metrics | grep '^http_requests_total' | grep 'status_code="5' | grep flash-sale
grep '"level":"ERROR"' bin/logs/go-api.log | grep -i 'flash' | tail     # rỗng
mqq orders.stock-reservation.q $DLQ_ALL                                  # DLQ không tăng (mqq: mục 1 của runbook lát 2)
```

Có DRAFT của admin đang soạn thì câu thứ ba vẫn đúng: item của DRAFT đã giữ suất.

Xong thì ghi sáu dòng vào `docs/cutover-log.md`.

## 7. Lùi: GHI DEV

Đổi sáu rule thành `nest` (hay bỏ đi), `kill -HUP` proxy. Lúc nào cũng được khi worker `flash-sale` **còn ở Go**: chiến dịch Nest lên lịch thì Go vẫn thấy trong DB. Không có dữ liệu phải dọn.

- Chiến dịch Go đã lên lịch không có job BullMQ. Muốn lùi cả worker `flash-sale` về Nest thì xem [mục 8 của runbook lát 2](runbook-sp5-lat2.md#8-lùi-ghi-dev).
- Lùi binary về `bin/api.f135d9d`: đổi sáu rule trước, bản cũ không có sáu route nên trả 404.

## 8. Khác Nest đã biết

- ID-047: lên lịch chỉ đổi trạng thái trong DB, không cần xếp job.
- ID-049: thêm item và huỷ khoá kho theo thứ tự SKU, nên không khoá chéo với đặt hàng (trừ giỏ nhiều shop, NB-133).
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-171 đến NB-179. Đáng chú ý với admin: giá flash sale chỉ nhận số nguyên (NB-173), nhật ký không ghi ai lên lịch hay huỷ (NB-174), SKU đã ngừng bán vẫn thêm được (NB-175).
