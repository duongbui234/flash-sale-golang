package rbac

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
)

// TestQuyenVaiTro_KhopSharedTypes: bảng quyenVaiTro là ROLE_PERMISSIONS của
// @flash-sale/shared-types (snapshot của scripts/probe/p-permissions.mjs), đúng
// cả thứ tự: thứ tự đó thành id của role_permissions, rồi thành thứ tự mảng
// permissions mà refresh trả.
func TestQuyenVaiTro_KhopSharedTypes(t *testing.T) {
	b, err := os.ReadFile("../../platform/authz/testdata/permissions-node.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		RolePermissions map[string]json.RawMessage `json:"rolePermissions"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if got := string(s.RolePermissions["ADMIN"]); got != `"__ALL__"` {
		t.Fatalf("ROLE_PERMISSIONS.ADMIN = %s, muốn \"__ALL__\": ThemMoiQuyenChoAdmin không còn đúng", got)
	}
	if len(s.RolePermissions) != len(quyenVaiTro)+1 {
		t.Fatalf("shared-types có %d role, Go có ADMIN và %d role", len(s.RolePermissions), len(quyenVaiTro))
	}
	for _, v := range quyenVaiTro {
		var muon []authz.Permission
		if err := json.Unmarshal(s.RolePermissions[v.role], &muon); err != nil {
			t.Fatalf("%s: %v", v.role, err)
		}
		if !slices.Equal(v.quyen, muon) {
			t.Errorf("%s:\n Go   %v\n Nest %v", v.role, v.quyen, muon)
		}
	}
}
