package featureflag

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestCoMacDinh_KhopNest: 5 cờ mặc định trùng tham số mà onModuleInit của Nest
// đưa cho upsertSeed (scripts/probe/p-co-mac-dinh.mjs), cả thứ tự.
func TestCoMacDinh_KhopNest(t *testing.T) {
	b, err := os.ReadFile("testdata/co-mac-dinh-node.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Co []struct {
			Name, Description, SystemUserID string
			Enabled, ClientVisible          bool
			KillSwitch                      bool
			RolloutPercentage               int64
			AllowedUserIDs, AllowedRoles    []string
		} `json:"co"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Co) != len(coMacDinh) {
		t.Fatalf("Nest gieo %d cờ, Go %d", len(s.Co), len(coMacDinh))
	}
	for i, n := range s.Co {
		g := coMacDinh[i]
		if n.SystemUserID != nguoiHeThong || len(n.AllowedUserIDs) != 0 {
			t.Errorf("%s: systemUserId %q, allowedUserIds %v; Go ghi %q và mảng rỗng", n.Name, n.SystemUserID, n.AllowedUserIDs, nguoiHeThong)
		}
		muon := coGieo{ten: n.Name, moTa: n.Description, bat: n.Enabled, tiLe: n.RolloutPercentage,
			vaiTro: n.AllowedRoles, choClient: n.ClientVisible, khanCap: n.KillSwitch}
		if !reflect.DeepEqual(g, muon) {
			t.Errorf("cờ %d:\n Go   %+v\n Nest %+v", i, g, muon)
		}
	}
}
