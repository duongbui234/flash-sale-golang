# Phiếu module 3e — ghi sản phẩm (7 route)

Ngày 2026-12-12. Quy trình: `2026-12-12-sp3-quy-trinh-nhanh.md`, nhưng làm kỹ vì lát chạm quyền sở hữu, đăng nhập gần đây và outbox. Oracle Nest: `e250ac0` (`product.controller.ts`, `product.service.ts`, `dto/create-product.dto.ts`, `dto/update-*.dto.ts`, `common/guards/require-recent-auth.guard.ts`, `ownership/strategies/product-ownership.strategy.ts`, `outbox/outbox-writer.service.ts`).

## Route

Mọi route: JWT toàn cục + rate limit + CSRF, rồi `JwtAuthGuard` cục bộ, `RequireRecentAuthGuard` (phiên phải có `lastAuthAt`, hoặc `createdAt`, trong 15 phút), `PoliciesGuard`, `OwnershipGuard` (trừ POST tạo). Thân qua `ValidationPipe` sau guard.

| Route | Quyền | Go | Ghi (một transaction) |
|---|---|---|---|
| `POST /products` | `product:create` | `catalog/product` | shop: SELLER ⇒ shop `status = 1` của mình (không có ⇒ 403); vai khác ⇒ `shopId` bắt buộc (400), shop phải tồn tại (404). Kiểm tên khoá `attributes` của từng SKU = tên thuộc tính (400). INSERT `products` (id uuidv7 tầng app, slug), thuộc tính + giá trị, SKU + `inventories`; outbox `product.created` ⇒ 201 |
| `PATCH /products/:id` | `product:update` | như trên | UPDATE các field có mặt + `updated_at` (thân rỗng ⇒ chỉ SELECT); outbox `product.updated` |
| `DELETE /products/:id` | `product:delete` | như trên | SKU `status = 0`, sản phẩm `deleted = 1`, `deleted_at`; outbox `product.deleted` |
| `PATCH /products/:id/restore` | `product:update` | như trên | SKU `status = 1`, `deleted = 0`; trả `[{count}, product]`; không outbox |
| `PATCH /products/:id/skus/:skuId` | `product:update` | như trên | SKU phải thuộc sản phẩm (404 `SKU không tồn tại`); UPDATE field có mặt; trả SKU + tồn kho |
| `POST /products/:id/attributes` | `product:manage-sub` | như trên | sản phẩm chưa xoá (404); INSERT thuộc tính + giá trị ⇒ 201 |
| `POST /products/:id/skus` | `product:manage-sub` | như trên | sản phẩm chưa xoá (404); khoá `attributes` = tên thuộc tính hiện có (400); INSERT SKU + tồn kho ⇒ 201 |

Chủ sở hữu (`OwnershipGuard` + `ProductOwnershipStrategy`): ADMIN bỏ qua (rồi service trả 404 `Không tìm thấy sản phẩm` khi sản phẩm không có hay đã xoá); vai khác mà không phải chủ shop của sản phẩm — kể cả sản phẩm không tồn tại — ⇒ 403 `Bạn không có quyền sở hữu tài nguyên này`. Go: `guard.Ownership(authz.TaiNguyenSanPham)` → `iam/rbac.LaChu`.

## Quyết định (chọn mặc định an toàn, không hỏi lại)

1. **uuidv7 tự viết** (`internal/platform/uuidv7`), port `v7()` của gói `uuid` 14.0.0: trạng thái `(msecs, seq)` đơn điệu cả tiến trình, khác `google/uuid.NewV7`. Không thêm dependency.
2. **Slug tự viết** (`internal/catalog/product/slug.go` + bảng `slug_bang.go` sinh từ gói `slug@11` thật mà `generateProductSlug` dùng bằng `scripts/probe/p-slug-bang.mjs`); corpus `testdata/slug.jsonl` khớp Node.
3. **Outbox ghi trong cùng transaction** như `writeEvent(tx, …)` của Nest; `trace_context` luôn `null` vì Go chưa có OpenTelemetry (ID-040).
4. **Kiểm chủ sở hữu đặt ở `iam/rbac`** (câu `ChuCuaSanPham`), guard dùng chung cho 3f/3g.
5. **Lỗi Prisma/PG ⇒ 500** như Nest (NB-090), kể cả thứ tự: lỗi ở câu INSERT nào thì các câu trước đã tiêu `nextval` của chuỗi id — Go dựng câu SQL cùng dạng nên dump bảng khớp.
6. Thân là mảng rỗng `[]` qua được whitelist; Nest đưa mảng vào Prisma ⇒ 500 khi sửa (NB-090). Go đánh dấu `jsquery.Than.LaMang()`.
7. Không sửa lỗi Nest: NB-089…NB-095.

## Bằng chứng

- `go test ./internal/platform/uuidv7 ./internal/catalog/product ./internal/platform/jsquery` (corpus DTO 1400 ca, slug, uuidv7), `TestHopDongRouteGuard_KhopNest` (thêm luật đọc phiên của `RequireRecentAuthGuard`).
- `RUN_REPLAYDIFF=1 go test ./cmd/api -run TestReplaydiff_3e`: 404 biến thể một bước (`scripts/probe/sinh-muc-3e.mjs`: không token, CSRF, USER, 13 kiểu phiên đăng nhập gần đây, SELLER/ADMIN/chủ khác/shop khoá/không shop, sản phẩm xoá, id rác/hoa/ngoặc, biên DTO, giá 0/nhỏ/tràn, int4, NUL, surrogate, SKU trùng) + 22 chuỗi (tạo rồi đọc/sửa, xoá rồi khôi phục, thêm thuộc tính rồi SKU, ADMIN tạo cho shop khác rồi chủ sửa, quá cửa sổ 15 phút giữa hai bước). So thân, header, 6 bảng (`products`, `product_attributes`, `attribute_values`, `product_skus`, `inventories`, `outbox_events`), số dòng mọi bảng, Redis. Kết quả: 2375 cặp (mỗi route ghi 160–590), 0 diff, dấu bảng `00889b968cf5ef56`.
- Harness: `MucOffline.sub/sid` để mint token cho phiên phụ trong `product-ks3e.redis.json` (hai phía nạp cùng file); `{id:N}` trong path chuỗi = `data.id` của bước N (id tầng app không biết trước); rng của uuidv7 tất định hai phía (bộ đếm về 0 mỗi lần xoá).

## Cắt trên dev (việc của người vận hành)

Thứ tự gợi ý: `PATCH /:id/skus/:skuId` → `POST /:id/attributes` → `POST /:id/skus` → `PATCH /:id` → `DELETE` → `restore` → `POST /products`. Mỗi lần HUP proxy + smoke (không token ⇒ 401; thiếu CSRF ⇒ 403; USER ⇒ 403 quyền). Không gửi request ghi bằng tài khoản thật lên dev. Outbox: publisher của Nest vẫn đọc `platform.outbox_events` nên sự kiện Go ghi được phát như cũ.
