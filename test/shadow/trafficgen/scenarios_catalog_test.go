package main

import (
	"net/http"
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
