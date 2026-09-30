package golden

import (
	"strings"
	"testing"
)

// Mục special tb-het hợp lệ (spec SP1 §13.A2): TbHet trả tên bucket theo route
// và IP duy nhất của X-Forwarded-For; "/" cuối, query, HEAD và IPv6 đều nhận.
// GET /api/v1/search (3 segment, lát 1d.2) dùng bucket "search".
func TestTbHet_DocDuocVaTraBucket(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: popular-429
  method: GET
  path: /api/v1/search/popular
  special: tb-het
  headers:
    X-Forwarded-For: 10.77.10.31
- id: popular-head-429
  method: HEAD
  path: /api/v1/search/popular/?x=1
  special: tb-het
  headers:
    x-forwarded-for: 'fd00::31'
- id: suggest-429
  method: GET
  path: /api/v1/search/suggest?q=ab
  special: tb-het
  headers:
    X-Forwarded-For: 10.77.10.33
    Authorization: Bearer rac
- id: search-429
  method: GET
  path: /api/v1/search?q=zzqy
  special: tb-het
  headers:
    X-Forwarded-For: 10.77.10.41
- id: search-head-429
  method: HEAD
  path: /api/v1/search/?q=zzqy
  special: tb-het
  headers:
    X-Forwarded-For: 10.77.10.42
- id: search-khong-query-429
  method: GET
  path: /api/v1/search
  special: tb-het
  headers:
    X-Forwarded-For: 10.77.10.43
`))
	if err != nil {
		t.Fatal(err)
	}
	for i, muon := range [][2]string{{"popular", "10.77.10.31"}, {"popular", "fd00::31"}, {"suggest", "10.77.10.33"},
		{"search", "10.77.10.41"}, {"search", "10.77.10.42"}, {"search", "10.77.10.43"}} {
		ten, ip, err := reqs[i].TbHet()
		if err != nil || ten != muon[0] || ip != muon[1] {
			t.Errorf("mục %s: TbHet() = %q, %q, %v; muốn %q, %q", reqs[i].ID, ten, ip, err, muon[0], muon[1])
		}
	}
	if _, _, err := (Request{ID: "x", Path: "/api/v1/search/popular"}).TbHet(); err == nil ||
		!strings.Contains(err.Error(), `không phải "tb-het"`) {
		t.Errorf("TbHet() trên mục không special: err = %v, muốn lỗi", err)
	}
}

// Luật của tb-het trên requests.yaml: sai là `make test` đỏ, không đợi tới lượt
// chụp. Cùng luật với kiem_tb_het của scripts/capture-golden.sh.
func TestTbHet_SaiLuat(t *testing.T) {
	const xff = "  headers:\n    X-Forwarded-For: 10.77.10.31\n"
	for _, tc := range []struct {
		name, method, path, them, loi string
	}{
		{"thiếu X-Forwarded-For", "GET", "/api/v1/search/popular", "", "thiếu header X-Forwarded-For"},
		{"XFF là danh sách", "GET", "/api/v1/search/popular", "  headers:\n    X-Forwarded-For: '10.0.0.1, 10.0.0.2'\n", "phải là MỘT địa chỉ IP"},
		{"XFF không phải IP", "GET", "/api/v1/search/popular", "  headers:\n    X-Forwarded-For: abc\n", "phải là MỘT địa chỉ IP"},
		{"XFF khai hai lần", "GET", "/api/v1/search/popular", "  headers:\n    X-Forwarded-For: 10.0.0.1\n    x-forwarded-for: 10.0.0.2\n", "khai 2 lần"},
		{"method POST", "POST", "/api/v1/search/popular", xff, `method "POST"`},
		{"route không có TokenBucket", "GET", "/api/v1/categories/tree", xff, "không phải route có TokenBucket"},
		{"biến thể viết hoa (về Nest, ID-003)", "GET", "/api/v1/Search/Popular", xff, "không phải route có TokenBucket"},
		{"hai / cuối", "GET", "/api/v1/search/popular//", xff, "không phải route có TokenBucket"},
		{"search: hai / cuối", "GET", "/api/v1/search//?q=ab", xff, "không phải route có TokenBucket"},
		{"search: segment thứ tư", "GET", "/api/v1/search/x?q=ab", xff, "không phải route có TokenBucket"},
		{"search: dính chữ", "GET", "/api/v1/searchx?q=ab", xff, "không phải route có TokenBucket"},
		{"search: viết hoa", "GET", "/api/v1/Search?q=ab", xff, "không phải route có TokenBucket"},
		{"search: kèm es", "GET", "/api/v1/search?q=ab", xff + "  es: vcr\n", "không được kèm special"},
		{"kèm redis", "GET", "/api/v1/search/popular", xff + "  redis:\n    search:popular:v1:top20: '[]'\n", "không được kèm redis"},
		{"kèm fixture", "GET", "/api/v1/search/popular", xff + "  fixture: [search.search_log]\n", "không được kèm fixture"},
		{"kèm etagFrom", "GET", "/api/v1/search/popular", xff + "  etagFrom: nguon\n", "không được kèm etagFrom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "- id: nguon\n  method: GET\n  path: /api/v1/search/popular\n" +
				"- id: muc-thu\n  method: " + tc.method + "\n  path: " + tc.path + "\n  special: tb-het\n" + tc.them
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), `"muc-thu"`) {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
}
