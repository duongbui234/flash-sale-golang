package replaydiff

import (
	"fmt"
	"slices"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteTrading4b2 là 13 route chỉ đọc của SP4b lát 2.
var RouteTrading4b2 = []string{
	"GET /api/v1/orders",
	"GET /api/v1/orders/seller/stats",
	"GET /api/v1/orders/{id}",
	"GET /api/v1/orders/{id}/timeline",
	"GET /api/v1/payments/providers",
	"GET /api/v1/payments/{id}",
	"GET /api/v1/admin/payments",
	"GET /api/v1/admin/payments/{id}/transactions",
	"GET /api/v1/refund-requests/me",
	"GET /api/v1/refund-requests/{id}",
	"GET /api/v1/admin/refund-requests",
	"GET /api/v1/admin/refund-requests/{id}",
	"GET /api/v1/webhooks/vnpay/return",
}

// SoBienTheMuc4b2: số dòng của trading.muc.jsonl (scripts/probe/sinh-muc-4b2.mjs).
const SoBienTheMuc4b2 = 543

// KichBan4b2: biến thể một bước của trading.muc.jsonl rồi chuỗi nhiều bước:
// lật hết trang bằng nextCursor của chính bên đang chạy, thống kê đọc lại từ
// cache, và vượt giới hạn tần suất.
func KichBan4b2(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		if !slices.Contains(RouteTrading4b2, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route] = true
	}
	if len(ds) != SoBienTheMuc4b2 || len(routes) != len(RouteTrading4b2) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc4b2, len(RouteTrading4b2))
	}

	const (
		ms   = 1794625445678
		goc  = "01900000-0000-7000-8000-"
		pay1 = goc + "000000d00001"
	)
	xem := func(role, path string) golden.MucOffline {
		return golden.MucOffline{Module: "trading", Method: "GET", Path: "/api/v1" + path, Auth: &role, Csrf: "khong", MsDongHo: ms}
	}
	user3 := func(path string) golden.MucOffline {
		sub, sid := "5b2c0000-0000-7000-8000-000000049942", "off-user3"
		m := xem("USER", path)
		m.Sub, m.Sid = &sub, &sid
		return m
	}
	// latTrang: trang 1 rồi soTrang − 1 trang sau, mỗi trang nối bằng nextCursor
	// của trang ngay trước.
	latTrang := func(ten string, soTrang int, path string, gui func(string) golden.MucOffline) BienThe {
		b := BienThe{Ten: ten, Buoc: []golden.MucOffline{gui(path)}}
		for i := 1; i < soTrang; i++ {
			b.Buoc = append(b.Buoc, gui(fmt.Sprintf("%s&cursor={nextCursor:%d}", path, i-1)))
		}
		return b
	}
	lap := func(ten string, lan int, m golden.MucOffline) BienThe {
		return BienThe{Ten: ten, Buoc: slices.Repeat([]golden.MucOffline{m}, lan)}
	}
	cua := func(role string) func(string) golden.MucOffline {
		return func(path string) golden.MucOffline { return xem(role, path) }
	}
	khach := xem("USER", "/webhooks/vnpay/return?vnp_TxnRef=p1")
	khach.Auth = nil
	seller, stats := cua("SELLER"), "/orders/seller/stats"
	quaGio := seller(stats)
	quaGio.MsDongHo += 24 * 3600 * 1000

	chuoi := []BienThe{
		latTrang("gd-chuoi-lat-don-user3", 9, "/orders?limit=3", user3),
		latTrang("gd-chuoi-lat-don-user3-loc", 4, "/orders?limit=2&statuses=PAID,PROCESSING", user3),
		latTrang("gd-chuoi-lat-don-shop", 9, "/orders?scope=seller&limit=3", seller),
		latTrang("gd-chuoi-lat-hoan-toi", 4, "/refund-requests/me?limit=3", cua("USER")),
		latTrang("gd-chuoi-lat-hoan-admin", 5, "/admin/refund-requests?limit=3", cua("ADMIN")),
		{Ten: "gd-chuoi-thong-ke-hai-lan", Buoc: []golden.MucOffline{seller(stats), seller(stats)}},
		{Ten: "gd-chuoi-thong-ke-cache-khi-mai", Buoc: []golden.MucOffline{seller(stats), quaGio}},
		lap("gd-chuoi-429-cong", 61, xem("USER", "/payments/providers")),
		lap("gd-chuoi-429-thanh-toan", 61, xem("USER", "/payments/"+pay1)),
		lap("gd-chuoi-429-admin", 31, xem("ADMIN", "/admin/payments?limit=1")),
		lap("gd-chuoi-429-vnpay", 31, khach),
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}
