# Phiếu module 3c — shop (seller/admin) và đơn đăng ký seller

Ngày 2026-12-12. Quy trình: `2026-12-12-sp3-quy-trinh-nhanh.md`. Oracle Nest: `e250ac0` (`shop.controller.ts`, `shop.service.ts`, `shop.repository.ts`, `seller-application.*`).

## Route (11)

| Route | Guard Nest | Go | Bảng ghi | Audit |
|---|---|---|---|---|
| `POST /seller-application/apply` | JwtAuthGuard | `iam/sellerapp` | `iam.seller_applications` (insert, hay update khi đơn cũ REJECTED) | — |
| `GET /seller-application/me` | JwtAuthGuard | `iam/sellerapp` | — | — |
| `GET /seller-application/pending` | `seller_application:read` | `iam/sellerapp` | — | — |
| `PATCH /seller-application/:id/approve` | `seller_application:update` | `iam/sellerapp` | tx: đơn → APPROVED (`WHERE status='PENDING'`), INSERT `catalog.shops`, `iam.users.role = SELLER` | `seller_application.approved` |
| `PATCH /seller-application/:id/reject` | `seller_application:update` | `iam/sellerapp` | đơn → REJECTED | `seller_application.rejected` |
| `GET /shops/me` | `shop:read` | `catalog/shop` | — | — |
| `PATCH /shops/me` | `shop:update` | `catalog/shop` | `catalog.shops` (chỉ field có mặt, khác null) | `shop.updated` (luôn) |
| `PATCH /shops/me/status` | `shop:update` | `catalog/shop` | `catalog.shops.status` (0/1) | `shop.status_changed` (khi đổi) |
| `GET /shops/admin/list` | `shop:delete` | `catalog/shop` | — | — |
| `PATCH /shops/admin/:id/ban` | `shop:delete` | `catalog/shop` | status −1 | `shop.banned` |
| `PATCH /shops/admin/:id/unban` | `shop:delete` | `catalog/shop` | status 1 | `shop.unbanned` |

Route logo (`POST /shops/me/logo/presign`, `PATCH /shops/me/logo`) cần MinIO: chuyển sang lát 3d (upload/image).

Quyền ghi bảng khác context đã có sẵn trong `db/ownership.yaml`: `iam/sellerapp` INSERT `catalog.shops`, UPDATE `iam.users(role, updated_at)`.

## Quyết định đã chọn (mặc định an toàn)

1. **EventEmitter `seller_application.approved/rejected`: không port.** Trong Nest không có listener nào (`grep @OnEvent` trống ở `e250ac0`), emit không làm gì. Khi có consumer thật (thông báo, MQ) thì làm theo quy trình outbox, không phải ở lát này.
2. **Route logo hoãn sang 3d**, cùng MinIO presign của upload/image; tránh port MinIO hai lần.
3. **Audit writer dựng trước catalog** trong `cmd/api/wire.go` (`mountIAM` trả `*audit.Bo` cho `mountCatalog`). Thứ tự drain lúc tắt đổi thành audit rồi search-log (hai drain độc lập).
4. **Validate**: `SanitizePlain`/`SanitizeRich` chạy trước validate (như `@Transform`); corpus DTO tự sinh 338 ca khớp Nest (`dto_test.go` của hai module).
5. **Không sửa lỗi Nest** khi port: NB-077…NB-080 (sổ `docs/nest-bugs.md`).

## Bằng chứng

- `go test ./internal/iam/sellerapp ./internal/catalog/shop` (corpus DTO), `TestHopDongRouteGuard_KhopNest` (guard 11 route khớp metadata Nest).
- `RUN_REPLAYDIFF=1 go test ./cmd/api -run TestReplaydiff_3c`: 132 biến thể một bước (`scripts/probe/sinh-muc-3c.mjs`) + 12 chuỗi, 1157 cặp, 0 diff, dấu bảng `a833560c41e6d5ae`. So thân, header, dump `catalog.shops`, `iam.seller_applications`, `iam.users`, `platform.audit_logs`, số dòng mọi bảng, Redis.
- Hồi quy `TestReplaydiff_3b` 782 cặp 0 diff (cùng dấu `548f87d29ed2de07`) sau khi tách `auditProbe` của p-offline.

## Cắt route (việc trên dev, cần người vận hành)

Đổi `mode: go` từng route theo thứ tự đọc trước, ghi sau: `GET /seller-application/me`, `GET /seller-application/pending`, `GET /shops/admin/list`, rồi apply → reject → approve, PATCH `/shops/me`, `/shops/me/status`, ban, unban. Mỗi lần: HUP proxy, smoke (không token ⇒ 401; USER thiếu CSRF ⇒ 403 CSRF; USER thiếu quyền ⇒ 403), không gửi request ADMIN ghi lên dev.

**`GET /shops/me` tạm giữ `mode: nest`.** Rule nest so không phân biệt hoa thường (P8) đang hứng `/shops/ME` cho route "me"; rule go so phân biệt hoa thường, và proxy không cho hai rule cùng khoá. Đổi sang go thì `/shops/ME` rơi vào `GET /shops/{id}` (go) ⇒ 500 thay vì shop của seller. Cần chọn: sửa proxy cho phép rule go không phân biệt hoa thường với riêng segment tĩnh, hoặc chấp nhận và đăng ký ID mới.
