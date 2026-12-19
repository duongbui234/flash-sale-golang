# Bộ ôn phỏng vấn Backend Engineer (Go) – EDR Server, VSEC

Bộ tài liệu này giúp chuẩn bị cho vị trí "Backend Engineer – EDR Server" của VSEC (JD: https://vsec.com.vn/backend-software-engineer-edr-server/36835/, đăng 02/12/2026) dựa trên chính dự án flash-sale-golang: bản viết lại bằng Go của backend NestJS flash-sale, làm theo kiểu strangler có kiểm chứng.

Người đọc mục tiêu: backend dev đã làm NestJS và PHP, mới tiếp xúc Go từ dự án này. Mục tiêu của bộ tài liệu:

1. Biết chính xác dự án **đã có gì, chưa có gì** so với JD, để không nói quá và không bỏ sót điểm mạnh.
2. Nắm kiến thức nền **từ gốc** (vì sao, chứ không chỉ cái gì) cho mọi công nghệ JD nêu: Go, concurrency, mạng, TLS/mTLS, PostgreSQL, message queue, search, API, auth, OWASP, Linux, Docker, Git.
3. Luyện trả lời theo **ba mức Junior, Middle, Senior**, và luyện **câu hỏi đào sâu** (người phỏng vấn hỏi tiếp sau câu trả lời đầu).
4. Kể được dự án và trả lời câu hỏi hành vi bằng dữ kiện thật, không bịa.

## Cách dùng

Làm theo thứ tự này, đừng nhảy thẳng vào câu hỏi:

1. **Đọc đối chiếu trước**: [01-doi-chieu-jd.md](01-doi-chieu-jd.md). Biết mình đứng ở đâu so với từng dòng JD, thuộc phần "Điểm mạnh nên chủ động kể" và "Điểm yếu nên tự nhận trước".
2. **Học kiến thức theo thứ tự** 02 → 08. Thứ tự có chủ đích: Go và so sánh với Node/PHP trước (vì đó là nền để hiểu concurrency), rồi concurrency + mạng + TLS, rồi PostgreSQL, MQ + search, API + auth, cuối cùng vận hành. Mỗi file có "Câu hỏi nhanh tự kiểm" cuối mục; làm hết trước khi sang file sau.
3. **Luyện câu hỏi Junior → Middle → Senior** (10 → 11 → 12). Đọc câu hỏi, che phần trả lời, tự nói thành tiếng 1–2 phút, rồi mới so với "Ý chính cần nói" và "Trả lời mẫu". Sau đó đọc phần "Hỏi sâu" và trả lời tiếp như đang bị hỏi thật.
4. **Luyện tình huống** ở file cũ [../50-cau-phong-van-backend-vsec.md](../50-cau-phong-van-backend-vsec.md): 50 tình huống dạng scenario, nặng Middle–Senior. File này được giữ nguyên và bổ sung cho bộ mới: bộ mới dạy kiến thức và câu hỏi theo cấp độ, file cũ luyện ra quyết định trong tình huống cụ thể. Chỉ nên làm sau khi đã nắm kiến thức.
5. **Câu hỏi dự án và hành vi**: [13-cau-hoi-du-an-va-hanh-vi.md](13-cau-hoi-du-an-va-hanh-vi.md). Luyện kể dự án trong 2 phút, 5 phút, và trả lời câu hỏi STAR. Chuẩn bị sẵn câu hỏi ngược lại cho nhà tuyển dụng.

## Danh sách file

| File | Nội dung | Số câu |
|---|---|---|
| [README.md](README.md) | Mục lục, cách học, lộ trình ôn, thang tự chấm | |
| [01-doi-chieu-jd.md](01-doi-chieu-jd.md) | Bảng đối chiếu từng yêu cầu và nhiệm vụ JD với bằng chứng trong repo, khoảng trống, cách nói, kế hoạch lấp khoảng trống 1–2 tuần, điểm mạnh và điểm yếu | |
| [02-kien-thuc-go.md](02-kien-thuc-go.md) | Lõi ngôn ngữ Go, runtime, scheduler GMP, channel, sync, context, memory model, GC, công cụ, net/http | |
| [03-so-sanh-go-node-php.md](03-so-sanh-go-node-php.md) | Node.js (V8, libuv, event loop), PHP (FPM share-nothing, OPcache, JIT, long-running), Go (goroutine, netpoller); bảng so sánh, vì sao migrate | |
| [04-concurrency-network-tls.md](04-concurrency-network-tls.md) | TCP/IP, mô hình I/O và epoll, HTTP/1.1–2–3, net/http server/client, backpressure, TLS 1.3, X.509/PKI, mTLS trong Go, bài toán agent–server của EDR | |
| [05-postgresql.md](05-postgresql.md) | Thiết kế schema, index (B-tree, partial, GIN, BRIN...), planner và EXPLAIN, FTS, MVCC/VACUUM, transaction và lock, partitioning, PgBouncer/pgx, phân tích schema dự án | |
| [06-mq-search.md](06-mq-search.md) | RabbitMQ, Kafka, so sánh và cách trả lời "JD cần Kafka", delivery semantics, outbox/inbox/saga, Elasticsearch/OpenSearch, ClickHouse, pipeline EDR | |
| [07-api-auth-owasp.md](07-api-auth-owasp.md) | Thiết kế REST, gRPC/protobuf, authentication, authorization, OWASP Top 10:2025 và API Security Top 10 | |
| [08-linux-docker-git.md](08-linux-docker-git.md) | Linux cho backend, Docker và Kubernetes cho dịch vụ Go, Git và quy trình phát triển | |
| [10-cau-hoi-junior.md](10-cau-hoi-junior.md) | Câu hỏi mức Junior (mã J-xx), có trả lời mẫu và hỏi sâu | 50 |
| [11-cau-hoi-middle.md](11-cau-hoi-middle.md) | Câu hỏi mức Middle (mã M-xx) | 50 |
| [12-cau-hoi-senior.md](12-cau-hoi-senior.md) | Câu hỏi mức Senior (mã S-xx), thường có 3 lượt hỏi sâu | 42 |
| [13-cau-hoi-du-an-va-hanh-vi.md](13-cau-hoi-du-an-va-hanh-vi.md) | Câu hỏi về dự án (D-xx) và câu hỏi hành vi (H-xx), câu hỏi ngược cho nhà tuyển dụng | 22 D + 12 H |
| [../50-cau-phong-van-backend-vsec.md](../50-cau-phong-van-backend-vsec.md) | File cũ: 50 tình huống Middle–Senior dạng scenario | 50 |

Định dạng mỗi câu hỏi trong file 10–13: "Ý chính cần nói" → "Trả lời mẫu" (ngôi "em") → "Hỏi sâu 1, 2, (3)" kèm trả lời → "Bẫy" → "Ôn thêm".

## Lộ trình ôn 12 ngày (co giãn 10–14 ngày)

Mỗi ngày khoảng 3–4 giờ. Ngày nào thiếu thời gian thì cắt phần đọc thêm, không cắt phần tự nói thành tiếng.

| Ngày | Việc chính | Đầu ra cuối ngày |
|---|---|---|
| 1 | Đọc 01-doi-chieu-jd.md. Đọc spec tổng [../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md) mục 0–3, 6 | Tự kể dự án 2 phút không nhìn tài liệu; liệt kê thuộc lòng 7 điểm mạnh, 7 điểm yếu |
| 2 | 02-kien-thuc-go.md nửa đầu (lõi ngôn ngữ, goroutine, scheduler) | Vẽ lại GMP trên giấy; giải thích slice header, interface nil |
| 3 | 02 nửa sau (channel, sync, context, memory model, GC, công cụ) + 03-so-sanh-go-node-php.md | Giải thích được vì sao Node một luồng mà vẫn nhanh, PHP-FPM xử lý đồng thời thế nào, goroutine khác cả hai ở đâu |
| 4 | 04 phần TCP, I/O, HTTP, net/http | Kể được timeout của `http.Server` trong dự án và vì sao |
| 5 | 04 phần TLS 1.3, PKI, mTLS, agent–server | Vẽ được TLS 1.3 handshake và luồng enrollment agent; viết được `tls.Config` mTLS từ trí nhớ |
| 6 | 05-postgresql.md mục schema, index, EXPLAIN | Đọc được một EXPLAIN ANALYZE; giải thích index `idx_pv_listing` |
| 7 | 05 mục MVCC, transaction, lock, partition, PgBouncer, phân tích schema dự án | Trả lời được 3 lỗi rò transaction của Nest và cách Go chặn |
| 8 | 06-mq-search.md | Trả lời được "JD cần Kafka, em dùng RabbitMQ" trong 1 phút; giải thích outbox/inbox |
| 9 | 07-api-auth-owasp.md + 08-linux-docker-git.md | Map được OWASP Top 10 vào code dự án; viết được Dockerfile multi-stage từ trí nhớ |
| 10 | 10-cau-hoi-junior.md + 11-cau-hoi-middle.md (tự nói, chấm điểm) | Danh sách câu dưới 2 điểm để ôn lại |
| 11 | 12-cau-hoi-senior.md + một nửa file 50 tình huống | Danh sách câu dưới 2 điểm |
| 12 | 13-cau-hoi-du-an-va-hanh-vi.md + nửa còn lại file 50 tình huống; ôn lại các câu dưới 2 điểm | Phỏng vấn thử 45 phút (nhờ người hỏi hoặc tự ghi âm) |
| 13–14 (nếu có) | Làm một spike nhỏ trong mục "lấp khoảng trống" của file 01 (ưu tiên: thêm `-race` vào CI cục bộ, hoặc toy mTLS + gRPC) | Có một thứ thật để kể thêm, nói rõ là làm sau khi chuẩn bị phỏng vấn |

## Thang tự chấm khi luyện hỏi sâu

Chấm mỗi câu theo lượt trả lời đầu và từng lượt hỏi sâu, rồi lấy điểm thấp nhất (người phỏng vấn nhớ chỗ bạn hụt, không nhớ chỗ bạn trơn tru).

| Điểm | Mức | Dấu hiệu |
|---|---|---|
| 0 | Không trả lời được | Im lặng, hoặc đoán mò rồi bị bắt bài |
| 1 | Biết định nghĩa | Nói đúng "cái gì" nhưng không nói được "vì sao" hay "khi nào không dùng"; gặp hỏi sâu là đứng |
| 2 | Hiểu cơ chế | Giải thích được cơ chế và đánh đổi, trả lời được hỏi sâu 1 |
| 3 | Có bằng chứng | Như mức 2, thêm ví dụ thật (file, số liệu, sự cố trong dự án) hoặc ví dụ code; trả lời được hỏi sâu 2 |
| 4 | Mức Senior | Như mức 3, thêm: chủ động nêu giới hạn và rủi ro, so sánh phương án, nói được sẽ đo gì để quyết định, và tự nhận phần mình chưa làm mà không bị hỏi |

Mục tiêu trước ngày phỏng vấn: mọi câu Junior ≥ 3, mọi câu Middle ≥ 2 (phần lớn ≥ 3), câu Senior về Go, concurrency, PostgreSQL, MQ ≥ 2; mọi câu D-xx ≥ 3 vì đó là dự án của chính mình.

Ba lỗi trừ điểm nặng nhất khi bị hỏi sâu:
- **Nói quá**: nhận đã làm thứ chưa làm (gRPC, mTLS, Kafka, benchmark). Một lần bị bắt là mất niềm tin cho cả buổi.
- **Nói số không có nguồn**: "Go nhanh gấp 10 lần". Dự án chưa benchmark, không được nói.
- **Trả lời lan man không vào trọng tâm**: nói ý chính trong 1–2 câu đầu, rồi mới mở rộng.

## Nguồn và phiên bản

- Kiến thức tổng hợp từ tài liệu chính thống (go.dev, nodejs.org, php.net, postgresql.org, RFC 8446, rabbitmq.com, kafka.apache.org, elastic.co, clickhouse.com, grpc.io, owasp.org, kubernetes.io...). Mỗi mục lớn trong file 02–08 có dòng "Nguồn:" ghi URL.
- Phiên bản tính tới **19/12/2026**: Go mới nhất 1.27.x (repo khai `go 1.25.0`); Node 26 LTS; PHP 8.6; PostgreSQL 19 (CI dự án chạy PostgreSQL 16.15); RabbitMQ 4.x; Kafka 4.x; Elasticsearch 9.x; OpenSearch 3.x; OWASP Top 10:2025. Dữ kiện phụ thuộc phiên bản đều ghi phiên bản; khi đi phỏng vấn nên kiểm lại nếu thời điểm đã cách xa ngày trên.
- Dữ kiện về dự án lấy từ repo flash-sale-golang (nhánh `master`, commit `2d49c5d`). Repo NestJS gốc không được mở trực tiếp khi soạn bộ này; dữ kiện về Nest lấy từ spec và tài liệu trong repo Go.
- Tiến độ dự án tại thời điểm soạn: 80/142 route có code Go, 26 route đang chạy mode `go` trên dev; SP4, SP5, SP6 chưa làm; chưa deploy production (spec ràng buộc R4), traffic dùng để kiểm chứng là traffic tự sinh.
- File cũ [../50-cau-phong-van-backend-vsec.md](../50-cau-phong-van-backend-vsec.md) được giữ nguyên, không sửa. Một số con số trong file đó có thể là con số tại thời điểm soạn file đó; khi lệch với bộ mới, tin con số trong bộ mới (đã kiểm lại trên repo ngày 19/12/2026).
