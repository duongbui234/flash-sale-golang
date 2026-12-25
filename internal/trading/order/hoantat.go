// internal/trading/order/hoantat.go
//
// Port OrderAutoCompleteService (order-auto-complete.service.ts, Nest 3ed244e):
// cron mỗi giờ hoàn tất đơn đã giao quá 7 ngày.
package order

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

const (
	khoaHoanTat    = "cron:order-auto-complete" // cùng khoá với Nest: hai bên loại trừ nhau
	giuKhoaHoanTat = 300 * time.Second
	loHoanTat      = 100
	hanKhieuNai    = 7 * 24 * time.Hour
)

// DepsHoanTat: Chuyen phải có DB, vì mỗi đơn một transaction riêng.
type DepsHoanTat struct {
	DB     *pgxpool.Pool
	Redis  *goredis.Client
	Chuyen *Chuyen
	Now    func() time.Time // nil ⇒ clock.NowUTC
	Logger *slog.Logger     // nil ⇒ slog.Default()
}

type HoanTat struct {
	d     DepsHoanTat
	q     *tradingdb.Queries
	token string // giá trị khoá Redis, cố định theo tiến trình
}

func NewHoanTat(d DepsHoanTat) *HoanTat {
	if d.Now == nil {
		d.Now = clock.NowUTC
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	return &HoanTat{d: d, q: tradingdb.New(d.DB), token: uuid.NewString()}
}

// Job là @Cron(EVERY_HOUR).
func (h *HoanTat) Job() cron.Job {
	return cron.Job{Ten: worker.OrderAutoComplete, BieuThuc: "0 0 * * * *", Chay: func(ctx context.Context) {
		if _, err := h.MotNhip(ctx); err != nil {
			h.d.Logger.ErrorContext(ctx, "Order auto-complete tick failed", slog.Any("err", err))
		}
	}}
}

// MotNhip hoàn tất tối đa một lô đơn, giao trước làm trước, và trả số đơn đã xong.
// Đơn hỏng chỉ cảnh báo, giờ sau thử lại; 100 đơn hỏng cũ nhất thì chặn mọi đơn
// sau chúng (NB-147).
func (h *HoanTat) MotNhip(ctx context.Context) (int, error) {
	nha, ok, err := cron.KhoaRedisToken(ctx, h.d.Redis, khoaHoanTat, h.token, giuKhoaHoanTat)
	if err != nil {
		return 0, err
	}
	if !ok {
		h.d.Logger.DebugContext(ctx, "Lock occupied, skip tick")
		return 0, nil
	}
	defer func() {
		if err := nha(ctx); err != nil {
			h.d.Logger.WarnContext(ctx, "Failed to release lock", slog.Any("err", err))
		}
	}()
	ids, err := h.q.DonDaGiaoQua(ctx, tradingdb.DonDaGiaoQuaParams{Moc: h.d.Now().UTC().Truncate(time.Millisecond).Add(-hanKhieuNai), Lay: loHoanTat})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if _, err := h.d.Chuyen.Chay(ctx, YeuCauChuyen{DonID: id, Sang: hoanTat, NguoiDoi: "SYSTEM", LyDo: "auto-complete-7d"}); err != nil {
			h.d.Logger.WarnContext(ctx, "Auto-complete failed", slog.String("orderId", id.String()), slog.Any("err", err))
			continue
		}
		n++
	}
	if n > 0 {
		h.d.Logger.InfoContext(ctx, "Auto-completed orders", slog.Int("count", n))
	}
	return n, nil
}
