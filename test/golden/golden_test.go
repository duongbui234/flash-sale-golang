package golden

import (
	"slices"
	"strings"
	"testing"
)

// requests.yaml đọc ở chế độ strict: gõ sai tên trường (vd `fixtures:` thay
// vì `fixture:`) phải là lỗi. Đọc lỏng thì trường sai bị bỏ qua im lặng — mục
// đó thành "không kèm fixture", và mọi test dựa vào trường ấy xanh rỗng.
func TestDocYeuCauChup_TruongLaBaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name string
		yaml string
		ten  string // tên trường lạ phải có trong lỗi
	}{
		{
			name: "fixtures thay vì fixture",
			yaml: `
- id: categories-tree
  method: GET
  path: /api/v1/categories/tree
  fixtures: [catalog.categories]
`,
			ten: "fixtures",
		},
		{
			name: "etag_from thay vì etagFrom",
			yaml: `
- id: categories-tree-if-none-match
  method: GET
  path: /api/v1/categories/tree
  etag_from: categories-tree
`,
			ten: "etag_from",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := docYeuCauChup([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("không báo lỗi với trường lạ %q; đọc được %+v", tc.ten, reqs)
			}
			if !strings.Contains(err.Error(), tc.ten) {
				t.Errorf("lỗi không nêu trường lạ %q: %v", tc.ten, err)
			}
		})
	}
}

func TestDocYeuCauChup_DocDuTruong(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/a?x=1
  body: '{"k":1}'
  headers:
    Authorization: 'Bearer rac'
  special: login-logout-reuse
  note: ghi chú
  fixture: [catalog.categories, catalog.products]
  etagFrom: b
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 {
		t.Fatalf("đọc được %d mục, muốn 1", len(reqs))
	}
	r := reqs[0]
	if r.ID != "a" || r.Method != "GET" || r.Path != "/api/v1/a?x=1" || r.Body != `{"k":1}` ||
		r.Headers["Authorization"] != "Bearer rac" || r.Special != "login-logout-reuse" ||
		r.Note != "ghi chú" || r.EtagFrom != "b" ||
		!slices.Equal(r.Fixture, []string{"catalog.categories", "catalog.products"}) {
		t.Errorf("đọc sai: %+v", r)
	}
}

// Phần tử `fixture` dạng WHERE (spec SP1 §11.6) được đọc nguyên văn, và dạng
// nguyên bảng vẫn dùng được trong cùng danh sách.
func TestDocYeuCauChup_FixtureWhereHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000204/images
  fixture:
    - catalog.categories
    - "catalog.products WHERE id = '5b1b0000-0000-7000-8000-000000000204'"
    - "catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products WHERE deleted = 0 LIMIT 1)"
`))
	if err != nil {
		t.Fatal(err)
	}
	muon := []string{
		"catalog.categories",
		"catalog.products WHERE id = '5b1b0000-0000-7000-8000-000000000204'",
		"catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products WHERE deleted = 0 LIMIT 1)",
	}
	if !slices.Equal(reqs[0].Fixture, muon) {
		t.Errorf("fixture = %q, muốn %q", reqs[0].Fixture, muon)
	}
}

// Phần tử `fixture` sai dạng là lỗi ngay ở `make test`, theo cùng luật với
// scripts/dump-fixture.sh — không đợi tới lượt chụp golden mới biết.
func TestDocYeuCauChup_FixtureSaiDangBaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fixture string // dòng YAML sau "fixture: "
		loi     string // chuỗi con phải có trong lỗi
	}{
		{"thiếu schema", `["categories"]`, "sai dạng"},
		{"chữ hoa trong tên bảng", `["catalog.Shops"]`, "sai dạng"},
		{"where viết thường", `["catalog.shops where id = 1"]`, "sai dạng"},
		{"hai dấu cách trước WHERE", `["catalog.shops  WHERE id = 1"]`, "sai dạng"},
		{"xuống dòng trong điều kiện", `["catalog.shops WHERE id = 1\nOR true"]`, "sai dạng"},
		{"điều kiện rỗng", `["catalog.shops WHERE   "]`, "điều kiện WHERE rỗng"},
		{"có dấu chấm phẩy", `["catalog.shops WHERE id = 1; DELETE FROM catalog.shops"]`, "không được chứa ';'"},
		{"bảng khai hai lần", `["catalog.shops", "catalog.shops WHERE id = 1"]`, "khai hơn một lần"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "- id: muc-thu\n  method: GET\n  path: /api/v1/x\n  fixture: " + tc.fixture + "\n"
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), "muc-thu") {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
}

// File rỗng không phải "không có mục nào để chụp" hợp lệ: capture-golden.sh
// không có gì để chụp và test đồng bộ requests.yaml ↔ golden mất căn cứ.
func TestDocYeuCauChup_RongBaoLoi(t *testing.T) {
	for _, raw := range []string{"", "# chỉ có comment\n", "[]\n"} {
		if reqs, err := docYeuCauChup([]byte(raw)); err == nil {
			t.Errorf("%q: không báo lỗi; đọc được %+v", raw, reqs)
		}
	}
}
