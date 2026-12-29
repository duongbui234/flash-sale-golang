# Nhật ký cắt route (strangler)

Mỗi lần đổi mode một route trong `routes.yaml` (sang `go`, hoặc về `nest` khi rollback) là **một PR riêng**, đổi **đúng một dòng** `routes.yaml` và thêm **đúng một dòng** vào bảng dưới (spec gốc §6.6, spec SP1 §10.4).

Cột số liệu chép từ `go run ./test/shadow/report -since <mốc phiên> -require "<rule>" -min 200 -min-2xx 150` của phiên shadow đạt ngưỡng: match ≥ 200, diff = 0, go_error = 0, và (từ lát 1b, DoD spec SP1 §11.A) ≥ 150 match có status Nest 2xx — để một phiên toàn 404 không "đạt". Ghi số match 2xx (`match_2xx`) vào cột "Ghi chú". Tree (lát 1a) chạy trước khi có cờ này. Cột "skip" là tổng `skip_429` + `skip_304` + `skip_nest_error`. `skip_nest_error` là request mà leg Nest lỗi (client huỷ, Nest sập hay từ chối kết nối): proxy không mirror nên không có gì để so, và dòng này không tính vào ngưỡng. Nếu `skip_nest_error` lớn bất thường, ghi lý do ở cột "Ghi chú". Output đầy đủ của report dán vào PR.

Route có khai `volatile` trong `routes.yaml` thì report của phiên phải chạy **kèm `-mau-volatile 10`**, và PR làm thêm ba việc nữa — xem mục "Route khai `volatile`" ngay dưới.

Route danh sách (trả `data.items` và `data.nextCursor`, từ lát 1c) thì phiên còn phải đạt hai ngưỡng do trafficgen kiểm, và dòng của route ghi thêm hai con số đó vào "Ghi chú" — xem mục "Route danh sách".

Route search (từ lát 1d) có runbook riêng: kiểm partition của `search.search_log`, `_stats` của ES và key Redis trước và sau phiên; suggest có thêm ngưỡng `có products` của trafficgen; `GET /search` có hai ngưỡng của route danh sách và phép kiểm S2 của `search_log` — xem mục "Route search".

Route `POST /api/v1/auth/*` (từ lát 2a) không có phiên shadow: proxy không bao giờ mirror method khác GET/HEAD. Cổng cắt là QĐ7 (authdiff, ma trận X, golden CI), cột `match` và `diff` của dòng cắt ghi số của authdiff — xem mục "Route auth POST".

Từ lát 1c.2, bảng của report có thêm cột `skip_sample`, đứng ngay sau `skip_nest_error`. Đó là request mà trường `sample` của rule không chọn (spec SP1 §12.B, §6.2 luật S): proxy chuyển nó cho Nest như mode `nest` và không mirror. Hiện không rule nào trong `routes.yaml` khai `sample` (quyết định (b) ở phần listing của mục "Route danh sách"), nên cột này luôn là 0. `skip_sample` **không** cộng vào cột "skip" của bảng dưới và không tính vào ngưỡng: `-min` và `-min-2xx` đếm trên `match`, tức trên cặp đã so. Rule nào bật `sample` thì phiên phải bắn nhiều request hơn, và dòng cắt ghi `skip_sample` vào "Ghi chú" — xem đoạn "Bật `sample` về sau" ở phần listing.

Rollback: revert đúng dòng `routes.yaml`, rồi `kill -HUP <pid shadowproxy>`, rồi thêm một dòng mới ở đây với Mode `go → nest` và lý do.

**Deploy Go api lên môi trường mới (từ lát 1d.1).** `pg.SelfTest` chạy lúc boot và từ chối boot khi TimeZone của phiên Postgres khác `UTC` và `Etc/UTC` (NB-019, `internal/platform/pg/selftest.go`). Chốt này chặn **cả Go api**, tức mọi route đã ở mode `go` (và bản mirror của mọi route `shadow`), không riêng popular. Trước khi deploy lên một môi trường mới, chạy `SHOW TimeZone` qua **đúng đường pool của Go** (`DATABASE_URL`, tức qua PgBouncer, không phải `DIRECT_URL`) và kiểm ra `UTC` hay `Etc/UTC`. Khác thì sửa cấu hình TimeZone của database trước, rồi mới deploy. Từ khi popular ở mode `go` (PR #21), lần deploy đầu lên môi trường có dữ liệu `search.search_log` thật còn phải đo câu aggregate của popular (`db/query/search/search_popular.sql`) bằng `EXPLAIN (ANALYZE, BUFFERS)` trong giao dịch `READ ONLY` có `SET LOCAL statement_timeout`, và ghi kết quả vào PR deploy: câu không có hạn ở cả Go lẫn NestJS, nên câu chậm thì mỗi lần key v1 hết hạn mọi request popular cùng chạy nó (NB-016) và giữ kết nối pool suốt thời gian đó.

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
- Ở mode `shadow`, client chỉ thấy response của NestJS, nên `a` và `b` là số của NestJS. Response của Go được differ so ở từng cặp. DoD đã đòi `diff = 0`, nên `a` và `b` cũng là số cặp match có nội dung. Điều này chỉ đúng khi rule không khai `sample` (hiện không rule nào khai): xem đoạn "Bật `sample` về sau" ở phần listing cuối mục.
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

Lát 1c.2 (listing) dùng cùng hai ngưỡng, cộng các điểm riêng ở phần dưới.

### Listing `GET /api/v1/products` (lát 1c.2)

Listing là route danh sách thứ hai và là route JWT. Phiên của nó theo cả ba mục: "Route cần đăng nhập" (nạp env, kiểm dải tài khoản `20 0` sau phiên), "Route khai `volatile`" (report kèm `-mau-volatile 10`, xem tay mục mẫu) và mục này. Rule listing trong `routes.yaml` không khai `sample` (quyết định (b), xem phần đo tải dưới đây), nên proxy mirror mọi request và phiên có cùng cỡ với phiên reviews. Lệnh:

```bash
set -a && . ./.env && set +a
./scripts/trafficgen-data.sh > <file>
go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data <file> -route products-list \
  -n 300 -rps 5 -ips 20 -min-co-items 100 -min-noi-trang 30
go run ./test/shadow/report -since <mốc> -require "GET /api/v1/products" -min 200 -min-2xx 150 -mau-volatile 10
```

- Dòng tóm tắt của `trafficgen-data.sh` phải có `listing=<n>category/<m>shop` (category và shop thật có sản phẩm hiện) và, ở phần seed, `listing=1shop/9cursor` (shop seed `…0104` và 9 id của nó làm cursor biên). Thiếu nhóm nào thì trafficgen từ chối kịch bản.
- Kịch bản `products-list` có chu kỳ 20 slot và 48 mẫu biến thể chọn theo cặp: trang 1 theo ma trận (lọc, sort, limit), 5 chuỗi nối trang, 9 mẫu lọc lẻ, HEAD, `/` cuối, cursor biên trên shop seed, 4 ca 400, không token hoặc token hỏng kèm query sai (401), cursor có id rác (500), và 1/20 request nặng (`popular`/`price_*` có cursor trên tập không lọc shop). Người dùng ảo `11` chỉ nhận slot không token, nên 19 tài khoản đăng nhập.
- `-rps` lớn hơn 5 là lỗi cấu hình (exit 2): mỗi request nặng làm NestJS kéo cả tập đã lọc về Node. `-ips` nhỏ hơn 1 cũng là lỗi cấu hình. Cờ `-chi-nang` chỉ bắn request nặng và thay trần 5 bằng trần 10, bậc cao nhất của thang đo tải: `-rps` lớn hơn 10 cũng là lỗi cấu hình (exit 2, trước khi login), vì 5 rps request nặng đã làm NestJS dev bão hoà (đoạn "Lượt đo khi thực thi nhánh `sp1c2`" dưới đây). Cờ này để đo tải, không dùng cho phiên cắt.
- Từ lát 1c.2, mọi kịch bản in thêm dòng `trafficgen: độ trễ 2xx p50 … ms, p95 … ms, p99 … ms (<n> response)`: độ trễ phía client của các response 2xx.
- `test/shadow/results.jsonl` giữ dòng của mọi lượt trước trên cùng worktree (đo tải, thử `sample`), nên report luôn chạy với `-since` là mốc của chính phiên.

Số **đã đo** ở phiên shadow thử của lát 1c.2 trên nhánh `sp1c2`: mốc `2026-09-28T22:06:16Z`, HEAD `209446f`, NestJS thật ở `:8100`. Phiên shadow thử lúc soạn plan (mốc `2026-09-28T18:38:22Z`, cây gộp của plan 1c.2 ở `18d0e0b`) cho cùng các số tất định này. Dev có 50 009 dòng `catalog.product_view`, trong đó 50 006 dòng hiện và 0 dòng flash sale.

| Việc | Status (NestJS) | có items | nối trang | `report` |
|---|---|---:|---:|---|
| `trafficgen -route products-list -n 300 -rps 5 -ips 20` qua proxy, 19 tài khoản | `200: 255`, `400: 15`, `401: 15`, `500: 15` | 205 | 62 (gửi 62) | 300 dòng: 300 match, 0 diff, 0 `diff_volatile`, 0 `skip_sample`, 0 go_error, `match_2xx` 255 |

- Status và hai con số của trafficgen trùng từng số với một mô phỏng độc lập của kịch bản (không dùng code Go), và với bước shadow của lần đo tải (cùng lệnh, bảng dưới). Người dùng ảo `k` luôn nhận slot `k` của chu kỳ. Nếu số của bạn khác, dữ liệu dev đã đổi: kiểm dữ liệu trước khi đọc kết quả.
- Không rule nào khai `sample`, nên `skip_sample` = 0 và mọi request đều được so. Vì vậy `có items` và `nối trang` của trafficgen cũng là số cặp match có nội dung, như ở reviews.
- Mục `### diff_volatile mẫu (0/0 dòng)` rỗng: không đường `volatile` nào lệch.
- Leg Go: 300 dòng `mirror=true`, `durationMs` p95 63 ms, lớn nhất 178 ms (phiên lúc soạn plan: p95 85 ms, lớn nhất 280 ms), xa hạn 8 giây của ID-015. Có 15 dòng ERROR, đều là `22P02` của các cặp `cursor-id-rac`.

`minPrice`, `avgRating`, `reviewCount` là khoá sort và không nằm trong `volatile` (S31): một lần ghi view xen giữa hai lượt đọc làm đổi thứ tự và ra `diff` cứng. Vì vậy, chạy phiên khi dev không có tải ghi vào catalog. Mọi lần NestJS ghi `catalog.product_view` (rebuild, cập nhật rating, cập nhật tồn kho, đánh dấu xoá) đều đặt `viewed_at` bằng giờ ghi (`product-view.service.ts`). Sau phiên, kiểm không có dòng nào ghi sau mốc (chỉ đọc):

```bash
MOC=<mốc của phiên, vd 2026-09-28T18:38:22Z>
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -U root -d flashsale -v ON_ERROR_STOP=1 -v moc="$MOC" <<'SQL'
BEGIN READ ONLY;
SET LOCAL statement_timeout = '10s';
SELECT 'view|' || count(*) || '|hien=' || count(*) FILTER (WHERE status = 1 AND deleted = 0)
  || '|flash=' || count(*) FILTER (WHERE is_flash_sale)
  || '|max-updated=' || max(updated_at) || '|max-viewed=' || max(viewed_at)
  || '|ghi-sau-moc=' || count(*) FILTER (WHERE updated_at >= (:'moc'::timestamptz AT TIME ZONE 'UTC')
                                           OR viewed_at >= (:'moc'::timestamptz AT TIME ZONE 'UTC'))
FROM catalog.product_view;
COMMIT;
SQL
```

Dòng in ra phải có `ghi-sau-moc=0`. Cả hai phiên thử ở trên đều ra `view|50009|hien=50006|flash=0|max-updated=2026-09-21 11:30:00.065|max-viewed=2026-09-22 18:28:11.55|ghi-sau-moc=0`. Nếu khác 0 mà phiên có `diff`, xem tay từng cặp theo `correlationId` trước khi kết luận Go sai. Không khai thêm `volatile` hay `unordered` để cho phiên qua.

**Flash sale.** Dev có 0 dòng `is_flash_sale = true`, nên phiên chỉ so được chiều rỗng. `isFlashSale=false` (JS `Boolean("false")` là `true`, tức lọc dòng flash sale) luôn ra `[]` ở cả hai phía. `isFlashSale=` (lọc `false`) ra như không lọc. Trang flash sale có nội dung được khoá ngoài phiên, bằng integration test trên DB test có dòng flash sale tự chèn:

- `TestFindAllCursor_KhopPrismaNguyenVan_51BienThe` so dãy id của Go với câu Prisma nguyên văn, với bộ giá trị flash `true` và `false`;
- `TestFindAllCursor_Explain_FlashDungIdxPvFlash` khoá việc chính câu `ToSql()` của Go, chạy qua `pg.New`, dùng `idx_pv_flash` ở mọi sort, trang 1 lẫn có cursor, dưới custom plan và generic plan;
- `TestFindAllCursor_Explain_CTEVatChatHoaVaSubqueryVoHuong` khoá `idx_pv_flash` bên trong CTE `o`.

Golden `isFlashSale=false` khoá chiều lọc `true` ra `[]`. Golden `isFlashSale=` không phân biệt được lọc `false` với không lọc, vì fixture shop seed không có dòng flash sale. Khi dev có dòng flash sale thật, chạy lại phiên listing để có cặp flash sale khác rỗng.

**Đo tải trước shadow** (spec SP1 §12.B; spec gốc §7.1 điều kiện 2). Bảng và các gạch đầu dòng ngay dưới nó là **số của các lượt đo lúc soạn plan 1c.2** (Task 7 và 7b), đo ngày 2026-09-25, NestJS thật ở `:8100`: đó là bằng chứng mà quyết định (b) dựa vào. Lượt đo khi thực thi trên nhánh `sp1c2` ghi riêng ở đoạn "Lượt đo khi thực thi nhánh `sp1c2`" sau bảng. `scripts/do-tai-listing.sh do` lấy mẫu mỗi giây trong lúc trafficgen chạy: `SHOW POOLS`/`SHOW STATS` của PgBouncer, `pg_stat_database.temp_bytes`, CPU của container Postgres, RSS của Go api. `scripts/do-tai-listing.sh tom-tat` so số đo với ngưỡng bật `sample` nguyên văn §12.B. Lượt 1–3 là ba bước của Task 7: nền (chỉ NestJS), shadow (cùng traffic với phiên thật), rồi bậc thang chỉ request nặng (`-chi-nang`), mỗi bậc 60 giây. Lượt 4 là Task 7b, chạy khoảng 40 phút sau trên cùng tiến trình NestJS: thử trường `sample` đầu cuối với `sample: 0.4` qua một file routes tạm (4a, 4b), rồi một lượt đối chứng không sample, đúng cấu hình của 3b và của `routes.yaml` (4c). p50/p95/p99 là độ trễ 2xx phía client, do trafficgen đo. CPU tính theo core. "chờ server" là tổng `total_wait_time` của `SHOW STATS`. "mirror" là `match` / `skip_sample` của report.

| Lượt | trafficgen | sample | status | p50 / p95 / p99 (ms) | cl_waiting đỉnh; maxwait đỉnh | sv_active đỉnh (TB) | chờ server | CPU Postgres đỉnh / TB | file tạm (tổng; đỉnh) | RSS Go đỉnh | mirror | Ngưỡng §12.B |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1. nền, thẳng `:8100` | `-n 300 -rps 5 -ips 20` | — | 200: 255, 400: 15, 401: 15, 500: 15 | 5.8 / 166.6 / 359.9 | 0; 0.000000 s | 2 (0.1) | 0.0 ms | 0.28 / 0.08 core | +240.7 MB; 25.6 MB/s | 26.3 MB (Go rảnh) | — | không chạm |
| 2. shadow, `:8000` | `-n 300 -rps 5 -ips 20` | không | 200: 255, 400: 15, 401: 15, 500: 15 | 6.1 / 158.2 / 357.0 (0.950× nền) | 0; 0.000000 s | 1 (0.0) | 0.3 ms | 0.32 / 0.10 core | +215.4 MB; 25.7 MB/s | 32.4 MB | 300 / 0 | không chạm |
| 3a. nặng 2 rps | `-chi-nang -n 120 -rps 2 -ips 20` | không | 200: 120 | 251.7 / 431.2 / 459.8 | 0; 0.000000 s | 2 (0.8) | 0.1 ms | 0.79 / 0.48 core | +1812.8 MB; 72.9 MB/s | 32.5 MB | 120 / 0 | không chạm |
| 3b. nặng 5 rps | `-chi-nang -n 300 -rps 5 -ips 20` | không | 200: 300 | 3661.7 / 12045.2 / 14196.1 | 0; 0.000000 s | **20** (7.6) | 333.8 ms | 2.13 / 1.20 core | +4664.0 MB; 158.0 MB/s | 33.2 MB | 300 / 0 | **CHẠM**: đỉnh sv_active ≥ 10/20 |
| 3c. nặng 10 rps | không chạy (xem dưới) | | | | | | | | | | | |
| 4a. nặng 2 rps | `-chi-nang -n 120 -rps 2 -ips 20` | 0.4 (file tạm) | 200: 120 | 244.2 / 396.7 / 425.4 | 0; 0.000000 s | 1 (0.7) | 0.2 ms | 0.72 / 0.42 core | +1850.4 MB; 72.9 MB/s | 30.2 MB | 44 / 76 | không chạm |
| 4b. nặng 5 rps | `-chi-nang -n 300 -rps 5 -ips 20` | 0.4 (file tạm) | 200: 300 | 468.5 / 805.8 / 860.3 | 0; 0.000000 s | 2 (0.8) | 6.3 ms | 1.43 / 1.07 core | +4624.2 MB; 129.4 MB/s | 31.2 MB | 123 / 177 | không chạm |
| 4c. đối chứng, nặng 5 rps | `-chi-nang -n 300 -rps 5 -ips 20` | không | 200: 300 | 494.2 / 1064.6 / 1359.8 | 0; 0.000000 s | 3 (0.9) | 9.9 ms | 1.53 / 1.21 core | +4659.6 MB; 164.8 MB/s | 32.1 MB | 300 / 0 | không chạm |

- **Thời gian phía NestJS** của request nặng (trường `duration` trong log của NestJS, p50 / p95): lượt 1 là 265 / 399 ms, lượt 2 là 253 / 407 ms, 3a là 246 / 425 ms, 3b là 2 689 / 9 990 ms, 4a là 240 / 392 ms, 4b là 328 / 599 ms, 4c là 364 / 819 ms.
- **Leg Go** (log của Go api; mỗi request listing chạy đúng một câu SQL): `durationMs` p95 31 ms ở lượt 2, 85 ms ở 3a, 107 ms ở 3b (lớn nhất 142 ms). Ở mọi lượt, Go chạy đồng thời tối đa 3 request, tức giữ tối đa 3 kết nối server của PgBouncer.
- **Ai lấp đầy pool ở 3b.** Lúc `sv_active` = 20, NestJS giữ ít nhất 17 kết nối server. Pool của NestJS là `max: 30` (adapter `PrismaPg`, `backend/src/core/database/prisma.service.ts`), lớn hơn `default_pool_size` 20 của PgBouncer. Tham số `connection_limit=10` trong `DATABASE_URL` của NestJS không giới hạn được pool này. Ở 3b, NestJS bão hoà: tiến trình Node đơn luồng là nút thắt, còn Postgres chưa bão hoà (CPU trung bình 1,20 core).
- **File tạm là của NestJS:** với `popular`/`price_*` có cursor, Prisma phát câu không `LIMIT` rồi cắt trong bộ nhớ. Leg Go không thêm file tạm nào (S27): lượt 1 không có Go mà vẫn tạo 240,7 MB.
- **Lần chạm của 3b không lặp lại.** Lượt đối chứng 4c đúng cấu hình của 3b nhưng chỉ có đỉnh `sv_active` 3, vì NestJS không bão hoà (p50 phía NestJS 364 ms, so với 2 689 ms ở 3b).
- **Bậc 10 rps không chạy.** RSS đỉnh của tiến trình NestJS kể từ lúc khởi động (`VmHWM`) là 3 786 236 kB, gần heap V8 mặc định 4 288 MiB. Nhân đôi tốc độ có thể làm NestJS hết heap, mà lúc đo không được dừng hay khởi động lại NestJS. Muốn có bậc này thì cho NestJS thêm heap trước, rồi chạy bậc thang của plan 1c.2 (Task 7 Step 9) với `-n 600 -rps 10`, bước `nang-10rps`.
- **Lượt 4a, 4b chỉ để thử trường `sample`.** Proxy đọc một bản sao `routes.yaml` có thêm `sample: 0.4` qua `ROUTES_FILE`; `routes.yaml` của repo không đổi. Proxy mirror 44/120 và 123/300 request, phần còn lại ghi `skip_sample`, 0 diff, và `-min` của report chỉ đếm cặp đã mirror. Vì lượt đối chứng 4c cũng dưới mọi ngưỡng, số của 4a, 4b không chứng minh được rằng nhờ `sample` mà bậc thang dưới ngưỡng.

**Lượt đo khi thực thi nhánh `sp1c2`** (ngày 2026-09-28, cùng lệnh, NestJS thật ở `:8100`):

- Task 7, HEAD `ae7c398`: nền (`21:12:24Z`–`21:13:27Z`), shadow (`21:13:43Z`–`21:14:45Z`; report 300 match, 0 diff, `match_2xx` 255) và nặng 2 rps (`21:15:03Z`–`21:16:06Z`) không chạm ngưỡng nào. Bậc nặng 5 rps (`21:16:48Z`–`21:18:56Z`) chạm lại đúng ngưỡng của 3b, `đỉnh sv_active ≥ 10/20` (đỉnh 14), nên thang dừng ở đó và bậc 10 rps không chạy. Ở cả 17 mẫu có `sv_active` ≥ 10, leg Go chạy tối đa 1 request; trong cả bậc, Go chạy đồng thời tối đa 5 request, `durationMs` p95 207 ms, lớn nhất 364 ms.
- Ở bậc 5 rps đó, NestJS quá tải nặng hơn lúc soạn plan (phía NestJS p50 11 386 ms): 160 request lỗi transport (hết timeout 30 giây của trafficgen; proxy ghi `skip_nest_error`), và 10 cặp NestJS trả 500 (hết hạn lấy kết nối từ pool của chính nó) trong khi Go trả 200, nên report của hai bậc thang có 10 `diff` và 0 `go_error`. Log NestJS có 17 lỗi 500 hết hạn lấy kết nối pool, 6 dòng `Outbox publish tick failed` (`P2028`) và 1 dòng `Order expiry batch failed`. RSS của NestJS lên khoảng 3,73 GB (`VmHWM` 3 734 280 kB), so với trần heap V8 4 288 MB.
- Task 7b, HEAD `209446f`: chỉ chạy lượt `sample: 0.4` qua file routes tạm ở nặng 2 rps (`21:55:18Z`–`21:56:21Z`): 120 × `200`, mirror 50 / 70 `skip_sample`, 0 diff, không chạm ngưỡng nào, đỉnh `sv_active` 2. Hai lượt 5 rps (có `sample` như 4b, đối chứng không `sample` như 4c) không chạy: 5 rps request nặng đã làm NestJS bão hoà cả lúc soạn plan lẫn ở Task 7 trên nhánh này, với các lỗi và RSS nói trên, còn quyết định (b) đã có. Vì vậy 4b, 4c chỉ có số lúc soạn plan.

Hai lưu ý khi đọc số:

- **p95 của bậc thang ghi "không áp dụng"** theo plan: bậc thang chỉ bắn request nặng, và hợp đồng không có lượt nặng-không-mirror nào làm nền cho nó. Nếu so nguyên chữ với bước nền thì bậc 2 rps đã là 1 051,1 / 443,0 ms ≈ 2,37× ở lần thực thi (lúc soạn plan, 3a so với 1: 431,2 / 166,6 ms ≈ 2,59×), tức vượt 1,2×. Tỉ số này so hai kịch bản khác nhau (toàn request nặng với 1/20 request nặng) chứ không đo tác động của mirror: ở bước nền của lần thực thi, chưa có Go, request nặng phía NestJS đã có p50 671 ms.
- **`cl_waiting` lấy mẫu mỗi giây có thể lỡ các lần chờ ngắn.** Ở bậc 5 rps của lần thực thi, `SHOW STATS` ghi tổng 957,4 ms client chờ server, trong khi mọi mẫu `cl_waiting` đều là 0 (lúc soạn plan, 3b: 333,8 ms, cũng với `cl_waiting` 0). Vì vậy "không" ở ngưỡng `cl_waiting > 0` chỉ nói rằng không mẫu nào bắt được lần chờ; tổng `total_wait_time` cho thấy client đã có chờ.

**Quyết định (b) của chủ dự án (2026-09-29): giữ code trường `sample`, không bật cho rule nào.** Theo nguyên văn §12.B, bậc 5 rps (3b) chạm ngưỡng "đỉnh `sv_active` ≥ 10/20", nên trường `sample` đã được cài đúng thiết kế §12.B (plan 1c.2 Task 7b; outcome `skip_sample` ở spec SP1 §6.2) và đã test đủ. Nhưng `routes.yaml` không có rule nào khai `sample`, kể cả listing. Lý do:

- chỉ bậc 5 rps toàn request nặng (3b) chạm ngưỡng: đỉnh `sv_active` 20/20, p95 phía client 12 045,2 ms (phía NestJS 9 990 ms);
- leg Go chỉ giữ tối đa 3/20 kết nối, `durationMs` p95 107 ms (lượt đo khi thực thi nhánh `sp1c2`, bậc nặng 5 rps: Go chạy đồng thời tối đa 5 request, tối đa 1 ở các mẫu chạm ngưỡng, p95 207 ms, lớn nhất 364 ms);
- pool `PrismaPg` của NestJS (`max: 30`) lớn hơn `default_pool_size` 20 của PgBouncer, nên NestJS tự bão hoà: heap gần trần V8, bậc 10 rps không chạy được;
- lượt đối chứng 4c, bậc 5 rps nặng không sample, cũng dưới mọi ngưỡng: đỉnh `sv_active` 3, p95 1 064,6 ms.

Ngưỡng bị chạm đúng chữ của spec, nên code đã cài. Nhưng số đo không cho thấy mirror là nguyên nhân, nên không bật. DoD §12.5 giữ nguyên: phiên thử `-n 300`, report `-min 200 -min-2xx 150`, trafficgen `-min-co-items 100 -min-noi-trang 30`.

**Bật `sample` về sau.** Trường `sample` là van dự phòng. Bật cho một rule là PR một dòng `routes.yaml`, ở rule mode `shadow`; không test nào ghim giá trị này. Ví dụ, mirror khoảng một nửa request của listing:

```yaml
- match: "GET /api/v1/products"
  mode: shadow
  sample: 0.5
  volatile: ["data.items[*].viewedAt", "data.items[*].updatedAt", "data.items[*].totalStock"]
```

Giá trị là số trong `(0, 1]`; khai sai (0, lớn hơn 1, chuỗi, rỗng) thì cả file bị từ chối, và `Reload` giữ bảng cũ. Hệ quả lên DoD khi rule có `sample: s`:

- Proxy chỉ mirror khoảng `s` phần request. Phần còn lại đi như mode `nest`, và report ghi `skip_sample`.
- `-min 200` và `-min-2xx 150` đếm trên `match`, tức **chỉ cặp đã mirror**. Số cặp là ngẫu nhiên: kỳ vọng `n·s`, độ lệch chuẩn `√(n·s·(1−s))`. Vì vậy `-n` của phiên phải tăng cho kỳ vọng vượt xa 200. PR bật `sample` tính lại `-n` và ghi vào đây.
- `có items` và `nối trang` của trafficgen đếm trên **mọi** response của NestJS, kể cả request không được so. Câu "`a` và `b` cũng là số cặp match có nội dung" ở trên chỉ đúng khi rule không khai `sample`. Trên cặp đã so, số lượt nối trang đếm được từ uri trong `results.jsonl` (dòng `skip_sample` vẫn ghi uri), còn số cặp có items thì không, vì `results.jsonl` không ghi thân. Vì vậy, bật `sample` cho một route danh sách kéo theo việc quy ước lại hai ngưỡng của §12.5, và việc đó cần chủ dự án duyệt.
- Dòng cắt ghi `skip_sample` vào "Ghi chú", không cộng vào cột "skip".
- Dòng `skip_sample` của request không được chọn được ghi **đồng bộ** vào file results (`test/shadow/results.jsonl`), ngay trên đường request của client: proxy gọi `BoQuaSample`, hàm này ghi dưới mutex của differ (chung khoá với các dòng `Compare` của lượt mirror), rồi mới chuyển request cho NestJS. File results chậm hay nghẽn (đĩa chậm, đĩa đầy) thì mọi request không được chọn của rule có `sample` chậm theo, trước cả khi tới NestJS. Rule không khai `sample` không đi đường này.

Dòng cắt listing ghi vào "Ghi chú": `có items`, `nối trang` và `match_2xx`. PR dán nguyên mục `### diff_volatile mẫu` như mục "Route khai `volatile`".

Tác dụng phụ trên dev của một phiên: 19 lượt login và logout, tức 38 dòng `platform.audit_logs` (19 `user.login.success` + 19 `user.logout`). Biến thể `cursor-id-rac` chiếm 1/20 số request: mỗi lượt để lại một stack trace 500 trong log NestJS (15 cái ở phiên 300 request), và leg Go log một dòng ERROR `22P02` tương ứng. NestJS không ghi dòng log nào cho 401 do guard chặn. Request có token hợp lệ tăng key `rate_limit:<userId>:<path>`; key sống khoảng 61 giây. Bản mirror sang Go không ghi Redis hay DB (spec SP1 §4.4).

## Route search (từ lát 1d)

Ba route search công khai (không login) cắt theo thứ tự `GET /api/v1/search/suggest` → `GET /api/v1/search/popular` → `GET /api/v1/search` (spec SP1 §13.0, S39). Mục này ghi runbook chung (spec SP1 §13.2) và điểm riêng của từng route. Lát 1d.1 có suggest và popular; phần `GET /search` thêm ở lát 1d.2.

### Runbook chung (spec SP1 §13.2)

Phiên chạy trên dev, dùng chung NestJS, ES và Redis thật, nên kết quả chỉ tin được khi dữ liệu vào đứng yên: index ES, key popular v1 `search:popular:v1:top20` và partition của `search.search_log`. Script dưới đây in trạng thái đó. Nó chỉ đọc: SQL trong giao dịch `READ ONLY` có `SET LOCAL statement_timeout`; ES chỉ `GET _stats`, `_count`; Redis chỉ `GET`, `TTL`, `SCAN`; log NestJS chỉ đọc. Lưu thành file tạm (ví dụ `/tmp/kiem-phien-search.sh`), rồi chạy trước, giữa và sau phiên bằng `set -a && . ./.env && set +a && bash /tmp/kiem-phien-search.sh`:

```bash
#!/usr/bin/env bash
# Trạng thái dev trước/sau phiên shadow search (runbook spec SP1 §13.2). CHỈ ĐỌC:
#   - cổng: NestJS :8100, ES :9200, shadowproxy :8000, Go api :8180;
#   - partition của search.search_log (pg_inherits), số dòng trong cửa sổ 7 ngày
#     của popular, TimeZone của phiên Postgres (giao dịch READ ONLY, có
#     SET LOCAL statement_timeout);
#   - ES: _stats/indexing,merge và _count của alias products (chỉ GET);
#   - Redis dev: GET và TTL của key popular v1, "hạn" = giờ hết hạn tính từ TTL
#     (hai lần đọc cùng hạn ⇒ không ai SET lại v1 giữa hai lần), số key
#     search:v2:*, lock:search:* và search:* (chỉ GET, TTL, SCAN);
#   - lần cuối NestJS nhận một request /api/v1/search* (log NestJS, chỉ đọc).
set -euo pipefail
echo "lúc $(date -u +%Y-%m-%dT%H:%M:%SZ)"
for c in 8100:nest 9200:es 8000:proxy 8180:api; do printf '%s :%s nghe %s; ' "${c#*:}" "${c%%:*}" "$(ss -ltn | grep -cE ":${c%%:*}\b" || true)"; done; echo
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -v ON_ERROR_STOP=1 -U root -d flashsale <<'SQL'
BEGIN READ ONLY;
SET LOCAL statement_timeout = '5s';
SELECT 'pg_inherits|' || string_agg(c.relname, ',' ORDER BY c.relname)
  FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
 WHERE i.inhparent = 'search.search_log'::regclass;
SELECT 'cua-so-7-ngay|' || count(*) FROM search.search_log
 WHERE result_count > 0 AND created_at > now() - interval '7 days';
SELECT 'timezone|' || current_setting('TimeZone');
ROLLBACK;
SQL
python3 - <<'PY'
import json, urllib.request
def get(p):
    with urllib.request.urlopen('http://localhost:9200/' + p, timeout=10) as r:
        return json.load(r)
s, c = get('products/_stats/indexing,merge'), get('products/_count')
for ten, v in sorted(s['indices'].items()):
    i, m = v['primaries']['indexing'], v['primaries']['merges']
    print(f"es|{ten}|uuid={v['uuid']}|index_total={i['index_total']}|index_failed={i['index_failed']}"
          f"|delete_total={i['delete_total']}|noop_update_total={i['noop_update_total']}"
          f"|index_current={i['index_current']}|merges_total={m['total']}|merges_current={m['current']}"
          f"|_count={c['count']}")
PY
R() { docker exec ${REDIS_PASSWORD:+-e REDISCLI_AUTH="$REDIS_PASSWORD"} flashsale_redis redis-cli -n "${REDIS_DB:-0}" "$@"; }
TTL=$(R TTL search:popular:v1:top20)
HAN=$([ "$TTL" -gt 0 ] && date -u -d "@$(( $(date +%s) + TTL ))" +%H:%M:%SZ || echo "-")
echo "v1: GET=[$(R GET search:popular:v1:top20)] TTL=$TTL hạn=$HAN"
echo "redis: search:v2:* $(R --scan --pattern 'search:v2:*' | wc -l) key; lock:search:* $(R --scan --pattern 'lock:search:*' | wc -l) key; search:* $(R --scan --pattern 'search:*' | wc -l) key"
LOG=$(ls -t /home/ddevtk/code/flash-sale/backend/logs/combined*.log | head -1)
echo "nest: request /api/v1/search* cuối lúc $(grep -h '"url":"/api/v1/search' "$LOG" | tail -1 | python3 -c 'import json,sys; l=sys.stdin.read().strip(); print(json.loads(l)["timestamp"] if l else "-")')"
```

1. **Trước phiên.**
   - Dòng `pg_inherits|…`: ghi lại (mốc cron partition của NestJS, spec SP1 §13.1). Có partition của tháng đang chạy (ví dụ `search_log_2026_10`) nghĩa là `/search` của NestJS đã ghi được log, nên popular và `suggestions` có thể có dữ liệu do traffic ngoài kiểm soát. Khi đó xem lại điều kiện của từng route (phần dưới) trước khi chạy.
   - Dòng `es|…` (`_stats/indexing,merge` và `_count` của alias `products`): ghi lại.
   - Không agent hay FE nào bắn `/search*` lên NestJS trong phiên và **300 giây trước phiên** (cache của NestJS: suggest 300 giây, search 60 giây). Dòng `nest: request /api/v1/search* cuối lúc …` phải cũ hơn 300 giây.
   - Suggest: v1 đứng yên. Chạy script hai lần cách nhau ít nhất 300 giây. `GET` phải bằng nhau, và `hạn` (giờ hết hạn tính từ TTL) lệch nhau không quá 1 giây. `hạn` đổi nghĩa là có ai vừa gọi `/popular`: NestJS SET lại v1 ở mỗi `GET`/`HEAD /popular` 200.
   - Search (1d.2): `cb_calls_total{name="es-search",outcome="fail"}` của NestJS không tăng trong 30 giây trước phiên, và không có log `cb_state` (script kiểm S2 và breaker ở phần `GET /search` in cả hai).
2. Go api và shadowproxy như §10.3, chạy từ gốc repo (proxy đọc `routes.yaml` và ghi `test/shadow/results.jsonl` theo thư mục hiện tại). `ELASTICSEARCH_NODE` của Go trỏ ES dev (`.env`).
3. trafficgen `-route search-suggest`, `search-popular` hay `search` (lệnh ở phần của từng route).
4. `go run ./test/shadow/report -since <mốc> -require "<rule>" -min 200 -min-2xx 150`, mỗi route một mốc riêng.
5. **Sau phiên.**
   - Dòng `es|…` phải trùng trước phiên. Khác thì bỏ phiên: index đã đổi trong lúc cache của NestJS còn giữ kết quả cũ.
   - `redis: search:v2:* 0 key; lock:search:* 0 key`: bản mirror không ghi cache hay khoá (S4).
   - Dòng `pg_inherits|…` ghi lại lần nữa.
   - Search (1d.2): kiểm S2 (§13.B) bằng script ở phần `GET /search`.
6. Có `diff` hay `go_error` thì xem tay theo `correlationId`: dòng nguyên văn trong `results.jsonl` từ mốc của phiên, log Go (`"mirror":true`), log NestJS; với `/search` thêm log `search.fallback_triggered` của hai phía. **Sửa Go** (test đỏ trước), rồi chạy lại với mốc mới. Không sửa golden, không thêm ignore list, không khai `volatile` hay `unordered` để cho qua.

Tác dụng phụ trên dev (đo ở phiên thử của lát 1d.1): không login, không ghi DB (popular chỉ `SELECT`), ES chỉ nhận `_search`. NestJS ghi vào Redis dev: `rate_limit:<ip>:<path>` (khoảng 61 giây), bucket `tb:suggest:<ip>` và `tb:popular:<ip>` (120 giây), cache `search:suggest:result:<q hạ chữ>` (300 giây; 50 key sau phiên suggest 300 request), và v1 (phần popular). Bản mirror sang Go không ghi Redis hay DB.

Rollback theo đầu file. Key v1 dùng chung (S33), nên rollback bất kỳ route nào cũng không làm hai backend lệch nguồn danh sách popular. Rollback nhiều route thì theo thứ tự ngược với thứ tự cắt.

### Suggest `GET /api/v1/search/suggest` (lát 1d.1)

Rule `mode: shadow`, không `volatile`, không `unordered` (spec SP1 §13.A "Proxy"). DoD (§13.A):

1. Golden-fixture (VCR) xanh trong CI. Test ES thật (`internal/search/es_that_integration_test.go`) chạy local xanh với ES dev ở `:9200` (`env -u RUN_CROSS_BACKEND make test-int`; CI luôn skip); dán kết quả vào PR.
2. Phiên shadow: ≥ 200 match, 0 diff, 0 go_error, ≥ 150 match có status Nest 2xx, và ≥ 100 response có `data.products` khác rỗng (cờ `-min-co-products 100` của trafficgen; thiếu thì trafficgen exit 1). `suggestions` luôn `[]` trên dev, nên không có ngưỡng cho nó; nhánh có gợi ý được khoá bằng integration test và golden offline (S35).
3. Dòng `es|…` bằng nhau trước và sau phiên; `search:v2:*` = 0; v1 không đổi trong phiên (`GET` và `hạn`).
4. PR một dòng cắt route kèm dòng ở bảng dưới. "Ghi chú" ghi `match_2xx`, `có products`, dòng `es|…` và trạng thái v1 (`GET`, `hạn`) trước và sau phiên.

Lệnh:

```bash
set -a && . ./.env && set +a
./scripts/trafficgen-data.sh > <file>        # stderr phải có search=<n>prefix với n > 0
go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data <file> -route search-suggest \
  -n 300 -rps 3 -ips 20 -min-co-products 100
go run ./test/shadow/report -since <mốc> -require "GET /api/v1/search/suggest" -min 200 -min-2xx 150
```

- Chu kỳ 20 slot: 13 slot 2xx (gồm HEAD, `/` cuối, Bearer rác), 9 slot có `products` khác rỗng, 6 slot 400 của DTO, 1 slot `%FF` ở path. Người dùng ảo `k` luôn nhận slot `k`.
- `/search/suggest/%FF` có 5 segment, không khớp rule shadow nên về `*` mode `nest`: report không có dòng của nó, 300 request cho `tổng` 285.
- `-rps 3 -ips 20` là 0,15 request/s mỗi IP, dưới RateLimit (100/60 giây) và TokenBucket `suggest` (300 token, 5 token/s). trafficgen mô phỏng cả hai, nên không request nào bị 429.

Số **đã đo** ở phiên shadow thử của lát 1d.1 trên nhánh `sp1d1`: mốc `2026-09-30T02:19:07Z`, HEAD `866ba00`, NestJS thật ở `:8100`, ES dev (`products_v1_202609290942`). Phiên shadow thử lúc soạn plan (mốc `2026-09-29T19:16:54Z`, cây gộp `sp1d1-exp` ở `2d3cdcf`) cho cùng các số tất định này.

| Việc | Status (NestJS) | có products | `report` |
|---|---|---:|---|
| `trafficgen -route search-suggest -n 300 -rps 3 -ips 20` qua proxy | `200: 195`, `400: 105` | 135 | 285 dòng: 285 match, 0 diff, 0 go_error, `match_2xx` 195, `nest_4xx` 90 |

- Trạng thái của phiên: partition `search_log_2026_05`, `search_log_2026_06`; cửa sổ 7 ngày 0 dòng; TimeZone `UTC`. v1 là `"[]"` (NestJS ghi ở phần popular của lượt chụp golden, `EX 3600`); `hạn` là `02:38:24Z` ở hai lần đọc trước phiên (`02:13:57Z`, `02:19:02Z`, cách nhau 305 giây) và `02:38:25Z` ở lần đọc giữa hai phiên (TTL làm tròn theo giây). Phiên chạy khi TTL của v1 còn khoảng 19 phút, đủ cho cả phiên suggest (khoảng 100 giây), thay vì chờ v1 hết hạn. Lúc soạn plan: `hạn` `20:05:05Z`, `20:05:06Z` rồi `20:05:05Z`. `search:v2:*` 0 key trước và sau. Dòng `es|…` trùng ở mọi lần đọc: `index_total=50007`, `delete_total=0`, `merges_total=0`, `_count=50007`.
- Mọi kiểu biến thể đều `match`: có kết quả (gồm Bearer rác) 90, tiền tố từ `-data` 30, rỗng 45, HEAD 15, `/` cuối 15, 400 của DTO 90.
- Leg Go: 285 dòng `mirror=true`, `durationMs` p95 3 ms, lớn nhất 5 ms (phiên lúc soạn plan: p95 6 ms, lớn nhất 17 ms); 0 dòng ERROR (90 dòng WARN là access log của các cặp 400).
- Status và `có products` là tất định với cùng file `-data` (`search=99prefix`) và cùng index: chạy cùng tham số trên app NestJS offline (plan 1d.1 Task 7) cũng ra `200: 195`, `400: 105`, `có products 135`. Nếu số của bạn khác, index hay file `-data` đã đổi: kiểm trước khi đọc kết quả.

### Popular `GET /api/v1/search/popular` (lát 1d.1)

Rule `mode: shadow`, `unordered: [{path: data.items, by: [searchCount]}]` (S50). DoD (§13.A2):

1. Golden-fixture xanh.
2. Integration test dưới 2 plan xanh (`TestStore_TopPopular_KhopCauNestNguyenVan_HaiPlan`).
3. Phiên shadow: ≥ 200 match, 0 diff, 0 go_error, ≥ 150 match 2xx. Miễn ngưỡng items và nối trang (QĐ3, S35).
4. PR một dòng cắt route kèm dòng ở bảng dưới.
5. Khi cắt, người ghi v1 đổi từ NestJS sang Go. PR ghi giá trị và TTL của v1 ngay trước và ngay sau lúc `kill -HUP` proxy.

Lệnh (kịch bản tĩnh, không cần `-data`):

```bash
go run ./test/shadow/trafficgen -proxy http://localhost:8000 -route search-popular -n 300 -rps 2 -ips 20
go run ./test/shadow/report -since <mốc> -require "GET /api/v1/search/popular" -min 200 -min-2xx 150
```

- Chu kỳ 10 slot: thường × 5, HEAD, `/` cuối, query lạ, Bearer rác, `%FF` ở path. `%FF` không khớp rule shadow: 300 request cho `tổng` 270.
- Mỗi `GET`/`HEAD /popular` 200 của NestJS thấy `"[]"` là trượt, chạy aggregate rồi `SET search:popular:v1:top20 <JSON> EX 3600` (NB-016). Vì vậy `hạn` của v1 đổi suốt phiên popular: đó là tác dụng phụ đã biết. Chạy phiên suggest **trước** phiên popular.
- Bản mirror của Go đọc v1 chỉ-đọc; `"[]"` hay vắng thì tự chạy aggregate và **không** ghi (S33). Proxy chỉ mirror sau khi NestJS đã trả lời, nên hai bên đọc cùng v1.
- Khi `pg_inherits` chỉ có `2026_05`, `2026_06`, cửa sổ 7 ngày có 0 dòng và mọi response là `{"items":[]}`. Khi có partition của tháng đang chạy, aggregate có thể ra dòng. Phiên vẫn so được, vì hai bên đọc cùng v1 vừa SET; `unordered` gỡ đảo thứ tự trong nhóm cùng `searchCount`, nhưng không gỡ lệch tập ở biên `LIMIT 20` (NB-018).

Số **đã đo** ở phiên shadow thử của lát 1d.1: mốc `2026-09-30T02:21:02Z`, ngay sau phiên suggest, cùng HEAD, cùng NestJS. Phiên lúc soạn plan (mốc `2026-09-29T19:19:06Z`) cho cùng các số tất định này.

| Việc | Status (NestJS) | `report` |
|---|---|---|
| `trafficgen -route search-popular -n 300 -rps 2 -ips 20` qua proxy | `200: 270`, `400: 30` | 270 dòng: 270 match, 0 diff, 0 go_error, `match_2xx` 270 |

- Mọi kiểu biến thể đều `match`: thường (gồm Bearer rác) 180, HEAD 30, `/` cuối 30, query lạ 30.
- Leg Go: 270 dòng `mirror=true`, `durationMs` p95 1 ms, lớn nhất 2 ms (phiên lúc soạn plan: p95 2 ms, lớn nhất 2 ms); 0 dòng ERROR hay WARN.
- Sau phiên: v1 là `"[]"`, `hạn` `03:23:31Z` (NestJS SET lại ở request popular cuối lúc `02:23:31Z`); `search:v2:*` 0 key; dòng `es|…` và `pg_inherits|…` trùng trước phiên. Log NestJS có đúng 555 dòng request `/api/v1/search*` trong hai phiên (285 suggest, 270 popular; 45 request `%FF` bị middleware decode chặn trước khi ghi log), tức không có traffic search nào khác.

**TimeZone (NB-019).** Cửa sổ 7 ngày so cột `timestamp` không múi giờ với `now()`, nên kết quả phụ thuộc TimeZone của phiên Postgres. `pg.SelfTest` của Go từ chối boot khi TimeZone khác `UTC` và `Etc/UTC` (Postgres dev: `UTC`; image CI `postgres:16.15`: `Etc/UTC`); chốt này chặn cả Go api, xem đoạn "Deploy Go api lên môi trường mới" ở đầu file. PR cắt popular ghi vào "Ghi chú" TimeZone của phiên pool Go trên môi trường thật (qua PgBouncer).

**Trước khi cắt popular: hạn acquire/connect của pool (M-4 review cuối lát 1d.1) — ĐÃ LÀM (PR nhánh `popular-han-pool`).** NestJS dùng Prisma 7 với `@prisma/adapter-pg`: `pg.Pool{max: 30, idleTimeoutMillis: 30_000, connectionTimeoutMillis: 10_000}` (`backend/src/core/database/prisma.service.ts:14-19`); pg-pool 3.13.0 áp hạn 10 giây cho cả chờ lấy connection từ pool lẫn kết nối mới (`connect_timeout`/`pool_timeout` của URL là tham số của engine Rust, không có hiệu lực với driver adapter). `refreshPopular` nuốt lỗi (`search-popular.service.ts:59-70`), nên pool cạn hay PgBouncer không trả lời thì Nest trả 200 `items: []` sau khoảng 10 giây. Trước PR này Go không có hạn nào: service popular chạy dưới `context.WithoutCancel` (S53), pool cạn thì acquire chờ không hạn, PgBouncer không trả lời bắt tay thì connect chờ tới 2 phút (mặc định của pgxpool khi `DATABASE_URL` không có `connect_timeout`, `pgxpool/pool.go:277-279` của pgx v5.11.0) — mode `shadow` thành `go_error`, mode `go` thì treo. PR này thêm `pg.HanLayKetNoi = 10 s` (`internal/platform/pg/timeout.go`) và dùng nó ở hai chỗ:

- **Hạn mở kết nối, cả pool:** `buildPoolConfig` đặt `ConnConfig.ConnectTimeout = pg.HanLayKetNoi` khi URL không có `connect_timeout` (hay có `connect_timeout=0`); URL có `connect_timeout` > 0 thì giữ giá trị của URL. Hạn bọc dial, TLS, startup và xác thực của mỗi kết nối mới (`pgconn/pgconn.go:254-261`), cho mọi route và cả `pg.SelfTest` lúc boot (mỗi lần mở kết nối bỏ cuộc sau 10 giây, trong `bootTimeout` 30 giây của `cmd/api/main.go`). Hạn không bọc tra DNS và `AfterConnect` (nạp 21 enum). Với popular, hạn chờ lấy kết nối phủ cả `AfterConnect`, nên còn một ca biên khác Nest: PgBouncer trả lời bắt tay nhưng pool phía server cạn — Go (khi phải mở kết nối mới) trả `[]` sau 10 giây, Nest không nạp gì sau khi nối nên câu truy vấn chờ tới `query_wait_timeout` của PgBouncer.
- **Hạn chờ lấy kết nối, chỉ popular:** store của `internal/search` lấy kết nối bằng `pool.Acquire` dưới `context.WithTimeout(ctx, pg.HanLayKetNoi)`, rồi chạy câu aggregate trên kết nối đó với ctx gốc. Pool cạn hay kết nối mới chưa mở xong trong 10 giây ⇒ `context.DeadlineExceeded` ⇒ nhánh "DB lỗi ⇒ `[]`" có sẵn (S15): 200 `items: []`, log `ERROR search.popular.refresh_failed`, không SET v1 — như Nest. Mirror và không mirror cùng đi qua store. Test: `TestStore_TopPopular_PoolCan_HetHanLayKetNoi`, `TestHandlerPopular_PoolCan_200RongTrongHan` (pool thật `MaxConns 1` bị giữ), `TestStore_TopPopular_BouncerKhongTraLoi_HetHan` (listener nhận TCP mà không trả byte nào).
- **Câu truy vấn vẫn không hạn** (spec §13.A2): hạn chỉ bọc việc lấy/mở kết nối. Không cần dòng ID mới vì hành vi khớp Nest.

Đo câu aggregate trên dữ liệu cỡ prod: **dời sang checklist deploy** (đoạn "Deploy Go api lên môi trường mới" ở đầu file) — chủ dự án chốt 2026-09-30 khi cắt popular (PR #21), vì dev không có dòng `search_log` nào (QĐ3) và Go với Nest chạy cùng câu, cùng không có statement timeout, cùng hạn 10 giây lấy/mở kết nối, nên việc đo không đổi độ khớp Nest mà chỉ là rủi ro dung lượng khi lên prod. Quan sát, **không đổi** ở PR này: (1) cỡ pool Go mặc định là `max(4, NumCPU)` (pgxpool, vì `DATABASE_URL` không có `pool_max_conns`), Nest là `max: 30`, nên dưới tải đồng thời cao pool Go cạn sớm hơn; khi cạn, popular của cả hai trả `[]` sau 10 giây. (Từ PR nhánh `search-pool-metric`: mặc định 30 khi `DATABASE_URL` không đặt `pool_max_conns`, như Nest — mục "Trước khi cắt `/search`", việc (1).) (2) Ở mode `shadow`, trần mirror (10 giây, tính từ lúc proxy gửi bản mirror) bằng đúng hạn lấy kết nối, nên khi pool Go cạn thật, leg Go vẫn có thể thành `go_error` thay vì `[]`; ở mode `go` request trả 200 `[]` sau khoảng 10 giây. (3) Các route khác chỉ có hạn mở kết nối; chờ lấy kết nối khi pool cạn vẫn theo ctx của từng route.

### Search `GET /api/v1/search` (lát 1d.2)

Rule `mode: shadow`, không `volatile`, không `unordered` (spec SP1 §13.B "Differ và proxy", S36). Hai bên cùng nhánh (ES hay FTS) thì tất định. Breaker là của từng process: khi ES chậm quanh 1,5 giây, một bên có thể chạy FTS còn bên kia không. Cặp đó là `diff` (QĐ4), và phiên không đạt: tra log `search.fallback_triggered` và `cb_state` của hai phía theo `correlationId`, ghi nguyên nhân vào PR, rồi chạy lại khi ES ổn định. DoD (§13.B "Trình tự và DoD"):

1. Breaker xanh trên bảng S0–S11 (`TestBreaker_KhopOracleOpossum`). Body ES trùng byte body Nest (`TestDungBodyTimKiem_TrungByteNest`). Integration FTS và `search_log` xanh (`TestTimFTS_KhopCauPrismaNguyenVan_TrenCungDB`, `TestStore_ThemSearchLog_KhopCauPrisma`). Golden-fixture xanh (92 golden `search-tk-*`, 45 VCR). Test ES thật (`TestBodyTimKiem_ESThat_CungKetQuaBodyNest`) chạy local xanh với ES dev; dán kết quả vào PR.
2. Phiên shadow: ≥ 200 match, 0 diff, 0 go_error, ≥ 150 match 2xx, ≥ 100 response có `data.items` khác rỗng và ≥ 30 lượt nối trang bằng `nextCursor` thật (hai ngưỡng của route danh sách, cờ `-min-co-items 100 -min-noi-trang 30`). Không có ngưỡng FTS: trafficgen không làm ES lỗi (QĐ4, S48); nhánh FTS được khoá bằng golden probe và integration test.
3. Dòng `es|…` bằng nhau trước và sau phiên. `search:v2:*` = 0 và `lock:search:*` = 0: bản mirror không đọc, không ghi cache hay khoá (S4). Kiểm S2 như dưới.
4. PR một dòng cắt route kèm dòng ở bảng dưới. "Ghi chú" ghi `match_2xx`, `có items`, `nối trang`, dòng `es|…`, `pg_inherits` và kết quả S2. Sau cắt, Go INSERT `search_log`; partition vẫn do cron của NestJS tạo (S49, NB-015).

Lệnh:

```bash
set -a && . ./.env && set +a
./scripts/trafficgen-data.sh > <file>        # stderr phải có search=<n>prefix/<m>word với m > 0, và search=1category/1shop
go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data <file> -route search \
  -n 300 -rps 2 -ips 20 -min-co-items 100 -min-noi-trang 30
go run ./test/shadow/report -since <mốc> -require "GET /api/v1/search" -min 200 -min-2xx 150
```

- Chu kỳ 20 slot (`test/shadow/trafficgen/scenarios_search.go`): trang 1 relevance × 2 với từ của `-data`; 5 chuỗi nối trang (`limit=7` relevance, `sort=price_asc&limit=9`, `sort=newest&limit=11`, `sort=rating&limit=13`, `sort=sold&limit=5`); sort khác × 2; lọc × 2; biến thể × 3; HEAD; `/` cuối; Bearer rác; 400 của DTO × 2; `%FF` ở path. Người dùng ảo `k` luôn nhận slot `k`.
- Không biến thể nào làm ES lỗi: `limit` ≤ 100, cursor tự dựng không giải ra mảng, và cursor đi vào `search_after` chỉ là `nextCursor` thật (S48, NB-010; `TestKichBanSearch_KhongSinhInputLamESLoi`).
- `/search/%FF` có 4 segment, không khớp rule shadow nên về `*` mode `nest`: 300 request cho `tổng` 285.
- `-rps 2 -ips 20` là 0,1 request/s mỗi IP, dưới RateLimit (100/60 giây) và TokenBucket `search` (60 token, 1 token/s). trafficgen mô phỏng cả hai, nên không request nào bị 429.
- Trong phiên và 300 giây trước phiên, không ai bắn `/search*` lên NestJS (runbook chung). Không chạy `make test-int` trong phiên: integration test của `search_log` ghi vào database tạm trên cùng Postgres, và lỗi partition của nó mang câu sqlc `-- name: InsertSearchLog`, làm sai phép đếm S2.

**Kiểm S2 và breaker.** Script dưới đây chỉ đọc: SQL trong giao dịch `READ ONLY` có `SET LOCAL statement_timeout`; log Postgres qua `docker logs`; log NestJS; `GET /api/v1/metrics` của NestJS; log JSON của Go api. Lưu thành file tạm (ví dụ `/tmp/kiem-search-tk.sh`). Chạy trước phiên (mốc tuỳ ý, ví dụ 30 phút trước) và sau phiên (mốc của phiên, kèm log Go): `set -a && . ./.env && set +a && bash /tmp/kiem-search-tk.sh <mốc> [log Go]`.

```bash
#!/usr/bin/env bash
# Kiểm S2 và breaker của phiên shadow GET /api/v1/search (spec SP1 §13.B "Kiểm
# S2", "Differ và proxy"). CHỈ ĐỌC.
# Dùng: kiem-search-tk.sh <mốc RFC3339, vd 2026-09-30T21:00:00Z> [log JSON của Go api]
#   - search.search_log: partition (pg_inherits), có partition cho tháng hiện tại
#     (UTC) không, tổng số dòng (giao dịch READ ONLY, SET LOCAL statement_timeout);
#   - log Postgres từ mốc (docker logs, chỉ đọc): số lỗi
#     `no partition of relation "search_log"`, tách theo câu lệnh cùng pid:
#     `nest` = câu Prisma `INSERT INTO "search"."search_log"`, `go` = câu sqlc
#     `-- name: InsertSearchLog` (phải 0: bản mirror không INSERT; make test-int
#     cũng sinh câu này, nên không chạy nó trong phiên);
#   - log NestJS từ mốc (chỉ đọc): số response theo method và lớp status của
#     GET/HEAD /api/v1/search (một "/" cuối cũng tính), số dòng `Failed to write
#     search_log`, `search.fallback_triggered` và `cb_state`;
#   - breaker es-search của NestJS: dòng cb_* của GET /api/v1/metrics;
#   - log Go (nếu có đối số thứ hai) từ mốc: số dòng `search.fallback_triggered`,
#     `cb_state`, `Failed to write search_log`.
# Chưa có partition cho tháng hiện tại: `nest` phải bằng số 2xx của NestJS.
# Có partition: số dòng search_log tăng thêm phải bằng số đó.
set -euo pipefail
MOC=$1
echo "s2 lúc $(date -u +%Y-%m-%dT%H:%M:%SZ), từ mốc $MOC"
docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' flashsale_postgres \
  psql -X -q -At -v ON_ERROR_STOP=1 -U root -d flashsale <<'SQL'
BEGIN READ ONLY;
SET LOCAL statement_timeout = '5s';
SELECT 'pg_inherits|' || string_agg(c.relname, ',' ORDER BY c.relname)
  || '|thang-hien-tai=' || to_char(now() AT TIME ZONE 'UTC', '"search_log_"YYYY_MM')
  || '|co-partition=' || bool_or(c.relname = to_char(now() AT TIME ZONE 'UTC', '"search_log_"YYYY_MM'))
  FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
 WHERE i.inhparent = 'search.search_log'::regclass;
SELECT 'search_log|' || count(*) FROM search.search_log;
ROLLBACK;
SQL
python3 - <(docker logs --since "$MOC" flashsale_postgres 2>&1) <<'PY'
import collections, re, sys
cho, dem = {}, collections.Counter()
for l in open(sys.argv[1], encoding='utf-8', errors='replace'):
    m = re.match(r'\S+ \S+ UTC \[(\d+)\] (ERROR|STATEMENT):  (.*)', l)
    if not m:
        continue
    pid, loai, noi = m.groups()
    if loai == 'ERROR':
        if noi.startswith('no partition of relation "search_log"'):
            cho[pid] = True
    elif cho.pop(pid, False):
        k = ('nest' if noi.startswith('INSERT INTO "search"."search_log"') else
             'go' if noi.startswith('-- name: InsertSearchLog') else 'khac')
        dem[k] += 1
print(f"loi-partition|nest={dem['nest']}|go={dem['go']}|khac={dem['khac']}|chua-thay-statement={len(cho)}")
PY
LOG=$(ls -t /home/ddevtk/code/flash-sale/backend/logs/combined*.log | head -1)
python3 - "$LOG" "$MOC" <<'PY'
import collections, datetime, json, sys, urllib.request
gio = lambda s: datetime.datetime.fromisoformat(s.replace('Z', '+00:00'))
moc, dem, su, ghi = gio(sys.argv[2]), collections.Counter(), collections.Counter(), 0
for l in open(sys.argv[1], encoding='utf-8'):
    if not any(k in l for k in ('"/api/v1/search', 'Failed to write search_log', 'fallback_triggered', 'cb_state')):
        continue
    r = json.loads(l)
    if gio(r['timestamp']) < moc:
        continue
    if str(r.get('message', '')).startswith('Failed to write search_log'):
        ghi += 1
    elif r.get('event') in ('search.fallback_triggered', 'cb_state'):
        su[r['event']] += 1
    elif 'statusCode' in r and r.get('url', '').split('?')[0] in ('/api/v1/search', '/api/v1/search/'):
        dem[(r['method'], r['statusCode'] // 100)] += 1
print('nest|' + ' '.join(f'{m} {s}xx: {n};' for (m, s), n in sorted(dem.items()))
      + f" 2xx tổng {sum(n for (m, s), n in dem.items() if s == 2)}|Failed to write search_log: {ghi}"
      + f"|search.fallback_triggered: {su['search.fallback_triggered']}|cb_state: {su['cb_state']}")
with urllib.request.urlopen('http://localhost:8100/api/v1/metrics', timeout=10) as r:
    cb = [l for l in r.read().decode().splitlines() if l.startswith('cb_') and 'es-search' in l]
print('nest-metrics|' + ('; '.join(cb) or 'không có dòng cb_* của es-search'))
PY
if [ $# -ge 2 ]; then
python3 - "$2" "$MOC" <<'PY'
import collections, datetime, json, sys
gio = lambda s: datetime.datetime.fromisoformat(s.replace('Z', '+00:00'))
moc, dem = gio(sys.argv[2]), collections.Counter()
for l in open(sys.argv[1], encoding='utf-8'):
    r = json.loads(l)
    if gio(r['time']) >= moc:
        m = r.get('msg', '')
        dem['Failed to write search_log' if m.startswith('Failed to write search_log') else m] += 1
print('go|' + '|'.join(f'{k}: {dem[k]}' for k in ('search.fallback_triggered', 'cb_state', 'Failed to write search_log')))
PY
fi
```

- `pg_inherits|…|co-partition=false`: chưa có partition cho tháng hiện tại (UTC), mọi INSERT lỗi. Sau phiên, `loi-partition|nest=` phải bằng `2xx tổng` của dòng `nest|…`, và `go=0`. `go` khác 0 nghĩa là bản mirror đã INSERT, hoặc có `make test-int` chạy trong phiên.
- `co-partition=true`: INSERT thành công. Sau phiên, số ở dòng `search_log|` phải tăng đúng bằng `2xx tổng` của NestJS, và `loi-partition` ra `nest=0`, `go=0`.
- Cả hai cách đều đếm HEAD: NestJS ghi `search_log` cho mọi 200 đi qua service, kể cả HEAD và trúng cache (NB-013). Log NestJS có một dòng `Failed to write search_log: …` cho mỗi INSERT lỗi.
- Breaker đứng yên: dòng `nest|…` có `search.fallback_triggered: 0|cb_state: 0`; `nest-metrics|…` chỉ có `outcome="success"` (không `fail`, `timeout` hay `short-circuit`); dòng `go|…` có `search.fallback_triggered: 0|cb_state: 0`.
- Key cache `/search` của NestJS là `search:result:<h>` (60 giây), khác namespace với `search:v2:result:<h>` của Go. Dòng `search:*` của script chung đếm cả key của NestJS.

Số **đã đo** ở phiên shadow thử lúc soạn plan 1d.2: mốc `2026-09-30T20:22:24Z`, cây gộp `sp1d2-exp` ở `4225cd8`, NestJS thật ở `:8100`, ES dev (`products_v1_202609290942`).

| Việc | Status (NestJS) | có items | nối trang | `report` |
|---|---|---:|---:|---|
| `trafficgen -route search -n 300 -rps 2 -ips 20` qua proxy | `200: 255`, `400: 45` | 229 | 70 (gửi 70) | 285 dòng: 285 match, 0 diff, 0 go_error, `match_2xx` 255, `nest_4xx` 30 |

- Mọi kiểu biến thể đều `match`: trang 1 (gồm Bearer rác) 45, năm chuỗi nối trang mỗi chuỗi 1 lượt đầu và 14 lượt gửi `nextCursor` thật, sort 30, lọc 30, biến thể 45, HEAD 15, `/` cuối 15, 400 của DTO 30.
- Trạng thái ở ba lần đọc (`20:17:00Z`, `20:22:16Z` cách 316 giây, sau phiên `20:25:08Z`): `pg_inherits` chỉ `search_log_2026_10` (cron của NestJS đã tạo tháng 10 và bỏ `2026_05`, `2026_06`; tháng 9 không có partition); `search_log` 0 dòng trước và sau; cửa sổ 7 ngày 0 dòng; TimeZone `UTC`; dòng `es|products_v1_202609290942|…|index_total=0|…|merges_total=0|…|_count=50007` trùng ở mọi lần đọc (ES khởi động lại khoảng `19:39Z`, nên bộ đếm `_stats` bắt đầu từ 0); `search:v2:*` 0 và `lock:search:*` 0 ở mọi lần đọc; `search:*` 0 trước phiên, 60 sau phiên (key `search:result:*` của NestJS). Request `/search*` cuối của NestJS trước phiên lúc `19:44:06Z` (lượt chụp golden).
- S2 (chưa có partition): `loi-partition|nest=255|go=0|khac=0`, bằng 255 response 2xx của NestJS (240 GET + 15 HEAD). Log NestJS có 255 dòng `Failed to write search_log: no partition of relation "search_log" found for row`.
- Breaker: `cb_calls_total{name="es-search",outcome="success"}` của NestJS từ 72 lên 253 (+181, bằng số dòng `search.executed backend=elasticsearch`; 74 lượt còn lại trúng cache), không có outcome khác, không `cb_state`. `search.fallback_triggered` 0 ở cả hai phía.
- Leg Go: 285 dòng `mirror=true` (240 GET 200, 15 HEAD 200, 30 GET 400 mức WARN là access log), `durationMs` p50 19, p95 63, lớn nhất 72; 255 dòng `search.executed backend=elasticsearch degraded=false cacheHit=false` (bản mirror bỏ cache nên gọi ES ở mọi request 2xx, KS1d Hd D1); 0 dòng ERROR; 0 dòng `Failed to write search_log`. Log NestJS có 285 dòng `/api/v1/search*` trong phiên (15 request `%FF` bị middleware decode chặn trước khi ghi log). shadowproxy 0 dòng WARN hay ERROR.
- Số tất định với cùng file `-data` (`search=99prefix/27word`, `search=1category/1shop`) và cùng index: trùng từng con số dự báo của plan 1d.2 (trafficgen qua NestJS giả). Step 12 của Task 5 (`-n 40`, bắn thẳng NestJS thật) cũng trùng dự báo. Nếu số của bạn khác, kiểm index và file `-data` trước khi đọc kết quả.
- Phiên chạy lại ở Task 8 khi thực thi plan 1d.2 (mốc `2026-09-30T22:04:39Z`, HEAD `3a2c40c`, cùng file `-data` và cùng index) cho cùng mọi số tất định: 285 `match`, 0 diff, `match_2xx` 255, có items 229, nối trang 70, S2 `loi-partition|nest=255|go=0`. Chỉ số không tất định khác: `search:*` 65 sau phiên (đọc 10 giây sau request cuối, thay vì khoảng 15 giây), `cb_calls_total{name="es-search",outcome="success"}` của NestJS 325 → 506 (mức gốc khác, độ tăng vẫn +181).

Tác dụng phụ trên dev: không login, không ghi DB từ phía agent. NestJS ghi vào Redis dev `rate_limit:<ip>:<path>` (khoảng 61 giây), bucket `tb:search:<ip>` (120 giây), cache `search:result:<h>` (60 giây) và khoá `lock:search:result:<h>` (nhả ngay). ES chỉ nhận `_search` (181 của NestJS, 255 của bản mirror). Mỗi response 2xx của NestJS INSERT một dòng `search_log`: khi chưa có partition thì chỉ để lại cặp ERROR + STATEMENT trong log Postgres; khi đã có partition thì là dòng thật, và dòng có `result_count > 0` (244 trong 255 của phiên này; 11 là zero-hit) vào cửa sổ 7 ngày của popular. Bản mirror sang Go không ghi Redis hay DB.

**Trước khi cắt `/search` (việc phải chốt).** Review cuối lát 1d.2 để lại ba việc. Chủ dự án chốt (1) và (2) ngày 2026-10-03, và cả hai đã làm ở PR nhánh `search-pool-metric`. (3) và (4) (thêm ở PR đó) là việc phải xong trước hay cùng PR cắt:

1. **Pool Postgres và bộ ghi `search_log` — ĐÃ LÀM (PR nhánh `search-pool-metric`).** Vấn đề: sau cắt, mỗi response 200 của Go sinh một goroutine INSERT `search_log` (fire-and-forget, không có trần đồng thời), dùng chung pool của Go với FTS và mọi route mode `go`; Postgres chậm thì mỗi lần ghi giữ một kết nối tới 5 giây (`hanGhiSearchLog`). Trước PR đó pool là mặc định của pgxpool, `max(4, NumCPU)` kết nối. Chủ dự án chọn tăng pool như NestJS: `DATABASE_URL` không đặt `pool_max_conns` thì pool có `pg.SoKetNoiToiDa` = 30 kết nối, như `max: 30` của `pg.Pool` bên NestJS (`backend/src/core/database/prisma.service.ts:14-19`); có đặt thì giữ giá trị của chuỗi (`buildPoolConfig`, `internal/platform/pg/pool.go`; test `TestBuildPoolConfig_SoKetNoiToiDa`, ở dạng URL lẫn keyword/value). pgxpool đọc rồi xoá `pool_max_conns` và tự đặt mặc định khi vắng (`pgxpool/pool.go:373-388` của pgx v5.11.0), nên Go đọc lại chuỗi bằng `pgconn.ParseConfig` để biết chuỗi có đặt hay không. Bộ ghi vẫn không có trần đồng thời riêng: trần của nó là 30 kết nối của pool. PgBouncer dev (`docker-compose.yml:28-30` của repo NestJS: `transaction`, `MAX_CLIENT_CONN` 1000, `DEFAULT_POOL_SIZE` 20) nhận tối đa 30 kết nối client của Go cộng 30 của NestJS; phía Postgres vẫn tối đa 20 kết nối cho mỗi cặp user/database, như trước.
2. **Quan sát breaker và search — ĐÃ LÀM (PR nhánh `search-pool-metric`).** Vấn đề: NestJS phát `cb_calls_total`, `cb_state`, `cb_state_transitions_total` của breaker `es-search` (`resilience/resilience.metrics.ts`) và `search_*` (`modules/search/metrics/search-metrics.ts`); cảnh báo `CircuitBreakerOpen` (`cb_state == 2`, for 1m, critical, team oncall; `docker/observability/prometheus/alerts/http.rules.yml` và `deploy/k8s/observability/base/prometheus/alerts-configmap.yaml` của repo NestJS) đứng im sau cắt nếu Go không phát. Chủ dự án chọn thêm metric cùng tên và nhãn NestJS vào registry riêng của `internal/platform/obs`:
   - `cb_calls_total{name,outcome}` (success, fail, short-circuit, timeout), `cb_state{name}` (0 CLOSED, 1 HALF_OPEN, 2 OPEN) và `cb_state_transitions_total{name,from,to}` do `internal/platform/breaker` phát (`metric.go`), cập nhật đúng lúc đổi trạng thái, kể cả HALF_OPEN do hẹn giờ. `cb_state{name="es-search"} 0` có ngay lúc boot; NestJS chỉ có chuỗi từ lần đổi trạng thái đầu tiên (ID-022). `from` là trạng thái thật như log `cb_state` của Go (NB-030).
   - `search_cache_hit_total{cache_type="search"}`, `search_results_zero_total`, `search_es_errors_total{error_type}` ở đúng các chỗ `search.service.ts:70-162` tăng, gồm cả hai catch (ES lỗi rồi FTS lỗi ⇒ tăng hai lần). `error_type` là `err.name` mà NestJS ra cho cùng loại lỗi: bảng ánh xạ ở `tenLoiFallback`, `tenLoiFTS`, `tenLoiTimKiem` (`internal/search/metric.go`) và `es.TenLoiNest` (`internal/platform/es`). Bản mirror không tăng `search_*` (NestJS đã đếm chính request đó); bản mirror vẫn đi qua breaker nên `cb_*` có tăng.
   - `search_requests_total` và `search_latency_seconds` không port: `http_requests_total` và `http_request_duration_seconds` theo nhãn route thay được.
   - Test: `TestMetric_*` (`platform/breaker`), `TestTenLoiNest_*` (`platform/es`), `TestTimKiem_Metric_*` (`search`), `TestRouter_Metrics_BreakerVaSearchLucDung` và `TestTimKiem_RouterThat_Metric` (`cmd/api`).
   - Metric chỉ có ích khi Prometheus scrape Go api: xem (4).

3. **Phiên shadow mới trên master sau merge.** Tháng 10 đã có partition `search_log_2026_10`, nên S2 đi nhánh `co-partition=true`: số dòng `search_log` tăng thêm phải bằng `2xx tổng` của NestJS, và `loi-partition` ra `nest=0`, `go=0`. NestJS ghi dòng thật vào DB dev (mỗi 2xx một dòng; dòng có `result_count > 0` vào cửa sổ 7 ngày của popular).

4. **Prometheus scrape Go api — ĐÃ LÀM 2026-10-06** (chủ dự án làm ở repo NestJS; agent chỉ đọc repo đó): job `flash-sale-api-go` (`host.docker.internal:8180`, `metrics_path: /api/v1/metrics`) đã vào `docker/observability/prometheus/prometheus.yml` của repo NestJS và đã kiểm UP; nhãn `status_code` của `http_requests_total` đã trùng NestJS từ PR #27. Phần k8s (annotation `prometheus.io/*` cho pod Go api) vẫn là việc của lúc deploy lên k8s. Mô tả lúc chưa làm, giữ làm lý do: Prometheus chỉ scrape `/api/v1/metrics` qua proxy: job `flash-sale-api` (`docker/observability/prometheus/prometheus.yml:12-18` của repo NestJS) trỏ `host.docker.internal:8000`, tức shadowproxy, mà rule `*` đưa `/api/v1/metrics` về NestJS. Vì vậy metric của Go (cả `cb_*`, `search_*` của (2) lẫn `http_*` có từ SP0) chưa ai thấy. Cần (docker đã xong, k8s chưa):
   - docker: thêm một job scrape thẳng Go api, `metrics_path: /api/v1/metrics`, cổng `PORT` của Go api (mặc định 8180);
   - k8s: job `flash-sale-api-pods` (`deploy/k8s/observability/base/prometheus/configmap.yaml:19-40`) tìm pod theo annotation `prometheus.io/scrape`, `prometheus.io/port`, `prometheus.io/path`, như pod NestJS (`deploy/k8s/base/deployment.yaml:23-25`). Pod Go api cần ba annotation đó (cổng của Go api), hoặc một job riêng.

   Cảnh báo `CircuitBreakerOpen` (`expr: cb_state == 2`, `http.rules.yml:40-48`, `alerts-configmap.yaml:81-89`) không lọc `job` hay `instance`, nên chỉ cần thêm nguồn scrape, không sửa rule. Trong lúc `/search` còn ở mode `shadow`, breaker của Go (do bản mirror gọi ES) có thể mở và bắn cảnh báo riêng, với `job`/`instance` của Go: đó là tín hiệu thật về ES nhìn từ Go, không phải nhiễu. Sau khi cắt, chuỗi `cb_state` của NestJS đứng ở giá trị cuối (breaker đang OPEN thì sau 30 giây tự sang HALF_OPEN, giá trị 1), nên không bắn thêm.

### Trạng thái dev lúc chụp golden search (lát 1d.1)

Golden sống của suggest và popular chỉ tái lập được khi biết trạng thái lúc chụp (spec SP1 §13.2, §13.A2 "Golden"). Golden trong repo là của lượt chụp khi thực thi plan 1d.1 Task 10, ngày 2026-09-30 (giờ UTC):

- `CHI_MUC=search-suggest` `01:32:49Z`–`01:38:00Z` (trong đó chờ 275,2 giây cho key cache `search:suggest:result:ab` của NestJS hết hạn, trước mục dùng `q=ab`), rồi `CHI_MUC=search-popular` `01:38:18Z`–`01:38:28Z`. `--kiem` trên app NestJS offline KHỚP 56 golden sống của suggest và 10 của popular.
- Trước mỗi phần (kiểm lúc `01:32:44Z` và ngay trước phần popular): `pg_inherits` chỉ có `search_log_2026_05` và `search_log_2026_06` (không `2026_10`, không DEFAULT); cửa sổ 7 ngày 0 dòng; TimeZone `UTC`; v1 vắng (`TTL -2`). Phần popular để lại v1 `"[]"` `EX 3600` (hết hạn khoảng `02:38:24Z`).
- 82 golden, 37 VCR, fixture `10a5342a0969.sql` và 8 dòng `chi-muc.yaml` trùng từng byte các file của lượt chụp lúc soạn plan (2026-09-29: suggest `17:53:22Z`–`17:58:43Z`, popular `17:59:02Z`–`17:59:17Z`, lượt lặp `18:59Z`–`19:05Z`), cũng trên trạng thái đó.

Sau mốc cron của NestJS (2026-09-30T18:00Z, có thể trễ theo thời gian máy suspend), nếu đã có partition `search_log_2026_10` thì golden popular sống không chụp lại được theo điều kiện (b) của §13.A2 nữa: dừng lại và hỏi chủ dự án. Replay không bị ảnh hưởng, vì nó dựa trên fixture 0 dòng và DB trắng.

### Trạng thái dev lúc chụp golden search (lát 1d.2)

Golden `search-tk-*` trong repo là của lượt chụp khi soạn plan 1d.2 (Task 7), ngày 2026-09-30 (giờ UTC). Hai lượt bắn NestJS sống của lát đều chạy khi tháng 9 không có partition, nên không INSERT `search_log` nào thành công:

- Step 12 của Task 5 (`trafficgen -route search -n 40 -rps 2 -ips 20`, bắn thẳng `:8100`) `19:40:09Z`–`19:40:29Z`: `200: 34`, `400: 6`, có items 31, nối trang 5. Lỗi partition trong log Postgres 233 → 267 (+34, bằng số 2xx của NestJS).
- `CHI_MUC=search-tk` `19:42:42Z`–`19:44:19Z`: 92 golden (43 VCR sống, 35 mục 400 và path, 2 mục `tb-het`, 12 mục probe `search-offline`) và 45 VCR; `--kiem` trên app NestJS offline KHỚP 76 golden sống. Lỗi partition 267 → 430 (+163 = 42 mục 200 sống, 1 mục 304 của If-None-Match vì service vẫn chạy và INSERT, 120 GET làm cạn hai bucket `tb:search:<ip>`).
- Trạng thái trước (`19:42:36Z`) và sau (`19:44:32Z`) lượt chụp: `pg_inherits` chỉ `search_log_2026_10`; `search_log` 0 dòng; TimeZone `UTC`; ES `products_v1_202609290942` `_count` 50 007, `index_total` 0, merges 0; `search:result:*` 0 rồi 2 key; `lock:search:*` 0; bucket `tb:search:10.77.10.41` và `.42` 0 rồi 2 key.
- 429 của `/search` chụp sống bằng `special: tb-het` (`search-tk-429`, `search-tk-head-429`): 60 GET `q=zzqy` (zero-hit) cho mỗi X-Forwarded-For, rồi chụp lượt thứ 61.

Từ 2026-10-01T00:00Z, partition `search_log_2026_10` nhận INSERT. Mỗi lần chụp lại (163 response 2xx) hay mỗi phiên (255) thêm bấy nhiêu dòng thật. Dòng có `result_count > 0` (42 của lượt chụp, 244 của phiên) vào cửa sổ 7 ngày của popular, nên v1 (làm mới lúc 02:00 ICT, hay ở mỗi `/popular` 200) có thể khác `"[]"`. Trước khi chụp lại golden popular hay suggest sống, xem lại điều kiện (b) của §13.A2 và dòng `cua-so-7-ngay|…` của script chung.

## Route auth POST (lát 2a: refresh rồi logout)

Spec SP2 §10.6 (cổng QĐ7, A7), §11.6 (thứ tự cắt, quan sát, rollback; A15, A47). Thứ tự cắt: `POST /api/v1/auth/refresh` trước, `POST /api/v1/auth/logout` sau khi refresh đã chạy ổn. Login, register (lát 2b): mục "Lát 2b: login rồi register". Anonymize (lát 2c): mục "Lát 2c: anonymize", cuối phần này.

**Luật an toàn hạ tầng (mọi lát của route auth; sau sự cố 2026-10-07: một ca đỏ gửi `SWAPDB 15 0` lên Redis dùng chung và xoá dữ liệu dev DB 0):** Redis DB 15 của test nằm CHUNG instance với dev DB 0/1 (và một dự án khác). Không gửi lệnh Redis nào ngoài API lên dev: phiên tải, smoke và ma trận X chỉ đi qua request HTTP; Redis dev chỉ đọc. Ghi Redis dev ngoài API chỉ được ở ba chỗ: `DEL perms:USER` của X7 (bốn lần mỗi lượt); đường dự phòng `authn.BoPhien.ThuHoi` của harness X trong `t.Cleanup` — chỉ phiên của chính tài khoản X, chỉ khi dọn qua API (logout, refresh cũ) thất bại, cùng chuỗi lệnh với logout; `kiemphien -thu-hoi` khi rollback, chỉ khi chủ dự án duyệt lúc sự cố (spec SP2 §0 luật dừng 2). Lệnh xuyên DB hay toàn server (`SWAPDB`, `MOVE`, `FLUSHALL`, `SELECT` khác 15, `CONFIG SET`, `DEBUG`, `EVAL` lạ…) cấm với Redis thật, kể cả dạng tưởng vô hại; bước dựng của golden offline và authdiff chỉ nhận 8 lệnh của `authdiff.LenhRedisDuoc`. Ca đỏ của chốt an toàn (lệnh cấm, DB sai, tên database sai) không chạm hạ tầng thật: kiểm ở hàm thuần hay trỏ Redis/Postgres vào địa chỉ chết `127.0.0.1:9`. Nghi đã chạm dev: dừng, chỉ đọc để xác nhận (`INFO commandstats`, `INFO keyspace`, `SCAN`), báo chủ dự án; không tự khôi phục. Lưu ý `redis-cli` (7.4): ở chế độ một lệnh, AUTH lỗi (`AUTH failed` trên stderr, vd. `REDISCLI_AUTH` có giá trị mà server không đặt mật khẩu) thì nó vẫn chạy lệnh nhưng BỎ QUA `-n` — lệnh tới DB 0. Thấy `AUTH failed` thì kết quả không phải của DB đã chọn; không dùng `redis-cli -n 15` cho lệnh ghi.

**Tiền đề trước PR cắt** — kiểm từng mục, ghi kết quả vào PR; mục nào chưa đạt thì chưa mở PR cắt:

- `backend/dist` build từ **đúng commit** Nest đang chạy ở `:8100`, bằng Node `v24.15.0` (probe offline, authdiff và oracle nạp class từ dist đó). Ghi commit Nest vào PR.
  - Ghi chú 2026-10-06: Nest `:8100` đang chạy `backend/dist/main` khởi động 2026-10-03 11:25, và authdiff nạp đúng dist này, nên điều kiện đạt khi Nest chưa được build lại hay khởi động lại bằng code khác kể từ đó. Nếu có (kiểm giờ khởi động tiến trình và `git log` của repo Nest), build lại dist rồi chạy lại cổng.
- `.env` có `SEED_USER_PASSWORD` (mật khẩu tài khoản dev của ma trận X và smoke; dev lúc lát 2a mới có `SMOKE_USER_PASSWORD` dùng dự phòng).
- Prometheus scrape thẳng Go api `:8180` — **ĐÃ LÀM 2026-10-06**: chủ dự án đã thêm job `flash-sale-api-go` (`host.docker.internal:8180`, `/api/v1/metrics`) vào `docker/observability/prometheus/prometheus.yml` của repo Nest và đã kiểm UP; nhãn `status_code` trùng Nest từ PR #27 (mục (4) của phần `/search` ở trên). Trước PR cắt chỉ cần xem lại target còn UP.
- Go api `:8180` chạy lại từ master (bản đã có route refresh, logout); smoke bên dưới chạm đúng tiến trình đó.
- **Quyết định bộ nhớ của `jsbody`** (review cuối lát 2a): cây `Value` tốn khoảng 80× cỡ thân (đo: mảng số 100 kB ⇒ 8,1 MB; 102 399 dấu `[` ⇒ 12,9 MB), dựng TRƯỚC auth và rate limit, cho mọi request non-GET. Chọn một và ghi vào PR: đo dưới tải so với Node; chỉ kiểm cú pháp (không dựng cây) cho route không đọc thân; hay `Value` lười. — **ĐÃ LÀM**: phương án (b), chủ dự án chốt 2026-10-06; PR "jsbody: Middleware chỉ kiểm cú pháp, Value dựng lười, đọc thân theo Content-Length" (nhánh `jsbody-luoi`).
  - `Middleware` chỉ kiểm cú pháp, dùng chung máy trạng thái và code báo lỗi với parser dựng cây (cờ `chiKiem`), nên 400/500 không đổi. `From(ctx)` dựng `Value` ở lần gọi đầu, tức là trong handler, sau guard và RateLimit. Thân identity có Content-Length được đọc vào slice đúng cỡ, không còn bộ đệm 32 KB mỗi POST. Spec SP2 §18 mục 11.
  - Số đo sau sửa, một request qua `Middleware` với handler không đọc thân (`BenchmarkMiddleware`, `-cpu 1`, ghim lõi, median 3 lượt; trước ⇒ sau):
    - mảng số 100 KB: 8,0 MB, 51 239 alloc, 4,2 ms ⇒ 305 KB, 11 alloc, 0,45 ms (số "8,1 MB" ở câu trên là lượt đo của review, cùng đại lượng);
    - lồng sâu 51 200 tầng: 12,3 MB, 153 635 alloc, 7,3 ms ⇒ 319 KB, 21 alloc, 0,42 ms;
    - 102 399 dấu `[` (400): 12,5 MB, 6,9 ms ⇒ 343 KiB (≈ 351 000 byte), 0,45 ms;
    - thân login 65 byte: 34 KB, 5,5 µs ⇒ 0,8 KB, 0,7 µs.
  - Handler gọi `From` (login, register) vẫn dựng cây như trước, cộng thêm lượt kiểm: mảng số 4,9 ms, chuỗi dài 0,46 ms (trước 0,30 ms).
  - Khoá bằng `TestMiddleware_CapPhat_ChanHoiQuy` (trần 3,5× cỡ thân + 4 KB, ≤ 40 alloc; đỏ trên master 7550a3a) và fuzz vi sai `FuzzKiemCuPhap_KhopParse` (job `unit` của CI, 30 s).
- Bốn chốt an toàn của `scripts/probe/p-auth-offline.mjs` (từ chối secret dev, tên DB thử, `REDIS_DB` = 15, `NODE_ENV` khớp tiền tố golden) mỗi chốt có một test exit 2 trước mọi I/O (chốt `NODE_ENV` chỉ áp cho chế độ `--chup`; ở `--kiem`, `--dua`, `--phuc-vu` lệch `NODE_ENV` vẫn exit 1 sau `FLUSHDB` DB 15 — vô hại vì chỉ DB 15) — **ĐÃ CÓ**: `TestProbeAuthOffline_ChotAnToanExit2TruocIO` (`test/integration/probe_auth_offline_chot_test.go`; Redis và DB là địa chỉ chết `127.0.0.1:9`, stderr không có dấu vết kết nối). Ba chốt (`REDIS_DB`, tên DB, `NODE_ENV`) lúc viết test chưa exit 2 trước I/O (exit 1 hay đã chạm Redis/DB), đã sửa probe. Mỗi chốt đã thử vô hiệu trên bản chép và test đỏ.
- `scripts/capture-golden.sh` thiếu `CHI_MUC` ⇒ exit 2, trừ khi có cờ rõ ràng `CHUP_TOAN_BO=1` — **ĐÃ CÓ**: `TestCaptureGolden_ChiMuc` (`test/integration/capture_golden_chi_muc_test.go`: thiếu hay rỗng ⇒ exit 2 và Nest giả không nhận request; `CHUP_TOAN_BO=1` và `CHI_MUC=<tiền tố>` chạy như cũ). Các test capture-golden khác đặt `CHUP_TOAN_BO=1` mặc định ở `lenhCapture`.

**Cổng chạy local, ghi đủ** — mọi bước chạy trên **đầu master**, output dán vào PR:

1. **Secret khớp Nest** (QĐ1): `JWT_SECRET`, `JWT_REFRESH_SECRET` của `.env` Go và `backend/.env` của Nest (đọc kiểu dotenv, bỏ `\r` cuối dòng: file Nest dùng CRLF) trùng nhau. Chỉ in tên, độ dài, `khop`/`lech`; dán vào PR **độ dài và khớp/lệch**, không dán `sha256[:8]` của secret dev. Lệch thì dừng.
2. **authdiff** (V3, spec §10.4; Node 24.15 + `dist` Nest, Redis DB 15, database test; không chạm dev): `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND RUN_AUTHDIFF=1 go test -count=1 -timeout 30m ./cmd/api/ -v -run '^TestAuthdiff_2a$'`. Đạt khi route cắt có ≥ 100 cặp, mọi biến thể ≥ 5 cặp, cột Diff toàn 0, không dòng "SAI KỲ VỌNG". Lượt của lát 2a: refresh 19 biến thể × 7 = **133 cặp**, logout 16 × 7 = **112 cặp**, 0 diff. Dán nguyên bảng Markdown.
3. **Probe offline** (Node 24.15 + `dist` Nest, Redis DB 15, database test; không chạm dev): `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND -u RUN_AUTHDIFF go test ./test/integration -count=1 -v -run 'TestProbeAuthOffline_(KiemXanh|ChupTaiTaoGolden|DuaTaiTaoOracle)$'`. Đạt khi CẢ BA có `--- PASS` (dist thiếu module auth ⇒ `--- SKIP` báo to: không đạt).
4. **Ma trận X** (V4, spec §10.5; NestJS sống ở `:8100`, `.env` dev): `.env` phải có `RUN_CROSS_BACKEND=1` — vắng thì test Skip mà `go test` vẫn in `ok`. `set -a && . ./.env && set +a && go test ./cmd/api -run 'TestAuthXuyenBackend/X(1|3|4|6|7)$' -count=3 -v`. Đạt khi ba lượt liên tiếp đều `PASS` VÀ output có `--- PASS: TestAuthXuyenBackend/X<n>` cho TỪNG X1, X3, X4, X6, X7 ở mỗi lượt (15 dòng); không đếm theo `ok` (X2, X5, X8 cần login ở Go, chạy từ lát 2b). Tài khoản `user_049981…049985` (mỗi X một), XFF `10.120.9.<n>`; test tự dọn phiên và kiểm `ZCARD user_sessions:<uid> = 0`. Tác dụng phụ trên dev: phiên sống vài giây, blocklist ≤ 900 s, dòng `platform.audit_logs` của các bước, `perms:USER` bị `DEL` rồi dựng lại (X7).
5. **Golden CI** xanh: golden sống `auth-*` replay trong job `unit` (`TestRouter_KhopGoldenAuthSong_KhongCanHaTang`, không cần hạ tầng); golden offline `auth-off-*` replay trong job `integration` (`TestGoldenAuthOffline_ReplayRouterThat`: database test và Redis DB 15), không phải `unit`.
6. **`kiemphien` sạch** trên dev (chỉ đọc): `set -a && . ./.env && set +a && go run ./test/shadow/kiemphien` ra `SẠCH`, exit 0.

**PR cắt** đổi đúng một dòng `routes.yaml` (rule đứng trước `*`):

```yaml
- match: "POST /api/v1/auth/refresh"
  mode: go
```

và thêm đúng một dòng vào bảng dưới: Mode `nest → go`; cột `match` ghi số cặp authdiff của route (lát 2a: refresh 133, logout 112); cột `diff` ghi số diff của authdiff (0); `diff_volatile`, `skip`, `go_error` ghi `—`; "Ghi chú" ghi HEAD đã chạy, `X1,X3,X4,X6,X7 ×3`, số golden CI và kết quả `kiemphien`. Merge xong: `kill -HUP <pid shadowproxy>`. OPTIONS của path vẫn đi Nest (ID-004); GET/HEAD của path đi Nest (404 ở cả hai).

**Smoke chạm Go api thật** (ghi vào dòng bảng hay PR):

- Trước HUP: `POST :8180/api/v1/auth/refresh` không cookie ⇒ 401 `Không có refresh token` (Go api đang chạy đúng bản có route).
- Sau HUP: cùng request gửi qua proxy `:8000` ⇒ response **không** có `ETag` (ID-001: Go không phát ETag, Nest thì có) — proxy đã chuyển route sang Go.
- Một vòng login@Nest rồi refresh qua proxy `:8000` bằng một tài khoản dự trữ `user_04999x` (ghi số cụ thể, ví dụ `user_049991`; không bao giờ dùng tài khoản SMOKE): refresh 201 có đủ hai dòng `Set-Cookie` (`refreshToken` rồi `XSRF-TOKEN`), rồi logout để dọn phiên.

**Quan sát sau cắt.** Trên môi trường có người dùng thật (deploy): quan sát 24 giờ như dưới. Trên dev (không có người dùng, chủ dự án chốt 2026-10-06): thay 24 giờ chờ bằng một **phiên tải chủ động** ngay sau smoke — 20 tài khoản `user_049901…049920` (dải trafficgen), mỗi tài khoản một XFF riêng, chạy đồng thời: login@Nest rồi refresh tuần tự nhiều lần qua `:8000` rồi logout; đạt khi 0 lỗi 5xx, mọi refresh 201 không `ETag`, counter `http_requests_total` của Go (`/api/v1/metrics`, `mirror="false"`) tăng đúng số request, audit `user.token.refreshed` đúng số lần và `ip_address` là XFF, `ZCARD user_sessions:<uid>` = 0 sau logout, `kiemphien` SẠCH. Các tín hiệu cần theo dõi khi có traffic thật:

- Log Go `auth.phat_phien` (`sid`, `userId`, `correlationId`) cho mọi lần Go phát phiên: đó là danh sách sid Go đã ghi.
- `go run ./test/shadow/kiemphien` ngay sau cắt, vài lần trong 24 giờ và trước PR cắt kế. Exit 1 thì đọc từng dòng `VI PHẠM <key>: <lý do>` (công cụ không in giá trị): sid có trong log `auth.phat_phien` ⇒ Go ghi hỏng ⇒ rollback.
- Audit theo `correlation_id` (SELECT trong giao dịch `READ ONLY` có `SET LOCAL statement_timeout`): `user.token.refreshed`, `user.refresh_token.reuse_detected`, `user.logout` có `ip_address` là XFF của client, không phải IP của proxy.
- Tín hiệu 5xx và 401 của `POST /auth/refresh`: log Go `auth.*` (cảnh báo, lỗi kèm `correlationId`) và metric `http_requests_total{route="/api/v1/auth/refresh",status_code}` của Go, khi Prometheus đã scrape Go api; nhãn `status_code` trùng Nest nên cảnh báo `HighErrorRate` có sẵn đếm được cả route Go, so với baseline Nest cùng khung giờ trước cắt. **Ngưỡng rollback:** bất kỳ 5xx nào không giải thích được; hay 401 `Phiên đăng nhập đã bị thu hồi` / `Refresh token không hợp lệ` tăng bất thường so với baseline Nest ⇒ rollback ngay, điều tra sau.

**PR cắt logout:** cùng quy trình sau khi refresh chạy ổn (deploy: 24 giờ quan sát; dev: phiên tải chủ động đạt; `kiemphien` sạch). Smoke logout: trước HUP `POST :8180/api/v1/auth/logout` không token ⇒ 401 `Token không tồn tại` (trùng Nest); sau HUP qua `:8000` ⇒ không `ETag`; login@Nest → refresh@Go → logout@Go 201, rồi access token cũ gọi một route GET có guard (vd. `GET /api/v1/notifications/unread-count`, Nest) ⇒ 401.

**Rollback:** revert đúng dòng `routes.yaml` + `kill -HUP`, thêm dòng `go → nest` kèm lý do. State **không** hoàn tác: phiên Go tạo sống 7 ngày, blocklist ≤ 15 phút, audit vĩnh viễn, cookie trình duyệt 7 ngày. State tương thích byte (spec SP2 §4) nên Nest đọc tiếp được. Thuộc tính cookie sai (`Path`, `SameSite`) sẽ để lại cookie trùng tên 7 ngày, nên golden khoá thuộc tính đúng y trước khi cắt. Nếu Go từng ghi state hỏng: lấy sid từ log `auth.phat_phien` và thu hồi bằng `go run ./test/shadow/kiemphien -thu-hoi <sid,…> -uid <uid> -xac-nhan-db <REDIS_DB>` (đúng chuỗi lệnh `revokeSession`: `DEL session refresh_token`, `ZREM`, `SET blocklist 1 EX 900`). Mỗi lệnh nhận đúng **một** `-uid`: gom sid theo `userId` của log rồi chạy một lệnh cho mỗi uid. Đối chiếu uid ↔ sid bằng audit, chỉ đọc: `BEGIN READ ONLY; SET LOCAL statement_timeout = '5s'; SELECT user_id, new_value->>'sid' AS sid, action, created_at FROM platform.audit_logs WHERE new_value->>'sid' IN ('<sid1>', '<sid2>') ORDER BY created_at; ROLLBACK;`. Lệnh này **ghi Redis dev**: chỉ chạy khi chủ dự án duyệt lúc sự cố (spec SP2 §0 luật dừng 2). Người dùng bị thu hồi phải đăng nhập lại.

### Lát 2b: login rồi register

Spec SP2 §12.6 (thứ tự cắt, quan sát, rollback), §12.8 mục 2, §10.6 (cổng QĐ7, A7). Cắt `POST /api/v1/auth/login` trước (sau khi PR lát 2b merge), `POST /api/v1/auth/register` sau khi login chạy ổn. Mọi mục của lát 2a ở trên vẫn áp (tiền đề, secret, smoke chạm Go api thật, tín hiệu theo dõi, `kiemphien -thu-hoi`); dưới đây là phần thêm hay khác.

**Tiền đề thêm:**

- `backend/dist` đúng tiến trình `:8100` như 2a: probe offline và authdiff của 2b nạp `AuthController`, `AuthService` (login, register) của dist đó; Node `v24.15.0`.
- `.env` có `SEED_USER_PASSWORD` (tài khoản X `user_049971…049989`, smoke `user_04999x`, phiên tải `user_049901…049920`).
- Go api `:8180` chạy lại từ master (bản có route login, register): `run()` sinh hash dummy bcrypt cost 12 trước khi dựng router, lỗi thì không boot. Chủ dự án khởi động lại tiến trình sau khi PR lát 2b merge. Refresh và logout đang ở mode `go`, nên lúc khởi động lại hai route đó gián đoạn ngắn: làm lúc dev vắng, rồi chạy lại smoke refresh của 2a.
- **Cấu hình login, register khớp Nest** (CHỈ ĐỌC; không phải bí mật nên in tên và giá trị): `BCRYPT_ROUNDS`, `THROTTLER_LOGIN_RATE`, `THROTTLER_LOGIN_CAP` của `.env` Go và `backend/.env` Nest phải có giá trị hiệu lực bằng nhau. Vắng ở bên nào thì bên đó dùng mặc định chung 12, 0.083, 5 (Joi của Nest `env.validation.ts`, `config.Load` của Go). Lệch thì dừng. Lệnh (in `<TÊN>: go=<giá trị|vắng> nest=<giá trị|vắng>`):

  ```bash
  for k in BCRYPT_ROUNDS THROTTLER_LOGIN_RATE THROTTLER_LOGIN_CAP; do g=$(sed -n "s/^${k}=//p" .env | tr -d '\r"' | tail -1); n=$(sed -n "s/^${k}=//p" /home/ddevtk/code/flash-sale/backend/.env | tr -d '\r"' | tail -1); echo "$k: go=${g:-vắng} nest=${n:-vắng}"; done
  ```

**Cổng QĐ7** — mọi bước chạy trên **đầu master**, output dán vào PR cắt:

1. **Secret khớp Nest** như bước 1 của 2a.
2. **authdiff** (Node 24.15 + `dist` Nest, Redis DB 15, database test; không chạm dev): `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND RUN_AUTHDIFF=1 go test -count=1 -timeout 60m ./cmd/api/ -v -run '^TestAuthdiff_2[ab]$'`. Đạt khi `TestAuthdiff_2b` có login 21 biến thể × 7 = **147 cặp**, register 16 × 7 = **112 cặp**, mọi biến thể ≥ 5 cặp, cột Diff toàn 0, không dòng "SAI KỲ VỌNG"; và `TestAuthdiff_2a` (hồi quy, phía G toàn Go kể cả bước login dựng phiên) refresh 133, logout 112 cặp, 0 diff. Dán hai bảng Markdown.
3. **Probe offline** (Node 24.15 + `dist` Nest, Redis DB 15, database test): `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND -u RUN_AUTHDIFF go test ./test/integration -count=1 -timeout 30m -v -run 'TestProbeAuthOffline_(KiemXanh|ChupTaiTaoGolden|DuaTaiTaoOracle|DuaDangKyTaiTaoOracle|HanTxTaiTaoOracle)$'`. Đạt khi CẢ NĂM có `--- PASS` (`--- SKIP` báo to: không đạt). Hai oracle mới của 2b: đua P2002 của register (NB-044) và thời hạn transaction (NB-045, NB-056).
4. **Ma trận X** (NestJS sống `:8100`, `.env` dev): `set -a && . ./.env && set +a && RUN_CROSS_BACKEND=1 go test ./cmd/api -run 'TestAuthXuyenBackend/X[1-8]$' -count=3 -v`. Đạt khi output có đúng **24 dòng** `--- PASS: TestAuthXuyenBackend/X<n>` (X1…X8, mỗi mã ba lượt) và không `FAIL`; không đếm theo `ok`. Tài khoản: X1 `user_049981`, X2 `user_049986`, X3 `user_049982`, X4 `user_049983` (thêm `user_049989` cho login ở Go), X5 `user_049987`, `user_049988`, X6 `user_049984`, X7 `user_049985`, X8 xoay vòng `user_049971…049980`; XFF `10.120.9.<n>`, mỗi request login (Nest hay Go, đúng hay sai mật khẩu) một XFF mới. **Giới hạn của X8:** mỗi lượt X8 khoá một tài khoản của `user_049971…049980` trong 15 phút (khoá để nguyên, không ghi Redis dev tay), nên chạy tối đa ba cổng `-count=3` mỗi 15 phút; hết tài khoản rảnh thì X8 Fatal kèm giờ rảnh sớm nhất — chờ tới giờ đó rồi chạy lại. Trước MỖI lượt `-count=3`, kiểm CHỈ ĐỌC còn ≥ 3 tài khoản X8 rảnh (`EXISTS login_attempts:email:<email>` = 0 trên `REDIS_DB` của dev; lệnh in từng key kèm 0/1 rồi `rảnh: N`, exit 1 khi N < 3 — khi đó chờ, không chạy):

   ```bash
   set -a && . ./.env && set +a && export REDISCLI_AUTH="$REDIS_PASSWORD" && for i in $(seq 71 80); do k="login_attempts:email:user_0499${i}@flashsale.com"; printf '%s %s\n' "$k" "$(docker exec ${REDIS_PASSWORD:+-e REDISCLI_AUTH} flashsale_redis redis-cli --no-auth-warning -n "${REDIS_DB:-0}" EXISTS "$k")"; done | awk '{print} $2=="0"{r++} END{print "rảnh:", r+0; exit (r+0 < 3)}'
   ```

   Tác dụng phụ trên dev, ngoài phần của 2a: `login_attempts:email` của tài khoản X8 (≤ 900 s), `login_attempts:ip` của năm XFF lượt sai (≤ 3600 s), `tb:login:*` (≤ 120,5 s), audit `user.login.*` do Go ghi, `DEL perms:USER` bốn lần mỗi lượt (X7). Không register nào trên dev.
5. **Golden CI** xanh: golden sống `auth-login-*`, `auth-register-*`, `validation-*` (job `unit`: `TestRouter_KhopGoldenAuthSong_KhongCanHaTang` cho mục không cần hạ tầng; job `integration`: `TestGoldenFixture_ReplayRouterThat` trên Redis DB 15 và database test nạp `rbac.sql` + `auth-seed.sql`); 43 golden offline `auth-off-login-*`, `auth-off-register-*`, `auth-off-prod-login-ok`, `auth-off-prod-register-ok` (job `integration`: `TestGoldenAuthOffline_ReplayRouterThat`).
6. **`kiemphien` sạch** trên dev (chỉ đọc): `set -a && . ./.env && set +a && go run ./test/shadow/kiemphien` ra `SẠCH`, exit 0. Từ lát 2b công cụ kiểm thêm `login_attempts:email:*` và `login_attempts:ip:*`: giá trị là số nguyên ≥ 1 đúng dạng `INCR` ghi, có TTL (≤ 900 s với email, ≤ 3600 s với ip); key không TTL (NB-042) là vi phạm.

**PR cắt login** đổi đúng một dòng `routes.yaml` (rule đứng trước `*`):

```yaml
- match: "POST /api/v1/auth/login"
  mode: go
```

và thêm đúng một dòng vào bảng dưới: Mode `nest → go`; cột `match` ghi số cặp authdiff của login (**147**); `diff` 0; `diff_volatile`, `skip`, `go_error` ghi `—`; "Ghi chú" ghi HEAD đã chạy, `X1–X8 ×3`, số golden CI và kết quả `kiemphien`. Merge xong: `kill -HUP <pid shadowproxy>`. OPTIONS của path vẫn đi Nest (ID-004); GET, HEAD, `PATCH`, `DELETE` của path đi Nest và ra 404 ở cả hai.

**Smoke login** (ghi vào dòng bảng hay PR):

- Trước HUP: `POST :8180/api/v1/auth/login` thân `{}` ⇒ 400 `Email không được để trống` kèm `X-RateLimit-Limit: 5`.
- Sau HUP: cùng request qua `:8000` ⇒ không `ETag` (ID-001).
- Một vòng login ở Go qua `:8000` bằng `user_049991` (dự trữ; không bao giờ dùng tài khoản SMOKE) ⇒ 201, hai `Set-Cookie` (`refreshToken` rồi `XSRF-TOKEN`), 22 quyền; rồi refresh và logout qua `:8000`.

**Phiên tải chủ động sau cắt login** (dev, thay 24 giờ như 2a): 20 tài khoản `user_049901…049920`, mỗi tài khoản một XFF riêng, chạy đồng thời, ≤ 5 login mỗi 60 s mỗi IP (RateLimit 5/60 s đếm cả 400, 401). Mỗi tài khoản: một login sai mật khẩu, login đúng (xoá bộ đếm), refresh vài lần, logout. Cộng 10 login email không tồn tại `sp2-khong-co-<n>@flashsale.test`, MỖI login một XFF mới, ngoài 20 XFF của tài khoản (RateLimit, `tb:login` và `login_attempts:ip` đếm theo IP: dùng lại XFF của tài khoản thì đẩy bộ đếm IP của tài khoản đó). Đường dummy cost 12; để lại `login_attempts:email` ≤ 15 phút, `login_attempts:ip:<XFF>` ≤ 1 giờ (3600 s) và audit `user_not_found`, đều qua API. (Login sai của 20 tài khoản thì login đúng ngay sau xoá cả bộ đếm email lẫn IP.) Script phiên tải nằm ngoài repo; đường dẫn và nội dung (không bí mật) dán vào PR cắt.

- Đạt khi: 0 lỗi 5xx; mọi response login không `ETag`; counter `http_requests_total` của Go khớp số request; audit `user.login.success` = số login đúng, `user.login.failed` = số login sai, `ip_address` là XFF; `login_attempts:email` của 20 tài khoản vắng sau login đúng; `ZCARD user_sessions:<uid>` = 0 sau logout; `kiemphien` SẠCH.
- Ghi p50/p95 của login (bcrypt cost 10 của user seed, cost 12 của dummy) và CPU của Go api: Go không giới hạn số phép băm song song như threadpool 4 luồng của Node (spec SP2 §14).
- Tín hiệu theo dõi thêm (cùng cách của 2a): log `auth.phat_phien` của login và register; audit `user.login.*`, `user.registered` theo `correlation_id`; metric `http_requests_total` của hai route. **Ngưỡng rollback:** bất kỳ 5xx nào không giải thích được; hay 401 `Email hoặc mật khẩu không chính xác`, `Tài khoản bị tạm khóa…`, `IP bị tạm khóa…` tăng bất thường so với baseline Nest ⇒ rollback ngay, điều tra sau.

**PR cắt register** sau khi login chạy ổn (phiên tải đạt, `kiemphien` SẠCH): cùng cổng QĐ7 (`TestAuthdiff_2b` register 112 cặp; X1–X8 ×3 chạy lại làm hồi quy), một dòng `routes.yaml`:

```yaml
- match: "POST /api/v1/auth/register"
  mode: go
```

và một dòng bảng với `match` **112**.

- **Chốt chỉ đọc trước request register đầu tiên có thân qua DTO** (smoke sau HUP, mỗi đợt của phiên tải register): `user_049900@flashsale.com` phải có đúng một dòng chưa anonymize trên DB dev — cùng câu với `kiem_user_409` của `scripts/capture-golden.sh`, giao dịch `READ ONLY` có `SET LOCAL statement_timeout`:

  ```bash
  docker exec -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -v ON_ERROR_STOP=1 -U root -d flashsale -c 'BEGIN READ ONLY' -c "SET LOCAL statement_timeout = '5s'" -c "SELECT count(*), count(*) FILTER (WHERE password = '__anonymized__' OR deleted <> 0) FROM iam.users WHERE email = 'user_049900@flashsale.com'" -c 'COMMIT'
  ```

  Đạt khi in đúng `1|0`. Khác (`0|0`: user vắng, hay đã anonymize — anonymize đổi cả email; `1|1`: đã anonymize hay xoá mềm; lỗi) ⇒ DỪNG, không gửi request register nào: 409 không còn ra, register qua DTO sẽ TẠO user, phiên và audit trên dev. Báo chủ dự án. Phiên tải dùng email seed khác cho đường 409 thì chạy cùng lệnh cho từng email đó.
- Smoke: trước HUP `POST :8180/api/v1/auth/register` thân `{}` ⇒ 400 `Email không được để trống` (không `X-RateLimit-*`: register không có TokenBucket); sau HUP register qua `:8000` bằng `user_049900@flashsale.com` (mật khẩu giả hợp lệ, có `name`) ⇒ 409 `Email đã tồn tại`, không `ETag`, không ghi DB (409 xét trước bcrypt rồi `ROLLBACK`).
- **Phiên tải sau cắt register KHÔNG tạo user trên DB dev** (chủ dự án chốt 2026-10-06, spec SP2 §12.8 mục 2; giữ QĐ2/A32): chỉ chạy đường không ghi DB — 400 (DTO), 409 (email seed có sẵn, vd. `user_049900@flashsale.com`), 429 (lượt 11 trong 60 s cùng IP) — cộng login, refresh, logout như phiên tải login. Không request register nào mang email mới. Đường 201 đã có bằng chứng ở golden offline V2, authdiff V3 (Nest thật chạy offline trên database test) và bcrypt chéo; register 201 thật đầu tiên trên Go là lần người dùng thật đăng ký. Đạt khi: 0 lỗi 5xx; không `ETag`; số dòng `iam.users` và số dòng audit `user.registered` không đổi (đếm trong giao dịch `READ ONLY` có `SET LOCAL statement_timeout`, trước và sau phiên); `kiemphien` SẠCH.

**Rollback** (như 2a: revert đúng dòng `routes.yaml` + `kill -HUP`, thêm dòng `go → nest` kèm lý do). State **không** hoàn tác, thêm cho 2b:

- phiên Go tạo sống 7 ngày; blocklist ≤ 15 phút; `login_attempts:*` ≤ 1 giờ; `tb:login:*` ≤ 2 phút; audit vĩnh viễn; cookie trình duyệt 7 ngày;
- **user do Go đăng ký ở lại `iam.users`**: `password` tiền tố `$2b$`, cost `BCRYPT_ROUNDS`, `created_at` = `updated_at` cắt ms. Nest đăng nhập được user đó (bcrypt chéo Go → Node đã khoá, spec SP2 §12.5.1);
- phiên mồ côi của register `COMMIT` lỗi (NB-045): sid có trong log `auth.phat_phien` (Go log ngay sau `PhatHanh`, trước `COMMIT`); thu hồi bằng `kiemphien -thu-hoi` như 2a, chỉ khi chủ dự án duyệt (ghi Redis dev, spec SP2 §0 luật dừng 2);
- Go từng ghi dòng `iam.users` hỏng thì sửa cần ghi DB dev ⇒ dừng hỏi chủ dự án. Golden khoá đúng dạng cột trước khi cắt (`dbSau` của golden offline register, `TestAuthRegister_RouterThat_DuLieuDBVaMask`, `TestStore_TaoUser_CotVaMoc`).

### Lát 2c: anonymize

Spec SP2 §13.5 (thứ tự cắt, quan sát, rollback), §13.7 điểm 1 (kiểm sau cắt chỉ đi đường không ghi DB, không request ADMIN), §10.6 (cổng QĐ7, A7). Cắt `POST /api/v1/auth/{userId}/anonymize` sau khi PR lát 2c merge. Đây là route cuối của SP2: SP2 xong khi 5 route ở mode `go` (spec SP2 §1.3). Mọi mục của lát 2a, 2b ở trên vẫn áp (luật an toàn hạ tầng, secret, smoke chạm Go api thật, tín hiệu theo dõi); dưới đây là phần thêm hay khác.

**Anonymize không bao giờ chạy thành công trên DB dev** (QĐ2, A32; chủ dự án chốt 2026-10-12, spec SP2 §13.7 điểm 1). Đường 201, 404, 500 chỉ có bằng chứng ở golden offline V2 và authdiff V3, nơi Nest thật chạy offline trên database test `schema_selftest_<12 hex>`. Smoke và phiên tải chỉ đi đường không ghi DB: 401, 403 CSRF, 403 Policies của USER tới uuid không tồn tại, sau chốt chỉ đọc. **Không có request ADMIN nào** tới dev, kể cả khi thử lệnh. Không ký token bằng secret dev: mọi token đến từ login thật của tài khoản USER đã qua chốt chỉ đọc. Script smoke và phiên tải nằm ngoài repo; đường dẫn và nội dung (không bí mật) dán vào PR cắt. Script dừng ngay khi gặp status của request anonymize khác 401, 403 (ngưỡng rollback dưới).

**Tiền đề thêm:**

- `backend/dist` đúng tiến trình `:8100` như 2a, 2b (lúc soạn: HEAD repo Nest `e250ac0`, `dist/main.js` build `2026-10-03 11:25:02`; Node `v24.15.0`). Probe offline, authdiff và oracle của 2c nạp `AuthController`, `UserAnonymizationService`, `AuthzService`, `PoliciesGuard` của `dist` đó. Nest build lại ⇒ chụp lại bảng route↔guard (`node scripts/probe/p-route-guard.cjs --ra test/contract/testdata`, khoá bằng `TestProbeRouteGuard_TaiTaoJSON`) và golden sống anonymize. Golden sống anonymize chỉ chụp bằng `CHI_MUC=auth-anonymize- scripts/capture-golden.sh` (không bao giờ `CHI_MUC=auth-`). Ba lớp chốt của script giữ mọi mục dừng ở guard: lớp 1 `TestYeuCauGoldenSong_Anonymize` (trước mọi request mạng), lớp 2 `kiem_anon_song` (chỉ đọc: uuid đích 0 dòng, `user_049900` đúng một dòng USER chưa anonymize), hậu kiểm chỉ nhận 401, 403.
- `.env` có `SEED_USER_PASSWORD` (smoke `user_049991`, phiên tải `user_049901…049920`, ma trận X).
- Target Prometheus `flash-sale-api-go` còn UP.
- Go api `:8180` chạy lại từ master (bản có route anonymize). Refresh, logout, login, register đang ở mode `go`, nên lúc khởi động lại bốn route đó gián đoạn ngắn: làm lúc dev vắng, rồi chạy lại smoke của bốn route (2a, 2b).

**Cổng QĐ7** — mọi bước chạy trên **đầu master**, cwd là gốc repo (checkout chính `/home/ddevtk/code/flash-sale-golang`; các lệnh dùng đường dẫn tương đối `./.env`, `./cmd/api`, `./test/…`), output dán vào PR cắt:

1. **Secret khớp Nest** như bước 1 của 2a.
2. **authdiff** (Node 24.15 + `dist` Nest, Redis DB 15, database test; không chạm dev): `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND RUN_AUTHDIFF=1 go test -count=1 -timeout 90m ./cmd/api/ -v -run '^TestAuthdiff_2[abc]$'`. Đạt khi `TestAuthdiff_2c` có anonymize 29 biến thể × 7 = **203 cặp** (16 biến thể ghi DB, mỗi cặp một nạn nhân `sp2-anon-NNN`; 13 biến thể không ghi), mọi biến thể ≥ 5 cặp, cột Diff toàn 0, không dòng "SAI KỲ VỌNG"; hồi quy `TestAuthdiff_2a` (refresh 133, logout 112 cặp) và `TestAuthdiff_2b` (login 147, register 112 cặp), phía G toàn Go: 0 diff. Dán ba bảng Markdown.
3. **Probe offline** (Node 24.15 + `dist` Nest, Redis DB 15, database test; không chạm dev): `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND -u RUN_AUTHDIFF go test ./test/integration -count=1 -timeout 30m -v -run 'TestProbeAuthOffline_(KiemXanh|ChupTaiTaoGolden|DuaTaiTaoOracle|DuaDangKyTaiTaoOracle|HanTxTaiTaoOracle|VetPoliciesTaiTaoOracle)$|TestProbePermissions_TaiTaoSnapshot$|TestProbeRouteGuard_TaiTaoJSON$|TestProbeAnonymizeLyDo_TaiTaoCorpus$'`. Đạt khi CẢ CHÍN có `--- PASS` (`--- SKIP` báo to: không đạt). Bốn test mới của 2c tái tạo oracle vết `CoQuyen` (`coquyen-nest.jsonl`), snapshot permission, bảng route↔guard và corpus `reason`. Ca treo NB-058 của corpus chỉ chạy trong tiến trình con có hạn giờ của probe, không bao giờ tới Nest sống.
4. **Ma trận X** (NestJS sống `:8100`, `.env` dev). Không có mã X mới cho anonymize (spec SP2 §13.4.5); harness chặn mọi path `…/{userId}/anonymize` bằng `kiemPathKhongAnonymize` trước khi gửi. Trước MỖI lượt `-count=3`, kiểm CHỈ ĐỌC còn ≥ 3 tài khoản X8 rảnh (`EXISTS login_attempts:email:<email>` của `user_049971…049980`). Lệnh dưới thay dòng `redis-cli … -n` của 2b: dừng khi `redis-cli` báo `AUTH failed`/`NOAUTH` (bẫy của 7.4: AUTH lỗi thì `-n` bị bỏ qua, lệnh tới DB 0); không gửi `-n` (`REDIS_DB` khác 0 ⇒ DỪNG, vì `SELECT` khác 15 bị cấm). Lệnh in từng key kèm 0/1 rồi `rảnh: N`, exit 1 khi N < 3 — khi đó chờ, không chạy:

```bash
python3 - <<'EOF'
import os, re, subprocess
env = {}
for d in open('/home/ddevtk/code/flash-sale-golang/.env', encoding='utf-8'):
    m = re.match(r'^([A-Z_][A-Z0-9_]*)=(.*)$', d.rstrip('\r\n'))
    if m: env[m[1]] = m[2].strip().strip('"\'')
pw = env.get('REDIS_PASSWORD', '')
if env.get('REDIS_DB', '0') not in ('', '0'):
    raise SystemExit('REDIS_DB khác 0: khối này chỉ đọc DB mặc định, không gửi SELECT — DỪNG')
def r(*a):
    lenh = ['docker', 'exec'] + (['-e', 'REDISCLI_AUTH'] if pw else []) + ['flashsale_redis', 'redis-cli', '--no-auth-warning'] + list(a)
    kq = subprocess.run(lenh, capture_output=True, text=True, env={**os.environ, 'REDISCLI_AUTH': pw}, timeout=30)
    t = kq.stdout + kq.stderr
    if kq.returncode or 'AUTH failed' in t or 'NOAUTH' in t:
        raise SystemExit('redis-cli lỗi AUTH/docker: số không đáng tin, DỪNG')
    return kq.stdout.strip()
ranh = 0
for i in range(49971, 49981):
    k = f'login_attempts:email:user_{i:06d}@flashsale.com'
    n = r('EXISTS', k)
    print(k, n)
    ranh += n == '0'
print('rảnh:', ranh)
raise SystemExit(0 if ranh >= 3 else 1)
EOF
```

   Rồi đúng MỘT lượt chính thức. Mỗi lượt X8 khoá một tài khoản của `user_049971…049980` trong 15 phút (khoá để nguyên, không ghi Redis dev tay). Đỏ thì sửa rồi chạy lại khi còn ≥ 3 tài khoản rảnh; ghi cả hai lượt. Đạt khi output có đúng **24 dòng** `--- PASS: TestAuthXuyenBackend/X<n>` (X1…X8, mỗi mã ba lượt; dòng cuối của lệnh đếm sẵn) và không `FAIL`; không đếm theo `ok`. Tài khoản, XFF `10.120.9.<n>` và tác dụng phụ như 2b; không request anonymize, không request ADMIN.

```bash
# (CẦN NESTJS :8100) (DB DEV CHỈ ĐỌC) Hồi quy X1–X8 ba lượt liên tiếp (hợp đồng 2c §2 Task 11, spec SP2
# §13.4.5): đạt khi có đúng 24 dòng "--- PASS: TestAuthXuyenBackend/X<n>". Thời gian chạy bỏ bằng sed; dòng
# cuối đếm dòng PASS của subtest. Một lượt chính thức: X8 khoá một tài khoản 049971…049980 15 phút mỗi lượt.
set -o pipefail
cd /home/ddevtk/code/flash-sale-golang   # cwd = gốc repo (./cmd/api tương đối)
set -a && . /home/ddevtk/code/flash-sale-golang/.env && set +a
RUN_CROSS_BACKEND=1 go test ./cmd/api -run 'TestAuthXuyenBackend/X[1-8]$' -count=3 -v 2>&1 \
  | sed -E 's/ \([0-9.]+s\)$//; s/^((ok|FAIL)[ \t]+[^ \t]+)\t[0-9.]+s$/\1/' \
  | awk '{ print } /^    --- PASS: TestAuthXuyenBackend\/X[1-8]$/ { n++ } END { print "dòng --- PASS: TestAuthXuyenBackend/X<n>: " n+0 }'
```

5. **Golden CI** xanh: 7 golden sống `auth-anonymize-*` (job `unit`: `TestRouter_KhopGoldenAuthSong_KhongCanHaTang`, 403 Policies qua `checkerGia`; job `integration`: `TestGoldenFixture_ReplayRouterThat`, `rbac` thật trên Redis DB 15 và database test); 59 golden offline `auth-off-anonymize-*` (job `integration`: `TestGoldenAuthOffline_ReplayRouterThat`; POST không thân gửi `Content-Length: 0`); `TestHopDongRouteGuard_KhopNest` (job `unit`: route anonymize có `JwtAuthGuard` cục bộ và đúng permission `user:anonymize` như `dist` Nest).
6. **`kiemphien` sạch** trên dev (chỉ đọc) ra `SẠCH`, exit 0. Từ lát 2c công cụ kiểm thêm `blocklist:sid:*`: kiểu string, giá trị đúng chữ `1` (logout, thu hồi, đuổi phiên) hay `anonymized` (anonymize), có TTL ≤ 900 s. Lệnh:

```bash
# (DB DEV CHỈ ĐỌC) kiemphien mặc định chỉ đọc Redis dev theo .env (REDIS_DB của Nest): SCAN, TYPE, GET, PTTL,
# ZRANGE; thêm blocklist:sid:* từ Task 11. Không in giá trị key.
# cwd = gốc repo (./test/shadow/kiemphien tương đối): subshell cd vào checkout chính.
(cd /home/ddevtk/code/flash-sale-golang && set -a && . /home/ddevtk/code/flash-sale-golang/.env && set +a && go run ./test/shadow/kiemphien)
```

**Trình tự cắt** (đánh số theo thứ tự chạy; bước sau chỉ chạy khi bước trước đạt; cwd gốc repo như cổng):

1. **Cổng QĐ7** ở trên đạt đủ sáu bước; output dán vào PR cắt.
2. **Chốt chỉ đọc trước smoke** (giao dịch `READ ONLY` có `SET LOCAL statement_timeout`, mẫu `kiem_user_409`): uuid đích `5b2c0000-0000-7000-8000-00000000dead` có 0 dòng trong `iam.users` dev; tài khoản smoke `user_049991@flashsale.com` (dự trữ; không bao giờ dùng tài khoản SMOKE) có đúng một dòng `role = 'USER'`, chưa anonymize:

```bash
docker exec -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -v ON_ERROR_STOP=1 -U root -d flashsale -c 'BEGIN READ ONLY' -c "SET LOCAL statement_timeout = '5s'" -c "SELECT count(*) FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-00000000dead'::uuid" -c "SELECT count(*), count(*) FILTER (WHERE role::text = 'USER' AND password <> '__anonymized__' AND deleted = 0) FROM iam.users WHERE email = 'user_049991@flashsale.com'" -c 'COMMIT'
```

   Đạt khi in đúng `0` rồi `1|1`. Khác (uuid đích có dòng; tài khoản vắng, không phải USER, đã anonymize hay xoá mềm; lỗi) ⇒ DỪNG, không gửi request nào; báo chủ dự án.

3. **Smoke trước HUP** (ghi vào dòng bảng hay PR; mỗi request smoke một XFF `10.128.0.<n>`): `POST :8180/api/v1/auth/5b2c0000-0000-7000-8000-00000000dead/anonymize` không token, thân `{}` ⇒ 401 `Token không tồn tại` (Go api đang chạy đúng bản có route).
4. **Merge PR cắt anonymize.** PR đổi đúng một dòng `routes.yaml` (rule đứng trước `*`):

```yaml
- match: "POST /api/v1/auth/{userId}/anonymize"
  mode: go
```

   và thêm đúng một dòng vào bảng dưới: Mode `nest → go`; cột `match` ghi số cặp authdiff của anonymize (**203**); `diff` 0; `diff_volatile`, `skip`, `go_error` ghi `—`; "Ghi chú" ghi HEAD đã chạy, `X1–X8 ×3`, số golden CI và kết quả `kiemphien`. Proxy so trên path escape; placeholder khớp mọi segment khác rỗng; rule `go` phân biệt hoa thường (ID-003: `/AUTH/…/ANONYMIZE` về Nest). OPTIONS của path vẫn đi Nest (ID-004); GET, HEAD, `PATCH`, `DELETE` đi Nest và ra 404 ở cả hai. Không bao giờ khai `shadow` (A46).

5. **Cập nhật checkout chính và kiểm rule** (proxy nạp `routes.yaml` của checkout chính):

```bash
git -C /home/ddevtk/code/flash-sale-golang pull --ff-only && grep -n 'auth/{userId}/anonymize' /home/ddevtk/code/flash-sale-golang/routes.yaml
```

   Đạt khi pull fast-forward và `grep` in đúng một dòng `match` của rule trên. Khác ⇒ DỪNG, không HUP.

6. **HUP đúng tiến trình proxy** (pid lấy từ socket nghe `:8000`, không đoán):

```bash
P=$(ss -ltnpH 'sport = :8000' | grep -oP 'pid=\K[0-9]+' | head -1); ps -o pid=,args= -p "$P"
```

   Xác nhận `args` là binary shadowproxy (không phải tiến trình `go run` cha, không rỗng); đúng thì trong cùng shell:

```bash
kill -HUP "$P"
```

7. **Log proxy** có dòng `đã nạp lại routes.yaml` ngay sau HUP. Không thấy (hay thấy lỗi nạp) ⇒ DỪNG: proxy vẫn chạy bảng cũ.
8. **Smoke sau HUP** (XFF `10.128.0.<n>`):
- Cùng request bước 3 qua `:8000` ⇒ 401, không `ETag` (ID-001: proxy đã chuyển route sang Go).
- Login ở Go qua `:8000` bằng `user_049991`, rồi anonymize tới uuid đích với Bearer và cặp CSRF do login phát, thân `{}` ⇒ 403 `Permission denied: USER lacks 'user:anonymize'` (thân 84 byte), không `ETag`. Cùng request thiếu cặp CSRF ⇒ 403 `CSRF token invalid or missing`. Rồi logout dọn phiên. Tác dụng phụ: `ZADD rate_limit:<uid>:…`, Go dựng lại `perms:USER` (`MULTI`, ID-029), audit login, logout. Không ghi `iam.users`.
- Không kiểm 404 hay 201 trên dev: cần token ADMIN (chủ dự án chốt 2026-10-12 không làm).

9. **Phiên tải chủ động sau cắt** (dev, thay 24 giờ quan sát; FE không gọi route này, KS2 M3 §5.1, nên không có traffic tự nhiên):

- **Chốt chỉ đọc trước phiên** (cùng mẫu với smoke): uuid đích 0 dòng; 20 tài khoản `user_049901…049920` đều `role = 'USER'`, chưa anonymize. Lệnh in thêm số dòng `iam.users` và số dòng audit `user.anonymized` để so sau phiên. Hai dòng đầu khác `0` và `20|20` ⇒ dừng, không gửi request nào:

```bash
docker exec -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -q -At -v ON_ERROR_STOP=1 -U root -d flashsale -c 'BEGIN READ ONLY' -c "SET LOCAL statement_timeout = '5s'" -c "SELECT count(*) FROM iam.users WHERE id = '5b2c0000-0000-7000-8000-00000000dead'::uuid" -c "SELECT count(*), count(*) FILTER (WHERE role::text = 'USER' AND password <> '__anonymized__' AND deleted = 0) FROM iam.users WHERE email IN (SELECT format('user_%s@flashsale.com', lpad(n::text, 6, '0')) FROM generate_series(49901, 49920) n)" -c "SELECT count(*) FROM iam.users" -c "SELECT count(*) FROM platform.audit_logs WHERE action = 'user.anonymized'" -c 'COMMIT'
```

- 20 tài khoản đó, mỗi tài khoản một XFF `10.128.1.<n>`, chạy đồng thời: login ở Go qua `:8000`; vài anonymize USER tới uuid đích (403 Policies); một lượt thiếu cặp CSRF (403); một lượt không token (401); logout. Số request mỗi tài khoản dưới RateLimit mặc định (`RATE_LIMIT_MAX` 100 trong `RATE_LIMIT_WINDOW_MS` 60 s, đếm theo người dùng và path; hai `.env` không đặt).
- Đạt khi:
  - 0 lỗi 5xx; mọi status của anonymize là 401 hay 403; không `ETag`;
  - counter `http_requests_total` của Go khớp số request;
  - số dòng `iam.users` và số dòng audit `user.anonymized` trên dev không đổi (chạy lại lệnh chốt sau phiên: hai dòng đầu vẫn `0`, `20|20`, hai số sau bằng lúc trước);
  - `ZCARD user_sessions:<uid>` = 0 sau logout;
  - `kiemphien` SẠCH ở bước 10.
- Tín hiệu theo dõi (cùng cách của 2a): log Go `auth.an_danh` phải vắng (không anonymize nào chạy tới service); audit `user.anonymized` tìm theo `(action, entity_id)` vì `correlation_id` NULL; metric `http_requests_total` của route anonymize theo `status_code`.
- **Ngưỡng rollback:** bất kỳ 5xx nào không giải thích được; bất kỳ status của request anonymize khác 401, 403 ở phiên tải (mọi request anonymize là USER hay không token); bất kỳ dòng `user.anonymized` mới trên dev ⇒ rollback ngay, điều tra sau.

10. **`kiemphien`** sau phiên tải (chỉ đọc, lệnh như bước 6 của cổng, cwd gốc repo): `SẠCH`, exit 0, kể cả `blocklist:sid:*`.

**Rollback** (như 2a: revert đúng dòng `routes.yaml` + `kill -HUP`, thêm dòng `go → nest` kèm lý do). State **không** hoàn tác, thêm cho 2c:

- user Go đã scrub ở lại `iam.users`, cùng dạng cột Nest ghi: email `deleted-<sha256(email)[:16]>@anonymized.local`, `name` `Deleted User`, `phone`, `avatar` NULL, `password` `__anonymized__`, `deleted = 1`, `status = 0` (khoá ở V2 bằng `dbSauAnDanh` của golden offline, ở V3 bằng dòng nạn nhân của authdiff; `DongUserAD.MatKhau` (qua `authdiff.ChuanMatKhauAD`) nhận riêng sentinel `__anonymized__` thành `PhienBan:"anonymized"`, chuỗi không bcrypt khác vẫn `khac`, không lộ plaintext — nên V2/V3 phân biệt được password đã ẩn danh). Nest gặp `deleted = 1` thì trả 201 idempotent, không ghi gì;
- audit `user.anonymized` vĩnh viễn; `blocklist:sid:<sid>` giá trị `anonymized` ≤ 15 phút; không cookie nào (route không phát cookie);
- Go từng ghi dòng `iam.users` hỏng thì sửa cần ghi DB dev ⇒ dừng hỏi chủ dự án (spec SP2 §0 luật dừng 2).

## Route ghi SP3 (lát 3a: category write)

Cổng route ghi (spec SP3 §4.4) thay cổng QĐ7 cho mọi route ghi của SP3. Thứ tự cắt lát 3a: `POST /api/v1/categories` → `PATCH /api/v1/categories/{id}` → `DELETE /api/v1/categories/{id}` → `PATCH /api/v1/categories/{id}/move`. Move cắt CUỐI: khoá cây ID-038 chỉ bảo vệ transaction của Go, nên trước khi move ở Go thì move chéo ở Nest vẫn có thể tạo vòng (NB-063). Mỗi route một PR cắt (một dòng `routes.yaml`, một dòng bảng dưới).

Trên đầu master, trước PR cắt (cần Node v24.15.0, dist NestJS, Postgres, Redis DB 15; không cần Nest sống `:8100`, không ghi DB dev):

```bash
set -a; . ./.env; set +a
export PATH=$HOME/.nvm/versions/node/v24.15.0/bin:$PATH
# 1. replaydiff: mọi route ≥ 100 cặp, mỗi biến thể ≥ 5, 0 diff — dán bảng vào PR
RUN_REPLAYDIFF=1 go test -count=1 ./cmd/api -run TestReplaydiff_3a -v
# 2. golden offline: app offline tái tạo 65 golden, router Go khớp 65 golden
node scripts/probe/p-offline.mjs --module category --kiem-golden
go test -count=1 ./cmd/api -run 'TestGoldenOffline_ReplayRouterThat|TestCategoryGhi_RouterThat|TestHopDongRouteGuard'
# 3. race ID-038 (chỉ PR cắt create và move)
go test -race -count=3 ./internal/catalog/category -run 'TestMove_DuaCheo|TestCreate_DuaMove'
# 4. hồi quy auth (guard dùng chung)
RUN_AUTHDIFF=1 go test -count=1 ./cmd/api -run 'TestAuthdiff_2(a|b|c)$'
```

Golden offline nằm ở `test/golden/offline/` (không ở `responses/`): danh sách mục `category.muc.jsonl`, chụp lại bằng `node scripts/probe/p-offline.mjs --module category --ghi-golden test/golden/offline/category.muc.jsonl` rồi `--kiem-golden`. Dist Nest đổi thì chụp lại và xem diff.

Smoke trước HUP: Go `:8180` route cắt, không token ⇒ 401 `Token không tồn tại`, trùng Nest. Smoke sau HUP chỉ đi đường KHÔNG ghi DB (spec SP3 §4.4 điểm 4): không token ⇒ 401; token USER thiếu cặp CSRF ⇒ 403 `CSRF token invalid or missing`; token USER có CSRF ⇒ 403 `Permission denied: USER lacks 'category:<quyền>'`. Không gửi request ADMIN tới route ghi trên dev.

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
| 2026-09-29 | `GET /api/v1/products` | shadow → go | 300 | 0 | 0 | 0 | 0 | #17 | Route JWT có query + cursor đầu tiên. Phiên shadow MOC `2026-09-29T08:36:42Z` trên HEAD `6f8c153` (master sau PR #16): trafficgen kịch bản `products-list`, 300 request qua proxy (trang 1 theo ma trận lọc/sort/limit, 5 chuỗi nối trang bằng `nextCursor` thật, lọc lẻ, request nặng popular/price có cursor 1/20, HEAD, `/` cuối, cursor biên trên shop seed, query sai ⇒ 400, không token/token hỏng ⇒ 401, cursor id rác ⇒ 500), 20 người dùng ảo, 19 tài khoản `user_049901…` login thật, 0 lỗi transport, `200:255 400:15 401:15 500:15`; **có items 205** (≥ 100), **nối trang 62** (≥ 30; gửi `nextCursor` thật 62 lần); refresh 0, logout 19/19, trafficgen exit 0; `report -require … -min 200 -min-2xx 150 -mau-volatile 10` exit 0; match_2xx 255 (Nest 2xx 255, 4xx 30, 5xx 15 — cả 15 cặp `cursor-id-rac` là 500 so với 500); 12 kiểu biến thể và 62 cặp nối trang đều match; `skip_sample` 0 (không rule nào khai `sample`, quyết định (b)). `diff_volatile` = 0: mục mẫu rỗng `(không có dòng diff_volatile nào)` dán nguyên trong PR, không có dòng nào để xem tay, không đường volatile nào gặp. Sau phiên: dải tài khoản `20 0`, audit 19 `user.login.success` + 19 `user.logout`, `ghi-sau-moc=0` (view 50 009 dòng, max `updated_at` 2026-09-21, max `viewed_at` 2026-09-22 — dữ liệu đứng yên suốt phiên), log Go 300 dòng `mirror=true` (p95 32 ms, lớn nhất 83 ms), 15 ERROR đều là 22P02 (`cursor-id-rac`); không file nào của phiên chứa token. Số tất định trùng phiên trên nhánh `sp1c2` (`209446f`) và phiên lúc soạn plan. 100 golden NestJS thật của route khớp trong CI. |
| 2026-09-30 | `GET /api/v1/search/suggest` | shadow → go | 285 | 0 | 0 | 0 | 0 | #19 | Route search đầu tiên (lát 1d.1, runbook mục "Route search"). Phiên shadow MOC `2026-09-30T06:36:56Z` trên HEAD `6446400` (master sau PR #18): trafficgen kịch bản `search-suggest`, 300 request qua proxy (`-n 300 -rps 3 -ips 20 -min-co-products 100`, `-data` `search=99prefix`; có kết quả gồm Bearer rác, tiền tố, rỗng, HEAD, `/` cuối, 400 của DTO, `%FF` ở path), 20 IP, không login, 0 lỗi transport, `200:195 400:105`; **có products 135** (≥ 100); trafficgen exit 0; `report -require … -min 200 -min-2xx 150` exit 0; 285 dòng (15 request `%FF` có 5 segment về `*` mode `nest`), match_2xx 195, `nest_4xx` 90; mọi biến thể đều match. Trạng thái 4 lần đọc (06:31:38Z, 06:36:48Z cách 310 s; 06:38:47Z; 06:39:33Z): `pg_inherits` chỉ `search_log_2026_05`, `search_log_2026_06`; cửa sổ 7 ngày 0 dòng; TimeZone `UTC`; dòng `es|products_v1_202609290942|…|index_total=50007|…|merges_total=0|…|_count=50007` trùng cả 4 lần; v1 vắng cả 4 lần (TTL -2); `search:v2:*` 0 và `lock:search:*` 0 cả 4 lần; request `/search*` cuối của NestJS trước phiên lúc 02:23:31Z. Log Go 285 dòng `mirror=true` (p95 2 ms, lớn nhất 3 ms), 0 ERROR (90 WARN là access log của cặp 400); log NestJS 285 dòng `/api/v1/search*` trong phiên, không traffic search nào khác. Sau phiên NestJS có 49 key `search:suggest:result:*` (script trạng thái in 50 vì key của `q=%09%0A` chứa xuống dòng). Số tất định trùng phiên thử trên nhánh `sp1d1` (`866ba00`) và phiên lúc soạn plan. 64 golden NestJS của route (30 VCR) khớp trong CI; test ES thật chạy local xanh (PR #18). |
| 2026-09-30 | `GET /api/v1/search/popular` | shadow → go | 270 | 0 | 0 | 0 | 0 | #21 | Route search thứ hai (lát 1d.1; điều kiện hạn lấy/mở kết nối 10 s đã vào ở PR #20). Phiên shadow MOC `2026-09-30T08:50:28Z` trên HEAD `0b74bef` (master sau PR #20): trafficgen kịch bản `search-popular`, 300 request qua proxy (`-n 300 -rps 2 -ips 20`; thường gồm Bearer rác, HEAD, `/` cuối, query lạ, `%FF` ở path), 20 IP, không login, 0 lỗi transport, `200:270 400:30`; trafficgen exit 0; `report -require … -min 200 -min-2xx 150` exit 0; 270 dòng (30 request `%FF` về `*` mode `nest`), match_2xx 270; mọi biến thể đều match. Miễn ngưỡng items/nối trang (QĐ3, S35). Trạng thái 4 lần đọc (08:45:15Z, 08:50:20Z cách 305 s; 08:53:04Z; 08:54:19Z): `pg_inherits` chỉ `search_log_2026_05`, `search_log_2026_06`; cửa sổ 7 ngày 0 dòng; TimeZone `UTC` (Go api qua `self-test pass`); dòng `es|products_v1_202609290942|…|index_total=50007|…|_count=50007` trùng cả 4 lần; `search:v2:*` 0 và `lock:search:*` 0 cả 4 lần; v1 vắng trước phiên, `"[]"` sau phiên (NestJS SET ở request cuối 08:52:57Z, `EX 3600`). Log Go 270 dòng `mirror=true` (p95 1 ms, lớn nhất 1 ms), 0 ERROR/WARN; log NestJS 270 dòng `/api/v1/search*` trong phiên, không traffic search nào khác. **DoD 5 (người ghi v1 đổi sang Go), kiểm trên dev với proxy của phiên:** v1 ngay trước `kill -HUP` (08:53:35Z) `"[]"` TTL 3562 (hạn 09:52:57Z, NestJS ghi); ngay sau HUP `"[]"` TTL 3561 (proxy log "đã nạp lại routes.yaml"); 3 request qua proxy (XFF `10.88.0.1`) đều 200 `{"items":[]}`, `X-RateLimit-Limit 30`, Remaining 29/28/27, log Go `mirror:false` + "Refreshed 0 popular searches", log NestJS 0 request mới; v1 sau đó `"[]"` TTL 3599 (hạn 09:53:40Z, Go ghi). Đo câu aggregate cỡ prod dời sang checklist deploy (đầu file). Số tất định trùng phiên thử trên nhánh `sp1d1` và phiên lúc soạn plan. 18 golden NestJS của route khớp trong CI. |
| 2026-10-04 | `GET /api/v1/search` | shadow → go | 285 | 0 | 0 | 0 | 0 | #24 | Route đọc cuối của SP1 (lát 1d.2; điều kiện pool 30 + metric `cb_*`/`search_*` đã vào ở PR #23). Phiên shadow MOC `2026-10-04T15:19:11Z` trên HEAD `30e0648` (master sau PR #23): trafficgen kịch bản `search`, 300 request qua proxy (`-n 300 -rps 2 -ips 20`; trang 1, 5 chuỗi nối trang bằng `nextCursor` thật, sort, lọc, biến thể, HEAD, `/` cuối, Bearer rác, 400 của DTO, `%FF`), 20 IP, không login, 0 lỗi transport, `200:255 400:45`; **có items 229** (≥ 100), **nối trang 70** (≥ 30; gửi `nextCursor` thật 70 lần); trafficgen exit 0; `report -require … -min 200 -min-2xx 150` exit 0; 285 dòng (15 request `%FF` về `*` mode `nest`), match_2xx 255, `nest_4xx` 30; mọi biến thể match. Trạng thái 4 lần đọc (15:13:44Z, 15:19:05Z cách 321 s; 15:21:53Z; 15:23:26Z): `pg_inherits` chỉ `search_log_2026_10` (`co-partition=true`); TimeZone `UTC`; dòng `es|products_v1_202609290942|…|_count=50007` trùng cả 4 lần; `search:v2:*` 0 và `lock:search:*` 0 trước, sau phiên và trước HUP; breaker hai phía đứng yên (Nest `cb_calls_total{outcome="success"}` +181, Go +255, `cb_state` 0, 0 fallback). **S2 (nhánh có partition):** `search_log` 0 → 255, bằng 255 response 2xx của Nest (240 GET + 15 HEAD); bản mirror của Go không INSERT (`InsertSearchLog` 0). Log Go 285 dòng `mirror=true` (p95 64 ms, lớn nhất 78 ms), 0 ERROR; log NestJS 285 dòng `/api/v1/search*`, không traffic search nào khác. **Kiểm lúc cắt trên dev** (proxy của phiên): `kill -HUP` lúc 15:22:42Z, proxy log "đã nạp lại routes.yaml"; 3 request `q=refined&limit=5` (XFF `10.88.0.2`) đều 200, 5 items, `backend=elasticsearch`, `X-RateLimit-Limit 60`, Remaining 59/58/57; log Go 3 dòng `mirror:false` (lượt 1 gọi ES, lượt 2–3 trúng cache), log NestJS 0 request mới; `search_log` 255 → 258 (Go là người ghi); metric Go `cb_calls_total{name="es-search",outcome="success"}` +1, `cb_state` 0, `search_cache_hit_total{cache_type="search"}` 2. Số tất định trùng phiên thử lúc soạn plan và Task 8 SDD. 92 golden NestJS của route khớp trong CI. Trước khi merge: chủ dự án thêm job Prometheus scrape thẳng Go api (việc (4) của mục "Trước khi cắt `/search`"). |
| 2026-10-06 | `POST /api/v1/auth/refresh` | nest → go | 133 | 0 | — | — | — | #30 | Route ghi đầu tiên (SP2 lát 2a, runbook "Route auth POST"); không có pha shadow (A46). Cổng QĐ7 chạy trên đầu master `2ce8e25` (sau PR #26–#29): secret Go = Nest (`JWT_SECRET` 23, `JWT_REFRESH_SECRET` 31 byte, khớp); authdiff `RUN_AUTHDIFF=1`: refresh 19 biến thể × 7 = 133 cặp, 0 diff, không "SAI KỲ VỌNG" (logout 112 cặp, 0 diff — dành cho PR cắt logout); probe offline `TestProbeAuthOffline_{KiemXanh,ChupTaiTaoGolden,DuaTaiTaoOracle}` PASS (dist Nest khởi động 2026-10-03 11:25, đúng tiến trình :8100); ma trận X `X1,X3,X4,X6,X7 ×3` (15/15 `--- PASS`, Nest sống :8100, `user_049981…049985`); golden CI xanh trên `2ce8e25` (39 golden sống `auth-*` ở job unit, 26 golden offline `auth-off-*` ở job integration); `kiemphien` SẠCH. Smoke trước/sau HUP đạt (comment PR #30). Phiên tải chủ động thay 24 giờ trên dev, 2026-10-06T09:37:07Z: 20 tài khoản `user_049901…049920` đồng thời, 20 login, 300 refresh qua `:8000` đều 201 không `ETag` (p50 3,3 ms, p95 4,3 ms), 20 logout, 20 refresh không cookie 401; counter Go tăng đúng 300 × 201 và 20 × 401; audit `user.token.refreshed` 300 dòng, `ip_address` là XFF; `ZCARD` 20 tài khoản = 0; `kiemphien` SẠCH. |
| 2026-10-06 | `POST /api/v1/auth/logout` | nest → go | 112 | 0 | — | — | — | #31 | Route ghi thứ hai, sau refresh (PR #30, phiên tải chủ động đạt). Cổng QĐ7 chạy trên đầu master `40d5cfc`: secret Go = Nest (`JWT_SECRET` 23, `JWT_REFRESH_SECRET` 31 byte, khớp); authdiff `RUN_AUTHDIFF=1`: logout 16 biến thể × 7 = 112 cặp, 0 diff (refresh 133 cặp, 0 diff); probe offline `TestProbeAuthOffline_{KiemXanh,ChupTaiTaoGolden,DuaTaiTaoOracle}` PASS; ma trận X `X1,X3,X4,X6,X7 ×3` (15/15 `--- PASS`, Nest sống :8100); golden CI xanh trên `40d5cfc`; `kiemphien` SẠCH. Smoke trước HUP: Go `:8180` logout không token ⇒ 401 `Token không tồn tại`, trùng Nest. Smoke sau HUP và phiên tải ghi ở PR #31. |
| 2026-10-11 | `POST /api/v1/auth/login` | nest → go | 147 | 0 | — | — | — | #33 | Route ghi thứ ba, đầu tiên của lát 2b (PR #32), runbook "Lát 2b". Cổng QĐ7 trên đầu master `e7d63f9`: secret Go = Nest (`JWT_SECRET` 23, `JWT_REFRESH_SECRET` 31 byte, khớp); `BCRYPT_ROUNDS`, `THROTTLER_LOGIN_RATE`, `THROTTLER_LOGIN_CAP` vắng ở cả hai (cùng mặc định); authdiff `RUN_AUTHDIFF=1`: login 21 biến thể × 7 = 147 cặp, register 112 cặp, 0 diff; hồi quy 2a G toàn Go refresh 133, logout 112 cặp, 0 diff; probe offline `TestProbeAuthOffline_{KiemXanh,ChupTaiTaoGolden,DuaTaiTaoOracle,DuaDangKyTaiTaoOracle,HanTxTaiTaoOracle}` PASS; ma trận X `X1–X8 ×3` 24/24 `--- PASS` (2026-10-07, và lần 2 2026-10-11 sau khi bật lại Nest `:8100` từ cùng `dist` 2026-10-03), không 429; golden CI xanh trên `e7d63f9`; `kiemphien` SẠCH. Smoke trước HUP: Go `:8180` thân `{}` ⇒ 400 `Email không được để trống`, `X-RateLimit-Limit: 5`, trùng Nest. Smoke sau HUP và phiên tải ghi ở PR #33. |
| 2026-10-11 | `POST /api/v1/auth/register` | nest → go | 112 | 0 | — | — | — | #34 | Route ghi thứ tư, sau login (PR #33: smoke và phiên tải chủ động đạt, `kiemphien` SẠCH). Cổng QĐ7 trên đầu master `e5b054d`: secret Go = Nest (`JWT_SECRET` 23, `JWT_REFRESH_SECRET` 31 byte, khớp); authdiff `RUN_AUTHDIFF=1`: register 16 biến thể × 7 = 112 cặp, login 147 cặp, 0 diff; hồi quy 2a G toàn Go refresh 133, logout 112 cặp, 0 diff; probe offline `TestProbeAuthOffline_{KiemXanh,ChupTaiTaoGolden,DuaTaiTaoOracle,DuaDangKyTaiTaoOracle,HanTxTaiTaoOracle}` PASS; ma trận X `X1–X8 ×3` 24/24 `--- PASS` (hồi quy), không 429; golden CI xanh trên `e5b054d`; `kiemphien` SẠCH. Smoke trước HUP: Go `:8180` thân `{}` ⇒ 400 `Email không được để trống`, không `X-RateLimit-*`, trùng Nest. Chốt chỉ đọc `user_049900`, smoke sau HUP và phiên tải (không tạo user) ghi ở PR #34. |
| 2026-10-12 | `POST /api/v1/auth/{userId}/anonymize` | nest → go | 203 | 0 | — | — | — | #36 | Route cuối của SP2 (lát 2c, runbook "Lát 2c: anonymize"). Cổng QĐ7 trên master `6dba9f3` (sau PR #35): secret khớp (23/31); authdiff `TestAuthdiff_2c` 29 biến thể × 7 = 203 cặp 0 diff, hồi quy `TestAuthdiff_2a` refresh 133 / logout 112 và `TestAuthdiff_2b` login 147 / register 112 cặp 0 diff, không "SAI KỲ VỌNG"; probe offline 9/9 PASS; X1–X8 ×3 24/24 PASS (X8 rảnh 10/10 trước lượt), không 429; golden CI xanh (7 sống `auth-anonymize-*`, 59 offline, `TestHopDongRouteGuard_KhopNest`); `kiemphien` SẠCH. Smoke trước HUP: chốt chỉ đọc uuid đích 0 dòng, `user_049991` `1|1`; Go `:8180` không token ⇒ 401 `Token không tồn tại`. Kiểm sau cắt chỉ đường không ghi DB (401, 403 CSRF, 403 Policies USER tới uuid vắng), không request ADMIN (spec §13.7 điểm 1); kết quả smoke sau HUP và phiên tải ghi ở comment PR. |
| 2026-11-14 | `POST /api/v1/categories` | nest → go | 160 | 0 | — | — | — | — | Route ghi đầu tiên của SP3 (lát 3a, runbook "Route ghi SP3"). Cổng route ghi (spec SP3 §4.4) trên master `850c343`: replaydiff `TestReplaydiff_3a` 68 biến thể, 480 cặp 0 diff (create 32 biến thể × 5 = 160 cặp; update 108, delete 100, move 112), dấu bảng `c79d2815743c17f6`; `p-offline.mjs --kiem-golden` 65/65; `TestGoldenOffline_ReplayRouterThat`, `TestCategoryGhi_RouterThat`, `TestHopDongRouteGuard_KhopNest` xanh; race ID-038 `-race -count=3` xanh; hồi quy authdiff 2a 245, 2b 259, 2c 203 cặp PASS. Node v24.15.0 (nvm). Dev khởi động lúc cắt (Nest `:8100` `node dist/main` dist 2026-10-03, Node v24.15.0; Go `:8180` và proxy `:8000` build từ `6a7740b`). Smoke trước HUP: `POST /api/v1/categories` thân `{}` không token ⇒ 401 `Token không tồn tại` ở Nest `:8100`, Go `:8180` và proxy `:8000`, trùng nhau. `kill -HUP` lúc 13:47:03Z, proxy log "đã nạp lại routes.yaml". Smoke sau HUP qua `:8000` (13:47:20Z, XFF `10.150.0.2`, `user_049991` login 201 rồi logout 201): không token ⇒ 401 `Token không tồn tại`; USER thiếu CSRF ⇒ 403 `CSRF token invalid or missing`; USER có CSRF ⇒ 403 `Permission denied: USER lacks 'category:create'`. Log Go có đủ 3 request, `mirror:false`. Chốt chỉ đọc sau smoke: `catalog.categories` có 0 dòng slug `smoke-khong-ghi`. Không gửi request ADMIN nào. |
| 2026-11-14 | `PATCH /api/v1/categories/{id}` | nest → go | 108 | 0 | — | — | — | — | Route ghi thứ hai của SP3, sau create (`ba4b573`: smoke đạt). Cổng route ghi (spec SP3 §4.4) trên master `ba4b573`: replaydiff `TestReplaydiff_3a` 480 cặp 0 diff (update 12 biến thể, 108 cặp), dấu bảng `c79d2815743c17f6`; `--kiem-golden` 65/65; `TestGoldenOffline_ReplayRouterThat`, `TestCategoryGhi_RouterThat`, `TestHopDongRouteGuard_KhopNest`, `TestGoldenFixture_MoiRuleShadowGoCoGolden` xanh; route không có ID race (bỏ bước 3); hồi quy authdiff 2a 245, 2b 259, 2c 203 cặp PASS. Smoke trước HUP (id vắng `…dead`, thân `{}`): không token ⇒ 401 `Token không tồn tại` ở Nest `:8100` và Go `:8180`, trùng nhau. `kill -HUP` lúc 14:06:45Z, proxy log "đã nạp lại routes.yaml". Smoke sau HUP qua `:8000` (XFF `10.150.0.4`, `user_049991` login 201 rồi logout 201, id vắng `…dead`): không token ⇒ 401; USER thiếu CSRF ⇒ 403 `CSRF token invalid or missing`; USER có CSRF ⇒ 403 `Permission denied: USER lacks 'category:update'`. Log Go thêm đúng 3 request PATCH, `mirror:false`. Chốt chỉ đọc: 0 dòng `catalog.categories` có id `…dead` hay name `smoke`. Không request ADMIN. |
| 2026-11-14 | `DELETE /api/v1/categories/{id}` | nest → go | 100 | 0 | — | — | — | — | Route ghi thứ ba của SP3, sau update (`6322df6`: smoke đạt). Cổng route ghi (spec SP3 §4.4) trên master `6322df6`: replaydiff `TestReplaydiff_3a` 480 cặp 0 diff (delete 10 biến thể, 100 cặp), dấu bảng `c79d2815743c17f6`; `--kiem-golden` 65/65; `TestGoldenOffline_ReplayRouterThat`, `TestCategoryGhi_RouterThat`, `TestHopDongRouteGuard_KhopNest`, `TestGoldenFixture_MoiRuleShadowGoCoGolden` xanh; route không có ID race (bỏ bước 3; minor đã biết: hai DELETE đồng thời cùng id ⇒ Go 200 cả hai, Nest 500 lần hai — Go không tệ hơn); hồi quy authdiff 2a 245, 2b 259, 2c 203 cặp PASS. Smoke trước HUP (id vắng `…dead`): không token ⇒ 401 `Token không tồn tại` ở Nest `:8100` và Go `:8180`, trùng nhau. `kill -HUP` lúc 15:21:14Z, proxy log "đã nạp lại routes.yaml". Smoke sau HUP qua `:8000` (15:21:32Z, XFF `10.150.0.6`, `user_049991` login 201 rồi logout 201, id vắng `…dead`): không token ⇒ 401; USER thiếu CSRF ⇒ 403 `CSRF token invalid or missing`; USER có CSRF ⇒ 403 `Permission denied: USER lacks 'category:delete'`. Log Go thêm đúng 3 request DELETE, `mirror:false`. Chốt chỉ đọc: 0 dòng `catalog.categories` id `…dead`, tổng 24 dòng. Không request ADMIN. |
| 2026-11-14 | `PATCH /api/v1/categories/{id}/move` | nest → go | 112 | 0 | — | — | — | — | Route ghi cuối của lát 3a (sau delete `16e7427`: smoke đạt); từ đây mọi move chạy trong Go dưới khoá cây ID-038, NB-063 (vòng do move chéo) hết đường xảy ra. Cổng route ghi (spec SP3 §4.4) trên master `16e7427`: replaydiff `TestReplaydiff_3a` 480 cặp 0 diff (move 14 biến thể, 112 cặp), dấu bảng `c79d2815743c17f6`; `--kiem-golden` 65/65; `TestGoldenOffline_ReplayRouterThat`, `TestCategoryGhi_RouterThat`, `TestHopDongRouteGuard_KhopNest`, `TestGoldenFixture_MoiRuleShadowGoCoGolden` xanh; race ID-038 `go test -race -count=3` `TestMove_DuaCheo_KhongVong` 3/3, `TestCreate_DuaMove_ClosureDung` 3/3 PASS; hồi quy authdiff 2a 245, 2b 259, 2c 203 cặp PASS. Smoke trước HUP (id vắng `…dead`, thân `{}`): không token ⇒ 401 `Token không tồn tại` ở Nest `:8100` và Go `:8180`, trùng nhau. `kill -HUP` lúc 16:17:00Z, proxy log "đã nạp lại routes.yaml". Smoke sau HUP qua `:8000` (XFF `10.150.0.8`, `user_049991` login 201 rồi logout 201, id vắng `…dead`, thân `{"newParentId":null}`): không token ⇒ 401; USER thiếu CSRF ⇒ 403 `CSRF token invalid or missing`; USER có CSRF ⇒ 403 `Permission denied: USER lacks 'category:update'` (move dùng quyền update, như Nest). Log Go thêm đúng 3 request move, `mirror:false`. Chốt chỉ đọc: 0 dòng id `…dead`, tổng `catalog.categories` 24 dòng (không đổi). Không request ADMIN. |
| 2026-11-15 | `POST /api/v1/admin/feature-flags` | nest → go | 220 | 0 | — | — | — | — | Route đầu của lát 3b, sau PR #38. Cổng trên master `be29e9b`: CI unit/integration/schema-drift 3/3 xanh; replaydiff 3a 480 cặp, 3b 782 cặp 0 diff (POST 44 biến thể ×5 =220), hash `548f87d29ed2de07`; golden feature flags Node/Go 110/110; kiểm chéo Go ghi xoá L1 Nest cùng đối chứng và race `-race -count=3` PASS; authdiff 2a/2b/2c 245/259/203 cặp PASS. Dev Go build từ `be29e9b`, JWT secret và kênh invalidate khớp Nest. Smoke trước HUP: cả :8100/:8180/:8000 không token ⇒401, USER thiếu CSRF ⇒403 CSRF, USER có CSRF ⇒403 thiếu feature_flag:manage; bootstrap ẩn danh khớp flags. Không request ADMIN, mọi POST dùng thân {} để không thể ghi flag; một login/logout USER thử được chủ dự án xác nhận. Readiness cả Nest/Go đã 503 trước cutover, liveness 200; không coi readiness là xanh. Kết quả HUP, smoke sau cắt và logout ghi tại PR cắt. Từ POST này Go bắt đầu publish invalidate (nguy cơ #5); các route 3b khác còn Nest. |
| 2026-11-15 | `PATCH /api/v1/admin/feature-flags/{name}` | nest → go | 145 | 0 | — | — | — | — | Route thứ hai của lát 3b, sau POST (PR #39). Cổng trên master `eff1af1`: CI 3/3 xanh; replaydiff 3a 480 cặp, 3b 782 cặp 0 diff (PATCH 29 biến thể ×5 =145), hash `548f87d29ed2de07`; authdiff 2a/2b/2c 245/259/203 cặp PASS; golden feature flags Node/Go 110/110, kiểm chéo L1 cùng đối chứng và race `-race -count=3` PASS. Go dev vẫn dùng binary implementation `be29e9b`, không cần restart cho đổi routing. Smoke trước HUP: Nest/Go/proxy 401 không token, 403 CSRF, 403 USER thiếu feature_flag:manage; bootstrap ẩn danh khớp flags. Mọi PATCH dùng thân {} (thiếu expectedVersion), không request ADMIN nên không thể ghi flag. Lượt này dùng một login/logout USER thử mới theo đề xuất đã được chủ dự án chấp nhận. Readiness Nest/Go 503 là trạng thái có từ trước, liveness 200. HUP, smoke sau cắt, logout và chốt SELECT chỉ đọc ghi tại PR cắt. POST giữ Go; bốn route 3b còn lại vẫn Nest. |
| 2026-11-15 | `DELETE /api/v1/admin/feature-flags/{name}` | nest → go | 102 | 0 | — | — | — | — | Route thứ ba của lát 3b, sau PATCH (PR #40). Cổng trên master `760d1a8`: CI 3/3 xanh; replaydiff 3a 480 cặp, 3b 782 cặp 0 diff (DELETE 6 biến thể, 102 cặp), hash `548f87d29ed2de07`; authdiff 2a/2b/2c 245/259/203 cặp PASS; golden feature flags Node/Go 110/110, kiểm chéo L1 cùng đối chứng và race `-race -count=3` PASS. Go dev vẫn dùng binary implementation `be29e9b`, không cần restart cho đổi routing. Smoke trước HUP: Nest/Go/proxy 401 không token, 403 CSRF, 403 USER thiếu feature_flag:manage; bootstrap ẩn danh khớp flags. Mọi DELETE dùng tên ngẫu nhiên được SELECT xác nhận vắng ngay trước mỗi request; không request ADMIN. Lượt này dùng một login/logout USER thử mới theo đề xuất đã được chủ dự án chấp nhận. Readiness Nest/Go 503 là trạng thái có từ trước, liveness 200. HUP, smoke sau cắt, logout và chốt SELECT chỉ đọc ghi tại PR cắt. POST/PATCH giữ Go; ba GET của 3b vẫn Nest. |
| 2026-11-16 | `GET /api/v1/admin/feature-flags` | nest → go | 105 | 0 | — | — | — | — | Route thứ tư của lát 3b, sau DELETE (PR #41). Cổng trên master `c2ece8c`: CI 3/3 xanh; lint/unit/integration local PASS; replaydiff 3a 480 cặp, 3b 782 cặp 0 diff (GET list 7 biến thể, 105 cặp), hash `548f87d29ed2de07`; authdiff 2a/2b/2c 245/259/203 cặp PASS; golden feature flags Node/Go 110/110, kiểm chéo L1 cùng đối chứng và race `-race -count=3` PASS. Theo QĐ3b-5, GET admin kiểm qua replaydiff offline, không shadow hay request ADMIN trên dev. Go dev giữ binary implementation `be29e9b`, chỉ đổi routing. Một login/logout USER thử được chủ dự án chấp nhận; smoke trước/sau HUP yêu cầu 401 không token và 403 USER thiếu feature_flag:manage, bootstrap ẩn danh khớp flags. Kết quả smoke, HUP, logout và chốt SELECT chỉ đọc ghi tại PR cắt sau CI xanh. Readiness Nest/Go 503 có từ trước, liveness 200. POST/PATCH/DELETE giữ Go; GET name và bootstrap vẫn Nest. |
| 2026-11-16 | `GET /api/v1/admin/feature-flags/{name}` | nest → go | 108 | 0 | — | — | — | — | Route thứ năm của lát 3b, sau GET list (PR #42). Cổng trên master `045ebae`: CI 3/3 xanh; lint/unit/integration local PASS; replaydiff 3a 480 cặp, 3b 782 cặp 0 diff (GET name 12 biến thể, 108 cặp), hash `548f87d29ed2de07`; authdiff 2a/2b/2c 245/259/203 cặp PASS; golden feature flags Node/Go 110/110, kiểm chéo L1 cùng đối chứng và race `-race -count=3` PASS. Theo QĐ3b-5, GET admin kiểm bằng replaydiff offline, không shadow hay request ADMIN trên dev. Theo ID-039, Go đọc thẳng PG, không giữ L1/L2. Go dev giữ binary implementation `be29e9b`, chỉ đổi routing. Một login/logout USER thử được chủ dự án cho phép; smoke trước/sau HUP yêu cầu 401 không token và 403 USER thiếu feature_flag:manage, bootstrap ẩn danh khớp flags. Kết quả smoke, HUP, logout và chốt SELECT chỉ đọc ghi tại PR cắt sau CI xanh. Readiness Nest/Go 503 có từ trước, liveness 200. POST/PATCH/DELETE và GET list giữ Go; bootstrap vẫn Nest. |
| 2026-11-16 | `GET /api/v1/feature-flags/bootstrap` | nest → go | 102 | 0 | — | — | — | — | Route thứ sáu và cuối của lát 3b, sau GET name (PR #43). Cổng trên master `eadae98`: CI 3/3 xanh; lint/unit/integration local PASS; replaydiff 3a 480 cặp, 3b 782 cặp 0 diff (bootstrap 17 biến thể, 102 cặp), hash `548f87d29ed2de07`; authdiff 2a/2b/2c 245/259/203 cặp PASS; golden feature flags Node/Go 110/110, kiểm chéo L1 cùng đối chứng và race `-race -count=3` PASS. Theo QĐ3b-5, GET kiểm bằng replaydiff offline, không shadow có token ADMIN trên dev. Go dev giữ binary implementation `be29e9b`, chỉ đổi routing. Smoke trước/sau HUP hoàn toàn ẩn danh, yêu cầu 200 và flags Nest/Go/proxy bằng nhau; không login hay request ADMIN. Kết quả HUP, log request proxy đến Go và chốt SELECT chỉ đọc ghi tại PR cắt sau CI xanh. Readiness Nest/Go 503 có từ trước, liveness 200. Cấu hình sáu route 3b đều Go; ID-039 và nguy cơ #5 vẫn áp dụng. |

| 2026-12-20 | `GET /api/v1/seller-application/me` | nest → go | 105 | 0 | — | — | — | — | Route đọc đầu tiên của lát 3c. P1 binary Go `2d49c5d` chứa `1662799`; P2 Nest `475ac71` khớp oracle; P3 TZ/MinIO khớp sau chuẩn hoá CRLF; P4/P5 đạt. Replaydiff 3c tổng 1157 cặp, hash `a833560c41e6d5ae`. Ba GET đọc cắt chung HUP `17:30:51 +07`; smoke route 2/2 qua proxy, XFF `10.150.3.21`, mọi ca `go=có`. |
| 2026-12-20 | `GET /api/v1/seller-application/pending` | nest → go | 100 | 0 | — | — | — | — | Cùng HUP 3c lúc `17:30:51 +07`; smoke route 2/2, XFF `10.150.3.22`, mọi ca `go=có`. |
| 2026-12-20 | `GET /api/v1/shops/admin/list` | nest → go | 100 | 0 | — | — | — | — | Cùng HUP 3c lúc `17:30:51 +07`; smoke route 2/2, XFF `10.150.3.23`, mọi ca `go=có`. `GET /api/v1/shops/me` tiếp tục ở `mode: nest` theo ID-003. |
| 2026-12-20 | `POST /api/v1/seller-application/apply` | nest → go | 110 | 0 | — | — | — | — | Route ghi đầu của 3c. HUP `17:31:08 +07`; smoke 3/3 qua proxy, XFF `10.150.3.31`, mọi ca `go=có`; thân `{}` dừng ở 400 nên không ghi đơn. |
| 2026-12-20 | `PATCH /api/v1/seller-application/{id}/reject` | nest → go | 112 | 0 | — | — | — | — | HUP `17:31:25 +07`; smoke 3/3, XFF `10.150.3.32`, mọi ca `go=có`; chỉ 401/403 trên id vắng, không gửi request ADMIN. |
| 2026-12-20 | `PATCH /api/v1/seller-application/{id}/approve` | nest → go | 105 | 0 | — | — | — | — | HUP `17:31:38 +07`; smoke 3/3, XFF `10.150.3.33`, mọi ca `go=có`; chỉ 401/403 trên id vắng, không INSERT shop hay đổi role. |
| 2026-12-20 | `PATCH /api/v1/shops/me` | nest → go | 102 | 0 | — | — | — | — | HUP `17:31:49 +07`; smoke 3/3, XFF `10.150.3.34`, mọi ca `go=có`; USER thiếu quyền nên dừng trước service ghi. |
| 2026-12-20 | `PATCH /api/v1/shops/me/status` | nest → go | 104 | 0 | — | — | — | — | HUP `17:32:01 +07`; smoke 3/3, XFF `10.150.3.35`, mọi ca `go=có`; không đổi trạng thái shop. |
| 2026-12-20 | `PATCH /api/v1/shops/admin/{id}/ban` | nest → go | 104 | 0 | — | — | — | — | HUP `17:32:14 +07`; smoke 3/3, XFF `10.150.3.36`, mọi ca `go=có`; không gửi request ADMIN, id vắng. |
| 2026-12-20 | `PATCH /api/v1/shops/admin/{id}/unban` | nest → go | 110 | 0 | — | — | — | — | Route cuối 3c. HUP `17:32:31 +07`; smoke 3/3, XFF `10.150.3.37`, mọi ca `go=có`. Smoke toàn lát sau cắt 27/27, XFF `10.150.3.38`; `seller_applications` của tài khoản smoke = 0, audit `shop.*`/`seller_application.*` trong 1 giờ = 0; không 5xx Go mới từ HUP đầu 3c. Proxy runtime đọc `/home/ddevtk/flash-sale-run/routes-dev.yaml`. |
| 2026-12-20 | `PATCH /api/v1/products/{id}/skus/{skuId}` | nest → go | 265 | 0 | — | — | — | — | Route đầu 3e. P1 binary Go `2d49c5d` (descendant `1662799`), P2 Nest `475ac71`, P3 TZ/MinIO khớp, P4/P5/P6 đạt. Smoke trực tiếp Go và Nest toàn 3e đều 21/21. HUP `19:04:09 +07`; smoke 3/3 qua proxy, XFF `10.150.4.51`, mọi ca `go=có`. |
| 2026-12-20 | `POST /api/v1/products/{id}/attributes` | nest → go | 280 | 0 | — | — | — | — | HUP `19:04:34 +07`; smoke 3/3 qua proxy, XFF `10.150.4.52`, mọi ca `go=có`; USER thiếu quyền nên không thêm thuộc tính hay ghi outbox. |
| 2026-12-20 | `POST /api/v1/products/{id}/skus` | nest → go | 320 | 0 | — | — | — | — | HUP `19:04:58 +07`; smoke 3/3 qua proxy, XFF `10.150.4.53`, mọi ca `go=có`; không INSERT SKU hay tồn kho. |
| 2026-12-20 | `PATCH /api/v1/products/{id}` | nest → go | 290 | 0 | — | — | — | — | HUP `19:05:22 +07`; smoke 3/3 qua proxy, XFF `10.150.4.54`, mọi ca `go=có`; USER dừng ở quyền `product:update`, không ghi outbox. |
| 2026-12-20 | `DELETE /api/v1/products/{id}` | nest → go | 170 | 0 | — | — | — | — | HUP `19:05:45 +07`; smoke 3/3 qua proxy, XFF `10.150.4.55`, mọi ca `go=có`; không xoá mềm sản phẩm/SKU. |
| 2026-12-20 | `PATCH /api/v1/products/{id}/restore` | nest → go | 160 | 0 | — | — | — | — | HUP `19:06:08 +07`; smoke 3/3 qua proxy, XFF `10.150.4.56`, mọi ca `go=có`; không khôi phục trạng thái sản phẩm. |
| 2026-12-20 | `POST /api/v1/products` | nest → go | 590 | 0 | — | — | — | — | Route cuối 3e. HUP `19:07:27 +07`; smoke 3/3, XFF `10.150.4.57`, mọi ca `go=có`. Replaydiff 3e tổng 2375 cặp, hash `00889b968cf5ef56`; 2075 cặp thuộc bảy route ghi. Smoke toàn lát qua proxy 21/21, XFF `10.150.4.58`; `PENDING` outbox quá 1 phút = 0, audit `product.*` trong 1 giờ = 0, không ERROR/5xx Go mới trong cửa sổ HUP (ba 500 của `GET /categories/tree` có từ trước). |
| 2026-12-20 | `POST /api/v1/products/{productId}/images` | nest → go | 315 | 0 | — | — | — | — | Route đầu 3d.1. P1–P6 đạt lại; smoke trực tiếp Go và Nest 9/9. HUP `19:09:59 +07`; smoke 3/3 qua proxy, XFF `10.150.4.63`, mọi ca `go=có`; không gọi MinIO hay INSERT ảnh. |
| 2026-12-20 | `PATCH /api/v1/products/{productId}/images/{imageId}/main` | nest → go | 115 | 0 | — | — | — | — | HUP `19:10:23 +07`; smoke 3/3, XFF `10.150.4.64`, mọi ca `go=có`; USER dừng trước việc đổi ảnh chính. |
| 2026-12-20 | `DELETE /api/v1/products/{productId}/images/{imageId}` | nest → go | 105 | 0 | — | — | — | — | Route cuối 3d.1. HUP `19:10:52 +07`; smoke 3/3, XFF `10.150.4.65`, mọi ca `go=có`. Replaydiff 3d.1 tổng 643 cặp, hash `f04ba7e24a8d53d8`; 535 cặp thuộc ba route ghi. Smoke toàn lát 9/9, XFF `10.150.4.66`; `product_images` trong 1 giờ = 0, không ERROR/5xx Go mới. |
| 2026-12-20 | `GET /api/v1/vouchers` | nest → go | 200 | 0 | — | — | — | — | Bắt đầu nhóm đọc 3f. P1–P6 đạt lại, đặc biệt TZ `khop`; smoke trực tiếp Go/Nest toàn 3f đều 37/37. Bảy GET Go và exception `GET /vouchers/my` (`mode: nest`, đứng trước `/{code}`) cùng HUP `19:12:56 +07`; route này smoke 2/2 `go=có`. `/vouchers/my` giữ Nest đúng ID-003, smoke 2/2 `go=KHÔNG`. |
| 2026-12-20 | `GET /api/v1/vouchers/{code}` | nest → go | 105 | 0 | — | — | — | — | Cùng HUP nhóm đọc `19:12:56 +07`; smoke 2/2, XFF `10.150.4.82`, mọi ca `go=có`; `/vouchers/my` không bị nuốt nhờ rule Nest đứng trước. |
| 2026-12-20 | `GET /api/v1/shops/{id}/vouchers` | nest → go | 105 | 0 | — | — | — | — | Cùng HUP nhóm đọc; smoke 2/2, XFF `10.150.4.83`, mọi ca `go=có`. |
| 2026-12-20 | `GET /api/v1/dashboard/vouchers` | nest → go | 105 | 0 | — | — | — | — | Cùng HUP nhóm đọc; smoke 2/2, XFF `10.150.4.84`, mọi ca `go=có`. |
| 2026-12-20 | `GET /api/v1/dashboard/vouchers/{id}/stats` | nest → go | 112 | 0 | — | — | — | — | Cùng HUP nhóm đọc; smoke 2/2, XFF `10.150.4.85`, mọi ca `go=có`. |
| 2026-12-20 | `GET /api/v1/admin/vouchers` | nest → go | 125 | 0 | — | — | — | — | Cùng HUP nhóm đọc; smoke 2/2, XFF `10.150.4.86`, mọi ca `go=có`. |
| 2026-12-20 | `GET /api/v1/admin/vouchers/{id}/audit` | nest → go | 110 | 0 | — | — | — | — | Cùng HUP nhóm đọc; smoke 2/2, XFF `10.150.4.87`, mọi ca `go=có`. |
| 2026-12-20 | `POST /api/v1/vouchers/claim` | nest → go | 285 | 0 | — | — | — | — | Write đầu 3f. HUP `19:13:25 +07`; smoke 3/3, XFF `10.150.4.91`, mọi ca `go=có`; thân `{}` dừng 400, không nhận voucher. |
| 2026-12-20 | `POST /api/v1/dashboard/vouchers` | nest → go | 290 | 0 | — | — | — | — | HUP `19:13:49 +07`; smoke 3/3, XFF `10.150.4.92`, mọi ca `go=có`; USER thiếu quyền nên không tạo campaign/coupon. |
| 2026-12-20 | `PATCH /api/v1/dashboard/vouchers/{id}` | nest → go | 270 | 0 | — | — | — | — | HUP `19:14:14 +07`; smoke 3/3, XFF `10.150.4.93`, mọi ca `go=có`. |
| 2026-12-20 | `DELETE /api/v1/dashboard/vouchers/{id}` | nest → go | 112 | 0 | — | — | — | — | HUP `19:14:44 +07`; smoke 3/3, XFF `10.150.4.94`, mọi ca `go=có`; không xoá voucher. |
| 2026-12-20 | `POST /api/v1/admin/vouchers` | nest → go | 160 | 0 | — | — | — | — | HUP `19:15:08 +07`; smoke 3/3, XFF `10.150.4.95`, mọi ca `go=có`. |
| 2026-12-20 | `PATCH /api/v1/admin/vouchers/{id}` | nest → go | 130 | 0 | — | — | — | — | HUP `19:15:36 +07`; smoke 3/3, XFF `10.150.4.96`, mọi ca `go=có`. |
| 2026-12-20 | `DELETE /api/v1/admin/vouchers/{id}` | nest → go | 100 | 0 | — | — | — | — | Route cuối 3f. HUP `19:16:00 +07`; smoke 3/3, XFF `10.150.4.97`, mọi ca `go=có`. Replaydiff 3f tổng 2339 cặp 0 diff. Smoke toàn lát 37/37, XFF `10.150.4.98`: 35 ca Go `go=có`, đúng 2 ca `/vouchers/my` `go=KHÔNG`; `voucher_wallets` claim bởi tài khoản smoke trong 1 giờ = 0, không ERROR/5xx Go mới. |
| 2026-12-20 | `POST /api/v1/upload/presigned` | nest → go | 255 | 0 | — | — | — | — | Route đầu 3d.2. P1–P6 đạt lại; TZ và bảy `MINIO_*` khớp; smoke trực tiếp Go/Nest 21/21. HUP `19:18:04 +07`; smoke 3/3 qua proxy, XFF `10.150.4.103`, mọi ca `go=có`; USER dừng ở quyền, không ký URL thật. |
| 2026-12-20 | `POST /api/v1/upload/confirm` | nest → go | 170 | 0 | — | — | — | — | HUP `19:18:27 +07`; smoke 3/3, XFF `10.150.4.104`, mọi ca `go=có`; không gọi HEAD MinIO hay chuyển trạng thái file. |
| 2026-12-20 | `DELETE /api/v1/upload/{id}` | nest → go | 105 | 0 | — | — | — | — | HUP `19:18:50 +07`; smoke 3/3, XFF `10.150.4.105`, mọi ca `go=có`; không xoá object MinIO dev. |
| 2026-12-20 | `POST /api/v1/upload/review-image` | nest → go | 120 | 0 | — | — | — | — | HUP `19:19:16 +07`; smoke 3/3, XFF `10.150.4.106`, mọi ca `go=có`; thân `{}` dừng 400 trước service MinIO. |
| 2026-12-20 | `POST /api/v1/upload/review-video` | nest → go | 120 | 0 | — | — | — | — | HUP `19:19:40 +07`; smoke 3/3, XFF `10.150.4.107`, mọi ca `go=có`; không tạo policy upload video thật. |
| 2026-12-20 | `POST /api/v1/shops/me/logo/upload-url` | nest → go | 110 | 0 | — | — | — | — | HUP `19:20:04 +07`; smoke 3/3, XFF `10.150.4.108`, mọi ca `go=có`; không ký URL logo thật. |
| 2026-12-20 | `PATCH /api/v1/shops/me/logo/confirm` | nest → go | 110 | 0 | — | — | — | — | Route cuối 3d.2. HUP `19:20:28 +07`; smoke 3/3, XFF `10.150.4.109`, mọi ca `go=có`. Replaydiff tổng 990 cặp, 0 diff, hash `8c6a3ca74113a9fe`, S3 giả 0 lần sai chữ ký. Smoke toàn lát 21/21, XFF `10.150.4.110`; `file_objects` trong 1 giờ không có dòng mới, không ERROR/5xx Go mới. Không chạy smoke ghi thật/PUT MinIO dev. |
| 2026-12-20 | `GET /api/v1/reviews/me` | nest → go | 155 | 0 | — | — | — | — | Bắt đầu nhóm đọc 3g. P1–P6 đạt lại; TZ và host MinIO khớp. Smoke Go 30/30. Smoke Nest lần đầu trượt ca cuối `POST /reviews` vì cùng user đã tiêu 4/3 lượt (2 ca authenticated/run, khóa Redis ZSET còn 3562s); không xoá khóa, đổi sang USER dự phòng `user_049992`, Nest đạt 30/30. Ba GET cùng HUP `19:23:05 +07`; route này smoke 2/2, XFF `10.150.4.115`, `go=có`. |
| 2026-12-20 | `GET /api/v1/seller/reviews` | nest → go | 105 | 0 | — | — | — | — | Cùng HUP nhóm đọc `19:23:05 +07`; smoke 2/2, XFF `10.150.4.116`, mọi ca `go=có`. |
| 2026-12-20 | `GET /api/v1/admin/reviews/queue` | nest → go | 110 | 0 | — | — | — | — | Cùng HUP nhóm đọc; smoke 2/2, XFF `10.150.4.117`, mọi ca `go=có`. |
| 2026-12-20 | `POST /api/v1/reviews/{id}/votes` | nest → go | 105 | 0 | — | — | — | — | HUP `19:23:40 +07`; smoke 3/3, XFF `10.150.4.121`, mọi ca `go=có`; id rác dừng 400 trước vote. |
| 2026-12-20 | `DELETE /api/v1/reviews/{id}/votes` | nest → go | 105 | 0 | — | — | — | — | HUP `19:24:04 +07`; smoke 3/3, XFF `10.150.4.122`, mọi ca `go=có`. |
| 2026-12-20 | `POST /api/v1/reviews/{id}/reports` | nest → go | 160 | 0 | — | — | — | — | HUP `19:24:37 +07`; smoke 3/3 với USER dự phòng `user_049993`, XFF `10.150.4.123`, mọi ca `go=có`; không báo cáo review thật. |
| 2026-12-20 | `PATCH /api/v1/seller/reviews/{id}/reply` | nest → go | 140 | 0 | — | — | — | — | HUP `19:25:03 +07`; smoke 3/3, XFF `10.150.4.124`, mọi ca `go=có`; không ghi reply. |
| 2026-12-20 | `PATCH /api/v1/admin/reviews/{id}/status` | nest → go | 120 | 0 | — | — | — | — | HUP `19:25:30 +07`; smoke 3/3, XFF `10.150.4.125`, mọi ca `go=có`. |
| 2026-12-20 | `DELETE /api/v1/reviews/{id}` | nest → go | 114 | 0 | — | — | — | — | HUP `19:25:59 +07`; smoke 3/3, XFF `10.150.4.126`, mọi ca `go=có`; id rác dừng 400, không xoá mềm review. |
| 2026-12-20 | `POST /api/v1/reviews` | nest → go | 400 | 0 | — | — | — | — | Cặp idempotency đầu, HUP chung với PATCH lúc `19:26:36 +07`; smoke 3/3 bằng `user_049993`, XFF `10.150.4.127`, mọi ca `go=có`; thiếu Idempotency-Key dừng 400, không tạo review/media. |
| 2026-12-20 | `PATCH /api/v1/reviews/{id}` | nest → go | 245 | 0 | — | — | — | — | Cùng HUP cặp idempotency lúc `19:26:36 +07`; smoke 3/3, XFF `10.150.4.128`, mọi ca `go=có`. Replaydiff 3g tổng 1759 cặp, 0 diff, hash `36cb436ba7abbd37`. Smoke toàn lát 30/30 bằng USER mới `user_049994`, XFF `10.150.4.129`; `idem_stale=0`, `outbox_pending_stale=0`, `reviews_last_hour=0`, không ERROR/5xx Go mới. Không chạy smoke ghi thật/media MinIO dev. |
| 2026-12-25 | `GET /api/v1/cart` | nest → go | 105 | 0 | — | — | — | — | Bắt đầu SP4b lát 1. Go `b9779c2`, Nest `3ed244e`; smoke `4b1` thẳng Go và Nest đều 16/16, vòng thật làm mốc qua Nest 14/14. HUP `13:29:33 +07` chung với `/cart/validation`; smoke 1/1, XFF `10.150.7.11`, `go=có`; vòng thật 14/14 (`user_049991`, chủ dự án cho ghi dev), 2 request giỏ qua Go. Chốt: user có hai giỏ ACTIVE = 0, cặp `(cart_id, sku_id)` trùng = 1214, không 5xx Go. |
| 2026-12-25 | `GET /api/v1/cart/validation` | nest → go | 114 | 0 | — | — | — | — | Cùng HUP `13:29:33 +07`; smoke 1/1, XFF `10.150.7.12`, `go=có`. |
| 2026-12-25 | `PATCH /api/v1/cart/items/{id}/select` | nest → go | 280 | 0 | — | — | — | — | HUP `13:29:54 +07`; smoke 3/3, XFF `10.150.7.21`, `go=có`; vòng thật 14/14 (`user_049991`, chủ dự án cho ghi dev), 4 request qua Go. Chốt 0/1214, không 5xx. |
| 2026-12-25 | `PATCH /api/v1/cart/items/{id}` | nest → go | 320 | 0 | — | — | — | — | HUP `13:29:56 +07`; smoke 3/3, XFF `10.150.7.31`, `go=có`; vòng thật 14/14 (`user_049991`, chủ dự án cho ghi dev), 6 request qua Go, version cũ ra 409. Chốt 0/1214, không 5xx. |
| 2026-12-25 | `DELETE /api/v1/cart/items/{id}` | nest → go | 150 | 0 | — | — | — | — | HUP `13:29:59 +07`; smoke 3/3, XFF `10.150.7.41`, `go=có`; vòng thật 14/14 (`user_049991`, chủ dự án cho ghi dev), 7 request qua Go. Chốt 0/1214, không 5xx. |
| 2026-12-25 | `POST /api/v1/cart/items` | nest → go | 415 | 0 | — | — | — | — | HUP `13:30:01 +07`; smoke 3/3, `go=có`; vòng thật trượt, lùi ngay (dòng dưới). |
| 2026-12-25 | `POST /api/v1/cart/items` | go → nest | 415 | 0 | — | — | — | — | Lùi `13:30:04 +07`, sau khoảng 3 giây. Không phải lỗi giỏ: script chạy vòng thật không thay biến XFF nên mọi lượt chung một khoá và lần login thứ 6 trong một phút bị 429, các request sau 401. Không ghi gì vào giỏ. |
| 2026-12-25 | `POST /api/v1/cart/items` | nest → go | 415 | 0 | — | — | — | — | Cắt lại sau khi sửa script. HUP `13:30:14 +07`; smoke 3/3, XFF `10.150.7.51`, `go=có`; vòng thật 14/14 (`user_049991`, chủ dự án cho ghi dev), 8 request qua Go; `preview-discount` của Nest đọc được giỏ do Go ghi. Chốt 0/1214, không 5xx. |
| 2026-12-25 | `DELETE /api/v1/cart` | nest → go | 112 | 0 | — | — | — | — | Route cuối lát 1. HUP `13:30:17 +07`; smoke 2/2, XFF `10.150.7.61`, `go=có`; vòng thật 14/14 (`user_049991`, chủ dự án cho ghi dev), cả 9 request giỏ qua Go. Replaydiff 4b1 tổng 1496 cặp, 0 diff, hash `9b27188fd481be67`. Smoke toàn lát 16/16, XFF `10.150.9.1`, mọi ca `go=có`; chốt 0/1214, readiness 200 ở 8000/8100/8180, 0 ERROR trong log Go và proxy. Để lại: một giỏ ACTIVE rỗng và audit của `user_049991`, trong đó 5 dòng có `ip_address` là chữ `$VONG_XFF` do lỗi script ở trên. |
| 2026-12-25 | `GET /api/v1/orders/seller/stats` | nest → go | 104 | 0 | — | — | — | — | Bắt đầu SP4b lát 2, nhóm `4b2a`. Go `bf607ff`, Nest `3ed244e`, proxy ở cổng 8010. Trước HUP: smoke `4b2` thẳng Go và Nest 27/27. HUP `16:39:24 +07` chung cho cả bốn route; smoke `4b2` qua proxy 27/27, XFF `10.150.7.71`: 7 ca của bốn route `go=có`, 20 ca còn lại về Nest. Theo dõi 5 phút với 60 request không token: đều vào Go, 0 lỗi 5xx, 0 ERROR ở Go, proxy và Nest. Smoke chỉ tới 403 ở route này (tài khoản USER); số liệu của người bán do replaydiff và `TestTrading_CacheThongKeChung` chứng minh. Replaydiff 4b2 tổng 2915 cặp, 0 diff, hash `b33d3b6d10a11dc8`. |
| 2026-12-25 | `GET /api/v1/payments/providers` | nest → go | 108 | 0 | — | — | — | — | Cùng HUP `16:39:24 +07`; smoke 2/2, `go=có`. |
| 2026-12-25 | `GET /api/v1/refund-requests/me` | nest → go | 190 | 0 | — | — | — | — | Cùng HUP `16:39:24 +07`; smoke 2/2, `go=có`. Dev chưa có yêu cầu hoàn nào nên mới thấy danh sách rỗng. |
| 2026-12-25 | `GET /api/v1/webhooks/vnpay/return` | nest → go | 120 | 0 | — | — | — | — | Cùng HUP `16:39:24 +07`; smoke 1/1, `go=có`. |
| 2026-12-25 | `GET /api/v1/orders` | nest → go | 645 | 0 | — | — | — | — | SP4b lát 2, nhóm `4b2b`. Go `bf607ff`, Nest `3ed244e`, proxy cổng 8010. HUP `16:54:56 +07` chung cho cả năm route; smoke `4b2` qua proxy 27/27, XFF `10.150.7.72`: 19 ca `go=có`, 8 ca admin về Nest; `POST /orders/{id}/cancel` và `PATCH /admin/refund-requests/{id}/approve` không token vẫn về Nest. `so-doc-4b2.sh` qua proxy so với Nest: `user_000691` 451 cặp, `user_001336` 432 cặp, 0 lệch, cả 883 request vào Go. Theo dõi `16:55:17`–`17:00:17` với thêm 75 request không token: 0 lỗi 5xx, 0 ERROR ở Go, proxy và Nest; không đơn nào đổi. |
| 2026-12-25 | `GET /api/v1/orders/{id}/timeline` | nest → go | 195 | 0 | — | — | — | — | Cùng HUP `16:54:56 +07`; smoke 2/2, `go=có`; `so-doc` 392 cặp, 0 lệch. |
| 2026-12-25 | `GET /api/v1/orders/{id}` | nest → go | 195 | 0 | — | — | — | — | Cùng HUP `16:54:56 +07`; smoke 3/3, `go=có`; `so-doc` 392 cặp, 0 lệch. |
| 2026-12-25 | `GET /api/v1/payments/{id}` | nest → go | 190 | 0 | — | — | — | — | Cùng HUP `16:54:56 +07`; smoke 2/2, `go=có`. Dev chưa có payment nào nên chưa gặp dữ liệu thật. |
| 2026-12-25 | `GET /api/v1/refund-requests/{id}` | nest → go | 140 | 0 | — | — | — | — | Cùng HUP `16:54:56 +07`; smoke 2/2, `go=có`. Dev chưa có yêu cầu hoàn nào nên chưa gặp dữ liệu thật. |
| 2026-12-25 | `GET /api/v1/admin/payments` | nest → go | 605 | 0 | — | — | — | — | Nhóm cuối SP4b lát 2, `4b2c`. Go `bf607ff`, Nest `3ed244e`, proxy cổng 8010. HUP `17:17:28 +07` chung cho cả bốn route; smoke `4b2` qua proxy 27/27, XFF `10.150.7.75`, cả 27 ca `go=có`. Đăng nhập `admin@flashsale.com` một lần, so Go qua proxy với Nest: 20 cặp trên bốn route (200, 400, 404), 0 lệch; mọi danh sách rỗng vì dev chưa có payment hay yêu cầu hoàn. Theo dõi `17:17:53`–`17:23:00` với 60 request không token: 0 lỗi 5xx, 0 ERROR ở Go và proxy. Nest có 1 ERROR lúc `17:13:26`, trước HUP: tiến trình khựng khoảng 17 giây nên mất kết nối RabbitMQ, tự nối lại lúc `17:13:31`. Route ghi (`PATCH /admin/refund-requests/{id}/approve`, `/reject`, `POST /orders/{id}/refund-request`, `POST /orders/{id}/cancel`) không token vẫn về Nest. |
| 2026-12-25 | `GET /api/v1/admin/payments/{id}/transactions` | nest → go | 108 | 0 | — | — | — | — | Cùng HUP `17:17:28 +07`; smoke 2/2, ADMIN 2 cặp, 0 lệch. Dev chưa có giao dịch nào. |
| 2026-12-25 | `GET /api/v1/admin/refund-requests` | nest → go | 190 | 0 | — | — | — | — | Cùng HUP `17:17:28 +07`; smoke 2/2, ADMIN 7 cặp, 0 lệch, danh sách rỗng. |
| 2026-12-25 | `GET /api/v1/admin/refund-requests/{id}` | nest → go | 125 | 0 | — | — | — | — | Cùng HUP `17:17:28 +07`; smoke 2/2, ADMIN 2 cặp, 0 lệch. **Lát 2 xong: đủ 13 route ở Go.** |
| 2026-12-26 | `POST /api/v1/checkout/preview-discount` | nest → go | 450 | 0 | — | — | — | — | SP4b lát 3 (lõi tiền), bước 1. Go `58ad4a4`, Nest `3ed244e`, proxy cổng 8010. HUP `01:56:08 +07`. Trước HUP, smoke `4b3` thẳng vào Go (đủ `go=có`) và Nest: 13/13 mỗi bên. Sau HUP qua proxy 13/13, ba ca của route `go=có`, XFF `10.150.5.11`. |
| 2026-12-26 | `GET /api/v1/webhooks/vnpay/ipn` | nest → go | 500 | 0 | — | — | — | — | Bước 2, HUP `01:57:04 +07` chung cho ba IPN; smoke 13/13, ba ca IPN `go=có`, XFF `10.150.5.12`; chốt mục 5 của runbook đều 0. **Lượt sandbox VNPay chưa chạy** (QĐ4b-9): chủ dự án yêu cầu cắt toàn bộ lát 3 ngày 2026-12-26. Mới chứng minh giống Nest, chưa chứng minh VNPay thật nhận chữ ký. |
| 2026-12-26 | `POST /api/v1/webhooks/momo/ipn` | nest → go | 580 | 0 | — | — | — | — | Cùng HUP `01:57:04 +07`; `go=có`. Chưa có IPN MoMo thật nào: `MOMO_IPN_URL` trên dev trỏ `localhost`, MoMo không gọi tới được. |
| 2026-12-26 | `POST /api/v1/webhooks/mock/ipn` | nest → go | 525 | 0 | — | — | — | — | Cùng HUP `01:57:04 +07`; `go=có`. |
| 2026-12-26 | `POST /api/v1/payments` | nest → go | 1020 | 0 | — | — | — | — | Bước 3, HUP `01:57:09 +07`; smoke 13/13, ba ca của route `go=có`, XFF `10.150.5.13`. Vòng thật bằng cổng MOCK (dòng dưới): 2 payment `COMPLETED`, mỗi payment đúng một dòng `CHARGE` và một dòng `WEBHOOK`. |
| 2026-12-26 | `POST /api/v1/checkout` | nest → go | 580 | 0 | — | — | — | — | Bước 4, HUP `01:57:15 +07`; smoke 13/13, bốn ca của route `go=có`, XFF `10.150.5.14`. Vòng thật `scripts/vong-tien-4b3.sh` qua proxy lúc `01:57:39`–`01:57:58 +07` với `user_049991`, SKU `019ea7e9-ff44-7524-8f1e-98ff3e90d1f5`: ba đơn, gửi lại cùng khoá ra đúng nhóm cũ, hai đơn trả bằng MOCK sang `PAID`, kho giữ 0 → 3, ledger thêm 3 dòng, 3 dòng saga, outbox 3 `order.placed` và 2 `order.paid` đều `PUBLISHED`, không 5xx. **Lát 3 xong: đủ 6 route ở Go.** |
| 2026-12-26 | `PATCH /api/v1/orders/{id}/confirm` | nest → go | 335 | 0 | — | — | — | — | SP4b lát 4 (thao tác đơn), bước 1. Go `906c86b`, Nest `3ed244e`, proxy cổng 8010. HUP `03:19:47 +07`. Trước HUP, smoke `4b4` thẳng vào Go (đủ `go=có`) và Nest: 12/12 mỗi bên. Sau HUP qua proxy 12/12, ba ca của route `go=có`, XFF `10.150.5.21`; chốt mục 4 của runbook đều 0. |
| 2026-12-26 | `PATCH /api/v1/orders/{id}/ship` | nest → go | 395 | 0 | — | — | — | — | Bước 2, HUP `03:19:53 +07`; smoke 12/12, ba ca của route `go=có`, XFF `10.150.5.22`. |
| 2026-12-26 | `POST /api/v1/orders/{id}/confirm-delivered` | nest → go | 285 | 0 | — | — | — | — | Bước 3, HUP `03:19:58 +07`; smoke 12/12, ba ca của route `go=có`, XFF `10.150.5.23`. Vòng thật `scripts/vong-don-4b4.sh` qua proxy lúc `03:20:24 +07` trên đơn `01a2ae90-ddde-733f-9e78-18dbdff9c8a3` của lát 3: xác nhận, giao, nhận, mỗi bước gửi lại cùng khoá ra đúng kết quả cũ và chỉ một dòng lịch sử; đơn `DELIVERED`, version 4, có `delivered_at`; huỷ sau đó bị từ chối 400. |
| 2026-12-26 | `POST /api/v1/orders/{id}/cancel` | nest → go | 425 | 0 | — | — | — | — | Bước 4, HUP `03:20:08 +07`; smoke 12/12, ba ca của route `go=có`, XFF `10.150.5.24`. Cùng vòng thật, đơn `PAID` `01a2ae91-1c2d-76fd-8a2a-3fd1b2f8ca89`: chủ shop huỷ bị 403, người mua huỷ được; sinh đúng một yêu cầu hoàn `PENDING` của người mua (gắn payment) và một audit `refund.requested`; Nest trả kho lúc `03:20:25`, kho giữ 2 → 1; bốn sự kiện outbox `PUBLISHED`; không 5xx, 0 ERROR. **Lát 4 xong: đủ 4 route ở Go.** Yêu cầu hoàn đó do Nest duyệt tới lát 5. |
| 2026-12-26 | `POST /api/v1/orders/{id}/refund-request` | nest → go | 450 | 0 | — | — | — | — | Bước 1 của lát 5, HUP `04:53:19 +07` (chung ba route); smoke 12/12, hai ca của route `go=có`, XFF `10.150.5.31`. Vòng thật `scripts/vong-hoan-4b5.sh` qua proxy lúc `04:54:02 +07`, 14/14 bước: người mua tạo yêu cầu cho đơn `DELIVERED` `01a2ae90-ddde-733f-9e78-18dbdff9c8a3`, tạo lần hai bị 409; không 5xx, 0 ERROR. |
| 2026-12-26 | `PATCH /api/v1/refund-requests/{id}/cancel` | nest → go | 205 | 0 | — | — | — | — | Bước 1, cùng HUP; hai ca của route `go=có`. Cùng vòng thật: người mua không rút được yêu cầu của đơn đã huỷ (409 `REFUND_REQUEST_LOCKED`). Đường 200 chỉ có ở replay và test. |
| 2026-12-26 | `PATCH /api/v1/admin/refund-requests/{id}/reject` | nest → go | 260 | 0 | — | — | — | — | Bước 1, cùng HUP; hai ca của route `go=có`. Cùng vòng thật: ADMIN từ chối yêu cầu vừa tạo, đơn vẫn `DELIVERED`, `refund.rejected` `PUBLISHED`. |
| 2026-12-26 | `PATCH /api/v1/admin/refund-requests/{id}/approve` | nest → go | 780 | 0 | — | — | — | — | Bước 2, HUP `04:53:35 +07`; smoke 12/12, hai ca của route `go=có`, XFF `10.150.5.32`. Cùng vòng thật, cổng MOCK, yêu cầu `01a2aedc-a0a3-7ec3-90cf-e58b5f93c065` của đơn `CANCELLED` từ lát 4: hoàn 284324 đồng, gửi lại cùng khoá ra cùng thân, đúng một dòng `REFUND` `SUCCESS`, payment `REFUNDED`, `refund.approved` `PUBLISHED`, một audit. |
| 2026-12-26 | `POST /api/v1/admin/payments/{id}/refund` | nest → go | 920 | 0 | — | — | — | — | Bước 3, HUP `04:53:49 +07` (chung hai route); smoke 12/12, hai ca của route `go=có`, XFF `10.150.5.33`. Cùng vòng thật: hoàn lại payment vừa hoàn bị 400 `CANNOT_REFUND`. Đường 201 chỉ có ở replay và test. |
| 2026-12-26 | `PATCH /api/v1/admin/payments/{id}/refund-transactions/{txnId}/resolve` | nest → go | 610 | 0 | — | — | — | — | Bước 3, cùng HUP; hai ca của route `go=có`. Cùng vòng thật: chốt lại lượt đã `SUCCESS` bị 409 `REFUND_TXN_NOT_PENDING`. Đường 200 chỉ có ở replay và test. **Lát 5 xong, hết SP4b: Go phục vụ 114/143 route.** API hoàn của VNPay và MoMo thật chưa được thử: replay chỉ chứng minh Go gửi đúng từng byte như Nest. |
| 2026-12-26 | `GET /api/v1/flash-sale/campaigns` | nest → go | 245 | 0 | — | — | — | — | SP5 lát 1, HUP `11:32:05 +07` chung ba route. Go `7524107`, Nest `b3212fc`, proxy cổng 8010. Smoke `5l1` thẳng Go, thẳng Nest và qua proxy đều 7/7, XFF `10.150.5.13`, cả 7 ca `go=có`. Dev không có chiến dịch nào: trên dữ liệu thật chỉ so được danh sách rỗng và 400. Theo dõi tới `11:37:24` với request công khai mỗi 12 giây: không 5xx, 0 ERROR ở Go và proxy. |
| 2026-12-26 | `GET /api/v1/flash-sale/campaigns/{idOrSlug}` | nest → go | 216 | 0 | — | — | — | — | Cùng HUP và smoke. Trên dev mới gặp 404; phần có dữ liệu, gồm số suất đọc từ Redis, dựa vào replay. |
| 2026-12-26 | `GET /api/v1/products/skus/search` | nest → go | 365 | 0 | — | — | — | — | Cùng HUP và smoke. `scripts/so-doc-5l1.sh` trước khi cắt: 52 cặp trên ba route, 0 lệch, 587 dòng SKU thật; chậm nhất Go 0,96 giây, Nest 0,71 giây. **Lát 1 xong: Go phục vụ 117/143 route.** |
| 2026-12-26 | `POST /api/v1/flash-sale/campaigns` | nest → go | 930 | 0 | — | — | — | — | SP5 lát 3, HUP `18:55:10 +07` chung sáu route. Go `8d808e7`, Nest `b3212fc`, proxy cổng 8010. Smoke `5l3` thẳng Go, thẳng Nest và qua proxy đều 23/23, qua proxy XFF `10.150.5.14`, cả 23 ca `go=có`. Vòng thật `quan-tri` (`18:55:23`, sáu route) và `chien-dich` (`18:55:28`–`19:04:02`) đạt mọi bước: chiến dịch Go lên lịch mở trễ 0,01 giây, kết thúc trễ 0,03 giây. Chốt sau đó: tổng ngân sách + giữ + bán vẫn `377411|2059752`, 0 số âm, chỉ SKU seed `…000304` lệch như trước, 0 khoá `flash:*`, 0 sự kiện kẹt, mọi DLQ 0, log Go 0 request 5xx. |
| 2026-12-26 | `PATCH /api/v1/flash-sale/campaigns/{id}` | nest → go | 485 | 0 | — | — | — | — | Cùng HUP và smoke. Vòng `quan-tri`: sửa tên và hạn mức 200. |
| 2026-12-26 | `POST /api/v1/flash-sale/campaigns/{id}/items` | nest → go | 560 | 0 | — | — | — | — | Cùng HUP và smoke. Hai vòng thật: thêm SKU 201, ngân sách chuyển sang giữ chỗ đúng 5 suất. |
| 2026-12-26 | `DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}` | nest → go | 265 | 0 | — | — | — | — | Cùng HUP và smoke. Vòng `quan-tri`: xoá item 200, suất về ngân sách. |
| 2026-12-26 | `POST /api/v1/flash-sale/campaigns/{id}/schedule` | nest → go | 205 | 0 | — | — | — | — | Cùng HUP và smoke. Hai vòng thật: lên lịch 201, không xếp job BullMQ; bộ chạy lịch của Go tự nạp sẵn và mở bán. |
| 2026-12-26 | `POST /api/v1/flash-sale/campaigns/{id}/cancel` | nest → go | 205 | 0 | — | — | — | — | Cùng HUP và smoke. Vòng `quan-tri`: huỷ 201, kho về như đầu. **Lát 3 xong: Go phục vụ 123/143 route.** |
| 2026-12-29 | `POST /api/v1/flash-sale/campaigns/{id}/queue/join` | nest → go | 185 | 0 | — | — | — | — | Đợt 1, commit `8ca1591`, CI xanh. Cổng: replaydiff `5l4` với Nest `b3212fc`; smoke `5l4` trước HUP 12/12 ở Go và Nest. HUP `23:14:33 +07`, smoke qua `:8010` 12/12 (bảy ca `queue/*` `go=có`, năm ca `purchase` còn ở Nest). Vòng `mua` bằng script và vòng trình duyệt đều vào hàng 201. Lùi: đổi rule về `nest` rồi HUP. |
| 2026-12-29 | `GET /api/v1/flash-sale/campaigns/{id}/queue/position` | nest → go | 175 | 0 | — | — | — | — | Cùng HUP và smoke đợt 1. Trình duyệt: vị trí #1, hộp mua tự hiện sau khoảng 3 giây mà không tải lại trang. |
| 2026-12-29 | `POST /api/v1/flash-sale/campaigns/{id}/purchase` | nest → go | 715 | 0 | — | — | — | — | Đợt 2, commit `3b2740a`, CI xanh, HUP `23:24:21 +07`, smoke 12/12 mọi ca `go=có`. Vòng `mua`: mọi bước ĐẠT (gửi lại cùng khoá ra đúng đơn, quá hạn mức 409, đơn 1 trả MOCK sang `PAID`, đơn 2 tự huỷ sau 944 giây, DLQ 0 → 0, không 5xx). Trình duyệt (frontend `:3000` trỏ vào proxy, `user_049992`): hai đơn mỗi đơn 1 suất, không có địa chỉ và nút thanh toán (NB-186), tự huỷ sau 938 và 980 giây, chiến dịch `ENDED`, suất về ngân sách. Chốt chỉ đọc lúc `00:30 +07`: tổng kho 377411 dòng = 2059752 không đổi, 0 số âm, `sold_count` bằng số suất trong đơn chưa huỷ, outbox kẹt 0, không khoá `flash:*`, DLQ 0, log Go 0 `ERROR`. **SP5 xong: Go phục vụ 126/143 route.** |
| 2026-12-30 | `GET /api/v1/health` | nest → go | — | 0 | — | — | — | — | SP6 lát 1, đợt 1, commit `271744c`, HUP `03:46:28 +07`. Cổng: golden Nest `7919b98` cho sáu trạng thái, thân 200 khớp từng byte. Smoke `6l1` trước HUP 26/26 ở Go và Nest, sau HUP 26/26, 11 ca `go=có`. Từ đây health qua proxy nói về Go. CI lần đầu đỏ vì ca test MoMo tự chiếm lại cổng vừa đóng (sửa ở `d82df40`), chạy lại xanh rồi mới cắt. |
| 2026-12-30 | `GET /api/v1/health/live` | nest → go | — | 0 | — | — | — | — | Như trên. |
| 2026-12-30 | `GET /api/v1/health/ready` | nest → go | — | 0 | — | — | — | — | Như trên. |
| 2026-12-30 | `GET /api/v1/shops/me` | nest → go | 105 | 0 | — | — | — | — | Đợt 1, replaydiff `6l1`. Lùi bằng cách đổi `mode`, không xoá rule (rule đứng trước `shops/{id}`). |
| 2026-12-30 | `GET /api/v1/vouchers/my` | nest → go | 130 | 0 | — | — | — | — | Đợt 1. Lùi như `shops/me`. |
| 2026-12-30 | `GET /api/v1/admin/search/dlq/size` | nest → go | 108 | 0 | — | — | — | — | Đợt 1. |
| 2026-12-30 | `POST /api/v1/admin/search/dlq/replay` | nest → go | 120 | 0 | — | — | — | — | Đợt 2, commit `01d81e8`, HUP `03:46:38 +07`, smoke 26/26, 25 ca `go=có`. Chưa phát lại tin thật trên dev: mục 5 runbook để chủ dự án chạy. |
| 2026-12-30 | `POST /api/v1/admin/search/reindex` | nest → go | 235 | 0 | — | — | — | — | Đợt 2. Chưa reindex thật trên dev (cùng lý do). Mỗi lúc một lượt (NB-192). |
| 2026-12-30 | `POST /api/v1/admin/product-view/{id}/rebuild` | nest → go | 195 | 0 | — | — | — | — | Đợt 2. |
| 2026-12-30 | `POST /api/v1/admin/product-view/_rebuild-all` | nest → go | 290 | 0 | — | — | — | — | Đợt 2. Smoke có gọi với `batchSize: 0`, không dựng lại sản phẩm nào. |
| 2026-12-30 | `GET /api/v1/metrics` | nest → go | — | 0 | — | — | — | — | Đợt 3, commit `d79760f`, HUP `03:46:48 +07`, smoke 26/26, mọi ca `go=có`; ba rule cảnh báo đã qua `promtool test rules`. Prometheus của dev đang tắt nên chưa kiểm target `flash-sale-api-go`. Số đo của Nest xem ở `:8100`. |
| 2026-12-30 | `GET /socket.io/` | nest → go | — | 0 | — | — | — | — | SP6 lát 3, commit `8a0fb22`, CI xanh, HUP `03:53:02 +07`. Cổng: `TestKichBanSocket` (17 ca, bốn tổ hợp máy chủ và bên phát), bài tải 2.000 kết nối, diễn tập với tiến trình thật (runbook mục 7). `smoke-socket.mjs` trước HUP 8/8 ở Go, Nest và qua proxy; sau HUP 8/8 qua `:8010`, giữ kết nối 60 giây. Kết nối đang mở ở lại Nest tới khi client nối lại. Chưa kiểm bằng trình duyệt và chưa có chiến dịch thật đi qua. Lùi: đổi rule về `nest` rồi HUP. |
| 2026-12-30 | `GET /api/v1/notifications` | nest → go | 620 | 0 | — | — | — | — | SP6 lát 2, cả sáu route một lần HUP, commit `ec55d69`, CI xanh, HUP `04:03:34 +07`. Cổng: replaydiff `6l2` với Nest `7919b98`, 2190 cặp. Smoke `6l2` trước HUP 16/16 ở Go và Nest, sau HUP 16/16 mọi ca `go=có`. Lùi: đổi sáu rule về `nest` rồi HUP, không phụ thuộc worker. |
| 2026-12-30 | `GET /api/v1/notifications/unread-count` | nest → go | 110 | 0 | — | — | — | — | Như trên. |
| 2026-12-30 | `PATCH /api/v1/notifications/read-all` | nest → go | 120 | 0 | — | — | — | — | Như trên. |
| 2026-12-30 | `PATCH /api/v1/notifications/{id}/read` | nest → go | 525 | 0 | — | — | — | — | Như trên. |
| 2026-12-30 | `GET /api/v1/me/notification-preferences` | nest → go | 110 | 0 | — | — | — | — | Như trên. |
| 2026-12-30 | `PATCH /api/v1/me/notification-preferences` | nest → go | 705 | 0 | — | — | — | — | Như trên. |
| 2026-12-30 | `*` | nest → go | — | — | — | — | — | — | Commit `c44a1f1`, lên dev cùng `7512771` (chỉ thêm một file test), CI của `7512771` xanh; HUP `04:26:28 +07`. `kiemcat` báo đã cắt hết trước khi đổi. Sau HUP, qua proxy: `/api/docs` 404 (ID-071), `/khong-co` và `//api/v1/products` 404 đúng thân, preflight 204, ba route thông báo 401; smoke `3c` 27/27, `3e` 21/21, `4b1` 16/16, `4b3` 13/13, `5l4` 12/12, `6l1` 26/26, `6l2` 16/16, socket đạt hết. Không 5xx; 3 dòng `ERROR` là ca webhook sai chữ ký của smoke `4b3`. Lượt smoke đầu chạy bảy lát cùng lúc nên `3e` và `4b1` trượt 401: mỗi tài khoản chỉ giữ 5 phiên, phiên cũ nhất bị đá; chạy lần lượt thì đạt. Bộ đếm của Nest không tăng dòng nào (mốc `bin/logs/nest-dem.T0`). **Nest vẫn chạy**: sau ≥ 24 giờ, tức từ `2026-12-31 04:27 +07`, đọc lại bộ đếm (runbook lát 4 mục 3.4) rồi mới dừng. Lùi: đổi `*` về `nest`, HUP. |

## Lát 3b — feature flags admin và bootstrap

Trạng thái cấu hình lát 3b: cả sáu route admin feature flags và bootstrap trong `routes.yaml` đều ở `mode: go`. Mỗi route được cắt bằng PR riêng theo thứ tự POST → PATCH → DELETE → GET list → GET name → bootstrap; bằng chứng CI, HUP, smoke và kiểm dữ liệu live ghi tại PR cắt tương ứng trong bảng trên. GET admin kiểm bằng replaydiff offline, không shadow có token ADMIN trên dev (QĐ3b-5). ID-039 và nguy cơ #5 bên dưới vẫn áp dụng; readiness 503 có từ trước chưa được xử lý trong lát này.

Cổng trước cắt, dùng Node v24.15.0. Sau khi nạp env local (không in secret), ghi đè các cờ dưới để không chạy bộ auth xuyên dev cũ và không ghi Redis DB0:

```sh
export RUN_CROSS_BACKEND=0
export FEATURE_FLAGS_PUBSUB_CHANNEL="ks3b-runbook-$(openssl rand -hex 6)"
GOFLAGS=-p=1 make lint test test-int
RUN_REPLAYDIFF=1 go test -count=1 ./cmd/api -run 'TestReplaydiff_3(a|b)' -v
RUN_AUTHDIFF=1 go test -count=1 ./cmd/api -run 'TestAuthdiff_2(a|b|c)' -v
node scripts/probe/p-offline.mjs --module feature-flags --kiem-golden
go test ./cmd/api -run 'TestGoldenOffline|TestFeatureFlag_Go|TestHopDongRouteGuard_KhopNest' -count=1
go test -race -count=3 ./internal/featureflag
```

Giữ REDIS_DB theo môi trường dev (khác 15) để testredis kiểm tra DB15 thực sự tách biệt; helper test tự chọn DB15, không đặt REDIS_DB=15 trong env.

Probe và test luôn dùng database `schema_selftest_<12 hex>`, Redis DB15 và kênh `ks3b-…` riêng; không publish kênh mặc định. `--phuc-vu` phải được cấp kênh thử rõ ràng. `TestFeatureFlag_GoGhiXoaL1Nest` cùng ca đối chứng khác kênh là điều kiện cắt POST (QĐ3b-1); race phải đúng một update thành công và một 409, hoặc một create 201 và một 500.

Smoke route ghi trước/sau HUP: không token ⇒ 401; USER thiếu CSRF ⇒ 403 CSRF; USER có CSRF ⇒ 403 Permission. Smoke GET admin: không token ⇒ 401, USER ⇒ 403. Không gửi request ADMIN lên dev. Bootstrap smoke ẩn danh qua proxy :8000, so flags với Nest :8100 trước HUP. Sau mỗi HUP kiểm proxy đã nạp route và request đến Go; rollback bằng một PR đổi route về Nest.

Nguy cơ #5: từ lúc cắt POST feature flags, **Go là người publish** invalidate cho mọi lần Go ghi (`HDEL` rồi `PUBLISH` đúng byte); Nest tiếp tục subscribe để xoá L1. Hai backend phải cùng `FEATURE_FLAGS_PUBSUB_CHANNEL` ở môi trường triển khai. PUBLISH lỗi ⇒ 500 dù DB và audit đã ghi, HDEL lỗi chỉ warn (NB-075 và spec §9.4); kiểm tra trạng thái trước khi thử lại mutation.

## Worker SP4a

Cắt worker chạy ngầm (bật `GO_WORKERS_ON` bên Go trước, rồi `NEST_WORKERS_OFF` bên Nest) theo `docs/runbook-cat-sp4a.md`, mỗi worker một dòng, rollback cũng một dòng (runbook mục 4).

| Ngày | Worker | Commit Go | Chiều | Quan sát |
|---|---|---|---|---|
| 2026-12-21 | `search-popular` | `b177f97` | nest → go | Go bật trước lúc `19:42:12 +07` ngày 2026-12-20; Nest khởi động với `NEST_WORKERS_OFF=search-popular` sau lúc `19:42:49 +07`. Sau khi khôi phục hạ tầng không xoá volume, P1–P4 đạt; P5 không kích hoạt vì không restart tiến trình trong lần cắt này. Mốc `01:28:45 +07`: key v1 vắng, 6 DLQ đều 0. Tại chu kỳ `02:00:20 +07`: Go log đúng một `Refreshed 0 popular searches`, Nest 0 dòng cùng phút; `search:popular:v1:top20=[]`, TTL 3579; readiness Go/Nest 200/200; 6 DLQ trước/sau đều 0; log lỗi worker 0 và `search_popular_refresh_errors_total=0`. |
| 2026-12-21 | `idempotency-cleanup` | `b177f97` | nest → go | Go bật full worker lúc `02:23:10 +07`, Nest khởi động với cờ off lúc `02:23:39 +07`; P1–P4/env parity đạt, P5 hai tiến trình drain trong 2 s. Cổng cũ 30 cặp/6 biến thể, 0 diff. Quan sát ngay sau cắt `02:24:08 +07`: scheduler Go trỏ nhịp kế `03:00 +07`, `expires_at < NOW()` = 0, readiness Go/Nest 200/200, 6 DLQ = 0, không ERROR worker. Chủ dự án yêu cầu bỏ thời gian chờ nhịp kế nên cắt theo trạng thái scheduler + cổng offline, không chờ tới 03:00. |
| 2026-12-21 | `outbox-cleanup` | `b177f97` | nest → go | Go bật trước, Nest off sau cùng mốc `02:23:10/02:23:39 +07`; cổng 30 cặp/6 biến thể, 0 diff. Ngay sau cắt: scheduler Go có nhịp kế `03:00 +07`, outbox `PUBLISHED` cũ hơn 7 ngày = 0, readiness 200/200, DLQ = 0 và không ERROR worker. |
| 2026-12-21 | `search-log-partition` | `b177f97` | nest → go | Go bật trước, Nest off sau cùng mốc `02:23:10/02:23:39 +07`, ngoài cửa sổ rủi ro cuối/tháng đầu. Cổng 80 cặp/16 biến thể, 0 diff; scheduler kế `2027-01-01T01:00:00+07:00`. Kiểm RED lúc `02:29 UTC`: parent là `RANGE(created_at)`, chỉ có `search_log_2026_10`, không default; INSERT tháng UTC `2026-12` trả đúng SQLSTATE `23514` `no partition ... found for row`, transaction probe rollback. Sau khi chủ dự án yêu cầu xử lý ngay, một transaction tạo `search_log_2026_12` `[2026-12-01,2027-01-01)` và `search_log_2027_01` `[2027-01-01,2027-02-01)`; DDL lỗi sẽ rollback cả hai. GREEN: hai INSERT probe route đúng từng `tableoid`, query/SELECT thấy đúng một dòng trong transaction rồi `ROLLBACK`; ngoài transaction còn 0 probe và số dữ liệu gốc vẫn 258. Mỗi partition mới có đủ 3 index con của parent; `pg_inherits` có 3 partition, readiness 200/200, không ERROR worker. |
| 2026-12-21 | `review-aggregation` | `b177f97` | nest → go | Go bật bốn consumer trước, Nest tắt sau cùng mốc `02:23:10/02:23:39 +07`; cổng 355 cặp/71 biến thể, 0 diff. Bốn queue review đều `go=1 nest=0`, `messages=ready=unacked=0`, `review.events.dlq=0`; `processed_events` trong cửa sổ cắt chưa tăng vì không có event mới, readiness 200/200, không ERROR consumer. |
| 2026-12-21 | `product-view` | `b177f97` | nest → go | Go bật chín consumer trước, Nest tắt sau cùng mốc `02:23:10/02:23:39 +07`; cổng 545 cặp/109 biến thể, 0 diff. Chín queue product/view/flash/inventory đều `go=1 nest=0`, `messages=ready=unacked=0`, bốn DLX liên quan cùng DLQ = 0; outbox `product-view.updated` và `processed_events` chưa tăng vì không có event mới, readiness 200/200, không ERROR consumer. |
| 2026-12-21 | `search-sync` | `b177f97` | nest → go | Go bật trước, Nest tắt sau cùng mốc `02:23:10/02:23:39 +07`; cổng 160 + 30 cặp (ES thật), 38 biến thể, 0 diff; ES/default timeout-retry parity đạt. Queue `search.sync.product-view` = `go=1 nest=0`, `ready/unacked=0`, `product-view.events.dlq=0`, ES green một node, breaker `es-bulk-index=0`, `processed_events` chưa tăng vì không có event mới, readiness 200/200, không ERROR worker. |
| 2026-12-21 | `search-category-moved` | `b177f97` | nest → go | Go bật trước, Nest tắt sau cùng mốc `02:23:10/02:23:39 +07`; R1 đã có trong binary, cổng 155 cặp/31 biến thể, 0 diff. Queue `search.sync.category-moved` = `go=1 nest=0`, `ready/unacked=0`, `search.sync.product.dlq=0`; không có `category.moved` outbox hay `processed_events` mới trong cửa sổ cắt vì chưa có move category, breaker `es-bulk-index=0`, readiness 200/200, không ERROR worker. |
| 2026-12-21 | `outbox-publisher` | `b177f97` | nest → go | Go bật publisher trước, Nest tắt sau cùng mốc `02:23:10/02:23:39 +07`; cổng 104 cặp/13 biến thể, 0 diff. Broker không có mem/disk alarm, timeout/error-threshold parity qua mặc định 2000/30; breaker `rabbitmq-publish=0`; `PENDING` đến hạn > 1 phút = 0, `FAILED` = 0, downstream queues rỗng và 6 DLQ = 0, readiness 200/200, không ERROR publisher. Chủ dự án đã chấp nhận vận hành alarm theo runbook cho lần cắt này. |
| 2026-12-21 | `file-gc` | `b177f97` | nest → go | Worker cuối. Go bật trước, Nest tắt sau cùng mốc `02:23:10/02:23:39 +07`; cổng 60 cặp/12 biến thể, 0 diff. Chủ dự án đã cho phép xoá thật MinIO dev, không xoá volume; `MINIO_*` parity và DNS host đạt, ES/PG/Redis up. Ngay sau cắt, workset PENDING quá 1 giờ/FAILED quá 24 giờ/orphan quá 24 giờ đều 0, khoá Redis `cron:file-garbage-collector` TTL `-2`, scheduler kế `03:00 +07`, readiness 200/200, không ERROR worker — vì không có dòng eligible nên không object nào bị xoá. |
| 2026-12-26 | `payment-expiry` | `58ad4a4` | nest → go | Dev đang tắt hẳn nên không có lúc hai bên cùng chạy: Go lên trước với đủ 12 worker (`01:55:03 +07`), Nest lên sau với `NEST_WORKERS_OFF` đã thêm tên này (`01:55:05 +07`). Cổng 60 cặp/12 biến thể, 0 diff. Trước khi bật dev không có payment nào. |
| 2026-12-26 | `order-expiry` | `58ad4a4` | nest → go | Cùng hai mốc `01:55:03`/`01:55:05 +07`. Cổng 55 cặp/11 biến thể, 0 diff. Đơn thử không trả tiền, đặt `01:57:58 +07`, bị huỷ ở nhịp `02:14:00 +07` (log Go `Order expiry tick`, `cancelled: 1`), lịch sử ghi `SYSTEM`, `auto-cancel-timeout`; outbox `order.cancelled` `PUBLISHED`, consumer `stock-reservation` của Nest trả kho lúc `02:14:01`: kho giữ 3 → 2, ledger thêm một dòng `RELEASE`. |
| 2026-12-26 | `order-auto-complete` | `906c86b` | nest → go | Go bật trước cùng lần deploy (`03:19:28 +07`, đủ 13 worker), Nest khởi động lại với `NEST_WORKERS_OFF` đã thêm tên này (`03:20:06 +07`); giữa hai mốc khoá Redis chung loại trừ nhau, và không có nhịp giờ nào rơi vào đó. Cổng 65 cặp/13 biến thể, 0 diff. Dev chưa có đơn nào đủ điều kiện: 50.143 đơn `DELIVERED` cũ đều thiếu `delivered_at` (NB-148); đơn thật đầu tiên là đơn của vòng thử, đủ 7 ngày vào 2027-01-02 `03:20 +07`. |
| 2026-12-26 | `stock-reservation` | `f135d9d` | nest → go | Go nhận thêm lúc `14:42:53 +07` (`go=1 nest=1`), Nest nhả lúc `14:43:08 +07` (`go=1 nest=0`). Đơn thường thật (`scripts/vong-chien-dich-5l2.mjs don`) đặt rồi huỷ lúc `14:43:19 +07`: hàng về kho sau 1,3 giây, đúng một dòng `RELEASE`, một `processed_events`. Consumer thông báo của Nest xử lý sự kiện nhưng không tìm được người nhận, như mọi đơn trước đó (NB-170). Cổng 605 cặp (chung với `flash-sale`), 0 diff. Ngay sau cắt: 0 đơn huỷ thiếu dòng trả kho, 0 số kho vô lý, `orders.dlq` và sáu DLQ kia đều 0. |
| 2026-12-26 | `flash-sale` | `f135d9d` | nest → go | Nest nhả lúc `14:43:08`, Go nhận lúc `14:43:09 +07`, không có chiến dịch nào hẹn hay đang mở. Chiến dịch thật 5 suất trên dev (`scripts/vong-chien-dich-5l2.mjs chien-dich`, `14:51:51`–`15:00:24 +07`): mọi bước đạt. Mở bán trễ 3 ms, kết thúc trễ 39 ms so với giờ hẹn; ba người vào phòng chờ, mỗi người được gọi đúng một lần sau tối đa 10 giây; mua, huỷ lúc đang bán và huỷ sau khi kết thúc đều trả suất đúng chỗ; danh sách và chi tiết của Go với Nest giống từng byte lúc đang bán. Kho của SKU về đúng số ban đầu, không còn khoá `flash:*`, DLQ đều 0, không 5xx. Để lại chiến dịch `01a2b155-aaef-70a7-a961-928348f24ff5` (`ENDED`) và hai đơn `CANCELLED`. |
| 2026-12-26 | `flash-sale-metrics` | `f135d9d` | nest → go | Cùng hai mốc với `flash-sale`. Nhịp 30 giây chạy, không cảnh báo. Trong chiến dịch thử, `/metrics` ra đúng 4 suất còn lại; số này còn ở đó sau khi chiến dịch kết thúc (NB-168). |

## SP4b

Lát 0 không cắt route hay worker nào: đưa bản Nest đã sửa lỗi tiền và Go đi kèm lên dev cùng một đợt (`docs/runbook-sp4b-lat0.md`). Các lát sau ghi route vào bảng ở mục "Bảng" như SP3.

| Ngày | Việc | Nest | Go | Quan sát |
|---|---|---|---|---|
| 2026-12-25 | lát 0 deploy | `3ed244e` | `6a9379f` | Hạ tầng dev đang tắt nên bật lại 6 container cũ bằng `docker compose start`, không tạo lại, không đụng volume. Nest cài theo lockfile mới, build lại; Go và proxy build từ master. Lên lúc `10:02:49`–`10:02:52 +07`, cờ `NEST_WORKERS_OFF`/`GO_WORKERS_ON` giữ nguyên 10 worker SP4a. **3.2** log boot chèn đúng 2 quyền; DB và Redis: ADMIN có `payment:read-all`, USER có `order:update`, USER và SELLER không có `payment:read-all`. **3.3** `GET /admin/payments`: USER 403, ADMIN 200; `GET /payments/providers` đủ VNPAY, MOMO, MOCK; huỷ đơn không tồn tại trả 400 thiếu Idempotency-Key, không còn 403. **3.4** SKU `price: 1000.5` ⇒ 400 ở cả Go và Nest, thân lỗi bằng nhau (bỏ `correlationId`); dùng ADMIN thay SELLER vì 4 SELLER trên dev là dòng seed không đăng nhập được, không ghi DB. **3.5** 1 dòng lẻ: SKU `5b1b0000-0000-7000-8000-000000000304` giá `120000.5` (từ `scripts/seed-sp1b.sql`), không nằm trong giỏ nào, **chưa xử lý, phải xong trước lát 3**. **3.6** đủ 4 dòng HELP/TYPE của hai metric mới; hai repo không có alert nào khớp chữ `AUTO_REFUND_NEEDED`. **3.7** smoke 145/145 (3c 27, 3d1 9, 3d2 21, 3e 21, 3f 37, 3g 30) với `user_049992`–`user_049997`, chỉ 2 ca `/vouchers/my` `go=KHÔNG` đúng như rule `nest`. Tới `10:09 +07`: `/health/ready` 200 ở 8000/8100/8180, 0 ERROR trong log Nest, Go và proxy; lúc `10:05` mọi queue 0 message. |
| 2026-12-25 | lát 1 deploy Go | `3ed244e` | `b9779c2` | Chỉ thay Go api: dừng `13:28:26`, lên lại `13:28:27 +07`, đủ 10 worker SP4a; Nest và proxy không khởi động lại. Binary cũ giữ ở `bin/api.6a9379f`. Trước đó, một lệnh `go run ./cmd/api` gõ thừa đã khởi động api thứ hai kèm worker khoảng 0,4 giây lúc `13:27:53 +07` rồi tự thoát (nhiều khả năng vì cổng 8180 bận). Kiểm sau đó: không advisory lock, không transaction treo, outbox PENDING 0, mọi queue 0 message, không dòng audit mới. Route của lát 1 ở mục "Bảng". |
| 2026-12-25 | lát 2 deploy Go | `3ed244e` | `bf607ff` | CI xanh cả ba job trước khi deploy. Proxy, Go và Nest đã tắt êm bằng SIGTERM từ `14:33:40 +07`, nên lần này chỉ bật lại Go: chạy `16:09:09`, sẵn sàng `16:09:10 +07`, đủ 10 worker SP4a khớp `GO_WORKERS_ON`. Binary và log cũ giữ ở `bin/api.b9779c2`, `bin/logs/go-api.b9779c2.log`. Gọi thẳng `:8180` không token: `/orders`, `/orders/seller/stats`, `/payments/providers`, `/refund-requests/me`, `/admin/payments`, `/admin/refund-requests` ra 401, `/webhooks/vnpay/return` ra 200; 24 queue 0 message, 0 ERROR. Nest `3ed244e` bật lại `16:13:57 +07`, ready 200 trước `16:14:55`. Smoke `4b2` thẳng vào Go (đủ `go=có`) và Nest: 27/27 mỗi bên. `so-doc-4b2.sh` so Go với Nest trên dữ liệu dev: `user_000691` 200 đơn, 451 cặp, 0 lệch; `user_001336` 192 đơn, 432 cặp, 0 lệch. Proxy bật lại `16:28:02 +07` ở cổng **8010** (`PROXY_PORT=8010` lúc chạy, không ghi vào `.env`) vì cổng 8000 do dự án khác giữ; `routes.yaml` không đổi. Qua proxy: `/categories/tree`, `/products`, `/cart*` vào Go, 13 route lát 2 vẫn về Nest; smoke `4b2` 27/27, cả 27 ca `go=KHÔNG`. Chừng nào proxy còn ở 8010 thì tìm pid để HUP theo cổng 8010, **không** theo 8000. Các route cắt sau đó ghi ở mục "Bảng". |
| 2026-12-26 | lát 3 deploy Go | `3ed244e` | `58ad4a4` | CI xanh cả ba job trước khi deploy. Dev tắt từ `17:57 +07` ngày 2026-12-25; bật lại container cũ bằng `docker start`, không tạo lại, không đụng volume. 17 biến cổng thanh toán chép từ `.env` của Nest sang `.env` của Go, so sau khi nạp bằng shell: khớp 17/17 (bản cũ ở `.env.truoc-4b3`). Go ready `01:55:03`, Nest ready `01:55:05`, proxy cổng **8010** lúc `01:55:05 +07` (cổng 8000 vẫn do dự án khác giữ). Binary cũ giữ ở `bin/api.bf607ff`. Bản build đầu lấy từ git worktree nên không có dấu commit, đã thay sau chưa đầy một phút bằng bản build từ clone. Trước khi cắt: 0 payment, 0 đơn `PENDING`, 0 outbox treo. |
| 2026-12-26 | lát 4 deploy Go | `3ed244e` | `906c86b` | CI xanh cả ba job trước khi deploy. Chỉ thay Go api: ready `03:19:28 +07`, vcs `modified=false`. Kèm hai bản gia cố: mọi lần lấy kết nối của pool chờ tối đa 10 s như Nest, và panic trong hẹn giờ mock không làm sập tiến trình. Binary và log cũ giữ ở `bin/api.58ad4a4`, `bin/logs/go-api.58ad4a4.log`. Lùi binary về bản cũ phải bỏ `order-auto-complete` khỏi `GO_WORKERS_ON` trước (runbook lát 4 mục 5). |
| 2026-12-26 | lát 5 deploy Go | `3ed244e` | `f13f4fe` | CI xanh cả ba job trước khi deploy; job `integration` đỏ lượt đầu ở `TestDoTaiListing_Do_LayMauQuaDockerGia` (đếm mẫu theo đồng hồ tường, đồng hồ máy CI bị chỉnh), chạy lại xanh. Ba biến `VNPAY_API_URL`, `VNPAY_API_TIMEOUT_MS`, `MOMO_REFUND_ENDPOINT` chép từ `.env` của Nest, khớp 3/3 (bản cũ ở `.env.truoc-4b5`). Chỉ thay Go api: ready `04:53:03 +07`, 13 worker, vcs `modified=false`. Binary và log cũ giữ ở `bin/api.906c86b`, `bin/logs/go-api.906c86b.log`. Smoke `4b5` thẳng `:8180` và `:8100` đều 12/12. |

## SP5

Lát 0 không cắt route hay worker nào: chỉ đưa bản Nest đã sửa flash sale lên dev (`docs/runbook-sp5-lat0.md`).

| Ngày | Việc | Nest | Go | Quan sát |
|---|---|---|---|---|
| 2026-12-26 | lát 0 deploy | `b3212fc` | `f13f4fe` (không đổi) | CI Nest xanh cả ba workflow trước khi deploy. Trước deploy: 0 chiến dịch, mọi queue 0 message, outbox treo 0. Bản build mới chỉ khác bản cũ ở file của ba commit. Dừng Nest cũ rồi bật bản mới, sẵn sàng `09:58:03 +07`, gián đoạn 6,2 giây; `NEST_WORKERS_OFF` giữ nguyên 13 tên. Sau deploy: 0 ERROR lúc boot và trong vài phút sau, ba consumer của Nest nối lại đủ, 0 khoá `flash:*`. Qua proxy 8010: danh sách chiến dịch 200, chiến dịch không có 404, tìm SKU không token 401, route đã cắt sang Go 200. Bản lùi ở `bin/nest-dist.3ed244e`. Phần khoá kho chưa thử được trên dev vì không có chiến dịch nào; dựa vào 15 ca `flash-sale-races.int-spec.ts`. |
| 2026-12-26 | lát 1 deploy Go | `b3212fc` | `7524107` | CI xanh cả ba job trước khi deploy. Chỉ thay Go api: ready `11:31:19 +07`, gián đoạn 1,2 giây, đủ 13 worker, vcs `modified=false`. Không đổi biến env. Binary và log cũ giữ ở `bin/api.f13f4fe`, `bin/logs/go-api.f13f4fe.log`. Route của lát 1 ở mục "Bảng". Chín route quản trị và mua hàng cùng tiền tố vẫn ở Nest. |
| 2026-12-26 | lát 2 deploy Go | `b3212fc` | `f135d9d` | Dev tắt từ `13:27:08 +07` khi phiên T3 Code đóng (systemd dừng cả scope của phiên, kể cả tiến trình đã `setsid`); bật lại `14:34:22 +07` với bản cũ, từ nay mỗi tiến trình một unit riêng: `flashsale-nest`, `flashsale-go`, `flashsale-proxy`. CI xanh cả ba job rồi mới thay Go: ready `14:42:51 +07`, vcs `modified=false`, broker có thêm `orders.dlq` (ID-048). Cắt ba worker ở mục "Worker SP4a"; giờ Go chạy đủ 16 worker, Nest tắt cả 16. Bản lùi: `bin/api.7524107`, `.env.truoc-5l2`, `bin/nest-env.truoc-5l2`. |
| 2026-12-26 | lát 3 deploy Go | `b3212fc` | `8d808e7` | CI xanh cả ba job trước khi deploy. Chỉ thay Go api: dừng `18:48:02.047`, lắng nghe lại `18:48:02.357 +07`, đủ 16 worker, vcs `modified=false`, không đổi biến env. Bản lùi: `bin/api.f135d9d`, `bin/logs/go-api.f135d9d.log`. Commit cắt `7266ee2`; route ở mục "Bảng". Lùi route: đổi sáu rule về `nest` rồi HUP, khi worker `flash-sale` còn ở Go. Để lại trên dev: một chiến dịch `CANCELLED`, một `ENDED`, hai đơn `CANCELLED` của vòng thử. Ba route mua hàng cùng tiền tố vẫn ở Nest. |
| 2026-12-29 | lát 4 deploy Go | `b3212fc` | `474ea59` | Dev tắt từ 2026-12-27; bật lại năm container bằng `docker start`, rồi Nest, Go api (ready `23:04:18 +07`, vcs `modified=false`, không đổi biến env) và proxy. Đĩa 64% (lúc soạn runbook là 95%). Bản lùi: `bin/api.8d808e7`, `bin/logs/go-api.8d808e7.log`; đổi ba rule về `nest` trước khi lùi binary. Để lại trên dev: hai chiến dịch `ENDED`; một đơn `PAID` kèm payment MOCK và **một suất bán thật** của SKU `019ea7e9-ff44-7524-8f1e-98ff3e90d1f5` (ngân sách 24 → 23, đã bán 1); ba đơn `CANCELLED`. |
| 2026-12-30 | SP6 lát 0 deploy | `7919b98` | `474ea59` (không đổi) | CI Nest xanh cả ba workflow trước khi deploy. Trước deploy: 0 chiến dịch, mọi queue 0 message. Chạy migration `20261229180634_sp6_email_queue_columns` (hai cột nullable) rồi mới build và bật lại Nest, sẵn sàng `02:01:31 +07`; `NEST_WORKERS_OFF` giữ nguyên 16 tên. Sau deploy: 0 ERROR lúc boot, hai hàng đợi thông báo mỗi cái vẫn 1 consumer, ba route thông báo không token trả 401 cả ở 8100 lẫn qua proxy 8010. Bản lùi: `bin/nest-dist.b3212fc`. |
| 2026-12-30 | SP6 lát 1 deploy | `7919b98` | `2753ddb` | CI xanh cả ba job trước khi thay. Chỉ thay Go api, ready `03:32:49 +07`, vcs `modified=false`, không đổi biến env, không đổi worker. Ba metric cảnh báo có sẵn chuỗi ở 0. Bản lùi: `bin/api.474ea59`, `bin/logs/go-api.474ea59.log`; đổi năm rule `admin/…` về `nest` trước khi lùi binary. |
| 2026-12-30 | SP6 lát 3 deploy | `7919b98` | `d82df40` | CI xanh cả ba job trước khi thay. Chỉ thay Go api, ready `03:47:21 +07`, vcs `modified=false`, không đổi biến env. Go nghe Redis Pub/Sub từ lúc boot. Bản lùi: `bin/api.2753ddb`, `bin/logs/go-api.2753ddb.log`; đổi rule `GET /socket.io/` về `nest` trước khi lùi binary. |
| 2026-12-30 | SP6 lát 2 deploy và cắt worker thông báo | `7919b98` | `42207b4` | CI xanh cả ba job trước khi thay. Bật lại container có sẵn `flash-sale-mailpit`; `.env` của Go thêm `MAIL_FROM`, `SMTP_*`. Go ready `04:03:29 +07`, vcs `modified=false`. Worker theo thứ tự **Nest nhả trước** (đảo so với bản đầu spec §6, xem runbook mục 5): khai binding `flash-sale.order.placed`, mốc `21:03:54Z`, hàng đợi và outbox cạn; `notification-dispatch` vào `NEST_WORKERS_OFF` (17 tên), Nest sẵn sàng `04:04:06`, 0 consumer; `notification-email`, `notification-dispatch` vào `GO_WORKERS_ON` (18 tên), Go sẵn sàng `04:04:10`, mỗi hàng đợi 1 consumer. Sau đó: 0 sự kiện đơn hàng sót, BullMQ email của Nest rỗng, DLQ 0, 0 `ERROR`. Chưa chạy vòng đơn thật (runbook mục 6). Bản lùi: `bin/api.d82df40`, `.env.truoc-6l2`, `bin/nest-env.truoc-6l2`. |
| 2026-12-30 | SP6 lát 4 deploy | `7919b98` | `3c0947e` | CI xanh cả ba job trước khi thay. Thay cả Go api lẫn `shadowproxy`, ready `04:16:49 +07`, vcs `modified=false`, không đổi biến env, không đổi worker. Từ bản này Go tự đồng bộ quyền, gieo cờ và tạo index lúc boot: 63 quyền, 103 gán quyền, 5 cờ trước và sau như nhau, cờ không đổi giá trị. Bản lùi: `bin/api.42207b4`, `bin/shadowproxy.truoc-tat-nest`; đổi `*` về `nest` trước khi lùi binary. |
