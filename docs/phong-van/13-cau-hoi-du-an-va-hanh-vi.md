# Câu hỏi về dự án và câu hỏi hành vi

File này gồm hai phần:

- **D-01 đến D-22**: câu hỏi người phỏng vấn hay hỏi về dự án flash-sale-golang. Đây là phần mình phải đạt điểm cao nhất, vì đó là việc của chính mình: mọi câu trả lời phải có file, cơ chế, con số thật.
- **H-01 đến H-12**: câu hỏi hành vi, trả lời theo STAR (Situation – bối cảnh, Task – nhiệm vụ, Action – hành động, Result – kết quả), dựa vào dự án khi có thể, và một danh sách câu hỏi ngược lại cho nhà tuyển dụng.

Nguyên tắc trung thực áp dụng cho cả file:
- Dự án **chưa deploy production** (spec ràng buộc R4: "chưa deploy production nhưng làm đúng quy trình production"). Traffic dùng để kiểm chứng là traffic tự sinh (trafficgen, kịch bản replay). Không nói "người dùng", "production", "giảm X% latency".
- **Chưa có benchmark có kiểm soát** giữa Nest và Go. Không nói Go nhanh hơn bao nhiêu lần.
- Tiến độ thật: 80/142 route có code Go, **26 route** đang chạy mode `go` trên dev ([routes.yaml](../../routes.yaml)); SP4, SP5, SP6 chưa làm.
- Repo NestJS gốc không được mở trực tiếp khi soạn file này; dữ kiện về Nest lấy từ spec và tài liệu trong repo Go.

## Cách dùng

1. Đọc câu hỏi, che phần dưới, tự nói thành tiếng. Câu D nên nói được trong 2–3 phút cho lượt đầu.
2. So với "Ý chính cần nói". Thiếu ý nào thì đọc "Trả lời mẫu" và mở file được link để nhìn tận mắt code.
3. Luyện "Hỏi sâu": người phỏng vấn kỹ thuật gần như luôn hỏi tiếp 2–3 lượt. Chấm điểm theo thang trong [README.md](README.md).
4. Với câu H: thay ví dụ bằng ví dụ thật từ công việc nếu có (giữ cấu trúc STAR); không thêm thành tích, con số không có thật.

## Mục lục

| Nhóm | Câu |
|---|---|
| Động cơ và chiến lược migrate | [D-01](#d-01-dự-án--vì-sao-migrate-backend-nestjs-sang-go) Vì sao migrate; [D-02](#d-02-dự-án--vì-sao-strangler-mà-không-big-bang) Vì sao strangler; [D-18](#d-18-dự-án--khó-khăn-lớn-nhất-của-dự-án-là-gì) Khó khăn lớn nhất; [D-19](#d-19-dự-án--nếu-làm-lại-em-sẽ-làm-khác-gì) Nếu làm lại |
| Kiểm chứng tương đương | [D-03](#d-03-dự-án--shadow-diff-hoạt-động-thế-nào) Shadow diff; [D-04](#d-04-dự-án--vì-sao-không-mirror-mutation-parallel-replay-làm-gì) Parallel replay; [D-05](#d-05-dự-án--0-diff-trên-9263-cặp-nghĩa-là-code-go-đúng-chưa) Ý nghĩa của 0 diff; [D-06](#d-06-dự-án--vì-sao-cố-ý-port-nguyên-bug-của-nest) Port nguyên bug |
| Dữ liệu và PostgreSQL | [D-07](#d-07-dự-án--vì-sao-chọn-sqlc--pgx-mà-không-dùng-gorm-hay-ent) sqlc + pgx; [D-08](#d-08-dự-án--kỷ-luật-transaction-và-ba-lỗi-rò-của-nest) Kỷ luật transaction; [D-09](#d-09-dự-án--outbox-trong-dự-án-làm-tới-đâu) Outbox; [D-10](#d-10-dự-án--idempotency-key-hoạt-động-thế-nào) Idempotency key; [D-11](#d-11-dự-án--rủi-ro-timestamp-without-time-zone-là-gì) Timestamp và múi giờ; [D-12](#d-12-dự-án--pgbouncer-transaction-mode-ảnh-hưởng-gì-tới-code-go) PgBouncer, advisory lock |
| Auth, Redis, tài nguyên | [D-13](#d-13-dự-án--jwt-dùng-chung-giữa-hai-backend-hoạt-động-thế-nào) JWT xuyên backend, ownership, recent-auth; [D-22](#d-22-dự-án--rate-limit-dùng-chung-redis-giữa-hai-backend-thế-nào) Rate limit dùng chung |
| Độ bền và vận hành | [D-14](#d-14-dự-án--vì-sao-tự-viết-circuit-breaker) Circuit breaker; [D-15](#d-15-dự-án--graceful-shutdown-3-pha-hoạt-động-thế-nào) Graceful shutdown; [D-16](#d-16-dự-án--cutover-và-rollback-bằng-sighup-hoạt-động-thế-nào) SIGHUP reload; [D-17](#d-17-dự-án--kể-về-sự-cố-readiness-503) Sự cố readiness 503 |
| Tương lai và liên hệ JD | [D-20](#d-20-dự-án--kế-hoạch-sp4-sp5-sp6-là-gì) SP4/5/6; [D-21](#d-21-dự-án--kinh-nghiệm-này-áp-vào-edr-server-thế-nào) Áp vào EDR server |
| Hành vi | [H-01](#h-01-hành-vi--kể-về-lần-em-tự-học-một-công-nghệ-mới) Tự học; [H-02](#h-02-hành-vi--một-quyết-định-kỹ-thuật-của-em-bị-chất-vấn) Quyết định bị chất vấn; [H-03](#h-03-hành-vi--kể-về-một-sự-cố-và-cách-em-xử-lý) Sự cố; [H-04](#h-04-hành-vi--khi-thiếu-thời-gian-em-ưu-tiên-thế-nào) Ưu tiên; [H-05](#h-05-hành-vi--em-nhận-phản-hồi-code-review-thế-nào) Code review; [H-06](#h-06-hành-vi--yêu-cầu-mơ-hồ-thì-em-làm-gì) Yêu cầu mơ hồ; [H-07](#h-07-hành-vi--vì-sao-em-muốn-làm-edr-và-an-ninh-mạng) Vì sao EDR; [H-08](#h-08-hành-vi--điểm-yếu-của-em-là-gì) Điểm yếu; [H-09](#h-09-hành-vi--kể-về-một-lỗi-do-chính-em-gây-ra) Lỗi của mình; [H-10](#h-10-hành-vi--em-muốn-phát-triển-thế-nào-trong-3-đến-5-năm) Định hướng; [H-11](#h-11-hành-vi--dự-án-làm-một-mình-vậy-em-làm-việc-nhóm-thế-nào) Làm việc nhóm; [H-12](#h-12-hành-vi--em-có-câu-hỏi-gì-cho-bên-anhchị-không) Câu hỏi ngược |

---

## Phần 1: Câu hỏi về dự án

### D-01. Dự án · Vì sao migrate backend NestJS sang Go?

**Ý chính cần nói:**
- Mục tiêu kép, chốt ở quyết định D1: thay thế 1:1 cả 142 endpoint với frontend không sửa, và học Go cùng kiến trúc backend hiệu năng cao. Hợp đồng API đóng băng chính là bộ acceptance test.
- Lý do kỹ thuật: correctness của hệ cũ đã nằm ở SQL viết tay (Nest thoát khỏi Prisma 63 lần trong 21 file), nên một stack "SQL trước" hợp hơn ORM; Go hợp với các phần sắp tới như realtime và flash-sale engine (nhiều kết nối, đa core trong một binary).
- Không nói "vì Go nhanh hơn": chưa đo benchmark.
- Tự nêu đánh đổi: tốn công, hai backend cùng sống có 8 nguy cơ, phải tự viết lại những thứ Nest có sẵn, tiến độ mới 26/142 route chạy go trên dev.

**Trả lời mẫu:**
"Dự án có hai mục tiêu em ghi ngay ở đầu spec, quyết định D1: thứ nhất là thay thế 1:1 backend NestJS, đủ 142 endpoint, frontend Next.js không sửa một dòng; thứ hai là học Go một cách nghiêm túc. Hai mục tiêu bổ trợ nhau: hợp đồng API bị đóng băng tới từng giá trị field, nên nó là một oracle khách quan, bên trong em được tự do thử kiến trúc mà vẫn biết mình đúng hay sai.

Về kỹ thuật, khi khảo sát code Nest em thấy nó đã thoát khỏi Prisma 63 lần trong 21 file: những chỗ quan trọng nhất như `UPDATE ... WHERE guard RETURNING`, `FOR UPDATE SKIP LOCKED`, advisory lock đều là SQL tay. Nghĩa là ORM không còn giúp ở đúng chỗ cần đúng nhất, nên em chọn sqlc + pgx. Thêm nữa, các phần còn lại như realtime Socket.IO và flash-sale engine là bài toán nhiều kết nối đồng thời, chỗ mà mô hình goroutine của Go hợp.

Em không nói Go nhanh hơn Nest bao nhiêu, vì em chưa làm benchmark có kiểm soát. Đánh đổi thì rõ: viết lại là rủi ro lớn, nên em làm strangler có kiểm chứng; em mất hệ sinh thái Nest, phải tự viết lại phần đọc body giống Express, validation giống class-validator, sắp tới là Engine.IO; hai backend dùng chung Postgres, Redis, RabbitMQ nên có tám nguy cơ em liệt kê trong spec §6.5. Tiến độ thật là 80 route có code Go, 26 route đang chạy mode go trên dev."

**Hỏi sâu 1:** Nếu một công ty hỏi em có nên rewrite sang Go chỉ vì hiệu năng không, em trả lời sao?
**Trả lời:** "Mặc định là không. Em sẽ đo trước: profile, xem p99, xem nút cổ chai thật. Rất thường nút cổ chai là DB hoặc truy vấn, chính dự án em là ví dụ: sort trang 2 của listing tràn đĩa 25 MB vì Prisma phát truy vấn không LIMIT, đổi ngôn ngữ không sửa được cái đó. Nếu đúng là CPU hay số kết nối, em tách một service nóng sang Go trước, ví dụ flash-sale engine, thay vì viết lại toàn bộ. Dự án của em viết lại toàn bộ vì mục tiêu học là một mục tiêu chính thức, không phải vì hiệu năng."

**Hỏi sâu 2:** Có số liệu nào cho thấy Go tốt hơn không?
**Trả lời:** "Không có số so sánh công bằng. Có một quan sát phụ khi em đo tải trước phiên shadow listing: ở bậc 5 request/giây toàn request nặng, Nest quá tải, hết kết nối pool và RSS lên khoảng 3,73 GB, trong khi bản mirror sang Go vẫn trả 200. Nhưng Go chỉ nhận tối đa 5 request đồng thời ở bậc đó, tải không tương đương, nên em không dùng nó làm bằng chứng hiệu năng. Muốn có số thật em sẽ chạy k6 trên cùng endpoint, cùng dữ liệu, cùng giới hạn tài nguyên container cho hai bên."

**Hỏi sâu 3:** Một team đông dev TypeScript thì sao?
**Trả lời:** "Thì ở lại Nest và tối ưu điểm nóng có thể hợp lý hơn: worker_threads cho phần CPU, tách service, sửa truy vấn. Chi phí đào tạo và hai stack song song là chi phí thật. Em làm một mình và mục tiêu học là có chủ đích, nên phép tính khác."

**Bẫy:** Nói "Go nhanh hơn nên em chuyển" hoặc bịa số. Người phỏng vấn sẽ hỏi "đo thế nào" ngay.
**Ôn thêm:** [So sánh Go, Node, PHP](03-so-sanh-go-node-php.md), [Đối chiếu JD](01-doi-chieu-jd.md).

### D-02. Dự án · Vì sao strangler mà không big-bang?

**Ý chính cần nói:**
- Quyết định D2: strangler + shadow + contract test, loại big-bang. Go và Nest chạy song song sau một proxy tự viết, cắt từng route.
- Rollback = sửa một dòng `routes.yaml` + SIGHUP, không restart.
- Mỗi route có cổng kiểm chứng riêng trước khi cắt; quy tắc "không gộp nhiều route trong một lần cắt" (spec §6.6).
- Cái giá: thêm một hop proxy, cửa sổ hai backend cùng sống dài, phải khớp state dùng chung.

**Trả lời mẫu:**
"Big-bang nghĩa là một ngày tắt Nest, bật Go cho cả 142 endpoint. Nếu sai một chỗ, ví dụ định dạng tiền `"100.0000"` thành `"100"`, frontend hỏng ở chỗ nào đó mà mình không biết, và rollback là quay lại cả hệ thống. Với một bản viết lại toàn bộ, rủi ro đó không chấp nhận được.

Strangler thì khác: em viết proxy `cmd/shadowproxy` đứng trước hai backend, đọc bảng `routes.yaml` với ba mode cho từng route: `nest`, `shadow`, `go`. Route mới viết xong để `shadow`: client vẫn nhận response của Nest, proxy bắn bản sao sang Go và so. Đạt ngưỡng thì đổi một dòng sang `go`, gửi SIGHUP, proxy nạp bảng mới mà không restart. Có vấn đề thì đổi lại `nest`, cũng một dòng. Mỗi lần cắt chỉ một route và ghi ngày cắt cùng tỉ lệ diff vào [cutover-log.md](../cutover-log.md).

Cái giá em chấp nhận: thêm một hop mạng, và một cửa sổ dài hai backend cùng ghi vào một Postgres, một Redis. Phần đó em phải phân tích kỹ, ví dụ cron chạy đôi, consumer RabbitMQ chạy đôi, ghi timestamp lệch múi giờ, GET có tác dụng phụ. Spec §6.5 liệt kê tám nguy cơ và cách xử lý từng cái."

**Hỏi sâu 1:** Sao không canary theo phần trăm traffic?
**Trả lời:** "Spec có cân nhắc và cắt bỏ vì YAGNI: với GET, shadow đã trả lời câu hỏi 'Go có giống Nest không' trước khi có request thật nào chạm Go. Canary hữu ích khi mình không có oracle để so; ở đây mình có. Proxy có trường `sample` để chỉ mirror một tỉ lệ request khi lo tải, nhưng hiện không rule nào bật."

**Hỏi sâu 2:** Proxy là single point of failure, xử lý sao?
**Trả lời:** "Đúng, proxy là thêm một thành phần phải sống. Em giữ nó rất mỏng: `httputil.ReverseProxy` của thư viện chuẩn, bảng route đổi nguyên tử, reload lỗi thì giữ bảng cũ. Trong môi trường thật thì chạy nhiều instance sau load balancer như mọi service stateless. Khi cutover xong, proxy bị gỡ, nên nó là hạ tầng tạm."

**Hỏi sâu 3:** Khi nào thì tắt được Nest?
**Trả lời:** "Khi mọi route ở mode go và đã xử lý các sai khác chỉ có nghĩa khi không còn Nest. Ví dụ [intentional-diffs.md](../intentional-diffs.md) có ID-003 (Express không phân biệt hoa thường khi so route, chi thì có) và ID-004 (preflight OPTIONS hiện luôn về Nest), cả hai ghi 'xem lại khi: trước khi tắt Nest'. Ngoài ra queue BullMQ và consumer phải được drain và chuyển chủ trước."

**Bẫy:** Chỉ nói "strangler an toàn hơn" mà không nói được cơ chế rollback cụ thể và cái giá phải trả.
**Ôn thêm:** [Spec tổng §6](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md).

### D-03. Dự án · Shadow diff hoạt động thế nào?

**Ý chính cần nói:**
- Proxy chỉ mirror GET/HEAD; client luôn nhận response Nest ở mode shadow.
- Bản mirror gắn header `X-Shadow-Mirror` mang bí mật ≥ 32 byte; Go so constant-time, đặt cờ trong context, luôn xoá header; khi có cờ, Go tắt tác dụng phụ (rate limit, ghi `search_log`).
- Differ so có cấu trúc, lá tuyệt đối; không so byte, không so header; có đường `volatile` khai theo rule; ignore list rỗng.
- Ngưỡng cắt: ≥ 200 match, 0 diff, 0 go_error, ≥ 150 match có status 2xx.

**Trả lời mẫu:**
"Ở mode shadow, proxy chuyển request cho Nest như bình thường và trả response Nest cho client. Song song, nó dựng một bản sao gửi sang Go qua một reverse proxy riêng. Thân request được buffer tối đa 1 MiB để gửi hai lần; quyết định mirror hay không được chốt trước khi chạm vào body. Goroutine mirror có `WaitGroup` để Shutdown chờ, và timeout 10 giây để Go chậm không làm rò goroutine ([proxy.go](../../internal/proxy/proxy.go)).

Chỗ tinh tế là GET trong hệ này không thuần: RateLimitGuard ZADD vào Redis trên mọi GET, `/search` INSERT vào `search_log`, cache search dùng chung. Nếu Go chạy bản mirror y như thật thì mỗi request bị đếm rate limit hai lần và ghi log hai lần. Nên proxy gắn header `X-Shadow-Mirror` với giá trị là bí mật dùng chung `SHADOW_MIRROR_SECRET`, tối thiểu 32 byte. Phía Go, [mirror.go](../../internal/platform/mirror/mirror.go) so bằng `subtle.ConstantTimeCompare`, khớp thì đặt cờ vào context, và luôn xoá header để không tầng nào log được bí mật. Rate limiter thấy cờ thì return ngay, không chạm Redis. `test/arch` khoá danh sách package được import package mirror, vì nếu cờ được đọc ở chỗ không ai ngờ thì '0 diff' không còn chứng minh được gì.

Differ ([differ.go](../../internal/proxy/differ.go)) parse JSON hai bên rồi so có cấu trúc: thứ tự key không quan trọng, nhưng giá trị lá tuyệt đối và đúng kiểu, `"100.0000"` khác `"100"`, `null` khác thiếu key. Header không so ở differ sống vì header đáng so đã có contract test với golden, phần còn lại là Date, correlation id, nhiễu. Mỗi cặp ghi một dòng vào `results.jsonl` với outcome như `match`, `diff`, `diff_volatile`, `go_error`, `skip_429`. Report của một phiên phải đạt ít nhất 200 match, 0 diff, 0 go_error, 150 match có status 2xx thì mới được cắt."

**Hỏi sâu 1:** Tại sao phải là bí mật, dùng một header cố định không được à?
**Trả lời:** "Header cố định thì client nào cũng tự gắn được, và cờ mirror tắt rate limit, nên đó là lỗ hổng bypass rate limit. Bí mật dài và so constant-time thì client không đoán được, và vì header bị xoá ngay ở middleware, nó không lọt vào log hay handler. Proxy cũng từ chối khởi động nếu bí mật ngắn hơn 32 byte."

**Hỏi sâu 2:** Dữ liệu thay đổi giữa lúc Nest đọc và lúc Go đọc thì diff giả, xử lý sao?
**Trả lời:** "Cách em làm là không che đi. Chỉ những field khai `volatile` trong spec của rule mới được xếp vào `diff_volatile`, và chỉ khi lệch là lệch giá trị lá; mất key, lệch kiểu, lệch độ dài mảng thì không bao giờ volatile. Trong phiên shadow em chạy script kiểm `ghi-sau-moc=0`, tức không có dòng nào bị ghi sau mốc bắt đầu phiên; nếu khác 0 mà có diff thì xem tay từng cặp theo correlation id trước khi kết luận Go sai. Cutover-log ghi rõ: không thêm volatile hay unordered chỉ để phiên qua."

**Hỏi sâu 3:** Sao không dùng mirror của nginx?
**Trả lời:** "nginx `mirror` và Traefik mirroring gửi bản sao nhưng vứt response của bản sao, nên không diff được. Đó là quyết định D10: tự viết proxy bằng Go. Phần differ mới là giá trị chính."

**Bẫy:** Quên tác dụng phụ của GET. Nói "GET an toàn nên mirror thoải mái" là sai với chính hệ thống này.
**Ôn thêm:** [ignore-list.md](../ignore-list.md), [cutover-log.md](../cutover-log.md), [Concurrency, mạng, TLS](04-concurrency-network-tls.md).

### D-04. Dự án · Vì sao không mirror mutation? Parallel replay làm gì?

**Ý chính cần nói:**
- Mirror POST = chạy hai lần = tác dụng phụ kép (D11). Proxy không bao giờ mirror method khác GET/HEAD.
- Parallel replay: reset DB về seed xác định, chạy biến thể lên Nest, chụp response + dump bảng + số dòng mọi bảng + Redis; reset; chạy lên Go; so cả hai.
- So trạng thái DB quan trọng hơn response: một bản port có thể trả 201 giống hệt mà ghi sai bảng.
- Route auth POST dùng cổng QĐ7: authdiff ≥ 100 cặp mỗi route, mỗi biến thể ≥ 5, ma trận X1–X8 xanh 3 lần liên tiếp.

**Trả lời mẫu:**
"Với mutation, mirror nghĩa là cùng một request tạo đơn chạy trên cả Nest và Go, vào cùng một database: hai đơn, hai lần trừ kho, hai email. Không có cách nào 'tắt tác dụng phụ' mà vẫn kiểm được chính tác dụng phụ đó, vì tác dụng phụ là thứ cần kiểm. Nên proxy của em không bao giờ mirror method khác GET/HEAD.

Thay vào đó em dùng parallel replay ([test/shadow/replaydiff](../../test/shadow/replaydiff/)). Mỗi biến thể chạy hai lượt: lượt N chạy lên một app Nest dựng offline, lượt G chạy lên router Go thật, mỗi lượt trên một database vừa xoá về seed xác định. Sau mỗi lượt chụp status, header không volatile, thân response, dump các bảng liên quan (giá trị `NOW()` của server được thay bằng mốc chuẩn), tập bảng thay đổi số dòng, và Redis DB 15. Rồi so hai bản chụp. Corpus sinh bằng script, ví dụ lát 3c có 132 biến thể một bước cộng 12 chuỗi nhiều bước như tạo rồi sửa rồi đọc, ra 1157 cặp.

Em nhấn mạnh phần dump DB vì đó là chỗ shadow không làm được: một bản port có thể trả 201 giống hệt Nest nhưng quên ghi audit log hay ghi sai một cột. Với route auth POST ở SP2, em dùng cổng QĐ7: mỗi route ít nhất 100 cặp, mỗi biến thể ít nhất 5, cộng ma trận X1–X8 chạy xuyên hai backend thật trên dev, xanh 3 lần liên tiếp."

**Hỏi sâu 1:** Replay tuần tự thì bắt được race condition không?
**Trả lời:** "Không. Replay chạy từng biến thể một, nên nó kiểm tương đương về logic và dữ liệu, không kiểm hành vi đồng thời. Race phải kiểm ở tầng khác: integration test trên Postgres thật cho các hợp đồng như CAS `UPDATE ... WHERE ... RETURNING` trả 0 dòng nghĩa là hết hàng, và ở SP5 spec đặt test 200 người mua đồng thời với stock 50 phải ra đúng 50. Đó là giới hạn em nói rõ khi trình bày con số replay."

**Hỏi sâu 2:** Dùng S3 thật hay giả khi replay upload?
**Trả lời:** "Giả. Lát 3d.2 dùng một S3 giả chung cho hai phía ([s3gia.go](../../test/shadow/replaydiff/s3gia.go)), kiểm chữ ký SigV4 của mọi lời gọi, sai chữ ký thì 403 và đếm; trạng thái object lưu trong DB của phía đang chạy. Lý do: không được ghi vào MinIO dev khi chưa có chủ dự án đồng ý. Kết quả 990 cặp 0 diff và 0 lần sai chữ ký. Hạn chế là chưa thử với MinIO thật, runbook để bước đó cho lúc cắt."

**Bẫy:** Nói "test hết rồi" mà không nói giới hạn: tuần tự, môi trường offline, S3 giả.
**Ôn thêm:** [Spec tổng §6.2, §6.6](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md), [spec SP2](../superpowers/specs/2026-10-05-sp2-auth-design.md).

### D-05. Dự án · 0 diff trên 9263 cặp nghĩa là code Go đúng chưa?

**Ý chính cần nói:**
- Số thật SP3: 3c 1157, 3d.1 643, 3d.2 990, 3e 2375, 3f 2339, 3g 1759 cặp, tổng 9263, đều 0 diff.
- 0 diff nghĩa là **tương đương với Nest trên những biến thể đã sinh**, không phải "đúng" tuyệt đối: Nest sai thì Go cũng sai (có sổ NB).
- Độ tin phụ thuộc độ phủ corpus và độ nhạy của bộ so; đã kiểm độ nhạy: cố ý làm hỏng code ở 3d.1 thì bộ so bắt được 190 cặp lệch.
- Các lát 3c–3g chưa cắt trên dev.

**Trả lời mẫu:**
"Con số em có cho SP3 là 3c 1157 cặp, 3d.1 643, 3d.2 990, 3e 2375, 3f 2339, 3g 1759, tổng 9263 cặp, đều 0 diff, ghi trong spec từng lát kèm dấu bảng. Nhưng em cẩn thận với cách đọc con số này.

Thứ nhất, 0 diff nghĩa là Go tương đương Nest trên đúng những biến thể đã chạy, không có nghĩa Go đúng. Nest có lỗi thì Go cố ý có cùng lỗi, và em ghi lại ở sổ [nest-bugs.md](../nest-bugs.md).

Thứ hai, nó chỉ mạnh bằng độ phủ của corpus. Corpus được sinh bằng script theo từng lát: không token, token rác, sai CSRF, ba role, người dùng khác chủ, biên DTO, giá trị tràn `numeric`, chuỗi có NUL, id viết hoa, cộng các chuỗi nhiều bước. Biến thể nào không có trong corpus thì không được kiểm.

Thứ ba, bộ so phải đủ nhạy. Một bộ so luôn xanh còn tệ hơn không có. Ở lát 3d.1 em cố ý làm hỏng code, đổi một message và bỏ một bước trong setMain, thì replay báo 190 cặp lệch, nghĩa là bộ so bắt được.

Và em không dùng con số này để xin cắt hàng loạt: các lát 3c–3g có code và 0 diff nhưng chưa cắt trên dev, vì việc cắt cần điều kiện vận hành trong runbook như TZ của container Go trùng Nest, biến `MINIO_*` trùng, binary đủ mới, và cắt từng rule, đọc trước ghi sau."

**Hỏi sâu 1:** Làm sao biết corpus đủ?
**Trả lời:** "Không có cách chứng minh đủ. Em làm ba việc: sinh biến thể từ chính DTO và guard của Nest (mỗi nhánh validation, mỗi nhánh guard có ít nhất một biến thể), thêm chuỗi nhiều bước cho các luồng trạng thái, và kiểm golden test: test `TestGoldenFixture_MoiRuleShadowGoCoGolden` đòi mỗi rule go phải có corpus đi kèm. Ngoài ra sau khi cắt, traffic thật sẽ đi vào Go mà không còn oracle, nên giai đoạn quan sát sau cắt vẫn cần."

**Hỏi sâu 2:** Nest trên dev có đúng là bản đã dùng làm oracle không?
**Trả lời:** "Đó là một điều kiện tiên quyết trong runbook: code Nest trên dev ở các module liên quan phải bằng commit oracle `e250ac0`, có lệnh `git diff --stat` để kiểm. Nếu Nest trên dev đã trôi, con số replay không còn áp dụng."

**Bẫy:** Dùng con số lớn như bằng chứng tuyệt đối. Người phỏng vấn Senior sẽ hỏi ngay "vậy nó không chứng minh được gì".
**Ôn thêm:** [runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md).

### D-06. Dự án · Vì sao cố ý port nguyên bug của Nest?

**Ý chính cần nói:**
- Nguyên tắc spec §7.8: "Hợp đồng đóng băng. Nội tại tự do. Sai khác có chủ đích phải đăng ký."
- Hai sổ: [nest-bugs.md](../nest-bugs.md) 106 dòng (Go giống Nest dù Nest sai, Go không được tự sửa, có test khoá) và [intentional-diffs.md](../intentional-diffs.md) 40 dòng (Go cố ý khác, không có dòng thì sai khác là lỗi của Go).
- Lý do: không đổi hai thứ cùng lúc; nếu sửa lẫn vào migrate thì diff đỏ không phân biệt được "lỗi port" với "sửa lỗi".
- Ngoại lệ có lý do: NB-058 không port (ID-036) vì là treo event loop.

**Trả lời mẫu:**
"Lúc migrate em tìm ra khá nhiều lỗi của Nest, ví dụ `Boolean('false') === true` làm bộ lọc `isFlashSale=false` lại chỉ lọc hàng flash sale (NB-001), hay USER có quyền `payment:read` nên đọc được giao dịch của người khác (NB-047). Phản xạ tự nhiên là sửa luôn. Em cố ý không làm vậy.

Lý do là nếu vừa port vừa sửa thì oracle mất giá trị: khi diff đỏ, em không còn phân biệt được đó là em port sai hay em sửa đúng. Nên em có hai sổ. [nest-bugs.md](../nest-bugs.md) ghi chỗ Go giống Nest dù Nest sai, hiện 106 dòng; mỗi dòng có hành vi, hậu quả, bằng chứng, test Go khoá nó, đề xuất sửa sau cutover; luật là Go không được tự sửa hàng trong sổ, sửa là một PR đổi hợp đồng sau khi route đã cắt. [intentional-diffs.md](../intentional-diffs.md) ghi chiều ngược lại: chỗ Go cố ý khác Nest, hiện 40 dòng, mỗi dòng có lý do và điều kiện 'xem lại khi'; luật là không có dòng thì sai khác là lỗi của Go, sửa Go chứ không sửa golden.

Có ngoại lệ khi port nguyên là vô lý. Ví dụ NB-058: một payload Decimal đặc biệt làm decimal.js lặp vô hạn sau UPDATE, event loop của Node bị chặn, mọi request khác treo. Go không port cái đó; Go trả 500 trước UPDATE, đăng ký ở ID-036. Spec cũng có 'rổ 3': lỗi voucher auto-claim sống sót qua rollback, kiến trúc Go làm nó không viết ra được, nên phải đăng ký trước để replay biết diff ở đó là kỳ vọng."

**Hỏi sâu 1:** NB-047 là lỗ hổng bảo mật, sao không sửa ngay?
**Trả lời:** "Vì dữ liệu `perms:<role>` trong Redis dùng chung hai backend: sửa ở Go mà Nest chưa sửa thì hai bên trả quyền khác nhau, ma trận xuyên backend vỡ. Route liên quan (`/admin/payments`) thuộc SP4, Go chưa port. Kế hoạch là NB-047 được sửa đầu tiên sau cutover. Nếu đây là production thật, em sẽ đề xuất chặn tạm ở proxy hoặc ingress cho route đó, hoặc sửa ở Nest trước, vì rủi ro rò dữ liệu lớn hơn rủi ro lệch hợp đồng."

**Hỏi sâu 2:** Làm sao chắc Go không vô tình "sửa" một bug?
**Trả lời:** "Mỗi dòng NB có test khoá, ví dụ test RBAC dựng lại đúng 22 quyền của USER theo đúng thứ tự Nest. Go mà sửa thì test đỏ. Cộng golden response chụp từ Nest."

**Bẫy:** Nói "em port nguyên vì lười sửa". Phải nói được lý do phương pháp luận: một biến thay đổi tại một thời điểm.
**Ôn thêm:** [Spec tổng §7.8](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md), [API, auth, OWASP](07-api-auth-owasp.md).

### D-07. Dự án · Vì sao chọn sqlc + pgx mà không dùng GORM hay ent?

**Ý chính cần nói:**
- Quyết định D5, bảng chấm 9 tiêu chí: sqlc+pgx 36, pgx thuần 36, GORM 25, ent 22.
- Bốn dữ kiện: chỉ 42/142 endpoint có SQL động; Nest thoát Prisma 63 lần trong 21 file; ent gãy vì 5 composite PK; GORM gãy vì `TablePrefix` toàn cục và bỏ qua zero value với `deleted = 0`, `status = 1`.
- sqlc cho khoảng 230 query cố định; `store_dynamic.go` dùng pgx tay + squirrel cho 4 điều kiện động.
- Drift gate trong CI bắt schema thay đổi thành lỗi build.

**Trả lời mẫu:**
"Em chấm bốn phương án trên chín tiêu chí, trong spec §3.1: trung thực hợp đồng, kiểm soát hot path, query động, transaction và lock, ma sát sở hữu schema, giá trị học, công sức, an toàn refactor, độ chín. sqlc + pgx và pgx thuần cùng 36 điểm, GORM 25, ent 22.

Bốn dữ kiện quyết định. Một: chỉ 42/142 endpoint có câu SQL đổi hình dạng lúc runtime, nên điểm yếu của SQL viết tay bị khoanh lại ở khoảng 30% bề mặt. Hai: Nest đã thoát Prisma 63 lần trong 21 file, correctness nằm ở `UPDATE ... WHERE guard RETURNING`, `FOR UPDATE SKIP LOCKED`, `ON CONFLICT DO NOTHING RETURNING`, ORM không giúp ở đó. Ba: ent gãy cứng vì 5 bảng có composite PK như `processed_events`, `idempotency_keys`, `category_closures`. Bốn: GORM gãy cứng vì hai lý do: `TablePrefix` toàn cục theo `*gorm.DB`, trong khi checkout ghi một transaction xuyên 4 schema; và GORM bỏ qua zero value khi update, mà schema này dùng `deleted = 0`, `status = 1`, `usage_limit = 0` làm điều kiện quan trọng. Đó chính là zero value của Go.

Giữa sqlc + pgx và pgx thuần, sqlc thắng ở công sức và an toàn refactor: sqlc sinh code có kiểu cho khoảng 230 query cố định, đổi schema là code sinh đổi theo và compile báo lỗi. Phần động nằm trong `store_dynamic.go` đặt cạnh `store.go`, dùng pgx tay, squirrel chỉ để đánh số `$n`, sort qua allowlist và `identQuote`. CI có job drift: replay migration Prisma, dump schema, `git diff --exit-code`, rồi `make sqlc-drift`."

**Hỏi sâu 1:** Khi nào một query phải rơi xuống `store_dynamic.go`?
**Trả lời:** "Spec §7.1 có bốn điều kiện: ORDER BY đổi theo tên cột (sqlc không làm được); predicate khuyết phải thật sự khuyết để dùng partial index, vì dạng `($1 IS NULL OR col = $1)` của sqlc không dùng được partial index; nội suy identifier như tên partition; và danh sách fragment có tham số dùng lại như FTS fallback bind tsquery hai lần. Có tham số tuỳ chọn không tự động nghĩa là phải động, điều kiện 2 buộc đọc EXPLAIN."

**Hỏi sâu 2:** Nạp quan hệ thì sao, không có `include` như Prisma?
**Trả lời:** "Spec §7.7 đếm được 65 chỗ `include:` và quyết định từng chỗ: hai query rồi ghép map trong Go cho order + items, `json_agg`/`jsonb_build_object` cho chỗ lồng sâu chỉ đọc, JOIN phẳng cho phần còn lại. Đây là khối việc lớn nhất của cuộc port."

**Hỏi sâu 3:** Annotation `:one` và `:many` của sqlc quan trọng thế nào?
**Trả lời:** "Rất quan trọng: với CAS trừ kho, `:one` trả `ErrNoRows` nghĩa là hết hàng, 409. Nhầm sang `:many` thì nhận mảng rỗng và không lỗi, tức hết hàng thành thành công. Spec §7.4 bắt mỗi hợp đồng như vậy có integration test trên Postgres thật."

**Bẫy:** Chê GORM chung chung ("ORM chậm"). Phải nói được lý do cụ thể với schema này.
**Ôn thêm:** [PostgreSQL](05-postgresql.md), [Kiến thức Go](02-kien-thuc-go.md) (zero value).

### D-08. Dự án · Kỷ luật transaction và ba lỗi rò của Nest

**Ý chính cần nói:**
- Quy tắc spec §7.5: store method tham gia transaction nghiệp vụ nhận `pgx.Tx`, không bao giờ nhận pool.
- Ba lỗi rò của Nest: voucher auto-claim chạy ngoài transaction nên sống sót qua rollback; `AuditService.log` lấy kết nối thứ hai trong transaction đang mở ⇒ deadlock pool dưới PgBouncer; bốn chỗ `tx ?? this.prisma`.
- Transaction có hạn chờ và hạn tổng giống Prisma ([pg/txhan.go](../../internal/platform/pg/txhan.go)).

**Trả lời mẫu:**
"Khi đọc code Nest em thấy ba lỗi cùng một gốc: không có ranh giới rõ giữa 'chạy trong transaction' và 'chạy ngoài'.

Lỗi một: checkout truyền `tx` vào `voucher.consume`, nhưng bên trong `consume` gọi `validateAndCompute` không nhận `tx`, hàm đó lại gọi `claim()` dùng `this.prisma` trực tiếp. Comment ghi 're-validate inside tx', nhưng nó không nằm trong tx. Hậu quả: bản ghi ví voucher do auto-claim tạo vẫn còn sau khi checkout rollback, và lần đọc lại không thấy stock vừa giữ chỗ chưa commit.

Lỗi hai: `AuditService.log` dùng `this.prisma` fire-and-forget ngay trong một transaction đang mở, tức lấy kết nối thứ hai từ pool. Dưới PgBouncer transaction mode với pool hữu hạn, khi tải cao mọi kết nối đều đang giữ transaction và cùng chờ kết nối thứ hai, không ai nhả: deadlock pool.

Lỗi ba: bốn chỗ `tx ?? this.prisma`, nghĩa là quên truyền tx thì âm thầm chạy ngoài transaction.

Ở Go em đặt luật: hàm store nào tham gia transaction nghiệp vụ nhận `pgx.Tx` làm tham số bắt buộc, không nhận pool. Muốn chạy không transaction thì phải là hàm riêng có tên rõ. Như vậy ba lỗi trên không viết ra được mà không bị compiler hay reviewer thấy. Ví dụ product write ở lát 3e: `service_ghi.go` mở transaction có hạn rồi truyền cả `Queries` lẫn `pgx.Tx` vào hàm nghiệp vụ, outbox ghi trên cùng tx đó."

**Hỏi sâu 1:** Lỗi một thì Go sửa luôn hay port nguyên?
**Trả lời:** "Đây là rổ 3 của spec: kiến trúc Go làm nó tự được sửa, nên phải đăng ký trước trong intentional-diffs, và replay phải biết diff ở đó là kỳ vọng. Rổ 3 nguy hiểm nhất vì âm thầm: không đăng ký thì một sai khác đúng trông như lỗi và có người sẽ 'sửa' nó về lại thành bug. Phần checkout thuộc SP4, chưa port."

**Hỏi sâu 2:** Audit ở Go làm thế nào?
**Trả lời:** "Hiện [audit.go](../../internal/platform/audit/audit.go) port đúng hành vi Nest: mỗi lần gọi ghi một dòng, fire-and-forget, lỗi INSERT bị nuốt, nhưng có thêm hạn 5 giây bọc cả lấy kết nối lẫn INSERT. Audit của anonymize thì ghi thẳng trong transaction. Spec dự định gom audit vào context và flush sau commit để không giữ hai kết nối. Với EDR, em sẽ không để audit fire-and-forget: ghi trong cùng transaction hoặc qua outbox."

**Hỏi sâu 3:** Transaction dài có hại gì?
**Trả lời:** "Giữ lock lâu làm request khác chờ; giữ snapshot cũ làm VACUUM không dọn được dead tuple, bảng phình; dưới PgBouncer transaction mode còn chiếm một kết nối server suốt thời gian đó. Nên `pg/txhan.go` đặt hạn chờ lấy kết nối và hạn tổng giống Prisma: production 2 giây chờ, 5 giây tổng."

**Bẫy:** Nói chung chung "dùng transaction cho an toàn" mà không nói được kết nối nào đang giữ tx.
**Ôn thêm:** [PostgreSQL](05-postgresql.md).

### D-09. Dự án · Outbox trong dự án làm tới đâu?

**Ý chính cần nói:**
- Bài toán dual write: ghi DB rồi publish MQ, một bước lỗi là lệch.
- Go: `outbox.Ghi(ctx, tx, SuKien, luc)` INSERT vào `platform.outbox_events` trên chính transaction nghiệp vụ (product write 3e).
- Publisher và cleanup vẫn ở Nest: `FOR UPDATE SKIP LOCKED`, nhưng giữ tới 100 row lock xuyên 100 lần publish.
- Kế hoạch SP4: relay Go claim theo lô, publish ngoài cửa sổ lock, confirm, retry, consumer idempotent qua `processed_events`.

**Trả lời mẫu:**
"Vấn đề outbox giải quyết là dual write: nếu code ghi DB xong rồi mới publish lên RabbitMQ, crash ở giữa thì DB có dữ liệu mà không ai biết; publish trước rồi ghi DB lỗi thì có sự kiện về thứ không tồn tại. Outbox biến hai việc thành một: ghi bản ghi nghiệp vụ và bản ghi sự kiện trong cùng một transaction, cùng commit hoặc cùng rollback; một tiến trình khác đọc bảng outbox và publish.

Phần Go làm là phía ghi: [outbox.go](../../internal/platform/outbox/outbox.go) có hàm `Ghi` nhận transaction đang mở, INSERT vào `platform.outbox_events` với `aggregate_type`, `aggregate_id`, `event_type` là routing key như `product.created`, `payload` jsonb, `max_retries` mặc định 5. Product write ở lát 3e dùng nó. Bảng có partial index `outbox_pending_idx ON (created_at) WHERE status = 'PENDING'`, chỉ chứa việc còn tồn nên nhỏ dù bảng lớn. `trace_context` luôn null vì Go chưa có OpenTelemetry, đăng ký ở ID-040.

Phía đọc và publish vẫn ở Nest. Publisher Nest dùng `FOR UPDATE SKIP LOCKED` nên chạy nhiều instance an toàn, nhưng nó giữ tới 100 row lock trong suốt 100 lần publish mạng, đó là điểm em muốn sửa: claim lô, commit, publish ngoài cửa sổ lock, rồi đánh dấu `PUBLISHED` theo lô bằng `UPDATE ... WHERE id = ANY($1)`. Vì publish rồi mới đánh dấu, có thể publish trùng khi crash giữa hai bước, nên đây là at-least-once và consumer phải idempotent, dùng bảng `processed_events (event_id, consumer)`."

**Hỏi sâu 1:** Polling outbox khác CDC thế nào?
**Trả lời:** "Polling là query bảng định kỳ, đơn giản, không cần hạ tầng thêm, nhưng có độ trễ theo chu kỳ và tốn query khi rảnh. CDC như Debezium đọc WAL của Postgres, độ trễ thấp và không query bảng, nhưng thêm Kafka Connect, replication slot phải giám sát vì slot bị bỏ quên giữ WAL làm đầy đĩa. Với quy mô dự án, polling đủ."

**Hỏi sâu 2:** Thứ tự sự kiện có được đảm bảo không?
**Trả lời:** "Với nhiều publisher song song dùng SKIP LOCKED thì không đảm bảo thứ tự toàn cục. Nếu cần thứ tự theo aggregate, phải publish theo `aggregate_id` tuần tự hoặc consumer kiểm version. Trên Kafka thì dùng `aggregate_id` làm key để cùng partition."

**Bẫy:** Nói dự án Go đã có relay hay consumer. Chưa có.
**Ôn thêm:** [MQ và search](06-mq-search.md).

### D-10. Dự án · Idempotency key hoạt động thế nào?

**Ý chính cần nói:**
- Kiểu Stripe, port từ Nest ([idempotency.go](../../internal/platform/idempotency/idempotency.go)), dùng cho review write (3g).
- Claim bằng `INSERT ... ON CONFLICT DO NOTHING` trong transaction; khoá gồm key, user, endpoint; hash thân request đã chuẩn hoá.
- Hash khác ⇒ 422; `COMPLETED` ⇒ phát lại response; `IN_PROGRESS` dưới 30 s ⇒ 409; quá 30 s ⇒ chiếm lại; lỗi ⇒ nhả khoá; TTL 24 h.
- Khác idempotent consumer ở tầng MQ.

**Trả lời mẫu:**
"Client mạng chập chờn sẽ retry. Với POST tạo review, retry mà không có cơ chế gì thì ra hai review. Idempotency-Key giải quyết: client sinh một key cho mỗi thao tác logic và gửi lại đúng key đó khi retry.

Ở Go, hàm `Bat` nhận request, user, mẫu route. Nó claim key bằng `INSERT ... ON CONFLICT DO NOTHING` trong một transaction: chèn được tức là lần đầu, đánh dấu `IN_PROGRESS` rồi chạy nghiệp vụ. Không chèn được thì đọc dòng cũ: hash thân request khác hash đã lưu thì trả 422, vì cùng key mà khác nội dung là lỗi client; trạng thái `COMPLETED` thì phát lại đúng status và body đã lưu; `IN_PROGRESS` và khoá còn dưới 30 giây thì 409, nghĩa là lần trước đang chạy; quá 30 giây thì coi lần trước đã chết và chiếm lại. Chạy xong thì `Xong` lưu status và body; lỗi thì `Nha` xoá dòng để client thử lại được. Dòng sống 24 giờ. Hash tính trên thân JSON đã chuẩn hoá, nên khác thứ tự key không làm ra hash khác.

Cái này khác với idempotent consumer ở tầng MQ: ở đó khoá là event id, dùng bảng `processed_events`, chống broker giao lại; ở đây khoá do client gửi, chống client retry."

**Hỏi sâu 1:** Hai request cùng key đến cùng lúc thì sao?
**Trả lời:** "Unique constraint đảm bảo chỉ một INSERT thắng. Request kia thấy dòng `IN_PROGRESS` còn trong cửa sổ 30 giây nên nhận 409. Không có khoảng hở check-then-insert vì kiểm và chèn là một câu."

**Hỏi sâu 2:** Lần đầu chạy chậm hơn 30 giây thì sao?
**Trả lời:** "Thì lần thứ hai chiếm lại và có thể chạy song song, tức chạy hai lần. Đó là đánh đổi của cửa sổ khoá: ngắn quá thì rủi ro chạy đôi, dài quá thì client kẹt lâu khi tiến trình thật sự chết. Em giữ 30 giây như Nest. Lớp bảo vệ thứ hai nên là ràng buộc unique ở dữ liệu nghiệp vụ, ví dụ một user chỉ một review cho một mục đơn."

**Bẫy:** Nhầm idempotency key với "method idempotent" của HTTP (GET, PUT, DELETE).
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md), [MQ và search](06-mq-search.md).

### D-11. Dự án · Rủi ro `timestamp without time zone` là gì?

**Ý chính cần nói:**
- Schema có 84 cột `timestamp(3) without time zone`, 1 cột `timestamp(6)` (`search_log.created_at`), không có `timestamptz`. Nest ghi UTC.
- Go ghi `time.Now()` giờ local +07 thì hai backend ghi hai hệ quy chiếu vào cùng cột, lệch 7 giờ, không lỗi nào báo. Spec gọi đây là nguy cơ hỏng dữ liệu duy nhất trong bảng tám nguy cơ.
- Biện pháp: `clock.NowUTC`, lint cấm `time.Now` ngoài `internal/platform/clock`, boot self-test (TimeZone phiên = UTC, timestamp về Go ở UTC).
- Một số lát parse ngày theo kiểu V8 phụ thuộc TZ tiến trình ⇒ container Go phải cùng TZ với Nest.

**Trả lời mẫu:**
"Cột `timestamp without time zone` chỉ lưu con số ngày giờ, không biết đó là giờ ở đâu. Nest ghi giá trị UTC. Nếu code Go của em lỡ dùng `time.Now()` trên máy đặt múi giờ +07, giá trị ghi vào lệch 7 tiếng so với dòng Nest ghi, cùng một cột, và không có lỗi nào: DB nhận, API trả ra, chỉ có dữ liệu sai. Đó là lý do spec xếp nó là nguy cơ hỏng dữ liệu duy nhất trong tám nguy cơ khi hai backend cùng sống.

Em chặn bằng ba lớp. Một: chỉ dùng `clock.NowUTC()` ở [platform/clock](../../internal/platform/clock/). Hai: [lint-no-time-now.sh](../../scripts/lint-no-time-now.sh) chạy trong `make lint` của CI, đỏ nếu có `time.Now()` ngoài package clock. Ba: [selftest.go](../../internal/platform/pg/selftest.go) chạy lúc boot, đọc một timestamp và từ chối khởi động nếu nó không về Go ở UTC, hoặc nếu `TimeZone` của phiên Postgres khác UTC; điều sau quan trọng vì `search_log.created_at` có `DEFAULT now()`, `now()` trả `timestamptz` và khi gán vào cột không múi giờ thì Postgres đổi theo `TimeZone` của phiên.

Còn một lớp nữa ở mức vận hành: lát voucher port đúng `new Date()` của V8 với ngày không có múi giờ, mà V8 đọc theo TZ của tiến trình; lát upload tạo thư mục `yyyy/mm/dd` theo giờ địa phương như Nest. Nên runbook yêu cầu container Go cùng TZ với Nest trước khi cắt 3d.2 và 3f. Phía serialize thì mọi field thời gian dùng `httpx.Time` để luôn ra đúng 3 chữ số mili giây và `Z` như `toISOString()`."

**Hỏi sâu 1:** Sao không đổi luôn sang `timestamptz`?
**Trả lời:** "DDL thuộc Prisma ở repo Nest và hai backend đang cùng đọc ghi. Đổi kiểu cột lúc này là đổi hợp đồng dữ liệu của cả hai bên. Sau cutover em sẽ làm theo expand–contract: thêm cột mới `timestamptz`, ghi cả hai, backfill, chuyển đọc, rồi bỏ cột cũ."

**Hỏi sâu 2:** `timestamptz` có lưu múi giờ không?
**Trả lời:** "Không. Nó lưu một thời điểm tuyệt đối (quy về UTC bên trong), khi xuất ra thì đổi theo `TimeZone` của phiên. Cái tên dễ gây hiểu nhầm. Chính vì nó là thời điểm tuyệt đối nên an toàn hơn cho dữ liệu nhiều nguồn ghi."

**Bẫy:** Nghĩ chỉ cần "set TZ=UTC cho server" là đủ. Phải nói cả lint, self-test và phần parse ngày.
**Ôn thêm:** [PostgreSQL](05-postgresql.md), [Spec tổng §5.2](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md).

### D-12. Dự án · PgBouncer transaction mode ảnh hưởng gì tới code Go?

**Ý chính cần nói:**
- Transaction mode: mỗi transaction có thể chạy trên một kết nối server khác ⇒ trạng thái mức phiên không sống qua transaction (prepared statement có tên kiểu `PREPARE`, `SET`, session advisory lock, LISTEN).
- pgx mặc định dùng prepared statement có tên; dự án dùng `QueryExecModeCacheDescribe` (cache mô tả phía client, gửi qua unnamed statement).
- Advisory lock: dùng bản `xact` (mức transaction) và giữ `hashtext()` phía server với đúng chuỗi literal để Go và Nest tạo cùng key.
- Pool Go 30 kết nối khớp Nest; PgBouncer dev `DEFAULT_POOL_SIZE` 20.

**Trả lời mẫu:**
"Môi trường dev đi qua PgBouncer cổng 6432 ở transaction mode: PgBouncer chỉ gán một kết nối Postgres thật cho client trong thời gian một transaction, xong là trả về pool. Hệ quả là mọi thứ gắn với phiên đều không đáng tin: `SET`, prepared statement có tên, advisory lock mức phiên, LISTEN.

pgx mặc định cache prepared statement có tên theo kết nối. Qua PgBouncer transaction mode, statement chuẩn bị trên kết nối server A, câu sau có thể chạy trên kết nối B chưa có statement đó. Em đặt `DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe` trong [pool.go](../../internal/platform/pg/pool.go): pgx cache phần mô tả kiểu tham số và kết quả ở phía client, còn câu lệnh gửi qua unnamed statement nên không phụ thuộc kết nối server. Pool mặc định 30 kết nối, khớp `max: 30` của Nest, vì mặc định của pgxpool là `max(4, NumCPU)`, quá nhỏ khi có goroutine ghi `search_log` dùng chung pool.

Advisory lock là chỗ em thấy rất dễ sai. Nest chạy cron `outbox-cleanup`, `idempotency-cleanup` với `pg_try_advisory_xact_lock(hashtext('...'))` để chỉ một instance chạy. Ở [lock.go](../../internal/platform/pg/lock.go) em giữ nguyên `hashtext($1)` chạy phía server với đúng chuỗi literal. Nếu em hash chuỗi bằng Go, key ra khác key của Nest, và hai backend cùng nghĩ mình giữ lock, cron chạy đôi. Dùng bản `xact` vì nó nhả khi transaction kết thúc, hợp với transaction mode."

**Hỏi sâu 1:** PgBouncer bản mới hỗ trợ prepared statement trong transaction mode rồi mà?
**Trả lời:** "Đúng, từ PgBouncer 1.21 có `max_prepared_statements` cho prepared statement mức protocol. Em không xác định được bản PgBouncer trong compose của repo Nest khi soạn, nên chọn `CacheDescribe` vì nó an toàn với mọi bản. Lưu ý không dùng `DescribeExec` vì describe và execute có thể rơi vào hai kết nối server khác nhau. Rủi ro của `CacheDescribe` là đổi kiểu cột mà cache mô tả cũ thì decode lỗi tới khi reset cache."

**Hỏi sâu 2:** CI có PgBouncer không?
**Trả lời:** "Không. Job integration trỏ thẳng Postgres, comment trong [ci.yml](../../.github/workflows/ci.yml) ghi rõ bất biến 'advisory lock sống qua pooler' vẫn phải kiểm thủ công trên local. Đó là một khoảng trống em biết."

**Hỏi sâu 3:** Tổng kết nối tới Postgres khi hai backend cùng chạy?
**Trả lời:** "PgBouncer dev nhận tối đa 30 kết nối client của Go cộng 30 của Nest, nhưng phía Postgres vẫn tối đa 20 kết nối server cho mỗi cặp user/database theo `DEFAULT_POOL_SIZE`. Nên pool phía app lớn không có nghĩa là nhiều kết nối thật; nút thắt là PgBouncer."

**Bẫy:** Nói "dùng session advisory lock" hoặc tự hash trong Go.
**Ôn thêm:** [PostgreSQL](05-postgresql.md).

### D-13. Dự án · JWT dùng chung giữa hai backend hoạt động thế nào?

**Ý chính cần nói:**
- HS256 dùng chung `JWT_SECRET`; claims access `{sub, role, sid, tokenType, iat, exp}` đúng thứ tự key của Nest.
- [jwt.go](../../internal/platform/authn/jwt.go): pin họ HMAC (chặn alg confusion, `none`), bắt `tokenType == "access"`, kiểm `sub`, `sid`, `exp`/`nbf` là số JSON.
- Phiên ở Redis dùng chung: allowlist `session:{sid}`, refresh rotation bằng `GETDEL refresh_token:{sid}`, blocklist; ma trận xuyên backend X1–X8.
- AuthZ: RBAC 62 permission, Ownership đọc chủ từ DB (fail closed), RecentAuth 15 phút.

**Trả lời mẫu:**
"Trong cửa sổ strangler, người dùng có thể login ở Nest rồi request sau đi vào Go, nên hai backend phải hiểu cùng token và cùng phiên. Token là JWT HS256 ký bằng chung `JWT_SECRET`, claims đúng thứ tự key của Nest.

Ở phía verify, [jwt.go](../../internal/platform/authn/jwt.go) làm mấy việc mà em coi là bắt buộc. Keyfunc kiểm phương thức ký thuộc họ HMAC, nếu không là từ chối trước khi tin chữ ký; đó là cách chặn tấn công đổi `alg` sang `none` hoặc nhầm thuật toán. Bắt buộc `tokenType == "access"`, vì refresh token sống 7 ngày cũng ký cùng secret, thiếu kiểm này thì refresh token dùng làm access token được. Kiểm `sub` và `sid` có mặt; `exp`, `nbf` phải là số JSON vì thư viện Go chấp nhận cả chuỗi số trong khi jsonwebtoken của Nest thì không. Đồng hồ tiêm qua `jwt.WithTimeFunc` để test được.

JWT hợp lệ chưa đủ: phiên phải còn trong allowlist `session:{sid}` trên Redis, và `blocklist:sid:{sid}` cho phép thu hồi trước hạn. Refresh dùng `GETDEL refresh_token:{sid}` nên mỗi refresh token chỉ dùng được một lần; dùng lại là dấu hiệu bị đánh cắp. Vì rotation là một lần, em phải có ma trận X1–X8 trong spec SP2: login ở Nest, dùng ở Go, refresh ở Go, dùng token mới ở Nest, và chiều ngược lại, khoá tài khoản xen kẽ hai bên; mỗi route auth cắt phải xanh 3 lần liên tiếp.

Phía phân quyền có ba lớp: RBAC 62 permission với set `perms:<role>` trong Redis; Ownership cho tài nguyên có chủ, ADMIN qua, không phải chủ thì 403, lỗi kiểm thì 500 tức fail closed; RecentAuth cho route ghi product, phiên phải xác thực trong 15 phút."

**Hỏi sâu 1:** HS256 dùng chung secret có vấn đề gì?
**Trả lời:** "Ai có secret thì vừa verify vừa ký được, nên mọi service verify đều là nơi rò được quyền ký. Với nhiều service, em chuyển sang ký bất đối xứng EdDSA hoặc ES256, chỉ auth service giữ private key, các service khác lấy public key qua JWKS, kèm kiểm `aud` và `iss`. Dự án giữ HS256 vì phải tương thích Nest trong lúc migrate, và hiện chưa kiểm `aud`/`iss`."

**Hỏi sâu 2:** Login thất bại chống dò user thế nào?
**Trả lời:** "Khi email không tồn tại, [service.go](../../internal/iam/auth/service.go) vẫn chạy bcrypt so với một dummy hash cost 12, để thời gian phản hồi như khi email tồn tại mà sai mật khẩu. Chống brute force bằng đếm `login_attempts` theo email và IP, khoá email từ 5 lần, IP từ 20. Có lỗi port nguyên NB-042: `INCR` và `EXPIRE` là hai lệnh rời, `EXPIRE` lỗi thì key không bao giờ hết hạn, khoá vĩnh viễn; sửa đúng là một script Lua."

**Hỏi sâu 3:** Ownership sao không kiểm trong câu SQL luôn?
**Trả lời:** "Kiểm trong SQL (`WHERE id = $1 AND owner_id = $2`) gọn hơn, nhưng Nest kiểm ở guard với thông điệp và status riêng, nên Go giữ guard để khớp hợp đồng. Điểm em giữ nguyên tắc là guard fail closed và panic lúc dựng route nếu thiếu dependency, để không có route nào vô tình không được bảo vệ."

**Bẫy:** Nói JWT "stateless nên không cần Redis". Dự án dùng allowlist phiên, có thu hồi.
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md), [spec SP2](../superpowers/specs/2026-10-05-sp2-auth-design.md).

### D-14. Dự án · Vì sao tự viết circuit breaker?

**Ý chính cần nói:**
- Breaker bọc lời gọi ES; lỗi hoặc breaker mở ⇒ fallback PostgreSQL FTS, response `degraded: true`.
- [breaker.go](../../internal/platform/breaker/breaker.go) port máy trạng thái opossum 8.5.0 (CLOSED/OPEN/HALF_OPEN, cửa sổ lăn theo bucket) vì `sony/gobreaker` và `hystrix-go` reset số đếm khi đổi trạng thái hoặc đếm theo generation.
- Có test khớp oracle opossum; breaker là của từng process.
- NB-010: input không giới hạn làm một client ẩn danh mở breaker cho mọi người.

**Trả lời mẫu:**
"`GET /search` gọi Elasticsearch. Nếu ES chậm hay chết, không breaker thì mỗi request chờ timeout, dồn goroutine và kết nối. Breaker đếm lỗi trong một cửa sổ thời gian; quá ngưỡng thì mở, request sau trả lỗi ngay không gọi ES; sau một thời gian chuyển sang nửa mở, cho vài request thử, thành công thì đóng lại. Trong dự án, khi breaker mở hoặc lời gọi ES lỗi, service log `search.fallback_triggered` rồi chạy truy vấn FTS trên `catalog.product_view` và gắn `degraded: true` vào response.

Em tự viết vì phải khớp hành vi của opossum 8.5.0, thư viện Nest dùng. Hai thư viện Go phổ biến là `sony/gobreaker` và `hystrix-go` reset bộ đếm khi đổi trạng thái hoặc đếm theo generation, nên không tái tạo được mấy luật của opossum, ví dụ đếm `fires` ngay cả khi đang OPEN, hay giữ số đếm cũ trong cửa sổ lăn. Mà nếu breaker hai bên hành xử khác nhau thì cùng một request, một bên trả kết quả ES, bên kia trả kết quả FTS, shadow diff đỏ. Test `TestBreaker_KhopOracleOpossum` khoá từng luật.

Có một lỗi port nguyên đáng kể: NB-010. `limit`, `minPrice`, `maxPrice` không có giới hạn trên, cursor là mảng JSON tuỳ ý, nên client ẩn danh làm ES trả 4xx/5xx, mỗi lần tính một lỗi; 5 lỗi trong 10 giây mở breaker 30 giây cho mọi người dùng. Đó là một dạng DoS. Cách sửa là validate input, và cho breaker bỏ qua lỗi 4xx do input."

**Hỏi sâu 1:** Breaker là của từng process, có vấn đề gì không?
**Trả lời:** "Có: Nest và Go mỗi bên một breaker, nên khi ES chậm quanh ngưỡng timeout 1,5 giây, một bên có thể đã chuyển FTS còn bên kia chưa. Cặp đó là diff thật, cutover-log quy định phiên không đạt, tra log hai phía theo correlation id rồi chạy lại khi ES ổn. Ở nhiều instance, breaker cục bộ vẫn là lựa chọn phổ biến vì đơn giản và không cần phối hợp."

**Hỏi sâu 2:** Fallback sang DB có luôn tốt không?
**Trả lời:** "Không. Với read path người dùng, trả kết quả kém hơn tốt hơn lỗi. Nhưng fallback đổ tải sang Postgres đúng lúc hệ thống đang yếu, và ở đây FTS còn lệch ngữ nghĩa với ES (NB-008, NB-009). Với ingest path như telemetry EDR, em không fallback query sang DB mà để log bền như Kafka giữ lag, và báo trạng thái degraded."

**Bẫy:** Chỉ nói "breaker để chống cascading failure" mà không nói tại sao phải tự viết.
**Ôn thêm:** [MQ và search](06-mq-search.md), [Concurrency, mạng, TLS](04-concurrency-network-tls.md).

### D-15. Dự án · Graceful shutdown 3 pha hoạt động thế nào?

**Ý chính cần nói:**
- Ba pha: 2 s ngừng nhận việc (readiness flip, `srv.Shutdown`), 20 s drain việc đang bay, 5 s đóng PG/Redis/MQ.
- Hook trong pha chạy song song bằng goroutine + `WaitGroup` + `context.WithTimeout`, `select` giữa `done` và `ctx.Done()`: pha luôn trả về trong budget.
- K8s: `terminationGracePeriodSeconds=45` = 15 s preStop + 27 s + 3 s đệm.
- Ghi search_log nền dùng bộ đếm `boDemViec` vì `WaitGroup` cấm `Add` khi đang `Wait`.

**Trả lời mẫu:**
"Khi K8s dừng pod, nó gỡ pod khỏi endpoint rồi gửi SIGTERM, chờ hết grace period thì SIGKILL. Mục tiêu của em là không cắt ngang request đang chạy và không bị SIGKILL giữa chừng.

[shutdown.go](../../internal/platform/lifecycle/shutdown.go) chia ba pha với budget cố định, port nguyên từ Nest: pha 1 hai giây để ngừng nhận việc, gồm lật readiness sang not ready và gọi `srv.Shutdown` để đóng listener; pha 2 hai mươi giây để chờ request HTTP đang bay về 0, đếm bằng `DrainTracker`; pha 3 năm giây để đóng pool Postgres, Redis, kết nối RabbitMQ. Thứ tự hook trong [main.go](../../cmd/api/main.go) khớp `main.ts` của Nest.

Trong `runPhase`, mỗi hook chạy một goroutine, `wg.Add(1)` và `defer wg.Done()`; một goroutine khác `wg.Wait()` rồi `close(done)`; rồi `select` giữa `done` và `ctx.Done()` của `context.WithTimeout(parent, budget)`. Đây là mẫu 'WaitGroup có timeout'. Hook treo không kéo dài pha; comment trong code nói rõ goroutine của hook treo sẽ rò, chấp nhận được vì hàm chỉ chạy một lần khi tiến trình thoát.

Con số khớp manifest: grace period 45 giây bằng 15 giây preStop sleep (chờ endpoint gỡ xong ở các node), cộng 2 + 20 + 5 giây ba pha, cộng 3 giây đệm. Comment ghi 'đổi các hằng số này thì phải đổi cả manifest'.

Có một chi tiết em học được: request đang bay vẫn có thể sinh việc ghi `search_log` nền trong pha 2, tức thêm việc khi đang có người chờ. `sync.WaitGroup` cấm `Add` từ 0 khi một `Wait` cũ chưa trả về, nên em viết `boDemViec` trong [search_log.go](../../internal/search/search_log.go): mutex, bộ đếm, và một channel đóng khi đếm về 0, tạo mới mỗi lần đếm rời 0."

**Hỏi sâu 1:** Vì sao cần preStop 15 giây, SIGTERM rồi ngừng nhận là đủ?
**Trả lời:** "Việc gỡ pod khỏi endpoint và việc gửi SIGTERM xảy ra song song, kube-proxy hay ingress ở các node cập nhật trễ. Nếu ngừng nhận ngay, request vẫn được định tuyến tới pod trong vài giây và bị từ chối. preStop sleep cho thời gian để mọi nơi ngừng gửi trước khi app đóng listener."

**Hỏi sâu 2:** `srv.Shutdown` chạy trong pha 1 với budget 2 giây, mà nó chờ kết nối rảnh, có mâu thuẫn không?
**Trả lời:** "`Shutdown` đóng listener ngay rồi chờ các kết nối về trạng thái rảnh cho tới khi context hết hạn. Hết 2 giây nó trả lỗi context nhưng listener đã đóng, không nhận kết nối mới; việc chờ request đang chạy chuyển sang pha 2 với `DrainTracker`. Tách như vậy để pha 1 luôn nhanh và pha 2 đo đúng thứ cần đo là request đang bay."

**Hỏi sâu 3:** Repo có manifest K8s không?
**Trả lời:** "Repo Go không có Dockerfile hay manifest; comment nhắc tới manifest của hệ hiện tại. Code đã sẵn sàng về vòng đời, phần đóng gói em chưa làm, đó là việc em liệt kê là sẽ làm sớm."

**Bẫy:** Quên rằng `ListenAndServe` trả `http.ErrServerClosed` khi shutdown bình thường; xử lý nó như lỗi là sai.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md), [Linux, Docker, Git](08-linux-docker-git.md).

### D-16. Dự án · Cutover và rollback bằng SIGHUP hoạt động thế nào?

**Ý chính cần nói:**
- `routes.yaml` là bảng route; sửa một dòng rồi SIGHUP proxy là cutover hoặc rollback.
- [routes.go](../../internal/proxy/routes.go): `Table{rules atomic.Pointer[[]rule]}`; parse + validate trọn file trước khi `Store`; lỗi thì giữ bảng cũ, toàn hoặc không.
- Không khoá trên đường nóng `Match()`; request luôn thấy trọn bảng cũ hoặc trọn bảng mới.
- Luật allowlist: cấm `*` ở mode shadow/go.

**Trả lời mẫu:**
"Proxy đăng ký `signal.Notify` cho SIGHUP trong [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go). Nhận tín hiệu thì gọi `Table.Reload`. Reload đọc file, parse và validate toàn bộ: mode phải hợp lệ, match phải đúng cú pháp, không được dùng `*` cho mode shadow hay go. Chỉ khi mọi rule đều hợp lệ mới `t.rules.Store(&rules)`. Có lỗi ở bất kỳ đâu thì return sớm, bảng đang chạy giữ nguyên.

Bảng lưu trong `atomic.Pointer[[]rule]`. Mỗi request gọi `Match()` đọc con trỏ một lần bằng `Load` và dùng slice đó tới hết. Vì thay cả con trỏ, không sửa slice tại chỗ, request không bao giờ thấy bảng nửa cũ nửa mới, và đường nóng không cần mutex.

Nhờ vậy cutover và rollback là cùng một thao tác: đổi `mode: nest` thành `mode: go` hay ngược lại, gửi HUP. Runbook ghi từng lần: sửa dòng, HUP, chạy smoke không ghi ([scripts/smoke-sp3.sh](../../scripts/smoke-sp3.sh): mọi ca dừng trước khi chạm dữ liệu, như không token 401, thiếu CSRF 403), ghi vào cutover-log; có vấn đề thì đổi lại và HUP."

**Hỏi sâu 1:** Sau SIGHUP, cùng một URL lúc vào Go lúc vào Nest, atomic hỏng à?
**Trả lời:** "Không phải atomic hỏng. Request đã `Load` bảng cũ trước khi `Store` sẽ đi theo bảng cũ tới hết, đó là đúng thiết kế. Nếu hiện tượng kéo dài thì nghi ngờ khác: nhiều instance proxy chưa cùng nhận HUP, hoặc URL khác hoa thường (ID-003: Table phân biệt hoa thường, biến thể hoa về Nest), hoặc client giữ kết nối keep-alive tới một instance cũ."

**Hỏi sâu 2:** Sao không watch file tự động?
**Trả lời:** "Watch file tiện nhưng một lần lưu file dở dang có thể bị nạp. Với SIGHUP, người vận hành chủ động quyết định thời điểm, và reload lỗi thì giữ bảng cũ, log rõ. Cho hạ tầng tạm của migration, chủ động tốt hơn tự động."

**Bẫy:** Dùng mutex cho mỗi lần đọc rồi nói "an toàn"; đúng nhưng không giải thích được vì sao atomic pointer tốt hơn ở đây.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) (sync/atomic), [Linux, Docker, Git](08-linux-docker-git.md) (signal).

### D-17. Dự án · Kể về sự cố readiness 503

**Ý chính cần nói:**
- 16/11/2026: readiness của Nest, Go và proxy đều trả 503; liveness 200.
- Nguyên nhân: container Elasticsearch đã dừng từ 08/10/2026 (exit 143, phù hợp SIGTERM, không OOM), restart policy `no`. Không do đổi routing.
- Chẩn đoán chỉ đọc: log Nest, kiểm từng dependency bằng cấu hình Go, `ss`, management API RabbitMQ, `docker inspect`.
- Phục hồi: `docker start` đúng một lần, kiểm trong 120 giây (xong 18,5 giây); đổi restart policy `unless-stopped`; thêm regression test.

**Trả lời mẫu:**
"Ngày 16/11, sau khi vừa cắt vài route, em thấy `/health/ready` của cả Nest, Go và proxy đều 503, liveness vẫn 200. Phản xạ đầu là nghi lần cắt route, nhưng cả Nest cũng 503 nên em tách ra kiểm từng dependency theo cách chỉ đọc.

Response readiness không nói dependency nào lỗi, vì filter của Nest chỉ giữ message. Nên em đọc log của Nest: Terminus ghi PostgreSQL, Redis, RabbitMQ up, Elasticsearch down với `ECONNREFUSED 127.0.0.1:9200`. Em kiểm độc lập bằng cấu hình của Go: `SELECT 1` trong transaction READ ONLY trả 1, Redis PING trả PONG, `ss` thấy kết nối ESTABLISHED của cả hai tiến trình tới 5672, management API RabbitMQ báo hai kết nối running, còn ES từ chối kết nối. `docker inspect` cho thấy container ES `exited`, exit code 143, không OOM, đã dừng từ 08/10, restart policy `no`. Tức đây là trạng thái hạ tầng có từ trước, không phải do đổi routing; exit 143 phù hợp với SIGTERM nhưng không xác định được ai gửi.

Phục hồi: khi được chủ dự án cho phép, em chạy `docker start` đúng một lần trên container hiện có, giữ cấu hình và volume, có giới hạn kiểm 120 giây: chờ cluster `green` rồi mới kiểm ứng dụng. Xong trong 18,5 giây, cả ba readiness 200. Sau đó đổi restart policy sang `unless-stopped`, cập nhật compose ở repo gốc, và thêm test [elasticsearch_ready_test.go](../../internal/health/elasticsearch_ready_test.go) với HTTP server giả để khoá hành vi: lỗi mạng hoặc `red` trả 503, `yellow`/`green` trả 200. Toàn bộ ghi ở [readiness-503-diagnosis](../superpowers/research/2026-11-16-readiness-503-diagnosis.md), kèm quy trình nếu tái diễn."

**Hỏi sâu 1:** Readiness có nên phụ thuộc ES không? ES chết thì cả service bị rút khỏi load balancer.
**Trả lời:** "Câu hỏi hay. Go giữ đúng hợp đồng health của Nest nên ES down là 503. Nhưng search đã có fallback FTS, nên về nguyên tắc service vẫn phục vụ được. Nếu tự thiết kế, em chỉ đưa vào readiness những dependency mà thiếu nó thì service vô dụng (Postgres), còn dependency có fallback thì báo qua metric và trạng thái degraded. Nếu không, một dependency phụ chết làm mọi pod cùng not ready, tức tự gây sập toàn bộ."

**Hỏi sâu 2:** Vì sao không restart luôn ứng dụng cho chắc?
**Trả lời:** "Vì health check gọi ES theo từng request, ES lên là readiness tự xanh. Restart thêm là thêm thay đổi mà không cần, và làm mất trạng thái để điều tra. Quy trình ghi rõ: không xoá volume, không recreate, không reindex để che lỗi."

**Bẫy:** Kể sự cố như anh hùng cứu production. Đây là môi trường dev, nói đúng như vậy; giá trị nằm ở cách chẩn đoán.
**Ôn thêm:** [Linux, Docker, Git](08-linux-docker-git.md).

### D-18. Dự án · Khó khăn lớn nhất của dự án là gì?

**Ý chính cần nói:**
- Khó nhất không phải viết Go mà là khớp những hành vi ngầm định của Node/Express/Prisma mà không tài liệu nào ghi.
- Ví dụ: `Boolean('false')`, thông điệp lỗi của body-parser và V8, độ sâu JSON gây `RangeError` phụ thuộc JIT, decimal.js treo, định dạng thời gian và tiền, cursor theo thứ tự key.
- Cách vượt: không đoán; chụp golden từ Nest, probe trên Nest chạy thật, sổ NB và ID.

**Trả lời mẫu:**
"Khó nhất với em là những thứ hợp đồng không ghi nhưng frontend phụ thuộc. 'Khớp 1:1' nghe đơn giản cho tới khi em thấy những điều như: `Boolean('false')` là `true` nên bộ lọc chạy ngược; class-validator sinh thông điệp tiếng Việt theo một thứ tự riêng; body-parser của Express báo lỗi JSON bằng chính thông điệp của V8; thân JSON lồng sâu làm Nest 500 vì `RangeError` ở độ sâu phụ thuộc hình dạng dữ liệu và trạng thái JIT, có lúc mảng 1272 tầng, có lúc object 2189 tầng; `encoding/json` của Go cắt số 0 cuối của thời gian còn `toISOString()` luôn có 3 chữ số; tiền có field ra `"100.0000"`, có field ra `"100"`.

Cách em vượt qua là bỏ hẳn việc đoán. Spec §5.1 có một luật: mọi status 4xx và mọi chuỗi `msg` phải đến từ bản chụp golden của Nest, không từ suy đoán; mặc định lỗi không rõ là 500 để nó hỏng ồn ào trong shadow, thay vì một 404 với câu tự chế trông gần đúng rồi lọt qua. Với thứ không chụp được, em viết probe chạy trên Nest thật, ví dụ probe P1 bắn request vi phạm nhiều guard cùng lúc để biết thứ tự guard. Với độ sâu JSON, Go không thể khớp cái phụ thuộc JIT, nên em chọn ngưỡng cố định 1272 và đăng ký ở ID-034. Mỗi chỗ Nest sai mà Go giữ thì ghi NB có test khoá.

Bài học em mang theo: trong hệ thống thật, hợp đồng thực sự là hành vi quan sát được, không phải tài liệu. Muốn thay một hệ thống mà không làm vỡ ai thì phải đo hành vi trước."

**Hỏi sâu 1:** Có lúc nào em muốn bỏ cuộc hay đổi chiến lược không?
**Trả lời:** "Có lúc quy trình quá chậm: mỗi lát có khảo sát, addendum, plan dài. Ngày 12/12 em đổi sang quy trình nhanh: một module sheet một trang, corpus sinh bằng script, một PR code một PR cắt, không chạy lại toàn bộ cổng khi binary Go không đổi. Nhưng giữ quy trình đầy đủ cho phần ownership, idempotency, outbox, tiền, SP4, SP5. Sau đó 3c–3g xong code trong vài ngày."

**Hỏi sâu 2:** Phần nào kỹ thuật khó nhất?
**Trả lời:** "Phía trước là realtime: tự viết Engine.IO/Socket.IO để `socket.io-client` thật của frontend nối vào, có long-polling rồi upgrade lên WebSocket. ADR-003 ghi probe P2 cho thấy khả thi, và có probe P4 bắt buộc trước SP6 về redis-adapter khi hai server cùng sống. Phần đó em chưa làm."

**Bẫy:** Chọn một khó khăn chung chung ("học Go khó"). Phải là khó khăn cụ thể, có cách vượt và bài học.
**Ôn thêm:** [So sánh Go, Node, PHP](03-so-sanh-go-node-php.md).

### D-19. Dự án · Nếu làm lại, em sẽ làm khác gì?

**Ý chính cần nói:**
- Đo baseline hiệu năng của Nest từ SP0 để sau có so sánh công bằng.
- Đóng gói và cổng chất lượng ngay từ SP0: Dockerfile, `-race`, `govulncheck`, pprof nội bộ, OpenTelemetry.
- Cắt trên dev ngay sau mỗi lát thay vì dồn (80 có code, 26 đã cắt).
- Dùng quy trình nhẹ cho lát rủi ro thấp sớm hơn.

**Trả lời mẫu:**
"Em có bốn điều sẽ làm khác.

Một, đo baseline từ đầu. Em có số EXPLAIN và số đo tải lẻ, nhưng không có benchmark có kiểm soát của Nest trước khi bắt đầu. Giờ ai hỏi Go có tốt hơn không, em không có số để trả lời. Lẽ ra SP0 nên có một bộ k6 cố định chạy trên vài endpoint với giới hạn tài nguyên như nhau.

Hai, cổng chất lượng cho code đồng thời từ SP0: `go test -race` trong CI, `govulncheck`, pprof trên cổng nội bộ. Code có nhiều goroutine như proxy, mq, search_log mà CI không có race detector là một rủi ro em tự để lại. Thêm OpenTelemetry từ đầu thì đã không phải đăng ký ID-040 vì outbox thiếu `trace_context`. Và một Dockerfile cho repo Go.

Ba, cắt trên dev ngay sau mỗi lát. Hiện 80 route có code nhưng chỉ 26 đang chạy go; khoảng cách đó làm rủi ro dồn lại, và runbook cắt 3c–3g phải xử lý một lúc nhiều điều kiện vận hành như TZ, biến MinIO, binary mới.

Bốn, quy trình nhẹ cho phần ít rủi ro sớm hơn. Quy trình nhanh từ 12/12 cho thấy em đã quá tay ở các lát đầu, trong khi chỗ thật sự cần nặng tay là tiền, ownership, outbox.

Điều em giữ nguyên: strangler có oracle, sổ NB/ID, và luật store nhận `pgx.Tx`."

**Hỏi sâu 1:** Nếu làm lại có chọn Go nữa không?
**Trả lời:** "Với mục tiêu học Go thì có. Nếu mục tiêu chỉ là sản phẩm, em sẽ tách flash-sale engine và realtime sang Go, giữ CRUD ở Nest, vì phần CRUD chiếm nhiều công nhất mà lợi ít nhất."

**Bẫy:** Trả lời "không có gì phải đổi" (thiếu tự phản tỉnh) hoặc chê toàn bộ (thiếu chính kiến).
**Ôn thêm:** [Đối chiếu JD](01-doi-chieu-jd.md) mục điểm yếu.

### D-20. Dự án · Kế hoạch SP4, SP5, SP6 là gì?

**Ý chính cần nói:**
- SP4 trading: asynq cho jobs, publisher + consumer RabbitMQ, cart, checkout, order, payment (signer VNPay/MoMo khớp byte, webhook), refund, saga, outbox relay, stock; cắt queue `reservation-expiry`.
- SP5 flash-sale engine: dùng lại nguyên hai file Lua của Nest; DoD 200 người mua đồng thời, stock 50 ⇒ sold 50, không âm.
- SP6 realtime: Engine.IO/Socket.IO tự viết; conformance test với `socket.io-client` thật; probe P4 redis-adapter trước.
- Chưa có spec/plan SP4; NB-047 sửa đầu tiên sau cutover, NB-015 (cron partition) ở lại Nest tới khi SP4 port.

**Trả lời mẫu:**
"Ba sub-project còn lại đều khó hơn phần đã làm.

SP4 là trading core. Đây là nơi consumer đầu tiên xuất hiện ở Go: `platform/jobs` dùng `hibiken/asynq` (quyết định D13, gần BullMQ nhất), publisher và consumer RabbitMQ, rồi cart, checkout, order, payment với signer VNPay/MoMo phải khớp từng byte, webhook, refund, saga, relay outbox. Queue `reservation-expiry` (delay 15 phút) phải cắt theo quy trình: Nest ngừng enqueue qua feature flag, chờ hết cửa sổ delay lớn nhất, xác nhận queue BullMQ rỗng, rồi mới bật Go. Consumer chỉ thuộc một backend tại một thời điểm. DoD có test oversell, test bù trừ saga, signer khớp byte, replay xanh. Hiện SP4 chưa có spec và plan.

SP5 là flash-sale engine. Hai file Lua atomic của Nest dùng lại nguyên xi vì Lua không phụ thuộc ngôn ngữ, chỉ cần nạp theo SHA giống nhau. DoD: 200 người mua đồng thời, stock 50, kết quả `sold == 50`, `remaining == 0`, không bao giờ âm.

SP6 là realtime: tự viết Engine.IO v4/Socket.IO v5 tối thiểu, hai namespace, tám event, room `campaign:{id}`, reconnect, ping/pong, ack, kiểm bằng chính `socket.io-client` thật. Trước khi mở SP6 phải làm probe P4: nếu cắt từng namespace, message Nest publish qua redis-adapter phải tới được client nối vào Go.

Về lỗi bảo mật: NB-047 không phải cổng chặn trước SP4; quy tắc vẫn là port nguyên rồi sửa sau cutover, NB-047 là lỗi sửa đầu tiên."

**Hỏi sâu 1:** Saga trong checkout em định làm thế nào?
**Trả lời:** "Theo hướng orchestration: checkout giữ chỗ kho, tạo order trạng thái chờ thanh toán, enqueue job hết hạn 15 phút; thanh toán thành công thì xác nhận bán, hết hạn hoặc thất bại thì bù trừ (nhả kho, huỷ voucher). Mỗi bước idempotent với khoá trong `inventory_ledger` và `processed_events`. Chi tiết sẽ chốt trong spec SP4."

**Bẫy:** Nói như đã làm. Phải dùng thì tương lai và nói rõ chưa có spec.
**Ôn thêm:** [MQ và search](06-mq-search.md), [Spec tổng §9](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md).

### D-21. Dự án · Kinh nghiệm này áp vào EDR server thế nào?

**Ý chính cần nói:**
- Thừa nhận ngay: chưa làm EDR, chưa có mTLS, gRPC, Kafka, detection engine.
- Mang theo được: tư duy dữ liệu không được sai (transaction, outbox, idempotency), kiểm chứng bằng so sánh, vận hành có runbook và rollback, concurrency có trần và timeout, xử lý phụ thuộc lỗi.
- Ánh xạ cụ thể: supervisor reconnect → kết nối agent; feature flag invalidate → phân phối policy; routes.yaml atomic → rollback rule/version; breaker → degrade; partition `search_log` → telemetry theo thời gian.

**Trả lời mẫu:**
"Em nói thẳng là em chưa làm EDR, và các phần lõi như mTLS cho agent, gRPC, Kafka, detection engine em mới ở mức kiến thức.

Những gì em mang theo được là cách làm. Thứ nhất, dữ liệu không được sai và không được mất: em đã làm outbox trong transaction, idempotency ở tầng HTTP, bảng inbox cho consumer. Telemetry EDR cần đúng những thứ đó ở quy mô lớn hơn: agent đánh số thứ tự, buffer khi offline, server chỉ ACK sau khi ghi bền, consumer khử trùng theo `(agent_id, seq)`.

Thứ hai, concurrency có kỷ luật: mọi goroutine nền có trần thời gian, có cách chờ khi shutdown, mirror có giới hạn body và timeout. Với hàng chục nghìn kết nối agent, kỷ luật đó quyết định có rò goroutine hay không.

Thứ ba, thay đổi có thể rollback nguyên tử: `routes.yaml` đổi bảng bằng `atomic.Pointer`, lỗi thì giữ bảng cũ. Cập nhật rule hay signature cho agent nên giống vậy: có version, phát hành theo vòng, rollback bằng chuyển con trỏ. Feature flag trong dự án có cache cục bộ và invalidate qua Redis Pub/Sub, giống bài toán đẩy policy xuống nhiều nơi.

Thứ tư, cách xử lý phụ thuộc lỗi: breaker và fallback cho read path. Nhưng em cũng hiểu ingest path khác: khi kho lưu trữ chậm thì không được vứt telemetry, phải để log bền giữ lag.

Và em có kế hoạch lấp khoảng trống cụ thể: một spike agent giả nối gRPC bidi stream trên mTLS, server ghi Kafka, consumer áp một rule IoC đơn giản, ghi ClickHouse. Em liệt kê chi tiết trong bản đối chiếu JD của mình."

**Hỏi sâu 1:** Em sẽ thiết kế kênh agent–server thế nào?
**Trả lời:** "gRPC bidi stream trên TLS 1.3 + mTLS. Enrollment: agent cài kèm token một lần, sinh khoá riêng tại máy, gửi CSR, server ký cert ngắn hạn với agent ID trong SAN. Mỗi kết nối, server lấy danh tính từ cert trong `VerifyConnection` hoặc `peer.FromContext`, kiểm denylist thu hồi. Telemetry gửi theo lô có số thứ tự, server ACK sau khi ghi Kafka; flow control của HTTP/2 cộng giới hạn lô cho backpressure. Lệnh và policy đi chiều ngược trên cùng stream. Heartbeat để phát hiện kết nối half-open."

**Hỏi sâu 2:** 100.000 agent thì một instance Go chịu được không?
**Trả lời:** "Em không có số đo nên không khẳng định. Giới hạn thường là bộ nhớ mỗi kết nối (buffer TLS, HTTP/2, goroutine), file descriptor, và CPU cho handshake khi nhiều agent nối lại cùng lúc sau sự cố. Cách làm đúng là đo bằng load test kết nối giả, đặt giới hạn mỗi instance, scale ngang sau load balancer L4, và cho agent reconnect có jitter để tránh bão handshake."

**Bẫy:** Gượng ép "dự án em giống EDR". Nói rõ khác biệt, chỉ nói phần dùng lại được.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [MQ và search](06-mq-search.md), [Đối chiếu JD](01-doi-chieu-jd.md).

### D-22. Dự án · Rate limit dùng chung Redis giữa hai backend thế nào?

**Ý chính cần nói:**
- Sliding window trên Redis sorted set, key `rate_limit:{subject}:{path}`, port nguyên RateLimitGuard ([ratelimit.go](../../internal/platform/ratelimit/ratelimit.go)); token bucket bằng Lua cho search, login.
- Hai backend chung key, chung Redis: lệch một ký tự trong key là hai bucket; lệch thứ tự lệnh là lệch ngưỡng 429.
- Một pipeline (không MULTI): ZREMRANGEBYSCORE → ZCARD → ZADD → EXPIRE; quyết định theo ZCARD đọc trước ZADD nên request bị 429 vẫn được ghi.
- Redis lỗi ⇒ fail-open (như Nest); bản mirror không chạm Redis.

**Trả lời mẫu:**
"Rate limit của Nest là sliding window trên sorted set: mỗi request ZADD một phần tử với score là thời điểm, xoá phần tử cũ hơn cửa sổ, đếm số còn lại. Trong cửa sổ strangler, một người dùng có request vào Nest và request vào Go, nên hai bên phải đếm cùng một bucket. Comment đầu [ratelimit.go](../../internal/platform/ratelimit/ratelimit.go) nói đúng điều đó: lệch một ký tự trong key là hai bên đếm hai bucket khác nhau; lệch thứ tự ZCARD và ZADD là lệch ngưỡng 429.

Nên Go port nguyên từng chi tiết: key `rate_limit:<subject>:<path>` với path là `req.path` thô của Express; một pipeline không MULTI giống `pipeline()` của ioredis, gồm ZREMRANGEBYSCORE, ZCARD, ZADD, EXPIRE; quyết định theo ZCARD đọc trước ZADD, nên request bị 429 vẫn được ghi vào ZSET. Redis lỗi thì log warn và coi ZCARD bằng 0, tức fail-open, khớp Nest. Bản mirror có cờ thì return ngay, không chạm Redis, nếu không mỗi request bị đếm hai lần. Có sai khác đăng ký ID-005: khi không có `X-Forwarded-For`, Node thấy IP dạng `::ffff:127.0.0.1`, Go thấy `127.0.0.1`, chỉ gặp ở dev vì production luôn có XFF từ ingress.

Token bucket (`tb:{name}:{subject}`) cho search và login chạy bằng script Lua ([token_bucket.lua](../../internal/platform/ratelimit/token_bucket.lua)) để đọc-tính-ghi là nguyên tử."

**Hỏi sâu 1:** Pipeline không MULTI thì có race không?
**Trả lời:** "Có: hai request đồng thời cùng đọc ZCARD trước khi cái kia ZADD, nên có thể lọt quá ngưỡng một chút. Với rate limit chống lạm dụng, sai số nhỏ đó chấp nhận được, và Go phải giống Nest. Nếu cần chính xác, em dùng script Lua như token bucket."

**Hỏi sâu 2:** Fail-open có đúng không?
**Trả lời:** "Tuỳ mục đích. Rate limit chung thì fail-open hợp lý: Redis chết không nên làm sập cả API. Nhưng chống brute force đăng nhập nên cân nhắc fail-closed hoặc có lớp dự phòng cục bộ, vì đó là kiểm soát bảo mật."

**Bẫy:** Nói "dùng thư viện rate limit của Go". Không được, vì phải chung bucket với Nest.
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md).

---

## Phần 2: Câu hỏi hành vi

Mẹo chung: trả lời theo STAR trong 2–3 phút, phần Action dài nhất và dùng "em" (việc mình làm), phần Result nói kết quả đo được hoặc quan sát được, cộng bài học. Nếu có ví dụ từ công việc thật phù hợp hơn, dùng ví dụ đó; các câu mẫu dưới đây chỉ dùng dữ kiện có trong dự án.

### H-01. Hành vi · Kể về lần em tự học một công nghệ mới

**Ý chính cần nói:**
- Bối cảnh: chưa biết Go, chọn học bằng cách port một hệ thống thật có hợp đồng đóng băng.
- Hành động: viết spec và quyết định trước khi code, spike sớm phần rủi ro nhất, đọc mã nguồn thư viện chuẩn khi tài liệu không đủ.
- Kết quả: 80 route có code Go với 0 diff trên các bộ replay; hiểu sâu những chỗ Go khác Node.

**Trả lời mẫu:**
"(S) Tháng 9 năm nay em bắt đầu học Go, trước đó em làm NestJS và PHP. (T) Em không muốn học kiểu làm todo app, nên đặt mục tiêu port backend flash-sale của chính em từ NestJS sang Go, 142 endpoint, frontend không sửa. Hợp đồng cố định cho em một thước đo khách quan: em hiểu Go đúng hay chưa thì diff sẽ nói.

(A) Em làm ba việc. Một, viết spec và sổ quyết định trước khi code: chọn router, data layer, kiến trúc, mỗi quyết định có lý do và phương án loại bỏ. Hai, spike sớm phần rủi ro nhất: tuần đầu em thử tự viết Engine.IO để `socket.io-client` thật nối vào, vì nếu không khả thi thì phải đổi quyết định khi chi phí còn gần 0. Ba, khi gặp hành vi lạ thì đọc tận mã nguồn: ví dụ khi bộ đếm ghi log nền panic, em đọc tài liệu và mã của `sync.WaitGroup`, hiểu luật 'Add với delta dương khi bộ đếm bằng 0 phải xảy ra trước Wait', rồi tự viết bộ đếm khác. Hay khi thời gian JSON lệch, em biết `encoding/json` dùng RFC3339Nano và cắt số 0 cuối.

(R) Sau khoảng ba tháng, 80/142 route có code Go, các bộ replay của SP3 đều 0 diff trên tổng hơn chín nghìn cặp, 26 route đang chạy go trên dev. Quan trọng hơn, em hiểu Go ở mức cơ chế: goroutine, context, memory model, chứ không chỉ cú pháp. Bài học: học công nghệ mới nhanh nhất khi có một bài toán thật với tiêu chí đúng sai rõ ràng."

**Hỏi sâu 1:** Em học từ nguồn nào?
**Trả lời:** "Tài liệu chính thống là chính: go.dev (Effective Go, memory model, blog), pkg.go.dev, mã nguồn thư viện chuẩn, tài liệu pgx và chi. Khi phải khớp Node thì đọc mã nguồn Node, Express, Prisma. Em hạn chế học qua bài blog thứ cấp vì hay lỗi thời."

**Hỏi sâu 2:** Điều gì ở Go khó nhất với người từ Node?
**Trả lời:** "Bỏ thói quen async/await: trong Go hàm nào cũng có thể block, concurrency là việc của người gọi chứ không phải của hàm. Và xử lý lỗi tường minh, không có exception bay qua nhiều tầng."

**Bẫy:** Kể quá trình học chung chung, không có ví dụ một lần vấp cụ thể.
**Ôn thêm:** [So sánh Go, Node, PHP](03-so-sanh-go-node-php.md).

### H-02. Hành vi · Một quyết định kỹ thuật của em bị chất vấn

**Ý chính cần nói:**
- Quyết định "port nguyên bug của Nest" nghe phản trực giác, dễ bị hỏi "biết lỗi sao không sửa".
- Bảo vệ bằng lý lẽ phương pháp luận và cơ chế giảm rủi ro (sổ NB, test khoá, thứ tự ưu tiên sửa).
- Thừa nhận giới hạn: với lỗi bảo mật thật trên production, có thể cần ngoại lệ.

**Trả lời mẫu:**
"(S) Trong lúc migrate, em tìm ra nhiều lỗi của hệ cũ, trong đó có lỗi bảo mật: USER có quyền `payment:read` nên đọc được giao dịch của người khác. (T) Em phải quyết định sửa ngay trong lúc port hay giữ nguyên. Đây là dự án cá nhân nên không có sếp phản đối, nhưng quyết định này bị chất vấn trong các vòng review spec, và cũng là câu em đoán người phỏng vấn sẽ hỏi.

(A) Em chọn giữ nguyên, và chuẩn bị lý lẽ rõ ràng: nếu vừa port vừa sửa, khi diff đỏ em không phân biệt được 'port sai' với 'sửa đúng', oracle mất giá trị. Với lỗi quyền cụ thể này, dữ liệu `perms:<role>` dùng chung hai backend, sửa một phía thì hai bên trả quyền khác nhau. Để giữ nguyên mà không quên, em lập sổ [nest-bugs.md](../nest-bugs.md): mỗi lỗi có hậu quả, bằng chứng, test Go khoá nó, đề xuất sửa, và thứ tự ưu tiên sửa sau cutover, lỗi quyền này đứng đầu. Em cũng đặt ngoại lệ: lỗi làm treo event loop (NB-058) thì không port, đăng ký thành sai khác có chủ đích.

(R) Quy tắc này giữ cho các bộ replay có ý nghĩa: 0 diff thật sự nghĩa là tương đương. Sổ hiện có 106 dòng, không lỗi nào bị quên. Điều em học được là một quyết định phản trực giác cần đi kèm cơ chế giảm rủi ro cụ thể, không chỉ lời giải thích. Và em vẫn nói rõ: nếu là production có dữ liệu thật, em sẽ đề xuất chặn tạm route đó ở ingress ngay, vì rủi ro rò dữ liệu lớn hơn rủi ro lệch hợp đồng."

**Hỏi sâu 1:** Nếu sếp bắt sửa ngay thì sao?
**Trả lời:** "Em trình bày rủi ro hai phía bằng dữ kiện, đề xuất phương án trung gian (chặn ở ingress hoặc sửa ở cả hai backend cùng lúc với test xuyên backend), rồi làm theo quyết định cuối. Quyết định là của người chịu trách nhiệm; việc của em là đảm bảo họ quyết định với đủ thông tin."

**Bẫy:** Kể như mình luôn đúng. Phải có phần thừa nhận khi nào quyết định đó không còn đúng.
**Ôn thêm:** D-06 ở trên.

### H-03. Hành vi · Kể về một sự cố và cách em xử lý

**Ý chính cần nói:**
- Readiness 503 ngày 16/11 (dùng D-17), nhấn mạnh quy trình: không đoán, chỉ đọc trước, thay đổi tối thiểu có giới hạn thời gian, ghi lại, chống tái diễn.

**Trả lời mẫu:**
"(S) Ngày 16/11, môi trường dev của em báo readiness 503 trên cả Nest, Go và proxy, ngay sau khi em vừa cắt một số route sang Go. (T) Em cần tìm nguyên nhân mà không làm tình hình tệ hơn, và quyết định có rollback route không.

(A) Em không rollback ngay vì Nest cũng 503, tức lỗi không nằm ở phần Go. Em chẩn đoán theo kiểu chỉ đọc: đọc log Nest thấy ES down, rồi kiểm độc lập từng dependency bằng cấu hình của Go: Postgres trong transaction READ ONLY, Redis PING, `ss` xem kết nối RabbitMQ, management API. ES từ chối kết nối; `docker inspect` cho thấy container ES đã dừng từ 08/10 với exit 143, restart policy `no`. Em ghi rõ cái chưa biết: không xác định được ai gửi tín hiệu dừng. Rồi em đề xuất một thay đổi tối thiểu, chỉ chạy khi được cho phép: `docker start` đúng một lần, có giới hạn kiểm 120 giây, chờ cluster `green` mới kiểm ứng dụng, không xoá volume, không reindex.

(R) Phục hồi trong 18,5 giây, mọi readiness 200, không restart ứng dụng. Sau đó em đổi restart policy sang `unless-stopped`, thêm regression test cho readiness ES, và viết tài liệu chẩn đoán kèm quy trình nếu tái diễn. Bài học: kiểm từng giả thuyết bằng bằng chứng độc lập trước khi hành động, và tách rõ 'đã biết' với 'chưa biết' trong báo cáo."

**Hỏi sâu 1:** Nếu đây là production thì em làm khác gì?
**Trả lời:** "Thứ tự giống, nhưng thêm: báo trạng thái cho người liên quan ngay từ đầu, có một người chỉ huy, ghi timeline trong lúc xử lý, và sau đó có postmortem không đổ lỗi. Và em sẽ đặt câu hỏi thiết kế: một dependency có fallback chết không nên kéo readiness của mọi pod."

**Bẫy:** Phóng đại thành sự cố production.
**Ôn thêm:** D-17 ở trên.

### H-04. Hành vi · Khi thiếu thời gian, em ưu tiên thế nào?

**Ý chính cần nói:**
- Ví dụ 1: quy trình mỗi lát quá chậm ⇒ quy trình nhanh, nhưng giữ đầy đủ cho phần rủi ro cao.
- Ví dụ 2: chọn phương án B nhỏ (đếm corpus) thay vì A lớn (golden JSON từng module) để gỡ chặn cutover.
- Nguyên tắc: phân loại theo rủi ro, không cắt kiểm chứng ở chỗ có tiền và quyền.

**Trả lời mẫu:**
"(S) Giữa tháng 12, sau khi xong 3a và 3b, em thấy quy trình mỗi lát quá nặng: khảo sát, addendum, plan dài, chạy lại toàn bộ cổng. Còn 5 lát, khoảng 50 route. (T) Phải nhanh hơn mà không đánh đổi độ đúng ở chỗ quan trọng.

(A) Em phân loại theo rủi ro. Với phần thường, em đổi sang quy trình nhanh ghi ở [spec quy trình nhanh](../superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md): một module sheet một trang thay cho khảo sát và plan, corpus DTO sinh bằng script, một PR code một PR cắt, không chạy lại toàn bộ cổng khi binary Go không đổi. Với phần đụng ownership, idempotency, outbox, tiền, và SP4, SP5, em giữ quy trình đầy đủ. Một ví dụ nhỏ hơn: trước khi cắt, một golden test đòi mỗi rule go phải có golden JSON. Có hai cách: A là viết golden JSON cho từng module, tốn công; B là cho test đếm các corpus replaydiff đã có. Em chọn B vì corpus replay đã là bằng chứng mạnh hơn golden đơn lẻ, và nó gỡ chặn ngay.

(R) Năm lát 3c–3g xong code trong vài ngày, đều 0 diff, CI xanh. Em cũng tự nhận một điểm: tài liệu quy trình nhanh nói lát rủi ro cao giữ khảo sát và plan, nhưng thực tế 3d–3g dùng module sheet; em ghi đó là chỗ cần xem lại thay vì coi như không có. Bài học: tăng tốc bằng cách bỏ nghi thức, không bỏ kiểm chứng."

**Hỏi sâu 1:** Làm sao biết đâu là nghi thức, đâu là kiểm chứng?
**Trả lời:** "Hỏi: nếu bỏ bước này, lỗi loại nào sẽ lọt qua mà không có bước khác bắt? Viết plan dài cho một route đọc đơn giản không bắt thêm lỗi nào mà replay không bắt; còn bỏ replay ở route trừ tiền thì lọt lỗi dữ liệu. Thứ chặn được lỗi là kiểm chứng."

**Bẫy:** Nói "em làm thêm giờ". Người phỏng vấn muốn nghe cách ưu tiên, không phải sức chịu đựng.
**Ôn thêm:** [Đối chiếu JD](01-doi-chieu-jd.md) mục 10.

### H-05. Hành vi · Em nhận phản hồi code review thế nào?

**Ý chính cần nói:**
- Ví dụ R-10: review chỉ ra tiền đề sai trong spec (tưởng Nest ánh xạ P2002 → 409 toàn cục); sửa spec, ghi rõ "SỬA LẠI", không xoá dấu vết.
- Ví dụ P-08: drift gate có thể "xanh im lặng" khi không chạy được ⇒ sửa thành cảnh báo to.
- Ví dụ CI recipe chạy khác nhau dưới bash và dash.
- Thái độ: cảm ơn, kiểm chứng phản hồi bằng bằng chứng, sửa cả gốc chứ không chỉ triệu chứng.

**Trả lời mẫu:**
"(S) Dự án có các vòng review cho spec và code, đánh mã như R-10, R-42, P-08. (T) Em muốn kể hai phản hồi làm em đổi cách làm.

(A) Một là R-10, review cuối SP0. Spec ban đầu của em trình bày lỗi Prisma P2002 thành 409, P2025 thành 404 như hành vi toàn cục của Nest. Review chỉ ra tiền đề đó sai: filter toàn cục của Nest không có ánh xạ Prisma nào, mã lỗi được bắt từng service, thứ không ai bắt thành 500. Em không cãi mà đi kiểm lại trên code Nest, thấy review đúng, sửa bảng trong spec và để lại một đoạn 'SỬA LẠI' nói rõ bản cũ sai ở đâu, để không ai port lại bảng cũ. Từ đó em đặt luật: mọi status 4xx và chuỗi `msg` phải đến từ bản chụp golden.

Hai là P-08 về job schema drift trong CI. Job đó checkout repo Nest, nếu không checkout được thì kết thúc xanh im lặng: một run xanh không phân biệt được 'đã so và không trôi' với 'chưa hề so'. Em sửa để nó phát warning và ghi vào job summary rằng drift chưa được kiểm. Tương tự, có lần phát hiện lệnh kiểm gofmt chép trong CI xanh đỏ đúng dưới bash, nhưng chính lệnh đó trong Makefile chạy dưới dash luôn xanh; em đổi CI gọi thẳng `make lint` để local và CI chạy cùng một recipe.

(R) Các comment trong [ci.yml](../../.github/workflows/ci.yml) và spec vẫn ghi lại lý do từng thay đổi. Bài học: phản hồi tốt nhất là phản hồi chỉ ra chỗ mình tự tin sai; và một cổng kiểm im lặng khi không chạy được là kiểu hỏng tệ nhất."

**Hỏi sâu 1:** Nếu em không đồng ý với reviewer thì sao?
**Trả lời:** "Em đưa bằng chứng: test, mã nguồn, số đo. Nếu vẫn bất đồng và vấn đề không phải đúng sai mà là sở thích, em theo quy ước của team. Nếu là đúng sai, em đề xuất một thí nghiệm nhỏ để dữ liệu quyết định."

**Bẫy:** Nói "em luôn tiếp thu" chung chung, không có ví dụ cụ thể mình đã sai.
**Ôn thêm:** [Linux, Docker, Git](08-linux-docker-git.md) (quy trình).

### H-06. Hành vi · Yêu cầu mơ hồ thì em làm gì?

**Ý chính cần nói:**
- "Khớp 1:1" là yêu cầu mơ hồ: khớp tới đâu?
- Biến mơ hồ thành tiêu chí đo được: golden capture, differ có cấu trúc + lá tuyệt đối, ngưỡng cắt cụ thể.
- Khi không biết, chạy probe trên hệ thật thay vì đoán (P1 thứ tự guard).

**Trả lời mẫu:**
"(S) Yêu cầu gốc của dự án là 'Go thay thế 1:1, frontend không sửa'. Nghe rõ, nhưng thực tế rất mơ hồ: thứ tự key JSON có phải khớp không? Header nào phải khớp? Lỗi 500 có phải cùng message không? (T) Em cần biến nó thành tiêu chí đo được trước khi code.

(A) Em làm ba việc. Định nghĩa 'khớp' bằng văn bản: quyết định D12 so có cấu trúc, lá tuyệt đối; thứ tự key không cần khớp vì vô hại với người tiêu thụ, nhưng `"100.0000"` khác `"100"`, `null` khác thiếu key; header bảo mật khớp qua contract test, header volatile bỏ qua và mỗi mục bỏ qua phải có lý do. Lấy dữ liệu thay vì đoán: chụp golden response từ Nest chạy thật. Với câu hỏi không chụp được, chạy probe: ví dụ thứ tự năm global guard của Nest không ghi ở đâu, em viết probe P1 bắn request vi phạm nhiều guard cùng lúc (không token, sai CSRF, vượt rate limit) để xem nó trả 401, 403 hay 429 trước, ghi kết quả thành ADR-001. Và đặt ngưỡng định lượng cho 'đủ tốt để cắt': ít nhất 200 match, 0 diff, 150 match 2xx.

(R) Mọi lát sau đó có cùng một định nghĩa 'xong', và tranh luận 'đã khớp chưa' được thay bằng một report. Bài học: với yêu cầu mơ hồ, đừng hỏi người khác 'ý anh là gì' chung chung; đề xuất một định nghĩa cụ thể, đo được, rồi xin xác nhận."

**Hỏi sâu 1:** Nếu người giao việc cũng không biết thì sao?
**Trả lời:** "Thì em đề xuất phiên bản nhỏ nhất có thể kiểm chứng, làm nhanh, cho họ xem kết quả thật để phản hồi. Đó cũng là tinh thần spike sớm."

**Bẫy:** Trả lời "em sẽ hỏi lại" mà không có cách làm rõ chủ động.
**Ôn thêm:** [ADR-001](../adr/001-thu-tu-middleware-chain.md).

### H-07. Hành vi · Vì sao em muốn làm EDR và an ninh mạng?

**Ý chính cần nói:**
- Động lực thật, gắn với những gì đã làm: phần thích nhất trong dự án là auth, phân quyền, lỗ hổng.
- Hệ thống EDR là bài toán backend khó và đúng sở thích: nhiều kết nối, dữ liệu không được mất, độ đúng quan trọng.
- Muốn đi sâu kỹ thuật lâu dài; Go là ngôn ngữ chính của mảng này.
- Nếu có dự án EDR cá nhân thì nối vào, chỉ nói phần đã làm thật.

**Trả lời mẫu:**
"Có hai lý do. Thứ nhất, trong dự án migrate, phần em thấy hứng thú nhất lại là phần bảo mật: chặn alg confusion trong JWT, nhận ra refresh token dùng làm access token được nếu không kiểm `tokenType`, tìm ra lỗi USER đọc được giao dịch người khác, hay một input không giới hạn làm mở circuit breaker cho mọi người. Mỗi lần như vậy em thấy rõ một dòng code sai có thể thành lỗ hổng. Em muốn làm ở nơi mà điều đó là trọng tâm công việc chứ không phải phần phụ.

Thứ hai, về mặt backend, EDR server là bài toán em muốn được làm: hàng chục nghìn agent giữ kết nối, telemetry không được mất, phát hiện phải đúng và nhanh, cập nhật phải rollback được. Đó đúng là những thứ em đang tự học: concurrency trong Go, độ tin cậy dữ liệu, vận hành có kiểm chứng. Và em muốn phát triển theo hướng chuyên sâu kỹ thuật lâu dài, một sản phẩm EDR mới là nơi học nhanh nhất.

(Nếu anh/chị hỏi em đã làm gì cho mảng này: kể dự án EDR hay SIEM cá nhân nếu có, đúng phần đã làm; cộng kế hoạch spike mTLS + gRPC trong bản đối chiếu JD.)"

**Hỏi sâu 1:** Em biết gì về EDR?
**Trả lời:** "EDR gồm agent trên endpoint thu thập sự kiện như tạo tiến trình, kết nối mạng, ghi file, registry; server nhận telemetry, chuẩn hoá, làm giàu, chạy rule hành vi và so IoC, gom alert thành incident; analyst dùng giao diện để điều tra, săn mối đe doạ, và gửi lệnh phản ứng như cô lập máy hay kill tiến trình. Phía backend khó ở quy mô kết nối, thông lượng dữ liệu và độ trễ phát hiện."

**Bẫy:** Câu trả lời chung chung "vì an ninh mạng đang hot". Phải gắn với việc mình đã làm.
**Ôn thêm:** [Đối chiếu JD](01-doi-chieu-jd.md) mục 11.

### H-08. Hành vi · Điểm yếu của em là gì?

**Ý chính cần nói:**
- Một điểm yếu thật, liên quan công việc, có hành động cải thiện cụ thể.
- Gợi ý: kinh nghiệm Go còn ngắn và chưa có production; có xu hướng làm quy trình quá kỹ ở chỗ không cần.

**Trả lời mẫu:**
"Điểm yếu lớn nhất so với vị trí này là kinh nghiệm Go của em còn ngắn, vài tháng, và chưa có hệ thống Go nào chạy production với người dùng thật. Em bù bằng cách học qua một dự án có kiểm chứng chặt, và em biết rõ mình thiếu gì: TLS/mTLS, gRPC, Kafka, vận hành ở quy mô lớn. Em đã có kế hoạch spike cho từng phần.

Điểm yếu thứ hai là em có xu hướng làm quy trình quá kỹ. Ở các lát đầu của dự án, em viết khảo sát và plan rất dài cho cả những route đơn giản, làm tiến độ chậm. Em nhận ra và đổi sang quy trình nhẹ cho phần ít rủi ro, giữ quy trình đầy đủ cho phần đụng tiền và quyền. Giờ em tự hỏi trước mỗi bước: bỏ bước này thì lỗi nào lọt qua?"

**Hỏi sâu 1:** Em làm gì để không lặp lại?
**Trả lời:** "Em phân loại việc theo rủi ro ngay từ đầu, ghi rõ trong spec lát nào đi đường nhanh, lát nào đi đường đầy đủ, và xem lại sau mỗi lát xem quy trình có bắt được lỗi nào không."

**Bẫy:** Nói điểm yếu giả ("em quá cầu toàn") mà không có ví dụ và hành động.
**Ôn thêm:** [Đối chiếu JD](01-doi-chieu-jd.md) mục 13.

### H-09. Hành vi · Kể về một lỗi do chính em gây ra

**Ý chính cần nói:**
- Ví dụ thật: ghi `search_log` bằng goroutine fire-and-forget không có trần đồng thời, dùng chung pgxpool mặc định `max(4, NumCPU)` với FTS và mọi route go.
- Review cuối lát 1d.2 bắt được trước khi cắt route search; sửa bằng pool 30 khớp Nest, có test.
- Bài học: mặc định của thư viện là một quyết định, phải đọc.

**Trả lời mẫu:**
"(S) Ở lát 1d.2 em port `GET /search`: mỗi response 200 sinh một goroutine INSERT vào `search_log`, kiểu fire-and-forget, mỗi lần có hạn 5 giây. (T) Review cuối lát chỉ ra một vấn đề do chính em để lại, và nó phải được chốt trước khi cắt route sang Go.

(A) Goroutine ghi log không có trần đồng thời riêng, và nó dùng chung pool Postgres với FTS và mọi route mode go. Mà pool khi đó đang là mặc định của pgxpool, `max(4, NumCPU)` kết nối, rất nhỏ. Nếu Postgres chậm, mỗi lần ghi giữ một kết nối tới 5 giây, vài chục request search là chiếm hết pool, các route khác chờ kết nối. Em không mặc định 'cứ tăng lên' mà đối chiếu với Nest: Nest dùng `pg.Pool` max 30. Em đưa ra cho chủ dự án chọn, và chọn tăng pool như Nest: không đặt `pool_max_conns` trong chuỗi kết nối thì pool là 30, có đặt thì tôn trọng giá trị đó. Có test cho cả dạng URL lẫn key=value. Em cũng ghi rõ giới hạn còn lại: bộ ghi vẫn không có trần riêng, trần của nó là 30 kết nối của pool, và phía Postgres vẫn chỉ 20 kết nối thật qua PgBouncer.

(R) Rủi ro cạn pool được đóng trước khi route chạy trên Go, có ghi trong cutover-log (mục search, 'Trước khi cắt /search'). Bài học: giá trị mặc định của thư viện là một quyết định ai đó đã làm thay mình; với tài nguyên dùng chung như pool, phải đọc và chọn có chủ đích. Và mỗi goroutine nền nên có trần thời gian lẫn trần số lượng."

**Hỏi sâu 1:** Nếu làm đúng hơn nữa thì sao?
**Trả lời:** "Đặt một semaphore hoặc channel có buffer giới hạn số lần ghi đồng thời, quá thì bỏ và tăng metric, vì log tìm kiếm không quan trọng bằng request chính. Hoặc gom lô ghi định kỳ."

**Bẫy:** Chọn "lỗi" không phải lỗi thật hoặc đổ cho hoàn cảnh.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục quản lý kết nối, [Kiến thức Go](02-kien-thuc-go.md).

### H-10. Hành vi · Em muốn phát triển thế nào trong 3 đến 5 năm?

**Ý chính cần nói:**
- Hướng chuyên sâu kỹ thuật (individual contributor), không hướng quản lý.
- Mục tiêu cụ thể: thành người hiểu sâu backend hệ thống phân tán bằng Go trong mảng an ninh, chịu trách nhiệm được một thành phần lõi.
- Gắn với vị trí: EDR server là nơi đúng để học điều đó.

**Trả lời mẫu:**
"Em muốn đi theo hướng chuyên sâu kỹ thuật. Một đến hai năm đầu, em muốn thành thạo Go ở mức production: viết, đo, tối ưu được service chịu tải thật, hiểu runtime khi cần đọc profile, và nắm chắc các thành phần lõi của EDR server như kênh agent, pipeline telemetry, lưu trữ. Ba đến năm năm, em muốn là người chịu trách nhiệm kỹ thuật cho một thành phần lõi, ví dụ kênh kết nối agent hay pipeline dữ liệu: thiết kế, vận hành, và hướng dẫn người mới. Em thích dạng công việc như trong dự án hiện tại: viết thiết kế, đo, kiểm chứng, rồi mới cắt."

**Hỏi sâu 1:** Không muốn làm quản lý à?
**Trả lời:** "Hiện tại không. Em thấy mình tạo giá trị nhiều nhất khi đi sâu kỹ thuật, và vai trò dẫn dắt kỹ thuật vẫn có phần hướng dẫn người khác mà không phải quản lý con người."

**Bẫy:** Trả lời quá mơ hồ hoặc nói muốn sớm rời đi làm việc khác.
**Ôn thêm:** không có.

### H-11. Hành vi · Dự án làm một mình, vậy em làm việc nhóm thế nào?

**Ý chính cần nói:**
- Thừa nhận: dự án cá nhân, không có đồng nghiệp review chéo.
- Những thói quen sẵn sàng cho làm nhóm: viết spec/ADR để người khác đọc được, PR nhỏ, CI chặn, runbook cho người vận hành, tách rõ việc của mình và việc cần người khác quyết.
- Cách xử lý bất đồng: dữ kiện, thí nghiệm nhỏ, tôn trọng quyết định cuối.

**Trả lời mẫu:**
"Dự án flash-sale-golang là dự án cá nhân, nên em không có đồng nghiệp review chéo, đó là điểm em tự nhận. Nhưng em làm nó như thể có team. Mọi quyết định lớn có spec và ADR, có lý do và phương án loại bỏ, để một người mới đọc là hiểu vì sao. Việc vận hành tách khỏi việc code: ví dụ em viết runbook cắt route từng bước, có điều kiện tiên quyết và lệnh kiểm, nhưng việc cắt trên dev là của người vận hành, không phải của người viết code. Những thay đổi đụng hạ tầng chung như bật lại container ES, ghi thật vào MinIO dev, đều chờ người có quyền đồng ý. CI có cổng rõ ràng để người khác không phải tin lời em.

Khi bất đồng, em đi theo thứ tự: làm rõ mình đang bất đồng về dữ kiện hay về giá trị; nếu dữ kiện thì đưa bằng chứng hoặc đề xuất một thí nghiệm nhỏ; nếu là giá trị hay sở thích thì theo quy ước của team và người có trách nhiệm quyết định. Ở công việc mới, em mong được review nhiều, vì đó là thứ em thiếu nhất."

**Hỏi sâu 1:** Em giao tiếp tiến độ thế nào?
**Trả lời:** "Ngắn, theo kết quả đo được: lát nào xong, bao nhiêu cặp replay, CI ra sao, đang chờ ai quyết định gì. Tách rõ 'có code' với 'đã cắt', như 80 và 26 route."

**Bẫy:** Bịa một câu chuyện làm việc nhóm không có thật.
**Ôn thêm:** không có.

### H-12. Hành vi · Em có câu hỏi gì cho bên anh/chị không?

**Ý chính cần nói:**
- Luôn có câu hỏi. Chọn 3–5 câu theo người phỏng vấn (kỹ thuật, quản lý, HR).
- Câu hỏi cho thấy mình đã đọc JD và nghĩ về bài toán, không hỏi thứ tra được trên website.

**Câu hỏi về kiến trúc và kỹ thuật (hỏi người phỏng vấn kỹ thuật):**
1. Sản phẩm EDR mới đang ở giai đoạn nào: thiết kế, đã có bản chạy thử, hay đã có khách hàng? Phần backend nào đã có, phần nào sẽ xây?
2. Quy mô mục tiêu là bao nhiêu agent trên một hệ thống, và một instance server dự kiến giữ bao nhiêu kết nối? Có triển khai on-premise tại khách hàng không, hay chỉ cloud?
3. Kênh agent–server dùng giao thức gì: gRPC trên mTLS hay giao thức riêng? Enrollment và xoay cert của agent đang làm thế nào?
4. Pipeline telemetry dùng Kafka hay công nghệ khác? Lưu trữ cho threat hunting là Elasticsearch, OpenSearch hay ClickHouse, và tiêu chí chọn là gì?
5. Detection engine chạy trong pipeline Go hay là thành phần riêng? Rule viết bằng định dạng nào (ví dụ Sigma hay định dạng nội bộ)?
6. Cập nhật agent và rule khi máy offline, rollback version, hiện được thiết kế ra sao?
7. Team đo hiệu năng và load test thế nào? Có môi trường giả lập nhiều agent không?

**Câu hỏi về team và cách làm (hỏi trưởng nhóm/quản lý):**
8. Team backend có bao nhiêu người, chia theo thành phần hay theo tính năng? Ai sẽ là người em làm việc gần nhất?
9. Quy trình code review và viết tài liệu thiết kế của team như thế nào?
10. Có on-call không, và sự cố được xử lý, postmortem ra sao?
11. Với người mới dùng Go như em, ba tháng đầu thế nào là thành công? Có lộ trình onboarding không?
12. Thách thức kỹ thuật lớn nhất team đang gặp trong năm tới là gì?

**Câu hỏi hợp với HR:**
13. Quy trình phỏng vấn còn những vòng nào, và khi nào em có phản hồi?
14. Công ty hỗ trợ học tập như thế nào (khoá học, chứng chỉ bảo mật, thời gian nghiên cứu)?

**Bẫy:** Nói "em không có câu hỏi", hoặc hỏi lương và nghỉ phép ngay ở vòng kỹ thuật.
**Ôn thêm:** [Đối chiếu JD](01-doi-chieu-jd.md).
