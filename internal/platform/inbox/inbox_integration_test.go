package inbox

// Integration test trên Postgres THẬT (database trắng riêng, test/testdb), pool
// dựng bằng CHÍNH pg.New của production. Skip khi -short.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close) // chạy TRƯỚC cleanup DROP của testdb
	return pool
}

func logIm() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// demHandler tạo Consumer review.aggregation có handler đếm số lần chạy.
func demHandler(f func(ctx context.Context, tx pgx.Tx) error) (Consumer, *int) {
	n := 0
	return Consumer{
		TenNest: "review.aggregation",
		Handler: func(ctx context.Context, tx pgx.Tx, body []byte) error {
			n++
			if f != nil {
				return f(ctx, tx)
			}
			return nil
		},
	}, &n
}

func demDong(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestXuLy_LanDau_ChayHandler_Ack(t *testing.T) {
	pool := poolTrang(t)
	var gotBody []byte
	c, n := demHandler(nil)
	h := c.Handler
	c.Handler = func(ctx context.Context, tx pgx.Tx, body []byte) error {
		gotBody = body
		return h(ctx, tx, body)
	}
	m := TinNhanDen{Body: []byte(`{"a":1}`), Headers: amqp.Table{"x-event-id": "e1"}}

	if kq := XuLy(context.Background(), pool, c, m, logIm()); kq != Ack {
		t.Fatalf("KetQua = %v, muốn Ack", kq)
	}
	if *n != 1 {
		t.Fatalf("handler chạy %d lần, muốn 1", *n)
	}
	if string(gotBody) != `{"a":1}` {
		t.Fatalf("body handler nhận = %q", gotBody)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events WHERE event_id = 'e1' AND consumer = 'review.aggregation'`); got != 1 {
		t.Fatalf("processed_events có %d dòng (e1, review.aggregation), muốn 1", got)
	}
	// Gửi lại cùng event ⇒ khử trùng, handler không chạy lần hai.
	if kq := XuLy(context.Background(), pool, c, m, logIm()); kq != Ack {
		t.Fatalf("lần hai KetQua = %v, muốn Ack", kq)
	}
	if *n != 1 {
		t.Fatalf("lần hai: handler chạy tổng %d lần, muốn 1", *n)
	}
}

// Review Focus 1: dòng do Nest ghi (cùng chuỗi consumerName) chặn Go.
func TestXuLy_DongCuaNestDaCo_BoQua(t *testing.T) {
	pool := poolTrang(t)
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO platform.processed_events (event_id, consumer) VALUES ('e1', 'review.aggregation')`); err != nil {
		t.Fatal(err)
	}
	c, n := demHandler(nil)
	m := TinNhanDen{MessageID: "e1"}

	if kq := XuLy(context.Background(), pool, c, m, logIm()); kq != Ack {
		t.Fatalf("KetQua = %v, muốn Ack", kq)
	}
	if *n != 0 {
		t.Fatalf("handler chạy %d lần, muốn 0", *n)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events`); got != 1 {
		t.Fatalf("processed_events có %d dòng, muốn 1", got)
	}
}

// Khử trùng theo phạm vi consumer: cùng event_id, consumer khác vẫn chạy.
func TestXuLy_ConsumerKhac_VanChay(t *testing.T) {
	pool := poolTrang(t)
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO platform.processed_events (event_id, consumer) VALUES ('e1', 'product-view')`); err != nil {
		t.Fatal(err)
	}
	c, n := demHandler(nil)
	if kq := XuLy(context.Background(), pool, c, TinNhanDen{MessageID: "e1"}, logIm()); kq != Ack || *n != 1 {
		t.Fatalf("KetQua = %v, handler %d lần; muốn Ack, 1", kq, *n)
	}
}

func TestXuLy_HandlerLoi_RollbackNack(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE public.inbox_thu (x int)`); err != nil {
		t.Fatal(err)
	}
	c, n := demHandler(func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO public.inbox_thu (x) VALUES (1)`); err != nil {
			return err
		}
		return errors.New("lỗi nghiệp vụ")
	})
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	if kq := XuLy(ctx, pool, c, TinNhanDen{MessageID: "e1"}, log); kq != Nack {
		t.Fatalf("KetQua = %v, muốn Nack", kq)
	}
	if *n != 1 {
		t.Fatalf("handler chạy %d lần, muốn 1", *n)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM public.inbox_thu`); got != 0 {
		t.Fatalf("inbox_thu có %d dòng sau rollback, muốn 0", got)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events`); got != 0 {
		t.Fatalf("processed_events có %d dòng sau rollback, muốn 0", got)
	}
	if !strings.Contains(buf.String(), "level=ERROR") {
		t.Fatalf("không log error khi handler lỗi: %s", buf.String())
	}
}

// Review Focus 4: không x-event-id lẫn messageId ⇒ xử lý luôn, không khử
// trùng, log warning.
func TestXuLy_KhongCoEventID_XuLyKhongKhuTrung(t *testing.T) {
	pool := poolTrang(t)
	c, n := demHandler(nil)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	for i := 1; i <= 2; i++ {
		if kq := XuLy(context.Background(), pool, c, TinNhanDen{Body: []byte(`{}`)}, log); kq != Ack {
			t.Fatalf("lần %d KetQua = %v, muốn Ack", i, kq)
		}
	}
	if *n != 2 {
		t.Fatalf("handler chạy %d lần, muốn 2 (không khử trùng)", *n)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events`); got != 0 {
		t.Fatalf("processed_events có %d dòng, muốn 0", got)
	}
	if !strings.Contains(buf.String(), "level=WARN") || !strings.Contains(buf.String(), "review.aggregation") {
		t.Fatalf("thiếu warning nêu consumer: %s", buf.String())
	}
}
