-- db/query/notification/notification_thu.sql
-- Worker notification-email (SP6 lát 2, spec §7.3). Dòng do Nest tạo có next_attempt_at
-- NULL nên không câu nào ở đây đụng tới.

-- name: NhanThu :many
-- Giữ chỗ tới giu_den và tính luôn một lần thử. Dòng đã thử đủ mà lại tới hạn là do process
-- chết ở lần cuối: sang FAILED, không gửi nữa.
WITH chon AS MATERIALIZED (
  SELECT id FROM platform.email_delivery_logs
  WHERE status = 'QUEUED' AND next_attempt_at <= sqlc.arg(luc)::timestamp(3) AND html IS NOT NULL
  ORDER BY next_attempt_at, id
  LIMIT sqlc.arg(so_dong)::int
  FOR UPDATE SKIP LOCKED
)
UPDATE platform.email_delivery_logs e SET
  status = CASE WHEN e.attempts >= sqlc.arg(toi_da)::int THEN 'FAILED' ELSE 'QUEUED' END,
  next_attempt_at = CASE WHEN e.attempts >= sqlc.arg(toi_da)::int THEN NULL ELSE sqlc.arg(giu_den)::timestamp(3) END,
  error_message = CASE WHEN e.attempts >= sqlc.arg(toi_da)::int THEN COALESCE(e.error_message, 'không rõ lần gửi cuối đã xong chưa') ELSE e.error_message END,
  attempts = LEAST(e.attempts + 1, sqlc.arg(toi_da)::int),
  updated_at = sqlc.arg(luc)::timestamp(3)
FROM chon WHERE e.id = chon.id
RETURNING e.id, e.to_email, e.subject, e.html, e.attempts, e.status;

-- name: ThuXong :exec
UPDATE platform.email_delivery_logs
SET status = 'SENT', provider_id = left(sqlc.arg(provider_id)::text, 128), html = NULL, next_attempt_at = NULL, updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id);

-- name: ThuHong :exec
-- Chỉ khi vẫn là lượt của mình: hết giờ giữ chỗ thì dòng đã thuộc lượt khác. tiep NULL ⇒ thôi.
UPDATE platform.email_delivery_logs
SET status = CASE WHEN sqlc.narg(tiep)::timestamp(3) IS NULL THEN 'FAILED' ELSE 'QUEUED' END, next_attempt_at = sqlc.narg(tiep)::timestamp(3),
    error_message = sqlc.arg(loi), updated_at = sqlc.arg(luc)::timestamp(3)
WHERE id = sqlc.arg(id) AND attempts = sqlc.arg(attempts) AND status = 'QUEUED';
