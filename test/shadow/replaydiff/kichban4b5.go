package replaydiff

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// RouteHoan4b5 là sáu route hoàn tiền của SP4b lát 5.
var RouteHoan4b5 = []string{
	"POST /api/v1/orders/{id}/refund-request",
	"PATCH /api/v1/refund-requests/{id}/cancel",
	"PATCH /api/v1/admin/refund-requests/{id}/approve",
	"PATCH /api/v1/admin/refund-requests/{id}/reject",
	"POST /api/v1/admin/payments/{id}/refund",
	"PATCH /api/v1/admin/payments/{id}/refund-transactions/{txnId}/resolve",
}

// SoBienTheMuc4b5: số dòng của hoan.muc.jsonl (scripts/probe/sinh-muc-4b5.mjs).
const SoBienTheMuc4b5 = 613

// KichBan4b5: biến thể một bước của hoan.muc.jsonl rồi chuỗi ghép từ chính chúng.
func KichBan4b5(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes, theoTen := map[string]bool{}, map[string]golden.MucOffline{}
	for _, b := range ds {
		if !slices.Contains(RouteHoan4b5, b.Route) {
			return nil, fmt.Errorf("replaydiff: %s có route lạ %s (%s)", file, b.Route, b.Ten)
		}
		routes[b.Route], theoTen[b.Ten] = true, b.Buoc[0]
	}
	if len(ds) != SoBienTheMuc4b5 || len(routes) != len(RouteHoan4b5) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc4b5, len(RouteHoan4b5))
	}

	const (
		ms   = 1794625445678
		goc  = "01900000-0000-7000-8000-"
		moi1 = "01a00000-0000-7000-8000-000000000001" // id đầu tiên của uuid_generate_v7 tất định
		moi2 = "01a00000-0000-7000-8000-000000000002"
	)
	var loi error
	// Bước là "<biến thể>[#<khoá>]", "GET <path>[ <role>]" (mặc định ADMIN), hay
	// "HUY <id đơn>": người mua huỷ đơn (route lát 4).
	chuoi := func(ten string, buoc ...string) {
		b := BienThe{Ten: "hoan-chuoi-" + ten}
		for _, s := range buoc {
			if p, co := strings.CutPrefix(s, "GET "); co {
				p, role, coRole := strings.Cut(p, " ")
				if !coRole {
					role = "ADMIN"
				}
				b.Buoc = append(b.Buoc, golden.MucOffline{Module: "hoan", Method: "GET", Path: "/api/v1/" + p, Auth: &role, Csrf: "khong", MsDongHo: ms})
				continue
			}
			if id, co := strings.CutPrefix(s, "HUY "); co {
				role, than, ct, khoa := "USER", `{"reason":"Đổi ý"}`, "application/json", "khoa-huy"
				b.Buoc = append(b.Buoc, golden.MucOffline{Module: "hoan", Method: "POST", Path: "/api/v1/orders/" + id + "/cancel", Auth: &role, Csrf: "co", Body: &than, ContentType: &ct, IdemKey: &khoa, MsDongHo: ms})
				continue
			}
			s, khoa, doiKhoa := strings.Cut(s, "#")
			m, co := theoTen["hoan-off-"+s]
			if !co {
				loi = fmt.Errorf("replaydiff: chuỗi %s cần biến thể %s", b.Ten, s)
				return
			}
			if doiKhoa {
				khoa = "khoa-4b5-" + khoa
				m.IdemKey = &khoa
			}
			b.Buoc = append(b.Buoc, m)
		}
		i := slices.IndexFunc(b.Buoc, func(m golden.MucOffline) bool { return slices.Contains(RouteHoan4b5, RouteCua(m.Method, m.Path)) })
		b.Route = RouteCua(b.Buoc[i].Method, b.Buoc[i].Path)
		ds = append(ds, b)
	}
	pay := func(n string) string { return "GET payments/" + goc + "00000d" + n + "00 USER" }
	gd := func(n string) string { return "GET admin/payments/" + goc + "00000d" + n + "00/transactions" }
	yc := func(id string) string { return "GET admin/refund-requests/" + id }

	// Nhóm nhiều đơn: hoàn từng đơn tới đủ, lượt cuối đóng payment và trả mã giảm giá.
	chuoi("tung-don-du-nhom", "duyet-nhom-02-01#1", "duyet-nhom-02-02#2", "duyet-nhom-02-03#3", pay("0002"), gd("0002"))
	chuoi("tung-don-dao-thu-tu", "duyet-nhom-02-03#3", "duyet-nhom-02-01#1", "duyet-nhom-02-02#2", pay("0002"))
	// Cổng không rõ kết quả.
	for _, c := range []string{"vnpay-25", "momo-29"} {
		cong, _, _ := strings.Cut(c, "-")
		chuoi("khong-ro-"+cong+"-chot-xong", "hoan-"+c, "hoan-"+c, "chot-moi-"+cong+"-xong", "hoan-"+c, "chot-moi-"+cong+"-hong")
		chuoi("khong-ro-"+cong+"-chot-hong", "hoan-"+c, "chot-moi-"+cong+"-hong", "hoan-"+c)
		chuoi("yeu-cau-khong-ro-"+cong+"-chot-xong", "duyet-"+c, "duyet-"+c, "duyet-"+c+"#2", "chot-moi-"+cong+"-yc-xong", "duyet-"+c+"#3")
		chuoi("yeu-cau-khong-ro-"+cong+"-chot-hong", "duyet-"+c, "chot-moi-"+cong+"-yc-hong", "duyet-"+c)
	}
	chuoi("chot-som", "hoan-vnpay-25", "chot-moi-som", "chot-moi-vnpay-xong")
	// Đứt kết nối và HTTP 500 mở breaker của VNPay; MoMo có breaker riêng.
	chuoi("breaker-mo", "hoan-vnpay-01", "hoan-vnpay-02", "hoan-vnpay-14", "duyet-vnpay-01#1", "duyet-vnpay-02#2", "hoan-vnpay-00", "duyet-vnpay-00#3", "hoan-momo-00", gd("1000"))
	// Idempotency của route duyệt.
	chuoi("duyet-gui-lai", "duyet-dung", "duyet-dung")
	chuoi("duyet-gui-lai-khac-than", "duyet-dung", "duyet-ghichu-la")
	chuoi("duyet-cung-khoa-yeu-cau-khac", "duyet-dung", "duyet-nhom-02-01")
	chuoi("duyet-hai-lan", "duyet-dung", "duyet-dung#2")
	chuoi("duyet-loi-roi-lai-cung-khoa", "duyet-role-user", "duyet-dung")
	chuoi("duyet-hai-admin", "duyet-dung", "duyet-phien-admin2")
	// Vòng đời yêu cầu.
	chuoi("tao-hai-lan", "tao-dung", "tao-dung", yc(moi1))
	chuoi("tao-huy-tao-huy", "tao-dung", "huy-moi-1", "tao-dung", "huy-moi-2", yc(moi2)) // unique (order_id, status)
	chuoi("tao-tuchoi-tao", "tao-dung", "tuchoi-moi-1", "tao-dung")
	chuoi("tao-duyet-tao", "tao-dung", "duyet-moi-1", "tao-dung", "huy-moi-1", pay("0301"))
	chuoi("huy-roi-duyet", "tao-dung", "huy-moi-1", "duyet-moi-1", "tuchoi-moi-1")
	chuoi("tuchoi-hai-lan", "tuchoi-dung", "tuchoi-dung", "duyet-dung")
	// Huỷ đơn đã trả tự mở yêu cầu (id thứ hai của lượt, sau dòng lịch sử).
	chuoi("huy-don-da-tra", "HUY "+goc+"00000a200001", "huy-moi-2", "duyet-moi-2", pay("2000"), yc(moi2))
	// Admin hoàn cả payment.
	chuoi("hoan-hai-lan", "hoan-dung", "hoan-phien-admin2", pay("0001"), gd("0001"))
	chuoi("hoan-qua-nguong", "hoan-nhom-05", "hoan-nhom-05", "hoan-nhom-05", "hoan-nhom-05", "hoan-nhom-05", "hoan-nhom-05")
	chuoi("needs-refund-roi-yeu-cau", "hoan-nhom-13", "hoan-nhom-13", "duyet-needs-refund-13", pay("0013"))
	chuoi("yeu-cau-roi-needs-refund", "duyet-needs-refund-22", "hoan-nhom-22", "hoan-nhom-22", pay("0022"))
	chuoi("hoan-roi-duyet", "hoan-vnpay-20", "hoan-vnpay-20", gd("1020"))
	chuoi("chot-hai-lan", "chot-dung", "chot-dung", "chot-hong-0501-01", yc(goc+"00000e050101"))
	chuoi("chot-hong-roi-duyet", "chot-hong-0501-01", "duyet-payment-null", "chot-dung")
	return ds, loi
}
