// cmd/api/quantri_xuyen_test.go
//
// SP5 lát 3: Go và Nest offline chung một DB, admin bấm chồng nhau và lệnh chia ngẫu
// nhiên cho hai bên. Bật bằng RUN_REPLAYDIFF=1 (cần Node + dist NestJS).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

func TestQuanTri_GoVaNest(t *testing.T) {
	if os.Getenv("RUN_REPLAYDIFF") != "1" {
		t.Skip("cần RUN_REPLAYDIFF=1, Node dist, PG, Redis DB15")
	}
	const (
		ms  = 1794625445678
		goc = "01900000-0000-7000-8000-"
	)
	ctx := context.Background()
	rdb := testredis.DB15(t)
	db, pool := moDatabaseReplay(t)
	n := replaydiff.MoAppNest(t, "../..", "flash-quantri", db.URL)
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	datCongThu(&cfg)
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, pool, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(ms).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	var drain []func(context.Context) error
	d.ChoPha2 = func(ten string, f func(context.Context) error) {
		if ten == "drain-audit" {
			drain = append(drain, f)
		}
	}
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(srv.Close)
	g := &replaydiff.BenGo{URL: srv.URL, Pool: pool, Redis: rdb, Seed: "flash-quantri.sql", DatNow: func(int64) {}}
	if err := g.Xoa(ctx); err != nil { // nạp seed và đặt phiên, dùng chung cho cả hai bên
		t.Fatal(err)
	}
	if err := n.DatDongHo(ms); err != nil {
		t.Fatal(err)
	}

	hat := rand.Uint64()
	t.Logf("hạt giống %d", hat)
	rng := rand.New(rand.NewPCG(hat, 1))
	role, ct := "ADMIN", "application/json"
	goi := func(ben replaydiff.Ben, method, path, than string) replaydiff.PhanHoi {
		m := golden.MucOffline{Module: "flash-quantri", Method: method, Path: "/api/v1/flash-sale/campaigns" + path, Auth: &role, Csrf: "co", MsDongHo: ms}
		if than != "" {
			m.Body, m.ContentType = &than, &ct
		}
		ph, err := ben.Gui(ctx, m)
		if err != nil {
			t.Error(err)
		}
		return ph
	}
	skus := []string{goc + "0000000f0001", goc + "0000000f0002", goc + "0000000f0003", goc + "0000000f0008"}
	soTao := 0
	taoMoi := func() string {
		soTao++
		ph := goi(g, "POST", "", fmt.Sprintf(`{"name":"Đua","slug":"dua-%d","startTime":"2026-12-01T00:00:00Z","endTime":"2026-12-02T00:00:00Z"}`, soTao))
		var kq struct{ Data struct{ ID string } }
		if err := json.Unmarshal(ph.Than, &kq); err != nil || kq.Data.ID == "" {
			t.Fatalf("tạo chiến dịch: %d %s", ph.Status, ph.Than)
		}
		return kq.Data.ID
	}
	cds := []string{taoMoi(), taoMoi(), taoMoi()}
	var (
		khoa               sync.Mutex
		ok                 = map[string]int{}
		hong               = map[string]int{}
		benTen             = []string{"Go", "Nest"}
		bens               = []replaydiff.Ben{g, n}
		deadlockTruoc, sau int64
	)
	demDeadlock := func() (x int64) {
		if err := pool.QueryRow(ctx, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`).Scan(&x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	deadlockTruoc = demDeadlock()
	for vong := range 150 {
		if ds, err := rdb.Keys(ctx, appredis.Keys.RateLimit("*", "*")).Result(); err != nil {
			t.Fatal(err)
		} else if len(ds) > 0 {
			rdb.Del(ctx, ds...)
		}
		var wg sync.WaitGroup
		for range 8 {
			ben, cd, lam, p := rng.IntN(2), cds[rng.IntN(len(cds))], rng.IntN(10), rng.Perm(len(skus))
			suat := 1 + rng.IntN(20)
			wg.Go(func() {
				var ph replaydiff.PhanHoi
				viec := ""
				switch {
				case lam == 0:
					viec, ph = "sửa", goi(bens[ben], "PATCH", "/"+cd, `{"name":"Đổi tên"}`)
				case lam <= 4:
					mot := func(i int) map[string]any {
						return map[string]any{"skuId": skus[i], "flashSalePrice": "5", "allocatedStock": suat}
					}
					b, _ := json.Marshal(map[string]any{"items": []any{mot(p[0]), mot(p[1])}})
					viec, ph = "thêm", goi(bens[ben], "POST", "/"+cd+"/items", string(b))
				case lam <= 6:
					var item string
					if pool.QueryRow(ctx, `SELECT id::text FROM marketing.flash_sale_items WHERE campaign_id = $1 LIMIT 1`, cd).Scan(&item) != nil {
						return
					}
					viec, ph = "xoá", goi(bens[ben], "DELETE", "/"+cd+"/items/"+item, "")
				case lam == 7:
					viec, ph = "lên lịch", goi(bens[ben], "POST", "/"+cd+"/schedule", "")
				default:
					viec, ph = "huỷ", goi(bens[ben], "POST", "/"+cd+"/cancel", "")
				}
				khoa.Lock()
				defer khoa.Unlock()
				switch {
				case ph.Status < 300:
					ok[benTen[ben]+" "+viec]++
				case ph.Status >= http.StatusInternalServerError:
					hong[benTen[ben]+" "+viec]++
				case ph.Status == http.StatusUnauthorized || ph.Status == http.StatusForbidden || ph.Status == http.StatusTooManyRequests:
					t.Errorf("vòng %d: %s %s trả %d %s", vong, benTen[ben], viec, ph.Status, ph.Than)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
		for _, sku := range skus {
			var tong, giu, muon, am int
			if err := pool.QueryRow(ctx, `SELECT i.flash_sale_stock + i.flash_sale_reserved + i.flash_sale_sold, i.flash_sale_reserved,
				(SELECT coalesce(sum(t.allocated_stock - t.sold_count), 0)::int FROM marketing.flash_sale_items t
				 JOIN marketing.flash_sale_campaigns c ON c.id = t.campaign_id WHERE t.sku_id = i.sku_id AND c.status NOT IN ('ENDED', 'CANCELLED')),
				least(i.flash_sale_stock, i.flash_sale_reserved, i.flash_sale_sold)
				FROM catalog.inventories i WHERE i.sku_id = $1`, sku).Scan(&tong, &giu, &muon, &am); err != nil {
				t.Fatal(err)
			}
			if tong != 100 || giu != muon || am < 0 {
				t.Fatalf("vòng %d, SKU %s: tổng %d, giữ %d, item %d, nhỏ nhất %d", vong, sku, tong, giu, muon, am)
			}
		}
		for i, cd := range cds {
			var tt string
			if err := pool.QueryRow(ctx, `SELECT status::text FROM marketing.flash_sale_campaigns WHERE id = $1`, cd).Scan(&tt); err != nil {
				t.Fatal(err)
			}
			if tt == "CANCELLED" || tt == "SCHEDULED" && rng.IntN(3) == 0 {
				cds[i] = taoMoi()
			}
		}
	}
	for _, f := range drain {
		if err := f(ctx); err != nil {
			t.Error(err)
		}
	}
	time.Sleep(1500 * time.Millisecond) // thống kê của Postgres ghi trễ
	sau = demDeadlock()
	soHong := 0
	for _, x := range hong {
		soHong += x
	}
	t.Logf("thành công %v; 500: %v; Postgres báo %d deadlock", ok, hong, sau-deadlockTruoc)
	if int64(soHong) > sau-deadlockTruoc {
		t.Errorf("%d lượt 500 mà chỉ có %d deadlock", soHong, sau-deadlockTruoc)
	}
	for _, ben := range benTen {
		for _, viec := range []string{"thêm", "huỷ", "lên lịch"} {
			if ok[ben+" "+viec] < 3 {
				t.Errorf("%s %s chỉ thành công %d lần", ben, viec, ok[ben+" "+viec])
			}
		}
	}
}
