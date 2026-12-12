# Phiếu module 3g — review ghi (11 route) + Idempotency-Key

Ngày 2026-12-12. Quy trình: `2026-12-12-sp3-quy-trinh-nhanh.md`, làm kỹ vì lát chạm quyền sở hữu (đánh giá của chính mình, shop của người bán), outbox và Idempotency-Key (dùng lại cho SP4 đơn hàng/thanh toán). Oracle Nest: `e250ac0` (`modules/review/**`, `modules/idempotency/**`). Go: `internal/catalog/review` (`service_ghi.go`, `handler_ghi.go`, `dto_ghi.go`, `profanity.go`, `mediaurl.go`), `internal/platform/idempotency`, câu SQL `db/query/catalog/review.sql`, `db/query/platform/idempotency.sql` (sqlc) + `store_dynamic.go` (squirrel, danh sách của tôi / shop / hàng chờ).

## Route

| Route | Guard / quyền | Ghi chú |
|---|---|---|
| `POST /reviews` | JWT + CSRF + `review:create`, rate limit 3/giờ, Idempotency-Key **bắt buộc** | mục đơn của chính mình, đơn `COMPLETED`, có `delivered_at`, ≤ 30 ngày, refund mới nhất khác `APPROVED`; lọc từ tục (nặng ⇒ `FLAGGED`); URL media phải `MINIO_ENDPOINT:MINIO_PORT/<bucket>/…`; outbox `review.created` trong tx; gắn file media sau commit (lỗi chỉ log) |
| `GET /reviews/me` | `review:read:own` | keyset như danh sách sản phẩm (SP1) |
| `DELETE /reviews/:id` | `review:delete:own` | 204; xoá mềm (`REMOVED`, `deleted_at`) |
| `PATCH /reviews/:id` | `review:update:own` (PoliciesGuard chạy **hai lần**: lớp + method), Idempotency-Key tuỳ chọn | ≤ 24 giờ, < 3 lần sửa, không HIDDEN/REMOVED; outbox `review.edited` chỉ khi đổi điểm hay trạng thái; gắn ảnh/video mới thêm |
| `POST /reviews/:id/reports` | `review:report`, 5/ngày | 204; không tự báo cáo; trùng ⇒ 409; ≥ 3 báo cáo trong 24 giờ trên review PUBLISHED ⇒ `FLAGGED` + outbox `review.flagged` |
| `POST /reviews/:id/votes`, `DELETE …/votes` | `review:vote`, POST 30/phút | bật/tắt trong tx `FOR UPDATE`, đếm lại `helpful_count` |
| `GET /seller/reviews` | `review:read:own` | review của các shop mình sở hữu |
| `PATCH /seller/reviews/:id/reply` | `review:reply` | chưa trả lời (chuỗi rỗng coi như chưa), không HIDDEN/REMOVED, chủ shop (shop chưa xoá); outbox `review.replied` |
| `GET /admin/reviews/queue` | `review:moderate` | review `FLAGGED`, sắp mới nhất |
| `PATCH /admin/reviews/:id/status` | `review:moderate` | chỉ `PUBLISHED`/`HIDDEN`; trùng trạng thái ⇒ 400; outbox `review.status_changed` |

## Quyết định (chọn mặc định an toàn, không hỏi lại)

1. **Idempotency-Key dựng thành gói dùng chung** `internal/platform/idempotency` (claim/complete/release đúng `idempotency.service.ts`, hash = sha256 của JSON chuẩn hoá khớp `canonicalize.util.ts`, khoá 30 s, TTL 24 giờ). Thứ tự như Nest: guard → claim → pipe (validation, `ParseUUIDPipe`) → handler; lỗi ở pipe hay handler đều nhả khoá. Phát lại trả đúng status và thân đã lưu (jsonb).
2. **Rate limit theo route** (`guard.ProtectedCSRFRL`): 3/giờ tạo, 5/ngày báo cáo, 30/phút vote, cùng khoá Redis với `RateLimitGuard` của Nest.
3. **Host URL media đọc từ biến môi trường thô** (`MINIO_ENDPOINT`, `MINIO_PORT`, `MINIO_BUCKET`, mặc định `localhost:9000`, `flashsale`) như hằng số lúc import của `review.service.ts` (NB-104), không qua cấu hình đã kiểm của MinIO.
4. **Thân request kiểm trước tham số path** (cùng thứ tự pipe của Nest cho `PATCH`/`POST` có `:id` và thân).
5. **Test hợp đồng guard** (`hop_dong_route_guard_test.go`) đếm quyền một lần cho mỗi `PoliciesGuard`, vì `PATCH /reviews/:id` có PoliciesGuard hai lần.
6. **`golang.org/x/text` thành phụ thuộc trực tiếp** (đã có trong đồ thị module, cùng bản v0.41.0; dùng cho chuẩn hoá Unicode của bộ lọc từ tục). Không thêm thư viện mới.
7. Gắn media sau commit: không tìm thấy file ⇒ bỏ qua; `confirmUpload` lỗi ⇒ chỉ log cảnh báo, response vẫn thành công như Nest.
8. Ảnh cũ là jsonb `null` mà thân không có `images` ⇒ ghi lại `null`, trả `images: []` (đã đối chiếu replaydiff).
9. Không sửa lỗi Nest: NB-101…NB-106. `trace_context` của outbox là `null` (ID-040 sẵn có).

## Bằng chứng

- `go test ./internal/catalog/review ./internal/platform/idempotency ./internal/platform/jsquery`: corpus DTO 586 ca sinh từ class-validator thật (`scripts/probe/p-dto.mjs`), bộ lọc từ tục so với Node (`scripts/probe/p-profanity.mjs`), URL media theo WHATWG URL, hash idempotency so với Node. `TestHopDongRouteGuard_KhopNest`, test kiến trúc.
- `RUN_REPLAYDIFF=1 go test ./cmd/api -run TestReplaydiff_3g`: 300 biến thể một bước (`scripts/probe/sinh-muc-3g.mjs`: không token, token rác, CSRF, USER/SELLER/ADMIN, người dùng khác, mọi nhánh của mục đơn (quá hạn, biên 30 ngày, chưa hoàn tất, thiếu ngày giao, đã hoàn tiền, đơn người khác, đã đánh giá), media (chờ, xong, lệch cỡ, hỏng, chưa lên, S3 500, không có file, host/cổng/bucket sai), từ tục, khoá idempotency (thiếu, rỗng, đang chạy, treo, đã xong, thân khác, người khác, sai endpoint), biên cửa sổ 24 giờ báo cáo, thân `[]`/`null`/hỏng) + 17 chuỗi (tạo rồi phát lại, tạo → sửa → sửa, tạo có media → xoá hai lần → vote, báo cáo đủ ngưỡng → hàng chờ → duyệt, vote bật/tắt, trả lời hai lần, ẩn rồi trả lời/sửa, nhả khoá rồi tạo lại, rate limit 3/giờ…). Hai bên dùng chung MinIO giả (kiểm chữ ký SigV4). So thân, header, 8 bảng (`product_reviews`, `review_reports`, `review_votes`, `outbox_events`, `idempotency_keys`, `file_objects`, `file_references`, object MinIO giả), số dòng mọi bảng, Redis. Kết quả: 1759 cặp, 0 diff, mỗi route ≥ 105 cặp, dấu bảng sha256 `36cb436ba7abbd37`.

## Cắt trên dev (việc của người vận hành)

Đọc trước (`GET /reviews/me`, `/seller/reviews`, `/admin/reviews/queue`), rồi ghi (vote, báo cáo, trả lời, kiểm duyệt, xoá, sửa, tạo). Điều kiện: container Go có `MINIO_ENDPOINT`, `MINIO_PORT`, `MINIO_BUCKET` **giống hệt** Nest (host URL media so chuỗi), cùng `TZ`. Cắt `POST /reviews` và `PATCH /reviews/:id` cùng lúc với nhau: khoá idempotency đang dở ở Nest vẫn được Go đọc đúng (cùng bảng, cùng hash). Mỗi lần HUP proxy + smoke (không token ⇒ 401; thiếu CSRF ⇒ 403; thiếu Idempotency-Key ⇒ 400). Gắn media trên dev ghi vào MinIO dev: cần chủ dự án đồng ý trước (quy tắc dừng 7 của SP3).
