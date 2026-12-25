// internal/trading/order/hethan.go
//
// Port OrderExpiryService (order-expiry.service.ts, Nest 3ed244e): cron mỗi phút
// huỷ đơn PENDING quá HanGiuDon. Kho không trả ở đây: consumer của Nest làm khi
// nhận order.cancelled từ outbox. Voucher thì không ai trả lượt (NB-141).
package order

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

const loHetHan = 100 // BATCH_LIMIT

// hanTxHetHan: $transaction(…, { timeout: 30_000, maxWait: 5_000 }).
var hanTxHetHan = pg.HanTx{Cho: 5 * time.Second, Tong: 30 * time.Second}

type DepsHetHan struct {
	DB     *pgxpool.Pool
	Chuyen *Chuyen
	Now    func() time.Time // nil ⇒ clock.NowUTC
	Logger *slog.Logger     // nil ⇒ slog.Default()
}

type HetHan struct{ d DepsHetHan }

func NewHetHan(d DepsHetHan) *HetHan {
	if d.Now == nil {
		d.Now = clock.NowUTC
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	return &HetHan{d: d}
}

// Job là @Cron(EVERY_MINUTE).
func (h *HetHan) Job() cron.Job {
	return cron.Job{Ten: worker.OrderExpiry, BieuThuc: "0 * * * * *", Chay: func(ctx context.Context) {
		if _, err := h.MotNhip(ctx); err != nil {
			h.d.Logger.ErrorContext(ctx, "Order expiry batch failed — will retry next tick", slog.Any("err", err))
		}
	}}
}

// MotNhip huỷ tối đa một lô đơn quá hạn, cũ trước, trong MỘT transaction, và trả
// số đơn đã huỷ. Một đơn hỏng thì cả lô lùi lại, nhịp sau thử lại (NB-135).
// SKIP LOCKED nên Go, Nest và webhook không chờ nhau, không huỷ một đơn hai lần.
func (h *HetHan) MotNhip(ctx context.Context) (int, error) {
	tx, err := pg.BatDauTxHan(ctx, h.d.DB, hanTxHetHan, h.d.Logger)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	n := 0
	if err := tx.Chay(ctx, func(ctx context.Context, tx pgx.Tx) error {
		ids, err := tradingdb.New(tx).DonQuaHan(ctx, tradingdb.DonQuaHanParams{
			Moc: h.d.Now().UTC().Truncate(time.Millisecond).Add(-HanGiuDon), Lay: loHetHan})
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := h.d.Chuyen.TrongTx(ctx, tx, YeuCauChuyen{DonID: id, Sang: daHuy, NguoiDoi: "SYSTEM", LyDo: "auto-cancel-timeout",
				Metadata: json.RawMessage(`{"timeoutMinutes":15,"gracePeriodSeconds":30}`)}); err != nil {
				return err
			}
		}
		n = len(ids)
		return nil
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if n > 0 {
		h.d.Logger.InfoContext(ctx, "Order expiry tick", slog.Int("cancelled", n))
	}
	return n, nil
}
