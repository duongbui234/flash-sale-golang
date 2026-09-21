package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestCatalog_CategoriesTreeCoDuBienThe khoá đúng 6 biến thể của kịch bản
// categories-tree theo spec §10.2/§9.4: thường, HEAD, dấu "/" cuối, query
// lạ, Authorization rác, If-None-Match giả — để không ai lỡ tay xoá bớt một
// biến thể khi sửa catalog sau này mà không có test báo.
func TestCatalog_CategoriesTreeCoDuBienThe(t *testing.T) {
	sc, ok := catalog["categories-tree"]
	if !ok {
		t.Fatal("catalog thiếu kịch bản categories-tree")
	}

	muon := map[string]struct {
		method string
		path   string
		query  string
	}{
		"get-thuong":    {http.MethodGet, categoriesTreePath, ""},
		"head":          {http.MethodHead, categoriesTreePath, ""},
		"dau-cham-cuoi": {http.MethodGet, categoriesTreePath + "/", ""},
		"query-la":      {http.MethodGet, categoriesTreePath, "x=1"},
		"auth-rac":      {http.MethodGet, categoriesTreePath, ""},
		"if-none-match": {http.MethodGet, categoriesTreePath, ""},
	}

	if len(sc.Variants) != len(muon) {
		t.Fatalf("có %d biến thể, muốn %d", len(sc.Variants), len(muon))
	}

	thay := map[string]bool{}
	for _, v := range sc.Variants {
		thay[v.Name] = true
		want, ok := muon[v.Name]
		if !ok {
			t.Errorf("biến thể lạ, không có trong danh sách mong đợi: %q", v.Name)
			continue
		}
		if v.Method != want.method || v.Path != want.path || v.Query != want.query {
			t.Errorf("%s: got (method=%s path=%s query=%q), muốn (method=%s path=%s query=%q)",
				v.Name, v.Method, v.Path, v.Query, want.method, want.path, want.query)
		}
	}
	for name := range muon {
		if !thay[name] {
			t.Errorf("thiếu biến thể %q", name)
		}
	}

	// Header đặc thù: chỉ 2 biến thể có header, đúng nội dung theo yêu cầu
	// task 18 (Authorization: Bearer rac, If-None-Match: W/"gia").
	for _, v := range sc.Variants {
		switch v.Name {
		case "auth-rac":
			if got := v.Header.Get("Authorization"); got != "Bearer rac" {
				t.Errorf("auth-rac: Authorization = %q, muốn %q", got, "Bearer rac")
			}
		case "if-none-match":
			if got := v.Header.Get("If-None-Match"); got != `W/"gia"` {
				t.Errorf("if-none-match: If-None-Match = %q, muốn %q", got, `W/"gia"`)
			}
		default:
			if len(v.Header) != 0 {
				t.Errorf("%s: không nên có header, có %v", v.Name, v.Header)
			}
		}
	}
}

// TestVariant_PathKeyBoQuaQueryVaGiuDauCham khoá đúng khoá rate limit theo
// spec §7.3: PathKey không kèm query (query nằm ở field riêng), và dấu "/"
// cuối là một path KHÁC.
func TestVariant_PathKeyBoQuaQueryVaGiuDauCham(t *testing.T) {
	v1 := Variant{Path: categoriesTreePath}
	v2 := Variant{Path: categoriesTreePath, Query: "x=1"}
	if v1.PathKey() != v2.PathKey() {
		t.Fatalf("query không được ảnh hưởng PathKey: %q != %q", v1.PathKey(), v2.PathKey())
	}
	v3 := Variant{Path: categoriesTreePath + "/"}
	if v1.PathKey() == v3.PathKey() {
		t.Fatal("dấu '/' cuối phải tạo PathKey khác")
	}
}

// kieuBienThe: tên các kiểu biến thể của kịch bản theo id (spec SP1 §11.A,
// HOP-DONG Task 12): GET, HEAD, "/" cuối, UUID viết hoa, {uuid}, id seed
// biên, id rác, %FF.
var kieuBienThe = []string{"get", "head", "gach-cuoi", "hoa", "ngoac", "seed", "rac", "ff"}

// Mỗi kịch bản theo id: 20 biến thể đầu tiên (một chu kỳ) đã phủ đủ 8 kiểu,
// nên -n bất kỳ ≥ 20 cũng phủ đủ; path từng kiểu đúng dạng (đã escape, trùng
// EscapedPath phía server); id rác đúng 5%; mọi id thật và mọi id seed đều
// được dùng.
func TestKichBanTheoID_PhuDuBienThe(t *testing.T) {
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		ten       string
		mau       string
		thuc      []string
		seed      []string
		soBienThe int
	}{
		{"categories-breadcrumb", "/api/v1/categories/%s/breadcrumb", d.Categories, d.Seed.Categories, 60},
		{"categories-descendants", "/api/v1/categories/%s/descendants", d.Categories, d.Seed.Categories, 60},
		{"shops-id", "/api/v1/shops/%s", d.Shops, d.Seed.Shops, 40},
		{"products-images", "/api/v1/products/%s/images", d.Products, d.Seed.Products, 40},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			sc, err := timKichBan(tc.ten, d)
			if err != nil {
				t.Fatal(err)
			}
			if sc.Name != tc.ten || len(sc.Variants) != tc.soBienThe {
				t.Fatalf("Name=%q, %d biến thể; muốn %q, %d", sc.Name, len(sc.Variants), tc.ten, tc.soBienThe)
			}
			thay := map[string]bool{}
			for _, v := range sc.Variants[:20] {
				thay[v.Name] = true
			}
			for _, k := range kieuBienThe {
				if !thay[k] {
					t.Errorf("chu kỳ đầu (20 biến thể) thiếu kiểu %q", k)
				}
			}

			path := func(seg string) string { return strings.Replace(tc.mau, "%s", seg, 1) }
			tatCa := append(append([]string{}, tc.thuc...), tc.seed...)
			hopLe := map[string]bool{path("khong-phai-uuid"): true, path("%FF"): true}
			for _, id := range tatCa {
				hopLe[path(id)] = true
				hopLe[path(id)+"/"] = true
				hopLe[path(strings.ToUpper(id))] = true
				hopLe[path("%7B"+id+"%7D")] = true
			}
			dem := map[string]int{}
			dung := map[string]bool{}
			for _, v := range sc.Variants {
				dem[v.Name]++
				if !hopLe[v.Path] {
					t.Errorf("%s: path lạ %q", v.Name, v.Path)
				}
				if v.Query != "" || len(v.Header) != 0 {
					t.Errorf("%s: không được có query/header: %+v", v.Name, v)
				}
				muonMethod := http.MethodGet
				if v.Name == "head" {
					muonMethod = http.MethodHead
				}
				if v.Method != muonMethod {
					t.Errorf("%s: method %s, muốn %s", v.Name, v.Method, muonMethod)
				}
				switch v.Name {
				case "get", "seed":
					dung[v.Path] = true
				case "rac":
					if v.Path != path("khong-phai-uuid") {
						t.Errorf("rac: path %q", v.Path)
					}
				case "ff":
					if v.Path != path("%FF") {
						t.Errorf("ff: path %q", v.Path)
					}
				}
			}
			if dem["rac"]*20 != len(sc.Variants) {
				t.Errorf("id rác %d/%d biến thể, muốn đúng 5%%", dem["rac"], len(sc.Variants))
			}
			for _, id := range tatCa {
				if !dung[path(id)] {
					t.Errorf("id %s không được dùng ở biến thể get/seed nào", id)
				}
			}
		})
	}
}

// Kịch bản theo id cần -data, và cần đủ cả id thật lẫn id seed (seed 1b.1,
// spec §11.1): thiếu seed thì phiên shadow ra "0 diff" mà không đi qua nhánh
// biên nào — dừng ngay, không bắn.
func TestKichBanTheoID_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("shops-id", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	khongSeed := *d
	khongSeed.Seed.Shops = nil
	if _, err := timKichBan("shops-id", &khongSeed); err == nil || !strings.Contains(err.Error(), "seed-sp1b.sql") {
		t.Errorf("thiếu seed: err = %v, muốn chỉ tới scripts/seed-sp1b.sql", err)
	}
	khongThuc := *d
	khongThuc.Products = nil
	if _, err := timKichBan("products-images", &khongThuc); err == nil || !strings.Contains(err.Error(), "id thật") {
		t.Errorf("thiếu id thật: err = %v", err)
	}
	// Kịch bản tĩnh không cần -data.
	if sc, err := timKichBan("categories-tree", nil); err != nil || sc.Name != "categories-tree" {
		t.Errorf("categories-tree: %q %v", sc.Name, err)
	}
	if _, err := timKichBan("khong-ton-tai", d); err == nil {
		t.Error("tên kịch bản lạ phải là lỗi")
	}
}

// kieuBienTheDetail: 12 kiểu biến thể của kịch bản products-detail (HOP-DONG
// 1b.2 §5, cộng "pct00" thêm trước PR cắt route). coToken: biến thể mang access token của người dùng ảo.
var kieuBienTheDetail = map[string]struct{ coToken bool }{
	"get": {true}, "slug": {true}, "head": {true}, "gach-cuoi": {true}, "hoa": {true}, "slug-hoa": {true},
	"seed": {true}, "bearer-thua": {true}, "rac": {true}, "pct00": {true},
	"khong-token": {false}, "ff": {false},
}

// products-detail: chu kỳ đầu (20 biến thể) phủ đủ 12 kiểu; id rác và "%00"
// (ca duy nhất ra 500 ở route này) mỗi thứ đúng 1/20; mỗi chu kỳ có 14 slot
// chắc chắn 2xx khi view đã rebuild (id/slug thật, có
// token) cộng 1 slot seed; path từng kiểu đúng dạng; token không nằm trong
// Variant; mọi id, slug và id seed đều được dùng.
func TestKichBanDetail_PhuDuBienThe(t *testing.T) {
	d := docDuLieuMau(t)
	sc, err := timKichBan("products-detail", d)
	if err != nil {
		t.Fatal(err)
	}
	// 3 id / 11 slot, 3 slug / 3 slot, 8 id seed / 1 slot ⇒ 8 chu kỳ.
	if sc.Name != "products-detail" || len(sc.Variants) != 160 {
		t.Fatalf("Name=%q, %d biến thể; muốn products-detail, 160", sc.Name, len(sc.Variants))
	}
	thay := map[string]bool{}
	for _, v := range sc.Variants[:20] {
		thay[v.Name] = true
	}
	for k := range kieuBienTheDetail {
		if !thay[k] {
			t.Errorf("chu kỳ đầu (20 biến thể) thiếu kiểu %q", k)
		}
	}

	path := func(seg string) string { return "/api/v1/products/" + seg }
	laID, laSlug, laSlugHoa, laSeed := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, id := range d.Detail.IDs {
		laID[id] = true
	}
	for _, s := range d.Detail.Slugs {
		laSlug[path(url.PathEscape(s))] = true
		laSlugHoa[path(url.PathEscape(strings.ToUpper(s)))] = true
	}
	for _, id := range d.Seed.Detail {
		laSeed[path(id)] = true
	}
	dem := map[string]int{}
	dung := map[string]bool{}
	for i, v := range sc.Variants {
		dem[v.Name]++
		kieu, ok := kieuBienTheDetail[v.Name]
		if !ok {
			t.Fatalf("biến thể %d: kiểu lạ %q", i, v.Name)
		}
		if v.Auth != kieu.coToken {
			t.Errorf("%s: Auth = %v, muốn %v", v.Name, v.Auth, kieu.coToken)
		}
		if muon := map[bool]string{true: " thua"}[v.Name == "bearer-thua"]; v.AuthDuoi != muon {
			t.Errorf("%s: AuthDuoi = %q, muốn %q", v.Name, v.AuthDuoi, muon)
		}
		if v.Query != "" || len(v.Header) != 0 {
			t.Errorf("%s: không được có query/header (token gắn lúc bắn): %+v", v.Name, v)
		}
		if muon := map[bool]string{true: http.MethodHead, false: http.MethodGet}[v.Name == "head"]; v.Method != muon {
			t.Errorf("%s: method %s, muốn %s", v.Name, v.Method, muon)
		}
		seg := strings.TrimPrefix(v.Path, "/api/v1/products/")
		hopLe := false
		switch v.Name {
		case "get", "head", "bearer-thua", "khong-token":
			hopLe = laID[seg]
		case "gach-cuoi":
			hopLe = strings.HasSuffix(seg, "/") && laID[strings.TrimSuffix(seg, "/")]
		case "hoa":
			hopLe = seg == strings.ToUpper(seg) && laID[strings.ToLower(seg)]
		case "slug":
			hopLe = laSlug[v.Path]
		case "slug-hoa":
			hopLe = laSlugHoa[v.Path] && !laSlug[v.Path]
		case "seed":
			hopLe = laSeed[v.Path]
		case "rac":
			hopLe = seg == "khong-phai-uuid"
		case "pct00":
			hopLe = seg == "%00"
		case "ff":
			hopLe = seg == "%FF"
		}
		if !hopLe {
			t.Errorf("%s: path %q sai dạng", v.Name, v.Path)
		}
		if v.Name != "khong-token" && v.Name != "slug-hoa" {
			dung[v.Path] = true
		}
	}
	soChuKy := len(sc.Variants) / 20
	if dem["rac"] != soChuKy {
		t.Errorf("id rác %d/%d biến thể, muốn đúng 1/20", dem["rac"], len(sc.Variants))
	}
	// Mỗi 500 làm NestJS ghi một stack trace vào log: giữ đúng 1/20 như id rác
	// của bốn route 1b.1.
	if dem["pct00"] != soChuKy {
		t.Errorf("%%00 %d/%d biến thể, muốn đúng 1/20", dem["pct00"], len(sc.Variants))
	}
	chac2xx := dem["get"] + dem["slug"] + dem["head"] + dem["gach-cuoi"] + dem["hoa"] + dem["bearer-thua"]
	if chac2xx != 14*soChuKy || dem["seed"] != soChuKy {
		t.Errorf("%d slot id/slug thật có token và %d slot seed trên %d chu kỳ; muốn 14 và 1 mỗi chu kỳ",
			chac2xx, dem["seed"], soChuKy)
	}
	for _, id := range d.Detail.IDs {
		if !dung[path(id)] {
			t.Errorf("id %s không được dùng ở biến thể get/head/bearer-thua nào", id)
		}
	}
	for p := range laSlug {
		if !dung[p] {
			t.Errorf("slug %s không được dùng", p)
		}
	}
	for p := range laSeed {
		if !dung[p] {
			t.Errorf("id seed %s không được dùng", p)
		}
	}
}

// products-detail từ chối chạy khi file -data thiếu nhóm nào: view chưa
// rebuild (detail.ids rỗng) thì mọi request là 404 == 404, phiên shadow "đạt"
// mà không so được gì (HOP-DONG 1b.2 §5).
func TestKichBanDetail_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("products-detail", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		name string
		sua  func(*DuLieu)
		loi  string
	}{
		{"view rỗng", func(d *DuLieu) { d.Detail.IDs = nil }, "rebuild-product-view.sh"},
		{"không slug", func(d *DuLieu) { d.Detail.Slugs = nil }, "detail.slugs"},
		{"không seed", func(d *DuLieu) { d.Seed.Detail = nil }, "seed-sp1b.sql"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ban := *d
			tc.sua(&ban)
			if _, err := timKichBan("products-detail", &ban); err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn chứa %q", err, tc.loi)
			}
		})
	}
	// Bốn kịch bản 1b.1 không đọc nhóm detail: thiếu nó vẫn chạy.
	ban := *d
	ban.Detail, ban.Seed.Detail = NhomDetail{}, nil
	if _, err := timKichBan("shops-id", &ban); err != nil {
		t.Errorf("shops-id không cần nhóm detail: %v", err)
	}
}
