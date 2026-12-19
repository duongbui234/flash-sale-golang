# Ignore list của shadow differ

Mỗi đường JSON bỏ qua khi so sánh **phải** có một dòng ở đây kèm lý do.
Danh sách này là chỗ dễ nhất để âm thầm che một lỗi thật — giữ nó ngắn, và
coi việc thêm một dòng vào đây là một QUYẾT ĐỊNH cần lý do bằng văn bản, chứ
không phải một lối tắt khi differ "kêu quá nhiều".

Đường dẫn dùng chấm nối field (`data.serverTime`), chỉ số mảng dùng
`data.items[0].id`. Đối chiếu với danh sách truyền vào
`proxy.NewDiffer(out, ignore)` trong `cmd/shadowproxy/main.go`.

| Đường | Lý do | Thêm ngày |
|---|---|---|
| _(chưa có)_ | | |

Danh sách đang **rỗng**. Đây là điểm khởi đầu cố ý (task-21) — chưa route
nào cần một ngoại lệ, và không nên thêm ngoại lệ nào trước khi thực sự thấy
một trường hợp cụ thể đòi hỏi nó (ví dụ: một trường server-generated không
thể tái lập bit-for-bit giữa hai backend, tương tự cách `serverTime` được
dùng làm ví dụ minh hoạ trong test).

## Header — differ sống KHÔNG so header

Khác với ignore list ở trên (áp dụng cho đường trong JSON body),
`JSONDiffer.Compare` không so sánh header NestJS/Go ở bất kỳ mức nào — đây
không phải một khoảng trống cần lấp bằng ignore list mà là một quyết định
thiết kế, lý do:

1. **Tập header "đáng so" đã có nơi khác kiểm.** Header bảo mật cố định
   (CSP, HSTS, X-Frame-Options, ...) đã được so với golden ở
   `test/contract/` (Task 8/17) — differ sống không cần lặp lại việc đó.
2. **Phần còn lại đúng là tập volatile mà `scripts/capture-golden.sh` đã
   phải lọc ra khi chụp golden** — `date`, `content-length`, `etag`,
   `x-correlation-id`, `set-cookie` (phần ngẫu nhiên), `connection`,
   `keep-alive`, `x-ratelimit-remaining`, `x-ratelimit-reset`,
   `retry-after`. Ở differ sống, vấn đề này còn nặng hơn: mỗi request thật
   sinh một correlation ID mới, một Date mới, một Set-Cookie mới — so các
   header này sẽ đỏ ở GẦN NHƯ MỌI request, đúng kiểu nhiễu làm người ta
   ngừng đọc log mà brief đã cảnh báo.
3. Nếu sau này cần so một header cụ thể (vd. `content-type`), nên thêm nó
   như một trường được so **có chọn lọc** trong `Compare` (allowlist), KHÔNG
   phải bằng cách so toàn bộ header rồi thêm từng header volatile vào ignore
   list — allowlist-header là việc chưa cần làm ở task này vì chưa có route
   thật nào chạy shadow đủ lâu để biết header nào đáng so.

## Header được loại ở tầng capture golden (tham khảo, không phải cấu hình
runtime của differ sống)

Header đổi theo từng request (`date`, `content-length`, `etag`,
`x-correlation-id`, `set-cookie`) đã được loại ở tầng capture (xem
`scripts/capture-golden.sh`), không tính vào danh sách này — golden test
(`test/contract/`) và shadow differ (`internal/proxy/differ.go`) là hai cơ
chế khác nhau, so hai cặp dữ liệu khác nhau (golden tĩnh vs. cặp response
sống), nên mỗi cơ chế lọc volatility theo cách phù hợp với chính nó.

## Replay worker SP4a (`test/shadow/replaydiff`, không phải differ sống)

Spec SP4 §6.1. Bộ so của replay worker (`replaydiff.ChayWorker`) nới đúng các
chỗ dưới đây, không chỗ nào khác. Cột thời gian trong bảng thứ nhất được
`replaydiff.ChuanCotNow` đưa về "có/không và cùng thứ tự": giá trị khác NULL
và khác đồng hồ ảo của bước thành `<now:k>` (k = hạng thời gian trong cột);
NULL và giá trị bằng đồng hồ ảo giữ nguyên, nên một bên ghi đồng hồ ảo còn bên
kia ghi `NOW()` vẫn lộ thành diff. Danh sách trùng `replaydiff.CotNowServer`
(`TestCotNowServer_CoTrongIgnoreList` kiểm).

| Cột | Lý do | Thêm ngày |
|---|---|---|
| `platform.outbox_events.published_at` | Outbox publisher ghi `published_at = NOW()` (giờ thật của Postgres, outbox-publisher.service.ts:147); seed của cron dọn outbox tính tương đối theo `NOW()` (giữ 7 ngày). N và G chạy cách nhau vài ms. | 2026-12-20 |
| `platform.outbox_events.next_retry_at` | Outbox publisher ghi `NOW() + delay` khi publish lỗi (outbox-publisher.service.ts:161); seed biến thể "next_retry_at ở tương lai" tính theo `NOW()`. Độ dài delay kiểm bằng unit test phía Go, không bằng replay. | 2026-12-20 |
| `platform.processed_events.processed_at` | `DEFAULT CURRENT_TIMESTAMP` của Postgres khi consumer chèn dòng khử trùng (processed-event.service.ts, `inbox.DanhDauDaXuLy`). | 2026-12-20 |
| `catalog.product_view.viewed_at` | `rebuild()` của product-view ghi `viewed_at = NOW()` bằng SQL thô (product-view.service.ts:57). Các nhánh ghi `new Date()` (đồng hồ ảo) vẫn so nguyên giá trị. | 2026-12-20 |
| `platform.idempotency_keys.expires_at` | Cron dọn idempotency lọc `expires_at < NOW()` (giờ thật): seed sát mốc ± 1 s phải tính theo `NOW()` của database, nên dòng còn lại mang giờ thật lúc nạp seed. | 2026-12-20 |
| `search.search_log.created_at` | Cron popular lọc `created_at > NOW() - 7 days` (giờ thật): seed sát mốc tính theo `NOW()` của database. | 2026-12-20 |

| Đường | Lý do | Thêm ngày |
|---|---|---|
| thứ tự key và khoảng trắng của body AMQP/ES | Nest đọc jsonb `payload` qua Prisma rồi `JSON.stringify` lại (body AMQP), client ES tuần tự hoá object JS; Go tuần tự hoá theo cách của nó. Consumer và ES không thấy khác. Body so theo D12 (`replaydiff.SoThan`): cấu trúc và lá tuyệt đối, đúng kiểu, số so chính xác (không làm tròn); NDJSON của bulk so từng dòng. | 2026-12-20 |
| `timestamp` và header `traceparent`/`tracestate` của message AMQP | Giây Unix lúc publish và trace do instrumentation chèn — không tất định, không phải hành vi của worker (spec SP4 §6.1). | 2026-12-20 |
