# Nhật ký cắt route (strangler)

Mỗi lần đổi mode một route trong `routes.yaml` (sang `go`, hoặc về `nest` khi rollback) là **một PR riêng**, đổi **đúng một dòng** `routes.yaml` và thêm **đúng một dòng** vào bảng dưới (spec gốc §6.6, spec SP1 §10.4).

Cột số liệu chép từ `go run ./test/shadow/report -since <mốc phiên> -require "<rule>" -min 200 -min-2xx 150` của phiên shadow đạt ngưỡng: match ≥ 200, diff = 0, go_error = 0, và (từ lát 1b, DoD spec SP1 §11.A) ≥ 150 match có status Nest 2xx — để một phiên toàn 404 không "đạt". Ghi số match 2xx (`match_2xx`) vào cột "Ghi chú". Tree (lát 1a) chạy trước khi có cờ này. Cột "skip" là tổng `skip_429` + `skip_304` + `skip_nest_error`. `skip_nest_error` là request mà leg Nest lỗi (client huỷ, Nest sập hay từ chối kết nối): proxy không mirror nên không có gì để so, và dòng này không tính vào ngưỡng. Nếu `skip_nest_error` lớn bất thường, ghi lý do ở cột "Ghi chú". Output đầy đủ của report dán vào PR.

Route có khai `volatile` trong `routes.yaml` thì report của phiên phải chạy **kèm `-mau-volatile 10`**, và PR làm thêm ba việc nữa — xem mục "Route khai `volatile`" ngay dưới.

Route danh sách (trả `data.items` và `data.nextCursor`, từ lát 1c) thì phiên còn phải đạt hai ngưỡng do trafficgen kiểm, và dòng của route ghi thêm hai con số đó vào "Ghi chú" — xem mục "Route danh sách".

Rollback: revert đúng dòng `routes.yaml`, rồi `kill -HUP <pid shadowproxy>`, rồi thêm một dòng mới ở đây với Mode `go → nest` và lý do.

## Route khai `volatile` (đầu tiên: detail, lát 1b.2)

`diff_volatile` không làm trượt ngưỡng (S12: field hay đổi thì không đọc lại Nest). Vì vậy đây cũng là chỗ một lỗi thật của Go dễ lọt nhất. PR cắt một route có `volatile` trong `routes.yaml` làm thêm bốn việc:

1. Chạy report của phiên đạt ngưỡng kèm `-mau-volatile 10`. Dán **nguyên** mục `### diff_volatile mẫu (n/m dòng)` vào PR, kể cả khi nó chỉ có dòng `(không có dòng diff_volatile nào)`.
2. **Xem tay từng dòng mẫu trước khi dán**, và ghi trong PR ai đã xem. Mỗi dòng mẫu có dạng `<rule>` `<uri>` `<correlationId>`: `<đường>: nest=<giá trị> go=<giá trị>`. Một dòng đạt khi:
   - mọi đường nằm trong danh sách `volatile` của rule (bảng `đường volatile | số lần` in đường đã chuẩn hoá `[*]`). Differ đã ép điều này bằng máy; xem tay là để thấy **giá trị**;
   - giá trị hợp với một lần ghi xen giữa hai lượt đọc. Proxy gọi Nest xong mới mirror, nên leg Go đọc **sau**: `updatedAt`/`viewedAt` của Go không sớm hơn của Nest, tồn kho và số đã bán lệch đúng chiều của một lần đặt, nhả hay bán;
   - cùng một `uri` không lệch lặp lại với cùng một kiểu sai ở nhiều dòng. Lệch lặp lại là lỗi tất định của Go (đọc sai cột, sai múi giờ, sai làm tròn), không phải dữ liệu đổi. Tra log hai phía theo `correlationId`, **sửa Go** (test đỏ trước), chạy lại phiên với mốc mới. Không thêm đường vào `volatile` để cho qua.
3. Ghi số `diff_volatile` vào cột cùng tên. Ghi vào "Ghi chú" đường volatile gặp nhiều nhất kèm số lần.
4. `diff_volatile = 0` là kết quả mạnh nhất, không phải thiếu bằng chứng: mọi field `volatile` cũng khớp **theo giá trị** ở mọi cặp. Vẫn dán mục mẫu rỗng, để PR cho thấy report đã chạy với `-mau-volatile`.

Một số field đổi **cùng lần ghi** với field đã khai nhưng **chưa** nằm trong `volatile`: `data.soldCount`, `data.skuCount`, `data.minPrice`, `data.maxPrice`, `data.avgRating`, `data.reviewCount` (consumer `rebuild` ghi gần như mọi cột của view, `applyRatingUpdate` ghi hai cột rating) và `data.skus[*].inventory.flashSaleStock` (checkout ghi cùng dòng `inventories` với các cột đã khai). Lệch ở những đường đó ra **`diff` cứng**, tức báo động oan chứ không che lỗi — DoD đòi `diff = 0` nên phiên trượt, không lọt. Cách xử lý: chạy phiên khi dev **không có tải ghi**, rồi xem tay theo `correlationId` như bước 2. Thêm đường vào `volatile` là **sửa spec**, do chủ dự án quyết, không phải cách cho phiên qua.

Thêm hay bớt một đường `volatile` là sửa spec (detail: spec SP1 §11.B), không phải việc của PR cắt route. `skus` của detail so **đúng thứ tự** (S6): một `UPDATE catalog.product_skus` xen giữa hai lượt đọc làm đổi thứ tự mảng và ra `diff` thường. Xem tay cặp đó; không khai `unordered` để cho qua.

## Route cần đăng nhập (đầu tiên: detail, lát 1b.2)

Phiên shadow của route JWT đăng nhập thật vào NestJS (spec SP1 §11.2). Trước phiên:

- Nạp env (`set -a && . ./.env && set +a`). trafficgen đọc mật khẩu từ `SEED_USER_PASSWORD`, mặc định `SMOKE_USER_PASSWORD`; thiếu thì exit 2 trước khi gửi request nào. **Không bao giờ đăng nhập bằng `SMOKE_USER`** để bắn traffic hay chụp golden.
- Sinh lại file `-data` ngay trước phiên: `./scripts/trafficgen-data.sh > <file>`, stderr phải có `detail=300id/300slug`. `catalog.product_view` rỗng thì trafficgen từ chối kịch bản `products-detail`; khi đó chạy `scripts/rebuild-product-view.sh` trước.
- trafficgen dùng dải `user_049901…user_049920@flashsale.com`. NestJS giữ tối đa 5 phiên mỗi user, nên trafficgen từ chối `-ips` lớn hơn `5 × -account-count`.
- Cuối lượt trafficgen luôn in `trafficgen: refresh <n> lần, logout <d>/<t>`; `d < t` là lỗi và làm lượt thoát khác 0. Nếu có thêm dòng `trafficgen: cảnh báo khi logout: …` thì **mọi phiên đã đóng** (`d = t`, lượt vẫn thoát 0) nhưng có sự cố dọc đường — ví dụ refresh trả 5xx trước lúc logout. Ghi dòng đó vào PR; phép kiểm `20 0` dưới đây vẫn phải đúng.
- Sau phiên, kiểm dải tài khoản không còn phiên nào (chỉ đọc; Redis dev không đặt mật khẩu):

  ```bash
  for id in $(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
      psql -X -q -At -U root -d flashsale -c "SELECT id FROM iam.users WHERE email BETWEEN 'user_049901@flashsale.com' AND 'user_049920@flashsale.com' ORDER BY email"); do
    docker exec flashsale_redis redis-cli ZCARD "user_sessions:$id"
  done | sort | uniq -c
  ```

  Phải ra đúng một dòng `20 0`. Khác đi là trafficgen đã bỏ lại phiên (sống 7 ngày): tìm nguyên nhân trước khi chạy phiên kế.

Tác dụng phụ **đã đo** trên dev (phiên shadow của PR 1b.2, mốc `2026-09-20T20:03:19Z` trên HEAD `223d80a`; phiên thử lúc soạn plan, mốc `2026-09-20T17:09:08Z`, cho cùng các con số; chụp golden và rebuild đo cùng đợt; đo bằng SELECT chỉ đọc trên `platform.audit_logs` và `ZCARD user_sessions:<id>`):

| Việc | Login | Dòng `platform.audit_logs` | Phiên còn lại |
|---|---:|---:|---:|
| `trafficgen -route products-detail -n 300 -rps 2 -ips 20` | 18 tài khoản, mỗi tài khoản một lần (người dùng ảo 13 `khong-token` và 19 `ff` không cần token) | 36 = 18 `user.login.success` + 18 `user.logout`; `ip_address` là `X-Forwarded-For` riêng của từng người dùng ảo | 0 |
| `CHI_MUC=products-detail scripts/capture-golden.sh` | 1 (`user_049900`) | 2 | 0 |
| `scripts/rebuild-product-view.sh` | 1 (admin seed) | 2 | 0 của script; phiên có sẵn của người khác giữ nguyên |

Mỗi login của script sinh **hai** dòng audit, không phải một: `user.login.success` lúc login và `user.logout` lúc logout. Mỗi GET detail có token còn tạo ở Redis một key `rate_limit:<userId>:<path thô>` sống khoảng 61 giây (KS1b, mảng detail §9). Bản mirror sang Go không ghi gì vào Redis hay DB: `authn` chỉ đọc phiên, `ratelimit` return sớm khi có dấu mirror (spec SP1 §4.4). Login, refresh và logout là `POST`, rơi vào rule `*` mode `nest`, nên không bao giờ bị mirror.

## Route danh sách (đầu tiên: reviews, lát 1c.1)

Một phiên chỉ có trang rỗng, hoặc chỉ có trang 1, vẫn qua được `report`: trang rỗng khớp trang rỗng, và trang 1 không đi qua keyset. Vì vậy DoD của route danh sách (spec SP1 §12.5) cộng thêm hai ngưỡng, ngoài bốn ngưỡng của `report` (match ≥ 200, diff = 0, go_error = 0, `match_2xx` ≥ 150):

- **≥ 100 response có `data.items` khác rỗng.** Cờ `-min-co-items 100`.
- **≥ 30 lượt nối trang**: request gửi `nextCursor` do server phát ở lượt trước, **và** trang nhận về khác rỗng. Cờ `-min-noi-trang 30`.

Hai ngưỡng do **trafficgen** kiểm, không phải `report`: `results.jsonl` không ghi thân response. Lệnh của phiên reviews:

```bash
./scripts/trafficgen-data.sh > <file>
go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data <file> -route products-reviews \
  -n 300 -rps 2 -ips 20 -min-co-items 100 -min-noi-trang 30
go run ./test/shadow/report -since <mốc> -require "GET /api/v1/products/{productId}/reviews" -min 200 -min-2xx 150
```

Cờ:

- `-min-co-items`, `-min-noi-trang` mặc định 0, nghĩa là không kiểm. Số âm là lỗi cấu hình. Dùng hai cờ với kịch bản không đọc thân response (mọi kịch bản trước lát 1c) cũng là lỗi cấu hình. Gặp lỗi cấu hình, trafficgen exit 2 trước khi gửi request nào.
- Kịch bản `products-reviews` không login. Nó cần seed lát 1c trên dev (spec SP1 §12.1). Dòng tóm tắt mà `trafficgen-data.sh` in ra stderr phải có `reviews=20` và `reviews=2product/4cursor`. Thiếu nhóm nào thì trafficgen từ chối kịch bản.

Kịch bản danh sách in thêm một dòng sau bảng status:

```
trafficgen: có items <a>, nối trang <b> (gửi nextCursor thật <c> lần)
```

- `a` là số response 2xx có `data.items` là mảng khác rỗng. HEAD, trang rỗng và response lỗi không tính.
- `b` là số request đã gửi `nextCursor` thật **mà** trang nhận về khác rỗng. `c` đếm mọi request đã gửi `nextCursor` thật, nên `b ≤ c`. Nếu `b < c`, có trang nối ra rỗng.
- Lượt đầu của mỗi chuỗi đi như trang 1 và không được tính. `nextCursor` chỉ nối trong cùng một người dùng ảo và cùng khoá (path + query gốc: sort, filter, limit). Trang cuối (`nextCursor: null`) làm lượt kế tiếp quay về trang 1.
- Ở mode `shadow`, client chỉ thấy response của NestJS, nên `a` và `b` là số của NestJS. Response của Go được differ so ở từng cặp. DoD đã đòi `diff = 0`, nên `a` và `b` cũng là số cặp match có nội dung.
- Nếu một con số dưới ngưỡng, trafficgen vẫn in tổng kết, rồi in `trafficgen: dưới ngưỡng DoD của route danh sách (spec SP1 §12.5): …` kèm con số thiếu, và exit 1. Khi đó phiên **không đạt**, kể cả khi `report` exit 0. Có lỗi transport thì trafficgen exit 1 trước khi xét ngưỡng.

Số **đã đo** ở phiên shadow của lát 1c.1 trên nhánh `sp1c1`: mốc `2026-09-22T18:57:53Z`, HEAD `be7bfae`. Phiên shadow thử lúc soạn plan (mốc `2026-09-22T17:03:34Z`, HEAD `3613c84`) cho cùng các số này. Dev có seed lát 1c: 70 review seed, trong đó 60 review hiện trên `…0209`.

| Việc | Status (NestJS) | có items | nối trang | `report` |
|---|---|---:|---:|---|
| `trafficgen -route products-reviews -n 300 -rps 2 -ips 20` qua proxy | `200: 255`, `400: 30`, `500: 15` | 207 | 59 (gửi 59) | 300 match, 0 diff, 0 go_error, `match_2xx` 255 |

Với seed lát 1c, các số này tất định. Người dùng ảo `k` luôn nhận slot `k` của chu kỳ 20 biến thể. Một mô phỏng độc lập của kịch bản ra đúng các số này trước khi chạy. Nếu số của bạn khác, dữ liệu review trên dev đã đổi (seed chưa nạp, hoặc có review hay vote mới). Kiểm dữ liệu trước khi đọc kết quả.

Dòng cắt một route danh sách ghi vào "Ghi chú" hai con số `có items` và `nối trang` của trafficgen, cùng với `match_2xx`.

Reviews không khai `volatile` (S31), nên một lần ghi review xen giữa lượt đọc của Nest và lượt đọc của Go sẽ ra `diff` cứng. Vì vậy, chạy phiên khi dev không có tải ghi vào review. Mọi lần ghi review qua Nest (tạo, sửa, kiểm duyệt, vote hay bỏ vote) đều đổi `updated_at` nhờ `@updatedAt` của Prisma. Sau phiên, kiểm không có dòng nào ghi sau mốc (chỉ đọc):

```bash
MOC=<mốc của phiên, vd 2026-09-22T18:57:53Z>
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 -v moc="$MOC" <<'SQL'
BEGIN READ ONLY;
SET LOCAL statement_timeout = '10s';
SELECT 'review|' || count(*) || '|max-updated=' || max(updated_at)
  || '|ghi-sau-moc=' || count(*) FILTER (WHERE updated_at >= (:'moc'::timestamptz AT TIME ZONE 'UTC'))
FROM catalog.product_reviews;
SELECT 'vote|' || count(*) || '|ghi-sau-moc='
  || count(*) FILTER (WHERE created_at >= (:'moc'::timestamptz AT TIME ZONE 'UTC'))
FROM catalog.review_votes;
COMMIT;
SQL
```

Hai dòng phải có `ghi-sau-moc=0`. Nếu khác 0 mà phiên có `diff`, xem tay từng cặp theo `correlationId` trước khi kết luận Go sai. Không khai `volatile` hay `unordered` để cho phiên qua.

Tác dụng phụ trên dev: không login, không ghi DB. Biến thể `cursor-id-rac` chiếm 1/20 số request. Mỗi lượt của nó để lại một stack trace 500 trong log NestJS (15 cái ở phiên 300 request), và leg Go log một dòng ERROR `22P02` tương ứng. Key `rate_limit:<ip>:<path>` của các IP ảo sống khoảng 61 giây. Bản mirror sang Go không ghi Redis (spec SP1 §4.4).

Lát 1c.2 (listing) dùng cùng hai ngưỡng. Mục này sẽ thêm số đo tải của listing (spec SP1 §12.B).

## Bảng

| Ngày | Route | Mode | match | diff | diff_volatile | skip | go_error | PR | Ghi chú |
|---|---|---|---|---|---|---|---|---|---|
| 2026-09-19 | `GET /api/v1/categories/tree` | shadow → go | 300 | 0 | 0 | 0 | 0 | #5 | Phiên shadow MOC `2026-09-19T09:36:29Z` trên HEAD `42235ad` (PR #4): trafficgen 300 request (GET, `/` cuối, `?x=1`, HEAD, Bearer rác, `If-None-Match`), 20 IP; `report -require … -min 200` exit 0. 6 golden NestJS thật khớp trong CI. |
| 2026-09-20 | `GET /api/v1/categories/{id}/breadcrumb` | shadow → go | 300 | 0 | 0 | 0 | 0 | #7 | Phiên shadow MOC `2026-09-19T14:10:46Z` trên HEAD `41c921f` (PR #6): trafficgen kịch bản `categories-breadcrumb`, 300 request (GET, HEAD, `/` cuối, UUID hoa, `{uuid}`, id seed biên, id rác, `%FF`), 20 IP; `report -require … -min 200 -min-2xx 150` exit 0; match_2xx 270 (Nest 2xx 270, 4xx 15, 5xx 15). Từ `41c921f` tới merge `326bee3` code Go của route không đổi (chỉ differ chặt hơn, test, tài liệu). 14 golden NestJS thật khớp trong CI. |
| 2026-09-20 | `GET /api/v1/shops/{id}` | shadow → go | 300 | 0 | 0 | 0 | 0 | #8 | Phiên shadow MOC `2026-09-19T14:10:46Z` trên HEAD `41c921f` (PR #6): trafficgen kịch bản `shops-id`, 300 request (GET, HEAD, `/` cuối, UUID hoa, `{uuid}`, id seed biên, id rác, `%FF`), 20 IP; `report -require … -min 200 -min-2xx 150` exit 0; match_2xx 254 (Nest 2xx 254, 4xx 31, 5xx 15). Từ `41c921f` tới merge `326bee3` code Go của route không đổi (chỉ differ chặt hơn, test, tài liệu). 19 golden NestJS thật khớp trong CI. |
| 2026-09-20 | `GET /api/v1/products/{productId}/images` | shadow → go | 300 | 0 | 0 | 0 | 0 | #9 | Phiên shadow MOC `2026-09-19T14:10:46Z` trên HEAD `41c921f` (PR #6): trafficgen kịch bản `products-images`, 300 request (GET, HEAD, `/` cuối, UUID hoa, `{uuid}`, id seed biên, id rác, `%FF`), 20 IP; `report -require … -min 200 -min-2xx 150` exit 0; match_2xx 262 (Nest 2xx 262, 4xx 23, 5xx 15). Từ `41c921f` tới merge `326bee3` code Go của route không đổi (chỉ differ chặt hơn, test, tài liệu). 19 golden NestJS thật khớp trong CI. |
| 2026-09-20 | `GET /api/v1/categories/{id}/descendants` | shadow → go | 300 | 0 | 0 | 0 | 0 | #10 | Phiên shadow MOC `2026-09-19T14:10:46Z` trên HEAD `41c921f` (PR #6): trafficgen kịch bản `categories-descendants`, 300 request (GET, HEAD, `/` cuối, UUID hoa, `{uuid}`, id seed biên, id rác, `%FF`), 20 IP; `report -require … -min 200 -min-2xx 150` exit 0; match_2xx 270 (Nest 2xx 270, 4xx 15, 5xx 15). Từ `41c921f` tới merge `326bee3` code Go của route không đổi (chỉ differ chặt hơn, test, tài liệu). 18 golden NestJS thật khớp trong CI. |
| 2026-09-21 | `GET /api/v1/products/{idOrSlug}` | shadow → go | 300 | 0 | 0 | 0 | 0 | #13 | Phiên shadow MOC `2026-09-21T02:05:07Z` trên HEAD `d7629a7` (master `2259018` + PR #12): trafficgen kịch bản `products-detail`, 300 request qua proxy (id, slug, HEAD, `/` cuối, UUID hoa, `Bearer <tok> thua`, id seed `…0201`–`…0208`, slug hoa, id rác, không token, `%FF`, `%00`), 20 người dùng ảo, 18 tài khoản `user_049901…` login thật, 0 lỗi transport, `200:221 400:15 401:15 404:34 500:15`, refresh 0, logout 18/18; `report -require … -min 200 -min-2xx 150 -mau-volatile 10` exit 0; match_2xx 221 (Nest 2xx 221, 4xx 64, 5xx 15 — cả 15 cặp `%00` là 500 so với 500). `diff_volatile` = 0: mục mẫu rỗng `(không có dòng diff_volatile nào)` dán nguyên trong PR, không có dòng nào để xem tay, không đường volatile nào gặp — lúc bắn không tiến trình nào ghi `inventories`/`product_view` (max `updated_at` 2026-09-19, max `viewed_at` 2026-09-20, đều trước mốc). Sau phiên: dải tài khoản `20 0`, audit 18 `user.login.success` + 18 `user.logout`, log Go 300 dòng `mirror=true`, 15 ERROR đều là `%00` (22021). 31 golden NestJS thật của route khớp trong CI. |
| 2026-09-23 | `GET /api/v1/products/{productId}/reviews` | shadow → go | 300 | 0 | 0 | 0 | 0 | #15 | Route danh sách đầu tiên. Phiên shadow MOC `2026-09-23T02:31:05Z` trên HEAD `4f5463a` (master sau PR #14): trafficgen kịch bản `products-reviews`, 300 request qua proxy (trang 1, nối trang bằng `nextCursor` thật, sort helpful/highest/lowest, lọc rating/hasMedia/hasReply, HEAD, `/` cuối, UUID hoa, sản phẩm không có review, cursor biên, cursor id rác, query sai ⇒ 400, `%FF`), 20 IP, không login, 0 lỗi transport, `200:255 400:30 500:15`; **có items 207** (≥ 100), **nối trang 59** (≥ 30; gửi `nextCursor` thật 59 lần), trafficgen exit 0; `report -require … -min 200 -min-2xx 150` exit 0; match_2xx 255 (Nest 2xx 255, 4xx 30, 5xx 15 — cả 15 cặp `cursor-id-rac` là 500 so với 500). 13 kiểu biến thể và 59 cặp nối trang đều match. Sau phiên: `ghi-sau-moc=0` cho review lẫn vote (70 review, 33 vote, max `updated_at` 2026-09-21 — dữ liệu đứng yên suốt phiên), log Go 300 dòng `mirror=true`, 15 ERROR đều là 22P02 (`cursor-id-rac`), không timeout 8 s nào; không file nào của phiên chứa token. Số trùng từng con số với phiên trên nhánh `sp1c1` (`be7bfae`). 74 golden NestJS thật của route khớp trong CI. |
