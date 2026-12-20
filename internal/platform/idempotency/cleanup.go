package idempotency

// Idempotency cleanup: port IdempotencyCleanupService của Nest 475ac71
// (idempotency/idempotency-cleanup.service.ts; spec SP4 §4.2). Mỗi giờ một
// nhịp (worker "idempotency-cleanup") theo khung cron.DonDepCoKhoa với khoá
// advisory hashtext('idempotency-cleanup-cron'): xoá các key có
// expires_at < NOW() (giờ của database, như câu Nest).

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// donDep: khoá là ADVISORY_LOCK_KEY, các chuỗi log giống Nest.
var donDep = cron.DonDepCoKhoa{
	Ten:  worker.IdempotencyCleanup,
	Khoa: "idempotency-cleanup-cron",
	Xoa: func(ctx context.Context, t pgx.Tx) (int64, error) {
		return platformdb.New(t).XoaKeyHetHan(ctx)
	},
	LogBoQua: "Idempotency cleanup skipped: another pod is running",
	LogDaXoa: "Idempotency cleanup: deleted %d expired rows",
	LogLoi:   "Idempotency cleanup failed",
}

// DonDep chạy một nhịp idempotency-cleanup: số dòng đã xoá (0 khi bên khác
// đang giữ khoá). Tx, hạn h và lỗi: xem cron.DonDepCoKhoa.Chay.
func DonDep(ctx context.Context, pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) (int64, error) {
	return donDep.Chay(ctx, pool, h, log)
}

// JobDonDep là cron mỗi giờ của idempotency-cleanup (cron.DonDepCoKhoa.Job).
func JobDonDep(pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) cron.Job {
	return donDep.Job(pool, h, log)
}
