package proxy

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// CompareSpec là cách differ so một rule, khai cạnh rule trong routes.yaml
// (spec §11.5). Rule mang con trỏ tới nó nên Rule vẫn so sánh được bằng ==.
// Chỉ đọc sau khi parse: bảng mới khi Reload có CompareSpec mới, không sửa
// cái cũ.
//
// Khoá của cả hai map là đường JSON ĐÃ CHUẨN HOÁ (chỉ số mảng viết [*], xem
// ChuanHoaDuong), đúng như khai trong routes.yaml.
type CompareSpec struct {
	// Unordered: đường của mảng → danh sách field "by". Dãy khoá by của hai
	// bên phải bằng nhau theo vị trí; trong mỗi đoạn khoá bằng nhau thì so
	// như multiset. by rỗng: cả mảng là một multiset.
	Unordered map[string][]string
	// Volatile: đường của lá mà lệch GIÁ TRỊ (cùng kiểu JSON) ở đó chỉ ra
	// diff_volatile, không phải diff.
	Volatile map[string]bool
}

// ChiUnordered trả bản chỉ giữ Unordered (nil khi s nil hoặc không khai
// unordered). Golden replay dùng nó: dữ liệu fixture đóng băng nên không nới
// volatile, mọi lệch vẫn phải là match (spec §11.5). Không sửa s.
func (s *CompareSpec) ChiUnordered() *CompareSpec {
	if s == nil || len(s.Unordered) == 0 {
		return nil
	}
	return &CompareSpec{Unordered: s.Unordered}
}

// byCua trả danh sách by của mảng tại đường cụ thể path, nếu path (đã chuẩn
// hoá) được khai unordered. An toàn với s nil.
func (s *CompareSpec) byCua(path string) ([]string, bool) {
	if s == nil {
		return nil, false
	}
	by, ok := s.Unordered[ChuanHoaDuong(path)]
	return by, ok
}

// laVolatile: đường cụ thể path (đã chuẩn hoá) được khai volatile. An toàn
// với s nil.
func (s *CompareSpec) laVolatile(path string) bool {
	return s != nil && s.Volatile[ChuanHoaDuong(path)]
}

// duongHopLe là cú pháp đường JSON được khai trong routes.yaml: tên field
// nối bằng ".", chỉ số mảng chỉ được viết [*].
var duongHopLe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*|\[\*\])*$`)

// tenFieldHopLe là cú pháp một tên field trong `by`: field trực tiếp của phần
// tử mảng, không chấm, không [*], không khoảng trắng. Tên sai cú pháp không
// bao giờ có trong phần tử, và differ sẽ báo "thiếu field by" ở MỌI cặp — từ
// chối ngay lúc nạp cho rõ lý do.
var tenFieldHopLe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// chiSoMang là chỉ số mảng cụ thể trong đường differ sinh ra, vd "[12]".
var chiSoMang = regexp.MustCompile(`\[[0-9]+\]`)

// ChuanHoaDuong đưa đường cụ thể differ sinh ra (vd
// "data.skus[0].inventory.updatedAt") về dạng khai trong routes.yaml
// ("data.skus[*].inventory.updatedAt"): mọi chỉ số [n] thành [*]. Dùng chung
// cho differ (tra Unordered/Volatile) và report (gom đường volatile).
func ChuanHoaDuong(p string) string {
	return chiSoMang.ReplaceAllLiteralString(p, "[*]")
}

// unorderedYAML là một phần tử của `unordered:` trong routes.yaml: chuỗi
// (viết tắt, nghĩa là by: []) hoặc {path, by: [..]}.
type unorderedYAML struct {
	Path string
	By   []string
}

// UnmarshalYAML nhận cả hai dạng. Dạng object chỉ nhận key path và by: key
// gõ sai (vd "bye") làm lệch cách so mà không ai hay, nên là lỗi.
func (u *unorderedYAML) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		u.Path = n.Value
		return nil
	case yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			if k := n.Content[i].Value; k != "path" && k != "by" {
				return fmt.Errorf("dòng %d: phần tử unordered chỉ nhận key path và by, gặp %q", n.Content[i].Line, k)
			}
		}
		var m struct {
			Path string   `yaml:"path"`
			By   []string `yaml:"by"`
		}
		if err := n.Decode(&m); err != nil {
			return err
		}
		u.Path, u.By = m.Path, m.By
		return nil
	}
	return fmt.Errorf("dòng %d: phần tử unordered phải là chuỗi hoặc {path, by}", n.Line)
}

// dungSpec validate và dựng CompareSpec từ phần khai của một rule. Không khai
// gì thì trả nil. Lỗi khi: đường sai cú pháp, by có tên field rỗng hoặc sai
// cú pháp (tenFieldHopLe), một đường
// khai hai lần (kể cả vừa unordered vừa volatile), hay một đường unordered
// nằm trong một đường unordered khác (lát 1b không cần, thuật toán giữ đơn
// giản). parseRules gọi hàm này trước khi Store bảng, nên lỗi ở bất kỳ rule
// nào làm cả file bị từ chối.
func dungSpec(unordered []unorderedYAML, volatile []string) (*CompareSpec, error) {
	if len(unordered) == 0 && len(volatile) == 0 {
		return nil, nil
	}
	s := &CompareSpec{}
	daKhai := map[string]string{} // đường → danh sách đã khai nó
	kiem := func(ds, p string) error {
		if !duongHopLe.MatchString(p) {
			return fmt.Errorf("%s: đường %q sai cú pháp (dạng data.items[*].field)", ds, p)
		}
		if truoc, co := daKhai[p]; co {
			return fmt.Errorf("%s: đường %q khai trùng (đã có ở %s)", ds, p, truoc)
		}
		daKhai[p] = ds
		return nil
	}
	for _, u := range unordered {
		if err := kiem("unordered", u.Path); err != nil {
			return nil, err
		}
		for _, b := range u.By {
			if b == "" {
				return nil, fmt.Errorf("unordered %q: by có tên field rỗng", u.Path)
			}
			if !tenFieldHopLe.MatchString(b) {
				return nil, fmt.Errorf("unordered %q: by: tên field %q sai cú pháp (một tên field trực tiếp của phần tử, dạng [A-Za-z_][A-Za-z0-9_]*)", u.Path, b)
			}
		}
		if s.Unordered == nil {
			s.Unordered = map[string][]string{}
		}
		s.Unordered[u.Path] = append([]string{}, u.By...)
	}
	for _, v := range volatile {
		if err := kiem("volatile", v); err != nil {
			return nil, err
		}
		if s.Volatile == nil {
			s.Volatile = map[string]bool{}
		}
		s.Volatile[v] = true
	}
	for _, cha := range unordered {
		for _, con := range unordered {
			if strings.HasPrefix(con.Path, cha.Path+".") || strings.HasPrefix(con.Path, cha.Path+"[") {
				return nil, fmt.Errorf("unordered %q nằm trong unordered %q: không hỗ trợ unordered lồng nhau", con.Path, cha.Path)
			}
		}
	}
	return s, nil
}
