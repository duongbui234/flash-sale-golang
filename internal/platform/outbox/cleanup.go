package outbox

// Outbox cleanup: port OutboxCleanupService của Nest 475ac71
// (outbox/outbox-cleanup.service.ts; spec SP4 §4.2). Mỗi giờ một nhịp
// (worker "outbox-cleanup") theo khung cron.DonDepCoKhoa với khoá advisory
// hashtext('outbox-cleanup-cron'): xoá event PUBLISHED có published_at quá
// 7 ngày.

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
	Ten:  worker.OutboxCleanup,
	Khoa: "outbox-cleanup-cron",
	Xoa: func(ctx context.Context, t pgx.Tx) (int64, error) {
		return platformdb.New(t).XoaSuKienCu(ctx)
	},
	LogBoQua: "Outbox cleanup skipped: another pod is running",
	LogDaXoa: "Outbox cleanup: deleted %d rows older than 7 days",
	LogLoi:   "Outbox cleanup failed",
}

// DonDep chạy một nhịp outbox-cleanup: số dòng đã xoá (0 khi bên khác đang
// giữ khoá). Tx, hạn h và lỗi: xem cron.DonDepCoKhoa.Chay.
func DonDep(ctx context.Context, pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) (int64, error) {
	return donDep.Chay(ctx, pool, h, log)
}

// JobDonDep là cron mỗi giờ của outbox-cleanup (cron.DonDepCoKhoa.Job).
func JobDonDep(pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) cron.Job {
	return donDep.Job(pool, h, log)
}
