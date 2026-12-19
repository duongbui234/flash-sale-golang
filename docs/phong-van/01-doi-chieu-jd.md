# Đối chiếu JD VSEC với dự án flash-sale-golang

File này trả lời câu hỏi đầu tiên cần trả lời trước khi ôn bất cứ thứ gì: với từng yêu cầu trong JD "Backend Engineer – EDR Server" của VSEC, dự án flash-sale-golang đã có bằng chứng gì, còn thiếu gì, và khi bị hỏi thì nói thế nào cho thật mà vẫn có lợi.

- JD: https://vsec.com.vn/backend-software-engineer-edr-server/36835/ (đăng 02/12/2026, Hà Nội).
- Ngày đối chiếu: 19/12/2026, trên nhánh `master` của repo Go, commit `2d49c5d`.
- Hai repo liên quan:
  - `flash-sale` (repo gốc): backend NestJS + Prisma, 27 module, 38 controller, 142 endpoint, 44 model Prisma trên 6 schema PostgreSQL, khoảng 40k dòng code; frontend Next.js.
  - `flash-sale-golang` (repo này): bản viết lại backend bằng Go theo kiểu strangler, frontend giữ nguyên. Module `github.com/ddevtk/flash-sale-golang`, `go 1.25.0`.
- Lưu ý về nguồn: trong lượt đối chiếu này **không mở trực tiếp repo NestJS**. Mọi dữ kiện về phía Nest lấy từ spec và tài liệu trong repo Go (các tài liệu đó đã dẫn file:line của Nest). Mọi đường dẫn tới code Go bên dưới đã được kiểm bằng `ls`/`grep` trên repo.

Cách đọc cột "Mức độ":
- **Có**: có code chạy, có test, kể được chi tiết cơ chế.
- **Một phần**: có nền tảng hoặc có thứ gần tương đương, nhưng chưa đúng phạm vi JD đòi (ví dụ có RabbitMQ nhưng JD nói Kafka).
- **Chưa có**: không có trong code. Chỉ nói được ở mức kiến thức, phải nói thật là chưa làm.

## Mục lục

1. [Bảng tổng](#1-bảng-tổng)
2. [Go](#2-go)
3. [Concurrency](#3-concurrency)
4. [Lập trình mạng và TLS/mTLS](#4-lập-trình-mạng-và-tlsmtls)
5. [PostgreSQL: schema, index, query optimization](#5-postgresql-schema-index-query-optimization)
6. [Message queue](#6-message-queue)
7. [Elasticsearch, OpenSearch, ClickHouse](#7-elasticsearch-opensearch-clickhouse)
8. [REST API và gRPC](#8-rest-api-và-grpc)
9. [Authentication, Authorization, OWASP Top 10](#9-authentication-authorization-owasp-top-10)
10. [Linux, Docker/Kubernetes, Git và quy trình](#10-linux-dockerkubernetes-git-và-quy-trình)
11. [Nhiệm vụ đặc thù EDR trong JD](#11-nhiệm-vụ-đặc-thù-edr-trong-jd)
12. [Điểm mạnh nên chủ động kể](#12-điểm-mạnh-nên-chủ-động-kể)
13. [Điểm yếu nên tự nhận trước](#13-điểm-yếu-nên-tự-nhận-trước)
14. [Bản đồ ôn tập](#14-bản-đồ-ôn-tập)

---

## 1. Bảng tổng

### 1.1 Yêu cầu kỹ năng

| Yêu cầu | Mức độ | Bằng chứng trong repo | Khoảng trống | Cách nói khi phỏng vấn |
|---|---|---|---|---|
| Thành thạo Go | Có (đang học, có sản phẩm thật) | 80/142 route có code Go; [cmd/api/main.go](../../cmd/api/main.go) (boot, signal, `http.Server`), kiến trúc `handler → service → store` với wiring tường minh ở [cmd/api/wire.go](../../cmd/api/wire.go); generics nhẹ ở [httpx/decode.go](../../internal/platform/httpx/decode.go) (`DecodeStrict[T any]`) | Mới tiếp xúc Go từ khi bắt đầu dự án (spec đầu tiên ngày 12/09/2026); chưa làm Go ở môi trường production có user thật | "Em mới dùng Go vài tháng nhưng không học kiểu tutorial: em port một backend 142 endpoint với hợp đồng đóng băng, nên phải hiểu tới mức từng byte JSON và từng luật của `sync.WaitGroup`." |
| Concurrency | Có (mức ứng dụng web) | Shutdown 3 pha song song có timeout [lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 56–85; supervisor reconnect [mq/mq.go](../../internal/platform/mq/mq.go); bộ đếm `boDemViec` thay `WaitGroup` [search/search_log.go](../../internal/search/search_log.go); goroutine mirror có `WaitGroup` và timeout [proxy/proxy.go](../../internal/proxy/proxy.go); hot-reload bằng `atomic.Pointer` [proxy/routes.go](../../internal/proxy/routes.go) | CI không chạy `-race`; chưa có pipeline fan-out/worker pool chịu tải lớn; chưa có pprof | "Em có mấy ví dụ thật về goroutine, channel, mutex, atomic, context trong repo, kể được vì sao chọn cái này mà không chọn cái kia. Điểm em biết còn thiếu là CI chưa bật race detector." |
| Lập trình mạng | Một phần | Reverse proxy tự viết bằng `httputil.ReverseProxy` (`Rewrite`), mirror request, giới hạn body 1 MiB, timeout mirror 10 s [proxy/proxy.go](../../internal/proxy/proxy.go); `ReadHeaderTimeout` 10 s chống Slowloris [cmd/api/main.go](../../cmd/api/main.go); kết nối AMQP tự reconnect | Chưa viết server TCP thô, chưa quản lý hàng nghìn kết nối dài (realtime SP6 mới có spike ở [spike/](../../spike/)) | "Phần mạng em làm thật là tầng HTTP: proxy, timeout, đóng body, giới hạn tài nguyên. Kết nối dài kiểu agent thì em hiểu mô hình netpoller và backpressure nhưng chưa có code chạy tải." |
| TLS/mTLS | Chưa có | Không có `tls.Config` nào trong code Go (đã grep `internal/`, `cmd/`) | Toàn bộ: TLS server, mTLS, PKI, xoay cert | "Dự án em chưa dùng TLS ở tầng ứng dụng, TLS kết thúc ở hạ tầng. Em đã đọc kỹ TLS 1.3 và cách cấu hình mTLS trong Go, em có thể phác thảo luồng enrollment và xác thực agent ngay bây giờ." |
| PostgreSQL schema | Có | [db/schema.sql](../../db/schema.sql): 6 schema, enum Postgres, `numeric(19,4)` cho tiền, PK UUIDv7, CHECK nghiệp vụ, closure table cho cây danh mục, bảng `search_log` partition theo tháng, bảng read model `catalog.product_view` có cột `tsvector` generated | DDL do Prisma ở repo Nest sở hữu, Go chỉ query; `timestamp without time zone` là nợ kỹ thuật | "Schema là của dự án gốc, Prisma giữ DDL. Ở bản Go em đọc lại toàn bộ, chỉ ra được chỗ tốt và chỗ dở, ví dụ 84 cột `timestamp without time zone` và một index trùng." |
| PostgreSQL index | Có | B-tree composite khớp keyset `idx_pv_listing (status, deleted, created_at DESC, id DESC)`; partial `idx_pv_flash`, `outbox_pending_idx`; partial unique `ux_product_images_main`; GIN cho `tsvector`, `uuid[]`, `jsonb` | Các sửa đổi đề xuất (xoá index trùng, thêm index FK) chưa làm vì đang port nguyên hành vi | "Em giải thích được vì sao từng index có thứ tự cột như vậy, và em tìm ra được index thừa `file_objects_checksum_idx` trùng với unique `file_objects_checksum_key`." |
| Query optimization | Một phần | Đo EXPLAIN thật trong [khảo sát SP1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md): trang 1 0,07 ms, cursor giữa bảng 22,6 ms vì keyset rơi vào Filter, sort trang 2 tràn đĩa 25 MB; `QueryExecModeCacheDescribe` vì PgBouncer [pg/pool.go](../../internal/platform/pg/pool.go); quy tắc "predicate khuyết phải thật sự khuyết để dùng partial index" (spec §7.1) | Đã chẩn đoán nhưng chưa sửa (port nguyên, sửa sau cutover); chưa có quy trình theo dõi slow query thường trực | "Em có số đo thật trước và sau, biết nguyên nhân gốc là Prisma phát truy vấn không LIMIT, và biết cách sửa bằng keyset row-value. Việc sửa được xếp sau cutover có chủ đích." |
| Message queue (Kafka hoặc tương đương) | Một phần | Dự án dùng RabbitMQ. Phía Go: kết nối có tự reconnect [mq/mq.go](../../internal/platform/mq/mq.go); ghi outbox trong transaction [outbox/outbox.go](../../internal/platform/outbox/outbox.go); bảng inbox `platform.processed_events`; Idempotency-Key [idempotency/idempotency.go](../../internal/platform/idempotency/idempotency.go) | Publisher, consumer, topology RabbitMQ vẫn ở Nest (SP4); chưa dùng Kafka | "Dự án dùng RabbitMQ, chưa dùng Kafka. Phần em làm ở Go là nửa đầu của độ tin cậy: outbox trong transaction và idempotency. Em hiểu khác biệt queue và log, và biết vì sao telemetry EDR hợp với Kafka hơn." |
| Elasticsearch / OpenSearch / ClickHouse | Một phần | ES cho tìm kiếm sản phẩm qua alias `products` [search/es_search.go](../../internal/search/es_search.go), circuit breaker port từ opossum [breaker/breaker.go](../../internal/platform/breaker/breaker.go), fallback sang PostgreSQL FTS [search/store_dynamic.go](../../internal/search/store_dynamic.go), cache Redis [search/cache.go](../../internal/search/cache.go) | Chỉ có đường đọc; đánh index vẫn ở Nest; chưa có ILM, data stream, OpenSearch, ClickHouse | "Em làm đường đọc ES thật, có breaker và fallback. Với telemetry khối lượng lớn em sẽ cân nhắc ClickHouse cho phân tích và ES/OpenSearch cho tìm kiếm văn bản, em nói được lý do." |
| REST API | Có | 80 route Go khớp hợp đồng Nest tới từng byte; envelope `{success, data, msg}`; validation whitelist [jsquery](../../internal/platform/jsquery/), đọc thân JSON giống Node [jsbody](../../internal/platform/jsbody/); cursor pagination; Idempotency-Key; router chi v5 | Hợp đồng API là của Nest, em không tự thiết kế từ đầu; chưa có OpenAPI sinh từ Go | "Em không chỉ viết REST mà phải khớp một hợp đồng có sẵn tới mức status, msg tiếng Việt, định dạng tiền và thời gian. Em cũng thấy được chỗ hợp đồng cũ thiết kế dở." |
| gRPC | Chưa có | Không có `google.golang.org/grpc` trong `go.mod` | Toàn bộ: protobuf, streaming, interceptor, deadline | "Dự án chưa có gRPC vì frontend nói REST và Socket.IO. Em hiểu mô hình 4 kiểu RPC, deadline qua context, interceptor, và vì sao bidi stream hợp với kênh agent." |
| Authentication | Có | [authn/jwt.go](../../internal/platform/authn/jwt.go) (pin HMAC chống alg confusion, bắt `tokenType == "access"`); session allowlist Redis, refresh rotation bằng `GETDEL`; [authn/csrf.go](../../internal/platform/authn/csrf.go) so constant-time; bcrypt với dummy hash chống timing [iam/auth/service.go](../../internal/iam/auth/service.go) | Dùng chung `JWT_SECRET` HS256 với Nest (ràng buộc migration); chưa kiểm `aud`/`iss` | "Em giải thích được từng quyết định trong luồng đăng nhập, kể cả những chỗ còn dở như HS256 dùng chung secret và vì sao phải giữ như vậy trong lúc hai backend cùng sống." |
| Authorization | Có | RBAC 62 permission [authz/authz.go](../../internal/platform/authz/authz.go); guard Policies [guard/perm.go](../../internal/platform/guard/perm.go), Ownership [guard/chusohuu.go](../../internal/platform/guard/chusohuu.go), RecentAuth 15 phút [guard/ganday.go](../../internal/platform/guard/ganday.go) | NB-047 (USER có `payment:read`) còn mở, sửa sau cutover | "Em có RBAC theo permission, kiểm chủ sở hữu từ DB, và step-up cho thao tác nhạy cảm. Em cũng biết một lỗ hổng Broken Access Control trong hệ cũ và kế hoạch sửa nó." |
| OWASP Top 10 | Một phần | Header bảo mật [middleware/security.go](../../internal/platform/middleware/security.go); chống SQLi qua sort allowlist + `identQuote`; rate limit [ratelimit](../../internal/platform/ratelimit/); chống Slowloris; sổ lỗ hổng đã biết [nest-bugs.md](../nest-bugs.md) (NB-010 DoS, NB-012 XSS, NB-042, NB-047) | Chưa có `govulncheck`, SAST, quét image trong CI | "Em map được từng mục OWASP vào code thật của dự án, và nói được những mục dự án còn hở." |
| Linux | Một phần | Xử lý signal SIGTERM/SIGINT/SIGHUP; chẩn đoán sự cố readiness bằng `ss`, `docker inspect`, log [readiness-503-diagnosis](../superpowers/research/2026-11-16-readiness-503-diagnosis.md); script bash trong [scripts/](../../scripts/) | Chưa vận hành server production, chưa tinh chỉnh kernel/sysctl cho nhiều kết nối | "Em dùng Linux hằng ngày và đã chẩn đoán một sự cố thật bằng các công cụ dòng lệnh. Phần tinh chỉnh kernel cho hàng chục nghìn kết nối em mới ở mức đọc." |
| Docker / Kubernetes | Một phần | Môi trường dev chạy bằng docker compose (Postgres, PgBouncer, Redis, RabbitMQ, ES, MinIO; file compose ở repo Nest); budget shutdown khớp `terminationGracePeriodSeconds=45` (comment trong [shutdown.go](../../internal/platform/lifecycle/shutdown.go)); `/health/live`, `/health/ready` [health/](../../internal/health/) | Repo Go chưa có Dockerfile, chưa có manifest K8s | "Code Go đã sẵn sàng cho K8s về mặt vòng đời: probe, shutdown 3 pha. Nhưng em chưa viết Dockerfile cho repo Go, đó là việc em sẽ làm sớm." |
| Git và quy trình | Có | Quy trình spec → plan → implement trong [docs/superpowers/](../superpowers/); ADR [docs/adr/](../adr/); CI 3 job [ci.yml](../../.github/workflows/ci.yml): lint, unit, fuzz, integration PG+Redis thật, sqlc drift gate; nhật ký cắt route [cutover-log.md](../cutover-log.md); runbook [runbook-cat-3c-3g.md](../runbook-cat-3c-3g.md) | Dự án một người, code review chủ yếu là tự review theo checklist và review do công cụ hỗ trợ, không có đồng nghiệp | "Quy trình của em có tài liệu thiết kế trước, plan, CI chặn drift schema, và runbook cho mỗi lần cắt. Điểm yếu là chưa có review chéo với người thật." |

### 1.2 Nhiệm vụ công việc trong JD

| Nhiệm vụ JD | Mức độ | Bằng chứng trong repo | Khoảng trống | Cách nói khi phỏng vấn |
|---|---|---|---|---|
| Service kết nối, quản lý agent qua TLS/mTLS (nhận telemetry/alert, gửi policy/lệnh/update) | Chưa có | Gần nhất: supervisor kết nối [mq/mq.go](../../internal/platform/mq/mq.go); spike Engine.IO cho kết nối dài [spike/engineio](../../spike/engineio/); ADR [003-realtime-engineio-tu-viet.md](../adr/003-realtime-engineio-tu-viet.md) | Toàn bộ | "Em chưa làm agent management. Em sẽ dùng gRPC bidi stream trên mTLS, danh tính agent lấy từ cert, có ACK và backpressure; em phác thảo được thiết kế." |
| Pipeline realtime: chuẩn hoá, làm giàu, phân loại, lưu trữ; toàn vẹn và phục hồi | Một phần (nền tảng) | Outbox ghi cùng transaction [outbox/outbox.go](../../internal/platform/outbox/outbox.go); bảng `processed_events` cho consumer idempotent; Idempotency-Key HTTP | Không có pipeline stream; relay outbox và consumer vẫn ở Nest | "Em nắm các mẫu chống mất và chống trùng dữ liệu (outbox, inbox, idempotency) và đã làm phần ghi. Pipeline streaming nhiều tầng em chưa làm." |
| Detection engine (behavior rule, IoC matching, correlation, gom incident) | Chưa có | Không có | Toàn bộ | "Phần này em chưa có kinh nghiệm. Em hiểu ở mức kiến trúc: rule stateless chạy trên từng event, correlation cần state theo cửa sổ thời gian và theo host." |
| Lưu trữ, tìm kiếm, truy vấn telemetry cho threat hunting | Một phần | ES search + FTS fallback; bảng `search.search_log` partition theo tháng | Dữ liệu là sản phẩm và log tìm kiếm, không phải telemetry; chưa có ClickHouse | "Em đã gặp đúng bài toán partition theo thời gian và hậu quả khi quên tạo partition (NB-015). Telemetry thì quy mô lớn hơn nhiều." |
| Quản lý agent, host group, policy, remote command, IoC, license; user management | Một phần | CRUD có RBAC/ownership (SP3); feature flag có `rollout_percentage` và invalidate cache qua Redis Pub/Sub [featureflag](../../internal/featureflag/) | Không có mô hình agent/policy | "Feature flag trong dự án là một dạng 'policy phân phối xuống nhiều tiến trình', có cache và invalidate; ý tưởng đó dùng lại được cho policy agent." |
| REST/gRPC API, authN, authZ, quản lý user, audit log | Có (REST, auth, audit), Chưa có (gRPC) | Audit log [audit/audit.go](../../internal/platform/audit/audit.go) ghi `platform.audit_logs`, che PII bằng `MaskPiiDeep`; audit của anonymize ghi trong transaction | Audit hiện là fire-and-forget, lỗi INSERT bị nuốt (port nguyên Nest); chưa chống sửa (tamper-evident) | "Audit trong dự án đủ cho thương mại điện tử nhưng chưa đủ cho EDR: em sẽ ghi audit trong cùng transaction hoặc qua outbox, và làm append-only." |
| Tích hợp SIEM, SOAR, threat intel | Chưa có | Không có | Toàn bộ | "Chưa làm. Em hình dung qua webhook/syslog/API của SIEM, và đầu vào threat intel là feed IoC cần chuẩn hoá và khử trùng." |
| Cập nhật agent/signature/rule, kể cả offline; rollback version | Chưa có (có tư duy rollback) | Rollback route bằng một dòng `routes.yaml` + SIGHUP, đổi bảng nguyên tử [proxy/routes.go](../../internal/proxy/routes.go) | Không có phân phối bản cập nhật | "Em đã làm rollback kiểu 'đổi con trỏ, không đổi dữ liệu'. Cập nhật agent cũng nên vậy: phát hành theo vòng, rollback bằng chuyển phiên bản đang trỏ." |
| Docker/Kubernetes, HA, load balancing, backup/recovery | Một phần | Shutdown 3 pha + readiness flip; advisory lock cho cron chạy một nơi [pg/lock.go](../../internal/platform/pg/lock.go); phục hồi sự cố ES có tài liệu [readiness-503-diagnosis](../superpowers/research/2026-11-16-readiness-503-diagnosis.md) | Không có backup/PITR, replication, Dockerfile trong repo Go | "HA ở mức tiến trình em có làm (shutdown đúng, readiness đúng). HA ở mức dữ liệu (replication, backup) em mới ở mức kiến thức." |
| Tài liệu thiết kế, unit test, code review, load test, tối ưu hiệu năng | Có (tài liệu, test), Một phần (load test, hiệu năng) | Spec, plan, ADR, khảo sát; unit, integration, fuzz, golden, replaydiff; trafficgen [test/shadow/trafficgen](../../test/shadow/trafficgen/) và script đo tải PgBouncer/`temp_bytes` (cutover-log mục listing) | Chưa có benchmark có kiểm soát Nest vs Go; chưa có pprof | "Em viết tài liệu trước khi code và kiểm chứng bằng nhiều tầng test. Em chưa đo benchmark so sánh, nên em không nói Go nhanh hơn bao nhiêu lần." |

---

## 2. Go

**Có gì cụ thể**
- Boot có trần thời gian: `context.WithTimeout(context.Background(), bootTimeout)` (30 s) trong [cmd/api/main.go](../../cmd/api/main.go); boot self-test DB từ chối nhận traffic nếu `TimeZone` phiên Postgres khác UTC, nếu timestamp không về Go ở UTC ([pg/selftest.go](../../internal/platform/pg/selftest.go)).
- Kiến trúc idiomatic (spec D3): mỗi module lộ `Deps`, `New(d Deps)`, `Mount(r chi.Router)`; phụ thuộc chéo bằng interface nhỏ khai ở phía dùng; không DI container, không reflection (spec §4.2, [ADR-004](../adr/004-bo-cuc-thu-muc.md)). `test/arch` ép luật phụ thuộc.
- Xử lý lỗi: wrap `%w`, `errors.Is/As`; lỗi DB không ai bắt mặc định thành 500 để hỏng "ồn ào" trong shadow (spec §5.1). Panic chỉ bắt ở [middleware/recover.go](../../internal/platform/middleware/recover.go).
- Ba bẫy serialization khi khớp Nest (spec §5.2): thời gian phải đúng 3 chữ số mili giây + `Z` (`httpx.Time`), tiền giữ hai kiểu format khác nhau theo từng field (`StringFixed(4)` và `String()` của shopspring/decimal), cursor phải giữ thứ tự key như `JSON.stringify`.
- Công cụ: `gofmt`, `go vet`, lint tự viết cấm `time.Now()` ngoài `internal/platform/clock` ([scripts/lint-no-time-now.sh](../../scripts/lint-no-time-now.sh)), fuzz test chạy 30 s trong CI cho parser JSON ([jsbody](../../internal/platform/jsbody/)).

**Người phỏng vấn có thể hỏi**
- Interface trong Go khác interface trong TypeScript/PHP thế nào? Vì sao khai ở phía dùng?
- Vì sao không dùng Gin, GORM? (D8, D5)
- Zero value là gì, vì sao nó làm GORM gãy với schema này?
- Generics trong dự án dùng ở đâu, khi nào không nên dùng?

**Kịch bản nói thật**
> "Em mới dùng Go từ khi bắt đầu dự án này, khoảng giữa tháng 9. Em chọn cách học là port một hệ thống thật với hợp đồng đóng băng, nên mỗi chỗ Go khác Node em đều phải hiểu tận gốc, ví dụ `encoding/json` cắt số 0 cuối của thời gian, hay `WaitGroup` cấm `Add` khi đang `Wait`. Em chưa có kinh nghiệm Go ở production có user thật."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Đọc lại "Effective Go" và Go memory model, ghi chú lại bằng ví dụ từ chính repo (xem [Kiến thức Go](02-kien-thuc-go.md)).
- Thêm `staticcheck` và `govulncheck` vào `make lint`.
- Viết benchmark `testing.B` cho một hàm nóng (ví dụ differ JSON trong [proxy/differ.go](../../internal/proxy/differ.go)) và đọc `-benchmem` để luyện escape analysis.

## 3. Concurrency

**Có gì cụ thể**

| Kỹ thuật | Ở đâu | Điểm đáng kể |
|---|---|---|
| `sync.WaitGroup` + `context.WithTimeout` + `select` ("WaitGroup có timeout") | [lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go) `runPhase` dòng 56–85 | Hook trong cùng pha chạy song song, pha luôn trả về trong budget (2 s / 20 s / 5 s); comment giải thích chấp nhận rò goroutine vì chỉ chạy một lần khi thoát |
| Supervisor goroutine, `NotifyClose`, `sync.Mutex` + `atomic.Bool` + `sync.Once` | [mq/mq.go](../../internal/platform/mq/mq.go) | Mutex chỉ để tráo con trỏ kết nối; `atomic.Bool` để `/health/ready` đọc O(1); `Once` chống `close(stop)` hai lần; reconnect mỗi 2 s cố định |
| Bộ đếm việc tự viết thay `WaitGroup` | [search/search_log.go](../../internal/search/search_log.go) `boDemViec` | `WaitGroup` cấm `Add` từ 0 khi một `Wait` cũ chưa trả về (panic "WaitGroup is reused before previous Wait has returned"), mà ở pha drain request đang bay vẫn sinh việc ghi mới |
| Việc nền không bị huỷ theo request | `search_log.go`: `context.WithTimeout(context.WithoutCancel(ctx), ...)` | Ghi log tìm kiếm sống sót khi client đóng kết nối, nhưng có trần 5 s |
| Goroutine mirror có trần | [proxy/proxy.go](../../internal/proxy/proxy.go) | `wg` cho Shutdown, `mirrorTimeout` 10 s, `maxMirrorBodyBytes` 1 MiB, lỗi mirror đi theo context của từng lần gọi thay vì field chung (tránh data race), `math/rand/v2` an toàn đồng thời |
| Hot-reload không khoá | [proxy/routes.go](../../internal/proxy/routes.go) `Table{rules atomic.Pointer[[]rule]}` | Parse và validate trọn file trước khi `Store`; lỗi thì giữ bảng cũ |
| Bộ đếm drain theo nguồn | [lifecycle/drain.go](../../internal/platform/lifecycle/drain.go), [middleware/drain.go](../../internal/platform/middleware/drain.go) | Pha 2 chờ request HTTP đang bay về 0 |
| Circuit breaker | [breaker/breaker.go](../../internal/platform/breaker/breaker.go) | Máy trạng thái CLOSED/OPEN/HALF_OPEN với cửa sổ lăn, port opossum 8.5.0 |

**Người phỏng vấn có thể hỏi**
- Channel hay mutex? Khi nào dùng atomic?
- Goroutine leak phát hiện thế nào? Dự án chặn leak ở đâu?
- Data race khác race condition thế nào? Vì sao CI chưa có `-race` là vấn đề?
- `context.WithoutCancel` dùng khi nào, rủi ro gì?

**Kịch bản nói thật**
> "Concurrency trong dự án là mức một web service: việc nền, shutdown, reconnect, hot-reload. Câu chuyện em thích kể nhất là `boDemViec`: em gặp đúng luật happens-before của `WaitGroup` và phải tự viết bộ đếm. Điều em tự nhận là CI chưa chạy `go test -race`, trong khi code có nhiều goroutine như proxy và mq; đó là việc rẻ nhất em nên làm ngay."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Thêm bước `go test -race -short ./...` vào job `unit` và `-race` cho integration; ghi lại các race tìm được (nếu có).
- Mở `net/http/pprof` trên một cổng nội bộ riêng (không qua router public), chụp profile goroutine khi chạy trafficgen.
- Viết một pipeline nhỏ "nhận event → chuẩn hoá → làm giàu → ghi lô" bằng channel có buffer giới hạn, worker pool cố định, `errgroup`, và đo hành vi khi tầng ghi chậm (backpressure lan ngược thế nào).
- Thêm test kiểm không rò goroutine cho proxy mirror (đếm `runtime.NumGoroutine` trước và sau, hoặc dùng goleak).

Ôn thêm: [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [Kiến thức Go](02-kien-thuc-go.md).

## 4. Lập trình mạng và TLS/mTLS

**Có gì cụ thể**
- `http.Server` của api: `ReadHeaderTimeout` 10 s (chống Slowloris), `ReadTimeout` 300 s bằng `requestTimeout` mặc định của Node ≥ 18, không đặt `WriteTimeout`/`IdleTimeout` (comment giải thích `IdleTimeout = 0` thì net/http dùng `ReadTimeout` cho kết nối keep-alive rảnh). Xem `serverAPI` trong [cmd/api/main.go](../../cmd/api/main.go).
- Shadowproxy: `httputil.ReverseProxy` dùng `Rewrite` (không dùng `Director`), một reverse proxy riêng cho bản mirror gắn header `X-Shadow-Mirror` mang bí mật dài tối thiểu 32 byte; phía Go so bí mật bằng `subtle.ConstantTimeCompare` rồi **luôn xoá header** trước khi đi vào trong ([platform/mirror/mirror.go](../../internal/platform/mirror/mirror.go)).
- `httpx.ClientIP` lấy phần tử phải nhất của `X-Forwarded-For` (khớp `trust proxy = 1` của Express), không dùng `middleware.RealIP` của chi vì nó giả mạo được (spec §4.3).
- Giới hạn tài nguyên: body mirror tối đa 1 MiB, độ sâu JSON tối đa cố định (ID-034).

**Không có**: TLS server, mTLS, PKI, gRPC, kết nối dài số lượng lớn.

**Người phỏng vấn có thể hỏi** (đây là phần JD nhấn mạnh nhất)
- TLS 1.3 handshake mấy RTT, khác TLS 1.2 ra sao? 0-RTT có rủi ro gì?
- mTLS khác TLS thường ở bước nào của handshake? Server lấy danh tính agent từ đâu?
- Thu hồi cert của một agent khi stream đang mở thì làm sao?
- 50.000 agent giữ kết nối thường trực: Go chịu được không, giới hạn nằm ở đâu (file descriptor, bộ nhớ mỗi kết nối, ephemeral port phía LB)?

**Kịch bản nói thật**
> "Dự án em chưa có TLS ở tầng ứng dụng, chưa có mTLS. Phần mạng em làm thật là HTTP: timeout, proxy, đóng body, giới hạn kích thước. Em đã đọc kỹ TLS 1.3 và cấu hình mTLS trong Go: server đặt `ClientAuth: tls.RequireAndVerifyClientCert` với `ClientCAs` là CA nội bộ, `MinVersion` TLS 1.3, dùng `GetCertificate`/`GetConfigForClient` để xoay cert không restart, và `VerifyConnection` để map cert sang agent ID và kiểm danh sách thu hồi. Nếu anh/chị muốn, em vẽ luồng enrollment ngay."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Spike "toy EDR channel": một CA nội bộ sinh bằng `crypto/x509`; server gRPC Go với `credentials.NewTLS` bật mTLS; client giả lập agent gửi telemetry qua bidi stream, server trả ACK theo số thứ tự; trong handler lấy danh tính qua `peer.FromContext` → `credentials.TLSInfo`.
- Thêm vào spike: thu hồi agent đang kết nối (denylist trong bộ nhớ, đóng stream chủ động), xoay cert server bằng `GetCertificate`, và test client dùng cert sai CA bị từ chối.
- Bắn 5.000–10.000 kết nối giả lập trên máy cá nhân, ghi lại số goroutine, RSS, file descriptor; nói được giới hạn thực tế thay vì nói lý thuyết.

Ôn thêm: [Concurrency, mạng, TLS](04-concurrency-network-tls.md).

## 5. PostgreSQL: schema, index, query optimization

**Có gì cụ thể về schema** ([db/schema.sql](../../db/schema.sql), 2897 dòng, snapshot `pg_dump` sinh tự động từ migration Prisma, có CI gác drift)
- 6 schema theo bounded context: `catalog`, `iam`, `marketing`, `platform`, `search`, `trading`.
- PK UUIDv7 qua `public.uuid_generate_v7()` (có thứ tự thời gian, tốt cho B-tree hơn v4); Go tự sinh UUIDv7 ở [platform/uuidv7](../../internal/platform/uuidv7/). Bigint sequence cho `outbox_events`, `inventory_ledger`.
- Tiền `numeric(19,4)`; CHECK nghiệp vụ như `rating` 1..5, `sold_count <= allocated_stock`, `refunded_amount <= amount`, `start_time < end_time`.
- Cây danh mục: closure table `category_closures (ancestor_id, descendant_id, depth)` song song adjacency list `parent_id` ([db/query/catalog/category.sql](../../db/query/catalog/category.sql)).
- Read model denormalized `catalog.product_view` có `search_vector tsvector GENERATED ALWAYS AS (...) STORED` dùng hàm wrapper `catalog.immutable_unaccent` (IMMUTABLE để dùng được trong generated column).
- Partition: `search.search_log PARTITION BY RANGE (created_at)` theo tháng.

**Có gì cụ thể về index**
- `idx_pv_listing (status, deleted, created_at DESC, id DESC)`: cột lọc bằng `=` đứng trước, cột sort sau, `id` làm tie-breaker cho keyset.
- Partial: `idx_pv_flash ... WHERE is_flash_sale = true`, `outbox_pending_idx (created_at) WHERE status = 'PENDING'` (index chỉ chứa việc còn tồn, nhỏ dù bảng lớn).
- Partial unique: `ux_product_images_main ON product_images (product_id) WHERE is_main = true` (DB bảo đảm mỗi sản phẩm tối đa một ảnh chính).
- GIN cho `tsvector`, `uuid[]` (`category_path @> ARRAY[$1]`), `jsonb`.
- Unique làm idempotency: `orders_idempotency_key_key`, `inventory_ledger_idempotency_key_key`, `payments_provider_txn_id_key`, `uniq_review_vote`.
- Điểm dở tự tìm ra: `file_objects_checksum_idx` trùng hoàn toàn `file_objects_checksum_key`; `marketing.voucher_wallets.coupon_id` là FK (ON DELETE CASCADE) mà không có index đứng đầu bằng cột này, chỉ nằm ở vị trí thứ hai của unique `(user_id, coupon_id)`; `flash_sale_items_campaign_id_idx` thừa vì unique `(campaign_id, sku_id)` đã phủ; `idx_pv_popular` sort `avg_rating DESC` không có `NULLS LAST` nên sản phẩm chưa có rating đứng đầu.

**Có gì cụ thể về tối ưu truy vấn**
- Số đo thật ([khảo sát SP1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md), 50.005 dòng): trang 1 Index Scan 0,07 ms; cursor ở giữa bảng cùng plan nhưng Filter bỏ 29.599 dòng, 22,6 ms (keyset nằm ở Filter, không ở Index Cond); sort popular trang 2 external merge 25 MB, 68,2 ms, vì Prisma phát điều kiện tập cha không LIMIT rồi cắt trong bộ nhớ Node.
- `pgx.QueryExecModeCacheDescribe` vì PgBouncer chạy transaction mode, prepared statement có tên không sống qua transaction ([pg/pool.go](../../internal/platform/pg/pool.go)). Pool 30 kết nối khớp `max: 30` của Nest (mặc định pgxpool là `max(4, NumCPU)`).
- Quy tắc phân loại sqlc/dynamic (spec §7.1): `($1 IS NULL OR col = $1)` không dùng được partial index, nên predicate khuyết phải thật sự khuyết trong SQL ⇒ dựng truy vấn động ở `store_dynamic.go` bằng squirrel, sort qua allowlist.
- Rổ tối ưu (spec §7.8): `= ANY($1::uuid[])` thay IN list để plan cache không thrash; `UPDATE ... WHERE id = ANY` theo lô và đẩy publish AMQP ra ngoài cửa sổ giữ lock (dự định cho SP4).
- Kỷ luật transaction (spec §7.5): store method tham gia transaction nhận `pgx.Tx`, không nhận pool; transaction có hạn chờ và hạn tổng giống Prisma ([pg/txhan.go](../../internal/platform/pg/txhan.go)).
- Advisory lock giữ `hashtext()` ở phía server để Go và Nest tạo cùng key ([pg/lock.go](../../internal/platform/pg/lock.go)).

**Người phỏng vấn có thể hỏi**
- Đọc một EXPLAIN ANALYZE: Index Cond khác Filter thế nào? `Rows Removed by Filter` nói gì?
- Vì sao keyset nhanh hơn OFFSET? Keyset row-value viết thế nào?
- Khi nào index không được dùng dù có? (độ chọn lọc thấp, hàm trên cột, generic plan với partial index)
- MVCC, VACUUM, HOT update liên quan gì tới bảng có nhiều index như `product_view`?
- PgBouncer transaction mode phá những gì? (prepared statement, `SET`, advisory lock mức session, LISTEN/NOTIFY)

**Kịch bản nói thật**
> "Schema thuộc dự án gốc và Prisma giữ DDL, nên ở bản Go em không đổi schema. Nhưng em đọc nó rất kỹ: em giải thích được từng index, tìm được một index trùng và một FK thiếu index, và đo EXPLAIN thật để thấy keyset của Prisma rơi vào Filter. Em chưa sửa vì nguyên tắc của dự án là port nguyên rồi sửa sau cutover, không đổi hai thứ cùng lúc."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Chạy bộ 10 thí nghiệm EXPLAIN trên DB dev trong `BEGIN ... ROLLBACK` (keyset Prisma vs row-value, index thừa qua `pg_stat_user_indexes`, FK thiếu index, `work_mem` và sort tràn đĩa, generic plan với partial index, HOT ratio, partition pruning) và ghi kết quả vào một file khảo sát mới. Danh sách chi tiết ở [PostgreSQL](05-postgresql.md).
- Bật `pg_stat_statements` trên dev, chạy trafficgen, đọc top truy vấn theo `total_exec_time`.
- Viết thử lộ trình expand–contract chuyển một cột sang `timestamptz` (chỉ tài liệu, vì DDL thuộc Prisma).

## 6. Message queue

**Có gì cụ thể**
- RabbitMQ ở Go chỉ là kết nối + cờ `connected` cho readiness, tự reconnect ([mq/mq.go](../../internal/platform/mq/mq.go)). Không có channel, exchange, queue, publish, consume.
- Outbox: `outbox.Ghi(ctx, tx, SuKien, luc)` INSERT vào `platform.outbox_events` trên chính transaction nghiệp vụ, dùng ở product write (lát 3e). `EventType` là routing key. `trace_context` luôn null vì Go chưa có OpenTelemetry (ID-040).
- Inbox: bảng `platform.processed_events (event_id, consumer)` khoá kép, `ON CONFLICT DO NOTHING` không target (consumer vẫn ở Nest).
- Idempotency HTTP kiểu Stripe ([idempotency.go](../../internal/platform/idempotency/idempotency.go)): claim bằng INSERT ON CONFLICT trong transaction; hash request khác ⇒ 422; `COMPLETED` ⇒ phát lại response; `IN_PROGRESS` dưới 30 s ⇒ 409; khoá cũ ⇒ chiếm lại; TTL 24 h.
- Phía Nest (theo spec): outbox publisher dùng `FOR UPDATE SKIP LOCKED` nên chạy đôi an toàn, nhưng giữ tới 100 row lock xuyên 100 lần publish; BullMQ 4 queue (reservation-expiry delay 15 phút, email 5 lần retry backoff 5 s, mock payment confirm, flash-sale processor + reconcile).
- Rủi ro đã phân tích (spec §6.5): consumer chạy đôi khi hai backend cùng sống, nên mỗi consumer chỉ thuộc một backend tại một thời điểm, cắt theo đơn vị consumer.

**Người phỏng vấn có thể hỏi**
- Kafka khác RabbitMQ về bản chất? Khi nào chọn cái nào?
- At-least-once, at-most-once, exactly-once; vì sao consumer phải idempotent?
- Outbox polling khác CDC (Debezium) ra sao?
- Kafka: partition, consumer group, offset commit, rebalance, thứ tự trong partition; key nên chọn gì cho telemetry (agent ID)?

**Kịch bản nói thật**
> "Dự án dùng RabbitMQ, chưa dùng Kafka. Phía Go hiện mới làm nửa đầu: ghi outbox cùng transaction và idempotency; relay và consumer vẫn ở Nest, sẽ làm ở SP4. Em hiểu RabbitMQ là broker đẩy message rồi xoá khi ack, còn Kafka là log bền có offset, đọc lại được, mở rộng theo partition. Với telemetry EDR, cần replay khi detection rule đổi và cần thông lượng lớn, em sẽ chọn Kafka; RabbitMQ hợp cho lệnh điều khiển cần routing linh hoạt."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Viết relay outbox bằng Go trên nhánh spike (không cắt dev): claim lô bằng `FOR UPDATE SKIP LOCKED`, commit, publish với publisher confirms, đánh dấu `PUBLISHED` theo lô bằng `= ANY`, retry theo `next_retry_at` với backoff, quá `max_retries` thì `FAILED`.
- Spike Kafka bằng docker: producer idempotent và consumer group bằng `github.com/twmb/franz-go`; thử key theo agent ID, kill một consumer để quan sát rebalance, commit offset sau khi ghi xong (at-least-once) và khử trùng bằng bảng kiểu `processed_events`.
- Đổi reconnect trong `mq.go` sang exponential backoff + jitter (đề xuất cải tiến, nói được lý do: tránh thundering herd khi broker khởi động lại).

Ôn thêm: [MQ và search](06-mq-search.md).

## 7. Elasticsearch, OpenSearch, ClickHouse

**Có gì cụ thể**
- Đường đọc ES cho `GET /search`, `/search/suggest`, `/search/popular` ([es_search.go](../../internal/search/es_search.go), [es_suggest.go](../../internal/search/es_suggest.go)), đọc qua alias `products`; body truy vấn trùng byte với Nest (`function_score`).
- Circuit breaker bọc lời gọi ES: lỗi hoặc breaker mở ⇒ log `search.fallback_triggered` ⇒ PostgreSQL FTS (`search_vector @@ to_tsquery('simple', $1)` ORDER BY `ts_rank`), response gắn `degraded: true`.
- Lý do tự viết breaker: `sony/gobreaker` và `hystrix-go` reset số đếm khi đổi trạng thái hoặc đếm theo generation, không tái tạo được luật của opossum (comment đầu [breaker.go](../../internal/platform/breaker/breaker.go)).
- Lỗ hổng đã biết port nguyên: NB-010 (thiếu giới hạn `limit`/giá ⇒ client ẩn danh làm ES lỗi, 5 lỗi trong 10 s mở breaker 30 s cho mọi người), NB-012 (highlight HTML không escape), NB-008 (FTS không unaccent tsquery nên tìm có dấu ra rỗng khi degraded).
- Sự cố thật: readiness 503 do container ES dừng (mục 11 và câu D-17 trong [câu hỏi dự án](13-cau-hoi-du-an-va-hanh-vi.md)).

**Không có**: đánh index từ Go (consumer `rebuild` ở Nest), ILM/data stream, OpenSearch, ClickHouse.

**Người phỏng vấn có thể hỏi**
- Inverted index, analyzer, mapping; vì sao mapping sai thì phải reindex?
- Shard, replica, refresh interval, near real-time.
- Deep pagination: `from/size` vs `search_after` + PIT.
- ClickHouse khác ES ở đâu, vì sao telemetry thường đưa vào ClickHouse cho phân tích?

**Kịch bản nói thật**
> "Em làm đường đọc ES, có breaker và fallback, và gặp những lỗi rất thực tế như input không giới hạn làm mở breaker cho cả hệ thống. Em chưa vận hành cluster ES lớn, chưa dùng ClickHouse. Với telemetry EDR, em nghĩ ES/OpenSearch hợp cho tìm kiếm văn bản và threat hunting tương tác, còn ClickHouse hợp cho truy vấn tổng hợp trên khối lượng rất lớn vì lưu theo cột và nén tốt."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Spike ClickHouse cho dữ liệu kiểu `search_log`: bảng `MergeTree` `ORDER BY (toDate(created_at), query)`, `TTL` theo tháng, chèn lô từ Go; so truy vấn "top từ khoá 7 ngày" với bản PostgreSQL hiện tại. Không thay hệ thống, chỉ để có trải nghiệm thật.
- Trên ES dev: tạo index template + ILM cho một data stream log giả, thử `search_after` + PIT.

## 8. REST API và gRPC

**Có gì cụ thể (REST)**
- 80 route có code Go; 26 route đang chạy mode `go` trên dev ([routes.yaml](../../routes.yaml)).
- Envelope do handler ghi (D9) vì Go không bọc response được mà không buffer cả body.
- Validation: `whitelist + forbidNonWhitelisted` ⇒ key lạ là 400 ([jsquery](../../internal/platform/jsquery/)); thân request đọc giống body-parser của Express, có fuzz test ([jsbody](../../internal/platform/jsbody/)).
- Phân trang cursor (4 định dạng cursor không tương thích của Nest, port nguyên; 11/13 endpoint dùng `cursor + skip:1` sai khi cột ORDER BY dẫn đầu không phải `id`, ghi ở rổ 2 của spec §7.8).
- Idempotency-Key cho review write (lát 3g).
- Ánh xạ lỗi: mọi status 4xx và mọi chuỗi `msg` phải đến từ bản chụp golden, không suy đoán (spec §5.1).

**Không có**: gRPC, protobuf, OpenAPI sinh từ Go.

**Kịch bản nói thật**
> "REST em làm nhiều và làm kỹ vì phải khớp hợp đồng cũ. gRPC em chưa dùng trong dự án. Em hiểu protobuf mã hoá nhị phân theo field number, nên quy tắc tương thích là không đổi số field, không tái dùng số đã xoá; gRPC chạy trên HTTP/2 với 4 kiểu RPC, deadline truyền qua context, interceptor tương đương middleware. Kênh agent EDR em sẽ dùng bidi stream; API cho giao diện quản trị thì REST vẫn hợp."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Gộp với spike mTLS ở mục 4: định nghĩa `agent.proto` (Enroll unary, Telemetry bidi stream, GetPolicy unary), sinh code bằng `buf`, thêm interceptor auth + logging + recover, health check gRPC, `GracefulStop`.
- Viết một endpoint REST quản trị gọi sang service gRPC để thấy ranh giới hai kiểu API.

Ôn thêm: [API, auth, OWASP](07-api-auth-owasp.md).

## 9. Authentication, Authorization, OWASP Top 10

**Có gì cụ thể**

| Chủ đề | Ở đâu | Chi tiết |
|---|---|---|
| JWT | [authn/jwt.go](../../internal/platform/authn/jwt.go) | HS256 dùng chung `JWT_SECRET` với Nest; keyfunc pin họ HMAC (chặn alg confusion, `alg: none`); bắt buộc `tokenType == "access"` (nếu không, refresh token sống 7 ngày dùng được làm access token); kiểm `sub`, `sid`; `exp`/`nbf` phải là số JSON; đồng hồ tiêm qua `jwt.WithTimeFunc` |
| Phiên | Redis `session:{sid}`, `refresh_token:{sid}`, `blocklist:sid:{sid}` | Allowlist phiên, refresh rotation một lần bằng `GETDEL`, reuse detection, ma trận xuyên backend X1–X8 ([spec SP2](../superpowers/specs/2026-10-05-sp2-auth-design.md)) |
| CSRF | [authn/csrf.go](../../internal/platform/authn/csrf.go) | Double-submit, so `subtle.ConstantTimeCompare`, bỏ qua GET/HEAD/OPTIONS; cookie `XSRF-TOKEN` httpOnly=false, sameSite=strict |
| Mật khẩu | [iam/auth/matkhau.go](../../internal/iam/auth/matkhau.go), [service.go](../../internal/iam/auth/service.go) | bcrypt; so với dummy hash cost 12 khi user không tồn tại để thời gian phản hồi như nhau (chống user enumeration) |
| Brute force | `login_attempts:email/ip` | Khoá email ≥ 5, IP ≥ 20; NB-042: `INCR` và `EXPIRE` rời nhau ⇒ EXPIRE lỗi thì khoá vĩnh viễn |
| RBAC | [authz/authz.go](../../internal/platform/authz/authz.go), [guard/perm.go](../../internal/platform/guard/perm.go) | 62 permission, role → set `perms:<role>` trong Redis |
| Ownership (chống IDOR/BOLA) | [guard/chusohuu.go](../../internal/platform/guard/chusohuu.go) | ADMIN qua; không phải chủ ⇒ 403; lỗi kiểm ⇒ 500 (fail closed) |
| Step-up | [guard/ganday.go](../../internal/platform/guard/ganday.go) | Phiên phải xác thực trong 15 phút cho route ghi product |
| Header bảo mật | [middleware/security.go](../../internal/platform/middleware/security.go) | CSP, HSTS, X-Frame-Options DENY, nosniff, chép nguyên golden từ helmet của Nest |
| SQL injection | [search/store_dynamic.go](../../internal/search/store_dynamic.go) | Sort allowlist + `identQuote`, tham số `$n` |
| Rate limit | [ratelimit](../../internal/platform/ratelimit/) | Sliding window ZSET và token bucket Lua, key dùng chung Nest |
| Logging | [platform/log](../../internal/platform/log/), [middleware/correlation.go](../../internal/platform/middleware/correlation.go) | slog JSON, che PII, correlation id |

**Lỗ hổng đã biết** ([nest-bugs.md](../nest-bugs.md), port nguyên có chủ đích, có test khoá): NB-047 (A01 Broken Access Control: USER có `payment:read`, ưu tiên sửa đầu tiên), NB-010 (tiêu thụ tài nguyên không giới hạn / DoS breaker), NB-012 (XSS qua highlight), NB-042 (xử lý ngoại lệ).

**Kịch bản nói thật**
> "Phần auth em làm khá sâu vì phải chạy xuyên hai backend: login ở Nest, dùng token ở Go, refresh ở Go, dùng lại ở Nest. Em cũng giữ nguyên một số lỗ hổng của hệ cũ có chủ đích, ghi vào sổ và có test khoá, vì nguyên tắc là không đổi hành vi trong lúc migrate. Điểm cần cải thiện em biết: HS256 dùng chung secret, chưa kiểm `aud`/`iss`, CI chưa có `govulncheck`."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Thêm `govulncheck ./...` vào CI.
- Viết bản thiết kế (không code) chuyển sang ký bất đối xứng EdDSA/ES256 + JWKS, có `aud`/`iss`, cho kiến trúc nhiều service.
- Chuẩn bị một bảng OWASP Top 10:2025 ↔ code dự án để nói trôi chảy (đã có trong [API, auth, OWASP](07-api-auth-owasp.md)).

## 10. Linux, Docker/Kubernetes, Git và quy trình

**Có gì cụ thể**
- Signal: `signal.NotifyContext(..., SIGTERM, SIGINT)` ở api; SIGHUP nạp lại `routes.yaml` ở shadowproxy ([cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go)).
- Shutdown 3 pha khớp K8s: comment trong [shutdown.go](../../internal/platform/lifecycle/shutdown.go) ghi `terminationGracePeriodSeconds=45 = 15s preStop + 2+20+5 + 3s đệm`. Thứ tự hook trong [main.go](../../cmd/api/main.go): readiness flip, `srv.Shutdown` (pha 1); drain HTTP (pha 2); đóng PG, Redis, MQ (pha 3).
- Chẩn đoán sự cố bằng công cụ Linux/Docker (`ss`, `docker inspect`, log, exit code 143 = SIGTERM): [readiness-503-diagnosis](../superpowers/research/2026-11-16-readiness-503-diagnosis.md).
- CI ([ci.yml](../../.github/workflows/ci.yml)): `make lint` (gofmt, vet, lint time.Now), `make test` (`-short`), fuzz 30 s, integration với `postgres:16.15` và `redis:7` làm service container, nạp `db/schema.sql` thật; job `schema-drift` replay migration Prisma rồi `git diff --exit-code` và `make sqlc-drift`, báo to khi không chạy được thay vì xanh im lặng.
- Quy trình: SP → spec → plan → implement; ADR; quy trình nhanh (module sheet 1 trang) từ 12/12/2026 ([spec quy trình nhanh](../superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md)).

**Không có**: Dockerfile và manifest K8s trong repo Go; `-race`, `govulncheck` trong CI.

**Kịch bản nói thật**
> "Code Go đã chuẩn bị cho K8s ở tầng ứng dụng: probe tách live/ready, shutdown theo budget khớp grace period. Nhưng repo Go chưa có Dockerfile, môi trường dev dùng docker compose của repo gốc. Nếu vào làm, đó là thứ em viết trong ngày đầu: multi-stage, `CGO_ENABLED=0`, runtime distroless non-root, ENTRYPOINT dạng exec để binary là PID 1 nhận SIGTERM."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**
- Viết Dockerfile multi-stage cho `cmd/api` và `cmd/shadowproxy` (builder `golang:1.25`, runtime `gcr.io/distroless/static-debian12:nonroot`), đặt `GOMEMLIMIT`.
- Viết manifest K8s mẫu: Deployment với `readinessProbe` `/health/ready`, `livenessProbe` `/health/live`, `preStop` 15 s, `terminationGracePeriodSeconds: 45`, resource limit; chạy thử trên kind/minikube.
- Thêm `-race` và `govulncheck` vào CI (đã nêu ở mục 3, 9).

Ôn thêm: [Linux, Docker, Git](08-linux-docker-git.md).

## 11. Nhiệm vụ đặc thù EDR trong JD

Phần này là nơi khoảng cách giữa dự án thương mại điện tử và EDR lớn nhất. Cách xử lý tốt là: thừa nhận ngay, rồi chỉ ra **mẫu thiết kế** nào trong dự án dùng lại được.

| Nhiệm vụ EDR | Mẫu tương ứng trong dự án | Dùng lại thế nào |
|---|---|---|
| Kết nối agent dài hạn | Supervisor reconnect [mq.go](../../internal/platform/mq/mq.go); spike Engine.IO (ping/pong, reconnect) | Phía agent cần reconnect có backoff + jitter; phía server cần heartbeat để phát hiện half-open |
| Telemetry không mất, không trùng | Outbox, `processed_events`, Idempotency-Key | Agent đánh số thứ tự, buffer offline, server ACK sau khi ghi bền; consumer khử trùng theo `(agent_id, seq)` |
| Phân phối policy | Feature flag: cache L1 + invalidate qua Redis Pub/Sub `feature-flags:invalidate`, rollout theo phần trăm | Policy có version, đẩy qua stream, agent báo lại version đang áp |
| Cập nhật và rollback | `routes.yaml` + SIGHUP, đổi bảng bằng `atomic.Pointer`, lỗi thì giữ bảng cũ | Rollout theo vòng, rollback bằng chuyển con trỏ phiên bản, không sửa dữ liệu |
| Toàn vẹn khi lỗi phụ thuộc | Breaker + fallback FTS; readiness 503 khi phụ thuộc chết | Ingest path không nên fallback query sang DB mà nên để log bền (Kafka) giữ lag; read path mới cần trả lời ngay |
| Audit log | [audit.go](../../internal/platform/audit/audit.go), che PII | Với EDR: ghi trong transaction hoặc qua outbox, append-only, không nuốt lỗi |
| HA nhiều instance | Advisory lock leader cho cron (`hashtext` phía server), `FOR UPDATE SKIP LOCKED` | Cùng kỹ thuật cho job định kỳ của EDR server (dọn dữ liệu, tính license) |
| Load test, tối ưu | trafficgen, script đo PgBouncer `sv_active`, `temp_bytes`, RSS (cutover-log mục listing) | Mở rộng thành load test kết nối agent; thêm pprof |
| Tài liệu, test, review | Spec/plan/ADR, golden + replaydiff + integration + fuzz | Dùng lại nguyên quy trình |

**Kịch bản nói thật khi bị hỏi "em có kinh nghiệm EDR không"**
> "Em chưa làm sản phẩm EDR. Điều em mang theo được là cách làm hệ thống mà dữ liệu không được sai: transaction và outbox, idempotency nhiều tầng, kiểm chứng bằng so sánh với hệ cũ trên hàng nghìn cặp request, và vận hành có runbook, rollback một dòng. Phần đặc thù như mTLS cho agent, Kafka, detection engine em đã đọc và có kế hoạch spike cụ thể."

**Lấp khoảng trống trong 1–2 tuần (đề xuất, chưa làm)**: gộp các spike ở mục 3, 4, 6, 7, 8 thành **một** repo nhỏ "mini-edr" để kể một câu chuyện liền mạch: agent giả (Go) → gRPC bidi stream trên mTLS → server ghi Kafka → consumer chuẩn hoá + một rule IoC đơn giản (so hash với danh sách) → ghi ClickHouse/ES → một API REST tìm kiếm. Mỗi phần nhỏ, nhưng có số đo và README. Đây là đề xuất, không phải việc đã làm.

---

## 12. Điểm mạnh nên chủ động kể

Mỗi điểm dưới đây có bằng chứng trong repo, kể được trong 1–2 phút, và dẫn sang được câu hỏi sâu mà mình đã chuẩn bị.

1. **Strangler + shadow diff tự viết.** Proxy Go tự viết vì nginx/Traefik mirror vứt response, không diff được (D10). Ba mode `nest`/`shadow`/`go` trong [routes.yaml](../../routes.yaml); mirror chỉ GET/HEAD, gắn header bí mật để Go tắt tác dụng phụ (rate limit, ghi `search_log`); differ so có cấu trúc, lá tuyệt đối (`"100.0000"` khác `"100"`, `null` khác thiếu key); ignore list đang rỗng và mỗi dòng thêm vào phải có lý do ([ignore-list.md](../ignore-list.md)). Ngưỡng cắt route GET: ≥ 200 match, 0 diff, 0 go_error, ≥ 150 match 2xx ([cutover-log.md](../cutover-log.md)).
2. **Parallel replay cho mutation, 0 diff trên hàng nghìn cặp.** Không mirror mutation vì chạy hai lần là tác dụng phụ kép (D11). Thay vào đó reset DB, chạy cùng biến thể lên Nest và Go, so status, header không volatile, thân, dump bảng, số dòng mọi bảng và Redis ([test/shadow/replaydiff/chay.go](../../test/shadow/replaydiff/chay.go)). Kết quả SP3: 3c 1157 cặp, 3d.1 643, 3d.2 990, 3e 2375, 3f 2339, 3g 1759, đều 0 diff. Có kiểm độ nhạy: cố ý làm hỏng code ở 3d.1 thì bộ so bắt được 190 cặp lệch ([spec 3d](../superpowers/specs/2026-12-12-sp3d-anh-upload.md)).
3. **Câu chuyện `boDemViec`.** Hiểu luật happens-before của `sync.WaitGroup` tới mức phải tự viết bộ đếm khác ([search_log.go](../../internal/search/search_log.go)).
4. **Kỷ luật transaction và outbox.** Store nhận `pgx.Tx`, không nhận pool, khiến ba lỗi rò của Nest "không viết ra được": voucher auto-claim sống sót qua rollback, audit lấy kết nối thứ hai trong transaction gây deadlock pool dưới PgBouncer, `tx ?? this.prisma` (spec §7.5). Outbox ghi cùng transaction ([outbox.go](../../internal/platform/outbox/outbox.go)).
5. **JWT alg pinning và tokenType.** Hai lỗi kinh điển (alg confusion, dùng refresh token làm access token) được chặn tường minh ([jwt.go](../../internal/platform/authn/jwt.go)).
6. **Port nguyên bug có chủ đích.** 106 dòng trong [nest-bugs.md](../nest-bugs.md) (Go giống Nest dù Nest sai, có test khoá) và 40 dòng trong [intentional-diffs.md](../intentional-diffs.md) (Go cố ý khác Nest, có lý do và điều kiện xem lại). Nguyên tắc "hợp đồng đóng băng, nội tại tự do, sai khác có chủ đích phải đăng ký" (spec §7.8).
7. **Rủi ro timestamp và múi giờ.** 84 cột `timestamp(3) without time zone`; nếu Go ghi giờ local +07 thì hai backend ghi hai hệ quy chiếu vào cùng cột mà không lỗi nào báo. Biện pháp: `clock.NowUTC`, lint cấm `time.Now`, boot self-test, và runbook bắt container Go cùng `TZ` với Nest cho các lát có parse ngày kiểu V8 (spec §5.2, [runbook](../runbook-cat-3c-3g.md)).

## 13. Điểm yếu nên tự nhận trước

Tự nói trước khi bị hỏi thì người phỏng vấn đánh giá là biết mình biết ta; để họ tự phát hiện thì thành điểm trừ.

1. **Mới 26/142 route chạy mode `go` trên dev.** 80 route có code, nhưng các lát 3c–3g chưa cắt trên dev vì việc cắt là bước của người vận hành, có runbook và điều kiện (TZ, `MINIO_*`, binary mới).
2. **Chưa có production, traffic là tự sinh.** Spec ràng buộc R4: chưa deploy production nhưng làm đúng quy trình production. Không có user thật, không có số liệu production.
3. **Chưa có benchmark có kiểm soát Nest vs Go.** Không được nói Go nhanh hơn bao nhiêu lần. Có một quan sát phụ khi đo tải trước shadow: ở bậc 5 rps toàn request nặng, Nest quá tải (hết pool, RSS khoảng 3,73 GB) trong khi bản mirror Go trả 200, nhưng Go chỉ nhận tối đa 5 request đồng thời nên đó không phải phép so sánh công bằng ([cutover-log.md](../cutover-log.md), mục listing).
4. **CI chưa có `-race`, chưa có pprof, chưa có `govulncheck`.**
5. **Chưa có gRPC, TLS/mTLS, Kafka, ClickHouse, Dockerfile.**
6. **Publisher/consumer RabbitMQ vẫn ở Nest**; Go chưa đọc outbox, chưa có asynq (D13 là quyết định, chưa làm). SP4 (trading), SP5 (flash-sale engine), SP6 (realtime) chưa làm.
7. **Dự án một người**, không có review chéo với đồng nghiệp thật.

## 14. Bản đồ ôn tập

| Mục JD | Đọc kiến thức | Luyện câu hỏi |
|---|---|---|
| Go | [02-kien-thuc-go.md](02-kien-thuc-go.md), [03-so-sanh-go-node-php.md](03-so-sanh-go-node-php.md) | [10-cau-hoi-junior.md](10-cau-hoi-junior.md), [11-cau-hoi-middle.md](11-cau-hoi-middle.md); D-01, D-07 trong [13](13-cau-hoi-du-an-va-hanh-vi.md) |
| Concurrency | [02-kien-thuc-go.md](02-kien-thuc-go.md), [04-concurrency-network-tls.md](04-concurrency-network-tls.md) | [11-cau-hoi-middle.md](11-cau-hoi-middle.md), [12-cau-hoi-senior.md](12-cau-hoi-senior.md); D-15 |
| Lập trình mạng, TLS/mTLS | [04-concurrency-network-tls.md](04-concurrency-network-tls.md) | [11](11-cau-hoi-middle.md), [12](12-cau-hoi-senior.md); D-21 |
| PostgreSQL schema, index, query | [05-postgresql.md](05-postgresql.md) | [10](10-cau-hoi-junior.md), [11](11-cau-hoi-middle.md), [12](12-cau-hoi-senior.md); D-08, D-10, D-11, D-12 |
| Message queue | [06-mq-search.md](06-mq-search.md) | [11](11-cau-hoi-middle.md), [12](12-cau-hoi-senior.md); D-09, D-20 |
| ES / OpenSearch / ClickHouse | [06-mq-search.md](06-mq-search.md) | [11](11-cau-hoi-middle.md), [12](12-cau-hoi-senior.md); D-14, D-17 |
| REST, gRPC | [07-api-auth-owasp.md](07-api-auth-owasp.md) | [10](10-cau-hoi-junior.md), [11](11-cau-hoi-middle.md); D-04, D-05 |
| AuthN, AuthZ, OWASP | [07-api-auth-owasp.md](07-api-auth-owasp.md) | [11](11-cau-hoi-middle.md), [12](12-cau-hoi-senior.md); D-13 |
| Linux, Docker, Git, quy trình | [08-linux-docker-git.md](08-linux-docker-git.md) | [10](10-cau-hoi-junior.md), [11](11-cau-hoi-middle.md); D-15, D-16, D-17 |
| Nhiệm vụ EDR (agent, pipeline, detection, hunting) | [04](04-concurrency-network-tls.md), [06](06-mq-search.md) | [12-cau-hoi-senior.md](12-cau-hoi-senior.md); D-21; tình huống ở [../50-cau-phong-van-backend-vsec.md](../50-cau-phong-van-backend-vsec.md) |
| Hành vi, động lực, câu hỏi ngược | | H-01 đến H-12 trong [13](13-cau-hoi-du-an-va-hanh-vi.md) |
