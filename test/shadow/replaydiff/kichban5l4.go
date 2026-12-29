package replaydiff

import (
	"fmt"
	"slices"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteFlashMua5l4 là ba route người mua của SP5 lát 4.
var RouteFlashMua5l4 = []string{
	"POST /api/v1/flash-sale/campaigns/{id}/queue/join",
	"GET /api/v1/flash-sale/campaigns/{id}/queue/position",
	"POST /api/v1/flash-sale/campaigns/{id}/purchase",
}

// SoBienTheMuc5l4: số dòng của flash-mua.muc.jsonl (scripts/probe/sinh-muc-5l4.mjs).
const SoBienTheMuc5l4 = 201

// KichBan5l4: biến thể một bước, các chuỗi phòng chờ, khoá idempotency, hạn mức, hết
// suất, rồi vượt giới hạn tần suất của từng route.
func KichBan5l4(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes, theoTen := map[string]bool{}, map[string]golden.MucOffline{}
	for _, b := range ds {
		if !slices.Contains(RouteFlashMua5l4, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route], theoTen[b.Ten] = true, b.Buoc[0]
	}
	if len(ds) != SoBienTheMuc5l4 || len(routes) != len(RouteFlashMua5l4) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc5l4, len(RouteFlashMua5l4))
	}
	join, viTri, mua := RouteFlashMua5l4[0], RouteFlashMua5l4[1], RouteFlashMua5l4[2]
	var loi error
	// Bước là tên biến thể bỏ tiền tố; route của chuỗi quyết nó chạy ở lượt nào.
	chuoi := func(ten, route string, buoc ...string) {
		b := BienThe{Ten: "fm-chuoi-" + ten, Route: route}
		for _, s := range buoc {
			m, co := theoTen["flash-mua-off-"+s]
			if !co {
				loi = fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s", ten, s)
				return
			}
			b.Buoc = append(b.Buoc, m)
		}
		ds = append(ds, b)
	}
	chuoi("vao-hai-lan", join, "join-dung", "join-dung", "pos-dung")
	chuoi("vao-hai-nguoi", join, "join-nguoi-42-cd-a", "join-cd-a", "pos-cd-a", "pos-nguoi-42-cd-a")
	chuoi("429-join", join, slices.Repeat([]string{"join-dung"}, 6)...)
	chuoi("429-pos", viTri, slices.Repeat([]string{"pos-dung"}, 31)...)
	chuoi("ve-roi-vao-lai", viTri, "pos-dung", "join-dung", "pos-dung")
	chuoi("phat-lai", mua, "mua-cung-khoa-a", "mua-cung-khoa-a", "mua-cung-khoa-a-nguoc")
	chuoi("cung-khoa-khac-than", mua, "mua-cung-khoa-a", "mua-cung-khoa-b", "mua-cung-khoa-cd5", "mua-cung-khoa-nguoi-43")
	chuoi("phat-lai-loi", mua, "mua-sku-4-so-1", "mua-sku-4-so-1")
	chuoi("het-ve", mua, "mua-dung", "mua-khoa-00", "pos-dung", "mua-dung")
	chuoi("han-muc", mua, "mua-sku-2-so-1", "mua-nguoi-45-sku-2", "mua-sku-2-so-2")
	chuoi("het-suat", mua, "mua-sku-3-so-1", "mua-nguoi-43-sku-3", "mua-nguoi-45-sku-3")
	chuoi("mua-roi-vao-lai", mua, "mua-dung", "pos-dung", "join-dung", "pos-dung")
	chuoi("429-mua", mua, slices.Repeat([]string{"mua-dung"}, 6)...)
	chuoi("429-mua-loi", mua, slices.Repeat([]string{"mua-thieu-khoa"}, 6)...)
	return ds, loi
}
