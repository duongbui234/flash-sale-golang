package idempotency

// Integration test của idempotency cleanup trên Postgres THẬT (database trắng
// riêng, test/testdb; pool dựng bằng pg.New của production). Skip khi -short.

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return poolTu(t, nil)
}

// poolGhimNow: như poolTrang nhưng NOW() của database ghim ở nowGhim
// (testdb.GhimNow) — test mốc ± 1 s không phụ thuộc thời gian thật trôi giữa
// câu chèn và câu xoá.
func poolGhimNow(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return poolTu(t, func(db *testdb.DB) { testdb.GhimNow(t, db, nowGhim) })
}

const nowGhim = "2026-11-14 12:00:00+00"

func poolTu(t *testing.T, chuanBi func(*testdb.DB)) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration: cần Postgres")
	}
	db := testdb.TaoDatabaseCoSchema(t)
	if chuanBi != nil {
		chuanBi(db)
	}
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close) // chạy TRƯỚC cleanup DROP của testdb
	return pool
}

func logIm() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// themKey thêm một dòng idempotency_keys có key k, expires_at = NOW() + hetHan
// (interval Postgres, giờ của database như câu DELETE của Nest).
func themKey(t *testing.T, pool *pgxpool.Pool, k, trangThai, hetHan string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `INSERT INTO platform.idempotency_keys
		(key, user_id, endpoint, method, request_hash, status, locked_at, expires_at, created_at)
		VALUES ($1, '00000000-0000-4000-8000-000000000001', '/api/v1/orders', 'POST', '\x00',
		$2::platform."IdempotencyStatus", '2026-11-01 00:00:00', NOW() + $3::interval, '2026-11-01 00:00:00')`,
		k, trangThai, hetHan)
	if err != nil {
		t.Fatalf("thêm key %s: %v", k, err)
	}
}

func keyCon(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT key FROM platform.idempotency_keys ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	ks, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ks
}

// TestDonDep_ExpiresAtBien: chỉ dòng có expires_at < NOW() bị xoá — mốc ± 1 s,
// mọi trạng thái (IN_PROGRESS, COMPLETED). NOW() ghim (poolGhimNow) nên mốc
// ± 1 s tất định.
func TestDonDep_ExpiresAtBien(t *testing.T) {
	pool := poolGhimNow(t)
	themKey(t, pool, "a-tru-1s", "IN_PROGRESS", "-1 second")
	themKey(t, pool, "b-cong-1s", "IN_PROGRESS", "1 second")
	themKey(t, pool, "c-tru-1-ngay", "COMPLETED", "-1 day")
	themKey(t, pool, "d-cong-1-ngay", "COMPLETED", "1 day")
	n, err := DonDep(context.Background(), pool, pg.HanTxTheoEnv("test"), logIm())
	if err != nil || n != 2 {
		t.Fatalf("DonDep = (%d, %v), muốn (2, nil): a-tru-1s và c-tru-1-ngay", n, err)
	}
	if con := keyCon(t, pool); !slices.Equal(con, []string{"b-cong-1s", "d-cong-1-ngay"}) {
		t.Fatalf("còn %v, muốn [b-cong-1s d-cong-1-ngay]", con)
	}
	// Nhịp sau không còn gì hết hạn.
	if n, err := DonDep(context.Background(), pool, pg.HanTxTheoEnv("test"), logIm()); err != nil || n != 0 {
		t.Fatalf("DonDep lần hai = (%d, %v), muốn (0, nil)", n, err)
	}
}

// TestDonDep_KhoaDangGiu_BoQua: phiên khác giữ khoá advisory
// hashtext('idempotency-cleanup-cron') trong tx ⇒ bỏ nhịp, không xoá; khoá của
// cron khác (outbox-cleanup-cron) không chặn.
func TestDonDep_KhoaDangGiu_BoQua(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	themKey(t, pool, "a", "IN_PROGRESS", "-1 hour")
	giu := func(ten string) pgx.Tx {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(ctx) })
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, ten); err != nil {
			t.Fatal(err)
		}
		return tx
	}

	g := giu("idempotency-cleanup-cron")
	if n, err := DonDep(ctx, pool, pg.HanTxTheoEnv("test"), logIm()); err != nil || n != 0 {
		t.Fatalf("DonDep khi khoá đang giữ = (%d, %v), muốn (0, nil)", n, err)
	}
	if con := keyCon(t, pool); len(con) != 1 {
		t.Fatalf("dòng bị xoá dù khoá đang giữ: còn %v", con)
	}
	_ = g.Rollback(ctx)

	_ = giu("outbox-cleanup-cron")
	if n, err := DonDep(ctx, pool, pg.HanTxTheoEnv("test"), logIm()); err != nil || n != 1 {
		t.Fatalf("DonDep khi chỉ khoá outbox-cleanup-cron bị giữ = (%d, %v), muốn (1, nil)", n, err)
	}
}
