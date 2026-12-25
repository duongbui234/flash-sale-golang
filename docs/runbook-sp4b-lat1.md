# Runbook cắt SP4b lát 1 — giỏ hàng (7 route)

Quy trình mỗi lần cắt giống [runbook 3c–3g mục 4](runbook-cat-3c-3g.md#4-quy-trình-mỗi-lần-cắt) (smoke trước HUP → commit rule → pull → HUP → smoke → chốt chỉ đọc → theo dõi → ghi `cutover-log.md`). Ở đây chỉ ghi phần riêng của lát này.

Mọi bước trên dev là của chủ dự án.

## 1. Điều kiện

- Lát 0 đã deploy (`cutover-log.md`, 2026-12-25: Nest `3ed244e`).
- Binary Go từ commit `fc87036` trở đi. Dừng api cũ, chạy binary mới như [mục 3 của runbook 3c–3g](runbook-cat-3c-3g.md#3-chuẩn-bị-một-lần-trên-dev), rồi kiểm Go đã có route:

  ```bash
  curl -s -w ' %{http_code}\n' http://localhost:8180/api/v1/cart   # 401 "Token không tồn tại"; 404 = binary cũ
  ```

- Replaydiff 2026-12-25 với Nest `3ed244e`: 1496 cặp, 0 diff, dấu bảng `9b27188fd481be67`. Chạy lại: `RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run 'TestReplaydiff_4b1' -v` (Node `v24.15.0`).

  | Route | Cặp (ghi vào `cutover-log.md`) |
  |---|---|
  | `GET /api/v1/cart` | 105 |
  | `GET /api/v1/cart/validation` | 114 |
  | `PATCH /api/v1/cart/items/{id}/select` | 280 |
  | `PATCH /api/v1/cart/items/{id}` | 320 |
  | `DELETE /api/v1/cart/items/{id}` | 150 |
  | `POST /api/v1/cart/items` | 415 |
  | `DELETE /api/v1/cart` | 112 |

## 2. Thứ tự cắt

Thêm rule **trước** `- match: "*"` trong `routes.yaml`, đúng thứ tự dưới. Đã thử với đủ 7 rule trên máy phát triển: `go test ./internal/proxy ./cmd/api -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard'` xanh, không phải sửa test nào.

```yaml
# 4b1 — đọc (cắt chung một HUP)
- match: "GET /api/v1/cart"
  mode: go
- match: "GET /api/v1/cart/validation"
  mode: go
# 4b1 — ghi (từng rule, mỗi rule một HUP)
- match: "PATCH /api/v1/cart/items/{id}/select"
  mode: go
- match: "PATCH /api/v1/cart/items/{id}"
  mode: go
- match: "DELETE /api/v1/cart/items/{id}"
  mode: go
- match: "POST /api/v1/cart/items"
  mode: go
- match: "DELETE /api/v1/cart"
  mode: go
```

Hai route `GET` **có ghi**: user chưa có giỏ thì được tạo giỏ.

Nếu đồng ý cho ghi dev, chạy vòng thật (mục 5) một lần **trước** rule đầu tiên, rồi sau mỗi HUP.

## 3. Smoke

Lát `4b1`, 16 ca, không ghi DB. Không có ca `GET` kèm token (nó tạo giỏ). Ví dụ cho một rule, trước HUP (thẳng Go và Nest) rồi sau HUP (qua proxy):

```bash
set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
R="PATCH /api/v1/cart/items/{id}/select"
BASE=http://localhost:8180 scripts/smoke-sp3.sh 4b1 "$R"
SMOKE_XFF=10.150.4.7 BASE=http://localhost:8100 scripts/smoke-sp3.sh 4b1 "$R"
# …commit rule, pull, HUP…
SMOKE_XFF=10.150.5.7 scripts/smoke-sp3.sh 4b1 "$R"
```

Login giới hạn 5 lần mỗi phút cho mỗi IP: chạy nhiều rule liên tiếp thì đổi `SMOKE_XFF` hay chờ. Bỏ `"$R"` để chạy cả 16 ca.

## 4. Chốt chỉ đọc (trước và sau mỗi lần cắt)

```bash
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
q "SELECT count(*) FROM (SELECT user_id FROM trading.carts WHERE status='ACTIVE' AND user_id IS NOT NULL GROUP BY user_id HAVING count(*)>1) t"   # mốc 0
q "SELECT count(*) FROM (SELECT cart_id, sku_id FROM trading.cart_items GROUP BY 1,2 HAVING count(*)>1) t"                                   # mốc 1214
```

Mốc đo 2026-12-25. Hai số không được tăng. Tăng thì xem dòng mới được tạo lúc nào trước khi kết luận: Nest cũng tạo được trùng khi hai request chạy song song (NB-114, NB-115).

## 5. Vòng thật — GHI DEV, chỉ làm khi chủ dự án đồng ý

Smoke chỉ đi tới guard và DTO (401/403/400), không chứng minh Go đọc hay ghi được giỏ thật. Khối lệnh dưới làm việc đó. Cả hai backend đều có đủ 7 route nên chạy được ở mọi thời điểm:

1. trước rule đầu tiên, làm mốc qua Nest;
2. sau HUP của hai rule `GET`;
3. sau HUP của mỗi rule ghi.

Lỗi ở lượt nào thì lùi rule vừa cắt (mục 6). Checkout vẫn ở Nest nên bước `preview-discount` kiểm luôn Nest đọc được giỏ do Go ghi. Để lại cho `user_049991` một giỏ rỗng (dùng lại giữa các lượt) và vài dòng audit mỗi lượt.

Đã chạy trên dev 2026-12-25 trước khi cắt và sau mỗi rule, mọi dòng khớp (`cutover-log.md`). Login giới hạn 5 lần mỗi phút cho mỗi IP: chạy nhiều lượt sát nhau thì đổi `X-Forwarded-For` trong khối lệnh, nếu không login ra 429 và mọi bước sau ra 401.

```bash
set -a; . ./.env; set +a
B=http://localhost:8000; D=$(mktemp -d); JAR=$D/jar
json() { python3 -c "import json,sys; d=json.load(open('$D/out')); print($1)"; }

printf '{"email":"user_049991@flashsale.com","password":"%s"}' "$SEED_USER_PASSWORD" |
  curl -s -o $D/out -c $JAR -X POST $B/api/v1/auth/login -H 'Content-Type: application/json' -H 'X-Forwarded-For: 10.150.6.7' --data-binary @-
TOKEN=$(json "d['data']['accessToken']"); CSRF=$(awk '$6=="XSRF-TOKEN"{print $7}' $JAR | tail -1)

# goi METHOD PATH [THÂN] — in status, giữ thân ở $D/out
goi() {
  local a=(-s -o $D/out -w "$1 $2 → %{http_code}\n" -X "$1" "$B/api/v1$2" -H "Authorization: Bearer $TOKEN" -H "X-XSRF-TOKEN: $CSRF" -b $JAR)
  [[ -n "${3:-}" ]] && a+=(-H 'Content-Type: application/json' --data-binary "$3")
  curl "${a[@]}"
}

SKU=$(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres psql -X -q -At -U root -d flashsale -c "
  SELECT k.id FROM catalog.product_skus k JOIN catalog.products p ON p.id=k.product_id JOIN catalog.shops s ON s.id=p.shop_id
  JOIN catalog.inventories i ON i.sku_id=k.id
  WHERE k.status=1 AND p.status=1 AND p.deleted=0 AND s.status=1 AND s.deleted=0 AND i.total_stock-i.reserved_stock>=5
  ORDER BY k.id LIMIT 1")

dong() { json "[i for s in d['data']['shops'] for i in s['items'] if i['skuId']=='$SKU'][0]['$1']"; }

goi GET /cart                                                              # 200
goi POST /cart/items "{\"skuId\":\"$SKU\",\"quantity\":1}"                 # 201
ID=$(dong id); V=$(dong version)
goi POST /checkout/preview-discount '{}'                                   # 201, Nest đọc giỏ
json "d['data']['blocking'], len(d['data']['perOrder'])"                    # [] và ≥ 1
goi PATCH /cart/items/$ID "{\"quantity\":2,\"expectedVersion\":$V}"        # 200
goi PATCH /cart/items/$ID/select "{\"isSelected\":false,\"expectedVersion\":$((V+1))}"  # 200
goi PATCH /cart/items/$ID/select "{\"isSelected\":true,\"expectedVersion\":$((V+2))}"   # 200
goi GET /cart/validation                                                   # 200
json "d['data']['ok'], d['data']['blocking']"                              # True []
goi PATCH /cart/items/$ID "{\"quantity\":3,\"expectedVersion\":$V}"        # 409 CART_ITEM_VERSION_CONFLICT
goi DELETE /cart/items/$ID                                                 # 200
goi DELETE /cart                                                           # 200
json "d['data']['totalItemCount']"                                         # 0

goi POST /auth/logout; rm -rf $D
```

## 6. Lùi

Từng rule: đổi `mode: go` thành `nest` (hay xoá rule), `kill -HUP` proxy. Giỏ Go đã ghi thì Nest đọc và sửa tiếp được (`TestCart_XenKeGoNest`, `TestCart_DuaGoNest`: hai bên ghi chung một database, sửa đua cùng version thì đúng một bên thắng).

## 7. Khác Nest đã biết

- Thân `application/x-www-form-urlencoded`: Go không parse (ID-023, có sẵn từ SP3).
- Lỗi của Nest được giữ nguyên: `nest-bugs.md` NB-114 đến NB-119.
