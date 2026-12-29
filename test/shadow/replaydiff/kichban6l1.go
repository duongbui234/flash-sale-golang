package replaydiff

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// Route quản trị của SP6 lát 1 và số dòng của hai corpus (scripts/probe/sinh-muc-6l1.mjs).
var (
	RouteProductView6l1 = []string{"POST /api/v1/admin/product-view/{id}/rebuild", "POST /api/v1/admin/product-view/_rebuild-all"}
	RouteSearch6l1      = []string{"POST /api/v1/admin/search/reindex", "POST /api/v1/admin/search/dlq/replay", "GET /api/v1/admin/search/dlq/size"}
)

const (
	SoBienTheMuc6l1ProductView = 95
	SoBienTheMuc6l1Search      = 77
)

// TienToNen mở đầu path của bước đặt trạng thái đầu cho Elasticsearch và DLQ. Bước này không
// tới Nest hay Go: bộ bọc Ben của TestReplaydiff_6l1Search nhận nó.
const TienToNen = "/__nen/"

func docMuc6l1(file string, soDong int, routes []string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	co := map[string]bool{}
	for _, b := range ds {
		if !slices.Contains(routes, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		co[b.Route] = true
	}
	if len(ds) != soDong || len(co) != len(routes) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d", file, len(ds), len(co), soDong, len(routes))
	}
	return ds, nil
}

// KichBan6l1ProductView: biến thể một bước, cộng hai chuỗi dựng lại.
func KichBan6l1ProductView(file string) ([]BienThe, error) {
	ds, err := docMuc6l1(file, SoBienTheMuc6l1ProductView, RouteProductView6l1)
	if err != nil {
		return nil, err
	}
	return themChuoi(ds, "pv-quantri-off-", []chuoiBuoc{
		{"mot-hai-lan", RouteProductView6l1[0], []string{"mot-sp-02", "mot-sp-02"}},
		{"mot-roi-tat-ca", RouteProductView6l1[1], []string{"mot-sp-02", "mot-sp-10", "tatca-lo-01", "tatca-dung"}},
	})
}

// KichBan6l1Search: đặt trạng thái đầu theo phần "@<tên>" của id, cộng các chuỗi vận hành:
// tạo lại index nhiều lần, thử lại sau khi hỏng, phát lại từng đợt 100.
func KichBan6l1Search(file string) ([]BienThe, error) {
	ds, err := docMuc6l1(file, SoBienTheMuc6l1Search, RouteSearch6l1)
	if err != nil {
		return nil, err
	}
	for i, b := range ds {
		if _, nen, co := strings.Cut(b.Ten, "@"); co {
			ds[i].Buoc = append([]golden.MucOffline{buocNen(nen, b.Buoc[0])}, b.Buoc...)
		}
	}
	reindex, phatLai, dem := RouteSearch6l1[0], RouteSearch6l1[1], RouteSearch6l1[2]
	return themChuoi(ds, "search-quantri-off-", []chuoiBuoc{
		{"doi-hai-lan", reindex, []string{"reindex-mac-dinh@alias-mot", "reindex-nap-lai@"}},
		{"lap-cung-phut", reindex, []string{"reindex-mac-dinh@alias-mot", "reindex-mac-dinh@"}},
		{"hong-roi-lam-lai", reindex, []string{"reindex-tai-lieu-hong@tai-lieu-hong", "reindex-tai-lieu-hong@", "reindex-nap-lai@"}},
		{"phat-hai-dot", phatLai, []string{"phatlai-mot-tram-le-ba@dlq-mot-tram-le-ba", "dem-dung@", "phatlai-dung@", "dem-dung@"}},
		{"phat-tin-hong-hai-lan", phatLai, []string{"phatlai-tin-hong@dlq-tin-hong", "phatlai-tin-hong@", "dem-dung@"}},
		{"dem-hai-lan", dem, []string{"dem-dung@dlq-hai", "dem-dung@"}},
	})
}

func buocNen(ten string, m golden.MucOffline) golden.MucOffline {
	return golden.MucOffline{Module: m.Module, Method: "POST", Path: TienToNen + ten, MsDongHo: m.MsDongHo}
}

type chuoiBuoc struct {
	ten, route string
	buoc       []string
}

// themChuoi nối các chuỗi vào ds. Bước là tên biến thể bỏ tiền tố; "x@" là request của biến thể
// x@… mà không đặt lại trạng thái đầu, "x@nen" thì có đặt.
func themChuoi(ds []BienThe, tienTo string, chuoi []chuoiBuoc) ([]BienThe, error) {
	theoTen := map[string][]golden.MucOffline{}
	for _, b := range ds {
		ten := strings.TrimPrefix(b.Ten, tienTo)
		theoTen[ten] = b.Buoc
		if t, _, co := strings.Cut(ten, "@"); co {
			theoTen[t+"@"] = b.Buoc[len(b.Buoc)-1:]
		}
	}
	for _, c := range chuoi {
		b := BienThe{Ten: tienTo + "chuoi-" + c.ten, Route: c.route}
		for _, s := range c.buoc {
			m, co := theoTen[s]
			if !co {
				return nil, fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s", c.ten, s)
			}
			b.Buoc = append(b.Buoc, m...)
		}
		ds = append(ds, b)
	}
	return ds, nil
}
