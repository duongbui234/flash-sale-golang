# Bộ câu hỏi phỏng vấn mức Senior · Backend Engineer EDR Server

File này là tầng sâu nhất của bộ câu hỏi: 42 câu mức Senior cho vị trí Backend Engineer – EDR Server. Senior ở đây nghĩa là: hiểu cơ chế bên trong (runtime, giao thức, storage engine), biết hệ thống hỏng theo kiểu nào, thiết kế được khi có ràng buộc (100k agent, ngân sách 45 giây, PgBouncer transaction mode), và nói thật về giới hạn của chính mình.

Khác với [file 50 tình huống](../50-cau-phong-van-backend-vsec.md) (dạng scenario, "chuyện gì xảy ra, em quyết định gì"), file này hỏi theo hướng **kiến thức sâu + thiết kế hệ thống**: "cơ chế đó chạy thế nào, vỡ ở đâu, nếu tải gấp 10 thì sao". Hai file bổ sung cho nhau; nhiều câu ở đây ghi rõ "xem thêm tình huống số N" để luyện tiếp dạng scenario.

## Cách dùng

1. **Học kiến thức trước.** Mỗi câu có dòng "Ôn thêm" trỏ về file kiến thức trong bộ ([Kiến thức Go](02-kien-thuc-go.md), [Concurrency, network, TLS](04-concurrency-network-tls.md), [PostgreSQL](05-postgresql.md), [MQ và search](06-mq-search.md), [API, auth, OWASP](07-api-auth-owasp.md), [Linux, Docker, Git](08-linux-docker-git.md)). Đọc file kiến thức xong mới luyện câu hỏi.
2. **Tự trả lời thành tiếng trước khi đọc "Trả lời mẫu".** Bấm giờ 2–3 phút. Senior bị chấm ở chỗ có nêu được cơ chế, trade-off và cách kiểm chứng hay không, không phải ở chỗ thuộc định nghĩa.
3. **Luyện ba câu "Hỏi sâu".** Người phỏng vấn Senior gần như luôn đào tiếp: edge case, failure mode, "nếu gấp 10 lần". Câu trả lời mẫu cho phần hỏi sâu ngắn hơn, nhưng là chỗ phân loại ứng viên.
4. **Đọc "Bẫy".** Đó là các lỗi khiến một câu trả lời nghe có vẻ đúng bị đánh tụt hạng.
5. **Giữ đúng ranh giới trung thực.** Dự án flash-sale-golang CHƯA có gRPC/protobuf, TLS/mTLS server, Kafka, ClickHouse, Dockerfile trong repo Go, `-race` trong CI, pprof endpoint, publisher/consumer RabbitMQ trong Go (SP4), SP4/SP5/SP6. Chưa có benchmark Nest vs Go. Các câu thiết kế EDR trong file này là **đề xuất thiết kế dựa trên nghiên cứu**, không phải "em đã làm". Khi có phần tương tự trong dự án, câu mẫu nói rõ "trong dự án flash-sale em đã làm phần tương tự là...". Tiến độ thật: 80/142 route có code Go, 26 route đang ở mode `go` trên dev ([routes.yaml](../../routes.yaml)).
6. **Số liệu.** Mọi con số trong file đều có nguồn trong research notes (thường kèm phiên bản: Go 1.27.5 source, PostgreSQL 16–19 docs, RabbitMQ 4.x, Kafka 4.x, Elasticsearch 9.x). Chỗ nào notes ghi "chưa xác minh", câu mẫu cũng nói ở mức chắc chắn đó. Đừng tự thêm số khi đi phỏng vấn.

## Mục lục theo chủ đề

| Mã | Chủ đề | Câu hỏi |
|---|---|---|
| S-01 | Go runtime | Scheduler GMP chạy thế nào: runq 256, runnext, global 1/61, work stealing, syscall handoff, preemption |
| S-02 | Go runtime | Memory model và happens-before: vì sao code race "chạy được" trên x86 vẫn sai |
| S-03 | Go runtime | GC pacer, GOGC, GOMEMLIMIT trong container và Green Tea |
| S-04 | Go runtime | Stack goroutine lớn lên thế nào và tốn gì |
| S-05 | Go runtime | Bên trong channel, và khi nào channel là công cụ sai |
| S-06 | Go runtime | Truy một regression về latency bằng pprof và trace từ đầu đến cuối |
| S-07 | Go runtime | Generics hay interface: hiệu năng và thiết kế |
| S-08 | Concurrency & resilience | Backpressure end-to-end cho ingest telemetry |
| S-09 | Concurrency & resilience | Load shedding và admission control |
| S-10 | Concurrency & resilience | Retry storm: backoff, jitter, retry budget |
| S-11 | Concurrency & resilience | Ngữ nghĩa circuit breaker: vì sao dự án port opossum thay vì dùng gobreaker |
| S-12 | Concurrency & resilience | Graceful shutdown đúng khi còn việc đang bay |
| S-13 | Network / TLS | Thiết kế lớp kết nối cho 100k agent |
| S-14 | Network / TLS | Enrollment agent và thiết kế PKI |
| S-15 | Network / TLS | Thu hồi một agent bị lộ khi stream đang mở |
| S-16 | Network / TLS | gRPC bidi, WebSocket hay TCP tự viết khi agent sau NAT/proxy |
| S-17 | Network / TLS | HTTP/2 flow control và head-of-line blocking ở tầng TCP |
| S-18 | Network / TLS | TLS 1.3 0-RTT: rủi ro replay và vì sao tắt cho kênh lệnh |
| S-19 | Network / TLS | Trao đổi khoá lai hậu lượng tử trong Go và vấn đề tương thích |
| S-20 | PostgreSQL | Thiết kế schema control plane EDR |
| S-21 | PostgreSQL | Chẩn đoán regression do plan tệ |
| S-22 | PostgreSQL | Lock contention và hot row |
| S-23 | PostgreSQL | Serializable/SSI hay khoá tường minh, và retry |
| S-24 | PostgreSQL | Sự cố XID wraparound và autovacuum |
| S-25 | PostgreSQL | Migration không downtime trên bảng lớn |
| S-26 | PostgreSQL | Connection pooling ở quy mô lớn và deadlock pool |
| S-27 | PostgreSQL | Quản lý partition: bài học NB-015 |
| S-28 | MQ / Search / Storage | Thiết kế pipeline telemetry EDR end-to-end |
| S-29 | MQ / Search / Storage | "Exactly-once" và effectively-once với outbox + inbox |
| S-30 | MQ / Search / Storage | Cửa sổ giữ lock của outbox publisher và phương án CDC |
| S-31 | MQ / Search / Storage | RabbitMQ quorum queue, poison message và replay DLQ quy mô lớn |
| S-32 | MQ / Search / Storage | Thiết kế cụm Elasticsearch cho threat hunting |
| S-33 | MQ / Search / Storage | Chọn Elasticsearch, OpenSearch hay ClickHouse, kể cả giấy phép |
| S-34 | MQ / Search / Storage | Cô lập noisy neighbor trong hệ đa tenant |
| S-35 | API / Security | Thiết kế phân quyền cho console EDR đa tenant |
| S-36 | API / Security | Bảo vệ remote command xuống agent |
| S-37 | API / Security | JWT hay session opaque ở quy mô lớn, và thu hồi |
| S-38 | API / Security | Threat model EDR server theo OWASP Top 10:2025 |
| S-39 | API / Security | An toàn chuỗi cung ứng cho cập nhật agent/rule |
| S-40 | Ops / Process | HA và disaster recovery cho EDR server |
| S-41 | Ops / Process | Chiến lược observability |
| S-42 | Ops / Process | Dẫn dắt một migration rủi ro: bài học strangler của dự án |

---

## Phần 1 · Go runtime internals (S-01 đến S-07)

### S-01. Go runtime · Scheduler GMP chạy thế nào khi có hàng chục nghìn goroutine?

**Ý chính cần nói:**
- G (goroutine), M (OS thread), P (giấy phép chạy mã Go, có GOMAXPROCS cái). M phải giữ P mới chạy được mã Go.
- Mỗi P có run queue cục bộ 256 slot và một slot `runnext`; có run queue toàn cục, cứ 61 tick lập lịch thì ưu tiên lấy từ đó một lần.
- P hết việc thì đi cướp việc (4 lượt); syscall chặn thì sysmon lấy lại P (handoff); I/O mạng đi qua netpoller nên không giữ thread.
- Preemption: sysmon đánh dấu G chạy quá 10ms, từ Go 1.14 preempt bất đồng bộ bằng tín hiệu SIGURG.

**Trả lời mẫu:** Scheduler của Go là M:N. Em hay nói theo ba thực thể: G là goroutine, M là OS thread, P là "processor", một tài nguyên bắt buộc để chạy mã Go; số P bằng GOMAXPROCS. Em đã đọc trong mã nguồn Go 1.27.5: mỗi P có `runq [256]guintptr` là hàng đợi cục bộ dạng mảng vòng, cộng một slot `runnext`. Goroutine vừa được tạo hoặc vừa được đánh thức có thể vào `runnext` để chạy ngay sau G hiện tại, nên cặp producer/consumer qua channel giữ được cache locality. Hàng đợi cục bộ không cần khoá toàn cục; khi đầy thì tràn sang run queue toàn cục. Để G ở hàng toàn cục không bị đói, `findRunnable` kiểm `schedtick%61 == 0` thì lấy từ hàng toàn cục trước.

Khi P hết việc, M chuyển sang "spinning": xem hàng toàn cục, gọi `netpoll(0)` không chặn, rồi đi cướp việc của P khác với `stealTries = 4`, lượt cuối cướp cả timer và `runnext`. Hết đường mới park và gọi `netpoll(delay)` chặn tới khi có việc. Với syscall chặn như đọc file, M mang G vào syscall; sysmon thấy P nằm trong syscall quá một tick (ít nhất 20µs) thì lấy P giao cho M khác, nên các goroutine còn lại vẫn chạy. I/O mạng thì khác hẳn: fd non-blocking đăng ký edge-triggered với epoll một lần, gặp EAGAIN thì G bị park, M đi chạy G khác.

Cuối cùng là preemption: `forcePreemptNS` là 10ms. Trước 1.14, vòng lặp không gọi hàm có thể giữ P mãi và làm treo GC; từ 1.14 runtime gửi SIGURG để preempt bất đồng bộ. Trong dự án em chưa phải tune scheduler, nhưng repo khai `go 1.25.0`, nên khi chạy trong container có CPU limit thì GOMAXPROCS tự theo giới hạn cgroup, đây là điểm em sẽ kiểm đầu tiên khi deploy.

**Hỏi sâu 1:** Vì sao chọn SIGURG, và preemption bất đồng bộ có tác dụng phụ gì?
**Trả lời:** Runtime chọn SIGURG vì tín hiệu "out-of-band data" gần như không ai dùng, ít khả năng đụng handler của ứng dụng (comment trong `signal_unix.go`). Tác dụng phụ release notes 1.14 nêu: syscall chậm có thể bị ngắt và trả `EINTR` thường hơn, nên code gọi syscall thô phải retry `EINTR`. Ngoài ra preemption chỉ áp dụng cho mã Go; luồng đang ở trong cgo thì runtime không ngắt được, nó chỉ handoff P như syscall.

**Hỏi sâu 2:** Server EDR đọc ghi file nhiều (lưu artifact, log cục bộ). Số OS thread sẽ ra sao?
**Trả lời:** Mỗi syscall file chặn giữ một M; P được handoff nên runtime phải tạo M mới để giữ GOMAXPROCS P bận. Nhiều thao tác file song song thì số thread tăng theo. Có trần thread mặc định của `debug.SetMaxThreads`; em nhớ con số 10000 nhưng notes của em chưa xác minh, nên em sẽ nói là "có trần, cần kiểm". Cách làm đúng là giới hạn song song file I/O bằng semaphore và theo dõi metric `/sched/threads:threads` (thêm ở Go 1.26) cùng profile `threadcreate`.

**Hỏi sâu 3:** Trên Kubernetes chỉ đặt CPU request, không đặt limit thì GOMAXPROCS bằng bao nhiêu?
**Trả lời:** Từ Go 1.25, runtime chỉ xét CPU limit (cgroup bandwidth), không xét request. Không có limit thì GOMAXPROCS bằng số core của node, có thể là 32 hay 64 trong khi pod chỉ được chia vài core, dẫn tới nhiều P tranh nhau và GC dùng sai tỉ lệ CPU. Muốn đúng thì đặt limit, hoặc đặt biến môi trường GOMAXPROCS (đặt biến này sẽ tắt cơ chế tự cập nhật). Trước 1.25 người ta dùng `go.uber.org/automaxprocs`.

**Bẫy:** Nói "Go có event loop như Node" hoặc "goroutine được phân phối round-robin". Cũng đừng đọc các con số 256, 61, 4, 10ms như thể chúng là hằng số của ngôn ngữ: đó là chi tiết của bản cài đặt (em trích từ source 1.27.5), có thể đổi giữa các phiên bản.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) mục scheduler; [So sánh Go, Node, PHP](03-so-sanh-go-node-php.md) mục netpoller vs event loop.

### S-02. Go runtime · Memory model: vì sao một đoạn code race "chạy được" trên x86 vẫn là sai?

**Ý chính cần nói:**
- Data race = hai goroutine truy cập cùng vị trí, ít nhất một ghi, không có quan hệ happens-before và không phải atomic.
- Go hứa DRF-SC: chương trình không có race thì chạy như tuần tự nhất quán. Có race thì không có lời hứa nào, kể cả với cấu trúc nhiều word (interface, slice, string, map) có thể hỏng bộ nhớ.
- "Chạy được trên máy em" không chứng minh gì: compiler được phép sắp xếp lại, và CPU khác (ARM64) có mô hình bộ nhớ yếu hơn.
- Công cụ: `go test -race` chỉ bắt race thực sự xảy ra lúc chạy; dự án chưa bật trong CI.

**Trả lời mẫu:** Em lấy ví dụ cờ báo xong kinh điển:

```go
var data int
var done bool

func writer() { data = 42; done = true }

func reader() {
	for !done {
		time.Sleep(time.Millisecond)
	}
	fmt.Println(data) // không có happens-before với data = 42
}
```

Trên laptop x86 đoạn này gần như luôn in 42. Lý do là phần cứng x86 giữ khá chặt thứ tự các lệnh ghi (đây là kiến thức kiến trúc CPU, không nằm trong notes của em), và `time.Sleep` làm compiler phải đọc lại `done` mỗi vòng. Nhưng theo Go memory model, không có cạnh happens-before nào nối `data = 42` với lần đọc `data`, nên compiler được phép đổi thứ tự hai lệnh ghi, và trên CPU thứ tự yếu như ARM64 reader có thể thấy `done == true` mà `data` vẫn là 0. Bỏ `Sleep` đi thì còn tệ hơn: tài liệu memory model nêu đúng ví dụ busy-wait trên cờ `done` có thể không bao giờ kết thúc, vì compiler được phép đọc cờ một lần rồi lặp mãi.

Cách sửa là tạo happens-before: `atomic.Bool` (atomic trong Go là sequentially consistent), đóng một channel (close synchronized-before lần nhận giá trị zero do đóng), hoặc mutex (Unlock trước Lock kế tiếp). Điều em nhấn mạnh với Senior là Go không có "race lành tính": interface là hai word `{tab, data}`, ghi không đồng bộ có thể để lại `tab` của kiểu A với `data` của kiểu B, gọi method là đọc bộ nhớ tuỳ ý.

Trong dự án, em dùng `atomic.Bool` cho cờ `connected` của kết nối RabbitMQ ([mq.go](../../internal/platform/mq/mq.go)) và cờ readiness ([readiness.go](../../internal/platform/lifecycle/readiness.go)), `atomic.Pointer[[]rule]` để hot-reload bảng route khi SIGHUP ([routes.go](../../internal/proxy/routes.go) dòng 92). Điểm em chưa làm và sẽ đề xuất ngay: CI hiện chạy `go test ./... -short` và integration, chưa có `-race` ([ci.yml](../../.github/workflows/ci.yml)).

**Hỏi sâu 1:** Double-checked locking tự viết (kiểm cờ, nếu chưa thì lock rồi khởi tạo) sai ở đâu?
**Trả lời:** Lần đọc cờ ngoài lock không tạo happens-before với các lệnh ghi khởi tạo bên trong lock. Goroutine khác có thể thấy cờ đã bật nhưng đối tượng chưa khởi tạo xong. Memory model dùng chính ví dụ này. Trong Go dùng `sync.Once` hoặc `sync.OnceValue` (1.21): lần gọi `f()` hoàn tất synchronized-before mọi lần `Do` trả về.

**Hỏi sâu 2:** Chạy `-race` không báo gì thì có kết luận được là không có race không?
**Trả lời:** Không. Race detector dựa trên ThreadSanitizer, chỉ bắt race thực sự xảy ra trong lần chạy đó, nên độ phủ phụ thuộc test. Chi phí theo tài liệu: bộ nhớ 5–10 lần, thời gian 2–20 lần, và cần cgo. Em sẽ bật `-race` cho cả unit và integration test trong CI (repo có nhiều goroutine nền: mirror của proxy, ghi search_log, supervisor AMQP), và cân nhắc một canary build `-race` dưới tải giả lập.

**Hỏi sâu 3:** Đọc một `int64` dùng chung không khoá trên máy 64-bit thì "nguyên tử sẵn" rồi, cần gì atomic?
**Trả lời:** Nguyên tử ở mức phần cứng không đồng nghĩa với có happens-before. Không có atomic thì compiler được giữ giá trị trong thanh ghi, gộp hay đổi thứ tự lần đọc, và race detector sẽ báo. Tài liệu race detector có đúng ví dụ int64 không bảo vệ và cách sửa bằng `atomic` hoặc mutex. Từ 1.27, `go fix` còn có modernizer đẩy code sang kiểu `atomic.Int64`, `atomic.Bool`.

**Bẫy:** Lấy "em chạy 1000 lần không lỗi" làm bằng chứng. Hoặc nói "race chỉ làm đọc ra giá trị cũ": với interface/slice/string/map nó có thể làm hỏng bộ nhớ.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) mục memory model và race detector.

### S-03. Go runtime · GC pacer, GOGC và GOMEMLIMIT khi chạy trong container; Green Tea thay đổi gì?

**Ý chính cần nói:**
- GC của Go là mark-sweep đồng thời, không di chuyển object, có write barrier trong pha mark, STW ngắn khi chuyển pha.
- Mục tiêu heap = live heap + (live heap + GC roots) × GOGC/100; GOGC mặc định 100; gấp đôi GOGC thì gấp đôi overhead bộ nhớ và giảm khoảng một nửa CPU cho GC.
- GOMEMLIMIT (1.19) là giới hạn mềm; GC tự chặn khoảng 50% CPU để tránh death spiral; chừa 5–10% headroom dưới memory limit của pod.
- Green Tea bật mặc định từ Go 1.26, giảm 10–40% overhead GC; cờ theo toolchain, không theo dòng `go` trong go.mod.

**Trả lời mẫu:** Pacer của Go quyết định khi nào bắt đầu chu kỳ GC dựa trên mục tiêu heap: live heap cộng (live heap + roots) nhân GOGC/100. Với GOGC=100, live heap 400MB thì heap được phép lên khoảng 800MB trước chu kỳ kế. Trong pha mark, GC lấy khoảng 25% CPU, và goroutine nào cấp phát nhiều bị bắt "assist", tức là tự làm phụ việc mark. Đây là nguồn tail latency mà nhiều người không thấy: request nóng cấp phát nhiều thì chậm hơn đúng lúc GC chạy.

Trong container, vấn đề là GOGC chỉ nhìn tỉ lệ, không biết pod có 1GiB. Live heap 600MB thì mục tiêu 1.2GB là bị OOM kill trước khi GC kịp chạy. GOMEMLIMIT giải chuyện này: đó là giới hạn mềm tính theo `Sys - HeapReleased`, gần sát heap thì GC chạy dày hơn. Nó "mềm" vì nếu live heap thật sự vượt giới hạn, GC không thể thu hồi cái đang dùng; runtime giới hạn GC ở khoảng 50% CPU trong cửa sổ `2*GOMAXPROCS` CPU-giây, nên chương trình chậm tối đa khoảng 2 lần thay vì quay vòng chết. Hướng dẫn GC khuyên chừa 5–10% headroom, và không dùng `GOGC=off` cùng limit khi chia bộ nhớ với tiến trình khác.

Với dịch vụ ingest telemetry, em sẽ đặt GOMEMLIMIT khoảng 90% memory limit, giữ GOGC mặc định, rồi đo bằng `GODEBUG=gctrace=1` và profile `alloc_space` trước khi tối ưu. Về Green Tea: Go 1.25 là experiment, 1.26 bật mặc định với mức giảm 10–40% overhead GC. Bài blog mô tả ý tưởng quét theo span/page để tăng locality bộ nhớ, nhưng em chưa đọc trực tiếp nên chỉ nói ở mức đó. Điểm thực tế: repo khai `go 1.25.0`, nhưng build bằng toolchain 1.26 trở lên thì Green Tea vẫn chạy, vì GOEXPERIMENT tính theo toolchain. Muốn so sánh thì có `GOEXPERIMENT=nogreenteagc`. Dự án chưa có Dockerfile hay manifest đặt GOMEMLIMIT, đó là việc em sẽ thêm khi đóng gói.

**Hỏi sâu 1:** Đã đặt GOMEMLIMIT mà pod vẫn bị OOMKilled (exit 137). Vì sao?
**Trả lời:** Ba khả năng. Một, live heap thật sự vượt limit (rò bộ nhớ hoặc tải tăng), GC không cứu được vì đó là dữ liệu còn sống, và nó còn bị chặn ở 50% CPU. Hai, limit đặt sát 100% memory limit của pod, không chừa phần ngoài runtime quản lý. Ba, bộ nhớ ngoài heap Go như cgo. Cách xử lý: heap profile tìm chỗ giữ bộ nhớ, hạ GOMEMLIMIT, và thêm load shedding để tải tăng không biến thành OOM.

**Hỏi sâu 2:** Tăng GOGC lên 200 hay dùng GOMEMLIMIT với GOGC=off, chọn cái nào?
**Trả lời:** GOGC=200 đổi gấp đôi overhead bộ nhớ lấy khoảng một nửa CPU GC, đúng với mọi kích thước heap. GOGC=off cộng GOMEMLIMIT nghĩa là chỉ GC khi gần limit: tiết kiệm CPU nhất khi heap nhỏ, nhưng chỉ an toàn khi tiến trình độc chiếm bộ nhớ của container, và khi live heap tiến gần limit thì GC chạy liên tục. Em chọn mặc định + GOMEMLIMIT, rồi chỉ chỉnh GOGC khi profile cho thấy GC là nút cổ chai.

**Hỏi sâu 3:** GC chiếm 25% CPU trong pha mark. Nếu GOMAXPROCS sai thì sao?
**Trả lời:** Tỉ lệ đó tính theo GOMAXPROCS. Nếu GOMAXPROCS bằng số core node (64) trong khi pod chỉ được 2 core, worker GC sẽ tranh CPU với ứng dụng và bị CFS throttling, tail latency tăng vọt. Go 1.25 đã tự đặt GOMAXPROCS theo CPU limit, nhưng chỉ khi có limit. Đây là lý do em kiểm cả hai biến cùng lúc.

**Bẫy:** Nói "GOMEMLIMIT là giới hạn cứng, vượt là panic", hoặc "Go GC là generational/compacting". Go GC không di chuyển object.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) mục GC; [Linux, Docker, Git](08-linux-docker-git.md) mục container và OOM.

### S-04. Go runtime · Stack của goroutine lớn lên thế nào, và cái giá là gì?

**Ý chính cần nói:**
- Goroutine bắt đầu với stack 2KB (`stackMin = 2048`). Prologue của hàm kiểm còn đủ stack không; thiếu thì cấp vùng mới gấp đôi và copy toàn bộ stack sang (contiguous stack, từ Go 1.4).
- Chi phí copy tỉ lệ với phần stack đang dùng, khấu hao tốt, nhưng goroutine ngắn sống có chuỗi gọi sâu sẽ trả lại chi phí đó mỗi lần được tạo.
- Vì stack di chuyển được nên con trỏ vào stack bị ràng buộc (escape analysis); tràn stack là fatal, không recover được.
- Ý nghĩa với 100k kết nối: bộ nhớ thực theo kích thước stack sau khi lớn, không phải 2KB.

**Trả lời mẫu:** Mỗi goroutine bắt đầu với 2KB stack, so với thread OS thường có stack mặc định cỡ 8MB vùng ảo trên Linux. Đó là lý do tạo hàng trăm nghìn goroutine là khả thi. Stack không cố định: ở đầu mỗi hàm (trừ hàm lá nhỏ được đánh dấu), compiler chèn đoạn so con trỏ stack với ngưỡng guard; thiếu chỗ thì runtime cấp một vùng gấp đôi, copy toàn bộ khung đang dùng sang, sửa các con trỏ trỏ vào chính stack đó, rồi chạy tiếp. Go 1.4 chuyển sang mô hình liền khối này thay cho segmented stack cũ, vì segmented stack bị vấn đề "hot split": một vòng lặp gọi hàm ngay ranh giới segment sẽ cấp và giải phóng segment liên tục.

Cái giá có ba phần. Thứ nhất, chi phí copy O(kích thước stack), khấu hao kiểu slice append nên trung bình rẻ. Thứ hai, với mẫu "mỗi event một goroutine mới" mà mỗi goroutine gọi sâu (parse JSON lồng, gọi qua nhiều lớp middleware), lần nào cũng đi lại chuỗi 2KB → 4KB → 8KB... Worker pool tái dùng goroutine đã có stack lớn sẽ tránh được. Thứ ba, vì stack có thể di chuyển, compiler phải đưa lên heap những biến có địa chỉ sống lâu hơn khung hàm, và cgo không được giữ con trỏ vào stack Go.

Với EDR, em ước lượng bộ nhớ kết nối bằng kích thước thực: 100k goroutine nhân 2KB tối thiểu đã là khoảng 200MB, còn thực tế stack lớn lên vài KB sau khi chạy qua TLS, HTTP/2, decode protobuf. Notes nghiên cứu của em không có số chính thức về bộ nhớ mỗi kết nối, nên em sẽ đo bằng load test chứ không hứa số. Trong dự án flash-sale, phần gần nhất là `platform/jsbody` đọc thân JSON có giới hạn độ sâu giống Node và có fuzz test trong CI: giới hạn độ sâu chính là cách chặn input đối kháng đẩy đệ quy sâu.

**Hỏi sâu 1:** Tràn stack trong Go có recover được không?
**Trả lời:** Không. Vượt trần stack (đặt bằng `debug.SetMaxStack`) là fatal error giết cả tiến trình, `recover` không bắt được. Vì vậy với input không tin cậy như payload từ agent hay JSON từ client, phải giới hạn độ sâu đệ quy ngay khi parse, chứ không trông vào middleware recover.

**Hỏi sâu 2:** Làm sao biết stack growth đang tốn CPU?
**Trả lời:** CPU profile sẽ hiện `runtime.morestack`, `runtime.newstack`, `runtime.copystack` ở vị trí đáng kể. Cách sửa: tái dùng goroutine bằng worker pool, giảm độ sâu đệ quy, tránh mảng lớn trên stack. Đo lại bằng benchmark (`b.Loop` từ 1.24) trước và sau.

**Hỏi sâu 3:** Stack lớn lên rồi có co lại không? 100k goroutine từng xử lý một message lớn có giữ bộ nhớ mãi không?
**Trả lời:** Runtime có cơ chế co stack trong lúc GC khi thấy goroutine dùng ít hơn nhiều so với vùng đã cấp. Chi tiết ngưỡng em không có trong notes nên không nói số. Điều chắc chắn là goroutine kết thúc thì stack được trả lại; vấn đề thật với kết nối sống lâu thường nằm ở buffer (bufio, TLS, HTTP/2) giữ theo kết nối, nên em ưu tiên đo heap profile theo kết nối trước.

**Bẫy:** Nói "goroutine luôn tốn 2KB" khi ước lượng dung lượng, hoặc nhầm stack growth với heap allocation.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) mục stack và escape analysis.

### S-05. Go runtime · Bên trong channel có gì, và khi nào channel là công cụ sai?

**Ý chính cần nói:**
- `hchan` gồm bộ đệm vòng (`buf`, `sendx`, `recvx`, `qcount`), cờ `closed`, hai hàng chờ `recvq`/`sendq` (sudog) và một `lock mutex`. Mọi thao tác đều lấy khoá.
- Unbuffered là điểm hẹn đồng bộ; buffered là hàng đợi C phần tử; `select` chọn ngẫu nhiên đều giữa các case sẵn sàng.
- Channel đúng cho chuyển quyền sở hữu và báo tín hiệu; sai cho bảo vệ state dùng chung, broadcast lặp lại, fan-in cường độ cao từng item.
- Leak kinh điển: return sớm làm bên gửi kẹt mãi trên channel unbuffered; Go 1.27 có profile `goroutineleak` GA.

**Trả lời mẫu:** Theo `runtime/chan.go`, một channel là struct `hchan` có bộ đệm vòng, vị trí gửi/nhận, số phần tử, cờ đóng, hai hàng chờ goroutine dạng sudog, và một mutex. Nghĩa là channel về bản chất là hàng đợi có khoá cộng cơ chế park/unpark goroutine. Khi đã có bên nhận đang chờ, bên gửi trao giá trị cho nó và đánh thức, goroutine được đánh thức có thể vào `runnext` của P. Với `select`, runtime xáo thứ tự case bằng `cheaprandn`, nên nhiều case cùng sẵn sàng thì chọn ngẫu nhiên đều. Về memory model, lần nhận thứ k từ channel dung lượng C synchronized-before lần gửi thứ k+C hoàn tất, đó là cơ sở của semaphore bằng buffered channel.

Từ cơ chế đó suy ra khi nào channel sai. Một, bảo vệ state dùng chung như bộ đếm, map, con trỏ cấu hình: mutex hoặc atomic rẻ và rõ hơn. Trong dự án em dùng `sync.Mutex` chỉ để tráo con trỏ kết nối AMQP, `atomic.Bool` cho cờ kết nối ([mq.go](../../internal/platform/mq/mq.go)), và `atomic.Pointer` cho bảng route ([routes.go](../../internal/proxy/routes.go)). Hai, broadcast nhiều lần: close chỉ dùng được một lần. Bộ đếm `boDemViec` trong [search_log.go](../../internal/search/search_log.go) (dòng 114–165) là ví dụ lai: mutex giữ số đếm, channel `het` bị đóng làm tín hiệu broadcast khi về 0, và tạo channel mới mỗi lần số đếm rời 0. Ba, pipeline cường độ cao gửi từng event một: mỗi item là một lần lấy khoá và có thể một lần park/unpark; gửi theo lô (`[]Event`) giảm chi phí đó đáng kể. Bốn, hàng đợi không giới hạn: channel buffer lớn chỉ đẩy vấn đề backpressure ra sau.

**Hỏi sâu 1:** Kể một goroutine leak do channel và cách phát hiện.
**Trả lời:** Hàm tạo goroutine gửi kết quả vào channel unbuffered, rồi `select` với `time.After` và return sớm khi timeout: goroutine kia kẹt mãi ở lệnh gửi. Sửa bằng buffer 1 hoặc truyền ctx để goroutine tự thoát. Phát hiện bằng pprof goroutine (đếm tăng dần cùng stack giống nhau), và từ Go 1.27 có `/debug/pprof/goroutineleak` dựa trên khả năng GC với tới, có thể bỏ sót leak giữ qua biến toàn cục. Proxy của dự án chặn loại leak này bằng `mirrorTimeout` 10s cho mỗi lần mirror ([proxy.go](../../internal/proxy/proxy.go)).

**Hỏi sâu 2:** Channel nil và channel đã đóng hành xử thế nào trong `select`?
**Trả lời:** Gửi/nhận trên nil chặn mãi, nên gán nil cho một channel là cách "tắt" một nhánh select. Channel đã đóng thì nhánh nhận luôn sẵn sàng và trả zero value, nên nếu không kiểm `v, ok := <-ch` sẽ thành vòng lặp bận. Gửi vào hoặc đóng lại channel đã đóng là panic; đóng channel nil cũng panic.

**Hỏi sâu 3:** Làm sao chứng minh một channel đang là điểm nghẽn?
**Trả lời:** Bật block profile và mutex profile (phải đặt `runtime.SetBlockProfileRate` và `SetMutexProfileFraction`, mặc định tắt), xem thời gian chờ ở `chansend`/`chanrecv`. `runtime/trace` cho thấy goroutine bị chặn trên channel bao lâu. Rồi thử gửi theo lô hoặc chia shard theo key và so benchmark.

**Bẫy:** Nhắc nguyên câu "share memory by communicating" như quy tắc tuyệt đối. Senior phải nói được khi nào mutex đúng hơn.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) mục channel, select và sync.

### S-06. Go runtime · p99 của một API tăng gấp đôi sau một lần deploy. Em truy bằng pprof và trace thế nào?

**Ý chính cần nói:**
- Xác nhận bằng metric (histogram theo route), khoanh commit; tái hiện bằng load test trước khi đoán.
- CPU profile so sánh trước và sau; heap `alloc_space` cho áp lực GC; `gctrace`; block/mutex profile (phải bật tỉ lệ); goroutine profile cho ùn ứ.
- p99 cao mà CPU profile phẳng thì là thời gian chờ (off-CPU): dùng `runtime/trace`, FlightRecorder (1.25), và tracing/pg_stat_statements cho phần DB.
- pprof chỉ mở trên listener nội bộ; dự án hiện chưa có pprof, đây là việc em sẽ thêm.

**Trả lời mẫu:** Em đi theo bốn bước. Bước một, xác nhận và khoanh vùng: metric histogram theo route cho biết route nào, từ thời điểm deploy nào, p50 có đổi không hay chỉ đuôi. Dự án có Prometheus client_golang trong [obs.go](../../internal/platform/obs/obs.go), nên đây là nơi đầu tiên em nhìn. Bước hai, tái hiện bằng load test trên cùng cấu hình, vì profile chỉ có ý nghĩa khi đo đúng triệu chứng.

Bước ba, profile. CPU profile 30 giây cho bản cũ và bản mới rồi so sánh: hàm nào tăng tỉ trọng. Nếu thấy `runtime.mallocgc`, `gcBgMarkWorker` hay assist tăng, em chuyển sang heap profile góc nhìn `alloc_space` (hướng dẫn GC nói đây là góc nhìn hữu ích nhất để giảm chi phí GC) và bật `GODEBUG=gctrace=1` để xem tần suất chu kỳ. Nếu CPU profile gần như không đổi mà p99 vẫn tăng, thời gian đang đi vào chờ: khoá, channel, GC assist, chờ được lập lịch, hoặc I/O. Block và mutex profile phải bật tỉ lệ lấy mẫu mới có dữ liệu. `runtime/trace` cho thấy từng goroutine chờ cái gì; từ Go 1.25 có `trace.FlightRecorder` giữ trace trong ring buffer và chỉ ghi ra khi gặp request chậm, rất hợp để bắt đuôi p99 trên production. Phần thời gian nằm trong PostgreSQL thì pprof không thấy, em dùng pg_stat_statements và `EXPLAIN (ANALYZE, BUFFERS)`.

Bước bốn, khoanh commit bằng `git bisect run` với một benchmark, sửa, đo lại cùng điều kiện. Về an toàn: `import _ "net/http/pprof"` tự đăng ký vào `DefaultServeMux`, nên em sẽ mở trên mux riêng nghe `127.0.0.1:6060`; với sản phẩm bảo mật, endpoint đó lộ stack và bộ nhớ. Dự án flash-sale hiện chưa có pprof endpoint; em nói thẳng điều đó và coi đây là việc nên làm trước khi đo tải thật.

**Hỏi sâu 1:** Regression chỉ xuất hiện sau khi nâng phiên bản Go. Em cô lập thế nào?
**Trả lời:** Một số hành vi đi theo dòng `go` trong go.mod qua cơ chế GODEBUG (từ 1.21), một số đi theo toolchain như Green Tea. Em đọc release notes, thử tắt từng thay đổi bằng GODEBUG hoặc `GOEXPERIMENT=nogreenteagc`, giữ nguyên code, đo lại. Nếu một cờ làm biến mất regression thì đã cô lập được, sau đó mới tìm cách sửa gốc.

**Hỏi sâu 2:** Bật block profile trên production có an toàn không?
**Trả lời:** Tỉ lệ 1 (ghi mọi sự kiện chặn) tốn kém, nên em đặt tỉ lệ lấy mẫu thấp và chỉ bật trong khoảng điều tra. CPU profile là lấy mẫu nên chi phí thấp hơn. Notes của em không có con số overhead chính thức, nên em đo trên canary trước.

**Hỏi sâu 3:** Trace cho thấy nhiều goroutine "runnable" nhưng chờ lâu mới chạy. Nguyên nhân?
**Trả lời:** Thiếu P so với lượng việc: GOMAXPROCS quá thấp, CPU bị throttle bởi cgroup, hoặc có goroutine CPU nặng (dù preemption 10ms vẫn chia lượt). Em kiểm CPU limit của pod, metric `/sched/goroutines` (1.26) và CFS throttling, rồi mới tính chuyện tối ưu code.

**Bẫy:** Đề xuất "thêm cache" hoặc "tăng pool" trước khi có profile. Hoặc mở pprof trên cổng public.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) mục công cụ (pprof, trace); [API, auth, OWASP](07-api-auth-owasp.md) mục A02 Misconfiguration.

### S-07. Go runtime · Generics hay interface: khác nhau thế nào về hiệu năng và thiết kế?

**Ý chính cần nói:**
- Interface: gọi method qua bảng `itab` (dynamic dispatch), thường chặn inline, giá trị gán vào interface hay phải lên heap.
- Generics: theo design doc của Go, bản cài đặt dùng "GC shape stenciling + dictionary"; các kiểu con trỏ chia chung một bản code, nên gọi method trên type parameter không chắc nhanh hơn interface. Điểm này em lấy từ design doc, không có trong notes nghiên cứu.
- Thiết kế: generics cho thuật toán và container an toàn kiểu; interface cho hành vi và ranh giới module (seam).
- Go 1.27 có generic method, nhưng method có type parameter không implement được method của interface.

**Trả lời mẫu:** Về runtime, interface có method là hai word `{tab *itab, data unsafe.Pointer}`. Gọi method là tra hàm trong `itab` rồi gọi gián tiếp, compiler thường không inline được, và đưa một giá trị không phải con trỏ vào interface hay làm nó escape lên heap. Generics khác về mục đích: viết một lần cho nhiều kiểu mà vẫn kiểm kiểu lúc biên dịch. Về cách cài đặt, theo design doc từ Go 1.18 thì compiler sinh một bản code cho mỗi "GC shape" và truyền thêm một dictionary; mọi kiểu con trỏ có chung shape, nên `func F[T Stringer](x T)` với T là con trỏ vẫn gọi `String()` qua dictionary, chi phí tương tự interface. Với kiểu giá trị như `int`, `float64` thì được bản code riêng, nên container và thuật toán trên kiểu số mới là nơi generics nhanh rõ. Em không có số đo chính thức trong notes, nên khi cần em đo bằng benchmark và xem escape bằng `-gcflags=-m`.

Về thiết kế, em dùng generics khi có thuật toán lặp lại theo kiểu dữ liệu. Trong dự án có `DecodeStrict[T any]` đọc thân JSON vào DTO bất kỳ ([decode.go](../../internal/platform/httpx/decode.go) dòng 59), `giaTriHoac[T any]` trong feature flag ([service.go](../../internal/featureflag/service.go) dòng 159), và `tra[T any]` ghi response trong handler product. Em dùng interface khi cần cắt phụ thuộc giữa module: ví dụ middleware `Drain` chỉ nhận interface `Drainer{Add, Done}` chứ không import package lifecycle ([middleware/drain.go](../../internal/platform/middleware/drain.go)), nên hai package không biết nhau và test dễ thay bằng đối tượng giả.

Go đang mở rộng generics dần: 1.24 có generic type alias, 1.26 cho constraint tự tham chiếu, 1.27 có generic method. Nhưng generic method không implement được method của interface, nên không thể dùng nó để thay đổi thiết kế xoay quanh interface.

**Hỏi sâu 1:** Vậy khi nào em tránh generics?
**Trả lời:** Khi nó chỉ thay một interface bằng một type parameter mà không có lợi ích kiểm kiểu hay hiệu năng đo được, code khó đọc hơn mà không được gì. Khi API công khai cần ổn định, vì đổi constraint là breaking change. Và khi chỉ có một hai kiểu dùng thật.

**Hỏi sâu 2:** Một hot path decode telemetry gọi qua interface `Decoder`. Em có đổi sang generics để nhanh hơn không?
**Trả lời:** Chưa đổi khi chưa có profile. Nếu profile cho thấy dispatch hoặc allocation do boxing đáng kể, em thử ba hướng và đo: devirtualize bằng kiểu cụ thể ở hot path, generics với kiểu giá trị, hoặc PGO (GA từ 1.21, cải thiện 2–7% theo release notes) giúp compiler devirtualize các lời gọi nóng.

**Hỏi sâu 3:** `comparable` và `cmp.Ordered` khác nhau thế nào?
**Trả lời:** `comparable` là các kiểu so sánh được bằng `==`, dùng làm key map. `cmp.Ordered` (1.21) là các kiểu có thứ tự `<`, dùng cho sort, min, max. Một struct có thể comparable mà không ordered.

**Bẫy:** Khẳng định "generics luôn nhanh hơn interface vì monomorphization như C++/Rust". Go không monomorphize hoàn toàn.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md) mục interface và generics.

---

## Phần 2 · Concurrency và resilience (S-08 đến S-12)

### S-08. Concurrency · Thiết kế backpressure end-to-end cho luồng ingest telemetry từ agent

**Ý chính cần nói:**
- Backpressure là truyền tín hiệu "chậm lại" ngược về nguồn, thay vì xếp hàng vô hạn. Phải có ở mọi tầng, tầng nào thiếu thì bộ nhớ phình ở đó.
- Chuỗi đề xuất: buffer đĩa ở agent → flow control HTTP/2 → giới hạn batch đang xử lý mỗi agent → hàng đợi có giới hạn trước khi ghi log bền → consumer lag là đệm có kiểm soát.
- Chỉ ACK cho agent sau khi ghi bền; khi phía sau chậm thì trả `Unavailable`/`RESOURCE_EXHAUSTED` để agent lùi lại.
- Ưu tiên: alert không bao giờ bị bỏ; telemetry thường có thể lấy mẫu hoặc bỏ khi buffer agent tràn, nhưng phải đếm.

**Trả lời mẫu:** Em coi backpressure là một chuỗi, và chỉ cần một mắt xích dùng hàng đợi không giới hạn là cả chuỗi vô nghĩa. Đây là thiết kế em đề xuất cho EDR (dự án hiện chưa có phần này). Ở agent: event ghi vào ring buffer trên đĩa có giới hạn, mỗi event có sequence tăng dần và event_id; agent chỉ xoá khỏi buffer khi nhận ACK `UpToSeq`. Trên dây: gRPC chạy trên HTTP/2, có flow control theo stream và theo kết nối bằng WINDOW_UPDATE. Server đọc chậm thì cửa sổ cạn và `Send` phía agent tự chặn, đó là backpressure miễn phí. Ở gateway: mỗi agent chỉ được một số batch đang xử lý; goroutine nhận đẩy vào worker pool qua channel có buffer cố định.

```go
select {
case jobs <- batch: // còn chỗ
case <-ctx.Done():
	return ctx.Err()
default:
	return status.Error(codes.ResourceExhausted, "ingest busy") // agent giữ trong buffer đĩa, retry có jitter
}
```

Sau gateway là log bền (Kafka hoặc RabbitMQ Stream). Đây là chỗ hấp thụ đợt bùng: Elasticsearch chậm thì consumer lag tăng chứ không mất dữ liệu, và lag có SLO, có cảnh báo. Consumer dùng worker pool cố định và bulk theo kích thước hoặc thời gian. Chỉ commit offset sau khi bulk thành công. Gateway chỉ ACK cho agent sau khi producer nhận xác nhận ghi bền, nên ngữ nghĩa là at-least-once, trùng lặp xử lý bằng event_id.

Trong dự án flash-sale, phần gần nhất em đã làm là giới hạn tài nguyên cho việc nền của proxy: mỗi lần mirror có `mirrorTimeout` 10s và thân request chỉ buffer tối đa 1MiB (`maxMirrorBodyBytes`) trong [proxy.go](../../internal/proxy/proxy.go). Em cũng tự nhận một điểm chưa chặt: ghi `search_log` tạo một goroutine mỗi request ([search_log.go](../../internal/search/search_log.go)), có hạn thời gian nhưng không có trần số lượng; nó chỉ bị chặn gián tiếp bởi số request đồng thời và pool 30 kết nối.

**Hỏi sâu 1:** Khi buffer đĩa của agent đầy thì chặn hay bỏ?
**Trả lời:** Agent không được chặn tiến trình giám sát của chính nó, nên phải bỏ, nhưng bỏ có chính sách: giữ alert và event bảo mật mức cao, bỏ telemetry ít giá trị trước, ghi bộ đếm "đã bỏ" và gửi lên khi kết nối lại để server biết có khoảng mù. osquery là ví dụ thật: logger endpoint không phản hồi thì buffer trong RocksDB, tràn thì bỏ log.

**Hỏi sâu 2:** Tải tăng gấp 10 trong vài phút (sự cố lan rộng làm mọi agent bắn event). Hệ thống phản ứng thế nào?
**Trả lời:** Tầng đầu tiên chịu là gateway: CPU và in-flight tăng, nó bắt đầu trả `RESOURCE_EXHAUSTED`, agent lùi lại và giữ buffer. Log bền nhận phần đã vào, consumer lag tăng. Scale consumer chỉ giúp tới số partition, nên số partition phải chọn dư từ đầu. Điều em không làm là tăng buffer trong bộ nhớ của gateway: chỉ đổi lỗi rõ ràng thành OOM.

**Hỏi sâu 3:** Vì sao không dùng channel buffer thật lớn cho "an toàn"?
**Trả lời:** Buffer lớn làm tăng độ trễ và che giấu quá tải đến khi bộ nhớ hết. Little's law cho thấy hàng đợi dài nghĩa là thời gian chờ dài. Buffer nên đủ để hấp thụ dao động ngắn, còn quá tải kéo dài phải được báo ngược về nguồn.

**Bẫy:** Chỉ nói "dùng Kafka là có backpressure". Kafka là đệm bền, không tự báo ngược cho agent; vẫn cần giới hạn ở gateway.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục backpressure; [MQ và search](06-mq-search.md) mục pipeline EDR. Tình huống liên quan: câu 41 và 44 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-09. Concurrency · Load shedding và admission control khác rate limit ở đâu?

**Ý chính cần nói:**
- Rate limit giới hạn theo chủ thể và thời gian (công bằng giữa client); admission control giới hạn theo năng lực của chính server (bảo vệ hệ thống).
- Shed sớm và rẻ: từ chối trước khi parse body hay mở transaction; trả 503/429 kèm `Retry-After`.
- Thứ tự khi quá tải: shed sớm > xếp hàng có giới hạn và có hạn chót > timeout. Xếp hàng vô hạn = latency tăng rồi OOM.
- Phân lớp ưu tiên: đăng nhập, alert, lệnh khẩn quan trọng hơn tìm kiếm hay telemetry thường.

**Trả lời mẫu:** Em phân biệt hai câu hỏi. Rate limit trả lời "client này có đang gửi quá phần của nó không"; admission control trả lời "server có đang nhận quá sức không". Một server có thể bị sập mà không client nào vượt rate limit, chỉ cần đủ nhiều client hợp lệ cùng lúc. Vì vậy cần cả hai.

Admission control đơn giản nhất là giới hạn đồng thời bằng semaphore và từ chối ngay khi đầy:

```go
func limit(max int, next http.Handler) http.Handler {
	sem := make(chan struct{}, max)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Retry-After", "1")
			http.Error(w, "overloaded", http.StatusServiceUnavailable)
		}
	})
}
```

Điểm Senior là đặt giới hạn theo tài nguyên thật phía sau. Trong dự án, pgxpool có `MaxConns` 30 ([pool.go](../../internal/platform/pg/pool.go) dòng 77) là một giới hạn ngầm: quá 30 truy vấn đồng thời thì request xếp hàng chờ kết nối. Nếu hàng chờ đó không có hạn, latency tăng dần rồi timeout dây chuyền. Em muốn hàng chờ có hạn chót: request nào đã quá deadline của client thì bỏ luôn, không chạy vô ích. Ưu tiên thì chia làn: một semaphore riêng cho đăng nhập và lệnh quản trị, một cho tìm kiếm, để tìm kiếm quá tải không ăn hết kết nối của đăng nhập (đúng trade-off ở câu 31 trong file 50 tình huống).

Về rate limit, dự án có hai cơ chế dùng chung Redis với Nest: sliding window bằng ZSET và token bucket bằng script Lua ([ratelimit.go](../../internal/platform/ratelimit/ratelimit.go), [token_bucket.lua](../../internal/platform/ratelimit/token_bucket.lua)). Một chi tiết quan trọng em giữ nguyên từ Nest: khi Redis lỗi, limiter cho qua (fail-open, comment trong `ratelimit.go` khoảng dòng 106–137). Đó là quyết định có chủ đích về tính sẵn sàng, nhưng nó nghĩa là khi Redis chập chờn thì lớp bảo vệ này biến mất, nên admission control tại chỗ càng cần.

**Hỏi sâu 1:** Redis chết thì limiter nên fail-open hay fail-closed?
**Trả lời:** Tuỳ route. Với đăng nhập (chống brute force), fail-closed hoặc chuyển sang limiter cục bộ trong tiến trình an toàn hơn. Với đọc công khai, fail-open giữ dịch vụ. Em không chọn một chính sách cho mọi route; em ghi rõ theo nhóm và có metric khi limiter đang ở chế độ suy giảm. Câu 39 trong file 50 tình huống luyện đúng quyết định này.

**Hỏi sâu 2:** 429 hay 503?
**Trả lời:** 429 Too Many Requests khi lỗi do client gửi quá phần của nó. 503 Service Unavailable khi server quá tải, không phải lỗi của client. Cả hai kèm `Retry-After`. Với agent, mã gRPC tương ứng là `RESOURCE_EXHAUSTED` hoặc `UNAVAILABLE`, và agent phải hiểu đó là tín hiệu lùi lại có jitter.

**Hỏi sâu 3:** Giới hạn cố định (ví dụ 200) lấy từ đâu ra? Tải thay đổi thì sao?
**Trả lời:** Ban đầu từ load test: tăng đồng thời đến khi latency bắt đầu gãy, lấy dưới điểm đó. Lâu dài có thể dùng giới hạn thích nghi dựa trên latency đo được. Em biết hướng đó nhưng chưa làm thật, nên em sẽ bắt đầu bằng giới hạn tĩnh có metric, rồi mới tối ưu.

**Bẫy:** Coi rate limit theo IP là đủ chống quá tải, hoặc đặt giới hạn mà không đo.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục rate limit, load shedding.

### S-10. Concurrency · Retry storm hình thành thế nào và em chặn nó ra sao?

**Ý chính cần nói:**
- Retry nhân lên qua các tầng: 3 tầng, mỗi tầng 3 lần thử, là tới 27 lần tải lên tầng cuối đúng lúc nó yếu nhất.
- Exponential backoff + full jitter: `sleep = random(0, min(cap, base*2^attempt))` theo bài của AWS.
- Retry budget: retry không được vượt một tỉ lệ nhỏ của traffic gốc; retry ở đúng một tầng; tôn trọng deadline và `Retry-After`.
- Chỉ retry thao tác idempotent hoặc có Idempotency-Key; reconnect của 100k agent sau khi server restart cũng là retry storm.

**Trả lời mẫu:** Retry storm xảy ra khi một dịch vụ chậm đi, client timeout và gửi lại, tải tăng thêm, dịch vụ chậm hơn nữa: một vòng phản hồi dương. Nó tệ nhất khi mỗi tầng tự retry: gateway retry 3 lần gọi service, service retry 3 lần gọi DB, DB nhận tới 9 lần tải. Em chặn bằng bốn lớp. Một, backoff có jitter. Bài của Marc Brooker trên AWS Architecture Blog cho thấy full jitter giảm va chạm so với backoff không jitter, vì các client không còn đồng bộ thời điểm gửi lại:

```go
func backoff(attempt int, base, max time.Duration) time.Duration {
	d := base << attempt
	if d <= 0 || d > max { // chặn tràn số và trần
		d = max
	}
	return time.Duration(rand.Int64N(int64(d))) // math/rand/v2, an toàn đồng thời
}
```

Hai, retry budget: em chỉ cho retry khi tỉ lệ retry trên request gốc trong cửa sổ gần đây còn dưới một ngưỡng nhỏ; vượt thì fail ngay. Khi hệ thống khoẻ, budget gần như không bị dùng; khi hệ thống yếu, budget cạn và retry tự tắt. Ba, chỉ một tầng retry (thường là tầng gần client nhất), các tầng trong fail nhanh, và không retry quá deadline của request gốc. Bốn, circuit breaker để ngừng gọi hẳn khi tỉ lệ lỗi cao (câu S-11).

Retry còn phải an toàn về nghiệp vụ. Dự án có Idempotency-Key kiểu Stripe cho route ghi review ([idempotency.go](../../internal/platform/idempotency/idempotency.go)): claim bằng `INSERT ... ON CONFLICT DO NOTHING` trong transaction, hash request khác thì 422, đang chạy (khoá dưới 30s) thì 409, đã xong thì phát lại response đã lưu, TTL 24 giờ. Nhờ vậy client retry POST không tạo bản ghi trùng.

Một điểm em tự nhận cần sửa: supervisor kết nối RabbitMQ dial lại mỗi 2 giây cố định, không backoff, không jitter (`defaultReconnectInterval` trong [mq.go](../../internal/platform/mq/mq.go)). Một kết nối thì không sao, nhưng 50 pod cùng mất broker sẽ cùng dial lại đúng nhịp. Với 100k agent sau khi gateway restart thì đây là chuyện sống còn: agent phải có độ trễ ban đầu ngẫu nhiên cộng backoff có jitter.

**Hỏi sâu 1:** Retry một POST "tạo lệnh cô lập máy" có an toàn không?
**Trả lời:** Chỉ khi có khoá idempotency: client sinh `command_id` (UUIDv7) trước khi gửi, server có ràng buộc UNIQUE trên khoá đó, lần gửi lại trả về lệnh đã tạo. Agent cũng phải dedup theo `command_id`, vì đường xuống agent cũng là at-least-once.

**Hỏi sâu 2:** Idempotency-Key của dự án có khoá 30 giây. Request chạy 45 giây thì sao?
**Trả lời:** Sau 30 giây, request thứ hai cùng key coi khoá là cũ và chiếm lại, nên có thể có hai lần thực thi đồng thời. Hướng sửa là gia hạn khoá (heartbeat) khi request còn sống, hoặc đặt deadline xử lý ngắn hơn cửa sổ khoá. Câu 21 trong file 50 tình huống đào đúng trường hợp này.

**Hỏi sâu 3:** Server có nên gợi ý thời điểm retry không?
**Trả lời:** Có: `Retry-After` với HTTP 429/503, hoặc trong gRPC có thể kèm thông tin retry trong status. Client tôn trọng giá trị đó nhưng vẫn cộng jitter. gRPC-Go còn cho khai báo retry policy trong service config (maxAttempts, initialBackoff, maxBackoff, backoffMultiplier, retryableStatusCodes) để thống nhất hành vi thay vì mỗi chỗ tự viết vòng lặp.

**Bẫy:** Backoff không jitter ("cứ gấp đôi") vẫn đồng bộ hoá client. Hoặc retry ở mọi tầng "cho chắc".
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục retry, backoff, idempotency.

### S-11. Resilience · Ngữ nghĩa circuit breaker. Vì sao dự án tự port máy trạng thái của opossum thay vì dùng gobreaker?

**Ý chính cần nói:**
- Ba trạng thái: CLOSED (cho qua, đếm lỗi), OPEN (từ chối ngay), HALF_OPEN (cho một lượt thử). Chi tiết quan trọng là cửa sổ đếm và luật mở.
- Dự án port opossum 8.5.0 (thư viện Nest dùng) với luật R1–R9: cửa sổ lăn theo bucket, ngưỡng số lượt, ngưỡng phần trăm so nghiêm, số đếm không reset khi đổi trạng thái.
- gobreaker và hystrix-go reset số đếm khi đổi trạng thái hoặc đếm theo generation, nên không tái tạo được thời điểm mở của Nest, trong khi hai backend dùng chung Elasticsearch.
- Bài học NB-010: đếm cả lỗi 4xx do input là biến breaker thành vector DoS.

**Trả lời mẫu:** Breaker của dự án nằm ở [breaker.go](../../internal/platform/breaker/breaker.go), bọc lời gọi Elasticsearch của `GET /search`. Khi breaker mở hoặc ES lỗi, service chuyển sang full-text search của PostgreSQL và đánh dấu kết quả là degraded. Comment đầu file ghi chín luật em port từ opossum 8.5.0. Mấy luật đáng nói: mỗi lần gọi tăng bộ đếm ngay cả khi OPEN (R1); hết timeout thì tính là failure và context của lời gọi bị huỷ ngay để client ES không gửi thêm (R3, khác Nest, đăng ký là ID-017); chỉ xét mở khi có failure, tổng lượt trong cửa sổ phải đạt ngưỡng tối thiểu, và tỉ lệ lỗi phải lớn hơn ngưỡng theo phép so nghiêm (R4); HALF_OPEN cho đúng một lượt thử, thành công thì đóng, lỗi thì mở lại với hẹn mới (R6); cửa sổ lăn gồm nhiều bucket neo vào lúc tạo (R7); và số đếm không reset khi mở hay đóng (R8).

Vì sao không dùng gobreaker? Không phải vì gobreaker kém. Mục tiêu của dự án là thay thế 1:1, hai backend cùng gọi một cụm ES trong thời gian strangler. Nếu breaker của Go mở sớm hơn hoặc muộn hơn Nest với cùng chuỗi lỗi, người dùng sẽ thấy hành vi khác tuỳ route đang ở backend nào, và shadow diff sẽ báo khác biệt không giải thích được. gobreaker reset số đếm khi đổi trạng thái hoặc theo generation, nên không tái tạo được R1, R7, R8. Em có test so với oracle của opossum (`TestBreaker_KhopOracleOpossum`). Breaker còn dùng đồng hồ đơn điệu cho bucket, nên NTP chỉnh giờ không xoá cửa sổ.

Bài học thiết kế lớn nhất là NB-010 trong [nest-bugs.md](../nest-bugs.md): `limit`, `minPrice` thiếu giới hạn, client ẩn danh gửi input làm ES trả 4xx, mỗi lần tính một failure; 5 request trong 10 giây mở breaker 30 giây cho mọi người. Breaker không nên đếm lỗi do input của chính client. Em port nguyên lỗi này theo chính sách migration và nó được xếp ưu tiên sửa sau cutover: thêm giới hạn input và bộ lọc lỗi bỏ qua 4xx.

**Hỏi sâu 1:** Thứ tự timeout, retry, breaker nên lồng thế nào?
**Trả lời:** Timeout nằm trong cùng, bọc từng lời gọi (breaker của dự án tự áp timeout). Breaker bọc ngoài timeout để đếm cả timeout là failure. Retry, nếu có, nằm ngoài breaker và phải dừng ngay khi breaker trả lỗi "đang mở", không retry vào breaker đang mở. Ở dự án không có retry quanh ES, vì đã có fallback.

**Hỏi sâu 2:** Trên đường ingest telemetry của EDR, breaker mở thì fallback là gì?
**Trả lời:** Không fallback kiểu "trả kết quả khác" như search. Đường ingest cần không mất dữ liệu, nên breaker mở nghĩa là ngừng gọi sink đang hỏng, để dữ liệu nằm lại trong log bền (consumer lag tăng) và hiển thị trạng thái degraded. Fallback trả lời ngay hợp với read path của người dùng; ingest path thì dựa vào đệm bền.

**Hỏi sâu 3:** Mỗi pod có breaker riêng. Mười pod thì sao?
**Trả lời:** Mười trạng thái độc lập, mỗi pod tự học về dependency. Điều đó chấp nhận được và đơn giản: một pod có vấn đề mạng riêng thì chỉ pod đó mở. Breaker phân tán (trạng thái trong Redis) thêm một dependency vào đường nóng, và Redis lỗi thì breaker lỗi theo. Em chỉ làm khi có bằng chứng cần đồng bộ.

**Bẫy:** Mô tả breaker như "lỗi 5 lần thì mở" mà không nói cửa sổ, ngưỡng lượt tối thiểu, và loại lỗi được đếm.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục circuit breaker; [MQ và search](06-mq-search.md) mục ES fallback. Tình huống liên quan: câu 31, 32 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-12. Concurrency · Graceful shutdown thế nào là đúng khi còn việc đang bay?

**Ý chính cần nói:**
- Đúng nghĩa là: ngừng nhận việc mới, chờ việc đang chạy xong trong ngân sách, rồi mới đóng tài nguyên; tổng thời gian nằm trong `terminationGracePeriodSeconds`.
- Dự án: 3 pha 2s/20s/5s, hook trong pha chạy song song dưới `context.WithTimeout`, pha luôn trả về trong ngân sách; K8s 45s = 15s preStop + 27s + 3s đệm.
- Phải đếm được việc đang bay (middleware Drain), và việc nền sinh ra trong lúc chờ (bộ đếm `boDemViec` thay `sync.WaitGroup`).
- `http.Server.Shutdown` không chờ kết nối đã hijack (WebSocket); stream dài của agent cần GOAWAY và drain riêng.

**Trả lời mẫu:** Em kể đúng cái dự án đang chạy. [shutdown.go](../../internal/platform/lifecycle/shutdown.go) chia ba pha: pha 1 (2s) ngừng nhận việc, pha 2 (20s) drain việc đang bay, pha 3 (5s) đóng tài nguyên. Trong `runPhase` (dòng 56–85), mỗi hook chạy một goroutine, cả pha nằm dưới `context.WithTimeout`, và em dùng mẫu "WaitGroup có timeout": một goroutine `wg.Wait()` rồi `close(done)`, còn hàm chính `select` giữa `done` và `ctx.Done()`. Pha luôn trả về trong ngân sách, kể cả khi một hook treo, vì nếu pha kéo dài thì K8s SIGKILL giữa chừng. Ngân sách khớp manifest: 45s = 15s preStop (chờ endpoint gỡ pod, vì việc gỡ khỏi Service là bất đồng bộ) + 2 + 20 + 5 + 3s đệm.

Pha 1 làm hai việc song song trong [main.go](../../cmd/api/main.go): lật readiness sang 503 và gọi `srv.Shutdown`. Pha 2 phải có cái để chờ: middleware [Drain](../../internal/platform/middleware/drain.go) tăng bộ đếm cho mỗi request và `defer Done` (chạy cả khi panic). Không có nó, pha 2 thấy 0 việc và trả về ngay, pha 3 đóng pool ngay dưới chân handler còn chạy.

Chỗ tinh tế là việc nền sinh ra từ request đang bay: ghi `search_log` và audit chạy goroutine dưới `context.WithoutCancel` cộng `WithTimeout`. Em không dùng `sync.WaitGroup` để chờ chúng, vì WaitGroup cấm `Add` từ 0 trong lúc một `Wait` cũ chưa trả về (panic "WaitGroup is reused before previous Wait has returned"), trong khi ở pha 2 request đang bay vẫn có thể tạo lần ghi mới. Nên em viết `boDemViec`: mutex + số đếm + channel đóng khi về 0, tạo channel mới mỗi lần rời 0. Thêm nữa, `choSauHTTP` trong [wire.go](../../cmd/api/wire.go) bắt hook chờ bộ ghi phải đợi HTTP drain xong trước, vì các hook trong một pha chạy song song: chờ bộ ghi quá sớm có thể thấy 0 rồi về, để lần ghi của request cuối rơi vào pha 3 khi pool đã đóng.

**Hỏi sâu 1:** Go 1.25 có `wg.Go(f)`. Sao không dùng cho gọn?
**Trả lời:** `wg.Go` chỉ gói `Add(1)` và `Done()`, không đổi luật: tài liệu của nó vẫn ghi nếu WaitGroup rỗng thì `Go` phải xảy ra trước `Wait`, và dùng lại thì lần `Go` mới phải sau khi các `Wait` cũ trả về. Kịch bản "thêm việc trong lúc đang chờ" của dự án vẫn vi phạm, nên `boDemViec` vẫn cần.

**Hỏi sâu 2:** Một hook phớt lờ ctx và không bao giờ trả về thì sao?
**Trả lời:** Pha vẫn đi tiếp khi hết ngân sách; goroutine của hook đó (và goroutine chờ wg) rò cho tới khi tiến trình thoát. Comment trong `shutdown.go` ghi rõ: chấp nhận được vì `runPhase` chỉ chạy một lần lúc tiến trình đang thoát, không phải vòng lặp tái sử dụng. Đổi lại, em không bao giờ để shutdown treo vô hạn.

**Hỏi sâu 3:** Với gateway giữ 100k stream agent, rolling deploy làm thế nào?
**Trả lời:** `Shutdown` của net/http không chờ kết nối hijack, và stream gRPC thì sống hàng giờ, nên không thể "chờ xong". Em sẽ: đặt health gRPC sang NOT_SERVING, gọi `GracefulStop` (gửi GOAWAY, chờ RPC xong) có timeout rồi `Stop`; agent nhận GOAWAY thì reconnect sang replica khác với jitter để không dồn cục; dùng `MaxConnectionAgeGrace` để kết nối cũ có thời gian kết thúc. Ngân sách grace period phải tính theo tốc độ reconnect chấp nhận được, và rolling update chậm (maxUnavailable nhỏ) để không đẩy cả trăm nghìn agent cùng lúc. Đây là thiết kế đề xuất; dự án sẽ gặp bài toán tương tự ở SP6 (realtime tự viết).

**Bẫy:** Gọi `srv.Shutdown` rồi đóng DB ngay, hoặc dùng liveness probe kiểm DB (DB chậm làm restart dây chuyền).
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục graceful shutdown; [Linux, Docker, Git](08-linux-docker-git.md) mục K8s probes và termination. Tình huống liên quan: câu 14 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

---

## Phần 3 · Network, TLS và mTLS cho EDR (S-13 đến S-19)

Lưu ý chung cho phần này: dự án flash-sale không có gRPC, TLS server hay mTLS. Mọi câu trả lời dưới đây là thiết kế đề xuất dựa trên tài liệu (RFC 8446, pkg.go.dev crypto/tls, grpc.io) và đoạn code phác thảo trong notes nghiên cứu. Khi người phỏng vấn hỏi "em đã làm chưa", câu đúng là: "Chưa trong dự án; em hiểu cơ chế thế này, nếu làm em sẽ bắt đầu bằng load test X".

### S-13. Network · Thiết kế lớp kết nối cho 100k agent giữ kết nối lâu dài

**Ý chính cần nói:**
- Goroutine-per-stream khả thi nhờ netpoller (epoll edge-triggered, đăng ký fd một lần). Giới hạn thật là bộ nhớ mỗi kết nối, file descriptor, CPU cho handshake, và conntrack trên LB/NAT.
- Bộ nhớ mỗi kết nối = stack goroutine + buffer TLS + buffer HTTP/2/gRPC + buffer kernel; notes không có số chính thức, phải load test.
- Load balancing: kết nối HTTP/2 sống lâu bị ghim vào một backend; dùng `MaxConnectionAge` + grace để cân bằng lại và buộc handshake lại định kỳ.
- Heartbeat chống NAT: gRPC keepalive, nhưng phải khớp `EnforcementPolicy` để không bị GOAWAY "too_many_pings".

**Trả lời mẫu:** Em bắt đầu bằng ngân sách tài nguyên cho mỗi kết nối, vì 100k nhân bất kỳ thứ gì cũng thành lớn. Stack goroutine tối thiểu 2KB nên riêng stack đã khoảng 200MB, và thực tế lớn hơn sau khi qua TLS, HTTP/2, decode protobuf. Thêm buffer TLS, buffer của HTTP/2 và gRPC, và buffer kernel: `tcp_rmem` mặc định 87380 byte, `tcp_wmem` 16KB theo tcp(7). Notes của em ước lượng định tính là vài chục KB mỗi kết nối, tức vài GB cho 100k, và ghi rõ không có số chính thức; nên em sẽ đo bằng ghz hoặc k6 với xk6-grpc rồi mới chốt kích thước node. File descriptor: Go từ 1.19 tự nâng soft limit `RLIMIT_NOFILE` lên hard limit, nhưng hard limit vẫn phải nâng bằng `LimitNOFILE` của systemd hoặc `--ulimit` của container, cộng dư cho kết nối DB và file. Accept queue giới hạn bởi `net.core.somaxconn`, Go đọc giá trị này làm backlog.

Tiếp theo là CPU cho handshake: mTLS cộng trao đổi khoá lai hậu lượng tử tốn CPU hơn handshake thường, và khi một replica chết, hàng chục nghìn agent cùng handshake lại. Agent bắt buộc reconnect có backoff + full jitter; gateway có giới hạn số handshake mỗi giây (admission control) và session resumption để giảm chi phí.

Load balancing là bẫy kinh điển: LB tầng 4 chỉ chia kết nối, mà kết nối HTTP/2 sống hàng giờ, nên thêm replica mới thì replica mới gần như không có tải. Em dùng `keepalive.ServerParameters{MaxConnectionAge, MaxConnectionAgeGrace}` để mỗi kết nối tự kết thúc sau vài giờ; agent reconnect và tự phân bổ lại, đồng thời chạy lại handshake và kiểm tra cert (quan trọng cho thu hồi, câu S-15). Heartbeat: NAT doanh nghiệp xoá mapping TCP idle sớm hơn nhiều so với keepalive mặc định 2 giờ của Linux, nên server gửi HTTP/2 PING định kỳ. grpc.io khuyên keepalive phía client không dưới khoảng 1 phút, và nếu client ping dày hơn `EnforcementPolicy.MinTime` của server thì bị GOAWAY "too_many_pings". Cuối cùng là định tuyến lệnh: agent X đang giữ stream ở replica nào? Cần registry agent → replica (Redis) hoặc phát sự kiện qua pub/sub cho mọi replica, và lệnh luôn lưu trong PostgreSQL để agent kéo lệnh còn chờ khi reconnect.

**Hỏi sâu 1:** Một replica chết, 20k agent reconnect cùng lúc. Chuyện gì xảy ra?
**Trả lời:** Nếu agent không có jitter, tất cả bắn handshake trong vài giây, CPU replica còn lại bão hoà, handshake timeout, agent retry, thành retry storm. Phòng bằng ba lớp: agent có độ trễ ngẫu nhiên ban đầu cộng backoff full jitter; gateway giới hạn handshake mỗi giây và trả lỗi sớm; capacity dư để chịu mất một replica (N+1). Session resumption giảm chi phí nhưng phải dùng `VerifyConnection` để kiểm thu hồi vẫn chạy khi resume.

**Hỏi sâu 2:** Có nên bỏ goroutine-per-connection và dùng thư viện event-loop như gnet để tiết kiệm bộ nhớ?
**Trả lời:** Những thư viện đó bỏ goroutine-per-conn để giảm bộ nhớ, đổi lại code callback và mất hệ sinh thái gRPC/TLS chuẩn. Ở 100k kết nối, em vẫn chọn gRPC chuẩn và scale ngang thêm replica trước; chỉ cân nhắc event-loop khi load test chứng minh bộ nhớ mỗi kết nối là chi phí chính và không giảm được bằng chỉnh buffer.

**Hỏi sâu 3:** Gấp 10, tức một triệu agent?
**Trả lời:** Khi đó vấn đề chuyển từ một process sang phân mảnh: sharding agent theo tenant hoặc dải ID vào nhóm gateway, registry định tuyến lệnh trở thành dịch vụ riêng, conntrack của LB và NAT trở thành giới hạn, và việc rolling deploy phải tính theo tốc độ reconnect. Em sẽ không hứa con số khi chưa đo; em mô tả cách đo và các trần cần kiểm.

**Bẫy:** Nói "goroutine rẻ nên 1 triệu kết nối không sao" mà bỏ qua FD, buffer, handshake, LB. Hoặc tin LB tầng 4 cân bằng được gRPC.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục I/O model, gRPC keepalive, EDR agent; [Linux, Docker, Git](08-linux-docker-git.md) mục ulimit, somaxconn.

### S-14. TLS · Thiết kế enrollment agent và PKI

**Ý chính cần nói:**
- Enrollment token ngắn hạn, giới hạn lượt, lưu hash, gắn tenant/host group.
- Agent tự sinh keypair tại chỗ (ưu tiên TPM), gửi CSR + token qua TLS một chiều với CA server được pin; server kiểm chữ ký CSR (chứng minh giữ khoá) và tự gán agent ID.
- Cert ngắn hạn, EKU clientAuth, danh tính trong SAN URI (kiểu SPIFFE); gia hạn tự động bằng cert hiện tại.
- CA phân tầng: root offline, intermediate riêng cho agent, tách khỏi cert server; xoay CA bằng giai đoạn chồng lấp.

**Trả lời mẫu:** Em thiết kế theo năm bước. Một, admin tạo enrollment token: 256 bit ngẫu nhiên từ `crypto/rand`, DB chỉ lưu hash, có hạn dùng và số lượt, gắn với tenant và host group. Token đi kèm gói cài đặt. Hai, agent sinh keypair tại máy (ECDSA P-256 hoặc Ed25519), khoá không bao giờ rời máy, lưu trong TPM hoặc kho khoá của hệ điều hành nếu có. Ba, agent gọi `Enroll(token, CSR, thông tin máy)` qua TLS một chiều, pin CA của server thay vì tin system root store (osquery cũng có cơ chế pin CA server tương tự). Bốn, server so hash token bằng constant-time, gọi `csr.CheckSignature()` để chắc agent giữ private key, **tự tạo agent ID** chứ không chép từ CSR, rồi ký cert:

```go
id, _ := url.Parse("spiffe://edr.example/agent/" + agentID) // danh tính do server gán
tmpl := &x509.Certificate{
	Subject:     pkix.Name{CommonName: agentID},
	URIs:        []*url.URL{id},
	NotBefore:   time.Now().Add(-5 * time.Minute), // chịu lệch đồng hồ
	NotAfter:    time.Now().Add(7 * 24 * time.Hour),
	KeyUsage:    x509.KeyUsageDigitalSignature,
	ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	// SerialNumber để nil: Go 1.24+ tự sinh theo RFC 5280
}
```

DB lưu agent_id, serial, fingerprint, not_after, trạng thái. Năm, mọi kết nối sau là mTLS; agent gia hạn trước khi hết hạn (ví dụ ở 2/3 thời hạn) bằng RPC `Renew(CSR)` được xác thực bằng chính cert hiện tại.

Về PKI: root CA để offline, chỉ dùng ký intermediate; intermediate riêng cho agent, server chỉ tin `ClientCAs` là CA agent chứ không tin system pool. Cert ngắn hạn là lựa chọn có chủ đích vì thu hồi qua CRL/OCSP vốn yếu (soft-fail, độ trễ), và `crypto/x509` của Go không tự kiểm CRL/OCSP. Xoay CA thì có giai đoạn chồng lấp: pool chứa cả CA cũ và mới (đổi qua `GetConfigForClient` đọc `atomic.Pointer`), agent dần gia hạn sang CA mới, rồi mới gỡ CA cũ. Dự án flash-sale chưa có PKI; phần tương tự em đã làm là vòng đời phiên: session allowlist trong Redis, refresh token xoay vòng dùng một lần bằng `GETDEL` và phát hiện dùng lại.

**Hỏi sâu 1:** Agent offline lâu hơn thời hạn cert thì sao?
**Trả lời:** Đây là trade-off thật: cert càng ngắn thì cửa sổ rủi ro càng nhỏ nhưng máy offline lâu càng dễ rơi khỏi hệ thống. Em cần một đường re-enroll: ví dụ agent giữ một danh tính bootstrap gắn phần cứng (TPM) hoặc yêu cầu token mới qua quy trình có duyệt. Thời hạn chọn theo dữ liệu thực tế về thời gian offline của máy khách hàng, không chọn theo cảm tính.

**Hỏi sâu 2:** Enrollment token bị lộ thì sao?
**Trả lời:** Token giới hạn lượt, hạn ngắn và gắn tenant, nên thiệt hại có trần. Thêm cảnh báo khi số lượt enroll bất thường, tuỳ chọn admin duyệt máy mới, và thu hồi token tức thì. Token chỉ cho phép đăng ký máy mới vào đúng tenant, không cho truy cập dữ liệu sẵn có.

**Hỏi sâu 3:** Khách hàng clone một VM image đã có agent và cert sẵn. Chuyện gì xảy ra?
**Trả lời:** Hai máy mang cùng danh tính, cùng private key. Phòng từ gốc: không nướng cert vào image, agent sinh khoá ở lần khởi động đầu, gắn TPM nếu có. Phát hiện: cùng agent ID có hai kết nối đồng thời từ hai địa chỉ khác nhau thì cảnh báo và buộc re-enroll. Câu 43 trong file 50 tình huống luyện đúng trường hợp nghi lộ danh tính.

**Bẫy:** Dùng CN từ CSR làm agent ID, hoặc dùng chung CA với cert server public, hoặc tin system root store ở phía agent.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục X.509, PKI, enrollment.

### S-15. mTLS · Thu hồi một agent bị lộ trong khi stream của nó đang mở

**Ý chính cần nói:**
- `VerifyPeerCertificate` không chạy trên kết nối resumed; kiểm denylist phải đặt trong `VerifyConnection` (chạy cho mọi kết nối kể cả resumed) hoặc tắt session ticket.
- Mọi kiểm tra trong handshake chỉ chặn kết nối mới; stream đang mở phải bị cắt chủ động.
- Thu hồi chủ động: ghi DB + phát sự kiện cho mọi replica → registry agentID → `CancelCauseFunc(errRevoked)` → handler trả `PermissionDenied`.
- Lưới an toàn: `MaxConnectionAge`, cert ngắn hạn, và kiểm lại trạng thái agent trước mỗi lệnh nhạy cảm.

**Trả lời mẫu:** Có hai tầng vấn đề. Tầng một là handshake. Tài liệu `crypto/tls` ghi rõ `VerifyPeerCertificate` không chạy trên kết nối resumed, kể cả resume qua Config từ `Clone` hay `GetConfigForClient`. Nếu em kiểm danh sách thu hồi ở đó, agent bị thu hồi vẫn vào được bằng session ticket cũ. `VerifyConnection` chạy sau xác minh thường cho mọi kết nối, kể cả resumed, nên denylist đặt ở đây:

```go
func (p *pki) verifyAgent(cs tls.ConnectionState) error {
	if len(cs.VerifiedChains) == 0 {
		return errors.New("no verified chain")
	}
	leaf := cs.VerifiedChains[0][0]
	if _, bad := p.revoked.Load(leaf.SerialNumber.Text(16)); bad {
		return errors.New("agent certificate revoked")
	}
	return nil
}
```

Tầng hai là stream đang mở: kiểm handshake không làm gì kết nối đã thiết lập. Nên thu hồi phải chủ động. Admin bấm thu hồi thì server ghi trạng thái `revoked` vào PostgreSQL trong cùng transaction với audit, rồi phát sự kiện qua pub/sub (Redis hoặc fanout của RabbitMQ) cho mọi replica gateway. Mỗi replica có registry `map[agentID]context.CancelCauseFunc` bảo vệ bằng mutex; nhận sự kiện thì gọi `cancel(errRevoked)`. Handler `Connect` đang `select` giữa kết quả của goroutine nhận và `ctx.Done()`: thấy cause là `errRevoked` thì trả `status.Error(codes.PermissionDenied, "revoked")`, gRPC kết thúc stream, `Recv` đang chờ trả lỗi và goroutine nhận thoát.

Vì sự kiện có thể lạc (replica đang restart, pub/sub không bền), em có ba lưới an toàn: `MaxConnectionAge` buộc mọi kết nối handshake lại sau vài giờ, nên thu hồi chắc chắn có hiệu lực trong cửa sổ đó; cert ngắn hạn giới hạn thời gian sống của danh tính; và trước mỗi lệnh nhạy cảm (cô lập máy, chạy script), server đọc lại trạng thái agent từ DB thay vì tin trạng thái trong bộ nhớ.

**Hỏi sâu 1:** Vì sao `Recv` phải chạy trong goroutine riêng?
**Trả lời:** `stream.Recv()` gắn với context gốc của stream, không tự thoát khi context dẫn xuất bị cancel. Nếu handler gọi `Recv` trực tiếp, nó kẹt ở đó và không thấy tín hiệu thu hồi. Chạy `Recv` trong goroutine riêng và để handler `select` cho phép trả về ngay; khi handler trả về, gRPC đóng stream và `Recv` lỗi. Ngoài ra grpc-go cấm gọi `SendMsg` đồng thời từ nhiều goroutine trên cùng stream, nên mọi lệnh gửi xuống agent (lệnh, ACK) đi qua đúng một goroutine gửi. Notes của em ghi chi tiết hành vi chính xác của `Recv` khi context dẫn xuất huỷ là chưa có nguồn chính thức, nên em chọn cách an toàn là return khỏi handler.

**Hỏi sâu 2:** Pub/sub mất sự kiện thu hồi thì sao?
**Trả lời:** Ngoài ba lưới an toàn ở trên, em thêm một vòng đối soát định kỳ: mỗi replica đọc danh sách thu hồi mới từ DB theo mốc thời gian và cắt các stream khớp. Sự kiện là đường nhanh, đối soát là đường đảm bảo.

**Hỏi sâu 3:** Phải thu hồi cả CA trung gian (lộ khoá CA) thì sao?
**Trả lời:** Đó là sự cố lớn: mọi cert agent ký bởi CA đó mất tin cậy. Cần CA mới, chuyển pool tin cậy, và một quy trình re-enroll cho toàn bộ agent, nhưng phải lên kế hoạch tốc độ để không gây reconnect storm. Đây là lý do root phải offline và khoá CA nằm trong HSM.

**Bẫy:** Trả lời "thêm vào CRL là xong" hoặc "kiểm trong VerifyPeerCertificate", hoặc quên stream đang mở.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục mTLS trong Go và thu hồi. Tình huống liên quan: câu 43 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-16. Network · gRPC bidi stream, WebSocket hay giao thức TCP tự viết cho agent sau NAT và proxy doanh nghiệp?

**Ý chính cần nói:**
- gRPC bidi: schema protobuf tiến hoá được, multiplex nhiều stream, keepalive, deadline, mTLS qua `credentials.NewTLS`. Nhược: middlebox chặn HTTP/2, LB tầng 4 không cân bằng, proxy TLS-inspection phá mTLS.
- WebSocket: đi qua proxy HTTP/1.1 dễ hơn, nhưng phải tự định nghĩa framing, ACK, multiplex; `http.Server.Shutdown` không theo dõi kết nối hijack.
- TCP tự viết: kiểm soát tối đa, khó qua proxy, tự làm mọi thứ.
- Đề xuất: gRPC làm đường chính, có transport dự phòng mang cùng message protobuf; file lớn đi HTTPS thường có chữ ký.

**Trả lời mẫu:** Em chọn theo ràng buộc mạng thật của khách hàng chứ không theo sở thích. Agent luôn kết nối outbound (thường cổng 443) để không phải mở cổng vào trên endpoint, và một kênh hai chiều để server đẩy lệnh ngay thay vì polling. gRPC bidi stream là mặc định hợp lý: protobuf có luật tiến hoá schema rõ (không đổi hay tái dùng field number, `reserved` cả số lẫn tên), multiplex telemetry, lệnh, upload trên một kết nối mTLS, có HTTP/2 PING làm keepalive và deadline lan truyền. Cái giá: một số middlebox chặn hoặc hạ cấp HTTP/2; proxy doanh nghiệp làm TLS interception sẽ phá mTLS (proxy không có private key của agent); và LB tầng 4 ghim kết nối.

WebSocket bắt đầu bằng `Upgrade` của HTTP/1.1 nên qua proxy HTTP dễ hơn, mang được binary frame nên vẫn chở protobuf được. Nhưng em phải tự làm framing ở tầng ứng dụng, ACK, multiplex, heartbeat, và về phía server Go thì `Shutdown` không chờ kết nối đã hijack, phải tự theo dõi và dùng `RegisterOnShutdown`. TCP tự viết cho kiểm soát tối đa nhưng gần như không qua được proxy, và em phải tự thiết kế versioning, framing, heartbeat, tức là tái tạo một phần gRPC.

Đề xuất của em: gRPC là đường chính; agent dò được khi đường chính hỏng (handshake HTTP/2 thất bại nhiều lần) thì chuyển sang transport dự phòng (WebSocket qua HTTP CONNECT proxy) chở **cùng** message protobuf để logic phía server không nhân đôi. Tải bản cập nhật agent, signature, rule lớn thì đi HTTPS thường có checksum, chữ ký, hỗ trợ resume và cache. Trong dự án flash-sale, ý tưởng "đường chính + đường dự phòng" có sẵn ở thiết kế SP6: dự án định tự viết Engine.IO/Socket.IO ([ADR 003](../adr/003-realtime-engineio-tu-viet.md)), vốn là long polling rồi nâng cấp lên WebSocket, có heartbeat ping/pong. SP6 chưa làm, mới có spike.

**Hỏi sâu 1:** Khách hàng bắt buộc mọi traffic qua proxy TLS inspection. mTLS chết. Làm gì?
**Trả lời:** Pin CA làm agent từ chối proxy, đó là đúng thiết kế, không phải lỗi. Lựa chọn hợp lệ là khách hàng đưa domain của EDR vào danh sách bypass inspection. Em không hạ cấp sang tin CA của proxy, vì lúc đó ai kiểm soát proxy cũng giả mạo được server và gửi lệnh xuống hàng nghìn máy.

**Hỏi sâu 2:** HTTP/3 (QUIC) thì sao?
**Trả lời:** QUIC chạy trên UDP, stream độc lập ở tầng transport nên hết head-of-line blocking của TCP, có connection migration hợp với laptop đổi mạng. Nhưng UDP hay bị firewall doanh nghiệp chặn, và Go stdlib chỉ có API QUIC ở crypto/tls, HTTP/3 server thường cần thư viện quic-go. Em xem là tối ưu tương lai, không phải đường chính.

**Hỏi sâu 3:** Một agent cũ chạy nhiều năm không cập nhật. Protocol tiến hoá thế nào?
**Trả lời:** Chỉ thêm field, không đổi số hay kiểu field (int32 sang string là wire-unsafe), field bỏ đi thì `reserved`. Enum có giá trị 0 là UNSPECIFIED. Server xử lý được zero value và unknown field. Enroll gửi kèm phiên bản và danh sách khả năng (capability) để server biết agent hỗ trợ lệnh nào.

**Bẫy:** Chọn gRPC vì "nhanh hơn REST" mà không nói tới proxy, NAT, LB. Hoặc đề xuất tin CA của proxy khách hàng.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục HTTP/2, WebSocket, chọn giao thức; [API, auth, OWASP](07-api-auth-owasp.md) mục gRPC và protobuf. Tình huống liên quan: câu 42 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-17. Network · HTTP/2 flow control hoạt động thế nào, và head-of-line blocking ở tầng TCP ảnh hưởng gì tới kênh agent?

**Ý chính cần nói:**
- HTTP/2 ghép nhiều stream trên một kết nối TCP; flow control theo stream và theo kết nối bằng WINDOW_UPDATE, cửa sổ khởi đầu 65.535 byte.
- Bên nhận quyết định tốc độ: đọc chậm thì cửa sổ cạn, bên gửi bị chặn, đó là backpressure.
- HTTP/2 bỏ HOL ở tầng ứng dụng, nhưng TCP vẫn giao theo thứ tự: mất một gói thì mọi stream trên kết nối đều chờ.
- Hệ quả: lệnh khẩn đi chung kết nối với telemetry khối lớn có thể bị trễ; cân nhắc tách kết nối hoặc chia nhỏ dữ liệu lớn.

**Trả lời mẫu:** HTTP/2 dùng frame nhị phân (header 9 byte, các loại DATA, HEADERS, SETTINGS, WINDOW_UPDATE, PING, GOAWAY, RST_STREAM) và cho nhiều stream song song trên một kết nối. Flow control có ở hai mức: mỗi stream có cửa sổ riêng, cả kết nối có cửa sổ chung, khởi đầu 65.535 byte theo RFC 9113 (notes của em ghi điểm này là kiến thức chuẩn, chưa đọc lại nguyên văn). Bên gửi chỉ được gửi DATA trong phạm vi cửa sổ; bên nhận đọc xong thì gửi WINDOW_UPDATE để mở thêm. Nên nếu gateway xử lý chậm, cửa sổ của stream telemetry cạn và `Send` phía agent tự chặn: đây là mắt xích backpressure em dùng ở câu S-08.

HTTP/2 giải HOL của HTTP/1.1 (response phải theo thứ tự), nhưng không giải HOL của TCP. TCP là dòng byte có thứ tự, mất một gói thì kernel giữ mọi byte phía sau tới khi gói đó được gửi lại, nên mọi stream trên kết nối cùng đứng, kể cả stream lệnh không liên quan. Với agent ở mạng chập chờn, đây là chuyện thực tế: agent đang đẩy một batch telemetry lớn, mạng mất gói, lệnh cô lập máy chờ theo.

Em xử lý theo thiết kế: một là giữ message nhỏ, chia upload lớn thành chunk để lệnh xen được vào; hai là nếu đo thấy độ trễ lệnh không đạt mục tiêu, tách kênh lệnh và kênh dữ liệu khối lớn ra hai kết nối, chấp nhận gấp đôi số kết nối; ba là theo dõi thông lượng theo bandwidth-delay product: thông lượng tối đa khoảng bằng cửa sổ chia RTT, nên link RTT cao cần cửa sổ lớn hơn, nhưng cửa sổ lớn nhân với 100k kết nối là bộ nhớ. QUIC/HTTP/3 bỏ được HOL tầng transport, nhưng như câu S-16, UDP hay bị chặn.

**Hỏi sâu 1:** Cửa sổ lớn thì nhanh hơn, sao không đặt thật lớn?
**Trả lời:** Cửa sổ là lượng dữ liệu bên nhận cam kết đệm được. Đặt lớn nghĩa là mỗi kết nối có thể giữ nhiều dữ liệu chưa xử lý trong bộ nhớ; nhân 100k kết nối thì thành vấn đề, và backpressure phản ứng chậm hơn. Cửa sổ nên vừa đủ cho bandwidth-delay product thực tế.

**Hỏi sâu 2:** HTTP/2 Rapid Reset là gì, liên quan gì tới gateway agent?
**Trả lời:** CVE-2023-44487: client mở stream rồi gửi RST_STREAM ngay, lặp lại thật nhanh để server tốn công tạo handler. Go đã vá bằng giới hạn số handler đồng thời. Với gateway, em đặt `MaxConcurrentStreams` nhỏ (mỗi agent chỉ cần vài stream) và cập nhật Go đều đặn.

**Hỏi sâu 3:** Một stream không chịu đọc có làm nghẽn các stream khác không?
**Trả lời:** Cửa sổ theo stream giới hạn lượng dữ liệu một stream chiếm, nên một stream không đọc chỉ làm chính nó dừng. Nhưng cửa sổ kết nối là chung, nên cách bên nhận cập nhật cửa sổ kết nối quyết định có lan sang stream khác không. Em không khẳng định chi tiết hiện thực của grpc-go khi chưa đọc mã; em sẽ kiểm bằng test có một stream cố tình không đọc.

**Bẫy:** Nói "HTTP/2 hết head-of-line blocking". Chỉ hết ở tầng ứng dụng, không hết ở TCP.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục HTTP/1.1, HTTP/2, HTTP/3.

### S-18. TLS · TLS 1.3 0-RTT có rủi ro gì, và vì sao em tắt nó cho kênh lệnh?

**Ý chính cần nói:**
- 0-RTT cho client gửi early data ngay trong flight đầu khi resume bằng PSK; dữ liệu này không forward secret và không có đảm bảo chống replay giữa các kết nối (RFC 8446 §2.3).
- Chỉ hợp với request idempotent; RFC 8470 có header `Early-Data` và mã 425 Too Early.
- Lệnh tới agent và lệnh quản trị không idempotent, nên tắt; và phải kiểm mọi điểm terminate TLS (LB, ingress), không chỉ code Go.
- Chống replay ở tầng ứng dụng vẫn cần: command_id duy nhất, nonce, hạn hiệu lực.

**Trả lời mẫu:** TLS 1.3 bắt tay đầy đủ là 1-RTT nhờ client gửi key_share đoán trước. Khi kết nối lại, client có PSK từ phiên trước và có thể gửi dữ liệu ứng dụng ngay trong flight đầu, đó là 0-RTT. RFC 8446 §2.3 nói hai điều quan trọng: early data được mã hoá chỉ bằng khoá dẫn từ PSK nên không có forward secrecy, và không có đảm bảo chống replay giữa các kết nối. Kẻ ở giữa ghi lại flight đầu có thể phát lại nó trên kết nối khác, server sẽ xử lý lần nữa.

Với EDR, kênh lệnh là thứ tệ nhất để replay: "cô lập máy", "chạy script", "gỡ agent" không idempotent. Nên chính sách của em là không bật 0-RTT ở đâu cả trên đường lệnh. Về Go: notes nghiên cứu của em ghi chưa xác nhận được bằng nguồn chính thức rằng `crypto/tls` cho TCP có hay không API nhận early data phía server, nên em không khẳng định "Go an toàn sẵn". Điều em chắc là phải kiểm cấu hình của mọi điểm terminate TLS: nếu LB hay ingress phía trước bật early data, nó có thể chuyển request phát lại vào backend Go mà backend không biết. RFC 8470 chuẩn hoá cách báo hiệu: proxy gắn `Early-Data: 1`, server không chắc an toàn thì trả 425 Too Early để client gửi lại sau handshake.

Và dù TLS có chặn replay hay không, lệnh vẫn phải tự chống replay ở tầng ứng dụng: mỗi lệnh có `command_id` duy nhất, thời điểm phát hành và hạn hiệu lực ngắn, agent nhớ các ID đã thực thi tới khi hết hạn (câu S-36). Một liên hệ thú vị với dự án: ngay cả GET cũng không an toàn để replay ở hệ flash-sale, vì GET vẫn có tác dụng phụ: rate limit ZADD trên mọi GET, `/search` INSERT `search_log` (nguy cơ số 8, spec §6.5 trong [spec tổng](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md)). "Idempotent theo RFC 9110" chưa chắc là "không có tác dụng phụ" trong code thật.

**Hỏi sâu 1:** Session resumption không có early data có vấn đề gì không?
**Trả lời:** Resumption bằng PSK kèm (EC)DHE vẫn giữ forward secrecy, và giảm CPU khi reconnect hàng loạt, nên em giữ. Vấn đề duy nhất là kiểm thu hồi: `VerifyPeerCertificate` không chạy khi resume, nên kiểm denylist phải nằm ở `VerifyConnection` (câu S-15). Nếu không làm được thì `SessionTicketsDisabled`.

**Hỏi sâu 2:** Telemetry từ agent lên thì 0-RTT có hợp không, vì đã có dedup theo event_id?
**Trả lời:** Về đúng sai thì dedup chặn được trùng lặp. Nhưng 0-RTT tiết kiệm một RTT cho một kết nối sống hàng giờ là lợi ích không đáng kể, còn rủi ro là replay để khuếch đại tải hoặc phát lại event cũ. Lợi ích nhỏ, rủi ro không bằng không, nên em vẫn tắt.

**Hỏi sâu 3:** TLS 1.3 nhanh hơn 1.2 ở đâu nếu không dùng 0-RTT?
**Trả lời:** Bắt tay đầy đủ còn 1-RTT thay vì 2-RTT vì key_share gửi ngay trong ClientHello; bỏ các thuật toán cũ nên ít đàm phán; mọi message sau ServerHello được mã hoá, kể cả cert client trong mTLS. Nếu client đoán sai nhóm khoá thì server trả HelloRetryRequest và mất thêm một RTT.

**Bẫy:** Nói "0-RTT an toàn vì vẫn mã hoá". Mã hoá không chống replay.
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục TLS 1.3.

### S-19. TLS · Trao đổi khoá lai hậu lượng tử trong Go: bật mặc định từ bao giờ, và gây vấn đề tương thích gì?

**Ý chính cần nói:**
- Mục tiêu: chống "harvest now, decrypt later", rất đúng với telemetry nhạy cảm lưu lâu.
- Go 1.24 bật mặc định `X25519MLKEM768` khi `CurvePreferences` là nil (tắt bằng GODEBUG `tlsmlkem=0`); Go 1.26 bật thêm `SecP256r1MLKEM768`, `SecP384r1MLKEM1024` (`tlssecpmlkem=0`); Go 1.27 có `MLKEM1024` bật thủ công và chữ ký ML-DSA.
- Key share ML-KEM lớn làm ClientHello vượt một gói: server và middlebox lỗi không xử lý record lớn, handshake timeout; PMTU black hole.
- Agent có thể không viết bằng Go; thương lượng sẽ rơi về nhóm cổ điển, đoán sai key share thì thêm một RTT (HelloRetryRequest).

**Trả lời mẫu:** Lý do dùng trao đổi khoá lai là "harvest now, decrypt later": kẻ tấn công ghi lại traffic hôm nay, chờ máy tính lượng tử đủ mạnh để giải mã sau. Telemetry EDR chứa command line, đường dẫn, tên người dùng, có giá trị lâu dài, nên đây là ca hợp lý. "Lai" nghĩa là kết hợp một thuật toán cổ điển (X25519 hay P-256) với ML-KEM, khoá phiên an toàn nếu ít nhất một trong hai còn đứng.

Về Go, theo release notes: Go 1.24 hỗ trợ và bật mặc định `X25519MLKEM768` khi `Config.CurvePreferences` để nil, có GODEBUG `tlsmlkem=0` để quay lại; Go 1.26 bật thêm `SecP256r1MLKEM768` và `SecP384r1MLKEM1024`, tắt bằng `tlssecpmlkem=0` hoặc qua CurvePreferences; Go 1.27 hỗ trợ `MLKEM1024` (bật thủ công), chữ ký ML-DSA trong TLS 1.3 và package `crypto/mldsa`. Một chi tiết hay bị nhầm: từ 1.24, thứ tự trong `CurvePreferences` bị bỏ qua, nó chỉ dùng để chọn tập được bật.

Vấn đề tương thích có thật và chính release notes 1.24 nhắc: key share ML-KEM cỡ hơn 1KB làm ClientHello vượt một gói, gặp server lỗi không xử lý được record lớn thì handshake timeout. Thêm nữa, firewall chặn ICMP gây PMTU black hole cũng làm handshake treo khi gói lớn. Phía agent, nếu agent dùng TLS stack khác (ví dụ thư viện của hệ điều hành trên Windows), hai bên sẽ thương lượng ra nhóm chung; nếu agent đoán key share không khớp, server trả HelloRetryRequest và mất thêm một RTT. Go 1.26 có `ConnectionState.HelloRetryRequest` và `CurveID` cho em đo được: em sẽ đưa nhóm khoá và cờ HRR vào metric theo phiên bản agent.

Đề xuất của em: để mặc định của Go (đang bật lai), quan sát metric, có công tắc tắt theo tenant (CurvePreferences hoặc GODEBUG) khi gặp middlebox lỗi ở khách hàng cụ thể, và chưa chuyển chữ ký cert sang ML-DSA cho đến khi phía agent hỗ trợ rộng. Dự án flash-sale không có TLS server nên đây là thiết kế đề xuất; repo khai `go 1.25.0`, tức đã có `X25519MLKEM768` mặc định nếu sau này dựng TLS server.

**Hỏi sâu 1:** Sao không dùng thuần ML-KEM cho gọn?
**Trả lời:** ML-KEM còn mới so với các thuật toán cổ điển đã được phân tích nhiều năm. Lai cho an toàn nếu một trong hai đứng vững: nếu ML-KEM có lỗ hổng chưa biết thì vẫn còn X25519, nếu máy lượng tử phá X25519 thì vẫn còn ML-KEM.

**Hỏi sâu 2:** Rollout cho 100k agent thế nào để không làm gãy kết nối hàng loạt?
**Trả lời:** Theo vòng: bật cho nhóm canary, theo dõi tỉ lệ handshake lỗi, timeout, HRR và nhóm khoá theo phiên bản agent và theo mạng khách hàng; có công tắc tắt nhanh không cần deploy. Vì phía server Go đã bật mặc định từ 1.24, câu hỏi thực tế thường là phía agent và middlebox, nên metric quan trọng hơn cấu hình.

**Hỏi sâu 3:** Có ảnh hưởng hiệu năng không?
**Trả lời:** Handshake lớn hơn và tính toán nhiều hơn, nên chi phí CPU mỗi handshake tăng; mức tăng cụ thể em không có số trong notes. Với kết nối sống lâu, chi phí chỉ xuất hiện khi kết nối lại, nên nó quan trọng nhất trong reconnect storm, và em đưa nó vào load test kịch bản "một replica chết".

**Bẫy:** Nhầm trao đổi khoá hậu lượng tử với chữ ký hậu lượng tử, hoặc nói "Go chưa hỗ trợ PQ".
**Ôn thêm:** [Concurrency, network, TLS](04-concurrency-network-tls.md) mục TLS 1.3 và hậu lượng tử.

---

## Phần 4 · PostgreSQL (S-20 đến S-27)

Dự án chạy CI trên PostgreSQL 16.15 ([ci.yml](../../.github/workflows/ci.yml)); PG18 (09/2025) có skip scan, `uuidv7()`, async I/O; PG19 phát hành 19/11/2026 có `REPACK (CONCURRENTLY)`, JIT tắt mặc định, `ON CONFLICT DO SELECT`. Khi trả lời, nói rõ tính năng nào cần bản nào.

### S-20. PostgreSQL · Thiết kế schema cho control plane của EDR

**Ý chính cần nói:**
- PostgreSQL giữ dữ liệu quan hệ cần ràng buộc và transaction: tenant, agent, host group, policy, lệnh, IoC, incident, audit. Telemetry khối lượng lớn không để ở đây.
- Khoá UUIDv7 (locality B-tree), `timestamptz` cho thời điểm, `tenant_id` đứng đầu index ghép, index cho mọi FK phía con.
- Lệnh từ xa là máy trạng thái: CHECK trạng thái, `UPDATE ... WHERE status = expected RETURNING`, partial index cho lệnh còn sống, khoá idempotency UNIQUE.
- Bảng nóng (heartbeat) tách riêng để giữ HOT update; audit và alert partition theo tháng.

**Trả lời mẫu:** Em chia dữ liệu theo tính chất ghi. Nhóm cấu hình ít ghi: `tenants`, `host_groups`, `policies` và `policy_versions` (phiên bản bất biến, gán policy cho host group trỏ tới một version cụ thể để rollback chỉ là đổi con trỏ), `iocs` với `UNIQUE (tenant_id, type, value)` sau khi chuẩn hoá giá trị. Nhóm trạng thái: `agents` (agent_id UUIDv7, tenant_id, host_group_id, phiên bản agent, serial cert, trạng thái). Nhóm sự kiện nghiệp vụ: `commands`, `alerts`, `incidents`, `audit_logs`. Telemetry thô đi vào log bền rồi Elasticsearch/ClickHouse (câu S-28).

Bảng lệnh là chỗ thể hiện thiết kế:

```sql
CREATE TABLE commands (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),      -- PG18+; PG16 dùng hàm tự viết như dự án
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  agent_id     uuid NOT NULL REFERENCES agents(id),
  kind         text NOT NULL,
  payload      jsonb NOT NULL,
  status       text NOT NULL DEFAULT 'PENDING'
               CHECK (status IN ('PENDING','SENT','ACKED','SUCCEEDED','FAILED','EXPIRED','CANCELLED')),
  idem_key     text NOT NULL,
  created_by   uuid NOT NULL,
  expires_at   timestamptz NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, idem_key)
);
CREATE INDEX commands_agent_active ON commands (agent_id, created_at)
  WHERE status IN ('PENDING','SENT');
-- chuyển trạng thái có guard: 0 dòng nghĩa là mất race hoặc sai trạng thái
UPDATE commands SET status = 'SENT'
WHERE id = $1 AND status = 'PENDING' AND expires_at > now()
RETURNING id;
```

Partial index chỉ chứa lệnh còn sống nên nhỏ dù bảng lớn, giống `outbox_pending_idx ... WHERE status = 'PENDING'` của dự án. "0 dòng là tín hiệu nghiệp vụ" là quy ước em đã áp dụng: spec §7.4 của dự án bắt mọi câu CAS dùng annotation `:one` của sqlc để `ErrNoRows` thành 409 thay vì bị nuốt.

Em rút ba bài học từ schema dự án. Một, dự án dùng `timestamp(3) without time zone` cho 84 cột (Prisma mặc định), phải chặn bằng self-test TimeZone=UTC lúc boot ([selftest.go](../../internal/platform/pg/selftest.go)); hệ mới em dùng `timestamptz` ngay từ đầu. Hai, `marketing.voucher_wallets.coupon_id` là FK có ON DELETE CASCADE mà không có index đứng đầu bằng cột này (nó chỉ là cột thứ hai của unique `(user_id, coupon_id)`), PostgreSQL không tự tạo index phía con, nên xoá một coupon phải quét bảng ví. Ba, `catalog.product_view` có 12 index, nhiều index chứa cột hay đổi như `sold_count`, `avg_rating`, nên hầu hết UPDATE không phải HOT. Áp vào EDR: `last_seen_at` của agent không nằm chung bảng nhiều index; em tách bảng heartbeat hẹp, không index cột thời gian, hạ fillfactor, hoặc gom ghi theo lô. Đa tenant: `tenant_id` đứng đầu mọi index ghép, cộng Row Level Security làm lưới an toàn (câu S-35).

**Hỏi sâu 1:** 100k agent heartbeat mỗi 30 giây là khoảng 3.300 UPDATE mỗi giây. Có ổn không?
**Trả lời:** Mỗi UPDATE tạo phiên bản dòng mới và dead tuple; nếu cột cập nhật không nằm trong index nào và trang còn chỗ thì là HOT update, không ghi thêm entry index, page pruning dọn mà không cần vacuum. Em giữ bảng heartbeat hẹp, không index `last_seen_at`, đặt fillfactor khoảng 80–90, theo dõi `n_tup_hot_upd / n_tup_upd`. Nếu vẫn nặng, giữ last_seen trong Redis và flush xuống PG theo lô mỗi phút, vì độ chính xác tới giây không cần bền.

**Hỏi sâu 2:** Trạng thái lệnh dùng enum Postgres hay text + CHECK?
**Trả lời:** Enum gọn (4 byte) nhưng chỉ thêm được giá trị, không xoá được; lookup table hoặc text + CHECK linh hoạt hơn khi máy trạng thái còn đổi. Dự án dùng 21 enum Prisma và phải nạp chúng theo tên có quote trong `AfterConnect` của pgx ([pool.go](../../internal/platform/pg/pool.go)); với control plane còn tiến hoá nhanh, em chọn text + CHECK.

**Hỏi sâu 3:** Policy lưu jsonb hay bảng chuẩn hoá?
**Trả lời:** Policy là tài liệu cấu hình đọc nguyên khối và gửi xuống agent, nên jsonb có version bất biến là hợp, kiểm schema ở tầng ứng dụng. Chỉ thêm GIN nếu thật sự truy vấn bên trong (ví dụ tìm policy chứa rule X), và lưu ý `->>'key' = 'x'` không dùng được GIN `jsonb_ops`, phải dùng `@>` hoặc expression index.

**Bẫy:** Đưa telemetry vào PostgreSQL, quên index FK phía con, hoặc dùng `timestamp` cho thời điểm.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục thiết kế schema, index, HOT.

### S-21. PostgreSQL · Một truy vấn đang 5ms bỗng thành 2 giây sau khi dữ liệu tăng. Em chẩn đoán plan tệ thế nào?

**Ý chính cần nói:**
- Quy trình: pg_stat_statements tìm câu tốn tổng thời gian nhất → `EXPLAIN (ANALYZE, BUFFERS)` với tham số thật → so `rows` ước lượng với `actual rows × loops`.
- Nguyên nhân hay gặp: statistics cũ, cột tương quan (planner nhân selectivity như độc lập), generic plan sau 5 lần thực thi prepared statement, partial index không dùng được với tham số bind.
- Công cụ sửa: ANALYZE, `SET STATISTICS`, `CREATE STATISTICS` (dependencies, ndistinct, mcv), `plan_cache_mode`, viết lại truy vấn.
- `= ANY($1::uuid[])` thay `IN ($1..$n)` để câu SQL ổn định (spec §7.8 của dự án).

**Trả lời mẫu:** Em không đoán. Bước một, pg_stat_statements xếp theo `total_exec_time` để chắc đây là câu đáng sửa, và xem `mean_exec_time`, `shared_blks_read`, `temp_blks_written`. Bước hai, `EXPLAIN (ANALYZE, BUFFERS)` với đúng tham số chậm (DML thì bọc `BEGIN ... ROLLBACK` vì ANALYZE chạy thật). Đọc từ node trong cùng ra, so `rows` ước lượng với `actual rows` nhân `loops`; lệch trên 10 lần là đầu mối. `Rows Removed by Filter` lớn nghĩa là index không lọc đủ; `external merge Disk` là tràn `work_mem`; `Heap Fetches` cao ở index-only scan là visibility map cũ.

Bước ba, tìm vì sao ước lượng sai. Statistics cũ: autovacuum chỉ ANALYZE sau khoảng 10% bảng thay đổi (scale factor 0.1), bảng tăng nhanh có thể lệch. Cột tương quan: planner mặc định coi điều kiện trên nhiều cột là độc lập rồi nhân selectivity; với EDR, `tenant_id` và `host_group_id` tương quan mạnh, nên ước lượng thấp hàng chục lần và planner chọn nested loop sai. `CREATE STATISTICS ... (dependencies, mcv) ON tenant_id, host_group_id` sửa đúng chỗ đó. Generic plan: prepared statement chạy 5 lần đầu bằng custom plan, sau đó có thể chuyển sang generic plan; với dữ liệu lệch (một tenant chiếm 80% dòng), generic plan tệ với tenant lớn, và không chứng minh được predicate của partial index nên bỏ qua nó. `plan_cache_mode = force_custom_plan` là lối thoát.

Liên hệ dự án: pgx mặc định dùng named prepared statement, nhưng dự án đặt `QueryExecModeCacheDescribe` vì đi qua PgBouncer transaction mode ([pool.go](../../internal/platform/pg/pool.go) dòng 83). Câu đi qua unnamed statement nên mỗi lần plan với giá trị thật, rủi ro generic plan thấp hơn. Và spec §7.8 ([spec tổng](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md)) chọn `= ANY($1::uuid[])` thay `IN ($1,…,$n)` (ví dụ [category.sql](../../db/query/catalog/category.sql) dòng 45): IN sinh câu SQL khác nhau theo độ dài danh sách, làm cache prepared statement thrash và làm loãng pg_stat_statements; ANY là một câu cho mọi độ dài. Một số đo thật của dự án: keyset của Prisma nằm ở Filter thay vì Index Cond, trang đầu 0,07 ms nhưng cursor giữa bảng 22,6 ms vì bỏ 29.599 dòng ([khảo sát sp1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md) dòng 560–562). Sửa là keyset row-value `(created_at, id) < ($1, $2)` khớp `idx_pv_listing`.

**Hỏi sâu 1:** Ép planner dùng index được không?
**Trả lời:** PostgreSQL không có hint gốc. `SET enable_seqscan = off` chỉ để chẩn đoán xem plan dùng index thật sự nhanh hơn không. PG19 có `pg_plan_advice` và `pg_stash_advice` gắn advice theo query id mà không sửa app; pg_hint_plan là extension bên thứ ba. Cách bền là sửa statistics hoặc cách viết truy vấn.

**Hỏi sâu 2:** `= ANY` với mảng 10.000 phần tử có vấn đề gì?
**Trả lời:** Câu ổn định nhưng planner vẫn phải ước lượng theo kích thước mảng, và gửi mảng lớn tốn băng thông. Với tập lớn em cân nhắc bảng tạm hoặc JOIN với `unnest($1::uuid[])`, và đo bằng EXPLAIN.

**Hỏi sâu 3:** Tăng `work_mem` để hết tràn đĩa có phải là cách sửa?
**Trả lời:** Thường không phải gốc. `work_mem` (mặc định 4MB) áp dụng cho mỗi node sort/hash của mỗi kết nối, 30 kết nối nhân nhiều node có thể OOM. Ở dự án, trang 2 của sort popular tràn 25MB vì Prisma kéo khoảng 50.000 dòng rồi cắt trang trong bộ nhớ Node; sửa đúng là LIMIT trong SQL và keyset, không phải tăng work_mem.

**Bẫy:** Đọc `actual time` mà quên nhân `loops`, hoặc chạy `EXPLAIN ANALYZE` một câu DELETE trên production không bọc transaction.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục tối ưu truy vấn, statistics, prepared statement. Tình huống liên quan: câu 17, 19 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-22. PostgreSQL · Lock contention và hot row: tồn kho flash sale, vote review

**Ý chính cần nói:**
- Một dòng nóng làm mọi transaction ghi nó xếp hàng tuần tự trên row lock; thông lượng tối đa khoảng 1 / thời gian giữ lock.
- UPDATE có điều kiện nguyên tử an toàn ở Read Committed nhờ đánh giá lại WHERE trên phiên bản mới (EvalPlanQual).
- Giảm thời gian giữ lock (không gọi mạng trong tx), chia nhỏ tài nguyên nóng (bucket), hoặc đưa lên Redis Lua rồi đối soát.
- Dự án: vote review dùng `SELECT ... FOR UPDATE` trên dòng review; flash sale bên Nest dùng Lua Redis.

**Trả lời mẫu:** Em hiểu hot row qua cơ chế khoá dòng. Ở Read Committed, `UPDATE inventories SET available = available - $2 WHERE sku_id = $1 AND available >= $2 RETURNING available` là đúng về logic: transaction thứ hai gặp dòng đang bị khoá sẽ chờ, rồi đánh giá lại WHERE trên phiên bản mới, nên không bán âm và không lost update. Nhưng đúng chưa phải là nhanh. Mọi transaction ghi cùng dòng phải xếp hàng tuần tự, nên thông lượng của dòng đó bị chặn trên bởi nghịch đảo thời gian giữ lock. Nếu transaction giữ lock 5ms (gồm cả các câu khác trong tx và round-trip), dòng đó tối đa khoảng 200 lần ghi mỗi giây, bất kể máy mạnh thế nào. Đây là phép tính, không phải số đo.

Nên cách sửa xoay quanh ba hướng. Một, rút ngắn thời gian giữ lock: câu ghi dòng nóng đặt cuối transaction, không gọi mạng (MQ, HTTP) khi đang giữ lock, đó cũng là bài học outbox publisher ở câu S-30. Hai, chia nhỏ tài nguyên: tồn kho chia thành nhiều bucket, mỗi request chọn ngẫu nhiên một bucket còn hàng. Ba, đưa phần nóng khỏi PostgreSQL: bên Nest, flash sale dùng hai script Lua nguyên tử trên Redis (`flash_purchase.lua`, `flash_compensate.lua`) rồi đối soát về DB; SP5 chưa port sang Go. CHECK `sold_count <= allocated_stock` trong schema là lưới an toàn cuối cùng.

Vote review là ví dụ em đã port: [review.sql](../../db/query/catalog/review.sql) dòng 116 có `SELECT id FROM catalog.product_reviews WHERE id = ... FOR UPDATE` để tuần tự hoá các vote trên một review, port nguyên từ Nest. Một review nổi tiếng nhận hàng nghìn vote thì các vote xếp hàng trên đúng dòng đó. Hướng sửa sau cutover: ràng buộc `uniq_review_vote (review_id, user_id)` đã chặn vote trùng, nên bộ đếm có thể cập nhật bằng một UPDATE nguyên tử không cần SELECT FOR UPDATE trước, hoặc cộng dồn bất đồng bộ. Câu 20 trong file 50 tình huống luyện đúng quyết định có bỏ khoá hay không.

**Hỏi sâu 1:** Làm sao thấy lock contention trên production?
**Trả lời:** `pg_stat_activity` với `wait_event_type = 'Lock'`, nối `pg_locks` để biết ai chặn ai; `log_lock_waits` ghi lần chờ vượt `deadlock_timeout` (mặc định 1s). PG19 có view `pg_stat_lock`. Phía app, histogram thời gian transaction theo route.

**Hỏi sâu 2:** Sao không SELECT rồi UPDATE cho dễ đọc?
**Trả lời:** Hai câu tách rời ở Read Committed là race kinh điển: hai transaction cùng đọc còn 1, cùng trừ, ra âm hoặc lost update. Muốn tách thì phải `SELECT ... FOR UPDATE`; còn không thì gộp điều kiện vào UPDATE có guard.

**Hỏi sâu 3:** Deadlock khi một transaction khoá nhiều SKU?
**Trả lời:** Hai transaction khoá cùng hai dòng theo thứ tự ngược nhau thì deadlock; PG phát hiện sau `deadlock_timeout` và huỷ một bên với mã 40P01. Phòng bằng khoá theo thứ tự nhất quán (sắp id trước khi `FOR UPDATE`), và app retry cả transaction khi gặp 40P01.

**Bẫy:** Đề xuất Serializable để giải hot row: Serializable không làm dòng bớt nóng, chỉ đổi chờ thành abort và retry.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục transaction và khoá. Tình huống liên quan: câu 20, 28 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-23. PostgreSQL · Serializable (SSI) hay khoá tường minh? Retry viết thế nào trong Go?

**Ý chính cần nói:**
- Read Committed: snapshot mỗi câu; Repeatable Read: snapshot cả tx, không phantom nhưng vẫn write skew; Serializable: SSI phát hiện write skew bằng predicate lock không chặn, báo 40001.
- Khoá tường minh (`FOR UPDATE`, advisory lock, UNIQUE) cho bất biến cục bộ, rẻ và dễ đoán; SSI cho bất biến trải nhiều dòng khó khoá.
- Dùng RR hay Serializable thì app phải retry **cả closure transaction** khi gặp 40001 (và 40P01), không chỉ câu lỗi.
- Tác dụng phụ ra ngoài (gửi mail, publish) không được nằm trong closure sẽ retry.

**Trả lời mẫu:** Em chọn theo dạng bất biến. Bất biến trên một dòng (tồn kho không âm, đếm lượt dùng coupon) thì UPDATE có guard ở Read Committed là đủ. Bất biến "mỗi user một bản ghi" thì UNIQUE: dự án có `voucher_wallets (user_id, coupon_id)` chặn write skew kiểu hai transaction cùng kiểm "chưa nhận" rồi cùng insert. Bất biến trên một tài nguyên logic không phải dòng (cây danh mục) thì advisory lock: dự án dùng `pg_advisory_xact_lock(hashtext($1))` cho khoá cây category, và giữ `hashtext` ở phía server để key trùng với Nest, nếu không hai backend sẽ không loại trừ nhau ([lock.go](../../internal/platform/pg/lock.go)).

Serializable dành cho bất biến trải nhiều dòng mà khoá tường minh khó viết đúng, ví dụ "mỗi host group luôn có ít nhất một policy đang bật" khi hai admin cùng tắt hai policy khác nhau. SSI ghi predicate lock (SIRead) không chặn ai, theo dõi phụ thuộc đọc-ghi, và khi có thể tạo vòng thì huỷ một transaction với `40001 serialization_failure`. Cái giá: phải retry, có false positive, và tài liệu khuyên khai `READ ONLY` khi có thể.

Retry trong Go phải chạy lại toàn bộ closure, vì dữ liệu đọc lần trước đã sai:

```go
func withRetry(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	for attempt := 0; ; attempt++ {
		err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, fn)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01") && attempt < 3 {
			time.Sleep(backoff(attempt, 10*time.Millisecond, 200*time.Millisecond)) // có jitter, xem S-10
			continue
		}
		return err
	}
}
```

Điều kiện đi kèm: `fn` không được có tác dụng phụ ra ngoài DB. Muốn phát sự kiện thì ghi outbox trong cùng transaction (dự án có `outbox.Ghi(ctx, tx, ...)` trong [outbox.go](../../internal/platform/outbox/outbox.go)), retry thì outbox cũng rollback theo. Kỷ luật "store method nhận `pgx.Tx`, không nhận pool" của spec §7.5 giúp điều này: không thể vô tình ghi ra ngoài transaction.

**Hỏi sâu 1:** Repeatable Read của PostgreSQL có phantom không?
**Trả lời:** Không. Theo bảng của tài liệu PG, RR của PostgreSQL mạnh hơn chuẩn SQL, không có phantom read, nhưng vẫn có write skew. Và ở RR, UPDATE một dòng đã bị transaction khác commit thay đổi sau snapshot sẽ lỗi 40001 thay vì chờ rồi đánh giá lại như RC.

**Hỏi sâu 2:** Retry bao nhiêu lần là đủ?
**Trả lời:** Vài lần có backoff jitter; nếu vẫn lỗi thì trả lỗi rõ cho client (409 hoặc 503) thay vì retry vô hạn. Tỉ lệ 40001 cao là tín hiệu thiết kế: transaction quá dài hoặc tranh chấp quá nhiều, nên đo tỉ lệ đó.

**Hỏi sâu 3:** Có nên đặt Serializable làm mặc định toàn hệ thống cho "an toàn"?
**Trả lời:** Về đúng sai thì đơn giản hoá lý luận, nhưng mọi đường ghi phải có retry, đường nóng chịu abort nhiều hơn, và mọi tác dụng phụ phải ra khỏi transaction. Với hệ đang dùng chung DB với một backend khác (như strangler), đổi mức cô lập một phía còn làm hành vi lệch giữa hai backend. Em chọn theo từng use case.

**Bẫy:** Retry chỉ câu SQL lỗi thay vì cả transaction, hoặc gửi email bên trong closure có retry.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục isolation, advisory lock, retry.

### S-24. PostgreSQL · Cảnh báo XID wraparound lúc 2 giờ sáng. Em xử lý thế nào, và phòng ra sao?

**Ý chính cần nói:**
- Transaction ID 32-bit, khoảng 2 tỷ giá trị "quá khứ"; VACUUM phải freeze tuple cũ. `autovacuum_freeze_max_age` mặc định 200 triệu thì autovacuum chống wraparound buộc chạy.
- Gần giới hạn, server từ chối cấp XID mới: database ngừng nhận ghi.
- Thủ phạm hay gặp: transaction mở lâu, `idle in transaction`, replication slot bỏ quên, prepared transaction bỏ quên, `hot_standby_feedback` với truy vấn dài trên replica.
- Phòng: giám sát `age(datfrozenxid)`, timeout cho transaction, xử lý slot; PG14 có `vacuum_failsafe_age`, PG18 eager freezing, PG19 chấm điểm ưu tiên autovacuum.

**Trả lời mẫu:** Đầu tiên em hiểu vì sao có cảnh báo: MVCC đánh dấu mỗi tuple bằng xmin/xmax là transaction ID 32-bit. So sánh XID là so sánh vòng, chỉ khoảng 2 tỷ giá trị được coi là quá khứ, nên tuple cũ phải được VACUUM "freeze" để không bao giờ bị coi là tương lai. Khi tuổi XID cũ nhất vượt `autovacuum_freeze_max_age` (mặc định 200 triệu), autovacuum chạy chế độ chống wraparound kể cả khi đã bị tắt. Nếu vẫn không theo kịp và tiến gần giới hạn, server từ chối cấp XID mới: mọi lệnh ghi dừng.

Xử lý theo thứ tự. Một, đo: `SELECT datname, age(datfrozenxid) FROM pg_database` và tuổi `relfrozenxid` theo bảng để biết bảng nào kéo lùi. Hai, tìm cái đang chặn vacuum, vì vacuum không freeze được tuple mà một snapshot cũ còn có thể thấy: `pg_stat_activity` xếp theo `xact_start` (transaction mở hàng giờ, phiên `idle in transaction`), `pg_replication_slots` tìm slot không ai tiêu thụ, `pg_prepared_xacts` tìm prepared transaction bỏ quên, và truy vấn dài trên replica khi bật `hot_standby_feedback`. Ba, gỡ: kết thúc phiên treo (có phối hợp với chủ ứng dụng), drop slot chết sau khi xác nhận không còn consumer, rồi chạy `VACUUM (FREEZE, VERBOSE)` trên các bảng già nhất trước. Từ PG14, khi tuổi vượt `vacuum_failsafe_age`, vacuum bỏ qua các bước không thiết yếu để freeze nhanh hơn.

Phòng ngừa: cảnh báo sớm theo `age(datfrozenxid)` ở nhiều ngưỡng, đặt `idle_in_transaction_session_timeout` và (PG17+) `transaction_timeout`, giám sát slot (PG18 có thể tự drop slot idle), tune autovacuum per-table cho bảng churn cao. Liên hệ dự án: `platform.outbox_events` là bảng kiểu hàng đợi (insert, update status, cleanup xoá), churn cao, cần autovacuum aggressive per-table; và publisher Nest hiện giữ transaction trong lúc publish tới 100 message, đúng loại transaction dài làm vacuum chậm (câu S-30). Nếu sau này dùng CDC/Debezium, replication slot bị bỏ quên là rủi ro trực tiếp: WAL phình và vacuum bị chặn.

**Hỏi sâu 1:** Vì sao `idle in transaction` nguy hiểm dù nó không làm gì?
**Trả lời:** Nó giữ snapshot (và XID nếu đã ghi), nên vacuum không dọn được dead tuple mới hơn snapshot đó, bloat tăng và freeze bị chặn. Trong Go, nguồn hay gặp là quên `Commit`/`Rollback` ở một nhánh lỗi; mẫu `defer tx.Rollback(ctx)` (no-op sau Commit) chặn được, và kỷ luật truyền `pgx.Tx` vào store giúp thấy rõ phạm vi transaction.

**Hỏi sâu 2:** Bảng chỉ insert (audit log) có cần vacuum không?
**Trả lời:** Có, để freeze và cập nhật visibility map cho index-only scan. Từ PG13, autovacuum có ngưỡng theo số lần insert nên bảng chỉ insert cũng được vacuum định kỳ. Với audit partition theo tháng, partition cũ có thể freeze một lần rồi gần như đứng yên.

**Hỏi sâu 3:** `VACUUM FULL` để lấy lại chỗ có giúp không?
**Trả lời:** `VACUUM FULL` viết lại bảng dưới `ACCESS EXCLUSIVE`, chặn cả đọc, không phải công cụ lúc sự cố. PG19 có `REPACK (CONCURRENTLY)` lấy lại chỗ không chặn đọc ghi; trước đó cộng đồng dùng extension pg_repack. Lúc wraparound, việc cần là freeze, không phải thu nhỏ bảng.

**Bẫy:** Tắt autovacuum vì "nó làm chậm", hoặc chỉ chạy VACUUM mà không tìm cái đang giữ snapshot cũ.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục MVCC, VACUUM, wraparound.

### S-25. PostgreSQL · Migration không downtime trên bảng 200 triệu dòng

**Ý chính cần nói:**
- Hiểu lock level: đa số `ALTER TABLE` lấy `ACCESS EXCLUSIVE`; một lệnh đang chờ lock này chặn mọi lệnh đến sau, kể cả SELECT. Luôn đặt `lock_timeout` ngắn và retry.
- `CREATE INDEX CONCURRENTLY`: không chặn ghi, quét bảng hai lần, chờ transaction cũ, không chạy trong transaction block, thất bại để lại index INVALID.
- `ADD CONSTRAINT ... NOT VALID` rồi `VALIDATE` (chỉ `SHARE UPDATE EXCLUSIVE`); `SET NOT NULL` không quét nếu đã có CHECK `IS NOT NULL` hợp lệ (PG12+); `ADD COLUMN` default không volatile không rewrite (PG11+).
- Expand–contract: mỗi bước tương thích với bản code đang chạy; dự án có hai backend chung một DB nên đây là bắt buộc.

**Trả lời mẫu:** Em bắt đầu từ cơ chế hàng đợi lock, vì đó là cách migration "nhỏ" làm sập production: `ALTER TABLE` lấy `ACCESS EXCLUSIVE`, nếu có một SELECT dài đang chạy thì nó phải chờ, và trong lúc chờ nó chặn mọi lệnh đến sau, kể cả SELECT. Vài giây chờ là đủ làm cạn pool kết nối. Nên mọi migration của em bắt đầu bằng `SET lock_timeout = '5s'` và có retry.

Các kỹ thuật theo loại thay đổi. Thêm index: `CREATE INDEX CONCURRENTLY` ngoài transaction, theo dõi `pg_stat_progress_create_index`, kiểm `pg_index.indisvalid` sau khi xong; nếu thất bại thì `DROP INDEX CONCURRENTLY` rồi làm lại. Nó chờ mọi transaction đang giữ snapshot cũ, nên một transaction treo làm nó treo theo. Thêm ràng buộc: `ADD CONSTRAINT ... NOT VALID` (nhanh, chỉ kiểm dòng mới) rồi `VALIDATE CONSTRAINT` sau, bước này chỉ lấy `SHARE UPDATE EXCLUSIVE` nên không chặn ghi. Đặt NOT NULL: thêm CHECK `col IS NOT NULL` NOT VALID, validate, rồi `SET NOT NULL` không phải quét (PG12+). Thêm cột có default: PG11+ không rewrite nếu default không volatile, `now()` là STABLE nên dùng fast default, còn `clock_timestamp()` hay `gen_random_uuid()` thì rewrite cả bảng.

Đổi kiểu hay đổi tên cột thì expand–contract: thêm cột mới nullable, code ghi cả hai, backfill theo lô nhỏ có nghỉ, chuyển đọc sang cột mới, ngừng ghi cột cũ, rồi mới drop. Ví dụ thật của dự án: chuyển 84 cột `timestamp` sang `timestamptz` là rewrite toàn bảng, phải đi theo expand–contract. Dự án làm điều này khó hơn bình thường vì Nest và Go dùng chung một DB, Prisma sở hữu DDL: spec §6.5 nguy cơ 7 bắt mọi migration trong cửa sổ strangler phải chạy pipeline snapshot schema, `sqlc generate`, build Go trước khi apply, và CI có cổng `make sqlc-drift` chặn sqlc lệch schema.

**Hỏi sâu 1:** Tạo index trên bảng partitioned thế nào cho không khoá lâu?
**Trả lời:** `CREATE INDEX ... ON ONLY parent` (tạo index rỗng trạng thái INVALID trên bảng cha), tạo index từng partition bằng `CONCURRENTLY`, rồi `ALTER INDEX ... ATTACH PARTITION` cho từng cái; đủ hết thì index cha thành valid. Snapshot schema của dự án cho `search.search_log` có đúng mẫu `ON ONLY` + index partition.

**Hỏi sâu 2:** Backfill 200 triệu dòng thế nào để không làm hỏng replica và vacuum?
**Trả lời:** Theo lô nhỏ theo khoá (ví dụ vài nghìn dòng theo dải id), mỗi lô một transaction ngắn, có nghỉ giữa lô, theo dõi replication lag và bloat; dừng khi lag vượt ngưỡng. Transaction ngắn để vacuum dọn kịp và không giữ snapshot cũ.

**Hỏi sâu 3:** Ai được xoá cột cũ khi hai đội phát hành độc lập?
**Trả lời:** Chỉ xoá sau khi mọi bản code đang chạy (kể cả bản có thể rollback về) đã không đọc ghi cột đó, xác minh bằng log truy vấn hoặc pg_stat_statements. Với strangler của dự án, nghĩa là cả Nest lẫn Go. Câu 7 trong file 50 tình huống luyện tình huống này.

**Bẫy:** Chạy `CREATE INDEX CONCURRENTLY` trong migration tool tự bọc transaction (sẽ lỗi), hoặc quên `lock_timeout`.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục migration an toàn.

### S-26. PostgreSQL · Connection pooling ở quy mô lớn: PgBouncer, cỡ pool, và deadlock pool do audit trong transaction

**Ý chính cần nói:**
- Mỗi kết nối PG là một process backend; `max_connections` mặc định 100. Cần pool phía app (pgxpool) và thường thêm PgBouncer.
- PgBouncer transaction mode cấm trạng thái cấp phiên: SET, LISTEN, session advisory lock, PREPARE SQL; prepared statement cấp protocol cần PgBouncer ≥1.21 với `max_prepared_statements`.
- Cỡ pool theo Little's law (số kết nối ≈ thông lượng × thời gian giữ kết nối), không phải "càng nhiều càng tốt"; tổng mọi instance phải vừa giới hạn thật ở PgBouncer.
- Spec §7.5: `AuditService.log` của Nest lấy kết nối thứ hai trong lúc đang giữ transaction, dưới tải cao làm deadlock cả pool.

**Trả lời mẫu:** Em bắt đầu từ kiến trúc: PostgreSQL fork một process backend cho mỗi kết nối, nên vài nghìn kết nối là vài nghìn process, tốn RAM và tranh chấp khi nhiều kết nối cùng active. Pool phía app giới hạn số kết nối mỗi instance; PgBouncer gom tiếp nhiều instance thành ít kết nối server. Dự án đặt `DATABASE_URL` trỏ PgBouncer cổng 6432, pgxpool `MaxConns` 30 để khớp pool của Nest (mặc định pgxpool chỉ là max(4, NumCPU)), và `QueryExecModeCacheDescribe` vì transaction mode không giữ prepared statement qua transaction ([pool.go](../../internal/platform/pg/pool.go)).

Transaction mode có danh sách cấm cần thuộc: SET/RESET cấp phiên, LISTEN, cursor WITH HOLD, PREPARE/DEALLOCATE bằng SQL, session advisory lock. Hệ quả thiết kế: dự án dùng advisory lock dạng `xact` (tự nhả cuối transaction) chứ không dùng dạng session; muốn đặt tenant cho RLS thì dùng `set_config('app.tenant_id', $1, true)` trong transaction chứ không `SET`. pgx còn có cảnh báo: không dùng `QueryExecModeDescribeExec` với transaction pooling vì describe và execute có thể sang hai kết nối server khác nhau.

Cỡ pool: em dùng Little's law, số kết nối cần ≈ thông lượng truy vấn × thời gian giữ kết nối trung bình. 1.000 transaction mỗi giây, mỗi cái giữ kết nối 10ms thì chỉ cần khoảng 10 kết nối bận. Pool lớn hơn nhiều không làm nhanh hơn mà làm tranh chấp trong DB tăng. Công thức "core × 2 + số đĩa" của HikariCP là điểm khởi đầu, không phải chân lý. Trong strangler, tổng thật là (instance Go × 30) + (instance Nest × 30), tất cả đi qua PgBouncer, và `default_pool_size` của PgBouncer mới là giới hạn kết nối server thật.

Bug thật em đã nghiên cứu: spec §7.5 ② ghi `AuditService.log` của Nest gọi `this.prisma.auditLog.create(...)` fire-and-forget từ bên trong một transaction đang mở. Mỗi request giữ một kết nối cho transaction và cần thêm một kết nối cho audit. Pool hữu hạn, tải cao: mọi kết nối đều đang giữ transaction và cùng chờ kết nối thứ hai, không ai trả kết nối, pool deadlock. Quy tắc rút ra: một transaction là một kết nối; store method nhận `pgx.Tx`. Ở Go, audit chạy trong goroutine riêng với hạn 5 giây ([audit.go](../../internal/platform/audit/audit.go)), nên request không chờ kết nối thứ hai mới trả về; audit nào bắt buộc cùng transaction (anonymize ở lát 2c) thì ghi thẳng trên tx đó.

**Hỏi sâu 1:** Pool chờ lâu, có tăng từ 30 lên 100 kết nối mỗi replica không?
**Trả lời:** Trước tiên đo vì sao kết nối bị giữ lâu: truy vấn chậm, transaction dài, hay gọi mạng trong transaction. Tăng pool khi DB đang bão hoà chỉ chuyển hàng chờ từ app vào DB. Nhân 100 với số replica cả hai backend còn có thể vượt giới hạn PgBouncer. Câu 16 trong file 50 tình huống luyện đúng quyết định này.

**Hỏi sâu 2:** Muốn dùng LISTEN/NOTIFY để invalidate cache thì sao?
**Trả lời:** LISTEN cần kết nối cấp phiên, không đi được qua transaction mode. Cần một kết nối riêng đi thẳng PostgreSQL hoặc qua PgBouncer session mode. Dự án dùng Redis Pub/Sub kênh `feature-flags:invalidate` thay vì LISTEN, nên không gặp vấn đề này.

**Hỏi sâu 3:** `CacheDescribe` có rủi ro gì?
**Trả lời:** Nó cache mô tả kiểu tham số và kết quả phía client. Nếu DDL đổi kiểu cột trong khi cache còn mô tả cũ thì decode sai hoặc lỗi cho tới khi cache được làm mới. Với Prisma đổi schema trong lúc Go đang chạy, đó là lý do quy trình migration của dự án đòi build Go lại trước khi apply.

**Bẫy:** Nói "PgBouncer làm truy vấn nhanh hơn", hoặc dùng `SET` cấp phiên qua transaction mode.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục quản lý kết nối. Tình huống liên quan: câu 16 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-27. PostgreSQL · Quản lý partition: dự án đã học được gì từ NB-015?

**Ý chính cần nói:**
- Declarative partitioning (range/list/hash): xoá dữ liệu cũ bằng DETACH/DROP partition thay vì DELETE, pruning cho truy vấn theo khoá phân vùng.
- Giá phải trả: PK/UNIQUE phải chứa khoá phân vùng; partition phải tồn tại trước khi dữ liệu tới; nhiều partition làm planning chậm.
- NB-015: cron của Nest chỉ tạo partition tháng kế khoảng 6 giờ trước khi cần, lỡ một lần là mất cả tháng ghi log (tháng 07–09 đã lỡ), lỗi INSERT bị nuốt nên chỉ lộ trong log PostgreSQL.
- Bài học: tạo trước nhiều tháng, có partition DEFAULT làm lưới, cảnh báo khi partition tương lai ít, lỗi ghi phải ồn ào.

**Trả lời mẫu:** `search.search_log` của dự án là bảng `PARTITION BY RANGE (created_at)` theo tháng ([schema.sql](../../db/schema.sql) khoảng dòng 1177–1188). PK là `(id, created_at)` vì PostgreSQL bắt PK/UNIQUE trên bảng partitioned phải chứa khoá phân vùng; index tạo `ON ONLY` bảng cha rồi index từng partition, đúng mẫu tài liệu. Retention đúng cách là `DETACH PARTITION ... CONCURRENTLY` (PG14) rồi `DROP TABLE`: O(1), không sinh dead tuple, khác hẳn DELETE hàng triệu dòng rồi chờ vacuum.

NB-015 trong [nest-bugs.md](../nest-bugs.md) là bài học vận hành em hay kể: cron của Nest chỉ tạo partition tháng kế tiếp khoảng 6 giờ trước khi cần; lỡ một lần (máy suspend làm timer trễ, hoặc trễ qua 00:00Z thì tạo nhầm tháng) là cả tháng không có partition. Không có partition DEFAULT, nên mọi INSERT lỗi "no partition found", và vì lỗi INSERT bị nuốt, `/search/popular` và gợi ý rỗng dần mà không ai được báo; chỉ thấy cặp ERROR + STATEMENT trong log Postgres. Bảng NB ghi tháng 07 đến 09 đã lỡ. Cron vẫn ở Nest tới SP4; phía Go em ghi `search_log` nền và nuốt lỗi kèm cảnh báo y như Nest (có test `TestGhiSearchLog_ThieuPartition_NuotLoiVaCanhBao`), còn trạng thái partition được kiểm bằng `pg_inherits` trước mỗi lượt chụp golden và mỗi phiên shadow ([cutover-log.md](../cutover-log.md)).

Năm bài học em áp vào thiết kế mới, ví dụ bảng audit hay alert của EDR partition theo tháng. Một, tạo trước nhiều tháng, không phải "vừa kịp". Hai, có partition DEFAULT làm lưới an toàn, chấp nhận chi phí: thêm partition mới khi có DEFAULT phải quét DEFAULT để chắc không có dòng thuộc khoảng mới. Ba, cảnh báo khi số partition tương lai dưới N. Bốn, lỗi ghi phải ồn: metric và log mức error, không nuốt im lặng. Năm, lịch chạy theo giờ tường và idempotent (chạy lại không hỏng), hoặc dùng pg_partman. Thêm một chi tiết spec §7.6 nhấn mạnh: phép tính tháng của retention có unit test riêng, vì đường đó `DROP TABLE`, lệch một tháng là xoá dữ liệu còn trong hạn.

**Hỏi sâu 1:** Partition DEFAULT có nhược điểm gì?
**Trả lời:** Dữ liệu rơi vào DEFAULT nằm sai chỗ; khi tạo partition mới cho khoảng đó, PostgreSQL phải quét DEFAULT để kiểm không có dòng xung đột, và nếu có thì lệnh lỗi, phải chuyển dữ liệu trước. Nên DEFAULT là lưới an toàn kèm cảnh báo "DEFAULT có dữ liệu", không phải cơ chế chính.

**Hỏi sâu 2:** Partition theo ngày cho EDR có tốt hơn theo tháng?
**Trả lời:** Nhỏ hơn thì retention mịn hơn, nhưng số partition nhiều làm planning chậm hơn và nhiều đối tượng phải quản lý. Với dữ liệu control plane (audit, alert) theo tháng thường đủ; telemetry khối lớn thì không ở PostgreSQL. Em chọn theo truy vấn chính và yêu cầu retention.

**Hỏi sâu 3:** Bảng `search_log` dùng `gen_random_uuid()` cho id. Có vấn đề gì?
**Trả lời:** Đó là UUIDv4 ngẫu nhiên đứng đầu PK `(id, created_at)` của bảng ghi nhiều nhất, nên mỗi lần chèn rơi vào vị trí bất kỳ của B-tree trong partition: nhiều page split, working set index không vừa cache. Các bảng khác của dự án dùng UUIDv7 có thứ tự thời gian. Đây là điểm em ghi vào danh sách sửa sau cutover.

**Bẫy:** Coi partitioning là cách tăng tốc mọi truy vấn: truy vấn không có điều kiện trên khoá phân vùng phải quét mọi partition.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục partitioning.

---

## Phần 5 · Message queue, search và storage (S-28 đến S-34)

Ranh giới trung thực: phần Go của dự án mới ghi outbox trong transaction ([outbox.go](../../internal/platform/outbox/outbox.go)) và giữ một kết nối RabbitMQ chỉ để báo health ([mq.go](../../internal/platform/mq/mq.go)). Publisher, consumer, topology vẫn ở Nest (SP4). Dự án không có Kafka, ClickHouse, ILM hay data stream.

### S-28. MQ · Thiết kế pipeline telemetry EDR end-to-end

**Ý chính cần nói:**
- Luồng: agent ⇄ ingest gateway (mTLS) → log bền phân vùng theo tenant + agent → normalize/enrich → detection → alert/incident → lưu trữ nóng/lạnh → API hunting, forward SIEM/SOAR.
- Kafka hợp cho telemetry: nhiều consumer group độc lập đọc chung một bản, replay khi ra rule mới, đệm khi sink chậm. Key `tenant_id:agent_id` giữ thứ tự theo máy.
- Detection stateless chạy song song tuỳ ý; correlation có trạng thái cần partition ổn định và checkpoint state.
- Toàn vẹn: event_id do agent sinh dùng xuyên pipeline để dedup; chỉ commit offset sau khi ghi thành công; DLQ cho event parse lỗi.

**Trả lời mẫu:** Em vẽ pipeline thành các tầng có ranh giới bền. Agent gửi batch event qua gRPC bidi trên mTLS tới gateway. Gateway xác thực agent, giới hạn tốc độ theo agent và tenant, ghi vào log bền, rồi mới ACK (câu S-08). Log bền em chọn Kafka cho telemetry: topic phân vùng theo key `tenant_id:agent_id`, nên sự kiện của một máy giữ thứ tự trong một partition, điều kiện cần cho correlation theo chuỗi tiến trình. Kafka 4.x đã chạy hoàn toàn bằng KRaft, không còn ZooKeeper; `acks=all` với `min.insync.replicas=2` trên replication factor 3 chịu mất một broker mà không mất dữ liệu đã ack.

Phía sau là các consumer group độc lập đọc cùng một topic: normalize về schema chung (ví dụ ECS) và làm giàu (thông tin host, threat intel, GeoIP); detection; ghi lưu trữ; forward SIEM. Đây là lý do chính chọn Kafka thay vì queue: RabbitMQ phải fanout thành nhiều queue, nhân bản dữ liệu, và không replay được message đã ack. Khi phát hành rule mới hay sửa bug normalize, em replay từ offset cũ. Detection chia hai loại: rule đơn sự kiện và IoC match (tập băm trong bộ nhớ cập nhật nóng) chạy song song tuỳ ý; correlation có trạng thái như "Office sinh PowerShell rồi kết nối mạng trong 60 giây" cần trạng thái theo key trong cửa sổ thời gian, nên consumer phải giữ partition ổn định và checkpoint trạng thái. Giao thức consumer group mới KIP-848 (GA ở 4.0) chuyển điều phối rebalance sang broker, giảm "stop the world".

Lưu trữ chia tầng: Elasticsearch/OpenSearch cho dữ liệu nóng vài tuần cần tìm kiếm tự do; ClickHouse hoặc object storage cho lưu dài và phân tích (câu S-33). Lệnh tới agent và job nền thì em vẫn thấy RabbitMQ hoặc chính stream gRPC hợp hơn. Toàn vẹn dựa vào event_id (UUIDv7 do agent sinh): Elasticsearch dùng làm `_id` nên ghi lại là ghi đè, ClickHouse dùng ReplacingMergeTree, alert dedup theo `(rule_id, entity, window)`. Offset chỉ commit sau khi bulk ghi thành công; event parse lỗi vào DLQ topic. Trong dự án flash-sale em đã làm phần nền tương tự là outbox ghi trong transaction và bảng inbox `processed_events`; còn Kafka em chưa dùng thật, em sẽ dựng Kafka 4.x KRaft bằng Docker và viết producer/consumer với franz-go để lấp khoảng trống này.

**Hỏi sâu 1:** Một tenant lớn làm một partition nóng. Làm sao?
**Trả lời:** Key `tenant_id:agent_id` đã chia theo máy nên một tenant trải nhiều partition; nóng thật thường do một agent ồn bất thường. Em giới hạn tốc độ theo agent ở gateway, tách topic theo loại sự kiện, và theo dõi lag theo partition. Không đổi key tuỳ tiện vì sẽ phá thứ tự theo máy.

**Hỏi sâu 2:** Consumer xử lý lâu hơn `max.poll.interval.ms` thì sao?
**Trả lời:** Consumer bị coi là chết, bị đá khỏi group, rebalance xảy ra, partition giao cho consumer khác và các record chưa commit được xử lý lại. Nên mỗi lần poll phải xử lý trong ngân sách, việc nặng đẩy sang worker pool có giới hạn, và consumer phải idempotent.

**Hỏi sâu 3:** Tải gấp 10?
**Trả lời:** Song song của một consumer group bị chặn bởi số partition, nên số partition phải chọn dư từ đầu theo thông lượng mục tiêu chia thông lượng một consumer. Gateway shed sớm, agent giữ buffer, Kafka hấp thụ phần đã vào, lag tăng có cảnh báo. Ghi lưu trữ bulk theo lô lớn hơn. Em không nêu con số thông lượng tuyệt đối vì phụ thuộc phần cứng.

**Bẫy:** Vẽ ZooKeeper trong kiến trúc Kafka năm 2026, hoặc nói "Kafka đảm bảo thứ tự toàn cục".
**Ôn thêm:** [MQ và search](06-mq-search.md) mục Kafka, so sánh RabbitMQ và Kafka, pipeline EDR.

### S-29. MQ · "Exactly-once" có thật không? Effectively-once với outbox và inbox

**Ý chính cần nói:**
- At-most-once (có thể mất), at-least-once (có thể trùng). Exactly-once end-to-end với hệ ngoài không có; thực tế là at-least-once + consumer idempotent.
- Kafka EOS (idempotent producer + transactions + `read_committed`) chỉ trong phạm vi Kafka → Kafka.
- Outbox: ghi sự kiện cùng transaction nghiệp vụ để không mất; inbox (`processed_events`): dedup ở consumer cùng transaction với thay đổi nghiệp vụ để không trùng.
- Crash giữa commit và ack: redelivery xảy ra, inbox chặn.

**Trả lời mẫu:** Em trả lời thẳng: exactly-once end-to-end khi có hệ ngoài (DB, ES, email) là không có; cái làm được là effectively-once, tức at-least-once cộng xử lý idempotent. Kafka có exactly-once semantics thật, nhưng phạm vi là Kafka → Kafka: idempotent producer (bật mặc định từ Kafka 3.0) dùng producer id và sequence để broker loại bản ghi trùng do retry; transactions ghi nguyên tử nhiều partition cùng commit offset; consumer đọc `read_committed`. Ghi ra PostgreSQL hay ES vẫn cần sink idempotent.

Hai đầu của bài toán là không mất và không trùng. Không mất ở phía phát: dual-write (commit DB rồi publish MQ) luôn có cửa sổ crash ở giữa. Transactional outbox giải bằng cách INSERT sự kiện vào bảng outbox trong cùng transaction nghiệp vụ; dự án làm đúng như vậy: `outbox.Ghi(ctx, tx, ...)` là một INSERT trên transaction đang mở, cùng commit hoặc cùng rollback (dùng ở product write lát 3e). Relay publish sau đó, nên có thể publish trùng. Không trùng ở phía nhận: bảng `platform.processed_events (event_id, consumer)` với PK kép cho phép nhiều consumer khác nhau cùng xử lý một event. Consumer mở transaction, `INSERT ... ON CONFLICT DO NOTHING`; 0 dòng nghĩa là đã xử lý, ack và bỏ; 1 dòng thì làm nghiệp vụ trong cùng transaction, commit rồi mới ack. Crash sau commit mà trước ack: broker giao lại, INSERT inbox ra 0 dòng, bỏ qua. Spec §7.4 của dự án ghi chú: câu INSERT này không khai conflict target, nên nó nuốt mọi vi phạm unique, và bản port phải giữ nguyên dạng đó.

Với EDR, idempotency đi xuyên pipeline bằng event_id do agent sinh: ES dùng làm `_id`, ClickHouse dùng ReplacingMergeTree, dedup alert theo khoá cửa sổ. Một lưu ý dự án: Idempotency-Key ở tầng HTTP ([idempotency.go](../../internal/platform/idempotency/idempotency.go)) chống client retry, khác với inbox chống broker giao lại; em có cả hai tầng.

**Hỏi sâu 1:** Bảng `processed_events` lớn mãi thì sao?
**Trả lời:** Dọn theo TTL lớn hơn cửa sổ giao lại tối đa có thể xảy ra (retention của broker, thời gian DLQ có thể replay), hoặc partition theo thời gian rồi drop. Dọn sớm hơn cửa sổ đó là mở lại khả năng xử lý trùng.

**Hỏi sâu 2:** Tác dụng phụ ra ngoài như gửi email thì idempotent thế nào?
**Trả lời:** Không đưa được vào transaction DB. Cách làm là dùng idempotency key của chính dịch vụ email nếu có, hoặc ghi "đã gửi" trước theo kiểu outbox thứ hai, chấp nhận khả năng gửi trùng hiếm hoi. Bên Nest, email worker của BullMQ dedup bằng `jobId`.

**Hỏi sâu 3:** Ghi offset Kafka cùng transaction với dữ liệu trong PostgreSQL có được không?
**Trả lời:** Được: lưu offset vào bảng trong cùng transaction với dữ liệu, khi khởi động consumer seek tới offset đã lưu thay vì offset commit của Kafka. Đó cũng là một dạng effectively-once. Đánh đổi là tự quản offset và rebalance phức tạp hơn.

**Bẫy:** Nói "bật exactly-once của Kafka là xong" cho cả pipeline tới ES. Hoặc nhầm Idempotency-Key HTTP với inbox của consumer.
**Ôn thêm:** [MQ và search](06-mq-search.md) mục delivery semantics, outbox, inbox. Tình huống liên quan: câu 25 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-30. MQ · Outbox publisher giữ lock trong lúc publish. Sửa thế nào, và khi nào chuyển sang CDC?

**Ý chính cần nói:**
- Publisher Nest dùng `FOR UPDATE SKIP LOCKED` (chạy nhiều instance an toàn) nhưng giữ tới 100 row lock xuyên 100 lần publish: transaction dài, giữ kết nối, làm vacuum chậm.
- Spec §7.8 (rổ 1): gộp `UPDATE ... WHERE id = ANY($1)` và đẩy publish AMQP ra ngoài cửa sổ giữ lock.
- Mẫu đúng: claim ngắn (lease) → commit → publish có publisher confirm → đánh dấu PUBLISHED theo lô. Enum `OutboxStatus` hiện chỉ có PENDING/PUBLISHED/FAILED, nên lease phải dùng `next_retry_at` hoặc thêm giá trị enum qua Prisma.
- CDC (Debezium đọc WAL qua logical decoding): độ trễ thấp, không query bảng, nhưng thêm Kafka Connect và replication slot có thể phình WAL.

**Trả lời mẫu:** Vấn đề nằm ở spec §7.8 của dự án ([spec tổng](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md)): publisher Nest SELECT tới 100 dòng `FOR UPDATE SKIP LOCKED`, rồi publish từng message lên RabbitMQ trong khi transaction vẫn mở. SKIP LOCKED làm nó chạy đôi an toàn (spec §6.5 nguy cơ 4), nhưng mỗi vòng là một transaction kéo dài bằng tổng độ trễ 100 lần publish: giữ một kết nối PgBouncer suốt thời gian đó, giữ snapshot làm vacuum không dọn được bảng churn cao, và broker chậm là DB chịu theo.

Sửa theo ba bước, mỗi bước một transaction ngắn. Bước một, claim: chọn lô bằng SKIP LOCKED và đánh dấu đang được xử lý, commit ngay. Ở schema hiện tại, enum `platform."OutboxStatus"` chỉ có `PENDING`, `PUBLISHED`, `FAILED` ([schema.sql](../../db/schema.sql) dòng 237), và bảng không có cột `updated_at`. Nên em dùng `next_retry_at` làm lease:

```sql
WITH c AS (
  SELECT id FROM platform.outbox_events
  WHERE status = 'PENDING' AND (next_retry_at IS NULL OR next_retry_at <= $1)
  ORDER BY created_at LIMIT 100
  FOR UPDATE SKIP LOCKED)
UPDATE platform.outbox_events o SET next_retry_at = $1 + interval '60 seconds'
FROM c WHERE o.id = c.id
RETURNING o.id, o.event_type, o.payload;
```

Instance khác thấy `next_retry_at` ở tương lai nên không lấy lại; instance chết giữa chừng thì lease hết hạn và dòng tự quay lại hàng. Muốn có trạng thái `PROCESSING` tường minh thì phải thêm giá trị enum qua migration của Prisma, vì Prisma sở hữu DDL. Bước hai, publish ngoài transaction với publisher confirm (chờ broker xác nhận đã ghi), `mandatory` để biết message không route được. Bước ba, `UPDATE ... SET status = 'PUBLISHED', published_at = ... WHERE id = ANY($1::bigint[])` một câu cho cả lô; lỗi thì tăng `retry_count`, đặt `next_retry_at` có backoff, quá `max_retries` (mặc định 5) thì `FAILED` để replay tay. Hệ quả chấp nhận được: at-least-once, consumer dedup bằng `processed_events`.

CDC là phương án khi polling không đủ: Debezium đọc WAL qua logical decoding và Outbox Event Router định tuyến theo `aggregatetype`. Độ trễ thấp, không thêm tải query, không có cửa sổ lock. Đổi lại thêm Kafka Connect vào hệ thống, và replication slot là rủi ro vận hành: connector dừng thì slot giữ WAL, WAL phình và vacuum bị chặn (câu S-24). Với quy mô flash-sale, em giữ polling; với EDR có Kafka sẵn, CDC hợp lý hơn.

**Hỏi sâu 1:** Nhiều relay song song có làm đảo thứ tự sự kiện không?
**Trả lời:** Có: SKIP LOCKED phá thứ tự toàn cục, hai instance publish hai lô xen kẽ. Nếu cần thứ tự theo aggregate thì chia việc theo aggregate (advisory lock theo `hashtext(aggregate_id)`, một relay mỗi shard) hoặc để broker giữ thứ tự theo key (partition Kafka theo aggregate_id). Đa số consumer nên được thiết kế chịu được đảo thứ tự bằng version trên payload.

**Hỏi sâu 2:** Broker ngừng 40 phút thì outbox thế nào?
**Trả lời:** Nghiệp vụ vẫn commit bình thường, sự kiện tích trong outbox, partial index `outbox_pending_idx` vẫn nhỏ so với bảng. Khi broker về, relay xả theo lô có giới hạn tốc độ để không đè consumer. Đây là ưu điểm chính của outbox so với publish đồng bộ. Câu 22 trong file 50 tình huống luyện quyết định này.

**Hỏi sâu 3:** Trong strangler, Nest và Go cùng chạy publisher thì sao?
**Trả lời:** Về đúng sai thì an toàn nhờ SKIP LOCKED và consumer idempotent, nhưng spec vẫn quyết định cắt dứt điểm để log đọc được. Lease bằng `next_retry_at` phải được cả hai phía hiểu giống nhau nếu chạy song song, nên thay đổi thuật toán claim phải đi cùng lúc cắt publisher sang Go.

**Bẫy:** Đề xuất trạng thái `PROCESSING` mà không biết enum hiện tại không có, hoặc publish trong transaction "cho chắc".
**Ôn thêm:** [MQ và search](06-mq-search.md) mục outbox polling vs CDC; [PostgreSQL](05-postgresql.md) mục SKIP LOCKED. Tình huống liên quan: câu 22, 23 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-31. MQ · RabbitMQ quorum queue, poison message và replay DLQ ở quy mô lớn

**Ý chính cần nói:**
- RabbitMQ 4.0 đã xoá classic mirrored queue; HA là quorum queue (Raft, luôn durable, replication factor mặc định 3).
- Từ 4.0, quorum queue có delivery-limit mặc định 20; số lần giao nằm ở header `x-delivery-count`; vượt thì dead-letter hoặc bỏ.
- Dead-lettering mặc định at-most-once; muốn at-least-once phải dùng overflow `reject-publish`.
- Replay DLQ: phân loại lỗi, sửa gốc trước, replay có giới hạn tốc độ, consumer idempotent; prefetch 100–300 là điểm khởi đầu tài liệu gợi ý.

**Trả lời mẫu:** Nền tảng trước: RabbitMQ 4.0 đã xoá hẳn classic queue mirroring, nên nói "dùng mirrored queue cho HA" là lỗi thời. HA là quorum queue dựa trên Raft: luôn durable, không exclusive, replication factor mặc định 3, publisher confirm chỉ về khi message đã nhân bản tới đa số. Đảm bảo không mất cần đủ bộ: queue durable, message persistent, publisher confirm ở đầu vào, manual ack sau khi xử lý xong ở đầu ra, consumer idempotent.

Poison message là message làm consumer lỗi mãi, requeue vô hạn đốt CPU và chặn hàng đợi. Từ 4.0, quorum queue đặt delivery-limit mặc định 20; số lần giao lại ở header `x-delivery-count`; vượt giới hạn thì đi dead-letter exchange nếu có, không thì bị bỏ. Bẫy khi nâng cấp lên 4.x: hệ thống cũ dựa vào requeue vô hạn sẽ bắt đầu mất message sau 20 lần nếu chưa cấu hình DLX. Một chi tiết nữa: dead-lettering của quorum queue mặc định at-most-once, muốn at-least-once giữa các queue phải dùng overflow `reject-publish`. Ở consumer, em phân loại lỗi: lỗi tạm thời (timeout DB) thì nack có requeue hoặc chuyển retry queue có delay (TTL + DLX); lỗi vĩnh viễn (payload sai schema) thì reject không requeue để vào DLQ ngay, không đốt 20 lần thử.

Replay DLQ ở quy mô lớn (ví dụ 50.000 message sau sự cố): một, phân loại theo lý do (`x-death`), không replay mù; hai, sửa gốc và deploy trước; ba, replay bằng công cụ có giới hạn tốc độ, theo lô, có dry-run, để không đè consumer đang phục vụ traffic thật; bốn, consumer phải idempotent vì replay chắc chắn có message đã xử lý một phần; năm, message vẫn lỗi quay lại một DLQ riêng thay vì vòng lặp. Prefetch: tài liệu gợi ý 100–300 thường cho thông lượng tốt, 0 là không giới hạn (nguy cơ OOM consumer), quorum queue chặn prefetch ở 2.000. Dự án: Go chưa có consumer (SP4); bên Nest có consumer như `rebuild` product_view. Spec §6.5 nguy cơ 2 nói consumer phải thuộc đúng một backend tại một thời điểm, cắt theo đơn vị consumer có cờ cấu hình.

**Hỏi sâu 1:** Cần thứ tự theo agent mà vẫn muốn nhiều consumer?
**Trả lời:** Quorum queue FIFO trong một queue, nhưng nhiều consumer + prefetch > 1 + requeue thì thứ tự xử lý không còn. Chia queue theo key bằng consistent-hash exchange, mỗi queue một consumer (hoặc single active consumer); khi đó song song theo số queue và thứ tự giữ trong từng key.

**Hỏi sâu 2:** Ack bằng một channel khác channel đã nhận được không?
**Trả lời:** Không: delivery tag có phạm vi theo channel, ack nhầm channel cho lỗi "unknown delivery tag" và channel bị đóng. Trong Go với amqp091-go, mỗi worker nên có channel riêng, và thư viện không tự reconnect: phải nghe `NotifyClose`, dial lại, khai báo lại topology, tạo lại consumer. Supervisor trong `mq.go` của dự án làm đúng phần nghe `NotifyClose` và dial lại, nhưng chưa có topology hay consumer.

**Hỏi sâu 3:** RabbitMQ Stream có thay được Kafka cho telemetry không?
**Trả lời:** Stream là log append-only có nhân bản, đọc theo offset, không xoá khi đọc, nên có replay và nhiều consumer đọc chung. Với team đã vận hành RabbitMQ thì đáng cân nhắc. Em không có benchmark chính chủ 2026 so trực tiếp với Kafka nên không nêu số; quyết định dựa trên hệ sinh thái (Kafka Connect, Debezium, client) và năng lực vận hành.

**Bẫy:** Nói "dùng auto-ack cho nhanh" (tài liệu gọi là không an toàn), hoặc quên delivery-limit mặc định của 4.x.
**Ôn thêm:** [MQ và search](06-mq-search.md) mục RabbitMQ 4.x. Tình huống liên quan: câu 24, 26 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-32. Search · Thiết kế cụm Elasticsearch cho threat hunting

**Ý chính cần nói:**
- Data stream + ILM: append-only theo thời gian, rollover theo tuổi hoặc kích thước shard (ví dụ `max_primary_shard_size` 50GB), phase hot → warm → cold → frozen → delete.
- Shard cỡ 10–50GB, tránh quá nhiều shard nhỏ theo ngày × tenant.
- Mapping tường minh theo ECS, `dynamic: false` hoặc `strict` cho phần thô, `flattened` cho object nhiều khoá tuỳ ý; giới hạn `index.mapping.total_fields.limit` mặc định 1000 chống mapping explosion.
- Hunting chủ yếu là filter + aggregation (filter context không tính điểm, cache được); phân trang sâu bằng `search_after` + PIT, không from/size quá 10.000.

**Trả lời mẫu:** Em bắt đầu từ bản chất dữ liệu: telemetry là chuỗi thời gian append-only, truy vấn gần như luôn có khoảng thời gian. Nên em dùng data stream: một tên logic (ví dụ theo loại event và tenant), các backing index ẩn, ILM rollover khi shard primary đạt khoảng 50GB hoặc theo tuổi, rồi chuyển phase hot → warm → cold → frozen → delete. Retention là xoá cả index, không xoá từng document. OpenSearch có tương đương là ISM. Cỡ shard theo hướng dẫn thường nêu là 10–50GB; nhiều shard nhỏ tốn heap và cluster state, đó là bẫy phổ biến khi chia index theo ngày nhân tenant.

Mapping là chỗ dễ hỏng nhất với dữ liệu agent, vì agent mới có thể thêm thuộc tính bất kỳ. Dynamic mapping tạo field mới cho mỗi khoá lạ, tới giới hạn mặc định 1000 field thì ghi lỗi: mapping explosion. Em dùng mapping tường minh theo ECS (`@timestamp`, `host.*`, `process.*`, `file.*`, `network.*`, `event.category`), `dynamic: false` cho phần thô (vẫn lưu trong `_source`, không index), và kiểu `flattened` cho object nhiều khoá tuỳ ý. Kiểu field: `keyword` cho hash, tên tiến trình, giá trị dùng để lọc và aggregation; kiểu `ip` cho địa chỉ; `text` chỉ cho command_line, kèm sub-field `keyword` có `ignore_above`.

Truy vấn hunting phần lớn là lọc chính xác và đếm, nên đặt trong filter context (không tính điểm BM25, cache được). Phân trang sâu: from/size mặc định không vượt 10.000 hit, scroll không còn được khuyên cho phân trang sâu; dùng `search_after` với Point in Time (PIT tự thêm tiebreaker `_shard_doc`). Ghi: bulk NDJSON vài MB mỗi lô, xử lý lỗi từng item (HTTP 200 vẫn có thể `errors: true`), 429 thì retry backoff; tăng `refresh_interval` vì refresh mặc định khoảng 1 giây tốn tài nguyên. ES 9.0 bật `logsdb` index mode mặc định cho log ở deployment mới. Trong dự án flash-sale em đã làm phần tương tự ở quy mô nhỏ: ES đọc qua alias `products`, có breaker và fallback PostgreSQL FTS khi ES lỗi ([internal/search](../../internal/search/)); còn ILM, data stream thì chưa dùng.

**Hỏi sâu 1:** Cần đổi mapping một field đã có?
**Trả lời:** Không đổi tại chỗ được. Với index thường: tạo index mới đúng mapping, `_reindex`, rồi đổi alias nguyên tử bằng `_aliases` (remove + add). Với data stream: cập nhật index template, field mới có hiệu lực từ backing index sau lần rollover kế tiếp; dữ liệu cũ cần reindex nếu phải truy vấn theo mapping mới, hoặc dùng runtime field tạm.

**Hỏi sâu 2:** Analyst vừa ghi event mà tìm không thấy?
**Trả lời:** Near-real-time: document vào buffer và translog, chỉ tìm được sau lần refresh tạo segment mới. Không đặt `refresh=true` cho mỗi request vì sập thông lượng; giải thích độ trễ cho người dùng, hoặc `wait_for` ở đúng chỗ cần.

**Hỏi sâu 3:** Đa tenant: mỗi tenant một index hay chung?
**Trả lời:** Mỗi tenant một data stream cho cô lập và retention theo hợp đồng dễ, nhưng nhiều tenant nhỏ thì bùng số shard. Chung index với trường tenant và lọc bắt buộc tiết kiệm shard nhưng cô lập kém, noisy neighbor dễ hơn. Thực tế lai: tenant lớn riêng, tenant nhỏ gom chung (câu S-34).

**Bẫy:** Aggregation trên field `text` (lỗi fielddata), dùng from/size cho phân trang sâu, hoặc để dynamic mapping mặc định với dữ liệu agent.
**Ôn thêm:** [MQ và search](06-mq-search.md) mục Elasticsearch/OpenSearch. Tình huống liên quan: câu 45 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-33. Storage · Chọn Elasticsearch, OpenSearch hay ClickHouse cho telemetry, kể cả chuyện giấy phép

**Ý chính cần nói:**
- ES/OpenSearch: inverted index trên Lucene, mạnh full-text tự do, highlight, truy vấn ad-hoc độ trễ thấp trên dữ liệu nóng.
- ClickHouse: lưu cột, MergeTree, primary index thưa (một entry mỗi granule 8.192 dòng), rất mạnh aggregation trên khối lớn, chi phí lưu thấp nhờ nén cột; yếu ở full-text relevance và sửa xoá từng dòng.
- Giấy phép: Elastic đổi Apache 2.0 sang SSPL/ELv2 năm 2021, thêm AGPL làm lựa chọn năm 2024; OpenSearch là fork, Apache 2.0, thuộc Linux Foundation, 3.0 phát hành 05/2025 trên Lucene 10.
- Kiến trúc lai: nóng vài tuần ở ES/OpenSearch, toàn bộ thời hạn ở ClickHouse hoặc object storage.

**Trả lời mẫu:** Em so theo dạng truy vấn chứ không theo độ nổi tiếng. Threat hunting có hai kiểu. Kiểu một là tìm tự do: "command line nào chứa chuỗi base64 này", cần inverted index, phân tích văn bản, highlight; đó là sở trường của Elasticsearch/OpenSearch. Kiểu hai là phân tích khối lớn: "top 20 tiến trình hiếm nhất trên 10.000 máy trong 30 ngày", tức quét vài cột và aggregate hàng tỉ dòng; đó là sở trường của ClickHouse. ClickHouse lưu mỗi cột riêng và nén riêng, dữ liệu chia thành part bất biến được merge nền, primary index thưa theo `ORDER BY` với một entry mỗi granule 8.192 dòng. Bảng telemetry mẫu em sẽ đề xuất: `PARTITION BY toYYYYMMDD(ts) ORDER BY (tenant_id, event_type, agent_id, ts) TTL ts + INTERVAL 90 DAY`, `LowCardinality(String)` cho cột ít giá trị. Hai điểm vận hành phải nhớ: không insert từng event (mỗi insert đồng bộ tạo một part, nhiều insert nhỏ thành lỗi "too many parts"), phải gom lô hoặc bật async insert; và ReplacingMergeTree chỉ loại trùng khi merge, cần `FINAL` hoặc `argMax` nếu muốn chắc.

Về giấy phép, vì đây là sản phẩm thương mại đóng gói cho khách hàng, em kiểm trước khi chọn. Elastic đổi từ Apache 2.0 sang SSPL/ELv2 năm 2021; ngày 29/08/2024 công bố thêm AGPL làm một lựa chọn bên cạnh ELv2 và SSPL. AWS fork Elasticsearch 7.10.2 thành OpenSearch, Apache 2.0, nay thuộc OpenSearch Software Foundation dưới Linux Foundation; OpenSearch 3.0 phát hành 06/05/2025, cùng chạy Lucene 10 như ES 9.x. API hai bên đã phân kỳ, client không còn tương thích hoàn toàn, nên chọn một bên là cam kết lâu dài. Em không đưa ra kết luận pháp lý; em đưa các điểm đó cho bộ phận pháp chế quyết, đặc biệt nếu sản phẩm phân phối on-prem.

Đề xuất của em cho EDR: kiến trúc lai. Hot 7–30 ngày ở ES hoặc OpenSearch cho tìm kiếm tự do, toàn bộ thời hạn (90–365 ngày tuỳ hợp đồng) ở ClickHouse hoặc object storage cho phân tích và điều tra hồi cứu, cả hai nạp từ cùng Kafka bằng hai consumer group. Notes của em không có số so sánh chi phí lưu trữ chính chủ giữa ES và ClickHouse, nên em không nêu tỉ lệ nén cụ thể; em sẽ đo trên dữ liệu thật. Dự án flash-sale chỉ dùng ES cho tìm sản phẩm, chưa dùng ClickHouse.

**Hỏi sâu 1:** ClickHouse có full-text không?
**Trả lời:** Notes của em ghi trạng thái full-text index của ClickHouse ở 12/2026 là cần kiểm lại, nên em không khẳng định. Em thiết kế không phụ thuộc vào nó: full-text ở ES/OpenSearch, ClickHouse cho cột có cấu trúc.

**Hỏi sâu 2:** Vì sao không chỉ dùng một hệ cho đơn giản?
**Trả lời:** Một hệ thì đơn giản vận hành hơn, và với quy mô nhỏ em sẽ bắt đầu bằng một hệ. Khi dữ liệu và thời hạn lưu tăng, chi phí lưu ES cho dữ liệu lạnh và hiệu năng aggregation trên khối lớn là lý do tách. Quyết định dựa trên số đo chi phí và truy vấn thật, không phải trước.

**Hỏi sâu 3:** Ghi trùng vào ClickHouse do at-least-once?
**Trả lời:** Dùng ReplacingMergeTree theo event_id, chấp nhận trùng tạm thời trước khi merge; truy vấn cần chính xác thì `FINAL` hoặc `argMax`. Hoặc dedup sớm ở consumer theo cửa sổ.

**Bẫy:** Trả lời theo cảm tính "ClickHouse nhanh hơn ES", hoặc bỏ qua giấy phép với sản phẩm phân phối cho khách hàng.
**Ôn thêm:** [MQ và search](06-mq-search.md) mục ClickHouse, ES vs ClickHouse, giấy phép.

### S-34. Storage · Cô lập noisy neighbor trong pipeline đa tenant

**Ý chính cần nói:**
- Noisy neighbor: một tenant tăng tải làm chậm tenant khác ở tài nguyên chung (gateway, partition, consumer, shard, kết nối DB).
- Cô lập theo tầng: giới hạn tốc độ theo tenant và agent ở gateway; làn riêng (bulkhead) cho tenant lớn; ưu tiên alert hơn telemetry.
- Đo theo tenant: lag, độ trễ event-tới-alert, tỉ lệ bị shed; không có số theo tenant thì không cô lập được.
- Lưu trữ: tenant lớn có data stream/partition riêng; tenant nhỏ gom chung.

**Trả lời mẫu:** Em nhìn vấn đề như tài nguyên chung theo từng tầng, và ở mỗi tầng hỏi "nếu tenant A tăng 50 lần thì tenant B mất gì". Ở gateway: giới hạn tốc độ theo tenant và theo agent bằng token bucket. Dự án có token bucket bằng Lua trên Redis theo chủ thể và tên ([token_bucket.lua](../../internal/platform/ratelimit/token_bucket.lua)), cùng ý tưởng áp được cho tenant; vượt hạn mức thì `RESOURCE_EXHAUSTED`, agent của tenant đó giữ buffer, tenant khác không bị ảnh hưởng. Ở log bền: key `tenant_id:agent_id` chia tải ra nhiều partition, nhưng mọi tenant vẫn chung topic và consumer; khi một tenant chiếm phần lớn, lag tăng cho tất cả. Nên em tách làn: tenant lớn có topic hoặc consumer group riêng (bulkhead), tenant nhỏ gom chung.

Ở xử lý: worker pool riêng theo lớp ưu tiên, alert và lệnh không bao giờ đứng sau telemetry thường. Đây là cùng nguyên tắc với chia làn semaphore ở câu S-09. Ở lưu trữ: tenant lớn có data stream riêng trong ES để shard, retention và tải truy vấn tách biệt; truy vấn hunting nặng của một tenant có giới hạn thời gian và đồng thời để không chiếm hết tài nguyên tìm kiếm. Ở PostgreSQL control plane: một tenant chạy báo cáo nặng không được chiếm pool kết nối, nên truy vấn báo cáo đi replica hoặc pool riêng.

Điều kiện tiên quyết là đo theo tenant: lag theo tenant, độ trễ từ event tới alert theo tenant, tỉ lệ bị shed theo tenant, chi phí lưu theo tenant. Nhưng cẩn thận cardinality: đưa `tenant_id` vào nhãn metric thì ổn với vài trăm tenant, đưa `agent_id` vào nhãn Prometheus thì nổ chuỗi thời gian. Câu 47 trong file 50 tình huống là tình huống "một tenant gấp 50 lần", em dùng nó để luyện phần quyết định khi đang có sự cố; câu này em trả lời phần thiết kế phòng trước.

**Hỏi sâu 1:** Giới hạn cứng theo tenant có làm mất dữ liệu bảo mật quan trọng không?
**Trả lời:** Giới hạn ở gateway chỉ làm agent giữ lại trong buffer, chưa mất. Nếu kéo dài, agent bỏ theo ưu tiên (giữ alert, bỏ telemetry thường) và báo số đã bỏ. Hạn mức nên theo hợp đồng và có cảnh báo cho cả khách hàng lẫn đội vận hành trước khi chạm.

**Hỏi sâu 2:** Fair scheduling giữa tenant trong một consumer làm thế nào?
**Trả lời:** Thay vì xử lý theo thứ tự đến, consumer giữ hàng đợi con theo tenant và lấy luân phiên có trọng số, để tenant ồn không chiếm hết lượt. Đánh đổi là phức tạp hơn và có thể đảo thứ tự giữa tenant (không sao, chỉ cần giữ thứ tự trong một agent).

**Hỏi sâu 3:** Tenant lớn tăng gấp 10 vĩnh viễn thì sao?
**Trả lời:** Đó không còn là noisy neighbor mà là capacity planning: chuyển tenant sang làn riêng, tăng partition cho topic của họ, tách data stream, và cập nhật hạn mức theo hợp đồng mới. Cô lập là để bảo vệ trong lúc chờ capacity, không thay capacity.

**Bẫy:** Chỉ nói "scale thêm máy" mà không có cơ chế cô lập, hoặc đưa ID có cardinality cao vào nhãn metric.
**Ôn thêm:** [MQ và search](06-mq-search.md) mục pipeline EDR. Tình huống liên quan: câu 47 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

---

## Phần 6 · API và bảo mật (S-35 đến S-39)

### S-35. Security · Thiết kế phân quyền cho console EDR đa tenant

**Ý chính cần nói:**
- RBAC (role → permission) làm khung; ABAC thêm phạm vi theo tenant, host group và ngữ cảnh ("analyst chỉ chạy lệnh trên host group được giao").
- Lỗi số một thực tế là thiếu kiểm theo đối tượng (BOLA/IDOR, API1:2023) và theo chức năng (BFLA, API5:2023). Kiểm ownership ngay trong truy vấn.
- Cô lập tenant: `tenant_id` trong mọi truy vấn + PostgreSQL Row Level Security làm lưới an toàn, đặt tenant bằng `set_config(..., true)` trong transaction (hợp PgBouncer).
- Deny by default, fail closed khi kiểm quyền lỗi, test tự động chéo tenant.

**Trả lời mẫu:** Em thiết kế ba lớp. Lớp một, RBAC: role như Admin, Analyst, Responder, Viewer gán tập permission dạng `resource:action`. Dự án flash-sale có đúng khung này: 62 permission ([authz.go](../../internal/platform/authz/authz.go)), map role → set `perms:<role>` trong Redis dùng chung với Nest, guard Perm theo route ([perm.go](../../internal/platform/guard/perm.go)). Lớp hai, ABAC theo phạm vi: quyền "chạy remote command" chỉ có nghĩa trên host group được giao, nên mỗi lần kiểm là (user, action, resource, context): resource thuộc tenant nào, host group nào, lệnh mức nguy hiểm nào. Nếu quan hệ phức tạp (MSSP quản lý nhiều khách hàng, uỷ quyền tạm) thì cân nhắc mô hình quan hệ kiểu Zanzibar (OpenFGA, SpiceDB) hoặc policy engine (OPA, Cedar, Casbin); em bắt đầu đơn giản và chỉ thêm engine khi luật vượt khả năng code thường.

Lớp ba là kiểm theo đối tượng, nơi hệ thống thật hay thủng. Endpoint nhận `host_id` phải kiểm host đó thuộc tenant của người gọi, và em đặt điều kiện ngay trong truy vấn: `WHERE id = $1 AND tenant_id = $2`, không có dòng thì 404 để không lộ sự tồn tại. Guard Ownership của dự án ([chusohuu.go](../../internal/platform/guard/chusohuu.go)) là phiên bản nhỏ: ADMIN qua, thiếu id thì 403, không phải chủ thì 403, lỗi khi kiểm thì 500 tức fail closed, và thiếu dependency thì panic ngay lúc dựng route. Dưới cùng là Row Level Security: `ENABLE` + `FORCE ROW LEVEL SECURITY`, policy so `tenant_id` với `current_setting('app.tenant_id')`, và mỗi transaction đặt `set_config('app.tenant_id', $1, true)` (cục bộ trong transaction, an toàn với PgBouncer transaction mode). RLS không thay kiểm quyền ở app, nó chặn đúng một loại lỗi: quên `WHERE tenant_id`.

Hai bài học từ dự án. Một, NB-047 trong [nest-bugs.md](../nest-bugs.md): role USER có `payment:read` nên người mua đọc được giao dịch thanh toán của người khác. Đó là Broken Access Control (A01) nằm trong dữ liệu cấu hình chứ không trong code; em port nguyên vì dữ liệu `perms:<role>` dùng chung hai backend, và xếp ưu tiên sửa đầu tiên sau cutover. Hai, middleware xác thực ở Go là opt-in theo route ([middleware.go](../../internal/platform/authn/middleware.go)): quên gắn thì route chặt hơn, nhưng không có nguồn sự thật toàn cục "route nào cần auth", nên em muốn thêm test cấp router liệt kê route công khai đã biết và khẳng định mọi route khác đều có middleware.

**Hỏi sâu 1:** Vì sao không chỉ dùng RLS cho gọn?
**Trả lời:** RLS chỉ biết những gì đặt vào phiên DB (tenant, role DB), không biết luật nghiệp vụ như ownership trong tenant, trạng thái đối tượng, host group được giao. App thường kết nối bằng một role chung. Chủ bảng và role có BYPASSRLS bỏ qua RLS trừ khi `FORCE`. Nên RLS là defense in depth.

**Hỏi sâu 2:** 404 hay 403 khi truy cập tài nguyên của tenant khác?
**Trả lời:** RFC 9110 cho phép trả 404 khi không muốn tiết lộ tài nguyên tồn tại. Giữa các tenant, em trả 404 để chống dò ID. Trong cùng tenant mà thiếu quyền thì 403 rõ ràng hơn cho người dùng hợp lệ.

**Hỏi sâu 3:** Cache quyền trong Redis, Redis lỗi thì sao?
**Trả lời:** Kiểm quyền phải fail closed: lỗi đọc quyền thì từ chối (dự án trả 500 ở Ownership khi kiểm lỗi, và kiểm phiên lỗi Redis cũng trả 500). Fail open ở phân quyền là A10:2025 Mishandling of Exceptional Conditions. Khác với rate limit, nơi dự án fail-open có chủ đích.

**Bẫy:** Chỉ kiểm role ở tầng route mà không kiểm đối tượng thuộc ai, hoặc tin `tenant_id` gửi từ client.
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md) mục authorization, RLS. Tình huống liên quan: câu 35 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-36. Security · Bảo vệ remote command xuống agent

**Ý chính cần nói:**
- Lệnh từ xa là chức năng nguy hiểm nhất của EDR: chạy với quyền SYSTEM/root trên hàng nghìn máy. Phòng thủ nhiều lớp.
- Phía người ra lệnh: xác thực lại gần đây (step-up), ABAC theo host group, duyệt bốn mắt cho lệnh nguy hiểm, audit bất biến.
- Phía lệnh: ký số bởi khoá của server (khoá trong HSM), agent xác minh trước khi chạy; payload ký gồm agent_id, command_id, thời điểm phát hành và hạn hiệu lực.
- Chống replay: command_id duy nhất, hạn ngắn, agent nhớ ID đã chạy; không dùng 0-RTT; kết quả do agent ký lại.

**Trả lời mẫu:** Em thiết kế theo câu hỏi "ai phải bị xâm nhập thì lệnh giả mới chạy được", và muốn câu trả lời là "nhiều hơn một thứ". Lớp một là người ra lệnh: phiên phải xác thực gần đây cho thao tác nhạy cảm. Dự án có guard RecentAuth bắt phiên xác thực trong 15 phút cho route ghi product ([ganday.go](../../internal/platform/guard/ganday.go)); với EDR em dùng MFA step-up cho lệnh nguy hiểm. ABAC: chỉ người được giao host group mới ra lệnh được trên nhóm đó (câu S-35). Lệnh mức cao (cô lập toàn bộ một nhóm máy, chạy script tuỳ ý, gỡ agent) cần người thứ hai duyệt.

Lớp hai là bản thân lệnh. Kênh mTLS bảo vệ đường truyền, nhưng không bảo vệ khỏi một thành phần phía server bị xâm nhập chèn lệnh vào hàng đợi. Nên lệnh được ký bằng khoá riêng của dịch vụ phát lệnh (Ed25519 qua `crypto/ed25519`, khoá nằm trong HSM hoặc dịch vụ ký riêng). Payload ký gồm `agent_id` đích, `command_id`, loại lệnh, tham số, `issued_at`, `expires_at`; agent chỉ chạy khi chữ ký hợp lệ với public key được cài sẵn, đúng agent_id của mình, chưa hết hạn, và `command_id` chưa từng chạy (agent nhớ ID tới khi hết hạn). Đó là chống replay ở tầng ứng dụng, độc lập với TLS; và em không bật TLS 0-RTT trên kênh này (câu S-18).

Lớp ba là trạng thái và dấu vết. Lệnh là máy trạng thái trong PostgreSQL (PENDING → SENT → ACKED → SUCCEEDED/FAILED/EXPIRED), mỗi chuyển trạng thái là UPDATE có guard (câu S-20). Agent trả kết quả kèm chữ ký bằng khoá của agent. Audit ghi ai, lệnh gì, máy nào, ai duyệt, kết quả, ghi cùng transaction với việc tạo lệnh, và được bảo vệ chống sửa: quyền DB chỉ INSERT, chuỗi hash (mỗi bản ghi chứa hash bản trước), đẩy gần thời gian thực ra kho ngoài (SIEM hoặc lưu trữ WORM). Dự án có audit fire-and-forget nuốt lỗi kiểu Nest ([audit.go](../../internal/platform/audit/audit.go)); với lệnh EDR, em sẽ không chấp nhận "audit lỗi mà lệnh vẫn chạy", câu 40 trong file 50 tình huống luyện đúng quyết định này.

**Hỏi sâu 1:** Khoá ký lệnh bị lộ thì sao?
**Trả lời:** Agent phải hỗ trợ xoay khoá: tập public key tin cậy có phiên bản, một lệnh xoay khoá được ký bằng khoá gốc offline. Thiết kế phân tầng giống PKI: khoá gốc offline chỉ dùng ký khoá vận hành, khoá vận hành ngắn hạn. Không có cơ chế xoay thì lộ khoá nghĩa là phải cài lại agent hàng loạt.

**Hỏi sâu 2:** Agent offline 3 ngày, khi về có chạy lệnh cũ không?
**Trả lời:** Lệnh có `expires_at`; quá hạn thì agent từ chối và server đánh dấu EXPIRED. Hạn của lệnh chọn theo loại: cô lập máy có thể còn ý nghĩa sau vài giờ, "chạy script thu thập" thì không. Việc này cũng ngăn kẻ tấn công giữ lại lệnh để phát sau.

**Hỏi sâu 3:** Một IoC khớp 80.000 máy, có tự động cô lập không?
**Trả lời:** Hành động hàng loạt cần trần an toàn: giới hạn số máy mỗi lệnh tự động, vượt trần thì cần người duyệt, và triển khai theo đợt để dừng được nếu IoC là false positive. Đây là tình huống 46 trong file 50 tình huống.

**Bẫy:** Coi mTLS là đủ, hoặc thiết kế lệnh không có hạn và không có ID duy nhất.
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md) mục authorization, audit log, A08. Tình huống liên quan: câu 40, 46 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-37. Security · JWT hay session opaque ở quy mô lớn? Thu hồi thế nào?

**Ý chính cần nói:**
- JWT ký thì kiểm không cần tra cứu, nhưng sống tới `exp`; thu hồi tức thì buộc phải có state (denylist theo `jti`/`sid`, session allowlist).
- Dự án là lai: access JWT HS256 + kiểm `session:{sid}` trong Redis mỗi request, refresh token xoay vòng một lần bằng GETDEL có phát hiện dùng lại, `blocklist:sid:{sid}`.
- Pitfall JWT (RFC 8725): pin thuật toán, phân biệt loại token, kiểm `aud`/`iss`, không key denylist theo token thô.
- Ở quy mô nhiều dịch vụ: chữ ký bất đối xứng (EdDSA/ES256) + JWKS, `exp` ngắn, thu hồi đẩy qua pub/sub vào cache cục bộ.

**Trả lời mẫu:** Em không chọn phe; em chọn theo yêu cầu thu hồi. JWT ký cho phép mọi dịch vụ tự kiểm không cần gọi đâu, nhưng token sống tới `exp`. Muốn đăng xuất tức thì hay khoá tài khoản bị lộ ngay lập tức thì phải có state, lúc đó JWT không còn "stateless" thật. Session opaque thì luôn tra cứu, thu hồi tức thì, nhưng mỗi request phụ thuộc kho phiên.

Dự án là mô hình lai, và em giải thích được từng mảnh. Access token là JWT HS256 dùng chung `JWT_SECRET` với Nest; [jwt.go](../../internal/platform/authn/jwt.go) pin họ HMAC trong keyfunc (chặn alg confusion và `alg: none`), bắt buộc `tokenType == "access"` (nếu không, refresh token sống lâu dùng làm access token được, đúng điều RFC 8725 §3.12 cảnh báo), và kiểm `sub`, `sid`. Sau khi parse, middleware kiểm `session:{sid}` trong Redis mỗi request ([middleware.go](../../internal/platform/authn/middleware.go)), lỗi Redis thì trả 500, tức fail closed. Refresh token xoay vòng một lần bằng `GETDEL` nguyên tử: token cũ bị dùng lại nghĩa là có thể bị đánh cắp, thu hồi cả phiên. Đăng xuất thì xoá session và đặt `blocklist:sid:{sid}`. Denylist theo `sid` chứ không theo chuỗi token, đúng khuyến nghị OWASP JWT Cheat Sheet: key theo token thô thì biến thể của token (JWT malleability) vẫn qua được. Có cả ma trận xuyên backend X1–X8: đăng nhập ở Nest, dùng ở Go, refresh ở Go, dùng lại ở Nest.

Điểm yếu em tự nêu: chưa kiểm `aud`/`iss` (port 1:1 Nest), và HS256 dùng chung secret là ràng buộc của migration. Với EDR nhiều dịch vụ, em chuyển sang chữ ký bất đối xứng (EdDSA hoặc ES256) để dịch vụ chỉ cần public key qua JWKS, thêm `aud` theo dịch vụ, `exp` access ngắn, và thu hồi đẩy qua pub/sub vào cache cục bộ để không tra Redis mỗi request ở mọi dịch vụ. Agent thì không dùng JWT: danh tính agent là cert mTLS (câu S-14). Tích hợp SIEM/SOAR dùng OAuth client credentials với token giới hạn audience; RFC 9700 khuyên sender-constrained token (mTLS RFC 8705 hoặc DPoP) để token bị trộm khó dùng lại.

**Hỏi sâu 1:** Kiểm Redis mỗi request ở 50.000 request mỗi giây có ổn không?
**Trả lời:** Một GET Redis là rẻ, nhưng nó đưa Redis vào đường nóng của mọi request và Redis lỗi thì mọi request lỗi (fail closed). Ở quy mô đó em cân nhắc cache cục bộ ngắn hạn cho trạng thái phiên cộng sự kiện thu hồi qua pub/sub, chấp nhận độ trễ thu hồi vài giây, và quyết định độ trễ đó cùng với bộ phận bảo mật.

**Hỏi sâu 2:** Lưu access token ở đâu phía trình duyệt?
**Trả lời:** localStorage đọc được bởi mọi JS cùng origin nên XSS lấy được token. Dự án để refresh token trong cookie httpOnly, sameSite=lax, path hẹp `/api/v1/auth/refresh`, và chống CSRF bằng double-submit so sánh constant-time ([csrf.go](../../internal/platform/authn/csrf.go)). OWASP xem double-submit không ký là yếu hơn bản có ký, vì cookie có thể bị ghi từ subdomain; Go 1.25 có `http.CrossOriginProtection` dựa trên Fetch Metadata làm thêm một lớp.

**Hỏi sâu 3:** Đổi `JWT_SECRET` thì sao?
**Trả lời:** Mọi access token cũ mất hiệu lực ngay, người dùng phải refresh. Muốn xoay không gián đoạn thì cần nhiều khoá cùng lúc, chọn theo `kid` (sanitize `kid` theo RFC 8725), điều mà ký bất đối xứng + JWKS làm tự nhiên hơn. Trong strangler, đổi secret phải đồng thời hai backend.

**Bẫy:** Nói "JWT stateless nên không cần Redis" trong khi yêu cầu đăng xuất tức thì, hoặc denylist theo chuỗi token.
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md) mục authentication, JWT, CSRF. Tình huống liên quan: câu 36, 37 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-38. Security · Lập threat model cho EDR server theo OWASP Top 10:2025

**Ý chính cần nói:**
- Danh sách 2025: A01 Broken Access Control (gộp SSRF), A02 Security Misconfiguration, A03 Software Supply Chain Failures (mới), A04 Cryptographic Failures, A05 Injection, A06 Insecure Design, A07 Authentication Failures, A08 Software or Data Integrity Failures, A09 Security Logging & Alerting Failures, A10 Mishandling of Exceptional Conditions (mới).
- Map theo thành phần: console và API, gateway agent, dịch vụ cập nhật, tích hợp (webhook, threat intel feed), pipeline dữ liệu.
- Với EDR, A01, A03, A08 nặng nhất: server điều khiển hàng chục nghìn endpoint chạy quyền cao.
- Mỗi hạng mục một biện pháp cụ thể trong Go, và ví dụ thật từ dự án khi có.

**Trả lời mẫu:** Em đi theo thành phần, mỗi thành phần hỏi qua mười hạng mục, rồi giữ những rủi ro lớn nhất. A01 Broken Access Control: BOLA trên `GET /hosts/{id}` không kiểm tenant, user thường gọi được API admin; biện pháp ở câu S-35, ví dụ thật là NB-047. SSRF nay nằm trong A01: tính năng nhập URL threat intel feed hay webhook SOAR có thể bị dùng để gọi `169.254.169.254` hay dịch vụ nội bộ; trong Go em kiểm IP **sau khi resolve, ngay lúc dial** bằng `net.Dialer.Control` để chống DNS rebinding, tắt redirect, giới hạn timeout và kích thước. A02 Misconfiguration: pprof lộ qua `DefaultServeMux`, CORS phản chiếu Origin kèm credentials, thiếu timeout server; dự án có `ReadHeaderTimeout` 10s chống Slowloris và header bảo mật chép từ helmet ([security.go](../../internal/platform/middleware/security.go)). A03 Supply Chain và A08 Integrity: câu S-39. A04 Crypto: `crypto/rand` cho token, TLS 1.3, Argon2id hoặc bcrypt cho mật khẩu; dự án dùng bcrypt và so với một dummy hash khi user không tồn tại để thời gian phản hồi như nhau.

A05 Injection: SQL tham số hoá qua pgx, tên cột và hướng sort qua allowlist; dự án có `sortAllowlist` và `identQuote` trong store_dynamic (spec §7.6). Query DSL của Elasticsearch dựng bằng struct, không ghép chuỗi. XSS: NB-012 của dự án, highlight `<mark>` bọc tên không escape. A06 Insecure Design: thiếu giới hạn nghiệp vụ, như lệnh hàng loạt không có trần (câu S-36), API tìm kiếm không giới hạn `limit` (NB-010 làm breaker mở cho mọi người). A07 Authentication: brute force, phiên không hết hạn; dự án khoá theo email và IP, nhưng NB-042 cho thấy `INCR` rồi `EXPIRE` rời nhau, `EXPIRE` lỗi là khoá vĩnh viễn, sửa bằng Lua nguyên tử. A09 Logging & Alerting: có log mà không ai cảnh báo; với EDR, đăng nhập thất bại, đổi quyền, remote command phải có luật cảnh báo, log structured bằng slog có correlation id, che PII. A10 Exceptional Conditions: lỗi bị nuốt, fail open ở kiểm quyền, panic sập tiến trình; dự án có recover middleware và guard fail closed, nhưng cũng có chỗ nuốt lỗi có chủ đích như ghi search_log (NB-015 cho thấy cái giá).

Kết quả của threat model là danh sách rủi ro có chủ sở hữu và biện pháp, không phải tài liệu một lần. Em ưu tiên theo tác động nhân khả năng: với EDR, đường lệnh và đường cập nhật đứng đầu vì một lỗi ở đó nhân lên toàn bộ fleet.

**Hỏi sâu 1:** Kiểm SSRF bằng cách resolve hostname rồi kiểm IP trước khi gọi có đủ không?
**Trả lời:** Không: DNS rebinding trả IP công khai lúc kiểm và IP nội bộ lúc kết nối. Phải kiểm trong `Dialer.Control`, nơi địa chỉ đã là IP thật đang được dial, và tắt hoặc kiểm lại redirect.

**Hỏi sâu 2:** 2025 khác 2021 thế nào?
**Trả lời:** SSRF gộp vào A01; Misconfiguration từ hạng 5 lên 2; Supply Chain thành hạng mục riêng, mở rộng từ "Vulnerable and Outdated Components"; thêm A10 Mishandling of Exceptional Conditions; Logging đổi tên nhấn mạnh Alerting; Crypto, Injection, Insecure Design tụt hạng.

**Hỏi sâu 3:** Dự án port nguyên lỗi bảo mật như NB-047. Vì sao không sửa ngay?
**Trả lời:** Nguyên tắc migration là không đổi hai thứ cùng lúc: hợp đồng đóng băng, sai khác có chủ đích phải đăng ký. NB-047 nằm ở dữ liệu `perms:<role>` dùng chung hai backend, sửa một phía làm hành vi lệch, và route liên quan thuộc SP4 chưa port. Nó có test khoá hành vi, xếp sửa đầu tiên sau cutover, và trong lúc chờ có thể chặn ở tầng proxy. Đó là quản trị rủi ro có ghi chép, không phải bỏ qua.

**Bẫy:** Đọc thuộc danh sách mà không gắn được vào thành phần EDR cụ thể, hoặc nói SSRF vẫn là hạng mục riêng.
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md) mục OWASP Top 10:2025 và API Top 10:2023.

### S-39. Security · An toàn chuỗi cung ứng cho cập nhật agent, signature và rule

**Ý chính cần nói:**
- Dịch vụ cập nhật của EDR là con đường chính thức để chạy code quyền cao trên mọi endpoint; bị xâm nhập là thành "botnet hợp pháp" (A03, A08).
- Gói cập nhật ký số (Ed25519), khoá ký trong HSM, khoá gốc offline; agent xác minh trước khi áp dụng; manifest có phiên bản và hash từng file.
- Chống hạ cấp: agent không nhận phiên bản cũ hơn trừ khi có lệnh rollback được ký; rollout theo vòng canary; giữ bản cũ để rollback.
- Phía build: go.sum và checksum database, govulncheck, pin GitHub Actions theo SHA, SBOM, ký image, SLSA provenance. Cập nhật offline dùng cùng định dạng gói ký.

**Trả lời mẫu:** Em chia làm hai nửa: chuỗi tạo ra artifact, và chuỗi đưa artifact tới agent. Nửa đầu là build. Go có sẵn nền tốt: `go.sum` cộng checksum database `sum.golang.org` xác minh module không bị thay đổi, GOPROXY cache bất biến. Em thêm `govulncheck` vào CI vì nó phân tích lời gọi và chỉ báo lỗ hổng mà code thật sự gọi tới; pin GitHub Actions theo commit SHA thay vì tag; sinh SBOM; ký image và artifact (cosign/Sigstore); ghi provenance theo SLSA. Dự án flash-sale hiện có CI lint, unit, fuzz, integration, sqlc drift ([ci.yml](../../.github/workflows/ci.yml)), chưa có govulncheck hay ký artifact; em nói đó là hai bước rẻ nên thêm.

Nửa sau là phân phối, nơi EDR khác web app thường. Mỗi bản phát hành agent, gói signature hay bộ rule có một manifest: phiên bản, hash từng file, phiên bản tối thiểu được phép, thời điểm hết hạn của manifest. Manifest được ký Ed25519 bằng khoá vận hành nằm trong HSM; khoá vận hành được chứng thực bởi khoá gốc offline, để xoay được khoá vận hành mà không cài lại agent. Agent tải gói qua HTTPS (có resume, cache), nhưng tin tưởng đến từ chữ ký chứ không đến từ kênh, nên gói cập nhật offline (USB, mạng cách ly) dùng đúng định dạng đó và được xác minh y như online. Agent từ chối phiên bản thấp hơn bản đang chạy trừ khi có lệnh rollback được ký riêng: chống tấn công ép hạ cấp về bản có lỗ hổng. Mô hình này giống các khung như TUF, nhưng em chưa nghiên cứu sâu TUF nên chỉ nêu như hướng tham khảo.

Rollout theo vòng: 1% canary, rồi 10%, rồi toàn bộ, có cổng tự động dựa trên tỉ lệ heartbeat, crash, CPU của agent ở vòng trước; rollback bằng chuyển con trỏ phiên bản, không xoá bản cũ. Tinh thần giống cutover của dự án: thay đổi một bước nhỏ, đo, quay lại được bằng một thao tác (câu S-42).

**Hỏi sâu 1:** Bộ rule detection cập nhật mỗi giờ thì quy trình ký có làm chậm không?
**Trả lời:** Ký là thao tác máy, tự động trong pipeline, chậm không đáng kể. Cái chậm là kiểm thử rule: rule sai có thể gây false positive hàng loạt hoặc làm agent tốn CPU. Nên rule cũng đi theo vòng canary, chỉ ngắn hơn bản agent.

**Hỏi sâu 2:** Agent rollout làm một nhóm máy mất heartbeat, dù tỉ lệ cài thành công 99,8%. Làm gì?
**Trả lời:** Dừng rollout ngay ở vòng hiện tại, vì tỉ lệ cài thành công không đo được agent có còn sống không. Cổng rollout phải dựa trên heartbeat sau cài, không chỉ kết quả cài. Câu 49 trong file 50 tình huống luyện tình huống này.

**Hỏi sâu 3:** Khoá ký nằm trên CI runner có ổn không?
**Trả lời:** Không. Runner bị xâm nhập thì khoá lộ. Khoá ở HSM hoặc dịch vụ ký riêng, CI chỉ gửi yêu cầu ký kèm provenance, dịch vụ ký kiểm điều kiện (nhánh, người duyệt) trước khi ký, và mọi lần ký có audit.

**Bẫy:** Coi HTTPS là đủ cho tính toàn vẹn gói cập nhật, hoặc quên chống hạ cấp.
**Ôn thêm:** [API, auth, OWASP](07-api-auth-owasp.md) mục A03, A08; [Linux, Docker, Git](08-linux-docker-git.md) mục quy trình phát hành. Tình huống liên quan: câu 49 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

---

## Phần 7 · Vận hành và quy trình (S-40 đến S-42)

### S-40. Ops · Thiết kế HA và disaster recovery cho EDR server

**Ý chính cần nói:**
- Định nghĩa trước: RPO (mất tối đa bao nhiêu dữ liệu) và RTO (bao lâu khôi phục) cho từng loại dữ liệu; telemetry, cấu hình và audit có mục tiêu khác nhau.
- Dịch vụ Go không trạng thái, nhiều replica; trạng thái nằm ở PostgreSQL (streaming replica, PITR), log bền (Kafka RF3 `acks=all` `min.insync.replicas=2`, hoặc RabbitMQ quorum RF3), ES (replica + snapshot).
- PITR = base backup + WAL lưu trữ liên tục; PG17 có incremental backup (`pg_basebackup` + `pg_combinebackup`). Backup chưa thử khôi phục là chưa có backup.
- Agent buffer cục bộ biến sự cố ingest ngắn thành độ trễ chứ không thành mất dữ liệu.

**Trả lời mẫu:** Em bắt đầu bằng mục tiêu, vì HA và DR là chuyện tiền và độ phức tạp. Với EDR em tách ba loại dữ liệu: cấu hình và trạng thái điều khiển (agent, policy, lệnh, user) cần RPO gần bằng không vì mất là mất khả năng điều khiển; audit cần không mất và không sửa; telemetry chấp nhận được độ trễ, và agent có buffer nên ingest ngừng vài phút chỉ là chậm. Các con số RPO/RTO cụ thể em sẽ thống nhất với sản phẩm và khách hàng, không tự đặt.

Tầng ứng dụng: gateway và API là dịch vụ Go không trạng thái, chạy nhiều replica qua nhiều zone, có PodDisruptionBudget, readiness đúng nghĩa và graceful shutdown (câu S-12). PostgreSQL: primary cộng streaming replica; replica đồng bộ (`synchronous_standby_names`) cho RPO gần không nhưng thêm độ trễ ghi, không đồng bộ thì nhanh hơn nhưng có thể mất vài transaction cuối khi failover. PITR bằng base backup cộng lưu trữ WAL liên tục cho phép khôi phục về một thời điểm trước sự cố logic như migration xoá nhầm; PG17 có incremental backup bằng `pg_basebackup` và `pg_combinebackup` giảm chi phí backup định kỳ. Log bền: Kafka replication factor 3, `acks=all`, `min.insync.replicas=2`, `unclean.leader.election.enable=false`; hoặc RabbitMQ quorum queue RF3, confirm chỉ về khi đa số đã nhân bản. Elasticsearch: replica cho HA, snapshot cho DR, và dữ liệu nóng có thể nạp lại từ Kafka nếu retention đủ dài.

Điều em nhấn mạnh nhất: backup chưa từng khôi phục thử thì chưa phải backup. Em lên lịch diễn tập khôi phục định kỳ vào môi trường riêng, đo RTO thật, và có runbook. Liên hệ dự án: em chưa vận hành HA thật cho flash-sale; phần gần nhất là tư duy rollback trong strangler (đổi một dòng `routes.yaml` + SIGHUP) và backup bundle trước khi viết lại lịch sử git với `--force-with-lease`, kiểm tree từng commit giống hệt. Câu 48 trong file 50 tình huống hỏi đúng chỗ khó: một migration làm mất liên kết agent và policy, có khôi phục toàn bộ DB về 20 phút trước không? PITR toàn bộ sẽ mất mọi ghi hợp lệ trong 20 phút đó; thường đúng hơn là khôi phục vào instance riêng rồi chép lại phần bị hỏng.

**Hỏi sâu 1:** Failover PostgreSQL tự động có rủi ro gì?
**Trả lời:** Split-brain nếu primary cũ chưa thật sự chết mà vẫn nhận ghi; mất transaction cuối nếu replica không đồng bộ; và app phải kết nối lại đúng primary mới. Cần fencing primary cũ, chọn mức đồng bộ theo RPO, và app có retry kết nối. Đọc từ replica có replication lag, PG19 có `WAIT FOR LSN` hỗ trợ đọc-sau-ghi.

**Hỏi sâu 2:** Mất cả một region thì sao?
**Trả lời:** Cần bản sao ở region khác: replica PostgreSQL xa (thường không đồng bộ, chấp nhận RPO vài giây), backup và WAL ở object storage khác region, Kafka mirror hoặc chấp nhận replay từ buffer agent. Agent cần biết địa chỉ dự phòng. Đây là quyết định chi phí lớn, em đưa ra lựa chọn kèm giá cho sản phẩm quyết.

**Hỏi sâu 3:** Replication slot của replica logical bị bỏ quên trong DR thì ảnh hưởng gì?
**Trả lời:** Slot giữ WAL cho tới khi consumer đọc, slot chết làm WAL phình đầy đĩa và chặn vacuum, thậm chí dẫn tới nguy cơ wraparound (câu S-24). Giám sát `pg_replication_slots`, PG18 có thể tự drop slot idle.

**Bẫy:** Nói "có replica rồi nên không cần backup": replica chép cả lỗi logic như DELETE nhầm.
**Ôn thêm:** [PostgreSQL](05-postgresql.md) mục WAL, replication; [MQ và search](06-mq-search.md) mục Kafka replication, RabbitMQ quorum. Tình huống liên quan: câu 48 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

### S-41. Ops · Chiến lược observability cho EDR backend

**Ý chính cần nói:**
- Ba tín hiệu: metric (Prometheus), log có cấu trúc (slog JSON, correlation id), trace phân tán. Dự án có hai thứ đầu; trace chưa có (`trace_context` của outbox luôn null, ID-040).
- Khung đo: RED cho dịch vụ (Rate, Errors, Duration), USE cho tài nguyên (Utilization, Saturation, Errors); SLO và error budget để quyết định ưu tiên.
- SLI riêng của EDR: độ trễ từ event tới alert, consumer lag, độ tươi heartbeat agent, độ trễ giao lệnh, tỉ lệ event bị bỏ ở agent.
- Kiểm soát cardinality: không đưa `agent_id` vào nhãn metric.

**Trả lời mẫu:** Em xây observability từ câu hỏi "người dùng của mình thấy hệ thống hỏng thế nào". Với console, đó là API chậm hoặc lỗi; với khách hàng EDR, đó là alert đến muộn hoặc không đến, lệnh cô lập không tới máy. Nên SLI em chọn: độ trễ từ lúc event phát sinh trên agent tới lúc alert hiện trên console; consumer lag của từng tầng pipeline; tỉ lệ agent có heartbeat trong N phút gần nhất; độ trễ từ lúc tạo lệnh tới lúc agent ACK; và số event agent phải bỏ do buffer đầy. Mỗi SLI có SLO, và error budget còn lại quyết định đội làm tính năng hay làm độ tin cậy.

Cho từng dịch vụ em dùng khung RED: tốc độ request, tỉ lệ lỗi, phân bố thời gian (histogram, không phải trung bình). Cho tài nguyên em dùng USE: mức dùng, mức bão hoà (hàng chờ pool kết nối, độ sâu channel, CPU throttling), lỗi. Runtime Go có sẵn metric scheduler (Go 1.26 thêm `/sched/goroutines`, `/sched/threads:threads`) và GC. Dự án đã có Prometheus client_golang ([obs.go](../../internal/platform/obs/obs.go)), breaker xuất `cb_calls_total`, `cb_state`, `cb_state_transitions_total` cùng tên và nhãn với Nest để dashboard dùng chung, log JSON bằng slog có correlation id ([correlation.go](../../internal/platform/middleware/correlation.go)) và che PII bằng MaskDeep.

Khoảng trống em nói thẳng: Go chưa có OpenTelemetry, nên outbox ghi `trace_context` là null trong khi Nest ghi carrier W3C khi có span (đăng ký là ID-040 trong [intentional-diffs.md](../intentional-diffs.md)). Với pipeline EDR nhiều tầng bất đồng bộ, trace là thứ cho thấy event kẹt ở đâu, nên em sẽ lan truyền trace context qua header message (Kafka, AMQP) và qua outbox. Cuối cùng là cardinality: `tenant_id` làm nhãn metric chấp nhận được với số tenant vừa phải, nhưng `agent_id` (100k giá trị) làm nhãn Prometheus sẽ nổ số chuỗi thời gian; dữ liệu theo agent đi vào log hoặc store phân tích.

**Hỏi sâu 1:** Alert theo nguyên nhân (CPU cao) hay theo triệu chứng (SLO cháy)?
**Trả lời:** Đánh thức người trực theo triệu chứng ảnh hưởng người dùng (SLO đang cháy nhanh); nguyên nhân như CPU cao để trên dashboard giúp chẩn đoán. Alert theo nguyên nhân dễ báo động giả và mỏi cảnh báo, đó cũng là ý của A09:2025 Logging & Alerting Failures: có log mà không có cảnh báo đúng thì như không.

**Hỏi sâu 2:** Readiness trả 503 trên cả hai backend. Em tìm nguyên nhân bằng tín hiệu nào?
**Trả lời:** Readiness phụ thuộc dependency, nên xem dependency nào báo không sẵn sàng. Dự án gặp thật ngày 16/11: readiness 503 do container Elasticsearch dừng ([chẩn đoán](../superpowers/research/2026-11-16-readiness-503-diagnosis.md)). Đó cũng là lý do liveness không được kiểm dependency, nếu không K8s sẽ restart cả pod vô ích.

**Hỏi sâu 3:** Log 100k agent có nên đổ hết vào cùng hệ log với backend?
**Trả lời:** Không. Log vận hành của backend và telemetry bảo mật của agent là hai loại dữ liệu với khối lượng, thời hạn và người đọc khác nhau. Telemetry đi pipeline riêng (câu S-28); log backend có lấy mẫu cho log mức debug và giữ đủ ngắn.

**Bẫy:** Dùng trung bình thay vì percentile, hoặc đưa ID cardinality cao vào nhãn metric.
**Ôn thêm:** [Linux, Docker, Git](08-linux-docker-git.md) mục vận hành; [API, auth, OWASP](07-api-auth-owasp.md) mục A09.

### S-42. Process · Kể về việc dẫn dắt một migration rủi ro. Em rút ra bài học gì từ strangler của dự án?

**Ý chính cần nói:**
- Bối cảnh: thay NestJS bằng Go 1:1 (142 endpoint) trên cùng PostgreSQL/Redis/RabbitMQ, frontend không sửa. Tiến độ thật: 80/142 route có code Go, 26 route đang chạy mode `go` trên dev.
- Cơ chế giảm rủi ro: shadow proxy tự viết so có cấu trúc cho GET; parallel replay so cả response lẫn dump DB cho mutation; cắt từng route một; rollback bằng sửa một dòng `routes.yaml` + SIGHUP.
- Quản trị sai khác: lỗi của Nest port nguyên và ghi NB (106 dòng), sai khác có chủ đích ghi ID (40 dòng); hợp đồng đóng băng, nội tại tự do.
- Bài học: quy trình ban đầu quá chậm nên đổi sang quy trình nhanh có giữ cổng cho phần rủi ro; vẫn còn khoảng trống phải nói thật.

**Trả lời mẫu:** Đây là dự án của em: migrate backend NestJS + Prisma (27 module, 142 endpoint) sang Go, cùng một PostgreSQL, Redis, RabbitMQ, frontend không đổi. Rủi ro lớn nhất không phải viết Go, mà là thay thế một hệ đang chạy mà không ai nhận ra, và quay lại được ngay nếu sai. Em dùng mẫu strangler. Proxy `cmd/shadowproxy` tự viết trên `httputil.ReverseProxy` (dùng `Rewrite`, không dùng `Director` đã deprecated từ Go 1.26), bảng [routes.yaml](../../routes.yaml) ba mode: `nest`, `shadow` (Nest trả cho client, bản sao bắn sang Go chỉ để so), `go`. Em tự viết vì mirror của nginx hay Traefik vứt response, không so được (quyết định D10). Bảng route hot-reload bằng `atomic.Pointer` khi nhận SIGHUP, parse và validate trước rồi mới Store, nên không có khoảnh khắc request đọc bảng dở dang; rollback là sửa một dòng rồi `kill -HUP`.

Hai cơ chế kiểm chứng. GET đi shadow: so có cấu trúc, giá trị lá tuyệt đối và đúng kiểu (`"100.0000"` khác `"100"`, `null` khác thiếu key), cổng cắt là tối thiểu 200 cặp, 0 diff, ít nhất 150 cặp Nest trả 2xx ([cutover-log.md](../cutover-log.md)). Mutation không mirror được, nên em làm parallel replay: reset DB về seed, chạy kịch bản lên Nest, chụp response và dump DB, reset, chạy lên Go, so cả hai ([test/shadow/replaydiff](../../test/shadow/replaydiff/)). So dump DB quan trọng hơn response, vì bản port có thể trả 201 giống hệt mà ghi sai bảng khác. Kết quả SP3: các lát 3c đến 3g lần lượt 1157, 643, 990, 2375, 2339, 1759 cặp, đều 0 diff. Mỗi lần cắt đúng một route, một PR, một dòng trong nhật ký.

Quản trị sai khác là phần em thấy trưởng thành nhất: "hợp đồng đóng băng, nội tại tự do, sai khác có chủ đích phải đăng ký" (spec §7.8). Lỗi của Nest kể cả lỗi bảo mật được port nguyên, có test khoá, ghi vào [nest-bugs.md](../nest-bugs.md) với thứ tự ưu tiên sửa sau cutover; chỗ Go cố ý khác thì ghi vào [intentional-diffs.md](../intentional-diffs.md) để replay biết diff đó là kỳ vọng. Bài học thật: quy trình ban đầu (khảo sát, addendum, plan cho từng lát) quá chậm, nên em đổi sang quy trình nhanh với module sheet một trang và giữ quy trình đầy đủ cho phần ownership, idempotency, outbox, tiền. Và em nói thật về khoảng trống: 80/142 route có code nhưng mới 26 route chạy mode `go` trên dev; runbook cắt lát 3c–3g cho các GET cần đăng nhập không qua shadow, đó là chỗ lệch với định nghĩa hoàn thành của SP3 còn chờ quyết định; SP4 trading, SP5 flash-sale engine, SP6 realtime chưa làm; chưa có benchmark nên em không nói Go nhanh hơn bao nhiêu lần.

**Hỏi sâu 1:** Vì sao không canary theo phần trăm mà shadow?
**Trả lời:** Spec bỏ canary theo phần trăm (YAGNI) vì shadow trả lời câu hỏi "Go có trả giống Nest không" trước khi bất kỳ request thật nào chạm Go. Canary đưa người dùng thật vào bản mới; shadow chỉ đưa bản sao. Cái giá là shadow phải tắt mọi tác dụng phụ của Go khi thấy dấu mirror (GET ở hệ này vẫn ghi Redis và ghi search_log).

**Hỏi sâu 2:** Replay 54 route không có diff. Tối nay cắt bao nhiêu route?
**Trả lời:** Một route mỗi lần, theo quy trình, kể cả khi bằng chứng tốt. Lý do: khi có sự cố, biết ngay route nào gây ra và quay lại bằng một dòng. Gộp nhiều route làm mất khả năng quy trách nhiệm cho thay đổi. Câu 4 trong file 50 tình huống luyện đúng áp lực này.

**Hỏi sâu 3:** Nếu làm lại, em đổi gì?
**Trả lời:** Ba điều: thêm `-race` và pprof từ ngày đầu vì code có nhiều goroutine nền; đo hiệu năng hai backend sớm để có số thật khi thuyết phục; và chốt sớm định nghĩa hoàn thành cho GET cần đăng nhập để runbook không lệch spec. Câu 10 trong file 50 tình huống hỏi theo hướng này.

**Bẫy:** Kể migration như thành công trọn vẹn và phóng đại tiến độ. Người phỏng vấn Senior đánh giá cao việc nói rõ cái chưa xong và vì sao.
**Ôn thêm:** [Đối chiếu JD](01-doi-chieu-jd.md); [Câu hỏi dự án và hành vi](13-cau-hoi-du-an-va-hanh-vi.md). Tình huống liên quan: câu 1–10 trong [50 tình huống](../50-cau-phong-van-backend-vsec.md).

---

## Checklist tự kiểm trước buổi phỏng vấn Senior

Đánh dấu khi em nói được mỗi ý thành tiếng trong dưới hai phút, không nhìn tài liệu.

**Go runtime**
- [ ] Giải thích G, M, P; runq 256 + runnext; global 1/61; steal 4 lượt; handoff syscall; preempt 10ms bằng SIGURG; nói rõ đây là chi tiết bản 1.27.5.
- [ ] Viết được một ví dụ race "chạy được trên x86" và sửa bằng atomic, channel hoặc mutex; giải thích vì sao race trên interface làm hỏng bộ nhớ.
- [ ] Công thức mục tiêu heap; GOMEMLIMIT là giới hạn mềm, chặn khoảng 50% CPU; headroom 5–10%; Green Tea mặc định từ 1.26 và đi theo toolchain.
- [ ] Stack 2KB, lớn gấp đôi bằng copy, tràn stack là fatal; vì sao worker pool giảm chi phí growth.
- [ ] Bên trong `hchan`; bốn trường hợp channel là công cụ sai; leak kinh điển và profile `goroutineleak` của 1.27.
- [ ] Quy trình truy regression: metric → tái hiện → CPU/heap/block/mutex profile → trace/FlightRecorder → bisect; pprof chỉ trên listener nội bộ.
- [ ] Interface dispatch qua itab; generics theo GC shape (ghi rõ nguồn là design doc); khi nào dùng cái nào.

**Concurrency và resilience**
- [ ] Vẽ chuỗi backpressure từ buffer đĩa của agent tới consumer lag; ACK sau khi ghi bền.
- [ ] Phân biệt rate limit và admission control; limiter của dự án fail-open khi Redis lỗi, kiểm phiên thì fail closed.
- [ ] Công thức full jitter; retry budget; chỉ retry thao tác idempotent; mq.go reconnect 2s cố định là điểm cần sửa.
- [ ] Chín luật opossum chính (R1, R3, R4, R6, R7, R8); vì sao không dùng gobreaker; NB-010.
- [ ] Shutdown 3 pha 2s/20s/5s, 45s = 15 + 27 + 3; middleware Drain; `boDemViec` thay WaitGroup; `choSauHTTP`.

**Network, TLS, mTLS**
- [ ] Ngân sách tài nguyên cho 100k kết nối; FD; handshake storm; MaxConnectionAge; keepalive và too_many_pings.
- [ ] Năm bước enrollment; agent ID do server gán; cert ngắn hạn; CA phân tầng và xoay chồng lấp.
- [ ] `VerifyPeerCertificate` không chạy khi resume, `VerifyConnection` thì có; thu hồi chủ động bằng registry + CancelCauseFunc; ba lưới an toàn.
- [ ] So sánh gRPC bidi, WebSocket, TCP tự viết theo proxy, NAT, LB; transport dự phòng mang cùng protobuf.
- [ ] Flow control HTTP/2 hai mức, cửa sổ 65.535; HOL của TCP vẫn còn; tác động tới kênh lệnh.
- [ ] 0-RTT không forward secret, không chống replay; tắt ở mọi điểm terminate TLS; notes chưa xác minh API early data của Go.
- [ ] Mốc PQ: 1.24 X25519MLKEM768, 1.26 SecP256r1MLKEM768 và SecP384r1MLKEM1024, 1.27 MLKEM1024 thủ công và ML-DSA; vấn đề ClientHello lớn, HRR.

**PostgreSQL**
- [ ] Phác được bảng `commands` có máy trạng thái, partial index, khoá idempotency; ba bài học từ schema dự án.
- [ ] Đọc EXPLAIN: ước lượng so với thực tế nhân loops; extended statistics; generic plan sau 5 lần; `= ANY` thay IN (spec §7.8).
- [ ] Thông lượng một hot row ≈ 1 / thời gian giữ lock; ba hướng sửa; vote review FOR UPDATE.
- [ ] RC, RR, Serializable; write skew; retry cả closure khi 40001/40P01; không có tác dụng phụ trong closure.
- [ ] Wraparound: 2 tỷ, freeze_max_age 200 triệu, bốn thủ phạm giữ snapshot, thứ tự xử lý.
- [ ] Lock queue của ACCESS EXCLUSIVE; lock_timeout; CONCURRENTLY; NOT VALID + VALIDATE; expand–contract với hai backend chung DB.
- [ ] Danh sách cấm của PgBouncer transaction mode; Little's law cho cỡ pool; deadlock pool do audit trong tx (spec §7.5).
- [ ] NB-015: cron 6 giờ, tháng 07–09 đã lỡ, lỗi bị nuốt; năm bài học quản lý partition.

**MQ, search, storage**
- [ ] Vẽ pipeline EDR với Kafka, key `tenant_id:agent_id`, các consumer group, detection stateless và stateful.
- [ ] Exactly-once chỉ trong Kafka; effectively-once = outbox + inbox; crash giữa commit và ack.
- [ ] Sửa cửa sổ lock của outbox publisher bằng claim/lease với `next_retry_at` (enum không có PROCESSING); khi nào chọn CDC.
- [ ] Quorum queue 4.x, delivery-limit mặc định 20, dead-letter mặc định at-most-once, quy trình replay DLQ.
- [ ] Data stream + ILM, cỡ shard 10–50GB, mapping explosion và giới hạn 1000 field, search_after + PIT.
- [ ] ES vs ClickHouse theo dạng truy vấn; mốc giấy phép 2021 và 2024; OpenSearch 3.0.
- [ ] Bốn tầng cô lập noisy neighbor và đo theo tenant mà không nổ cardinality.

**API và bảo mật**
- [ ] RBAC + ABAC + kiểm đối tượng trong truy vấn + RLS với `set_config(..., true)`; NB-047; middleware opt-in.
- [ ] Ba lớp bảo vệ remote command; payload ký gồm những trường nào; chống replay.
- [ ] Mô hình phiên lai của dự án; RFC 8725 các điểm chính; hướng EdDSA + JWKS.
- [ ] Mười hạng mục OWASP 2025 gắn được vào thành phần EDR; khác biệt so với 2021; SSRF kiểm ở `Dialer.Control`.
- [ ] Chuỗi build (sumdb, govulncheck, pin SHA, SBOM, ký) và chuỗi phân phối (manifest ký, chống hạ cấp, canary, offline).

**Vận hành và quy trình**
- [ ] RPO/RTO theo loại dữ liệu; replica đồng bộ vs không đồng bộ; PITR; diễn tập khôi phục.
- [ ] RED, USE, SLO, error budget; SLI riêng của EDR; ID-040 (chưa có trace).
- [ ] Kể strangler trong 3 phút với số thật (80/142 code, 26 cắt; replay 0 diff) và ba điều sẽ làm khác.

**Trung thực**
- [ ] Không nói dự án đã có gRPC, mTLS, Kafka, ClickHouse, Dockerfile, `-race`, pprof, publisher/consumer Go.
- [ ] Với mọi khoảng trống, có câu "em hiểu thế này, nếu làm em sẽ bắt đầu bằng..." và một việc cụ thể để lấp.
