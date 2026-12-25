package replaydiff

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteDon4b4 là bốn thao tác đơn của SP4b lát 4.
var RouteDon4b4 = []string{
	"POST /api/v1/orders/{id}/cancel",
	"PATCH /api/v1/orders/{id}/confirm",
	"PATCH /api/v1/orders/{id}/ship",
	"POST /api/v1/orders/{id}/confirm-delivered",
}

// SoBienTheMuc4b4: số dòng của don.muc.jsonl (scripts/probe/sinh-muc-4b4.mjs).
const SoBienTheMuc4b4 = 265

// KichBan4b4: biến thể một bước của don.muc.jsonl rồi chuỗi ghép từ chính chúng.
func KichBan4b4(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes, theoTen := map[string]bool{}, map[string]golden.MucOffline{}
	for _, b := range ds {
		if !slices.Contains(RouteDon4b4, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route], theoTen[b.Ten] = true, b.Buoc[0]
	}
	if len(ds) != SoBienTheMuc4b4 || len(routes) != len(RouteDon4b4) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc4b4, len(RouteDon4b4))
	}

	const (
		ms     = 1794625445678
		donGoc = "01900000-0000-7000-8000-000000a0"
	)
	var loi error
	// Bước là "<biến thể>[@<đuôi đơn>][#<khoá>]", hay "GET <path>[ <role>]" (mặc định ADMIN).
	chuoi := func(ten string, buoc ...string) {
		b := BienThe{Ten: "don-chuoi-" + ten}
		for _, s := range buoc {
			if p, co := strings.CutPrefix(s, "GET "); co {
				p, role, coRole := strings.Cut(p, " ")
				if !coRole {
					role = "ADMIN"
				}
				b.Buoc = append(b.Buoc, golden.MucOffline{Module: "don", Method: "GET", Path: "/api/v1/orders/" + p, Auth: &role, Csrf: "khong", MsDongHo: ms})
				continue
			}
			s, khoa, doiKhoa := strings.Cut(s, "#")
			s, don, doiDon := strings.Cut(s, "@")
			m, co := theoTen["don-off-"+s]
			if !co {
				loi = fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s", b.Ten, s)
				return
			}
			if doiDon {
				i := strings.Index(m.Path, donGoc)
				m.Path = m.Path[:i+len(donGoc)] + don + m.Path[i+len(donGoc)+4:]
			}
			if doiKhoa {
				khoa = "khoa-4b4-" + khoa
				m.IdemKey = &khoa
			}
			b.Buoc = append(b.Buoc, m)
		}
		i := slices.IndexFunc(b.Buoc, func(m golden.MucOffline) bool { return m.Method != "GET" })
		b.Route = RouteCua(b.Buoc[i].Method, b.Buoc[i].Path)
		ds = append(ds, b)
	}
	const don1 = donGoc + "0111"
	chuoi("tron-vong", "xacnhan-shop01-seller", "giao-shop01-seller@0111", "nhan-shop01-user@0111", "GET "+don1+"/timeline USER", "GET "+don1+" USER")
	chuoi("tron-vong-admin", "xacnhan-shop02-admin", "giao-shop02-admin@0211", "nhan-shop02-admin@0211", "GET "+donGoc+"0211/timeline")
	chuoi("huy-gui-lai", "huy-shop01-user", "huy-shop01-user")
	chuoi("xacnhan-gui-lai", "xacnhan-shop01-seller", "xacnhan-shop01-seller")
	chuoi("giao-gui-lai", "giao-shop01-seller", "giao-shop01-seller")
	chuoi("nhan-gui-lai", "nhan-shop01-user", "nhan-shop01-user")
	chuoi("huy-gui-lai-khac-than", "huy-shop01-user", "huy-lydo-html")
	chuoi("giao-gui-lai-khac-than", "giao-shop01-seller", "giao-note-vang")
	// Khoá tính theo mẫu đường dẫn, không theo đơn (NB-145).
	chuoi("huy-cung-khoa-don-khac", "huy-shop01-admin", "huy-shop02-admin")
	chuoi("xacnhan-cung-khoa-don-khac", "xacnhan-shop01-admin", "xacnhan-shop02-admin")
	chuoi("giao-cung-khoa-don-khac", "giao-shop01-admin", "giao-shop02-admin")
	chuoi("nhan-cung-khoa-don-khac", "nhan-shop01-admin", "nhan-shop02-admin")
	chuoi("cung-khoa-route-khac", "xacnhan-shop01-admin", "giao-shop01-admin@0111")
	chuoi("cung-khoa-nguoi-khac", "xacnhan-shop01-seller", "xacnhan-shop01-admin")
	chuoi("huy-hai-lan", "huy-shop01-user", "huy-shop01-user#02")
	chuoi("xacnhan-hai-lan", "xacnhan-shop01-seller", "xacnhan-shop01-seller#02")
	chuoi("nhan-hai-lan", "nhan-shop01-user", "nhan-shop01-user#02")
	chuoi("xacnhan-roi-huy", "xacnhan-shop01-seller", "huy-shop01-user", "GET "+don1+"/timeline USER")
	chuoi("giao-roi-huy", "xacnhan-shop01-seller", "giao-shop01-seller@0111", "huy-shop01-user")
	chuoi("loi-roi-lai-cung-khoa", "huy-shop01-user3", "huy-shop01-user")
	chuoi("than-sai-roi-dung-cung-khoa", "giao-rong", "giao-shop01-seller")
	chuoi("thong-ke-xoa-cache", "GET seller/stats SELLER", "xacnhan-shop01-seller", "GET seller/stats SELLER", "giao-shop01-seller@0111", "GET seller/stats SELLER")
	chuoi("thong-ke-loi-giu-cache", "GET seller/stats SELLER", "xacnhan-tt-5", "GET seller/stats SELLER")
	return ds, loi
}
