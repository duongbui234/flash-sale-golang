# Go, Node.js và PHP: hoạt động bên trong, ưu nhược điểm, và vì sao em chuyển NestJS sang Go

## Đọc file này để làm gì

Bạn đã làm NestJS (TypeScript) và PHP, mới chuyển sang Go qua dự án flash-sale-golang. Người phỏng vấn vị trí Backend Engineer – EDR Server gần như chắc chắn sẽ hỏi ba kiểu câu:

1. "Node một luồng sao lại nhanh? Go khác gì?" (kiểm tra bạn có hiểu runtime hay chỉ thuộc khẩu hiệu).
2. "PHP xử lý 1.000 request đồng thời thế nào?" (kiểm tra bạn hiểu mô hình process).
3. "Vì sao bạn viết lại NestJS sang Go?" (kiểm tra tư duy kỹ thuật và sự trung thực).

File này giải thích từ gốc: mỗi runtime làm gì khi request tới, vì sao nó nhanh hay chậm ở từng loại việc, rồi so sánh, rồi soạn sẵn câu trả lời gắn với dự án. Phần Go ở đây chỉ đủ để so sánh; chi tiết scheduler, channel, GC nằm ở [Kiến thức Go](02-kien-thuc-go.md) và [Concurrency, mạng, TLS](04-concurrency-network-tls.md).

Quy ước độ chắc chắn: dữ kiện có link "Nguồn:" là đã đối chiếu tài liệu chính thức. Chỗ ghi "(kiến thức chung, chưa dẫn nguồn)" là kiến thức phổ biến nhưng chưa mở được tài liệu gốc khi soạn; khi nói trong phỏng vấn thì nói được, nhưng đừng đưa con số cụ thể nếu không chắc.

Phiên bản tính tới 19/12/2026: Go mới nhất 1.27.5 (repo khai `go 1.25.0`), Node 26 là LTS mới nhất, PHP 8.6.

## Mục lục

1. [Bức tranh tổng: ba mô hình thực thi](#1-bức-tranh-tổng-ba-mô-hình-thực-thi)
2. [Node.js chi tiết](#2-nodejs-chi-tiết)
3. [PHP chi tiết](#3-php-chi-tiết)
4. [Go chi tiết (bản rút gọn để so sánh)](#4-go-chi-tiết-bản-rút-gọn-để-so-sánh)
5. [Bảng so sánh lớn](#5-bảng-so-sánh-lớn)
6. [JS một luồng mà nhanh nhờ event loop, Go dùng goroutine thay thế](#6-js-một-luồng-mà-nhanh-nhờ-event-loop-go-dùng-goroutine-thay-thế)
7. [Khi nào chọn cái nào](#7-khi-nào-chọn-cái-nào)
8. [Vì sao em migrate NestJS sang Go](#8-vì-sao-em-migrate-nestjs-sang-go)
9. [Kiến thức cốt lõi mỗi ngôn ngữ người phỏng vấn hay hỏi](#9-kiến-thức-cốt-lõi-mỗi-ngôn-ngữ-người-phỏng-vấn-hay-hỏi)

---

## 1. Bức tranh tổng: ba mô hình thực thi

### 1.1 Một câu cho mỗi runtime

| Runtime | Một câu | Đơn vị đồng thời | Ai lập lịch |
|---|---|---|---|
| PHP-FPM (cổ điển) | Mỗi request chiếm trọn một process worker từ đầu tới cuối, xong thì vứt sạch trạng thái (share-nothing). | Process | Kernel (OS scheduler) |
| Node.js | Mã JavaScript của bạn chạy trên một thread duy nhất; I/O được giao cho OS (epoll/kqueue/IOCP) hoặc thread pool của libuv, thread JS chỉ điều phối callback. | Callback / Promise trên một event loop | Event loop (libuv), hợp tác: chỉ nhường ở `await` hoặc khi callback trả về |
| Go | Mỗi request là một goroutine (stack khởi đầu 2 KB), hàng nghìn goroutine được runtime xếp lên số ít OS thread trên mọi core; I/O mạng đi qua netpoller nên code viết kiểu blocking mà thread không bị block. | Goroutine | Runtime Go (scheduler G-M-P), có preemption |

Ba khái niệm cần phân biệt ngay từ đầu (kiến thức chung, theo cách Rob Pike hay nói):

- **Concurrency** (đồng thời): cấu trúc chương trình thành nhiều việc độc lập có thể đan xen nhau.
- **Parallelism** (song song): thật sự chạy nhiều việc cùng một lúc trên nhiều core.
- Node có concurrency nhưng mã JS không parallel (trừ khi dùng `worker_threads`). PHP-FPM có parallelism ở mức process nhưng mỗi process không concurrent. Go có cả hai trong cùng một process.

### 1.2 PHP-FPM: process-per-request, share-nothing

```
                 ┌──────────────────────────── máy chủ ─────────────────────────────┐
 client ──HTTP──▶│ nginx ──FastCGI (unix socket / TCP, listen.backlog)──┐            │
                 │                                                      ▼            │
                 │                              ┌──────── php-fpm master ────────┐   │
                 │                              │ quản lý pool, không chạy code   │   │
                 │                              └──┬─────────┬─────────┬─────────┘   │
                 │                                 ▼         ▼         ▼             │
                 │                             worker 1  worker 2 … worker N         │
                 │                             (1 req)   (1 req)   (N = pm.max_children)
                 │                                 │                                 │
                 │                     OPcache (shared memory: opcode đã biên dịch)  │
                 └──────────────────────────────────────────────────────────────────┘
 Mỗi worker: nhận request → bootstrap framework → chạy → trả → giải phóng mọi thứ → nhận request kế.
 Worker đang chờ DB thì NGỒI CHỜ, không phục vụ ai khác.
```

**Chuyện gì xảy ra khi 1.000 request đồng thời tới?** Giả định minh hoạ: `pm = static`, `pm.max_children = 50`, mỗi request tốn 50 ms chờ DB và 2 ms CPU.

1. nginx nhận 1.000 kết nối HTTP (nginx là event-driven nên giữ 1.000 kết nối là chuyện nhỏ).
2. nginx mở FastCGI tới FPM. Chỉ 50 worker rảnh, nên 50 request được nhận ngay. Theo tài liệu, `pm.max_children` chính là "giới hạn số request đồng thời được phục vụ".
3. Các kết nối còn lại xếp hàng ở backlog của socket FPM (`listen.backlog`, mặc định 511 trên Linux). Phần vượt backlog có thể bị từ chối kết nối và nginx trả 502 hoặc timeout (hành vi cụ thể phụ thuộc socket unix hay TCP và cấu hình kernel; kiến thức chung).
4. Mỗi worker chạy request trong khoảng 52 ms, trong đó 50 ms là ngồi chờ DB: process vẫn chiếm RAM, chiếm slot, không làm gì.
5. Tính nhẩm lý tưởng: 50 worker, mỗi request 52 ms, thông lượng trần khoảng 50 / 0,052 ≈ 960 request/giây. Request cuối cùng trong lô 1.000 phải chờ khoảng 1 giây. Muốn nhanh hơn thì thêm worker, nhưng mỗi worker là một process tốn vài chục MB (con số phụ thuộc ứng dụng, phải đo bằng `ps`), nên RAM là trần.
6. Đổi lại: một request lỗi nặng (lặp vô hạn, rò bộ nhớ) chỉ làm hỏng đúng worker đó; `request_terminate_timeout` và `pm.max_requests` dọn dẹp được.

### 1.3 Node.js: một luồng JS + event loop + thread pool libuv

```
            ┌─────────────────────────── một process Node ───────────────────────────┐
            │                                                                         │
            │   ┌─────────── main thread (thread JS duy nhất) ───────────┐            │
            │   │  V8: chạy mã JS của bạn                                 │            │
            │   │  event loop (libuv): timers → pending → poll → check → close        │
            │   │  sau mỗi callback: xả process.nextTick, rồi Promise microtask       │
            │   └───────┬────────────────────────────────┬───────────────┘            │
            │           │ socket (TCP, HTTP, pg, redis)   │ fs, dns.lookup, crypto     │
            │           ▼                                 │ pbkdf2/scrypt, zlib        │
            │   OS async: epoll (Linux) /                 ▼                            │
            │   kqueue (macOS) / IOCP (Windows)   thread pool libuv (mặc định 4,       │
            │   không tốn thread nào để chờ        tối đa 1024, UV_THREADPOOL_SIZE)    │
            │                                                                         │
            │   Thread nền khác của V8: GC, biên dịch JIT (không chạy mã JS của bạn)   │
            └─────────────────────────────────────────────────────────────────────────┘
```

**Chuyện gì xảy ra khi 1.000 request đồng thời tới?** Cùng giả định: mỗi request 50 ms chờ DB, 2 ms CPU. Giả sử pool kết nối PG có 30 connection (Nest của dự án dùng `pg.Pool` max 30; con số này được giữ nguyên ở Go, xem [pool.go](../../internal/platform/pg/pool.go)).

1. Kernel nhận 1.000 kết nối; libuv đăng ký các socket với epoll. Không có thread nào bị tạo thêm.
2. Mỗi khi có dữ liệu trên một socket, poll phase gọi callback của http parser, rồi tới handler của bạn (với NestJS là cả chuỗi middleware, guard, interceptor, pipe, controller).
3. Handler chạy JS tới `await db.query(...)`. Driver gửi câu query lên socket PG (non-blocking) và trả về một Promise. Hàm async "tạm dừng": phần sau `await` được lưu thành continuation trên heap. Thread JS rảnh, lấy callback kế tiếp.
4. Chỉ 30 query chạy thật trên PG; 970 request còn lại chờ trong hàng đợi của pool (một mảng callback trong JS, gần như không tốn gì).
5. Khi PG trả kết quả, epoll báo, poll phase chạy callback của driver, Promise resolve, phần sau `await` chạy như microtask.
6. Điểm yếu: phần CPU 2 ms của cả 1.000 request đều xếp hàng trên MỘT thread. 1.000 × 2 ms = 2 giây CPU tuần tự. Kể cả khi DB trả tức thì, request cuối vẫn chờ khoảng 2 giây. Và nếu một request lặp vô hạn (như NB-058 của dự án, xem 2.6), cả 1.000 request treo.
7. Bộ nhớ mỗi request đồng thời rẻ: vài object, closure, Promise trên heap chung (không có số chính thức).

### 1.4 Go: goroutine M:N + netpoller

```
            ┌──────────────────────────── một process Go ────────────────────────────┐
            │  net/http: mỗi kết nối một goroutine (G)                               │
            │                                                                         │
            │   G G G G G G … (hàng nghìn, stack khởi đầu 2 KB, tự lớn)               │
            │      │ xếp vào run queue                                                │
            │   ┌──▼───┐  ┌──────┐  ┌──────┐  ┌──────┐   P = "giấy phép" chạy mã Go,   │
            │   │ P0   │  │ P1   │  │ P2   │  │ P3   │   số P = GOMAXPROCS (= số core,  │
            │   │runq  │  │runq  │  │runq  │  │runq  │   từ Go 1.25 tôn trọng cgroup)   │
            │   └──┬───┘  └──┬───┘  └──┬───┘  └──┬───┘   runq cục bộ 256 slot + runnext │
            │      M0        M1        M2        M3      M = OS thread                  │
            │                                                                         │
            │   netpoller (epoll/kqueue/IOCP): G chờ socket bị "park", M chạy G khác;   │
            │   socket sẵn sàng thì G quay lại run queue.                              │
            │   sysmon: lấy lại P của M kẹt syscall, ép preempt G chạy quá 10 ms        │
            └─────────────────────────────────────────────────────────────────────────┘
```

**Chuyện gì xảy ra khi 1.000 request đồng thời tới?** Cùng giả định, máy 8 core, pgxpool `MaxConns` 30.

1. `http.Server.Serve` accept từng kết nối và tạo một goroutine cho mỗi kết nối (tài liệu nguồn `net/http/server.go`: "creating a new service goroutine for each"). 1.000 goroutine, stack khởi đầu 2 KB mỗi cái; thực tế mỗi kết nối còn có buffer đọc/ghi của net/http nên tốn hơn (không có số chính thức).
2. Handler viết tuần tự: `rows, err := pool.Query(ctx, ...)`. Không có `async/await`.
3. 30 goroutine lấy được connection, gửi query. Khi chờ PG trả lời, `conn.Read` gặp socket chưa có dữ liệu, runtime đăng ký fd với netpoller và park goroutine. OS thread M không bị block, nó lấy goroutine khác chạy.
4. 970 goroutine còn lại chờ connection trong pool (park trên cơ chế đồng bộ của pool, không chiếm thread).
5. Phần CPU 2 ms mỗi request được chia trên 8 P: 2 giây CPU chia 8 core, khoảng 0,25 giây (tính nhẩm lý tưởng, chưa tính GC và tranh chấp).
6. Nếu một goroutine lặp vô hạn: nó chiếm 100% một P, 7 P còn lại vẫn phục vụ; nhờ preemption bất đồng bộ (Go 1.14), ngay cả các goroutine cùng P cũng không bị bỏ đói. Vẫn là bug (đốt một core) nhưng không làm sập cả server.
7. Điểm phải trả: các goroutine chia sẻ bộ nhớ trong một process, nên mọi state dùng chung phải đồng bộ (mutex, atomic, channel) và nên chạy `-race`.

### 1.5 Điều cả ba giống nhau mà hay bị quên

- **Cơ sở dữ liệu thường là trần thật.** Cả Node và Go đều xếp hàng ở pool 30 connection. Runtime nhanh hơn không làm PG trả lời nhanh hơn. Vì vậy câu "đổi sang Go cho nhanh" phải đi kèm đo đạc.
- **Node và Go dùng cùng loại cơ chế của OS** (epoll/kqueue/IOCP). Khác biệt là Node lộ cơ chế đó ra thành callback/Promise và chỉ có một thread chạy mã của bạn; Go giấu nó sau API blocking và có nhiều thread.
- **PHP-FPM dựa hoàn toàn vào kernel** để lập lịch process; đơn giản, cô lập tốt, nhưng mỗi đơn vị đồng thời đắt.

### Câu hỏi nhanh tự kiểm

<details>
<summary>1. Với PHP-FPM <code>pm.max_children = 50</code>, request thứ 51 đi đâu?</summary>
Xếp hàng ở backlog socket của FPM (mặc định 511 trên Linux) chờ worker rảnh; vượt backlog có thể bị từ chối và nginx trả lỗi.
</details>

<details>
<summary>2. Trong Node, 1.000 request đang chờ DB tốn bao nhiêu thread?</summary>
Không thêm thread nào: socket được theo dõi bằng epoll; continuation của mỗi request nằm trên heap.
</details>

<details>
<summary>3. Trong Go, goroutine chờ socket có giữ OS thread không?</summary>
Không. Nó bị park qua netpoller, M chạy goroutine khác. Khác với syscall file blocking: lúc đó M bị giữ, nhưng P được handoff sang M khác.
</details>

<details>
<summary>4. Vì sao câu "Node đơn luồng" chưa chính xác?</summary>
Chỉ mã JS của bạn chạy trên một thread. Process còn có thread pool libuv và thread nền của V8 (GC, JIT).
</details>

Nguồn: [Node.js: Don't Block the Event Loop](https://nodejs.org/en/learn/asynchronous-work/dont-block-the-event-loop) · [libuv: Thread pool](https://docs.libuv.org/en/v1.x/threadpool.html) · [PHP manual: FPM configuration](https://www.php.net/manual/en/install.fpm.configuration.php) · [Go FAQ](https://go.dev/doc/faq) · [runtime/proc.go](https://go.dev/src/runtime/proc.go) · [runtime/stack.go](https://go.dev/src/runtime/stack.go) · [net/http/server.go](https://go.dev/src/net/http/server.go) · [Go 1.25 Release Notes](https://go.dev/doc/go1.25) · [Go 1.14 Release Notes](https://go.dev/doc/go1.14)

---

## 2. Node.js chi tiết

### 2.1 Phiên bản hiện hành (12/2026)

- Node 26 "Lithium" phát hành 05/05/2026, vào LTS tháng 10/2026, là LTS mới nhất. Node 24 "Krypton" và Node 22 "Jod" vẫn là LTS; Node 20 đã EOL; Node 25 đã EOL; Node 27 đang alpha. Tài liệu khuyên production chỉ dùng bản Active hoặc Maintenance LTS.
- Node 26.0.0 mang V8 14.6, Temporal API bật mặc định, Undici 8.0.2 (nền của `fetch()`), bỏ `http.Server.prototype.writeHeader()`, bỏ các module `_stream_*` cũ, `module.register()` bị runtime-deprecate, `NODE_MODULE_VERSION` 147 (addon native phải build lại).

Nguồn: [Node.js Releases](https://nodejs.org/en/about/previous-releases) · [Node.js 26.0.0 release](https://nodejs.org/en/blog/release/v26.0.0)

### 2.2 V8: từ mã JS tới mã máy

V8 là engine JavaScript (của Chrome) mà Node nhúng vào. V8 không chạy JS bằng một cách duy nhất mà có bốn tầng, càng lên cao càng tối ưu mạnh nhưng biên dịch càng tốn:

| Tầng | Vai trò | Ghi chú |
|---|---|---|
| Ignition | Interpreter: biên dịch JS ra bytecode rồi thông dịch; đồng thời ghi lại type feedback (object có hình dạng gì, biến thường mang kiểu gì) | Khởi động nhanh, chạy chậm nhất |
| Sparkplug | Baseline JIT (2021): dịch bytecode sang mã máy gần như tức thì, không tối ưu sâu | Nhanh hơn Ignition khoảng 45% trên JetStream, 41% trên Speedometer |
| Maglev | JIT tối ưu tầng giữa (SSA + CFG), ship từ Chrome M117 | Biên dịch chậm hơn Sparkplug khoảng 10 lần nhưng nhanh hơn TurboFan khoảng 10 lần |
| TurboFan | JIT tối ưu đỉnh cho hàm rất nóng | Mã nhanh nhất, biên dịch tốn nhất |

**Type feedback và deoptimization.** JIT tối ưu dựa trên giả định rút ra từ quá khứ. Ví dụ nếu `o.x` luôn gặp object cùng một "shape", Maglev chỉ phát một lệnh kiểm shape rồi đọc field ở offset cố định. Khi giả định bị phá (một biến "trông như hằng" bị gán lại, một object có shape khác đi qua), mã máy bị vô hiệu và V8 **deoptimize** về interpreter, sau đó có thể tối ưu lại.

**Hidden classes (shapes) và inline cache** (kiến thức chung, chưa dẫn nguồn trong phiên). JS là ngôn ngữ động, nhưng V8 gán cho mỗi object một hidden class mô tả bố cục thuộc tính. Object tạo cùng thứ tự thuộc tính dùng chung hidden class, nên chỗ truy cập `o.x` có thể cache offset (inline cache). Nếu một chỗ gặp 1 shape: monomorphic, rất nhanh; vài shape: polymorphic; quá nhiều: megamorphic, chậm. Hệ quả thực hành:

```js
// Tốt: cùng thứ tự thuộc tính, cùng shape
function taoDiem(x, y) { return { x, y }; }

// Không tốt: thêm/xoá thuộc tính động làm đổi shape
const p = {};
p.x = 1;
if (dieuKien) p.y = 2;  // một số object có y, số khác không
delete p.x;             // delete thường đẩy object sang chế độ "dictionary", chậm
```

Liên hệ phỏng vấn: đây là lý do code TypeScript với class/interface rõ ràng thường chạy ổn định hơn code tạo object tuỳ hứng, dù TypeScript bị xoá kiểu lúc chạy.

Nguồn: [V8 blog: Maglev](https://v8.dev/blog/maglev)

### 2.3 libuv và event loop

libuv là thư viện C cung cấp event loop, I/O bất đồng bộ đa nền tảng và thread pool cho Node.

**Các phase của một vòng event loop**, theo thứ tự, mỗi phase có hàng FIFO riêng:

```
   ┌───────────────────────────┐
┌─▶│          timers           │  callback setTimeout / setInterval đã tới hạn
│  └─────────────┬─────────────┘
│  ┌─────────────▼─────────────┐
│  │     pending callbacks     │  callback I/O bị hoãn từ vòng trước (vd lỗi TCP ECONNREFUSED)
│  └─────────────┬─────────────┘
│  ┌─────────────▼─────────────┐
│  │       idle, prepare       │  nội bộ libuv
│  └─────────────┬─────────────┘
│  ┌─────────────▼─────────────┐
│  │           poll            │  lấy sự kiện I/O mới, chạy gần như mọi callback I/O;
│  │                           │  có thể BLOCK ở đây chờ I/O khi không còn việc
│  └─────────────┬─────────────┘
│  ┌─────────────▼─────────────┐
│  │           check           │  callback setImmediate
│  └─────────────┬─────────────┘
│  ┌─────────────▼─────────────┐
└──┤      close callbacks      │  socket.on('close'), ...
   └───────────────────────────┘
   Giữa MỖI callback: xả hàng process.nextTick, rồi hàng Promise microtask.
```

Chi tiết poll phase: nếu hàng poll rỗng và có `setImmediate` đang chờ thì đi tiếp sang check; nếu không có thì chờ callback I/O tới. Khi hết hàng poll, loop kiểm timer đã tới hạn để quay về chạy timers.

**Thay đổi ở libuv 1.45.0 (Node 20):** từ bản này, timers chạy **sau** poll trong mỗi vòng (trước đó chạy trước poll); libuv vẫn chạy timers một lần trước khi vào loop để giữ tương thích. Đây là chi tiết hay bị hỏi mẹo khi người phỏng vấn đọc tài liệu cũ: sơ đồ "timers đứng đầu vòng" vẫn đúng về thứ tự liệt kê, nhưng thời điểm kiểm timer đã dịch.

**`setTimeout(fn, 0)` vs `setImmediate(fn)`:**
- Ở main module: thứ tự **không xác định**, phụ thuộc hiệu năng process (lúc vào loop, mốc 1 ms của timer có thể đã qua hoặc chưa).
- Trong một callback I/O (ví dụ bên trong `fs.readFile`): `setImmediate` **luôn** chạy trước, vì sau poll là check, còn timer phải đợi vòng sau.

```js
const fs = require('node:fs');
fs.readFile(__filename, () => {
  setTimeout(() => console.log('timeout'), 0);
  setImmediate(() => console.log('immediate'));
});
// Luôn in: immediate, rồi timeout
```

**`process.nextTick`** không thuộc event loop: hàng `nextTickQueue` được xả ngay sau khi operation hiện tại xong, bất kể đang ở phase nào. Gọi `nextTick` đệ quy có thể "bỏ đói" I/O vì loop không bao giờ tới được poll. Tài liệu Node nói tên hai hàm `nextTick` và `setImmediate` "lẽ ra nên đổi cho nhau" và khuyên dùng `setImmediate` trong mọi trường hợp.

Nguồn: [Node.js: Event Loop, Timers, and process.nextTick()](https://nodejs.org/en/learn/asynchronous-work/event-loop-timers-and-nexttick)

### 2.4 Microtask và macrotask: câu đố thứ tự in

Thuật ngữ (kiến thức chung): "macrotask" là callback chạy theo phase của loop (timer, I/O, `setImmediate`, close). "Microtask" là việc chạy chen giữa hai macrotask: hàng `process.nextTick` (riêng của Node) và hàng Promise (`.then`, `.catch`, phần tiếp sau `await`, `queueMicrotask`). Sau mỗi macrotask, Node xả hết `nextTick` rồi xả hết Promise microtask, lặp cho tới khi cả hai rỗng, rồi mới sang callback kế tiếp.

```js
// file: thu-tu.cjs (CommonJS)
setTimeout(() => console.log('1 timeout'), 0);
setImmediate(() => console.log('2 immediate'));
Promise.resolve().then(() => console.log('3 promise'));
process.nextTick(() => console.log('4 nextTick'));
queueMicrotask(() => console.log('5 queueMicrotask'));
console.log('6 sync');

(async () => {
  console.log('7 async trước await');
  await null;
  console.log('8 async sau await');
})();
console.log('9 sync cuối');
```

Kết quả mong đợi khi chạy bằng `node thu-tu.cjs` (kiến thức chung, chưa dẫn nguồn trong phiên):

```
6 sync
7 async trước await
9 sync cuối
4 nextTick
3 promise
5 queueMicrotask
8 async sau await
1 timeout        ┐ hai dòng này có thể đảo nhau ở main module
2 immediate      ┘ (thứ tự không xác định, theo tài liệu Node)
```

Giải thích từng bước:
1. Mã đồng bộ chạy hết trước: `6`, rồi hàm async chạy đồng bộ tới `await` đầu tiên nên in `7`, rồi `9`.
2. Kết thúc script (một "operation"), Node xả `nextTick` trước: `4`.
3. Xả Promise microtask theo thứ tự đăng ký: `3`, `5`, rồi continuation sau `await null`: `8`.
4. Vào event loop: timer và immediate, thứ tự không xác định ở main module.

**Sắc thái ESM:** nếu cùng mã đó chạy dưới dạng ES module (`.mjs` hoặc `"type": "module"`), mã top-level của module được đánh giá bên trong một Promise job, nên khi script kết thúc thì hàng Promise đang được xả và `3 promise`, `5 queueMicrotask`, `8 ...` có thể in **trước** `4 nextTick`. Đây là sắc thái hay gặp nhưng chưa có nguồn chính thức mở được khi soạn; khi trả lời nên nói "trong CommonJS thì nextTick trước, ESM có thể khác".

**Bẫy:** `await` không tạo thread. Một hàm `async` chứa vòng `for` CPU nặng vẫn chặn loop từ đầu tới `await` kế tiếp:

```js
async function xuLy() {
  let tong = 0;
  for (let i = 0; i < 5e9; i++) tong += i;   // chặn loop vài giây, mọi request khác treo
  await luuDB(tong);
}
```

### 2.5 Thread pool của libuv: ai dùng, ai không

- Mặc định **4 thread**, đổi bằng biến môi trường `UV_THREADPOOL_SIZE` lúc khởi động, tối đa **1024** (từ libuv 1.30.0, trước đó là 128). Pool là **global**, dùng chung cho mọi loop trong process.
- API đi qua thread pool: `dns.lookup()`, `dns.lookupService()`; mọi API `fs` trừ `fs.FSWatcher()` và các bản sync; `crypto.pbkdf2()`, `crypto.scrypt()`, `crypto.randomBytes()`, `crypto.randomFill()`, `crypto.generateKeyPair()`; mọi API `zlib` trừ bản sync; C++ addon gửi việc bằng `uv_queue_work()`.
- API **không** đi qua thread pool: I/O mạng (TCP, UDP, HTTP, kết nối PG/Redis). Socket được OS theo dõi qua epoll (Linux), kqueue (macOS), event ports (Solaris), IOCP (Windows), không tốn thread nào để chờ.

Hệ quả hay bị hỏi:
- "100 request đọc file cùng lúc với pool 4 thread thì sao?" Chúng xếp hàng 4 cái một. Có thể tăng `UV_THREADPOOL_SIZE`.
- `dns.lookup` cũng dùng pool. Nếu DNS chậm, 4 thread kẹt chờ DNS và các thao tác `fs`, `crypto.pbkdf2` cũng phải chờ theo. Đây là kiểu nghẽn khó đoán.
- Giữ độ dài mỗi việc trong pool đều nhau: một `fs.readFile` file khổng lồ chiếm một worker rất lâu.
- Thư viện `bcrypt` (native) chạy bản async trên thread pool, cạnh tranh 4 thread với fs/dns; `bcryptjs` thuần JS chạy trên main thread nên chặn loop (kiến thức chung). Trong dự án, comment ở [matkhau.go](../../internal/iam/auth/matkhau.go) ghi Nest dùng bcrypt 6.0.0 bản native; phía Go dùng `golang.org/x/crypto/bcrypt`, mỗi lần băm chạy trên goroutine của request và được scheduler rải lên mọi core.

Nguồn: [libuv: Thread pool](https://docs.libuv.org/en/v1.x/threadpool.html) · [Node.js: Don't Block the Event Loop](https://nodejs.org/en/learn/asynchronous-work/dont-block-the-event-loop)

### 2.6 Vì sao một luồng lại nhanh với I/O, và vì sao CPU-bound chặn tất cả

**Vì sao nhanh với I/O.** Triết lý của Node, theo tài liệu chính thức: event loop để **điều phối**, không để **làm việc**. Ba lý do cụ thể:

1. **Non-blocking:** thread JS không bao giờ ngồi chờ socket; OS báo khi có dữ liệu.
2. **Không context switch theo request:** mô hình thread-per-request (Java servlet cổ điển, Apache prefork) tốn chi phí kernel chuyển thread mỗi khi một request chờ I/O. Node phục vụ nhiều client bằng ít thread nên tránh được chi phí này.
3. **Bộ nhớ nhỏ mỗi kết nối:** không có stack thread riêng cho mỗi request (thread OS trên Linux thường giữ vùng stack ảo cỡ MB; kiến thức chung), chỉ có closure và Promise trên heap.

Đổi lại: **mỗi callback phải ngắn**. Nếu một callback chạy 1 giây, thì trong 1 giây đó không request nào khác được nhận, không timer nào chạy, không health check nào trả lời.

**Những thứ chặn event loop** (ví dụ chính thức):
- Regex ReDoS: `/(\/.+)+$/` với chuỗi 100 dấu `/` có thể chặn "effectively forever" do backtracking bùng nổ.
- JSON lớn: `JSON.stringify` một chuỗi 50 MB mất khoảng 0,7 s, `JSON.parse` khoảng 1,3 s. Trong thời gian đó server đứng im.
- API sync trên server: `crypto.pbkdf2Sync`, `zlib.inflateSync`, mọi `fs.*Sync`, `child_process.execSync`.
- Vòng lặp tính toán thuần JS, bcrypt thuần JS (`bcryptjs`), băm/nén tự viết.

**Câu chuyện thật của dự án: NB-058.** Trong [nest-bugs.md](../nest-bugs.md) (dòng NB-058), endpoint anonymize user của Nest nhận trường `reason`. Nếu `reason` chứa một object được dựng giả theo định dạng nội bộ của Prisma (`{"__prismaRawParameters__":true, ... "$type":"Decimal", ... "d":[1,0]}`), Prisma gọi `new Decimal(value)`, decimal.js chép các trường `s`, `e`, `d` rồi `toJSON` **lặp vô hạn sau khi UPDATE đã chạy**. Kết quả: request không bao giờ trả, event loop bị chặn với mọi request khác, Nest ngừng phục vụ toàn bộ người dùng cho tới khi khởi động lại, và user bị scrub nửa vời. Chỉ ADMIN (hoặc token thoả điều kiện của NB-050) gửi được. Phía Go không port hành vi này: đăng ký sai khác có chủ đích ID-036 trong [intentional-diffs.md](../intentional-diffs.md), Go trả 500 **trước** UPDATE và rollback. Corpus kiểm thử chạy ca treo trong tiến trình con có hạn giờ để không làm treo bộ test.

Cách kể trong phỏng vấn: "Một request của một admin làm cả process Node đứng vì một vòng lặp CPU trong thư viện. Đó là đặc tính của mô hình một luồng JS, không phải lỗi riêng của Prisma. Trong Go, cùng bug đó chỉ đốt một core; các goroutine khác vẫn được phục vụ."

**Cách xử lý CPU-bound trong Node:**

| Cách | Cơ chế | Khi dùng | Đánh đổi |
|---|---|---|---|
| Partition | Chia việc thành mẩu nhỏ, nhường loop bằng `setImmediate` giữa các mẩu | Vòng lặp dài có thể cắt | Code rối hơn, tổng thời gian dài hơn |
| Offload sang thread pool | C++ addon dùng worker pool (vd `bcrypt` native, `crypto.scrypt` async) | Có sẵn bản async native | Cạnh tranh 4 thread mặc định |
| `worker_threads` | Thread chạy V8 isolate riêng trong cùng process, giao tiếp bằng `postMessage` hoặc `SharedArrayBuffer` (kiến thức chung) | Tính toán nặng, xử lý ảnh, parse lớn | Chi phí serialize dữ liệu giữa thread; không chia sẻ object JS thường |
| `cluster` / pm2 cluster mode | N process, mỗi process một event loop, chia nhau một port (kiến thức chung) | Tận dụng nhiều core cho HTTP | N lần bộ nhớ; state in-memory không chia sẻ (cần Redis) |
| Tách service | Đẩy việc nặng sang service riêng (có thể viết bằng Go/Rust) qua queue | Việc nặng định kỳ hoặc chiếm nhiều CPU | Thêm hạ tầng, thêm độ trễ |
| Chặn đầu vào | Giới hạn kích thước body, độ sâu JSON, tránh regex nguy hiểm, validate kiểu | Luôn luôn | Cần kỷ luật |

Tài liệu Node cảnh báo không spawn một process cho mỗi client (fork bomb) và nhắc offload luôn tốn chi phí serialize.

Liên hệ dự án: phía Go có `platform/jsbody`, bản port `JSON.parse` của V8 viết không đệ quy (comment trong `parse.go`: độ sâu chỉ tốn bộ nhớ heap, không tràn stack), đọc thân request có giới hạn kích thước, và có fuzz test `FuzzKiemCuPhap_KhopParse` chạy 30 giây trong CI ([jsbody](../../internal/platform/jsbody)); NB-058 được chặn bằng cách kiểm `reason` trước khi ghi.

Nguồn: [Node.js: Don't Block the Event Loop](https://nodejs.org/en/learn/asynchronous-work/dont-block-the-event-loop) · repo `docs/nest-bugs.md` (NB-058), `docs/intentional-diffs.md` (ID-036)

### 2.7 V8 GC (kiến thức chung, chưa dẫn nguồn trong phiên)

- GC phân thế hệ: **young generation** (object mới, dọn bằng Scavenger kiểu semi-space: chép object còn sống sang nửa kia, rất nhanh và thường xuyên) và **old generation** (object sống lâu, dọn bằng Mark-Sweep-Compact).
- Dự án Orinoco của V8 làm phần lớn việc GC song song, tăng dần (incremental) và đồng thời (concurrent) với mã JS để giảm thời gian dừng.
- Giới hạn heap cũ chỉnh bằng `--max-old-space-size` (MB). Giá trị mặc định phụ thuộc phiên bản và RAM nên đừng đọc số cụ thể khi phỏng vấn. Trong container, phải đặt giới hạn này thấp hơn memory limit của pod, nếu không process có thể bị OOM-kill trước khi GC kịp làm việc.
- So với Go: Go GC không phân thế hệ, không di chuyển object (non-moving), đồng thời; điều chỉnh bằng `GOGC` và `GOMEMLIMIT` (xem [Kiến thức Go](02-kien-thuc-go.md)).

### 2.8 Streams và backpressure

Backpressure (áp lực ngược) là cơ chế để bên sinh dữ liệu nhanh không làm tràn bộ nhớ của bên tiêu thụ chậm. Trong Node (kiến thức chung):

- `writable.write(chunk)` trả `false` khi buffer nội bộ vượt `highWaterMark`; bên ghi phải dừng và chờ sự kiện `'drain'`.
- `stream.pipeline()` tự lo backpressure và lan lỗi, tự huỷ các stream khi một stream lỗi. Nên dùng thay vì `.pipe()` thủ công.

```js
const { pipeline } = require('node:stream/promises');
const fs = require('node:fs');
const zlib = require('node:zlib');

async function nenFile(vao, ra) {
  await pipeline(
    fs.createReadStream(vao),
    zlib.createGzip(),          // chạy trên thread pool libuv
    fs.createWriteStream(ra),
  );
}
```

Tương đương Go: `io.Reader`/`io.Writer` và `io.Copy`. Backpressure tự nhiên vì `Write` là lời gọi blocking: bên đọc không đọc tiếp khi bên ghi chưa ghi xong. Ví dụ dự án: shadowproxy giới hạn body mirror ở `maxMirrorBodyBytes = 1 << 20` (1 MiB) để không buffer vô hạn vào RAM ([proxy.go](../../internal/proxy/proxy.go)).

### 2.9 NestJS: request lifecycle và DI container

**Thứ tự xử lý request trong NestJS** (theo tài liệu chính thức):

```
Request
  → Middleware (global app.use() rồi middleware gắn module)
  → Guards (global → controller → route)
  → Interceptors, phần TRƯỚC handler (global → controller → route)
  → Pipes (global → controller → route; pipe tham số chạy từ tham số cuối về đầu)
  → Controller (handler) → Service
  → Interceptors, phần SAU handler (đảo ngược: route → controller → global, vào trước ra sau)
  → Exception filters (route → controller → global; filter trong đã bắt thì filter ngoài không thấy;
                       exception ném từ middleware chỉ tới global filter)
Response
```

**Ánh xạ sang Go trong dự án** (spec §4.3, rút gọn):

| NestJS | Go trong flash-sale-golang |
|---|---|
| `CorrelationIdMiddleware` (dựa trên `AsyncLocalStorage`) | `middleware.CorrelationID` đặt id vào `context.Context` |
| 5 global `APP_GUARD` | chuỗi middleware, thứ tự chốt bằng probe P1 (ADR-001) |
| Guard per-route (Roles, Policies, Ownership, RecentAuth, FeatureFlag) | middleware per-route khai tại `Mount` |
| `ValidationPipe{whitelist, forbidNonWhitelisted, transform}` | `platform/jsquery` (query) + `platform/jsbody` (thân request) |
| `LoggingInterceptor` | `middleware.AccessLog` (4xx warn, 5xx error) |
| `TransformInterceptor` (bọc envelope) | `httpx.WriteOK(w, data, msg)` gọi trong handler (D9: Go không bọc response được nếu không buffer cả body) |
| `HttpExceptionFilter` `@Catch()` | `middleware.Recover` + error mapper tập trung |

**DI container của NestJS** (kiến thức chung, chưa dẫn nguồn trong phiên):
- Nest có IoC container: class đánh dấu `@Injectable()` được khai trong `providers` của một `@Module()`; Nest đọc kiểu tham số constructor qua metadata (`reflect-metadata`, cờ `emitDecoratorMetadata` của TypeScript) để tự tạo và tiêm phụ thuộc.
- Scope: mặc định singleton cho cả ứng dụng; `Scope.REQUEST` tạo instance mới mỗi request (tốn chi phí, lan "request-scoped" lên chuỗi phụ thuộc); `Scope.TRANSIENT` tạo mới mỗi lần tiêm.
- Ưu: wiring tự động, decorator gọn. Nhược: lỗi wiring xuất hiện lúc chạy (circular dependency, thiếu provider), khó lần theo ai tạo ra cái gì.

**Dự án chọn ngược lại** (D3, spec §4.2): mỗi module Go lộ ra đúng `Deps` struct, `New(d Deps)` và `Mount(r chi.Router)`; phụ thuộc chéo bằng interface nhỏ khai ở phía dùng; toàn bộ wiring viết tay trong [`cmd/api/wire.go`](../../cmd/api/wire.go) và `wire_<ctx>.go`. Spec ghi rõ: "Không DI container, không reflection." Lỗi wiring thành lỗi biên dịch.

Nguồn: [NestJS: Request lifecycle](https://docs.nestjs.com/faq/request-lifecycle) · repo spec §4.2, §4.3

### 2.10 Trong dự án

- Nest gốc: 27 module, 38 controller, 142 endpoint, Prisma 44 model trên 6 schema PG, khoảng 40k LOC (spec §0).
- Go giữ đúng `ReadTimeout` 300 giây bằng `server.requestTimeout` mặc định của Node (≥18) để hai backend cắt request chậm ở cùng mốc ([main.go](../../cmd/api/main.go) hàm `serverAPI`).
- NB-058 là ví dụ thật về CPU-bound chặn event loop.

### 2.11 Kịch bản phỏng vấn về Node

**Câu hỏi:** "Thread pool của libuv có 4 thread, vậy 1.000 request đồng thời thì Node chỉ xử lý được 4 cái?"

**Trả lời mẫu:** "Không ạ. Thread pool chỉ dùng cho một số việc: file system, `dns.lookup`, vài hàm crypto như `pbkdf2`, `scrypt`, zlib và addon. Request HTTP và kết nối tới PostgreSQL hay Redis là socket, Node giao cho epoll trên Linux, không tốn thread nào để chờ. Nên 1.000 request chờ DB vẫn chỉ là 1.000 continuation trên heap. Bốn thread chỉ thành nút cổ chai khi nhiều request cùng đọc file, cùng băm mật khẩu bằng hàm async native, hoặc DNS chậm, vì `dns.lookup` cũng ăn vào pool đó. Khi đó có thể tăng `UV_THREADPOOL_SIZE`, tối đa 1024."

**Hỏi sâu 1:** "Login dùng bcrypt thì sao?"
**Trả lời:** "Nếu dùng gói `bcrypt` native bản async thì việc băm chạy trên thread pool, không chặn thread JS nhưng chiếm một trong 4 thread; nhiều login cùng lúc sẽ xếp hàng và còn làm chậm cả fs, dns. Nếu dùng `bcryptjs` thuần JS hay bản sync thì chặn hẳn event loop. Theo comment trong code Go của dự án, Nest dùng bcrypt 6.0.0 bản native. Phía Go thì mỗi lần băm chạy trên goroutine của request, scheduler rải ra mọi core."

**Hỏi sâu 2:** "Làm sao phát hiện event loop đang bị chặn trên production?"
**Trả lời:** "Đo event loop lag hoặc event loop utilization, ví dụ qua `perf_hooks.monitorEventLoopDelay` hay metric của APM (kiến thức chung); health check bắt đầu timeout trong khi CPU một core lên 100% cũng là dấu hiệu. Sau đó lấy CPU profile bằng inspector để xem hàm nào chiếm thread. Với NB-058, triệu chứng là mọi request treo, process vẫn sống, một core bận liên tục."

**Bẫy:** nói "Node dùng thread pool cho mọi I/O" hoặc "thread pool là lý do Node nhanh".

### Câu hỏi nhanh tự kiểm

<details>
<summary>1. Trong callback của <code>fs.readFile</code>, <code>setTimeout(0)</code> và <code>setImmediate</code> cái nào chạy trước?</summary>
<code>setImmediate</code>, luôn luôn: sau poll là check.
</details>

<details>
<summary>2. <code>crypto.pbkdf2</code> (async) có chặn event loop không?</summary>
Không chặn thread JS; nó chạy trên thread pool libuv. Nhưng chiếm một trong 4 thread mặc định. Bản <code>pbkdf2Sync</code> thì chặn.
</details>

<details>
<summary>3. Vì sao gọi <code>process.nextTick</code> đệ quy nguy hiểm?</summary>
Hàng nextTick được xả hết trước khi loop đi tiếp, nên loop không bao giờ tới poll: I/O bị bỏ đói.
</details>

<details>
<summary>4. Một Promise chưa resolve giữ gì trong bộ nhớ?</summary>
Object Promise, các callback đăng ký và closure (continuation) của hàm async, trên heap. Không có stack hay thread riêng.
</details>

<details>
<summary>5. Thứ tự Guard và Interceptor trong Nest?</summary>
Middleware → Guard → Interceptor (trước) → Pipe → Handler → Interceptor (sau) → Filter khi có exception.
</details>

---

## 3. PHP chi tiết

### 3.1 Phiên bản hiện hành (12/2026)

- Bản mới nhất trên php.net: 8.2.37, 8.3.38, 8.4.29, 8.5.14, 8.6.1 (bản vá bảo mật 17/12/2026). PHP 8.6.0 GA ngày 19/11/2026. PHP 8.2 hết hỗ trợ (EOL) ngày 31/12/2026.

Nguồn: [php.net](https://www.php.net/)

### 3.2 PHP-FPM: master, worker và ba chế độ `pm`

PHP-FPM (FastCGI Process Manager) là cách chạy PHP phổ biến nhất sau nginx. Một **master process** đọc cấu hình, mở socket, quản lý một hoặc nhiều **pool**; mỗi pool có các **worker process**, mỗi worker xử lý **một request tại một thời điểm**.

Chỉ thị `pm` (bắt buộc) chọn cách quản lý số worker:

| `pm` | Hành vi | Tham số liên quan | Khi chọn |
|---|---|---|---|
| `static` | Số worker cố định = `pm.max_children` | `pm.max_children` | Tải ổn định, muốn latency đều, không tốn thời gian spawn |
| `dynamic` | Số worker dao động theo tải | `pm.start_servers`, `pm.min_spare_servers`, `pm.max_spare_servers`, trần `pm.max_children` | Tải lên xuống trong ngày |
| `ondemand` | Không giữ worker rảnh; spawn khi có request, worker rảnh bị kill sau `pm.process_idle_timeout` (mặc định 10 s) | `pm.max_children`, `pm.process_idle_timeout` | Server ít traffic hoặc nhiều pool nhỏ, ưu tiên tiết kiệm RAM |

Các tham số quan trọng khác:

- `pm.max_children`: tài liệu ghi là giới hạn "số request đồng thời được phục vụ". Đây là **trần concurrency** của cả pool.
- `pm.max_requests`: số request mỗi worker xử lý trước khi bị respawn; tài liệu nói hữu ích "để né rò bộ nhớ trong thư viện bên thứ ba"; mặc định 0 (không tái sinh).
- `request_terminate_timeout`: kill worker khi một request chạy quá hạn (dùng khi `max_execution_time` không dừng được, ví dụ đang kẹt trong lời gọi hệ thống); mặc định 0.
- `listen.backlog`: độ dài hàng đợi kết nối chờ của socket, mặc định 511 trên Linux.

**Sizing `pm.max_children`** (kiến thức chung): công thức hay dùng là `max_children ≈ RAM dành cho PHP / RSS trung bình mỗi worker`. RSS mỗi worker phải đo thực tế (`ps -ylC php-fpm --sort:rss`), vì phụ thuộc framework và thư viện. Đặt quá cao thì máy swap hoặc OOM; quá thấp thì request xếp hàng dù CPU còn rảnh (vì worker đang ngồi chờ I/O).

Nguồn: [PHP manual: FPM configuration](https://www.php.net/manual/en/install.fpm.configuration.php)

### 3.3 Vòng đời một request: bootstrap mỗi lần

Theo kiến thức chung (chưa dẫn nguồn trong phiên):

```
nginx nhận HTTP
  → gửi FastCGI tới socket FPM
  → worker rảnh nhận (không có thì chờ ở backlog)
  → (MINIT đã chạy một lần khi process khởi động: nạp extension)
  → RINIT: khởi tạo trạng thái cho request
  → chạy script: Composer autoload → bootstrap framework (container, service provider,
    config, routing, middleware) → controller → response
  → RSHUTDOWN: giải phóng MỌI biến, object, kết nối không persistent của request
  → worker sẵn sàng cho request kế tiếp
```

Hệ quả của share-nothing:
- **Ưu:** không có data race giữa request, không có rò state, một request hỏng không ảnh hưởng request khác, deploy đơn giản (chép file, reset OPcache). Rất dễ suy luận.
- **Nhược:** mỗi request trả lại chi phí bootstrap framework; kết nối DB thường mở lại mỗi request (trừ persistent connection của PDO); không có cache in-memory sống qua request (phải dùng APCu, Redis); không giữ được kết nối lâu (WebSocket, stream) trong mô hình FPM.

### 3.4 OPcache và preloading

Không có OPcache, mỗi request PHP phải đọc file, lexer, parser, sinh AST, biên dịch ra opcode rồi mới chạy. OPcache lưu **opcode đã biên dịch** trong **shared memory** dùng chung cho mọi worker.

- `opcache.memory_consumption`: mặc định 128 MB (khi bật JIT, cộng thêm `opcache.jit_buffer_size`).
- `opcache.validate_timestamps`: mặc định 1, kiểm file có đổi không mỗi `opcache.revalidate_freq` giây (mặc định 2). Trên production thường tắt để khỏi `stat` file; khi đó deploy phải gọi `opcache_reset()` hoặc restart FPM.
- `opcache.preload` (từ PHP 7.4): một script chạy lúc server khởi động; các class/function nó nạp có sẵn cho mọi request tới khi tắt server. Không hỗ trợ Windows. Đổi file preload phải restart.

Nguồn: [PHP manual: OPcache configuration](https://www.php.net/manual/en/opcache.configuration.php)

### 3.5 JIT (từ PHP 8.0)

- JIT biên dịch opcode nóng ra mã máy. Cấu hình bằng `opcache.jit`: `tracing` (hoặc `on`, "khuyến nghị cho đa số người dùng"), `function`; dạng số CRTO: `tracing` = 1254, `function` = 1205.
- **Từ PHP 8.4, `opcache.jit` mặc định là `disable`** (trước 8.4 là `tracing`), và `opcache.jit_buffer_size` mặc định 64M (trước là 0, tức JIT tắt vì không có buffer). Nói gọn: trước 8.4 JIT "bật chế độ nhưng không có buffer"; từ 8.4 "có buffer nhưng chế độ tắt", muốn dùng thì đặt `opcache.jit=tracing`.
- PHP 8.4 có JIT mới xây trên IR Framework.
- Nhận định (suy luận, không phải phát biểu chính thức): JIT ít giúp ứng dụng web điển hình vì thời gian nằm ở I/O (DB, mạng), không ở CPU; việc 8.4 đổi mặc định sang `disable` khớp với nhận định này. JIT có ích cho tính toán thuần (xử lý ảnh, toán học).

Nguồn: [PHP manual: OPcache configuration](https://www.php.net/manual/en/opcache.configuration.php) · [PHP 8.4 release](https://www.php.net/releases/8.4/en.php)

### 3.6 Zend Engine, zval, refcount, copy-on-write, cycle GC

Kiến thức chung, chưa dẫn nguồn trong phiên (php.net có trang "Reference Counting Basics" nhưng chưa mở được khi soạn):

- **Pipeline:** mã PHP → lexer/parser → AST → opcode (OPcache lưu ở bước này) → Zend VM thực thi từng opcode.
- **zval:** cấu trúc biểu diễn mọi giá trị PHP (kiểu + giá trị). Kiểu đơn giản (int, float, bool, null) nằm thẳng trong zval; kiểu phức (string, array, object) trỏ tới vùng nhớ có **refcount**.
- **Refcount:** mỗi khi một biến mới trỏ tới cùng giá trị, refcount tăng; khi biến ra khỏi phạm vi, refcount giảm; về 0 thì giải phóng **ngay lập tức** (deterministic, khác GC tracing của Go/V8).
- **Copy-on-write:** `$b = $a` với mảng không chép mảng, chỉ tăng refcount. Chỉ khi một bên bị sửa thì mới tách bản sao. Vì vậy truyền mảng lớn vào hàm theo giá trị vẫn rẻ nếu hàm không sửa nó.
- **Cycle collector:** refcount không dọn được vòng tham chiếu (object A trỏ B, B trỏ A). PHP có bộ thu gom vòng chạy khi bộ đệm "root" đầy, hoặc gọi tay `gc_collect_cycles()`. Trong mô hình FPM, cuối request mọi thứ bị dọn nên vòng tham chiếu hiếm khi thành vấn đề; trong mô hình long-running thì có.

```php
<?php
$a = range(1, 1_000_000); // cấp phát một lần
$b = $a;                  // không chép, refcount = 2
$b[] = 0;                 // lúc này mới tách: $b là bản sao riêng
```

So sánh với Go: Go không có copy-on-write ngầm. Gán một slice chép header (con trỏ, len, cap), hai biến **chia sẻ** mảng nền; sửa phần tử qua biến này thì biến kia thấy. Gán một array (kiểu `[N]T`) thì chép toàn bộ. Đây là nguồn bug hay gặp với người từ PHP sang (xem [Kiến thức Go](02-kien-thuc-go.md)).

### 3.7 Hệ thống kiểu: từ 7.0 tới 8.6

Lịch sử các mốc dưới đây là kiến thức chung (chưa đối chiếu từng bản qua nguồn chính thức trong phiên), riêng 8.4, 8.5, 8.6 đã đối chiếu trang release:

| Bản | Bổ sung về kiểu và ngôn ngữ |
|---|---|
| 7.0 | Scalar type declaration (`int`, `string`...), return type; `declare(strict_types=1)` theo từng file |
| 8.0 | Union types, `mixed`, named arguments, attributes, match, nullsafe `?->`, constructor promotion, JIT |
| 8.1 | Enums, readonly property, Fibers, `never`, first-class callable `strlen(...)` |
| 8.2 | Readonly class, DNF types |
| 8.3 | Typed class constants |
| 8.4 | Property hooks, asymmetric visibility (`public private(set)`), `#[\Deprecated]`, `array_find/array_find_key/array_any/array_all`, Lazy Objects, DOM HTML5 (`Dom\HTMLDocument`), `new` không cần ngoặc khi chain, `BcMath\Number`, PDO subclass theo driver, JIT trên IR Framework |
| 8.5 | Pipe operator `\|>`, URI extension (RFC 3986 + WHATWG), "clone with" `clone($obj, [...])`, `#[\NoDiscard]`, `array_first()/array_last()`, closure trong constant expression, persistent cURL share handle sống qua request, backtrace cho fatal error |
| 8.6 | Partial Function Application với placeholder `?`, `\Time\Duration`, Polling API `Io\Poll` (epoll/kqueue/event ports/WSAPoll), `clamp()`, enum `SortDirection`, lỗi stream dạng `StreamException`, readonly property có default, TLS session resumption/0-RTT; deprecate `return` trong `finally`, `spl_object_hash()`; session an toàn hơn mặc định (`use_strict_mode`, `cookie_httponly`, `cookie_samesite=Lax`) |

Ví dụ ngắn:

```php
<?php
declare(strict_types=1);

// 8.4: property hook + asymmetric visibility
final class DonHang
{
    public private(set) string $trangThai = 'MOI';

    public string $maGiamGia {
        set(string $v) { $this->maGiamGia = strtoupper(trim($v)); }
    }
}

// 8.5: pipe operator (ví dụ từ trang release)
$slug = $title |> trim(...) |> (fn($s) => str_replace(' ', '-', $s)) |> strtolower(...);

// 8.6: partial function application
$laBanMoi = version_compare(?, '8.6', '>=');
```

Điểm cần nói khi so với Go: kiểu PHP được kiểm **lúc chạy** (khi gọi hàm hoặc gán property); công cụ phân tích tĩnh như PHPStan/Psalm bù phần lúc build (kiến thức chung). Go kiểm toàn bộ lúc biên dịch.

Nguồn: [PHP 8.4 release](https://www.php.net/releases/8.4/en.php) · [PHP 8.5 release](https://www.php.net/releases/8.5/index.php) · [PHP 8.6 release](https://www.php.net/releases/8.6/en.php)

### 3.8 Composer, PSR, Laravel và Symfony (kiến thức chung, chưa dẫn nguồn trong phiên)

- **Composer:** trình quản lý phụ thuộc, `composer.json` + `composer.lock`, sinh autoloader. Tương đương `go.mod` + `go.sum`, hay `package.json` + lockfile.
- **PSR** (chuẩn của PHP-FIG): PSR-4 autoload theo namespace, PSR-3 logger, PSR-7 HTTP message, PSR-11 container, PSR-15 HTTP middleware/handler, PSR-12 (và PER) coding style. Giúp thư viện của các framework dùng lẫn nhau được.
- **Laravel lifecycle:** `public/index.php` → Composer autoload → tạo application (service container) → HTTP Kernel → chạy middleware toàn cục → router → middleware của route → controller → response đi ngược qua middleware → gửi về → `terminate`. Service provider được `register` rồi `boot` ở **mỗi request** dưới FPM.
- **Symfony lifecycle:** front controller → `Kernel::handle()` → các sự kiện `kernel.request` → `kernel.controller` → controller → `kernel.view`/`kernel.response` → `kernel.terminate`; container được biên dịch sẵn thành PHP thuần và cache.
- So với Nest: Laravel và Symfony cũng có IoC container và middleware pipeline; khác ở chỗ Nest dựng container một lần lúc khởi động, còn PHP-FPM dựng lại mỗi request (container biên dịch sẵn và OPcache giảm chi phí này).

### 3.9 PHP chạy lâu (long-running): Swoole, RoadRunner, FrankenPHP, Fibers, ReactPHP/AMPHP

Để bỏ chi phí bootstrap mỗi request và giữ được kết nối lâu, có nhiều cách cho PHP "sống" qua nhiều request.

**FrankenPHP worker mode** (đã đối chiếu tài liệu): FrankenPHP là app server viết bằng Go, xây trên Caddy.
- Worker boot ứng dụng một lần, giữ trong bộ nhớ; script worker gọi `frankenphp_handle_request($handler)` trong một vòng lặp, mỗi lần một request, sau đó gọi `gc_collect_cycles()`.
- Mặc định 2 worker mỗi CPU.
- Có giới hạn `MAX_REQUESTS` để né thư viện rò bộ nhớ, vì theo tài liệu "PHP was not designed for long-running processes".
- Worker thoát với mã khác 0 được restart với exponential backoff.
- **State được reset** giữa request: superglobals (trừ `$_ENV`), body, header, output buffer, session.
- **State KHÔNG được reset:** biến static, static property, biến global, cache in-memory, `ini_set()`, `chdir()`, `date_default_timezone_set()`, trạng thái random, object trong vòng tham chiếu (destructor có thể chạy ở request sau). `umask()` và `setlocale()` ảnh hưởng cả process. Dùng Symfony `ResetInterface` hoặc Laravel Octane để reset.

```php
<?php
// worker.php (phác thảo theo tài liệu FrankenPHP)
require __DIR__ . '/vendor/autoload.php';
$app = taoUngDung();            // boot MỘT lần

$handler = static function () use ($app): void {
    $app->xuLy($_SERVER, $_GET, $_POST);   // mỗi request
};

for ($n = 0; frankenphp_handle_request($handler); $n++) {
    gc_collect_cycles();
    // Nếu đặt giới hạn số request, thoát vòng để worker được tạo lại
}
```

**Swoole / OpenSwoole** (kiến thức chung): extension C biến PHP thành server có coroutine; hook các hàm I/O blocking (socket, PDO, curl...) thành non-blocking trong coroutine. Ý tưởng gần goroutine (code trông tuần tự, runtime nhường khi chờ I/O), nhưng mặc định mỗi worker process chạy coroutine trên một thread, nên muốn dùng nhiều core vẫn phải nhiều worker process.

**RoadRunner** (kiến thức chung): app server viết bằng **Go**, nhận HTTP (và gRPC, queue...), giữ một pool worker PHP long-running, nói chuyện với worker qua pipe bằng giao thức goridge. Thú vị khi phỏng vấn: cả RoadRunner lẫn FrankenPHP đều dùng Go làm "vỏ" mạng cho PHP, vì Go mạnh đúng ở phần giữ nhiều kết nối.

**Fibers (PHP 8.1)** (đã đối chiếu tài liệu): "full-stack, interruptible functions". Mỗi Fiber có call stack riêng (khác Generator là stackless), nên có thể `Fiber::suspend()` từ một hàm lồng sâu mà hàm gọi không phải đổi chữ ký. Fiber tự nó **không** làm I/O bất đồng bộ; nó là viên gạch để thư viện event loop xây lên.

```php
<?php
$fiber = new Fiber(function (string $vao): string {
    $nhanLai = Fiber::suspend($vao . ' -> tạm dừng');
    return "kết thúc với: $nhanLai";
});

$giaTri = $fiber->start('bắt đầu');   // "bắt đầu -> tạm dừng"
$fiber->resume('dữ liệu');
echo $fiber->getReturn();             // "kết thúc với: dữ liệu"
```

**ReactPHP / AMPHP** (kiến thức chung): event loop thuần PHP (cơ chế giống Node), AMPHP v3 dùng Fibers nên code async trông như code đồng bộ. PHP 8.6 thêm `Io\Poll` (epoll/kqueue/event ports/WSAPoll) để thay giới hạn của `stream_select()`, làm nền cho các event loop này (đã đối chiếu trang release 8.6).

**Rủi ro chung của PHP long-running:** state toàn cục rò giữa request (ví dụ user của request trước còn trong static property), rò bộ nhớ dần, kết nối DB chết sau một thời gian phải tự reconnect, thư viện cũ viết với giả định "process sẽ chết cuối request". Đây chính là những vấn đề Go và Node vốn luôn phải xử lý, chỉ là PHP mới gặp khi rời FPM.

Nguồn: [FrankenPHP: Worker mode](https://frankenphp.dev/docs/worker/) · [PHP manual: Fibers](https://www.php.net/manual/en/language.fibers.php) · [PHP 8.6 release](https://www.php.net/releases/8.6/en.php) · [PHP 8.5 release](https://www.php.net/releases/8.5/index.php)

### 3.10 Liên hệ trải nghiệm cá nhân

Khi so sánh với kinh nghiệm PHP trước đây, câu chốt nên nói: "Ở PHP-FPM, mỗi request là một process sạch, nên em gần như không nghĩ tới data race. Sang Go, mỗi request là một goroutine trong một process sống lâu, state dùng chung là thật, nên em phải nghĩ về mutex, atomic, channel. Ví dụ trong dự án, kết nối RabbitMQ được một goroutine giám sát và tự reconnect; con trỏ connection được bảo vệ bằng `sync.Mutex`, cờ đã kết nối là `atomic.Bool` để `/health/ready` đọc O(1), và `sync.Once` để `Close()` gọi nhiều lần không panic" ([mq.go](../../internal/platform/mq/mq.go)).

### 3.11 Kịch bản phỏng vấn về PHP

**Câu hỏi:** "PHP xử lý 1.000 request đồng thời thế nào? Muốn chịu tải hơn thì làm gì?"

**Trả lời mẫu:** "Với PHP-FPM, số request chạy đồng thời đúng bằng `pm.max_children`, vì mỗi worker là một process xử lý một request từ đầu tới cuối. Đặt 50 thì 50 request chạy, phần còn lại chờ ở backlog của socket FPM, mặc định 511 trên Linux; vượt nữa thì nginx bắt đầu báo lỗi. Điểm yếu là worker chờ DB vẫn bị giữ, nên khi I/O chậm thì hết worker dù CPU còn rảnh. Muốn chịu tải hơn em đi theo thứ tự: đo RSS mỗi worker để tính `max_children` theo RAM, bật OPcache, preload, tắt `validate_timestamps` trên production, cache kết quả và tối ưu query cho request ngắn lại; nếu vẫn chưa đủ mới cân nhắc mô hình long-running như FrankenPHP worker mode, RoadRunner hay Swoole, và chấp nhận phải xử lý rò state giữa request."

**Hỏi sâu 1:** "Chọn `static`, `dynamic` hay `ondemand`?"
**Trả lời:** "`static` khi tải ổn định và muốn latency đều, không mất thời gian spawn. `dynamic` khi tải lên xuống trong ngày, giữ một lượng worker dự phòng. `ondemand` cho server ít traffic hoặc nhiều pool nhỏ, worker rảnh bị kill sau 10 giây mặc định. Dù chọn gì, `max_children` vẫn là trần và phải tính theo RAM."

**Hỏi sâu 2:** "Chuyển sang FrankenPHP worker mode thì có gì phải lo?"
**Trả lời:** "State không còn bị vứt cuối request. Superglobals, header, body, session được reset, nhưng biến static, static property, biến global, cache in-memory, `ini_set`, timezone, trạng thái random thì không. Một service lưu user hiện tại vào static property sẽ rò sang request sau. Ngoài ra rò bộ nhớ của thư viện tích luỹ, nên đặt giới hạn số request mỗi worker, và kết nối DB có thể chết sau thời gian dài nên phải tự reconnect. Nói cách khác, PHP long-running phải lo đúng những thứ Go và Node vốn lo hằng ngày."

**Bẫy:** nói "PHP không chạy song song được" (sai: song song ở mức process) hoặc "bật JIT là web nhanh hơn" (JIT ít giúp việc I/O-bound, và từ 8.4 mặc định tắt).

### Câu hỏi nhanh tự kiểm

<details>
<summary>1. <code>pm.max_requests</code> dùng để làm gì?</summary>
Tái sinh worker sau N request để chặn rò bộ nhớ của thư viện; mặc định 0 là không tái sinh.
</details>

<details>
<summary>2. Tắt <code>opcache.validate_timestamps</code> trên production thì phải nhớ gì khi deploy?</summary>
Gọi <code>opcache_reset()</code> hoặc restart FPM, nếu không code mới không được nạp.
</details>

<details>
<summary>3. PHP 8.4 bật JIT mặc định không?</summary>
Không: từ 8.4 <code>opcache.jit</code> mặc định <code>disable</code> (dù <code>jit_buffer_size</code> mặc định 64M).
</details>

<details>
<summary>4. Trong FrankenPHP worker mode, biến static có bị reset giữa request không?</summary>
Không. Superglobals, body, header, session được reset; static, global, cache in-memory thì không.
</details>

<details>
<summary>5. Fiber khác Generator ở điểm nào?</summary>
Fiber có call stack riêng (stackful), suspend được từ hàm lồng sâu; Generator là stackless, chỉ <code>yield</code> ở chính thân generator.
</details>

---

## 4. Go chi tiết (bản rút gọn để so sánh)

Phần này chỉ giữ những gì cần để so với Node và PHP. Học sâu ở [Kiến thức Go](02-kien-thuc-go.md) và [Concurrency, mạng, TLS](04-concurrency-network-tls.md).

### 4.1 Một ý quan trọng nhất: code trông blocking, nhưng runtime không block thread

```go
// Minh hoạ (không phải code trong repo): handler viết tuần tự, không async/await.
func (h *Handler) LayDonHang(w http.ResponseWriter, r *http.Request) {
    ctx := r.Context()                           // tự huỷ khi client ngắt hoặc timeout
    id := chi.URLParam(r, "id")
    don, err := h.store.DonHangTheoID(ctx, id)   // trông như chờ DB "đứng im"
    if err != nil {
        h.ghiLoi(w, err)
        return
    }
    sp, err := h.store.SanPhamTheoID(ctx, don.SanPhamID) // lại "đứng im"
    if err != nil {
        h.ghiLoi(w, err)
        return
    }
    h.ghiJSON(w, http.StatusOK, ketHop(don, sp))
}
```

Mỗi dòng chờ DB làm **goroutine** dừng, không làm **OS thread** dừng. Bên dưới, khi socket PG chưa có dữ liệu, runtime đăng ký fd với netpoller (epoll trên Linux) và park goroutine; thread chạy goroutine khác; khi epoll báo socket sẵn sàng, goroutine quay lại run queue. Đây đúng là việc event loop của Node làm, nhưng:

- bạn không phải viết `async`/`await`, không phải "tô màu" hàm (xem mục 6);
- có GOMAXPROCS thread chạy mã Go song song trên mọi core;
- scheduler có preemption, nên một goroutine tính toán dài không giữ thread mãi.

### 4.2 Scheduler G-M-P trong vài dòng

- **G** goroutine, **M** OS thread, **P** "giấy phép" chạy mã Go; số P = GOMAXPROCS, mặc định bằng số core khả dụng. Từ Go 1.25 trên Linux, GOMAXPROCS mặc định tôn trọng giới hạn CPU của cgroup (container) và được cập nhật định kỳ; đặt GOMAXPROCS thủ công thì tắt cơ chế này.
- Mỗi P có run queue cục bộ 256 slot cộng một slot `runnext`; có run queue toàn cục, cứ 61 lần lập lịch thì ưu tiên lấy từ hàng toàn cục để chống bỏ đói.
- M hết việc đi **cướp việc** (work stealing) từ P khác, tối đa 4 lượt.
- `sysmon` (thread nền không cần P) lấy lại P của M kẹt trong syscall (handoff P sang M khác) và ép preempt goroutine chạy quá 10 ms. Từ Go 1.14 preemption là bất đồng bộ qua tín hiệu `SIGURG`, nên vòng lặp không có lời gọi hàm cũng bị ngắt được.
- Stack goroutine khởi đầu 2 KB (`stackMin = 2048` trong `runtime/stack.go`), liền khối, khi tràn thì chép sang vùng lớn gấp đôi.
- Syscall file thường là blocking thật: M bị giữ, nhưng P được handoff để goroutine khác chạy tiếp. Khác Node đẩy `fs` vào thread pool 4 thread.

### 4.3 Dùng mọi core trong một process

Một binary Go với GOMAXPROCS = 8 chạy mã Go song song trên 8 core, chia sẻ cùng một heap, cùng một pool kết nối DB, cùng một cache. Node muốn vậy phải chạy 8 process (cluster/pm2), mỗi process một pool DB riêng và không chia sẻ cache; PHP-FPM thì vốn là nhiều process.

Hệ quả: bạn phải tự bảo vệ state dùng chung. Ví dụ dự án:
- `internal/proxy/routes.go`: bảng route của shadowproxy là `atomic.Pointer[[]rule]`; khi nhận SIGHUP, parse và validate `routes.yaml` trước rồi mới `Store`, nên request đang chạy luôn thấy một bảng hoàn chỉnh ([routes.go](../../internal/proxy/routes.go)).
- `internal/search/search_log.go`: ghi `search_log` nền bằng goroutine với `context.WithoutCancel` + `WithTimeout`, và tự viết bộ đếm việc thay `sync.WaitGroup` vì luật "Add từ 0 phải xảy ra trước Wait" ([search_log.go](../../internal/search/search_log.go)).

### 4.4 Binary tĩnh và deploy

- Linker của toolchain `gc` tạo binary **liên kết tĩnh** mặc định, kèm runtime Go; với `CGO_ENABLED=0` là binary thuần Go không phụ thuộc libc. Image container có thể chỉ chứa một file (distroless hoặc scratch).
- Cross-compile bằng `GOOS`/`GOARCH`.
- Lưu ý trung thực: repo Go của dự án **chưa có Dockerfile**; môi trường dev dùng docker compose nằm ở repo Nest (xem [Linux, Docker, Git](08-linux-docker-git.md)).

### 4.5 GC độ trễ thấp

- GC Go là mark-sweep, đồng thời với chương trình, không di chuyển object, không phân thế hệ, có write barrier trong pha mark và các pha STW rất ngắn.
- `GOGC` (mặc định 100) chỉnh tần suất; `GOMEMLIMIT` (Go 1.19) là giới hạn mềm, nên đặt khoảng 90–95% memory limit của pod khi chạy container.
- **Green Tea GC bật mặc định từ Go 1.26**, giảm 10–40% overhead GC ở chương trình dùng GC nhiều.

### 4.6 Lỗi là giá trị

Go không có exception. Hàm trả `error` như một giá trị thường; wrap bằng `fmt.Errorf("...: %w", err)`, kiểm bằng `errors.Is`/`errors.As` (Go 1.26 thêm `errors.AsType`). `panic`/`recover` chỉ cho lỗi lập trình hoặc tình huống không thể tiếp tục; server bắt panic bằng middleware ([recover.go](../../internal/platform/middleware/recover.go)). Lý do theo Go FAQ: gắn exception vào cấu trúc try-catch-finally làm luồng điều khiển rối.

### 4.7 Go HTTP server xử lý 1.000 kết nối đồng thời

```go
srv := &http.Server{
    Addr:              ":8080",
    Handler:           router,
    ReadHeaderTimeout: 10 * time.Second, // chống Slowloris
    ReadTimeout:       300 * time.Second,
}
go func() {
    if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
        log.Fatal(err)
    }
}()
```

1. Một goroutine chạy vòng `Accept`. Mỗi kết nối mới, `Serve` tạo một goroutine riêng cho kết nối đó.
2. Goroutine kết nối đọc request (park trên netpoller khi chờ byte), gọi handler, ghi response, rồi đọc request kế tiếp trên cùng kết nối keep-alive.
3. 1.000 kết nối = khoảng 1.000 goroutine (+1 accept). Không có thread pool phải cấu hình.
4. Timeout là trách nhiệm của bạn: Go **không có timeout mặc định** trên `http.Server`. Không có `ReadHeaderTimeout`, một client nhỏ giọt header có thể giữ goroutine mãi. Dự án đặt `ReadHeaderTimeout: 10s` và `ReadTimeout: 300s` trong `serverAPI` ([main.go](../../cmd/api/main.go)); comment ghi rõ lý do chống Slowloris.
5. Khi tắt: `srv.Shutdown(ctx)` đóng listener, đóng kết nối rảnh, chờ kết nối đang xử lý. Dự án có shutdown 3 pha 2s/20s/5s khớp `terminationGracePeriodSeconds = 45` của K8s ([shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 56–83).

### Câu hỏi nhanh tự kiểm

<details>
<summary>1. Goroutine chạy vòng lặp vô hạn không gọi hàm có chặn goroutine khác trên cùng P không?</summary>
Từ Go 1.14 thì không: sysmon thấy nó chạy quá 10 ms và preempt bất đồng bộ bằng SIGURG.
</details>

<details>
<summary>2. Chạy Go 1.25 trong container giới hạn 2 CPU trên máy 64 core, GOMAXPROCS là bao nhiêu?</summary>
2 (theo CPU limit của cgroup), trừ khi bạn tự đặt GOMAXPROCS. Runtime không xét CPU request, chỉ xét limit.
</details>

<details>
<summary>3. Vì sao Go phải lo data race còn PHP-FPM hầu như không?</summary>
Goroutine chia sẻ heap trong một process; FPM mỗi request một process riêng, không chia sẻ biến.
</details>

Nguồn: [Go FAQ](https://go.dev/doc/faq) · [runtime/proc.go](https://go.dev/src/runtime/proc.go) · [runtime/runtime2.go](https://go.dev/src/runtime/runtime2.go) · [runtime/stack.go](https://go.dev/src/runtime/stack.go) · [runtime/signal_unix.go](https://go.dev/src/runtime/signal_unix.go) · [Go 1.14 Release Notes](https://go.dev/doc/go1.14) · [Go 1.25 Release Notes](https://go.dev/doc/go1.25) · [Go blog: Container-aware GOMAXPROCS](https://go.dev/blog/container-aware-gomaxprocs) · [Go 1.26 Release Notes](https://go.dev/doc/go1.26) · [GC guide](https://go.dev/doc/gc-guide) · [net/http/server.go](https://go.dev/src/net/http/server.go)

---

## 5. Bảng so sánh lớn

Đọc bảng theo hàng, mỗi ô là đặc tính mặc định của mô hình phổ biến nhất (PHP = PHP-FPM cổ điển, Node = Node.js + NestJS, Go = net/http + goroutine). Không có con số req/s nào trong bảng: dự án **chưa benchmark** Nest so với Go, và benchmark công khai không phản ánh ứng dụng thật (xem ghi chú TechEmpower bên dưới).

| # | Tiêu chí | PHP (FPM cổ điển) | Node.js (NestJS) | Go |
|---|---|---|---|---|
| 1 | Mô hình đồng thời | N process, mỗi process 1 request, code đồng bộ blocking | 1 thread JS + event loop; callback, Promise, async/await | M goroutine trên N OS thread (G-M-P); code blocking-style, netpoller bên dưới |
| 2 | Song song đa core | Có, ở mức process | Không trong một process; cần cluster/pm2 hoặc `worker_threads` | Có, trong một process (GOMAXPROCS) |
| 3 | Bộ nhớ mỗi request đồng thời | Đắt: cả một process (cỡ chục MB, phụ thuộc ứng dụng, phải đo) chiếm suốt request kể cả khi chờ I/O | Rẻ: closure + Promise trên heap chung (không có số chính thức) | Rẻ: goroutine stack khởi đầu 2 KB + buffer của kết nối |
| 4 | Việc I/O-bound | Bị giới hạn bởi số worker (`pm.max_children`) | Rất tốt nếu mỗi callback ngắn | Rất tốt, không phải viết async |
| 5 | Việc CPU-bound | Chỉ chặn worker đó; song song theo process | Chặn mọi request trong process (NB-058 của dự án) | Dùng mọi core; preemption (1.14) nên không bỏ đói goroutine khác |
| 6 | Độ trễ đuôi và GC | Refcount giải phóng tức thì, process chết cuối request; ít hiện tượng GC pause | GC thế hệ của V8, phần lớn concurrent; event loop bị chiếm bởi một callback dài làm tăng p99 của mọi request | GC concurrent, STW ngắn, Green Tea mặc định từ 1.26; p99 chủ yếu do tải và tranh chấp |
| 7 | State giữa các request | Reset hết (share-nothing), trừ mode long-running | Chia sẻ trong process (biến module sống mãi), nhưng một thread nên ít race trên biến JS | Chia sẻ trong process, nhiều thread: cần mutex/atomic/channel, nên chạy `-race` |
| 8 | Khởi động và deploy | Cần PHP + FPM + nginx; bootstrap framework mỗi request (OPcache/preload giảm) | Cần runtime Node + `node_modules`; khởi động dựng DI container một lần | Một binary tĩnh, image nhỏ, khởi động nhanh |
| 9 | Hệ thống kiểu | Động, kiểu khai báo kiểm lúc chạy; `strict_types`; phân tích tĩnh bằng PHPStan/Psalm | TypeScript tĩnh lúc build, bị xoá lúc chạy (JS động); cần validate input lúc chạy | Tĩnh, biên dịch; generics (1.18+), generic methods (1.27) |
| 10 | Xử lý lỗi | Exception | Exception + Promise rejection (unhandled rejection làm sập process nếu không bắt) | Giá trị `error` tường minh; `panic/recover` hiếm |
| 11 | Hệ sinh thái thư viện | Composer; Laravel/Symfony rất trưởng thành cho web CRUD | npm khổng lồ; NestJS/Prisma "pin kèm sẵn" | Stdlib mạnh (net/http, crypto/tls, database/sql); thư viện nhỏ gọn; ít framework "tất cả trong một" |
| 12 | Trải nghiệm phát triển, tốc độ ra tính năng | Rất nhanh cho CRUD, hot reload tự nhiên (sửa file là chạy) | Nhanh: decorator, DI, generator code, một ngôn ngữ cho cả FE và BE | Chậm hơn lúc đầu: viết tường minh, nhiều dòng `if err != nil`; bù lại dễ đọc, dễ refactor nhờ compiler |
| 13 | Tuyển dụng (nhận định chung) | Nguồn dev đông, nhiều dev web | Nguồn dev rất đông (fullstack JS) | Ít hơn nhưng tập trung ở mảng hạ tầng, hệ thống, bảo mật |
| 14 | Quan sát, debug | Xdebug, APM; mỗi request độc lập nên dễ khoanh vùng | Inspector của V8, heap snapshot, clinic, APM; khó lần bug "event loop lag" | pprof (cpu, heap, goroutine, mutex, block), `runtime/trace`, race detector, `GODEBUG=gctrace=1`; goroutine leak profile (thử nghiệm 1.26, GA 1.27) |
| 15 | Kết nối dài (WebSocket, stream, mTLS tới agent) | Không hợp với FPM (worker bị giữ suốt kết nối); cần Swoole hoặc RoadRunner/FrankenPHP | Làm được, nhưng giải mã TLS và serialize nặng dồn lên một thread | Tự nhiên: một goroutine mỗi kết nối, `crypto/tls` trong stdlib |
| 16 | Phù hợp cho EDR server (JD) | Kém: không hợp giữ hàng nghìn kết nối agent lâu dài | Trung bình: được cho API quản trị, yếu ở pipeline CPU nặng | Tốt: nhiều kết nối TLS/mTLS dài, pipeline đồng thời, binary dễ phân phối |

**Ghi chú về TechEmpower:** Round 23 công bố 17/03/2025 trên phần cứng mới (Xeon Gold 6330 56 core, 64 GB RAM, mạng 40 Gbps); framework top tăng khoảng 3 lần ở các test network-bound và tác giả quy "hoàn toàn" cho phần cứng mới. TechEmpower tự mô tả kết quả là "high-water mark" (mức trần lý thuyết) của một stack, triển khai tối giản. Vì vậy khi phỏng vấn chỉ nên nói định tính: "trên TechEmpower, nhiều framework Go và vài runtime PHP long-running xếp cao hơn NestJS/Express ở các test plaintext/JSON, nhưng đó là triển khai tối giản trên máy 56 core; ứng dụng thật thường nghẽn ở DB". Đừng đọc số req/s hay thứ hạng cụ thể.

Nguồn: [TechEmpower blog: Round 23](https://www.techempower.com/blog/tag/round-23/) · [Node.js: Don't Block the Event Loop](https://nodejs.org/en/learn/asynchronous-work/dont-block-the-event-loop) · [libuv: Thread pool](https://docs.libuv.org/en/v1.x/threadpool.html) · [PHP manual: FPM configuration](https://www.php.net/manual/en/install.fpm.configuration.php) · [Go FAQ](https://go.dev/doc/faq) · [Go 1.26 Release Notes](https://go.dev/doc/go1.26) · [Go 1.27 Release Notes](https://go.dev/doc/go1.27)

---

## 6. JS một luồng mà nhanh nhờ event loop, Go dùng goroutine thay thế

Đây là câu bạn muốn hiểu thật sâu. Ý chính: **Node và Go giải cùng một bài toán (không để thread ngồi chờ I/O) bằng hai cách đặt "chỗ lưu trạng thái tạm dừng" khác nhau.** Node lưu trạng thái của việc đang chờ trên heap dưới dạng closure/Promise (stackless). Go lưu nguyên một stack nhỏ cho mỗi goroutine (stackful). Mọi khác biệt còn lại (tô màu hàm, preemption, đa core) đều suy ra từ đây.

### 6.1 Bài toán chung

Một request cần: đọc DB (chờ 50 ms), gọi API ngoài (chờ 100 ms), tính toán nhỏ. Nếu mỗi request giữ một OS thread suốt 150 ms chờ, 10.000 request đồng thời cần 10.000 thread: tốn bộ nhớ stack, tốn context switch của kernel. Cả Node và Go đều tránh việc này bằng cách: khi một việc phải chờ I/O, **cất trạng thái của nó đi**, dùng thread cho việc khác, và khi OS báo I/O xong (epoll/kqueue/IOCP) thì **lấy trạng thái ra chạy tiếp**.

### 6.2 Node: async/await là máy trạng thái trên heap (stackless)

Kiến thức chung, chưa dẫn nguồn trong phiên. Hàm:

```js
async function layDon(id) {
  const don = await db.query('SELECT ... WHERE id = $1', [id]); // điểm dừng 1
  const kh = await api.khachHang(don.khId);                      // điểm dừng 2
  return { don, kh };
}
```

về mặt khái niệm được biến thành một máy trạng thái:

```
trạng thái 0: gửi query, đăng ký "khi xong thì nhảy tới trạng thái 1", TRẢ VỀ một Promise
trạng thái 1: nhận don, gọi api, đăng ký "khi xong thì nhảy tới trạng thái 2", trả về
trạng thái 2: nhận kh, resolve Promise bằng { don, kh }
```

- Các biến cục bộ cần sống qua `await` (ở đây `id`, `don`) được giữ trong một object trên heap (closure / generator context). Stack của thread JS được **trả lại** mỗi lần `await`.
- Chỉ được dừng ở đúng chỗ có `await`. Một hàm thường (không async) không thể "dừng giữa chừng" để chờ I/O.
- Khi Promise của query resolve, phần tiếp theo được đưa vào hàng microtask và chạy trên chính thread JS duy nhất.

**Hệ quả 1: tô màu hàm (colored functions).** Khái niệm này phổ biến qua bài viết "What Color is Your Function?" (kiến thức chung). Hàm async là "màu đỏ": muốn lấy kết quả của nó thì người gọi cũng phải `await`, tức cũng phải là async. Màu đỏ lan dần lên tới gốc. Bạn không thể gọi một hàm async từ trong một callback đồng bộ (ví dụ trong `Array.prototype.sort` comparator, trong getter, trong constructor) mà chờ kết quả. Thư viện thường phải có hai bản API (`readFile` và `readFileSync`).

**Hệ quả 2: không preemption.** Event loop là lập lịch hợp tác: thread JS chỉ chuyển sang việc khác khi callback hiện tại trả về hoặc gặp `await`. Một vòng lặp dài không có `await` giữ thread mãi. NB-058 là ví dụ.

**Hệ quả 3: một core.** Mọi continuation chạy trên một thread. Muốn dùng 8 core phải chạy 8 process.

**Ưu điểm thật:** một thread nên các đoạn mã JS giữa hai `await` là "nguyên tử" với nhau: không có data race trên biến JS thường, không cần mutex cho `counter++`. (Vẫn có race logic giữa các `await`: đọc, await, ghi.)

### 6.3 Go: goroutine giữ nguyên stack (stackful)

```go
func layDon(ctx context.Context, id string) (KetQua, error) {
    don, err := db.DonHang(ctx, id)        // có thể dừng ở đây
    if err != nil {
        return KetQua{}, err
    }
    kh, err := api.KhachHang(ctx, don.KhID) // và ở đây
    if err != nil {
        return KetQua{}, err
    }
    return KetQua{Don: don, KH: kh}, nil
}
```

- Goroutine có stack riêng (khởi đầu 2 KB, tự lớn). Khi `conn.Read` bên trong driver gặp socket chưa có dữ liệu, runtime park **cả goroutine cùng stack của nó**; mọi khung gọi hàm (layDon → db.DonHang → pgx → net.Conn.Read) vẫn nằm nguyên trên stack đó. M lấy goroutine khác chạy.
- Vì trạng thái là cả stack, goroutine có thể dừng ở **bất kỳ độ sâu nào**, trong bất kỳ hàm nào: không có hàm "màu đỏ". Hàm nào cũng có thể gọi I/O; người gọi không phải đổi chữ ký. Thư viện chỉ cần một bản API (blocking-style); muốn chạy đồng thời thì người gọi tự `go f()`.
- **Preemption:** từ Go 1.14, sysmon ép preempt goroutine chạy quá 10 ms bằng tín hiệu, nên vòng lặp CPU không giữ P mãi.
- **Đa core:** GOMAXPROCS P chạy song song trên GOMAXPROCS thread.
- **Cái giá:** song song thật nghĩa là data race thật. `counter++` từ hai goroutine là bug, phải dùng `atomic` hoặc `mutex`. Và vì goroutine rẻ, dễ quên dừng chúng: goroutine leak (chặn mãi trên channel không ai gửi) là lỗi kinh điển. Dự án tránh bằng cách luôn có timeout, ví dụ `mirrorTimeout` 10 giây cho goroutine mirror trong [proxy.go](../../internal/proxy/proxy.go) và `sync.WaitGroup` để Shutdown chờ chúng.

PHP Fibers (8.1) cũng là stackful như goroutine (tài liệu: mỗi Fiber có call stack riêng, suspend được từ hàm lồng sâu), nên AMPHP v3 viết code async trông như đồng bộ, không tô màu. Khác Go: Fiber không tự song song và không có scheduler trong runtime; thư viện event loop phải lập lịch.

### 6.4 So sánh tóm tắt

| Khía cạnh | Node async/await | Go goroutine | PHP Fiber (AMPHP) |
|---|---|---|---|
| Lưu trạng thái tạm dừng | Closure/máy trạng thái trên heap (stackless) | Stack riêng mỗi goroutine (stackful, 2 KB khởi đầu) | Stack riêng mỗi Fiber (stackful) |
| Dừng được ở đâu | Chỉ tại `await` | Bất kỳ lời gọi blocking nào, ở bất kỳ độ sâu | Bất kỳ đâu gọi `Fiber::suspend()` (thư viện gọi hộ) |
| Tô màu hàm | Có (async lan lên người gọi) | Không | Không |
| Ai lập lịch | Event loop libuv, hợp tác | Runtime Go, có preemption | Event loop của thư viện, hợp tác |
| Đa core | Không (một thread JS) | Có | Không (một thread mỗi process) |
| Data race trên biến | Không (một thread) | Có, phải đồng bộ | Không (một thread) |
| Huỷ việc | `AbortController` phải truyền tay | `context.Context` truyền xuyên suốt, mọi driver nhận ctx | `Cancellation` của AMPHP (phác thảo) |

### 6.5 Cùng một chương trình viết ba lần: tải N URL đồng thời có timeout

Đề: cho danh sách URL, tải đồng thời, trả về status và số byte mỗi URL; toàn bộ phải xong trong 3 giây, quá hạn thì huỷ mọi request đang chạy; một URL lỗi thì huỷ phần còn lại (fail-fast).

#### Node.js: `Promise.all` + `AbortController`

```js
// Node 18+ có fetch sẵn (Node 26 dùng Undici 8.0.2 làm nền cho fetch)
async function layTatCa(urls, timeoutMs = 3000) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(new Error('timeout')), timeoutMs);
  try {
    return await Promise.all(
      urls.map(async (url) => {
        const res = await fetch(url, { signal: controller.signal });
        const body = await res.arrayBuffer();
        return { url, status: res.status, bytes: body.byteLength };
      }),
    );
  } catch (err) {
    controller.abort(err); // Promise.all KHÔNG tự huỷ các fetch còn lại, phải huỷ tay
    throw err;
  } finally {
    clearTimeout(timer);
  }
}
```

Chuyện gì xảy ra bên dưới:
1. `urls.map(async ...)` gọi N hàm async; mỗi hàm chạy đồng bộ tới `await fetch(...)`. Undici mở socket (non-blocking), gửi request, trả Promise. Toàn bộ N request được "phát" trong vài micro giây trên một thread.
2. DNS: Undici mặc định dùng `dns.lookup` (kiến thức chung), tức đi qua thread pool 4 thread; N tên miền khác nhau thì DNS xếp hàng 4 cái một.
3. Các socket được theo dõi bằng epoll; khi có dữ liệu, poll phase chạy callback, Promise resolve, phần sau `await` chạy như microtask.
4. `Promise.all` reject ngay khi một Promise reject, nhưng **không huỷ** các Promise khác: chúng vẫn chạy và tốn tài nguyên. Vì vậy phải `controller.abort()` trong `catch`.
5. Không có giới hạn số request đồng thời: N = 10.000 thì bắn 10.000 request cùng lúc. Muốn giới hạn phải tự viết hàng đợi hoặc dùng thư viện kiểu p-limit.
6. Nếu muốn "lấy hết kết quả kể cả lỗi" thì dùng `Promise.allSettled`.

#### PHP: FPM cổ điển, `curl_multi`, và phác thảo AMPHP

Trong PHP-FPM cổ điển, code tuần tự `file_get_contents($url)` cho từng URL sẽ chờ lần lượt: N URL × độ trễ. Không có goroutine hay Promise. Cách đồng thời có sẵn từ lâu là **`curl_multi`**: libcurl tự quản lý nhiều kết nối non-blocking bên trong một lời gọi (kiến thức chung, chưa dẫn nguồn trong phiên).

```php
<?php
declare(strict_types=1);

/** @param list<string> $urls */
function layTatCa(array $urls, int $timeoutMs = 3000): array
{
    $mh = curl_multi_init();
    $handles = [];
    foreach ($urls as $i => $url) {
        $ch = curl_init($url);
        curl_setopt_array($ch, [
            CURLOPT_RETURNTRANSFER    => true,
            CURLOPT_TIMEOUT_MS        => $timeoutMs, // hạn cho TỪNG request
            CURLOPT_CONNECTTIMEOUT_MS => 1000,
        ]);
        curl_multi_add_handle($mh, $ch);
        $handles[$i] = $ch;
    }

    do {
        $status = curl_multi_exec($mh, $running);  // đẩy mọi transfer tiến thêm
        if ($running) {
            curl_multi_select($mh, 1.0);           // chờ socket sẵn sàng (select/poll bên trong libcurl)
        }
    } while ($running && $status === CURLM_OK);

    $out = [];
    foreach ($handles as $i => $ch) {
        $out[$i] = [
            'url'    => $urls[$i],
            'status' => curl_getinfo($ch, CURLINFO_RESPONSE_CODE),
            'bytes'  => strlen((string) curl_multi_getcontent($ch)),
            'error'  => curl_error($ch) ?: null,
        ];
        curl_multi_remove_handle($mh, $ch);
    }
    curl_multi_close($mh);
    return $out;
}
```

Chuyện gì xảy ra bên dưới:
1. Worker FPM vẫn là **một process, một thread**. Sự đồng thời nằm trong libcurl (C): nó mở N socket non-blocking và dùng select/poll để đẩy tất cả cùng lúc.
2. Toàn bộ thời gian chờ, worker vẫn bị chiếm: không phục vụ request HTTP nào khác. Đồng thời chỉ có **trong** request này.
3. Timeout ở đây là theo từng request (`CURLOPT_TIMEOUT_MS`); muốn fail-fast "một lỗi huỷ hết" phải tự kiểm trong vòng lặp và `curl_multi_remove_handle` các handle còn lại.
4. Đây chỉ đồng thời hoá HTTP qua curl. Query DB qua PDO vẫn tuần tự.

Phác thảo AMPHP v3 dùng Fibers (kiến thức chung; API cần kiểm lại theo tài liệu AMPHP trước khi dùng thật):

```php
<?php
use Amp\Http\Client\HttpClientBuilder;
use Amp\Http\Client\Request;
use Amp\TimeoutCancellation;
use function Amp\async;
use function Amp\Future\await;

$client = HttpClientBuilder::buildDefault();
$cancel = new TimeoutCancellation(3);        // giây, dùng chung cho mọi request

$futures = [];
foreach ($urls as $i => $url) {
    $futures[$i] = async(function () use ($client, $url, $cancel): array {
        $resp = $client->request(new Request($url), $cancel); // Fiber suspend ở đây khi chờ socket
        $body = $resp->getBody()->buffer($cancel);
        return ['url' => $url, 'status' => $resp->getStatus(), 'bytes' => strlen($body)];
    });
}
$ketQua = await($futures); // chờ tất cả; một Future lỗi thì ném lỗi
```

Bên dưới: mỗi `async()` chạy hàm trong một Fiber; khi client cần chờ socket, thư viện gọi `Fiber::suspend()` và event loop (Revolt) chuyển sang Fiber khác; khi socket sẵn sàng, Fiber được resume. Mô hình giống goroutine về cách viết, giống Node về lập lịch (một thread, hợp tác). Chạy trong FPM thì vẫn chỉ đồng thời trong một request; muốn server async thật phải chạy app server riêng (AMPHP HTTP server, Swoole...).

#### Go: goroutine + `errgroup` + `context`

```go
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"
)

type KetQua struct {
	URL    string
	Status int
	Bytes  int64
}

// client dùng chung: giữ pool kết nối keep-alive, an toàn đồng thời.
var client = &http.Client{}

func layTatCa(ctx context.Context, urls []string) ([]KetQua, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second) // hạn cho CẢ lô
	defer cancel()

	out := make([]KetQua, len(urls))
	g, ctx := errgroup.WithContext(ctx) // lỗi đầu tiên sẽ huỷ ctx cho mọi goroutine
	g.SetLimit(20)                      // tối đa 20 request cùng lúc

	for i, u := range urls { // Go 1.22+: i, u là biến mới mỗi vòng
		g.Go(func() error {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return err
			}
			resp, err := client.Do(req)
			if err != nil {
				return fmt.Errorf("get %s: %w", u, err)
			}
			defer resp.Body.Close()
			n, err := io.Copy(io.Discard, resp.Body)
			if err != nil {
				return fmt.Errorf("read %s: %w", u, err)
			}
			out[i] = KetQua{URL: u, Status: resp.StatusCode, Bytes: n} // mỗi goroutine ghi ô riêng: không race
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}
```

Bản không fail-fast (giống `Promise.allSettled`), chỉ dùng stdlib, `sync.WaitGroup.Go` có từ Go 1.25:

```go
type KetQuaDu struct {
	KetQua
	Err error
}

func layTatCaKhongHuy(ctx context.Context, urls []string) []KetQuaDu {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	out := make([]KetQuaDu, len(urls))
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Go(func() {
			kq, err := layMot(ctx, u)
			out[i] = KetQuaDu{KetQua: kq, Err: err}
		})
	}
	wg.Wait()
	return out
}

func layMot(ctx context.Context, u string) (KetQua, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return KetQua{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return KetQua{}, err
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, resp.Body)
	return KetQua{URL: u, Status: resp.StatusCode, Bytes: n}, err
}
```

(Bản này cần thêm `import "sync"`.)

Chuyện gì xảy ra bên dưới:
1. `g.Go` tạo goroutine (khi chưa vượt `SetLimit`; vượt thì `g.Go` chặn chờ slot). Mỗi goroutine có stack 2 KB, được đặt vào run queue của P hiện tại; P rảnh sẽ cướp việc nên chúng rải lên mọi core.
2. `client.Do` lấy kết nối từ pool của `http.Transport` hoặc dial mới. Dial, TLS handshake, ghi request, đọc response đều là `conn.Read/Write`; khi socket chưa sẵn sàng, goroutine park trên netpoller, thread chạy goroutine khác.
3. Phân giải DNS: resolver thuần Go của net (khi dùng được) cũng chạy qua netpoller, không chiếm thread; khi phải dùng resolver của libc qua cgo thì chiếm thread (kiến thức chung, chưa dẫn nguồn trong phiên).
4. Khi một goroutine trả lỗi, `errgroup` gọi `cancel` của ctx; mọi `client.Do` đang chạy thấy ctx bị huỷ và trả lỗi ngay, đóng kết nối. Đây là thứ `Promise.all` không tự làm.
5. Hết 3 giây, `context.WithTimeout` huỷ ctx: cùng cơ chế.
6. `out[i]` được ghi bởi đúng một goroutine mỗi ô, và `g.Wait()` tạo quan hệ happens-before trước khi đọc `out`, nên không có data race.
7. Phần tính toán (parse JSON chẳng hạn) nếu có thì chạy song song trên nhiều core.

Lưu ý trung thực: `errgroup` nằm ở module `golang.org/x/sync`, không thuộc stdlib. Trong repo, `golang.org/x/sync` chỉ là phụ thuộc gián tiếp (`// indirect` trong go.mod), code dự án chưa dùng errgroup trực tiếp; các chỗ chạy song song trong dự án dùng `sync.WaitGroup` + `context.WithTimeout` + `select` (ví dụ [shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 56–83).

#### Bảng đối chiếu ba bản

| Câu hỏi | Node | PHP (curl_multi trong FPM) | Go |
|---|---|---|---|
| Thread nào chờ socket? | Không thread nào (epoll), một thread JS điều phối | Thread duy nhất của worker, bên trong libcurl | Không thread nào (netpoller), nhiều thread chạy goroutine |
| Huỷ khi một cái lỗi | Phải `abort()` tay | Phải tự gỡ handle | `errgroup.WithContext` tự huỷ ctx |
| Giới hạn đồng thời | Tự viết hoặc thư viện | Tự chia lô | `g.SetLimit(n)` |
| Phần CPU sau khi tải | Một core | Một core | Mọi core |
| Request HTTP khác của server trong lúc này | Vẫn được phục vụ (nếu callback ngắn) | Worker này bận, request khác phải tìm worker khác | Vẫn được phục vụ |

### 6.6 Kịch bản trả lời phỏng vấn

**Câu hỏi:** "JS chỉ có một luồng mà sao nhanh? Go thì sao?"

**Trả lời mẫu (khoảng 1 phút):** "Em hiểu là JS chỉ chạy mã của mình trên một thread, nhưng I/O không chạy trên thread đó. Socket thì Node giao cho epoll hay kqueue của OS, còn file, `dns.lookup`, `crypto.pbkdf2`, zlib thì đi vào thread pool libuv, mặc định 4 thread. Thread JS chỉ điều phối callback ngắn, nên không tốn một thread và context switch cho mỗi request; với việc I/O-bound thì một thread là đủ. Cái giá là mọi callback phải ngắn: một vòng lặp CPU sẽ chặn tất cả. Dự án em có ví dụ thật, NB-058, một payload Decimal giả làm decimal.js lặp vô hạn và cả Nest ngừng phục vụ. Go giải cùng bài toán theo cách khác: mỗi request là một goroutine có stack riêng 2 KB, code viết tuần tự, khi chờ socket thì runtime park goroutine qua netpoller, cũng dùng epoll bên dưới. Khác biệt là Go có nhiều thread chạy song song trên mọi core và có preemption, nên một goroutine CPU nặng không làm đứng server; đổi lại em phải lo data race."

**Hỏi sâu 1:** "Vậy async/await với goroutine khác nhau ở bản chất là gì?"
**Trả lời:** "async/await là stackless: hàm được biến thành máy trạng thái, biến cục bộ cần giữ qua `await` nằm trên heap, chỉ dừng được ở chỗ có `await`, nên async lan lên người gọi, gọi là tô màu hàm. Goroutine là stackful: runtime giữ nguyên stack, dừng được ở bất kỳ lời gọi blocking nào, ở bất kỳ độ sâu nào, nên không có hàm màu đỏ. Thư viện Go chỉ cần một bản API blocking; người gọi tự quyết chạy đồng thời bằng `go`."

**Hỏi sâu 2:** "Goroutine rẻ thế thì có nhược điểm gì so với event loop?"
**Trả lời:** "Ba cái. Một, song song thật nên có data race thật; em phải dùng mutex, atomic hoặc channel và nên chạy `go test -race`, dự án em hiện chưa bật `-race` trong CI, đó là việc em muốn thêm. Hai, goroutine dễ bị rò nếu chặn mãi trên channel hay I/O không có timeout; dự án em đặt `mirrorTimeout` 10 giây cho goroutine mirror và chờ chúng bằng WaitGroup khi shutdown. Ba, mỗi goroutine có stack riêng nên tốn hơn một Promise một chút; với hàng trăm nghìn kết nối vẫn ổn, nhưng không phải miễn phí."

**Hỏi sâu 3:** "Node có `worker_threads` rồi, sao không dùng cho phần nặng?"
**Trả lời:** "Được, và với team đông dev TypeScript đó thường là lựa chọn hợp lý hơn viết lại. Nhưng `worker_threads` là isolate V8 riêng, không chia sẻ object JS; dữ liệu phải serialize qua `postMessage` hoặc dùng `SharedArrayBuffer`. Nó hợp với việc nặng đóng gói được, không hợp nếu mọi request đều có phần CPU đáng kể. Trong Go thì phần CPU tự rải lên các core, không phải thiết kế riêng."

**Bẫy:** nói "Node đa luồng nên nhanh" hoặc "Go nhanh hơn Node X lần" mà không có số đo; hoặc nói `await` tạo thread mới.

Nguồn: [Node.js: Event Loop](https://nodejs.org/en/learn/asynchronous-work/event-loop-timers-and-nexttick) · [Node.js: Don't Block the Event Loop](https://nodejs.org/en/learn/asynchronous-work/dont-block-the-event-loop) · [PHP manual: Fibers](https://www.php.net/manual/en/language.fibers.php) · [Go FAQ](https://go.dev/doc/faq) · [Go 1.14 Release Notes](https://go.dev/doc/go1.14) · [Go 1.25 Release Notes](https://go.dev/doc/go1.25) · [net/http/client.go](https://go.dev/src/net/http/client.go)

---

## 7. Khi nào chọn cái nào

### 7.1 Hướng dẫn quyết định

```
Việc chính của hệ thống là gì?
│
├─ Web CRUD, CMS, admin, cần ship nhanh, team PHP sẵn có
│     → PHP (Laravel/Symfony) trên FPM. Cần nhanh hơn: OPcache/preload, cache,
│       rồi mới tính FrankenPHP worker / RoadRunner / Swoole.
│
├─ BFF cho frontend, team fullstack TypeScript, realtime vừa phải (Socket.IO),
│  nhiều tích hợp SaaS có SDK npm
│     → Node.js (NestJS). Việc CPU nặng: worker_threads hoặc tách service.
│
├─ Nhiều kết nối dài (agent, WebSocket, gRPC stream, mTLS), pipeline xử lý sự kiện
│  đồng thời, proxy/gateway, CLI hay agent cần phân phối một binary, hạ tầng
│     → Go.
│
└─ Đã có hệ thống chạy ổn, chỉ một điểm nóng chậm
      → ĐO trước (profiling, p99, đâu là nút cổ chai: DB? CPU? I/O?).
        Thường sửa query/index hoặc tách đúng service nóng, không viết lại cả hệ.
```

### 7.2 Ưu nhược điểm trung thực

**Go**
- Ưu: concurrency và parallelism trong một process với code tuần tự; stdlib mạng và crypto mạnh (`net/http`, `crypto/tls`); binary tĩnh dễ deploy; GC độ trễ thấp; công cụ đi kèm tốt (`go test`, fuzz, pprof, race detector, `gofmt`, `go vet`); code đồng phục, dễ đọc khi đổi người.
- Nhược:
  - **Dài dòng:** nhiều code tường minh, không decorator, không "phép thuật".
  - **Boilerplate lỗi:** `if err != nil { return ..., fmt.Errorf("...: %w", err) }` lặp lại khắp nơi. Đổi lại luồng lỗi nhìn thấy được.
  - **Hệ sinh thái web framework nhỏ hơn:** không có thứ tương đương NestJS hay Laravel về độ "pin kèm sẵn". Dự án phải tự viết nhiều thứ Nest có sẵn: đọc body JSON giống Node (`platform/jsbody`), validation giống `ValidationPipe` (`platform/jsquery`), sắp tới là lớp Engine.IO/Socket.IO (SP6, chưa làm).
  - **Generics còn giới hạn:** có từ 1.18; trước 1.27 method không có type parameter riêng; 1.27 thêm generic methods nhưng chúng không implement được method của interface.
  - **Data race và goroutine leak** là lớp bug mới với người từ PHP/Node.
  - Thiếu một số thứ quen tay: không có enum thật (dùng hằng `iota`), không có optional/union type, `nil` interface khác interface chứa con trỏ nil (bẫy kinh điển, xem [Kiến thức Go](02-kien-thuc-go.md)).

**Node.js**
- Ưu: một ngôn ngữ cho FE và BE; npm khổng lồ; NestJS cho cấu trúc rõ ràng, DI, decorator; I/O-bound rất tốt; TypeScript cho trải nghiệm kiểu tĩnh lúc phát triển.
- Nhược: CPU-bound chặn tất cả; một core mỗi process; kiểu bị xoá lúc chạy nên vẫn cần validate input (chính vì vậy NB-058 xảy ra: object lạ lọt vào chỗ kỳ vọng chuỗi); phụ thuộc npm sâu (rủi ro chuỗi cung ứng); ORM như Prisma tiện nhưng phải thoát ra SQL thô ở chỗ cần kiểm soát (Nest của dự án thoát 63 lần).

**PHP**
- Ưu: share-nothing nên dễ suy luận, cô lập lỗi tốt; deploy và hot reload đơn giản; Laravel/Symfony rất trưởng thành; PHP hiện đại (8.x) có kiểu, enum, readonly, JIT; chi phí hosting thấp.
- Nhược: mỗi request đồng thời tốn một process; bootstrap mỗi request; không hợp kết nối dài trong FPM; mô hình long-running giải quyết được nhưng mang lại đúng những rủi ro (rò state, rò bộ nhớ) mà PHP vốn tránh.

### 7.3 Với JD EDR Server

JD mô tả service kết nối và quản lý số lượng lớn agent Windows/Linux qua TLS/mTLS, nhận telemetry, gửi policy và lệnh, pipeline realtime chuẩn hoá và làm giàu dữ liệu. Đặc điểm: nhiều kết nối sống lâu, mã hoá trên mọi kết nối, xử lý sự kiện đồng thời khối lượng lớn. Đây là vùng mạnh của Go: goroutine-per-connection, `crypto/tls` trong stdlib (Go 1.26 bật mặc định trao đổi khoá hậu lượng tử lai `SecP256r1MLKEM768`), pipeline bằng channel và worker pool, binary tĩnh dễ đóng gói. PHP-FPM không hợp; Node làm được phần API quản trị nhưng phần giữ kết nối và xử lý CPU sẽ dồn lên một thread mỗi process.

Nói trung thực khi được hỏi: dự án của em **chưa có** TLS/mTLS server, gRPC hay Kafka; em hiểu cơ chế và biết sẽ làm thế nào (xem [Concurrency, mạng, TLS](04-concurrency-network-tls.md) và [Đối chiếu JD](01-doi-chieu-jd.md)).

Nguồn: [Go 1.26 Release Notes](https://go.dev/doc/go1.26) · [Go 1.27 Release Notes](https://go.dev/doc/go1.27) · [FrankenPHP: Worker mode](https://frankenphp.dev/docs/worker/) · JD: https://vsec.com.vn/backend-software-engineer-edr-server/36835/

---

## 8. Vì sao em migrate NestJS sang Go

Đây là câu quan trọng nhất của file. Người phỏng vấn không chờ bạn nói "Go nhanh hơn"; họ muốn thấy bạn ra quyết định có cơ sở, biết đánh đổi, và trung thực về hiện trạng. Mọi dữ kiện dưới đây lấy từ [spec tổng](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md) §0–§7 và tài liệu trong repo.

### 8.1 Dữ kiện cần thuộc

| Nhóm | Dữ kiện | Ở đâu |
|---|---|---|
| Quy mô | 27 module, 38 controller, 142 endpoint, 44 model Prisma trên 6 schema PG, khoảng 40k LOC | spec §0 |
| Mục tiêu kép | (1) thay thế production 1:1, cùng hợp đồng, frontend không sửa; (2) học Go và kiến trúc backend hiệu năng cao. "Hợp đồng cố định chính là bộ test acceptance" | spec §1, D1 |
| Ràng buộc | R1 frontend không sửa; R2 cùng database, Prisma giữ DDL; R3 cùng Redis/RabbitMQ, key và topology trùng tuyệt đối; R4 chưa deploy production nhưng làm đúng quy trình production; R5 tự viết Engine.IO/Socket.IO | spec §2 |
| Cutover | D2 strangler + shadow + contract test, loại big-bang | spec §3 |
| Proxy | D10 tự viết bằng Go (`httputil.ReverseProxy`), vì nginx/Traefik mirror nhưng **vứt response**, không diff được; `routes.yaml` ba mode `nest`/`shadow`/`go`; rollback = sửa một dòng + SIGHUP | spec §3, §6.1; [proxy.go](../../internal/proxy/proxy.go), [routes.go](../../internal/proxy/routes.go), [routes.yaml](../../routes.yaml) |
| Kiểm chứng mutation | D11 parallel replay: reset DB về seed, chạy kịch bản lên Nest, chụp response + dump DB; reset; chạy lên Go; so cả hai. Lý do: mirror mutation là chạy hai lần, tác dụng phụ kép | spec §3, §6.2; [test/shadow/replaydiff](../../test/shadow/replaydiff) |
| So sánh | D12 so có cấu trúc, giá trị lá tuyệt đối và đúng kiểu (`"100.0000"` khác `"100"`), không so byte thô | spec §6.3 |
| Kiến trúc | D3 idiomatic Go `handler → service → store`, wiring tường minh, không DI container, không reflection | spec §3, §4.2 |
| Data layer | D5 sqlc + pgx trên một `pgxpool`: 36 điểm, GORM 25, ent 22 (pgx thuần cũng 36 nhưng tốn công và kém an toàn refactor) | spec §3.1 |
| Router | D8 `chi` v5 vì tương thích `net/http` thuần, loại Gin, Echo, Fiber | spec §3 |
| Test cũ | D15 không port 863 unit test vì chúng assert trên mock Prisma, pass cả với bản port sai SQL | spec §3 |
| Lý do D5 | Chỉ 42/142 endpoint có SQL đổi hình lúc runtime; Nest đã **thoát khỏi Prisma 63 lần trong 21 file** (`UPDATE ... WHERE guard RETURNING`, `FOR UPDATE SKIP LOCKED`, `pg_try_advisory_xact_lock`, `ON CONFLICT DO NOTHING RETURNING`); ent gãy vì 5 composite PK; GORM gãy vì `TablePrefix` toàn cục và bỏ qua zero-value trong khi `deleted = 0`, `status = 1` là điều kiện mang tải | spec §3.1 |
| Lỗi transaction của Nest | (1) voucher auto-claim chạy ngoài tx, sống sót qua rollback, comment trong code nói sai; (2) `AuditService.log` lấy connection thứ hai trong lúc tx đang mở, có thể deadlock pool dưới PgBouncer; (3) bốn chỗ `tx ?? this.prisma`. Go ép store nhận `pgx.Tx` nên ba lỗi này không viết ra được | spec §7.5 |
| CPU-bound | NB-058: một request anonymize làm decimal.js lặp vô hạn, Nest ngừng phục vụ mọi người dùng; Go trả 500 trước UPDATE (ID-036) | [nest-bugs.md](../nest-bugs.md), [intentional-diffs.md](../intentional-diffs.md) |
| Chính sách lỗi | "Hợp đồng đóng băng. Nội tại tự do. Sai khác có chủ đích phải đăng ký." Lỗi Nest port nguyên rồi ghi sổ: 106 dòng NB, 40 dòng ID | spec §7.8; nest-bugs.md, intentional-diffs.md |
| Kết quả replay SP3 | 3c 1157 cặp, 3d.1 643, 3d.2 990, 3e 2375, 3f 2339, 3g 1759, đều 0 diff | spec các lát 3c–3g, `00-du-an-va-jd.md` |
| Tiến độ thật | 80/142 route có code Go; **26 route đang ở mode `go` trên dev**; SP4 trading, SP5 flash-sale engine, SP6 realtime chưa làm | [routes.yaml](../../routes.yaml), [cutover-log.md](../cutover-log.md) |
| Chưa có | Chưa benchmark Nest vs Go; chưa chạy production; chưa có `-race` trong CI, chưa có pprof | `00-du-an-va-jd.md`, CI |

### 8.2 Bản 60 giây

> "Dự án flash-sale ban đầu em viết bằng NestJS với Prisma, khoảng 142 endpoint. Em viết lại sang Go với hai mục tiêu đặt ngang nhau: thay thế được 1:1, frontend không sửa một dòng, và học Go một cách nghiêm túc. Hợp đồng API của Nest được đóng băng và dùng làm oracle, nên bên trong em được tự do viết theo kiểu Go.
>
> Em không làm big-bang mà làm strangler: một reverse proxy tự viết bằng Go đứng trước, mỗi route có ba chế độ nest, shadow, go trong một file yaml, rollback là sửa một dòng rồi gửi SIGHUP. Em tự viết proxy vì mirror của nginx vứt response, không so được. Route GET thì shadow diff; route ghi thì parallel replay: reset DB, chạy cùng kịch bản lên Nest và Go, so cả response lẫn dump DB. Các lát SP3 đều 0 diff trên hàng nghìn cặp.
>
> Về lý do kỹ thuật: Nest đã phải thoát khỏi Prisma 63 lần để viết SQL tay, nên em chọn sqlc với pgx; và em gặp một bug thật là một request làm event loop của Nest đứng hẳn. Còn nói thật là dự án chưa lên production, chưa benchmark, hiện 26 trên 142 route đang chạy Go trên dev."

### 8.3 Bản 3 phút

> **Bối cảnh.** "Flash-sale là dự án cá nhân của em: backend NestJS + Prisma, 27 module, 142 endpoint, 44 model trên 6 schema PostgreSQL, dùng Redis, RabbitMQ, Elasticsearch, frontend Next.js. Em chuyển sang Go vì hai lý do em ghi ngay đầu spec: thay thế production 1:1, và học Go cùng kiến trúc backend hiệu năng cao. Hai mục tiêu này bổ trợ nhau: có hợp đồng cố định làm oracle thì em mới dám thử nghiệm kiến trúc mới mà không sợ sai âm thầm."
>
> **Vì sao Go cho bài toán này.** "Những phần nóng của flash-sale là nhiều kết nối đồng thời, realtime, và chỗ nào cũng cần kiểm soát SQL và transaction chặt. Go cho em concurrency và parallelism trong một binary, code tuần tự nhưng runtime không block thread, và một lớp dữ liệu viết bằng SQL thật. Khi khảo sát code Nest em thấy hai điều. Một, Nest đã thoát khỏi Prisma 63 lần trong 21 file, đúng ở những chỗ correctness quan trọng nhất: `UPDATE ... WHERE guard RETURNING`, `FOR UPDATE SKIP LOCKED`, advisory lock, `ON CONFLICT DO NOTHING`. ORM không giúp gì ở đó. Hai, có ba lỗi transaction: voucher auto-claim chạy ngoài transaction nên sống sót qua rollback, audit log lấy connection thứ hai giữa transaction có thể deadlock pool dưới PgBouncer, và mấy chỗ `tx ?? this.prisma`. Trong Go em ép store nhận `pgx.Tx`, nên ba lỗi đó không viết ra được nữa. Ngoài ra có NB-058: một payload Decimal giả làm decimal.js lặp vô hạn sau UPDATE, cả Nest ngừng phục vụ tới khi restart. Đó là bản chất một luồng của Node."
>
> **Quyết định chính.** "Em chấm bốn phương án data layer trên 9 tiêu chí: sqlc + pgx 36 điểm, GORM 25, ent 22. GORM gãy vì `TablePrefix` toàn cục và bỏ qua zero-value, mà schema của em có `deleted = 0`, `status = 1` là điều kiện thật. ent gãy vì 5 bảng composite primary key. Router em chọn chi vì nó là `net/http` thuần. Không dùng DI container: mỗi module có `Deps`, `New`, `Mount`, wiring viết tay, lỗi wiring thành lỗi biên dịch. Em cũng quyết định không port 863 unit test của Nest vì chúng assert trên mock Prisma, port sai SQL vẫn pass."
>
> **Kiểm chứng.** "Strangler qua proxy tự viết, vì nginx và Traefik mirror nhưng vứt response. GET thì shadow diff, so có cấu trúc, giá trị lá tuyệt đối, ví dụ `"100.0000"` khác `"100"`. Mutation không mirror được vì sẽ chạy hai lần, nên em dùng parallel replay: reset DB về seed, chạy kịch bản lên Nest, chụp response và dump DB, reset, chạy lên Go, so cả hai. So dump DB quan trọng hơn response vì một bản port có thể trả 201 y hệt mà ghi sai bảng. Lát 3e product write là 2375 cặp, 3f voucher 2339 cặp, đều 0 diff. Lỗi của Nest em port nguyên rồi ghi sổ, hiện 106 dòng NB; sai khác có chủ đích thì đăng ký riêng, 40 dòng ID, để replay biết đó là kỳ vọng."
>
> **Trung thực về cái giá.** "Viết lại tốn công: hiện 80 trên 142 route có code Go nhưng mới 26 route chạy mode go trên dev; trading, flash-sale engine và realtime chưa làm. Dự án chưa lên production và em chưa benchmark có kiểm soát giữa Nest và Go, nên em không nói được Go nhanh hơn bao nhiêu. Hai backend dùng chung DB, Redis, RabbitMQ nên có rủi ro riêng: cron chạy đôi, consumer chạy đôi, ghi timestamp sai múi giờ, em liệt kê tám nguy cơ trong spec và có cách xử lý từng cái. Nếu là một team đông dev TypeScript ở công ty, em nghĩ tối ưu điểm nóng trong Nest hoặc tách một service nóng sang Go có thể hợp lý hơn viết lại toàn bộ. Với em, đây vừa là bài thay thế, vừa là cách học Go có kỷ luật."

### 8.4 Câu hỏi đào sâu và cách trả lời

**Hỏi sâu 1:** "Nếu chỉ vì hiệu năng thì có nên viết lại không?"
**Trả lời:** "Không nên mặc định. Em sẽ đo trước: p50, p99, CPU, bộ nhớ, và xem nút cổ chai ở đâu. Rất thường là DB: thiếu index, query N+1, giữ lock lâu. Ví dụ ngay trong spec em ghi outbox publisher của Nest giữ tới 100 row lock xuyên 100 lần publish AMQP; sửa là gộp `UPDATE ... WHERE id = ANY($1)` và đẩy publish ra ngoài cửa sổ giữ lock, đổi ngôn ngữ không sửa được cái đó. Nếu đúng là CPU thì tách đúng service nóng, như flash-sale engine, sang Go trước. Dự án của em viết lại toàn bộ vì có mục tiêu học, và em làm theo strangler để rủi ro được chặn từng route."

**Hỏi sâu 2:** "Vậy Go nhanh hơn Nest bao nhiêu trong dự án của em?"
**Trả lời:** "Em chưa đo benchmark có kiểm soát, nên em không đưa con số. Nếu đo, em sẽ dùng k6 hoặc vegeta bắn cùng một endpoint qua shadowproxy lần lượt ở mode nest và mode go, cùng DB, cùng pool 30 connection, cùng dữ liệu seed, đo p50/p99, throughput, CPU và RSS, và chạy đủ lâu để GC ổn định. Em đoán với endpoint I/O-bound khác biệt sẽ nhỏ vì cả hai đều chờ PG; khác biệt rõ hơn ở endpoint có phần CPU hoặc khi tải cao làm event loop bị chiếm. Nhưng đó là giả thuyết, em sẽ không nói như kết quả."

**Hỏi sâu 3:** "Vì sao không dùng Gin và GORM cho nhanh?"
**Trả lời:** "Gin có context riêng, em chọn chi vì handler vẫn là `http.Handler` thuần, middleware của stdlib và của em dùng chung được. Với GORM, em chấm điểm trên code thật chứ không theo cảm tính: `TablePrefix` của GORM là toàn cục theo `*gorm.DB`, mà checkout ghi một transaction xuyên 4 schema 9 bảng, sáu `*gorm.DB` không share được một `*sql.Tx`. Và GORM bỏ qua zero-value khi update hoặc query theo struct, trong khi `deleted = 0`, `status = 1`, `usage_limit = 0` là điều kiện mang tải. Bỏ sót một điều kiện là lỗi dữ liệu âm thầm. sqlc sinh khoảng 230 query cố định có kiểu, phần động thì viết pgx tay trong `store_dynamic.go` với allowlist sort và một hàm quote identifier duy nhất."

**Hỏi sâu 4:** "Hai backend cùng chạy trên một DB và Redis thì rủi ro gì? Em xử lý ra sao?"
**Trả lời:** "Spec em liệt kê tám nguy cơ. Ví dụ: cron chạy đôi, Nest dùng `pg_try_advisory_xact_lock(hashtext('...'))`, Go phải gọi `hashtext` phía server với đúng chuỗi literal, tự băm trong Go là ra key khác và cả hai cùng chạy. Consumer RabbitMQ chạy đôi thì message chia ngẫu nhiên, nên mỗi consumer thuộc đúng một backend tại một thời điểm, cắt theo consumer. GET có tác dụng phụ, rate limit ghi Redis, `/search` ghi DB, nên proxy gắn dấu mirror có bí mật và Go tắt tác dụng phụ khi thấy dấu. Nguy cơ hỏng dữ liệu duy nhất là timestamp: schema dùng `timestamp without time zone`, nên Go chỉ lấy giờ qua `clock.NowUTC`, có lint cấm `time.Now` và có self-test từ chối khởi động nếu múi giờ phiên PG khác UTC."

**Hỏi sâu 5:** "Không có DI container, không port unit test cũ, vậy em đảm bảo đúng bằng gì?"
**Trả lời:** "Theo tầng. Unit test cho logic thuần; integration test chạy với PostgreSQL 16 và Redis thật trong GitHub Actions; fuzz test cho bộ đọc JSON; gate sqlc drift để schema và query không lệch. Trên hết là so với Nest thật: golden contract, shadow diff cho GET và parallel replay cho mutation, cổng mỗi route ít nhất 100 cặp, mỗi biến thể ít nhất 5 cặp, 0 diff. DI thì em dùng interface nhỏ khai ở phía dùng và `Deps` struct, nên test thay phụ thuộc bằng fake rất dễ mà không cần container. Còn 863 test cũ assert trên mock Prisma, nên em đọc chúng như đặc tả rồi viết lại ở tầng integration, chứ không port."

**Hỏi sâu 6:** "Nếu làm lại, em sẽ làm khác gì?"
**Trả lời:** "Ba điều. Một, đo baseline hiệu năng của Nest ngay từ đầu để sau này có số so sánh. Hai, cắt route lên dev sớm hơn sau mỗi lát thay vì để code đi trước: hiện có 80 route có code nhưng mới 26 route cắt, khoảng cách đó là rủi ro tích luỹ. Ba, bật `go test -race` và pprof nội bộ từ SP0. Còn về quy trình, ở lát 3a, 3b em làm khảo sát, addendum, plan riêng cho từng lát và thấy quá chậm, nên từ 3c em đổi sang phiếu module một trang cộng corpus DTO tự sinh từ metadata của Nest, nhưng vẫn giữ quy trình đầy đủ cho route chạm quyền sở hữu, idempotency, outbox hay tiền."

**Bẫy:** nói "Go nhanh hơn nên em viết lại", đưa con số hiệu năng không có, nói dự án "đã chạy production", hoặc chê Node một chiều. Người phỏng vấn đánh giá cao việc bạn tự nêu cái giá và điều kiện để không viết lại.

**Ôn thêm:** [Câu hỏi dự án và hành vi](13-cau-hoi-du-an-va-hanh-vi.md) · [PostgreSQL](05-postgresql.md) · [Đối chiếu JD](01-doi-chieu-jd.md)

Nguồn: repo [spec tổng](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md) §0–§7, [quy trình lát nhanh](../superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md), [nest-bugs.md](../nest-bugs.md), [intentional-diffs.md](../intentional-diffs.md), [routes.yaml](../../routes.yaml)

---

## 9. Kiến thức cốt lõi mỗi ngôn ngữ người phỏng vấn hay hỏi

Checklist để tự kiểm. Mỗi mục là một câu hỏi hay gặp và câu trả lời ngắn đủ ý. Mục nào ghi "(kiến thức chung)" là chưa đối chiếu nguồn chính thức khi soạn.

### 9.1 PHP (12 mục)

1. **PHP-FPM xử lý request thế nào?** Master quản lý pool worker; mỗi worker một request tại một thời điểm; trần đồng thời là `pm.max_children`; phần dư chờ ở backlog (mặc định 511).
2. **`static` / `dynamic` / `ondemand`?** Cố định; dao động giữa min/max spare với trần `max_children`; spawn khi cần và kill worker rảnh sau `process_idle_timeout` (mặc định 10 s).
3. **`pm.max_requests`, `request_terminate_timeout`?** Tái sinh worker sau N request để chặn rò bộ nhớ (mặc định 0); kill request quá hạn (mặc định 0).
4. **Share-nothing nghĩa là gì, ưu nhược?** Mỗi request khởi tạo và vứt toàn bộ state; ưu: cô lập, không race, dễ suy luận; nhược: bootstrap mỗi request, không cache in-memory, không giữ kết nối lâu.
5. **OPcache làm gì? Preload?** Lưu opcode đã biên dịch trong shared memory (mặc định 128 MB); preload (7.4+) nạp class/function một lần lúc khởi động cho mọi request; tắt `validate_timestamps` thì phải reset khi deploy.
6. **JIT có bật mặc định không?** Không: từ 8.4 `opcache.jit=disable` mặc định (trước là `tracing`), `jit_buffer_size` mặc định 64M; ít giúp web I/O-bound.
7. **zval, refcount, copy-on-write, cycle GC?** (kiến thức chung) Giá trị phức có refcount, về 0 là giải phóng ngay; gán mảng không chép tới khi sửa; vòng tham chiếu được dọn bởi cycle collector hoặc `gc_collect_cycles()`.
8. **`declare(strict_types=1)` làm gì?** (kiến thức chung) Bật kiểm kiểu nghiêm theo từng file cho lời gọi hàm từ file đó: không tự ép `"5"` thành `5`.
9. **Tính năng mới đáng nói của 8.4/8.5/8.6?** 8.4 property hooks, asymmetric visibility; 8.5 pipe `|>`, `clone with`, `#[\NoDiscard]`; 8.6 partial function application `?`, `Io\Poll`, `\Time\Duration`, session an toàn hơn mặc định.
10. **Enum, readonly, Fibers có từ bản nào?** (kiến thức chung với enum/readonly) 8.1 cả ba; Fibers là hàm full-stack có thể suspend (đã đối chiếu tài liệu).
11. **Long-running PHP (FrankenPHP worker, Swoole, RoadRunner) khác gì FPM, rủi ro gì?** Boot một lần, phục vụ nhiều request; rủi ro rò state (static, global, `ini_set`, timezone, random không reset), rò bộ nhớ, kết nối DB chết; FrankenPHP mặc định 2 worker/CPU, giới hạn `MAX_REQUESTS`.
12. **Composer và PSR?** (kiến thức chung) Composer quản lý phụ thuộc và autoload; PSR-4 autoload, PSR-7 HTTP message, PSR-15 middleware, PSR-11 container, PSR-3 logger.

### 9.2 Node.js (12 mục)

1. **Node có thật đơn luồng không?** Mã JS chạy một thread; process có thread pool libuv (mặc định 4, tối đa 1024) và thread nền V8 (GC, JIT).
2. **Các phase event loop?** timers → pending callbacks → idle/prepare → poll → check → close; từ libuv 1.45 (Node 20) timers chạy sau poll mỗi vòng.
3. **`setImmediate` vs `setTimeout(0)`?** Ở main module thứ tự không xác định; trong callback I/O `setImmediate` luôn trước.
4. **`process.nextTick` vs Promise microtask?** (kiến thức chung về thứ tự) Trong CommonJS nextTick xả trước Promise; ESM có thể khác; nextTick đệ quy bỏ đói I/O; tài liệu khuyên dùng `setImmediate`.
5. **API nào dùng thread pool?** fs (trừ FSWatcher và bản sync), `dns.lookup`, `crypto.pbkdf2/scrypt/randomBytes/randomFill/generateKeyPair`, zlib async, addon; mạng thì không, dùng epoll/kqueue/IOCP.
6. **Điều gì chặn event loop?** Vòng lặp CPU, regex ReDoS, `JSON.parse` payload lớn (50 MB khoảng 1,3 s), API `*Sync`, bcrypt thuần JS. Ví dụ dự án: NB-058.
7. **Xử lý CPU-bound?** Partition bằng `setImmediate`, offload (addon, `worker_threads`), cluster/pm2, tách service, giới hạn input.
8. **`worker_threads` vs `cluster`?** (kiến thức chung) Worker là thread với V8 isolate riêng trong cùng process, giao tiếp `postMessage`/`SharedArrayBuffer`; cluster là nhiều process chia một port, mỗi process một event loop.
9. **V8 tối ưu code thế nào?** Ignition → Sparkplug → Maglev → TurboFan dựa trên type feedback; giả định sai thì deoptimize; giữ shape object ổn định (hidden class, kiến thức chung).
10. **Backpressure trong streams?** (kiến thức chung) `write()` trả `false` khi vượt `highWaterMark`, chờ `'drain'`; dùng `pipeline()` để tự lo backpressure và lỗi.
11. **NestJS request lifecycle?** Middleware → Guard → Interceptor (trước) → Pipe → Handler → Interceptor (sau, đảo ngược) → Exception filter.
12. **Phiên bản Node nên dùng cho production?** Chỉ Active/Maintenance LTS; hiện Node 26 là LTS mới nhất (V8 14.6, Temporal mặc định), Node 24 và 22 vẫn LTS, Node 20 và 25 đã EOL.

### 9.3 Go (12 mục)

1. **Goroutine khác OS thread?** Runtime lập lịch ở user space, stack khởi đầu 2 KB tự lớn, M:N lên thread; thread do kernel lập lịch, stack cố định lớn, tạo và chuyển đắt.
2. **G-M-P là gì?** G goroutine, M OS thread, P tài nguyên để chạy mã Go; số P = GOMAXPROCS; M vào syscall blocking thì P được handoff cho M khác.
3. **Work stealing, run queue?** Mỗi P có run queue 256 slot + `runnext`; có hàng toàn cục kiểm mỗi 61 tick; P rảnh cướp việc từ P khác (4 lượt).
4. **Preemption?** Từ Go 1.14 bất đồng bộ qua tín hiệu SIGURG; sysmon ép preempt goroutine chạy quá 10 ms; vòng lặp không gọi hàm không còn làm treo scheduler hay trễ GC.
5. **Netpoller?** Goroutine chờ socket được park, fd đăng ký epoll/kqueue/IOCP, M chạy việc khác; socket sẵn sàng thì goroutine quay lại run queue. Code tuần tự, bên dưới non-blocking.
6. **GOMAXPROCS trong container?** Từ Go 1.25 trên Linux tôn trọng CPU limit của cgroup và cập nhật định kỳ; không xét CPU request; trước 1.25 hay dùng `automaxprocs`.
7. **Channel vs mutex?** (xem [Kiến thức Go](02-kien-thuc-go.md)) Channel để chuyển quyền sở hữu dữ liệu và điều phối; mutex để bảo vệ state dùng chung; atomic cho cờ và bộ đếm đơn giản. Dự án: `atomic.Bool` cho cờ kết nối RabbitMQ, `atomic.Pointer` cho bảng route.
8. **`context.Context` dùng để làm gì?** Mang deadline, tín hiệu huỷ và giá trị theo request; là tham số đầu, không lưu trong struct, luôn `defer cancel()`; `WithoutCancel` (1.21) cho việc nền sống sau request, nên bọc thêm `WithTimeout` như dự án làm trong `search_log.go`.
9. **Data race và race detector?** Ghi đồng thời với đọc/ghi cùng vị trí không đồng bộ; `-race` chỉ bắt race xảy ra lúc chạy, tốn bộ nhớ 5–10 lần, thời gian 2–20 lần, cần cgo. Dự án chưa bật trong CI: việc cần làm.
10. **GC của Go?** Mark-sweep đồng thời, không di chuyển object, STW ngắn; `GOGC` mặc định 100; `GOMEMLIMIT` giới hạn mềm; Green Tea mặc định từ 1.26 giảm 10–40% overhead GC.
11. **Xử lý lỗi?** `error` là giá trị; wrap `%w`, kiểm `errors.Is/As` (1.26 có `errors.AsType`); `panic` cho lỗi lập trình, bắt bằng middleware recover ở server.
12. **`http.Server` cần cấu hình gì?** Một goroutine mỗi kết nối; Go không có timeout mặc định nên phải đặt `ReadHeaderTimeout` (chống Slowloris), `ReadTimeout`, `WriteTimeout`, `IdleTimeout`; `Shutdown(ctx)` để tắt êm; `http.Client` phải dùng chung và luôn đóng `resp.Body`.

Nguồn: [PHP manual: FPM configuration](https://www.php.net/manual/en/install.fpm.configuration.php) · [PHP manual: OPcache configuration](https://www.php.net/manual/en/opcache.configuration.php) · [PHP manual: Fibers](https://www.php.net/manual/en/language.fibers.php) · [FrankenPHP: Worker mode](https://frankenphp.dev/docs/worker/) · [PHP 8.4](https://www.php.net/releases/8.4/en.php) · [PHP 8.5](https://www.php.net/releases/8.5/index.php) · [PHP 8.6](https://www.php.net/releases/8.6/en.php) · [Node.js Releases](https://nodejs.org/en/about/previous-releases) · [Node.js: Event Loop](https://nodejs.org/en/learn/asynchronous-work/event-loop-timers-and-nexttick) · [Node.js: Don't Block the Event Loop](https://nodejs.org/en/learn/asynchronous-work/dont-block-the-event-loop) · [libuv: Thread pool](https://docs.libuv.org/en/v1.x/threadpool.html) · [V8 blog: Maglev](https://v8.dev/blog/maglev) · [NestJS: Request lifecycle](https://docs.nestjs.com/faq/request-lifecycle) · [Go FAQ](https://go.dev/doc/faq) · [runtime/proc.go](https://go.dev/src/runtime/proc.go) · [The Go Memory Model](https://go.dev/ref/mem) · [Data Race Detector](https://go.dev/doc/articles/race_detector) · [GC guide](https://go.dev/doc/gc-guide) · [context](https://pkg.go.dev/context) · [Go 1.25](https://go.dev/doc/go1.25) · [Go 1.26](https://go.dev/doc/go1.26)

---

**Đọc tiếp:** [Kiến thức Go](02-kien-thuc-go.md) để học sâu runtime · [Concurrency, mạng, TLS](04-concurrency-network-tls.md) · [Câu hỏi Junior](10-cau-hoi-junior.md) · [Câu hỏi Middle](11-cau-hoi-middle.md) · [Câu hỏi Senior](12-cau-hoi-senior.md)
