package main

import (
	"net/http"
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
