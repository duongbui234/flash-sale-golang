// cmd/api/replaydiff_test.go
//
// Parallel replay của lát 3a (spec SP3 §4.3, §4.4; plan sp3a Task 10): app
// Nest offline (N, scripts/probe/p-offline.mjs trên dist thật) và router Go (G)
// chạy cùng 68 biến thể category (65 ca KS3 + 3 chuỗi), mỗi bên một database id
// tất định + seed KS3. Bật bằng RUN_REPLAYDIFF=1 (cần Node + dist NestJS, Redis
// DB 15, Postgres); tắt thì Skip báo to. Bảng in ra là bảng dán vào PR cắt.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

func moDatabaseReplay(t *testing.T) (*testdb.DB, *pgxpool.Pool) {
	t.Helper()
	db := testdb.TaoDatabaseIDTatDinh(t)
	for _, s := range []string{"rbac.sql", "auth-seed.sql", "category-ks3.sql"} {
		testdb.NapSeed(t, db, s)
	}
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return db, pool
}

func TestReplaydiff_3a(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("KHÔNG CHẠY — replaydiff (spec SP3 §4.3) chỉ chạy khi RUN_REPLAYDIFF=1: cần Node + dist NestJS, " +
			"Redis DB 15, Postgres. Cổng route ghi (spec SP3 §4.4) của PR cắt category cần bảng của lượt chạy này.")
	}
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	if _, err := os.Stat(filepath.Join(be, "dist", "modules", "category", "category.service.js")); err != nil {
		t.Fatalf("RUN_REPLAYDIFF=1 mà thiếu dist của NestJS: %v", err)
	}
	ctx := context.Background()
	rdbDump := testredis.DB15(t) // giữ khoá DB 15 cả lượt; app Node chạy với PROBE_KHOA_DB15=da-giu
	rdbGo := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	_, poolG := moDatabaseReplay(t)
	n := replaydiff.MoAppNest(t, "../..", "category", dbN.URL)

	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdbGo, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdbDump, Seed: "category-ks3.sql", DatNow: ms.Store}

	ds, err := replaydiff.KichBan3a(filepath.Join(golden.OfflineDir(), "category.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdbDump, Bang: bangCategory}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, 100, 5)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if err := b.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
}

func TestReplaydiff_3b(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "feature-flags-ks3b.sql")
	testdb.NapSeed(t, dbG, "feature-flags-ks3b.sql")
	kenhN, kenhG := "ks3b-replay-n-"+uuid.NewString(), "ks3b-replay-g-"+uuid.NewString()
	t.Setenv("FEATURE_FLAGS_PUBSUB_CHANNEL", kenhN)
	n := replaydiff.MoAppNest(t, "../..", "feature-flags", dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret, cfg.FeatureFlagsPubSubChannel = "development", secretCIAccess, secretCIRefresh, kenhG
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	var cho func(context.Context) error
	d.ChoPha2 = func(name string, f func(context.Context) error) {
		if name == "drain-audit" {
			cho = f
		}
	}
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "feature-flags-ks3b.sql", DatNow: ms.Store, Cho: cho}
	ds, err := replaydiff.KichBan3b(filepath.Join(golden.OfflineDir(), "feature-flags.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangFeatureFlag, KenhN: kenhN, KenhG: kenhG}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, 100, 5)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if err := b.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
}

var bangShop = []replaydiff.Bang{
	{Ten: "catalog.shops", SapTheo: []string{"id"}},
	{Ten: "iam.seller_applications", SapTheo: []string{"id"}},
	{Ten: "iam.users", SapTheo: []string{"id"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"created_at", "id"}},
}

// TestReplaydiff_3c: 11 route của lát 3c (shop seller/admin, đơn đăng ký
// seller) — Nest thật (p-offline --module shop) và router Go trên cùng seed
// shop-ks3c.sql; mỗi route ≥ 100 cặp, mỗi biến thể ≥ 5 cặp, 0 diff.
func TestReplaydiff_3c(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "shop-ks3c.sql")
	testdb.NapSeed(t, dbG, "shop-ks3c.sql")
	n := replaydiff.MoAppNest(t, "../..", "shop", dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	var cho func(context.Context) error
	d.ChoPha2 = func(name string, f func(context.Context) error) {
		if name == "drain-audit" {
			cho = f
		}
	}
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "shop-ks3c.sql", DatNow: ms.Store, Cho: cho}
	ds, err := replaydiff.KichBan3c(filepath.Join(golden.OfflineDir(), "shop.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangShop}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, toiThieu, 5)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if err := b.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
}

var bangAnhSP = []replaydiff.Bang{
	{Ten: "catalog.product_images", SapTheo: []string{"id"}},
	{Ten: "catalog.products", SapTheo: []string{"id"}},
}

// TestReplaydiff_3d1: 3 route ghi ảnh sản phẩm của lát 3d.1 — Nest thật
// (p-offline --module product-image) và router Go trên cùng seed
// product-image-ks3d.sql: thân, header, dump bảng, đếm dòng mọi bảng, Redis.
func TestReplaydiff_3d1(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "product-image-ks3d.sql")
	testdb.NapSeed(t, dbG, "product-image-ks3d.sql")
	n := replaydiff.MoAppNest(t, "../..", "product-image", dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "product-image-ks3d.sql", DatNow: ms.Store}
	ds, err := replaydiff.KichBan3d1(filepath.Join(golden.OfflineDir(), "product-image.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangAnhSP}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, toiThieu, 5)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if err := b.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
}
