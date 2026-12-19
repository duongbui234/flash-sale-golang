# Chẩn đoán readiness 503 của Nest/Go

Ngày 16/11/2026, Elasticsearch dừng khiến Nest và Go trả readiness 503. Readiness và liveness đều trả 200 sau khi bật lại container lúc 11:56 UTC. Restart policy được cập nhật riêng lúc 12:06 UTC. Tất cả kết quả dưới đây mô tả thời điểm quan sát.

## Chẩn đoán — 2026-11-16, 11:43–11:52 UTC

Go checkout lúc chẩn đoán là `cfffa8e`. Binary đang chạy là `api-be29e9b` (PID `2210788`), Nest PID `1263995`.

**Dependency lỗi là Elasticsearch ở `http://localhost:9200`: container `fs-elasticsearch` đang dừng, nên kết nối TCP bị từ chối.** Lỗi này đủ làm readiness của cả Nest và Go trả 503 theo health check hiện có. Nest log xác nhận chỉ Elasticsearch down, ba dependency còn lại up.

Đây là trạng thái hạ tầng dev tồn tại trước các PR cắt 3b: Docker ghi nhận ES dừng từ **2026-10-08 11:21:28 UTC**, không phải do đổi routing ngày 15–16/11. Chưa có bằng chứng xác định ai hoặc tác vụ nào đã dừng container.

### Bằng chứng tại thời điểm chẩn đoán

#### HTTP và dependency

| Nguồn | Liveness | Readiness |
|---|---:|---:|
| Nest `:8100` | 200 | 503 |
| Go `:8180` | 200 | 503 |
| Proxy `:8000` | 200 | 503 |

Readiness trả cùng envelope: `{"success":false,"data":null,"msg":"Service Unavailable Exception"}`. Parser của proxy xác nhận `GET /api/v1/health/ready` khớp wildcard `*`, mode `nest`; proxy không phải một backend health độc lập.

| Dependency | Bằng chứng Nest | Kiểm tra độc lập / Go |
|---|---|---|
| PostgreSQL | Terminus log `status: up` | Chạy đúng query `HealthPing` bằng cấu hình Go: trả `1`; transaction `READ ONLY`, `transaction_read_only=on` |
| Redis | Terminus log `status: up` | Client dùng cấu hình Go trả `PONG` |
| RabbitMQ | Terminus log `status: up, connected: true` | `ss` có kết nối ESTABLISHED của cả hai PID tới `:5672`; management API báo hai connection `running`, client AMQP của Go và `amqplib` |
| Elasticsearch | `status: down`, `connect ECONNREFUSED 127.0.0.1:9200` | Socket trực tiếp bị từ chối; `es.Client.ClusterHealth` dùng cấu hình Go cũng trả connection refused |

Log Nest lúc **18:43:35 Việt Nam** ghi đủ bốn indicator trên. Đây là bằng chứng từ process đang chạy; không suy ra endpoint Nest chỉ từ `/proc/environ`, vì ConfigModule còn nạp `.env` trong process.

#### Container Elasticsearch

- `Status=exited`, `Running=false`, `ExitCode=143`, `OOMKilled=false`, `RestartCount=0`, `State.Error` rỗng.
- Log ngày 08/10 ghi chuỗi shutdown `stopping …` → `stopped` → `closing …` → `closed`. Không có bằng chứng OOM trong lần dừng này. Exit 143 phù hợp với kết thúc bằng SIGTERM, nhưng không xác định được bên gửi tín hiệu.
- Probe lịch sử cuối lúc `2026-10-08T18:21:20+07:00` còn `green`, một node, 41 primary shard. Đây là trạng thái lịch sử, không bảo đảm trạng thái sau lần khởi động tiếp theo.
- Cổng host `9200` không lắng nghe; cấu hình container vẫn bind `9200/tcp → 9200`.
- Volume dữ liệu hiện có: `flash-sale_es_data` → `/usr/share/elasticsearch/data`.
- Container thuộc service `elasticsearch` trong `/home/ddevtk/code/flash-sale/docker-compose.yml`; image hiện có `flash-sale-elasticsearch`.
- Restart policy thực tế là `no`; service Compose cũng không khai báo `restart`. Do đó không có chính sách tự khởi động lại container này. Điều này không chứng minh nguyên nhân ban đầu của lần dừng.

#### Vì sao response không chỉ rõ ES

[Go health checks](../../../internal/health/checks.go) gọi `SELECT 1`, Redis PING, cờ kết nối RabbitMQ và ES cluster health. `green`/`yellow` được coi là ES up; lỗi kết nối thành indicator down. [Go handler](../../../internal/health/handler.go) chuyển indicator down thành 503 với message tương thích Nest; lỗi thô DB/Redis lại thành 500.

Ở Nest, `health.controller.ts` gọi indicator trong `elasticsearch.health.ts`. `HttpExceptionFilter` chỉ giữ message khi dựng response, nên chi tiết indicator nằm trong log, không còn trong HTTP envelope. Không cần sửa hợp đồng health hoặc bỏ check ES để làm readiness xanh.

Trong lượt chẩn đoán, các kiểm tra gồm đọc mã, cấu hình, Docker state/log và socket, HTTP GET chẩn đoán, management GET, SQL `SELECT`/`SHOW` trong transaction READ ONLY và Redis PING. GET health đi qua public RateLimitGuard nên có thể cập nhật bookkeeping rate-limit, log và metrics.

Bằng chứng cục bộ đã lọc thông tin nhạy cảm nằm ở `.superpowers/sdd/readiness-503-diagnosis/`: `go-dependencies.json`, `nest-indicators.json`, `rabbitmq-connections.json`, `elasticsearch-container.json`, `elasticsearch-shutdown-log.json`, `proxy-route.json`, `http-observations.json`.

## Phục hồi — 2026-11-16, 11:56 UTC

Theo quyền được chủ dự án cấp ở lượt tiếp theo, đã chạy `docker start fs-elasticsearch` đúng một lần trên container hiện có. Kiểm chứng hoàn tất trong **18,515 giây**, từ `11:56:10` đến `11:56:28 UTC`, trong giới hạn 120 giây.

| Thành phần | Kết quả |
|---|---|
| Elasticsearch | `green`, 1 node, 41 primary shard hoạt động, 0 shard unassigned |
| Nest `:8100` | readiness 200, liveness 200 |
| Go `:8180` | readiness 200, liveness 200 |
| Proxy `:8000` | readiness 200, liveness 200 |

Cả ba response readiness đều có database, Redis, RabbitMQ và Elasticsearch `up`. Container ID/image, volume `flash-sale_es_data`, container env và các file env giữ nguyên theo fingerprint trước/sau. Start time/PID và env của Nest, Go, proxy cũng không đổi: không restart ứng dụng, không reindex, không recreate container.

Bằng chứng: `.superpowers/sdd/readiness-503-recovery/result.json`; script giới hạn deadline: `.superpowers/sdd/readiness-503-recovery/recover.py`. Trong lúc ES khởi động có connection reset và cluster `red` tạm thời; chỉ chuyển sang kiểm tra ứng dụng sau khi cluster `green`. Không có lần start lại hoặc thao tác sửa dữ liệu.

Readiness 503 đã hết ở lần kiểm chứng này. Restart policy của container khi đó vẫn là `no`.

## Đổi restart policy — 2026-11-16, 12:06 UTC

Đã áp dụng `docker update --restart=unless-stopped fs-elasticsearch` lên container đang chạy. Evidence xác nhận policy đổi từ `no` sang `unless-stopped`, container giữ nguyên cấu hình ngoài policy, env, volume và thời điểm khởi động. Các ứng dụng giữ nguyên tiến trình và env. Elasticsearch vẫn `green`, cả sáu kiểm tra readiness/liveness đều trả HTTP 200.

Thay đổi tương ứng trong Compose được ghi nhận ở commit `185d1ff`. Theo evidence cục bộ, [PR #4 của repo flash-sale](https://github.com/duongbui234/flash-sale/pull/4) sau đó đã merge tại `d909823`. Xem `.superpowers/sdd/es-restart-policy/runtime-result.json` và `.superpowers/sdd/es-restart-policy/summary.json`.

Chưa thử hành vi tự khởi động lại khi daemon/container gặp sự cố. Nguyên nhân khiến Elasticsearch dừng ngày 08/10 vẫn chưa xác định.

## Regression test trong Go — 2026-11-18

[PR #45](https://github.com/duongbui234/flash-sale-golang/pull/45) đã merge vào `master` tại `efe72c4`. [Test readiness Elasticsearch](../../../internal/health/elasticsearch_ready_test.go) dùng client ES thật và HTTP server giả để kiểm tra lỗi mạng hoặc cluster `red` trả 503, `yellow`/`green` trả 200, phục hồi trên cùng handler, deadline và cancellation.

## Quy trình tham khảo nếu tái diễn

1. Khi được cho phép thay đổi hạ tầng, bật lại **container hiện có**, giữ cấu hình và volume hiện tại:

   ```sh
   docker start fs-elasticsearch
   ```

2. Trong cửa sổ kiểm chứng tối đa 120 giây, kiểm tra chỉ đọc `http://127.0.0.1:9200/_cluster/health`. Chỉ chấp nhận cluster `green` hoặc `yellow`; HTTP 200 với cluster `red` chưa đạt.
3. Khi ES đạt, kiểm tra `/api/v1/health/ready` trên `:8100`, `:8180`, `:8000`: phải 200, các indicator up; liveness vẫn 200. Health check gọi ES theo từng request, nên phương án tối thiểu không cần restart hai ứng dụng.
4. Nếu ES không lên hoặc readiness còn lỗi: dừng, thu log/state mới để chẩn đoán. Không tự xoá volume, recreate container, reindex hay đổi cấu hình để che lỗi. Khi điều tra lần dừng, thu thập log và trạng thái riêng. Restart policy chỉ quy định hành vi tự khởi động lại.
