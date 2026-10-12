// cmd/api/authdiff_test.go
//
// authdiff V3 (spec SP2 §10.4, §10.6 cổng QĐ7, §11.5 bảng "authdiff",
// §12.5.5, §13.4.4; A7, A44; hợp đồng 2a §2 "Task 12", hợp đồng 2b §2 "Task
// 11", hợp đồng 2c §2 "Task 10"): mọi biến thể của authdiff.KichBan2a
// (TestAuthdiff_2a — hồi quy), KichBan2b (TestAuthdiff_2b — hồi quy),
// KichBan2c (TestAuthdiff_2c — anonymize), soCapAuthdiff cặp mỗi biến thể.
//   - N: app Nest offline `scripts/probe/p-auth-offline.mjs --phuc-vu
//     --dieu-khien` (dist THẬT) trên database test N;
//   - G: buildRouter THẬT trên database test G (đồng hồ, SinhSID, SinhHex32
//     tiêm theo bước) cho MỌI route — kể cả bước login của kịch bản 2a: từ lát
//     2b login có ở Go và RouteChuaCat rỗng (BenGo.RouteNest nil, không app
//     Nest thứ hai); password seed của G là bcrypt do Go sinh (BenGo.Xoa),
//     cfg.BcryptRounds = PROBE_BCRYPT_ROUNDS của N (authdiff.CostMatKhauSeed);
//     guard.Perm (route anonymize) hỏi rbac.Module THẬT của buildMux trên Redis
//     DB 15 và database G (routerDeps.Quyen = nil), không checkerGia của
//     testDeps: vết SISMEMBER perms:<role> và lần dựng lại perms phải trùng
//     PoliciesGuard của N;
//   - chung: Redis DB 15 (khoá file giữ cả lượt; FLUSHDB đầu mỗi lượt của mỗi
//     cặp), secret CI, mật khẩu ngẫu nhiên của lượt cho cả hai bên (không in).
//
// In bảng BaoCao.Markdown() (dán vào PR cắt) và đỏ khi BaoCao.Dat(100, 5) lỗi.
// Bật bằng RUN_AUTHDIFF=1; tắt thì Skip báo to. CI không bật (cần Node và dist
// NestJS): chạy local trên đầu nhánh trước PR lát và PR cắt.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// soCapAuthdiff: cặp mỗi biến thể (spec §12.5.5, §13.4.4: 7). 16 biến thể
// logout × 7 = 112 ≥ 100 cặp (spec §10.6); 19 × 7 = 133 của refresh. Bằng
// authdiff.SoCapMoiBienThe: nạn nhân anonymize của biến thể ghi tính theo
// (ThuTu, cặp) với đúng số này (ChayCap từ chối cặp ≥ SoCapMoiBienThe).
const soCapAuthdiff = authdiff.SoCapMoiBienThe

func TestAuthdiff_2a(t *testing.T) { chayAuthdiff(t, authdiff.KichBan2a()) }

// TestAuthdiff_2b: cổng QĐ7 của PR cắt login và register (spec SP2 §12.5.5,
// §12.6): 21 × 7 = 147 cặp login, 16 × 7 = 112 cặp register, 0 diff.
func TestAuthdiff_2b(t *testing.T) { chayAuthdiff(t, authdiff.KichBan2b()) }

// TestAuthdiff_2c: cổng QĐ7 của PR cắt anonymize (spec SP2 §13.4.4, §13.5):
// 29 × 7 = 203 cặp anonymize (16 biến thể ghi DB × 7 nạn nhân sp2-anon-NNN
// riêng), Dat(100, 5), 0 diff, không "SAI KỲ VỌNG" (status Nest và số dòng
// audit user.anonymized của N đúng kịch bản khai).
func TestAuthdiff_2c(t *testing.T) { chayAuthdiff(t, authdiff.KichBan2c()) }

// chayAuthdiff chạy soCapAuthdiff cặp mỗi biến thể của ds giữa app Nest offline
// (N) và router Go (G, mọi route), in bảng và đòi Dat(100, 5).
func chayAuthdiff(t *testing.T, ds []authdiff.KichBan) {
	if os.Getenv("RUN_AUTHDIFF") != "1" {
		t.Skip("KHÔNG CHẠY — authdiff V3 (spec SP2 §10.4) chỉ chạy khi RUN_AUTHDIFF=1: cần Node v24.15.0 + dist " +
			"NestJS, Redis DB 15, Postgres. Cổng QĐ7 của PR cắt route auth cần bảng của lượt chạy này.")
	}
	ctx := context.Background()
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	if _, err := os.Stat(filepath.Join(be, "dist", "modules", "auth", "auth.service.js")); err != nil {
		t.Fatalf("RUN_AUTHDIFF=1 mà thiếu dist của NestJS: %v", err)
	}
	rdbDump := testredis.DB15(t) // giữ khoá DB 15 cho cả lượt; app Node chạy với PROBE_KHOA_DB15=da-giu
	rdbGo := testredis.DB15(t)
	// Lua TokenBucket nạp sẵn như onModuleInit của Nest: vết login của G có
	// đúng MỘT EVALSHA (cache script chung cả server, FLUSHDB không xoá).
	napLuaTB(t, rdbGo)
	vet := testredis.GhiVet(rdbGo)
	dbN, poolN := moDatabaseAuthdiff(t)
	_, poolG := moDatabaseAuthdiff(t)
	matKhau, err := authdiff.MatKhauNgauNhien()
	if err != nil {
		t.Fatal(err)
	}
	urlN, dkN := authdiff.MoAppNest(t, "N", "../..", dbN.URL, matKhau)

	var ms atomic.Int64
	sid := &hangDoiGo{ten: "SinhSID"}
	hex32 := &hangDoiGo{ten: "SinhHex32"}
	var cho []func(context.Context) error
	d := voiObsMoi(testDeps())
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	cfg.BcryptRounds = float64(authdiff.CostMatKhauSeed)
	d.Cfg, d.Pool, d.Redis = &cfg, poolG, rdbGo
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.SinhSID, d.SinhHex32 = sid.sinh, hex32.sinh
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	d.ChoPha2 = func(_ string, f func(context.Context) error) { cho = append(cho, f) }
	// Quyen nil ⇒ buildMux đặt Set.Quyen = rbac.Module thật (cùng q của login):
	// Policies của anonymize đi Redis DB 15 như Nest (checkerGia không chạm Redis).
	d.Quyen = nil
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)

	n := &authdiff.BenNest{URL: urlN, URLDieuKhien: dkN, Redis: rdbDump, Pool: poolN, MatKhau: matKhau}
	g := &authdiff.BenGo{
		URL:     srv.URL,
		Redis:   rdbDump,
		Pool:    poolG,
		MatKhau: matKhau,
		DatNow:  ms.Store,
		DatHang: func(u, h []string) {
			datHangDoiGo(sid, u)
			datHangDoiGo(hex32, h)
		},
		HangLoi: func() []string { return slices.Concat(sid.kiem(), hex32.kiem()) },
		LayVet: func() [][]string {
			v := vet.Lay()
			vet.Xoa()
			return v
		},
		ChoAudit: func(c context.Context) error {
			for _, f := range cho {
				if err := f(c); err != nil {
					return err
				}
			}
			return nil
		},
	}

	batDau := time.Now()
	var bc authdiff.BaoCao
	soCap := 0
	for _, kb := range ds {
		for c := range soCapAuthdiff {
			kq, err := authdiff.ChayCap(ctx, kb, c, n, g)
			if err != nil {
				t.Fatalf("%v", err)
			}
			bc.Them(kq)
			soCap++
		}
	}
	t.Logf("authdiff: %d cặp trong %s", soCap, time.Since(batDau).Round(time.Second))
	fmt.Print("\n" + bc.Markdown())
	if err := bc.Dat(100, 5); err != nil {
		t.Error(err)
	}
}

// datHangDoiGo thay hàng đợi của SinhSID/SinhHex32 cho bước kế.
func datHangDoiGo(h *hangDoiGo, ds []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ds, h.loi, h.dung = slices.Clone(ds), nil, 0
}

// moDatabaseAuthdiff: database test có schema + rbac.sql + auth-seed.sql và
// pool của nó.
func moDatabaseAuthdiff(t *testing.T) (*testdb.DB, *pgxpool.Pool) {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	return db, pool
}
