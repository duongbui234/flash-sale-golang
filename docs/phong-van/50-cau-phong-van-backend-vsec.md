# 50 tình huống phỏng vấn Middle–Senior Backend Engineer · EDR Server

> Bộ ôn mới, chi tiết hơn (đối chiếu JD, kiến thức nền, câu hỏi Junior/Middle/Senior có hỏi sâu, câu hỏi dự án và hành vi) nằm ở [phong-van/README.md](README.md). File này giữ nguyên để luyện tình huống sau khi đã nắm kiến thức.

Bộ luyện tập theo [JD của VSEC](https://vsec.com.vn/backend-software-engineer-edr-server/36835/) và hai dự án Flash Sale. Câu hỏi tự biên soạn. Mã tham chiếu ở Go `777f5ec` và NestJS `475ac71`, hai repo đặt cạnh nhau. Sự cố, thời hạn và số tải trong đề là giả định trừ khi có ghi rõ nguồn đo. Các phương án xử lý trong đáp án là đề xuất của ứng viên. Liên kết mã nguồn giúp phân biệt hành vi hiện tại với thay đổi được đề xuất. Khi kể kinh nghiệm, chỉ nhận phần việc thực sự làm.

| Câu | Vòng phỏng vấn | Năng lực quan sát |
|---|---|---|
| [01–10](#decision) | Quyết định kỹ thuật và phối hợp | Chọn việc đáng làm, phản biện, chịu trách nhiệm khi có sự cố |
| [11–20](#runtime) | Go, HTTP và PostgreSQL | Tìm nguyên nhân bằng thực nghiệm, bảo vệ số liệu, kiểm soát quá tải |
| [21–30](#events) | RabbitMQ, Redis và tính đúng đắn | Xác định điều gì có thể mất, lặp hoặc sai thứ tự |
| [31–40](#trust) | Tìm kiếm, bảo mật và vận hành | Bảo vệ quyền truy cập và chức năng quan trọng khi hệ thống suy giảm |
| [41–50](#edr) | Thiết kế EDR và dẫn dắt triển khai | Ước lượng, phân vùng sự cố, phục hồi và quyết định phát hành |

## Cách dùng trong buổi phỏng vấn

1. Chỉ đọc đề. Trong 30 giây đầu, hỏi tối đa hai điều có thể thay đổi quyết định. Nếu chưa có dữ liệu, nói rõ giả định rồi tiếp tục.
2. Dành 2–3 phút đưa ra phương án. Nêu ai đang chịu ảnh hưởng, điều bắt buộc phải giữ đúng, hành động đầu tiên và cách xác minh. Với sự cố, phân biệt bước giảm thiệt hại ngay và bước tìm nguyên nhân sau đó.
3. Người phỏng vấn đưa **dữ kiện mới** sau khi ứng viên đã chọn. Trả lời trong một phút. Có thể giữ nguyên hoặc đổi quyết định, miễn giải thích được bằng chứng nào quan trọng. Sau cùng mới mở đáp án.
4. Với câu hỏi về trải nghiệm, kể một tình huống cụ thể, phần mình trực tiếp phụ trách, kết quả kiểm chứng được và điều sẽ thay đổi lần sau. Nếu chưa gặp trong thực tế, chuyển sang cách trả lời giả định.

**Trade-off là gì?** Đó là cái giá phải trả để đạt ưu tiên quan trọng hơn trong hoàn cảnh cụ thể. Ví dụ, giới hạn số lượt tìm kiếm dự phòng giúp bảo vệ kết nối DB cho đăng nhập, đổi lại một số người dùng tìm kiếm bị từ chối. Nếu DB còn dư tải và lỗi nằm ở kết nối mạng phía trước, biện pháp đó có thể chẳng giúp gì. Một câu trả lời tốt chỉ ra cả cách phân biệt hai trường hợp.

### Thang tự chấm cho từng câu

| Tiêu chí | 0 điểm | 1 điểm | 2 điểm |
|---|---|---|---|
| Đặt vấn đề | Chọn công nghệ ngay | Nêu triệu chứng | Làm rõ phạm vi, mức ảnh hưởng và điều phải bảo toàn |
| Điều tra | Đoán nguyên nhân | Kể tên log, metric | Dự đoán kết quả phân biệt được hai giả thuyết |
| Quyết định | Liệt kê giải pháp | Chọn và giải thích | So sánh trên cùng tiêu chí, nêu chi phí và điều kiện đổi hướng |
| Thực thi | Chỉ mô tả trạng thái cuối | Có thứ tự hành động | Giới hạn ảnh hưởng, có cách dừng và kiểm chứng phục hồi |
| Trách nhiệm | Bỏ qua người dùng | Báo kết quả | Xác định người phối hợp, thời điểm cập nhật và biện pháp ngăn tái diễn |

**Mốc luyện tập.** Ở mức Middle, hãy tự xử lý được lỗi trong phạm vi mình sở hữu và chứng minh cách sửa. Ở mức Senior, hãy giải quyết cả xung đột giữa các nhóm, quyết định khi dữ liệu thiếu, đặt giới hạn rủi ro và giao việc có tiêu chí nghiệm thu. Cộng năm tiêu chí để có điểm trên 10, dùng để so các lần luyện của chính bạn. Đây là thang tự đánh giá, không đại diện cho quy trình tuyển dụng của VSEC.

<a id="decision"></a>

## 01–10 · Quyết định kỹ thuật, sự cố và phối hợp

Hãy thử giải thích quyết định cho cả kỹ sư trực và quản lý sản phẩm. Dùng cùng dữ kiện, thay đổi mức chi tiết và nói rõ ai quyết định việc gì.

### 01. Senior · Tại sao tiếp tục chuyển sang Go khi NestJS vẫn tạo ra doanh thu?

Nhóm có hai kỹ sư và sáu tuần. Product muốn thêm tính năng, đội backend muốn viết lại toàn bộ. Em đề xuất dùng sáu tuần đó vào đâu?

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Đoạn SQL tối ưu cũng có thể chạy trong NestJS. Em còn bảo vệ quyết định dùng Go không?

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em hỏi mục tiêu ưu tiên là giảm độ trễ, giảm chi phí vận hành hay giao tính năng nhanh hơn. Em dành tuần đầu cho một kỹ sư đo và thử tối ưu, người còn lại giữ tiến độ tính năng. Cuối tuần đó, em chốt với Product có dành năm tuần còn lại cho một nhóm API Go hay trả cả hai người về lộ trình sản phẩm. Với vấn đề phân trang, em so cùng SQL trên hai runtime. Nếu NestJS đã đạt yêu cầu, em ưu tiên sửa tại chỗ. Em chỉ mở rộng Go ở một nhóm API khi có lợi ích riêng đo được và có người chịu trách nhiệm vận hành.

**Đánh đổi** — Chuyển từng nhóm giúp quay lui sớm nhưng kéo dài thời gian duy trì hai bộ auth, kiểm thử và theo dõi. Em tính cả số giờ sửa hành vi hai lần khi so tổng chi phí.

**Khi có dữ kiện mới** — Em sẵn sàng dừng mở rộng Go nếu lợi ích biến mất khi kiểm soát SQL. Em vẫn giữ các route ổn định, đặt mốc đánh giá lại cùng Product và ghi rõ điều kiện để gỡ một trong hai bản.

**Ôn thêm** — Strangler Fig, modular monolith và ranh giới module.

**Đối chiếu** — [routes.yaml](../../routes.yaml) · [docs/runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md) · [NestJS · workers/flash-sale.processor.ts](../../../flash-sale/backend/src/modules/flash-sale/workers/flash-sale.processor.ts) · [Kết quả đo phân trang](../superpowers/research/2026-09-21-sp1c-khao-sat.md)

</details>

### 02. Senior · Em dùng con số 3.240 cặp khớp để xin chuyển toàn bộ traffic được không?

Một người đọc CV nghĩ mọi request đều khớp giữa hai backend. Hãy kiểm toán phát biểu đó và đưa ra quyết định phát hành.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Nhật ký thử tải 5 request nặng mỗi giây ghi 160 lỗi transport và 10 cặp NestJS 500, Go 200. Em có rút con số trên khỏi CV?

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em giới hạn kết luận ở bảng chuyển 11 route đọc, gồm 8 × 300 + 285 + 270 + 285 cặp. Số cặp khớp phụ thuộc quy tắc bỏ qua trường biến động và có cả phản hồi lỗi. Em tách tỷ lệ thành công, lượt bị bỏ qua và trường hợp hai bên cùng sai trước khi cho chuyển từng route.

**Đánh đổi** — Đòi khớp từng byte sẽ tạo nhiễu ở dữ liệu biến động. Bỏ qua quá rộng lại có thể che sai giá hoặc quyền. Em yêu cầu test đối chứng cố tình làm lệch trường quan trọng để chắc bộ so sánh bắt được.

**Khi có dữ kiện mới** — Em giữ số liệu kèm phạm vi và công khai kết quả thử tải riêng. Em chưa duyệt chuyển toàn bộ, chỉ xem xét từng route đã vượt kiểm tra chức năng và tải mục tiêu. Em sẽ không quy lỗi cho Go chỉ từ chênh lệch này. Cần đối chứng cùng loại tải khi không mirror và theo dõi thời gian chờ pool từng bên.

**Ôn thêm** — Golden test, differential test và các trường biến động theo thời gian.

**Đối chiếu** — [docs/cutover-log.md](../cutover-log.md) · [proxy/differ.go](../../internal/proxy/differ.go) · [docs/ignore-list.md](../ignore-list.md)

</details>

### 03. Middle · Tại sao hai API có đủ code mà vẫn phải giữ ở NestJS?

Khách hàng cũ gọi `/shops/ME`. Trưởng nhóm muốn chuyển hết để đạt chỉ tiêu. Em kiểm tra gì trước khi đồng ý?

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Đề xuất đổi toàn bộ path thành chữ thường cho nhanh. Có trường hợp nào em phản đối?

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em lập bảng method, path gốc, route được chọn và handler đích cho các biến thể chữ hoa, chữ thường và segment mã hóa. Rule Nest so không phân biệt hoa thường, rule Go có phân biệt. Khi đổi chế độ, `ME` có thể bị coi là ID. Em giữ hai ngoại lệ `/shops/me` và `/vouchers/my` trên Nest trong lúc xác nhận hợp đồng.

**Đánh đổi** — Chuẩn hóa một lần ở proxy giảm số ngoại lệ nhưng tác động mọi API. Một ngoại lệ có test ít ảnh hưởng hơn nhưng kéo dài phụ thuộc NestJS.

**Khi có dữ kiện mới** — Mã voucher hoặc slug có thể phân biệt hoa thường. Em chỉ cân nhắc chuẩn hóa đoạn tĩnh sau khi so khớp cả proxy và router Go, rồi kiểm tra quyền và nội dung trả về với client cũ.

**Ôn thêm** — URL encoding, thứ tự so khớp và [HTTP reverse proxy trong Go](https://pkg.go.dev/net/http/httputil#ReverseProxy).

**Đối chiếu** — [proxy/proxy.go](../../internal/proxy/proxy.go) · [proxy/routes.go](../../internal/proxy/routes.go) · [routes.yaml](../../routes.yaml) · [Hai route phải giữ ở NestJS](../runbook-cat-3c-3g.md)

</details>

### 04. Senior · Replay 54 route không phát hiện khác biệt. Tối nay chuyển bao nhiêu?

Chỉ có một người trực. Smoke mặc định dừng trước khi ghi. Em phải trình bày một quyết định có thể kiểm tra lại vào sáng mai.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

CI xanh nhưng bản Go đang chạy được build trước khi có các handler mới.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em kiểm tra revision thật, bản Nest dùng làm chuẩn, schema, múi giờ và khả năng quay về. Repo có 26 rule Go, 54 route bổ sung trong runbook, trong đó 2 route cần quyết định riêng. Nếu đủ điều kiện, em chọn một route đọc ít phụ thuộc, kiểm tra đúng backend qua log, tỷ lệ lỗi và kết quả nghiệp vụ trước khi mở rộng.

**Đánh đổi** — Chuyển theo lô giảm số lần thao tác nhưng làm tăng số nguyên nhân cần phân biệt khi có lỗi. Khi chỉ có một người trực, em ưu tiên thay đổi nhỏ và có thể đảo ngược.

**Khi có dữ kiện mới** — Em chuyển 0 route tối nay nếu chưa triển khai và xác minh được binary đúng. Giao người phụ trách bản phát hành đối chiếu revision và chạy smoke lại. CI có fixture chưa chứng minh tiến trình đang chạy có handler.

**Ôn thêm** — Cố định đồng hồ, chuẩn hóa UUID và kiểm soát dữ liệu thử nghiệm.

**Đối chiếu** — [replaydiff/chay.go](../../test/shadow/replaydiff/chay.go) · [api/replaydiff_test.go](../../cmd/api/replaydiff_test.go) · [docs/runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md) · [Cách đánh giá canary](https://sre.google/workbook/canarying-releases/)

</details>

### 05. Senior · Mười phút sau đổi route, cả hai backend cùng báo 503. Em chỉ huy thế nào?

Liveness đều 200, readiness qua proxy và hai cổng ứng dụng đều 503. Người trực đề nghị restart toàn bộ ngay. Hãy mô tả 5 phút đầu và thông báo đầu tiên.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Elasticsearch từ chối kết nối. Thời điểm container dừng sớm hơn lần đổi route nhiều tuần.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em dừng thay đổi tiếp theo, cử một người kiểm tra luồng khách hàng, một người kiểm tra từng dependency và mốc triển khai. Proxy chuyển health về Nest nên chỉ có hai quan sát backend độc lập. Em báo “Hai backend không sẵn sàng, đang xác định phạm vi người dùng bị ảnh hưởng. Cập nhật tiếp sau 10 phút.”

**Đánh đổi** — Rollback nhanh hợp lý khi lỗi chỉ xuất hiện trên bản mới. Restart đồng loạt có thể làm gián đoạn thêm các request đang xử lý và xóa mất dấu hiệu tạm thời.

**Khi có dữ kiện mới** — Em ưu tiên khôi phục ES theo quy trình được phép, xác nhận health và giao dịch mẫu qua cả hai đường. Báo cáo dev ghi nhận health trở lại sau khi bật ES. Exit 143 chưa cho biết ai dừng container. Em tách việc điều tra nguyên nhân dừng khỏi việc phục hồi.

**Ôn thêm** — [Kubernetes probes](https://kubernetes.io/docs/concepts/workloads/pods/probes/) và sự khác nhau giữa lỗi thô 500 với trạng thái down 503 trong dự án.

**Đối chiếu** — [health/checks.go](../../internal/health/checks.go) · [health/handler.go](../../internal/health/handler.go) · [health/elasticsearch_ready_test.go](../../internal/health/elasticsearch_ready_test.go) · [Ghi chép chẩn đoán trên máy dev, file cục bộ](../superpowers/research/2026-11-16-readiness-503-diagnosis.md) · [Điều phối sự cố](https://sre.google/sre-book/managing-incidents/)

</details>

### 06. Middle · Đồng nghiệp muốn mirror POST tạo đơn để kiểm tra với dữ liệu thật. Em phản biện thế nào?

Họ cho rằng cả hai backend dùng chung Idempotency-Key nên sẽ an toàn. Hãy thiết kế phép thử phát hiện lỗi ghi thiếu sự kiện.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Dùng chung khóa khiến backend thứ hai chỉ phát lại kết quả đã lưu. Hai response khớp hoàn toàn.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em giữ giới hạn mirror GET và HEAD. Để kiểm chứng POST, em dùng hai DB thử nghiệm có trạng thái đầu tương đương, cô lập Redis, broker và dịch vụ ngoài. So status, body, tồn kho, audit và outbox theo từng bước, kể cả khi có lỗi giữa chừng.

**Đánh đổi** — Chạy trên dữ liệu thật phản ánh phân bố thật nhưng có thể tạo tác dụng phụ hoặc khiến một bên bị bỏ qua. Replay riêng tốn chi phí chuẩn bị dữ liệu và dễ bỏ sót cạnh tranh đồng thời.

**Khi có dữ kiện mới** — Em kiểm tra dấu vết handler của cả hai bên và thêm ca đối chứng bỏ một bản ghi outbox trên fixture. Sau đó chạy riêng thử nghiệm hai request cạnh tranh trên cùng backend để kiểm tra chống trùng.

**Ôn thêm** — Safe method, idempotency và tác dụng phụ.

**Đối chiếu** — [proxy/proxy.go](../../internal/proxy/proxy.go) · [search/service_test.go](../../internal/search/service_test.go) · [replaydiff/chay.go](../../test/shadow/replaydiff/chay.go)

</details>

### 07. Senior · Hai đội phát hành độc lập nhưng dùng chung schema. Ai được xóa cột cũ?

NestJS sở hữu Prisma migrations, Go dùng sqlc từ snapshot. Một nhóm muốn đổi tên cột đang được cả hai đọc trong một lần deploy.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Một worker Nest cũ có thể được khởi động lại từ image dự phòng trong 48 giờ tới.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em liệt kê reader, writer, job và bản rollback. Thêm cột mới theo cách tương thích, chọn một nguồn giá trị chuẩn khi còn writer cũ, đồng bộ và backfill theo lô có thể chạy lại. So chênh lệch trước khi đổi reader. Nhóm sở hữu schema chỉ xóa khi các chủ sở hữu xác nhận không còn phụ thuộc.

**Đánh đổi** — Giữ hai cột làm tăng chi phí ghi và nguy cơ lệch. Đổi một lần đơn giản hơn nếu thực sự có cửa sổ bảo trì và có thể dừng mọi consumer.

**Khi có dữ kiện mới** — Em hoãn xóa qua cửa sổ phục hồi, chạy kiểm thử bản cũ trên schema mới và xác minh cả image dự phòng. Job schema drift chỉ kiểm tra cấu trúc, không chứng minh hai cột luôn cùng nghĩa.

**Ôn thêm** — Schema drift và thay đổi schema theo hướng tương thích ngược.

**Đối chiếu** — [sqlc.yaml](../../sqlc.yaml) · [catalog/review.sql](../../db/query/catalog/review.sql) · [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) · [workflows/ci.yml](../../.github/workflows/ci.yml)

</details>

### 08. Middle · Sau SIGHUP, cùng URL lúc sang Go lúc sang Nest. Atomic đã hỏng?

Lỗi chỉ xảy ra vài phút sau cập nhật. Không có panic. Em phân biệt lỗi trong tiến trình và lệch cấu hình giữa các máy thế nào?

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Mỗi proxy nhất quán khi gọi trực tiếp. Một máy báo lỗi YAML trong lúc reload.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em đối chiếu cùng method, escaped path, mã request, máy nhận, thời điểm và phiên bản bảng rule. Trong một process, bảng mới được dựng trước khi đổi con trỏ. Request đang chạy vẫn có thể giữ snapshot cũ. Em sẽ thử đọc và reload đồng thời dưới race detector nếu một máy tự thay đổi bất thường.

**Đánh đổi** — Reload cục bộ tránh restart nhưng không bảo đảm mọi replica đổi cùng lúc. Cấu hình tập trung giảm độ lệch, đổi lại tăng phụ thuộc vào hệ thống phân phối.

**Khi có dữ kiện mới** — Lỗi nạp giữ bảng cũ theo thiết kế. Em dừng mở rộng, đưa các máy về một phiên bản đã kiểm tra, xác nhận từng máy và bổ sung kiểm tra phiên bản sau deploy. Thay atomic bằng mutex không giải quyết lệch giữa máy.

**Ôn thêm** — [Race detector](https://go.dev/doc/articles/race_detector), copy-on-write và lỗi logic dù không có data race.

**Đối chiếu** — [proxy/routes.go](../../internal/proxy/routes.go) · [pg/txhan.go](../../internal/platform/pg/txhan.go) · [proxy/routes_test.go](../../internal/proxy/routes_test.go) · [shadowproxy/main.go](../../cmd/shadowproxy/main.go)

</details>

### 09. Senior · Một kỹ sư bị quy trách nhiệm vì lần thử tải làm NestJS quá tải. Em viết hậu kiểm thế nào?

Thang thử dừng ở mức 5 request nặng mỗi giây. Ảnh chụp PgBouncer mỗi giây luôn cho thấy `cl_waiting=0`. Hãy phản biện kết luận “DB hoàn toàn khỏe”.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Thống kê tích lũy cho thấy khoảng 957 ms chờ server. Lãnh đạo muốn một nguyên nhân duy nhất hôm nay.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em dựng lại dòng thời gian từ tải phát, timeout, heap, thời gian giữ kết nối và số cặp không so được. Ảnh chụp mỗi giây có thể bỏ qua hàng đợi ngắn. Số tích lũy chứng minh có chờ, chưa đủ giải thích độ trễ nhiều giây. Em ghi cả việc dừng đúng ngưỡng đã tránh thử tiếp mức 10.

**Đánh đổi** — Một giả thuyết chính giúp tập trung điều tra nhưng dễ thúc đẩy sửa sai chỗ. Em ghi mức chắc chắn và thí nghiệm nào có thể bác bỏ từng nhận định.

**Khi có dữ kiện mới** — Em báo tác động đã biết, điều chưa xác định và giao chủ sở hữu đo riêng thời gian lấy kết nối, đọc DB và giải mã. Nghiệm thu bằng thử nghiệm đối chứng có ngưỡng dừng, không quy trách nhiệm cá nhân từ tương quan thời gian.

**Ôn thêm** — Histogram, [cardinality của nhãn Prometheus](https://prometheus.io/docs/practices/naming/) và load test với k6.

**Đối chiếu** — [obs/obs.go](../../internal/platform/obs/obs.go) · [docs/cutover-log.md](../cutover-log.md) · [NestJS · load-test/product-listing.js](../../../flash-sale/load-test/product-listing.js) · [Hậu kiểm sự cố](https://sre.google/sre-book/postmortem-culture/)

</details>

### 10. Senior · Hãy kể một quyết định kỹ thuật em sẽ thay đổi sau khi có dữ liệu mới.

Em đã trình bày “Go nhanh hơn NestJS 75%”. Reviewer chỉ ra benchmark chạy hai cách truy vấn bằng Go. Hãy trả lời reviewer và viết lại câu CV.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Thời gian thực thi riêng trong PostgreSQL của cách mới thậm chí dài hơn ở một số ca.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em nhận sai phạm vi so sánh. Cách viết em dùng là “Tối ưu phân trang popular từ trang hai trên 50.005 dòng dev, giảm thời gian xử lý trong phép thử Go từ 284–323 ms xuống 67–72 ms.” Em đưa cả công cụ đo và tập dữ liệu để người khác tái kiểm tra.

**Đánh đổi** — DB có thể làm thêm việc tính thứ tự để giảm lượng dữ liệu truyền và giải mã. Điều này có lợi khi ứng dụng nghẽn CPU hoặc bộ nhớ, nhưng phải cân nhắc lại nếu DB đã bão hòa.

**Khi có dữ kiện mới** — Em đo đồng thời CPU DB, số dòng trả, tổng byte cấp phát mỗi lượt và p95 HTTP dưới cùng tải. Em giữ kết luận cho phép đo cũ, rút nhận định về ngôn ngữ và ghi rõ ai chịu trách nhiệm đo lại trước khi mở rộng.

**Ôn thêm** — Wall time, TotalAlloc, RSS, percentile và cách thiết kế benchmark đối chứng.

**Đối chiếu** — [research/2026-09-21-sp1c-khao-sat.md](../superpowers/research/2026-09-21-sp1c-khao-sat.md) · [docs/cutover-log.md](../cutover-log.md)

</details>

<a id="runtime"></a>

## 11–20 · Go, HTTP và PostgreSQL

Với mỗi giả thuyết, dự đoán một dấu hiệu quan sát được. Chọn phép đo ít ảnh hưởng đến dịch vụ trước.

### 11. Middle · Go đích chậm, số goroutine của proxy tăng gấp mười. Rò rỉ hay quá tải?

Proxy trả kết quả NestJS trước rồi mới mirror. p95 client bình thường nhưng RSS tăng. Em cần thêm dữ liệu gì trước khi sửa?

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Tốc độ mirror là 200 lượt/giây, thời gian phục vụ trung bình tăng từ 100 ms lên 3 giây. Khi dừng tải, số goroutine giảm về mức cũ.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em so số lượt đang chạy với tốc độ vào nhân thời gian xử lý, lấy goroutine profile ở cùng mức tải và sau khi ngừng phát. Nếu nhiều goroutine kẹt cùng chỗ sau deadline, em kiểm tra I/O hoặc gửi channel không có người nhận. Em xem cả heap vì mỗi lượt giữ bản sao response.

**Đánh đổi** — Giảm tỷ lệ mirror tiết kiệm tài nguyên nhưng giảm độ phủ. Giới hạn số lượt đang chạy chặn được đỉnh tốt hơn, song có thể bỏ mẫu đúng lúc backend chậm nhất. Em ghi số bỏ qua theo route.

**Khi có dữ kiện mới** — Ở trạng thái ổn định, số lượt đang xử lý ước tính tăng từ 20 lên 600. Đó là dấu hiệu tích việc. Em ưu tiên bảo vệ traffic chính bằng giới hạn và đo lại mức hồi phục trước khi kết luận có rò rỉ.

**Ôn thêm** — Concurrency, parallelism, backpressure và goroutine profile.

**Đối chiếu** — [proxy/proxy.go](../../internal/proxy/proxy.go) · [proxy/proxy_sample_test.go](../../internal/proxy/proxy_sample_test.go)

</details>

### 12. Middle · Client hủy request thì nên hủy mọi việc còn lại không?

Số truy vấn DB vẫn cao sau khi client timeout. Nhóm muốn thay mọi `WithoutCancel` bằng context của request.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Hầu hết lượt hủy do người dùng gõ tiếp từ khóa tìm kiếm. Breaker bắt đầu mở dù Elasticsearch khỏe.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em phân loại công việc. Listing trực tiếp nên dừng khi client đi. Mirror đã tách khỏi response cần hạn riêng. Nhánh search hiện chủ động tách hủy để không quy lỗi client cho ES. Em đo số truy vấn bỏ phí và lý do hủy trước khi đổi.

**Đánh đổi** — Tiếp tục mọi lượt search giữ cách đếm hiện có nhưng chiếm tài nguyên. Truyền hủy tiết kiệm tải nếu phân biệt được deadline backend với client chủ động hủy.

**Khi có dữ kiện mới** — Em sẽ thử truyền tín hiệu hủy cho tác vụ chỉ phục vụ client đó, loại đúng lỗi hủy khỏi thống kê sức khỏe ES và không khởi động FTS khi không còn người chờ. Test phải chứng minh timeout thật vẫn kích hoạt fallback.

**Ôn thêm** — [Vòng đời context](https://pkg.go.dev/context) và timeout phía client.

**Đối chiếu** — [proxy/proxy.go](../../internal/proxy/proxy.go) · [proxy/proxy_mirror_test.go](../../internal/proxy/proxy_mirror_test.go) · [pg/timeout.go](../../internal/platform/pg/timeout.go) · [search/service.go](../../internal/search/service.go)

</details>

### 13. Middle · Timeout đã trả về nhưng nhánh ES vẫn ghi dữ liệu. Chặn thế nào?

Một PR cho ES và FTS cùng ghi vào một struct để giảm cấp phát. Tác giả cho rằng timeout đã hủy goroutine. Em review ra sao?

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Test có race detector chạy xanh 100 lần. Em còn yêu cầu thay đổi?

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em vẽ lịch chạy. Timer thắng trước, FTS bắt đầu ghi, sau đó ES mới trả về. Hủy context là tín hiệu hợp tác. Em giữ kết quả tách riêng và chỉ đọc dữ liệu ES sau khi nhận kết quả thành công qua channel.

**Đánh đổi** — Bộ đệm một phần tử cho phép gửi một kết quả muộn mà không chặn. Nó không dừng I/O treo. Chờ nhánh cũ kết thúc trước FTS tránh ghi chồng nhưng phá ngân sách độ trễ khi bên cũ không phản hồi.

**Khi có dữ kiện mới** — Em yêu cầu test dùng channel làm điểm hẹn, cố ý trả ES sau khi FTS hoàn tất rồi kiểm tra kết quả không đổi và goroutine thoát. Test xanh chỉ phủ các lịch chạy đã xảy ra.

**Ôn thêm** — [Go memory model](https://go.dev/ref/mem), quan hệ happens-before và goroutine leak.

**Đối chiếu** — [breaker/breaker.go](../../internal/platform/breaker/breaker.go) · [breaker/breaker_test.go](../../internal/platform/breaker/breaker_test.go) · [search/service.go](../../internal/search/service.go)

</details>

### 14. Senior · Một pod bị dừng khi còn giao dịch và audit log. Em phân bổ 45 giây ra sao?

Manifest gốc dành 15 giây cho preStop. API có ba pha 2, 20 và 5 giây. Đội vận hành muốn kéo pha chờ lên 35 giây.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Lượt chậm nhất thực ra đang đợi log tìm kiếm. Một thao tác ghi quan trọng cũng đang dùng cùng pool.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Ngân sách hiện tại là 42 giây nếu dùng hết các pha. Em đo từng hook, ngừng nhận việc mới rồi chờ giao dịch đang xử lý trước khi đóng pool. Em phân biệt search log có thể mất theo thỏa thuận với sự kiện bắt buộc lưu bền. Phải xác minh manifest thật vì file tham chiếu thuộc NestJS.

**Đánh đổi** — Tăng thời gian chờ giúp hoàn tất thêm việc nhưng khiến rollout chậm và nếu giữ nguyên giới hạn ngoài thì có thể bị dừng cưỡng bức trước khi đóng tài nguyên.

**Khi có dữ kiện mới** — Em ưu tiên giao dịch, giới hạn thời gian và số việc nền. Thử gửi tín hiệu dừng dưới tải, xác minh số lần ghi, dữ liệu phục hồi được và process thoát trong hạn. Việc bắt buộc không mất cần lưu bền trước khi báo thành công.

**Ôn thêm** — SIGTERM, [HTTP Server.Shutdown](https://pkg.go.dev/net/http#Server.Shutdown) và thời gian chờ của Kubernetes.

**Đối chiếu** — [lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go) · [api/main.go](../../cmd/api/main.go) · [proxy/proxy.go](../../internal/proxy/proxy.go) · [Manifest NestJS](../../../flash-sale/deploy/k8s/base/deployment.yaml) · [Ghi log tìm kiếm](../../internal/search/search_log.go)

</details>

### 15. Middle · Gateway timeout sau 2 giây nhưng backend mất 8 giây mới nhả tài nguyên. Sửa đâu?

Có pha chờ pool, gọi ES và truy vấn FTS dự phòng. Em phải đề xuất ngân sách cụ thể cho một request tương tác.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Đã mất 900 ms trước khi đến handler. Nếu vẫn gọi ES với hạn 1.500 ms thì sao?

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em đo theo cùng request ID và xác minh có deadline đáng tin cậy được truyền qua gateway. Ví dụ với đủ 2 giây, em dành 100 ms cho chi phí đầu vào, 900 ms cho ES, 700 ms cho FTS gồm chờ pool và 300 ms trả kết quả. Đây là giả định cần thử với phân vị thực tế.

**Đánh đổi** — Hạn riêng từng tầng dễ cấu hình nhưng cộng dồn qua retry. Hạn chung giúp chặn việc vô ích, có thể cắt mất fallback nếu nhánh đầu tiêu hết ngân sách.

**Khi có dữ kiện mới** — Còn 1.100 ms. Nếu cần 300 ms để trả kết quả, em chỉ còn 800 ms xử lý. Em chọn một đường còn khả thi theo tình trạng phụ thuộc hoặc báo quá tải sớm. ReadHeaderTimeout của HTTP server không giới hạn thời gian chạy handler.

**Ôn thêm** — TCP keepalive, HTTP keep-alive, read deadline và [cấu hình http.Server](https://pkg.go.dev/net/http#Server).

**Đối chiếu** — [api/main.go](../../cmd/api/main.go) · [pg/timeout.go](../../internal/platform/pg/timeout.go) · [es/es.go](../../internal/platform/es/es.go)

</details>

### 16. Senior · Pool chờ lâu, có tăng từ 30 lên 100 kết nối mỗi replica không?

Có bốn replica, PgBouncer và một backend NestJS cùng dùng PostgreSQL. Dashboard chỉ có CPU DB trung bình 45%.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Các lượt chậm chủ yếu đợi cùng một dòng bị khóa, trong khi số kết nối DB đang hoạt động chưa đến trần.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em tách thời gian chờ lấy kết nối ứng dụng, chờ PgBouncer, chờ khóa và thời gian chạy SQL. Tăng pool sẽ đổi trần phía ứng dụng từ 120 lên 400, chưa tính NestJS. Em kiểm tra số phiên thực qua pooler và những transaction giữ khóa lâu nhất.

**Đánh đổi** — Khi DB còn dư khả năng thực thi và hàng đợi nằm ở pool ứng dụng, tăng nhỏ có thể giúp. Nếu nghẽn do khóa, tăng pool chỉ làm nhiều waiter cùng giữ tài nguyên hơn.

**Khi có dữ kiện mới** — Em tìm transaction chặn, xác định phạm vi và chủ sở hữu trước khi can thiệp. Rút ngắn vùng khóa, hạn chế ghi đồng thời theo khóa nóng rồi đo p99 chờ và thông lượng thành công. Em chưa tăng pool.

**Ôn thêm** — Pool saturation, thời hạn transaction và giới hạn tài nguyên theo replica.

**Đối chiếu** — [pg/pool.go](../../internal/platform/pg/pool.go) · [pg/txhan.go](../../internal/platform/pg/txhan.go) · [docs/cutover-log.md](../cutover-log.md) · [Khóa trong PostgreSQL](https://www.postgresql.org/docs/16/explicit-locking.html)

</details>

### 17. Middle · Tại sao API trả 20 sản phẩm mà DB có thể gửi về hơn 30 MB?

Bên frontend muốn giảm kích thước trang xuống 10. Hãy xác định đề xuất này có giải quyết nguyên nhân không.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Gần như toàn bộ rating trong tập dev là NULL. Sort recent nhanh, popular trang hai rất chậm.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em đo số dòng SQL trả về trước khi ứng dụng cắt trang. Điều kiện cursor trên khóa có thể NULL khiến ca popular lấy cả 50.005 dòng. Giảm kích thước response cuối không bảo đảm giảm dữ liệu kéo về. Em kiểm tra thứ tự phụ bằng ID và bộ lọc khi cursor không còn trong tập.

**Đánh đổi** — Keyset đơn giản có thể nhanh với khóa ổn định, nhưng thay luật so sánh NULL dễ đổi kết quả của client cũ. CTE giữ hành vi tương thích, đổi lại còn chi phí xếp hạng.

**Khi có dữ kiện mới** — Em dựng ca nhiều khóa trùng, cursor viết hoa, giá NULL và bản ghi đã xóa. So đủ thứ tự và giá trị cột với bản cũ. Kết quả trên dữ liệu dev thiếu đa dạng cần được kiểm tra lại với phân bố khác.

**Ôn thêm** — Keyset pagination, NULL ordering và tie-breaker.

**Đối chiếu** — [research/2026-09-21-sp1c-khao-sat.md](../superpowers/research/2026-09-21-sp1c-khao-sat.md) · [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go)

</details>

### 18. Senior · Khi nào em bỏ phương án CTE đã giúp giảm mạnh bộ nhớ?

Số sản phẩm tăng gấp 100 lần. Mỗi truy vấn trả ít dòng nhưng thường phải xếp hạng cả tập ứng viên. Có người muốn giữ nguyên vì benchmark cũ tốt.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Ứng dụng mobile cũ vẫn gửi cursor chỉ chứa ID trong sáu tháng nữa.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em so CPU, temp I/O, độ trễ theo độ sâu trang và kết quả khi có cập nhật đồng thời. CTE hiện tính số thứ tự trên ID rồi mới lấy cột đầy đủ. Khi chi phí xếp hạng chi phối, em thử keyset theo bộ khóa sort có ID duy nhất và quy tắc NULL rõ ràng.

**Đánh đổi** — Cursor chứa đủ khóa giảm nhu cầu định vị lại nhưng làm hợp đồng phức tạp hơn. ID đơn giản hơn cho client, đổi lại server phải tìm lại giá trị sort và xử lý bản ghi đã đổi.

**Khi có dữ kiện mới** — Em giữ đường cũ, thêm cursor có phiên bản cho client mới và so kết quả trên cùng snapshot. Nếu không chứng minh được lợi ích ở trang sâu hoặc tỷ lệ sai khác vượt hợp đồng, ngừng mở rộng. Chỉ gỡ bản cũ khi số liệu client cho phép.

**Ôn thêm** — Window function, materialization và [thứ tự xử lý SELECT](https://www.postgresql.org/docs/current/sql-select.html).

**Đối chiếu** — [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) · [research/2026-09-21-sp1c-khao-sat.md](../superpowers/research/2026-09-21-sp1c-khao-sat.md)

</details>

### 19. Middle · Đề xuất thêm index cho một truy vấn chậm. Em yêu cầu bằng chứng gì trước khi duyệt?

Nhiều bản ghi trùng rating và số lượt đánh giá. Index hiện có hai trường đó nhưng thiếu ID cuối thứ tự. Bảng vẫn nhận ghi liên tục.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Plan thử nghiệm nhanh hơn, nhưng ghi sản phẩm chậm và dung lượng đĩa không đủ cho hai index cùng tồn tại.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em so EXPLAIN ANALYZE với BUFFERS trên dữ liệu đại diện, số dòng đọc, sort tràn đĩa, generic plan và truy vấn có bộ lọc. Em thử index khớp thêm ID rồi đo cả tốc độ cập nhật. Index không giải quyết việc ứng dụng kéo toàn bộ kết quả.

**Đánh đổi** — Tạo index đồng thời giảm chặn ghi nhưng tốn thêm I/O, thời gian và dung lượng. Thêm index khiến mọi lần ghi liên quan phải cập nhật thêm cấu trúc.

**Khi có dữ kiện mới** — Em hoãn triển khai, giảm dữ liệu trả trước hoặc xin đủ dung lượng. Không xóa index đang phục vụ truy vấn khác để lấy chỗ khi chưa kiểm tra phụ thuộc. Kế hoạch phải có cách phát hiện và xử lý index không hợp lệ sau lỗi.

**Ôn thêm** — [EXPLAIN và BUFFERS](https://www.postgresql.org/docs/current/using-explain.html), generic và custom plan.

**Đối chiếu** — [productview/store_dynamic_integration_test.go](../../internal/catalog/productview/store_dynamic_integration_test.go) · [research/2026-09-21-sp1c-khao-sat.md](../superpowers/research/2026-09-21-sp1c-khao-sat.md) · [Index hiện hữu](../../db/schema.sql) · [CREATE INDEX CONCURRENTLY](https://www.postgresql.org/docs/16/sql-createindex.html)

</details>

### 20. Senior · Một review nổi tiếng làm hàng nghìn lượt vote nối đuôi nhau. Có bỏ khóa không?

Hiện mỗi lượt khóa review, đổi vote, đếm lại và cập nhật helpful_count. Product cần nút của người bấm đúng ngay nhưng cho phép tổng số trễ 5 giây.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Khách hàng gửi lại cùng lần bấm khi mất mạng. API hiện là toggle.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em giữ ràng buộc một vote cho mỗi cặp người dùng và review, chuyển thao tác mới sang đặt trạng thái mong muốn. Ghi thay đổi thực cùng sự kiện trong một transaction. Trả trạng thái cá nhân ngay, gom thay đổi để cập nhật tổng sau nếu đo được độ trễ trong giới hạn.

**Đánh đổi** — Khóa và đếm lại đơn giản, dễ kiểm tra nhưng tuần tự hóa mọi người trên một review. Tổng bất đồng bộ chịu tải tốt hơn với chi phí chống trùng, theo dõi độ trễ và đối soát.

**Khi có dữ kiện mới** — Khóa vẫn cho phép hai toggle hợp lệ triệt tiêu nhau. Em giữ đường cũ có chống trùng theo thao tác nếu client hỗ trợ, kiểm thử hai lượt gửi lại và hai lần bấm chủ ý. Nếu vượt 5 giây, báo tổng đang cập nhật hoặc dùng đường đọc chính xác có giới hạn.

**Ôn thêm** — Row lock, contention ở dòng nóng, deadlock và retry có giới hạn.

**Đối chiếu** — [review/service_ghi.go](../../internal/catalog/review/service_ghi.go) · [catalog/review.sql](../../db/query/catalog/review.sql) · [Ràng buộc uniq_review_vote](../../db/schema.sql)

</details>

<a id="events"></a>

## 21–30 · RabbitMQ, Redis và tính đúng đắn

Vẽ thời điểm commit, publish, ack và nơi lưu trạng thái. Đặt một dấu ngắt tiến trình giữa hai bước rồi giải thích cách khôi phục.

### 21. Senior · Một yêu cầu chạy 45 giây nhưng khóa chống trùng chỉ giữ 30 giây. Ai được ghi?

Reviewer đề nghị tăng thời hạn lên 60 giây. Em hãy mô tả hai lịch chạy gây sai dữ liệu và một thiết kế chống lặp.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Máy A đã commit nghiệp vụ rồi chết trước khi gọi Xong. Máy B nhận cùng key và cùng body.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Lịch thứ nhất là A còn chạy khi B chiếm lại khóa. Lịch thứ hai là A đã commit nhưng bản ghi vẫn IN_PROGRESS. Em truy theo user, endpoint, key và hash. Code có nhánh 409 khi còn khóa, 422 khi khác body, phát lại khi đã hoàn tất. Tăng thời hạn chỉ dời ranh giới.

**Đánh đổi** — Với nghiệp vụ cùng DB, em ưu tiên ràng buộc duy nhất theo mã thao tác và ghi kết quả trong transaction nghiệp vụ. Với tác vụ dài bên ngoài, dùng mã thao tác bền vững, phiên bản chủ sở hữu và khả năng tra kết quả bên đích, đổi lại quy trình phục hồi phức tạp hơn.

**Khi có dữ kiện mới** — B phải đọc kết quả nghiệp vụ đã lưu hoặc chuyển sang đối soát khi chưa rõ. Em thử dừng tiến trình trước và sau commit, chạy hai worker và kiểm tra đúng một tác dụng nghiệp vụ kể cả khi A trở lại muộn.

**Ôn thêm** — Thời hạn khóa 30 giây, TTL 24 giờ, quyền sở hữu khóa và lỗi giữa hai lần ghi.

**Đối chiếu** — [idempotency/idempotency.go](../../internal/platform/idempotency/idempotency.go) · [platform/idempotency.sql](../../db/query/platform/idempotency.sql)

</details>

### 22. Senior · RabbitMQ ngừng 40 phút. Có tiếp tục nhận tạo sản phẩm không?

Outbox đang tăng. Product chấp nhận tìm kiếm trễ 15 phút nhưng không chấp nhận thông báo thành công rồi mất sản phẩm. Em quyết định gì?

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

PostgreSQL còn đủ dung lượng cho khoảng 20 phút ghi ở tốc độ hiện tại. Thời gian khôi phục broker chưa rõ.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em hỏi ai cần thấy sản phẩm ngay, đo tuổi sự kiện chưa phát lâu nhất, tốc độ tăng, dung lượng an toàn và số bản FAILED. Nếu đường ghi còn sẵn sàng, em chỉ nhận khi sản phẩm và outbox cùng commit. Khi đã vượt cam kết 15 phút, thông báo trạng thái chưa đồng bộ và xin quyết định chấp nhận suy giảm, hoặc dừng chức năng cần cam kết đó.

**Đánh đổi** — Tiếp tục ghi giúp người bán nhưng dùng cùng ổ đĩa với giao dịch khác. Chặn sớm bảo vệ toàn hệ thống nhưng làm mất cơ hội bán hàng. Cần ngưỡng dự phòng đủ cho dữ liệu quan trọng và thời gian phản ứng.

**Khi có dữ kiện mới** — Em dừng hoặc hạn chế ghi ít ưu tiên trước khi chạm vùng dự phòng, giao người theo dõi dung lượng và cập nhật mốc tiếp theo. Khi broker hồi phục, phát bù có giới hạn, kiểm tra cả FAILED và đối soát sản phẩm hiển thị được.

**Ôn thêm** — Dual write, transactional outbox và eventual consistency.

**Đối chiếu** — [product/service_ghi.go](../../internal/catalog/product/service_ghi.go) · [outbox/outbox.go](../../internal/platform/outbox/outbox.go) · [mq/mq.go](../../internal/platform/mq/mq.go) · [NestJS · outbox/outbox-publisher.service.ts](../../../flash-sale/backend/src/modules/outbox/outbox-publisher.service.ts) · [Trạng thái sẵn sàng](../../internal/health/checks.go)

</details>

### 23. Senior · Publisher giữ transaction trong lúc gọi broker. Có nên đưa publish ra ngoài?

Nhiều worker đang dùng FOR UPDATE SKIP LOCKED. Broker tăng độ trễ từ 20 ms lên 2 giây. Nhóm muốn commit trước rồi mới publish.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Worker đã nhận batch nhưng chết trước lượt gửi đầu tiên.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em đo thời gian giữ khóa và kết nối, quy mô batch và hàng đợi DB. Chỉ chuyển lệnh gửi ra ngoài khiến hàng PENDING có thể bị chọn lại. Đánh dấu PUBLISHED trước khi gửi lại tạo cửa sổ bỏ sót. Em thử giới hạn batch và thời hạn gửi trước nếu đủ giảm ảnh hưởng.

**Đánh đổi** — Nếu phải tách, em đề xuất claim ngắn có chủ sở hữu, phiên bản và hạn. Commit claim, gửi ngoài transaction rồi chỉ hoàn tất khi phiên bản còn khớp. Cách này trả pool sớm hơn nhưng cần cơ chế thu hồi và chống trùng.

**Khi có dữ kiện mới** — Worker khác thu hồi claim hết hạn bằng cập nhật có điều kiện. Kiểm thử cả lúc worker cũ quay lại sau khi đã gửi. Phiên bản bảo vệ trạng thái DB, còn broker vẫn có thể nhận hai bản cùng event ID.

**Ôn thêm** — [SKIP LOCKED](https://www.postgresql.org/docs/current/sql-select.html#SQL-FOR-UPDATE-SHARE), kích thước batch và thứ tự theo aggregate.

**Đối chiếu** — [NestJS · outbox/outbox-publisher.service.ts](../../../flash-sale/backend/src/modules/outbox/outbox-publisher.service.ts)

</details>

### 24. Middle · Publisher báo thành công nhưng queue đích trống. Em lần theo dấu vết nào?

Một sản phẩm đã commit. Outbox đánh dấu PUBLISHED, không có tài liệu tìm kiếm. Không được phát lại hàng loạt trước khi biết nguyên nhân.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Có publisher confirm và không còn message trong queue. Kỹ sư trực kết luận consumer đã xử lý đúng. Em kiểm chứng thế nào?

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em lấy event ID, kiểm tra exchange, routing key, binding, thông báo unroutable, số message chưa ack, DLQ và dấu xử lý của đúng consumer. Với luồng này còn có sự kiện product-view.updated sau product.created. Em xác minh cả hai bước trước khi tìm ở ES.

**Đánh đổi** — Confirm giúp biết phản hồi ở phía broker. Consumer ack là tín hiệu riêng. Theo dõi đến kết quả nghiệp vụ tốn thêm lưu trữ và liên kết ID nhưng giúp phân biệt mất định tuyến với xử lý chậm.

**Khi có dữ kiện mới** — Queue trống phù hợp cả khi không có binding lẫn khi đã tiêu thụ. Em tìm dấu commit của handler và trạng thái cuối, tái hiện một sự kiện có ID xác định trong môi trường thử trước khi cho phát bù theo danh sách thiếu.

**Ôn thêm** — [RabbitMQ confirms và acknowledgements](https://www.rabbitmq.com/docs/confirms), mandatory return và durable queue.

**Đối chiếu** — [NestJS · outbox/outbox-publisher.service.ts](../../../flash-sale/backend/src/modules/outbox/outbox-publisher.service.ts) · [NestJS · consumers/base-consumer.ts](../../../flash-sale/backend/src/modules/messaging/consumers/base-consumer.ts) · [Consumer của search](../../../flash-sale/backend/src/modules/search/consumers/search-sync.consumer.ts)

</details>

### 25. Middle · Consumer đánh dấu đã xử lý rồi mà kết quả bên ngoài vẫn lặp. Em giải thích ra sao?

Có khóa chính `(event_id, consumer)` và transaction PostgreSQL. Một đồng nghiệp muốn ghi “exactly once” trong tài liệu kiến trúc.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Lần đầu ES nhận ghi thành công, nhưng đường truyền đứt trước khi client thấy phản hồi và transaction DB rollback.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em tách hai phạm vi. Trong DB, chèn dấu xử lý và thay đổi nghiệp vụ cùng transaction giúp lần giao lại bỏ qua phần đã commit. Nếu thiếu event ID, BaseConsumer hiện vẫn xử lý kèm cảnh báo. Ghi ES không rollback cùng DB. Em mô tả bảo đảm riêng cho từng đích.

**Đánh đổi** — Dùng ID tài liệu ổn định khiến ghi lại cùng trạng thái ít rủi ro hơn. Nếu cập nhật có thứ tự, còn phải kiểm soát phiên bản để bản cũ không đè bản mới. Thêm bước đối chiếu làm tăng chi phí đọc.

**Khi có dữ kiện mới** — Em kiểm tra phiên bản nguồn và đích trước khi khôi phục. Test gây mất phản hồi sau ghi ES, phát lại rồi kiểm tra trạng thái cuối, kể cả trường hợp một bản mới hơn đã tới.

**Ôn thêm** — Inbox pattern, at-least-once và [các tình huống giao lại message](https://www.rabbitmq.com/docs/reliability).

**Đối chiếu** — [NestJS · consumers/base-consumer.ts](../../../flash-sale/backend/src/modules/messaging/consumers/base-consumer.ts) · [NestJS · consumers/processed-event.service.ts](../../../flash-sale/backend/src/modules/messaging/consumers/processed-event.service.ts)

</details>

### 26. Middle · DLQ có 50.000 message sau sự cố. Em tổ chức replay thế nào?

Tải mới đang dùng 80% năng lực consumer. Bên vận hành muốn xóa hàng đợi lỗi ngay trong một giờ.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Lô đầu đọc đi đọc lại một message JSON hỏng. Comment và lời gọi nack có vẻ trái nhau.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em giữ bản gốc, phân nhóm theo nguyên nhân, schema và tuổi, kiểm tra chống trùng. Cần xử lý thêm khoảng 13,9 message/giây để hết 50.000 trong một giờ. Tỷ lệ 80% chưa cho biết công suất dư tuyệt đối. Em chạy lô nhỏ và theo dõi độ trễ traffic mới, lỗi lặp và kết quả nghiệp vụ.

**Đánh đổi** — Phát nhanh rút ngắn thời gian dữ liệu thiếu nhưng dễ tái gây quá tải. Cô lập message hỏng giúp phần hợp lệ đi tiếp, đổi lại phải có người xử lý và kiểm kê phần cách ly.

**Khi có dữ kiện mới** — Em dừng vòng phát lỗi, kiểm tra chữ ký thư viện và hành vi broker thử nghiệm với `nack(msg, false, true)`. Chỉ ack bản gốc sau khi xác nhận nơi lưu bền mới. Báo riêng số thành công, còn chờ và cần xử lý thủ công.

**Ôn thêm** — Retry budget, backoff, jitter, poison message và [phân biệt DLX với DLQ](https://www.rabbitmq.com/docs/dlx). Đối chiếu tham số thực của mã replay với phiên bản thư viện đang dùng.

**Đối chiếu** — [NestJS · outbox/outbox-publisher.service.ts](../../../flash-sale/backend/src/modules/outbox/outbox-publisher.service.ts) · [NestJS · consumers/base-consumer.ts](../../../flash-sale/backend/src/modules/messaging/consumers/base-consumer.ts) · [NestJS · consumers/search-sync.consumer.ts](../../../flash-sale/backend/src/modules/search/consumers/search-sync.consumer.ts) · [Mã phát lại DLQ](../../../flash-sale/backend/src/modules/search/services/search-dlq.service.ts)

</details>

### 27. Senior · Một sản phẩm đã xóa lại xuất hiện sau khi đồng bộ. Em tìm nguyên nhân ở đâu?

Ba sự kiện tạo, sửa, xóa đều có ID khác nhau và đều đã qua dedup. Search team nói thứ tự đã được bảo đảm nhờ outbox.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Worker A đọc bản cũ trước khi xóa nhưng gửi sang ES sau thao tác xóa của worker B.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em dựng timeline theo product ID, thời điểm commit nguồn, phiên bản read model, thời điểm đọc và ghi đích. Chờ product-view.updated giảm lỗi đọc trước khi view tồn tại. Hai event hợp lệ khác nhau vẫn có thể hoàn tất ngược thứ tự. Em loại trừ cache cũ bằng cách so trực tiếp view và tài liệu ES.

**Đánh đổi** — Tuần tự hóa theo sản phẩm đơn giản hóa thứ tự nhưng một khóa nóng có thể dồn việc. Kiểm tra phiên bản tại đích cho phép xử lý song song nhưng phải giữ thông tin về lần xóa đủ lâu.

**Khi có dữ kiện mới** — Em đề xuất phiên bản tăng đơn điệu từ nguồn và dấu xóa có phiên bản để từ chối bản cũ. Kiểm thử thứ tự cập nhật, xóa, cập nhật cũ và phát lại sau thời gian lưu dấu. Lập danh sách ID thật sự lệch để tái đồng bộ.

**Ôn thêm** — Read model, quan hệ nhân quả và [near real-time search](https://www.elastic.co/docs/manage-data/data-store/near-real-time-search).

**Đối chiếu** — [NestJS · consumers/search-sync.consumer.ts](../../../flash-sale/backend/src/modules/search/consumers/search-sync.consumer.ts) · [NestJS · services/search-sync.service.ts](../../../flash-sale/backend/src/modules/search/services/search-sync.service.ts) · [Kiểm soát cập nhật đồng thời trong ES](https://www.elastic.co/docs/reference/elasticsearch/rest-apis/optimistic-concurrency-control)

</details>

### 28. Senior · Cảnh báo tồn kho âm giữa đợt sale. Có dừng chiến dịch ngay không?

Mỗi phút dừng đều mất doanh thu. Dashboard báo một SKU âm, log Lua cho thấy lần trừ vượt tồn đã được bù trong cùng script. Em làm gì trong năm phút đầu?

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Redis hiện không âm. Số đơn thấp hơn hạn mức nhưng có đơn mua nhiều sản phẩm.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em yêu cầu người trực xác nhận SKU, chiến dịch, thời điểm metric và nguồn số liệu. Nếu chưa loại trừ bán vượt, tạm chặn nhận mới trong phạm vi nhỏ nhất hệ thống hỗ trợ. Em đối chiếu tổng số lượng từng SKU trên đơn còn hiệu lực, phần giữ chỗ và phân bổ, tránh lấy số đơn làm số sản phẩm.

**Đánh đổi** — Dừng rộng giảm rủi ro phát sinh cam kết không giao được nhưng ảnh hưởng SKU khỏe. Nếu chỉ có công tắc toàn hệ thống, em nêu chi phí và xin quyết định khẩn theo thẩm quyền trong lúc điều tra song song.

**Khi có dữ kiện mới** — Em chưa mở lại chỉ vì Redis đã về 0. Giao nhóm đơn hàng xác nhận số lượng, nhóm vận hành kiểm tra hiệu lực chặn. Chỉ mở hạn chế khi cân đối đúng và đường ghi đã được xác minh. Hủy hoặc hoàn tiền phải theo chính sách đã duyệt.

**Ôn thêm** — [Tính nguyên tử của Lua trong Redis](https://redis.io/docs/latest/develop/programmability/eval-intro/), rollback và ảnh hưởng của script chạy lâu.

**Đối chiếu** — [NestJS · lua/flash_purchase.lua](../../../flash-sale/backend/src/modules/flash-sale/lua/flash_purchase.lua) · [NestJS · lua/flash_purchase.spec.ts](../../../flash-sale/backend/src/modules/flash-sale/lua/flash_purchase.spec.ts) · [Runbook tồn kho](../../../flash-sale/docs/runbooks/flash-sale-oversell.md) · [Đối soát](../../../flash-sale/backend/src/modules/flash-sale/workers/flash-sale-reconcile.service.ts)

</details>

### 29. Senior · Redis đã trừ tồn, client timeout và chưa thấy đơn. Có cộng lại ngay?

Đội hỗ trợ muốn trả hàng về kho sau 30 giây để tiếp tục bán. Dữ liệu tra cứu hiện lấy từ một bản sao đọc.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Lúc chuẩn bị bù thì đơn xuất hiện trên DB chính. Một sự kiện hủy khác cũng đang chờ xử lý.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em tìm mã thao tác, kiểm tra DB có thẩm quyền và trạng thái thanh toán, phân biệt chưa ghi, đã commit nhưng chưa thấy, và còn đang chạy. Nếu chưa xác định được, giữ trạng thái chờ đối soát. Quy trình hiện có cơ chế bù và đối soát cuối chiến dịch, chưa đủ để hứa xử lý mọi lỗi trong 30 giây.

**Đánh đổi** — Bù sớm phục hồi khả năng bán nhưng có thể bán vượt. Giữ chỗ quá lâu làm hụt doanh thu. Em đặt thời hạn xử lý ngoại lệ, người phụ trách và lượng tồn tối đa có thể treo.

**Khi có dữ kiện mới** — Khi đã thấy đơn thật, em bỏ yêu cầu bù do timeout. Nếu hủy hợp lệ, chỉ một chuyển trạng thái được nhả tồn, có mã chống lặp. Thử cả hai thứ tự sự kiện rồi đối chiếu đơn, tồn và lịch sử bù.

**Ôn thêm** — Compensation, reconciliation, nguồn dữ liệu chuẩn và cách kiểm thử dừng tiến trình giữa hai lần ghi.

**Đối chiếu** — [NestJS · lua/flash_compensate.lua](../../../flash-sale/backend/src/modules/flash-sale/lua/flash_compensate.lua) · [NestJS · workers/flash-sale-reconcile.service.ts](../../../flash-sale/backend/src/modules/flash-sale/workers/flash-sale-reconcile.service.ts) · [NestJS · saga/order-saga.orchestrator.ts](../../../flash-sale/backend/src/modules/saga/order-saga.orchestrator.ts)

</details>

### 30. Middle · Admin tắt tính năng, API trả 500 nhưng một số máy đã tắt. Có bấm lại?

Go ghi DB rồi xóa cache Redis và publish để Nest xóa cache cục bộ. Khách hàng vẫn có lúc đi qua tính năng vừa bị tắt.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

DB đã ghi version mới. Một subscriber mất kết nối lúc publish và sau đó kết nối lại.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em đọc trạng thái và version đã commit, audit, cache dùng chung và trạng thái hiệu lực trên từng máy. HDel lỗi được cảnh báo, lỗi Publish có thể đi ra thành lỗi API. Bấm lại dễ ghi đè thay đổi khác. Em xác định đây là cờ hiển thị hay công tắc ảnh hưởng an toàn.

**Đánh đổi** — Pub/Sub có độ trễ thấp khi các máy đang kết nối. Đọc lại theo version hoặc TTL giới hạn thời gian lệch nhưng tăng tải. Với công tắc quan trọng, em cần đường chặn độc lập khi chưa chắc trạng thái.

**Khi có dữ kiện mới** — Em làm mới cache từ nguồn chuẩn hoặc cô lập máy lệch theo quy trình, xác minh qua từng replica. Khi subscriber nối lại, đề xuất đối chiếu version và đo thời gian từ lúc admin đổi đến lúc mọi máy áp dụng.

**Ôn thêm** — Cache nhiều tầng, [Redis Pub/Sub](https://redis.io/docs/latest/develop/pubsub/) và kiểm thử khác kênh để loại trừ kết quả dương tính giả.

**Đối chiếu** — [featureflag/invalidate.go](../../internal/featureflag/invalidate.go) · [api/featureflag_xuyen_test.go](../../cmd/api/featureflag_xuyen_test.go) · [docs/cutover-log.md](../cutover-log.md) · [Luồng cập nhật](../../internal/featureflag/service.go)

</details>

<a id="trust"></a>

## 31–40 · Tìm kiếm, bảo mật và vận hành

Chỉ rõ chức năng nào được phép suy giảm, dữ liệu nào phải giữ bí mật và lỗi nào buộc phải từ chối thao tác.

### 31. Senior · ES lỗi, fallback chạy tốt nhưng đăng nhập bắt đầu timeout. Em hy sinh chức năng nào?

Search có FTS dự phòng, tối đa 24 kết quả. Độ trễ đăng nhập tăng cùng thời điểm. Product yêu cầu giữ đầy đủ cả hai.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Biểu đồ cho thấy thời gian chờ pool tăng, CPU DB gần trần. Readiness vẫn phụ thuộc vào ES.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em xác định còn bao nhiêu replica nhận được traffic, tách chờ pool theo route, kiểm tra tải FTS và truy vấn đăng nhập. Nếu dùng chung tài nguyên gây lan lỗi, em ưu tiên đăng nhập và thao tác ghi, giới hạn lượt FTS đồng thời, tạm trả lỗi có thể thử lại cho phần tìm kiếm vượt giới hạn.

**Đánh đổi** — Điều tiết search giảm khả năng khám phá sản phẩm nhưng giữ giao dịch cốt lõi. Pool tách biệt giới hạn số kết nối từng nhóm, vẫn chia sẻ CPU và I/O. Em kiểm tra cả rủi ro mọi pod cùng bị rút khỏi cân bằng tải.

**Khi có dữ kiện mới** — Em không bỏ readiness ngay trong sự cố. Khôi phục dependency, mở lại từng phần khi chờ pool và tỷ lệ đăng nhập thành công về ngưỡng đã thống nhất. Sau đó thử mất ES với tải đầy đủ để quyết định tách trạng thái suy giảm khỏi readiness chung.

**Ôn thêm** — Timeout budget, load shedding và phân biệt cache miss với lỗi Redis.

**Đối chiếu** — [search/service.go](../../internal/search/service.go) · [search/store_dynamic.go](../../internal/search/store_dynamic.go) · [search/service_test.go](../../internal/search/service_test.go) · [Readiness](../../internal/health/checks.go) · [Lỗi lan truyền](https://sre.google/sre-book/addressing-cascading-failures/)

</details>

### 32. Middle · Tỷ lệ breaker mở tăng nhưng cụm Elasticsearch vẫn xanh. Có tăng timeout?

Log cho thấy nhiều fallback. Một đội muốn tăng timeout gấp đôi, đội khác muốn giảm ngưỡng lỗi để mở breaker sớm.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Các lỗi tăng sau khi mobile phát hành phiên bản mới. Nhiều request mang cursor là mảng sai số phần tử và ES trả 400.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em tách lỗi mạng, timeout, 4xx, lỗi ánh xạ và lượt bị breaker từ chối. Code hiện có thể đưa cả lỗi đầu vào ES vào thống kê thất bại. Cluster health xanh chỉ phản ánh một phần sức khỏe. Em xem phân bố lỗi theo phiên bản client và phát lại một đầu vào đã loại dữ liệu nhạy cảm.

**Đánh đổi** — Timeout dài hơn có ích khi ES chỉ chậm tạm thời nhưng giữ tài nguyên lâu. Hạ ngưỡng quá nhạy có thể khiến lỗi của một nhóm client đẩy cả người dùng khác sang FTS.

**Khi có dữ kiện mới** — Em đề xuất kiểm tra hình dạng cursor trước khi gọi ES và thống nhất hành vi lỗi với mobile. Chỉ tách các lỗi đã xác định khỏi thống kê sức khỏe sau khi thử tương thích. Test thêm timeout thật để tránh che sự cố backend.

**Ôn thêm** — Rolling window, ngưỡng tối thiểu và kiểm thử bằng đồng hồ giả.

**Đối chiếu** — [breaker/breaker.go](../../internal/platform/breaker/breaker.go) · [breaker/opossum_test.go](../../internal/platform/breaker/opossum_test.go) · [Giải mã cursor](../../internal/search/cursor.go) · [Điều kiện fallback](../../internal/search/service.go)

</details>

### 33. Middle · Một key nóng làm ES nhận hàng trăm truy vấn giống nhau dù đã có khóa Redis. Vì sao?

Khóa sống 5 giây. Request không lấy được khóa chờ 3 lần, mỗi lần 250 ms. Truy vấn phổ biến mất 1,2 giây.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Đội kinh doanh cho phép tên sản phẩm cũ 30 giây nhưng không chấp nhận hiển thị giá khuyến mãi hết hạn.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em dựng timeline. Sau khoảng 750 ms, nhiều request chưa thấy cache sẽ tự tính, dù khóa chưa hết. Em đo số lần tự tính theo nhóm truy vấn và số truy vấn thực tới ES. Chỉ tăng TTL khóa không sửa cửa sổ chờ này.

**Đánh đổi** — Gom request cùng key trong tiến trình giảm truy vấn lặp nhưng mỗi replica vẫn có một lượt. Kéo dài thời gian chờ tăng độ trễ và dễ giữ nhiều kết nối. Dùng cache cũ cần biết trường nào được phép cũ.

**Khi có dữ kiện mới** — Em tách dữ liệu ít thay đổi khỏi dữ liệu giá nếu chi phí chấp nhận được. Nếu chưa tách được, không dùng response cũ chứa giá hết hạn. Thử tải key nóng, kiểm tra cả số truy vấn ES, p99 và giá qua mốc hết hạn.

**Ôn thêm** — Cache stampede, TTL jitter, singleflight và giới hạn của khóa có thời hạn.

**Đối chiếu** — [search/cache.go](../../internal/search/cache.go) · [search/cache_integration_test.go](../../internal/search/cache_integration_test.go)

</details>

### 34. Senior · Trang kết quả lặp hoặc thiếu khi bảng xếp hạng thay đổi. Có cần snapshot cho mọi người?

Người mua duyệt sản phẩm và chuyên viên xuất báo cáo đều đang dùng search_after. Cùng một sản phẩm có thể đổi điểm giữa hai trang.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Báo cáo phải tái hiện được trong 90 ngày, trong khi người mua muốn thấy giá mới.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em xác nhận yêu cầu nhất quán theo luồng. Product ID cuối thứ tự giúp phân biệt các dòng đồng điểm. Khi điểm thay đổi, vị trí có thể vượt qua cursor. Với duyệt thông thường, em chấp nhận danh sách thay đổi và kiểm tra lại dữ liệu quan trọng tại giao dịch.

**Đánh đổi** — PIT giữ góc nhìn nhất quán trong lúc xuất nhưng giữ tài nguyên index và cần quản lý vòng đời. Tạo cho từng khách duyệt tốn chi phí mà vẫn phải cập nhật giá khi mua.

**Khi có dữ kiện mới** — Em dùng snapshot có hạn cho tác vụ xuất, lưu báo cáo bất biến, phiên bản truy vấn, thời điểm và checksum theo quy định truy cập. Nếu phải chạy lại phép tính, còn phải giữ nguồn dữ liệu tương ứng. PIT ngắn hạn không đáp ứng lưu trữ 90 ngày.

**Ôn thêm** — [Phân trang bằng search_after và PIT](https://www.elastic.co/docs/reference/elasticsearch/rest-apis/paginate-search-results).

**Đối chiếu** — [search/cursor.go](../../internal/search/cursor.go) · [search/es_search.go](../../internal/search/es_search.go) · [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go)

</details>

### 35. Senior · Có báo cáo seller A sửa được sản phẩm B. Em xử lý khi chưa tái hiện được ra sao?

Ảnh chụp cho thấy 200 nhưng người báo cáo chỉ cung cấp thời gian và ID sản phẩm. Đây là giả định diễn tập về phân quyền.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Bản ghi audit cho thấy sản phẩm được chuyển chủ giữa lúc kiểm tra quyền và lúc cập nhật.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em mở luồng xử lý sự cố bảo mật, giới hạn truy cập chứng cứ, truy theo thời gian, actor, shop, tài nguyên, route, phiên bản và thay đổi thật của DB. Nếu còn nguy cơ ghi chéo, tạm giới hạn route liên quan. Em tái hiện bằng hai tài khoản thử đã được phép, không dùng dữ liệu khách làm ca thử.

**Đánh đổi** — Guard tập trung giữ chính sách nhất quán nhưng kết quả kiểm tra sớm có thể hết hiệu lực. Ràng buộc khi ghi hoặc khóa dữ liệu sở hữu trong transaction tăng chi phí và đòi hỏi phối hợp với luồng chuyển chủ.

**Khi có dữ kiện mới** — Em xác định thời điểm quyền phải đúng theo nghiệp vụ, ép hai lịch xen kẽ trong test và xác nhận lần bị từ chối không tạo outbox. Phối hợp bảo mật đánh giá phạm vi lịch sử trước khi mở lại.

**Ôn thêm** — [OWASP Authorization](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html), BOLA và thứ tự middleware.

**Đối chiếu** — [guard/guard.go](../../internal/platform/guard/guard.go) · [rbac/chusohuu.go](../../internal/iam/rbac/chusohuu.go) · [rbac/coquyen.go](../../internal/iam/rbac/coquyen.go)

</details>

### 36. Senior · Tăng độ chặt khi kiểm JWT có thể làm người dùng hợp lệ bị đăng xuất. Em rollout thế nào?

Verifier Go yêu cầu loại access, sub và sid, giới hạn họ HMAC, nhưng cho phép exp vắng. Đội bảo mật yêu cầu bắt buộc exp và thuật toán cụ thể.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Một nguồn phát token cũ không có exp. Có nghi ngờ khóa ký của chính nguồn đó đã lộ.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em kiểm kê tất cả nguồn phát và đường xác minh ở Go, NestJS và kết nối dài. Khi nâng chuẩn có kế hoạch, sửa bên phát trước, đo số token sẽ bị từ chối bằng lý do tổng hợp và có hạn chót chuyển đổi. Không ghi token vào log.

**Đánh đổi** — Chuyển dần giảm đăng nhập lại nhưng kéo dài thời gian tin cậy bản cũ. Nếu có nguy cơ lộ khóa thì chi phí duy trì tin cậy lớn hơn gián đoạn có kiểm soát.

**Khi có dữ kiện mới** — Em kích hoạt quy trình ứng phó cùng nhóm bảo mật, ngừng tin khóa nghi lộ ở các verifier liên quan, xử lý phiên hiện hữu và cấp lại bằng nguồn đáng tin. Xác minh token cũ bị từ chối ở cả hai backend. Không dùng lại khóa nghi lộ để rollback.

**Ôn thêm** — [RFC 8725 về JWT](https://www.rfc-editor.org/rfc/rfc8725.html) và vòng đời khóa ký.

**Đối chiếu** — [authn/jwt.go](../../internal/platform/authn/jwt.go) · [authn/jwt_test.go](../../internal/platform/authn/jwt_test.go)

</details>

### 37. Senior · Test đang xanh vì tái hiện được lỗi logout và refresh. Em sửa test hay sửa code?

Bộ test NB-035 mô tả token mồ côi hoặc phiên được ghi lại do thao tác xen kẽ. Một bên muốn giữ tương thích, bên kia muốn sửa ngay trên Go.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Trong tuần tới, một nửa lượt refresh vẫn có thể vào NestJS cũ và cả hai dùng cùng Redis.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em tách test mô tả hành vi hiện tại khỏi yêu cầu an toàn mong muốn. Xác nhận tác động bằng lịch chạy có kiểm soát, phân biệt key còn sót với việc truy cập thực sự được chấp nhận. Đề xuất logout đã xác nhận phải ngăn cấp lại từ phiên cũ.

**Đánh đổi** — Sửa riêng Go nhanh hơn nhưng NestJS vẫn có thể ghi lại trạng thái. Sửa đồng bộ phải phối hợp phát hành. Em đề xuất kiểm tra phiên bản thu hồi và cập nhật có điều kiện ngay khi cấp phiên, dưới cùng quy ước ở mọi writer.

**Khi có dữ kiện mới** — Em giữ ca cũ làm bằng chứng, thêm test Go–Nest theo cả hai chiều và ghi nhận khác biệt có chủ đích. Nếu chưa nâng cả hai, tạm đưa cặp thao tác về một triển khai đã xác minh an toàn hoặc giới hạn refresh theo mức rủi ro.

**Ôn thêm** — Refresh token rotation, thu hồi theo phiên và [RFC 9700, mục 4.14](https://www.rfc-editor.org/rfc/rfc9700.html#section-4.14).

**Đối chiếu** — [auth/service.go](../../internal/iam/auth/service.go) · [auth/dua_nb035_test.go](../../internal/iam/auth/dua_nb035_test.go)

</details>

### 38. Middle · Frontend báo 403 sau đổi domain và xin tắt CSRF trong một giờ. Em trả lời gì?

Lỗi chỉ xảy ra trên trình duyệt, chủ yếu ở request ghi. Backend vừa đổi route cùng lúc frontend đổi cấu hình cookie.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

JWT hợp lệ. Trình duyệt gửi cookie phiên nhưng frontend không đọc được cookie XSRF ở domain mới.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em xác định chính xác guard từ chối, so cùng loại request qua đường cũ và mới. Kiểm tra phạm vi cookie, Secure, SameSite, origin và việc gửi header theo thông tin đã che giá trị. Ở route được bảo vệ, CSRF có thể từ chối trước khi guard quyền chạy.

**Đánh đổi** — Tắt kiểm tra mở rộng rủi ro cho mọi thao tác ghi dùng cookie. Quay lại cấu hình frontend đã chạy tốt làm chậm phát hành nhưng giữ nguyên chính sách. Mở rộng domain cookie cũng tăng số host được tin.

**Khi có dữ kiện mới** — Em ưu tiên khôi phục đường hợp lệ trong phạm vi host đã phê duyệt. Test cả thao tác hợp lệ, thiếu header và origin không được phép. Chỉ mở rộng traffic sau khi đo tỷ lệ 403 theo nguyên nhân.

**Ôn thêm** — [OWASP CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html) và khác biệt giữa CSRF, CORS và XSS.

**Đối chiếu** — [authn/csrf.go](../../internal/platform/authn/csrf.go) · [api/csrf_router_test.go](../../cmd/api/csrf_router_test.go)

</details>

### 39. Senior · Redis chập chờn. Cho qua rate limit để giữ dịch vụ hay từ chối?

Đăng nhập, đọc catalog và thao tác quản trị có chi phí và rủi ro khác nhau. Hai backend cùng đọc khóa Redis. Em phải ra quyết định theo route.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Nhiều khách hàng hợp lệ dùng chung IP doanh nghiệp. Nếu giới hạn theo IP, hàng trăm nhân viên cùng bị chặn.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em kiểm tra từng lớp. Sliding window hiện cho qua khi Redis lỗi, token bucket tùy cấu hình và loại lỗi. Việc bỏ giới hạn không tự làm auth hay session hoạt động. Em ưu tiên giới hạn cục bộ có trần cho đọc công khai, giới hạn chặt hơn với login và từ chối thao tác đặc quyền nếu không xác minh được quyền.

**Đánh đổi** — Giới hạn cục bộ giữ dịch vụ nhưng tổng hạn mức tăng theo replica. Theo IP đơn giản, dễ ảnh hưởng mạng NAT. Em kết hợp danh tính đã xác minh khi có với trần tổng và tín hiệu mạng đáng tin cậy.

**Khi có dữ kiện mới** — Em kiểm thử nhiều người dùng sau một IP, đo tỷ lệ chặn nhầm theo nhóm và số lượt thực tới backend. Kiểm tra cả hai backend khi Redis hồi phục để tránh cửa sổ cấp quota gấp đôi.

**Ôn thêm** — Burst, clock skew, trusted proxy và chọn khóa theo user hoặc IP.

**Đối chiếu** — [ratelimit/ratelimit.go](../../internal/platform/ratelimit/ratelimit.go) · [ratelimit/token_bucket.lua](../../internal/platform/ratelimit/token_bucket.lua) · [proxy/proxy.go](../../internal/proxy/proxy.go) · [mirror/mirror.go](../../internal/platform/mirror/mirror.go) · [Cấu hình token bucket](../../internal/platform/ratelimit/tokenbucket.go)

</details>

### 40. Senior · Nếu ghi audit thất bại, em có cho một lệnh quản trị thành công không?

Một số sự kiện xác thực hiện ghi nền. Luồng ẩn danh hóa có ghi audit trong transaction. Nhóm muốn chuẩn hóa bằng cách đưa tất cả sang hàng đợi.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Khách hàng yêu cầu mọi lần thay đổi quyền phải truy vết được kể cả khi hệ thống thu log bên ngoài ngừng hoạt động.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em phân loại sự kiện theo hậu quả mất dấu. Với thay đổi quyền, em yêu cầu một bản ghi bền vững cùng transaction có actor, mục tiêu, hành động, thời gian, kết quả và ID liên hệ. Thao tác bị từ chối hoặc rollback cần đường audit riêng nếu cũng bắt buộc ghi.

**Đánh đổi** — Ghi đồng bộ tăng độ trễ và có thể chặn thay đổi khi DB lỗi. Đẩy thẳng tác vụ nền đơn giản nhưng có khoảng mất dấu. Em chọn lưu tại chỗ rồi chuyển bất đồng bộ với giới hạn quyền, thời gian lưu và cảnh báo tồn.

**Khi có dữ kiện mới** — Khi bộ thu ngoài lỗi, em cho phép tiếp tục nếu bản ghi bắt buộc đã lưu an toàn và còn đủ dung lượng. Nếu không thể lưu, từ chối thay đổi thuộc chính sách ấy. Thử dừng bộ thu, phục hồi và đối chiếu từng ID.

**Ôn thêm** — [OWASP Logging](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html), retention và phân quyền truy cập audit.

**Đối chiếu** — [audit/audit.go](../../internal/platform/audit/audit.go) · [audit/mask.go](../../internal/platform/audit/mask.go) · [auth/store.go](../../internal/iam/auth/store.go)

</details>

<a id="edr"></a>

## 41–50 · Thiết kế EDR và chịu trách nhiệm triển khai

Toàn bộ vòng này là tình huống giả định. Mã Flash Sale chỉ minh họa kinh nghiệm có thể vận dụng. Khi nói về EDR, hãy phân biệt điều đã làm và thiết kế em đề xuất.

### 41. Middle · 10.000 Agent gửi 2 sự kiện mỗi giây. Em xin bao nhiêu dung lượng đệm?

Mỗi sự kiện dài 1.000 byte. Worker có thể dừng 5 phút. Khi phục hồi, nó xử lý được 30.000 sự kiện/giây. Hãy ước lượng và nói rõ điều chưa biết.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Đúng lúc worker phục hồi, lượng gửi tăng gấp đôi trong 10 phút do Agent kết nối lại. Bao lâu mới hết tồn?

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Tải nền là 20.000 sự kiện/giây hay 20 MB/s, khoảng 1,728 TB/ngày theo hệ thập phân. Dừng 300 giây tạo 6 triệu sự kiện, tương đương 6 GB thô. Với tải bình thường, công suất dư 10.000/giây cần 600 giây để xử lý hết. Em còn cần phân bố kích thước, mức nén, bản sao, phần phụ trội và dung lượng dự phòng.

**Đánh đổi** — Đệm lớn hấp thụ gián đoạn nhưng tăng chi phí và tuổi cảnh báo. Tăng công suất xử lý giảm thời gian tồn nếu đích ghi còn chịu được. Em ưu tiên đo tuổi sự kiện theo độ quan trọng.

**Khi có dữ kiện mới** — Trong 600 giây tăng tải, đầu vào 40.000/giây vượt công suất 10.000/giây, tích thêm 6 triệu sự kiện. Đỉnh là 12 GB thô. Sau khi về tải nền cần 20 phút nữa, tổng 30 phút từ lúc worker trở lại.

**Ôn thêm** — [gRPC flow control](https://grpc.io/docs/guides/flow-control/), hàng đợi có giới hạn, batch và chống reconnect đồng loạt.

**Liên hệ dự án** — [proxy/proxy.go](../../internal/proxy/proxy.go) · [NestJS · load-test/flash-sale.js](../../../flash-sale/load-test/flash-sale.js)

</details>

### 42. Senior · Agent đặt sau NAT và có nơi chặn HTTP/2. Có chọn gRPC hai chiều làm đường duy nhất?

Server phải chuyển policy và nhận trạng thái từ Windows, Linux. Một nhóm khách hàng chỉ cho phép kết nối đi ra qua proxy doanh nghiệp.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

15% thiết bị không giữ được stream quá một phút. Một lệnh đã được gửi nhưng server mất kết nối trước khi thấy kết quả.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em hỏi hạn giao lệnh theo loại, mức hỗ trợ proxy và khả năng lưu tạm trên Agent. Em thử stream do Agent khởi tạo ở mạng hỗ trợ. Với mạng hạn chế, cân nhắc HTTPS polling có phiên bản, lịch lệch nhau và hạn chờ. Hai đường phải dùng chung mô hình command ID, quyền và trạng thái.

**Đánh đổi** — Stream giảm độ trễ nhưng có chi phí kết nối dài và phục hồi phiên. Polling dễ đi qua proxy hơn nhưng tốn request và trễ đến chu kỳ sau. Duy trì cả hai tăng ma trận kiểm thử nên cần dữ liệu khách hàng để biện minh.

**Khi có dữ kiện mới** — Em đánh dấu chưa biết kết quả, hỏi lại bằng ID cũ. Với lệnh không thể lặp an toàn, cần Agent lưu kết quả và đối soát trước khi cấp lại. Em theo dõi tỷ lệ hoàn tất đúng hạn theo loại mạng thay vì chỉ đếm lượt gửi.

**Ôn thêm** — [Bốn kiểu RPC](https://grpc.io/docs/what-is-grpc/core-concepts/), [deadline](https://grpc.io/docs/guides/deadlines/) và tương thích Protobuf.

**Liên hệ dự án** — [NestJS · realtime/realtime-session.registry.ts](../../../flash-sale/backend/src/core/realtime/realtime-session.registry.ts) · [idempotency/idempotency.go](../../internal/platform/idempotency/idempotency.go)

</details>

### 43. Senior · Một chứng thư Agent bị nghi sao chép trong khi stream vẫn mở. Em thu hồi thế nào?

EDR dùng mTLS và lưu danh tính theo tenant. Đội vận hành đề nghị chỉ chặn lần bắt tay TLS tiếp theo. Có máy offline nhiều ngày.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Hai kết nối mang cùng danh tính, một kết nối có thể là máy hợp lệ. Khách hàng yêu cầu giữ khả năng nhận telemetry.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em xác định phạm vi theo tenant, Agent và chứng thư đã xác minh, kiểm tra lịch sử cấp phát và tạm ngừng quyền truy cập nhạy cảm. Chặn danh tính nghi lộ trên các gateway, đóng phiên liên quan và kiểm tra lại quyền khi gửi lệnh. Hạn chứng thư không tự giải quyết mọi stream hiện hữu.

**Đánh đổi** — Cắt cả hai có thể gây khoảng trống giám sát. Tin cả hai có thể đưa dữ liệu giả vào điều tra. Nếu chính sách cho phép, cô lập telemetry chưa xác minh khỏi luồng tin cậy, giới hạn lưu lượng và tuyệt đối tách quyền nhận lệnh.

**Khi có dữ kiện mới** — Em phối hợp chủ máy xác minh ngoài kênh nghi ngờ, cấp lại khóa theo quy trình tin cậy, thử kết nối mới và phiên cũ trên nhiều gateway. Agent offline phải kiểm tra lại khi quay về. Ghi audit cho cả thời gian mất quan sát.

**Ôn thêm** — [crypto/tls](https://pkg.go.dev/crypto/tls#Config), [xác thực gRPC](https://grpc.io/docs/guides/auth/), CA, SAN và thời hạn chứng thư.

**Liên hệ dự án** — [NestJS · base/ingress.yaml](../../../flash-sale/deploy/k8s/base/ingress.yaml) · [NestJS · realtime/realtime-session.registry.ts](../../../flash-sale/backend/src/core/realtime/realtime-session.registry.ts)

</details>

### 44. Senior · Khách hàng hỏi “sau khi server trả ACK, có mất telemetry không?” Em cam kết gì?

Hệ thống có gateway, broker, worker chuẩn hóa, kho lưu bền và ES. Agent có thể giữ dữ liệu cục bộ và gửi lại. Hãy chọn chính xác thời điểm ACK.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Một vùng hạ tầng mất hoàn toàn ngay sau ACK. Bản sao liên vùng chậm 30 giây.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em hỏi loại sự cố cần chịu, lượng dữ liệu được phép mất và hạn hiển thị trong giao diện. Em xác thực tenant, kiểm tra batch, gán ID ổn định, rồi ACK khi tầng lưu bền xác nhận theo chính sách đã thỏa thuận. Phân biệt đã nhận bền với đã lập chỉ mục. ACK bị mất phải cho phép gửi lại cùng ID.

**Đánh đổi** — Chờ ES làm chậm xác nhận và dồn tải về Agent khi tìm kiếm lỗi. ACK sau lưu bền cho phép xử lý lại nhưng cần quản lý tồn và đối soát. Chờ bản sao liên vùng tăng độ trễ và phụ thuộc kết nối giữa vùng.

**Khi có dữ kiện mới** — Với sao chép bất đồng bộ, em không cam kết mất 0 sự kiện đã ACK khi mất cả vùng. Nếu yêu cầu đó bắt buộc, sửa ranh giới ACK để có xác nhận ở miền lỗi độc lập hoặc thương lượng lại cam kết. Diễn tập bằng cách đối chiếu tập ID đã ACK với dữ liệu phục hồi.

**Ôn thêm** — Mốc xác nhận bền vững, replay, phân vùng dữ liệu, cách ly tenant và phục hồi từ bản sao lưu.

**Liên hệ dự án** — [NestJS · consumers/processed-event.service.ts](../../../flash-sale/backend/src/modules/messaging/consumers/processed-event.service.ts) · [NestJS · consumers/search-sync.consumer.ts](../../../flash-sale/backend/src/modules/search/consumers/search-sync.consumer.ts) · [search/service.go](../../internal/search/service.go)

</details>

### 45. Middle · Thiết kế Elasticsearch cho Threat Hunting khi Agent liên tục thêm thuộc tính mới.

Đội điều tra cần tìm hash chính xác, tìm nội dung mô tả và lọc theo máy, tenant, khoảng thời gian. Nhóm Agent muốn gửi mọi trường mà không cần báo trước.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Bản cập nhật Linux đổi một trường từ số thành chuỗi. Hàng đợi lỗi tăng nhanh, còn Windows vẫn bình thường.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em định nghĩa schema lõi có phiên bản. Hash và định danh dùng trường phù hợp khớp chính xác, mô tả dùng text, thời gian dùng date. Tenant lấy từ danh tính đã xác thực và được ép vào phạm vi truy vấn phía server. Thuộc tính mở rộng giữ ở vùng có giới hạn, chỉ lập chỉ mục các trường đã duyệt.

**Đánh đổi** — Tự động lập chỉ mục giúp điều tra trường mới ngay nhưng dễ tăng số trường và xung đột kiểu. Kiểm soát mapping chặt hơn đòi hỏi quy trình bổ sung trường và đôi khi phải lập chỉ mục lại.

**Khi có dữ kiện mới** — Em cô lập đúng nguồn và phiên bản lỗi, lưu bản thô có kiểm soát để phát lại, tiếp tục xử lý bản hợp lệ. Thử bộ chuyển đổi trên mẫu lỗi và theo dõi tỷ lệ từ chối từng nền tảng trước khi chạy bù.

**Ôn thêm** — [Query context và filter context](https://www.elastic.co/docs/reference/query-languages/query-dsl/query-dsl-bool-query), aggregation và [kiểu text](https://www.elastic.co/docs/reference/elasticsearch/mapping-reference/text).

**Liên hệ dự án** — [search/es_search.go](../../internal/search/es_search.go) · [search/es_search_test.go](../../internal/search/es_search_test.go) · [Dynamic mapping](https://www.elastic.co/docs/reference/elasticsearch/mapping-reference/dynamic) · [Kiểm tra quyền](../../internal/platform/guard/perm.go)

</details>

### 46. Senior · Một IoC khớp 80.000 máy trong vài phút. Tự động cô lập tất cả hay chờ người duyệt?

Nguồn IoC có uy tín nhưng nhiều máy chạy cùng phần mềm doanh nghiệp. SOC cần quyết định trong 10 phút và không thể đọc từng cảnh báo.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Đội quản trị xác nhận vừa triển khai phần mềm mới. Một nhóm máy nhỏ có thêm hành vi bất thường độc lập.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em xác nhận loại IoC, độ mới, nguồn, phiên bản luật, mức phổ biến nền và mức quan trọng của máy. Gom theo tenant, phần mềm và cửa sổ thời gian nhưng giữ liên kết sự kiện gốc. Phân công một người xác minh nguồn, một người đối chiếu mẫu đại diện và một người phụ trách liên lạc SOC.

**Đánh đổi** — Tự động hóa rộng giảm thời gian phản ứng nhưng có thể gây gián đoạn diện rộng khi báo nhầm. Chờ duyệt từng máy làm chậm xử lý nhóm rủi ro cao. Em đề xuất phân tầng theo bằng chứng và phạm vi đã được phê duyệt.

**Khi có dữ kiện mới** — Em ưu tiên chuyển nhóm có tín hiệu độc lập cho SOC xử lý theo chính sách, giữ giám sát nhóm còn lại. Chưa loại bỏ toàn bộ cảnh báo chỉ vì có đợt cập nhật. Đo tỷ lệ xác nhận và lưu phiên bản quyết định để rà lại khi nguồn thay đổi.

**Ôn thêm** — [RFC 9424 về IoC](https://www.rfc-editor.org/rfc/rfc9424.html), [Elasticsearch keyword](https://www.elastic.co/docs/reference/elasticsearch/mapping-reference/keyword), false positive và event time.

**Liên hệ dự án** — [search/es_search.go](../../internal/search/es_search.go) · [audit/audit.go](../../internal/platform/audit/audit.go)

</details>

### 47. Senior · Một tenant phát sinh gấp 50 lần bình thường, kéo trễ cảnh báo của khách hàng khác. Em can thiệp ở đâu?

Tổng thông lượng vẫn dưới đỉnh đã thử. Cảnh báo của tenant nhỏ từ 10 giây lên 6 phút. Chưa biết điểm nghẽn nằm ở broker, worker hay index.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Hàng đợi chung giảm ngay khi tăng worker, nhưng thời gian chờ ghi ES và số lần retry lại tăng.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em theo dấu thời điểm nhận, xếp hàng, xử lý, ghi và tìm thấy theo nhóm tenant. So tuổi sự kiện lâu nhất và phân vị theo nhóm ưu tiên. Em cô lập tenant gây tải bằng ngân sách công việc và lịch phân phối công bằng, dành công suất tối thiểu cho nhóm khác.

**Đánh đổi** — Queue riêng từng khách tạo cách ly tốt nhưng số lượng tài nguyên tăng theo khách hàng. Chia nhóm và giới hạn đồng thời từng tenant rẻ hơn nhưng cần phát hiện khi nhóm bị lấn át. Mọi phương án vẫn phải tách quyền truy cập dữ liệu.

**Khi có dữ kiện mới** — Nút nghẽn đã chuyển xuống ES. Em dừng tăng worker, điều chỉnh số lượt ghi đồng thời, retry có giới hạn và giữ phần chưa xử lý ở nơi bền vững. Tiêu chí phục hồi là tuổi cảnh báo ở từng nhóm và thông lượng hoàn tất, không chỉ độ sâu queue.

**Ôn thêm** — Cách ly tenant, công bằng khi chia tài nguyên và cách đo độ trễ đầu cuối.

**Liên hệ dự án** — [NestJS · consumers/processed-event.service.ts](../../../flash-sale/backend/src/modules/messaging/consumers/processed-event.service.ts) · [NestJS · consumers/search-sync.consumer.ts](../../../flash-sale/backend/src/modules/search/consumers/search-sync.consumer.ts) · [search/service.go](../../internal/search/service.go) · [Quản lý tải trong gRPC](https://grpc.io/docs/guides/flow-control/)

</details>

### 48. Senior · Một migration làm mất liên kết Agent và policy. Có khôi phục toàn bộ PostgreSQL về 20 phút trước?

Trong 20 phút sau migration, hàng nghìn Agent tiếp tục đăng ký và nhận lệnh hợp lệ. Khách hàng yêu cầu khôi phục trong một giờ.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Có bản sao lưu và WAL nhưng chưa đo thời gian khôi phục. Một số lệnh cũ có thể được phát lại nếu phục hồi bảng outbox.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em dừng phát policy bị ảnh hưởng, giữ bằng chứng, xác định phạm vi tenant, thời điểm sai đầu tiên và thay đổi hợp lệ sau đó. Đánh giá khôi phục vào môi trường cô lập tới trước lỗi, so phiên bản từng bản ghi rồi lập bản sửa chọn lọc. Đặt người phụ trách riêng cho DB, điều phối lệnh và liên lạc.

**Đánh đổi** — Khôi phục toàn DB có thể nhất quán tại mốc cũ nhưng bỏ mất ghi hợp lệ và lệch với broker cùng Agent. Sửa chọn lọc giữ dữ liệu mới hơn nhưng cần kiểm soát xung đột và xác minh quan hệ.

**Khi có dữ kiện mới** — Em chưa cam kết một giờ khi chưa đo. Thông báo mốc cập nhật và phương án vận hành hạn chế. Cô lập publisher trong bản khôi phục, đối soát command ID đã thực thi, kiểm tra quyền và chạy thử trên phạm vi nhỏ trước khi cho phát lại.

**Ôn thêm** — RPO, RTO, phục hồi có chọn lọc và diễn tập khôi phục.

**Liên hệ dự án** — [sqlc.yaml](../../sqlc.yaml) · [catalog/review.sql](../../db/query/catalog/review.sql) · [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) · [workflows/ci.yml](../../.github/workflows/ci.yml) · [Phục hồi theo thời điểm](https://www.postgresql.org/docs/16/continuous-archiving.html) · [Outbox publisher](../../../flash-sale/backend/src/modules/outbox/outbox-publisher.service.ts)

</details>

### 49. Senior · Tỷ lệ cài đặt thành công 99,8% nhưng một nhóm máy không còn heartbeat. Có phát hành tiếp?

Đã triển khai Agent theo nhóm nhỏ. Dashboard thành công chỉ tính các máy gửi kết quả. Một phiên bản Linux chiếm ít thiết bị và có nhiều máy im lặng.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Bản cũ có lỗi bảo mật quan trọng. Một số máy đã nâng định dạng dữ liệu cục bộ và không thể hạ phiên bản trực tiếp.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em dừng mở rộng ở nhóm chưa rõ an toàn, kiểm tra số máy mục tiêu, đã nhận, bắt đầu, xác nhận khỏe và mất liên lạc. So với tỷ lệ offline nền của cùng hệ điều hành, phiên bản và mạng. Phân biệt mất quan sát với lỗi cài mà không coi máy im lặng là thành công.

**Đánh đổi** — Rollback nhanh có thể khôi phục hoạt động nhưng đưa lỗi cũ trở lại hoặc làm hỏng dữ liệu. Bản vá tiến giữ tương thích mới nhưng cần thời gian. Tiếp tục nhóm khác chỉ khi có bằng chứng lỗi được cô lập và có người chịu trách nhiệm quyết định.

**Khi có dữ kiện mới** — Em phối hợp đội Agent và bảo mật chọn bản sửa tương thích đã ký, kèm đường phục hồi offline và xác minh sức khỏe sau cài. Đặt điều kiện dừng theo từng nhóm, kể cả máy mất heartbeat. Báo số thiết bị chưa rõ trạng thái riêng với tỷ lệ thành công.

**Ôn thêm** — [The Update Framework](https://theupdateframework.github.io/specification/latest/), chống phát lại metadata cũ, canary rollout và phục hồi sau lỗi cài đặt.

**Liên hệ dự án** — [featureflag/evaluator.go](../../internal/featureflag/evaluator.go) · [storage/storage.go](../../internal/platform/storage/storage.go) · [docs/runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md)

</details>

### 50. Senior · Còn hai tuần để demo EDR, ba kỹ sư và sáu hạng mục đều được gọi là bắt buộc. Em cắt gì?

Sales muốn dashboard đẹp, SOC cần tìm kiếm, đội Agent cần kênh kết nối thật. Còn cập nhật offline, HA liên vùng và detection nâng cao. Hãy trình bày quyết định với giám đốc trong 90 giây.

<details>
<summary>Dữ kiện mới · Mở sau khi đã chọn phương án</summary>

Khách hàng nói demo có thể dùng dữ liệu giả nhưng bắt buộc chứng minh hệ thống không trả kết quả chéo tenant và có thể phục hồi sau gián đoạn.

</details>

<details>
<summary>Xem cách trả lời và phản biện</summary>

**Trả lời mẫu** — Em chốt mục tiêu một luồng có thể nghiệm thu. Một người phụ trách nhận diện Agent và tenant, một người tiếp nhận bền vững và phát lại, một người làm truy vấn có kiểm tra quyền và kiểm thử xuyên suốt. Dùng bộ dữ liệu giả của hai tenant, một luật đơn giản và giao diện tối thiểu. Thử tích hợp từ những ngày đầu.

**Đánh đổi** — Em hoãn cập nhật offline, HA liên vùng và luật nâng cao, ghi rõ hệ quả khi mất vùng hoặc cần cập nhật máy cách ly. Dùng lại kinh nghiệm outbox, truy vấn và audit của Flash Sale, không coi chúng là bằng chứng đã vận hành EDR.

**Khi có dữ kiện mới** — Em chuyển tiêu chí chính sang bài thử âm về quyền, dừng worker rồi khôi phục và đối chiếu ID đã nhận. Giữa kỳ chạy thử với SOC và người phụ trách bảo mật. Nếu rò dữ liệu hoặc thiếu sự kiện đã xác nhận, dừng demo tích hợp, báo phạm vi chưa đạt và kế hoạch sửa. Tách phê duyệt demo khỏi phê duyệt vận hành thật.

**Ôn thêm** — Phạm vi tối thiểu, tiêu chí nghiệm thu và rủi ro còn lại sau demo.

**Liên hệ dự án** — [routes.yaml](../../routes.yaml) · [docs/runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md) · [NestJS · workers/flash-sale.processor.ts](../../../flash-sale/backend/src/modules/flash-sale/workers/flash-sale.processor.ts) · [Ghi outbox](../../internal/platform/outbox/outbox.go) · [Kiểm tra quyền](../../internal/platform/guard/perm.go)

</details>
