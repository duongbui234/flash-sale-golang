package cron

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// KhoaAdvisoryTx thử giữ khoá advisory xact của chuỗi ten:
// `SELECT pg_try_advisory_xact_lock(hashtext($1))`, hash PHÍA SERVER với đúng
// chuỗi literal Nest dùng ('outbox-cleanup-cron', 'idempotency-cleanup-cron';
// spec SP4 §3.3, nguy cơ #1 spec tổng §6.5) — tự hash bằng Go ra key khác và
// Go, Nest không loại trừ nhau. Khoá tự nhả ở COMMIT/ROLLBACK của tx; mọi câu
// sau phải đi trên cùng tx. false ⇒ bên khác đang giữ, bỏ nhịp.
func KhoaAdvisoryTx(ctx context.Context, tx pgx.Tx, ten string) (bool, error) {
	return pg.TryAdvisoryXactLock(ctx, tx, ten)
}

// KhoaRedis thử giữ khoá Redis key trong ttl: `SET key 1 EX ttl NX`, như
// file-garbage-collector.service.ts của Nest (`set(LOCK_KEY, '1', 'EX', 600,
// 'NX')`). false ⇒ key đã có, bỏ nhịp. Nhả khoá (Nest `del(LOCK_KEY)` trong
// finally) là việc của bên gọi. ttl phải là số giây nguyên: go-redis gửi
// `set key 1 ex <giây> nx` khi ttl chia hết cho giây, ngược lại gửi PX.
func KhoaRedis(ctx context.Context, rdb *goredis.Client, key string, ttl time.Duration) (bool, error) {
	return rdb.SetNX(ctx, key, "1", ttl).Result()
}
