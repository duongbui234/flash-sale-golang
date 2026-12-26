package product

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Module nối hạn truy vấn động của spec (8 giây, S30) vào handler: handler
// không import được internal/platform/pg (L5-handler).
func TestNew_HanTruyVanDong(t *testing.T) {
	m := New(Deps{})
	if m.h.han != pg.TimeoutTruyVanDong || m.ht.han != pg.TimeoutTruyVanDong {
		t.Errorf("han = %v (danh sách), %v (tìm SKU), muốn pg.TimeoutTruyVanDong = %v", m.h.han, m.ht.han, pg.TimeoutTruyVanDong)
	}
}
