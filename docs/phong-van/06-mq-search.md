# Message Queue (RabbitMQ, Kafka) và lưu trữ/tìm kiếm (Elasticsearch, OpenSearch, ClickHouse)

## Đọc file này để làm gì

JD VSEC (Backend Engineer, EDR Server) có hai dòng yêu cầu khớp với file này: "Có kinh nghiệm làm việc với Message Queue như Kafka hoặc các công nghệ tương đương" và "Có kinh nghiệm với hệ thống lưu trữ, tìm kiếm và xử lý dữ liệu như Elasticsearch, OpenSearch hoặc ClickHouse". Phần mô tả công việc còn nói rõ hơn: pipeline realtime chuẩn hoá, làm giàu, phân loại, lưu trữ telemetry, đảm bảo toàn vẹn và phục hồi; lưu trữ, tìm kiếm, truy vấn telemetry cho threat hunting.

Dự án flash-sale-golang dùng RabbitMQ (không phải Kafka) và Elasticsearch (không có ClickHouse). File này giúp em:

1. Hiểu MQ và search từ gốc: vì sao có, cơ chế bên trong, chỗ nào mất dữ liệu, chỗ nào trùng.
2. Nói được RabbitMQ thật sâu (vì dự án dùng) và chuyển hiểu biết đó sang Kafka (vì JD ghi Kafka).
3. Biết chính xác dự án đã có gì ở Go (outbox ghi trong transaction, idempotency key, kết nối RabbitMQ chỉ để health, ES có circuit breaker và fallback PostgreSQL) và chưa có gì (publisher, consumer, topology ở Go, Kafka, ClickHouse), để trả lời trung thực.
4. Tự thiết kế được pipeline dữ liệu EDR khi bị hỏi câu thiết kế hệ thống.

Quy ước nhãn trong file:
- Không ghi gì: dữ kiện đã kiểm trên trang chính chủ (theo research notes) hoặc đã đọc trực tiếp trong repo/mã nguồn thư viện.
- "(chưa kiểm lại nguyên văn)": kiến thức nền ổn định, có trang tài liệu chuẩn, nhưng câu chữ/giá trị chưa được mở lại để đối chiếu khi soạn. Đọc kỹ trước khi trích dẫn như con số chính xác.
- "(đề xuất)": thiết kế của em, không phải thứ dự án đã làm, cũng không phải cách một vendor cụ thể làm.

Code Go trong file: các đoạn RabbitMQ, franz-go, outbox relay, inbox và bulk ES đã được biên dịch thử (`go vet`) với amqp091-go v1.14.0 (bản dự án đang dùng, xem `go.mod`), franz-go v1.22.4, pgx v5 và go-elasticsearch v8.19.7 trong một module nháp. Biên dịch được không có nghĩa là đã chạy với broker thật; coi là phác thảo.

Liên quan: [Kiến thức Go](02-kien-thuc-go.md) (goroutine, channel, context), [Concurrency, network, TLS](04-concurrency-network-tls.md) (mTLS cho ingest gateway), [PostgreSQL](05-postgresql.md) (`FOR UPDATE SKIP LOCKED`, partial index, transaction), [API, auth, OWASP](07-api-auth-owasp.md) (XSS ở NB-012, idempotency HTTP), [Câu hỏi Senior](12-cau-hoi-senior.md).

## Mục lục

1. [Vì sao cần Message Queue](#1-vì-sao-cần-message-queue)
2. [RabbitMQ chi tiết](#2-rabbitmq-chi-tiết)
3. [Kafka chi tiết](#3-kafka-chi-tiết)
4. [RabbitMQ vs Kafka, NATS JetStream, cách chọn](#4-rabbitmq-vs-kafka-nats-jetstream-cách-chọn)
5. [Ngữ nghĩa giao nhận và các mẫu tin cậy](#5-ngữ-nghĩa-giao-nhận-và-các-mẫu-tin-cậy)
6. [Elasticsearch và OpenSearch chi tiết](#6-elasticsearch-và-opensearch-chi-tiết)
7. [ClickHouse](#7-clickhouse)
8. [Thiết kế pipeline dữ liệu EDR (đề xuất)](#8-thiết-kế-pipeline-dữ-liệu-edr-đề-xuất)
9. [Trong dự án: có gì, chưa có gì, spike đề xuất](#9-trong-dự-án-có-gì-chưa-có-gì-spike-đề-xuất)

---

## 1. Vì sao cần Message Queue

### 1.1 Bài toán gốc

Không có MQ, service A muốn báo cho B, C, D thì gọi thẳng (HTTP/gRPC) từng service. Hệ quả:

- A phải biết B, C, D tồn tại, địa chỉ ở đâu, schema ra sao. Thêm service E thì phải sửa A.
- B chậm thì A chậm theo (độ trễ cộng dồn). B chết thì A lỗi hoặc phải tự retry, tự lưu tạm.
- Đợt bùng tải (10 nghìn agent cùng gửi sau khi mạng chập chờn) đổ thẳng vào B. B không kịp thì sập.

MQ chen vào giữa một "hộp thư" bền. A chỉ cần nói "có sự kiện X" với broker, phần còn lại broker lo.

### 1.2 Bốn lợi ích chính

| Lợi ích | Nghĩa | Ví dụ EDR | Ví dụ trong dự án |
|---|---|---|---|
| Decoupling (tách rời) | Producer không biết consumer là ai, bao nhiêu | Agent gửi telemetry; detection, lưu trữ, forward SIEM tự đăng ký đọc | Service product chỉ ghi sự kiện `product.created` vào outbox; consumer `rebuild` bảng `product_view` ở Nest tự nghe |
| Buffering (đệm) | Broker hấp thụ đợt bùng, consumer xử lý theo tốc độ của mình | Hàng triệu event lúc 9h sáng khi máy bật đồng loạt | Flash sale ở Nest có Lua Redis atomic (`flash_purchase.lua`) và một queue BullMQ "flash-sale processor" chạy nền (SP5, chưa làm ở Go; luồng chi tiết chưa đọc trên mã Nest) |
| Async (bất đồng bộ) | Request trả về ngay, việc nặng làm sau | Agent không chờ detection chạy xong mới được gửi tiếp | Email, hết hạn giữ hàng 15 phút (Nest dùng BullMQ trên Redis) |
| Fan-out (phát tán) | Một sự kiện tới nhiều nơi | Một process event vừa đi detection, vừa vào ES, vừa sang SIEM | Một `review.created` có thể vừa cập nhật rating vừa gửi thông báo |

### 1.3 Cái giá phải trả

MQ không miễn phí. Khi phỏng vấn, nói được cái giá chứng tỏ em không dùng công nghệ theo phong trào.

- Eventual consistency: dữ liệu ở consumer trễ hơn nguồn một khoảng. Người dùng tạo sản phẩm xong, tìm kiếm có thể chưa thấy ngay.
- Trùng và mất: hầu hết hệ thống thực tế chọn at-least-once, nghĩa là có trùng; consumer phải idempotent (mục 5).
- Thứ tự: không phải lúc nào cũng giữ được (mục 2.11, 3.4).
- Vận hành: thêm một hệ phân tán cần giám sát (queue depth, consumer lag, disk), backup, nâng cấp.
- Debug khó hơn: một request bị chẻ thành nhiều bước rải rác, cần correlation id/trace (dự án có `X-Correlation-Id`, còn `trace_context` trong outbox của Go luôn là JSON null vì Go chưa có OpenTelemetry, ID-040).

### 1.4 Hai mô hình tư duy: queue và log

Đây là ý quan trọng nhất của mục 1. Hầu hết so sánh RabbitMQ với Kafka quy về đúng điểm này.

```
QUEUE (RabbitMQ classic/quorum queue): message là "việc cần làm"
  producer ──▶ [ m5 m4 m3 m2 m1 ] ──▶ consumer A lấy m1, xử lý, ack ⇒ m1 bị XOÁ
                                  └─▶ consumer B lấy m2 ...
  - Broker theo dõi từng message: đã giao chưa, đã ack chưa.
  - Nhiều consumer trên một queue = CHIA việc (competing consumers).
  - Đã ack là mất, không đọc lại được.

LOG / STREAM (Kafka, RabbitMQ Stream): message là "sự thật đã xảy ra"
  producer ──▶ | m1 | m2 | m3 | m4 | m5 | ...   (append-only, giữ theo retention)
                  ▲              ▲
       group "detection"    group "storage"     mỗi group tự nhớ offset của mình
  - Đọc KHÔNG xoá. Muốn đọc lại thì lùi offset (replay).
  - Nhiều group = mỗi group đọc ĐỦ toàn bộ dữ liệu (fan-out không nhân bản).
  - Trong một group, partition chia cho các consumer để song song.
```

Hệ quả thực tế:

- Queue hợp với task (gửi email, xử lý đơn, chạy lệnh): mỗi việc làm đúng một lần bởi một worker, có retry, có delay, có DLQ.
- Log hợp với event stream (telemetry, audit, CDC): nhiều hệ cùng đọc, cần replay khi ra rule mới hoặc sửa bug, cần giữ thứ tự theo key.

### 1.5 Push và pull

- RabbitMQ chủ yếu push: broker đẩy message tới consumer, giới hạn bằng prefetch (số message chưa ack tối đa). Có `basic.get` (pull) nhưng prefetch không áp dụng cho nó và hiệu năng kém hơn.
- Kafka là pull: consumer gọi fetch theo nhịp của mình. Consumer chậm thì chỉ lag tăng, broker không phải giữ trạng thái từng message.

Backpressure (áp lực ngược, cách bên nhận báo bên gửi chậm lại) ở hai mô hình: RabbitMQ dùng prefetch phía consumer và memory/disk alarm chặn publisher phía broker; Kafka dùng chính việc consumer không fetch nữa, dữ liệu nằm trên đĩa broker theo retention.

### 1.6 Khi nào KHÔNG nên dùng MQ

- Cần kết quả ngay trong request (kiểm tra tồn kho trước khi trả lời "đặt hàng thành công"): gọi đồng bộ hoặc dùng Redis/Lua atomic như flash sale của Nest.
- Hệ nhỏ, một service, một DB: một bảng job trong PostgreSQL với `FOR UPDATE SKIP LOCKED` có khi đủ, bớt một hệ phải vận hành.
- Chỉ cần lịch chạy định kỳ: cron + advisory lock (dự án dùng `pg_try_advisory_xact_lock(hashtext(...))`).

### Câu hỏi nhanh tự kiểm

1. Nêu bốn lợi ích của MQ và một ví dụ EDR cho mỗi cái.
2. Khác biệt cốt lõi giữa queue và log là gì?
3. Vì sao có MQ thì consumer gần như luôn phải idempotent?
4. Backpressure trong RabbitMQ và Kafka khác nhau thế nào?

<details>
<summary>Đáp án</summary>

1. Decoupling (detection, storage, SIEM tự đăng ký đọc telemetry), buffering (hấp thụ đợt bùng khi máy bật đồng loạt), async (agent không chờ detection), fan-out (một event tới nhiều hệ).
2. Queue: message là việc, broker theo dõi từng message, ack xong thì xoá, nhiều consumer chia việc. Log: message là sự kiện, append-only, đọc không xoá, mỗi consumer group tự giữ offset, replay được.
3. Vì thực tế chọn at-least-once: mất kết nối trước khi ack hoặc publisher retry sau timeout đều sinh bản trùng.
4. RabbitMQ: prefetch giới hạn số message chưa ack mỗi channel, broker chặn publisher khi chạm ngưỡng bộ nhớ/đĩa. Kafka: consumer pull, chậm thì lag tăng, dữ liệu nằm trên đĩa theo retention.

</details>

Nguồn:
- https://www.rabbitmq.com/docs/confirms
- https://kafka.apache.org/documentation/ (chưa kiểm lại nguyên văn)
- https://microservices.io/patterns/data/transactional-outbox

---

## 2. RabbitMQ chi tiết

Phiên bản: RabbitMQ 4.x (4.2 đã có trên dịch vụ quản lý từ 11/2025, tài liệu đã có nhánh 4.3). Client Go: `github.com/rabbitmq/amqp091-go`, dự án dùng v1.14.0.

### 2.1 Mô hình AMQP 0-9-1

```mermaid
flowchart LR
  P[Producer] -- "publish(exchange, routing key)" --> X{{Exchange}}
  X -- "binding: key = alert.*.high" --> Q1[(Queue edr.alerts.notify)]
  X -- "binding: key = alert.#" --> Q2[(Queue edr.alerts.archive)]
  Q1 -- "push, giới hạn bởi prefetch" --> C1[Consumer 1]
  Q1 --> C2[Consumer 2]
  Q2 --> C3[Consumer 3]
```

Các khái niệm:

- Connection: một kết nối TCP (hoặc TLS) dài hạn tới broker. Đắt: handshake TCP, TLS, AMQP, xác thực. Mỗi tiến trình thường giữ một vài connection, không mở mỗi request một cái.
- Channel: "kết nối ảo" nhẹ, multiplex nhiều channel trên một connection. Mọi thao tác (publish, consume, declare, ack) đi qua channel. Lỗi ở mức channel (khai báo queue sai tham số, ack sai delivery tag) làm broker ĐÓNG channel đó, connection vẫn sống.
- Exchange: nơi nhận message từ producer. Producer KHÔNG gửi thẳng vào queue; nó gửi tới exchange kèm routing key.
- Queue: nơi message nằm chờ consumer.
- Binding: luật nối exchange với queue, kèm binding key (hoặc header) để lọc.
- Routing key: chuỗi producer gắn vào message; exchange dùng nó để so với binding.

(Mô hình AMQP: chưa kiểm lại nguyên văn trang "AMQP 0-9-1 Model Explained", nhưng đây là nền tảng ổn định nhiều năm.)

### 2.2 Bốn loại exchange và ví dụ định tuyến

| Loại | Cách khớp | Ví dụ |
|---|---|---|
| `direct` | routing key == binding key | Exchange `edr.commands`, queue `agent-cmd.win` bind key `windows`, queue `agent-cmd.linux` bind key `linux`. Publish key `linux` chỉ vào queue linux |
| `topic` | Mẫu theo từ, ngăn bằng dấu chấm; `*` khớp đúng một từ, `#` khớp không hoặc nhiều từ | Key dạng `telemetry.<os>.<loại>`: bind `telemetry.*.process` nhận `telemetry.windows.process` và `telemetry.linux.process`; bind `telemetry.windows.#` nhận mọi loại của Windows; bind `#` nhận tất cả |
| `fanout` | Bỏ qua routing key, gửi bản sao tới MỌI queue bind vào | Exchange `ioc.updated`: mỗi instance detection có queue riêng bind vào để cùng nạp lại danh sách IoC |
| `headers` | Khớp theo header của message, `x-match=all` (khớp hết) hoặc `any` (khớp một) | Bind với `{tenant: "acme", severity: "high", x-match: "all"}` |

Thêm một exchange đặc biệt: default exchange (tên rỗng `""`), kiểu direct, mọi queue tự động bind với key bằng chính tên queue. `publish("", "ten-queue", msg)` là "gửi thẳng vào queue" mà người mới hay tưởng.

Ví dụ topic cho EDR (đề xuất):

```
alert.<tenant>.<severity>
  alert.acme.high      → khớp "alert.*.high"  (queue gửi thông báo khẩn)
  alert.acme.low       → khớp "alert.#"       (queue lưu trữ)
  alert.beta.critical  → khớp "alert.#"
```

Trong dự án, routing key chính là `event_type` của outbox: `product.created`, `product.updated`, `product.deleted`, `review.created`, `review.edited`, `review.replied`, `review.flagged`, `review.status_changed` (hằng trong `../../internal/catalog/product/service_ghi.go` và `../../internal/catalog/review/service_ghi.go`). Dạng `<aggregate>.<hành động>` này rất hợp với topic exchange: consumer chỉ quan tâm product thì bind `product.*`.

### 2.3 Durability: durable queue và persistent message là HAI thứ khác nhau

| Queue | Message | Broker khởi động lại thì |
|---|---|---|
| durable | persistent (`delivery_mode=2`) | Queue còn, message còn |
| durable | transient | Queue còn, message MẤT |
| không durable | bất kỳ | Queue mất, message mất |
| quorum queue | bất kỳ | Quorum queue luôn durable và nhân bản; message được ghi qua Raft |

Bẫy phỏng vấn: "em khai báo queue durable rồi nên không mất message". Sai nếu message không persistent. Và kể cả đủ hai thứ, vẫn mất nếu broker chết TRƯỚC khi ghi đĩa mà producer không dùng publisher confirms (mục 2.4).

### 2.4 Publisher confirms

Không có confirm, `basic.publish` là "bắn và quên": hàm trả về khi byte đã vào buffer TCP, không có nghĩa broker đã nhận.

Bật confirm mode trên channel (`ch.Confirm(false)`), broker sẽ gửi lại:

- `basic.ack` cho mỗi message (hoặc gộp với `multiple=true`). Với persistent message vào durable queue, ack nghĩa là đã ghi đĩa. Với quorum queue, ack chỉ phát khi message đã nhân bản tới quorum (đa số) các thành viên.
- `basic.nack` chỉ khi có lỗi nội bộ của tiến trình queue. Nhận nack thì publish lại.
- Message không route được (không queue nào khớp) được confirm NGAY khi exchange xác định không có queue. Nghĩa là "ack" không đồng nghĩa "đã có người nhận". Muốn biết, đặt cờ `mandatory=true` và nghe `NotifyReturn`: broker gửi `basic.return` trước ack.
- Confirm có thể về không theo thứ tự publish. Độ trễ confirm dưới tải có thể vài trăm ms, nên đừng publish một cái rồi chờ một cái (thông lượng thấp); hãy publish nhiều cái rồi chờ theo lô hoặc xử lý bất đồng bộ.
- Đứt kết nối khi còn message chưa confirm: publisher phải gửi lại, chấp nhận có thể trùng. Đây là nguồn gốc của at-least-once ở phía publish.

### 2.5 Consumer acknowledgement

Hai chế độ:

- Automatic ack (`autoAck=true`): broker coi message đã giao xong ngay khi gửi ra mạng. Tài liệu RabbitMQ nói thẳng chế độ này "should be considered unsafe": consumer crash giữa chừng là mất message. Chỉ dùng khi mất vài message không sao (metric thô).
- Manual ack: consumer gọi một trong ba lệnh sau khi xử lý:

| Lệnh | Ý nghĩa |
|---|---|
| `basic.ack(tag, multiple)` | Xử lý xong. `multiple=true` ack mọi tag chưa ack tới và bao gồm tag này |
| `basic.nack(tag, multiple, requeue)` | Thất bại. Mở rộng của RabbitMQ, cho phép nack nhiều cái |
| `basic.reject(tag, requeue)` | Thất bại, một message |

- `requeue=true`: trả lại queue (vị trí cũ nếu được, không thì gần đầu). Lần giao lại có cờ `redelivered=true`.
- `requeue=false`: đi dead letter exchange nếu queue có cấu hình DLX, không thì bị bỏ.

Delivery tag: số tăng dần broker gán cho mỗi lần giao, và chỉ có nghĩa trong channel đã nhận nó ("Delivery tags are therefore scoped per channel"). Ack bằng channel khác sẽ bị lỗi "unknown delivery tag" và broker đóng channel. Trong Go, điều này dẫn tới quy tắc: goroutine nào nhận delivery từ channel nào thì ack qua chính channel đó (`d.Ack` trong amqp091-go tự dùng đúng channel nhận).

Consumer chết khi còn message chưa ack: broker đưa các message đó lại queue, có thể cho consumer khác. Vì vậy RabbitMQ yêu cầu consumer "must be prepared to handle redeliveries" và nên idempotent.

Bẫy: requeue vô hạn. Message lỗi do dữ liệu hỏng, consumer nack requeue=true, broker giao lại ngay, lại lỗi, lặp mãi, đốt CPU và băng thông. Giải pháp ở mục 2.8.

### 2.6 Prefetch (QoS)

`basic.qos(prefetch_count)` giới hạn số delivery chưa ack trên một channel (hoặc mỗi consumer).

- `0` = không giới hạn: broker đẩy hết sang, bộ nhớ consumer phình, có thể OOM, và một consumer ôm hết việc trong khi consumer khác rảnh.
- `1`: an toàn và chia việc đều nhất, nhưng chậm vì mỗi message phải chờ một vòng ack.
- Tài liệu RabbitMQ: khoảng 100 tới 300 thường cho thông lượng tối ưu; chỉnh bằng thử nghiệm với tải thật.
- Quorum queue chặn prefetch của consumer ở 2.000.
- Prefetch không áp dụng cho `basic.get`.
- Quorum queue không hỗ trợ global QoS (prefetch chung cả channel); dùng per-consumer QoS. Gọi global QoS trên channel có quorum queue là channel error.

Cách chọn thực tế: prefetch nhỏ (10 tới 50) khi mỗi message xử lý lâu và tốn (gọi DB, gọi API ngoài); lớn (100 tới 300) khi xử lý nhanh và muốn thông lượng. Prefetch còn là backpressure: consumer không ack thì broker ngừng đẩy.

### 2.7 Dead Letter Exchange, TTL, delayed message

Dead letter: message bị đẩy khỏi queue sang một exchange khác (DLX) khi:
- bị reject/nack với requeue=false,
- hết TTL,
- queue vượt độ dài tối đa (`x-max-length`),
- vượt delivery limit của quorum queue.

Khai báo: queue có argument `x-dead-letter-exchange` (và tuỳ chọn `x-dead-letter-routing-key`). TTL đặt theo queue (`x-message-ttl`) hoặc theo message (thuộc tính `expiration`). (DLX, TTL: chưa kiểm lại nguyên văn.)

Lưu ý với quorum queue: dead-lettering mặc định là at-most-once (message có thể mất trên đường sang DLX nếu có sự cố). Muốn at-least-once dead-lettering phải cấu hình overflow `reject-publish` (không phải `drop-head`).

Delayed message (gửi lại sau N giây) có hai cách:

1. Plugin `rabbitmq_delayed_message_exchange` (chưa kiểm lại nguyên văn tình trạng hỗ trợ ở 4.x; nên kiểm trước khi dùng).
2. Mẫu "retry queue" bằng TTL + DLX, không cần plugin:

```
             nack(requeue=false)                  hết TTL 30s
 main.q ───────────────────────▶ retry.x ──▶ retry.q (x-message-ttl=30000,
   ▲                                          x-dead-letter-exchange=main.x)
   └──────────────────────────────── main.x ◀─────────┘
```

Consumer đếm số lần thử (header tự thêm hoặc `x-death`), quá ngưỡng thì publish vào `parking.q` (DLQ cuối) để người xem. Muốn backoff tăng dần thì có nhiều retry queue với TTL khác nhau (5s, 30s, 5 phút). Bẫy: TTL theo message trên classic queue chỉ hết hạn khi message tới đầu queue, nên trộn TTL khác nhau trong một queue sẽ bị chặn đầu (chưa kiểm lại nguyên văn); dùng mỗi mức delay một queue.

Trong dự án: delay hiện không dùng RabbitMQ mà dùng BullMQ (Redis) ở Nest, ví dụ `reservation-expiry` delay 15 phút, email `attempts: 5` backoff 5s (spec §6.5 nguy cơ #3). Spec D13 định dùng asynq cho jobs ở Go, chưa làm.

### 2.8 Poison message và delivery-limit

Poison message: message làm consumer lỗi mọi lần (JSON hỏng, field bắt buộc thiếu, bug consumer với dữ liệu đặc biệt).

Từ RabbitMQ 4.0, quorum queue có delivery limit mặc định là 20. Header `x-delivery-count` đếm số lần giao lại. Vượt ngưỡng, message bị dead-letter (nếu có DLX) hoặc bị bỏ. `delivery-limit = -1` tắt giới hạn. Với quorum queue, `basic.reject` cũng được tính vào delivery limit.

Bẫy khi nâng cấp từ 3.x lên 4.x: trước đây không có giới hạn mặc định; sau nâng cấp, message bị requeue quá 20 lần sẽ đi DLX hoặc biến mất nếu không ai khai báo DLX. Luôn khai báo DLX cho quorum queue.

Chiến lược tốt:
- Phân loại lỗi: lỗi vĩnh viễn (validate fail) thì `reject(requeue=false)` ngay sang DLQ; lỗi tạm (DB timeout) thì nack requeue hoặc qua retry queue có delay.
- DLQ phải có người xem: metric độ dài DLQ, cảnh báo, công cụ replay (mục 5.8).

### 2.9 Các loại queue: classic, quorum, stream

| | Classic queue | Quorum queue | Stream |
|---|---|---|---|
| Nhân bản | Không (mirroring đã bị xoá ở 4.0) | Có, Raft, replication factor mặc định 3 | Có |
| Durable | Tuỳ chọn | Luôn luôn | Luôn luôn |
| Đọc | Huỷ khi ack | Huỷ khi ack | Không huỷ, đọc theo offset |
| Exclusive | Có | Không | Không |
| Global QoS | Có | Không (channel error) | Không áp dụng như queue |
| Poison message | Tự làm | delivery-limit (mặc định 20 từ 4.0) | Không áp dụng |
| Priority | Có | Có từ 4.0, chỉ 2 mức, phục vụ tỉ lệ 2:1 | Không |
| Dùng khi | Dữ liệu tạm, queue exclusive cho RPC reply | Mặc định cho dữ liệu quan trọng cần HA | Fan-out lớn, replay, khối lượng lớn |

Quorum queue chi tiết:
- Dựa trên thuật toán đồng thuận Raft: một leader, các follower. Mọi thao tác đi qua leader để đảm bảo FIFO.
- Replication factor mặc định 3, khuyên số lẻ, số thành viên là quorum của các node (không ít hơn 3); khuyên không quá 7 node.
- Chịu được mất thiểu số: 3 thành viên chịu mất 1, 5 chịu mất 2. Mất đa số thì queue không nhận/giao được (chọn nhất quán thay vì sẵn sàng).
- Hạn chế khi chuyển từ mirrored classic: không lazy mode (`x-queue-mode=lazy`), không exclusive, không global QoS, phải `durable=true`.

Stream (có từ 3.9): log append-only có nhân bản, consumer đọc từ offset (`x-stream-offset`: `first`, `last`, `next`, một offset cụ thể, hoặc timestamp), retention theo dung lượng/thời gian, có giao thức binary riêng và dùng được qua AMQP 0-9-1 (cần prefetch và manual ack). Super stream chia một stream logic thành nhiều partition. (Stream: chưa kiểm lại nguyên văn.) Stream là câu trả lời của RabbitMQ cho bài toán kiểu Kafka.

### 2.10 Thay đổi ở 4.x cần nhớ

- Classic queue mirroring bị deprecated từ 3.9 và bị xoá hẳn ở 4.0. HA giờ là quorum queue hoặc stream. Bẫy: nói "em dùng mirrored queue cho HA" năm 2026 là lỗi thời.
- Khepri, kho metadata dựa trên Raft, thay Mnesia: fully supported từ 4.0; ở 4.2 đội phát triển coi là đủ trưởng thành để làm mặc định, feature flag `khepri_db` thành Stable và rất khuyến nghị bật; dự kiến thành bắt buộc từ 4.3 (tuỳ phản hồi cộng đồng). Benchmark của họ: Khepri thường nhanh hơn khi import/start/restart nhưng không phải mọi trường hợp (100.000 classic queue: khởi động 40s với Khepri so với 26s với Mnesia).
- Kafka cũng bỏ ZooKeeper chuyển sang KRaft (mục 3.8). Xu hướng chung: metadata đồng thuận bằng Raft nội bộ.

### 2.11 Thứ tự: đảm bảo khi nào, vỡ khi nào

Đảm bảo: trong MỘT queue, message được đưa ra theo thứ tự vào (FIFO), với một producer trên một channel.

Vỡ khi:
1. Nhiều consumer trên một queue: m1 tới consumer A, m2 tới consumer B; B nhanh hơn nên m2 xử lý xong trước.
2. Prefetch > 1 kèm xử lý song song trong một consumer.
3. Requeue: m1 lỗi, quay lại queue, trong lúc đó m2, m3 đã xử lý.
4. Retry queue có delay: m1 đi vòng 30 giây.
5. Nhiều producer: thứ tự giữa các producer không xác định.
6. Message đi qua nhiều queue khác nhau (ví dụ product.updated vào queue A, product.deleted vào queue B).

Cách giữ thứ tự theo key (ví dụ theo agent):
- Consistent hash exchange (plugin): băm routing key, chia vào N queue; mỗi queue một consumer duy nhất. Cùng agent luôn vào cùng queue.
- Single active consumer (`x-single-active-consumer`): nhiều consumer đăng ký nhưng chỉ một nhận tại một thời điểm; consumer đó chết thì cái khác lên thay (chưa kiểm lại nguyên văn). Giữ thứ tự nhưng không song song trong queue đó.
- Thiết kế consumer chịu được đảo thứ tự: mỗi event mang version hoặc thời điểm, consumer bỏ qua event cũ hơn trạng thái hiện tại (mục 5.7).

### 2.12 Flow control, memory alarm, disk alarm

- Memory high watermark: mặc định 0.6 RAM; vượt ngưỡng, broker chặn mọi connection đang publish (gửi `connection.blocked`), consumer vẫn chạy để xả bớt. (chưa kiểm lại nguyên văn)
- Free disk limit: đĩa trống dưới ngưỡng thì cũng chặn publisher.
- Credit-based flow control nội bộ: tiến trình nhận chậm thì tiến trình gửi bị hãm.
- Trong amqp091-go: `conn.NotifyBlocked` báo khi bị chặn. Tài liệu thư viện khuyên tách connection cho publish và consume, để TCP pushback khi publish bị hãm không làm chậm việc consume (đã đọc trong mã nguồn amqp091-go v1.14.0, chú thích của `ConsumeWithContext`). Hệ quả thực tế: consumer chính là thứ giúp broker thoát alarm; nếu nó chung connection với publisher bị chặn thì có thể kẹt cả hai.

### 2.13 Clustering

(Mục này: chưa kiểm lại nguyên văn, kiến thức nền.)

- Cluster gồm nhiều node chia sẻ metadata (user, vhost, exchange, binding, định nghĩa queue) qua kho metadata (Khepri hoặc Mnesia).
- Dữ liệu message không tự nhân bản ra mọi node: classic queue chỉ nằm trên một node; quorum queue có các thành viên rải trên nhiều node; client kết nối vào node nào cũng thấy mọi queue, broker chuyển tiếp nội bộ.
- Số node lẻ (3, 5) để Raft có quorum.
- Client nên có danh sách nhiều node hoặc đi qua load balancer, và tự reconnect (amqp091-go KHÔNG tự reconnect).
- Network partition: quorum queue phía thiểu số ngừng phục vụ để tránh split-brain.

### 2.14 Go với amqp091-go

Ba quy tắc vàng:

1. Thư viện KHÔNG tự reconnect. Ứng dụng phải nghe `Connection.NotifyClose` (và `Channel.NotifyClose`), rồi dial lại, khai báo lại topology, mở lại channel/consumer. Sau khi gửi thông báo, thư viện đóng mọi notification channel đã đăng ký, nên mỗi connection mới phải đăng ký lại. Và phải luôn có goroutine đọc các notification channel, nếu không thư viện có thể bị chặn (đã đọc trong `doc.go` của v1.14.0).
2. Một channel cho một goroutine. Chú thích của `Connection.Channel()` trong v1.14.0 ghi: "Channels are not thread-safe ... do not share a single Channel instance between multiple goroutines". Nếu buộc phải dùng chung (một publisher cho cả service), khoá bằng mutex.
3. Lỗi trên channel thì channel đó đã chết, vứt đi và mở cái mới. `PublishWithDeferredConfirmWithContext`: ctx đã huỷ thì trả lỗi ngay, nhưng huỷ ctx khi đang gửi KHÔNG ngắt I/O đang chạy (đã đọc chú thích trong mã nguồn).

Mặc định của amqp091-go v1.14.0 (đọc trong `connection.go`): heartbeat 10s, connection timeout 30s.

#### a) Supervisor: reconnect với exponential backoff và jitter

So với `../../internal/platform/mq/mq.go` của dự án (dial lại mỗi `defaultReconnectInterval = 2 * time.Second`, khoảng cố định), bản dưới thêm backoff tăng dần có trần và jitter. Lý do: khi broker khởi động lại, hàng trăm instance cùng dial lại đúng mỗi 2 giây sẽ tạo "thundering herd" (đàn bò dẫm đạp), dồn handshake TLS + AMQP vào cùng một nhịp. Jitter rải đều các lần thử.

```go
package rmq

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// backoff trả thời gian chờ trước lần thử thứ n (n bắt đầu từ 0):
// exponential có trần, rồi "full jitter" (chọn ngẫu nhiên trong [1, d])
// để nhiều instance không cùng dial một nhịp sau khi broker khởi động lại.
func backoff(n int, base, maxWait time.Duration) time.Duration {
	d := base << min(n, 16) // chặn số mũ để không tràn int64
	if d <= 0 || d > maxWait {
		d = maxWait
	}
	return time.Duration(rand.Int64N(int64(d))) + 1
}

// Supervisor giữ MỘT connection, tự dial lại khi đứt, và gọi Setup mỗi khi
// có connection mới: khai báo lại topology, mở lại publisher/consumer.
type Supervisor struct {
	URL   string
	Name  string
	Setup func(ctx context.Context, conn *amqp.Connection) error
	Log   *slog.Logger
}

func (s *Supervisor) Run(ctx context.Context) error {
	attempt := 0
	for {
		conn, err := s.connect(ctx)
		if err != nil {
			wait := backoff(attempt, 500*time.Millisecond, 30*time.Second)
			attempt++
			s.Log.Warn("amqp: dial/setup lỗi, thử lại", "err", err, "wait", wait)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}
		attempt = 0 // nối được thì reset số mũ
		if err := s.watch(ctx, conn); err != nil {
			return err // ctx bị huỷ: dừng hẳn
		}
	}
}

func (s *Supervisor) connect(ctx context.Context) (*amqp.Connection, error) {
	props := amqp.NewConnectionProperties()
	props.SetClientConnectionName(s.Name) // hiện tên trong Management UI
	conn, err := amqp.DialConfig(s.URL, amqp.Config{
		Heartbeat:  10 * time.Second,
		Properties: props,
	})
	if err != nil {
		return nil, err
	}
	if err := s.Setup(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// watch chặn tới khi connection đứt (trả nil để Run dial lại) hoặc ctx huỷ.
func (s *Supervisor) watch(ctx context.Context, conn *amqp.Connection) error {
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	blocked := conn.NotifyBlocked(make(chan amqp.Blocking, 1))
	for {
		select {
		case <-ctx.Done():
			_ = conn.Close()
			return ctx.Err()
		case b, ok := <-blocked:
			if !ok {
				blocked = nil // kênh đã đóng: thôi nghe, tránh vòng lặp bận
				continue
			}
			s.Log.Warn("amqp: broker chặn publish", "active", b.Active, "reason", b.Reason)
		case e := <-closed:
			s.Log.Warn("amqp: mất kết nối", "err", e) // e == nil nếu đóng êm
			return nil
		}
	}
}
```

Điểm cần giải thích được khi bị hỏi:
- `blocked = nil`: đọc từ channel đã đóng luôn trả ngay giá trị rỗng, select sẽ chọn nó liên tục thành vòng lặp bận. Gán nil thì case đó không bao giờ sẵn sàng nữa.
- `attempt = 0` sau khi nối được: lần đứt sau bắt đầu lại từ 500ms, không chờ 30s.
- `Setup` chạy lại mỗi lần có connection mới vì queue, exchange, consumer gắn với channel cũ đã chết. Khai báo topology là idempotent nếu tham số không đổi; nếu tham số khác queue đã có (ví dụ đổi `x-queue-type`), broker trả lỗi `PRECONDITION_FAILED` và đóng channel.
- `mq.go` của dự án có những điểm tốt mà bản trên cũng giữ: `atomic.Bool` cho cờ connected để `/health/ready` đọc O(1), `sync.Once` để `Close()` gọi nhiều lần không `close(stop)` hai lần (panic), và xử lý ca `Close()` chạy đúng lúc đang dial (đóng connection vừa mở để không rò).

#### b) Khai báo topology

```go
// Topology khai báo exchange, queue, binding. Idempotent: gọi lại sau mỗi
// lần reconnect là an toàn nếu tham số không đổi.
func Topology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare("edr.events", "topic", true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.ExchangeDeclare("edr.dlx", "fanout", true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare("edr.alerts.dlq", true, false, false, false,
		amqp.Table{"x-queue-type": "quorum"}); err != nil {
		return err
	}
	if err := ch.QueueBind("edr.alerts.dlq", "", "edr.dlx", false, nil); err != nil {
		return err
	}
	_, err := ch.QueueDeclare("edr.alerts.notify", true, false, false, false, amqp.Table{
		"x-queue-type":           "quorum",
		"x-delivery-limit":       int32(10), // mặc định 20 từ 4.0; đặt rõ cho dễ đọc
		"x-dead-letter-exchange": "edr.dlx",
	})
	if err != nil {
		return err
	}
	return ch.QueueBind("edr.alerts.notify", "alert.*.high", "edr.events", false, nil)
}
```

Thứ tự tham số `ExchangeDeclare(name, kind, durable, autoDelete, internal, noWait, args)` và `QueueDeclare(name, durable, autoDelete, exclusive, noWait, args)` là của amqp091-go v1.14.0 (đã đối chiếu mã nguồn). `amqp.Table` chỉ nhận một số kiểu Go (bool, các kiểu số nguyên, float, string, []byte, time.Time, Table, []any...), kiểu khác sẽ lỗi khi validate.

#### c) Publisher ở confirm mode

```go
// Publisher dùng MỘT channel ở confirm mode. *amqp.Channel không an toàn khi
// nhiều goroutine cùng gọi, nên phần gửi được khoá bằng mutex; phần chờ
// confirm nằm NGOÀI khoá để nhiều message cùng "đang bay".
type Publisher struct {
	mu sync.Mutex
	ch *amqp.Channel
}

var ErrNacked = errors.New("amqp: broker nack message")

func NewPublisher(conn *amqp.Connection, log *slog.Logger) (*Publisher, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		return nil, err
	}
	returns := ch.NotifyReturn(make(chan amqp.Return, 16))
	go func() { // phải luôn có người đọc, nếu không thư viện bị chặn
		for r := range returns {
			log.Warn("amqp: message không route được", "exchange", r.Exchange,
				"key", r.RoutingKey, "message_id", r.MessageId)
		}
	}()
	return &Publisher{ch: ch}, nil
}

func (p *Publisher) Publish(ctx context.Context, exchange, key, msgID string, body []byte) error {
	p.mu.Lock()
	dc, err := p.ch.PublishWithDeferredConfirmWithContext(ctx, exchange, key,
		true,  // mandatory: không queue nào nhận thì broker trả lại (NotifyReturn)
		false, // immediate: RabbitMQ không hỗ trợ, luôn false
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent, // ghi đĩa nếu vào durable queue
			MessageId:    msgID,           // consumer dùng để dedup
			Timestamp:    time.Now().UTC(),
			Body:         body,
		})
	p.mu.Unlock()
	if err != nil {
		return err
	}
	ok, err := dc.WaitContext(ctx)
	if err != nil {
		// Hết hạn khi đang chờ: KHÔNG biết broker đã nhận chưa. Coi như chưa,
		// để tầng trên publish lại; consumer phải chịu được bản trùng.
		return err
	}
	if !ok {
		return ErrNacked
	}
	return nil
}
```

Ghi chú:
- Trong dự án, `time.Now()` bị lint `scripts/lint-no-time-now.sh` cấm; code thật sẽ dùng `clock.NowUTC`. Ở đây giữ `time.Now()` cho đoạn phác thảo độc lập.
- Message không route được vẫn được ack (mục 2.4). Bản trên chỉ log; bản chặt hơn ghi `MessageId` từ `NotifyReturn` vào một map để `Publish` trả lỗi cho đúng message đó.
- Thông lượng cao hơn nữa: publish cả lô rồi mới chờ tất cả `DeferredConfirmation`, hoặc dùng `NotifyPublish` để nhận confirm bất đồng bộ.

#### d) Consumer với manual ack, prefetch, mỗi worker một channel

```go
// ErrPermanent: lỗi không nên thử lại (payload hỏng, vi phạm schema).
var ErrPermanent = errors.New("lỗi vĩnh viễn")

type Handler func(ctx context.Context, d amqp.Delivery) error

// Consume chạy `workers` goroutine, MỖI goroutine một channel riêng với
// prefetch riêng: tuân thủ "một channel cho một goroutine" và delivery tag
// chỉ có nghĩa trong channel đã nhận nó.
func Consume(ctx context.Context, conn *amqp.Connection, queue string, prefetch, workers int, h Handler) error {
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		ch, err := conn.Channel()
		if err != nil {
			return err
		}
		if err := ch.Qos(prefetch, 0, false); err != nil { // per-consumer QoS
			return err
		}
		deliveries, err := ch.ConsumeWithContext(ctx, queue, "", false /* autoAck */, false, false, false, nil)
		if err != nil {
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer ch.Close()
			for d := range deliveries { // đóng khi ctx huỷ hoặc channel/connection chết
				var ackErr error
				switch err := h(ctx, d); {
				case err == nil:
					ackErr = d.Ack(false) // ack SAU khi xử lý xong
				case errors.Is(err, ErrPermanent):
					ackErr = d.Reject(false) // requeue=false ⇒ sang DLX
				default:
					// Lỗi tạm thời: trả lại queue. Quorum queue tăng
					// x-delivery-count; vượt x-delivery-limit ⇒ sang DLX.
					ackErr = d.Nack(false, true)
				}
				if ackErr != nil {
					errs <- ackErr // channel đã chết; broker sẽ giao lại message
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	return <-errs // nil nếu không worker nào báo lỗi
}
```

Điểm hay bị hỏi:
- Vì sao không mở một channel rồi chia `deliveries` cho N goroutine? Làm được (đọc từ Go channel là an toàn), nhưng khi đó N goroutine cùng gọi `Ack` trên một `*amqp.Channel`, trái khuyến cáo của thư viện; và prefetch là chung, khó lý giải. Mỗi worker một channel thì prefetch, ack, lỗi đều cô lập.
- Biến `ch`, `deliveries` khai báo trong vòng lặp và được goroutine dùng: từ Go 1.22 mỗi vòng lặp có biến riêng nên không còn bẫy bắt biến vòng lặp (repo khai `go 1.25.0`).
- Thứ tự: N worker thì mất thứ tự (mục 2.11). Cần thứ tự thì 1 worker, prefetch 1, hoặc chia queue theo key.
- Graceful shutdown: huỷ ctx thì `ConsumeWithContext` huỷ consumer, broker ngừng giao; message đang xử lý xong thì ack; message còn trong buffer chưa ack sẽ được broker giao lại (chú thích của thư viện: "RabbitMQ will requeue messages not acknowledged"). Khớp với pha drain trong `../../internal/platform/lifecycle/shutdown.go` của dự án.
- Handler gọi DB nên ghi `processed_events` trong cùng transaction (mục 5.5).

### 2.15 Trong dự án

- `../../internal/platform/mq/mq.go` (187 dòng): chú thích đầu file ghi rõ "dùng DUY NHẤT để /health/ready báo cáo được RabbitMQ có sống không. KHÔNG publisher, KHÔNG consumer, KHÔNG khai báo topology, những thứ đó thuộc SP4". `cmd/api/main.go` gọi `mq.New(cfg)`; `internal/health/checks.go` đọc `MQ.Connected()`. Khớp hành vi Nest (`RabbitMqHealthIndicator` chỉ đọc cờ connected, không round-trip broker).
- Cấu trúc: goroutine `supervise()` chờ `NotifyClose` hoặc `stop` trong `select`, rồi `redialUntilStoppedOrConnected()` thử lại mỗi 2s; `sync.Mutex` chỉ bảo vệ việc tráo con trỏ conn (không giữ khoá khi làm I/O mạng); interface `amqpConn` để test tiêm connection giả; `reconnectInterval` là field chứ không phải biến toàn cục để tránh data race giữa các test.
- `amqp.Dial` dùng mặc định heartbeat 10s của thư viện.
- Cải tiến em sẽ nói nếu được hỏi: backoff + jitter (đoạn a), đặt `connection_name`, nghe `NotifyBlocked`, và khi SP4 thêm consumer thì tách connection publish/consume và khai báo lại topology sau reconnect.
- Phía Nest: có outbox publisher và consumer (ví dụ consumer `rebuild` cập nhật `product_view`). Repo Nest không đọc trực tiếp được trong phiên soạn này; mô tả dựa trên spec trong repo Go.

### Câu hỏi nhanh tự kiểm

1. Durable queue nhưng message transient, broker restart thì sao?
2. Publisher confirm "ack" cho một message không route được có nghĩa là đã có consumer nhận không?
3. Delivery tag có phạm vi gì? Ack bằng channel khác thì chuyện gì xảy ra?
4. Prefetch 0, 1 và 200 khác nhau thế nào?
5. Quorum queue từ 4.0 xử lý poison message ra sao? Bẫy khi nâng cấp?
6. Vì sao amqp091-go cần "một channel cho một goroutine"?

<details>
<summary>Đáp án</summary>

1. Queue còn, message mất. Cần cả persistent message, và publisher confirms để biết đã ghi đĩa.
2. Không. Message không route được được confirm ngay khi exchange thấy không có queue. Muốn biết phải dùng `mandatory=true` + `NotifyReturn`.
3. Theo channel. Ack bằng channel khác: lỗi "unknown delivery tag", broker đóng channel.
4. 0 là không giới hạn (nguy cơ OOM, chia việc lệch); 1 an toàn, chia đều nhưng chậm; 100 tới 300 thường cho thông lượng tốt nhất theo tài liệu RabbitMQ, chỉnh bằng đo.
5. Delivery limit mặc định 20, đếm bằng `x-delivery-count`, vượt thì dead-letter hoặc bỏ. Bẫy: nâng cấp từ 3.x mà không khai báo DLX thì message bị requeue nhiều sẽ biến mất.
6. `*amqp.Channel` không thread-safe (chú thích trong mã nguồn); dùng chung gây trộn frame, sai thứ tự confirm, lỗi khó tái hiện. Dùng chung thì phải khoá mutex.

</details>

Nguồn:
- https://www.rabbitmq.com/docs/confirms
- https://www.rabbitmq.com/docs/4.2/quorum-queues
- https://www.rabbitmq.com/docs/migrate-mcq-to-qq
- https://www.rabbitmq.com/blog/2025/09/01/6-khepri-default
- https://aws.amazon.com/about-aws/whats-new/2025/11/amazon-mq-rabbitmq-42
- https://www.rabbitmq.com/tutorials/amqp-concepts (chưa kiểm lại nguyên văn)
- https://www.rabbitmq.com/docs/dlx (chưa kiểm lại nguyên văn)
- https://www.rabbitmq.com/docs/ttl (chưa kiểm lại nguyên văn)
- https://www.rabbitmq.com/docs/alarms (chưa kiểm lại nguyên văn)
- https://www.rabbitmq.com/docs/streams (chưa kiểm lại nguyên văn)
- https://www.rabbitmq.com/docs/consumers (chưa kiểm lại nguyên văn)
- https://pkg.go.dev/github.com/rabbitmq/amqp091-go (API đối chiếu trên mã nguồn v1.14.0)

---

## 3. Kafka chi tiết

Phiên bản: Kafka 4.0 (18/03/2025) là bản major đầu tiên chạy hoàn toàn không ZooKeeper; 4.1.0 phát hành 04/09/2025; 4.2.0 (17/02/2026) tuyên bố Share Groups (Queues for Kafka) production-ready; tài liệu upgrade đã có nhánh 4.3. Dự án KHÔNG dùng Kafka; mục này là kiến thức để trả lời JD.

### 3.1 Log, topic, partition, offset, segment

```
Topic "edr.telemetry.v1" (3 partition)

partition 0: | 0 | 1 | 2 | 3 | 4 | 5 | 6 | ...  ← append ở cuối
partition 1: | 0 | 1 | 2 | 3 | ...
partition 2: | 0 | 1 | 2 | 3 | 4 | ...
               ▲ offset: số thứ tự trong TỪNG partition, chỉ tăng

Trên đĩa, mỗi partition là một thư mục gồm nhiều segment file
(segment cũ đóng lại, segment mới nhận ghi); retention xoá theo segment.
```

- Topic: tên logic của một luồng sự kiện.
- Partition: đơn vị song song, đơn vị thứ tự, đơn vị nhân bản. Mỗi partition là một log append-only.
- Offset: vị trí của record trong một partition. Offset không có nghĩa xuyên partition: offset 5 ở partition 0 và offset 5 ở partition 1 không liên quan.
- Record: key (tuỳ chọn), value, header, timestamp.
- Broker: máy chủ Kafka; mỗi partition có một broker làm leader.

Khác căn bản với RabbitMQ: broker KHÔNG nhớ "message nào đã giao cho ai". Nó chỉ giữ log; consumer tự nhớ mình đọc tới đâu (offset), và lưu offset đó vào topic nội bộ của Kafka (commit offset).

(Kiến trúc cốt lõi mục 3.1 tới 3.7: chưa kiểm lại nguyên văn trên tài liệu Kafka, nhưng ổn định nhiều năm.)

### 3.2 Producer: partitioner, batching, nén

- Có key: partition = hash(key) mod số partition. Cùng key luôn cùng partition (khi số partition không đổi). franz-go v1.22.4 mặc định `UniformBytesPartitioner(64KiB, ...)`, băm key bằng murmur2 giống client Java (đã đọc trong mã nguồn).
- Không key: rải đều (sticky theo lô để lô to hơn).
- Batching: producer gom record theo partition thành batch, gửi khi đủ kích thước hoặc hết `linger` (franz-go mặc định linger 10ms, đọc trong mã nguồn). Lô to thì thông lượng cao, độ trễ tăng chút.
- Nén theo lô (lz4, zstd, snappy...): nén cả batch hiệu quả hơn nén từng message. franz-go mặc định ưu tiên snappy.
- `acks`: 0 (không chờ), 1 (leader ghi xong), all hay -1 (mọi ISR ghi xong). franz-go mặc định `AllISRAcks()`.

Bẫy: tăng số partition của topic đang chạy làm đổi ánh xạ hash(key) mod N, nên key cũ có thể sang partition mới, tạm thời mất thứ tự theo key. Chọn số partition dư từ đầu.

### 3.3 Consumer group và rebalancing

```
Topic có 4 partition, group "detection" có 2 consumer:
  consumer A ← p0, p1
  consumer B ← p2, p3
Thêm consumer C ⇒ rebalance ⇒ A ← p0, p1 ; B ← p2 ; C ← p3
Group "storage" đọc CÙNG topic, độc lập hoàn toàn, offset riêng.
```

- Trong một group, mỗi partition gán cho đúng một consumer. Do đó số partition là trần song song của một group: 4 partition thì consumer thứ 5 ngồi chơi.
- Nhiều group đọc cùng topic, mỗi group nhận đủ dữ liệu. Đây là fan-out không nhân bản dữ liệu.
- Rebalance xảy ra khi consumer vào/ra, chết (hết session timeout), hoặc xử lý quá `max.poll.interval.ms` mà không poll lại.
- Giao thức cũ (classic): phối hợp phía client; kiểu eager thu hồi hết partition rồi chia lại ("stop-the-world"); cooperative-sticky đỡ hơn nhưng vẫn cần đồng bộ toàn group.
- KIP-848 (giao thức consumer group thế hệ mới): GA ở Kafka 4.0, consumer bật bằng `group.protocol=consumer` (opt-in). Phối hợp chuyển sang group coordinator phía broker, rebalance gia tăng, không cần rào đồng bộ toàn cục.
- Trong franz-go v1.22.4: `kgo.ServerSideBalancer()` bật KIP-848, cần Kafka 4.0+; chú thích của thư viện khuyên chỉ dùng từ Kafka 4.3+ vì trước đó có thể gặp lỗi `STALE_MEMBER_EPOCH` khi commit (đã đọc trong mã nguồn; là ý kiến của tác giả thư viện).

Bẫy kinh điển: consumer xử lý một lô quá lâu (gọi ES chậm), vượt `max.poll.interval.ms`, bị đá khỏi group, partition chuyển cho consumer khác, lô đó bị xử lý lại (trùng), có khi thành vòng lặp. Cách chữa: lô nhỏ hơn, xử lý song song trong lô, hoặc tách poll khỏi xử lý nhưng cẩn thận commit.

### 3.4 Thứ tự theo partition và chọn key cho EDR

Kafka chỉ đảm bảo thứ tự TRONG một partition. Muốn mọi sự kiện của một máy theo đúng thứ tự (cần cho correlation chuỗi process: Word sinh PowerShell rồi PowerShell mở kết nối mạng), dùng key là `agent_id`, hoặc `tenant_id:agent_id` cho hệ multi-tenant.

| Lựa chọn key | Ưu | Nhược |
|---|---|---|
| `agent_id` | Thứ tự theo máy, correlation trong một consumer | Agent ồn bất thường (bị tấn công, lỗi lặp log) tạo hot partition |
| `tenant_id` | Cô lập theo khách hàng | Khách lớn dồn hết vào một partition: hot partition nặng |
| `tenant_id:agent_id` | Vừa thứ tự theo máy, vừa rải đều | Truy vấn "mọi thứ của tenant" phải đọc nhiều partition (thường không cần ở tầng stream) |
| Không key | Rải đều nhất | Mất thứ tự theo máy |

Topic tách theo loại sự kiện (process, network, file) hay chung? Chung một topic thì giữ được thứ tự xuyên loại của một máy (process rồi network). Tách thì từng consumer chỉ đọc thứ nó cần và retention khác nhau được. Câu trả lời tốt: telemetry thô chung một topic key theo máy; sau normalize mới tách theo loại nếu cần.

### 3.5 Replication: leader, follower, ISR, acks, min.insync.replicas

- Mỗi partition có replication factor (thường 3): một leader nhận đọc ghi, các follower kéo dữ liệu từ leader.
- ISR (in-sync replicas): tập replica đang theo kịp leader.
- `acks=all` + `min.insync.replicas=2` + replication factor 3: một ghi chỉ thành công khi ít nhất 2 replica có nó. Mất 1 broker vẫn không mất dữ liệu đã ack, vẫn ghi được. Mất 2 broker thì ghi bị từ chối (`NotEnoughReplicas`) thay vì nhận rồi có nguy cơ mất.
- `unclean.leader.election.enable=false`: không bầu replica tụt hậu làm leader (tránh mất dữ liệu, chấp nhận partition tạm không sẵn sàng).

| Cấu hình | Mất 1 broker | Rủi ro |
|---|---|---|
| RF=1 | Partition chết, có thể mất dữ liệu | Không dùng production |
| RF=3, acks=1 | Còn chạy | Leader chết ngay sau khi ack, trước khi follower kịp kéo: mất record đã ack |
| RF=3, acks=all, min.insync=1 | Còn chạy | ISR co về 1 thì thực chất như acks=1 |
| RF=3, acks=all, min.insync=2 | Còn chạy, không mất | Mất 2 broker thì ngừng nhận ghi |

### 3.6 Retention và log compaction

- Retention theo thời gian (`retention.ms`) hoặc dung lượng (`retention.bytes`), xoá theo segment. Kafka không xoá khi consumer đọc. Với EDR, retention vài ngày trên topic telemetry là "bộ đệm phục hồi": ES sập một ngày, dữ liệu vẫn nằm ở Kafka chờ nạp lại.
- Log compaction (`cleanup.policy=compact`): giữ bản ghi MỚI NHẤT cho mỗi key, xoá bản cũ; tombstone (value null) để xoá key. Hợp với dữ liệu dạng "trạng thái hiện tại": trạng thái agent, policy đang áp cho host group, phiên bản rule hiện hành. Consumer mới đọc từ đầu topic compacted là dựng được trạng thái đầy đủ.

### 3.7 Idempotent producer, transactions, exactly-once

- Idempotent producer (`enable.idempotence=true`, mặc định bật từ Kafka 3.0): mỗi producer có producer id, mỗi record có sequence number theo partition; broker loại bản trùng do producer retry. Phạm vi: một phiên producer, một partition. Producer khởi động lại với id mới thì không chặn trùng xuyên phiên.
- Transactions (`transactional.id`): ghi nguyên tử nhiều partition và commit offset của consumer trong cùng transaction (mẫu consume-transform-produce). Consumer phía sau đọc với `isolation.level=read_committed` để không thấy record của transaction bị huỷ.
- Exactly-once semantics (EOS) của Kafka: chỉ trong phạm vi Kafka tới Kafka. Ghi ra hệ ngoài (PostgreSQL, ES, ClickHouse) vẫn cần sink idempotent (upsert theo event_id) hoặc lưu offset trong cùng transaction với dữ liệu ở DB đích. Câu trả lời đúng cho "Kafka có exactly-once không": có EOS cho Kafka tới Kafka; end-to-end với DB là "effectively-once" nhờ idempotent consumer.

### 3.8 KRaft, Share Groups

- KRaft: từ 4.0 Kafka chạy hoàn toàn không ZooKeeper; metadata quản lý bằng một quorum controller dùng Raft. Bẫy: vẽ ZooKeeper trong kiến trúc Kafka năm 2026 là lỗi thời.
- Kafka 4.0 cũng: client và Streams cần Java 11, broker/Connect/tools cần Java 17; KIP-896 gỡ các phiên bản protocol API cũ, cần broker từ 2.1 trở lên trước khi nâng client Java.
- Share Groups (KIP-932, "Queues for Kafka"): early access ở 4.0, production-ready ở 4.2. Nhiều consumer trong một share group cùng đọc một partition, ack từng record, giống work queue. Đổi lại: mất thứ tự theo partition. Kafka 4.2 còn thêm kiểu ack RENEW, adaptive batching cho share coordinator, giới hạn số record fetch, lag metrics; Kafka Streams có server-side rebalance GA (tập tính năng hạn chế) và DLQ trong exception handler. Mức tính năng chi tiết của share group (có DLQ riêng không) chưa được kiểm.
- Cách nói khi phỏng vấn: "em biết Kafka đã có share groups, production-ready từ 4.2, làm mờ ranh giới với work queue; em chưa dùng thực tế".

### 3.9 Vì sao Kafka nhanh

1. Ghi tuần tự (append) vào segment file: đĩa (kể cả HDD) ghi tuần tự rất nhanh so với ghi ngẫu nhiên.
2. Dựa vào page cache của hệ điều hành thay vì cache trong heap JVM: consumer đọc dữ liệu vừa ghi thường trúng RAM.
3. Zero-copy (`sendfile`): gửi dữ liệu từ page cache ra socket không chép qua user space.
4. Batching và nén theo lô ở cả producer, broker, consumer.
5. Broker "ngốc": không theo dõi trạng thái từng message, không định tuyến phức tạp; consumer tự quản offset.
6. Song song theo partition.

Lưu ý: zero-copy mất tác dụng khi dùng TLS giữa broker và client vì dữ liệu phải mã hoá trong user space (chưa kiểm lại nguyên văn). Với EDR bắt buộc mã hoá, đây là chi phí CPU cần tính khi sizing.

### 3.10 Commit offset: khi nào và thế nào

| Chiến lược | Ngữ nghĩa | Rủi ro |
|---|---|---|
| Auto-commit định kỳ | Gần at-most-once hoặc at-least-once tuỳ thời điểm crash | Commit trước khi xử lý xong thì crash là mất |
| Commit SAU khi xử lý/ghi sink xong | At-least-once | Crash giữa ghi và commit thì đọc lại, cần sink idempotent |
| Lưu offset trong DB đích cùng transaction với dữ liệu | Effectively-once | Consumer phải tự seek offset từ DB khi khởi động/rebalance |
| Transactions Kafka tới Kafka | Exactly-once trong Kafka | Chỉ khi đích cũng là Kafka |

Lag (độ trễ consumer) = offset cuối của partition trừ offset đã commit. Đây là chỉ số sống còn: lag tăng đều nghĩa là consumer không theo kịp, cần scale hoặc tối ưu sink.

### 3.11 Client Go

| Thư viện | Đặc điểm | Ghi chú |
|---|---|---|
| `github.com/twmb/franz-go` | Thuần Go, đầy đủ tính năng (transactions/EOS, KIP-848 opt-in) | v1.22.4 là bản mới nhất khi soạn (tải về 19/12/2026) |
| `github.com/confluentinc/confluent-kafka-go` | Bọc librdkafka bằng cgo, chính chủ Confluent | cgo làm build/cross-compile phức tạp hơn |
| `github.com/segmentio/kafka-go` | Thuần Go, API đơn giản | Ít tính năng hơn, không hỗ trợ transactions |

Tình trạng bảo trì hiện tại của confluent-kafka-go và segmentio/kafka-go chưa được kiểm; nên xem lịch sử release trước khi chọn.

Phác thảo với franz-go (đã `go vet` với v1.22.4, chưa chạy với broker thật):

```go
package kf

import (
	"context"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

const topicTelemetry = "edr.telemetry.v1"

// NewProducer: acks=all và idempotent write là mặc định của franz-go;
// ghi rõ để người đọc thấy ý đồ.
func NewProducer(brokers []string) (*kgo.Client, error) {
	return kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerLinger(5*time.Millisecond),              // gom lô tối đa 5 ms
		kgo.ProducerBatchCompression(kgo.ZstdCompression()), // nén theo lô
	)
}

// Gửi một sự kiện: key = tenant:agent ⇒ cùng máy luôn vào cùng partition
// ⇒ giữ thứ tự sự kiện của máy đó.
func SendEvent(ctx context.Context, cl *kgo.Client, tenantID, agentID string, ev []byte) error {
	rec := &kgo.Record{Topic: topicTelemetry, Key: []byte(tenantID + ":" + agentID), Value: ev}
	return cl.ProduceSync(ctx, rec).FirstErr()
}

// NewConsumer: tắt auto-commit, chặn rebalance trong lúc đang xử lý một lô.
func NewConsumer(brokers []string, group string) (*kgo.Client, error) {
	return kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topicTelemetry),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	)
}

// Run: poll một lô, ghi xuống sink (ES/ClickHouse) bằng bulk, CHỈ commit
// offset khi sink thành công ⇒ at-least-once. Sink phải idempotent (dùng
// event_id làm khoá) vì crash giữa "ghi xong" và "commit" sẽ đọc lại lô.
func Run(ctx context.Context, cl *kgo.Client, sink func(context.Context, []*kgo.Record) error, log *slog.Logger) {
	for {
		fetches := cl.PollRecords(ctx, 5000)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return
		}
		fetches.EachError(func(t string, p int32, err error) {
			log.Error("kafka fetch lỗi", "topic", t, "partition", p, "err", err)
		})
		var batch []*kgo.Record
		fetches.EachRecord(func(r *kgo.Record) { batch = append(batch, r) })

		for attempt := 0; len(batch) > 0; attempt++ {
			err := sink(ctx, batch)
			if err == nil {
				break
			}
			// Sink tạm lỗi: thử lại tại chỗ (không poll tiếp, không commit).
			// Lag tăng nhưng không mất dữ liệu. Bản thật: lỗi vĩnh viễn
			// từng record ⇒ đẩy sang topic DLQ rồi đi tiếp.
			log.Warn("sink lỗi, thử lại", "err", err, "attempt", attempt)
			select {
			case <-ctx.Done():
				cl.AllowRebalance()
				return
			case <-time.After(min(time.Duration(attempt+1)*time.Second, 30*time.Second)):
			}
		}
		if err := cl.CommitRecords(ctx, batch...); err != nil {
			log.Warn("commit offset lỗi, lô có thể bị đọc lại", "err", err)
		}
		cl.AllowRebalance()
	}
}
```

Giải thích:
- `BlockRebalanceOnPoll` + `AllowRebalance`: giữa poll và allow, client không nhả partition cho rebalance, nên không có chuyện đang ghi lô thì partition đã thuộc consumer khác và commit nhầm chủ. Đổi lại phải xử lý lô nhanh, nếu không rebalance của cả group bị treo.
- Vì sao retry tại chỗ thay vì poll tiếp: nếu poll tiếp mà không commit, vị trí đọc trong bộ nhớ vẫn tiến lên, lô lỗi bị bỏ qua cho tới khi consumer khởi động lại. Retry tại chỗ giữ đúng thứ tự và không mất dữ liệu; cái giá là một sink chết làm cả partition dừng (lag tăng). Đó là đánh đổi cố ý cho pipeline lưu trữ.
- Retry topic và DLQ topic là cách Kafka thay cho DLX của RabbitMQ: record lỗi vĩnh viễn được produce sang `edr.telemetry.v1.dlq` kèm header lý do, consumer đi tiếp.

### 3.12 Giám sát Kafka cần gì

- Consumer lag theo group và partition (quan trọng nhất).
- Under-replicated partitions, ISR co lại.
- Tỉ lệ lỗi produce, độ trễ produce.
- Dung lượng đĩa broker so với retention.
- Số lần rebalance.

### Câu hỏi nhanh tự kiểm

1. Vì sao số partition là trần song song của một consumer group?
2. `acks=all` mà `min.insync.replicas=1` thì an toàn chưa?
3. Kafka có exactly-once không? Trả lời đầy đủ.
4. Consumer xử lý chậm hơn `max.poll.interval.ms` thì sao?
5. Key nào cho topic telemetry EDR, và rủi ro của nó?
6. KIP-848 thay đổi gì?

<details>
<summary>Đáp án</summary>

1. Trong một group mỗi partition chỉ gán cho một consumer; consumer nhiều hơn partition sẽ rảnh.
2. Chưa. ISR co về chỉ còn leader thì ack ngay khi leader ghi, leader chết là mất. Cần `min.insync.replicas=2` với RF=3.
3. Có EOS trong phạm vi Kafka tới Kafka (idempotent producer + transactions + read_committed). Ra hệ ngoài thì là effectively-once nhờ sink idempotent hoặc lưu offset cùng transaction với dữ liệu.
4. Bị coi là chết, đá khỏi group, rebalance, partition sang consumer khác, lô bị xử lý lại.
5. `tenant_id:agent_id`: giữ thứ tự theo máy, rải đều. Rủi ro: agent ồn tạo hot partition; đổi số partition làm xáo ánh xạ key.
6. Đưa việc phân partition về group coordinator phía broker, rebalance gia tăng, không còn rào đồng bộ toàn group; GA ở 4.0, consumer opt-in `group.protocol=consumer`.

</details>

Nguồn:
- https://kafka.apache.org/blog/2025/03/18/apache-kafka-4.0.0-release-announcement/
- https://kafka.apache.org/blog/2025/09/04/apache-kafka-4.1.0-release-announcement/
- https://kafka.apache.org/blog/2026/02/17/apache-kafka-4.2.0-release-announcement/
- https://kafka.apache.org/43/getting-started/upgrade/
- https://kafka.apache.org/documentation/ (chưa kiểm lại nguyên văn)
- https://cwiki.apache.org/confluence/display/KAFKA/KIP-848%3A+The+Next+Generation+of+the+Consumer+Rebalance+Protocol (chưa kiểm lại nguyên văn)
- https://github.com/twmb/franz-go (API đối chiếu mã nguồn v1.22.4)
- https://github.com/confluentinc/confluent-kafka-go
- https://github.com/segmentio/kafka-go

---

## 4. RabbitMQ vs Kafka, NATS JetStream, cách chọn

### 4.1 Bảng so sánh

| Tiêu chí | RabbitMQ (classic/quorum queue) | RabbitMQ Stream | Kafka |
|---|---|---|---|
| Mô hình | Queue, smart broker, push | Log, đọc theo offset | Log, dumb broker, pull |
| Sau khi xử lý | Ack xong thì xoá | Không xoá, xoá theo retention | Không xoá, xoá theo retention hoặc compaction |
| Định tuyến | Rất linh hoạt: direct/topic/fanout/headers, binding | Theo stream (super stream chia partition) | Chỉ theo topic + partition (key) |
| Replay | Không | Có | Có (seek offset hoặc timestamp) |
| Nhiều hệ tiêu thụ cùng dữ liệu | Mỗi hệ một queue (fanout nhân bản dữ liệu) | Nhiều consumer đọc chung | Nhiều consumer group đọc chung một bản |
| Thứ tự | FIFO trong queue; vỡ khi nhiều consumer/requeue | Trong stream/partition | Trong partition (theo key) |
| Đơn vị song song | Số consumer trên queue | Partition của super stream | Số partition |
| Ack | Từng message (ack/nack/reject) | Offset | Commit offset (theo vị trí, không theo từng message); share group ack từng record |
| Retry, delay, DLQ | Có sẵn: DLX, TTL, delivery-limit | Tự làm | Tự làm (retry topic, DLQ topic); Streams có DLQ handler từ 4.2 |
| Ưu tiên (priority) | Có | Không | Không |
| Lưu lâu | Không phải mục đích | Có | Có, là mục đích chính |
| Thông lượng | Tốt; giảm khi persistent + confirm từng cái | Cao | Rất cao (tuần tự, page cache, zero-copy, batch) |
| Độ trễ | Thấp cho từng message | Thấp | Thấp tới vừa (phụ thuộc linger/batch) |
| Nhân bản/HA | Quorum queue (Raft) | Có | ISR, acks, min.insync.replicas |
| Metadata | Khepri (Raft) thay Mnesia | Như RabbitMQ | KRaft (bỏ ZooKeeper từ 4.0) |
| Vận hành | Đơn giản hơn | Như RabbitMQ | Phải lo partition, retention, rebalance, lag |

Không đưa con số thông lượng tuyệt đối: phụ thuộc phần cứng, kích thước message, cấu hình độ bền; research notes không có benchmark chính chủ cập nhật 2026.

### 4.2 NATS JetStream (sơ lược)

NATS là hệ messaging viết bằng Go, rất nhẹ. JetStream là lớp persistence của NATS: stream + consumer (push hoặc pull), ack, replay, dedup theo header `Nats-Msg-Id` trong một cửa sổ thời gian, nhân bản bằng Raft. Hợp khi muốn một hệ gọn cho cả request/reply, pub/sub và stream có lưu, nhất là ở edge. (chưa kiểm lại nguyên văn)

### 4.3 Hướng dẫn chọn

```mermaid
flowchart TD
  A[Cần gửi message giữa các thành phần] --> B{Nhiều hệ cùng đọc một dữ liệu<br/>và/hoặc cần replay?}
  B -- Có --> C{Khối lượng rất lớn, giữ nhiều ngày?}
  C -- Có --> K[Kafka]
  C -- Vừa phải, đã có RabbitMQ --> S[RabbitMQ Stream]
  B -- Không --> D{Cần định tuyến linh hoạt, delay/retry,<br/>priority, ack từng việc?}
  D -- Có --> R[RabbitMQ quorum queue]
  D -- Không, chỉ cần pub/sub nhẹ --> N[NATS / Redis Pub/Sub]
```

Câu hỏi để tự hỏi:
1. Message là "việc" hay "sự thật"?
2. Có bao nhiêu hệ đọc cùng dữ liệu, và có cần đọc lại không?
3. Thứ tự cần ở mức nào (toàn cục, theo key, không cần)?
4. Khối lượng và thời gian giữ?
5. Đội vận hành quen cái nào?

### 4.4 Áp vào EDR

Telemetry từ agent tới server: chọn Kafka (hoặc RabbitMQ Stream nếu đã có RabbitMQ và khối lượng vừa phải), vì:
- Khối lượng lớn và liên tục (nhiều agent, mỗi agent nhiều event/giây).
- Ít nhất ba consumer group độc lập: detection, lưu trữ (ES/OpenSearch, ClickHouse), forward SIEM. Mỗi group đọc đủ dữ liệu mà không nhân bản.
- Replay: ra rule detection mới thì chạy lại trên dữ liệu vài ngày gần nhất; sửa bug normalize thì nạp lại.
- Đệm phục hồi: ES chậm hoặc sập, dữ liệu nằm ở Kafka, lag tăng chứ không mất.
- Thứ tự theo máy qua key `tenant_id:agent_id`.

RabbitMQ vẫn hợp ở:
- Task queue nền: tạo báo cáo, gửi email/webhook cảnh báo, gọi SOAR, export dữ liệu điều tra. Cần retry có delay, DLQ, priority.
- Điều phối lệnh tới agent (cách ly máy, kill process, thu thập file) ở phía server: mỗi lệnh là một "việc" cần ack, có thể có TTL (lệnh quá hạn thì bỏ), định tuyến theo nhóm máy (topic exchange `cmd.<tenant>.<group>`). Đường cuối từ server tới agent thường là kết nối dài hạn agent tự mở (gRPC stream hoặc WebSocket qua mTLS) vì agent nằm sau NAT/firewall; MQ chỉ nằm giữa các service phía server. (đề xuất)
- RPC kiểu request/reply qua queue reply exclusive (ít dùng hơn gRPC).

Kiến trúc lai hợp lý (đề xuất): Kafka cho luồng telemetry; RabbitMQ (hoặc chính gRPC stream) cho lệnh và job nền.

### 4.5 Kịch bản trung thực: "JD yêu cầu Kafka, dự án em dùng RabbitMQ"

Trả lời 60 giây (nói tự nhiên):

> "Dạ đúng là dự án em dùng RabbitMQ, chưa dùng Kafka trong production. Em nói rõ phần em đã làm: ở phía Go em đã làm phần ghi transactional outbox, tức là sự kiện như product.created được INSERT vào bảng outbox trong cùng transaction với nghiệp vụ, và Go giữ kết nối RabbitMQ có tự nối lại cho health check. Publisher đọc outbox và consumer hiện vẫn ở phía NestJS, em sẽ port sang Go ở giai đoạn sau. Về bản chất thì những thứ khó nhất của MQ em đã phải nghĩ: at-least-once nên consumer phải idempotent, dự án có bảng processed_events khoá theo event_id và tên consumer; outbox để tránh dual-write; DLQ và prefetch để chống poison message và backpressure. Khi chuyển sang Kafka, em hiểu cách thiết kế sẽ đổi ở mấy chỗ: ack từng message thay bằng commit offset theo partition, thứ tự phụ thuộc chọn key, phải lo rebalance và theo dõi consumer lag, retry và DLQ phải tự làm bằng topic riêng. Với telemetry EDR em sẽ chọn Kafka vì cần replay khi ra rule mới và có nhiều consumer group cùng đọc. Em đã viết thử producer/consumer bằng franz-go và có thể dựng Kafka KRaft bằng Docker để thử các ca lỗi."

(Câu cuối chỉ nói khi em đã thực sự làm spike ở mục 9. Chưa làm thì đổi thành "em đang dựng thử".)

Hỏi sâu 1: "Vậy em chuyển hệ thống của em sang Kafka thì cụ thể đổi những gì?"
> "Em giữ nguyên outbox và processed_events. Relay thay vì publish vào exchange với routing key thì produce vào topic, key là aggregate_id để các sự kiện của cùng một sản phẩm vào cùng partition, giữ thứ tự. Consumer bỏ ack từng message, thay bằng xử lý lô rồi commit offset sau khi transaction DB commit. Topic exchange product.* sẽ thành hoặc một topic product-events cho mọi loại, consumer tự lọc theo header event_type, hoặc mỗi loại một topic. Retry có delay mà RabbitMQ làm bằng TTL cộng DLX thì sang Kafka em làm bằng topic retry và topic DLQ. Và em thêm giám sát consumer lag."

Hỏi sâu 2: "Consumer của em crash sau khi ghi DB nhưng trước khi commit offset thì sao?"
> "Khi khởi động lại hoặc partition sang consumer khác, nó đọc lại từ offset đã commit, tức là xử lý lại lô đó. Vì em ghi processed_events trong cùng transaction với nghiệp vụ, lần thứ hai INSERT ON CONFLICT DO NOTHING trả 0 dòng nên em bỏ qua. Nếu sink là ES thì em dùng event_id làm _id. Nên không trùng về mặt kết quả."

Hỏi sâu 3: "Em chọn bao nhiêu partition?"
> "Em tính ngược từ thông lượng: đo một consumer xử lý được bao nhiêu event/giây với sink thật, lấy thông lượng mục tiêu lúc cao điểm chia ra, rồi nhân hệ số dư cho tăng trưởng, vì tăng partition sau này làm xáo ánh xạ key. Em không có con số cố định khi chưa đo."

Hỏi sâu 4: "RabbitMQ có làm được replay không?"
> "Classic và quorum queue thì không, ack là mất. RabbitMQ có Stream từ 3.9, đọc theo offset, có retention, replay được. Nếu đã có RabbitMQ và khối lượng vừa phải thì Stream là lựa chọn; khối lượng rất lớn và hệ sinh thái connector thì Kafka mạnh hơn."

Hỏi sâu 5: "Em hiểu ISR là gì?"
> "In-sync replicas, tập replica đang theo kịp leader. Với acks=all, leader chỉ ack khi mọi replica trong ISR đã có record; min.insync.replicas đặt số tối thiểu của ISR để chấp nhận ghi. Replication factor 3 và min.insync 2 thì mất một broker không mất dữ liệu, mất hai thì Kafka từ chối ghi chứ không nhận rồi làm mất."

Bẫy: nói "em biết Kafka" rồi kể lý thuyết chung chung; hoặc ngược lại, giấu là chưa dùng. Người phỏng vấn kiểm rất nhanh bằng câu về offset, rebalance, ISR.

### Câu hỏi nhanh tự kiểm

1. Ba lý do telemetry EDR hợp Kafka hơn queue?
2. Hai chỗ trong EDR mà RabbitMQ vẫn hợp?
3. RabbitMQ Stream khác quorum queue ở điểm nào?

<details>
<summary>Đáp án</summary>

1. Nhiều consumer group cùng đọc (detection, lưu trữ, SIEM); replay khi ra rule mới hoặc sửa normalize; thông lượng lớn và đệm phục hồi khi sink chậm.
2. Task queue nền có retry/delay/DLQ (báo cáo, webhook, SOAR); điều phối lệnh tới agent ở phía server với TTL và định tuyến theo nhóm.
3. Stream là log, đọc không xoá, theo offset, replay được, nhiều consumer đọc chung; quorum queue xoá khi ack, chia việc giữa consumer, có delivery-limit.

</details>

Nguồn:
- https://www.rabbitmq.com/docs/confirms
- https://www.rabbitmq.com/docs/4.2/quorum-queues
- https://kafka.apache.org/blog/2025/03/18/apache-kafka-4.0.0-release-announcement/
- https://kafka.apache.org/blog/2026/02/17/apache-kafka-4.2.0-release-announcement/
- https://opensearch.org/blog/unveiling-opensearch-3-0/
- https://docs.nats.io/nats-concepts/jetstream (chưa kiểm lại nguyên văn)

---

## 5. Ngữ nghĩa giao nhận và các mẫu tin cậy

Đây là phần người phỏng vấn đào sâu nhất, vì nó không phụ thuộc broker cụ thể và lộ ra ngay ai đã từng làm thật.

### 5.1 Ba ngữ nghĩa

| Ngữ nghĩa | Cách đạt | Hệ quả |
|---|---|---|
| At-most-once | Ack/commit TRƯỚC khi xử lý, không retry | Có thể mất, không trùng |
| At-least-once | Ack/commit SAU khi xử lý, có retry | Không mất, có thể trùng |
| Exactly-once | Không có end-to-end khi có hệ ngoài; Kafka có EOS trong phạm vi Kafka | |
| Effectively-once | At-least-once + consumer idempotent | Kết quả như xử lý đúng một lần |

Trùng sinh ra từ đâu (nói được ít nhất ba chỗ):
1. Publisher gửi, broker nhận, confirm bị mất (mạng đứt, timeout) ⇒ publisher gửi lại.
2. Consumer xử lý xong, crash trước khi ack/commit ⇒ broker giao lại.
3. Outbox relay publish xong, chết trước khi đánh dấu PUBLISHED ⇒ lần sau publish lại.
4. Rebalance Kafka giữa lúc xử lý và commit.

Mất sinh ra từ đâu:
1. Không bật publisher confirm, broker chết trước khi ghi đĩa.
2. Message transient hoặc queue không durable.
3. Auto-ack hoặc commit offset trước khi xử lý.
4. Kafka `acks=1` hoặc ISR co về 1.
5. Requeue vô hạn rồi bị delivery-limit đẩy đi mà không có DLX.
6. Dual-write (mục 5.2).

### 5.2 Dual-write problem

Một request cần làm hai việc: ghi PostgreSQL và publish lên broker. Không có transaction chung giữa hai hệ.

| Thứ tự | Lỗi ở giữa | Hậu quả |
|---|---|---|
| Commit DB rồi publish | Crash/broker lỗi sau commit | DB có sản phẩm, không ai được báo: index search thiếu, không gửi email |
| Publish rồi commit DB | Commit lỗi (vi phạm constraint, deadlock) | Consumer nhận sự kiện về thứ không tồn tại |
| Publish trong transaction, trước commit | Commit lỗi | Như trên, còn giữ transaction mở trong lúc gọi mạng |
| Commit rồi publish có retry trong bộ nhớ | Tiến trình chết lúc đang retry | Mất, vì retry chỉ sống trong RAM |

Không thứ tự nào đúng. Lời giải là đưa việc "publish" về thành một việc ghi DB.

### 5.3 Transactional outbox

Ý tưởng: trong CÙNG transaction nghiệp vụ, INSERT một dòng vào bảng outbox. Commit thì cả hai cùng có, rollback thì cả hai cùng mất. Một tiến trình riêng (message relay) đọc outbox và publish lên broker. Hệ quả: message có thể bị publish nhiều lần, consumer phải idempotent.

```mermaid
sequenceDiagram
  participant H as Handler (Go)
  participant DB as PostgreSQL
  participant R as Relay (hiện ở Nest)
  participant MQ as RabbitMQ
  participant C as Consumer
  H->>DB: BEGIN
  H->>DB: INSERT/UPDATE nghiệp vụ (products...)
  H->>DB: INSERT platform.outbox_events (event_type = product.created)
  H->>DB: COMMIT
  loop định kỳ
    R->>DB: SELECT ... WHERE status='PENDING' FOR UPDATE SKIP LOCKED
    R->>MQ: publish(routing key = event_type)
    R->>DB: UPDATE status='PUBLISHED'
  end
  MQ->>C: deliver
  C->>DB: INSERT processed_events ON CONFLICT DO NOTHING + nghiệp vụ (cùng tx)
  C->>MQ: ack
```

Trong dự án, phần GHI đã có ở Go:

- `../../internal/platform/outbox/outbox.go`: `Ghi(ctx, tx platformdb.DBTX, e SuKien, luc time.Time)` thực hiện một INSERT trên tx đang mở. Chú thích đầu file: module domain gọi `Ghi` "TRONG tx của chính nó để ghi nghiệp vụ và sự kiện cùng commit hay cùng rollback. Publisher, cleanup vẫn ở Nest (Go chưa đọc outbox)".
- `SuKien` có `AggregateType` (ví dụ `ProductWrite`, `ProductReview`), `AggregateID`, `EventType` (là routing key, ví dụ `product.created`), `Payload` (JSON), `MaxRetries` (0 thì thành 5, khớp `event.maxRetries ?? 5` của Nest).
- `trace_context` luôn ghi JSON literal `'null'::jsonb` (không phải SQL NULL), vì Prisma ghi như vậy khi carrier rỗng và Go chưa có OpenTelemetry (query `../../db/query/platform/outbox.sql`, ID-040 trong `../intentional-diffs.md`).
- Nơi gọi: product write (lát 3e, `../../internal/catalog/product/service_ghi.go` với `product.created/updated/deleted`) và review write (lát 3g, `../../internal/catalog/review/service_ghi.go`).

Bảng trong `../../db/schema.sql`:

```sql
CREATE TYPE platform."OutboxStatus" AS ENUM ('PENDING', 'PUBLISHED', 'FAILED');

CREATE TABLE platform.outbox_events (
    id bigint NOT NULL,                 -- sequence: tăng dần, gần đúng thứ tự ghi
    aggregate_type text NOT NULL,
    aggregate_id text NOT NULL,
    event_type text NOT NULL,           -- routing key
    payload jsonb NOT NULL,
    trace_context jsonb,
    status platform."OutboxStatus" DEFAULT 'PENDING' NOT NULL,
    retry_count integer DEFAULT 0 NOT NULL,
    max_retries integer DEFAULT 5 NOT NULL,
    last_error text,
    next_retry_at timestamp(3) without time zone,
    published_at timestamp(3) without time zone,
    created_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
CREATE INDEX outbox_pending_idx ON platform.outbox_events USING btree (created_at)
  WHERE (status = 'PENDING');
```

`outbox_pending_idx` là partial index: chỉ chứa dòng PENDING. Bảng outbox phình theo thời gian (đa số là PUBLISHED) nhưng index để relay tìm việc vẫn nhỏ. Chi tiết partial index ở [PostgreSQL](05-postgresql.md).

#### Relay ở Nest và vấn đề giữ lock

Theo spec trong repo: publisher của Nest dùng `FOR UPDATE SKIP LOCKED`. Spec §6.5 nguy cơ #4 ghi rằng nhờ đó outbox publisher "thực ra an toàn chạy đôi" (hai instance, hoặc Nest và Go cùng chạy, tự chia việc vì dòng đã bị khoá thì instance kia bỏ qua), nhưng vẫn nên cắt dứt điểm để log đọc được.

Vấn đề: spec §7.8 (Rổ 1, "nội tại thuần, làm ngay") ghi publisher hiện "giữ tới 100 row lock xuyên 100 lần publish". Tức là: mở transaction, khoá tối đa 100 dòng, rồi publish từng message qua mạng, xong mới commit. Hậu quả:

- Transaction dài bằng tổng thời gian 100 lần gọi mạng. Broker chậm (memory alarm) thì transaction treo lâu.
- Transaction mở lâu giữ snapshot cũ, cản autovacuum dọn dead tuple, bảng bloat (xem [PostgreSQL](05-postgresql.md)).
- Chiếm một connection trong pool suốt thời gian đó; dưới PgBouncer transaction mode, chiếm một server connection.
- Relay chết giữa chừng thì rollback, nhưng các message đã publish vẫn đã đi ⇒ lần sau publish lại (trùng, chấp nhận được).

Cách sửa spec ghi: `UPDATE ... WHERE id = ANY($1)` gộp theo lô và "đẩy publish AMQP ra ngoài cửa sổ giữ lock". Phác thảo của em cho SP4 (đề xuất, chưa có trong repo; đã `go vet`, chưa chạy với PostgreSQL thật):

```go
package rel

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type outboxRow struct {
	ID        int64
	EventType string
	Payload   []byte
}

// Bước 1: claim trong một tx NGẮN. SKIP LOCKED để nhiều relay chạy song song
// không chờ nhau; "lease" bằng next_retry_at để relay khác bỏ qua các dòng
// này trong 60 s, sau đó commit ngay: không giữ row lock trong lúc gọi mạng.
const claimSQL = `
WITH picked AS (
  SELECT id FROM platform.outbox_events
  WHERE status = 'PENDING' AND (next_retry_at IS NULL OR next_retry_at <= $2)
  ORDER BY created_at, id
  LIMIT $1
  FOR UPDATE SKIP LOCKED
)
UPDATE platform.outbox_events o
SET next_retry_at = $2 + interval '60 seconds'
FROM picked
WHERE o.id = picked.id
RETURNING o.id, o.event_type, o.payload`

const markPublishedSQL = `
UPDATE platform.outbox_events
SET status = 'PUBLISHED', published_at = $2
WHERE id = ANY($1)`

const markFailedSQL = `
UPDATE platform.outbox_events
SET retry_count = retry_count + 1,
    last_error = $3,
    next_retry_at = $2 + make_interval(secs => least(300, 5 * power(2, retry_count))),
    status = CASE WHEN retry_count + 1 >= max_retries
                  THEN 'FAILED'::platform."OutboxStatus"
                  ELSE 'PENDING'::platform."OutboxStatus" END
WHERE id = ANY($1)`

// RelayOnce chạy một vòng: claim ⇒ publish ngoài tx ⇒ đánh dấu theo lô.
// Publisher là kiểu ở mục 2.14 c).
func RelayOnce(ctx context.Context, pool *pgxpool.Pool, pub *Publisher, now func() time.Time, batch int) (int, error) {
	t := now().UTC().Truncate(time.Millisecond)
	rows, err := pool.Query(ctx, claimSQL, batch, t) // một câu lệnh = một tx tự commit
	if err != nil {
		return 0, err
	}
	picked, err := pgx.CollectRows(rows, pgx.RowToStructByPos[outboxRow])
	if err != nil {
		return 0, err
	}

	var ok, failed []int64
	lastErr := ""
	for _, r := range picked {
		// MessageId = id outbox: consumer dedup bằng processed_events.
		err := pub.Publish(ctx, "flashsale.events", r.EventType, strconv.FormatInt(r.ID, 10), r.Payload)
		if err != nil {
			failed = append(failed, r.ID)
			lastErr = err.Error()
			continue
		}
		ok = append(ok, r.ID)
	}

	t = now().UTC().Truncate(time.Millisecond)
	if len(ok) > 0 {
		if _, err := pool.Exec(ctx, markPublishedSQL, ok, t); err != nil {
			// Đã publish nhưng chưa đánh dấu: hết lease sẽ publish lại ⇒ trùng,
			// consumer idempotent chặn. Không mất.
			return len(ok), err
		}
	}
	if len(failed) > 0 {
		if _, err := pool.Exec(ctx, markFailedSQL, failed, t, lastErr); err != nil {
			return len(ok), err
		}
	}
	return len(ok), nil
}
```

Giải thích những quyết định trong phác thảo:
- Lease bằng `next_retry_at` thay vì thêm trạng thái `IN_FLIGHT`: enum `OutboxStatus` chỉ có PENDING/PUBLISHED/FAILED và Prisma sở hữu DDL trong cửa sổ strangler; đổi enum cần migration phía Nest. Dùng cột sẵn có để không phải đụng schema. Cái giá: `next_retry_at` mang hai nghĩa (lịch retry và lease), phải ghi rõ trong code.
- Một câu `WITH ... FOR UPDATE SKIP LOCKED ... UPDATE ... RETURNING` chạy như một transaction tự commit: khoá chỉ tồn tại trong vài mili giây của câu lệnh, không xuyên qua lần gọi mạng nào.
- `WHERE id = ANY($1)` với mảng: một câu cho cả lô, và một câu SQL cố định để plan cache không thrash theo độ dài danh sách (cùng lý do với `= ANY($1::uuid[])` trong spec §7.8).
- `ORDER BY created_at, id` dùng được `outbox_pending_idx`. Thời gian truyền từ app (`now`) vì schema dùng `timestamp(3) without time zone` và dự án bắt buộc đồng hồ UTC ở app (`clock.NowUTC`, self-test từ chối boot nếu TimeZone phiên PG khác UTC).
- `last_error` chỉ giữ lỗi cuối của lô: giản lược; bản thật ghi lỗi theo từng dòng.
- Backoff `5 * 2^retry_count` giây, trần 300s; quá `max_retries` thì FAILED để người xem và replay tay.
- Thứ tự: dòng lỗi được retry sau, trong khi dòng sau nó đã đi ⇒ consumer có thể thấy `product.updated` trước một `product.created` đang retry. Consumer phải chịu được (mục 5.7), hoặc relay dừng cả aggregate khi một dòng của aggregate đó lỗi (phức tạp hơn).
- Nest và Go cùng chạy relay: vẫn an toàn nhờ SKIP LOCKED và lease, nhưng spec chọn cắt dứt điểm.

#### Dọn bảng outbox

Dòng PUBLISHED cần xoá định kỳ. Dự án có cron `outbox-cleanup` ở Nest dùng `pg_try_advisory_xact_lock(hashtext('...'))` để chỉ một instance chạy; spec §6.5 nguy cơ #1 cảnh báo Go phải gọi `hashtext()` phía server với đúng chuỗi literal, nếu tự hash bằng Go thì hai key khác nhau và cả hai cùng chạy. Bảng lớn hơn thì partition theo thời gian rồi drop partition cũ (rẻ hơn DELETE nhiều).

### 5.4 Polling publisher và CDC

| | Polling publisher | CDC (transaction log tailing) |
|---|---|---|
| Cách làm | Relay query bảng outbox định kỳ | Đọc WAL của PostgreSQL qua logical decoding (pgoutput), ví dụ Debezium |
| Độ trễ | Bằng chu kỳ poll (vài trăm ms tới vài giây) | Thấp |
| Tải DB | Query lặp lại, UPDATE đánh dấu | Không query bảng; đọc WAL |
| Thành phần thêm | Không | Debezium, Kafka Connect (thường đi với Kafka) |
| Rủi ro riêng | Lock, bloat nếu làm sai | Replication slot treo (connector chết) làm WAL phình đầy đĩa |
| Thứ tự | Theo query, dễ đảo khi retry | Theo thứ tự commit trong WAL |

Debezium có Outbox Event Router (SMT, single message transform): đọc bảng outbox qua CDC rồi định tuyến theo cột `aggregatetype` sang topic Kafka tương ứng. Khi đó không cần cột status, dòng outbox có thể xoá ngay sau khi ghi (WAL vẫn giữ sự kiện). (chưa kiểm lại nguyên văn)

Với dự án hiện tại (RabbitMQ, không Kafka Connect), polling là lựa chọn hợp lý. Với hệ EDR dùng Kafka, CDC đáng cân nhắc cho sự kiện từ DB quản trị (policy, IoC thay đổi), còn telemetry thì agent gửi thẳng vào ingest, không đi qua outbox.

### 5.5 Inbox / idempotent consumer

Consumer ghi lại "event này, consumer này, đã xử lý" vào một bảng, CÙNG transaction với thay đổi nghiệp vụ. Trùng thì bỏ qua.

Dự án có sẵn bảng (`../../db/schema.sql`):

```sql
CREATE TABLE platform.processed_events (
    event_id text NOT NULL,
    consumer text NOT NULL,
    processed_at timestamp(3) without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
ALTER TABLE platform.processed_events
  ADD CONSTRAINT processed_events_pkey PRIMARY KEY (event_id, consumer);
```

Khoá kép `(event_id, consumer)`: một sự kiện được nhiều consumer khác nhau xử lý (rebuild product_view, gửi thông báo), mỗi consumer dedup riêng. Nếu PK chỉ là `event_id` thì consumer thứ hai sẽ tưởng đã xử lý rồi. Ở Go hiện chưa có code dùng bảng này (consumer vẫn ở Nest).

Phác thảo Go (đề xuất, đã `go vet`):

```go
// HandleOnce: inbox/idempotent consumer. Ghi dấu (event_id, consumer) và
// làm nghiệp vụ trong CÙNG một tx; trùng thì bỏ qua.
func HandleOnce(ctx context.Context, pool *pgxpool.Pool, consumer string, d amqp.Delivery,
	apply func(ctx context.Context, tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO platform.processed_events (event_id, consumer) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			d.MessageId, consumer)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // đã xử lý trước đó: không làm lại, caller vẫn ack
		}
		return apply(ctx, tx)
	})
}
```

Dòng thời gian các ca crash:

| Crash ở đâu | Điều xảy ra | Kết quả |
|---|---|---|
| Trước commit | Rollback cả dấu lẫn nghiệp vụ; chưa ack ⇒ broker giao lại | Xử lý lại từ đầu, đúng |
| Sau commit, trước ack | Broker giao lại; INSERT trả 0 dòng ⇒ bỏ qua, ack | Không làm hai lần |
| Sau ack | Xong | Đúng |
| Hai consumer nhận cùng event song song (redelivery sang consumer khác) | Một bên INSERT thành công; bên kia chờ khoá của dòng PK đó, rồi thấy xung đột ⇒ 0 dòng | Một lần |

Lưu ý:
- Event id phải ổn định qua các lần publish lại: dùng id outbox (hoặc UUID sinh lúc ghi outbox), không sinh mới lúc publish.
- Bảng phình: dọn theo TTL lớn hơn cửa sổ trùng có thể xảy ra (ví dụ vài ngày), hoặc partition theo thời gian.
- Khi nghiệp vụ là "gọi hệ ngoài không transaction được" (gửi email), inbox chỉ giảm trùng, không loại hết: crash sau khi gửi email, trước commit ⇒ gửi lại. Cần idempotency key ở phía hệ ngoài nếu có.

Thay thế cho bảng inbox: thiết kế thao tác tự nhiên idempotent, ví dụ upsert theo khoá tự nhiên, `UPDATE ... SET rating = $x WHERE version < $v`, ES index với `_id = event_id`.

### 5.6 HTTP Idempotency-Key: idempotency ở tầng API

Khác tầng với inbox: inbox chống trùng giữa broker và consumer; Idempotency-Key chống trùng khi CLIENT bấm lại hoặc retry request HTTP (mạng chập chờn, timeout phía client).

Dự án có ở Go: `../../internal/platform/idempotency/idempotency.go` (port IdempotencyService + IdempotencyInterceptor của Nest, lát 3g, dùng cho review write). Vòng đời kiểu Stripe:

```mermaid
stateDiagram-v2
  [*] --> Claim: request có header Idempotency-Key
  Claim --> Run: INSERT ON CONFLICT DO NOTHING chèn được (lần đầu)
  Claim --> R422: dòng cũ, hash body khác
  Claim --> Replay: dòng cũ COMPLETED
  Claim --> R409: dòng cũ IN_PROGRESS, khoá chưa quá 30s
  Claim --> Run: dòng cũ IN_PROGRESS, khoá quá 30s (chiếm lại, log "Stale lock takeover")
  Run --> Complete: handler thành công, lưu status + body
  Run --> Release: handler hoặc validation lỗi, DELETE dòng
  Replay --> [*]: trả response đã lưu
```

Chi tiết từ code:
- Hằng: `khoaCuaSo = 30 * time.Second` (LOCK_WINDOW_MS), `ttl = 24 * time.Hour`, header `idempotency-key`.
- Claim chạy trong một transaction: `ClaimIdempotency` (INSERT ... ON CONFLICT DO NOTHING); không chèn được thì `GetIdempotency` đọc dòng cũ rồi quyết định.
- Khoá dòng theo `(user_id, endpoint, key)`, với endpoint là `"<METHOD> <mẫu route>"`, ví dụ `POST /api/v1/reviews/:id`. Cùng key nhưng khác user hoặc khác route là khác nhau.
- Hash request: sha256 của JSON chuẩn hoá (key object sắp theo thứ tự sort mặc định của JavaScript, tức so theo đơn vị UTF-16, để byte hash khớp Nest). Cùng key, body khác ⇒ 422 "Idempotency-Key đã được dùng với request body khác".
- Release (`Nha`) xoá dòng và bỏ qua lỗi; Complete (`Xong`) lưu status code và body.
- Interceptor của Nest chạy sau guard và trước pipe validation, nên lỗi validation cũng release; Go gọi theo đúng thứ tự đó.

Câu hỏi hay gặp: "Vì sao 409 khi IN_PROGRESS mà không chờ?" Vì request đầu có thể đang chạy; chờ thì giữ connection và goroutine; trả 409 để client retry sau. "Vì sao chiếm lại sau 30s?" Vì request đầu có thể đã chết giữa chừng (pod bị kill) mà không release, không chiếm lại thì key kẹt tới khi hết TTL 24h.

### 5.7 Vấn đề thứ tự

Thứ tự hay bị đảo vì retry, nhiều consumer, nhiều relay. Ba cách đối phó:

1. Giữ thứ tự ở hạ tầng: Kafka key theo aggregate; RabbitMQ một consumer mỗi queue, hoặc consistent hash exchange; relay dừng aggregate khi có dòng lỗi.
2. Làm consumer chịu được đảo thứ tự: mỗi sự kiện mang version tăng dần của aggregate (hoặc `updated_at`), consumer chỉ áp dụng khi version mới hơn: `UPDATE product_view SET ... WHERE id = $1 AND version < $2`. Sự kiện cũ đến muộn bị bỏ qua tự nhiên.
3. Sự kiện mang trạng thái đầy đủ (event-carried state transfer) thay vì chỉ "đã đổi giá": consumer ghi đè bằng trạng thái mới nhất, không cần cộng dồn theo thứ tự. Hoặc sự kiện chỉ là "có thay đổi ở X", consumer đọc lại trạng thái hiện tại từ nguồn (consumer `rebuild` product_view của Nest đi theo hướng dựng lại từ dữ liệu nguồn).

Sự kiện xoá đến trước sự kiện tạo: consumer ghi "tombstone" (đánh dấu đã xoá kèm version) để sự kiện tạo đến muộn không làm sống lại bản ghi.

### 5.8 Retry, backoff, DLQ và replay

- Exponential backoff + jitter: chờ base·2^n, có trần, cộng ngẫu nhiên. Không jitter thì mọi consumer retry cùng nhịp, tạo đợt tải đồng loạt.
- Phân loại lỗi:
  - Tạm thời (timeout, DB pool cạn, 503): retry.
  - Vĩnh viễn (JSON hỏng, vi phạm schema, 400/422 từ hệ ngoài): gửi DLQ ngay, retry là vô ích.
  - Không chắc: retry có giới hạn rồi DLQ.
- Giới hạn tổng: delivery-limit (RabbitMQ quorum), `max_retries` (outbox), số lần trong header (Kafka retry topic).
- DLQ phải đi kèm:
  - Metric và cảnh báo độ dài DLQ.
  - Lưu lý do lỗi (header `x-death` của RabbitMQ, header tự thêm ở Kafka, `last_error` ở outbox).
  - Công cụ replay: sau khi sửa bug, đưa message từ DLQ về queue/topic chính (shovel, script). Replay an toàn chỉ khi consumer idempotent.
- Với outbox của dự án: dòng FAILED là "DLQ trong DB"; replay bằng `UPDATE ... SET status='PENDING', retry_count=0, next_retry_at=NULL WHERE id = ANY(...)` sau khi sửa nguyên nhân. (đề xuất)

### 5.9 Saga: orchestration và choreography

Bài toán: một nghiệp vụ trải qua nhiều service/DB (đặt hàng: giữ tồn kho, tạo đơn, thanh toán), không có transaction phân tán (2PC thì chậm và giòn). Saga là chuỗi local transaction; mỗi bước commit cục bộ và phát sự kiện/lệnh cho bước sau; bước nào lỗi thì chạy compensating transaction (giao dịch bù) cho các bước đã xong.

| | Choreography | Orchestration |
|---|---|---|
| Điều phối | Không có trung tâm; service nghe sự kiện của nhau | Một orchestrator ra lệnh từng bước, giữ trạng thái saga |
| Ưu | Đơn giản khi ít bước, không có điểm trung tâm | Luồng nhìn thấy ở một chỗ, dễ theo dõi, dễ thêm bước |
| Nhược | Luồng rải rác, khó theo dõi, dễ vòng phụ thuộc | Orchestrator là thành phần phải bền và HA |
| Hợp khi | 2 tới 3 bước | Nhiều bước, nhiều nhánh bù |

Ví dụ đặt hàng flash sale (minh hoạ khái niệm; SP4 trading của dự án có saga nhưng CHƯA port sang Go, spec §8.1 và bảng SP4 có "saga compensation test"):

```
1. Giữ tồn kho (Redis Lua atomic)        bù: trả tồn kho
2. Tạo đơn PENDING (PG, + outbox)        bù: huỷ đơn
3. Thanh toán (VNPay/MoMo, webhook)      bù: hoàn tiền
4. Xác nhận đơn
Thanh toán thất bại hoặc hết 15 phút ⇒ huỷ đơn ⇒ trả tồn kho
```

Nguyên tắc compensation:
- Bù không phải "rollback": không xoá dấu vết, mà tạo thao tác ngược có ghi nhận (đơn CANCELLED, không DELETE).
- Bù phải idempotent và luôn thành công cuối cùng (retry tới khi được), vì không có "bù cho bù".
- Có những bước không bù được (đã gửi email): đặt chúng ở cuối saga.
- Mỗi bước xử lý qua MQ nên kế thừa mọi vấn đề trùng/thứ tự ở trên.

Liên hệ EDR (đề xuất): cập nhật agent theo đợt (rollout version mới cho một host group, theo dõi tỉ lệ lỗi, tự rollback khi vượt ngưỡng) chính là một saga dài có orchestrator.

### 5.10 Hai backend cùng sống: consumer chạy đôi

Bối cảnh strangler: Nest và Go cùng chạy trên cùng PostgreSQL, Redis, RabbitMQ. Spec §6.5 liệt kê tám nguy cơ; ba cái liên quan MQ:

| # | Nguy cơ | Xử lý theo spec |
|---|---|---|
| 2 | RabbitMQ consumer chạy đôi: cùng queue, message chia ngẫu nhiên giữa Nest và Go | Consumer thuộc đúng một backend tại một thời điểm; cắt theo đơn vị consumer, có cờ cấu hình |
| 3 | BullMQ 4 queue (`reservation-expiry` delay 15 phút, email `attempts: 5` backoff 5s dedup `jobId`, mock payment confirm, flash-sale processor + reconcile) | `platform/jobs` (asynq) cho Go; key format asynq khác BullMQ nên cần quy trình drain |
| 4 | Outbox publisher | An toàn chạy đôi nhờ `FOR UPDATE SKIP LOCKED`; vẫn cắt dứt điểm để log đọc được |

Vì sao consumer chạy đôi nguy hiểm dù message không bị xử lý hai lần (competing consumers chia việc): hai bản cài đặt có thể khác hành vi (một bên có bug đã sửa, một bên chưa), log và metric chia đôi nên khó điều tra, và trong lúc chuyển đổi có thể có message được Nest nhận nhưng xử lý theo logic mới mà schema chưa sẵn.

Quy trình cắt một queue (spec §6.6): Nest ngừng enqueue qua feature flag, chờ hết cửa sổ delay lớn nhất (`reservation-expiry` 15 phút; email khoảng 75s cho 5 attempt), xác nhận `bull:{queue}:{delayed,wait,active}` rỗng, rồi bật Go enqueue và consume.

Đây là chuyện đáng kể khi phỏng vấn: nó cho thấy em hiểu MQ ở mức vận hành, không chỉ API.

### Câu hỏi nhanh tự kiểm

1. Nêu ba nguồn sinh trùng và ba nguồn gây mất.
2. Vì sao "commit DB rồi publish" là sai dù có retry?
3. Outbox giải quyết dual-write thế nào, và đẩy vấn đề sang đâu?
4. Vì sao giữ row lock trong lúc publish là xấu? Sửa thế nào?
5. Vì sao PK của `processed_events` là `(event_id, consumer)`?
6. Idempotency-Key HTTP khác inbox ở điểm nào? Khi nào trả 409, khi nào 422?
7. Choreography khác orchestration ra sao?

<details>
<summary>Đáp án</summary>

1. Trùng: publisher retry sau khi mất confirm; consumer crash sau xử lý trước ack; relay chết sau publish trước đánh dấu. Mất: không confirm; message transient/auto-ack; Kafka acks=1 hoặc requeue vô hạn rồi bị delivery-limit đẩy đi không DLX.
2. Retry chỉ sống trong RAM; tiến trình chết sau commit là mất sự kiện.
3. Ghi sự kiện vào bảng outbox trong cùng transaction nghiệp vụ, relay publish sau; vấn đề chuyển thành "publish ít nhất một lần", nên consumer phải idempotent.
4. Transaction dài bằng tổng thời gian gọi mạng: giữ connection, cản vacuum, bloat, broker chậm kéo DB chậm theo. Sửa: claim ngắn (SKIP LOCKED + lease), commit, publish ngoài tx, đánh dấu theo lô bằng `WHERE id = ANY($1)`.
5. Một sự kiện được nhiều consumer khác nhau xử lý; mỗi consumer dedup riêng.
6. Idempotency-Key chống client gửi lại request HTTP; inbox chống broker giao lại. 409 khi request cùng key đang chạy (khoá dưới 30s); 422 khi cùng key nhưng body khác.
7. Choreography: không trung tâm, service nghe sự kiện của nhau. Orchestration: một orchestrator giữ trạng thái và ra lệnh từng bước, dễ theo dõi hơn.

</details>

Nguồn:
- https://microservices.io/patterns/data/transactional-outbox
- https://microservices.io/patterns/communication-style/idempotent-consumer.html (chưa kiểm lại nguyên văn)
- https://microservices.io/patterns/data/polling-publisher.html (chưa kiểm lại nguyên văn)
- https://microservices.io/patterns/data/transaction-log-tailing.html (chưa kiểm lại nguyên văn)
- https://microservices.io/patterns/data/saga.html (chưa kiểm lại nguyên văn)
- https://debezium.io/documentation/reference/stable/transformations/outbox-event-router.html (chưa kiểm lại nguyên văn)
- https://www.rabbitmq.com/docs/confirms
- https://www.rabbitmq.com/docs/4.2/quorum-queues

---

## 6. Elasticsearch và OpenSearch chi tiết

Phiên bản: Elasticsearch 9.0 phát hành 15/04/2025, chạy Lucene 10; OpenSearch 3.0 phát hành 06/05/2025, cũng Lucene 10. Bản 9.x/3.x mới nhất tại 12/2026 chưa được kiểm. Dự án dùng client `github.com/elastic/go-elasticsearch/v8` v8.19.7 (xem `go.mod`), chỉ ĐỌC qua alias `products`, không indexing ở Go.

### 6.1 Lucene và inverted index

Elasticsearch/OpenSearch là search engine phân tán xây trên thư viện Lucene. Mỗi index chia thành shard; mỗi shard là một index Lucene; mỗi index Lucene gồm nhiều segment bất biến.

Inverted index (chỉ mục đảo): thay vì "tài liệu ⇒ các từ", lưu "từ ⇒ danh sách tài liệu chứa nó" (postings list).

```
doc1: "powershell.exe spawned by winword.exe"
doc2: "cmd.exe spawned by explorer.exe"
doc3: "powershell.exe encoded command"

Sau analyze (tách từ, chữ thường), inverted index:
  powershell.exe → [doc1, doc3]
  spawned        → [doc1, doc2]
  winword.exe    → [doc1]
  cmd.exe        → [doc2]
  encoded        → [doc3]
  ...
Tìm "powershell encoded" ⇒ giao/hợp hai postings ⇒ doc3 điểm cao nhất.
```

So với `LIKE '%powershell%'` trong PostgreSQL: LIKE với ký tự đại diện ở đầu phải quét mọi dòng; inverted index tra từ trong từ điển rồi lấy danh sách. PostgreSQL có GIN + tsvector làm việc tương tự (dự án dùng cho FTS fallback, mục 6.13).

Ngoài inverted index, Lucene còn có doc values (lưu theo cột, cho sort và aggregation), và cấu trúc BKD tree cho số, ngày, IP, geo (tìm theo khoảng). (chưa kiểm lại nguyên văn)

### 6.2 Analyzer: char filter, tokenizer, token filter

Analyzer biến chuỗi thành các token đưa vào inverted index, và cũng chạy trên câu truy vấn (để hai bên khớp nhau).

```
"Nguyễn Văn-An <b>"  ─▶ char filter (html_strip) ─▶ "Nguyễn Văn-An "
                     ─▶ tokenizer (standard)     ─▶ [Nguyễn] [Văn] [An]
                     ─▶ token filter (lowercase) ─▶ [nguyễn] [văn] [an]
                     ─▶ token filter (asciifolding) ─▶ [nguyen] [van] [an]
```

- Char filter: xử lý chuỗi thô (bỏ HTML, thay ký tự).
- Tokenizer: tách token (standard, whitespace, keyword là giữ nguyên cả chuỗi, pattern, icu_tokenizer).
- Token filter: biến đổi token (lowercase, asciifolding, stop word, stemmer, synonym, edge_ngram cho autocomplete).

Thử analyzer bằng `_analyze`:

```json
POST _analyze
{
  "tokenizer": "standard",
  "filter": ["lowercase", "asciifolding"],
  "text": "Tìm kiếm SẢN PHẨM"
}
```

Kết quả mong đợi: `tim`, `kiem`, `san`, `pham`.

### 6.3 Tiếng Việt và bỏ dấu

Người dùng Việt gõ "nguyen van an" và mong khớp "Nguyễn Văn An". Có hai cách phổ biến:

- `asciifolding`: chuyển ký tự có dấu về ASCII gần nhất. Lưu ý chữ "đ/Đ" cũng được chuyển thành "d" theo bảng của asciifolding (chưa kiểm lại nguyên văn; nên thử bằng `_analyze`).
- Plugin ICU: `icu_tokenizer` (tách từ theo quy tắc Unicode), `icu_folding` (gấp dấu và chữ hoa theo Unicode, đầy đủ hơn asciifolding).

Bài toán: bỏ dấu thì "ban" khớp cả "bàn", "bán", "bạn", giảm độ chính xác. Mẫu thường dùng là multi-field: một bản giữ dấu để ưu tiên khớp đúng, một bản bỏ dấu để không bỏ sót, một bản keyword để sort/aggregate.

```json
PUT products_v2
{
  "settings": {
    "analysis": {
      "analyzer": {
        "vi_folded": {
          "tokenizer": "standard",
          "filter": ["lowercase", "asciifolding"]
        }
      }
    }
  },
  "mappings": {
    "properties": {
      "name": {
        "type": "text",
        "analyzer": "standard",
        "fields": {
          "folded": { "type": "text", "analyzer": "vi_folded" },
          "raw":    { "type": "keyword", "ignore_above": 256 }
        }
      }
    }
  }
}
```

Truy vấn `multi_match` trên `["name^2", "name.folded"]`: khớp đúng dấu được boost cao hơn, khớp bỏ dấu vẫn có mặt. (Mapping trên là ví dụ đề xuất, không phải mapping của index `products` trong dự án; mapping thật do phía Nest tạo, repo Go không chứa.)

Tiếng Việt có từ ghép nhiều âm tiết ("máy tính", "điện thoại"); standard tokenizer tách theo âm tiết. Tách từ tiếng Việt chuẩn cần plugin chuyên biệt (chưa kiểm nguồn trong research notes; nói "em biết có bài toán tách từ, chưa dùng plugin cụ thể").

Liên hệ dự án: phía PostgreSQL, cột `search_vector` của `catalog.product_view` là `to_tsvector('simple', immutable_unaccent(name) || ' ' || immutable_unaccent(shop_name))`, tức đã bỏ dấu khi index. Nhưng truy vấn FTS fallback KHÔNG unaccent (NB-008), nên khi ES sập, tìm "sản phẩm" ra 0 kết quả trong khi ES ra 53. Đây chính là bài học "analyzer phải giống nhau ở index và query" xảy ra ngoài đời.

### 6.4 Mapping

Mapping là schema của index: field nào kiểu gì, analyze thế nào.

| Kiểu | Dùng cho | Có analyze | Sort/aggregate |
|---|---|---|---|
| `text` | Tìm full-text (tên, mô tả, command line) | Có | Không (trừ khi bật fielddata, tốn heap, tránh) |
| `keyword` | Khớp chính xác, lọc, sort, aggregate (hash, tên process, user, trạng thái) | Không (có normalizer tuỳ chọn) | Có, nhờ doc_values |
| `ip` | Địa chỉ IP, truy vấn theo dải CIDR | | Có |
| `date` | Thời điểm | | Có |
| số (`long`, `integer`, `double`, `scaled_float`) | Số | | Có |
| `flattened` | Object nhiều khoá tuỳ ý, coi cả object như một field | | Hạn chế |

Bẫy: aggregation trên field `text` báo lỗi fielddata. Cần `keyword` (hoặc subfield `.keyword`).

Dynamic mapping: ES tự đoán kiểu khi gặp field mới. Tiện lúc thử, nguy hiểm ở production:
- Đoán sai kiểu (chuỗi "123" thành long, sau đó gặp "abc" thì lỗi ghi).
- Mapping explosion: dữ liệu có khoá tuỳ ý (registry key, biến môi trường, header HTTP làm tên field) sinh hàng nghìn field, cluster state phình, heap tăng. Giới hạn `index.mapping.total_fields.limit` mặc định 1000.
- Cách chống: `"dynamic": "strict"` (field lạ thì từ chối ghi), `false` (giữ trong `_source` nhưng không index), `runtime` (tính lúc query); dùng `flattened` cho object khoá tuỳ ý; chuẩn hoá schema trước khi ghi.

Đổi kiểu của field đã có: KHÔNG đổi tại chỗ được (index Lucene đã xây theo kiểu cũ). Phải tạo index mới với mapping mới và reindex (mục 6.11).

ECS (Elastic Common Schema): bộ tên field chuẩn cho sự kiện, đặc biệt sự kiện bảo mật: `@timestamp`, `host.*`, `agent.*`, `process.*` (pid, executable, command_line, parent), `file.*`, `network.*`, `source.*`/`destination.*`, `event.category`/`event.type`/`event.action`, `user.*`. ECS nay đã nhập vào OpenTelemetry semantic conventions. Lợi ích cho EDR: rule, dashboard, câu truy vấn hunting dùng chung; forward sang SIEM ít phải map lại. (chưa kiểm lại nguyên văn)

Ví dụ mapping rút gọn cho process event (đề xuất):

```json
{
  "dynamic": "strict",
  "properties": {
    "@timestamp":   { "type": "date" },
    "event":   { "properties": {
      "id":       { "type": "keyword" },
      "category": { "type": "keyword" },
      "action":   { "type": "keyword" } } },
    "tenant":  { "properties": { "id": { "type": "keyword" } } },
    "host":    { "properties": {
      "id":   { "type": "keyword" },
      "name": { "type": "keyword" },
      "ip":   { "type": "ip" } } },
    "process": { "properties": {
      "pid":          { "type": "long" },
      "executable":   { "type": "keyword" },
      "hash":         { "properties": { "sha256": { "type": "keyword" } } },
      "command_line": { "type": "text",
                        "fields": { "keyword": { "type": "keyword", "ignore_above": 1024 } } },
      "parent": { "properties": { "executable": { "type": "keyword" } } } } },
    "labels":  { "type": "flattened" }
  }
}
```

### 6.5 Shard và replica

- Primary shard: số lượng cố định khi tạo index; đổi phải reindex, split hoặc shrink.
- Replica: bản sao của primary, tăng khả năng đọc song song và chịu lỗi. Replica không nằm cùng node với primary của nó.
- Hướng dẫn kích thước thường được nêu: 10 tới 50 GB mỗi shard; tránh quá nhiều shard nhỏ vì mỗi shard tốn heap và làm cluster state phình. (chưa kiểm lại nguyên văn)
- Bẫy cho EDR multi-tenant: index theo ngày nhân theo tenant (365 ngày × 200 tenant × nhiều shard) sinh hàng trăm nghìn shard nhỏ. Thay vào đó: rollover theo kích thước (mục 6.8), gộp tenant nhỏ vào index chung có field `tenant.id`, tách riêng chỉ tenant lớn.

Cách một truy vấn chạy: node nhận request (coordinating node) gửi tới một bản (primary hoặc replica) của mỗi shard, mỗi shard trả top N cục bộ, coordinating node gộp và lấy top N toàn cục, rồi lấy tài liệu thật (query then fetch). Hệ quả: phân trang sâu đắt vì mỗi shard phải trả `from + size` kết quả (mục 6.10).

### 6.6 Segment, refresh, near-real-time, translog, merge

```
ghi doc ─▶ indexing buffer (RAM) + translog (đĩa, append)
             │
             │ refresh (mặc định 1s với index được search gần đây)
             ▼
          segment mới (tìm kiếm được, nằm ở filesystem cache)
             │
             │ flush: Lucene commit (fsync segment), cắt translog
             ▼
          segment bền trên đĩa
             │
             │ merge nền: gộp segment nhỏ thành lớn, dọn doc đã xoá
             ▼
```

- Near-real-time (NRT): document chỉ tìm thấy được sau refresh. Bẫy phỏng vấn: "vì sao vừa ghi xong search không thấy?" ⇒ chưa refresh.
- Segment bất biến: update thực chất là đánh dấu xoá bản cũ và ghi bản mới; dữ liệu cũ chỉ thật sự biến mất khi merge.
- Translog: nhật ký ghi để không mất dữ liệu đã nhận nhưng chưa flush khi node chết.
- Tăng thông lượng ghi: tăng `refresh_interval` (ví dụ 30s), hoặc `-1` khi nạp hàng loạt rồi bật lại; dùng bulk.
- Bẫy: gửi `refresh=true` hoặc `wait_for` với mỗi request ghi để "đọc ngay được" sẽ tạo vô số segment nhỏ, merge liên tục, sập thông lượng.

(chưa kiểm lại nguyên văn)

### 6.7 Bulk indexing

Bulk API nhận NDJSON (mỗi dòng một JSON): dòng action rồi dòng tài liệu.

```
{ "create": { "_index": "logs-edr.process-default", "_id": "0193..." } }
{ "@timestamp": "2026-12-19T03:00:00Z", "event": {"id": "0193..."}, "process": {"pid": 4120} }
```

Điểm hay sai:
- HTTP 200 vẫn có thể có item lỗi: response có `errors: true`, phải duyệt từng item.
- 429 (quá tải, hàng đợi ghi đầy) phải retry có backoff; đây là backpressure của ES.
- Kích thước lô vài MB là điểm khởi đầu, rồi đo.

Phác thảo với `esutil.BulkIndexer` của go-elasticsearch v8.19.7 (đã `go vet`; mặc định của thư viện: `NumWorkers` bằng `runtime.NumCPU()`, `FlushBytes` 5MB, `FlushInterval` 30s, đọc trong mã nguồn):

```go
package esb

import (
	"bytes"
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	elastic "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esutil"
)

type Event struct {
	ID   string // event_id do agent sinh (UUIDv7)
	JSON []byte // tài liệu đã chuẩn hoá theo ECS
}

// IndexBatch đẩy một lô vào data stream bằng Bulk API. Dùng event_id làm
// _id và action "create": ghi trùng (do replay/at-least-once) bị từ chối
// với 409 thay vì tạo bản thứ hai, nên coi 409 là thành công.
func IndexBatch(ctx context.Context, es *elastic.Client, stream string, evs []Event, log *slog.Logger) (int64, error) {
	var failed atomic.Int64 // OnFailure chạy trên goroutine worker của BulkIndexer
	bi, err := esutil.NewBulkIndexer(esutil.BulkIndexerConfig{
		Client:        es,
		Index:         stream,
		NumWorkers:    2,
		FlushBytes:    5 << 20, // khoảng 5 MB một request
		FlushInterval: time.Second,
	})
	if err != nil {
		return 0, err
	}
	for _, ev := range evs {
		err := bi.Add(ctx, esutil.BulkIndexerItem{
			Action:     "create", // data stream chỉ nhận create
			DocumentID: ev.ID,
			Body:       bytes.NewReader(ev.JSON),
			OnFailure: func(ctx context.Context, it esutil.BulkIndexerItem, res esutil.BulkIndexerResponseItem, err error) {
				if res.Status == 409 {
					return // đã có: replay an toàn
				}
				failed.Add(1)
				log.Error("bulk item lỗi", "id", it.DocumentID, "status", res.Status, "type", res.Error.Type, "err", err)
			},
		})
		if err != nil {
			return 0, err
		}
	}
	if err := bi.Close(ctx); err != nil { // chờ flush hết
		return 0, err
	}
	return failed.Load(), nil // >0 ⇒ KHÔNG commit offset, xử lý lại hoặc đẩy DLQ
}
```

Hạn chế cần nói thật: `_id` chỉ chống trùng TRONG một backing index. Sau rollover, cùng `_id` ghi vào backing index mới sẽ thành bản thứ hai. Replay dữ liệu cũ hơn một lần rollover có thể trùng; giải quyết bằng dedup lúc truy vấn (collapse theo `event.id`) hoặc chấp nhận, tuỳ yêu cầu. (chưa kiểm lại nguyên văn)

`atomic.Int64` vì callback chạy trên nhiều goroutine worker; dùng `int` thường sẽ data race.

### 6.8 Data stream, ILM, rollover, hot-warm-cold, logsdb

Dữ liệu log/telemetry là time series append-only: ghi liên tục, hiếm khi sửa, truy vấn chủ yếu dữ liệu gần, xoá theo tuổi.

- Data stream: một tên logic (ví dụ `logs-edr.process-acme`) đứng trước chuỗi backing index ẩn (`.ds-logs-edr.process-acme-2026.12.19-000001`...). Ghi vào stream luôn đi vào backing index mới nhất. Chỉ nhận `create`, bắt buộc có `@timestamp`.
- Rollover: tạo backing index mới khi index hiện tại đạt điều kiện, ví dụ `max_primary_shard_size: 50gb` hoặc `max_age: 1d`. Nhờ vậy mỗi shard có kích thước đều, không phụ thuộc lưu lượng từng ngày.
- ILM (Index Lifecycle Management): chính sách chuyển index qua các pha theo tuổi:
  - hot: đang ghi, phần cứng nhanh (SSD), nhiều replica.
  - warm: không ghi nữa, vẫn truy vấn; có thể force merge, giảm replica.
  - cold: hiếm truy vấn, phần cứng rẻ.
  - frozen: dữ liệu ở object storage, truy vấn chậm.
  - delete: xoá cả index (rẻ hơn nhiều so với xoá từng document).
- OpenSearch có chức năng tương đương là ISM (Index State Management).
- logsdb: index mode tối ưu cho log, bật mặc định cho log ở deployment Elastic 9.0 mới (giảm dung lượng lưu trữ; chi tiết cơ chế chưa kiểm).

Ví dụ chính sách ILM (đề xuất, rút gọn):

```json
PUT _ilm/policy/edr-telemetry
{
  "policy": {
    "phases": {
      "hot":    { "actions": { "rollover": { "max_primary_shard_size": "50gb", "max_age": "1d" } } },
      "warm":   { "min_age": "3d",  "actions": { "forcemerge": { "max_num_segments": 1 } } },
      "cold":   { "min_age": "14d", "actions": {} },
      "delete": { "min_age": "30d", "actions": { "delete": {} } }
    }
  }
}
```

(Data stream, ILM: chưa kiểm lại nguyên văn.)

### 6.9 Query DSL, BM25, aggregation

`bool` query gồm bốn mệnh đề:

| Mệnh đề | Ý nghĩa | Tính điểm |
|---|---|---|
| `must` | Phải khớp | Có |
| `should` | Nên khớp, khớp thì cộng điểm | Có |
| `filter` | Phải khớp | Không, và cache được |
| `must_not` | Không được khớp | Không |

Query context (tính điểm relevance, mặc định BM25 từ ES 5.0) và filter context (chỉ có/không, cache được, nhanh hơn). Threat hunting phần lớn là filter: "host = X, event.action = process_start, trong 24h, hash thuộc danh sách" không cần điểm. Chỉ phần tìm tự do trên `command_line` mới cần query context.

BM25 (Okapi BM25) cho điểm cao khi: từ truy vấn xuất hiện nhiều trong tài liệu (term frequency, có bão hoà, không tăng mãi), từ đó hiếm trong toàn bộ tập (inverse document frequency), và tài liệu ngắn (chuẩn hoá độ dài). Khác TF-IDF cổ điển chủ yếu ở hai điểm bão hoà và chuẩn hoá độ dài. (chưa kiểm lại nguyên văn)

Aggregation thường dùng:
- `terms`: top giá trị (top 10 process trên một host).
- `date_histogram`: số sự kiện theo giờ.
- `cardinality`: đếm phân biệt xấp xỉ bằng HyperLogLog++ (số host khác nhau chạy một hash). Xấp xỉ, không chính xác tuyệt đối.
- `composite`: phân trang qua toàn bộ bucket khi số bucket lớn.
- `range`: chia khoảng giá trị.

Ví dụ truy vấn hunting (đề xuất):

```json
GET logs-edr.process-*/_search
{
  "size": 0,
  "query": {
    "bool": {
      "filter": [
        { "term":  { "tenant.id": "acme" } },
        { "term":  { "process.parent.executable": "winword.exe" } },
        { "terms": { "process.executable": ["powershell.exe", "cmd.exe"] } },
        { "range": { "@timestamp": { "gte": "now-7d" } } }
      ]
    }
  },
  "aggs": {
    "theo_host": { "terms": { "field": "host.name", "size": 20 } },
    "so_host":   { "cardinality": { "field": "host.id" } }
  }
}
```

Query thật trong dự án (`../../internal/search/es_search.go`, `dungBodyTimKiem`, giữ đúng byte body mà Nest gửi):
- `function_score` bọc một `bool`: `must` là `multi_match` trên `["name^3", "description"]` với `fuzziness: "AUTO"`, `operator: "and"`, `minimum_should_match: "75%"`; `filter` gồm các điều kiện cứng và theo tham số (`categoryPath`, `shopId`, `isFlashSale`, `range` trên `minPrice`, `avgRating`).
- Hàm điểm: `field_value_factor` trên `soldCount` (log1p, factor 0.1), trên `avgRating` (factor 0.5, missing 3.5), và weight 1.3 cho `isFlashSale`; `score_mode: sum`, `boost_mode: multiply`. Tức là điểm relevance BM25 nhân với độ "hot" của sản phẩm.
- `track_total_hits: 1000`: đếm tổng chính xác tới 1000 rồi dừng, đỡ tốn hơn đếm hết.
- `aggs`: `terms` trên `categoryPath` (size 20), `range` giá (dưới 1 triệu, 1 tới 5 triệu, 5 tới 20 triệu, trên 20 triệu), `range` rating.
- `highlight` trên `name` với `pre_tags ["<mark>"]`, `post_tags ["</mark>"]`.
- `suggest` kiểu `term` (did you mean) trên `name`, `suggest_mode: popular`, `max_edits: 2`.
- `search_after` gắn khi có cursor.

### 6.10 Phân trang

- `from` + `size`: mặc định không vượt quá 10.000 kết quả (`index.max_result_window`). Lý do: mỗi shard phải trả `from + size` ứng viên cho coordinating node, trang càng sâu càng đắt.
- `search_after`: phân trang theo giá trị sort của kết quả cuối trang trước (giống keyset pagination trong SQL). Sort phải có tiebreaker duy nhất.
- PIT (point in time): chụp một trạng thái nhất quán của index để phân trang không bị lệch khi có dữ liệu mới ghi vào; gia hạn bằng `keep_alive` mỗi request; PIT tự thêm tiebreaker `_shard_doc`.
- Scroll: Elastic "no longer recommend" dùng scroll cho deep pagination; dùng `search_after` + PIT thay thế.

Trong dự án: search dùng `search_after` với cursor do client gửi. NB-010 ghi rằng cursor là "mảng JSON tuỳ ý" không được kiểm, cùng với `limit`, `minPrice`, `maxPrice` không có giới hạn trên: client có thể gửi `limit=10001` làm ES trả lỗi 400 (vượt max_result_window), và mỗi lỗi bị tính là failure của breaker (mục 6.13).

### 6.11 Alias và reindex không downtime

App không đọc/ghi thẳng vào tên index vật lý mà qua alias:

```
alias "products" ──▶ products_v1         (đang dùng)

1. Tạo products_v2 với mapping mới (thêm subfield folded chẳng hạn)
2. POST _reindex { "source": {"index": "products_v1"}, "dest": {"index": "products_v2"} }
3. Ghi bù phần thay đổi trong lúc reindex (ghi kép vào cả hai, hoặc chạy lại từ nguồn)
4. Đổi alias NGUYÊN TỬ:
   POST _aliases
   { "actions": [
       { "remove": { "index": "products_v1", "alias": "products" } },
       { "add":    { "index": "products_v2", "alias": "products" } } ] }
5. Theo dõi, rồi xoá products_v1
```

Rollback: đổi alias ngược lại. Dự án đọc qua alias `products` (`aliasSanPham = "products"` trong `../../internal/search/es_suggest.go`, chú thích ghi là `SEARCH_INDEX_ALIAS` của Nest), nên phía Go không cần biết index vật lý; việc reindex do phía ghi (Nest) lo. Ý tưởng này cùng họ với strangler của dự án: một lớp gián tiếp (routes.yaml) cho phép đổi đích và rollback bằng một thay đổi nhỏ.

### 6.12 OpenSearch: fork và giấy phép

- 2021: Elastic đổi giấy phép Elasticsearch từ Apache 2.0 sang SSPL/ELv2. AWS fork bản 7.10.2 (bản Apache 2.0 cuối) thành OpenSearch.
- 29/08/2024: Elastic thêm AGPL (giấy phép được OSI công nhận) "as another license option next to ELv2 and SSPL", không bỏ lựa chọn nào; Elastic thừa nhận đã biết việc đổi giấy phép trước đó sẽ dẫn tới fork.
- OpenSearch 3.0 (06/05/2025): bản major đầu tiên dưới OpenSearch Software Foundation thuộc Linux Foundation, giấy phép Apache 2.0, Lucene 10; có gRPC transport với protobuf (experimental) và pull-based ingestion đọc thẳng từ Kafka/Kinesis (experimental).
- Hai bên đã phân kỳ API: client không còn tương thích hoàn toàn (ví dụ client `go-elasticsearch` của dự án dành cho ES; OpenSearch có client riêng). Tên tính năng khác nhau: ILM (ES) và ISM (OpenSearch); ES|QL là của Elastic.

Câu trả lời "chọn ES hay OpenSearch": phụ thuộc giấy phép phân phối sản phẩm (sản phẩm EDR đóng gói giao cho khách on-premise thì giấy phép quan trọng), tính năng cần (ES|QL, logsdb ở ES; pull-based ingestion ở OpenSearch), và đội vận hành quen cái nào. Không có câu trả lời tuyệt đối.

### 6.13 Trong dự án: search với cache, circuit breaker và fallback

```mermaid
flowchart TD
  Q[GET /api/v1/search] --> C{Redis cache<br/>search:v2:result:hash, TTL 60s}
  C -- trúng --> OUT[Trả nguyên byte đã cache]
  C -- trượt --> L[Khoá chống stampede<br/>SET lock:key token EX 5 NX]
  L --> B{Circuit breaker es-search}
  B -- CLOSED / lượt thử HALF_OPEN --> ES[ES qua alias products<br/>timeout 1500ms]
  ES -- OK --> SAVE[Ghi cache, trả kết quả]
  ES -- lỗi / hết giờ --> FB
  B -- OPEN: từ chối ngay --> FB[PostgreSQL FTS fallback<br/>search_vector @@ to_tsquery]
  FB --> DEG[Trả degraded: true, backend postgres-fts<br/>KHÔNG cache]
```

Chi tiết đã kiểm trong code:
- `../../internal/search/service.go` (`tinhTimKiem`): `breaker.Do` bọc toàn bộ lời gọi ES (dựng body, gọi, map kết quả). Lỗi bất kỳ (ES lỗi HTTP, hết giờ, breaker mở, lỗi map, panic) ⇒ log warn `search.fallback_triggered` với `reason` là `open`, `timeout` hoặc `error` (Go thêm reason để truy vết), rồi chạy FTS. Kết quả FTS gắn `degraded: true`, backend `postgres-fts`, và không được cache (để khi ES sống lại, người dùng nhận kết quả tốt ngay).
- `../../internal/platform/breaker/breaker.go`: port máy trạng thái của opossum 8.5.0 (thư viện Nest dùng). Cấu hình `CauHinhESSearch()`: timeout 1500ms, ngưỡng lỗi 50% (so nghiêm, phải lớn hơn), ngưỡng lượt 5, cửa sổ lăn 10s chia 10 bucket, thời gian mở 30s. Ba trạng thái CLOSED, OPEN, HALF_OPEN; HALF_OPEN cho đúng một lượt thử. Tự viết thay vì dùng sony/gobreaker vì thư viện đó reset số đếm khi đổi trạng thái, không tái tạo được hành vi opossum (số đếm không reset khi mở hay đóng). Hết giờ thì ctx của lời gọi ES bị huỷ ngay (ID-017), để client ES không gửi thêm lượt thử.
- `../../internal/search/cache.go`: `layHoacTinh` với khoá `SET lock:<key> <token> EX 5 NX` chống cache stampede (nhiều request cùng trượt cache cùng gọi ES), nhả khoá bằng Lua so token.
- FTS fallback (`../../internal/search/store_dynamic.go`): `search_vector @@ to_tsquery('simple', $1)` sắp theo `ts_rank DESC, id ASC` trên `catalog.product_view`, có GIN index `idx_pv_search_vector`.
- `../../internal/platform/es/es.go`: một client ES dùng chung cho `/health/ready` và search, cấu hình khớp client Nest (timeout mỗi lượt, số lần retry, không đi qua proxy môi trường); chú thích ghi rõ "KHÔNG indexing: Go chỉ đọc alias products".
- Ghi `search_log` bất đồng bộ (goroutine với `context.WithoutCancel` + timeout) trong `../../internal/search/search_log.go`; bảng `search.search_log` partition theo tháng (chi tiết ở [PostgreSQL](05-postgresql.md)).

Lỗi đã biết, port nguyên rồi sửa sau cutover (`../nest-bugs.md`):
- NB-010 (DoS qua breaker): `limit`, `minPrice`, `maxPrice` không có giới hạn trên, cursor là mảng JSON tuỳ ý. Client ẩn danh gửi input làm ES trả 4xx/5xx; mỗi lần là một failure; đủ lượt trong cửa sổ 10s là breaker mở 30s cho MỌI người dùng, ai cũng bị đẩy sang FTS (chậm hơn, và sai với tiếng có dấu do NB-008). Hướng sửa ghi trong NB: `@Max` cho limit/giá, kiểm cursor, bộ lọc lỗi bỏ qua 4xx do input (lỗi do client không nên tính vào sức khoẻ của ES); trong lúc chờ, chặn ở ingress. Bài học tổng quát: circuit breaker chỉ nên đếm lỗi của phụ thuộc, không đếm lỗi do input xấu, nếu không nó thành công cụ DoS.
- NB-012 (XSS): `nameHighlight` là HTML không escape: `<mark>` bọc tên thô, tên chứa `<...>` đi nguyên văn (test: tên `Seed <b>` ra `<mark>Seed</mark> <b>`). Nếu frontend render như HTML thì là XSS. Hướng sửa: escape tên trước khi bọc `<mark>`, hoặc trả vị trí khớp thay vì HTML. Chi tiết OWASP ở [API, auth, OWASP](07-api-auth-owasp.md).
- NB-008: tsquery không unaccent (mục 6.3). NB-009: ES và FTS lệch ngữ nghĩa (danh mục con, giá NULL, trường tìm khác nhau), nên kết quả đổi hẳn khi breaker chuyển nhánh.

Liên hệ EDR khi được hỏi "ES chết thì sao": ở read path người dùng (search sản phẩm) dự án chọn degrade sang PostgreSQL để vẫn trả lời. Ở ingest path EDR thì khác: không fallback ghi sang DB, mà để Kafka giữ dữ liệu (lag tăng), consumer retry với backoff, hiển thị trạng thái "degraded" cho phần tìm kiếm. Mục tiêu read path là trả lời ngay; mục tiêu ingest path là không mất dữ liệu.

### 6.14 ES không phải nguồn sự thật

Câu hỏi Junior hay gặp: "sao không lưu thẳng mọi thứ vào ES?". Trả lời: ES là chỉ mục để tìm, không phải database giao dịch. Không có transaction nhiều tài liệu, NRT nên đọc ngay sau ghi có thể không thấy, đổi mapping phải reindex, và có thể dựng lại từ nguồn. Nguồn sự thật là PostgreSQL (sản phẩm, đơn hàng; với EDR là agent, policy, incident) hoặc log bền (Kafka/object storage cho telemetry). Dự án đúng tinh thần đó: ES chỉ được đọc, khi lỗi thì quay về PostgreSQL.

### Câu hỏi nhanh tự kiểm

1. `text` khác `keyword` thế nào? Aggregation trên `text` thì sao?
2. Vì sao vừa index xong search không thấy?
3. Vì sao không đổi kiểu field tại chỗ được? Làm thế nào thay?
4. Filter context khác query context ở đâu, và hunting dùng cái nào nhiều?
5. Phân trang qua 10.000 kết quả làm thế nào?
6. Vì sao NB-010 là DoS, và nguyên tắc nào của circuit breaker bị vi phạm?
7. Data stream + ILM giải quyết vấn đề gì?

<details>
<summary>Đáp án</summary>

1. `text` được analyze cho tìm full-text; `keyword` giữ nguyên cho khớp chính xác, sort, aggregate (doc_values). Aggregation trên `text` lỗi fielddata (hoặc tốn heap nếu bật fielddata).
2. Near-real-time: phải đợi refresh (mặc định khoảng 1s) mới có segment mới tìm được.
3. Index Lucene đã xây theo kiểu cũ, segment bất biến. Tạo index mới, `_reindex`, đổi alias nguyên tử.
4. Filter không tính điểm, cache được, nhanh; query tính BM25. Hunting chủ yếu là filter + aggregation.
5. `search_after` với sort có tiebreaker, kèm PIT để nhất quán; không dùng scroll cho deep pagination.
6. Input xấu của một client ẩn danh làm ES trả lỗi, lỗi được tính vào breaker, breaker mở cho mọi người. Breaker phải chỉ đếm lỗi của phụ thuộc, không đếm lỗi 4xx do input; đồng thời validate input ở biên.
7. Dữ liệu time series: rollover theo kích thước giữ shard đều, chuyển pha hot/warm/cold theo tuổi, xoá cả index rẻ thay vì xoá từng document.

</details>

Nguồn:
- https://www.elastic.co/blog/whats-new-elastic-platform-9-0-0
- https://www.elastic.co/blog/elasticsearch-is-open-source-again
- https://opensearch.org/blog/unveiling-opensearch-3-0/
- https://www.devclass.com/ai-ml/2025/05/07/opensearch-30-hits-first-major-release-under-linux-foundation-as-it-battles-elasticsearch-for-mindshare/1622904
- https://www.elastic.co/docs/reference/elasticsearch/rest-apis/paginate-search-results
- https://www.elastic.co/docs/manage-data/data-store/text-analysis (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/reference/elasticsearch/mapping-reference/field-data-types (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/reference/elasticsearch/plugins/analysis-icu (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/reference/elasticsearch/index-settings/mapping-limit (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/reference/ecs (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/manage-data/data-store/near-real-time-search (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/deploy-manage/production-guidance/optimize-performance/indexing-speed (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/deploy-manage/production-guidance/optimize-performance/size-shards (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/manage-data/data-store/data-streams (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/manage-data/lifecycle/index-lifecycle-management (chưa kiểm lại nguyên văn)
- https://docs.opensearch.org/latest/im-plugin/ism/index/ (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/explore-analyze/query-filter/languages/querydsl (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/manage-data/data-store/aliases (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/api/doc/elasticsearch/operation/operation-bulk (chưa kiểm lại nguyên văn)

---

## 7. ClickHouse

Dự án KHÔNG dùng ClickHouse. Phiên bản ClickHouse mới nhất tại 12/2026 và trạng thái tính năng full-text index của nó chưa được kiểm; đừng khẳng định ClickHouse "đã có full-text index GA" khi phỏng vấn.

### 7.1 Lưu trữ theo cột

PostgreSQL lưu theo dòng: các cột của một dòng nằm cạnh nhau. Hợp với OLTP (đọc/ghi vài dòng đầy đủ). ClickHouse là OLAP lưu theo cột: giá trị của MỘT cột của nhiều dòng nằm cạnh nhau trong file riêng.

```
Theo dòng (PostgreSQL):  [ts1,host1,proc1,cmd1] [ts2,host2,proc2,cmd2] ...
Theo cột (ClickHouse):   ts:   [ts1, ts2, ts3, ...]
                         host: [host1, host1, host1, host2, ...]   ← lặp nhiều, nén rất tốt
                         proc: [proc1, proc2, ...]
```

Vì sao nhanh cho phân tích:
- `SELECT process_name, count() ... GROUP BY process_name` chỉ đọc cột `process_name` (và cột lọc), không đọc `command_line` nặng.
- Giá trị cùng cột giống nhau nhiều nên nén tốt (ít byte đọc từ đĩa).
- Xử lý vector hoá: thao tác trên khối giá trị cùng kiểu.

Đánh đổi: ghi từng dòng nhỏ rất tệ, cập nhật/xoá từng dòng đắt, tìm một dòng theo khoá bất kỳ không nhanh bằng B-tree.

### 7.2 MergeTree và họ của nó

MergeTree là engine chính. Mỗi lần INSERT tạo một "part" bất biến (đã sắp theo `ORDER BY`), các part được merge nền thành part lớn hơn (giống segment của Lucene và LSM tree).

| Engine | Hành vi khi merge | Dùng cho |
|---|---|---|
| `MergeTree` | Chỉ gộp | Bảng sự kiện thô |
| `ReplacingMergeTree` | Giữ một dòng cho mỗi giá trị sorting key (bản mới nhất theo version nếu có) | Dedup, trạng thái mới nhất |
| `SummingMergeTree` | Cộng các cột số của dòng cùng key | Bộ đếm |
| `AggregatingMergeTree` | Gộp trạng thái hàm tổng hợp | Bảng tổng hợp sau materialized view |
| `CollapsingMergeTree` | Triệt tiêu cặp dòng +1/-1 | Cập nhật kiểu ghi đảo |
| `Replicated*` | Như trên, có nhân bản | Production nhiều node |

Bẫy hay hỏi: ReplacingMergeTree KHÔNG đảm bảo không trùng ngay lập tức. Dedup chỉ xảy ra khi merge, mà merge chạy lúc nào không biết. Truy vấn cần chính xác phải dùng `FINAL` (đắt hơn) hoặc `argMax`/`GROUP BY` khi đọc.

(MergeTree family: chưa kiểm lại nguyên văn.)

### 7.3 ORDER BY, primary key và sparse index

- `ORDER BY` quyết định thứ tự dữ liệu trong mỗi part. Primary key mặc định bằng `ORDER BY` (hoặc là tiền tố của nó).
- Primary index là sparse (thưa): mỗi granule (mặc định 8.192 dòng) có MỘT entry, lưu giá trị khoá của dòng đầu granule. Mỗi part có primary index riêng.
- Truy vấn lọc theo tiền tố của khoá: ClickHouse tìm nhị phân trên index thưa để biết granule nào có thể chứa dữ liệu, chỉ đọc các granule đó.
- Index nhỏ đến mức nằm gọn trong RAM, kể cả bảng hàng tỉ dòng. Khác B-tree của PostgreSQL (một entry mỗi dòng).
- Primary key KHÔNG đảm bảo duy nhất. Hai dòng cùng khoá là bình thường.

Chọn thứ tự cột trong `ORDER BY`:
- Cột hay dùng để lọc nhất đứng trước (với EDR: `tenant_id` gần như luôn có trong điều kiện).
- Cột cardinality thấp trước cardinality cao giúp bỏ granule hiệu quả và nén tốt hơn.
- Thời gian thường đứng cuối hoặc gần cuối để trong cùng tenant/loại sự kiện dữ liệu theo thời gian.

Có thêm data skipping index (minmax, set, bloom_filter) cho cột không nằm trong khoá, ví dụ bloom filter trên `sha256` để tìm theo hash. (chưa kiểm lại nguyên văn)

### 7.4 Partition, nén, TTL

- `PARTITION BY toYYYYMM(ts)` hoặc theo ngày: partition là đơn vị quản lý (xoá, di chuyển, tách đĩa), KHÔNG phải công cụ tăng tốc truy vấn chính. Quá nhiều partition nhỏ làm hại hiệu năng; theo ngày chỉ hợp khi retention ngắn và cần xoá theo ngày.
- Nén: mặc định LZ4; có ZSTD (nén mạnh hơn, tốn CPU hơn); codec chuyên dụng như `Delta`, `DoubleDelta` cho timestamp, `Gorilla` cho số thực; `LowCardinality(String)` mã hoá từ điển cho chuỗi ít giá trị khác nhau (tên process, loại sự kiện). Không có số liệu chính chủ về tỉ lệ nén trong research notes, nên không nêu con số.
- TTL: `TTL ts + INTERVAL 90 DAY DELETE` xoá dữ liệu cũ khi merge; có thể `TO VOLUME 'cold'` để chuyển sang đĩa rẻ.

### 7.5 Materialized view và async insert

Materialized view trong ClickHouse là trigger khi INSERT: mỗi khối dữ liệu mới chèn vào bảng nguồn được biến đổi và ghi sang bảng đích (thường là AggregatingMergeTree/SummingMergeTree). Nó không tự chạy lại trên dữ liệu đã có từ trước (muốn có phải backfill). (chưa kiểm lại nguyên văn)

Mỗi INSERT đồng bộ tạo một part. Nhiều INSERT nhỏ (mỗi event một lần) sinh vô số part, merge không kịp, gặp lỗi "too many parts". Hai cách:
1. Gom lô ở phía consumer (vài nghìn tới vài trăm nghìn dòng mỗi lần, hoặc theo thời gian).
2. Async insert (`async_insert=1`, `wait_for_async_insert`): server tự gom insert nhỏ.

Nạp từ Kafka: Kafka table engine của ClickHouse hoặc ClickPipes, hoặc consumer Go tự viết (gom lô rồi insert) như mẫu ở mục 3.11.

### 7.6 DDL mẫu cho bảng sự kiện EDR (đề xuất, chưa chạy thử)

```sql
CREATE TABLE edr.process_events
(
    tenant_id     LowCardinality(String),
    ts            DateTime64(3, 'UTC') CODEC(Delta, ZSTD),
    event_id      UUID,
    agent_id      UUID,
    host_name     LowCardinality(String),
    event_action  LowCardinality(String),      -- process_start, process_end...
    process_name  LowCardinality(String),
    process_path  String CODEC(ZSTD),
    command_line  String CODEC(ZSTD(3)),
    sha256        FixedString(64),
    pid           UInt32,
    parent_name   LowCardinality(String),
    user_name     LowCardinality(String),
    INDEX idx_sha256 sha256 TYPE bloom_filter GRANULARITY 4
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (tenant_id, event_action, agent_id, ts)
TTL toDateTime(ts) + INTERVAL 90 DAY DELETE
SETTINGS index_granularity = 8192;
```

Giải thích lựa chọn:
- `ORDER BY (tenant_id, event_action, agent_id, ts)`: truy vấn gần như luôn lọc tenant, thường lọc loại sự kiện, hay lọc theo máy và khoảng thời gian.
- Bloom filter trên `sha256` cho truy vấn "hash này đã chạy trên máy nào" (IoC hunting) mà `sha256` không nằm trong khoá.
- Muốn dedup khi replay: đổi sang `ReplacingMergeTree` và thêm `event_id` vào cuối `ORDER BY`, chấp nhận dedup trễ (mục 7.2).
- Partition theo tháng cho TTL 90 ngày: ít partition, xoá theo merge TTL.

Bảng tổng hợp theo giờ qua materialized view (đề xuất):

```sql
CREATE TABLE edr.process_hourly
(
    tenant_id     LowCardinality(String),
    hour          DateTime,
    process_name  LowCardinality(String),
    events        SimpleAggregateFunction(sum, UInt64),
    hosts         AggregateFunction(uniq, UUID)
)
ENGINE = AggregatingMergeTree
ORDER BY (tenant_id, hour, process_name);

CREATE MATERIALIZED VIEW edr.process_hourly_mv TO edr.process_hourly AS
SELECT tenant_id,
       toStartOfHour(ts) AS hour,
       process_name,
       count()           AS events,
       uniqState(agent_id) AS hosts
FROM edr.process_events
GROUP BY tenant_id, hour, process_name;

-- Đọc: process hiếm (ít máy chạy) trong 30 ngày, kỹ thuật "least frequency" khi hunting
SELECT process_name, sum(events) AS events, uniqMerge(hosts) AS so_may
FROM edr.process_hourly
WHERE tenant_id = 'acme' AND hour >= now() - INTERVAL 30 DAY
GROUP BY process_name
ORDER BY so_may ASC
LIMIT 20;
```

### 7.7 Elasticsearch/OpenSearch hay ClickHouse cho telemetry bảo mật

| Tiêu chí | ES/OpenSearch | ClickHouse |
|---|---|---|
| Tìm full-text tự do (command line chứa chuỗi bất kỳ, fuzzy, highlight) | Mạnh nhất, đây là mục đích chính | Yếu hơn (có hàm tìm chuỗi, ngram/bloom index; full-text index chưa kiểm trạng thái) |
| Aggregation trên hàng tỉ dòng (top process trên mọi máy 30 ngày) | Được, nhưng tốn heap, có giới hạn bucket | Rất mạnh |
| Chi phí lưu trữ lâu dài | Cao hơn (inverted index, doc values, replica) | Thấp hơn nhờ nén cột; không có số liệu chính chủ cost/TB trong notes |
| Ghi | Bulk, NRT khoảng 1s | Lô lớn; insert nhỏ là phản mẫu |
| Cập nhật/xoá từng dòng | Được (đánh dấu xoá) | Đắt (mutation) |
| Schema | Mapping, dynamic | SQL, kiểu chặt |
| Ngôn ngữ truy vấn | Query DSL, KQL, ES|QL (Elastic) | SQL |
| Độ trễ truy vấn tương tác trên dữ liệu nóng | Thấp | Thấp với truy vấn đúng khoá |

Kết hợp phổ biến (đề xuất): hot 7 tới 30 ngày ở ES/OpenSearch cho tìm kiếm tương tác và điều tra; toàn bộ 90 tới 365 ngày ở ClickHouse cho phân tích, báo cáo, hunting thống kê; dữ liệu thô dài hạn ở object storage. Con số ngày tuỳ hợp đồng và chi phí, không phải chuẩn.

### Câu hỏi nhanh tự kiểm

1. Vì sao lưu theo cột nhanh cho `GROUP BY`?
2. Sparse index khác B-tree ở điểm nào?
3. Vì sao không insert từng event vào ClickHouse?
4. ReplacingMergeTree có đảm bảo không trùng không?
5. Khi nào chọn ES, khi nào ClickHouse cho EDR?

<details>
<summary>Đáp án</summary>

1. Chỉ đọc các cột cần, dữ liệu cùng cột nén tốt, xử lý theo vector.
2. Một entry mỗi granule 8.192 dòng thay vì mỗi dòng; nhỏ, nằm trong RAM; không đảm bảo duy nhất; chỉ hiệu quả khi lọc theo tiền tố của `ORDER BY`.
3. Mỗi insert tạo một part; quá nhiều part thì merge không kịp ("too many parts"). Gom lô hoặc async insert.
4. Không ngay lập tức; chỉ sau merge. Cần `FINAL` hoặc `argMax` khi đọc.
5. ES cho tìm full-text tương tác trên dữ liệu nóng; ClickHouse cho aggregation lớn, lưu lâu, chi phí thấp. Thường kết hợp.

</details>

Nguồn:
- https://clickhouse.com/docs/primary-indexes
- https://clickhouse.com/docs/en/optimize/sparse-primary-indexes (chưa kiểm lại nguyên văn)
- https://clickhouse.com/docs/engines/table-engines/mergetree-family/mergetree (chưa kiểm lại nguyên văn)
- https://clickhouse.com/docs/optimize/asynchronous-inserts (chưa kiểm lại nguyên văn)
- https://blog.cloudflare.com/http-analytics-for-6m-requests-per-second-using-clickhouse/ (ví dụ thực tế, chưa kiểm lại nguyên văn)

---

## 8. Thiết kế pipeline dữ liệu EDR (đề xuất)

Toàn bộ mục này là thiết kế của em dựa trên kiến thức ở các mục trên, không phải kiến trúc của VSEC hay của một vendor EDR nào. Khi trình bày, nói "em sẽ thiết kế thế này", không nói "EDR làm thế này".

### 8.1 Sơ đồ tổng thể

```mermaid
flowchart LR
  subgraph Endpoint
    A1[Agent Windows/Linux<br/>buffer cục bộ trên đĩa]
  end
  A1 -- "gRPC stream / HTTP2 qua mTLS" --> GW[Ingest gateway<br/>xác thực cert agent, rate limit,<br/>validate, gắn tenant]
  GW --> K1[(Kafka: edr.telemetry.raw<br/>key = tenant:agent)]
  K1 --> N[Normalize + enrich<br/>ECS, GeoIP, host info, threat intel]
  N --> K2[(Kafka: edr.telemetry.normalized)]
  K2 --> D[Detection<br/>rule, IoC match, correlation]
  K2 --> S1[Indexer ES/OpenSearch<br/>hot 7-30 ngày]
  K2 --> S2[Loader ClickHouse<br/>90-365 ngày]
  K2 --> S3[Archiver object storage<br/>dữ liệu thô dài hạn]
  K2 --> F[Forwarder SIEM]
  D --> K3[(Kafka: edr.alerts<br/>key = incident key)]
  K3 --> I[Alert/Incident service<br/>dedup, gom incident]
  I --> PG[(PostgreSQL<br/>agent, policy, incident, audit)]
  I --> SO[SOAR / thông báo<br/>RabbitMQ task queue]
  PG -- "policy, lệnh, IoC mới" --> CMD[Command service] -- "stream dài hạn qua mTLS" --> A1
  API[REST/gRPC API<br/>hunting, điều tra] --> S1
  API --> S2
  API --> PG
```

### 8.2 Từng tầng

1. Agent: thu sự kiện (process, file, network, registry), gán `event_id` (UUIDv7: có thứ tự thời gian, sinh phân tán không trùng), buffer cục bộ trên đĩa để chịu mất mạng và gửi lại khi có kết nối (offline). Gửi theo lô, nén.
2. Ingest gateway (Go): kết nối mTLS, danh tính agent lấy từ client certificate (không tin `agent_id` trong payload), rate limit theo agent/tenant, validate schema cơ bản, ghi vào Kafka và CHỈ trả ack cho agent sau khi Kafka ack (`acks=all`). Agent nhận ack mới xoá buffer cục bộ: đây là ranh giới at-least-once đầu tiên. Chi tiết mTLS ở [Concurrency, network, TLS](04-concurrency-network-tls.md).
3. Kafka raw: key `tenant_id:agent_id` giữ thứ tự theo máy; retention vài ngày làm bộ đệm phục hồi và để replay.
4. Normalize + enrich: chuyển về schema chung (ECS hoặc schema riêng), bổ sung GeoIP, thông tin host từ PostgreSQL (cache), danh tiếng hash/IP từ threat intel (cache, cập nhật nóng). Lỗi parse thì đẩy topic DLQ kèm lý do.
5. Detection:
   - Rule một sự kiện (stateless): "process ký số không hợp lệ chạy từ thư mục tạm". Chạy song song tuỳ ý.
   - IoC matching: tập hash/IP/domain độc hại trong bộ nhớ (map Go, hoặc bloom filter để lọc nhanh rồi kiểm lại bằng map khi bloom báo có, vì bloom có dương tính giả nhưng không có âm tính giả). Cập nhật khi IoC mới đến qua topic compacted hoặc fanout exchange.
   - Correlation có trạng thái trong cửa sổ thời gian: "winword.exe sinh powershell.exe, rồi powershell kết nối ra ngoài trong 60 giây". Cần state theo key (agent), nên consumer giữ partition ổn định, checkpoint state, và key theo agent là điều kiện bắt buộc.
   - Rule mới: chạy lại trên dữ liệu vài ngày bằng một consumer group mới đọc từ offset cũ (replay), không ảnh hưởng group đang chạy.
6. Storage: ba consumer group độc lập (ES, ClickHouse, object storage). Mỗi group bulk theo lô, commit offset sau khi ghi thành công, idempotent theo `event_id`. ES chậm thì chỉ group ES lag, các group khác không bị ảnh hưởng.
7. Alert/Incident: dedup alert theo `(rule_id, entity, cửa sổ)`, gom nhiều alert liên quan thành incident, lưu PostgreSQL (dữ liệu giao dịch, cần transaction, phân quyền, audit). Thông báo, gọi SOAR qua task queue có retry/DLQ (RabbitMQ hợp ở đây).
8. Command service: lệnh tới agent (cách ly máy, kill process, cập nhật policy/rule) lưu PostgreSQL với trạng thái (PENDING, SENT, ACKED, FAILED, EXPIRED), gửi qua kết nối dài hạn agent đã mở, agent ack. Lệnh có TTL. Cập nhật agent theo đợt có rollback là một saga có orchestrator (mục 5.9).
9. SIEM forwarding: một consumer group riêng, định dạng theo SIEM đích, có retry và DLQ; SIEM chết không chặn pipeline chính.

### 8.3 Backpressure nhiều tầng

| Tầng | Cơ chế |
|---|---|
| Agent | Buffer đĩa có giới hạn; quá giới hạn thì bỏ sự kiện mức thấp trước, giữ sự kiện quan trọng |
| Gateway | gRPC flow control, trả `RESOURCE_EXHAUSTED` hoặc HTTP 429 kèm thời gian chờ; agent backoff có jitter |
| Kafka | Hấp thụ đợt bùng bằng đĩa; producer có `MaxBufferedRecords` (franz-go mặc định 50.000) chặn khi đầy |
| Consumer | Worker pool kích thước cố định (buffered channel trong Go), bulk theo kích thước/thời gian |
| Sink | ES trả 429 ⇒ retry backoff, không commit offset ⇒ lag tăng chứ không mất |

Giám sát: consumer lag theo group là chỉ số trung tâm; cảnh báo khi lag tăng đều trong N phút.

### 8.4 Toàn vẹn và phục hồi

- `event_id` xuyên suốt: ES `_id`, ClickHouse ReplacingMergeTree (nếu cần), alert dedup.
- Commit offset sau khi ghi sink thành công.
- DLQ cho sự kiện lỗi parse; công cụ replay sau khi sửa.
- Replay từ Kafka khi sửa bug normalize hoặc thêm rule.
- Toàn vẹn khi truyền: mTLS; toàn vẹn khi lưu: quyền ghi tách biệt, audit log cho thao tác quản trị.

### 8.5 Retention và multi-tenant

- Retention theo tầng: Kafka vài ngày, ES hot 7 tới 30 ngày (ILM), ClickHouse 90 tới 365 ngày (TTL), object storage dài hơn theo hợp đồng. Xoá theo index/partition, không xoá từng document.
- Cô lập tenant:
  - Mọi truy vấn bắt buộc có điều kiện `tenant_id`, chèn ở tầng service từ danh tính người dùng, không lấy từ tham số client (tránh Broken Access Control, cùng họ với NB-047 của dự án).
  - Tenant lớn: index/topic riêng; tenant nhỏ: chung, phân biệt bằng field.
  - Quota và rate limit theo tenant để một khách ồn không làm chậm khách khác (noisy neighbor).

### 8.6 Các ca lỗi và cách hệ xử lý

| Sự cố | Hệ xử lý |
|---|---|
| ES chậm/sập | Group ES lag, retry backoff; detection và ClickHouse vẫn chạy; UI hunting báo degraded |
| Một broker Kafka chết | RF=3, min.insync=2: vẫn ghi, không mất |
| Agent mất mạng 2 giờ | Buffer đĩa, gửi lại khi có mạng; `event_id` chống trùng khi gửi lại |
| Bug normalize làm sai field 1 ngày | Sửa, replay từ Kafka raw (nếu còn trong retention), ghi đè theo `_id` |
| Agent bị chiếm, gửi dữ liệu rác số lượng lớn | Rate limit theo agent ở gateway, validate, cert có thể thu hồi |
| Rule mới cần chạy trên 7 ngày qua | Consumer group mới đọc từ offset cũ, hoặc chạy trên ClickHouse |

### Câu hỏi nhanh tự kiểm

1. Vì sao gateway chỉ ack agent sau khi Kafka ack?
2. Vì sao key theo agent là bắt buộc cho correlation?
3. Bloom filter dùng thế nào trong IoC matching, và nhược điểm?
4. ES sập thì pipeline của em phản ứng thế nào?

<details>
<summary>Đáp án</summary>

1. Để agent chỉ xoá buffer khi dữ liệu đã bền trong Kafka; ack sớm hơn là có cửa sổ mất dữ liệu.
2. Correlation cần mọi sự kiện của một máy đi tới cùng một consumer theo đúng thứ tự, để state cửa sổ thời gian nằm một chỗ.
3. Lọc nhanh "chắc chắn không có" với bộ nhớ nhỏ; khi bloom báo "có thể có" thì kiểm lại bằng tập chính xác. Nhược: dương tính giả, khó xoá phần tử (bloom chuẩn).
4. Group ghi ES lag và retry, không commit offset; các group khác chạy bình thường; dữ liệu nằm ở Kafka tới khi ES hồi phục; giám sát lag và retention để không vượt quá thời gian giữ.

</details>

Nguồn:
- https://kafka.apache.org/blog/2026/02/17/apache-kafka-4.2.0-release-announcement/
- https://www.rabbitmq.com/docs/confirms
- https://opensearch.org/blog/unveiling-opensearch-3-0/
- https://www.elastic.co/docs/reference/ecs (chưa kiểm lại nguyên văn)
- https://www.elastic.co/docs/manage-data/data-store/data-streams (chưa kiểm lại nguyên văn)
- https://clickhouse.com/docs/engines/table-engines/mergetree-family/mergetree (chưa kiểm lại nguyên văn)

---

## 9. Trong dự án: có gì, chưa có gì, spike đề xuất

### 9.1 Bảng đối chiếu

| Hạng mục | Trạng thái | Bằng chứng |
|---|---|---|
| Ghi transactional outbox trong tx nghiệp vụ | CÓ ở Go | `../../internal/platform/outbox/outbox.go`, gọi từ product write (3e) và review write (3g) |
| Bảng outbox, partial index PENDING | CÓ (Prisma sở hữu DDL) | `../../db/schema.sql`: `platform.outbox_events`, `outbox_pending_idx` |
| Outbox publisher/relay | CHƯA ở Go, vẫn ở Nest (SKIP LOCKED, giữ lock khi publish, cần sửa theo spec §7.8) | Chú thích `outbox.go`; spec §6.5, §7.8 |
| Bảng inbox `processed_events (event_id, consumer)` | CÓ ở DB, Go chưa dùng | `../../db/schema.sql` |
| RabbitMQ consumer, topology, publisher confirm ở Go | CHƯA (thuộc SP4) | Chú thích `../../internal/platform/mq/mq.go` |
| Kết nối RabbitMQ tự nối lại cho `/health/ready` | CÓ | `mq.go`, `internal/health/checks.go` |
| Idempotency-Key HTTP kiểu Stripe | CÓ ở Go | `../../internal/platform/idempotency/idempotency.go` |
| Elasticsearch search + suggest qua alias `products` | CÓ ở Go (chỉ đọc) | `../../internal/search/es_search.go`, `es_suggest.go`, `../../internal/platform/es/es.go` |
| Circuit breaker cho ES + fallback PostgreSQL FTS | CÓ | `../../internal/platform/breaker/breaker.go`, `../../internal/search/service.go`, `store_dynamic.go` |
| Cache Redis cho kết quả search, khoá chống stampede | CÓ | `../../internal/search/cache.go` |
| Indexing ES, ILM, data stream | CHƯA (Go không ghi ES) | Chú thích `es.go` |
| Kafka | KHÔNG có | `go.mod` không có client Kafka |
| ClickHouse | KHÔNG có | |
| Delay/retry jobs | Ở Nest bằng BullMQ; Go định dùng asynq (D13), chưa làm | Spec §6.5 nguy cơ #3 |
| Lỗi đã biết liên quan | NB-008, NB-009, NB-010, NB-012 (search) | `../nest-bugs.md` |

Cách nói ngắn gọn khi bị hỏi "em làm MQ tới đâu": "Phía Go em đã làm nửa ghi của outbox trong transaction và idempotency ở tầng HTTP; kết nối RabbitMQ hiện chỉ cho health check. Nửa publish và consume vẫn ở NestJS, nằm trong giai đoạn trading em chưa port. Em đã thiết kế sẵn hướng sửa cho relay của Nest đang giữ row lock trong lúc publish."

### 9.2 Spike đề xuất trước phỏng vấn (mỗi cái nửa ngày tới một ngày)

Các spike nên làm trong repo riêng hoặc thư mục `spike/` để không lẫn vào code thay thế 1:1.

1. Outbox relay Go đọc bảng thật (dev): claim bằng SKIP LOCKED + lease, publish confirm mode, đánh dấu theo lô. Chạy hai instance song song, đếm không mất, không trùng ở phía publish ngoài ca crash. Tiêu chí xong: kill -9 một instance giữa lô, sau lease 60s các dòng được publish lại, consumer dedup bằng `processed_events`.
2. Consumer Go có inbox: quorum queue, prefetch, manual ack, DLX, delivery-limit. Gửi một message JSON hỏng, xác nhận nó vào DLQ sau đúng số lần; gửi trùng `MessageId`, xác nhận nghiệp vụ chạy một lần.
3. Kafka 4.x KRaft bằng Docker (3 broker): topic RF=3, `min.insync.replicas=2`; franz-go producer/consumer như mục 3.11. Thử: kill một broker khi đang ghi (không mất), kill hai (ghi bị từ chối), thêm consumer vào group (quan sát rebalance), consumer xử lý chậm (quan sát bị đá khỏi group).
4. ES data stream + ILM nhỏ: mapping ECS rút gọn, bulk bằng `esutil.BulkIndexer`, `_id = event_id`, replay hai lần đếm số document; truy vấn `search_after` + PIT.
5. (Tuỳ chọn) ClickHouse một node: bảng ở mục 7.6, nạp vài triệu dòng giả theo lô, so thời gian truy vấn aggregation với ES trên cùng dữ liệu. Chỉ dùng kết quả như quan sát cá nhân, không như benchmark.

Sau mỗi spike, ghi lại một đoạn ngắn "em đã thử X, thấy Y" để kể khi phỏng vấn. Chưa làm thì đừng nói đã làm.

### Câu hỏi nhanh tự kiểm

1. Kể ba thứ về MQ dự án đã có ở Go và ba thứ chưa có.
2. Vì sao Go đã ghi outbox mà Nest vẫn publish được, và chạy đôi relay có sao không?
3. Spike nào chứng minh nhanh nhất là em hiểu Kafka thật?

<details>
<summary>Đáp án</summary>

1. Có: ghi outbox trong tx, Idempotency-Key HTTP, kết nối RabbitMQ tự nối lại cho health (thêm: ES + breaker + FTS fallback). Chưa có: relay/publisher, consumer, topology/confirm (thêm: Kafka, ClickHouse, indexing ES).
2. Cùng một PostgreSQL: Go INSERT vào `platform.outbox_events`, relay của Nest đọc bảng đó. Chạy đôi relay an toàn nhờ `FOR UPDATE SKIP LOCKED` (spec §6.5 #4), nhưng vẫn cắt dứt điểm để log rõ ràng.
3. Spike 3: dựng Kafka KRaft 3 broker, thử acks/ISR khi kill broker và quan sát rebalance; đó là những câu hỏi sâu hay gặp nhất.

</details>

Nguồn:
- Repo: `../../internal/platform/outbox/outbox.go`, `../../internal/platform/mq/mq.go`, `../../internal/platform/idempotency/idempotency.go`, `../../internal/search/`, `../../internal/platform/breaker/breaker.go`, `../../internal/platform/es/es.go`, `../../db/schema.sql`
- Spec: `../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md` §6.5, §6.6, §7.8
- `../nest-bugs.md` (NB-008, NB-009, NB-010, NB-012), `../intentional-diffs.md` (ID-017, ID-040)
- https://microservices.io/patterns/data/transactional-outbox
