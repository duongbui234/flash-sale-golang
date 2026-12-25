// cmd/api/tien_xuyen_test.go
//
// Go và Nest cùng ghi MỘT database ở các route lõi tiền của SP4b lát 3 (spec
// SP4b §8): lúc cắt dở, cổng gửi lại một IPN và nó rơi vào backend kia.
package main

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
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
