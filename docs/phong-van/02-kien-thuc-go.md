# Kiến thức Go từ nền tảng đến runtime

## Đọc file này để làm gì

File này là tài liệu Go "lõi" của bộ ôn phỏng vấn. Người đọc mục tiêu là người đã quen NestJS (TypeScript) và PHP, mới chuyển sang Go qua dự án migrate flash-sale. Mục đích:

1. Hiểu Go **từ cơ chế**, không chỉ cú pháp: vì sao slice có bẫy aliasing, vì sao interface chứa con trỏ nil lại khác nil, vì sao goroutine rẻ, scheduler GMP chạy thế nào, GC hoạt động ra sao.
2. Gắn mỗi khái niệm với **code thật trong repo** để khi phỏng vấn có ví dụ cụ thể, dẫn được file.
3. Biết rõ **dự án đã có gì và chưa có gì** (chưa có `-race` trong CI, chưa có pprof, chưa có gRPC/TLS server) để trả lời trung thực.

Cách đọc gợi ý: đọc tuần tự mục 1 đến 5 (ngôn ngữ), rồi 6 đến 11 (concurrency và runtime, phần phỏng vấn Middle/Senior hỏi nhiều nhất), cuối cùng 12 đến 15 (tooling, net/http, cấu trúc dự án, ánh xạ từ NestJS). Mỗi mục có "Câu hỏi nhanh tự kiểm", hãy tự trả lời trước khi mở đáp án.

Các file liên quan trong bộ: so sánh sâu Go với Node.js và PHP ở [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md); concurrency ở tầng mạng, TLS/mTLS ở [Concurrency, network, TLS](04-concurrency-network-tls.md); Docker, build image ở [Linux, Docker, Git](08-linux-docker-git.md); câu hỏi phỏng vấn theo cấp ở [Junior](10-cau-hoi-junior.md), [Middle](11-cau-hoi-middle.md), [Senior](12-cau-hoi-senior.md).

Ghi chú về kiểm chứng: mọi đoạn code là chương trình đầy đủ (bắt đầu bằng `package`) đã được `go vet` bằng toolchain go1.27.5 linux/amd64 với `go.mod` khai `go 1.25.0` (giống repo); chỉ ví dụ cố ý sai (method set, `errors.AsType`) báo lỗi như mô tả. Đoạn nào có output in kèm thì đó là output thật của lần chạy. Các đoạn ngắn không có `package` là trích đoạn minh hoạ.

## Mục lục

1. [Phiên bản Go và thay đổi đáng nhớ 1.21 → 1.27](#1-phiên-bản-go-và-thay-đổi-đáng-nhớ-121--127)
2. [Lõi ngôn ngữ](#2-lõi-ngôn-ngữ)
3. [Interface](#3-interface)
4. [Error handling, panic, defer](#4-error-handling-panic-defer)
5. [Generics](#5-generics)
6. [Goroutine và scheduler GMP](#6-goroutine-và-scheduler-gmp)
7. [Channel, select và các pattern](#7-channel-select-và-các-pattern)
8. [sync và sync/atomic](#8-sync-và-syncatomic)
9. [context](#9-context)
10. [Memory model và data race](#10-memory-model-và-data-race)
11. [Bộ nhớ: stack, heap, escape analysis, GC](#11-bộ-nhớ-stack-heap-escape-analysis-gc)
12. [Tooling: modules, vet, test, fuzz, pprof, build](#12-tooling-modules-vet-test-fuzz-pprof-build)
13. [net/http cho server](#13-nethttp-cho-server)
14. [Cấu trúc project Go idiomatic](#14-cấu-trúc-project-go-idiomatic)
15. [Bảng "Từ NestJS sang Go: ánh xạ khái niệm"](#15-bảng-từ-nestjs-sang-go-ánh-xạ-khái-niệm)

---

## 1. Phiên bản Go và thay đổi đáng nhớ 1.21 → 1.27

### 1.1 Bức tranh chung

Tính tới 19/12/2026, bản Go mới nhất là **go1.27.5** (phát hành 08/12/2026, cùng ngày với go1.26.12). Chính sách hỗ trợ của Go: mỗi bản major được hỗ trợ tới khi có **hai bản major mới hơn**. Vì vậy hiện chỉ 1.27 và 1.26 còn được vá; **Go 1.25 đã hết hỗ trợ**.

Repo flash-sale-golang khai `go 1.25.0` trong [go.mod](../../go.mod), và CI cũng cài đúng Go 1.25.0 (biến `GO_VERSION: '1.25.0'` ở [.github/workflows/ci.yml](../../.github/workflows/ci.yml) dòng 5). Khi phỏng vấn, nếu bị hỏi "dự án dùng Go mấy", hãy nói thật là 1.25 và biết rằng nó đã hết hỗ trợ, có kế hoạch nâng.

Ngày phát hành các bản major: 1.21 (08/08/2023), 1.22 (06/02/2024), 1.23 (13/08/2024), 1.24 (11/02/2025), 1.25 (12/08/2025), 1.26 (10/02/2026), 1.27 (19/08/2026). Nhịp đều: tháng 2 và tháng 8 mỗi năm.

### 1.2 Dòng `go` trong go.mod nghĩa là gì

Từ Go 1.21, dòng `go 1.25.0` là **mức tối thiểu bắt buộc**: toolchain cũ hơn sẽ từ chối build (hoặc tự tải toolchain mới nếu cho phép). Có thêm directive `toolchain` để chỉ định toolchain ưu tiên.

Quan trọng hơn: một số hành vi ngôn ngữ và runtime được gắn với dòng `go` qua cơ chế **GODEBUG theo phiên bản**. Ví dụ ngữ nghĩa biến vòng lặp mới (1.22) chỉ có hiệu lực khi module khai `go 1.22` trở lên. Nhờ vậy nâng toolchain lên không làm đổi đột ngột hành vi của code cũ với các thay đổi có GODEBUG che.

Nhưng **không phải mọi thay đổi đều được che**. Ví dụ thật tự đo trên repo: chạy `go test -short ./internal/platform/httpx/` bằng toolchain 1.27.5 thì 3 test trong `jsonnode_test.go` fail, vì `json.Marshal` ghi byte UTF-8 hỏng thành ký tự U+FFFD thay vì chuỗi escape `\ufffd` như test chụp từ hành vi cũ. CI chạy 1.25.0 thì xanh. Nguyên nhân khả dĩ: từ 1.27, `encoding/json` chạy trên nền v2 (release notes ghi v2 từ chối UTF-8 lỗi theo mặc định). Nguyên nhân chính xác chưa kiểm sâu. Bài học: trước khi nâng toolchain, chạy toàn bộ test, đặc biệt các test "chụp byte" như golden test của dự án.

### 1.3 Thay đổi theo từng bản (những điểm hay bị hỏi)

| Bản | Thay đổi đáng nhớ | Ảnh hưởng thực tế |
|---|---|---|
| 1.21 | builtin `min`, `max`, `clear`; package `log/slog`, `slices`, `maps`, `cmp`; `context.WithoutCancel`, `AfterFunc`, `WithDeadlineCause`, `WithTimeoutCause`; `sync.OnceFunc/OnceValue/OnceValues`; `panic(nil)` thành `*runtime.PanicNilError`; dòng `go` là bắt buộc, directive `toolchain`; PGO GA (cải thiện 2–7%) | Dự án dùng `slog` cho log JSON và `context.WithoutCancel` cho việc nền |
| 1.22 | **Mỗi vòng lặp tạo biến mới** (loopvar); `for i := range 10`; ServeMux có method và wildcard (`"POST /items/{id}"`, `r.PathValue`); `math/rand/v2` | Hết bug kinh điển closure bắt biến vòng lặp; proxy dùng `math/rand/v2` |
| 1.23 | **range-over-func** và package `iter`; `slices.All/Values/Collect/Sorted`, `maps.Keys/Values`; timer/ticker không còn rò khi chưa `Stop`, channel của timer thành unbuffered; package `unique` | `jsbody.Value.CacCap()` trả `iter.Seq2` |
| 1.24 | **Map dùng Swiss Tables**; generic type alias; `runtime.AddCleanup` thay `SetFinalizer`; package `weak`; `os.Root` chặn path traversal; `testing.B.Loop`; directive `tool` trong go.mod; tag JSON `omitzero` | Benchmark của dự án dùng `b.Loop()` |
| 1.25 | **GOMAXPROCS nhận biết giới hạn CPU của cgroup** và tự cập nhật; `sync.WaitGroup.Go`; `testing/synctest` GA; Green Tea GC dạng experiment; `runtime/trace.FlightRecorder`; vet thêm `waitgroup`, `hostport`; `net/http.CrossOriginProtection` | Test của dự án dùng `wg.Go`; chạy trên K8s có CPU limit thì không cần `automaxprocs` nữa |
| 1.26 | **Green Tea GC bật mặc định** (giảm 10–40% overhead GC); `new(expr)`; `errors.AsType`; goroutine leak profile dạng experiment; `ReverseProxy.Director` deprecated (dùng `Rewrite`); `crypto/tls` bật mặc định trao đổi khoá hậu lượng tử lai `SecP256r1MLKEM768`; cgo nhanh hơn khoảng 30%; metric `/sched/goroutines` | Proxy của dự án đã dùng `Rewrite` |
| 1.27 | **Generic methods**; **goroutine leak profile GA** (`/debug/pprof/goroutineleak`); cấp phát object < 80B rẻ hơn tới 30%; xoá `asynctimerchan`; `encoding/json` chạy trên v2; `crypto/mldsa`; `Response.Body` tự xả phần chưa đọc khi `Close`; `Server.MaxHeaderValueCount`; vet `printf` bắt `%w` với `*E` | Cần chạy lại test khi nâng (ví dụ httpx ở trên) |

Một chi tiết nhỏ nhưng chứng tỏ đọc kỹ: trong mã nguồn toolchain 1.27.5, `internal/buildcfg/exp.go` vẫn đặt `GreenTeaGC: true` làm mặc định và vẫn còn file cho cờ tắt, nghĩa là `GOEXPERIMENT=nogreenteagc` vẫn tồn tại ở 1.27.5, khác với dự kiến "bỏ ở 1.27" từng ghi trong notes 1.26.

### 1.4 Ví dụ: loopvar trước và sau 1.22

```go
package main

import (
	"fmt"
	"sync"
)

func main() {
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fmt.Println(i) // go.mod >= 1.22: in 0, 1, 2 (thứ tự bất kỳ)
		}() //               go.mod < 1.22: rất có thể in 3, 3, 3
	}
	wg.Wait()
}
```

Trước 1.22, cả vòng lặp dùng **một** biến `i`, các goroutine cùng bắt biến đó và thường thấy giá trị cuối. Cách sửa cũ là `i := i` trong thân vòng. Từ 1.22 (khi go.mod khai `go 1.22`+), mỗi vòng có biến `i` riêng. Vì repo khai `go 1.25.0`, code dự án không cần mẹo `i := i` nữa. Ở [shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 64–73, hàm vẫn truyền `h` làm tham số cho goroutine (`go func(h hook) {...}(h)`), cách này đúng ở mọi phiên bản.

### 1.5 Ví dụ: range-over-func (1.23)

Iterator trong Go là một hàm nhận callback `yield`. Khi `yield` trả `false` (vòng `for` bị `break`), iterator phải dừng.

```go
package main

import (
	"fmt"
	"iter"
)

// Pairs trả iterator duyệt cặp (key, value) theo thứ tự chèn.
func Pairs(keys []string, vals []int) iter.Seq2[string, int] {
	return func(yield func(string, int) bool) {
		for i, k := range keys {
			if !yield(k, vals[i]) {
				return // người gọi đã break
			}
		}
	}
}

func main() {
	for k, v := range Pairs([]string{"a", "b", "c"}, []int{1, 2, 3}) {
		if k == "c" {
			break
		}
		fmt.Println(k, v)
	}
}
```

**Trong dự án:** [internal/platform/jsbody/cap.go](../../internal/platform/jsbody/cap.go) dòng 10, `func (v Value) CacCap() iter.Seq2[string, Value]` duyệt các cặp key/giá trị của object JSON theo thứ tự `Object.keys`, O(n) thay vì O(n²). Đúng mẫu trên: kiểm `if !yield(...) { return }`.

**Đối chiếu với TypeScript/PHP:** tương tự generator `function*` + `for...of` của JS, hay `yield` trong PHP, nhưng Go không có generator dạng coroutine: iterator chỉ là closure được gọi lồng, nên không tốn goroutine.

### Câu hỏi nhanh tự kiểm

1. Repo khai `go 1.25.0`, build bằng toolchain 1.27.5 thì GC nào chạy?
2. Nâng toolchain có làm đổi hành vi code không?
3. Bản nào sửa bug closure bắt biến vòng lặp, và điều kiện là gì?
4. Vì sao từ Go 1.25 không còn cần `go.uber.org/automaxprocs` trong container?

<details>
<summary>Đáp án</summary>

1. Green Tea, vì GOEXPERIMENT tính theo toolchain chứ không theo dòng `go`; Green Tea mặc định từ 1.26.
2. Các thay đổi có GODEBUG che (loopvar, asynctimerchan, panicnil...) chỉ đổi khi nâng dòng `go`. Nhưng có thay đổi không che (ví dụ thật: output `json.Marshal` với UTF-8 hỏng trên 1.27.5 làm test httpx fail). Luôn chạy full test khi nâng.
3. Go 1.22, và chỉ khi go.mod khai `go 1.22` trở lên.
4. Từ 1.25, runtime tự đặt GOMAXPROCS theo giới hạn CPU bandwidth của cgroup và cập nhật định kỳ.
</details>

Nguồn: https://go.dev/doc/devel/release, https://go.dev/doc/go1.21, https://go.dev/doc/go1.22, https://go.dev/doc/go1.23, https://go.dev/doc/go1.24, https://go.dev/doc/go1.25, https://go.dev/doc/go1.26, https://go.dev/doc/go1.27, https://go.dev/blog/loopvar-preview, https://go.dev/src/internal/buildcfg/exp.go

---

## 2. Lõi ngôn ngữ

### 2.1 Kiểu tĩnh và zero value

Go là ngôn ngữ kiểu tĩnh, biên dịch ra mã máy. Mọi biến **luôn có giá trị** ngay khi khai báo: nếu không khởi tạo, nó nhận **zero value** của kiểu: `false` cho bool, `0` cho số, `""` cho string, `nil` cho con trỏ, hàm, interface, slice, channel, map. Struct có zero value là struct với mọi field ở zero value.

```go
package main

import "fmt"

type Config struct {
	Port    int
	Host    string
	Debug   bool
	Tags    []string
	Limits  map[string]int
}

func main() {
	var c Config
	fmt.Printf("%+v\n", c)       // {Port:0 Host: Debug:false Tags:[] Limits:map[]}
	fmt.Println(c.Tags == nil)   // true
	fmt.Println(len(c.Tags))     // 0, đọc slice nil an toàn
	c.Tags = append(c.Tags, "a") // append vào slice nil an toàn
	// c.Limits["x"] = 1         // PANIC: assignment to entry in nil map
	c.Limits = make(map[string]int)
	c.Limits["x"] = 1
}
```

Hệ quả thiết kế: Go khuyến khích "make the zero value useful". Ví dụ `sync.Mutex` và `bytes.Buffer` dùng được ngay ở zero value, không cần constructor. Bộ đếm `boDemViec` của dự án cũng ghi rõ "Giá trị 0 dùng được ngay" ([search_log.go](../../internal/search/search_log.go) dòng 119).

**Đối chiếu với TypeScript/PHP:** TS có `undefined` và `null`, PHP có `null` và biến chưa gán. Go không có `undefined`; value type (int, string, struct) không bao giờ là `nil`. Điều này sinh ra một vấn đề rất thực tế mà spec dự án ghi lại: GORM bị loại vì "zero-value skipping", nghĩa là ORM không phân biệt "field bằng 0" với "không đặt field", nên câu `WHERE deleted = 0` hay `status = 1` dễ bị bỏ qua. Muốn phân biệt "vắng" với "bằng 0" trong Go, phải dùng con trỏ (`*int`), kiểu nullable (`sql.NullInt64`, `pgtype`), hoặc struct tự viết như `Truong[T]` của dự án (xem mục 5).

### 2.2 Struct, embedding, method

Go không có class và không có kế thừa. Có **struct** (gom field) và **method** (hàm gắn receiver). Tái sử dụng bằng **composition** và **embedding**.

```go
package main

import "fmt"

type Logger struct{ prefix string }

func (l Logger) Log(msg string) { fmt.Println(l.prefix + msg) }

type Service struct {
	Logger        // embedding: field không tên, method của Logger được "promote"
	name   string
}

func main() {
	s := Service{Logger: Logger{prefix: "[svc] "}, name: "order"}
	s.Log("start")        // gọi như method của Service
	s.Logger.Log("again") // gọi tường minh
}
```

Embedding **không phải kế thừa**: không có đa hình qua kiểu cha, không có `super`. `Service` không phải là `Logger`; nó chỉ chứa một `Logger` và trình biên dịch cho phép gọi tắt. Nếu `Service` tự định nghĩa `Log`, method đó che method được promote.

### 2.3 Value receiver và pointer receiver, method set

```go
type Counter struct{ n int }

func (c Counter) Value() int { return c.n } // value receiver: nhận BẢN SAO
func (c *Counter) Inc()      { c.n++ }      // pointer receiver: sửa được bản gốc
```

Quy tắc **method set** (đặc tả ngôn ngữ):

- Method set của kiểu `T` chỉ gồm method có receiver `T`.
- Method set của `*T` gồm method có receiver `*T` **và** `T`.

Khi gọi trực tiếp `c.Inc()` trên biến addressable, Go tự lấy địa chỉ, nên ít ai để ý. Nhưng khi gán vào interface thì quy tắc method set có hiệu lực. Ví dụ đã chạy thử:

```go
package main

type Speaker interface{ Speak() string }

type Dog struct{ name string }

func (d *Dog) Speak() string { return d.name }

func main() {
	var s Speaker = Dog{name: "x"} // lỗi biên dịch
	_ = s
}
```

Output thật của `go build`:

```
./main.go:10:18: cannot use Dog{…} (value of struct type Dog) as Speaker value in variable declaration: Dog does not implement Speaker (method Speak has pointer receiver)
```

Sửa: `var s Speaker = &Dog{name: "x"}`.

Khi nào dùng pointer receiver:

1. Method cần sửa state của receiver.
2. Struct lớn, copy tốn kém.
3. Struct chứa `sync.Mutex` hoặc thứ không được copy. Copy mutex là bug, `go vet` (analyzer `copylocks`) bắt được. Output thật:

```go
type Counter struct {
	mu sync.Mutex
	n  int
}

func (c Counter) Get() int { c.mu.Lock(); defer c.mu.Unlock(); return c.n }
```

```
main.go:13:9: Get passes lock by value: ms.Counter contains sync.Mutex
```

4. Nhất quán: nếu một method của kiểu dùng pointer receiver thì các method khác cũng nên dùng pointer receiver.

**Trong dự án:** `boDemViec` có các method `them`, `xong`, `cho` đều dùng `*boDemViec` vì chứa `sync.Mutex` ([search_log.go](../../internal/search/search_log.go) dòng 120–168). `mq.Conn` cũng vậy ([mq.go](../../internal/platform/mq/mq.go) dòng 38–49).

**Đối chiếu với TypeScript/PHP:** trong TS và PHP, object luôn được truyền theo tham chiếu (handle), method luôn sửa được `this`. Go mặc định **truyền theo giá trị** (copy), kể cả struct. Đây là thói quen cần đổi nhiều nhất.

### 2.4 Slice: cấu trúc bên trong

Slice là một struct 3 word: con trỏ tới **mảng nền** (backing array), `len` (số phần tử đang dùng), `cap` (sức chứa từ con trỏ tới hết mảng nền).

```
s := make([]int, 3, 5)

 slice header           mảng nền
+-------+             +---+---+---+---+---+
| ptr --|-----------> | 0 | 0 | 0 | . | . |
| len 3 |             +---+---+---+---+---+
| cap 5 |               [0] [1] [2] [3] [4]
+-------+
```

`append` hoạt động thế nào (đặc tả): nếu `cap` còn đủ, append **ghi vào mảng nền hiện tại** và trả slice header mới cùng con trỏ; nếu không đủ, cấp phát mảng mới lớn hơn, copy sang, rồi ghi.

Công thức tăng `cap` (hàm `nextslicecap` trong `runtime/slice.go`, bản 1.27.5): nếu len mới lớn hơn 2 lần cap cũ thì lấy luôn len mới; nếu cap cũ < 256 thì **nhân đôi**; ngược lại lặp `newcap += (newcap + 3*256) >> 2`, chuyển mượt từ 2x về khoảng **1.25x** với slice lớn. Sau đó làm tròn lên theo **size class** của allocator, nên con số thực tế không đúng y công thức.

Đo thật trên go1.27.5/amd64, append từng phần tử `int` vào slice nil, in `cap` mỗi lần đổi:

```
4 8 16 32 64 128 256 512 848 1280 1792 2560
```

Thấy rõ: nhân đôi tới 512, sau đó tăng chậm dần (848 ≈ 1.66x, 1280 ≈ 1.5x...), do công thức chuyển tiếp và làm tròn size class.

### 2.5 Bẫy aliasing của slice

Đây là câu Junior hay hỏi nhất. Code đã chạy thử:

```go
package main

import "fmt"

func main() {
	a := make([]int, 3, 10)
	b := append(a, 1) // cap đủ ⇒ b dùng CHUNG mảng nền với a
	c := append(a, 2) // ghi đè đúng ô b[3]
	fmt.Println("b:", b, "c:", c, "b[3]==", b[3])
}
```

Output thật:

```
b: [0 0 0 2] c: [0 0 0 2] b[3]== 2
```

`b` và `c` đều có con trỏ trỏ cùng mảng nền của `a`, `len` 4. Lần append thứ hai ghi số 2 vào đúng ô mà lần thứ nhất ghi số 1.

Cách tránh:

```go
b := append(a[:3:3], 1) // full slice expression: cap = 3 ⇒ append buộc cấp phát mới
c := slices.Clone(a)    // copy hẳn (Go 1.21+)
```

Bẫy liên quan:

- **Truyền slice vào hàm rồi append:** hàm sửa được phần tử của caller (vì dùng chung mảng nền), nhưng `len` mới không về caller (header là bản sao). Vì vậy idiom là `s = append(s, x)` và hàm trả slice mới.
- **Giữ sub-slice nhỏ của mảng lớn:** `small := big[:10]` giữ cả `big` sống, GC không thu được. Nếu cần giữ lâu, copy ra: `small := slices.Clone(big[:10])`.
- Từ Go 1.22, `slices.Delete`, `slices.Compact`... zero phần đuôi bị cắt để không giữ con trỏ thừa.

**Trong dự án:** proxy dùng `slices.Clone(v)` khi chép header từ request vào sang request ra, với comment "Rewrite không được sửa pr.In, nên Out không dùng chung mảng" ([internal/proxy/proxy.go](../../internal/proxy/proxy.go) quanh dòng 272–297). Đây đúng là phòng bẫy aliasing: `http.Header` là `map[string][]string`, gán thẳng slice thì hai request dùng chung mảng nền.

**Đối chiếu với TypeScript/PHP:** mảng JS là object tham chiếu, `push` không bao giờ "tách" mảng. Mảng PHP là copy-on-write theo giá trị: gán `$b = $a` rồi sửa `$b` không ảnh hưởng `$a`. Slice Go nằm giữa: header là giá trị, mảng nền là chung. Phải nghĩ bằng mô hình header + mảng nền.

### 2.6 Map

Map trong Go là hash table, kiểu `map[K]V`, `K` phải là kiểu `comparable` (so sánh được bằng `==`).

```go
m := map[string]int{"a": 1}
v, ok := m["b"] // comma-ok: v = 0, ok = false
delete(m, "a")
for k, v := range m { _ = k; _ = v }
clear(m) // Go 1.21
```

Ba điều phải nhớ:

1. **Thứ tự duyệt không xác định** và có thể khác giữa các lần duyệt (đặc tả ghi rõ "not specified and is not guaranteed to be the same"). Muốn ổn định thì lấy key ra, sort: `for _, k := range slices.Sorted(maps.Keys(m)) {...}`.
2. **Không an toàn đồng thời.** Một goroutine ghi trong khi goroutine khác đọc/ghi là data race. Runtime thường phát hiện và dừng chương trình với lỗi `concurrent map read and map write` (lỗi fatal, không recover được). Bảo vệ bằng `sync.Mutex`/`RWMutex`, hoặc `sync.Map` cho hai kịch bản đặc thù (mục 8).
3. **Map nil**: đọc được (trả zero value), `len` = 0, duyệt 0 vòng, nhưng **ghi thì panic**.

Từ Go 1.24, map được cài đặt bằng **Swiss Tables**: bảng chia thành nhóm slot, mỗi nhóm có một word metadata lưu vài bit hash của từng slot, cho phép so khớp nhiều slot một lúc. Release notes 1.24 ghi CPU overhead chung giảm trung bình 2–3% (gộp cả cấp phát object nhỏ và mutex runtime mới). Trong toolchain 1.27.5 không còn cờ experiment cho swissmap, nên có thể coi Swiss map đã là cài đặt cố định (suy luận từ mã nguồn).

**Trong dự án:** `storage.S3` nhớ region theo bucket trong `regions map[string]string`, và đặt ngay trên nó `mu sync.Mutex` ([internal/platform/storage/s3.go](../../internal/platform/storage/s3.go) dòng 76–77); mọi lần đọc/ghi `s.regions` đều nằm trong `s.mu.Lock()`. Đây là mẫu chuẩn: map dùng chung giữa các goroutine handler thì phải đi kèm khoá. (Thông báo fatal `concurrent map read and map write` / `concurrent map writes` nằm trong `internal/runtime/maps/map.go` của toolchain 1.27.5.)

**Đối chiếu với TypeScript/PHP:** JS `Map` và object giữ thứ tự chèn; mảng kết hợp PHP cũng giữ thứ tự chèn. Go cố ý **ngẫu nhiên hoá** để không ai phụ thuộc vào thứ tự. Lỗi port hay gặp khi migrate từ Nest: code JS dựa vào thứ tự `Object.keys`. Dự án phải tự giữ thứ tự (ví dụ `jsbody` lưu `keys` và `vals` song song để giữ thứ tự `Object.keys`).

### 2.7 string, byte, rune, UTF-8

- `string` là **chuỗi byte bất biến**, thường chứa UTF-8 (nhưng không bắt buộc hợp lệ).
- `len(s)` là **số byte**, không phải số ký tự.
- `s[i]` trả **byte** thứ i.
- `range s` duyệt theo **rune** (code point Unicode), trả chỉ số byte bắt đầu của rune.
- `[]byte(s)` và `string(b)` thường **copy** dữ liệu (string bất biến, slice thì sửa được).

Code đã chạy thử:

```go
package main

import (
	"fmt"
	"unicode/utf8"
)

func main() {
	str := "Việt"
	fmt.Println(len(str), utf8.RuneCountInString(str)) // 6 4
	for i, r := range str {
		fmt.Print(i, ":", string(r), " ") // 0:V 1:i 2:ệ 5:t
	}
	fmt.Println()
	fmt.Println(str[1], []byte(str)[1:3]) // 105 [105 225]
}
```

Chữ "ệ" chiếm 3 byte (chỉ số 2, 3, 4), nên rune kế tiếp bắt đầu ở byte 5.

Ghép chuỗi trong vòng lặp bằng `+=` tạo chuỗi mới mỗi lần (O(n²)). Dùng `strings.Builder`:

```go
var sb strings.Builder
sb.Grow(64) // cấp trước nếu biết kích thước
for _, w := range words {
	sb.WriteString(w)
	sb.WriteByte(' ')
}
out := sb.String()
```

**Đối chiếu với TypeScript/PHP:** chuỗi JS là UTF-16, `"ệ".length` là 1 nhưng emoji là 2. PHP `strlen` đếm byte (giống Go), `mb_strlen` đếm ký tự. Dự án gặp đúng chỗ này: validation `MaxLength(100)` của class-validator đếm đơn vị UTF-16, Go phải mô phỏng lại (comment ở [search_log.go](../../internal/search/search_log.go) dòng 67–69 nói "dài tối đa 100 code point, tức 200 đơn vị UTF-16"); package `jsbody` còn có khái niệm WTF-8 để giữ surrogate cụt như JS.

### 2.8 const và iota

```go
type Status int

const (
	StatusPending Status = iota // 0
	StatusPaid                  // 1
	StatusCancelled             // 2
)

const (
	_  = iota
	KB = 1 << (10 * iota) // 1 << 10
	MB                    // 1 << 20
	GB                    // 1 << 30
)

func (s Status) String() string {
	switch s {
	case StatusPending:
		return "PENDING"
	case StatusPaid:
		return "PAID"
	case StatusCancelled:
		return "CANCELLED"
	}
	return fmt.Sprintf("Status(%d)", int(s))
}
```

`iota` bắt đầu từ 0 trong mỗi khối `const` và tăng mỗi dòng. Hằng số không kiểu (untyped constant) có độ chính xác cao lúc biên dịch, chỉ ép kiểu khi dùng. Go không có `enum` thật: một kiểu `Status int` vẫn nhận được giá trị `Status(99)`. Nếu enum đến từ DB (PostgreSQL enum), dự án dùng string và nạp danh sách enum lúc kết nối (`AfterConnect` trong [pool.go](../../internal/platform/pg/pool.go)).

### 2.9 Package, visibility, init order

- Mỗi thư mục là một **package**. Tên viết hoa chữ đầu (`New`, `Mount`) là **exported** (công khai ra ngoài package); viết thường (`newService`, `boDemViec`) là **unexported**. Không có `public/private/protected` như TS.
- Thư mục tên `internal/` có luật của **compiler**: chỉ code nằm trong cây cha của `internal` mới import được. Dự án dựa vào đó để chặn import chéo (mục 14).
- **Không được import vòng** (A import B, B import A): lỗi biên dịch. Đây là lý do interface nhỏ được khai ở phía dùng.

Thứ tự khởi tạo (đặc tả, được làm chặt hơn từ 1.21):

1. Package được import khởi tạo trước package import nó.
2. Trong một package, biến cấp package khởi tạo theo thứ tự phụ thuộc (biến nào dùng biến khác thì biến kia trước), rồi theo thứ tự khai báo.
3. Sau đó các hàm `init()` chạy theo thứ tự xuất hiện (một file có thể có nhiều `init`).
4. Cuối cùng `main()`.

```go
package main

import "fmt"

var a = b + 1 // khởi tạo sau b vì phụ thuộc b
var b = f()

func f() int { fmt.Println("init b"); return 1 }

func init() { fmt.Println("init(), a =", a) }

func main() { fmt.Println("main") }
// Output:
// init b
// init(), a = 2
// main
```

Lời khuyên thực tế: hạn chế `init()` có side effect (kết nối DB, đọc env), vì khó test và khó kiểm soát lỗi. Dự án làm ngược lại: mọi khởi tạo hạ tầng nằm trong `run()` của [cmd/api/main.go](../../cmd/api/main.go), trả `error` rõ ràng, có `bootTimeout` 30s (dòng 40, 52). Một ví dụ side effect qua `init` có thật trong stdlib: `import _ "net/http/pprof"` đăng ký handler lên `http.DefaultServeMux` trong `init()` (mục 12).

### Câu hỏi nhanh tự kiểm

1. `append` có sửa mảng gốc không?
2. Vì sao `var s Speaker = Dog{}` lỗi khi `Speak` có pointer receiver?
3. `len("ệ")` bằng bao nhiêu? `range` trên string trả gì?
4. Ghi vào map nil thì sao? Đọc thì sao?
5. Struct chứa `sync.Mutex` có nên dùng value receiver không?

<details>
<summary>Đáp án</summary>

1. Có, khi `cap` còn đủ: append ghi vào mảng nền chung. Khi hết cap thì cấp phát mảng mới, slice cũ không bị ảnh hưởng.
2. Method set của `Dog` (giá trị) không chứa method có receiver `*Dog`. Dùng `&Dog{}`.
3. 3 byte. `range` trả (chỉ số byte, rune).
4. Ghi panic `assignment to entry in nil map`; đọc trả zero value, không panic.
5. Không. Value receiver copy cả mutex, khoá trên bản sao vô nghĩa. `go vet copylocks` báo lỗi.
</details>

Nguồn: https://go.dev/ref/spec#The_zero_value, https://go.dev/ref/spec#Method_sets, https://go.dev/ref/spec#Appending_and_copying_slices, https://go.dev/src/runtime/slice.go, https://go.dev/ref/spec#For_range, https://go.dev/doc/go1.24, https://go.dev/doc/go1.22, https://go.dev/blog/strings, https://go.dev/doc/articles/race_detector

---

## 3. Interface

### 3.1 Thoả mãn ngầm (implicit satisfaction)

Interface trong Go là một tập method. Một kiểu **tự động** thoả interface nếu có đủ method, không cần từ khoá `implements`.

```go
type Notifier interface {
	Notify(ctx context.Context, userID string, msg string) error
}

type EmailNotifier struct{ /* ... */ }

func (e *EmailNotifier) Notify(ctx context.Context, userID, msg string) error {
	// gửi mail
	return nil
}

// *EmailNotifier thoả Notifier mà không cần khai báo gì.
var _ Notifier = (*EmailNotifier)(nil) // mẹo kiểm lúc biên dịch
```

Dòng `var _ Notifier = (*EmailNotifier)(nil)` là idiom để buộc compiler kiểm: nếu `*EmailNotifier` thiếu method, build lỗi ngay tại đây.

Hệ quả lớn: **thư viện không cần biết interface của bạn**. Bạn có thể khai một interface nhỏ ở phía dùng, và kiểu của thư viện thoả nó "tự nhiên". Ví dụ thật ở mục 3.6.

**Đối chiếu với TypeScript/PHP:** gần với structural typing của TS (`interface` của TS cũng không cần `implements`), nhưng TS so theo **shape** gồm cả field, còn Go chỉ xét **method set** và kiểm lúc biên dịch Go (TS biến mất khi chạy). PHP là nominal: lớp phải `implements` tường minh. NestJS DI dựa vào token/class, còn Go dựa vào interface ngầm và constructor.

### 3.2 Bố cục runtime: iface và eface

Một giá trị interface ở runtime là **hai word**:

- Interface có method (ví dụ `error`, `io.Reader`): `iface{ tab *itab; data unsafe.Pointer }`. `itab` chứa kiểu động và bảng con trỏ method (giống vtable).
- Interface rỗng (`any` = `interface{}`): `eface{ _type *_type; data unsafe.Pointer }`.

(theo `runtime/runtime2.go`, bản 1.27.5)

```
var r io.Reader = f   // f là *os.File

 iface
+-------------+       itab
| tab   ------|----> +---------------------+
| data  ---+  |      | inter: io.Reader    |
+----------|--+      | _type: *os.File     |
           |         | fun[0]: (*File).Read|
           v         +---------------------+
       *os.File value
```

Gọi method qua interface = tra `tab.fun[i]` rồi gọi gián tiếp. Gán một giá trị không phải con trỏ vào interface có thể khiến giá trị đó **escape lên heap** (boxing), một nguồn cấp phát ẩn (mục 11).

### 3.3 Bẫy: interface khác nil dù chứa con trỏ nil

Interface chỉ bằng `nil` khi **cả hai word** đều nil: không có kiểu động và không có giá trị. Nếu bạn gán một con trỏ nil có kiểu vào interface, word kiểu đã khác nil.

Code đã chạy thử:

```go
package main

import "fmt"

type MyErr struct{ Code int }

func (e *MyErr) Error() string { return fmt.Sprintf("code %d", e.Code) }

func find(ok bool) error {
	var p *MyErr // nil
	if !ok {
		p = &MyErr{Code: 404}
	}
	return p // SAI: trả interface (type=*MyErr, data=nil)
}

func main() {
	err := find(true)
	fmt.Println("err == nil?", err == nil, "err:", err)
}
```

Output thật:

```
err == nil? false err: <nil>
```

`err != nil` nên caller tưởng có lỗi, trong khi in ra lại thấy `<nil>` (fmt bắt được panic khi gọi `Error()` trên receiver nil và in `<nil>`). Đây là bug rất khó dò trong production.

Cách sửa: **trả `nil` tường minh**, không trả biến con trỏ có kiểu cụ thể qua kiểu `error`.

```go
func find(ok bool) error {
	if !ok {
		return &MyErr{Code: 404}
	}
	return nil
}
```

Quy tắc nhớ: hàm trả `error` thì khai kiểu trả là `error`, và nhánh thành công `return nil` trực tiếp.

### 3.4 Type assertion và type switch

```go
var v any = 42

n, ok := v.(int) // comma-ok: an toàn, ok=false nếu sai kiểu
s := v.(string)  // không comma-ok: PANIC nếu sai kiểu
_ = s

switch x := v.(type) {
case int:
	fmt.Println("int", x+1)
case string:
	fmt.Println("string", len(x))
case nil:
	fmt.Println("nil interface")
default:
	fmt.Printf("kiểu khác %T\n", x)
}

// Kiểm một giá trị có thêm khả năng nào không (interface upgrade):
type UserMessager interface{ UserMessage() string }
if um, ok := err.(UserMessager); ok {
	msg = um.UserMessage()
}
```

Với error có bọc (wrap), không dùng type assertion trực tiếp mà dùng `errors.As`/`errors.AsType` để đi qua chuỗi wrap (mục 4).

**Trong dự án:** `httpx.UserMessager` ([internal/platform/httpx/errmap.go](../../internal/platform/httpx/errmap.go) dòng 36) là interface một method; `StatusFor` kiểm xem lỗi có mang thông báo cho người dùng không để thay câu chung chung bằng đúng chuỗi class-validator mà frontend hiển thị.

### 3.5 Interface nhỏ, "accept interfaces, return structs"

Hai nguyên tắc idiomatic:

1. **Interface nhỏ.** stdlib có `io.Reader` (1 method), `io.Writer` (1 method), `error` (1 method), `fmt.Stringer` (1 method). Interface càng nhỏ càng nhiều kiểu thoả, càng dễ mock.
2. **Nhận interface, trả struct.** Hàm nhận tham số là interface (chỉ gồm method nó cần) để linh hoạt; constructor trả kiểu cụ thể để caller dùng đầy đủ.
3. **Khai interface ở phía dùng (consumer), không ở phía cài đặt (producer).** Khác hẳn thói quen Java/Nest khai `IUserService` cạnh `UserService`.

**Trong dự án** (đúng mẫu này, có comment giải thích):

- [internal/catalog/category/service.go](../../internal/catalog/category/service.go) dòng 14–21: `type store interface { ListCategoriesForTree(...); ListBreadcrumbClosures(...); ... }` với comment "store là phần của catalogdb.Queries mà service dùng — interface nhỏ không export (ADR-004 §5), để unit test thay bằng store giả không cần Postgres".
- [internal/catalog/category/handler.go](../../internal/catalog/category/handler.go) dòng 30–39: `type categoryService interface {...}` là phần service mà handler cần.
- `catalogdb.DBTX` ([internal/catalog/internal/catalogdb/db.go](../../internal/catalog/internal/catalogdb/db.go) dòng 14–18), do sqlc sinh, gồm `Exec`, `Query`, `QueryRow`. Cả `*pgxpool.Pool` và `pgx.Tx` đều thoả, nên cùng bộ query chạy được trong hoặc ngoài transaction.

### 3.6 Interface để test: ví dụ `amqpConn` trong mq.go

[internal/platform/mq/mq.go](../../internal/platform/mq/mq.go) dòng 25–32:

```go
// amqpConn là tập con hành vi của *amqp.Connection mà package này cần.
// Tách ra thành interface để test tiêm được một connection giả (không cần
// broker thật) cho goroutine supervise() — *amqp.Connection thoả interface
// này một cách tự nhiên, không cần thay đổi gì ở phía thư viện.
type amqpConn interface {
	NotifyClose(receiver chan *amqp.Error) chan *amqp.Error
	Close() error
}
```

`Conn` giữ `dialFunc func(url string) (amqpConn, error)` (dòng 40). Code thật dùng `dialAMQP` gọi `amqp.Dial`; test thay bằng dialer trả `fakeAmqpConn` ([mq_test.go](../../internal/platform/mq/mq_test.go) dòng 13) có hàm `simulateDrop()` đóng các channel `NotifyClose` để giả lập broker đứt. Nhờ vậy test được toàn bộ vòng đời reconnect của goroutine `supervise()` mà không cần RabbitMQ.

Điểm đáng nói khi phỏng vấn: thư viện `amqp091-go` không hề biết `amqpConn` tồn tại; interface ngầm cho phép "cắt" một seam test ngay tại chỗ dùng. Trong NestJS, việc tương đương phải qua DI token và `useValue` mock.

### Câu hỏi nhanh tự kiểm

1. Khi nào một giá trị interface bằng `nil`?
2. `v.(T)` khác `v, ok := v.(T)` thế nào?
3. Vì sao khai interface ở phía dùng?
4. `var _ I = (*T)(nil)` để làm gì?

<details>
<summary>Đáp án</summary>

1. Khi cả kiểu động và giá trị đều nil. Gán con trỏ nil có kiểu vào interface thì interface khác nil.
2. Dạng một giá trị panic nếu sai kiểu; dạng comma-ok trả `ok=false`.
3. Để chỉ gồm method thực sự cần, tránh import vòng, dễ mock; producer không cần biết consumer.
4. Buộc compiler kiểm `*T` thoả `I` ngay tại chỗ, không tốn gì lúc chạy.
</details>

Nguồn: https://go.dev/src/runtime/runtime2.go, https://go.dev/doc/faq#nil_error, https://go.dev/ref/spec#Method_sets, https://go.dev/doc/effective_go

---

## 4. Error handling, panic, defer

### 4.1 Error là giá trị

Trong Go, lỗi là **một giá trị** kiểu `error`, một interface một method:

```go
type error interface {
	Error() string
}
```

Hàm có thể thất bại trả lỗi ở vị trí cuối, caller kiểm ngay:

```go
f, err := os.Open(path)
if err != nil {
	return fmt.Errorf("mở cấu hình %s: %w", path, err)
}
defer f.Close()
```

Không có `throw`, không có `try/catch`. Luồng lỗi hiện rõ trên từng dòng. Nghe dài dòng, nhưng lợi ích: đọc code biết chính xác chỗ nào có thể lỗi, và mỗi lớp **thêm ngữ cảnh** khi trả lên ("postgres: ...", "self-test postgres: ..."). [cmd/api/main.go](../../cmd/api/main.go) dòng 55–73 là ví dụ điển hình: mỗi bước boot bọc lỗi bằng `fmt.Errorf("postgres: %w", err)`, `fmt.Errorf("redis: %w", err)`..., để log lỗi cuối cùng nói rõ hỏng ở đâu.

### 4.2 Wrapping với `%w`, errors.Is / As / AsType / Join

- `fmt.Errorf("...: %w", err)` bọc `err`; lỗi mới có method `Unwrap() error`. Nhiều `%w` trong một lệnh thì lỗi trả về có `Unwrap() []error`.
- `errors.Is(err, target)`: đi theo chuỗi `Unwrap`, trả true nếu gặp lỗi **bằng** `target` (hoặc lỗi có method `Is(target) bool` trả true). Dùng cho **sentinel error**.
- `errors.As(err, &target)`: đi theo chuỗi, tìm lỗi **gán được** vào kiểu của `target`, gán vào. Dùng cho **typed error** cần đọc field.
- `errors.AsType[E](err) (E, bool)` (**Go 1.26**): dạng generic của `As`, không cần khai biến trước.
- `errors.Join(errs...)` gộp nhiều lỗi; `Is`/`As` tìm trong tất cả.

Code đã chạy thử (go.mod `go 1.25.0`, toolchain 1.27.5). Lưu ý về `errors.AsType`: `go run` bằng toolchain 1.27.5 vẫn chạy, nhưng `go vet` (analyzer `stdversion`, mà `go test` của 1.27 chạy mặc định) báo đúng lỗi `errors.AsType requires go1.26 or later (file is go1.25)`, và toolchain 1.25.0 của CI không biên dịch được. Trong repo hiện tại chỉ dùng `errors.As`.

```go
package main

import (
	"errors"
	"fmt"
)

type MyErr struct{ Code int }

func (e *MyErr) Error() string { return fmt.Sprintf("code %d", e.Code) }

func main() {
	e1 := fmt.Errorf("lớp ngoài: %w", errors.ErrUnsupported)
	fmt.Println(errors.Is(e1, errors.ErrUnsupported)) // true

	var me *MyErr
	e2 := fmt.Errorf("wrap: %w", &MyErr{Code: 500})
	fmt.Println(errors.As(e2, &me), me.Code) // true 500

	if m, ok := errors.AsType[*MyErr](e2); ok { // Go 1.26+
		fmt.Println("AsType", m.Code) // AsType 500
	}

	j := errors.Join(errors.New("a"), errors.New("b"))
	fmt.Printf("%q\n", j.Error()) // "a\nb"
}
```

`%v` thay vì `%w` thì chỉ chép chuỗi, **cắt** chuỗi wrap: `errors.Is` không còn thấy lỗi gốc. Dùng `%v` có chủ đích khi không muốn lộ lỗi nội bộ ra API của package. Go 1.27 thêm kiểm tra vet `printf`: báo `fmt.Errorf("...: %w", p)` khi `p` có kiểu `*E` mà chỉ `E` implement `error`.

### 4.3 Sentinel error và typed error

**Sentinel error:** biến lỗi cấp package, so bằng `errors.Is`. Ví dụ stdlib: `io.EOF`, `sql.ErrNoRows`, `http.ErrServerClosed`, `context.Canceled`.

**Trong dự án:** [internal/platform/httpx/errmap.go](../../internal/platform/httpx/errmap.go) dòng 10–31 khai `ErrNotFound`, `ErrConflict`, `ErrBadRequest`, `ErrUnauthorized`, `ErrForbidden`, `ErrGone`, `ErrUnprocessable`. Store trả lỗi pgx thô, service dịch sang sentinel, và `httpx.StatusFor` dùng `errors.Is` để chọn status HTTP. Mặc định là 500 "Internal server error", có chủ đích: lỗi không nhận diện được phải "hỏng ồn ào" trong shadow diff chứ đừng hỏng hợp lý (comment dài ở cùng file).

**Typed error:** kiểu riêng mang dữ liệu, đọc bằng `errors.As`. Một kiểu có thể vừa mang dữ liệu vừa "khớp" sentinel bằng method `Is`:

```go
// internal/platform/httpx/decode.go dòng 46–52
type validationErr struct{ msg string }

func (e validationErr) Error() string { return e.msg }
func (e validationErr) Is(target error) bool {
	return target == ErrBadRequest
}
func (e validationErr) UserMessage() string { return e.msg }
```

Nhờ `Is`, `errors.Is(err, ErrBadRequest)` trả true ⇒ status 400; nhờ `UserMessage`, thông báo gửi client là đúng nguyên văn kiểu class-validator ("property hacker should not exist"). `category/service_ghi.go` dòng 50–51 có mẫu y hệt (`loiYeuCauSai`).

Khi nào dùng gì:

| Cần | Dùng |
|---|---|
| Caller chỉ cần biết "loại lỗi" | sentinel + `errors.Is` |
| Caller cần đọc dữ liệu kèm lỗi (mã, field) | typed error + `errors.As` / `AsType` |
| Lỗi nội bộ, caller không nên phụ thuộc | `fmt.Errorf` với `%v`, hoặc lỗi không export |

### 4.4 panic và recover

`panic` dừng luồng bình thường của goroutine hiện tại, chạy các hàm `defer` theo thứ tự ngược, rồi nếu không ai `recover` thì **cả tiến trình chết** và in stack. `recover()` chỉ có tác dụng khi được gọi **trực tiếp trong hàm deferred** của chính goroutine đang panic.

Dùng `panic` cho: lỗi lập trình (index ngoài phạm vi, nil map), điều kiện không thể xảy ra, lỗi khởi tạo không thể tiếp tục. **Không** dùng panic cho lỗi nghiệp vụ hay lỗi I/O có thể xảy ra.

Một số chi tiết theo phiên bản:

- Từ 1.21, `panic(nil)` thành panic với `*runtime.PanicNilError` (trước đó `recover()` trả nil, không phân biệt được).
- Từ 1.25, panic được recover rồi panic lại in `panic: PANIC [recovered, repanicked]`.

**Trong dự án**, `recover` xuất hiện đúng ở các **ranh giới**:

1. Middleware [recover.go](../../internal/platform/middleware/recover.go) dòng 13–30: bọc mọi handler, `defer func() { if rec := recover(); rec != nil {...} }()`, log kèm `debug.Stack()`, trả envelope 500 "Internal server error". Comment ghi nó thay `HttpExceptionFilter` với `@Catch()` rỗng của Nest.
2. Goroutine nền ghi search_log ([search_log.go](../../internal/search/search_log.go) dòng 93–101) và goroutine mirror của proxy ([proxy.go](../../internal/proxy/proxy.go) dòng 469–475): mỗi goroutine tự `recover`.

Điểm quan trọng phải nói được: **recover của middleware KHÔNG bắt được panic trong goroutine khác**. Mỗi goroutine là một stack riêng; panic không bắt trong goroutine con làm sập cả tiến trình api, dù handler cha có recover. Comment ở search_log.go dòng 80–83 nói đúng điều này. Vì vậy mọi goroutine nền chạy code có thể panic (driver, store) phải tự có `defer recover`.

Một trường hợp đặc biệt: `httputil.ReverseProxy` cố ý `panic(http.ErrAbortHandler)` để huỷ response giữa chừng, và `net/http` hiểu sentinel này (không log stack). Proxy của dự án bắt riêng ca này rồi panic lại với đúng `http.ErrAbortHandler` ([proxy.go](../../internal/proxy/proxy.go) dòng 507–518).

### 4.5 defer: ba quy tắc

1. **Tham số được đánh giá ngay lúc gặp câu `defer`**, chỉ việc gọi hàm bị hoãn.
2. Các hàm deferred chạy theo **LIFO** (vào sau ra trước) khi **hàm bao** trả về (kể cả khi panic).
3. Hàm deferred đọc và sửa được **named result** của hàm bao.

Code đã chạy thử (quy tắc 1 và 2):

```go
for i := 0; i < 3; i++ {
	defer fmt.Println("defer", i)
}
// Output khi hàm trả về:
// defer 2
// defer 1
// defer 0
```

Bẫy đo thời gian:

```go
t := time.Now()
defer log.Println(time.Since(t))           // SAI: time.Since(t) tính NGAY, ra ~0
defer func() { log.Println(time.Since(t)) }() // ĐÚNG: closure tính lúc chạy defer
```

Quy tắc 3, ví dụ bắt lỗi của `Close` khi ghi file (vì ghi đệm có thể chỉ lỗi lúc đóng):

```go
func writeFile(path string, data []byte) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = cerr // sửa named result
		}
	}()
	_, err = f.Write(data)
	return err
}
```

Bẫy defer trong vòng lặp: defer chỉ chạy khi **hàm** trả về, không phải mỗi vòng. Mở 10.000 file trong một vòng với `defer f.Close()` thì giữ 10.000 file descriptor tới cuối hàm. Sửa: tách thân vòng ra hàm riêng.

```go
for _, p := range paths {
	if err := processOne(p); err != nil { // defer nằm trong processOne
		return err
	}
}
```

Chi phí: từ Go 1.14 phần lớn defer gần như không tốn overhead ("almost zero overhead", theo release notes 1.14; chưa đo lại trên 1.27).

**Trong dự án:** `defer cancel()` ngay sau mọi `context.WithTimeout` ([shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 60–61, [search_log.go](../../internal/search/search_log.go) dòng 102–103); `defer rows.Close()` ở [internal/catalog/review/store_dynamic.go](../../internal/catalog/review/store_dynamic.go) dòng 111; `defer b.mu.Unlock()` trong `boDemViec`. Trong goroutine search_log có hai defer với thứ tự được tính toán: `defer g.dem.xong()` khai **trước**, `defer func(){ recover... }()` khai **sau**, nên khi panic thì recover chạy trước (log stack), rồi bộ đếm mới giảm (comment "chạy SAU khi recover đã log", dòng 94).

### 4.6 So với exception trong TypeScript/PHP

| | Go | TypeScript/NestJS | PHP |
|---|---|---|---|
| Cơ chế chính | giá trị `error` trả về | `throw` / `try-catch`, Promise reject | `throw` / `try-catch` (`Throwable`, `Exception`, `Error`) |
| Thấy được chỗ có thể lỗi | có, ở mọi dòng `if err != nil` | không, phải đọc hàm được gọi | không |
| Lỗi chưa xử lý | compiler không ép kiểm error trả về (chỉ báo biến khai mà không dùng); phải dựa vào linter và code review | unhandled rejection, có thể làm process Node thoát | lỗi không bắt kết thúc request đó |
| Lỗi "chết" | `panic` | lỗi ném không bắt | fatal error |
| Chỗ bắt tập trung | middleware recover + error mapper | Exception filter | error handler của framework |

Cách nói khi phỏng vấn: "Ở Nest em quen `throw new NotFoundException()` rồi filter toàn cục map sang HTTP. Sang Go em trả sentinel `httpx.ErrNotFound` lên, handler gọi `httpx.Fail` và một hàm map tập trung chọn status. Panic chỉ là lưới an toàn ở middleware recover, không phải luồng điều khiển bình thường."

### Câu hỏi nhanh tự kiểm

1. `errors.Is` khác `errors.As` thế nào?
2. `%w` khác `%v` trong `fmt.Errorf` thế nào?
3. Middleware recover có bắt được panic trong goroutine do handler tạo không?
4. `defer fmt.Println(i)` trong vòng `for i := 0; i < 3; i++` in gì?
5. Vì sao không nên `defer f.Close()` trong vòng lặp dài?

<details>
<summary>Đáp án</summary>

1. `Is` so bằng (hoặc qua method `Is`) với một giá trị lỗi cụ thể; `As` tìm lỗi có kiểu phù hợp và gán ra để đọc field.
2. `%w` bọc, giữ chuỗi `Unwrap`; `%v` chỉ chép chuỗi thông báo, cắt chuỗi.
3. Không. Mỗi goroutine phải tự `recover`, nếu không panic làm sập tiến trình.
4. `2 1 0`: tham số đánh giá lúc defer, chạy LIFO.
5. Defer chỉ chạy khi hàm trả về, giữ tài nguyên tới cuối hàm; tách thân vòng ra hàm riêng.
</details>

Nguồn: https://pkg.go.dev/errors, https://go.dev/src/fmt/errors.go, https://go.dev/doc/go1.26, https://go.dev/doc/go1.27, https://go.dev/ref/spec#Defer_statements, https://go.dev/doc/go1.14, https://go.dev/doc/go1.21, https://go.dev/doc/go1.25

---

## 5. Generics

### 5.1 Cú pháp và cơ chế

Generics có từ Go 1.18. Hàm hoặc kiểu nhận **type parameter** trong ngoặc vuông, mỗi type parameter có một **constraint** (ràng buộc) là một interface.

```go
package main

import (
	"cmp"
	"fmt"
)

// Max dùng cmp.Ordered (Go 1.21): mọi kiểu so sánh được bằng < >.
func Max[T cmp.Ordered](a, b T) T {
	if a > b {
		return a
	}
	return b
}

// Map áp hàm f lên từng phần tử.
func Map[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

// Set dùng comparable: kiểu dùng được làm key của map (so sánh bằng ==).
type Set[T comparable] map[T]struct{}

func (s Set[T]) Add(v T)           { s[v] = struct{}{} }
func (s Set[T]) Has(v T) bool      { _, ok := s[v]; return ok }

// Constraint với ~: mọi kiểu có kiểu nền (underlying type) là int64 hoặc float64.
type Number interface {
	~int64 | ~float64
}

func Sum[T Number](xs []T) T {
	var t T
	for _, x := range xs {
		t += x
	}
	return t
}

type Money int64 // kiểu nền int64 ⇒ thoả ~int64

func main() {
	fmt.Println(Max(3, 7), Max("a", "b"))
	fmt.Println(Map([]int{1, 2}, func(i int) string { return fmt.Sprint(i * 10) }))
	s := Set[string]{}
	s.Add("x")
	fmt.Println(s.Has("x"))
	fmt.Println(Sum([]Money{100, 250}))
}
```

Khái niệm cần phân biệt:

- `any` là alias của `interface{}`: không ràng buộc gì, chỉ gán/truyền được, không dùng được `<`, `+`, `==`.
- `comparable`: dùng được `==` và `!=`, đủ để làm key map.
- `cmp.Ordered` (1.21): các kiểu có thứ tự.
- `~T`: "mọi kiểu có kiểu nền là T". Không có `~`, `Money` không thoả `int64`.
- Union `A | B` chỉ dùng trong constraint, không dùng làm kiểu biến.

Thay đổi theo bản: 1.21 suy luận kiểu tốt hơn; 1.24 generic type alias đầy đủ; 1.26 cho phép constraint tự tham chiếu (`type Adder[A Adder[A]] interface{ Add(A) A }`); **1.27 có generic methods** (method có type parameter riêng, ví dụ `(*rand.Rand).N[Int intType]`), nhưng method của interface không được có type parameter, và generic method không dùng để implement method của interface. Repo khai 1.25 nên chưa dùng được generic methods.

### 5.2 Khi nào nên và không nên dùng

Nên dùng:

- Hàm thuật toán trên container mà logic không phụ thuộc kiểu: `slices.Sort`, `maps.Keys`, `Map/Filter`.
- Cấu trúc dữ liệu dùng lại: set, cache, heap, pool có kiểu.
- Loại bỏ `any` + type assertion lặp lại, để lỗi kiểu bắt được lúc biên dịch.

Không nên dùng:

- Khi một interface thường đã đủ ("cần gọi method X" thì nhận interface có X, không cần generic).
- Khi chỉ có một kiểu cụ thể dùng (generic hoá sớm làm code khó đọc).
- Để mô phỏng kế thừa hay framework DI nặng.

Quy tắc ngón tay cái hay được nhắc: viết code cụ thể trước, chỉ generic hoá khi thấy mình viết lại cùng một hàm cho 2–3 kiểu.

### 5.3 Trong dự án

Dự án dùng generics ít và có mục đích (đã grep):

1. [internal/platform/httpx/decode.go](../../internal/platform/httpx/decode.go) dòng 59: `func DecodeStrict[T any](r *http.Request) (T, error)`. Giải mã JSON body vào kiểu `T` với `DisallowUnknownFields()` (tái hiện `forbidNonWhitelisted` của ValidationPipe), rồi `validate.Struct(dst)`. Caller viết `in, err := httpx.DecodeStrict[TaoCategory](r)`, không cần khai biến rồi truyền con trỏ. Lưu ý spec ghi thân request của auth **không** dùng `DecodeStrict` mà dùng `jsbody` + `jsquery` để giống body-parser của Express.
2. `Truong[T any]` ([internal/catalog/category/service_ghi.go](../../internal/catalog/category/service_ghi.go) dòng 55; bản tương tự ở `internal/featureflag/dto.go` dòng 20): mô tả một field của thân request với ba trạng thái: **vắng** (`Co=false`), **null** (`Co && Null`), hoặc **có giá trị** `V`. Đây là lời giải cho vấn đề zero value ở mục 2.1: JSON `undefined`, `null` và `0` là ba thứ khác nhau với Prisma, Go phải giữ được cả ba.

   ```go
   type Truong[T any] struct {
   	Co, Null bool
   	V        T
   }

   func (t Truong[T]) coGiaTri() bool { return t.Co && !t.Null }
   ```

3. `giaTriHoac[T any](t Truong[T], mac T) T` ([internal/featureflag/service.go](../../internal/featureflag/service.go) dòng 159): lấy giá trị hoặc mặc định, dùng cho nhiều kiểu (`bool`, `int`, `[]string`).
4. `tra[T any](...)` ([internal/catalog/product/handler_ghi.go](../../internal/catalog/product/handler_ghi.go) dòng 51): helper ghi response cho nhiều kiểu kết quả.
5. `iter.Seq2[string, Value]` ở `jsbody/cap.go` (mục 1.5) và `atomic.Pointer[[]rule]` ở `proxy/routes.go` (mục 8) là dùng **kiểu generic của stdlib**.

**Đối chiếu với TypeScript/PHP:** generics TS chỉ tồn tại lúc kiểm kiểu rồi bị xoá; generics Go được compiler kiểm và cài đặt thật lúc biên dịch (cách compiler sinh code cho từng nhóm kiểu nằm ngoài phạm vi tài liệu này). PHP không có generics trong ngôn ngữ, chỉ có chú thích PHPDoc cho công cụ phân tích tĩnh.

### Câu hỏi nhanh tự kiểm

1. `any` khác `comparable` thế nào?
2. `~int64` nghĩa là gì?
3. Go 1.27 thêm gì cho generics, và có dùng được trong repo không?
4. Vì sao dự án cần `Truong[T]`?

<details>
<summary>Đáp án</summary>

1. `any` không cho phép phép toán nào; `comparable` cho phép `==`, đủ làm key map.
2. Mọi kiểu có kiểu nền là `int64`, kể cả kiểu tự định nghĩa như `type Money int64`.
3. Generic methods. Repo khai `go 1.25.0` nên chưa dùng được.
4. Để phân biệt field vắng, null và có giá trị (zero value của Go không phân biệt được), khớp ngữ nghĩa Prisma `undefined`/`null`.
</details>

Nguồn: https://go.dev/doc/go1.21, https://go.dev/doc/go1.24, https://go.dev/doc/go1.26, https://go.dev/doc/go1.27, https://go.dev/ref/spec#Type_constraints

---

## 6. Goroutine và scheduler GMP

### 6.1 Goroutine là gì

Goroutine là một hàm chạy đồng thời, do **runtime Go** quản lý chứ không phải hệ điều hành. Tạo bằng từ khoá `go`:

```go
go handle(conn)
```

Những con số có nguồn:

- Stack khởi đầu **2KB** (`stackMin = 2048` trong `runtime/stack.go`, bản 1.27.5). Stack là **liền khối và tự lớn**: khi sắp tràn, runtime cấp vùng gấp đôi và copy sang (contiguous stacks, từ Go 1.4). Thread của OS thường có stack cố định cỡ MB.
- Chuyển giữa các goroutine do runtime làm trong user space, không cần syscall.

Không có con số chính thức về "thời gian tạo goroutine so với thread" hay chi phí context switch trong notes, nên khi phỏng vấn chỉ nên nói định tính: rẻ hơn thread nhiều lần về bộ nhớ và chi phí chuyển, đủ để mỗi kết nối hay mỗi request một goroutine.

**Rẻ không có nghĩa là miễn phí.** Câu hỏi sâu hay gặp: "goroutine rẻ thế, sao không tạo 1 triệu?" Trả lời: stack thì rẻ, nhưng tài nguyên phía sau thì không: file descriptor, kết nối DB (pool pgx của dự án giới hạn `MaxConns` 30, [pool.go](../../internal/platform/pg/pool.go) dòng 77), bộ nhớ heap của mỗi request, CPU. Phải giới hạn bằng worker pool hoặc semaphore (mục 7).

### 6.2 Mô hình GMP

Scheduler của Go là **M:N**: N goroutine chạy trên M thread OS. Ba thực thể (theo header của `runtime/proc.go`):

- **G** (goroutine): stack, con trỏ lệnh, trạng thái.
- **M** (machine): một thread OS thật.
- **P** (processor): "giấy phép" để chạy mã Go, giữ run queue cục bộ và cache cấp phát. Có đúng **GOMAXPROCS** cái P. Một M phải giữ một P mới chạy được mã Go.

```
                 Global run queue (khoá chung)
                 [G][G][G]...      <- kiểm 1/61 lần lập lịch
                        |
   +--------------------+--------------------+
   |                                         |
+--v---------------------+   +---------------v--------+
| P0                     |   | P1                     |
| runnext: [G]           |   | runnext: [ ]           |
| local runq (256 slot): |   | local runq (256 slot): |
| [G][G][G][G]...        |   | (rỗng) --steal--> P0   |
+-----------+------------+   +-----------+------------+
            |                            |
         +--v--+                      +--v--+
         | M0  | đang chạy G          | M1  | spinning, đi cướp việc
         +--+--+                      +--+--+
            |                            |
   ======== thread OS ======== thread OS ========
                     CPU cores

  M2 (không có P): đang kẹt trong syscall chặn, P của nó đã được trao cho M khác
  netpoller (epoll/kqueue/IOCP): giữ các G đang chờ socket, đánh thức khi sẵn sàng
```

Chi tiết lập lịch (đọc từ mã nguồn 1.27.5, `runtime/proc.go`, `runtime2.go`):

1. **Run queue cục bộ** của mỗi P có **256 slot** (`runq [256]guintptr`) và một slot **`runnext`**. Goroutine vừa được tạo hoặc vừa được đánh thức có thể vào `runnext` để chạy ngay sau G hiện tại (tốt cho locality, ví dụ producer/consumer qua channel).
2. **Run queue toàn cục**: khi local đầy, một nửa bị đẩy ra global. Để G ở global không bị đói, cứ **61 lần lập lịch** (`schedtick%61 == 0`) thì P ưu tiên lấy từ global.
3. **Work stealing**: M hết việc thì "spinning": tìm trong global, netpoller, rồi **cướp một nửa** run queue của P khác, thử **4 lượt** (`stealTries = 4`); lượt cuối còn cướp cả `runnext` và timer.
4. **Syscall handoff**: khi một G gọi syscall chặn (đọc file, cgo), M của nó kẹt trong kernel. `sysmon` (thread giám sát không cần P) thấy P bị giữ quá một tick (ít nhất 20µs) thì **lấy lại P** và trao cho M khác (tạo mới nếu cần), để các G khác vẫn chạy. Khi syscall xong, G cũ cố lấy lại một P, không được thì vào global queue.
5. **Netpoller**: I/O mạng **không** chặn thread. Socket ở chế độ non-blocking; khi G đọc mà chưa có dữ liệu, G được **park** và đăng ký với netpoller (epoll trên Linux, kqueue trên BSD/macOS, IOCP trên Windows), M đi chạy G khác. `findRunnable` gọi `netpoll(0)` không chặn để lấy các G đã sẵn sàng; trước khi ngủ hẳn, M gọi `netpoll(delay)` chặn tới khi có việc; `sysmon` cũng gọi `netpoll(0)`.
6. **Preemption**: `sysmon` đánh dấu G chạy quá **10ms** (`forcePreemptNS`) cần nhường. Từ **Go 1.14**, preemption là **bất đồng bộ**: runtime gửi tín hiệu **SIGURG** tới thread để ngắt G ngay cả khi nó đang trong vòng lặp không gọi hàm. SIGURG được chọn vì "out-of-band data is basically unused". Trước 1.14, một vòng `for {}` chặt không gọi hàm có thể làm treo scheduler hoặc chặn GC (GC cần dừng mọi G ở safe point). Hệ quả phụ ghi trong notes 1.14: syscall chậm có thể trả `EINTR` nhiều hơn.

### 6.3 GOMAXPROCS và container

- GOMAXPROCS = số P = số goroutine chạy mã Go **song song** tối đa. Mặc định bằng số CPU.
- **Trước 1.25**: trong container K8s có CPU limit 2 trên node 32 core, Go vẫn đặt GOMAXPROCS=32 ⇒ 32 thread tranh nhau 2 CPU quota ⇒ bị CFS throttling, latency tăng. Giải pháp cũ: `go.uber.org/automaxprocs`.
- **Từ 1.25**: GOMAXPROCS mặc định tính theo **giới hạn CPU bandwidth của cgroup** (CPU limit) và runtime **cập nhật định kỳ** khi giới hạn đổi. Runtime **không** xét CPU requests, chỉ xét limit. Tắt bằng `GODEBUG=containermaxprocs=0` / `updatemaxprocs=0`; đặt biến môi trường GOMAXPROCS tường minh cũng tắt tự động.
- Hệ quả: chỉ đặt requests mà không đặt limit thì GOMAXPROCS vẫn bằng số core của node, có thể quá cao.

Câu hỏi bẫy: "GOMAXPROCS=1 thì goroutine còn chạy song song không?" Đồng thời (concurrent) thì có, xen kẽ trên một P; song song (parallel) mã Go thì không. Nhưng syscall và netpoll vẫn tiến triển, vì M kẹt syscall đã nhả P.

### 6.4 Quan sát scheduler

- `runtime.NumGoroutine()` cho số goroutine.
- Go 1.26 thêm runtime metrics `/sched/goroutines`, `/sched/threads:threads`, `/sched/goroutines-created:goroutines`.
- `go tool trace` cho thấy từng P đang chạy G nào (mục 12).
- pprof goroutine profile in stack của mọi goroutine (mục 7.6 và 12).

### 6.5 So với Node.js và PHP

| | Go | Node.js | PHP-FPM |
|---|---|---|---|
| Đơn vị concurrency | goroutine (2KB stack khởi đầu) | callback/Promise trên **một** thread JS | một **process** worker mỗi request |
| I/O mạng | netpoller (epoll/kqueue/IOCP), API đồng bộ, viết code tuần tự | libuv event loop (cùng loại cơ chế OS), API bất đồng bộ, `async/await` | chặn, worker chờ |
| Dùng nhiều core | có, GOMAXPROCS P | một thread JS mỗi process; cần cluster/worker threads | nhiều process |
| Code CPU nặng | preempt 10ms, không bỏ đói G khác | chặn toàn bộ event loop | chiếm một worker |
| Giới hạn chính | tài nguyên phía sau (DB, FD) | CPU một core | số worker và RAM mỗi process |

Điểm mấu chốt để trả lời câu "vì sao JS một luồng mà vẫn nhanh": Node nhanh với I/O vì không chặn thread khi chờ I/O, dùng epoll/kqueue qua libuv. Go dùng **cùng loại cơ chế OS** (netpoller), nhưng giấu sau API đồng bộ: mỗi request là một goroutine viết tuần tự, khi chờ socket thì goroutine bị park, thread đi chạy việc khác. Khác biệt lớn: Go có nhiều P nên dùng được mọi core trong một process, và preemption bảo vệ khỏi một request CPU nặng. So sánh đầy đủ (event loop phases, libuv thread pool, PHP-FPM, OPcache...) ở [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md).

Với bài toán EDR server (giữ kết nối lâu với rất nhiều agent): goroutine-per-connection với stack nhỏ làm việc giữ hàng chục nghìn kết nối là khả thi về bộ nhớ, miễn là giới hạn công việc phía sau (xem [Concurrency, network, TLS](04-concurrency-network-tls.md)).

### 6.6 Trong dự án

- `http.Server` tạo một goroutine cho mỗi kết nối (mục 13); handler của dự án chạy trên các goroutine đó.
- Goroutine nền tường minh: `go m.supervise()` ([mq.go](../../internal/platform/mq/mq.go) dòng 65), goroutine ghi search_log ([search_log.go](../../internal/search/search_log.go) dòng 93), goroutine mirror ([proxy.go](../../internal/proxy/proxy.go) dòng 469–471), mỗi hook shutdown một goroutine ([shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 64–73), goroutine `ListenAndServe` ([cmd/api/main.go](../../cmd/api/main.go) dòng 142–147).
- Dự án **không** đặt GOMAXPROCS hay dùng `automaxprocs`; repo không có Dockerfile hay manifest K8s (manifest được nhắc trong comment `shutdown.go` nằm ngoài repo Go). Với Go 1.25 thì mặc định đã nhận biết CPU limit của cgroup.

### Câu hỏi nhanh tự kiểm

1. G, M, P là gì? Có bao nhiêu P?
2. Local run queue có bao nhiêu slot? Global queue được kiểm khi nào?
3. Goroutine gọi syscall đọc file chặn 1 giây thì các goroutine khác có bị chặn không?
4. Vì sao trước Go 1.14 vòng `for {}` có thể treo GC?
5. Trên K8s chỉ đặt CPU requests (không limit), GOMAXPROCS của Go 1.25 bằng bao nhiêu?

<details>
<summary>Đáp án</summary>

1. G goroutine, M thread OS, P giấy phép chạy mã Go có run queue riêng. Có GOMAXPROCS cái P.
2. 256 slot cộng `runnext`; global được ưu tiên mỗi 61 lần lập lịch, và khi local rỗng.
3. Không. `sysmon` lấy lại P của M kẹt syscall (sau ít nhất 20µs) và trao cho M khác.
4. Trước 1.14 preemption chỉ ở điểm gọi hàm; GC cần dừng mọi G, vòng không gọi hàm không bao giờ dừng. Từ 1.14 có preemption bất đồng bộ bằng SIGURG.
5. Bằng số CPU nhìn thấy (của node), vì runtime chỉ xét CPU limit, không xét requests.
</details>

Nguồn: https://go.dev/src/runtime/proc.go, https://go.dev/src/runtime/runtime2.go, https://go.dev/src/runtime/stack.go, https://go.dev/src/runtime/signal_unix.go, https://go.dev/doc/go1.14, https://go.dev/doc/go1.25, https://go.dev/doc/go1.26, https://golang.org/s/go11sched, https://www.ardanlabs.com/blog/2018/08/scheduling-in-go-part2.html (thứ cấp)

---

## 7. Channel, select và các pattern

### 7.1 Channel là gì, bên trong có gì

Channel là hàng đợi **có khoá**, an toàn đồng thời, dùng để chuyển giá trị giữa goroutine và để đồng bộ. Cấu trúc runtime `hchan` (`runtime/chan.go`, 1.27.5) gồm: `qcount` (số phần tử đang có), `dataqsiz` (sức chứa), `buf` (mảng vòng, ring buffer), `elemsize`, `closed`, `sendx`/`recvx` (vị trí ghi/đọc trong vòng), `recvq`/`sendq` (hàng đợi các goroutine đang chờ, dạng `sudog`), và một `lock`.

```
make(chan int, 3)

hchan
+-----------------------------+
| lock                        |
| qcount=2  dataqsiz=3        |
| buf --> [ 7 | 9 | _ ]       |   ring buffer
|          recvx^    ^sendx   |
| recvq: (G chờ nhận)         |
| sendq: (G chờ gửi)          |
| closed=0                    |
+-----------------------------+
```

Khi gửi vào channel mà đã có goroutine chờ nhận trong `recvq`, runtime **chép thẳng** giá trị sang stack của goroutine nhận và đánh thức nó, không đi qua buffer.

### 7.2 Unbuffered và buffered

- **Unbuffered** (`make(chan T)`): điểm hẹn. Gửi chặn tới khi có người nhận, nhận chặn tới khi có người gửi. Theo memory model: với channel unbuffered, việc nhận **hoàn tất trước** khi việc gửi hoàn tất, nên đây là cơ chế đồng bộ mạnh.
- **Buffered** (`make(chan T, C)`): hàng đợi C phần tử. Gửi chỉ chặn khi đầy, nhận chỉ chặn khi rỗng. Memory model: "the kth receive from a channel with capacity C is synchronized before the completion of the k+Cth send", đây chính là cơ sở của **semaphore bằng buffered channel**.

### 7.3 Quy tắc close và nil channel

| Thao tác | channel bình thường | channel đã close | channel nil |
|---|---|---|---|
| gửi `ch <- v` | gửi / chặn | **panic** | chặn mãi |
| nhận `<-ch` | nhận / chặn | trả ngay zero value, `ok=false` | chặn mãi |
| `close(ch)` | đóng | **panic** | **panic** |

(đặc tả: "Sending to or closing a closed channel causes a run-time panic. Closing the nil channel also causes a run-time panic.")

Quy tắc thực hành:

1. **Chỉ bên gửi close**, và chỉ khi chắc chắn không còn ai gửi. Có nhiều bên gửi thì điều phối: chờ tất cả xong (WaitGroup) rồi một goroutine close.
2. Bên nhận dùng `v, ok := <-ch` hoặc `for v := range ch` (vòng dừng khi channel đóng và đã rút hết).
3. Close là một **broadcast**: mọi goroutine đang chờ nhận đều được đánh thức. Đây là lý do `close(done)` là cách báo dừng cho nhiều goroutine (dự án dùng `stop chan struct{}` trong mq.go, `het chan struct{}` trong boDemViec).
4. Channel nil chặn mãi, hữu ích để **tắt một nhánh select**: gán `ch = nil` khi nhánh đó đã xong.
5. Không cần close channel chỉ để GC thu; close là tín hiệu cho bên nhận.

**Trong dự án:** `mq.Conn` dùng `stopOnce sync.Once` để `Close()` gọi nhiều lần không `close(stop)` hai lần, vì close lần hai là panic ([mq.go](../../internal/platform/mq/mq.go) dòng 47–48).

### 7.4 select

`select` chờ trên nhiều thao tác channel, chạy nhánh nào sẵn sàng trước. Nếu **nhiều nhánh cùng sẵn sàng**, chọn **ngẫu nhiên đều** ("uniform pseudo-random selection", runtime xáo `pollorder` bằng `cheaprandn` trong `runtime/select.go`). Có `default` thì không chặn.

```go
select {
case msg := <-in:
	handle(msg)
case <-ctx.Done():
	return ctx.Err()
case <-time.After(2 * time.Second):
	return errTimeout
default:
	// không nhánh nào sẵn sàng: không chặn (dùng cẩn thận, dễ thành busy loop)
}
```

Vì chọn ngẫu nhiên, đừng giả định `ctx.Done()` "thắng" khi cả hai cùng sẵn sàng. `boDemViec.cho` xử lý đúng chi tiết này: khi `het` đóng cùng lúc ctx xong, select có thể chọn nhánh ctx, nên code đọc lại `n` và trả `nil` nếu đã về 0, thay vì báo lỗi giả "còn 0 lần ghi" ([search_log.go](../../internal/search/search_log.go) dòng 144–167).

### 7.5 Timeout: time.After và timer

- `time.After(d)` trả channel nhận một giá trị sau `d`. Từ Go 1.23, timer không còn tham chiếu được GC ngay cả khi chưa `Stop`, nên `time.After` trong select không còn rò timer như trước; channel của timer thành unbuffered. Từ 1.27, cờ `asynctimerchan` (quay về hành vi cũ) bị xoá.
- Vòng lặp nóng chạy hàng triệu lần thì vẫn nên dùng một `time.Timer`/`time.Ticker` và `Reset`, để không tạo timer mới mỗi vòng.
- Thường tốt hơn: `context.WithTimeout`, vì truyền được xuống mọi lời gọi I/O.

**Trong dự án:** backoff reconnect dùng `select { case <-m.stop: return false; case <-time.After(m.reconnectInterval): ... }` ([mq.go](../../internal/platform/mq/mq.go) dòng 138–160). Mỗi vòng 2 giây một timer, không phải vòng nóng, nên `time.After` là hợp lý.

### 7.6 Các pattern

**Worker pool có giới hạn, huỷ theo context, dùng errgroup** (`golang.org/x/sync/errgroup`: `Go` chạy hàm, `Wait` trả lỗi đầu tiên, `WithContext` huỷ ctx khi có lỗi, `SetLimit` giới hạn số goroutine):

```go
package worker

import (
	"context"

	"golang.org/x/sync/errgroup"
)

type Job struct{ ID int }

func handle(ctx context.Context, j Job) error { return nil }

func Process(ctx context.Context, jobs <-chan Job, n int) error {
	g, ctx := errgroup.WithContext(ctx)
	for i := 0; i < n; i++ {
		g.Go(func() error {
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case j, ok := <-jobs:
					if !ok {
						return nil // producer đã close
					}
					if err := handle(ctx, j); err != nil {
						return err // huỷ ctx, các worker khác dừng
					}
				}
			}
		})
	}
	return g.Wait()
}
```

**Pipeline và fan-out/fan-in:**

```go
// gen -> square (fan-out n worker) -> merge (fan-in)
func gen(ctx context.Context, nums ...int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for _, n := range nums {
			select {
			case out <- n:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func square(ctx context.Context, in <-chan int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for n := range in {
			select {
			case out <- n * n:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func merge(ctx context.Context, cs ...<-chan int) <-chan int {
	var wg sync.WaitGroup
	out := make(chan int)
	for _, c := range cs {
		wg.Go(func() { // Go 1.25
			for v := range c {
				select {
				case out <- v:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	go func() { wg.Wait(); close(out) }() // chỉ đóng khi mọi bên gửi xong
	return out
}

// Dùng: c := gen(ctx, 1, 2, 3, 4); r := merge(ctx, square(ctx, c), square(ctx, c))
```

Mỗi giai đoạn: nhận từ `in`, gửi ra `out`, **close `out` khi xong**, và mọi lệnh gửi đều nằm trong select với `ctx.Done()` để không kẹt khi bên dưới đã bỏ đi.

**Semaphore bằng buffered channel:**

```go
sem := make(chan struct{}, 10) // tối đa 10 việc song song
for _, item := range items {
	sem <- struct{}{} // acquire, chặn khi đủ 10
	go func() {
		defer func() { <-sem }() // release
		work(item)
	}()
}
```

**Done channel / context để huỷ:** thay vì channel `done` tự làm, code mới dùng `ctx.Done()`. Dự án còn dùng `stop chan struct{}` ở mq.go vì vòng đời của nó gắn với `Close()`, không gắn với request.

**"WaitGroup có timeout"** (pattern thật ở [shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 76–84 và `Proxy.Shutdown` ở [proxy.go](../../internal/proxy/proxy.go) dòng 567–575):

```go
done := make(chan struct{})
go func() { wg.Wait(); close(done) }()
select {
case <-done:
	// mọi việc xong trong hạn
case <-ctx.Done():
	// hết budget, đi tiếp (goroutine chờ wg có thể rò tới khi việc tự xong)
}
```

`sync.WaitGroup` không nhận context, nên đây là cách chuẩn để chờ có hạn. Comment ở shutdown.go thừa nhận đánh đổi: nếu một hook phớt lờ ctx thì goroutine của nó và goroutine "chờ wg" sẽ rò, chấp nhận được vì `runPhase` chỉ chạy một lần khi tiến trình đang thoát.

### 7.7 Goroutine leak

Goroutine leak = goroutine **chặn mãi**, không bao giờ kết thúc, giữ stack và mọi thứ nó tham chiếu. Leak kinh điển:

```go
func leak() error {
	ch := make(chan result) // FIX: make(chan result, 1)
	go func() { ch <- slowCall() }()
	select {
	case r := <-ch:
		return r.err
	case <-time.After(time.Second):
		return errTimeout // goroutine kia kẹt mãi ở `ch <-` vì không còn ai nhận
	}
}
```

Sửa: buffer 1 để lệnh gửi luôn hoàn tất dù không ai nhận; hoặc truyền ctx vào `slowCall` và gửi trong select với `ctx.Done()`.

Các nguồn leak khác: quên `cancel()` của context; đọc từ channel mà producer không bao giờ close; `resp.Body` không đóng (goroutine của transport); goroutine chờ mutex/cond không bao giờ được đánh thức.

Phát hiện:

1. **pprof goroutine profile** (`/debug/pprof/goroutine?debug=2`): in stack mọi goroutine. Số goroutine tăng mãi theo thời gian là dấu hiệu leak.
2. **Goroutine leak profile**: experiment ở 1.26 (`GOEXPERIMENT=goroutineleakprofile`), **GA ở 1.27** tại `/debug/pprof/goroutineleak`. Dùng khả năng **GC với tới** (reachability) để tìm goroutine chặn trên channel, `sync.Mutex`, `sync.Cond` mà không còn ai có thể đánh thức. Có thể **bỏ sót** leak mà đối tượng chặn được giữ qua biến toàn cục.
3. **`go.uber.org/goleak`** trong test: kiểm cuối test không còn goroutine lạ (API cụ thể chưa kiểm lại trong notes).
4. Metric `runtime.NumGoroutine()` / `/sched/goroutines` trên dashboard.

**Trong dự án:** các chỗ chủ động chống leak: proxy đặt `mirrorTimeout` 10s cho goroutine mirror, để một Go service treo không giữ goroutine vô hạn ([proxy.go](../../internal/proxy/proxy.go) dòng 544–545); mq.go đóng connection vừa dial xong nếu `Close()` đã chạy giữa chừng (dòng 147–155); `NotifyClose` dùng channel buffer 1. Dự án chưa có pprof hay goleak; chưa có test kiểm số goroutine.

**Đối chiếu với TypeScript/PHP:** Node có khái niệm tương tự là Promise không bao giờ resolve, listener không gỡ, timer không clear, làm process không thoát hoặc rò bộ nhớ. PHP-FPM gần như không có vì mọi thứ chết khi request kết thúc (share-nothing); vấn đề này chỉ xuất hiện ở PHP long-running (Swoole, RoadRunner).

### Câu hỏi nhanh tự kiểm

1. Gửi vào channel đã close thì sao? Nhận thì sao?
2. Ai nên close channel?
3. select có nhiều nhánh sẵn sàng thì chọn nhánh nào?
4. Vì sao goroutine trong `leak()` kẹt, và sửa thế nào?
5. Go 1.27 có công cụ gì mới để tìm goroutine leak?

<details>
<summary>Đáp án</summary>

1. Gửi panic; nhận trả ngay zero value với `ok=false`.
2. Bên gửi, khi chắc không còn ai gửi. Nhiều bên gửi thì chờ tất cả (WaitGroup) rồi một goroutine close.
3. Ngẫu nhiên đều.
4. Channel unbuffered, caller đã return sau timeout nên không còn ai nhận. Sửa bằng buffer 1 hoặc gửi trong select với ctx.
5. Profile `goroutineleak` GA tại `/debug/pprof/goroutineleak`, dựa trên khả năng GC với tới, có thể bỏ sót.
</details>

Nguồn: https://go.dev/src/runtime/chan.go, https://go.dev/ref/spec#Close, https://go.dev/ref/spec#Select_statements, https://go.dev/src/runtime/select.go, https://go.dev/ref/mem, https://go.dev/doc/go1.23, https://go.dev/doc/go1.26, https://go.dev/doc/go1.27, https://go.dev/src/runtime/pprof/pprof.go, https://go.dev/blog/pipelines, https://pkg.go.dev/golang.org/x/sync/errgroup

---

## 8. sync và sync/atomic

### 8.1 Mutex: normal mode và starvation mode

`sync.Mutex` bảo vệ một vùng găng (critical section). Zero value là mutex chưa khoá, dùng được ngay. **Không copy mutex sau khi dùng** (vet `copylocks`).

Cơ chế công bằng (comment trong `internal/sync/mutex.go`, 1.27.5):

- **Normal mode:** các goroutine chờ xếp hàng FIFO, nhưng goroutine vừa được đánh thức **không** sở hữu mutex ngay mà phải **tranh** với các goroutine mới đến (đang chạy trên CPU, có lợi thế). Thông lượng cao nhưng không công bằng.
- Nếu một goroutine chờ quá **1ms** (`starvationThresholdNs = 1e6`), mutex chuyển sang **starvation mode**: quyền sở hữu được **trao thẳng** từ người unlock cho người đứng đầu hàng; goroutine mới đến không tranh mà xếp cuối hàng.
- Quay về normal khi người chờ được trao là người cuối hàng, hoặc đã chờ dưới 1ms.

Ý nghĩa: normal mode cho hiệu năng; starvation mode chặn đuôi latency xấu (một goroutine bị bỏ đói mãi).

```go
type Cache struct {
	mu sync.Mutex
	m  map[string]string
}

func (c *Cache) Get(k string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok
}
```

Quy tắc dùng: giữ khoá **ngắn**, không làm I/O mạng trong khoá. [mq.go](../../internal/platform/mq/mq.go) dòng 43 ghi rõ `mu sync.Mutex // bảo vệ conn — chỉ tráo con trỏ, không phải network I/O`: `dial()` gọi mạng **ngoài** khoá, chỉ khoá để gán `m.conn = conn`.

### 8.2 RWMutex

`sync.RWMutex` cho phép nhiều reader cùng lúc (`RLock`) hoặc một writer (`Lock`). Hợp khi đọc nhiều hơn ghi rất nhiều. Hai bẫy:

1. **Cấm RLock đệ quy** (doc: "this prohibits recursive read-locking"): nếu goroutine A giữ RLock, rồi một writer B gọi Lock (chờ), thì RLock **mới** bị chặn để writer không đói. Nếu A gọi RLock lần nữa (lồng) thì A chờ B, B chờ A: deadlock.
2. RWMutex có chi phí cao hơn Mutex; tranh chấp thấp hoặc vùng găng ngắn thì Mutex thường đủ, đo trước khi đổi.

### 8.3 Once, OnceFunc, OnceValue

```go
var (
	once sync.Once
	cfg  *Config
)

func Get() *Config {
	once.Do(func() { cfg = load() })
	return cfg
}

// Go 1.21: gọn hơn
var getCfg = sync.OnceValue(func() *Config { return load() })
```

Memory model bảo đảm: lần gọi `f()` hoàn tất **trước** mọi lần `once.Do(f)` trả về, nên mọi goroutine thấy `cfg` đã khởi tạo đầy đủ. Đây là cách đúng thay cho "double-checked locking" tự viết (sai theo memory model, mục 10).

**Trong dự án:** `stopOnce sync.Once` trong mq.go chống `close(stop)` hai lần.

### 8.4 WaitGroup: quy tắc và câu chuyện `boDemViec`

`sync.WaitGroup` đếm số việc đang chạy: `Add(n)`, `Done()` (= `Add(-1)`), `Wait()` chặn tới khi bộ đếm về 0. Từ Go 1.25 có `wg.Go(f)`: tự `Add(1)`, chạy `f` trong goroutine mới, `Done()` khi xong.

```go
var wg sync.WaitGroup
for _, u := range urls {
	wg.Go(func() { fetch(u) }) // Go 1.25+
}
wg.Wait()

// Cách cũ, vẫn đúng:
for _, u := range urls {
	wg.Add(1) // PHẢI gọi trước khi go, ở goroutine cha
	go func() {
		defer wg.Done()
		fetch(u)
	}()
}
wg.Wait()
```

Các luật (doc `sync/waitgroup.go`, 1.27.5):

1. "Calls with a positive delta that occur when the counter is zero **must happen before a Wait**." Nghĩa là `Add` từ 0 phải xảy ra trước `Wait`. Đặt `wg.Add(1)` **bên trong** goroutine con là bug: `Wait` có thể chạy trước khi goroutine kịp Add, thấy 0 và trả về sớm. Vet `waitgroup` (1.25) bắt lỗi đặt sai chỗ này.
2. Tái dùng WaitGroup: các lần Add mới phải xảy ra **sau khi mọi Wait cũ đã trả về**. Nếu không, runtime có thể panic `sync: WaitGroup is reused before previous Wait has returned` (chuỗi có trong mã nguồn 1.27.5, dòng 213).
3. Bộ đếm âm panic `sync: negative WaitGroup counter`.
4. Không truyền WaitGroup theo giá trị (copy); truyền con trỏ hoặc để trong struct dùng pointer receiver.
5. Với `wg.Go`: hàm `f` "must not panic". Nếu f panic, cài đặt **không** gọi Done mà để panic lan ra, tránh trường hợp Wait trả về rồi process thoát trước khi kịp in panic.

**Câu chuyện thật trong dự án: vì sao tự viết `boDemViec` thay WaitGroup.**

Bối cảnh: mỗi request tìm kiếm ghi một dòng `search_log` **nền** (không bắt người dùng chờ). Khi shutdown, pha 2 (drain, 20s) phải chờ các lần ghi đang bay xong. Vấn đề: **trong lúc pha 2 đang chờ, các request còn đang bay vẫn có thể gọi `ghi()`, tức là thêm việc mới**.

Với WaitGroup, kịch bản này vi phạm luật 1 và 2: bộ đếm có thể về 0 (Wait sắp trả về), rồi một request gọi `Add(1)` từ 0 trong khi `Wait` cũ chưa trả về. Kết quả là race theo memory model và có thể panic "WaitGroup is reused before previous Wait has returned". `wg.Go` của 1.25 cũng không giải quyết được vì nó chỉ là `Add(1)` + goroutine + `Done()`, cùng luật.

Lời giải tự viết ([search_log.go](../../internal/search/search_log.go) dòng 114–168):

```go
type boDemViec struct {
	mu  sync.Mutex
	n   int
	het chan struct{} // đóng khi n về 0; tạo mới mỗi lần n rời 0
}

func (b *boDemViec) them() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n == 0 {
		b.het = make(chan struct{}) // "thế hệ" mới
	}
	b.n++
}

func (b *boDemViec) xong() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n--
	if b.n == 0 {
		close(b.het) // broadcast: mọi người đang chờ thế hệ này đều thức
	}
}

func (b *boDemViec) cho(ctx context.Context) error {
	for {
		b.mu.Lock()
		n, het := b.n, b.het
		b.mu.Unlock()
		if n == 0 {
			return nil
		}
		select {
		case <-het: // thế hệ này về 0; quay lại đầu vòng kiểm xem có thế hệ mới không
		case <-ctx.Done():
			b.mu.Lock()
			n = b.n
			b.mu.Unlock()
			if n == 0 {
				return nil // het và ctx xong cùng lúc, select chọn nhánh ctx
			}
			return fmt.Errorf("search_log: còn %d lần ghi chưa xong: %w", n, ctx.Err())
		}
	}
}
```

Giải thích từng ý (đây là đoạn nên kể khi phỏng vấn):

1. **Mutex + counter** thay cho bộ đếm atomic của WaitGroup: thêm việc lúc nào cũng hợp lệ, kể cả khi có người đang chờ.
2. **Channel `het` theo "thế hệ"**: mỗi lần `n` rời 0 thì tạo channel mới; khi `n` về 0 thì close channel đó. Close là broadcast nên bao nhiêu người chờ cũng được đánh thức.
3. **Vòng lặp trong `cho`**: thức dậy vì `het` đóng không có nghĩa là xong, vì có thể đã có việc mới thêm vào (thế hệ mới). Nên quay lại đầu vòng, đọc lại `n` và `het` mới dưới khoá.
4. **Chờ có hạn bằng ctx**: pha 2 có budget 20s; hết hạn thì trả lỗi bọc `ctx.Err()` kèm số việc còn lại.
5. **Xử lý select ngẫu nhiên**: khi `het` đóng đúng lúc ctx hết hạn, select có thể chọn nhánh ctx; đọc lại `n` để không báo lỗi giả.
6. **Zero value dùng được ngay**: `n = 0`, `het = nil`; `cho` thấy `n == 0` trả nil luôn, không đụng tới `het` nil.

Nguồn bối cảnh: comment dòng 114–119 trích nguyên văn luật của WaitGroup. `internal/platform/audit/audit.go` (dòng 206 trở đi) có một bộ đếm cùng kiểu cho ghi audit nền. Hai bộ ghi này được đăng ký chờ ở pha 2 qua `routerDeps.ChoPha2` ([cmd/api/wire.go](../../cmd/api/wire.go)).

Ngược lại, chỗ nào **không** có việc thêm vào lúc đang chờ thì dự án dùng WaitGroup bình thường: `runPhase` của shutdown (mọi hook được `Add` trước khi `Wait`), goroutine mirror của proxy (`p.wg.Add(1)` trước `go`, `Wait` trong `Shutdown`).

### 8.5 Cond

`sync.Cond` cho phép nhiều goroutine chờ một **điều kiện** gắn với một mutex, và được đánh thức bằng `Signal` (một) hoặc `Broadcast` (tất cả). Mẫu chuẩn: luôn chờ trong vòng `for` vì thức dậy không bảo đảm điều kiện đã đúng.

```go
type Queue struct {
	mu    sync.Mutex
	cond  *sync.Cond
	items []int
}

func NewQueue() *Queue {
	q := &Queue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *Queue) Put(v int) {
	q.mu.Lock()
	q.items = append(q.items, v)
	q.mu.Unlock()
	q.cond.Signal()
}

func (q *Queue) Take() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 {
		q.cond.Wait() // nhả mu khi chờ, lấy lại mu khi thức
	}
	v := q.items[0]
	q.items = q.items[1:]
	return v
}
```

Thực tế ít dùng vì Cond không kết hợp được với `select`/context (không chờ có hạn được). Thường thay bằng channel; `boDemViec` chính là "Broadcast bằng close channel" để chờ được cùng `ctx.Done()`.

### 8.6 Pool

`sync.Pool` là **cache tạm** các object đã cấp phát để dùng lại, giảm áp lực GC. Doc nhấn mạnh: "Any item stored in the Pool may be removed automatically at any time without notification". Vì vậy chỉ để thứ có thể tạo lại (buffer), không để thứ có trạng thái quan trọng (kết nối DB).

```go
var bufPool = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

func render(v any) []byte {
	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset() // PHẢI reset, object lấy ra có thể còn dữ liệu cũ
	defer bufPool.Put(buf)
	_ = json.NewEncoder(buf).Encode(v)
	return bytes.Clone(buf.Bytes()) // copy ra trước khi trả buf về pool
}
```

Bẫy: trả `buf.Bytes()` ra ngoài rồi `Put` buf lại pool ⇒ người khác lấy buf và ghi đè dữ liệu bạn đang dùng (một dạng aliasing). Dự án hiện không dùng `sync.Pool` trong code chạy (chưa có số đo cho thấy cần).

### 8.7 sync.Map

Doc: "The Map type is specialized. Most code should use a plain Go map instead, with separate locking". Tối ưu cho hai kịch bản: (1) key ghi một lần, đọc nhiều lần (cache chỉ lớn lên); (2) nhiều goroutine đọc/ghi trên **các tập key rời nhau**. Ngoài hai kịch bản đó, `map` + `Mutex`/`RWMutex` thường tốt hơn và có kiểu rõ ràng (sync.Map dùng `any`). Không copy sau khi dùng.

### 8.8 sync/atomic

Thao tác atomic trên một word, không khoá. Memory model: mọi thao tác atomic hành xử như thể được thực hiện theo một **thứ tự tuần tự nhất quán** (sequentially consistent), nên atomic cũng tạo quan hệ happens-before.

Nên dùng các **kiểu** atomic: `atomic.Int64`, `atomic.Bool`, `atomic.Pointer[T]`, `atomic.Value`. Go 1.27 thêm modernizer `atomictypes` của `go fix` để chuyển code cũ (`atomic.AddInt64(&x, 1)`) sang các kiểu này. Kiểu atomic không thể bị đọc/ghi nhầm bằng thao tác thường.

```go
var hits atomic.Int64
hits.Add(1)
n := hits.Load()

var ready atomic.Bool
ready.Store(true)
```

**Trong dự án:**

- `connected atomic.Bool` ([mq.go](../../internal/platform/mq/mq.go) dòng 46): goroutine `supervise` ghi, handler `/health/ready` đọc O(1), không khoá, không round-trip broker.
- `atomic.Bool` khác: [readiness.go](../../internal/platform/lifecycle/readiness.go) dòng 7 (cờ sẵn sàng, pha 1 shutdown lật về not ready), [txhan.go](../../internal/platform/pg/txhan.go) dòng 64–65 (`toiHan`, `hetHan` của transaction có hạn), `internal/platform/es/es.go` dòng 163.

### 8.9 atomic.Pointer cho hot-reload routes.yaml khi SIGHUP

Đây là ví dụ đẹp nhất của atomic trong dự án. Shadow proxy định tuyến mỗi request theo bảng route (mode `nest`/`shadow`/`go`). Cutover và rollback một route = sửa một dòng `routes.yaml` rồi gửi SIGHUP, **không restart**.

[internal/proxy/routes.go](../../internal/proxy/routes.go) dòng 88–125:

```go
// Table nắm giữ bảng route hiện hành. Reload thay toàn bộ bảng bằng một
// thao tác atomic.Pointer.Store — không có khoảng hở nào mà request đọc
// được một bảng nửa-vời, và không cần khóa (mutex) trên đường hot-path của
// Match().
type Table struct{ rules atomic.Pointer[[]rule] }

func (t *Table) Reload(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	rules, err := parseRules(raw)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	t.rules.Store(&rules)
	return nil
}
```

Và `signal.Notify(hup, syscall.SIGHUP)` ở [cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go) dòng 86.

Vì sao thiết kế này đúng:

1. **Copy-on-write**: không bao giờ sửa bảng đang dùng; dựng bảng mới hoàn chỉnh rồi tráo con trỏ một phát. Request đang chạy giữ con trỏ bảng cũ vẫn đọc nhất quán; request mới thấy bảng mới. Không có trạng thái nửa vời.
2. **Validate trước, Store sau**: YAML hỏng hay mode sai thì return lỗi, bảng cũ tiếp tục chạy. Không bao giờ có "proxy mất bảng route" vì một lỗi gõ.
3. **Hot path không khoá**: `Match()` chỉ `Load()` con trỏ (một thao tác atomic), rẻ hơn RLock ở mỗi request.
4. Bảng cũ được GC thu khi không còn request nào tham chiếu.

Cách làm bằng `RWMutex` vẫn đúng, nhưng mọi request phải RLock, và phải cẩn thận để không sửa từng phần bảng trong lúc giữ Lock.

### 8.10 Mutex hay channel?

Châm ngôn Effective Go: "Do not communicate by sharing memory; instead, share memory by communicating." Nhưng không có nghĩa là luôn dùng channel. Hướng dẫn thực hành:

| Tình huống | Chọn |
|---|---|
| Bảo vệ state dùng chung (map cache, struct cấu hình) | `Mutex` / `RWMutex` |
| Một bộ đếm, một cờ | `atomic` |
| Cấu hình đọc nhiều, thay nguyên khối | `atomic.Pointer` |
| Chuyển **quyền sở hữu** dữ liệu giữa goroutine (job, kết quả) | channel |
| Báo tín hiệu, huỷ, broadcast "xong rồi" | close channel / context |
| Giới hạn song song | buffered channel làm semaphore, `errgroup.SetLimit` |
| Chờ nhóm goroutine | `WaitGroup` (+ select với ctx nếu cần hạn) |

Câu hỏi bẫy: "Counter thì dùng mutex hay channel?" Trả lời: atomic hoặc mutex. Dùng channel cho một counter là thêm goroutine và chi phí không cần thiết.

### Câu hỏi nhanh tự kiểm

1. Khi nào Mutex chuyển sang starvation mode? Khác normal ở đâu?
2. Đặt `wg.Add(1)` trong goroutine con sai ở đâu?
3. Vì sao dự án không dùng WaitGroup cho bộ ghi search_log?
4. `atomic.Pointer` giúp gì cho reload routes.yaml?
5. Vì sao không được để kết nối DB trong `sync.Pool`?

<details>
<summary>Đáp án</summary>

1. Khi một waiter chờ quá 1ms. Starvation mode trao thẳng quyền sở hữu cho người đầu hàng, người mới đến xếp cuối.
2. Wait có thể chạy trước khi Add kịp xảy ra, thấy 0 và trả về sớm; vi phạm luật "Add từ 0 phải trước Wait".
3. Vì trong lúc pha 2 đang Wait, request đang bay vẫn thêm việc mới (Add từ 0 trong lúc Wait cũ chưa trả về), WaitGroup cấm và có thể panic. `boDemViec` dùng mutex + counter + channel theo thế hệ.
4. Dựng và validate bảng mới, rồi tráo con trỏ một phát: không có bảng nửa vời, lỗi thì giữ bảng cũ, hot path không khoá.
5. Pool có thể xoá item bất cứ lúc nào không báo; chỉ dành cho object tạm tạo lại được.
</details>

Nguồn: https://go.dev/src/internal/sync/mutex.go, https://go.dev/src/sync/rwmutex.go, https://go.dev/src/sync/waitgroup.go, https://go.dev/src/sync/pool.go, https://go.dev/src/sync/map.go, https://go.dev/ref/mem, https://go.dev/doc/go1.21, https://go.dev/doc/go1.25, https://go.dev/doc/go1.27, https://go.dev/doc/articles/race_detector, https://go.dev/doc/effective_go#concurrency

---

## 9. context

### 9.1 context để làm gì

`context.Context` mang ba thứ qua ranh giới API và goroutine: **hạn chót** (deadline), **tín hiệu huỷ**, và **giá trị theo phạm vi request** (request-scoped values như correlation id, user đã xác thực).

Context tạo thành **cây**: mỗi context con được tạo từ một cha. **Huỷ lan từ cha xuống con, không lan ngược lên.**

```
context.Background()
└── r.Context()                    (net/http tạo, huỷ khi client ngắt hoặc handler trả về)
    ├── WithValue(correlationID)
    │   └── WithTimeout(5s)        (gọi DB)
    └── WithoutCancel(...)         (tách khỏi huỷ của cha, giữ value)
        └── WithTimeout(han)       (việc nền có trần thời gian)
```

### 9.2 Các hàm tạo context

```go
ctx, cancel := context.WithCancel(parent)
defer cancel()

ctx, cancel := context.WithTimeout(parent, 2*time.Second)   // = WithDeadline(now+2s)
defer cancel()

ctx, cancel := context.WithDeadline(parent, t)
defer cancel()

// Go 1.20/1.21: kèm nguyên nhân
ctx, cancel := context.WithCancelCause(parent)
cancel(errors.New("upstream gãy"))
fmt.Println(ctx.Err(), context.Cause(ctx)) // context canceled, upstream gãy

ctx, cancel = context.WithTimeoutCause(parent, time.Second, errSlowDB)

// Go 1.21: tách khỏi huỷ của cha, vẫn giữ value
bg := context.WithoutCancel(r.Context())

// Go 1.21: chạy callback khi ctx bị huỷ
stop := context.AfterFunc(ctx, func() { conn.Close() })
defer stop()

ctx = context.WithValue(ctx, ctxKey{}, "abc")
```

Hàm nhận ctx phải tôn trọng nó: trong vòng lặp hoặc khi chờ, kiểm `ctx.Done()`; gọi driver thì truyền ctx xuống (pgx, go-redis, `http.NewRequestWithContext` đều nhận ctx).

```go
func waitReady(ctx context.Context, check func() bool) error {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		if check() {
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-t.C:
		}
	}
}
```

Go 1.26: `signal.NotifyContext` huỷ bằng `CancelCauseFunc` và ghi signal nhận được vào cause.

### 9.3 Quy tắc (theo doc package context)

1. ctx là **tham số đầu tiên**, tên `ctx`.
2. "Do not store Contexts inside a struct type; instead, pass a Context explicitly."
3. Không truyền `nil`; chưa biết dùng gì thì `context.TODO()`.
4. **Luôn `defer cancel()`**: không gọi thì timer và tài nguyên của context con giữ tới khi cha bị huỷ. Vet `lostcancel` bắt lỗi này.
5. "Use context Values only for request-scoped data that transits processes and APIs, not for passing optional parameters." Key nên là kiểu không export (`type ctxKey struct{}`) để không đụng key package khác.
6. Cùng một ctx truyền được cho nhiều goroutine, an toàn đồng thời.

### 9.4 Trong dự án

**`WithoutCancel` + `WithTimeout` cho việc nền** ([search_log.go](../../internal/search/search_log.go) dòng 102):

```go
ctxGhi, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.han)
defer cancel()
```

Vì sao cả hai:

- `WithoutCancel`: request tìm kiếm đã trả response, `r.Context()` bị huỷ ngay khi handler return. Nếu dùng thẳng ctx đó, INSERT search_log sẽ bị huỷ giữa chừng. `WithoutCancel` tách khỏi huỷ nhưng **giữ value** (correlation id cho log).
- `WithTimeout(han)`: tách khỏi huỷ thì mất luôn trần thời gian; DB treo sẽ giữ goroutine vô hạn. Bọc thêm timeout để luôn có trần.

Cùng mẫu ở `internal/platform/audit/audit.go` dòng 154 (ghi audit nền).

**`WithoutCancel` cho route ghi** ([internal/platform/guard/guard.go](../../internal/platform/guard/guard.go) dòng 202–206): middleware `KhongHuyCtx` chạy handler dưới `context.WithoutCancel(r.Context())`, để client ngắt giữa chừng không huỷ transaction đã mở. Lý do là **parity với Node**: Express không theo dõi client ngắt, nên Nest vẫn chạy xong việc ghi; nếu Go huỷ giữa chừng thì hai backend cho kết quả DB khác nhau. Thay vào đó, hạn của transaction được đặt riêng (`pg.HanTxTheoEnv`, `TxHan`). Token bucket Lua cũng chạy dưới `WithoutCancel` (`internal/platform/ratelimit/tokenbucket.go` dòng 159).

**Tách context boot và context vòng đời** ([cmd/api/main.go](../../cmd/api/main.go) dòng 49–53 và 135–139): `ctx` boot có `WithTimeout(bootTimeout=30s)`; `sigCtx` từ `signal.NotifyContext(context.Background(), SIGTERM, SIGINT)` **cố ý không** kế thừa ctx boot. Comment giải thích: nếu kế thừa, đúng 30 giây sau khi boot xong `sigCtx` tự Done, tiến trình tưởng nhận SIGTERM và tự tắt. Đây là bẫy thật của cây context: con kế thừa deadline của cha.

**Mỗi pha shutdown một ctx có budget** ([shutdown.go](../../internal/platform/lifecycle/shutdown.go) dòng 60): `context.WithTimeout(parent, budget)` với budget 2s, 20s, 5s; hook nhận ctx này, ví dụ `srv.Shutdown(c)` trả lỗi khi hết hạn.

**Lỗi mirror theo ctx của từng lần gọi** ([proxy.go](../../internal/proxy/proxy.go) dòng 544–545): proxy cất con trỏ `&loi` vào context (`context.WithValue(context.Background(), loiMirrorKey{}, &loi)`) thay vì một field dùng chung của struct, để các goroutine mirror song song không ghi đè lỗi của nhau.

**Đối chiếu với TypeScript/PHP:** Node không có cơ chế huỷ chuẩn xuyên suốt; `AbortController`/`AbortSignal` phải tự truyền và không phải thư viện nào cũng nhận. NestJS dùng `AsyncLocalStorage` cho request context (spec dự án ánh xạ `CorrelationIdMiddleware` → `context.Context`). PHP-FPM không cần huỷ vì request chết là xong; `max_execution_time` là trần thô. Trong Go, mọi driver đều nhận ctx, nên timeout và huỷ lan được tới tận câu SQL.

### Câu hỏi nhanh tự kiểm

1. Huỷ context cha thì con thế nào? Huỷ con thì cha thế nào?
2. Vì sao không lưu ctx trong struct?
3. `WithoutCancel` để làm gì, và vì sao dự án luôn bọc thêm `WithTimeout`?
4. Vì sao `sigCtx` trong main.go không kế thừa ctx boot?

<details>
<summary>Đáp án</summary>

1. Cha huỷ thì mọi con bị huỷ; con huỷ không ảnh hưởng cha.
2. ctx gắn với một lời gọi/request; lưu trong struct làm vòng đời lẫn lộn, dễ dùng ctx đã huỷ hoặc quên huỷ.
3. Cho việc phải sống sau khi request kết thúc (ghi log/audit), giữ value nhưng không bị huỷ theo request. Bọc `WithTimeout` để vẫn có trần thời gian, tránh goroutine treo vô hạn.
4. Vì con kế thừa deadline của cha: 30s sau boot `sigCtx` sẽ tự Done như nhận SIGTERM giả.
</details>

Nguồn: https://go.dev/src/context/context.go, https://pkg.go.dev/context, https://go.dev/doc/go1.21, https://go.dev/doc/go1.26, https://go.dev/blog/context

---

## 10. Memory model và data race

### 10.1 Data race là gì

**Data race**: hai goroutine truy cập cùng một vị trí bộ nhớ đồng thời, ít nhất một là ghi, và không có đồng bộ (không phải atomic, không có happens-before giữa chúng).

Go memory model (bản 06/06/2022) cam kết **DRF-SC**: chương trình không có data race thì chạy như thể tuần tự nhất quán. Có race thì không có cam kết gì mạnh: đặc biệt race trên **cấu trúc nhiều word** (interface, slice, map, string) "can in turn lead to arbitrary memory corruption", tức không chỉ đọc ra giá trị cũ mà có thể hỏng bộ nhớ. Ví dụ: một goroutine đọc interface trong khi goroutine khác ghi, có thể đọc được `tab` của giá trị mới với `data` của giá trị cũ.

### 10.2 Happens-before: các cạnh đồng bộ

Những thứ tạo quan hệ "xảy ra trước" (synchronized before):

- Câu lệnh `go f()` xảy ra trước khi `f` bắt đầu.
- Gửi vào channel xảy ra trước khi lần nhận tương ứng hoàn tất.
- Với channel unbuffered, nhận xảy ra trước khi gửi hoàn tất.
- Lần nhận thứ k từ channel sức chứa C xảy ra trước khi lần gửi thứ k+C hoàn tất.
- `close(ch)` xảy ra trước lần nhận trả zero value do đóng.
- `Unlock` lần n xảy ra trước `Lock` lần n+1.
- `f()` trong `once.Do(f)` hoàn tất trước mọi `once.Do` trả về.
- Thao tác atomic: tuần tự nhất quán.

Không có cạnh nào ở trên thì **không có bảo đảm** goroutine kia thấy giá trị bạn ghi.

### 10.3 Ví dụ race

**Biến đếm** (đã chạy thử với `-race`):

```go
package main

import (
	"fmt"
	"sync"
)

func main() {
	var wg sync.WaitGroup
	n := 0
	for range 2 {
		wg.Go(func() { n++ }) // hai goroutine cùng đọc-sửa-ghi n
	}
	wg.Wait()
	fmt.Println(n)
}
```

Output thật của `go run -race .` (rút gọn):

```
==================
WARNING: DATA RACE
Read at 0x00c000018148 by goroutine 9:
  main.main.func1()
      /tmp/gosnip/d/main.go:12 +0x2e

Previous write at 0x00c000018148 by goroutine 8:
  main.main.func1()
      /tmp/gosnip/d/main.go:12 +0x44

Goroutine 9 (running) created at:
  sync.(*WaitGroup).Go()
      /usr/local/go1.27.5/src/sync/waitgroup.go:238 +0x72
...
==================
2
Found 1 data race(s)
exit status 66
```

Lưu ý: chương trình vẫn in `2` (đúng tình cờ), nhưng race detector vẫn bắt. Exit code 66 là mặc định của race detector. Sửa: `atomic.Int64` hoặc mutex.

**Busy-wait trên cờ** (memory model nêu là sai, có thể không bao giờ kết thúc):

```go
var done bool
var msg string

go func() {
	msg = "hello"
	done = true
}()
for !done { } // compiler được phép đưa việc đọc done ra ngoài vòng: lặp mãi
fmt.Println(msg) // kể cả thoát vòng, cũng không bảo đảm thấy "hello"
```

Sửa: `done` là `atomic.Bool`, hoặc dùng channel `close(doneCh)`.

**Double-checked locking tự viết** cũng sai theo memory model (đọc con trỏ không đồng bộ có thể thấy con trỏ mới trước khi thấy nội dung đã khởi tạo). Dùng `sync.Once`/`OnceValue`.

**Map toàn cục không khoá**, **biến vòng lặp bị closure bắt** (trước 1.22), **int64 không bảo vệ** là ba ví dụ race điển hình trong bài viết chính thức về race detector.

Châm ngôn của memory model: "Don't be clever." Đừng tự suy luận về thứ tự bộ nhớ; dùng channel, mutex, atomic.

### 10.4 Race detector

- Bật bằng `go test -race`, `go run -race`, `go build -race`. Dựa trên ThreadSanitizer (TSan).
- **Chỉ bắt race thực sự xảy ra lúc chạy** ("only finds races that happen at runtime"). Code path không chạy thì không bắt. Vì vậy test phải tạo được tình huống đồng thời.
- Chi phí: **bộ nhớ 5–10x, thời gian 2–20x**. Mỗi defer/recover tốn thêm 8 byte tới khi goroutine thoát.
- Cần **cgo** và trình biên dịch C (trừ Darwin); chỉ chạy trên các nền tảng được hỗ trợ (linux/amd64, arm64...).
- Tuỳ chọn qua biến `GORACE`: `halt_on_error`, `history_size`, `exitcode` (mặc định 66).
- Output in hai stack (truy cập hiện tại và truy cập trước đó) cùng nơi tạo goroutine.

### 10.5 Trong dự án

- **CI và Makefile không chạy `-race`.** `make test` là `go test ./... -short` ([Makefile](../../Makefile) dòng 11), integration là `go test ... -v -count=1`, fuzz 30s ([ci.yml](../../.github/workflows/ci.yml) dòng 46). Không có cờ `-race` ở đâu.
- Code có ý thức về race: comment ở [mq.go](../../internal/platform/mq/mq.go) dòng 17–23 giải thích vì sao `reconnectInterval` là field chứ không phải biến toàn cục: một goroutine `supervise()` còn sót từ test trước có thể đọc biến đó đúng lúc test sau ghi đè, gây data race giữa các test không liên quan. Proxy dùng `math/rand/v2` vì an toàn khi nhiều goroutine gọi (dòng 128).
- **Đã chạy thử local** (19/12/2026, toolchain 1.27.5, không sửa repo): `go test -race -short` trên `./internal/...` và `./cmd/...` **không báo race nào**; mọi package pass trừ 3 test của `internal/platform/httpx` fail vì khác biệt toolchain 1.27 ở `json.Marshal` (mục 1.2), không liên quan race. Lưu ý `-short` bỏ qua integration test (cần PG/Redis thật), nên đây chưa phải bằng chứng đầy đủ.

**Đề xuất cụ thể khi phỏng vấn** (nói như một cải tiến em sẽ làm):

1. Thêm `go test -race -short ./...` vào job unit của CI (chạy chậm hơn 2–20x nhưng bộ unit hiện tại nhanh).
2. Chạy integration test với `-race` ít nhất mỗi đêm, vì các ca đồng thời thật (pool, Redis, goroutine nền) nằm ở đó.
3. Cân nhắc một bản canary build `-race` chạy dưới tải shadow (proxy mirror đã có sẵn traffic thật) để bắt race chỉ lộ dưới tải; nhớ chi phí bộ nhớ 5–10x.

Khi được hỏi "dự án có race không", trả lời trung thực: "CI chưa chạy `-race`; em đã chạy thử local bộ unit với `-race` thì sạch, nhưng integration chưa chạy với `-race` nên em chưa khẳng định được. Đó là việc đầu tiên em muốn bổ sung."

### Câu hỏi nhanh tự kiểm

1. Định nghĩa data race?
2. Race trên interface nguy hiểm hơn race trên int ở đâu?
3. Race detector có bắt được race ở code path test không chạy tới không?
4. Chi phí của `-race`?
5. Vòng `for !done {}` với `done bool` thường sai vì sao?

<details>
<summary>Đáp án</summary>

1. Hai truy cập đồng thời cùng vị trí, ít nhất một ghi, không đồng bộ (không atomic, không happens-before).
2. Interface là hai word, race có thể cho tổ hợp tab/data không khớp, hỏng bộ nhớ tuỳ ý.
3. Không, chỉ bắt race xảy ra lúc chạy.
4. Bộ nhớ 5–10x, thời gian 2–20x, cần cgo.
5. Không có happens-before; compiler được phép đưa việc đọc ra ngoài vòng, vòng có thể không bao giờ dừng, và không bảo đảm thấy dữ liệu ghi trước `done = true`.
</details>

Nguồn: https://go.dev/ref/mem, https://go.dev/doc/articles/race_detector, https://go.dev/blog/race-detector

---

## 11. Bộ nhớ: stack, heap, escape analysis, GC

### 11.1 Stack và heap

- **Stack** của mỗi goroutine: cấp/giải phóng gần như miễn phí (dịch con trỏ stack khi vào/ra hàm), không cần GC.
- **Heap**: dùng chung, cấp phát tốn hơn, và phải được **GC** dọn.

Go **không** cho lập trình viên chọn (không có `new` nghĩa là heap như C++/Java). **Compiler quyết định** bằng **escape analysis**: biến nào có thể sống lâu hơn hàm tạo ra nó, hoặc compiler không chứng minh được kích thước/vòng đời, thì "escape" lên heap.

### 11.2 Escape analysis với `-gcflags=-m`

File thử (đã chạy):

```go
package esc

import "fmt"

type User struct {
	ID   int
	Name string
}

func newUserPtr(id int) *User {
	u := User{ID: id, Name: "a"}
	return &u // trả con trỏ tới biến cục bộ
}

func newUserVal(id int) User {
	u := User{ID: id, Name: "a"}
	return u // trả giá trị (copy)
}

func sum(n int) int {
	buf := make([]int, 0, 8) // kích thước biết lúc biên dịch, không thoát hàm
	for i := 0; i < n; i++ {
		buf = append(buf, i)
	}
	t := 0
	for _, v := range buf {
		t += v
	}
	return t
}

func dynamic(n int) []int {
	return make([]int, n) // kích thước chỉ biết lúc chạy, và trả ra ngoài
}

func printIt(x int) {
	fmt.Println(x) // x bị đưa vào interface (any)
}
```

Output thật của `go build -gcflags=-m .` (go1.27.5):

```
./esc.go:10:6: can inline newUserPtr
./esc.go:15:6: can inline newUserVal
./esc.go:20:6: can inline sum
./esc.go:32:6: can inline dynamic
./esc.go:36:6: can inline printIt
./esc.go:37:13: inlining call to fmt.Println
./esc.go:11:2: moved to heap: u
./esc.go:21:13: make([]int, 0, 8) does not escape
./esc.go:23:15: append does not escape
./esc.go:33:13: make([]int, n) escapes to heap
./esc.go:37:13: ... argument does not escape
./esc.go:37:14: x escapes to heap
```

Đọc kết quả:

- `moved to heap: u`: trả `&u` nên `u` phải sống sau khi hàm return ⇒ heap.
- `newUserVal` không có dòng escape: trả giá trị, `u` ở stack.
- `make([]int, 0, 8) does not escape`: slice nhỏ, kích thước hằng, không thoát ⇒ stack. (Go 1.26 cải thiện để cấp backing store của slice trên stack trong nhiều trường hợp hơn.)
- `make([]int, n) escapes to heap`: kích thước động và trả ra ngoài.
- `x escapes to heap`: truyền `int` vào `fmt.Println(...any)` ⇒ **boxing** vào interface, giá trị phải nằm trên heap.

Những thứ thường escape: trả con trỏ tới biến cục bộ; gán vào interface (`fmt.Println(x)`, `log` với `any`); closure bắt biến rồi sống lâu hơn hàm (goroutine); slice kích thước không biết lúc biên dịch; gửi con trỏ qua channel; lưu con trỏ vào biến toàn cục hay struct sống lâu. Xem chi tiết hơn với `-gcflags=-m=3`.

**Đối chiếu với TypeScript/PHP:** JS và PHP cấp hầu hết object trên heap của engine (V8 có tối ưu riêng nhưng lập trình viên không kiểm soát). Go cho bạn **công cụ thấy được** quyết định của compiler, và kiểu giá trị (struct không con trỏ) giúp giữ nhiều thứ trên stack.

### 11.3 GC của Go: concurrent tri-color mark-sweep

Theo GC guide chính thức: GC của Go là **tracing mark-sweep**, **không di chuyển object** (non-moving, không compact), và **không dừng hoàn toàn thế giới** (not fully stop-the-world): phần lớn việc chạy **đồng thời** với chương trình. Chu kỳ: sweeping → off → marking.

Thuật toán mark đồng thời được mô tả theo mô hình **ba màu** (tri-color; khái niệm này nằm trong bài blog "Getting to Go" chứ không nằm trong GC guide):

```
  Trắng: chưa thăm (cuối pha mark còn trắng = rác)
  Xám:   đã thấy, chưa quét các con trỏ bên trong
  Đen:   đã quét xong

  1. Bắt đầu: roots (stack, biến toàn cục) tô xám.
  2. Lặp: lấy một object xám, tô các object nó trỏ tới thành xám, rồi tô nó đen.
  3. Hết xám: mọi object trắng không ai với tới ⇒ sweep giải phóng.

  Bất biến cần giữ: không có object ĐEN trỏ thẳng tới object TRẮNG.
```

Vì chương trình vẫn chạy và ghi con trỏ trong lúc mark, có thể xảy ra: một object đen được gán con trỏ tới object trắng, rồi con trỏ cũ tới object trắng đó bị xoá ⇒ object còn sống bị thu nhầm. **Write barrier** chặn điều này: trong pha mark, mỗi lần ghi con trỏ, runtime làm thêm việc (tô xám đối tượng liên quan). GC guide ghi đây là một chi phí: "Pointer writes requiring additional work while the GC is in the mark phase".

Độ trễ (latency) do GC theo GC guide:

- Có các khoảnh khắc **STW ngắn** khi chuyển pha.
- Trong pha mark, GC dùng khoảng **25% CPU**.
- Goroutine cấp phát nhiều bị bắt **"assist"** (giúp mark) để GC theo kịp, làm request đó chậm.
- Giảm tần suất GC cũng có thể cải thiện latency.

### 11.4 GOGC

Công thức trong GC guide:

```
Target heap memory = Live heap + (Live heap + GC roots) * GOGC / 100
```

- GOGC mặc định 100: heap được phép lớn thêm khoảng bằng lượng live (cộng roots, tính roots từ Go 1.18) trước khi chạy GC kế tiếp.
- "Doubling GOGC will double heap memory overheads and roughly halve GC CPU cost": đánh đổi RAM lấy CPU.
- Heap mục tiêu tối thiểu 4 MiB.
- Tắt GC: `GOGC=off` hoặc `debug.SetGCPercent(-1)`.

Ví dụ: live heap 100MB (bỏ qua roots), GOGC=100 ⇒ GC kế tiếp khi heap chạm khoảng 200MB; GOGC=200 ⇒ khoảng 300MB, GC chạy thưa hơn.

### 11.5 GOMEMLIMIT (Go 1.19)

- Giới hạn bộ nhớ **mềm** cho runtime, đo theo `Sys - HeapReleased`. Khi gần chạm, GC chạy dày hơn bất kể GOGC; vẫn được tôn trọng khi `GOGC=off`.
- Chống **death spiral**: nếu live heap thật sự vượt limit, GC sẽ chạy liên tục; runtime giới hạn GC ở khoảng **50% CPU** trong cửa sổ `2*GOMAXPROCS` CPU-giây, nên chương trình chậm tối đa khoảng 2x thay vì đứng hẳn (và có thể vượt limit).
- Khuyến nghị trong GC guide: chừa **5–10% headroom** trong container; **không** dùng `GOGC=off` kèm limit khi chia sẻ bộ nhớ với tiến trình khác.

Cách dùng hay gặp trong container: memory limit của pod 1GiB ⇒ `GOMEMLIMIT` khoảng 900–950MiB, giữ GOGC mặc định. Lợi ích: khi tải thấp heap nhỏ, GC theo GOGC; khi tải cao, GC tự dày lên trước khi bị OOM kill.

**Trong dự án:** chưa đặt GOMEMLIMIT (repo không có Dockerfile/manifest). Đây là đề xuất có thể nêu: "khi đóng gói image và chạy trên K8s, em sẽ đặt GOMEMLIMIT khoảng 90–95% memory limit, đo bằng pprof heap trước rồi mới tinh chỉnh GOGC."

### 11.6 Green Tea GC

- Go 1.25: experiment (`GOEXPERIMENT=greenteagc`). Go 1.26: **bật mặc định**, giảm **10–40% overhead GC**, thêm khoảng 10% trên CPU amd64 mới (nhờ lệnh vector); tắt bằng `GOEXPERIMENT=nogreenteagc` (cờ tắt vẫn còn trong toolchain 1.27.5).
- Ý tưởng (theo blog Green Tea, **nguồn thứ cấp chưa đọc lại trong phiên nghiên cứu**, cần xác minh nếu bị hỏi sâu): quét theo span/page bộ nhớ thay vì nhảy từng object, để tăng locality bộ nhớ khi mark.
- Repo build bằng Go 1.25 trên CI nên **chưa** chạy Green Tea; build bằng toolchain ≥ 1.26 thì có (cờ experiment tính theo toolchain).

Khi phỏng vấn, nói được: "Green Tea là GC mặc định từ 1.26, giảm 10–40% overhead GC theo release notes; về cơ chế em biết ý chính là quét theo khối bộ nhớ để tăng locality, chi tiết em chưa đọc kỹ."

### 11.7 Giảm cấp phát

Nguyên tắc: **đo trước** (pprof `allocs`, góc nhìn `alloc_space` theo GC guide là hữu ích nhất để giảm chi phí GC; `GODEBUG=gctrace=1` để xem từng chu kỳ GC), rồi mới tối ưu.

Các kỹ thuật:

```go
// 1. Cấp trước capacity khi biết kích thước
out := make([]Item, 0, len(rows))
m := make(map[string]int, len(keys))

// 2. strings.Builder thay += trong vòng lặp; Grow nếu ước lượng được
var sb strings.Builder
sb.Grow(256)

// 3. Tái dùng buffer bằng sync.Pool cho object tạm cỡ lớn, tạo/huỷ liên tục (mục 8.6)

// 4. Tránh chuyển đổi []byte <-> string thừa: dùng hàm nhận []byte
//    (bytes.Contains thay vì strings.Contains(string(b), ...))

// 5. Tránh boxing vào interface trên hot path (log với any, fmt.Sprintf)

// 6. Struct giá trị thay con trỏ khi nhỏ và không cần chia sẻ
type Point struct{ X, Y float64 }
pts := make([]Point, 0, n) // một khối liền, không n object rời trên heap
```

Go 1.27 làm cấp phát object < 80B rẻ hơn tới 30%, nên nhiều tối ưu vi mô giờ ít đáng giá hơn trước; càng lý do để đo thay vì đoán.

**Trong dự án:** comment của `jsbody.Value.CacCap()` nêu lý do hiệu năng (thân 100kB có thể là object khoảng 11.900 key, nên duyệt O(n) thay O(n²)); `jsbody/bonho_test.go` có benchmark dùng `b.Loop()` (dòng 156, 171) để kiểm bộ nhớ. Dự án **chưa** có profile production và **chưa** benchmark so sánh Nest với Go, nên không được nói Go nhanh hơn bao nhiêu lần.

### Câu hỏi nhanh tự kiểm

1. Ai quyết định biến nằm stack hay heap? Xem bằng gì?
2. Vì sao `fmt.Println(x)` làm `x` escape?
3. Write barrier để làm gì?
4. GOGC=200 so với 100 thì RAM và CPU GC thay đổi thế nào?
5. GOMEMLIMIT chống death spiral bằng cách nào?

<details>
<summary>Đáp án</summary>

1. Compiler, bằng escape analysis; xem bằng `go build -gcflags=-m`.
2. `Println` nhận `...any`, giá trị bị đưa vào interface (boxing) nên phải ở heap.
3. Giữ bất biến tri-color khi chương trình ghi con trỏ trong lúc GC mark đồng thời, để không thu nhầm object còn sống.
4. Heap overhead khoảng gấp đôi, CPU GC giảm khoảng một nửa.
5. Giới hạn GC ở khoảng 50% CPU trong cửa sổ `2*GOMAXPROCS` CPU-giây, chương trình chậm tối đa khoảng 2x thay vì đứng.
</details>

Nguồn: https://go.dev/doc/gc-guide, https://go.dev/blog/ismmkeynote (thứ cấp), https://go.dev/blog/greenteagc (thứ cấp, chưa xác minh), https://go.dev/doc/go1.25, https://go.dev/doc/go1.26, https://go.dev/doc/go1.27

---

## 12. Tooling: modules, vet, test, fuzz, pprof, build

### 12.1 Modules

- `go.mod`: tên module (`github.com/ddevtk/flash-sale-golang`), dòng `go` (mức tối thiểu, 1.21+), có thể có `toolchain`, các `require`. Từ 1.24 có directive `tool` thay mẹo `tools.go` để khai công cụ dev (như sqlc). Go 1.27: `go mod tidy` giới hạn tối đa 2 khối require.
- `go.sum`: checksum của mọi module phụ thuộc, bảo đảm build tái lập và phát hiện module bị sửa.
- Lệnh hay dùng: `go mod tidy`, `go get pkg@version`, `go list -m all`, `go mod why pkg`, `go doc pkg@version` (1.27).

**Đối chiếu với TypeScript/PHP:** tương đương `package.json` + `package-lock.json` hay `composer.json` + `composer.lock`. Khác biệt: Go dùng **Minimal Version Selection** và tải module qua proxy có checksum database; không có thư mục `node_modules`/`vendor` mặc định (có thể `go mod vendor`).

### 12.2 gofmt, go vet, staticcheck

- `gofmt`: định dạng chuẩn duy nhất, không tranh cãi style. Dự án ép bằng `make lint`: chạy `gofmt -l` và **tự biến "có output" thành lỗi** vì `gofmt -l` luôn exit 0 ([Makefile](../../Makefile) dòng 34–48, có comment giải thích cả bẫy gofmt bỏ qua file bắt đầu bằng dấu chấm).
- `go vet`: phân tích tĩnh của toolchain: `copylocks`, `lostcancel`, `printf`, `waitgroup` (1.25), `hostport` (1.25), `tests` (1.24); Go 1.27 `go test` chạy thêm `stdversion` mặc định. Dự án chạy `go vet ./...` trong `make lint`.
- `staticcheck`: linter bên thứ ba phổ biến (nhiều kiểm tra hơn vet). Dự án **không** dùng staticcheck; thay vào đó có lint riêng `scripts/lint-no-time-now.sh` cấm `time.Now` (bắt dùng `clock.NowUTC` vì DB dùng `timestamp without time zone`).
- Go 1.26: `go fix` viết lại thành bộ "modernizers"; 1.27 đổi tên modernizer `waitgroup` thành `waitgroupgo` và thêm `atomictypes`.

### 12.3 Testing

**Table-driven test + subtest + t.Parallel:**

```go
package parse

import (
	"strconv"
	"testing"
)

func Parse(s string) (int, error) { return strconv.Atoi(s) }

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    int
		wantErr bool
	}{
		{"ok", "42", 42, false},
		{"rỗng", "", 0, true},
		{"chữ", "abc", 0, true},
	}
	for _, tt := range tests { // Go 1.22+: không cần tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Parse(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("Parse(%q) = %v, %v; muốn %v, lỗi=%v", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}
```

**Benchmark với `b.Loop`** (Go 1.24): phần setup trước vòng chỉ chạy một lần mỗi `-count`, và kết quả trong vòng được giữ sống để compiler không loại bỏ; từ 1.26 `b.Loop` không còn chặn inlining.

```go
func BenchmarkParse(b *testing.B) {
	for b.Loop() {
		Parse("42")
	}
}
// go test -bench=. -benchmem
```

**Fuzzing** (từ Go 1.18): Go tự sinh input biến đổi từ corpus seed, tìm input làm test fail hoặc panic; input lỗi được lưu vào `testdata/fuzz/` để chạy lại như test thường.

```go
func FuzzParse(f *testing.F) {
	f.Add("1")
	f.Add("-99")
	f.Fuzz(func(t *testing.T, s string) {
		n, err := Parse(s)
		if err != nil {
			return // input không hợp lệ: chỉ cần không panic
		}
		// tính chất round-trip: in ra rồi parse lại phải được đúng số cũ
		if m, err := Parse(strconv.Itoa(n)); err != nil || m != n {
			t.Errorf("round-trip sai cho %q: %d -> %d, %v", s, n, m, err)
		}
	})
}
// go test -run='^$' -fuzz=FuzzParse -fuzztime=30s
```

**testing/synctest** (GA 1.25): `synctest.Test` chạy code trong "bubble" có đồng hồ ảo; thời gian nhảy tới trước khi mọi goroutine trong bubble đều chặn, nên test code có timeout/retry chạy tức thì và tất định. Go 1.27 thêm `synctest.Sleep` và `httptest.NewTestServer` dùng mạng trong bộ nhớ hợp với synctest.

**Trong dự án:**

- Tách unit và integration bằng `-short`: `make test` = `go test ./... -short` ([Makefile](../../Makefile) dòng 11); `make test-int` chạy với PG 16.15 + Redis 7 thật trong GitHub Actions (service container), `-count=1` để không dùng cache test.
- **Fuzz thật trong CI**: `go test -run='^$' -fuzz=FuzzKiemCuPhap_KhopParse -fuzztime=30s ./internal/platform/jsbody/` ([ci.yml](../../.github/workflows/ci.yml) dòng 46). Target ở [internal/platform/jsbody/kiem_test.go](../../internal/platform/jsbody/kiem_test.go) dòng 176: **differential fuzzing**, so bộ kiểm cú pháp nhanh với parser dựng cây trên byte bất kỳ, seed từ corpus vector parse. Còn các fuzz target khác chạy seed như test thường: `FuzzParseValidate` (jsquery), `FuzzChuoiJS` (jsquery), `FuzzNormalize` (jsjson).
- Benchmark dùng `b.Loop()`: `jsbody/bonho_test.go` dòng 156, `internal/proxy/differ_spec_test.go` dòng 222.
- Test dùng `wg.Go` (1.25): `internal/platform/breaker/breaker_test.go` dòng 308, `jsbody/luoi_test.go` dòng 71.
- Fake qua interface: `fakeAmqpConn` (mục 3.6). Spec D15: không port 863 unit test mock Prisma của Nest; thay bằng golden test, replay diff và integration test với DB thật.

### 12.4 pprof

Các profile có sẵn (`runtime/pprof`, 1.27.5): `goroutine`, `goroutineleak` (1.27), `allocs`, `heap`, `threadcreate`, `block`, `mutex`, cộng CPU profile và execution trace. Profile `block` và `mutex` phải bật bằng `runtime.SetBlockProfileRate` / `runtime.SetMutexProfileFraction`.

| Profile | Trả lời câu hỏi |
|---|---|
| CPU (`/debug/pprof/profile?seconds=30`) | hàm nào tốn CPU |
| heap / allocs | ai đang giữ bộ nhớ / ai cấp phát nhiều (giảm áp lực GC) |
| goroutine | đang có bao nhiêu goroutine, kẹt ở đâu (leak) |
| goroutineleak (1.27) | goroutine chặn mãi không ai đánh thức được |
| block | goroutine chờ trên channel/select/cond bao lâu |
| mutex | tranh chấp khoá ở đâu |

Xem: `go tool pprof -http=:8081 http://127.0.0.1:6060/debug/pprof/heap` (từ 1.26 giao diện `-http` mặc định là flame graph).

**Trong dự án: không có pprof endpoint** (grep không thấy `net/http/pprof`). Cách thêm an toàn mà em sẽ đề xuất:

```go
import (
	"net/http"
	"net/http/pprof"
	"time"
)

// startDebugServer mở pprof trên listener RIÊNG chỉ nghe loopback/mạng nội bộ,
// không bao giờ gắn vào router public.
func startDebugServer(addr string) *http.Server { // addr ví dụ "127.0.0.1:6060"
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index) // phục vụ cả /debug/pprof/heap, goroutine, ...
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.ListenAndServe() }()
	return srv // nhớ đăng ký srv.Shutdown vào pha 1 của lifecycle
}
```

Lưu ý quan trọng:

1. Import package `net/http/pprof` có side effect: `init()` của nó đăng ký các handler lên `http.DefaultServeMux` (đã đọc trong mã nguồn 1.27.5, dòng 95–104). Dự án dùng router chi riêng nên DefaultServeMux không bị phục vụ ra ngoài; nhưng nếu ai đó lỡ `http.ListenAndServe(addr, nil)` trên cổng public thì pprof bị lộ. Vì vậy dựng mux riêng như trên và **không** dùng `nil` handler.
2. Endpoint này lộ stack, đường dẫn, dữ liệu trong bộ nhớ: trong sản phẩm bảo mật như EDR, chỉ mở trên loopback, port admin nội bộ, hoặc sau xác thực; thu qua `kubectl port-forward`.
3. CPU profile tốn tài nguyên khi đang lấy mẫu; bật `SetMutexProfileFraction`/`SetBlockProfileRate` với tỉ lệ thấp.

### 12.5 Trace

`runtime/trace` ghi sự kiện scheduler, GC, syscall, block theo thời gian; xem bằng `go tool trace` (từ 1.27, `go tool trace -http=:6060` chỉ nghe localhost). Go 1.25 có **`trace.FlightRecorder`**: giữ trace gần nhất trong ring buffer, gọi `WriteTo` khi có sự cố (ví dụ request chậm bất thường) để lấy đúng khoảnh khắc đó mà không phải bật trace liên tục.

### 12.6 Build

```bash
# Binary tĩnh thuần Go (không cần libc trong image), hợp với image scratch/distroless
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/api ./cmd/api

# Cross-compile: chỉ cần đặt GOOS/GOARCH
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o bin/api-arm64 ./cmd/api
GOOS=windows GOARCH=amd64 go build -o bin/agent.exe ./cmd/agent

# PGO: đặt default.pgo (CPU profile production) cạnh main, build với -pgo=auto (mặc định)
```

- `CGO_ENABLED=0` cho binary tĩnh thuần Go (release notes 1.27 nhắc lại "Set `CGO_ENABLED=0` for static pure-Go binaries"). Đánh đổi: race detector cần cgo, nên build `-race` phải bật cgo.
- `-trimpath` bỏ đường dẫn máy build khỏi binary; `-ldflags="-s -w"` bỏ bảng symbol và DWARF để binary nhỏ hơn (mất khả năng debug bằng delve).
- PGO GA từ 1.21, cải thiện 2–7% theo release notes.

Với EDR (agent Windows/Linux, server Linux), cross-compile một lệnh là lợi thế lớn của Go. **Trong dự án:** repo Go chưa có Dockerfile; docker compose cho dev (Postgres, PgBouncer, Redis, RabbitMQ, Elasticsearch, MinIO) nằm ở repo Nest. Phần Docker multi-stage ở [Linux, Docker, Git](08-linux-docker-git.md).

### Câu hỏi nhanh tự kiểm

1. `go vet` bắt được những lỗi đồng thời nào?
2. `b.Loop()` khác vòng `for i := 0; i < b.N; i++` ở đâu?
3. Dự án fuzz cái gì trong CI, bao lâu?
4. Vì sao không mở pprof trên cổng public, và vì sao không dùng `http.ListenAndServe(addr, nil)` khi đã import pprof?
5. `CGO_ENABLED=0` để làm gì, đánh đổi gì?

<details>
<summary>Đáp án</summary>

1. `copylocks` (copy mutex), `lostcancel` (quên cancel), `waitgroup` (Add đặt sai chỗ, 1.25).
2. Setup ngoài vòng chạy một lần mỗi `-count`, kết quả trong vòng giữ sống để compiler không xoá vòng (1.24); từ 1.26 không chặn inlining.
3. `FuzzKiemCuPhap_KhopParse` của jsbody, 30 giây, so bộ kiểm cú pháp với parser dựng cây.
4. Lộ stack và bộ nhớ; import pprof đăng ký handler lên DefaultServeMux, handler `nil` nghĩa là phục vụ DefaultServeMux.
5. Binary tĩnh thuần Go, image nhỏ, cross-compile dễ; mất cgo (và không chạy được `-race`).
</details>

Nguồn: https://go.dev/doc/go1.21, https://go.dev/doc/go1.24, https://go.dev/doc/go1.25, https://go.dev/doc/go1.26, https://go.dev/doc/go1.27, https://go.dev/src/runtime/pprof/pprof.go, https://pkg.go.dev/runtime, https://go.dev/doc/articles/race_detector, https://staticcheck.dev/ (thứ cấp)

---

## 13. net/http cho server

### 13.1 Mô hình: một goroutine cho mỗi kết nối

`http.Server.Serve` "accepts incoming connections on the Listener l, creating a new service goroutine for each" (`net/http/server.go`, 1.27.5). Mỗi kết nối TCP có goroutine riêng đọc request và gọi handler; với HTTP/1.1 keep-alive, các request tuần tự trên cùng kết nối dùng lại goroutine đó. Handler viết code **đồng bộ, tuần tự**: gọi DB thì "chặn" goroutine, nhưng nhờ netpoller không chặn thread (mục 6).

Hệ quả: **handler chạy đồng thời với nhau**. Mọi state dùng chung giữa các request (map, cache, bộ đếm) phải được bảo vệ.

### 13.2 Handler, HandlerFunc, middleware

```go
type Handler interface {
	ServeHTTP(http.ResponseWriter, *http.Request)
}

// HandlerFunc biến một hàm thường thành Handler (kiểu hàm có method).
type HandlerFunc func(http.ResponseWriter, *http.Request)

func (f HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) { f(w, r) }
```

**Middleware** trong Go chỉ là hàm `func(http.Handler) http.Handler`: nhận handler kế tiếp, trả handler bọc ngoài.

```go
package main

import (
	"log/slog"
	"net/http"
	"time"
)

func Logging(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			next.ServeHTTP(w, r) // code trước: "pre"; code sau: "post"
			log.Info("req", "method", r.Method, "path", r.URL.Path, "dur", time.Since(start))
		})
	}
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) { // Go 1.22 pattern
		w.Write([]byte(r.PathValue("id")))
	})
	h := Logging(slog.Default())(mux)
	srv := &http.Server{Addr: ":8080", Handler: h, ReadHeaderTimeout: 10 * time.Second}
	_ = srv.ListenAndServe()
}
```

Thứ tự bọc quyết định thứ tự chạy: middleware ngoài cùng chạy "pre" đầu tiên và "post" sau cùng.

**Trong dự án** ([internal/platform/middleware/](../../internal/platform/middleware/)):

- Các middleware toàn cục: `drain.go`, `cors.go`, `security.go` (header bảo mật), `correlation.go` (X-Correlation-Id vào context), `recover.go`, `accesslog.go` (4xx warn, 5xx error), `pathdecode.go`.
- `Apply(mws, h)` ([chain.go](../../internal/platform/middleware/chain.go) dòng 95–100) bọc theo quy ước `mws[0]` là **ngoài cùng**, có test `TestApply_ThuTu_Mws0LaNgoaiCung` ép quy ước. Comment dài ở `Base()` giải thích từng vị trí: Drain ngoài cùng (đếm trọn thời gian request), CORS ngoài SecurityHeaders (vì `cors` của Express trả lời preflight mà không gọi `next()`, nên helmet không chạy trên OPTIONS; Go phải mô phỏng y vậy), correlation trước Recover và AccessLog, Recover bọc toàn bộ phía trong. Thứ tự guard I/O (JWT → RateLimit → TokenBucket → FeatureFlag → CSRF) được chốt bằng đo đạc ở [ADR-001](../adr/001-thu-tu-middleware-chain.md), vì frontend xử lý 401 khác 403.
- Router là `chi` v5 (quyết định D8): tương thích `net/http` thuần, middleware chính là `func(http.Handler) http.Handler`, nên không bị khoá vào framework.

### 13.3 Timeout của server

Không đặt gì thì **không có timeout** (giá trị 0 nghĩa là không giới hạn):

| Field | Ý nghĩa (doc server.go) | Không đặt thì |
|---|---|---|
| `ReadHeaderTimeout` | hạn đọc xong header | dùng `ReadTimeout`; cả hai 0 thì không giới hạn ⇒ **Slowloris** |
| `ReadTimeout` | hạn đọc trọn request (header + body) | không giới hạn |
| `WriteTimeout` | hạn ghi response, reset khi đọc header request mới; không cho handler quyết định theo từng request | không giới hạn |
| `IdleTimeout` | hạn giữ kết nối keep-alive rảnh | dùng `ReadTimeout` |

**Trong dự án** ([cmd/api/main.go](../../cmd/api/main.go) dòng 157–179):

```go
const hanDocRequest = 300 * time.Second

func serverAPI(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       hanDocRequest,
	}
}
```

Vì sao các giá trị này (theo comment):

- `ReadHeaderTimeout: 10s`: chặn **Slowloris** (client mở kết nối rồi nhỏ giọt header mãi, giữ một goroutine và một slot kết nối vô hạn). 10s rộng với client thật nhưng hữu hạn. Shadow proxy cũng đặt 10s ([cmd/shadowproxy/main.go](../../cmd/shadowproxy/main.go) dòng 104), comment nói ở proxy còn quan trọng hơn.
- `ReadTimeout: 300s`: bằng `server.requestTimeout` mặc định của Node ≥ 18 (hạn nhận trọn request). `jsbody` đọc thân trong handler, nên thiếu hạn này thì client gửi chậm (hoặc gzip độc hại) giữ goroutine vô hạn; Node cắt ở mốc 300s, Go phải giống.
- Không đặt `WriteTimeout`, `IdleTimeout`: IdleTimeout = 0 thì net/http dùng ReadTimeout cho kết nối rảnh, tức 300s; comment ghi là vô hại vì shadow proxy giữ kết nối rảnh 90s và Node keepAliveTimeout 5s.

Lưu ý khi thiết kế cho stream dài (SSE, gRPC streaming, kết nối agent EDR): `WriteTimeout` áp cho cả vòng đời response nên dễ cắt stream. Khi đó thường dùng `http.ResponseController` để đặt deadline theo từng request (doc `ResponseController` chưa được trích trong notes, cần kiểm lại trước khi khẳng định chi tiết API). Go 1.27 thêm `Server.MaxHeaderValueCount`.

### 13.4 http.Client và Transport

- "Clients should be reused instead of created as needed. Clients are safe for concurrent use by multiple goroutines" (`client.go`). "Transports should be reused instead of created as needed" (`transport.go`).
- `Transport` giữ **pool kết nối keep-alive**. Tạo `&http.Client{}` hay Transport mới cho mỗi request phá pool: mỗi lần một handshake TCP (và TLS) mới, dễ cạn ephemeral port, đầy TIME_WAIT.
- `http.Get`/`http.DefaultClient` **không có timeout**: server bên kia treo thì goroutine treo mãi. Luôn đặt `Client.Timeout` hoặc dùng `http.NewRequestWithContext` với ctx có hạn.
- **Luôn đóng `resp.Body`**, và đọc hết nếu muốn kết nối được tái dùng (doc `Response.Body`: kết nối HTTP/1.x keep-alive có thể không được tái dùng nếu body không được đọc hết và đóng). Từ Go 1.27, `Close` tự xả phần chưa đọc.

```go
var client = &http.Client{Timeout: 10 * time.Second} // một instance dùng chung

func getJSON(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body) // xả để tái dùng kết nối (trước 1.27)
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}
```

**Trong dự án:** client S3/MinIO dựng **một lần** trong constructor với `&http.Client{Timeout: 30 * time.Second}` ([internal/platform/storage/s3.go](../../internal/platform/storage/s3.go) dòng 99–101), test tiêm client khác qua `routerDeps.S3HTTP`. Reverse proxy mirror dùng `http.DefaultTransport` dùng chung (bọc trong `transportGhiLoiThan`, [proxy.go](../../internal/proxy/proxy.go) dòng 158).

### 13.5 Graceful shutdown

`srv.Shutdown(ctx)` (doc server.go): đóng mọi listener, đóng các kết nối rảnh, rồi **chờ** các kết nối đang xử lý trở về rảnh; ctx hết hạn thì trả lỗi của ctx. Ngay khi gọi Shutdown, `ListenAndServe` trả **`http.ErrServerClosed`**, nên `main` không được thoát ở đó mà phải chờ Shutdown xong. Shutdown **không** chờ kết nối đã hijack (WebSocket); phải tự theo dõi.

Mẫu tối thiểu:

```go
srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
go func() {
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}()
ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
defer stop()
<-ctx.Done()
shCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
defer cancel()
_ = srv.Shutdown(shCtx)
```

**Trong dự án: shutdown 3 pha** ([internal/platform/lifecycle/shutdown.go](../../internal/platform/lifecycle/shutdown.go), đăng ký hook ở [cmd/api/main.go](../../cmd/api/main.go) dòng 116–133):

| Pha | Budget | Hook | Mục đích |
|---|---|---|---|
| 1 | 2s | `readiness-flip` (readiness → not ready), `http-stop-accepting` (`srv.Shutdown(c)`) | ngừng nhận việc mới; K8s thấy not ready thì ngừng gửi traffic |
| 2 | 20s | `drain-http` (`drain.AwaitDrain`), cộng `drain-search-log`, `drain-audit` qua `ChoPha2` | chờ việc đang bay xong |
| 3 | 5s | `pg-close`, `redis-close`, `mq-close` | đóng tài nguyên |

Chi tiết đáng kể:

- Các hook trong cùng pha chạy **song song** (mỗi hook một goroutine + WaitGroup), và pha **luôn trả về trong budget** nhờ select `done` với `ctx.Done()` (mục 7.6). Hook treo không kéo dài pha, để K8s không SIGKILL giữa chừng.
- Budget khớp `ShutdownService` của Nest và manifest K8s: `terminationGracePeriodSeconds=45` = 15s preStop + 2 + 20 + 5 + 3s đệm (comment dòng 10–12: đổi hằng số thì phải đổi manifest).
- Vì sao cần pha 2 riêng: `srv.Shutdown` ở pha 1 chỉ có 2s rồi bị bỏ rơi; nếu không có bộ đếm request đang bay (middleware `Drain`), pha 2 thấy 0 việc, về ngay, và pha 3 đóng pool ngay dưới chân các handler còn chạy (comment ở [middleware/drain.go](../../internal/platform/middleware/drain.go)). `defer Done` trong middleware chạy cả khi handler panic, nên bộ đếm không bao giờ treo ở 1.
- Hằng số tên nguồn `DrainSourceHTTP` dùng chung cho middleware và hook để hai đầu không thể lệch chuỗi mà vẫn compile.

### 13.6 httputil.ReverseProxy: Rewrite thay Director

`httputil.ReverseProxy` là reverse proxy trong stdlib. Có hai cách tuỳ biến request ra:

- `Director func(*http.Request)`: cách cũ, sửa trực tiếp request ra. **Deprecated từ Go 1.26**, khuyến nghị dùng `Rewrite`.
- `Rewrite func(*httputil.ProxyRequest)`: nhận `pr.In` (request vào, không được sửa) và `pr.Out` (request ra). Trước khi gọi Rewrite, ReverseProxy đã xoá các header chuyển tiếp (`Forwarded`, `X-Forwarded-*`) và header hop-by-hop khỏi `pr.Out`. Có helper `pr.SetURL(target)`, `pr.SetXForwarded()`.

**Trong dự án:** [internal/proxy/proxy.go](../../internal/proxy/proxy.go) dòng 254–297, `newReverseProxy` dùng `Rewrite`:

```go
return &httputil.ReverseProxy{
	Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(target)
		pr.Out.Host = pr.In.Host
		pr.Out.URL.RawQuery = pr.In.URL.RawQuery
		for _, h := range forwardedHeaders {
			if v, ok := pr.In.Header[h]; ok {
				pr.Out.Header[h] = slices.Clone(v)
			}
		}
		pr.Out.Header.Del(MirrorHeader)
		// ...
	},
}
```

Lý do chép lại header chuyển tiếp từ `pr.In` (comment S8): proxy đứng sau ingress và phải **trong suốt**; Go lấy IP client là phần tử **phải nhất** của X-Forwarded-For giống Nest (`trust proxy = 1`), nên proxy không được nối IP của chính nó như Director mặc định vẫn làm. `slices.Clone` để `pr.Out` không dùng chung mảng giá trị với `pr.In` (bẫy aliasing mục 2.5). Lý do tự viết proxy thay vì dùng nginx/Traefik mirror (quyết định D10): các công cụ đó vứt response của bản mirror, không diff được.

### Câu hỏi nhanh tự kiểm

1. net/http tạo goroutine theo request hay theo kết nối?
2. Không đặt `ReadHeaderTimeout` thì sao?
3. Vì sao phải tái dùng `http.Client`, và vì sao `http.Get` nguy hiểm?
4. Gọi `srv.Shutdown` thì `ListenAndServe` trả gì, `main` phải làm gì?
5. Vì sao dự án cần pha 2 drain riêng sau `srv.Shutdown`?

<details>
<summary>Đáp án</summary>

1. Một goroutine cho mỗi kết nối; các request keep-alive tuần tự dùng lại goroutine đó.
2. Nếu `ReadTimeout` cũng 0 thì không có hạn đọc header, dễ bị Slowloris giữ goroutine và kết nối vô hạn.
3. Transport giữ pool keep-alive, tạo mới phá pool và tốn handshake; `http.Get` dùng DefaultClient không timeout.
4. Trả ngay `http.ErrServerClosed`; `main` phải chờ Shutdown trả về rồi mới thoát.
5. Pha 1 chỉ 2s rồi đi tiếp; cần bộ đếm request đang bay để pha 2 thực sự chờ, tránh pha 3 đóng pool dưới chân handler.
</details>

Nguồn: https://go.dev/src/net/http/server.go, https://go.dev/src/net/http/client.go, https://go.dev/src/net/http/transport.go, https://go.dev/src/net/http/response.go, https://go.dev/doc/go1.22, https://go.dev/doc/go1.26, https://go.dev/doc/go1.27

---

## 14. Cấu trúc project Go idiomatic

### 14.1 Không có "framework" kiểu NestJS

Go không có framework chuẩn áp đặt cấu trúc như NestJS. Cộng đồng ưa **stdlib + thư viện nhỏ**, cấu trúc theo **package** và **wiring tường minh**. Dự án theo đúng hướng này (quyết định D3: idiomatic Go handler → service → store, wiring tường minh; bố cục chi tiết ở [ADR-004](../adr/004-bo-cuc-thu-muc.md)).

### 14.2 Bố cục thư mục

```
flash-sale-golang/
├── cmd/
│   ├── api/            main.go (boot + lifecycle), wire.go, wire_<ctx>.go (dựng module, Mount)
│   └── shadowproxy/    proxy strangler
├── internal/
│   ├── platform/       hạ tầng dùng chung: httpx, middleware, pg, redis, mq, es, authn, authz,
│   │                   guard, lifecycle, outbox, idempotency, ratelimit, jsbody, jsquery, ...
│   ├── catalog/        bounded context (khớp schema DB catalog)
│   │   ├── internal/catalogdb/   code sqlc riêng của context
│   │   ├── category/   module.go handler.go service.go store... dto.go
│   │   ├── product/ productimage/ productview/ review/ shop/
│   ├── iam/ marketing/ search/ featureflag/ upload/ health/ proxy/
├── db/{schema.sql, ownership.yaml, query/<ctx>/<module>.sql}
├── sqlc.yaml  routes.yaml  Makefile  go.mod
└── test/ (arch, golden, integration, shadow...)
```

- `cmd/<binary>/main.go`: mỗi thư mục là một binary (`api`, `shadowproxy`).
- `internal/`: luật **compiler** chặn code ngoài cây cha import. `internal/catalog/internal/catalogdb` chỉ được import từ trong `internal/catalog/...`; comment ở [category/module.go](../../internal/catalog/category/module.go) ghi "cmd/api KHÔNG import được internal/catalog/internal/catalogdb (luật internal/ của compiler)". Ranh giới giữa các bounded context do **máy ép**, không chỉ dựa vào quy ước.
- `test/arch` có test ép luật phụ thuộc (ví dụ file handler không được chạm kiểu DB; import chéo module phải nằm trong allowlist), theo spec §4.1–4.2.

### 14.3 handler → service → store

Mỗi module có ba lớp với interface nhỏ khai ở phía dùng:

```
HTTP request
   │
   ▼
handler   (handler.go)    decode/validate input, gọi service, ghi envelope (httpx.WriteOK / httpx.Fail)
   │  dùng interface categoryService (khai trong handler.go)
   ▼
service   (service.go)    nghiệp vụ, transaction, dịch lỗi sang sentinel
   │  dùng interface store (khai trong service.go)
   ▼
store     sqlc (catalogdb.Queries) hoặc pgx viết tay (store_dynamic.go)
   │  DBTX: *pgxpool.Pool hoặc pgx.Tx
   ▼
PostgreSQL
```

Ví dụ thật của module category:

```go
// module.go: Deps + New + Mount là ba thứ duy nhất module lộ ra
type Deps struct {
	DB     *pgxpool.Pool
	Guards guard.Set
	Now    func() time.Time
	Env    string
	Logger *slog.Logger
}

func New(d Deps) *Module {
	// ... mặc định cho Now, Logger
	s := newService(catalogdb.New(d.DB))
	// ...
	return &Module{h: newHandler(s), guards: d.Guards}
}

func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/categories/tree", m.h.tree)
	// ... route ghi bọc KhongHuyCtx + ProtectedCSRF(JWTLai(), Perm(p))
}
```

(rút gọn từ [internal/catalog/category/module.go](../../internal/catalog/category/module.go) dòng 17–90)

Và ở [cmd/api/wire_catalog.go](../../cmd/api/wire_catalog.go):

```go
func mountCatalog(r chi.Router, d routerDeps, g guard.Set, au *audit.Bo, kho *storage.Service) {
	category.New(category.Deps{DB: d.Pool, Guards: g, Now: d.Now, Env: d.Cfg.Env, Logger: d.Logger}).Mount(r)
	shop.New(shop.Deps{DB: d.Pool, Guards: g, Audit: au, Now: d.Now, Kho: kho}).Mount(r)
	// ...
	views := productview.NewReader(d.Pool)
	product.New(product.Deps{DB: d.Pool, Guards: g, Views: views, /* ... */}).Mount(r)
}
```

Đặc điểm: route và guard của một endpoint nằm **cùng một chỗ** (`Mount`), đọc là biết endpoint cần quyền gì. `Mount` đăng ký **đường dẫn đầy đủ**, không `r.Route("/shops")` trên tiền tố mà module khác cũng dùng, vì chi panic khi hai module cùng `r.Route` một tiền tố (spec §4.2).

### 14.4 Wiring tường minh, vì sao không DI framework

Spec §4.2: "Không DI container, không reflection." Mọi phụ thuộc được truyền qua struct `Deps` và constructor `New`, ở `cmd/api/wire*.go`.

Lợi ích:

1. **Lỗi lúc biên dịch**: thiếu phụ thuộc là lỗi compile (hoặc nil được constructor tự xử lý), không phải lỗi runtime "cannot resolve dependency" như Nest.
2. **Đọc được**: mở `wire_catalog.go` thấy toàn bộ đồ thị phụ thuộc của context, không có ma thuật decorator.
3. **Test dễ**: test truyền `Deps` khác (Pool nil, đồng hồ giả `Now`, `SinhUUID` tất định cho replaydiff). [cmd/api/wire.go](../../cmd/api/wire.go) ghi: dựng router không dial/ping gì nên `router_test.go` truyền Pool/Redis/MQ/ES nil được.
4. Không reflection lúc chạy, khởi động nhanh, binary đơn giản.

Đánh đổi: phải viết tay code nối (vài chục dòng mỗi context). Với dự án cỡ lớn có thể dùng code generation như Wire của Google (không có trong dự án, chỉ nêu là lựa chọn).

**Đối chiếu với NestJS:** Nest dùng IoC container: `@Injectable()`, `@Module({ providers, imports, exports })`, inject theo kiểu qua `reflect-metadata`. Thuận tiện nhưng đồ thị phụ thuộc ẩn, lỗi phát hiện lúc khởi động, khó lần theo. Go chọn ngược lại: tường minh hơn, dài hơn một chút.

### 14.5 sqlc: sinh code từ SQL

Dự án chọn **sqlc + pgx** (quyết định D5, bảng chấm điểm 9 tiêu chí: sqlc+pgx 36 điểm, GORM 25, ent 22). GORM bị loại vì `TablePrefix` toàn cục và zero-value skipping với `deleted = 0`, `status = 1`; ent bị loại vì 5 bảng có composite primary key.

Cách sqlc hoạt động:

1. Viết SQL thật trong `db/query/<ctx>/<module>.sql` với chú thích tên và kiểu kết quả (`-- name: ListCategoriesForTree :many`).
2. `sqlc generate` đọc `db/schema.sql` (snapshot pg_dump, Prisma vẫn sở hữu DDL) và sinh Go code có kiểu: struct model, hàm query, interface `DBTX`.
3. [sqlc.yaml](../../sqlc.yaml) override kiểu ở cấp gốc: `NUMERIC(19,4)` → `shopspring/decimal` (không bao giờ float cho tiền), uuid → `google/uuid`; `test/arch/codegen_test.go` đọc chính file này và ép đúng 6 override.
4. CI có **sqlc drift gate** (`make sqlc-drift`): code sinh ra phải khớp SQL hiện tại.

SQL động (sort/filter tuỳ biến) không hợp sqlc thì viết pgx tay trong `store_dynamic.go`, đặt cạnh `store.go` để ranh giới tĩnh/động luôn thấy được; chống SQL injection bằng allowlist cột sort và quote định danh (spec §7.6).

**Đối chiếu:** Prisma (Nest) sinh client từ schema riêng và che SQL; spec ghi Nest phải escape Prisma 63 lần bằng raw SQL cho `UPDATE ... WHERE guard RETURNING`. sqlc làm ngược lại: SQL là nguồn sự thật, Go code được sinh ra.

### Câu hỏi nhanh tự kiểm

1. Thư mục `internal/` có tác dụng gì với compiler?
2. Module trong dự án lộ ra những gì?
3. Không có DI container thì test thay phụ thuộc thế nào?
4. Vì sao dự án không dùng GORM?

<details>
<summary>Đáp án</summary>

1. Chỉ code trong cây cha của `internal` mới import được; dự án dùng để chặn context khác chạm code sqlc riêng của context.
2. `Deps`, `New(d Deps) *Module`, `(*Module).Mount(r chi.Router)`.
3. Interface nhỏ khai ở phía dùng + truyền `Deps` khác (store giả, đồng hồ giả, nil); integration test dùng DB thật.
4. `TablePrefix` toàn cục và zero-value skipping làm điều kiện `deleted = 0`, `status = 1` bị bỏ qua; sqlc+pgx thắng bảng chấm điểm 36 so với 25.
</details>

Nguồn: docs/superpowers/specs/2026-09-12-flash-sale-go-migration-design.md §3, §4.1, §4.2, §7 (trong repo); docs/adr/004-bo-cuc-thu-muc.md (trong repo); https://go.dev/doc/go1.22 (ServeMux, tham khảo)

---

## 15. Bảng "Từ NestJS sang Go: ánh xạ khái niệm"

Bảng này gộp ánh xạ pipeline ở spec §4.3 ([2026-09-12-flash-sale-go-migration-design.md](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md)) với các khái niệm ngôn ngữ ở trên. Cột "Trong dự án" là nơi xem code thật.

| NestJS / TypeScript | Go | Trong dự án |
|---|---|---|
| `@Module({ providers, imports, exports })` | **package** + struct `Deps` + `New` + `Mount` | `internal/catalog/category/module.go` |
| DI container, `@Injectable()`, inject qua constructor | **wiring tường minh** bằng constructor, không reflection | `cmd/api/wire.go`, `wire_catalog.go`, `wire_iam.go`... |
| `interface` + token DI để mock | **interface nhỏ ngầm**, khai ở phía dùng | `store` trong `category/service.go`, `amqpConn` trong `mq.go` |
| Controller + `@Get()`, `@Post()` | handler + đăng ký route trong `Mount` (chi) | `category/handler.go`, `Mount` |
| 5 global `APP_GUARD` | **middleware chain**, thứ tự chốt bằng probe P1 | `guard.ThuTuToanCuc`, ADR-001 |
| Guard per-route (Roles/Policies/Ownership/RecentAuth) | middleware per-route tại `Mount`; guard cục bộ là `guard.Buoc` | `guard/guard.go` (`Buoc` dòng 159), `perm.go`, `chusohuu.go`, `ganday.go` |
| `LoggingInterceptor` | `middleware.AccessLog` (4xx warn, 5xx error) | `middleware/accesslog.go` |
| `TransformInterceptor` (bọc response) | `httpx.WriteOK(w, data, msg)` gọi trong handler | `internal/platform/httpx/envelope.go` |
| `ValidationPipe{whitelist, forbidNonWhitelisted, transform}` + class-validator | decode và validate **tường minh**: `jsquery` (query), `jsbody` + schema `jsquery` (thân auth), `httpx.DecodeStrict[T]` + validator tag | `httpx/decode.go`, `platform/jsbody`, `platform/jsquery` |
| `HttpExceptionFilter` `@Catch()` | `middleware.Recover` + map lỗi tập trung (`httpx.StatusFor`, `httpx.Fail`) | `middleware/recover.go`, `httpx/fail.go`, `httpx/errmap.go` |
| `throw new NotFoundException()` | `return httpx.ErrNotFound` (sentinel), bọc `%w` | `httpx/errmap.go` |
| `CorrelationIdMiddleware` + `AsyncLocalStorage` | `middleware.CorrelationID` → `context.Context` | `middleware/correlation.go` |
| `DrainTrackerMiddleware` | `middleware.Drain` + `lifecycle.DrainTracker` | `middleware/drain.go`, `lifecycle/drain.go` |
| `HttpMetricsMiddleware` | `(*obs.Obs).Middleware()` (Prometheus client_golang; spec §4.3 gọi là `obs.HTTPMetrics`) | `internal/platform/obs/obs.go` |
| `trust proxy = 1` | `httpx.ClientIP`: phần tử phải nhất của XFF (không dùng `middleware.RealIP` của chi vì lệch Nest và giả mạo được) | `httpx/clientip.go` |
| `cookieParser()` toàn cục | đọc cookie tại chỗ dùng bằng `httpx.DocCookie` | `httpx/cookie.go` |
| helmet (`apiHelmet`) | `middleware.SecurityHeaders` | `middleware/security.go` |
| `app.enableCors(...)` | `middleware.CORS` | `middleware/cors.go` |
| `Promise`, `async/await` | goroutine + code tuần tự + `context` để huỷ/hạn | toàn bộ handler; `search_log.go` |
| `Promise.all` | `errgroup` / `WaitGroup` | `shutdown.go` (hook song song) |
| `AbortController` | `context.WithCancel/WithTimeout` | `cmd/api/main.go` |
| `setTimeout` / `setInterval` | `time.After`, `time.Timer`, `time.Ticker` | `mq.go` backoff |
| `process.on('SIGTERM')` + `ShutdownService` | `signal.NotifyContext` + `lifecycle.Shutdown` 3 pha | `cmd/api/main.go`, `lifecycle/shutdown.go` |
| Decorator (`@Public()`, `@RequirePermissions()`) | **không có**; dùng hàm bậc cao, khai trong `Mount` (`guards.Public()`, `guard.Perm(p)`) | `category/module.go` dòng 63–90 |
| Prisma client | sqlc (SQL → Go có kiểu) + pgx viết tay khi cần SQL động | `db/query/**`, `internal/*/internal/*db`, `store_dynamic.go` |
| `class` + kế thừa | struct + composition + embedding | toàn repo |
| `undefined` / `null` / optional field | zero value; con trỏ; `Truong[T]` (vắng / null / có giá trị) | `category/service_ghi.go` dòng 55 |
| Jest + mock Prisma (863 test) | `go test`: table-driven, golden, integration DB thật, replay diff, fuzz (D15: không port test mock) | `cmd/api/*_test.go`, `test/shadow/replaydiff` |

Cách dùng bảng khi phỏng vấn: khi được hỏi "em chuyển từ Nest sang Go thì khó nhất là gì", chọn 2–3 dòng có câu chuyện thật: (1) không còn DI container, chuyển sang wiring tường minh và interface ở phía dùng; (2) exception filter thành sentinel error + map tập trung, phải cẩn thận để giữ đúng chuỗi lỗi frontend hiển thị; (3) `async/await` thành goroutine + context, và phải tự lo những thứ Node "miễn phí" như thứ tự key object hay không huỷ request khi client ngắt (`KhongHuyCtx`).

---

## Tổng kết: 12 ý phải nói trôi chảy

1. Zero value và hệ quả với ORM (GORM zero-value skipping), cách dự án dùng `Truong[T]`.
2. Slice = header (ptr, len, cap) + mảng nền; aliasing sau append; `a[:n:n]`, `slices.Clone`.
3. Map không an toàn đồng thời, thứ tự ngẫu nhiên, Swiss Tables từ 1.24.
4. Interface ngầm; iface/eface; bẫy interface chứa con trỏ nil; interface nhỏ ở phía dùng (`amqpConn`).
5. Error là giá trị; `%w`, `Is/As/AsType/Join`; sentinel của `httpx`; recover chỉ ở ranh giới, mỗi goroutine tự recover.
6. defer: tham số đánh giá ngay, LIFO, không defer trong vòng dài.
7. GMP: 256 slot + runnext, global 1/61, steal 4 lượt, handoff syscall, netpoller, preempt 10ms bằng SIGURG (1.14), stack 2KB, GOMAXPROCS theo cgroup từ 1.25.
8. Channel: unbuffered là điểm hẹn, close bởi bên gửi, nil channel chặn mãi, select ngẫu nhiên; worker pool, pipeline, semaphore, errgroup; goroutine leak và profile `goroutineleak` (1.27).
9. sync: Mutex starvation 1ms, luật WaitGroup và câu chuyện `boDemViec`, `atomic.Pointer` reload routes.yaml.
10. context: cây huỷ, `defer cancel()`, `WithoutCancel` + `WithTimeout` cho việc nền, bẫy kế thừa deadline của ctx boot.
11. Memory model, `-race` (5–10x bộ nhớ, 2–20x thời gian); CI chưa có `-race`, đề xuất thêm.
12. GC concurrent mark-sweep, write barrier, GOGC, GOMEMLIMIT, Green Tea (1.26); net/http timeout (10s/300s và lý do), shutdown 3 pha 2s/20s/5s.

Ôn tiếp: [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md), [Concurrency, network, TLS](04-concurrency-network-tls.md), rồi luyện câu hỏi ở [Junior](10-cau-hoi-junior.md), [Middle](11-cau-hoi-middle.md), [Senior](12-cau-hoi-senior.md).
