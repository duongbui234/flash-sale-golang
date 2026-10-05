package rbac

// Fixture RBAC test/testdb/seed/rbac.sql (spec SP2 A50): dump CHỈ ĐỌC
// iam.permissions và iam.role_permissions của dev bằng scripts/dump-fixture.sh,
// dòng sắp theo id. Test ở đây đọc FILE (không cần Postgres, chạy ở -short):
// fixture phải là đúng dữ liệu mà Nest đã đọc khi sinh quyenNest.

import (
	"bufio"
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

type dongPermission struct {
	ID  int    `json:"id"`
	Key string `json:"key"`
}

type dongRolePermission struct {
	ID           int    `json:"id"`
	Role         string `json:"role"`
	PermissionID int    `json:"permission_id"`
}

// reInsertFixture: một dòng INSERT của dump-fixture.sh (dạng WHERE):
// INSERT INTO iam.<bảng> (<cột>) SELECT <cột> FROM json_populate_record(NULL::iam.<bảng>, '<json>');
var reInsertFixture = regexp.MustCompile(`^INSERT INTO iam\.(permissions|role_permissions) \(([a-z_, ]+)\) ` +
	`SELECT ([a-z_, ]+) FROM json_populate_record\(NULL::iam\.(permissions|role_permissions), '(.*)'\);$`)

// docFixtureRBAC đọc fixture: mọi dòng phải là INSERT của hai bảng, câu
// SET/ALTER TABLE … TRIGGER ALL của dump-fixture.sh, chú thích hay dòng trống.
// Dòng sau mỗi bảng giữ thứ tự trong file.
func docFixtureRBAC(t *testing.T) ([]dongPermission, []dongRolePermission) {
	t.Helper()
	f, err := os.Open(testdb.DuongDanSeed("rbac.sql"))
	if err != nil {
		t.Fatalf("mở fixture: %v", err)
	}
	defer f.Close()
	var ps []dongPermission
	var rps []dongRolePermission
	cotP := "id, key, description, created_at"
	cotRP := "id, role, permission_id, created_at"
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for so := 1; sc.Scan(); so++ {
		d := sc.Text()
		switch {
		case d == "", strings.HasPrefix(d, "--"), d == "SET search_path = public;",
			d == "ALTER TABLE iam.permissions DISABLE TRIGGER ALL;", d == "ALTER TABLE iam.permissions ENABLE TRIGGER ALL;",
			d == "ALTER TABLE iam.role_permissions DISABLE TRIGGER ALL;",
			d == "ALTER TABLE iam.role_permissions ENABLE TRIGGER ALL;":
			continue
		}
		m := reInsertFixture.FindStringSubmatch(d)
		if m == nil || m[1] != m[4] || m[2] != m[3] {
			t.Fatalf("fixture dòng %d lạ: %.120s", so, d)
		}
		js := strings.ReplaceAll(m[5], "''", "'")
		var err error
		if m[1] == "permissions" {
			if m[2] != cotP {
				t.Fatalf("fixture dòng %d: cột %q, muốn %q", so, m[2], cotP)
			}
			var p dongPermission
			err = json.Unmarshal([]byte(js), &p)
			ps = append(ps, p)
		} else {
			if m[2] != cotRP {
				t.Fatalf("fixture dòng %d: cột %q, muốn %q", so, m[2], cotRP)
			}
			var rp dongRolePermission
			err = json.Unmarshal([]byte(js), &rp)
			rps = append(rps, rp)
		}
		if err != nil {
			t.Fatalf("fixture dòng %d: JSON hỏng: %v", so, err)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("đọc fixture: %v", err)
	}
	return ps, rps
}

// TestFixtureRBAC_KhopNest: khoá quyền trực tiếp của mỗi role theo rp.id, nối
// theo chuỗi kế thừa của spec §8.1 (ADMIN ⇒ ADMIN, SELLER, USER; SELLER ⇒
// SELLER, USER; USER ⇒ USER), bỏ trùng giữ lần gặp đầu ⇒ trùng quyenNest từng
// phần tử. Cùng lúc khoá số dòng (62 permission id 63…124, 101 dòng
// role_permissions: ADMIN 62, SELLER 17, USER 22), dòng sắp theo id tăng ngặt
// (dump-fixture.sh sắp theo khoá chính: thứ tự chèn = thứ tự vật lý = id trên
// bảng mới nạp, A50) và mọi permission_id trỏ tới permission có thật.
func TestFixtureRBAC_KhopNest(t *testing.T) {
	ps, rps := docFixtureRBAC(t)
	if len(ps) != 62 || len(rps) != 101 {
		t.Fatalf("fixture có %d permission, %d role_permission; muốn 62, 101", len(ps), len(rps))
	}
	khoa := map[int]string{}
	for i, p := range ps {
		if p.ID != 63+i || p.Key == "" {
			t.Fatalf("permission thứ %d = %+v, muốn id %d, key khác rỗng", i, p, 63+i)
		}
		khoa[p.ID] = p.Key
	}
	theoRole := map[string][]string{}
	for i, rp := range rps {
		if i > 0 && rp.ID <= rps[i-1].ID {
			t.Fatalf("role_permissions không tăng ngặt theo id: %d sau %d", rp.ID, rps[i-1].ID)
		}
		k, co := khoa[rp.PermissionID]
		if !co {
			t.Fatalf("role_permissions id %d trỏ permission_id %d không có", rp.ID, rp.PermissionID)
		}
		theoRole[rp.Role] = append(theoRole[rp.Role], k)
	}
	if len(theoRole) != len(soQuyenTrucTiep) {
		t.Fatalf("fixture có role %v, muốn ADMIN, SELLER, USER", slices.Sorted(maps.Keys(theoRole)))
	}
	for role, n := range soQuyenTrucTiep {
		if len(theoRole[role]) != n {
			t.Errorf("%s có %d dòng role_permissions, muốn %d", role, len(theoRole[role]), n)
		}
	}
	chuoi := map[string][]string{"ADMIN": {"ADMIN", "SELLER", "USER"}, "SELLER": {"SELLER", "USER"}, "USER": {"USER"}}
	for role, muon := range quyenNest {
		var got []string
		for _, r := range chuoi[role] {
			for _, k := range theoRole[r] {
				if !slices.Contains(got, k) {
					got = append(got, k)
				}
			}
		}
		if !slices.Equal(got, muon) {
			t.Errorf("%s: rp.id + chuỗi kế thừa trên fixture =\n  %v\nmuốn (Nest)\n  %v", role, got, muon)
		}
	}
}
