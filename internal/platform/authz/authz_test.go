package authz

// Test không hạ tầng (job unit) của platform/authz (spec SP2 §13.1 M1,
// §13.4.1; hợp đồng soạn plan 2c §2 Task 1). Oracle là snapshot
// testdata/permissions-node.json do scripts/probe/p-permissions.mjs sinh từ
// @flash-sale/shared-types (dist, qua node_modules của backend Nest): không
// chép tay danh sách quyền. Tên hằng đọc từ authz.go bằng go/parser, vì Go
// không phản chiếu được tên hằng lúc chạy.

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// snapshotQuyen là permissions-node.json (hợp đồng 2c §2 Task 1):
// {"_dau","permissions":[[đường dẫn, khoá]…],"rolePermissions":{ADMIN,SELLER,
// USER},"roleHierarchy":[[cha, con]…]}.
type snapshotQuyen struct {
	Dau             map[string]string          `json:"_dau"`
	Permissions     [][]string                 `json:"permissions"`
	RolePermissions map[string]json.RawMessage `json:"rolePermissions"`
	RoleHierarchy   [][]string                 `json:"roleHierarchy"`
}

// docSnapshotQuyen đọc snapshot (không nhận khoá lạ) và trả kèm thứ tự khoá
// của object ngoài cùng và của rolePermissions.
func docSnapshotQuyen(t *testing.T) (snapshotQuyen, []string, []string) {
	t.Helper()
	b, err := os.ReadFile("testdata/permissions-node.json")
	if err != nil {
		t.Fatalf("đọc snapshot (sinh bằng scripts/probe/p-permissions.mjs): %v", err)
	}
	var s snapshotQuyen
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		t.Fatalf("snapshot hỏng: %v", err)
	}
	var tho map[string]json.RawMessage
	if err := json.Unmarshal(b, &tho); err != nil {
		t.Fatal(err)
	}
	return s, thuTuKhoa(t, b), thuTuKhoa(t, tho["rolePermissions"])
}

// thuTuKhoa: các khoá của object JSON b theo thứ tự trong văn bản.
func thuTuKhoa(t *testing.T, b []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("không phải object JSON: %v %v", tok, err)
	}
	var ra []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		ra = append(ra, tok.(string))
		var bo json.RawMessage
		if err := dec.Decode(&bo); err != nil {
			t.Fatal(err)
		}
	}
	return ra
}

// tenHang: đường dẫn PERMISSIONS ⇒ tên hằng CamelCase (hợp đồng 2c §2 Task 1):
// tách theo "." và "_", mỗi từ viết hoa chữ đầu, thường phần còn lại
// (PRODUCT_IMAGE.MANAGE ⇒ ProductImageManage, REVIEW.READ_OWN ⇒ ReviewReadOwn).
func tenHang(duong string) string {
	var b strings.Builder
	for _, tu := range strings.FieldsFunc(duong, func(r rune) bool { return r == '.' || r == '_' }) {
		b.WriteString(tu[:1] + strings.ToLower(tu[1:]))
	}
	return b.String()
}

// hangPermission: (tên, giá trị) của mọi hằng kiểu Permission trong authz.go,
// theo thứ tự khai.
func hangPermission(t *testing.T) [][2]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "authz.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ra [][2]string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, sp := range g.Specs {
			vs := sp.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != "Permission" {
				continue
			}
			if len(vs.Names) != 1 || len(vs.Values) != 1 {
				t.Fatalf("hằng Permission phải khai từng cái một: %v", vs.Names)
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Fatalf("hằng %s không phải chuỗi literal", vs.Names[0].Name)
			}
			gt, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			ra = append(ra, [2]string{vs.Names[0].Name, gt})
		}
	}
	return ra
}

// 62 hằng: tên theo đường dẫn, giá trị theo khoá, đúng thứ tự PERMISSIONS;
// TatCa cùng thứ tự đó, không trùng; _dau đúng ba khoá của hợp đồng.
func TestPermission_KhopSharedTypes(t *testing.T) {
	s, khoa, _ := docSnapshotQuyen(t)
	muonDau := map[string]string{"node": "v24.15.0", "script": "scripts/probe/p-permissions.mjs", "ghiChu": "Sinh từ Node — KHÔNG sửa tay"}
	if len(s.Dau) != len(muonDau) {
		t.Errorf("_dau có %d khoá, muốn 3: %v", len(s.Dau), s.Dau)
	}
	for k, v := range muonDau {
		if s.Dau[k] != v {
			t.Errorf("_dau.%s = %q, muốn %q", k, s.Dau[k], v)
		}
	}
	if muon := []string{"_dau", "permissions", "rolePermissions", "roleHierarchy"}; !slices.Equal(khoa, muon) {
		t.Errorf("khoá của snapshot = %v, muốn %v", khoa, muon)
	}
	if len(s.Permissions) != 62 {
		t.Fatalf("snapshot có %d permission, muốn 62", len(s.Permissions))
	}
	hang := hangPermission(t)
	if len(hang) != len(s.Permissions) || len(TatCa) != len(s.Permissions) {
		t.Fatalf("authz.go có %d hằng Permission, TatCa %d phần tử; snapshot %d", len(hang), len(TatCa), len(s.Permissions))
	}
	daCo := map[Permission]bool{}
	for i, p := range s.Permissions {
		if len(p) != 2 {
			t.Fatalf("permissions[%d] = %v, muốn [đường dẫn, khoá]", i, p)
		}
		if muon := [2]string{tenHang(p[0]), p[1]}; hang[i] != muon {
			t.Errorf("hằng thứ %d = %s %q, muốn %s %q (đường dẫn %s)", i, hang[i][0], hang[i][1], muon[0], muon[1], p[0])
		}
		if TatCa[i] != Permission(p[1]) {
			t.Errorf("TatCa[%d] = %q, muốn %q", i, TatCa[i], p[1])
		}
		if daCo[TatCa[i]] {
			t.Errorf("TatCa trùng %q", TatCa[i])
		}
		daCo[TatCa[i]] = true
	}
	if UserAnonymize != "user:anonymize" {
		t.Errorf("UserAnonymize = %q", UserAnonymize)
	}
}

// RoleHopLe so đúng chữ với enum iam."Role" (= ba role của snapshot):
// không gập hoa thường, không cắt khoảng trắng.
func TestRoleHopLe(t *testing.T) {
	_, _, roles := docSnapshotQuyen(t)
	if muon := []string{"ADMIN", "SELLER", "USER"}; !slices.Equal(roles, muon) {
		t.Fatalf("rolePermissions của snapshot có role %v, muốn %v", roles, muon)
	}
	for _, r := range roles {
		if !RoleHopLe(r) {
			t.Errorf("RoleHopLe(%q) = false, muốn true", r)
		}
	}
	for _, r := range []string{"admin", "ADMIN ", " USER", "", "GHOST", "User", "undefined", "null", "ADMIN\x00", "SELLER,USER"} {
		if RoleHopLe(r) {
			t.Errorf("RoleHopLe(%q) = true, muốn false", r)
		}
	}
}

// Thông điệp 403 của PoliciesGuard (policies.guard.ts:24, :29): envelope 403
// USER của anonymize dài 84 byte (spec SP2 §8.4, Node offline d01).
func TestMsgThieuQuyen_NhuPoliciesGuard(t *testing.T) {
	for _, tc := range []struct {
		role string
		p    Permission
		muon string
	}{
		{"USER", UserAnonymize, "Permission denied: USER lacks 'user:anonymize'"},
		{"SELLER", UserAnonymize, "Permission denied: SELLER lacks 'user:anonymize'"},
		{"USER", ProductCreate, "Permission denied: USER lacks 'product:create'"},
	} {
		if got := MsgThieuQuyen(tc.role, tc.p); got != tc.muon {
			t.Errorf("MsgThieuQuyen(%q, %q) = %q, muốn %q", tc.role, tc.p, got, tc.muon)
		}
	}
	if than := `{"success":false,"data":null,"msg":"` + MsgThieuQuyen("USER", UserAnonymize) + `"}`; len(than) != 84 {
		t.Errorf("envelope 403 USER dài %d byte, muốn 84: %s", len(than), than)
	}
	if MsgChuaXacThuc != "User not authenticated" {
		t.Errorf("MsgChuaXacThuc = %q", MsgChuaXacThuc)
	}
}
