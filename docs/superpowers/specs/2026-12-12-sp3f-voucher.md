# Phiếu module 3f — voucher (15 route)

Ngày 2026-12-12. Quy trình: `2026-12-12-sp3-quy-trinh-nhanh.md`, làm kỹ vì lát chạm quyền sở hữu (shop của người bán) và tiền (giá trị giảm, lượt dùng). Oracle Nest: `e250ac0` (`modules/voucher/*.controller.ts`, `voucher.service.ts`, `voucher.repository.ts`, `dto/*.dto.ts`). Go: `internal/marketing/voucher`, câu SQL `db/query/marketing/voucher.sql` (sqlc) + `store_dynamic.go` (squirrel cho danh sách có lọc).

## Route

| Route | Guard / quyền | Ghi chú |
|---|---|---|
| `GET /vouchers` | JWT | coupon đang hiệu lực (campaign bật, trong hạn), lọc `kind`, `shopId`; keyset `(created_at, id)`; kèm `campaign {name, endDate}` |
| `GET /vouchers/my` | JWT + `voucher:read` | ví của user, lọc `status` |
| `GET /vouchers/:code` | JWT | tìm theo mã thô (đã giải %), chưa xoá |
| `POST /vouchers/claim` | JWT + CSRF + `voucher:claim` | 404 → 409 tắt → 410 hết hạn → 409 hết lượt → 409 đã nhận; `expiresAt = min(hết campaign, now + 30 ngày)` |
| `GET /shops/:id/vouchers` | JWT | coupon đang bật của shop |
| `GET/POST /dashboard/vouchers` | JWT + CSRF + `voucher:read` / `voucher:create:shop` | người bán không có shop ⇒ list rỗng, tạo ⇒ 403 `Chưa có shop` |
| `PATCH/DELETE /dashboard/vouchers/:id`, `GET …/:id/stats` | `voucher:manage:shop` | chỉ chủ shop; chỉ gia hạn `endDate`; không giảm `usageLimit` khi đã có lượt dùng |
| `GET/POST /admin/vouchers`, `PATCH/DELETE /admin/vouchers/:id`, `GET …/:id/audit` | quyền ADMIN | admin sửa không kiểm gia hạn; audit = 100 dòng `payment_discounts` |

## Quyết định (chọn mặc định an toàn, không hỏi lại)

1. **Ngày `@IsDateString` + `new Date()` port đúng V8** (`jsquery.NgayJS`, `iso8601.go`): ngày không có múi giờ đọc theo TZ của tiến trình. Go nhận `Deps.Loc`, nên **Go phải chạy cùng TZ với Nest** khi cắt.
2. **Tạo voucher không bọc transaction** như Nest: campaign được ghi rồi coupon mới ghi; coupon lỗi (mã trùng, số tràn) ⇒ 500 và campaign mồ côi ở lại (NB-096).
3. **Sửa:** `usageLimit`/`isActive` = `null` ⇒ 500 SAU khi đã đổi `end_date` của campaign (NB-097); thân chỉ có `endDate` thì không UPDATE coupon (Prisma không ghi khi data rỗng, `updated_at` giữ nguyên).
4. **Admin xoá id không có ⇒ 500** (P2025, NB-098), giữ như Nest.
5. Tham số path của `/shops/:id/vouchers` lấy `{id}` thô; năm ngoài 0000–9999 in dạng ISO mở rộng (`+275760-…`) như `Date.toISOString`.
6. Thêm `httpx.ErrGone` (410) cho claim voucher hết hạn.
7. Câu động dùng hạn `pg.TimeoutTruyVanDong` (ID-015 sẵn có), không thêm sai khác mới.
8. Không sửa lỗi Nest: NB-096…NB-100.

## Bằng chứng

- `go test ./internal/marketing/voucher ./internal/platform/jsquery` (corpus DTO 1090 ca, sinh từ class-validator thật bằng `scripts/probe/p-dto.mjs`), `TestHopDongRouteGuard_KhopNest`, test kiến trúc.
- `RUN_REPLAYDIFF=1 go test ./cmd/api -run TestReplaydiff_3f`: 416 biến thể một bước (`scripts/probe/sinh-muc-3f.mjs`: không token, token rác, CSRF, USER/SELLER/ADMIN, người bán khác, người bán không shop, mã có dấu/%/NUL, id hoa/rác, biên DTO, giá trị tràn `numeric`, ngày lạ) + 18 chuỗi (tạo rồi nhận rồi thống kê, gia hạn rồi list, xoá rồi nhận, nhận hai lần, mã trùng rồi tạo, tràn rồi tạo, admin xoá id không có rồi tạo, trang hai…). So thân, header, 4 bảng (`campaigns`, `coupons`, `voucher_wallets`, `payment_discounts`), số dòng mọi bảng, Redis. Kết quả: 0 diff, mỗi route ≥ 100 cặp.

## Cắt trên dev (việc của người vận hành)

Đọc trước (`GET /vouchers`, `/vouchers/:code`, `/shops/:id/vouchers`, `/vouchers/my`, list dashboard/admin, stats, audit), rồi ghi (`claim`, tạo, sửa, xoá). Điều kiện: container Go cùng `TZ` với Nest. Mỗi lần HUP proxy + smoke (không token ⇒ 401; thiếu CSRF ⇒ 403; USER gọi dashboard ⇒ 403). Không nhận/tạo voucher bằng tài khoản thật trên dev.
