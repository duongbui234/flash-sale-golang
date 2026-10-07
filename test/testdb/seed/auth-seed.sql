-- test/testdb/seed/auth-seed.sql — SINH BẰNG MÁY (lệnh ở plan SP2 lát 2a Task 11, lát 2b Task 9), KHÔNG sửa tay.
--
-- Tài khoản của DATABASE TEST cho app Nest offline (scripts/probe/p-auth-offline.mjs:
-- golden offline, authdiff) và replay Go (cmd/api/golden_auth_test.go, golden sống
-- auth của cmd/api/golden_fixture_test.go) — spec SP2 §10.7, §12.5.2, A14; hợp đồng
-- 2a §0 "Tài khoản", §2 Task 11; hợp đồng 2b §2 Task 9. Không bao giờ nạp vào DB dev.
--   user_049900@flashsale.com         USER    id 5b2c0000-0000-7000-8000-000000049900
--                                             (email 409 của golden sống auth-register-409)
--   user_049941…049970@flashsale.com  USER    id 5b2c0000-0000-7000-8000-0000000499NN
--   sp2-seller@flashsale.test         SELLER  id 5b2c0000-0000-7000-8000-000000000a02
--   sp2-admin@flashsale.test          ADMIN   id 5b2c0000-0000-7000-8000-000000000a01
-- Idempotent: nạp lại (testdb.NapSeed, hay đầu mỗi mục của app offline) đưa mọi
-- dòng về đúng giá trị dưới đây, kể cả dòng đã bị xoá hay sửa (ON CONFLICT DO
-- UPDATE). Cột password là chuỗi giữ chỗ KHÔNG phải bcrypt: app offline đặt hash
-- của một mật khẩu ngẫu nhiên lúc chạy cho tài khoản nó đăng nhập (user_049900
-- không đăng nhập: 409 chỉ xét email); không mật khẩu hay hash nào vào repo.

INSERT INTO iam.users (id, email, password, name, phone, avatar, role, status, deleted, created_at, updated_at) VALUES
  ('5b2c0000-0000-7000-8000-000000049900', 'user_049900@flashsale.com', 'khong-phai-bcrypt', 'sp2 golden 049900', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049941', 'user_049941@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049941', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049942', 'user_049942@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049942', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049943', 'user_049943@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049943', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049944', 'user_049944@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049944', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049945', 'user_049945@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049945', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049946', 'user_049946@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049946', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049947', 'user_049947@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049947', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049948', 'user_049948@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049948', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049949', 'user_049949@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049949', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049950', 'user_049950@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049950', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049951', 'user_049951@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049951', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049952', 'user_049952@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049952', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049953', 'user_049953@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049953', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049954', 'user_049954@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049954', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049955', 'user_049955@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049955', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049956', 'user_049956@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049956', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049957', 'user_049957@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049957', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049958', 'user_049958@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049958', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049959', 'user_049959@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049959', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049960', 'user_049960@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049960', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049961', 'user_049961@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049961', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049962', 'user_049962@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049962', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049963', 'user_049963@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049963', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049964', 'user_049964@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049964', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049965', 'user_049965@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049965', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049966', 'user_049966@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049966', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049967', 'user_049967@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049967', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049968', 'user_049968@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049968', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049969', 'user_049969@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049969', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000049970', 'user_049970@flashsale.com', 'khong-phai-bcrypt', 'sp2 authdiff 049970', NULL, NULL, 'USER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000000a02', 'sp2-seller@flashsale.test', 'khong-phai-bcrypt', 'sp2 seller', NULL, NULL, 'SELLER', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000'),
  ('5b2c0000-0000-7000-8000-000000000a01', 'sp2-admin@flashsale.test', 'khong-phai-bcrypt', 'sp2 admin', NULL, NULL, 'ADMIN', 1, 0, '2026-10-05 00:00:00.000', '2026-10-05 00:00:00.000')
ON CONFLICT (id) DO UPDATE SET email = EXCLUDED.email, password = EXCLUDED.password, name = EXCLUDED.name,
  phone = EXCLUDED.phone, avatar = EXCLUDED.avatar, role = EXCLUDED.role, status = EXCLUDED.status,
  deleted = EXCLUDED.deleted, created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at;
