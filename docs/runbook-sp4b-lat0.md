# Runbook SP4b lát 0 — deploy đợt sửa Nest và Go đi kèm lên dev

Dành cho người vận hành dev (chủ dự án). Claude không đụng dev: mọi bước dưới đây do người có quyền trên dev làm. Lệnh chỉ đọc trừ chỗ đánh dấu **GHI DEV — chỉ làm khi chủ dự án đồng ý**.

Lát 0 không cắt route hay worker nào: chỉ đưa bản Nest đã sửa (oracle SP4b) và Go master lên dev **cùng một đợt**, rồi kiểm. Phải xong trước lát 1. Spec: [`docs/superpowers/specs/2026-12-24-sp4b-trading-design.md`](superpowers/specs/2026-12-24-sp4b-trading-design.md) §5 (kết quả ở §5.10), §9.

Đường dẫn trên dev như runbook 3c–3g và SP4a: Go `/home/ddevtk/code/flash-sale-golang` (`:8180`), Nest `/home/ddevtk/code/flash-sale` (`:8100`), proxy `:8000`, container `flashsale_postgres`, `flashsale_redis`. Đường dẫn khác thì sửa trong lệnh.

## 1. Những gì được deploy

| Repo | Commit | Nội dung |
|---|---|---|
| Nest | `3876bc3` | vá `pnpm audit` (cross-spawn 7.1.2, domutils 4.1.2, engine.io 6.6.13, ws 8.23.4, mysql2 3.27.0 qua `overrides:` trong `pnpm-workspace.yaml`): lockfile đổi |
| Nest | `48d6b38` | quyền `payment:read-all` (NB-047), `order:update` cho USER (NB-048), idempotency checkout theo user, 4 tên worker mới, khoá auto-complete |
| Nest | `3533369` | kẹp hạn thanh toán, `needsRefund` cho IPN trễ, làm tròn xuống voucher %, chặn số lẻ |
| Nest | `e2b92af` | mảng hoàn tiền |
| Nest | `ac2302d` | tra cổng trước khi giữ tiền hoàn, test guard |
| Nest | `3ed244e` | registry nhận đủ VNPAY, MOMO (và MOCK ngoài production). **Oracle SP4b** |
| Go | `ae35344` | dữ liệu quyền và golden theo Nest `48d6b38` |
| Go | `ea2bc74` | chặn số lẻ ở giá SKU và tiền voucher theo Nest `3533369` |

- CI Nest xanh trên từng commit đã push. Từ `3876bc3`, `pnpm audit` qua nên CI build được image Nest (trước đó đỏ ở bước audit).
- Không đổi schema DB, không có migration, không thêm biến env. Quyền mới do Nest tự chèn lúc boot (diff-sync của `AuthzService`, chỉ chèn, không xoá).
- Go master cũng đã gồm `a83c480` (publisher bỏ qua nhịp khi broker chặn) và mọi commit SP4a; dev đang chạy binary cũ hơn thì lần build này bao luôn bước "build lại Go api" còn treo của SP4a.

## 2. Chuẩn bị (chỉ đọc)

**P0. Hàm tiện dùng** (chạy trong cùng shell cho các mục sau). `q` như runbook SP4a (giao dịch chỉ đọc). `dangnhap` đăng nhập qua proxy, mật khẩu nhập ẩn, không nằm trên dòng lệnh; đặt `TOKEN`, `CSRF`, `JAR`. `dangxuat` đăng xuất và xoá file tạm.

```bash
cd /home/ddevtk/code/flash-sale-golang && set -a; . ./.env; set +a
q() { docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -U root -d flashsale -c "$1"; }
BASE=http://localhost:8000
dangnhap() {   # dangnhap <email>
  TMPD=$(mktemp -d); chmod 700 "$TMPD"; JAR="$TMPD/jar"
  read -rsp "Mật khẩu $1: " pw; echo
  printf '%s' "$pw" | python3 -c 'import json,sys; json.dump({"email": sys.argv[2], "password": sys.stdin.read()}, open(sys.argv[1], "w"))' "$TMPD/l.json" "$1"; unset pw
  curl -s -o "$TMPD/l.out" -w 'login %{http_code}\n' -X POST "$BASE/api/v1/auth/login" \
    -H 'Content-Type: application/json' -c "$JAR" --data-binary @"$TMPD/l.json"
  rm -f "$TMPD/l.json"
  TOKEN=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["data"]["accessToken"])' "$TMPD/l.out")
  CSRF=$(awk '$6 == "XSRF-TOKEN" {print $7}' "$JAR" | tail -1); rm -f "$TMPD/l.out"
}
dangxuat() {
  curl -s -o /dev/null -w 'logout %{http_code}\n' -X POST "$BASE/api/v1/auth/logout" \
    -H "Authorization: Bearer $TOKEN" -H "X-XSRF-TOKEN: $CSRF" -b "$JAR" -c "$JAR"
  rm -rf "$TMPD"; unset TOKEN CSRF JAR TMPD
}
VANG=00000000-0000-4000-8000-000000000000   # uuid hợp lệ, không trỏ dòng nào
```

**P1. Binary và code đang chạy** (để so trước/sau):

```bash
PG=$(ss -ltnpH 'sport = :8180' | grep -oP 'pid=\K[0-9]+' | head -1)
go version -m "$(readlink -f /proc/$PG/exe)" | grep -E 'vcs.revision|vcs.modified'
cd /home/ddevtk/code/flash-sale && git log -1 --format='%h %ci %s'; cd - >/dev/null
```

**P2. Biến `NEST_WORKERS_OFF` giữ nguyên.** Nest `48d6b38` nhận thêm 4 tên `stock-reservation`, `order-expiry`, `payment-expiry`, `order-auto-complete`, nhưng **không thêm 4 tên này vào `NEST_WORKERS_OFF` ở lát 0**: Go chưa chạy các worker đó (3 cron ở lát 3 và 4, consumer `stock-reservation` ở Nest tới SP5). Thêm vào bây giờ là mất cron hết hạn đơn, hết hạn payment và tự hoàn tất trên dev. Giá trị hiện tại (10 worker SP4a) giữ nguyên.

## 3. Các bước, theo thứ tự

### 3.1. Deploy Nest `3ed244e` và Go master cùng một đợt — GHI DEV — chỉ làm khi chủ dự án đồng ý

Làm lúc dev rảnh: khởi động lại làm route đang chạy trên mỗi bên gián đoạn vài giây. Hai bên trả cùng thân lỗi cho số lẻ nên thứ tự Nest/Go không quan trọng, nhưng chừng nào Go chưa lên thì dev vẫn nhận giá SKU, tiền voucher lẻ qua các route đã cắt sang Go.

```bash
# Nest: dùng image CI của 3ed244e, hoặc build từ nguồn (lockfile đổi ở 3876bc3 ⇒ phải cài lại gói theo lockfile)
cd /home/ddevtk/code/flash-sale && git pull --ff-only && git log -1 --format='%h %s'   # phải là 3ed244e
pnpm install --frozen-lockfile && pnpm build:shared && pnpm --filter backend build   # build:shared trước: backend dùng dist của @flash-sale/shared-types (khoá quyền mới nằm ở đó), như Dockerfile và CI
# dừng Nest cũ và chạy lại theo đúng cách bạn vẫn chạy (cùng .env, cùng NEST_WORKERS_OFF, cổng :8100)

# Go
cd /home/ddevtk/code/flash-sale-golang && git pull --ff-only && git log -1 --format='%h %s'
go build -o bin/api ./cmd/api && go version -m bin/api | grep vcs.revision
# dừng Go api cũ và chạy bin/api theo đúng cách bạn vẫn chạy (cùng .env, cùng GO_WORKERS_ON, cổng :8180)
```

Sau khi cả hai lên: `curl -s -o /dev/null -w '%{http_code}\n' $BASE/api/v1/categories/tree` ⇒ 200, readiness hai bên như thường lệ, không có ERROR lúc boot.

### 3.2. Nest boot đồng bộ quyền

Trong log boot **lần đầu** sau deploy phải có:

```
Permissions synced to DB (… keys)
[ADMIN] +1 permissions: payment:read-all
[USER] +1 permissions: order:update
Diff-sync complete: 2 new role-permission(s) inserted
Role permissions cached to Redis
Authorization initialized (DB + Redis)
```

Hai dòng `[ADMIN]`, `[USER]` chỉ in một lần (lần boot sau không còn gì để chèn). Đã restart thêm lần nữa hay không thấy log thì kiểm trong DB:

```bash
q "SELECT rp.role, p.key FROM iam.role_permissions rp JOIN iam.permissions p ON p.id = rp.permission_id
   WHERE p.key IN ('payment:read-all','order:update') ORDER BY 2, 1;"
```

Mong: `ADMIN|order:update`, `SELLER|order:update`, `USER|order:update`, `ADMIN|payment:read-all` (không có USER, SELLER với `payment:read-all`). Go đọc quyền từ `perms:<role>` trong Redis mà Nest vừa dựng lại lúc boot, không cache trong tiến trình, nên không phải restart Go vì quyền.

### 3.3. Quyền: `GET /admin/payments` (NB-047) và quyền người mua (NB-048)

Route này còn ở Nest (lát 2 mới cắt), đi qua proxy. Dùng tài khoản USER dự trữ (như smoke, ví dụ `user_049991@flashsale.com`), rồi tài khoản ADMIN của bạn; mọi request dưới đây là GET chỉ đọc, hay POST tới đơn không tồn tại.

```bash
dangnhap user_049991@flashsale.com
curl -s -w '\n%{http_code}\n' "$BASE/api/v1/admin/payments" -H "Authorization: Bearer $TOKEN" | tail -c 300
#   Mong 403, thân có "lacks 'payment:read-all'"
curl -s -w '\n%{http_code}\n' "$BASE/api/v1/payments/providers" -H "Authorization: Bearer $TOKEN" | tail -c 300
#   Mong 200 (người mua vẫn giữ payment:read); từ 3ed244e danh sách có đủ VNPAY, MOMO và MOCK
#   (MOCK chỉ khi NODE_ENV khác production). Chỉ thấy một cổng ⇒ Nest chưa chạy bản 3ed244e.
curl -s -w '\n%{http_code}\n' -X POST "$BASE/api/v1/orders/$VANG/cancel" -H "Authorization: Bearer $TOKEN" \
  -H "X-XSRF-TOKEN: $CSRF" -b "$JAR" -H 'Content-Type: application/json' -d '{}' | tail -c 300
#   Mong: KHÔNG còn 403 "lacks 'order:update'" (thường 400 thiếu Idempotency-Key, hay 404 vì đơn không tồn tại; không ghi gì)
dangxuat

dangnhap <email ADMIN của bạn>
curl -s -o /dev/null -w '%{http_code}\n' "$BASE/api/v1/admin/payments" -H "Authorization: Bearer $TOKEN"
#   Mong 200
dangxuat
```

### 3.4. Chặn số lẻ: SKU `price: 1000.5` ⇒ 400

Cần một tài khoản SELLER và một sản phẩm của chính shop đó: route `POST /products/:id/skus` có `OwnershipGuard`, guard chạy trước validate, nên id lạ dừng ở guard và không kiểm được gì (USER thì dừng ở 403 thiếu `product:manage-sub`). Thân chỉ có `price`, thiếu các trường bắt buộc khác, nên **bản nào cũng trả 400 ở validate, không tới service, không ghi DB**; chỉ khác ở chỗ bản mới có thêm thông điệp số nguyên.

```bash
SELLER_EMAIL=<email SELLER của bạn>
PID=$(q "SELECT p.id FROM catalog.products p JOIN catalog.shops s ON s.id = p.shop_id JOIN iam.users u ON u.id = s.owner_id
         WHERE u.email = '$SELLER_EMAIL' AND p.deleted_at IS NULL LIMIT 1;"); echo "product=$PID"
dangnhap "$SELLER_EMAIL"
for B in http://localhost:8180 http://localhost:8100; do   # Go rồi Nest, gọi thẳng (cookie không gắn cổng)
  curl -s -w "\n$B %{http_code}\n" -X POST "$B/api/v1/products/$PID/skus" -H "Authorization: Bearer $TOKEN" \
    -H "X-XSRF-TOKEN: $CSRF" -b "$JAR" -H 'Content-Type: application/json' -d '{"price":1000.5}' | tail -c 600
done
dangxuat
```

Mong cả hai: 400, danh sách `message` có `"price must be an integer number"`. Bên nào 400 mà thiếu dòng đó là bên đó còn bản cũ (kiểm lại 3.1). `product=` rỗng thì shop của SELLER đó chưa có sản phẩm: chọn SELLER khác.

### 3.5. Dữ liệu lẻ có sẵn (chỉ đọc) — xử lý trước lát 3

Luật mới không sửa dữ liệu cũ. Chạy câu SQL chỉ đọc ở **spec §5.6** (bảng `catalog.product_skus`, `marketing.coupons`, `trading.cart_items`) bằng `q "…"`. Không ra dòng nào là xong. Có dòng thì ghi lại id và quyết định riêng (sửa tay hay bỏ, **GHI DEV — chỉ làm khi chủ dự án đồng ý**) trước khi cắt lát 3; việc này không thuộc commit nào. `cart_items.price` là giá chụp lúc thêm vào giỏ, nên giỏ cũ có thể còn số lẻ dù SKU đã sửa.

### 3.6. Alert và metric

- Log error của IPN trễ đổi chữ: `AUTO_REFUND_NEEDED` → `PAYMENT_LATE_SUCCESS — …`. Alert hay tìm kiếm log nào còn khớp chữ cũ thì đổi sang chữ mới.
- Nên thêm alert (tuỳ bạn) cho hai metric mới ở `/api/v1/metrics` của Nest, mỗi lần tăng là một việc admin phải làm tay:
  - `payment_late_success_total{provider,reason}` (cổng thu tiền trễ, payment gắn `metadata.needsRefund`; admin hoàn bằng `POST /admin/payments/:id/refund`);
  - `refund_unknown_outcome_total{provider}` (log `REFUND_OUTCOME_UNKNOWN — …`; REFUND giữ PENDING, admin xác minh trên trang merchant rồi chốt bằng `PATCH /admin/payments/:id/refund-transactions/:txnId/resolve`).

```bash
curl -s http://localhost:8100/api/v1/metrics | grep -E '^# (HELP|TYPE) (payment_late_success_total|refund_unknown_outcome_total)'
#   Mong 4 dòng (chưa có sự kiện nên chưa có dòng mẫu nào có nhãn)
```

### 3.7. Smoke SP3

Như runbook 3c–3g mục P4, P6 (tài khoản USER dự trữ, không SELLER hay ADMIN). Đợt này không đổi kỳ vọng nào của script.

```bash
cd /home/ddevtk/code/flash-sale-golang && set -a; . ./.env; set +a
export SMOKE_EMAIL=user_049991@flashsale.com
for l in 3c 3d1 3d2 3e 3f 3g; do scripts/smoke-sp3.sh "$l" || echo "TRƯỢT lát $l"; done
```

Mong mọi lát `n/n ca đạt`. Mỗi lát dùng `SMOKE_XFF` riêng nên không vướng giới hạn login 5 lần/phút/IP.

### 3.8. Ghi `docs/cutover-log.md` — việc của chủ dự án

Một dòng "lát 0 deploy": ngày giờ, Nest `3ed244e`, revision Go đã build, kết quả 3.2–3.7 (kể cả số dòng lẻ ở 3.5). Lát 0 không cắt route nên không cần dòng rollback.

## 4. Lùi

- **Go:** chạy lại binary trước. Go bản mới chỉ chặn thêm số lẻ, lùi chỉ nới lại.
- **Nest:** deploy lại `b6ed003` và restart. Lưu ý:
  - quyền đã chèn **không** tự gỡ (diff-sync chỉ chèn): USER vẫn có `order:update`, ADMIN có thêm `payment:read-all` (vô hại vì bản cũ không dùng). Gỡ `order:update` của USER là sửa DB tay — **GHI DEV — chỉ làm khi chủ dự án đồng ý**;
  - trước khi lùi, kiểm không còn dữ liệu chỉ bản mới hiểu (bản cũ không biết `needsRefund` và REFUND PENDING):

```bash
q "SELECT 'needsRefund', count(*) FROM trading.payments WHERE metadata->>'needsRefund' = 'true'
   UNION ALL SELECT 'refund_pending', count(*) FROM trading.payment_transactions WHERE type = 'REFUND' AND status = 'PENDING';"
```

Hai số khác 0 thì xử lý xong trên bản mới (hoàn hay chốt tay) rồi mới lùi.
