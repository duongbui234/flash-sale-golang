// internal/trading/payment/hethan.go
//
// Port PaymentExpiryService và PaymentService.expireSinglePayment (Nest
// 3ed244e): cron mỗi phút đóng payment PENDING quá hạn.
package payment

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
)

const (
	khoaHetHan  = "cron:payment-expire" // cùng khoá với Nest: hai bên loại trừ nhau
	hanTxHetHan = 8 * time.Second
	nguoiHetHan = "PAYMENT_EXPIRY_CRON"
)

// DepsHetHan: PhutHan là PAYMENT_TIMEOUT_MINUTES (chỉ vào lý do), LoToiDa và
// GiuKhoa là PAYMENT_EXPIRY_BATCH_SIZE và _LOCK_TTL_SECONDS.
type DepsHetHan struct {
	DB      *pgxpool.Pool
	Redis   *goredis.Client
	Env     string
	Chuyen  *order.Chuyen
	Now     func() time.Time // nil ⇒ clock.NowUTC
	Logger  *slog.Logger     // nil ⇒ slog.Default()
	PhutHan int
	LoToiDa int
	GiuKhoa time.Duration
}

type HetHan struct {
	d     DepsHetHan
	q     *tradingdb.Queries
	han   pg.HanTx
	token string // giá trị khoá Redis, cố định theo tiến trình
}

func NewHetHan(d DepsHetHan) *HetHan {
	if d.Now == nil {
		d.Now = clock.NowUTC
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	return &HetHan{d: d, q: tradingdb.New(d.DB), token: uuid.NewString(), han: pg.HanTx{Cho: pg.HanTxTheoEnv(d.Env).Cho, Tong: hanTxHetHan}}
}

// Job là @Cron(EVERY_MINUTE).
func (h *HetHan) Job() cron.Job {
	return cron.Job{Ten: worker.PaymentExpiry, BieuThuc: "0 * * * * *", Chay: func(ctx context.Context) {
		if _, err := h.MotNhip(ctx); err != nil {
			h.d.Logger.ErrorContext(ctx, "Payment expiry: không lấy được khoá", slog.Any("err", err))
		}
	}}
}

// MotNhip đóng một lô payment quá hạn, cũ trước, và trả số đã đóng. Mỗi payment
// một transaction: cái hỏng chỉ cảnh báo, nhịp sau thử lại. Lỗi trả về chỉ khi
// không hỏi được khoá Redis.
func (h *HetHan) MotNhip(ctx context.Context) (int, error) {
	nha, ok, err := cron.KhoaRedisToken(ctx, h.d.Redis, khoaHetHan, h.token, h.d.GiuKhoa)
	if err != nil {
		return 0, err
	}
	if !ok {
		h.d.Logger.DebugContext(ctx, "Lock held by another instance, skip tick")
		return 0, nil
	}
	defer func() {
		if err := nha(ctx); err != nil {
			h.d.Logger.WarnContext(ctx, "Failed to release lock", slog.Any("err", err))
		}
	}()
	ds, err := h.q.PaymentQuaHan(ctx, tradingdb.PaymentQuaHanParams{Luc: h.luc(), Lay: int32(h.d.LoToiDa)}) //nolint:gosec // config chặn 1..1000
	if err != nil {
		h.d.Logger.ErrorContext(ctx, "Expiry batch crashed", slog.Any("err", err))
		return 0, nil
	}
	n := 0
	for _, p := range ds {
		if err := h.dong(ctx, p); err != nil {
			h.d.Logger.WarnContext(ctx, "Skip payment", slog.String("paymentId", p.ID.String()), slog.Any("err", err))
			continue
		}
		n++
	}
	if n > 0 {
		h.d.Logger.InfoContext(ctx, "Expired payments", slog.Int("count", n))
	}
	return n, nil
}

// dong chuyển payment sang EXPIRED và huỷ các đơn còn PENDING của nhóm. Khoá
// payment trước, đơn sau, cùng thứ tự với webhook.
func (h *HetHan) dong(ctx context.Context, p tradingdb.PaymentQuaHanRow) error {
	meta := jsbody.TaoObject([]string{"paymentId", "expiredAt"},
		[]jsbody.Value{jsbody.Chuoi(p.ID.String()), jsbody.Chuoi(httpx.ChuoiISO(p.ExpiredAt))}).JSON()
	return trongTx(ctx, h.d.DB, h.han, h.d.Logger, func(ctx context.Context, tx pgx.Tx) error {
		q := tradingdb.New(tx)
		n, err := q.HetHanPayment(ctx, tradingdb.HetHanPaymentParams{ID: p.ID, Version: p.Version, Luc: h.luc()})
		if err != nil {
			return err
		}
		if n == 0 {
			return errThuaCapNhat
		}
		dons, err := q.DonChoCuaNhom(ctx, p.GroupID)
		if err != nil {
			return err
		}
		for _, id := range dons {
			if err := h.d.Chuyen.TrongTx(ctx, tx, order.YeuCauChuyen{DonID: id, Sang: donDaHuy, NguoiDoi: nguoiHetHan,
				LyDo: fmt.Sprintf("Payment timeout %d phút", h.d.PhutHan), Metadata: meta}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (h *HetHan) luc() time.Time { return h.d.Now().UTC().Truncate(time.Millisecond) }
