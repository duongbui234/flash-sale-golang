package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// tachQuery tách query thô "k=v&k=v" thành map; key lặp là lỗi của test.
func tachQuery(t *testing.T, q string) map[string]string {
	t.Helper()
	m := map[string]string{}
	if q == "" {
		return m
	}
	for _, doan := range strings.Split(q, "&") {
		k, v, _ := strings.Cut(doan, "=")
		if _, co := m[k]; co {
			t.Fatalf("query %q lặp key %q", q, k)
		}
		m[k] = v
	}
	return m
}

// laNang: request nặng theo định nghĩa của spec §12.B, tính lại từ query độc
// lập với kịch bản: sort popular/price_* (mặc định recent), CÓ cursor (hoặc
// biến thể nối trang, lượt sau mang cursor), KHÔNG lọc shop.
func laNang(t *testing.T, v Variant) bool {
	t.Helper()
	q := tachQuery(t, v.Query)
	_, coCursor := q["cursor"]
	_, coShop := q["shopId"]
	return slices.Contains([]string{"popular", "price_asc", "price_desc"}, q["sort"]) && (coCursor || v.NoiTrang) && !coShop
}

// products-list: đúng 48 mẫu biến thể (spec §12.B: "khoảng 48, chọn theo
// cặp"); chu kỳ đầu 20 slot phủ đủ 13 kiểu; mỗi mẫu đúng dạng; ma trận cặp của
// trang1 phủ mọi cặp (loc, sort), (loc, limit), (sort, limit); 5 khoá nối trang
// không trùng biến thể nào khác; request nặng đúng 1/20 (≤ 8 %) và chỉ ở mẫu
// nang; 400, 401, 500 mỗi thứ đúng 1/20; mọi cursor biên của -data được dùng;
// chỉ slot khong-token không cần login; trần -rps 5.
func TestKichBanListing_PhuDuMau(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("products-list", d)
	if err != nil {
		t.Fatal(err)
	}
	// 9 cursor biên + 2 mẫu không cần id / 1 slot ⇒ 11 chu kỳ.
	if sc.Name != "products-list" || len(sc.Variants) != 220 || sc.RPSToiDa != 5 {
		t.Fatalf("Name=%q, %d biến thể, RPSToiDa %d; muốn products-list, 220, 5", sc.Name, len(sc.Variants), sc.RPSToiDa)
	}
	kieu := func(v Variant) string { k, _, _ := strings.Cut(v.Name, ":"); return k }
	thay := map[string]bool{}
	for _, v := range sc.Variants[:20] {
		thay[kieu(v)] = true
	}
	for _, k := range []string{"trang1", "noi-recent", "noi-recent-category", "noi-popular-shop", "noi-price-asc-seed",
		"noi-price-desc-shop", "loc", "head", "cursor-bien", "loi-400", "khong-token", "nang", "gach-cuoi"} {
		if !thay[k] {
			t.Errorf("chu kỳ đầu thiếu kiểu %q", k)
		}
	}

	seed, shops, cats := d.Seed.Listing.Shops[0], d.Listing.Shops, d.Listing.Categories
	cursorCua := func(id string) string { return cursorTuDung(id) }
	muonQuery := map[string]string{
		"noi-recent":             "limit=20",
		"noi-recent-category":    "categoryId=" + cats[0] + "&limit=3",
		"noi-popular-shop":       "shopId=" + shops[0] + "&sort=popular&limit=7",
		"noi-price-asc-seed":     "shopId=" + seed + "&sort=price_asc&limit=2",
		"noi-price-desc-shop":    "shopId=" + shops[1] + "&sort=price_desc&limit=6",
		"loc:isFlashSale=":       "isFlashSale=",
		"loc:isFlashSale=false":  "isFlashSale=false",
		"loc:khoang-gia":         "minPrice=100000&maxPrice=500000",
		"loc:minPrice=Infinity":  "minPrice=Infinity",
		"loc:maxPrice=1e400":     "maxPrice=1e400",
		"loc:minPrice=1e21":      "minPrice=1e21",
		"loc:shop-seed-hoa":      "shopId=5B1B0000-0000-7000-8000-000000000104",
		"loc:category-nil":       "categoryId=00000000-0000-0000-0000-000000000000",
		"loc:category-max":       "categoryId=FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF",
		"loi-400:limit=0":        "limit=0",
		"loi-400:sort=x":         "sort=x",
		"loi-400:categoryId=abc": "categoryId=abc",
		"loi-400:minPrice=0":     "minPrice=0",
		"khong-token:khong-co":   "sort=x&limit=0",
		"khong-token:hong":       "categoryId=abc",
		"head":                   "",
		"gach-cuoi":              "limit=5",
		"cursor-id-rac":          "cursor=" + cursorCua("khong-phai-uuid"),
		"cursor-bien:khong-co":   "shopId=" + seed + "&sort=recent&cursor=" + cursorCua("00000000-0000-7000-8000-000000000000"),
		"cursor-bien:rac":        "shopId=" + seed + "&sort=popular&cursor=khong-phai-cursor",
	}
	// Mẫu cursor-bien có id: sort và cách viết id của cursor.
	cursorBien := map[string]struct {
		sort string
		viet func(string) string
	}{
		"cursor-bien:recent":           {"", func(s string) string { return s }},
		"cursor-bien:popular":          {"popular", func(s string) string { return s }},
		"cursor-bien:price_asc-hoa":    {"price_asc", strings.ToUpper},
		"cursor-bien:price_desc-ngoac": {"price_desc", func(s string) string { return "{" + s + "}" }},
	}
	laSeedCursor, laDetail := map[string]bool{}, map[string]bool{}
	for _, id := range d.Seed.Listing.Cursors {
		laSeedCursor[id] = true
	}
	for _, id := range d.Detail.IDs {
		laDetail[id] = true
	}
	loaiLoc := func(q map[string]string) string {
		switch {
		case q["shopId"] == seed:
			return "shop-seed"
		case slices.Contains(shops, q["shopId"]):
			return "shop"
		case slices.Contains(cats, q["categoryId"]):
			return "category"
		case len(q) == 0 || q["shopId"]+q["categoryId"] == "":
			return "khong-loc"
		}
		return "?"
	}

	mau := map[string]int{}
	capDu := map[string]bool{}
	seedDung := map[string]bool{}
	khoaNoi, khoaKhac := map[string]string{}, map[string]bool{}
	nang, n500, n401, n400 := 0, 0, 0, 0
	for i, v := range sc.Variants {
		mau[v.Name]++
		k := kieu(v)
		muonMethod, muonPath := http.MethodGet, pathListing
		switch k {
		case "head":
			muonMethod = http.MethodHead
		case "gach-cuoi":
			muonPath = pathListing + "/"
		}
		if v.Method != muonMethod || v.Path != muonPath {
			t.Errorf("%d %s: %s %s, muốn %s %s", i, v.Name, v.Method, v.Path, muonMethod, muonPath)
		}
		if v.Auth != (k != "khong-token") || v.AuthDuoi != "" {
			t.Errorf("%d %s: Auth=%v AuthDuoi=%q", i, v.Name, v.Auth, v.AuthDuoi)
		}
		if muon := map[bool]string{true: "Bearer abc.def.ghi"}[v.Name == "khong-token:hong"]; v.Header.Get("Authorization") != muon ||
			len(v.Header) > 1 {
			t.Errorf("%d %s: Header %v", i, v.Name, v.Header)
		}
		if v.docThan() != (k != "head") || v.NoiTrang != strings.HasPrefix(k, "noi-") {
			t.Errorf("%d %s: DocThan=%v NoiTrang=%v", i, v.Name, v.DocThan, v.NoiTrang)
		}
		q := tachQuery(t, v.Query)
		if muon, co := muonQuery[v.Name]; co {
			if v.Query != muon {
				t.Errorf("%d %s: query %q, muốn %q", i, v.Name, v.Query, muon)
			}
		}
		switch k {
		case "trang1":
			phan := strings.Split(v.Name, ":")
			if len(phan) != 4 {
				t.Fatalf("%d: tên trang1 sai dạng %q", i, v.Name)
			}
			lim := q["limit"]
			if _, co := q["limit"]; !co {
				lim = "20"
			}
			if _, co := q["cursor"]; co || loaiLoc(q) != phan[1] || q["sort"] != phan[2] || lim != phan[3] ||
				!slices.Contains([]string{"1", "5", "20", "100"}, lim) || len(q) > 3 {
				t.Errorf("%d %s: query %q không khớp tên", i, v.Name, v.Query)
			}
			capDu["loc-sort "+phan[1]+" "+phan[2]] = true
			capDu["loc-limit "+phan[1]+" "+phan[3]] = true
			capDu["sort-limit "+phan[2]+" "+phan[3]] = true
		case "noi-recent", "noi-recent-category", "noi-popular-shop", "noi-price-asc-seed", "noi-price-desc-shop":
			if ten, co := khoaNoi[v.Path+"?"+v.Query]; co && ten != v.Name {
				t.Errorf("%s và %s chung khoá nối trang", ten, v.Name)
			}
			khoaNoi[v.Path+"?"+v.Query] = v.Name
		case "cursor-bien":
			if q["shopId"] != seed {
				t.Errorf("%d %s: cursor biên phải lọc shop seed: %q", i, v.Name, v.Query)
			}
			if m, co := cursorBien[v.Name]; co {
				id := idCuaCursor(t, q["cursor"])
				goc := strings.Trim(strings.ToLower(id), "{}")
				if !laSeedCursor[goc] || id != m.viet(goc) || q["sort"] != m.sort || len(q) != 2+min(len(m.sort), 1) {
					t.Errorf("%d %s: query %q (cursor id %q)", i, v.Name, v.Query, id)
				}
				seedDung[goc] = true
			} else if _, co := muonQuery[v.Name]; !co {
				t.Errorf("%d: mẫu cursor-bien lạ %q", i, v.Name)
			}
		case "nang":
			s := strings.TrimPrefix(v.Name, "nang:")
			if len(q) != 2 || q["sort"] != s || !laDetail[idCuaCursor(t, q["cursor"])] {
				t.Errorf("%d %s: query %q", i, v.Name, v.Query)
			}
		case "loc", "loi-400", "khong-token", "head", "gach-cuoi", "cursor-id-rac":
			if _, co := muonQuery[v.Name]; !co {
				t.Errorf("%d: mẫu %s lạ %q", i, k, v.Name)
			}
		default:
			t.Errorf("%d: kiểu lạ %q", i, v.Name)
		}
		if !v.NoiTrang {
			khoaKhac[v.Path+"?"+v.Query] = true
		}
		if laNang(t, v) != (k == "nang") {
			t.Errorf("%d %s: laNang = %v, chỉ mẫu nang được nặng", i, v.Name, laNang(t, v))
		}
		switch k {
		case "nang":
			nang++
		case "cursor-id-rac":
			n500++
		case "khong-token":
			n401++
		case "loi-400":
			n400++
		}
	}
	if len(mau) != 48 {
		t.Errorf("%d mẫu biến thể, muốn 48", len(mau))
	}
	for k, ten := range khoaNoi {
		if khoaKhac[k] {
			t.Errorf("khoá nối trang %s của %s trùng một biến thể không nối trang", k, ten)
		}
	}
	if len(khoaNoi) != 5 {
		t.Errorf("%d khoá nối trang, muốn 5", len(khoaNoi))
	}
	for _, loc := range []string{"khong-loc", "shop-seed", "shop", "category"} {
		for _, s := range sortListing {
			for _, lim := range []string{"1", "5", "20", "100"} {
				for _, c := range []string{"loc-sort " + loc + " " + s, "loc-limit " + loc + " " + lim, "sort-limit " + s + " " + lim} {
					if !capDu[c] {
						t.Errorf("ma trận cặp thiếu %q", c)
					}
				}
			}
		}
	}
	soChuKy := len(sc.Variants) / 20
	for ten, so := range map[string]int{"nang": nang, "cursor-id-rac": n500, "khong-token": n401, "loi-400": n400} {
		if so != soChuKy {
			t.Errorf("%s: %d/%d biến thể, muốn đúng 1/20", ten, so, len(sc.Variants))
		}
	}
	if float64(nang)/float64(len(sc.Variants)) > 0.08 {
		t.Errorf("request nặng %d/%d > 8 %%", nang, len(sc.Variants))
	}
	for id := range laSeedCursor {
		if !seedDung[id] {
			t.Errorf("cursor biên %s không được dùng", id)
		}
	}
	// Tham số runbook: -ips 20 ⇒ người dùng ảo 11 chỉ nhận slot khong-token.
	if nguoi := nguoiCanToken(sc, 300, 20); len(nguoi) != 19 || slices.Contains(nguoi, 11) {
		t.Errorf("người cần token = %v, muốn 19 người, trừ 11", nguoi)
	}
}

// -chi-nang: chỉ request nặng — mỗi id của detail.ids với cả ba sort nặng,
// không lọc gì, có token.
func TestKichBanListing_ChiNang(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("products-list", d)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.ChiNang) != 3*len(d.Detail.IDs) {
		t.Fatalf("%d request nặng, muốn %d", len(sc.ChiNang), 3*len(d.Detail.IDs))
	}
	bo := map[string]bool{}
	for i, v := range sc.ChiNang {
		if !laNang(t, v) || !v.Auth || !v.DocThan || v.NoiTrang || v.Method != http.MethodGet || v.Path != pathListing ||
			!strings.HasPrefix(v.Name, "nang:") {
			t.Errorf("%d: %+v không phải request nặng có token", i, v)
		}
		q := tachQuery(t, v.Query)
		bo[q["sort"]+" "+idCuaCursor(t, q["cursor"])] = true
	}
	for _, id := range d.Detail.IDs {
		for _, s := range []string{"popular", "price_asc", "price_desc"} {
			if !bo[s+" "+id] {
				t.Errorf("thiếu request nặng sort=%s cursor %s", s, id)
			}
		}
	}
}

// products-list từ chối chạy khi file -data thiếu nhóm nào (view chưa
// rebuild, seed chưa nạp). Các kịch bản khác không đọc nhóm listing.
func TestKichBanListing_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("products-list", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		name string
		sua  func(*DuLieu)
		loi  string
	}{
		{"không category", func(d *DuLieu) { d.Listing.Categories = nil }, "rebuild-product-view.sh"},
		{"không shop thật", func(d *DuLieu) { d.Listing.Shops = nil }, "rebuild-product-view.sh"},
		{"không id view (cursor nặng)", func(d *DuLieu) { d.Detail.IDs = nil }, "rebuild-product-view.sh"},
		{"không shop seed", func(d *DuLieu) { d.Seed.Listing.Shops = nil }, "seed-sp1b.sql"},
		{"không cursor biên", func(d *DuLieu) { d.Seed.Listing.Cursors = nil }, "seed-sp1b.sql"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ban := *d
			tc.sua(&ban)
			if _, err := timKichBan("products-list", &ban); err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn chứa %q", err, tc.loi)
			}
		})
	}
	ban := *d
	ban.Listing, ban.Seed.Listing = NhomListing{}, NhomSeedListing{}
	for _, ten := range []string{"shops-id", "products-detail", "products-reviews"} {
		if _, err := timKichBan(ten, &ban); err != nil {
			t.Errorf("%s không cần nhóm listing: %v", ten, err)
		}
	}
}
