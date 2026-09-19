package proxy

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseRules_CompareSpec (spec §11.5): unordered/volatile khai cạnh rule
// trong routes.yaml. `unordered` nhận chuỗi (viết tắt của by: []) hoặc
// {path, by}; `volatile` là danh sách đường. Rule không khai gì có Spec nil.
func TestParseRules_CompareSpec(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/categories/{id}/descendants"
  mode: shadow
  unordered:
    - path: data
      by: [depth]
- match: "GET /api/v1/products/{productId}/images"
  mode: shadow
  unordered: [{path: data, by: [position, createdAt]}]
  volatile: [data.viewedAt, "data.skus[*].soldCount"]
- match: "GET /api/v1/x"
  mode: shadow
  unordered: [data.a, data.b]
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	want := []*CompareSpec{
		{Unordered: map[string][]string{"data": {"depth"}}},
		{
			Unordered: map[string][]string{"data": {"position", "createdAt"}},
			Volatile:  map[string]bool{"data.viewedAt": true, "data.skus[*].soldCount": true},
		},
		{Unordered: map[string][]string{"data.a": {}, "data.b": {}}},
		nil,
		nil,
	}
	rules := tbl.Rules()
	for i, r := range rules {
		if !reflect.DeepEqual(r.Spec, want[i]) {
			t.Errorf("rule %q: Spec = %+v, muốn %+v", r.Match, r.Spec, want[i])
		}
	}

	// Match trả cùng Rule (cùng con trỏ Spec) với Rules(): Rule vẫn so sánh
	// được bằng == và làm khoá map (golden_fixture_test dùng map[proxy.Rule]bool).
	got := tbl.Match("GET", "/api/v1/products/7c9e6679/images")
	if got != rules[1] {
		t.Errorf("Match = %+v, muốn đúng Rules()[1] = %+v", got, rules[1])
	}
	if phu := map[Rule]bool{got: true}; !phu[rules[1]] {
		t.Error("Rule không dùng được làm khoá map")
	}
}

// TestParseRules_CompareSpecSai: validate toàn-hoặc-không ngay trong
// parseRules. Mỗi ca sai làm cả file bị từ chối, kèm lý do.
func TestParseRules_CompareSpecSai(t *testing.T) {
	tests := []struct{ ten, spec, loi string }{
		{"đường kết thúc bằng chấm", `volatile: [data.]`, `"data." sai cú pháp`},
		{"chỉ số cụ thể thay vì [*]", `volatile: ["data[0].x"]`, `"data[0].x" sai cú pháp`},
		{"bắt đầu bằng số", `unordered: [1data]`, `"1data" sai cú pháp`},
		{"hai chấm liền", `volatile: [data..x]`, `"data..x" sai cú pháp`},
		{"ngoặc không đóng", `unordered: ["data[*"]`, `"data[*" sai cú pháp`},
		{"đường rỗng", `unordered: [{by: [depth]}]`, `"" sai cú pháp`},
		{"by có tên rỗng", `unordered: [{path: data, by: [depth, ""]}]`, `by có tên field rỗng`},
		{"by là đường có chấm", `unordered: [{path: data, by: [data.position]}]`, `by: tên field "data.position" sai cú pháp`},
		{"by có khoảng trắng", `unordered: [{path: data, by: [" position"]}]`, `by: tên field " position" sai cú pháp`},
		{"by có [*]", `unordered: [{path: data, by: ["tags[*]"]}]`, `by: tên field "tags[*]" sai cú pháp`},
		{"by bắt đầu bằng số", `unordered: [{path: data, by: [1st]}]`, `by: tên field "1st" sai cú pháp`},
		{"unordered khai trùng", `unordered: [data, {path: data, by: [depth]}]`, `"data" khai trùng`},
		{"volatile khai trùng", `volatile: [data.a, data.a]`, `"data.a" khai trùng`},
		{"một đường vừa unordered vừa volatile", "unordered: [data.a]\n  volatile: [data.a]", `"data.a" khai trùng`},
		{"unordered lồng nhau", `unordered: [data, "data[*].skus"]`, `"data[*].skus" nằm trong unordered "data"`},
		{"unordered lồng nhau, khai con trước", `unordered: [data.a.b, data.a]`, `"data.a.b" nằm trong unordered "data.a"`},
		{"key lạ trong phần tử unordered", `unordered: [{path: data, bye: [depth]}]`, `"bye"`},
		{"phần tử unordered là mảng", `unordered: [[data]]`, `chuỗi hoặc {path, by}`},
		{"key lạ ở rule", `volatil: [data.a]`, `volatil`},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			_, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "GET /api/v1/x"
  mode: shadow
  `+tc.spec+`
- match: "*"
  mode: nest
`))
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn lỗi chứa %q", err, tc.loi)
			}
		})
	}
}

// TestTable_ReloadSpecSai_GiuBangCu: routes.yaml sửa spec sai lúc SIGHUP thì
// Reload lỗi và bảng cũ (kể cả Spec cũ) được giữ nguyên.
func TestTable_ReloadSpecSai_GiuBangCu(t *testing.T) {
	tbl := tableWithMode(t, `- match: "GET /api/v1/x"
  mode: shadow
  volatile: [data.a]
`)
	if err := tbl.Reload(writeTemp(t, `- match: "GET /api/v1/x"
  mode: shadow
  volatile: ["data[0]"]
`)); err == nil {
		t.Fatal("Reload với đường sai cú pháp: err = nil, muốn lỗi")
	}
	got := tbl.Match("GET", "/api/v1/x")
	if got.Spec == nil || !got.Spec.Volatile["data.a"] {
		t.Errorf("sau Reload lỗi: Spec = %+v, muốn Spec cũ (volatile data.a)", got.Spec)
	}
}

// TestChuanHoaDuong: đường cụ thể differ sinh ra (chỉ số mảng thật) được đưa
// về dạng khai trong routes.yaml trước khi tra unordered/volatile.
func TestChuanHoaDuong(t *testing.T) {
	tests := []struct{ vao, ra string }{
		{"data", "data"},
		{"data[0]", "data[*]"},
		{"data.skus[12].inventory.updatedAt", "data.skus[*].inventory.updatedAt"},
		{"data[3][10]", "data[*][*]"},
		{"data.skus[*].soldCount", "data.skus[*].soldCount"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := ChuanHoaDuong(tc.vao); got != tc.ra {
			t.Errorf("ChuanHoaDuong(%q) = %q, muốn %q", tc.vao, got, tc.ra)
		}
	}
}
