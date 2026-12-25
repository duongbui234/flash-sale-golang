package cron

// Integration test trên Postgres THẬT (database trắng riêng, test/testdb, pool
// dựng bằng pg.New của production) và Redis THẬT DB 15 (test/testredis). Skip
// khi -short.

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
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

func moTx(t *testing.T, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// TestKhoaAdvisoryTx_HaiTx: tx A giữ ⇒ tx B nhận false; câu Nest viết tay
// (hashtext của literal phía server) ở tx khác cũng nhận false ⇒ cùng key với
// Nest; A commit ⇒ tx C nhận true.
func TestKhoaAdvisoryTx_HaiTx(t *testing.T) {
	if testing.Short() {
		t.Skip("integration: cần Postgres")
	}
	ctx := context.Background()
	pool := poolTrang(t)
	const ten = "outbox-cleanup-cron"

	txA := moTx(t, pool)
	if ok, err := KhoaAdvisoryTx(ctx, txA, ten); err != nil || !ok {
		t.Fatalf("tx A: (%v, %v), muốn (true, nil)", ok, err)
	}

	txB := moTx(t, pool)
	if ok, err := KhoaAdvisoryTx(ctx, txB, ten); err != nil || ok {
		t.Fatalf("tx B khi A giữ: (%v, %v), muốn (false, nil)", ok, err)
	}

	// Câu của outbox-cleanup.service.ts:36 với chuỗi literal: Nest và Go loại
	// trừ nhau chỉ khi cùng key hashtext phía server.
	txNest := moTx(t, pool)
	var nest bool
	if err := txNest.QueryRow(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtext('outbox-cleanup-cron')) AS locked`).Scan(&nest); err != nil {
		t.Fatal(err)
	}
	if nest {
		t.Fatal("câu Nest giữ được khoá khi tx A (Go) đang giữ: key khác nhau")
	}

	// Khoá khác tên không bị chặn.
	if ok, err := KhoaAdvisoryTx(ctx, txB, "idempotency-cleanup-cron"); err != nil || !ok {
		t.Fatalf("tx B khoá idempotency-cleanup-cron: (%v, %v), muốn (true, nil)", ok, err)
	}

	if err := txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	txC := moTx(t, pool)
	if ok, err := KhoaAdvisoryTx(ctx, txC, ten); err != nil || !ok {
		t.Fatalf("tx C sau khi A commit: (%v, %v), muốn (true, nil)", ok, err)
	}
}

// TestKhoaRedis_NX: lần một true, lần hai false, TTL ≈ 600 s, lệnh trên dây
// đúng `SET key 1 EX 600 NX` như Nest.
func TestKhoaRedis_NX(t *testing.T) {
	if testing.Short() {
		t.Skip("integration: cần Redis")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	vet := testredis.GhiVet(rdb)
	const key = "cron:file-garbage-collector"

	if ok, err := KhoaRedis(ctx, rdb, key, 600*time.Second); err != nil || !ok {
		t.Fatalf("lần một: (%v, %v), muốn (true, nil)", ok, err)
	}
	if ok, err := KhoaRedis(ctx, rdb, key, 600*time.Second); err != nil || ok {
		t.Fatalf("lần hai: (%v, %v), muốn (false, nil)", ok, err)
	}
	ttl, err := rdb.TTL(ctx, key).Result()
	if err != nil {
		t.Fatal(err)
	}
	if ttl < 595*time.Second || ttl > 600*time.Second {
		t.Fatalf("TTL = %v, muốn ≈ 600s", ttl)
	}
	if v, err := rdb.Get(ctx, key).Result(); err != nil || v != "1" {
		t.Fatalf("GET = (%q, %v), muốn \"1\"", v, err)
	}

	muon := []string{"SET", key, "1", "ex", "600", "nx"}
	var set [][]string
	for _, l := range vet.Lay() {
		if l[0] == "SET" {
			set = append(set, l)
		}
	}
	if len(set) != 2 || !slices.Equal(set[0], muon) || !slices.Equal(set[1], muon) {
		t.Fatalf("lệnh SET trên dây = %q, muốn hai lần %q", set, muon)
	}
}

// TestKhoaRedisToken_KhongXoaKhoaNguoiKhac: hết hạn rồi bên khác giữ thì lượt
// nhả muộn không đụng khoá của họ.
func TestKhoaRedisToken_KhongXoaKhoaNguoiKhac(t *testing.T) {
	if testing.Short() {
		t.Skip("integration: cần Redis")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	const key = "cron:payment-expire"
	con := func() string { v, _ := rdb.Get(ctx, key).Result(); return v }

	nha, ok, err := KhoaRedisToken(ctx, rdb, key, "pod-a", 50*time.Second)
	if err != nil || !ok || con() != "pod-a" {
		t.Fatalf("giữ khoá: %v, %v, giá trị %q", ok, err, con())
	}
	if ttl, err := rdb.TTL(ctx, key).Result(); err != nil || ttl < 45*time.Second || ttl > 50*time.Second {
		t.Errorf("TTL = %v, %v", ttl, err)
	}
	if _, ok, err := KhoaRedisToken(ctx, rdb, key, "pod-b", 50*time.Second); err != nil || ok || con() != "pod-a" {
		t.Errorf("pod-b khi pod-a giữ: %v, %v, giá trị %q", ok, err, con())
	}
	if err := rdb.Set(ctx, key, "pod-b", 50*time.Second).Err(); err != nil { // khoá của pod-a hết hạn, pod-b giữ
		t.Fatal(err)
	}
	if err := nha(ctx); err != nil || con() != "pod-b" {
		t.Errorf("pod-a nhả muộn: %v, giá trị %q, muốn pod-b", err, con())
	}

	nha, ok, err = KhoaRedisToken(ctx, rdb, key+":2", "pod-a", time.Second)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := nha(ctx); err != nil || rdb.Exists(ctx, key+":2").Val() != 0 {
		t.Errorf("nhả khoá của mình: %v", err)
	}
}
