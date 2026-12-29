// cmd/api/replaydiff_sp6l2_test.go
//
// Parallel replay của SP6 lát 2: sáu route thông báo, app Nest offline (p-offline.mjs trên
// dist 7919b98) và router Go trên cùng seed. Bật bằng RUN_REPLAYDIFF=1.
package main

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
)

func TestReplaydiff_6l2(t *testing.T) {
	replaydiff4b(t, "thong-bao", "thong-bao.sql", []replaydiff.Bang{
		{Ten: "platform.notifications", SapTheo: []string{"id"}},
		{Ten: "platform.notification_preferences", SapTheo: []string{"user_id", "type", "channel"}},
	}, replaydiff.KichBan6l2)
}
