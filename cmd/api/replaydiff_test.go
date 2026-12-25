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
	"github.com/ddevtk/flash-sale-golang/internal/platform/uuidv7"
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
	// Nhiều truy vấn của Nest (và Go, port nguyên) không ORDER BY, hay sắp theo cột
	// có dòng trùng: thứ tự dòng tuỳ plan Postgres chọn, và plan đổi theo thống kê
	// (autovacuum chạy giữa lượt) và theo số lần đã chạy trên từng kết nối. Để so
	// được hai bên: tắt autovacuum, và chỉ cho quét bitmap, luôn ra theo vị trí dòng (jit
	// tắt theo: kiểu quét bị tắt có chi phí ảo rất lớn, câu nào cũng thành JIT).
	if _, err := db.Conn.Exec(context.Background(), `DO $$ DECLARE b regclass; t text; BEGIN
		FOR b IN SELECT c.oid FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE c.relkind = 'r' AND n.nspname NOT IN ('pg_catalog', 'information_schema') LOOP
			EXECUTE format('ALTER TABLE %s SET (autovacuum_enabled = false, fillfactor = 50)', b);
		END LOOP;
		FOREACH t IN ARRAY ARRAY['enable_seqscan', 'enable_indexscan', 'enable_indexonlyscan', 'jit'] LOOP
			EXECUTE format('ALTER DATABASE %I SET %I = off', current_database(), t);
		END LOOP; END $$`); err != nil {
		t.Fatal(err)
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

var bangUpload = []replaydiff.Bang{
	{Ten: "platform.file_objects", SapTheo: []string{"id"}},
	{Ten: "platform.file_references", SapTheo: []string{"id"}},
	{Ten: "zz_s3.objects", SapTheo: []string{"key"}},
	{Ten: "catalog.shops", SapTheo: []string{"id"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"created_at", "id"}},
}

// TestReplaydiff_3d2: 7 route của lát 3d.2 (upload, logo shop) — Nest thật
// (p-offline --module upload, MinioService thật) và router Go trên cùng seed
// upload-ks3d2.sql, cùng một MinIO giả (replaydiff.S3Gia: bảng zz_s3.objects
// của bên đang chạy, kiểm chữ ký SigV4 mọi request). UUID object key tất
// định hai bên. Mọi request tới MinIO giả phải đúng chữ ký.
func TestReplaydiff_3d2(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "upload-ks3d2.sql")
	testdb.NapSeed(t, dbG, "upload-ks3d2.sql")
	s3 := replaydiff.MoS3Gia()
	t.Cleanup(s3.Srv.Close)
	t.Setenv("PROBE_MINIO_ENDPOINT", "127.0.0.1")
	t.Setenv("PROBE_MINIO_PORT", fmt.Sprint(s3.Cong()))
	t.Setenv("PROBE_MINIO_ACCESS_KEY", replaydiff.S3GiaAccessKey)
	t.Setenv("PROBE_MINIO_SECRET_KEY", replaydiff.S3GiaSecretKey)
	t.Setenv("PROBE_MINIO_BUCKET", replaydiff.S3GiaBucket)
	nTho := replaydiff.MoAppNest(t, "../..", "upload", dbN.URL)
	var ms atomic.Int64
	var demUUID atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	cfg.MinioEndpoint, cfg.MinioPort, cfg.MinioUseSSL = "127.0.0.1", s3.Cong(), false
	cfg.MinioAccessKey, cfg.MinioSecretKey, cfg.MinioBucket = replaydiff.S3GiaAccessKey, replaydiff.S3GiaSecretKey, replaydiff.S3GiaBucket
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.SinhUUID = func() string { return fmt.Sprintf("0a000000-0000-4000-8000-%012x", demUUID.Add(1)) }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	var cho func(context.Context) error
	d.ChoPha2 = func(name string, f func(context.Context) error) {
		if name == "drain-audit" {
			cho = f
		}
	}
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	gTho := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "upload-ks3d2.sql", DatNow: ms.Store, Cho: cho}
	n := replaydiff.BenS3{Ben: nTho, S3: s3, Pool: poolN}
	g := replaydiff.BenS3{Ben: gTho, S3: s3, Pool: poolG, DatLai: func() { demUUID.Store(0) }}
	ds, err := replaydiff.KichBan3d2(filepath.Join(golden.OfflineDir(), "upload.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if s := os.Getenv("REPLAYDIFF_LOC"); s != "" { // chạy thử: chỉ biến thể có tên chứa s
		var con []replaydiff.BienThe
		for _, b := range ds {
			if strings.Contains(b.Ten, s) {
				con = append(con, b)
			}
		}
		ds = con
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangUpload}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, toiThieu, 5)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if s3.Goi.Load() == 0 {
		t.Fatal("MinIO giả không nhận request nào")
	}
	if k := s3.SaiKy.Load(); k != 0 {
		t.Fatalf("%d request tới MinIO giả sai chữ ký: %v", k, s3.Loi())
	}
	if err := b.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
}

var bangSPGhi = []replaydiff.Bang{
	{Ten: "catalog.products", SapTheo: []string{"id"}},
	{Ten: "catalog.product_attributes", SapTheo: []string{"id"}},
	{Ten: "catalog.attribute_values", SapTheo: []string{"id"}},
	{Ten: "catalog.product_skus", SapTheo: []string{"id"}},
	{Ten: "catalog.inventories", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
}

// benDatLai gọi datLai trước mỗi Xoa (bộ đếm rng tất định của uuidv7).
type benDatLai struct {
	replaydiff.Ben
	datLai func()
}

func (b benDatLai) Xoa(ctx context.Context) error {
	b.datLai()
	return b.Ben.Xoa(ctx)
}

// TestReplaydiff_3e: 7 route ghi sản phẩm của lát 3e — Nest thật (p-offline
// --module product: ProductService, ProductOwnershipStrategy,
// RequireRecentAuthGuard, outbox) và router Go trên cùng seed
// product-ks3e.sql (+ product-ks3e.redis.json). uuidv7 của id sản phẩm: byte
// ngẫu nhiên 0 trừ byte 11..15 là bộ đếm (về 0 mỗi Xoa) như p-offline; trạng
// thái (msecs, seq) giữ cả lượt như module của Nest.
func TestReplaydiff_3e(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "product-ks3e.sql")
	testdb.NapSeed(t, dbG, "product-ks3e.sql")
	n := replaydiff.MoAppNest(t, "../..", "product", dbN.URL)
	var ms atomic.Int64
	var demRng atomic.Uint64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	d.SinhV7 = uuidv7.Moi(d.Now, func(b *[16]byte) {
		*b = [16]byte{}
		v := demRng.Add(1)
		for i := 15; i >= 11; i-- {
			b[i] = byte(v)
			v >>= 8
		}
	})
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := benDatLai{
		Ben:    &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "product-ks3e.sql", DatNow: ms.Store},
		datLai: func() { demRng.Store(0) },
	}
	ds, err := replaydiff.KichBan3e(filepath.Join(golden.OfflineDir(), "product.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	moiBienThe := 5
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_BIEN_THE"); s != "" {
		fmt.Sscan(s, &moiBienThe)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangSPGhi}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, toiThieu, moiBienThe)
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

var bangVoucher = []replaydiff.Bang{
	{Ten: "marketing.campaigns", SapTheo: []string{"id"}},
	{Ten: "marketing.coupons", SapTheo: []string{"id"}},
	{Ten: "marketing.voucher_wallets", SapTheo: []string{"id"}},
	{Ten: "marketing.payment_discounts", SapTheo: []string{"id"}},
}

// TestReplaydiff_3f: 15 route voucher của lát 3f — Nest thật (p-offline
// --module voucher) và router Go trên cùng seed voucher-ks3f.sql (+
// voucher-ks3f.redis.json). Node chạy cùng TZ với process test (UTC trong
// container) ⇒ Loc nil (time.Local).
func TestReplaydiff_3f(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "voucher-ks3f.sql")
	testdb.NapSeed(t, dbG, "voucher-ks3f.sql")
	n := replaydiff.MoAppNest(t, "../..", "voucher", dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "voucher-ks3f.sql", DatNow: ms.Store}
	ds, err := replaydiff.KichBan3f(filepath.Join(golden.OfflineDir(), "voucher.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	moiBienThe := 5
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_BIEN_THE"); s != "" {
		fmt.Sscan(s, &moiBienThe)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangVoucher}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, toiThieu, moiBienThe)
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

var bangReview = []replaydiff.Bang{
	{Ten: "catalog.product_reviews", SapTheo: []string{"id"}},
	{Ten: "catalog.review_reports", SapTheo: []string{"id"}},
	{Ten: "catalog.review_votes", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
	{Ten: "platform.idempotency_keys", SapTheo: []string{"user_id", "endpoint", "key"}},
	{Ten: "platform.file_objects", SapTheo: []string{"id"}},
	{Ten: "platform.file_references", SapTheo: []string{"id"}},
	{Ten: "zz_s3.objects", SapTheo: []string{"key"}},
}

// TestReplaydiff_3g: 11 route ghi review của lát 3g — Nest thật (p-offline
// --module review: IdempotencyInterceptor, OutboxWriterService, MinioService
// thật trỏ MinIO giả) và router Go trên cùng seed review-ks3g.sql (+
// review-ks3g.redis.json). Host URL media "minio.test:9000" độc lập với MinIO
// giả (hai bên đọc MINIO_* thô riêng cho review).
func TestReplaydiff_3g(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "review-ks3g.sql")
	testdb.NapSeed(t, dbG, "review-ks3g.sql")
	s3 := replaydiff.MoS3Gia()
	t.Cleanup(s3.Srv.Close)
	t.Setenv("PROBE_MINIO_ENDPOINT", "127.0.0.1")
	t.Setenv("PROBE_MINIO_PORT", fmt.Sprint(s3.Cong()))
	t.Setenv("PROBE_MINIO_ACCESS_KEY", replaydiff.S3GiaAccessKey)
	t.Setenv("PROBE_MINIO_SECRET_KEY", replaydiff.S3GiaSecretKey)
	t.Setenv("PROBE_MINIO_BUCKET", replaydiff.S3GiaBucket)
	nTho := replaydiff.MoAppNest(t, "../..", "review", dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	cfg.MinioEndpoint, cfg.MinioPort, cfg.MinioUseSSL = "127.0.0.1", s3.Cong(), false
	cfg.MinioAccessKey, cfg.MinioSecretKey, cfg.MinioBucket = replaydiff.S3GiaAccessKey, replaydiff.S3GiaSecretKey, replaydiff.S3GiaBucket
	cfg.MinioHostReview = "minio.test:9000"
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	gTho := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "review-ks3g.sql", DatNow: ms.Store}
	n := replaydiff.BenS3{Ben: nTho, S3: s3, Pool: poolN}
	g := replaydiff.BenS3{Ben: gTho, S3: s3, Pool: poolG}
	ds, err := replaydiff.KichBan3g(filepath.Join(golden.OfflineDir(), "review.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if s := os.Getenv("REPLAYDIFF_LOC"); s != "" { // chạy thử: chỉ biến thể có tên chứa s
		var con []replaydiff.BienThe
		for _, b := range ds {
			if strings.Contains(b.Ten, s) {
				con = append(con, b)
			}
		}
		ds = con
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	moiBienThe := 5
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_BIEN_THE"); s != "" {
		fmt.Sscan(s, &moiBienThe)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangReview}
	b, err := replaydiff.Chay(ctx, n, g, st, ds, toiThieu, moiBienThe)
	if err != nil {
		t.Fatal(err)
	}
	var bang strings.Builder
	b.In(&bang)
	t.Logf("\n%s", bang.String())
	if s3.Goi.Load() == 0 && os.Getenv("REPLAYDIFF_LOC") == "" {
		t.Fatal("MinIO giả không nhận request nào")
	}
	if k := s3.SaiKy.Load(); k != 0 {
		t.Fatalf("%d request tới MinIO giả sai chữ ký: %v", k, s3.Loi())
	}
	if err := b.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
}
