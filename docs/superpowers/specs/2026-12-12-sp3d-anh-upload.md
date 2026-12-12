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

## 3d.2 — upload và logo shop (7 route) — CHƯA LÀM

`POST /upload/presigned`, `POST /upload/confirm`, `DELETE /upload/:id` (`upload:create`), `POST /upload/review-image`, `POST /upload/review-video` (`review:create`, POST policy), `POST /shops/me/logo/upload-url`, `PATCH /shops/me/logo/confirm`.

Quyết định đã chọn (mặc định an toàn):

1. **Ký SigV4 bằng thư viện chuẩn của Go**, không thêm `minio-go` vào `go.mod` (thêm dependency cần chủ dự án đồng ý). Nếu muốn dùng `minio-go` thì đổi được sau, phần ký nằm sau một interface.
2. **Replay dùng S3 giả** (httptest) cho cả hai phía; không đụng MinIO dev. Ghi MinIO dev là quy tắc dừng 7 của SP3 ⇒ cần chủ dự án cho phép.
3. objectKey có `randomUUID()` và ngày, chữ ký presign phụ thuộc giờ ⇒ cần chuẩn hoá khi so (khai trong harness, không đổi hành vi).
