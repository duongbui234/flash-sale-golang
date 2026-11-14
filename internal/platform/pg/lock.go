package pg

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// TryAdvisoryXactLock giữ hashtext() Ở PHÍA SERVER với đúng chuỗi literal mà
// NestJS dùng (outbox-cleanup.service.ts:36, idempotency-cleanup.service.ts:23).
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

// cauAdvisoryXactLock: hashtext() PHÍA SERVER với chuỗi literal (quy ước của
// nguy cơ #1, spec tổng §6.5).
const cauAdvisoryXactLock = `SELECT pg_advisory_xact_lock(hashtext($1))`

// AdvisoryXactLock CHỜ tới khi lấy được khoá advisory xact của key (khác
// TryAdvisoryXactLock: không bỏ cuộc). Tự nhả ở COMMIT/ROLLBACK; phải gọi trong
// tx và mọi câu sau đi trên CÙNG tx. Dùng cho khoá cây category (ID-038, spec
// SP3 §6.4).
func AdvisoryXactLock(ctx context.Context, tx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, key string) error {
	_, err := tx.Exec(ctx, cauAdvisoryXactLock, key)
	return err
}
