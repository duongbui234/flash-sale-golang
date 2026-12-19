# Bộ câu hỏi phỏng vấn mức Junior

File này gom 50 câu hỏi nền tảng cho vị trí Backend Engineer (Go, EDR Server). Mức Junior không hỏi mẹo khó, nhưng người phỏng vấn muốn nghe bạn nói **đúng bản chất**: biết cơ chế chạy bên dưới, biết vì sao, biết bẫy hay gặp. Mỗi câu có một câu trả lời mẫu ở ngôi "em", hai câu hỏi đào sâu một tầng (kèm cách trả lời) và lỗi hay gặp khi trả lời.

## Cách dùng

1. Đọc câu hỏi, che phần trả lời, tự nói thành tiếng khoảng 1 phút. Sau đó mới mở "Ý chính cần nói" để đối chiếu xem mình thiếu ý nào.
2. Câu trả lời mẫu là để học **cách sắp xếp ý**, không phải để học thuộc. Khi nói thật, đổi sang lời của bạn, giữ các con số và tên cơ chế cho đúng.
3. "Hỏi sâu" là những câu người phỏng vấn hay hỏi tiếp ngay sau khi bạn trả lời xong. Tập trả lời cả chuỗi: câu gốc, hỏi sâu 1, hỏi sâu 2, không dừng giữa chừng.
4. Chỗ nào nhắc tới dự án flash-sale-golang thì mở file được link ra xem tận mắt trước buổi phỏng vấn. Người phỏng vấn rất hay hỏi "chỉ cho anh đoạn code đó".
5. Nếu câu nào bạn chưa trả lời trôi, đọc file kiến thức ở dòng "Ôn thêm" rồi quay lại. Khi đã chắc 50 câu này, chuyển sang [11-cau-hoi-middle.md](11-cau-hoi-middle.md).

Nguyên tắc trung thực: dự án hiện **chưa có** gRPC, TLS/mTLS server, Kafka, ClickHouse, Dockerfile trong repo Go, `-race` trong CI, pprof endpoint, publisher/consumer RabbitMQ ở phía Go. Các câu đụng tới những thứ này đều có mẫu "dự án em chưa dùng X, em hiểu X thế này, nếu làm em sẽ...". Đừng bao giờ nói đã làm khi chưa làm: người phỏng vấn chỉ cần hỏi sâu một câu là lộ.

## Mục lục theo chủ đề

| Chủ đề | Số câu | Mã câu |
|---|---|---|
| Go ngôn ngữ | 10 | [J-01](#j-01-go--zero-value-là-gì-vì-sao-go-không-có-undefined-hay-null-cho-mọi-kiểu) · [J-02](#j-02-go--array-và-slice-khác-nhau-thế-nào-append-làm-gì-với-len-và-cap) · [J-03](#j-03-go--map-trong-go-có-an-toàn-khi-dùng-đồng-thời-không) · [J-04](#j-04-go--struct-method-dùng-value-receiver-hay-pointer-receiver) · [J-05](#j-05-go--interface-trong-go-được-implement-ngầm-nghĩa-là-sao) · [J-06](#j-06-go--vì-sao-hàm-trả-về-con-trỏ-nil-mà-err--nil-vẫn-đúng) · [J-07](#j-07-go--go-xử-lý-lỗi-thế-nào-khác-gì-exception-của-nodejs-php) · [J-08](#j-08-go--defer-chạy-theo-thứ-tự-nào-tham-số-được-tính-lúc-nào) · [J-09](#j-09-go--goroutine-là-gì-tạo-thế-nào-có-gì-phải-chú-ý) · [J-10](#j-10-go--go-modules-gofmt-go-vet-dùng-để-làm-gì) |
| Concurrency | 6 | [J-11](#j-11-concurrency--goroutine-khác-os-thread-ở-điểm-nào) · [J-12](#j-12-concurrency--channel-buffered-và-unbuffered-khác-nhau-thế-nào) · [J-13](#j-13-concurrency--select-dùng-để-làm-gì) · [J-14](#j-14-concurrency--syncwaitgroup-dùng-thế-nào-cho-đúng) · [J-15](#j-15-concurrency--syncmutex-dùng-khi-nào-cần-chú-ý-gì) · [J-16](#j-16-concurrency--data-race-là-gì-phát-hiện-bằng--race-thế-nào) |
| So sánh Go / Node.js / PHP | 6 | [J-17](#j-17-so-sánh--nodejs-chỉ-có-một-luồng-mà-sao-vẫn-nhanh) · [J-18](#j-18-so-sánh--những-gì-chặn-event-loop-của-nodejs) · [J-19](#j-19-so-sánh--php-fpm-xử-lý-nhiều-request-cùng-lúc-thế-nào) · [J-20](#j-20-so-sánh--opcache-của-php-là-gì) · [J-21](#j-21-so-sánh--goroutine-khác-asyncawait-của-nodejs-thế-nào) · [J-22](#j-22-so-sánh--vì-sao-binary-tĩnh-của-go-giúp-deploy-dễ) |
| Mạng, HTTP, TLS | 6 | [J-23](#j-23-mạng--tcp-và-udp-khác-nhau-thế-nào) · [J-24](#j-24-mạng--mô-tả-bắt-tay-3-bước-và-đóng-kết-nối-tcp) · [J-25](#j-25-mạng--http11-và-http2-khác-nhau-cơ-bản-thế-nào) · [J-26](#j-26-mạng--các-nhóm-status-code-và-những-mã-hay-dùng) · [J-27](#j-27-mạng--tls-mang-lại-những-gì) · [J-28](#j-28-mạng--mtls-thêm-gì-so-với-tls-thường) |
| PostgreSQL | 8 | [J-29](#j-29-postgresql--primary-key-và-foreign-key-là-gì) · [J-30](#j-30-postgresql--chuẩn-hoá-dữ-liệu-normalization-là-gì) · [J-31](#j-31-postgresql--index-là-gì-khi-nào-nên-và-không-nên-tạo) · [J-32](#j-32-postgresql--vì-sao-b-tree-index-tìm-nhanh) · [J-33](#j-33-postgresql--index-nhiều-cột-thì-thứ-tự-cột-quan-trọng-thế-nào) · [J-34](#j-34-postgresql--transaction-và-acid-là-gì-postgresql-mặc-định-isolation-level-nào) · [J-35](#j-35-postgresql--explain-dùng-để-làm-gì-đọc-cơ-bản-thế-nào) · [J-36](#j-36-postgresql--lưu-tiền-bằng-numeric-hay-float) |
| Message queue và Search | 4 | [J-37](#j-37-mq--vì-sao-cần-message-queue) · [J-38](#j-38-mq--trong-rabbitmq-exchange-queue-routing-key-là-gì) · [J-39](#j-39-mq--ack-trong-rabbitmq-là-gì-vì-sao-không-nên-dùng-auto-ack) · [J-40](#j-40-search--inverted-index-của-elasticsearch-khác-gì-like-trong-sql) |
| API, Auth, OWASP | 6 | [J-41](#j-41-api--các-http-method-trong-rest-method-nào-idempotent) · [J-42](#j-42-auth--authentication-và-authorization-khác-nhau-thế-nào) · [J-43](#j-43-auth--jwt-gồm-những-phần-nào-lưu-token-ở-đâu-phía-trình-duyệt) · [J-44](#j-44-auth--lưu-mật-khẩu-thế-nào-vì-sao-dùng-bcrypt) · [J-45](#j-45-owasp--sql-injection-là-gì-chống-thế-nào) · [J-46](#j-46-owasp--xss-là-gì-chống-thế-nào) |
| Linux, Docker, Git | 4 | [J-47](#j-47-linux--process-và-container-khác-nhau-thế-nào) · [J-48](#j-48-docker--viết-dockerfile-cho-service-go-gồm-những-bước-nào) · [J-49](#j-49-git--git-merge-và-git-rebase-khác-nhau-thế-nào) · [J-50](#j-50-linux--cổng-8080-đang-bị-chiếm-em-debug-thế-nào) |

Nếu link anchor trong bảng không nhảy đúng trên trình xem của bạn, dùng Ctrl+F tìm mã câu (ví dụ `J-33`).

---

## Phần 1. Go ngôn ngữ

### J-01. Go · Zero value là gì? Vì sao Go không có `undefined` hay `null` cho mọi kiểu?

**Ý chính cần nói:**
- Mọi biến khai báo mà không gán đều có zero value theo kiểu: `0`, `false`, `""`, `nil` cho pointer, function, interface, slice, channel, map.
- Struct thì từng field nhận zero value của field đó, nên struct luôn "dùng được ngay".
- Không có `undefined`: biến value type luôn có giá trị. Hệ quả: không phân biệt được "bằng 0" với "chưa đặt" nếu không dùng con trỏ hoặc cờ riêng.

**Trả lời mẫu:** Trong Go, biến nào khai báo mà không khởi tạo cũng được gán zero value theo kiểu của nó: số là 0, bool là false, string là chuỗi rỗng, còn pointer, function, interface, slice, channel và map là nil. Struct thì từng field nhận zero value riêng. Nhờ vậy không có trạng thái "rác" hay `undefined` như JavaScript. Go khuyến khích thiết kế kiểu sao cho zero value dùng được luôn, ví dụ `sync.Mutex` hay `bytes.Buffer` khai báo xong là dùng, không cần constructor. Mặt trái là không phân biệt được "giá trị 0" với "không có giá trị". Em gặp đúng chuyện này khi chọn thư viện truy cập DB cho dự án: spec ghi GORM bị loại một phần vì nó bỏ qua field có zero value khi update, trong khi schema có nhiều điều kiện kiểu `deleted = 0`, `status = 1`, nên em chọn sqlc + pgx viết SQL tường minh.

**Hỏi sâu 1:** Vậy muốn biểu diễn "không có giá trị" (ví dụ cột nullable trong DB) thì làm sao?
**Trả lời:** Có ba cách thường gặp: dùng con trỏ (`*int`, nil nghĩa là không có), dùng kiểu nullable của driver (với pgx là các kiểu như `pgtype.Int4` có cờ `Valid`), hoặc tự thêm một bool đi kèm. Khi map JSON, con trỏ kết hợp `omitempty` cho phép phân biệt "client không gửi field" với "client gửi 0". Em chọn theo ngữ cảnh: tầng DB dùng kiểu của pgx/sqlc sinh ra, tầng DTO dùng con trỏ.

**Hỏi sâu 2:** Map nil và slice nil khác nhau thế nào khi dùng?
**Trả lời:** Slice nil vẫn dùng được với `len`, `range`, và `append` (append sẽ cấp phát mảng mới). Map nil thì đọc được (trả zero value, `range` chạy 0 vòng) nhưng **ghi vào map nil sẽ panic**, nên map phải `make` hoặc dùng literal trước khi ghi. Đây là bẫy hay gặp khi khai báo `var m map[string]int` trong struct rồi quên khởi tạo.

**Bẫy:** Nói "Go có null như các ngôn ngữ khác". Nil chỉ áp dụng cho một số kiểu; `int`, `string`, struct không bao giờ nil.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md)

---

### J-02. Go · Array và slice khác nhau thế nào? `append` làm gì với `len` và `cap`?

**Ý chính cần nói:**
- Array có độ dài cố định là một phần của kiểu (`[3]int` khác `[4]int`), là value type, gán là copy cả mảng.
- Slice là "cửa sổ" gồm con trỏ tới mảng nền, `len`, `cap`. Copy slice chỉ copy ba trường này, hai slice dùng chung mảng nền.
- `append` khi còn cap thì ghi vào mảng nền cũ; hết cap thì cấp phát mảng mới lớn hơn rồi copy.
- Bẫy aliasing: hai slice append từ cùng một slice gốc có thể ghi đè lên nhau.

**Trả lời mẫu:** Array trong Go có độ dài cố định và độ dài nằm trong kiểu, gán hay truyền vào hàm là copy toàn bộ. Slice thì nhẹ hơn: nó là một header gồm con trỏ tới mảng nền, độ dài `len` và sức chứa `cap`. Truyền slice vào hàm chỉ copy header, nên hàm sửa phần tử thì bên ngoài thấy. Với `append`, nếu `cap` còn chỗ thì phần tử mới được ghi thẳng vào mảng nền cũ; nếu hết thì runtime cấp phát mảng mới, copy dữ liệu sang và trả về slice trỏ tới mảng mới. Vì vậy luôn phải gán lại `s = append(s, x)`. Về tốc độ tăng cap, theo mã nguồn runtime: slice nhỏ (cap dưới 256) thì nhân đôi, slice lớn tăng chậm dần về khoảng 1.25 lần, rồi còn làm tròn theo size class của bộ cấp phát.

**Hỏi sâu 1:** Cho `a := make([]int, 3, 10); b := append(a, 1); c := append(a, 2)`. `b[3]` bằng bao nhiêu?
**Trả lời:** Bằng 2. Vì `a` còn cap nên cả `b` và `c` đều ghi vào cùng ô số 3 của mảng nền chung, lệnh sau ghi đè lệnh trước. Muốn tách ra thì dùng full slice expression `a[:3:3]` để ép cap bằng len, khi đó append buộc phải cấp phát mảng mới, hoặc dùng `slices.Clone(a)`.

**Hỏi sâu 2:** Cắt một slice nhỏ từ slice rất lớn có vấn đề gì?
**Trả lời:** Slice nhỏ vẫn trỏ vào mảng nền lớn, nên GC không thu hồi được cả mảng lớn chừng nào slice nhỏ còn sống. Ví dụ đọc file 100MB rồi giữ lại `data[:10]` là giữ cả 100MB. Cách sửa là copy phần cần giữ sang slice mới. Nếu biết trước số phần tử thì nên `make([]T, 0, n)` để tránh cấp phát lại nhiều lần khi append.

**Bẫy:** Gọi `append(s, x)` mà không gán lại kết quả, hoặc nghĩ append luôn tạo mảng mới.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md)

---

### J-03. Go · Map trong Go có an toàn khi dùng đồng thời không?

**Ý chính cần nói:**
- Không. Map không có khoá bên trong; một goroutine ghi trong khi goroutine khác đọc hoặc ghi là data race.
- Race trên map có thể làm hỏng bộ nhớ; runtime còn có kiểm tra phát hiện ghi đồng thời và dừng hẳn chương trình.
- Cách dùng an toàn: `sync.Mutex`/`sync.RWMutex` bọc map, hoặc `sync.Map` cho vài kịch bản đặc thù, hoặc để một goroutine duy nhất sở hữu map.
- Thứ tự duyệt map không xác định, không được dựa vào.

**Trả lời mẫu:** Map trong Go không an toàn đồng thời. Spec và tài liệu race detector nói rõ map không được đồng bộ, nên một goroutine ghi trong lúc goroutine khác đọc hoặc ghi cùng map là data race. Theo Go memory model, race trên các cấu trúc nhiều word như map, slice, interface còn có thể làm hỏng bộ nhớ chứ không chỉ đọc ra giá trị cũ, và runtime có kiểm tra phát hiện ghi đồng thời rồi dừng hẳn process, không recover được. Cách xử lý phổ biến nhất là bọc map trong struct cùng `sync.Mutex`, hoặc `sync.RWMutex` nếu đọc nhiều ghi ít. `sync.Map` chỉ hợp hai trường hợp: key ghi một lần đọc nhiều, hoặc nhiều goroutine làm việc trên các tập key rời nhau. Ngoài ra em luôn nhớ thứ tự duyệt map là ngẫu nhiên, ví dụ khi so JSON hay sinh output cần ổn định thì phải sort key trước.

**Hỏi sâu 1:** Vậy khi nào dùng `sync.Map` thay vì map + mutex?
**Trả lời:** Tài liệu của `sync.Map` nói nó là kiểu chuyên biệt, đa số code nên dùng map thường kèm khoá riêng. Nó chỉ tối ưu cho cache chỉ lớn lên (ghi một lần, đọc rất nhiều) hoặc khi các goroutine thao tác trên các key không trùng nhau. Nhược điểm: mất kiểu tĩnh (key, value là `any`) và không được copy sau lần dùng đầu.

**Hỏi sâu 2:** Chỉ đọc map từ nhiều goroutine có an toàn không?
**Trả lời:** Có, nếu map được khởi tạo xong **trước** khi các goroutine bắt đầu đọc và sau đó không ai ghi nữa. Ví dụ map cấu hình dựng lúc boot rồi chỉ đọc. Còn nếu có lúc cần thay cấu hình, cách gọn là dựng map mới rồi tráo con trỏ bằng `atomic.Pointer`. Dự án em làm đúng như vậy với bảng route của shadowproxy: [`internal/proxy/routes.go`](../../internal/proxy/routes.go) giữ `atomic.Pointer` tới danh sách rule, khi nhận SIGHUP thì parse và validate file mới xong mới `Store`.

**Bẫy:** Nói "map chỉ lỗi khi hai goroutine cùng ghi". Một ghi một đọc cũng là race.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md), [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-04. Go · Struct method dùng value receiver hay pointer receiver?

**Ý chính cần nói:**
- Value receiver nhận bản copy, sửa không ảnh hưởng bên ngoài. Pointer receiver sửa được state gốc, không copy struct.
- Dùng pointer receiver khi cần sửa state, struct lớn, hoặc struct chứa `sync.Mutex` (copy mutex là bug).
- Method set: `*T` có cả method receiver `T` và `*T`; `T` chỉ có method receiver `T`. Ảnh hưởng tới việc implement interface.
- Giữ nhất quán: một kiểu nên dùng một loại receiver.

**Trả lời mẫu:** Value receiver nghĩa là method nhận một bản copy của struct, nên mọi thay đổi bên trong method mất khi method kết thúc. Pointer receiver nhận địa chỉ, sửa được struct gốc và không tốn công copy. Em chọn pointer receiver khi method cần thay đổi state, khi struct lớn, hoặc khi struct có chứa `sync.Mutex` hay field không được copy, vì copy mutex là bug và `go vet` có check `copylocks` bắt lỗi này. Value receiver hợp với kiểu nhỏ, bất biến như một value object. Một điểm quan trọng là method set: theo spec, method set của `*T` gồm cả method receiver `T` lẫn `*T`, còn `T` chỉ có method receiver `T`. Nên nếu method của interface khai trên `*T` thì gán `var x I = T{}` sẽ không biên dịch, phải gán `&T{}`. Trong dự án em, các service và store đều dùng pointer receiver cho thống nhất.

**Hỏi sâu 1:** Vì sao gọi `t.Method()` với `t` là biến value mà method có pointer receiver vẫn chạy?
**Trả lời:** Vì biến `t` addressable nên compiler tự lấy địa chỉ, viết tắt của `(&t).Method()`. Nhưng với giá trị không addressable, ví dụ phần tử của map `m["k"].Method()` hay giá trị trả về từ hàm, thì không lấy được địa chỉ và sẽ lỗi biên dịch. Đó cũng là lý do gán `T{}` vào interface không được: giá trị trong interface không addressable.

**Hỏi sâu 2:** Struct embedding khác kế thừa thế nào?
**Trả lời:** Embedding là composition: struct ngoài "mượn" field và method của struct nhúng, method được promote lên, nhưng không có đa hình kiểu lớp cha lớp con. Receiver của method promote vẫn là struct nhúng, nó không biết gì về struct ngoài. Muốn đa hình thì dùng interface.

**Bẫy:** Trộn lẫn value và pointer receiver trong cùng một kiểu, rồi bất ngờ vì kiểu không thoả interface.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md)

---

### J-05. Go · Interface trong Go được implement ngầm nghĩa là sao?

**Ý chính cần nói:**
- Không có từ khoá `implements`. Kiểu nào có đủ các method (đúng chữ ký) của interface thì tự động thoả interface.
- Kiểm tra lúc biên dịch theo method set, khác structural typing của TypeScript (TS so shape cả field).
- Thói quen Go: interface nhỏ, khai báo ở phía **dùng** chứ không ở phía cung cấp, tiện mock khi test.
- `any` (interface rỗng) chứa được mọi giá trị, lấy ra phải type assertion hoặc type switch.

**Trả lời mẫu:** Trong Go một kiểu thoả interface chỉ cần có đủ các method mà interface yêu cầu, không cần khai báo `implements` như Java hay TypeScript class. Compiler kiểm tra lúc biên dịch dựa trên method set. Nhờ vậy em có thể định nghĩa interface sau, ở chỗ cần dùng, mà không phải sửa kiểu gốc. Thói quen của Go là interface nhỏ, một hai method, như `io.Reader`, và khai báo ở phía người dùng. Trong dự án, thay vì DI container như NestJS, em khai báo interface nhỏ ngay trong package dùng nó và wiring tường minh trong `cmd/api/wire*.go`, nên test chỉ cần đưa vào một struct giả có đúng method đó. Về runtime, interface có method được biểu diễn bằng hai word: con trỏ tới bảng kiểu và method (`itab`) và con trỏ tới dữ liệu.

**Hỏi sâu 1:** Làm sao để chắc một kiểu thoả interface ngay lúc biên dịch, không đợi tới chỗ dùng?
**Trả lời:** Dùng dòng khẳng định `var _ io.Reader = (*MyType)(nil)`. Nếu `*MyType` thiếu method, compiler báo lỗi ngay tại dòng đó. Dòng này không tốn gì lúc chạy.

**Hỏi sâu 2:** Type assertion và type switch dùng thế nào cho an toàn?
**Trả lời:** `v, ok := x.(T)` dạng hai giá trị không panic, `ok` false nếu sai kiểu; dạng một giá trị `x.(T)` sẽ panic khi sai. Type switch `switch v := x.(type) { case string: ... case int: ... }` tiện khi có nhiều kiểu. Với lỗi thì không nên assert trực tiếp mà dùng `errors.As`, vì lỗi thường bị bọc nhiều lớp.

**Bẫy:** Định nghĩa interface to đùng ở phía cung cấp như Java, rồi mọi chỗ phụ thuộc vào nó.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md), [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md)

---

### J-06. Go · Vì sao hàm trả về con trỏ nil mà `err != nil` vẫn đúng?

**Ý chính cần nói:**
- Interface gồm hai phần: kiểu động và giá trị. Interface chỉ bằng nil khi **cả hai** đều nil.
- Gán `var p *MyErr = nil` vào kiểu `error` tạo ra interface có kiểu `*MyErr`, giá trị nil, nên khác nil.
- Cách tránh: hàm trả `error` thì khi không lỗi hãy `return nil` trực tiếp, không trả biến con trỏ kiểu cụ thể.

**Trả lời mẫu:** Đây là bẫy nil interface. Một giá trị interface trong Go gồm hai phần: kiểu động và con trỏ dữ liệu. Nó chỉ bằng nil khi cả kiểu lẫn giá trị đều nil. Nếu em viết `func f() error { var p *MyErr = nil; return p }` thì giá trị trả về là interface `error` có kiểu là `*MyErr` và dữ liệu là nil. Kiểu không nil nên `f() != nil` là true, phía gọi tưởng có lỗi. FAQ của Go có hẳn một mục giải thích chuyện này. Cách tránh đơn giản: hàm có kiểu trả về `error` thì nhánh không lỗi luôn `return nil` trực tiếp, và không khai biến kiểu lỗi cụ thể rồi trả về. Từ Go 1.27, `go vet` còn bắt một dạng liên quan khi bọc con trỏ kiểu lỗi bằng `%w`.

**Hỏi sâu 1:** Vậy `errors.Is(err, nil)` hay so `err == nil` có cứu được không?
**Trả lời:** Không. Vấn đề nằm ở chỗ giá trị interface thật sự không nil. Muốn biết bên trong có phải con trỏ nil phải dùng reflection, nhưng đó là chữa triệu chứng. Sửa đúng là sửa hàm trả về.

**Hỏi sâu 2:** Chuyện này có liên quan tới `any` không?
**Trả lời:** Có, cùng cơ chế. `var p *User = nil; var x any = p; x == nil` là false. Hay gặp khi viết hàm nhận `any` rồi kiểm `if v == nil`, người gọi truyền con trỏ nil kiểu cụ thể thì kiểm tra bị lọt.

**Bẫy:** Giải thích mơ hồ "vì nil của Go lạ". Phải nói được hai phần kiểu và giá trị.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md)

---

### J-07. Go · Go xử lý lỗi thế nào? Khác gì exception của Node.js, PHP?

**Ý chính cần nói:**
- Lỗi là giá trị: hàm trả `(kết quả, error)`, người gọi kiểm `if err != nil` ngay tại chỗ.
- Bọc lỗi thêm ngữ cảnh bằng `fmt.Errorf("...: %w", err)`, kiểm bằng `errors.Is` (so giá trị), `errors.As` (lấy kiểu), Go 1.26 có `errors.AsType`.
- `panic/recover` chỉ cho lỗi lập trình hoặc không phục hồi được; server bắt panic ở middleware recover.
- So với try/catch: luồng lỗi tường minh, không "nhảy" qua nhiều tầng ngầm.

**Trả lời mẫu:** Go không có exception theo kiểu try/catch. Hàm có thể lỗi thì trả thêm một giá trị `error`, người gọi kiểm `if err != nil` ngay và quyết định xử lý hay trả tiếp lên. FAQ của Go giải thích rằng gắn exception vào cấu trúc try-catch-finally làm luồng điều khiển rối. Khi trả lỗi lên, em bọc thêm ngữ cảnh bằng `fmt.Errorf("lưu review: %w", err)`, phía trên dùng `errors.Is` để so với lỗi mẫu như `pgx.ErrNoRows`, hoặc `errors.As` để lấy ra kiểu cụ thể như `*pgconn.PgError` đọc mã SQLSTATE. Panic chỉ dành cho lỗi lập trình. Khi chuyển từ NestJS sang, em thay `HttpExceptionFilter` bằng middleware recover ở [`internal/platform/middleware/recover.go`](../../internal/platform/middleware/recover.go) cộng một bộ map lỗi sang HTTP status, còn lỗi nghiệp vụ thì trả bằng giá trị.

**Hỏi sâu 1:** `errors.Is` và `errors.As` khác nhau thế nào?
**Trả lời:** `errors.Is(err, target)` đi dọc chuỗi bọc để xem có lỗi nào **bằng** `target` không, dùng cho sentinel error. `errors.As(err, &target)` tìm lỗi đầu tiên trong chuỗi **có kiểu** gán được vào `target` và gán nó vào, dùng khi cần đọc field. Go 1.26 thêm `errors.AsType[E](err)` trả về `(E, bool)` gọn hơn. Nếu bọc nhiều lỗi bằng nhiều `%w` hoặc `errors.Join`, cả hai đều duyệt được.

**Hỏi sâu 2:** Khi nào được dùng panic trong code server?
**Trả lời:** Khi trạng thái không thể xảy ra nếu code đúng, ví dụ cấu hình bắt buộc thiếu lúc boot, hoặc invariant bị phá. Không dùng panic cho lỗi người dùng hay lỗi DB. Panic trong một goroutine tự tạo mà không có recover sẽ giết cả process, middleware recover của HTTP không bắt được goroutine đó, nên goroutine nền phải tự có `defer recover` nếu cần.

**Bẫy:** Nuốt lỗi bằng `_ = err` hoặc log rồi vẫn chạy tiếp như không có gì. OWASP 2025 gọi đây là A10, xử lý sai tình huống ngoại lệ.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md), [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md)

---

### J-08. Go · `defer` chạy theo thứ tự nào? Tham số được tính lúc nào?

**Ý chính cần nói:**
- Các hàm defer chạy khi hàm bao **trả về** (kể cả do panic), theo thứ tự ngược LIFO.
- Tham số của lời gọi defer được tính **ngay lúc gặp câu lệnh defer**, không phải lúc chạy.
- Dùng cho dọn dẹp: `defer rows.Close()`, `defer mu.Unlock()`, `defer cancel()`, `defer tx.Rollback(ctx)`.
- Defer trong vòng lặp dài chỉ chạy khi cả hàm kết thúc, dễ giữ tài nguyên quá lâu.

**Trả lời mẫu:** `defer` đăng ký một lời gọi hàm để chạy khi hàm bao quanh trả về, kể cả khi trả về do panic. Nhiều defer thì chạy theo thứ tự ngược, cái đăng ký sau chạy trước, giống một cái stack. Điểm hay bị hỏi là theo spec, hàm và tham số được tính ngay lúc câu lệnh defer chạy, chỉ việc gọi là để sau. Ví dụ `for i := 0; i < 3; i++ { defer fmt.Println(i) }` in ra 2, 1, 0. Hay `defer log.Println(time.Since(t))` là sai vì `time.Since` tính ngay, phải bọc trong closure `defer func(){ log.Println(time.Since(t)) }()`. Em dùng defer chủ yếu để dọn tài nguyên ngay cạnh chỗ mở: `defer rows.Close()` sau khi query, như trong [`internal/catalog/review/store_dynamic.go`](../../internal/catalog/review/store_dynamic.go), hay `defer cancel()` sau `context.WithTimeout`.

**Hỏi sâu 1:** Defer có làm chậm code không?
**Trả lời:** Từ Go 1.14 release notes nói phần lớn trường hợp defer có overhead gần như bằng 0 (open-coded defer). Nên em không né defer vì hiệu năng, trừ khi profile chỉ ra. Vấn đề thật của defer là đặt trong vòng lặp: mở 10.000 file trong vòng lặp với `defer f.Close()` sẽ giữ 10.000 file descriptor tới khi hàm kết thúc. Cách sửa là tách thân vòng lặp ra một hàm riêng.

**Hỏi sâu 2:** Defer có sửa được giá trị trả về không?
**Trả lời:** Được, nếu hàm dùng named result. Closure defer chạy sau khi giá trị trả về đã được gán vào biến kết quả, nên có thể đổi nó, ví dụ `defer func(){ if r := recover(); r != nil { err = fmt.Errorf("panic: %v", r) } }()`. Đây chính là cách middleware recover biến panic thành lỗi 500.

**Bẫy:** Nói defer chạy "cuối mỗi block" hoặc "cuối mỗi vòng lặp". Defer gắn với hàm, không gắn với block.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md)

---

### J-09. Go · Goroutine là gì? Tạo thế nào, có gì phải chú ý?

**Ý chính cần nói:**
- Goroutine là hàm chạy đồng thời do runtime Go quản lý, tạo bằng từ khoá `go f()`. Stack khởi đầu 2KB, tự lớn.
- `main` trả về thì mọi goroutine bị dừng, không ai đợi chúng: phải đồng bộ bằng WaitGroup, channel.
- Goroutine leak: goroutine bị chặn mãi (chờ channel không ai gửi) sẽ không bao giờ được thu hồi.
- Từ Go 1.22 (go.mod khai `go 1.22` trở lên), mỗi vòng lặp có biến riêng, hết bug closure bắt biến vòng lặp.

**Trả lời mẫu:** Goroutine là một hàm chạy đồng thời, tạo bằng cách thêm `go` trước lời gọi hàm. Nó do runtime Go lập lịch chứ không phải hệ điều hành, stack khởi đầu chỉ 2KB và tự lớn khi cần, nên tạo hàng chục nghìn goroutine là bình thường. Có ba điều em luôn chú ý. Một, `go` không trả kết quả và không ai tự đợi goroutine; khi `main` thoát là mọi goroutine chết, nên cần `sync.WaitGroup` hoặc channel để chờ. Hai, phải có đường thoát cho goroutine, thường là `context` hoặc channel dừng, nếu không sẽ leak. Ba, dữ liệu dùng chung phải đồng bộ. Trong dự án, shadowproxy gửi request mirror sang Go bằng goroutine nền, mỗi lần đều có `mirrorTimeout` 10 giây để không rò goroutine và có `WaitGroup` để lúc shutdown đợi các goroutine này xong, xem [`internal/proxy/proxy.go`](../../internal/proxy/proxy.go).

**Hỏi sâu 1:** Goroutine rẻ như vậy sao không tạo một triệu cái cho một triệu việc?
**Trả lời:** Stack thì rẻ, nhưng thứ goroutine dùng phía sau thì không: kết nối DB, file descriptor, bộ nhớ heap của từng request. Ví dụ pool pgx của dự án chỉ có 30 kết nối, một triệu goroutine cùng query thì đều xếp hàng chờ pool. Nên với việc hàng loạt em giới hạn song song bằng worker pool hoặc semaphore (buffered channel), hoặc `errgroup` với `SetLimit`.

**Hỏi sâu 2:** Bug closure bắt biến vòng lặp là gì, giờ còn không?
**Trả lời:** Trước Go 1.22, biến vòng lặp dùng chung cho cả vòng, nên `for _, v := range xs { go func(){ use(v) }() }` thường thấy giá trị cuối. Từ 1.22 mỗi vòng có biến riêng, nhưng chỉ khi go.mod khai `go 1.22` trở lên. Dự án em khai `go 1.25.0` nên được hưởng, không cần viết `v := v` nữa.

**Bẫy:** Gọi `go f()` rồi dùng `time.Sleep` để "đợi cho chắc". Sleep không phải cơ chế đồng bộ.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md), [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-10. Go · Go modules, `gofmt`, `go vet` dùng để làm gì?

**Ý chính cần nói:**
- `go.mod` khai module path, dòng `go` (phiên bản tối thiểu, bắt buộc từ Go 1.21), `toolchain`, các `require`; `go.sum` chứa checksum để xác minh module không bị sửa.
- `go mod tidy` đồng bộ require với import thực tế. Checksum database `sum.golang.org` chống thay đổi module.
- `gofmt` format chuẩn duy nhất, hết tranh cãi style. `go vet` phân tích tĩnh bắt lỗi hay gặp: printf sai, copy mutex, quên cancel, WaitGroup đặt sai.
- Dự án chạy cả hai trong CI qua `make lint`.

**Trả lời mẫu:** Go modules là hệ quản lý dependency chính thức. File `go.mod` khai đường dẫn module, phiên bản Go tối thiểu ở dòng `go` (từ Go 1.21 dòng này là bắt buộc, toolchain cũ hơn sẽ từ chối build), và danh sách `require`. File `go.sum` lưu checksum của từng module, kết hợp với checksum database `sum.golang.org` để đảm bảo ai tải module cũng nhận đúng nội dung, chống tấn công chuỗi cung ứng. `gofmt` là bộ format duy nhất của Go nên code của mọi người trông giống nhau. `go vet` là phân tích tĩnh, bắt các lỗi như chuỗi format printf sai kiểu, copy struct chứa mutex, quên gọi `cancel` của context. Dự án em có module `github.com/ddevtk/flash-sale-golang`, khai `go 1.25.0`, và [`Makefile`](../../Makefile) target `lint` chạy `go vet ./...`, kiểm `gofmt -l` có output là fail, cộng một script cấm gọi `time.Now`. CI gọi thẳng `make lint`.

**Hỏi sâu 1:** Vì sao dự án lại cấm `time.Now`?
**Trả lời:** Vì schema dùng `timestamp(3) without time zone`, DB không biết giờ đó là múi nào. Nếu Go ghi giờ địa phương còn Nest ghi UTC thì dữ liệu lệch. Dự án ép mọi chỗ lấy giờ qua `clock.NowUTC`, script `scripts/lint-no-time-now.sh` chặn ai lỡ gọi `time.Now`, và lúc boot còn tự kiểm TimeZone phiên PG phải là UTC ([`internal/platform/pg/selftest.go`](../../internal/platform/pg/selftest.go)).

**Hỏi sâu 2:** Module major version 2 trở lên khác gì?
**Trả lời:** Theo quy tắc của Go modules, từ v2 trở đi import path phải có hậu tố `/v2`, ví dụ `github.com/jackc/pgx/v5`. Hai major version được coi là hai module khác nhau nên có thể cùng tồn tại trong một build.

**Bẫy:** Nói `go vet` là linter style. Style là việc của gofmt; vet bắt lỗi có khả năng là bug.
**Ôn thêm:** [Kiến thức Go](02-kien-thuc-go.md), [Linux, Docker, Git](08-linux-docker-git.md)

---

## Phần 2. Concurrency

### J-11. Concurrency · Goroutine khác OS thread ở điểm nào?

**Ý chính cần nói:**
- OS thread do kernel lập lịch, stack lớn cố định (thường cỡ MB), tạo và chuyển ngữ cảnh tốn kém vì đi qua kernel.
- Goroutine do runtime Go lập lịch trong user space, stack khởi đầu 2KB tự giãn, tạo và chuyển rẻ.
- Mô hình M:N: nhiều goroutine (G) chạy trên ít thread (M), cần một P để chạy mã Go; số P = GOMAXPROCS.
- I/O mạng không giữ thread: goroutine chờ socket bị "park", netpoller (epoll trên Linux) đánh thức khi sẵn sàng.

**Trả lời mẫu:** OS thread là đơn vị do kernel lập lịch, mỗi thread có stack cố định khá lớn và việc chuyển giữa các thread phải qua kernel nên tốn kém. Goroutine là đơn vị do runtime Go lập lịch ngay trong user space, stack ban đầu chỉ 2KB theo mã nguồn runtime và tự lớn khi cần, nên tạo hàng trăm nghìn cái vẫn ổn. Runtime dùng mô hình GMP: G là goroutine, M là OS thread, P là "giấy phép" để chạy mã Go, số P bằng GOMAXPROCS, mặc định bằng số core. Nhiều G được ghép lên ít M. Khi một goroutine đọc socket chưa có dữ liệu, runtime đăng ký fd với netpoller (epoll trên Linux) rồi cho goroutine nghỉ, thread đi chạy goroutine khác. Nhờ vậy em viết code tuần tự kiểu blocking mà bên dưới vẫn là non-blocking, khác hẳn Node phải viết async/await.

**Hỏi sâu 1:** GOMAXPROCS là gì? Chạy trong container giới hạn 2 CPU trên máy 64 core thì sao?
**Trả lời:** GOMAXPROCS là số P, tức số goroutine tối đa chạy mã Go song song cùng lúc. Trước Go 1.25 nó lấy số core của máy, nên container giới hạn 2 CPU vẫn có 64 P, dễ bị CFS throttling. Từ Go 1.25 trên Linux, mặc định tôn trọng CPU limit của cgroup và cập nhật định kỳ; dự án khai `go 1.25.0` nên được hưởng. Lưu ý nó chỉ xét limit, không xét CPU request.

**Hỏi sâu 2:** Một goroutine chạy vòng lặp CPU vô hạn có làm treo các goroutine khác không?
**Trả lời:** Không treo cả chương trình. Các goroutine khác vẫn chạy trên P khác, và từ Go 1.14 runtime có preemption bất đồng bộ bằng tín hiệu: goroutine chạy quá khoảng 10ms sẽ bị ngắt để nhường chỗ, kể cả vòng lặp không gọi hàm. Nhưng nó vẫn đốt 100% một core, đó vẫn là bug cần context timeout và giới hạn input.

**Bẫy:** Nói "goroutine là green thread chạy trên một thread duy nhất". Go chạy song song trên nhiều thread.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md)

---

### J-12. Concurrency · Channel buffered và unbuffered khác nhau thế nào?

**Ý chính cần nói:**
- Unbuffered (`make(chan T)`): gửi chặn tới khi có người nhận, là điểm hẹn đồng bộ hai bên.
- Buffered (`make(chan T, n)`): gửi chỉ chặn khi buffer đầy, nhận chặn khi rỗng; như hàng đợi n phần tử.
- Quy tắc close: chỉ bên gửi close; gửi vào hoặc close channel đã đóng thì panic; nhận từ channel đã đóng trả zero value ngay, `v, ok := <-ch` để biết.
- Channel nil: gửi, nhận chặn mãi; close channel nil thì panic.

**Trả lời mẫu:** Channel là hàng đợi có khoá để các goroutine trao dữ liệu cho nhau. Với channel unbuffered, lệnh gửi chặn cho tới khi có goroutine nhận, nên nó vừa truyền dữ liệu vừa đồng bộ: khi gửi xong em chắc chắn bên kia đã nhận. Channel buffered có sức chứa n, gửi chỉ chặn khi đầy và nhận chỉ chặn khi rỗng, nên hai bên tách nhau ra được một khoảng. Theo spec, gửi vào channel đã đóng hoặc đóng một channel đã đóng đều panic, nên quy tắc là chỉ bên gửi mới close, và close để báo "hết dữ liệu". Bên nhận dùng `for v := range ch` hoặc `v, ok := <-ch`. Một ví dụ em hay dùng là buffered channel làm semaphore: `sem := make(chan struct{}, 10)`, mỗi việc gửi một phần tử vào trước khi chạy và lấy ra khi xong, nhờ đó tối đa 10 việc chạy cùng lúc.

**Hỏi sâu 1:** Đoạn code chờ kết quả có timeout dưới đây có vấn đề gì: tạo `ch := make(chan result)`, goroutine gửi `ch <- slowCall()`, hàm chính `select` giữa `<-ch` và `time.After(time.Second)`?
**Trả lời:** Khi timeout xảy ra, hàm chính return và không ai nhận từ `ch` nữa. Goroutine kia gửi vào channel unbuffered nên kẹt mãi, đó là goroutine leak. Sửa bằng `make(chan result, 1)` để lệnh gửi luôn hoàn thành dù không ai nhận, hoặc truyền context để goroutine tự huỷ.

**Hỏi sâu 2:** Có nhiều goroutine gửi vào cùng một channel thì ai close?
**Trả lời:** Không goroutine gửi nào được tự close, vì các bên khác còn gửi sẽ panic. Cách chuẩn là có một `sync.WaitGroup` đếm các bên gửi, một goroutine riêng `wg.Wait()` rồi `close(ch)`. Bên nhận chỉ việc `range ch`.

**Bẫy:** Nghĩ buffered channel "không bao giờ chặn", hoặc close channel từ phía nhận.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [Kiến thức Go](02-kien-thuc-go.md)

---

### J-13. Concurrency · `select` dùng để làm gì?

**Ý chính cần nói:**
- `select` chờ nhiều thao tác channel cùng lúc, chạy case nào sẵn sàng trước.
- Nhiều case cùng sẵn sàng thì chọn ngẫu nhiên đều (spec), không theo thứ tự viết.
- Có `default` thì không chặn (thử gửi/nhận). Không case nào thì chặn.
- Mẫu hay dùng: chờ kết quả hoặc `ctx.Done()`; chờ việc hoặc tín hiệu dừng; timeout bằng `time.After`.

**Trả lời mẫu:** `select` giống `switch` nhưng cho các thao tác channel: nó chặn cho tới khi một trong các case gửi hoặc nhận thực hiện được, rồi chạy case đó. Theo spec, nếu nhiều case cùng sẵn sàng thì chọn ngẫu nhiên đều, nên không được dựa vào thứ tự viết để ưu tiên. Thêm nhánh `default` thì `select` không chặn, dùng để "thử" gửi hoặc nhận. Mẫu em dùng nhiều nhất là chờ việc xong hoặc bị huỷ: `select { case r := <-done: ... case <-ctx.Done(): return ctx.Err() }`. Trong dự án có hai ví dụ thật. [`internal/platform/mq/mq.go`](../../internal/platform/mq/mq.go) có goroutine giám sát kết nối RabbitMQ `select` giữa channel `NotifyClose` (mất kết nối) và channel dừng. [`internal/platform/lifecycle/shutdown.go`](../../internal/platform/lifecycle/shutdown.go) dùng `select` giữa "mọi hook đã xong" và `ctx.Done()` để mỗi pha shutdown không bao giờ vượt quá ngân sách thời gian.

**Hỏi sâu 1:** Muốn ưu tiên một channel hơn channel khác thì làm sao, khi select chọn ngẫu nhiên?
**Trả lời:** Dùng hai tầng: trước tiên `select` không chặn chỉ với channel ưu tiên kèm `default`, nếu không có gì thì mới vào `select` chặn với tất cả. Hoặc kiểm `ctx.Err()` ở đầu mỗi vòng lặp để tín hiệu dừng luôn được xử lý sớm.

**Hỏi sâu 2:** Gán một case channel thành nil có tác dụng gì?
**Trả lời:** Gửi hoặc nhận trên channel nil chặn mãi, nên case đó coi như bị tắt. Mẹo này dùng khi gộp hai channel: channel nào đã đóng thì gán biến đó thành nil để `select` không quay vòng nhận zero value nữa, tới khi cả hai nil thì thoát.

**Bẫy:** Đặt `select` có nhánh `default` rỗng trong vòng `for` không có gì chặn, tạo vòng lặp bận đốt 100% CPU.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-14. Concurrency · `sync.WaitGroup` dùng thế nào cho đúng?

**Ý chính cần nói:**
- `Add(n)` trước khi tạo goroutine, `defer wg.Done()` trong goroutine, `Wait()` chặn tới khi bộ đếm về 0.
- Gọi `Add` **bên trong** goroutine là sai: race với `Wait`, có thể Wait trả về sớm.
- Không copy WaitGroup (truyền con trỏ). Tái dùng khi Wait cũ chưa trả về sẽ panic.
- Go 1.25 có `wg.Go(f)` gộp Add + go + Done; `go vet` 1.25 có check `waitgroup`.

**Trả lời mẫu:** WaitGroup là bộ đếm để chờ một nhóm goroutine. Cách dùng chuẩn là gọi `wg.Add(1)` ở goroutine cha **trước** câu lệnh `go`, trong goroutine con `defer wg.Done()`, rồi cha gọi `wg.Wait()`. Nếu đặt `Add` bên trong goroutine con thì có thể `Wait` chạy trước khi `Add` kịp chạy, thấy bộ đếm bằng 0 và trả về sớm. Từ Go 1.25 có `wg.Go(func(){...})` làm cả ba việc, và `go vet` có check bắt `Add` đặt sai chỗ. Dự án em có ví dụ ở [`internal/platform/lifecycle/shutdown.go`](../../internal/platform/lifecycle/shutdown.go) (khoảng dòng 56 đến 83): mỗi hook shutdown chạy trong một goroutine với `wg.Add(1)` và `defer wg.Done()`, một goroutine khác `wg.Wait()` rồi `close(done)`, và hàm chính `select` giữa `done` và `ctx.Done()`. Đó là mẫu "WaitGroup có timeout", vì bản thân `Wait` không nhận context.

**Hỏi sâu 1:** Có trường hợp nào WaitGroup không dùng được không?
**Trả lời:** Có, dự án em gặp đúng. Ghi `search_log` chạy nền, việc mới có thể tới trong lúc shutdown đang `Wait`. Doc của WaitGroup yêu cầu `Add` khi bộ đếm đang 0 phải xảy ra trước `Wait`, và tái dùng khi `Wait` cũ chưa trả về sẽ panic "WaitGroup is reused before previous Wait has returned". Nên [`internal/search/search_log.go`](../../internal/search/search_log.go) tự viết bộ đếm nhỏ: mutex, một số đếm, và một channel đóng khi đếm về 0, tạo channel mới mỗi lần rời 0.

**Hỏi sâu 2:** Muốn lấy lỗi đầu tiên từ nhóm goroutine thì dùng gì?
**Trả lời:** `errgroup.Group` trong `golang.org/x/sync/errgroup`: `g.Go(func() error)`, `g.Wait()` trả lỗi đầu tiên; `errgroup.WithContext` huỷ context chung khi có lỗi để các goroutine khác dừng sớm; `SetLimit(n)` giới hạn số goroutine chạy cùng lúc.

**Bẫy:** Truyền `wg` theo giá trị vào hàm (copy), `Done` giảm bản copy nên `Wait` chờ mãi.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [Kiến thức Go](02-kien-thuc-go.md)

---

### J-15. Concurrency · `sync.Mutex` dùng khi nào, cần chú ý gì?

**Ý chính cần nói:**
- Mutex bảo vệ state dùng chung: chỉ một goroutine vào vùng găng tại một thời điểm. `Lock()` rồi `defer Unlock()`.
- RWMutex cho đọc nhiều ghi ít: nhiều reader cùng lúc, writer độc quyền. Không RLock đệ quy.
- Không copy mutex (vet `copylocks`), giữ khoá ngắn, không gọi I/O chậm khi đang giữ khoá.
- Nguyên tắc: mutex để bảo vệ state; channel để chuyển quyền sở hữu hoặc báo tín hiệu; biến đếm đơn giản thì dùng atomic.

**Trả lời mẫu:** Em dùng `sync.Mutex` khi nhiều goroutine cùng đọc ghi một biến hay struct chung. Mẫu chuẩn là `mu.Lock(); defer mu.Unlock()` để chắc chắn mở khoá kể cả khi panic hay return sớm. Nếu đọc nhiều hơn ghi rất nhiều thì `sync.RWMutex` cho phép nhiều reader cùng lúc. Những điều cần chú ý: không copy struct chứa mutex, giữ khoá càng ngắn càng tốt, đừng gọi mạng hay DB trong lúc giữ khoá, và luôn khoá theo cùng một thứ tự nếu có nhiều khoá để tránh deadlock. Trong [`internal/platform/mq/mq.go`](../../internal/platform/mq/mq.go) của dự án, mutex chỉ dùng để tráo con trỏ kết nối AMQP khi reconnect, còn cờ "đang kết nối" để `/health/ready` đọc thì dùng `atomic.Bool` cho rẻ, và `sync.Once` để hàm `Close` không đóng channel dừng hai lần.

**Hỏi sâu 1:** Mutex của Go có công bằng không? Goroutine chờ lâu có bị bỏ đói?
**Trả lời:** Theo mã nguồn, mutex có hai chế độ. Chế độ normal nhanh nhưng không công bằng: goroutine vừa tới có thể giành khoá trước goroutine đang chờ. Nếu một goroutine chờ quá 1ms, mutex chuyển sang chế độ starvation, khoá được trao thẳng cho goroutine đứng đầu hàng đợi, nên không bị bỏ đói vô hạn.

**Hỏi sâu 2:** Đếm số request thì dùng mutex, channel hay atomic?
**Trả lời:** Atomic, ví dụ `atomic.Int64` với `Add` và `Load`, vì đó chỉ là một số. Mutex cũng đúng nhưng nặng hơn một chút. Channel không hợp ở đây vì không có quyền sở hữu nào cần chuyển. Lưu ý atomic chỉ an toàn cho từng thao tác đơn; cập nhật nhiều biến cùng lúc vẫn cần mutex.

**Bẫy:** Quên `Unlock` ở một nhánh return sớm, hoặc RLock lồng nhau rồi deadlock khi có writer chờ.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-16. Concurrency · Data race là gì? Phát hiện bằng `-race` thế nào?

**Ý chính cần nói:**
- Data race: hai goroutine truy cập cùng vị trí nhớ, ít nhất một là ghi, không có đồng bộ (mutex, channel, atomic).
- Hậu quả không đoán được; race trên interface, slice, map, string còn có thể hỏng bộ nhớ.
- `go test -race` / `go run -race` dùng ThreadSanitizer, chỉ bắt race **thực sự xảy ra lúc chạy**, tốn bộ nhớ 5 đến 10 lần, chậm 2 đến 20 lần, cần cgo.
- Dự án hiện **chưa** chạy `-race` trong CI: nói thật và nêu cách thêm.

**Trả lời mẫu:** Data race là khi hai goroutine cùng truy cập một vị trí bộ nhớ, ít nhất một bên ghi, mà không có cơ chế đồng bộ nào tạo quan hệ happens-before giữa hai lần truy cập. Kết quả có thể là đọc giá trị cũ, mất cập nhật, và với kiểu nhiều word như slice hay interface thì Go memory model nói có thể hỏng bộ nhớ. Công cụ phát hiện là race detector: thêm cờ `-race` khi `go test`, `go run`, `go build`. Nó dựa trên ThreadSanitizer, khi phát hiện sẽ in `WARNING: DATA RACE` với hai stack trace của hai lần truy cập. Giới hạn là nó chỉ bắt race thật sự xảy ra trong lần chạy đó, và tốn bộ nhớ 5 đến 10 lần, chậm 2 đến 20 lần, nên dùng khi test chứ không bật production. Nói thật là CI dự án em hiện chạy unit, integration, fuzz nhưng **chưa có** `-race`. Đó là việc em sẽ thêm đầu tiên: chạy `go test -race` cho unit và integration test.

**Hỏi sâu 1:** Cho ví dụ một race dễ gặp trong server HTTP.
**Trả lời:** Một biến đếm hoặc map cache toàn cục mà các handler cùng ghi, vì mỗi request chạy trong một goroutine riêng. Ví dụ `var hits = map[string]int{}` rồi handler `hits[path]++`. Khác PHP-FPM mỗi request một process sạch, Go chia sẻ bộ nhớ giữa các request nên phải mutex hoặc atomic.

**Hỏi sâu 2:** Chạy `-race` không báo gì thì có chắc là không có race không?
**Trả lời:** Không chắc. Race detector chỉ thấy những đường code đã chạy với thứ tự xen kẽ đã xảy ra. Nên test phải có độ phủ tốt, có test chạy đồng thời thật (nhiều goroutine), và có thể chạy thêm một bản build `-race` dưới tải giả lập. Còn lại phải dựa vào thiết kế: dữ liệu nào chia sẻ thì có chủ sở hữu rõ hoặc được khoá.

**Bẫy:** Nói đã chạy `-race` trong CI dự án. Chưa có, mở [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) là thấy.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [Kiến thức Go](02-kien-thuc-go.md)

---

## Phần 3. So sánh Go, Node.js, PHP

### J-17. So sánh · Node.js chỉ có một luồng mà sao vẫn nhanh?

**Ý chính cần nói:**
- Chỉ JavaScript của mình chạy trên một thread (event loop của libuv). I/O không chạy trên thread đó.
- I/O mạng giao cho cơ chế async của OS (epoll trên Linux, kqueue, IOCP); fs, `dns.lookup`, crypto nặng, zlib đi qua thread pool libuv mặc định 4 thread.
- Thread JS chỉ điều phối các callback ngắn, không tốn bộ nhớ và context switch của mô hình mỗi request một thread.
- Nhanh cho I/O-bound, không nhanh cho CPU-bound.

**Trả lời mẫu:** Node "đơn luồng" nghĩa là code JavaScript của mình chạy trên một thread duy nhất, gọi là event loop do thư viện libuv cung cấp. Nhưng phần chờ I/O không nằm trên thread đó. Với socket mạng, Node giao cho cơ chế thông báo sự kiện của hệ điều hành như epoll trên Linux; với file system, `dns.lookup`, một số hàm crypto và zlib thì đẩy sang thread pool của libuv, mặc định 4 thread. Khi I/O xong, callback được xếp hàng và event loop lần lượt chạy. Vì mỗi callback thường rất ngắn, một thread điều phối được hàng nghìn kết nối mà không tốn stack và context switch như mô hình mỗi request một thread. Tài liệu Node gọi đó là "event loop để điều phối, không để làm việc". Đổi lại, chỉ cần một callback chạy lâu là mọi request khác phải đợi.

**Hỏi sâu 1:** Vậy Node có thật sự chỉ có một thread không?
**Trả lời:** Không. Process Node có thread của V8 (GC, biên dịch nền) và thread pool libuv. Chỉ JavaScript của ứng dụng là đơn luồng. Muốn chạy JS song song thì dùng `worker_threads` hoặc chạy nhiều process bằng `cluster`/pm2.

**Hỏi sâu 2:** Thread pool chỉ 4 thread, 100 request đọc file cùng lúc thì sao?
**Trả lời:** Chúng xếp hàng chờ 4 thread đó. Có thể tăng `UV_THREADPOOL_SIZE` lúc khởi động (tối đa 1024 từ libuv 1.30). Lưu ý `dns.lookup` cũng dùng pool này, nên DNS chậm có thể làm nghẽn cả việc đọc file. Còn I/O mạng thì không đi qua pool.

**Bẫy:** Nói "Node nhanh vì V8 biên dịch JIT". JIT giúp CPU, còn lý do chính cho server là mô hình I/O không chặn.
**Ôn thêm:** [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md)

---

### J-18. So sánh · Những gì chặn event loop của Node.js?

**Ý chính cần nói:**
- Mọi đoạn CPU-bound chạy trên thread JS: vòng lặp nặng, `JSON.parse`/`JSON.stringify` payload lớn, regex ReDoS, mã hoá thuần JS.
- API đồng bộ: `fs.*Sync`, `crypto.pbkdf2Sync`, `zlib.inflateSync`, `execSync`.
- Hậu quả: mọi request khác treo, health check timeout. Dự án có ví dụ thật NB-058.
- Cách xử lý: chia nhỏ việc, `worker_threads`, tách service, giới hạn kích thước input.

**Trả lời mẫu:** Thứ chặn event loop là bất cứ đoạn code nào chạy lâu trên thread JavaScript, vì trong lúc đó không callback nào khác được chạy. Ví dụ tài liệu Node đưa ra: regex kiểu `/(\/.+)+$/` với chuỗi xấu có thể chạy gần như mãi mãi (ReDoS), `JSON.parse` một chuỗi 50MB mất khoảng 1,3 giây, và các API `Sync` như `fs.readFileSync`, `crypto.pbkdf2Sync` không được dùng trên server. Dự án em có ví dụ thật, ghi ở [`docs/nest-bugs.md`](../nest-bugs.md) mục NB-058: một payload giả dạng Decimal làm thư viện decimal.js lặp vô hạn sau câu UPDATE, event loop bị chặn và Nest ngừng phục vụ toàn bộ người dùng tới khi khởi động lại. Bên Go em không port lỗi này mà trả 500 trước khi UPDATE. Mà giả sử Go có vòng lặp vô hạn thì cũng chỉ chiếm một core, các goroutine khác vẫn chạy.

**Hỏi sâu 1:** Ở Node, muốn làm việc CPU nặng (resize ảnh, hash) thì làm sao?
**Trả lời:** Có ba hướng theo tài liệu Node: chia nhỏ việc và nhường lại bằng `setImmediate`; đẩy sang thread khác (`worker_threads`, addon C++ dùng thread pool, hoặc pool process riêng); hoặc tách hẳn thành service khác. Với bcrypt, gói `bcrypt` native chạy bản async trên thread pool libuv, còn `bcryptjs` thuần JS chạy trên thread chính nên chặn loop.

**Hỏi sâu 2:** `async` function có giúp tránh chặn không?
**Trả lời:** Không. `async/await` chỉ là cú pháp trên Promise, không tạo thread. Một hàm `async` có vòng `for` nặng vẫn chạy đồng bộ trên event loop cho tới `await` đầu tiên.

**Bẫy:** Nghĩ cứ bọc vào Promise hoặc `async` là thành chạy nền.
**Ôn thêm:** [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md)

---

### J-19. So sánh · PHP-FPM xử lý nhiều request cùng lúc thế nào?

**Ý chính cần nói:**
- PHP-FPM có một master quản lý pool worker process; mỗi worker xử lý **một** request tại một thời điểm.
- Số request đồng thời tối đa = `pm.max_children`; phần dư chờ ở backlog.
- Share-nothing: mỗi request bootstrap lại ứng dụng rồi vứt hết state, nên không lo race giữa request.
- Worker chờ DB thì ngồi không, không phục vụ request khác; tăng worker tốn RAM.

**Trả lời mẫu:** Với PHP-FPM, có một process master quản lý một pool các worker process. Mỗi worker nhận một request, chạy script từ đầu tới cuối rồi mới nhận request tiếp. Nên số request xử lý đồng thời bằng số worker, giới hạn bởi `pm.max_children`, tài liệu PHP nói đúng như vậy. Request vượt quá thì xếp hàng ở backlog của socket. Mô hình này là share-nothing: mỗi request khởi tạo lại framework, chạy xong là giải phóng hết, nên một request lỗi không làm bẩn request sau và gần như không phải nghĩ tới race condition trong bộ nhớ. Nhược điểm là khi worker chờ DB mất 200ms thì process đó ngồi chờ, không làm gì khác, muốn phục vụ nhiều hơn phải thêm process, mỗi process tốn cỡ vài chục MB. Ở dự án PHP trước đây em quen với chuyện này; sang Go thì ngược lại, mọi request chung một process nên phải tự lo đồng bộ.

**Hỏi sâu 1:** `pm = static`, `dynamic`, `ondemand` khác nhau thế nào?
**Trả lời:** `static` giữ cố định `pm.max_children` process, hợp tải ổn định và cần độ trễ đều. `dynamic` co giãn giữa `min_spare_servers` và `max_spare_servers`, trần là `max_children`, hợp tải dao động. `ondemand` chỉ sinh process khi có request và giết process rảnh sau `pm.process_idle_timeout` (mặc định 10 giây), hợp server ít traffic hoặc nhiều pool.

**Hỏi sâu 2:** `pm.max_requests` dùng để làm gì?
**Trả lời:** Mỗi worker xử lý đủ số request đó thì được thay bằng process mới. Tài liệu nói nó dùng để né rò bộ nhớ của thư viện bên thứ ba. Mặc định là 0, nghĩa là không tái sinh.

**Bẫy:** Nói "PHP đơn luồng nên chỉ xử lý một request". Một process một request, nhưng nhiều process chạy song song.
**Ôn thêm:** [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md)

---

### J-20. So sánh · OPcache của PHP là gì?

**Ý chính cần nói:**
- PHP biên dịch mã nguồn ra opcode rồi Zend VM thực thi. Không có cache thì mỗi request phải parse và biên dịch lại.
- OPcache lưu opcode đã biên dịch trong shared memory, các worker dùng chung (`opcache.memory_consumption` mặc định 128MB).
- `validate_timestamps` (mặc định 1) kiểm file đổi; tắt trên production thì deploy phải reset cache.
- `opcache.preload` (PHP 7.4) nạp sẵn class lúc server start. JIT có từ 8.0, mặc định tắt từ 8.4.

**Trả lời mẫu:** Mỗi lần chạy, PHP phải đọc file, parse thành AST rồi biên dịch ra opcode cho Zend VM chạy. Nếu không có cache thì mỗi request làm lại toàn bộ việc đó cho mọi file của framework. OPcache giải quyết bằng cách giữ opcode đã biên dịch trong shared memory mà mọi worker FPM dùng chung, theo tài liệu mặc định 128MB. Có tham số `opcache.validate_timestamps`, mặc định bật, kiểm file có đổi không sau mỗi `revalidate_freq` giây; trên production người ta thường tắt để khỏi tốn stat file, đổi lại khi deploy phải reset cache hoặc restart FPM. Từ PHP 7.4 có `opcache.preload` để nạp sẵn class ngay khi server khởi động. Còn JIT có từ PHP 8.0, nhưng từ 8.4 mặc định là tắt. Em hiểu lý do: với ứng dụng web điển hình, thời gian nằm ở I/O như DB và mạng, không phải CPU, nên JIT ít giúp.

**Hỏi sâu 1:** OPcache có làm PHP giữ state giữa các request không?
**Trả lời:** Không. OPcache chỉ cache mã đã biên dịch, không cache biến hay object. Mỗi request vẫn khởi tạo container, kết nối DB từ đầu. Muốn boot một lần giữ trong bộ nhớ thì phải dùng mô hình long-running như FrankenPHP worker mode, Swoole, RoadRunner.

**Hỏi sâu 2:** Mô hình long-running của PHP có rủi ro gì?
**Trả lời:** PHP không được thiết kế cho process sống lâu, nên có rủi ro rò bộ nhớ và rò state giữa request: biến static, biến global, cache trong bộ nhớ không được reset. Tài liệu FrankenPHP liệt kê những thứ không tự reset và khuyên giới hạn số request mỗi worker. Đó cũng chính là thế giới Go luôn sống: process lâu dài, state chung, nên phải cẩn thận ngay từ thiết kế.

**Bẫy:** Nhầm OPcache với cache dữ liệu như Redis hay APCu.
**Ôn thêm:** [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md)

---

### J-21. So sánh · Goroutine khác async/await của Node.js thế nào?

**Ý chính cần nói:**
- async/await là coroutine stackless trên một event loop: phải "tô màu" hàm, `async` lan lên mọi hàm gọi nó; không song song.
- Goroutine có stack riêng, mọi hàm đều có thể "chặn"; runtime lo phần non-blocking bên dưới; không phải tô màu hàm.
- Goroutine chạy song song trên nhiều core trong một process; Node cần nhiều process hoặc worker_threads.
- Hệ quả: Go chia sẻ bộ nhớ giữa goroutine nên phải lo data race.

**Trả lời mẫu:** Trong Node, `await` không tạo thread. Nó tách hàm thành phần trước và sau, phần sau chạy như một microtask khi Promise xong, tất cả vẫn trên một event loop. Vì vậy hàm nào có `await` thì phải là `async`, và hàm gọi nó cũng thường phải `async`, người ta gọi là "tô màu hàm". Goroutine thì khác: mỗi goroutine có stack riêng, code viết tuần tự, gọi `db.Query(ctx, ...)` trông như chặn nhưng runtime cho goroutine nghỉ và thread đi làm việc khác. Không phải đánh dấu hàm, không có hai thế giới sync và async. Hơn nữa goroutine chạy song song trên mọi core trong một process, còn Node muốn dùng nhiều core phải chạy nhiều process. Cái giá là Go có data race, Node gần như không vì JS chỉ một thread. Khi port từ NestJS, chỗ `AsyncLocalStorage` để mang correlation id, em thay bằng `context.Context` truyền tường minh.

**Hỏi sâu 1:** Chạy song song ba lời gọi I/O trong Go tương đương `Promise.all` thế nào?
**Trả lời:** Dùng `errgroup.WithContext`: mỗi lời gọi một `g.Go(...)`, rồi `g.Wait()` trả lỗi đầu tiên và context chung bị huỷ để các lời gọi còn lại dừng sớm. Tương đương `Promise.all` nhưng có huỷ thật sự, vì pgx, go-redis, net/http đều nhận context.

**Hỏi sâu 2:** Node có cơ chế huỷ như context không?
**Trả lời:** Có `AbortController`/`AbortSignal`, nhưng phải tự truyền và không phải thư viện nào cũng hỗ trợ. Trong Go, context là quy ước của cả hệ sinh thái: tham số đầu tiên của hàm I/O.

**Bẫy:** Nói "goroutine giống async/await nhưng nhanh hơn". Khác nhau ở mô hình, và chưa có benchmark nào trong dự án để nói nhanh hơn bao nhiêu.
**Ôn thêm:** [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md), [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-22. So sánh · Vì sao binary tĩnh của Go giúp deploy dễ?

**Ý chính cần nói:**
- Linker của Go mặc định tạo binary liên kết tĩnh, chứa luôn runtime; `CGO_ENABLED=0` để chắc chắn không phụ thuộc libc.
- Deploy chỉ cần copy một file; không cần cài runtime (Node, PHP + FPM + nginx), không cần `node_modules`.
- Image container nhỏ (distroless hoặc scratch), ít bề mặt tấn công, khởi động nhanh.
- Cross-compile dễ bằng `GOOS`/`GOARCH`. Nói thật: repo Go của dự án chưa có Dockerfile.

**Trả lời mẫu:** Theo FAQ của Go, linker mặc định tạo ra binary liên kết tĩnh, đã chứa sẵn runtime Go. Muốn chắc chắn không phụ thuộc thư viện C của hệ thống thì build với `CGO_ENABLED=0`. Kết quả là deploy chỉ cần một file thực thi: không phải cài Node và `node_modules` như NestJS, không phải cài PHP, FPM, nginx như PHP. Với container, em có thể dùng multi-stage build, stage cuối là image distroless hoặc scratch chỉ chứa binary, image nhỏ, không có shell nên ít thứ để tấn công. Cross-compile cũng rất dễ, ví dụ `GOOS=windows GOARCH=amd64 go build`, rất hợp với sản phẩm EDR có agent chạy cả Windows lẫn Linux. Nói thật về dự án: repo Go hiện chưa có Dockerfile, môi trường dev chạy bằng docker compose nằm ở repo Nest. Nếu viết, em sẽ làm multi-stage, binary tĩnh, chạy user non-root.

**Hỏi sâu 1:** Lúc nào không tắt được cgo?
**Trả lời:** Khi cần thư viện C (ví dụ một số driver đặc thù) hoặc khi chạy race detector, vì `-race` cần cgo. Khi đó binary phụ thuộc libc, image runtime phải có libc tương thích.

**Hỏi sâu 2:** Binary lớn có phải vấn đề không?
**Trả lời:** Binary Go lớn hơn script vì chứa runtime và thông tin kiểu, có thể bỏ bớt thông tin debug bằng `-ldflags=-w`. Nhưng so với image Node có cả runtime và hàng trăm MB `node_modules` thì vẫn gọn hơn nhiều.

**Bẫy:** Nói "dự án em build image distroless". Repo Go chưa có Dockerfile.
**Ôn thêm:** [So sánh Go, Node.js, PHP](03-so-sanh-go-node-php.md), [Linux, Docker, Git](08-linux-docker-git.md)

---

## Phần 4. Mạng, HTTP, TLS

### J-23. Mạng · TCP và UDP khác nhau thế nào?

**Ý chính cần nói:**
- TCP: có kết nối (bắt tay), stream byte tin cậy, đúng thứ tự, có flow control và congestion control, có thể bị head-of-line blocking.
- UDP: không kết nối, không đảm bảo tới nơi hay đúng thứ tự, giữ ranh giới từng gói, không có congestion control sẵn.
- Dùng TCP cho HTTP/1.1, HTTP/2, DB, MQ; UDP cho DNS, streaming, game, và QUIC (HTTP/3) dựng trên UDP.
- TCP là stream nên ứng dụng phải tự đóng khung message (framing).

**Trả lời mẫu:** TCP là giao thức có kết nối: hai bên bắt tay trước, sau đó truyền một dòng byte tin cậy, mất gói thì gửi lại, đến đúng thứ tự, có flow control để không làm tràn bên nhận và congestion control để không làm nghẽn mạng. UDP thì gửi từng datagram độc lập, không bắt tay, không đảm bảo tới nơi hay đúng thứ tự, nhưng giữ ranh giới từng gói và độ trễ thấp. Nên HTTP, kết nối PostgreSQL, RabbitMQ đều chạy trên TCP; DNS mặc định dùng UDP cổng 53; HTTP/3 chạy trên QUIC, mà QUIC dựng trên UDP để tự làm phần tin cậy theo từng stream, tránh việc mất một gói làm mọi stream phải chờ. Một điểm hay bị quên: TCP là stream byte chứ không phải message, gọi `Write` hai lần bên kia có thể đọc ra trong một lần `Read`, nên giao thức trên TCP phải có framing, ví dụ prefix độ dài.

**Hỏi sâu 1:** Head-of-line blocking ở TCP là gì?
**Trả lời:** TCP phải giao byte đúng thứ tự, nên khi một gói bị mất, mọi dữ liệu đến sau nó dù đã tới vẫn phải đợi gói đó được gửi lại. Với HTTP/2 ghép nhiều stream trên một kết nối TCP, mất một gói làm mọi stream cùng chờ. QUIC giải quyết bằng stream độc lập ở tầng transport.

**Hỏi sâu 2:** Nagle là gì, Go có bật không?
**Trả lời:** Thuật toán Nagle gom các lần ghi nhỏ thành gói lớn hơn để đỡ tốn băng thông, nhưng kết hợp với delayed ACK có thể gây trễ hàng chục tới hàng trăm ms cho giao thức request/response nhỏ. Tài liệu `net.TCPConn.SetNoDelay` nói mặc định là true, tức Go tắt Nagle, dữ liệu gửi ngay sau `Write`.

**Bẫy:** Nói UDP "nhanh hơn" một cách tuyệt đối. Nó ít việc hơn, nhưng phần tin cậy nếu cần thì ứng dụng phải tự làm.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-24. Mạng · Mô tả bắt tay 3 bước và đóng kết nối TCP.

**Ý chính cần nói:**
- Mở: client gửi SYN, server trả SYN-ACK, client gửi ACK. Hai bên trao số thứ tự khởi đầu.
- Đóng 4 bước: bên chủ động gửi FIN, bên kia ACK (vào CLOSE_WAIT), bên kia gửi FIN khi ứng dụng gọi close, bên chủ động ACK và vào TIME_WAIT chờ 2×MSL.
- TIME_WAIT nhiều ở phía chủ động đóng; CLOSE_WAIT nhiều ở server gần như luôn là bug ứng dụng quên close.

**Trả lời mẫu:** Để mở kết nối TCP, client gửi SYN kèm số thứ tự khởi đầu của nó, server trả SYN-ACK kèm số thứ tự của server và xác nhận số của client, rồi client gửi ACK. Sau ba bước đó cả hai vào trạng thái ESTABLISHED. Đóng kết nối thì mỗi chiều đóng riêng nên có bốn bước: bên muốn đóng gửi FIN, bên kia ACK và chuyển sang CLOSE_WAIT, đợi tới khi ứng dụng bên đó gọi close mới gửi FIN của mình, bên đóng trước ACK lần cuối rồi nằm ở TIME_WAIT một khoảng 2×MSL. TIME_WAIT tồn tại để nếu ACK cuối bị mất thì còn trả lời được FIN gửi lại, và để gói trễ của kết nối cũ không lẫn vào kết nối mới cùng địa chỉ cổng. Từ đây có một mẹo debug: thấy server có nhiều socket CLOSE_WAIT thì gần như chắc là ứng dụng quên đóng, trong Go hay gặp nhất là quên `resp.Body.Close()` khi gọi HTTP ra ngoài.

**Hỏi sâu 1:** Nhiều TIME_WAIT ở client gọi API ngoài gây ra chuyện gì?
**Trả lời:** Mỗi kết nối ra ngoài chiếm một cổng nguồn tạm (dải mặc định khoảng 28 nghìn cổng). Mở rồi đóng liên tục tới cùng một đích để lại nhiều TIME_WAIT và có thể cạn cổng. Cách chữa là tái sử dụng kết nối: dùng chung một `http.Client`, chỉnh `MaxIdleConnsPerHost` của Transport (mặc định chỉ 2), và luôn đọc hết rồi đóng body để kết nối được trả về pool.

**Hỏi sâu 2:** SYN flood là gì?
**Trả lời:** Kẻ tấn công gửi rất nhiều SYN mà không gửi ACK cuối, làm đầy hàng đợi kết nối nửa mở (SYN queue). Linux có `tcp_syncookies` mặc định bật, khi hàng đợi tràn thì mã hoá trạng thái vào số thứ tự để không phải giữ chỗ.

**Bẫy:** Đảo ngược CLOSE_WAIT với TIME_WAIT. Nhớ: CLOSE_WAIT là "mình chưa close", TIME_WAIT là "mình đã close trước".
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-25. Mạng · HTTP/1.1 và HTTP/2 khác nhau cơ bản thế nào?

**Ý chính cần nói:**
- HTTP/1.1: dạng text, mỗi kết nối tại một thời điểm một request chờ một response (pipelining gần như không dùng), nên trình duyệt mở nhiều kết nối song song.
- HTTP/2: framing nhị phân, nhiều stream song song trên **một** kết nối (multiplexing), nén header HPACK, flow control theo stream.
- HTTP/2 vẫn dính head-of-line blocking ở tầng TCP; HTTP/3 chạy trên QUIC giải quyết.
- Trên TLS, chọn HTTP/2 bằng ALPN "h2". gRPC chạy trên HTTP/2.

**Trả lời mẫu:** HTTP/1.1 là giao thức text, kết nối mặc định được giữ lại (keep-alive) nhưng tại một thời điểm mỗi kết nối chỉ xử lý một request và phải đợi response. Pipelining có trong chuẩn nhưng response phải đúng thứ tự nên gần như không ai dùng, vì vậy trình duyệt mở nhiều kết nối song song tới một host. HTTP/2 đổi sang framing nhị phân, mỗi request là một stream, nhiều stream chạy xen kẽ trên cùng một kết nối TCP. Header được nén bằng HPACK, có flow control cho từng stream và cả kết nối. Kết quả là ít kết nối hơn và không bị request chậm chặn request khác ở tầng HTTP. Tuy vậy mất một gói TCP thì mọi stream vẫn chờ, đó là lý do HTTP/3 chuyển sang QUIC trên UDP. Khi chạy qua TLS, hai bên thoả thuận dùng HTTP/2 bằng ALPN với giá trị "h2". gRPC mà JD nhắc tới cũng chạy trên HTTP/2.

**Hỏi sâu 1:** Server `net/http` của Go có hỗ trợ HTTP/2 không?
**Trả lời:** Có, `net/http` tự hỗ trợ HTTP/2 khi chạy TLS. Go 1.24 thêm cấu hình HTTP/2 không mã hoá kiểu "prior knowledge" qua `Server.Protocols`. Dự án em hiện chạy HTTP/1.1 thuần sau reverse proxy, không tự bật TLS trong process Go.

**Hỏi sâu 2:** Vì sao kênh agent EDR hay chọn HTTP/2 (gRPC) hoặc WebSocket chứ không phải HTTP/1.1 request thường?
**Trả lời:** Agent cần kênh hai chiều sống lâu: gửi telemetry lên và nhận lệnh xuống bất kỳ lúc nào. gRPC bidi stream trên HTTP/2 cho multiplex nhiều luồng trên một kết nối, có PING keepalive sẵn. WebSocket qua proxy doanh nghiệp dễ hơn nhưng phải tự định nghĩa framing, ACK. Dự án em chưa dùng gRPC; phần realtime dự định (SP6) là Socket.IO tự viết, vẫn chưa làm.

**Bẫy:** Nói HTTP/2 "hết head-of-line blocking". Hết ở tầng HTTP, còn ở tầng TCP.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-26. Mạng · Các nhóm status code và những mã hay dùng?

**Ý chính cần nói:**
- 2xx thành công (200, 201 kèm `Location`, 202 việc chạy nền, 204 không có body); 3xx chuyển hướng/cache (304); 4xx lỗi phía client; 5xx lỗi phía server.
- 401 là chưa xác thực hoặc token sai; 403 là đã biết là ai nhưng không có quyền.
- 409 xung đột trạng thái, 422 dữ liệu không xử lý được, 429 quá giới hạn kèm `Retry-After`.
- 502/503/504: lỗi ở gateway, service tạm không sẵn sàng, gateway timeout.

**Trả lời mẫu:** Status code chia theo chữ số đầu: 2xx là thành công, 3xx là chuyển hướng hoặc dùng cache, 4xx là lỗi do client, 5xx là lỗi phía server. Những mã em dùng nhiều: 200, 201 Created khi tạo tài nguyên kèm header `Location`, 202 Accepted khi việc chạy nền, 204 khi không có body. 400 khi request sai định dạng. 401 khi chưa đăng nhập hoặc token không hợp lệ, còn 403 khi đã biết là ai nhưng không đủ quyền. 404, 409 Conflict khi xung đột trạng thái, 422 khi dữ liệu hợp lệ cú pháp nhưng không xử lý được, 429 Too Many Requests kèm `Retry-After` khi bị rate limit. Phía server có 500, 502, 503, 504. Trong dự án, cơ chế Idempotency-Key ở [`internal/platform/idempotency/idempotency.go`](../../internal/platform/idempotency/idempotency.go) dùng đúng hai mã: cùng key nhưng body khác thì 422, cùng key mà request trước còn đang xử lý thì 409. Endpoint readiness trả 503 khi phụ thuộc như Elasticsearch chết.

**Hỏi sâu 1:** Tài nguyên của người khác thì trả 403 hay 404?
**Trả lời:** Cả hai đều hợp lệ. RFC 9110 cho phép trả 404 khi server không muốn tiết lộ tài nguyên có tồn tại hay không, chống dò ID. Dự án em vì phải giữ hành vi giống Nest 1:1 nên guard ownership trả 403 khi không phải chủ ([`internal/platform/guard/chusohuu.go`](../../internal/platform/guard/chusohuu.go)).

**Hỏi sâu 2:** Lỗi nên trả body dạng gì?
**Trả lời:** Chuẩn hiện tại là RFC 9457 Problem Details, `application/problem+json` với `type`, `title`, `status`, `detail`, `instance`, và không lộ stack trace. Dự án em thì giữ nguyên envelope `{msg, ...}` của Nest vì frontend không được sửa, nên chưa theo RFC 9457.

**Bẫy:** Dùng 401 cho trường hợp thiếu quyền, hoặc trả 200 kèm `{"error": ...}` cho mọi lỗi.
**Ôn thêm:** [API, Auth, OWASP](07-api-auth-owasp.md), [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-27. Mạng · TLS mang lại những gì?

**Ý chính cần nói:**
- Bảo mật (confidentiality): dữ liệu được mã hoá, người nghe lén không đọc được.
- Toàn vẹn (integrity): dữ liệu bị sửa trên đường sẽ bị phát hiện (AEAD).
- Xác thực (authentication): client xác minh server qua chứng chỉ X.509 và chuỗi tin cậy tới CA; server chứng minh giữ private key bằng chữ ký CertificateVerify.
- TLS 1.3: bắt tay 1-RTT, chỉ còn trao đổi khoá có forward secrecy và cipher AEAD, mã hoá mọi thứ sau ServerHello.

**Trả lời mẫu:** TLS cho ba thứ. Một là bảo mật: sau khi bắt tay, dữ liệu được mã hoá bằng khoá phiên nên người nghe lén không đọc được. Hai là toàn vẹn: TLS 1.3 chỉ dùng cipher AEAD như AES-GCM hay ChaCha20-Poly1305, dữ liệu bị sửa trên đường sẽ không giải mã được. Ba là xác thực: server gửi chứng chỉ, client kiểm chuỗi chứng chỉ tới một CA mình tin và kiểm tên miền, server còn ký lên toàn bộ nội dung bắt tay bằng private key (thông điệp CertificateVerify) để chứng minh nó thật sự giữ khoá. Với TLS 1.3, client gửi luôn phần trao đổi khoá trong ClientHello nên bắt tay chỉ mất một vòng, mọi thứ sau ServerHello kể cả chứng chỉ đều được mã hoá, và chỉ còn trao đổi khoá kiểu ECDHE nên có forward secrecy: lộ private key sau này cũng không giải mã được phiên cũ. Trong Go, `crypto/tls` mặc định MinVersion là TLS 1.2.

**Hỏi sâu 1:** Forward secrecy nghĩa là gì?
**Trả lời:** Khoá phiên được sinh từ cặp khoá tạm thời (ephemeral) mỗi phiên, không suy ra từ private key dài hạn của server. Kẻ tấn công ghi lại lưu lượng hôm nay rồi sau này lấy được private key cũng không giải mã được. TLS 1.3 bỏ hẳn trao đổi khoá RSA tĩnh nên forward secrecy là bắt buộc.

**Hỏi sâu 2:** TLS 1.3 nhanh hơn 1.2 ở đâu?
**Trả lời:** TLS 1.2 bắt tay đầy đủ mất hai vòng, TLS 1.3 chỉ một vòng vì client đoán trước nhóm khoá và gửi key share ngay. Ngoài ra có resumption bằng PSK và tuỳ chọn 0-RTT, nhưng dữ liệu 0-RTT không chống replay nên chỉ dùng cho request idempotent.

**Bẫy:** Nói TLS chỉ để "mã hoá". Thiếu phần xác thực là thiếu ý quan trọng nhất: mã hoá với một kẻ giả mạo thì vô nghĩa.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md)

---

### J-28. Mạng · mTLS thêm gì so với TLS thường?

**Ý chính cần nói:**
- TLS thường chỉ client xác thực server. mTLS thêm chiều ngược lại: server yêu cầu và xác thực chứng chỉ của client.
- Trong bắt tay TLS 1.3: server gửi CertificateRequest, client gửi Certificate và CertificateVerify (chữ ký chứng minh giữ private key), server kiểm chuỗi với CA tin cậy của client.
- Go: `tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}`.
- Dùng cho máy với máy: agent EDR, service mesh. Dự án em chưa có mTLS.

**Trả lời mẫu:** Với TLS thường chỉ có client kiểm danh tính server. mTLS là mutual TLS, server cũng đòi client trình chứng chỉ. Trong bắt tay TLS 1.3, server gửi thêm thông điệp CertificateRequest, client trả Certificate cùng CertificateVerify, tức chữ ký bằng private key của client lên nội dung bắt tay, server kiểm chuỗi chứng chỉ đó với tập CA mà nó tin dành cho client. Nhờ vậy danh tính client được xác lập ngay ở tầng kết nối, trước khi có request nào. Trong Go cấu hình là `ClientAuth: tls.RequireAndVerifyClientCert` và `ClientCAs` là pool CA của client. Với sản phẩm EDR, mỗi agent có một chứng chỉ riêng chứa agent ID, server đọc danh tính từ chứng chỉ đã xác minh. Nói thật là dự án flash-sale-golang của em chưa có TLS hay mTLS ở server Go, vì nó đứng sau proxy và phục vụ trình duyệt. Em đã đọc cách cấu hình và các điểm cần lo như thu hồi và xoay vòng chứng chỉ.

**Hỏi sâu 1:** mTLS khác gì so với gửi API key trong header?
**Trả lời:** API key là bí mật dùng chung, bị lộ ở đâu thì ai cũng dùng được, và phải gửi mỗi request. Với mTLS, private key không bao giờ rời máy client, server chỉ thấy chữ ký; kẻ nghe lén không lấy được gì để dùng lại. Ngoài ra xác thực xảy ra ở tầng kết nối nên request không xác thực bị chặn trước khi vào ứng dụng.

**Hỏi sâu 2:** Một agent bị thu hồi thì làm sao chặn nó?
**Trả lời:** Ngoài chứng chỉ ngắn hạn, server giữ danh sách serial bị thu hồi và kiểm trong callback `VerifyConnection` của `tls.Config`. Tài liệu Go nói `VerifyConnection` chạy cho mọi kết nối kể cả kết nối resume, còn `VerifyPeerCertificate` không chạy khi resume, nên kiểm thu hồi phải đặt ở `VerifyConnection`. Kết nối đang mở thì phải chủ động đóng thêm ở tầng ứng dụng.

**Bẫy:** Nói "mTLS là mã hoá hai lần". Mã hoá vẫn một lần, cái thêm là xác thực client.
**Ôn thêm:** [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [API, Auth, OWASP](07-api-auth-owasp.md)

---

## Phần 5. PostgreSQL

### J-29. PostgreSQL · Primary key và foreign key là gì?

**Ý chính cần nói:**
- Primary key: định danh duy nhất mỗi dòng, ngầm là UNIQUE + NOT NULL, PostgreSQL tự tạo index B-tree.
- Foreign key: cột tham chiếu PK/UNIQUE của bảng khác, DB đảm bảo không có tham chiếu mồ côi; có hành vi ON DELETE CASCADE/RESTRICT.
- PostgreSQL **không tự tạo index** cho cột FK ở bảng con: xoá dòng cha sẽ quét bảng con.
- Chọn khoá: bigint identity hoặc UUIDv7 (tăng theo thời gian) tốt cho B-tree hơn UUIDv4 ngẫu nhiên.

**Trả lời mẫu:** Primary key xác định duy nhất một dòng, tương đương UNIQUE cộng NOT NULL, và PostgreSQL tự tạo index cho nó. Foreign key là cột trỏ tới khoá của bảng khác, DB sẽ từ chối dữ liệu trỏ tới dòng không tồn tại, và có thể khai hành vi khi dòng cha bị xoá như CASCADE hay RESTRICT. Một điểm hay bị quên là theo tài liệu, PostgreSQL không tự tạo index cho cột FK ở phía bảng con. Trong schema dự án em có ví dụ: `marketing.voucher_wallets` có FK `coupon_id` trỏ sang `coupons` với ON DELETE CASCADE, nhưng index duy nhất chứa `coupon_id` là unique `(user_id, coupon_id)`, tức `coupon_id` đứng thứ hai. Nên xoá một coupon thì PostgreSQL phải quét cả bảng ví voucher để tìm dòng con mà cascade. Về loại khoá, phần lớn bảng trong [`db/schema.sql`](../../db/schema.sql) dùng UUID sinh bởi `uuid_generate_v7()`, Go tự sinh UUIDv7 ở [`internal/platform/uuidv7`](../../internal/platform/uuidv7), còn outbox dùng bigint sequence.

**Hỏi sâu 1:** Vì sao UUIDv7 tốt hơn UUIDv4 làm khoá chính?
**Trả lời:** UUIDv4 ngẫu nhiên nên mỗi lần chèn rơi vào một trang lá bất kỳ của B-tree, gây nhiều page split và working set index không vừa cache. UUIDv7 có 48 bit đầu là timestamp mili giây nên tăng dần, giống bigint, luôn chèn vào phía phải cây. Lại vẫn sinh được ở tầng ứng dụng trước khi INSERT. PG18 đã có hàm `uuidv7()` sẵn. Đổi lại, UUIDv7 lộ thời điểm tạo.

**Hỏi sâu 2:** Natural key và surrogate key chọn cái nào?
**Trả lời:** Natural key là dữ liệu nghiệp vụ như email; surrogate key là ID vô nghĩa do hệ thống sinh. Em dùng surrogate làm PK vì natural key có thể đổi (người dùng đổi email), rồi đặt UNIQUE trên natural key để giữ ràng buộc. Schema dự án làm vậy: PK là uuid, còn `users.email` có UNIQUE riêng.

**Bẫy:** Nghĩ FK tự có index như MySQL InnoDB. Ở PostgreSQL phải tự tạo.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

### J-30. PostgreSQL · Chuẩn hoá dữ liệu (normalization) là gì?

**Ý chính cần nói:**
- Mục tiêu: mỗi sự thật lưu một chỗ, tránh dữ liệu trùng gây bất thường khi thêm, sửa, xoá.
- 1NF giá trị nguyên tử, không nhóm lặp; 2NF không phụ thuộc vào một phần khoá ghép; 3NF không phụ thuộc bắc cầu qua cột không khoá.
- Bảng ghi (nguồn sự thật) nên chuẩn hoá tới 3NF; denormalize có chủ đích cho đường đọc nóng.
- Dự án: `catalog.product_view` là read model denormalized, được cập nhật từ dữ liệu gốc.

**Trả lời mẫu:** Chuẩn hoá là tổ chức bảng sao cho mỗi thông tin chỉ lưu ở một nơi, để khi sửa không phải sửa nhiều chỗ và không bị lệch. 1NF yêu cầu mỗi ô là một giá trị nguyên tử, không nhét danh sách vào một cột. 2NF yêu cầu cột không khoá phụ thuộc vào toàn bộ khoá chứ không chỉ một phần của khoá ghép. 3NF yêu cầu không có phụ thuộc bắc cầu, ví dụ bảng đơn hàng không nên lưu tên shop nếu đã có `shop_id`, vì tên shop phụ thuộc vào shop chứ không phụ thuộc vào đơn. Nhưng chuẩn hoá quá mức thì đường đọc phải join nhiều bảng. Dự án em cân bằng: bảng ghi như products, shops được chuẩn hoá, còn `catalog.product_view` là bảng đọc gom sẵn tên shop, giá, rating, số đã bán vào một dòng cho listing và tìm kiếm, được consumer bên Nest dựng lại qua RabbitMQ.

**Hỏi sâu 1:** Denormalize thì làm sao giữ dữ liệu đồng bộ?
**Trả lời:** Có vài cách: cập nhật trong cùng transaction với bảng gốc (đơn giản nhưng ghi chậm hơn), cập nhật bất đồng bộ qua sự kiện như dự án (ghi outbox trong transaction rồi consumer rebuild, chấp nhận trễ một chút), hoặc materialized view refresh định kỳ. Quan trọng là xác định bảng nào là nguồn sự thật và bảng denormalized luôn dựng lại được từ đó.

**Hỏi sâu 2:** Lưu mảng hay JSON trong một cột có vi phạm 1NF không?
**Trả lời:** Về lý thuyết là có. Thực tế PostgreSQL có `uuid[]` và `jsonb` kèm GIN index, hợp cho dữ liệu đọc nhiều, cấu trúc linh hoạt. Đổi lại mảng không có FK cho từng phần tử. Dự án dùng `category_path uuid[]` và `sku_attributes jsonb` trong `product_view`, đều có GIN index, và chấp nhận vì đây là bảng đọc dựng lại được.

**Bẫy:** Nói "chuẩn hoá càng cao càng tốt". Phải nói được khi nào denormalize và trả giá gì.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

### J-31. PostgreSQL · Index là gì? Khi nào nên và không nên tạo?

**Ý chính cần nói:**
- Index là cấu trúc phụ giúp tìm dòng mà không quét cả bảng, giống mục lục sách. Mặc định là B-tree.
- Nên tạo cho cột hay xuất hiện trong WHERE, JOIN, ORDER BY với độ chọn lọc cao; cho FK phía con.
- Không nên: bảng nhỏ, cột độ chọn lọc thấp (boolean), cột hiếm khi lọc; mỗi index tốn chi phí ghi, dung lượng, có thể chặn HOT update.
- Hàm trên cột (`lower(email)`, `date(created_at)`) làm index thường không dùng được, cần expression index.

**Trả lời mẫu:** Index là một cấu trúc dữ liệu tách riêng, lưu giá trị cột kèm con trỏ tới dòng trong bảng, giúp PostgreSQL tìm nhanh mà không phải quét toàn bộ. Loại mặc định là B-tree, ngoài ra có GIN cho mảng, jsonb, full-text, BRIN cho dữ liệu theo thời gian, Hash, GiST. Em tạo index cho cột hay lọc, join, sắp xếp mà mỗi giá trị chỉ khớp một phần nhỏ số dòng. Nhưng index không miễn phí: mỗi INSERT phải ghi thêm vào mọi index, UPDATE đụng cột có index thì không được HOT update, tốn dung lượng và RAM. Bảng nhỏ thì planner thường quét thẳng vì rẻ hơn, cột boolean một giá trị chiếm đa số thì index gần như vô dụng. Schema dự án có ví dụ index thừa: `platform.file_objects` có cả `file_objects_checksum_idx` thường và `file_objects_checksum_key` unique trên cùng cột checksum, cái unique đã đủ phục vụ tra cứu nên cái kia chỉ tốn chi phí ghi.

**Hỏi sâu 1:** Làm sao biết index nào không được dùng?
**Trả lời:** Xem `pg_stat_user_indexes.idx_scan`: bằng 0 sau một thời gian dài là ứng viên xoá. Nhưng phải nhớ index phục vụ UNIQUE hay PK vẫn cần dù `idx_scan` bằng 0, và số liệu này tính theo từng node, replica phải xem riêng. Xoá thì dùng `DROP INDEX CONCURRENTLY` để không khoá ghi.

**Hỏi sâu 2:** Có index mà truy vấn `WHERE lower(email) = $1` vẫn quét bảng, vì sao?
**Trả lời:** Index trên `email` lưu giá trị gốc, không lưu `lower(email)`, nên planner không dùng được. Cần expression index `CREATE INDEX ON users (lower(email))` và truy vấn phải viết đúng biểu thức đó; hàm dùng trong index phải IMMUTABLE. Tương tự `WHERE date(created_at) = ...` nên viết lại thành khoảng `created_at >= x AND created_at < y`.

**Bẫy:** Nói "thêm index luôn làm nhanh hơn". Chậm ghi, và planner có thể không dùng nếu thấy seq scan rẻ hơn.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

### J-32. PostgreSQL · Vì sao B-tree index tìm nhanh?

**Ý chính cần nói:**
- B-tree là cây cân bằng, mỗi node là một trang 8kB chứa rất nhiều khoá, nên cây rất thấp: tìm một giá trị chỉ đi qua vài trang.
- Khoá trong trang lá được sắp thứ tự và các trang lá nối nhau, nên quét khoảng và ORDER BY đọc tuần tự được.
- Hỗ trợ `=`, `<`, `>`, `BETWEEN`, `IN`, `IS NULL`, và trả dữ liệu đã sắp xếp (tránh bước sort).
- Trang lá chứa (khoá, TID) trỏ về heap; nếu mọi cột cần đều có trong index thì có thể index-only scan.

**Trả lời mẫu:** B-tree của PostgreSQL là cây cân bằng (biến thể Lehman–Yao), mỗi node là một trang 8kB. Vì một trang chứa được rất nhiều khoá, độ cao của cây tăng theo logarit với hệ số rất lớn, nên dù bảng hàng chục triệu dòng, tìm một giá trị cũng chỉ đi từ gốc xuống lá qua vài trang, thay vì đọc cả bảng. Ở tầng lá, khoá được sắp thứ tự và các trang lá liên kết với nhau, nên điều kiện khoảng như `created_at > x` chỉ cần tìm điểm bắt đầu rồi đọc tiếp sang phải, và `ORDER BY` theo cột index thì dữ liệu ra sẵn thứ tự, không cần sort, cộng thêm `LIMIT` là dừng sớm. Mỗi mục ở lá gồm khoá và TID trỏ tới vị trí dòng trong heap. Dự án em đo được hiệu ứng này: trang đầu listing đi bằng Index Scan trên `idx_pv_listing` lấy 21 dòng hết 0,07 ms, ghi trong [`docs/superpowers/research/2026-09-21-sp1c-khao-sat.md`](../superpowers/research/2026-09-21-sp1c-khao-sat.md).

**Hỏi sâu 1:** Index-only scan là gì, điều kiện để có?
**Trả lời:** Là khi mọi cột truy vấn cần đều nằm trong index nên không phải đọc heap. Nhưng vì MVCC, PostgreSQL phải biết dòng có hiển thị với transaction hiện tại không, nên chỉ bỏ qua heap được với những trang được đánh dấu all-visible trong visibility map; nếu không sẽ thấy "Heap Fetches" trong EXPLAIN. Có thể thêm cột phụ vào index bằng `INCLUDE` để phục vụ index-only scan.

**Hỏi sâu 2:** B-tree có dùng cho `LIKE '%abc%'` được không?
**Trả lời:** Không. B-tree chỉ dùng được cho tiền tố `LIKE 'abc%'`, và cả trường hợp đó cũng cần collation C hoặc opclass `text_pattern_ops`. Tìm chuỗi con ở giữa cần extension pg_trgm với GIN hoặc GiST, hoặc full-text search.

**Bẫy:** Nói B-tree là "binary tree". Nó là cây nhiều nhánh, mỗi node là một trang.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

### J-33. PostgreSQL · Index nhiều cột thì thứ tự cột quan trọng thế nào?

**Ý chính cần nói:**
- Index `(a, b, c)` sắp xếp theo a trước, rồi b trong cùng a, rồi c. Hiệu quả nhất khi lọc trên các cột đầu (leftmost prefix).
- Quy tắc thực dụng: cột so sánh `=` trước, cột ORDER BY tiếp theo đúng chiều, cột lọc khoảng cuối, thêm `id` làm tie-breaker cho keyset.
- PG18 có skip scan cho trường hợp thiếu điều kiện ở cột đầu, nhưng chỉ có lợi khi cột đầu ít giá trị, không thay thiết kế đúng.
- Ví dụ dự án: `idx_pv_listing (status, deleted, created_at DESC, id DESC)`.

**Trả lời mẫu:** Index nhiều cột giống danh bạ sắp theo họ rồi tới tên: tìm theo họ thì nhanh, tìm chỉ theo tên thì phải lật cả cuốn. Tài liệu PostgreSQL nói B-tree nhiều cột hiệu quả nhất khi có điều kiện trên các cột đầu, điều kiện `=` ở các cột đầu cùng điều kiện khoảng ở cột tiếp theo sẽ giới hạn phần index phải quét. Nên em xếp: cột lọc bằng `=` trước, rồi cột dùng để sắp xếp đúng chiều, cột lọc khoảng để cuối, và nếu phân trang keyset thì thêm `id` làm cột phân xử. Index listing của dự án là ví dụ: `idx_pv_listing ON catalog.product_view (status, deleted, created_at DESC, id DESC)`. Truy vấn lọc `status = 1 AND deleted = 0` rồi `ORDER BY created_at DESC, id DESC LIMIT 21` đi thẳng theo index, không sort. PG18 có thêm skip scan để dùng được index khi thiếu điều kiện ở cột đầu, nhưng nó chỉ có lợi khi cột đầu có ít giá trị phân biệt.

**Hỏi sâu 1:** Có index `(a, b)` rồi thì có cần index `(a)` riêng không?
**Trả lời:** Thường là không, vì `(a, b)` đã phục vụ được truy vấn chỉ lọc theo `a`. Schema dự án có ví dụ thừa: `cart_items_cart_id_idx (cart_id)` bị bao bởi `cart_items_cart_id_sku_id_idx (cart_id, sku_id)`. Ngoại lệ là khi index đơn nhỏ hơn đáng kể và truy vấn chỉ theo `a` cực nóng, nhưng phải đo mới quyết.

**Hỏi sâu 2:** `DESC` trong định nghĩa index có cần không?
**Trả lời:** B-tree quét được cả hai chiều nên index một cột `ASC` vẫn phục vụ `ORDER BY ... DESC`. `DESC` chỉ cần khi trộn chiều, ví dụ `ORDER BY a ASC, b DESC`. Còn phải chú ý NULL: `DESC` mặc định là `NULLS FIRST`, nên cột nullable như `avg_rating` sẽ đưa dòng chưa có rating lên đầu nếu không ghi rõ `NULLS LAST`. Khảo sát của dự án ghi nhận đúng hiện tượng này ở sort popular.

**Bẫy:** Nói "thứ tự cột không quan trọng vì planner tự sắp xếp lại". Planner không đổi được thứ tự vật lý của index.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

### J-34. PostgreSQL · Transaction và ACID là gì? PostgreSQL mặc định isolation level nào?

**Ý chính cần nói:**
- ACID: Atomicity (tất cả hoặc không gì), Consistency (ràng buộc luôn đúng), Isolation (transaction đồng thời không thấy trạng thái dở của nhau), Durability (đã commit thì không mất, nhờ WAL).
- Mặc định Read Committed: **mỗi câu lệnh** thấy snapshot tại lúc câu lệnh bắt đầu; không có dirty read.
- Repeatable Read của PostgreSQL: snapshot cả transaction, không phantom (mạnh hơn chuẩn); Serializable dùng SSI, có thể lỗi 40001 phải retry.
- Ở Read Committed, `UPDATE ... SET stock = stock - 1 WHERE id = $1 AND stock > 0` vẫn an toàn vì WHERE được đánh giá lại trên bản mới.

**Trả lời mẫu:** Transaction là nhóm thao tác được coi như một đơn vị. ACID gồm: Atomicity, tất cả thành công hoặc rollback hết; Consistency, mọi ràng buộc như FK, CHECK vẫn đúng; Isolation, transaction đồng thời không thấy trạng thái dở của nhau; Durability, đã commit thì không mất, nhờ WAL. PostgreSQL mặc định Read Committed: mỗi câu lệnh thấy dữ liệu đã commit lúc câu lệnh bắt đầu, không có dirty read, nhưng hai câu SELECT trong cùng transaction có thể thấy khác nhau. Điểm em thấy quan trọng là khi UPDATE gặp dòng đang bị transaction khác sửa, nó chờ, rồi đánh giá lại điều kiện WHERE trên phiên bản mới. Vì vậy câu trừ tồn kho có điều kiện `WHERE stock > 0` là an toàn không bán âm. Trong code Go của dự án, spec quy định store method nhận `pgx.Tx` chứ không nhận pool, để nghiệp vụ và ghi outbox luôn cùng một transaction.

**Hỏi sâu 1:** Vậy SELECT rồi mới UPDATE có vấn đề gì?
**Trả lời:** Đó là lost update: hai transaction cùng đọc `stock = 1`, cùng thấy còn hàng, cùng trừ. Muốn đọc rồi quyết định thì phải khoá dòng bằng `SELECT ... FOR UPDATE`, hoặc gộp kiểm tra vào chính câu UPDATE có điều kiện rồi xem số dòng bị ảnh hưởng hay `RETURNING`. Dự án có `SELECT id ... FOR UPDATE` khi vote review trong [`db/query/catalog/review.sql`](../../db/query/catalog/review.sql).

**Hỏi sâu 2:** Repeatable Read khác Read Committed thế nào khi có xung đột?
**Trả lời:** Ở Repeatable Read cả transaction dùng một snapshot. Nếu nó cố UPDATE một dòng đã bị transaction khác commit thay đổi sau snapshot, PostgreSQL báo lỗi 40001 "could not serialize access due to concurrent update" thay vì chờ rồi đánh giá lại. Ứng dụng phải retry cả transaction từ đầu, không chỉ câu lỗi.

**Bẫy:** Nói PostgreSQL mặc định Repeatable Read (đó là MySQL InnoDB), hoặc nói Read Uncommitted của PostgreSQL cho dirty read.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

### J-35. PostgreSQL · EXPLAIN dùng để làm gì? Đọc cơ bản thế nào?

**Ý chính cần nói:**
- `EXPLAIN` cho xem plan planner chọn với chi phí **ước lượng**; `EXPLAIN ANALYZE` chạy thật và cho thời gian, số dòng thực tế.
- Mỗi node có `cost=khởi động..tổng`, `rows` ước lượng; với ANALYZE có `actual time`, `rows`, `loops` (rows và time là trung bình mỗi loop).
- Đọc từ node trong cùng ra; so rows ước lượng với thực tế; chú ý Seq Scan trên bảng lớn, `Rows Removed by Filter` lớn, sort tràn đĩa.
- `EXPLAIN ANALYZE` một câu DML là ghi thật: bọc trong `BEGIN; ... ROLLBACK;`. Thêm `BUFFERS` để xem đọc cache hay đĩa.

**Trả lời mẫu:** `EXPLAIN` cho em xem kế hoạch thực thi mà planner chọn: quét bảng kiểu gì, dùng index nào, join kiểu nào, kèm chi phí ước lượng. `EXPLAIN ANALYZE` thì chạy thật câu lệnh và in thêm thời gian, số dòng thực tế, số vòng lặp. Mỗi node có `cost` với hai số là chi phí khởi động và tổng, `rows` là số dòng ước lượng; khi có ANALYZE thì `actual rows` và `time` là trung bình mỗi loop, nên phải nhân với `loops`. Em đọc từ node trong cùng ra ngoài, tìm chỗ ước lượng lệch thực tế nhiều, chỗ Seq Scan trên bảng lớn, `Rows Removed by Filter` lớn, hay `Sort Method: external merge Disk`. Dự án em có ví dụ thật trong khảo sát phân trang: trang đầu 0,07 ms, nhưng với cursor ở giữa bảng thì cùng plan mà điều kiện keyset nằm ở Filter thay vì Index Cond, bỏ đi 29.599 dòng, mất 22,6 ms. Nhờ EXPLAIN mới thấy được chỗ đó.

**Hỏi sâu 1:** "Index Cond" và "Filter" khác nhau thế nào?
**Trả lời:** Index Cond là điều kiện dùng để định vị trong index, chỉ đọc đúng phần cần. Filter là điều kiện áp lên từng dòng sau khi đã đọc ra, dòng không khớp bị bỏ. Nên cùng là Index Scan nhưng điều kiện nằm ở Filter thì vẫn đọc rất nhiều dòng thừa. Sửa ví dụ trên bằng keyset dạng row-value `(created_at, id) < ($1, $2)` để điều kiện vào được Index Cond.

**Hỏi sâu 2:** Vì sao có index mà planner vẫn chọn Seq Scan?
**Trả lời:** Có thể vì đúng là rẻ hơn: bảng nhỏ, hoặc điều kiện khớp phần lớn bảng, đọc tuần tự rẻ hơn nhảy ngẫu nhiên. Cũng có thể statistics cũ (cần `ANALYZE`), hàm hay ép kiểu trên cột, sai thứ tự cột index. Để chẩn đoán có thể `SET enable_seqscan = off` trong phiên test, không dùng trên production.

**Bẫy:** Chạy `EXPLAIN ANALYZE DELETE ...` trên dữ liệu thật mà không bọc transaction rồi rollback.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

### J-36. PostgreSQL · Lưu tiền bằng `numeric` hay `float`?

**Ý chính cần nói:**
- `real`/`double precision` là số dấu phẩy động IEEE 754, không biểu diễn chính xác số thập phân như 0,1: cộng dồn sai số.
- `numeric(p, s)` chính xác tuyệt đối, hợp cho tiền. Không dùng kiểu `money` (phụ thuộc locale).
- Tầng ứng dụng cũng phải dùng kiểu thập phân: Go dùng `shopspring/decimal`, không dùng `float64`.
- Dự án: tiền là `numeric(19,4)`, Go đăng ký decimal với pgx.

**Trả lời mẫu:** Em luôn dùng `numeric` cho tiền. Kiểu `real` và `double precision` theo chuẩn IEEE 754 lưu số ở hệ nhị phân nên không biểu diễn chính xác được số như 0,1, cộng nhiều lần sẽ ra số lẻ kiểu 0,30000000000000004, sai một đồng trong báo cáo đối soát là chuyện lớn. Tài liệu PostgreSQL ghi rõ float là kiểu không chính xác, còn `numeric` chính xác tuyệt đối. Kiểu `money` thì wiki "Don't Do This" của PostgreSQL khuyên không dùng vì phụ thuộc locale và không lưu loại tiền tệ. Nhưng chỉ DB đúng là chưa đủ, ứng dụng cũng phải giữ kiểu thập phân. Dự án em lưu giá là `numeric(19,4)` trong [`db/schema.sql`](../../db/schema.sql), phía Go dùng `shopspring/decimal` và đăng ký kiểu này với pgx trong [`internal/platform/pg/pool.go`](../../internal/platform/pg/pool.go). Còn một chi tiết thú vị: Nest format tiền theo hai kiểu khác nhau ở các field khác nhau, nên Go phải giữ đúng từng field để response giống hệt.

**Hỏi sâu 1:** JavaScript chỉ có `number` là float, vậy Nest xử lý tiền thế nào?
**Trả lời:** Prisma trả cột `numeric` dưới dạng đối tượng Decimal (dùng thư viện decimal.js), không phải `number`, nên tính toán vẫn chính xác nếu không ép sang `number`. Khi trả JSON thì nó thành chuỗi. Rủi ro là chỗ nào lỡ `Number(...)` hoặc `parseFloat` là mất chính xác.

**Hỏi sâu 2:** `numeric(19,4)` nghĩa là gì?
**Trả lời:** Tổng cộng tối đa 19 chữ số, trong đó 4 chữ số sau dấu thập phân, nên phần nguyên tối đa 15 chữ số. Giá trị có nhiều hơn 4 chữ số thập phân sẽ bị làm tròn khi lưu; phần nguyên vượt giới hạn thì lỗi.

**Bẫy:** Nói "dùng float rồi làm tròn khi hiển thị". Sai số đã nằm trong phép tính và tổng.
**Ôn thêm:** [PostgreSQL](05-postgresql.md)

---

## Phần 6. Message queue và Search

### J-37. MQ · Vì sao cần message queue?

**Ý chính cần nói:**
- Tách rời (decouple): bên gửi không cần biết ai nhận, không cần bên nhận đang sống.
- Đệm tải: hấp thụ đỉnh, consumer xử lý theo sức của mình, không làm sập DB hay service phía sau.
- Xử lý bất đồng bộ và retry: việc chậm (gửi email, dựng lại read model) chạy nền; lỗi thì giao lại.
- Đổi lại: độ phức tạp, trễ, at-least-once nên consumer phải idempotent, khó debug luồng.

**Trả lời mẫu:** Em dùng message queue khi muốn tách hai phần hệ thống ra để chúng không phải sống cùng lúc và không phải chạy cùng tốc độ. Bên gửi chỉ publish một message rồi trả lời người dùng ngay, bên nhận xử lý sau theo sức của nó. Lợi ích chính là: tách rời, đệm khi có đỉnh tải, chạy việc chậm ở nền, và retry khi lỗi. Ví dụ trong hệ thống flash-sale gốc bằng NestJS, khi sản phẩm hay review thay đổi thì có sự kiện đi qua RabbitMQ để consumer dựng lại bảng đọc `product_view`, request ghi không phải chờ việc đó. Phía Go, em đã port phần ghi sự kiện: [`internal/platform/outbox/outbox.go`](../../internal/platform/outbox/outbox.go) chèn sự kiện vào bảng outbox trong cùng transaction với nghiệp vụ. Nói thật là publisher và consumer vẫn còn ở Nest, Go hiện chỉ giữ kết nối RabbitMQ để báo health. Cái giá của MQ là message có thể tới trùng hoặc trễ, nên consumer phải idempotent.

**Hỏi sâu 1:** Ghi DB xong rồi publish message trong cùng request có vấn đề gì?
**Trả lời:** Đó là dual-write: DB commit xong mà process chết trước khi publish thì mất sự kiện; publish trước rồi DB rollback thì có sự kiện cho thứ không tồn tại. Transactional outbox giải quyết bằng cách ghi sự kiện vào bảng outbox trong cùng transaction, một relay riêng đọc bảng đó và publish sau. Dự án em làm đúng phần ghi này.

**Hỏi sâu 2:** JD yêu cầu Kafka, em dùng RabbitMQ, khác nhau cơ bản thế nào?
**Trả lời:** RabbitMQ là broker đẩy message tới consumer, định tuyến linh hoạt qua exchange, message ack xong là xoá. Kafka là log append-only chia partition, consumer tự giữ offset và đọc lại được, hợp luồng sự kiện khối lượng lớn như telemetry. Dự án em chưa dùng Kafka; nhưng các nguyên lý at-least-once, consumer idempotent, outbox em đã làm thì dùng y nguyên.

**Bẫy:** Nói MQ "đảm bảo exactly-once". Thực tế là at-least-once cộng consumer idempotent.
**Ôn thêm:** [Message queue và Search](06-mq-search.md)

---

### J-38. MQ · Trong RabbitMQ, exchange, queue, routing key là gì?

**Ý chính cần nói:**
- Producer không gửi thẳng vào queue mà publish vào **exchange** kèm **routing key**; exchange định tuyến sang queue theo **binding**.
- Loại exchange: `direct` (khớp đúng key), `topic` (mẫu `*` một từ, `#` nhiều từ), `fanout` (gửi mọi queue bind), `headers` (khớp header).
- Queue là nơi chứa message chờ consumer. Default exchange "" định tuyến theo tên queue.
- Connection là TCP nặng, bên trong có nhiều channel nhẹ.

**Trả lời mẫu:** Trong mô hình AMQP 0-9-1 của RabbitMQ, producer publish message vào một exchange kèm routing key, không ghi thẳng vào queue. Exchange dựa vào các binding để quyết định message đi tới queue nào. Có bốn loại chính: direct chỉ gửi tới queue bind đúng routing key; topic khớp theo mẫu, ví dụ binding `product.*` nhận `product.created` và `product.updated`, còn `#` khớp nhiều từ; fanout bỏ qua routing key và gửi tới mọi queue bind với nó; headers khớp theo header. Queue là nơi giữ message cho tới khi consumer lấy và ack. Ngoài ra có default exchange tên rỗng, tự định tuyến theo tên queue. Trong dự án, mỗi sự kiện outbox có cột `event_type` chính là routing key, ví dụ `product.created`, như comment trong [`internal/platform/outbox/outbox.go`](../../internal/platform/outbox/outbox.go). Về kết nối, một connection TCP chứa nhiều channel nhẹ, và thư viện Go chính thức `amqp091-go` khuyên mỗi goroutine publish dùng channel riêng.

**Hỏi sâu 1:** Thư viện `amqp091-go` có tự reconnect không?
**Trả lời:** Không, ứng dụng phải tự nghe `NotifyClose` rồi dial lại. Dự án em làm đúng như vậy ở [`internal/platform/mq/mq.go`](../../internal/platform/mq/mq.go): một goroutine giám sát, mất kết nối thì cứ 2 giây thử lại. Em cũng tự nhận điểm cần cải thiện là nên dùng exponential backoff có jitter, và khi có consumer thì sau reconnect phải khai báo lại exchange, queue, binding.

**Hỏi sâu 2:** Queue durable và message persistent khác nhau thế nào?
**Trả lời:** Durable là thuộc tính của queue: queue còn sau khi broker khởi động lại. Persistent là thuộc tính của từng message (delivery mode): message được ghi đĩa. Cần cả hai thì message mới sống qua restart. Ở RabbitMQ 4.x, muốn HA thì dùng quorum queue (dựa trên Raft, luôn durable), classic mirrored queue đã bị xoá từ 4.0.

**Bẫy:** Nói producer gửi thẳng vào queue, hoặc nói "em dùng mirrored queue cho HA" (lỗi thời ở 4.x).
**Ôn thêm:** [Message queue và Search](06-mq-search.md)

---

### J-39. MQ · Ack trong RabbitMQ là gì? Vì sao không nên dùng auto-ack?

**Ý chính cần nói:**
- Ack là consumer báo broker "đã xử lý xong, xoá đi". Chưa ack mà consumer chết thì message được giao lại.
- Auto-ack: broker coi như giao xong ngay khi gửi đi, tài liệu RabbitMQ gọi là không an toàn: consumer chết là mất.
- Manual ack **sau khi** xử lý xong; `nack`/`reject` với `requeue` true hoặc false (sang DLX).
- Giao lại nghĩa là có thể trùng, nên consumer phải idempotent; `prefetch` giới hạn số message chưa ack.

**Trả lời mẫu:** Ack là tín hiệu consumer gửi cho broker rằng nó đã xử lý xong message, broker có thể xoá. Nếu consumer chết hoặc mất kết nối trước khi ack, broker sẽ giao message đó lại, có thể cho consumer khác. Chế độ auto-ack thì broker coi message đã giao xong ngay khi gửi đi, tài liệu RabbitMQ nói thẳng là nên coi là không an toàn, vì consumer nhận xong mà chết là message mất. Nên em dùng manual ack và chỉ ack sau khi đã xử lý và commit xong. Lỗi thì `nack`: `requeue=true` trả lại hàng đợi, `requeue=false` đưa sang dead letter exchange nếu có. Hệ quả là một message có thể được xử lý hai lần, ví dụ commit DB xong nhưng chưa kịp ack thì chết. Nên consumer phải idempotent. Schema dự án có bảng `platform.processed_events` với khoá `(event_id, consumer)` đúng cho việc khử trùng này.

**Hỏi sâu 1:** Idempotent consumer với bảng `processed_events` làm thế nào?
**Trả lời:** Trong cùng một transaction: `INSERT INTO processed_events(event_id, consumer) ... ON CONFLICT DO NOTHING`. Nếu không chèn được dòng nào thì sự kiện đã xử lý rồi, ack và bỏ qua. Nếu chèn được thì làm nghiệp vụ trong chính transaction đó, commit rồi mới ack. Giao lại sau đó sẽ bị chặn ở bước INSERT.

**Hỏi sâu 2:** Prefetch là gì, đặt bằng 0 thì sao?
**Trả lời:** Prefetch giới hạn số message đã giao mà chưa ack trên mỗi channel. Bằng 0 là không giới hạn, broker đẩy hết sang có thể làm consumer phình bộ nhớ. Tài liệu RabbitMQ nói khoảng 100 tới 300 thường cho thông lượng tốt, prefetch 1 an toàn nhất nhưng chậm, phải thử nghiệm mới chốt.

**Bẫy:** Ack ngay khi nhận rồi mới xử lý. Như vậy chẳng khác gì auto-ack.
**Ôn thêm:** [Message queue và Search](06-mq-search.md)

---

### J-40. Search · Inverted index của Elasticsearch khác gì `LIKE` trong SQL?

**Ý chính cần nói:**
- `LIKE '%abc%'` không dùng được B-tree, phải quét và so chuỗi từng dòng; không hiểu ngôn ngữ, không xếp hạng.
- Inverted index: phân tích văn bản (analyzer: tokenizer, lowercase, bỏ dấu...) thành term, lưu term trỏ tới danh sách document; tìm term là tra từ điển.
- Có chấm điểm liên quan (BM25), tìm theo từ, bỏ dấu tiếng Việt, gợi ý.
- ES không phải nguồn sự thật: PostgreSQL là nguồn, ES là bản sao để tìm. Dự án có fallback PostgreSQL FTS khi ES lỗi.

**Trả lời mẫu:** `LIKE '%iphone%'` buộc database đọc từng dòng và so chuỗi, vì ký tự đại diện ở đầu nên B-tree không giúp được, bảng lớn là chậm, lại không hiểu từ ngữ và không xếp hạng kết quả. Elasticsearch dùng inverted index: khi ghi, văn bản đi qua analyzer gồm tokenizer tách từ và các filter như chuyển chữ thường, bỏ dấu, rồi mỗi term được lưu kèm danh sách document chứa nó. Khi tìm, câu truy vấn cũng được phân tích như vậy, rồi tra term trong từ điển, lấy giao hoặc hợp các danh sách, chấm điểm bằng BM25. Nhờ vậy tìm "nguyen" khớp được "Nguyễn" nếu cấu hình bỏ dấu. Trong dự án, tìm kiếm sản phẩm gọi ES qua circuit breaker; ES lỗi hoặc breaker mở thì rơi về full-text search của PostgreSQL trên cột `search_vector` kiểu tsvector có GIN index, kết quả gắn `degraded: true`. Xem [`internal/search/service.go`](../../internal/search/service.go) và [`internal/search/store_dynamic.go`](../../internal/search/store_dynamic.go).

**Hỏi sâu 1:** `text` và `keyword` trong mapping khác nhau thế nào?
**Trả lời:** `text` được analyze, dùng cho tìm kiếm toàn văn. `keyword` giữ nguyên chuỗi, dùng cho lọc chính xác, sort, aggregation. Thường khai multi-field: `name` là text, `name.raw` là keyword. Aggregation trên trường text là lỗi hay gặp.

**Hỏi sâu 2:** Vì sao ghi vào ES xong tìm ngay lại không thấy?
**Trả lời:** ES là near-real-time: document vào buffer, chỉ tìm được sau lần refresh tạo segment mới, mặc định khoảng 1 giây. Đừng ép refresh mỗi request vì làm sập thông lượng ghi.

**Bẫy:** Coi ES là database chính. Dữ liệu gốc phải ở PostgreSQL, ES dựng lại được từ đó.
**Ôn thêm:** [Message queue và Search](06-mq-search.md), [PostgreSQL](05-postgresql.md)

---

## Phần 7. API, Auth, OWASP

### J-41. API · Các HTTP method trong REST, method nào idempotent?

**Ý chính cần nói:**
- GET đọc, POST tạo hoặc hành động, PUT thay toàn bộ, PATCH sửa một phần, DELETE xoá.
- Safe (không đổi trạng thái): GET, HEAD, OPTIONS, TRACE. Idempotent (gọi N lần như 1 lần): các safe method + PUT, DELETE (RFC 9110).
- POST và PATCH mặc định không idempotent; làm POST an toàn khi retry bằng header `Idempotency-Key`.
- Idempotent là về **trạng thái server**, không phải response giống nhau (DELETE lần hai có thể 404).

**Trả lời mẫu:** Theo RFC 9110, GET, HEAD, OPTIONS, TRACE là safe, tức không làm thay đổi trạng thái server. Idempotent gồm các method safe cộng thêm PUT và DELETE: gửi một lần hay mười lần thì trạng thái cuối như nhau. Idempotent nói về trạng thái chứ không phải response, ví dụ DELETE lần hai có thể trả 404 nhưng tài nguyên vẫn đã bị xoá như sau lần một. POST và PATCH không idempotent theo mặc định: retry một POST tạo đơn có thể tạo hai đơn. Đây là vấn đề thật khi mạng chập chờn và client tự retry. Cách giải phổ biến là header `Idempotency-Key` kiểu Stripe. Dự án em có cài đặt ở [`internal/platform/idempotency/idempotency.go`](../../internal/platform/idempotency/idempotency.go): claim key trong transaction bằng `INSERT ... ON CONFLICT DO NOTHING`, cùng key mà body khác thì 422, request trước còn đang chạy thì 409, đã xong thì phát lại response đã lưu, giữ 24 giờ.

**Hỏi sâu 1:** PUT và PATCH khác nhau thế nào?
**Trả lời:** PUT gửi toàn bộ biểu diễn mới của tài nguyên, server thay thế, nên idempotent. PATCH gửi phần thay đổi; có idempotent hay không tuỳ định dạng: JSON Merge Patch thường idempotent, JSON Patch với thao tác `add` vào mảng thì không.

**Hỏi sâu 2:** Vì sao hash request trong cơ chế Idempotency-Key?
**Trả lời:** Để phát hiện client dùng lại một key cho request khác nội dung. Nếu không kiểm, server sẽ trả response cũ cho một yêu cầu khác, rất nguy hiểm. Dự án băm request bằng sha256 và so với bản đã lưu, khác thì trả 422.

**Bẫy:** Nói "PUT là update, POST là create" mà không nói được vì sao, hoặc nghĩ idempotent nghĩa là response giống hệt.
**Ôn thêm:** [API, Auth, OWASP](07-api-auth-owasp.md)

---

### J-42. Auth · Authentication và authorization khác nhau thế nào?

**Ý chính cần nói:**
- Authentication (xác thực): bạn là ai? Lỗi thì 401.
- Authorization (phân quyền): bạn được làm gì với tài nguyên này? Lỗi thì 403.
- Mô hình phân quyền: RBAC (role sang permission), ABAC (thuộc tính), ownership theo đối tượng.
- Lỗi số 1 thực tế là thiếu kiểm quyền theo đối tượng (IDOR/BOLA), OWASP 2025 xếp Broken Access Control hạng A01.

**Trả lời mẫu:** Authentication là xác định danh tính: người gọi là ai, thông qua mật khẩu, token, chứng chỉ. Sai hoặc thiếu thì trả 401. Authorization là quyết định người đó được làm gì với tài nguyên nào, không đủ quyền thì 403. Trong dự án, xác thực nằm ở [`internal/platform/authn/jwt.go`](../../internal/platform/authn/jwt.go): kiểm chữ ký JWT, hạn, loại token phải là access, rồi kiểm phiên còn trong allowlist Redis. Phân quyền có hai lớp. Lớp RBAC ở [`internal/platform/authz/authz.go`](../../internal/platform/authz/authz.go) với 62 permission, role ánh xạ sang tập quyền lưu trong Redis, guard [`perm.go`](../../internal/platform/guard/perm.go) kiểm. Lớp ownership ở [`chusohuu.go`](../../internal/platform/guard/chusohuu.go): admin được qua, còn lại phải là chủ của đối tượng, đọc chủ sở hữu từ DB. Thêm guard recent-auth bắt phiên phải xác thực trong 15 phút gần đây cho thao tác ghi sản phẩm. OWASP Top 10:2025 vẫn xếp Broken Access Control đứng đầu.

**Hỏi sâu 1:** IDOR hay BOLA là gì, cho ví dụ?
**Trả lời:** Endpoint nhận ID đối tượng, ví dụ `GET /orders/123`, chỉ kiểm đã đăng nhập mà không kiểm đơn 123 có thuộc người gọi không, đổi số là đọc được đơn người khác. Chống bằng kiểm ownership ở mọi request phía server, tốt nhất đưa điều kiện chủ sở hữu vào câu truy vấn. Dự án có một lỗi cùng họ đã ghi nhận là NB-047: role USER có quyền `payment:read`, có thể đọc giao dịch người khác. Em port nguyên hành vi để so khớp với Nest và đặt nó là lỗi sửa đầu tiên sau cutover.

**Hỏi sâu 2:** Kiểm quyền nên đặt ở đâu, frontend hay backend?
**Trả lời:** Luôn ở backend, ở mọi request, mặc định từ chối. Frontend ẩn nút chỉ để trải nghiệm, không phải bảo mật, vì ai cũng gọi thẳng API được.

**Bẫy:** Dùng lẫn lộn 401 và 403, hoặc chỉ kiểm role mà bỏ qua kiểm quyền trên từng đối tượng.
**Ôn thêm:** [API, Auth, OWASP](07-api-auth-owasp.md)

---

### J-43. Auth · JWT gồm những phần nào? Lưu token ở đâu phía trình duyệt?

**Ý chính cần nói:**
- Ba phần base64url nối bằng dấu chấm: header (alg, typ), payload (claims như sub, exp, iat), signature.
- JWT chỉ được ký, **không** mã hoá: ai có token cũng đọc được payload, không để dữ liệu nhạy cảm.
- Verify phải pin thuật toán (chặn `alg: none`, alg confusion), kiểm exp, phân biệt loại token.
- Lưu: localStorage bị XSS đọc được; cookie `HttpOnly` chống đọc bằng JS nhưng cần chống CSRF (SameSite + CSRF token).

**Trả lời mẫu:** JWT gồm ba phần mã hoá base64url, nối bằng dấu chấm: header ghi thuật toán ký, payload chứa các claim như `sub`, `exp`, `iat`, và chữ ký trên hai phần đầu. Quan trọng là JWT chỉ được ký, không mã hoá, nên ai cầm token cũng đọc được payload; chữ ký chỉ đảm bảo không bị sửa. Khi verify, phải chỉ định trước thuật toán chấp nhận. Trong [`internal/platform/authn/jwt.go`](../../internal/platform/authn/jwt.go) của dự án, keyfunc chỉ nhận họ HMAC để chặn tấn công đổi thuật toán, và bắt buộc `tokenType` phải là `access`, nếu không refresh token sẽ bị dùng như access token. Về chỗ lưu: localStorage thì mọi script cùng origin đọc được, dính XSS là mất token. Dự án để refresh token trong cookie `HttpOnly`, `SameSite=Lax`, path chỉ là route refresh, còn CSRF chống bằng double-submit: cookie `XSRF-TOKEN` và header phải khớp, so bằng `crypto/subtle` trong [`csrf.go`](../../internal/platform/authn/csrf.go).

**Hỏi sâu 1:** JWT stateless thì logout hay thu hồi thế nào?
**Trả lời:** Thuần stateless thì không thu hồi được trước khi hết hạn. Nên thực tế phải thêm state: access token ngắn hạn, cộng allowlist phiên hoặc denylist. Dự án lưu `session:{sid}` trong Redis, mỗi request kiểm `sid` còn sống; refresh token xoay vòng dùng một lần bằng `GETDEL`, dùng lại token cũ bị coi là bị trộm.

**Hỏi sâu 2:** Vì sao so CSRF token phải dùng so sánh constant-time?
**Trả lời:** So chuỗi thông thường dừng ở byte khác đầu tiên, thời gian phản hồi lộ ra bao nhiêu byte đầu đúng, kẻ tấn công có thể đoán dần. `subtle.ConstantTimeCompare` luôn chạy hết độ dài nên không lộ thông tin qua thời gian.

**Bẫy:** Nói JWT "được mã hoá nên an toàn để chứa thông tin". Đó là ký, không phải mã hoá.
**Ôn thêm:** [API, Auth, OWASP](07-api-auth-owasp.md)

---

### J-44. Auth · Lưu mật khẩu thế nào? Vì sao dùng bcrypt?

**Ý chính cần nói:**
- Không lưu plaintext, không mã hoá hai chiều, không dùng hash nhanh như MD5/SHA-256 cho mật khẩu.
- Dùng hàm băm chậm có salt và tham số chi phí: OWASP khuyên Argon2id trước, scrypt, bcrypt cho hệ cũ (cost từ 10, chỉ dùng 72 byte đầu).
- Salt ngẫu nhiên mỗi user chống rainbow table; cost làm mỗi lần đoán tốn thời gian.
- Chống dò tài khoản: thông báo lỗi chung, thời gian phản hồi như nhau.

**Trả lời mẫu:** Mật khẩu không bao giờ lưu dạng gốc hay mã hoá hai chiều, mà lưu kết quả của một hàm băm cố tình chậm. Hash nhanh như SHA-256 không hợp vì GPU thử được hàng tỷ lần mỗi giây. bcrypt tự sinh salt ngẫu nhiên và gói salt cùng cost vào chuỗi kết quả, cost tăng một là thời gian băm gấp đôi, nên có thể nâng dần theo phần cứng. OWASP hiện khuyên Argon2id là lựa chọn đầu, bcrypt cho hệ thống có sẵn với cost tối thiểu 10, và lưu ý bcrypt chỉ dùng 72 byte đầu của mật khẩu. Dự án em phải dùng bcrypt vì phải đọc được hash do Nest tạo ra, code ở [`internal/iam/auth/matkhau.go`](../../internal/iam/auth/matkhau.go) dùng `golang.org/x/crypto/bcrypt`. Ngoài ra khi đăng nhập với email không tồn tại, [`internal/iam/auth/service.go`](../../internal/iam/auth/service.go) vẫn so mật khẩu với một hash giả cost 12 sinh lúc boot, để thời gian phản hồi như nhau, kẻ tấn công không đo thời gian để biết email nào có tài khoản.

**Hỏi sâu 1:** Salt và pepper khác nhau thế nào?
**Trả lời:** Salt là giá trị ngẫu nhiên riêng cho từng user, lưu cùng hash, mục đích là hai người cùng mật khẩu có hash khác nhau và rainbow table vô dụng. Pepper là bí mật dùng chung, lưu tách khỏi DB (vault, HSM), để lộ DB thôi chưa đủ bẻ. Pepper không thay thế hash mạnh.

**Hỏi sâu 2:** Chống brute force đăng nhập thế nào?
**Trả lời:** Giới hạn số lần sai theo tài khoản và theo IP, khoá tạm hoặc tăng độ trễ, rate limit. Dự án đếm `login_attempts` trong Redis, khoá email khi sai từ 5 lần, IP từ 20 lần. Có một lỗi đã ghi nhận NB-042: INCR và EXPIRE là hai lệnh rời, nếu EXPIRE lỗi thì khoá thành vĩnh viễn; nên gộp thành một lệnh nguyên tử bằng Lua hoặc `SET` có `EX`.

**Bẫy:** Nói "mã hoá mật khẩu bằng AES". Mật khẩu phải băm một chiều.
**Ôn thêm:** [API, Auth, OWASP](07-api-auth-owasp.md)

---

### J-45. OWASP · SQL injection là gì? Chống thế nào?

**Ý chính cần nói:**
- Input người dùng được ghép thẳng vào chuỗi SQL, kẻ tấn công chèn cú pháp SQL để đọc, sửa, xoá dữ liệu.
- Chống bằng parameterized query: giá trị gửi tách khỏi câu lệnh (`$1`), DB không bao giờ coi giá trị là code.
- Tên bảng, cột, hướng sort không tham số hoá được: phải allowlist và quote định danh.
- Dự án: sqlc sinh code dùng tham số; câu động dùng squirrel với `$n`, tên định danh qua `pg.IdentQuote`.

**Trả lời mẫu:** SQL injection xảy ra khi input được nối chuỗi vào câu SQL, ví dụ `"... WHERE email = '" + email + "'"`, kẻ tấn công nhập `' OR '1'='1` là đổi được nghĩa câu lệnh. OWASP 2025 xếp Injection ở A05. Cách chống gốc là parameterized query: câu lệnh có chỗ giữ như `$1`, giá trị gửi riêng. pgx dùng extended protocol của PostgreSQL nên giá trị đi tách khỏi văn bản câu lệnh, DB không bao giờ parse nó như SQL. Phần lớn truy vấn của dự án viết trong `db/query/**` và sqlc sinh code Go có tham số sẵn. Chỗ phải dựng câu động, như fallback full-text search ở [`internal/search/store_dynamic.go`](../../internal/search/store_dynamic.go), em dùng squirrel với `PlaceholderFormat(sq.Dollar)`, mọi giá trị đều bind qua `$n`, còn tên bảng đi qua `pg.IdentQuote`. Tên cột hay hướng sort không tham số hoá được nên phải kiểm theo danh sách cho phép rồi mới ghép.

**Hỏi sâu 1:** Dùng ORM thì có miễn nhiễm SQL injection không?
**Trả lời:** Không hoàn toàn. ORM tham số hoá các truy vấn thông thường, nhưng các hàm raw query hoặc ghép chuỗi trong `ORDER BY`, tên cột động vẫn dính. Nest gốc phải viết raw SQL thoát khỏi Prisma tới 63 lần theo spec, mỗi chỗ đó đều cần kiểm.

**Hỏi sâu 2:** Ngoài parameterized query còn lớp phòng thủ nào?
**Trả lời:** Validate input theo allowlist (kiểu, độ dài, định dạng), tài khoản DB quyền tối thiểu (app không cần quyền DROP), không trả lỗi SQL chi tiết cho client. Dự án có lớp validate kiểu NestJS ở `platform/jsquery`, key lạ trong query trả 400.

**Bẫy:** Nói "em escape dấu nháy là đủ". Escape thủ công dễ sót, parameterized query mới là cách đúng.
**Ôn thêm:** [API, Auth, OWASP](07-api-auth-owasp.md), [PostgreSQL](05-postgresql.md)

---

### J-46. OWASP · XSS là gì? Chống thế nào?

**Ý chính cần nói:**
- Kẻ tấn công chèn script vào trang người khác xem; script chạy với quyền của trang: đọc dữ liệu, gọi API thay người dùng, lấy token trong localStorage.
- Ba dạng: stored (lưu trong DB), reflected (phản chiếu từ request), DOM-based (xử lý ở JS phía client).
- Chống: escape output theo ngữ cảnh (Go `html/template` tự làm, `text/template` thì không), không render HTML từ dữ liệu người dùng, CSP, cookie `HttpOnly`.
- Dự án có lỗi đã ghi nhận NB-012: `nameHighlight` trả HTML không escape.

**Trả lời mẫu:** XSS là khi dữ liệu do kẻ tấn công kiểm soát được trình duyệt của người khác hiểu là HTML hoặc JavaScript. Script đó chạy với quyền của trang nên đọc được dữ liệu trên trang, gọi API như chính người dùng, lấy token nếu để trong localStorage. Có ba dạng: stored (payload lưu trong DB), reflected (payload trong URL được phản chiếu lại), DOM-based (JS phía client tự chèn dữ liệu vào DOM). Chống chủ yếu bằng escape output đúng ngữ cảnh: Go có `html/template` tự escape, còn `text/template` thì không. Thêm CSP và cookie `HttpOnly`; middleware [`security.go`](../../internal/platform/middleware/security.go) của dự án đặt CSP, HSTS, `X-Content-Type-Options`. Dự án có lỗi đã ghi trong [`docs/nest-bugs.md`](../nest-bugs.md): NB-012, trường `nameHighlight` bọc `<mark>` quanh tên sản phẩm mà không escape. Em port nguyên để khớp Nest, xếp vào nhóm sửa ưu tiên sau cutover.

**Hỏi sâu 1:** API chỉ trả JSON thì có cần lo XSS không?
**Trả lời:** Có. Dữ liệu JSON cuối cùng vẫn được frontend hiển thị. Backend nên trả dữ liệu thô và để frontend escape khi render, đặt `Content-Type: application/json` đúng và `X-Content-Type-Options: nosniff` để trình duyệt không đoán thành HTML. Trường hợp như NB-012 trả sẵn HTML thì backend phải escape phần dữ liệu người dùng trước khi bọc thẻ.

**Hỏi sâu 2:** XSS và CSRF khác nhau thế nào?
**Trả lời:** XSS là chạy được script trong trang của nạn nhân, nên kẻ tấn công làm được gần như mọi thứ. CSRF là lừa trình duyệt nạn nhân gửi request kèm cookie tới site khác mà không đọc được response; chống bằng SameSite cookie và CSRF token. Có XSS thì CSRF token cũng bị vượt vì script đọc được token.

**Bẫy:** Nghĩ `HttpOnly` là chống được XSS. Nó chỉ giảm hậu quả (không lấy được cookie), script vẫn gọi API được.
**Ôn thêm:** [API, Auth, OWASP](07-api-auth-owasp.md)

---

## Phần 8. Linux, Docker, Git

### J-47. Linux · Process và container khác nhau thế nào?

**Ý chính cần nói:**
- Container về bản chất là process (hoặc nhóm process) chạy trên kernel của host, được cô lập bằng **namespaces** và giới hạn bằng **cgroups**.
- Namespaces quyết định process **thấy** gì (pid, net, mnt, uts, ipc, user...); cgroups quyết định process **dùng** được bao nhiêu (CPU, memory, pids).
- Khác VM: không có kernel riêng, khởi động nhanh, nhẹ, nhưng cô lập yếu hơn VM.
- Process PID 1 trong container phải xử lý signal; vượt memory limit bị OOM kill, mã thoát 137.

**Trả lời mẫu:** Một process bình thường thấy toàn bộ hệ thống: mọi process khác, mọi network interface, toàn bộ filesystem. Container thực chất vẫn là process chạy trên kernel của máy host, nhưng được đặt vào các namespace riêng nên chỉ thấy cây process, mạng, filesystem, hostname của riêng nó, và bị cgroups giới hạn CPU, bộ nhớ, số process. Vì dùng chung kernel nên container khởi động nhanh và nhẹ hơn máy ảo nhiều, đổi lại mức cô lập kém hơn VM có kernel riêng. Có vài hệ quả thực tế em để ý. Process đầu tiên trong container là PID 1, và PID 1 không có hành vi mặc định với SIGTERM, nên ứng dụng phải tự bắt signal. Vượt memory limit thì kernel OOM kill, container thoát mã 137, tức 128 cộng 9 của SIGKILL. Với Go, từ 1.25 GOMAXPROCS tự theo CPU limit của cgroup, còn giới hạn bộ nhớ thì nên đặt GOMEMLIMIT thấp hơn limit để GC chạy mạnh trước khi bị kill.

**Hỏi sâu 1:** Ứng dụng Go nhận SIGTERM thì nên làm gì?
**Trả lời:** Graceful shutdown: ngừng nhận việc mới, đợi việc đang chạy xong trong một ngân sách thời gian, rồi đóng kết nối. Dự án dùng `signal.NotifyContext` với SIGTERM và SIGINT trong [`cmd/api/main.go`](../../cmd/api/main.go), rồi [`shutdown.go`](../../internal/platform/lifecycle/shutdown.go) chạy ba pha 2 giây, 20 giây, 5 giây, được tính để vừa trong `terminationGracePeriodSeconds` 45 giây của Kubernetes (15 giây preStop, 27 giây cho ba pha, 3 giây đệm).

**Hỏi sâu 2:** Thread và process trong Linux khác nhau thế nào?
**Trả lời:** Linux tạo cả hai bằng `clone()`, khác nhau ở cờ chia sẻ: thread chia sẻ không gian bộ nhớ, bảng file descriptor, signal handler với process cha; process mới thì có không gian địa chỉ riêng. Goroutine là tầng trên nữa, do runtime Go ghép lên các thread.

**Bẫy:** Nói "container là máy ảo nhẹ". Không có kernel riêng, đó là khác biệt cốt lõi.
**Ôn thêm:** [Linux, Docker, Git](08-linux-docker-git.md)

---

### J-48. Docker · Viết Dockerfile cho service Go gồm những bước nào?

**Ý chính cần nói:**
- Multi-stage: stage build có toolchain Go, stage chạy chỉ copy binary.
- Tận dụng cache layer: copy `go.mod`, `go.sum`, chạy `go mod download` trước, rồi mới copy source.
- Build `CGO_ENABLED=0` ra binary tĩnh; image chạy `distroless/static:nonroot` hoặc `scratch`, chạy user non-root.
- `ENTRYPOINT` dạng exec (`["/app"]`) để binary là PID 1 nhận SIGTERM. Nói thật: repo Go chưa có Dockerfile.

**Trả lời mẫu:** Nói thật trước là repo Go của dự án chưa có Dockerfile, môi trường dev chạy docker compose nằm ở repo Nest gồm Postgres, PgBouncer, Redis, RabbitMQ, Elasticsearch, MinIO. Nếu viết cho service Go, em làm multi-stage. Stage một từ image `golang`, đặt `WORKDIR`, copy `go.mod` và `go.sum` rồi `go mod download` trước, để khi chỉ sửa code thì layer tải dependency vẫn dùng cache; sau đó copy source và `CGO_ENABLED=0 go build` ra binary tĩnh. Stage hai từ `distroless/static:nonroot`, chỉ copy binary sang, `USER nonroot`, và `ENTRYPOINT ["/app"]` dạng exec. Dạng exec quan trọng vì dạng shell sẽ chạy qua `/bin/sh -c`, shell không chuyển tiếp SIGTERM nên app không graceful shutdown được. Thêm `.dockerignore` loại `.git` và file bí mật khỏi build context. Image cuối chỉ có binary, không có shell, nhỏ và ít bề mặt tấn công.

**Hỏi sâu 1:** Image distroless không có shell thì debug thế nào?
**Trả lời:** Dựa vào log có cấu trúc, metrics, health endpoint. Khi thật cần vào trong, dùng biến thể `:debug` của distroless có busybox, hoặc trên Kubernetes gắn ephemeral debug container vào pod. Không nên đổi image production sang có shell chỉ để tiện debug.

**Hỏi sâu 2:** Secret (mật khẩu DB, JWT secret) đưa vào container thế nào?
**Trả lời:** Không bake vào image, không `COPY .env`, vì ai pull image cũng đọc được qua các layer. Truyền lúc chạy qua biến môi trường hoặc file mount từ secret manager, Kubernetes Secret (nhớ bật mã hoá at rest và RBAC, vì Secret mặc định chỉ base64).

**Bẫy:** Dùng `ENTRYPOINT /app` dạng shell rồi thắc mắc vì sao container luôn bị kill sau thời gian chờ thay vì tắt êm.
**Ôn thêm:** [Linux, Docker, Git](08-linux-docker-git.md)

---

### J-49. Git · `git merge` và `git rebase` khác nhau thế nào?

**Ý chính cần nói:**
- Merge tạo merge commit nối hai nhánh, giữ nguyên lịch sử thật, không viết lại commit.
- Rebase phát lại các commit của nhánh mình lên đầu nhánh đích, tạo commit mới (hash mới), lịch sử thẳng.
- Quy tắc: không rebase commit đã đẩy lên và người khác đang dựa vào. Nếu buộc phải đẩy đè, dùng `--force-with-lease`.
- Cứu commit "mất" bằng `git reflog`; hoàn tác trên nhánh chung bằng `git revert`, không `reset`.

**Trả lời mẫu:** Cả hai đều đưa thay đổi của nhánh này vào nhánh kia nhưng cách khác nhau. `git merge` tạo một merge commit có hai cha, lịch sử giữ nguyên như đã xảy ra, không commit nào bị viết lại, an toàn cho nhánh chung. `git rebase` lấy các commit của nhánh mình và phát lại từng cái lên đầu nhánh đích, mỗi commit được tạo lại với hash mới, nên lịch sử thành một đường thẳng dễ đọc. Vì rebase viết lại lịch sử, quy tắc trong sách Pro Git là không rebase những commit đã đẩy lên và người khác đã dựa vào. Em thường rebase nhánh feature của riêng mình lên main trước khi mở PR cho gọn, còn tích hợp vào nhánh chung thì merge. Nếu buộc phải đẩy đè sau khi viết lại lịch sử, em dùng `git push --force-with-lease`: nó chỉ ghi đè khi ref trên remote vẫn đúng như mình biết, tránh xoá mất commit người khác vừa đẩy.

**Hỏi sâu 1:** Lỡ `git reset --hard` mất commit thì cứu thế nào?
**Trả lời:** `git reflog` ghi lại mọi lần HEAD di chuyển ở máy mình, tìm hash commit trước khi reset rồi `git reset --hard <hash>` hoặc tạo nhánh từ hash đó. Commit chưa bị garbage collect thì vẫn còn.

**Hỏi sâu 2:** `git revert` và `git reset` khác nhau thế nào?
**Trả lời:** `revert` tạo một commit mới đảo ngược thay đổi của commit cũ, lịch sử chỉ thêm chứ không mất, dùng được trên nhánh chung. `reset` di chuyển HEAD về commit cũ: `--soft` giữ thay đổi trong index, `--mixed` giữ trong working tree, `--hard` bỏ hết; chỉ dùng trên nhánh riêng chưa chia sẻ.

**Bẫy:** Rebase nhánh chung rồi `push --force` thường, xoá mất commit của đồng nghiệp.
**Ôn thêm:** [Linux, Docker, Git](08-linux-docker-git.md)

---

### J-50. Linux · Cổng 8080 đang bị chiếm, em debug thế nào?

**Ý chính cần nói:**
- Tìm process đang nghe: `ss -tlnp | grep 8080` hoặc `lsof -i :8080`, lấy PID và tên process.
- Xem process đó là gì: `ps -fp <PID>`, có phải bản cũ của chính service chưa tắt hẳn không.
- Tắt êm bằng `kill -TERM <PID>` (SIGTERM, cho graceful shutdown); chỉ dùng `kill -9` khi không còn cách nào.
- Trong container: kiểm port mapping (`docker ps`), có thể cổng bị chiếm ở host chứ không phải trong container.

**Trả lời mẫu:** Lỗi thường là "bind: address already in use". Đầu tiên em tìm ai đang nghe cổng đó bằng `ss -tlnp | grep 8080`, cờ `t` là TCP, `l` là đang listen, `n` không phân giải tên, `p` hiện process, hoặc `lsof -i :8080`. Có PID rồi thì `ps -fp <PID>` xem lệnh đầy đủ, thường là bản cũ của chính service chưa tắt hẳn, một container khác đang map cổng đó, hoặc một tiến trình dev quên tắt. Nếu là service của mình thì gửi `kill -TERM <PID>` để nó graceful shutdown, đợi vài giây; chỉ dùng `kill -9` khi nó treo, vì SIGKILL không bắt được nên không có cơ hội dọn dẹp. Nếu chạy Docker thì kiểm `docker ps` xem container nào map cổng 8080 của host. Ngoài ra nếu thấy rất nhiều kết nối ở trạng thái lạ, em dùng `ss -tanp state close-wait` để xem có socket CLOSE_WAIT dồn lại không, dấu hiệu ứng dụng quên đóng kết nối.

**Hỏi sâu 1:** Không có quyền root thì `ss -p` không hiện process, làm sao?
**Trả lời:** Không có quyền thì chỉ thấy process của user mình. Có thể dùng `sudo`, hoặc tự tìm trong `/proc/<pid>/fd` các process của mình. Với service do systemd quản lý thì `systemctl status <tên>` và `journalctl -u <tên> -f` để xem nó có đang chạy và log gì.

**Hỏi sâu 2:** Gặp lỗi "too many open files" thì kiểm gì?
**Trả lời:** Mỗi socket, file là một file descriptor, vượt giới hạn `RLIMIT_NOFILE` thì lỗi EMFILE. Xem `ulimit -n`, `/proc/<pid>/limits` và đếm `/proc/<pid>/fd`. Nếu số fd tăng mãi thì nhiều khả năng là rò: quên `resp.Body.Close()`, quên `rows.Close()`. Go từ 1.19 tự nâng soft limit lên hard limit khi khởi động, nên với Go lỗi này hay là do rò hơn là do giới hạn thấp.

**Bẫy:** Mở đầu bằng `kill -9` mọi thứ. Mất cơ hội shutdown êm, request đang chạy bị cắt ngang.
**Ôn thêm:** [Linux, Docker, Git](08-linux-docker-git.md)

---

## Tự kiểm trước buổi phỏng vấn

Đánh dấu khi bạn nói trôi được mà không nhìn tài liệu:

- [ ] Giải thích được zero value, slice aliasing khi append, map không an toàn đồng thời, bẫy nil interface, defer LIFO và thời điểm tính tham số.
- [ ] Vẽ được GMP bằng lời: G, M, P, GOMAXPROCS, netpoller; nói được vì sao goroutine rẻ hơn thread nhưng không được tạo vô hạn.
- [ ] Phân biệt channel buffered với unbuffered, nhớ ba quy tắc close và mẫu `select` với `ctx.Done()`.
- [ ] Nói đúng cách dùng WaitGroup và kể được câu chuyện `boDemViec` trong `search_log.go`.
- [ ] Định nghĩa data race, nói được `-race` bắt gì và tốn gì, và thừa nhận CI dự án chưa chạy `-race`.
- [ ] Giải thích event loop của Node (libuv, thread pool 4), cái gì chặn nó (kể NB-058), PHP-FPM `pm.max_children`, OPcache.
- [ ] Mô tả bắt tay TCP, phân biệt CLOSE_WAIT với TIME_WAIT, so HTTP/1.1 với HTTP/2.
- [ ] Nói đủ ba thứ TLS mang lại và mTLS thêm gì, kèm câu "dự án em chưa có mTLS, em hiểu thế này".
- [ ] Giải thích index B-tree, thứ tự cột trong index nhiều cột bằng ví dụ `idx_pv_listing`, FK không tự có index (ví dụ `voucher_wallets.coupon_id`).
- [ ] Nói ACID, Read Committed là mặc định, vì sao UPDATE có điều kiện an toàn, đọc EXPLAIN (Index Cond khác Filter).
- [ ] Giải thích vì sao tiền dùng `numeric(19,4)` và `shopspring/decimal`.
- [ ] Nói lý do dùng MQ, exchange/queue/routing key, manual ack, consumer idempotent với `processed_events`, outbox.
- [ ] Phân biệt inverted index với `LIKE`, kể được breaker + fallback PostgreSQL FTS.
- [ ] Nói method idempotent, Idempotency-Key (409, 422), 401 khác 403, cấu trúc JWT và cách dự án lưu refresh token, bcrypt và hash giả chống dò tài khoản.
- [ ] Giải thích SQL injection, XSS và chỉ ra NB-012, NB-047 là lỗi đã biết, port nguyên rồi sửa sau cutover.
- [ ] Nói container là process + namespaces + cgroups, viết được Dockerfile multi-stage bằng lời (và nói thật repo chưa có), merge khác rebase, debug cổng bị chiếm.

Khi đã đánh dấu hết, chuyển sang [11-cau-hoi-middle.md](11-cau-hoi-middle.md). Muốn luyện dạng tình huống dài thì xem [../50-cau-phong-van-backend-vsec.md](../50-cau-phong-van-backend-vsec.md).
