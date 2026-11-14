package pg

// Integration của TxHan (ID-035, spec SP3 §6; plan sp3a Task 4) trên database
// thử riêng.

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// demCau đếm câu SQL đi qua pool (pgx.QueryTracer).
type demCau struct{ n atomic.Int64 }

func (d *demCau) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	d.n.Add(1)
	return ctx
}
func (d *demCau) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func poolNho(t *testing.T, max int32, tr pgx.QueryTracer) (*pgxpool.Pool, *testdb.DB) {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	cfg, err := pgxpool.ParseConfig(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = max
	cfg.ConnConfig.Tracer = tr
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p, db
}

// Pool cạn: Acquire quá Cho ⇒ lỗi, không câu SQL nào (không BEGIN).
func TestTxHan_PoolCan_QuaHanCho(t *testing.T) {
	d := &demCau{}
	p, _ := poolNho(t, 1, d)
	ctx := context.Background()
	giu, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer giu.Release()
	d.n.Store(0)
	bd := time.Now()
	_, err = BatDauTxHan(ctx, p, HanTx{Cho: 200 * time.Millisecond, Tong: time.Second}, slog.Default())
	if err == nil {
		t.Fatal("muốn lỗi khi pool cạn")
	}
	if dt := time.Since(bd); dt < 150*time.Millisecond || dt > time.Second {
		t.Errorf("chờ %v, muốn ≈ 200 ms", dt)
	}
	if n := d.n.Load(); n != 0 {
		t.Errorf("%d câu SQL đã gửi, muốn 0", n)
	}
}

// Quá Tong: ROLLBACK và trả kết nối ngay ở hạn (không kết nối idle in
// transaction), câu kế ⇒ ErrTxHetHan, Commit ⇒ ErrTxHetHan.
func TestTxHan_HetHan_RollbackVaTraKetNoi(t *testing.T) {
	p, db := poolNho(t, 2, nil)
	ctx := context.Background()
	tx, err := BatDauTxHan(ctx, p, HanTx{Cho: time.Second, Tong: 150 * time.Millisecond}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Chay(ctx, func(cc context.Context, c pgx.Tx) error {
		_, err := c.Exec(cc, "CREATE TEMP TABLE thu_txhan (x int)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	var n int
	if err := db.Conn.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND state LIKE 'idle in transaction%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d kết nối idle in transaction sau hạn", n)
	}
	goi := false
	if err := tx.Chay(ctx, func(context.Context, pgx.Tx) error { goi = true; return nil }); !errors.Is(err, ErrTxHetHan) || goi {
		t.Errorf("Chay sau hạn = %v, gọi f = %v", err, goi)
	}
	if err := tx.Commit(ctx); !errors.Is(err, ErrTxHetHan) {
		t.Errorf("Commit sau hạn = %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Errorf("Rollback sau hạn = %v, muốn nil (idempotent)", err)
	}
	if s := p.Stat(); s.AcquiredConns() != 0 {
		t.Errorf("còn %d kết nối đang mượn", s.AcquiredConns())
	}
}

// Chay đưa pgx.Tx thật cho f; Commit xong thì kết nối về pool, Chay sau đó ⇒ ErrTxDaDong.
func TestTxHan_ChayVaCommit(t *testing.T) {
	p, _ := poolNho(t, 1, nil)
	ctx := context.Background()
	tx, err := BatDauTxHan(ctx, p, HanTxTheoEnv("development"), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	var tong int
	if err := tx.Chay(ctx, func(cc context.Context, c pgx.Tx) error {
		return c.QueryRow(cc, "SELECT sum(x)::int FROM generate_series(1,3) x").Scan(&tong)
	}); err != nil {
		t.Fatal(err)
	}
	if tong != 6 {
		t.Errorf("tổng %d", tong)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Chay(ctx, func(context.Context, pgx.Tx) error { return nil }); !errors.Is(err, ErrTxDaDong) {
		t.Errorf("Chay sau Commit = %v", err)
	}
	if s := p.Stat(); s.AcquiredConns() != 0 {
		t.Errorf("còn %d kết nối đang mượn", s.AcquiredConns())
	}
}

// AdvisoryXactLock: tx thứ hai chờ tới khi tx thứ nhất COMMIT; hash phía
// server (câu chứa hashtext).
func TestAdvisoryXactLock_ChanTxThuHai(t *testing.T) {
	p, _ := poolNho(t, 3, nil)
	ctx := context.Background()
	h := HanTxTheoEnv("development")
	t1, err := BatDauTxHan(ctx, p, h, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if err := t1.Chay(ctx, func(cc context.Context, c pgx.Tx) error { return AdvisoryXactLock(cc, c, "catalog.category_tree") }); err != nil {
		t.Fatal(err)
	}
	xong := make(chan time.Time, 1)
	go func() {
		t2, err := BatDauTxHan(ctx, p, h, slog.Default())
		if err != nil {
			t.Error(err)
			return
		}
		if err := t2.Chay(ctx, func(cc context.Context, c pgx.Tx) error { return AdvisoryXactLock(cc, c, "catalog.category_tree") }); err != nil {
			t.Error(err)
		}
		xong <- time.Now()
		_ = t2.Commit(ctx)
	}()
	time.Sleep(300 * time.Millisecond)
	commitLuc := time.Now()
	if err := t1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case luc := <-xong:
		if luc.Before(commitLuc) {
			t.Errorf("tx 2 lấy được khoá trước khi tx 1 COMMIT")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tx 2 không lấy được khoá")
	}
}

func TestAdvisoryXactLock_HashPhiaServer(t *testing.T) {
	if !strings.Contains(cauAdvisoryXactLock, "hashtext($1)") {
		t.Fatalf("câu khoá phải hash phía server: %s", cauAdvisoryXactLock)
	}
}

// Review cuối (Minor 1 nâng Important): câu đang chạy trong Chay bị huỷ ở hạn
// Tong — không chạy quá hạn rồi mới ROLLBACK ở Commit.
func TestTxHan_HetHan_HuyCauDangChay(t *testing.T) {
	p, _ := poolNho(t, 2, nil)
	ctx := context.Background()
	tx, err := BatDauTxHan(ctx, p, HanTx{Cho: time.Second, Tong: 200 * time.Millisecond}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	bd := time.Now()
	err = tx.Chay(ctx, func(c context.Context, x pgx.Tx) error {
		_, err := x.Exec(c, "SELECT pg_sleep(3)")
		return err
	})
	if err == nil || time.Since(bd) > 1500*time.Millisecond {
		t.Fatalf("Chay = %v sau %v, muốn lỗi ở ≈ 200 ms", err, time.Since(bd))
	}
	_ = tx.Rollback(ctx)
	// Câu bị huỷ ⇒ pgx đóng kết nối; pgxpool huỷ kết nối đóng trong goroutine
	// nền nên số đang mượn về 0 sau một chút — chờ tối đa 2 s.
	for han := time.Now().Add(2 * time.Second); p.Stat().AcquiredConns() != 0; {
		if time.Now().After(han) {
			t.Fatalf("còn %d kết nối đang mượn sau 2 s", p.Stat().AcquiredConns())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Chờ khoá advisory bị giới hạn bởi hạn Tong.
func TestAdvisoryXactLock_ChoKhoaCoHan(t *testing.T) {
	p, _ := poolNho(t, 3, nil)
	ctx := context.Background()
	giu, err := BatDauTxHan(ctx, p, HanTxTheoEnv("development"), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = giu.Rollback(ctx) }()
	if err := giu.Chay(ctx, func(c context.Context, x pgx.Tx) error { return AdvisoryXactLock(c, x, "thu.khoa") }); err != nil {
		t.Fatal(err)
	}
	cho, err := BatDauTxHan(ctx, p, HanTx{Cho: time.Second, Tong: 200 * time.Millisecond}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cho.Rollback(ctx) }()
	bd := time.Now()
	err = cho.Chay(ctx, func(c context.Context, x pgx.Tx) error { return AdvisoryXactLock(c, x, "thu.khoa") })
	if err == nil || time.Since(bd) > 1500*time.Millisecond {
		t.Fatalf("chờ khoá = %v sau %v, muốn lỗi ở ≈ 200 ms", err, time.Since(bd))
	}
}
