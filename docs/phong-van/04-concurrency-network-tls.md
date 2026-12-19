# Lập trình đồng thời, lập trình mạng và TLS/mTLS (gắn với EDR server)

## Đọc file này để làm gì

JD của VSEC ghi rõ: "Nắm vững lập trình đồng thời (Concurrency), lập trình mạng và các giao thức TLS/mTLS", và phần mô tả việc nói server phải "kết nối và quản lý agent qua TLS/mTLS (nhận telemetry, alert; gửi policy, lệnh, bản cập nhật)" cho số lượng lớn agent Windows/Linux. Đây là ba mảng mà dự án flash-sale-golang chạm tới một phần (concurrency, HTTP server, proxy, timeout, shutdown) nhưng **chưa có** phần TLS server, mTLS và gRPC.

File này giúp bạn:

1. Hiểu concurrency từ gốc và các pattern server Go hay dùng, có code chạy được, nối với code thật trong repo.
2. Hiểu TCP/IP, mô hình I/O, HTTP/1.1, HTTP/2, HTTP/3 đủ sâu để trả lời các câu "vì sao" và chẩn đoán sự cố production (CLOSE_WAIT, TIME_WAIT, cạn port, half-open).
3. Nắm `net`, `net/http` thực chiến: timeout, Transport, shutdown, ReverseProxy.
4. Hiểu TLS 1.3, X.509/PKI và mTLS tới mức tự dựng được một kênh agent–server an toàn trong Go.
5. Có sẵn một bản thiết kế kết nối agent cho EDR server để nói khi bị hỏi "nếu em làm phần agent gateway thì em làm thế nào".
6. Biết nói thật về khoảng trống của dự án và có kế hoạch lấp nhanh.

Lưu ý về code: code minh hoạ trong file dùng `time.Now()` cho gọn. Code thật của dự án **cấm** `time.Now` (lint `scripts/lint-no-time-now.sh`) và dùng `internal/platform/clock` để test giả được đồng hồ và luôn ở UTC.

Ký hiệu độ chắc chắn trong file:
- Không ghi chú gì: dữ kiện có nguồn chính thống trong research notes, hoặc đọc trực tiếp trong repo.
- "(đã kiểm trong mã nguồn Go 1.27.5)": tự đọc trong toolchain Go 1.27.5 cài trên máy soạn tài liệu.
- "(đã chạy thử)": code trong file được biên dịch và chạy với Go 1.27.5.
- "(chưa kiểm lại nguyên văn)": kiến thức chuẩn, có URL gốc, nhưng chưa đọc lại nguyên văn trong phiên nghiên cứu. Khi phỏng vấn, nói với mức chắc chắn vừa phải.

Liên quan: [Kiến thức Go](02-kien-thuc-go.md) (goroutine, channel, GMP chi tiết), [So sánh Go, Node, PHP](03-so-sanh-go-node-php.md), [MQ và search](06-mq-search.md) (at-least-once, outbox), [API, auth, OWASP](07-api-auth-owasp.md), [Linux, Docker, Git](08-linux-docker-git.md). Câu hỏi luyện tập: [Junior](10-cau-hoi-junior.md), [Middle](11-cau-hoi-middle.md), [Senior](12-cau-hoi-senior.md).

## Mục lục

1. [Concurrency: khái niệm và pattern cho server](#1-concurrency-khái-niệm-và-pattern-cho-server)
2. [TCP/IP: vòng đời kết nối và các triệu chứng production](#2-tcpip-vòng-đời-kết-nối-và-các-triệu-chứng-production)
3. [Mô hình I/O: từ blocking tới epoll, netpoller của Go](#3-mô-hình-io-từ-blocking-tới-epoll-netpoller-của-go)
4. [HTTP/1.1, HTTP/2, HTTP/3, WebSocket, SSE, long polling](#4-http11-http2-http3-websocket-sse-long-polling)
5. [Go net và net/http thực chiến](#5-go-net-và-nethttp-thực-chiến)
6. [TLS 1.3 chi tiết](#6-tls-13-chi-tiết)
7. [X.509 và PKI](#7-x509-và-pki)
8. [mTLS](#8-mtls)
9. [Thiết kế kết nối agent cho EDR server](#9-thiết-kế-kết-nối-agent-cho-edr-server)
10. [Trong dự án: có gì, thiếu gì, spike đề xuất](#10-trong-dự-án-có-gì-thiếu-gì-spike-đề-xuất)

---

## 1. Concurrency: khái niệm và pattern cho server

### 1.1 Concurrency khác parallelism

- **Concurrency (đồng thời)**: cách *cấu trúc* chương trình thành nhiều luồng việc độc lập có thể tiến triển xen kẽ. Một server phục vụ 10.000 kết nối là concurrent, dù chỉ có 1 core.
- **Parallelism (song song)**: nhiều việc *thực sự chạy cùng lúc* trên nhiều core.

Concurrency là chuyện thiết kế, parallelism là chuyện thực thi. Node.js là ví dụ concurrent mà không parallel (JavaScript của bạn chạy trên một thread, I/O xen kẽ nhờ event loop). Go là concurrent và parallel: scheduler M:N đặt goroutine (G) lên OS thread (M) qua P, có GOMAXPROCS cái P chạy song song.

Chi tiết cần nhớ cho Go:
- GOMAXPROCS mặc định = số CPU. Từ **Go 1.25**, trong container runtime tính theo giới hạn CPU bandwidth của cgroup (CPU limit), không xét CPU requests, và cập nhật định kỳ khi giới hạn thay đổi. Tắt bằng `GODEBUG=containermaxprocs=0`.
- Từ Go 1.14, preemption bất đồng bộ (tín hiệu SIGURG): một goroutine chạy vòng lặp CPU nặng không bỏ đói các goroutine khác; `sysmon` ép preempt G chạy quá 10ms.
- Hệ quả thực tế: trong Go, CPU-bound (bcrypt, parse JSON lớn, regex) chỉ chiếm một P, các request khác vẫn chạy trên P khác. Trong Node, cùng đoạn code đó chặn cả event loop.

### 1.2 Shared memory và message passing

Hai cách để các luồng việc phối hợp:

| | Shared memory | Message passing |
|---|---|---|
| Ý tưởng | Nhiều goroutine cùng đọc/ghi một vùng nhớ, bảo vệ bằng khoá | Dữ liệu được *chuyển* qua channel, tại một thời điểm chỉ một bên sở hữu |
| Công cụ Go | `sync.Mutex`, `sync.RWMutex`, `sync/atomic`, `sync.Once` | `chan`, `select` |
| Hợp với | Bảo vệ state dùng chung (cache, map registry, bộ đếm) | Chuyển quyền sở hữu, pipeline, báo tín hiệu (done, cancel) |
| Rủi ro | Quên khoá, deadlock do thứ tự khoá | Goroutine leak (kẹt ở send/recv), deadlock channel |

Câu khẩu hiệu của Go: "Do not communicate by sharing memory; instead, share memory by communicating" (Effective Go). Nhưng đừng cực đoan: dùng mutex cho một map registry là đúng, dùng channel để "khoá" map là rối và chậm. Quy tắc thực dụng: **channel để chuyển quyền sở hữu hoặc báo tín hiệu, mutex để bảo vệ state**.

Trong dự án có đủ cả hai kiểu:
- `internal/platform/mq/mq.go`: `mu sync.Mutex` chỉ để tráo con trỏ connection (dòng 43), `connected atomic.Bool` (dòng 46) để health check đọc O(1), `stop chan struct{}` để báo dừng (dòng 47), `stopOnce sync.Once` để không `close(stop)` hai lần (dòng 48).
- `internal/proxy/routes.go` dòng 92: `type Table struct{ rules atomic.Pointer[[]rule] }`, nạp lại routes.yaml khi SIGHUP bằng một `Store` nguyên tử, request đang đọc không bao giờ thấy bảng nửa cũ nửa mới.

### 1.3 Race condition khác data race

Hai khái niệm hay bị trộn:

- **Data race** (định nghĩa của Go memory model): hai goroutine truy cập cùng một vị trí nhớ, ít nhất một bên ghi, không có quan hệ happens-before, và không phải thao tác atomic. Đây là **lỗi bộ nhớ**: với kiểu nhiều word (interface, slice, string, map) có thể làm hỏng bộ nhớ, không chỉ đọc ra giá trị cũ. Chương trình không có data race thì chạy như tuần tự nhất quán (DRF-SC).
- **Race condition**: lỗi **logic** do kết quả phụ thuộc thứ tự thời gian. Có thể xảy ra dù không có data race nào, ví dụ "check rồi act" với hai thao tác atomic riêng lẻ, hoặc hai request cùng đọc tồn kho rồi cùng trừ trong DB.

```go
// Data race: map toàn cục ghi từ nhiều goroutine không khoá => có thể panic
// "concurrent map writes" hoặc hỏng dữ liệu. Sửa bằng mutex.
type Stats struct {
	mu    sync.Mutex
	count map[string]int
}

func (s *Stats) Inc(id string) {
	s.mu.Lock()
	s.count[id]++
	s.mu.Unlock()
}

// Race condition KHÔNG có data race: mỗi thao tác đều atomic, nhưng cặp
// Load-rồi-Store không atomic. Hai goroutine cùng thấy 0 và cùng "giành" được slot.
var inUse atomic.Int32

func tryAcquireSai() bool {
	if inUse.Load() == 0 { // goroutine B có thể chen vào giữa dòng này...
		inUse.Store(1) // ...và dòng này
		return true
	}
	return false
}

func tryAcquireDung() bool {
	return inUse.CompareAndSwap(0, 1) // một thao tác duy nhất
}
```

Race condition ở tầng dữ liệu (trong DB, Redis) không thể sửa bằng mutex trong process, vì có nhiều replica. Dự án có các ví dụ thật:
- `UPDATE ... WHERE <điều kiện bảo vệ> RETURNING` (spec §3.1 ghi Nest phải thoát khỏi Prisma 63 lần để viết kiểu này): điều kiện và cập nhật nằm trong một câu lệnh.
- `SELECT ... FOR UPDATE` khi vote review, `pg_try_advisory_xact_lock(hashtext($1))` cho cron (`internal/platform/pg/lock.go`).
- Flash sale ở Nest dùng script Lua chạy nguyên tử trong Redis.
- Idempotency key: `INSERT ... ON CONFLICT DO NOTHING` để chỉ một request "claim" được khoá (`internal/platform/idempotency/idempotency.go`).

Công cụ phát hiện data race: `go test -race` (dựa trên ThreadSanitizer). Chỉ bắt race **thực sự xảy ra lúc chạy**, tốn bộ nhớ 5–10 lần và thời gian 2–20 lần, cần cgo. Repo hiện **không** chạy `-race` trong CI (Makefile và `.github/workflows/ci.yml` chỉ có `go test ./... -short`, integration, fuzz). Đây là điểm cải thiện cụ thể nên nêu khi phỏng vấn.

### 1.4 Deadlock, livelock, starvation

**Deadlock**: các bên chờ nhau vĩnh viễn. Bốn điều kiện Coffman (loại trừ lẫn nhau, giữ và chờ, không thu hồi, chờ vòng) là kiến thức chung. Trong Go hay gặp:
- Hai mutex lấy theo thứ tự ngược nhau ở hai goroutine.
- `RWMutex` đệ quy: `RLock` lồng `RLock` có thể deadlock nếu giữa hai lần có một `Lock` đang chờ, vì Lock đang chờ chặn RLock mới (doc `sync/rwmutex.go` ghi "this prohibits recursive read-locking").
- Gửi vào unbuffered channel mà không ai nhận.
- Runtime chỉ báo `fatal error: all goroutines are asleep - deadlock!` khi **mọi** goroutine đều kẹt. Trong một server có netpoller, listener, timer thì gần như không bao giờ in ra, nên deadlock cục bộ sẽ "im lặng". Phải phát hiện bằng pprof goroutine dump, hoặc profile `goroutineleak` (GA từ Go 1.27, endpoint `/debug/pprof/goroutineleak`).

Ví dụ deadlock cấp tài nguyên rất đáng kể trong phỏng vấn, có thật trong dự án: Nest `AuditService.log` lấy **connection thứ hai** từ pool khi đang ở trong một transaction. Dưới tải, mọi connection đều bị các transaction giữ, mỗi transaction lại chờ thêm một connection để ghi audit, pool cạn và tất cả chờ nhau (deadlock pool dưới PgBouncer). Bản Go chữa tận gốc bằng kỷ luật "store method nhận `pgx.Tx`, không nhận pool" (spec §7.5).

**Livelock**: các bên vẫn chạy nhưng không tiến triển, thường vì cùng nhường nhau hoặc cùng thử lại đồng bộ. Ví dụ mạng: 100.000 agent cùng mất kết nối khi server restart, cùng reconnect sau đúng 2 giây, cùng làm server quá tải, cùng thất bại, lặp lại. Thuốc chữa là **jitter** (ngẫu nhiên hoá thời điểm thử lại), xem 1.5h.

**Starvation**: một bên không bao giờ được phục vụ. Các cơ chế chống starvation có sẵn trong Go:
- `sync.Mutex` có chế độ starvation: waiter chờ quá 1ms thì mutex chuyển sang trao trực tiếp cho người đứng đầu hàng (`starvationThresholdNs = 1e6`).
- Scheduler cứ 61 lần lập lịch thì lấy một G từ run queue toàn cục (`schedtick%61`), để G ở đó không đói.
- `select` chọn ngẫu nhiên đều giữa các case sẵn sàng, nên một channel luôn bận không bỏ đói channel khác.

Ở tầng ứng dụng, starvation hay gặp khi một agent "ồn ào" gửi telemetry dồn dập chiếm hết worker, hoặc một tenant lớn chiếm hết quota DB. Giải pháp: giới hạn theo từng agent/tenant (rate limit per key, hàng đợi riêng, fair queuing).

### 1.5 Pattern concurrency cho server, có code

Toàn bộ code trong mục này đã biên dịch với Go 1.27.5 cùng `golang.org/x/sync` và `golang.org/x/time` (đã chạy thử `go vet`). Các ví dụ dùng chung kiểu sau:

```go
type Event struct {
	AgentID string
	Payload []byte
}

type Enriched struct {
	Event
	Severity int
}
```

#### a. Bounded worker pool

Vấn đề: tạo một goroutine cho mỗi event là không giới hạn. Khi tải tăng đột biến, số goroutine và bộ nhớ tăng theo, DB phía sau bị dồn. Worker pool cố định N goroutine đọc từ một channel.

```go
// N worker cố định, dừng khi ctx huỷ hoặc producer close(jobs).
// errgroup.WithContext: worker đầu tiên lỗi thì ctx bị huỷ, các worker khác dừng theo.
func RunPool(ctx context.Context, jobs <-chan Event, workers int) error {
	g, ctx := errgroup.WithContext(ctx)
	for i := 0; i < workers; i++ {
		g.Go(func() error {
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case ev, ok := <-jobs:
					if !ok {
						return nil // producer đã close: hết việc
					}
					if err := handle(ctx, ev); err != nil {
						return err
					}
				}
			}
		})
	}
	return g.Wait()
}

// Với một lô việc đã biết trước, errgroup.SetLimit gọn hơn:
func ProcessAll(ctx context.Context, evs []Event) error {
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(8) // tối đa 8 goroutine cùng lúc; g.Go chặn khi đủ
	for _, ev := range evs {
		g.Go(func() error { return handle(ctx, ev) }) // Go 1.22+: ev là biến riêng mỗi vòng
	}
	return g.Wait()
}
```

Chọn N thế nào: việc CPU-bound thì N ≈ GOMAXPROCS; việc chờ I/O (DB, ES) thì N theo sức chịu của hệ thống phía sau (ví dụ pool PG của dự án `MaxConns` mặc định 30 trong `internal/platform/pg/pool.go`, khớp Nest). Đặt N lớn hơn pool DB chỉ dời hàng đợi từ channel sang pool.

#### b. Semaphore

Giới hạn số việc đang chạy, không cần goroutine cố định.

```go
// Semaphore bằng buffered channel (cơ sở lý thuyết: Go memory model, "the kth receive
// from a channel with capacity C is synchronized before the completion of the k+Cth send").
sem := make(chan struct{}, 10)
sem <- struct{}{}                            // acquire, chặn khi đã có 10
go func() { defer func() { <-sem }(); work() }() // release khi xong

// Semaphore có trọng số: giới hạn theo "tổng byte" chứ không theo số việc.
// Ví dụ: quét file mẫu mã độc do agent upload, không quá 64 MiB đang xử lý cùng lúc.
type Scanner struct{ sem *semaphore.Weighted }

func NewScanner() *Scanner { return &Scanner{sem: semaphore.NewWeighted(64 << 20)} }

func (s *Scanner) Scan(ctx context.Context, file []byte) error {
	n := int64(len(file))
	if err := s.sem.Acquire(ctx, n); err != nil { // chờ có huỷ theo ctx
		return err
	}
	defer s.sem.Release(n)
	// ... quét ...
	return nil
}
```

#### c. Fan-out, fan-in

Fan-out: nhiều goroutine cùng đọc một channel để chia việc. Fan-in: gộp nhiều channel thành một.

```go
// Merge gộp nhiều channel thành một; out chỉ được close khi MỌI goroutine con đã xong
// (WaitGroup rồi close) để không ai gửi vào channel đã đóng (panic).
func Merge[T any](ctx context.Context, ins ...<-chan T) <-chan T {
	out := make(chan T)
	var wg sync.WaitGroup
	for _, in := range ins {
		wg.Add(1) // Add TRƯỚC khi go, không đặt trong goroutine (race với Wait)
		go func(in <-chan T) {
			defer wg.Done()
			for v := range in {
				select {
				case out <- v:
				case <-ctx.Done():
					return // bên nhận bỏ đi: không kẹt mãi ở out <- v
				}
			}
		}(in)
	}
	go func() { wg.Wait(); close(out) }()
	return out
}
```

Quy tắc channel cần thuộc: chỉ bên gửi close; gửi hoặc close channel đã đóng thì panic; close channel nil thì panic; gửi/nhận trên channel nil chặn mãi (dùng để "tắt" một nhánh select); `v, ok := <-ch` để biết channel đã đóng.

#### d. Pipeline có backpressure

Pipeline telemetry kiểu EDR: nhận bytes, decode, làm giàu (enrich), ghi lô. Mỗi tầng nối bằng **channel có giới hạn**. Khi tầng sau chậm, channel đầy, tầng trước bị chặn ở lệnh gửi, áp lực lan ngược về nguồn. Đó là backpressure. Channel không giới hạn (hoặc slice tự lớn) thì không có backpressure, chỉ có OOM.

```go
func Decode(ctx context.Context, raw <-chan []byte) <-chan Event {
	out := make(chan Event, 256) // buffer có giới hạn = độ "co giãn" cho đột biến ngắn
	go func() {
		defer close(out)
		for b := range raw {
			ev := Event{Payload: b} // giả lập decode
			select {
			case out <- ev: // chặn khi tầng sau chậm => backpressure
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func Enrich(ctx context.Context, in <-chan Event, workers int) <-chan Enriched {
	out := make(chan Enriched, 256)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ { // fan-out ở tầng nặng nhất
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ev := range in {
				e := Enriched{Event: ev, Severity: len(ev.Payload) % 5} // giả lập enrich
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); close(out) }()
	return out
}

// Khi KHÔNG được phép chặn (ví dụ goroutine đọc socket của agent), dùng select default
// để từ chối ngay và báo agent lùi lại, thay vì chặn hay xếp hàng vô hạn.
var ErrQueueFull = errors.New("queue full")

func TryEnqueue(q chan<- Event, ev Event) error {
	select {
	case q <- ev:
		return nil
	default:
		return ErrQueueFull
	}
}
```

Ba lựa chọn khi đầy: **chặn** (backpressure lan về nguồn, hợp khi nguồn chịu được chờ), **từ chối** (trả lỗi để client retry sau, hợp với API), **bỏ** (drop, chỉ cho dữ liệu ít giá trị, phải đếm metric số bị bỏ). Với EDR: alert không được bỏ, telemetry thường có thể ưu tiên thấp hơn.

#### e. Rate limiting bằng token bucket (`golang.org/x/time/rate`)

`rate.Limiter` là token bucket: nạp `r` token mỗi giây, chứa tối đa `b` token (burst). `Allow()` không chờ, `Wait(ctx)` chờ có huỷ, `Reserve()` cho biết phải chờ bao lâu.

```go
// Giới hạn theo từng agent: một agent ồn ào không bỏ đói agent khác.
type AgentLimiters struct {
	mu sync.Mutex
	m  map[string]*rate.Limiter
	r  rate.Limit
	b  int
}

func NewAgentLimiters(perSec float64, burst int) *AgentLimiters {
	return &AgentLimiters{m: make(map[string]*rate.Limiter), r: rate.Limit(perSec), b: burst}
}

func (a *AgentLimiters) get(id string) *rate.Limiter {
	a.mu.Lock()
	defer a.mu.Unlock()
	l, ok := a.m[id]
	if !ok {
		l = rate.NewLimiter(a.r, a.b)
		a.m[id] = l
	}
	return l
}

func (a *AgentLimiters) Allow(id string) bool { return a.get(id).Allow() }

// WaitN: một batch 500 event tốn 500 token.
func (a *AgentLimiters) WaitN(ctx context.Context, id string, n int) error {
	return a.get(id).WaitN(ctx, n)
}
```

Lưu ý: map này lớn dần theo số agent, production cần dọn limiter của agent đã ngắt kết nối. Limiter trong process chỉ đúng **trên một replica**. Muốn giới hạn toàn cụm thì cần store chung: dự án dùng Redis với hai thuật toán, sliding window bằng ZSET và token bucket bằng Lua (`internal/platform/ratelimit/tokenbucket.go`, `token_bucket.lua`), cùng key `tb:<tên>:<subject>` với Nest để rollback liền mạch. Dự án **không** dùng `x/time/rate`.

#### f. Load shedding

Khi quá tải, từ chối sớm còn hơn nhận rồi phục vụ chậm. Xếp hàng vô hạn nghĩa là latency tăng tới khi client timeout, server vẫn làm việc cho những request đã bị bỏ.

```go
// Giới hạn số request đang xử lý; vượt thì 503 + Retry-After ngay, không xếp hàng.
func Limit(max int, next http.Handler) http.Handler {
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

Thứ tự ưu tiên khi quá tải: shed sớm (429/503 kèm Retry-After) tốt hơn xếp hàng có giới hạn, xếp hàng có giới hạn tốt hơn chờ tới timeout.

#### g. Timeout ở mọi nơi

Mặc định của Go là **không có timeout** ở rất nhiều chỗ: `http.Server` zero value, `http.Client` zero value (`http.Get` dùng DefaultClient không timeout), `net.Conn` không deadline, lệnh DB không ctx. Một phụ thuộc "im lặng" (TCP không RST, chỉ không trả lời) sẽ giữ goroutine mãi mãi.

Quy tắc:
- Mọi lời gọi ra ngoài đều nhận `ctx` có deadline: `context.WithTimeout(ctx, d)` và luôn `defer cancel()` (vet `lostcancel` bắt chỗ quên).
- Deadline lan từ request gốc xuống (DB, Redis, ES), không đặt cứng ở tầng dưới.
- Việc nền phải sống sót sau khi request kết thúc thì tách huỷ bằng `context.WithoutCancel` (Go 1.21) **và bọc thêm** `WithTimeout` để vẫn có trần.

Trong dự án:
- `cmd/api/main.go` dòng 40 và 52: `bootTimeout = 30s` bao toàn bộ chuỗi boot (pg, self-test, Redis ping, RabbitMQ dial). Comment giải thích: không có nó, một Postgres treo giữ tiến trình vô thời hạn, K8s không restart vì process vẫn sống. Comment dòng 49–51 và 135–137 còn ghi lý do **cố ý** không cho `sigCtx` kế thừa ctx boot: nếu kế thừa, đúng 30s sau khi khởi động, tiến trình tưởng nhận SIGTERM và tự tắt.
- `internal/search/search_log.go` dòng 102: `context.WithTimeout(context.WithoutCancel(ctx), g.han)` cho goroutine ghi search_log nền.
- `internal/proxy/proxy.go` dòng 112: `defaultMirrorTimeout = 10s` cho goroutine mirror (chi tiết ở 1.6).
- `internal/platform/breaker/breaker.go`: Timeout 1500ms cho mỗi lời gọi ES.

#### h. Retry với exponential backoff và jitter

Ba nguyên tắc:
1. **Chỉ retry lỗi tạm thời** (timeout, 503, connection refused) và **chỉ với thao tác idempotent** hoặc có Idempotency-Key. Retry một lệnh "trừ tiền" không idempotent là nhân đôi giao dịch.
2. **Exponential backoff**: chờ base, 2·base, 4·base, ... có trần.
3. **Jitter**: ngẫu nhiên hoá thời gian chờ. "Full jitter" theo bài của Marc Brooker (AWS): `sleep = random(0, min(cap, base·2^attempt))`. Không có jitter, các client cùng thất bại sẽ cùng thử lại một lúc (thundering herd).

```go
type Backoff struct {
	Base, Cap time.Duration
}

// Delay trả thời gian chờ theo full jitter: ngẫu nhiên đều trong [0, min(Cap, Base*2^attempt)].
func (b Backoff) Delay(attempt int) time.Duration {
	d := b.Base << attempt
	if d <= 0 || d > b.Cap { // d <= 0: tràn số khi attempt lớn
		d = b.Cap
	}
	return rand.N(d + 1) // math/rand/v2, an toàn đồng thời
}

var ErrPermanent = errors.New("permanent") // lỗi không nên thử lại (400, 403...)

func Retry(ctx context.Context, maxAttempts int, b Backoff, op func(context.Context) error) error {
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err = op(ctx); err == nil {
			return nil
		}
		if errors.Is(err, ErrPermanent) {
			return err
		}
		t := time.NewTimer(b.Delay(attempt))
		select {
		case <-ctx.Done():
			t.Stop()
			return errors.Join(err, ctx.Err())
		case <-t.C:
		}
	}
	return err
}
```

gRPC-Go có retry khai báo trong service config (maxAttempts, initialBackoff, maxBackoff, backoffMultiplier, retryableStatusCodes), và backoff kết nối lại mặc định của gRPC-Go là BaseDelay 1s, Multiplier 1.6, Jitter 0.2, MaxDelay 120s (đã kiểm trong mã nguồn grpc-go v1.86.0, `backoff/backoff.go`).

Retry nhiều tầng là bẫy: client retry 3 lần, gateway retry 3 lần, service retry 3 lần thì một lỗi ở đáy thành 27 lời gọi. Chỉ retry ở một tầng, hoặc dùng "retry budget".

#### i. Circuit breaker

Khi một phụ thuộc chết, retry liên tục chỉ làm nó khó hồi phục và làm request của mình chờ timeout. Circuit breaker "ngắt mạch": thất bại nhiều thì từ chối ngay (fail fast), định kỳ thử lại một lượt.

```mermaid
stateDiagram-v2
    [*] --> CLOSED
    CLOSED --> OPEN: tỉ lệ lỗi trong cửa sổ > ngưỡng (và đủ số lượt)
    OPEN --> HALF_OPEN: hết thời gian mở (hẹn giờ, không cần request)
    HALF_OPEN --> CLOSED: lượt thử duy nhất thành công
    HALF_OPEN --> OPEN: lượt thử lỗi hoặc hết giờ
```

- **CLOSED**: cho mọi lời gọi qua, đếm thành công/thất bại trong cửa sổ lăn.
- **OPEN**: từ chối ngay, không gọi phụ thuộc, trả lỗi "breaker open" để bên gọi chạy fallback.
- **HALF_OPEN**: cho đúng một (hoặc vài) lượt thử để thăm dò.

Trong dự án: [internal/platform/breaker/breaker.go](../../internal/platform/breaker/breaker.go) port máy trạng thái của **opossum 8.5.0** (thư viện Nest dùng) cho lời gọi Elasticsearch của `GET /api/v1/search`. Những điểm nên nói:
- Bảng luật R1–R9 ở comment đầu file (dòng 10–30). R4: chỉ xét mở khi có failure; tổng lượt trong cửa sổ < `NguongLuot` thì không mở; `failures/fires·100 > NguongLoiPhanTram` (so nghiêm) thì mở. R6: HALF_OPEN cho đúng một lượt thử. R7: cửa sổ lăn gồm `SoBucket` bucket. R8: số đếm **không reset** khi đổi trạng thái.
- Cấu hình thật `CauHinhESSearch()` (dòng 88): Timeout 1500ms, ngưỡng lỗi 50%, tối thiểu 5 lượt, cửa sổ 10s chia 10 bucket, mở 30s.
- Lý do tự viết thay vì `sony/gobreaker`: hai thư viện phổ biến reset số đếm khi đổi trạng thái hoặc đếm theo generation, nên không tái tạo được hành vi R1, R7, R8 của opossum, mà mục tiêu migrate là hành vi y hệt.
- Chi tiết concurrency đáng khoe trong `Do` (dòng 219): `fn` chạy trên goroutine riêng, kết quả gửi vào `kq := make(chan error, 1)` **có buffer 1**, để khi Do đã trả lỗi hết giờ thì goroutine của fn gửi kết quả muộn vẫn không bị kẹt (không leak). ctx của fn bị huỷ ngay khi hết giờ. Panic của fn được `recover` và biến thành failure bình thường, vì panic ở goroutine riêng mà không bắt thì sập cả tiến trình. Bucket tính bằng đồng hồ đơn điệu, NTP chỉnh giờ không làm sai cửa sổ.
- Fallback khi breaker mở: tìm kiếm full-text bằng PostgreSQL (`search_vector @@ to_tsquery`).
- Bài học bảo mật: NB-010 trong [nest-bugs.md](../nest-bugs.md), thiếu giới hạn `limit`/`minPrice` nên client ẩn danh làm ES lỗi, 5 request lỗi trong 10s mở breaker 30s **cho mọi người**. Breaker chung toàn process biến thành công cụ DoS nếu đầu vào không được kiểm. Port nguyên hành vi, sửa sau cutover.

#### j. Idempotency

Retry an toàn chỉ khi thao tác idempotent. Ba cách:
- Tự nhiên idempotent: `PUT` thay toàn bộ, `DELETE` theo id, `UPDATE ... SET status='X' WHERE id=...`.
- Idempotency key do client sinh: dự án có [internal/platform/idempotency/idempotency.go](../../internal/platform/idempotency/idempotency.go) kiểu Stripe: claim bằng `INSERT ... ON CONFLICT DO NOTHING` trong transaction; cùng key mà hash request (sha256) khác thì 422; đã COMPLETED thì phát lại response cũ; đang IN_PROGRESS (khoá dưới 30s) thì 409; khoá cũ thì chiếm lại; lỗi thì `Nha` (DELETE) để client thử lại; TTL 24h. Dùng cho review write (lát 3g).
- Dedup phía consumer theo event id: bảng `platform.processed_events (event_id, consumer)` kiểu inbox.

Với EDR: agent gửi lại batch telemetry sau khi mất kết nối là chuyện bình thường. Server phải dedup theo `event_id` hoặc theo sequence, nếu không một lần mất mạng thành dữ liệu trùng trong kho tìm kiếm. Xem mục 9.

### 1.6 Ví dụ concurrency thật trong dự án

#### Mirror goroutine trong shadow proxy ([internal/proxy/proxy.go](../../internal/proxy/proxy.go))

Bối cảnh: `cmd/shadowproxy` đứng trước Nest và Go. Với route ở mode `shadow`, proxy trả response của Nest cho client, đồng thời bắn một bản sao request GET/HEAD sang Go ở nền để so (diff).

Những quyết định concurrency (đã kiểm số dòng):
- Dòng 105: `maxMirrorBodyBytes = 1 << 20` (1 MiB). Body lớn hơn thì không mirror, để RAM có trần.
- Dòng 112: `defaultMirrorTimeout = 10 * time.Second`. Comment giải thích: mirror không có client thật đang chờ, nhưng vẫn cần trần để một Go service treo không làm rò goroutine vô thời hạn.
- Dòng 126–130 và 177: dùng `rand.Float64` của `math/rand/v2` để sampling, an toàn khi nhiều goroutine gọi.
- Dòng 135: `wg sync.WaitGroup` đếm goroutine mirror còn chạy.
- Dòng 465: `mirror := r.Clone(context.WithoutCancel(r.Context()))`. Bản sao không bị huỷ khi request gốc xong (request gốc đã trả cho client trước khi mirror chạy).
- Dòng 469–490: `p.wg.Add(1)` **trước** `go func()`, trong goroutine có `defer p.wg.Done()` và `defer recover()` để panic của differ không sập proxy.
- Dòng 542–557 `goiMirror`: `context.WithTimeout(context.WithValue(context.Background(), loiMirrorKey{}, &loi), p.mirrorTimeout)`. Lỗi của từng lần mirror đi theo **context của chính lần gọi đó** (khoá `loiMirrorKey`), không ghi vào field chung của Proxy, vì `mirrorRP` (một `httputil.ReverseProxy`) dùng chung cho mọi request, ghi vào field chung là data race.
- Dòng 567–579 `Shutdown`: pattern "WaitGroup có timeout", chờ `wg.Wait()` trong goroutine phụ rồi `select` giữa `done` và `ctx.Done()`.

```go
// Rút gọn từ proxy.go để thấy khung pattern.
p.wg.Add(1)
go func() {
	defer p.wg.Done()
	defer func() {
		if rec := recover(); rec != nil {
			p.logger.Error("mirror panic", slog.Any("error", rec))
		}
	}()
	goResp := p.goiMirror(mirror) // bên trong: context.WithTimeout(..., 10s)
	// ... so với response của Nest ...
}()

func (p *Proxy) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done(): // hết hạn chờ: thoát dù còn mirror đang bay
	}
}
```

#### Supervisor reconnect AMQP ([internal/platform/mq/mq.go](../../internal/platform/mq/mq.go))

Phạm vi: package này **chỉ** giữ một connection RabbitMQ để `/health/ready` báo "RabbitMQ có sống không". Không publisher, không consumer, không topology (thuộc SP4, vẫn ở Nest).

Luồng:
- `New` dial một lần, lỗi thì không boot (fail fast), rồi `go m.supervise()` (dòng 65).
- `supervise` (dòng 112–133): lấy connection hiện tại, đăng ký `conn.NotifyClose(make(chan *amqp.Error, 1))`, `select` giữa `m.stop` và `closed`. Đứt thì đặt `connected=false` và gọi `redialUntilStoppedOrConnected`.
- `redialUntilStoppedOrConnected` (dòng 138–160): `select { case <-m.stop: ... case <-time.After(m.reconnectInterval): dial }`. Xử lý cả ca hiếm: `Close()` chạy đúng lúc dial đang thực hiện (dòng 147–156), connection vừa mở thành công thì đóng ngay để không rò connection tới broker.
- `Close` (dòng 180–187): `stopOnce.Do(func(){ close(m.stop) })` vì close channel đã đóng sẽ panic.
- Comment dòng 17–22: `reconnectInterval` là field chứ không phải biến toàn cục, vì một goroutine `supervise()` sót lại từ test trước có thể đọc biến toàn cục đúng lúc test sau ghi đè, gây data race giữa hai test không liên quan. Đây là chi tiết rất "Go".

Điểm yếu nên tự nêu: dòng 23 `defaultReconnectInterval = 2 * time.Second` là **khoảng chờ cố định, không backoff, không jitter**. Với một service thì vô hại. Với nhiều replica (hoặc 100.000 agent nếu dùng cùng kiểu cho agent) mà broker restart, mọi bên cùng dial lại mỗi 2 giây đúng nhịp, broker vừa lên đã bị dồn. Đề xuất cải thiện:

```go
// Đề xuất (chưa có trong repo): thay time.After(m.reconnectInterval) bằng backoff + full jitter.
// Backoff là kiểu ở mục 1.5h. min(attempt, 10) để Base<<attempt không tràn.
func (m *Sup) redial() bool {
	for attempt := 0; ; attempt++ {
		t := time.NewTimer(m.backoff.Delay(min(attempt, 10))) // ví dụ Base 500ms, Cap 30s
		select {
		case <-m.stop:
			t.Stop()
			return false
		case <-t.C:
			if _, err := m.dial(); err != nil {
				continue
			}
			return true
		}
	}
}
```

Thêm một ý nữa: `amqp.Dial` không nhận context, nên `Close()` trong lúc đang dial phải chờ dial xong; code đã xử lý hậu quả (đóng connection mở muộn) nhưng không rút ngắn được thời gian chờ. Nếu cần rút ngắn, phải tìm trong amqp091-go một cách dial có đặt timeout (API cụ thể chưa kiểm trong tài liệu này).

#### Shutdown 3 pha ([internal/platform/lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go))

- Dòng 13–17: `Phase1Budget = 2s` (ngừng nhận việc mới), `Phase2Budget = 20s` (drain việc đang bay), `Phase3Budget = 5s` (đóng tài nguyên). Comment dòng 10–12: manifest K8s đặt `terminationGracePeriodSeconds=45` = 15s preStop + 2 + 20 + 5 + 3s đệm. Đổi hằng số thì phải đổi manifest.
- Dòng 56–85 `runPhase`: `context.WithTimeout(parent, budget)`, mỗi hook một goroutine với `wg.Add(1)`/`defer wg.Done()`, rồi `go func(){ wg.Wait(); close(done) }()` và `select` giữa `done` và `ctx.Done()`. Pha **luôn** trả về trong budget, hook treo không kéo dài pha, để K8s không SIGKILL giữa chừng.
- Comment dòng 50–55 thừa nhận một đánh đổi: hook phớt lờ ctx thì goroutine của nó rò cho tới khi tự kết thúc; chấp nhận được vì `runPhase` chỉ chạy một lần khi tiến trình thoát.
- Trong `cmd/api/main.go`, pha 1 gồm `readiness-flip` (readiness trả 503 để LB ngừng gửi) và `srv.Shutdown`; pha 2 `drain-http`; pha 3 đóng pg, redis, mq.

#### Bộ đếm việc tự viết ([internal/search/search_log.go](../../internal/search/search_log.go))

Dòng 114–160: `boDemViec` thay `sync.WaitGroup`. Lý do (comment trích luật WaitGroup): "calls with a positive delta that occur when the counter is zero must happen before a Wait". Việc ghi search_log có thể được thêm **trong lúc** shutdown đang chờ, tức Add từ 0 khi một Wait đang chạy, vi phạm luật và có thể panic "WaitGroup is reused before previous Wait has returned". `boDemViec` dùng mutex + bộ đếm + channel đóng khi về 0, tạo channel mới mỗi lần rời 0. `wg.Go` (Go 1.25) không giải quyết được ca này vì nó vẫn tuân cùng luật.

Bài học này áp dụng thẳng cho TCP server ở mục 5: vòng Accept gọi `wg.Add` cho mỗi kết nối mới, nên shutdown phải **đóng listener và chờ vòng Accept thoát** trước khi `wg.Wait()`.

### Câu hỏi nhanh tự kiểm

1. Node.js có concurrent không? Có parallel không?
2. Một chương trình chỉ dùng `atomic` thì có thể có race condition không?
3. Vì sao runtime Go hầu như không bao giờ in "all goroutines are asleep" trong một HTTP server bị deadlock?
4. Khác nhau giữa `semaphore.Weighted` và `errgroup.SetLimit`?
5. Vì sao `kq` trong `breaker.Do` phải có buffer 1?
6. Reconnect 2s cố định trong `mq.go` có vấn đề gì nếu áp dụng cho 100.000 agent?

<details>
<summary>Đáp án</summary>

1. Concurrent có (nhiều kết nối xen kẽ trên event loop), parallel không với JavaScript của bạn (một thread); libuv thread pool và thread của V8 thì chạy song song nhưng ngoài tầm code JS.
2. Có. Mỗi thao tác atomic riêng lẻ đúng, nhưng chuỗi Load rồi Store không atomic, nên kiểu check-then-act vẫn sai. Dùng `CompareAndSwap` hoặc mutex bao cả chuỗi.
3. Vì luôn có goroutine không bị "kẹt" theo nghĩa runtime: netpoller, listener Accept, timer, signal. Deadlock cục bộ giữa vài goroutine sẽ im lặng; phải xem goroutine dump hoặc profile `goroutineleak` (Go 1.27).
4. `Weighted` giới hạn theo trọng số tuỳ ý (ví dụ số byte), acquire chờ có ctx. `SetLimit` giới hạn số goroutine của một errgroup, gắn với việc gom lỗi và huỷ chung.
5. Khi hết Timeout, Do đã trả về và không còn ai nhận từ `kq`. Nếu không có buffer, goroutine của fn gửi kết quả muộn sẽ kẹt mãi (goroutine leak).
6. Mọi agent cùng thử lại đúng nhịp, tạo các đợt sóng đồng bộ đè lên server vừa khởi động (thundering herd, giống livelock). Cần exponential backoff + jitter.
</details>

Nguồn:
- https://go.dev/ref/mem
- https://go.dev/doc/articles/race_detector
- https://go.dev/doc/effective_go#concurrency
- https://go.dev/doc/go1.25
- https://go.dev/doc/go1.27
- https://go.dev/src/sync/waitgroup.go
- https://go.dev/src/internal/sync/mutex.go
- https://go.dev/src/sync/rwmutex.go
- https://go.dev/blog/pipelines
- https://pkg.go.dev/golang.org/x/sync/errgroup
- https://pkg.go.dev/golang.org/x/time/rate
- https://aws.amazon.com/blogs/architecture/exponential-backoff-and-jitter/
- https://grpc.io/docs/guides/retry/

---

## 2. TCP/IP: vòng đời kết nối và các triệu chứng production

Phỏng vấn backend mạng hay xoáy vào vòng đời kết nối TCP và các "triệu chứng" production: TIME_WAIT nhiều ở phía chủ động đóng (thường là client gọi ra ngoài, dẫn tới cạn ephemeral port), CLOSE_WAIT nhiều ở server gần như luôn là **bug ứng dụng không Close()**, và keepalive mặc định của Linux (2 giờ) quá dài cho agent nằm sau NAT.

### 2.1 Bắt tay 3 bước (3-way handshake)

```
Client                                         Server (LISTEN)
  | ---- SYN, seq=x (ISN của client) ---------->  |   kernel tạo entry trong SYN queue
  |      (SYN_SENT)                               |   (SYN_RECEIVED)
  | <--- SYN-ACK, seq=y, ack=x+1 --------------   |
  | ---- ACK, ack=y+1 ------------------------->  |   chuyển sang accept queue
  |      (ESTABLISHED)                            |   (ESTABLISHED), chờ ứng dụng accept()
```

- ISN (initial sequence number) ngẫu nhiên để chống đoán sequence.
- Sau bước 3, kết nối nằm trong **accept queue** của kernel tới khi ứng dụng gọi `accept()` (trong Go là `ln.Accept()`).
- Chi phí: 1 RTT trước khi gửi được byte dữ liệu đầu tiên. TLS 1.3 thêm 1 RTT nữa (mục 6), TLS 1.2 thêm 2 RTT. Vì vậy agent nên giữ kết nối lâu dài, không mở mới cho mỗi lần gửi.

### 2.2 Đóng 4 bước, TIME_WAIT và CLOSE_WAIT

```
Bên chủ động đóng (A)                           Bên bị động (B)
  | ---- FIN ----------------------------------->  |
  |  (FIN_WAIT_1)                                  |  (CLOSE_WAIT)  <- kernel B đã ACK, chờ ỨNG DỤNG B gọi close()
  | <--- ACK ------------------------------------  |
  |  (FIN_WAIT_2)                                  |
  | <--- FIN ------------------------------------  |  ứng dụng B gọi close() => (LAST_ACK)
  | ---- ACK ----------------------------------->  |  (CLOSED)
  |  (TIME_WAIT, chờ 2*MSL)                        |
  |  (CLOSED)                                      |
```

**TIME_WAIT** (ở bên chủ động đóng) tồn tại vì hai lý do (RFC 9293):
1. Nếu ACK cuối bị mất, B gửi lại FIN; A còn trạng thái để ACK lại.
2. Segment trễ của kết nối cũ không bị lẫn vào kết nối mới cùng 4-tuple (IP nguồn, port nguồn, IP đích, port đích).

TIME_WAIT ở **server** thường vô hại (server nghe trên port cố định, không tốn port nguồn), chỉ đáng lo khi server là bên chủ động đóng hàng loạt và bảng kết nối phình to. TIME_WAIT ở **client gọi ra ngoài** mới nguy hiểm: mỗi kết nối chiếm một port nguồn trong lúc chờ, xem 2.6.

Tham số Linux liên quan (tcp(7)):
- `tcp_fin_timeout` mặc định 60s: thời gian chờ FIN cuối ở FIN_WAIT_2 trước khi ép đóng. Man page tự nhận đây "strictly a violation of the TCP specification, but required to prevent denial-of-service attacks".
- `tcp_tw_reuse`: cho phép dùng lại socket TIME_WAIT cho kết nối mới khi an toàn về giao thức. Man page khuyên "should not be changed without advice/request of technical experts". Đừng nói "bật tw_reuse là xong".

**CLOSE_WAIT** nghĩa là: peer đã gửi FIN, kernel của mình đã ACK, nhưng **ứng dụng của mình chưa gọi close()**. Kernel không thể tự rời CLOSE_WAIT. CLOSE_WAIT tăng dần trên một server Go gần như luôn do:
- Quên `resp.Body.Close()` ở `http.Client` gọi service khác: connection của Transport không được trả về pool cũng không được đóng.
- Goroutine xử lý `net.Conn` bị chặn mãi (không deadline, kẹt trên channel hoặc lock) nên không bao giờ tới `defer conn.Close()`.

Cách chẩn đoán:
```bash
# Đếm kết nối theo trạng thái
ss -tan | awk 'NR>1 {print $1}' | sort | uniq -c
# Liệt kê CLOSE_WAIT kèm process
ss -tanp state close-wait
```
Sau đó lấy goroutine dump (pprof) để xem goroutine nào giữ conn. Dự án hiện **chưa** mở endpoint pprof; đây là điều nên thêm (trên cổng nội bộ).

Go 1.27: "HTTP/1 `Response.Body` now automatically drains any unread content upon being closed, up to a conservative limit". Tức là vẫn **phải** `Close()`, Go chỉ đọc nốt phần thừa giúp bạn để tái dùng kết nối.

### 2.3 Keepalive TCP

TCP keepalive: khi kết nối idle đủ lâu, kernel gửi probe (segment rỗng) để kiểm tra peer còn sống.

Mặc định Linux (tcp(7)):

| Tham số | Mặc định | Ý nghĩa |
|---|---|---|
| `tcp_keepalive_time` | 7200s | Idle bao lâu thì bắt đầu probe |
| `tcp_keepalive_intvl` | 75s | Khoảng cách giữa các probe |
| `tcp_keepalive_probes` | 9 | Bao nhiêu probe không trả lời thì coi là chết |

Tổng: 7200 + 9·75 = 7875s, khoảng **2 giờ 11 phút** mới phát hiện kết nối chết. Man page lưu ý "Application or connection-tracking timeouts may be much shorter": NAT và firewall doanh nghiệp thường xoá mapping của kết nối TCP idle sớm hơn nhiều. Hậu quả: agent tưởng kết nối còn, server tưởng kết nối còn, nhưng NAT đã quên, gói tin đầu tiên sau đó rơi vào hư không.

Trong Go (đã kiểm trong mã nguồn Go 1.27.5, `net/dial.go`): khi `Dialer.KeepAlive` hoặc `ListenConfig.KeepAlive` bằng 0, Go bật keepalive với idle **15s**, interval **15s**, count **9**. Từ Go 1.23 có `net.KeepAliveConfig{Enable, Idle, Interval, Count}` để chỉnh từng tham số. Option per-socket tương ứng của Linux: `TCP_KEEPIDLE`, `TCP_KEEPINTVL`, `TCP_KEEPCNT`.

Keepalive TCP không đủ cho agent vì:
- Nó chỉ chạy khi kết nối **idle**. Nếu đang có dữ liệu gửi đi chờ ACK mà peer biến mất, keepalive không giúp; segment được truyền lại theo RTO rất lâu.
- Đi qua L7 load balancer hoặc proxy thì keepalive TCP chỉ kiểm tra chặng tới proxy, không tới backend.

Vì vậy cần thêm: `TCP_USER_TIMEOUT` và **heartbeat tầng ứng dụng** (gRPC keepalive PING, WebSocket ping/pong, hoặc message heartbeat tự định nghĩa).

### 2.4 TCP_USER_TIMEOUT và half-open

`TCP_USER_TIMEOUT` (tcp(7)): thời gian tối đa dữ liệu đã gửi được phép chưa được ACK trước khi kernel đóng kết nối với ETIMEDOUT. Khi dùng cùng SO_KEEPALIVE, nó cũng chi phối quyết định drop của keepalive.

**Half-open connection**: một bên đã mất trạng thái (máy crash, NAT hết hạn mapping, rút cáp) mà bên kia vẫn nghĩ ESTABLISHED. Chỉ phát hiện được khi gửi dữ liệu (nhận RST hoặc timeout) hoặc nhờ keepalive. Với EDR server giữ 100.000 kết nối, half-open không được dọn là rò FD, rò goroutine, rò bộ nhớ, và registry "agent online" báo sai.

Bộ ba dọn half-open: deadline đọc theo chu kỳ heartbeat ở tầng ứng dụng, `TCP_USER_TIMEOUT` cho dữ liệu chờ ACK, keepalive ngắn cho kết nối idle. Code đặt `TCP_USER_TIMEOUT` trong Go ở mục 5.1 (dùng `golang.org/x/sys/unix`, vì package `syscall` chuẩn không có hằng này; đã kiểm khi biên dịch).

### 2.5 Nagle, TCP_NODELAY, delayed ACK

- **Nagle**: gom các write nhỏ lại, chỉ gửi segment nhỏ tiếp theo khi segment trước đã được ACK. Tiết kiệm băng thông cho kiểu gõ phím telnet.
- **Delayed ACK**: phía nhận hoãn ACK một chút để gộp với dữ liệu trả lời.
- Nagle gặp delayed ACK trên giao thức request/response nhỏ thì sinh độ trễ kinh điển cỡ vài chục tới vài trăm ms: bên gửi chờ ACK mới gửi tiếp, bên nhận chờ thêm dữ liệu mới ACK.
- `TCP_NODELAY` tắt Nagle. `TCP_CORK` thì ngược lại, giữ partial frame (trần 200ms) để gửi một lần.

Go **bật NoDelay mặc định** cho TCPConn: doc `(*TCPConn).SetNoDelay` ghi "The default is true (no delay), meaning that data is sent as soon as possible after a Write" (đã kiểm trong mã nguồn Go 1.27.5, `net/tcpsock.go`). Hệ quả: trong Go, nhiều `Write` nhỏ liên tiếp sẽ thành nhiều segment nhỏ. Muốn gom thì tự đệm bằng `bufio.Writer` rồi `Flush`, đừng tắt NoDelay.

### 2.6 Backlog, SYN queue, SYN flood, ephemeral port

**Hai hàng đợi phía server** (tcp(7), listen(2)):
- SYN queue (kết nối nửa mở, chờ ACK cuối): giới hạn bởi `tcp_max_syn_backlog` (mặc định 256, lên 1024 nếu RAM từ 128MB).
- Accept queue (đã ESTABLISHED, chờ `accept()`): giới hạn bởi tham số backlog của `listen()`, bị cắt theo `net.core.somaxconn`.
- Go `net.Listen` trên Linux đọc `/proc/sys/net/core/somaxconn` làm backlog (đã kiểm trong mã nguồn Go 1.27.5, `net/sock_linux.go`). Giá trị mặc định của somaxconn trên kernel mới (4096 từ 5.4) là hiểu biết chung, chưa kiểm lại nguyên văn.
- Accept queue đầy nghĩa là ứng dụng accept không kịp. Trong Go hiếm khi do vòng Accept chậm (nó chỉ spawn goroutine), mà thường do cạn FD (Accept trả `EMFILE`).

**SYN flood và SYN cookies**: kẻ tấn công gửi SYN ồ ạt không hoàn tất bắt tay để làm đầy SYN queue. `tcp_syncookies` mặc định 1: khi SYN queue tràn, kernel mã hoá trạng thái vào ISN của SYN-ACK thay vì lưu entry. Man page gọi đây là "last resort".

**Ephemeral port exhaustion** (phía client gọi ra ngoài): mỗi kết nối outbound chiếm một 4-tuple. Dải port nguồn `net.ipv4.ip_local_port_range` thường là 32768–60999, khoảng 28 nghìn port (hiểu biết chung, chưa kiểm lại nguyên văn). Với **cùng một đích** (một IP:port), client mở-đóng kết nối liên tục, mỗi kết nối nằm TIME_WAIT 60s, sẽ cạn port: lỗi `connect: cannot assign requested address`. Khắc phục:
- Tái dùng kết nối: một `http.Client`/`http.Transport` dùng chung cho cả process.
- Tăng `Transport.MaxIdleConnsPerHost`: mặc định chỉ **2** (`DefaultMaxIdleConnsPerHost = 2`, đã kiểm trong mã nguồn Go 1.27.5). Gọi ES hay service nội bộ với 50 request đồng thời mà để mặc định 2 thì 48 kết nối bị đóng sau mỗi request, sinh TIME_WAIT liên tục.
- Nhiều IP nguồn hoặc nhiều IP đích.

Liên hệ EDR: phía server nhận kết nối của agent **không** tốn ephemeral port (mọi kết nối dùng chung port nghe), giới hạn là FD và bộ nhớ. Nhưng service phía sau (writer ghi vào Kafka/RabbitMQ, ES, ClickHouse) là client gọi ra ngoài, lỗi pool ở đó mới dẫn tới cạn port.

### 2.7 Buffer, MTU và PMTU black hole

- Socket buffer: `tcp_rmem` mặc định 87380 byte, max tới 4MB; `tcp_wmem` mặc định 16KB (tcp(7)). Thông lượng tối đa của một kết nối xấp xỉ window/RTT (bandwidth-delay product).
- MTU Ethernet 1500 thì MSS IPv4 khoảng 1460 byte. Path MTU Discovery dựa vào ICMP "fragmentation needed". Firewall chặn ICMP gây "PMTU black hole": gói nhỏ qua được, gói lớn rơi mất, kết nối treo. Triệu chứng điển hình: TCP handshake xong, nhưng TLS handshake treo ở bước gửi Certificate (gói lớn).
- Go 1.24 release notes nhắc hiện tượng liên quan: bật `X25519MLKEM768` làm ClientHello to hơn, một số "buggy TLS servers that do not handle large records correctly" làm handshake timeout. Khi agent ở mạng doanh nghiệp kêu "kết nối được TCP nhưng TLS timeout", PMTU và middlebox là hai nghi phạm đầu tiên.

### 2.8 UDP khác TCP

| | TCP | UDP |
|---|---|---|
| Kết nối | Có (handshake, trạng thái) | Không |
| Tin cậy, thứ tự | Có (ACK, truyền lại, sequence) | Không đảm bảo |
| Ranh giới message | Không (stream byte, phải tự framing) | Giữ ranh giới datagram |
| Flow/congestion control | Có sẵn | Không (ứng dụng tự lo) |
| Head-of-line blocking | Có: mất một segment thì mọi byte sau phải chờ | Không |
| Dùng cho | HTTP/1.1, HTTP/2, gRPC, DB | DNS, syslog UDP, video, QUIC (HTTP/3) |

QUIC dựng trên UDP để bỏ HOL blocking ở tầng transport (mỗi stream độc lập) và gộp TLS 1.3 vào handshake.

"TCP là stream byte" là ý phỏng vấn hay hỏi: một lần `Write(1000 byte)` bên gửi có thể thành hai lần `Read` (600 + 400) bên nhận, hoặc hai lần Write gộp thành một lần Read. Giao thức tự viết trên TCP **bắt buộc** phải có framing (length-prefix hoặc delimiter), xem code ở 5.1.

### 2.9 DNS

- DNS chạy UDP/53 mặc định, TCP khi trả lời lớn hoặc zone transfer. Các record hay gặp: A, AAAA, CNAME, SRV, TXT. Kết quả được cache theo TTL.
- Go có hai resolver: thuần Go và cgo (dùng thư viện C của hệ thống), chọn bằng `GODEBUG=netdns=go` hoặc `netdns=cgo`.
- Liên hệ EDR: agent nên kết nối theo tên miền (để đổi IP server, failover) nhưng phải chịu được DNS lỗi tạm thời, cache kết quả, và có danh sách endpoint dự phòng. Trên K8s, service nội bộ phân giải qua CoreDNS, DNS chậm có thể làm tăng latency mỗi lần dial mới, thêm lý do để dùng connection pool.
- So với Node: `dns.lookup` của Node chạy trên thread pool libuv (mặc định 4 thread), DNS chậm có thể làm nghẽn cả thao tác file. Go không có vấn đề này theo cùng cách vì resolver thuần Go chạy trên goroutine.

### Câu hỏi nhanh tự kiểm

1. Server Go có 5.000 kết nối CLOSE_WAIT và con số tăng dần. Nghi phạm đầu tiên là gì?
2. Vì sao TIME_WAIT nhiều ở server thường vô hại nhưng ở client gọi ra ngoài lại nguy hiểm?
3. Mặc định Linux mất bao lâu để keepalive phát hiện kết nối chết? Go mặc định đặt idle bao nhiêu?
4. Go bật hay tắt Nagle mặc định? Hệ quả với nhiều lần Write nhỏ?
5. Vì sao giao thức tự viết trên TCP bắt buộc phải có framing?

<details>
<summary>Đáp án</summary>

1. Ứng dụng không gọi Close: quên `resp.Body.Close()` ở outbound http.Client, hoặc goroutine xử lý conn kẹt (không deadline) nên không tới `conn.Close()`. Xác nhận bằng `ss -tanp state close-wait` và goroutine dump.
2. TIME_WAIT nằm ở bên chủ động đóng. Server nghe trên một port cố định nên không tốn port nguồn. Client gọi ra một đích cố định thì mỗi kết nối chiếm một port nguồn trong 60s, mở-đóng liên tục sẽ cạn dải khoảng 28 nghìn port.
3. 7200 + 9·75 giây, khoảng 2 giờ 11 phút. Go đặt idle 15s, interval 15s, count 9 khi KeepAlive = 0 (Go 1.27.5).
4. Go bật NoDelay mặc định, tức tắt Nagle. Nhiều Write nhỏ thành nhiều segment nhỏ; muốn gom thì dùng `bufio.Writer` và `Flush`.
5. TCP là stream byte, không giữ ranh giới message: một Write có thể bị tách thành nhiều Read và ngược lại. Cần length-prefix hoặc delimiter để biết một message kết thúc ở đâu.
</details>

Nguồn:
- https://www.rfc-editor.org/rfc/rfc9293
- https://man7.org/linux/man-pages/man7/tcp.7.html
- https://man7.org/linux/man-pages/man2/listen.2.html
- https://man7.org/linux/man-pages/man7/ip.7.html
- https://pkg.go.dev/net#TCPConn.SetNoDelay
- https://pkg.go.dev/net#KeepAliveConfig
- https://pkg.go.dev/net#hdr-Name_Resolution
- https://pkg.go.dev/net/http
- https://go.googlesource.com/go/+/HEAD/src/net/sock_linux.go
- https://go.dev/doc/go1.24
- https://go.dev/doc/go1.27
- https://www.rfc-editor.org/rfc/rfc768
- https://www.rfc-editor.org/rfc/rfc9000
- https://www.rfc-editor.org/rfc/rfc7323
- https://www.rfc-editor.org/rfc/rfc8899

---

## 3. Mô hình I/O: từ blocking tới epoll, netpoller của Go

Câu hỏi gốc: một server cần phục vụ hàng chục nghìn kết nối, phần lớn thời gian mỗi kết nối chỉ ngồi chờ dữ liệu. Làm sao không tốn một OS thread cho mỗi kết nối đang chờ?

### 3.1 Blocking và non-blocking

- **Blocking I/O**: `read()` trên socket chưa có dữ liệu thì thread ngủ tới khi có. Đơn giản, nhưng mỗi kết nối đang chờ chiếm một thread. Thread OS tốn stack (thường 8MB virtual trên Linux) và chi phí context switch. Đây là mô hình thread-per-connection kiểu cũ, và cũng là mô hình process-per-request của PHP-FPM (mỗi worker xử lý một request, I/O chặn thật, số request đồng thời bằng số worker).
- **Non-blocking I/O**: đặt socket `O_NONBLOCK`, `read()` chưa có dữ liệu thì trả ngay `EAGAIN`. Thread không ngủ, nhưng phải biết **khi nào** nên đọc lại. Hỏi liên tục (busy polling) thì phí CPU. Cần một cơ chế báo "fd nào đã sẵn sàng".

### 3.2 I/O multiplexing: select, poll, epoll

| Cơ chế | Cách làm | Giới hạn |
|---|---|---|
| `select` | Truyền tập fd (bitmap) mỗi lần gọi, kernel quét | FD_SETSIZE 1024; O(n) mỗi lần; phải dựng lại tập fd |
| `poll` | Truyền mảng pollfd | Bỏ giới hạn 1024 nhưng vẫn O(n) quét cả mảng mỗi lần |
| `epoll` (Linux) | Đăng ký fd một lần vào **interest list**; kernel duy trì **ready list** | "scales well to large numbers of watched file descriptors" |

API epoll (epoll(7)): `epoll_create1` tạo instance, `epoll_ctl` (ADD, MOD, DEL) quản lý interest list, `epoll_wait` lấy các fd trong ready list. Chi phí `epoll_wait` tỉ lệ với số fd **sẵn sàng**, không phải số fd đang theo dõi. Đó là lý do epoll giải được C10K.

**Level-triggered (LT) và edge-triggered (ET)** (epoll(7)):
- LT (mặc định): còn dữ liệu chưa đọc thì `epoll_wait` cứ báo mãi. Ngữ nghĩa giống poll, nhưng nhanh hơn.
- ET: chỉ báo khi trạng thái **thay đổi** (có dữ liệu mới tới).
- Ví dụ trong man page: ghi 2KB vào pipe, bên đọc đọc 1KB; với ET, lần `epoll_wait` sau có thể chặn dù còn 1KB, vì không có thay đổi mới.
- Khuyến nghị khi dùng ET: fd phải non-blocking, và chỉ chờ lại sau khi `read`/`write` đã trả `EAGAIN` (đọc cạn).
- `EPOLLONESHOT`: vô hiệu fd sau một sự kiện, phải re-arm bằng `EPOLL_CTL_MOD`. Man page cảnh báo starvation khi drain một fd lớn, gợi ý giữ ready list ở tầng ứng dụng và xử lý round-robin.

**Các nền tảng khác**:
- `kqueue` (BSD, macOS): tương tự epoll, mô hình readiness.
- **IOCP** (Windows): mô hình **completion**: ứng dụng nộp thao tác (đọc vào buffer này), kernel báo khi đã **xong**. Khác epoll/kqueue là báo "đã sẵn sàng để bạn tự đọc". Liên quan EDR: agent Windows viết bằng Go thì runtime dùng IOCP.
- **io_uring** (Linux): hai ring buffer chia sẻ giữa user và kernel (submission queue, completion queue), giảm syscall, mô hình completion, hỗ trợ cả file I/O async thật. Go runtime chuẩn dùng epoll cho netpoller; chưa có nguồn chính thức xác nhận io_uring được dùng trong runtime tại 12/2026, io_uring có qua thư viện bên thứ ba. Khi phỏng vấn nói đúng mức này, đừng khẳng định thêm.

**C10K** (Dan Kegel, 1999): bài toán phục vụ 10.000 client đồng thời trên một máy, so sánh thread-per-connection với event-driven. Lời giải: non-blocking + epoll/kqueue. (C10M, 10 triệu kết nối, là khái niệm phổ biến hướng tới kernel bypass như DPDK, không có tiêu chuẩn chính thức.)

### 3.3 Netpoller của Go: code trông blocking, bên dưới là epoll edge-triggered

Go cho bạn viết code **kiểu blocking**: mỗi kết nối một goroutine, `conn.Read(buf)` trông như chặn. Bên dưới, runtime biến nó thành non-blocking + epoll:

1. Khi tạo socket, runtime đặt fd non-blocking và **đăng ký một lần** với epoll ở chế độ edge-triggered. Trong `runtime/netpoll_epoll.go`:
   ```go
   ev.Events = linux.EPOLLIN | linux.EPOLLOUT | linux.EPOLLRDHUP | linux.EPOLLET
   ```
   (dòng 66 trong Go 1.27.5, đã kiểm trong mã nguồn.)
2. `conn.Read` gọi `read()`. Có dữ liệu thì trả ngay. Gặp `EAGAIN` thì runtime **park** goroutine trên `pollDesc` của fd (`netpollblock`). G rời M; M (OS thread) quay sang chạy goroutine khác. Không thread nào bị chặn.
3. Scheduler gọi `netpoll` ở nhiều chỗ: `findRunnable` gọi `netpoll(0)` không chặn khi tìm việc, và trước khi ngủ thì gọi `netpoll(delay)` để "block until new work is available"; `sysmon` cũng gọi `netpoll(0)`. `netpoll(delay)`: delay < 0 chặn vô hạn, = 0 chỉ hỏi không chặn, > 0 chặn tối đa ngần ấy nano giây; bên trong là `linux.EpollWait(...)`.
4. Khi epoll báo fd sẵn sàng, runtime đưa G trở lại run queue (`netpollready`). G chạy tiếp, gọi lại `read()` và lần này có dữ liệu.

Vì đăng ký ET một lần, runtime không phải gọi `epoll_ctl` mỗi lần đọc; nó luôn đọc tới `EAGAIN` rồi mới park, đúng khuyến nghị của epoll(7).

```mermaid
sequenceDiagram
    participant G as Goroutine (handler conn)
    participant RT as Runtime / Scheduler
    participant EP as epoll (kernel)
    G->>RT: conn.Read(buf)
    RT->>EP: read(fd) => EAGAIN
    RT->>RT: park G trên pollDesc, M chạy G khác
    EP-->>RT: epoll_wait trả fd sẵn sàng (trong findRunnable / sysmon)
    RT->>RT: netpollready: đưa G vào run queue
    RT->>G: G chạy tiếp, read(fd) => có dữ liệu
```

Các backend netpoller theo OS: `netpoll_epoll.go` (Linux), `netpoll_kqueue.go` (BSD/macOS), `netpoll_windows.go` (IOCP), event ports (Solaris).

Lưu ý quan trọng: netpoller chỉ áp dụng cho **mạng** (và pipe/một số fd pollable). File thường trên đĩa là syscall chặn thật: M bị chiếm, nhưng `sysmon` lấy lại P (handoff) nếu M kẹt trong syscall quá một tick (ít nhất 20µs), để các goroutine khác vẫn chạy. Nhiều file I/O hoặc cgo song song có thể làm số thread tăng.

### 3.4 So với Node.js (libuv) và PHP-FPM

| | Go | Node.js | PHP-FPM |
|---|---|---|---|
| Đơn vị xử lý | Goroutine (stack khởi đầu 2KB, tự lớn) | Callback/Promise trên một event loop | Process worker |
| I/O mạng | Netpoller (epoll/kqueue/IOCP), ẩn sau API đồng bộ | libuv dùng epoll/kqueue/IOCP, API bất đồng bộ (callback, async/await) | Chặn thật |
| File, DNS | Syscall chặn, P được handoff | Thread pool libuv (mặc định 4, `UV_THREADPOOL_SIZE` tối đa 1024) | Chặn thật |
| Dùng nhiều core | Có, GOMAXPROCS P song song | JS một thread; muốn nhiều core thì cluster/worker_threads | Nhiều process |
| CPU-bound | Chiếm một P, preempt sau 10ms, request khác vẫn chạy | Chặn cả event loop, mọi request chờ | Chỉ chặn worker đó |
| Kết nối lâu dài (agent) | Rất hợp: goroutine rẻ | Hợp với I/O thuần, cẩn thận CPU | Không hợp (mỗi kết nối giữ một process) |

Câu trả lời cho câu "vì sao Node một luồng mà nhanh": JavaScript chạy một thread, nhưng I/O không chạy trên thread đó; socket giao cho epoll, file/DNS/crypto nặng giao cho thread pool. Thread JS chỉ điều phối các callback ngắn, không tốn bộ nhớ và context switch của mô hình thread-per-request. Nhanh cho I/O-bound, không nhanh cho CPU-bound. Go dùng **cùng loại cơ chế OS** nhưng ẩn sau code tuần tự và chạy trên mọi core. Chi tiết event loop (các phase timers, poll, check, microtask) xem [So sánh Go, Node, PHP](03-so-sanh-go-node-php.md).

Event loop của libuv tóm tắt: timers, pending callbacks, idle/prepare, **poll** (lấy sự kiện I/O mới, chạy phần lớn callback I/O, Node chặn ở đây khi phù hợp), check (`setImmediate`), close callbacks.

### 3.5 Chi phí mỗi kết nối trong Go (định tính)

Một kết nối agent qua TLS + HTTP/2 (gRPC) trong Go tốn:
- Stack goroutine: khởi đầu 2KB (`stackMin = 2048`), lớn lên khi cần. Một kết nối gRPC thường có nhiều hơn một goroutine (đọc frame, ghi, handler stream).
- Buffer đọc/ghi ở tầng HTTP (net/http dùng bufio cỡ 4KB đọc + 4KB ghi; gRPC/HTTP2 có buffer riêng).
- Trạng thái và buffer record của TLS.
- Socket buffer trong kernel (`tcp_rmem`, `tcp_wmem`).

Cộng lại cỡ vài chục KB mỗi kết nối là ước lượng định tính trong research notes, **không có số đo chính thức**. 100.000 kết nối có thể tới vài GB. Khi phỏng vấn, nói: "em ước lượng cỡ chục KB mỗi kết nối, nhưng con số thật phải load test (ví dụ ghz hoặc k6 với xk6-grpc) trên đúng cấu hình TLS và gRPC". Các thư viện kiểu gnet/evio bỏ goroutine-per-connection (event loop thuần) để giảm bộ nhớ, đổi lại code callback; chỉ đáng cân nhắc khi số đo cho thấy bộ nhớ là nút thắt.

### Câu hỏi nhanh tự kiểm

1. Vì sao epoll scale tốt hơn select/poll với 100.000 fd?
2. Edge-triggered khác level-triggered thế nào? Vì sao dùng ET thì phải đọc tới EAGAIN?
3. Khi goroutine gọi `conn.Read` mà chưa có dữ liệu, OS thread làm gì?
4. Goroutine đọc file trên đĩa có bị netpoller xử lý không?
5. IOCP khác epoll ở mô hình nào?

<details>
<summary>Đáp án</summary>

1. select/poll phải truyền và quét toàn bộ tập fd mỗi lần gọi (O(n)), select còn giới hạn 1024. epoll đăng ký fd một lần, kernel duy trì ready list, `epoll_wait` chỉ trả fd sẵn sàng.
2. LT báo mãi khi còn dữ liệu; ET chỉ báo khi có thay đổi. Nếu không đọc cạn, phần dữ liệu còn lại không sinh sự kiện mới, `epoll_wait` có thể chặn mãi dù vẫn còn dữ liệu.
3. Runtime gặp EAGAIN, park goroutine trên pollDesc; M đi chạy goroutine khác. Khi epoll báo sẵn sàng, goroutine được đưa lại run queue.
4. Không. File thường là syscall chặn thật; M bị chiếm, P được sysmon handoff sang M khác.
5. epoll là readiness (báo fd sẵn sàng, ứng dụng tự đọc); IOCP là completion (nộp thao tác, kernel báo khi đã xong).
</details>

Nguồn:
- https://man7.org/linux/man-pages/man7/epoll.7.html
- https://man7.org/linux/man-pages/man2/select.2.html
- https://man7.org/linux/man-pages/man2/poll.2.html
- https://man7.org/linux/man-pages/man7/io_uring.7.html
- https://learn.microsoft.com/en-us/windows/win32/fileio/i-o-completion-ports
- http://www.kegel.com/c10k.html
- https://go.googlesource.com/go/+/HEAD/src/runtime/netpoll_epoll.go
- https://go.googlesource.com/go/+/HEAD/src/runtime/netpoll.go
- https://go.dev/src/runtime/proc.go
- https://go.dev/src/runtime/stack.go
- https://nodejs.org/en/learn/asynchronous-work/event-loop-timers-and-nexttick
- https://nodejs.org/en/learn/asynchronous-work/dont-block-the-event-loop
- https://docs.libuv.org/en/v1.x/threadpool.html

---

## 4. HTTP/1.1, HTTP/2, HTTP/3, WebSocket, SSE, long polling

### 4.1 So sánh ba phiên bản HTTP

| | HTTP/1.1 | HTTP/2 | HTTP/3 |
|---|---|---|---|
| Transport | TCP | TCP; trình duyệt chỉ dùng qua TLS (chọn bằng ALPN "h2"), dạng không mã hoá chỉ dùng nội bộ | QUIC trên UDP, TLS 1.3 tích hợp |
| Định dạng | Text | Frame nhị phân (header frame 9 byte: DATA, HEADERS, SETTINGS, WINDOW_UPDATE, PING, GOAWAY, RST_STREAM...) | Frame nhị phân trên stream QUIC |
| Song song trên một kết nối | Không (một request chờ một response; pipelining gần như chết) | Nhiều stream ghép kênh (multiplex) | Nhiều stream độc lập ở tầng transport |
| Nén header | Không | HPACK (bảng tĩnh + bảng động + Huffman) | QPACK |
| HOL blocking | Tầng ứng dụng (response phải theo thứ tự) | Tầng TCP (mất một gói thì mọi stream chờ) | Không ở tầng transport |
| Flow control | Chỉ của TCP | Theo stream và theo kết nối (WINDOW_UPDATE, cửa sổ khởi đầu 65.535 byte) | Của QUIC, theo stream |
| Đổi mạng (Wi-Fi sang 4G) | Kết nối mới | Kết nối mới | Connection migration bằng connection ID |

Chi tiết:
- **HTTP/1.1** (RFC 9112): keep-alive mặc định, một kết nối tái dùng cho nhiều request **tuần tự**. Pipelining cho gửi nhiều request liên tiếp nhưng response phải theo đúng thứ tự, nên một response chậm chặn mọi response sau (HOL blocking tầng ứng dụng). Trình duyệt vì vậy mở khoảng 6 kết nối mỗi host.
- **HTTP/2** (RFC 9113): một kết nối TCP, nhiều stream song song. HPACK (RFC 7541) nén header lặp lại (cookie, authorization). Flow control bằng WINDOW_UPDATE ở hai cấp: bên nhận chậm thì cửa sổ cạn, bên gửi phải dừng. Đây là **backpressure tự nhiên** mà gRPC thừa hưởng. Nhưng TCP vẫn là một stream byte có thứ tự: mất một gói thì mọi stream chờ truyền lại (HOL tầng TCP). Chi tiết frame header 9 byte và cửa sổ 65.535 byte là kiến thức chuẩn, chưa kiểm lại nguyên văn RFC.
- **HTTP/2 Rapid Reset** (CVE-2023-44487): client mở stream rồi gửi RST_STREAM ngay, lặp lại rất nhanh để server tốn công dựng rồi huỷ handler. Go đã vá bằng giới hạn số handler đồng thời (Go issue 63417). Bài học: server nhận kết nối từ ngoài phải giới hạn concurrency cả ở tầng stream.
- **HTTP/3** (RFC 9114): HTTP trên QUIC (RFC 9000). Stream độc lập, handshake QUIC gộp TLS 1.3 nên kết nối mới nhanh, connection migration. Go stdlib có QUIC API trong `crypto/tls` (`QUICConn`); HTTP/3 server thường dùng thư viện quic-go. Một điểm trừ thực tế: nhiều mạng doanh nghiệp chặn UDP/443.

Thay đổi HTTP/2 trong Go theo phiên bản:
- Go 1.24: cấu hình HTTP/2 không mã hoá kiểu "prior knowledge" (RFC 9113 §3.3), `Upgrade: h2c` không hỗ trợ; thêm `Server.Protocols`, `Transport.Protocols` và field `HTTP2`.
- Go 1.26: `HTTP2Config.StrictMaxConcurrentRequests`.
- Go 1.27: server HTTP/2 nhận tín hiệu ưu tiên RFC 9218 (tắt bằng `Server.DisableClientPriority`), thêm `Server.MaxHeaderValueCount`.

### 4.2 WebSocket, SSE, long polling

- **Long polling**: client gửi request, server giữ tới khi có dữ liệu hoặc hết hạn, client gửi lại ngay. Đi qua mọi proxy, nhưng mỗi tin nhắn tốn một vòng request, độ trễ và overhead cao.
- **Server-Sent Events (SSE)**: một chiều server tới client qua `Content-Type: text/event-stream`, trình duyệt tự reconnect và gửi `Last-Event-ID`. Đơn giản, chạy trên HTTP thường, nhưng chỉ một chiều.
- **WebSocket** (RFC 6455): bắt đầu bằng HTTP/1.1 `Upgrade: websocket` với `Sec-WebSocket-Key`/`Sec-WebSocket-Accept`, sau đó là kênh full-duplex gồm frame text, binary, ping, pong, close; frame từ client tới server bắt buộc masking. WebSocket qua HTTP/2 dùng extended CONNECT (RFC 8441).

Lưu ý Go: `http.Server.Shutdown` **không** đóng cũng không chờ kết nối đã hijack (WebSocket). Phải tự theo dõi các kết nối này và dùng `RegisterOnShutdown` để báo chúng đóng.

Liên hệ dự án: SP6 realtime dự định tự viết Engine.IO/Socket.IO ([ADR 003](../adr/003-realtime-engineio-tu-viet.md)), hiện mới có spike. Socket.IO là long polling rồi nâng cấp lên WebSocket, có heartbeat ping/pong. Probe P4 (Socket.IO redis-adapter) còn mở trước SP6.

### 4.3 Ý nghĩa cho agent EDR nằm sau proxy và NAT

Agent EDR chạy trong mạng doanh nghiệp: sau NAT, sau firewall chỉ mở outbound 443, đôi khi sau proxy HTTP bắt buộc, có khi proxy còn làm **TLS interception** (giải mã rồi mã hoá lại bằng CA của doanh nghiệp).

Hệ quả thiết kế:
- **Agent chủ động kết nối ra ngoài** (outbound), server không bao giờ kết nối vào agent. Không cần mở port trên endpoint.
- Cần **kênh hai chiều lâu dài** để server đẩy lệnh xuống ngay (cô lập máy, kill process) thay vì đợi agent polling. Ứng viên: gRPC bidi stream trên HTTP/2, hoặc WebSocket.
- **Heartbeat** chu kỳ ngắn hơn timeout idle của NAT/proxy (cỡ 30 giây tới 2 phút là con số hay dùng, phụ thuộc môi trường) để giữ mapping và phát hiện kết nối chết.
- Proxy chỉ hiểu HTTP/1.1 có thể chặn HTTP/2, khi đó WebSocket (đi qua `Upgrade` của HTTP/1.1, hoặc CONNECT) dễ lọt hơn.
- **TLS interception phá mTLS**: proxy không có private key của agent nên không thể trình cert client của agent cho server. Giải pháp là cấu hình bypass cho domain của EDR server, hoặc agent hỗ trợ đi qua proxy bằng HTTP CONNECT (tunnel TCP, TLS vẫn end-to-end). Agent cũng nên **pin** CA của server để không bị CA của proxy đánh lừa.
- UDP thường bị chặn, nên HTTP/3/QUIC không phải lựa chọn mặc định cho agent.

### Câu hỏi nhanh tự kiểm

1. HTTP/2 giải quyết HOL blocking ở tầng nào và còn bị ở tầng nào?
2. HPACK nén cái gì, vì sao có ích với gRPC?
3. Vì sao flow control của HTTP/2 là backpressure?
4. `http.Server.Shutdown` xử lý kết nối WebSocket thế nào?
5. Proxy doanh nghiệp làm TLS interception ảnh hưởng gì tới mTLS của agent?

<details>
<summary>Đáp án</summary>

1. Giải quyết ở tầng ứng dụng (nhiều stream song song, không phải chờ theo thứ tự), vẫn bị ở tầng TCP (mất một gói thì mọi stream chờ truyền lại). HTTP/3 trên QUIC mới bỏ được.
2. Nén header, đặc biệt header lặp lại giữa các request trên cùng kết nối (bảng động). gRPC gửi nhiều RPC trên một kết nối với header giống nhau, nên tiết kiệm đáng kể.
3. Bên nhận chỉ cấp thêm cửa sổ (WINDOW_UPDATE) khi đã tiêu thụ dữ liệu. Nhận chậm thì cửa sổ cạn và bên gửi phải dừng, áp lực lan ngược về nguồn.
4. Không đóng, không chờ; kết nối hijack nằm ngoài quản lý của server. Phải tự theo dõi và dùng `RegisterOnShutdown`.
5. Proxy không có private key của agent nên không thể chuyển tiếp xác thực client; mTLS thất bại. Cần bypass hoặc tunnel CONNECT, và agent nên pin CA server.
</details>

Nguồn:
- https://www.rfc-editor.org/rfc/rfc9112#section-9.3
- https://www.rfc-editor.org/rfc/rfc9113
- https://www.rfc-editor.org/rfc/rfc7541
- https://www.rfc-editor.org/rfc/rfc9114
- https://www.rfc-editor.org/rfc/rfc9000
- https://www.rfc-editor.org/rfc/rfc9204
- https://www.rfc-editor.org/rfc/rfc6455
- https://www.rfc-editor.org/rfc/rfc8441
- https://html.spec.whatwg.org/multipage/server-sent-events.html
- https://github.com/golang/go/issues/63417
- https://pkg.go.dev/net/http#Server.Shutdown
- https://go.dev/doc/go1.24
- https://go.dev/doc/go1.26
- https://go.dev/doc/go1.27

---

## 5. Go net và net/http thực chiến

### 5.1 Raw TCP server: goroutine mỗi kết nối, framing, deadline, giới hạn, shutdown

Nếu EDR server dùng giao thức tự viết trên TCP (hoặc để hiểu gRPC làm gì thay mình), đây là khung đầy đủ. Code dưới đây đã biên dịch và `go vet` sạch với Go 1.27.5 (cần `golang.org/x/sys/unix` cho `TCP_USER_TIMEOUT`).

Những điểm thiết kế:
- **Framing length-prefix**: 4 byte độ dài big-endian rồi tới payload; có **trần kích thước frame** để client gửi độ dài 4GB không làm server cấp phát 4GB.
- **Deadline đọc gia hạn trước mỗi lần đọc**: deadline trong Go là mốc **tuyệt đối**, không tự reset khi có dữ liệu ("deadlines are not timeouts", bài Cloudflare). Gia hạn mỗi vòng thì nó thành idle timeout.
- **Giới hạn số kết nối** bằng semaphore; vượt thì đóng ngay (load shedding ở tầng kết nối).
- **Backoff khi Accept lỗi tạm thời** (ví dụ `EMFILE` hết FD), không lặp nóng 100% CPU.
- **Keepalive và TCP_USER_TIMEOUT** cấu hình ở `ListenConfig`.
- **Shutdown đúng thứ tự**: đóng listener, **chờ vòng Accept thoát** (để không còn `wg.Add` nào sau khi bắt đầu `Wait`, đúng luật WaitGroup ở mục 1.6), đánh thức các goroutine đang chờ đọc bằng `SetReadDeadline(time.Now())`, chờ có hạn, hết hạn thì đóng cứng.

```go
package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const maxFrame = 1 << 20 // 1 MiB: trần cho một message

// readFrame đọc [4 byte độ dài big-endian][payload].
// io.ReadFull vì một lần Read có thể trả ít hơn số byte cần (TCP là stream byte).
func readFrame(r *bufio.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > maxFrame {
		return nil, fmt.Errorf("frame %d byte vượt giới hạn %d", n, maxFrame)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeFrame(w io.Writer, p []byte) error {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(p)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(p)
	return err
}

type server struct {
	ln        net.Listener
	serveDone chan struct{} // đóng khi vòng Accept đã thoát
	wg        sync.WaitGroup
	mu        sync.Mutex
	conns     map[net.Conn]struct{}
	sem       chan struct{} // giới hạn số kết nối đồng thời
}

func (s *server) serve(ctx context.Context) error {
	defer close(s.serveDone)
	var tempDelay time.Duration
	for {
		c, err := s.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil // listener đã đóng khi shutdown
			}
			// Lỗi tạm thời (EMFILE...): lùi dần, tránh vòng lặp nóng.
			if tempDelay == 0 {
				tempDelay = 5 * time.Millisecond
			} else {
				tempDelay = min(2*tempDelay, time.Second)
			}
			slog.Warn("accept lỗi, thử lại", "err", err, "sau", tempDelay)
			time.Sleep(tempDelay)
			continue
		}
		tempDelay = 0
		select {
		case s.sem <- struct{}{}:
		default:
			_ = c.Close() // quá tải: đóng ngay thay vì nhận rồi phục vụ tệ
			continue
		}
		s.track(c, true)
		s.wg.Add(1) // trong vòng Accept, trước khi go: không race với Wait (xem shutdown)
		go func() {
			defer s.wg.Done()
			defer func() { <-s.sem }()
			defer s.track(c, false)
			defer c.Close()
			s.handle(ctx, c)
		}()
	}
}

func (s *server) track(c net.Conn, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		s.conns[c] = struct{}{}
	} else {
		delete(s.conns, c)
	}
}

func (s *server) handle(ctx context.Context, c net.Conn) {
	br := bufio.NewReaderSize(c, 4096)
	for {
		if ctx.Err() != nil {
			return
		}
		// Deadline tuyệt đối: gia hạn trước MỖI lần đọc => idle timeout 90s.
		_ = c.SetReadDeadline(time.Now().Add(90 * time.Second))
		msg, err := readFrame(br) // trông như chặn; thực tế goroutine park trên netpoller
		if err != nil {
			var ne net.Error
			switch {
			case errors.Is(err, io.EOF):
				// peer đóng bình thường
			case errors.As(err, &ne) && ne.Timeout():
				slog.Info("đóng kết nối idle", "remote", c.RemoteAddr())
			default:
				slog.Warn("đọc frame lỗi", "err", err)
			}
			return
		}
		_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second)) // peer không đọc thì không kẹt mãi
		if err := writeFrame(c, msg); err != nil {               // echo, thay bằng xử lý thật
			return
		}
	}
}

func (s *server) shutdown(ctx context.Context) {
	_ = s.ln.Close() // 1. ngừng nhận kết nối mới
	<-s.serveDone    // 2. chắc chắn không còn wg.Add nào sau điểm này
	s.mu.Lock()
	for c := range s.conns {
		_ = c.SetReadDeadline(time.Now()) // 3. đánh thức goroutine đang chờ đọc
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select { // 4. chờ có hạn
	case <-done:
	case <-ctx.Done():
		s.mu.Lock()
		for c := range s.conns {
			_ = c.Close() // 5. hết hạn: đóng cứng
		}
		s.mu.Unlock()
	}
}

func main() {
	lc := net.ListenConfig{
		KeepAliveConfig: net.KeepAliveConfig{ // Go 1.23+
			Enable:   true,
			Idle:     30 * time.Second,
			Interval: 10 * time.Second,
			Count:    3,
		},
		Control: func(network, address string, rc syscall.RawConn) error {
			var serr error
			err := rc.Control(func(fd uintptr) {
				// Dữ liệu đã gửi mà 60s không được ACK thì kernel đóng kết nối (Linux).
				// Socket chấp nhận kế thừa option này từ listener.
				serr = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, 60_000) // ms
			})
			if err != nil {
				return err
			}
			return serr
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	ln, err := lc.Listen(ctx, "tcp", ":9000")
	if err != nil {
		slog.Error("listen", "err", err)
		os.Exit(1)
	}
	s := &server{ln: ln, serveDone: make(chan struct{}),
		conns: map[net.Conn]struct{}{}, sem: make(chan struct{}, 10000)}
	go func() {
		if err := s.serve(ctx); err != nil {
			slog.Error("serve", "err", err)
		}
	}()
	<-ctx.Done()
	shCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s.shutdown(shCtx)
}
```

Việc socket chấp nhận (accepted socket) kế thừa `TCP_USER_TIMEOUT` từ listener là hành vi của Linux theo hiểu biết chung, chưa kiểm lại nguyên văn; nếu cần chắc chắn, đặt option trên từng `*net.TCPConn` sau Accept qua `SyscallConn()`.

Code này còn thiếu những thứ một giao thức agent thật cần: TLS (bọc listener bằng `tls.NewListener`, mục 8), version trong frame, heartbeat, ACK, multiplex nhiều loại message. Đó chính là những thứ gRPC cho sẵn, xem bảng chọn giao thức ở mục 9.

### 5.2 Timeout của `http.Server`

Zero value của `http.Server` **không có timeout nào**. Các hàm cấp package `http.ListenAndServe` không cho đặt timeout nên không an toàn cho server public.

| Field | Tính từ đâu tới đâu | Giá trị 0 nghĩa là | Chống gì |
|---|---|---|---|
| `ReadHeaderTimeout` | Từ lúc bắt đầu đọc request tới hết header | Dùng `ReadTimeout`; nếu cả hai 0 thì không timeout | Slowloris (nhỏ giọt header) |
| `ReadTimeout` | Từ Accept tới đọc xong body (nếu handler không đọc body thì tới hết header) | Không timeout | Client gửi body chậm |
| `WriteTimeout` | Thường từ hết header request tới hết ghi response; reset khi đọc header request mới. Với HTTPS, write deadline đặt ngay sau Accept nên **bao cả TLS handshake** (theo bài Cloudflare 2016) | Không timeout | Client đọc chậm, handler treo |
| `IdleTimeout` | Thời gian chờ request kế tiếp trên kết nối keep-alive | Dùng `ReadTimeout`; cả hai 0 thì không timeout | Kết nối idle chiếm FD |
| `MaxHeaderBytes` | Kích thước header tối đa | `DefaultMaxHeaderBytes` = 1 MB | Header khổng lồ |

Doc của `WriteTimeout` ghi nó "does not let Handlers make decisions on a per-request basis": một giá trị cho cả server. Vấn đề: endpoint streaming (SSE, tải file lớn, stream dài) không thể sống chung với WriteTimeout ngắn. Lời giải từ Go 1.20: `http.ResponseController` cho phép đặt deadline **theo request** (`SetReadDeadline`, `SetWriteDeadline`) và `Flush`.

```go
// SSE: gia hạn write deadline cho từng lần ghi thay vì tắt WriteTimeout cho cả server.
func streamEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		if err := rc.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil {
			return
		}
		if _, err := io.WriteString(w, "event: ping\ndata: {}\n\n"); err != nil {
			return
		}
		if err := rc.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done(): // client ngắt
			return
		case <-t.C:
		}
	}
}
```

Một cấu hình hợp lý cho API thông thường (con số minh hoạ, phải chỉnh theo hệ thống):

```go
srv := &http.Server{
	Addr:              ":8080",
	Handler:           mux,
	ReadHeaderTimeout: 5 * time.Second,
	ReadTimeout:       30 * time.Second,
	WriteTimeout:      30 * time.Second,
	IdleTimeout:       120 * time.Second,
	MaxHeaderBytes:    64 << 10,
}
```

**Lựa chọn của dự án** ([cmd/api/main.go](../../cmd/api/main.go) dòng 157–179, hàm `serverAPI` dòng 172):

```go
const hanDocRequest = 300 * time.Second // = server.requestTimeout mặc định của Node >= 18

func serverAPI(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       hanDocRequest,
	}
}
```

Lý do theo comment trong code (dòng 157–171):
- `ReadHeaderTimeout: 10s` chặn Slowloris: không có nó, một client mở kết nối rồi nhỏ giọt header mãi sẽ giữ một goroutine và một slot kết nối vô thời hạn. 10s rộng so với mọi client thật nhưng hữu hạn.
- `ReadTimeout = 300s` để **khớp hành vi Node** (`server.requestTimeout` mặc định 300s từ Node 18). Package `jsbody` đọc thân trong handler, nên thiếu hạn này thì các ca như gzip member rỗng nối tiếp, hoặc client gửi chậm, giữ goroutine vô hạn; Node cắt ở mốc 300s (spec SP2 §18 mục 10). Mục tiêu migrate là hành vi y hệt, nên không đặt ngắn hơn.
- Không đặt `WriteTimeout`, `IdleTimeout`. IdleTimeout = 0 thì net/http dùng ReadTimeout cho kết nối keep-alive rảnh, tức kết nối rảnh bị đóng sau 300s. Comment ghi là vô hại vì shadowproxy giữ kết nối rảnh 90s, Node `keepAliveTimeout` 5s.
- `cmd/shadowproxy/main.go` dòng 104: `ReadHeaderTimeout: 10 * time.Second`. Comment dòng 99 nhấn mạnh ở proxy còn quan trọng hơn ở api, vì proxy là cửa ngõ.

Nếu bị hỏi "WriteTimeout không đặt có rủi ro gì": handler treo hoặc client đọc response rất chậm sẽ giữ goroutine lâu. Trong dự án, handler có ctx với deadline từ các tầng dưới (pg, Redis), và api đứng sau shadowproxy. Với EDR có stream dài, em không đặt WriteTimeout cấp server mà dùng `ResponseController` theo từng message, còn với gRPC thì dùng keepalive và `MaxConnectionAge`.

### 5.3 `http.Client` và Transport

Zero value của `http.Client` cũng **không có timeout**; `http.Get` dùng DefaultClient không timeout, có thể treo vĩnh viễn.

Các lớp timeout phía client:

| Field | Phạm vi |
|---|---|
| `Client.Timeout` | Toàn bộ exchange: dial, TLS, redirect, tới hết đọc body |
| `net.Dialer.Timeout` | Thiết lập TCP |
| `Transport.TLSHandshakeTimeout` | TLS handshake |
| `Transport.ResponseHeaderTimeout` | Từ khi gửi xong request tới khi nhận header response |
| `Transport.ExpectContinueTimeout` | Chờ `100 Continue` |
| `Transport.IdleConnTimeout` | Kết nối idle trong pool sống bao lâu |
| ctx deadline (`NewRequestWithContext`) | Theo từng request, lan từ request gốc |

Quy tắc:
- **Một Client/Transport dùng chung cho cả process.** Doc: "Clients should be reused instead of created as needed. Clients are safe for concurrent use by multiple goroutines"; "Transports should be reused instead of created as needed". Tạo Transport mới mỗi request phá pool, gây TIME_WAIT và cạn port.
- **Tăng `MaxIdleConnsPerHost`** khi gọi nhiều tới một host (mặc định 2).
- **Luôn `defer resp.Body.Close()`** và đọc cạn (có giới hạn) nếu không dùng hết, để kết nối HTTP/1.x quay về pool. Go 1.27 tự xả một phần khi Close, nhưng vẫn phải Close.
- **Giới hạn kích thước body đọc vào** bằng `io.LimitReader`, không `io.ReadAll` vô hạn với dữ liệu từ ngoài.

```go
var client = &http.Client{
	Timeout: 10 * time.Second, // trần tổng
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   3 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   50, // mặc định 2
		MaxConnsPerHost:       100, // trần cứng số kết nối tới một host
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true, // cần khi tự đặt DialContext/TLS mà vẫn muốn HTTP/2
	},
}

// Ví dụ: tra threat intel bên ngoài, deadline lan từ request gốc và bị cắt còn 2s.
func lookupThreatIntel(ctx context.Context, rawURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // xả để tái dùng kết nối
		return nil, fmt.Errorf("threat intel trả %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // trần 1 MiB
}
```

Go 1.26 thêm `Transport.NewClientConn` để tự quản lý kết nối khi cần kiểm soát sâu hơn.

### 5.4 Context propagation

- Context mang **deadline, tín hiệu huỷ, và giá trị theo phạm vi request** qua ranh giới API. Huỷ lan từ cha xuống con, không lan ngược.
- Quy tắc: ctx là tham số đầu tiên; không lưu ctx trong struct; không truyền nil; `defer cancel()`; value chỉ cho dữ liệu request-scoped (trace id, user id), không dùng thay tham số.
- Trong handler: `r.Context()` bị huỷ khi client ngắt kết nối hoặc khi `ServeHTTP` trả về. Truyền nó xuống pgx, go-redis, http.Client: client bỏ đi thì truy vấn DB cũng dừng.
- Việc phải chạy tiếp sau khi request xong (ghi audit, search_log, mirror): `context.WithoutCancel(r.Context())` giữ value (correlation id) nhưng tách huỷ, **luôn** bọc thêm `WithTimeout`. Dự án làm đúng như vậy ở `search_log.go` dòng 102 và `proxy.go` dòng 465 + 544.
- Go 1.20/1.21 có `WithCancelCause`/`Cause` để biết **vì sao** bị huỷ (mục 9 dùng để phân biệt "agent bị thu hồi" với "client ngắt"), `AfterFunc` để chạy callback khi huỷ. Go 1.26: `signal.NotifyContext` ghi signal nhận được vào cause.
- So với Node: không có cơ chế huỷ chuẩn xuyên suốt, `AbortController` phải tự truyền và nhiều thư viện không nhận. Trong Go, gần như mọi driver đều nhận ctx.

### 5.5 Graceful shutdown

`Server.Shutdown(ctx)`: đóng mọi listener, đóng kết nối idle, rồi chờ các kết nối đang xử lý quay về idle để đóng; trả lỗi của ctx nếu hết hạn. `ListenAndServe` trả **ngay** `ErrServerClosed` khi Shutdown bắt đầu, nên main phải chờ Shutdown xong chứ không thoát luôn. Kết nối hijack (WebSocket) không được chờ.

Khung chuẩn (đã có trong dự án, `cmd/api/main.go` dòng 138–154):

```go
sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
defer stop()

errCh := make(chan error, 1)
go func() {
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		errCh <- err
	}
}()

select {
case err := <-errCh:
	return err
case <-sigCtx.Done():
	return sd.Run(context.Background(), "SIGTERM") // 3 pha, pha 1 gọi srv.Shutdown
}
```

Trên K8s, thứ tự đúng là: nhận SIGTERM (sau preStop), readiness chuyển 503 để LB ngừng gửi, ngừng nhận việc mới, drain việc đang bay, đóng tài nguyên, tất cả nằm trong `terminationGracePeriodSeconds`. Dự án có đủ các mảnh: `lifecycle/readiness.go`, `lifecycle/drain.go`, `middleware/drain.go`, `lifecycle/shutdown.go`.

Với server giữ kết nối agent lâu dài, graceful shutdown khó hơn: không thể "chờ request xong" vì stream không bao giờ xong. Cách làm: ngừng nhận kết nối mới, gửi tín hiệu cho agent chuyển sang replica khác (với gRPC là GOAWAY qua `GracefulStop`, hoặc một message "reconnect" tự định nghĩa), đợi một khoảng có hạn, rồi đóng cứng. Agent reconnect với jitter để không dồn vào replica còn lại cùng lúc.

### 5.6 `httputil.ReverseProxy`

Các điểm mở rộng: `Rewrite` (thay `Director`, vốn **deprecated từ Go 1.26**), `Transport`, `ModifyResponse`, `ErrorHandler`, `FlushInterval` (cho streaming).

```go
func newProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)  // đặt scheme/host đích
			pr.SetXForwarded() // X-Forwarded-For/Host/Proto
		},
		Transport: client.Transport, // dùng chung pool, có timeout
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.Warn("upstream lỗi", "err", err)
			http.Error(w, "bad gateway", http.StatusBadGateway)
		},
	}
}
```

Một điểm an toàn của `Rewrite` so với `Director`: trước khi gọi Rewrite, net/http xoá các header hop-by-hop và forwarded khỏi request đi ra, nên client không giả được `X-Forwarded-For`.

Trong dự án ([internal/proxy/proxy.go](../../internal/proxy/proxy.go)): shadowproxy dùng `Rewrite` (dòng 291), không dùng `Director`. Transport của nhánh mirror bọc `http.DefaultTransport` (dòng 158) để ghi lỗi đọc thân (Go đứt giữa thân) vào lỗi của đúng lần gọi. Comment dòng 533–541 ghi một chi tiết ít người biết: ReverseProxy **không** gọi ErrorHandler cho lỗi lúc chép thân, chỉ dừng chép, nên recorder giữ status 200 và một thân cụt; không bắt ca này thì cặp đó thành "diff JSON hỏng" thay vì `go_error`. Lý do tự viết proxy thay vì dùng nginx/Traefik mirror (quyết định D10): mirror của chúng vứt response, không diff được.

### Câu hỏi nhanh tự kiểm

1. Vì sao deadline trong Go phải gia hạn trước mỗi lần đọc?
2. Server streaming SSE mà đặt `WriteTimeout: 30s` thì chuyện gì xảy ra? Sửa thế nào?
3. Vì sao dự án đặt `ReadTimeout` 300s mà không phải 30s?
4. Gọi một service 100 request đồng thời với Transport mặc định gặp vấn đề gì?
5. Vì sao shutdown TCP server phải chờ vòng Accept thoát trước khi `wg.Wait()`?

<details>
<summary>Đáp án</summary>

1. Deadline là mốc thời gian tuyệt đối, không tự reset khi có dữ liệu. Gia hạn trước mỗi lần đọc thì nó hoạt động như idle timeout.
2. Kết nối bị cắt khi tổng thời gian ghi vượt 30s, stream đứt định kỳ. Dùng `http.ResponseController.SetWriteDeadline` gia hạn theo từng lần ghi (Go 1.20+), hoặc tách endpoint stream ra server riêng.
3. Để khớp `server.requestTimeout` mặc định 300s của Node 18+: mục tiêu migrate là hành vi y hệt Nest; hạn ngắn hơn sẽ cắt những request Nest vẫn phục vụ.
4. `MaxIdleConnsPerHost` mặc định 2: sau mỗi đợt, chỉ 2 kết nối được giữ, 98 bị đóng; đợt sau mở lại, sinh TIME_WAIT liên tục, tốn handshake, có thể cạn ephemeral port.
5. Luật WaitGroup: Add với delta dương khi bộ đếm đang 0 phải xảy ra trước Wait. Vòng Accept còn chạy thì có thể Add đúng lúc Wait đang chờ ở 0. Đóng listener và chờ vòng Accept thoát loại bỏ khả năng đó.
</details>

Nguồn:
- https://blog.cloudflare.com/the-complete-guide-to-golang-net-http-timeouts
- https://pkg.go.dev/net/http#Server
- https://pkg.go.dev/net/http#ResponseController
- https://pkg.go.dev/net/http#Server.Shutdown
- https://pkg.go.dev/net/http
- https://go.dev/src/net/http/server.go
- https://go.dev/src/net/http/client.go
- https://go.dev/src/net/http/transport.go
- https://pkg.go.dev/net/http/httputil#ReverseProxy
- https://pkg.go.dev/context
- https://go.dev/doc/go1.21
- https://go.dev/doc/go1.26
- https://go.dev/doc/go1.27

---

## 6. TLS 1.3 chi tiết

TLS 1.3 được đặc tả trong RFC 8446. Trang rfc-editor ghi RFC 8446 đã bị **obsolete bởi RFC 9846**; nội dung RFC 9846 chưa được đọc trong phiên nghiên cứu, nên mọi chi tiết dưới đây theo RFC 8446. Khi phỏng vấn, có thể nói: "em học theo RFC 8446, em biết đã có RFC 9846 thay thế nhưng chưa đọc kỹ thay đổi".

### 6.1 Mục tiêu và ba pha

TLS cung cấp ba thứ cho kênh truyền: **bảo mật** (người giữa không đọc được), **toàn vẹn** (không sửa được mà không bị phát hiện), **xác thực** (biết đang nói chuyện với ai; server luôn, client tuỳ chọn, chính là mTLS).

RFC 8446 §2 chia handshake thành ba pha:
1. **Key Exchange**: thoả thuận tham số mật mã và lập khoá chung. Sau pha này, mọi thứ đều được mã hoá.
2. **Server Parameters**: các tham số khác, ví dụ server có yêu cầu client xác thực không.
3. **Authentication**: xác thực server (và tuỳ chọn client), xác nhận khoá, bảo vệ toàn vẹn của cả handshake.

### 6.2 Luồng message của full handshake (1-RTT)

Theo RFC 8446 §2. `{...}` là message đã mã hoá bằng khoá handshake, `[...]` là mã hoá bằng khoá dữ liệu ứng dụng, `*` là tuỳ chọn hoặc tuỳ tình huống.

```
Client                                               Server

ClientHello
  + key_share
  + signature_algorithms
  + psk_key_exchange_modes*
  + pre_shared_key*           -------->
                                                ServerHello
                                                  + key_share
                                                  + pre_shared_key*
                                        {EncryptedExtensions}
                                        {CertificateRequest*}   <- chỉ khi mTLS
                                               {Certificate*}
                                         {CertificateVerify*}
                                                   {Finished}
                              <--------   [Application Data*]
{Certificate*}               <- chỉ khi mTLS
{CertificateVerify*}         <- chỉ khi mTLS
{Finished}                    -------->
[Application Data]            <------->   [Application Data]
```

Giải thích từng message:
- **ClientHello**: phiên bản hỗ trợ (qua extension `supported_versions`), danh sách cipher suite, random, các extension. Quan trọng nhất là **`key_share`**: client **đoán trước** nhóm trao đổi khoá server sẽ chọn (ví dụ X25519MLKEM768) và gửi luôn public key tạm thời (ephemeral) của mình. Kèm `server_name` (SNI) và `application_layer_protocol_negotiation` (ALPN).
- **ServerHello**: server chọn cipher suite và nhóm, gửi `key_share` của mình. Lúc này cả hai bên tính được bí mật chung bằng (EC)DHE, và từ đó dẫn xuất khoá handshake qua **HKDF**.
- **EncryptedExtensions**: các extension không cần để lập khoá (ALPN đã chọn, ...), giờ đã được mã hoá. Đây là message mới của TLS 1.3.
- **CertificateRequest**: chỉ khi server muốn xác thực client (mTLS).
- **Certificate**: chuỗi chứng chỉ của server. Trong TLS 1.3 nó **được mã hoá** (TLS 1.2 gửi rõ).
- **CertificateVerify**: chữ ký bằng private key của server trên **transcript hash** (hash của mọi message handshake tới đó). Chứng minh server thật sự giữ private key ứng với cert, và gắn chữ ký với chính phiên này (không replay được sang phiên khác).
- **Finished**: HMAC trên transcript bằng khoá "finished". Bảo vệ toàn vẹn của cả handshake: kẻ giữa sửa bất kỳ message nào (ví dụ hạ cấp cipher) thì Finished không khớp.
- Server có thể gửi dữ liệu ứng dụng ngay sau Finished của mình (0.5-RTT). Client gửi Finished (và Certificate + CertificateVerify nếu mTLS), sau đó dữ liệu hai chiều.

Tại sao gọi là **1-RTT**: client gửi ClientHello, nhận về flight của server, và đã có thể gửi dữ liệu ngay cùng Finished. Một vòng khứ hồi. TLS 1.2 full handshake là **2-RTT** vì phải đàm phán trước rồi mới trao đổi khoá.

### 6.3 HelloRetryRequest

Nếu client đoán sai nhóm (gửi key_share cho nhóm server không hỗ trợ hoặc không muốn), server trả **HelloRetryRequest** nói "hãy gửi key_share cho nhóm X". Client gửi lại ClientHello mới, tốn **thêm 1 RTT**. Go 1.26 thêm `ClientHelloInfo.HelloRetryRequest` và `ConnectionState.HelloRetryRequest` để biết chuyện này có xảy ra không (hữu ích khi theo dõi chi phí handshake của 100.000 agent).

### 6.4 PSK resumption và 0-RTT

**Resumption bằng PSK** (RFC 8446 §2.2): sau một handshake, server gửi `NewSessionTicket` chứa PSK identity gắn với khoá của phiên. Lần sau client gửi `pre_shared_key` trong ClientHello để bỏ qua bước xác thực bằng chứng chỉ (không gửi Certificate/CertificateVerify, nhẹ CPU hơn).
- PSK **kèm (EC)DHE** (`psk_dhe_ke`): vẫn có forward secrecy cho dữ liệu.
- PSK **thuần** (`psk_ke`): mất forward secrecy cho dữ liệu ứng dụng.

**0-RTT (early data)** (RFC 8446 §2.3): khi resume, client được gửi dữ liệu ngay trong flight đầu tiên, trước cả khi server trả lời. Hai rủi ro được RFC ghi rõ:
- "This data is not forward secret, as it is encrypted solely under keys derived using the offered PSK".
- **Không có đảm bảo chống replay** giữa các kết nối: kẻ giữa chụp flight đầu và phát lại.

Vì vậy 0-RTT chỉ an toàn cho request idempotent; RFC 8470 định nghĩa header `Early-Data` và mã `425 Too Early` để server từ chối. Với agent EDR, lệnh và policy không idempotent, nên **không dùng 0-RTT**.

Trong Go: `crypto/tls` trên TCP **không chấp nhận early data** phía server. Mã nguồn Go 1.27.5 (`handshake_server_tls13.go`, khoảng dòng 165) gửi alert `unsupported_extension` khi ClientHello có early_data mà kết nối không phải QUIC, kèm comment giải thích các rắc rối của RFC 8446 §4.2.10 (đã kiểm trong mã nguồn Go 1.27.5). 0-RTT chỉ có trong đường QUIC (`QUICConfig`, `QUICSessionTicketOptions.EarlyData`). Research notes ghi điểm này "chưa xác nhận bằng nguồn chính thức", nên khi nói hãy dựa vào việc đã đọc mã nguồn.

`SessionTicketsDisabled: true` tắt session ticket và PSK resumption. Liên quan trực tiếp tới bẫy `VerifyPeerCertificate` ở mục 8.

### 6.5 Cipher suite, forward secrecy, khác biệt so với TLS 1.2

Cipher suite TLS 1.3 (RFC 8446 Appendix B.4): `TLS_AES_128_GCM_SHA256`, `TLS_AES_256_GCM_SHA384`, `TLS_CHACHA20_POLY1305_SHA256`, `TLS_AES_128_CCM_SHA256`, `TLS_AES_128_CCM_8_SHA256`. Một cipher suite 1.3 chỉ gồm **thuật toán AEAD + hash cho HKDF**; không còn chứa thuật toán trao đổi khoá hay chữ ký như tên dài dằng dặc của TLS 1.2 (`TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256`). Trao đổi khoá chọn qua `supported_groups`/`key_share`, chữ ký qua `signature_algorithms`.

**Forward secrecy** (bí mật chuyển tiếp): lộ private key dài hạn của server **sau này** cũng không giải mã được phiên đã ghi lại, vì khoá phiên đến từ khoá tạm thời (ephemeral) đã bị huỷ. TLS 1.2 với static RSA key exchange không có tính chất này: ai ghi lại traffic và sau đó lấy được private key là giải mã được hết.

| | TLS 1.2 | TLS 1.3 |
|---|---|---|
| Full handshake | 2-RTT | 1-RTT (thêm 1 nếu HelloRetryRequest) |
| Trao đổi khoá | Có static RSA, static DH, ECDHE, DHE | Chỉ (EC)DHE hoặc PSK (+ (EC)DHE); bỏ static RSA/DH nên luôn có forward secrecy khi dùng (EC)DHE |
| Mã hoá đối xứng | Có cả CBC, RC4, ... | Chỉ AEAD |
| Message sau ServerHello | Phần lớn gửi rõ (kể cả Certificate) | **Mọi** message sau ServerHello được mã hoá, thêm EncryptedExtensions |
| Dẫn xuất khoá | PRF riêng | HKDF |
| ChangeCipherSpec | Có | Bỏ (chỉ còn để tương thích middlebox) |
| Chữ ký RSA | PKCS#1 v1.5 | RSASSA-PSS |
| Nén, renegotiation, DSA, custom DHE | Có | Bỏ |
| Thương lượng phiên bản | Field version | Extension `supported_versions` |
| Resumption | Session ID hoặc session ticket | Gộp thành cơ chế PSK |
| 0-RTT | Không | Có (có rủi ro replay) |

Câu trả lời ngắn cho "vì sao TLS 1.3 nhanh hơn": bớt 1 RTT nhờ client gửi key_share đoán trước; bỏ các tuỳ chọn cũ nên ít đàm phán; resumption bằng PSK và tuỳ chọn 0-RTT.

### 6.6 SNI, ECH, ALPN, OCSP stapling, Certificate Transparency

- **SNI** (Server Name Indication, RFC 6066 §3): client gửi tên host trong ClientHello để server chọn cert phù hợp khi nhiều domain chung một IP. Gửi **rõ** (ai nghe đường truyền cũng thấy client đang tới domain nào), trừ khi dùng **ECH** (Encrypted Client Hello). Go 1.24 thêm ECH phía server (`Config.EncryptedClientHelloKeys`). Trong Go, `GetCertificate` được gọi khi client gửi SNI hoặc khi `Certificates` rỗng.
- **ALPN** (RFC 7301): thương lượng giao thức tầng ứng dụng ngay trong handshake ("h2", "http/1.1"). Go `NextProtos`: nếu cả hai bên hỗ trợ ALPN mà không có giao thức chung thì kết nối **thất bại**; nếu peer không hỗ trợ ALPN thì thành công với `NegotiatedProtocol` rỗng. gRPC yêu cầu "h2"; `credentials.NewTLS` của grpc-go tự thêm "h2" vào NextProtos, kể cả cho Config trả từ `GetConfigForClient` (đã kiểm trong mã nguồn grpc-go v1.86.0, hàm `NewTLS` gọi `applyDefaults`).
- **OCSP stapling** (RFC 6066 §8; TLS 1.3 đặt trong extension của CertificateEntry, RFC 8446 §4.4.2.1): server đính kèm phản hồi OCSP đã được CA ký vào handshake, client khỏi phải tự hỏi OCSP responder (nhanh hơn, không lộ cho CA biết client truy cập gì). Go: field `tls.Certificate.OCSPStaple`.
- **Certificate Transparency** (RFC 9162): CA ghi mọi cert công khai vào log append-only (Merkle tree), cert kèm SCT. Giúp phát hiện CA cấp nhầm cert cho domain của mình. Với **PKI nội bộ** cho agent EDR, CT không áp dụng.

### 6.7 Mặc định của Go và mật mã hậu lượng tử

Mặc định của `crypto/tls` (pkg.go.dev):
- `MinVersion` mặc định **TLS 1.2**, `MaxVersion` mặc định **TLS 1.3**. Với kênh agent do mình kiểm soát cả hai đầu, đặt `MinVersion: tls.VersionTLS13`.
- `Config.CipherSuites` **chỉ áp dụng cho TLS 1.0–1.2**. Doc ghi nguyên văn: "Note that TLS 1.3 ciphersuites are not configurable" (đã kiểm trong mã nguồn Go 1.27.5, `crypto/tls/common.go`). Go tự chọn thứ tự AES-GCM hay ChaCha20 theo phần cứng.

Hậu lượng tử (post-quantum, PQ), phụ thuộc phiên bản:
- **Go 1.24**: thêm và **bật mặc định** trao đổi khoá hybrid `X25519MLKEM768` khi `Config.CurvePreferences` là nil; `GODEBUG=tlsmlkem=0` để quay lại. Bỏ `X25519Kyber768Draft00`. Thứ tự trong `CurvePreferences` bị bỏ qua, chỉ dùng để chọn tập được bật. Thêm gói `crypto/mlkem` (ML-KEM-768/1024, FIPS 203), cơ chế FIPS 140-3 (`GOFIPS140`, GODEBUG `fips140`).
- **Go 1.26**: bật mặc định thêm `SecP256r1MLKEM768` và `SecP384r1MLKEM1024` (tắt bằng `CurvePreferences` hoặc `tlssecpmlkem=0`). Nếu `Certificate.PrivateKey` implement `crypto.MessageSigner` thì dùng `SignMessage`.
- **Go 1.27**: hỗ trợ `MLKEM1024` (bật thủ công qua CurvePreferences); chữ ký **ML-DSA** trong TLS 1.3 (`MLDSA44/65/87`), gói `crypto/mldsa` (FIPS 204), x509 hỗ trợ khoá và chữ ký ML-DSA; `Config.Rand` deprecated; thêm `ConnectionState.LocalCertificate`.
- Doc `CurvePreferences` hiện hành ghi thứ tự cổ điển mặc định P-384, P-521, X25519, P-256, khôi phục thứ tự cũ bằng `GODEBUG=tlsdemote256ecc=0`; research notes chưa xác định đổi từ phiên bản nào.

Đã chạy thử với Go 1.27.5 (server và client đều cấu hình mặc định, cùng máy): handshake ra `TLS 1.3 TLS_AES_128_GCM_SHA256 X25519MLKEM768`, không có HelloRetryRequest. Đặt `GODEBUG=tlsmlkem=0` thì ra `CurveP384`, khớp thứ tự cổ điển ở trên.

Vì sao hybrid: chống "harvest now, decrypt later" (ghi lại traffic hôm nay, chờ máy tính lượng tử giải mã sau). Hybrid kết hợp X25519 cổ điển với ML-KEM, an toàn nếu ít nhất một trong hai còn an toàn. Telemetry EDR là dữ liệu nhạy cảm, sống lâu, nên là ví dụ tốt để giữ mặc định PQ của Go. Cái giá: key share ML-KEM lớn (cỡ hơn 1KB), ClientHello vượt một gói tin, từng làm handshake treo với server hoặc middlebox lỗi (Go 1.24 notes). Chỉ tắt khi gặp middlebox lỗi thật.

Code xem thông số một kết nối TLS (đã biên dịch):

```go
d := &net.Dialer{Timeout: 5 * time.Second}
conn, err := tls.DialWithDialer(d, "tcp", net.JoinHostPort(host, "443"), &tls.Config{
	MinVersion: tls.VersionTLS13,
	ServerName: host, // dùng cho SNI và để kiểm tên trong cert
	NextProtos: []string{"h2", "http/1.1"},
})
if err != nil {
	log.Fatal(err)
}
defer conn.Close()
cs := conn.ConnectionState()
leaf := cs.PeerCertificates[0]
fmt.Println("version:     ", tls.VersionName(cs.Version))
fmt.Println("cipher suite:", tls.CipherSuiteName(cs.CipherSuite))
fmt.Println("key exchange:", cs.CurveID) // ví dụ X25519MLKEM768
fmt.Println("ALPN:        ", cs.NegotiatedProtocol)
fmt.Println("resumed:     ", cs.DidResume)
fmt.Println("leaf SAN:    ", leaf.DNSNames)
fmt.Println("chuỗi:       ", len(cs.VerifiedChains[0]), "cert")
```

Lệnh tương đương để soi từ terminal: `openssl s_client -connect host:443 -tls1_3 -servername host` (kiến thức chung).

### Câu hỏi nhanh tự kiểm

1. Vì sao TLS 1.3 chỉ cần 1-RTT?
2. CertificateVerify và Finished khác nhau thế nào?
3. 0-RTT có hai rủi ro gì? Go trên TCP xử lý 0-RTT ra sao?
4. Vì sao không cấu hình được cipher suite TLS 1.3 trong Go là điều tốt?
5. X25519MLKEM768 là gì, bật mặc định từ Go nào, rủi ro triển khai là gì?

<details>
<summary>Đáp án</summary>

1. Client đoán nhóm và gửi key_share ngay trong ClientHello, server trả key_share trong ServerHello, hai bên có khoá chung sau một vòng. Thêm 1 RTT nếu đoán sai (HelloRetryRequest).
2. CertificateVerify là chữ ký bằng private key trên transcript, chứng minh sở hữu khoá của cert. Finished là HMAC trên transcript bằng khoá dẫn xuất từ bí mật chung, chứng minh toàn vẹn handshake và xác nhận cả hai có cùng khoá.
3. Không có forward secrecy (chỉ dựa vào PSK) và có thể bị replay. Go trên TCP không nhận early data phía server (gửi alert unsupported_extension), chỉ hỗ trợ trong QUIC.
4. Mọi cipher suite 1.3 đều là AEAD an toàn; bỏ cấu hình là bỏ một nguồn sai sót (bật nhầm suite yếu). Go tự chọn theo phần cứng.
5. Trao đổi khoá hybrid X25519 + ML-KEM-768 chống "harvest now, decrypt later"; mặc định từ Go 1.24 khi CurvePreferences nil. Rủi ro: ClientHello lớn, server/middlebox lỗi không xử lý được record lớn làm handshake timeout.
</details>

Nguồn:
- https://www.rfc-editor.org/rfc/rfc8446#section-2
- https://www.rfc-editor.org/rfc/rfc8446#section-4.1.4
- https://www.rfc-editor.org/rfc/rfc8446#section-4.4.3
- https://www.rfc-editor.org/rfc/rfc8446#appendix-B.4
- https://www.rfc-editor.org/rfc/rfc8470
- https://www.rfc-editor.org/rfc/rfc5246
- https://www.rfc-editor.org/rfc/rfc6066#section-3
- https://www.rfc-editor.org/rfc/rfc6066#section-8
- https://www.rfc-editor.org/rfc/rfc7301
- https://www.rfc-editor.org/rfc/rfc9162
- https://pkg.go.dev/crypto/tls
- https://go.dev/doc/go1.24
- https://go.dev/doc/go1.26
- https://go.dev/doc/go1.27

---

## 7. X.509 và PKI

### 7.1 Chứng chỉ X.509 chứa gì

Chứng chỉ gắn một **public key** với một **danh tính**, và được một CA **ký** để người khác tin. Cấu trúc TBSCertificate (RFC 5280 §4.1): version, serialNumber, signature (thuật toán), issuer, validity (notBefore, notAfter), subject, subjectPublicKeyInfo, extensions.

Các extension quan trọng (RFC 5280 §4.2):

| Extension | Ý nghĩa | Với EDR |
|---|---|---|
| `basicConstraints` (cA, pathLen) | Cert có được ký cert khác không, sâu mấy tầng | CA agent: `cA=true`; cert agent: không phải CA |
| `keyUsage` | Khoá dùng để làm gì: digitalSignature, keyCertSign, cRLSign... | CA: keyCertSign, cRLSign; agent: digitalSignature |
| `extKeyUsage` (EKU) | Mục đích: `id-kp-serverAuth`, `id-kp-clientAuth`... | Cert server: serverAuth; cert agent: **clientAuth**. Không dùng lẫn |
| `subjectAltName` (SAN) | Danh tính: dNSName, iPAddress, uniformResourceIdentifier... | Server: DNS name; agent: **URI** dạng `spiffe://<domain>/agent/<id>` |
| `nameConstraints` | Giới hạn tên mà CA con được phép ký | Khoá CA trung gian của agent vào một không gian tên |
| CRL Distribution Points | Nơi lấy CRL | Thu hồi |
| Authority Information Access | URL OCSP, URL cert của issuer | Thu hồi, dựng chuỗi |

Subject CN (Common Name) là cách cũ để đặt tên; kiểm tra tên server hiện nay dựa vào **SAN**. Với agent, danh tính nên nằm trong SAN URI, không dựa vào CN.

### 7.2 Chuỗi tin cậy và các bước xác minh

```
Root CA (tự ký, nằm trong trust store; với PKI nội bộ: giữ offline)
   └── Intermediate CA "Agent CA" (ký bởi Root; online, ký cert agent)
          └── Leaf: cert của agent 0193a1b2 (EKU clientAuth, SAN URI)
```

Xác minh một cert leaf (thuật toán đầy đủ ở RFC 5280 §6), ý chính:
1. **Dựng chuỗi** từ leaf qua các intermediate tới một root nằm trong tập tin cậy.
2. **Kiểm chữ ký** từng mắt xích: cert con được ký bằng private key của cert cha.
3. **Kiểm thời hạn** mọi cert trong chuỗi (notBefore ≤ bây giờ ≤ notAfter).
4. **Kiểm ràng buộc**: các cert cha phải là CA (basicConstraints), pathLen không vượt, nameConstraints thoả, keyUsage cho phép ký cert.
5. **Kiểm mục đích**: EKU của leaf khớp mục đích sử dụng (clientAuth khi xác thực client).
6. **Kiểm danh tính**: tên (DNS cho server, URI/ID cho agent) khớp thứ mình đang mong đợi.
7. **Kiểm thu hồi** (nếu có cơ chế).

Trong Go: `x509.Certificate.Verify(VerifyOptions{Roots, Intermediates, KeyUsages, CurrentTime, DNSName})`. Theo phiên bản: Go 1.24 thêm kiểm tra policy (RFC 5280, RFC 9618) qua `VerifyOptions.CertificatePolicies`, bỏ hỗ trợ chữ ký SHA-1, `CreateCertificate` tự sinh serial theo RFC 5280 khi template để nil serial. Go 1.26: `ExtKeyUsage`/`KeyUsage` có `String()`. Go 1.27: `SystemCertPool` tôn trọng `SSL_CERT_FILE`/`SSL_CERT_DIR` trên Windows và macOS (dùng verifier thuần Go khi đặt); mặc định trên hai nền tảng này Go dùng API xác minh của hệ điều hành, đáng nhớ khi viết agent Windows.

**`crypto/x509` không tự kiểm CRL/OCSP khi Verify** (suy từ API: `VerifyOptions` không có trường nào về thu hồi). Muốn thu hồi, phải tự làm trong `VerifyConnection` (mục 8).

### 7.3 Thu hồi: CRL, OCSP và điểm yếu

- **CRL** (RFC 5280 §5): CA định kỳ phát hành danh sách serial bị thu hồi, có chữ ký. Go có `x509.ParseRevocationList`, `x509.CreateRevocationList`. Nhược: độ trễ (chỉ cập nhật theo chu kỳ), danh sách lớn dần.
- **OCSP** (RFC 6960): hỏi responder trạng thái của từng cert (good, revoked, unknown). Go có `golang.org/x/crypto/ocsp`. Nhược: thêm một round-trip, lộ cho CA biết client đang dùng cert nào, và responder chết thì sao?
- Điểm yếu chung: client thường **soft-fail** (không liên lạc được responder thì cho qua), nên kẻ tấn công chỉ cần chặn OCSP là thu hồi vô hiệu. Đây là quan điểm phổ biến (ví dụ bài của Smallstep về "passive revocation"), dẫn tới xu hướng **cert ngắn hạn**: cert sống ngắn thì "thu hồi" chỉ cần **không gia hạn**.
- Research notes có ghi Let's Encrypt ngừng OCSP (2025) và lộ trình CA/B Forum rút ngắn hạn cert public, nhưng đánh dấu **chưa kiểm**, nên đừng nêu ngày cụ thể khi phỏng vấn.

Với EDR, cert ngắn hạn chưa đủ: agent bị lộ cần bị chặn **ngay**, không chờ cert hết hạn. Cần thêm denylist kiểm trong `VerifyConnection` và chủ động cắt stream đang mở (mục 9).

### 7.4 Cert ngắn hạn, xoay vòng, bảo vệ private key, pinning

- **Ngắn hạn và tự xoay**: SPIFFE khuyến nghị "all private keys (and corresponding certificates) are short lived, rotated frequently and automatically", trust bundle cũng xoay thường xuyên. SPIFFE ID có dạng `spiffe://<trust domain>/<workload identifier>`, đặt trong URI SAN của X.509-SVID; SPIFFE khuyên X.509-SVID hơn JWT-SVID vì JWT dễ bị replay.
- **Bảo vệ private key**: khoá **sinh ra trên máy agent và không bao giờ rời máy**; agent chỉ gửi CSR (chứa public key + chữ ký chứng minh sở hữu). Lưu trong TPM, HSM hoặc kho khoá của OS (Windows CNG/TPM; Linux file quyền 0600 hoặc TPM). Trong Go, `tls.Certificate.PrivateKey` chỉ cần implement `crypto.Signer`, nên khoá có thể nằm trong TPM/HSM mà Go không bao giờ thấy bytes của khoá; Go 1.26 hỗ trợ thêm `crypto.MessageSigner`.
- **Pinning**: agent gắn cứng CA (hoặc hash SPKI) của server thay vì tin system root store. Như vậy một CA công khai bị lừa cấp cert, hay proxy doanh nghiệp cài CA riêng, cũng không giả được server. Ví dụ thật: osquery dùng `--tls_server_certs` để pin root CA của server. Nhược điểm: xoay CA server phải lên kế hoạch (agent cần biết trước CA mới, giai đoạn chồng lấp).

Thiết kế PKI gợi ý cho EDR:
- Root CA offline. Hai CA trung gian tách biệt: một cho cert **server** (serverAuth), một cho cert **agent** (clientAuth). Server chỉ tin `ClientCAs` = CA agent, **không** dùng system pool.
- Cert agent sống ngày tới tuần, tự gia hạn bằng cert hiện tại (qua chính kênh mTLS) trước khi hết hạn.
- Danh tính agent do **server gán khi ký**, không chép từ CSR mà không kiểm (CSR do agent gửi, kẻ tấn công điều khiển được).

### 7.5 Code: dựng CA nhỏ, agent tạo CSR, CA ký, xác minh

Đã biên dịch và chạy với Go 1.27.5. Kết quả chạy ở cuối.

```go
package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/url"
	"time"
)

// Serial ngẫu nhiên 128 bit. Go 1.24+ tự sinh khi SerialNumber nil, nhưng ghi rõ cho dễ hiểu.
func newSerial() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
}

// newCA tạo một CA tự ký (trong thực tế: CA trung gian ký bởi root offline).
func newCA(name string, ttl time.Duration) (*x509.Certificate, crypto.Signer, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: name, Organization: []string{"EDR Lab"}},
		NotBefore:             now.Add(-5 * time.Minute), // chịu lệch đồng hồ
		NotAfter:              now.Add(ttl),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true, // CA này chỉ ký leaf, không ký CA con
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	return cert, key, err
}

// Phía AGENT: tự sinh khoá (không rời máy), tạo CSR. CN chỉ là gợi ý, server không tin.
func agentCreateCSR(hostname string) (*ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: hostname},
	}, key)
	return key, csr, err
}

// Phía SERVER (sau khi đã kiểm enrollment token): ký CSR thành cert clientAuth ngắn hạn.
func signAgentCSR(ca *x509.Certificate, caKey crypto.Signer, csrDER []byte, agentID string) ([]byte, error) {
	csr, err := x509.ParseCertificateRequest(csrDER)
	if err != nil {
		return nil, err
	}
	if err := csr.CheckSignature(); err != nil { // chứng minh agent giữ private key
		return nil, fmt.Errorf("CSR sai chữ ký: %w", err)
	}
	if _, ok := csr.PublicKey.(*ecdsa.PublicKey); !ok { // chính sách thuật toán
		return nil, errors.New("chỉ nhận khoá ECDSA")
	}
	// Danh tính do SERVER gán, không lấy từ CSR.
	id, err := url.Parse("spiffe://edr.example/agent/" + agentID)
	if err != nil {
		return nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: agentID},
		URIs:         []*url.URL{id},
		NotBefore:    now.Add(-5 * time.Minute),
		NotAfter:     now.Add(7 * 24 * time.Hour), // ngắn hạn, agent tự gia hạn
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	return x509.CreateCertificate(rand.Reader, tmpl, ca, csr.PublicKey, caKey)
}

func main() {
	ca, caKey, err := newCA("EDR Agent CA", 365*24*time.Hour)
	if err != nil {
		log.Fatal(err)
	}
	_, csr, err := agentCreateCSR("win-host-01")
	if err != nil {
		log.Fatal(err)
	}
	der, err := signAgentCSR(ca, caKey, csr, "0193a1b2-agent")
	if err != nil {
		log.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		log.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	chains, err := leaf.Verify(x509.VerifyOptions{
		Roots:     roots,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("chuỗi hợp lệ, độ dài:", len(chains[0]), "danh tính:", leaf.URIs[0])
	// Thử dùng cert agent làm cert server: phải bị từ chối vì EKU.
	_, err = leaf.Verify(x509.VerifyOptions{
		Roots:     roots,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	fmt.Println("dùng làm cert server:", err)
}
```

Kết quả chạy:
```
chuỗi hợp lệ, độ dài: 2 danh tính: spiffe://edr.example/agent/0193a1b2-agent
dùng làm cert server: x509: certificate specifies an incompatible key usage
```

Dòng thứ hai minh hoạ vì sao phải tách EKU: một agent bị chiếm không thể dùng cert của mình để đóng vai server với agent khác.

### Câu hỏi nhanh tự kiểm

1. CN và SAN khác nhau thế nào, danh tính agent nên đặt ở đâu?
2. EKU clientAuth dùng để làm gì?
3. Vì sao OCSP soft-fail làm thu hồi gần như vô dụng?
4. Go `x509.Verify` có kiểm thu hồi không?
5. Vì sao danh tính agent phải do server gán chứ không lấy từ CSR?

<details>
<summary>Đáp án</summary>

1. CN là trường tên kiểu cũ trong Subject; SAN là extension chứa danh tính chuẩn (DNS, IP, URI). Danh tính agent nên đặt trong SAN URI (ví dụ SPIFFE ID).
2. Đánh dấu cert được phép dùng để xác thực phía client trong TLS. Verify với `KeyUsages: ClientAuth` sẽ từ chối cert không có EKU này, và cert chỉ có clientAuth không dùng được làm cert server.
3. Kẻ tấn công chặn đường tới responder thì client cho qua; cert đã thu hồi vẫn được chấp nhận.
4. Không. Phải tự kiểm (denylist, CRL) trong `VerifyConnection`, hoặc dựa vào cert ngắn hạn.
5. CSR do agent gửi, kẻ tấn công kiểm soát nội dung; nếu chép thẳng, kẻ có một token enroll có thể xin cert mang danh tính của agent khác.
</details>

Nguồn:
- https://www.rfc-editor.org/rfc/rfc5280#section-4.2
- https://www.rfc-editor.org/rfc/rfc5280#section-6
- https://www.rfc-editor.org/rfc/rfc5280#section-5
- https://www.rfc-editor.org/rfc/rfc6960
- https://pkg.go.dev/crypto/x509
- https://pkg.go.dev/golang.org/x/crypto/ocsp
- https://smallstep.com/blog/passive-revocation/
- https://spiffe.io/docs/latest/spiffe-about/spiffe-concepts/
- https://github.com/spiffe/spiffe/blob/main/standards/X509-SVID.md
- https://osquery.readthedocs.io/en/stable/deployment/remote/
- https://go.dev/doc/go1.24
- https://go.dev/doc/go1.26
- https://go.dev/doc/go1.27

---

## 8. mTLS

### 8.1 mTLS thêm gì vào handshake

TLS thường: chỉ server chứng minh danh tính. mTLS (mutual TLS): **cả hai** chứng minh. Trong TLS 1.3 (RFC 8446 §2), ba message được thêm:
1. Server gửi `{CertificateRequest}` trong flight đã mã hoá của mình (nêu các thuật toán chữ ký chấp nhận, có thể gợi ý các CA chấp nhận).
2. Client gửi `{Certificate}`: chuỗi cert của client.
3. Client gửi `{CertificateVerify}`: chữ ký bằng private key của client trên transcript, chứng minh client giữ khoá. Rồi `{Finished}`.

Server xác minh chuỗi cert client với tập CA của mình (`ClientCAs`), kiểm EKU clientAuth, rồi tới kiểm tra riêng của ứng dụng (danh tính, denylist).

Khác TLS 1.2: cert của client trong TLS 1.3 **được mã hoá** (suy từ "All handshake messages after the ServerHello are now encrypted"), người nghe đường truyền không biết agent nào đang kết nối.

Một quan sát thực tế khi chạy thử (mục 8.5): trong TLS 1.3, client gửi Certificate và Finished rồi coi như handshake xong. Nếu server từ chối cert client, client chỉ thấy lỗi ở lần **ghi hoặc đọc đầu tiên** sau đó (ví dụ "broken pipe" hoặc alert), không phải ở bước handshake. Agent phải coi lỗi ở request đầu tiên sau kết nối là có thể do bị từ chối xác thực, và log rõ.

### 8.2 Các chế độ `ClientAuth` trong Go

| `tls.ClientAuthType` | Ý nghĩa |
|---|---|
| `NoClientCert` (mặc định) | Không yêu cầu cert client |
| `RequestClientCert` | Yêu cầu, nhưng client không gửi cũng được, gửi thì không xác minh |
| `RequireAnyClientCert` | Bắt buộc gửi, nhưng **không cần hợp lệ** |
| `VerifyClientCertIfGiven` | Không bắt buộc; nếu gửi thì phải hợp lệ |
| `RequireAndVerifyClientCert` | Bắt buộc gửi ít nhất một cert **hợp lệ** theo `ClientCAs` |

Kênh agent: `RequireAndVerifyClientCert`. Endpoint enrollment (agent chưa có cert) thì **tách riêng** listener hoặc hostname với `NoClientCert` (xác thực bằng token), đừng hạ cả server xuống `VerifyClientCertIfGiven` rồi quên kiểm ở handler.

### 8.3 Cấu hình server: xoay cert không downtime và kiểm danh tính

Các hook của `tls.Config` cần biết (pkg.go.dev crypto/tls):
- `GetCertificate`: gọi khi client gửi SNI hoặc khi `Certificates` rỗng. Dùng để trả **cert server hiện hành** từ một `atomic.Pointer`, xoay cert mà không restart.
- `GetConfigForClient`: gọi sau ClientHello, trả một `*tls.Config` riêng cho kết nối đó (nil thì dùng bản gốc). Dùng để nạp **tập CA agent hiện hành** (`ClientCAs`), vì `ClientCAs` là field tĩnh.
- `VerifyPeerCertificate`: chạy sau xác minh thường, nhận raw certs và verified chains.
- `VerifyConnection`: chạy sau xác minh thường **và** sau VerifyPeerCertificate, nhận cả `ConnectionState`, chạy cho **mọi** kết nối, kể cả kết nối resumed, bất kể `InsecureSkipVerify` hay `ClientAuth`.
- `SessionTicketsDisabled`: tắt session ticket và PSK resumption.

**Bẫy resumption** (doc crypto/tls): `VerifyPeerCertificate` **không chạy trên kết nối resumed**, kể cả khi resume qua Config trả từ `Clone`/`GetConfigForClient`. Doc khuyên dùng `VerifyConnection` hoặc đặt `SessionTicketsDisabled`. Hậu quả nếu đặt denylist trong VerifyPeerCertificate: agent bị thu hồi vẫn vào được bằng session ticket cũ.

Bẫy này đã được **chạy thử** với Go 1.27.5 (chương trình ở 8.5): ba kết nối HTTPS lần lượt từ cùng một agent có session cache; lần 2 là resumed; trước lần 3, serial của agent được đưa vào denylist. Kết quả:

```
lần 0 HTTP/2.0 xin chào agent a1, resumed=false
lần 1 HTTP/2.0 xin chào agent a1, resumed=true
http: TLS handshake error from 127.0.0.1:36310: cert agent đã bị thu hồi
lần 2 lỗi: Get "https://127.0.0.1:41997/v1/ping": write tcp ...: write: broken pipe
VerifyPeerCertificate gọi 1 lần; VerifyConnection gọi 3 lần
```

VerifyPeerCertificate chỉ chạy ở kết nối đầu; VerifyConnection chạy cả ba lần và chặn được agent bị thu hồi dù kết nối có thể resume.

Code server (đã biên dịch và chạy):

```go
// PKI giữ trạng thái có thể thay đổi lúc chạy; mọi handshake mới đọc bản hiện hành.
type PKI struct {
	serverCert atomic.Pointer[tls.Certificate] // thay khi cert server được gia hạn
	agentCAs   atomic.Pointer[x509.CertPool]   // thay khi xoay CA agent (giai đoạn chuyển: chứa cả CA cũ và mới)
	revoked    sync.Map                        // serial hex -> struct{}; cập nhật từ DB / pub-sub
}

func (p *PKI) ServerTLSConfig() *tls.Config {
	base := &tls.Config{
		MinVersion: tls.VersionTLS13,
		ClientAuth: tls.RequireAndVerifyClientCert,
		NextProtos: []string{"h2", "http/1.1"},
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return p.serverCert.Load(), nil
		},
		// CurvePreferences để nil: giữ mặc định có X25519MLKEM768 (Go 1.24+).
	}
	base.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		c := base.Clone()
		c.GetConfigForClient = nil
		c.ClientCAs = p.agentCAs.Load() // CA mới có hiệu lực từ handshake kế tiếp
		c.VerifyConnection = p.verifyAgent
		return c, nil
	}
	return base
}

// verifyAgent chạy cho MỌI kết nối, kể cả resumed (khác VerifyPeerCertificate).
func (p *PKI) verifyAgent(cs tls.ConnectionState) error {
	if len(cs.VerifiedChains) == 0 || len(cs.VerifiedChains[0]) == 0 {
		return errors.New("không có chuỗi đã xác minh")
	}
	leaf := cs.VerifiedChains[0][0]
	if _, bad := p.revoked.Load(leaf.SerialNumber.Text(16)); bad {
		return errors.New("cert agent đã bị thu hồi")
	}
	if !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageClientAuth) {
		return errors.New("thiếu EKU clientAuth")
	}
	if _, err := AgentIDFromCert(leaf); err != nil {
		return err
	}
	return nil
}

// AgentIDFromCert lấy agent ID từ URI SAN dạng spiffe://edr.example/agent/<id>.
func AgentIDFromCert(leaf *x509.Certificate) (string, error) {
	if len(leaf.URIs) != 1 {
		return "", errors.New("cần đúng một URI SAN")
	}
	u := leaf.URIs[0]
	if u.Scheme != "spiffe" || u.Host != "edr.example" || !strings.HasPrefix(u.Path, "/agent/") {
		return "", fmt.Errorf("danh tính lạ: %s", u)
	}
	id := strings.TrimPrefix(u.Path, "/agent/")
	if id == "" || strings.Contains(id, "/") {
		return "", fmt.Errorf("agent id không hợp lệ: %q", id)
	}
	return id, nil
}
```

Dùng với `net/http`:

```go
mux := http.NewServeMux()
mux.HandleFunc("/v1/ping", func(w http.ResponseWriter, r *http.Request) {
	// r.TLS khác nil với HTTPS; VerifiedChains có vì RequireAndVerifyClientCert.
	id, _ := AgentIDFromCert(r.TLS.VerifiedChains[0][0])
	fmt.Fprintf(w, "xin chào agent %s, resumed=%v", id, r.TLS.DidResume)
})
srv := &http.Server{Handler: mux, TLSConfig: p.ServerTLSConfig(), ReadHeaderTimeout: 10 * time.Second}
go srv.ServeTLS(ln, "", "") // cert lấy từ GetCertificate nên để trống hai đường dẫn file
```

`ConnectionState` hữu ích (pkg.go.dev): `PeerCertificates` (leaf trước; phía server có thể rỗng trừ khi `RequireAnyClientCert`/`RequireAndVerifyClientCert`), `VerifiedChains` (phía server có khi cert đã được xác minh), `DidResume`, `NegotiatedProtocol`, `CurveID`; Go 1.27 thêm `LocalCertificate`. Luôn đọc danh tính từ **`VerifiedChains`**, không từ `PeerCertificates` (cái sau chưa chắc đã được xác minh).

**Trích danh tính agent**: ưu tiên URI SAN (SPIFFE ID) vì có cấu trúc, kiểm được trust domain và đường dẫn. CN chỉ dùng cho hiển thị. Kiểm cả **scheme, host (trust domain), tiền tố đường dẫn, và định dạng ID** như code trên: một agent bị chiếm không được phép đặt ID kiểu `../admin`.

**Xoay vòng không downtime**:
- Cert server: job gia hạn (hoặc theo dõi Secret của K8s) nạp cert mới rồi `p.serverCert.Store(...)`. Handshake mới dùng cert mới, kết nối cũ không bị ảnh hưởng.
- CA agent: giai đoạn chồng lấp, pool chứa **cả CA cũ và CA mới** để agent chưa gia hạn vẫn vào được; khi mọi agent đã có cert từ CA mới thì gỡ CA cũ.
- Kết nối đang mở dùng cert cũ sống tới khi bị buộc reconnect (gRPC `MaxConnectionAge`, mục 9).

### 8.4 Cấu hình agent (client)

```go
var cur atomic.Pointer[tls.Certificate] // job gia hạn Store() cert mới
cfg := &tls.Config{
	MinVersion: tls.VersionTLS13,
	RootCAs:    pinnedServerCA,        // pin CA server, KHÔNG dùng system pool
	ServerName: "agents.edr.example", // kiểm tên trong cert server
	GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return cur.Load(), nil // kết nối sau dùng cert mới
	},
}
```

- `GetClientCertificate` được gọi khi server yêu cầu cert; với TLS 1.3 có thể bị gọi nhiều lần. Đọc từ `atomic.Pointer` để gia hạn nóng.
- `RootCAs` là CA của server do agent mang theo khi cài (pin). Không dùng `InsecureSkipVerify`.
- Private key trong `tls.Certificate.PrivateKey` chỉ cần là `crypto.Signer`, có thể là khoá trong TPM.

### 8.5 Chương trình chạy thử đầu cuối

Chương trình dùng ở 8.3 ghép các mảnh: tạo hai CA (CA server, CA agent) bằng hàm ở 7.5, cấp cert server, agent tạo CSR và được ký, server HTTPS với `ServerTLSConfig`, client có `ClientSessionCache` để thử resumption, thêm serial vào denylist trước lần gọi thứ ba. Phần client:

```go
var cur atomic.Pointer[tls.Certificate]
cur.Store(&tls.Certificate{Certificate: [][]byte{agentDER}, PrivateKey: agentKey})
ccfg := &tls.Config{
	MinVersion:         tls.VersionTLS13,
	RootCAs:            serverCAPool,
	ServerName:         "agents.edr.example",
	ClientSessionCache: tls.NewLRUClientSessionCache(16), // bật resumption phía client
	GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return cur.Load(), nil
	},
}
for i := 0; i < 3; i++ {
	tr := &http.Transport{TLSClientConfig: ccfg, ForceAttemptHTTP2: true}
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	if i == 2 { // thu hồi agent trước lần gọi thứ ba
		leaf, _ := x509.ParseCertificate(agentDER)
		p.revoked.Store(leaf.SerialNumber.Text(16), struct{}{})
	}
	resp, err := c.Get("https://" + ln.Addr().String() + "/v1/ping")
	if err != nil {
		fmt.Println("lần", i, "lỗi:", err)
	} else {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Println("lần", i, resp.Proto, string(b))
	}
	tr.CloseIdleConnections() // buộc kết nối mới ở vòng sau => có cơ hội resume
}
```

Đây chính là nội dung của spike đề xuất ở mục 10: tự viết lại chương trình này là cách nhanh nhất để có kinh nghiệm thật về mTLS trong Go.

### 8.6 mTLS với gRPC

grpc-go nhận `*tls.Config` qua `credentials.NewTLS`: `grpc.Creds(...)` phía server, `grpc.WithTransportCredentials(...)` phía client. Trong handler, danh tính lấy qua `peer.FromContext(ctx)` rồi ép `AuthInfo` về `credentials.TLSInfo`. `grpc.NewClient` là API tạo client khuyến nghị, `grpc.Dial` đã deprecated ("use NewClient instead. Will be supported throughout 1.x", đã kiểm trong mã nguồn grpc-go v1.86.0).

Code dưới đây đã biên dịch với grpc-go v1.86.0. Để không phụ thuộc file `.pb.go` sinh từ protobuf, handler dùng interface `AgentStream` mô phỏng đúng các method mà code sinh ra cho một bidi stream cung cấp (`Context`, `Send`, `Recv`); với grpc-go mới, kiểu sinh ra là `grpc.BidiStreamingServer[Req, Res]`.

```go
// Server: mTLS + keepalive + giới hạn stream.
func NewServer(tlsCfg *tls.Config) *grpc.Server {
	return grpc.NewServer(
		grpc.Creds(credentials.NewTLS(tlsCfg)), // tlsCfg = pki.ServerTLSConfig() ở 8.3
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:                  2 * time.Minute,  // server PING khi kết nối idle chừng này
			Timeout:               20 * time.Second, // không thấy phản hồi PING thì đóng
			MaxConnectionAge:      6 * time.Hour,    // buộc reconnect: chạy lại handshake + VerifyConnection, cân bằng lại LB
			MaxConnectionAgeGrace: 2 * time.Minute,  // cho stream đang mở thời gian kết thúc
		}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             30 * time.Second, // agent ping dày hơn mức này => GOAWAY too_many_pings
			PermitWithoutStream: true,             // cho phép ping khi chưa có stream
		}),
		grpc.MaxConcurrentStreams(16), // mỗi agent chỉ cần vài stream
		grpc.MaxRecvMsgSize(4<<20),    // trần một message
	)
}

// AgentID lấy danh tính agent từ cert đã xác minh của kết nối.
func AgentID(ctx context.Context) (string, error) {
	pr, ok := peer.FromContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "không có peer")
	}
	ti, ok := pr.AuthInfo.(credentials.TLSInfo)
	if !ok || len(ti.State.VerifiedChains) == 0 || len(ti.State.VerifiedChains[0]) == 0 {
		return "", status.Error(codes.Unauthenticated, "không có mTLS")
	}
	leaf := ti.State.VerifiedChains[0][0]
	if len(leaf.URIs) != 1 || !strings.HasPrefix(leaf.URIs[0].Path, "/agent/") {
		return "", status.Error(codes.Unauthenticated, "danh tính lạ")
	}
	return strings.TrimPrefix(leaf.URIs[0].Path, "/agent/"), nil
}
```

```go
// Agent: mTLS + keepalive + backoff kết nối lại có jitter.
func DialServer(addr string, pinnedCA *x509.CertPool, cur *atomic.Pointer[tls.Certificate]) (*grpc.ClientConn, error) {
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		RootCAs:    pinnedCA,
		ServerName: "agents.edr.example",
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return cur.Load(), nil
		},
	}
	return grpc.NewClient(addr,
		grpc.WithTransportCredentials(credentials.NewTLS(cfg)),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                60 * time.Second, // >= MinTime của server, không thì bị GOAWAY
			Timeout:             20 * time.Second,
			PermitWithoutStream: true,
		}),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff: backoff.Config{ // đúng bằng backoff.DefaultConfig của grpc-go v1.86.0
				BaseDelay:  1 * time.Second,
				Multiplier: 1.6,
				Jitter:     0.2,
				MaxDelay:   2 * time.Minute,
			},
			MinConnectTimeout: 20 * time.Second,
		}),
	)
}
```

Handler bidi stream đầy đủ (registry, thu hồi, ACK) ở mục 9.6.

### Câu hỏi nhanh tự kiểm

1. mTLS thêm những message nào vào TLS 1.3?
2. `RequireAnyClientCert` khác `RequireAndVerifyClientCert` thế nào?
3. Vì sao kiểm denylist trong `VerifyPeerCertificate` là lỗ hổng?
4. Vì sao đọc danh tính từ `VerifiedChains` chứ không từ `PeerCertificates`?
5. Xoay CA agent không downtime làm thế nào?

<details>
<summary>Đáp án</summary>

1. Server gửi CertificateRequest; client gửi Certificate và CertificateVerify (trước Finished của client).
2. RequireAny chỉ bắt buộc gửi cert, không xác minh chuỗi; RequireAndVerify bắt buộc gửi cert hợp lệ theo ClientCAs.
3. Nó không chạy trên kết nối resumed; agent bị thu hồi vẫn vào được bằng session ticket. Dùng VerifyConnection (chạy cho mọi kết nối) hoặc tắt session ticket. Đã chạy thử: 3 kết nối, VerifyPeerCertificate chạy 1 lần, VerifyConnection chạy 3 lần.
4. PeerCertificates là thứ peer gửi, chưa chắc đã được xác minh (ví dụ với RequireAnyClientCert); VerifiedChains là chuỗi đã qua xác minh tới CA tin cậy.
5. Đọc ClientCAs từ atomic.Pointer qua GetConfigForClient; giai đoạn chuyển pool chứa cả CA cũ và mới; khi mọi agent đã gia hạn sang CA mới thì gỡ CA cũ; MaxConnectionAge buộc kết nối cũ handshake lại.
</details>

Nguồn:
- https://www.rfc-editor.org/rfc/rfc8446#section-2
- https://pkg.go.dev/crypto/tls
- https://pkg.go.dev/google.golang.org/grpc/credentials
- https://pkg.go.dev/google.golang.org/grpc/peer
- https://pkg.go.dev/google.golang.org/grpc#NewClient
- https://pkg.go.dev/google.golang.org/grpc/keepalive
- https://grpc.io/docs/guides/auth/
- https://osquery.readthedocs.io/en/stable/deployment/remote/
- https://go.dev/doc/go1.27

---

## 9. Thiết kế kết nối agent cho EDR server

Mục này là bản thiết kế để nói khi bị hỏi "em sẽ làm phần agent gateway thế nào". Dự án flash-sale-golang **không có** phần này; mọi thứ dưới đây là đề xuất dựa trên tài liệu chuẩn (gRPC, crypto/tls, SPIFFE, osquery) và các pattern ở mục 1–8, không phải kinh nghiệm production. Khi trình bày, nói rõ như vậy.

### 9.1 Bức tranh tổng thể

```mermaid
flowchart LR
    subgraph Endpoint
      A[Agent Windows/Linux<br/>khoá riêng trong TPM<br/>buffer đĩa khi offline]
    end
    A -- "outbound 443, mTLS, gRPC bidi stream" --> LB[LB L4<br/>giữ mTLS end-to-end]
    LB --> G1[Agent gateway replica 1]
    LB --> G2[Agent gateway replica N]
    G1 & G2 -- "ghi bền trước khi ACK" --> MQ[(Kafka / RabbitMQ)]
    MQ --> P[Pipeline chuẩn hoá, làm giàu, detection]
    P --> S[(ES / OpenSearch / ClickHouse)]
    G1 & G2 <-->|"sự kiện thu hồi, lệnh"| BUS[(Pub/Sub nội bộ)]
    G1 & G2 --> PG[(PostgreSQL: agent, cert, trạng thái)]
```

Ý chính: agent chỉ kết nối ra ngoài; một stream hai chiều lâu dài mang telemetry đi lên và lệnh/policy/ACK đi xuống; gateway không xử lý nặng, chỉ xác thực, nhận, ghi bền rồi ACK; phần xử lý nằm sau message queue (xem [MQ và search](06-mq-search.md)).

### 9.2 Enrollment: từ token tới cert

Agent mới cài chưa có cert. Mẫu chuẩn: **enrollment token → agent tự sinh khoá → gửi CSR → server ký cert ngắn hạn**.

```mermaid
sequenceDiagram
    participant Admin
    participant Srv as Enrollment API (TLS một chiều)
    participant DB as PostgreSQL
    participant Ag as Agent
    Admin->>Srv: Tạo token (tenant, host group, hết hạn, số lượt)
    Srv->>DB: Lưu HASH của token
    Admin-->>Ag: Đóng gói token vào bộ cài
    Ag->>Ag: Sinh keypair (ECDSA P-256 / Ed25519), khoá không rời máy, ưu tiên TPM
    Ag->>Srv: Enroll(token, CSR, host facts), pin CA server
    Srv->>DB: So hash token (constant-time), kiểm hạn, giảm số lượt
    Srv->>Srv: Gán agent_id (UUIDv7), ký cert clientAuth ngắn hạn, SAN URI spiffe://tenant/agent/<id>
    Srv->>DB: Ghi agent_id, serial, fingerprint, not_after, status=active
    Srv-->>Ag: Cert + chuỗi CA
    Ag->>Ag: Từ đây mọi kết nối là mTLS, tự gia hạn ở khoảng 2/3 thời hạn bằng Renew(CSR) qua chính kênh mTLS
```

Chi tiết nên nói:
- Token: random 256 bit, chỉ lưu **hash**, có hạn, giới hạn số lượt, gắn tenant/host group. So sánh constant-time (`crypto/subtle`, giống cách dự án so CSRF token trong `internal/platform/authn/csrf.go`).
- Endpoint enrollment tách riêng khỏi endpoint mTLS (khác hostname hoặc port), có rate limit chặt.
- Agent ID do **server** sinh, ghi vào SAN; không tin CN hay bất kỳ trường nào trong CSR.
- Gia hạn: agent gọi `Renew` khi cert còn khoảng một phần ba thời hạn, xác thực bằng cert **hiện tại** (mTLS), nộp CSR mới (có thể dùng khoá mới). Server kiểm agent còn `active` rồi mới ký.
- Agent offline quá lâu, cert hết hạn: cần quy trình re-enroll (token mới), không có "cửa sau".

Ví dụ thực tế đã kiểm (osquery remote): node gửi enrollment secret (`--enroll_secret_path` hoặc `--enroll_secret_env`) tới `--enroll_tls_endpoint` kèm `host_identifier`, `host_details`; server trả `node_key`, node lưu trong RocksDB và gửi kèm mọi request config/logger; server trả `node_invalid: true` để buộc re-enroll. osquery cũng hỗ trợ cert client TLS (`--tls_client_cert`, `--tls_client_key`) và pin CA server (`--tls_server_certs`). Lưu ý: mô hình mặc định của osquery là HTTP polling với bearer `node_key`, khác mô hình mTLS cert per-agent ở trên. Chi tiết Elastic Fleet và Wazuh chưa được kiểm trong research notes, đừng dẫn chi tiết của chúng.

### 9.3 Thu hồi agent bị lộ khi stream đang mở

Vấn đề: `VerifyConnection` chỉ chạy lúc **handshake**. Agent đã kết nối và đang giữ một stream mở 6 tiếng thì đưa serial vào denylist cũng không cắt được stream đó.

Lời giải nhiều lớp:
1. **Ghi trạng thái** `revoked` vào DB (nguồn sự thật) và thêm serial vào denylist trong bộ nhớ của mọi replica (để handshake mới bị chặn ở `VerifyConnection`).
2. **Phát sự kiện thu hồi** tới mọi replica (Redis Pub/Sub, RabbitMQ fanout, hoặc NATS). Dự án đã có pattern tương tự: cache feature flag L1 được invalidation qua Redis Pub/Sub kênh `feature-flags:invalidate`.
3. Mỗi replica tra **registry agentID → cancel** và huỷ context của stream với cause `ErrRevoked`; handler trả `PermissionDenied`, gRPC đóng stream (code ở 9.6).
4. **`MaxConnectionAge`** là lưới an toàn: kể cả khi sự kiện bị lỡ, kết nối bị buộc reconnect định kỳ và phải qua `VerifyConnection` lại.
5. **Cert ngắn hạn** giới hạn cửa sổ rủi ro tối đa.
6. Với lệnh nhạy cảm (ví dụ server yêu cầu agent gửi file), **kiểm lại trạng thái agent** ở tầng ứng dụng ngay trước khi thực hiện, phòng trường hợp sự kiện bị lỡ.

Một replica chỉ biết stream của chính nó, nên bước 2 là bắt buộc khi chạy nhiều replica; đừng chỉ huỷ trên replica nhận lệnh thu hồi từ admin.

### 9.4 Kết nối qua NAT, heartbeat và keepalive của gRPC

- **Outbound only**: agent mở kết nối tới server (443). Không cần mở port vào endpoint, đi qua NAT tự nhiên.
- **Một stream hai chiều lâu dài** để server đẩy lệnh xuống ngay, thay vì agent polling mỗi N giây (polling 100.000 agent mỗi 10 giây là 10.000 request/giây chỉ để hỏi "có gì mới không").
- **Heartbeat** để giữ mapping NAT và phát hiện kết nối chết. Với gRPC, dùng keepalive PING của HTTP/2.

Mặc định keepalive của gRPC (grpc.io keepalive guide):

| Tham số | Mặc định | Ghi chú |
|---|---|---|
| Client `KEEPALIVE_TIME` | Tắt | Phải bật tường minh ở agent |
| Client `KEEPALIVE_TIMEOUT` | 20s | Chờ phản hồi PING |
| Client `KEEPALIVE_WITHOUT_CALLS` | false | Không ping khi không có RPC |
| Server `PERMIT_KEEPALIVE_TIME` | 5 phút | Client ping dày hơn thì server gửi GOAWAY "too_many_pings" |
| Server `PERMIT_KEEPALIVE_WITHOUT_CALLS` | false | |
| `MAX_CONNECTION_IDLE`, `MAX_CONNECTION_AGE`, `MAX_CONNECTION_AGE_GRACE` | Vô hạn | |

grpc.io khuyên không đặt keepalive client dưới khoảng 1 phút, và nhắc proxy/LB có thể coi kết nối idle lâu là chết; PING giữ chúng mở và phát hiện kết nối hỏng mà `TCP_USER_TIMEOUT` bỏ sót khi có LB ở giữa. Đọc thêm trong mã nguồn grpc-go v1.86.0 (`keepalive/keepalive.go`): `ClientParameters.Time` dưới 10s bị nâng lên 10s; `Time` của client tự **nhân đôi** nếu server ngắt vì enforcement policy; `ServerParameters.Time` (server tự PING) mặc định 2 giờ; `EnforcementPolicy.MinTime` mặc định 5 phút.

Tên trong grpc-go: `keepalive.ServerParameters{MaxConnectionIdle, MaxConnectionAge, MaxConnectionAgeGrace, Time, Timeout}`, `keepalive.EnforcementPolicy{MinTime, PermitWithoutStream}`, `keepalive.ClientParameters{Time, Timeout, PermitWithoutStream}`.

Quy tắc phối hợp: `ClientParameters.Time` của agent phải **lớn hơn hoặc bằng** `EnforcementPolicy.MinTime` của server, nếu không agent bị GOAWAY liên tục. Cấu hình ở 8.6: agent ping mỗi 60s, server cho phép tối thiểu 30s.

**Reconnect**: exponential backoff + jitter. Khi một replica (hoặc cả cụm) restart, 100.000 agent mất kết nối cùng lúc; không có jitter thì tất cả cùng quay lại trong cùng một giây (thundering herd). gRPC-Go có sẵn backoff kết nối với jitter (8.6). Thêm vào đó, nên **dàn đều** thời điểm reconnect sau GOAWAY bằng một khoảng ngẫu nhiên, và gateway có thể giới hạn tốc độ handshake mới (handshake mTLS + PQ tốn CPU).

### 9.5 Telemetry at-least-once: sequence, ACK, buffer đĩa, backpressure

Mục tiêu: không mất event (nhất là alert), chấp nhận trùng rồi dedup.

Phía agent:
- Mỗi event có `event_id` duy nhất (UUIDv7: có thứ tự thời gian, dự án tự viết trong `internal/platform/uuidv7`) và mỗi batch có `seq` tăng dần.
- Event được ghi vào **buffer trên đĩa** (ring buffer có giới hạn) trước khi gửi. Chỉ xoá khỏi buffer khi nhận **ACK `UpToSeq`** từ server.
- Mất kết nối: giữ trong buffer, reconnect, gửi lại từ seq chưa được ACK.
- Buffer đầy: phải bỏ bớt; **ưu tiên giữ alert** hơn telemetry thường, và đếm số đã bỏ để báo về server khi có mạng. osquery làm tương tự: log được buffer trong RocksDB khi logger endpoint không phản hồi, tràn buffer thì bỏ log.

Phía server:
- **Ghi bền trước rồi mới ACK** (vào Kafka/RabbitMQ với publisher confirm, hoặc DB). ACK trước khi ghi bền là mất dữ liệu khi gateway crash.
- **Dedup** theo `event_id` (unique key, hoặc bảng inbox kiểu `platform.processed_events` của dự án) hoặc theo `(agent_id, seq)` lưu bền. Dedup chỉ trong bộ nhớ của một stream là không đủ, vì sau reconnect agent có thể sang replica khác.
- "Exactly-once" thực tế = at-least-once + consumer idempotent. Đây cũng là tinh thần của outbox trong dự án: `internal/platform/outbox/outbox.go` ghi sự kiện trong cùng transaction nghiệp vụ, publisher (vẫn ở Nest) phát at-least-once, consumer dedup.

Chuỗi backpressure, từ gần tới xa:
1. **Flow control HTTP/2**: gateway đọc chậm thì cửa sổ cạn, `Send` của agent bị chặn. Tự nhiên, không cần code.
2. **Giới hạn in-flight mỗi agent**: mỗi stream chỉ xử lý một batch tại một thời điểm (như handler 9.6: Recv, ghi, ACK, rồi mới Recv tiếp), cộng rate limit per agent (mục 1.5e).
3. **Hàng đợi có giới hạn** trước khi ghi MQ.
4. Khi MQ/DB chậm: trả `Unavailable` hoặc `ResourceExhausted` để agent lùi lại (backoff + jitter) và giữ dữ liệu trong buffer đĩa.
5. Không bao giờ dùng channel hay slice không giới hạn để "hấp thụ" đột biến.

### 9.6 Handler bidi stream đúng cách

Các ràng buộc của grpc-go cần nhớ (doc `ServerStream`, đã kiểm trong mã nguồn grpc-go v1.86.0): gọi `SendMsg` và `RecvMsg` ở **hai goroutine khác nhau** thì được, nhưng **không được gọi `SendMsg` từ nhiều goroutine cùng lúc** trên cùng stream (và không gọi `RecvMsg` từ nhiều goroutine). Khi handler trả về, gRPC kết thúc stream và huỷ `stream.Context()`.

Vì vậy cấu trúc đúng:
- **Một goroutine Recv riêng**: `Recv` gắn với `stream.Context()` gốc, không tự thoát khi một ctx dẫn xuất bị huỷ (ví dụ khi thu hồi); để handler phản ứng được ngay, Recv phải chạy ở goroutine riêng và handler `select` trên ctx.
- **Đúng một goroutine Send**: mọi thứ cần gửi (lệnh, policy, ACK) đi qua một channel vào goroutine này.
- **Handler `select`** giữa lỗi Recv, lỗi Send, và `ctx.Done()`; trả về là gRPC đóng stream, Recv đang chờ sẽ lỗi và goroutine Recv thoát (channel kết quả có buffer 1 nên không kẹt).
- **Cause** của context phân biệt "bị thu hồi", "bị thay bởi stream mới", "client ngắt".

Code (đã biên dịch với grpc-go v1.86.0, dùng `AgentID` ở 8.6):

```go
// Kiểu message minh hoạ; thực tế sinh từ .proto (xem cuối mục).
type Telemetry struct {
	Seq    uint64
	Events [][]byte
}

type Command struct {
	AckUpToSeq uint64
	Kind       string // "ack", "policy", "isolate", ...
	Payload    []byte
}

// AgentStream mô phỏng method mà code sinh ra cho bidi stream cung cấp.
type AgentStream interface {
	Context() context.Context
	Send(*Command) error
	Recv() (*Telemetry, error)
}

type Sink interface { // ghi bền, idempotent theo event_id
	Write(ctx context.Context, agentID string, t *Telemetry) error
}

type CommandSource interface { // lệnh chờ gửi cho agent
	Next(ctx context.Context, agentID string) (*Command, error)
}

var ErrRevoked = errors.New("agent revoked")
var ErrReplaced = errors.New("agent kết nối lại ở stream khác")

// Registry: agentID -> cancel của stream đang mở trên replica này.
type entry struct {
	cancel context.CancelCauseFunc
}

type Registry struct {
	mu   sync.Mutex
	byID map[string]*entry
}

func NewRegistry() *Registry { return &Registry{byID: make(map[string]*entry)} }

// Add thay stream cũ (nếu có) của cùng agent: một agent chỉ một stream.
func (r *Registry) Add(id string, cancel context.CancelCauseFunc) *entry {
	e := &entry{cancel: cancel}
	r.mu.Lock()
	old := r.byID[id]
	r.byID[id] = e
	r.mu.Unlock()
	if old != nil {
		old.cancel(ErrReplaced) // gọi ngoài khoá
	}
	return e
}

// Remove chỉ xoá nếu entry vẫn là của stream này (stream mới có thể đã thay).
func (r *Registry) Remove(id string, e *entry) {
	r.mu.Lock()
	if r.byID[id] == e {
		delete(r.byID, id)
	}
	r.mu.Unlock()
}

// Revoke được gọi khi nhận sự kiện thu hồi (từ pub/sub, trên MỌI replica).
func (r *Registry) Revoke(id string) {
	r.mu.Lock()
	e := r.byID[id]
	r.mu.Unlock()
	if e != nil {
		e.cancel(ErrRevoked)
	}
}

type Service struct {
	reg  *Registry
	sink Sink
	cmds CommandSource
}

func (s *Service) Connect(stream AgentStream) error {
	id, err := AgentID(stream.Context()) // danh tính từ cert đã xác minh
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(stream.Context())
	defer cancel(nil)
	e := s.reg.Add(id, cancel)
	defer s.reg.Remove(id, e)

	out := make(chan *Command, 64) // mọi thứ cần gửi đều qua đây
	sendErr := make(chan error, 1)
	go func() { sendErr <- sendLoop(ctx, stream, out) }() // goroutine DUY NHẤT gọi Send
	go s.commandLoop(ctx, id, out)

	recvErr := make(chan error, 1) // buffer 1: goroutine recv không kẹt khi handler đã trả về
	go func() { recvErr <- s.recvLoop(ctx, id, stream, out) }()

	select {
	case err := <-recvErr:
		if ctx.Err() != nil {
			return endStatus(ctx)
		}
		return err
	case err := <-sendErr:
		if ctx.Err() != nil {
			return endStatus(ctx)
		}
		return err
	case <-ctx.Done():
		// Trả về => gRPC đóng stream; Recv đang chờ sẽ lỗi, goroutine recv thoát.
		return endStatus(ctx)
	}
}

// endStatus đổi nguyên nhân huỷ thành mã gRPC để agent biết nên làm gì tiếp.
func endStatus(ctx context.Context) error {
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, ErrRevoked):
		return status.Error(codes.PermissionDenied, "agent đã bị thu hồi") // agent không nên retry
	case errors.Is(cause, ErrReplaced):
		return status.Error(codes.Aborted, "agent đã mở stream mới")
	default:
		return status.FromContextError(ctx.Err()).Err()
	}
}

func sendLoop(ctx context.Context, stream AgentStream, out <-chan *Command) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case c := <-out:
			if err := stream.Send(c); err != nil { // HTTP/2 flow control: chặn khi agent đọc chậm
				return err
			}
		}
	}
}

func (s *Service) commandLoop(ctx context.Context, id string, out chan<- *Command) {
	for {
		c, err := s.cmds.Next(ctx, id) // chặn tới khi có lệnh hoặc ctx huỷ
		if err != nil {
			return
		}
		select {
		case out <- c:
		case <-ctx.Done():
			return
		}
	}
}

func (s *Service) recvLoop(ctx context.Context, id string, stream AgentStream, out chan<- *Command) error {
	var lastSeq uint64
	for {
		t, err := stream.Recv() // xử lý xong batch này mới Recv tiếp = 1 batch in-flight mỗi agent
		if err != nil {
			return err
		}
		if t.Seq <= lastSeq {
			// Trùng trong cùng stream: ACK lại, không ghi. Trùng xuyên reconnect
			// (sang replica khác) do Sink dedup theo event_id lưu bền.
		} else {
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.sink.Write(wctx, id, t) // GHI BỀN TRƯỚC...
			cancel()
			if err != nil {
				// Agent giữ batch trong buffer đĩa và gửi lại sau (backoff + jitter).
				return status.Error(codes.Unavailable, "hệ thống đang quá tải, gửi lại sau")
			}
			lastSeq = t.Seq
		}
		select {
		case out <- &Command{AckUpToSeq: t.Seq, Kind: "ack"}: // ...RỒI MỚI ACK
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
```

Hợp đồng protobuf minh hoạ (đề xuất, chưa có trong repo):

```protobuf
syntax = "proto3";
package edr.agent.v1;

service AgentGateway {
  // Một stream hai chiều lâu dài: telemetry đi lên, lệnh/policy/ACK đi xuống.
  rpc Connect(stream AgentMessage) returns (stream ServerMessage);
  // Gia hạn cert, xác thực bằng cert hiện tại (mTLS).
  rpc Renew(RenewRequest) returns (RenewResponse);
}

message AgentMessage {
  oneof body {
    TelemetryBatch telemetry = 1;
    CommandResult result = 2;
    Heartbeat heartbeat = 3;
  }
}

message TelemetryBatch {
  uint64 seq = 1;
  repeated Event events = 2;
}

message Event {
  string event_id = 1; // UUIDv7, dùng để dedup
  int64 observed_at_unix_ms = 2;
  string kind = 3;
  bytes payload = 4;
}

message ServerMessage {
  oneof body {
    Ack ack = 1;
    Command command = 2;
    Policy policy = 3;
  }
}

message Ack { uint64 up_to_seq = 1; }
message Command { string command_id = 1; string kind = 2; bytes payload = 3; }
message Policy { uint64 version = 1; bytes body = 2; }
message CommandResult { string command_id = 1; bool ok = 2; string detail = 3; }
message Heartbeat { uint64 buffered_events = 1; uint64 dropped_events = 2; }
message RenewRequest { bytes csr_der = 1; }
message RenewResponse { bytes cert_der = 1; repeated bytes chain_der = 2; }
```

Lệnh cũng cần **at-least-once + idempotent** theo chiều ngược lại: `command_id` để agent không chạy một lệnh "cô lập máy" hai lần khi server gửi lại.

### 9.7 Mở rộng tới 10k–100k kết nối

Những giới hạn thật sự, theo thứ tự hay gặp:
- **File descriptor**: mỗi kết nối một FD. Go 1.19+ tự nâng soft limit `RLIMIT_NOFILE` lên hard limit khi khởi động (chưa kiểm lại nguyên văn release notes), nhưng hard limit vẫn phải nâng: `ulimit -n`, systemd `LimitNOFILE`, Docker `--ulimit nofile`, giá trị phải lớn hơn số kết nối cộng phần dư (file, socket ra MQ/DB). Xem thêm [Linux, Docker, Git](08-linux-docker-git.md).
- **Bộ nhớ**: goroutine (vài cái mỗi stream gRPC) + buffer HTTP/2/gRPC + trạng thái TLS + socket buffer kernel. Ước lượng định tính cỡ chục KB mỗi kết nối; **không có số chính thức, phải load test** (ghz, k6 với xk6-grpc) với đúng cấu hình. Đặt `GOMEMLIMIT` trong container để GC chủ động trước khi chạm giới hạn cgroup.
- **CPU cho handshake**: mTLS + PQ hybrid tốn CPU hơn TLS cổ điển; đợt reconnect hàng loạt là lúc đỉnh. Giảm bằng: kết nối sống lâu, resumption (an toàn vì đã dùng `VerifyConnection`), jitter khi reconnect, giới hạn tốc độ handshake.
- **conntrack và LB**: bảng conntrack trên node/NAT/LB có giới hạn; kết nối lâu dài chiếm entry lâu.
- **Phân bổ tải**: LB **L4** giữ mTLS end-to-end tới gateway (gateway tự xác minh cert agent); LB **L7** hiểu gRPC thì phải terminate TLS, khi đó cần chuyển danh tính đã xác minh vào backend một cách tin cậy, phức tạp hơn. Kết nối lâu dài làm L4 lệch tải sau khi scale out (replica mới không có kết nối nào); `MaxConnectionAge` buộc reconnect định kỳ giúp phân bổ lại.
- **Registry và broadcast**: registry 100.000 entry dưới một mutex vẫn ổn với tần suất add/remove thấp; nếu tranh chấp cao thì chia shard theo hash agent ID.
- **Quan sát**: số stream đang mở, tốc độ handshake, độ trễ ghi bền, độ sâu hàng đợi, số event bị bỏ do agent báo lên, số goroutine (Go 1.26 có metric `/sched/goroutines`), profile `goroutineleak` (Go 1.27) để bắt rò goroutine mỗi stream.

### 9.8 Chọn giao thức

| Tiêu chí | gRPC bidi stream | WebSocket | TCP tự viết |
|---|---|---|---|
| Hợp đồng dữ liệu | Protobuf, có version, sinh code | Tự định nghĩa (JSON, protobuf...) | Tự định nghĩa hết |
| Multiplex nhiều luồng | Có (nhiều stream trên một kết nối HTTP/2) | Tự làm | Tự làm |
| Backpressure | Flow control HTTP/2 sẵn | Chỉ có TCP; tự làm ở tầng ứng dụng | Tự làm |
| Heartbeat | Keepalive PING, GOAWAY sẵn | Ping/pong sẵn, chính sách tự làm | Tự làm |
| Deadline, mã lỗi chuẩn | Có (codes, status) | Tự làm | Tự làm |
| mTLS | `credentials.NewTLS` | Qua TLS của HTTPS | `tls.NewListener` |
| Qua proxy doanh nghiệp | Có thể bị chặn nếu proxy không hỗ trợ HTTP/2 | Dễ hơn (HTTP/1.1 Upgrade) | Khó, cần CONNECT |
| Hệ sinh thái | Interceptor, retry, health, reflection | Thư viện phong phú | Không có |
| Khi nào chọn | Mặc định hợp lý cho agent–server | Môi trường chỉ cho HTTP/1.1 | Tối ưu cực đoan, kiểm soát hoàn toàn framing |

Gợi ý kết hợp: gRPC cho control + telemetry; **HTTPS thường** cho tải file lớn (bản cập nhật agent, signature, rule) vì cache/CDN được, resume được, và kèm checksum + chữ ký số để agent tự kiểm (hỗ trợ cập nhật offline và rollback version như JD yêu cầu).

### Câu hỏi nhanh tự kiểm

1. Vì sao danh tính agent phải do server gán trong lúc ký cert?
2. Admin thu hồi agent đang có stream mở trên replica khác, làm sao cắt ngay?
3. Agent đặt keepalive 10s, server để mặc định thì chuyện gì xảy ra?
4. Vì sao phải ghi bền trước khi ACK? Dedup làm ở đâu?
5. Vì sao trong handler, Recv phải ở goroutine riêng và chỉ một goroutine được Send?
6. Ước lượng bộ nhớ cho 100.000 kết nối thế nào cho trung thực?

<details>
<summary>Đáp án</summary>

1. CSR do agent (có thể là kẻ tấn công) kiểm soát; chép danh tính từ CSR cho phép giả danh agent khác. Server sinh agent ID sau khi kiểm token và ghi vào SAN URI.
2. Ghi revoked vào DB, phát sự kiện qua pub/sub tới mọi replica; replica giữ stream tra registry agentID → cancel và huỷ với cause ErrRevoked; handler trả PermissionDenied. MaxConnectionAge và cert ngắn hạn là lưới an toàn.
3. Server có EnforcementPolicy.MinTime mặc định 5 phút; ping dày hơn thì server gửi GOAWAY "too_many_pings" và đóng kết nối (grpc-go tự nhân đôi Time của client sau đó). Phải phối hợp Time của client ≥ MinTime của server.
4. ACK trước khi ghi bền thì gateway crash là mất dữ liệu mà agent đã xoá khỏi buffer. Dedup theo event_id lưu bền (unique key hoặc bảng inbox), vì sau reconnect agent có thể sang replica khác.
5. Recv không tự thoát khi ctx dẫn xuất bị huỷ, nên phải chạy riêng để handler phản ứng qua select. grpc-go không cho SendMsg đồng thời từ nhiều goroutine, nên lệnh và ACK đi qua một channel vào một goroutine gửi duy nhất.
6. Liệt kê các thành phần (goroutine, buffer HTTP/2/gRPC, TLS, socket buffer), nói cỡ chục KB mỗi kết nối là ước lượng, và khẳng định phải load test (ghz, k6 xk6-grpc) để có số thật.
</details>

Nguồn:
- https://grpc.io/docs/guides/keepalive/
- https://pkg.go.dev/google.golang.org/grpc/keepalive
- https://pkg.go.dev/google.golang.org/grpc#ServerStream
- https://grpc.io/docs/guides/retry/
- https://www.rfc-editor.org/rfc/rfc9113#section-5.2
- https://osquery.readthedocs.io/en/stable/deployment/remote/
- https://spiffe.io/docs/latest/spiffe-about/spiffe-concepts/
- https://go.dev/doc/go1.19
- https://go.dev/doc/go1.4
- https://go.dev/doc/go1.27
- https://go.googlesource.com/go/+/HEAD/src/runtime/netpoll_epoll.go

---

## 10. Trong dự án: có gì, thiếu gì, spike đề xuất

### 10.1 Những gì có thật trong repo (nói được, chỉ được file)

| Chủ đề | Có gì | File |
|---|---|---|
| Timeout HTTP server | `ReadHeaderTimeout` 10s chống Slowloris; `ReadTimeout` 300s khớp Node | [cmd/api/main.go](../../cmd/api/main.go) dòng 157–179; [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go) dòng 99–104 |
| Timeout boot | `bootTimeout` 30s cho toàn chuỗi boot, tách khỏi ctx tín hiệu | [cmd/api/main.go](../../cmd/api/main.go) dòng 40–52 |
| Reverse proxy | Strangler proxy tự viết, `httputil.ReverseProxy` với `Rewrite`, mirror nền có timeout + WaitGroup + recover, hot-reload routes bằng `atomic.Pointer` + SIGHUP | [internal/proxy/proxy.go](../../internal/proxy/proxy.go), [internal/proxy/routes.go](../../internal/proxy/routes.go) |
| Circuit breaker | Port opossum 8.5.0, CLOSED/OPEN/HALF_OPEN, cửa sổ lăn bucket, timeout huỷ ctx, recover panic | [internal/platform/breaker/breaker.go](../../internal/platform/breaker/breaker.go) |
| Graceful shutdown | 3 pha 2s/20s/5s, hook song song, luôn trả về trong budget, khớp terminationGracePeriodSeconds | [internal/platform/lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go) |
| Supervisor reconnect | Goroutine supervise, NotifyClose, Mutex + atomic.Bool + Once | [internal/platform/mq/mq.go](../../internal/platform/mq/mq.go) |
| Việc nền | `WithoutCancel` + `WithTimeout`, bộ đếm thay WaitGroup | [internal/search/search_log.go](../../internal/search/search_log.go) |
| Rate limit | Phân tán bằng Redis: sliding window ZSET, token bucket Lua | [internal/platform/ratelimit/](../../internal/platform/ratelimit/) |
| Idempotency | Idempotency-Key kiểu Stripe | [internal/platform/idempotency/idempotency.go](../../internal/platform/idempotency/idempotency.go) |
| Pool kết nối DB | pgxpool `MaxConns` 30, ConnectTimeout | [internal/platform/pg/pool.go](../../internal/platform/pg/pool.go) |

### 10.2 Khoảng trống (không được nói là đã làm)

- **Không có TLS server, không có mTLS** trong code Go. TLS chỉ xuất hiện ở kết nối tới PostgreSQL nếu cấu hình. Trong dev, TLS (nếu có) do hạ tầng phía trước lo.
- **Không có gRPC, protobuf.**
- **Không có `-race` trong CI**, không có endpoint pprof.
- **Không có Dockerfile** trong repo Go (compose nằm ở repo Nest).
- Phần realtime (SP6, WebSocket/Socket.IO tự viết) và consumer/publisher RabbitMQ trong Go (SP4) **chưa làm**.
- Chưa benchmark Nest với Go; không nói "Go nhanh hơn X lần".

Cách nói thật khi bị hỏi về mTLS (mẫu, ngôi "em"):

> "Dự án flash-sale của em chưa có mTLS, vì đó là hệ thống web cho trình duyệt, TLS do hạ tầng phía trước lo. Phần mạng em làm thật là shadow proxy tự viết, timeout server chống Slowloris, mirror goroutine có trần thời gian, circuit breaker và shutdown ba pha. Về mTLS, em hiểu handshake TLS 1.3 thêm CertificateRequest, client gửi Certificate và CertificateVerify; trong Go em sẽ dùng RequireAndVerifyClientCert với ClientCAs là CA riêng của agent, kiểm danh tính và denylist trong VerifyConnection chứ không phải VerifyPeerCertificate, vì VerifyPeerCertificate không chạy khi resume. Em đã tự viết một bản thử nhỏ để kiểm đúng điều đó với Go 1.27."

Câu cuối chỉ được nói **sau khi** bạn đã tự làm spike ở 10.3.

### 10.3 Spike 1–2 ngày: toy mTLS agent–server (đề xuất)

Mục tiêu: có kinh nghiệm thật, code thật để nói, không phải đọc thuộc. Làm trong một repo riêng hoặc thư mục `spike/` (dự án đã có tiền lệ `spike/` cho Engine.IO), không đụng code production.

**Ngày 1: PKI và mTLS thuần**
1. Viết lệnh `pki init`: tạo root CA, CA server, CA agent (dùng code mục 7.5), lưu PEM (`encoding/pem`), khoá CA quyền 0600.
2. Viết `enroll` server (TLS một chiều, port riêng): nhận token + CSR, kiểm hash token, gán agent ID, ký cert 24 giờ, ghi vào một file JSON hoặc SQLite.
3. Viết gateway HTTPS mTLS với `ServerTLSConfig` (mục 8.3): `GetCertificate`, `GetConfigForClient`, `VerifyConnection`, denylist.
4. Viết agent: sinh khoá, enroll, gọi `/v1/ping` bằng mTLS, `GetClientCertificate` từ `atomic.Pointer`.
5. Kiểm chứng bằng test: cert hết hạn bị từ chối; cert do CA lạ ký bị từ chối; cert có EKU serverAuth bị từ chối; agent trong denylist bị từ chối kể cả khi resume (đếm số lần gọi VerifyPeerCertificate và VerifyConnection như 8.3).
6. Chạy `go test -race`.

**Ngày 2: gRPC stream và các tình huống khó**
1. Viết `.proto` (mục 9.6), sinh code bằng protoc-gen-go và protoc-gen-go-grpc.
2. Gateway gRPC với `credentials.NewTLS`, keepalive, `MaxConnectionAge`; handler theo mẫu 9.6 (Recv riêng, một Send, registry).
3. Agent: buffer event trong bộ nhớ (bản thử) với seq, chỉ xoá khi có ACK; reconnect với backoff của gRPC.
4. Tình huống phải demo được:
   - Thu hồi agent khi stream đang mở: gọi `Registry.Revoke`, agent nhận `PermissionDenied` và dừng retry.
   - Kill gateway giữa chừng: agent reconnect, gửi lại batch chưa ACK, server dedup theo event_id.
   - Sink chậm: thấy backpressure (Send của agent bị chặn, hoặc nhận `Unavailable`).
   - Xoay cert server khi đang chạy: kết nối mới thấy cert mới, kết nối cũ không đứt.
   - Agent ping quá dày (Time 10s, server MinTime 30s): quan sát GOAWAY too_many_pings.
5. Đo thô: số goroutine và heap khi có 1.000 agent giả lập (một process mở 1.000 kết nối) bằng `runtime.NumGoroutine` và `runtime/metrics`, ghi lại con số kèm cấu hình máy. Con số này là của **bản thử trên máy em**, nói đúng như vậy.

Sau spike, có thể bổ sung vào câu trả lời phỏng vấn: "em đã thử X và quan sát thấy Y" với X, Y là những gì thật sự chạy được.

### Câu hỏi nhanh tự kiểm

1. Kể ba thứ về mạng và concurrency mà dự án có thật, kèm file.
2. Kể ba khoảng trống liên quan JD trong mục này.
3. Trong spike, test nào chứng minh bạn hiểu bẫy resumption?

<details>
<summary>Đáp án</summary>

1. Ví dụ: `ReadHeaderTimeout` 10s trong `cmd/api/main.go`; mirror goroutine có `mirrorTimeout` 10s và WaitGroup trong `internal/proxy/proxy.go`; shutdown 3 pha trong `internal/platform/lifecycle/shutdown.go`; breaker port opossum trong `internal/platform/breaker/breaker.go`; supervisor reconnect trong `internal/platform/mq/mq.go`.
2. Không có TLS/mTLS server, không có gRPC/protobuf, không có `-race` trong CI (và không có pprof, không có Dockerfile trong repo Go).
3. Test đưa agent vào denylist rồi kết nối lại bằng session ticket: kết nối phải bị từ chối, và bộ đếm cho thấy VerifyConnection chạy ở mọi kết nối còn VerifyPeerCertificate không chạy ở kết nối resumed.
</details>

Nguồn:
- https://pkg.go.dev/crypto/tls
- https://pkg.go.dev/crypto/x509
- https://pkg.go.dev/google.golang.org/grpc
- https://grpc.io/docs/guides/auth/
- https://grpc.io/docs/guides/keepalive/
- https://go.dev/doc/articles/race_detector
