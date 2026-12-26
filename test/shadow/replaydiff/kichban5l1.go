package replaydiff

import (
	"fmt"
	"slices"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteFlashDoc5l1 là ba route đọc của SP5 lát 1.
var RouteFlashDoc5l1 = []string{
	"GET /api/v1/products/skus/search",
	"GET /api/v1/flash-sale/campaigns",
	"GET /api/v1/flash-sale/campaigns/{idOrSlug}",
}

// SoBienTheMuc5l1: số dòng của flash-doc.muc.jsonl (scripts/probe/sinh-muc-5l1.mjs).
const SoBienTheMuc5l1 = 155

// KichBan5l1: biến thể một bước của flash-doc.muc.jsonl rồi vượt giới hạn tần suất
// của từng route (mặc định 100 lượt mỗi phút, theo user hay IP).
func KichBan5l1(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		if !slices.Contains(RouteFlashDoc5l1, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route] = true
	}
	if len(ds) != SoBienTheMuc5l1 || len(routes) != len(RouteFlashDoc5l1) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc5l1, len(RouteFlashDoc5l1))
	}
	user := "USER"
	for i, c := range []struct {
		ten, path string
		auth      *string
	}{
		{"fd-chuoi-429-sku", "/products/skus/search?limit=1", &user},
		{"fd-chuoi-429-danh-sach", "/flash-sale/campaigns?limit=1", nil},
		{"fd-chuoi-429-chi-tiet", "/flash-sale/campaigns/hen", nil},
	} {
		m := golden.MucOffline{Module: "flash-doc", Method: "GET", Path: "/api/v1" + c.path, Auth: c.auth, Csrf: "khong", MsDongHo: 1794625445678}
		ds = append(ds, BienThe{Ten: c.ten, Route: RouteFlashDoc5l1[i], Buoc: slices.Repeat([]golden.MucOffline{m}, 101)})
	}
	return ds, nil
}
