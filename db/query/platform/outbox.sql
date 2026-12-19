-- db/query/platform/outbox.sql
-- Module platform/outbox (chủ platform.outbox_events — db/ownership.yaml).
-- Phần ghi của OutboxWriterService.writeEvent (outbox-writer.service.ts:40-58;
-- SP3 lát 3e), chạy trong tx của module gọi.

-- name: GhiSuKienOutbox :exec
-- tx.outboxEvent.create: id theo sequence; status, retry_count theo DEFAULT;
-- created_at do app gửi (Prisma tính @default(now()) phía client).
-- trace_context: Go không có OpenTelemetry nên carrier luôn rỗng ⇒ null của
-- Nest, Prisma ghi literal JSON null (jsonb 'null', không SQL NULL).
INSERT INTO platform.outbox_events (aggregate_type, aggregate_id, event_type, payload, trace_context, max_retries, created_at)
VALUES (sqlc.arg(aggregate_type), sqlc.arg(aggregate_id), sqlc.arg(event_type), sqlc.arg(payload)::jsonb,
  'null'::jsonb, sqlc.arg(max_retries), sqlc.arg(created_at));

-- ── Outbox publisher (outbox-publisher.service.ts; spec SP4 §4.1, QĐ4-8) ──
-- Ba câu dưới chạy trong MỘT tx (hạn maxWait 10 s / timeout 30 s như Nest).

-- name: ChonSuKienCho :many
-- publishPending(): lô PENDING tới hạn, giữ nguyên câu Nest (service.ts:122-132):
-- FOR UPDATE SKIP LOCKED để nhiều pod (và Nest chạy chồng) khoá tập dòng rời
-- nhau. trace_context không đọc: Go không có OpenTelemetry (ID-040).
SELECT id, aggregate_type, aggregate_id, event_type, payload, retry_count, max_retries
FROM platform.outbox_events
WHERE status = 'PENDING'
  AND (next_retry_at IS NULL OR next_retry_at <= NOW())
ORDER BY created_at
FOR UPDATE SKIP LOCKED
LIMIT 100;

-- name: DanhDauDaPhat :exec
-- Rổ 1 (QĐ4-8): MỘT câu cho mọi event publish thành công của lô. published_at
-- = NOW() cố định trong tx, nên giá trị trùng với UPDATE từng dòng của Nest.
UPDATE platform.outbox_events
SET status = 'PUBLISHED', published_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::bigint[]);

-- name: GhiThatBai :exec
-- Event publish thất bại (service.ts:150-162): retry_count mới, trạng thái
-- (FAILED khi retry_count >= max_retries) và số giây chờ (retry_count²) do
-- bên gọi tính như Nest.
UPDATE platform.outbox_events
SET retry_count = sqlc.arg(retry_count),
    status = sqlc.arg(status)::text::platform."OutboxStatus",
    next_retry_at = NOW() + (sqlc.arg(so_giay)::int || ' seconds')::interval,
    last_error = 'AMQP publish returned false'
WHERE id = sqlc.arg(id);

-- ── Outbox cleanup (outbox-cleanup.service.ts; spec SP4 §4.2) ──

-- name: XoaSuKienCu :execrows
-- Xoá event PUBLISHED quá 7 ngày (service.ts:44-46), trong tx đã giữ khoá
-- advisory hashtext('outbox-cleanup-cron').
DELETE FROM platform.outbox_events
WHERE status = 'PUBLISHED'
  AND published_at < NOW() - (7 || ' days')::interval;
