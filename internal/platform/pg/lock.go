package pg

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// TryAdvisoryXactLock giữ hashtext() Ở PHÍA SERVER với đúng chuỗi literal mà
// NestJS dùng (outbox-cleanup.service.ts:35, idempotency-cleanup.service.ts:22).
//
// Tự hash bằng Go sẽ ra key khác ⇒ Go và NestJS KHÔNG loại trừ nhau ⇒ cron
// chạy đôi (spec §6.5 nguy cơ #1).
//
// Lock là XACT: tự nhả khi COMMIT/ROLLBACK, nên PHẢI gọi trong tx và mọi
// statement sau đó phải đi trên CÙNG tx đó.
func TryAdvisoryXactLock(ctx context.Context, tx pgx.Tx, key string) (bool, error) {
	var locked bool
	err := tx.QueryRow(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtext($1)) AS locked`, key).Scan(&locked)
	return locked, err
}
