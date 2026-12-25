package replaydiff

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteTien4b3 là các route lõi tiền của SP4b lát 3 (chặng A–D).
var RouteTien4b3 = []string{
	"POST /api/v1/checkout/preview-discount",
	"GET /api/v1/webhooks/vnpay/ipn",
	"POST /api/v1/webhooks/momo/ipn",
	"POST /api/v1/webhooks/mock/ipn",
	"POST /api/v1/payments",
	"POST /api/v1/checkout",
}

// SoBienTheMuc4b3: số dòng của tien.muc.jsonl (scripts/probe/sinh-muc-4b3.mjs).
const SoBienTheMuc4b3 = 678

// KichBan4b3: biến thể một bước của tien.muc.jsonl, rồi chuỗi ghép từ chính các
// biến thể đó (chữ ký chỉ sinh ở một chỗ).
func KichBan4b3(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes, theoTen := map[string]bool{}, map[string]golden.MucOffline{}
	for i, b := range ds {
		if strings.HasPrefix(b.Ten, "tien-off-dat-id044-") {
			ds[i].KhacDaDuyet = "ID-044"
		}
		if !slices.Contains(RouteTien4b3, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route], theoTen[b.Ten] = true, b.Buoc[0]
	}
	if len(ds) != SoBienTheMuc4b3 || len(routes) != len(RouteTien4b3) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc4b3, len(RouteTien4b3))
	}

	var loi error
	chuoi := func(cong, ten string, buoc ...string) {
		b := BienThe{Ten: cong + "-chuoi-" + ten}
		for _, s := range buoc {
			m, co := theoTen["tien-off-"+cong+"-"+s]
			if !co {
				loi = fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s-%s", b.Ten, cong, s)
				return
			}
			b.Buoc = append(b.Buoc, m)
		}
		b.Route = RouteCua(b.Buoc[0].Method, b.Buoc[0].Path)
		ds = append(ds, b)
	}
	for _, cong := range []string{"vnpay", "momo", "mock"} {
		chuoi(cong, "trung", "dung-001", "dung-001")
		chuoi(cong, "hong-trung", "hong-001", "hong-001")
		chuoi(cong, "hong-roi-dung", "hong-001", "dung-001")
		chuoi(cong, "dung-roi-hong", "dung-001", "hong-001")
		chuoi(cong, "muon-hai-lan", "dung-004", "dung-004")
		chuoi(cong, "nhom-rong-roi-dung", "dung-006", "dung-006")
		chuoi(cong, "cung-ma-giao-dich", "dung-001", "dung-012-ma-001")
		chuoi(cong, "tu-choi-roi-dung", "ky-sai", "tien-lech", "dung-001")
	}
	for _, cong := range []string{"vnpay", "momo"} {
		chuoi(cong, "429", slices.Repeat([]string{"ky-sai"}, 101)...)
	}

	// Tạo payment: bước là "<tên>" hay "<tên>#<khoá idempotency khác>".
	tao := func(ten string, buoc ...string) {
		b := BienThe{Ten: ten}
		for _, s := range buoc {
			s, khoa, doi := strings.Cut(s, "#")
			m, co := theoTen["tien-off-"+s]
			if !co {
				loi = fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s", b.Ten, s)
				return
			}
			if doi {
				khoa = "khoa-4b3-" + khoa
				m.IdemKey = &khoa
			}
			b.Buoc = append(b.Buoc, m)
		}
		b.Route = RouteCua(b.Buoc[0].Method, b.Buoc[0].Path)
		ds = append(ds, b)
	}
	tao("tao-chuoi-gui-lai", "tao-vnpay-001", "tao-vnpay-001")
	tao("tao-chuoi-gui-lai-momo", "tao-momo-002", "tao-momo-002")
	tao("tao-chuoi-gui-lai-khac-than", "tao-vnpay-001", "tao-momo-001")
	tao("tao-chuoi-khoa-khac", "tao-vnpay-001", "tao-momo-001#02")
	tao("tao-chuoi-khoa-khac-momo", "tao-momo-001", "tao-momo-001#02", "tao-vnpay-001#03")
	tao("tao-chuoi-mock-gui-lai", "tao-mock-001", "tao-mock-001")
	tao("tao-chuoi-mock-khoa-khac", "tao-mock-001", "tao-vnpay-001#02")
	tao("tao-chuoi-hai-nhom-mock", "tao-mock-001", "tao-mock-002#02")
	tao("tao-chuoi-tra-tien", "tao-vnpay-001", "vnpay-dung-moi-tao", "vnpay-dung-moi-tao", "tao-vnpay-001#02")
	tao("tao-chuoi-hong-roi-tao-lai", "tao-vnpay-001", "vnpay-hong-moi-tao", "tao-vnpay-001#02")
	tao("tao-chuoi-loi-cong-hai-lan", "tao-momo-gia-141", "tao-momo-gia-141")
	tao("tao-chuoi-breaker-mo", "tao-momo-gia-150", "tao-momo-gia-150", "tao-momo-gia-150", "tao-momo-gia-150", "tao-momo-gia-150",
		"tao-vnpay-con-2001", "tao-momo-001", "tao-vnpay-001")
	tao("tao-chuoi-breaker-bon-loi", "tao-momo-gia-150", "tao-momo-gia-150", "tao-momo-gia-150", "tao-momo-gia-150", "tao-momo-001")
	tao("tao-chuoi-429", slices.Repeat([]string{"tao-loi-999-vnpay"}, 11)...)

	// Đặt hàng, và đặt hàng rồi trả tiền.
	tao("dat-chuoi-gui-lai", "dat-ma-nt10", "dat-ma-nt10")
	tao("dat-chuoi-gui-lai-khac-than", "dat-ma-nt10", "dat-dia-chi-mang")
	tao("dat-chuoi-gui-lai-nguoi-khac", "dat-role-user", "dat-user8")
	tao("dat-chuoi-khoa-khac", "dat-role-user", "dat-role-user#02")
	tao("dat-chuoi-khoa-gan-giong", "dat-khoa-dac-biet", "dat-khoa-mot")
	tao("dat-chuoi-gui-lai-hai-shop-xen-ke", "dat-user8", "dat-user8")
	tao("dat-chuoi-het-hang-hai-lan", "dat-user10", "dat-user10")
	tao("dat-chuoi-hai-nguoi", "dat-ma-ntcon", "dat-gia-le-nt125")
	tao("dat-chuoi-tra-mock", "dat-role-user", "tao-mock-nhom-moi", "dat-role-user")
	tao("dat-chuoi-tra-vnpay", "dat-role-user", "tao-vnpay-nhom-moi", "vnpay-dung-sau-dat", "dat-role-user")
	tao("dat-chuoi-tra-hong", "dat-role-user", "tao-vnpay-nhom-moi", "vnpay-hong-sau-dat", "dat-role-user")
	tao("dat-chuoi-429", slices.Repeat([]string{"dat-user3"}, 11)...)
	tao("dat-chuoi-429-thieu-csrf", append(slices.Repeat([]string{"dat-csrf-thieu"}, 10), "dat-role-user")...)
	return ds, loi
}
