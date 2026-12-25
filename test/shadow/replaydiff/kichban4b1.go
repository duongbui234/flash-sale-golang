package replaydiff

import (
	"fmt"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteCart4b1 là 7 route giỏ hàng của SP4b lát 1.
var RouteCart4b1 = []string{
	"GET /api/v1/cart",
	"GET /api/v1/cart/validation",
	"POST /api/v1/cart/items",
	"PATCH /api/v1/cart/items/{id}",
	"PATCH /api/v1/cart/items/{id}/select",
	"DELETE /api/v1/cart/items/{id}",
	"DELETE /api/v1/cart",
}

// SoBienTheMuc4b1: số dòng của cart.muc.jsonl (scripts/probe/sinh-muc-4b1.mjs).
const SoBienTheMuc4b1 = 268

// KichBan4b1: biến thể một bước của cart.muc.jsonl rồi chuỗi nhiều bước. Dòng
// giỏ mới lấy id bằng "{dong:N:đuôi skuId}" (thayDongGio).
func KichBan4b1(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteCart4b1 {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", file, r)
		}
	}
	if len(ds) != SoBienTheMuc4b1 || len(routes) != len(RouteCart4b1) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc4b1, len(RouteCart4b1))
	}

	const ms = 1794625445678
	ct := "application/json"
	buoc := func(method, path, body string) golden.MucOffline {
		role := "USER"
		m := golden.MucOffline{Module: "cart", Method: method, Path: "/api/v1" + path, Auth: &role, Csrf: "co", MsDongHo: ms}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	phien := func(n string, m golden.MucOffline) golden.MucOffline {
		uid := map[string]string{"user2": "049945", "user3": "049942", "user5": "049948", "user6": "049949"}[n]
		sub, sid := "5b2c0000-0000-7000-8000-000000"+uid, "off-"+n
		m.Sub, m.Sid = &sub, &sid
		return m
	}
	sau := func(giay int64, m golden.MucOffline) golden.MucOffline {
		m.MsDongHo += giay * 1000
		return m
	}
	sku := func(duoi string) string { return "01900000-0000-7000-8000-0000000" + duoi }
	const (
		b001 = "01900000-0000-7000-8000-00000000b001"
		b002 = "01900000-0000-7000-8000-00000000b002"
		b003 = "01900000-0000-7000-8000-00000000b003"
		b501 = "01900000-0000-7000-8000-00000000b501"
	)
	them := func(duoi string, so int) golden.MucOffline {
		return buoc("POST", "/cart/items", fmt.Sprintf(`{"skuId":"%s","quantity":%d}`, sku(duoi), so))
	}
	xem := func() golden.MucOffline { return buoc("GET", "/cart", "") }
	kiem := func() golden.MucOffline { return buoc("GET", "/cart/validation", "") }
	sua := func(id string, so, ver int) golden.MucOffline {
		return buoc("PATCH", "/cart/items/"+id, fmt.Sprintf(`{"quantity":%d,"expectedVersion":%d}`, so, ver))
	}
	chon := func(id string, c bool, ver int) golden.MucOffline {
		return buoc("PATCH", "/cart/items/"+id+"/select", fmt.Sprintf(`{"isSelected":%t,"expectedVersion":%d}`, c, ver))
	}
	xoa := func(id string) golden.MucOffline { return buoc("DELETE", "/cart/items/"+id, "") }
	don := func() golden.MucOffline { return buoc("DELETE", "/cart", "") }
	u2 := func(ms ...golden.MucOffline) []golden.MucOffline {
		for i := range ms {
			ms[i] = phien("user2", ms[i])
		}
		return ms
	}
	const moi = "{dong:0:f0001}" // dòng s1 thêm ở bước 0

	chuoi := []BienThe{
		{Ten: "gio-chuoi-vong-doi", Buoc: u2(them("f0001", 2), xem(), sua(moi, 3, 0), sua(moi, 4, 0),
			chon(moi, true, 1), kiem(), xoa(moi), xem())},
		{Ten: "gio-chuoi-them-hai-lan", Buoc: u2(them("f0001", 2), them("f0001", 3), xem())},
		{Ten: "gio-chuoi-them-hai-lan-version", Buoc: u2(them("f0001", 1), them("f0001", 1), sua(moi, 5, 0), sua(moi, 5, 1))},
		{Ten: "gio-chuoi-them-xoa-het-them-lai", Buoc: u2(them("f0002", 1), don(), them("f0002", 2), xem())},
		{Ten: "gio-chuoi-xoa-hai-lan", Buoc: []golden.MucOffline{xoa(b001), xoa(b001)}},
		{Ten: "gio-chuoi-xoa-roi-sua", Buoc: []golden.MucOffline{xoa(b001), sua(b001, 3, 0)}},
		{Ten: "gio-chuoi-don-roi-chon", Buoc: []golden.MucOffline{don(), chon(b001, false, 0)}},
		{Ten: "gio-chuoi-gio-moi-cung-gio", Buoc: u2(xem(), them("f0003", 1), xem())},
		{Ten: "gio-chuoi-cung-dong-ho", Buoc: u2(them("f0001", 1), them("f0002", 1), them("f0003", 1), sua(moi, 2, 0), xem())},
		{Ten: "gio-chuoi-cung-dong-ho-kiem", Buoc: u2(them("f0001", 1), them("f0002", 1), them("f0003", 1), sua(moi, 2, 0), kiem())},
		{Ten: "gio-chuoi-cung-dong-ho-doi-chon", Buoc: []golden.MucOffline{chon(b002, true, 3), chon(b003, true, 0), sua(b001, 4, 0), xem(), kiem()}},
		{Ten: "gio-chuoi-bo-chon-het-kiem", Buoc: u2(them("f0001", 1), chon(moi, false, 0), kiem())},
		{Ten: "gio-chuoi-them-sau-gio", Buoc: u2(them("f0001", 1), sau(60, them("f0002", 1)), sau(3600, sua(moi, 2, 0)), sau(7200, xem()))},
		{Ten: "gio-chuoi-gio-khoa-tao-moi", Buoc: []golden.MucOffline{phien("user3", xem()), phien("user3", them("f0001", 1)),
			phien("user3", xem()), phien("user3", kiem())}},
		{Ten: "gio-chuoi-gio-khoa-van-khoa", Buoc: []golden.MucOffline{phien("user3", them("f0001", 1)),
			phien("user3", xoa("01900000-0000-7000-8000-00000000b301"))}},
		{Ten: "gio-chuoi-hai-gio-them-sua", Buoc: []golden.MucOffline{phien("user5", them("f0001", 1)), phien("user5", xem()),
			phien("user5", sua(b501, 9, 1)), phien("user5", sua(b501, 9, 0))}},
		{Ten: "gio-chuoi-gia-giu-nguyen", Buoc: []golden.MucOffline{them("f0003", 1), kiem()}},
		{Ten: "gio-chuoi-gia-le", Buoc: u2(them("f0002", 3), sua("{dong:0:f0002}", 6, 0), kiem())},
		{Ten: "gio-chuoi-gia-lon", Buoc: u2(them("f0012", 99), them("f0001", 1), xem())},
		{Ten: "gio-chuoi-attributes", Buoc: u2(them("f0011", 1), chon("{dong:0:f0011}", false, 0), xem())},
		{Ten: "gio-chuoi-user6-sua-roi-kiem", Buoc: []golden.MucOffline{
			phien("user6", sua("01900000-0000-7000-8000-00000000b608", 6, 0)), phien("user6", kiem())}},
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}
