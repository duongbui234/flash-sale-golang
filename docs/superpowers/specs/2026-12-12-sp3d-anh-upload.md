# Phiếu module 3d — ảnh sản phẩm, upload, logo shop

Ngày 2026-12-12. Quy trình: `2026-12-12-sp3-quy-trinh-nhanh.md`. Oracle Nest: `e250ac0` (`product-image.*`, `upload/*`, `core/storage/minio.service.ts`, `shop.controller.ts` route logo).

Lát chia hai phần vì rủi ro khác nhau: **3d.1** chỉ ghi Postgres (không MinIO); **3d.2** ký URL và đọc/ghi MinIO.

## 3d.1 — ghi ảnh sản phẩm (3 route) — XONG

| Route | Guard Nest | Go | Bảng ghi |
|---|---|---|---|
| `POST /products/:productId/images` | JWT toàn cục + `product:image:manage` | `catalog/productimage` | tx: isMain ⇒ bỏ main cũ; INSERT `catalog.product_images` ⇒ 201 |
| `PATCH /products/:productId/images/:imageId/main` | như trên | `catalog/productimage` | tx: mọi ảnh khác `is_main=false`, ảnh đích `is_main=true` |
| `DELETE /products/:productId/images/:imageId` | như trên | `catalog/productimage` | DELETE một dòng, trả `{ id }` thô |

Chủ sở hữu (rủi ro cao, làm kỹ): sản phẩm không có hay `deleted ≠ 0` ⇒ 404 `Không tìm thấy sản phẩm` (kể cả ADMIN); ADMIN bỏ qua chủ; người khác phải là `owner_id` của shop ⇒ 403 `Bạn không có quyền chỉnh sửa ảnh của sản phẩm này`; ảnh không thuộc sản phẩm ⇒ 404 `Không tìm thấy ảnh`. Thứ tự: guard → validate thân → chủ sản phẩm → tìm ảnh.

Quyết định:

1. **Port `@IsUrl` của validator 13.15.35** thành `jsquery.IsUrlThan` (ba bộ tuỳ chọn mà DTO của Nest dùng: product-image và payment `{require_tld:false}`, review `{require_tld:false, require_protocol:true}`, refund mặc định) — dùng lại ở 3f/3g. Corpus `internal/platform/jsquery/testdata/isurl.jsonl` (`scripts/probe/p-isurl.mjs`): 5928 ca (viết tay theo nhánh + ghép tất định) khớp Node.
2. `p-dto.mjs` thêm 20 biến thể URL cho field có `@IsUrl`; corpus DTO 132 ca khớp.
3. `created_at`/`updated_at` lấy đồng hồ app (Prisma điền phía client), id do `uuid_generate_v7()` của DB.
4. Không sửa lỗi Nest: NB-081…NB-084.

Bằng chứng: `go test ./internal/platform/jsquery ./internal/catalog/productimage`, `TestHopDongRouteGuard_KhopNest`; `RUN_REPLAYDIFF=1 go test ./cmd/api -run TestReplaydiff_3d1`: 103 biến thể một bước (`scripts/probe/sinh-muc-3d1.mjs`) + 13 chuỗi, 643 cặp, 0 diff, dấu bảng `f04ba7e24a8d53d8`. Thử phá (đổi msg, bỏ ảnh không-main khỏi bước 1 của setMain) ⇒ 190 cặp lệch: bộ so bắt được.

Cắt trên dev (việc của người vận hành): POST → PATCH main → DELETE, mỗi lần HUP proxy + smoke (không token ⇒ 401; thiếu CSRF ⇒ 403; USER ⇒ 403 quyền). Không gửi request ghi bằng tài khoản thật lên dev.

## 3d.2 — upload và logo shop (7 route) — XONG

| Route | Guard Nest | Go | Ghi |
|---|---|---|---|
| `POST /upload/presigned` | JWT + `upload:create` | `internal/upload` | tìm/tạo `platform.file_objects` theo checksum, ký PUT 300 giây ⇒ 201 |
| `POST /upload/confirm` | như trên | `internal/upload` | HEAD object, khớp size/mime ⇒ COMPLETED + `file_references`; lệch ⇒ xoá object, FAILED, 400 |
| `DELETE /upload/:id` | như trên | `internal/upload` | đánh dấu reference đã xoá, giảm `ref_count`, hết ref ⇒ xoá object |
| `POST /upload/review-image`, `review-video` | JWT + `review:create` | `internal/upload` | như presigned nhưng ký POST policy (giới hạn size, mime) |
| `POST /shops/me/logo/upload-url` | JWT + `shop:update` | `catalog/shop` | ký PUT loại logo shop |
| `PATCH /shops/me/logo/confirm` | như trên | `catalog/shop` | confirm + UPDATE `shops.logo_url` + audit `shop.logo_updated` |

Thứ tự lỗi giữ như Nest: guard → validate thân → shop của tôi (404 chưa có shop, 403 shop bị khoá) → luật loại file → checksum.

Quyết định:

1. **Ký SigV4 bằng thư viện chuẩn của Go** (`internal/platform/storage/s3.go`), không thêm `minio-go` vào `go.mod` (thêm dependency cần chủ dự án đồng ý). Corpus chữ ký `internal/platform/storage/testdata/ky.jsonl` sinh từ `minio-js` thật (`scripts/probe/p-s3ky.mjs`): URL PUT, POST policy và header ký khớp từng byte. Đổi sang `minio-go` sau vẫn được: phần ký nằm sau interface.
2. **`MINIO_*` không bắt buộc khi Go khởi động** (Nest bắt buộc qua Joi). Thiếu cấu hình thì 7 route này trả 500, các route khác chạy bình thường, để bật Go trên dev không phụ thuộc MinIO.
3. **Thư mục `yyyy/mm/dd` lấy theo giờ địa phương** như `getFullYear/getMonth/getDate` của Nest ⇒ TZ container Go phải trùng Nest.
4. **Replay dùng S3 giả chung cho hai phía** (`test/shadow/replaydiff/s3gia.go`): kiểm chữ ký SigV4 của mọi lời gọi (sai chữ ký ⇒ 403 và đếm), trạng thái object lưu trong bảng `zz_s3.objects` của DB phía đang chạy. Không đụng MinIO dev (quy tắc dừng 7 của SP3).
5. **UUID trong objectKey tất định khi replay**: Nest vá `crypto.randomUUID` chỉ cho `minio.service`, Go dùng `routerDeps.SinhUUID`; cả hai đếm lại từ đầu mỗi chuỗi. Chỉ ở harness, không đổi hành vi.
6. **Cron dọn file rác (`file-garbage-collector`) không port** ở lát này: Nest vẫn chạy cron trên cùng DB.
7. Không sửa lỗi Nest: NB-085…NB-088.

Bằng chứng: `go test ./internal/platform/storage ./internal/upload ./internal/catalog/shop`, `TestHopDongRouteGuard_KhopNest`; `RUN_REPLAYDIFF=1 go test ./cmd/api -run TestReplaydiff_3d2`: 184 biến thể một bước (`scripts/probe/sinh-muc-3d2.mjs`) + 14 chuỗi, 990 cặp (mỗi route 110–250), 0 diff, dấu bảng `8c6a3ca74113a9fe`, S3 giả 0 lần sai chữ ký. `TestReplaydiff_3c` chạy lại sau khi thêm route logo: 0 diff.

Cắt trên dev (việc của người vận hành, cần MinIO dev): đặt `MINIO_*` cho Go giống Nest, TZ trùng Nest; rồi presigned → confirm → DELETE → review-image/video → logo, mỗi lần HUP proxy + smoke (không token ⇒ 401; thiếu CSRF ⇒ 403; sai role ⇒ 403). Smoke ghi thật lên MinIO dev cần chủ dự án cho phép.
