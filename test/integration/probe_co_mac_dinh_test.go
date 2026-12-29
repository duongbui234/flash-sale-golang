package integration

import (
	"os"
	"testing"
)

// TestProbeCoMacDinh_TaiTaoSnapshot: chạy lại scripts/probe/p-co-mac-dinh.mjs ra
// đúng từng byte snapshot đã commit. Nest đổi cờ mặc định thì đỏ: sinh lại
// snapshot rồi sửa coMacDinh của internal/featureflag.
func TestProbeCoMacDinh_TaiTaoSnapshot(t *testing.T) {
	canNestDistCo(t, "probe cờ mặc định", "Build lại backend/dist rồi chạy lại.", "core/feature-flags/feature-flags.service.js")
	out, loi, code := chayNode(t, nil, "scripts/probe/p-co-mac-dinh.mjs")
	if code != 0 {
		t.Fatalf("probe exit %d:\n%s", code, loi)
	}
	muon, err := os.ReadFile("../../internal/featureflag/testdata/co-mac-dinh-node.json")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(muon) {
		t.Fatalf("probe không tái tạo snapshot:\n%s", out)
	}
}
