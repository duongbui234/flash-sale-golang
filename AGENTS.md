# Flash Sale: port NestJS sang Go

Đây là một cuộc **strangler**: Go thay dần backend NestJS ở `../flash-sale/backend`, từng route một, sao cho frontend không thấy khác. `shadowproxy` đọc `routes.yaml` để biết route nào đi Nest, route nào đi Go. Chuyển một route sang Go gọi là **cắt**.

Trả lời, docs, comment và commit message viết tiếng Việt. Tên test và hàm mới theo kiểu tiếng Việt không dấu của code xung quanh (`TestThemDong_ClientNgat_VanGhi`).

## Dev đang sống trong checkout này

Proxy (`:8000`) và Go api (`:8180`) chạy từ chính `bin/` và `routes.yaml` ở đây; Nest (`:8100`) chạy từ `../flash-sale/backend/dist`. `.env` trỏ vào DB, Redis, RabbitMQ, MinIO của dev.

Dev là của chủ dự án. Mặc định: đọc dev, còn lệnh ghi, deploy, khởi động lại hay `kill -HUP` thì soạn sẵn vào runbook. Chỉ tự chạy khi chủ dự án đồng ý cho đúng việc đó.

- **Kiểm code bằng test.** `make run-api` hay `go run ./cmd/api` với `.env` sẽ bật thêm một bộ worker ăn hàng đợi dev.
- **Build ra ngoài `bin/`.** Thư mục đó giữ binary đang chạy và bản để lùi.
- **SQL trên dev ở chế độ chỉ đọc:** `docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=5s' flashsale_postgres psql -X -U root -d flashsale`.
- **Redis trong test dùng DB 15 qua `test/testredis`.** Đọc comment đầu package đó trước khi viết code gửi lệnh Redis: một ca test từng xoá dữ liệu dev.

## Oracle

Nest là **oracle**: Go port nguyên hành vi, kể cả lỗi. Oracle là commit Nest ghi trong spec của SP đang làm, có thể khác HEAD của repo Nest. Go lệch golden thì sửa Go.

- Go cố ý khác Nest: thêm một dòng `ID-` vào `docs/intentional-diffs.md`, sau khi chủ dự án duyệt.
- Nest sai và Go làm y hệt: thêm một dòng `NB-` vào `docs/nest-bugs.md`, kèm test khoá.
- Schema đổi ở Prisma của repo Nest. `db/schema.sql` là bản sinh ra từ đó (`make schema`).

## Kiểm tra

- Mọi thay đổi code: `make test` và `make lint`, không cần hạ tầng.
- Chạm DB, Redis, MQ hay router: thêm `set -a; . ./.env; set +a; make test-int`.
- Gọi thẳng `go test` sau khi nạp `.env` thì đặt `RUN_CROSS_BACKEND=0` ở đầu lệnh. `.env` để giá trị 1, tức test đăng nhập Nest thật và ghi vào dev.
- Các lượt test cần hạ tầng chạy lần lượt, vì dùng chung Redis DB 15.
- Port xong một route nghĩa là replaydiff với oracle đạt ≥ 100 cặp mỗi route, ≥ 5 cặp mỗi biến thể, 0 diff: `RUN_REPLAYDIFF=1 go test ./cmd/api -count=1 -run TestReplaydiff_<lát> -v`.

## Commit

- Commit thẳng lên `master`, kể cả commit cắt route. `git pull --rebase` trước khi push.
- Scope là lát hay module: `feat(sp4b): …`, `cut(cart): …`. Message kết thúc ở phần nội dung, không có trailer `Co-Authored-By`.
- Repo này public. Dump, log và số đo thô để ở `.superpowers/` (gitignored).

## Xin duyệt

Gộp việc rủi ro thấp (đọc, script, test, nháp, báo cáo) vào một lần duyệt. Xin duyệt riêng cho:

- sửa code sản phẩm;
- docs + kiểm tra + commit (một lần duyệt chung);
- push + dọn nhánh, tag, worktree (một lần duyệt chung);
- thêm dependency vào `go.mod`;
- commit vào repo Nest.

## Kết thúc mỗi task

Đề xuất đúng một việc tiếp theo rồi chờ người dùng gửi. Việc đó phải trọn vẹn, có kết quả để review (đọc, làm, kiểm, báo cáo trong cùng một prompt), ưu tiên việc dở, lỗi, test và dependency. Câu trả lời khép lại bằng:

**Gợi ý tiếp theo:**
> [Prompt tiếng Việt cụ thể, copy là gửi được]

## Đọc trước khi

- **Tạo file, package, module, hay query đọc bảng của module khác:** `docs/adr/004-bo-cuc-thu-muc.md` §5. `test/arch` ép các luật này.
- **Đổi guard hay thứ tự middleware:** `docs/adr/001-thu-tu-middleware-chain.md`.
- **Port module CRUD:** `docs/superpowers/specs/2026-12-12-sp3-quy-trinh-nhanh.md`. Route chạm ownership, recent-auth, idempotency, outbox/MQ hay tiền thì theo spec và plan của SP đó trong `docs/superpowers/`.
- **Cắt hay lùi route:** `docs/runbook-cat-3c-3g.md` mục 4. **Cắt worker:** `docs/runbook-cat-sp4a.md`.
- **Trả lời "đã cắt tới đâu":** `routes.yaml` và `docs/cutover-log.md`. Log này cùng hai sổ `ID-`, `NB-` rất dài, nên grep theo route hay mã.
