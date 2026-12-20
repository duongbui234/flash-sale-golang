package cron

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// DonDepCoKhoa là khung chung của các cron dọn bảng mỗi giờ có khoá advisory
// (outbox-cleanup, idempotency-cleanup; spec SP4 §4.2): trong một tx, thử khoá
// advisory hashtext(Khoa) (KhoaAdvisoryTx, hash phía server, cùng khoá với
// Nest nên Go và Nest loại trừ nhau); không được ⇒ bỏ nhịp; được ⇒ chạy Xoa
// rồi commit. Câu xoá thuộc module chủ bảng (ADR-004), khung chỉ lo tx, khoá
// và log.
type DonDepCoKhoa struct {
	Ten      string // tên worker (worker.TatCa)
	Khoa     string // ADVISORY_LOCK_KEY của Nest, vd "outbox-cleanup-cron"
	Xoa      func(ctx context.Context, t pgx.Tx) (int64, error)
	LogBoQua string // log debug khi bên khác giữ khoá
	LogDaXoa string // log info khi xoá > 0 dòng; một %d là số dòng
	LogLoi   string // log error của JobDonDep khi nhịp lỗi
}

// Chay chạy một nhịp: số dòng đã xoá (0 khi bên khác đang giữ khoá). Nest nuốt
// lỗi trong catch rồi log; Go trả lỗi cho bên gọi (Job log, replay đổi thành
// nack — phán quyết R-10).
//
// Tx mở bằng pg.BatDauTxHan với hạn h: Nest gọi prisma.$transaction không
// truyền options nên lấy transactionOptions của PrismaService — bên gọi đưa
// pg.HanTxTheoEnv(env) (production: maxWait 2 s, timeout 5 s). Câu xoá quá hạn
// ⇒ lỗi và rollback (Nest P2028), không xoá dòng nào; chờ kết nối quá h.Cho ⇒
// lỗi thay vì treo theo ctx của cron (không bao giờ huỷ).
func (d DonDepCoKhoa) Chay(ctx context.Context, pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) (int64, error) {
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
		ok, err := KhoaAdvisoryTx(ctx, t, d.Khoa)
		if err != nil {
			return err
		}
		if !ok {
			khoa = false
			return nil
		}
		n, err = d.Xoa(ctx, t)
		return err
	})
	if err != nil {
		return 0, err
	}
	if !khoa {
		log.DebugContext(ctx, d.LogBoQua)
		return 0, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if n > 0 {
		log.InfoContext(ctx, fmt.Sprintf(d.LogDaXoa, n))
	}
	return n, nil
}

// Job là cron mỗi giờ (@Cron(EVERY_HOUR) của Nest: phút 0). Lỗi chỉ log
// (LogLoi), nhịp sau chạy tiếp.
func (d DonDepCoKhoa) Job(pool *pgxpool.Pool, h pg.HanTx, log *slog.Logger) Job {
	if log == nil {
		log = slog.Default()
	}
	return Job{Ten: d.Ten, BieuThuc: "0 0 * * * *", Chay: func(ctx context.Context) {
		if _, err := d.Chay(ctx, pool, h, log); err != nil {
			log.ErrorContext(ctx, d.LogLoi, slog.String("err", err.Error()))
		}
	}}
}
