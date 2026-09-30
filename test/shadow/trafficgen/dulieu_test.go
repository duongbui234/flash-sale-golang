package main

import (
	"strings"
	"testing"
)

// docDuLieuMau đọc testdata/du-lieu.json: cùng cấu trúc với output của
// scripts/trafficgen-data.sh, id seed đúng bảng CỐ ĐỊNH của seed 1b.1, của
// seed detail lát 1b.2 (…0201–…0208), của seed review lát 1c (product …0209,
// …0205; review …7063, …7065, …7066, …7101) và của listing (shop …0104 cùng
// chín dòng view …0201–…0209 của nó); detail.ids/slugs và reviews.products là
// ba sản phẩm dev thật; listing là ba category và ba shop dev thật có sản
// phẩm hiện; search.prefixes là sáu tiền tố đầu (theo md5) của output thật
// ngày 2026-09-29; search.words là sáu từ đầu (theo md5) và seed.search là
// category tổ tiên …0403 cùng shop …0104 của output thật ngày 2026-09-30.
func docDuLieuMau(t *testing.T) *DuLieu {
	t.Helper()
	d, err := DocFileDuLieu("testdata/du-lieu.json")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDocDuLieu_DocDuNhom(t *testing.T) {
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		nhom string
		ids  []string
		muon int
	}{
		{"categories", d.Categories, 3},
		{"shops", d.Shops, 3},
		{"products", d.Products, 3},
		{"seed.categories", d.Seed.Categories, 6},
		{"seed.shops", d.Seed.Shops, 4},
		{"seed.products", d.Seed.Products, 4},
		{"detail.ids", d.Detail.IDs, 3},
		{"detail.slugs", d.Detail.Slugs, 3},
		{"seed.detail", d.Seed.Detail, 8},
		{"reviews.products", d.Reviews.Products, 3},
		{"seed.reviews.products", d.Seed.Reviews.Products, 2},
		{"seed.reviews.cursors", d.Seed.Reviews.Cursors, 4},
		{"listing.categories", d.Listing.Categories, 3},
		{"listing.shops", d.Listing.Shops, 3},
		{"seed.listing.shops", d.Seed.Listing.Shops, 1},
		{"seed.listing.cursors", d.Seed.Listing.Cursors, 9},
		{"search.prefixes", d.Search.Prefixes, 6},
		{"search.words", d.Search.Words, 6},
		{"seed.search.categories", d.Seed.Search.Categories, 1},
		{"seed.search.shops", d.Seed.Search.Shops, 1},
	} {
		if len(tc.ids) != tc.muon {
			t.Errorf("%s: %d id, muốn %d", tc.nhom, len(tc.ids), tc.muon)
		}
	}
	if d.Seed.Shops[0] != "5b1b0000-0000-7000-8000-000000000101" {
		t.Errorf("seed.shops[0] = %q", d.Seed.Shops[0])
	}
	if d.Detail.Slugs[0] != "handcrafted-bronze-chair-eac04d3d484b" || d.Seed.Detail[7] != "5b1b0000-0000-7000-8000-000000000208" {
		t.Errorf("detail.slugs[0] = %q, seed.detail[7] = %q", d.Detail.Slugs[0], d.Seed.Detail[7])
	}
	// Product nhiều review hiện nhất đứng đầu: kịch bản products-reviews nối
	// trang trên phần tử đầu.
	if d.Seed.Reviews.Products[0] != "5b1b0000-0000-7000-8000-000000000209" ||
		d.Seed.Reviews.Cursors[3] != "5b1b0000-0000-7000-8000-000000007101" {
		t.Errorf("seed.reviews.products[0] = %q, seed.reviews.cursors[3] = %q",
			d.Seed.Reviews.Products[0], d.Seed.Reviews.Cursors[3])
	}
	if d.Seed.Listing.Shops[0] != "5b1b0000-0000-7000-8000-000000000104" ||
		d.Seed.Listing.Cursors[7] != "5b1b0000-0000-7000-8000-000000000208" {
		t.Errorf("seed.listing.shops[0] = %q, seed.listing.cursors[7] = %q", d.Seed.Listing.Shops[0], d.Seed.Listing.Cursors[7])
	}
	if d.Search.Prefixes[0] != "awe" || d.Search.Prefixes[5] != "elec" {
		t.Errorf("search.prefixes = %q", d.Search.Prefixes)
	}
	if d.Search.Words[0] != "refined" || d.Search.Words[5] != "generic" {
		t.Errorf("search.words = %q", d.Search.Words)
	}
	if d.Seed.Search.Categories[0] != "5b1b0000-0000-7000-8000-000000000403" ||
		d.Seed.Search.Shops[0] != "5b1b0000-0000-7000-8000-000000000104" {
		t.Errorf("seed.search = %+v", d.Seed.Search)
	}
}

// File -data sai phải dừng trafficgen trước khi bắn: id sai dạng sẽ thành
// biến thể lạ (UUID hoa của một chuỗi đã hoa...), nhóm lẫn seed làm tỉ lệ
// ca biên sai, trường lạ là dấu hiệu script và trafficgen đã lệch nhau.
func TestDocDuLieu_BaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		loi  string
	}{
		{"trường lạ", `{"categories":[],"shop":[]}`, "shop"},
		{"id viết hoa", `{"shops":["019EA7E7-6E9F-700E-A06F-5D19AD2AE137"]}`, "không phải UUID chữ thường"},
		{"id không phải uuid", `{"products":["abc"]}`, "không phải UUID chữ thường"},
		{"id seed trong nhóm thật", `{"shops":["5b1b0000-0000-7000-8000-000000000101"]}`, "nhóm id thật"},
		{"id thật trong nhóm seed", `{"seed":{"shops":["019ea7e7-6e9f-700e-a06f-5d19ad2ae137"]}}`, "thiếu tiền tố seed"},
		{"thừa dữ liệu sau object", `{"shops":[]} {}`, "sau object JSON"},
		{"detail: trường lạ", `{"detail":{"id":[]}}`, "id"},
		{"detail không phải object", `{"detail":[]}`, "cannot unmarshal"},
		{"detail.ids viết hoa", `{"detail":{"ids":["019EA7E7-739F-752A-A731-EAC04D3D484B"]}}`, "không phải UUID chữ thường"},
		{"detail.ids là id seed", `{"detail":{"ids":["5b1b0000-0000-7000-8000-000000000205"]}}`, "nhóm id thật"},
		{"slug rỗng", `{"detail":{"slugs":[""]}}`, "slug rỗng"},
		{"slug có dạng UUID", `{"detail":{"slugs":["019EA7E7-739f-752a-a731-eac04d3d484b"]}}`, "có dạng UUID"},
		{"slug không có chữ thường", `{"detail":{"slugs":["123-456"]}}`, "không có chữ thường"},
		{"seed.detail không phải id seed", `{"seed":{"detail":["019ea7e7-739f-752a-a731-eac04d3d484b"]}}`, "thiếu tiền tố seed"},
		{"seed.detail là object", `{"seed":{"detail":{"ids":[]}}}`, "cannot unmarshal"},
		{"reviews.products là id seed", `{"reviews":{"products":["5b1b0000-0000-7000-8000-000000000209"]}}`, "nhóm id thật"},
		{"reviews: cursor biên chỉ có ở seed", `{"reviews":{"cursors":[]}}`, "cursors"},
		{"seed.reviews.products là id thật", `{"seed":{"reviews":{"products":["019ea7e7-739f-752a-a731-eac04d3d484b"]}}}`, "thiếu tiền tố seed"},
		{"seed.reviews.cursors viết hoa", `{"seed":{"reviews":{"cursors":["5B1B0000-0000-7000-8000-000000007063"]}}}`, "không phải UUID chữ thường"},
		{"seed.reviews không phải object", `{"seed":{"reviews":[]}}`, "cannot unmarshal"},
		{"listing.shops là id seed", `{"listing":{"shops":["5b1b0000-0000-7000-8000-000000000104"]}}`, "nhóm id thật"},
		{"listing.categories viết hoa", `{"listing":{"categories":["019EA7E7-7176-728B-B5A1-B1C3F825BF7A"]}}`,
			"không phải UUID chữ thường"},
		{"listing: cursor biên chỉ có ở seed", `{"listing":{"cursors":[]}}`, "cursors"},
		{"seed.listing.shops là id thật", `{"seed":{"listing":{"shops":["019ea7e7-6ea5-75ad-80ce-8fbb4cd5d9bf"]}}}`,
			"thiếu tiền tố seed"},
		{"seed.listing.cursors không phải uuid", `{"seed":{"listing":{"cursors":["abc"]}}}`, "không phải UUID chữ thường"},
		{"seed.listing không phải object", `{"seed":{"listing":[]}}`, "cannot unmarshal"},
		{"search: trường lạ", `{"search":{"tienTo":[]}}`, "tienTo"},
		{"search không phải object", `{"search":[]}`, "cannot unmarshal"},
		{"search.prefixes viết hoa", `{"search":{"prefixes":["Ha"]}}`, "không phải tiền tố"},
		{"search.prefixes một ký tự", `{"search":{"prefixes":["h"]}}`, "không phải tiền tố"},
		{"search.prefixes sáu ký tự", `{"search":{"prefixes":["handcr"]}}`, "không phải tiền tố"},
		{"search.prefixes có dấu", `{"search":{"prefixes":["sản"]}}`, "không phải tiền tố"},
		{"search.prefixes có khoảng trắng", `{"search":{"prefixes":["so f"]}}`, "không phải tiền tố"},
		{"search.prefixes rỗng", `{"search":{"prefixes":[""]}}`, "không phải tiền tố"},
		{"search.words viết hoa", `{"search":{"words":["Refined"]}}`, "không phải từ"},
		{"search.words một ký tự", `{"search":{"words":["r"]}}`, "không phải từ"},
		{"search.words 51 ký tự", `{"search":{"words":["` + strings.Repeat("a", 51) + `"]}}`, "không phải từ"},
		{"search.words có dấu", `{"search":{"words":["sản"]}}`, "không phải từ"},
		{"search.words hai từ", `{"search":{"words":["soft bronze"]}}`, "không phải từ"},
		{"search.words có dấu câu", `{"search":{"words":["soap,"]}}`, "không phải từ"},
		{"search.words rỗng", `{"search":{"words":[""]}}`, "không phải từ"},
		{"seed.search: trường lạ", `{"seed":{"search":{"words":[]}}}`, "words"},
		{"seed.search không phải object", `{"seed":{"search":[]}}`, "cannot unmarshal"},
		{"seed.search.categories là id thật", `{"seed":{"search":{"categories":["019ea7e7-7176-728b-b5a1-b1c3f825bf7a"]}}}`,
			"thiếu tiền tố seed"},
		{"seed.search.shops viết hoa", `{"seed":{"search":{"shops":["5B1B0000-0000-7000-8000-000000000104"]}}}`,
			"không phải UUID chữ thường"},
		{"search: category tổ tiên chỉ có ở seed", `{"search":{"categories":[]}}`, "categories"},
		{"không phải JSON", `nope`, "invalid character"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := DocDuLieu(strings.NewReader(tc.json))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", d)
			}
			if !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("lỗi = %v; muốn chứa %q", err, tc.loi)
			}
		})
	}
}
