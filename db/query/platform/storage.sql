-- db/query/platform/storage.sql
-- Module platform/storage (chủ platform.file_objects, platform.file_references —
-- db/ownership.yaml). Port các câu Prisma của core/storage/minio.service.ts
-- (SP3 lát 3d.2). Mọi id nhận từ client bind dạng TEXT rồi ép ::uuid như
-- Prisma (chuỗi không phải uuid ⇒ 22P02 ⇒ 500, Nest không map). created_at,
-- deleted_at do app gửi (Prisma tính @default(now()) phía client).

-- name: GetFileObjectByChecksum :one
-- findUnique({ where: { checksum } }) (minio.service.ts:166).
SELECT id, object_key, status FROM platform.file_objects WHERE checksum = sqlc.arg(checksum);

-- name: DeleteFileObject :exec
-- Nhánh FAILED: delete({ where: { id } }).catch(() => undefined); FK
-- file_references ON DELETE CASCADE.
DELETE FROM platform.file_objects WHERE id = sqlc.arg(id);

-- name: CreateFileObject :one
-- create({ data: {...status: PENDING} }) (minio.service.ts:186). width,
-- height, ref_count theo DEFAULT; id do uuid_generate_v7().
INSERT INTO platform.file_objects (checksum, bucket, folder, object_key, original_name, mime_type, size, status, created_at)
VALUES (sqlc.arg(checksum), sqlc.arg(bucket), sqlc.arg(folder), sqlc.arg(object_key), sqlc.arg(original_name),
  sqlc.arg(mime_type), sqlc.arg(size), 'PENDING', sqlc.arg(created_at))
RETURNING id, object_key;

-- name: GetFileObject :one
-- confirmUpload: findUnique({ where: { id } }).
SELECT id, object_key, status, size, mime_type FROM platform.file_objects WHERE id = sqlc.arg(id)::text::uuid;

-- name: CreateFileReference :exec
-- fileReference.create (confirmUpload). uploaded_by là sub của JWT.
INSERT INTO platform.file_references (file_id, entity_type, entity_id, uploaded_by, created_at)
VALUES (sqlc.arg(file_id), sqlc.arg(entity_type), sqlc.arg(entity_id), sqlc.arg(uploaded_by)::text::uuid, sqlc.arg(created_at));

-- name: IncFileObjectRef :one
-- Nhánh COMPLETED: update({ data: { refCount: { increment: 1 } } }).
UPDATE platform.file_objects SET ref_count = ref_count + 1 WHERE id = sqlc.arg(id) RETURNING id, object_key;

-- name: CompleteFileObject :one
-- Nhánh PENDING: status COMPLETED, refCount + 1.
UPDATE platform.file_objects SET status = 'COMPLETED', ref_count = ref_count + 1 WHERE id = sqlc.arg(id)
RETURNING id, object_key;

-- name: MarkFileObjectFailed :exec
-- update({ data: { status: FAILED } }).catch(() => undefined).
UPDATE platform.file_objects SET status = 'FAILED' WHERE id = sqlc.arg(id);

-- name: GetFileReference :one
-- deleteFileReference: findUnique({ where: { id: referenceId } }).
SELECT id, file_id, deleted FROM platform.file_references WHERE id = sqlc.arg(id)::text::uuid;

-- name: SoftDeleteFileReference :one
UPDATE platform.file_references SET deleted = 1, deleted_by = sqlc.arg(deleted_by)::text::uuid, deleted_at = sqlc.arg(deleted_at)
WHERE id = sqlc.arg(id) RETURNING id;

-- name: DecFileObjectRef :one
UPDATE platform.file_objects SET ref_count = ref_count - 1 WHERE id = sqlc.arg(id) RETURNING id, ref_count, object_key;
