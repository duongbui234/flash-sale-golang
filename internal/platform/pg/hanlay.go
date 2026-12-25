package pg

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// hanLay đặt hạn cho mọi lần lấy kết nối từ pool, như connectionTimeoutMillis
// của Nest. Hạn chỉ bọc bước lấy; câu SQL sau đó chạy dưới ctx của bên gọi. Cần
// nó vì route ghi chạy dưới ctx không huỷ (guard.KhongHuyCtx): thiếu hạn thì
// request của khách đã bỏ đi vẫn xếp hàng chờ pool cạn mãi.
//
// pgxpool nhận nó qua ConnConfig.Tracer vì AcquireTracer là chỗ duy nhất đổi
// được ctx của riêng bước lấy. TraceQuery* không làm gì.
type hanLay struct{ han time.Duration }

var (
	_ pgx.QueryTracer       = hanLay{}
	_ pgxpool.AcquireTracer = hanLay{}
)

type khoaHuyLay struct{}

func (h hanLay) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	ctx, huy := context.WithTimeout(ctx, h.han)
	return context.WithValue(ctx, khoaHuyLay{}, huy)
}

func (hanLay) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireEndData) {
	if huy, ok := ctx.Value(khoaHuyLay{}).(context.CancelFunc); ok {
		huy()
	}
}

func (hanLay) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (hanLay) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
