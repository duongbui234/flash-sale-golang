package replaydiff

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteFlashQuanTri5l3 là sáu route quản trị chiến dịch của SP5 lát 3.
var RouteFlashQuanTri5l3 = []string{
	"POST /api/v1/flash-sale/campaigns",
	"PATCH /api/v1/flash-sale/campaigns/{id}",
	"POST /api/v1/flash-sale/campaigns/{id}/items",
	"DELETE /api/v1/flash-sale/campaigns/{id}/items/{itemId}",
	"POST /api/v1/flash-sale/campaigns/{id}/schedule",
	"POST /api/v1/flash-sale/campaigns/{id}/cancel",
}

// SoBienTheMuc5l3: số dòng của flash-quantri.muc.jsonl (scripts/probe/sinh-muc-5l3.mjs).
const SoBienTheMuc5l3 = 512

// KichBan5l3: biến thể một bước, các chuỗi trọn vòng đời chiến dịch, rồi vượt giới hạn
// tần suất của từng route (100 lượt mỗi phút theo user).
func KichBan5l3(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes, theoTen := map[string]bool{}, map[string]golden.MucOffline{}
	for _, b := range ds {
		if !slices.Contains(RouteFlashQuanTri5l3, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route], theoTen[b.Ten] = true, b.Buoc[0]
	}
	if len(ds) != SoBienTheMuc5l3 || len(routes) != len(RouteFlashQuanTri5l3) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc5l3, len(RouteFlashQuanTri5l3))
	}
	var loi error
	// Bước là tên biến thể bỏ tiền tố; bước đầu quyết route của chuỗi.
	chuoi := func(ten, route string, buoc ...string) {
		b := BienThe{Ten: "fq-chuoi-" + ten, Route: route}
		for _, s := range buoc {
			m, co := theoTen["flash-quantri-off-"+s]
			if !co {
				loi = fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s", ten, s)
				return
			}
			b.Buoc = append(b.Buoc, m)
		}
		ds = append(ds, b)
	}
	tao, sua, them, xoa, hen, huy := RouteFlashQuanTri5l3[0], RouteFlashQuanTri5l3[1], RouteFlashQuanTri5l3[2],
		RouteFlashQuanTri5l3[3], RouteFlashQuanTri5l3[4], RouteFlashQuanTri5l3[5]
	chuoi("tron-vong", tao, "tao-dung", "sua-moi-1", "them-moi-1", "xoa-moi-1-item-3", "them-moi-1", "hen-moi-1", "huy-moi-1")
	chuoi("tao-roi-hen-rong", tao, "tao-dung", "hen-moi-1", "huy-moi-1", "huy-moi-1")
	chuoi("slug-trung", tao, "tao-dung", "tao-dung")
	chuoi("da-hen", hen, "hen-dung", "sua-dung", "them-dung", "xoa-dung", "hen-dung", "huy-dung", "huy-dung", "hen-dung", "them-dung")
	chuoi("da-huy", huy, "huy-dung", "sua-dung", "them-dung", "xoa-dung", "hen-dung")
	chuoi("them-lap", them, "them-dung", "them-dung")
	chuoi("het-ngan-sach", them, "them-ngan-sach-bang", "them-ngan-sach-hon-1")
	chuoi("them-roi-huy", them, "them-hai", "them-dung", "huy-dung")
	chuoi("xoa-het-roi-hen", xoa, "xoa-dung", "xoa-item-1", "xoa-item-1", "hen-dung", "huy-dung")
	chuoi("sua-sat-gio", sua, "sua-mo-sau-4-phut", "hen-dung")
	chuoi("sua-hai-lan", sua, "sua-dung", "sua-du", "sua-than-object-rong", "hen-dung")
	// NB-176: giờ từ năm 10000 đọc ra Invalid Date, lên lịch ra 500 vì delay là NaN.
	chuoi("nam-10000", tao, "tao-ngay-ca-hai-xa", "them-moi-1", "hen-moi-1", "huy-moi-1")

	// Vượt giới hạn tần suất: cùng một lời gọi 101 lần.
	for _, ten := range []string{"tao", "sua", "them", "xoa", "hen", "huy"} {
		m := theoTen["flash-quantri-off-"+ten+"-dung"]
		ds = append(ds, BienThe{Ten: "fq-chuoi-429-" + ten, Route: RouteCua(m.Method, strings.TrimSuffix(m.Path, "/")),
			Buoc: slices.Repeat([]golden.MucOffline{m}, 101)})
	}
	return ds, loi
}
