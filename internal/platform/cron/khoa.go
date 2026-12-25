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

// luaNha xoá khoá chỉ khi giá trị còn là token của mình.
var luaNha = goredis.NewScript(`if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end return 0`)

// KhoaRedisToken thử giữ khoá key bằng `SET key token EX ttl NX`, như
// payment-expiry.service.ts của Nest. ok false ⇒ bên khác đang giữ, bỏ nhịp.
// nha chỉ xoá khoá còn mang token: nhịp chạy quá ttl không xoá nhầm khoá mà bên
// khác vừa giữ. ttl phải là số giây nguyên (xem KhoaRedis).
func KhoaRedisToken(ctx context.Context, rdb *goredis.Client, key, token string, ttl time.Duration) (nha func(context.Context) error, ok bool, err error) {
	ok, err = rdb.SetNX(ctx, key, token, ttl).Result()
	return func(ctx context.Context) error { return luaNha.Run(ctx, rdb, []string{key}, token).Err() }, ok, err
}
