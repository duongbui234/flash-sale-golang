// cmd/api/replaydiff_sp4b_test.go
//
// Parallel replay của SP4b (spec SP4b §8, quy trình SP3 §4.4): app Nest offline
// (p-offline.mjs trên dist thật) và router Go trên cùng seed. Bật bằng
// RUN_REPLAYDIFF=1; bảng in ra là bảng của runbook cắt route.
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

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

var bangGio = []replaydiff.Bang{
	{Ten: "trading.carts", SapTheo: []string{"id"}},
	{Ten: "trading.cart_items", SapTheo: []string{"id"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"created_at", "id"}},
}

// TestReplaydiff_4b1: 7 route giỏ hàng — CartService và CartValidationService
// thật của Nest so với module trading/cart trên seed cart-ks4b1.sql (+
// cart-ks4b1.redis.json).
func TestReplaydiff_4b1(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, "cart-ks4b1.sql")
	testdb.NapSeed(t, dbG, "cart-ks4b1.sql")
	n := replaydiff.MoAppNest(t, "../..", "cart", dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, poolG, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms.Load()).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	var cho func(context.Context) error
	d.ChoPha2 = func(name string, f func(context.Context) error) {
		if name == "drain-audit" {
			cho = f
		}
	}
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: "cart-ks4b1.sql", DatNow: ms.Store, Cho: cho}
	ds, err := replaydiff.KichBan4b1(filepath.Join(golden.OfflineDir(), "cart.muc.jsonl"))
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
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangGio}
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
