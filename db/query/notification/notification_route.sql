-- db/query/notification/notification_route.sql
-- Sáu route thông báo (SP6 lát 2): port notification.service.ts và
-- notification-preference.service.ts của Nest 7919b98.

-- name: DanhSachThongBao :many
-- findMany có cursor của Prisma: bắt đầu TỪ dòng con trỏ rồi bỏ một dòng (OFFSET 1). Con trỏ
-- không tồn tại thì hai subquery ra NULL nên rỗng. Con trỏ bị điều kiện khác lọc mất thì
-- dòng bị bỏ là một dòng thật (NB-199).
SELECT n.id, n.user_id, n.type::text AS type, n.title, n.body, n.metadata, n.is_read, n.read_at, n.created_at, n.event_id
FROM platform.notifications n
WHERE n.user_id = sqlc.arg(user_id)
  AND (NOT sqlc.arg(chi_chua_doc)::bool OR NOT n.is_read)
  AND (sqlc.narg(con_tro)::uuid IS NULL
       OR (n.created_at = (SELECT c.created_at FROM platform.notifications c WHERE c.id = sqlc.narg(con_tro)::uuid) AND n.id <= sqlc.narg(con_tro)::uuid)
       OR n.created_at < (SELECT c.created_at FROM platform.notifications c WHERE c.id = sqlc.narg(con_tro)::uuid))
ORDER BY n.created_at DESC, n.id DESC
LIMIT sqlc.arg(so_dong)::int OFFSET sqlc.arg(bo)::int;

-- name: SoChuaDoc :one
SELECT count(*) FROM platform.notifications WHERE user_id = sqlc.arg(user_id) AND NOT is_read;

-- name: DocMot :execrows
UPDATE platform.notifications SET is_read = true, read_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND NOT is_read;

-- name: CoThongBao :one
SELECT EXISTS (SELECT 1 FROM platform.notifications WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id));

-- name: DocHet :execrows
UPDATE platform.notifications SET is_read = true, read_at = sqlc.arg(luc)::timestamp(3)
WHERE user_id = sqlc.arg(user_id) AND NOT is_read;

-- name: TuyChonDaDat :many
SELECT type::text AS type, channel::text AS channel, enabled FROM platform.notification_preferences WHERE user_id = sqlc.arg(user_id);

-- name: XoaTuyChon :exec
-- khoa là "TYPE:CHANNEL" của các ô về mặc định.
DELETE FROM platform.notification_preferences
WHERE user_id = sqlc.arg(user_id) AND type::text || ':' || channel::text = ANY(sqlc.arg(khoa)::text[]);

-- name: GhiTuyChon :exec
INSERT INTO platform.notification_preferences (user_id, type, channel, enabled, updated_at)
SELECT sqlc.arg(user_id), d.type::platform."NotificationType", d.channel::platform."NotificationChannel", d.enabled, sqlc.arg(luc)::timestamp(3)
FROM (SELECT unnest(sqlc.arg(loai)::text[]) AS type, unnest(sqlc.arg(kenh)::text[]) AS channel, unnest(sqlc.arg(bat)::bool[]) AS enabled) AS d
ORDER BY 2, 3
ON CONFLICT (user_id, type, channel) DO UPDATE SET enabled = EXCLUDED.enabled, updated_at = EXCLUDED.updated_at;
