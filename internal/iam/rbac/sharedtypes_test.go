package rbac

// iam/rbac đối chiếu cùng snapshot permissions-node.json của platform/authz
// (spec SP2 §13.1 M1: platform/authz không import được iam/rbac, nên iam/rbac
// tự đọc snapshot bằng đường dẫn testdata tương đối). Snapshot do
// scripts/probe/p-permissions.mjs sinh từ @flash-sale/shared-types (dist) của
// Nest. Chỉ đọc file: chạy ở -short.

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"
)

// duongSnapshotQuyen: snapshot của platform/authz, tương đối với thư mục package.
const duongSnapshotQuyen = "../../platform/authz/testdata/permissions-node.json"

// snapshotSharedTypes: phần của permissions-node.json mà iam/rbac đọc
// (PERMISSIONS, ROLE_PERMISSIONS, ROLE_HIERARCHY của shared-types).
type snapshotSharedTypes struct {
	Permissions     [][]string                 `json:"permissions"`
	RolePermissions map[string]json.RawMessage `json:"rolePermissions"`
	RoleHierarchy   [][]string                 `json:"roleHierarchy"`
}

func docSnapshotSharedTypes(t *testing.T) snapshotSharedTypes {
	t.Helper()
	b, err := os.ReadFile(duongSnapshotQuyen)
	if err != nil {
		t.Fatalf("đọc snapshot của platform/authz: %v", err)
	}
	var s snapshotSharedTypes
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("snapshot hỏng: %v", err)
	}
	if len(s.Permissions) != 63 {
		t.Fatalf("snapshot có %d permission, muốn 63", len(s.Permissions))
	}
	return s
}

// quyenTrucTiepSnapshot: ROLE_PERMISSIONS của snapshot theo thứ tự rp.id mà
// đồng bộ của Nest cấp trên dev: thứ tự nguồn, riêng quyền thêm sau của role
// (quyenThemSau) xuống cuối. ADMIN "__ALL__" ⇒ cả 63 khoá theo thứ tự id của
// iam.permissions (như syncAllRolePermissions của Nest khi role là ADMIN: mọi
// permission theo findMany).
func quyenTrucTiepSnapshot(t *testing.T, s snapshotSharedTypes) map[string][]string {
	t.Helper()
	ra := map[string][]string{}
	for role, raw := range s.RolePermissions {
		if bytes.Equal(raw, []byte(`"__ALL__"`)) {
			ra[role] = khoaTheoThuTuID(s)
			continue
		}
		var ds []string
		if err := json.Unmarshal(raw, &ds); err != nil {
			t.Fatalf("rolePermissions.%s: %v", role, err)
		}
		ra[role] = theoThuTuNangCap(ds, quyenThemSau[role])
	}
	return ra
}

// khoaTheoThuTuID: khoá PERMISSIONS của snapshot theo thứ tự id của
// iam.permissions trên dev (khoá thêm sau xuống cuối).
func khoaTheoThuTuID(s snapshotSharedTypes) []string {
	var ds []string
	for _, p := range s.Permissions {
		ds = append(ds, p[1])
	}
	return theoThuTuNangCap(ds, khoaThemSau)
}

// capBac = ROLE_HIERARCHY của shared-types (cùng cặp, cùng thứ tự); chuỗi kế
// thừa trên capBac cộng quyền trực tiếp của snapshot, bỏ trùng giữ lần gặp
// đầu, ra đúng quyenNest (oracle chụp từ AuthzService của Nest).
func TestCapBac_KhopSharedTypes(t *testing.T) {
	s := docSnapshotSharedTypes(t)
	var got [][]string
	for _, c := range capBac {
		got = append(got, []string{c[0], c[1]})
	}
	if !slices.EqualFunc(got, s.RoleHierarchy, slices.Equal) {
		t.Fatalf("capBac = %v, roleHierarchy của snapshot = %v", got, s.RoleHierarchy)
	}
	trucTiep := quyenTrucTiepSnapshot(t, s)
	for role, muon := range quyenNest {
		var hieuLuc []string
		for _, r := range chuoiKeThua(role) {
			for _, k := range trucTiep[r] {
				if !slices.Contains(hieuLuc, k) {
					hieuLuc = append(hieuLuc, k)
				}
			}
		}
		if !slices.Equal(hieuLuc, muon) {
			t.Errorf("%s: quyền hiệu lực từ snapshot =\n  %v\nmuốn quyenNest\n  %v", role, hieuLuc, muon)
		}
	}
}

// Fixture rbac.sql (dump chỉ đọc của dev, A50) trùng shared-types: thứ tự id
// của iam.permissions = thứ tự PERMISSIONS với khoá thêm sau xuống cuối;
// quyền trực tiếp của mỗi role theo rp.id = ROLE_PERMISSIONS với quyền thêm
// sau xuống cuối (USER 23, SELLER 17, ADMIN 63).
func TestFixtureRBAC_KhopSharedTypes(t *testing.T) {
	s := docSnapshotSharedTypes(t)
	ps, rps := docFixtureRBAC(t)
	ps = slices.SortedFunc(slices.Values(ps), func(a, b dongPermission) int { return a.ID - b.ID })
	rps = slices.SortedFunc(slices.Values(rps), func(a, b dongRolePermission) int { return a.ID - b.ID })
	var khoaFixture, khoaSnapshot []string
	khoa := map[int]string{}
	for _, p := range ps {
		khoaFixture = append(khoaFixture, p.Key)
		khoa[p.ID] = p.Key
	}
	khoaSnapshot = khoaTheoThuTuID(s)
	if !slices.Equal(khoaFixture, khoaSnapshot) {
		t.Errorf("thứ tự id của iam.permissions (fixture) =\n  %v\nmuốn thứ tự PERMISSIONS (khoá thêm sau xuống cuối)\n  %v", khoaFixture, khoaSnapshot)
	}
	theoRole := map[string][]string{}
	for _, rp := range rps {
		theoRole[rp.Role] = append(theoRole[rp.Role], khoa[rp.PermissionID])
	}
	trucTiep := quyenTrucTiepSnapshot(t, s)
	if got, muon := slices.Sorted(maps.Keys(theoRole)), slices.Sorted(maps.Keys(trucTiep)); !slices.Equal(got, muon) {
		t.Fatalf("role của fixture %v, của snapshot %v", got, muon)
	}
	for role, muon := range trucTiep {
		if len(muon) != soQuyenTrucTiep[role] {
			t.Errorf("%s: snapshot có %d quyền trực tiếp, muốn %d", role, len(muon), soQuyenTrucTiep[role])
		}
		if !slices.Equal(theoRole[role], muon) {
			t.Errorf("%s: fixture theo rp.id =\n  %v\nmuốn ROLE_PERMISSIONS (quyền thêm sau xuống cuối)\n  %v", role, theoRole[role], muon)
		}
	}
}
