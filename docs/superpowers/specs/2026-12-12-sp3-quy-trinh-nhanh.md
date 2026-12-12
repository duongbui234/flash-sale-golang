# SP3 — quy trình lát nhanh (từ lát 3c)

Ngày 2026-12-12. Thay quy trình khảo sát → addendum → plan → nhiều PR của lát 3a/3b cho các module CRUD còn lại của SP3 (3c–3g). Dự án chỉ port một backend NestJS có sẵn, nên Nest đang chạy là đặc tả: thay vì viết tay đặc tả rồi so, ta sinh biến thể từ code Nest và so trực tiếp với Nest thật.

## Mỗi module

1. **Phiếu module một trang** (`docs/superpowers/specs/<ngày>-sp3<x>-<module>.md`): route, guard, bảng ghi, audit, quyết định mở và lựa chọn đã chọn, NB/ID mới, các dòng `routes.yaml` cần đổi khi cắt. Không viết khảo sát hay plan riêng.
2. **Corpus DTO tự sinh**: `scripts/probe/p-dto.mjs <cấu-hình>` đọc metadata class-validator của DTO thật (dist của Nest) và sinh biến thể biên (thiếu, null, sai kiểu, dài, HTML…), kèm kết quả validate và giá trị sau `@Transform` của Nest. Test Go `dtocorpus.KiemThan` / `KiemQuery` so từng dòng: cùng qua/400, cùng byte thông điệp, cùng giá trị.
3. **Code Go** theo ADR-004 (module, handler, service, sqlc), wiring trong `cmd/api`.
4. **Replaydiff** với Nest thật: `p-offline.mjs --module <m>` dựng controller và provider THẬT của Nest trên database thử cùng seed; biến thể một bước sinh bằng script (`scripts/probe/sinh-muc-<lát>.mjs` → `test/golden/offline/<m>.muc.jsonl`), chuỗi nhiều bước trong `replaydiff.KichBan<lát>`. Cổng: mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff (so thân, header, dump bảng, số dòng mọi bảng, Redis).
5. **Một commit code** (lên master), sau đó **cắt route** bằng commit đổi `routes.yaml` khi dev sẵn sàng (HUP proxy, smoke) — bước cắt cần người có quyền trên dev.

## Bỏ so với 3a/3b

- Không golden JSON từng mục (`--ghi-golden`) cho module mới: replaydiff so trực tiếp với Nest mỗi lần chạy.
- Không chạy lại cả bộ cổng khi binary Go không đổi giữa hai lần cắt route của cùng module.
- Không khảo sát viết tay cho validate: corpus DTO sinh từ metadata thay cho bảng ca tay.

## Giữ nguyên quy trình cũ

Route chạm quyền sở hữu tài nguyên hay xác thực lại, idempotency, outbox/MQ, hay tiền (voucher, SP4 trading, SP5 flash-sale): giữ khảo sát, plan và cắt từng route như 3a/3b.

## Ghi chú hạ tầng so khớp

- `replaydiff.ChuanID009` đưa thân JSON của Go về byte `JSON.stringify` cho sai khác đã đăng ký ID-009 (`<`, `>`, `&`, U+2028/2029) trước khi so byte.
- `ChuanRedis` sắp thành viên của key kiểu set (SMEMBERS không có thứ tự).
- Oracle Nest được build từ commit đã cố định (3c: `e250ac0`, cùng bản đang chạy dev khi bắt đầu SP3), không phải HEAD repo Nest.
