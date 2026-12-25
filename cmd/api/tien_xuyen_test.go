// cmd/api/tien_xuyen_test.go
//
// Go và Nest cùng ghi MỘT database ở các route lõi tiền của SP4b lát 3 (spec
// SP4b §8): lúc cắt dở, cổng gửi lại một IPN và nó rơi vào backend kia.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

func TestTien_WebhookXenKe(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "tien", "trading-ks4b3.sql")
	ds, err := replaydiff.DocMuc(filepath.Join(golden.OfflineDir(), "tien.muc.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	theoTen := map[string]golden.MucOffline{}
	for _, b := range ds {
		theoTen[b.Ten] = b.Buoc[0]
	}
	// kiem: trạng thái, version, số giao dịch WEBHOOK của payment và số dòng
	// lịch sử đơn do webhook ghi.
	kiem := func(ten, payment, muon string) {
		t.Helper()
		var co string
		if err := pool.QueryRow(context.Background(), `SELECT concat_ws(' ', p.status, p.version,
			(SELECT count(*) FROM trading.payment_transactions WHERE payment_id = p.id AND type = 'WEBHOOK'),
			(SELECT count(*) FROM trading.order_status_histories h JOIN trading.orders o ON o.id = h.order_id
			 WHERE o.group_id = p.group_id AND h.changed_by = 'PAYMENT_WEBHOOK'), p.metadata->'needsRefund')
			FROM trading.payments p WHERE p.id = $1`, "01900000-0000-7000-8000-000000d0"+payment).Scan(&co); err != nil {
			t.Fatalf("%s: %v", ten, err)
		}
		if co != muon {
			t.Errorf("%s: payment %s = %q, muốn %q", ten, payment, co, muon)
		}
	}

	for i, cong := range []string{"vnpay", "momo", "mock"} {
		c, status := string(rune('1'+i)), 200
		if cong == "momo" {
			status = 204
		}
		gui := func(ben replaydiff.Ben, ten, bienThe, muon string) {
			t.Helper()
			ph := guiGio(t, ben, cong+" "+ten, theoTen["tien-off-"+cong+"-"+bienThe], status)
			if cong != "momo" && !strings.Contains(string(ph.Than), `"Message":"`+muon+`"`) {
				t.Errorf("%s %s: %s, muốn %s", cong, ten, ph.Than, muon)
			}
		}
		gui(g, "Go trước", "dung-001", "Success")
		gui(n, "Nest nhận bản gửi lại", "dung-001", "Already processed")
		kiem(cong+" Go trước", c+"001", "COMPLETED 4 1 2")

		gui(n, "Nest trước", "hong-013", "Success")
		gui(g, "Go nhận bản gửi lại", "hong-013", "Already processed")
		kiem(cong+" Nest trước", c+"013", "FAILED 4 1 1")

		// Thu muộn: mỗi bản gửi lại thêm một giao dịch, như Nest với chính nó.
		gui(g, "Go thu muộn", "dung-004", "Already processed")
		gui(n, "Nest thu muộn", "dung-004", "Already processed")
		kiem(cong+" thu muộn", c+"004", "EXPIRED 5 2 0 true")

		// Hai bên nhận cùng lúc: đúng một bên ghi.
		var wg sync.WaitGroup
		for _, ben := range []replaydiff.Ben{g, n} {
			wg.Go(func() {
				ph, err := ben.Gui(context.Background(), theoTen["tien-off-"+cong+"-dung-007"])
				if err != nil || ph.Status != status {
					t.Errorf("%s song song: %v, status %d: %s", cong, err, ph.Status, ph.Than)
				}
			})
		}
		wg.Wait()
		kiem(cong+" song song", c+"007", "COMPLETED 4 1 1 true")
	}
}

// ── Đặt hàng ────────────────────────────────────────────────────────────────

const skuXuyen = "01900000-0000-7000-8000-0000000f0002" // 250001 đồng, shop c0002

// nguoiMua tạo n người mua có phiên và giỏ chọn sẵn một skuXuyen, trả sub của họ.
func nguoiMua(t *testing.T, g *replaydiff.BenGo, pool *pgxpool.Pool, dau string, n int) []string {
	t.Helper()
	ctx := context.Background()
	ds := make([]string, n)
	for i := range ds {
		sub := fmt.Sprintf("5b2c0000-0000-7000-8000-%s%010d", dau, i)
		ds[i] = sub
		if _, err := pool.Exec(ctx, `WITH u AS (INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!', now())),
			c AS (INSERT INTO trading.carts (user_id, status, updated_at) VALUES ($1, 'ACTIVE', now()) RETURNING id)
			INSERT INTO trading.cart_items (cart_id, shop_id, shop_name, sku_id, price, quantity, is_selected, updated_at)
			SELECT id, '01900000-0000-7000-8000-0000000c0002', 'Shop 2', $3, 250001, 1, true, now() FROM c`, sub, sub+"@xuyen.test", skuXuyen); err != nil {
			t.Fatal(err)
		}
		if err := testauth.SeedSession(ctx, g.Redis, "xuyen-"+sub, sub, "USER", time.UnixMilli(msXuyen), time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	// Làm ấm perms:USER: cache trống mà nhiều request cùng tới thì Nest có lúc trả
	// 403 oan (NB-049).
	guiGio(t, g, "làm ấm quyền", yeuCauTien(ds[0], "GET", "/payments/providers", "", nil), 200)
	return ds
}

func yeuCauTien(sub, method, path, khoa string, than any) golden.MucOffline {
	role, ct, sid := "USER", "application/json", "xuyen-"+sub
	m := golden.MucOffline{Module: "tien", Method: method, Path: "/api/v1" + path, Auth: &role, Sub: &sub, Sid: &sid, Csrf: "co", MsDongHo: msXuyen}
	if khoa != "" {
		m.IdemKey = &khoa
	}
	if than != nil {
		b, _ := json.Marshal(than)
		s := string(b)
		m.ContentType, m.Body = &ct, &s
	}
	return m
}

func datHangXuyen(sub, khoa string) golden.MucOffline {
	return yeuCauTien(sub, "POST", "/checkout", khoa, map[string]any{"shippingAddress": map[string]string{
		"recipientName": "A", "recipientPhone": "0901234567", "provinceCode": "1", "wardCode": "1", "addressLine": "a"}})
}

// truong đọc data.<ten> của thân trả lời.
func truong(t *testing.T, ph replaydiff.PhanHoi, ten string) string {
	t.Helper()
	var tv struct{ Data map[string]any }
	if err := json.Unmarshal(ph.Than, &tv); err != nil || tv.Data[ten] == nil {
		t.Fatalf("thân không có data.%s: %s", ten, ph.Than)
	}
	return fmt.Sprint(tv.Data[ten])
}

func docXuyen(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) (s string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return s
}

// 40 người tranh 10 món, nửa qua Go nửa qua Nest: đúng 10 đơn, không bao giờ giữ
// quá kho; người thua không mất gì trong giỏ. Dòng kho bị khoá tới khi cả hai
// backend đều có lượt đang chờ nó, để chúng thật sự tranh nhau (không khoá thì Go
// nhanh hơn, bán hết trước).
func TestCheckout_KhongBanQuaKho_GoVaNest(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "tien", "trading-ks4b3.sql")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE catalog.inventories SET total_stock = 10, reserved_stock = 0 WHERE sku_id = $1`, skuXuyen); err != nil {
		t.Fatal(err)
	}
	mua := nguoiMua(t, g, pool, "aa", 40)
	giu, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = giu.Rollback(ctx) }()
	if _, err := giu.Exec(ctx, `SELECT 1 FROM catalog.inventories WHERE sku_id = $1 FOR UPDATE`, skuXuyen); err != nil {
		t.Fatal(err)
	}
	cho := func(muon int) {
		t.Helper()
		for han := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
			var co int
			if err := g.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&co); err != nil {
				t.Fatal(err)
			}
			if co >= muon {
				return
			}
			if time.Now().After(han) {
				t.Fatalf("chỉ %d lượt chờ khoá kho, muốn %d", co, muon)
			}
		}
	}
	var mu sync.Mutex
	dem := map[string]int{}
	var wg sync.WaitGroup
	gui := func(ten string, ben replaydiff.Ben, ds []string) {
		for _, sub := range ds {
			wg.Go(func() {
				ph, err := ben.Gui(ctx, datHangXuyen(sub, "tranh-hang"))
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if ph.Status == 201 {
					dem[ten]++
				} else if ph.Status != 409 && ph.Status != 422 {
					t.Errorf("%s: %d %s", ten, ph.Status, ph.Than)
				}
			})
		}
	}
	gui("Nest", n, mua[:3])
	cho(3)
	gui("Go", g, mua[20:23])
	cho(6)
	gui("Nest", n, mua[3:20])
	gui("Go", g, mua[23:])
	if err := giu.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if dem["Go"]+dem["Nest"] != 10 || dem["Go"] == 0 || dem["Nest"] == 0 {
		t.Errorf("bán %v, muốn tổng 10 và cả hai cùng bán được", dem)
	}
	t.Logf("đơn theo backend: %v", dem)
	if co := docXuyen(t, pool, `SELECT concat_ws(' ', total_stock, reserved_stock, (SELECT count(*) FROM catalog.inventory_ledger WHERE change_type = 'RESERVE'),
		(SELECT min(balance_after) FROM catalog.inventory_ledger), (SELECT count(*) FROM trading.orders WHERE user_id::text LIKE '%-aa%'),
		(SELECT count(*) FROM trading.cart_items i JOIN trading.carts c ON c.id = i.cart_id WHERE c.user_id::text LIKE '%-aa%'))
		FROM catalog.inventories WHERE sku_id = $1`, skuXuyen); co != "10 10 10 0 10 30" {
		t.Errorf("kho, giữ, sổ, tồn thấp nhất, đơn, dòng giỏ còn = %s; muốn 10 10 10 0 10 30", co)
	}
}

// Đặt ở một backend, gửi lại cùng khoá ở backend kia: cùng nhóm đơn. Bấm cùng
// lúc ở hai backend: vẫn chỉ một đơn.
func TestCheckout_GuiLaiQuaBackendKia(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "tien", "trading-ks4b3.sql")
	mua := nguoiMua(t, g, pool, "bb", 12)
	for i, hai := range [][2]replaydiff.Ben{{g, n}, {n, g}} {
		dau := guiGio(t, hai[0], "lần đầu", datHangXuyen(mua[i], "gui-lai"), 201)
		sau := guiGio(t, hai[1], "gửi lại", datHangXuyen(mua[i], "gui-lai"), 201)
		if a, b := truong(t, dau, "groupId"), truong(t, sau, "groupId"); a != b {
			t.Errorf("chiều %d: nhóm %s rồi %s", i, a, b)
		}
		if a, b := string(replaydiff.ChuanID009(dau.Than)), string(replaydiff.ChuanID009(sau.Than)); a != b {
			t.Errorf("chiều %d: thân khác nhau\n %s\n %s", i, a, b)
		}
	}
	for _, sub := range mua[2:] {
		var wg sync.WaitGroup
		for _, ben := range []replaydiff.Ben{g, n} {
			wg.Go(func() {
				if _, err := ben.Gui(context.Background(), datHangXuyen(sub, "cung-luc")); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	if co := docXuyen(t, pool, `SELECT concat_ws(' ', count(*), count(DISTINCT user_id), (SELECT count(*) FROM catalog.inventory_ledger)) FROM trading.orders WHERE user_id::text LIKE '%-bb%'`); co != "12 12 12" {
		t.Errorf("đơn, người, sổ kho = %s; muốn 12 12 12", co)
	}
}

// Một lượt mua đi qua cả hai backend: đặt ở A, tạo payment ở B, IPN về A, B đọc
// ra COMPLETED và đơn PAID.
func TestTien_LuongTron(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "tien", "trading-ks4b3.sql")
	mua := nguoiMua(t, g, pool, "cc", 2)
	for i, hai := range [][2]replaydiff.Ben{{g, n}, {n, g}} {
		a, b, sub := hai[0], hai[1], mua[i]
		nhom := truong(t, guiGio(t, a, "đặt", datHangXuyen(sub, "luong-tron"), 201), "groupId")
		pay := guiGio(t, b, "tạo payment", yeuCauTien(sub, "POST", "/payments", "luong-tron-tra", map[string]string{"groupId": nhom, "provider": "VNPAY", "returnUrl": "http://localhost:3000/tra"}), 201)
		id := truong(t, pay, "paymentId")
		q := "vnp_Amount=28000100&vnp_ResponseCode=00&vnp_TransactionNo=LT" + fmt.Sprint(i) + "&vnp_TransactionStatus=00&vnp_TxnRef=" + id
		h := hmac.New(sha512.New, []byte("bi-mat-thu-vnpay-4b3"))
		h.Write([]byte(q))
		ipn := golden.MucOffline{Module: "tien", Method: "GET", Path: "/api/v1/webhooks/vnpay/ipn?" + q + "&vnp_SecureHash=" + hex.EncodeToString(h.Sum(nil)), MsDongHo: msXuyen}
		if ph := guiGio(t, a, "IPN", ipn, 200); !strings.Contains(string(ph.Than), `"RspCode":"00","Message":"Success"`) {
			t.Fatalf("chiều %d: IPN %s", i, ph.Than)
		}
		xem := guiGio(t, b, "xem payment", yeuCauTien(sub, "GET", "/payments/"+id, "", nil), 200)
		if st := truong(t, xem, "status"); st != "COMPLETED" {
			t.Errorf("chiều %d: payment %s", i, st)
		}
		if co := docXuyen(t, pool, `SELECT string_agg(status::text, ',') FROM trading.orders WHERE group_id = $1::text::uuid`, nhom); co != "PAID" {
			t.Errorf("chiều %d: đơn %s", i, co)
		}
	}
}
