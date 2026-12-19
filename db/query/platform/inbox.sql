-- db/query/platform/inbox.sql
-- Module platform/inbox (chủ platform.processed_events — db/ownership.yaml).
-- Port messaging/consumers/processed-event.service.ts (Nest 475ac71).

-- name: DanhDauDaXuLy :one
-- markProcessed() (processed-event.service.ts:24-30): chỉ ghi event_id và
-- consumer, processed_at theo DEFAULT của DB như Nest. KHÔNG khai conflict
-- target (spec SP4 §3.2). Không dòng nào (ErrNoRows) ⇒ (event_id, consumer)
-- đã có ⇒ đã xử lý.
INSERT INTO platform.processed_events (event_id, consumer)
VALUES (sqlc.arg(event_id), sqlc.arg(consumer))
ON CONFLICT DO NOTHING
RETURNING event_id;
