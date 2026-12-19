# Bộ câu hỏi phỏng vấn mức Middle

File này là bộ 50 câu hỏi mức Middle cho vị trí Backend Engineer, EDR Server (Go). Ở mức Middle, người phỏng vấn không hỏi "X là gì" nữa mà hỏi "X chạy thế nào bên dưới", "lỗi này vì sao xảy ra, em debug thế nào", "giữa A và B em chọn gì, đánh đổi ra sao". Vì vậy mỗi câu trả lời mẫu đều có ba lớp: cơ chế, ví dụ cụ thể, và một điểm nối vào dự án flash-sale-golang (hoặc nói thẳng là dự án chưa có).

Mốc thời gian của các dữ kiện: 19/12/2026. Repo khai `go 1.25.0` trong go.mod (Go mới nhất là 1.27.x), CI chạy PostgreSQL 16.15 và Redis 7. Những gì phụ thuộc phiên bản đều ghi rõ phiên bản.

## Cách dùng

1. Đọc lướt bảng mục lục, đánh dấu những câu em thấy chưa chắc. Ưu tiên ôn các câu có chữ "dự án" trong ý chính, vì đó là chỗ người phỏng vấn sẽ đào sâu nhất.
2. Với mỗi câu: tự nói thành tiếng câu trả lời trước khi đọc "Trả lời mẫu". Sau đó đọc phần "Hỏi sâu" và thử trả lời trước khi xem đáp án. Mục tiêu là trả lời trong 1,5 tới 2 phút, có ít nhất một con số hoặc một tên hàm cụ thể.
3. Đừng học thuộc câu chữ. Học thuộc khung: cơ chế gốc, ví dụ, ví dụ dự án, đánh đổi. Người phỏng vấn nghe ra ngay câu thuộc lòng.
4. Phần "Bẫy" là những câu nói sai hay gặp. Đọc kỹ, vì một câu sai kiểu đó có thể làm mất điểm cả câu.
5. Khi câu hỏi chạm tới thứ dự án chưa có (gRPC, mTLS, Kafka, ClickHouse, Dockerfile, `-race` trong CI, pprof), câu trả lời mẫu dạy cách nói thật: "dự án em chưa dùng, em hiểu thế này, nếu làm em sẽ làm thế này". Nói thật và nói đúng cơ chế luôn tốt hơn nói quá.
6. Ôn kiến thức nền ở các file 02 tới 08 trước nếu một câu làm em bí hoàn toàn. Sau khi xong file này, chuyển sang [12-cau-hoi-senior.md](12-cau-hoi-senior.md) và [13-cau-hoi-du-an-va-hanh-vi.md](13-cau-hoi-du-an-va-hanh-vi.md).

Đường dẫn tới code trong file này là đường dẫn tương đối từ `docs/phong-van/`, ví dụ [shutdown.go](../../internal/platform/lifecycle/shutdown.go). Số dòng đã kiểm trên master ngày 19/12/2026, có thể lệch nhẹ khi code đổi.

## Mục lục theo chủ đề

| Mã | Chủ đề | Câu hỏi |
|---|---|---|
| M-01 | Go | Scheduler GMP và netpoller làm việc với nhau thế nào? |
| M-02 | Go | Bug aliasing của slice sau `append` |
| M-03 | Go | Vì sao `err != nil` dù hàm trả con trỏ nil? |
| M-04 | Go | Bọc lỗi `%w`, `errors.Is` và `errors.As` |
| M-05 | Go | Context huỷ lan truyền thế nào, khi nào dùng `WithoutCancel` |
| M-06 | Go | Goroutine leak: nguyên nhân và cách phát hiện |
| M-07 | Go | Luật của `sync.WaitGroup` và bộ đếm `boDemViec` của dự án |
| M-08 | Go | Escape analysis và giảm cấp phát |
| M-09 | Go | GC, `GOGC` và `GOMEMLIMIT` |
| M-10 | Go | Kiểm thử: table-driven, fuzz, benchmark |
| M-11 | Concurrency | Worker pool giới hạn đồng thời và backpressure |
| M-12 | Concurrency | `errgroup` khác `WaitGroup` ở đâu |
| M-13 | Concurrency | Mutex hay channel |
| M-14 | Concurrency | Nạp lại cấu hình nóng bằng `atomic.Pointer` |
| M-15 | Concurrency | Graceful shutdown 3 pha của dự án |
| M-16 | Concurrency | Rate limiter: token bucket và sliding window |
| M-17 | Node/PHP/Go | Các phase của event loop, `nextTick`, Promise, `setImmediate` |
| M-18 | Node/PHP/Go | Thread pool của libuv và những gì dùng nó |
| M-19 | Node/PHP/Go | CPU-bound trong Node và sự cố NB-058 |
| M-20 | Node/PHP/Go | FrankenPHP, RoadRunner, Swoole so với PHP-FPM |
| M-21 | Mạng/TLS | Timeout của `http.Server` và Slowloris |
| M-22 | Mạng/TLS | Tái dùng `http.Client`, Transport, đóng body, CLOSE_WAIT |
| M-23 | Mạng/TLS | HTTP/2 multiplexing và head-of-line blocking |
| M-24 | Mạng/TLS | Các bước bắt tay TLS 1.3 |
| M-25 | Mạng/TLS | Xác minh chuỗi chứng chỉ và SAN |
| M-26 | Mạng/TLS | Cấu hình mTLS trong Go |
| M-27 | PostgreSQL | Đọc `EXPLAIN ANALYZE` |
| M-28 | PostgreSQL | Thứ tự cột trong index nhiều cột, leftmost prefix, skip scan |
| M-29 | PostgreSQL | Partial index và covering index |
| M-30 | PostgreSQL | Phân trang offset và keyset, số đo thật của dự án |
| M-31 | PostgreSQL | N+1 query và cách sửa |
| M-32 | PostgreSQL | MVCC, VACUUM và bloat |
| M-33 | PostgreSQL | Mức cô lập và lost update |
| M-34 | PostgreSQL | Deadlock: nguyên nhân và phòng tránh |
| M-35 | PostgreSQL | Bẫy của PgBouncer transaction mode |
| M-36 | PostgreSQL | `timestamp` và `timestamptz` |
| M-37 | MQ/Search | At-least-once và idempotent consumer |
| M-38 | MQ/Search | Transactional outbox |
| M-39 | MQ/Search | RabbitMQ: publisher confirms, prefetch, DLX |
| M-40 | MQ/Search | Chọn RabbitMQ hay Kafka |
| M-41 | MQ/Search | Elasticsearch: `text` và `keyword`, phân trang `search_after` |
| M-42 | MQ/Search | Circuit breaker và fallback |
| M-43 | API/Auth | Các bẫy của JWT |
| M-44 | API/Auth | Xoay vòng refresh token và phát hiện dùng lại |
| M-45 | API/Auth | CSRF khi xác thực bằng cookie |
| M-46 | API/Auth | RBAC, kiểm tra quyền sở hữu và IDOR |
| M-47 | API/Auth | Idempotency key cho REST |
| M-48 | API/Auth | OWASP Top 10:2025 thay đổi gì |
| M-49 | Linux/Docker | Signal, PID 1 và graceful shutdown trong Kubernetes |
| M-50 | Linux/Git | Debug service chậm trên Linux và tìm commit gây lỗi |

---

## Phần 1. Go

### M-01. Go · Scheduler GMP và netpoller làm việc với nhau thế nào?

**Ý chính cần nói:**
- G là goroutine, M là OS thread, P là "giấy phép" chạy mã Go; số P bằng `GOMAXPROCS`.
- Mỗi P có run queue cục bộ 256 slot cộng slot `runnext`; có run queue toàn cục; P rảnh đi cướp việc (work stealing).
- `sysmon` lấy lại P của M kẹt trong syscall và ép preempt goroutine chạy quá 10ms (tín hiệu SIGURG từ Go 1.14).
- I/O mạng không giữ thread: netpoller (epoll trên Linux) park goroutine, đánh thức khi socket sẵn sàng.

**Trả lời mẫu:**
Em hình dung scheduler của Go là mô hình M:N. G là goroutine, M là OS thread, còn P là tài nguyên bắt buộc để chạy mã Go, số P bằng `GOMAXPROCS`. Mỗi P giữ một run queue cục bộ 256 slot và một slot `runnext` cho goroutine vừa được tạo hoặc vừa được đánh thức. Ngoài ra có run queue toàn cục, và cứ 61 lần lập lịch thì P kiểm run queue toàn cục một lần để goroutine ở đó không bị đói. P hết việc thì đi cướp việc của P khác, tối đa 4 lượt.

Điểm quan trọng là I/O mạng. Khi một goroutine gọi `conn.Read` mà socket chưa có dữ liệu, runtime không chặn thread: fd đã được đăng ký một lần với epoll ở chế độ edge-triggered, goroutine bị park, M đi chạy goroutine khác. Khi epoll báo sẵn sàng, `findRunnable` hoặc `sysmon` gọi `netpoll` và đưa goroutine về run queue. Vì thế code trông như blocking mà thực chất là non-blocking.

Với syscall chặn thật, như đọc file, M bị giữ, nhưng `sysmon` thấy M nằm trong syscall quá một tick (ít nhất 20µs) thì tách P giao cho M khác. Goroutine chạy CPU quá 10ms bị preempt bất đồng bộ bằng SIGURG từ Go 1.14.

Trong dự án, `http.Server` ở [cmd/api/main.go](../../cmd/api/main.go) tạo một goroutine cho mỗi kết nối, và mọi lời gọi pgx, go-redis trong handler đều đi qua netpoller nên chờ DB không tốn thread. Repo khai `go 1.25.0` nên khi chạy trong container có CPU limit, `GOMAXPROCS` tự theo cgroup.

**Hỏi sâu 1:** Đọc file thì sao, có đi qua netpoller không?
**Trả lời:** Trên Linux, file thường là syscall chặn thật, không qua netpoller. M bị chiếm trong lúc đọc, `sysmon` handoff P sang M khác để các goroutine khác vẫn chạy. Hệ quả là nhiều thao tác file hoặc cgo song song có thể làm số OS thread tăng. Khác với Node, nơi fs được đẩy vào thread pool 4 thread của libuv.

**Hỏi sâu 2:** `GOMAXPROCS=1` thì goroutine còn chạy song song không?
**Trả lời:** Đồng thời (concurrency) thì vẫn có, song song (parallelism) mã Go thì không, vì chỉ có một P. Nhưng syscall và netpoll vẫn tiến triển trên thread khác, nên I/O vẫn chồng lấp nhau. Nhờ preemption 10ms, một goroutine CPU nặng cũng không giữ P mãi.

**Hỏi sâu 3:** Trên Kubernetes chỉ đặt CPU request, không đặt limit thì `GOMAXPROCS` là bao nhiêu?
**Trả lời:** Từ Go 1.25 runtime chỉ xét CPU limit (cgroup CPU bandwidth), không xét request. Không có limit thì `GOMAXPROCS` bằng số core của node, có thể quá cao so với phần CPU thực được chia. Trước 1.25 người ta dùng `go.uber.org/automaxprocs`. Đặt biến môi trường `GOMAXPROCS` thì tắt cơ chế tự động.

**Bẫy:** Nói "mỗi goroutine là một thread" hoặc "goroutine không bao giờ chặn thread". Syscall file và cgo vẫn chặn M, chỉ có I/O mạng mới đi qua netpoller.
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md), [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-02. Go · Bug aliasing của slice sau `append`

**Ý chính cần nói:**
- Slice là (con trỏ, len, cap) trỏ vào mảng nền; `append` dùng lại mảng nền nếu còn cap.
- Hai slice `append` từ cùng một slice gốc có thể ghi đè nhau.
- Sửa bằng full slice expression `a[:n:n]` hoặc `slices.Clone`.
- Sub-slice nhỏ giữ cả mảng lớn sống.

**Trả lời mẫu:**
Slice trong Go là một header gồm con trỏ tới mảng nền, len và cap. `append` chỉ cấp mảng mới khi cap không đủ, còn nếu đủ thì ghi luôn vào mảng nền cũ. Bug kinh điển là:

```go
a := make([]int, 3, 10)
b := append(a, 1) // cap đủ: b dùng chung mảng nền với a
c := append(a, 2) // ghi đè đúng ô b vừa ghi: b[3] == 2
```

Lúc chạy thử với slice nhỏ, cap thường vừa khít nên `append` cấp mảng mới và bug không lộ; lên dữ liệu lớn mới lộ, nên rất khó debug. Cách tránh: khi trả một sub-slice ra ngoài mà bên nhận có thể `append`, cắt bằng `a[:len(a):len(a)]` để cap bằng len, `append` kế tiếp buộc phải copy; hoặc `slices.Clone`. Về tăng trưởng, runtime nhân đôi cap khi cap cũ dưới 256, sau đó chuyển mượt về khoảng 1,25 lần, rồi làm tròn theo size class của allocator, nên không được đoán cap.

Bug thứ hai là rò bộ nhớ: giữ `big[:10]` của một mảng 100MB thì cả 100MB không được GC. Muốn giữ phần nhỏ thì copy ra.

Trong dự án em gặp tư duy này ở chỗ khác kiểu: proxy chụp response của Nest bằng `nestRec.Header().Clone()` trước khi đưa cho Differ ([proxy.go](../../internal/proxy/proxy.go) quanh dòng 456), vì Header là map, chia sẻ thì một bên sửa bên kia thấy. Còn `jsbody.Value` được thiết kế bất biến, comment trong [cap.go](../../internal/platform/jsbody/cap.go) ghi rõ "không ai sửa được cây đã parse", nên truyền qua nhiều tầng mà không sợ aliasing.

**Hỏi sâu 1:** Truyền slice vào hàm rồi `append` trong hàm, bên gọi có thấy phần tử mới không?
**Trả lời:** Không thấy theo len, vì header được truyền theo giá trị: hàm có len mới, bên gọi vẫn len cũ. Nhưng nếu cap còn đủ thì phần tử đã nằm trong mảng nền chung, và nếu hàm sửa `s[i]` với i < len thì bên gọi thấy. Muốn hàm thay đổi slice thì trả slice mới về (`s = f(s)`), giống quy ước của chính `append`.

**Hỏi sâu 2:** Hai goroutine cùng `append` vào hai sub-slice của cùng một mảng nền thì sao?
**Trả lời:** Đó là data race: cả hai có thể ghi cùng một ô của mảng nền. Race trên cấu trúc nhiều word như slice có thể làm hỏng bộ nhớ, không chỉ đọc ra giá trị cũ. Cách đúng là mỗi goroutine một slice riêng, hoặc cấp trước rồi mỗi goroutine ghi vào chỉ số riêng không chồng nhau, hoặc gom qua channel.

**Bẫy:** Nói "`append` luôn tạo slice mới". Nó chỉ tạo mảng nền mới khi cap không đủ.
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md)

---

### M-03. Go · Vì sao `err != nil` dù hàm trả con trỏ nil?

**Ý chính cần nói:**
- Interface có hai phần: kiểu động và giá trị (`iface{tab, data}`, `eface{_type, data}`).
- Interface chỉ bằng nil khi cả kiểu lẫn giá trị đều nil.
- Trả `*MyErr(nil)` qua kiểu `error` cho ra interface khác nil.
- Sửa: trả `nil` tường minh ở nhánh thành công.

**Trả lời mẫu:**
Trong runtime, một interface có method là cặp `iface{tab *itab; data unsafe.Pointer}`, còn `any` là `eface{_type; data}`. So `err == nil` là so cả hai phần với nil. Nếu em viết:

```go
func validate() error {
    var e *ValidationErr // nil
    if bad { e = &ValidationErr{...} }
    return e // luôn trả interface có kiểu *ValidationErr
}
```

thì ở nhánh không lỗi, giá trị là nil nhưng kiểu là `*ValidationErr`, nên `validate() != nil` là true. Bên gọi tưởng có lỗi, log ra "<nil>" và trả 500. Cách sửa là ở nhánh thành công trả `nil` tường minh, và nói chung không khai biến kiểu con trỏ lỗi cụ thể rồi trả qua `error`; khai biến kiểu `error` ngay từ đầu.

Bẫy này nguy hiểm ở các lớp xử lý lỗi chung. Trong dự án, `httpx.StatusFor` ở [errmap.go](../../internal/platform/httpx/errmap.go) ghi rõ precondition "err không được là nil", vì nhánh nil chỉ để phòng thủ. Một typed-nil lọt vào đó sẽ qua được kiểm `err == nil` và đi vào `classify`, rồi có thể gọi method trên con trỏ nil. Đó là lý do em giữ quy ước: hàm trả `error` thì nhánh thành công luôn `return nil`.

Cũng cùng gốc rễ: so sánh hai interface bằng `==` mà kiểu động không so sánh được (ví dụ slice, map) thì panic lúc chạy, không phải lỗi biên dịch.

**Hỏi sâu 1:** Làm sao kiểm một interface có đang chứa con trỏ nil không?
**Trả lời:** Có thể dùng type assertion về kiểu cụ thể rồi so nil, hoặc `reflect.ValueOf(x).IsNil()` cho trường hợp tổng quát. Nhưng cần làm vậy thường là dấu hiệu thiết kế sai; nên sửa ở nơi trả về để không bao giờ sinh ra typed-nil.

**Hỏi sâu 2:** Method có receiver con trỏ gọi trên con trỏ nil có panic không?
**Trả lời:** Không tự panic, Go cho phép gọi method trên receiver nil. Nó chỉ panic khi trong method đọc field qua receiver. Vì vậy typed-nil error đôi khi "chạy được" một đoạn rồi mới nổ ở chỗ xa, càng khó debug.

**Bẫy:** Nói "interface nil khi giá trị bên trong nil". Phải cả kiểu và giá trị đều nil.
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md)

---

### M-04. Go · Bọc lỗi `%w`, `errors.Is` và `errors.As`

**Ý chính cần nói:**
- `fmt.Errorf("...: %w", err)` bọc lỗi, giữ chuỗi để kiểm sau; nhiều `%w` cho ra `Unwrap() []error`.
- `errors.Is` so với một giá trị sentinel dọc chuỗi; `errors.As` tìm lỗi theo kiểu (kể cả kiểu interface).
- `errors.Join` gộp nhiều lỗi; `errors.AsType` có từ Go 1.26 (repo đang 1.25 nên chưa dùng).
- Dự án: lấy SQLSTATE bằng `errors.As(&pgconn.PgError)`, chọn lý do fallback bằng `errors.Is(err, breaker.ErrOpen)`.

**Trả lời mẫu:**
Go coi lỗi là giá trị, nên khi đi qua nhiều tầng em bọc thêm ngữ cảnh bằng `fmt.Errorf("idempotency claim: insert: %w", err)`. `%w` giữ lỗi gốc trong chuỗi, còn `%v` chỉ chép chữ. Sau đó có hai cách kiểm. `errors.Is(err, target)` đi dọc chuỗi `Unwrap` để so bằng với một giá trị sentinel, ví dụ `pgx.ErrNoRows` hay `context.DeadlineExceeded`. `errors.As(err, &target)` đi dọc chuỗi để tìm lỗi có kiểu khớp rồi gán vào target.

Dự án dùng cả hai rất nhiều. Trong [pg/loi.go](../../internal/platform/pg/loi.go), `NhanLoi` gọi `errors.As(err, &pe)` với `pe *pgconn.PgError` để lấy mã SQLSTATE, rồi `errors.Is(err, context.DeadlineExceeded)` để phân loại hết hạn. Ở tìm kiếm, khi breaker trả lỗi thì [service.go](../../internal/search/service.go) dùng `errors.Is(err, breaker.ErrOpen)` và `errors.Is(err, breaker.ErrTimeout)` để ghi lý do fallback là "open" hay "timeout". Còn [errmap.go](../../internal/platform/httpx/errmap.go) dùng `errors.As(err, &um)` với target là interface `UserMessager`: lỗi nào trong chuỗi biết nói thông điệp cho người dùng thì lấy thông điệp đó, lỗi nội bộ thì chỉ trả "Internal server error".

Có một chi tiết em thấy đáng nói: trong [es.go](../../internal/platform/es/es.go), comment ghi lỗi `ResponseHeaderTimeout` của net/http trả true cho `errors.Is(err, context.DeadlineExceeded)`. Nên để quyết định có retry ES hay không, code xét `req.Context().Err()` của chính request chứ không xét lỗi, nếu không sẽ bỏ nhầm việc retry khi ES treo.

**Hỏi sâu 1:** Khi nào dùng `%w`, khi nào dùng `%v`?
**Trả lời:** `%w` biến lỗi bên dưới thành một phần hợp đồng API của hàm: bên gọi có thể `errors.Is` vào nó, và em không đổi được thư viện bên dưới mà không phá bên gọi. Nếu không muốn lộ chi tiết đó (ví dụ không muốn caller phụ thuộc vào lỗi của driver), dùng `%v` hoặc map sang lỗi của tầng mình.

**Hỏi sâu 2:** Sentinel error và custom error type chọn cái nào?
**Trả lời:** Sentinel (`var ErrOpen = errors.New(...)`) khi chỉ cần biết "loại gì", như breaker mở. Custom type khi cần mang dữ liệu, như `*pgconn.PgError` mang Code, Detail, ConstraintName. Có thể thêm method `Is(target error) bool` cho type để định nghĩa phép so riêng.

**Hỏi sâu 3:** `errors.Join` dùng khi nào?
**Trả lời:** Khi nhiều việc độc lập cùng có thể lỗi và em muốn trả hết. Dự án có ví dụ ở `choSauHTTP` trong [wire.go](../../cmd/api/wire.go): hook pha 2 trả `errors.Join(errHTTP, cho(c))`, gộp lỗi drain HTTP và lỗi chờ ghi nền. `errors.Is` trên lỗi gộp sẽ tìm trong mọi nhánh.

**Bẫy:** So lỗi bằng chuỗi (`err.Error() == "..."`) hoặc ép kiểu trực tiếp `err.(*pgconn.PgError)`, vì lỗi đã bị bọc thì ép kiểu trượt. (Riêng dự án có một chỗ so chuỗi có chủ đích trong rate limit để khớp byte với Nest; đó là ngoại lệ có ghi chú, không phải mẫu nên theo.)
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md)

---

### M-05. Go · Context huỷ lan truyền thế nào, khi nào dùng `WithoutCancel`

**Ý chính cần nói:**
- Context là cây: huỷ cha thì mọi con bị huỷ, huỷ con không ảnh hưởng cha.
- `WithTimeout` phải đi kèm `defer cancel()`; driver nhận ctx (pgx gửi CancelRequest cho Postgres khi hết hạn).
- `WithoutCancel` (Go 1.21) giữ value nhưng tách khỏi huỷ của cha; luôn bọc thêm timeout.
- Dự án: ghi `search_log` nền bằng `WithTimeout(WithoutCancel(ctx), 5s)`; nhiều service cố ý chạy dưới `WithoutCancel` để khớp Node.

**Trả lời mẫu:**
Context mang ba thứ: hạn chót, tín hiệu huỷ và giá trị theo phạm vi request. Nó là một cây: `WithCancel`, `WithTimeout` tạo nút con; khi nút cha bị huỷ (client ngắt kết nối, hết hạn), tín hiệu lan xuống mọi nút con, nhưng huỷ một nút con không đụng tới cha. Mỗi `WithTimeout` phải có `defer cancel()`, nếu không timer và tài nguyên của nó sống tới khi cha bị huỷ; `go vet` có analyzer `lostcancel` bắt lỗi này.

Lợi ích lớn của Go so với Node là mọi driver đều nhận ctx. Trong dự án, handler catalog bọc `context.WithTimeout(r.Context(), pg.TimeoutTruyVanDong)` với hạn 8 giây ([timeout.go](../../internal/platform/pg/timeout.go)); hết hạn thì pgx gửi CancelRequest cho Postgres, câu truy vấn thật sự bị dừng phía server chứ không chỉ phía client.

`WithoutCancel` dùng khi một việc phải sống sót sau khi request kết thúc nhưng vẫn cần value như correlation id. Ví dụ ở [search_log.go](../../internal/search/search_log.go) dòng 102: sau khi trả kết quả tìm kiếm, goroutine nền ghi log bằng `context.WithTimeout(context.WithoutCancel(ctx), g.han)` với `hanGhiSearchLog = 5s`. Không có `WithoutCancel` thì request xong là lần ghi bị huỷ; không có `WithTimeout` thì một lần ghi treo sẽ sống mãi.

Dự án còn dùng `WithoutCancel` cho mục đích khớp hành vi: Node không dừng việc khi client ngắt, nên các service như popular ([handler_popular.go](../../internal/search/handler_popular.go) dòng 30) chạy dưới `WithoutCancel` để client ngắt giữa chừng không làm Go khác Nest. Và [cache.go](../../internal/search/cache.go) nhả khoá Redis bằng `WithoutCancel` trong `defer`, giống `finally`, để khoá vẫn được nhả dù ctx đã xong.

**Hỏi sâu 1:** Sao không dùng luôn `context.Background()` cho việc nền?
**Trả lời:** `Background()` mất hết value: correlation id, thông tin log gắn trong ctx. Log của lần ghi nền sẽ không nối được với request gốc. `WithoutCancel` giữ value mà bỏ phần huỷ, đúng thứ cần.

**Hỏi sâu 2:** Có nên lưu ctx vào field của struct không?
**Trả lời:** Tài liệu package context nói không: truyền ctx tường minh làm tham số đầu. Lưu vào struct làm vòng đời ctx mơ hồ, dễ dùng ctx của request đã chết cho việc sau. Ngoại lệ hợp lý là struct đại diện cho đúng một lần thực thi, ví dụ `TxHan` trong [txhan.go](../../internal/platform/pg/txhan.go) giữ `ctxHan` cho riêng transaction đó.

**Hỏi sâu 3:** Muốn biết vì sao ctx bị huỷ thì làm gì?
**Trả lời:** Dùng `WithCancelCause` và `context.Cause(ctx)` (Go 1.20, 1.21 có thêm `WithTimeoutCause`). Từ Go 1.26, `signal.NotifyContext` còn ghi signal nhận được vào cause. Với EDR, khi thu hồi một agent, em sẽ `cancel(errRevoked)` để phía stream phân biệt bị thu hồi với mất kết nối.

**Bẫy:** Dùng `WithoutCancel` mà không bọc timeout, tạo goroutine nền không có trần thời gian. Hoặc nói "huỷ context con thì cha cũng dừng".
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md)

---

### M-06. Go · Goroutine leak: nguyên nhân và cách phát hiện

**Ý chính cần nói:**
- Leak là goroutine chặn mãi: gửi vào channel không ai nhận, chờ nhận từ channel không ai đóng, I/O không deadline, không nghe `ctx.Done()`.
- Ca kinh điển: return sớm khi timeout, goroutine gửi vào channel unbuffered kẹt vĩnh viễn.
- Phát hiện: metric số goroutine, pprof goroutine, `goleak` trong test, profile `goroutineleak` GA từ Go 1.27.
- Dự án: mirror có `mirrorTimeout` 10s; có metric `go_goroutines` qua `/metrics`; chưa có pprof.

**Trả lời mẫu:**
Goroutine rẻ nhưng không tự chết; nó chỉ kết thúc khi hàm của nó return. Leak là khi nó chặn mãi. Các nguyên nhân em hay gặp: gửi vào channel mà bên nhận đã bỏ đi; `for range ch` mà không ai `close(ch)`; đọc mạng không có deadline; vòng lặp không kiểm `ctx.Done()`; quên `resp.Body.Close()` ở http.Client. Ca kinh điển nhất:

```go
ch := make(chan result) // sửa: make(chan result, 1)
go func() { ch <- slowCall() }()
select {
case r := <-ch:
    return r.err
case <-time.After(time.Second):
    return errTimeout // goroutine kia kẹt mãi ở ch <-
}
```

Buffer 1 là đủ để bên gửi luôn thoát. Tốt hơn nữa là truyền ctx vào `slowCall` để nó tự dừng.

Phát hiện: trong production em theo dõi số goroutine theo thời gian; tăng đều không giảm là dấu hiệu. Dự án đăng ký `collectors.NewGoCollector()` trong [obs.go](../../internal/platform/obs/obs.go) và mở `/metrics` ([wire.go](../../cmd/api/wire.go) dòng 241), nên có sẵn `go_goroutines`. Muốn biết leak ở đâu thì cần pprof goroutine để xem stack đang chặn; dự án chưa mở pprof, em sẽ thêm trên listener nội bộ `127.0.0.1`. Trong test có thể dùng `goleak`. Từ Go 1.27 có profile `goroutineleak` GA, dựa vào khả năng GC với tới để tìm goroutine chặn trên channel hoặc mutex không ai đánh thức được, nhưng có thể bỏ sót; repo đang ở 1.25 nên chưa dùng.

Phòng từ thiết kế: goroutine mirror trong [proxy.go](../../internal/proxy/proxy.go) luôn có `mirrorTimeout` 10 giây, nên Go treo cũng không giữ goroutine quá 10 giây, và `Shutdown` chờ `wg` có trần ctx.

**Hỏi sâu 1:** `time.After` trong vòng lặp `select` có leak không?
**Trả lời:** Trước Go 1.23 thì timer chưa hết hạn không được GC cho tới khi bắn, nên vòng lặp nhanh tạo hàng loạt timer sống. Từ 1.23 timer không còn tham chiếu được GC dù chưa `Stop`, và 1.27 xoá luôn tuỳ chọn `asynctimerchan`. Repo khai 1.25 nên không còn vấn đề đó, nhưng em vẫn ưu tiên một `time.Timer` hoặc ctx có deadline khi vòng lặp nóng.

**Hỏi sâu 2:** Dự án có chấp nhận leak ở đâu không?
**Trả lời:** Có, và có ghi rõ. Comment của `runPhase` trong [shutdown.go](../../internal/platform/lifecycle/shutdown.go) nói: nếu một hook phớt lờ ctx và không bao giờ return thì goroutine của nó rò, nhưng chấp nhận được vì `runPhase` chỉ chạy một lần lúc tiến trình đang thoát. Leak chỉ nguy hiểm khi lặp lại theo request.

**Bẫy:** Nói "GC sẽ dọn goroutine không dùng nữa". GC không bao giờ dọn goroutine đang chặn.
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md), [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-07. Go · Luật của `sync.WaitGroup` và bộ đếm `boDemViec` của dự án

**Ý chính cần nói:**
- `Add` phải gọi trước khi `go`, không gọi bên trong goroutine.
- `Add` với delta dương lúc bộ đếm bằng 0 phải xảy ra trước `Wait`; tái dùng khi `Wait` cũ chưa xong thì panic.
- Truyền WaitGroup bằng con trỏ; copy là bug (`go vet copylocks`). Go 1.25 có `wg.Go(f)`.
- Dự án tự viết `boDemViec` vì pha 2 shutdown vẫn có việc mới được thêm trong lúc đang chờ.

**Trả lời mẫu:**
WaitGroup có ba luật em luôn nhớ. Một, `wg.Add(1)` gọi trước câu lệnh `go`, vì nếu gọi trong goroutine thì `Wait` có thể chạy trước và trả về sớm. Hai, theo doc: lời gọi `Add` với delta dương khi bộ đếm đang bằng 0 phải xảy ra trước `Wait`; nếu một lượt `Wait` cũ chưa trả về mà bộ đếm lại rời 0 thì panic "WaitGroup is reused before previous Wait has returned". Ba, không copy WaitGroup, luôn truyền con trỏ. Go 1.25 có `wg.Go(f)` gói sẵn Add và Done, nhưng luật thứ hai vẫn giữ nguyên.

Dự án dùng WaitGroup kiểu chuẩn ở [shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 63 tới 84: mỗi hook một goroutine, rồi một goroutine `wg.Wait(); close(done)`, và `select` giữa `done` với `ctx.Done()` để có "WaitGroup có timeout".

Nhưng ở [search_log.go](../../internal/search/search_log.go) dòng 114 tới 170 thì không dùng được. Pha 2 của shutdown gọi `cho` để chờ mọi lần ghi search_log xong, trong khi request còn đang bay vẫn gọi `ghi` và thêm việc mới. Nếu bộ đếm đã về 0 trong lúc `Wait` đang chờ rồi lại tăng, đó đúng là trường hợp WaitGroup cấm. Nên dự án viết `boDemViec`: một mutex, một biến đếm `n`, và một channel `het` được tạo mới mỗi lần `n` rời 0, đóng khi `n` về 0. `cho` đọc `n` và `het` dưới khoá, `n == 0` thì trả nil, không thì chờ `het` hoặc `ctx.Done()`, rồi lặp lại. Việc thêm vào sau khi kênh cũ đóng sẽ được chờ trên kênh mới.

**Hỏi sâu 1:** Vì sao khi `ctx.Done()` thắng, `cho` lại đọc lại `n`?
**Trả lời:** Vì `het` có thể đóng đúng lúc ctx hết hạn, và `select` chọn ngẫu nhiên giữa các case sẵn sàng. Nếu chọn nhánh ctx mà không kiểm lại, hàm sẽ báo lỗi giả "còn 0 lần ghi chưa xong". Đọc lại `n` dưới khoá, thấy 0 thì trả nil.

**Hỏi sâu 2:** Có cách nào khác không cần tự viết bộ đếm?
**Trả lời:** Có: chặn nhận việc mới trước rồi mới chờ, tức là có một "cổng" đóng lại, sau đó dùng WaitGroup bình thường. Nhưng ở đây request hợp lệ đang bay vẫn phải được ghi log như Nest, nên không đóng cổng được trước khi HTTP drain xong. Dự án còn xử lý thứ tự bằng `choSauHTTP` trong [wire.go](../../cmd/api/wire.go): chờ HTTP drain xong rồi mới chờ bộ ghi, để lần ghi của request cuối không rơi vào pha 3 khi pool Postgres đã đóng.

**Bẫy:** Gọi `wg.Add(1)` bên trong goroutine, hoặc nói `wg.Go` của 1.25 giải quyết được việc thêm việc trong lúc đang `Wait`. Nó không đổi luật.
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md), [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-08. Go · Escape analysis và giảm cấp phát

**Ý chính cần nói:**
- Compiler quyết định biến nằm stack hay heap; xem bằng `go build -gcflags=-m`.
- Hay escape: trả con trỏ biến cục bộ, gán vào interface, closure sống lâu hơn hàm, kích thước không biết lúc biên dịch.
- Giảm cấp phát: cấp trước cap, tái dùng buffer, `sync.Pool`, tránh chuyển `[]byte` sang `string` thừa.
- Đo trước bằng `-benchmem`, pprof `alloc_space`; dự án có test chặn hồi quy cấp phát cho `jsbody`.

**Trả lời mẫu:**
Go không có `new` nghĩa là heap như Java; compiler làm escape analysis để quyết định. Biến không sống quá khung hàm thì nằm stack, giải phóng miễn phí khi hàm return. Biến "thoát" thì lên heap và GC phải lo. Các trường hợp hay escape: trả con trỏ tới biến cục bộ; gán giá trị vào interface, ví dụ truyền vào `fmt.Println`; closure bắt biến và sống lâu hơn hàm; slice có kích thước chỉ biết lúc chạy. Xem bằng `go build -gcflags=-m`.

Cách giảm: `make([]T, 0, n)` khi biết trước số phần tử để tránh `append` cấp lại nhiều lần; tái dùng buffer; `sync.Pool` cho object tạm cỡ lớn; tránh chuyển qua lại `[]byte` và `string`; tránh boxing vào interface ở đường nóng. Nhưng phải đo trước: `go test -bench . -benchmem` và profile `alloc_space`.

Dự án có ví dụ em thấy rất đáng kể. `jsbody.Middleware` chạy trước auth và rate limit cho mọi request không phải GET hay HEAD, nghĩa là kẻ tấn công ẩn danh khuếch đại được chi phí của nó. Test `TestMiddleware_CapPhat_ChanHoiQuy` trong [bonho_test.go](../../internal/platform/jsbody/bonho_test.go) đặt trần: tối đa 40 lần cấp phát và 3,5 lần cỡ thân cộng 4 KB mỗi request, đo trên mười thân mẫu (thân login nhỏ cộng các thân 100 KB xấu nhất theo từng hình dạng). Comment ghi lại hai thiết kế bị loại: dựng cây ngay trong middleware tốn 8 MB và 51 239 lần cấp phát cho một mảng số; đọc thân bằng `io.Copy` thêm một buffer 32 KB mỗi POST. Cả hai đều làm test đỏ. Kèm theo là `BenchmarkMiddleware` dùng `b.Loop()` và `b.ReportAllocs()`.

**Hỏi sâu 1:** `sync.Pool` có bẫy gì?
**Trả lời:** Object trong Pool có thể bị dọn bất cứ lúc nào, không báo trước, nên chỉ dùng làm cache tạm, không dùng giữ kết nối hay state. Phải reset object trước khi trả vào, nếu không request sau thấy dữ liệu của request trước (rò dữ liệu). Và không đưa object quá lớn vào rồi giữ mãi, vì làm phình bộ nhớ.

**Hỏi sâu 2:** Trả con trỏ có phải lúc nào cũng làm biến lên heap?
**Trả lời:** Không chắc chắn: nếu hàm được inline vào chỗ gọi và con trỏ không thoát khỏi chỗ gọi, biến có thể vẫn ở stack. Đó là lý do không đoán mà xem `-gcflags=-m` và benchmark. Go 1.26 còn cấp backing store của slice trên stack trong nhiều trường hợp hơn.

**Bẫy:** Tối ưu cấp phát khi chưa đo, hoặc nói "giá trị luôn ở stack, con trỏ luôn ở heap".
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md)

---

### M-09. Go · GC, `GOGC` và `GOMEMLIMIT`

**Ý chính cần nói:**
- GC của Go là mark-sweep đồng thời, không di chuyển object, có write barrier khi mark, STW ngắn.
- Heap mục tiêu = live + (live + roots) × GOGC/100; GOGC mặc định 100; nhân đôi GOGC thì bộ nhớ dư gấp đôi, CPU GC giảm khoảng một nửa.
- `GOMEMLIMIT` (Go 1.19) là giới hạn mềm, GC tự giới hạn khoảng 50% CPU để tránh death spiral.
- Trong container đặt `GOMEMLIMIT` khoảng 90 tới 95% memory limit; Green Tea GC mặc định từ 1.26.

**Trả lời mẫu:**
GC của Go là tracing mark-sweep, chạy đồng thời với chương trình, không di chuyển object, chỉ dừng thế giới rất ngắn khi chuyển pha. Trong pha mark, mỗi lần ghi con trỏ phải qua write barrier, và goroutine cấp phát nhiều bị bắt "assist" GC, nên cấp phát nhiều thì vừa tốn CPU GC vừa tăng latency.

Nhịp GC do `GOGC` quyết định theo công thức trong GC guide: heap mục tiêu bằng live heap cộng (live heap cộng GC roots) nhân GOGC/100. GOGC=100 nghĩa là cho heap lớn thêm khoảng bằng phần đang sống rồi mới GC. Nhân đôi GOGC thì bộ nhớ dư gấp đôi nhưng CPU dành cho GC giảm khoảng một nửa.

Vấn đề trong container là GOGC không biết memory limit. `GOMEMLIMIT` (Go 1.19) là giới hạn mềm: khi tổng bộ nhớ runtime quản lý tiến gần mức đó, GC chạy dày hơn. Để tránh death spiral, runtime giới hạn GC ở khoảng 50% CPU, tức chương trình chậm tối đa khoảng 2 lần thay vì treo. Khuyến nghị là chừa 5 tới 10% headroom, nên em đặt khoảng 90 tới 95% memory limit của pod và giữ GOGC mặc định.

Về dự án: hiện chưa đặt `GOMEMLIMIT`, và repo Go chưa có Dockerfile hay manifest, nên đây là việc em sẽ thêm khi đóng gói. Một điểm cần chính xác: Green Tea GC bật mặc định từ Go 1.26 (giảm 10 tới 40% overhead GC theo release notes), và nó phụ thuộc toolchain dùng để build chứ không phụ thuộc dòng `go 1.25.0` trong go.mod.

**Hỏi sâu 1:** `GOGC=off` cộng `GOMEMLIMIT` có ổn không?
**Trả lời:** Ổn trong một số trường hợp, vì GC chỉ chạy khi gần giới hạn. Nhưng GC guide khuyên không làm vậy khi process chia bộ nhớ với tiến trình khác, và nếu live heap thật sự vượt giới hạn thì GC chạy liên tục. Mặc định an toàn là giữ GOGC 100 và đặt GOMEMLIMIT.

**Hỏi sâu 2:** Đặt `GOMEMLIMIT` rồi mà container vẫn bị OOM kill, exit 137, vì sao?
**Trả lời:** Vì đó là giới hạn mềm, và có bộ nhớ ngoài phần runtime kiểm soát tốt: cgo, buffer kernel của socket. Live heap thật sự lớn hơn limit thì GC không cứu được. Phải đo `GODEBUG=gctrace=1`, profile heap, và xem có leak hay chỉ là cấp limit quá nhỏ.

**Bẫy:** Nói "GC của Go có thế hệ" hoặc "GOMEMLIMIT là giới hạn cứng".
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md), [08-linux-docker-git.md](08-linux-docker-git.md)

---

### M-10. Go · Kiểm thử: table-driven, fuzz, benchmark

**Ý chính cần nói:**
- Table-driven: bảng ca + `t.Run` subtest + `t.Parallel`; từ Go 1.22 không cần `tt := tt`.
- Fuzz (Go 1.18+): `f.Add` seed, `f.Fuzz`, ca hỏng được lưu thành regression seed.
- Benchmark: `b.Loop()` (Go 1.24) và `b.ReportAllocs()`; `testing/synctest` (GA 1.25) cho code phụ thuộc thời gian.
- Dự án: fuzz vi sai `FuzzKiemCuPhap_KhopParse` chạy 30s trong CI; integration với Postgres và Redis thật; CI chưa có `-race`.

**Trả lời mẫu:**
Mẫu cơ bản của em là table-driven: một slice các ca có tên, đầu vào, kết quả mong đợi, rồi `t.Run(tt.name, ...)` cho từng ca, thêm `t.Parallel()` khi ca độc lập. Từ Go 1.22 mỗi vòng lặp có biến riêng nên không cần `tt := tt` nữa, miễn go.mod khai từ 1.22.

Fuzz là phần em thấy dự án làm hay. [kiem_test.go](../../internal/platform/jsbody/kiem_test.go) có `FuzzKiemCuPhap_KhopParse`, một fuzz vi sai: `jsbody` có một bộ kiểm cú pháp nhanh dùng ở middleware và một parser dựng cây. Fuzz sinh byte bất kỳ và yêu cầu hai bên luôn đồng ý về một thân là hợp lệ hay không; seed lấy từ mọi vector "parse" của corpus. CI chạy `go test -run='^$' -fuzz=FuzzKiemCuPhap_KhopParse -fuzztime=30s` ([ci.yml](../../.github/workflows/ci.yml) dòng 46). Khi fuzz tìm ra ca hỏng, nó ghi file vào `testdata/fuzz/<TênFuzz>/` và ca đó chạy như test thường từ đó về sau.

Benchmark thì [bonho_test.go](../../internal/platform/jsbody/bonho_test.go) dùng `for b.Loop()` với `b.ReportAllocs()` và `b.SetBytes`; `b.Loop` (Go 1.24) chạy setup đúng một lần và giữ kết quả sống để compiler không loại bỏ vòng lặp. Với code phụ thuộc thời gian, test của breaker chạy trong bong bóng `testing/synctest` (GA Go 1.25), nơi timer chạy trên đồng hồ giả, không ngủ thật.

Về chiến lược: dự án không port 863 unit test mock Prisma của Nest (quyết định D15) mà viết integration test với PostgreSQL 16.15 và Redis 7 thật trong GitHub Actions, cộng replay so cặp với Nest. Điểm còn thiếu em sẽ nói thẳng: CI chưa chạy `-race`, trong khi code có nhiều goroutine như [mq.go](../../internal/platform/mq/mq.go), [proxy.go](../../internal/proxy/proxy.go), [search_log.go](../../internal/search/search_log.go). Thêm `go test -race` vào CI là việc rẻ và giá trị cao.

**Hỏi sâu 1:** Test code dùng `time.Now()` thế nào cho ổn định?
**Trả lời:** Tiêm đồng hồ. Dự án cấm hẳn `time.Now` bằng `scripts/lint-no-time-now.sh`, dùng `clock.NowUTC` và cho các struct nhận `now func() time.Time`; JWT dùng `jwt.WithTimeFunc(now)`. Với timer và ticker thì dùng `synctest`.

**Hỏi sâu 2:** `-race` bắt được gì, tốn bao nhiêu?
**Trả lời:** Nó dựa trên ThreadSanitizer, chỉ bắt race thật sự xảy ra lúc chạy, nên test phải chạy đường code đồng thời. Chi phí bộ nhớ tăng 5 tới 10 lần, thời gian 2 tới 20 lần, và cần cgo. Vì vậy chạy trong CI cho unit và integration là hợp lý, không bật cho binary production.

**Bẫy:** Nói dự án "có chạy race detector trong CI". Không có. Hoặc nói fuzz thay được test thường.
**Ôn thêm:** [02-kien-thuc-go.md](02-kien-thuc-go.md), [08-linux-docker-git.md](08-linux-docker-git.md)

---

## Phần 2. Mẫu concurrency

### M-11. Concurrency · Worker pool giới hạn đồng thời và backpressure

**Ý chính cần nói:**
- Mẫu: channel việc có buffer giới hạn + N worker cố định; hoặc semaphore bằng buffered channel; hoặc `errgroup.SetLimit`.
- N chọn theo tài nguyên phía sau (kết nối DB, API ngoài), không chỉ theo số core.
- Khi đầy: chặn producer (backpressure), bỏ việc, hoặc trả 429/503 sớm (load shedding). Không bao giờ hàng đợi vô hạn.
- Dự án: chưa có worker pool tường minh; goroutine ghi nền bị chặn gián tiếp bởi pool pgx 30 kết nối và timeout 5s.

**Trả lời mẫu:**
Goroutine rẻ về stack nhưng tài nguyên phía sau thì không: kết nối DB, file descriptor, bộ nhớ của từng việc. Nên với việc đến liên tục em giới hạn đồng thời. Mẫu kinh điển là một channel việc có buffer cố định và N worker:

```go
jobs := make(chan Event, 1024)
var wg sync.WaitGroup
for i := 0; i < n; i++ {
    wg.Add(1)
    go func() {
        defer wg.Done()
        for ev := range jobs { process(ctx, ev) }
    }()
}
// producer: jobs <- ev (chặn khi đầy = backpressure); dừng: close(jobs); wg.Wait()
```

Khi chỉ cần giới hạn số goroutine đồng thời thì semaphore `sem := make(chan struct{}, n)` hoặc `errgroup.SetLimit(n)` gọn hơn. N chọn theo tài nguyên nghẽn: việc ghi DB thì không nên vượt số kết nối pool; việc CPU thì quanh `GOMAXPROCS`.

Khi hàng đợi đầy có ba lựa chọn: chặn producer để áp lực dội ngược lên nguồn; bỏ việc (chấp nhận được với log ít quan trọng); hoặc từ chối sớm bằng 429/503 kèm `Retry-After` ở tầng HTTP. Hàng đợi vô hạn chỉ dời vấn đề thành latency tăng rồi OOM.

Trong dự án em nói thật là chưa có worker pool tường minh. Ghi `search_log` và audit là một goroutine mỗi lần ghi ([search_log.go](../../internal/search/search_log.go), [audit.go](../../internal/platform/audit/audit.go)); đồng thời bị chặn gián tiếp vì mỗi lần ghi phải lấy kết nối từ pool pgx tối đa 30 ([pool.go](../../internal/platform/pg/pool.go)) và có trần 5 giây. Mirror của proxy thì một goroutine mỗi request GET được lấy mẫu, có trần 10 giây và thân tối đa 1 MiB. Ở tải flash sale hay telemetry EDR, em sẽ đổi sang channel có giới hạn cộng ghi theo lô.

**Hỏi sâu 1:** Chọn N thế nào cho đúng?
**Trả lời:** Bắt đầu từ tài nguyên nghẽn rồi đo. Ví dụ worker ghi Postgres: N nhỏ hơn số kết nối dành cho việc đó, vì N lớn hơn chỉ làm goroutine xếp hàng chờ `Acquire` của pool. Sau đó load test, xem latency p99 và độ sâu hàng đợi; tăng N mà throughput không tăng là đã chạm nút cổ chai.

**Hỏi sâu 2:** Dừng pool an toàn khi shutdown?
**Trả lời:** Producer ngừng gửi và `close(jobs)` (chỉ bên gửi đóng channel), worker thoát khi `range` hết, `wg.Wait()` có trần thời gian giống pha 2 trong [shutdown.go](../../internal/platform/lifecycle/shutdown.go). Việc dở dang phải hoặc xử lý xong, hoặc chưa bị ack để hệ thống khác giao lại.

**Bẫy:** Nói "goroutine rẻ nên cứ mỗi việc một goroutine". Đúng với stack, sai với tài nguyên phía sau.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-12. Concurrency · `errgroup` khác `WaitGroup` ở đâu

**Ý chính cần nói:**
- `errgroup.Group`: `Go(func() error)`, `Wait` trả lỗi đầu tiên.
- `errgroup.WithContext` huỷ ctx chung khi có goroutine lỗi đầu tiên; goroutine phải tự nghe ctx.
- `SetLimit(n)` giới hạn số goroutine; `Go` chặn khi đủ.
- Không bắt panic; muốn gom mọi lỗi thì tự làm với `errors.Join`. Dự án hiện không dùng errgroup.

**Trả lời mẫu:**
WaitGroup chỉ đếm, không mang lỗi và không huỷ. `errgroup` trong `golang.org/x/sync` thêm hai thứ. Thứ nhất, `g.Go(func() error)` và `g.Wait()` trả lỗi đầu tiên khác nil. Thứ hai, `errgroup.WithContext(ctx)` trả một ctx con bị huỷ ngay khi có goroutine lỗi đầu tiên, nên các goroutine còn lại dừng sớm, với điều kiện chúng truyền ctx đó xuống pgx, HTTP client. Thêm `SetLimit(n)` thì nó kiêm luôn semaphore: `Go` chặn khi đã đủ n goroutine.

Ví dụ khi cần gọi song song hai nguồn độc lập, như đếm tổng và lấy trang dữ liệu:

```go
g, ctx := errgroup.WithContext(r.Context())
var total int
var items []Item
g.Go(func() (err error) { total, err = store.Count(ctx, f); return })
g.Go(func() (err error) { items, err = store.List(ctx, f); return })
if err := g.Wait(); err != nil { return err }
```

Mỗi goroutine ghi vào biến riêng nên không có race, và `Wait` thiết lập happens-before nên đọc sau `Wait` là an toàn.

Trong dự án em nói thật là không dùng errgroup; các chỗ song song hiện có là hook shutdown (cần chạy hết và log từng lỗi, không huỷ nhau khi một hook lỗi) nên WaitGroup cộng `select` hợp hơn. Đó cũng là tiêu chí chọn: các việc phải "tất cả hoặc không" và nên dừng sớm khi một việc hỏng thì errgroup; các việc độc lập phải chạy hết thì WaitGroup.

**Hỏi sâu 1:** Goroutine trong errgroup panic thì sao?
**Trả lời:** errgroup không recover, panic trong goroutine làm sập cả process như mọi goroutine khác. Dự án có mẫu đúng ở goroutine nền: [search_log.go](../../internal/search/search_log.go) và [proxy.go](../../internal/proxy/proxy.go) đều `defer recover()` trong goroutine để log và giữ process sống.

**Hỏi sâu 2:** Muốn biết mọi lỗi chứ không chỉ lỗi đầu tiên?
**Trả lời:** Dùng WaitGroup, mỗi goroutine ghi lỗi vào ô riêng của một slice, sau `Wait` thì `errors.Join(errs...)`. Đúng cách dự án gộp lỗi hai việc chờ ở pha 2 bằng `errors.Join`.

**Bẫy:** Nghĩ rằng errgroup tự dừng goroutine đang chạy. Nó chỉ huỷ ctx; goroutine không nghe ctx vẫn chạy tới cùng.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-13. Concurrency · Mutex hay channel

**Ý chính cần nói:**
- Channel để chuyển quyền sở hữu dữ liệu hoặc báo tín hiệu; mutex để bảo vệ state dùng chung; atomic cho cờ và bộ đếm đơn giản.
- Mutex có chế độ normal và starvation (chờ quá 1ms thì trao trực tiếp); RWMutex cấm RLock đệ quy.
- Không giữ mutex qua network I/O; không copy struct chứa mutex.
- Dự án: [mq.go](../../internal/platform/mq/mq.go) dùng mutex chỉ để tráo con trỏ, `atomic.Bool` cho health, `sync.Once` cho Close.

**Trả lời mẫu:**
Câu "đừng giao tiếp bằng cách chia sẻ bộ nhớ" hay bị hiểu thành "luôn dùng channel". Em chọn theo bản chất: nếu dữ liệu đi từ goroutine này sang goroutine kia và bên gửi không đụng nữa, channel diễn đạt đúng việc chuyển quyền sở hữu, kèm cả tín hiệu (đóng channel để báo xong). Nếu nhiều goroutine cùng đọc ghi một state, như một map đếm, mutex đơn giản và nhanh hơn. Một cờ hay một bộ đếm thì atomic.

Dự án có ví dụ gom cả ba trong [mq.go](../../internal/platform/mq/mq.go). `mu sync.Mutex` (dòng 43) chỉ bảo vệ việc tráo con trỏ connection, comment ghi rõ "không phải network I/O", tức là không giữ khoá trong lúc dial lại. `connected atomic.Bool` (dòng 46) để `/health/ready` đọc O(1) mà không chạm khoá hay mạng. `stopOnce sync.Once` (dòng 48) để `Close()` gọi nhiều lần không `close(stop)` hai lần, vì đóng channel đã đóng là panic. Còn tín hiệu dừng thì đi bằng channel `stop` trong `select` của `supervise()`.

Hai chi tiết về mutex nên biết: `sync.Mutex` có chế độ normal (nhanh nhưng không công bằng, người mới đến tranh với người vừa được đánh thức) và chế độ starvation (một waiter chờ quá 1ms thì mutex chuyển sang trao trực tiếp cho người đầu hàng). RWMutex cấm RLock lồng nhau, vì một `Lock` đang chờ sẽ chặn RLock mới, RLock lồng có thể deadlock.

**Hỏi sâu 1:** Vì sao không giữ mutex trong lúc làm I/O?
**Trả lời:** Vì thời gian giữ khoá thành thời gian của mạng, mọi goroutine khác cần khoá đứng chờ theo. Trong mq.go, nếu giữ `mu` trong lúc dial lại broker 2 giây thì mọi lời đọc conn cũng treo 2 giây. Mẫu đúng: làm I/O bên ngoài, chỉ khoá để tráo kết quả.

**Hỏi sâu 2:** Khi nào dùng `sync.Map`?
**Trả lời:** Doc nói nó chuyên dụng: key ghi một lần đọc nhiều (cache chỉ lớn lên), hoặc nhiều goroutine làm việc trên các tập key rời nhau. Đa số trường hợp map thường cộng mutex là đúng. [drain.go](../../internal/platform/lifecycle/drain.go) của dự án dùng map thường cộng mutex cho bộ đếm theo nguồn.

**Bẫy:** Copy một struct chứa `sync.Mutex` (truyền theo giá trị). `go vet` có analyzer `copylocks` bắt lỗi này.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md), [02-kien-thuc-go.md](02-kien-thuc-go.md)

---

### M-14. Concurrency · Nạp lại cấu hình nóng bằng `atomic.Pointer`

**Ý chính cần nói:**
- Đọc nhiều ghi hiếm: giữ cấu hình bất biến sau một `atomic.Pointer[T]`, reader `Load` một lần, writer dựng bản mới rồi `Store`.
- Không có khoá trên đường nóng, không có lúc reader thấy bảng nửa vời.
- Parse và validate toàn bộ trước `Store`; lỗi thì giữ bảng cũ.
- Dự án: `Table{rules atomic.Pointer[[]rule]}` trong [routes.go](../../internal/proxy/routes.go), SIGHUP ở [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go) dòng 86.

**Trả lời mẫu:**
Shadowproxy của dự án là chỗ cutover và rollback: đổi một dòng `routes.yaml` từ `nest` sang `go` rồi gửi SIGHUP, không restart. Yêu cầu là request đang chạy không bao giờ thấy một bảng route nửa cũ nửa mới, và đường `Match()` chạy cho mọi request không được có khoá.

Giải pháp ở [routes.go](../../internal/proxy/routes.go) dòng 92 là `type Table struct{ rules atomic.Pointer[[]rule] }`. `Reload` đọc file, `parseRules` parse và validate toàn bộ, chỉ khi tất cả hợp lệ mới `t.rules.Store(&rules)`. Bất kỳ lỗi nào thì return sớm và bảng đang chạy giữ nguyên; file nạp theo kiểu toàn hoặc không. Ở [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go), một goroutine `for range hup` gọi `Reload` mỗi lần có SIGHUP, lỗi thì log "GIỮ bảng cũ, routing KHÔNG đổi". Một `routes.yaml` hỏng không bao giờ làm gián đoạn routing đang chạy.

Phía reader, mỗi request `Load()` con trỏ một lần rồi dùng snapshot đó tới hết. Request đang bay lúc reload vẫn dùng bảng cũ, điều đó hoàn toàn chấp nhận được. Bảng cũ được GC khi không còn ai giữ con trỏ.

So với RWMutex: RWMutex vẫn có chi phí đồng bộ cho mỗi lần đọc và rủi ro giữ khoá lâu; `atomic.Pointer` cho đọc gần như miễn phí. Đổi lại, dữ liệu sau con trỏ phải coi là bất biến. Em sẽ dùng đúng mẫu này cho xoay chứng chỉ trong EDR: `GetCertificate` đọc một `atomic.Pointer[tls.Certificate]`.

**Hỏi sâu 1:** Vì sao reader chắc chắn thấy dữ liệu đã khởi tạo đầy đủ?
**Trả lời:** Theo memory model của Go, các thao tác atomic hành xử như có một thứ tự nhất quán tuần tự, và `Store` synchronized-before `Load` đọc được giá trị đó. Mọi ghi vào slice trước `Store` vì thế nhìn thấy được sau `Load`. Điều kiện là không ai sửa slice sau khi đã `Store`.

**Hỏi sâu 2:** Nhiều writer cùng reload thì sao?
**Trả lời:** Ở dự án chỉ có một goroutine xử lý SIGHUP tuần tự nên không có hai writer. Nếu có nhiều nguồn reload, cần khoá phía writer hoặc `CompareAndSwap` để không ghi đè bản mới hơn bằng bản cũ hơn; reader vẫn không cần khoá.

**Bẫy:** `Load()` nhiều lần trong một request rồi trộn kết quả, hoặc sửa slice tại chỗ sau khi đã `Store`.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-15. Concurrency · Graceful shutdown 3 pha của dự án

**Ý chính cần nói:**
- Pha 1 (2s): readiness trả 503, `srv.Shutdown` ngừng nhận kết nối mới. Pha 2 (20s): chờ request và việc nền đang bay. Pha 3 (5s): đóng Postgres, Redis, RabbitMQ.
- Hook trong cùng pha chạy song song; mỗi pha luôn trả về trong budget nhờ WaitGroup + `select` với ctx.
- 45s = 15s preStop + 2 + 20 + 5 + 3s đệm, khớp `terminationGracePeriodSeconds`.
- Middleware `Drain` đếm request đang bay; thiếu nó thì pha 2 về ngay và pha 3 đóng pool dưới chân handler.

**Trả lời mẫu:**
Dự án port nguyên ShutdownService của Nest thành [shutdown.go](../../internal/platform/lifecycle/shutdown.go), đăng ký hook ở [cmd/api/main.go](../../cmd/api/main.go) dòng 116 tới 133. Pha 1, budget 2 giây: `readiness-flip` cho `/health/ready` trả 503 ngay để load balancer gỡ pod, và `http-stop-accepting` gọi `srv.Shutdown`. Pha 2, budget 20 giây: `drain-http` chờ bộ đếm request về 0, cộng các bộ chờ việc nền như ghi `search_log`. Pha 3, budget 5 giây: đóng pool Postgres, Redis, kết nối RabbitMQ.

`runPhase` chạy các hook của một pha song song, mỗi hook một goroutine, rồi `go func(){ wg.Wait(); close(done) }()` và `select` giữa `done` với `ctx.Done()` của `context.WithTimeout(parent, budget)`. Hook treo không kéo dài được pha, đó là điều kiện để Kubernetes không SIGKILL giữa chừng. Tổng 45 giây là 15 giây preStop cộng 27 giây ba pha cộng 3 giây đệm; comment ghi rõ đổi hằng số thì phải đổi manifest.

Chi tiết em thấy đáng kể là [middleware/drain.go](../../internal/platform/middleware/drain.go). `srv.Shutdown` ở pha 1 chỉ có 2 giây rồi bị bỏ lại. Nếu không ai đếm request thì `AwaitDrain` ở pha 2 thấy 0 việc và trả về ngay, rồi pha 3 đóng pool Postgres ngay dưới các handler còn chạy. Middleware `Drain` tăng bộ đếm khi request vào và `defer Done` khi ra, kể cả khi panic, để pha 2 thật sự có gì để chờ. Tên nguồn dùng hằng `DrainSourceHTTP` chung cho hai đầu, để lệch chuỗi là lỗi biên dịch chứ không phải bug im lặng.

Phải nói thật: repo Go chưa có manifest Kubernetes; con số 45 giây là ràng buộc thiết kế khớp với Nest.

**Hỏi sâu 1:** Vì sao cần preStop chờ 15 giây trước khi xử lý SIGTERM?
**Trả lời:** Vì Kubernetes gỡ pod khỏi endpoints bất đồng bộ, song song với preStop và SIGTERM. Nếu tắt ngay, kube-proxy hoặc load balancer chưa cập nhật vẫn gửi request mới tới pod đang tắt và nhận lỗi kết nối. Chờ một khoảng cho việc gỡ lan ra hết rồi mới ngừng nhận.

**Hỏi sâu 2:** `srv.Shutdown` có chờ WebSocket không?
**Trả lời:** Không. Doc nói Shutdown không đóng cũng không chờ kết nối đã bị hijack. Khi dự án làm SP6 realtime (Engine.IO tự viết), phải tự theo dõi kết nối đó và dùng `RegisterOnShutdown` để báo chúng đóng. Với gRPC stream sau này thì dùng `GracefulStop` có trần thời gian rồi `Stop`.

**Hỏi sâu 3:** Một hook phớt lờ ctx thì sao?
**Trả lời:** Pha vẫn đi tiếp đúng budget vì `select` chọn nhánh `ctx.Done()`, log "pha vượt budget, đi tiếp". Goroutine của hook đó rò, nhưng comment chấp nhận vì `runPhase` chỉ chạy một lần khi tiến trình đang thoát.

**Bẫy:** Gọi `os.Exit` ngay khi nhận SIGTERM, hoặc đặt tổng budget các pha lớn hơn grace period của Kubernetes.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md), [08-linux-docker-git.md](08-linux-docker-git.md)

---

### M-16. Concurrency · Rate limiter: token bucket và sliding window

**Ý chính cần nói:**
- Fixed window: rẻ nhưng cho bùng gấp đôi ở mép cửa sổ. Sliding window log (ZSET): chính xác, tốn bộ nhớ O(số request). Token bucket: cho burst tới capacity, O(1) bộ nhớ.
- Phân tán thì phải có thao tác nguyên tử ở Redis (Lua).
- Dự án có cả hai: sliding window bằng pipeline ZSET (fail-open khi Redis lỗi) và token bucket bằng Lua.
- Fail-open hay fail-closed là quyết định bảo mật (OWASP A10:2025).

**Trả lời mẫu:**
Dự án có hai bộ giới hạn, đều dùng Redis chung với Nest. Thứ nhất là sliding window log ở [ratelimit.go](../../internal/platform/ratelimit/ratelimit.go): key `rate_limit:{subject}:{path}` là một ZSET, mỗi request chạy một pipeline `ZREMRANGEBYSCORE` xoá phần cũ hơn cửa sổ, `ZCARD` đếm, `ZADD` thêm request hiện tại, `EXPIRE`. Quyết định dựa vào `ZCARD` đọc trước `ZADD`, nên request bị 429 vẫn được ghi. Ưu điểm là chính xác theo cửa sổ trượt; nhược điểm là bộ nhớ tỉ lệ với số request trong cửa sổ.

Thứ hai là token bucket ở [token_bucket.lua](../../internal/platform/ratelimit/token_bucket.lua): một hash giữ `tokens` và `updated`; script tính số token nạp thêm theo thời gian trôi, nếu đủ `cost` thì trừ và cho qua, rồi `PEXPIRE` gấp đôi thời gian nạp đầy. Script Lua chạy nguyên tử trong Redis, bộ nhớ O(1) mỗi key, cho phép burst tới capacity rồi giữ nhịp trung bình. Thời điểm `now` do app truyền vào để tránh gọi `TIME` (thuận lợi cho cluster mode).

Chỗ em muốn nói kỹ là hành vi khi Redis lỗi. Sliding window port nguyên Nest: pipeline lỗi thì log warn rồi coi `ZCARD = 0`, tức fail-open. Token bucket chỉ cho qua khi lỗi chứa đúng ba chuỗi như Nest, còn lại trả 500. Với API thương mại, fail-open giữ trải nghiệm khi Redis chập chờn; với API nhạy cảm như login hay lệnh điều khiển agent EDR, em sẽ fail-closed hoặc có giới hạn cục bộ dự phòng.

**Hỏi sâu 1:** Pipeline không phải MULTI thì có race không?
**Trả lời:** Có. Pipeline chỉ gom lệnh để giảm round-trip, không nguyên tử. Hai request đồng thời có thể cùng đọc `ZCARD = max-1` và cùng được qua, nên giới hạn có thể vượt một chút. Dự án chấp nhận để khớp byte với Nest; muốn chặt thì gói cả bốn bước vào một script Lua như token bucket.

**Hỏi sâu 2:** Khi nào dùng `golang.org/x/time/rate` thay Redis?
**Trả lời:** Khi giới hạn theo từng process là đủ: bảo vệ một dependency khỏi chính instance này, hoặc giới hạn số handshake TLS mỗi giây trên một server EDR. `rate.Limiter` là token bucket với `Allow`, `Wait(ctx)`, `Reserve`. Giới hạn theo user hoặc IP trên nhiều instance thì cần kho chung như Redis.

**Bẫy:** Nói pipeline của Redis là transaction. Hoặc không nhắc tới hành vi khi kho đếm lỗi.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md), [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

## Phần 3. Node.js, PHP và Go

### M-17. Node/PHP/Go · Các phase của event loop, `nextTick`, Promise, `setImmediate`

**Ý chính cần nói:**
- Phase của libuv: timers, pending callbacks, idle/prepare, poll, check (`setImmediate`), close callbacks.
- `process.nextTick` không thuộc loop: hàng nextTick xả sau thao tác hiện tại, trước Promise microtask (trong CommonJS).
- `setTimeout(0)` với `setImmediate` ở main module: thứ tự không xác định; trong callback I/O: `setImmediate` luôn trước.
- Go không có hàng microtask; goroutine được lập lịch preemptive trên nhiều core.

**Trả lời mẫu:**
Event loop của Node do libuv chạy, mỗi vòng đi qua các phase theo thứ tự: timers chạy callback của `setTimeout`/`setInterval` đã tới hạn; pending callbacks chạy callback I/O bị hoãn, ví dụ lỗi TCP; idle và prepare là nội bộ; poll lấy sự kiện I/O mới và chạy gần như mọi callback I/O, Node có thể chặn chờ ở đây; check chạy `setImmediate`; close callbacks chạy `socket.on('close')`. Mỗi phase có hàng FIFO riêng. Từ libuv 1.45 (Node 20), timers chạy sau poll mỗi vòng.

Ngoài các phase còn hai hàng microtask. Sau mỗi callback, Node xả hết hàng `process.nextTick`, rồi hàng Promise (`.then`, phần tiếp sau `await`), lặp tới khi cả hai rỗng mới sang callback tiếp. Câu đố kinh điển trong CommonJS:

```js
setTimeout(() => console.log('timeout'), 0);
setImmediate(() => console.log('immediate'));
Promise.resolve().then(() => console.log('promise'));
process.nextTick(() => console.log('nextTick'));
console.log('sync');
// sync, nextTick, promise, rồi timeout và immediate theo thứ tự không xác định
```

`timeout` với `immediate` ở main module không xác định vì phụ thuộc thời điểm vào loop; nhưng đặt cả hai trong callback của `fs.readFile` thì `setImmediate` luôn trước, vì sau poll là check. Có một sắc thái em nói kèm: trong ES module, code top-level chạy trong một microtask nên `promise` có thể in trước `nextTick`.

So với Go: không có hàng microtask hay phase nào để thuộc. Mỗi request là một goroutine viết tuần tự, scheduler preemptive phân lên `GOMAXPROCS` P. Thứ tự giữa các goroutine chỉ được đảm bảo qua đồng bộ tường minh: channel, mutex, WaitGroup.

**Hỏi sâu 1:** Gọi `process.nextTick` đệ quy thì sao?
**Trả lời:** Hàng nextTick không bao giờ rỗng nên loop không bao giờ tới phase poll: I/O bị bỏ đói, server không nhận request mới dù CPU không làm gì nặng. Chính tài liệu Node khuyên dùng `setImmediate` trong mọi trường hợp và nói tên hai hàm lẽ ra nên đổi cho nhau.

**Hỏi sâu 2:** `await` có tạo thread không?
**Trả lời:** Không. `await` tách hàm thành phần trước và phần sau; phần sau chạy như microtask khi Promise resolve, vẫn trên thread JS đó. Một hàm `async` có vòng lặp CPU nặng vẫn chặn loop.

**Bẫy:** Khẳng định chắc chắn `setTimeout(0)` luôn chạy trước `setImmediate`.
**Ôn thêm:** [03-so-sanh-go-node-php.md](03-so-sanh-go-node-php.md)

---

### M-18. Node/PHP/Go · Thread pool của libuv và những gì dùng nó

**Ý chính cần nói:**
- Pool mặc định 4 thread, đổi bằng `UV_THREADPOOL_SIZE` lúc khởi động, tối đa 1024; pool dùng chung toàn process.
- Dùng pool: mọi fs API (trừ `FSWatcher` và bản sync), `dns.lookup`, `crypto.pbkdf2/scrypt/randomBytes/randomFill/generateKeyPair`, zlib async, C++ addon.
- I/O mạng không dùng pool: đi qua epoll, kqueue, IOCP.
- Go: file I/O chặn M nhưng P được handoff; bcrypt chạy trên goroutine của request, dùng mọi core.

**Trả lời mẫu:**
"Node đơn luồng" chỉ đúng với JavaScript của mình. Bên dưới libuv có một thread pool mặc định 4 thread, chỉnh bằng biến `UV_THREADPOOL_SIZE` lúc khởi động, tối đa 1024 từ libuv 1.30. Pool là toàn cục, mọi loop dùng chung. Những gì chạy trên pool: mọi thao tác file system trừ `fs.FSWatcher` và các bản sync; `dns.lookup` và `dns.lookupService`; crypto nặng như `pbkdf2`, `scrypt`, `randomBytes`, `randomFill`, `generateKeyPair`; zlib bản async; và C++ addon. Socket mạng thì không: libuv giao cho epoll trên Linux, kqueue trên macOS, IOCP trên Windows.

Hệ quả thực tế: nếu 4 thao tác đọc file lớn đang chiếm pool, một lời gọi HTTP ra ngoài có thể chậm vì `dns.lookup` của nó phải xếp hàng sau. Tương tự, băm mật khẩu bằng gói native chạy trên pool, nên login dồn dập cạnh tranh với fs và DNS. Gói thuần JS thì còn tệ hơn vì chạy thẳng trên main thread.

Trong Go không có pool cố định kiểu đó. Đọc file là syscall chặn, M bị giữ nhưng `sysmon` handoff P sang M khác, nên goroutine khác vẫn chạy. DNS có resolver thuần Go hoặc cgo, chọn bằng `GODEBUG=netdns`. Ở dự án, mật khẩu băm bằng bcrypt cost 12 trên goroutine của chính request, scheduler phân lên mọi core. Dự án còn so mật khẩu với một dummy hash cost 12 khi email không tồn tại ([service.go](../../internal/iam/auth/service.go), `SinhDummy` ở [cmd/api/main.go](../../cmd/api/main.go)) để thời gian phản hồi như nhau, chống dò user qua timing.

**Hỏi sâu 1:** Có nên tăng `UV_THREADPOOL_SIZE` lên thật lớn?
**Trả lời:** Tăng giúp khi pool là nút cổ chai thật (nhiều fs, DNS, crypto). Nhưng thêm thread là thêm bộ nhớ và context switch, và không giải quyết code CPU nặng chạy trên main thread. Phải đo trước: event loop lag cao hay pool đầy.

**Hỏi sâu 2:** Vì sao bcrypt cost 12 lại là chi tiết đáng nói?
**Trả lời:** Mỗi lần băm tốn CPU đáng kể theo thiết kế. Ở Node, chạy trên pool 4 thread thì chỉ 4 lần băm song song; ở Go, nó là CPU-bound trên goroutine, chạy song song theo số core và được preempt. Đó cũng là lý do login phải có giới hạn tốc độ: dự án khoá email sau 5 lần sai và IP sau 20 lần.

**Bẫy:** Nói "Node dùng thread pool cho mọi I/O". Socket mạng không dùng pool.
**Ôn thêm:** [03-so-sanh-go-node-php.md](03-so-sanh-go-node-php.md)

---

### M-19. Node/PHP/Go · CPU-bound trong Node và sự cố NB-058

**Ý chính cần nói:**
- Một callback CPU nặng chặn event loop, mọi request khác treo, health check timeout.
- Cách xử lý ở Node: chia nhỏ và nhường bằng `setImmediate`, `worker_threads`, `cluster` hoặc process riêng, tách service, giới hạn input, tránh regex ReDoS.
- NB-058: payload `Decimal` giả làm decimal.js lặp vô hạn sau UPDATE, Nest ngừng phục vụ mọi người tới khi restart; Go từ chối trước UPDATE (ID-036).
- Trong Go, goroutine lặp vô hạn chiếm một P, goroutine khác vẫn chạy nhờ nhiều P và async preemption.

**Trả lời mẫu:**
Node phục vụ nhiều client bằng một thread JS, nên triết lý là event loop để điều phối chứ không để làm việc. Một đoạn CPU nặng, như `JSON.parse` 50 MB (tài liệu Node đo khoảng 1,3 giây), regex ReDoS, hay vòng lặp vô hạn, chặn toàn bộ process: mọi request khác đứng, health check timeout.

Dự án có một ví dụ thật em rất hay kể: NB-058 trong [nest-bugs.md](../nest-bugs.md). Route anonymize của admin nhận trường `reason`; nếu `reason` là một object giả dạng `{"__prismaRawParameters__":true, ... "$type":"Decimal" ...}` thì Prisma gọi `new Decimal(value)`, và `toJSON` của decimal.js lặp vô hạn ngay sau câu UPDATE. Request không bao giờ trả về, event loop bị chặn với mọi request khác, Nest ngừng phục vụ mọi người dùng cho tới khi restart, user bị scrub nửa vời. Phía Go không port hành vi đó: theo ID-036 trong [intentional-diffs.md](../intentional-diffs.md), Go trả 500 trước UPDATE.

Cách xử lý ở Node: chia việc nặng thành mẩu nhỏ và nhường loop bằng `setImmediate`; đẩy sang `worker_threads` (thread V8 riêng, trao đổi bằng `postMessage`, tốn chi phí serialize); chạy nhiều process bằng `cluster` hoặc pm2; tách hẳn thành service khác; và quan trọng nhất là validate input chặt để payload lạ không tới được thư viện.

Trong Go, một goroutine lặp vô hạn chỉ chiếm một P. Goroutine khác vẫn chạy trên các P còn lại, và từ Go 1.14 có async preemption nên ngay cả trên cùng P cũng không bị bỏ đói. Nó vẫn là bug, vẫn đốt một core, nhưng không làm sập cả dịch vụ.

**Hỏi sâu 1:** `worker_threads` khác `cluster` thế nào?
**Trả lời:** `worker_threads` là nhiều thread trong cùng process, mỗi thread một V8 isolate và event loop riêng, chia sẻ được `SharedArrayBuffer`; hợp để đẩy một việc CPU ra khỏi main thread. `cluster` là nhiều process, mỗi process một event loop, chia nhau cổng nghe; hợp để dùng nhiều core cho cả server. Cả hai đều phải serialize dữ liệu khi trao đổi.

**Hỏi sâu 2:** Trong Go thì vòng lặp CPU có tự dừng khi ctx bị huỷ không?
**Trả lời:** Không. ctx chỉ là tín hiệu; vòng lặp thuần tính toán phải tự kiểm `ctx.Err()` định kỳ. Vì vậy Go vẫn cần giới hạn kích thước input, ví dụ `jsbody` của dự án giới hạn thân 100 KB (`TranByte`), parser không đệ quy nên thân lồng sâu chỉ tốn heap chứ không tràn stack, `jsquery` giới hạn độ sâu khi validate (`DoSauToiDa = 1272`), và bộ kiểm cú pháp được fuzz trong CI.

**Bẫy:** Nói "Go không bị vấn đề CPU-bound". Go không chặn cả server, nhưng một goroutine lặp vô hạn vẫn đốt CPU và giữ tài nguyên của request.
**Ôn thêm:** [03-so-sanh-go-node-php.md](03-so-sanh-go-node-php.md)

---

### M-20. Node/PHP/Go · FrankenPHP, RoadRunner, Swoole so với PHP-FPM

**Ý chính cần nói:**
- PHP-FPM: master + pool worker process, mỗi worker một request, bootstrap rồi vứt hết (share-nothing); đồng thời bằng `pm.max_children`.
- OPcache giữ opcode trong shared memory; JIT mặc định tắt từ PHP 8.4.
- Long-running (FrankenPHP worker mode, RoadRunner, Swoole): boot một lần, nhanh hơn nhưng rò state và rò bộ nhớ giữa request.
- Go vốn là long-running: state chia sẻ nên phải lo đồng bộ (mutex, atomic, `-race`).

**Trả lời mẫu:**
PHP cổ điển chạy bằng PHP-FPM: một master quản lý pool worker process, mỗi worker xử lý đúng một request tại một thời điểm. Mỗi request khởi động lại ứng dụng (autoload, container, routing của framework), chạy xong thì giải phóng toàn bộ, nên request sau không thấy gì của request trước. Số request đồng thời chính là `pm.max_children`; `pm` có ba kiểu static, dynamic, ondemand. Khi worker chờ DB 200ms thì process đó ngồi chờ, không phục vụ ai khác. OPcache giữ opcode đã biên dịch trong shared memory (mặc định 128 MB) để bootstrap đỡ tốn; JIT có từ 8.0 nhưng mặc định `disable` từ 8.4, vì web điển hình nghẽn ở I/O chứ không ở CPU.

Mô hình long-running bỏ chi phí bootstrap mỗi request. FrankenPHP worker mode boot ứng dụng một lần, script worker gọi `frankenphp_handle_request` trong vòng lặp, mặc định 2 worker mỗi CPU, có `MAX_REQUESTS` để tái sinh worker khi thư viện rò bộ nhớ. Nó reset superglobals, body, header, session giữa request, nhưng không reset biến static, biến global, cache trong bộ nhớ, `ini_set`, timezone mặc định. RoadRunner là app server viết bằng Go giữ worker PHP sống lâu và nói chuyện qua pipe. Swoole là extension C có server coroutine, hook các hàm I/O chặn thành non-blocking. Rủi ro chung: state rò giữa request, rò bộ nhớ, kết nối DB chết phải tự nối lại.

Go thì sinh ra đã long-running: mỗi request là một goroutine trong một process sống lâu, state dùng chung, nên vấn đề không phải "reset state" mà là đồng bộ đúng. Từ PHP sang, em phải tập thói quen mới: biến package-level là dùng chung giữa mọi request, cần mutex hoặc atomic như [mq.go](../../internal/platform/mq/mq.go).

**Hỏi sâu 1:** Với EDR giữ hàng chục nghìn kết nối agent lâu dài, PHP-FPM có hợp không?
**Trả lời:** Không. Mỗi kết nối sống lâu chiếm một worker suốt thời gian kết nối, nên số agent bị giới hạn bởi số process và RAM. Long-running PHP đỡ hơn nhưng vẫn không tự nhiên bằng Go với goroutine stack khởi đầu 2 KB và netpoller.

**Hỏi sâu 2:** `pm.max_requests` để làm gì?
**Trả lời:** Tái sinh worker sau N request để chặn rò bộ nhớ của thư viện bên thứ ba; mặc định 0 là không tái sinh. FrankenPHP có `MAX_REQUESTS` cùng mục đích. Đó là thừa nhận rằng PHP không được thiết kế cho process chạy lâu.

**Bẫy:** Nói Swoole hay FrankenPHP "giống hệt Go". Chúng giải quyết chi phí bootstrap và I/O, nhưng mô hình state và hệ sinh thái khác hẳn.
**Ôn thêm:** [03-so-sanh-go-node-php.md](03-so-sanh-go-node-php.md)

---

## Phần 4. Lập trình mạng và TLS

### M-21. Mạng/TLS · Timeout của `http.Server` và Slowloris

**Ý chính cần nói:**
- Giá trị 0 của mọi timeout nghĩa là không có timeout; các hàm cấp package như `http.ListenAndServe` không cho đặt timeout.
- `ReadHeaderTimeout` chống Slowloris; `ReadTimeout` tính tới hết đọc body; `WriteTimeout` cho vòng đời ghi response; `IdleTimeout` cho keep-alive, bằng 0 thì dùng `ReadTimeout`.
- Dự án: [cmd/api/main.go](../../cmd/api/main.go) đặt `ReadHeaderTimeout` 10s và `ReadTimeout` 300s (bằng `requestTimeout` của Node từ bản 18), không đặt `WriteTimeout`, `IdleTimeout`.
- Stream dài thì không đặt `WriteTimeout` cấp server, dùng deadline theo request.

**Trả lời mẫu:**
Zero value của `http.Server` không có timeout nào, nên ra Internet là nguy hiểm. Slowloris là kiểu tấn công mở rất nhiều kết nối rồi gửi header thật chậm, mỗi lần vài byte. Không có hạn đọc header thì mỗi kết nối giữ một goroutine và một file descriptor mãi mãi, server cạn FD trước khi cạn CPU. `ReadHeaderTimeout` chặn đúng điều này.

Bốn timeout em phân biệt thế này. `ReadHeaderTimeout`: hạn đọc xong header, bằng 0 thì lấy `ReadTimeout`. `ReadTimeout`: tính từ lúc accept tới khi đọc xong body. `WriteTimeout`: reset mỗi khi đọc header request mới, bao vòng đời ghi response; với HTTPS nó bao cả bắt tay TLS. `IdleTimeout`: thời gian chờ request kế trên kết nối keep-alive; bằng 0 thì dùng `ReadTimeout`, cả hai 0 thì không giới hạn. `MaxHeaderBytes` mặc định 1 MB.

Trong dự án, `serverAPI` ở [cmd/api/main.go](../../cmd/api/main.go) dòng 164 tới 180 đặt `ReadHeaderTimeout: 10s` và `ReadTimeout: 300s`. 300 giây không phải tuỳ tiện: đó là `server.requestTimeout` mặc định của Node từ bản 18, để Go hành xử như Nest khi client upload chậm. Không đặt `WriteTimeout` và `IdleTimeout`; comment giải thích kết nối rảnh vì thế bị đóng sau 300 giây, vô hại vì shadowproxy phía trước chỉ giữ kết nối rảnh 90 giây. Shadowproxy là cổng hướng ra ngoài nên `ReadHeaderTimeout` 10 giây ở [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go) dòng 104 càng quan trọng.

Nếu làm server EDR có stream dài, em không đặt `WriteTimeout` cấp server vì nó sẽ cắt stream; thay vào đó dùng `http.ResponseController` để đặt deadline theo từng request (Go 1.20), hoặc keepalive và `MaxConnectionAge` của gRPC.

**Hỏi sâu 1:** Timeout cho một handler cụ thể thì làm sao?
**Trả lời:** Bọc ctx bằng `context.WithTimeout(r.Context(), d)` và truyền xuống driver, như dự án làm với `pg.TimeoutTruyVanDong` 8 giây; hoặc `http.TimeoutHandler` để trả 503 khi handler quá hạn. Timeout cấp server là lưới chung, timeout theo handler là ngân sách nghiệp vụ.

**Hỏi sâu 2:** Ngoài timeout, chống tài nguyên bị vắt kiệt thế nào?
**Trả lời:** Giới hạn kích thước body (`http.MaxBytesReader`; dự án giới hạn 100 KB trong `jsbody`), giới hạn header, rate limit, và load shedding bằng semaphore trả 503 khi quá tải. Ở tầng OS là `ulimit -n` và backlog của listen.

**Bẫy:** Dùng `http.ListenAndServe(addr, h)` trực tiếp cho server public, hoặc nghĩ `ReadTimeout` lớn là an toàn khi không có `ReadHeaderTimeout`.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-22. Mạng/TLS · Tái dùng `http.Client`, Transport, đóng body, CLOSE_WAIT

**Ý chính cần nói:**
- `http.Client` và `Transport` an toàn đồng thời và phải tái dùng; tạo mới mỗi request phá pool keep-alive.
- `http.Get` dùng `DefaultClient` không có timeout; `DefaultMaxIdleConnsPerHost` chỉ 2.
- Luôn đọc hết và `Close` body để tái dùng kết nối (Go 1.27 tự xả phần chưa đọc khi Close).
- CLOSE_WAIT tăng dần là bug phía mình: peer đã gửi FIN mà ứng dụng chưa đóng socket.

**Trả lời mẫu:**
`http.Client` giữ một `Transport`, và Transport giữ pool kết nối keep-alive. Doc nói rõ Client và Transport nên được tái dùng và an toàn khi nhiều goroutine dùng chung. Tạo `&http.Client{}` mới cho mỗi request là mất pool: mỗi lần dial lại, bắt tay TLS lại, phía client để lại hàng loạt socket TIME_WAIT và có thể cạn ephemeral port. `http.Get` dùng `DefaultClient` không có timeout nên có thể treo mãi.

Một bẫy ít người biết: `DefaultMaxIdleConnsPerHost` chỉ bằng 2. Gọi nhiều request đồng thời tới cùng một host thì kết nối thứ ba trở đi bị đóng khi trả về, lần sau phải dial lại. Dự án xử lý đúng chỗ này ở [es.go](../../internal/platform/es/es.go): `taoTransport` clone `DefaultTransport`, đặt `MaxIdleConnsPerHost = 64` (comment so với undici của Nest giữ tới 256), dial timeout 10 giây, keep-alive 30 giây, `ResponseHeaderTimeout` theo hạn của ES. Client MinIO trong [s3.go](../../internal/platform/storage/s3.go) có `Timeout: 30s`; các chỗ đọc response đều `defer res.Body.Close()`, và chỗ không cần thân thì `io.Copy(io.Discard, res.Body)` để đọc hết, kết nối quay về pool.

CLOSE_WAIT là trạng thái TCP khi peer đã gửi FIN, kernel đã ACK, nhưng ứng dụng mình chưa gọi close. Thấy CLOSE_WAIT tăng dần trên server Go thì gần như chắc là bug của mình: quên `resp.Body.Close()` ở outbound client, hoặc goroutine xử lý kết nối bị chặn mãi vì không có deadline. Kiểm bằng `ss -tanp state close-wait`, rồi xem stack goroutine.

**Hỏi sâu 1:** `Client.Timeout` khác ctx deadline thế nào?
**Trả lời:** `Client.Timeout` là trần tổng cho cả exchange: dial, redirect, tới đọc hết body. Ctx deadline gắn với request và lan từ request gốc, phù hợp ngân sách theo từng lời gọi. Em dùng cả hai: Client có trần an toàn, mỗi lời gọi có ctx riêng. Transport có thêm hạn theo pha: `TLSHandshakeTimeout`, `ResponseHeaderTimeout`.

**Hỏi sâu 2:** Retry lời gọi ra ngoài thế nào cho đúng?
**Trả lời:** Chỉ retry thao tác idempotent hoặc có Idempotency-Key, dùng exponential backoff có jitter. Và đừng retry khi chính người gọi đã huỷ: [es.go](../../internal/platform/es/es.go) có `thuLaiKhiLoi` chỉ retry khi `req.Context().Err() == nil`, giống Nest không retry khi request bị abort.

**Bẫy:** Chỉ `Close` body mà không đọc hết ở các bản trước 1.27, hoặc nghĩ TIME_WAIT nhiều ở server là bug. TIME_WAIT nằm ở bên chủ động đóng, thường vô hại ở server.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-23. Mạng/TLS · HTTP/2 multiplexing và head-of-line blocking

**Ý chính cần nói:**
- HTTP/1.1: mỗi kết nối một request tại một thời điểm; pipelining dính HOL ở tầng ứng dụng nên trình duyệt mở nhiều kết nối.
- HTTP/2: frame nhị phân, nhiều stream trên một TCP, HPACK, flow control bằng WINDOW_UPDATE (cửa sổ đầu 65 535 byte).
- Vẫn còn HOL ở tầng TCP: mất một gói thì mọi stream chờ. HTTP/3 chạy trên QUIC/UDP để bỏ HOL tầng transport.
- gRPC chạy trên HTTP/2; kết nối sống lâu làm load balancer L4 ghim mọi request vào một backend.

**Trả lời mẫu:**
Với HTTP/1.1, một kết nối chỉ xử lý một request tại một thời điểm. Pipelining cho gửi liên tiếp nhưng response phải trả đúng thứ tự, một response chậm chặn các response sau, gọi là head-of-line blocking ở tầng ứng dụng; nên trình duyệt mở nhiều kết nối song song.

HTTP/2 đổi sang frame nhị phân (DATA, HEADERS, SETTINGS, WINDOW_UPDATE, PING, GOAWAY, RST_STREAM...), mỗi request là một stream có id, nhiều stream xen kẽ trên cùng một kết nối TCP. Header nén bằng HPACK. Mỗi stream và cả kết nối có flow control: bên nhận cấp "cửa sổ" bằng WINDOW_UPDATE, cửa sổ khởi đầu 65 535 byte. Flow control này là cơ chế backpressure tự nhiên: server đọc chậm thì cửa sổ cạn và bên gửi phải chờ.

Nhưng HTTP/2 vẫn dính HOL ở tầng TCP: TCP là một dòng byte có thứ tự, mất một gói thì mọi stream đều chờ gói đó được gửi lại. HTTP/3 chạy trên QUIC (UDP), stream độc lập ở tầng transport, TLS 1.3 tích hợp, có connection migration.

Trong Go, `net/http` tự bật HTTP/2 khi chạy TLS, thương lượng bằng ALPN "h2"; Go 1.24 thêm HTTP/2 không mã hoá theo kiểu prior knowledge. Dự án em hiện chưa có TLS server: các service sau shadowproxy nói HTTP/1.1 thường, nên em không có kinh nghiệm vận hành HTTP/2 thật trong dự án. Với EDR, gRPC trên HTTP/2 là lựa chọn tự nhiên cho kênh agent, và em biết bẫy lớn nhất của nó là load balancing.

**Hỏi sâu 1:** Vì sao gRPC qua load balancer L4 không cân bằng?
**Trả lời:** Vì một kết nối HTTP/2 sống lâu mang mọi request của client đó; L4 chỉ cân bằng kết nối, nên mọi request bị ghim vào một backend. Phải cân bằng phía client (resolver cộng `round_robin`, ví dụ headless Service trong Kubernetes) hoặc dùng proxy L7 hiểu HTTP/2 như Envoy. `MaxConnectionAge` phía server buộc client nối lại định kỳ để phân bổ lại khi scale out.

**Hỏi sâu 2:** HTTP/2 có lỗ hổng gì nổi tiếng?
**Trả lời:** Rapid Reset (CVE-2023-44487): client mở stream rồi gửi RST_STREAM ngay, lặp lại thật nhanh để server tốn công dựng handler mà không bị giới hạn số stream đồng thời. Go đã vá bằng cách giới hạn số handler chạy đồng thời. Bài học là mọi giới hạn phải tính cả công việc đã huỷ.

**Bẫy:** Nói "HTTP/2 hết hoàn toàn head-of-line blocking". Chỉ hết ở tầng ứng dụng, tầng TCP vẫn còn.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-24. Mạng/TLS · Các bước bắt tay TLS 1.3

**Ý chính cần nói:**
- Client gửi `ClientHello` có sẵn `key_share` (đoán nhóm trao đổi khoá) nên chỉ mất 1-RTT; đoán sai thì HelloRetryRequest thêm 1 RTT.
- Sau `ServerHello` mọi thứ được mã hoá: EncryptedExtensions, CertificateRequest (nếu mTLS), Certificate, CertificateVerify, Finished.
- So với 1.2: chỉ còn (EC)DHE nên luôn có forward secrecy, chỉ AEAD, chứng chỉ được mã hoá, HKDF.
- 0-RTT nhanh nhưng không chống replay và không forward secret; Go 1.24 bật mặc định trao đổi khoá lai hậu lượng tử X25519MLKEM768.

**Trả lời mẫu:**
Em đi theo luồng trong RFC 8446 (nay đã bị RFC 9846 thay thế, em chưa đọc bản mới). Client gửi `ClientHello` kèm `key_share` cho nhóm nó đoán server sẽ chọn, cộng `signature_algorithms` và tuỳ chọn PSK. Server trả `ServerHello` với `key_share` của nó. Từ đây hai bên đã có khoá chung qua (EC)DHE, nên mọi message sau đều được mã hoá: `EncryptedExtensions` (ví dụ ALPN), `CertificateRequest` nếu đòi client xác thực, `Certificate`, `CertificateVerify` là chữ ký bằng private key trên transcript để chứng minh sở hữu khoá, và `Finished` là HMAC trên transcript để bảo đảm toàn vẹn bắt tay. Client kiểm, gửi `Finished` (cộng `Certificate`, `CertificateVerify` của nó nếu là mTLS), rồi dữ liệu đi hai chiều. Tổng cộng 1-RTT, so với 2-RTT của TLS 1.2. Nếu client đoán sai nhóm, server trả HelloRetryRequest và tốn thêm một vòng.

Khác biệt với 1.2: bỏ static RSA và static DH nên mọi kết nối có forward secrecy; chỉ còn cipher AEAD; chứng chỉ được mã hoá (1.2 gửi rõ); dùng HKDF; phiên bản thương lượng qua extension `supported_versions`; session ID và ticket gộp thành PSK.

Resumption bằng PSK; 0-RTT cho phép gửi dữ liệu ngay flight đầu, nhưng dữ liệu đó không forward secret và có thể bị replay giữa các kết nối, nên chỉ hợp cho request idempotent.

Trong Go: cipher suite TLS 1.3 không cấu hình được (`Config.CipherSuites` chỉ áp cho 1.0 tới 1.2); `MinVersion` mặc định 1.2. Go 1.24 bật mặc định X25519MLKEM768 khi `CurvePreferences` để nil, Go 1.26 thêm SecP256r1MLKEM768. Em nói thật dự án chưa có TLS server; TLS chỉ xuất hiện ở kết nối tới Postgres nếu cấu hình.

**Hỏi sâu 1:** Vì sao EDR nên tắt 0-RTT?
**Trả lời:** Lệnh tới agent hay policy không idempotent; kẻ nghe lén có thể phát lại flight đầu và lệnh chạy hai lần. Lợi ích một RTT không đáng với rủi ro đó. Kênh agent là kết nối sống lâu, chi phí bắt tay chỉ trả một lần.

**Hỏi sâu 2:** Trao đổi khoá lai hậu lượng tử gây sự cố gì?
**Trả lời:** Key share ML-KEM lớn (cỡ hơn 1 KB) làm `ClientHello` vượt một gói. Release notes Go 1.24 nhắc tới server lỗi không xử lý được record lớn, dẫn tới bắt tay treo. Với dữ liệu telemetry nhạy cảm và lưu lâu (rủi ro "thu trước, giải mã sau"), em giữ mặc định và chỉ tắt khi gặp middlebox lỗi.

**Bẫy:** Nói "TLS 1.3 vẫn cho cấu hình cipher suite trong Go", hoặc đặt chứng chỉ client trong `ClientHello`.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-25. Mạng/TLS · Xác minh chuỗi chứng chỉ và SAN

**Ý chính cần nói:**
- Dựng chuỗi leaf, intermediate tới root có trong trust store; kiểm chữ ký, hạn (NotBefore/NotAfter), basicConstraints, KeyUsage/EKU, name constraints.
- Danh tính kiểm trên SAN (DNS, IP, URI); CN là kiểu cũ.
- `x509.Certificate.Verify` với `Roots`, `Intermediates`, `DNSName`, `KeyUsages`; Go 1.24 từ chối chữ ký SHA-1.
- `crypto/x509` không tự kiểm CRL/OCSP; thu hồi vốn yếu nên xu hướng là chứng chỉ ngắn hạn.

**Trả lời mẫu:**
Chứng chỉ X.509 gắn một public key với một danh tính và được CA ký. Xác minh gồm hai việc. Việc một là dựng chuỗi tin cậy: từ chứng chỉ leaf, qua các intermediate mà server gửi kèm, lên tới một root có sẵn trong trust store. Mỗi mắt xích phải có chữ ký hợp lệ của mắt trên, còn trong hạn, và các CA phải có `basicConstraints cA=true`, đúng `pathLen`, đúng name constraints. Việc hai là kiểm mục đích và danh tính: EKU phải có `serverAuth` cho server hoặc `clientAuth` cho client, và tên host phải khớp một mục trong Subject Alternative Name. CN là kiểu cũ; danh tính nên nằm trong SAN, với agent thì SAN URI dạng `spiffe://...`.

Trong Go, `crypto/tls` làm việc này tự động với `RootCAs` hoặc system pool. Gọi tay thì `cert.Verify(x509.VerifyOptions{Roots, Intermediates, DNSName, KeyUsages, CurrentTime})`. Go 1.24 bỏ hỗ trợ chữ ký SHA-1 và thêm kiểm policy.

Về thu hồi, `crypto/x509` không tự kiểm CRL hay OCSP; muốn thì tự làm trong `VerifyConnection`. Thu hồi vốn yếu: client thường soft-fail khi không liên lạc được OCSP responder, CRL cập nhật trễ. Nên hướng hiện đại là chứng chỉ ngắn hạn, xoay tự động, cộng denylist nội bộ cho trường hợp khẩn cấp.

Dự án em chưa có TLS server hay PKI riêng. Em liên hệ được với một chỗ: client MinIO trong [s3.go](../../internal/platform/storage/s3.go) chọn `https:` khi `MINIO_USE_SSL` bật, khi đó xác minh dựa vào system pool của Go.

**Hỏi sâu 1:** Gặp lỗi "x509: certificate signed by unknown authority" em debug thế nào?
**Trả lời:** Thứ nhất kiểm server có gửi đủ intermediate không (`openssl s_client -showcerts`); thiếu intermediate là nguyên nhân phổ biến nhất. Thứ hai, CA nội bộ chưa có trong pool của client thì phải nạp vào `RootCAs`. Thứ ba, đồng hồ lệch làm chứng chỉ "chưa tới hạn". Không bao giờ sửa bằng `InsecureSkipVerify: true`.

**Hỏi sâu 2:** Vì sao `NotBefore` khi ký chứng chỉ agent thường lùi vài phút?
**Trả lời:** Để chịu lệch đồng hồ giữa server ký và máy agent. Agent đồng hồ chậm vài phút mà `NotBefore` đúng bằng giờ ký thì chứng chỉ mới cấp bị coi là chưa hiệu lực.

**Bẫy:** Coi `InsecureSkipVerify` là cách sửa lỗi chứng chỉ, hoặc nghĩ Go tự kiểm OCSP.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

### M-26. Mạng/TLS · Cấu hình mTLS trong Go

**Ý chính cần nói:**
- Server: `ClientAuth: tls.RequireAndVerifyClientCert`, `ClientCAs` là CA của agent (không phải system pool), `MinVersion: tls.VersionTLS13`.
- Kiểm bổ sung (denylist, SAN, EKU) đặt trong `VerifyConnection` vì nó chạy cả khi resume; `VerifyPeerCertificate` thì không.
- Danh tính lấy từ `VerifiedChains[0][0]`, không tin trường agent_id trong payload.
- Xoay chứng chỉ không downtime bằng `GetCertificate` và `GetConfigForClient` đọc `atomic.Pointer`. Dự án chưa có mTLS.

**Trả lời mẫu:**
Em nói trước là dự án em chưa có TLS server hay mTLS; phần này em trả lời theo kiến thức và thiết kế em sẽ làm cho kênh agent. mTLS nghĩa là trong bắt tay server gửi `CertificateRequest`, client trả `Certificate` cộng `CertificateVerify` để chứng minh giữ private key, server xác minh chuỗi với tập CA nó tin. Cấu hình Go tối thiểu:

```go
cfg := &tls.Config{
    MinVersion: tls.VersionTLS13,
    ClientAuth: tls.RequireAndVerifyClientCert,
    ClientCAs:  agentCAPool, // chỉ CA cấp cho agent
    GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
        return serverCert.Load(), nil // atomic.Pointer, xoay nóng
    },
    VerifyConnection: verifyAgent, // denylist serial, EKU clientAuth, SAN URI
}
```

Năm mức `ClientAuth`: `NoClientCert` mặc định, `RequestClientCert`, `RequireAnyClientCert` (bắt gửi nhưng không cần hợp lệ, rất dễ dùng nhầm), `VerifyClientCertIfGiven`, và `RequireAndVerifyClientCert` là cái em cần.

Chỗ hay bị hỏi sâu: kiểm denylist đặt ở đâu. Doc nói `VerifyPeerCertificate` không chạy trên kết nối resumed, nên agent bị thu hồi vẫn vào được bằng session ticket. `VerifyConnection` chạy cho mọi kết nối kể cả resumed, nên em đặt kiểm ở đó. Danh tính lấy từ `cs.VerifiedChains[0][0]`, đọc SAN URI do server gán lúc ký CSR, không tin agent_id trong payload.

Xoay chứng chỉ server bằng `GetCertificate` đọc `atomic.Pointer`, đúng mẫu dự án đã dùng cho `routes.yaml` ([routes.go](../../internal/proxy/routes.go)). Xoay CA của agent bằng `GetConfigForClient` trả bản clone với `ClientCAs` mới, giai đoạn chuyển tiếp pool chứa cả CA cũ lẫn mới. Phía agent: `RootCAs` pin CA của server và `GetClientCertificate` đọc chứng chỉ mới sau khi gia hạn.

**Hỏi sâu 1:** Thu hồi một agent khi stream của nó đang mở thì sao?
**Trả lời:** `VerifyConnection` chỉ chặn bắt tay mới. Phải ghi trạng thái thu hồi vào DB, phát sự kiện tới mọi replica, mỗi replica tra registry agentID tới hàm cancel và đóng stream (`cancel(errRevoked)` với `WithCancelCause`). Thêm `MaxConnectionAge` làm lưới an toàn buộc bắt tay lại định kỳ, và chứng chỉ ngắn hạn giới hạn cửa sổ rủi ro.

**Hỏi sâu 2:** Em sẽ học và kiểm thử phần này nhanh thế nào?
**Trả lời:** Dựng một CA nội bộ bằng `crypto/x509`, ký chứng chỉ server và client, chạy server `tls.Listen` cộng client, viết test cho các ca: không có chứng chỉ, chứng chỉ CA khác, chứng chỉ hết hạn, serial trong denylist, kết nối resumed. Sau đó gắn vào gRPC bằng `credentials.NewTLS(cfg)`.

**Bẫy:** Dùng `RequireAnyClientCert` tưởng là đã xác minh, hoặc đặt `ClientCAs` là system pool, hoặc kiểm thu hồi trong `VerifyPeerCertificate`.
**Ôn thêm:** [04-concurrency-network-tls.md](04-concurrency-network-tls.md), [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

## Phần 5. PostgreSQL

### M-27. PostgreSQL · Đọc `EXPLAIN ANALYZE`

**Ý chính cần nói:**
- `EXPLAIN` chỉ ước lượng; `EXPLAIN ANALYZE` chạy thật (DML phải bọc `BEGIN ... ROLLBACK`).
- Mỗi node: `cost=startup..total rows width`; với ANALYZE có `actual time rows loops`, và rows, time là trung bình mỗi loop.
- So rows ước lượng với actual (lệch trên 10 lần là đầu mối), xem `Rows Removed by Filter`, `Sort Method`, `Heap Fetches`.
- `BUFFERS`: shared hit (trong cache) và read (từ OS/đĩa); PG18 tự bật cùng ANALYZE.

**Trả lời mẫu:**
Em đọc plan từ node trong cùng ra ngoài. Mỗi node có `cost=startup..total` theo đơn vị cost tuỳ ý, `rows` ước lượng và `width`. Với `ANALYZE`, mỗi node có thêm `actual time=...rows=...loops=...`; điều hay bị đọc sai là `rows` và `time` ở đây là trung bình mỗi loop, nên node bên trong một Nested Loop chạy 10 000 lần phải nhân với loops mới ra tổng. `ANALYZE` chạy câu thật, nên DELETE hay UPDATE phải bọc trong `BEGIN; ... ROLLBACK;`.

Quy trình 30 giây của em: một, so rows ước lượng với actual rows; lệch trên 10 lần thì statistics có vấn đề hoặc các cột tương quan mà planner coi là độc lập. Hai, tìm `Rows Removed by Filter` lớn: index tìm được vùng rộng nhưng điều kiện thật đang lọc ở bước sau. Ba, `Sort Method: external merge Disk` hay Hash `Batches` lớn hơn 1 là tràn `work_mem`. Bốn, `Heap Fetches` cao ở Index Only Scan là visibility map cũ, cần VACUUM. Năm, `BUFFERS` với `shared read` lớn là dữ liệu không nằm trong cache.

Dự án có số đo thật trong [khảo sát SP1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md) mục 5, trên 50 005 dòng `product_view`. Trang đầu sort recent: Index Scan trên `idx_pv_listing`, 21 dòng, 0,07 ms. Cùng plan nhưng cursor ở giữa bảng: `Filter` bỏ 29 599 dòng, 22,6 ms, vì điều kiện keyset của Prisma nằm ở Filter chứ không ở `Index Cond`. Sort popular trang 2: đọc cả 50 005 dòng, `external merge` 25 MB temp, 68,2 ms. Chỉ đọc plan là thấy ngay vấn đề nằm ở cách viết truy vấn chứ không ở thiếu index.

**Hỏi sâu 1:** Planner ước lượng 1 dòng nhưng thực tế 10 000, xử lý thế nào?
**Trả lời:** Trước hết `ANALYZE` lại bảng; nếu cột lệch phân phối thì tăng `SET STATISTICS` cho cột đó. Nếu hai cột tương quan (ví dụ thành phố và mã bưu chính) mà planner nhân selectivity như độc lập, tạo `CREATE STATISTICS` kiểu `dependencies` hoặc `mcv`. Ước lượng sai làm planner chọn Nested Loop cho 10 000 dòng thay vì Hash Join.

**Hỏi sâu 2:** Làm sao biết câu nào cần tối ưu trước?
**Trả lời:** `pg_stat_statements` sắp theo `total_exec_time` (tần suất nhân thời gian), không theo câu chậm nhất một lần. `auto_explain` ghi plan của câu vượt ngưỡng. Sau đó mới `EXPLAIN (ANALYZE, BUFFERS)` với tham số thật.

**Bẫy:** Đọc `actual time` của node trong vòng lặp mà quên nhân `loops`, hoặc chạy `EXPLAIN ANALYZE DELETE` trên dữ liệu thật.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-28. PostgreSQL · Thứ tự cột trong index nhiều cột, leftmost prefix, skip scan

**Ý chính cần nói:**
- B-tree nhiều cột hiệu quả nhất khi có điều kiện trên các cột đầu: cột so `=` trước, cột ORDER BY sau, cột range cuối, thêm tie-breaker duy nhất (`id`) cho keyset.
- Leftmost prefix: index `(a, b, c)` phục vụ `a`, `a,b`, `a,b,c`; điều kiện range ở cột giữa làm cột sau chỉ còn là filter.
- PG18 có B-tree skip scan khi cột đầu không có điều kiện, chỉ lợi khi cột đầu ít giá trị phân biệt. CI dự án chạy PG 16.15 nên chưa có.
- Dự án: `idx_pv_listing (status, deleted, created_at DESC, id DESC)` đúng mẫu; `cart_items_cart_id_idx` thừa vì bị `(cart_id, sku_id)` bao.

**Trả lời mẫu:**
B-tree nhiều cột sắp theo cột đầu, trong cùng giá trị cột đầu thì sắp theo cột thứ hai, và cứ thế. Nên thứ tự cột quyết định index phục vụ được truy vấn nào. Quy tắc thực dụng của em: cột so bằng có trong hầu hết truy vấn đặt trước; tiếp theo là cột ORDER BY đúng chiều để tránh sort và dừng sớm khi có LIMIT; cột điều kiện range đặt cuối; nếu dùng keyset thì thêm `id` làm tie-breaker.

Ví dụ của dự án trong [schema.sql](../../db/schema.sql): `idx_pv_listing ON catalog.product_view (status, deleted, created_at DESC, id DESC)`. Truy vấn listing lọc `status = 1 AND deleted = 0` bằng dấu bằng rồi `ORDER BY created_at DESC, id DESC LIMIT 21`, nên Postgres đi thẳng vào đoạn index đã sắp sẵn và đọc đúng 21 dòng, 0,07 ms như đo trong khảo sát.

Leftmost prefix nghĩa là index `(a, b, c)` dùng tốt cho điều kiện trên `a`, trên `a và b`, trên cả ba; truy vấn chỉ lọc `b` thì trước PG18 gần như không dùng được. Dự án có ví dụ index thừa theo quy tắc này: `trading.cart_items_cart_id_idx (cart_id)` bị `cart_items_cart_id_sku_id_idx (cart_id, sku_id)` bao trọn, nên có thể bỏ, giảm chi phí ghi.

PG18 thêm skip scan: dùng được index khi cột đầu không có điều kiện, bằng cách "nhảy" qua từng giá trị phân biệt của cột đầu. Nó chỉ lợi khi cột đầu có ít giá trị, như `status` hay một cột boolean; nếu cột đầu là `user_id` thì không cứu được. CI của dự án chạy PostgreSQL 16.15 nên em không dựa vào skip scan.

**Hỏi sâu 1:** Điều kiện range ở cột giữa thì sao?
**Trả lời:** Với `(a, b, c)` và `WHERE a = 1 AND b > 10 AND c = 5`, phần `a = 1 AND b > 10` giới hạn vùng quét, còn `c = 5` chỉ kiểm từng entry trong vùng đó, không thu hẹp được. Nên cột range đặt sau các cột bằng.

**Hỏi sâu 2:** Khi nào cần khai `DESC` trong index?
**Trả lời:** B-tree quét được hai chiều, nên một cột `DESC` hay `ASC` đều phục vụ cả hai chiều sort. Chỉ cần khai khi trộn chiều, ví dụ `ORDER BY a ASC, b DESC`. Cũng cần để ý NULL: `DESC` mặc định `NULLS FIRST`. Khảo sát của dự án xác nhận sort popular dùng `idx_pv_popular (status, deleted, avg_rating DESC, review_count DESC)` nên sản phẩm chưa có rating (NULL) đứng đầu.

**Bẫy:** Nói "PG18 có skip scan nên thứ tự cột không còn quan trọng".
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-29. PostgreSQL · Partial index và covering index

**Ý chính cần nói:**
- Partial index chỉ chứa dòng thoả `WHERE`; nhỏ, rẻ để ghi; planner phải chứng minh được điều kiện truy vấn suy ra predicate.
- Tham số bind trong generic plan có thể làm planner không dùng được partial index.
- Partial UNIQUE ép ràng buộc trên tập con, ví dụ "mỗi sản phẩm một ảnh chính".
- Covering: `INCLUDE` (PG11) thêm cột payload để Index Only Scan; cần visibility map mới. Dự án chưa dùng `INCLUDE`.

**Trả lời mẫu:**
Partial index chỉ index những dòng thoả một điều kiện. Dự án có nhiều ví dụ hay trong [schema.sql](../../db/schema.sql). `outbox_pending_idx ON platform.outbox_events (created_at) WHERE status = 'PENDING'`: bảng outbox có thể rất lớn nhưng index chỉ chứa sự kiện chưa gửi, nên relay tìm việc rất rẻ. `idx_pv_flash ... WHERE is_flash_sale = true` cho danh sách flash sale, đo 0,03 tới 0,05 ms. Cặp `idx_coupons_platform_kind ... WHERE shop_id IS NULL` và `idx_coupons_shop_kind ... WHERE shop_id IS NOT NULL` tách coupon sàn và coupon shop. Và `ux_product_images_main ON catalog.product_images (product_id) WHERE is_main = true` là partial UNIQUE: database bảo đảm mỗi sản phẩm tối đa một ảnh chính, dù hai request đồng thời cùng đặt ảnh chính.

Điều kiện để planner dùng partial index là nó chứng minh được điều kiện của truy vấn suy ra predicate của index, thường phải gần như nguyên văn. Khảo sát của dự án đo đúng bẫy này: với `plan_cache_mode = force_generic_plan`, `is_flash_sale = $3` không dùng được `idx_pv_flash` và rơi về `idx_pv_listing` cộng Filter, vì lúc lập generic plan planner không biết `$3` là true. Viết literal `is_flash_sale = true` thì dùng được ở cả hai chế độ. Vì tập giá trị đóng (true hoặc false), Go sinh literal thay vì bind; comment của `cauDanhSach` trong [store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) ghi rõ lý do là để `idx_pv_flash` dùng được cả dưới generic plan.

Covering index thêm cột không thuộc khoá bằng `INCLUDE`, để truy vấn lấy đủ cột từ index mà không đọc heap (Index Only Scan). Điều kiện là trang heap được đánh dấu all-visible trong visibility map; không thì vẫn có `Heap Fetches`. Dự án hiện không dùng `INCLUDE`; với listing nhiều cột em không thêm vì index sẽ phình và bảng này cập nhật nhiều.

**Hỏi sâu 1:** pgx của dự án chạy generic hay custom plan?
**Trả lời:** Dự án dùng `QueryExecModeCacheDescribe`, gửi câu qua unnamed statement, nên thường mỗi lần chạy được lập kế hoạch với giá trị thật, ít dính generic plan hơn kiểu named statement sống lâu. Nhưng khảo sát ghi rõ chưa kiểm trực tiếp qua pgx cộng PgBouncer, nên em vẫn viết literal cho điều kiện tập đóng để không phụ thuộc chế độ plan.

**Hỏi sâu 2:** Soft delete với UNIQUE thì dùng partial thế nào?
**Trả lời:** `CREATE UNIQUE INDEX ... (slug) WHERE deleted = 0` để bản ghi đã xoá mềm không chiếm giá trị, cho phép tạo lại. Dự án hiện để UNIQUE không partial như `products_slug_key`, nên bản ghi xoá mềm vẫn giữ slug; có thể là ý đồ nghiệp vụ, em sẽ hỏi lại trước khi đổi.

**Bẫy:** Tạo partial index rồi viết truy vấn với điều kiện dạng khác (ví dụ `NOT is_flash_sale` so với `is_flash_sale = false`) mà không kiểm plan.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-30. PostgreSQL · Phân trang offset và keyset, số đo thật của dự án

**Ý chính cần nói:**
- `OFFSET k` vẫn phải đọc và vứt k dòng; trang càng sâu càng chậm, và dữ liệu chèn thêm làm trùng hoặc sót dòng.
- Keyset: `WHERE (created_at, id) < ($1, $2) ORDER BY created_at DESC, id DESC LIMIT n`, so sánh row-value vào thẳng `Index Cond`.
- Dự án đo: keyset kiểu Prisma nằm ở Filter (22,6 ms giữa bảng so với 0,07 ms trang đầu); sort popular/price trang 2 kéo cả 50 005 dòng, HTTP 280 tới 370 ms.
- Go trả đúng kết quả của Nest nhưng cắt trang ngay trong SQL bằng CTE `row_number()`, không kéo 50 nghìn dòng về app.

**Trả lời mẫu:**
Với `LIMIT n OFFSET k`, Postgres vẫn phải tính ra k dòng đầu rồi vứt đi, nên trang 1000 chậm hơn trang 1 rất nhiều; thêm nữa nếu có dòng mới chèn giữa hai lần gọi, người dùng thấy trùng hoặc sót. Keyset dùng giá trị của dòng cuối trang trước làm mốc:

```sql
WHERE status = 1 AND deleted = 0
  AND (created_at, id) < ($1::timestamp, $2::uuid)
ORDER BY created_at DESC, id DESC
LIMIT 21;
```

So sánh row-value là so sánh từ điển chuẩn SQL, B-tree dùng được làm `Index Cond`, nên thời gian gần như không đổi theo độ sâu trang. Cần `id` làm tie-breaker vì `created_at` có thể trùng.

Dự án cho em số đo thật, trong [khảo sát SP1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md) mục 5 trên 50 005 dòng. Nest dùng cursor của Prisma. Với sort recent, Prisma xử lý trong DB nhưng điều kiện keyset đi qua 3 subselect theo id, rơi vào Filter: trang đầu 0,07 ms, cursor giữa bảng 22,6 ms vì Filter bỏ 29 599 dòng. Với popular và price, các cột sort nullable, Prisma phát điều kiện tập cha không LIMIT rồi tìm vị trí cursor trong bộ nhớ Node: trang 2 popular đọc 50 005 dòng, `external merge` 25 MB, 68,2 ms ở Postgres, còn HTTP mất 280 tới 370 ms so với khoảng 5 ms trang đầu. Phần lớn thời gian nằm ở chuyển và giải mã khoảng 50 nghìn dòng trong Node, không phải ở Postgres.

Vì nguyên tắc thay thế 1:1, Go phải trả đúng kết quả đó, nhưng không chép cách làm. [store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) có `cauCTE`: một câu `WITH o AS MATERIALIZED (SELECT id, row_number() OVER (ORDER BY ...) AS rn ...)` chỉ giữ id và số thứ tự, rồi lấy đúng các dòng có `rn` nằm sau vị trí của cursor, tối đa `take` dòng, JOIN lại để đọc 25 cột. Comment ghi số đo: 67 tới 72 ms và 0,1 MB cấp phát, thay vì 221 MB nếu port nguyên kiểu kéo hết về rồi cắt. Sửa tận gốc bằng keyset row-value là việc sau cutover.

**Hỏi sâu 1:** Keyset với cột sort nullable như `avg_rating` thì sao?
**Trả lời:** So sánh row-value với NULL cho ra NULL chứ không true, nên các dòng NULL biến mất khỏi kết quả. Cách xử lý: cột NOT NULL DEFAULT 0, hoặc expression index trên `COALESCE(avg_rating, 0)` và dùng đúng biểu thức đó trong ORDER BY và cursor, kèm `NULLS LAST` nhất quán giữa index và truy vấn.

**Hỏi sâu 2:** Keyset có nhảy tới trang 50 được không?
**Trả lời:** Không, chỉ đi tới hoặc lùi. Đó là đánh đổi UX; với feed, telemetry hay alert EDR thì gần như không ai cần nhảy trang. Nếu thật sự cần, dùng search engine hoặc hiển thị tổng ước lượng.

**Hỏi sâu 3:** Tăng `work_mem` có sửa được sort tràn đĩa không?
**Trả lời:** Giảm tràn đĩa, nhưng vẫn đọc 50 nghìn dòng, không sửa gốc. Và `work_mem` áp cho mỗi node sort hay hash của mỗi kết nối; 30 kết nối mỗi cái vài node có thể ngốn RAM rất nhanh.

**Bẫy:** Nói "dự án đang dùng keyset chuẩn". Đang port nguyên cursor của Prisma; 11 trên 13 endpoint cursor có lỗi `skip: 1` khi cột ORDER BY dẫn đầu không phải id, giữ nguyên để sửa sau.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-31. PostgreSQL · N+1 query và cách sửa

**Ý chính cần nói:**
- N+1: một truy vấn lấy danh sách rồi một truy vấn cho mỗi phần tử; số round-trip tăng theo N.
- Sửa: JOIN, gom lô bằng `= ANY($1::uuid[])`, pipelining (pgx Batch, `:batchexec` của sqlc), dataloader.
- `= ANY($1::uuid[])` tốt hơn `IN ($1..$n)` vì một câu SQL cho mọi n, không làm loãng plan cache và `pg_stat_statements`.
- Phát hiện: `pg_stat_statements` thấy một câu nhỏ có `calls` khổng lồ, hoặc tracing thấy hàng trăm span DB mỗi request.

**Trả lời mẫu:**
N+1 là khi code lấy một danh sách (1 truy vấn) rồi lặp qua từng phần tử để lấy dữ liệu liên quan (N truy vấn). Mỗi truy vấn có thể chỉ 1 ms, nhưng với 100 phần tử là 100 round-trip, cộng chi phí lấy kết nối; ORM với lazy loading là thủ phạm quen thuộc.

Có bốn cách sửa. JOIN khi quan hệ một-một hoặc nhiều-một. Gom lô bằng mảng: lấy hết id rồi `WHERE id = ANY($1::uuid[])` một lần, ghép kết quả trong Go bằng map. Pipelining: gửi nhiều câu trong một round-trip bằng pgx Batch, hoặc annotation `:batchexec` của sqlc. Và dataloader ở tầng API.

Dự án chọn `= ANY` có chủ đích. Spec tổng mục 7.8 ghi: dùng `= ANY($1::uuid[])` thay `{ in: [...] }` của Prisma để plan cache thôi thrash theo độ dài mảng. Lý do: `IN ($1, $2, ..., $n)` sinh câu SQL khác nhau cho mỗi n, nên cache prepared statement không tái dùng được và `pg_stat_statements` bị tách thành hàng chục dòng. `= ANY` là một câu cho mọi n. Ví dụ thật ở [category.sql](../../db/query/catalog/category.sql) dòng 45: `WHERE id = ANY(sqlc.arg(ids)::uuid[])`. Spec cũng định dùng `UPDATE ... WHERE id = ANY($1)` để outbox publisher đánh dấu đã gửi theo lô.

Phát hiện N+1: trong `pg_stat_statements`, một câu tra theo id có `calls` gấp hàng trăm lần số request; hoặc log thấy cùng một câu lặp liền nhau với id khác nhau.

**Hỏi sâu 1:** JOIN quan hệ một-nhiều có bẫy gì?
**Trả lời:** Bùng số dòng: 20 sản phẩm, mỗi cái 10 SKU, JOIN ra 200 dòng, cột của sản phẩm lặp lại 10 lần, và LIMIT áp lên dòng JOIN chứ không lên sản phẩm. Thường tốt hơn là hai truy vấn (trang sản phẩm, rồi SKU theo `= ANY`) hoặc gom bằng `json_agg` trong subquery.

**Hỏi sâu 2:** Mảng truyền vào `= ANY` có cần giới hạn không?
**Trả lời:** Có. Mảng hàng chục nghìn phần tử làm câu chậm và tốn bộ nhớ; chia lô vài trăm tới vài nghìn, và ở API thì giới hạn kích thước batch (OWASP API4, tiêu thụ tài nguyên không giới hạn).

**Bẫy:** Sửa N+1 bằng cách JOIN tất cả quan hệ một-nhiều trong một câu rồi LIMIT.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-32. PostgreSQL · MVCC, VACUUM và bloat

**Ý chính cần nói:**
- Mỗi tuple có `xmin` và `xmax`; UPDATE ghi phiên bản mới và đánh dấu bản cũ; đọc không chặn ghi.
- Dead tuple cần VACUUM: đánh dấu chỗ tái dùng, cập nhật visibility map; `VACUUM FULL` viết lại bảng dưới ACCESS EXCLUSIVE; PG19 có `REPACK (CONCURRENTLY)`.
- Autovacuum chạy khi dead tuple vượt 50 + 0,2 × số dòng; tx mở lâu, `idle in transaction`, replication slot bỏ quên chặn việc dọn.
- HOT update chỉ khi không đổi cột có index và trang còn chỗ; dự án: `product_view` có nhiều index trên cột hay đổi nên khó HOT.

**Trả lời mẫu:**
Postgres không có undo log; nó giữ nhiều phiên bản dòng ngay trong heap. Mỗi tuple có `xmin` là transaction tạo ra nó và `xmax` là transaction xoá hoặc khoá nó. UPDATE thực chất là ghi một phiên bản mới và đánh dấu bản cũ; snapshot của mỗi transaction quyết định nó nhìn thấy phiên bản nào. Nhờ vậy đọc không chặn ghi và ngược lại.

Cái giá là dead tuple: phiên bản cũ không còn transaction nào cần nhưng vẫn chiếm chỗ. VACUUM thường đánh dấu chỗ đó để tái dùng (không trả đĩa cho OS, trừ trang cuối), cập nhật visibility map và free space map. `VACUUM FULL` viết lại bảng và giữ ACCESS EXCLUSIVE suốt thời gian chạy, chặn cả SELECT; PG19 thêm `REPACK (CONCURRENTLY)` để lấy lại chỗ mà không chặn. Autovacuum kích hoạt khi dead tuple vượt `autovacuum_vacuum_threshold` (50) cộng `scale_factor` (0,2) nhân số dòng; bảng lớn thì 20% là quá trễ, nên chỉnh theo bảng.

Kẻ thù số một của vacuum là thứ giữ snapshot cũ: transaction mở lâu, phiên `idle in transaction`, replication slot không ai tiêu thụ. Chúng làm dead tuple không dọn được, bảng và index phình (bloat). Ngoài ra XID là 32-bit nên phải freeze định kỳ; `autovacuum_freeze_max_age` mặc định 200 triệu buộc vacuum chống wraparound.

Liên hệ dự án: `catalog.product_view` là read model cập nhật theo sự kiện (sold_count, rating, tồn kho) mà có nhiều index chứa đúng các cột hay đổi như `sold_count`, `avg_rating`, `review_count`, `min_price`. HOT update chỉ xảy ra khi không cột nào được index bị đổi và trang còn chỗ, nên hầu hết cập nhật ở đây không HOT, mỗi lần ghi thêm entry vào mọi index. `platform.outbox_events` là bảng kiểu hàng đợi, chèn rồi đổi trạng thái rồi xoá, churn cao nên cần autovacuum mạnh tay hơn mặc định.

**Hỏi sâu 1:** Đo HOT ratio và tăng HOT thế nào?
**Trả lời:** `SELECT relname, n_tup_upd, n_tup_hot_upd FROM pg_stat_user_tables`. Tăng bằng cách hạ `fillfactor` của bảng (ví dụ 90) để chừa chỗ trên trang, bỏ index thừa, hoặc tách cột đếm nóng sang bảng phụ.

**Hỏi sâu 2:** Phòng `idle in transaction` từ phía Go thế nào?
**Trả lời:** Mọi transaction phải có hạn và luôn `defer tx.Rollback(ctx)` (no-op sau Commit). Không gọi mạng ra ngoài trong lúc giữ tx. Phía server đặt `idle_in_transaction_session_timeout`. Dự án có `TxHan` trong [txhan.go](../../internal/platform/pg/txhan.go) bọc transaction với hạn chờ lấy kết nối và hạn của tx.

**Bẫy:** Nói "VACUUM trả dung lượng đĩa về OS" hoặc dùng `VACUUM FULL` trên production giờ cao điểm.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-33. PostgreSQL · Mức cô lập và lost update

**Ý chính cần nói:**
- Read Committed (mặc định): snapshot mỗi câu lệnh; UPDATE gặp dòng bị sửa sẽ chờ rồi đánh giá lại WHERE trên phiên bản mới.
- Repeatable Read: snapshot cả transaction, không có phantom trong PG, nhưng cập nhật đụng nhau báo 40001; Serializable (SSI) chặn cả write skew, phải retry.
- Lost update đến từ đọc rồi ghi ở app; sửa bằng UPDATE có điều kiện nguyên tử, `SELECT ... FOR UPDATE`, cột `version`, hoặc Serializable kèm retry.
- Dự án: vote review khoá dòng cha bằng `FOR UPDATE`; `ref_count = ref_count + 1 RETURNING`; UNIQUE `(user_id, coupon_id)` cho ví voucher.

**Trả lời mẫu:**
Postgres có ba mức thật. Read Committed, mặc định, cho mỗi câu lệnh một snapshot mới. Điểm quan trọng: khi UPDATE gặp dòng đang bị transaction khác sửa, nó chờ; khi bên kia commit, nó đánh giá lại điều kiện WHERE trên phiên bản mới. Nhờ vậy `UPDATE inventory SET available = available - $2 WHERE sku_id = $1 AND available >= $2 RETURNING available` an toàn dưới RC: hai request mua món cuối thì một bên được, bên kia nhận 0 dòng. Repeatable Read cho cả transaction một snapshot; PG mạnh hơn chuẩn nên không có phantom, nhưng nếu transaction cố sửa dòng đã bị bên khác thay đổi sau snapshot thì nhận lỗi 40001 và app phải retry. Serializable dùng SSI, phát hiện cả write skew, cũng phải retry.

Lost update xảy ra khi app đọc giá trị, tính trong code, rồi ghi lại: hai request cùng đọc 10, cùng ghi 9, mất một lần trừ. Bốn cách sửa: một câu UPDATE có điều kiện nguyên tử; `SELECT ... FOR UPDATE` để tuần tự hoá; optimistic locking bằng cột `version` (`WHERE id = $1 AND version = $2`, 0 dòng là xung đột); hoặc Serializable cộng retry.

Dự án dùng đủ kiểu. Vote review trong [review.sql](../../db/query/catalog/review.sql) dòng 116: `SELECT id FROM catalog.product_reviews WHERE id = ... FOR UPDATE` khoá dòng review cha, rồi bật hoặc tắt vote, đếm lại và `SET helpful_count = n`; khoá dòng cha làm phần đếm rồi ghi không bị lost update. Đếm tham chiếu file dùng `UPDATE ... SET ref_count = ref_count + 1 ... RETURNING` trong [storage.sql](../../db/query/platform/storage.sql). Ví voucher dựa vào UNIQUE `voucher_wallets (user_id, coupon_id)` để hai request nhận cùng voucher không tạo hai bản. Schema còn có cột `version` ở coupons, orders, payments. Spec tổng ghi Nest đã phải thoát khỏi Prisma 63 lần để viết các câu `UPDATE ... WHERE guard RETURNING` như vậy, và đó là một lý do chọn sqlc.

**Hỏi sâu 1:** Retry lỗi 40001 trong Go thế nào cho đúng?
**Trả lời:** Retry cả closure của transaction, đọc lại dữ liệu từ đầu, không chỉ chạy lại câu lỗi. Nhận diện bằng `errors.As(err, &pgErr)` với `*pgconn.PgError` và `pgErr.Code == "40001"` (deadlock là `40P01`), giới hạn số lần, có backoff.

**Hỏi sâu 2:** Một dòng nóng nhận 10 nghìn request mỗi giây thì sao?
**Trả lời:** Khoá dòng tuần tự hoá mọi request, throughput bị chặn bởi thời gian giữ khoá. Hướng xử lý: chia tồn kho thành nhiều bucket, đưa điểm nóng lên Redis bằng script Lua nguyên tử rồi đối soát về Postgres (Nest của dự án làm vậy với `flash_purchase.lua`), hoặc xếp hàng.

**Bẫy:** Nói "Repeatable Read của PG vẫn có phantom", hoặc chọn Serializable mà không viết vòng retry.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-34. PostgreSQL · Deadlock: nguyên nhân và phòng tránh

**Ý chính cần nói:**
- Deadlock khi hai transaction giữ khoá mà bên kia cần, thường do khoá các dòng theo thứ tự ngược nhau.
- PG phát hiện sau `deadlock_timeout` (mặc định 1s), huỷ một bên với lỗi 40P01.
- Phòng: khoá theo thứ tự nhất quán (sắp id trước khi `FOR UPDATE`), transaction ngắn, `lock_timeout`, `SKIP LOCKED` hoặc `NOWAIT` khi hợp.
- Dự án: bug của Nest là deadlock ở pool kết nối (lấy kết nối thứ hai trong lúc giữ tx dưới PgBouncer); Go sửa bằng quy tắc store nhận `pgx.Tx`.

**Trả lời mẫu:**
Deadlock trong DB là khi transaction A giữ khoá dòng 1 và chờ dòng 2, còn B giữ dòng 2 và chờ dòng 1. Ví dụ kinh điển: hai đơn hàng cùng chứa SKU X và Y, một đơn trừ X trước rồi Y, đơn kia trừ Y trước rồi X. Postgres phát hiện chu trình sau `deadlock_timeout` (mặc định 1 giây), huỷ một transaction với SQLSTATE 40P01, bên còn lại đi tiếp.

Phòng chủ yếu bằng thứ tự khoá nhất quán: trước khi `FOR UPDATE` nhiều dòng, sắp id tăng dần, mọi đường code đều khoá theo thứ tự đó. Kèm theo: transaction ngắn, không gọi mạng khi đang giữ khoá; đặt `lock_timeout` để lỗi nhanh thay vì treo; với hàng đợi thì `FOR UPDATE SKIP LOCKED` để worker không tranh dòng của nhau. Khoá ngầm cũng tính: kiểm FK lấy `FOR KEY SHARE` trên dòng cha.

Dự án có một ca deadlock thú vị không nằm ở bảng mà ở pool kết nối. Spec tổng mục 7.5 ghi: `AuditService.log` của Nest lấy một kết nối thứ hai trong lúc request đang giữ transaction trên kết nối thứ nhất. Dưới PgBouncer transaction mode với pool hữu hạn, khi tải cao mọi kết nối đều đang giữ tx và cùng chờ kết nối thứ hai, nên cả pool đứng. Phía Go đặt kỷ luật: method của store nhận `pgx.Tx` chứ không nhận pool, một transaction đúng một kết nối. Spec còn định hướng gom audit rồi ghi sau commit; code hiện tại chưa làm phần này, [audit.go](../../internal/platform/audit/audit.go) vẫn ghi fire-and-forget bằng goroutine riêng có timeout, em nói rõ đây là việc còn lại. Một ví dụ nữa về thứ tự: thao tác cây category khoá bằng `pg_advisory_xact_lock(hashtext(...))` ([lock.go](../../internal/platform/pg/lock.go)) để mọi thao tác trên cây đi tuần tự qua một khoá chung.

**Hỏi sâu 1:** Phân biệt chờ khoá lâu với deadlock thế nào?
**Trả lời:** Chờ khoá thì `pg_stat_activity` thấy `wait_event_type = 'Lock'` và `pg_locks` có `granted = false`, kéo dài theo bên giữ khoá; deadlock thì không tự hết, PG phát hiện và huỷ sau 1 giây, log ghi "deadlock detected" kèm hai câu. Chờ lâu thường do một transaction dài hoặc `idle in transaction`.

**Hỏi sâu 2:** Gặp 40P01 thì làm gì?
**Trả lời:** Retry cả transaction như với 40001, có giới hạn và backoff, và log để tìm hai đường code khoá ngược thứ tự rồi sửa tận gốc. Retry chỉ là giảm đau.

**Bẫy:** Nghĩ deadlock chỉ xảy ra với `SELECT FOR UPDATE` tường minh, quên khoá ngầm của UPDATE và FK, hoặc quên loại deadlock ở pool kết nối.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-35. PostgreSQL · Bẫy của PgBouncer transaction mode

**Ý chính cần nói:**
- Transaction mode trả kết nối server về pool sau mỗi transaction, nên mọi trạng thái cấp phiên đều mất: `SET`, `LISTEN`, advisory lock cấp session, `PREPARE` SQL, cursor `WITH HOLD`.
- Prepared statement cấp protocol chỉ chạy khi PgBouncer từ 1.21 bật `max_prepared_statements`; pgx mặc định dùng named prepared statement.
- Dự án: `QueryExecModeCacheDescribe` ([pool.go](../../internal/platform/pg/pool.go)), advisory lock chỉ dùng bản xact, selftest kiểm TimeZone, `MaxConns` 30 khớp Nest.
- Tổng kết nối thật do `default_pool_size` của PgBouncer quyết định; hai backend cùng sống phải tính cả hai.

**Trả lời mẫu:**
PgBouncer transaction mode gán một kết nối server cho client chỉ trong thời gian một transaction, xong thì trả về pool cho client khác. Vì vậy mọi thứ gắn với phiên đều không đáng tin: `SET` hay `RESET`, `LISTEN`, advisory lock cấp session, `PREPARE` bằng SQL, cursor `WITH HOLD`, temp table giữ qua commit. `NOTIFY`, cursor thường, temp table `ON COMMIT DROP` thì vẫn dùng được.

Với pgx, mặc định là `QueryExecModeCacheStatement`, tức named prepared statement cấp protocol sống lâu trên kết nối. Qua bouncer, câu được prepare trên kết nối server này rồi lần sau chạy trên kết nối khác thì lỗi, trừ khi PgBouncer từ 1.21 trở lên và bật `max_prepared_statements`. Dự án không biết chắc phiên bản PgBouncer (compose nằm ở repo Nest), nên [pool.go](../../internal/platform/pg/pool.go) đặt `DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe`: pgx cache mô tả kiểu tham số và kết quả phía client, gửi câu qua unnamed statement, an toàn với mọi phiên bản bouncer. Tài liệu pgx còn cảnh báo không dùng `DescribeExec` với transaction pooling vì bước describe và execute có thể sang hai kết nối khác nhau.

Các hệ quả khác dự án xử lý: advisory lock chỉ dùng `pg_try_advisory_xact_lock` và `pg_advisory_xact_lock`, tự nhả khi commit, bắt buộc gọi trong tx ([lock.go](../../internal/platform/pg/lock.go)). TimeZone không `SET` cấp phiên được, nên [selftest.go](../../internal/platform/pg/selftest.go) kiểm `current_setting('TimeZone')` là UTC và từ chối boot nếu khác. `MaxConns` mặc định 30 để khớp `pg.Pool max 30` của Nest; pgxpool mặc định chỉ max(4, NumCPU).

**Hỏi sâu 1:** Cần đặt biến phiên cho Row Level Security qua PgBouncer thì sao?
**Trả lời:** Dùng `SET LOCAL` hoặc `set_config('app.tenant_id', $1, true)` ngay trong transaction; nó chỉ sống tới hết tx nên đúng với transaction mode. `SET` thường sẽ rò sang client khác dùng chung kết nối server.

**Hỏi sâu 2:** Advisory lock của Go và Nest sao loại trừ được nhau?
**Trả lời:** Cả hai phải ra cùng một số khoá. Nếu Go tự băm chuỗi bằng hàm của Go thì ra số khác Nest, hai bên không loại trừ nhau và cron chạy đôi. [lock.go](../../internal/platform/pg/lock.go) giữ `hashtext($1)` ở phía server với đúng chuỗi literal của Nest, nên hai backend cùng khoá một key.

**Bẫy:** Dùng `pg_advisory_lock` cấp session qua PgBouncer transaction mode (khoá rơi vào kết nối server khác, không bao giờ nhả đúng chỗ), hoặc nghĩ `MaxConns` của app là giới hạn kết nối thật tới Postgres.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

### M-36. PostgreSQL · `timestamp` và `timestamptz`

**Ý chính cần nói:**
- `timestamp` (without time zone) là "mặt đồng hồ" không có múi giờ; `timestamptz` là một thời điểm, lưu nội bộ UTC, hiển thị theo `TimeZone` của phiên.
- Gán `now()` (kiểu timestamptz) vào cột `timestamp` sẽ đổi theo `TimeZone` của phiên.
- Dự án: 84 cột `timestamp(3) without time zone`, 0 cột timestamptz (mặc định của Prisma); Go chặn rủi ro bằng selftest UTC, cấm `time.Now`, yêu cầu TZ container Go trùng Nest.
- Đổi sang timestamptz là migration viết lại bảng, phải làm expand và contract.

**Trả lời mẫu:**
`timestamp without time zone` chỉ lưu ngày giờ như trên mặt đồng hồ, database không biết đó là giờ UTC hay giờ Hà Nội. `timestamptz` thì là một thời điểm tuyệt đối: lưu nội bộ UTC, khi đọc ra thì đổi theo `TimeZone` của phiên. Wiki "Don't Do This" của Postgres khuyên dùng `timestamptz` cho thời điểm.

Dự án kế thừa schema Prisma: 84 cột `timestamp(3) without time zone` và không cột nào timestamptz, vì Prisma map `DateTime` thành `timestamp(3)` mặc định. Rủi ro thật nằm ở chỗ chuyển đổi ngầm. Ví dụ `search.search_log.created_at timestamp(6) DEFAULT now()`: `now()` trả timestamptz, gán vào cột `timestamp` thì Postgres đổi theo `TimeZone` của phiên, nên cùng một thời điểm có thể ghi ra hai giá trị khác nhau tuỳ cấu hình kết nối. So sánh `cột timestamp >= NOW() - INTERVAL '7 days'` cũng lệch đúng bằng offset nếu phiên không phải UTC.

Go chặn rủi ro bằng nhiều lớp. [selftest.go](../../internal/platform/pg/selftest.go) từ chối boot nếu `TimeZone` của phiên khác UTC, hoặc nếu giá trị `timestamp` đọc về Go không ở `time.UTC`. `scripts/lint-no-time-now.sh` cấm `time.Now`, code dùng `clock.NowUTC` và cắt tới mili giây cho khớp `timestamp(3)`. Còn có một lớp ít ai ngờ: một số hành vi của Nest phụ thuộc múi giờ của process Node, ví dụ `new Date("2026-12-01T00:00")` không có offset được đọc theo giờ địa phương (module voucher có `Loc *time.Location` riêng, [voucher/module.go](../../internal/marketing/voucher/module.go)), và thư mục upload đặt theo ngày giờ địa phương. Vì vậy runbook yêu cầu container Go cùng `TZ` với Nest trước khi cắt các lát đụng tiền và upload.

**Hỏi sâu 1:** Chuyển 84 cột sang timestamptz thế nào?
**Trả lời:** `ALTER COLUMN ... TYPE timestamptz USING col AT TIME ZONE 'UTC'` viết lại cả bảng dưới khoá nặng, nên phải làm expand và contract: thêm cột mới, ghi cả hai, backfill theo lô, chuyển đọc, bỏ cột cũ. Prisma sở hữu DDL nên phải đổi cả schema Prisma, và vì Nest với Go dùng chung DB, mọi bước phải tương thích cả hai backend.

**Hỏi sâu 2:** Lọc theo tháng với `BETWEEN` có vấn đề gì?
**Trả lời:** `BETWEEN '2026-12-01' AND '2026-12-31'` bỏ sót mọi thời điểm sau 00:00 ngày 31. Dùng `>= '2026-12-01' AND < '2027-01-01'`. Cũng tránh `timestamp(0)` vì làm tròn có thể ra thời điểm tương lai nửa giây.

**Bẫy:** Nói "lưu UTC trong `timestamp` là đủ an toàn". Chỉ an toàn khi mọi phiên và mọi process đều chắc chắn ở UTC, và dự án phải dựng cả lớp kiểm để bảo đảm điều đó.
**Ôn thêm:** [05-postgresql.md](05-postgresql.md)

---

## Phần 6. Message queue và search

### M-37. MQ/Search · At-least-once và idempotent consumer

**Ý chính cần nói:**
- At-most-once: ack trước, có thể mất. At-least-once: ack sau khi xử lý, có thể trùng. Exactly-once đầu cuối với hệ ngoài thực tế là "effectively-once" = at-least-once + consumer idempotent.
- Crash giữa commit DB và ack là chắc chắn xảy ra; message sẽ được giao lại.
- Idempotent consumer: trong cùng transaction nghiệp vụ, `INSERT INTO processed_events (event_id, consumer) ... ON CONFLICT DO NOTHING`; 0 dòng là đã xử lý.
- Dự án: bảng `platform.processed_events` PK `(event_id, consumer)` có trong schema; consumer vẫn ở Nest, Go chưa có consumer.

**Trả lời mẫu:**
Em chọn ngữ nghĩa giao nhận theo chỗ đặt ack. Ack trước khi xử lý là at-most-once: consumer chết giữa chừng thì mất message. Ack sau khi xử lý xong là at-least-once: không mất, nhưng nếu consumer commit DB xong mà chết trước khi kịp ack, broker giao lại và message bị xử lý hai lần. Trường hợp đó không hiếm, deploy hay mất mạng là gặp. Nên thực tế em chọn at-least-once và làm consumer idempotent, đạt "effectively-once".

Cách làm trên Postgres: trong cùng một transaction với thay đổi nghiệp vụ, chèn `(event_id, consumer)` vào bảng dedup với `ON CONFLICT DO NOTHING`. Nếu chèn được một dòng thì đây là lần đầu: làm nghiệp vụ, commit, rồi ack. Nếu 0 dòng thì đã xử lý rồi: ack và bỏ qua. Vì dedup và nghiệp vụ cùng commit hoặc cùng rollback, không có trạng thái nửa vời.

Dự án có sẵn bảng này: `platform.processed_events (event_id, consumer, processed_at)` với khoá chính `(event_id, consumer)` trong [schema.sql](../../db/schema.sql). Khoá kép cho phép nhiều consumer khác nhau cùng xử lý một event, mỗi consumer dedup riêng. Em nói thật là consumer hiện vẫn ở Nest (ví dụ consumer cập nhật `product_view`), phía Go chưa viết consumer, đó là việc của SP4. Bảng này càng quan trọng trong giai đoạn strangler: spec tổng mục 6.5 liệt kê nguy cơ consumer chạy đôi khi Nest và Go cùng sống, dedup theo `processed_events` là thứ giữ cho xử lý hai lần không làm sai dữ liệu.

Tầng HTTP cũng có cùng tư tưởng: Idempotency-Key của dự án dedup request của client, còn `processed_events` dedup message của broker.

**Hỏi sâu 1:** Bảng `processed_events` phình mãi thì sao?
**Trả lời:** Dọn theo TTL dài hơn cửa sổ giao lại tối đa của broker, hoặc partition theo thời gian rồi drop partition cũ. Không dọn thì bảng và index lớn dần, chèn chậm.

**Hỏi sâu 2:** Consumer gửi email (side effect ngoài DB) thì dedup thế nào?
**Trả lời:** Dedup bằng DB không bao được email đã gửi rồi mới crash. Cách giảm thiểu: dùng idempotency key của nhà cung cấp email nếu có, hoặc ghi "đã gửi" vào DB trước rồi gửi qua outbox để chấp nhận hướng sai an toàn hơn; với email thì nhận hai lần thường chấp nhận được hơn mất.

**Bẫy:** Nói "RabbitMQ hay Kafka bảo đảm exactly-once nên không cần dedup".
**Ôn thêm:** [06-mq-search.md](06-mq-search.md)

---

### M-38. MQ/Search · Transactional outbox

**Ý chính cần nói:**
- Dual-write (ghi DB rồi publish MQ trong cùng request) luôn có cửa sổ lệch: commit được mà publish lỗi, hoặc ngược lại.
- Outbox: ghi sự kiện vào bảng outbox trong cùng transaction nghiệp vụ; relay riêng đọc và publish sau.
- Relay polling với `FOR UPDATE SKIP LOCKED` chạy được nhiều instance; không giữ khoá trong lúc publish qua mạng.
- Dự án: [outbox.go](../../internal/platform/outbox/outbox.go) `Ghi(ctx, tx, ...)` trong tx của product write; publisher vẫn ở Nest và đang giữ tới 100 row lock xuyên 100 lần publish.

**Trả lời mẫu:**
Vấn đề gốc là dual-write: trong một request, ghi DB rồi publish lên RabbitMQ. Nếu commit xong mà publish lỗi, hệ thống khác không bao giờ biết; nếu publish trước rồi rollback, hệ thống khác biết một chuyện không xảy ra. Không có transaction chung giữa Postgres và broker.

Transactional outbox giải bằng cách chỉ ghi vào một chỗ: sự kiện được chèn vào bảng outbox trong cùng transaction với dữ liệu nghiệp vụ, cùng commit hoặc cùng rollback. Một relay riêng đọc outbox và publish, đánh dấu đã gửi. Hệ quả là message có thể được publish hơn một lần, nên consumer phải idempotent.

Dự án làm nửa đầu ở Go. [outbox.go](../../internal/platform/outbox/outbox.go) có `Ghi(ctx, tx platformdb.DBTX, e SuKien, luc time.Time)`, một INSERT trên tx đang mở; lát 3e (product write) gọi nó trong tx của chính nghiệp vụ. `EventType` là routing key như `product.created`, `MaxRetries` mặc định 5, `trace_context` luôn null vì Go chưa có OpenTelemetry (ID-040). Bảng có partial index `outbox_pending_idx ... WHERE status = 'PENDING'` để relay tìm việc rẻ. Comment ghi rõ publisher và cleanup vẫn ở Nest.

Publisher của Nest dùng `FOR UPDATE SKIP LOCKED` nên chạy nhiều instance không trùng, nhưng nó giữ tới 100 row lock xuyên suốt 100 lần publish qua mạng: transaction dài, giữ kết nối, cản vacuum. Thiết kế em sẽ làm ở SP4 theo spec: claim một lô ngắn bằng `SKIP LOCKED` rồi commit, publish ngoài transaction với publisher confirms, rồi `UPDATE ... SET status = 'PUBLISHED' WHERE id = ANY($1)` theo lô; lỗi thì tăng `retry_count`, đặt `next_retry_at` có backoff, quá `max_retries` thì `FAILED`. Enum của dự án chỉ có `PENDING`, `PUBLISHED`, `FAILED`, nên muốn có trạng thái "đang xử lý" kiểu lease thì phải đổi schema (mà DDL do Prisma giữ), hoặc dùng `next_retry_at` làm hạn lease.

**Hỏi sâu 1:** Publish thành công nhưng bước đánh dấu PUBLISHED lỗi thì sao?
**Trả lời:** Lần chạy sau publish lại, consumer nhận trùng. Đó là lý do outbox luôn đi cùng consumer idempotent; không có cách nào loại hẳn trường hợp này trừ khi broker tham gia transaction.

**Hỏi sâu 2:** Polling hay CDC?
**Trả lời:** Polling đơn giản, chỉ cần SQL, đổi lại có độ trễ theo chu kỳ và tải truy vấn. CDC (Debezium đọc WAL qua logical decoding) độ trễ thấp, không truy vấn bảng, nhưng thêm Kafka Connect và replication slot; slot treo làm phình WAL. Với quy mô hiện tại em chọn polling.

**Hỏi sâu 3:** Nhiều relay song song có giữ thứ tự sự kiện không?
**Trả lời:** Không giữ thứ tự toàn cục. Nếu cần thứ tự theo aggregate thì khoá theo `aggregate_id` (advisory lock với `hashtext(aggregate_id)`), hoặc để broker giữ thứ tự theo key (partition key của Kafka).

**Bẫy:** Nói dự án Go "đã có outbox publisher". Go mới có phần ghi trong transaction.
**Ôn thêm:** [06-mq-search.md](06-mq-search.md), [05-postgresql.md](05-postgresql.md)

---

### M-39. MQ/Search · RabbitMQ: publisher confirms, prefetch, DLX

**Ý chính cần nói:**
- Không mất message cần đủ: queue durable (quorum queue nếu cần HA), message persistent, publisher confirms, `mandatory` + return cho message không route được, manual ack, consumer idempotent.
- Confirm phát khi broker đã ghi đĩa (quorum queue: đã nhân bản tới quorum); confirm bất đồng bộ, có thể về không theo thứ tự.
- Prefetch giới hạn số message chưa ack mỗi channel; 0 là không giới hạn; khoảng 100 tới 300 thường tối ưu.
- DLX cho message bị reject hay hết TTL; quorum queue từ 4.0 có delivery-limit mặc định 20. Dự án Go mới có kết nối health tự nối lại.

**Trả lời mẫu:**
Em nhìn độ tin cậy của RabbitMQ theo hai đầu. Đầu vào: exchange và queue durable, message `DeliveryMode` persistent, và publisher confirms. Không có confirm thì broker sập trước khi ghi đĩa, producer không hề biết. Với message persistent vào queue durable, confirm nghĩa là đã ghi đĩa; với quorum queue thì là đã nhân bản tới quorum. Confirm về bất đồng bộ, có thể không theo thứ tự, và có thể trễ vài trăm ms dưới tải, nên xử lý theo lô hoặc bất đồng bộ. Thêm cờ `mandatory` và lắng nghe return để biết message không route được vào queue nào.

Đầu ra: manual ack sau khi xử lý xong. Auto-ack được tài liệu coi là không an toàn. Delivery tag có phạm vi theo channel. Prefetch giới hạn số message chưa ack trên mỗi channel: 0 là không giới hạn, consumer có thể phình bộ nhớ; tài liệu nói khoảng 100 tới 300 thường cho thông lượng tốt nhất, 1 an toàn nhất nhưng chậm. Prefetch chính là backpressure phía consumer.

Poison message, tức message làm consumer lỗi mãi: nack với `requeue=true` lặp vô hạn đốt CPU. Nên dùng dead letter exchange (`x-dead-letter-exchange`), và từ RabbitMQ 4.0 quorum queue có delivery-limit mặc định 20, quá thì dead-letter. Lưu ý dead-lettering mặc định là at-most-once. Classic mirrored queue đã bị xoá ở 4.0, HA dùng quorum queue.

Dự án: em nói thật là phía Go chỉ có [mq.go](../../internal/platform/mq/mq.go), một kết nối AMQP để `/health/ready` báo trạng thái, goroutine `supervise()` nghe `NotifyClose` và dial lại mỗi 2 giây. Chưa có publisher, consumer hay khai báo topology; đó là SP4. Client amqp091-go không tự nối lại, nên mẫu supervisor này là nền để làm tiếp.

**Hỏi sâu 1:** Retry có độ trễ trong RabbitMQ làm thế nào?
**Trả lời:** Mẫu TTL cộng DLX: nack message sang một "retry queue" có `x-message-ttl`, hết TTL thì dead-letter quay về queue chính; hoặc plugin delayed message exchange. Nest của dự án đang dùng BullMQ trên Redis cho các việc có delay (hết hạn giữ chỗ 15 phút, email thử lại 5 lần), tương đương về ý tưởng.

**Hỏi sâu 2:** Sau khi nối lại kết nối thì phải làm gì?
**Trả lời:** Channel cũ đã chết, nên phải mở channel mới, khai báo lại exchange, queue, binding, đặt lại `Qos` và tạo lại consumer, bật lại confirm mode; message chưa confirm phải publish lại, tức là có thể trùng. Reconnect nên dùng exponential backoff có jitter thay vì 2 giây cố định như mq.go hiện tại, để tránh mọi instance cùng nối lại một lúc khi broker khởi động.

**Bẫy:** Nói "em dùng mirrored queue cho HA" (đã bị xoá ở 4.0), hoặc đặt prefetch 0.
**Ôn thêm:** [06-mq-search.md](06-mq-search.md)

---

### M-40. MQ/Search · Chọn RabbitMQ hay Kafka

**Ý chính cần nói:**
- RabbitMQ: broker đẩy, theo dõi từng message, xoá sau ack; định tuyến linh hoạt; sẵn DLX, TTL, delivery-limit; hợp work queue và lệnh.
- Kafka: log phân tán, consumer kéo và tự quản offset; replay; nhiều consumer group đọc chung một bản; thứ tự trong partition theo key.
- Telemetry EDR (một luồng lớn cho detection, lưu trữ, forward SIEM, replay khi đổi rule) hợp Kafka; lệnh tới agent, job nền hợp RabbitMQ.
- Kafka 4.0 bỏ hẳn ZooKeeper (KRaft); share groups production-ready từ 4.2. Dự án dùng RabbitMQ (ở Nest), chưa dùng Kafka.

**Trả lời mẫu:**
Em nói thẳng trước: dự án dùng RabbitMQ, phần publisher và consumer đang ở Nest, Go mới ghi outbox và giữ kết nối health; em chưa vận hành Kafka production. Nhưng em hiểu khác biệt bản chất đủ để chọn.

RabbitMQ là smart broker: producer publish vào exchange, exchange định tuyến theo binding (direct, topic, fanout, headers) vào queue, broker đẩy cho consumer và theo dõi từng message tới khi ack thì xoá. Mạnh ở định tuyến, work queue, độ trễ thấp, ack từng message, có sẵn DLX, TTL, delivery-limit. Message đã ack là mất, không replay; muốn nhiều hệ cùng đọc thì mỗi hệ một queue, dữ liệu bị nhân bản.

Kafka là commit log: topic chia partition, mỗi partition là log chỉ ghi nối có offset; consumer kéo và tự commit offset, nên nhiều consumer group độc lập đọc chung một bản dữ liệu và có thể tua lại. Thứ tự chỉ bảo đảm trong một partition; chọn key thì cùng key vào cùng partition. Số partition là trần song song của một consumer group. Từ 4.0 Kafka chạy hoàn toàn bằng KRaft, không còn ZooKeeper; 4.2 tuyên bố share groups (kiểu queue) production-ready.

Với EDR: luồng telemetry cần ít nhất ba hệ tiêu thụ (detection, ghi Elasticsearch hay ClickHouse, forward SIEM), cần replay khi phát hành rule mới hoặc sửa bug chuẩn hoá, cần giữ vài ngày làm vùng đệm khi kho lưu chậm. Đó là ca của Kafka, key là `agent_id` để giữ thứ tự sự kiện của từng máy cho correlation. Lệnh xuống agent, job có delay, retry thì RabbitMQ (hoặc gRPC stream trực tiếp) tự nhiên hơn. Kiến trúc lai là hợp lý.

Cái em mang sang được từ dự án là các mẫu không phụ thuộc broker: outbox trong transaction, consumer idempotent với `processed_events`, at-least-once, backpressure. Sang Kafka thì đổi ack thành commit offset, DLX thành retry topic và DLQ topic, và phải theo dõi consumer lag.

**Hỏi sâu 1:** Kafka có exactly-once không?
**Trả lời:** Có trong phạm vi Kafka tới Kafka: idempotent producer (bật mặc định từ 3.0) loại bản ghi trùng do retry, transactions ghi nhiều partition cộng commit offset nguyên tử, consumer đọc `read_committed`. Ghi ra Postgres hay Elasticsearch thì vẫn cần sink idempotent, ví dụ upsert theo event_id.

**Hỏi sâu 2:** Consumer xử lý chậm hơn `max.poll.interval.ms` thì sao?
**Trả lời:** Bị coi là chết, bị đá khỏi group, rebalance, partition giao cho consumer khác, và lô đang xử lý dở bị xử lý lại. Sửa bằng lô nhỏ hơn, xử lý song song có kiểm soát, hoặc tăng ngưỡng; và consumer vẫn phải idempotent.

**Hỏi sâu 3:** Em sẽ học Kafka nhanh thế nào?
**Trả lời:** Dựng Kafka 4.x KRaft bằng Docker, viết producer và consumer bằng franz-go, thử tắt một broker với `acks=all` và `min.insync.replicas=2` để thấy không mất dữ liệu đã ack, đo lag khi consumer chậm.

**Bẫy:** Vẽ ZooKeeper trong kiến trúc Kafka năm 2026, hoặc nói dự án đã dùng Kafka.
**Ôn thêm:** [06-mq-search.md](06-mq-search.md)

---

### M-41. MQ/Search · Elasticsearch: `text` và `keyword`, phân trang `search_after`

**Ý chính cần nói:**
- `text` được analyze (tokenizer, filter như lowercase, asciifolding) cho tìm full-text; `keyword` không analyze, dùng cho lọc chính xác, sort, aggregation (doc_values).
- Thường dùng multi-field: `name` (text), `name.folded` (bỏ dấu), `name.raw` (keyword); mapping không đổi tại chỗ được, phải reindex qua alias.
- `from` + `size` không vượt 10 000 hit (`index.max_result_window`); phân trang sâu dùng `search_after` + PIT; scroll không còn được khuyên cho việc này.
- Dự án: đọc ES qua alias `products`, cache Redis, fallback Postgres FTS; NB-010: `limit` không có trần làm ES lỗi.

**Trả lời mẫu:**
Elasticsearch tìm kiếm bằng inverted index: từ term tới danh sách document. Kiểu `text` đi qua analyzer (char filter, tokenizer, token filter như lowercase, asciifolding, stemmer) để tách thành term, phục vụ full-text và chấm điểm BM25. Kiểu `keyword` giữ nguyên chuỗi, phục vụ lọc chính xác, sort và aggregation nhờ doc_values. Aggregation trên trường `text` sẽ lỗi fielddata, nên trường nào vừa cần tìm vừa cần lọc thì dùng multi-field: `name` là text, `name.folded` bỏ dấu tiếng Việt bằng `asciifolding` hoặc ICU, `name.raw` là keyword. Mapping động dễ gây bùng số field (giới hạn mặc định 1000), nên với dữ liệu agent tuỳ ý em đặt mapping tường minh.

Mapping của một field đã có không đổi tại chỗ được, phải tạo index mới, `_reindex`, rồi đổi alias nguyên tử. Dự án đọc ES qua alias `products` nên làm được kiểu reindex không downtime.

Phân trang: mặc định `from` cộng `size` không vượt 10 000 hit. Phân trang sâu dùng `search_after` với giá trị sort của hit cuối, kèm Point in Time để có snapshot ổn định; PIT tự thêm tiebreaker `_shard_doc`. Tài liệu hiện không còn khuyên scroll cho phân trang sâu.

Liên hệ dự án: truy vấn ES dựng ở [es_search.go](../../internal/search/es_search.go), được gọi qua breaker trong [service.go](../../internal/search/service.go), có cache Redis, và khi ES lỗi thì rơi về Postgres FTS trên cột `search_vector` sinh từ `immutable_unaccent` với config `simple`, phù hợp tiếng Việt bỏ dấu. NB-010 trong [nest-bugs.md](../nest-bugs.md) là đúng bài học về giới hạn: `limit`, `minPrice`, `maxPrice` không có trần, nên client gửi `limit=10001` làm ES trả 400, kết quả rơi về FTS. Golden `search-tk-probe-seed-limit-10001` của dự án chụp lại đúng ca này. Port nguyên, sửa sau cutover.

**Hỏi sâu 1:** Vì sao ghi document xong tìm ngay không thấy?
**Trả lời:** Elasticsearch là near-real-time: document vào buffer và translog, chỉ tìm được sau refresh (mặc định khoảng 1 giây với index được tìm gần đây). Đặt `refresh=wait_for` cho mọi request làm sập thông lượng; khi nạp lô lớn thì tăng `refresh_interval`.

**Hỏi sâu 2:** Elasticsearch có phải nguồn sự thật không?
**Trả lời:** Không. Postgres là nguồn sự thật; ES là bản chiếu để tìm kiếm, có thể dựng lại. Đó là lý do dự án fallback được về Postgres FTS khi ES chết.

**Bẫy:** Dùng `from` sâu hoặc scroll cho API phân trang người dùng; aggregation trên field `text`.
**Ôn thêm:** [06-mq-search.md](06-mq-search.md)

---

### M-42. MQ/Search · Circuit breaker và fallback

**Ý chính cần nói:**
- Ba trạng thái: CLOSED (cho qua, đếm lỗi), OPEN (từ chối nhanh), HALF_OPEN (cho một lượt thử).
- Dự án tự port máy trạng thái của opossum 8.5.0 ([breaker.go](../../internal/platform/breaker/breaker.go)): cửa sổ lăn theo bucket, số đếm không reset khi đổi trạng thái; vì vậy không dùng sony/gobreaker.
- Lời gọi ES có hạn 1500 ms (ctx bị huỷ thật, ID-017); lỗi hoặc breaker mở thì fallback Postgres FTS, gắn `degraded: true`, không cache.
- NB-010: input xấu làm ES lỗi 4xx được tính là failure, 5 request trong 10 giây mở breaker 30 giây cho mọi người, tức là một kiểu DoS.

**Trả lời mẫu:**
Circuit breaker bảo vệ hệ thống khỏi một dependency đang hỏng: thay vì mọi request chờ timeout, breaker đếm lỗi trong một cửa sổ thời gian, vượt ngưỡng thì chuyển OPEN và từ chối ngay; sau một khoảng thì sang HALF_OPEN cho đúng một lượt thử, thành công thì CLOSED, lỗi thì OPEN lại.

Dự án có một breaker tự viết ở [breaker.go](../../internal/platform/breaker/breaker.go), port máy trạng thái của opossum 8.5.0 mà Nest dùng. Comment liệt kê luật R1 tới R9: cửa sổ lăn chia thành bucket, số đếm không reset khi mở hay đóng, HALF_OPEN cho đúng một lượt thử. Lý do không dùng sony/gobreaker hay hystrix-go là hai thư viện đó reset số đếm khi đổi trạng thái hoặc đếm theo generation, nên không tái tạo được hành vi của Nest. Test của breaker chạy trong `testing/synctest` với đồng hồ giả.

Trong [service.go](../../internal/search/service.go), `breaker.Do` bọc toàn bộ lời gọi ES với hạn 1500 ms. Khác Nest, khi hết hạn ctx của lời gọi ES bị huỷ thật (ID-017) nên client ES không gửi thêm lượt thử nào. Lỗi bất kỳ hoặc breaker mở thì log `search.fallback_triggered` với lý do (open, timeout...) xác định bằng `errors.Is`, rồi chạy Postgres FTS, kết quả gắn `degraded: true` và backend `postgres-fts`, không được cache để khi ES hồi phục người dùng có lại kết quả chuẩn.

Bài học thật là NB-010: Nest không giới hạn `limit` và giá, cursor là JSON tuỳ ý, nên một client ẩn danh gửi input xấu làm ES trả 4xx, mỗi lần tính một failure; 5 request trong 10 giây mở breaker 30 giây cho mọi người dùng, đẩy tất cả sang FTS chậm hơn. Cách sửa: validate có trần, và cấu hình breaker bỏ qua lỗi 4xx do input (chỉ tính lỗi của dependency).

**Hỏi sâu 1:** Fallback có thể làm hỏng thêm thứ gì không?
**Trả lời:** Có: khi ES chết, toàn bộ tải tìm kiếm dồn về Postgres, mà FTS với `ts_rank` phải tính hạng cho mọi dòng khớp trước khi LIMIT. Cần giới hạn đồng thời hoặc rate limit riêng cho nhánh fallback để không kéo sập luôn Postgres, vốn là nguồn sự thật.

**Hỏi sâu 2:** Ở pipeline ingest của EDR có nên fallback như vậy không?
**Trả lời:** Không. Read path của người dùng cần trả lời ngay nên fallback là hợp lý. Ingest path cần không mất dữ liệu: khi kho lưu chậm thì để log bền (Kafka) giữ lag và báo trạng thái degraded, không đổ telemetry sang Postgres.

**Bẫy:** Tính mọi lỗi (kể cả 4xx do input) là failure của dependency, hoặc cache kết quả fallback.
**Ôn thêm:** [06-mq-search.md](06-mq-search.md), [04-concurrency-network-tls.md](04-concurrency-network-tls.md)

---

## Phần 7. API, xác thực, phân quyền và OWASP

### M-43. API/Auth · Các bẫy của JWT

**Ý chính cần nói:**
- JWT chỉ được ký, payload base64url ai cũng đọc được; không nhét dữ liệu nhạy cảm.
- `alg: none` và alg confusion (RS256 sang HS256, dùng public key làm HMAC secret): phải pin thuật toán, mỗi khoá một thuật toán (RFC 8725).
- Token type confusion: refresh token sống lâu bị dùng làm access token; phải kiểm loại token.
- Dự án: keyfunc chỉ nhận họ HMAC, bắt buộc `tokenType == "access"`, bắt buộc `sub` và `sid`; chưa kiểm `aud`, `iss` vì dùng chung secret HS256 với Nest.

**Trả lời mẫu:**
JWT gồm header, payload, signature, mã hoá base64url, không phải mã hoá bí mật, nên ai cầm token cũng đọc được claim. Các lỗi em biết theo RFC 8725 và OWASP: chấp nhận `alg: none`; alg confusion, khi server ký RS256 nhưng parser tin header `alg`, kẻ tấn công đổi sang HS256 và ký bằng chính public key làm HMAC secret; không kiểm `exp`, `aud`, `iss`; secret HMAC yếu; và nhầm loại token.

Dự án xử lý ở [jwt.go](../../internal/platform/authn/jwt.go), hàm `parseAccessToken`. Keyfunc kiểm `t.Method.(*jwt.SigningMethodHMAC)`, không phải họ HMAC thì từ chối. Comment giải thích vì sao phải ở keyfunc: `jwt.ParseWithClaims` gọi keyfunc với token chưa verify chữ ký, đó là chỗ duy nhất chặn được trước khi tin bất kỳ byte nào. Sau khi verify, code bắt buộc `c.TokenType == "access"`; bỏ kiểm này thì refresh token, vốn sống lâu hơn nhiều (cookie 7 ngày), dùng được như access token. `sub` và `sid` bắt buộc; `exp` và `nbf` phải là số JSON, vì golang-jwt v5 nhận cả chuỗi số hay null còn thư viện của Nest thì không. Đồng hồ được tiêm qua `jwt.WithTimeFunc(now)` để test và để hai backend so `exp` nhất quán.

Điểm em tự nhận còn thiếu: không kiểm `aud` và `iss`. Lý do là port 1:1, Go và Nest dùng chung `JWT_SECRET` HS256 trong giai đoạn strangler. Trong kiến trúc nhiều service như EDR, em sẽ chuyển sang ký bất đối xứng (EdDSA hoặc ES256) công bố qua JWKS, để service chỉ cần public key, và kiểm `aud`, `iss` đầy đủ.

Thu hồi: JWT sống tới `exp` nên logout tức thì cần state. Dự án có allowlist `session:{sid}` và blocklist `blocklist:sid:{sid}` trong Redis, khoá theo `sid` chứ không theo chuỗi token, đúng khuyến nghị OWASP.

**Hỏi sâu 1:** Kiểm type assertion trong keyfunc rồi thì có cần `jwt.WithValidMethods` không?
**Trả lời:** Hai cách cùng mục đích pin thuật toán. `WithValidMethods([]string{"HS256"})` chặt hơn vì chỉ nhận đúng một thuật toán, còn kiểm họ HMAC nhận cả HS384, HS512. Với một khoá, pin đúng một thuật toán là tốt nhất; dự án kiểm họ HMAC để khớp hành vi của Nest.

**Hỏi sâu 2:** Vì sao denylist theo `jti` hoặc `sid` mà không theo hash của token?
**Trả lời:** JWT có tính "malleable": có thể tạo biến thể khác chuỗi mà vẫn qua verify, nên denylist theo chuỗi hay hash của chuỗi bị lách. Khoá theo định danh bên trong (`jti`, `sid`) thì mọi biến thể đều bị chặn.

**Bẫy:** Nói "JWT stateless nên không cần Redis" trong khi vẫn muốn logout tức thì; hoặc nói JWT được mã hoá.
**Ôn thêm:** [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

### M-44. API/Auth · Xoay vòng refresh token và phát hiện dùng lại

**Ý chính cần nói:**
- Mỗi lần refresh cấp refresh token mới và vô hiệu token cũ (rotation); token cũ bị dùng lại là dấu hiệu bị trộm thì thu hồi cả phiên.
- Lưu hash của refresh token, so constant-time; xoá và đọc nguyên tử bằng `GETDEL`.
- Cookie `httpOnly`, `sameSite=lax`, path hẹp `/api/v1/auth/refresh`, 7 ngày.
- RFC 9700: refresh token của public client phải xoay vòng hoặc ràng buộc với người gửi (mTLS, DPoP).

**Trả lời mẫu:**
Access token ngắn hạn, refresh token dài hạn hơn, nên refresh token là mục tiêu có giá trị. Rotation nghĩa là mỗi lần dùng refresh token để lấy access token mới, server cấp luôn một refresh token mới và vô hiệu cái cũ. Nếu cái cũ bị dùng lại, chỉ có hai khả năng: client lỗi, hoặc ai đó đã trộm nó. Server coi là bị trộm và thu hồi cả phiên.

Dự án làm theo đúng mẫu, port từ Nest. Refresh token là JWT ký bằng `JWT_REFRESH_SECRET` riêng. Redis lưu `refresh_token:{sid}` là sha256 hex của token, không lưu token thô. Luồng `LamMoi` ở [service.go](../../internal/iam/auth/service.go): đọc và kiểm refresh JWT, kiểm phiên `session:{sid}` còn sống, rồi `LayVaXoaRefresh` trong [phien.go](../../internal/platform/authn/phien.go) gọi `GETDEL refresh_token:{sid}`, đọc và xoá trong một lệnh nguyên tử. Không có giá trị, hoặc hash không khớp (so bằng phép so thời gian hằng), thì thu hồi phiên với lý do `refresh_token_reuse_detected`, ghi audit, trả 401. Khớp thì phát cặp token mới cho cùng `sid`, role luôn đọc lại từ DB.

Cookie `refreshToken` là `httpOnly` (JavaScript không đọc được), `sameSite=lax`, path chỉ `/api/v1/auth/refresh` để trình duyệt không gửi nó cho mọi request, sống 7 ngày, `secure` theo môi trường. Đặc biệt trong giai đoạn strangler, dự án có ma trận kiểm xuyên backend X1 tới X8: đăng nhập ở Nest, dùng ở Go, refresh ở Go, dùng lại ở Nest, vì hai bên chia sẻ cùng key Redis.

**Hỏi sâu 1:** Hai tab cùng refresh một lúc thì sao?
**Trả lời:** Theo logic `GETDEL` một lần này, request đến sau thấy key đã mất và bị coi là dùng lại, phiên bị thu hồi, người dùng bị đăng xuất. Đó là đánh đổi của rotation nghiêm ngặt; một số hệ thống cho một cửa sổ ân hạn vài giây với token vừa xoay. Dự án giữ nguyên hành vi của Nest; phía frontend nên gom các lời refresh đồng thời thành một.

**Hỏi sâu 2:** Vì sao lưu hash chứ không lưu token?
**Trả lời:** Ai đọc được Redis (dump, backup, lỗi cấu hình) cũng không dùng được hash để giả token. Token có entropy cao nên sha256 là đủ, không cần hàm chậm như mật khẩu.

**Bẫy:** Xoá rồi đọc bằng hai lệnh rời (GET rồi DEL), tạo cửa sổ để hai request cùng dùng một refresh token.
**Ôn thêm:** [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

### M-45. API/Auth · CSRF khi xác thực bằng cookie

**Ý chính cần nói:**
- CSRF xảy ra vì trình duyệt tự gửi cookie theo request cross-site; request có header `Authorization` do JS tự gắn thì không bị kiểu tấn công này.
- Phòng: synchronizer token, signed double-submit, kiểm `Origin`/`Sec-Fetch-Site`; `SameSite` chỉ là lớp phòng thủ thêm.
- Dự án: double-submit không trạng thái, cookie `XSRF-TOKEN` (`httpOnly=false`, `sameSite=strict`) so với header `X-XSRF-TOKEN` bằng `subtle.ConstantTimeCompare`, bỏ qua GET/HEAD/OPTIONS.
- Go 1.25 có `net/http.CrossOriginProtection` dựa trên Fetch metadata.

**Trả lời mẫu:**
CSRF tồn tại vì trình duyệt tự đính cookie vào request gửi tới domain của cookie, kể cả khi request được khởi tạo từ một trang khác. Nếu server xác thực chỉ dựa vào cookie, trang độc hại có thể khiến trình duyệt của nạn nhân gửi POST hợp lệ. Request mang access token trong header `Authorization` thì không bị, vì trang khác không đọc được token để gắn vào header. Ở dự án, refresh token nằm trong cookie, nên các route dựa vào cookie là đích của CSRF.

Dự án dùng double-submit cookie, port từ guard CSRF của Nest, ở [csrf.go](../../internal/platform/authn/csrf.go). Khi đăng nhập hay refresh, server phát cookie `XSRF-TOKEN` là 32 byte ngẫu nhiên từ `crypto/rand`, `httpOnly=false` để frontend đọc được, `SameSite=Strict`. Với mọi method không phải GET, HEAD, OPTIONS, middleware đọc cookie và header `X-XSRF-TOKEN`, so bằng `subtle.ConstantTimeCompare`, lệch thì 403. Trang của kẻ tấn công không đọc được cookie của domain khác nên không gắn được header khớp. Middleware đứng sau xác thực JWT và rate limit trong chuỗi guard toàn cục, thứ tự chốt ở ADR-001.

Em biết điểm yếu của kiểu này và comment trong code cũng ghi: đây là double-submit không trạng thái, không gắn với phiên hay user, cặp tự sinh khớp nhau vẫn qua. OWASP coi double-submit không ký là yếu hơn, vì kẻ tấn công kiểm soát một subdomain có thể ghi cookie cho domain cha. Bản mạnh hơn là signed double-submit (token là HMAC gắn với session id) hoặc kiểm thêm `Origin` và `Sec-Fetch-Site`; Go 1.25 có sẵn `net/http.CrossOriginProtection` làm việc này.

**Hỏi sâu 1:** `SameSite` có thay được CSRF token không?
**Trả lời:** Không hoàn toàn: `SameSite` coi các subdomain cùng site là cùng site, `Lax` vẫn gửi cookie khi điều hướng GET cấp cao nhất, và trình duyệt cũ không tôn trọng đủ. Nó là lớp phòng thủ thêm. GET có tác dụng phụ là lỗi thiết kế cần sửa riêng.

**Hỏi sâu 2:** XSS thì CSRF token còn tác dụng không?
**Trả lời:** Không. Script chạy trên chính origin đọc được cookie `XSRF-TOKEN` và gắn header. Vì vậy chống XSS (escape output, CSP chặt như middleware [security.go](../../internal/platform/middleware/security.go) của dự án) là điều kiện tiên quyết; NB-012 về highlight HTML không escape là rủi ro XSS dự án đã ghi lại.

**Bẫy:** Nói API dùng Bearer token trong header cũng cần CSRF token, hoặc so token bằng `==` thông thường.
**Ôn thêm:** [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

### M-46. API/Auth · RBAC, kiểm tra quyền sở hữu và IDOR

**Ý chính cần nói:**
- RBAC trả lời "role này có được gọi chức năng này không" (chống BFLA, OWASP API5); kiểm sở hữu trả lời "user này có được đụng đối tượng này không" (chống BOLA/IDOR, API1).
- Kiểm ở server trên mọi request, mặc định từ chối, lỗi khi kiểm thì fail closed.
- Dự án: 62 permission, `perms:<role>` trong Redis, guard `Perm`, guard `Ownership` (ADMIN qua; không phải chủ thì 403; lỗi kiểm thì 500), `RecentAuth` 15 phút cho route ghi product.
- NB-047: USER có `payment:read` nên đọc được `/admin/payments`; port nguyên có chủ đích, sửa đầu tiên sau cutover.

**Trả lời mẫu:**
Em tách hai câu hỏi. Câu một, function level: role của user có được gọi chức năng này không. Thiếu kiểm này là BFLA (OWASP API5), ví dụ user thường gọi được API admin. Câu hai, object level: user có được đụng đúng đối tượng có id này không. Thiếu kiểm này là BOLA hay IDOR (API1), ví dụ `GET /orders/123` trả đơn của người khác. Cả hai thuộc A01 Broken Access Control của OWASP Top 10:2025.

Dự án có cả hai lớp. [authz.go](../../internal/platform/authz/authz.go) định nghĩa 62 permission như `product:read`; mỗi role ánh xạ tới một set `perms:<role>` trong Redis, dùng chung với Nest. Guard `Perm` ở [perm.go](../../internal/platform/guard/perm.go) kiểm permission của route. Guard `Ownership` ở [chusohuu.go](../../internal/platform/guard/chusohuu.go) đặt sau `Perm`: không có user thì 403; role ADMIN thì qua không đọc DB; thiếu param `id` thì 403; gọi `LaChu` đọc chủ sở hữu từ DB, lỗi thì 500 (fail closed, không cho qua khi không kiểm được), không phải chủ thì 403. Lúc dựng route, thiếu dependency kiểm chủ thì panic ngay khi boot, để lỗi lộ ra sớm thay vì thành lỗ hổng im lặng. Thêm `RecentAuth` ở [ganday.go](../../internal/platform/guard/ganday.go): route ghi product đòi phiên đã xác thực trong 15 phút gần nhất, kiểu step-up.

Lỗ hổng thật: NB-047 trong [nest-bugs.md](../nest-bugs.md), role USER có `payment:read` nên người mua gọi được `GET /admin/payments` và xem giao dịch thanh toán của người khác. Đây là lỗi dữ liệu RBAC, tức BFLA. Dự án port nguyên có chủ đích và ghi ưu tiên sửa đầu tiên.

**Hỏi sâu 1:** Lỗ bảo mật rõ ràng như vậy sao không sửa ngay?
**Trả lời:** Vì `perms:<role>` là dữ liệu dùng chung cho cả hai backend: sửa một phía là hai backend trả khác nhau cho cùng một request, phá điều kiện so cặp của strangler, và route `/admin/payments` thuộc SP4 chưa port. Nguyên tắc là không đổi hai thứ cùng lúc. Trong lúc chờ có thể chặn tạm ở proxy hoặc ingress. Em sẽ nói rõ đây là quyết định có chấp nhận rủi ro tạm thời, có ghi lại và có thứ tự ưu tiên.

**Hỏi sâu 2:** Kiểm sở hữu bằng một truy vấn riêng hay ngay trong câu truy vấn?
**Trả lời:** Đặt ngay trong câu (`WHERE id = $1 AND owner_id = $2`, 0 dòng thì 404) gọn và không có khe giữa kiểm và dùng. Guard riêng như dự án thì tái dùng được cho nhiều route và trả 403 rõ ràng, đổi lại thêm một truy vấn. Trả 404 thay 403 cho tài nguyên của người khác cũng hợp lệ để không lộ sự tồn tại.

**Bẫy:** Chỉ kiểm role mà quên kiểm đối tượng, hoặc cho qua khi kho quyền (Redis) lỗi.
**Ôn thêm:** [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

### M-47. API/Auth · Idempotency key cho REST

**Ý chính cần nói:**
- POST không idempotent theo RFC 9110; client retry (mạng chập) có thể tạo hai bản ghi. Header `Idempotency-Key` kiểu Stripe giải quyết.
- Dự án: claim trong transaction bằng `INSERT ... ON CONFLICT DO NOTHING`; cùng key khác payload thì 422; đã xong thì phát lại response; đang xử lý và khoá dưới 30s thì 409; khoá cũ thì chiếm lại.
- Phạm vi key là (user, endpoint, key); hash sha256 của thân đã chuẩn hoá; TTL 24 giờ; lỗi thì xoá để client retry được.
- Idempotency HTTP khác consumer idempotent ở tầng MQ.

**Trả lời mẫu:**
Theo RFC 9110, GET, PUT, DELETE là idempotent, POST thì không. Khi client gửi POST tạo đơn hay tạo review mà mạng đứt trước khi nhận response, nó không biết server đã làm hay chưa; retry có thể tạo bản thứ hai. Mẫu Stripe là client sinh một `Idempotency-Key` (thường là UUID) cho mỗi thao tác logic, server nhớ kết quả của key đó và trả lại cùng kết quả cho mọi lần lặp.

Dự án có [idempotency.go](../../internal/platform/idempotency/idempotency.go), port từ Nest, dùng cho review write ở lát 3g. Vòng đời ba bước. Claim trong một transaction: `INSERT ... ON CONFLICT DO NOTHING` với khoá là (user_id, endpoint, key). Chèn được thì đây là lần đầu, chạy handler. Đã tồn tại thì đọc dòng cũ: hash của request khác thì 422, vì cùng key mà khác nội dung là lỗi của client; trạng thái `COMPLETED` thì phát lại status và body đã lưu; đang `IN_PROGRESS` và khoá chưa quá 30 giây thì 409; khoá đã cũ hơn 30 giây thì coi như lần trước chết giữa chừng, chiếm lại và log cảnh báo "Stale lock takeover". Xong: lưu `COMPLETED`, status, body. Lỗi (kể cả lỗi validation, vì interceptor chạy trước pipe như Nest): xoá dòng để client retry được. TTL 24 giờ. Hash là sha256 của thân JSON đã chuẩn hoá, để thứ tự key khác nhau không làm hash khác.

Phạm vi theo user rất quan trọng: user A không thể dùng key của user B để đọc response đã lưu của B.

**Hỏi sâu 1:** Lần đầu chạy quá 30 giây thì sao?
**Trả lời:** Lần retry sau 30 giây sẽ chiếm lại khoá và chạy lần hai trong khi lần một có thể vẫn đang chạy. Nên idempotency key không thay được bất biến ở DB: thao tác quan trọng vẫn cần ràng buộc UNIQUE nghiệp vụ (ví dụ `orders_idempotency_key_key`, `uniq_review_vote` trong schema) làm lưới cuối, và handler nên có hạn ngắn hơn cửa sổ khoá.

**Hỏi sâu 2:** Có nên lưu cả response lỗi không?
**Trả lời:** Tuỳ loại lỗi. Lỗi 4xx do nội dung thì lưu lại cũng được vì retry cùng nội dung vẫn lỗi; lỗi 5xx hay lỗi tạm thời thì không nên lưu, để retry có cơ hội thành công. Dự án theo Nest: lỗi thì xoá dòng.

**Bẫy:** Nhầm idempotency key ở HTTP với dedup message ở consumer, hoặc dùng key toàn cục không gắn user.
**Ôn thêm:** [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

### M-48. API/Auth · OWASP Top 10:2025 thay đổi gì

**Ý chính cần nói:**
- Danh sách 2025: A01 Broken Access Control (gộp SSRF), A02 Security Misconfiguration (lên từ hạng 5), A03 Software Supply Chain Failures (mới, mở rộng từ "Vulnerable and Outdated Components"), A04 Cryptographic Failures, A05 Injection, A06 Insecure Design, A07 Authentication Failures, A08 Software or Data Integrity Failures, A09 Security Logging & Alerting Failures, A10 Mishandling of Exceptional Conditions (mới).
- A03 với Go: `go.sum` + checksum database, `govulncheck`, pin GitHub Actions theo SHA, SBOM, ký image.
- A10: nuốt lỗi, fail-open, panic làm sập process, transaction dở dang.
- Dự án có ví dụ A10 thật: rate limit fail-open khi Redis lỗi, NB-042 `INCR` và `EXPIRE` rời nhau làm khoá vĩnh viễn.

**Trả lời mẫu:**
So với bản 2021, em nhớ năm thay đổi. SSRF không còn hạng riêng mà gộp vào A01 Broken Access Control. Security Misconfiguration lên hạng 2. A03 Software Supply Chain Failures là hạng mục mới, mở rộng từ "Vulnerable and Outdated Components" sang cả build system và phân phối. A10 Mishandling of Exceptional Conditions là hạng mục mới về xử lý lỗi sai và fail open. Logging đổi tên thành Security Logging & Alerting Failures, nhấn mạnh có log mà không ai được cảnh báo. Cryptographic Failures, Injection, Insecure Design tụt hạng.

A03 với Go: `go.sum` cộng checksum database `sum.golang.org` bảo đảm module không bị thay đổi; `govulncheck` dùng cơ sở dữ liệu lỗ hổng của Go và phân tích lời gọi, chỉ báo lỗ hổng mà code thật sự gọi tới; pin GitHub Actions theo commit SHA; SBOM và ký image. Dự án có `go.sum` và CI, nhưng em nói thật là chưa có `govulncheck` trong CI, đó là bước em sẽ thêm. Với EDR, A03 và A08 nặng hơn hẳn: server phân phối bản cập nhật xuống hàng chục nghìn máy chạy quyền SYSTEM hay root, nên gói cập nhật phải ký (ví dụ Ed25519, khoá trong HSM), agent kiểm trước khi áp dụng, triển khai theo vòng và rollback được.

A10 em có ví dụ thật trong dự án. Rate limit sliding window ở [ratelimit.go](../../internal/platform/ratelimit/ratelimit.go) fail-open: Redis lỗi thì coi như đếm 0 và cho qua, port nguyên Nest. NB-042: đếm lần đăng nhập sai bằng `INCR` rồi `EXPIRE` là hai lệnh rời, `EXPIRE` lỗi thì key không bao giờ hết hạn và tài khoản bị khoá vĩnh viễn; cách sửa là một script Lua làm cả hai. Ngược lại, guard `Ownership` fail closed (lỗi kiểm thì 500), middleware recover bắt panic, goroutine nền tự recover, transaction luôn `defer Rollback`.

**Hỏi sâu 1:** Fail-open hay fail-closed chọn thế nào?
**Trả lời:** Theo hậu quả của việc cho qua nhầm so với chặn nhầm. Kiểm quyền, xác thực, lệnh điều khiển agent: fail closed, chặn nhầm còn hơn lộ dữ liệu. Rate limit cho API đọc công khai, cache: có thể fail-open để giữ dịch vụ, kèm cảnh báo. Quyết định phải được ghi lại và có alert, không để mặc định thư viện quyết thay.

**Hỏi sâu 2:** Phòng SSRF trong Go thế nào cho đúng?
**Trả lời:** Allowlist scheme và host, và kiểm IP ở thời điểm dial chứ không phải lúc resolve trước, để chống DNS rebinding: `net.Dialer.Control` nhận địa chỉ đã resolve, chặn loopback, private, link-local (có `169.254.169.254` của metadata cloud). Tắt hoặc kiểm lại redirect, đặt timeout và giới hạn kích thước.

**Bẫy:** Liệt kê danh sách 2021 (còn SSRF riêng, còn "Vulnerable and Outdated Components"), hoặc nói dự án đã chạy `govulncheck`.
**Ôn thêm:** [07-api-auth-owasp.md](07-api-auth-owasp.md)

---

## Phần 8. Linux, Docker và Git

### M-49. Linux/Docker · Signal, PID 1 và graceful shutdown trong Kubernetes

**Ý chính cần nói:**
- SIGTERM xin tắt, bắt được; SIGKILL không bắt được. Container bị kill vì vượt memory limit thường thoát mã 137 (128 + 9).
- PID 1 trong namespace không có hành vi mặc định cho signal; `ENTRYPOINT` dạng shell bọc qua `/bin/sh -c` không chuyển tiếp SIGTERM; dùng dạng exec hoặc `--init` (tini).
- Kubernetes: gỡ pod khỏi endpoints song song với preStop, rồi SIGTERM, hết `terminationGracePeriodSeconds` (mặc định 30s, tính cả preStop) thì SIGKILL.
- Dự án: `signal.NotifyContext` cho SIGTERM, SIGINT; shutdown 3 pha khớp grace 45s; repo Go chưa có Dockerfile hay manifest.

**Trả lời mẫu:**
SIGTERM là lời đề nghị tắt, chương trình bắt được để dọn dẹp; SIGKILL thì kernel giết ngay, không bắt được. Trong container có hai bẫy. Một, process là PID 1 của PID namespace không có hành vi mặc định cho signal: không cài handler thì SIGTERM không làm gì, chờ hết grace period là bị SIGKILL. Hai, `ENTRYPOINT /app` dạng shell thực chất chạy `/bin/sh -c /app`, shell là PID 1 và không chuyển SIGTERM cho app. Phải dùng dạng exec `ENTRYPOINT ["/app"]` để binary là PID 1 và tự xử lý signal, hoặc `docker run --init` để tini làm PID 1 chuyển signal và dọn zombie.

Trong Kubernetes, khi xoá pod: pod bị gỡ khỏi endpoints bất đồng bộ, đồng thời chạy preStop, sau đó gửi SIGTERM; hết `terminationGracePeriodSeconds` (mặc định 30 giây, tính từ lúc bắt đầu xoá, gồm cả preStop) thì SIGKILL. Readiness probe fail thì gỡ khỏi Service, liveness fail thì restart container.

Dự án: [cmd/api/main.go](../../cmd/api/main.go) dòng 138 dùng `signal.NotifyContext(ctx, SIGTERM, SIGINT)`; nhận signal thì chạy shutdown 3 pha. Ngân sách khớp grace 45 giây: 15 giây preStop cộng 2, 20, 5 giây ba pha cộng 3 giây đệm; pha 1 đổi readiness sang 503 trước khi drain. Em nói thật là repo Go chưa có Dockerfile hay manifest, compose dev nằm ở repo Nest. Khi đóng gói em sẽ làm multi-stage, `CGO_ENABLED=0`, image distroless nonroot, `ENTRYPOINT` dạng exec. Distroless không có lệnh `sleep`, nên preStop dùng action `sleep` có sẵn của Kubernetes thay vì exec. Go 1.25 tự đặt `GOMAXPROCS` theo CPU limit; `GOMEMLIMIT` thì phải tự đặt khoảng 90% memory limit.

**Hỏi sâu 1:** Liveness probe có nên kiểm database không?
**Trả lời:** Không. DB hay ES chết mà liveness fail thì Kubernetes restart toàn bộ pod, vô ích và gây dây chuyền. Liveness chỉ trả lời "process còn sống không"; readiness mới phản ánh "có nhận traffic được không". Dự án có ca thật: ngày 16/11 readiness trả 503 vì container Elasticsearch dừng, đúng là việc của readiness.

**Hỏi sâu 2:** Muốn xem stack mọi goroutine của process đang treo mà không có pprof?
**Trả lời:** Gửi SIGQUIT: Go runtime mặc định in stack của mọi goroutine rồi thoát. Hữu ích để chẩn đoán deadlock trên môi trường không mở pprof, đổi lại process chết, nên dùng khi đằng nào cũng phải restart.

**Bẫy:** `ENTRYPOINT` dạng shell, hoặc đặt tổng thời gian shutdown của app lớn hơn grace period.
**Ôn thêm:** [08-linux-docker-git.md](08-linux-docker-git.md)

---

### M-50. Linux/Git · Debug service chậm trên Linux và tìm commit gây lỗi

**Ý chính cần nói:**
- Đi từ triệu chứng tới tài nguyên: latency p99, số goroutine, CPU (có bị throttle không), bộ nhớ, socket, DB.
- Công cụ: `top`, `vmstat 1`, `ss -tanp` (CLOSE_WAIT, Recv-Q), `lsof -p`, `strace -f -p`, `pg_stat_activity` và `pg_stat_statements`, pprof (dự án chưa có, sẽ mở trên listener nội bộ).
- Nếu là hồi quy sau deploy: `git bisect` với `git bisect run` chạy script đo; `git reflog` cứu commit "mất" sau reset hay rebase.
- Dự án có `/metrics` với `go_goroutines`, có log JSON kèm correlation id.

**Trả lời mẫu:**
Em làm theo thứ tự từ ngoài vào trong. Đầu tiên xác nhận triệu chứng bằng số: p99 tăng từ lúc nào, mọi route hay một route, có trùng lúc deploy không. Dự án có Prometheus ở `/metrics` với `go_goroutines` và metric của process, log JSON có correlation id nên lần được một request chậm qua các tầng.

Sau đó tới tài nguyên trên máy. `top` và `vmstat 1` xem CPU, run queue, swap; trong container còn phải xem có bị CFS throttle vì CPU limit không. `ss -tanp` xem socket: CLOSE_WAIT tăng là quên đóng body hoặc handler treo, `Recv-Q` của listener đầy là accept không kịp. `lsof -p PID` đếm file descriptor, gần chạm `ulimit -n` là sắp EMFILE. `strace -f -p PID` xem process đang chờ syscall gì, nhưng tốn overhead nên dùng ngắn. Phía database: `pg_stat_activity` xem có kết nối chờ khoá hay `idle in transaction`, `pg_stat_statements` xem câu nào tốn tổng thời gian nhất; pool pgx 30 kết nối mà cả 30 đang bận thì request xếp hàng chờ `Acquire`.

Với Go, công cụ mạnh nhất là pprof: CPU profile, heap, goroutine để thấy stack đang chặn, mutex và block profile. Em nói thật dự án chưa mở pprof; em sẽ thêm trên một listener riêng `127.0.0.1:6060`, không bao giờ trên cổng public, vì `import _ "net/http/pprof"` tự đăng ký vào `DefaultServeMux` và lộ stack, bộ nhớ. Go 1.25 còn có `runtime/trace.FlightRecorder` giữ trace trong ring buffer để ghi lại khi có sự cố.

Nếu chậm xuất hiện sau một bản deploy: `git bisect start`, đánh dấu commit tốt và xấu, rồi `git bisect run ./scripts/do.sh` với script chạy benchmark và trả mã lỗi khi vượt ngưỡng, Git tìm nhị phân ra commit gây hồi quy. Nếu lỡ `reset --hard` hay rebase làm "mất" commit, `git reflog` còn ghi vị trí cũ của HEAD để khôi phục.

**Hỏi sâu 1:** Benchmark trong `bisect run` hay dao động thì sao?
**Trả lời:** Chạy nhiều lần, so trung vị và dùng ngưỡng có biên độ; với Go dùng `go test -bench -count=10` rồi so bằng benchstat. Script trả mã 125 để bảo bisect bỏ qua commit không build được.

**Hỏi sâu 2:** `git revert` khác `git reset` khi sửa lỗi trên nhánh chung?
**Trả lời:** `revert` tạo commit mới đảo ngược thay đổi, an toàn trên nhánh nhiều người dùng. `reset` di chuyển HEAD, viết lại lịch sử, chỉ dùng trên nhánh riêng; trên nhánh chung thì phải force push và làm hỏng bản sao của người khác. Rollback nhanh nhất của dự án thậm chí không cần Git: sửa một dòng `routes.yaml` rồi SIGHUP.

**Bẫy:** Nhảy ngay vào tối ưu code khi chưa xác định tài nguyên nghẽn, hoặc mở pprof trên cổng public.
**Ôn thêm:** [08-linux-docker-git.md](08-linux-docker-git.md), [02-kien-thuc-go.md](02-kien-thuc-go.md)

---

## Tự kiểm trước buổi phỏng vấn

Đánh dấu từng dòng khi em nói được trong khoảng một phút mà không nhìn tài liệu.

**Go và concurrency**
- [ ] Vẽ được GMP: run queue cục bộ 256 slot, `runnext`, 1/61 run queue toàn cục, cướp việc 4 lượt, handoff P khi syscall, preempt 10ms bằng SIGURG, netpoller epoll.
- [ ] Viết được ví dụ aliasing của `append` và hai cách sửa (`a[:n:n]`, `slices.Clone`).
- [ ] Giải thích typed-nil error bằng cấu trúc `iface{tab, data}`.
- [ ] Phân biệt `errors.Is` và `errors.As`, kể được `NhanLoi` và `errors.Is(err, breaker.ErrOpen)` của dự án.
- [ ] Nói được vì sao `search_log` dùng `WithTimeout(WithoutCancel(ctx), 5s)` và vì sao không dùng `Background()`.
- [ ] Kể ca goroutine leak kinh điển và cách sửa bằng buffer 1 hoặc ctx; biết dự án có `go_goroutines` nhưng chưa có pprof.
- [ ] Nêu ba luật của WaitGroup và giải thích `boDemViec` (vì sao WaitGroup panic ở pha 2).
- [ ] Kể con số của test chặn hồi quy cấp phát `jsbody` (40 alloc, 3,5 lần cỡ thân cộng 4 KB; thiết kế cũ 8 MB, 51 239 alloc).
- [ ] Đọc thuộc công thức heap mục tiêu của GOGC và lời khuyên đặt `GOMEMLIMIT` khoảng 90 tới 95% limit.
- [ ] Mô tả fuzz vi sai `FuzzKiemCuPhap_KhopParse` và thừa nhận CI chưa có `-race`.
- [ ] Viết được worker pool có giới hạn, nêu ba cách xử lý khi hàng đợi đầy.
- [ ] Giải thích `atomic.Pointer` trong `routes.go`: parse và validate xong mới `Store`, lỗi thì giữ bảng cũ.
- [ ] Kể ba pha shutdown 2s, 20s, 5s, con số 45s, và vai trò của middleware `Drain`.
- [ ] So sánh sliding window ZSET và token bucket Lua của dự án, nói được hành vi fail-open.

**Node, PHP, Go**
- [ ] Liệt kê sáu phase của event loop và thứ tự in của câu đố `nextTick`, Promise, `setTimeout`, `setImmediate`.
- [ ] Kể những API dùng thread pool của libuv và giới hạn 4 thread mặc định.
- [ ] Kể NB-058 trong 60 giây và giải thích vì sao Go không bị sập cả dịch vụ.
- [ ] So sánh PHP-FPM với FrankenPHP worker mode: cái gì được reset, cái gì không.

**Mạng và TLS**
- [ ] Nêu bốn timeout của `http.Server`, giá trị dự án đặt (10s, 300s) và lý do 300s.
- [ ] Giải thích `MaxIdleConnsPerHost` mặc định 2, chỗ `es.go` đặt 64, và nguồn gốc CLOSE_WAIT.
- [ ] Giải thích vì sao HTTP/2 vẫn còn HOL ở tầng TCP và vì sao gRPC cần load balancing L7 hoặc phía client.
- [ ] Đọc thuộc luồng bắt tay TLS 1.3 và vai trò của `CertificateVerify` so với `Finished`.
- [ ] Debug được lỗi "certificate signed by unknown authority" theo ba bước.
- [ ] Viết `tls.Config` cho mTLS từ trí nhớ, giải thích vì sao kiểm thu hồi ở `VerifyConnection`, và nói rõ dự án chưa có mTLS.

**PostgreSQL**
- [ ] Đọc một plan: nhân `loops`, so rows ước lượng và thực tế, tìm `Rows Removed by Filter`, `external merge`.
- [ ] Kể ba con số của khảo sát: 0,07 ms, 22,6 ms (Filter bỏ 29 599 dòng), 68,2 ms với sort tràn 25 MB.
- [ ] Giải thích thứ tự cột của `idx_pv_listing` và nói được skip scan cần PG18 (CI đang PG 16.15).
- [ ] Kể bốn partial index của dự án và bẫy generic plan với `is_flash_sale = $3`.
- [ ] Viết được câu keyset row-value và giải thích `cauCTE` của Go (0,1 MB thay vì 221 MB).
- [ ] Giải thích vì sao `= ANY($1::uuid[])` tốt hơn `IN ($1..$n)`.
- [ ] Giải thích MVCC, dead tuple, điều kiện HOT, và vì sao `product_view` khó HOT.
- [ ] Phân biệt RC, RR, Serializable trong PG; kể ba ví dụ chống lost update của dự án.
- [ ] Kể deadlock ở pool kết nối của Nest và quy tắc store nhận `pgx.Tx`.
- [ ] Liệt kê những gì PgBouncer transaction mode làm hỏng, vì sao dự án dùng `QueryExecModeCacheDescribe` và `hashtext` phía server.
- [ ] Giải thích rủi ro `timestamp` không múi giờ và ba lớp chặn của dự án (selftest UTC, cấm `time.Now`, TZ container trùng Nest).

**Message queue và search**
- [ ] Giải thích at-least-once cộng `processed_events` và nói rõ consumer vẫn ở Nest.
- [ ] Kể outbox: `Ghi` trong tx ở Go, publisher Nest giữ 100 row lock, thiết kế claim rồi publish ngoài tx.
- [ ] Liệt kê đủ các bước để RabbitMQ không mất message, giá trị prefetch, delivery-limit 20 của quorum queue.
- [ ] Trả lời được "JD cần Kafka, em dùng RabbitMQ" một cách thật và có lập luận chọn công nghệ cho EDR.
- [ ] Phân biệt `text` và `keyword`, giới hạn 10 000 của `from`/`size`, `search_after` + PIT, và kể NB-010.
- [ ] Kể breaker port từ opossum, hạn 1500 ms, fallback FTS có `degraded: true`, và vì sao NB-010 thành DoS.

**API, xác thực, OWASP**
- [ ] Kể các bẫy JWT và ba kiểm tra của `jwt.go` (họ HMAC, `tokenType`, `sub`/`sid`), thừa nhận thiếu `aud`/`iss`.
- [ ] Kể luồng refresh: hash sha256, `GETDEL`, lý do `refresh_token_reuse_detected`, cookie path hẹp.
- [ ] Giải thích double-submit CSRF của dự án và điểm yếu của bản không ký.
- [ ] Phân biệt BFLA và BOLA, mô tả guard `Ownership`, kể NB-047 và lý do chưa sửa ngay.
- [ ] Kể vòng đời Idempotency-Key: 422, 409, phát lại, chiếm lại sau 30s, TTL 24h.
- [ ] Đọc thuộc OWASP Top 10:2025, nêu A03 và A10 kèm ví dụ trong dự án.

**Linux, Docker, Git**
- [ ] Giải thích PID 1, `ENTRYPOINT` dạng exec, trình tự xoá pod trong Kubernetes, và nói rõ repo Go chưa có Dockerfile.
- [ ] Đi được quy trình debug service chậm từ metric tới `ss`, `strace`, `pg_stat_activity`, pprof (sẽ thêm).
- [ ] Dùng được `git bisect run` và `git reflog`; phân biệt `revert` với `reset`.

**Câu chốt về trung thực:** khi bị hỏi về gRPC, mTLS, Kafka, ClickHouse, Dockerfile, `-race` trong CI hay pprof, em trả lời theo khung: "dự án em chưa có; em hiểu cơ chế thế này; nếu làm em sẽ làm thế này; em học nhanh bằng cách này". Không có số benchmark nào so Go với Nest của dự án, nên không nói Go nhanh hơn bao nhiêu lần.
