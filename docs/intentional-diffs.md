# Sai khác có chủ đích (Go so với NestJS)

Hợp đồng HTTP với NestJS/frontend đóng băng (spec gốc §7.8). Mỗi dòng dưới đây là một chỗ Go **cố ý** trả khác NestJS, hoặc khác mà không thể hay không nên khớp. Không có dòng ở đây thì một sai khác là **lỗi của Go**: sửa Go, không sửa golden.

Quy tắc:
- Thêm một dòng là một **quyết định**. Phải ghi lý do, và ghi "Xem lại khi" (điều kiện buộc phải xét lại).
- Mã `ID-<nnn>` không bao giờ dùng lại. Dòng hết hiệu lực thì ghi "ĐÃ ĐÓNG <ngày> — <lý do>" vào cột Lý do, không xoá.
- Khác với `docs/ignore-list.md`: ignore list che một **đường JSON** khỏi differ, còn file này ghi **hành vi**.

| Mã | Phạm vi | NestJS | Go / proxy | Lý do | Xem lại khi |
|---|---|---|---|---|---|
| ID-001 | mọi GET đã cắt | ETag weak, trả 304 khi `req.fresh` | không phát ETag, luôn 200 | byte JSON hai bên khác nhau nên không tái tạo được ETag; API không đặt `Cache-Control` (spec SP1 S5) | FE bắt đầu dựa vào cache HTTP |
| ID-002 | mọi route qua proxy | `%xx` hỏng trong path: 400 `Failed to decode param '<raw>'` (envelope JSON) | net/http trả 400 `text/plain` `400 Bad Request` lúc parse, ở **mọi mode** | proxy không nhận được request để chuyển tiếp (khảo sát KS-R15) | có yêu cầu giữ envelope cho ca này |
| ID-003 | route đã cắt | Express không phân biệt hoa thường khi so route | `Table` và chi phân biệt, nên biến thể hoa về Nest, hoặc 404 khi đã tắt Nest | FE luôn dùng chữ thường | trước khi tắt Nest |
| ID-004 | `OPTIONS` | Nest trả preflight | `Table` so method, nên preflight luôn về Nest | Go đã có `middleware.CORS` nhưng chưa kiểm khi thiếu Nest | trước khi tắt Nest |
| ID-005 | rate limit | không có XFF: subject là `::ffff:a.b.c.d` | `a.b.c.d` | chỉ gặp ở dev; prod luôn có XFF từ ingress (spec SP1 §7.2) | đổi topology |
| ID-006 | route `Protected` | JWT gặp Redis lỗi: 401 `Token không hợp lệ` | 500 | R-35 của SP0: sự cố Redis không phải "không có phiên"; trả 401 sẽ đẩy mọi người dùng vào luồng refresh hoặc đăng xuất hàng loạt mỗi khi Redis chập chờn | — |
| ID-007 | route đang `shadow` | client có thể nhận 304 | client luôn nhận 200 đủ thân | proxy gỡ `If-None-Match`/`If-Modified-Since` để so được (P4) | tự hết khi route rời shadow |
| ID-008 | Redis sập: mọi route qua RateLimit (kể cả `/health/*`, `/metrics`) và `/health/ready` | ioredis thử lại (`maxRetriesPerRequest` mặc định 20), nên request treo lâu. Đo ở `/health/ready`: 500 sau khoảng **43 giây** | go-redis thử lại theo mặc định: khoảng 1,7 giây trong test; `/health/ready` trả 500 trong tối đa 5 giây | status và body khớp (golden `health-ready-redis-down`, nguồn probe Task 14); chỉ độ trễ khác. Probe readiness có timeout ngắn sẽ thấy Nest timeout thay vì 500 | cắt `/health/*` sang Go, hoặc chỉnh timeout Redis
| ID-009 | mọi response JSON của Go | `JSON.stringify` không escape `<`, `>`, `&` | `json.Marshal` escape thành `\u003c`, `\u003e`, `\u0026` (`internal/platform/httpx/envelope.go`) | sau khi parse JSON thì hai bên bằng nhau, nên differ và golden (so có cấu trúc) đều khớp; chỉ byte khác. Tên category có thể chứa `&` | có consumer so byte, hoặc trước khi tắt Nest (cân nhắc `SetEscapeHTML(false)`) |
