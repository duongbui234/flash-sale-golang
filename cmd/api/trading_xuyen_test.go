// cmd/api/trading_xuyen_test.go
//
// Go và Nest cùng đọc MỘT database và một Redis (SP4b lát 2): lúc cắt dở, trang
// sau của một danh sách và cache thống kê có thể do backend kia phục vụ.
package main

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
)

func docTrading(role, sub, sid, path string) golden.MucOffline {
	m := golden.MucOffline{Module: "trading", Method: "GET", Path: "/api/v1" + path, Auth: &role, Csrf: "khong", MsDongHo: msXuyen}
	if sub != "" {
		m.Sub, m.Sid = &sub, &sid
	}
	return m
}

// TestTrading_LatTrangXenKe: 25 đơn của user3, 10 đơn đầu cùng created_at,
// limit=3: trang lẻ lấy con trỏ của Go, trang chẵn của Nest. Mỗi trang gọi cả
// hai bên và so từng byte; gộp lại đủ 25 đơn, không lặp.
func TestTrading_LatTrangXenKe(t *testing.T) {
	n, g, _ := moHaiBenChungDB(t, "trading", "trading-ks4b2.sql")
	thay := map[string]bool{}
	conTro := ""
	for trang := 1; ; trang++ {
		if trang > 9 {
			t.Fatalf("quá 9 trang, đã thấy %d đơn", len(thay))
		}
		path := "/orders?limit=3"
		if conTro != "" {
			path += "&cursor=" + url.QueryEscape(conTro)
		}
		m := docTrading("USER", "5b2c0000-0000-7000-8000-000000049942", "off-user3", path)
		phG := guiGio(t, g, "Go", m, 200)
		phN := guiGio(t, n, "Nest", m, 200)
		if string(phG.Than) != string(phN.Than) {
			t.Fatalf("trang %d lệch\n N %s\n G %s", trang, phN.Than, phG.Than)
		}
		ph := phG
		if trang%2 == 0 {
			ph = phN
		}
		var than struct {
			Data struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
				HasMore    bool    `json:"hasMore"`
				NextCursor *string `json:"nextCursor"`
			} `json:"data"`
		}
		if err := json.Unmarshal(ph.Than, &than); err != nil {
			t.Fatal(err)
		}
		for _, d := range than.Data.Items {
			if thay[d.ID] {
				t.Fatalf("trang %d lặp đơn %s", trang, d.ID)
			}
			thay[d.ID] = true
		}
		if than.Data.HasMore != (than.Data.NextCursor != nil) {
			t.Fatalf("trang %d: hasMore và nextCursor không khớp: %s", trang, ph.Than)
		}
		if than.Data.NextCursor == nil {
			break
		}
		conTro = *than.Data.NextCursor
	}
	if len(thay) != 25 {
		t.Fatalf("thấy %d đơn, muốn 25", len(thay))
	}
}

// TestTrading_CacheThongKeChung: hai bên dùng chung key stats:seller:<userId>.
// Nest vẫn là bên đổi trạng thái đơn tới lát 4 và xoá cache bằng DEL key đó.
func TestTrading_CacheThongKeChung(t *testing.T) {
	n, g, pool := moHaiBenChungDB(t, "trading", "trading-ks4b2.sql")
	ctx := context.Background()
	m := docTrading("SELLER", "", "", "/orders/seller/stats")
	key := "stats:seller:" + replaydiff.UID["SELLER"]
	xem := func(ben replaydiff.Ben, ten string) string { return string(guiGio(t, ben, ten, m, 200).Than) }

	cu := xem(n, "Nest tính")
	if _, err := pool.Exec(ctx, `UPDATE trading.orders SET status = 'PROCESSING' WHERE id = '01900000-0000-7000-8000-000000a00001'`); err != nil {
		t.Fatal(err)
	}
	if got := xem(g, "Go đọc cache của Nest"); got != cu {
		t.Fatalf("Go không đọc cache của Nest\n N %s\n G %s", cu, got)
	}
	if xoa, err := g.Redis.Del(ctx, key).Result(); err != nil || xoa != 1 {
		t.Fatalf("DEL %s = %d, %v: Nest ghi cache ở key khác", key, xoa, err)
	}
	moi := xem(g, "Go tính lại")
	if moi == cu {
		t.Fatalf("Go trả số cũ sau DEL: %s", moi)
	}
	// Đổi DB lần nữa mà không DEL: Nest trả moi thì chắc chắn đọc cache của Go.
	if _, err := pool.Exec(ctx, `UPDATE trading.orders SET status = 'PAID' WHERE id = '01900000-0000-7000-8000-000000a00001'`); err != nil {
		t.Fatal(err)
	}
	if got := xem(n, "Nest đọc cache của Go"); got != moi {
		t.Fatalf("Nest không đọc cache của Go\n G %s\n N %s", moi, got)
	}
}
