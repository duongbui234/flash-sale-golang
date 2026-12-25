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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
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

var bangTrading = []replaydiff.Bang{
	{Ten: "trading.orders", SapTheo: []string{"id"}},
	{Ten: "trading.order_items", SapTheo: []string{"id"}},
	{Ten: "trading.order_status_histories", SapTheo: []string{"id"}},
	{Ten: "trading.payments", SapTheo: []string{"id"}},
	{Ten: "trading.payment_transactions", SapTheo: []string{"id"}},
	{Ten: "trading.refund_requests", SapTheo: []string{"id"}},
}

// bangTien là mọi bảng mà lát 3 đụng tới (mục tien của p-offline.mjs).
var bangTien = append([]replaydiff.Bang{
	{Ten: "trading.carts", SapTheo: []string{"id"}},
	{Ten: "trading.cart_items", SapTheo: []string{"id"}},
	{Ten: "trading.saga_states", SapTheo: []string{"id"}},
	{Ten: "catalog.inventories", SapTheo: []string{"id"}},
	{Ten: "catalog.inventory_ledger", SapTheo: []string{"id"}},
	{Ten: "marketing.coupons", SapTheo: []string{"id"}},
	{Ten: "marketing.voucher_wallets", SapTheo: []string{"id"}},
	{Ten: "marketing.payment_discounts", SapTheo: []string{"id"}},
	{Ten: "platform.outbox_events", SapTheo: []string{"id"}},
	{Ten: "platform.idempotency_keys", SapTheo: []string{"user_id", "endpoint", "key"}},
	{Ten: "platform.audit_logs", SapTheo: []string{"id"}},
}, bangTrading...)

// TestReplaydiff_4b1: 7 route giỏ hàng — CartService và CartValidationService
// thật của Nest so với module trading/cart trên seed cart-ks4b1.sql (+
// cart-ks4b1.redis.json).
func TestReplaydiff_4b1(t *testing.T) {
	replaydiff4b(t, "cart", "cart-ks4b1.sql", bangGio, replaydiff.KichBan4b1)
}

// TestReplaydiff_4b2: 13 route chỉ đọc của đơn, thanh toán, hoàn tiền — service
// thật của ba module Nest so với trading/{order,payment,refund} trên seed
// trading-ks4b2.sql (+ trading-ks4b2.redis.json). bangTrading chứng minh không
// bên nào ghi; cache thống kê nằm trong phần so Redis. Node chạy cùng TZ với
// process test ⇒ Loc nil (time.Local).
func TestReplaydiff_4b2(t *testing.T) {
	replaydiff4b(t, "trading", "trading-ks4b2.sql", bangTrading, replaydiff.KichBan4b2)
}

// TestReplaydiff_4b3: route lõi tiền (preview-discount, ba IPN) trên seed
// trading-ks4b3.sql (+ trading-ks4b3.redis.json).
func TestReplaydiff_4b3(t *testing.T) {
	replaydiff4b(t, "tien", "trading-ks4b3.sql", bangTien, replaydiff.KichBan4b3)
}

// datBiMatCongThu đặt bí mật thử của ba cổng (mục tien của p-offline.mjs).
func datBiMatCongThu(c *config.Config) {
	khoa, biMat := "khoa-truy-cap-thu", "bi-mat-thu-momo-4b3"
	c.VNPayHashSecret, c.MockHashSecret = "bi-mat-thu-vnpay-4b3", "bi-mat-thu-mock-4b3"
	c.MoMoAccessKey, c.MoMoSecretKey = &khoa, &biMat
}

func replaydiff4b(t *testing.T, module, seed string, bangDump []replaydiff.Bang, kichBan func(string) ([]replaydiff.BienThe, error)) {
	t.Helper()
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	dbN, poolN := moDatabaseReplay(t)
	dbG, poolG := moDatabaseReplay(t)
	testdb.NapSeed(t, dbN, seed)
	testdb.NapSeed(t, dbG, seed)
	n := replaydiff.MoAppNest(t, "../..", module, dbN.URL)
	var ms atomic.Int64
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	datBiMatCongThu(&cfg)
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
	g := &replaydiff.BenGo{URL: srv.URL, Pool: poolG, Redis: rdb, Seed: seed, DatNow: ms.Store, Cho: cho}
	ds, err := kichBan(filepath.Join(golden.OfflineDir(), module+".muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	// REPLAYDIFF_ROUTE=<đoạn của route>: chỉ chạy các route đó, để chia một lượt
	// dài ra nhiều process (mỗi process một Redis riêng).
	if loc := os.Getenv("REPLAYDIFF_ROUTE"); loc != "" {
		ds = slices.DeleteFunc(ds, func(b replaydiff.BienThe) bool { return !strings.Contains(b.Route, loc) })
		if len(ds) == 0 {
			t.Fatalf("REPLAYDIFF_ROUTE=%q không khớp route nào", loc)
		}
	}
	toiThieu := 100
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_ROUTE"); s != "" { // chạy thử nhanh khi dò lệch
		fmt.Sscan(s, &toiThieu)
	}
	moiBienThe := 5
	if s := os.Getenv("REPLAYDIFF_TOI_THIEU_BIEN_THE"); s != "" {
		fmt.Sscan(s, &moiBienThe)
	}
	st := replaydiff.NoiTrangThai{PoolN: poolN, PoolG: poolG, Redis: rdb, Bang: bangDump}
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
