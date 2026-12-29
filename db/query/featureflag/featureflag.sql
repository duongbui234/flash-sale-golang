-- Feature flags (SP3 lát 3b, spec SP3 §9.2, §9.4): câu của
-- core/feature-flags/feature-flags.repository.ts. Cột trả về theo thứ tự
-- trường Prisma (model FeatureFlag). Số nguyên vào dạng bigint rồi PG ép int4:
-- > int32 ⇒ 22003 ⇒ 500, như lỗi kiểm Int của Prisma.

-- name: ListFlags :many
-- findMany({ orderBy: { name: 'asc' } }).
SELECT id, name, description, enabled, rollout_percentage, allowed_user_ids, allowed_roles,
       client_visible, kill_switch, version, created_at, updated_at, created_by_id, updated_by_id
FROM platform.feature_flags
ORDER BY name ASC;

-- name: GetFlagByName :one
-- findUnique({ where: { name } }).
SELECT id, name, description, enabled, rollout_percentage, allowed_user_ids, allowed_roles,
       client_visible, kill_switch, version, created_at, updated_at, created_by_id, updated_by_id
FROM platform.feature_flags
WHERE name = sqlc.arg(name)::text;

-- name: InsertFlag :one
-- create(): id do DB sinh (uuid_generate_v7()), version mặc định 1;
-- created_at = updated_at = luc (đồng hồ client như Prisma @default(now()),
-- @updatedAt); created_by_id = updated_by_id = user.
INSERT INTO platform.feature_flags (name, description, enabled, rollout_percentage, allowed_user_ids,
    allowed_roles, client_visible, kill_switch, created_at, updated_at, created_by_id, updated_by_id)
VALUES (sqlc.arg(name)::text, sqlc.narg(description)::text, sqlc.arg(enabled)::bool,
        sqlc.arg(rollout_percentage)::bigint, sqlc.arg(allowed_user_ids)::text[], sqlc.arg(allowed_roles)::text[],
        sqlc.arg(client_visible)::bool, sqlc.arg(kill_switch)::bool, sqlc.arg(luc)::timestamp,
        sqlc.arg(luc)::timestamp, sqlc.arg(user_id)::text::uuid, sqlc.arg(user_id)::text::uuid)
RETURNING id, name, description, enabled, rollout_percentage, allowed_user_ids, allowed_roles,
          client_visible, kill_switch, version, created_at, updated_at, created_by_id, updated_by_id;

-- name: UpdateFlagVersioned :execrows
-- updateMany({ where: { name, version: expectedVersion }, data: { ...patch,
-- updatedById, version: { increment: 1 } } }): cờ set_* = field có trong thân
-- (null ghi NULL — bên gọi chặn null ở cột NOT NULL trước, như Prisma).
UPDATE platform.feature_flags SET
  description        = CASE WHEN sqlc.arg(set_description)::bool    THEN sqlc.narg(description)::text      ELSE description END,
  enabled            = CASE WHEN sqlc.arg(set_enabled)::bool        THEN sqlc.narg(enabled)::bool          ELSE enabled END,
  rollout_percentage = CASE WHEN sqlc.arg(set_rollout)::bool        THEN sqlc.narg(rollout)::bigint        ELSE rollout_percentage END,
  allowed_user_ids   = CASE WHEN sqlc.arg(set_user_ids)::bool       THEN sqlc.narg(user_ids)::text[]       ELSE allowed_user_ids END,
  allowed_roles      = CASE WHEN sqlc.arg(set_roles)::bool          THEN sqlc.narg(roles)::text[]          ELSE allowed_roles END,
  client_visible     = CASE WHEN sqlc.arg(set_client_visible)::bool THEN sqlc.narg(client_visible)::bool   ELSE client_visible END,
  kill_switch        = CASE WHEN sqlc.arg(set_kill_switch)::bool    THEN sqlc.narg(kill_switch)::bool      ELSE kill_switch END,
  version            = version + 1,
  updated_by_id      = sqlc.arg(user_id)::text::uuid,
  updated_at         = sqlc.arg(luc)::timestamp
WHERE name = sqlc.arg(name)::text AND version = sqlc.arg(expected)::bigint::int4;

-- name: DeleteFlagByName :execrows
-- deleteMany({ where: { name } }).
DELETE FROM platform.feature_flags WHERE name = sqlc.arg(name)::text;

-- name: SeedFlag :exec
-- upsertSeed() lúc boot: chưa có cờ thì tạo (id do DB sinh, version 1); có rồi
-- thì chỉ đổi description và updated_at (@updatedAt), mọi thứ admin đã chỉnh ở
-- nguyên. Một câu nên nhiều process boot cùng lúc không đua nhau (Prisma cũng
-- gửi INSERT … ON CONFLICT cho upsert này).
INSERT INTO platform.feature_flags (name, description, enabled, rollout_percentage, allowed_user_ids,
    allowed_roles, client_visible, kill_switch, created_at, updated_at, created_by_id, updated_by_id)
VALUES (sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.arg(enabled)::bool,
        sqlc.arg(rollout_percentage)::bigint, sqlc.arg(allowed_user_ids)::text[], sqlc.arg(allowed_roles)::text[],
        sqlc.arg(client_visible)::bool, sqlc.arg(kill_switch)::bool, sqlc.arg(luc)::timestamp,
        sqlc.arg(luc)::timestamp, sqlc.arg(user_id)::text::uuid, sqlc.arg(user_id)::text::uuid)
ON CONFLICT (name) DO UPDATE SET description = EXCLUDED.description, updated_at = EXCLUDED.updated_at;
