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
	"time"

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

// hanThu: hạn rộng (mặc định ngoài production) cho các test không thử hạn.
var hanThu = pg.HanTxTheoEnv("test")

// thanJSON: thân hợp lệ cho test không xét thân (delivery thật luôn có
// content; thân rỗng ⇒ NackRequeue, xem TestXuLy_ThanRong_NackRequeue).
var thanJSON = []byte(`{}`)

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

	if kq := XuLy(context.Background(), pool, c, m, hanThu, logIm()); kq != Ack {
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
	if kq := XuLy(context.Background(), pool, c, m, hanThu, logIm()); kq != Ack {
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
	m := TinNhanDen{Body: thanJSON, MessageID: "e1"}

	if kq := XuLy(context.Background(), pool, c, m, hanThu, logIm()); kq != Ack {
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
	if kq := XuLy(context.Background(), pool, c, TinNhanDen{Body: thanJSON, MessageID: "e1"}, hanThu, logIm()); kq != Ack || *n != 1 {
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

	if kq := XuLy(ctx, pool, c, TinNhanDen{Body: thanJSON, MessageID: "e1"}, hanThu, log); kq != Nack {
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

// Handler nuốt lỗi SQL rồi trả nil (handler campaign của product-view nuốt lỗi
// từng sản phẩm): tx đã hỏng nên COMMIT thành ROLLBACK phía server. Prisma
// 7.10 không coi đó là lỗi ⇒ dispatch trả undefined ⇒ Ack, mọi thứ trong tx
// (kể cả dòng khử trùng) mất — đo trên Nest bằng replay worker-product-view
// (biến thể campaign-*-loi-giua). Port nguyên: Ack, log warning.
func TestXuLy_CommitThanhRollback_Ack(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE public.inbox_thu (x int)`); err != nil {
		t.Fatal(err)
	}
	c, n := demHandler(func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO public.inbox_thu (x) VALUES (1)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1/0`); err == nil {
			t.Error("SELECT 1/0 không lỗi")
		}
		return nil // nuốt lỗi như try/catch của Nest
	})
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	if kq := XuLy(ctx, pool, c, TinNhanDen{Body: thanJSON, MessageID: "e1"}, hanThu, log); kq != Ack {
		t.Fatalf("KetQua = %v, muốn Ack (COMMIT → ROLLBACK, Prisma không ném)", kq)
	}
	if *n != 1 {
		t.Fatalf("handler chạy %d lần, muốn 1", *n)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM public.inbox_thu`); got != 0 {
		t.Fatalf("inbox_thu có %d dòng, muốn 0 (tx đã rollback)", got)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events`); got != 0 {
		t.Fatalf("processed_events có %d dòng, muốn 0 (tx đã rollback)", got)
	}
	if !strings.Contains(buf.String(), "level=WARN") {
		t.Fatalf("không log warning khi COMMIT thành ROLLBACK: %s", buf.String())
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
		if kq := XuLy(context.Background(), pool, c, TinNhanDen{Body: []byte(`{}`)}, hanThu, log); kq != Ack {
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

// taoBangThu tạo bảng nghiệp vụ giả để kiểm rollback việc ghi của handler.
func taoBangThu(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `CREATE TABLE public.inbox_thu (x int)`); err != nil {
		t.Fatal(err)
	}
}

// Review fix 1: panic trong handler ⇒ rollback + Nack + log error, không sập
// tiến trình (dispatch của Nest bắt mọi exception, base-consumer.ts:112-121).
func TestXuLy_HandlerPanic_RollbackNack(t *testing.T) {
	pool := poolTrang(t)
	taoBangThu(t, pool)
	c, n := demHandler(func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO public.inbox_thu (x) VALUES (1)`); err != nil {
			return err
		}
		panic("handler nổ")
	})
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	if kq := XuLy(context.Background(), pool, c, TinNhanDen{Body: thanJSON, MessageID: "e1"}, hanThu, log); kq != Nack {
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
	if !strings.Contains(buf.String(), "level=ERROR") || !strings.Contains(buf.String(), "handler nổ") {
		t.Fatalf("thiếu log error nêu panic: %s", buf.String())
	}
	// Kết nối về pool sạch: message sau vẫn xử lý được.
	c2, n2 := demHandler(nil)
	if kq := XuLy(context.Background(), pool, c2, TinNhanDen{Body: thanJSON, MessageID: "e2"}, hanThu, logIm()); kq != Ack || *n2 != 1 {
		t.Fatalf("message sau panic: KetQua = %v, handler %d lần; muốn Ack, 1", kq, *n2)
	}
}

// Review fix 1: Consumer thiếu Handler ⇒ Nack, không ghi dòng khử trùng.
func TestXuLy_HandlerNil_Nack(t *testing.T) {
	pool := poolTrang(t)
	c := Consumer{TenNest: "review.aggregation"}
	if kq := XuLy(context.Background(), pool, c, TinNhanDen{Body: thanJSON, MessageID: "e1"}, hanThu, logIm()); kq != Nack {
		t.Fatalf("KetQua = %v, muốn Nack", kq)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events`); got != 0 {
		t.Fatalf("processed_events có %d dòng, muốn 0", got)
	}
}

// Review fix 2: handler chạy quá HanTx.Tong ⇒ lỗi (Prisma P2028) ⇒ rollback,
// Nack; không dòng khử trùng, không việc ghi nghiệp vụ nào còn lại.
func TestXuLy_QuaHanTx_RollbackNack(t *testing.T) {
	pool := poolTrang(t)
	taoBangThu(t, pool)
	c, n := demHandler(func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO public.inbox_thu (x) VALUES (1)`); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond) // quá Tong, handler không nhìn ctx
		return nil
	})
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	han := pg.HanTx{Cho: time.Second, Tong: 50 * time.Millisecond}

	if kq := XuLy(context.Background(), pool, c, TinNhanDen{Body: thanJSON, MessageID: "e1"}, han, log); kq != Nack {
		t.Fatalf("KetQua = %v, muốn Nack", kq)
	}
	if *n != 1 {
		t.Fatalf("handler chạy %d lần, muốn 1", *n)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM public.inbox_thu`); got != 0 {
		t.Fatalf("inbox_thu có %d dòng sau quá hạn, muốn 0", got)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events`); got != 0 {
		t.Fatalf("processed_events có %d dòng sau quá hạn, muốn 0", got)
	}
	if !strings.Contains(buf.String(), "level=ERROR") {
		t.Fatalf("không log error khi quá hạn: %s", buf.String())
	}
}

// Ruling R-9: golevelup 9.1.2 chạy JSON.parse trên content (Buffer, kể cả
// rỗng) trước handler; ném ⇒ errorHandler mặc định REQUEUE ⇒ nack requeue,
// handler không chạy, không dòng khử trùng.
func kiemThanHong(t *testing.T, than []byte) {
	t.Helper()
	pool := poolTrang(t)
	c, n := demHandler(nil)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	if kq := XuLy(context.Background(), pool, c, TinNhanDen{Body: than, MessageID: "e1"}, hanThu, log); kq != NackRequeue {
		t.Fatalf("KetQua = %v, muốn NackRequeue", kq)
	}
	if *n != 0 {
		t.Fatalf("handler chạy %d lần, muốn 0", *n)
	}
	if got := demDong(t, pool, `SELECT count(*) FROM platform.processed_events`); got != 0 {
		t.Fatalf("processed_events có %d dòng, muốn 0", got)
	}
	if !strings.Contains(buf.String(), "level=ERROR") || !strings.Contains(buf.String(), "review.aggregation") {
		t.Fatalf("thiếu log error nêu consumer: %s", buf.String())
	}
}

func TestXuLy_ThanRong_NackRequeue(t *testing.T) {
	kiemThanHong(t, nil)
	kiemThanHong(t, []byte{})
}

func TestXuLy_ThanKhongPhaiJSON_NackRequeue(t *testing.T) {
	kiemThanHong(t, []byte(`khong phai json`))
	kiemThanHong(t, []byte(`{"a":1`))
}

// HandlerSau: phần "sau" chạy đúng một lần, SAU khi COMMIT xong và trước Ack; handler
// lỗi, tin trùng hay COMMIT thành ROLLBACK thì không chạy; nó panic thì vẫn Ack.
func TestXuLy_SauCommit(t *testing.T) {
	pool := poolTrang(t)
	taoBangThu(t, pool)
	ctx := context.Background()
	var nhat bytes.Buffer
	log := slog.New(slog.NewTextHandler(&nhat, nil))
	lan, thayDong := 0, 0
	c := func(loi error, hong, no bool) Consumer {
		return Consumer{TenNest: "stock-reservation", HandlerSau: func(ctx context.Context, tx pgx.Tx, _ []byte) (func(context.Context), error) {
			if _, err := tx.Exec(ctx, `INSERT INTO public.inbox_thu VALUES (1)`); err != nil {
				return nil, err
			}
			if hong {
				_, _ = tx.Exec(ctx, `SELECT 1/0`)
			}
			return func(ctx context.Context) {
				lan++
				thayDong = demDong(t, pool, `SELECT count(*) FROM public.inbox_thu`) // pool khác tx: chỉ thấy khi đã COMMIT
				if no {
					panic("sau commit nổ")
				}
			}, loi
		}}
	}
	chay := func(id string, c Consumer) KetQua {
		return XuLy(ctx, pool, c, TinNhanDen{Body: thanJSON, MessageID: id}, hanThu, log)
	}
	if kq := chay("s1", c(nil, false, false)); kq != Ack || lan != 1 || thayDong != 1 {
		t.Fatalf("lần đầu: %v, sau chạy %d lần, thấy %d dòng", kq, lan, thayDong)
	}
	if kq := chay("s1", c(nil, false, false)); kq != Ack || lan != 1 {
		t.Errorf("tin trùng: %v, sau chạy tổng %d lần", kq, lan)
	}
	if kq := chay("s2", c(errors.New("hỏng"), false, false)); kq != Nack || lan != 1 {
		t.Errorf("handler lỗi: %v, sau chạy tổng %d lần", kq, lan)
	}
	if kq := chay("s3", c(nil, true, false)); kq != Ack || lan != 1 {
		t.Errorf("COMMIT thành ROLLBACK: %v, sau chạy tổng %d lần", kq, lan)
	}
	if kq := chay("s4", c(nil, false, true)); kq != Ack || lan != 2 {
		t.Errorf("sau panic: %v, sau chạy tổng %d lần", kq, lan)
	}
	if !strings.Contains(nhat.String(), msgSauCommitPanic) {
		t.Errorf("panic sau COMMIT phải có log:\n%s", nhat.String())
	}
}

// HandlerTin nhận EventID và routing key của tin; sau của nó theo cùng luật với
// HandlerSau. Tin không có event id thì EventID rỗng, handler vẫn chạy.
func TestXuLy_HandlerTin(t *testing.T) {
	pool := poolTrang(t)
	taoBangThu(t, pool)
	ctx := context.Background()
	var nhan []Tin
	lan, thayDong := 0, 0
	c := Consumer{TenNest: "notification-dispatch", HandlerTin: func(ctx context.Context, tx pgx.Tx, tin Tin) (func(context.Context), error) {
		nhan = append(nhan, tin)
		if _, err := tx.Exec(ctx, `INSERT INTO public.inbox_thu VALUES (1)`); err != nil {
			return nil, err
		}
		var loi error
		if tin.RoutingKey == "hong" {
			loi = errors.New("hỏng")
		}
		return func(context.Context) {
			lan++
			thayDong = demDong(t, pool, `SELECT count(*) FROM public.inbox_thu`)
		}, loi
	}}
	if kq := XuLy(ctx, pool, c, TinNhanDen{Body: []byte(`{"a":1}`), MessageID: "t1", RoutingKey: "order.paid"}, hanThu, logIm()); kq != Ack {
		t.Fatalf("lần đầu %v, muốn Ack", kq)
	}
	if len(nhan) != 1 || nhan[0].EventID != "t1" || nhan[0].RoutingKey != "order.paid" || string(nhan[0].Body) != `{"a":1}` {
		t.Fatalf("handler nhận %+v", nhan)
	}
	if lan != 1 || thayDong != 1 {
		t.Errorf("sau chạy %d lần, thấy %d dòng; muốn 1, 1", lan, thayDong)
	}
	if kq := XuLy(ctx, pool, c, TinNhanDen{Body: thanJSON, MessageID: "t1", RoutingKey: "order.paid"}, hanThu, logIm()); kq != Ack || len(nhan) != 1 || lan != 1 {
		t.Errorf("tin trùng: %v, handler %d lần, sau %d lần", kq, len(nhan), lan)
	}
	if kq := XuLy(ctx, pool, c, TinNhanDen{Body: thanJSON, MessageID: "t2", RoutingKey: "hong"}, hanThu, logIm()); kq != Nack || lan != 1 {
		t.Errorf("handler lỗi: %v, sau chạy tổng %d lần", kq, lan)
	}
	if kq := XuLy(ctx, pool, c, TinNhanDen{Body: thanJSON, RoutingKey: "order.paid"}, hanThu, logIm()); kq != Ack || len(nhan) != 3 || nhan[2].EventID != "" {
		t.Errorf("tin không event id: %v, handler nhận %+v", kq, nhan)
	}
}
