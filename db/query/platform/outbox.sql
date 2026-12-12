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
