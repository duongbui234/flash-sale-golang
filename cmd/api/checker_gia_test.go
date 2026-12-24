// cmd/api/checker_gia_test.go
//
// checkerGia: authz.Checker giả của test cmd/api (spec SP2 §13.1 M4), không
// mạng. testDeps() đặt nó vào routerDeps.Quyen nên router dựng trong test unit
// không cần Redis hay Postgres cho bước guard.Perm. Bảng quyền hiệu lực của ba
// role tính từ snapshot shared-types của Task 1
// (internal/platform/authz/testdata/permissions-node.json): ROLE_PERMISSIONS
// cộng các role con theo BFS của ROLE_HIERARCHY, đúng cách
// AuthzService.cacheRolePermissions + getInheritedRoles của Nest
// (authz.service.ts:172-236). Mỗi lời gọi (role, p) được ghi lại cho luật (h)
// của test hợp đồng route↔guard.
//
// Không dùng quyenNest của iam/rbac: đó là biến trong file test của package
// khác (internal/iam/rbac/quyen_nest_test.go), cmd/api không import được.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
)

// duongSnapshotQuyen: snapshot shared-types của Task 1 (p-permissions.mjs).
const duongSnapshotQuyen = "../../internal/platform/authz/testdata/permissions-node.json"

// goiQuyen là một lời gọi CoQuyen mà checkerGia đã nhận.
type goiQuyen struct {
	Role string
	P    authz.Permission
}

// checkerGia: bảng quyền hiệu lực dùng chung (nạp một lần) và bộ ghi lời gọi
// riêng của mỗi bản.
type checkerGia struct {
	bang map[string]map[authz.Permission]bool
	mu   sync.Mutex
	goi  []goiQuyen
}

var (
	onceBangQuyenGia sync.Once
	bangQuyenGia     map[string]map[authz.Permission]bool
)

// moiCheckerGia trả một checkerGia với bộ ghi mới. Bảng nạp từ snapshot một
// lần mỗi tiến trình test (sync.Once); snapshot hỏng ⇒ panic.
func moiCheckerGia() *checkerGia {
	onceBangQuyenGia.Do(func() {
		b, err := os.ReadFile(duongSnapshotQuyen)
		if err != nil {
			panic(fmt.Sprintf("checkerGia: đọc %s: %v", duongSnapshotQuyen, err))
		}
		bang, err := bangQuyenHieuLuc(b)
		if err != nil {
			panic(fmt.Sprintf("checkerGia: %s: %v", duongSnapshotQuyen, err))
		}
		bangQuyenGia = bang
	})
	return &checkerGia{bang: bangQuyenGia}
}

// snapshotQuyen là ba khoá dữ liệu của permissions-node.json.
type snapshotQuyen struct {
	Dau             json.RawMessage            `json:"_dau"`
	Permissions     [][2]string                `json:"permissions"`
	RolePermissions map[string]json.RawMessage `json:"rolePermissions"`
	RoleHierarchy   [][2]string                `json:"roleHierarchy"`
}

// bangQuyenHieuLuc dựng bảng role ⇒ tập quyền hiệu lực từ byte snapshot:
// "__ALL__" ⇒ mọi khoá của permissions; mảng ⇒ đúng các khoá đó (phải có trong
// permissions); rồi hợp với quyền trực tiếp của mọi role con theo BFS.
func bangQuyenHieuLuc(b []byte) (map[string]map[authz.Permission]bool, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var s snapshotQuyen
	if err := dec.Decode(&s); err != nil {
		return nil, err
	}
	if len(s.Dau) == 0 || len(s.Permissions) == 0 || len(s.RolePermissions) == 0 {
		return nil, fmt.Errorf("thiếu _dau, permissions hay rolePermissions")
	}
	tatCa := make([]authz.Permission, 0, len(s.Permissions))
	co := map[authz.Permission]bool{}
	for _, p := range s.Permissions {
		tatCa = append(tatCa, authz.Permission(p[1]))
		co[authz.Permission(p[1])] = true
	}
	trucTiep := map[string][]authz.Permission{}
	for role, raw := range s.RolePermissions {
		var all string
		if json.Unmarshal(raw, &all) == nil {
			if all != "__ALL__" {
				return nil, fmt.Errorf("rolePermissions.%s = %q, muốn \"__ALL__\" hay mảng", role, all)
			}
			trucTiep[role] = tatCa
			continue
		}
		var ds []authz.Permission
		if err := json.Unmarshal(raw, &ds); err != nil {
			return nil, fmt.Errorf("rolePermissions.%s: %v", role, err)
		}
		for _, p := range ds {
			if !co[p] {
				return nil, fmt.Errorf("rolePermissions.%s có %q ngoài permissions", role, p)
			}
		}
		trucTiep[role] = ds
	}
	bang := map[string]map[authz.Permission]bool{}
	for role := range trucTiep {
		tap := map[authz.Permission]bool{}
		for _, r := range append([]string{role}, roleConBFS(role, s.RoleHierarchy)...) {
			for _, p := range trucTiep[r] {
				tap[p] = true
			}
		}
		bang[role] = tap
	}
	return bang, nil
}

// roleConBFS = getInheritedRoles của Nest (authz.service.ts:221-236): mọi role
// con theo BFS trên các cặp [cha, con], không lặp.
func roleConBFS(role string, capBac [][2]string) []string {
	var con []string
	hang := []string{role}
	for len(hang) > 0 {
		dau := hang[0]
		hang = hang[1:]
		for _, c := range capBac {
			if c[0] == dau && !slices.Contains(con, c[1]) {
				con = append(con, c[1])
				hang = append(hang, c[1])
			}
		}
	}
	return con
}

// CoQuyen ghi lời gọi rồi tra bảng. Role ngoài bảng ⇒ lỗi (guard.Perm không
// gọi Checker với role ngoài enum — ID-025 — nên tới đây là lỗi nối dây).
func (c *checkerGia) CoQuyen(ctx context.Context, role string, p authz.Permission) (bool, error) {
	c.mu.Lock()
	c.goi = append(c.goi, goiQuyen{role, p})
	c.mu.Unlock()
	tap, ok := c.bang[role]
	if !ok {
		return false, fmt.Errorf("checkerGia: role %q ngoài bảng", role)
	}
	return tap[p], nil
}

// LoiGoi trả bản sao các lời gọi theo thứ tự nhận.
func (c *checkerGia) LoiGoi() []goiQuyen {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.goi)
}

var _ authz.Checker = (*checkerGia)(nil)

// Bảng của checkerGia khớp snapshot: số quyền hiệu lực USER 23, SELLER 34
// (17 trực tiếp hợp 23 của USER, order:update trùng), ADMIN 63 (= authz.TatCa;
// payment:read-all chỉ ADMIN, Nest 48d6b38); SELLER ⊇ USER;
// role lạ ⇒ lỗi. Ghi đúng mọi lời gọi theo thứ tự, mỗi bản một bộ ghi riêng.
// Bộ dựng bảng từ chối snapshot hỏng.
func TestCheckerGia_KhopSnapshot(t *testing.T) {
	ck := moiCheckerGia()
	ctx := context.Background()
	muon := map[string]int{"USER": 23, "SELLER": 34, "ADMIN": 63}
	if len(ck.bang) != len(muon) {
		t.Errorf("bảng có %d role, muốn 3", len(ck.bang))
	}
	for role, n := range muon {
		dem := 0
		for _, p := range authz.TatCa {
			co, err := ck.CoQuyen(ctx, role, p)
			if err != nil {
				t.Fatalf("CoQuyen(%s, %s): %v", role, p, err)
			}
			if co {
				dem++
			}
		}
		if dem != n || len(ck.bang[role]) != n {
			t.Errorf("%s: %d/%d quyền hiệu lực trong authz.TatCa, muốn %d", role, dem, len(ck.bang[role]), n)
		}
	}
	for p := range ck.bang["USER"] {
		if !ck.bang["SELLER"][p] || !ck.bang["ADMIN"][p] {
			t.Errorf("quyền %s của USER không có ở SELLER hay ADMIN (ROLE_HIERARCHY)", p)
		}
	}
	for _, tc := range []struct {
		role string
		p    authz.Permission
		co   bool
	}{
		{"USER", authz.UserAnonymize, false},
		{"SELLER", authz.UserAnonymize, false},
		{"ADMIN", authz.UserAnonymize, true},
		{"USER", authz.ProductRead, true},
		{"USER", authz.ProductCreate, false},
		{"SELLER", authz.ProductCreate, true},
		{"USER", authz.OrderUpdate, true},
		{"USER", authz.PaymentReadAll, false},
		{"SELLER", authz.PaymentReadAll, false},
		{"ADMIN", authz.PaymentReadAll, true},
	} {
		if co, err := ck.CoQuyen(ctx, tc.role, tc.p); err != nil || co != tc.co {
			t.Errorf("CoQuyen(%s, %s) = (%v, %v), muốn (%v, nil)", tc.role, tc.p, co, err, tc.co)
		}
	}
	if co, err := ck.CoQuyen(ctx, "GHOST", authz.ProductRead); co || err == nil {
		t.Errorf("CoQuyen(GHOST) = (%v, %v), muốn (false, lỗi)", co, err)
	}

	moi := moiCheckerGia()
	if len(moi.LoiGoi()) != 0 {
		t.Fatalf("bản mới có %d lời gọi, muốn 0", len(moi.LoiGoi()))
	}
	_, _ = moi.CoQuyen(ctx, "SELLER", authz.ShopUpdate)
	_, _ = moi.CoQuyen(ctx, "USER", authz.UserAnonymize)
	_, _ = moi.CoQuyen(ctx, "ADMIN", authz.ShopUpdate)
	goi := moi.LoiGoi()
	if muonGoi := []goiQuyen{{"SELLER", authz.ShopUpdate}, {"USER", authz.UserAnonymize}, {"ADMIN", authz.ShopUpdate}}; !slices.Equal(goi, muonGoi) {
		t.Errorf("LoiGoi = %v, muốn %v", goi, muonGoi)
	}
	goi[0].Role = "sửa"
	if moi.LoiGoi()[0].Role != "SELLER" {
		t.Error("LoiGoi trả slice dùng chung với bộ ghi, muốn bản sao")
	}
	if n := len(ck.LoiGoi()); n != 3*63+10+1 {
		t.Errorf("bản đầu có %d lời gọi, muốn %d (bộ ghi riêng mỗi bản)", n, 3*63+10+1)
	}

	for ten, b := range map[string]string{
		"không phải JSON":       `{`,
		"khoá lạ":               `{"_dau":{},"permissions":[["A.B","a:b"]],"rolePermissions":{"USER":["a:b"]},"roleHierarchy":[],"them":1}`,
		"quyền ngoài danh sách": `{"_dau":{},"permissions":[["A.B","a:b"]],"rolePermissions":{"USER":["x:y"]},"roleHierarchy":[]}`,
		"chuỗi khác __ALL__":    `{"_dau":{},"permissions":[["A.B","a:b"]],"rolePermissions":{"ADMIN":"ALL"},"roleHierarchy":[]}`,
		"thiếu _dau":            `{"permissions":[["A.B","a:b"]],"rolePermissions":{"USER":["a:b"]},"roleHierarchy":[]}`,
	} {
		if _, err := bangQuyenHieuLuc([]byte(b)); err == nil {
			t.Errorf("%s: bangQuyenHieuLuc nhận, muốn lỗi", ten)
		}
	}
	if con := roleConBFS("ADMIN", [][2]string{{"ADMIN", "SELLER"}, {"SELLER", "USER"}, {"ADMIN", "USER"}}); !slices.Equal(con, []string{"SELLER", "USER"}) {
		t.Errorf("roleConBFS(ADMIN) = %q, muốn [SELLER USER] (BFS, không lặp)", con)
	}
}
