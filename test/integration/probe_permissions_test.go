package integration

// Probe scripts/probe/p-permissions.mjs (spec SP2 §13.1 M1, §13.4.1; hợp đồng
// soạn plan 2c §2 Task 1) nạp @flash-sale/shared-types (dist) qua
// node_modules của backend Nest; không mạng, không DB, không Redis. Máy không
// có repo Nest đã build shared-types (CI) thì Skip BÁO TO. Khoá: chạy lại
// probe ra ĐÚNG từng byte snapshot đã commit; dist của shared-types đổi thì
// đỏ, nhắc sinh lại snapshot và soát lại 62 hằng của platform/authz.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	probePermissions    = "scripts/probe/p-permissions.mjs" // chạy với cmd.Dir = gốc repo
	snapshotPermissions = "internal/platform/authz/testdata/permissions-node.json"
)

// canDistSharedTypes: Skip ở -short; Skip BÁO TO khi thiếu node hay thiếu
// dist của shared-types (<NEST_BACKEND>/node_modules/@flash-sale/shared-types
// là symlink tới packages/shared-types của repo Nest).
func canDistSharedTypes(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	f := filepath.Join(be, "node_modules", "@flash-sale", "shared-types", "dist", "permissions.js")
	if _, err := os.Stat(f); err != nil {
		t.Skipf("KHÔNG CHẠY — thiếu dist của @flash-sale/shared-types (%v): probe permissions chỉ chạy ở máy có repo NestJS đã build (CI không có).", err)
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skipf("KHÔNG CHẠY — thiếu node trên PATH (%v)", err)
	}
}

func TestProbePermissions_TaiTaoSnapshot(t *testing.T) {
	canDistSharedTypes(t)
	out, loi, code := chayNode(t, nil, probePermissions)
	if code != 0 {
		t.Fatalf("probe exit %d:\n%s", code, loi)
	}
	muon, err := os.ReadFile(filepath.Join("../..", snapshotPermissions))
	if err != nil {
		t.Fatal(err)
	}
	if out != string(muon) {
		t.Fatalf("probe không tái tạo %s (dist shared-types đổi? sinh lại bằng khối sinh-permissions của plan rồi soát hằng của platform/authz):\n%s", snapshotPermissions, out)
	}
	if !strings.Contains(loi, "p-permissions: 62 permission; ADMIN __ALL__, SELLER 17, USER 22; roleHierarchy 2 cặp") {
		t.Errorf("stderr thiếu dòng thống kê:\n%s", loi)
	}
}
