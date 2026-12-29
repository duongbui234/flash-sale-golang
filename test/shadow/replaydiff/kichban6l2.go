package replaydiff

import (
	"fmt"
	"slices"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteThongBao6l2 là sáu route thông báo của SP6 lát 2.
var RouteThongBao6l2 = []string{
	"GET /api/v1/notifications",
	"GET /api/v1/notifications/unread-count",
	"PATCH /api/v1/notifications/{id}/read",
	"PATCH /api/v1/notifications/read-all",
	"GET /api/v1/me/notification-preferences",
	"PATCH /api/v1/me/notification-preferences",
}

// SoBienTheMuc6l2: số dòng của thong-bao.muc.jsonl (scripts/probe/sinh-muc-6l2.mjs).
const SoBienTheMuc6l2 = 426

// KichBan6l2: biến thể một bước, chuỗi đọc rồi đếm rồi xem lại, sửa tuỳ chọn rồi xem, và
// vượt giới hạn tần suất của từng route.
func KichBan6l2(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes, theoTen := map[string]bool{}, map[string]golden.MucOffline{}
	for _, b := range ds {
		if !slices.Contains(RouteThongBao6l2, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route], theoTen[b.Ten] = true, b.Buoc[0]
	}
	if len(ds) != SoBienTheMuc6l2 || len(routes) != len(RouteThongBao6l2) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc6l2, len(RouteThongBao6l2))
	}
	danhSach, dem, doc, het, xem, sua := RouteThongBao6l2[0], RouteThongBao6l2[1], RouteThongBao6l2[2], RouteThongBao6l2[3], RouteThongBao6l2[4], RouteThongBao6l2[5]
	var loi error
	chuoi := func(ten, route string, buoc ...string) {
		b := BienThe{Ten: "tb-chuoi-" + ten, Route: route}
		for _, s := range buoc {
			m, co := theoTen["thong-bao-off-"+s]
			if !co {
				loi = fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s", ten, s)
				return
			}
			b.Buoc = append(b.Buoc, m)
		}
		ds = append(ds, b)
	}
	chuoi("doc-roi-doc-lai", doc, "doc-dong-01", "doc-dong-01", "dem-dung", "doc-dong-02", "ds-dung")
	chuoi("doc-giua-hai-trang", danhSach, "ds-trang-50-unread-3", "doc-dong-46", "ds-trang-46-unread-3")
	chuoi("doc-het-roi-dem", het, "het-dung", "dem-dung", "het-dung", "ds-filter-01", "doc-dong-01")
	chuoi("dem-tung-nguoi", dem, "het-nguoi-42", "dem-nguoi-42", "dem-dung", "dem-nguoi-44")
	chuoi("sua-roi-xem", xem, "tcsua-tat-ca-false", "tcxem-dung", "tcsua-tat-ca-true", "tcxem-dung")
	chuoi("sua-di-sua-lai", sua, "tcsua-trung-nguoc-bat-tat", "tcsua-trung-nguoc-tat-bat", "tcsua-dung", "tcsua-dung", "tcxem-nguoi-42")
	// Giới hạn mặc định là 100 lượt mỗi phút.
	for i, s := range []string{"ds-limit-01", "dem-dung", "doc-dong-01", "het-dung", "tcxem-dung", "tcsua-dung"} {
		chuoi("429-"+s, RouteThongBao6l2[i], slices.Repeat([]string{s}, 101)...)
	}
	return ds, loi
}
