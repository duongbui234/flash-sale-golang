# Runbook cắt route lát 3c–3g trên dev

Dành cho người vận hành dev. Mỗi bước có lệnh chạy được. Không bước nào cần tài khoản SELLER hay ADMIN, và smoke mặc định không ghi DB hay MinIO. Các bước **có ghi** MinIO/DB dev được đánh dấu **GHI DEV — chỉ làm khi chủ dự án đồng ý**.

Hiện trạng (master `1662799`): 54 route của 3c–3g đã có trên Go, replaydiff với Nest thật 0 diff. `routes.yaml` vẫn chỉ có 26 rule `go`. Cắt hết theo runbook này thì lên **78 rule `go`**: 52 route mới cộng 26 cũ. Hai route giữ `nest` chờ chủ dự án quyết, xem mục 6.

Đường dẫn trên dev (như các lát trước):

- Go: `/home/ddevtk/code/flash-sale-golang`. Go api nghe `:8180`, shadowproxy nghe `:8000` và nạp `routes.yaml` của checkout này.
- Nest: `/home/ddevtk/code/flash-sale`. Nest nghe `:8100`.

Đường dẫn khác thì sửa trong lệnh.

## 1. Việc trong repo phải xong trước lần cắt đầu tiên

Thêm rule `go` mới vào `routes.yaml` từng làm **CI đỏ** ở hai chỗ (đã thử trên bản sao `routes.yaml` có đủ rule mới). Chỗ (a) đã sửa; chỗ (b) sửa trong từng commit cắt.

**(a) `TestGoldenFixture_MoiRuleShadowGoCoGolden` — đã xử lý (cách B, chủ dự án chọn 2026-12-13).**

Test này đòi mỗi rule `go` có ít nhất một request khớp rule trong bằng chứng. Ngoài golden sống và golden offline `*.json`, test giờ đếm cả corpus replaydiff `test/golden/offline/{shop,product-image,upload,product,voucher,review}.muc.jsonl` (danh sách `corpusReplaydiffPhuRule` trong `cmd/api/golden_fixture_test.go`). Đã thử với đủ 52 rule mới: test xanh, và một rule `go` không có corpus vẫn bị bắt. CI không phát lại response Nest đã chụp cho 3c–3g; bằng chứng so với Nest là replaydiff, chạy tay trước khi cắt:

```bash
RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run 'TestReplaydiff_3(c|d1|d2|e|f|g)' -v
```

**(b) `internal/proxy/routes_test.go`.** Vài ca đang khẳng định path rơi về `"*"`. Sửa trong **cùng commit** cắt rule tương ứng:

| Cắt rule | Dòng test (khoảng) | Đổi `"*"` thành |
|---|---|---|
| `GET /api/v1/reviews/me` (3g) | `TestRoutesYAML_ProductReviews`, `{"GET", "/api/v1/reviews/me", "*"}` | `"GET /api/v1/reviews/me"` |
| `PATCH /api/v1/products/{id}` (3e) | `TestRoutesYAML_ProductsDetail`, `{"PATCH", "/api/v1/products/" + uuid, "*"}` | `"PATCH /api/v1/products/{id}"` |
| `DELETE /api/v1/products/{id}` (3e) | cùng test, dòng DELETE | `"DELETE /api/v1/products/{id}"` |
| `POST /api/v1/products` (3e) | `TestRoutesYAML_ProductsList`, `{"POST", "/api/v1/products", "*"}` | `"POST /api/v1/products"` |

Kiểm local trước mỗi commit cắt:

```bash
go test ./internal/proxy ./cmd/api -count=1 -run 'TestRoutesYAML|TestGoldenFixture_MoiRuleShadowGoCoGolden|TestHopDongRouteGuard'
```

## 2. Thứ tự gợi ý

| # | Lát | Lý do |
|---|---|---|
| 1 | 3c shop + seller-application (10 rule) | Không MinIO, không outbox, không tiền. Rủi ro thấp nhất, dùng để chạy thử quy trình. |
| 2 | 3e product ghi (7 rule) | Không MinIO. Có ownership, recent-auth, outbox: cắt từng rule. Cắt trước 3d.1 vì ảnh sản phẩm dùng chung luật sở hữu product. |
| 3 | 3d.1 ảnh sản phẩm (3 rule) | Không MinIO (chỉ ghi URL vào DB). Đi ngay sau 3e cho trọn module product. |
| 4 | 3f voucher (14 rule `go` + 1 rule `nest`) | Đụng tiền: cần TZ Go = Nest. Đọc trước, ghi sau, từng rule. |
| 5 | 3d.2 upload + logo shop (7 rule) | Cần `MINIO_*` của Go giống Nest. Smoke ghi thật lên MinIO cần chủ dự án đồng ý. |
| 6 | 3g review ghi (11 rule) | Cuối cùng: dùng idempotency, và gắn media phụ thuộc host MinIO (so chuỗi URL). |

Mỗi lát xong, ổn định ít nhất vài giờ (không 5xx lạ, mục 4 bước 7) rồi mới sang lát sau.

## 3. Chuẩn bị một lần trên dev

**P1. Binary Go api phải từ master `1662799` trở về sau.** Log 3b ghi dev đang chạy binary `be29e9b`, chưa có route nào của 3c–3g. Lịch sử git được viết lại ngày 2026-12-13 (bỏ tên Claude khỏi commit, cây file giữ nguyên), nên mọi mã commit trước ngày đó đều đổi: `520b187` cũ là `1662799`, `be29e9b` cũ là `b6f5a27`. Binary build trước ngày đó vẫn in mã cũ trong `vcs.revision`. Checkout trên dev phải chạy `git fetch && git reset --hard origin/master` một lần (khi không có sửa đổi riêng) thì `git pull --ff-only` mới chạy lại được. Xem binary đang chạy:

```bash
PG=$(ss -ltnpH 'sport = :8180' | grep -oP 'pid=\K[0-9]+' | head -1); ps -o pid=,lstart=,args= -p "$PG"
go version -m "$(readlink -f /proc/$PG/exe)" | grep -E 'vcs.revision|vcs.modified'
```

Revision là mã cũ (trước 2026-12-13) hay cũ hơn `1662799` thì build lại và khởi động lại Go api **lúc dev rảnh**. Khởi động lại làm 26 route đang `go` gián đoạn vài giây.

```bash
cd /home/ddevtk/code/flash-sale-golang && git pull --ff-only && git log -1 --format='%h %s'
go build -o bin/api ./cmd/api && go version -m bin/api | grep vcs.revision
# dừng Go api cũ và chạy bin/api theo đúng cách bạn vẫn chạy (cùng .env, cùng cổng :8180)
```

Sau khi Go lên lại, kiểm ba điều:

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://localhost:8000/api/v1/categories/tree          # 200: route go cũ chạy
curl -s -X POST http://localhost:8180/api/v1/seller-application/apply -H 'Content-Type: application/json' -d '{}'
# Mong: 401 "Token không tồn tại". Nếu ra 404 "Cannot POST …" thì binary vẫn cũ.
curl -s http://localhost:8180/api/v1/metrics | grep -c '^http_requests_total'                         # > 0
```

**P2. Code Nest trên dev phải bằng oracle `475ac71`** ở các module liên quan (R1, 2026-12-20: oracle đổi từ `e250ac0` sang `475ac71` theo QĐ4-4 của spec SP4; Go đã bắt kịp 32 commit giữa hai bản). Replaydiff đã so với đúng bản này.

```bash
cd /home/ddevtk/code/flash-sale && git log -1 --format='%h %ci'
git diff --stat 475ac71 -- backend/src/modules/{shop,seller-application,product,product-image,upload,voucher,review,idempotency,authz,outbox,audit} backend/src/core/storage backend/src/common backend/package.json backend/pnpm-lock.yaml
```

Đạt khi `diff --stat` rỗng. Có khác thì DỪNG: chạy lại replaydiff với dist Nest của dev (`NEST_BACKEND=<thư mục backend dev> RUN_REPLAYDIFF=1 go test ./cmd/api -run 'TestReplaydiff_3(c|d1|d2|e|f|g)' -count=1 -v`) trước khi cắt.

**P3. TZ và `MINIO_*` của Go phải giống Nest.** Lệnh dưới chỉ in độ dài và `khop`/`LECH`, không in giá trị. Nest thường đọc `MINIO_*` từ file `.env` (dotenv), nên lệnh thử environ của tiến trình trước, rồi đến file `.env` của Nest.

```bash
NEST_ENV=/home/ddevtk/code/flash-sale/backend/.env   # sửa nếu .env của Nest nằm chỗ khác
PG=$(ss -ltnpH 'sport = :8180' | grep -oP 'pid=\K[0-9]+' | head -1)
PN=$(ss -ltnpH 'sport = :8100' | grep -oP 'pid=\K[0-9]+' | head -1)
lay() { v=$(tr '\0' '\n' < /proc/$1/environ | sed -n "s/^$2=//p" | tail -1)
        if [ -z "$v" ] && [ "$1" = "$PN" ]; then v=$(sed -n "s/^$2=//p" "$NEST_ENV" | tail -1 | tr -d "\"'"); fi
        printf %s "$v"; }
for k in TZ MINIO_ENDPOINT MINIO_PORT MINIO_USE_SSL MINIO_BUCKET MINIO_ACCESS_KEY MINIO_SECRET_KEY; do
  a=$(lay "$PN" $k); b=$(lay "$PG" $k); [ "$a" = "$b" ] && kq=khop || kq=LECH
  echo "$k nest=${#a} go=${#b} byte $kq"
done
```

- `TZ` phải `khop` trước khi cắt 3d.2 và 3f. Cả hai rỗng cũng được nếu Nest và Go chạy trên cùng máy (cùng `/etc/localtime`). Nếu một bên chạy trong container: so `date +%z` trong container với ngoài máy.
- Bảy dòng `MINIO_*` phải `khop` trước khi cắt 3d.2 và 3g. Thiếu `MINIO_*`, Go vẫn chạy nhưng 7 route upload/logo trả 500, và URL media của review lệch với Nest. Sửa `.env` của Go rồi khởi động lại Go api (như P1).

**P4. Tài khoản smoke.** Dùng một tài khoản USER dự trữ chưa dùng cho việc khác, ví dụ `user_049991@flashsale.com` như các lát trước. Mật khẩu lấy từ `SEED_USER_PASSWORD` trong `.env`. Không dùng `SMOKE_USER`, SELLER hay ADMIN; script tự từ chối các tài khoản đó.

**P5. Đúng một tiến trình proxy:**

```bash
P=$(ss -ltnpH 'sport = :8000' | grep -oP 'pid=\K[0-9]+' | head -1); ps -o pid=,args= -p "$P"
```

`args` phải là binary shadowproxy, không phải tiến trình `go run` cha.

**P6. Script smoke** `scripts/smoke-sp3.sh` (có trong repo). Mỗi ca chỉ đi đường dừng trước khi chạm dữ liệu:

- không token ⇒ 401 `Token không tồn tại`;
- token USER thiếu CSRF ⇒ 403 `CSRF token invalid or missing`;
- USER có CSRF nhưng thiếu quyền ⇒ 403 `Permission denied: USER lacks '…'`;
- thân sai, id không phải uuid, hay thiếu `Idempotency-Key` ⇒ 400;
- GET chỉ đọc ⇒ 200 hay 404.

Tác dụng phụ: một lần login/logout (2 dòng audit), và khoá rate limit Redis của chính tài khoản smoke. Ca 3g dùng 1/3 lượt `POST /reviews` mỗi giờ và 1/5 lượt báo cáo mỗi ngày. Login giới hạn 5 lần mỗi phút cho mỗi IP, nên chạy lại cùng lát thì cách nhau ít nhất 15 giây, hoặc đặt `SMOKE_XFF` khác. Đã thử trên router Go thật: 145/145 ca đạt, sau đó DB không có dòng ghi nào ngoài audit login/logout.

```bash
cd /home/ddevtk/code/flash-sale-golang && set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
export GO_LOG=/đường/dẫn/log-json-của-go-api   # tuỳ chọn: in "go=có" khi request tới Go
```

## 4. Quy trình mỗi lần cắt

Rule ghi cắt **từng rule một** (ownership, recent-auth, outbox, idempotency, tiền: spec quy trình nhanh dòng 21). GET chỉ đọc của cùng một lát được cắt chung một lần HUP. Mỗi lần cắt:

1. **Smoke trước HUP, thẳng Go và Nest.** Go phải có route; Nest là mốc so:

   ```bash
   BASE=http://localhost:8180 scripts/smoke-sp3.sh 3e "PATCH /api/v1/products/{id}/skus/{skuId}"
   SMOKE_XFF=10.150.4.1 BASE=http://localhost:8100 scripts/smoke-sp3.sh 3e "PATCH /api/v1/products/{id}/skus/{skuId}"
   ```

   Cả hai phải `exit 0` (chuỗi rule phải giống hệt trong `routes.yaml`). Khác ⇒ DỪNG.

2. **Commit cắt** (repo, master): thêm dòng rule ở mục 5 vào `routes.yaml`, **trước** `- match: "*"`, đúng thứ tự trong khối. Sửa `routes_test.go` nếu bảng 1(b) có dòng tương ứng. Chạy lệnh kiểm local ở mục 1, push, chờ CI xanh.

3. **Trên dev, cập nhật checkout và kiểm rule:**

   ```bash
   git -C /home/ddevtk/code/flash-sale-golang pull --ff-only
   grep -n -A1 'PATCH /api/v1/products/{id}/skus/{skuId}' /home/ddevtk/code/flash-sale-golang/routes.yaml
   ```

4. **HUP đúng proxy** (pid như P5), rồi xem log proxy có dòng `đã nạp lại routes.yaml`. Thấy `nạp lại routes.yaml thất bại` ⇒ proxy vẫn chạy bảng cũ: DỪNG, sửa file.

   ```bash
   kill -HUP "$P"
   ```

5. **Smoke sau HUP qua proxy:**

   ```bash
   scripts/smoke-sp3.sh 3e "PATCH /api/v1/products/{id}/skus/{skuId}"
   ```

   Đạt khi `exit 0`. Có `GO_LOG` thì mọi ca phải `go=có`.

6. **Chốt chỉ đọc** theo lát (mục 5). Mẫu lệnh, giao dịch chỉ đọc:

   ```bash
   q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
   ```

7. **Theo dõi sau cắt** (vài giờ đầu):

   ```bash
   curl -s http://localhost:8180/api/v1/metrics | grep '^http_requests_total' | grep 'status_code="5'
   ```

   Không có dòng 5xx mới cho route vừa cắt. Có `GO_LOG` thì xem thêm `"level":"ERROR"` trong log Go. Readiness `/health/ready` 503 ở cả Nest và Go là chuyện cũ, không do lần cắt.

8. **Ghi một dòng vào bảng `docs/cutover-log.md`:** ngày, rule, `nest → go`, số cặp replaydiff của route (lấy từ phiếu module), 0 diff, `—` cho ba cột shadow. "Ghi chú" ghi: binary Go (P1), giờ HUP, kết quả smoke (số ca, XFF), chốt chỉ đọc. Commit lên master.

**Rollback** một rule: xoá dòng đó khỏi `routes.yaml` (hoặc đổi `mode: nest`), `git pull` trên dev, `kill -HUP`, thêm dòng `go → nest` kèm lý do vào bảng. Gấp thì sửa thẳng `routes.yaml` trên checkout dev rồi HUP, commit sau. Dữ liệu Go đã ghi **không** bị hoàn tác. Nest đọc tiếp được vì cùng bảng, cùng dạng cột (replaydiff so cả trạng thái DB sau mỗi bước).

## 5. Từng lát

Rule nào ở dưới cũng đặt trước `- match: "*"`. Thứ tự trong mỗi khối là thứ tự cắt, và cũng là thứ tự dòng trong file.

### 5.1. Lát 3c — seller-application và shop (10 rule, smoke `3c`, 27 ca)

```yaml
# 3c — đọc (cắt chung một HUP)
- match: "GET /api/v1/seller-application/me"
  mode: go
- match: "GET /api/v1/seller-application/pending"
  mode: go
- match: "GET /api/v1/shops/admin/list"
  mode: go
# 3c — ghi (từng rule)
- match: "POST /api/v1/seller-application/apply"
  mode: go
- match: "PATCH /api/v1/seller-application/{id}/reject"
  mode: go
- match: "PATCH /api/v1/seller-application/{id}/approve"
  mode: go
- match: "PATCH /api/v1/shops/me"
  mode: go
- match: "PATCH /api/v1/shops/me/status"
  mode: go
- match: "PATCH /api/v1/shops/admin/{id}/ban"
  mode: go
- match: "PATCH /api/v1/shops/admin/{id}/unban"
  mode: go
```

`GET /api/v1/shops/me` **giữ `mode: nest`**, không đổi dòng đó (mục 6).

Chốt chỉ đọc sau smoke (tài khoản smoke không có đơn người bán; hai số cuối so trước và sau HUP):

```bash
q "SELECT count(*) FROM iam.seller_applications sa JOIN iam.users u ON u.id = sa.user_id WHERE u.email = '$SMOKE_EMAIL'"   # 0
q "SELECT action, count(*) FROM platform.audit_logs WHERE created_at > now() - interval '1 hour' AND (action LIKE 'shop.%' OR action LIKE 'seller_application.%') GROUP BY 1"
```

Dòng audit `shop.*`, `seller_application.*` chỉ xuất hiện khi có seller/admin thật thao tác; smoke không tạo dòng nào.

### 5.2. Lát 3e — product ghi (7 rule, smoke `3e`, 21 ca)

```yaml
- match: "PATCH /api/v1/products/{id}/skus/{skuId}"
  mode: go
- match: "POST /api/v1/products/{id}/attributes"
  mode: go
- match: "POST /api/v1/products/{id}/skus"
  mode: go
- match: "PATCH /api/v1/products/{id}"
  mode: go
- match: "DELETE /api/v1/products/{id}"
  mode: go
- match: "PATCH /api/v1/products/{id}/restore"
  mode: go
- match: "POST /api/v1/products"
  mode: go
```

`PATCH {id}`, `DELETE {id}`, `POST /products` cần sửa `routes_test.go` cùng commit (bảng 1b).

Theo dõi outbox. Go ghi sự kiện trong cùng giao dịch, publisher của Nest vẫn phát như cũ. Sự kiện `PENDING` quá 1 phút là bất thường:

```bash
q "SELECT status, count(*), max(created_at) FROM platform.outbox_events WHERE created_at > now() - interval '1 hour' GROUP BY 1"
q "SELECT count(*) FROM platform.outbox_events WHERE status = 'PENDING' AND created_at < now() - interval '1 minute'"
```

Sự kiện Go ghi có `trace_context` NULL (ID-040, đã biết, không phải lỗi).

### 5.3. Lát 3d.1 — ảnh sản phẩm (3 rule, smoke `3d1`, 9 ca)

```yaml
- match: "POST /api/v1/products/{productId}/images"
  mode: go
- match: "PATCH /api/v1/products/{productId}/images/{imageId}/main"
  mode: go
- match: "DELETE /api/v1/products/{productId}/images/{imageId}"
  mode: go
```

Lát này không gọi MinIO. "Một ảnh chính mỗi sản phẩm" do index `ux_product_images_main` của DB giữ, nên không cần chốt riêng. Sau khi có traffic seller thật, xem ảnh mới ghi:

```bash
q "SELECT count(*), count(*) FILTER (WHERE is_main) FROM catalog.product_images WHERE created_at > now() - interval '1 hour'"
```

### 5.4. Lát 3f — voucher (14 rule `go` + 1 rule `nest`, smoke `3f`, 37 ca)

Điều kiện: P3 dòng `TZ` là `khop`.

```yaml
# 3f — đọc (cắt chung một HUP; dòng vouchers/my PHẢI đứng trước vouchers/{code})
- match: "GET /api/v1/vouchers"
  mode: go
- match: "GET /api/v1/vouchers/my"
  mode: nest
- match: "GET /api/v1/vouchers/{code}"
  mode: go
- match: "GET /api/v1/shops/{id}/vouchers"
  mode: go
- match: "GET /api/v1/dashboard/vouchers"
  mode: go
- match: "GET /api/v1/dashboard/vouchers/{id}/stats"
  mode: go
- match: "GET /api/v1/admin/vouchers"
  mode: go
- match: "GET /api/v1/admin/vouchers/{id}/audit"
  mode: go
# 3f — ghi (từng rule)
- match: "POST /api/v1/vouchers/claim"
  mode: go
- match: "POST /api/v1/dashboard/vouchers"
  mode: go
- match: "PATCH /api/v1/dashboard/vouchers/{id}"
  mode: go
- match: "DELETE /api/v1/dashboard/vouchers/{id}"
  mode: go
- match: "POST /api/v1/admin/vouchers"
  mode: go
- match: "PATCH /api/v1/admin/vouchers/{id}"
  mode: go
- match: "DELETE /api/v1/admin/vouchers/{id}"
  mode: go
```

Vì sao `GET /vouchers/my` ở `nest`: xem mục 6. Smoke của lát vẫn kiểm `/vouchers/my` ⇒ 200 (qua Nest).

Chốt sau smoke. Tài khoản smoke không nhận voucher nào (claim chỉ gửi thân rỗng ⇒ 400):

```bash
q "SELECT count(*) FROM marketing.voucher_wallets w JOIN iam.users u ON u.id = w.user_id WHERE u.email = '$SMOKE_EMAIL' AND w.claimed_at > now() - interval '1 hour'"   # 0
```

Không nhận hay tạo voucher bằng tài khoản thật trên dev.

### 5.5. Lát 3d.2 — upload và logo shop (7 rule, smoke `3d2`, 21 ca)

Điều kiện: P3 có `TZ` và bảy dòng `MINIO_*` đều `khop`. Smoke mặc định **không** gọi MinIO: USER không có `upload:create` hay `shop:update` nên dừng ở 403, còn `review-image/video` dừng ở 400 vì thân rỗng.

```yaml
- match: "POST /api/v1/upload/presigned"
  mode: go
- match: "POST /api/v1/upload/confirm"
  mode: go
- match: "DELETE /api/v1/upload/{id}"
  mode: go
- match: "POST /api/v1/upload/review-image"
  mode: go
- match: "POST /api/v1/upload/review-video"
  mode: go
- match: "POST /api/v1/shops/me/logo/upload-url"
  mode: go
- match: "PATCH /api/v1/shops/me/logo/confirm"
  mode: go
```

Theo dõi file treo (cron dọn rác của Nest vẫn chạy trên cùng bảng):

```bash
q "SELECT status, count(*) FROM platform.file_objects WHERE created_at > now() - interval '1 hour' GROUP BY 1"
```

`FAILED` tăng bất thường sau cắt ⇒ xem log Go (HEAD object lệch size/mime) trước khi cắt rule tiếp.

**Smoke ghi thật (tuỳ chọn). GHI DEV — chỉ làm khi chủ dự án đồng ý.** Cách này ghi object vào MinIO dev và dòng `file_objects`/`file_references`. Cần một tài khoản SELLER thử có shop:

1. presigned ⇒ 201 kèm URL ký;
2. PUT file nhỏ lên URL đó;
3. confirm ⇒ 201, `file_objects` chuyển `COMPLETED`;
4. DELETE ⇒ 200, object bị xoá khi hết tham chiếu.

Khi được đồng ý, lệnh cụ thể sẽ soạn riêng.

### 5.6. Lát 3g — review ghi (11 rule, smoke `3g`, 30 ca)

Điều kiện: P3 có `TZ`, `MINIO_ENDPOINT`, `MINIO_PORT`, `MINIO_BUCKET` đều `khop`. URL media của review so chuỗi host.

```yaml
# 3g — đọc (cắt chung một HUP)
- match: "GET /api/v1/reviews/me"
  mode: go
- match: "GET /api/v1/seller/reviews"
  mode: go
- match: "GET /api/v1/admin/reviews/queue"
  mode: go
# 3g — ghi (từng rule)
- match: "POST /api/v1/reviews/{id}/votes"
  mode: go
- match: "DELETE /api/v1/reviews/{id}/votes"
  mode: go
- match: "POST /api/v1/reviews/{id}/reports"
  mode: go
- match: "PATCH /api/v1/seller/reviews/{id}/reply"
  mode: go
- match: "PATCH /api/v1/admin/reviews/{id}/status"
  mode: go
- match: "DELETE /api/v1/reviews/{id}"
  mode: go
# 3g — hai rule này CÙNG một commit, CÙNG một lần HUP (dùng chung idempotency)
- match: "POST /api/v1/reviews"
  mode: go
- match: "PATCH /api/v1/reviews/{id}"
  mode: go
```

Cắt `GET /reviews/me` thì sửa `routes_test.go` cùng commit (bảng 1b). Chuỗi rule ở đây phải trùng chuỗi trong `scripts/smoke-sp3.sh`. Chạy `scripts/smoke-sp3.sh 3g` không kèm rule để xem toàn bộ.

Theo dõi idempotency. Khoá `IN_PROGRESS` quá vài phút nghĩa là request chết giữa chừng:

```bash
q "SELECT status, count(*) FROM platform.idempotency_keys WHERE created_at > now() - interval '1 hour' GROUP BY 1"
q "SELECT count(*) FROM platform.idempotency_keys WHERE status = 'IN_PROGRESS' AND locked_at < now() - interval '5 minutes'"   # 0
```

**Smoke ghi thật (tuỳ chọn). GHI DEV — chỉ làm khi chủ dự án đồng ý.** Tạo review có media sẽ ghi MinIO dev (ảnh/video) và tạo review thật. Cần một tài khoản USER có đơn đã giao để được đánh giá. Smoke mặc định chỉ kiểm thiếu `Idempotency-Key` ⇒ 400.

## 6. Hai route giữ `nest`, chờ chủ dự án quyết

**Đã quyết ở SP6 (2026-12-30):** chấp nhận khác biệt, ghi ở ID-054. Cắt theo [runbook SP6 lát 1](runbook-sp6-lat1.md). Phần dưới giữ lại để hiểu lý do.

- `GET /api/v1/shops/me` (rule `nest` đã có).
- `GET /api/v1/vouchers/my` (rule `nest` thêm ở 3f).

Rule `nest` so path **không** phân biệt hoa thường; rule `go` thì có (ID-003). Nest thì tìm route không phân biệt hoa thường. Nếu đổi hai route này sang `go`, request `/shops/ME` hay `/vouchers/MY` sẽ khớp `GET /shops/{id}` hay `GET /vouchers/{code}` (đều `go`) và ra 500/404 thay vì dữ liệu của chính người dùng. Giữ `nest` thì hành vi y như cũ. Hai hướng sửa:

- cho rule `go` so không phân biệt hoa thường ở segment tĩnh (sửa proxy);
- hoặc chấp nhận khác biệt và đăng ký ID mới.

Cả hai cần chủ dự án quyết.

## 7. Còn lại sau 3c–3g

Nhóm cuối là SP4 trading, SP5 flash-sale, SP6 realtime. Trước SP4 phải xử lý NB-047 (USER có `payment:read`) và NB-015. Trước SP6 phải chạy probe P4 (Socket.IO redis-adapter).
