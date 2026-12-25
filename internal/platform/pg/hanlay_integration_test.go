package pg

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// Pool cạn: mọi cách gọi pool dưới ctx không hạn bỏ cuộc sau hạn, không chờ mãi.
// Có kết nối rồi thì câu chạy lâu hơn hạn vẫn xong.
func TestHanLay_PoolCan_BoCuoc(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	cfg, err := buildPoolConfig(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	const han = 150 * time.Millisecond
	cfg.MaxConns, cfg.ConnConfig.Tracer = 1, hanLay{han}
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	// Mở kết nối đầu (kèm nạp enum) có thể lâu hơn hạn ngắn của test: pgxpool mở
	// tiếp ở nền, lần gọi sau dùng được.
	for bd := time.Now(); p.Ping(ctx) != nil; time.Sleep(20 * time.Millisecond) {
		if time.Since(bd) > 20*time.Second {
			t.Fatal("không mở được kết nối đầu")
		}
	}
	if _, err := p.Exec(ctx, `SELECT pg_sleep(0.4)`); err != nil {
		t.Errorf("câu lâu hơn hạn lấy kết nối: %v", err)
	}

	giu, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for ten, goi := range map[string]func() error{
		"Exec":     func() error { _, err := p.Exec(ctx, `SELECT 1`); return err },
		"Query":    func() error { r, err := p.Query(ctx, `SELECT 1`); r.Close(); return err },
		"QueryRow": func() error { var n int; return p.QueryRow(ctx, `SELECT 1`).Scan(&n) },
		"Begin":    func() error { _, err := p.Begin(ctx); return err },
	} {
		bd := time.Now()
		if err := goi(); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s khi pool cạn: %v, muốn DeadlineExceeded", ten, err)
		}
		if d := time.Since(bd); d < han || d > 20*han {
			t.Errorf("%s chờ %v, muốn khoảng %v", ten, d, han)
		}
	}
	giu.Release()
	if _, err := p.Exec(ctx, `SELECT 1`); err != nil {
		t.Errorf("sau khi có kết nối: %v", err)
	}
}

// Hạn ngắn hơn của bên gọi (HanTx.Cho) vẫn thắng.
func TestHanLay_GiuHanNganHon(t *testing.T) {
	goc, huy := context.WithTimeout(context.Background(), time.Second)
	defer huy()
	h := hanLay{HanLayKetNoi}
	ctx := h.TraceAcquireStart(goc, nil, pgxpool.TraceAcquireStartData{})
	co, _ := ctx.Deadline()
	muon, _ := goc.Deadline()
	if !co.Equal(muon) {
		t.Errorf("hạn %v, muốn %v", co, muon)
	}
	h.TraceAcquireEnd(ctx, nil, pgxpool.TraceAcquireEndData{})
	if ctx.Err() == nil || goc.Err() != nil {
		t.Errorf("sau End: ctx con %v (muốn đã huỷ), ctx gốc %v (muốn còn sống)", ctx.Err(), goc.Err())
	}
}
