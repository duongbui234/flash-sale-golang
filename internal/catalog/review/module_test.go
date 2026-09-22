package review

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Module nối hạn truy vấn động của spec (8 giây, S30) vào handler.
func TestNew_HanTruyVanDong(t *testing.T) {
	if got := New(Deps{}).h.han; got != pg.TimeoutTruyVanDong {
		t.Errorf("han = %v, muốn pg.TimeoutTruyVanDong = %v", got, pg.TimeoutTruyVanDong)
	}
}
