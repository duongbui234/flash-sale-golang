package idempotency

// Idempotency cleanup: port IdempotencyCleanupService của Nest 475ac71
// (idempotency/idempotency-cleanup.service.ts; spec SP4 §4.2). Mỗi giờ một
// nhịp (worker "idempotency-cleanup"): trong một tx, thử khoá advisory
// hashtext('idempotency-cleanup-cron') (hash phía server, cùng khoá với Nest
// nên Go và Nest loại trừ nhau); không được ⇒ bỏ nhịp; được ⇒ xoá các key có
// expires_at < NOW() (giờ của database, như câu Nest).

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// TenCleanup là tên worker (worker.TatCa); khoaCleanup là ADVISORY_LOCK_KEY
// của Nest.
const (
	TenCleanup  = "idempotency-cleanup"
	khoaCleanup = "idempotency-cleanup-cron"
)

// DonDep chạy một nhịp idempotency-cleanup: số dòng đã xoá (0 khi bên khác
// đang giữ khoá). Nest nuốt lỗi trong catch rồi log; Go trả lỗi cho bên gọi
// (JobDonDep log, replay đổi thành nack — phán quyết R-10).
//
// Tx mở bằng pg.BatDauTxHan với hạn h: Nest gọi prisma.$transaction không
// truyền options nên lấy transactionOptions của PrismaService — bên gọi đưa
// pg.HanTxTheoEnv(env) (production: maxWait 2 s, timeout 5 s). DELETE quá hạn
// ⇒ lỗi và rollback (Nest P2028), không xoá dòng nào.
func DonDep(ctx context.Context, pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) (int64, error) {
	if log == nil {
		log = slog.Default()
	}
	tx, err := pg.BatDauTxHan(ctx, pool, h, log)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var n int64
	khoa := true
	err = tx.Chay(ctx, func(ctx context.Context, t pgx.Tx) error {
		ok, err := cron.KhoaAdvisoryTx(ctx, t, khoaCleanup)
		if err != nil {
			return err
		}
		if !ok {
			khoa = false
			return nil
		}
		n, err = platformdb.New(t).XoaKeyHetHan(ctx)
		return err
	})
	if err != nil {
		return 0, err
	}
	if !khoa {
		log.DebugContext(ctx, "Idempotency cleanup skipped: another pod is running")
		return 0, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if n > 0 {
		log.InfoContext(ctx, fmt.Sprintf("Idempotency cleanup: deleted %d expired rows", n))
	}
	return n, nil
}

// JobDonDep là cron mỗi giờ (@Cron(EVERY_HOUR) của Nest: phút 0). Lỗi chỉ
// log ('Idempotency cleanup failed'), nhịp sau chạy tiếp.
func JobDonDep(pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) cron.Job {
	if log == nil {
		log = slog.Default()
	}
	return cron.Job{Ten: TenCleanup, BieuThuc: "0 0 * * * *", Chay: func(ctx context.Context) {
		if _, err := DonDep(ctx, pool, h, log); err != nil {
			log.ErrorContext(ctx, "Idempotency cleanup failed", slog.String("err", err.Error()))
		}
	}}
}
