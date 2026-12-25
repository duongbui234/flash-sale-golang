// cmd/api/cart_xuyen_test.go
//
// Go và Nest cùng ghi MỘT database (spec SP4b §8): trạng thái lúc cắt dở từng
// route giỏ hàng, khi request của một người dùng rơi vào hai backend.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const msXuyen int64 = 1794625445678

// moHaiBenChungDB dựng app Nest offline (p-offline --module) và router Go trên
// CÙNG một database đã nạp seed, cùng Redis DB 15 (phiên đã đặt) và cùng đồng
// hồ msXuyen. Audit và IPN mock của Go được chờ xong trước khi đóng pool.
func moHaiBenChungDB(t *testing.T, module, seed string) (*replaydiff.BenNest, *replaydiff.BenGo, *pgxpool.Pool) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua kiểm chéo Nest ở chế độ -short")
	}
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	if _, err := os.Stat(filepath.Join(be, "dist", "modules")); err != nil {
		if os.Getenv("RUN_REPLAYDIFF") == "1" {
			t.Fatal(err)
		}
		t.Skipf("KHÔNG CHẠY — thiếu dist NestJS (CI không có): %v", err)
	}
	ctx := context.Background()
	rdb := testredis.DB15(t)
	db, pool := moDatabaseReplay(t)
	testdb.NapSeed(t, db, seed)
	n := replaydiff.MoAppNest(t, "../..", module, db.URL)
	d := testDeps()
	cfg := *d.Cfg
	cfg.Env, cfg.JWTSecret, cfg.JWTRefreshSecret = "development", secretCIAccess, secretCIRefresh
	datCongThu(&cfg)
	d.Cfg, d.Pool, d.Redis, d.Quyen = &cfg, pool, rdb, nil
	d.Now = func() time.Time { return time.UnixMilli(msXuyen).UTC() }
	d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	var viec []func(context.Context) error
	d.ChoPha2 = func(name string, f func(context.Context) error) {
		if name == "drain-audit" || name == "drain-mock-payment" {
			viec = append(viec, f)
		}
	}
	cho := func(ctx context.Context) error {
		for _, f := range viec {
			if err := f(ctx); err != nil {
				return err
			}
		}
		return nil
	}
	srv := httptest.NewServer(buildRouter(d))
	t.Cleanup(func() {
		srv.Close()
		if err := cho(ctx); err != nil {
			t.Error(err)
		}
	})
	g := &replaydiff.BenGo{URL: srv.URL, Pool: pool, Redis: rdb, Seed: seed, DatNow: func(int64) {}, Cho: cho}
	// Xoa một lần: nạp lại seed và đặt phiên Redis; sau đó không xoá nữa.
	if err := g.Xoa(ctx); err != nil {
		t.Fatal(err)
	}
	if err := n.DatDongHo(msXuyen); err != nil {
		t.Fatal(err)
	}
	return n, g, pool
}

// yeuCauGio là request giỏ hàng của user2 (049945, seed không có giỏ) hoặc,
// khi user2 = false, của USER 049941.
func yeuCauGio(user2 bool, method, path, body string) golden.MucOffline {
	role, ct := "USER", "application/json"
	m := golden.MucOffline{Module: "cart", Method: method, Path: "/api/v1/cart" + path, Auth: &role, Csrf: "co", MsDongHo: msXuyen}
	if user2 {
		sub, sid := "5b2c0000-0000-7000-8000-000000049945", "off-user2"
		m.Sub, m.Sid = &sub, &sid
	}
	if body != "" {
		m.ContentType, m.Body = &ct, &body
	}
	return m
}

func guiGio(t *testing.T, ben replaydiff.Ben, ten string, m golden.MucOffline, status int) replaydiff.PhanHoi {
	t.Helper()
	ph, err := ben.Gui(context.Background(), m)
	if err != nil {
		t.Fatalf("%s: %v", ten, err)
	}
	if ph.Status != status {
		t.Fatalf("%s: status %d, muốn %d: %s", ten, ph.Status, status, ph.Than)
	}
	return ph
}

// TestCart_XenKeGoNest: một người dùng, request xen kẽ hai backend; version và
// nội dung giỏ bên này ghi thì bên kia thấy đúng.
func TestCart_XenKeGoNest(t *testing.T) {
	n, g, _ := moHaiBenChungDB(t, "cart", "cart-ks4b1.sql")
	const s1 = "01900000-0000-7000-8000-0000000f0001"

	them := guiGio(t, n, "Nest thêm s1×2", yeuCauGio(true, "POST", "/items", `{"skuId":"`+s1+`","quantity":2}`), 201)
	dong := replaydiff.ThayIDBuoc("{dong:0:f0001}", []replaydiff.PhanHoi{them})
	if dong == "khong-co-id" {
		t.Fatalf("không thấy dòng s1: %s", them.Than)
	}
	guiGio(t, g, "Go sửa thành 5", yeuCauGio(true, "PATCH", "/items/"+dong, `{"quantity":5,"expectedVersion":0}`), 200)
	guiGio(t, n, "Nest bỏ chọn", yeuCauGio(true, "PATCH", "/items/"+dong+"/select", `{"isSelected":false,"expectedVersion":1}`), 200)

	xemN := guiGio(t, n, "Nest xem", yeuCauGio(true, "GET", "", ""), 200)
	xemG := guiGio(t, g, "Go xem", yeuCauGio(true, "GET", "", ""), 200)
	if string(xemN.Than) != string(xemG.Than) {
		t.Fatalf("GET /cart lệch\n N %s\n G %s", xemN.Than, xemG.Than)
	}
	for _, muon := range []string{`"quantity":5`, `"isSelected":false`, `"version":2`, `"lineTotal":"500000.0000"`} {
		if !strings.Contains(string(xemG.Than), muon) {
			t.Errorf("giỏ thiếu %s: %s", muon, xemG.Than)
		}
	}

	cu := guiGio(t, g, "Go sửa version cũ", yeuCauGio(true, "PATCH", "/items/"+dong, `{"quantity":7,"expectedVersion":0}`), 409)
	if !strings.Contains(string(cu.Than), `"code":"CART_ITEM_VERSION_CONFLICT"`) {
		t.Fatalf("409 sai mã: %s", cu.Than)
	}
	guiGio(t, n, "Nest xoá dòng", yeuCauGio(true, "DELETE", "/items/"+dong, ""), 200)
	sau := guiGio(t, g, "Go xem sau xoá", yeuCauGio(true, "GET", "", ""), 200)
	if strings.Contains(string(sau.Than), dong) || !strings.Contains(string(sau.Than), `"totalItemCount":0`) {
		t.Fatalf("Go còn thấy dòng đã xoá: %s", sau.Than)
	}
}

// TestCart_DuaGoNest: hai backend sửa cùng một dòng, cùng version, cùng lúc —
// mỗi vòng đúng một bên thắng, không mất cập nhật. Để hai bên tranh nhau thật
// (Go nhanh hơn Nest, gửi trần thì Go luôn xong trước khi Nest kịp đọc), một
// transaction thứ ba giữ khoá dòng tới khi cả hai cùng chờ ở UPDATE; thứ tự
// vào hàng chờ đổi theo vòng nên mỗi bên thắng một nửa.
func TestCart_DuaGoNest(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "cart", "cart-ks4b1.sql")
	ctx := context.Background()
	const dong = "01900000-0000-7000-8000-00000000b001" // s1 của USER 049941, version 0
	const vong = 20
	ten := []string{"Go", "Nest"}
	ben := []replaydiff.Ben{g, n}
	so := []int{3, 4}
	for v := range vong {
		khoa, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := khoa.Exec(ctx, `SELECT 1 FROM trading.cart_items WHERE id = $1 FOR UPDATE`, dong); err != nil {
			t.Fatal(err)
		}
		var ph [2]replaydiff.PhanHoi
		var loi [2]error
		var wg sync.WaitGroup
		truoc := v % 2 // bên vào hàng chờ trước
		for thu, i := range []int{truoc, 1 - truoc} {
			m := yeuCauGio(false, "PATCH", "/items/"+dong, fmt.Sprintf(`{"quantity":%d,"expectedVersion":%d}`, so[i], v))
			wg.Add(1)
			go func() {
				defer wg.Done()
				ph[i], loi[i] = ben[i].Gui(ctx, m)
			}()
			choKetKhoa(t, pool, thu+1)
		}
		if err := khoa.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		for i, err := range loi {
			if err != nil {
				t.Fatalf("vòng %d %s: %v", v, ten[i], err)
			}
		}
		thang, thua := truoc, 1-truoc
		if ph[thang].Status != 200 || ph[thua].Status != 409 {
			t.Fatalf("vòng %d: %s (tới trước) %d, %s %d, muốn 200 và 409\n %s\n %s",
				v, ten[thang], ph[thang].Status, ten[thua], ph[thua].Status, ph[thang].Than, ph[thua].Than)
		}
		var than struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(ph[thua].Than, &than); err != nil || than.Code != "CART_ITEM_VERSION_CONFLICT" {
			t.Fatalf("vòng %d: bên thua trả %s", v, ph[thua].Than)
		}
		var soLuong, phienBan int
		if err := pool.QueryRow(ctx,
			`SELECT quantity, version FROM trading.cart_items WHERE id = $1`, dong).Scan(&soLuong, &phienBan); err != nil {
			t.Fatal(err)
		}
		if soLuong != so[thang] || phienBan != v+1 {
			t.Fatalf("vòng %d: DB quantity %d version %d, muốn %d và %d", v, soLuong, phienBan, so[thang], v+1)
		}
	}
}

// choKetKhoa chờ tới khi database thử có đúng muon phiên đang chờ khoá.
func choKetKhoa(t *testing.T, pool *pgxpool.Pool, muon int) {
	t.Helper()
	han := time.Now().Add(10 * time.Second)
	for {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == muon {
			return
		}
		if time.Now().After(han) {
			t.Fatalf("chờ %d phiên kẹt khoá quá 10 s, đang có %d", muon, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
