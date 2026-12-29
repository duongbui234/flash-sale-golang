-- db/query/notification/notification_phanphat.sql
-- Worker notification-dispatch (SP6 lát 2, spec §7.2): một tin RabbitMQ thành dòng
-- thông báo và dòng email, chung transaction với dòng khử trùng.
-- cross-read: trading.orders (chủ: trading/order)
-- cross-read: catalog.shops (chủ: catalog/shop)
-- cross-read: iam.users (chủ: iam/auth)

-- name: DonDeBao :one
SELECT o.order_number, o.total_price::text AS total_price, o.user_id AS nguoi_mua, s.owner_id AS chu_shop, u.email
FROM trading.orders o
LEFT JOIN catalog.shops s ON s.id = o.shop_id
LEFT JOIN iam.users u ON u.id = o.user_id
WHERE o.id = sqlc.arg(id);

-- name: TuyChonCuaNhieu :many
SELECT user_id, type::text AS type, channel::text AS channel, enabled FROM platform.notification_preferences
WHERE user_id = ANY(sqlc.arg(nguoi)::uuid[]) AND type::text = ANY(sqlc.arg(loai)::text[]);

-- name: GhiThongBao :one
-- Trùng (event_id, user_id) ⇒ không ra dòng: đọc dòng cũ bằng ThongBaoCuaSuKien.
INSERT INTO platform.notifications (user_id, type, title, body, metadata, created_at, event_id)
VALUES (sqlc.arg(user_id), sqlc.arg(loai)::text::platform."NotificationType", sqlc.arg(title), sqlc.arg(body), sqlc.arg(metadata), sqlc.arg(luc)::timestamp(3), sqlc.arg(event_id))
ON CONFLICT (event_id, user_id) DO NOTHING
RETURNING id, type::text AS type, title, body, metadata, created_at;

-- name: ThongBaoCuaSuKien :one
SELECT id, type::text AS type, title, body, metadata, created_at FROM platform.notifications
WHERE event_id = sqlc.arg(event_id) AND user_id = sqlc.arg(user_id);

-- name: XepThu :exec
-- Thông báo đã có dòng email (Nest xếp rồi chết trước khi Ack) thì không xếp thêm.
INSERT INTO platform.email_delivery_logs (notification_id, to_email, subject, status, html, next_attempt_at, created_at, updated_at)
SELECT sqlc.narg(notification_id)::uuid, sqlc.arg(to_email)::text, sqlc.arg(subject)::text, 'QUEUED', sqlc.arg(html)::text,
       sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3)
WHERE NOT EXISTS (SELECT 1 FROM platform.email_delivery_logs e WHERE e.notification_id = sqlc.narg(notification_id)::uuid);
