-- Module trading/saga: dòng theo dõi vòng đời đơn (SagaStateRepository của Nest,
-- backend/src/modules/saga, 3ed244e). Mới có bước mở; không ai đọc bảng này ở
-- đường nghiệp vụ.

-- name: CoSaga :one
SELECT EXISTS (
  SELECT 1 FROM trading.saga_states WHERE saga_type = sqlc.arg(saga_type)::text AND aggregate_id = sqlc.arg(aggregate_id)::uuid
)::bool;

-- name: MoSaga :exec
INSERT INTO trading.saga_states (saga_type, aggregate_id, current_step, payload, status, completed_steps, compensations_run, started_at, updated_at)
VALUES (sqlc.arg(saga_type)::text, sqlc.arg(aggregate_id)::uuid, sqlc.arg(current_step)::text, sqlc.arg(payload)::jsonb, 'RUNNING', '{}', '{}',
        sqlc.arg(luc)::timestamp(3), sqlc.arg(luc)::timestamp(3));
