package main

import (
	"strings"
	"testing"
)

// docDuLieuMau đọc testdata/du-lieu.json: cùng cấu trúc với output của
// scripts/trafficgen-data.sh, id seed đúng bảng CỐ ĐỊNH của seed 1b.1 và của
// seed detail lát 1b.2 (…0201–…0208); detail.ids/slugs là ba sản phẩm dev thật.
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
