-- test/testdb/seed/feature-flags-ks3b.sql — flag của khảo sát KS3b (spec SP3
-- §9.7; docs/superpowers/research/2026-11-14-sp3b-khao-sat.md "Seed thêm").
-- Nạp SAU auth-seed.sql. Idempotent: xoá sạch audit_logs và feature_flags rồi
-- nạp lại — chỉ dùng trên database thử. Gồm 5 flag DEFAULT của
-- core/feature-flags/feature-flags.defaults.ts (Go không seed chúng, spec §9.4)
-- với id cố định, và ks_a, ks_b, ks_kill.
DELETE FROM platform.audit_logs;
DELETE FROM platform.feature_flags;
INSERT INTO platform.feature_flags (id, name, description, enabled, rollout_percentage, allowed_user_ids,
    allowed_roles, client_visible, kill_switch, version, created_at, updated_at, created_by_id, updated_by_id) VALUES
 ('01900000-0000-7000-8000-0000000ffd01', 'flash_sale_kill_switch', 'Kill switch — set enabled=false khi phát hiện oversell', true, 100, '{}', '{}', false, true, 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000'),
 ('01900000-0000-7000-8000-0000000ffd02', 'new_search_algorithm', 'Elasticsearch v2 ranking (canary)', false, 0, '{}', '{}', false, false, 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000'),
 ('01900000-0000-7000-8000-0000000ffd03', 'loyalty_program', 'Loyalty cho seller (role-gated)', true, 0, '{}', '{SELLER}', true, false, 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000'),
 ('01900000-0000-7000-8000-0000000ffd04', 'enable_review_images', 'Upload ảnh review (gradual rollout)', true, 50, '{}', '{}', true, false, 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000'),
 ('01900000-0000-7000-8000-0000000ffd05', 'new_checkout_flow', 'A/B test checkout flow mới', true, 50, '{}', '{}', true, false, 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000'),
 ('01900000-0000-7000-8000-0000000ff0a1', 'ks_a', 'A', false, 0, '{}', '{}', false, false, 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000'),
 ('01900000-0000-7000-8000-0000000ff0b1', 'ks_b', NULL, true, 30, '{u1}', '{SELLER}', true, false, 3, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000'),
 ('01900000-0000-7000-8000-0000000ff0c1', 'ks_kill', 'K', true, 100, '{}', '{}', false, true, 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00', '00000000-0000-0000-0000-000000000000', '00000000-0000-0000-0000-000000000000');
